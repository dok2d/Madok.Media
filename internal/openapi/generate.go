package openapi

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"sync"

	"github.com/go-chi/chi/v5"
)

// The API spec is GENERATED from the live chi route tree rather than hand-kept:
// a handwritten openapi.json drifted to ~half the real routes. Walking the
// router guarantees every registered path+method appears, always current.
//
// It's a structural spec (paths, methods, path params, auth requirement, tag),
// not a full-schema one — enough for discovery and an accurate route inventory.
// Request/response bodies are intentionally left open (the handlers are the
// source of truth); adding schemas later is additive.

var (
	specOnce  sync.Once
	specBytes []byte
)

// buildSpec walks the router once and caches the JSON. Called lazily on first
// request, by which point the whole route tree is mounted.
func buildSpec(router chi.Routes) []byte {
	specOnce.Do(func() {
		specBytes = generate(router)
	})
	return specBytes
}

var pathParamRe = regexp.MustCompile(`\{([^}]+)\}`)

func generate(router chi.Routes) []byte {
	type operation struct {
		Tags        []string         `json:"tags"`
		Summary     string           `json:"summary"`
		Parameters  []map[string]any `json:"parameters,omitempty"`
		Responses   map[string]any   `json:"responses"`
		Security    []map[string]any `json:"security,omitempty"`
		OperationID string           `json:"operationId"`
	}

	paths := map[string]map[string]operation{}

	_ = chi.Walk(router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		// Only document the versioned JSON API surface.
		if !strings.HasPrefix(route, "/api/v1/") {
			return nil
		}
		// chi appends "/*" for subrouter mounts — normalize away.
		route = strings.TrimSuffix(route, "/*")
		if route == "" {
			return nil
		}

		var params []map[string]any
		for _, m := range pathParamRe.FindAllStringSubmatch(route, -1) {
			params = append(params, map[string]any{
				"name":     m[1],
				"in":       "path",
				"required": true,
				"schema":   map[string]any{"type": "string"},
			})
		}

		op := operation{
			Tags:        []string{tagFor(route)},
			Summary:     method + " " + route,
			Parameters:  params,
			Responses:   map[string]any{"default": map[string]any{"description": "See handler"}},
			Security:    []map[string]any{{"cookieAuth": []string{}}, {"bearerAuth": []string{}}},
			OperationID: operationID(method, route),
		}
		// Public endpoints need no auth.
		if isPublic(route) {
			op.Security = nil
		}
		if paths[route] == nil {
			paths[route] = map[string]operation{}
		}
		paths[route][strings.ToLower(method)] = op
		return nil
	})

	doc := map[string]any{
		"openapi": "3.0.3",
		"info": map[string]any{
			"title":       "Madok.Media API",
			"version":     "1.0.0",
			"description": "Auto-generated from the live route tree. Structural spec (paths/methods/params/auth); bodies are defined by the handlers.",
		},
		"servers": []map[string]any{{"url": "/"}},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"cookieAuth": map[string]any{"type": "apiKey", "in": "cookie", "name": "session"},
				"bearerAuth": map[string]any{"type": "http", "scheme": "bearer"},
			},
		},
		"paths": paths,
	}

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return []byte(`{"openapi":"3.0.3","info":{"title":"Madok.Media API","version":"1.0.0"},"paths":{}}`)
	}
	return out
}

// tagFor groups operations by their resource for a readable Swagger UI.
func tagFor(route string) string {
	rest := strings.TrimPrefix(route, "/api/v1/")
	seg := strings.SplitN(rest, "/", 2)[0]
	if seg == "admin" {
		return "admin"
	}
	if seg == "" {
		return "misc"
	}
	return seg
}

func isPublic(route string) bool {
	switch {
	// Only login/register are public under /auth; logout and /auth/me need a
	// session like everything else.
	case route == "/api/v1/auth/login",
		route == "/api/v1/auth/register",
		route == "/api/v1/openapi.json",
		route == "/api/v1/docs",
		strings.HasPrefix(route, "/api/v1/swagger/"),
		strings.HasPrefix(route, "/api/v1/covers/"):
		return true
	}
	return false
}

func operationID(method, route string) string {
	id := strings.ToLower(method) + strings.ReplaceAll(strings.TrimPrefix(route, "/api/v1/"), "/", "_")
	id = pathParamRe.ReplaceAllString(id, "by_$1")
	return strings.Trim(strings.ReplaceAll(id, "__", "_"), "_")
}
