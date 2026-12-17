package s3gw_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/aws/retry"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/fujiwara/s3fault"
	"github.com/fujiwara/s3rp/s3gw"
	"github.com/fujiwara/s3rp/s3gw/localbackend"
	"github.com/fujiwara/s3rp/store"
)

// faultedGateway is a gateway whose backend client has s3fault under it.
// The requests the faults let through reach a real S3 server over HTTP: a
// second gateway on a localbackend, whose state the tests read directly.
type faultedGateway struct {
	gw      *s3gw.Gateway
	client  *s3.Client // sends each request once: a retry would hide what one request was answered
	faults  *s3fault.Transport
	breaker *s3gw.ConsecutiveFailures
	backend *localbackend.Backend

	mu       sync.Mutex
	observed []*s3gw.RequestInfo
}

const (
	faultBucket     = "testbucket"             // the bucket postForm signs for
	faultBackend    = "backend-" + faultBucket // what buildStore names the backend bucket
	faultBreakerMax = 5
)

func newFaultedGateway(t *testing.T) *faultedGateway {
	t.Helper()
	f := &faultedGateway{
		faults:  s3fault.New(nil),
		breaker: s3gw.NewConsecutiveFailures(faultBreakerMax, time.Minute),
		backend: localbackend.New(),
	}
	if _, err := f.backend.CreateBucket(t.Context(), &s3.CreateBucketInput{Bucket: aws.String("backend-" + faultBackend)}); err != nil {
		t.Fatal(err)
	}
	inner := s3gw.New(buildStore(t, "backendtenant",
		[]userSpec{{name: "u", keyID: "bk", secret: "bs"}}, // the backend credentials of buildStore
		[]bucketSpec{{name: faultBackend}}))
	inner.SetBackendFactory(func(context.Context, *store.Backend) (s3gw.BackendClient, error) {
		return f.backend, nil
	})

	gw := s3gw.New(buildStore(t, "ftenant",
		[]userSpec{{name: "u", keyID: testAccessKeyID, secret: testSecretAccessKey}},
		[]bucketSpec{{name: faultBucket, endpoint: newTestServer(t, inner)}}))
	gw.SetClientOptions(func(*store.Backend) []func(*s3.Options) {
		return []func(*s3.Options){func(o *s3.Options) {
			o.HTTPClient = f.faults
			// the SDK's retries as they are, without the waits between them
			o.Retryer = retry.NewStandard(func(so *retry.StandardOptions) {
				so.Backoff = retry.BackoffDelayerFunc(func(int, error) (time.Duration, error) { return 0, nil })
			})
		}}
	})
	gw.SetBreaker(func(*store.Backend) s3gw.Breaker { return f.breaker })
	gw.SetObserver(func(_ context.Context, info *s3gw.RequestInfo) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.observed = append(f.observed, info)
	})
	f.gw = gw
	base := newS3Client(t, newTestServer(t, gw), testAccessKeyID, testSecretAccessKey)
	f.client = s3.New(base.Options(), func(o *s3.Options) { o.RetryMaxAttempts = 1 })
	return f
}

// last returns what the observer was told of the latest request.
func (f *faultedGateway) last(t *testing.T) *s3gw.RequestInfo {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.observed) == 0 {
		t.Fatal("no request was observed")
	}
	return f.observed[len(f.observed)-1]
}

// waitFor returns the observation of a request with the given status. A
// request the client gave up on is observed when its handler ends, which
// is after the client's call returned.
func (f *faultedGateway) waitFor(t *testing.T, status int) *s3gw.RequestInfo {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		for _, info := range f.observed {
			if info.Status == status {
				f.mu.Unlock()
				return info
			}
		}
		f.mu.Unlock()
		if time.Now().After(deadline) {
			t.Fatalf("no request ended with %d; the backend saw %v", status, f.faults.Requests())
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// stored returns the size of the object the backend holds, or -1.
func (f *faultedGateway) stored(t *testing.T, key string) int {
	t.Helper()
	out, err := f.backend.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String("backend-" + faultBackend), Key: aws.String(key)})
	if err != nil {
		if _, ok := errors.AsType[*types.NoSuchKey](err); ok {
			return -1
		}
		t.Fatal(err)
	}
	defer out.Body.Close()
	n, err := io.Copy(io.Discard, out.Body)
	if err != nil {
		t.Fatal(err)
	}
	return int(n)
}

