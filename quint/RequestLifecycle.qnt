// One request through the gateway (s3gw/handler.go): the checks it passes
// in order, the record assembled for the observer on the way, and the end
// of it — returned, failed, panicked or aborted, before or after the
// response began, with the client gone or not.
//
// What is done at the end is ReportSteps, written out from the Go table
// (reportTransitions). The order of the checks is transcribed from
// handleRequest, handlePostObject, dispatch and runOp: it is Go's control
// flow, which has no table to write out.
module RequestLifecycle {
  import ReportTable.* from "./ReportTable"

  // whether SetObserver was called
  pure val HasObserver = true

  // "preflight", "post" (browser upload) or "signed"
  var kind: str
  // how far the request has come
  var pc: str
  // what is true of the request
  // its signature (or POST policy signature) verified
  var sigOK: bool
  // its bucket resolved for the requester
  var visible: bool
  // the policies passed
  var allowed: bool
  // the Authorizer admitted it
  var admitted: bool
  // what was done for it
  // a hook was called with its Op
  var hooked: bool
  // a backend was called
  var backend: bool
  // the response began
  var started: bool
  // the client closed the connection
  var gone: bool
  // the failure stems from that (canceled context, body read)
  var stems: bool
  // the record for the observer
  var recKey: bool
  var recIdentity: bool
  var recRoute: bool
  var recOp: bool
  // the end
  // "none" until the handler ends
  var outcome: str
  var startedAtEnd: bool
  // error documents written
  var documents: int
  // times the observer was called
  var observed: int
  // the connection was cut
  var cut: bool
  // recorded as 499 ClientClosedRequest
  var relabeled: bool
  // the reporting itself panicked
  var broke: bool

  pure val Outcomes = Set("returned", "failed", "panicked", "aborted")
  pure val Bools = Set(true, false)

  // The table the model runs on. Each mutant here is the table with one step
  // changed, which a property must notice.
  //goint:mutant an end has no step
  //@breaks TableIsTotal
  //@- ReportSteps
  //@+ ReportSteps.filter(t => (t.outcome, t.response) != ("aborted", "started"))

