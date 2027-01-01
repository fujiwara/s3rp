// The circuit breaker of s3gw/breaker.go (ConsecutiveFailures), under any
// number of concurrent attempts against a backend whose health changes at
// will, with attempts abandoned unreported.
//
// What each event does in each state is BreakerSteps, written out from the
// Go table. This module adds what the table does not hold: the clock, the
// failure count, which event a call is (Allow and Report in breaker.go),
// and the attempts in flight.
module Breaker {
  import BreakerTable.* from "./BreakerTable"

  // consecutive failures that open the breaker
  pure val N = 2
  // in ticks of the clock
  pure val Cooldown = 2
  // attempts admitted and not yet reported
  pure val MaxInflight = 3

  // "closed", "open" or "half-open"
  var state: str
  // consecutive failures counted while closed
  var failures: int
  // ticks since mark was stamped, counted up to Cooldown
  var age: int
  // attempts admitted, their outcome not reported yet
  var inflight: int
  // whether the backend answers now
  var healthy: bool
  // not in the code: what the properties are stated with
  // ticks since it last opened, up to Cooldown
  var sinceOpened: int
  // ticks since an attempt was last admitted while not closed, up to Cooldown
  var sinceGated: int
  // an attempt was admitted while not closed sooner than Cooldown after either
  var early: bool
  // failures reported since the last success, up to N
  var streak: int
  // what the last step was
  var last: str

  pure val States = Set("closed", "open", "half-open")
  pure val Events = Set("allow-early", "allow-due", "success", "failure", "failure-tripping")

  // The table the model runs on. Each mutant here is the table with one step
  // changed, which a property must notice.
  //goint:mutant a state has no step for an event
  //@breaks TableIsTotal
  //@- BreakerSteps
  //@+ BreakerSteps.filter(t => (t.from, t.event) != ("half-open", "failure-tripping"))

