# State machines, model-checked

The parts of s3rp that are state machines, written in [Quint](https://quint.sh) with what they are meant to guarantee stated as properties. [goint](https://github.com/ymmt2005/goint), a model checker for Quint in one program, checks each property over every behavior of its model — every order of the concurrent steps, every choice of an adversary, the process stopping at every step — not over the ones a test happened to try ([ADR 0067](../docs/ADR/0067-state-machine-specifications-in-quint-checked-by-goint.md)).

```console
$ mise exec -- goint check    # in this directory
```

goint is pinned in `mise.toml`. The `quint` workflow runs it on every change to this directory or to the code the specifications are of.

## The models

| Specification | Of | Guarantees (each a checked property) |
|---|---|---|
| [`Breaker.qnt`](Breaker.qnt) | The circuit breaker, `s3gw/breaker.go` | N failures in a row open it (`OpensAfterN`); while not closed it admits one probe per cooldown and nothing else (`OneProbePerCooldown`); it cannot wedge — a probe always comes, whatever became of the last (`ProbeComes`); a failed probe opens it again (`FailedProbeReopens`); a backend that stays up is let back in (`Recovers`) |
| [`ChunkedReader.qnt`](ChunkedReader.qnt) | The aws-chunked decoder, `sigv4/chunked.go`, against a stream an attacker writes | A consumer holding the declared length holds only verified chunks, verified to the terminal chunk and the trailers (`FullIsVerified`, `DoneIsAuthentic`); nothing of a chunk whose signature does not verify outlives the refusal (`NothingForged`); a truncated stream is never a complete shorter one; a refusal is final |
| [`PayloadVerifier.qnt`](PayloadVerifier.qnt) | The check of a body against the signed `x-amz-content-sha256`, `s3gw/proxy.go` | The bytes that complete a body are handed out only when all of it is what was signed (`FullIsSigned`); a body cut short or altered never ends cleanly (`EndIsVerified`); a refusal is final |
| [`RequestLifecycle.qnt`](RequestLifecycle.qnt) | One request through `s3gw/handler.go`: the order of its checks, the record for the observer, and how it ends | The record names an identity only when the signature proved it and an `Op` only when the policies passed; hooks see only what the policies passed and a backend only what the hooks admitted; at most one error document, never appended to a response that began; the observer is called once for everything but a hook's silent abort; a panic never leaves a response that reads as complete |
| [`PostUpload.qnt`](PostUpload.qnt) | A browser upload under its policy's minimum length, `s3gw/postobject.go` | An object the policy did not permit is never at the key, and a refused upload changes nothing |
| [`SignerCache.qnt`](SignerCache.qnt) | One slot of the signing key cache, `sigv4/signer.go`, under concurrent requests | A request is handed the key of the credential it asked for or none — not that of another access key sharing the slot, nor of a secret since rotated |
| [`ClientCache.qnt`](ClientCache.qnt) | The backend client cache, `s3gw/gateway.go`, under concurrent misses and eviction | A request goes on with the client that is in the cache, and a cached client is never replaced by one built beside it: one connection pool and one breaker per backend |
| [`BlobStore.qnt`](BlobStore.qnt) | The directory of a `localbackend` made by `Open` — blob files, `meta.json`, the books in memory — with writes, deletes, downloads and flushes in every order, failed writes of `meta.json`, and the process stopping at every step | Whenever the process stops, every blob `meta.json` names is there (`DiskSound`); the state in memory refers only to blobs that are there; no file is removed under a response reading it; a blob taken for garbage is never referred to again |
| [`Flusher.qnt`](Flusher.qnt) | How a change reaches the directory: `mutate` and the flusher goroutine, `s3gw/localbackend/persist.go` | No change is left unwritten for want of a wake-up (`Written`) |
| [`MultipartUpload.qnt`](MultipartUpload.qnt) | Multipart uploads in `localbackend`, with parts arriving while the upload is completed or aborted | An upload that ended takes no part and makes no second object; an aborted one makes none; aborting an ended upload succeeds, an id that never was does not |
| [`VersionStore.qnt`](VersionStore.qnt) | One key of a `localbackend` bucket through every change of versioning and Object Lock | No request removes a version under a legal hold or a compliance retention in force, shortens such a retention or changes its mode (`ProtectedIsKept`); governance gives way only to the bypass; a bucket with Object Lock never leaves versioning; a key holds one `null` version at most |

The constants each model is checked with are at the top of its module. They are small — two or three of everything — because the state machines are: a property that fails does so with a couple of requests and a couple of steps, and goint tries all of them.

## How the models are held to the code

A model that is only a description can drift from what it describes. The state machines are therefore **transition tables in the Go code** — `breakerTransitions`, `chunkTransitions`, `payloadTransitions`, `reportTransitions`, `blobTransitions`, `uploadTransitions`, `versioningTransitions` — and the code does what its table says and nothing else. A test in each package writes the table out as a Quint module (`BreakerTable.qnt`, ...; `internal/quinttable`), and the specification imports it: what goint checks is the table the code runs on.

```console
$ S3RP_QUINT_UPDATE=1 go test ./s3gw ./sigv4 ./s3gw/localbackend -run 'Table$'
$ mise exec -- goint check    # in this directory
```

Without `S3RP_QUINT_UPDATE` the same tests fail when a table module in the tree is not what the Go table renders to, so a table cannot change without the module changing, and the workflow then checks the properties against it.

What a table does not hold is written by hand in the specification, next to the name of the Go function it transcribes: which event a call is (how `Allow` reads the clock, how `Read` classifies what arrived), the counters, and the steps of concurrent requests. `RequestLifecycle.qnt` has the order of the checks from `handleRequest` and `dispatch`, which is Go's control flow and has no table. `Flusher.qnt`, `PostUpload.qnt`, `SignerCache.qnt` and `ClientCache.qnt` have no table at all. That part is held to the code by reading, as a comment is, except where a test runs the code through the model (below); the tests of the same behavior (`TestOperationsEnforceIsolation` for the order of the checks, the fuzz targets for the decoder) are what check the rest mechanically.

## Every property is shown to fail

`goint.yaml` lists the models `goint check` checks, and goint refuses a list in which a property has nothing that breaks it — a property that cannot fail checks nothing.

- A **variant** is a design known to be wrong, as a module of its own, with the properties it must break. These are the two defects the models found:
  - `ChunkedReaderDeliveringWithError` — the decoder handing out the bytes that arrived together with a read error. They can be a chunk's last: a consumer that has the declared length by them (`io.ReadFull`) never looks at the error and holds a chunk nobody verified. A failed `Read` now hands out nothing (`TestChunkedReaderReadErrorDeliversNothing`).
  - `PostUploadCompensating` — an undersized upload stored and then deleted. The object was there in between, stayed when the delete failed, and the delete took whatever another request had written to the key by then. The body now fails where it ends, so the backend's write fails with it.
- A **mutant** is one deliberate mistake — a check left out, a step of the table with another target — with the property that must notice. It is a comment above the line it changes (`//goint:mutant`, then what it breaks, the text it takes out and the text it puts there), so whoever changes the line sees it. A table module is generated and holds no comment: a mutant of a table is above `pure val Steps` in the specification, as the table with one step changed.

A property added to a model needs one of the two in the same commit, and a mutant repeats the text it replaces, so a change to that text fails the check until the mutant follows it.

## The code is run through the model

Tests close the gap between the handwritten part of a model and the code for three of them. Each takes the runs goint chooses from the specification (its package `mbt`: every pair of facts about a state with every action, and a step that notices each mutant), makes each step happen in the code, and requires the code to be as the model after every step. They read the specification in an ordinary `go test`, so there is no file to regenerate.

| Test | Runs | Compares |
|---|---|---|
| `TestBreakerFollowsSpec`, `s3gw` | a `ConsecutiveFailures` with a clock of its own | `Allow`'s answer, the state, the failure count, the cooldown |
| `TestSignerCacheFollowsSpec`, `sigv4` | `signerCache.get`, one goroutine for each request of the model | the slot's occupant and key, the key each finished request was handed |
| `TestClientCacheFollowsSpec`, `s3gw` | `Gateway.backendClient`, one goroutine for each request of the model | the cached client, the client each finished request goes on with |

- The runs start from `historyInit` where `init` chooses something, since a test needs one state to start from, and `//goint:answer` above an action says what the code must return.
- A variable of the model is a field of the test's state struct; the test fails until the two agree.
- The breaker's runs are one call after another and say nothing of concurrent callers. The caches' runs are of concurrent requests: each goroutine is held in the one call its function makes outside the locks — the derivation, the building of a client — and the test lets it go on when the model's step comes, so the code takes the model's steps in the model's order. What a request holds between those steps (a derived key, a built client) is its own, so the test shows it only when the request ends.
- The package is a test-only import, and its version in `go.mod` is kept that of `mise.toml`.

## What is not modeled

- The HTTP server's own life (`Serve`, `Shutdown`): it is net/http's state machine, and s3rp only starts and stops it.
- `sync.Once` uses (`Policy.compileOnce`, `Backend.closeOnce`): one transition, which the standard library guarantees.
- Policy evaluation and SigV4 canonicalization: functions of their input, not state machines. The policy semantics are stated and proved in [`policy/spec`](../policy/spec).
- A real backend. `BlobStore`, `MultipartUpload` and `VersionStore` are of `localbackend`; what Ceph RGW or Amazon S3 do is measured by the fidelity and s3-tests suites.

Two things the models show and the code leaves as they are:

- A breaker is closed by any attempt the backend answers, including one admitted before it opened that returns during the cooldown (`SuccessCloses`). The backend did answer; the cooldown is cut short.
- A blob whose write commits and whose object is deleted again before the write returns stays in the directory until the next change is flushed or the directory is opened again. Nothing refers to it and nothing is lost; `BlobStore.qnt` checks soundness, not that every file is collected at once.

## Changing a state machine

Change the Go table, regenerate its module, and run `goint check`. goint shows the shortest behavior that breaks a property that fails. When the change is to what a specification writes by hand — a new step of a write, another check in the request path — change the specification in the same commit. A new guarantee is a new property, with something that breaks it; do not weaken one to make a change pass.

## What to know about the tools

- goint is young and changes quickly; the specifications follow it. Its results were compared with those of TLC on the TLA+ specifications these replace: the same number of states for every model, from 13 to 209,792. `goint check` of all of them, mutants included, takes about fifteen seconds on four cores.
- The files are plain Quint and typecheck with Quint's own tools, so `quint verify --backend=tlc` checks them as well, should goint be in doubt.
- Mutants as comments need goint 0.4.0 or later.
- A name of a Quint built-in (`size`, `to`) cannot be a name in a specification.
- In a property of a step, goint reads no field of a value after the step (`next(versions)[j].id`): `VersionStore.qnt` looks for a version after the step whole, as each version it may be, and `MultipartUpload.qnt` keeps the last answer in three variables, not one record.
