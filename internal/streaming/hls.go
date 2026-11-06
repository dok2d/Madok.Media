package streaming

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
)

var (
	segmentName = regexp.MustCompile(`^seg(\d+)\.ts$`)
	variantName = regexp.MustCompile(`^a-?\d+-(?:t\d+|vod)$`)
	segmentRef  = regexp.MustCompile(`seg\d+\.ts`)
	vodVariant  = regexp.MustCompile(`^a(-?\d+)-vod$`)
	mediaIDDir  = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
)

type hlsSession struct {
	id         string // media id (one media id can have several variants)
	dir        string
	cancel     context.CancelFunc
	done       chan struct{} // closed once the ffmpeg process has exited
	lastAccess time.Time
	firstSeg   int // vod: с какого глобального сегмента запущен ffmpeg
}

// hlsSegSec — номинальная длительность сегмента (синтетический VOD-плейлист
// и выравнивание -ss при перезапуске обязаны использовать одно значение).
const hlsSegSec = 6

// hlsFFmpeg starts the HLS packager for srcPath into dir, mapping the chosen
// audio stream (audio<0 → ffmpeg's default selection) and seeking to start sec.
// baseURL prefixes segment references in the playlist (the variant subpath).
func hlsFFmpeg(ctx context.Context, srcPath, dir, baseURL string, audio, start int) *exec.Cmd {
	return hlsFFmpegSeg(ctx, srcPath, dir, baseURL, audio, start, 0, false)
}

// hlsFFmpegSeg: vod=true — запуск с ГЛОБАЛЬНОГО сегмента startSeg: нумерация
// файлов и PTS продолжают общий таймлайн фильма, чтобы плеер с полным
// VOD-плейлистом мог сшивать куски от разных запусков ffmpeg.
func hlsFFmpegSeg(ctx context.Context, srcPath, dir, baseURL string, audio, start, startSeg int, vod bool) *exec.Cmd {
	args := []string{"-y"}
	if vod {
		start = startSeg * hlsSegSec
	}
	if start > 0 {
		args = append(args, "-ss", strconv.Itoa(start))
	}
	args = append(args, "-i", srcPath)
	// Мапим видео + ВСЕ аудиодорожки (раньше — только одну, и в плеере была
	// доступна лишь первая). Все аудио перекодируются в AAC; ТВ выбирает
	// нужную стандартным селектором дорожек. Субтитры оставляем клиенту
	// (внешние VTT через /video/subtitles), в HLS не вшиваем.
	// "0:a?" — видео без звука тоже пакуется (с "0:a" ffmpeg падал сразу).
	args = append(args, "-map", "0:v:0", "-map", "0:a?")
	args = append(args, "-c:v", "copy", "-c:a", "aac")
	// Dolby Vision в HEVC: RPU (NAL 62) и enhancement layer (63). В MPEG-TS DV
	// не размечен — плеер всё равно декодирует поток как обычный HEVC, а NAL 62
	// в конце кадра ломает разбор кадров в ExoPlayer (H265Reader: перекрытие
	// сэмплов → IllegalArgumentException, плеер падал на первом сегменте).
	// Без них остаётся базовый слой: HDR10/HLG для DV 8.x воспроизводится верно.
	if probeVideoCodec(ctx, srcPath) == "hevc" {
		args = append(args, "-bsf:v", "filter_units=remove_types=62|63")
	}
	if vod && startSeg > 0 {
		args = append(args,
			"-start_number", strconv.Itoa(startSeg),
			"-output_ts_offset", strconv.Itoa(start))
	}
	args = append(args,
		"-f", "hls", "-hls_time", strconv.Itoa(hlsSegSec), "-hls_list_size", "0",
		// EVENT: players expose the whole packaged window as seekable (rewind
		// without a re-package) and ffmpeg closes it with ENDLIST → clean VOD.
		"-hls_playlist_type", "event",
		// temp_file: сегмент появляется на диске атомарно (иначе long-poll
		// vod-сегментов отдавал бы недописанный файл).
		"-hls_flags", "independent_segments+temp_file",
		"-hls_base_url", baseURL,
		"-hls_segment_filename", filepath.Join(dir, "seg%d.ts"),
		filepath.Join(dir, "index.m3u8"))
	return exec.CommandContext(ctx, "ffmpeg", args...)
}

