package catalog

// Duplicate-file tooling: tracks whose content hash (hash_head, first 1 MB)
// matches are byte-identical copies in different folders. The cleanup keeps the
// best copy per group (highest bitrate, then earliest) and SOFT-deletes the
// rest — files on disk are never touched, history keeps its rows (FK intact),
// and favorites/dislikes/playlist memberships are re-pointed to the keeper
// first so nobody loses likes or playlist entries.

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type DupTrack struct {
	ID        string    `json:"id"`
	Path      string    `json:"path"`
	Title     string    `json:"title"`
	Artist    *string   `json:"artist"`
	Bitrate   *int      `json:"bitrate"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

type DupGroup struct {
	Hash   string     `json:"hash"`
	Tracks []DupTrack `json:"tracks"`
}

// dupSummary is computed entirely in SQL: with tens of thousands of duplicates
// the client must not receive (or reduce over) the whole list just to render
// the header numbers.
type dupSummary struct {
	Groups      int   `json:"total_groups"`
	ExtraTracks int   `json:"extra_tracks"`
	ExtraBytes  int64 `json:"extra_bytes"`
}

func (s *Store) duplicateSummary(ctx context.Context) (dupSummary, error) {
	var sum dupSummary
	err := s.pool.QueryRow(ctx, `
		SELECT count(*)::int,
		       COALESCE(sum(cnt - 1), 0)::int,
		       COALESCE(sum(total_size - keeper_size), 0)::bigint
		FROM (
			SELECT count(*) AS cnt, sum(size) AS total_size,
			       (array_agg(size ORDER BY bitrate DESC NULLS LAST, created_at, id))[1] AS keeper_size
			FROM tracks
			WHERE deleted_at IS NULL AND hash_head IS NOT NULL
			GROUP BY hash_head HAVING count(*) > 1
		) g`).Scan(&sum.Groups, &sum.ExtraTracks, &sum.ExtraBytes)
	return sum, err
}

// listDuplicateGroups returns one page of duplicate groups (biggest first).
func (s *Store) listDuplicateGroups(ctx context.Context, limit, offset int) ([]DupGroup, error) {
	rows, err := s.pool.Query(ctx, `
		WITH page AS (
			SELECT hash_head FROM tracks
			WHERE deleted_at IS NULL AND hash_head IS NOT NULL
			GROUP BY hash_head HAVING count(*) > 1
			ORDER BY count(*) DESC, hash_head
			LIMIT $1 OFFSET $2
		)
		SELECT encode(t.hash_head, 'hex'), t.id, t.path, t.title, ar.name, t.bitrate, t.size, t.created_at
		FROM tracks t
		JOIN page p ON p.hash_head = t.hash_head
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE t.deleted_at IS NULL
		ORDER BY t.hash_head, t.bitrate DESC NULLS LAST, t.created_at, t.id`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var groups []DupGroup
	idx := map[string]int{}
	for rows.Next() {
		var h string
		var t DupTrack
		if err := rows.Scan(&h, &t.ID, &t.Path, &t.Title, &t.Artist, &t.Bitrate, &t.SizeBytes, &t.CreatedAt); err != nil {
			return nil, err
		}
		i, ok := idx[h]
		if !ok {
			i = len(groups)
			idx[h] = i
			groups = append(groups, DupGroup{Hash: h})
		}
		groups[i].Tracks = append(groups[i].Tracks, t)
	}
	return groups, rows.Err()
}

// adminDuplicates lists groups of byte-identical tracks, paged, plus totals.
func (s *Store) adminDuplicates(w http.ResponseWriter, r *http.Request) {
	limit := atoiOr(r.URL.Query().Get("limit"), 50)
	if limit < 1 || limit > 200 {
		limit = 50
	}
	offset := atoiOr(r.URL.Query().Get("offset"), 0)
	if offset < 0 {
		offset = 0
	}
	sum, err := s.duplicateSummary(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	groups := []DupGroup{}
	if sum.Groups > 0 && offset < sum.Groups {
		if groups, err = s.listDuplicateGroups(r.Context(), limit, offset); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"data":         groups,
		"total_groups": sum.Groups,
		"extra_tracks": sum.ExtraTracks,
		"extra_bytes":  sum.ExtraBytes,
	})
}

// CleanupDuplicates soft-deletes every duplicate except each group's keeper,
// re-pointing user data first. Empty hashes = all groups. Reused by the HTTP
// handler (per-group action) and the maintenance job queue (bulk cleanup).
//
// Everything is set-based: one temp mapping (duplicate → keeper) plus a fixed
// number of bulk statements, regardless of how many duplicates there are. The
// previous per-row loop issued 7 statements per duplicate and blew straight
// through request/statement deadlines on libraries with tens of thousands of
// copies. Playlist memberships are deleted BEFORE the keeper is inserted:
// playlist_tracks has UNIQUE(playlist_id, position), so inserting the keeper
// at the duplicate's position while the duplicate row still exists would
// conflict and be silently dropped by ON CONFLICT DO NOTHING.
func (s *Store) CleanupDuplicates(ctx context.Context, hashes []string) (cleaned, removed int, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// NULL hashes = every group; otherwise only the listed ones (hex-encoded).
	var hs interface{}
	if len(hashes) > 0 {
		hs = hashes
	}
	if _, err = tx.Exec(ctx, `
		CREATE TEMP TABLE dup_map ON COMMIT DROP AS
		SELECT id AS dup, keeper FROM (
			SELECT id,
			       first_value(id) OVER w AS keeper,
			       row_number()    OVER w AS rn
			FROM tracks
			WHERE deleted_at IS NULL AND hash_head IS NOT NULL
			  AND ($1::text[] IS NULL OR encode(hash_head, 'hex') = ANY($1))
			WINDOW w AS (PARTITION BY hash_head ORDER BY bitrate DESC NULLS LAST, created_at, id)
		) x WHERE rn > 1`, hs); err != nil {
		return 0, 0, err
	}
	if err = tx.QueryRow(ctx,
		`SELECT count(DISTINCT keeper)::int, count(*)::int FROM dup_map`).Scan(&cleaned, &removed); err != nil {
		return 0, 0, err
	}
	if removed == 0 {
		return 0, 0, tx.Commit(ctx)
	}

	steps := []string{
		`INSERT INTO favorites (user_id, track_id, created_at)
			SELECT f.user_id, m.keeper, min(f.created_at)
			FROM favorites f JOIN dup_map m ON m.dup = f.track_id
			GROUP BY f.user_id, m.keeper
			ON CONFLICT (user_id, track_id) DO NOTHING`,
		`DELETE FROM favorites f USING dup_map m WHERE f.track_id = m.dup`,
		`INSERT INTO dislikes (user_id, track_id, created_at)
			SELECT d.user_id, m.keeper, min(d.created_at)
			FROM dislikes d JOIN dup_map m ON m.dup = d.track_id
			GROUP BY d.user_id, m.keeper
			ON CONFLICT (user_id, track_id) DO NOTHING`,
		`DELETE FROM dislikes d USING dup_map m WHERE d.track_id = m.dup`,
		`CREATE TEMP TABLE pt_moves ON COMMIT DROP AS
			SELECT pt.playlist_id, m.keeper AS track_id, min(pt.position) AS position
			FROM playlist_tracks pt JOIN dup_map m ON m.dup = pt.track_id
			GROUP BY pt.playlist_id, m.keeper`,
		`DELETE FROM playlist_tracks pt USING dup_map m WHERE pt.track_id = m.dup`,
		`INSERT INTO playlist_tracks (playlist_id, track_id, position)
			SELECT playlist_id, track_id, position FROM pt_moves
			ON CONFLICT DO NOTHING`,
		`UPDATE tracks SET deleted_at = now(), updated_at = now()
			FROM dup_map m WHERE tracks.id = m.dup`,
	}
	for _, sql := range steps {
		if _, err = tx.Exec(ctx, sql); err != nil {
			return 0, 0, err
		}
	}
	return cleaned, removed, tx.Commit(ctx)
}

// adminDuplicatesCleanup — synchronous per-group cleanup ({"hashes": [...]}).
// Bulk "clean everything" goes through the job queue instead (kind=dedupe).
func (s *Store) adminDuplicatesCleanup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hashes []string `json:"hashes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // empty body = clean all groups

	cleaned, removed, err := s.CleanupDuplicates(r.Context(), req.Hashes)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"groups_cleaned": cleaned, "tracks_removed": removed})
}
