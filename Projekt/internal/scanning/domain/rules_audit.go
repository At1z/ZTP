package domain

// KMSKeyRotationDisabled requires that a symmetric KMS key rotates its key material every year.
// Rotation is off by default; asymmetric and HMAC keys cannot rotate and are skipped.
type KMSKeyRotationDisabled struct{}

// ID of the rule.
func (KMSKeyRotationDisabled) ID() string { return "KMS_KEY_ROTATION_DISABLED" }

// Severity of the rule.
func (KMSKeyRotationDisabled) Severity() Severity { return SeverityMedium }

// Check reports enable_key_rotation that is missing or false on a symmetric key.
func (rule KMSKeyRotationDisabled) Check(r Resource) []Violation {
	if r.Type != "aws_kms_key" {
		return nil
	}
	if v, ok := r.Attribute("customer_master_key_spec"); ok {
		if spec, known := v.AsString(); !known || spec != "SYMMETRIC_DEFAULT" {
			return nil
		}
	}
	if !notEnabled(r.Body, "enable_key_rotation") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "automatic rotation of the key material is off")}
}

// CloudTrailLogValidationDisabled requires that a trail signs its log files, so that a changed or
// deleted log can be detected. Validation is off by default.
type CloudTrailLogValidationDisabled struct{}

// ID of the rule.
func (CloudTrailLogValidationDisabled) ID() string { return "CLOUDTRAIL_LOG_VALIDATION_DISABLED" }

// Severity of the rule.
func (CloudTrailLogValidationDisabled) Severity() Severity { return SeverityMedium }

// Check reports enable_log_file_validation that is missing or false.
func (rule CloudTrailLogValidationDisabled) Check(r Resource) []Violation {
	if r.Type != "aws_cloudtrail" || !notEnabled(r.Body, "enable_log_file_validation") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "log file validation is off, so tampered logs go unnoticed")}
}
