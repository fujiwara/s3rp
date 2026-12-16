# 0063. Advisories of other implementations are asked of the gateway

- Status: Accepted
- Date: 2026-12-16
- Pull request: [#315](https://github.com/fujiwara/s3rp/pull/315)

## Context

A write-up of one flaw — a presigned upload that an unsigned
`x-amz-copy-source` header turns into a copy — listed some twenty
S3-compatible implementations that had it. They share no code. They share
the S3 API, whose documentation says how a signature is built and not what
a server must refuse, so each implementation made the same omission on its
own.

The gateway did not have that one: it refuses every unsigned `x-amz-*`
header. But it was closed because a review happened to raise the class,
and the question "does this apply here?" was asked of that write-up only
because someone came across it. An implementation of the same API is as
likely as any of those to share the next one, and nothing in the
repository would notice its publication.

## Decision

A weekly workflow (`s3-advisories`, logic in
`.github/scripts/s3-advisories.sh`) lists the security advisories that
other S3-compatible implementations published in the last 30 days and
opens an issue for each, once.

- The watch list is `.github/s3-advisories.yml`: projects that publish
  GitHub repository security advisories, and keywords for a search of the
  NVD for projects that only get a CVE. An entry may carry a `match`
  expression, for a project that is more than an S3 server.
- An issue's title carries the advisory's ids, and an advisory is reported
  when no issue, open or closed, names one of them.
- The workflow collects and nothing more. Whether a class applies is
  answered by reading the code, by whoever takes the issue — the
  maintainer, or an agent the maintainer has reading the repository's
  notifications — and written on the issue when it is closed: not
  applicable and why, or not affected and what prevents it, naming the
  code and the tests that show it. The issue's body says all of this, so
  it is the whole brief for whoever reads it.
- A class that concerns something the gateway does is pinned with a test
  even when the gateway is not affected, as the unsigned copy source was.
- When the gateway is affected, that is not written on the issue, which is
  public: it goes into a draft security advisory of this repository.

## Alternatives considered

- **Reading advisories as they come to notice.** That is what there was.
  It finds the ones that are written about.
- **The global advisory database by ecosystem and package**, as dependabot
  reads it. It answers whether a dependency is vulnerable. None of these
  projects is a dependency, and several are not packages of an ecosystem.
- **Deciding in the workflow**, with a model reading each advisory and the
  code. It would put a model's credentials and its cost in the repository
  for what an issue already delivers to whoever answers it, an agent
  included. A wrong "not affected" is the costly answer either way, which
  is why the conclusion names its evidence.
- **Matching every entry against S3 terms**, to open fewer issues. A
  project that is only an S3 server names S3 in none of its summaries, and
  a class is not always worded as one would search for it.

## Consequences

- Around four issues a week at the present rate, most of them closed as
  not applicable: the product's own API, a file system path, a console.
  That is the cost of not deciding by keyword.
- An advisory is seen within a week of its publication, and not before: a
  flaw fixed without an advisory or a CVE is not seen at all.
- The window is wider than the week between runs, so a run that fails —
  the NVD is not always available — loses nothing, and the job fails
  visibly when a source cannot be read.
- An issue names a flaw that is already public, of another project. It
  says nothing about the gateway until someone answers it, which is why an
  affected answer goes elsewhere.
- The watch list is kept by hand: a new implementation is added to it, and
  an entry whose issues are all noise gets a `match`.
