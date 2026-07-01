package catalog

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Store) listFavorites(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, trackSort, "title")
	uid := userID(r)
	ctx := r.Context()

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM favorites WHERE user_id=$1`, uid).Scan(&total); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	rows, err := s.pool.Query(ctx, trackSelect+`
		JOIN favorites f ON f.track_id = t.id AND f.user_id = $1
		WHERE t.deleted_at IS NULL
		ORDER BY f.created_at DESC LIMIT $2 OFFSET $3`, uid, p.limit, p.offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanTracks(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

// checkFavorite reports whether one track is favorited — the player asks this
// on every track change, so it must be a single PK lookup, not a list fetch.
func (s *Store) checkFavorite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	var liked bool
	if err := s.pool.QueryRow(r.Context(),
		`SELECT EXISTS(SELECT 1 FROM favorites WHERE user_id=$1 AND track_id=$2)`, uid, id).Scan(&liked); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"liked": liked})
}

func (s *Store) addFavorite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	_, err := s.pool.Exec(r.Context(),
		`INSERT INTO favorites (user_id, track_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, uid, id)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_track", "could not add favorite (track may not exist)")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "added"})
}

func (s *Store) removeFavorite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM favorites WHERE user_id=$1 AND track_id=$2`, uid, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}

func (s *Store) listDislikes(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, trackSort, "title")
	uid := userID(r)
	ctx := r.Context()

	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM dislikes WHERE user_id=$1`, uid).Scan(&total); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	rows, err := s.pool.Query(ctx, trackSelect+`
		JOIN dislikes d ON d.track_id = t.id AND d.user_id = $1
		WHERE t.deleted_at IS NULL
		ORDER BY d.created_at DESC LIMIT $2 OFFSET $3`, uid, p.limit, p.offset)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanTracks(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, listResponse(out, total, p))
}

// addDislike marks a track disliked AND removes it from favorites, atomically.
func (s *Store) addDislike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	ctx := r.Context()

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	if _, err := tx.Exec(ctx, `INSERT INTO dislikes (user_id, track_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, uid, id); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_track", "could not dislike (track may not exist)")
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM favorites WHERE user_id=$1 AND track_id=$2`, uid, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "disliked"})
}

func (s *Store) removeDislike(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	uid := userID(r)
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM dislikes WHERE user_id=$1 AND track_id=$2`, uid, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
}
