# Changelog

## [v0.1.4](https://github.com/fujiwara/s3rp/compare/v0.1.3...v0.1.4) - 2027-01-02

- Move the state machine specifications to Quint and goint by @fujiwara in https://github.com/fujiwara/s3rp/pull/363
- Bump Songmu/tagpr from 1.22.0 to 1.22.1 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/348
- Bump rustfs/rustfs from 1.0.7 to 1.1.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/346
- Bump otel/weaver from v0.29.0 to v0.30.0 in /s3gw/semconv by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/345
- Bump the aws-sdk-go-v2 group with 6 updates by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/365
- Bump github.com/fujiwara/s3fault from 0.0.2 to 0.0.3 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/344
- Bump jdx/mise-action from 5.6.1 to 5.8.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/364
- Pin the upstream semconv registry to 1.46.0 by @fujiwara in https://github.com/fujiwara/s3rp/pull/367
- Bump the client run's pins by @github-actions[bot] in https://github.com/fujiwara/s3rp/pull/362
- Refuse a legal hold without a status by @fujiwara in https://github.com/fujiwara/s3rp/pull/368

## [v0.1.3](https://github.com/fujiwara/s3rp/compare/v0.1.2...v0.1.3) - 2026-12-24

- Test that an unsigned copy source on a presigned PUT is refused by @fujiwara in https://github.com/fujiwara/s3rp/pull/313
- Open an issue for each advisory of another S3 implementation by @fujiwara in https://github.com/fujiwara/s3rp/pull/315
- Bump versity/versitygw from v1.11.0 to v1.12.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/309
- Read a copy source's query as a version id or nothing by @fujiwara in https://github.com/fujiwara/s3rp/pull/333
- Answer 502 when a backend's 2xx response cannot be read by @fujiwara in https://github.com/fujiwara/s3rp/pull/335
- Test the gateway against backend failures injected by s3fault by @fujiwara in https://github.com/fujiwara/s3rp/pull/336
- Send a write that streams the client's body to the backend once by @fujiwara in https://github.com/fujiwara/s3rp/pull/337
- Bump the PHP SDK to its latest stable release only by @fujiwara in https://github.com/fujiwara/s3rp/pull/340
- Name each pin in the output of clients/bump.sh by @fujiwara in https://github.com/fujiwara/s3rp/pull/342
- Bump aws-sdk-go-v2 and smithy-go to the latest releases by @fujiwara in https://github.com/fujiwara/s3rp/pull/343
- Bump the client run's pins by @github-actions[bot] in https://github.com/fujiwara/s3rp/pull/334
- Bump golang.org/x/sys from 0.50.0 to 0.51.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/312
- Bump jdx/mise-action from 5.5.0 to 5.6.1 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/338
- Bump otel/weaver from v0.28.0 to v0.29.0 in /s3gw/semconv by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/308
- Bump the opentelemetry group across 1 directory with 9 updates by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/339

## [v0.1.2](https://github.com/fujiwara/s3rp/compare/v0.1.1...v0.1.2) - 2026-12-11

- Describe the binary as an example, not the repository as a PoC by @fujiwara in https://github.com/fujiwara/s3rp/pull/292
- Sign the path as S3 canonicalizes it by @fujiwara in https://github.com/fujiwara/s3rp/pull/299
- Bump the aws-sdk-go-v2 group across 1 directory with 6 updates by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/297
- Serve a bucket's default storage class and apply it to writes by @fujiwara in https://github.com/fujiwara/s3rp/pull/300
- Pass GetPart to the backend behind a guard by @fujiwara in https://github.com/fujiwara/s3rp/pull/301
- Pin the SDK input fields of supported operations by @fujiwara in https://github.com/fujiwara/s3rp/pull/302
- Serve GetPart for completed uploads in localbackend by @fujiwara in https://github.com/fujiwara/s3rp/pull/303
- Name the object's size in GetObject's InvalidRange by @fujiwara in https://github.com/fujiwara/s3rp/pull/304
- Add client scenarios for empty objects, big copies, deletes and ranges by @fujiwara in https://github.com/fujiwara/s3rp/pull/305
- Bump rustfs/rustfs from 1.0.6 to 1.0.7 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/296
- Bump jdx/mise-action from 5.2.9 to 5.5.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/295
- Bump the client run's pins by @github-actions[bot] in https://github.com/fujiwara/s3rp/pull/294

