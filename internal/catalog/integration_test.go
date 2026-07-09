//go:build integration

package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/dok/madok-media/internal/auth"
	"github.com/dok/madok-media/internal/config"
	"github.com/dok/madok-media/internal/middleware"
	"github.com/go-chi/chi/v5"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const dsn = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

type env struct {
	srv        *httptest.Server
	pool       *pgxpool.Pool
	token      string
	uid        string
	adminToken string
}

func setup(t *testing.T) *env {
	t.Helper()
	if m, err := migrate.New("file://../../migrations", dsn); err != nil {
		t.Fatalf("migrator: %v", err)
	} else if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("migrate: %v", err)
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Skipf("postgres unreachable: %v", err)
	}
	pool.Exec(ctx, `TRUNCATE tracks, albums, artists, genres, dislikes, favorites, sessions, users RESTART IDENTITY CASCADE`)

	log := slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelError}))

	var uid string
	hash, _ := auth.Hash("password1234")
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password_hash, role, is_active) VALUES ('u','`+hash+`','user',true) RETURNING id`).Scan(&uid); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	ss := auth.NewSessionStore(pool, log, time.Hour)
	token, err := ss.Create(ctx, uid, "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("session: %v", err)
	}
	var adminUID string
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password_hash, role, is_active) VALUES ('adm','`+hash+`','admin',true) RETURNING id`).Scan(&adminUID); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	adminToken, err := ss.Create(ctx, adminUID, "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("admin session: %v", err)
	}

	h := auth.NewHandler(auth.NewUserStore(pool, log), ss, auth.NewInviteStore(pool, log, time.Hour),
		auth.NewSettingsStore(pool, log), middleware.NewRateLimiter(log, 100, 100, 1000, 5, time.Minute), log, &config.Config{})

	store := NewStore(pool, log)
	r := chi.NewRouter()
	r.Group(func(cr chi.Router) {
		cr.Use(h.RequireAuth)
		store.Routes(cr)
	})
	// Admin surface behind the real admin gate, mirroring cmd/server wiring.
	r.Group(func(cr chi.Router) {
		cr.Use(h.RequireAuth, h.RequireAdmin)
		store.AdminRoutes(cr)
	})
	srv := httptest.NewServer(r)
	t.Cleanup(func() { srv.Close(); pool.Close() })
	return &env{srv: srv, pool: pool, token: token, uid: uid, adminToken: adminToken}
}

func (e *env) get(t *testing.T, path, token string) (*http.Response, map[string]interface{}) {
	t.Helper()
	req, _ := http.NewRequest("GET", e.srv.URL+path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("get %s: %v", path, err)
	}
	var m map[string]interface{}
	json.NewDecoder(resp.Body).Decode(&m)
	resp.Body.Close()
	return resp, m
}

func (e *env) doJSON(t *testing.T, method, path, token string, body interface{}) int {
	t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, e.srv.URL+path, bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (e *env) do(t *testing.T, method, path, token string) int {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, path, err)
	}
	resp.Body.Close()
	return resp.StatusCode
}

func (e *env) seedMusic(t *testing.T) (artistID, albumID string, ids map[string]string) {
	t.Helper()
	ctx := context.Background()
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Кино') RETURNING id`).Scan(&artistID)
	e.pool.QueryRow(ctx, `INSERT INTO albums (title, artist_id) VALUES ('Группа крови', $1) RETURNING id`, artistID).Scan(&albumID)
	ids = map[string]string{}
	for _, title := range []string{"Звезда по имени Солнце", "Спокойная ночь", "Дизлайк трек"} {
		var id string
		e.pool.QueryRow(ctx, `INSERT INTO tracks (path, title, artist_id, album_id) VALUES ($1,$2,$3,$4) RETURNING id`,
			"/m/"+title+".flac", title, artistID, albumID).Scan(&id)
		ids[title] = id
	}
	return
}

func TestRequiresAuth(t *testing.T) {
	e := setup(t)
	resp, _ := e.get(t, "/api/v1/tracks", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("no token: got %d, want 401", resp.StatusCode)
	}
	resp, _ = e.get(t, "/api/v1/tracks", e.token)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("with token: got %d, want 200", resp.StatusCode)
	}
}

