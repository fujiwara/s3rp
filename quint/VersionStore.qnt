// One key of a localbackend bucket through every change of the bucket's
// versioning and Object Lock (s3gw/localbackend: localbackend.go, object.go,
// lock.go): writes, deletes, deletes of a version, retention and legal
// holds set and changed, with and without the governance bypass, as time
// passes.
//
// What the versioning can become is VersioningSteps, written out from the
// Go table (versioningTransitions). This module adds the key's versions and
// what each request does to them under each state (bucket.put, deleteOne,
// applyLockOnWrite, PutObjectRetention, PutObjectLegalHold).
module VersionStore {
  import VersioningTable.* from "./VersioningTable"

  // versions the key holds at once
  pure val MaxVersions = 3
  // version ids issued
  pure val MaxIds = 3
  // ticks of the clock
  pure val MaxTime = 2

  type Version = { id: int, marker: bool, mode: str, until: int, hold: bool }

  // "off", "enabled", "suspended" or "locked" (enabled, with Object Lock)
  var vstate: str
  // the key's versions, newest first
  var versions: List[Version]
  // the next version id; 0 is "null"
  var nextId: int
  var now: int
  // not in the code: the request that made the last step
  // its name
  var act: str
  // whether it carried x-amz-bypass-governance-retention
  var bypassed: bool

  pure val Modes = Set("none", "governance", "compliance")

  // The table the model runs on. Each mutant here is the table changed, which
  // a property must notice.
  //goint:mutant a state has two steps for an event
  //@breaks TableIsAFunction
  //@- VersioningSteps
  //@+ VersioningSteps.union(Set({ from: "off", event: "enable", to: "suspended" }))

  //goint:mutant a bucket with Object Lock suspends its versioning
  //@breaks NoWayBack
  //@- VersioningSteps
  //@+ VersioningSteps.union(Set({ from: "locked", event: "suspend", to: "suspended" }))
  pure val Steps = VersioningSteps

  pure val toOf = Steps.map(t => ((t.from, t.event), t.to)).setToMap()

  // A request the table has no step for is InvalidBucketState.
  pure def HasStep(s, e) = toOf.keys().contains((s, e))
  pure def To(s, e) = toOf.get((s, e))

  // A bucket is created without versioning, or with Object Lock.
  action init = all {
    nondet s = Set("off", "locked").oneOf()
    vstate' = s,
    versions' = [], nextId' = 1, now' = 0, act' = "none", bypassed' = false,
  }

  val Versioned = Set("enabled", "locked").contains(vstate)

  // bucket.put: a new version when enabled, otherwise in place of the null one.
  def Stack(v) =
    //goint:mutant a write under versioning takes the place of the versions
    //@breaks EnabledKeepsAll
    //@- [v].concat(versions)
    //@+ [v]
    if (Versioned) [v].concat(versions)

    //goint:mutant a write under suspended versioning keeps the null version beside its own
    //@breaks IdsAreUnique
    //@- versions.select(x => x.id != 0)
    //@+ versions
    else if (vstate == "suspended") [v].concat(versions.select(x => x.id != 0))

    //goint:mutant a write without versioning keeps the version before
    //@breaks OffHoldsOne
    //@- [v]
    //@+ [v].concat(versions)
    else [v]

  val NewId = if (Versioned) nextId else 0

  //goint:mutant a key takes any number of versions
  //@breaks Bounded
  //@- versions.length() < MaxVersions
  //@+ true
  val Room = versions.length() < MaxVersions and nextId <= MaxIds

  // PutBucketVersioning, PutObjectLockConfiguration.
  action SetVersioning(e) = all {
    HasStep(vstate, e),
    vstate' = To(vstate, e),
    act' = "versioning", bypassed' = false,
    versions' = versions, nextId' = nextId, now' = now,
  }

  // PutObject, CopyObject, CompleteMultipartUpload. Lock settings are
  // refused on a bucket without Object Lock, and a retention must end in the
  // future (applyLockOnWrite).
  action Put(mode, until, hold) = all {
    Room,

    //goint:mutant a write sets a retention in a bucket without Object Lock
    //@breaks LockNeedsObjectLock
    //@- vstate == "locked"
    //@+ true
    (mode != "none" or hold) implies vstate == "locked",
    if (mode == "none") until == 0 else until > now,
    versions' = Stack({ id: NewId, marker: false, mode: mode, until: until, hold: hold }),
    nextId' = if (Versioned) nextId + 1 else nextId,
    act' = "put", bypassed' = false,
    vstate' = vstate, now' = now,
  }

  // DeleteObject without a version id: a delete marker, or the key itself
  // where there never was versioning.
  action Delete = all {
    if (vstate == "off") all {
      versions' = [],
      nextId' = nextId,
    } else all {
      Room,
      versions' = Stack({ id: NewId, marker: true, mode: "none", until: 0, hold: false }),
      nextId' = if (Versioned) nextId + 1 else nextId,
    },
    act' = "delete", bypassed' = false,
    vstate' = vstate, now' = now,
  }

  // object.locked: a legal hold always, compliance retention until it ends,
  // governance retention unless the request bypasses it.
  def InForce(v) = v.mode != "none" and v.until > now

  //goint:mutant a legal hold does not keep a version
  //@breaks ProtectedIsKept
  //@- v.hold or
  //@+ false or
  def Locked(v, bypass) = v.hold or (InForce(v) and (v.mode == "compliance" or not(bypass)))

  def Without(i) = versions.slice(0, i).concat(versions.slice(i + 1, versions.length()))

