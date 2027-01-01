# State machines in Quint

Three of the state machines that [`tla/`](../tla) describes are written here in [Quint](https://quint.sh) and checked by [goint](https://github.com/ymmt2005/goint), a model checker for Quint in one program, as a trial of both ([ADR 0067](../docs/ADR/0067-try-quint-and-goint-on-three-state-machines.md)). What a model is, how it is held to the Go code and when it changes are as [tla/README.md](../tla/README.md) says; this page has what differs.

```console
$ mise exec -- goint check    # in this directory
```

goint is pinned in `mise.toml`. The `tla` workflow runs it beside TLC.

## The models

| Specification | Of | Guarantees |
|---|---|---|
| [`Breaker.qnt`](Breaker.qnt) | The circuit breaker, `s3gw/breaker.go` | N failures in a row open it (`OpensAfterN`); while not closed it admits one probe per cooldown and nothing else (`OneProbePerCooldown`); it cannot wedge — a probe always comes, whatever became of the last (`ProbeComes`); a failed probe opens it again (`FailedProbeReopens`); a backend that stays up is let back in (`Recovers`) |
| [`ChunkedReader.qnt`](ChunkedReader.qnt) | The aws-chunked decoder, `sigv4/chunked.go`, against a stream an attacker writes | A consumer holding the declared length holds only verified chunks, verified to the terminal chunk and the trailers (`FullIsVerified`, `DoneIsAuthentic`); nothing of a chunk whose signature does not verify outlives the refusal (`NothingForged`); a truncated stream is never a complete shorter one; a refusal is final |
| [`PostUpload.qnt`](PostUpload.qnt) | A browser upload under its policy's minimum length, `s3gw/postobject.go` | An object the policy did not permit is never at the key, and a refused upload changes nothing |

`BreakerTable.qnt` and `ChunkTable.qnt` are the Go transition tables, written out by the tests that hold them to the code:

```console
$ S3RP_TLA_UPDATE=1 go test ./s3gw ./sigv4 -run 'Table$'
```

## Every property is shown to fail

`goint.yaml` lists the models `goint check` checks, and goint refuses a list in which a property has nothing that breaks it — a property that cannot fail checks nothing.

- A **variant** is a design known to be wrong, as a module of its own, with the properties it must break. These are the defects the models found, which `tla/` keeps as `<Module>.fails.cfg`: `ChunkedReaderDeliveringWithError` hands out the bytes that arrived with a read error, and `PostUploadCompensating` stores an undersized upload and deletes it afterwards.
- A **mutant** is one deliberate mistake — a check left out, a step of the table with another target — with the property that must notice. It is a comment above the line it changes (`//goint:mutant`, then what it breaks, the text it takes out and the text it puts there), so whoever changes the line sees it. A table module is generated and holds no comment: a mutant of a table is above `pure val Steps` in the specification, as the table with one step changed.

A property added to a model needs one of the two in the same commit, and a mutant repeats the text it replaces, so a change to that text fails the check until the mutant follows it.

## The code is run through the model

The table is the only part of a machine that the Go code and its model share; the rest of the model — which event a call is, the clock, the counters — is written by hand after the code. For the breaker a test closes that gap: `TestBreakerFollowsSpec` (`s3gw/breaker_spec_internal_test.go`) takes the runs goint chooses from `Breaker.qnt` (its package `mbt`: every pair of facts about a state with every action, and a step that notices each mutant), makes each step happen in a `ConsecutiveFailures`, and requires `Allow`'s answer and the breaker's state, failure count and cooldown to be the model's after every step. It reads the specification in an ordinary `go test`, so there is no file to regenerate.

- The runs start from `historyInit`, since a test needs one state to start from and `init` chooses the backend's health, and `//goint:answer` above an action says what the code must return.
- A variable of the model is a field of the test's state struct; the test fails until the two agree.
- The runs are one call after another: they say nothing of concurrent callers.
- The package is a test-only import, and its version in `go.mod` is kept that of `mise.toml`.

## What to know about the tools

- goint is young, and its results here were compared with TLC's when the specifications were moved: the same number of states for each model. The files are plain Quint, so `quint verify --backend=tlc` checks them as well, should goint be in doubt.
- Mutants as comments need goint 0.4.0 or later.
- A name of a Quint built-in (`size`, `to`) cannot be a name in a specification.
