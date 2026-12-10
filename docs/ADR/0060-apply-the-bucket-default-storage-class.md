# 0060. A bucket's default storage class is served from the store and applied to writes

- Status: Accepted
- Date: 2026-12-10
- Pull request: [#300](https://github.com/fujiwara/s3rp/pull/300)

## Context

S3 gained a default storage class per bucket: GetBucketDefaultStorageClass
and PutBucketDefaultStorageClass (`?default-storage-class`), which arrived
with aws-sdk-go-v2 service/s3 1.117. Measured on Amazon S3 on 2026-12-10:

- A bucket without one answers `STANDARD`, not an error.
- With one set, a PutObject without `x-amz-storage-class` is stored in that
  class; a class the request names takes precedence.
- Only `STANDARD` and `INTELLIGENT_TIERING` are accepted.

Versitygw 1.11.0, Ceph RGW 21.2.0 and RustFS 1.0.6 do not implement the
operations. Each answers the read `200` with another operation's response,
so a proxied read would report nothing true.

It is bucket configuration, which the control plane writes and the store
carries ([0011](0011-bucket-configuration-not-proxied.md),
[0044](0044-serve-bucket-configuration-reads-from-the-store.md)). The
configurations served so far are shown and never acted on, because what
they describe happens in the backend or in the service. A default class
describes what a write through the gateway does, and no backend in use
would do it.

## Decision

- `store.Bucket.DefaultStorageClass` is the bucket's default class.
  GetBucketDefaultStorageClass renders it, an empty one as `STANDARD`, and
  authorizes `s3:GetBucketDefaultStorageClass`.
  PutBucketDefaultStorageClass is `refused`.
- Without a `StorageClassMapper`, a write that names no class (PutObject,
  POST upload, CopyObject, CreateMultipartUpload) is sent to the backend
  with the bucket's default. A named class takes precedence.
- With a mapper the gateway applies nothing: `ToBackend` already decides
  the class of every write
  ([0024](0024-map-backend-storage-class-and-kms-keys.md)).
- `Op.Request.StorageClass` stays what the client named. The default does
  not fill it.
- The name is not held to S3's two values. Storage class names are the
  backend's or the service's
  ([0037](0037-validate-request-values-in-the-gateway.md));
  `store.ValidateStorageClassName` checks only that a header and an XML
  element carry it unchanged.

## Alternatives considered

- **Serve it without applying it**, like lifecycle. The tenant would be
  shown a default that no write follows, unless the backend bucket was
  configured the same way, which the backends in use cannot be.
- **Fill `Op.Request.StorageClass` with the default.** A mapper that honors
  the request would then honor the default with no change. But an
  Authorizer that refuses a client naming a class would refuse every write
  to a bucket with a default.
- **Apply the default before the mapper, or pass it to `ToBackend`.** The
  mapper's contract is that its answer is the whole decision; the value is
  the store's own, which a service hands its hooks in `Bucket.Metadata`.
- **Proxy the operations to the backend.** No backend in use implements
  them, and the write is bucket configuration.

## Consequences

- A tenant reads the default class of a bucket with any S3 client, and
  writes without a class land in it. Setting it goes through the service's
  own interface.
- Without a mapper the value is sent to the backend, so it must be a class
  the backend defines. A backend that does not know it refuses the write or
  stores another class, as for a class a client names.
- A service with a mapper keeps two things in step: the class it shows in
  `DefaultStorageClass` and the rule its mapper applies.
- The bundled YAML config has a `default_storage_class` key.