## [v0.1.1](https://github.com/fujiwara/s3rp/compare/v0.1.0...v0.1.1) - 2026-11-27

- List each User-Agent on its own line in the clients report by @fujiwara in https://github.com/fujiwara/s3rp/pull/284
- Run Terraform's state locking in the integration suite by @fujiwara in https://github.com/fujiwara/s3rp/pull/286
- Write state machines as transition tables, model-checked in TLA+ by @fujiwara in https://github.com/fujiwara/s3rp/pull/288
- Report the tags a request writes on Op.Request by @fujiwara in https://github.com/fujiwara/s3rp/pull/289
- Bump the client run's pins by @github-actions[bot] in https://github.com/fujiwara/s3rp/pull/287

## [v0.1.0](https://github.com/fujiwara/s3rp/compare/v0.0.23...v0.1.0) - 2026-11-23

- Add a backend factory and an in-memory backend by @fujiwara in https://github.com/fujiwara/s3rp/pull/268
- Rename s3gw/membackend to localbackend and let it keep state in a directory by @fujiwara in https://github.com/fujiwara/s3rp/pull/270
- Run the fidelity tests and s3-tests on localbackend too by @fujiwara in https://github.com/fujiwara/s3rp/pull/271
- Answer a HEAD of one part as its GET: 206 with Content-Range by @fujiwara in https://github.com/fujiwara/s3rp/pull/272
- Hold the policy evaluator to a reference model by @fujiwara in https://github.com/fujiwara/s3rp/pull/273
- Check tenant isolation by enumeration against a specification by @fujiwara in https://github.com/fujiwara/s3rp/pull/274
- Fix the ADR index after the merge of #274 by @fujiwara in https://github.com/fujiwara/s3rp/pull/275
- State the policy semantics in Lean and restrict actions to ASCII by @fujiwara in https://github.com/fujiwara/s3rp/pull/276
- Compare the gateway's authorization with the Lean specification by @fujiwara in https://github.com/fujiwara/s3rp/pull/277
- Prove what the specification's glob matches by @fujiwara in https://github.com/fujiwara/s3rp/pull/278
- Read policy documents strictly by @fujiwara in https://github.com/fujiwara/s3rp/pull/279
- Add a JSON Schema of the policy document, held to Parse by @fujiwara in https://github.com/fujiwara/s3rp/pull/280
- Specify whole requests in Lean: needs, copy source, DeleteObjects by @fujiwara in https://github.com/fujiwara/s3rp/pull/281
- Read and write JSON with encoding/json/v2 by @fujiwara in https://github.com/fujiwara/s3rp/pull/282
- Hold object keys to S3's definition: UTF-8, at most 1,024 bytes by @fujiwara in https://github.com/fujiwara/s3rp/pull/283

## [v0.0.23](https://github.com/fujiwara/s3rp/compare/v0.0.22...v0.0.23) - 2026-11-22

- Add kopia to the client compatibility run by @fujiwara in https://github.com/fujiwara/s3rp/pull/249
- Add aws-cli to the client run; accept annotation directive EXCLUDE by @fujiwara in https://github.com/fujiwara/s3rp/pull/251
- Run the clients four at a time by @fujiwara in https://github.com/fujiwara/s3rp/pull/252
- Keep jobs that build nothing from saving the Go cache by @fujiwara in https://github.com/fujiwara/s3rp/pull/253
- List the S3 features the gateway does not implement by @fujiwara in https://github.com/fujiwara/s3rp/pull/254
- Serve GetBucketLifecycleConfiguration from the store by @fujiwara in https://github.com/fujiwara/s3rp/pull/261
- Serve GetBucketReplication from the store by @fujiwara in https://github.com/fujiwara/s3rp/pull/262
- Rename s3gw/bucketconfig.go to bucketinspect.go by @fujiwara in https://github.com/fujiwara/s3rp/pull/263
- Serve GetBucketTagging from the store by @fujiwara in https://github.com/fujiwara/s3rp/pull/264
- Serve GetBucketNotificationConfiguration from the store by @fujiwara in https://github.com/fujiwara/s3rp/pull/265
- Serve GetBucketLogging from the store by @fujiwara in https://github.com/fujiwara/s3rp/pull/266
- Run Mountpoint for Amazon S3 as a client; relay restore status in listings by @fujiwara in https://github.com/fujiwara/s3rp/pull/267

## [v0.0.22](https://github.com/fujiwara/s3rp/compare/v0.0.21...v0.0.22) - 2026-11-21