// probeVideoCodec — codec_name первого видеопотока ("" при ошибке).
func probeVideoCodec(ctx context.Context, path string) string {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-select_streams", "v:0",
		"-show_entries", "stream=codec_name", "-of", "csv=p=0", path).Output()
	if err != nil {
		return ""
	}
	return parseCodecCSV(out)
}

// parseCodecCSV — первое поле csv-вывода ffprobe. У DV-потока за кодеком идут
// пустые поля side data ("hevc,\n\n"), так что TrimSpace недостаточно.
func parseCodecCSV(out []byte) string {
	s := strings.TrimSpace(string(out))
	if i := strings.IndexAny(s, ",\n"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// HLSManager runs one ffmpeg HLS packager per media id on tmpfs and garbage
// collects idle session directories.
type HLSManager struct {
	baseDir string
	log     *slog.Logger
	idle    time.Duration

	mu       sync.Mutex
	sessions map[string]*hlsSession
}

func NewHLSManager(baseDir string, log *slog.Logger, idle time.Duration) *HLSManager {
	if idle <= 0 {
		idle = 5 * time.Minute
	}
	removeStaleSessions(baseDir, log)
	return &HLSManager{baseDir: baseDir, log: log, idle: idle, sessions: make(map[string]*hlsSession)}
}

// removeStaleSessions чистит каталоги сессий от прошлого запуска процесса. В
// compose каталог — том (переживает пересоздание контейнера), а hlsSegment
// отдаёт уже лежащий сегмент как есть: после редеплоя плеер получал сегменты,
// упакованные СТАРЫМ кодом. Трогаем только подкаталоги-UUID (id медиа).
func removeStaleSessions(baseDir string, log *slog.Logger) {
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return
	}
	n := 0
	for _, e := range entries {
		if e.IsDir() && mediaIDDir.MatchString(e.Name()) {
			if os.RemoveAll(filepath.Join(baseDir, e.Name())) == nil {
				n++
			}
		}
	}
	if n > 0 && log != nil {
		log.Info("removed stale hls sessions", "count", n)
	}
}

// hlsVariant names the (audio, start) packaging of a media id; each variant is
// its own session with its own directory and ffmpeg.
func hlsVariant(audio, start int) string {
	return fmt.Sprintf("a%d-t%d", audio, start)
}

// maxVariantsPerID bounds abandoned seek leftovers: every seek/audio-switch
// creates a new variant, and an active viewer touches its variant on every
// segment request, so evicting the least-recently-used one only drops streams
// nobody is pulling anymore.
const maxVariantsPerID = 4

// ensure starts (once) the HLS packaging for the (id, audio, start) variant and
// waits for the playlist. Sessions are keyed per VARIANT, not per media id:
// concurrent viewers (or tabs) with different positions/audio tracks no longer
// clobber each other's segments by restarting one shared packager in place.
func (m *HLSManager) ensure(id, srcPath string, audio, start int) (string, error) {
	variant := hlsVariant(audio, start)
	key := id + "/" + variant
	m.mu.Lock()
	if sess, ok := m.sessions[key]; ok {
		sess.lastAccess = time.Now()
		dir, done := sess.dir, sess.done
		m.mu.Unlock()
		return dir, m.waitForPlaylist(dir, done)
	}

	m.evictVariantsLocked(id)

	dir := filepath.Join(m.baseDir, id, variant)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		m.mu.Unlock()
		return "", fmt.Errorf("create hls dir: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cmd := hlsFFmpeg(ctx, srcPath, dir, variant+"/", audio, start)
	if err := cmd.Start(); err != nil {
		cancel()
		m.mu.Unlock()
		return "", fmt.Errorf("start ffmpeg hls: %w", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	m.sessions[key] = &hlsSession{id: id, dir: dir, cancel: cancel, done: done, lastAccess: time.Now()}
	m.mu.Unlock()

	return dir, m.waitForPlaylist(dir, done)
}

// maxSegOnDisk возвращает наибольший индекс seg*.ts в dir (-1 — пусто).
func maxSegOnDisk(dir string) int {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return -1
	}
	max := -1
	for _, e := range entries {
		m := segmentName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		if n, err := strconv.Atoi(m[1]); err == nil && n > max {
			max = n
		}
	}
	return max
}

// ensureVod гарантирует ffmpeg, покрывающий глобальный сегмент seg: если
// текущий запуск начат позже сегмента или далеко позади него — перезапуск с
// -ss seg*6 в ТОТ ЖЕ каталог (уже готовые сегменты остаются и переиспользуются).
func (m *HLSManager) ensureVod(id, srcPath string, audio, seg int) (string, <-chan struct{}, error) {
	variant := fmt.Sprintf("a%d-vod", audio)
	key := id + "/" + variant
	dir := filepath.Join(m.baseDir, id, variant)
	for {
		m.mu.Lock()
		if sess, ok := m.sessions[key]; ok {
			sess.lastAccess = time.Now()
			head := maxSegOnDisk(dir)
			alive := true
			select {
			case <-sess.done:
				alive = false
			default:
			}
			// Уже покрыт: сегмент готов, или живой ffmpeg скоро до него дойдёт.
			if seg <= head || (alive && seg >= sess.firstSeg && seg <= head+4) {
				m.mu.Unlock()
				return dir, sess.done, nil
			}
			// Перезапуск с другого места: старый пакер гасим ВНЕ мьютекса —
			// stopSession ждёт выхода ffmpeg до 3 с, и под замком это стопорило
			// все HLS-запросы всех зрителей на время одной перемотки.
			delete(m.sessions, key)
			m.mu.Unlock()
			stopSession(sess)
			continue // перепроверка: за это время пакер мог поднять другой запрос
		}
		m.evictVariantsLocked(id)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			m.mu.Unlock()
			return "", nil, fmt.Errorf("create hls dir: %w", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cmd := hlsFFmpegSeg(ctx, srcPath, dir, variant+"/", audio, 0, seg, true)
		if err := cmd.Start(); err != nil {
			cancel()
			m.mu.Unlock()
			return "", nil, fmt.Errorf("start ffmpeg hls: %w", err)
		}
		done := make(chan struct{})
		go func() { _ = cmd.Wait(); close(done) }()
		m.sessions[key] = &hlsSession{id: id, dir: dir, cancel: cancel, done: done, lastAccess: time.Now(), firstSeg: seg}
		m.mu.Unlock()
		return dir, done, nil
	}
}

// evictVariantsLocked drops the least-recently-used variants of id down to the
// cap before a new one is added. Caller holds m.mu.
func (m *HLSManager) evictVariantsLocked(id string) {
	var own []string
	for key, sess := range m.sessions {
		if sess.id == id {
			own = append(own, key)
		}
	}
	for len(own) >= maxVariantsPerID {
		oldest := ""
		for _, key := range own {
			if oldest == "" || m.sessions[key].lastAccess.Before(m.sessions[oldest].lastAccess) {
				oldest = key
			}
		}
		sess := m.sessions[oldest]
		delete(m.sessions, oldest)
		for i, k := range own {
			if k == oldest {
				own = append(own[:i], own[i+1:]...)
				break
			}
		}
		go stopSession(sess)
	}
}

// stopSession kills the packager, waits for it to actually exit (bounded) and
// only then removes the directory — otherwise a dying ffmpeg can re-create
// files after RemoveAll.
func stopSession(sess *hlsSession) {
	sess.cancel()
	select {
	case <-sess.done:
	case <-time.After(3 * time.Second):
	}
	_ = os.RemoveAll(sess.dir)
	_ = os.Remove(filepath.Dir(sess.dir)) // drop the parent id dir if now empty
}

// waitForPlaylist blocks until index.m3u8 references at least one segment.
// If the packager process dies first (unsupported codec for -c:v copy, broken
// source), it fails immediately instead of burning the whole 15s deadline.
func (m *HLSManager) waitForPlaylist(dir string, done <-chan struct{}) error {
	playlist := filepath.Join(dir, "index.m3u8")
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if data, err := os.ReadFile(playlist); err == nil && hasSegment(data) {
			return nil
		}
		select {
		case <-done:
			// One last look — ffmpeg may have finished a very short file cleanly.
			if data, err := os.ReadFile(playlist); err == nil && hasSegment(data) {
				return nil
			}
			return fmt.Errorf("hls packager exited before producing a playlist (unsupported codec?)")
		case <-time.After(150 * time.Millisecond):
		}
	}
	return fmt.Errorf("hls playlist not ready in time")
}

func hasSegment(playlist []byte) bool {
	return segmentRef.Match(playlist) // compiled once — this polls every 150ms
}

// Count returns the number of active HLS sessions.
func (m *HLSManager) Count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sessions)
}

// shutdown cancels all sessions and removes their directories.
func (m *HLSManager) shutdown() {
	m.mu.Lock()
	sessions := m.sessions
	m.sessions = make(map[string]*hlsSession)
	m.mu.Unlock()
	for _, sess := range sessions {
		sess.cancel()
		_ = os.RemoveAll(sess.dir)
	}
}

func (m *HLSManager) touch(key string) {
	m.mu.Lock()
	if sess, ok := m.sessions[key]; ok {
		sess.lastAccess = time.Now()
	}
	m.mu.Unlock()
}

// remove drops every variant session of the given media id.
func (m *HLSManager) remove(id string) {
	if !mediaIDDir.MatchString(id) {
		return // a path under baseDir is derived from the id: UUIDs only
	}
	var stale []*hlsSession
	m.mu.Lock()
	for key, sess := range m.sessions {
		if sess.id == id {
			stale = append(stale, sess)
			delete(m.sessions, key)
		}
	}
	m.mu.Unlock()
	for _, sess := range stale {
		stopSession(sess)
	}
	_ = os.RemoveAll(filepath.Join(m.baseDir, id))
}

// gcLoop removes session directories idle longer than the timeout.
func (m *HLSManager) gcLoop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			m.collect()
		}
	}
}

