package domain

import (
	"fmt"
	"slices"
)

// DefaultRules is the rule catalog every scan runs.
func DefaultRules() []Rule {
	return []Rule{
		PublicS3Bucket{},
		SecurityGroupOpenToWorld{},
		PublicDatabase{},
		UnencryptedVolume{},
	}
}

// The internet, as written in CIDR notation.
const (
	anyIPv4 = "0.0.0.0/0"
	anyIPv6 = "::/0"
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
	if r.Type != "aws_s3_bucket" && r.Type != "aws_s3_bucket_acl" {
		return nil
	}
	acl, ok := stringAttribute(r.Body, "acl")
	if !ok || (acl != "public-read" && acl != "public-read-write") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line,
		fmt.Sprintf("bucket ACL %q lets anyone on the internet read the objects", acl))}
}

// SecurityGroupOpenToWorld requires that no inbound traffic is allowed from the whole internet.
// Checks ingress blocks of aws_security_group and the separate aws_security_group_rule
// and aws_vpc_security_group_ingress_rule resources.
type SecurityGroupOpenToWorld struct{}

// ID of the rule.
func (SecurityGroupOpenToWorld) ID() string { return "SG_OPEN_TO_WORLD" }

// Severity of the rule.
func (SecurityGroupOpenToWorld) Severity() Severity { return SeverityHigh }

// Check reports the first inbound rule open to 0.0.0.0/0 or ::/0; one violation per resource.
func (rule SecurityGroupOpenToWorld) Check(r Resource) []Violation {
	line, open := 0, false
	switch r.Type {
	case "aws_security_group":
		for _, ingress := range r.NestedBlocks("ingress") {
			if opensToWorld(ingress.Body) {
				line, open = ingress.Line, true
				break
			}
		}
	case "aws_security_group_rule":
		kind, _ := stringAttribute(r.Body, "type")
		line, open = r.Line, kind == "ingress" && opensToWorld(r.Body)
	case "aws_vpc_security_group_ingress_rule":
		v4, _ := stringAttribute(r.Body, "cidr_ipv4")
		v6, _ := stringAttribute(r.Body, "cidr_ipv6")
		line, open = r.Line, v4 == anyIPv4 || v6 == anyIPv6
	}
	if !open {
		return nil
	}
	return []Violation{violationOf(rule, r, line, "inbound traffic is allowed from the whole internet")}
}

func opensToWorld(b Body) bool {
	return listContains(b, "cidr_blocks", anyIPv4) || listContains(b, "ipv6_cidr_blocks", anyIPv6)
}

// PublicDatabase requires that a database instance is not reachable from the internet.
type PublicDatabase struct{}

// ID of the rule.
func (PublicDatabase) ID() string { return "RDS_PUBLICLY_ACCESSIBLE" }

// Severity of the rule.
func (PublicDatabase) Severity() Severity { return SeverityHigh }

// Check reports publicly_accessible = true.
func (rule PublicDatabase) Check(r Resource) []Violation {
	if r.Type != "aws_db_instance" && r.Type != "aws_rds_cluster_instance" {
		return nil
	}
	v, ok := r.Attribute("publicly_accessible")
	if !ok {
		return nil
	}
	if public, known := v.AsBool(); !known || !public {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "the database instance has a public IP address")}
}

// UnencryptedVolume requires that an EBS volume is encrypted. AWS does not encrypt it by default,
// so a volume without encrypted = true is a violation.
type UnencryptedVolume struct{}

// ID of the rule.
func (UnencryptedVolume) ID() string { return "EBS_UNENCRYPTED" }

// Severity of the rule.
func (UnencryptedVolume) Severity() Severity { return SeverityMedium }

// Check reports a volume whose encrypted attribute is missing or false.
func (rule UnencryptedVolume) Check(r Resource) []Violation {
	if r.Type != "aws_ebs_volume" {
		return nil
	}
	if v, ok := r.Attribute("encrypted"); ok {
		encrypted, known := v.AsBool()
		if !known || encrypted {
			return nil
		}
	}
	return []Violation{violationOf(rule, r, r.Line, "the volume is not encrypted at rest")}
}

func stringAttribute(b Body, name string) (string, bool) {
	v, ok := b.Attribute(name)
	if !ok {
		return "", false
	}
	return v.AsString()
}

// listContains reports whether the attribute is a list with a known item equal to want.
func listContains(b Body, name, want string) bool {
	v, ok := b.Attribute(name)
	if !ok {
		return false
	}
	items, _ := v.AsList()
	return slices.ContainsFunc(items, func(item Value) bool {
		s, ok := item.AsString()
		return ok && s == want
	})
}
