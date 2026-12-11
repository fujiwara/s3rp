# 0062. InvalidRange names the object's size

- Status: Accepted
- Date: 2026-12-11
- Pull request: [#304](https://github.com/fujiwara/s3rp/pull/304)

## Context

The client compatibility run gained a scenario that puts and reads an
object of no bytes, and aws-cli with the CRT transfer client — its default
since 2.38 — failed to download it: `An error occurred (InvalidRange) when
calling the GetObject operation`.

The CRT (aws-c-s3) starts a download with a ranged GET, `bytes=0-8388607`.
No range of an empty object can be satisfied, so the answer is `416
InvalidRange` on S3 as well. Measured on Amazon S3 on 2026-12-11, that
error's body is

```xml
<Error><Code>InvalidRange</Code><Message>The requested range is not satisfiable</Message><RangeRequested>bytes=0-8388607</RangeRequested><ActualObjectSize>0</ActualObjectSize>...</Error>
```

with no `Content-Range` header, and the CRT reads `ActualObjectSize`: `0`
is an empty object, which it then reads without a range; anything else, or
no such element, is a failure.

The gateway words errors itself and relays a backend's code and status
only. The SDK's error keeps neither the body nor those elements, so the
gateway's `InvalidRange` had the code and the message and nothing else.

## Decision

When GetObject with a `Range` fails with `InvalidRange`, the gateway asks
the backend for the object's size with a HeadObject of the same key and
version, and adds `RangeRequested` and `ActualObjectSize` to the error. If
the HeadObject fails, the error goes out as before.

## Alternatives considered

- **Reading the backend's own error body** in a middleware of the backend
  client. It would save the request, but it relays what the backend chose
  to write, which the gateway otherwise never does, and a backend need not
  write the element at all.
- **A `Content-Range: bytes */SIZE` header**, which HTTP defines for a 416.
  S3 does not send it and the CRT does not read it.
- **Listing it as an expected failure of the client.** It is the default
  transfer client of the most used S3 client, and the request is one S3
  answers.

## Consequences

- aws-cli with the CRT downloads an empty object.
- An unsatisfiable range costs a second backend request. It is an error
  path, and the size may be of an object written in between, as any two
  requests may see different objects.
- HeadObject with an unsatisfiable `Range` has no body to carry the
  elements, and GetPart's ranges were not measured; both are unchanged.
