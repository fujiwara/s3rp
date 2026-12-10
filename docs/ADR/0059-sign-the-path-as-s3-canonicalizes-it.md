# 0059. The canonical path is the path decoded and encoded again

- Status: Accepted
- Date: 2026-12-10
- Pull request: [#299](https://github.com/fujiwara/s3rp/pull/299)

## Context

The verifier signed the request path as sent
([0029](0029-build-sigv4-canonical-request-in-verifier.md)), on the reading
that S3, which does not escape the path a second time, does nothing to it
at all. Every signer it was tested against agreed: aws-sdk-go-v2's, botocore's
and curl's sign the path they are handed. aws4 did not — it signs a raw `:`
as `%3A` — and that was recorded in August as aws4 disagreeing with the
ecosystem, without asking S3.

curl 8.24.0 changed sides. `curl --aws-sigv4` on a key holding a `:` was
refused by the AWS Emulator, whose error names the canonical request it
built: `/bucket/test%3Akey` (curl/curl#24050). curl now signs every
character outside the unreserved set escaped, and the nightly cross-check
failed on it.

Asked directly, the AWS Emulator (1.0.1170) builds the canonical path by
decoding the path and encoding it again: every byte outside
`A-Za-z0-9-._~` and `/` as an upper-case escape. A raw `:` is signed as
`%3A`, `%3a` as `%3A`, `%7E` as `~`, `%2F` as `/`; dot segments and
repeated slashes stay. It accepts that form and no other, the path as sent
included wherever the two differ.

Amazon S3, asked the same way (`probe_path.py`), gives the emulator's
verdict on every form but one: a raw `+` in the path is a space to S3, for
the signature (`%20`) and for the key, and in `x-amz-copy-source` too. The
emulator reads it as a plus (aws/aws-emulator#780). The gateway read it as
a plus as well.

Run against the gateway with keys holding each such character, no client
signed a raw character raw. Eighteen send them escaped, where both rules
agree. OpenDAL (`( ) * !`) and Cyberduck (`@`) send some raw and sign them
escaped, as curl does now, and were refused: a fault no test had shown,
the client scenarios having no key with those characters.

## Decision

The canonical path is the path decoded and encoded again, as above, a raw
`+` decoded as a space. The verifier accepts that form alone. The gateway
reads the key and the copy source the same way, and escapes a plus in
what it writes itself (a `Location`, the copy source handed to the
backend).

What S3 does is now asked of the emulator and kept as a test: requests
signed in several forms, each recorded with the emulator's verdict, which
the verifier must give too (`generate_emulator.py`, `emulator.json`, fresh
ones nightly with the latest emulator), without a raw `+`, where the
emulator is not S3. The client run has a scenario with a key for each
character a path may hold raw.

## Alternatives considered

- **Keep signing as sent and narrow the curl generator to escaped paths**,
  as was done for aws4. The nightly would pass, and curl, OpenDAL and
  Cyberduck would go on being refused requests S3 accepts.
- **Accept both forms**, the path as sent when the canonical one fails. No
  client measured needs it — only curl before 8.24.0 signs a raw character
  raw, which S3 refuses as well — and a second candidate is a second
  signature per refused request for a form the reference does not accept.
- **Keep escapes as sent and escape raw bytes only**, which is what curl
  does. It differs from the emulator on `%2F`, a lower-case escape and an
  escaped unreserved character, and would be a rule of the gateway's own.

## Consequences

- curl from 8.24.0, OpenDAL and Cyberduck verify with keys holding these
  characters.
- A request that signs a raw character raw, or an escape S3 decodes
  (`%2F`, `%7E`, `%3a`) as sent, is `SignatureDoesNotMatch`, as on S3:
  curl before 8.24.0 with such a key, and a hand-written signer.
- Two wire forms of one path now carry one signature — `%3a` and `%3A`,
  `%2F` and `/`. The first pair is one request. The second is not where
  the slash would separate the bucket from the key, and there it names a
  bucket with a slash in it, which cannot exist.
- A raw `+` in the path or the copy source now names a key with a space,
  where it named one with a plus. No client run sends one; a plus in a key
  is `%2B`. curl signs a raw `+` as `%2B` and is refused, as on S3.
- The nightly's answer is the emulator's, not Amazon S3's. S3 was measured
  once, and is measured again when the emulator's answer moves.
- [0029](0029-build-sigv4-canonical-request-in-verifier.md) stands except
  for "the path is signed as sent".
