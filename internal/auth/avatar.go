package auth

import (
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
)

const maxAvatarBytes = 2 << 20 // 2 MB

// allowedAvatarTypes is the whitelist of raster image types we accept and serve.
// SVG is intentionally excluded — it can carry <script> and would be a stored
// XSS vector when served from our own origin.
var allowedAvatarTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/gif":  true,
	"image/webp": true,
}

// GetAvatar serves a user's avatar image, or 404 when none is set (the frontend
// then falls back to initials).
func (h *Handler) GetAvatar(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var data []byte
	var mime string
	err := h.userStore.Pool().QueryRow(r.Context(),
		`SELECT avatar, COALESCE(avatar_mime, 'image/jpeg') FROM users WHERE id = $1`, id).Scan(&data, &mime)
	if err != nil || len(data) == 0 {
		http.NotFound(w, r)
		return
	}
	// Defence in depth: only ever serve whitelisted raster types, never sniff,
	// and force inline display — so a stored non-image can't be rendered/executed.
	if !allowedAvatarTypes[mime] {
		mime = "application/octet-stream"
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", "inline")
	w.Header().Set("Cache-Control", "no-cache")
	_, _ = w.Write(data)
}

// PutAvatar stores the current user's avatar from the raw request body. The
// Content-Type must be an image/* type.
func (h *Handler) PutAvatar(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserFromContext(r.Context())
	data, err := io.ReadAll(io.LimitReader(r.Body, maxAvatarBytes+1))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "could not read body")
		return
	}
	if len(data) == 0 || len(data) > maxAvatarBytes {
		writeError(w, http.StatusBadRequest, "invalid_request", "image must be 1 byte..2 MB")
		return
	}
	// Trust the bytes, not the client's Content-Type header: sniff the real type
	// and accept only whitelisted raster formats (rejects SVG/HTML → no XSS).
	mime, _, _ := strings.Cut(http.DetectContentType(data), ";") // drop "; charset=..."
	if !allowedAvatarTypes[mime] {
		writeError(w, http.StatusBadRequest, "invalid_request", "unsupported image type (use JPEG/PNG/GIF/WebP)")
		return
	}
	if _, err := h.userStore.Pool().Exec(r.Context(),
		`UPDATE users SET avatar = $2, avatar_mime = $3, updated_at = now() WHERE id = $1`,
		userID, data, mime); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not save avatar")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// DeleteAvatar clears the current user's avatar (reverts to initials).
func (h *Handler) DeleteAvatar(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserFromContext(r.Context())
	if _, err := h.userStore.Pool().Exec(r.Context(),
		`UPDATE users SET avatar = NULL, avatar_mime = NULL, updated_at = now() WHERE id = $1`,
		userID); err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not clear avatar")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
