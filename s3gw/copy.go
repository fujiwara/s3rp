package s3gw

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/fujiwara/s3rp/s3err"
	"github.com/fujiwara/s3rp/s3xml"
	"github.com/fujiwara/s3rp/store"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// resolveCopySource resolves an x-amz-copy-source header value
// (front bucket/key) to the backend copy source of the same backend, and
// returns it with the action its read was authorized for (rt's copy action,
// or its versioned form for a source naming a version). Copying between
// different backends is not supported. The copy source names another object
// to read, so it is only ever taken from a signed header.
func (g *Gateway) resolveCopySource(c *opCtx, rt *route) (string, *CopySource, string, *s3err.Error) {
	raw, query, hasQuery := strings.Cut(c.signed(hdrCopySource), "?")
	versionID, s3e := copySourceVersionID(query, hasQuery)
	if s3e != nil {
		return "", nil, "", s3e
	}
	// unescaped before it is split, as S3 does: the AWS SDK for .NET
	// escapes the slash between bucket and key as well. S3 reads a raw "+"
	// here as a space, as it does in the path.
	path, err := url.QueryUnescape(raw)
	if err == nil && !utf8.ValidString(path) {
		err = errNotUTF8
	}
	if err != nil {
		return "", nil, "", s3err.New(http.StatusBadRequest, "InvalidArgument", "Invalid copy source").WithCause(err)
	}
	srcBucket, srcKey, ok := strings.Cut(strings.TrimPrefix(path, "/"), "/")
	if !ok || srcKey == "" {
		return "", nil, "", s3err.New(http.StatusBadRequest, "InvalidArgument",
			"Copy Source must mention the source bucket and key: sourcebucket/sourcekey")
	}
	// no object has such a key
	if len(srcKey) > maxKeyLen {
		return "", nil, "", s3err.New(http.StatusNotFound, "NoSuchKey", "The specified key does not exist.").
			WithCause(keyTooLong(srcKey))
	}
	action := versioned(rt.copyAction, rt.copyVersionAction, versionID != "")
	// the source is resolved within the requesting key's tenant — deliberately
	// not through resolveBucket — so copying from another tenant's bucket is
	// impossible by construction even where a policy grants cross-tenant reads
	src, err := g.store.GetBucket(c.r.Context(), c.vr.Tenant, srcBucket)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			// the cause tells the observer this denial is an unresolved
			// source bucket, not a policy decision; the client sees neither
			return "", nil, "", s3err.AccessDenied().WithCause(copySourceReason(c.vr.principal(), action, srcBucket+"/"+srcKey, err))
		}
		return "", nil, "", s3err.Internal(err, "bucket lookup failed")
	}
	// reading the copy source needs s3:GetObject (s3:GetObjectVersion for a
	// version) on the source bucket
	if s3e := g.authorize(c.vr, src, action, src.Name+"/"+srcKey); s3e != nil {
		return "", nil, "", s3e
	}
	sb, db := src.Backend, c.rt.cfg.Backend
	if sb.Endpoint != db.Endpoint || sb.Region != db.Region || sb.AccessKeyID != db.AccessKeyID {
		return "", nil, "", s3err.NotImplemented("copying between different backends")
	}
	copySource := escapePath("/" + sb.Bucket + "/" + srcKey)[1:]
	if versionID != "" {
		copySource += "?" + qpVersionID + "=" + url.QueryEscape(versionID)
	}
	return copySource, &CopySource{Bucket: src.Name, Key: srcKey, VersionID: versionID}, action, nil
}

// copySourceVersionID reads the query of a copy source, which is
// "versionId=" and a version id or nothing at all. The backend is sent the
// query rebuilt from the id read here, never the client's: what was
// authorized is then what the backend is asked for, whatever it would have
// made of another parameter or of "versionid".
func copySourceVersionID(query string, hasQuery bool) (string, *s3err.Error) {
	if !hasQuery {
		return "", nil
	}
	invalid := s3err.New(http.StatusBadRequest, "InvalidArgument", "Invalid copy source URI.")
	raw, ok := strings.CutPrefix(query, qpVersionID+"=")
	if !ok || raw == "" {
		return "", invalid
	}
	versionID, err := url.QueryUnescape(raw)
	if err != nil {
		return "", invalid.WithCause(err)
	}
	return versionID, nil
}

