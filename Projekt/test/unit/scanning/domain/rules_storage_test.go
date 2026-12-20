package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

// --- S3_PUBLIC_ACL ---

func TestPublicBucketACLIsViolation(t *testing.T) {
	rule := domain.PublicS3Bucket{}
	for _, acl := range []string{"public-read", "public-read-write"} {
		expectViolation(t, rule, resource("aws_s3_bucket", attrs{"acl": domain.String(acl)}), 7)
		expectViolation(t, rule, resource("aws_s3_bucket_acl", attrs{"acl": domain.String(acl)}), 7)
	}
}

func TestPrivateOrUnknownBucketACLIsNoViolation(t *testing.T) {
	rule := domain.PublicS3Bucket{}
	expectNoViolation(t, rule, resource("aws_s3_bucket", attrs{"acl": domain.String("private")}))
	expectNoViolation(t, rule, resource("aws_s3_bucket", attrs{"acl": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_s3_bucket", attrs{}))
	expectNoViolation(t, rule, resource("aws_s3_bucket_acl", attrs{"acl": domain.String("private")}))
}

func TestPublicACLOnOtherResourceIsNoViolation(t *testing.T) {
	expectNoViolation(t, domain.PublicS3Bucket{}, resource("aws_s3_object", attrs{"acl": domain.String("public-read")}))
}

// --- S3_PUBLIC_ACCESS_BLOCK_DISABLED ---

func allProtections(v domain.Value) attrs {
	return attrs{
		"block_public_acls": v, "block_public_policy": v, "ignore_public_acls": v, "restrict_public_buckets": v,
	}
}

func TestPublicAccessBlockWithProtectionOffIsViolation(t *testing.T) {
	rule := domain.S3PublicAccessBlockDisabled{}
	off := allProtections(domain.Bool(true))
	off["restrict_public_buckets"] = domain.Bool(false)
	expectViolation(t, rule, resource("aws_s3_bucket_public_access_block", off), 7)
	// Every protection defaults to false.
	expectViolation(t, rule, resource("aws_s3_bucket_public_access_block", attrs{}), 7)
	expectViolation(t, rule, resource("aws_s3_account_public_access_block", attrs{}), 7)
}

func TestPublicAccessBlockWithAllProtectionsOnOrUnknownIsNoViolation(t *testing.T) {
	rule := domain.S3PublicAccessBlockDisabled{}
	expectNoViolation(t, rule, resource("aws_s3_bucket_public_access_block", allProtections(domain.Bool(true))))
	expectNoViolation(t, rule, resource("aws_s3_bucket_public_access_block", allProtections(domain.Unknown)))
	expectNoViolation(t, rule, resource("aws_s3_bucket", attrs{}))
}

// --- S3_VERSIONING_DISABLED ---

func TestSwitchedOffVersioningIsViolation(t *testing.T) {
	rule := domain.S3VersioningDisabled{}
	for _, status := range []string{"Suspended", "Disabled"} {
		expectViolation(t, rule, resource("aws_s3_bucket_versioning", nil,
			block("versioning_configuration", 9, attrs{"status": domain.String(status)})), 9)
	}
	expectViolation(t, rule, resource("aws_s3_bucket", nil,
		block("versioning", 11, attrs{"enabled": domain.Bool(false)})), 11)
}

func TestEnabledUnknownOrUnmentionedVersioningIsNoViolation(t *testing.T) {
	rule := domain.S3VersioningDisabled{}
	expectNoViolation(t, rule, resource("aws_s3_bucket_versioning", nil,
		block("versioning_configuration", 9, attrs{"status": domain.String("Enabled")})))
	expectNoViolation(t, rule, resource("aws_s3_bucket_versioning", nil,
		block("versioning_configuration", 9, attrs{"status": domain.Unknown})))
	expectNoViolation(t, rule, resource("aws_s3_bucket", nil,
		block("versioning", 11, attrs{"enabled": domain.Bool(true)})))
	expectNoViolation(t, rule, resource("aws_s3_bucket", attrs{}))
}
