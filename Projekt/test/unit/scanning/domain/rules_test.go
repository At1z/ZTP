package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

// resource builds a resource of the given type with the attributes and nested blocks.
func resource(typ string, attrs map[string]domain.Value, blocks ...domain.Block) domain.Resource {
	return domain.Resource{
		Type: typ, Name: "this", File: "main.tf", Line: 7,
		Body: domain.Body{Attributes: attrs, Blocks: blocks},
	}
}

func block(typ string, line int, attrs map[string]domain.Value) domain.Block {
	return domain.Block{Type: typ, Line: line, Body: domain.Body{Attributes: attrs}}
}

func cidrs(items ...string) domain.Value {
	values := make([]domain.Value, 0, len(items))
	for _, s := range items {
		values = append(values, domain.String(s))
	}
	return domain.List(values)
}

type attrs = map[string]domain.Value

// expectViolation checks that the rule reports exactly one violation at the line.
func expectViolation(t *testing.T, rule domain.Rule, r domain.Resource, line int) {
	t.Helper()
	got := rule.Check(r)
	if len(got) != 1 {
		t.Fatalf("%s on %s: got %d violations, want 1", rule.ID(), r.Type, len(got))
	}
	v := got[0]
	if v.RuleID != rule.ID() || v.Severity != rule.Severity() || v.File != "main.tf" ||
		v.Line != line || v.Resource != r.Address() || v.Message == "" {
		t.Errorf("violation = %+v, want %s at main.tf:%d %s", v, rule.ID(), line, r.Address())
	}
}

func expectNoViolation(t *testing.T, rule domain.Rule, r domain.Resource) {
	t.Helper()
	if got := rule.Check(r); len(got) != 0 {
		t.Errorf("%s on %s: got %+v, want no violation", rule.ID(), r.Type, got)
	}
}

func TestDefaultRulesHaveUniqueIDs(t *testing.T) {
	seen := map[string]bool{}
	for _, rule := range domain.DefaultRules() {
		if seen[rule.ID()] {
			t.Errorf("rule id %s is used twice", rule.ID())
		}
		seen[rule.ID()] = true
	}
	if len(seen) != 4 {
		t.Errorf("got %d rules, want 4", len(seen))
	}
}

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

// --- SG_OPEN_TO_WORLD ---

func TestSecurityGroupIngressFromInternetIsViolation(t *testing.T) {
	rule := domain.SecurityGroupOpenToWorld{}
	closed := block("ingress", 9, attrs{"cidr_blocks": cidrs("10.0.0.0/8")})

	expectViolation(t, rule, resource("aws_security_group", nil,
		closed, block("ingress", 14, attrs{"cidr_blocks": cidrs("10.0.0.0/8", "0.0.0.0/0")})), 14)
	expectViolation(t, rule, resource("aws_security_group", nil,
		block("ingress", 9, attrs{"ipv6_cidr_blocks": cidrs("::/0")})), 9)
}

func TestSecurityGroupReportsOneViolationForManyOpenIngressBlocks(t *testing.T) {
	open := attrs{"cidr_blocks": cidrs("0.0.0.0/0")}
	expectViolation(t, domain.SecurityGroupOpenToWorld{}, resource("aws_security_group", nil,
		block("ingress", 9, open), block("ingress", 14, open)), 9)
}

func TestSecurityGroupClosedToInternetIsNoViolation(t *testing.T) {
	rule := domain.SecurityGroupOpenToWorld{}
	expectNoViolation(t, rule, resource("aws_security_group", nil,
		block("ingress", 9, attrs{"cidr_blocks": cidrs("10.0.0.0/8")})))
	// Outbound traffic to the internet is normal.
	expectNoViolation(t, rule, resource("aws_security_group", nil,
		block("egress", 9, attrs{"cidr_blocks": cidrs("0.0.0.0/0")})))
	// A list item computed from a variable is not proven to be open.
	expectNoViolation(t, rule, resource("aws_security_group", nil,
		block("ingress", 9, attrs{"cidr_blocks": domain.List([]domain.Value{domain.Unknown})})))
	expectNoViolation(t, rule, resource("aws_security_group", nil,
		block("ingress", 9, attrs{"cidr_blocks": domain.Unknown})))
}

func TestSecurityGroupRuleResourceFromInternetIsViolation(t *testing.T) {
	expectViolation(t, domain.SecurityGroupOpenToWorld{}, resource("aws_security_group_rule", attrs{
		"type": domain.String("ingress"), "cidr_blocks": cidrs("0.0.0.0/0"),
	}), 7)
}

func TestSecurityGroupRuleResourceForEgressIsNoViolation(t *testing.T) {
	expectNoViolation(t, domain.SecurityGroupOpenToWorld{}, resource("aws_security_group_rule", attrs{
		"type": domain.String("egress"), "cidr_blocks": cidrs("0.0.0.0/0"),
	}))
}

func TestVPCIngressRuleFromInternetIsViolation(t *testing.T) {
	rule := domain.SecurityGroupOpenToWorld{}
	expectViolation(t, rule, resource("aws_vpc_security_group_ingress_rule", attrs{"cidr_ipv4": domain.String("0.0.0.0/0")}), 7)
	expectViolation(t, rule, resource("aws_vpc_security_group_ingress_rule", attrs{"cidr_ipv6": domain.String("::/0")}), 7)
}

func TestVPCIngressRuleFromPrivateNetworkIsNoViolation(t *testing.T) {
	rule := domain.SecurityGroupOpenToWorld{}
	expectNoViolation(t, rule, resource("aws_vpc_security_group_ingress_rule", attrs{"cidr_ipv4": domain.String("10.0.0.0/8")}))
	expectNoViolation(t, rule, resource("aws_vpc_security_group_ingress_rule", attrs{"cidr_ipv4": domain.Unknown}))
}

// --- RDS_PUBLICLY_ACCESSIBLE ---

func TestPubliclyAccessibleDatabaseIsViolation(t *testing.T) {
	rule := domain.PublicDatabase{}
	expectViolation(t, rule, resource("aws_db_instance", attrs{"publicly_accessible": domain.Bool(true)}), 7)
	expectViolation(t, rule, resource("aws_rds_cluster_instance", attrs{"publicly_accessible": domain.Bool(true)}), 7)
}

func TestPrivateOrUnknownDatabaseIsNoViolation(t *testing.T) {
	rule := domain.PublicDatabase{}
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"publicly_accessible": domain.Bool(false)}))
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"publicly_accessible": domain.Unknown}))
	// AWS defaults to a private instance.
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{}))
}

// --- EBS_UNENCRYPTED ---

func TestUnencryptedVolumeIsViolation(t *testing.T) {
	rule := domain.UnencryptedVolume{}
	expectViolation(t, rule, resource("aws_ebs_volume", attrs{"encrypted": domain.Bool(false)}), 7)
	// AWS does not encrypt a volume by default.
	expectViolation(t, rule, resource("aws_ebs_volume", attrs{}), 7)
}

func TestEncryptedOrUnknownVolumeIsNoViolation(t *testing.T) {
	rule := domain.UnencryptedVolume{}
	expectNoViolation(t, rule, resource("aws_ebs_volume", attrs{"encrypted": domain.Bool(true)}))
	expectNoViolation(t, rule, resource("aws_ebs_volume", attrs{"encrypted": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_instance", attrs{}))
}