- Sort the canonical query by its encoded form by @fujiwara in https://github.com/fujiwara/s3rp/pull/228
- Replay the whole AWS SigV4 test suite by @fujiwara in https://github.com/fujiwara/s3rp/pull/230
- Word canonical error messages as S3 sends them by @fujiwara in https://github.com/fujiwara/s3rp/pull/231
- Forward object headers on CopyObject, report the tag count on HEAD by @fujiwara in https://github.com/fujiwara/s3rp/pull/232
- Add S3's detail elements to time refusals, support ListBuckets prefix by @fujiwara in https://github.com/fujiwara/s3rp/pull/233
- Validate tags, copy directives, attributes and part order in the gateway by @fujiwara in https://github.com/fujiwara/s3rp/pull/234
- Run AWS's S3 fidelity tests weekly, and s3-tests too by @fujiwara in https://github.com/fujiwara/s3rp/pull/235
- Serve HTTPS when the config names a certificate by @fujiwara in https://github.com/fujiwara/s3rp/pull/237
- Serve keys with empty or dot segments instead of redirecting by @fujiwara in https://github.com/fujiwara/s3rp/pull/236
- Run real S3 clients against the gateway by @fujiwara in https://github.com/fujiwara/s3rp/pull/238
- Accept max-keys on ListBuckets by @fujiwara in https://github.com/fujiwara/s3rp/pull/240
- Record the routed operation of a refused request by @fujiwara in https://github.com/fujiwara/s3rp/pull/241
- Run Cyberduck and WinSCP in the client compatibility run by @fujiwara in https://github.com/fujiwara/s3rp/pull/239
- Serve what the AWS SDK for .NET sends by @fujiwara in https://github.com/fujiwara/s3rp/pull/242
- Run the AWS SDKs as clients, over https on Ceph RGW by @fujiwara in https://github.com/fujiwara/s3rp/pull/243
- Bump the client run's pins by @github-actions[bot] in https://github.com/fujiwara/s3rp/pull/247
- Leave the bump pull request's checks to its approval by @fujiwara in https://github.com/fujiwara/s3rp/pull/248
- Bump actions/setup-go from 7.0.0 to 7.1.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/244
- Bump jdx/mise-action from 5.2.8 to 5.2.9 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/245
- Bump rustfs/rustfs from 1.0.5 to 1.0.6 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/246

## [v0.0.21](https://github.com/fujiwara/s3rp/compare/v0.0.20...v0.0.21) - 2026-11-18

- Verify SigV4 with a derived signing key by @fujiwara in https://github.com/fujiwara/s3rp/pull/195
- Cross-check against the latest curl release by @fujiwara in https://github.com/fujiwara/s3rp/pull/210
- Bump dependencies by @fujiwara in https://github.com/fujiwara/s3rp/pull/211
- Add Ceph umbrella (v21.2.0) to the integration matrix by @fujiwara in https://github.com/fujiwara/s3rp/pull/217
- Follow Ceph releases: newest GA as the default, EOL dropped by @fujiwara in https://github.com/fujiwara/s3rp/pull/219
- Bump rustfs/rustfs from 1.0.4 to 1.0.5 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/214
- Bump versity/versitygw from v1.10.0 to v1.11.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/213
- Bump Go dependencies by @fujiwara in https://github.com/fujiwara/s3rp/pull/220
- Bump jdx/mise-action from 5.2.6 to 5.2.8 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/218
- Accept and ignore x-amz-te by @fujiwara in https://github.com/fujiwara/s3rp/pull/221
- Accept CloudFront's X-Amz-Cf-Id unsigned by @fujiwara in https://github.com/fujiwara/s3rp/pull/223
- Report the client's error message on RequestInfo by @fujiwara in https://github.com/fujiwara/s3rp/pull/222
- Record a request the client abandoned as 499 by @fujiwara in https://github.com/fujiwara/s3rp/pull/224
- Report a download that stops midway to the observer by @fujiwara in https://github.com/fujiwara/s3rp/pull/225
- Report copy sources and bulk-delete outcomes on Op by @fujiwara in https://github.com/fujiwara/s3rp/pull/226
- Report the Host and User-Agent on RequestInfo by @fujiwara in https://github.com/fujiwara/s3rp/pull/227

## [v0.0.20](https://github.com/fujiwara/s3rp/compare/v0.0.19...v0.0.20) - 2026-10-14

