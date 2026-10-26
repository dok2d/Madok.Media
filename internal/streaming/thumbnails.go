package streaming

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/dok/madok-media/internal/hdr"
)

const (
	thumbCols   = 10
	thumbRows   = 10
	thumbCount  = thumbCols * thumbRows
	thumbWidth  = 160
	thumbHeight = 90
	// spriteTimeout bounds a single ffmpeg sprite run so a malformed/huge file
	// can't hang a detached generation forever. Generous: even keyframe-only
	// decode of a long remux takes a while on weak hardware.
	spriteTimeout = 5 * time.Minute
	// spriteConcurrency caps simultaneous sprite ffmpeg processes (DoS guard:
	// a client requesting play-url for many ids must not spawn unbounded ffmpeg).
	spriteConcurrency = 2
)

// ThumbStore generates and caches sprite-sheet thumbnails for scrubbing preview.
type ThumbStore struct {
	dir string

	mu       sync.Mutex
	inflight map[string]*lockEntry // per-id locks so a sprite is generated once
	sem      chan struct{}         // bounds concurrent ffmpeg processes
}

// lockEntry is a refcounted per-id mutex; freed when the last holder releases.
type lockEntry struct {
	mu   sync.Mutex
	refs int
}

func NewThumbStore(dir string) *ThumbStore {
	if dir == "" {
		dir = "/var/cache/thumbnails"
	}
	_ = os.MkdirAll(dir, 0o755)
	return &ThumbStore{dir: dir, inflight: make(map[string]*lockEntry), sem: make(chan struct{}, spriteConcurrency)}
}

// lockFor returns the per-id mutex (creating it on first use). Pair every
// lockFor with releaseLock so entries don't accumulate one per media id forever.
func (t *ThumbStore) lockFor(key string) *sync.Mutex {
	t.mu.Lock()
	defer t.mu.Unlock()
	e, ok := t.inflight[key]
	if !ok {
		e = &lockEntry{}
		t.inflight[key] = e
	}
	e.refs++
	return &e.mu
}

// releaseLock drops a reference taken by lockFor and frees the entry at zero.
func (t *ThumbStore) releaseLock(key string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.inflight[key]; ok {
		e.refs--
		if e.refs <= 0 {
			delete(t.inflight, key)
		}
	}
}

func (t *ThumbStore) spritePath(mtype, id string) string {
	return filepath.Join(t.dir, mtype, id+".jpg")
}

// ensureSprite generates the sprite sheet if it does not exist yet. Generation
// for a given id is serialised (per-id lock) and writes atomically (temp+rename)
// so concurrent callers (e.g. eager pre-gen + a hover request) can't corrupt it.
func (t *ThumbStore) ensureSprite(ctx context.Context, mtype, id, srcPath string, duration float64) (string, error) {
	out := t.spritePath(mtype, id)
	if _, err := os.Stat(out); err == nil {
		return out, nil
	}

	key := mtype + "/" + id
	lk := t.lockFor(key)
	lk.Lock()
	defer t.releaseLock(key)
	defer lk.Unlock()
	if _, err := os.Stat(out); err == nil { // built while we waited
		return out, nil
	}

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	fps := 1.0
	if duration > 0 {
		fps = float64(thumbCount) / duration
	}
	// HDR/DV → SDR уже на 160×90 (тонмаппинг крошечного кадра почти бесплатен).
	hdrArgs, toSDR := hdr.ToSDR(hdr.Detect(ctx, srcPath))
	vf := hdr.Chain(fmt.Sprintf("fps=%.6f,scale=%d:%d", fps, thumbWidth, thumbHeight), toSDR,
		fmt.Sprintf("tile=%dx%d", thumbCols, thumbRows))
	tmp := out + ".tmp.jpg"

	// Bound concurrency and runtime so detached pre-generation can't exhaust
	// CPU/processes or hang forever on a bad file.
	select {
	case t.sem <- struct{}{}:
		defer func() { <-t.sem }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	runCtx, cancel := context.WithTimeout(ctx, spriteTimeout)
	defer cancel()
	// -skip_frame nokey: decode ONLY keyframes. The fps filter alone forced a
	// FULL decode of the file — a feature-length movie blew every timeout, the
	// half-built sprite was discarded, and the next playback started the whole
	// burn again (sprites never materialised, CPU/disk suffered on repeat).
	// Keyframe previews are indistinguishable for a 160×90 scrub strip.
	args := append([]string{"-y"}, hdrArgs...)
	args = append(args, "-skip_frame", "nokey", "-i", srcPath,
		"-vf", vf, "-frames:v", "1", "-an", "-sn", tmp)
	cmd := exec.CommandContext(runCtx, "ffmpeg", args...)
	if combined, err := cmd.CombinedOutput(); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("ffmpeg sprite: %w [%s]", err, string(combined))
	}
	if err := os.Rename(tmp, out); err != nil {
		return "", err
	}
	return out, nil
}

