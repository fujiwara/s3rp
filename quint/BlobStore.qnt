// The directory of a localbackend made by Open (s3gw/localbackend:
// content.go, persist.go): blob files, the meta.json that names them, and
// the books kept of them in memory — with writes, deletes, downloads and
// flushes interleaved in every order, a meta.json that cannot be written,
// and the process stopping at any step and being opened again.
//
// A blob's life in the books is BlobSteps, written out from the Go table
// (blobTransitions). This module adds the files, the state in memory and
// on disk, and the steps of a write (ingest, release) and of a flush.
module BlobStore {
  import BlobTable.* from "./BlobTable"

  // blob ids
  pure val Blobs = Set("b1", "b2", "b3")
  // requests that upload a body
  pure val Writers = Set("w1", "w2")
  // response bodies reading one blob at a time
  pure val MaxReaders = 1
  // no blob
  pure val None = "none"

  // the books: each blob's state (blob.state)
  var st: str -> str
  // the directory: "none", "temp" (a tmp- name) or "named"
  var file: str -> str
  // the blobs the state in memory refers to
  var mem: Set[str]
  // the blobs meta.json names
  var disk: Set[str]
  // the state changed since it was last snapshot
  var dirty: bool
  // response bodies reading each blob
  var readers: str -> int
  // each writer: where it is, and the blob it holds, or None
  var wpc: str -> str
  var wb: str -> str
  // the flush: "idle", "write" or "remove"
  var fpc: str
  // the snapshot a flush is writing
  var fsnap: Set[str]

  pure val States = Set("new", "pending", "stored", "garbage", "removed")

  // The table the model runs on. Each mutant here is the table changed, which
  // a property must notice.
  //goint:mutant a state has two steps for an event
  //@breaks TableIsAFunction
  //@- BlobSteps
  //@+ BlobSteps.union(Set({ from: "new", event: "ingested", to: "stored" }))

  //goint:mutant the blob of a write in progress is taken for garbage
  //@breaks PendingIsKept
  //@- BlobSteps
  //@+ BlobSteps.union(Set({ from: "pending", event: "dropped", to: "garbage" }))
  pure val Steps = BlobSteps

  pure val toOf = Steps.map(t => ((t.from, t.event), t.to)).setToMap()

  // blob.advance: an event that does not happen in a state leaves it.
  pure def After(s, e) = if (toOf.keys().contains((s, e))) toOf.get((s, e)) else s

  action init = all {
    st' = Blobs.mapBy(_ => "new"),
    file' = Blobs.mapBy(_ => "none"),
    mem' = Set(), disk' = Set(), dirty' = false,
    readers' = Blobs.mapBy(_ => 0),
    wpc' = Writers.mapBy(_ => "idle"),
    wb' = Writers.mapBy(_ => None),
    fpc' = "idle", fsnap' = Set(),
  }

  // The flush removes files under the write lock, which a request that reads
  // or changes the state waits for.
  val Unlocked = fpc != "remove"

  def Held(w) = wb.get(w)

  // A write: PutObject, UploadPart.

  // ingest: the body goes to a temporary file.
  action WCreate(w) = {
    nondet b = Blobs.oneOf()
    all {
      wpc.get(w) == "idle",
      st.get(b) == "new" and file.get(b) == "none",
      Writers.forall(v => wb.get(v) != b),
      file' = file.set(b, "temp"),
      wb' = wb.set(w, b),
      wpc' = wpc.set(w, "temp"),
      st' = st, mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, fpc' = fpc, fsnap' = fsnap,
    }
  }

  // ingest: reading the body failed.
  action WCopyFails(w) = all {
    wpc.get(w) == "temp",
    file' = file.set(Held(w), "none"),
    wpc' = wpc.set(w, "idle"),
    wb' = wb.set(w, None),
    st' = st, mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, fpc' = fpc, fsnap' = fsnap,
  }

  // ingest: the blob goes into the books before the file has its name.
  action WRegister(w) = all {
    wpc.get(w) == "temp",
    st' = st.set(Held(w), After(st.get(Held(w)), "ingested")),
    wpc' = wpc.set(w, "registered"),
    file' = file, mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  action WRename(w) = all {
    wpc.get(w) == "registered",
    file' = file.set(Held(w), "named"),
    wpc' = wpc.set(w, "named"),
    st' = st, mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  action WRenameFails(w) = all {
    wpc.get(w) == "registered",

    //goint:mutant a blob whose file could not be named stays in the books
    //@breaks BooksSound
    //@- After(st.get(Held(w)), "abandoned")
    //@+ st.get(Held(w))
    st' = st.set(Held(w), After(st.get(Held(w)), "abandoned")),
    file' = file.set(Held(w), "none"),
    wpc' = wpc.set(w, "idle"),
    wb' = wb.set(w, None),
    mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, fpc' = fpc, fsnap' = fsnap,
  }

