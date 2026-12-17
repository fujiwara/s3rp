package s3gw

import (
	"context"
	"fmt"
	"strings"

	"github.com/fujiwara/s3rp/store"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
)

// mergeRepeatedHeadersMiddleware folds header fields the SDK emitted as
// repeated lines into one comma-joined line before signing. The canonical
// request is identical either way, but Ceph RGW reconstructs it wrongly
// from repeated lines and refuses the signature.
func mergeRepeatedHeadersMiddleware(stack *middleware.Stack) error {
	return stack.Finalize.Insert(middleware.FinalizeMiddlewareFunc("MergeRepeatedHeaders",
		func(ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler) (
			middleware.FinalizeOutput, middleware.Metadata, error,
		) {
			if req, ok := in.Request.(*smithyhttp.Request); ok {
				for k, vs := range req.Header {
					if len(vs) > 1 {
						req.Header[k] = []string{strings.Join(vs, ",")}
					}
				}
			}
			return next.HandleFinalize(ctx, in)
		}), "Signing", middleware.Before)
}

// BackendClient is the S3 client methods the gateway calls on a backend.
// The aws-sdk's *s3.Client is the implementation the gateway builds for
// itself; SetBackendFactory supplies another (an in-process object store,
// as s3gw/localbackend), and SetBackend a stub in tests.
//
// An implementation that is not an SDK client must keep three habits of
// one. It reads a write's Body to its end and fails the write when the read
// fails, keeping that error in the chain: the gateway verifies the payload
// as it is read, so the error is the refusal the client is owed. It reports
// failures as the SDK does — a smithy.APIError for the code and an
// *awshttp.ResponseError for the status — because that is what
// s3err.FromSDKError maps. And it computes the checksum a write names in
// ChecksumAlgorithm, which the SDK client does on the way to the backend.
type BackendClient interface {
	GetObject(ctx context.Context, in *s3.GetObjectInput, optFns ...func(*s3.Options)) (*s3.GetObjectOutput, error)
	GetObjectAttributes(ctx context.Context, in *s3.GetObjectAttributesInput, optFns ...func(*s3.Options)) (*s3.GetObjectAttributesOutput, error)
	PutObject(ctx context.Context, in *s3.PutObjectInput, optFns ...func(*s3.Options)) (*s3.PutObjectOutput, error)
	HeadObject(ctx context.Context, in *s3.HeadObjectInput, optFns ...func(*s3.Options)) (*s3.HeadObjectOutput, error)
	DeleteObject(ctx context.Context, in *s3.DeleteObjectInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectOutput, error)
	ListObjectsV2(ctx context.Context, in *s3.ListObjectsV2Input, optFns ...func(*s3.Options)) (*s3.ListObjectsV2Output, error)
	HeadBucket(ctx context.Context, in *s3.HeadBucketInput, optFns ...func(*s3.Options)) (*s3.HeadBucketOutput, error)
	CreateMultipartUpload(ctx context.Context, in *s3.CreateMultipartUploadInput, optFns ...func(*s3.Options)) (*s3.CreateMultipartUploadOutput, error)
	UploadPart(ctx context.Context, in *s3.UploadPartInput, optFns ...func(*s3.Options)) (*s3.UploadPartOutput, error)
	CompleteMultipartUpload(ctx context.Context, in *s3.CompleteMultipartUploadInput, optFns ...func(*s3.Options)) (*s3.CompleteMultipartUploadOutput, error)
	AbortMultipartUpload(ctx context.Context, in *s3.AbortMultipartUploadInput, optFns ...func(*s3.Options)) (*s3.AbortMultipartUploadOutput, error)
	ListParts(ctx context.Context, in *s3.ListPartsInput, optFns ...func(*s3.Options)) (*s3.ListPartsOutput, error)
	GetPart(ctx context.Context, in *s3.GetPartInput, optFns ...func(*s3.Options)) (*s3.GetPartOutput, error)
	ListMultipartUploads(ctx context.Context, in *s3.ListMultipartUploadsInput, optFns ...func(*s3.Options)) (*s3.ListMultipartUploadsOutput, error)
	ListObjects(ctx context.Context, in *s3.ListObjectsInput, optFns ...func(*s3.Options)) (*s3.ListObjectsOutput, error)
	DeleteObjects(ctx context.Context, in *s3.DeleteObjectsInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectsOutput, error)
	CopyObject(ctx context.Context, in *s3.CopyObjectInput, optFns ...func(*s3.Options)) (*s3.CopyObjectOutput, error)
	UploadPartCopy(ctx context.Context, in *s3.UploadPartCopyInput, optFns ...func(*s3.Options)) (*s3.UploadPartCopyOutput, error)
	GetBucketVersioning(ctx context.Context, in *s3.GetBucketVersioningInput, optFns ...func(*s3.Options)) (*s3.GetBucketVersioningOutput, error)
	GetBucketEncryption(ctx context.Context, in *s3.GetBucketEncryptionInput, optFns ...func(*s3.Options)) (*s3.GetBucketEncryptionOutput, error)
	ListObjectVersions(ctx context.Context, in *s3.ListObjectVersionsInput, optFns ...func(*s3.Options)) (*s3.ListObjectVersionsOutput, error)
	GetObjectTagging(ctx context.Context, in *s3.GetObjectTaggingInput, optFns ...func(*s3.Options)) (*s3.GetObjectTaggingOutput, error)
	PutObjectTagging(ctx context.Context, in *s3.PutObjectTaggingInput, optFns ...func(*s3.Options)) (*s3.PutObjectTaggingOutput, error)
	DeleteObjectTagging(ctx context.Context, in *s3.DeleteObjectTaggingInput, optFns ...func(*s3.Options)) (*s3.DeleteObjectTaggingOutput, error)
	GetObjectLockConfiguration(ctx context.Context, in *s3.GetObjectLockConfigurationInput, optFns ...func(*s3.Options)) (*s3.GetObjectLockConfigurationOutput, error)
	GetObjectRetention(ctx context.Context, in *s3.GetObjectRetentionInput, optFns ...func(*s3.Options)) (*s3.GetObjectRetentionOutput, error)
	PutObjectRetention(ctx context.Context, in *s3.PutObjectRetentionInput, optFns ...func(*s3.Options)) (*s3.PutObjectRetentionOutput, error)
	GetObjectLegalHold(ctx context.Context, in *s3.GetObjectLegalHoldInput, optFns ...func(*s3.Options)) (*s3.GetObjectLegalHoldOutput, error)
	PutObjectLegalHold(ctx context.Context, in *s3.PutObjectLegalHoldInput, optFns ...func(*s3.Options)) (*s3.PutObjectLegalHoldOutput, error)
}