func TestDislikeFilterAndAtomicUnfavorite(t *testing.T) {
	e := setup(t)
	_, albumID, ids := e.seedMusic(t)
	disliked := ids["Дизлайк трек"]

	// Favorite then dislike → must leave favorites atomically.
	if code := e.do(t, "POST", "/api/v1/favorites/tracks/"+disliked, e.token); code != http.StatusOK {
		t.Fatalf("favorite: %d", code)
	}
	if code := e.do(t, "POST", "/api/v1/dislikes/tracks/"+disliked, e.token); code != http.StatusOK {
		t.Fatalf("dislike: %d", code)
	}

	var favCount int
	e.pool.QueryRow(context.Background(), `SELECT count(*) FROM favorites WHERE track_id=$1`, disliked).Scan(&favCount)
	if favCount != 0 {
		t.Errorf("disliking a track must remove it from favorites; favorites=%d", favCount)
	}

	// /tracks must exclude the disliked track.
	_, m := e.get(t, "/api/v1/tracks", e.token)
	if containsTrack(m["data"], disliked) {
		t.Error("disliked track appears in /tracks")
	}
	if total := int(m["total"].(float64)); total != 2 {
		t.Errorf("/tracks total = %d, want 2 (3 seeded - 1 disliked)", total)
	}

	// /albums/{id} tracks must exclude it.
	_, am := e.get(t, "/api/v1/albums/"+albumID, e.token)
	if containsTrack(am["tracks"], disliked) {
		t.Error("disliked track appears in album tracks")
	}

	// include_disliked=true brings it back.
	_, m2 := e.get(t, "/api/v1/tracks?include_disliked=true", e.token)
	if !containsTrack(m2["data"], disliked) {
		t.Error("include_disliked=true should show the disliked track")
	}
}

func TestRussianSearch(t *testing.T) {
	e := setup(t)
	_, _, ids := e.seedMusic(t)
	// Morphology: query "солнца" should match the track titled "...Солнце".
	_, m := e.get(t, "/api/v1/search?q=солнца&type=track", e.token)
	if !containsTrack(m["tracks"], ids["Звезда по имени Солнце"]) {
		t.Errorf("russian morphology search failed; got %v", m["tracks"])
	}
	// Disliked tracks must not appear in search.
	e.do(t, "POST", "/api/v1/dislikes/tracks/"+ids["Спокойная ночь"], e.token)
	_, m2 := e.get(t, "/api/v1/search?q=ночь&type=track", e.token)
	if containsTrack(m2["tracks"], ids["Спокойная ночь"]) {
		t.Error("disliked track appears in search results")
	}
}

