# 0064. A copy source's query is a version id or nothing

- Status: Accepted
- Date: 2026-12-16
- Pull request: [#333](https://github.com/fujiwara/s3rp/pull/333)

## Context

`x-amz-copy-source` names a second object in-band: `bucket/key`,
percent-encoded, and `?versionId=ID` for a version. The gateway reads it
to authorize the source and then sends the backend a copy source of its
own, since the bucket is renamed. It split the header at the first raw `?`,
decoded the first half, and appended the second half to what it sent
exactly as the client wrote it.

An advisory for versitygw (GHSA-95v6-hw2v-cpjg) was about its own parsers
of this header disagreeing. Asking the same of the gateway found two
things, measured on 2026-12-16:

- versitygw 1.11.0 decoded the header before splitting it at `?versionId=`.
  Through the gateway, `key%3FversionId=ID` was authorized as the key
  `key?versionId=ID` with `s3:GetObject` and copied as version `ID` of
  `key`: an exact-key Deny, and the absence of `s3:GetObjectVersion`, did
  not apply. versitygw 1.12.0 splits first, as the gateway does. Ceph RGW
  21.2.0 and RustFS 1.0.7 always did.
- The half after the `?` went to the backend unread. RGW ignores a
  parameter it does not know and copies the current version for
  `?versionid=ID`; RustFS and versitygw answered such sources with errors
  of their own. The gateway took `versionId` out of that query by name, so
  nothing was found that a backend read as a version and the gateway did
  not, but only because of what three backends happened to do.

The AWS Emulator (1.0.1246) was asked what S3 does: an escaped `?` is part
of the key — an object named `lit.txt?versionId=abc` is copied from
`lit.txt%3FversionId=abc` — and a query that is not `versionId=` and a
value is `400 InvalidArgument` "Invalid copy source URI.". That is the
emulator's answer, not Amazon S3's.

## Decision

The query of a copy source is `versionId=` followed by a version id, or
there is none. Anything else — another parameter first, `versionId` in
another case, no value, an escape that does not decode — is `400
InvalidArgument` "Invalid copy source URI.", before the source is resolved.
Whatever follows `versionId=` is the id, percent-decoded.

The backend is sent `?versionId=` and that id, escaped again, and never the
client's text.

A key with an escaped `?` stays a key and is sent escaped.

## Alternatives considered

- **Refusing a source key that contains `?`** (or `?versionId=`), so that
  no backend can read a query out of an escaped one. Such a key is a valid
  S3 key and a valid copy source; the refusal would hold every backend to
  one backend's fault, which that backend has fixed.
- **Authorizing both readings** of a key with a `?` in it: the key as
  written, and the part before the `?` as a version. It keeps the request
  and closes the gap on a backend that misreads, at the price of an
  authorization rule — in the code, the isolation specification and the
  Lean one — that exists for a parser the backend no longer has.
- **Passing other parameters on**, as before. Then what the request means
  is whatever the backend makes of them.

## Consequences

- A copy source with a query S3 does not define is refused by the gateway
  with one answer, where it was the backend's: an error on some, a copy on
  RGW.
- What is authorized and what the backend is asked for are built from the
  same parse. They still name the same object only if the backend splits
  the header before decoding it, which the integration suite now checks on
  each backend with an escaped `?versionId=`; docs/s3-api.md says to run
  versitygw 1.12.0 or later.
- A version id is sent escaped, so one with a reserved character reaches
  the backend as the id and not as syntax.
