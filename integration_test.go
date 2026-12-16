package s3rp_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/fujiwara/s3rp"
	"github.com/fujiwara/s3rp/s3gw"
	"github.com/fujiwara/s3rp/s3gw/localbackend"
	"github.com/fujiwara/s3rp/store"
)

const (
	testAccessKeyID     = "S3RPTESTKEY001"
	testSecretAccessKey = "testsecret001"
)

// integrationBackend is the backend one run of the suite is served by.
type integrationBackend struct {
	endpoint, key, secret string
	// admin is the backend as a control plane reaches it, to provision what
	// the gateway does not proxy
	admin backendAdmin
	// attach connects an assembled app to a backend that is not reached
	// through the endpoint; nil for one that is
	attach func(app *s3rp.S3RP)
}

type backendAdmin interface {
	CreateBucket(ctx context.Context, in *s3.CreateBucketInput, optFns ...func(*s3.Options)) (*s3.CreateBucketOutput, error)
	PutBucketVersioning(ctx context.Context, in *s3.PutBucketVersioningInput, optFns ...func(*s3.Options)) (*s3.PutBucketVersioningOutput, error)
}

func (b integrationBackend) newApp(t *testing.T, cfg *s3rp.Config) *s3rp.S3RP {
	t.Helper()
	cfg.SetDefaults()
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	app, err := s3rp.New(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if b.attach != nil {
		b.attach(app)
	}
	return app
}

// Integration test against a real S3-compatible backend (versitygw).
// Run: docker compose up -d && S3RP_TEST_BACKEND_ENDPOINT=http://localhost:7070 go test ./...
func TestIntegration(t *testing.T) {
	endpoint := os.Getenv("S3RP_TEST_BACKEND_ENDPOINT")
	if endpoint == "" {
		t.Skip("S3RP_TEST_BACKEND_ENDPOINT is not set")
	}
	backendKey := envOr("S3RP_TEST_BACKEND_ACCESS_KEY_ID", "backendkey")
	backendSecret := envOr("S3RP_TEST_BACKEND_SECRET_ACCESS_KEY", "backendsecret")
	runIntegration(t, integrationBackend{
		endpoint: endpoint, key: backendKey, secret: backendSecret,
		admin: newS3Client(t, endpoint, backendKey, backendSecret),
	})
}

// The same suite with no backend to start: every bucket is served by the
// in-process backend, once held in memory and once kept in a directory, so
// these runs are part of plain go test.
func TestIntegrationInProcess(t *testing.T) {
	backends := map[string]func(t *testing.T) *localbackend.Backend{
		"memory": func(*testing.T) *localbackend.Backend { return localbackend.New() },
		"directory": func(t *testing.T) *localbackend.Backend {
			be, err := localbackend.Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := be.Close(); err != nil {
					t.Errorf("Close: %v", err)
				}
			})
			return be
		},
	}
	for name, newBackend := range backends {
		t.Run(name, func(t *testing.T) {
			be := newBackend(t)
			runIntegration(t, integrationBackend{
				// never dialed; the scheme is what config validation asks for
				endpoint: "http://localbackend.invalid", key: "backendkey", secret: "backendsecret",
				admin: be,
				attach: func(app *s3rp.S3RP) {
					app.SetBackendFactory(func(context.Context, *store.Backend) (s3gw.BackendClient, error) {
						return be, nil
					})
				},
			})
		})
	}
}

