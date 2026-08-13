// Package history implements stage 13: listening-event recording, cross-session
// resume state (audio queue + per-video position), and watched marking.
package history

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Scrobbler receives audio play hooks (implemented by the lastfm service).
type Scrobbler interface {
	NowPlaying(ctx context.Context, userID, trackID string)
	MaybeScrobble(ctx context.Context, userID, trackID string, playedSeconds float64, startedAt time.Time)
}

type Store struct {
	pool      *pgxpool.Pool
	log       *slog.Logger
	scrobbler Scrobbler
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger) *Store {
	return &Store{pool: pool, log: log}
}

// SetScrobbler wires an optional scrobbler (no-op if nil).
func (s *Store) SetScrobbler(sc Scrobbler) { s.scrobbler = sc }

// Completed reports whether played time crosses the 90% threshold (SPEC §13).
func Completed(playedSeconds, durationSeconds float64) bool {
	return durationSeconds > 0 && playedSeconds >= 0.9*durationSeconds
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) startEvent(ctx context.Context, uid, trackID, ctxType, ctxID string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		INSERT INTO listening_events (user_id, track_id, context_type, context_id, played_seconds, completed)
		VALUES ($1, $2, $3, $4, 0, false) RETURNING id`,
		uid, trackID, nullStr(ctxType), nullStr(ctxID)).Scan(&id)
	if err == nil && s.scrobbler != nil {
		// Off the request path: last.fm outages (5s timeout + retry) must not
		// delay playback start.
		go s.scrobbler.NowPlaying(context.WithoutCancel(ctx), uid, trackID)
	}
	return id, err
}

func (s *Store) progressEvent(ctx context.Context, uid, eventID string, played float64) error {
	// listening_events is partitioned by started_at; without a window on the
	// partition key every 5s ping probes the index of every partition. Live
	// events are at most hours old — 7 days is a generous bound.
	_, err := s.pool.Exec(ctx,
		`UPDATE listening_events SET played_seconds=$3
		 WHERE id=$1 AND user_id=$2 AND started_at > now() - interval '7 days'`,
		eventID, uid, played)
	return err
}

func (s *Store) completeEvent(ctx context.Context, uid, eventID string, played float64) error {
	// Determine completion from the track's duration, and capture start time + track for scrobbling.
	var dur *float64
	var trackID string
	var startedAt time.Time
	// Scope the read to the caller's own event — otherwise a guessed event id
	// would scrobble another user's track to the caller's account.
	if err := s.pool.QueryRow(ctx, `
		SELECT t.duration_seconds, le.track_id, le.started_at
		FROM listening_events le JOIN tracks t ON t.id = le.track_id
		WHERE le.id=$1 AND le.user_id=$2 AND le.started_at > now() - interval '7 days'`,
		eventID, uid).Scan(&dur, &trackID, &startedAt); err != nil {
		return err
	}
	completed := false
	if dur != nil {
		completed = Completed(played, *dur)
	}
	_, err := s.pool.Exec(ctx,
		`UPDATE listening_events SET played_seconds=$3, completed=$4
		 WHERE id=$1 AND user_id=$2 AND started_at > now() - interval '7 days'`,
		eventID, uid, played, completed)
	if err == nil && s.scrobbler != nil && trackID != "" {
		// Async for the same reason as NowPlaying: the client is done with the
		// track; a slow last.fm must not block the completion response.
		go s.scrobbler.MaybeScrobble(context.WithoutCancel(ctx), uid, trackID, played, startedAt)
	}
	return err
}

// ── Audio resume ───────────────────────────────────────────────────

type AudioResume struct {
	Queue           json.RawMessage `json:"queue"`
	ActiveIndex     int             `json:"active_index"`
	PositionSeconds float64         `json:"position_seconds"`
}

func (s *Store) getResumeAudio(ctx context.Context, uid string) (*AudioResume, error) {
	var r AudioResume
	var queue []byte
	err := s.pool.QueryRow(ctx,
		`SELECT queue, active_index, position_seconds FROM resume_positions WHERE user_id=$1`, uid).
		Scan(&queue, &r.ActiveIndex, &r.PositionSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return &AudioResume{Queue: json.RawMessage("[]"), ActiveIndex: -1}, nil
	}
	if err != nil {
		// A transient DB error must not masquerade as "no saved queue": the
		// client would happily PUT an empty state over the user's real one.
		return nil, err
	}
	if queue == nil {
		queue = []byte("[]")
	}
	r.Queue = queue
	return &r, nil
}

func (s *Store) putResumeAudio(ctx context.Context, uid string, r AudioResume) error {
	q := r.Queue
	if len(q) == 0 {
		q = json.RawMessage("[]")
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO resume_positions (user_id, queue, active_index, position_seconds, updated_at)
		VALUES ($1, $2, $3, $4, now())
		ON CONFLICT (user_id) DO UPDATE SET
			queue=EXCLUDED.queue, active_index=EXCLUDED.active_index,
			position_seconds=EXCLUDED.position_seconds, updated_at=now()`,
		uid, []byte(q), r.ActiveIndex, r.PositionSeconds)
	return err
}

// ── Video resume ───────────────────────────────────────────────────

