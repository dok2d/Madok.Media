package catalog

import (
	"context"
	"net/http"
	"strings"
)

// quoteChars — все варианты двойных кавычек, которыми обрамляют запрос
// пользователи и автозамена клавиатур (телефоны и macOS ставят типографские
// “…”, которые раньше не распознавались и уходили в обычный FTS).
const quoteChars = "\"“”„‟«»"

// exactQuery: запрос, целиком взятый в кавычки (любые двойные, в том числе
// смешанные пары), → регистронезависимый поиск ТОЧНОЙ ФРАЗЫ: подстрока с
// сохранением порядка слов, без морфологии. Пробелы внутри фразы схлопываются.
func exactQuery(q string) (string, bool) {
	r := []rune(strings.TrimSpace(q))
	if len(r) < 3 || !strings.ContainsRune(quoteChars, r[0]) || !strings.ContainsRune(quoteChars, r[len(r)-1]) {
		return q, false
	}
	inner := strings.Join(strings.Fields(string(r[1:len(r)-1])), " ")
	if inner == "" {
		return q, false
	}
	return inner, true
}

// likePattern — аргумент для `ILIKE $1 ESCAPE '\'`: фраза как литерал (%, _ и
// \ экранированы) с подстановочными знаками по краям.
func likePattern(phrase string) string {
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(phrase)
	return "%" + esc + "%"
}

// searchArg — значение $1 для поисковых запросов: FTS получает слова как есть,
// точный режим — готовый ILIKE-паттерн.
func searchArg(q string, exact bool) string {
	if exact {
		return likePattern(q)
	}
	return q
}

// search performs a structured full-text search across resource types.
// Запрос в кавычках ищется точно (подстрока, без морфологии). В ответе
// more[группа]=true, когда результатов больше лимита — фронт показывает
// «Все результаты» со страницей одной группы (type=…, limit до 500).
func (s *Store) search(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeErr(w, http.StatusBadRequest, "missing_query", "q is required")
		return
	}
	q, exact := exactQuery(q)
	arg := searchArg(q, exact)
	typ := r.URL.Query().Get("type")
	if typ == "" {
		typ = "all"
	}
	maxLimit := 50
	if typ != "all" {
		maxLimit = 500 // страница одной группы «показать все»
	}
	limit := atoiOr(r.URL.Query().Get("limit"), 20)
	if limit <= 0 || limit > maxLimit {
		limit = 20
	}
	ctx := r.Context()
	uid := userID(r)

	want := func(t string) bool { return typ == "all" || typ == t }
	out := map[string]interface{}{}
	more := map[string]bool{}
	// Запрашиваем limit+1: лишний элемент = признак «есть ещё», наружу не отдаётся.
	trim := func(n int) (int, bool) {
		if n > limit {
			return limit, true
		}
		return n, false
	}

	if want("artist") {
		v, _ := s.searchArtists(ctx, arg, limit+1, exact)
		n, m := trim(len(v))
		out["artists"], more["artists"] = v[:n], m
	}
	if want("album") {
		v, _ := s.searchAlbums(ctx, arg, limit+1, exact)
		n, m := trim(len(v))
		out["albums"], more["albums"] = v[:n], m
	}
	if want("track") {
		v, _ := s.searchTracks(ctx, arg, uid, limit+1, exact)
		n, m := trim(len(v))
		out["tracks"], more["tracks"] = v[:n], m
	}
	if want("movie") {
		v, _ := s.searchMovies(ctx, arg, limit+1, exact)
		n, m := trim(len(v))
		out["movies"], more["movies"] = v[:n], m
	}
	if want("series") {
		v, _ := s.searchSeries(ctx, arg, limit+1, exact)
		n, m := trim(len(v))
		out["series"], more["series"] = v[:n], m
	}
	if want("episode") {
		v, _ := s.searchEpisodes(ctx, arg, limit+1, exact)
		n, m := trim(len(v))
		out["episodes"], more["episodes"] = v[:n], m
	}
	if want("video") {
		vi, _ := s.searchVideoItems(ctx, arg, limit+1, exact)
		n, m := trim(len(vi))
		out["video_items"], more["video_items"] = vi[:n], m
		vc, _ := s.searchVideoContainers(ctx, likePattern(q), limit+1)
		n, m = trim(len(vc))
		out["video_containers"], more["video_containers"] = vc[:n], m
	}
	if want("section") {
		folders, eps, _ := s.searchSectionAudio(ctx, q, arg, uid, limit+1, exact)
		n, m := trim(len(folders))
		out["section_folders"], more["section_folders"] = folders[:n], m
		n, m = trim(len(eps))
		out["section_tracks"], more["section_tracks"] = eps[:n], m
	}
	out["more"] = more
	writeJSON(w, http.StatusOK, out)
}

