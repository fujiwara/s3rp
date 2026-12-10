package s3gw_test

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go/middleware"
	smithyhttp "github.com/aws/smithy-go/transport/http"
	"github.com/fujiwara/s3rp/policy"
	"github.com/fujiwara/s3rp/s3op"
	"github.com/google/go-cmp/cmp"
)

func partOutput(body string) *s3.GetPartOutput {
	return &s3.GetPartOutput{
		Body:                  io.NopCloser(strings.NewReader(body)),
		ContentLength:         aws.Int64(int64(len(body))),
		AcceptRanges:          aws.String("bytes"),
		ETag:                  aws.String(`"p1"`),
		ChecksumCRC32:         aws.String("2J6rOQ=="),
		MultipartUploadStatus: types.MultipartUploadStatusInProgress,
		StorageClass:          types.StorageClassStandardIa,
		ServerSideEncryption:  types.ServerSideEncryptionAes256,
	}
}

func TestGetPart(t *testing.T) {
	stub := &stubBackend{getPartOut: partOutput("part bytes")}
	client, _, gw := newTestProxyWithGateway(t, stub)
	rec := &opRecorder{}
	gw.SetAuthorizer(rec)

	out, err := client.GetPart(t.Context(), &s3.GetPartInput{
		Bucket: aws.String("testbucket"), Key: aws.String("dir/big.bin"),
		UploadId: aws.String("u1"), PartNumber: aws.Int32(3), Range: aws.String("bytes=0-99"),
	})
	if err != nil {
		t.Fatal(err)
	}
	defer out.Body.Close()
	body, err := io.ReadAll(out.Body)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "part bytes" {
		t.Errorf("body %q", body)
	}
	if out.MultipartUploadStatus != types.MultipartUploadStatusInProgress || aws.ToString(out.ETag) != `"p1"` ||
		aws.ToString(out.ChecksumCRC32) != "2J6rOQ==" || out.StorageClass != types.StorageClassStandardIa ||
		out.ServerSideEncryption != types.ServerSideEncryptionAes256 {
		t.Errorf("the backend's answer did not come back: %+v", out)
	}
	in := stub.getPartIn
	if aws.ToString(in.Key) != "dir/big.bin" || aws.ToString(in.UploadId) != "u1" || aws.ToInt32(in.PartNumber) != 3 || aws.ToString(in.Range) != "bytes=0-99" {
		t.Errorf("the backend was asked for %+v", in)
	}
	op := rec.ops[0]
	if op.Operation != s3op.OpGetPart {
		t.Errorf("operation %q", op.Operation)
	}
	if diff := cmp.Diff([]string{s3op.ActionGetObject, s3op.ActionGetObjectVersion, s3op.ActionGetIncompleteUpload}, op.Actions); diff != "" {
		t.Errorf("authorized actions (-want +got):\n%s", diff)
	}
	if op.Response == nil || op.Response.ETag != `"p1"` || op.Response.StorageClass != "STANDARD_IA" {
		t.Errorf("response on the op: %+v", op.Response)
	}
}

// A backend that does not know the part subresource answers ListParts,
// which the SDK hands over as the part's bytes.
func TestGetPartBackendWithoutIt(t *testing.T) {
	out := partOutput(`<ListPartsResult></ListPartsResult>`)
	out.MultipartUploadStatus = ""
	stub := &stubBackend{getPartOut: out}
	client, _, _ := newTestProxyWithGateway(t, stub)
	_, err := client.GetPart(t.Context(), &s3.GetPartInput{
		Bucket: aws.String("testbucket"), Key: aws.String("big.bin"), UploadId: aws.String("u1"), PartNumber: aws.Int32(1),
	})
	expectCode(t, err, "NotImplemented")
}

