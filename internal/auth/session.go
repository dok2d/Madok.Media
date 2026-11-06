package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"log/slog"
	"time"

	"crypto/sha256"
	"encoding/hex"
	"github.com/jackc/pgx/v5/pgxpool"
)

// SessionStore handles session CRUD operations.
type SessionStore struct {
	pool *pgxpool.Pool
	log  *slog.Logger
	ttl  time.Duration
}

// NewSessionStore creates a new session store.
func NewSessionStore(pool *pgxpool.Pool, log *slog.Logger, ttl time.Duration) *SessionStore {
	if ttl <= 0 {
		ttl = 30 * 24 * time.Hour // default: 30 days
	}
	return &SessionStore{pool: pool, log: log, ttl: ttl}
}

// hashToken derives the DB key from the raw cookie token. Storing the hash (not
// the token itself) means a leaked sessions table / backup / query log can't be
// replayed as a live session — the raw token exists only in the user's cookie.
func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// generateToken creates a cryptographically secure random token (32 bytes → base64url).
func generateToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("generate random token: %w", err)
	}
	return base64.URLEncoding.EncodeToString(b), nil
}

// Create creates a new session for the given user and returns its ID (token).
func (s *SessionStore) Create(ctx context.Context, userID string, userAgent, ipAddr string) (string, error) {
	token, err := generateToken()
	if err != nil {
		return "", err
	}

	expiresAt := time.Now().Add(s.ttl)

	query := `INSERT INTO sessions (id, user_id, expires_at, last_seen_at, user_agent, ip) VALUES ($1, $2, $3, $4, $5, $6)`

	_, err = s.pool.Exec(
		ctx, query,
		hashToken(token), userID, expiresAt, time.Now(), userAgent, []byte(ipAddr),
	)
	if err != nil {
		return "", fmt.Errorf("create session: %w", err)
	}

	s.log.Info("session created", "user_id", userID, "expires_at", expiresAt.Format(time.RFC3339))
	return token, nil
}

// Get retrieves a session by its token. Returns an error if not found or expired.
func (s *SessionStore) Get(ctx context.Context, token string) (*Session, error) {
	var sess Session
	h := hashToken(token)
	err := s.pool.QueryRow(
		ctx,
		`SELECT id, user_id, expires_at, created_at, last_seen_at FROM sessions WHERE id = $1`,
		h,
	).Scan(&sess.ID, &sess.UserID, &sess.ExpiresAt, &sess.CreatedAt, &sess.LastSeen)
	if err != nil {
		return nil, fmt.Errorf("get session: %w", err)
	}

	if time.Until(sess.ExpiresAt) <= 0 {
		return nil, fmt.Errorf("session expired")
	}

	// Throttled: every authenticated request hits Get; an unconditional write
	// generated WAL on every GET. One touch per minute is plenty for "last seen".
	_, _ = s.pool.Exec(ctx,
		`UPDATE sessions SET last_seen_at = now() WHERE id = $1 AND last_seen_at < now() - interval '60 seconds'`,
		h)

	return &sess, nil
}

// Delete removes a session from the database.
func (s *SessionStore) Delete(ctx context.Context, token string) error {
	result, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE id = $1`, hashToken(token))
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	if result.RowsAffected() == 0 {
		return fmt.Errorf("session not found")
	}
	s.log.Info("session deleted")
	return nil
}

// DeleteByUser revokes every session of a user — after a password reset or a
// deactivation the old cookies/bearer tokens must stop working at once.
func (s *SessionStore) DeleteByUser(ctx context.Context, userID string) (int64, error) {
	result, err := s.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID)
	if err != nil {
		return 0, fmt.Errorf("delete user sessions: %w", err)
	}
	if n := result.RowsAffected(); n > 0 {
		s.log.Info("user sessions revoked", "user_id", userID, "count", n)
		return n, nil
	}
	return 0, nil
}

// CleanupExpired deletes all sessions that have passed their expiration time.
func (s *SessionStore) CleanupExpired(ctx context.Context) (int64, error) {
	result, err := s.pool.Exec(
		ctx,
		`DELETE FROM sessions WHERE expires_at < now()`,
	)
	if err != nil {
		return 0, fmt.Errorf("cleanup expired sessions: %w", err)
	}
	deleted := result.RowsAffected()
	if deleted > 0 {
		s.log.Info("cleaned up expired sessions", "count", deleted)
	}
	return deleted, nil
}