// ftsParts возвращает JOIN/WHERE/ORDER-фрагменты запроса: морфологический
// FTS по умолчанию или точная фраза (ILIKE-паттерн из searchArg, без
// регистра) по каждой из textCols для запроса в кавычках.
func ftsParts(exact bool, tsvCol string, textCols ...string) (join, cond, order string) {
	if exact {
		conds := make([]string, len(textCols))
		for i, c := range textCols {
			conds[i] = c + ` ILIKE $1 ESCAPE '\'`
		}
		return "", "(" + strings.Join(conds, " OR ") + ")", textCols[0]
	}
	return ", plainto_tsquery('russian', $1) AS query",
		tsvCol + " @@ query",
		"ts_rank(" + tsvCol + ", query) DESC"
}

// SectionTrackHit is an episode from a custom audio section (podcast /
// audiobook), carrying enough context to link back into its section.
type SectionTrackHit struct {
	Track
	SectionID   string `json:"section_id"`
	SectionName string `json:"section_name"`
	Group       string `json:"group,omitempty"` // folder title inside the section
}

// searchSectionAudio makes search global: tracks assigned to custom music
// sections are excluded from the regular buckets everywhere (so podcasts don't
// pollute the music catalog), which used to make them unfindable. Returns
// folder CARDS whose name matches the query (a podcast/audiobook as a whole;
// rendered like home-page section cards, target="section") plus matching
// individual episodes.
// phrase — слова запроса как есть (для сравнения имён папок), arg — значение
// $1 для SQL (слова для FTS или ILIKE-паттерн в точном режиме).
func (s *Store) searchSectionAudio(ctx context.Context, phrase, arg, uid string, limit int, exact bool) ([]MediaNode, []SectionTrackHit, error) {
	// Sections of interest + their dir assignments (a handful of rows).
	secNames := map[string]string{}
	secBases := map[string][]string{}
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, parser FROM sections WHERE domain = 'music' AND content_type <> 'clips'`)
	if err != nil {
		return nil, nil, err
	}
	channel := map[string]bool{}
	for rows.Next() {
		var id, name, parser string
		if serr := rows.Scan(&id, &name, &parser); serr != nil {
			rows.Close()
			return nil, nil, serr // раньше возвращали err==nil (от Query) — ошибка скана глоталась
		}
		secNames[id] = name
		channel[id] = parser == "channel"
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if len(secNames) == 0 {
		return []MediaNode{}, []SectionTrackHit{}, nil
	}
	for id := range secNames {
		if channel[id] {
			secBases[id], _ = s.sectionDirBases(ctx, id)
		}
	}

	// Folder cards: a path substring match finds every episode of a matching
	// folder; the folder itself must match the query so an episode-title hit
	// doesn't drag its whole folder in.
	folders := []MediaNode{}
	frows, err := s.pool.Query(ctx, `
		SELECT t.path, t.album_id, t.section_id
		FROM tracks t JOIN sections sec ON sec.id = t.section_id
		WHERE t.deleted_at IS NULL AND sec.domain = 'music' AND sec.parser = 'channel'
		  AND t.path ILIKE $1 ESCAPE '\'
		ORDER BY t.path LIMIT 5000`, likePattern(phrase))
	if err != nil {
		return nil, nil, err
	}
	idx := map[string]int{}
	ql := strings.ToLower(phrase)
	asCard := map[string]map[string]bool{}
	for frows.Next() {
		var p, secID string
		var albumID *string
		if frows.Scan(&p, &albumID, &secID) != nil {
			break
		}
		if asCard[secID] == nil {
			asCard[secID] = basesAsCards(secBases[secID])
		}
		name, _ := groupSegmentsForPath(p, secBases[secID], asCard[secID])
		if name == "" || !strings.Contains(strings.ToLower(name), ql) {
			continue
		}
		key := secID + "/" + name
		i, ok := idx[key]
		if !ok {
			i = len(folders)
			idx[key] = i
			folders = append(folders, MediaNode{Kind: "group", Title: name, Target: "section",
				SectionID: secID, Subtitle: secNames[secID]})
		}
		folders[i].Count++
		if folders[i].Cover == "" && albumID != nil {
			folders[i].Cover = *albumID
		}
	}
	frows.Close()
	if len(folders) > limit {
		folders = folders[:limit]
	}

	// Individual episodes by full-text (or title substring for terms the
	// russian config stems away), same dislike filter as regular tracks.
	epJoin := `, plainto_tsquery('russian', $1) AS query`
	epCond := `(t.search_tsv @@ query OR t.title ILIKE '%' || $1 || '%')`
	epOrder := `ts_rank(t.search_tsv, query) DESC`
	if exact {
		epJoin, epCond, epOrder = "", `t.title ILIKE $1 ESCAPE '\'`, `t.title`
	}
	trows, err := s.pool.Query(ctx, trackSelect+epJoin+`
		WHERE t.deleted_at IS NULL AND t.section_id IN (SELECT id FROM sections WHERE domain = 'music' AND content_type <> 'clips')
		  AND `+epCond+`
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY `+epOrder+` LIMIT $3`, arg, uid, limit)
	if err != nil {
		return folders, nil, err
	}
	tracks, err := scanTracks(trows)
	trows.Close()
	if err != nil || len(tracks) == 0 {
		return folders, []SectionTrackHit{}, err
	}
	s.markFavorites(ctx, uid, tracks)

	// Section + folder context per hit (trackSelect carries neither).
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	type meta struct{ path, secID string }
	metas := map[string]meta{}
	mrows, err := s.pool.Query(ctx,
		`SELECT id, path, section_id FROM tracks WHERE id = ANY($1::uuid[])`, ids)
	if err == nil {
		for mrows.Next() {
			var id, p, sid string
			if mrows.Scan(&id, &p, &sid) == nil {
				metas[id] = meta{p, sid}
			}
		}
		mrows.Close()
	}
	hits := make([]SectionTrackHit, 0, len(tracks))
	for _, t := range tracks {
		m := metas[t.ID]
		h := SectionTrackHit{Track: t, SectionID: m.secID, SectionName: secNames[m.secID]}
		if channel[m.secID] {
			if asCard[m.secID] == nil {
				asCard[m.secID] = basesAsCards(secBases[m.secID])
			}
			h.Group, _ = groupSegmentsForPath(m.path, secBases[m.secID], asCard[m.secID])
		}
		hits = append(hits, h)
	}
	return folders, hits, nil
}

