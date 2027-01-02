# Architecture Decision Records

Each record captures one decision: the context that forced it, what was
decided, the alternatives rejected and the consequences accepted. Records
are numbered in the order the decisions were made, and a record is never
rewritten after it is accepted: a later decision that changes it gets a new
record, and the old record's status points to it ("Superseded by NNNN").

Records 0001–0028 were written after the fact, from the pull requests and
design notes of the time, and say so in their status ("recorded
retroactively").

| # | Decision | Date | Status |
|---|---|---|---|
| [0001](0001-operation-aware-proxy.md) | Re-execute S3 operations instead of forwarding requests | 2026-07-31 | Accepted |
| [0002](0002-refuse-what-cannot-be-honored.md) | Refuse what cannot be honored, never ignore it | 2026-07-31 | Accepted |
| [0003](0003-users-are-the-identity.md) | Users are the identity; access keys rotate under them | 2026-08-01 | Accepted |
| [0004](0004-acl-disabled-buckets.md) | ACLs behave as on ACL-disabled buckets | 2026-08-01 | Accepted |
| [0005](0005-cors-in-the-gateway.md) | CORS is handled by the gateway | 2026-08-01 | Accepted |
| [0006](0006-test-backends-without-minio.md) | Test against versitygw and Ceph RGW, never MinIO | 2026-08-01 | Accepted |
| [0007](0007-verify-by-re-signing-with-one-signer-per-key.md) | Verify by re-signing with the SDK signer, one signer per access key | 2026-08-01 | Superseded |
| [0008](0008-reusable-gateway-packages.md) | Split the gateway into reusable packages, in one repository for now | 2026-08-01 | Accepted |
| [0009](0009-observe-not-log.md) | The gateway observes; it does not log | 2026-08-01 | Accepted |
| [0010](0010-read-only-definition-store.md) | The definition store is read-only; writes belong to the control plane | 2026-08-02 | Accepted |
| [0011](0011-bucket-configuration-not-proxied.md) | Bucket configuration is written by the control plane, never proxied | 2026-08-02 | Accepted |
| [0012](0012-sse-pass-through-sse-c-refused.md) | SSE-S3 and SSE-KMS pass through; SSE-C is refused | 2026-08-02 | Accepted |
| [0013](0013-backend-error-messages-not-relayed.md) | Backend error messages are not relayed to clients | 2026-08-02 | Accepted |
| [0014](0014-responses-expose-only-the-front-namespace.md) | Responses expose only the front namespace | 2026-08-02 | Accepted |
| [0015](0015-bucket-policy-model.md) | Bucket policies: tenant-qualified principals, owner baseline, no ARNs | 2026-08-06 | Accepted |
| [0016](0016-sigv4-query-canonicalization-settled.md) | SigV4 query canonicalization stays as aws-sdk-go-v2 does it | 2026-08-15 | Accepted |
| [0017](0017-every-amz-header-must-be-signed.md) | Every x-amz-* header must be signed; handlers read through signedHeader | 2026-08-20 | Accepted |
| [0018](0018-op-request-claim-op-response-fact.md) | Op.Request is the client's claim, Op.Response the backend's fact | 2026-08-20 | Accepted |
| [0019](0019-denial-reasons-for-the-operator-only.md) | Denial reasons go to the operator, never to the client | 2026-08-28 | Accepted |
| [0020](0020-per-backend-circuit-breaker.md) | A circuit breaker per backend | 2026-08-28 | Accepted |
| [0021](0021-framework-features-not-adopted.md) | Proxy-framework features deliberately not adopted | 2026-08-28 | Accepted |
| [0022](0022-declined-lock-contention-work.md) | Keep the backend client LRU lock and the random request id | 2026-08-31 | Accepted |
| [0023](0023-s3-permissions-are-authorized-as-actions.md) | What S3 models as a permission is authorized as an action | 2026-09-02 | Accepted |
| [0024](0024-map-backend-storage-class-and-kms-keys.md) | Storage classes and KMS key ids are mapped, both ways, by one interface | 2026-09-11 | Accepted |
| [0025](0025-metrics-as-a-convention.md) | Metrics are a convention defined in a Weaver registry | 2026-09-28 | Accepted |
| [0026](0026-checksum-support-per-gateway.md) | Checksum support is one policy for the whole gateway | 2026-09-28 | Accepted |
| [0027](0027-pin-backend-images.md) | Pin the integration backend images; dependabot bumps them | 2026-09-28 | Accepted |
| [0028](0028-versioned-requests-authorize-version-actions.md) | Versioned requests authorize the version action, as on AWS | 2026-09-30 | Accepted |
| [0029](0029-build-sigv4-canonical-request-in-verifier.md) | Build the SigV4 canonical request in the verifier | 2026-10-14 | Accepted |
| [0030](0030-verify-with-derived-signing-key.md) | Verify SigV4 with a derived signing key | 2026-10-19 | Accepted |
| [0031](0031-follow-ceph-releases.md) | The default Ceph backend is the newest GA release; EOL releases are dropped | 2026-11-18 | Accepted |
| [0032](0032-accept-headers-ignorable-by-protocol.md) | Accept and ignore a header only when its protocol makes ignoring safe | 2026-11-18 | Accepted |
| [0033](0033-intermediary-headers-pass-unsigned.md) | Headers an intermediary adds pass the signed-header gate unsigned | 2026-11-18 | Accepted |
| [0034](0034-client-closed-request-is-499.md) | A request the client abandoned is recorded as 499 | 2026-11-18 | Accepted |
| [0035](0035-sort-canonical-query-by-encoded-form.md) | The canonical query is sorted by its encoded form | 2026-11-19 | Accepted |
| [0036](0036-error-messages-follow-s3-wire-wording.md) | Canonical error messages follow S3's wire wording | 2026-11-19 | Accepted |
| [0037](0037-validate-request-values-in-the-gateway.md) | Request values S3 refuses are refused by the gateway | 2026-11-19 | Accepted |
| [0038](0038-run-aws-fidelity-tests.md) | AWS's fidelity tests are run against the gateway | 2026-11-20 | Accepted |
| [0039](0039-run-real-clients-against-the-gateway.md) | Real S3 clients are run against the gateway | 2026-11-20 | Accepted |
| [0040](0040-ignore-max-keys-on-listbuckets.md) | ListBuckets accepts and ignores `max-keys` | 2026-11-20 | Accepted |
| [0041](0041-run-the-aws-sdks-as-clients.md) | The AWS SDKs are run as clients, one per language | 2026-11-20 | Accepted |
| [0042](0042-accept-annotation-directive-exclude.md) | CopyObject accepts `x-amz-object-annotation-directive: EXCLUDE` | 2026-11-22 | Accepted |
| [0043](0043-account-for-every-s3-operation.md) | Every S3 operation is in the catalog or listed as unsupported | 2026-11-22 | Accepted |
| [0044](0044-serve-bucket-configuration-reads-from-the-store.md) | Bucket-configuration reads are served from the store | 2026-11-22 | Accepted |
| [0045](0045-ignore-withupdatedat-on-lifecycle-reads.md) | GetBucketLifecycleConfiguration accepts and ignores `withUpdatedAt` | 2026-11-22 | Accepted |
| [0046](0046-relay-restore-status-in-listings.md) | Listings relay the restore status the backend reports | 2026-11-22 | Accepted |
| [0047](0047-backend-factory-and-in-process-backend.md) | Backend clients can come from a factory; an in-memory backend is bundled | 2026-11-22 | Accepted |
| [0048](0048-name-the-bundled-backend-localbackend.md) | The bundled backend is named localbackend | 2026-11-22 | Accepted |
| [0049](0049-localbackend-keeps-state-in-a-directory.md) | localbackend can keep its state in a directory | 2026-11-22 | Accepted |
| [0050](0050-hold-the-policy-evaluator-to-a-reference-model.md) | The policy evaluator is held to a reference model | 2026-11-22 | Accepted |
| [0051](0051-check-tenant-isolation-by-enumeration.md) | Tenant isolation is checked by enumeration against a specification | 2026-11-22 | Accepted |
| [0052](0052-state-the-policy-semantics-in-lean.md) | The policy semantics are stated in Lean, with their properties proved | 2026-11-23 | Accepted |
| [0053](0053-read-policy-documents-strictly.md) | A policy document is read strictly | 2026-11-23 | Accepted |
| [0054](0054-publish-a-schema-of-the-policy-document.md) | The policy document has a JSON Schema, held to Parse | 2026-11-23 | Accepted |
| [0055](0055-read-json-with-encoding-json-v2.md) | JSON is read and written with encoding/json/v2 | 2026-11-23 | Accepted |
| [0056](0056-refuse-keys-that-are-not-utf-8.md) | An object key is UTF-8 of at most 1,024 bytes | 2026-11-23 | Accepted |
| [0057](0057-state-machines-are-tables-checked-in-tla.md) | State machines are transition tables, model-checked in TLA+ | 2026-11-26 | Superseded |
| [0058](0058-report-the-tags-a-request-writes.md) | The tags a request writes are reported to the hooks | 2026-11-27 | Accepted |
| [0059](0059-sign-the-path-as-s3-canonicalizes-it.md) | The canonical path is the path decoded and encoded again | 2026-12-10 | Accepted |
| [0060](0060-apply-the-bucket-default-storage-class.md) | A bucket's default storage class is served from the store and applied to writes | 2026-12-10 | Accepted |
| [0061](0061-pass-getpart-through-behind-a-guard.md) | GetPart is passed to the backend behind a guard | 2026-12-10 | Accepted |
| [0062](0062-name-the-object-size-in-invalidrange.md) | InvalidRange names the object's size | 2026-12-11 | Accepted |
| [0063](0063-ask-other-implementations-advisories-of-the-gateway.md) | Advisories of other S3-compatible implementations become issues to answer | 2026-12-16 | Accepted |
| [0064](0064-rebuild-the-copy-source-query.md) | A copy source's query is a version id or nothing, and is rebuilt for the backend | 2026-12-16 | Accepted |
| [0065](0065-fail-backend-requests-with-s3fault.md) | The backend's failures are injected under the backend client, with s3fault | 2026-12-17 | Accepted |
| [0066](0066-send-a-streamed-write-once.md) | A write that streams the client's body is sent to the backend once | 2026-12-17 | Accepted |
| [0067](0067-state-machine-specifications-in-quint-checked-by-goint.md) | State machine specifications are in Quint, checked by goint | 2027-01-02 | Accepted |

## Writing a record

Name the file `NNNN-short-title.md`: a four-digit, zero-padded number one
past the highest existing record, and a kebab-case title. Add a row to the
table above. Use this layout:

```markdown
# NNNN. Title

- Status: Proposed | Accepted | Superseded by NNNN
- Date: YYYY-MM-DD
- Pull request: #N

## Context
## Decision
## Alternatives considered
## Consequences
```
