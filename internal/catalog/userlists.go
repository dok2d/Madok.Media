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
	// total должен фильтровать deleted_at так же, как страница — иначе после
	// soft-delete/дедупликации трека счётчик больше числа реальных строк, и
	// бесконечный скролл запрашивает фантомные страницы (вечный спиннер).
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM favorites f JOIN tracks t ON t.id = f.track_id
		 WHERE f.user_id=$1 AND t.deleted_at IS NULL`, uid).Scan(&total); err != nil {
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
	for i := range out {
		out[i].Favorite = true // избранное: все треки лайкнуты по определению
	}
	// «Избранное» играют как плейлист — ленивый ReplayGain и здесь.
	s.enqueueMissingGain(out)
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

// ── Artist / album likes ───────────────────────────────────────────
// Same shape as track favorites: EXISTS check, idempotent add, delete.

func (s *Store) listFavoriteArtists(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT ar.id, ar.name, ar.sort_name, ar.bio, ar.created_at, ar.has_image,
			COALESCE(
				(SELECT al.id FROM albums al WHERE al.artist_id = ar.id ORDER BY al.year DESC NULLS LAST, al.created_at DESC LIMIT 1),
				(SELECT aa.album_id FROM album_artists aa WHERE aa.artist_id = ar.id LIMIT 1)
			)
		FROM artists ar JOIN favorite_artists f ON f.artist_id = ar.id AND f.user_id = $1
		ORDER BY f.created_at DESC`, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []Artist{}
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt, &a.HasImage, &a.CoverAlbumID); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, a)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) listFavoriteAlbums(w http.ResponseWriter, r *http.Request) {
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			`+albumArtistsAgg+`
		FROM albums al
		LEFT JOIN artists ar ON ar.id = al.artist_id
		JOIN favorite_albums f ON f.album_id = al.id AND f.user_id = $1
		ORDER BY f.created_at DESC`, uid)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, err := scanAlbums(rows)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

// entityFavorite makes the check/add/remove trio for one liked-entity table.
func (s *Store) entityFavorite(table, column string) (check, add, remove http.HandlerFunc) {
	check = func(w http.ResponseWriter, r *http.Request) {
		var liked bool
		if err := s.pool.QueryRow(r.Context(),
			`SELECT EXISTS(SELECT 1 FROM `+table+` WHERE user_id=$1 AND `+column+`=$2)`,
			userID(r), chi.URLParam(r, "id")).Scan(&liked); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"liked": liked})
	}
	add = func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.pool.Exec(r.Context(),
			`INSERT INTO `+table+` (user_id, `+column+`) VALUES ($1,$2) ON CONFLICT DO NOTHING`,
			userID(r), chi.URLParam(r, "id")); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid_id", "could not add favorite")
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "added"})
	}
	remove = func(w http.ResponseWriter, r *http.Request) {
		if _, err := s.pool.Exec(r.Context(),
			`DELETE FROM `+table+` WHERE user_id=$1 AND `+column+`=$2`,
			userID(r), chi.URLParam(r, "id")); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "removed"})
	}
	return
}

func (s *Store) listDislikes(w http.ResponseWriter, r *http.Request) {
	p := parseList(r, trackSort, "title")
	uid := userID(r)
	ctx := r.Context()

	var total int64
	if err := s.pool.QueryRow(ctx,
		`SELECT count(*) FROM dislikes d JOIN tracks t ON t.id = d.track_id
		 WHERE d.user_id=$1 AND t.deleted_at IS NULL`, uid).Scan(&total); err != nil {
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
