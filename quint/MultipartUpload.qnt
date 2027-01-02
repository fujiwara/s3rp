// Multipart uploads to one key of a localbackend bucket
// (s3gw/localbackend/multipart.go), with requests in every order: parts
// uploaded while the upload is completed or aborted under them, the same
// request twice, an id that was never issued.
//
// An upload's life is UploadSteps, written out from the Go table
// (uploadTransitions). This module adds the parts, the two steps of
// UploadPart — the body is read outside the lock, the part stored under it —
// and what each request is answered.
module MultipartUpload {
  import UploadTable.* from "./UploadTable"

  // upload ids
  pure val Uploads = Set("u1", "u2")
  // part numbers
  pure val Parts = Set(1, 2)
  // UploadPart requests in flight at once
  pure val Requests = Set("r1", "r2")
  // no upload
  pure val None = "none"

  // each upload's state: "unknown", "open" or "finished"
  var ust: str -> str
  // the part numbers each open upload holds
  var parts: str -> Set[int]
  // each UploadPart request: the upload and the part whose body it is
  // reading, or None
  var reading: str -> (str, int)
  // not in the code: what the properties are stated with
  // the uploads that made an object, and of which parts
  var objects: Set[(str, Set[int])]
  // how each upload ended: "no", "completed" or "aborted"
  var ended: str -> str
  // the last request, its upload and what it was answered
  var asked: str
  var askedOf: str
  var answer: str

  pure val Idle = (None, 0)

  // The table the model runs on. Each mutant here is the table changed, which
  // a property must notice.
  //goint:mutant a state has two steps for an event
  //@breaks TableIsAFunction
  //@- UploadSteps
  //@+ UploadSteps.union(Set({ from: "open", event: "used", to: "finished" }))

  //goint:mutant the table names a state that is none
  //@breaks TypeOK
  //@- UploadSteps
  //@+ UploadSteps.map(t => if ((t.from, t.event) == ("unknown", "created")) { ...t, to: "opened" } else t)

  //goint:mutant aborting an upload that ended opens it again
  //@breaks EndedStays, StateIsHistory
  //@- UploadSteps
  //@+ UploadSteps.map(t => if ((t.from, t.event) == ("finished", "aborted")) { ...t, to: "open" } else t)

  //goint:mutant an upload that ended is completed again
  //@breaks OneObject, Answers
  //@- UploadSteps
  //@+ UploadSteps.union(Set({ from: "finished", event: "completed", to: "finished" }))

  //goint:mutant aborting an id that never was succeeds
  //@breaks Answers
  //@- UploadSteps
  //@+ UploadSteps.union(Set({ from: "unknown", event: "aborted", to: "unknown" }))
  pure val Steps = UploadSteps

  pure val toOf = Steps.map(t => ((t.from, t.event), t.to)).setToMap()

  // bucket.findUpload: a request the table has no step for is NoSuchUpload.
  pure def Has(s, e) = toOf.keys().contains((s, e))
  pure def To(s, e) = if (Has(s, e)) toOf.get((s, e)) else s

  action init = all {
    ust' = Uploads.mapBy(_ => "unknown"),
    parts' = Uploads.mapBy(_ => Set()),
    reading' = Requests.mapBy(_ => Idle),
    objects' = Set(),
    ended' = Uploads.mapBy(_ => "no"),
    asked' = "none", askedOf' = None, answer' = "ok",
  }