- Build the SigV4 canonical request in the verifier by @fujiwara in https://github.com/fujiwara/s3rp/pull/186
- Add architecture decision records by @fujiwara in https://github.com/fujiwara/s3rp/pull/188

## [v0.0.19](https://github.com/fujiwara/s3rp/compare/v0.0.18...v0.0.19) - 2026-10-10

- Document linking a client's trace through the gateway by @fujiwara in https://github.com/fujiwara/s3rp/pull/180
- Bump OpenTelemetry to v1.47.0 and group its dependabot updates by @fujiwara in https://github.com/fujiwara/s3rp/pull/182
- Bump otel/weaver from v0.26.1 to v0.27.0 in /s3gw/semconv by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/174
- Bump jdx/mise-action from 4.3.0 to 5.1.1 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/172
- Bump actions/download-artifact from 8.0.1 to 8.0.2 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/183
- Bump actions/upload-artifact from 7.0.1 to 7.0.2 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/184
- Bump Songmu/tagpr from 1.21.0 to 1.21.2 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/185
- Bump rustfs/rustfs from 1.0.0 to 1.0.1 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/173
- Bump aws-sdk-go-v2 to the latest releases by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/175

## [v0.0.18](https://github.com/fujiwara/s3rp/compare/v0.0.17...v0.0.18) - 2026-10-02

- Document that the http backend hop is unchecked and recommend https backends by @fujiwara in https://github.com/fujiwara/s3rp/pull/167
- Take an action checker in policy validation by @fujiwara in https://github.com/fujiwara/s3rp/pull/169

## [v0.0.17](https://github.com/fujiwara/s3rp/compare/v0.0.16...v0.0.17) - 2026-09-30

- Add the s3op operation catalog and check policy actions against it by @fujiwara in https://github.com/fujiwara/s3rp/pull/164
- Authorize versioned requests with the version actions, as on AWS by @fujiwara in https://github.com/fujiwara/s3rp/pull/166

## [v0.0.16](https://github.com/fujiwara/s3rp/compare/v0.0.15...v0.0.16) - 2026-09-28

- Reduce code complexity and report it in CI by @fujiwara in https://github.com/fujiwara/s3rp/pull/152
- CI: run piped test steps with pipefail by @fujiwara in https://github.com/fujiwara/s3rp/pull/155
- Forward x-amz-checksum-algorithm on CopyObject by @fujiwara in https://github.com/fujiwara/s3rp/pull/154
- Return backend checksums in CopyObject and UploadPartCopy results by @fujiwara in https://github.com/fujiwara/s3rp/pull/156
- Document refusing unsupported backend features via SetClientOptions by @fujiwara in https://github.com/fujiwara/s3rp/pull/157
- Carry checksum fields in listings and ListParts by @fujiwara in https://github.com/fujiwara/s3rp/pull/158
- Refuse aws-chunked trailers the proxy cannot verify by @fujiwara in https://github.com/fujiwara/s3rp/pull/159
- Manage checksum algorithms in one table with generated conversions by @fujiwara in https://github.com/fujiwara/s3rp/pull/160
- Let a service set which checksum algorithms it offers by @fujiwara in https://github.com/fujiwara/s3rp/pull/161
- Document that plain-http backends store no trailing checksum by @fujiwara in https://github.com/fujiwara/s3rp/pull/162
- Pin the integration backend images and let dependabot bump them by @fujiwara in https://github.com/fujiwara/s3rp/pull/163

## [v0.0.15](https://github.com/fujiwara/s3rp/compare/v0.0.14...v0.0.15) - 2026-09-28

- Rename CLAUDE.md to AGENTS.md by @fujiwara in https://github.com/fujiwara/s3rp/pull/140
- CI: run on PRs and main pushes only, summarize integration results by @fujiwara in https://github.com/fujiwara/s3rp/pull/143
- Add RustFS as an integration test backend by @fujiwara in https://github.com/fujiwara/s3rp/pull/142
- Define the metrics convention as a Weaver registry by @fujiwara in https://github.com/fujiwara/s3rp/pull/144
- Export metrics from s3rp and live-check them in CI by @fujiwara in https://github.com/fujiwara/s3rp/pull/150
- Bump dependencies (dependabot bundle) by @fujiwara in https://github.com/fujiwara/s3rp/pull/151

## [v0.0.14](https://github.com/fujiwara/s3rp/compare/v0.0.13...v0.0.14) - 2026-09-11

