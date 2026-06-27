package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// InviteDefaultTTL is the default time-to-live for invite links.
const InviteDefaultTTL = 48 * time.Hour // SPEC §7: 2 days

// InviteStore handles invite link operations in the database.
type InviteStore struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	ttl  time.Duration
}

// NewInviteStore creates a new invite store.
func NewInviteStore(pool *pgxpool.Pool, log *slog.Logger, ttl time.Duration) *InviteStore {
	if ttl <= 0 {
		ttl = InviteDefaultTTL
	}
	return &InviteStore{pool: pool, log: log, ttl: ttl}
}

// generateCode creates a random invite code (24 bytes → base64url).
func generateCode() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate invite code: %w", err)
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// Create generates a new invite code valid until now()+ttl.
func (i *InviteStore) Create(ctx context.Context, createdBy string) (*Invite, error) {
	code, err := generateCode()
	if err != nil {
		return nil, err
	}

	expiresAt := time.Now().Add(i.ttl)

	var id string
	query := `INSERT INTO invites (code, created_by, expires_at) VALUES ($1, $2, $3) RETURNING id`
	err = i.pool.QueryRow(ctx, query, code, createdBy, expiresAt).Scan(&id)
	if err != nil {
		return nil, fmt.Errorf("create invite: %w", err)
	}

	i.log.Info("invite created", "id", id, "expires_at", expiresAt.Format(time.RFC3339))

	return &Invite{
		ID:        id,
		Code:      code,
		CreatedBy: createdBy,
		CreatedAt: time.Now(),
		ExpiresAt: expiresAt,
		Status:    "active",
	}, nil
}

// GetByCode retrieves an invite by its code and validates it's still active.
func (i *InviteStore) GetByCode(ctx context.Context, code string) (*Invite, error) {
	var inv Invite
	err := i.pool.QueryRow(
		ctx,
		`SELECT id, code, created_by, created_at, expires_at, used_by, used_at FROM invites WHERE code = $1`,
		code,
	).Scan(&inv.ID, &inv.Code, &inv.CreatedBy, &inv.CreatedAt, &inv.ExpiresAt, &inv.UsedBy, &inv.UsedAt)
	if err != nil {
		return nil, fmt.Errorf("get invite: %w", err)
	}

	now := time.Now()
	switch {
	case inv.UsedBy != nil && inv.UsedAt != nil:
		inv.Status = "used"
	case now.After(inv.ExpiresAt):
		inv.Status = "expired"
	default:
		inv.Status = "active"
	}

	return &inv, nil
}

// Use marks the invite as used by linking user_id to it.
func (i *InviteStore) Use(ctx context.Context, code, userID string) error {
	result, err := i.pool.Exec(
		ctx,
		`UPDATE invites SET used_by = $2, used_at = now() WHERE code = $1 AND used_by IS NULL AND used_at IS NULL`,
		code, userID,
	)
	if err != nil {
		return fmt.Errorf("use invite: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("invite not found or already used")
	}
	i.log.Info("invite used", "code", code[:8]+"...", "user_id", userID)
	return nil
}

// List returns invites filtered by status ("all", "active", "used", "expired").
func (i *InviteStore) List(ctx context.Context, status string, limit, offset int) ([]Invite, error) {
	var query string
	switch status {
	case "active":
		query = `SELECT id, code, created_by, created_at, expires_at, used_by, used_at FROM invites WHERE used_by IS NULL AND expires_at > now() ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	case "used":
		query = `SELECT id, code, created_by, created_at, expires_at, used_by, used_at FROM invites WHERE used_by IS NOT NULL ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	case "expired":
		query = `SELECT id, code, created_by, created_at, expires_at, used_by, used_at FROM invites WHERE used_by IS NULL AND expires_at < now() ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	default:
		query = `SELECT id, code, created_by, created_at, expires_at, used_by, used_at FROM invites ORDER BY created_at DESC LIMIT $1 OFFSET $2`
	}

	rows, err := i.pool.Query(ctx, query, limit, offset)
	if err != nil {
		return nil, fmt.Errorf("list invites: %w", err)
	}
	defer rows.Close()

	var result []Invite
	for rows.Next() {
		var inv Invite
		err := rows.Scan(&inv.ID, &inv.Code, &inv.CreatedBy, &inv.CreatedAt, &inv.ExpiresAt, &inv.UsedBy, &inv.UsedAt)
		if err != nil {
			return nil, fmt.Errorf("scan invite row: %w", err)
		}

		now := time.Now()
		switch {
		case inv.UsedBy != nil && inv.UsedAt != nil:
			inv.Status = "used"
		case now.After(inv.ExpiresAt):
			inv.Status = "expired"
		default:
			inv.Status = "active"
		}

		result = append(result, inv)
	}
	return result, rows.Err()
}

// Revoke deletes an invite by ID (only if it hasn't been used yet).
func (i *InviteStore) Revoke(ctx context.Context, id string) error {
	result, err := i.pool.Exec(
		ctx,
		`DELETE FROM invites WHERE id = $1 AND used_by IS NULL`,
		id,
	)
	if err != nil {
		return fmt.Errorf("revoke invite: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("invite not found or already used")
	}
	i.log.Info("invite revoked", "id", id)
	return nil
}
