package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"
)

// SettingsStore handles user_settings CRUD operations.
type SettingsStore struct {
	pool *pgxpool.Pool
	log  *slog.Logger
}

// NewSettingsStore creates a new settings store from a pool.
func NewSettingsStore(pool *pgxpool.Pool, log *slog.Logger) *SettingsStore {
	return &SettingsStore{pool: pool, log: log}
}

// Pool returns the underlying connection pool for Handler transactions.
func (s *SettingsStore) Pool() *pgxpool.Pool { return s.pool }

// EnsureDefaults inserts a default settings row for the user if none exists.
// This makes the settings endpoints robust for users created before this
// table was populated and satisfies "first access creates defaults".
func (s *SettingsStore) EnsureDefaults(ctx context.Context, userID string) error {
	_, err := s.pool.Exec(ctx,
		`INSERT INTO user_settings (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`,
		userID,
	)
	if err != nil {
		return fmt.Errorf("ensure default settings: %w", err)
	}
	return nil
}

// Get retrieves settings for a user; returns defaults if no record exists.
func (s *SettingsStore) Get(ctx context.Context, userID string) (*UserSettings, error) {
	settings := DefaultUserSettings(userID)

	err := s.pool.QueryRow(
		ctx, `SELECT theme, audio_lang_priority, equalizer_profile, playback_mode, crossfade_seconds, volume_extended FROM user_settings WHERE user_id = $1`,
		userID,
	).Scan(&settings.Theme, &settings.AudioLangPriority, &settings.EQProfile, &settings.PlaybackMode, &settings.CrossfadeSeconds, &settings.VolumeExtended)
	if err != nil {
		s.log.Debug("no settings found for user", "user_id", userID)
		return &settings, nil
	}

	return &settings, nil
}

type SettingsPatch struct {
	Theme             *string            `json:"theme,omitempty"`
	AudioLangPriority []string           `json:"audio_lang_priority,omitempty"`
	EQProfile         map[string]float64 `json:"equalizer_profile,omitempty"`
	PlaybackMode      *string            `json:"playback_mode,omitempty"`
	CrossfadeSeconds  *float32           `json:"crossfade_seconds,omitempty"`
	VolumeExtended    map[string]any     `json:"volume_extended,omitempty"`
}

func (s *SettingsStore) Update(ctx context.Context, userID string, patch SettingsPatch) (*UserSettings, error) {
	var setClauses []string
	var args []interface{}
	argIdx := 1

	if v := patch.Theme; v != nil {
		setClauses = append(setClauses, fmt.Sprintf("theme = $%d", argIdx))
		args = append(args, *v)
		argIdx++
	}
	if len(patch.AudioLangPriority) > 0 {
		setClauses = append(setClauses, fmt.Sprintf("audio_lang_priority = $%d", argIdx))
		args = append(args, patch.AudioLangPriority)
		argIdx++
	}
	if v := patch.PlaybackMode; v != nil {
		setClauses = append(setClauses, fmt.Sprintf("playback_mode = $%d", argIdx))
		args = append(args, *v)
		argIdx++
	}
	if v := patch.CrossfadeSeconds; v != nil {
		setClauses = append(setClauses, fmt.Sprintf("crossfade_seconds = $%d", argIdx))
		args = append(args, *v)
		argIdx++
	}
	if len(patch.EQProfile) > 0 {
		b, _ := json.Marshal(patch.EQProfile)
		setClauses = append(setClauses, fmt.Sprintf("equalizer_profile = $%d", argIdx))
		args = append(args, b)
		argIdx++
	}
	if len(patch.VolumeExtended) > 0 {
		b, _ := json.Marshal(patch.VolumeExtended)
		setClauses = append(setClauses, fmt.Sprintf("volume_extended = $%d", argIdx))
		args = append(args, b)
		argIdx++
	}

	// Make sure a row exists so the UPDATE ... RETURNING below always matches.
	if err := s.EnsureDefaults(ctx, userID); err != nil {
		return nil, err
	}

	if len(setClauses) == 0 {
		return s.Get(ctx, userID)
	}

	query := fmt.Sprintf(`UPDATE user_settings SET %s WHERE user_id = $%d RETURNING theme, audio_lang_priority, equalizer_profile, playback_mode, crossfade_seconds, volume_extended`,
		joinStrings(setClauses, ", "), argIdx)
	args = append(args, userID)

	var settings UserSettings
	err := s.pool.QueryRow(ctx, query, args...).Scan(
		&settings.Theme, &settings.AudioLangPriority, &settings.EQProfile,
		&settings.PlaybackMode, &settings.CrossfadeSeconds, &settings.VolumeExtended,
	)
	if err != nil {
		return nil, fmt.Errorf("update user settings: %w", err)
	}

	settings.UserID = userID
	s.log.Info("user settings updated", "user_id", userID)
	return &settings, nil
}

func joinStrings(parts []string, sep string) string {
	result := ""
	for i, p := range parts {
		if i > 0 {
			result += sep
		}
		result += p
	}
	return result
}
