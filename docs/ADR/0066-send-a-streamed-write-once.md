# 0066. A streamed write is sent to the backend once

- Status: Accepted
- Date: 2026-12-17
- Pull request: [#337](https://github.com/fujiwara/s3rp/pull/337)

## Context

PutObject, UploadPart and the POST upload hand the backend client the
client's own body as it arrives. The gateway does not keep it, so it
cannot be sent a second time.

The backend client retried those calls all the same, as it retries every
call. A second attempt begins by rewinding the body, which fails, so the
retry never reached the backend and its failure replaced the first
attempt's. The tests of [ADR 0065](0065-fail-backend-requests-with-s3fault.md)
showed what that meant:

- A backend's `503 SlowDown` reached the client as `502 InternalError`. The
  client lost the answer that tells it to back off, and the one its SDK
  counts as a throttle.
- The answer came after the SDK's backoff, a wait for an attempt that could
  not be made.
- The observer's cause was "failed to rewind transport stream for retry"
  whatever had happened: a throttle, a `500`, a connection that broke.

## Decision

The three calls that send the client's stream are made with one attempt
(`sendOnce`, a per-call `RetryMaxAttempts` of 1). What the backend answered
is what `FromSDKError` relays — its status and code — and a failure of the
transport is a `502` whose cause is that failure.

It applies over a `Retryer` a service set with `SetClientOptions`: the SDK
wraps it for the call.

Every other call is retried as before, the ones with a body included —
those bodies are read by the gateway and built again by the SDK
(CompleteMultipartUpload, DeleteObjects, PutObjectTagging).

## Alternatives considered

- **Keeping the body to send it again.** In memory it ends the constant
  memory of an upload; on disk it is a spool the gateway has no place for.
  Either way a part of 5 GiB would be kept for a retry that is rare.
- **Retrying when nothing of the body was read yet** — a connection that
  could not be made, a refusal before the first byte. The SDK decides that
  inside its retry loop, where the gateway has no say without replacing
  the body's rewind, and the client retries a `502` or a `503` on its own.
- **Leaving the retry and mapping the rewind failure back** to the first
  attempt's error. The SDK does not keep that error, and the backoff would
  still be waited.

## Consequences

- A throttled or failing backend is seen by the client of a write as it
  is: `503 SlowDown`, `500 InternalError`, and its own SDK retries those
  with a body it can send again.
- A write that failed on a connection error is no longer retried even
  where no byte had been sent. The client's retry covers it.
- The breaker counts one attempt for such a request, where it counted one
  and a retry that never left.
- `sendOnce` belongs on any new call that passes the client's stream on.
