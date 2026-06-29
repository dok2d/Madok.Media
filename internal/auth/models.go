package auth

import (
	"context"
	"time"
)

// ContextKey is a custom type to avoid collisions.
type ContextKey string

const (
	UserContextKey    ContextKey = "user.id"
	UserObjContextKey ContextKey = "user.obj"
)

// User represents a user row returned from the database.
type User struct {
	ID           string    `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"` // not exposed in JSON responses
	Role         string    `json:"role"`
	IsActive     bool      `json:"is_active"`
	CreatedAt    time.Time `json:"created_at"`
	HasAvatar    bool      `json:"has_avatar"`
}

// Session represents a session row in the database.
type Session struct {
	ID        string    `json:"-"`
	UserID    string    `json:"user_id"`
	ExpiresAt time.Time `json:"expires_at"`
	CreatedAt time.Time `json:"created_at"`
	LastSeen  time.Time `json:"last_seen_at"`
	UserAgent string    `json:"-"`
	IP        string    `json:"-"`
}

// Invite holds an invite link record.
type Invite struct {
	ID        string     `json:"id"`
	Code      string     `json:"code"`
	CreatedBy string     `json:"created_by"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedBy    *string    `json:"used_by,omitempty"`
	UsedAt    *time.Time `json:"used_at,omitempty"`
	Status    string     `json:"status"` // "active", "used", "expired"
}

// UserSettings represents user preferences.
type UserSettings struct {
	UserID            string                 `json:"user_id"`
	Theme             string                 `json:"theme"`
	AudioLangPriority []string               `json:"audio_lang_priority"`
	EQProfile         map[string]interface{} `json:"equalizer_profile,omitempty"`
	PlaybackMode      string                 `json:"playback_mode"`
	CrossfadeSeconds  float32                `json:"crossfade_seconds"`
	VolumeExtended    map[string]interface{} `json:"volume_extended,omitempty"`
}

// DefaultUserSettings returns settings with default values.
func DefaultUserSettings(userID string) UserSettings {
	return UserSettings{
		UserID:            userID,
		Theme:             "system",
		AudioLangPriority: []string{"en"},
		PlaybackMode:      "gapless",
		CrossfadeSeconds:  3.0,
	}
}

// WithUser adds a user ID to the context.
func WithUser(ctx context.Context, userID string) context.Context {
	return context.WithValue(ctx, UserContextKey, userID)
}

// UserFromContext extracts the user ID from the context.
func UserFromContext(ctx context.Context) (string, bool) {
	v := ctx.Value(UserContextKey)
	if v == nil {
		return "", false
	}
	id, ok := v.(string)
	return id, ok
}

// WithUserObj stores the full authenticated user in the context.
func WithUserObj(ctx context.Context, u *User) context.Context {
	return context.WithValue(ctx, UserObjContextKey, u)
}

// UserObjFromContext extracts the full authenticated user from the context.
func UserObjFromContext(ctx context.Context) (*User, bool) {
	v := ctx.Value(UserObjContextKey)
	if v == nil {
		return nil, false
	}
	u, ok := v.(*User)
	return u, ok
}
