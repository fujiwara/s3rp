# Building a service on the gateway

This document is for implementing a **production** gateway on `s3gw`. What is only an example in this repository is the packaging — the root package that assembles a gateway from a YAML file, its config store, the CLI. The gateway and the leaf packages it stands on (`store`, `policy`, `s3op`, `sigv4`, `s3err`, `cors`, `checksum`, `s3xml`) are built to be used as they are: a real service does not fork the proxy, it implements what is genuinely its own — where definitions live, what to admit, what to meter, what to log — and hands those to the gateway.

Each section of this document stands on its own: find the component you are implementing in the table below and jump straight to its section. [A minimal service](#a-minimal-service) shows them assembled.

## What you provide

In the order you will meet them: what the gateway cannot run without, then what makes it visible, then your service's own rules, then what a production deployment adds in front and tunes behind.

| Component | What it is | Where |
|---|---|---|
| `store.Store` | the one component the gateway cannot start without: where definitions come from — tenants, users, access keys, and where each bucket really lives. Your control plane's read side, including policy parsing and temporary credentials. | [Your store](#your-store) |
| `s3gw.Observer` | install it next: the gateway logs nothing on its own, failures included. Once per request it reports who asked, what they asked for, what they were told and why; format, level and destination are yours, and metrics are derived from the same report under a [documented convention](metrics.md). | [Observation](#observation) |
| `s3gw.Authorizer` | refusing what the policies cannot express — an exhausted quota, a suspended tenant. Consulted after the bucket and user policies have already allowed the operation. | [Hooks and metering](#hooks-and-metering) |
| `s3gw.Interceptor` | wrapping each operation: metering — the byte counts are filled in by the time `next` returns — and the per-tenant concurrency cap. | [Hooks and metering](#hooks-and-metering) |
| `SetBandwidthLimit` | pacing the streams themselves, which admission hooks cannot do. | [Hooks and metering](#hooks-and-metering) |
| `s3gw.StorageClassMapper` | deciding which backend storage class each write lands in, and what class the client is shown — keeping the backend's class names out of the tenant's hands. | [Hooks and metering](#hooks-and-metering) |
| `s3gw.KMSKeyMapper` | the same for SSE-KMS key ids: resolving the key names tenants use to the backend KMS's ids, and back. | [Hooks and metering](#hooks-and-metering) |
| the wrapping handler and listener | production exposure: TLS termination and what must run **before** verification — rate limiting, request-body caps, the global connection cap, health checks — and the path-handling rules every hop in front must obey. | [In front of the gateway](#in-front-of-the-gateway) |
| `SetChecksumSupport` | which checksum algorithms your clients may use and see — the ones every backend you serve handles. The default suits the bundled backends. | [Checksum algorithms](#checksum-algorithms) |
| `SetClientOptions`, cache sizes | tuning: instrumenting the backend clients the gateway builds and sizing the caches they live in; the defaults are sound to start with. | [Backend clients and the gateway's caches](#backend-clients-and-the-gateways-caches) |

**What the gateway does**: SigV4 verification (header and presigned), `aws-chunked` decoding and checksums, bucket and user policy evaluation, CORS, the operations themselves, and the routing that reaches them — refusing unknown ones rather than passing them through.

**What it deliberately does not do**: create tenants, buckets or keys. Those are control-plane writes; the gateway only ever reads definitions, so it can run with a read-only database account.

## A minimal service

```go
package main

import (
	"context"
	"slices"
	"log"
	"log/slog"
	"net/http"

	"github.com/fujiwara/s3rp/s3err"
	"github.com/fujiwara/s3rp/s3gw"
	"github.com/fujiwara/s3rp/store"
)

// definitions is your control plane: which tenants and users exist, which
// access keys they hold, and where each bucket really lives.
type definitions struct{ /* your database */ }

func (d *definitions) GetKey(ctx context.Context, accessKeyID, sessionToken string) (*store.Key, error) {
	// look the key up; return an error wrapping store.ErrNotFound if absent.
	// sessionToken is the (unverified) token the request presented — ignore
	// it unless you issue self-contained tokens; see Temporary credentials.
	return &store.Key{
		AccessKeyID: accessKeyID, SecretAccessKey: "…",
		Tenant: "acme", User: "app1",
	}, nil
}

func (d *definitions) GetBucket(ctx context.Context, tenant, bucket string) (*store.Bucket, error) {
	return &store.Bucket{
		Tenant: tenant, Name: bucket,
		Backend: &store.Backend{
			Endpoint: "https://rgw.internal:7480", Region: "us-east-1",
			Bucket:      "acme-photos-a1b2", // the real name, never shown to the client
			AccessKeyID: "…", SecretAccessKey: "…",
		},
		// Metadata is opaque to the gateway and comes back on Op in your
		// hooks — attach what this lookup already loaded instead of
		// querying it again there. store.Key has the same field.
		Metadata: &tenantPlan{quotaBytes: 1 << 40}, // 1 TiB
	}, nil
}

// GetBucketByName resolves a bucket without a tenant, for unauthenticated
// CORS preflights. Bucket names are globally unique for this reason.
func (d *definitions) GetBucketByName(ctx context.Context, bucket string) (*store.Bucket, error) { /* … */ }

// ListBuckets returns light entries (name and creation date) so a listing
// does not have to materialize full definitions, credentials included.
func (d *definitions) ListBuckets(ctx context.Context, tenant string) ([]store.BucketEntry, error) { /* … */ }

// tenantPlan is what the store loads alongside a bucket; the gateway hands
// it back untouched on Op.BucketMetadata.
type tenantPlan struct{ quotaBytes int64 }

// quota refuses what a bucket policy cannot express.
type quota struct{}

func (quota) Authorize(ctx context.Context, op *s3gw.Op) error {
	plan, _ := op.BucketMetadata.(*tenantPlan) // attached by GetBucket above
	if slices.Contains(op.Actions, "s3:PutObject") && plan != nil && usedBytes(op.Tenant) > plan.quotaBytes {
		// any error refuses the request; an *s3err.Error chooses what the
		// client is told, and the backend is never reached
		return s3err.New(http.StatusForbidden, "QuotaExceeded", "Quota exceeded")
	}
	return nil
}

func main() {
	gw := s3gw.New(&definitions{})
	gw.SetAuthorizer(quota{})
	gw.Use(func(ctx context.Context, op *s3gw.Op, next func() error) error {
		err := next()
		meter(op) // op.BytesIn and op.BytesOut are filled in by now
		return err
	})

	// the gateway does not log; this is where a request is recorded, in
	// whatever form your service already uses
	gw.SetObserver(func(ctx context.Context, info *s3gw.RequestInfo) {
		if info.Err != nil {
			// only place the reason for a failure can be seen; the client was
			// told no more than info.Code
			slog.ErrorContext(ctx, "request failed", "code", info.Code,
				"error", info.Err, "request_id", info.RequestID)
		}
		attrs := []any{
			"method", info.Method, "path", info.Path,
			"query", info.RawQuery, // presigned signature already masked
			"tenant", info.Tenant, "user", info.User, // empty if unverified
			"status", info.Status, "bytes_out", info.BytesOut,
			"duration", info.Duration, "request_id", info.RequestID,
		}
		if info.Route != "" { // known from routing on, refused or not
			attrs = append(attrs, "operation", info.Route)
		}
		if info.Op != nil { // nil when the request was refused before the hooks
			attrs = append(attrs, "bucket", info.Op.Bucket)
		}
		slog.InfoContext(ctx, "request", attrs...)
	})

	log.Fatal(http.ListenAndServe(":8080", gw.Handler()))
}
```

## Your store

Your `store.Store` implementation — and the control plane's write path that feeds it, where validation belongs.

- Definitions are read on **every request** and nothing is cached: `GetKey` on each authentication, `GetBucket` on each bucket resolution. Caching is your store's business — it knows when a key is revoked, which the gateway cannot.
- If your store does cache, keep the parsed `*policy.Policy` / `*policy.UserPolicy` around, not the policy JSON: the compiled match patterns live on the policy object (built lazily on its first evaluation, safe to share across concurrent requests), so a store that re-parses the text per request silently repeats that work every time. A cache keyed by the policy text invalidates itself — a changed policy is a different key.

  ```go
  // a comparable struct key: no concatenation, so a lookup does not copy
  // the policy text (up to 20 KB) on the request path
  type policyKey struct{ bucket, text string }

  var policies sync.Map // policyKey → *policy.Policy

  // inside GetBucket, after loading the row
  func (d *definitions) parsedPolicy(bucket, text string) (*policy.Policy, error) {
  	key := policyKey{bucket, text} // a changed policy is a different key
  	if p, ok := policies.Load(key); ok {
  		return p.(*policy.Policy), nil // compiled patterns reused, safe to share
  	}
  	p, err := policy.Parse(bucket, text, nil) // actions were checked when written
  	if err != nil {
  		return nil, err // a stored policy that no longer parses is a bug upstream
  	}
  	policies.Store(key, p)
  	return p, nil
  }
  ```
- The policy syntax — the `"S3RP"` principal key, `tenant/user` principals, plain-path resources — is only the default `policy.Dialect`. If your tenants should write a different key, ARN-prefixed resources (`arn:aws:s3:::bucket/*`), or their own principal syntax, parse with your own `Dialect`: `PrincipalKey` and `ResourcePrefix` cover the fixed parts, and the `NormalizePrincipal` / `NormalizeResource` hooks rewrite each value to the internal form (`"arn:myco:iam::ta:user/alice"` → `"ta/alice"`) inside the same parse pass — no pre-parsing of the tenant's JSON — with validation and the caps applied to the normalized result. Evaluation is identical in any dialect, and so is the `Condition` syntax (the IP operators and the `aws:SourceIp` key are the same everywhere). Keep the tenant's original text in `store.Bucket.PolicyText` (returned verbatim by GetBucketPolicy) and put the `Dialect`-parsed form in `Policy` — the two fields are deliberately independent.
- Parsing takes the bucket's name — `policy.Parse(bucketName, text, check)` / `Dialect.Parse` — and requires every resource to refer to that bucket; there is deliberately no way to parse a bucket policy without the check. A statement naming any other bucket can never match anything — a policy is only ever evaluated against its own bucket — so accepting it would leave the author trusting a restriction that silently does nothing; AWS rejects the same mistake at PutBucketPolicy time. With a dialect the check runs on the normalized resources, so pass the plain internal bucket name.

  ```go
  // tenants write AWS-style ARNs; the gateway evaluates the internal form
  var dialect = &policy.Dialect{
  	PrincipalKey:   "AWS",
  	ResourcePrefix: "arn:aws:s3:::",
  	NormalizePrincipal: func(s string) (string, error) {
  		// "arn:myco:iam::tenant-a:user/alice" → "tenant-a/alice"
  		rest, ok := strings.CutPrefix(s, "arn:myco:iam::")
  		tenant, user, ok2 := strings.Cut(rest, ":user/")
  		if !ok || !ok2 {
  			return "", fmt.Errorf("not a principal ARN")
  		}
  		return tenant + "/" + user, nil
  	},
  }

  // the plain name: the check runs post-normalization
  p, err := dialect.Parse(bucketName, text, s3op.CheckActionPattern)
  if err != nil {
  	return err // reject at write time, exactly as PutBucketPolicy would
  }
  b := &store.Bucket{
  	PolicyText: text, // what the tenant wrote; GetBucketPolicy returns it verbatim
  	Policy:     p,    // what the gateway evaluates
  }
  ```
- **Temporary credentials** are a store concern, not a gateway one: set `store.Key.SessionToken` on a key your control plane issues under an existing user (empty = long-lived key). A request signed with that key must present exactly that token — header auth, presigned URLs and POST uploads all carry it — and a token on a long-lived key is refused (`InvalidToken`), never dropped. Expiry is also yours: an expired key is simply not returned by `GetKey`. Authorization needs nothing new — the key belongs to a user, and a per-key `UserPolicy` narrows its actions. One issuance rule: do not return the credentials to the caller before the key is visible to the store the gateways read, or the first use races the write. The gateway caches no definitions, so this race is entirely within your store — and if the store negative-caches unknown key ids, as [In front of the gateway](#in-front-of-the-gateway) recommends, a lost race turns into that cache remembering the not-found for its TTL.
- **Self-contained tokens** are the stateless alternative: `GetKey` receives the token the request presented, so a store can authenticate the token itself (a MAC or signature by the control plane's key) and derive the whole `Key` — secret material, expiry, a session `UserPolicy` — from its contents, persisting nothing per credential and skipping the issuance-visibility race entirely.

  The token is presented in the clear — the SigV4 signature commits to it but does not hide it, and in a presigned URL it is part of what gets shared — so it must never carry the secret in any recoverable form. Derive it instead: `secret = HMAC(master_key, "secret" ‖ payload)`, computed once at issuance to hand to the caller and recomputed in `GetKey` from the presented payload. The derivation label (or key) must differ from the token's own MAC — with a shared one, the MAC embedded in the token *is* the secret. (Sealing the secret into the token with authenticated encryption also works, but buys nothing over derivation and adds a nonce and a decryption path to get wrong; one keyed hash is the whole construction.)

  Two rules. First, the token arrives **before signature verification** — it is untrusted input; verify its MAC before trusting anything in it, and return an error wrapping `store.ErrInvalidToken` when it fails (the client sees `InvalidToken`; a plain `store.ErrNotFound` would claim the *key id* is unknown). Second, return the presented token as `Key.SessionToken` — the gateway still runs the exact-match, and echoing back what you authenticated passes it trivially.

  What you give up is per-credential revocation: a persisted temporary key dies with a row delete, a self-contained token lives until it expires unless you add revocation state back (a denylist of revoked token ids, a per-user session generation the token embeds, or rotating the signing key) — so keep TTLs short. Sizing note: the token rides in the `X-Amz-Security-Token` query parameter of presigned URLs, so keep it well under a few KB (AWS's own run 0.6–2 KB and the practical URL budget is ~8 KB).
- **Keeping the secret out of the gateway.** SigV4 verification needs only the signing key derived from a secret — `kSigning`, an HMAC chain from `"AWS4"+secret` over the credential scope (date, region, `s3`, `aws4_request`) — never the secret itself. Instead of `store.Key.SecretAccessKey`, a key may carry `SigningKey` (a `store.SigningKeyFunc` returning the 32-byte key for a date and region) and `SecretVersion`; the gateway then holds only derived keys, each valid for one day and one region. Exactly one of the two must be set.

  The gateway calls `SigningKey` only when its signing-key cache misses — about once per key, date and region — so it may reach a remote key service. `SecretVersion` is required with it and **must change whenever the secret does**: derived keys are cached by access key id, scope and version, so a secret replaced under the same version keeps verifying with its predecessor's key until the cache drops it. A rotation counter or the secret's creation timestamp works; return an error wrapping `store.ErrNotFound` when the key is gone (the client sees `InvalidAccessKeyId`), and anything else fails the request as an internal error.

  Where the derivation runs decides what this protects:

  - **A key service that holds the secret.** The strongest form: the secret never enters the gateway process at all. With a KMS HMAC key whose imported key material is `"AWS4"+secret`, `GenerateMac(date)` yields the date key and `sigv4.SigningKeyFromDateKey` completes it locally; a dedicated derivation service can return `kSigning` directly (`sigv4.DeriveSigningKey`).
  - **Decrypting in process.** A store that keeps secrets encrypted and decrypts one on demand has the plaintext in memory for the derivation. Go's experimental `runtime/secret` (`GOEXPERIMENT=runtimesecret`, linux/amd64 and arm64 only) can erase what the derivation allocates — but only what is allocated *inside* `secret.Do`, so decrypt there too, and copy the result out into a buffer allocated outside. `DeriveSigningKey` takes the secret as `[]byte` for this reason: a Go string cannot be erased.

    ```go
    SigningKey: func(ctx context.Context, date, region string) ([]byte, error) {
    	out := make([]byte, 32) // allocated outside Do: survives
    	var err error
    	secret.Do(func() {
    		var plain []byte
    		if plain, err = decrypt(ctx, k.EncryptedSecret); err != nil {
    			return
    		}
    		copy(out, sigv4.DeriveSigningKey(plain, date, region))
    	})
    	return out, err
    },
    ```

    Buffers outside the call tree — a KMS client's response body, a connection pool's read buffer — are not erased, which is why the key-service form is preferred.

  What it does not protect against: code execution in the gateway, which can ask the derivation for any scope — rate-limit and audit that path, and refuse dates and regions you do not serve. A leaked derived key forges requests for its day and region only, except that presigned URLs and POST policies are accepted up to seven days after their signing date, so a forged one stays valid up to seven days past the key's date. The scope is also client-chosen before the signature is checked: anyone knowing just an access key id can make the gateway derive for any region and any date within those seven days. Pin the region (`Gateway.SetRegion`) to close the region half, and expect derivation bursts at UTC midnight, when every cached key's date rolls over; collapse concurrent derivations of the same key in your `SigningKeyFunc` if the service behind it cannot absorb them, and size the cache (`SetSignerCacheSize`, watching `SignerCacheStats`) so that misses stay rare.
- Two tenants must not map buckets to the same physical backend bucket — the gateway cannot detect this, so validate it where definitions are written.
- Validate names and backends where definitions are written, with the store package's validators: `store.ValidateBucketName` (bucket names are what path routing and `bucket/key` policy resources are built from), `store.ValidateTenantName` / `store.ValidateUserName` (tenant and user names share the charset of policy principals — a name outside it could never be written in a `Principal` element, so its grants would be unexpressible), and `store.Backend.Validate` (endpoint and credential shape). Like `Backend.SetDefaults`, these are the store's to call; the gateway does not re-check per request.
- Check policy actions against the operation catalog where policies are written: `policy.Parse`, `Dialect.Parse` and `policy.ValidateUserPolicy` take a `policy.ActionChecker` as their last argument — pass `s3op.CheckActionPattern` (the `policy` package is a leaf and does not know which actions exist; `nil` explicitly skips the check, for re-parsing text that was already checked when written). An action no operation authorizes — a typo, or an AWS action s3rp never authorizes such as `s3:PutBucketPolicy` — makes a statement that never takes effect, and a `Deny` on it protects nothing. The check runs only once the policy is otherwise valid, and its errors wrap `s3op.ErrUnknownAction`, so `errors.Is` on it means nothing else is wrong: a service that already stores such policies can warn about them first and refuse them later. The catalog itself — every operation, whether it is supported, and the actions it authorizes, including the ones a header adds — is `s3op.Operations()` in Go and [`s3op/operations.json`](../s3op/operations.json) for a control plane or console written in another language; hooks can match `Op.Operation` and `Op.Actions` against the generated `s3op.Op*` / `s3op.Action*` constants.
- A bucket's lifecycle configuration is served, not applied: `Bucket.LifecycleText` is the XML document GetBucketLifecycleConfiguration returns, verbatim, and the gateway never reads it. Your control plane accepts the tenant's rules, writes them to the backend bucket — merged with whatever baseline rules you keep there, since a bucket holds one configuration — and records the tenant's own rules in the definition. Check the document with `store.ValidateLifecycleText` where it is written (well-formed XML with the right root element; what a rule may say is for whoever enforces it). Leave it empty for a bucket without rules: the client is told `NoSuchLifecycleConfiguration`.
- A replication configuration is served the same way: `Bucket.ReplicationText` is what GetBucketReplication returns (`store.ValidateReplicationText` where it is written; empty answers `ReplicationConfigurationNotFoundError`). The gateway replicates nothing. Since the document is shown as written, name the destination by its front bucket, in the `arn:aws:s3:::bucket` form S3's schema uses and clients expect — never the backend bucket the control plane actually configured.
- A notification configuration is `Bucket.NotificationText`, what GetBucketNotificationConfiguration returns (`store.ValidateNotificationText` where it is written; empty answers with an empty configuration, as S3 does). The gateway emits no event because of it: if your service notifies, do it from an `Interceptor`, which sees every operation with its bucket, key and outcome, or through your backend, and record here the configuration the tenant asked for — naming destinations by your service's names.
- A server access logging status is `Bucket.LoggingText`, what GetBucketLogging returns (`store.ValidateLoggingText` where it is written; empty answers with logging off). The gateway writes no access log into a bucket: the observer receives every request, and delivering those to the target bucket a tenant chose is your service's work.
- A default storage class is `Bucket.DefaultStorageClass`, what GetBucketDefaultStorageClass returns (`store.ValidateStorageClassName` where it is written; empty answers `STANDARD`). This one the gateway applies: without a `StorageClassMapper`, a write that names no class is sent to the backend with it, so it is then a class the backend defines. With a mapper the gateway applies nothing — `ToBackend` decides every write — and the field is only what the tenant is shown, in your service's names; a mapper that honors a bucket's default reads it from `Bucket.Metadata`, where your store puts what its hooks need.
- Bucket tags are `Bucket.Tags`, a map GetBucketTagging renders (`store.ValidateBucketTags` where they are written: S3's limits on count, length and characters, which also keep out what the XML response could not carry unchanged). The gateway shows them and reads them for nothing else, so they are free for whatever your service means by them; a tag you keep for yourself belongs in `Bucket.Metadata`, which no client sees.
- Validate CORS rules with `cors.Rule.Validate()` where definitions are written: a rule with no origins or methods can never match (a dead rule its author believes in) and an unsupported method could never be answered — AWS rejects the same at PutBucketCors time. The gateway deliberately does not re-check rules per request.

  Together, a control plane's write path looks like:

  ```go
  // where definitions are written — the gateway re-checks none of this
  func validateBucketDefinition(tenant string, b *BucketDefinition) error {
  	if err := store.ValidateTenantName(tenant); err != nil {
  		return err
  	}
  	if err := store.ValidateBucketName(b.Name); err != nil {
  		return err
  	}
  	if err := b.Backend.Validate(); err != nil {
  		return err
  	}
  	if b.PolicyText != "" {
  		_, err := policy.Parse(b.Name, b.PolicyText, s3op.CheckActionPattern)
  		if err != nil {
  			return err // errors.Is(err, s3op.ErrUnknownAction): only unknown actions
  		}
  	}
  	for _, r := range b.CORS {
  		if err := r.Validate(); err != nil {
  			return err
  		}
  	}
  	// plus what only the whole definition set can answer: global bucket-name
  	// and access-key uniqueness, and that no other tenant maps to the same
  	// physical backend bucket — unique database constraints, typically
  	return nil
  }
  ```

**Do**

- Cache the parsed `*policy.Policy` / `*policy.UserPolicy`, keyed by the policy text.
- Parse a bucket policy with its bucket's name (`policy.Parse(bucket, text, check)`); with a dialect, keep the tenant's original text in `PolicyText`.
- Run `store.Validate*`, `Backend.Validate`, `Backend.SetDefaults`, `cors.Rule.Validate`, and the policy validation with `s3op.CheckActionPattern` as its checker where definitions are written, and enforce global uniqueness (bucket names, access key ids) and physical-backend-bucket exclusivity there too.
- Make an issued key visible to the store the gateways read **before** returning its credentials to the caller.
- Change `SecretVersion` with every secret change when keys carry a `SigningKey` instead of the secret.

**Don't**

- Don't re-parse policy JSON per request — the compiled patterns live on the parsed object.
- Don't hand the gateway a `Backend` that skipped `SetDefaults`, or definitions whose `Metadata` is mutated while requests share it.
- Don't return expired keys from `GetKey` — expiry is the store's concern, the gateway has no notion of it.
- Don't hand a `SigningKey` an empty `SecretVersion` — the gateway refuses it rather than cache by access key id alone.

## Observation

`SetObserver`: the one place every request — served or refused — is reported, and the only place a failure's cause exists.

- **Nothing is logged unless you install an observer**, including failures. The cause of a failure is not recoverable anywhere else: it never reaches the client, by design. An observer is called once per request, after the response has been written, whether or not the request ever reached an operation — a signature that did not verify or a bucket that does not exist never reaches an interceptor, but is still observed.
- `RequestInfo` keeps the identity apart from the operation: `Tenant`, `User` and `AccessKeyID` are set as soon as the signature verifies, `Op` only once routing and the policies pass. So a request refused for an unknown bucket or a denied action still records **who** asked, which is usually the point of looking. It records **what** they asked for as well: `Route` names the operation the request was routed to, from the moment the signature verifies, so a `501` for an unknown header or query parameter says which operation the client was calling — a copy included, which the method, path and query do not tell apart from a plain upload. It is the route that matched, not necessarily what the client meant: a bucket `GET` with a subresource the gateway does not know is recorded as the listing it fell through to, and the message names the parameter. When `Op` is set, `Op.Operation` is the same name. `AccessKeyID` is there for key-level accounting — a user holds several keys during rotation, so a last-used timestamp that answers "is the old key still in use?" must be kept per key, and the observer is the one place that sees every request the key actually signed (the store's `GetKey` runs *before* verification, so it would record presentation, not use — and a store cache skips it entirely). Aggregate in memory and flush coarsely; do not write per request.
- `RequestInfo` stands on its own, `Start` included, so it can be handed to a metering queue or a batch and still say when it happened — an observer that defers the work must not have to stamp the time itself. It carries snake_case JSON tags and can be emitted as it stands; the failure reason is rendered as its message, since an `error` marshals to an empty object on its own. `Op` is tagged the same way.
- `Host` and `UserAgent` describe a request that never reached an operation. `Host` is where a virtual-hosted-style request names its bucket, which `Path` then does not. `UserAgent` says which SDK and version sent a request the gateway refused — usually the fastest way to learn why a client behaves differently — and is cut to 512 bytes. No signature covers the user agent: log it, never decide on it, and keep it off metrics.
- `Code` and `Message` are what the client was told. A refusal the gateway words itself — an unknown `x-amz-*` header or query parameter, SSE-C — has no cause, so `Message` is where the log says which header it was; `Err` is the part the client was not told.
- **A client that goes away is recorded as `499 ClientClosedRequest`**, with `s3gw.ErrClientClosed` in the cause (`errors.Is(info.Err, s3gw.ErrClientClosed)`). Nobody receives that status — it is nginx's convention, used so an abandoned upload or a cancelled download does not count as a 5xx of the service. Exclude it from an error-rate objective, or watch it on its own: a rise usually means a client-side timeout shorter than the transfer.
- **A download that stops midway is a `200` with a cause.** The status was sent before the body broke, so `Status` stays what the client received, `Code` is empty and `Err` says which side failed: it wraps `s3gw.ErrClientClosed` when the client left, and otherwise names the backend read or the client write. An access log that ignores `Err` on a 2xx records a truncated download as a success.
- Log `RequestInfo.RawQuery`, not the request's own query string: the gateway masks the presigned authentication parameters, and a presigned URL's signature is a bearer credential until it expires.
- **The request id is yours to choose.** By default the gateway mints a random `x-amz-request-id`; `SetRequestID` replaces that with a function called once per request, before anything else, with the request as your wrapping handler passed it. Return the trace id your handler put in the context and the id the client is told, the log line and the trace are one and the same — no lookup between a user's report and the trace it belongs to. An empty result falls back to the random id. When the hop in front starts the trace (nginx's otel module, HAProxy), its `traceparent` arrives as a request header and the propagator in your otelhttp handler puts it in the context, so the same function picks it up — but treat that header like `X-Real-IP`: the hop in front must set or overwrite it on every request, because a client can send one too, and a request id an attacker chose is a log you cannot trust.

  ```go
  gw.SetRequestID(func(r *http.Request) string {
  	if sc := trace.SpanContextFromContext(r.Context()); sc.HasTraceID() {
  		return sc.TraceID().String()
  	}
  	return "" // the gateway's own id
  })
  h := otelhttp.NewHandler(gw.Handler(), "s3") // the span exists before SetRequestID runs
  ```
- **A client's trace is linked, not adopted.** A tenant whose SDK is instrumented (an otelhttp transport, or anything injecting `traceparent`) can connect its own trace to yours. The header is added after signing and is not `x-amz-*`, so it is neither signed nor refused, and verification is unaffected. On a client-facing endpoint make otelhttp start a new root and **link** the client's span (`WithPublicEndpointFn`): the client finds its request in your trace through the link, while the trace id — and with `SetRequestID` above, the `x-amz-request-id` — stays yours. Letting the client's `traceparent` become the parent would hand it the choice of both. Return true only for requests that did not come through a hop which overwrites `traceparent`, if you have one. Configure the propagator explicitly: `propagation.TraceContext{}` alone, since `baggage` from a client is untrusted input as well.

  The backend calls join the server's trace through the context the gateway passes them. `SetClientOptions` gives the backend client a tracer (the SDK's own `TracerProvider` option via `smithyoteltracing.Adapt`; the older `otelaws` contrib module is deprecated) for one span per SDK operation, and an otelhttp transport to send `traceparent` to the backend. A replaced `HTTPClient` loses the SDK's own transport tuning, so carry over the connection-pool settings your backend needs.

  ```go
  prop := propagation.TraceContext{}
  gw.SetClientOptions(func(*store.Backend) []func(*s3.Options) {
  	return []func(*s3.Options){func(o *s3.Options) {
  		o.TracerProvider = smithyoteltracing.Adapt(tp)
  		o.HTTPClient = &http.Client{Transport: otelhttp.NewTransport(transport,
  			otelhttp.WithTracerProvider(tp), otelhttp.WithPropagators(prop))}
  	}}
  })
  h := otelhttp.NewHandler(gw.Handler(), "s3",
  	otelhttp.WithTracerProvider(tp), otelhttp.WithPropagators(prop),
  	otelhttp.WithPublicEndpointFn(func(*http.Request) bool { return true }),
  )
  ```

  `s3gw/trace_test.go` (`TestClientTraceThroughGateway`) runs this with a real SDK client sending `traceparent`, both linked and as a trusted parent.
- **A refusal the gateway decided explains itself to the observer.** Every `AccessDenied` the policies produce carries a `*s3gw.DenyReason` as its cause — `errors.As(info.Err, &r)` — naming the layer (`user-policy`, `bucket-policy`, `cross-tenant`, `visibility`, `copy-source`) and, when a statement decided it, its index and `Sid`; the rendered `error` text of `RequestInfo` reads `bucket policy statement[2] "NoDeleteLogs" denies s3:DeleteObject on photos/logs/a (acme/app1)`. DeleteObjects refuses per key inside a 200, so its refusals are summarized on `Op.Denials` instead: one entry per deciding statement with the number of keys it refused. None of this reaches the client — it gets the stock `AccessDenied`, as on AWS — because a cross-tenant requester must not learn the shape of a policy it cannot read; the reason exists so that a reported request id explains a 403 without re-deriving the evaluation by hand.
- **So does a refused authentication.** A request that never proved an identity carries a `*sigv4.AuthFailure` cause — `errors.As(info.Err, &f)` — with the reason (`unknown-key`, `signature-mismatch`, `invalid-token`, `unsigned-headers`, `expired`, `not-yet-valid`, `time-skewed`, `post-policy`, `no-auth`) and the access key id the request *claimed*, which `RequestInfo.AccessKeyID` also records for such a request; `Tenant`/`User` stay empty because nothing was proven. The claimed id is what a leaked-key hunt or a rotation left-behind ("who still signs with the old key?") needs, and it is an identifier, not a secret. The `error` text reads `signature-mismatch (access key S3RPKEY001): client signed headers "host;x-amz-content-sha256;x-amz-date"`.
- **What the backend answered travels in the context, not in `RequestInfo`.** The gateway passes the inbound request's context to every backend call, every hook and the observer, so a record your wrapping handler puts in the context can be filled by a middleware on the backend client (`SetClientOptions` → `APIOptions`, a `Deserialize` step reading the raw response) and read back in the observer — the backend's `x-amz-request-id` and `x-amz-id-2`, its response headers, one entry per attempt including the retries the SDK makes inside a single inbound request, which the hooks never see. `RequestInfo` and `Op` deliberately carry nothing of this: which backend facts matter is your call and changes with the backend, and the context is already the carrier. `s3gw/requestid_test.go` (`TestBackendResponseFactsThroughContext`) runs this pattern against the real SDK client.

  ```go
  type backendFacts struct{ requestIDs []string } // guard with a mutex if you read concurrently
  type factsKey struct{}

  gw.SetClientOptions(func(*store.Backend) []func(*s3.Options) {
  	return []func(*s3.Options){func(o *s3.Options) {
  		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
  			return stack.Deserialize.Add(middleware.DeserializeMiddlewareFunc("RecordBackendResponse",
  				func(ctx context.Context, in middleware.DeserializeInput, next middleware.DeserializeHandler) (
  					middleware.DeserializeOutput, middleware.Metadata, error,
  				) {
  					out, md, err := next.HandleDeserialize(ctx, in)
  					if resp, ok := out.RawResponse.(*smithyhttp.Response); ok {
  						if f, ok := ctx.Value(factsKey{}).(*backendFacts); ok {
  							f.requestIDs = append(f.requestIDs, resp.Header.Get("x-amz-request-id"))
  						}
  					}
  					return out, md, err
  				}), middleware.After)
  		})
  	}}
  })
  gw.SetObserver(func(ctx context.Context, info *s3gw.RequestInfo) {
  	f, _ := ctx.Value(factsKey{}).(*backendFacts)
  	slog.Info("request", "request_id", info.RequestID, "backend_request_ids", f.requestIDs)
  })
  h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  	gw.Handler().ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), factsKey{}, &backendFacts{})))
  })
  ```

**Do**

- Install an observer — it is the only place a failure's cause exists at all.
- Log the failure cause (`RequestInfo.Err`, or the `error` field of its JSON): for a 403 it names the policy layer and statement that refused, or the authentication step that failed and the key that was tried.
- Derive the request id from your trace (`SetRequestID`) so a reported `x-amz-request-id` opens the trace directly; take it from the hop in front only if that hop overwrites the header on every request.
- Link a client's `traceparent` (`otelhttp.WithPublicEndpointFn`) rather than making it the parent, unless a hop in front overwrites it; give the backend client a tracer and an instrumented transport so backend calls join the trace.
- Carry what you want to know about the backend exchange in the request context and fill it from a backend-client middleware; read it in the observer.
- Keep it fast (it runs on the request path, after the response): buffer or sample at real request rates, or hand `RequestInfo` to a queue — it is self-contained, `Start` included.

**Don't**

- Don't log the request's own query string — log `RequestInfo.RawQuery`, which already masks presigned signatures.
- Don't surface the failure cause (`RequestInfo.Err`) to clients; it may name backend endpoints and buckets, which is why the gateway kept it out of the response.

### Metrics

The gateway emits no metrics either; they are derived from the same `RequestInfo` and from the cache statistics. [docs/metrics.md](metrics.md) is the convention they follow — names, instruments, units, attributes, and which attributes must stay off a metric because they are unbounded (the object key, the user, the access key id, the request id: those belong in the log). It is generated from a [Weaver](https://github.com/open-telemetry/weaver) registry in `s3gw/semconv/model`, the source of truth, which also generates the names as Go constants (`s3gw/semconv`) for an implementation of your own.

With OpenTelemetry, `s3gw/otelmetric` is that implementation. It depends on the metrics API only, so the SDK, the exporter and the meter provider are yours:

```go
rec, err := otelmetric.New(mp, otelmetric.WithTenant()) // WithTenant/WithBucket: opt-in, one series per tenant/bucket
if err != nil { ... }
if _, err := otelmetric.RegisterCacheStats(mp, gw); err != nil { ... }
gw.SetObserver(func(ctx context.Context, info *s3gw.RequestInfo) {
	rec.Observe(ctx, info)
	logRequest(ctx, info) // the observer is one function: compose it with your logging
})
```

Exported to Prometheus, the names follow the usual translation (`s3gw_request_duration_seconds`, `s3gw_io_bytes_total`, ...).

## Hooks and metering

Once the bucket and user policies have allowed an operation, it runs through the seams below. This is where a service refuses what policies cannot express, meters what it served, shapes the streams, and decides the storage class — each in the one place built for it.

| Seam | Runs | Use it for |
|---|---|---|
| `Authorizer` | once per operation, before anything runs | refusing: quota, suspension, a header's action the plan does not include |
| `Interceptor` (`Use`) | around the operation, nested like middleware | metering after `next()`, per-tenant concurrency caps |
| `SetBandwidthLimit` | after the `Authorizer`, once per operation | picking the limiters that pace the request and response bodies |
| `StorageClassMapper` | on every write (backend side) and every read that reports a class (client side) | choosing the backend class per object; hiding the backend's class names |
| `KMSKeyMapper` | on every `aws:kms` write (backend side) and every response that reports a key id (client side) | resolving tenant key names to backend KMS ids; hiding the backend's key namespace |

All of them get the same `Op`: what is being done, by whom, to what, what the client asked for about the object and what the backend reported, plus `BucketMetadata` / `KeyMetadata` — whatever your store attached to the definitions, so a hook reads the quota or plan the lookup already loaded instead of querying again (excluded from `Op`'s JSON; a store that shares definitions across requests must make them safe for concurrent reads).

How one request flows through them, with `gw.Use(A); gw.Use(B)`:

```
verification → routing → policies → Authorizer → bandwidth limiters chosen
  A, before its next()
    B, before its next()
      handler: StorageClassMapper.ToBackend on a write,
               backend call (incl. SDK-internal retries),
               response streamed to the client (ToClient on a read)
      ...op.BytesIn / op.BytesOut are final from here on
    B, after its next()
  A, after its next()
observer (RequestInfo, exactly once)
```

Returning from an interceptor without calling `next` refuses the request: nothing inside runs and the backend is never contacted. An inner layer's error is the outer layer's `next()` result, and whatever the outermost returns is what the client is told. The byte counts are set at the innermost point, so metering code placed after `next` sees the same counts in any layer; a duration measured in A includes B, as in any middleware stack.

The topics, in the order you are likely to need them:

- [What `Op` tells you](#what-op-tells-you) — the fields to aggregate and decide on
- [Refusing in the Authorizer](#refusing-in-the-authorizer)
- [Metering in an interceptor](#metering-in-an-interceptor) — and the disconnected-client trap
- [Concurrency limiting](#concurrency-limiting)
- [Bandwidth limiting](#bandwidth-limiting)
- [Storage classes](#storage-classes) — the mapper, and where per-class billing comes from
- [KMS key ids](#kms-key-ids) — the same mapping for SSE-KMS
- [Panics in hooks](#panics-in-hooks)

### What `Op` tells you

- **`Op.Tenant` / `Op.User`** are who asked, and **`Op.BucketOwner`** whose bucket it is — the same tenant except on a cross-tenant request a bucket policy admitted. Key by-request things (rate, concurrency, egress) on the former and by-bucket things (a key namespace, bytes at rest) on the latter. ListBuckets addresses no bucket, so it reaches the hooks with `Bucket` and `BucketOwner` empty — a by-bucket hook must let it through (or decide it by `Tenant`) rather than refuse an empty owner.
- **`Op.Operation`** is the S3 API operation name (`PutObject`, `CopyObject`, `DeleteObjects`, ...) and the field to aggregate on. It is set even for operations the gateway refuses outright (`DeleteBucket`, `PutBucketPolicy`, the other `NotImplemented` answers), so you can count what your users attempt; a request matching nothing is `s3gw.OpUnknown`.
- **`Op.Actions`** lists the `s3:*` actions the request was authorized for, the operation's own first. Several operations share an action (`GetObject` and `HeadObject`, every multipart write) and it is empty where authorization happens per object (`DeleteObjects`), so it is the field to *decide* on, not to aggregate on. A header adds an action, as on Amazon S3: `x-amz-tagging` on an upload needs `s3:PutObjectTagging`, the `x-amz-object-lock-*` headers `s3:PutObjectRetention` / `s3:PutObjectLegalHold`, `x-amz-bypass-governance-retention` `s3:BypassGovernanceRetention`, and a copy reads its source under `s3:GetObject`. Match with `slices.Contains`, never by position beyond the first.
- **`Op.BytesIn` / `BytesOut`** count bytes on the wire (an `aws-chunked` upload includes its framing), final once `next` returns. They measure transfer, not storage: a quota over bytes at rest needs the backend's inventory, since deletes, overwrites and versions carry no sizes through the hooks.
- **`Op.CopySource`** is the object a copy reads (front bucket, key, version id), set for CopyObject and UploadPartCopy and nil otherwise; `Op.Bucket` / `Op.Key` are the destination. It is resolved and authorized before the hooks, so an `Authorizer` can refuse on it and an audit log can say where the bytes came from.
- **`Op.Deleted`** is what a DeleteObjects request did, final once `next` returns: `Requested`, `Deleted` and `Failed` counts, and `Objects` — each entry's key, version id and the error code the client was given for it (empty when deleted). That operation has no `Op.Key`, so this is the only record of what it removed. The counts are in the JSON; `Objects` is not, since a request names up to 1000 keys — an audit log that needs them reads the field and writes them itself. `Deleted` counts entries the backend reported no error for, which on S3 includes keys that did not exist.
- **`Op.Request`** is what the client asked for about the object, **`Op.Response`** what the backend reported. Both are nil when there is nothing to report, so a zero value is never mistaken for an absent one.

  | | `Op.Request` | `Op.Response` |
  |---|---|---|
  | filled | before the `Authorizer` | once `next` returns — nil in an `Authorizer`, nil for a failed operation |
  | worth | a client claim | what the backend says it did |
  | `SSE`, `SSEKMSKeyID` | the mode and key id asked for | the encryption applied; absent after a request that asked for it = a backend that ignored it |
  | `StorageClass` | the class asked for | the class the object is in now, lifecycle transitions included, in the backend's own name. Reads only |
  | `Metadata` | the `x-amz-meta-*` sent with the write | the object's stored metadata. Reads only |
  | `Tags` | the tag set the request writes | — |
  | `ETag`, `VersionID` | — | the version this operation read or created |

  | operation | `Request` | `Response` |
  |---|---|---|
  | `GET`, `HEAD` | — | class, metadata, ETag, version id, SSE |
  | `GetObjectAttributes` | — | class, ETag, version id |
  | `PutObject`, POST upload, `CopyObject` | SSE, class, metadata, tags | SSE, ETag, version id |
  | `CreateMultipartUpload` | SSE, class, metadata, tags | SSE |
  | `PutObjectTagging` | tags | — |
  | `CompleteMultipartUpload` | — | SSE, ETag, version id |
  | `UploadPart`, `DeleteObject`, listings | — | — |

  `Tags` is the same set whichever way it was sent — the `x-amz-tagging` header, the POST field of that name, or the body of a PutObjectTagging, which the gateway reads before the hooks for this — and has passed S3's own limits by then. A PutObjectTagging with an empty set removes every tag and reports none. A copy reports the tags it sends whatever its `x-amz-tagging-directive`; without `REPLACE` the destination takes the source's tags, which the backend copies and no hook sees.

  A non-nil `Request` or `Response` means at least one field is set, not all: `Metadata` and `Tags` are nil whenever there are none. Guard the pointer, never the map — dereferencing a nil `*OpRequest` panics, indexing a nil map returns the zero value:

  ```go
  if op.Request != nil {
  	plan := op.Request.Metadata["plan"] // "" when there is no metadata at all
  }
  ```

### Refusing in the Authorizer

`Authorize` is a one-shot admission check with `Op` in hand: an exhausted quota or a suspended tenant from `BucketMetadata` / `KeyMetadata`, a class or key on `Op.Request` the plan does not allow, or an action a header added. What S3 models as a permission stays a permission — tags or a retention period on an upload are refused as such by their action:

```go
func (p plan) Authorize(_ context.Context, op *s3gw.Op) error {
	if !p.allowsTagging && slices.Contains(op.Actions, "s3:PutObjectTagging") {
		return s3err.AccessDenied()
	}
	return nil
}
```

Which tags are written is not something an action says, so that is decided on `Op.Request.Tags`: a key prefix the service keeps for itself, or a limit of this bucket's backend (from `BucketMetadata`) tighter than S3's.

```go
func (reservedTags) Authorize(_ context.Context, op *s3gw.Op) error {
	if op.Request == nil {
		return nil
	}
	for key := range op.Request.Tags {
		if strings.HasPrefix(key, "sys:") {
			return s3err.New(http.StatusBadRequest, "InvalidTag", "System tags cannot be added/updated by requester")
		}
	}
	return nil
}
```

This keeps a client from writing such a tag; it does not hide one the service wrote on the backend itself, which GetObjectTagging returns as stored.

An `*s3err.Error` decides what the client is told; any other error becomes a generic `InternalError`. The Authorizer has no completion signal, so it cannot count what is in flight — that is an interceptor's job.

### Metering in an interceptor

Meter after `next()`, in any layer. Two traps:

- **A client that disconnects mid-response** cancels the request context, which also aborts the backend transfer; `next` still returns promptly, with `BytesOut` counting what was actually sent (a truncated download reports the status it already sent, usually 200, and no error). The `ctx` your after-`next` code holds *is that canceled context*, so metering I/O that uses it fails with `context.Canceled` exactly for disconnected clients — and only for them. Detach it, or hand the self-contained `Op` to a queue:

  ```go
  gw.Use(func(ctx context.Context, op *s3gw.Op, next func() error) error {
  	err := next()
  	recordUsage(context.WithoutCancel(ctx), op.Tenant, op.BytesIn, op.BytesOut)
  	return err
  })
  ```

- **A client that retries** sends a new request, verified, authorized and metered on its own. Whether it counts toward a quota or an invoice is your decision, and on a write the first attempt may have left something behind: [Retries and write side effects](#retries-and-write-side-effects).

### Concurrency limiting

A cap on in-flight operations per tenant needs a release point, so it lives in an interceptor: acquire before `next`, release after it returns, and refuse rather than queue (a queued request holds a connection and its buffers for the whole wait):

```go
var inflight sync.Map // tenant -> *semaphore.Weighted; sized from your plan data
gw.Use(func(ctx context.Context, op *s3gw.Op, next func() error) error {
	s, _ := inflight.LoadOrStore(op.Tenant, semaphore.NewWeighted(32))
	sem := s.(*semaphore.Weighted)
	if !sem.TryAcquire(1) {
		return s3err.New(http.StatusServiceUnavailable, "SlowDown",
			"Please reduce your request rate.")
	}
	defer sem.Release(1)
	return next()
})
```

`503 SlowDown` is S3's own throttling answer, and the SDKs retry it with backoff. Refusing before `next` also bounds per-request memory: everything an operation allocates happens inside it, the largest single allocation being the 16 MiB cap on XML request bodies (object bodies stream in constant memory). What it cannot bound is traffic that never authenticates — hooks run only after verification — so it needs the global backstop from [In front of the gateway](#in-front-of-the-gateway) underneath it.

### Bandwidth limiting

Admission hooks cannot pace a stream, so `SetBandwidthLimit` selects the limiters per operation: `in` paces the request body as read off the wire (the bytes `BytesIn` counts), `out` the response body, `nil` means unlimited. The hook only selects — *sharing* a limiter is what makes it a cap, at the granularity you choose: one limiter per tenant caps that tenant's aggregate bandwidth across all its concurrent requests. `*rate.Limiter` satisfies the interface; the gateway waits in chunks of at most 32 KiB, so any burst ≥ 32 KiB works, and 256 KiB to 1 MiB is a practical range (the burst is also how far a stream runs ahead of the rate). A pacing failure aborts the request rather than letting it through unpaced.

```go
var limiters sync.Map // tenant -> *rate.Limiter; eviction is yours too
gw.SetBandwidthLimit(func(op *s3gw.Op) (in, out s3gw.BandwidthLimiter) {
	plan := op.KeyMetadata.(*Plan) // loaded by your store with the key
	if plan.BytesPerSec == 0 {
		return nil, nil // unlimited
	}
	l, _ := limiters.LoadOrStore(op.Tenant,
		rate.NewLimiter(rate.Limit(plan.BytesPerSec), 1024 * 1024)) // burst 1 MiB
	lim := l.(*rate.Limiter)
	return lim, lim // one budget for both directions
})
```

Key on tenant or user, never on an access key id: keys rotate (two are live during a rotation) and temporary keys can be minted in any number under one user, so a per-key budget is a multiplier the client controls, not a cap. `Op.Tenant` is the *requester's* tenant and `Op.BucketOwner` the bucket's; on a cross-tenant request, whether the bill belongs to the requester (`KeyMetadata` side) or the bucket owner (`BucketMetadata` side) is your business rule. The same keying applies to the concurrency semaphores above.

### Storage classes

Forwarding `x-amz-storage-class` as is means the tenant names the backend's classes — physical pools, tiers — which is backend layout leaking into the API. A `StorageClassMapper` puts the gateway in between:

```go
type tiering struct{}

// what each write tells the backend; size is s3gw.SizeUnknown for
// CreateMultipartUpload, CopyObject and POST uploads
func (tiering) ToBackend(op *s3gw.Op, size int64) string {
	if size == s3gw.SizeUnknown || size >= 64 * 1024 * 1024 {
		return "hdd" // the backend's name for the large-object pool
	}
	return "ssd"
}

// what the client is shown wherever the API reports a class
func (tiering) ToClient(op *s3gw.Op, backendClass string) string {
	return "STANDARD"
}

gw.SetStorageClassMapper(tiering{})
```

- `ToBackend` runs on every write after the hooks admitted it, with the full `Op` (tenant, bucket, metadata, and `Request.StorageClass` should you want to honor a request). Its answer replaces the client's header entirely, and the bucket's `DefaultStorageClass` with it; `""` sends none, the backend's default. Refusing a client that names a class at all stays an Authorizer decision.
- `ToClient` runs for every value the API would report — the `x-amz-storage-class` header of GetObject/HeadObject, the `StorageClass` element of ListObjects, ListObjectVersions, GetObjectAttributes, ListMultipartUploads and ListParts — so once per object in a listing: keep it cheap. It gets the backend's name, `""` included; `""` back omits the header or element, as S3 does for the default class.
- `Op.Response.StorageClass` keeps the backend's own name, before `ToClient`, so billing sees the real class.
- The two directions are one interface on purpose: mapping writes while reporting reads unmapped would show clients names they never asked for and S3 does not define. A mapper that means to pass one direction through writes it out — `return backendClass` in `ToClient`, and in `ToBackend` the requested class behind a nil check, since `Op.Request` is nil for a write that asked for nothing:

  ```go
  func (passthroughWrites) ToBackend(op *s3gw.Op, size int64) string {
  	if op.Request == nil {
  		return ""
  	}
  	return op.Request.StorageClass
  }
  ```

- Without a mapper both directions pass through unchanged, for a service that means to expose its backend's classes (Amazon S3 behind the gateway, say).

Where per-class billing comes from:

- **Never from the request side.** Nothing verifies a requested class — Ceph RGW refuses one it does not define with `InvalidArgument`, versitygw stores the object as `STANDARD` without a word, and no S3 write returns the class it landed in. The same applies to a class `ToBackend` chose: a name the backend does not define fails every write.
- **Reads report it** on `Op.Response.StorageClass`, which is where retrieval or request billing per class reads it.
- **Storage per class cannot come from the hooks at all**: lifecycle transitions and expirations happen inside the backend, and no request reaches the gateway. Sweep the backend buckets periodically — `ListObjectsV2` reports `Size` and `StorageClass` per object, `ListObjectVersions` the noncurrent versions, incomplete multipart parts appear in neither. Listings carry no user metadata or tags, so an attribute you want to aggregate storage by belongs in the storage class; otherwise the sweep needs a `HEAD` per object.

### KMS key ids

SSE-KMS names a key, and the key id the backend understands is its KMS's namespace — a Vault path, a key ARN in the operator's account. Forwarded as is, that namespace is what tenants write into their requests and read back from every encrypted object. A `KMSKeyMapper` has the same shape as the storage class mapper, for the same reason:

```go
type keyAliases struct{}

// keys belong to the bucket's owner: on a cross-tenant request Op.Tenant
// is the requester, and the object is still encrypted under the owner's key
func namespace(op *s3gw.Op) string { return "vault/" + op.BucketOwner + "/" }

// what an aws:kms write tells the backend; keyID is "" when the client
// named no key (S3's "use the default key")
func (keyAliases) ToBackend(op *s3gw.Op, keyID string) string {
	if keyID == "" {
		keyID = "default"
	}
	return namespace(op) + keyID // the backend KMS's name for it
}

// what the client is shown for a key id the backend reported; an id
// outside the owner's namespace is not something to show, so "" — never
// the backend's id itself
func (keyAliases) ToClient(op *s3gw.Op, keyID string) string {
	alias, ok := strings.CutPrefix(keyID, namespace(op))
	if !ok {
		return ""
	}
	return alias
}

gw.SetKMSKeyMapper(keyAliases{})
```

- `ToBackend` runs only for a write that asks for `aws:kms` (PutObject, POST upload, CopyObject, CreateMultipartUpload), after the hooks admitted it; SSE-S3 and unencrypted writes never consult it. Its answer replaces the client's key id entirely; `""` sends none, so the backend applies its default key. Whether the tenant may use the key it named is still the Authorizer's decision on `Request.SSEKMSKeyID`, which keeps the client's id.
- `ToClient` runs for every key id the backend reports — the `x-amz-server-side-encryption-aws-kms-key-id` header of writes and reads, and `KMSMasterKeyID` in GetBucketEncryption — and only then: a response without a key id (SSE-S3, unencrypted) has nothing to map. `""` omits the header or element; the encryption mode header is reported regardless.
- `Op.Response.SSEKMSKeyID` keeps the backend's own id, before `ToClient`.
- **Key on `Op.BucketOwner`, not `Op.Tenant`.** A bucket's default encryption is the owner's key, and a writer from another tenant admitted by a bucket policy writes under it, so the namespace is the bucket's — while `Op.Tenant` is whoever asked. A mapper keyed on the requester would resolve a cross-tenant write into the wrong namespace and, on a cross-tenant read, fail to recognize the owner's id and hand the requester the backend's. Fail closed there: a `ToClient` that cannot map an id returns `""`.
- The mapper resolves names; it does not decide whether to encrypt. Forcing encryption on a bucket is backend bucket configuration (default encryption, written by the control plane), which is exactly the case where `ToClient` matters: the backend then reports its own key id on every object.
- Without a mapper both directions pass through unchanged. One interface for both directions, as with storage classes: mapping the request while echoing the backend's id back would hand the tenant the backend's namespace anyway.

### Panics in hooks

The gateway recovers at the request boundary: the client gets an `InternalError` when nothing has been written yet, or an aborted connection when the response was already on its way, and the observer is called exactly once either way with a `*s3gw.PanicError` as `RequestInfo.Err`. Its message names the panic value; the stack is on the error:

```go
var pe *s3gw.PanicError
if errors.As(info.Err, &pe) {
	slog.Error("panic", "request_id", info.RequestID, "value", pe.Value, "stack", string(pe.Stack))
}
```

Two things it cannot do: a panic in a goroutine *your* hook starts is fatal to the process, as in any Go server, and a panic after `next()` still costs a retry of an operation that already ran. `panic(http.ErrAbortHandler)` keeps net/http's meaning: the request is aborted silently, with no observation.

### Do and don't

**Do**

- Meter after `next()` — the byte counts are final by then, in any layer.
- Refuse by returning without calling `next`; read what the store already loaded from `Op.BucketMetadata` / `Op.KeyMetadata`.
- Cap per-tenant in-flight operations in an interceptor: acquire before `next`, release after, refuse with `503 SlowDown`.
- Use `context.WithoutCancel(ctx)` for your own I/O after `next`, or hand the self-contained `Op` to a queue.
- Share limiters and semaphores at the granularity you mean to cap (tenant, user, bucket), with a limiter burst of 256 KiB–1 MiB.
- Install a `StorageClassMapper` when the backend's class names are not the API you mean to expose, and a `KMSKeyMapper` when its KMS key ids are not.

**Don't**

- Don't query the store again in a hook for data `Metadata` already carries.
- Don't count concurrency in the `Authorizer` — it has no release point — and don't expect a hook-level cap to shield against unauthenticated floods; that layer sits in front of the gateway.
- Don't use the request context as-is for post-`next` writes — it is canceled exactly for disconnected clients.
- Don't key limiters on access key ids: a per-key budget is a multiplier the client controls.
- Don't read `BytesOut` as stored bytes, don't bill a class from `Op.Request`, and don't expect the gateway to de-duplicate client retries.

## Retries and write side effects

An S3 client retries on its own — aws-sdk-go-v2 on any connection error, on **500, 502, 503 and 504**, and on the codes it knows as throttles (`SlowDown`, `Throttling*`, `RequestLimitExceeded`, ...) or as `RequestTimeout`, whatever status carries them. Codes it does not know are not retried, so a `403 QuotaExceeded` is answered once while a `503 SlowDown` is tried three times: the **code**, not the status, is what decides.

The gateway cannot de-duplicate any of it. Every attempt is a separate request — verified, authorized, hooked and metered on its own — S3 has no idempotency token, and `x-amz-request-id` is per attempt.

That costs nothing as long as an attempt fails *before* the backend runs it. The damage is in the narrow window where the operation succeeded but the client never learned it: a panic after `next()`, a 5xx raised on the way back, a client that gave up mid-response.

| operation | what each repeated attempt leaves behind |
|---|---|
| `PutObject`, `CopyObject`, versioned bucket | an extra **version**, noncurrent and billable — and undeletable until expiry under Object Lock |
| `DeleteObject` with no version id, versioned | an extra **delete marker**, stacked on the last |
| `CreateMultipartUpload` | an orphaned upload holding its parts |
| `CompleteMultipartUpload`, `AbortMultipartUpload` | `NoSuchUpload` — **the object exists, the client is told the upload failed** |
| conditional write (`If-None-Match: *`, `If-Match`) | `PreconditionFailed`, for a write that did happen |
| anything | one more count of `BytesIn`/`BytesOut`, requests, and whatever your quota decrements |
| unversioned overwrite, `UploadPart`, tagging/retention/legal hold, `DeleteObject` with a version id | nothing — these repeat cleanly |

- Keep fallible work **before** `next()`, where a failure costs an attempt and nothing else. Post-`next` code that can panic is what turns one successful write into three: recover in your own hook, or queue the work instead of doing I/O inline.
- Put `AbortIncompleteMultipartUpload` and a noncurrent-version expiration in the operator's baseline lifecycle rules. They are the only thing that clears retry debris.

## In front of the gateway

The handler and listener wrapping `Handler()`: everything that must run before signature verification, and the path-handling rules every hop in front must obey.

- **TLS is terminated by you, not the gateway.** `Handler()` speaks plain HTTP; serve it under TLS yourself (`http.Server.ListenAndServeTLS` around the same wrapping handler), or terminate at a fronting proxy or load balancer — a hop that then sits in the signature's verification path, with rules of its own: [Behind a TLS terminator](#behind-a-tls-terminator) below.
- Unauthenticated requests are not free. `GetKey` runs **before** signature verification — the secret is what verifies — so a well-formed `Authorization` header with a bogus access key still costs one store lookup, and a valid key with a bad signature costs the HMAC chain too — or, for a key carrying a `SigningKey`, a derivation whenever its scope misses the cache (see [Keeping the secret out of the gateway](#your-store)). A store should negative-cache unknown key ids (weighing the TTL against how soon a freshly issued key must start working), and rate limiting belongs **outside** `Handler()`, in a wrapping handler or the fronting proxy: the `Authorizer` runs only after verification and the policies, which is too late for DoS economics.
- The same placement rule holds for the **global** concurrency cap. The per-tenant in-flight limit from [Hooks and metering](#hooks-and-metering) only sees requests that verified and passed the policies; the flood that never authenticates — bogus key ids, broken signatures, each still costing a store lookup and HMAC work — never reaches a hook. Cap total connections at the listener (`netutil.LimitListener`), or total in-flight requests with a counting wrapper in the same handler that rate-limits. The two layers do different jobs: the interceptor keeps tenants fair with each other, the front cap keeps the process alive.
- That same wrapping layer is where a health-check endpoint and a request body cap (`http.MaxBytesReader`) go. To the gateway every path is S3 — `GET /` is an authenticated ListBuckets — and it deliberately caps nothing itself, for the same reason it sets no read or write timeouts.

- **The wrapper must be a plain `http.Handler`, never `http.ServeMux`** — any version, patterns or not. ServeMux canonicalizes request paths: it collapses `//`, resolves `.` and `..` segments, and answers a non-canonical path with a **301 redirect** to the cleaned one. Both halves break S3. Object keys are opaque strings — `a//b`, `a/./b` and `a/../b` name three distinct objects, so the "cleaned" path is a *different key*. And the SigV4 signature commits to the path exactly as the client signed it, so a client that follows the redirect re-requests a path it never signed and fails verification (this is why the gateway itself routes with a single catch-all and manual dispatch, and why the nginx example in [Behind a TLS terminator](#behind-a-tls-terminator) passes the request line through untouched — the same rule binds every hop in front of the gateway, proxies included). Route the few non-S3 paths by exact comparison on `r.URL.Path` inside a plain handler, as below — or serve health, metrics and pprof on a **separate listener**, which cannot collide with tenant traffic at all.

  ```go
  s3 := gw.Handler()
  h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
  	// "_" cannot appear in a bucket name, so no tenant can own this path
  	if r.URL.Path == "/_healthz" {
  		w.WriteHeader(http.StatusOK)
  		return
  	}
  	if !limiter.Allow(clientIP(r)) { // before verification — the Authorizer is too late
  		http.Error(w, "429 too many requests", http.StatusTooManyRequests)
  		return
  	}
  	r.Body = http.MaxBytesReader(w, r.Body, 5<<30) // 5 GiB, the largest accepted upload
  	// behind a proxy, also rewrite r.RemoteAddr to the real client here:
  	// it is what the access log records and aws:SourceIp conditions evaluate
  	s3.ServeHTTP(w, r)
  })
  log.Fatal(http.ListenAndServe(":8080", h))
  ```
- The signing region of a request is taken from its credential scope, so by default **any region verifies** — the signature commits to the region either way, and a front endpoint has no inherent region. A multi-region deployment should pin each endpoint with `SetRegion`: not for signature integrity, but so a client pointed at the wrong regional endpoint fails fast with AWS's own error (`AuthorizationHeaderMalformed`, naming the expected region) instead of silently being served cross-region, and so a leaked derived signing key stays scoped to its region as SigV4 intends. The pinned region is also what GetBucketLocation and HeadBucket report, keeping region discovery consistent with what the verifier accepts.
- **Virtual-hosted-style addressing** is opt-in: `SetVirtualHostSuffix("s3.example.com")` makes `bucket.s3.example.com` address the bucket while the path style keeps working on every other `Host` (see [Addressing](s3-api.md#addressing)). It needs a wildcard DNS record and a wildcard certificate at the TLS terminator; the terminator must pass `Host` through unchanged (the nginx and HAProxy examples below do), since it is both the bucket selector and part of what the client signed.

### Behind a TLS terminator

The gateway serves plain HTTP, so a real deployment puts a reverse proxy in front of it. SigV4 signs the request itself, which makes that proxy part of the verification path: anything it rewrites, the signature no longer covers. The rules below hold for any terminator; nginx and HAProxy configurations implementing them follow.

**What breaks every request.** Verification recomputes the signature over the request as it arrived, from `RequestURI`, the `Host` header and the headers the client listed as signed:

- **Preserve `Host`.** It is signed. CloudFront sends the *origin's* hostname unless the Host header is forwarded, which fails every signature; ALB preserves it. CloudFront also adds `X-Amz-Cf-Id` to every origin request; the gateway accepts that one `x-amz-*` header unsigned and never reads it.
- **Pass the request URI byte-for-byte** — no normalization, no re-encoding, no merging of `//`. Beyond the signature, this decides what the object key *is*: `a//b` and `a/b` are different keys, and `%2F` in a key is not a separator.
- **Do not alter signed headers.** Adding headers is safe — `X-Forwarded-*` is not signed — but rewriting or dropping one the client signed is not. That includes `Content-Length: 0` on a bodiless request: aws-cli's CRT transfer client signs it on CreateMultipartUpload, HeadObject and DeleteObject (the nginx and HAProxy configurations below pass it through).

**What breaks large transfers.** The gateway deliberately sets no read or write timeout so uploads and downloads are not cut off mid-stream; the proxy in front usually does, and often buffers:

- Stream request and response bodies; never spool them to the proxy's disk or memory first.
- Do not cap the body size below what you accept — a single PUT can be 5 GiB.
- Raise stream timeouts well above the slowest transfer you expect.
- Do not compress responses, and let `Expect: 100-continue` through — the AWS SDKs use it for uploads.

**What corrupts accounting.** A proxy that resends a failed request to another upstream turns one client PUT into two gateway requests — a duplicate upload, metered twice, and the gateway cannot tell them apart. Retrying a *connection* that never carried the request is fine; resending a request is not.

**What you lose.** Every request now arrives from the proxy, so the `RemoteAddr` the gateway sees is the proxy's — and `RemoteAddr` is not just the access-log field: it is the source address that bucket-policy [IP conditions](s3-api.md#ip-address-conditions) evaluate. The gateway does not interpret `X-Forwarded-For` — how many hops to trust is a property of the deployment, not of the gateway — so recovering the client address is yours, and there are two ways:

- **Prefer the PROXY protocol** when the hop in front can speak it (HAProxy's `send-proxy`, an AWS NLB, nginx's `stream` module): wrap the `net.Listener` with a PROXY-protocol-aware one (e.g. `github.com/pires/go-proxyproto`) before handing it to `http.Server.Serve`, and `RemoteAddr` carries the client address before HTTP is even parsed — the log and IP conditions need nothing further. The trust model is what makes it preferable: only the direct peer can send the header, and the listener's policy restricts which peer addresses may — one connection hop, no header parsing. **Restrict it**: a listener that accepts the PROXY header from anyone lets any direct connection spoof its source.
- **Next, a real-client-IP header your proxy overwrites** (nginx's `X-Real-IP` via `proxy_set_header X-Real-IP $remote_addr;`, Cloudflare's `CF-Connecting-IP`, CloudFront's `CloudFront-Viewer-Address`): single-valued and set by the trusted hop itself, so there is no list to reason about — read it in a handler wrapped around `gw.Handler()` and rewrite `RemoteAddr`. Two conditions make it trustworthy: the hop must **overwrite** the header unconditionally (a proxy that passes a client-supplied value through leaves it spoofable), and the handler must trust it only on requests that actually came from your proxy — it is still an HTTP header on a port anyone might reach directly.
- **`X-Forwarded-For` is the last resort**, for chains where only the appended list survives to the gateway: rewrite `RemoteAddr` from the entry appended by **your own** trusted hop — count from the right, and never trust what arrived from the client side, since any client can write this header too. That trust arithmetic is the bug class the two options above avoid.

Left unrecovered, conditions see the proxy's address and fail closed: IP-gated `Allow`s grant nothing and `NotIpAddress` `Deny`s fire for everyone — wrong, but never silently open. Also leave the `x-amz-request-id` response header alone: it is what ties a user's report to the log line explaining it (a proxy that starts the trace can instead hand its trace id in via `traceparent`, which `SetRequestID` turns into the request id — see [Observation](#observation)).

**The hop itself.** The scheme is not part of a SigV4 signature, so terminating TLS and forwarding over plain HTTP verifies correctly — but that hop carries object payloads and the requests authenticating them, so it belongs on a trusted network or under mTLS.

**nginx.** Every rule above is an explicit directive, and the defaults sit on the wrong side of most of them: uploads are spooled to disk, `client_max_body_size` is 1 MB, timeouts are 60 s, and `proxy_next_upstream` includes `error` and `timeout` — which resends a PUT:

```nginx
server {
    listen 443 ssl;
    server_name s3.example.com;

    merge_slashes off;            # object keys may contain //
    client_max_body_size 0;       # a single PUT can be 5 GiB
    proxy_request_buffering off;  # stream uploads rather than spool them
    proxy_http_version 1.1;

    location / {
        proxy_pass http://gateway:8080;   # no URI part: the request line is passed as sent
        proxy_set_header Host $http_host;
        proxy_set_header X-Real-IP $remote_addr;  # overwritten, never forwarded from the client
        proxy_next_upstream off;       # never resend a PUT elsewhere
        proxy_read_timeout 3600s;
        proxy_send_timeout 3600s;
    }
}
```

`proxy_pass` must have **no URI part**: with one, nginx passes the normalized path instead of the request line as sent. nginx's HTTP proxying cannot speak the PROXY protocol, so the client address travels in `X-Real-IP` — overwritten here on every request, exactly the real-IP-header contract from *What you lose* — and the wrapping handler rewrites `RemoteAddr` from it.

**HAProxy.** The defaults are mostly on the right side already: the request line and `Host` pass through untouched, bodies stream without spooling, and there is no body-size cap. What needs setting is the timeouts; what must stay off is `http-request normalize-uri` (it rewrites the path the client signed) and `option http-buffer-request` (it spools uploads). Connection-failure retries are safe — HAProxy does not resend a request whose body has started flowing — but do not add response-based `retry-on` conditions for writes:

```haproxy
defaults
    mode http
    timeout connect 5s
    timeout client  1h        # longer than the slowest transfer you accept
    timeout server  1h

frontend s3
    bind :443 ssl crt /etc/haproxy/certs/s3.example.com.pem
    default_backend gateway

backend gateway
    server gw1 gateway:8080 send-proxy-v2   # PROXY protocol: RemoteAddr is the client
```

`send-proxy-v2` pairs with the PROXY-protocol-aware listener from *What you lose* above: with both in place the gateway's `RemoteAddr` is the real client, and the access log and IP conditions need nothing further.

**Do**

- Terminate TLS in your own `http.Server` or at a fronting proxy that follows the [Behind a TLS terminator](#behind-a-tls-terminator) rules; keep the plain-HTTP leg behind it on a trusted network or under mTLS.
- Rate-limit and cap request bodies (`http.MaxBytesReader`) in the wrapping handler, before verification; negative-cache unknown access key ids in the store.
- Cap total connections or in-flight requests here (`netutil.LimitListener`, or a counter in the wrapper) — the interceptor-level cap only sees authenticated traffic.
- Serve health/metrics/pprof on a path no bucket name can collide with (`_`-prefixed) or on a separate listener.
- Behind a proxy, recover the real client address — it feeds the access log and `aws:SourceIp` conditions: prefer the PROXY protocol at the listener, then a real-IP header your proxy overwrites, and `X-Forwarded-For` only as a last resort (see [Behind a TLS terminator](#behind-a-tls-terminator)).
- Pin the accepted signing region per endpoint (`SetRegion`) in a multi-region deployment.

**Don't**

- Don't route with `http.ServeMux` or anything else that cleans paths or redirects — S3 keys and their signatures do not survive it.
- Don't let any hop rewrite the request line, its escaping, or the `x-amz-request-id` response header.
- Don't put rate limiting in the `Authorizer` — it runs after verification and the policies, which is too late for DoS economics.

## Checksum algorithms

S3 defines ten checksum algorithms; backends implement different subsets, and a client cannot tell which backend serves a bucket. So what the gateway offers is one setting for the whole service, never per backend: a service on several kinds of backend offers the algorithms **all** of them handle, and every bucket then behaves the same.

`SetChecksumSupport` replaces the support of every algorithm — one it does not name is refused, so the service offers exactly what it lists and a later change of the gateway's default does not widen it. Start from `DefaultChecksumSupport()` to change a few:

```go
support := s3gw.DefaultChecksumSupport()
// every backend we serve verifies and stores SHA512
support["SHA512"] = s3gw.ChecksumVerified
if err := gw.SetChecksumSupport(support); err != nil {
	log.Fatal(err)
}
```

- `ChecksumVerified` also lets clients send the algorithm as an `aws-chunked` trailer (the SDKs' default over https), which the gateway verifies itself; it needs an algorithm the `checksum` package computes (`checksum.Algorithm.Computable` — the XXHASH family is not, having no standard-library implementation). `ChecksumForwarded` passes value headers and the name on and leaves verification to the backend; a trailer is refused.
- Offering an algorithm is a promise for every bucket: check each backend verifies it (a wrong value must be refused, not stored), stores it and reports it back under the standard `x-amz-checksum-*` header. Where a backend stores an algorithm but reports it differently — Ceph RGW (tentacle) returns SHA512 as `x-rgw-checksum-sha512` — a `SetClientOptions` middleware renaming the header on the way in can close the gap; otherwise leave the algorithm out.
- A checksum of an algorithm you do not offer is not shown, even if the backend reports one (an object written to the backend directly, say): clients see the same set on every bucket.
- The generated conversions cover every algorithm, so offering one needs no code change beyond the setting. Keys are the upper-case S3 names (`checksum.Algorithm.Name`, e.g. `"SHA512"`); `SetChecksumSupport` errors on any other key, another spelling of a name included, and on `ChecksumVerified` for an algorithm the gateway cannot compute; call it before serving.

## Backend clients and the gateway's caches

The gateway's outbound side: `SetClientOptions` for tuning the clients it builds, one setting the backend itself needs, and the sizing of the client and signer caches.

- Backend clients are built by the gateway, but `SetClientOptions` lets you contribute `s3.Options` to every one it builds — a custom `Retryer`, an instrumented `HTTPClient` (an otelhttp transport is how you get per-backend latency and retry metrics, which the hooks cannot see), timeouts. The hook receives the backend definition, so options can differ per backend, and runs after the gateway's own settings — which are load-bearing for non-AWS backends, so override them only knowingly. Set it before serving: clients are cached per backend and keep the options they were built with.

  ```go
  // must be deterministic per backend: a cached client is reused without
  // consulting the hook again
  gw.SetClientOptions(func(b *store.Backend) []func(*s3.Options) {
  	return []func(*s3.Options){func(o *s3.Options) {
  		o.HTTPClient = &http.Client{ // per-backend latency/retry metrics live here
  			Transport: otelhttp.NewTransport(http.DefaultTransport),
  		}
  		o.Retryer = retry.AddWithMaxAttempts(retry.NewStandard(), 2)
  	}}
  })
  ```

  The `Retryer` does not apply to the writes that stream the client's body — PutObject, UploadPart and the POST upload. The gateway does not keep that body, so it sends those once and relays what the backend answered: a throttled backend's `503 SlowDown` reaches the client as that, and the client's own retry, which has the body, is the retry.
- **Refusing what a backend cannot do is a client option too.** Backends differ in what they honor, and some ignore a request field silently — Ceph RGW (tentacle) accepts `x-amz-checksum-algorithm` on CopyObject and keeps the source's checksum. The gateway forwards what it supports and cannot know each backend's gaps, but you do, and `SetClientOptions` receives the backend definition: an `Initialize` middleware that inspects the operation's input and returns an `*s3err.Error` refuses it before the network. That error reaches the client as it stands (code, message, status) and the observer as the request's outcome; `Initialize` runs once per operation, ahead of the SDK's retry loop, so the refusal is not retried. `s3gw/clientoptions_test.go` (`TestClientOptionsRefusal`) guards this pattern.

  ```go
  gw.SetClientOptions(func(b *store.Backend) []func(*s3.Options) {
  	if !isRGW(b) { // your store's knowledge of the backend
  		return nil
  	}
  	return []func(*s3.Options){func(o *s3.Options) {
  		o.APIOptions = append(o.APIOptions, func(stack *middleware.Stack) error {
  			return stack.Initialize.Add(middleware.InitializeMiddlewareFunc("RefuseCopyChecksum",
  				func(ctx context.Context, in middleware.InitializeInput, next middleware.InitializeHandler) (
  					middleware.InitializeOutput, middleware.Metadata, error,
  				) {
  					if cin, ok := in.Parameters.(*s3.CopyObjectInput); ok && cin.ChecksumAlgorithm != "" {
  						return middleware.InitializeOutput{}, middleware.Metadata{},
  							s3err.New(http.StatusNotImplemented, "NotImplemented",
  								"A checksum algorithm on CopyObject is not supported.")
  					}
  					return next.HandleInitialize(ctx, in)
  				}), middleware.Before)
  		})
  	}}
  })
  ```

  This is for what the backend cannot do. What your plan does not allow (a storage class, a key, an action) belongs in the Authorizer, which runs before the operation and sees `Op`; a backend-client middleware sees only the SDK input, after the hooks admitted the operation.
- **Reach backends over https in production.** Over a plain-http backend the gateway still verifies a client's trailing checksum (the SDKs' default on every https upload), but two things are lost. The backend cannot store it: the backend SDK recomputes a checksum over the streamed body only as a trailer, which it sends over https only, so later reads (and the PutObject response) report none. And the gateway-to-backend hop is unchecked: the body travels as `UNSIGNED-PAYLOAD` with no checksum and no TLS, so corruption between the gateway's verification and the backend's write goes undetected, now and later. With TLS terminated in front of the gateway and a private http leg behind it — a common layout — most uploads are affected. This is a known limitation, not a misconfiguration the gateway detects ([Checksums](s3-api.md#checksums)); keep plain http backends for development and tests.
- One backend requirement that is not a client option: **disable Nagle on the backend's frontend** — for Ceph RGW, `tcp_nodelay=1` in `rgw_frontends` (`rgw_frontend_extra_args` under cephadm). RGW's beast frontend leaves Nagle on by default and writes response headers and body separately, so any response body smaller than one MSS stalls ~40ms against the gateway's delayed ACK before its first byte is sent. The reach depends on the MSS: ~1.4KB bodies on a standard 1500 MTU, but **~9KB with jumbo frames** — on a datacenter network that is every small-object GET, at +40ms each (measured: 16KiB GET 43ms → 1.1ms once set). Go-based backends (versitygw) and AWS S3 are unaffected, as is the gateway's own front side — Go's HTTP server sets TCP_NODELAY on accepted connections.
- **Fault isolation is a circuit breaker per backend client, `SetBreaker`.** When a backend is down, every request for every bucket on it otherwise pays the dial or read timeout before failing, and the SDK's retries after it (bounded by its retry token bucket, but the *first* attempt is not) — enough parked handlers and the process is as down as the backend. The hook picks a `Breaker` (`Allow() bool`, `Report(ok bool)`) per client the gateway builds — once per backend identity, the client-cache key — and the gateway wraps every attempt the SDK makes, retries included: `Allow` before the network, `Report` after, with `ok` = the backend answered anything below 500. A 404 or 403 proves the backend is up; a 5xx, a transport failure or a timeout does not; a request the client abandoned (`context.Canceled`) is not reported at all, since it says nothing about the backend. A refused attempt costs serialization and signing (microseconds) and returns `503 ServiceUnavailable` to the client with a `*s3gw.BreakerOpen` cause for the observer (`errors.As(info.Err, &open)`; it names the backend by scheme and host — `aws:<region>` for Amazon S3 — never in the response). The SDK does not retry a refusal. Nothing is added to `Op`: which backend a bucket is on is your store's knowledge, and an Interceptor that needs to know can `errors.As` the error `next()` returns.

  `NewConsecutiveFailures(n, cooldown)` is the bundled breaker: open after `n` consecutive failures, then one probe per `cooldown` — a successful probe closes it, a failed one re-opens it, and an unreported probe (the client gave up) is simply followed by the next one a cooldown later, so it cannot wedge. `State()` is the metric to export. Size `n` above the SDK's retry attempts (3 by default) or a single request's retries open it. A rebuilt client (cache eviction) asks the hook again, so returning a fresh breaker means per-client state; return a shared one to aggregate — per endpoint across credentials, say, when several tenants' backend users share one RGW:

  ```go
  // per client: each backend identity trips on its own
  gw.SetBreaker(func(*store.Backend) s3gw.Breaker {
  	return s3gw.NewConsecutiveFailures(5, 30*time.Second)
  })

  // per endpoint: every credential set on the same RGW shares one breaker
  var byEndpoint sync.Map
  gw.SetBreaker(func(b *store.Backend) s3gw.Breaker {
  	br, _ := byEndpoint.LoadOrStore(b.Endpoint, s3gw.NewConsecutiveFailures(5, 30*time.Second))
  	return br.(s3gw.Breaker)
  })
  ```
- What the gateway does cache is derived from definitions, never a definition itself, and is bounded: backend **clients** (one per distinct endpoint/credentials, LRU, default 128 — `SetClientCacheSize`) and one derived SigV4 **signing key** per access key (default 512 slots — `SetSignerCacheSize`). Size them to the number of distinct backends and of access keys active at once; an evicted entry is rebuilt on its next request, so undersizing costs latency, not correctness.
- Whether they *are* sized right is answerable: `ClientCacheStats` / `SignerCacheStats` return a `CacheStats` snapshot — `Hits`, `Misses`, `Evictions` are monotonic counters, `Len` and `Capacity` the current fill and bound. The gateway keeps no history and never logs them; expose them from your metrics endpoint and let the collector derive rates, under the names the [metrics convention](metrics.md) gives them (`s3gw.cache.lookups` by `s3gw.cache.result`, `s3gw.cache.evictions`, `s3gw.cache.entries`, `s3gw.cache.capacity`, each by `s3gw.cache.name`). With OpenTelemetry that is one call, `otelmetric.RegisterCacheStats(mp, gw)` — a callback read at collection time, so no goroutine and no sampling interval of your own, and the counters are atomics so reading them costs nothing on the request path. With the Prometheus client directly, the same shape is a set of `*Func` collectors carrying the names the OpenTelemetry-to-Prometheus translation would give:

  ```go
  // one set of collectors per cache; the name is the label
  func cacheMetrics(reg prometheus.Registerer, name string, stats func() s3gw.CacheStats) {
  	labels := func(extra ...string) prometheus.Labels {
  		l := prometheus.Labels{"s3gw_cache_name": name}
  		for i := 0; i < len(extra); i += 2 {
  			l[extra[i]] = extra[i+1]
  		}
  		return l
  	}
  	counter := func(metric, help string, l prometheus.Labels, get func(s3gw.CacheStats) uint64) prometheus.Collector {
  		return prometheus.NewCounterFunc(prometheus.CounterOpts{Name: metric, Help: help, ConstLabels: l},
  			func() float64 { return float64(get(stats())) })
  	}
  	gauge := func(metric, help string, get func(s3gw.CacheStats) int) prometheus.Collector {
  		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: metric, Help: help, ConstLabels: labels()},
  			func() float64 { return float64(get(stats())) })
  	}
  	reg.MustRegister(
  		counter("s3gw_cache_lookups_total", semconv.MetricS3GWCacheLookupsDescription, labels("s3gw_cache_result", "hit"), func(s s3gw.CacheStats) uint64 { return s.Hits }),
  		counter("s3gw_cache_lookups_total", semconv.MetricS3GWCacheLookupsDescription, labels("s3gw_cache_result", "miss"), func(s s3gw.CacheStats) uint64 { return s.Misses }),
  		counter("s3gw_cache_evictions_total", semconv.MetricS3GWCacheEvictionsDescription, labels(), func(s s3gw.CacheStats) uint64 { return s.Evictions }),
  		gauge("s3gw_cache_entries", semconv.MetricS3GWCacheEntriesDescription, func(s s3gw.CacheStats) int { return s.Len }),
  		gauge("s3gw_cache_capacity", semconv.MetricS3GWCacheCapacityDescription, func(s s3gw.CacheStats) int { return s.Capacity }),
  	)
  }

  cacheMetrics(prometheus.DefaultRegisterer, "client", gw.ClientCacheStats)
  cacheMetrics(prometheus.DefaultRegisterer, "signer", gw.SignerCacheStats)
  // served on the metrics listener, not under the S3 handler
  ```

  Each `stats()` call takes its own snapshot, so a scrape reads the fields moments apart — fine for monitoring, which is what they are for. `SetSignerCacheSize` rebuilds the signer cache but carries its counters over, so they never go backwards. What to look at, per cache:

  | signal | reads as | do |
  |---|---|---|
  | `rate(evictions)` rising, `entries` ≈ `capacity` | more distinct backends / active keys than slots; every eviction is a client (connection pool) rebuilt or a signing key re-derived on the next request | raise `SetClientCacheSize` / `SetSignerCacheSize` |
  | signer: `rate(evictions)` > 0, `entries` ≪ `capacity` | hot keys colliding in the direct-mapped table (they displace each other on every alternation) | more slots lower the odds; it costs only memory |
  | `lookups{result=miss}` growing with `evictions` ≈ 0 | cold fills — new tenants, a restart | nothing; a miss is one build |
  | client: `lookups{result=miss}` keeps growing, `entries` small, `evictions` ≈ 0 | the same few backends miss again and again — a backend definition is varying between requests (credentials, endpoint spelling, `SetDefaults` not applied), so each variant is a new client | fix the store: a client is keyed by endpoint, region, credentials and path style, and `Backend.SetDefaults` must run before the definition is returned |

  A one-shot check without a metrics stack is the same two calls: log `gw.ClientCacheStats()` and `gw.SignerCacheStats()` from a debug endpoint or on shutdown and compare `Evictions` with `Len`/`Capacity` as above.

**Do**

- Set `SetClientOptions` before serving, and keep it deterministic per backend — a cached client never consults it again.
- Refuse a request field a backend would silently ignore with an `Initialize` middleware returning an `*s3err.Error`, per backend.
- Instrument the backend `HTTPClient` (e.g. an otelhttp transport) for per-backend latency and retry metrics; the hooks cannot see them.
- Set `tcp_nodelay=1` on a Ceph RGW backend's frontend; without it small-object GETs stall ~40ms per request.
- Size the caches to what is active at once and poll the stats to verify.
- Guard backends with `SetBreaker` and size `failures` above the SDK's retry attempts; export the bundled breaker's `State()`.

**Don't**

- Don't override the gateway's own client settings casually — the unsigned-payload and checksum settings are load-bearing for non-AWS backends.
- Don't change client options at runtime and expect existing clients to pick them up; they keep what they were built with.
- Don't build a breaker in an Interceptor: it sees one error per request, not per attempt, and does not know the backend.

## Running without a backend

A service built on the gateway can run with no backend at all: the gateway, your hooks, a store of your own and an object store of its own, in one process. That is how you ship a local stand-in for the service — an emulator its users develop and test against — that answers with the service's own code: signature verification, policies, your Authorizer and mappers, the error wording and every refusal are the ones production runs.

- **`SetBackendFactory` is where a backend that is not an S3 endpoint comes in.** It is given the backend definition and returns the client that serves it; a nil client leaves that backend to the gateway's own SDK client, so one process can mix the two. Its client is cached like any other — by backend identity (endpoint, region, credentials, path style), not by bucket — so the function must be deterministic over those fields, and `SetClientOptions` and `SetBreaker` do not apply to it.

  ```go
  be := localbackend.New()
  gw.SetBackendFactory(func(context.Context, *store.Backend) (s3gw.BackendClient, error) {
  	return be, nil
  })
  ```
- **`s3gw/localbackend` is the object store.** One `Backend` holds every bucket, whatever backend a definition names, so your store's definitions only have to agree with each other on endpoint, region and access key (the copy operations require one backend). It implements what the gateway calls — objects, versions and delete markers, listings and their paging, multipart uploads, copies, tags, Object Lock, checksums — and reports failures with S3's codes and statuses, which the gateway words as it does for any backend.
- **`New` holds everything in memory; `Open(dir)` keeps it in a directory**, so that buckets and objects are there again when the emulator is started the next time. Call `Close` on shutdown. The two are one backend and answer alike; a body is written to a file as it is read, so an upload is not bounded by memory, and a multipart completion or a copy shares the bytes already stored instead of copying them. Changes reach the directory a moment after the request that made them is answered and nothing is synced to the device: the state survives the process ending, by `Close` or by a crash, and is not promised to survive a power loss. One directory serves one `Backend` at a time, which nothing enforces. Your own store's definitions are a separate matter — keep them where they survive too, and reconcile at startup a bucket one side has and the other lacks.
- **Your control plane provisions it as it provisions a real backend.** Besides the gateway's methods, a `Backend` has `CreateBucket`, `DeleteBucket`, `PutBucketVersioning`, `PutObjectLockConfiguration` and `PutBucketEncryption`, with the signatures of the SDK's `*s3.Client`. A control plane written against an interface over the SDK client takes either, so the emulator's control plane is the production one with two things replaced: the definition store it writes and the backend it provisions.

  ```go
  // satisfied by *s3.Client in production and *localbackend.Backend in the emulator
  type backendAdmin interface {
  	CreateBucket(context.Context, *s3.CreateBucketInput, ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
  	DeleteBucket(context.Context, *s3.DeleteBucketInput, ...func(*s3.Options)) (*s3.DeleteBucketOutput, error)
  	PutBucketVersioning(context.Context, *s3.PutBucketVersioningInput, ...func(*s3.Options)) (*s3.PutBucketVersioningOutput, error)
  }
  ```
- **Credentials are your store's, as always.** An emulator's store can return a key it generated at startup (or one it was started with) for a default tenant, and issue more through the emulated control plane. Signatures are verified as in production, so a client that signs wrongly finds out locally.
- **What it does not do** is what a backend does on its own schedule or beyond the API: lifecycle expiration and replication do not happen, nothing is encrypted (the mode and key id are recorded and reported), and a storage class is a label with no tier behind it. GetPart reads a completed upload's parts for as long as the version it made exists. It is a stand-in either way: with `New` the data is gone with the process, and with `Open` it is kept without the care storage takes (no sync to the device, no redundancy, one file of metadata rewritten whole).
- **Where it differs from your backend is measurable.** Where S3 and a backend disagree, `localbackend` follows S3. The suites in this repository run against it — `S3RP_TEST_BACKEND_ENDPOINT=memory ./s3fidelity/run.sh` and the same for `./s3tests/run.sh` — and so can your own, against both compositions of your service: what passes on one and fails on the other is the list of differences to document for the emulator's users.

A backend client of your own goes through the same hook, and has three habits of the SDK client to keep (they are on `s3gw.BackendClient`): read a write's body to its end and fail the write with the read's error in the chain, since the gateway verifies the payload as it is read; report failures as the SDK does, a `smithy.APIError` for the code inside an `*awshttp.ResponseError` for the status; and compute the checksum a write names in `ChecksumAlgorithm`. Implement `s3gw.StreamChecksummer` to say it can do the last over a body it reads once — otherwise the gateway assumes the SDK client's limit and forwards a trailing checksum's algorithm only when the definition's endpoint is https.

**Do**

- Build the emulator from the same packages as the service, replacing only the store and the backend.
- Run your conformance tests against both compositions and publish the differences.

**Don't**

- Don't use `localbackend` to hold data you cannot lose: `New` keeps nothing, and `Open` keeps it as a development tool does.
- Don't make the factory depend on the bucket: its client is cached per backend and serves every bucket of it.

## The other packages

The other packages are usable on their own: `sigv4` (server-side SigV4 verification and `aws-chunked` decoding), `policy` (AWS-style policy evaluation), `s3err`, `s3xml`, `checksum` and `cors`. `checksum`, `policy` and `s3xml` depend only on the standard library.
