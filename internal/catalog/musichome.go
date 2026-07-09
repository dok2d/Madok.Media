package catalog

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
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

	// Recap banners (date math only — no extra queries on the home path).
	wrapped := map[string]string{}
	for _, wnd := range activeWrappedWindows(time.Now()) {
		wrapped[wnd.kind] = wnd.label
	}

	// Четыре самых прослушиваемых плейлиста — тайлы в ряду «Моя волна» /
	// «Плейлист дня» (по listening_events с context_type=playlist).
	type topPl struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		CoverPath *string `json:"cover_path,omitempty"`
		Plays     int     `json:"plays"`
	}
	topPls := []topPl{}
	if rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, p.cover_path, count(*) AS plays
		FROM listening_events le
		JOIN playlists p ON p.id = le.context_id
		WHERE le.user_id = $1 AND le.context_type = 'playlist'
		GROUP BY p.id, p.name, p.cover_path
		ORDER BY plays DESC LIMIT 4`, uid); err == nil {
		for rows.Next() {
			var t topPl
			if rows.Scan(&t.ID, &t.Name, &t.CoverPath, &t.Plays) == nil {
				topPls = append(topPls, t)
			}
		}
		rows.Close()
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"playlist_of_day": pod,
		"genres":          blocks,
		"home_sections":   s.homeSections(ctx, "music"),
		"wrapped":         wrapped,
		"top_playlists":   topPls,
	})
}

// homeSections returns the custom sections of a domain that opted into the home
// page (show_on_home), each as a unified HomeBlock: a capped, flat preview of
// its nodes (track leaves for audio sections, container groups + item leaves for
// video sections). The frontend renders any block with one component.
func (s *Store) homeSections(ctx context.Context, domain string) []HomeBlock {
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, parser, display_type, content_type, auto_advance, shuffle
		FROM sections WHERE domain=$1 AND show_on_home = true ORDER BY position, name`, domain)
	if err != nil {
		return nil
	}
	var secs []Section
	for rows.Next() {
		var se Section
		se.Domain = domain
		if rows.Scan(&se.ID, &se.Name, &se.Parser, &se.DisplayType, &se.ContentType, &se.AutoAdvance, &se.Shuffle) == nil {
			secs = append(secs, se)
		}
	}
	rows.Close()

	out := []HomeBlock{}
	for _, se := range secs {
		nodes := []MediaNode{}
		if se.Domain == "music" && se.ContentType != "clips" {
			if se.Parser == "channel" {
				// Folder-grouped sections (podcasts / audiobooks) preview as
				// folder CARDS linking into the section — not as a flat spill
				// of individual episode tracks.
				nodes = s.homeChannelNodes(ctx, se.ID, 18)
			} else if tr, err := s.pool.Query(ctx, trackSelect+`
				WHERE t.section_id=$1 AND t.deleted_at IS NULL
				ORDER BY al.title NULLS LAST, t.disc_no NULLS FIRST, t.track_no NULLS FIRST, t.title LIMIT 18`, se.ID); err == nil {
				tracks, _ := scanTracks(tr)
				tr.Close()
				nodes = trackNodes(tracks)
			}
		} else {
			conts, _ := s.videoContainersLimit(ctx, se.ID, 18)
			items, _ := s.videoItemsLimit(ctx, se.ID, 18)
			nodes = append(containerNodes(conts), itemNodes(items)...)
		}
		if len(nodes) == 0 {
			continue
		}
		out = append(out, HomeBlock{Section: se, Nodes: nodes})
	}
	return out
}