- Add StorageClassMapper to keep backend storage classes out of the API by @fujiwara in https://github.com/fujiwara/s3rp/pull/135
- Restructure the hooks section of building-a-service.md by @fujiwara in https://github.com/fujiwara/s3rp/pull/137
- Refuse x-amz-* request headers no operation reads by @fujiwara in https://github.com/fujiwara/s3rp/pull/138
- Add KMSKeyMapper to keep backend KMS key ids out of the API by @fujiwara in https://github.com/fujiwara/s3rp/pull/139

## [v0.0.13](https://github.com/fujiwara/s3rp/compare/v0.0.12...v0.0.13) - 2026-09-02

- Add a per-backend circuit breaker by @fujiwara in https://github.com/fujiwara/s3rp/pull/127
- Authorize the actions an upload header adds and list them on Op.Actions by @fujiwara in https://github.com/fujiwara/s3rp/pull/134
- Bump the aws-sdk-go-v2 group with 4 updates by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/131
- Bump jdx/mise-action from 4.2.4 to 4.3.0 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/130
- Bump Songmu/tagpr from 1.20.1 to 1.20.2 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/129
- Bump github.com/alecthomas/kong from 1.16.0 to 1.16.1 by @dependabot[bot] in https://github.com/fujiwara/s3rp/pull/132

## [v0.0.12](https://github.com/fujiwara/s3rp/compare/v0.0.11...v0.0.12) - 2026-08-28

- Let a service choose the request id by @fujiwara in https://github.com/fujiwara/s3rp/pull/123
- Explain every AccessDenied to the observer by @fujiwara in https://github.com/fujiwara/s3rp/pull/126
- Document how to expose and read the cache stats by @fujiwara in https://github.com/fujiwara/s3rp/pull/125

## [v0.0.11](https://github.com/fujiwara/s3rp/compare/v0.0.10...v0.0.11) - 2026-08-27

- Add virtual-hosted-style addressing alongside path style by @fujiwara in https://github.com/fujiwara/s3rp/pull/121

## [v0.0.10](https://github.com/fujiwara/s3rp/compare/v0.0.9...v0.0.10) - 2026-08-26

- Run the compose ceph backend on the tentacle release image by @fujiwara in https://github.com/fujiwara/s3rp/pull/117
- Run the s3-tests workflow against the compose ceph service by @fujiwara in https://github.com/fujiwara/s3rp/pull/119
- Add the bucket-inspection reads by @fujiwara in https://github.com/fujiwara/s3rp/pull/120

## [v0.0.9](https://github.com/fujiwara/s3rp/compare/v0.0.8...v0.0.9) - 2026-08-22

- Record the S3 operation name on Op by @fujiwara in https://github.com/fujiwara/s3rp/pull/115

## [v0.0.8](https://github.com/fujiwara/s3rp/compare/v0.0.7...v0.0.8) - 2026-08-22

- Reduce docs/s3-tests.md to the ongoing operation of the suite by @fujiwara in https://github.com/fujiwara/s3rp/pull/105
- Add curl and aws4 signers to the SigV4 cross-check by @fujiwara in https://github.com/fujiwara/s3rp/pull/107
- Reject requests carrying unsigned x-amz-* headers by @fujiwara in https://github.com/fujiwara/s3rp/pull/108
- Read request headers through a signature-aware accessor by @fujiwara in https://github.com/fujiwara/s3rp/pull/109
- Split Op's object attributes into Request and Response by @fujiwara in https://github.com/fujiwara/s3rp/pull/110
- Recover a panicking request at the boundary by @fujiwara in https://github.com/fujiwara/s3rp/pull/111
- Drop Go 1.25, build and test on 1.26 and 1.27 by @fujiwara in https://github.com/fujiwara/s3rp/pull/112
- Name the header literals whose two ends must agree by @fujiwara in https://github.com/fujiwara/s3rp/pull/113
- Forward trailer checksum algorithms to https backends only by @fujiwara in https://github.com/fujiwara/s3rp/pull/114

## [v0.0.7](https://github.com/fujiwara/s3rp/compare/v0.0.6...v0.0.7) - 2026-08-14

