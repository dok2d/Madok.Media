package catalog

import (
	"context"
	"net/http"
)

// genreHomeBlock is one row on the music home page: a genre and a handful of
// its albums.
type genreHomeBlock struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Albums []Album `json:"albums"`
}

// musicHome powers the music landing page (#/music). It returns the
// "Playlist of the day" plus albums grouped by the genres this user listens to
// and likes most. Clicking an album opens it without affecting playback — that
// is purely a frontend concern (AlbumCard links, no autoplay).
func (s *Store) musicHome(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	uid := userID(r)

	genreIDs, blocks := s.topGenres(ctx, uid)

	pod, err := s.playlistOfDay(ctx, uid, genreIDs)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"playlist_of_day": pod,
		"genres":          blocks,
	})
}

// topGenres ranks genres for a user by a weighted score of plays + likes (likes
// count triple), then loads each genre's albums. New users with no history fall
// back to the most populated genres so the page is never empty. It returns both
// the ordered genre ids (for playlist seeding) and the ready-to-render blocks.
func (s *Store) topGenres(ctx context.Context, uid string) ([]string, []genreHomeBlock) {
	const maxGenres = 8
	const albumsPerGenre = 12

	rows, err := s.pool.Query(ctx, `
		WITH plays AS (
			SELECT t.genre_id gid, count(*) n
			FROM listening_events le JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND t.genre_id IS NOT NULL AND t.section_id IS NULL
			GROUP BY t.genre_id
		),
		likes AS (
			SELECT t.genre_id gid, count(*) n
			FROM favorites f JOIN tracks t ON t.id = f.track_id
			WHERE f.user_id = $1 AND t.genre_id IS NOT NULL AND t.section_id IS NULL
			GROUP BY t.genre_id
		)
		SELECT g.id, g.name
		FROM genres g
		LEFT JOIN plays p ON p.gid = g.id
		LEFT JOIN likes l ON l.gid = g.id
		WHERE COALESCE(p.n,0) + COALESCE(l.n,0) > 0
		ORDER BY COALESCE(p.n,0) + COALESCE(l.n,0) * 3 DESC
		LIMIT $2`, uid, maxGenres)
	if err != nil {
		return nil, nil
	}
	type gr struct{ id, name string }
	var ranked []gr
	for rows.Next() {
		var g gr
		if rows.Scan(&g.id, &g.name) == nil {
			ranked = append(ranked, g)
		}
	}
	rows.Close()

	// New user / empty history: show the most populated genres instead.
	if len(ranked) == 0 {
		fb, err := s.pool.Query(ctx, `
			SELECT g.id, g.name FROM genres g
			JOIN albums al ON al.genre_id = g.id AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.section_id IS NULL AND t.deleted_at IS NULL)
			GROUP BY g.id, g.name
			ORDER BY count(al.id) DESC
			LIMIT $1`, maxGenres)
		if err == nil {
			for fb.Next() {
				var g gr
				if fb.Scan(&g.id, &g.name) == nil {
					ranked = append(ranked, g)
				}
			}
			fb.Close()
		}
	}

	ids := make([]string, 0, len(ranked))
	blocks := make([]genreHomeBlock, 0, len(ranked))
	for _, g := range ranked {
		ids = append(ids, g.id)
		albRows, err := s.pool.Query(ctx, `
			SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
				`+albumArtistsAgg+`
			FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id
			WHERE al.genre_id = $1 AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.section_id IS NULL AND t.deleted_at IS NULL)
			ORDER BY al.created_at DESC, al.title
			LIMIT $2`, g.id, albumsPerGenre)
		if err != nil {
			continue
		}
		albums, _ := scanAlbums(albRows)
		albRows.Close()
		if len(albums) == 0 {
			continue
		}
		blocks = append(blocks, genreHomeBlock{ID: g.id, Name: g.name, Albums: albums})
	}
	return ids, blocks
}

// playlistOfDay returns the user's "Playlist of the day", regenerating it when
// the day boundary (06:00 server time) has passed or when the favourites count
// changed since the cached set was built. Within the same day the stored set is
// returned verbatim, so it stays stable; each new day reshuffles a fresh pick
// weighted toward the user's top genres and favourites.
func (s *Store) playlistOfDay(ctx context.Context, uid string, genreIDs []string) ([]Track, error) {
	const size = 30

	var dayKey string
	if err := s.pool.QueryRow(ctx, `SELECT (now() - interval '6 hours')::date::text`).Scan(&dayKey); err != nil {
		return nil, err
	}
	var likes int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM favorites WHERE user_id = $1`, uid).Scan(&likes); err != nil {
		return nil, err
	}

	var cachedDay string
	var cachedLikes int
	var cachedIDs []string
	_ = s.pool.QueryRow(ctx, `SELECT day_key::text, likes_count, track_ids FROM playlist_of_day WHERE user_id = $1`, uid).
		Scan(&cachedDay, &cachedLikes, &cachedIDs)

	ids := cachedIDs
	if cachedDay != dayKey || cachedLikes != likes || len(cachedIDs) == 0 {
		fresh, err := s.generatePlaylistOfDay(ctx, uid, genreIDs, size)
		if err != nil {
			return nil, err
		}
		ids = fresh
		_, _ = s.pool.Exec(ctx, `
			INSERT INTO playlist_of_day (user_id, day_key, likes_count, track_ids, generated_at)
			VALUES ($1, $2::date, $3, $4, now())
			ON CONFLICT (user_id) DO UPDATE
			  SET day_key = EXCLUDED.day_key, likes_count = EXCLUDED.likes_count,
			      track_ids = EXCLUDED.track_ids, generated_at = now()`,
			uid, dayKey, likes, ids)
	}

	return s.tracksByIDs(ctx, ids)
}

// generatePlaylistOfDay picks a random set of track ids weighted toward the
// user's top genres and favourites, excluding disliked tracks.
func (s *Store) generatePlaylistOfDay(ctx context.Context, uid string, genreIDs []string, size int) ([]string, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id::text FROM tracks t
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $1)
		  AND (
		      cardinality($2::uuid[]) = 0
		      OR t.genre_id = ANY($2::uuid[])
		      OR t.id IN (SELECT track_id FROM favorites WHERE user_id = $1)
		  )
		ORDER BY random()
		LIMIT $3`, uid, genreIDs, size)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// tracksByIDs loads full track rows for the given ids and returns them in the
// same order as the input slice.
func (s *Store) tracksByIDs(ctx context.Context, ids []string) ([]Track, error) {
	if len(ids) == 0 {
		return []Track{}, nil
	}
	rows, err := s.pool.Query(ctx, trackSelect+` WHERE t.id = ANY($1::uuid[]) AND t.deleted_at IS NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]Track, len(tracks))
	for _, t := range tracks {
		byID[t.ID] = t
	}
	ordered := make([]Track, 0, len(ids))
	for _, id := range ids {
		if t, ok := byID[id]; ok {
			ordered = append(ordered, t)
		}
	}
	return ordered, nil
}