// StreamChecksummer is implemented by a BackendClient that says for itself
// whether it can compute the checksum a write names in ChecksumAlgorithm
// over a body it can read only once. The SDK client can over https only
// (see trailerChecksumAlgorithm), which is what the gateway assumes of a
// client that does not implement this.
type StreamChecksummer interface {
	ChecksumsStream() bool
}

// sendOnce is the option of a backend call whose body is the client's own
// stream: PutObject, UploadPart and the POST upload. That body cannot be
// sent a second time, so a retry fails before it reaches the backend, with
// the SDK's "failed to rewind" in place of what the first attempt was
// answered — a backend's 503 SlowDown became a 502, after a backoff. With
// one attempt the answer is the backend's and the cause is the failure. It
// outranks a Retryer from SetClientOptions, which the SDK wraps for the
// call.
func sendOnce(o *s3.Options) {
	o.RetryMaxAttempts = 1
}

func newBackendClient(ctx context.Context, b *store.Backend, clientOptions func(*store.Backend) []func(*s3.Options), breaker func(*store.Backend) Breaker) (BackendClient, error) {
	optFns := []func(*awsconfig.LoadOptions) error{
		awsconfig.WithRegion(b.Region),
	}
	if b.AccessKeyID != "" {
		optFns = append(optFns, awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(b.AccessKeyID, b.SecretAccessKey.String(), ""),
		))
	} // otherwise the SDK default credential chain is used
	cfg, err := awsconfig.LoadDefaultConfig(ctx, optFns...)
	if err != nil {
		return nil, fmt.Errorf("failed to load aws config: %w", err)
	}
	var extra []func(*s3.Options)
	if clientOptions != nil {
		extra = clientOptions(b)
	}
	var br Breaker
	if breaker != nil {
		br = breaker(b)
	}
	client := s3.NewFromConfig(cfg, func(o *s3.Options) {
		if b.Endpoint != "" {
			o.BaseEndpoint = aws.String(b.Endpoint)
		} // otherwise the SDK resolves the AWS S3 endpoint from the region
		// nil-safe: a Store is expected to have applied Backend.SetDefaults,
		// but never panic in the request path if one did not
		o.UsePathStyle = b.UsePathStyle != nil && *b.UsePathStyle
		// the request body from the client is not seekable, so the SDK
		// cannot compute a payload hash over plain http endpoints
		o.APIOptions = append(o.APIOptions, v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware)
		// the SDK serializes x-amz-object-attributes as one header line per
		// attribute; Ceph RGW mis-canonicalizes repeated headers when
		// verifying the signature and answers 403. Merging them into the
		// equivalent single comma-joined header (the same canonical form)
		// keeps both RGW and AWS verifying.
		o.APIOptions = append(o.APIOptions, mergeRepeatedHeadersMiddleware)
		// fail fast toward a backend its breaker has opened; see SetBreaker
		if br != nil {
			o.APIOptions = append(o.APIOptions, breakerMiddleware(b, br))
		}
		// default CRC32 trailer checksums re-introduce aws-chunked
		// encoding, which some S3-compatible backends reject
		o.RequestChecksumCalculation = aws.RequestChecksumCalculationWhenRequired
		o.ResponseChecksumValidation = aws.ResponseChecksumValidationWhenRequired
		// the service's options come last, so they can adjust or knowingly
		// override the defaults above
		for _, fn := range extra {
			fn(o)
		}
	})
	return client, nil
}