func (m *HLSManager) collect() {
	now := time.Now()
	var stale []*hlsSession
	m.mu.Lock()
	for key, sess := range m.sessions {
		if now.Sub(sess.lastAccess) > m.idle {
			stale = append(stale, sess)
			delete(m.sessions, key)
		}
	}
	m.mu.Unlock()
	for _, sess := range stale {
		stopSession(sess)
		m.log.Info("hls session garbage-collected", "dir", sess.dir)
	}
}

// ── Handlers ───────────────────────────────────────────────────────

func (s *Store) hlsIndex(w http.ResponseWriter, r *http.Request) {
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
	audio := atoiDefault(r.URL.Query().Get("a"), -1)
	start := atoiDefault(r.URL.Query().Get("t"), 0)

	// ?vod=1 (Android/ТВ): полный таймлайн СРАЗУ — синтетический VOD-плейлист
	// на всю известную длительность; сегменты дотранскодируются по запросу
	// (hlsSegment перезапускает ffmpeg с нужного места). Раньше плеер видел
	// только уже перекодированный кусок и «дорисовывал» таймлайн, а
	// продолжение с середины фильма ждало транскод до этой точки.
	if r.URL.Query().Get("vod") == "1" {
		if dur := s.videoDuration(r.Context(), id); dur > 0 {
			seg := start / hlsSegSec
			if _, _, err := s.hls.ensureVod(id, path, audio, seg); err != nil {
				writeErr(w, http.StatusInternalServerError, "hls_error", err.Error())
				return
			}
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write([]byte(buildVodPlaylist(audio, dur)))
			return
		}
		// длительность неизвестна (probe не прошёл) — честный legacy-режим
	}

	dir, err := s.hls.ensure(id, path, audio, start)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "hls_error", err.Error())
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(dir, "index.m3u8"))
}

