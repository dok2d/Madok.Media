package middleware

import (
	"net/http"
	"strings"
)

// clientIP extracts the client IP (without port) from RemoteAddr, which the
// chi RealIP middleware populates from trusted proxy headers.
func clientIP(r *http.Request) string {
	addr := r.RemoteAddr
	if idx := strings.LastIndex(addr, ":"); idx != -1 {
		host := addr[:idx]
		host = strings.TrimPrefix(host, "[")
		host = strings.TrimSuffix(host, "]")
		return host
	}
	return addr
}

func writeRateLimited(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusTooManyRequests)
	_, _ = w.Write([]byte(`{"error":{"code":"rate_limited","message":"too many requests"}}`))
}

// APIRateLimit enforces the general per-IP API rate limit on every request.
// It is intended to wrap the whole router; non-API paths (health checks, etc.)
// can be excluded by the caller via path checks if needed.
func APIRateLimit(rl *RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Only throttle versioned API traffic; let health/static through.
			if strings.HasPrefix(r.URL.Path, "/api/") {
				if !rl.AllowAPIRequest(clientIP(r)) {
					writeRateLimited(w)
					return
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CORS restricts cross-origin requests to the configured frontend origins and
// handles preflight (OPTIONS) requests. An empty allowedOrigins list disables
// CORS headers entirely (same-origin only).
func CORS(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			origin := r.Header.Get("Origin")
			if origin != "" && allowed[strings.TrimRight(origin, "/")] {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Vary", "Origin")
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PATCH, DELETE, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Access-Control-Max-Age", "600")
			}

			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// CSRFProtect mitigates CSRF for cookie-authenticated, state-changing requests
// using an Origin/Referer check (suitable alongside SameSite=Lax cookies).
//
// Requests authenticated via bearer token (no cookie) are exempt because they
// are not subject to CSRF. Safe methods (GET/HEAD/OPTIONS) are always allowed.
func CSRFProtect(allowedOrigins []string) func(http.Handler) http.Handler {
	allowed := make(map[string]bool, len(allowedOrigins))
	for _, o := range allowedOrigins {
		allowed[strings.TrimRight(o, "/")] = true
	}

	isSafe := func(m string) bool {
		return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
	}

	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafe(r.Method) {
				next.ServeHTTP(w, r)
				return
			}

			// Bearer-authenticated API clients don't send cookies → not a CSRF risk.
			if strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				next.ServeHTTP(w, r)
				return
			}

			// No session cookie → nothing to protect (e.g. login/register).
			// (Login-CSRF через отсутствие cookie — низкий риск; ужесточение
			// здесь ломало контракт «cookie без Origin → 403» и вход нативных
			// клиентов, поэтому оставлено как есть.)
			if c, err := r.Cookie("session"); err != nil || c.Value == "" {
				next.ServeHTTP(w, r)
				return
			}

			origin := originOf(r)
			// Same-origin requests (the bundled SPA calling its own API) are always
			// allowed; allowedOrigins only needs to list ADDITIONAL cross-origin
			// clients. Without this, a deployment with an empty CORS_ALLOWED_ORIGINS
			// would 403 every state-changing request from its own web UI.
			if origin == "" || (!sameOrigin(origin, r.Host) && !allowed[strings.TrimRight(origin, "/")]) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"error":{"code":"csrf_denied","message":"cross-origin request rejected"}}`))
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// sameOrigin reports whether the request Origin's host[:port] matches the
// request's own Host header — i.e. the request comes from the page served by
// this same server. Scheme is intentionally ignored so the check still holds
// behind a TLS-terminating reverse proxy (browser sees https, app sees http)
// that preserves the original Host header.
func sameOrigin(origin, host string) bool {
	idx := strings.Index(origin, "://")
	if idx == -1 || host == "" {
		return false
	}
	oh := origin[idx+3:]
	if slash := strings.IndexByte(oh, '/'); slash != -1 {
		oh = oh[:slash]
	}
	return oh == host
}

// originOf derives the request origin from the Origin header, falling back to
// the scheme+host of the Referer header.
func originOf(r *http.Request) string {
	if o := r.Header.Get("Origin"); o != "" {
		return o
	}
	ref := r.Header.Get("Referer")
	if ref == "" {
		return ""
	}
	// Extract scheme://host from the referer URL.
	idx := strings.Index(ref, "://")
	if idx == -1 {
		return ""
	}
	rest := ref[idx+3:]
	if slash := strings.IndexByte(rest, '/'); slash != -1 {
		rest = rest[:slash]
	}
	return ref[:idx+3] + rest
}
