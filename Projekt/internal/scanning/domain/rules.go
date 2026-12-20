package domain

import (
	"slices"
)

// DefaultRules is the rule catalog every scan runs, grouped by area:
// storage (rules_storage.go), network (rules_network.go), databases (rules_database.go),
// compute (rules_compute.go), access (rules_access.go) and audit (rules_audit.go).
func DefaultRules() []Rule {
	return []Rule{
		PublicS3Bucket{},
		S3PublicAccessBlockDisabled{},
		S3VersioningDisabled{},

		SecurityGroupOpenToWorld{},
		SubnetPublicIPOnLaunch{},
		LoadBalancerPlainHTTP{},
		LoadBalancerOutdatedTLS{},
		CloudFrontAllowsHTTP{},

		PublicDatabase{},
		DatabaseHardcodedPassword{},
		UnencryptedDatabase{},
		DatabaseWithoutBackup{},

		UnencryptedVolume{},
		InstanceMetadataV1{},
		InstancePublicIP{},
		EKSPublicEndpoint{},

		AdminIAMPolicy{},
		LambdaURLWithoutAuth{},

		KMSKeyRotationDisabled{},
		CloudTrailLogValidationDisabled{},
	}
}

// The internet, as written in CIDR notation.
const (
	anyIPv4 = "0.0.0.0/0"
	anyIPv6 = "::/0"
)

func stringAttribute(b Body, name string) (string, bool) {
	v, ok := b.Attribute(name)
	if !ok {
		return "", false
	}
	return v.AsString()
}

// isTrue reports whether the attribute is set to a known true.
func isTrue(b Body, name string) bool {
	v, ok := b.Attribute(name)
	if !ok {
		return false
	}
	t, known := v.AsBool()
	return known && t
}

// notEnabled reports whether a setting whose AWS default is false is left off: the attribute is
// missing or set to a known false. An Unknown value is not proven to be off.
func notEnabled(b Body, name string) bool {
	v, ok := b.Attribute(name)
	if !ok {
		return true
	}
	t, known := v.AsBool()
	return known && !t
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

// isOneOf reports whether the resource has one of the types.
func (r Resource) isOneOf(types ...string) bool { return slices.Contains(types, r.Type) }
