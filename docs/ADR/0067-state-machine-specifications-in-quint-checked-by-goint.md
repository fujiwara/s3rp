# 0067. State machine specifications are in Quint, checked by goint

- Status: Accepted
- Date: 2027-01-02
- Pull request: [#363](https://github.com/fujiwara/s3rp/pull/363)

## Context

[0057](0057-state-machines-are-tables-checked-in-tla.md) made the state
machines transition tables and put their specifications in TLA+, checked by
TLC. That works, and costs three things. TLC is a jar: the workflow
installs Java for it, and starts it once for each of the eleven models,
which takes about twenty seconds in all. That a property can fail at all is
shown for two of them only, by the `.fails.cfg` of a defect the models once
found. And the handwritten part of a specification is held to the code by
reading.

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

The eleven specifications are in Quint in `quint/`, checked by goint in the
`quint` workflow. `tla/`, TLC and Java are gone. What 0057 decided about
the code stays: a state machine is a transition table, the code does what
its table says, and the specification reads the table.

- The tables are written out as Quint modules by the same tests
  (`internal/quinttable`, `S3RP_QUINT_UPDATE`).
- Every property has something that breaks it: a variant module in
  `quint/goint.yaml` — the two `.fails.cfg` — or a mutant, which is a
  comment above the line of the specification it changes.
- A specification was moved only when goint found the number of states TLC
  had found for it, from 13 for the smallest to 209,792 for the directory
  of a `localbackend`. The files are plain Quint and typecheck with Quint's
  own tools, so `quint verify --backend=tlc` remains a way to check them
  without goint.
- All of them, mutants included, take goint about fifteen seconds on four
  cores.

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

## Alternatives considered

- **Move some and keep the rest in TLA+.** That is how this began: three
  machines, then seven, as a trial. goint's answers were TLC's for every
  one, and two checkers and two languages for one kind of thing is a cost
  with nothing left to buy.
- **Keep both for the same machine.** Two specifications of one machine in
  two languages, each to be changed with the code: the drift this
  arrangement exists to prevent.
- **Quint with its own tools.** `quint verify --backend=tlc` translates to
  TLA+ and runs TLC, so it keeps Java and adds Node. It is the fallback,
  not the gain.
- **Wait for goint to settle.** It changes quickly, and that is not held
  against it: the specifications follow it as it changes, and the mutants
  are worth having whatever checks them.

## Consequences

- One checker, one language, no Java. A tool this new is the only check of
  every state machine; what stands against a wrong "ok" is the state
  counts compared with TLC's at the move, the mutants — a checker that
  finds nothing fails them — and the fallback above.
- A new property comes with something that breaks it. Writing the mutants
  showed `PostUploadCompensating` breaking `RefusedChangesNothing` as well
  as `NothingSmallStored` — the second half of that defect, which the
  `.fails.cfg` did not check.
- goint is pinned in `quint/mise.toml` and bumped by hand, at 0.4.0, the
  first release with mutants as comments. It is also a dependency of the
  module, imported by a test only, and the two versions are kept the same.
- In a property of a step goint reads no field of a value after the step,
  so `VersionStore.qnt` states "the version is still there" by looking for
  each version it may have become, which reads worse than the TLA+ did.
- A machine whose concurrent steps have no call to hold a goroutine in
  (the flusher, the blob store) is not shown to be driven by the runs of
  its model; its handwritten part is still held to the code by reading.
