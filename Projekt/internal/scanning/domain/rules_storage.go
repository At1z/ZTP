package domain

import (
	"fmt"
	"strings"
)

// PublicS3Bucket requires that an S3 bucket has no public ACL. Checks the acl attribute of
// aws_s3_bucket and the separate aws_s3_bucket_acl resource of AWS provider v4+.
type PublicS3Bucket struct{}

// ID of the rule.
func (PublicS3Bucket) ID() string { return "S3_PUBLIC_ACL" }

// Severity of the rule.
func (PublicS3Bucket) Severity() Severity { return SeverityCritical }

// Check reports a public-read or public-read-write ACL.
func (rule PublicS3Bucket) Check(r Resource) []Violation {
	if !r.isOneOf("aws_s3_bucket", "aws_s3_bucket_acl") {
		return nil
	}
	acl, ok := stringAttribute(r.Body, "acl")
	if !ok || (acl != "public-read" && acl != "public-read-write") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line,
		fmt.Sprintf("bucket ACL %q lets anyone on the internet read the objects", acl))}
}

// S3PublicAccessBlockDisabled requires that a public access block turns on all four protections.
// Each of them defaults to false, so a missing one is a violation.
type S3PublicAccessBlockDisabled struct{}

// ID of the rule.
func (S3PublicAccessBlockDisabled) ID() string { return "S3_PUBLIC_ACCESS_BLOCK_DISABLED" }

// Severity of the rule.
func (S3PublicAccessBlockDisabled) Severity() Severity { return SeverityHigh }

var publicAccessProtections = []string{
	"block_public_acls", "block_public_policy", "ignore_public_acls", "restrict_public_buckets",
}

// Check reports every protection that is missing or false, in one violation.
func (rule S3PublicAccessBlockDisabled) Check(r Resource) []Violation {
	if !r.isOneOf("aws_s3_bucket_public_access_block", "aws_s3_account_public_access_block") {
		return nil
	}
	var off []string
	for _, name := range publicAccessProtections {
		if notEnabled(r.Body, name) {
			off = append(off, name)
		}
	}
	if len(off) == 0 {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line,
		"the public access block does not turn on "+strings.Join(off, ", "))}
}

// S3VersioningDisabled requires that bucket versioning is not switched off, so a deleted or
// overwritten object can be restored. Checks aws_s3_bucket_versioning and the versioning block
// of aws_s3_bucket; a bucket that does not mention versioning is not proven to lack it.
type S3VersioningDisabled struct{}

// ID of the rule.
func (S3VersioningDisabled) ID() string { return "S3_VERSIONING_DISABLED" }

// Severity of the rule.
func (S3VersioningDisabled) Severity() Severity { return SeverityLow }

// Check reports status Suspended or Disabled, or enabled = false.
func (rule S3VersioningDisabled) Check(r Resource) []Violation {
	var blocks []Block
	switch r.Type {
	case "aws_s3_bucket_versioning":
		blocks = r.NestedBlocks("versioning_configuration")
	case "aws_s3_bucket":
		blocks = r.NestedBlocks("versioning")
	}
	for _, b := range blocks {
		status, _ := stringAttribute(b.Body, "status")
		enabled, set := b.Attribute("enabled")
		on, known := enabled.AsBool()
		if status == "Suspended" || status == "Disabled" || (set && known && !on) {
			return []Violation{violationOf(rule, r, b.Line, "bucket versioning is switched off")}
		}
	}
	return nil
}