  //goint:mutant a failure after the response began appends a document
  //@breaks DocumentReplacesNothing, FailureIsTold
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("failed", "started")) { ...t, document: true } else t)

  //goint:mutant a failure is not observed
  //@breaks Observed
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("failed", "pending")) { ...t, observe: false } else t)

  //goint:mutant a failure the client can be told is not told
  //@breaks FailureIsTold
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("failed", "pending")) { ...t, document: false } else t)

  //goint:mutant a panic after the response began leaves the response as it is
  //@breaks PanicIsNotSuccess
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("panicked", "started")) { ...t, abort: false } else t)

  //goint:mutant a hook's abort is observed
  //@breaks AbortIsSilent
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("aborted", "pending")) { ...t, observe: true } else t)

  //goint:mutant a response that returned is cut
  //@breaks CutIsDeliberate
  //@- ReportSteps
  //@+ ReportSteps.map(t => if ((t.outcome, t.response) == ("returned", "started")) { ...t, abort: true } else t)
  pure val Steps = ReportSteps

  pure val stepOf = Steps.map(t => ((t.outcome, t.response), t)).setToMap()
  pure def Step(o, p) = stepOf.get((o, p))
  pure def PhaseOf(s) = if (s) "started" else "pending"

  action init = all {
    nondet k = Set("preflight", "post", "signed").oneOf()
    kind' = k,
    pc' = "received",
    sigOK' = false, visible' = false, allowed' = false, admitted' = false,
    hooked' = false, backend' = false, started' = false,
    gone' = false, stems' = false,
    recKey' = false, recIdentity' = false, recRoute' = false, recOp' = false,
    outcome' = "none", startedAtEnd' = false,
    documents' = 0, observed' = 0, cut' = false, relabeled' = false, broke' = false,
  }

  val Running = not(Set("ended", "finished").contains(pc))

  // The handler ends with o.
  action End(o) = all { outcome' = o, pc' = "ended" }

  action keepFlags = all { sigOK' = sigOK, visible' = visible, allowed' = allowed, admitted' = admitted }
  action keepDone = all { hooked' = hooked, backend' = backend, started' = started }
  action keepClient = all { gone' = gone, stems' = stems }
  action keepRec = all { recKey' = recKey, recIdentity' = recIdentity, recRoute' = recRoute, recOp' = recOp }
  action keepEnd = all {
    startedAtEnd' = startedAtEnd, documents' = documents, observed' = observed,
    cut' = cut, relabeled' = relabeled, broke' = broke,
  }

  // A check refuses the request.
  action Refuse = all { End("failed"), kind' = kind, keepFlags, keepDone, keepClient, keepRec, keepEnd }

  // Any code on the way has a bug.
  action Panic = all { Running, End("panicked"), kind' = kind, keepFlags, keepDone, keepClient, keepRec, keepEnd }

  // The client leaves, whenever it likes.
  action Leave = all {
    Running,
    gone' = true,
    kind' = kind, pc' = pc, keepFlags, keepDone, stems' = stems, keepRec, outcome' = outcome, keepEnd,
  }

  // A CORS preflight is answered without authentication, and reaches nothing.
  action Preflight = all {
    kind == "preflight" and pc == "received",
    any {
      Refuse,
      all {
        nondet s = Bools.oneOf()
        started' = s,
        End("returned"),
        kind' = kind, keepFlags, hooked' = hooked, backend' = backend, keepClient, keepRec, keepEnd,
      },
    },
  }

  // handleRequest: verifyRequest, then the identity goes on the record. A
  // failed verification records the key it claimed, if it named one.
  action Verify = all {
    kind == "signed" and pc == "received",
    any {
      all {
        nondet k = Bools.oneOf()
        recKey' = k,

        //goint:mutant a failed verification records the identity it claimed
        //@breaks IdentityIsProven
        //@- recIdentity' = recIdentity
        //@+ recIdentity' = true
        recIdentity' = recIdentity,
        End("failed"),
        kind' = kind, keepFlags, keepDone, keepClient, recRoute' = recRoute, recOp' = recOp, keepEnd,
      },
      all {
        sigOK' = true,
        recKey' = true, recIdentity' = true,
        pc' = "verified",
        kind' = kind, visible' = visible, allowed' = allowed, admitted' = admitted, keepDone, keepClient,
        recRoute' = recRoute, recOp' = recOp, outcome' = outcome, keepEnd,
      },
    },
  }

  // handleRequest: the operation is named before anything else is checked.
  action Route = all {
    //goint:mutant the operation is named before the signature is verified
    //@breaks RouteIsVerified, OpIsAuthorized, BackendAfterHooks, AllowedIsVerified
    //@- pc == "verified"
    //@+ pc == "received"
    kind == "signed" and pc == "verified",
    any {
      // the path cannot be read
      Refuse,
      all {
        recRoute' = true,
        pc' = "routed",
        kind' = kind, keepFlags, keepDone, keepClient,
        recKey' = recKey, recIdentity' = recIdentity, recOp' = recOp, outcome' = outcome, keepEnd,
      },
    },
  }

  // handlePostObject: a browser upload is named by its shape, then its policy
  // is verified, then the identity goes on the record.
  action PostRoute = all {
    kind == "post" and pc == "received",
    recRoute' = true,
    pc' = "posted",
    kind' = kind, keepFlags, keepDone, keepClient,
    recKey' = recKey, recIdentity' = recIdentity, recOp' = recOp, outcome' = outcome, keepEnd,
  }

  action PostVerify = all {
    kind == "post" and pc == "posted",
    any {
      // a query parameter, the form, the key field
      Refuse,
      all {
        nondet k = Bools.oneOf()
        recKey' = k,
        End("failed"),
        kind' = kind, keepFlags, keepDone, keepClient,
        recIdentity' = recIdentity, recRoute' = recRoute, recOp' = recOp, keepEnd,
      },
      all {
        //goint:mutant a browser upload goes on without its policy's signature
        //@breaks IdentityIsProven, BackendAfterHooks, AllowedIsVerified
        //@- sigOK' = true
        //@+ sigOK' = sigOK
        sigOK' = true,
        pc' = "post-verified",
        kind' = kind, visible' = visible, allowed' = allowed, admitted' = admitted, keepDone, keepClient,
        keepRec, outcome' = outcome, keepEnd,
      },
    },
  }

  action PostIdentify = all {
    kind == "post" and pc == "post-verified",
    any {
      // an x-amz-* header nothing reads
      Refuse,
      all {
        recKey' = true, recIdentity' = true,
        pc' = "routed",
        kind' = kind, keepFlags, keepDone, keepClient, recRoute' = recRoute, recOp' = recOp, outcome' = outcome, keepEnd,
      },
    },
  }

  // The bucket is resolved for the requester (resolveBucket), or there is
  // none and the request is ListBuckets, which the user policy decides.
  action Resolve = all {
    pc == "routed",
    any {
      // an unknown header, the method, no such bucket for them
      Refuse,
      all {
        visible' = true,
        pc' = "resolved",
        kind' = kind, sigOK' = sigOK, allowed' = allowed, admitted' = admitted, keepDone, keepClient,
        keepRec, outcome' = outcome, keepEnd,
      },
      all {
        kind == "signed",
        allowed' = true,
        recOp' = true,
        pc' = "authorized",
        kind' = kind, sigOK' = sigOK, visible' = visible, admitted' = admitted, keepDone, keepClient,
        recKey' = recKey, recIdentity' = recIdentity, recRoute' = recRoute, outcome' = outcome, keepEnd,
      },
    },
  }

  // dispatch: the route's checks, the policies, the copy source, the body
  // that holds a tag set; then the Op exists and goes on the record.
  action Authorize = all {
    pc == "resolved",
    any {
      Refuse,
      // the body read fails, the client's doing only if it left
      all {
        nondet s = Set(false, gone).oneOf()
        stems' = s,
        End("failed"),
        kind' = kind, keepFlags, keepDone, gone' = gone, keepRec, keepEnd,
      },
      all {
        //goint:mutant the Op goes on the record before the policies passed
        //@breaks OpIsAuthorized, HooksAfterPolicies, BackendAfterHooks
        //@- allowed' = true
        //@+ allowed' = allowed
        allowed' = true,
        recOp' = true,
        pc' = "authorized",
        kind' = kind, sigOK' = sigOK, visible' = visible, admitted' = admitted, keepDone, keepClient,
        recKey' = recKey, recIdentity' = recIdentity, recRoute' = recRoute, outcome' = outcome, keepEnd,
      },
    },
  }

  // runOp: the Authorizer, which may refuse, or abort in silence.
  action Hook = all {
    //goint:mutant a hook is called before the policies are evaluated
    //@breaks HooksAfterPolicies, BackendAfterHooks
    //@- pc == "authorized"
    //@+ pc == "resolved"
    pc == "authorized",
    hooked' = true,
    any {
      all { End("failed"), admitted' = admitted },
      all { End("aborted"), admitted' = admitted },
      all {
        //goint:mutant a request goes on to its handler unadmitted
        //@breaks BackendAfterHooks
        //@- admitted' = true
        //@+ admitted' = admitted
        admitted' = true,
        pc' = "handling",
        outcome' = outcome,
      },
    },
    kind' = kind, sigOK' = sigOK, visible' = visible, allowed' = allowed,
    backend' = backend, started' = started, keepClient, keepRec, keepEnd,
  }

  // The interceptors and the operation's handler.
  action Handle = all {
    pc == "handling",
    any {
      all { backend' = true, pc' = pc, started' = started, stems' = stems, outcome' = outcome },
      all { started' = true, pc' = pc, backend' = backend, stems' = stems, outcome' = outcome },
      all { End("returned"), backend' = backend, started' = started, stems' = stems },
      // a failure, which is the client's doing only if it left
      all {
        nondet s = Set(false, gone).oneOf()
        stems' = s,
        End("failed"),
        backend' = backend, started' = started,
      },
      all { End("aborted"), backend' = backend, started' = started, stems' = stems },
    },
    kind' = kind, keepFlags, hooked' = hooked, gone' = gone, keepRec, keepEnd,
  }

  // wrapHandler's finish: what the table says for how the handler ended.
  action Finish = {
    val t = Step(outcome, PhaseOf(started))
    all {
      pc == "ended",

      //goint:mutant the finish runs again
      //@breaks ObservedOnce
      //@- pc' = "finished"
      //@+ pc' = pc
      pc' = "finished",
      startedAtEnd' = started,
      documents' = if (t.document) documents + 1 else documents,
      started' = (started or t.document),
      observed' = if (t.observe and HasObserver) observed + 1 else observed,
      cut' = t.abort,

      //goint:mutant a request the client left is recorded as the client's however it ended
      //@breaks ClientClosedIsClients
      //@- outcome == "failed" and gone and stems
      //@+ gone
      relabeled' = (outcome == "failed" and gone and stems),
      kind' = kind, keepFlags, hooked' = hooked, backend' = backend, keepClient, keepRec,
      outcome' = outcome, broke' = broke,
    }
  }

  // The reporting panics midway: the document may be out, the observer may
  // have been called. Of a second finish only the cut connection is left,
  // and a panic in the one that reports a panic is net/http's to recover.
  action FinishBreaks = {
    val t = Step(outcome, PhaseOf(started))
    all {
      pc == "ended",
      Set("returned", "failed", "panicked").contains(outcome),
      pc' = "finished",
      broke' = true,
      startedAtEnd' = started,
      nondet wrote = Set(false, t.document).oneOf()
      nondet told = Set(false, t.observe and HasObserver).oneOf()
      all {
        //goint:mutant the finish that reports a broken report writes its document again
        //@breaks OneDocument
        //@- documents + 1
        //@+ documents + 2
        documents' = if (wrote) documents + 1 else documents,
        started' = (started or wrote),
        observed' = if (told) observed + 1 else observed,
        cut' = if (outcome == "panicked") true else Step("panicked", PhaseOf(started or wrote)).abort,
      },
      relabeled' = false,
      kind' = kind, keepFlags, hooked' = hooked, backend' = backend, keepClient, keepRec, outcome' = outcome,
    }
  }

  action step = any {
    Preflight, Verify, Route, PostRoute, PostVerify, PostIdentify,
    Resolve, Authorize, Hook, Handle,
    Panic, Leave, Finish, FinishBreaks,
  }

  val Finished = pc == "finished"

  // The table has one step for every end, before and after the response began.
  invariant TableIsTotal = tuples(Outcomes, Set("pending", "started")).forall(k =>
    Steps.filter(t => (t.outcome, t.response) == k).size() == 1)

  // The record names an identity only when the signature proved it, and an
  // operation only when the policies passed for that identity.
  invariant IdentityIsProven = recIdentity implies sigOK
  invariant OpIsAuthorized = recOp implies (recIdentity and allowed)
  // A route is named for a verified request, or for a browser upload, which
  // is told by its shape.
  invariant RouteIsVerified = recRoute implies (sigOK or kind == "post")

  // Hooks see what the policies passed, and a backend what the hooks admitted.
  invariant HooksAfterPolicies = hooked implies (allowed and recOp)
  invariant BackendAfterHooks = backend implies (admitted and hooked and allowed and sigOK)
  invariant AllowedIsVerified = allowed implies sigOK

  // A request is answered with at most one error document, and never one
  // appended to a response that had begun.
  invariant OneDocument = documents <= 1
  invariant DocumentReplacesNothing = documents == 1 implies not(startedAtEnd)

  // The observer is called once, for every request but one a hook aborted
  // in silence — every failure and every panic included.
  invariant ObservedOnce = observed <= 1
  invariant Observed = (Finished and HasObserver and not(broke) and outcome != "aborted") implies observed == 1

  // A failure the client can still be told is told; one found after the
  // response began is on the record alone.
  invariant FailureIsTold =
    (Finished and not(broke) and outcome == "failed") implies (documents == 1 iff not(startedAtEnd))

  // A panic never leaves a response that reads as complete: the client gets
  // an error document, or a cut connection.
  invariant PanicIsNotSuccess = (Finished and outcome == "panicked") implies (documents == 1 or cut)

  // A hook's abort is passed on untouched, the silence included.
  invariant AbortIsSilent = (Finished and outcome == "aborted") implies (documents == 0 and observed == 0 and cut)

  // Only a failure of a request the client left is recorded as the client's.
  invariant ClientClosedIsClients = relabeled implies (gone and outcome == "failed")

  // The connection is cut for nothing else than an abort, a panic after the
  // response began, or the reporting breaking.
  invariant CutIsDeliberate = cut implies (Set("aborted", "panicked").contains(outcome) or broke)
}
