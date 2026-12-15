// Package postgres stores the auth model in the "auth" PostgreSQL schema.
package postgres

import (
	"context"
	"embed"
	"errors"
	"io/fs"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"iacscanner/internal/auth/app"
	"iacscanner/internal/auth/domain"
	"iacscanner/internal/platform/apperr"
)

// Schema is the PostgreSQL schema owned by the auth module.
const Schema = "auth"

//go:embed migrations/*.sql
var migrationFiles embed.FS

// Migrations returns the auth schema migrations.
func Migrations() fs.FS {
	sub, err := fs.Sub(migrationFiles, "migrations")
	if err != nil {
		panic(err) // the directory is embedded at compile time
	}
	return sub
}

// iamLockKey serializes IAM transactions, so two concurrent changes cannot
// both pass the "at least one administrator" check.
const iamLockKey = 7_201_001

const (
	codeUniqueViolation     = "23505"
	codeForeignKeyViolation = "23503"
)

var missingReference = map[string]string{
	"role_permissions_role_fk":       "role not found",
	"role_permissions_permission_fk": "permission not found",
	"user_roles_user_fk":             "user not found",
	"user_roles_role_fk":             "role not found",
}

type querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store implements app.Store on PostgreSQL.
type Store struct {
	pool *pgxpool.Pool // nil inside a transaction
	q    querier
}

// NewStore creates a store using pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool, q: pool}
}

// InTx runs fn in a transaction holding the IAM lock. Nested calls reuse the transaction.
func (s *Store) InTx(ctx context.Context, fn func(app.Store) error) error {
	if s.pool == nil {
		return fn(s)
	}
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, iamLockKey); err != nil {
			return err
		}
		return fn(&Store{q: tx})
	})
}

// CreateUser stores a new user; a taken login is a conflict.
func (s *Store) CreateUser(ctx context.Context, login, passwordHash string) (domain.User, error) {
	user := domain.User{Login: login, PasswordHash: passwordHash}
	err := s.q.QueryRow(ctx,
		`INSERT INTO auth.users (login, password_hash) VALUES ($1, $2) RETURNING id`,
		login, passwordHash).Scan(&user.ID)
	if hasCode(err, codeUniqueViolation) {
		return domain.User{}, apperr.Conflict("login is already taken")
	}
	return user, err
}

// UserByLogin finds a user by login.
func (s *Store) UserByLogin(ctx context.Context, login string) (domain.User, error) {
	var user domain.User
	err := s.q.QueryRow(ctx,
		`SELECT id, login, password_hash FROM auth.users WHERE login = $1`,
		login).Scan(&user.ID, &user.Login, &user.PasswordHash)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, apperr.NotFound("user not found")
	}
	return user, err
}

