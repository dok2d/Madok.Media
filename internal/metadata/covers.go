package metadata

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"image"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/disintegration/imaging"
	"github.com/go-chi/chi/v5"

	// Register the WebP decoder: custom covers/posters may arrive as .webp
	// (uploads and clipboard pastes); imaging.Decode then handles them like
	// any other raster format. Output stays JPEG. gen2brain/webp (libwebp via
	// wazero, no cgo) instead of x/image/webp: the latter can't decode the
	// extended VP8X container ("non-Alpha VP8X is not implemented") that most
	// real-world .webp files use.
	_ "github.com/gen2brain/webp"
)

// CoverSizes are the square edge lengths generated for every cover.
var CoverSizes = []int{128, 512, 1024}

// CoverStore generates and serves multi-size covers under a cache directory.
type CoverStore struct {
	dir string
}

func NewCoverStore(dir string) (*CoverStore, error) {
	if dir == "" {
		dir = "/var/cache/covers"
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create covers dir: %w", err)
	}
	return &CoverStore{dir: dir}, nil
}

// Path returns the on-disk path for a cover variant. The "f" suffix marks the
// aspect-PRESERVING generation: the old square center-crop mangled 16:9 video
// frames and 2:3 series posters (they rendered visibly zoomed-in). Legacy
// square files remain servable as a fallback and are replaced lazily as
// scans/fetchers regenerate (Has() only acknowledges the new format).
func (c *CoverStore) Path(id string, size int) string {
	return filepath.Join(c.dir, fmt.Sprintf("%s_%df.jpg", id, size))
}

func (c *CoverStore) legacyPath(id string, size int) string {
	return filepath.Join(c.dir, fmt.Sprintf("%s_%d.jpg", id, size))
}

// Generate decodes src and writes aspect-preserving JPEGs bounded by every
// CoverSize (no upscaling): squares stay square, posters stay 2:3, frames 16:9
// — the UI's object-fit does the framing without a baked-in crop.
// Decoders allocate the whole frame from the header before reading a single
// pixel, so a tiny file declaring huge dimensions is a memory bomb; the header
// is checked first and anything beyond a sane poster/backdrop is rejected.
const (
	maxCoverSide   = 16384
	maxCoverPixels = 50_000_000
)

// checkImageSize validates the declared dimensions of an encoded image.
func checkImageSize(src []byte) error {
	cfg, _, err := image.DecodeConfig(bytes.NewReader(src))
	if err != nil {
		return fmt.Errorf("decode cover image: %w", err)
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width > maxCoverSide || cfg.Height > maxCoverSide ||
		cfg.Width*cfg.Height > maxCoverPixels {
		return fmt.Errorf("cover image too large: %dx%d", cfg.Width, cfg.Height)
	}
	return nil
}

func (c *CoverStore) Generate(id string, src []byte) error {
	if err := checkImageSize(src); err != nil {
		return err
	}
	img, err := imaging.Decode(bytes.NewReader(src), imaging.AutoOrientation(true))
	if err != nil {
		return fmt.Errorf("decode cover image: %w", err)
	}
	for _, size := range CoverSizes {
		resized := imaging.Fit(img, size, size, imaging.Lanczos)
		if err := imaging.Save(resized, c.Path(id, size), imaging.JPEGQuality(85)); err != nil {
			return fmt.Errorf("save cover %dpx: %w", size, err)
		}
	}
	return nil
}

// Remove deletes every size of a cover (new and legacy format). Missing files
// are not an error.
func (c *CoverStore) Remove(id string) {
	for _, size := range CoverSizes {
		_ = os.Remove(c.Path(id, size))
		_ = os.Remove(c.legacyPath(id, size))
	}
}

// hasAny reports whether any size of a cover exists, new or legacy format.
func (c *CoverStore) hasAny(id string) bool {
	for _, size := range CoverSizes {
		for _, p := range []string{c.Path(id, size), c.legacyPath(id, size)} {
			if _, err := os.Stat(p); err == nil {
				return true
			}
		}
	}
	return false
}

// Has reports whether a cover variant exists (new aspect-preserving format
// only — so refetchers/scans regenerate legacy square files over time).
func (c *CoverStore) Has(id string, size int) bool {
	_, err := os.Stat(c.Path(id, size))
	return err == nil
}

// snapSize maps any requested size to the closest generated variant (smallest
// size ≥ requested, else the largest). The old behaviour — 400 invalid_size
// for anything but the exact list — silently broke every <img> that asked for
// a plausible-but-ungenerated size (e.g. 256) and surfaced as "no image".
func snapSize(s int) int {
	for _, v := range CoverSizes {
		if v >= s {
			return v
		}
	}
	return CoverSizes[len(CoverSizes)-1]
}

// fallbackSizes orders the variants to try when the requested one is missing:
// the requested size and larger first (ascending), smaller ones last
// (descending) — browsers upscale a small fallback to the slot's size, so
// serving 128px against a 512px request renders visibly blurry.
func fallbackSizes(size int) []int {
	out := make([]int, 0, len(CoverSizes))
	for _, v := range CoverSizes {
		if v >= size {
			out = append(out, v)
		}
	}
	for i := len(CoverSizes) - 1; i >= 0; i-- {
		if CoverSizes[i] < size {
			out = append(out, CoverSizes[i])
		}
	}
	return out
}

// Routes registers GET /api/v1/covers/{id}.
func (c *CoverStore) Routes(r chi.Router) {
	r.Get("/api/v1/covers/{id}", c.serve)
}

// WideSuffix keys the optional landscape (16:9) variant of a cover: a film keeps
// its 2:3 poster under {id} and a backdrop under {id}_wide for the views that
// render previews horizontally (item hero, franchise cards, tiles).
const WideSuffix = "_wide"

func (c *CoverStore) serve(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	// ?variant=wide prefers the landscape variant and silently falls back to the
	// regular cover, so clients may always ask for it on 16:9 slots.
	if r.URL.Query().Get("variant") == "wide" && !strings.HasSuffix(id, WideSuffix) {
		if wk := id + WideSuffix; c.hasAny(wk) {
			id = wk
		}
	}
	size := 512
	if s := r.URL.Query().Get("size"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			http.Error(w, `{"error":{"code":"invalid_size","message":"size must be a positive integer"}}`, http.StatusBadRequest)
			return
		}
		size = snapSize(n)
	}

	path := c.Path(id, size)
	info, err := os.Stat(path)
	if err != nil {
		// Fall back across sizes (requested-or-larger first) and to the
		// legacy square format so nothing that used to render goes missing
		// during the lazy regeneration.
		for _, alt := range fallbackSizes(size) {
			for _, cand := range []string{c.Path(id, alt), c.legacyPath(id, alt)} {
				if info2, err2 := os.Stat(cand); err2 == nil {
					path, info = cand, info2
					err = nil
					break
				}
			}
			if err == nil {
				break
			}
		}
	}
	if err != nil {
		http.Error(w, `{"error":{"code":"not_found","message":"cover not found"}}`, http.StatusNotFound)
		return
	}

	etag := fmt.Sprintf(`"%x"`, sha1.Sum([]byte(fmt.Sprintf("%s_%d_%d_%d", id, size, info.Size(), info.ModTime().UnixNano()))))
	if match := r.Header.Get("If-None-Match"); match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	// stale-while-revalidate: неделю можно показывать вчерашнюю обложку,
	// обновляя её фоном — повторные заходы рисуют сетки без ожидания сети.
	w.Header().Set("Cache-Control", "public, max-age=86400, stale-while-revalidate=604800")
	w.Header().Set("ETag", etag)
	http.ServeFile(w, r, path)
}
