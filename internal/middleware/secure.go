package middleware

import (
	"net/http"
	"strings"
)

// SecurityHeaders adds defense-in-depth response headers to every response.
// The API is JSON and the SPA is a self-contained bundle, so a strict CSP with
// no inline/eval and self-only sources fits without breaking anything; media
// and covers are same-origin. connect-src stays 'self' — the browser never
// talks to third parties directly (artist images / Deezer are server-side).
func SecurityHeaders(next http.Handler) http.Handler {
	// media-src allows any host: internet-radio stations stream directly from
	// arbitrary third-party servers into the <audio> element (the app's own
	// media is same-origin, covered by 'self'). connect-src stays 'self' — XHR
	// never leaves the origin.
	const csp = "default-src 'self'; " +
		// https: — обложки радио-«сейчас играет» приходят прямыми URL с CDN
		// Deezer/iTunes (серверное обогащение отдаёт ссылку, картинку грузит
		// браузер); только изображения, скрипты/XHR этим не открываются.
		"img-src 'self' data: https:; " +
		"media-src 'self' blob: https: http:; " +
		"style-src 'self' 'unsafe-inline'; " + // Svelte scoped styles inject <style>
		"script-src 'self' 'wasm-unsafe-eval'; " + // wasm: Butterchurn v3 компилирует пресеты MilkDrop в WebAssembly

		"connect-src 'self'; " +
		"frame-ancestors 'none'; " +
		"base-uri 'self'; " +
		"form-action 'self'; " +
		"object-src 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", csp)
		next.ServeHTTP(w, r)
	})
}

// MaxBodyBytes caps the request body of every non-GET request to guard against
// memory-spiking oversized payloads. Uploads (avatar/cover) are well under this
// and additionally apply their own io.LimitReader, so a generous ceiling keeps
// them working while stopping absurd bodies. exceptPrefixes lists paths with
// their own (larger) limits — e.g. database-dump uploads.
func MaxBodyBytes(limit int64, exceptPrefixes ...string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
				exempt := false
				for _, p := range exceptPrefixes {
					if strings.HasPrefix(r.URL.Path, p) {
						exempt = true
						break
					}
				}
				if !exempt {
					r.Body = http.MaxBytesReader(w, r.Body, limit)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}