func (g *Gateway) copyObject(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	in := &s3.CopyObjectInput{
		Bucket:     aws.String(rt.cfg.Backend.Bucket),
		Key:        aws.String(key),
		CopySource: aws.String(c.copySource),
	}
	if v := c.signed("x-amz-metadata-directive"); v != "" {
		if s3e := checkDirective("metadata", v); s3e != nil {
			return s3e
		}
		in.MetadataDirective = types.MetadataDirective(v)
	}
	if v := c.attr("Content-Type"); v != "" {
		in.ContentType = aws.String(v)
	}
	// with x-amz-metadata-directive: REPLACE these replace the source's;
	// dropping them would leave the copy without what the client restated
	if v := c.attr("Cache-Control"); v != "" {
		in.CacheControl = aws.String(v)
	}
	if v := c.attr("Content-Disposition"); v != "" {
		in.ContentDisposition = aws.String(v)
	}
	if v := contentEncodingWithoutAWSChunked(c.attr("Content-Encoding")); v != "" {
		in.ContentEncoding = aws.String(v)
	}
	if v := c.attr("Content-Language"); v != "" {
		in.ContentLanguage = aws.String(v)
	}
	if v := c.attr("Expires"); v != "" {
		if t, err := http.ParseTime(v); err == nil {
			in.Expires = aws.Time(t)
		}
	}
	in.StorageClass = c.backendStorageClass(c.signed(hdrStorageClass), SizeUnknown)
	alg, s3e := c.checksumAlgorithm()
	if s3e != nil {
		return s3e
	}
	in.ChecksumAlgorithm = alg
	if v := c.signed("x-amz-tagging-directive"); v != "" {
		if s3e := checkDirective("tagging", v); s3e != nil {
			return s3e
		}
		in.TaggingDirective = types.TaggingDirective(v)
	}
	if v := c.signed(hdrTagging); v != "" {
		in.Tagging = aws.String(v)
	}
	// checked and not forwarded: a backend need not know the header
	if s3e := checkAnnotationDirective(c.signed(hdrAnnotationDirective)); s3e != nil {
		return s3e
	}
	applyObjectLockHeaders(c.hdr, &in.ObjectLockMode, &in.ObjectLockRetainUntilDate, &in.ObjectLockLegalHoldStatus)
	if md := c.hdr.AmzMeta(); len(md) > 0 {
		in.Metadata = md
	}
	if v := c.signed("x-amz-copy-source-if-match"); v != "" {
		in.CopySourceIfMatch = aws.String(v)
	}
	if v := c.signed("x-amz-copy-source-if-none-match"); v != "" {
		in.CopySourceIfNoneMatch = aws.String(v)
	}
	if v := c.signed("x-amz-copy-source-if-modified-since"); v != "" {
		if t, err := http.ParseTime(v); err == nil {
			in.CopySourceIfModifiedSince = aws.Time(t)
		}
	}
	if v := c.signed("x-amz-copy-source-if-unmodified-since"); v != "" {
		if t, err := http.ParseTime(v); err == nil {
			in.CopySourceIfUnmodifiedSince = aws.Time(t)
		}
	}
	if s3e := c.applySSE(c.hdr, &in.ServerSideEncryption, &in.SSEKMSKeyId); s3e != nil {
		return s3e
	}
	out, err := rt.client.CopyObject(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	res := OpResponse{
		SSE:         string(out.ServerSideEncryption),
		SSEKMSKeyID: aws.ToString(out.SSEKMSKeyId),
		VersionID:   aws.ToString(out.VersionId),
	}
	if out.CopyObjectResult != nil {
		res.ETag = aws.ToString(out.CopyObjectResult.ETag)
	}
	c.setResponse(res)
	if out.VersionId != nil {
		w.Header().Set("x-amz-version-id", *out.VersionId)
	}
	setSSEHeaders(w.Header(), out.ServerSideEncryption, c.clientKMSKeyID(out.SSEKMSKeyId))
	if out.CopySourceVersionId != nil {
		w.Header().Set("x-amz-copy-source-version-id", *out.CopySourceVersionId)
	}
	result := &s3xml.CopyObjectResult{XMLNS: s3xml.Namespace}
	if cr := out.CopyObjectResult; cr != nil {
		result.ETag = aws.ToString(cr.ETag)
		if cr.LastModified != nil {
			result.LastModified = s3xml.FormatTime(*cr.LastModified)
		}
		result.ChecksumType = string(cr.ChecksumType)
		result.Checksums = c.reportChecksums(checksumsFromCopyObjectResult(cr))
	}
	return s3xml.Write(w, result)
}

func (g *Gateway) uploadPartCopy(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	query := r.URL.Query()
	partNumber, err := strconv.ParseInt(query.Get("partNumber"), 10, 32)
	if err != nil {
		return s3err.New(http.StatusBadRequest, "InvalidArgument",
			"Argument partNumber must be an integer.")
	}
	in := &s3.UploadPartCopyInput{
		Bucket:     aws.String(rt.cfg.Backend.Bucket),
		Key:        aws.String(key),
		UploadId:   aws.String(query.Get("uploadId")),
		PartNumber: aws.Int32(int32(partNumber)),
		CopySource: aws.String(c.copySource),
	}
	if v := c.signed("x-amz-copy-source-range"); v != "" {
		in.CopySourceRange = aws.String(v)
	}
	out, err := rt.client.UploadPartCopy(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	if out.CopySourceVersionId != nil {
		w.Header().Set("x-amz-copy-source-version-id", *out.CopySourceVersionId)
	}
	setSSEHeaders(w.Header(), out.ServerSideEncryption, c.clientKMSKeyID(out.SSEKMSKeyId))
	result := &s3xml.CopyPartResult{XMLNS: s3xml.Namespace}
	if cr := out.CopyPartResult; cr != nil {
		result.ETag = aws.ToString(cr.ETag)
		if cr.LastModified != nil {
			result.LastModified = s3xml.FormatTime(*cr.LastModified)
		}
		result.Checksums = c.reportChecksums(checksumsFromCopyPartResult(cr))
	}
	return s3xml.Write(w, result)
}