  action Answer(request, u, ok) = all {
    asked' = request, askedOf' = u, answer' = if (ok) "ok" else "NoSuchUpload",
  }
  action keepAnswer = all { asked' = asked, askedOf' = askedOf, answer' = answer }

  // CreateMultipartUpload issues an id that was never used.
  action Create(u) = all {
    Has(ust.get(u), "created"),
    ust' = ust.set(u, To(ust.get(u), "created")),
    Answer("create", u, true),
    parts' = parts, reading' = reading, objects' = objects, ended' = ended,
  }

  // UploadPart looks the upload up, then reads the body without the lock.
  action PartBegin(r, u, p) = all {
    reading.get(r) == Idle,
    if (Has(ust.get(u), "used")) all {
      reading' = reading.set(r, (u, p)),
      keepAnswer,
    } else all {
      Answer("part", u, false),
      reading' = reading,
    },
    ust' = ust, parts' = parts, objects' = objects, ended' = ended,
  }

  // The body is read: under the lock again, the upload may have ended.
  action PartEnd(r) = {
    val u = reading.get(r)._1
    val p = reading.get(r)._2

    //goint:mutant a part is stored without looking the upload up again
    //@breaks EndedIsClosed, Answers
    //@- Has(ust.get(u), "used")
    //@+ true
    val found = Has(ust.get(u), "used")
    all {
      reading.get(r) != Idle,
      parts' = if (found) parts.set(u, parts.get(u).union(Set(p))) else parts,
      ust' = if (found) ust.set(u, To(ust.get(u), "used")) else ust,
      Answer("part", u, found),
      reading' = reading.set(r, Idle),
      objects' = objects, ended' = ended,
    }
  }

  // The body cannot be read: nothing is stored and nothing is looked up again.
  action PartFails(r) = all {
    reading.get(r) != Idle,
    reading' = reading.set(r, Idle),
    ust' = ust, parts' = parts, objects' = objects, ended' = ended, keepAnswer,
  }

  // CompleteMultipartUpload names parts; with one missing it changes nothing.
  action Complete(u, named) = {
    val found = Has(ust.get(u), "completed")

    //goint:mutant an upload is completed of parts it does not hold
    //@breaks ObjectOfItsParts
    //@- named.subseteq(parts.get(u))
    //@+ true
    val held = named.subseteq(parts.get(u))
    all {
      named != Set(),
      ust' = if (found and held) ust.set(u, To(ust.get(u), "completed")) else ust,
      objects' = if (found and held) objects.union(Set((u, named))) else objects,
      ended' = if (found and held) ended.set(u, "completed") else ended,
      asked' = "complete", askedOf' = u,
      answer' = if (not(found)) "NoSuchUpload" else if (held) "ok" else "InvalidPart",
      parts' = parts, reading' = reading,
    }
  }

  action Abort(u) = {
    val found = Has(ust.get(u), "aborted")
    all {
      //goint:mutant an abort is not recorded
      //@breaks StateIsHistory
      //@- found and ust.get(u) == "open"
      //@+ false
      ended' = if (found and ust.get(u) == "open") ended.set(u, "aborted") else ended,
      ust' = if (found) ust.set(u, To(ust.get(u), "aborted")) else ust,
      Answer("abort", u, found),
      parts' = parts, reading' = reading, objects' = objects,
    }
  }

  // GetPart reads and changes nothing. An upload that ended is read through
  // the version it made, which an aborted one never did and which may since
  // have been replaced or deleted — not modeled, so a completed upload is
  // answered either way.
  action Read(u) = all {
    if (Has(ust.get(u), "read") and ended.get(u) != "aborted") {
      nondet ok = (if (ust.get(u) == "open") Set(true) else Set(true, false)).oneOf()
      Answer("read", u, ok)
    } else Answer("read", u, false),
    ust' = ust, parts' = parts, reading' = reading, objects' = objects, ended' = ended,
  }

  action step = any {
    nondet u = Uploads.oneOf()
    any { Create(u), Abort(u), Read(u) },
    nondet u = Uploads.oneOf()
    nondet named = Parts.powerset().oneOf()
    Complete(u, named),
    nondet r = Requests.oneOf()
    nondet u = Uploads.oneOf()
    nondet p = Parts.oneOf()
    PartBegin(r, u, p),
    nondet r = Requests.oneOf()
    any { PartEnd(r), PartFails(r) },
  }

  val vars = (ust, parts, reading, objects, ended, asked, askedOf, answer)

  // No two steps of the table are of one state and event.
  invariant TableIsAFunction = Steps.forall(t => Steps.forall(u =>
    (t.from == u.from and t.event == u.event) implies t == u))

  invariant TypeOK = and {
    Uploads.forall(u => Set("unknown", "open", "finished").contains(ust.get(u))),
    Uploads.forall(u => parts.get(u).subseteq(Parts)),
    Requests.forall(r => reading.get(r) == Idle or tuples(Uploads, Parts).contains(reading.get(r))),
    objects.forall(o => Uploads.contains(o._1) and o._2.subseteq(Parts)),
    Uploads.forall(u => Set("no", "completed", "aborted").contains(ended.get(u))),
  }

  // The books and the history agree.
  invariant StateIsHistory = Uploads.forall(u => and {
    ust.get(u) == "finished" iff ended.get(u) != "no",
    ust.get(u) == "unknown" implies parts.get(u) == Set(),
  })

  // An upload makes at most one object, and an aborted one none.
  invariant OneObject = Uploads.forall(u => and {
    objects.filter(o => o._1 == u).size() <= 1,
    objects.exists(o => o._1 == u) iff ended.get(u) == "completed",
  })

  // An object is made of parts its upload held when it was completed.
  invariant ObjectOfItsParts = objects.forall(o => o._2 != Set() and o._2.subseteq(parts.get(o._1)))

  // An upload that ended takes no part, whenever the part's body arrives —
  // and none it held is replaced.
  temporal EndedIsClosed = always(Uploads.forall(u =>
    ust.get(u) == "finished" implies next(parts).get(u) == parts.get(u)).orKeep(vars))

  // Nothing comes back: an upload that ended stays ended.
  temporal EndedStays = always(Uploads.forall(u =>
    ust.get(u) == "finished" implies next(ust).get(u) == "finished").orKeep(vars))

  // Aborting an upload that ended succeeds; aborting an id that never was
  // does not, a read is answered for an open upload and may be for a
  // completed one, and every other request on anything but an open upload is
  // NoSuchUpload.
  temporal Answers = always(Uploads.forall(u => next(askedOf) == u implies and {
    next(asked) == "abort" implies (next(answer) == "ok" iff ust.get(u) != "unknown"),
    (Set("part", "complete").contains(next(asked)) and next(answer) == "ok") implies ust.get(u) == "open",
    (next(asked) == "read" and next(answer) == "ok") implies (ust.get(u) == "open" or ended.get(u) == "completed"),
    (next(asked) == "read" and ust.get(u) == "open") implies next(answer) == "ok",
  }).orKeep((asked, askedOf, answer)))
}
