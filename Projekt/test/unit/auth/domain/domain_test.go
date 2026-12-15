package domain_test

import (
	"errors"
	"strings"
	"testing"

	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/apperr"
)

func TestValidateCredentials(t *testing.T) {
	valid := []struct{ name, login, password string }{
		{"simple", "alice", "password1"},
		{"allowed symbols in login", "jan.kowalski_2-x", "password1"},
		{"shortest login and password", "abc", "12345678"},
		{"longest password", "alice", strings.Repeat("p", 72)},
	}
	for _, tc := range valid {
		t.Run("accepts "+tc.name, func(t *testing.T) {
			if err := domain.ValidateCredentials(tc.login, tc.password); err != nil {
				t.Errorf("ValidateCredentials(%q, ...) = %v, want nil", tc.login, err)
			}
		})
	}

	invalid := []struct{ name, login, password string }{
		{"empty login", "", "password1"},
		{"too short login", "ab", "password1"},
		{"too long login", strings.Repeat("a", 33), "password1"},
		{"uppercase login", "Alice", "password1"},
		{"login with space", "al ice", "password1"},
		{"too short password", "alice", "1234567"},
		{"password over 72 bytes", "alice", strings.Repeat("p", 73)},
	}
	for _, tc := range invalid {
		t.Run("rejects "+tc.name, func(t *testing.T) {
			err := domain.ValidateCredentials(tc.login, tc.password)
			if !errors.Is(err, apperr.ErrInvalid) {
				t.Errorf("ValidateCredentials(%q, ...) = %v, want invalid input", tc.login, err)
			}
		})
	}
}

func TestValidateRoleName(t *testing.T) {
	for _, name := range []string{"admin", "approver", "security-lead", "r2"} {
		if err := domain.ValidateRoleName(name); err != nil {
			t.Errorf("ValidateRoleName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"", "a", "Admin", "2fast", "with space", "team:lead", strings.Repeat("r", 33)} {
		if err := domain.ValidateRoleName(name); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("ValidateRoleName(%q) = %v, want invalid input", name, err)
		}
	}
}

func TestValidatePermissionName(t *testing.T) {
	for _, name := range []string{"iam:manage", "findings:accept-critical", "scans:create"} {
		if err := domain.ValidatePermissionName(name); err != nil {
			t.Errorf("ValidatePermissionName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range []string{"", "findings", ":read", "findings:", "a:b:c", "Findings:read", "findings:*"} {
		if err := domain.ValidatePermissionName(name); !errors.Is(err, apperr.ErrInvalid) {
			t.Errorf("ValidatePermissionName(%q) = %v, want invalid input", name, err)
		}
	}
}

func TestCheckRoleDeletable(t *testing.T) {
	t.Run("allows any role but the default one", func(t *testing.T) {
		if err := domain.CheckRoleDeletable("approver"); err != nil {
			t.Errorf("CheckRoleDeletable(approver) = %v, want nil", err)
		}
	})

	t.Run("protects the role given to new users", func(t *testing.T) {
		err := domain.CheckRoleDeletable(domain.RoleDefault)
		if !errors.Is(err, apperr.ErrRuleViolation) {
			t.Errorf("CheckRoleDeletable(%s) = %v, want rule violation", domain.RoleDefault, err)
		}
	})
}

func TestCheckAdministratorRemains(t *testing.T) {
	t.Run("passes while an administrator remains", func(t *testing.T) {
		if err := domain.CheckAdministratorRemains(1); err != nil {
			t.Errorf("CheckAdministratorRemains(1) = %v, want nil", err)
		}
	})

	t.Run("fails when no administrator remains", func(t *testing.T) {
		if err := domain.CheckAdministratorRemains(0); !errors.Is(err, domain.ErrLastAdministrator) {
			t.Errorf("CheckAdministratorRemains(0) = %v, want %v", err, domain.ErrLastAdministrator)
		}
	})
}