- Trim comments that restate the code by @fujiwara in https://github.com/fujiwara/s3rp/pull/96
- Restructure documentation by audience by @fujiwara in https://github.com/fujiwara/s3rp/pull/98
- Fuzz the aws-chunked decoder; refuse truncated streams by @fujiwara in https://github.com/fujiwara/s3rp/pull/99
- Fuzz SigV4 verification in both directions by @fujiwara in https://github.com/fujiwara/s3rp/pull/100
- Fuzz browser-based POST upload verification by @fujiwara in https://github.com/fujiwara/s3rp/pull/101
- Explore the fuzz targets nightly by @fujiwara in https://github.com/fujiwara/s3rp/pull/102
- Cross-check SigV4 verification against botocore by @fujiwara in https://github.com/fujiwara/s3rp/pull/103
- Document the measured SigV4 canonicalization landscape by @fujiwara in https://github.com/fujiwara/s3rp/pull/104

## [v0.0.6](https://github.com/fujiwara/s3rp/compare/v0.0.5...v0.0.6) - 2026-08-13

- Add performance benchmark harness (bench/) by @fujiwara in https://github.com/fujiwara/s3rp/pull/91
- Add a bandwidth-limit hook for per-stream traffic shaping by @fujiwara in https://github.com/fujiwara/s3rp/pull/93
- bench: measure the bandwidth-limit hook by @fujiwara in https://github.com/fujiwara/s3rp/pull/95

## [v0.0.5](https://github.com/fujiwara/s3rp/compare/v0.0.4...v0.0.5) - 2026-08-11

- Add ceph/s3-tests compatibility harness and report by @fujiwara in https://github.com/fujiwara/s3rp/pull/81
- Fix the s3rp bugs found by the s3-tests run by @fujiwara in https://github.com/fujiwara/s3rp/pull/83
- Add a manually-triggered s3-tests workflow by @fujiwara in https://github.com/fujiwara/s3rp/pull/84
- Add a MicroCeph setup script for testing against a current Ceph by @fujiwara in https://github.com/fujiwara/s3rp/pull/85
- Add analysis instructions for s3-tests results by @fujiwara in https://github.com/fujiwara/s3rp/pull/86
- Implement GetObjectAttributes and partNumber object reads by @fujiwara in https://github.com/fujiwara/s3rp/pull/87
- Teach triage.py the verified failure classifications by @fujiwara in https://github.com/fujiwara/s3rp/pull/88
- Update mise-action to v4 by @fujiwara in https://github.com/fujiwara/s3rp/pull/89
- Make the triage report action-oriented by @fujiwara in https://github.com/fujiwara/s3rp/pull/90

## [v0.0.4](https://github.com/fujiwara/s3rp/compare/v0.0.3...v0.0.4) - 2026-08-10

- Hide backend identity in responses (region, owner) and report real bucket creation dates by @fujiwara in https://github.com/fujiwara/s3rp/pull/68
- Support cross-tenant access grants in bucket policies by @fujiwara in https://github.com/fujiwara/s3rp/pull/70
- Make policy principals always tenant-qualified by @fujiwara in https://github.com/fujiwara/s3rp/pull/71
- Add source-IP conditions to bucket policy evaluation by @fujiwara in https://github.com/fujiwara/s3rp/pull/72
- Require the bucket name to parse a bucket policy by @fujiwara in https://github.com/fujiwara/s3rp/pull/73
- Move CORS rule validation into the cors package by @fujiwara in https://github.com/fujiwara/s3rp/pull/74
- Move definition validation into the store package by @fujiwara in https://github.com/fujiwara/s3rp/pull/75
- Extract the service-building guide into docs/building-a-service.md by @fujiwara in https://github.com/fujiwara/s3rp/pull/76
- Allow digit-leading tenant and user names by @fujiwara in https://github.com/fujiwara/s3rp/pull/77
- Expose the access key id on RequestInfo by @fujiwara in https://github.com/fujiwara/s3rp/pull/78
- Stop proxying bucket-configuration writes by @fujiwara in https://github.com/fujiwara/s3rp/pull/79
- Pass the presented session token to the store lookup by @fujiwara in https://github.com/fujiwara/s3rp/pull/80

## [v0.0.3](https://github.com/fujiwara/s3rp/compare/v0.0.2...v0.0.3) - 2026-08-02

