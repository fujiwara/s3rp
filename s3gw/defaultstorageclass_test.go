package s3gw_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
	"github.com/fujiwara/s3rp/s3gw"
	"github.com/fujiwara/s3rp/s3op"
)

func TestGetBucketDefaultStorageClass(t *testing.T) {
	clients, _ := newBucketConfigProxy(t)
	for bucket, want := range map[string]string{
		"ruled": "COLD",
		// S3 answers a bucket without one with STANDARD
		"plain": "STANDARD",
	} {
		out, err := clients["alice"].GetBucketDefaultStorageClass(t.Context(), &s3.GetBucketDefaultStorageClassInput{Bucket: aws.String(bucket)})
		if err != nil {
			t.Fatalf("%s: %v", bucket, err)
		}
		if c := out.DefaultStorageClassConfiguration; c == nil || string(c.DefaultStorageClass) != want {
			t.Errorf("%s: got %+v, want %s", bucket, c, want)
		}
	}
}

func TestGetBucketDefaultStorageClassAuthorized(t *testing.T) {
	clients, _ := newBucketConfigProxy(t)
	get := func(user, bucket string) error {
		_, err := clients[user].GetBucketDefaultStorageClass(t.Context(), &s3.GetBucketDefaultStorageClassInput{Bucket: aws.String(bucket)})
		return err
	}
	// the user policy allows s3:PutObject only
	expectAccessDenied(t, get("writer", "ruled"))
	if err := get("bob", "shared"); err != nil {
		t.Errorf("bob has a grant: %v", err)
	}
	expectAccessDenied(t, get("carol", "shared"))
	expectAccessDenied(t, get("bob", "ruled"))
	expectAccessDenied(t, get("bob", "plain"))
}

func TestBucketDefaultStorageClassWriteRefused(t *testing.T) {
	clients, gw := newBucketConfigProxy(t)
	observed := make(chan *s3gw.RequestInfo, 1)
	gw.SetObserver(func(_ context.Context, info *s3gw.RequestInfo) { observed <- info })
	_, err := clients["alice"].PutBucketDefaultStorageClass(t.Context(), &s3.PutBucketDefaultStorageClassInput{
		Bucket: aws.String("ruled"),
		DefaultStorageClassConfiguration: &types.DefaultStorageClassConfiguration{
			DefaultStorageClass: types.BucketDefaultStorageClassIntelligentTiering,
		},
	})
	var apiErr smithy.APIError
	if !errors.As(err, &apiErr) || apiErr.ErrorCode() != "NotImplemented" {
		t.Fatalf("expect NotImplemented, got %v", err)
	}
	if info := <-observed; info.Route != s3op.OpPutBucketDefaultStorageClass {
		t.Errorf("the attempt is recorded as route %q, want %s", info.Route, s3op.OpPutBucketDefaultStorageClass)
	}
}

// A write that names no class is sent with the bucket's default; one that
// names a class keeps it.
func TestDefaultStorageClassOnWrites(t *testing.T) {
	users := []userSpec{{name: "alice", keyID: "ALICEKEY", secret: "alicesecret"}}
	m := buildStore(t, "tenant-a", users, []bucketSpec{{name: "cold", defaultClass: "COLD"}, {name: "plain"}})
	stub := &stubBackend{
		putOut:       &s3.PutObjectOutput{ETag: aws.String(`"e"`)},
		createMPUOut: &s3.CreateMultipartUploadOutput{UploadId: aws.String("u1")},
		copyOut:      &s3.CopyObjectOutput{CopyObjectResult: &types.CopyObjectResult{ETag: aws.String(`"c"`)}},
	}
	gw := gatewayFor(t, m, stub)
	rec := &opRecorder{}
	gw.SetAuthorizer(rec)
	client := clientsFor(t, gw, users)["alice"]
	ctx := t.Context()

	put := func(bucket string, class types.StorageClass) types.StorageClass {
		t.Helper()
		if _, err := client.PutObject(ctx, &s3.PutObjectInput{
			Bucket: aws.String(bucket), Key: aws.String("a.txt"), Body: strings.NewReader("hello"), StorageClass: class,
		}); err != nil {
			t.Fatal(err)
		}
		return stub.putIn.StorageClass
	}
	if got := put("cold", ""); got != "COLD" {
		t.Errorf("PutObject without a class sent %q, want the bucket's default", got)
	}
	// the default is not something the client asked for
	if op := rec.ops[len(rec.ops)-1]; op.Request != nil {
		t.Errorf("expect no request attributes on the op, got %+v", op.Request)
	}
	if got := put("cold", "STANDARD"); got != "STANDARD" {
		t.Errorf("PutObject naming a class sent %q, want the client's", got)
	}
	if got := put("plain", ""); got != "" {
		t.Errorf("PutObject to a bucket without a default sent %q, want none", got)
	}

	if _, err := client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{
		Bucket: aws.String("cold"), Key: aws.String("big.bin"),
	}); err != nil {
		t.Fatal(err)
	}
	if got := stub.createMPUIn.StorageClass; got != "COLD" {
		t.Errorf("CreateMultipartUpload sent %q, want the bucket's default", got)
	}
	if _, err := client.CopyObject(ctx, &s3.CopyObjectInput{
		Bucket: aws.String("cold"), Key: aws.String("copy.bin"), CopySource: aws.String("plain/a.txt"),
	}); err != nil {
		t.Fatal(err)
	}
	if got := stub.copyIn.StorageClass; got != "COLD" {
		t.Errorf("CopyObject sent %q, want the destination bucket's default", got)
	}
}

// With a mapper the class of every write is the mapper's answer, the
// bucket's default included.
func TestDefaultStorageClassLeftToMapper(t *testing.T) {
	users := []userSpec{{name: "alice", keyID: "ALICEKEY", secret: "alicesecret"}}
	m := buildStore(t, "tenant-a", users, []bucketSpec{{name: "cold", defaultClass: "COLD"}})
	stub := &stubBackend{putOut: &s3.PutObjectOutput{ETag: aws.String(`"e"`)}}
	gw := gatewayFor(t, m, stub)
	gw.SetStorageClassMapper(&classMapper{})
	client := clientsFor(t, gw, users)["alice"]
	if _, err := client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String("cold"), Key: aws.String("a.txt"), Body: strings.NewReader("hello"),
	}); err != nil {
		t.Fatal(err)
	}
	if got := stub.putIn.StorageClass; got != "" {
		t.Errorf("backend got class %q, want the mapper's answer (none)", got)
	}
}
