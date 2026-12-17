package s3gw

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/fujiwara/s3rp/checksum"
	"github.com/fujiwara/s3rp/s3err"
	"github.com/fujiwara/s3rp/s3xml"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
)

// maxXMLBodySize limits XML request bodies (CompleteMultipartUpload,
// DeleteObjects); the maximum entries of both fit well within this.
const maxXMLBodySize = 16 * mib

func (g *Gateway) createMultipartUpload(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	in := &s3.CreateMultipartUploadInput{
		Bucket: aws.String(rt.cfg.Backend.Bucket),
		Key:    aws.String(key),
	}
	if v := c.attr("Content-Type"); v != "" {
		in.ContentType = aws.String(v)
	}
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
	if v := c.signed(hdrTagging); v != "" {
		in.Tagging = aws.String(v)
	}
	applyObjectLockHeaders(c.hdr, &in.ObjectLockMode, &in.ObjectLockRetainUntilDate, &in.ObjectLockLegalHoldStatus)
	if md := c.hdr.AmzMeta(); len(md) > 0 {
		in.Metadata = md
	}
	alg, s3e := c.checksumAlgorithm()
	if s3e != nil {
		return s3e
	}
	in.ChecksumAlgorithm = alg
	if v := c.signed("x-amz-checksum-type"); v != "" {
		in.ChecksumType = types.ChecksumType(strings.ToUpper(v))
	}
	if s3e := c.applySSE(c.hdr, &in.ServerSideEncryption, &in.SSEKMSKeyId); s3e != nil {
		return s3e
	}
	out, err := rt.client.CreateMultipartUpload(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	c.setResponse(OpResponse{
		SSE:         string(out.ServerSideEncryption),
		SSEKMSKeyID: aws.ToString(out.SSEKMSKeyId),
	})
	if alg := c.reportAlgorithm(string(out.ChecksumAlgorithm)); alg != "" {
		w.Header().Set("x-amz-checksum-algorithm", alg)
	}
	if out.ChecksumType != "" {
		w.Header().Set("x-amz-checksum-type", string(out.ChecksumType))
	}
	setSSEHeaders(w.Header(), out.ServerSideEncryption, c.clientKMSKeyID(out.SSEKMSKeyId))
	return s3xml.Write(w, &s3xml.InitiateMultipartUploadResult{
		XMLNS:    s3xml.Namespace,
		Bucket:   rt.cfg.Name, // the front bucket name, not the backend one
		Key:      key,
		UploadID: aws.ToString(out.UploadId),
	})
}

func (g *Gateway) uploadPart(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	query := r.URL.Query()
	partNumber, err := strconv.ParseInt(query.Get("partNumber"), 10, 32)
	if err != nil {
		return s3err.New(http.StatusBadRequest, "InvalidArgument",
			"Argument partNumber must be an integer.")
	}
	in := &s3.UploadPartInput{
		Bucket:     aws.String(rt.cfg.Backend.Bucket),
		Key:        aws.String(key),
		UploadId:   aws.String(query.Get("uploadId")),
		PartNumber: aws.Int32(int32(partNumber)),
	}
	body, length, s3e := requestBody(c)
	if s3e != nil {
		return s3e
	}
	in.Body = body
	in.ContentLength = aws.Int64(length)
	if md5v, s3e := contentMD5Header(c.hdr); s3e != nil {
		return s3e
	} else if md5v != nil {
		in.ContentMD5 = md5v
	}
	cs := checksum.FromHeaders(r.Header)
	setChecksumsUploadPartInput(in, cs)
	if alg := cs.Algorithm(); alg != "" {
		// see putObject: RGW stores a precomputed checksum only when the
		// algorithm is named alongside it
		in.ChecksumAlgorithm = types.ChecksumAlgorithm(alg)
	}
	if alg := trailerChecksumAlgorithm(rt, r.Header); alg != "" {
		in.ChecksumAlgorithm = alg
	}
	out, err := rt.client.UploadPart(r.Context(), in, sendOnce)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	if out.ETag != nil {
		w.Header().Set("ETag", *out.ETag)
	}
	setSSEHeaders(w.Header(), out.ServerSideEncryption, c.clientKMSKeyID(out.SSEKMSKeyId))
	c.setChecksumHeaders(w.Header(), checksumsFromUploadPartOutput(out), "")
	w.WriteHeader(http.StatusOK)
	return nil
}

func (g *Gateway) completeMultipartUpload(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	var req s3xml.CompleteMultipartUploadRequest
	if s3e := readXMLBody(c, &req); s3e != nil {
		return s3e
	}
	if len(req.Parts) == 0 {
		return s3err.New(http.StatusBadRequest, "InvalidRequest",
			"You must specify at least one part")
	}
	parts := make([]types.CompletedPart, 0, len(req.Parts))
	for i, p := range req.Parts {
		// S3 refuses a list that goes backwards; RGW assembles it
		if i > 0 && p.PartNumber < req.Parts[i-1].PartNumber {
			return s3err.New(http.StatusBadRequest, "InvalidPartOrder",
				"The list of parts was not in ascending order. Parts must be ordered by part number.")
		}
		cp := types.CompletedPart{
			PartNumber: aws.Int32(p.PartNumber),
			ETag:       aws.String(p.ETag),
		}
		cs := checksumsFromXML(p.Checksums)
		if s3e := c.checkChecksums(cs); s3e != nil {
			return s3e
		}
		setChecksumsCompletedPart(&cp, cs)
		parts = append(parts, cp)
	}
	in := &s3.CompleteMultipartUploadInput{
		Bucket:          aws.String(rt.cfg.Backend.Bucket),
		Key:             aws.String(key),
		UploadId:        aws.String(r.URL.Query().Get("uploadId")),
		MultipartUpload: &types.CompletedMultipartUpload{Parts: parts},
	}
	// write preconditions: dropping them would make the completion
	// unconditional while the client believes it is protected
	if v := c.attr("If-Match"); v != "" {
		in.IfMatch = aws.String(v)
	}
	if v := c.attr("If-None-Match"); v != "" {
		in.IfNoneMatch = aws.String(v)
	}
	if v := c.signed("x-amz-checksum-type"); v != "" {
		in.ChecksumType = types.ChecksumType(strings.ToUpper(v))
	}
	cs := checksum.FromHeaders(r.Header)
	setChecksumsCompleteMultipartUploadInput(in, cs)
	if v := c.signed("x-amz-mp-object-size"); v != "" {
		if size, err := strconv.ParseInt(v, 10, 64); err == nil {
			in.MpuObjectSize = aws.Int64(size)
		}
	}
	out, err := rt.client.CompleteMultipartUpload(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	location := objectURL(r, rt.target, key)
	c.setResponse(OpResponse{
		SSE:         string(out.ServerSideEncryption),
		SSEKMSKeyID: aws.ToString(out.SSEKMSKeyId),
		ETag:        aws.ToString(out.ETag),
		VersionID:   aws.ToString(out.VersionId),
	})
	if out.VersionId != nil {
		w.Header().Set("x-amz-version-id", *out.VersionId)
	}
	setSSEHeaders(w.Header(), out.ServerSideEncryption, c.clientKMSKeyID(out.SSEKMSKeyId))
	return s3xml.Write(w, &s3xml.CompleteMultipartUploadResult{
		XMLNS:        s3xml.Namespace,
		Location:     location,
		Bucket:       rt.cfg.Name,
		Key:          key,
		ETag:         aws.ToString(out.ETag),
		Checksums:    c.reportChecksums(checksumsFromCompleteMultipartUploadOutput(out)),
		ChecksumType: string(out.ChecksumType),
	})
}

func (g *Gateway) abortMultipartUpload(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	in := &s3.AbortMultipartUploadInput{
		Bucket:   aws.String(rt.cfg.Backend.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(r.URL.Query().Get("uploadId")),
	}
	if _, err := rt.client.AbortMultipartUpload(r.Context(), in); err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (g *Gateway) listParts(c *opCtx) error {
	w, r, rt, key := c.w, c.r, c.rt, c.key
	query := r.URL.Query()
	in := &s3.ListPartsInput{
		Bucket:   aws.String(rt.cfg.Backend.Bucket),
		Key:      aws.String(key),
		UploadId: aws.String(query.Get("uploadId")),
	}
	if v := query.Get("max-parts"); v != "" {
		maxParts, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return s3err.New(http.StatusBadRequest, "InvalidArgument",
				"Argument max-parts must be an integer.")
		}
		in.MaxParts = aws.Int32(int32(maxParts))
	}
	if v := query.Get("part-number-marker"); v != "" {
		in.PartNumberMarker = aws.String(v)
	}
	out, err := rt.client.ListParts(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	// Owner and Initiator are the tenant, as everywhere the API exposes an
	// owner; the backend's account stays hidden
	owner := tenantOwner(c.rt.cfg.Tenant)
	result := &s3xml.ListPartsResult{
		XMLNS:                s3xml.Namespace,
		Bucket:               rt.cfg.Name,
		Key:                  key,
		UploadID:             aws.ToString(in.UploadId),
		StorageClass:         c.clientStorageClass(string(out.StorageClass)),
		Owner:                owner,
		Initiator:            owner,
		PartNumberMarker:     aws.ToString(out.PartNumberMarker),
		NextPartNumberMarker: aws.ToString(out.NextPartNumberMarker),
		MaxParts:             aws.ToInt32(out.MaxParts),
		IsTruncated:          aws.ToBool(out.IsTruncated),
		ChecksumAlgorithm:    c.reportAlgorithm(string(out.ChecksumAlgorithm)),
		ChecksumType:         string(out.ChecksumType),
	}
	for _, p := range out.Parts {
		part := s3xml.Part{
			PartNumber: aws.ToInt32(p.PartNumber),
			ETag:       aws.ToString(p.ETag),
			Size:       aws.ToInt64(p.Size),
			Checksums:  c.reportChecksums(checksumsFromPart(&p)),
		}
		if p.LastModified != nil {
			part.LastModified = s3xml.FormatTime(*p.LastModified)
		}
		result.Parts = append(result.Parts, part)
	}
	return s3xml.Write(w, result)
}

func (g *Gateway) listMultipartUploads(c *opCtx) error {
	w, r, rt := c.w, c.r, c.rt
	query := r.URL.Query()
	in := &s3.ListMultipartUploadsInput{
		Bucket: aws.String(rt.cfg.Backend.Bucket),
	}
	if v := query.Get("prefix"); v != "" {
		in.Prefix = aws.String(v)
	}
	if v := query.Get("delimiter"); v != "" {
		in.Delimiter = aws.String(v)
	}
	if v := query.Get("key-marker"); v != "" {
		in.KeyMarker = aws.String(v)
	}
	if v := query.Get("upload-id-marker"); v != "" {
		in.UploadIdMarker = aws.String(v)
	}
	if v := query.Get("max-uploads"); v != "" {
		maxUploads, err := strconv.ParseInt(v, 10, 32)
		if err != nil {
			return s3err.New(http.StatusBadRequest, "InvalidArgument",
				"Argument max-uploads must be an integer.")
		}
		in.MaxUploads = aws.Int32(int32(maxUploads))
	}
	if v := query.Get("encoding-type"); v != "" {
		in.EncodingType = types.EncodingType(v)
	}
	out, err := rt.client.ListMultipartUploads(r.Context(), in)
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	result := &s3xml.ListMultipartUploadsResult{
		XMLNS:              s3xml.Namespace,
		Bucket:             rt.cfg.Name,
		KeyMarker:          aws.ToString(out.KeyMarker),
		UploadIDMarker:     aws.ToString(out.UploadIdMarker),
		NextKeyMarker:      aws.ToString(out.NextKeyMarker),
		NextUploadIDMarker: aws.ToString(out.NextUploadIdMarker),
		Delimiter:          aws.ToString(out.Delimiter),
		Prefix:             aws.ToString(out.Prefix),
		MaxUploads:         aws.ToInt32(out.MaxUploads),
		IsTruncated:        aws.ToBool(out.IsTruncated),
	}
	owner := tenantOwner(c.rt.cfg.Tenant)
	for _, u := range out.Uploads {
		upload := s3xml.Upload{
			StorageClass:      c.clientStorageClass(string(u.StorageClass)),
			Owner:             owner,
			Initiator:         owner,
			Key:               aws.ToString(u.Key),
			UploadID:          aws.ToString(u.UploadId),
			ChecksumAlgorithm: c.reportAlgorithm(string(u.ChecksumAlgorithm)),
			ChecksumType:      string(u.ChecksumType),
		}
		if u.Initiated != nil {
			upload.Initiated = s3xml.FormatTime(*u.Initiated)
		}
		result.Uploads = append(result.Uploads, upload)
	}
	for _, cp := range out.CommonPrefixes {
		if cp.Prefix != nil {
			result.CommonPrefixes = append(result.CommonPrefixes, s3xml.CommonPrefix{Prefix: *cp.Prefix})
		}
	}
	return s3xml.Write(w, result)
}
