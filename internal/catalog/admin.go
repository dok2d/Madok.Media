package catalog

import (
	"context"
	"encoding/json"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
)

// AdminRoutes registers admin-only catalog editing/deletion endpoints. The caller
// wraps them with RequireAuth + RequireAdmin.
func (s *Store) AdminRoutes(r chi.Router) {
	r.Post("/api/v1/admin/franchises", s.adminCreateFranchise)
	r.Post("/api/v1/admin/franchises/unassign", s.adminUnassignFranchise)
	r.Delete("/api/v1/admin/franchises/{id}", s.adminDeleteFranchise)
	r.Post("/api/v1/admin/franchises/{id}/poster", s.adminSetFranchisePoster)
	r.Get("/api/v1/admin/duplicates", s.adminDuplicates)
	r.Post("/api/v1/admin/duplicates/cleanup", s.adminDuplicatesCleanup)
	r.Put("/api/v1/admin/tracks/{id}", s.adminEditTrack)
	r.Delete("/api/v1/admin/tracks/{id}", s.adminDeleteTrack)
	r.Get("/api/v1/admin/tracks/{id}/info", s.adminTrackInfo)
	r.Put("/api/v1/admin/albums/{id}", s.adminEditAlbum)
	r.Delete("/api/v1/admin/albums/{id}", s.adminDeleteAlbum)
	r.Put("/api/v1/admin/movies/{id}", s.adminEditMovie)
	r.Delete("/api/v1/admin/movies/{id}", s.adminDeleteMovie)
	r.Put("/api/v1/admin/episodes/{id}", s.adminEditEpisode)
	r.Delete("/api/v1/admin/episodes/{id}", s.adminDeleteEpisode)
	r.Put("/api/v1/admin/series/{id}", s.adminEditSeries)
	r.Delete("/api/v1/admin/series/{id}", s.adminDeleteSeries)
	r.Post("/api/v1/admin/series/{id}/cover", s.adminSetSeriesCover)
	r.Put("/api/v1/admin/items/{id}", s.adminEditItem)
	r.Delete("/api/v1/admin/items/{id}", s.adminDeleteItem)
	r.Get("/api/v1/admin/items/{id}/info", s.adminItemInfo)
	r.Put("/api/v1/admin/containers/{id}", s.adminEditContainer)
	r.Delete("/api/v1/admin/containers/{id}", s.adminDeleteContainer)
	r.Post("/api/v1/admin/containers/{id}/cover", s.adminSetContainerCover)
	r.Get("/api/v1/admin/items/{id}/frame", s.adminItemFrame)
	r.Post("/api/v1/admin/items/{id}/cover", s.adminSetItemCover)
	r.Post("/api/v1/admin/items/{id}/cover/frame", s.adminSetItemCoverFrame)
	r.Put("/api/v1/admin/artists/{id}", s.adminEditArtist)
	r.Delete("/api/v1/admin/artists/{id}", s.adminDeleteArtist)
	r.Put("/api/v1/admin/genres/links", s.adminSetGenreLink)
	r.Delete("/api/v1/admin/genres/links", s.adminDeleteGenreLink)
	r.Put("/api/v1/admin/genres/{id}", s.adminEditGenre)
	r.Delete("/api/v1/admin/genres/{id}", s.adminDeleteGenre)
	r.Post("/api/v1/admin/cleanup", s.adminCleanup)
	r.Get("/api/v1/admin/artist-no-split", s.adminListNoSplit)
	r.Post("/api/v1/admin/artist-no-split", s.adminAddNoSplit)
	r.Delete("/api/v1/admin/artist-no-split", s.adminDelNoSplit)
	r.Post("/api/v1/radio", s.addRadio) // adding a station is admin-only (SSRF: the server later fetches its URL)
	r.Put("/api/v1/admin/radio/{id}", s.adminEditRadio)
	r.Delete("/api/v1/admin/radio/{id}", s.adminDeleteRadio)
	r.Post("/api/v1/admin/sections", s.adminCreateSection)
	r.Put("/api/v1/admin/sections/{id}", s.adminUpdateSection)
	r.Delete("/api/v1/admin/sections/{id}", s.adminDeleteSection)
	r.Get("/api/v1/admin/section-dirs", s.adminListSectionDirs)
	r.Get("/api/v1/admin/section-dir", s.adminGetSectionDir)
	r.Put("/api/v1/admin/section-dir", s.adminSetSectionDir)
}

