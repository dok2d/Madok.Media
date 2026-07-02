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

func (s *Store) listDuplicateGroups(ctx context.Context) ([]DupGroup, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT encode(t.hash_head, 'hex'), t.id, t.path, t.title, ar.name, t.bitrate, t.size, t.created_at
		FROM tracks t
		LEFT JOIN artists ar ON ar.id = t.artist_id
		WHERE t.deleted_at IS NULL AND t.hash_head IS NOT NULL AND t.hash_head IN (
			SELECT hash_head FROM tracks
			WHERE deleted_at IS NULL AND hash_head IS NOT NULL
			GROUP BY hash_head HAVING count(*) > 1
		)
		ORDER BY t.hash_head, t.bitrate DESC NULLS LAST, t.created_at`)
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

// adminDuplicates lists groups of byte-identical tracks.
func (s *Store) adminDuplicates(w http.ResponseWriter, r *http.Request) {
	groups, err := s.listDuplicateGroups(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if groups == nil {
		groups = []DupGroup{}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": groups})
}

// adminDuplicatesCleanup soft-deletes every duplicate except the group keeper,
// re-pointing user data first. Body: {"hashes": [...]} to clean selected groups,
// empty/omitted = all groups.
func (s *Store) adminDuplicatesCleanup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hashes []string `json:"hashes"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req) // empty body = clean all groups

	groups, err := s.listDuplicateGroups(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	want := map[string]bool{}
	for _, h := range req.Hashes {
		want[h] = true
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	cleaned, removed := 0, 0
	for _, g := range groups {
		if len(want) > 0 && !want[g.Hash] {
			continue
		}
		if len(g.Tracks) < 2 {
			continue
		}
		keep := g.Tracks[0].ID // list is ordered: best bitrate, then earliest
		for _, dup := range g.Tracks[1:] {
			// Re-point user data to the keeper before hiding the duplicate.
			if _, err := tx.Exec(ctx, `INSERT INTO favorites (user_id, track_id, created_at)
				SELECT user_id, $2, created_at FROM favorites WHERE track_id = $1
				ON CONFLICT (user_id, track_id) DO NOTHING`, dup.ID, keep); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if _, err := tx.Exec(ctx, `DELETE FROM favorites WHERE track_id = $1`, dup.ID); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if _, err := tx.Exec(ctx, `INSERT INTO dislikes (user_id, track_id, created_at)
				SELECT user_id, $2, created_at FROM dislikes WHERE track_id = $1
				ON CONFLICT (user_id, track_id) DO NOTHING`, dup.ID, keep); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if _, err := tx.Exec(ctx, `DELETE FROM dislikes WHERE track_id = $1`, dup.ID); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			// Playlist membership: move unless the keeper is already in the list.
			if _, err := tx.Exec(ctx, `INSERT INTO playlist_tracks (playlist_id, track_id, position)
				SELECT pt.playlist_id, $2, pt.position FROM playlist_tracks pt
				WHERE pt.track_id = $1
				  AND NOT EXISTS (SELECT 1 FROM playlist_tracks x WHERE x.playlist_id = pt.playlist_id AND x.track_id = $2)
				ON CONFLICT DO NOTHING`, dup.ID, keep); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if _, err := tx.Exec(ctx, `DELETE FROM playlist_tracks WHERE track_id = $1`, dup.ID); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			if _, err := tx.Exec(ctx,
				`UPDATE tracks SET deleted_at = now(), updated_at = now() WHERE id = $1`, dup.ID); err != nil {
				writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
				return
			}
			removed++
		}
		cleaned++
	}
	if err := tx.Commit(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"groups_cleaned": cleaned, "tracks_removed": removed})
}
