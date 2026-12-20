package domain_test

import (
	"strings"
	"testing"

	"iacscanner/internal/scanning/domain"
)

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

// --- RDS_HARDCODED_PASSWORD ---

func TestPasswordWrittenInFileIsViolation(t *testing.T) {
	rule := domain.DatabaseHardcodedPassword{}
	expectViolation(t, rule, resource("aws_db_instance", attrs{"password": domain.String("hunter2")}), 7)
	expectViolation(t, rule, resource("aws_rds_cluster", attrs{"master_password": domain.String("hunter2")}), 7)
}

func TestViolationDoesNotRevealPassword(t *testing.T) {
	got := domain.DatabaseHardcodedPassword{}.Check(resource("aws_db_instance", attrs{"password": domain.String("hunter2")}))
	if len(got) != 1 || strings.Contains(got[0].Message, "hunter2") {
		t.Errorf("violations = %+v, want one without the password", got)
	}
}

func TestPasswordFromVariableOrMissingIsNoViolation(t *testing.T) {
	rule := domain.DatabaseHardcodedPassword{}
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"password": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"manage_master_user_password": domain.Bool(true)}))
	// The cluster attribute name on an instance is not a password of the instance.
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"master_password": domain.String("x")}))
}

// --- RDS_UNENCRYPTED ---

func TestUnencryptedDatabaseIsViolation(t *testing.T) {
	rule := domain.UnencryptedDatabase{}
	expectViolation(t, rule, resource("aws_db_instance", attrs{"storage_encrypted": domain.Bool(false)}), 7)
	// AWS does not encrypt database storage by default.
	expectViolation(t, rule, resource("aws_db_instance", attrs{}), 7)
	expectViolation(t, rule, resource("aws_rds_cluster", attrs{}), 7)
}

func TestEncryptedUnknownOrServerlessDatabaseIsNoViolation(t *testing.T) {
	rule := domain.UnencryptedDatabase{}
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"storage_encrypted": domain.Bool(true)}))
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"storage_encrypted": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_rds_cluster", attrs{"engine_mode": domain.String("serverless")}))
}

// --- RDS_NO_BACKUP ---

func TestDatabaseWithBackupsOffIsViolation(t *testing.T) {
	expectViolation(t, domain.DatabaseWithoutBackup{},
		resource("aws_db_instance", attrs{"backup_retention_period": domain.Number(0)}), 7)
}

func TestDatabaseWithBackupsOrUnknownRetentionIsNoViolation(t *testing.T) {
	rule := domain.DatabaseWithoutBackup{}
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"backup_retention_period": domain.Number(7)}))
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{"backup_retention_period": domain.Unknown}))
	expectNoViolation(t, rule, resource("aws_db_instance", attrs{}))
}