  //goint:mutant a closed breaker refuses
  //@breaks ClosedAdmits
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("closed", "allow-early")) { ...t, admit: false } else t)

  //goint:mutant a probe that is never reported wedges it half-open
  //@breaks ProbeComes, Recovers
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("half-open", "allow-due")) { ...t, admit: false } else t)

  //goint:mutant an answer to an attempt admitted before it opened is ignored
  //@breaks SuccessCloses
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("open", "success")) { ...t, to: "open" } else t)

  //goint:mutant a failed probe closes it
  //@breaks OnlySuccessCloses
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("half-open", "failure")) { ...t, to: "closed" } else t)

  //goint:mutant a stale failure puts the probe off
  //@breaks StaleFailureIsNoNews
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("open", "failure")) { ...t, stamp: true } else t)

  //goint:mutant a failed probe does not start a cooldown
  //@breaks FailedProbeReopens
  //@- BreakerSteps
  //@+ BreakerSteps.map(t => if ((t.from, t.event) == ("half-open", "failure")) { ...t, stamp: false } else t)
  pure val Steps = BreakerSteps

  pure val stepOf = Steps.map(t => ((t.from, t.event), t)).setToMap()
  pure def Step(s, e) = stepOf.get((s, e))
  pure def Saturated(n) = if (n < Cooldown) n + 1 else Cooldown

  action init = all {
    state' = "closed", failures' = 0, age' = Cooldown, inflight' = 0,
    nondet h = Set(true, false).oneOf()
    healthy' = h,
    sinceOpened' = Cooldown, sinceGated' = Cooldown, early' = false, streak' = 0, last' = "none",
  }

  // ConsecutiveFailures.step: carry out what the table gives.
  action Take(e) = {
    val t = Step(state, e)
    all {
      state' = t.to,

      //goint:mutant a change of state keeps the failure count
      //@breaks FailuresCounted
      //@- else if (t.to != state or e == "success") 0
      //@+ else if (e == "success") 0
      failures' = if (t.count) failures + 1 else if (t.to != state or e == "success") 0 else failures,
      age' = if (t.stamp) 0 else age,
      sinceOpened' = if (t.to == "open" and state != "open") 0 else sinceOpened,
    }
  }

  // Allow: the cooldown is measured from mark, and not at all while closed.
  action Allow = {
    //goint:mutant an open breaker admits before the cooldown
    //@breaks OneProbePerCooldown
    //@- state != "closed" and age >= Cooldown
    //@+ state != "closed"
    val e = if (state != "closed" and age >= Cooldown) "allow-due" else "allow-early"
    val t = Step(state, e)
    val gated = t.admit and state != "closed"
    //goint:answer t.admit
    all {
      t.admit implies inflight < MaxInflight,
      Take(e),
      inflight' = if (t.admit) inflight + 1 else inflight,
      early' = if (gated) (early or sinceOpened < Cooldown or sinceGated < Cooldown) else early,
      sinceGated' = if (gated) 0 else sinceGated,
      last' = if (t.admit) "admitted" else "refused",
      healthy' = healthy, streak' = streak,
    }
  }

  // Report: an attempt in flight ends, with what the backend does now.
  action Report = {
    //goint:mutant the breaker opens one failure late
    //@breaks OpensAfterN
    //@- failures + 1 >= N
    //@+ failures >= N
    val e = if (healthy) "success" else if (failures + 1 >= N) "failure-tripping" else "failure"
    all {
      inflight > 0,
      inflight' = inflight - 1,
      Take(e),
      streak' = if (healthy) 0 else if (streak < N) streak + 1 else N,
      last' = if (healthy) "success" else "failure",
      healthy' = healthy, sinceGated' = sinceGated, early' = early,
    }
  }

  // The client abandoned an attempt: the breaker is never told.
  action Abandon = all {
    inflight > 0,
    inflight' = inflight - 1,
    last' = "abandoned",
    state' = state, failures' = failures, age' = age, healthy' = healthy,
    sinceOpened' = sinceOpened, sinceGated' = sinceGated, early' = early, streak' = streak,
  }

  action Tick = all {
    age' = Saturated(age), sinceOpened' = Saturated(sinceOpened), sinceGated' = Saturated(sinceGated),
    last' = "tick",
    state' = state, failures' = failures, inflight' = inflight, healthy' = healthy, early' = early, streak' = streak,
  }

  action Flip = all {
    healthy' = not(healthy), last' = "flip",
    state' = state, failures' = failures, age' = age, inflight' = inflight,
    sinceOpened' = sinceOpened, sinceGated' = sinceGated, early' = early, streak' = streak,
  }

  action step = any { Allow, Report, Abandon, Tick, Flip }

  // What a test of the code runs (TestBreakerFollowsSpec): the same steps,
  // from the one start a test can set up.
  action historyInit = all {
    state' = "closed", failures' = 0, age' = Cooldown, inflight' = 0, healthy' = true,
    sinceOpened' = Cooldown, sinceGated' = Cooldown, early' = false, streak' = 0, last' = "none",
  }
  action historyStep = step

  val vars = (state, failures, age, inflight, healthy, sinceOpened, sinceGated, early, streak, last)

  // The table is total, and a function of state and event.
  invariant TableIsTotal = tuples(States, Events).forall(k =>
    Steps.filter(t => (t.from, t.event) == k).size() == 1)

  // Failures are counted while closed only, and never reach N there.
  invariant FailuresCounted = failures < N and (state != "closed" implies failures == 0)

  // N failures in a row open it: while it is closed, fewer were reported
  // since the last success.
  invariant OpensAfterN = state == "closed" implies streak < N

  // While not closed, nothing is admitted inside a cooldown of its opening,
  // and no two attempts inside one cooldown of each other: the probe.
  invariant OneProbePerCooldown = not(early)

  // A closed breaker refuses nothing.
  invariant ClosedAdmits = Set("allow-early", "allow-due").forall(e => Step("closed", e).admit)

  // It cannot wedge: open or half-open, the next cooldown brings a probe,
  // whatever became of the one before.
  invariant ProbeComes = Set("open", "half-open").forall(s => Step(s, "allow-due").admit)

  // An attempt the backend answered closes it, whenever it was admitted, and
  // nothing else does.
  temporal SuccessCloses = always((next(last) == "success" implies next(state) == "closed").orKeep(vars))
  temporal OnlySuccessCloses = always((state != "closed" and next(state) == "closed" implies next(last) == "success").orKeep(vars))

  // A failure of an attempt admitted before it opened is not news: it does
  // not put the probe off.
  temporal StaleFailureIsNoNews = always((state == "open" and next(last) == "failure" implies next(state) == "open" and next(age) == age).orKeep(vars))

  // A probe that fails opens it again, for another cooldown.
  temporal FailedProbeReopens = always((state == "half-open" and next(last) == "failure" implies next(state) == "open" and next(age) == 0).orKeep(vars))

  // Attempts keep coming, time passes, and a probe is not abandoned for ever.
  temporal Fairness = weakFair(Allow, vars) and weakFair(Tick, vars) and strongFair(Report, vars)

  // A backend that stays up is not kept shut out.
  temporal Recovers = Fairness implies (eventually(always(healthy)) implies eventually(always(state == "closed")))
}
