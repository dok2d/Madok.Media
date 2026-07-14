// Package webui serves the built Svelte SPA (stage 07) with an index.html
// fallback for client-side routing, while leaving API/health paths untouched.
package webui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// Handler returns an http.Handler that serves static files from dir and falls
// back to index.html for unknown non-API paths. If dir is missing, it returns a
// small placeholder so the server still runs without a built frontend.
func Handler(dir string) http.HandlerFunc {
	index := filepath.Join(dir, "index.html")

	return func(w http.ResponseWriter, r *http.Request) {
		// Never hijack API/health/media routes — those are real 404s.
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") || p == "/healthz" || p == "/readyz" {
			http.NotFound(w, r)
			return
		}

		if _, err := os.Stat(index); err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("frontend not built — run `npm run build` in web/"))
			return
		}

		// Serve an existing static asset directly; otherwise the SPA shell.
		clean := filepath.Clean(p)
		candidate := filepath.Join(dir, clean)
		if clean != "/" && withinDir(dir, candidate) {
			if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
				// Vite кладёт ассеты с контент-хэшем в имени (/assets/x-HASH.js):
				// содержимое по URL неизменно — браузер может кэшировать год и
				// не ходить даже за 304. index.html остаётся no-cache.
				if strings.HasPrefix(clean, "/assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				http.ServeFile(w, r, candidate)
				return
			}
		}
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFile(w, r, index)
	}
}

func withinDir(dir, candidate string) bool {
	rel, err := filepath.Rel(dir, candidate)
	if err != nil {
		return false
	}
	return !strings.HasPrefix(rel, "..")
}