// editQuery rewrites the query of a request before it is signed, for the
// requests the SDK's own validation would not send.
func editQuery(f func(q map[string][]string)) func(*s3.Options) {
	return func(o *s3.Options) {
		o.APIOptions = append(o.APIOptions, func(s *middleware.Stack) error {
			return s.Finalize.Add(middleware.FinalizeMiddlewareFunc("editQuery", func(ctx context.Context, in middleware.FinalizeInput, next middleware.FinalizeHandler) (middleware.FinalizeOutput, middleware.Metadata, error) {
				req := in.Request.(*smithyhttp.Request)
				q := req.URL.Query()
				f(q)
				req.URL.RawQuery = q.Encode()
				return next.HandleFinalize(ctx, in)
			}), middleware.Before)
		})
	}
}

func TestGetPartRefusedRequests(t *testing.T) {
	stub := &stubBackend{}
	client, _, _ := newTestProxyWithGateway(t, stub)
	get := func(n int32, opts ...func(*s3.Options)) error {
		_, err := client.GetPart(t.Context(), &s3.GetPartInput{
			Bucket: aws.String("testbucket"), Key: aws.String("big.bin"), UploadId: aws.String("u1"), PartNumber: aws.Int32(n),
		}, opts...)
		return err
	}
	without := func(name string) func(*s3.Options) {
		return editQuery(func(q map[string][]string) { delete(q, name) })
	}
	for _, c := range []struct {
		name string
		err  error
		code string
	}{
		{"part number 0", get(0), "InvalidArgument"},
		{"part number 10001", get(10001), "InvalidArgument"},
		{"no partNumber", get(1, without("partNumber")), "InvalidRequest"},
		{"no uploadId", get(1, without("uploadId")), "InvalidRequest"},
		{"a version", get(1, editQuery(func(q map[string][]string) { q["versionId"] = []string{"v1"} })), "NotImplemented"},
		{"a condition", get(1, func(o *s3.Options) {
			o.APIOptions = append(o.APIOptions, smithyhttp.AddHeaderValue("If-None-Match", `"p1"`))
		}), "InvalidArgument"},
	} {
		t.Run(c.name, func(t *testing.T) { expectCode(t, c.err, c.code) })
	}
	if stub.getPartIn != nil {
		t.Errorf("the backend was asked: %+v", stub.getPartIn)
	}
}

// Reading a part takes every action S3 may require for it: a reader of the
// bucket's objects is not thereby a reader of its unfinished uploads, and a
// Deny of version reads, which is what S3 checks in a versioned bucket,
// holds.
func TestGetPartAuthorized(t *testing.T) {
	users := []userSpec{
		{name: "alice", keyID: "ALICEKEY", secret: "alicesecret"},
		{name: "reader", keyID: "READERKEY", secret: "readersecret", policy: []policy.ActionStatement{
			{Effect: "Allow", Action: []string{"s3:GetObject", "s3:GetObjectVersion"}},
		}},
		{name: "current", keyID: "CURRENTKEY", secret: "currentsecret", policy: []policy.ActionStatement{
			{Effect: "Allow", Action: []string{"s3:*"}},
			{Effect: "Deny", Action: []string{"s3:GetObjectVersion"}},
		}},
		{name: "uploader", keyID: "UPLOADERKEY", secret: "uploadersecret", policy: []policy.ActionStatement{
			{Effect: "Allow", Action: []string{"s3:GetIncompleteUpload"}},
		}},
	}
	m := buildStore(t, "tenant-a", users, []bucketSpec{{name: "docs"}})
	stub := &stubBackend{}
	clients := clientsFor(t, gatewayFor(t, m, stub), users)
	get := func(user string) error {
		stub.getPartOut = partOutput("part bytes")
		out, err := clients[user].GetPart(t.Context(), &s3.GetPartInput{
			Bucket: aws.String("docs"), Key: aws.String("big.bin"), UploadId: aws.String("u1"), PartNumber: aws.Int32(1),
		})
		if err == nil {
			out.Body.Close()
		}
		return err
	}
	if err := get("alice"); err != nil {
		t.Errorf("alice: %v", err)
	}
	expectAccessDenied(t, get("reader"))
	expectAccessDenied(t, get("current"))
	expectAccessDenied(t, get("uploader"))
}
