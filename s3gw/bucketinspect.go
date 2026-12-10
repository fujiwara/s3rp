package s3gw

import (
	"encoding/xml"
	"maps"
	"net/http"
	"slices"

	"github.com/fujiwara/s3rp/s3err"
	"github.com/fujiwara/s3rp/s3xml"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
)

// Bucket-configuration reads that follow from the gateway's own model
// rather than from the backend. Tools that inspect a bucket (consoles,
// Terraform, auditors) call these alongside the ACL read and treat a 501
// as a broken bucket, so they answer what the model guarantees:
// anonymous access does not exist, so no bucket is public, and ACLs are
// disabled, so ownership is bucket-owner enforced. The writes stay
// NotImplemented like every other bucket-configuration write.

func (g *Gateway) getBucketPolicyStatus(c *opCtx) error {
	return s3xml.Write(c.w, &s3xml.PolicyStatus{XMLNS: s3xml.Namespace, IsPublic: false})
}

func (g *Gateway) getBucketOwnershipControls(c *opCtx) error {
	return s3xml.Write(c.w, &s3xml.OwnershipControls{
		XMLNS: s3xml.Namespace,
		Rules: []s3xml.OwnershipControlsRule{{ObjectOwnership: "BucketOwnerEnforced"}},
	})
}

func (g *Gateway) getPublicAccessBlock(c *opCtx) error {
	return s3xml.Write(c.w, &s3xml.PublicAccessBlockConfiguration{
		XMLNS:                 s3xml.Namespace,
		BlockPublicAcls:       true,
		IgnorePublicAcls:      true,
		BlockPublicPolicy:     true,
		RestrictPublicBuckets: true,
	})
}

// Bucket-configuration reads answered from the store's definition of the
// bucket, as GetBucketPolicy is: the control plane accepts the write and
// records what the tenant is shown, and no backend is asked. The document
// is served as stored; the gateway does not read it.

func (g *Gateway) getBucketLifecycleConfiguration(c *opCtx) error {
	if c.rt.cfg.LifecycleText == "" {
		return s3err.New(http.StatusNotFound, "NoSuchLifecycleConfiguration",
			"The lifecycle configuration does not exist")
	}
	return writeStoredXML(c.w, c.rt.cfg.LifecycleText)
}

func (g *Gateway) getBucketReplication(c *opCtx) error {
	if c.rt.cfg.ReplicationText == "" {
		return s3err.New(http.StatusNotFound, "ReplicationConfigurationNotFoundError",
			"The replication configuration was not found")
	}
	return writeStoredXML(c.w, c.rt.cfg.ReplicationText)
}

// emptyNotificationConfiguration is what S3 answers for a bucket that has
// no notification configuration: an empty one, not an error.
const emptyNotificationConfiguration = xml.Header +
	`<NotificationConfiguration xmlns="` + s3xml.Namespace + `"></NotificationConfiguration>`

func (g *Gateway) getBucketNotificationConfiguration(c *opCtx) error {
	text := c.rt.cfg.NotificationText
	if text == "" {
		text = emptyNotificationConfiguration
	}
	return writeStoredXML(c.w, text)
}

// emptyBucketLoggingStatus is what S3 answers for a bucket whose logging
// is off: a status without LoggingEnabled, not an error.
const emptyBucketLoggingStatus = xml.Header +
	`<BucketLoggingStatus xmlns="` + s3xml.Namespace + `"></BucketLoggingStatus>`

func (g *Gateway) getBucketLogging(c *opCtx) error {
	text := c.rt.cfg.LoggingText
	if text == "" {
		text = emptyBucketLoggingStatus
	}
	return writeStoredXML(c.w, text)
}

// getBucketDefaultStorageClass answers a bucket without a default class of
// its own with STANDARD, as S3 does.
func (g *Gateway) getBucketDefaultStorageClass(c *opCtx) error {
	class := c.rt.cfg.DefaultStorageClass
	if class == "" {
		class = "STANDARD"
	}
	return s3xml.Write(c.w, &s3xml.DefaultStorageClassConfiguration{XMLNS: s3xml.Namespace, DefaultStorageClass: class})
}

// getBucketTagging renders the store's tags, sorted by key: a map has no
// order of its own and a client should not see one request differ from the
// next.
func (g *Gateway) getBucketTagging(c *opCtx) error {
	tags := c.rt.cfg.Tags
	if len(tags) == 0 {
		return s3err.New(http.StatusNotFound, "NoSuchTagSet", "The TagSet does not exist")
	}
	result := &s3xml.Tagging{XMLNS: s3xml.Namespace}
	for _, k := range slices.Sorted(maps.Keys(tags)) {
		result.TagSet.Tags = append(result.TagSet.Tags, s3xml.Tag{Key: k, Value: tags[k]})
	}
	return s3xml.Write(c.w, result)
}

func writeStoredXML(w http.ResponseWriter, text string) error {
	w.Header().Set("Content-Type", "application/xml")
	w.WriteHeader(http.StatusOK)
	_, err := w.Write([]byte(text))
	return err
}

// getBucketEncryption is proxied like GetBucketVersioning: the default
// encryption is backend bucket configuration, and the KMS key id it names
// is the same opaque name SSE-KMS requests carry.
func (g *Gateway) getBucketEncryption(c *opCtx) error {
	w, r, rt := c.w, c.r, c.rt
	out, err := rt.client.GetBucketEncryption(r.Context(), &s3.GetBucketEncryptionInput{
		Bucket: aws.String(rt.cfg.Backend.Bucket),
	})
	if err != nil {
		return s3err.FromSDKError(err, r.URL.Path)
	}
	result := &s3xml.ServerSideEncryptionConfiguration{XMLNS: s3xml.Namespace}
	if out.ServerSideEncryptionConfiguration != nil {
		for _, rule := range out.ServerSideEncryptionConfiguration.Rules {
			x := s3xml.ServerSideEncryptionRule{BucketKeyEnabled: rule.BucketKeyEnabled}
			if d := rule.ApplyServerSideEncryptionByDefault; d != nil {
				x.ApplyServerSideEncryptionByDefault = &s3xml.ServerSideEncryptionByDefault{
					SSEAlgorithm:   string(d.SSEAlgorithm),
					KMSMasterKeyID: aws.ToString(c.clientKMSKeyID(d.KMSMasterKeyID)),
				}
			}
			result.Rules = append(result.Rules, x)
		}
	}
	return s3xml.Write(w, result)
}
