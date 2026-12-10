package s3gw_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Keys are opaque: an empty or dot segment is part of the key, not something
// to clean. A ServeMux in front of the handler answered these with a
// redirect to another key.
func TestKeyPathServedAsSent(t *testing.T) {
	for _, key := range []string{"a//b", "a/./b", "a/../b", "a/", "//a"} {
		t.Run(key, func(t *testing.T) {
			stub := &stubBackend{putOut: &s3.PutObjectOutput{ETag: aws.String(`"etag"`)}}
			client, _ := newTestProxy(t, stub)
			_, err := client.PutObject(t.Context(), &s3.PutObjectInput{
				Bucket: aws.String("testbucket"),
				Key:    aws.String(key),
				Body:   strings.NewReader("x"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := aws.ToString(stub.putIn.Key); got != key {
				t.Errorf("backend key %q, want %q", got, key)
			}
		})
	}
}

// A raw "+" in the path is a space, to S3 and so to the signature; a plus
// in a key is sent as "%2B", which is what every SDK does.
func TestPlusInPathIsSpace(t *testing.T) {
	for _, tt := range []struct{ wire, key string }{
		{"/testbucket/a+b/c+d", "a b/c d"},
		{"/testbucket/a%2Bb", "a+b"},
		{"/testbucket/a%20b", "a b"},
	} {
		t.Run(tt.wire, func(t *testing.T) {
			gw := newTestGateway(t)
			stub := &stubBackend{putOut: &s3.PutObjectOutput{ETag: aws.String(`"etag"`)}}
			if err := gw.SetBackend("testbucket", stub); err != nil {
				t.Fatal(err)
			}
			// signed over the canonical path, sent in the wire form
			canonical := strings.ReplaceAll(tt.wire, "+", "%20")
			req := signedRequest(t, "PUT", "http://s3.example.com"+canonical, []byte("x"),
				"UNSIGNED-PAYLOAD", time.Now(), testCreds(), nil)
			wire := httptest.NewRequest("PUT", "http://s3.example.com"+tt.wire, strings.NewReader("x"))
			wire.Header, wire.Host = req.Header, req.Host
			w := httptest.NewRecorder()
			gw.Handler().ServeHTTP(w, wire)
			if w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body.String())
			}
			if got := aws.ToString(stub.putIn.Key); got != tt.key {
				t.Errorf("backend key %q, want %q", got, tt.key)
			}
		})
	}
}

// The same holds for the copy source, and the source handed to the backend
// escapes a plus, so that a backend reading it as S3 does finds that key.
func TestPlusInCopySource(t *testing.T) {
	for _, tt := range []struct{ source, key, backend string }{
		{"srcbucket/a+b", "a b", "backend-srcbucket/a%20b"},
		{"srcbucket/a%2Bb", "a+b", "backend-srcbucket/a%2Bb"},
	} {
		t.Run(tt.source, func(t *testing.T) {
			client, stub := newCopyTestProxy(t)
			_, err := client.CopyObject(t.Context(), &s3.CopyObjectInput{
				Bucket:     aws.String("dstbucket"),
				Key:        aws.String("dst"),
				CopySource: aws.String(tt.source),
			})
			if err != nil {
				t.Fatal(err)
			}
			if got := aws.ToString(stub.copyIn.CopySource); got != tt.backend {
				t.Errorf("backend copy source %q, want %q (key %q)", got, tt.backend, tt.key)
			}
		})
	}
}