// StartDetached kicks a background sprite build unless the file already
// exists or a build for this id is running. Safe to call on every request —
// generation itself is bounded by the per-id lock and the ffmpeg semaphore.
func (t *ThumbStore) StartDetached(mtype, id, srcPath string, duration float64, onErr func(error)) {
	if _, err := os.Stat(t.spritePath(mtype, id)); err == nil {
		return
	}
	key := mtype + "/" + id
	t.mu.Lock()
	_, busy := t.inflight[key]
	t.mu.Unlock()
	if busy {
		return
	}
	go func() {
		if _, err := t.ensureSprite(context.Background(), mtype, id, srcPath, duration); err != nil && onErr != nil {
			onErr(err)
		}
	}()
}

// thumb dispatches {name} which is "<id>.jpg" (sprite) or "<id>.vtt" (cues).
func (s *Store) thumb(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	switch {
	case strings.HasSuffix(name, ".jpg"):
		s.thumbSprite(w, r, strings.TrimSuffix(name, ".jpg"))
	case strings.HasSuffix(name, ".vtt"):
		s.thumbVTT(w, r, strings.TrimSuffix(name, ".vtt"))
	default:
		writeErr(w, http.StatusNotFound, "not_found", "unknown thumbnail resource")
	}
}

func (s *Store) thumbSprite(w http.ResponseWriter, r *http.Request, mid string) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	path, dur, err := s.videoPathAndDuration(r.Context(), mtype, mid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	// NEVER generate under the request context: the router's 60s timeout used
	// to cancel ffmpeg mid-build on every hover. Kick a detached build and wait
	// briefly — short clips finish in seconds; long ones answer 202 and the
	// client re-probes while the build keeps running.
	sprite := s.thumbs.spritePath(mtype, mid)
	if _, serr := os.Stat(sprite); serr != nil {
		s.thumbs.StartDetached(mtype, mid, path, dur, func(e error) {
			s.log.Warn("sprite generation failed", "id", mid, "error", e)
		})
		deadline := time.Now().Add(20 * time.Second)
		for {
			select {
			case <-r.Context().Done():
				return
			case <-time.After(500 * time.Millisecond):
			}
			if _, serr := os.Stat(sprite); serr == nil || time.Now().After(deadline) {
				break
			}
		}
		if _, serr := os.Stat(sprite); serr != nil {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusAccepted) // ещё готовится — клиент переспросит
			return
		}
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	http.ServeFile(w, r, sprite)
}

func (s *Store) thumbVTT(w http.ResponseWriter, r *http.Request, mid string) {
	if _, ok := s.auth.Authenticate(r); !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized", "session required")
		return
	}
	mtype := chi.URLParam(r, "media_type")
	_, dur, err := s.videoPathAndDuration(r.Context(), mtype, mid)
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found", "video not found")
		return
	}
	w.Header().Set("Content-Type", "text/vtt; charset=utf-8")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write([]byte(buildThumbVTT(mtype, mid, dur)))
}

func buildThumbVTT(mtype, id string, duration float64) string {
	if duration <= 0 {
		duration = float64(thumbCount) // 1s per frame fallback
	}
	step := duration / float64(thumbCount)
	sprite := fmt.Sprintf("/api/v1/video/thumbnails/%s/%s.jpg", mtype, id)

	var b strings.Builder
	b.WriteString("WEBVTT\n\n")
	for i := 0; i < thumbCount; i++ {
		start := float64(i) * step
		end := float64(i+1) * step
		x := (i % thumbCols) * thumbWidth
		y := (i / thumbCols) * thumbHeight
		fmt.Fprintf(&b, "%s --> %s\n%s#xywh=%d,%d,%d,%d\n\n",
			vttTime(start), vttTime(end), sprite, x, y, thumbWidth, thumbHeight)
	}
	return b.String()
}

func vttTime(sec float64) string {
	total := int(sec * 1000)
	ms := total % 1000
	total /= 1000
	ss := total % 60
	total /= 60
	mm := total % 60
	hh := total / 60
	return fmt.Sprintf("%02d:%02d:%02d.%03d", hh, mm, ss, ms)
}

func (s *Store) videoPathAndDuration(ctx context.Context, mtype, id string) (string, float64, error) {
	table := "movies"
	switch mtype {
	case "episode":
		table = "episodes"
	case "item":
		table = "video_item"
	}
	var path string
	var dur *float64
	err := s.pool.QueryRow(ctx, `SELECT path, duration_seconds FROM `+table+` WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&path, &dur)
	if err != nil {
		return "", 0, err
	}
	d := 0.0
	if dur != nil {
		d = *dur
	}
	return filepath.FromSlash(path), d, nil
}