func (f *faultedGateway) put(t *testing.T, key string, size int) error {
	t.Helper()
	_, err := f.client.PutObject(t.Context(), &s3.PutObjectInput{
		Bucket: aws.String(faultBucket), Key: aws.String(key), Body: faultBody(size),
	})
	return err
}

// upload starts a multipart upload of one part and returns what completes it.
func (f *faultedGateway) upload(t *testing.T, key string) *s3.CompleteMultipartUploadInput {
	t.Helper()
	created, err := f.client.CreateMultipartUpload(t.Context(), &s3.CreateMultipartUploadInput{
		Bucket: aws.String(faultBucket), Key: aws.String(key),
	})
	if err != nil {
		t.Fatal(err)
	}
	part, err := f.client.UploadPart(t.Context(), &s3.UploadPartInput{
		Bucket: aws.String(faultBucket), Key: aws.String(key), UploadId: created.UploadId,
		PartNumber: aws.Int32(1), Body: faultBody(1024),
	})
	if err != nil {
		t.Fatal(err)
	}
	return &s3.CompleteMultipartUploadInput{
		Bucket: aws.String(faultBucket), Key: aws.String(key), UploadId: created.UploadId,
		MultipartUpload: &types.CompletedMultipartUpload{
			Parts: []types.CompletedPart{{ETag: part.ETag, PartNumber: aws.Int32(1)}},
		},
	}
}

func faultBody(size int) io.Reader {
	return bytes.NewReader(bytes.Repeat([]byte("x"), size))
}

// expectAnswer checks the code the client got and what the observer was
// told, and prints what the backend saw when they differ.
func (f *faultedGateway) expectAnswer(t *testing.T, err error, status int, code string) {
	t.Helper()
	info := f.last(t)
	if code == "" {
		if err != nil || info.Status != status {
			t.Fatalf("expect %d, got %v (observed %d %s); the backend saw %v", status, err, info.Status, info.Code, f.faults.Requests())
		}
		return
	}
	expectCode(t, err, code)
	if info.Status != status || info.Code != code || info.Err == nil {
		t.Fatalf("expect the observer to see %d %s and a cause, got %d %s %v; the backend saw %v",
			status, code, info.Status, info.Code, info.Err, f.faults.Requests())
	}
}

// expectOneAttempt checks that the backend was asked once and that the
// observer's cause is the failure of that attempt.
func (f *faultedGateway) expectOneAttempt(t *testing.T, op string, cause error) {
	t.Helper()
	if n := f.faults.Count(op); n != 1 {
		t.Errorf("%d attempts of %s, want 1: %v", n, op, f.faults.Requests())
	}
	if info := f.last(t); cause != nil && !errors.Is(info.Err, cause) {
		t.Errorf("expect the cause to be %v, got %v", cause, info.Err)
	}
}

