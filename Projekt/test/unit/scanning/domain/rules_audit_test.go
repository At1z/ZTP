package domain_test

import (
	"testing"

	"iacscanner/internal/scanning/domain"
)

// --- KMS_KEY_ROTATION_DISABLED ---

func TestKeyWithoutRotationIsViolation(t *testing.T) {
	rule := domain.KMSKeyRotationDisabled{}
	expectViolation(t, rule, resource("aws_kms_key", attrs{"enable_key_rotation": domain.Bool(false)}), 7)
	// Rotation is off by default.
	expectViolation(t, rule, resource("aws_kms_key", attrs{}), 7)
	expectViolation(t, rule, resource("aws_kms_key", attrs{"customer_master_key_spec": domain.String("SYMMETRIC_DEFAULT")}), 7)
}

func TestRotatingUnknownOrAsymmetricKeyIsNoViolation(t *testing.T) {
	rule := domain.KMSKeyRotationDisabled{}
	expectNoViolation(t, rule, resource("aws_kms_key", attrs{"enable_key_rotation": domain.Bool(true)}))
	expectNoViolation(t, rule, resource("aws_kms_key", attrs{"enable_key_rotation": domain.Unknown}))
	// Asymmetric keys cannot rotate.
	expectNoViolation(t, rule, resource("aws_kms_key", attrs{"customer_master_key_spec": domain.String("RSA_2048")}))
	expectNoViolation(t, rule, resource("aws_kms_key", attrs{"customer_master_key_spec": domain.Unknown}))
}

// --- CLOUDTRAIL_LOG_VALIDATION_DISABLED ---

func TestTrailWithoutLogValidationIsViolation(t *testing.T) {
	rule := domain.CloudTrailLogValidationDisabled{}
	expectViolation(t, rule, resource("aws_cloudtrail", attrs{"enable_log_file_validation": domain.Bool(false)}), 7)
	expectViolation(t, rule, resource("aws_cloudtrail", attrs{}), 7)
}

func TestTrailWithLogValidationOrUnknownIsNoViolation(t *testing.T) {
	rule := domain.CloudTrailLogValidationDisabled{}
	expectNoViolation(t, rule, resource("aws_cloudtrail", attrs{"enable_log_file_validation": domain.Bool(true)}))
	expectNoViolation(t, rule, resource("aws_cloudtrail", attrs{"enable_log_file_validation": domain.Unknown}))
}