// TestMusicHomeGenreTasteRank: albums inside a genre block on the music home
// are ranked toward the user's taste with jitter — the album whose artist the
// user plays and likes must always come first (taste terms cap at 2.5 vs
// jitter's [0,1)), while the no-signal tail reshuffles between requests.
func TestMusicHomeGenreTasteRank(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	var genreID string
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('Рок') RETURNING id`).Scan(&genreID)

	seedAlbum := func(artist, album string) (albumID, trackID string) {
		var artistID string
		e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ($1) RETURNING id`, artist).Scan(&artistID)
		e.pool.QueryRow(ctx, `INSERT INTO albums (title, artist_id, genre_id) VALUES ($1,$2,$3) RETURNING id`,
			album, artistID, genreID).Scan(&albumID)
		e.pool.QueryRow(ctx, `INSERT INTO tracks (path, title, artist_id, album_id, genre_id) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			"/m/"+artist+"/"+album+".flac", album, artistID, albumID, genreID).Scan(&trackID)
		return
	}

	favAlbum, favTrack := seedAlbum("Кино", "Группа крови")
	for _, a := range []string{"А", "Б", "В", "Г", "Д"} {
		seedAlbum("Артист "+a, "Альбом "+a)
	}

	for i := 0; i < 5; i++ {
		e.pool.Exec(ctx, `INSERT INTO listening_events (user_id, track_id, played_seconds, completed) VALUES ($1,$2,180,true)`,
			e.uid, favTrack)
	}
	if code := e.do(t, "POST", "/api/v1/favorites/tracks/"+favTrack, e.token); code != http.StatusOK {
		t.Fatalf("favorite: %d", code)
	}

	genreAlbums := func() []string {
		_, m := e.get(t, "/api/v1/music/home", e.token)
		blocks, _ := m["genres"].([]interface{})
		if len(blocks) == 0 {
			t.Fatal("no genre blocks on music home")
		}
		albums, _ := blocks[0].(map[string]interface{})["albums"].([]interface{})
		if len(albums) != 6 {
			t.Fatalf("genre block albums = %d, want 6", len(albums))
		}
		ids := make([]string, 0, len(albums))
		for _, a := range albums {
			ids = append(ids, a.(map[string]interface{})["id"].(string))
		}
		return ids
	}

	tails := map[string]bool{}
	for i := 0; i < 8; i++ {
		ids := genreAlbums()
		if ids[0] != favAlbum {
			t.Fatalf("run %d: first album = %s, want the favoured %s", i, ids[0], favAlbum)
		}
		tails[strings.Join(ids[1:], ",")] = true
	}
	// 5 no-signal albums → 120 permutations; 8 identical draws ≈ impossible.
	if len(tails) < 2 {
		t.Error("tail order never changed across 8 requests — jitter is not applied")
	}
}

// TestGenreMap: nodes carry track/artist counts and the user's plays; an
// artist with tracks in two genres produces exactly one edge between them,
// weighted by the smaller genre's artist pool.
func TestGenreMap(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	var rockID, jazzID string
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('Рок') RETURNING id`).Scan(&rockID)
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('Джаз') RETURNING id`).Scan(&jazzID)

	seedTrack := func(artistID, genreID, title string) string {
		var id string
		e.pool.QueryRow(ctx, `INSERT INTO tracks (path, title, artist_id, genre_id) VALUES ($1,$2,$3,$4) RETURNING id`,
			"/m/"+title+".flac", title, artistID, genreID).Scan(&id)
		return id
	}
	var spanning, rockOnly string
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('На стыке') RETURNING id`).Scan(&spanning)
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Чистый рок') RETURNING id`).Scan(&rockOnly)
	trackID := seedTrack(spanning, rockID, "р1")
	seedTrack(spanning, jazzID, "д1")
	seedTrack(rockOnly, rockID, "р2")
	e.pool.Exec(ctx, `INSERT INTO listening_events (user_id, track_id, played_seconds, completed) VALUES ($1,$2,120,true)`,
		e.uid, trackID)

	_, m := e.get(t, "/api/v1/genres/map", e.token)
	nodes, _ := m["nodes"].([]interface{})
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
	byName := map[string]map[string]interface{}{}
	for _, raw := range nodes {
		n := raw.(map[string]interface{})
		byName[n["name"].(string)] = n
	}
	rock := byName["Рок"]
	if rock == nil || int(rock["tracks"].(float64)) != 2 || int(rock["artists"].(float64)) != 2 {
		t.Errorf("rock node = %v, want 2 tracks / 2 artists", rock)
	}
	if int(rock["user_plays"].(float64)) != 1 {
		t.Errorf("rock user_plays = %v, want 1", rock["user_plays"])
	}

	edges, _ := m["edges"].([]interface{})
	if len(edges) != 1 {
		t.Fatalf("edges = %d, want 1 (the spanning artist)", len(edges))
	}
	ed := edges[0].(map[string]interface{})
	if int(ed["shared"].(float64)) != 1 {
		t.Errorf("edge shared = %v, want 1", ed["shared"])
	}
	// Jazz has 1 artist, rock 2 → weight = shared / min = 1/1.
	if w := ed["weight"].(float64); w != 1.0 {
		t.Errorf("edge weight = %v, want 1.0", w)
	}

	// ── Admin link overrides ────────────────────────────────────────────
	var electroID string
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('Электроника') RETURNING id`).Scan(&electroID)
	var loner string
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Одиночка') RETURNING id`).Scan(&loner)
	seedTrack(loner, electroID, "э1")

	// Non-admin must be rejected by the gate.
	if code := e.doJSON(t, "PUT", "/api/v1/admin/genres/links", e.token,
		map[string]interface{}{"a": rockID, "b": jazzID, "mode": "hide"}); code != http.StatusForbidden {
		t.Errorf("non-admin override: got %d, want 403", code)
	}
	// Hide the auto edge, add a manual one to the isolated genre.
	if code := e.doJSON(t, "PUT", "/api/v1/admin/genres/links", e.adminToken,
		map[string]interface{}{"a": rockID, "b": jazzID, "mode": "hide"}); code != http.StatusNoContent {
		t.Fatalf("hide link: %d", code)
	}
	if code := e.doJSON(t, "PUT", "/api/v1/admin/genres/links", e.adminToken,
		map[string]interface{}{"a": rockID, "b": electroID, "mode": "add", "weight": 0.9}); code != http.StatusNoContent {
		t.Fatalf("add link: %d", code)
	}

	_, m2 := e.get(t, "/api/v1/genres/map", e.token)
	kind := map[string]map[string]interface{}{} // "hidden"/"manual" → edge
	for _, raw := range m2["edges"].([]interface{}) {
		ed := raw.(map[string]interface{})
		if ed["hidden"] == true {
			kind["hidden"] = ed
		}
		if ed["manual"] == true && ed["hidden"] != true {
			kind["manual"] = ed
		}
	}
	if kind["hidden"] == nil {
		t.Error("hidden override not reflected in map edges")
	}
	if mn := kind["manual"]; mn == nil {
		t.Error("manual link missing from map edges")
	} else if w := mn["weight"].(float64); w < 0.89 || w > 0.91 {
		t.Errorf("manual link weight = %v, want 0.9", w)
	}

	// Reset the hide → the auto edge is live again.
	if code := e.do(t, "DELETE", "/api/v1/admin/genres/links?a="+rockID+"&b="+jazzID, e.adminToken); code != http.StatusNoContent {
		t.Fatalf("reset link: %d", code)
	}
	_, m3 := e.get(t, "/api/v1/genres/map", e.token)
	for _, raw := range m3["edges"].([]interface{}) {
		if ed := raw.(map[string]interface{}); ed["hidden"] == true {
			t.Errorf("edge still hidden after reset: %v", ed)
		}
	}
}

