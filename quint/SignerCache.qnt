// One slot of the signing key cache (sigv4/signer.go), with requests for
// different credentials — another access key that maps to the slot, the
// same key after its secret was rotated, another day — arriving at once.
// The slot is read under its read lock and written under its write lock,
// and the key is derived between the two, with neither.
//
// There is no table behind this one: the slot's state is its occupant.
module SignerCache {
  // what a signing key is derived from: access key id, secret version,
  // date, region
  pure val Ids = Set("a", "b")
  // concurrent verifications
  pure val Requests = Set("r1", "r2", "r3")
  // an empty slot, and no key
  pure val None = "none"

  // the slot: its occupant and the occupant's key
  var slotId: str
  var slotKey: str
  // each request: "idle", "missed", "derived" or "done"
  var pc: str -> str
  // the id each request asks for
  var want: str -> str
  // the key it was handed
  var got: str -> str

  // The signing key of an id, which nothing but the id determines: a key is
  // named by the id it is of.
  pure def KeyOf(id) = id

  action init = all {
    slotId' = None, slotKey' = None,
    pc' = Requests.mapBy(_ => "idle"),
    nondet w = Requests.setOfMaps(Ids).oneOf()
    want' = w,
    got' = Requests.mapBy(_ => None),
  }

  // Under the read lock: a hit hands out the occupant's key.
  action Look(r) = all {
    pc.get(r) == "idle",

    //goint:mutant a request is handed the key of whoever holds the slot
    //@breaks OwnKeyOnly
    //@- slotId == want.get(r)
    //@+ slotId != None
    if (slotId == want.get(r)) all {
      got' = got.set(r, slotKey),
      pc' = pc.set(r, "done"),
    } else all {
      pc' = pc.set(r, "missed"),
      got' = got,
    },
    slotId' = slotId, slotKey' = slotKey, want' = want,
  }

  // Without a lock: the key is derived, or the derivation fails and nothing
  // is cached.
  action Derive(r, ok) = all {
    pc.get(r) == "missed",
    if (ok) all {
      got' = got.set(r, KeyOf(want.get(r))),
      pc' = pc.set(r, "derived"),
    } else all {
      pc' = pc.set(r, "done"),
      got' = got,
    },
    slotId' = slotId, slotKey' = slotKey, want' = want,
  }

  // Under the write lock: the slot takes the id and its key together.
  action Store(r) = all {
    pc.get(r) == "derived",
    slotId' = want.get(r),

    //goint:mutant the slot takes an id and keeps the key of the one before
    //@breaks SlotIsConsistent, OwnKeyOnly
    //@- got.get(r)
    //@+ if (slotId == None) got.get(r) else slotKey
    slotKey' = got.get(r),
    pc' = pc.set(r, "done"),
    want' = want, got' = got,
  }

  // The request is over and another one comes.
  action Again(r, id) = all {
    pc.get(r) == "done",
    pc' = pc.set(r, "idle"),
    want' = want.set(r, id),
    got' = got.set(r, None),
    slotId' = slotId, slotKey' = slotKey,
  }

  action step = {
    nondet r = Requests.oneOf()
    nondet id = Ids.oneOf()
    nondet ok = Set(true, false).oneOf()
    any { Look(r), Derive(r, ok), Store(r), Again(r, id) }
  }

  // What a test of the code runs (TestSignerCacheFollowsSpec): the same
  // steps, from the one start a test can set up.
  action historyInit = all {
    slotId' = None, slotKey' = None,
    pc' = Requests.mapBy(_ => "idle"),
    want' = Requests.mapBy(_ => "a"),
    got' = Requests.mapBy(_ => None),
  }
  action historyStep = step

  // The slot holds an id with that id's key, never another's.
  invariant SlotIsConsistent = slotId != None implies slotKey == KeyOf(slotId)

  // A request is handed the key of the credential it asked for, or none: not
  // the key of another access key that shares the slot, and not the key of a
  // secret since rotated.
  invariant OwnKeyOnly = Requests.forall(r => Set(None, KeyOf(want.get(r))).contains(got.get(r)))
}
