// Browser POST uploads to one key of an unversioned bucket
// (s3gw/postobject.go), some of them smaller than the minimum of their
// policy's content-length-range — which is known only where the body ends.
//
// The gateway refuses such an upload by failing the body where it ends, so
// the backend's write fails with it. It used to let the write finish and
// delete the object afterwards (Compensate): two more states, in which an
// object the policy did not permit was there, and from which the delete
// took whatever was at the key by then.
module PostUploadDesign {
  // true is write-then-delete, as it once was: checked to fail
  // (PostUploadCompensating)
  const Compensate: bool

  // concurrent uploads to the key
  pure val Uploads = Set("u1", "u2", "u3")
  // those under their policy's minimum
  pure val Small = Set("u1", "u2")
  // no object at the key
  pure val None = "none"

  // the upload whose object is at the key, or None
  var key: str
  // each upload: "sending", "stored", "done" or "refused"
  var pc: str -> str
  // the upload that took the last step
  var actor: str

  action init = all {
    key' = None,
    pc' = Uploads.mapBy(u => "sending"),
    actor' = None,
  }

  // The body ends. The backend stores the object unless the body failed.
  action Finish(u) = all {
    pc.get(u) == "sending",
    actor' = u,
    if (Small.contains(u) and not(Compensate)) all {
      pc' = pc.set(u, "refused"),
      key' = key,
    } else all {
      key' = u,
      pc' = pc.set(u, if (Small.contains(u)) "stored" else "done"),
    },
  }

  // Compensate: the stored object turned out too small, and is deleted — or
  // the delete fails, which nothing looked at.
  action Undo(u) = all {
    pc.get(u) == "stored",
    actor' = u,
    pc' = pc.set(u, "refused"),
    nondet k = Set(None, key).oneOf()
    key' = k,
  }

  action step = {
    nondet u = Uploads.oneOf()
    any { Finish(u), Undo(u) }
  }

  // An object the policy did not permit is never at the key.
  invariant NothingSmallStored = not(Small.contains(key))

  // An upload that is refused changes nothing: it does not take away what
  // another request wrote.
  temporal RefusedChangesNothing =
    always((Small.contains(next(actor)) implies next(key) == key).orKeep((key, pc, actor)))
}

// The gateway as it is.
module PostUpload {
  import PostUploadDesign(Compensate = false).*
}

// Write-then-delete, as it was: an undersized object is at the key for a
// while.
module PostUploadCompensating {
  import PostUploadDesign(Compensate = true).*
}
