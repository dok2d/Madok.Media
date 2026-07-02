// Package openapi serves the API specification and a Swagger UI.
//
// The spec is currently hand-maintained for stage 02 (auth). Stage 05
// (api-core) is responsible for switching to code-first generation via
// swaggo/swag, as fixed in CONTEXT.md.
package openapi

import (
	"embed"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

//go:embed swagger/*
var swaggerAssets embed.FS

// swaggerUI references only same-origin assets (no CDN, no inline script/style)
// so it works under a strict `script-src 'self'` CSP (stage 07 §9).
const swaggerUI = `<!DOCTYPE html>
<html lang="en">
<head>
  <meta charset="UTF-8">
  <title>Madok.Media — API docs</title>
  <link rel="stylesheet" href="/api/v1/swagger/swagger-ui.css">
</head>
<body>
  <div id="swagger-ui"></div>
  <script src="/api/v1/swagger/swagger-ui-bundle.js"></script>
  <script src="/api/v1/swagger/init.js"></script>
</body>
</html>`

// Routes registers the OpenAPI spec and docs UI endpoints (SPEC §3). The spec
// is generated from the live route tree on first request (r is fully mounted by
// then), so it never drifts from the actual API.
func Routes(r chi.Router) {
	r.Get("/api/v1/openapi.json", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(buildSpec(r))
	})
	r.Get("/api/v1/docs", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(swaggerUI))
	})
	r.Get("/api/v1/swagger/{file}", func(w http.ResponseWriter, req *http.Request) {
		file := chi.URLParam(req, "file")
		data, err := swaggerAssets.ReadFile("swagger/" + file)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		switch {
		case strings.HasSuffix(file, ".css"):
			w.Header().Set("Content-Type", "text/css")
		case strings.HasSuffix(file, ".js"):
			w.Header().Set("Content-Type", "application/javascript")
		}
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(data)
	})
}
