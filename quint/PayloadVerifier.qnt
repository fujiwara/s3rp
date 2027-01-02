// The check of a request body against the SHA-256 the client signed in
// x-amz-content-sha256 (payloadVerifier in s3gw/proxy.go). The body is what
// arrives, not what was signed: altered on the way, cut short, or failing.
//
// The phases are PayloadSteps, written out from the Go table. This module
// adds the lengths, which event a Read comes to (payloadVerifier.Read), and
// what the consumer — the upload to the backend — was handed.
module PayloadVerifier {
  import PayloadTable.* from "./PayloadTable"

  // the signed Content-Length
  pure val Declared = 3

  // "reading", "verified" or "refused"
  var phase: str
  // of the declared length, not read yet
  var remaining: int
  // the body as it arrives
  // bytes still to come; net/http ends it at Content-Length
  var left: int
  // a byte read so far is not the one that was signed
  var altered: bool
  // not in the code: what the consumer saw
  // bytes handed out
  var delivered: int
  // a Read reported the end of the body
  var ended: bool

  pure val Phases = Set("reading", "verified", "refused")

  // The table the model runs on. Each mutant here is the table changed, which
  // a property must notice.
  //goint:mutant a phase has two steps for an event
  //@breaks TableIsAFunction
  //@- PayloadSteps
  //@+ PayloadSteps.union(Set({ from: "reading", event: "more", to: "verified" }))

  //goint:mutant a refused body is read on
  //@breaks RefusalIsFinal
  //@- PayloadSteps
  //@+ PayloadSteps.map(t => if ((t.from, t.event) == ("refused", "more")) { ...t, to: "reading" } else t)
  pure val Steps = PayloadSteps

  pure val toOf = Steps.map(t => ((t.from, t.event), t.to)).setToMap()

  // payloadVerifier.advance: an event the table does not have refuses the body.
  pure def After(p, e) = if (toOf.keys().contains((p, e))) toOf.get((p, e)) else "refused"

  // The body may be shorter than declared (the client stops), never longer:
  // the "extra" step of the table is not reached here.
  action init = all {
    phase' = "reading",
    remaining' = Declared,

    //goint:mutant a body longer than declared is read
    //@breaks TypeOK
    //@- 0.to(Declared)
    //@+ 0.to(Declared + 1)
    nondet l = 0.to(Declared).oneOf()
    left' = l,
    altered' = false,
    delivered' = 0,
    ended' = false,
  }

  // One Read: n bytes arrive, possibly altered, and with them the end of the
  // body (eof), an error (broken), or neither. A refused verifier does not
  // read the body again.
  action Read(n, tamper, eof, broken) = {
    val nowAltered = altered or (tamper and n > 0)
    val rest = remaining - n
    val complete = rest <= 0 or eof

    // The hash of what was read is the signed one only when it is all of
    // the declared length, unaltered.
    //goint:mutant an altered body matches
    //@breaks FullIsSigned, VerifiedIsWhole
    //@- not(nowAltered) and
    //@+ true and
    val unaltered = not(nowAltered) and true

    //goint:mutant a body cut short matches
    //@breaks VerifiedIsWhole
    //@- rest == 0
    //@+ true
    val whole = rest == 0
    val event =
      if (phase == "verified") (if (n > 0) "extra" else "end")
      else if (complete) (if (unaltered and whole) "matched" else "mismatched")
      else if (n > 0) "more" else "end"
    val reached = After(phase, event)
    all {
      phase != "refused",
      not(eof and broken),
      eof implies n == left,
      altered' = nowAltered,
      left' = left - n,
      phase' = reached,
      remaining' = if (phase == "verified") remaining else rest,
      delivered' = if (phase == "verified" or reached == "refused") delivered else delivered + n,

      //goint:mutant a refused body is reported to have ended
      //@breaks EndIsVerified
      //@- eof and reached != "refused"
      //@+ eof
      ended' = if (phase == "verified") (ended or (n == 0 and eof)) else (ended or (eof and reached != "refused")),
    }
  }

  action step = {
    nondet n = 0.to(left).oneOf()
    nondet tamper = Set(true, false).oneOf()
    nondet eof = Set(true, false).oneOf()
    nondet broken = Set(true, false).oneOf()
    Read(n, tamper, eof, broken)
  }

  // No two steps of the table are of one phase and event.
  invariant TableIsAFunction = Steps.forall(t => Steps.forall(u =>
    (t.from == u.from and t.event == u.event) implies t == u))

  invariant TypeOK = and {
    Phases.contains(phase),
    0.to(Declared).contains(remaining),
    0.to(Declared).contains(left),
    0.to(Declared).contains(delivered),
  }

  // The bytes that complete the body are handed out only when all of it is
  // what was signed: a consumer holding the declared length holds the
  // signed payload.
  invariant FullIsSigned =
    (Declared > 0 and delivered == Declared) implies (phase == "verified" and not(altered))

  // The body is never reported to have ended unless it was verified: one cut
  // short or altered does not read as a complete one.
  invariant EndIsVerified = ended implies phase == "verified"

  // What is verified is the whole declared length, unaltered.
  invariant VerifiedIsWhole = phase == "verified" implies (remaining == 0 and not(altered))

  // A refusal stays one, whatever a later Read would come to.
  invariant RefusalIsFinal = Steps.forall(t => t.from == "refused" implies t.to == "refused")
}
