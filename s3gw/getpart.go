package s3gw

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/fujiwara/s3rp/s3err"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

const hdrMultipartUploadStatus = "x-amz-multipart-upload-status"

// getPartUnconditional are the headers S3 refuses on GetPart, which has no
// conditional form. Forwarding none of them would answer a conditional
// request as an unconditional one.
var getPartUnconditional = []string{"If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"}

func (g *Gateway) getPart(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	query := r.URL.Query()
	for _, name := range []string{qpPartNumber, qpUploadID} {
		if query.Get(name) == "" {
			return s3err.New(http.StatusBadRequest, "InvalidRequest",
				fmt.Sprintf("Missing required query parameter for this request: %s.", name))
		}
	}
	for _, name := range getPartUnconditional {
		if c.hdr.AttributeValues(name) != nil {
			return s3err.New(http.StatusBadRequest, "InvalidArgument",
				strings.ToLower(name)+" header is not supported for this operation.")
		}
	}
	in := &s3.GetPartInput{
		Bucket:   aws.String(rt.cfg.Backend.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(query.Get(qpUploadID)),
	}
	if s3e := applyPartNumber(query, &in.PartNumber); s3e != nil {
		return s3e
	}
	if v := c.attr("Range"); v != "" {
		in.Range = aws.String(v)
	}
	if strings.EqualFold(c.signed("x-amz-checksum-mode"), "enabled") {
		in.ChecksumMode = types.ChecksumModeEnabled
	}
	out, err := rt.client.GetPart(r.Context(), in)
	if err != nil {
		relayErrorHeaders(w.Header(), err)
		return s3err.FromSDKError(err, r.URL.Path)
	}
	defer out.Body.Close()
	// A backend without the operation ignores the part subresource and
	// answers ListParts, whose XML the SDK hands over as the part's bytes.
	// S3 names the upload's status on every GetPart response.
	if out.MultipartUploadStatus == "" {
		return s3err.NotImplemented("GetPart").
			WithCause(fmt.Errorf("the backend's response has no %s: it does not implement GetPart", hdrMultipartUploadStatus))
	}
	c.setResponse(OpResponse{
		SSE:          string(out.ServerSideEncryption),
		SSEKMSKeyID:  aws.ToString(out.SSEKMSKeyId),
		StorageClass: string(out.StorageClass),
		ETag:         aws.ToString(out.ETag),
		VersionID:    aws.ToString(out.VersionId),
	})

	h := w.Header()
	setObjectHeaders(h, objectHeaderValues{
		ContentLength: out.ContentLength,
		ETag:          out.ETag,
		StorageClass:  c.clientStorageClass(string(out.StorageClass)),
		VersionID:     out.VersionId,
		SSE:           out.ServerSideEncryption,
		SSEKMSKeyID:   c.clientKMSKeyID(out.SSEKMSKeyId),
	})
	if out.AcceptRanges != nil {
		h.Set("Accept-Ranges", *out.AcceptRanges)
	}
	h.Set(hdrMultipartUploadStatus, string(out.MultipartUploadStatus))
	c.setChecksumHeaders(h, checksumsFromGetPartOutput(out), "")
	status := http.StatusOK
	if out.ContentRange != nil {
		h.Set("Content-Range", *out.ContentRange)
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	src := &sourceReader{Reader: out.Body}
	if _, err := io.Copy(w, src); err != nil {
		return bodyCopyError(r, err, err == src.err)
	}
	return nil
}
