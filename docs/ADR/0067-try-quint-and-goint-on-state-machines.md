# 0067. Try Quint and goint on state machines

- Status: Accepted
- Date: 2026-12-31
- Pull request: [#363](https://github.com/fujiwara/s3rp/pull/363)

## Context

[0057](0057-state-machines-are-tables-checked-in-tla.md) put the state
machines in TLA+, checked by TLC. That works, and costs three things. TLC is
a jar: the workflow installs Java for it, and starts it once for each of
the eleven models, which takes about twenty seconds in all. That a property can fail at all is shown for
two of them only, by the `.fails.cfg` of a defect the models once found.
And the handwritten part of a specification is held to the code by reading.

[goint](https://github.com/ymmt2005/goint) is a model checker for
[Quint](https://quint.sh) specifications in one program. It visits every
state, as TLC does, checks temporal properties with fairness, and its
`goint check` refuses a list of models in which a property has no variant
or mutant that breaks it. Its Go package takes runs of a specification into
`go test`, which is a way to the third cost.

It is also days old, with a release on most of them, and its own design
notes list "long use beside TLC" as open. A model checker that answers
"ok" wrongly is worse than none.

## Decision

Seven machines move to Quint in `quint/`, checked by goint in the `tla`
workflow, and the other four stay in TLA+ with TLC:

- the circuit breaker — the one with fairness and liveness;
- the aws-chunked decoder and the POST upload — the two with a
  `.fails.cfg`, which become variant modules;
- the signing key cache and the backend client cache — the two of
  concurrent requests that have no table;
- the directory of a `localbackend` and the versions of a key — the two
  large models, of some two hundred thousand states each.

Their transition tables are written out as Quint modules by the same tests
(`tlatable.CheckQuint`). Every property of the seven has something that
breaks it: a variant module in `quint/goint.yaml`, or a mutant, which is a
comment above the line of the specification it changes.

Each was moved only when goint found the number of states TLC had found for
it — 209,792 and 174,951 for the two large ones — and the files are plain
Quint, so `quint verify --backend=tlc` remains a way to check them without
goint. All of them, mutants included, take goint about fifteen seconds on
four cores.

The breaker's code is also run through its model: a test takes the runs
goint chooses from `Breaker.qnt` (its package `mbt`) and requires a
`ConsecutiveFailures` to answer and stand as the model does after every
step. Only the table was shared by code and model before; what the model
writes by hand after the code — which event a call is, the clock, the
failure count — was held to it by nothing. Seven mistakes put into
`breaker.go` one at a time, four of them outside the table, each failed the
test.

The two caches have no table, so their models were held to the code by
reading alone. They are run the same way, and their steps are those of
concurrent requests: a request of the model is a goroutine in the real
function (`signerCache.get`, `Gateway.backendClient`), held in the one
call it makes outside the locks — the derivation, the building of a client
— until the run lets it go on. The steps between a request's look at the
cache and its write to it therefore happen in the code in each order the
runs have. Seven mistakes put into the two functions each failed the tests.

This is a trial. No other specification moves, and none is written in
Quint, until a later record decides it: either the rest follow, or these
seven go back.

## Alternatives considered

- **Move all eleven.** A tool this new would then be the only check of
  every state machine before the trial is decided.
- **Keep both for the same machine.** Two specifications of one machine in
  two languages, each to be changed with the code: the drift this
  arrangement exists to prevent.
- **Quint with its own tools.** `quint verify --backend=tlc` translates to
  TLA+ and runs TLC, so it keeps Java and adds Node. It is the fallback,
  not the gain.
- **Wait.** Nothing is learned about whether the language suits these
  models, and the mutants are worth having whatever checks them.

## Consequences

- The workflow installs two checkers for now, and a reader of the models
  reads two languages.
- A new property of the seven comes with something that breaks it. Writing
  the mutants showed `PostUploadCompensating` breaking
  `RefusedChangesNothing` as well as `NothingSmallStored` — the second half
  of that defect, which the `.fails.cfg` did not check.
- goint is pinned in `quint/mise.toml` and bumped by hand, at 0.4.0, the
  first release with mutants as comments. It is also a dependency of the
  module, imported by a test only, and the two versions are kept the same.
- goint changes quickly. That is not held against it: the specifications
  follow it as it changes.
- In a property of a step goint reads no field of a value after the step,
  so `VersionStore.qnt` states "the version is still there" by looking for
  each version it may have become, which reads worse than the TLA+ did.
- What decides the trial: its answers staying those of TLC where both can
  be asked — they were, for all seven — and whether its runs of a
  specification can drive the Go code of a machine that has no table — they
  do, the breaker's and the two caches'. A machine whose concurrent steps
  have no call to hold a goroutine in (the flusher, the blob store) is not
  shown to be driven this way.