// A streamed write is sent once: the gateway cannot send the client's body
// again. What it answers when that one attempt fails, and what the backend
// is left with.
func TestBackendFaultOnStreamedWrite(t *testing.T) {
	// small enough for the test server to read what a refused upload
	// left unsent, or it holds each connection for half a second
	const size = 64 * 1024
	t.Run("the reply is lost", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.LostReply)
		f.expectAnswer(t, f.put(t, "k", size), http.StatusBadGateway, "InternalError")
		f.expectOneAttempt(t, s3fault.PutObject, s3fault.ErrInjected)
		// the client cannot tell, but the write happened
		if got := f.stored(t, "k"); got != size {
			t.Errorf("stored %d bytes, want %d", got, size)
		}
	})
	t.Run("the body is cut", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.TruncateRequestBody(size/4))
		f.expectAnswer(t, f.put(t, "k", size), http.StatusBadGateway, "InternalError")
		f.expectOneAttempt(t, s3fault.PutObject, s3fault.ErrInjected)
		if got := f.stored(t, "k"); got != -1 {
			t.Errorf("a cut upload stored %d bytes", got)
		}
	})
	t.Run("the body is cut over an object", func(t *testing.T) {
		f := newFaultedGateway(t)
		if err := f.put(t, "k", 5); err != nil {
			t.Fatal(err)
		}
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.TruncateRequestBody(size/4))
		f.expectAnswer(t, f.put(t, "k", size), http.StatusBadGateway, "InternalError")
		if got := f.stored(t, "k"); got != 5 {
			t.Errorf("the object is %d bytes after a cut upload, want the 5 it had", got)
		}
	})
	t.Run("the body of a part is cut", func(t *testing.T) {
		f := newFaultedGateway(t)
		in := f.upload(t, "mp")
		f.faults.ResetCounts()
		f.faults.FailNext(s3fault.UploadPart, 1, s3fault.TruncateRequestBody(size/4))
		_, err := f.client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: in.Bucket, Key: in.Key, UploadId: in.UploadId, PartNumber: aws.Int32(2), Body: faultBody(size),
		})
		f.expectAnswer(t, err, http.StatusBadGateway, "InternalError")
		f.expectOneAttempt(t, s3fault.UploadPart, s3fault.ErrInjected)
		parts, err := f.client.ListParts(t.Context(), &s3.ListPartsInput{Bucket: in.Bucket, Key: in.Key, UploadId: in.UploadId})
		if err != nil {
			t.Fatal(err)
		}
		if len(parts.Parts) != 1 {
			t.Errorf("%d parts after a cut one, want the 1 uploaded before", len(parts.Parts))
		}
	})

	// The backend's own answer is the client's: a retry could only fail
	// on the body, and would put that failure in the answer's place.
	t.Run("PutObject is throttled", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.SlowDown)
		f.expectAnswer(t, f.put(t, "k", size), http.StatusServiceUnavailable, "SlowDown")
		f.expectOneAttempt(t, s3fault.PutObject, nil)
		if got := f.stored(t, "k"); got != -1 {
			t.Errorf("a refused upload stored %d bytes", got)
		}
	})
	t.Run("PutObject meets an internal error", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.InternalError)
		f.expectAnswer(t, f.put(t, "k", size), http.StatusInternalServerError, "InternalError")
		f.expectOneAttempt(t, s3fault.PutObject, nil)
	})
	t.Run("UploadPart is throttled", func(t *testing.T) {
		f := newFaultedGateway(t)
		in := f.upload(t, "mp")
		f.faults.ResetCounts()
		f.faults.FailNext(s3fault.UploadPart, 1, s3fault.SlowDown)
		_, err := f.client.UploadPart(t.Context(), &s3.UploadPartInput{
			Bucket: in.Bucket, Key: in.Key, UploadId: in.UploadId, PartNumber: aws.Int32(2), Body: faultBody(size),
		})
		f.expectAnswer(t, err, http.StatusServiceUnavailable, "SlowDown")
		f.expectOneAttempt(t, s3fault.UploadPart, nil)
	})
	t.Run("a POST upload is throttled", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.PutObject, 1, s3fault.SlowDown)
		form := &postForm{
			conditions: []string{`["starts-with", "$key", ""]`},
			fields:     [][2]string{{"key", "posted"}},
			filename:   "a.txt",
			content:    "hello",
		}
		rec := httptest.NewRecorder()
		f.gw.Handler().ServeHTTP(rec, form.request(t))
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "<Code>SlowDown</Code>") {
			t.Fatalf("expect 503 SlowDown, got %d %s; the backend saw %v", rec.Code, rec.Body.String(), f.faults.Requests())
		}
		f.expectOneAttempt(t, s3fault.PutObject, nil)
	})
}