// adminListNoSplit returns the artist names that must never be split.
func (s *Store) adminListNoSplit(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(), `SELECT name FROM artist_no_split ORDER BY name`)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, n)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) adminAddNoSplit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeErr(w, http.StatusBadRequest, "invalid_request", "name required")
		return
	}
	// stored lower-cased for case-insensitive matching in the scanner
	if _, err := s.pool.Exec(r.Context(),
		`INSERT INTO artist_no_split (name) VALUES (lower($1)) ON CONFLICT DO NOTHING`, req.Name); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Store) adminDelNoSplit(w http.ResponseWriter, r *http.Request) {
	name := r.URL.Query().Get("name")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM artist_no_split WHERE name=lower($1)`, name); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// adminCleanup merges case-insensitive duplicate artists/albums (re-linking
// tracks) and removes artists/albums/genres that have no tracks left.
func (s *Store) adminCleanup(w http.ResponseWriter, r *http.Request) {
	counts, err := s.CleanupCatalog(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, counts)
}

// CleanupCatalog is the reusable core of the admin cleanup (also runs as a
// queued maintenance job): merge case-insensitive duplicate artists/albums/
// genres re-pointing references, then drop entities with no tracks left.
func (s *Store) CleanupCatalog(ctx context.Context) (map[string]int64, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	exec := func(sql string) (int64, error) {
		tag, e := tx.Exec(ctx, sql)
		if e != nil {
			return 0, e
		}
		return tag.RowsAffected(), nil
	}

	// 1) Merge duplicate artists by lower(name) → keep earliest, repoint, delete.
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep FROM artists)
		UPDATE tracks t SET artist_id=c.keep FROM canon c WHERE t.artist_id=c.id AND c.id<>c.keep`); err != nil {
		return nil, err
	}
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep FROM artists)
		UPDATE albums a SET artist_id=c.keep FROM canon c WHERE a.artist_id=c.id AND c.id<>c.keep`); err != nil {
		return nil, err
	}
	// Multi-artist credits (migration 000022) reference artists with ON DELETE
	// CASCADE — repoint them to the keeper BEFORE deleting the duplicates, or
	// the merge silently erases co-artist credits.
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep FROM artists)
		INSERT INTO track_artists (track_id, artist_id, position)
		SELECT ta.track_id, c.keep, ta.position FROM track_artists ta JOIN canon c ON ta.artist_id=c.id AND c.id<>c.keep
		ON CONFLICT (track_id, artist_id) DO NOTHING`); err != nil {
		return nil, err
	}
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep FROM artists)
		INSERT INTO album_artists (album_id, artist_id, position)
		SELECT aa.album_id, c.keep, aa.position FROM album_artists aa JOIN canon c ON aa.artist_id=c.id AND c.id<>c.keep
		ON CONFLICT (album_id, artist_id) DO NOTHING`); err != nil {
		return nil, err
	}
	mergedArtists, err := exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY created_at, id) AS keep FROM artists)
		DELETE FROM artists a USING canon c WHERE a.id=c.id AND c.id<>c.keep`)
	if err != nil {
		return nil, err
	}

	// 2) Merge duplicate albums by (artist_id, lower(title)); carry the album's
	// multi-artist credits over to the keeper (same CASCADE hazard as above).
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY artist_id, lower(title) ORDER BY created_at, id) AS keep FROM albums)
		UPDATE tracks t SET album_id=c.keep FROM canon c WHERE t.album_id=c.id AND c.id<>c.keep`); err != nil {
		return nil, err
	}
	if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY artist_id, lower(title) ORDER BY created_at, id) AS keep FROM albums)
		INSERT INTO album_artists (album_id, artist_id, position)
		SELECT c.keep, aa.artist_id, aa.position FROM album_artists aa JOIN canon c ON aa.album_id=c.id AND c.id<>c.keep
		ON CONFLICT (album_id, artist_id) DO NOTHING`); err != nil {
		return nil, err
	}
	mergedAlbums, err := exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY artist_id, lower(title) ORDER BY created_at, id) AS keep FROM albums)
		DELETE FROM albums a USING canon c WHERE a.id=c.id AND c.id<>c.keep`)
	if err != nil {
		return nil, err
	}

	// 3) Merge duplicate genres by lower(name), repointing tracks/albums/movies.
	for _, tbl := range []string{"tracks", "albums", "movies"} {
		if _, err = exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep FROM genres)
			UPDATE ` + tbl + ` x SET genre_id=c.keep FROM canon c WHERE x.genre_id=c.id AND c.id<>c.keep`); err != nil {
			return nil, err
		}
	}
	mergedGenres, err := exec(`WITH canon AS (SELECT id, first_value(id) OVER (PARTITION BY lower(name) ORDER BY id) AS keep FROM genres)
		DELETE FROM genres g USING canon c WHERE g.id=c.id AND c.id<>c.keep`)
	if err != nil {
		return nil, err
	}

	// 4) Drop entities with no tracks left.
	delAlbums, err := exec(`DELETE FROM albums a WHERE NOT EXISTS (SELECT 1 FROM tracks t WHERE t.album_id=a.id)`)
	if err != nil {
		return nil, err
	}
	// "No tracks" must account for co-artist credits: an artist that only
	// appears via track_artists/album_artists is NOT empty.
	delArtists, err := exec(`DELETE FROM artists a WHERE NOT EXISTS (SELECT 1 FROM tracks t WHERE t.artist_id=a.id)
		AND NOT EXISTS (SELECT 1 FROM albums al WHERE al.artist_id=a.id)
		AND NOT EXISTS (SELECT 1 FROM track_artists ta WHERE ta.artist_id=a.id)
		AND NOT EXISTS (SELECT 1 FROM album_artists aa WHERE aa.artist_id=a.id)`)
	if err != nil {
		return nil, err
	}
	delGenres, err := exec(`DELETE FROM genres g WHERE NOT EXISTS (SELECT 1 FROM tracks t WHERE t.genre_id=g.id)
		AND NOT EXISTS (SELECT 1 FROM albums al WHERE al.genre_id=g.id)
		AND NOT EXISTS (SELECT 1 FROM movies m WHERE m.genre_id=g.id)`)
	if err != nil {
		return nil, err
	}

	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return map[string]int64{
		"merged_artists": mergedArtists, "merged_albums": mergedAlbums, "merged_genres": mergedGenres,
		"deleted_albums": delAlbums, "deleted_artists": delArtists, "deleted_genres": delGenres,
	}, nil
}

