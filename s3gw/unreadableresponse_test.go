package s3gw_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/fujiwara/s3rp/s3gw"
)

// A backend whose 200 breaks off before its body is complete has not
// answered: the client must not be sent the failure under that 200.
func TestUnreadableBackendResponseIsBadGateway(t *testing.T) {
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		w.Header().Set("Content-Length", "1000")
		io.WriteString(w, `<?xml version="1.0" encoding="UTF-8"?><ListBucketResult><Name>b</Name>`)
	}))
	t.Cleanup(backend.Close)
	m := buildStore(t, "urtenant",
		[]userSpec{{name: "u", keyID: testAccessKeyID, secret: testSecretAccessKey}},
		[]bucketSpec{{name: "urbucket", endpoint: backend.URL}})
	gw := s3gw.New(m)
	var got *s3gw.RequestInfo
	gw.SetObserver(func(_ context.Context, info *s3gw.RequestInfo) { got = info })
	client := newS3Client(t, newTestServer(t, gw), testAccessKeyID, testSecretAccessKey)

	_, err := client.ListObjectsV2(t.Context(), &s3.ListObjectsV2Input{Bucket: aws.String("urbucket")},
		func(o *s3.Options) { o.RetryMaxAttempts = 1 })
	expectCode(t, err, "InternalError")
	var respErr *awshttp.ResponseError
	if !errors.As(err, &respErr) || respErr.HTTPStatusCode() != http.StatusBadGateway {
		t.Errorf("expect 502, got %v", err)
	}
	if got == nil || got.Status != http.StatusBadGateway || got.Err == nil {
		t.Errorf("expect the observer to see a 502 and its cause, got %+v", got)
	}
}