// TestVideoContinueRow: «Продолжить просмотр» reads the player's resume
// positions (video_resume_positions), not watched_items — the latter is only
// written at the ~90% mark, which kept the row permanently empty.
func TestVideoContinueRow(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.pool.Exec(ctx, `TRUNCATE video_item, video_resume_positions, watched_items CASCADE`)

	var secID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO sections (name, domain) VALUES ('Фильмы', 'video') RETURNING id`).Scan(&secID); err != nil {
		t.Fatalf("seed section: %v", err)
	}
	seedItem := func(title string, dur interface{}) string {
		var id string
		if err := e.pool.QueryRow(ctx, `INSERT INTO video_item (section_id, path, title, duration_seconds) VALUES ($1,$2,$3,$4) RETURNING id`,
			secID, "/v/"+title+".mkv", title, dur).Scan(&id); err != nil {
			t.Fatalf("seed item: %v", err)
		}
		return id
	}
	inProgress := seedItem("На середине", 600.0)
	noDur := seedItem("Без длительности", nil)
	almostDone := seedItem("Досмотрен почти", 600.0)
	untouched := seedItem("Не начат", 600.0)

	put := func(id string, pos float64) {
		if _, err := e.pool.Exec(ctx, `INSERT INTO video_resume_positions (user_id, media_type, media_id, position_seconds) VALUES ($1,'item',$2,$3)`,
			e.uid, id, pos); err != nil {
			t.Fatalf("seed resume: %v", err)
		}
	}
	put(inProgress, 120)
	put(noDur, 42)
	put(almostDone, 590) // >95% → не «недосмотрен»

	_, m := e.get(t, "/api/v1/video/home", e.token)
	ids := map[string]bool{}
	cont, _ := m["continue"].([]interface{})
	for _, raw := range cont {
		ids[raw.(map[string]interface{})["id"].(string)] = true
	}
	if !ids[inProgress] || !ids[noDur] {
		t.Errorf("continue row must include in-progress items; got %v", ids)
	}
	if ids[almostDone] || ids[untouched] {
		t.Errorf("continue row must skip finished/untouched items; got %v", ids)
	}

	// Отметка «просмотрено» (пишется пакетом history) убирает тайтл из ряда.
	if _, err := e.pool.Exec(ctx, `INSERT INTO watched_items (user_id, item_id, position_seconds) VALUES ($1,$2,480)`,
		e.uid, inProgress); err != nil {
		t.Fatalf("mark watched: %v", err)
	}
	_, m2 := e.get(t, "/api/v1/video/home", e.token)
	for _, raw := range m2["continue"].([]interface{}) {
		if raw.(map[string]interface{})["id"] == inProgress {
			t.Error("watched item still in continue row")
		}
	}
}

// TestPlaylistLikeFeedsTaste: лайк плейлиста подмешивает его треки во
// вкусовые подсчёты (жанровые блоки главной без единого прослушивания и
// избранного), а прослушивания с контекстом плейлиста дают top_playlists.
func TestPlaylistLikeFeedsTaste(t *testing.T) {
	e := setup(t)
	ctx := context.Background()

	var genreID, artistID, trackID, plID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('Эмбиент') RETURNING id`).Scan(&genreID); err != nil {
		t.Fatal(err)
	}
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('Тишина') RETURNING id`).Scan(&artistID)
	var albumID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO albums (title, artist_id, genre_id)
		VALUES ('Шёпот', $1, $2) RETURNING id`, artistID, genreID).Scan(&albumID); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO tracks (path, title, artist_id, album_id, genre_id)
		VALUES ('/m/amb.flac','Тихо',$1,$2,$3) RETURNING id`, artistID, albumID, genreID).Scan(&trackID); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO playlists (owner_id, name) VALUES ($1,'Лайкнутый') RETURNING id`,
		e.uid).Scan(&plID); err != nil {
		t.Fatal(err)
	}
	e.pool.Exec(ctx, `INSERT INTO playlist_tracks (playlist_id, track_id, position) VALUES ($1,$2,0)`, plID, trackID)
	e.pool.Exec(ctx, `INSERT INTO playlist_likes (user_id, playlist_id) VALUES ($1,$2)`, e.uid, plID)

	_, m := e.get(t, "/api/v1/music/home", e.token)
	found := false
	for _, raw := range m["genres"].([]interface{}) {
		if raw.(map[string]interface{})["name"] == "Эмбиент" {
			found = true
		}
	}
	if !found {
		t.Errorf("жанр лайкнутого плейлиста не попал в блоки главной: %v", m["genres"])
	}

	// Прослушивание в контексте плейлиста → top_playlists.
	e.pool.Exec(ctx, `INSERT INTO listening_events (user_id, track_id, context_type, context_id, played_seconds)
		VALUES ($1,$2,'playlist',$3,60)`, e.uid, trackID, plID)
	_, m2 := e.get(t, "/api/v1/music/home", e.token)
	tops, _ := m2["top_playlists"].([]interface{})
	if len(tops) != 1 || tops[0].(map[string]interface{})["id"] != plID {
		t.Errorf("top_playlists = %v, want [%s]", tops, plID)
	}
}