// What the backend client retries, the client of the gateway does not see.
func TestBackendFaultIsRetried(t *testing.T) {
	t.Run("throttled twice", func(t *testing.T) {
		f := newFaultedGateway(t)
		if err := f.put(t, "k", 5); err != nil {
			t.Fatal(err)
		}
		f.faults.FailNext(s3fault.HeadObject, 2, s3fault.SlowDown)
		_, err := f.client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(faultBucket), Key: aws.String("k")})
		f.expectAnswer(t, err, http.StatusOK, "")
		if n := f.faults.Count(s3fault.HeadObject); n != 3 {
			t.Errorf("%d attempts, want 3: %v", n, f.faults.Requests())
		}
	})
	t.Run("throttled always", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.GetObject, 100, s3fault.SlowDown)
		_, err := f.client.GetObject(t.Context(), &s3.GetObjectInput{Bucket: aws.String(faultBucket), Key: aws.String("k")})
		// the backend's own answer, so that the client backs off as well
		f.expectAnswer(t, err, http.StatusServiceUnavailable, "SlowDown")
		if n := f.faults.Count(s3fault.GetObject); n != 3 {
			t.Errorf("%d attempts, want 3: %v", n, f.faults.Requests())
		}
	})
	t.Run("an error under 200", func(t *testing.T) {
		f := newFaultedGateway(t)
		in := f.upload(t, "mp")
		f.faults.FailNext(s3fault.CompleteMultipartUpload, 1,
			s3fault.Status(http.StatusOK, "InternalError", "We encountered an internal error. Please try again."))
		_, err := f.client.CompleteMultipartUpload(t.Context(), in)
		f.expectAnswer(t, err, http.StatusOK, "")
		if got := f.stored(t, "mp"); got != 1024 {
			t.Errorf("stored %d bytes, want 1024", got)
		}
	})
	t.Run("an error under 200, always", func(t *testing.T) {
		f := newFaultedGateway(t)
		in := f.upload(t, "mp")
		f.faults.FailNext(s3fault.CompleteMultipartUpload, 100,
			s3fault.Status(http.StatusOK, "InternalError", "We encountered an internal error. Please try again."))
		_, err := f.client.CompleteMultipartUpload(t.Context(), in)
		// never under the 200 it came with
		f.expectAnswer(t, err, http.StatusInternalServerError, "InternalError")
	})
	t.Run("every first attempt fails", func(t *testing.T) {
		f := newFaultedGateway(t)
		ctx := t.Context()
		if err := f.put(t, "k", 5); err != nil {
			t.Fatal(err)
		}
		in := f.upload(t, "mp")
		f.faults.SetHook(func(r s3fault.Request) s3fault.Fault {
			if r.Attempt == 1 {
				return s3fault.ConnError
			}
			return s3fault.Pass
		})
		bucket, key := aws.String(faultBucket), aws.String("k")
		calls := []struct {
			name string
			call func() error
		}{
			{"HeadObject", func() error {
				_, err := f.client.HeadObject(ctx, &s3.HeadObjectInput{Bucket: bucket, Key: key})
				return err
			}},
			{"GetObject", func() error {
				_, err := f.client.GetObject(ctx, &s3.GetObjectInput{Bucket: bucket, Key: key})
				return err
			}},
			{"ListObjectsV2", func() error {
				_, err := f.client.ListObjectsV2(ctx, &s3.ListObjectsV2Input{Bucket: bucket})
				return err
			}},
			{"CopyObject", func() error {
				_, err := f.client.CopyObject(ctx, &s3.CopyObjectInput{Bucket: bucket, Key: aws.String("copy"), CopySource: aws.String(faultBucket + "/k")})
				return err
			}},
			{"PutObjectTagging", func() error {
				_, err := f.client.PutObjectTagging(ctx, &s3.PutObjectTaggingInput{Bucket: bucket, Key: key,
					Tagging: &types.Tagging{TagSet: []types.Tag{{Key: aws.String("a"), Value: aws.String("b")}}}})
				return err
			}},
			{"DeleteObjects", func() error {
				_, err := f.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: bucket,
					Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: aws.String("copy")}}}})
				return err
			}},
			{"CreateMultipartUpload", func() error {
				_, err := f.client.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: bucket, Key: aws.String("mp2")})
				return err
			}},
			{"CompleteMultipartUpload", func() error {
				_, err := f.client.CompleteMultipartUpload(ctx, in)
				return err
			}},
			{"DeleteObject", func() error {
				_, err := f.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: bucket, Key: key})
				return err
			}},
		}
		for _, c := range calls {
			if err := c.call(); err != nil {
				t.Errorf("%s: %v\n%v", c.name, err, f.faults.Requests())
			}
		}
	})
}