// videoDuration — длительность по метаданным каталога (0 — неизвестна).
func (s *Store) videoDuration(ctx context.Context, id string) float64 {
	_, kind, err := s.videoPath(ctx, id)
	if err != nil {
		return 0
	}
	_, dur, err := s.videoPathAndDuration(ctx, kind, id)
	if err != nil {
		return 0
	}
	return dur
}

// buildVodPlaylist — плейлист всего фильма с равными EXTINF: реальные сегменты
// (copy-нарезка по ключевым кадрам) чуть плавают вокруг номинала, но PTS в них
// глобальные (output_ts_offset), и плеер выравнивается по факту загрузки.
func buildVodPlaylist(audio int, dur float64) string {
	n := int(dur) / hlsSegSec
	last := dur - float64(n*hlsSegSec)
	variant := fmt.Sprintf("a%d-vod", audio)
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")
	fmt.Fprintf(&b, "#EXT-X-TARGETDURATION:%d\n", hlsSegSec*2)
	b.WriteString("#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-INDEPENDENT-SEGMENTS\n")
	for i := 0; i < n; i++ {
		fmt.Fprintf(&b, "#EXTINF:%d.000000,\n%s/seg%d.ts\n", hlsSegSec, variant, i)
	}
	if last > 0.05 {
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s/seg%d.ts\n", last, variant, n)
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

func (s *Store) hlsSegment(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	seg := chi.URLParam(r, "segment")
	variant := chi.URLParam(r, "variant")
	if !segmentName.MatchString(seg) || !variantName.MatchString(variant) {
		writeErr(w, http.StatusBadRequest, "bad_segment", "invalid segment name")
		return
	}
	s.hls.touch(id + "/" + variant)
	segPath := filepath.Join(s.hls.baseDir, id, variant, seg)

	// vod-вариант: сегмента может ещё не быть — поднять/перезапустить ffmpeg
	// с нужного места и подождать появления файла (long-poll до 30с).
	if m := vodVariant.FindStringSubmatch(variant); m != nil {
		if _, err := os.Stat(segPath); err != nil {
			audio := atoiDefault(m[1], -1)
			segNo := atoiDefault(segmentName.FindStringSubmatch(seg)[1], 0)
			path, _, err := s.videoPath(r.Context(), id)
			if err != nil {
				writeErr(w, http.StatusNotFound, "not_found", "video not found")
				return
			}
			_, done, err := s.hls.ensureVod(id, path, audio, segNo)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, "hls_error", err.Error())
				return
			}
			deadline := time.Now().Add(30 * time.Second)
			for {
				if _, err := os.Stat(segPath); err == nil {
					break
				}
				select {
				case <-done:
					// ffmpeg завершился, а файла нет — сегмент за концом
					// файла или ошибка транскода.
					if _, err := os.Stat(segPath); err != nil {
						writeErr(w, http.StatusNotFound, "not_found", "segment unavailable")
						return
					}
				case <-r.Context().Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
				if time.Now().After(deadline) {
					writeErr(w, http.StatusGatewayTimeout, "hls_timeout", "segment not ready")
					return
				}
			}
		}
	}

	w.Header().Set("Content-Type", "video/mp2t")
	// A produced segment never changes within its variant — cacheable, so
	// backward seeks replay from the browser cache instead of re-downloading.
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, segPath)
}

func (s *Store) hlsDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := s.resolveID(r, "video", "token")
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "invalid token or session")
		return
	}
	s.hls.remove(id)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