// TestSearchExactAndMore: запрос в кавычках ищет точную подстроку без
// морфологии (с игнором регистра), а при переполнении группы приходит
// more[группа]=true и type-страница отдаёт всё.
func TestSearchExactAndMore(t *testing.T) {
	e := setup(t)
	_, _, ids := e.seedMusic(t)
	ctx := context.Background()

	// «окойная» — середина слова: морфология такое не находит, точный режим обязан.
	_, plain := e.get(t, "/api/v1/search?q="+url.QueryEscape("окойная")+"&type=track", e.token)
	if containsTrack(plain["tracks"], ids["Спокойная ночь"]) {
		t.Skip("морфология неожиданно нашла подстроку — тест не показателен")
	}
	_, exact := e.get(t, "/api/v1/search?q="+url.QueryEscape(`"окойнАЯ"`)+"&type=track", e.token)
	if !containsTrack(exact["tracks"], ids["Спокойная ночь"]) {
		t.Errorf("точный поиск в кавычках не нашёл подстроку: %v", exact["tracks"])
	}

	// Переполнение группы: 25 треков «Дубль …» при лимите 20.
	for i := 0; i < 25; i++ {
		e.pool.Exec(ctx, `INSERT INTO tracks (path, title) VALUES ($1, $2)`,
			fmt.Sprintf("/m/dup%d.flac", i), fmt.Sprintf("Дубль %02d", i))
	}
	_, m := e.get(t, "/api/v1/search?q="+url.QueryEscape("Дубль"), e.token)
	if n := len(m["tracks"].([]interface{})); n != 20 {
		t.Errorf("группа должна быть обрезана лимитом: %d", n)
	}
	if more, _ := m["more"].(map[string]interface{}); more["tracks"] != true {
		t.Errorf("ожидался more.tracks=true: %v", m["more"])
	}
	_, all := e.get(t, "/api/v1/search?q="+url.QueryEscape("Дубль")+"&type=track&limit=500", e.token)
	if n := len(all["tracks"].([]interface{})); n != 25 {
		t.Errorf("type-страница должна отдать все 25, got %d", n)
	}
}

