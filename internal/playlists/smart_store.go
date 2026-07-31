package playlists

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/dok/madok-media/internal/playlists/smart"
)

// createSmart inserts a smart playlist (playlists.is_smart=true + smart_playlists row).
func (s *Store) createSmart(ctx context.Context, uid, name string, rulesRaw json.RawMessage) (string, error) {
	var rs smart.RuleSet
	if err := json.Unmarshal(rulesRaw, &rs); err != nil {
		return "", fmt.Errorf("invalid rules: %w", err)
	}
	// Validate the rules compile to SQL before persisting.
	if _, _, err := smart.Build(rs, uid); err != nil {
		return "", err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var id string
	if err := tx.QueryRow(ctx,
		`INSERT INTO playlists (owner_id, name, is_smart) VALUES ($1,$2,true) RETURNING id`, uid, name).Scan(&id); err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO smart_playlists (playlist_id, rules, sort, limit_count) VALUES ($1,$2,$3,$4)`,
		id, rulesRaw, defaultStr(rs.Sort, "title"), rs.Limit); err != nil {
		return "", err
	}
	return id, tx.Commit(ctx)
}

func (s *Store) updateSmartRules(ctx context.Context, plID string, rulesRaw json.RawMessage) error {
	var rs smart.RuleSet
	if err := json.Unmarshal(rulesRaw, &rs); err != nil {
		return fmt.Errorf("invalid rules: %w", err)
	}
	if _, _, err := smart.Build(rs, "00000000-0000-0000-0000-000000000000"); err != nil {
		return err
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE smart_playlists SET rules=$2, sort=$3, limit_count=$4 WHERE playlist_id=$1`,
		plID, rulesRaw, defaultStr(rs.Sort, "title"), rs.Limit)
	return err
}

func (s *Store) smartRules(ctx context.Context, plID string) (smart.RuleSet, error) {
	var raw []byte
	if err := s.pool.QueryRow(ctx, `SELECT rules FROM smart_playlists WHERE playlist_id=$1`, plID).Scan(&raw); err != nil {
		return smart.RuleSet{}, err
	}
	var rs smart.RuleSet
	return rs, json.Unmarshal(raw, &rs)
}

// evaluate runs a rule set for the user and returns ordered tracks.
func (s *Store) evaluate(ctx context.Context, rs smart.RuleSet, uid string) ([]PlaylistTrack, error) {
	sql, args, err := smart.Build(rs, uid)
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return s.trackDetails(ctx, ids)
}

// trackDetails fetches full track rows preserving the given id order.
func (s *Store) trackDetails(ctx context.Context, ids []string) ([]PlaylistTrack, error) {
	if len(ids) == 0 {
		return []PlaylistTrack{}, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.title, t.artist_id, ar.name, t.album_id, al.title, t.duration_seconds,
			COALESCE(t.replaygain_track, t.replay_gain), t.replaygain_album
		FROM unnest($1::uuid[]) WITH ORDINALITY AS u(id, ord)
		JOIN tracks t ON t.id = u.id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		LEFT JOIN albums al ON al.id = t.album_id
		ORDER BY u.ord`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PlaylistTrack{}
	for rows.Next() {
		var t PlaylistTrack
		if err := rows.Scan(&t.ID, &t.Title, &t.ArtistID, &t.ArtistName, &t.AlbumID, &t.AlbumTitle, &t.DurationSeconds,
			&t.ReplayGainTrack, &t.ReplayGainAlbum); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// freeze converts a smart playlist into a regular one, materialising the current result.
func (s *Store) freeze(ctx context.Context, plID, uid string) error {
	rs, err := s.smartRules(ctx, plID)
	if err != nil {
		return err
	}
	tracks, err := s.evaluate(ctx, rs, uid)
	if err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `DELETE FROM playlist_tracks WHERE playlist_id=$1`, plID); err != nil {
		return err
	}
	for i, t := range tracks {
		if _, err := tx.Exec(ctx,
			`INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1,$2,$3)`, plID, t.ID, i); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM smart_playlists WHERE playlist_id=$1`, plID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `UPDATE playlists SET is_smart=false, updated_at=now() WHERE id=$1`, plID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func defaultStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}
