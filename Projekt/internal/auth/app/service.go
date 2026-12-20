// Package app implements the auth use cases.
package app

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/apperr"
	"iacscanner/internal/platform/identity"
)

// Service runs the auth use cases.
type Service struct {
	store  Store
	tokens TokenIssuer
}

// NewService creates the auth use cases. It computes the dummy hash now, so the first login with an
// unknown name is not slower than later ones.
func NewService(store Store, tokens TokenIssuer) *Service {
	dummyHash()
	return &Service{store: store, tokens: tokens}
}

// AccessToken is a signed token and how long it stays valid.
type AccessToken struct {
	Value     string
	ExpiresIn time.Duration
}

// Register creates a user with the default role.
func (s *Service) Register(ctx context.Context, login, password string) (domain.User, error) {
	if err := domain.ValidateCredentials(login, password); err != nil {
		return domain.User{}, err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return domain.User{}, err
	}

	var user domain.User
	err = s.store.InTx(ctx, func(st Store) error {
		if user, err = st.CreateUser(ctx, login, hash); err != nil {
			return err
		}
		return st.AssignRole(ctx, user.ID, domain.RoleDefault)
	})
	return user, err
}

// Login checks credentials and issues a token with the user's current permissions.
func (s *Service) Login(ctx context.Context, login, password string) (AccessToken, error) {
	user, err := s.store.UserByLogin(ctx, login)
	if errors.Is(err, apperr.ErrNotFound) {
		// Compare anyway, so an unknown login takes as long as a wrong password.
		_ = bcrypt.CompareHashAndPassword(dummyHash(), []byte(password))
		return AccessToken{}, domain.ErrInvalidCredentials
	}
	if err != nil {
		return AccessToken{}, err
	}
	if bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password)) != nil {
		return AccessToken{}, domain.ErrInvalidCredentials
	}

	permissions, err := s.store.PermissionsOfUser(ctx, user.ID)
	if err != nil {
		return AccessToken{}, err
	}
	value, err := s.tokens.Issue(identity.Identity{UserID: user.ID, Permissions: permissions})
	if err != nil {
		return AccessToken{}, fmt.Errorf("issue token: %w", err)
	}
	return AccessToken{Value: value, ExpiresIn: s.tokens.TTL()}, nil
}

// EnsureAdministrator creates the first administrator when nobody can manage IAM yet.
func (s *Service) EnsureAdministrator(ctx context.Context, login, password string) error {
	return s.store.InTx(ctx, func(st Store) error {
		administrators, err := st.CountUsersWithPermission(ctx, domain.PermissionManageIAM)
		if err != nil || administrators > 0 {
			return err
		}
		if err := domain.ValidateCredentials(login, password); err != nil {
			return fmt.Errorf("administrator credentials: %w", err)
		}
		hash, err := hashPassword(password)
		if err != nil {
			return err
		}
		user, err := st.CreateUser(ctx, login, hash)
		if err != nil {
			return fmt.Errorf("create administrator %q: %w", login, err)
		}
		return st.AssignRole(ctx, user.ID, domain.RoleAdmin)
	})
}

// ListUsers returns all users with their roles.
func (s *Service) ListUsers(ctx context.Context) ([]domain.UserSummary, error) {
	return s.store.ListUsers(ctx)
}

// ListRoles returns all roles with their permissions.
func (s *Service) ListRoles(ctx context.Context) ([]domain.Role, error) {
	return s.store.ListRoles(ctx)
}

// CreateRole adds a role without permissions.
func (s *Service) CreateRole(ctx context.Context, name string) error {
	if err := domain.ValidateRoleName(name); err != nil {
		return err
	}
	return s.store.CreateRole(ctx, name)
}

// DeleteRole removes a role and its assignments.
func (s *Service) DeleteRole(ctx context.Context, name string) error {
	if err := domain.CheckRoleDeletable(name); err != nil {
		return err
	}
	return s.keepingAdministrator(ctx, func(st Store) error { return st.DeleteRole(ctx, name) })
}

// ListPermissions returns all permission names.
func (s *Service) ListPermissions(ctx context.Context) ([]string, error) {
	return s.store.ListPermissions(ctx)
}

// CreatePermission adds a permission.
func (s *Service) CreatePermission(ctx context.Context, name string) error {
	if err := domain.ValidatePermissionName(name); err != nil {
		return err
	}
	return s.store.CreatePermission(ctx, name)
}

// DeletePermission removes a permission from the system and from every role.
func (s *Service) DeletePermission(ctx context.Context, name string) error {
	return s.keepingAdministrator(ctx, func(st Store) error { return st.DeletePermission(ctx, name) })
}

// GrantPermission adds a permission to a role.
func (s *Service) GrantPermission(ctx context.Context, role, permission string) error {
	return s.store.GrantPermission(ctx, role, permission)
}

// RevokePermission removes a permission from a role.
func (s *Service) RevokePermission(ctx context.Context, role, permission string) error {
	return s.keepingAdministrator(ctx, func(st Store) error { return st.RevokePermission(ctx, role, permission) })
}

// AssignRole gives a role to a user.
func (s *Service) AssignRole(ctx context.Context, userID int64, role string) error {
	return s.store.AssignRole(ctx, userID, role)
}

// RevokeRole takes a role away from a user.
func (s *Service) RevokeRole(ctx context.Context, userID int64, role string) error {
	return s.keepingAdministrator(ctx, func(st Store) error { return st.RevokeRole(ctx, userID, role) })
}

// keepingAdministrator applies change and rolls it back if no administrator would remain.
func (s *Service) keepingAdministrator(ctx context.Context, change func(Store) error) error {
	return s.store.InTx(ctx, func(st Store) error {
		if err := change(st); err != nil {
			return err
		}
		administrators, err := st.CountUsersWithPermission(ctx, domain.PermissionManageIAM)
		if err != nil {
			return err
		}
		return domain.CheckAdministratorRemains(administrators)
	})
}

func hashPassword(password string) (string, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", fmt.Errorf("hash password: %w", err)
	}
	return string(hash), nil
}

var dummyHash = sync.OnceValue(func() []byte {
	hash, _ := bcrypt.GenerateFromPassword([]byte("dummy password for timing"), bcrypt.DefaultCost)
	return hash
})
