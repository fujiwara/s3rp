# SigV4 canonicalization across implementations

How S3 implementations verify requests whose query string is not in
canonical encoding — measured, because it is specified nowhere. This
records what the [signer cross-checks](../sigv4/testdata/crosscheck/)
surfaced, what probing real implementations showed, and why s3rp's behavior
is deliberately left as it is. The last sections cover a header-value
divergence and the path, both measured the same way, where s3rp follows
S3.

## The two schools

SigV4 verification reconstructs a canonical request from the wire bytes,
and the canonical query string can be built two ways:

- **Sign-as-sent** (botocore): take the query string as it appears in the
  URL, split into pairs, sort the pairs as raw strings, join. No decoding,
  no re-encoding.
- **Normalize** (aws-sdk-go-v2, and s3rp, which follows it): parse the query
  (decoding `%XX` and `+`), re-encode canonically (unreserved characters
  literal, everything else `%XX` upper-case), then sort the pairs by
  encoded key and encoded value. Until aws-sdk-go-v2 v1.47.6 the SDK
  sorted by the *decoded* forms, and so did s3rp when the measurements
  below were taken; see [Sort order](#sort-order-2026-11-19).

The two agree exactly when the wire query is already canonically encoded —
which is what every mainstream client serializer produces. They disagree on
wire forms only a hand-rolled client can emit:

1. **Raw reserved characters in a value**: `?a=photos/`, `?a=a+b`, `?a=*`.
   Sign-as-sent signs them literally; normalize re-encodes them (`%2F`,
   `%20`, `%2A`).
2. **Non-canonical escapes**: `?a=%7E`. Sign-as-sent keeps `%7E`; normalize
   emits the unreserved literal `~`.
3. **Duplicate keys whose value ordering differs raw vs decoded**:
   `?a=%E3%81%82&a=~`. `~` (0x7E) sorts after `%` (0x25) as a raw string
   but before 0xE3 by decoded bytes, so the two schools order the pairs
   differently inside the canonical string. (This separated the schools
   while normalize sorted decoded forms; sorting encoded forms, they agree
   on it.)

The AWS documentation describes canonicalization for *signers* and says
nothing about which interpretation a *verifier* must apply to
non-canonical wire — so this was measured instead.

## Measurements (2026-08-15)

Method: ListBuckets `GET` requests (`prefix` is a genuine ListBuckets
parameter) with the query written raw into the request line and sent
verbatim; the signature is computed sign-as-sent, or over an explicitly
chosen canonical string for the duplicate-key matrix. `SignatureDoesNotMatch`
means the endpoint's canonicalization disagreed with the one signed;
anything else means the signature was accepted. Reproduce with
[`sigv4/testdata/crosscheck/probe.py`](../sigv4/testdata/crosscheck/probe.py)
(botocore 1.43.71 at the time of measurement).

Endpoints: AWS S3 (us-east-1), versitygw v1.7.0, Ceph RGW 19.2.0
(`quay.io/ceph/demo:latest-squid`), and s3rp itself.

| wire form, signature | AWS S3 | versitygw | Ceph RGW | s3rp |
|---|---|---|---|---|
| `?prefix=photos/` sign-as-sent | reject | reject | reject | reject |
| `?prefix=a+b` sign-as-sent | reject | reject | reject | reject |
| `?prefix=*` sign-as-sent | reject | reject | reject | reject |
| `?prefix=%7E` sign-as-sent | reject | reject | reject | reject |
| dup A: wire `%E3…`,`~` — canonical sorted encoded | accept | reject | accept | reject |
| dup B: wire `~`,`%E3…` — canonical sorted encoded | accept | reject | reject | reject |
| dup C: wire `~`,`%E3…` — canonical in wire order | accept | reject | reject | reject |
| dup D: wire `%E3…`,`~` — canonical sorted decoded | accept | reject | accept | **accept** |
| dup E: wire `%E3…`,`~` — canonical in wire order | accept | reject | accept | reject |

Readings:

- **Raw reserved characters and non-canonical escapes: unanimous
  rejection.** Every implementation, AWS included, refuses sign-as-sent
  signatures over such wire. s3rp's behavior is the ecosystem's.
- **Duplicate-key ordering: total disarray.** AWS accepts *every* ordering
  for the same wire — since an HMAC matches exactly one canonical string,
  AWS must be verifying against multiple candidate canonicalizations, which
  reads as a deliberate leniency added because implementations never
  converged here. versitygw rejects all five variants tested. RGW accepts a
  wire-order-dependent subset. s3rp accepts exactly one ordering — what
  aws-sdk-go-v2's signer computes: sorted by decoded value at the time
  (dup D), sorted by encoded value since (dup A).

## Sort order (2026-11-19)

aws-sdk-go-v2 v1.47.6 changed its signer to sort the canonical query by the
*encoded* key and value
([aws/aws-sdk-go-v2#3617](https://github.com/aws/aws-sdk-go-v2/pull/3617),
fixing [#2969](https://github.com/aws/aws-sdk-go-v2/issues/2969)). That is
what the SigV4 specification asks for ("the sorting occurs after
encoding"), what AWS's own test suite asserts in
`get-vanilla-query-order-encoded`, and what botocore's sign-as-sent
produces for canonically encoded wire. The
nightly differential fuzz target caught the change one day after the
dependency bump: a presigned URL with the query key `%CD` was signed with
that key first (`%` is 0x25) and verified with it last (0xCD), so the
verifier refused what the SDK had signed.

s3rp follows the SDK, as before. The two orders differ only where an
escaped byte decides a comparison: a key or a duplicated key's value
holding a byte above `~`, or one of the few ASCII characters that are
escaped and sort above an unreserved one the other side holds at the same
position. S3's own query parameters are ASCII names that never meet that
case, so the keys of a real request sort the same either way; what moved is
the measured duplicate-key row — s3rp now accepts dup A and refuses dup D —
and a request signed by an SDK older than v1.47.6 with such a key or
duplicate value, which no longer verifies. Amazon S3 was measured to accept
both orders of a duplicated key's values, by the multi-candidate
verification noted above, which s3rp still does not do; the upstream fix
reports other AWS services refusing the decoded order.

## aws4's own divergences (2026-08-15)

Adding the [aws4](https://github.com/mhart/aws4) (npm) generator to the
cross-check surfaced a third school, on the signer side. For S3, aws4 does
not sign the path as sent: it decodes each segment and re-encodes it to
the strict RFC 3986 set (a raw `:`, `*` or `+` on the wire signs as its
escaped form), and it collapses an encoded `%2F` back to a literal slash.
It also signs only the first value of a duplicated query key while sending
every pair. Requests carrying those shapes verify under no as-sent
verifier — that is aws4 disagreeing with the ecosystem, not s3rp — and
real aws4 clients send canonically encoded paths, where the schemes agree.
The aws4 corpus generator therefore emits only canonical path encodings
and no duplicate keys, the same rule the query already follows.

On the path this reading was wrong, and aws4 right, down to the raw `+`
it signs as a space: see [The path](#the-path-2026-12-10). Its generator
signs raw and lower-case forms again.

## curl 8.18.0's `%2B` (2026-11-07)

curl 8.18.0 signs an encoded plus in the query (`a%2Bb` on the wire) as
`a%20b`, treating it as a space ([curl/curl#20543], fixed in 8.19.0). The
signature claims a value the request does not carry, so no as-sent or
decode-re-encode verifier accepts it — a curl bug, not a canonicalization
school. It surfaced when the nightly's runner moved to Ubuntu 26.04, whose
curl stays 8.18.0 for the release's lifetime, so the nightly now builds
the latest curl release instead of using the runner's.

[curl/curl#20543]: https://github.com/curl/curl/issues/20543

## Why s3rp stays as it is

- **No real client reaches the divergence.** Every SDK serializer emits
  canonically encoded queries, where all schools agree; no S3 operation
  uses duplicate query keys. Hitting the divergence requires a hand-rolled
  client that both builds URLs without encoding *and* signs as-sent — and
  such a client is already broken against versitygw and (partially) RGW,
  not just s3rp.
- **The failure mode is safe and observable.** A mismatch answers
  `SignatureDoesNotMatch` (403, fail-closed) and the observer records the
  cause, so an affected client — should one ever exist — is visible in the
  log, not silent.
- **Multi-candidate verification is not worth its cost.** Accepting the
  other orderings would mean a second canonical query and a second
  signature per refused request, for wire forms with no traffic. The
  verifier builds the canonical request itself (it no longer re-signs with
  the SDK's signer, which cannot reproduce a signed `content-length:0`),
  but it follows aws-sdk-go-v2's query canonicalization on purpose, and the
  fuzz targets hold the two together. s3rp sits between versitygw (rejects
  all) and AWS (accepts all), well inside ecosystem norms.

The [cross-check corpora](../sigv4/testdata/crosscheck/) — botocore, curl
`--aws-sigv4`, aws4 and AWS CRT (aws-cli) vectors committed and replayed in `go test`, with
fresh ones generated nightly — only ever emit canonical query encodings,
matching what real clients send. If a
real client ever surfaces on the wrong side of this table, the revisit path
is a second verification pass against the alternative ordering, applied
only when the first fails.

## Header values: tabs (2026-10-14)

Signed header values are trimmed and their internal whitespace collapsed
("Trimall"). The implementations disagree on whether a tab counts. botocore
collapses every whitespace run, and so does the CRT; aws-sdk-go-v2 collapses
only runs of spaces and keeps tabs. Measured with
[probe_header_whitespace.py](../sigv4/testdata/crosscheck/probe_header_whitespace.py),
signing an `x-amz-meta-*` value of `a<TAB>b` (and `a <TAB> b`) each way:

| Endpoint | botocore / CRT form (`a b`) | aws-sdk-go-v2 form (tab kept) |
|---|---|---|
| Amazon S3 | accepted | **SignatureDoesNotMatch** |
| versitygw v1.8.0 | SignatureDoesNotMatch | accepted |
| Ceph RGW (tentacle) | `a<TAB>b` refused, `a <TAB> b` accepted | the converse |
| s3rp | accepted | SignatureDoesNotMatch |

Unlike the query, this divergence is reachable from mainstream clients:
aws-cli, classic and CRT alike, signs a tab in `--metadata` collapsed. s3rp
therefore follows Amazon S3 here, not aws-sdk-go-v2: a run of spaces and
tabs canonicalizes to one space. A tab-carrying header signed by the Go SDK
is refused, as S3 itself refuses it. The CRT corpus carries such a vector,
and the fuzz targets keep tabs out of SDK-signed header values for this
reason.

## The path (2026-12-10)

Until now the verifier signed the path as sent, and every signer it was
checked against signs the path it is handed, so nothing disagreed. What S3
does with a path that is not in canonical encoding had not been asked.

curl 8.24.0 raised it: it signs a raw `:` as `%3A`, after the AWS Emulator
refused the raw form ([curl/curl#24050]). The emulator (1.0.1170) was asked
with requests written to the socket, so that no client escapes anything,
and its refusal names the canonical request it built:

| On the wire | Canonical path |
|---|---|
| `/b/a:b`, `/b/a(1)`, `/b/a*b`, … | `/b/a%3Ab`, `/b/a%281%29`, `/b/a%2Ab` |
| `/b/a%3ab` | `/b/a%3Ab` |
| `/b/a%7Eb`, `/b/a%41b` | `/b/a~b`, `/b/aAb` |
| `/b/a%2Fb` | `/b/a/b` |
| `/b/あ` (raw UTF-8) | `/b/%E3%81%82` |
| `/b/a//b`, `/b/a/./b`, `/b/a/../b` | unchanged |

The path is decoded, and every byte outside `A-Za-z0-9-._~` and `/` is
escaped in upper case: one pass of escaping, no normalization. Signed in
that form a request is accepted; signed as sent it is refused wherever the
two differ, and so is a form that keeps the escapes as sent (`%2F`, `%7E`).

Amazon S3 was then asked the same way (`ap-northeast-1`, both addressing
forms, [probe_path.py](../sigv4/testdata/crosscheck/probe_path.py)): every
path token signed over each of four forms, and the emulator's 192 vectors
sent again. It gives the emulator's verdict on all but one thing, a raw
`+`:

| On the wire | Signed as | Emulator | Amazon S3 |
|---|---|---|---|
| `/b/a+b` | `/b/a%2Bb` | accepted, key `a+b` | refused |
| `/b/a+b` | `/b/a%20b` | refused | accepted, key `a b` |
| `/b/a%2Bb` | `/b/a%2Bb` | accepted, key `a+b` | accepted, key `a+b` |

S3 decodes a raw `+` in the path as a space, for the signature and for the
key alike, and in `x-amz-copy-source` too. No SDK shows it, since each
sends a plus as `%2B`, and neither does the emulator's evaluation suite,
whose requests go through botocore.

Which clients reach the difference was measured by running each client of
the [compatibility run](client-compat.md) with a key for every character a
path may hold raw (`! $ & ' ( ) * + , ; = : @`):

| On the wire, and signed | Clients | As sent | As S3 |
|---|---|---|---|
| escaped, signed escaped | the AWS SDKs, aws-cli (both transfer clients), mc, rclone, s5cmd, s3cmd, s3fs, Mountpoint, DuckDB, Bun, obstore, WinSCP | accepted | accepted |
| some raw, signed escaped | OpenDAL (`( ) * !`), Cyberduck (`@`), curl from 8.24.0, aws4 | **refused** | accepted |
| raw, signed raw | curl before 8.24.0 | accepted | **refused** |

s3rp follows S3: the canonical path is the path decoded, a raw `+` as a
space, and encoded again
([ADR 0059](ADR/0059-sign-the-path-as-s3-canonicalizes-it.md)), and the
key is read the same way. The form is what aws4 has signed all along, the
raw `+` included.

curl still differs from it where it keeps an escape S3 decodes — `%2F`, an
escaped unreserved character — and on a raw `+`, which it signs as
`%2B`. It is refused there by S3 and by s3rp alike; its generator leaves
those out.

The rule is kept as a test rather than as these tables:
[generate_emulator.py](../sigv4/testdata/crosscheck/generate_emulator.py)
signs each request in one of several forms, sends it to the emulator and
records the verdict, and the verifier must accept and refuse the same
requests. The nightly does that with the latest emulator. Its answer is
the emulator's: where Amazon S3 was found to differ, the raw `+`
([aws/aws-emulator#780]), the generator sends none, and a later difference is one to measure on S3 with
the probe.

[curl/curl#24050]: https://github.com/curl/curl/issues/24050
[aws/aws-emulator#780]: https://github.com/aws/aws-emulator/issues/780