func (s *Store) getResumeVideo(ctx context.Context, uid, mtype, mid string) (float64, error) {
	var pos float64
	err := s.pool.QueryRow(ctx,
		`SELECT position_seconds FROM video_resume_positions WHERE user_id=$1 AND media_type=$2 AND media_id=$3`,
		uid, mtype, mid).Scan(&pos)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil // no saved position is not an error
	}
	if err != nil {
		return 0, err
	}
	return pos, nil
}

func (s *Store) putResumeVideo(ctx context.Context, uid, mtype, mid string, pos float64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO video_resume_positions (user_id, media_type, media_id, position_seconds, updated_at)
		VALUES ($1,$2,$3,$4,now())
		ON CONFLICT (user_id, media_type, media_id) DO UPDATE SET
			position_seconds=EXCLUDED.position_seconds, updated_at=now()`,
		uid, mtype, mid, pos)
	return err
}

// deleteResumeVideo removes an item from «Продолжить просмотр»: clears both its
// saved position and watched mark. If the item belongs to a series, the WHOLE
// series subtree is cleared — otherwise the card just reappears pointing at
// another in-progress/next episode and the dismissal looks broken.
func (s *Store) deleteResumeVideo(ctx context.Context, uid, mid string) error {
	ids := []string{mid}
	rows, err := s.pool.Query(ctx, `
		WITH RECURSIVE up AS (
			SELECT c.id, c.parent_id FROM video_container c
			WHERE c.id = (SELECT container_id FROM video_item WHERE id = $1)
			UNION ALL
			SELECT c.id, c.parent_id FROM video_container c JOIN up ON c.id = up.parent_id
		), root AS (SELECT id FROM up WHERE parent_id IS NULL LIMIT 1),
		down AS (
			SELECT id FROM video_container WHERE id = (SELECT id FROM root)
			UNION ALL
			SELECT c.id FROM video_container c JOIN down ON c.parent_id = down.id
		)
		SELECT vi.id FROM video_item vi WHERE vi.container_id IN (SELECT id FROM down)`, mid)
	if err == nil {
		for rows.Next() {
			var id string
			if rows.Scan(&id) == nil {
				ids = append(ids, id)
			}
		}
		rows.Close()
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM video_resume_positions WHERE user_id=$1 AND media_id = ANY($2)`, uid, ids); err != nil {
		return err
	}
	if _, err := s.pool.Exec(ctx,
		`DELETE FROM watched_items WHERE user_id=$1 AND item_id = ANY($2)`, uid, ids); err != nil {
		return err
	}
	return nil
}

func (s *Store) markWatched(ctx context.Context, uid, episodeID string, pos float64) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO watched_episodes (user_id, episode_id, watched_at, position_seconds)
		VALUES ($1,$2,now(),$3)
		ON CONFLICT (user_id, episode_id) DO UPDATE SET watched_at=now(), position_seconds=EXCLUDED.position_seconds`,
		uid, episodeID, pos)
	return err
}

// ── Listening history page + long-track resume ─────────────────────

// HistoryEntry is one listening event with its track denormalized for the UI.
type HistoryEntry struct {
	StartedAt     time.Time `json:"started_at"`
	PlayedSeconds float64   `json:"played_seconds"`
	Completed     bool      `json:"completed"`
	ContextType   *string   `json:"context_type,omitempty"`
	TrackID       string    `json:"track_id"`
	Title         string    `json:"title"`
	ArtistID      *string   `json:"artist_id,omitempty"`
	ArtistName    *string   `json:"artist_name,omitempty"`
	AlbumID       *string   `json:"album_id,omitempty"`
	Duration      *float64  `json:"duration_seconds,omitempty"`
}

func (s *Store) listHistory(ctx context.Context, uid string, limit, offset int) ([]HistoryEntry, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT le.started_at, le.played_seconds, le.completed, le.context_type,
		       t.id, t.title, t.artist_id, ar.name, t.album_id, t.duration_seconds
		FROM listening_events le
		JOIN tracks t ON t.id = le.track_id
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE le.user_id = $1 AND le.played_seconds >= 10
		ORDER BY le.started_at DESC
		LIMIT $2 OFFSET $3`, uid, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HistoryEntry{}
	for rows.Next() {
		var e HistoryEntry
		if err := rows.Scan(&e.StartedAt, &e.PlayedSeconds, &e.Completed, &e.ContextType,
			&e.TrackID, &e.Title, &e.ArtistID, &e.ArtistName, &e.AlbumID, &e.Duration); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// lastPosition returns where the user left off in a track: the newest
// non-completed event with meaningful progress. Used to auto-resume long
// tracks (audiobooks / podcasts); returns 0 when there is nothing to resume.
func (s *Store) lastPosition(ctx context.Context, uid, trackID string) (float64, error) {
	var pos float64
	// Только НЕзавершённое прослушивание с осмысленным прогрессом: иначе
	// дослушанная до конца аудиокнига (completed, played≈duration) отдавала
	// позицию у самого конца → плеер стартовал с конца и мгновенно скипал.
	err := s.pool.QueryRow(ctx, `
		SELECT played_seconds FROM listening_events
		WHERE user_id = $1 AND track_id = $2 AND started_at > now() - interval '180 days'
		  AND completed = false AND played_seconds > 5
		ORDER BY started_at DESC LIMIT 1`, uid, trackID).Scan(&pos)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return pos, nil
}