- Bound the backend client cache with an LRU and make cache sizes adjustable by @fujiwara in https://github.com/fujiwara/s3rp/pull/50
- Pass opaque store metadata through to the hooks on Op by @fujiwara in https://github.com/fujiwara/s3rp/pull/52
- Remove the sqlite store implementation by @fujiwara in https://github.com/fujiwara/s3rp/pull/53
- Add optional signing-region pinning to the verifier by @fujiwara in https://github.com/fujiwara/s3rp/pull/54
- Let a service contribute s3.Options to backend clients by @fujiwara in https://github.com/fujiwara/s3rp/pull/55
- Make the policy surface syntax a parse-time Dialect by @fujiwara in https://github.com/fujiwara/s3rp/pull/56
- Support browser-based POST uploads (SigV4 POST policy) by @fujiwara in https://github.com/fujiwara/s3rp/pull/57
- Pass SSE-S3/SSE-KMS through to the backend, refuse SSE-C loudly by @fujiwara in https://github.com/fujiwara/s3rp/pull/58
- Document the production boundaries: lifecycle, quota, pre-auth cost by @fujiwara in https://github.com/fujiwara/s3rp/pull/59
- Expose cache statistics for sizing the client and signer caches by @fujiwara in https://github.com/fujiwara/s3rp/pull/60
- Accept temporary credentials (session tokens) by @fujiwara in https://github.com/fujiwara/s3rp/pull/61
- Harden the aws-chunked decoder against three review findings by @fujiwara in https://github.com/fujiwara/s3rp/pull/62
- Give the client canonical error messages, not the backend's by @fujiwara in https://github.com/fujiwara/s3rp/pull/63
- Fix two stale comments, drop six that restate the code by @fujiwara in https://github.com/fujiwara/s3rp/pull/64
- Move the gateway tests into s3gw by @fujiwara in https://github.com/fujiwara/s3rp/pull/65
- Measure coverage in CI by @fujiwara in https://github.com/fujiwara/s3rp/pull/66
- Test checksum and s3xml directly by @fujiwara in https://github.com/fujiwara/s3rp/pull/67

## [v0.0.2](https://github.com/fujiwara/s3rp/compare/v0.0.1...v0.0.2) - 2026-08-01

- Lead the README with the design rationale by @fujiwara in https://github.com/fujiwara/s3rp/pull/25
- Add Object Lock support by @fujiwara in https://github.com/fujiwara/s3rp/pull/27
- Name subresource query keys as constants by @fujiwara in https://github.com/fujiwara/s3rp/pull/28
- Make request dispatch table-driven by @fujiwara in https://github.com/fujiwara/s3rp/pull/29
- Match policy actions case-insensitively by @fujiwara in https://github.com/fujiwara/s3rp/pull/30
- Broaden policy and presigned-URL test coverage by @fujiwara in https://github.com/fujiwara/s3rp/pull/31
- Support the "?" single-character wildcard in policies by @fujiwara in https://github.com/fujiwara/s3rp/pull/32
- Add per-user operation policies by @fujiwara in https://github.com/fujiwara/s3rp/pull/33
- Bound and optimize policy authorization by @fujiwara in https://github.com/fujiwara/s3rp/pull/34
- Address codex review: integrity, isolation, and hardening fixes by @fujiwara in https://github.com/fujiwara/s3rp/pull/35
- Follow-up review fixes: hot-path cost, unused skip, fail-open hash check by @fujiwara in https://github.com/fujiwara/s3rp/pull/36
- Resolve optional backend fields in every store by @fujiwara in https://github.com/fujiwara/s3rp/pull/38
- Give each access key its own SigV4 signer by @fujiwara in https://github.com/fujiwara/s3rp/pull/37
- Extract checksum/ and s3err/ as reusable packages by @fujiwara in https://github.com/fujiwara/s3rp/pull/39
- Extract SigV4 verification into sigv4/ by @fujiwara in https://github.com/fujiwara/s3rp/pull/40
- Extract CORS evaluation into cors/, and fix allowed_headers wildcards by @fujiwara in https://github.com/fujiwara/s3rp/pull/41
- Extract the S3 XML wire types into s3xml/ by @fujiwara in https://github.com/fujiwara/s3rp/pull/42
- Reference the extracted packages directly instead of aliasing by @fujiwara in https://github.com/fujiwara/s3rp/pull/43
- Keep the cause of a failure for the log by @fujiwara in https://github.com/fujiwara/s3rp/pull/44
- Let a service intervene in each operation by @fujiwara in https://github.com/fujiwara/s3rp/pull/45
- Move the S3 API into s3gw/ by @fujiwara in https://github.com/fujiwara/s3rp/pull/46
- Document building a service on the gateway by @fujiwara in https://github.com/fujiwara/s3rp/pull/47
- Report requests to an observer instead of logging them by @fujiwara in https://github.com/fujiwara/s3rp/pull/48
- Document what a TLS terminator in front must not do by @fujiwara in https://github.com/fujiwara/s3rp/pull/49

