package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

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

// --- EC2_IMDSV1 ---

func TestInstanceAcceptingIMDSv1IsViolation(t *testing.T) {
	rule := domain.InstanceMetadataV1{}
	// Without metadata_options AWS accepts IMDSv1.
	expectViolation(t, rule, resource("aws_instance", attrs{}), 7)
	expectViolation(t, rule, resource("aws_launch_template", attrs{}), 7)
	expectViolation(t, rule, resource("aws_instance", nil,
		block("metadata_options", 12, attrs{"http_tokens": domain.String("optional")})), 12)
	expectViolation(t, rule, resource("aws_instance", nil, block("metadata_options", 12, attrs{})), 12)
}

func TestInstanceRequiringTokensOrWithoutMetadataIsNoViolation(t *testing.T) {
	rule := domain.InstanceMetadataV1{}
	expectNoViolation(t, rule, resource("aws_instance", nil,
		block("metadata_options", 12, attrs{"http_tokens": domain.String("required")})))
	expectNoViolation(t, rule, resource("aws_instance", nil,
		block("metadata_options", 12, attrs{"http_tokens": domain.Unknown})))
	expectNoViolation(t, rule, resource("aws_instance", nil,
		block("metadata_options", 12, attrs{"http_endpoint": domain.String("disabled")})))
}

// --- EC2_PUBLIC_IP ---

func TestInstanceWithPublicIPIsViolation(t *testing.T) {
	expectViolation(t, domain.InstancePublicIP{},
		resource("aws_instance", attrs{"associate_public_ip_address": domain.Bool(true)}), 7)
}

func TestInstanceWithoutOrUnknownPublicIPIsNoViolation(t *testing.T) {
	rule := domain.InstancePublicIP{}
	expectNoViolation(t, rule, resource("aws_instance", attrs{"associate_public_ip_address": domain.Bool(false)}))
	expectNoViolation(t, rule, resource("aws_instance", attrs{"associate_public_ip_address": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_instance", attrs{}))
}

// --- EKS_PUBLIC_ENDPOINT ---

func TestClusterAPIOpenToInternetIsViolation(t *testing.T) {
	rule := domain.EKSPublicEndpoint{}
	// The endpoint is public and open to 0.0.0.0/0 by default.
	expectViolation(t, rule, resource("aws_eks_cluster", nil, block("vpc_config", 9, attrs{})), 9)
	expectViolation(t, rule, resource("aws_eks_cluster", nil, block("vpc_config", 9, attrs{
		"endpoint_public_access": domain.Bool(true), "public_access_cidrs": cidrs("0.0.0.0/0"),
	})), 9)
}

func TestPrivateOrLimitedClusterAPIIsNoViolation(t *testing.T) {
	rule := domain.EKSPublicEndpoint{}
	expectNoViolation(t, rule, resource("aws_eks_cluster", nil,
		block("vpc_config", 9, attrs{"endpoint_public_access": domain.Bool(false)})))
	expectNoViolation(t, rule, resource("aws_eks_cluster", nil,
		block("vpc_config", 9, attrs{"endpoint_public_access": domain.Unknown})))
	expectNoViolation(t, rule, resource("aws_eks_cluster", nil,
		block("vpc_config", 9, attrs{"public_access_cidrs": cidrs("203.0.113.0/24")})))
	expectNoViolation(t, rule, resource("aws_eks_cluster", nil,
		block("vpc_config", 9, attrs{"public_access_cidrs": domain.Unknown})))
}
