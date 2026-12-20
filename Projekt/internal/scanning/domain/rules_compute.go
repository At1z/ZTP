package domain

// UnencryptedVolume requires that an EBS volume is encrypted. AWS does not encrypt it by default,
// so a volume without encrypted = true is a violation.
type UnencryptedVolume struct{}

// ID of the rule.
func (UnencryptedVolume) ID() string { return "EBS_UNENCRYPTED" }

// Severity of the rule.
func (UnencryptedVolume) Severity() Severity { return SeverityMedium }

// Check reports a volume whose encrypted attribute is missing or false.
func (rule UnencryptedVolume) Check(r Resource) []Violation {
	if r.Type != "aws_ebs_volume" || !notEnabled(r.Body, "encrypted") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "the volume is not encrypted at rest")}
}

// InstanceMetadataV1 requires that an instance accepts only session tokens (IMDSv2) for its
// metadata service. IMDSv1 lets a server-side request forgery read the instance credentials.
// Checks aws_instance and aws_launch_template; without metadata_options the default allows IMDSv1.
type InstanceMetadataV1 struct{}

// ID of the rule.
func (InstanceMetadataV1) ID() string { return "EC2_IMDSV1" }

// Severity of the rule.
func (InstanceMetadataV1) Severity() Severity { return SeverityMedium }

// Check reports metadata_options that is missing or does not set http_tokens = "required".
// A metadata service switched off (http_endpoint = "disabled") is allowed.
func (rule InstanceMetadataV1) Check(r Resource) []Violation {
	if !r.isOneOf("aws_instance", "aws_launch_template") {
		return nil
	}
	line := r.Line
	if options := r.NestedBlocks("metadata_options"); len(options) > 0 {
		o := options[0]
		line = o.Line
		if endpoint, _ := stringAttribute(o.Body, "http_endpoint"); endpoint == "disabled" {
			return nil
		}
		if v, ok := o.Attribute("http_tokens"); ok {
			if tokens, known := v.AsString(); !known || tokens == "required" {
				return nil
			}
		}
	}
	return []Violation{violationOf(rule, r, line, `the metadata service accepts IMDSv1; set http_tokens = "required"`)}
}

// InstancePublicIP requires that an instance does not get a public IP address of its own.
type InstancePublicIP struct{}

// ID of the rule.
func (InstancePublicIP) ID() string { return "EC2_PUBLIC_IP" }

// Severity of the rule.
func (InstancePublicIP) Severity() Severity { return SeverityLow }

// Check reports associate_public_ip_address = true.
func (rule InstancePublicIP) Check(r Resource) []Violation {
	if r.Type != "aws_instance" || !isTrue(r.Body, "associate_public_ip_address") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "the instance has a public IP address")}
}

// EKSPublicEndpoint requires that the Kubernetes API of an EKS cluster is not open to the whole
// internet. By default the endpoint is public and allows 0.0.0.0/0.
type EKSPublicEndpoint struct{}

// ID of the rule.
func (EKSPublicEndpoint) ID() string { return "EKS_PUBLIC_ENDPOINT" }

// Severity of the rule.
func (EKSPublicEndpoint) Severity() Severity { return SeverityHigh }

// Check reports a public endpoint (endpoint_public_access missing or true) whose
// public_access_cidrs is missing or contains 0.0.0.0/0.
func (rule EKSPublicEndpoint) Check(r Resource) []Violation {
	if r.Type != "aws_eks_cluster" {
		return nil
	}
	for _, vpc := range r.NestedBlocks("vpc_config") {
		if v, ok := vpc.Attribute("endpoint_public_access"); ok {
			if public, known := v.AsBool(); !known || !public {
				continue
			}
		}
		if _, set := vpc.Attribute("public_access_cidrs"); set && !listContains(vpc.Body, "public_access_cidrs", anyIPv4) {
			continue
		}
		return []Violation{violationOf(rule, r, vpc.Line, "the Kubernetes API is reachable from the whole internet")}
	}
	return nil
}