## [v0.0.1](https://github.com/fujiwara/s3rp/commits/v0.0.1) - 2026-07-31

- Make backend endpoint and credentials optional by @fujiwara in https://github.com/fujiwara/s3rp/pull/5
- Add multipart upload support by @fujiwara in https://github.com/fujiwara/s3rp/pull/7
- Add presigned URL support by @fujiwara in https://github.com/fujiwara/s3rp/pull/8
- Add DeleteObjects, CopyObject, UploadPartCopy, ListObjects v1 and GetBucketLocation by @fujiwara in https://github.com/fujiwara/s3rp/pull/9
- Add object tagging support by @fujiwara in https://github.com/fujiwara/s3rp/pull/10
- Add versioning support by @fujiwara in https://github.com/fujiwara/s3rp/pull/11
- Refactor access key indexes and query parameter checks by @fujiwara in https://github.com/fujiwara/s3rp/pull/12
- Restructure around tenants with tenant-level keys and a Store interface by @fujiwara in https://github.com/fujiwara/s3rp/pull/13
- Mimic ACL-disabled buckets and introduce users as stable identities by @fujiwara in https://github.com/fujiwara/s3rp/pull/14
- Add bucket policy support by @fujiwara in https://github.com/fujiwara/s3rp/pull/15
- Add CORS support handled by the proxy by @fujiwara in https://github.com/fujiwara/s3rp/pull/16
- Run integration tests against Ceph RGW in addition to versitygw by @fujiwara in https://github.com/fujiwara/s3rp/pull/17
- Add CLAUDE.md and clarify PoC status in README by @fujiwara in https://github.com/fujiwara/s3rp/pull/18
- Pass checksums through end-to-end by @fujiwara in https://github.com/fujiwara/s3rp/pull/19
- Update all GitHub Actions to the latest versions by @fujiwara in https://github.com/fujiwara/s3rp/pull/20
- Add a sqlite-backed read-only store with separate write tooling by @fujiwara in https://github.com/fujiwara/s3rp/pull/21
- Set the semver in version.go for tagpr by @fujiwara in https://github.com/fujiwara/s3rp/pull/22
- Fix stale README references by @fujiwara in https://github.com/fujiwara/s3rp/pull/24

## [v0.0.1](https://github.com/fujiwara/s3rp/commits/v0.0.1) - 2026-07-31

- Make backend endpoint and credentials optional by @fujiwara in https://github.com/fujiwara/s3rp/pull/5
- Add multipart upload support by @fujiwara in https://github.com/fujiwara/s3rp/pull/7
- Add presigned URL support by @fujiwara in https://github.com/fujiwara/s3rp/pull/8
- Add DeleteObjects, CopyObject, UploadPartCopy, ListObjects v1 and GetBucketLocation by @fujiwara in https://github.com/fujiwara/s3rp/pull/9
- Add object tagging support by @fujiwara in https://github.com/fujiwara/s3rp/pull/10
- Add versioning support by @fujiwara in https://github.com/fujiwara/s3rp/pull/11
- Refactor access key indexes and query parameter checks by @fujiwara in https://github.com/fujiwara/s3rp/pull/12
- Restructure around tenants with tenant-level keys and a Store interface by @fujiwara in https://github.com/fujiwara/s3rp/pull/13
- Mimic ACL-disabled buckets and introduce users as stable identities by @fujiwara in https://github.com/fujiwara/s3rp/pull/14
- Add bucket policy support by @fujiwara in https://github.com/fujiwara/s3rp/pull/15
- Add CORS support handled by the proxy by @fujiwara in https://github.com/fujiwara/s3rp/pull/16
- Run integration tests against Ceph RGW in addition to versitygw by @fujiwara in https://github.com/fujiwara/s3rp/pull/17
- Add CLAUDE.md and clarify PoC status in README by @fujiwara in https://github.com/fujiwara/s3rp/pull/18
- Pass checksums through end-to-end by @fujiwara in https://github.com/fujiwara/s3rp/pull/19
- Update all GitHub Actions to the latest versions by @fujiwara in https://github.com/fujiwara/s3rp/pull/20
- Add a sqlite-backed read-only store with separate write tooling by @fujiwara in https://github.com/fujiwara/s3rp/pull/21
