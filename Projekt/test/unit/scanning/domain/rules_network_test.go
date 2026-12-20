package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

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

// --- SUBNET_PUBLIC_IP_ON_LAUNCH ---

func TestSubnetGivingPublicIPsIsViolation(t *testing.T) {
	expectViolation(t, domain.SubnetPublicIPOnLaunch{},
		resource("aws_subnet", attrs{"map_public_ip_on_launch": domain.Bool(true)}), 7)
}

func TestPrivateOrUnknownSubnetIsNoViolation(t *testing.T) {
	rule := domain.SubnetPublicIPOnLaunch{}
	expectNoViolation(t, rule, resource("aws_subnet", attrs{"map_public_ip_on_launch": domain.Bool(false)}))
	expectNoViolation(t, rule, resource("aws_subnet", attrs{"map_public_ip_on_launch": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_subnet", attrs{}))
}

// --- LB_PLAIN_HTTP ---

func action(kind domain.Value) domain.Block {
	return block("default_action", 10, attrs{"type": kind})
}

func TestHTTPListenerForwardingTrafficIsViolation(t *testing.T) {
	rule := domain.LoadBalancerPlainHTTP{}
	http := attrs{"protocol": domain.String("HTTP")}
	expectViolation(t, rule, resource("aws_lb_listener", http, action(domain.String("forward"))), 7)
	expectViolation(t, rule, resource("aws_alb_listener", http, action(domain.String("forward"))), 7)
}

func TestRedirectingHTTPSOrUnknownListenerIsNoViolation(t *testing.T) {
	rule := domain.LoadBalancerPlainHTTP{}
	http := attrs{"protocol": domain.String("HTTP")}
	expectNoViolation(t, rule, resource("aws_lb_listener", http, action(domain.String("redirect"))))
	expectNoViolation(t, rule, resource("aws_lb_listener", http, action(domain.Unknown)))
	expectNoViolation(t, rule, resource("aws_lb_listener", attrs{"protocol": domain.String("HTTPS")},
		action(domain.String("forward"))))
	expectNoViolation(t, rule, resource("aws_lb_listener", attrs{"protocol": domain.Unknown}))
}

// --- LB_OUTDATED_TLS ---

func TestListenerAllowingOldTLSIsViolation(t *testing.T) {
	rule := domain.LoadBalancerOutdatedTLS{}
	expectViolation(t, rule, resource("aws_lb_listener", attrs{"ssl_policy": domain.String("ELBSecurityPolicy-2016-08")}), 7)
	expectViolation(t, rule, resource("aws_alb_listener", attrs{"ssl_policy": domain.String("ELBSecurityPolicy-TLS-1-1-2017-01")}), 7)
}

func TestListenerWithCurrentOrUnknownTLSPolicyIsNoViolation(t *testing.T) {
	rule := domain.LoadBalancerOutdatedTLS{}
	expectNoViolation(t, rule, resource("aws_lb_listener", attrs{"ssl_policy": domain.String("ELBSecurityPolicy-TLS13-1-2-2021-06")}))
	expectNoViolation(t, rule, resource("aws_lb_listener", attrs{"ssl_policy": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_lb_listener", attrs{}))
}

// --- CLOUDFRONT_ALLOWS_HTTP ---

func behavior(typ string, line int, policy domain.Value) domain.Block {
	return block(typ, line, attrs{"viewer_protocol_policy": policy})
}

func TestDistributionAllowingHTTPIsViolation(t *testing.T) {
	rule := domain.CloudFrontAllowsHTTP{}
	expectViolation(t, rule, resource("aws_cloudfront_distribution", nil,
		behavior("default_cache_behavior", 9, domain.String("allow-all"))), 9)
	expectViolation(t, rule, resource("aws_cloudfront_distribution", nil,
		behavior("default_cache_behavior", 9, domain.String("redirect-to-https")),
		behavior("ordered_cache_behavior", 20, domain.String("allow-all"))), 20)
}

func TestDistributionRequiringHTTPSOrUnknownIsNoViolation(t *testing.T) {
	rule := domain.CloudFrontAllowsHTTP{}
	expectNoViolation(t, rule, resource("aws_cloudfront_distribution", nil,
		behavior("default_cache_behavior", 9, domain.String("redirect-to-https")),
		behavior("ordered_cache_behavior", 20, domain.String("https-only"))))
	expectNoViolation(t, rule, resource("aws_cloudfront_distribution", nil,
		behavior("default_cache_behavior", 9, domain.Unknown)))
}