// A backend that is slow to answer, or never does, holds a request only
// for as long as its client waits.
func TestBackendFaultAfterClientLeft(t *testing.T) {
	t.Run("the reply comes late", func(t *testing.T) {
		f := newFaultedGateway(t)
		in := f.upload(t, "mp")
		f.faults.FailNext(s3fault.CompleteMultipartUpload, 1, s3fault.DelayReply(time.Minute))
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if _, err := f.client.CompleteMultipartUpload(ctx, in); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expect the client to give up, got %v", err)
		}
		if info := f.waitFor(t, 499); info.Code != "ClientClosedRequest" {
			t.Errorf("expect ClientClosedRequest, got %s", info.Code)
		}
		// the backend had completed the upload before anyone gave up
		if got := f.stored(t, "mp"); got != 1024 {
			t.Errorf("stored %d bytes, want 1024", got)
		}
	})
	t.Run("the reply never comes", func(t *testing.T) {
		f := newFaultedGateway(t)
		f.faults.FailNext(s3fault.GetObject, 1, s3fault.HangReply)
		ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if _, err := f.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(faultBucket), Key: aws.String("k")}); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expect the client to give up, got %v", err)
		}
		// the handler ends with its client, or waitFor finds nothing
		if info := f.waitFor(t, 499); !errors.Is(info.Err, s3gw.ErrClientClosed) {
			t.Errorf("expect ErrClientClosed as the cause, got %v", info.Err)
		}
		if f.breaker.State() != "closed" {
			t.Errorf("a client that left says nothing about the backend; breaker is %s", f.breaker.State())
		}
	})
}

// Connections that fail open the breaker, and an open breaker keeps
// requests from the backend.
func TestBackendFaultOpensBreaker(t *testing.T) {
	f := newFaultedGateway(t)
	f.faults.SetHook(func(s3fault.Request) s3fault.Fault { return s3fault.ConnError })
	head := func() error {
		_, err := f.client.HeadObject(t.Context(), &s3.HeadObjectInput{Bucket: aws.String(faultBucket), Key: aws.String("k")})
		return err
	}
	for f.breaker.State() != "open" {
		if err := head(); err == nil {
			t.Fatal("expect a failure")
		}
		if f.faults.Count(s3fault.HeadObject) > faultBreakerMax {
			t.Fatalf("the breaker is %s after %d failed attempts", f.breaker.State(), f.faults.Count(s3fault.HeadObject))
		}
	}
	f.faults.ResetCounts()
	f.expectAnswer(t, head(), http.StatusServiceUnavailable, "ServiceUnavailable")
	if n := f.faults.Count(s3fault.HeadObject); n != 0 {
		t.Errorf("%d attempts reached the backend through an open breaker", n)
	}
}
