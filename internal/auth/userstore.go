package auth

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// UserStore handles user-related database operations.
type UserStore struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewUserStore creates a new user store from a pool.
func NewUserStore(pool *pgxpool.Pool, log *slog.Logger) *UserStore {
	return &UserStore{pool: pool, log: log}
}

// Pool returns the underlying connection pool for Handler.Register/BootstrapAdmin transactions.
func (u *UserStore) Pool() *pgxpool.Pool { return u.pool }

// GetByUsername retrieves a user by username.
func (u *UserStore) GetByUsername(ctx context.Context, username string) (*User, error) {
	var usr User
	err := u.pool.QueryRow(
		ctx, `SELECT id, username, password_hash, role, is_active, created_at, (avatar IS NOT NULL) FROM users WHERE username = $1 AND is_active = true`,
		username,
	).Scan(&usr.ID, &usr.Username, &usr.PasswordHash, &usr.Role, &usr.IsActive, &usr.CreatedAt, &usr.HasAvatar)
	if err != nil {
		return nil, fmt.Errorf("get user by username: %w", err)
	}
	return &usr, nil
}

// GetByID retrieves a user by ID (including inactive users for admin operations).
func (u *UserStore) GetByID(ctx context.Context, id string) (*User, error) {
	var usr User
	err := u.pool.QueryRow(
		ctx, `SELECT id, username, password_hash, role, is_active, created_at, (avatar IS NOT NULL) FROM users WHERE id = $1`,
		id,
	).Scan(&usr.ID, &usr.Username, &usr.PasswordHash, &usr.Role, &usr.IsActive, &usr.CreatedAt, &usr.HasAvatar)
	if err != nil {
		return nil, fmt.Errorf("get user by id: %w", err)
	}
	return &usr, nil
}

// List returns paginated list of users.
func (u *UserStore) List(ctx context.Context, limit, offset int) ([]User, error) {
	rows, err := u.pool.Query(
		ctx, `SELECT id, username, role, is_active, created_at, (avatar IS NOT NULL) FROM users ORDER BY created_at DESC LIMIT $1 OFFSET $2`,
		limit, offset,
	)
	if err != nil {
		return nil, fmt.Errorf("list users: %w", err)
	}
	defer rows.Close()

	var result []User
	for rows.Next() {
		var usr User
		if err := rows.Scan(&usr.ID, &usr.Username, &usr.Role, &usr.IsActive, &usr.CreatedAt, &usr.HasAvatar); err != nil {
			return nil, fmt.Errorf("scan user row: %w", err)
		}
		result = append(result, usr)
	}
	return result, rows.Err()
}

// CountTotal returns the total number of users.
func (u *UserStore) CountTotal(ctx context.Context) (int64, error) {
	var count int64
	err := u.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count users: %w", err)
	}
	return count, nil
}

// SetPasswordHash updates a user's password hash (for admin reset).
func (u *UserStore) SetPasswordHash(ctx context.Context, userID, newHash string) error {
	_, err := u.pool.Exec(
		ctx, `UPDATE users SET updated_at = now(), password_hash = $2 WHERE id = $1`,
		userID, newHash,
	)
	if err != nil {
		return fmt.Errorf("set password hash: %w", err)
	}
	u.log.Info("password reset for user", "user_id", userID)
	return nil
}

// ToggleActive enables or disables a user account.
func (u *UserStore) ToggleActive(ctx context.Context, userID string, active bool) error {
	_, err := u.pool.Exec(
		ctx, `UPDATE users SET is_active = $2, updated_at = now() WHERE id = $1`,
		userID, active,
	)
	if err != nil {
		return fmt.Errorf("toggle user active: %w", err)
	}
	u.log.Info("user status changed", "user_id", userID, "active", active)
	return nil
}

// UpdateRole changes a user's role.
func (u *UserStore) UpdateRole(ctx context.Context, userID, role string) error {
	switch role {
	case "admin", "user":
	default:
		return fmt.Errorf("invalid role: %q", role)
	}
	_, err := u.pool.Exec(
		ctx, `UPDATE users SET role = $2, updated_at = now() WHERE id = $1`,
		userID, role,
	)
	if err != nil {
		return fmt.Errorf("update user role: %w", err)
	}
	u.log.Info("user role changed", "user_id", userID, "role", role)
	return nil
}

// HasAnyAdmin checks if at least one admin account exists in the database.
func (u *UserStore) HasAnyAdmin(ctx context.Context) (bool, error) {
	var count int64
	err := u.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE role = 'admin' AND is_active = true`).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check admins: %w", err)
	}
	return count > 0, nil
}
