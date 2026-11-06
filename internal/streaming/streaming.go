// Package streaming implements stage 06: session/token-protected delivery of
// audio (HTTP Range) and video (raw + on-the-fly HLS), subtitles, chapters and
// thumbnail sprite sheets.
package streaming

import (
	"context"
	"log/slog"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/dok/madok-media/internal/download"
	"github.com/dok/madok-media/internal/hdr"
	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Authenticator resolves a user from a request's session cookie or bearer token.
type Authenticator interface {
	Authenticate(r *http.Request) (string, bool)
}

// Store is the streaming HTTP layer.
type Store struct {
	pool     *pgxpool.Pool
	log      *slog.Logger
	auth     Authenticator
	secret   string
	tokenTTL time.Duration

	hls    *HLSManager
	thumbs *ThumbStore
}

func NewStore(pool *pgxpool.Pool, log *slog.Logger, auth Authenticator, secret, hlsDir, thumbDir string, hlsIdle time.Duration) *Store {
	return &Store{
		pool:     pool,
		log:      log,
		auth:     auth,
		secret:   secret,
		tokenTTL: 12 * time.Hour, // ТВ/Chromecast не имеют сессии: длинный фильм с паузами должен дожить до конца
		hls:      NewHLSManager(hlsDir, log, hlsIdle),
		thumbs:   NewThumbStore(thumbDir),
	}
}

// StartGC launches the HLS segment garbage collector.
func (s *Store) StartGC(ctx context.Context) { go s.hls.gcLoop(ctx) }

// HLSSessionCount reports active HLS sessions (for metrics).
func (s *Store) HLSSessionCount() int { return s.hls.Count() }

// Shutdown stops all HLS ffmpeg processes and clears segment directories.
func (s *Store) Shutdown() { s.hls.shutdown() }

// Routes registers streaming endpoints. play-url endpoints require a session;
// stream endpoints accept a signed token (in the path) OR a session.
func (s *Store) Routes(r chi.Router) {
	r.Get("/api/v1/audio/play-url/{id}", s.audioPlayURL)
	r.Get("/api/v1/audio/stream/{token}", s.audioStream)
	// Вариант с именем файла: часть DLNA-рендереров определяет контейнер по
	// расширению в URL; {name} игнорируется, id берётся из токена.
	r.Get("/api/v1/audio/stream/{token}/{name}", s.audioStream)

	r.Get("/api/v1/audio/download/{id}", s.audioDownload)
	r.Get("/api/v1/video/download/{media_type}/{id}", s.videoDownload)
	r.Get("/api/v1/albums/{id}/download", s.albumDownload)

	r.Get("/api/v1/video/play-url/{media_type}/{id}", s.videoPlayURL)
	r.Get("/api/v1/video/raw/{token}", s.videoRaw)
	r.Get("/api/v1/video/raw/{token}/{name}", s.videoRaw)
	r.Get("/api/v1/video/hls/{token}/index.m3u8", s.hlsIndex)
	r.Get("/api/v1/video/hls/{token}/{variant}/{segment}", s.hlsSegment)
	r.Delete("/api/v1/video/hls/{token}", s.hlsDelete)

	r.Get("/api/v1/video/subtitles/{media_type}/{media_id}", s.subtitleList)
	r.Get("/api/v1/video/subtitles/{media_type}/{media_id}/{track}", s.subtitleVTT)
	r.Get("/api/v1/video/chapters/{media_type}/{media_id}", s.chapters)
	r.Get("/api/v1/video/thumbnails/{media_type}/{name}", s.thumb)
}

// ── Authorization helpers ──────────────────────────────────────────

// mediaIDRe is the only shape a media id may have (UUID): the value reaches SQL
// and, for HLS, a filesystem path under HLS_DIR, so nothing else is accepted —
// neither as a bare id nor inside a play-url request.
var mediaIDRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// resolveID returns the media id from a path param that is either a signed
// token (preferred) or a raw UUID accompanied by a valid session.
func (s *Store) resolveID(r *http.Request, kind, param string) (string, bool) {
	tok := chi.URLParam(r, param)
	if id, ok := verifyToken(s.secret, kind, tok); ok {
		return id, true
	}
	if _, ok := s.auth.Authenticate(r); ok {
		// Token may be expired but the live session authorizes the request, so
		// recover the real id from it; otherwise accept the param as a bare id
		// only when it is a UUID.
		if id, ok := tokenID(s.secret, kind, tok); ok {
			return id, true
		}
		if mediaIDRe.MatchString(tok) {
			return strings.ToLower(tok), true
		}
	}
	return "", false
}

// В debian-slim нет /etc/mime.types, а встроенная таблица Go не знает
// медиа-расширений: mkv/flac отдавались как octet-stream, и DLNA-рендереры
// отказывались играть поток. Регистрируем сами.
func init() {
	for ext, ct := range map[string]string{
		".mkv": "video/x-matroska", ".mp4": "video/mp4", ".m4v": "video/mp4",
		".webm": "video/webm", ".avi": "video/x-msvideo", ".mov": "video/quicktime",
		".ts": "video/mp2t", ".wmv": "video/x-ms-wmv",
		".mp3": "audio/mpeg", ".flac": "audio/flac", ".m4a": "audio/mp4",
		".aac": "audio/aac", ".ogg": "audio/ogg", ".opus": "audio/opus",
		".wav": "audio/wav", ".wma": "audio/x-ms-wma",
		".m2ts": "video/mp2t", ".mpg": "video/mpeg", ".mpeg": "video/mpeg",
		".3gp": "video/3gpp", ".flv": "video/x-flv", ".ogv": "video/ogg",
		".mka": "audio/x-matroska", ".oga": "audio/ogg",
	} {
		_ = mime.AddExtensionType(ext, ct)
	}
}

// ── play-url ───────────────────────────────────────────────────────

func (s *Store) audioPlayURL(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	id := chi.URLParam(r, "id")
	if !mediaIDRe.MatchString(id) {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	exp := time.Now().Add(s.tokenTTL)
	tok := signToken(s.secret, "audio", id, exp)
	// mime файла — клиенту для DLNA-метаданных (обязан совпасть с Content-Type).
	ct := "audio/mpeg"
	if path, err := s.trackPath(r.Context(), id); err == nil {
		if m := mime.TypeByExtension(filepath.Ext(path)); m != "" {
			ct = m
		}
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"url":        "/api/v1/audio/stream/" + tok,
		"mime":       ct,
		"expires_at": exp.UTC().Format(time.RFC3339),
	})
}

func (s *Store) videoPlayURL(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	id := chi.URLParam(r, "id")
	if !mediaIDRe.MatchString(id) {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	exp := time.Now().Add(s.tokenTTL)
	tok := signToken(s.secret, "video", id, exp)
	// Build the scrubbing sprite in the background, in parallel with playback, so
	// the timeline preview is ready by the time the user hovers.
	ct := "video/mp4"
	var size int64
	var duration float64
	progressive := false
	var hinfo hdr.Info
	if path, dur, err := s.videoPathAndDuration(r.Context(), mtype, id); err == nil {
		if m := mime.TypeByExtension(filepath.Ext(path)); m != "" {
			ct = m
		}
		if fi, serr := os.Stat(path); serr == nil {
			size = fi.Size()
		}
		progressive = progressiveOK(path)
		hinfo = hdr.Detect(r.Context(), path)
		duration = dur
		s.thumbs.StartDetached(mtype, id, path, dur, func(gerr error) {
			s.log.Warn("sprite pre-generation failed", "id", id, "error", gerr)
		})
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"raw_url":    "/api/v1/video/raw/" + tok,
		"hls_url":    "/api/v1/video/hls/" + tok + "/index.m3u8",
		"mime":       ct,
		// Размер файла — клиенту решать: большой (нередко без faststart) лучше
		// сразу по HLS-сегментам, чем тянуть прогрессивно.
		"size":       size,
		// Тянется ли файл напрямую (faststart MP4, MKV) — тогда клиент играет
		// raw и при большом размере: HLS (MPEG-TS) теряет Dolby Vision.
		"progressive": progressive,
		// Динамический диапазон и профиль Dolby Vision — клиент сам решает,
		// потянет ли устройство (DV 5 без DV-декодера не показать: нет
		// совместимого слоя; DV 8.x можно играть как HEVC/HDR10).
		"hdr":        hinfo.Kind.Name(),
		"dv_profile": hinfo.DVProfile,
		// Длительность из БД — клиент считает таймлайн/перемотку сразу, не ждёт
		// разбора потока (у него duration приходит с задержкой/бесконечность).
		"duration":   duration,
		"expires_at": exp.UTC().Format(time.RFC3339),
	})
}

// ── Audio stream ───────────────────────────────────────────────────

func (s *Store) audioStream(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "audio", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	path, err := s.trackPath(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	serveFile(w, r, path)
}

// ── Video raw stream ───────────────────────────────────────────────

func (s *Store) videoRaw(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	path, _, err := s.videoPath(r.Context(), id)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	serveFile(w, r, path)
}

// ── Downloads (source files) ───────────────────────────────────────

func (s *Store) audioDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	path, err := s.trackPath(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "track not found")
		return
	}
	download.ServeFile(w, r, path)
}

