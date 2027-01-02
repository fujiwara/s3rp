// How a change to a localbackend made by Open reaches the directory
// (mutate and flusher in s3gw/localbackend/persist.go): a request marks the
// state dirty under the lock and then wakes the flusher through a channel
// that holds one wake-up and drops the rest; the flusher waits for one,
// waits out the delay changes are gathered over, and flushes.
//
// What is checked is that no change is left unwritten for want of a
// wake-up. A flush that cannot write leaves the state dirty until the next
// change, Sync or Close (BlobStore.qnt has that, and what it means for the
// directory); here every flush writes.
module Flusher {
  // requests changing the state at once
  pure val Mutators = Set("m1", "m2")

  // a change is not written yet
  var dirty: bool
  // wake-ups in the channel: 0 or 1
  var wake: int
  // each request: "idle" or "marked" (dirty set, flusher not woken yet)
  var mpc: str -> str
  // the flusher: "waiting", "delaying" or "flushing"
  var fpc: str

  action init = all {
    dirty' = false,
    wake' = 0,
    mpc' = Mutators.mapBy(_ => "idle"),
    fpc' = "waiting",
  }

  // mutate: the change is made and marked under the lock.
  action Mark(m) = all {
    mpc.get(m) == "idle",
    dirty' = true,

    //goint:mutant a request changes the state and wakes nobody
    //@breaks FlushIsComing, Written
    //@- mpc.set(m, "marked")
    //@+ mpc
    mpc' = mpc.set(m, "marked"),
    wake' = wake, fpc' = fpc,
  }

  // mutate: after the lock, a wake-up is sent unless one is waiting already.
  action Wake(m) = all {
    mpc.get(m) == "marked",

    //goint:mutant the channel holds every wake-up
    //@breaks TypeOK
    //@- wake' = 1
    //@+ wake' = wake + 1
    wake' = 1,
    mpc' = mpc.set(m, "idle"),
    dirty' = dirty, fpc' = fpc,
  }

  action Woken = all {
    fpc == "waiting" and wake == 1,
    wake' = 0,
    fpc' = "delaying",
    dirty' = dirty, mpc' = mpc,
  }

  action Delayed = all {
    fpc == "delaying",
    fpc' = "flushing",
    dirty' = dirty, wake' = wake, mpc' = mpc,
  }

  // flush: the snapshot is taken, and dirty cleared, under the lock.
  action Flush = all {
    fpc == "flushing",
    dirty' = false,
    fpc' = "waiting",
    wake' = wake, mpc' = mpc,
  }

  action step = any {
    Woken, Delayed, Flush,
    nondet m = Mutators.oneOf()
    any { Mark(m), Wake(m) },
  }

  val vars = (dirty, wake, mpc, fpc)

  invariant TypeOK = and {
    0.to(1).contains(wake),
    Mutators.forall(m => Set("idle", "marked").contains(mpc.get(m))),
    Set("waiting", "delaying", "flushing").contains(fpc),
  }

  // An unwritten change always has a flush coming: the flusher is on its
  // way, a wake-up is in the channel, or the request that made the change
  // is about to send one.
  invariant FlushIsComing =
    dirty implies (fpc != "waiting" or wake == 1 or Mutators.exists(m => mpc.get(m) == "marked"))

  // The flusher runs, and a request that changed the state gets to send its
  // wake-up.
  temporal Fairness = and {
    weakFair(Woken, vars), weakFair(Delayed, vars), weakFair(Flush, vars),
    Mutators.forall(m => weakFair(Wake(m), vars)),
  }

  // Every change is written.
  temporal Written = Fairness implies always(dirty implies eventually(not(dirty)))
}
