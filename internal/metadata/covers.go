package metadata

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/disintegration/imaging"
	"github.com/go-chi/chi/v5"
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

// Path returns the on-disk path for a cover variant.
func (c *CoverStore) Path(id string, size int) string {
	return filepath.Join(c.dir, fmt.Sprintf("%s_%d.jpg", id, size))
}

// Generate decodes src and writes square center-cropped JPEGs at every CoverSize.
func (c *CoverStore) Generate(id string, src []byte) error {
	img, err := imaging.Decode(bytes.NewReader(src), imaging.AutoOrientation(true))
	if err != nil {
		return fmt.Errorf("decode cover image: %w", err)
	}
	for _, size := range CoverSizes {
		resized := imaging.Fill(img, size, size, imaging.Center, imaging.Lanczos)
		if err := imaging.Save(resized, c.Path(id, size), imaging.JPEGQuality(85)); err != nil {
			return fmt.Errorf("save cover %dpx: %w", size, err)
		}
	}
	return nil
}

// Has reports whether a cover variant exists.
func (c *CoverStore) Has(id string, size int) bool {
	_, err := os.Stat(c.Path(id, size))
	return err == nil
}

func validSize(s int) bool {
	for _, v := range CoverSizes {
		if v == s {
			return true
		}
	}
	return false
}

// Routes registers GET /api/v1/covers/{id}.
func (c *CoverStore) Routes(r chi.Router) {
	r.Get("/api/v1/covers/{id}", c.serve)
}

func (c *CoverStore) serve(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	size := 512
	if s := r.URL.Query().Get("size"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || !validSize(n) {
			http.Error(w, `{"error":{"code":"invalid_size","message":"size must be 128, 512 or 1024"}}`, http.StatusBadRequest)
			return
		}
		size = n
	}

	path := c.Path(id, size)
	info, err := os.Stat(path)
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
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("ETag", etag)
	http.ServeFile(w, r, path)
}