  // DeleteObject of a version.
  action DeleteVersion(i, bypass) = all {
    not(Locked(versions[i], bypass)),
    versions' = Without(i),
    act' = "delete-version", bypassed' = bypass,
    vstate' = vstate, nextId' = nextId, now' = now,
  }

  // PutObjectRetention: a retention in force may be extended in its own
  // mode; anything else compliance never allows, and governance only with
  // the bypass.
  action PutRetention(i, mode, until, bypass) = {
    val v = versions[i]
    val changes = mode != v.mode or until < v.until
    all {
      vstate == "locked",
      not(v.marker),
      mode != "none" and until > now,

      //goint:mutant a governance retention is changed without the bypass
      //@breaks GovernanceNeedsBypass
      //@- (v.mode == "compliance" or not(bypass))
      //@+ v.mode == "compliance"
      not(InForce(v) and changes and (v.mode == "compliance" or not(bypass))),
      versions' = versions.replaceAt(i, { ...v, mode: mode, until: until }),
      act' = "retention", bypassed' = bypass,
      vstate' = vstate, nextId' = nextId, now' = now,
    }
  }

  action PutLegalHold(i, hold) = all {
    vstate == "locked",
    not(versions[i].marker),
    versions' = versions.replaceAt(i, { ...versions[i], hold: hold }),
    act' = "legal-hold", bypassed' = false,
    vstate' = vstate, nextId' = nextId, now' = now,
  }

  action Tick = all {
    now < MaxTime,
    now' = now + 1,
    act' = "tick", bypassed' = false,
    vstate' = vstate, versions' = versions, nextId' = nextId,
  }

  action step = any {
    nondet e = Set("enable", "suspend", "lock").oneOf()
    SetVersioning(e),
    nondet mode = Modes.oneOf()
    nondet until = 0.to(MaxTime).oneOf()
    nondet hold = Set(true, false).oneOf()
    Put(mode, until, hold),
    Delete,
    nondet i = versions.indices().oneOf()
    nondet bypass = Set(true, false).oneOf()
    DeleteVersion(i, bypass),
    nondet i = versions.indices().oneOf()
    nondet mode = Modes.oneOf()
    nondet until = 0.to(MaxTime).oneOf()
    nondet bypass = Set(true, false).oneOf()
    PutRetention(i, mode, until, bypass),
    nondet i = versions.indices().oneOf()
    nondet hold = Set(true, false).oneOf()
    PutLegalHold(i, hold),
    Tick,
  }

  val vars = (vstate, versions, nextId, now, act, bypassed)

  // No two steps of the table are of one state and event.
  invariant TableIsAFunction = Steps.forall(t => Steps.forall(u =>
    (t.from == u.from and t.event == u.event) implies t == u))

  invariant Bounded = and {
    versions.length() <= MaxVersions,
    1 <= nextId and nextId <= MaxIds + 1,
    0 <= now and now <= MaxTime,
  }

  val Ids = versions.indices().map(i => versions[i].id)

  // Version ids name one version each: a key holds at most one "null".
  invariant IdsAreUnique = Ids.size() == versions.length()

  // A key in a bucket that never had versioning holds one version, "null".
  invariant OffHoldsOne = vstate == "off" implies (versions.length() <= 1 and Ids.subseteq(Set(0)))

  // Versioning is never off again, and with Object Lock stays enabled: the
  // two states in which a write can take the place of a version are out of
  // reach of a bucket that locks versions.
  invariant NoWayBack = Steps.forall(t => and {
    t.to != "off",
    t.from == "locked" implies t.to == "locked",
    t.to == "locked" implies Set("enabled", "locked").contains(t.from),
  })

  // Only a bucket with Object Lock holds a version with a retention or a hold.
  invariant LockNeedsObjectLock =
    versions.indices().exists(i => versions[i].mode != "none" or versions[i].hold) implies vstate == "locked"

  def Protected(v) = v.hold or (InForce(v) and v.mode == "compliance")

  // The properties below are of a step, and the checker reads no field of a
  // value after the step: a version after it is looked for whole, as each
  // version it may be.
  pure def In(l, x) = l.select(w => w == x).length() > 0
  pure val Times = 0.to(MaxTime)
  pure val Bools = Set(true, false)

  // the versions v may have become with its id, and what it is, kept
  pure def Kept(v) = tuples(Modes, Times, Bools).map(((mode, until, hold)) =>
    { id: v.id, marker: v.marker, mode: mode, until: until, hold: hold })

  // and those with its retention kept as well, or extended
  pure def Retained(v) = tuples(v.until.to(MaxTime), Bools).map(((until, hold)) =>
    { ...v, until: until, hold: hold })

  // No request removes a version under a legal hold or a compliance
  // retention in force — not a delete, not a write, not a change of the
  // bucket's versioning — and none shortens such a retention or changes its
  // mode.
  temporal ProtectedIsKept = always(versions.indices().forall(i => {
    val v = versions[i]
    and {
      Protected(v) implies Kept(v).exists(w => In(next(versions), w)),
      (InForce(v) and v.mode == "compliance") implies Retained(v).exists(w => In(next(versions), w)),
    }
  }).orKeep(vars))

  // A governance retention in force gives way only to the bypass.
  temporal GovernanceNeedsBypass = always(versions.indices().forall(i => {
    val v = versions[i]
    (InForce(v) and v.mode == "governance" and not(next(bypassed))) implies
      Retained(v).exists(w => In(next(versions), w))
  }).orKeep(vars))

  // While versioning is enabled, a write or a delete without a version id
  // removes nothing.
  temporal EnabledKeepsAll = always(((Versioned and Set("put", "delete").contains(next(act))) implies
    versions.indices().forall(i => In(next(versions), versions[i]))).orKeep(vars))
}
