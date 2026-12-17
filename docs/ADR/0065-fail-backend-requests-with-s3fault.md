# 0065. The backend's failures are injected under the backend client

- Status: Accepted
- Date: 2026-12-17
- Pull request: [#336](https://github.com/fujiwara/s3rp/pull/336)

## Context

What the gateway does when its backend fails was tested one case at a
time, each with a backend written for it: an `httptest` handler that
answers a status (`breakerBackend`), a stub whose body breaks
(`stubBrokenGet`), an address nobody listens on. Such a backend can refuse
and it can be absent. It cannot act on a request and then fail it, which
is where a proxy has something to get wrong: a reply lost after the
backend wrote the object, an upload cut in the middle, an error under
`200`, a reply that comes after the client left. Those were not tested.

They need the failure and a real server in one place. The failure has to
happen below the SDK client, so that its retries run as they do in
production, and the requests that are let through have to reach something
that stores objects, so that a test can ask what the backend was left
with.

[s3fault](https://github.com/fujiwara/s3fault) is an `http.RoundTripper`
that does the first half: it names each request by its S3 operation and
fails, delays, cuts or drops the reply of the ones a test chooses. It
imports the standard library only. A first run of the gateway under it
found a backend's truncated `200` answered as an error under `200`
([#335](https://github.com/fujiwara/s3rp/pull/335)).

## Decision

`s3gw`'s tests import s3fault and put it under the backend client through
`SetClientOptions` (`newFaultedGateway` in s3gw/backendfault_test.go). The
requests it lets through go over HTTP to a second gateway on a
`localbackend`, so the tests need no container and run in every `go test`.

A test there states three things about a failure: what the client was
answered, what the observer was told, and what the backend holds
afterwards, read from the `localbackend` directly.

A failure mode of the backend that the gateway is to handle gets its test
there, not a backend handler of its own.

## Alternatives considered

- **A backend handler per case**, as before. It says what the backend
  answers and nothing of what it did, and each new case is a new server.
- **Toxiproxy** or another TCP-level proxy. It is a process beside the
  tests, and it sees bytes: it cannot fail the next CompleteMultipartUpload
  after the backend acted on it, or every first attempt of the SDK.
- **Failures built into `localbackend`**. They would happen above the SDK
  client the gateway builds, whose retries and error handling are what is
  being tested.
- **Running the integration suite against real backends through s3fault's
  reverse proxy** (`Handler`). It answers a different question — how each
  backend answers a repeated request — and needs the containers. Not done
  here; nothing in this decision is in its way.

## Consequences

- s3fault is a dependency of the module, imported by tests only, and
  brings no dependency of its own.
- The tests pin what a streamed write does today: its body cannot be sent
  again, so one failed attempt is a `502 InternalError` whatever the
  attempt failed with — a throttled backend's `503 SlowDown` included, and
  the SDK's "failed to rewind" replaces the first failure as the cause.
  Relaying the backend's answer there is a change these tests would show,
  and a decision of its own.
- Not pinned: what a repeated CompleteMultipartUpload is answered after
  its first reply was lost. That answer is the backend's
  (`localbackend`: `NoSuchUpload`), and the gateway relays it.
