package openapi

import (
	"encoding/json"
	"github.com/go-chi/chi/v5"
	"net/http"
	"testing"
)

func TestGenerateWalksRoutes(t *testing.T) {
	r := chi.NewRouter()
	r.Get("/api/v1/tracks", func(w http.ResponseWriter, _ *http.Request) {})
	r.Post("/api/v1/wave/next", func(w http.ResponseWriter, _ *http.Request) {})
	r.Get("/api/v1/admin/backups/{name}/download", func(w http.ResponseWriter, _ *http.Request) {})
	r.Get("/api/v1/auth/me", func(w http.ResponseWriter, _ *http.Request) {})
	b := generate(r)
	var doc map[string]any
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	paths := doc["paths"].(map[string]any)
	for _, p := range []string{"/api/v1/tracks", "/api/v1/wave/next", "/api/v1/admin/backups/{name}/download", "/api/v1/auth/me"} {
		if _, ok := paths[p]; !ok {
			t.Errorf("missing path %s", p)
		}
	}
	// auth is public → no security
	authOp := paths["/api/v1/auth/me"].(map[string]any)["get"].(map[string]any)
	if _, has := authOp["security"]; has {
		t.Error("auth/me should be public")
	}
	// tracks requires security
	trOp := paths["/api/v1/tracks"].(map[string]any)["get"].(map[string]any)
	if _, has := trOp["security"]; !has {
		t.Error("tracks should require auth")
	}
}