// TestAltTitlesSearchable: альтернативные названия видеотайтла ищутся и
// морфологией (tsv), и точным режимом в кавычках, но публично не отдаются —
// поле видит только админ.
func TestAltTitlesSearchable(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	e.pool.Exec(ctx, `TRUNCATE video_item CASCADE`)
	var secID, itemID string
	if err := e.pool.QueryRow(ctx, `INSERT INTO sections (name, domain) VALUES ('Кино','video') RETURNING id`).Scan(&secID); err != nil {
		t.Fatal(err)
	}
	if err := e.pool.QueryRow(ctx, `INSERT INTO video_item (section_id, path, title, alt_titles)
		VALUES ($1,'/v/inception.mkv','Начало','Inception; Внедрение') RETURNING id`, secID).Scan(&itemID); err != nil {
		t.Fatal(err)
	}

	hasItem := func(m map[string]interface{}) bool {
		arr, _ := m["video_items"].([]interface{})
		for _, raw := range arr {
			if raw.(map[string]interface{})["id"] == itemID {
				return true
			}
		}
		return false
	}
	_, byTsv := e.get(t, "/api/v1/search?q=Inception", e.token)
	if !hasItem(byTsv) {
		t.Errorf("морфологический поиск по alt_titles не нашёл тайтл: %v", byTsv["video_items"])
	}
	_, byExact := e.get(t, "/api/v1/search?q="+url.QueryEscape(`"недрен"`), e.token)
	if !hasItem(byExact) {
		t.Errorf("точный поиск по alt_titles не нашёл тайтл: %v", byExact["video_items"])
	}

	_, pub := e.get(t, "/api/v1/items/"+itemID, e.token)
	if _, ok := pub["alt_titles"]; ok {
		t.Error("alt_titles не должны отдаваться обычному пользователю")
	}
	_, adm := e.get(t, "/api/v1/items/"+itemID, e.adminToken)
	if adm["alt_titles"] != "Inception; Внедрение" {
		t.Errorf("админ должен видеть alt_titles, got %v", adm["alt_titles"])
	}
}

// TestTrackFavoriteFlag: списки треков несут favorite для текущего юзера
// (для сердечка в TrackList).
func TestTrackFavoriteFlag(t *testing.T) {
	e := setup(t)
	_, albumID, ids := e.seedMusic(t)
	fav := ids["Звезда по имени Солнце"]
	if code := e.do(t, "POST", "/api/v1/favorites/tracks/"+fav, e.token); code != http.StatusOK {
		t.Fatalf("favorite: %d", code)
	}
	// /tracks помечает лайкнутый трек.
	_, m := e.get(t, "/api/v1/tracks", e.token)
	flag := map[string]bool{}
	for _, raw := range m["data"].([]interface{}) {
		tr := raw.(map[string]interface{})
		flag[tr["id"].(string)] = tr["favorite"] == true
	}
	if !flag[fav] {
		t.Errorf("лайкнутый трек не помечен favorite в /tracks")
	}
	if flag[ids["Спокойная ночь"]] {
		t.Errorf("нелайкнутый трек помечен favorite")
	}
	// Треки альбома тоже.
	_, am := e.get(t, "/api/v1/albums/"+albumID, e.token)
	for _, raw := range am["tracks"].([]interface{}) {
		tr := raw.(map[string]interface{})
		if tr["id"] == fav && tr["favorite"] != true {
			t.Errorf("favorite не проставлен в треках альбома")
		}
	}
}

