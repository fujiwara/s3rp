# 0067. Try Quint and goint on three of the state machines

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

Three machines move to Quint in `quint/`, checked by goint in the `tla`
workflow, and the other eight stay in TLA+ with TLC:

- the circuit breaker — the one with fairness and liveness;
- the aws-chunked decoder and the POST upload — the two with a
  `.fails.cfg`, which become variant modules.

Their transition tables are written out as Quint modules by the same tests
(`tlatable.CheckQuint`). Every property of the three has something that
breaks it: a variant module in `quint/goint.yaml`, or a mutant, which is a
comment above the line of the specification it changes.

Each was moved only when goint found the number of states TLC had found for
it, and each file typechecks with Quint itself, so `quint verify
--backend=tlc` remains a way to check them without goint.

The breaker's code is also run through its model: a test takes the runs
goint chooses from `Breaker.qnt` (its package `mbt`) and requires a
`ConsecutiveFailures` to answer and stand as the model does after every
step. Only the table was shared by code and model before; what the model
writes by hand after the code — which event a call is, the clock, the
failure count — was held to it by nothing. Seven mistakes put into
`breaker.go` one at a time, four of them outside the table, each failed the
test.

This is a trial. No other specification moves, and none is written in
Quint, until a later record decides it: either the rest follow, or these
three go back.

## Alternatives considered

- **Move all eleven.** The two largest models were not tried, and a tool
  this new would then be the only check of every state machine.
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
- A new property of the three comes with something that breaks it. Writing
  the mutants showed `PostUploadCompensating` breaking
  `RefusedChangesNothing` as well as `NothingSmallStored` — the second half
  of that defect, which the `.fails.cfg` did not check.
- goint is pinned in `quint/mise.toml` and bumped by hand, at 0.4.0, the
  first release with mutants as comments. It is also a dependency of the
  module, imported by a test only, and the two versions are kept the same.
- What decides the trial: goint's releases settling, its answers staying
  those of TLC where both can be asked, and whether its runs of a
  specification can drive the Go code of a machine that has no table — they
  do drive the breaker's, which has one.
