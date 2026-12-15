package app

import (
	"context"
	"time"

	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/identity"
)

// Store persists users, roles, permissions and their assignments.
// Missing resources are reported as apperr.NotFound, duplicates as apperr.Conflict.
type Store interface {
	// InTx runs fn in one transaction; IAM changes in InTx are serialized.
	InTx(ctx context.Context, fn func(Store) error) error

	CreateUser(ctx context.Context, login, passwordHash string) (domain.User, error)
	UserByLogin(ctx context.Context, login string) (domain.User, error)
	ListUsers(ctx context.Context) ([]domain.UserSummary, error)
	PermissionsOfUser(ctx context.Context, userID int64) ([]string, error)
	CountUsersWithPermission(ctx context.Context, permission string) (int, error)

	CreateRole(ctx context.Context, name string) error
	DeleteRole(ctx context.Context, name string) error
	ListRoles(ctx context.Context) ([]domain.Role, error)

	CreatePermission(ctx context.Context, name string) error
	DeletePermission(ctx context.Context, name string) error
	ListPermissions(ctx context.Context) ([]string, error)

	// GrantPermission and AssignRole do nothing when the assignment already exists.
	GrantPermission(ctx context.Context, role, permission string) error
	RevokePermission(ctx context.Context, role, permission string) error
	AssignRole(ctx context.Context, userID int64, role string) error
	RevokeRole(ctx context.Context, userID int64, role string) error
}

// TokenIssuer signs access tokens.
type TokenIssuer interface {
	Issue(id identity.Identity) (string, error)
	TTL() time.Duration
}