// ListUsers returns all users with their roles, ordered by id.
func (s *Store) ListUsers(ctx context.Context) ([]domain.UserSummary, error) {
	rows, err := s.q.Query(ctx, `
		SELECT u.id, u.login,
		       COALESCE(array_agg(ur.role_name ORDER BY ur.role_name) FILTER (WHERE ur.role_name IS NOT NULL), '{}')
		FROM auth.users u
		LEFT JOIN auth.user_roles ur ON ur.user_id = u.id
		GROUP BY u.id
		ORDER BY u.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.UserSummary, error) {
		var u domain.UserSummary
		err := row.Scan(&u.ID, &u.Login, &u.Roles)
		return u, err
	})
}

// PermissionsOfUser returns the permissions granted by all roles of the user.
func (s *Store) PermissionsOfUser(ctx context.Context, userID int64) ([]string, error) {
	rows, err := s.q.Query(ctx, `
		SELECT DISTINCT rp.permission_name
		FROM auth.user_roles ur
		JOIN auth.role_permissions rp ON rp.role_name = ur.role_name
		WHERE ur.user_id = $1
		ORDER BY 1`, userID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// CountUsersWithPermission counts users holding the permission through any role.
func (s *Store) CountUsersWithPermission(ctx context.Context, permission string) (int, error) {
	var n int
	err := s.q.QueryRow(ctx, `
		SELECT count(DISTINCT ur.user_id)
		FROM auth.user_roles ur
		JOIN auth.role_permissions rp ON rp.role_name = ur.role_name
		WHERE rp.permission_name = $1`, permission).Scan(&n)
	return n, err
}

// CreateRole stores a role without permissions.
func (s *Store) CreateRole(ctx context.Context, name string) error {
	_, err := s.q.Exec(ctx, `INSERT INTO auth.roles (name) VALUES ($1)`, name)
	if hasCode(err, codeUniqueViolation) {
		return apperr.Conflict("role already exists")
	}
	return err
}

// DeleteRole removes a role together with its assignments.
func (s *Store) DeleteRole(ctx context.Context, name string) error {
	return s.deleteOne(ctx, "role not found", `DELETE FROM auth.roles WHERE name = $1`, name)
}

// ListRoles returns all roles with their permissions, ordered by name.
func (s *Store) ListRoles(ctx context.Context) ([]domain.Role, error) {
	rows, err := s.q.Query(ctx, `
		SELECT r.name,
		       COALESCE(array_agg(rp.permission_name ORDER BY rp.permission_name) FILTER (WHERE rp.permission_name IS NOT NULL), '{}')
		FROM auth.roles r
		LEFT JOIN auth.role_permissions rp ON rp.role_name = r.name
		GROUP BY r.name
		ORDER BY r.name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.Role, error) {
		var r domain.Role
		err := row.Scan(&r.Name, &r.Permissions)
		return r, err
	})
}

// CreatePermission stores a permission.
func (s *Store) CreatePermission(ctx context.Context, name string) error {
	_, err := s.q.Exec(ctx, `INSERT INTO auth.permissions (name) VALUES ($1)`, name)
	if hasCode(err, codeUniqueViolation) {
		return apperr.Conflict("permission already exists")
	}
	return err
}

// DeletePermission removes a permission from the system and from every role.
func (s *Store) DeletePermission(ctx context.Context, name string) error {
	return s.deleteOne(ctx, "permission not found", `DELETE FROM auth.permissions WHERE name = $1`, name)
}

// ListPermissions returns all permission names, ordered by name.
func (s *Store) ListPermissions(ctx context.Context) ([]string, error) {
	rows, err := s.q.Query(ctx, `SELECT name FROM auth.permissions ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// GrantPermission adds a permission to a role; granting it again does nothing.
func (s *Store) GrantPermission(ctx context.Context, role, permission string) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO auth.role_permissions (role_name, permission_name) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`, role, permission)
	return translateMissingReference(err)
}

// RevokePermission removes a permission from a role.
func (s *Store) RevokePermission(ctx context.Context, role, permission string) error {
	return s.deleteOne(ctx, "role does not have this permission",
		`DELETE FROM auth.role_permissions WHERE role_name = $1 AND permission_name = $2`, role, permission)
}

// AssignRole gives a role to a user; assigning it again does nothing.
func (s *Store) AssignRole(ctx context.Context, userID int64, role string) error {
	_, err := s.q.Exec(ctx, `
		INSERT INTO auth.user_roles (user_id, role_name) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`, userID, role)
	return translateMissingReference(err)
}

// RevokeRole takes a role away from a user.
func (s *Store) RevokeRole(ctx context.Context, userID int64, role string) error {
	return s.deleteOne(ctx, "user does not have this role",
		`DELETE FROM auth.user_roles WHERE user_id = $1 AND role_name = $2`, userID, role)
}

func (s *Store) deleteOne(ctx context.Context, notFound, sql string, args ...any) error {
	tag, err := s.q.Exec(ctx, sql, args...)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound(notFound)
	}
	return nil
}

func translateMissingReference(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == codeForeignKeyViolation {
		if msg, ok := missingReference[pgErr.ConstraintName]; ok {
			return apperr.NotFound(msg)
		}
	}
	return err
}

func hasCode(err error, code string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == code
}