// TestWaveConnectivity: волна уважает BPM-окно настроения, не повторяет
// исключённое и тяготеет к жанру предыдущего трека (связность). Проверяем
// статистически: из смеси «рок 120bpm» и «эмбиент 70bpm» при last=рок волна
// в большинстве бросков остаётся в роке.
func TestWaveConnectivity(t *testing.T) {
	e := setup(t)
	ctx := context.Background()
	var rockG, ambG, aRock, aAmb string
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('РокВолна') RETURNING id`).Scan(&rockG)
	e.pool.QueryRow(ctx, `INSERT INTO genres (name) VALUES ('ЭмбиентВолна') RETURNING id`).Scan(&ambG)
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('РокГруппа') RETURNING id`).Scan(&aRock)
	e.pool.QueryRow(ctx, `INSERT INTO artists (name) VALUES ('ЭмбиентГруппа') RETURNING id`).Scan(&aAmb)
	mk := func(title, artist, genre string, bpm int) string {
		var id string
		e.pool.QueryRow(ctx, `INSERT INTO tracks (path, title, artist_id, genre_id, bpm, duration_seconds)
			VALUES ($1,$2,$3,$4,$5,200) RETURNING id`,
			"/m/"+title+".flac", title, artist, genre, bpm).Scan(&id)
		return id
	}
	var rockIDs []string
	for i := 0; i < 8; i++ {
		rockIDs = append(rockIDs, mk(fmt.Sprintf("rock%d", i), aRock, rockG, 118+i))
	}
	for i := 0; i < 8; i++ {
		mk(fmt.Sprintf("amb%d", i), aAmb, ambG, 68+i)
	}
	seed := rockIDs[0]

	genreOf := func(id string) string {
		var g string
		e.pool.QueryRow(ctx, `SELECT genre_id FROM tracks WHERE id=$1`, id).Scan(&g)
		return g
	}

	// mood=work (85..140) — оба BPM-кластера проходят окно, выбор решает
	// связность жанра (genreShift к last-треку).
	sameGenre := 0
	const N = 12
	for i := 0; i < N; i++ {
		body := map[string]interface{}{
			"mood":            "work",
			"last_track_id":   seed,
			"last_completion": 0.7, // частичное → default shifts (держим жанр)
			"exclude":         []string{seed},
		}
		b, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/v1/wave/next", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+e.token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("wave: %v", err)
		}
		var m map[string]interface{}
		json.NewDecoder(resp.Body).Decode(&m)
		resp.Body.Close()
		tr, _ := m["track"].(map[string]interface{})
		if tr == nil {
			t.Fatalf("волна не вернула трек: %v", m)
		}
		id := tr["id"].(string)
		if id == seed {
			t.Fatalf("волна вернула исключённый трек")
		}
		if genreOf(id) == rockG {
			sameGenre++
		}
	}
	// Связность: подавляющее большинство должно остаться в жанре предыдущего.
	if sameGenre < 8 {
		t.Errorf("слабая связность жанра: только %d/%d в жанре предыдущего трека", sameGenre, N)
	}
}

// TestItemFramePreview: эндпоинт кадра-обложки извлекает JPEG из реального
// видеофайла (ffmpeg) на заданной доле хронометража.
func TestItemFramePreview(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	e := setup(t)
	ctx := context.Background()
	dir := t.TempDir()
	vid := dir + "/clip.mp4"
	if out, err := exec.Command("ffmpeg", "-y", "-f", "lavfi",
		"-i", "testsrc2=s=320x180:d=4", "-c:v", "libx264", "-preset", "ultrafast", vid).CombinedOutput(); err != nil {
		t.Fatalf("make video: %v\n%s", err, out)
	}
	var secID, itemID string
	e.pool.QueryRow(ctx, `INSERT INTO sections (name, domain) VALUES ('Кино','video') RETURNING id`).Scan(&secID)
	if err := e.pool.QueryRow(ctx, `INSERT INTO video_item (section_id, path, title, duration_seconds)
		VALUES ($1,$2,'Клип',4) RETURNING id`, secID, vid).Scan(&itemID); err != nil {
		t.Fatal(err)
	}

	req, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/admin/items/"+itemID+"/frame?at=0.25", nil)
	req.Header.Set("Authorization", "Bearer "+e.adminToken)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("frame: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("frame status %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("Content-Type = %q, want image/jpeg", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	// JPEG SOI-маркер + непустой кадр.
	if len(body) < 500 || body[0] != 0xFF || body[1] != 0xD8 {
		t.Errorf("не похоже на JPEG-кадр (%d байт)", len(body))
	}

	// Не-админ не должен иметь доступа.
	req2, _ := http.NewRequest("GET", e.srv.URL+"/api/v1/admin/items/"+itemID+"/frame", nil)
	req2.Header.Set("Authorization", "Bearer "+e.token)
	resp2, _ := http.DefaultClient.Do(req2)
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusForbidden {
		t.Errorf("не-админ: got %d, want 403", resp2.StatusCode)
	}
}

func containsTrack(data interface{}, id string) bool {
	arr, ok := data.([]interface{})
	if !ok {
		return false
	}
	for _, it := range arr {
		if m, ok := it.(map[string]interface{}); ok {
			if m["id"] == id {
				return true
			}
		}
	}
	return false
}
