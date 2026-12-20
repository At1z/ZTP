package domain

// PublicDatabase requires that a database instance is not reachable from the internet.
type PublicDatabase struct{}

// ID of the rule.
func (PublicDatabase) ID() string { return "RDS_PUBLICLY_ACCESSIBLE" }

// Severity of the rule.
func (PublicDatabase) Severity() Severity { return SeverityHigh }

// Check reports publicly_accessible = true.
func (rule PublicDatabase) Check(r Resource) []Violation {
	if !r.isOneOf("aws_db_instance", "aws_rds_cluster_instance") || !isTrue(r.Body, "publicly_accessible") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "the database instance has a public IP address")}
}

// DatabaseHardcodedPassword requires that the master password is not written in the file:
// anyone who reads the repository could log in. A variable or a reference (Unknown) is allowed.
type DatabaseHardcodedPassword struct{}

// ID of the rule.
func (DatabaseHardcodedPassword) ID() string { return "RDS_HARDCODED_PASSWORD" }

// Severity of the rule.
func (DatabaseHardcodedPassword) Severity() Severity { return SeverityHigh }

// Check reports a known string in password (aws_db_instance) or master_password (aws_rds_cluster).
// The message never includes the password.
func (rule DatabaseHardcodedPassword) Check(r Resource) []Violation {
	var attribute string
	switch r.Type {
	case "aws_db_instance":
		attribute = "password"
	case "aws_rds_cluster":
		attribute = "master_password"
	default:
		return nil
	}
	if _, known := stringAttribute(r.Body, attribute); !known {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line,
		"the database password is written in the file; read it from a variable or a secret store")}
}

// UnencryptedDatabase requires that database storage is encrypted at rest. AWS does not encrypt
// it by default, so a missing storage_encrypted is a violation. Aurora Serverless v1 clusters are
// always encrypted and are skipped.
type UnencryptedDatabase struct{}

// ID of the rule.
func (UnencryptedDatabase) ID() string { return "RDS_UNENCRYPTED" }

// Severity of the rule.
func (UnencryptedDatabase) Severity() Severity { return SeverityMedium }

// Check reports storage_encrypted that is missing or false.
func (rule UnencryptedDatabase) Check(r Resource) []Violation {
	if !r.isOneOf("aws_db_instance", "aws_rds_cluster") {
		return nil
	}
	if mode, _ := stringAttribute(r.Body, "engine_mode"); mode == "serverless" {
		return nil
	}
	if !notEnabled(r.Body, "storage_encrypted") {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "the database storage is not encrypted at rest")}
}

// DatabaseWithoutBackup requires that automated backups are not turned off.
type DatabaseWithoutBackup struct{}

// ID of the rule.
func (DatabaseWithoutBackup) ID() string { return "RDS_NO_BACKUP" }

// Severity of the rule.
func (DatabaseWithoutBackup) Severity() Severity { return SeverityMedium }

// Check reports backup_retention_period = 0.
func (rule DatabaseWithoutBackup) Check(r Resource) []Violation {
	if r.Type != "aws_db_instance" {
		return nil
	}
	v, ok := r.Attribute("backup_retention_period")
	if !ok {
		return nil
	}
	if days, known := v.AsNumber(); !known || days != 0 {
		return nil
	}
	return []Violation{violationOf(rule, r, r.Line, "automated backups are turned off (backup_retention_period = 0)")}
}
