package domain

import (
	"fmt"
	"slices"
)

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

// SubnetPublicIPOnLaunch requires that a subnet does not give every new instance a public IP address.
type SubnetPublicIPOnLaunch struct{}

// ID of the rule.
func (SubnetPublicIPOnLaunch) ID() string { return "SUBNET_PUBLIC_IP_ON_LAUNCH" }

// Severity of the rule.
func (SubnetPublicIPOnLaunch) Severity() Severity { return SeverityMedium }

// Check reports map_public_ip_on_launch = true.
func (rule SubnetPublicIPOnLaunch) Check(r Resource) []Violation {
	if r.Type != "aws_subnet" || !isTrue(r.Body, "map_public_ip_on_launch") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "every instance started in the subnet gets a public IP address")}
}

// LoadBalancerPlainHTTP requires that a load balancer listener does not serve plain HTTP.
// An HTTP listener whose default action redirects (to HTTPS) is allowed.
type LoadBalancerPlainHTTP struct{}

// ID of the rule.
func (LoadBalancerPlainHTTP) ID() string { return "LB_PLAIN_HTTP" }

// Severity of the rule.
func (LoadBalancerPlainHTTP) Severity() Severity { return SeverityMedium }

// Check reports protocol = "HTTP" when no default action is a redirect.
func (rule LoadBalancerPlainHTTP) Check(r Resource) []Violation {
	if !r.isOneOf("aws_lb_listener", "aws_alb_listener") {
		return nil
	}
	if protocol, _ := stringAttribute(r.Body, "protocol"); protocol != "HTTP" {
		return nil
	}
	for _, action := range r.NestedBlocks("default_action") {
		// A redirect, or an action type the scanner cannot compute, is not proven to serve HTTP.
		if kind, known := stringAttribute(action.Body, "type"); !known || kind == "redirect" {
			return nil
		}
	}
	return []Violation{violationOf(rule, r, r.Line, "the listener serves unencrypted HTTP instead of redirecting to HTTPS")}
}

// LoadBalancerOutdatedTLS requires that an HTTPS listener does not allow TLS 1.0 or 1.1.
// Lists the AWS predefined policies that still allow them.
type LoadBalancerOutdatedTLS struct{}

// ID of the rule.
func (LoadBalancerOutdatedTLS) ID() string { return "LB_OUTDATED_TLS" }

// Severity of the rule.
func (LoadBalancerOutdatedTLS) Severity() Severity { return SeverityMedium }

var outdatedTLSPolicies = []string{
	"ELBSecurityPolicy-2015-05",
	"ELBSecurityPolicy-2016-08",
	"ELBSecurityPolicy-TLS-1-0-2015-04",
	"ELBSecurityPolicy-TLS-1-1-2017-01",
	"ELBSecurityPolicy-FS-2018-06",
	"ELBSecurityPolicy-FS-1-1-2019-08",
	"ELBSecurityPolicy-TLS13-1-0-2021-06",
	"ELBSecurityPolicy-TLS13-1-1-2021-06",
}

// Check reports an ssl_policy from the list above.
func (rule LoadBalancerOutdatedTLS) Check(r Resource) []Violation {
	if !r.isOneOf("aws_lb_listener", "aws_alb_listener") {
		return nil
	}
	policy, ok := stringAttribute(r.Body, "ssl_policy")
	if !ok || !slices.Contains(outdatedTLSPolicies, policy) {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line,
		fmt.Sprintf("TLS policy %q still allows TLS 1.0 or 1.1", policy))}
}

// CloudFrontAllowsHTTP requires that a CloudFront distribution does not serve viewers over HTTP.
type CloudFrontAllowsHTTP struct{}

// ID of the rule.
func (CloudFrontAllowsHTTP) ID() string { return "CLOUDFRONT_ALLOWS_HTTP" }

// Severity of the rule.
func (CloudFrontAllowsHTTP) Severity() Severity { return SeverityMedium }

// Check reports the first cache behavior with viewer_protocol_policy = "allow-all".
func (rule CloudFrontAllowsHTTP) Check(r Resource) []Violation {
	if r.Type != "aws_cloudfront_distribution" {
		return nil
	}
	for _, b := range r.Blocks {
		if b.Type != "default_cache_behavior" && b.Type != "ordered_cache_behavior" {
			continue
		}
		if policy, _ := stringAttribute(b.Body, "viewer_protocol_policy"); policy == "allow-all" {
			return []Violation{violationOf(rule, r, b.Line, "viewers can reach the distribution over unencrypted HTTP")}
		}
	}
	return nil
}
