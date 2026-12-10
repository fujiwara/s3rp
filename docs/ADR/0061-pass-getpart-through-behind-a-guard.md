# 0061. GetPart is passed to the backend behind a guard

- Status: Accepted
- Date: 2026-12-10
- Pull request: [#301](https://github.com/fujiwara/s3rp/pull/301)

## Context

S3 gained GetPart, which reads one part of a multipart upload by upload id
and part number (`GET /key?part&partNumber=N&uploadId=ID`). It arrived with
aws-sdk-go-v2 service/s3 1.117. Measured on Amazon S3 on 2026-12-10:

- The response carries the part's bytes (`206` and `Content-Range` for a
  `Range`), its ETag and checksum, the upload's storage class and
  encryption, and `x-amz-multipart-upload-status`, `IN_PROGRESS` or
  `COMPLETED`, on every success.
- A completed upload is still read by its id, for as long as the object it
  made is the current one; after an overwrite or a delete the answer is
  `NoSuchUpload`.
- A missing `partNumber` or `uploadId` is `InvalidRequest`; a part number
  outside 1 to 10000, a `versionId` and `If-None-Match` are
  `InvalidArgument`; a part that was not uploaded is `NoSuchPart`.
- It requires `s3:GetObject`, and `s3:GetIncompleteUpload` as well while
  the upload is in progress.

It is an object operation, which a backend is passed
([0043](0043-account-for-every-s3-operation.md)). But Ceph RGW 21.2.0,
versitygw 1.11.0 and RustFS 1.0.6 do not implement it, and none refuses it:
each ignores the `part` subresource and answers ListParts with `200`. The
SDK client reads that response as a GetPart, with the listing's XML as the
part's bytes.

## Decision

- GetPart is proxied to the backend like GetObject, with `Range` and
  `x-amz-checksum-mode`.
- The gateway relays a response only when it names the upload's status.
  One that does not is answered `501 NotImplemented`, with the reason as
  the cause for the observer.
- Both `s3:GetObject` and `s3:GetIncompleteUpload` are required, whatever
  the upload's state. A route therefore authorizes a list of unconditional
  actions, where it had one.
- The gateway checks what S3 checks before the upload is looked at: the
  two parameters, the part number, and the conditional headers, which are
  refused rather than dropped. A `versionId` is refused as any query
  parameter a route does not take, with `501`.
- `localbackend` implements it for an upload in progress. A completed
  upload is answered `NoSuchUpload`.

## Alternatives considered

- **Leave it unsupported until a backend implements it.** A service on
  Amazon S3 can use it now, and a `localbackend` that has it lets a client
  be developed against it.
- **Pass it through unguarded.** On every backend in the integration
  matrix a client would receive a part listing as object data, with a
  `200`.
- **Tell by the response's `Content-Type`.** S3 sends none on a GetPart;
  the status header is what the operation defines.
- **Authorize `s3:GetIncompleteUpload` once the backend says the upload is
  in progress.** That is S3's rule exactly, but it authorizes after the
  hooks and the backend call, and `Op.Actions` would not list what the
  request needed. Requiring both is the stricter reading: nobody reads an
  unfinished upload on a grant to read objects.
- **Emulate it with ListParts and ranged reads.** A part of an upload in
  progress is not readable through any other operation.
- **Serve completed uploads from `localbackend`.** Its books keep a
  finished upload's id and key only; the link to the object is a new record
  format, for the half of the operation GetObject with `partNumber` already
  covers.

## Consequences

- A client gets parts through the gateway on Amazon S3 and on
  `localbackend`, and `501` on the other backends until they implement the
  operation; nothing changes here when one does.
- A policy that granted `s3:GetObject` to another tenant does not open that
  bucket's unfinished uploads. A completed upload's part needs
  `s3:GetIncompleteUpload` too, which S3 does not ask for.
- `BackendClient` has a `GetPart` method, which an implementation outside
  this repository must add.