func (s *Store) videoDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	path, err := s.videoPathByType(r.Context(), chi.URLParam(r, "media_type"), chi.URLParam(r, "id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	download.ServeFile(w, r, path)
}

// albumDownload zips every track file of an album.
func (s *Store) albumDownload(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	id := chi.URLParam(r, "id")
	var albumTitle string
	_ = s.pool.QueryRow(r.Context(), `SELECT title FROM albums WHERE id=$1`, id).Scan(&albumTitle)
	rows, err := s.pool.Query(r.Context(),
		`SELECT path FROM tracks WHERE album_id=$1 AND deleted_at IS NULL
		 ORDER BY disc_no NULLS FIRST, track_no NULLS FIRST, title`, id)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	var files []download.File
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		files = append(files, download.File{Path: filepath.FromSlash(p)})
	}
	if albumTitle == "" {
		albumTitle = "album"
	}
	download.ServeZip(w, r, albumTitle+".zip", files)
}

// ── Chapters ───────────────────────────────────────────────────────

func (s *Store) chapters(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	mid := chi.URLParam(r, "media_id")
	var rows pgx.Rows
	var err error
	if mtype == "item" {
		rows, err = s.pool.Query(r.Context(),
			`SELECT index, start_seconds, end_seconds FROM video_item_chapters
			 WHERE item_id=$1 ORDER BY index`, mid)
	} else {
		rows, err = s.pool.Query(r.Context(),
			`SELECT index, start_seconds, end_seconds FROM video_chapters
			 WHERE media_type=$1 AND media_id=$2 ORDER BY index`, mtype, mid)
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
		return
	}
	defer rows.Close()
	type chapter struct {
		Index        int      `json:"index"`
		StartSeconds float64  `json:"start_seconds"`
		EndSeconds   *float64 `json:"end_seconds,omitempty"`
	}
	out := []chapter{}
	for rows.Next() {
		var c chapter
		if err := rows.Scan(&c.Index, &c.StartSeconds, &c.EndSeconds); err != nil {
			writeErr(w, http.StatusInternalServerError, "db_error", err.Error())
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{"chapters": out})
}

// ── Path resolution ────────────────────────────────────────────────

func (s *Store) trackPath(ctx context.Context, id string) (string, error) {
	var path string
	err := s.pool.QueryRow(ctx, `SELECT path FROM tracks WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path)
	return filepath.FromSlash(path), err
}

func (s *Store) videoPath(ctx context.Context, id string) (string, string, error) {
	var path string
	err := s.pool.QueryRow(ctx, `SELECT path FROM movies WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path)
	if err == nil {
		return filepath.FromSlash(path), "movie", nil
	}
	if err != pgx.ErrNoRows {
		return "", "", err
	}
	err = s.pool.QueryRow(ctx, `SELECT path FROM episodes WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path)
	if err == nil {
		return filepath.FromSlash(path), "episode", nil
	}
	if err != pgx.ErrNoRows {
		return "", "", err
	}
	// Unified model.
	err = s.pool.QueryRow(ctx, `SELECT path FROM video_item WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path)
	if err != nil {
		return "", "", err
	}
	return filepath.FromSlash(path), "item", nil
}

func (s *Store) videoPathByType(ctx context.Context, mtype, id string) (string, error) {
	table := "movies"
	switch mtype {
	case "episode":
		table = "episodes"
	case "item":
		table = "video_item"
	}
	var path string
	err := s.pool.QueryRow(ctx, `SELECT path FROM `+table+` WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path)
	return filepath.FromSlash(path), err
}

// serveFile streams a file with Range support via http.ServeContent.
func serveFile(w http.ResponseWriter, r *http.Request, path string) {
	f, err := os.Open(path)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "file missing on disk")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "io_error", err.Error())
		return
	}
	if ct := mime.TypeByExtension(filepath.Ext(path)); ct != "" {
		w.Header().Set("Content-Type", ct)
	}
	w.Header().Set("Accept-Ranges", "bytes")
	w.Header().Set("Cache-Control", "private, no-cache")
	// DLNA-рендереры выясняют формат ДО скачивания: без этих заголовков многие
	// ТВ отвечают «формат потока не поддерживается».
	w.Header().Set("transferMode.dlna.org", "Streaming")
	if r.Header.Get("getcontentFeatures.dlna.org") == "1" {
		w.Header().Set("contentFeatures.dlna.org",
			"DLNA.ORG_OP=01;DLNA.ORG_CI=0;DLNA.ORG_FLAGS=01700000000000000000000000000000")
	}
	http.ServeContent(w, r, filepath.Base(path), info.ModTime(), f)
}