// searchVideoItems / searchVideoContainers query the new unified video model.
func (s *Store) searchVideoItems(ctx context.Context, q string, limit int, exact bool) ([]VideoItem, error) {
	// alt_titles ищутся и в точном режиме (морфологию покрывает tsv).
	join, cond, order := ftsParts(exact, "search_tsv", "title", "alt_titles")
	rows, err := s.pool.Query(ctx, `
		SELECT id, container_id, title, ordinal, year, duration_seconds, poster_path, description
		FROM video_item`+join+`
		WHERE deleted_at IS NULL AND `+cond+`
		ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoItem{}
	for rows.Next() {
		var v VideoItem
		if err := rows.Scan(&v.ID, &v.ContainerID, &v.Title, &v.Ordinal, &v.Year, &v.DurationSeconds, &v.PosterPath, &v.Description); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func (s *Store) searchVideoContainers(ctx context.Context, q string, limit int) ([]VideoContainer, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, parent_id, level, label, title, ordinal, cover_id FROM video_container
		WHERE title ILIKE $1 ESCAPE '\' OR source_title ILIKE $1 ESCAPE '\'
		ORDER BY title LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []VideoContainer{}
	for rows.Next() {
		var c VideoContainer
		if err := rows.Scan(&c.ID, &c.ParentID, &c.Level, &c.Label, &c.Title, &c.Ordinal, &c.CoverID); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (s *Store) searchArtists(ctx context.Context, q string, limit int, exact bool) ([]Artist, error) {
	join, cond, order := ftsParts(exact, "search_tsv", "name")
	// has_image + a cover fallback ride along — without them the search page
	// rendered every artist as a letter circle even when a portrait existed.
	rows, err := s.pool.Query(ctx, `
		SELECT id, name, sort_name, bio, created_at, has_image,
			COALESCE(
				(SELECT al.id FROM albums al WHERE al.artist_id = artists.id ORDER BY al.year DESC NULLS LAST LIMIT 1),
				(SELECT aa.album_id FROM album_artists aa WHERE aa.artist_id = artists.id LIMIT 1)
			)
		FROM artists`+join+`
		WHERE `+cond+catalogArtistFilter+` ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Artist{}
	for rows.Next() {
		var a Artist
		if err := rows.Scan(&a.ID, &a.Name, &a.SortName, &a.Bio, &a.CreatedAt, &a.HasImage, &a.CoverAlbumID); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, nil
}

func (s *Store) searchAlbums(ctx context.Context, q string, limit int, exact bool) ([]Album, error) {
	join, cond, order := ftsParts(exact, "al.search_tsv", "al.title", "ar.name")
	rows, err := s.pool.Query(ctx, `
		SELECT al.id, al.title, al.artist_id, ar.name, al.year, al.genre_id, al.cover_path, al.description, al.created_at,
			(SELECT COALESCE(json_agg(json_build_object('id', ar3.id, 'name', ar3.name) ORDER BY aa.position), '[]') FROM album_artists aa JOIN artists ar3 ON ar3.id = aa.artist_id WHERE aa.album_id = al.id)
		FROM albums al LEFT JOIN artists ar ON ar.id = al.artist_id`+join+`
		WHERE `+cond+` AND EXISTS (SELECT 1 FROM tracks t WHERE t.album_id = al.id AND t.section_id IS NULL AND t.deleted_at IS NULL) ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanAlbums(rows)
}

func (s *Store) searchTracks(ctx context.Context, q, uid string, limit int, exact bool) ([]Track, error) {
	join, cond, order := ftsParts(exact, "t.search_tsv", "t.title", "ar.name", "al.title")
	rows, err := s.pool.Query(ctx, trackSelect+join+`
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL AND `+cond+`
		  AND NOT EXISTS (SELECT 1 FROM dislikes d WHERE d.track_id = t.id AND d.user_id = $2)
		ORDER BY `+order+` LIMIT $3`, q, uid, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	tracks, err := scanTracks(rows)
	if err != nil {
		return nil, err
	}
	s.markFavorites(ctx, uid, tracks)
	return tracks, nil
}

func (s *Store) searchMovies(ctx context.Context, q string, limit int, exact bool) ([]Movie, error) {
	join, cond, order := ftsParts(exact, "search_tsv", "title")
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
		FROM movies`+join+`
		WHERE deleted_at IS NULL AND `+cond+` ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMovies(rows)
}

func (s *Store) searchSeries(ctx context.Context, q string, limit int, exact bool) ([]Series, error) {
	join, cond, order := ftsParts(exact, "search_tsv", "title")
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, description, poster_path, created_at
		FROM series`+join+`
		WHERE `+cond+` ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Series{}
	for rows.Next() {
		var se Series
		if err := rows.Scan(&se.ID, &se.Title, &se.Description, &se.PosterPath, &se.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, se)
	}
	return out, nil
}

// suggest returns quick autocomplete strings via trigram similarity.
// EpisodeHit is a search result for a single episode (with its series for links).
type EpisodeHit struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	SeriesID string `json:"series_id"`
	Series   string `json:"series_title"`
	Season   int    `json:"season"`
	Number   int    `json:"number"`
}

func (s *Store) searchEpisodes(ctx context.Context, q string, limit int, exact bool) ([]EpisodeHit, error) {
	join, cond, order := ftsParts(exact, "e.search_tsv", "e.title")
	rows, err := s.pool.Query(ctx, `
		SELECT e.id, e.title, se.series_id, sr.title, se.number, e.number
		FROM episodes e
		JOIN seasons se ON se.id = e.season_id
		JOIN series sr ON sr.id = se.series_id`+join+`
		WHERE e.deleted_at IS NULL AND `+cond+`
		ORDER BY `+order+` LIMIT $2`, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EpisodeHit{}
	for rows.Next() {
		var h EpisodeHit
		if err := rows.Scan(&h.ID, &h.Title, &h.SeriesID, &h.Series, &h.Season, &h.Number); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (s *Store) suggest(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]interface{}{"suggestions": []string{}})
		return
	}
	// Per-table trigram-operator form: % and <-> use the gist trgm indexes, so
	// each keystroke probes indexes instead of computing similarity() over every
	// row of three tables. Prefix ILIKE keeps short-query matches the % operator
	// misses below its similarity threshold.
	rows, err := s.pool.Query(r.Context(), `
		SELECT name FROM (
			(SELECT name, name <-> $1 AS dist FROM artists
			 WHERE name % $1 OR name ILIKE $1 || '%' ORDER BY name <-> $1 LIMIT 10)
			UNION ALL
			(SELECT title, title <-> $1 FROM albums
			 WHERE title % $1 OR title ILIKE $1 || '%' ORDER BY title <-> $1 LIMIT 10)
			UNION ALL
			(SELECT title, title <-> $1 FROM video_item
			 WHERE deleted_at IS NULL AND (title % $1 OR title ILIKE $1 || '%')
			 ORDER BY title <-> $1 LIMIT 10)
		) x ORDER BY dist LIMIT 10`, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, name)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"suggestions": out})
}

// ── Home sections ──────────────────────────────────────────────────

func (s *Store) sectionRecentAdded(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(atoiOr(r.URL.Query().Get("limit"), 50))
	ctx := r.Context()
	if r.URL.Query().Get("type") == "video" {
		rows, err := s.pool.Query(ctx, `SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
			FROM movies WHERE deleted_at IS NULL ORDER BY created_at DESC LIMIT $1`, limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		defer rows.Close()
		out, _ := scanMovies(rows)
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
		return
	}
	rows, err := s.pool.Query(ctx, trackSelect+` WHERE t.deleted_at IS NULL AND t.section_id IS NULL ORDER BY t.created_at DESC LIMIT $1`, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, _ := scanTracks(rows)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) sectionRecentPlayed(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(atoiOr(r.URL.Query().Get("limit"), 50))
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), trackSelect+`
		JOIN (SELECT track_id, max(started_at) AS last FROM listening_events WHERE user_id=$1 GROUP BY track_id) le
		  ON le.track_id = t.id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL ORDER BY le.last DESC LIMIT $2`, uid, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, _ := scanTracks(rows)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) sectionMostPlayed(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(atoiOr(r.URL.Query().Get("limit"), 50))
	uid := userID(r)
	rows, err := s.pool.Query(r.Context(), trackSelect+`
		JOIN (SELECT track_id, count(*) AS plays FROM listening_events WHERE user_id=$1 AND completed=true GROUP BY track_id) le
		  ON le.track_id = t.id
		WHERE t.deleted_at IS NULL AND t.section_id IS NULL ORDER BY le.plays DESC LIMIT $2`, uid, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, _ := scanTracks(rows)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func (s *Store) sectionRandom(w http.ResponseWriter, r *http.Request) {
	limit := clampLimit(atoiOr(r.URL.Query().Get("limit"), 50))
	ctx := r.Context()
	if r.URL.Query().Get("type") == "video" {
		rows, err := s.pool.Query(ctx, `SELECT id, title, year, genre_id, duration_seconds, description, poster_path, created_at
			FROM movies WHERE deleted_at IS NULL ORDER BY random() LIMIT $1`, limit)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		defer rows.Close()
		out, _ := scanMovies(rows)
		writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
		return
	}
	rows, err := s.pool.Query(ctx, trackSelect+` WHERE t.deleted_at IS NULL AND t.section_id IS NULL ORDER BY random() LIMIT $1`, limit)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	out, _ := scanTracks(rows)
	writeJSON(w, http.StatusOK, map[string]interface{}{"data": out})
}

func clampLimit(n int) int {
	if n <= 0 {
		return 50
	}
	if n > maxLimit {
		return maxLimit
	}
	return n
}
