package s3gw_test

import (
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/smithy-go"
)

// An InvalidRange names the range and the object's size, as on S3: the AWS
// CRT reads ActualObjectSize to tell an empty object from a failure.
func TestInvalidRangeNamesObjectSize(t *testing.T) {
	for _, tt := range []struct {
		name    string
		headErr error
		want    string
	}{
		{name: "size known", want: "<RangeRequested>bytes=0-8388607</RangeRequested><ActualObjectSize>0</ActualObjectSize>"},
		{name: "size not learned", headErr: &smithy.GenericAPIError{Code: "NotFound", Message: "Not Found"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			stub := &stubBackend{
				getErr:  &smithy.GenericAPIError{Code: "InvalidRange", Message: "backend wording"},
				headOut: &s3.HeadObjectOutput{ContentLength: aws.Int64(0)},
				headErr: tt.headErr,
			}
			client, _ := newTestProxy(t, stub)
			presigned, err := s3.NewPresignClient(client).PresignGetObject(t.Context(), &s3.GetObjectInput{
				Bucket: aws.String("testbucket"), Key: aws.String("empty"), VersionId: aws.String("v1"),
			})
			if err != nil {
				t.Fatal(err)
			}
			req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, presigned.URL, nil)
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Range", "bytes=0-8388607")
			res, err := http.DefaultClient.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			body, err := io.ReadAll(res.Body)
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != http.StatusRequestedRangeNotSatisfiable || !strings.Contains(string(body), "<Code>InvalidRange</Code>") {
				t.Fatalf("status %d, body %s", res.StatusCode, body)
			}
			if got := strings.Contains(string(body), "ActualObjectSize"); got != (tt.want != "") || !strings.Contains(string(body), tt.want) {
				t.Errorf("body %s, want it to hold %q", body, tt.want)
			}
			if aws.ToString(stub.headIn.Key) != "empty" || aws.ToString(stub.headIn.VersionId) != "v1" {
				t.Errorf("the size was asked of %+v", stub.headIn)
			}
		})
	}
}