// strPtr treats "" as "clear this override" (NULL).
func strPtr(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
func intPtr(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

// ── Tracks ─────────────────────────────────────────────────────────
// Artist/album/genre edits RE-LINK the track to the existing-or-new entity
// (case-insensitive match) so corrections merge instead of leaving the track on
// a duplicate. Title/year/track_no/disc_no stay as DB overrides (the file is
// never modified).

func (s *Store) adminEditTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title   string `json:"title"`
		Artist  string `json:"artist"`
		Album   string `json:"album"`
		Genre   string `json:"genre"`
		Year    int    `json:"year"`
		TrackNo int    `json:"track_no"`
		DiscNo  int    `json:"disc_no"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	ctx := r.Context()

	var artistID, albumID, genreID *string
	if req.Artist != "" {
		var aid string
		if err := s.pool.QueryRow(ctx,
			`INSERT INTO artists (name, sort_name) VALUES ($1, lower($1))
			 ON CONFLICT (lower(name)) DO UPDATE SET name=EXCLUDED.name RETURNING id`, req.Artist).Scan(&aid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		artistID = &aid
	}
	if req.Album != "" {
		var alid string
		if err := s.pool.QueryRow(ctx,
			`INSERT INTO albums (title, artist_id) VALUES ($1,$2)
			 ON CONFLICT (COALESCE(artist_id, '00000000-0000-0000-0000-000000000000'::uuid), lower(title)) DO UPDATE SET title=albums.title RETURNING id`,
			req.Album, artistID).Scan(&alid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		albumID = &alid
	}
	if req.Genre != "" {
		var gid string
		if err := s.pool.QueryRow(ctx,
			// The unique index is on lower(name) (migration 000039): a plain (name)
			// conflict target matches no constraint and fails every genre edit.
			`INSERT INTO genres (name) VALUES ($1)
			 ON CONFLICT (lower(name)) DO UPDATE SET name=genres.name RETURNING id`, req.Genre).Scan(&gid); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		genreID = &gid
	}

	// Re-link the track to the resolved entities (COALESCE leaves blanks as-is).
	if _, err := s.pool.Exec(ctx, `
		UPDATE tracks SET artist_id=COALESCE($2,artist_id), album_id=COALESCE($3,album_id),
			genre_id=COALESCE($4,genre_id), updated_at=now() WHERE id=$1`,
		id, artistID, albumID, genreID); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	// Keep the multi-artist link in sync with a manual single-artist correction.
	if artistID != nil {
		_, _ = s.pool.Exec(ctx, `DELETE FROM track_artists WHERE track_id=$1`, id)
		_, _ = s.pool.Exec(ctx,
			`INSERT INTO track_artists (track_id, artist_id, position) VALUES ($1,$2,0) ON CONFLICT DO NOTHING`,
			id, *artistID)
	}

	// Track-specific display fields stay as overrides; clear the entity overrides
	// (their value now lives on the track's links).
	if _, err := s.pool.Exec(ctx, `
		INSERT INTO track_overrides (track_id, title, artist, album, genre, year, track_no, disc_no, updated_at)
		VALUES ($1,$2,NULL,NULL,NULL,$3,$4,$5, now())
		ON CONFLICT (track_id) DO UPDATE SET
			title=EXCLUDED.title, artist=NULL, album=NULL, genre=NULL,
			year=EXCLUDED.year, track_no=EXCLUDED.track_no, disc_no=EXCLUDED.disc_no, updated_at=now()`,
		id, strPtr(req.Title), intPtr(req.Year), intPtr(req.TrackNo), intPtr(req.DiscNo)); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteTrack(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM tracks WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE tracks SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Albums: real DB entities, edited directly ──

func (s *Store) adminEditAlbum(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Year        int    `json:"year"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE albums SET title=COALESCE(NULLIF($2,''), title), year=$3, description=NULLIF($4,''), updated_at=now()
		WHERE id=$1`, id, req.Title, intPtr(req.Year), req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteAlbum(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	ctx := r.Context()
	hard := r.URL.Query().Get("hard") == "true"
	if hard {
		if _, err := s.pool.Exec(ctx, `DELETE FROM tracks WHERE album_id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		if _, err := s.pool.Exec(ctx, `DELETE FROM albums WHERE id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	} else {
		// Soft delete: hide the album's tracks from the catalog.
		if _, err := s.pool.Exec(ctx,
			`UPDATE tracks SET deleted_at=now(), updated_at=now() WHERE album_id=$1`, id); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Movies / music videos ──

func (s *Store) adminEditMovie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Year        int    `json:"year"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE movies SET title=COALESCE(NULLIF($2,''), title), year=$3, description=NULLIF($4,''), updated_at=now()
		WHERE id=$1`, id, req.Title, intPtr(req.Year), req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteMovie(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM movies WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE movies SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

// ── Episodes ──

func (s *Store) adminEditEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE episodes SET title=COALESCE(NULLIF($2,''), title), description=NULLIF($3,''), updated_at=now()
		WHERE id=$1`, id, req.Title, req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

func (s *Store) adminDeleteEpisode(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var err error
	if r.URL.Query().Get("hard") == "true" {
		_, err = s.pool.Exec(r.Context(), `DELETE FROM episodes WHERE id=$1`, id)
	} else {
		_, err = s.pool.Exec(r.Context(), `UPDATE episodes SET deleted_at=now(), updated_at=now() WHERE id=$1`, id)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (s *Store) adminEditSeries(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "malformed body")
		return
	}
	_, err := s.pool.Exec(r.Context(), `
		UPDATE series SET title=COALESCE(NULLIF($2,''), title), description=NULLIF($3,''), updated_at=now()
		WHERE id=$1`, id, req.Title, req.Description)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "updated"})
}

// adminSetSeriesCover stores an uploaded cover image for a series. The image is
// keyed by the series id in the cover store, so /api/v1/covers/{seriesID} serves
// it (same id the UI already requests for series artwork).
func (s *Store) adminSetSeriesCover(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if s.covers == nil {
		writeErr(w, http.StatusServiceUnavailable, "covers_disabled", "cover storage unavailable")
		return
	}
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "expected multipart upload")
		return
	}
	file, _, err := r.FormFile("cover")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid_request", "missing 'cover' file")
		return
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 16<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "io_error", err.Error())
		return
	}
	if err := s.covers.Generate(id, data); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_image", err.Error())
		return
	}
	// Mark the series as having a poster so listings know to show it.
	_, _ = s.pool.Exec(r.Context(), `UPDATE series SET poster_path=$2, updated_at=now() WHERE id=$1`, id, id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// adminDeleteSeries removes a series and (via ON DELETE CASCADE) its seasons and
// episodes. The files stay on disk and reappear on the next scan.
func (s *Store) adminDeleteSeries(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if _, err := s.pool.Exec(r.Context(), `DELETE FROM series WHERE id=$1`, id); err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
