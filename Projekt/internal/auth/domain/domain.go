// Package domain holds the auth model: users, roles, permissions and their rules.
// Roles group permissions; users get permissions only through roles.
package domain

import (
	"regexp"
	"unicode/utf8"

	"iacscanner/internal/platform/apperr"
)

// Names the system relies on.
const (
	// PermissionManageIAM allows managing users, roles and permissions.
	PermissionManageIAM = "iam:manage"
	// RoleAdmin is given to the administrator created at first start.
	RoleAdmin = "admin"
	// RoleDefault is given to every newly registered user: read-only, because a scan of any
	// repository resolves its findings. An administrator gives analyst, approver or ci.
	RoleDefault = "viewer"
)

// Rule violations.
var (
	ErrInvalidCredentials   = apperr.Unauthenticated("invalid login or password")
	ErrLastAdministrator    = apperr.RuleViolation("at least one user must keep the " + PermissionManageIAM + " permission")
	ErrDefaultRoleProtected = apperr.RuleViolation("role " + RoleDefault + " is given to new users and cannot be deleted")
)

// User is an account that can log in.
type User struct {
	ID           int64
	Login        string
	PasswordHash string
}

// UserSummary is a user with the names of their roles.
type UserSummary struct {
	ID    int64
	Login string
	Roles []string
}

// Role is a named set of permissions.
type Role struct {
	Name        string
	Permissions []string
}

const (
	minPasswordLength = 8
	maxPasswordBytes  = 72 // bcrypt ignores anything longer
)

var (
	loginPattern      = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,31}$`)
	roleNamePattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	permissionPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,30}:[a-z][a-z0-9-]{0,30}$`)
)

// ValidateCredentials checks a login and password of a new user.
func ValidateCredentials(login, password string) error {
	if !loginPattern.MatchString(login) {
		return apperr.Invalid("login must have 3-32 characters: lowercase letters, digits, '.', '_' or '-'")
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return apperr.Invalid("password must have at least 8 characters")
	}
	if len(password) > maxPasswordBytes {
		return apperr.Invalid("password must have at most 72 bytes")
	}
	return nil
}

// ValidateRoleName checks a role name, e.g. "approver".
func ValidateRoleName(name string) error {
	if !roleNamePattern.MatchString(name) {
		return apperr.Invalid("role name must have 2-32 characters: lowercase letters, digits or '-', starting with a letter")
	}
	return nil
}

// ValidatePermissionName checks a permission name in the form "<resource>:<action>", e.g. "findings:triage".
func ValidatePermissionName(name string) error {
	if !permissionPattern.MatchString(name) {
		return apperr.Invalid("permission name must look like <resource>:<action>, e.g. findings:triage")
	}
	return nil
}

// CheckRoleDeletable forbids deleting the role given to new users.
func CheckRoleDeletable(name string) error {
	if name == RoleDefault {
		return ErrDefaultRoleProtected
	}
	return nil
}

// CheckAdministratorRemains requires at least one user able to manage IAM,
// otherwise nobody could ever change roles again.
func CheckAdministratorRemains(administrators int) error {
	if administrators < 1 {
		return ErrLastAdministrator
	}
	return nil
}