func runIntegration(t *testing.T, backend integrationBackend) {
	endpoint, backendKey, backendSecret := backend.endpoint, backend.key, backend.secret
	const backendBucket = "s3rp-it-backend"

	// create the backend bucket directly (s3rp does not proxy CreateBucket)
	backendClient := backend.admin
	_, err := backendClient.CreateBucket(t.Context(), &s3.CreateBucketInput{
		Bucket: aws.String(backendBucket),
	})
	if err != nil {
		if _, ok := errors.AsType[*types.BucketAlreadyOwnedByYou](err); !ok {
			t.Fatalf("failed to create backend bucket: %v", err)
		}
	}

	cfg := &s3rp.Config{
		Tenants: []*s3rp.TenantConfig{
			{
				Name: "it-tenant",
				Users: []*s3rp.UserConfig{
					{
						Name: "ituser",
						Keys: []*s3rp.KeyConfig{
							{AccessKeyID: testAccessKeyID, SecretAccessKey: testSecretAccessKey},
						},
					},
				},
				Buckets: []*s3rp.BucketConfig{
					{
						Name: "it-bucket",
						Backend: &s3rp.BackendConfig{
							Endpoint:        endpoint,
							Bucket:          backendBucket,
							AccessKeyID:     backendKey,
							SecretAccessKey: s3rp.Password(backendSecret),
						},
					},
				},
			},
		},
	}
	// with a collector to send to, the run doubles as the metrics
	// convention's live check: CI points this at weaver live-check
	if os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" {
		cfg.Metrics = &s3rp.MetricsConfig{Tenant: true, Bucket: true}
	}
	app := backend.newApp(t, cfg)
	t.Cleanup(func() {
		// t.Context() is already done in cleanup; bound the final flush so
		// an unreachable collector cannot hold the suite
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := app.Shutdown(ctx); err != nil {
			t.Errorf("failed to flush metrics: %v", err)
		}
	})
	ts := httptest.NewServer(app.Handler())
	t.Cleanup(ts.Close)
	client := newS3Client(t, ts.URL, testAccessKeyID, testSecretAccessKey)

	content := strings.Repeat("s3rp integration test payload ", 10000) // ~300KB
	t.Run("PutObject", func(t *testing.T) {
		// the SDK default checksum settings exercise the aws-chunked path
		out, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket:      aws.String("it-bucket"),
			Key:         aws.String("dir/test.txt"),
			Body:        strings.NewReader(content),
			ContentType: aws.String("text/plain"),
			Metadata:    map[string]string{"origin": "s3rp-integration"},
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToString(out.ETag) == "" {
			t.Error("expect ETag")
		}
	})
	t.Run("GetObject", func(t *testing.T) {
		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		body, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != content {
			t.Errorf("content mismatch: got %d bytes, want %d", len(body), len(content))
		}
		if got := out.Metadata["origin"]; got != "s3rp-integration" {
			t.Errorf("metadata mismatch: %v", out.Metadata)
		}
	})
	t.Run("HeadObject", func(t *testing.T) {
		out, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToInt64(out.ContentLength) != int64(len(content)) {
			t.Errorf("unexpected content length %v", out.ContentLength)
		}
	})
	t.Run("RangeGet", func(t *testing.T) {
		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
			Range:  aws.String("bytes=0-9"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		body, _ := io.ReadAll(out.Body)
		if string(body) != content[:10] {
			t.Errorf("unexpected range body %q", body)
		}
	})
	t.Run("ListObjectsV2", func(t *testing.T) {
		out, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
			Bucket: aws.String("it-bucket"),
			Prefix: aws.String("dir/"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToString(out.Name) != "it-bucket" {
			t.Errorf("expect it-bucket, got %s", aws.ToString(out.Name))
		}
		found := false
		for _, obj := range out.Contents {
			if aws.ToString(obj.Key) == "dir/test.txt" {
				found = true
			}
		}
		if !found {
			t.Errorf("dir/test.txt not found in %v", out.Contents)
		}
	})
	t.Run("HeadBucket", func(t *testing.T) {
		out, err := client.HeadBucket(t.Context(), &s3.HeadBucketInput{
			Bucket: aws.String("it-bucket"),
		})
		if err != nil {
			t.Fatal(err)
		}
		// the gateway's region (us-east-1 when not pinned), never the backend's
		if aws.ToString(out.BucketRegion) != "us-east-1" {
			t.Errorf("unexpected bucket region %v", out.BucketRegion)
		}
	})
	t.Run("ListBuckets", func(t *testing.T) {
		out, err := client.ListBuckets(t.Context(), &s3.ListBucketsInput{})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Buckets) != 1 || aws.ToString(out.Buckets[0].Name) != "it-bucket" {
			t.Errorf("unexpected buckets %v", out.Buckets)
		}
	})
	t.Run("UploadPartCopy", func(t *testing.T) {
		// source object of at least 5MiB for a non-last copied part
		src := strings.Repeat("s", 5*1024*1024)
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/upc-src.bin"),
			Body:   strings.NewReader(src),
		}); err != nil {
			t.Fatal(err)
		}
		create, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/upc-dst.bin"),
		})
		if err != nil {
			t.Fatal(err)
		}
		part1, err := client.UploadPartCopy(t.Context(), &s3.UploadPartCopyInput{
			Bucket:     aws.String("it-bucket"),
			Key:        aws.String("dir/upc-dst.bin"),
			UploadId:   create.UploadId,
			PartNumber: aws.Int32(1),
			CopySource: aws.String("it-bucket/dir/upc-src.bin"),
		})
		if err != nil {
			t.Fatal(err)
		}
		part2, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket:     aws.String("it-bucket"),
			Key:        aws.String("dir/upc-dst.bin"),
			UploadId:   create.UploadId,
			PartNumber: aws.Int32(2),
			Body:       strings.NewReader("tail"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
			Bucket:   aws.String("it-bucket"),
			Key:      aws.String("dir/upc-dst.bin"),
			UploadId: create.UploadId,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{
				{ETag: part1.CopyPartResult.ETag, PartNumber: aws.Int32(1)},
				{ETag: part2.ETag, PartNumber: aws.Int32(2)},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		head, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/upc-dst.bin"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToInt64(head.ContentLength) != int64(len(src)+4) {
			t.Errorf("unexpected size %v", head.ContentLength)
		}
		if _, err := client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
			Bucket: aws.String("it-bucket"),
			Delete: &types.Delete{Objects: []types.ObjectIdentifier{
				{Key: aws.String("dir/upc-src.bin")},
				{Key: aws.String("dir/upc-dst.bin")},
			}},
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("GetPart", func(t *testing.T) {
		key := aws.String("dir/getpart.bin")
		create, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{Bucket: aws.String("it-bucket"), Key: key})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			client.AbortMultipartUpload(context.WithoutCancel(t.Context()), &s3.AbortMultipartUploadInput{
				Bucket: aws.String("it-bucket"), Key: key, UploadId: create.UploadId,
			})
		})
		if _, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: aws.String("it-bucket"), Key: key, UploadId: create.UploadId,
			PartNumber: aws.Int32(1), Body: strings.NewReader("an uploaded part"),
		}); err != nil {
			t.Fatal(err)
		}
		out, err := client.GetPart(t.Context(), &s3.GetPartInput{
			Bucket: aws.String("it-bucket"), Key: key, UploadId: create.UploadId, PartNumber: aws.Int32(1),
		})
		var apiErr smithy.APIError
		if errors.As(err, &apiErr) && apiErr.ErrorCode() == "NotImplemented" {
			t.Skip("the backend does not implement GetPart")
		}
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		body, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != "an uploaded part" || out.MultipartUploadStatus != types.MultipartUploadStatusInProgress {
			t.Errorf("body %q, status %q", body, out.MultipartUploadStatus)
		}

		// the part is still read by the upload's id once it made the object
		if _, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
			Bucket: aws.String("it-bucket"), Key: key, UploadId: create.UploadId,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{PartNumber: aws.Int32(1), ETag: out.ETag}}},
		}); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			client.DeleteObject(context.WithoutCancel(t.Context()), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: key})
		})
		done, err := client.GetPart(t.Context(), &s3.GetPartInput{
			Bucket: aws.String("it-bucket"), Key: key, UploadId: create.UploadId, PartNumber: aws.Int32(1),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer done.Body.Close()
		if body, err = io.ReadAll(done.Body); err != nil {
			t.Fatal(err)
		}
		if string(body) != "an uploaded part" || done.MultipartUploadStatus != types.MultipartUploadStatusCompleted {
			t.Errorf("completed: body %q, status %q", body, done.MultipartUploadStatus)
		}
	})

	t.Run("MultipartUpload", func(t *testing.T) {
		// non-last parts must be at least 5MiB
		part1 := strings.Repeat("p", 5*1024*1024)
		part2 := "tail part"
		create, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
			Bucket:      aws.String("it-bucket"),
			Key:         aws.String("dir/multipart.bin"),
			ContentType: aws.String("application/octet-stream"),
		})
		if err != nil {
			t.Fatal(err)
		}
		uploadID := create.UploadId
		var completed []types.CompletedPart
		for i, content := range []string{part1, part2} {
			part, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
				Bucket:     aws.String("it-bucket"),
				Key:        aws.String("dir/multipart.bin"),
				UploadId:   uploadID,
				PartNumber: aws.Int32(int32(i + 1)),
				Body:       strings.NewReader(content),
			})
			if err != nil {
				t.Fatal(err)
			}
			completed = append(completed, types.CompletedPart{
				ETag:       part.ETag,
				PartNumber: aws.Int32(int32(i + 1)),
			})
		}
		parts, err := client.ListParts(t.Context(), &s3.ListPartsInput{
			Bucket:   aws.String("it-bucket"),
			Key:      aws.String("dir/multipart.bin"),
			UploadId: uploadID,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(parts.Parts) != 2 {
			t.Errorf("expect 2 parts, got %d", len(parts.Parts))
		}
		if _, err := client.CompleteMultipartUpload(t.Context(), &s3.CompleteMultipartUploadInput{
			Bucket:          aws.String("it-bucket"),
			Key:             aws.String("dir/multipart.bin"),
			UploadId:        uploadID,
			MultipartUpload: &types.CompletedMultipartUpload{Parts: completed},
		}); err != nil {
			t.Fatal(err)
		}
		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/multipart.bin"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		body, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != part1+part2 {
			t.Errorf("content mismatch: got %d bytes, want %d", len(body), len(part1)+len(part2))
		}
		if _, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/multipart.bin"),
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("ListObjectsV1", func(t *testing.T) {
		out, err := client.ListObjects(t.Context(), &s3.ListObjectsInput{
			Bucket: aws.String("it-bucket"),
			Prefix: aws.String("dir/"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToString(out.Name) != "it-bucket" {
			t.Errorf("expect it-bucket, got %s", aws.ToString(out.Name))
		}
		if len(out.Contents) == 0 {
			t.Error("expect some contents")
		}
		// V1 always carries an Owner: the tenant, never the backend account
		if o := out.Contents[0].Owner; o == nil || aws.ToString(o.ID) != "it-tenant" {
			t.Errorf("expect it-tenant owner, got %v", o)
		}
	})
	t.Run("GetBucketLocation", func(t *testing.T) {
		out, err := client.GetBucketLocation(t.Context(), &s3.GetBucketLocationInput{
			Bucket: aws.String("it-bucket"),
		})
		if err != nil {
			t.Fatal(err)
		}
		// the gateway's region: us-east-1 when not pinned, which S3
		// represents as an empty value
		if out.LocationConstraint != "" {
			t.Errorf("unexpected location %v", out.LocationConstraint)
		}
	})
	t.Run("CopyObject", func(t *testing.T) {
		out, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
			Bucket:     aws.String("it-bucket"),
			Key:        aws.String("dir/copied.txt"),
			CopySource: aws.String("it-bucket/dir/test.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToString(out.CopyObjectResult.ETag) == "" {
			t.Error("expect ETag in CopyObjectResult")
		}
		got, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/copied.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		body, _ := io.ReadAll(got.Body)
		if string(body) != content {
			t.Errorf("copied content mismatch: %d bytes", len(body))
		}
	})
	t.Run("CopyObjectPlusInSource", func(t *testing.T) {
		// a raw "+" in the copy source is a space, a plus is "%2B", and
		// the backend must be handed the key that was meant
		const plus, space, dst = "dir/copy a+b.txt", "dir/copy a b.txt", "dir/copy-plus-dst.txt"
		for key, body := range map[string]string{plus: "plus", space: "space"} {
			if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String("it-bucket"), Key: aws.String(key), Body: strings.NewReader(body),
			}); err != nil {
				t.Fatal(err)
			}
			defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(key)})
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(dst)})
		for source, want := range map[string]string{
			"it-bucket/dir/copy%20a%2Bb.txt": "plus",
			"it-bucket/dir/copy+a+b.txt":     "space",
		} {
			if _, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
				Bucket: aws.String("it-bucket"), Key: aws.String(dst), CopySource: aws.String(source),
			}); err != nil {
				t.Fatalf("%s: %v", source, err)
			}
			got, err := client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(dst)})
			if err != nil {
				t.Fatal(err)
			}
			body, _ := io.ReadAll(got.Body)
			got.Body.Close()
			if string(body) != want {
				t.Errorf("copy source %q copied %q, want %q", source, body, want)
			}
		}
	})
	t.Run("DeleteObjects", func(t *testing.T) {
		for _, key := range []string{"del/1.txt", "del/2.txt"} {
			if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String("it-bucket"),
				Key:    aws.String(key),
				Body:   strings.NewReader("to be deleted"),
			}); err != nil {
				t.Fatal(err)
			}
		}
		out, err := client.DeleteObjects(t.Context(), &s3.DeleteObjectsInput{
			Bucket: aws.String("it-bucket"),
			Delete: &types.Delete{
				Objects: []types.ObjectIdentifier{
					{Key: aws.String("del/1.txt")},
					{Key: aws.String("del/2.txt")},
					{Key: aws.String("dir/copied.txt")},
				},
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(out.Deleted) != 3 {
			t.Errorf("expect 3 deleted, got %v", out.Deleted)
		}
		list, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
			Bucket: aws.String("it-bucket"),
			Prefix: aws.String("del/"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(list.Contents) != 0 {
			t.Errorf("expect no del/ objects, got %v", list.Contents)
		}
	})
	t.Run("ObjectTagging", func(t *testing.T) {
		if _, err := client.PutObjectTagging(t.Context(), &s3.PutObjectTaggingInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
			Tagging: &types.Tagging{TagSet: []types.Tag{
				{Key: aws.String("env"), Value: aws.String("integration")},
			}},
		}); err != nil {
			t.Fatal(err)
		}
		got, err := client.GetObjectTagging(t.Context(), &s3.GetObjectTaggingInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.TagSet) != 1 || aws.ToString(got.TagSet[0].Value) != "integration" {
			t.Errorf("unexpected tag set %v", got.TagSet)
		}
		if _, err := client.DeleteObjectTagging(t.Context(), &s3.DeleteObjectTaggingInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		}); err != nil {
			t.Fatal(err)
		}
		got, err = client.GetObjectTagging(t.Context(), &s3.GetObjectTaggingInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(got.TagSet) != 0 {
			t.Errorf("expect empty tag set after delete, got %v", got.TagSet)
		}
	})
	t.Run("Versioning", func(t *testing.T) {
		// requires versitygw started with --versioning-dir
		// bucket configuration is not writable via the gateway, so enable
		// versioning directly on the backend, as a control plane would
		if _, err := backendClient.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
			Bucket: aws.String(backendBucket),
			VersioningConfiguration: &types.VersioningConfiguration{
				Status: types.BucketVersioningStatusEnabled,
			},
		}); err != nil {
			t.Fatal(err)
		}
		ver, err := client.GetBucketVersioning(t.Context(), &s3.GetBucketVersioningInput{
			Bucket: aws.String("it-bucket"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if ver.Status != types.BucketVersioningStatusEnabled {
			t.Fatalf("expect Enabled, got %v", ver.Status)
		}
		for _, content := range []string{"version one", "version two"} {
			if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String("it-bucket"),
				Key:    aws.String("ver/key.txt"),
				Body:   strings.NewReader(content),
			}); err != nil {
				t.Fatal(err)
			}
		}
		versions, err := client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{
			Bucket: aws.String("it-bucket"),
			Prefix: aws.String("ver/"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(versions.Versions) != 2 {
			t.Fatalf("expect 2 versions, got %d", len(versions.Versions))
		}
		var oldVersionID string
		for _, v := range versions.Versions {
			if !aws.ToBool(v.IsLatest) {
				oldVersionID = aws.ToString(v.VersionId)
			}
		}
		if oldVersionID == "" {
			t.Fatal("old version id not found")
		}
		// an escaped "?" in a copy source is part of the key: a backend that
		// read a version id out of it would copy a version the gateway
		// authorized nothing about
		if _, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
			Bucket:     aws.String("it-bucket"),
			Key:        aws.String("ver/escaped-query-dst.txt"),
			CopySource: aws.String("it-bucket/ver/key.txt%3FversionId=" + oldVersionID),
		}); err == nil {
			client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String("ver/escaped-query-dst.txt")})
			t.Error("a copy source with an escaped versionId query copied an object; no object has that key")
		}
		got, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket:    aws.String("it-bucket"),
			Key:       aws.String("ver/key.txt"),
			VersionId: aws.String(oldVersionID),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer got.Body.Close()
		body, _ := io.ReadAll(got.Body)
		if string(body) != "version one" {
			t.Errorf("expect old version content, got %q", body)
		}
		// clean up all versions
		versions, err = client.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{
			Bucket: aws.String("it-bucket"),
			Prefix: aws.String("ver/"),
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range versions.Versions {
			if _, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
				Bucket:    aws.String("it-bucket"),
				Key:       v.Key,
				VersionId: v.VersionId,
			}); err != nil {
				t.Fatal(err)
			}
		}
		// suspend versioning to avoid affecting other subtests
		if _, err := backendClient.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
			Bucket: aws.String(backendBucket),
			VersioningConfiguration: &types.VersioningConfiguration{
				Status: types.BucketVersioningStatusSuspended,
			},
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("Checksum", func(t *testing.T) {
		// the client sends a trailer checksum by default; the proxy
		// verifies it and forwards the algorithm so the backend stores it
		content := "checksum end-to-end content"
		put, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/checksummed.txt"),
			Body:   strings.NewReader(content),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/checksummed.txt"),
		})
		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/checksummed.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		// reading triggers the client SDK's response checksum validation
		body, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatalf("client-side checksum validation failed: %v", err)
		}
		if string(body) != content {
			t.Errorf("content mismatch: %q", body)
		}
		checksumOf := func(cs ...*string) string {
			var s strings.Builder
			for _, c := range cs {
				s.WriteString(aws.ToString(c))
			}
			return s.String()
		}
		if checksumOf(put.ChecksumCRC32, put.ChecksumCRC32C, put.ChecksumCRC64NVME, put.ChecksumSHA1, put.ChecksumSHA256) == "" {
			// e.g. Ceph RGW before tentacle does not store checksums
			t.Skip("backend does not support checksums")
		}
		if checksumOf(out.ChecksumCRC32, out.ChecksumCRC32C, out.ChecksumCRC64NVME, out.ChecksumSHA1, out.ChecksumSHA256) == "" {
			t.Error("expect a checksum on the GetObject response")
		}
	})
	t.Run("CopyChecksumAlgorithm", func(t *testing.T) {
		// the copy's checksum algorithm is recomputed over the destination
		const src, dst = "dir/copy-cksum-src.txt", "dir/copy-cksum-dst.txt"
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String(src),
			Body:   strings.NewReader("copy checksum content"),
		}); err != nil {
			t.Fatal(err)
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(src)})
		cp, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
			Bucket:            aws.String("it-bucket"),
			Key:               aws.String(dst),
			CopySource:        aws.String("it-bucket/" + src),
			ChecksumAlgorithm: types.ChecksumAlgorithmSha256,
		})
		if err != nil {
			t.Fatal(err)
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(dst)})
		head, err := client.HeadObject(t.Context(), &s3.HeadObjectInput{
			Bucket:       aws.String("it-bucket"),
			Key:          aws.String(dst),
			ChecksumMode: types.ChecksumModeEnabled,
		})
		if err != nil {
			t.Fatal(err)
		}
		cr := cp.CopyObjectResult
		if head.ChecksumSHA256 == nil {
			// e.g. Ceph RGW tentacle ignores the algorithm and keeps the
			// source's checksum; the stub test covers that it is sent
			t.Skipf("backend did not recompute the checksum on copy (stored crc32=%q crc32c=%q crc64nvme=%q sha1=%q; copy result crc32=%q crc32c=%q crc64nvme=%q sha1=%q sha256=%q)",
				aws.ToString(head.ChecksumCRC32), aws.ToString(head.ChecksumCRC32C),
				aws.ToString(head.ChecksumCRC64NVME), aws.ToString(head.ChecksumSHA1),
				aws.ToString(cr.ChecksumCRC32), aws.ToString(cr.ChecksumCRC32C),
				aws.ToString(cr.ChecksumCRC64NVME), aws.ToString(cr.ChecksumSHA1), aws.ToString(cr.ChecksumSHA256))
		}
		// the copy result tells the client the algorithm was applied
		if got, want := aws.ToString(cr.ChecksumSHA256), aws.ToString(head.ChecksumSHA256); got != want {
			t.Errorf("copy result SHA256 %q, stored %q", got, want)
		}
	})
	t.Run("ListingChecksums", func(t *testing.T) {
		const key = "dir/list-cksum.txt"
		if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket:            aws.String("it-bucket"),
			Key:               aws.String(key),
			Body:              strings.NewReader("listing checksum content"),
			ChecksumAlgorithm: types.ChecksumAlgorithmCrc32c,
		}); err != nil {
			t.Fatal(err)
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{Bucket: aws.String("it-bucket"), Key: aws.String(key)})
		t.Run("Objects", func(t *testing.T) {
			out, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{
				Bucket: aws.String("it-bucket"),
				Prefix: aws.String(key),
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(out.Contents) != 1 {
				t.Fatalf("expect one entry, got %d", len(out.Contents))
			}
			o := out.Contents[0]
			if len(o.ChecksumAlgorithm) == 0 {
				t.Skip("backend does not report checksum algorithms in listings")
			}
			if !slices.Contains(o.ChecksumAlgorithm, types.ChecksumAlgorithmCrc32c) {
				t.Errorf("expect CRC32C in %v", o.ChecksumAlgorithm)
			}
		})
		t.Run("Parts", func(t *testing.T) {
			const mpuKey = "dir/list-cksum-mpu.bin"
			mpu, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
				Bucket:            aws.String("it-bucket"),
				Key:               aws.String(mpuKey),
				ChecksumAlgorithm: types.ChecksumAlgorithmCrc32c,
			})
			if err != nil {
				t.Fatal(err)
			}
			defer client.AbortMultipartUpload(t.Context(), &s3.AbortMultipartUploadInput{
				Bucket: aws.String("it-bucket"), Key: aws.String(mpuKey), UploadId: mpu.UploadId,
			})
			if _, err := client.UploadPart(t.Context(), &s3.UploadPartInput{
				Bucket:            aws.String("it-bucket"),
				Key:               aws.String(mpuKey),
				UploadId:          mpu.UploadId,
				PartNumber:        aws.Int32(1),
				Body:              strings.NewReader("part one"),
				ChecksumAlgorithm: types.ChecksumAlgorithmCrc32c,
			}); err != nil {
				t.Fatal(err)
			}
			uploads, err := client.ListMultipartUploads(t.Context(), &s3.ListMultipartUploadsInput{
				Bucket: aws.String("it-bucket"),
				Prefix: aws.String(mpuKey),
			})
			if err != nil {
				t.Fatal(err)
			}
			parts, err := client.ListParts(t.Context(), &s3.ListPartsInput{
				Bucket: aws.String("it-bucket"), Key: aws.String(mpuKey), UploadId: mpu.UploadId,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(uploads.Uploads) != 1 || len(parts.Parts) != 1 {
				t.Fatalf("expect one upload and one part, got %d and %d", len(uploads.Uploads), len(parts.Parts))
			}
			if parts.Parts[0].ChecksumCRC32C == nil {
				t.Skipf("backend does not report part checksums (upload algorithm %q, parts algorithm %q)",
					uploads.Uploads[0].ChecksumAlgorithm, parts.ChecksumAlgorithm)
			}
			// Ceph RGW reports part checksums but not the upload's algorithm
			for op, alg := range map[string]types.ChecksumAlgorithm{
				"ListParts":            parts.ChecksumAlgorithm,
				"ListMultipartUploads": uploads.Uploads[0].ChecksumAlgorithm,
			} {
				switch alg {
				case types.ChecksumAlgorithmCrc32c:
				case "":
					t.Logf("backend does not report the algorithm in %s", op)
				default:
					t.Errorf("%s algorithm %q", op, alg)
				}
			}
		})
	})
	t.Run("SSEKMS", func(t *testing.T) {
		// requires a backend with a KMS: the compose ceph and rustfs
		// services configure one with testkey-1
		keyID := envOr("S3RP_TEST_SSE_KMS_KEY_ID", "testkey-1")
		content := "sse-kms end-to-end content"
		put, err := client.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket:               aws.String("it-bucket"),
			Key:                  aws.String("dir/encrypted.txt"),
			Body:                 strings.NewReader(content),
			ServerSideEncryption: types.ServerSideEncryptionAwsKms,
			SSEKMSKeyId:          aws.String(keyID),
		})
		if err != nil {
			t.Skipf("backend does not support SSE-KMS: %v", err)
		}
		defer client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/encrypted.txt"),
		})
		if put.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
			// e.g. a backend that silently ignores the request
			t.Skipf("backend did not encrypt (got %q)", put.ServerSideEncryption)
		}
		out, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/encrypted.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		defer out.Body.Close()
		body, err := io.ReadAll(out.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != content {
			t.Errorf("content mismatch after decryption: %q", body)
		}
		if out.ServerSideEncryption != types.ServerSideEncryptionAwsKms {
			t.Errorf("expect aws:kms on the download, got %q", out.ServerSideEncryption)
		}
		if aws.ToString(out.SSEKMSKeyId) != keyID {
			t.Errorf("expect key id %q on the download, got %v", keyID, out.SSEKMSKeyId)
		}
	})

	t.Run("ObjectLock", func(t *testing.T) {
		// Object Lock requires a bucket created with it enabled on the
		// backend; s3rp does not proxy CreateBucket, so make one directly.
		const lockBackendBucket = "s3rp-it-lock-backend"
		if _, err := backendClient.CreateBucket(t.Context(), &s3.CreateBucketInput{
			Bucket:                     aws.String(lockBackendBucket),
			ObjectLockEnabledForBucket: aws.Bool(true),
		}); err != nil {
			if _, ok := errors.AsType[*types.BucketAlreadyOwnedByYou](err); !ok {
				t.Skipf("backend does not support Object Lock buckets: %v", err)
			}
		}
		lockCfg := &s3rp.Config{
			Tenants: []*s3rp.TenantConfig{{
				Name:  "lock-tenant",
				Users: []*s3rp.UserConfig{{Name: "lockuser", Keys: []*s3rp.KeyConfig{{AccessKeyID: testAccessKeyID, SecretAccessKey: testSecretAccessKey}}}},
				Buckets: []*s3rp.BucketConfig{{
					Name: "lock-bucket",
					Backend: &s3rp.BackendConfig{
						Endpoint: endpoint, Bucket: lockBackendBucket,
						AccessKeyID: backendKey, SecretAccessKey: s3rp.Password(backendSecret),
					},
				}},
			}},
		}
		lockApp := backend.newApp(t, lockCfg)
		lockTS := httptest.NewServer(lockApp.Handler())
		t.Cleanup(lockTS.Close)
		lc := newS3Client(t, lockTS.URL, testAccessKeyID, testSecretAccessKey)

		until := time.Now().Add(24 * time.Hour).UTC().Truncate(time.Second)
		if _, err := lc.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket:                    aws.String("lock-bucket"),
			Key:                       aws.String("locked.txt"),
			Body:                      strings.NewReader("worm"),
			ObjectLockMode:            types.ObjectLockModeGovernance,
			ObjectLockRetainUntilDate: aws.Time(until),
		}); err != nil {
			t.Fatal(err)
		}
		head, err := lc.HeadObject(t.Context(), &s3.HeadObjectInput{
			Bucket: aws.String("lock-bucket"), Key: aws.String("locked.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if head.ObjectLockMode != types.ObjectLockModeGovernance {
			t.Errorf("expect GOVERNANCE, got %v", head.ObjectLockMode)
		}
		// the object version is protected: delete without bypass fails
		vers, err := lc.ListObjectVersions(t.Context(), &s3.ListObjectVersionsInput{
			Bucket: aws.String("lock-bucket"), Prefix: aws.String("locked.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		vid := vers.Versions[0].VersionId
		if _, err := lc.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("lock-bucket"), Key: aws.String("locked.txt"), VersionId: vid,
		}); err == nil {
			t.Error("expect delete of a locked version to be denied")
		}
		// s3rp forwards x-amz-bypass-governance-retention; whether the
		// backend honors it for GOVERNANCE mode is backend-dependent
		// (Ceph RGW does, versitygw does not), so this is best-effort.
		_, _ = lc.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("lock-bucket"), Key: aws.String("locked.txt"),
			VersionId: vid, BypassGovernanceRetention: aws.Bool(true),
		})
	})
	t.Run("CrossTenant", func(t *testing.T) {
		// a bucket policy granting another tenant's user by its qualified
		// principal ("tenant/user"): reads work, ungranted actions and
		// unnamed users get the same AccessDenied a nonexistent bucket does
		const ctBackendBucket = "s3rp-it-ct-backend"
		if _, err := backendClient.CreateBucket(t.Context(), &s3.CreateBucketInput{
			Bucket: aws.String(ctBackendBucket),
		}); err != nil {
			if _, ok := errors.AsType[*types.BucketAlreadyOwnedByYou](err); !ok {
				t.Fatalf("failed to create backend bucket: %v", err)
			}
		}
		const (
			guestKeyID     = "S3RPTESTKEY002"
			guestSecret    = "testsecret002"
			strangerKeyID  = "S3RPTESTKEY003"
			strangerSecret = "testsecret003"
			ctSharedPolicy = `{
  "Statement": [
    {
      "Effect": "Allow",
      "Principal": {"S3RP": ["ct-other/guest"]},
      "Action": ["s3:GetObject", "s3:ListBucket"],
      "Resource": ["ct-shared", "ct-shared/*"]
    }
  ]
}`
		)
		ctCfg := &s3rp.Config{
			Tenants: []*s3rp.TenantConfig{
				{
					Name:  "ct-owner",
					Users: []*s3rp.UserConfig{{Name: "owner", Keys: []*s3rp.KeyConfig{{AccessKeyID: testAccessKeyID, SecretAccessKey: testSecretAccessKey}}}},
					Buckets: []*s3rp.BucketConfig{{
						Name:   "ct-shared",
						Policy: ctSharedPolicy,
						Backend: &s3rp.BackendConfig{
							Endpoint: endpoint, Bucket: ctBackendBucket,
							AccessKeyID: backendKey, SecretAccessKey: s3rp.Password(backendSecret),
						},
					}},
				},
				{
					Name: "ct-other",
					Users: []*s3rp.UserConfig{
						{Name: "guest", Keys: []*s3rp.KeyConfig{{AccessKeyID: guestKeyID, SecretAccessKey: guestSecret}}},
						{Name: "stranger", Keys: []*s3rp.KeyConfig{{AccessKeyID: strangerKeyID, SecretAccessKey: strangerSecret}}},
					},
					// a tenant needs at least one bucket; this one is never
					// touched, so its backend bucket does not have to exist
					Buckets: []*s3rp.BucketConfig{{
						Name: "ct-other-bucket",
						Backend: &s3rp.BackendConfig{
							Endpoint: endpoint, Bucket: "s3rp-it-ct-unused",
							AccessKeyID: backendKey, SecretAccessKey: s3rp.Password(backendSecret),
						},
					}},
				},
			},
		}
		ctApp := backend.newApp(t, ctCfg)
		ctTS := httptest.NewServer(ctApp.Handler())
		t.Cleanup(ctTS.Close)
		owner := newS3Client(t, ctTS.URL, testAccessKeyID, testSecretAccessKey)
		guest := newS3Client(t, ctTS.URL, guestKeyID, guestSecret)
		stranger := newS3Client(t, ctTS.URL, strangerKeyID, strangerSecret)

		content := "cross-tenant shared content"
		if _, err := owner.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("ct-shared"),
			Key:    aws.String("shared.txt"),
			Body:   strings.NewReader(content),
		}); err != nil {
			t.Fatal(err)
		}
		defer owner.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("ct-shared"), Key: aws.String("shared.txt"),
		})

		// the granted foreign user reads through the proxy
		out, err := guest.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("ct-shared"), Key: aws.String("shared.txt"),
		})
		if err != nil {
			t.Fatalf("granted cross-tenant read must succeed: %v", err)
		}
		body, err := io.ReadAll(out.Body)
		out.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if string(body) != content {
			t.Errorf("content mismatch: %q", body)
		}
		// the exposed owner is the bucket's tenant, not the requester's
		list, err := guest.ListObjects(t.Context(), &s3.ListObjectsInput{
			Bucket: aws.String("ct-shared"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if aws.ToString(list.Name) != "ct-shared" || len(list.Contents) == 0 {
			t.Fatalf("unexpected listing %v", list.Contents)
		}
		if o := list.Contents[0].Owner; o == nil || aws.ToString(o.ID) != "ct-owner" {
			t.Errorf("expect ct-owner owner, got %v", o)
		}
		// an action the policy does not allow stays denied
		if _, err := guest.PutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("ct-shared"), Key: aws.String("shared.txt"),
			Body: strings.NewReader("overwrite"),
		}); err == nil {
			t.Error("expect AccessDenied for an ungranted action")
		}
		// a user the policy never names cannot even see the bucket
		if _, err := stranger.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("ct-shared"), Key: aws.String("shared.txt"),
		}); err == nil {
			t.Error("expect AccessDenied for an unnamed user")
		}
	})
	t.Run("PresignedURL", func(t *testing.T) {
		presigner := s3.NewPresignClient(client)
		content := "presigned integration content"
		put, err := presigner.PresignPutObject(t.Context(), &s3.PutObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/presigned.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequestWithContext(t.Context(), put.Method, put.URL, strings.NewReader(content))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("presigned PUT: expect 200, got %d", resp.StatusCode)
		}
		get, err := presigner.PresignGetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/presigned.txt"),
		})
		if err != nil {
			t.Fatal(err)
		}
		resp, err = http.Get(get.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("presigned GET: expect 200, got %d: %s", resp.StatusCode, body)
		}
		if string(body) != content {
			t.Errorf("content mismatch: %q", body)
		}
		if _, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/presigned.txt"),
		}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("AbortMultipartUpload", func(t *testing.T) {
		create, err := client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/aborted.bin"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := client.AbortMultipartUpload(t.Context(), &s3.AbortMultipartUploadInput{
			Bucket:   aws.String("it-bucket"),
			Key:      aws.String("dir/aborted.bin"),
			UploadId: create.UploadId,
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := client.ListParts(t.Context(), &s3.ListPartsInput{
			Bucket:   aws.String("it-bucket"),
			Key:      aws.String("dir/aborted.bin"),
			UploadId: create.UploadId,
		}); err == nil {
			t.Error("expect error listing parts of an aborted upload")
		}
	})
	t.Run("TerraformState", func(t *testing.T) {
		// The requests of Terraform's S3 backend with use_lockfile: the lock
		// is an object created with If-None-Match: *, which only one of the
		// writers contending for it may be granted. A state bucket is
		// usually versioned, and a backend may hold the condition in one
		// kind of bucket and not the other.
		buckets := []struct {
			name, front, backend string
			versioned            bool
		}{
			{"Unversioned", "tf-bucket", "s3rp-it-tf-backend", false},
			{"Versioned", "tf-versioned-bucket", "s3rp-it-tf-versioned-backend", true},
		}
		tenant := &s3rp.TenantConfig{
			Name:  "tf-tenant",
			Users: []*s3rp.UserConfig{{Name: "tfuser", Keys: []*s3rp.KeyConfig{{AccessKeyID: testAccessKeyID, SecretAccessKey: testSecretAccessKey}}}},
		}
		for _, b := range buckets {
			if _, err := backendClient.CreateBucket(t.Context(), &s3.CreateBucketInput{
				Bucket: aws.String(b.backend),
			}); err != nil {
				if _, ok := errors.AsType[*types.BucketAlreadyOwnedByYou](err); !ok {
					t.Fatalf("failed to create backend bucket: %v", err)
				}
			}
			tenant.Buckets = append(tenant.Buckets, &s3rp.BucketConfig{
				Name: b.front,
				Backend: &s3rp.BackendConfig{
					Endpoint: endpoint, Bucket: b.backend,
					AccessKeyID: backendKey, SecretAccessKey: s3rp.Password(backendSecret),
				},
			})
		}
		tfApp := backend.newApp(t, &s3rp.Config{Tenants: []*s3rp.TenantConfig{tenant}})
		tfTS := httptest.NewServer(tfApp.Handler())
		t.Cleanup(tfTS.Close)
		tc := newS3Client(t, tfTS.URL, testAccessKeyID, testSecretAccessKey)

		const stateKey, lockKey = "env/terraform.tfstate", "env/terraform.tfstate.tflock"
		code := func(err error) string {
			if ae, ok := errors.AsType[smithy.APIError](err); ok {
				return ae.ErrorCode()
			}
			return ""
		}
		for _, b := range buckets {
			t.Run(b.name, func(t *testing.T) {
				if b.versioned {
					if _, err := backendClient.PutBucketVersioning(t.Context(), &s3.PutBucketVersioningInput{
						Bucket: aws.String(b.backend),
						VersioningConfiguration: &types.VersioningConfiguration{
							Status: types.BucketVersioningStatusEnabled,
						},
					}); err != nil {
						t.Skipf("backend does not support versioning: %v", err)
					}
				}
				lock := func(holder string) error {
					_, err := tc.PutObject(t.Context(), &s3.PutObjectInput{
						Bucket:      aws.String(b.front),
						Key:         aws.String(lockKey),
						Body:        strings.NewReader(holder),
						IfNoneMatch: aws.String("*"),
					})
					return err
				}
				unlock := func(ctx context.Context) error {
					_, err := tc.DeleteObject(ctx, &s3.DeleteObjectInput{
						Bucket: aws.String(b.front),
						Key:    aws.String(lockKey),
					})
					return err
				}
				get := func(key string) (string, error) {
					out, err := tc.GetObject(t.Context(), &s3.GetObjectInput{
						Bucket: aws.String(b.front),
						Key:    aws.String(key),
					})
					if err != nil {
						return "", err
					}
					defer out.Body.Close()
					body, err := io.ReadAll(out.Body)
					return string(body), err
				}
				// a run that failed midway must not leave the next one locked
				t.Cleanup(func() { unlock(context.Background()) })

				if err := lock("first"); err != nil {
					t.Fatal(err)
				}
				err := lock("second")
				if err == nil {
					t.Skip("backend does not enforce If-None-Match on PutObject")
				}
				if got := code(err); got != "PreconditionFailed" {
					t.Fatalf("locking a locked state: got %v, want PreconditionFailed", err)
				}
				// the loser reads the lock to say who holds it
				if holder, err := get(lockKey); err != nil || holder != "first" {
					t.Errorf("lock holder: got %q, %v", holder, err)
				}

				state := `{"version":4,"serial":` + time.Now().Format("20060102150405") + `}`
				if _, err := tc.PutObject(t.Context(), &s3.PutObjectInput{
					Bucket:      aws.String(b.front),
					Key:         aws.String(stateKey),
					Body:        strings.NewReader(state),
					ContentType: aws.String("application/json"),
				}); err != nil {
					t.Fatal(err)
				}
				if got, err := get(stateKey); err != nil || got != state {
					t.Errorf("state: got %q, %v", got, err)
				}

				// unlocked, the state can be locked again: in a versioned
				// bucket what is left of the lock is a delete marker
				if err := unlock(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := lock("third"); err != nil {
					t.Fatalf("locking an unlocked state: %v", err)
				}
				if err := unlock(t.Context()); err != nil {
					t.Fatal(err)
				}

				// writers that ask at once: one is granted, the others are told
				const writers = 8
				errs := make([]error, writers)
				var wg sync.WaitGroup
				for i := range writers {
					wg.Go(func() { errs[i] = lock("writer") })
				}
				wg.Wait()
				granted := 0
				for _, err := range errs {
					switch {
					case err == nil:
						granted++
					// S3 answers a write that lost to one in progress with
					// a conflict, not a failed precondition
					case code(err) != "PreconditionFailed" && code(err) != "ConditionalRequestConflict":
						t.Errorf("contending for the lock: got %v, want PreconditionFailed or ConditionalRequestConflict", err)
					}
				}
				if granted > 1 {
					t.Skipf("backend granted the lock to %d of %d writers contending for it", granted, writers)
				}
				if granted != 1 {
					t.Errorf("none of %d contending writers was granted the lock", writers)
				}
			})
		}
	})
	t.Run("DeleteObject", func(t *testing.T) {
		if _, err := client.DeleteObject(t.Context(), &s3.DeleteObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		}); err != nil {
			t.Fatal(err)
		}
		_, err := client.GetObject(t.Context(), &s3.GetObjectInput{
			Bucket: aws.String("it-bucket"),
			Key:    aws.String("dir/test.txt"),
		})
		if err == nil {
			t.Error("expect NoSuchKey after delete")
		}
	})
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func newS3Client(t *testing.T, endpoint, key, secret string) *s3.Client {
	t.Helper()
	cfg, err := awsconfig.LoadDefaultConfig(t.Context(),
		awsconfig.WithRegion("us-east-1"),
		awsconfig.WithCredentialsProvider(
			credentials.NewStaticCredentialsProvider(key, secret, ""),
		),
	)
	if err != nil {
		t.Fatal(err)
	}
	return s3.NewFromConfig(cfg, func(o *s3.Options) {
		o.BaseEndpoint = aws.String(endpoint)
		o.UsePathStyle = true
	})
}