  // Under the write lock: the state comes to refer to the blob.
  action WCommit(w) = all {
    //goint:mutant the state refers to a blob before its file has its name
    //@breaks MemSound, SnapshotSound
    //@- wpc.get(w) == "named"
    //@+ wpc.get(w) == "registered"
    wpc.get(w) == "named" and Unlocked,
    mem' = mem.union(Set(Held(w))),
    dirty' = true,
    wpc' = wpc.set(w, "committed"),
    st' = st, file' = file, disk' = disk, readers' = readers, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  // The write is refused instead: a digest, a precondition, a bucket gone.
  action WReject(w) = all {
    wpc.get(w) == "named" and Unlocked,
    nondet d = Set(dirty, true).oneOf()
    dirty' = d,
    wpc' = wpc.set(w, "rejected"),
    st' = st, file' = file, mem' = mem, disk' = disk, readers' = readers, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  // release: the write is over.
  action WRelease(w) = all {
    any {
      all {
        wpc.get(w) == "committed",
        st' = st.set(Held(w), After(st.get(Held(w)), "committed")),
        file' = file,
      },
      all {
        wpc.get(w) == "rejected",
        st' = st.set(Held(w), After(st.get(Held(w)), "abandoned")),
        file' = file.set(Held(w), "none"),
      },
    },
    wpc' = wpc.set(w, "idle"),
    wb' = wb.set(w, None),
    mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, fpc' = fpc, fsnap' = fsnap,
  }

  // The state stops referring to a blob: a delete, an overwrite, an abort.
  // (A copy, or the completion of an upload, refers again to blobs the state
  // refers to already, which changes nothing here.)
  action Unref(b) = all {
    Unlocked,
    mem.contains(b),
    mem' = mem.exclude(Set(b)),
    dirty' = true,
    st' = st, file' = file, disk' = disk, readers' = readers, wpc' = wpc, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  // GetObject opens a body under the read lock, and reads it afterwards.
  action OpenReader(b) = all {
    Unlocked,
    mem.contains(b),

    //goint:mutant a blob is read by any number of responses
    //@breaks TypeOK
    //@- readers.get(b) < MaxReaders
    //@+ true
    readers.get(b) < MaxReaders,
    readers' = readers.set(b, readers.get(b) + 1),
    st' = st, file' = file, mem' = mem, disk' = disk, dirty' = dirty, wpc' = wpc, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  action CloseReader(b) = all {
    readers.get(b) > 0,
    readers' = readers.set(b, readers.get(b) - 1),
    st' = st, file' = file, mem' = mem, disk' = disk, dirty' = dirty, wpc' = wpc, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  // flush, one at a time.

  // Under the write lock: the snapshot, and what it no longer refers to.
  action FlushBegin = all {
    fpc == "idle",
    if (dirty) all {
      dirty' = false,
      fsnap' = mem,

      //goint:mutant a flush takes for garbage a blob the state refers to
      //@breaks GarbageIsForgotten
      //@- if (mem.contains(b))
      //@+ if (false)
      st' = Blobs.mapBy(b => if (mem.contains(b)) st.get(b) else After(st.get(b), "dropped")),
      fpc' = "write",
    } else all {
      fpc' = "remove",
      dirty' = dirty, fsnap' = fsnap, st' = st,
    },
    file' = file, mem' = mem, disk' = disk, readers' = readers, wpc' = wpc, wb' = wb,
  }

  // writeMeta replaces meta.json as a whole, or fails and leaves it.
  action FlushWrite = all {
    fpc == "write",
    any {
      all { disk' = fsnap, fpc' = "remove", dirty' = dirty },
      all { dirty' = true, fpc' = "idle", disk' = disk },
    },
    st' = st, file' = file, mem' = mem, readers' = readers, wpc' = wpc, wb' = wb, fsnap' = fsnap,
  }

  // Under the write lock: a garbage file no response reads is removed.
  action FlushRemove(b) = all {
    //goint:mutant a file is removed before the meta.json that no longer names it is written
    //@breaks DiskSound
    //@- fpc == "remove"
    //@+ fpc != "idle"
    fpc == "remove",
    st.get(b) == "garbage",

    //goint:mutant a file is removed under a response reading it
    //@breaks ReaderSafe
    //@- readers.get(b) == 0
    //@+ true
    readers.get(b) == 0,
    file' = file.set(b, "none"),
    st' = st.set(b, After(st.get(b), "collected")),
    mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, wpc' = wpc, wb' = wb, fpc' = fpc, fsnap' = fsnap,
  }

  // The flush ends, having removed what it could.
  action FlushEnd = all {
    fpc == "remove",
    fpc' = "idle",
    st' = st, file' = file, mem' = mem, disk' = disk, dirty' = dirty, readers' = readers, wpc' = wpc, wb' = wb, fsnap' = fsnap,
  }

  // The process stops here, whatever it was doing, and Open loads the
  // directory: temporary files and files meta.json does not name are
  // removed, and the state is what meta.json says.
  def Restored(b) = file.get(b) == "named" and disk.contains(b)

  action CrashAndOpen = all {
    file' = Blobs.mapBy(b => if (Restored(b)) "named" else "none"),
    st' = Blobs.mapBy(b => if (Restored(b)) After("new", "restored") else "new"),
    mem' = disk,
    dirty' = false,
    readers' = Blobs.mapBy(_ => 0),
    wpc' = Writers.mapBy(_ => "idle"),
    wb' = Writers.mapBy(_ => None),
    fpc' = "idle",
    fsnap' = Set(),
    disk' = disk,
  }

  action step = any {
    nondet w = Writers.oneOf()
    any {
      WCreate(w), WCopyFails(w), WRegister(w), WRename(w),
      WRenameFails(w), WCommit(w), WReject(w), WRelease(w),
    },
    nondet b = Blobs.oneOf()
    any { Unref(b), OpenReader(b), CloseReader(b), FlushRemove(b) },
    FlushBegin, FlushWrite, FlushEnd,
    CrashAndOpen,
  }

  // No two steps of the table are of one state and event.
  invariant TableIsAFunction = Steps.forall(t => Steps.forall(u =>
    (t.from == u.from and t.event == u.event) implies t == u))

  invariant TypeOK = and {
    Blobs.forall(b => States.contains(st.get(b))),
    Blobs.forall(b => Set("none", "temp", "named").contains(file.get(b))),
    mem.subseteq(Blobs),
    disk.subseteq(Blobs),
    Blobs.forall(b => 0 <= readers.get(b) and readers.get(b) <= MaxReaders),
    Writers.forall(w => Set("idle", "temp", "registered", "named", "committed", "rejected").contains(wpc.get(w))),
    Writers.forall(w => Blobs.union(Set(None)).contains(wb.get(w))),
    Set("idle", "write", "remove").contains(fpc),
    fsnap.subseteq(Blobs),
  }

  // Whenever the process stops, the directory is one Open can load: every
  // blob meta.json names is there. A blob is on disk before meta.json names
  // it, and is removed only after a meta.json that does not.
  invariant DiskSound = disk.forall(b => file.get(b) == "named")

  // So is every blob a snapshot about to be written names.
  invariant SnapshotSound = fpc == "write" implies fsnap.forall(b => file.get(b) == "named")

  // The state in memory refers only to blobs that are there, and no file is
  // removed under a response body reading it.
  invariant MemSound = mem.forall(b => file.get(b) == "named" and Set("pending", "stored").contains(st.get(b)))
  invariant ReaderSafe = Blobs.forall(b => readers.get(b) > 0 implies file.get(b) == "named")

  // The books are true of the directory.
  invariant BooksSound = Blobs.forall(b => and {
    st.get(b) == "pending" implies Set("temp", "named").contains(file.get(b)),
    Set("stored", "garbage").contains(st.get(b)) implies file.get(b) == "named",
  })

  // A blob taken for garbage is never referred to again — which is what
  // allows deciding it under the lock and removing it later.
  invariant GarbageIsForgotten = Blobs.forall(b =>
    st.get(b) == "garbage" implies (not(mem.contains(b)) and (fpc == "write" implies not(fsnap.contains(b)))))

  // A blob of a write in progress is never taken for garbage.
  invariant PendingIsKept = Writers.forall(w =>
    Set("registered", "named", "committed", "rejected").contains(wpc.get(w)) implies st.get(Held(w)) == "pending")
}