// homeChannelNodes builds the home-page preview of a folder-grouped music
// section: one card per audio folder (podcast / audiobook), same grouping
// rules as getSection, but without materializing the episode lists — only
// id/path/album_id are read, so big sections stay cheap on the home path.
// Loose files sitting directly in an assigned dir fill the remaining slots as
// playable track leaves.
func (s *Store) homeChannelNodes(ctx context.Context, sectionID string, cap int) []MediaNode {
	bases, err := s.sectionDirBases(ctx, sectionID)
	if err != nil {
		return nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, path, album_id FROM tracks
		WHERE section_id = $1 AND deleted_at IS NULL ORDER BY path`, sectionID)
	if err != nil {
		return nil
	}
	defer rows.Close()

	asCard := basesAsCards(bases)
	groups := []MediaNode{}
	idx := map[string]int{}
	var looseIDs []string
	for rows.Next() {
		var id, p string
		var albumID *string
		if rows.Scan(&id, &p, &albumID) != nil {
			return nil
		}
		name, _ := groupSegmentsForPath(p, bases, asCard)
		if name == "" {
			if len(looseIDs) < cap {
				looseIDs = append(looseIDs, id)
			}
			continue
		}
		i, ok := idx[name]
		if !ok {
			i = len(groups)
			idx[name] = i
			groups = append(groups, MediaNode{Kind: "group", Title: name, Target: "section", SectionID: sectionID})
		}
		groups[i].Count++
		if groups[i].Cover == "" && albumID != nil {
			groups[i].Cover = *albumID
		}
	}
	if rows.Err() != nil {
		return nil
	}
	if len(groups) > cap {
		groups = groups[:cap]
	}
	nodes := groups
	if room := cap - len(nodes); room > 0 && len(looseIDs) > 0 {
		if len(looseIDs) > room {
			looseIDs = looseIDs[:room]
		}
		if tr, err := s.pool.Query(ctx, trackSelect+`
			WHERE t.id = ANY($1::uuid[]) AND t.deleted_at IS NULL ORDER BY t.path`, looseIDs); err == nil {
			tracks, _ := scanTracks(tr)
			tr.Close()
			nodes = append(nodes, trackNodes(tracks)...)
		}
	}
	return nodes
}

// musicDiscover backs the home «Открыть новое» row: albums the user has NEVER
// played a single track of, ranked toward their genre taste (plays + likes×3,
// normalized) with jitter so the row rotates between visits. It used to be
// /sections/random, which happily resurfaced albums the user knows by heart —
// the opposite of discovery. New users (no history) get a taste-agnostic
// random sample, so the row is never empty.
func (s *Store) musicDiscover(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(atoiOr(r.URL.Query().Get("limit"), 18))
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), `
		WITH liked_tracks AS (
			SELECT track_id FROM favorites WHERE user_id = $1
			UNION
			SELECT pt.track_id FROM playlist_likes pl
			JOIN playlist_tracks pt ON pt.playlist_id = pl.playlist_id
			WHERE pl.user_id = $1
		), gen_taste AS (
			SELECT t.genre_id AS gid,
			       (count(*) + 3 * count(*) FILTER (WHERE lt.track_id IS NOT NULL))::float AS score
			FROM listening_events le
			JOIN tracks t ON t.id = le.track_id
			LEFT JOIN liked_tracks lt ON lt.track_id = t.id
			WHERE le.user_id = $1 AND t.genre_id IS NOT NULL AND t.section_id IS NULL
			GROUP BY t.genre_id
		), gen_max AS (SELECT COALESCE(max(score), 0) AS m FROM gen_taste
		), played AS (
			SELECT DISTINCT t.album_id FROM listening_events le
			JOIN tracks t ON t.id = le.track_id
			WHERE le.user_id = $1 AND t.album_id IS NOT NULL
		)
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			`+albumArtistsAgg+`
		FROM albums al
		LEFT JOIN artists ar ON ar.id = al.artist_id
		LEFT JOIN gen_taste gt ON gt.gid = al.genre_id
		CROSS JOIN gen_max gm
		WHERE al.id NOT IN (SELECT album_id FROM played)`+catalogAlbumFilter+`
		ORDER BY COALESCE(gt.score / NULLIF(gm.m, 0), 0) * 2.0 + random() DESC
		LIMIT $2`, uid, limit)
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

// topGenres ranks genres for a user by a weighted score of plays + likes (likes
// count triple), then loads each genre's albums, taste-ranked with jitter (see
// the album query below). New users with no history fall back to the most
// populated genres so the page is never empty. It returns both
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
			-- избранные треки + треки лайкнутых плейлистов — один сигнал
			SELECT t.genre_id gid, count(*) n
			FROM (
				SELECT track_id FROM favorites WHERE user_id = $1
				UNION
				SELECT pt.track_id FROM playlist_likes pl
				JOIN playlist_tracks pt ON pt.playlist_id = pl.playlist_id
				WHERE pl.user_id = $1
			) f JOIN tracks t ON t.id = f.track_id
			WHERE t.genre_id IS NOT NULL AND t.section_id IS NULL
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
	for _, g := range ranked {
		ids = append(ids, g.id)
	}
	if len(ids) == 0 {
		return ids, nil
	}

	// One windowed query for the top albums of ALL ranked genres, instead of a
	// per-genre query loop (was up to 8 round-trips). Within a genre albums are
	// ranked toward the user's taste — affinity to the album's artist
	// (plays + likes×3, normalized, like topGenres/musicDiscover) plus liked
	// tracks on the album itself — with uniform jitter on top, so favourites
	// float up but the row reshuffles between visits. Taste terms cap at 1.5+1.0
	// against random()'s [0,1): taste dominates but never pins the order. New
	// users (empty taste CTEs) get a pure random rotation.
	albRows, err := s.pool.Query(ctx, `
		WITH liked_tracks AS (
			SELECT track_id FROM favorites WHERE user_id = $3
			UNION
			SELECT pt.track_id FROM playlist_likes pl
			JOIN playlist_tracks pt ON pt.playlist_id = pl.playlist_id
			WHERE pl.user_id = $3
		), artist_taste AS (
			SELECT t.artist_id AS aid,
			       (count(*) + 3 * count(*) FILTER (WHERE lt.track_id IS NOT NULL))::float AS score
			FROM listening_events le
			JOIN tracks t ON t.id = le.track_id
			LEFT JOIN liked_tracks lt ON lt.track_id = t.id
			WHERE le.user_id = $3 AND t.artist_id IS NOT NULL AND t.section_id IS NULL
			GROUP BY t.artist_id
		), artist_max AS (SELECT COALESCE(max(score), 0) AS m FROM artist_taste
		), album_likes AS (
			SELECT t.album_id AS bid, count(*)::float AS n
			FROM liked_tracks f JOIN tracks t ON t.id = f.track_id
			WHERE t.album_id IS NOT NULL AND t.section_id IS NULL
			GROUP BY t.album_id
		), album_max AS (SELECT COALESCE(max(n), 0) AS m FROM album_likes)
		SELECT id, title, artist_id, artist_name, year, genre_id, cover_path, description, created_at, aj FROM (
			SELECT al.id, al.title, al.artist_id, ar.name AS artist_name, al.year, al.genre_id,
				al.cover_path, al.description, al.created_at, `+albumArtistsAgg+` AS aj,
				row_number() OVER (PARTITION BY al.genre_id ORDER BY
					COALESCE(ta.score / NULLIF(am.m, 0), 0) * 1.5
					+ COALESCE(bl.n / NULLIF(bm.m, 0), 0)
					+ random() DESC) AS rn
			FROM albums al
			LEFT JOIN artists ar ON ar.id = al.artist_id
			LEFT JOIN artist_taste ta ON ta.aid = al.artist_id
			LEFT JOIN album_likes bl ON bl.bid = al.id
			CROSS JOIN artist_max am
			CROSS JOIN album_max bm
			WHERE al.genre_id = ANY($1::uuid[])
			  AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.section_id IS NULL AND t.deleted_at IS NULL)
		) x WHERE rn <= $2 ORDER BY genre_id, rn`, ids, albumsPerGenre, uid)
	if err != nil {
		return ids, nil
	}
	byGenre := map[string][]Album{}
	for albRows.Next() {
		var a Album
		var artistsJSON []byte
		if albRows.Scan(&a.ID, &a.Title, &a.ArtistID, &a.ArtistName, &a.Year, &a.GenreID,
			&a.CoverPath, &a.Description, &a.CreatedAt, &artistsJSON) != nil {
			continue
		}
		_ = json.Unmarshal(artistsJSON, &a.Artists)
		if a.GenreID != nil {
			byGenre[*a.GenreID] = append(byGenre[*a.GenreID], a)
		}
	}
	albRows.Close()

	blocks := make([]genreHomeBlock, 0, len(ranked))
	for _, g := range ranked { // preserve ranked order
		if albums := byGenre[g.id]; len(albums) > 0 {
			blocks = append(blocks, genreHomeBlock{ID: g.id, Name: g.name, Albums: albums})
		}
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
	if err := s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM favorites WHERE user_id = $1)
		+ (SELECT count(*) FROM playlist_likes WHERE user_id = $1)`, uid).Scan(&likes); err != nil {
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
		      OR t.id IN (SELECT pt.track_id FROM playlist_likes pl
		                  JOIN playlist_tracks pt ON pt.playlist_id = pl.playlist_id
		                  WHERE pl.user_id = $1)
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
	// section_id IS NULL keeps a track that was moved into a custom section after
	// the day's set was cached from leaking back into the catalog playlist-of-day.
	rows, err := s.pool.Query(ctx, trackSelect+` WHERE t.id = ANY($1::uuid[]) AND t.deleted_at IS NULL AND t.section_id IS NULL`, ids)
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
