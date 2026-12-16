package s3gw_test

import (
	"errors"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// The copy source the backend is sent is built from what the gateway read
// and authorized, so a backend cannot read another object or version out of
// it than the one the policies were asked about.
func TestCopySourceQuery(t *testing.T) {
	for _, tt := range []struct {
		source  string
		backend string // what the backend is sent; empty when refused
		code    string
	}{
		{source: "srcbucket/k?versionId=v1", backend: "backend-srcbucket/k?versionId=v1"},
		{source: "srcbucket/k?versionId=a%2Fb", backend: "backend-srcbucket/k?versionId=a%2Fb"},
		// an escaped "?" is part of the key, and is sent escaped: a backend
		// that unescaped before splitting would read a version of "k"
		{source: "srcbucket/k%3FversionId=v1", backend: "backend-srcbucket/k%3FversionId=v1"},
		// whatever follows "versionId=" is the version id
		{source: "srcbucket/k?versionId=v1&x=1", backend: "backend-srcbucket/k?versionId=v1%26x%3D1"},
		// a query that is not a version id is not passed on for the backend
		// to ignore or to read in its own way
		{source: "srcbucket/k?", code: "InvalidArgument"},
		{source: "srcbucket/k?versionId=", code: "InvalidArgument"},
		{source: "srcbucket/k?versionId", code: "InvalidArgument"},
		{source: "srcbucket/k?versionid=v1", code: "InvalidArgument"},
		{source: "srcbucket/k?VersionId=v1", code: "InvalidArgument"},
		{source: "srcbucket/k?x=1", code: "InvalidArgument"},
		{source: "srcbucket/k?x=1&versionId=v1", code: "InvalidArgument"},
		{source: "srcbucket/k?versionId=%zz", code: "InvalidArgument"},
		// a source without a bucket names no bucket of the tenant
		{source: "//k", code: "AccessDenied"},
		{source: "%2F/k", code: "AccessDenied"},
		{source: "/k", code: "InvalidArgument"},
	} {
		t.Run(tt.source, func(t *testing.T) {
			client, stub := newCopyTestProxy(t)
			_, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
				Bucket:     aws.String("dstbucket"),
				Key:        aws.String("dst"),
				CopySource: aws.String(tt.source),
			})
			if tt.code == "" {
				if err != nil {
					t.Fatal(err)
				}
				if got := aws.ToString(stub.copyIn.CopySource); got != tt.backend {
					t.Errorf("backend copy source %q, want %q", got, tt.backend)
				}
				return
			}
			var apiErr smithy.APIError
			if !errors.As(err, &apiErr) || apiErr.ErrorCode() != tt.code {
				t.Errorf("expect %s, got %v", tt.code, err)
			}
			if stub.copyIn != nil {
				t.Error("the backend must not be asked for a refused copy source")
			}
		})
	}
}
