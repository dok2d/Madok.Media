package auth

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/dok/madok-media/internal/config"
	"github.com/dok/madok-media/internal/middleware"
	"github.com/go-chi/chi/v5"
)

// Handler provides HTTP handlers for authentication endpoints.
type Handler struct {
	userStore     *UserStore
	sessionStore  *SessionStore
	inviteStore   *InviteStore
	settingsStore *SettingsStore
	rateLimiter   *middleware.RateLimiter
	log           *slog.Logger
	cfg           *config.Config
}

// NewHandler creates a new auth handler.
func NewHandler(userStore *UserStore, sessionStore *SessionStore, inviteStore *InviteStore, settingsStore *SettingsStore, rateLimiter *middleware.RateLimiter, log *slog.Logger, cfg *config.Config) *Handler {
	return &Handler{
		userStore:     userStore,
		sessionStore:  sessionStore,
		inviteStore:   inviteStore,
		settingsStore: settingsStore,
		rateLimiter:   rateLimiter,
		log:           log,
		cfg:           cfg,
	}
}

// Routes registers all auth routes on the given router group.
func (h *Handler) Routes(r chi.Router) {
	// Public auth endpoints — protected by IP-based rate limiting.
	r.Group(func(ar chi.Router) {
		ar.Use(rateLimitAuthMiddleware(h.rateLimiter))
		ar.Post("/api/v1/auth/login", h.Login)
		ar.Post("/api/v1/auth/register", h.Register)
	})

	// Authenticated endpoints — require a valid session (cookie or bearer).
	r.Group(func(ar chi.Router) {
		ar.Use(h.requireAuth)
		ar.Post("/api/v1/auth/logout", h.Logout)
		ar.Get("/api/v1/auth/me", h.Me)
		ar.Get("/api/v1/users/me/settings", h.GetUserSettings)
		ar.Patch("/api/v1/users/me/settings", h.UpdateUserSettings)
		ar.Get("/api/v1/users/{id}/avatar", h.GetAvatar)
		ar.Put("/api/v1/users/me/avatar", h.PutAvatar)
		ar.Delete("/api/v1/users/me/avatar", h.DeleteAvatar)
	})

	// Admin endpoints — require a valid session AND the admin role.
	r.Group(func(ar chi.Router) {
		ar.Use(h.requireAuth)
		ar.Use(h.requireAdmin)
		ar.Post("/api/v1/admin/invites", h.CreateInvite)
		ar.Get("/api/v1/admin/invites", h.ListInvites)
		ar.Delete("/api/v1/admin/invites/{id}", h.RevokeInvite)
		ar.Get("/api/v1/admin/users", h.ListUsers)
		ar.Post("/api/v1/admin/users", h.CreateUser)
		ar.Patch("/api/v1/admin/users/{id}", h.UpdateUser)
		ar.Delete("/api/v1/admin/users/{id}", h.AnonymizeUser)
		ar.Post("/api/v1/admin/users/{id}/reset-password", h.ResetPassword)
	})
}

// ── Response helpers ───────────────────────────────────────────────

type apiError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeJSON(w http.ResponseWriter, status int, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v) //nolint:errcheck
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	writeJSON(w, status, map[string]apiError{"error": {Code: code, Message: msg}})
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string) {
	c := &http.Cookie{
		Name:     "session",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cfg.SessionCookieSecure,
		SameSite: http.SameSiteLaxMode,
	}
	// Persist the cookie across browser restarts for the lifetime of the server
	// session (Max-Age = SESSION_TTL). Without Max-Age it would be a session
	// cookie cleared when the browser closes, defeating a long SESSION_TTL.
	if h.cfg.SessionTTL > 0 {
		c.MaxAge = int(h.cfg.SessionTTL.Seconds())
	}
	http.SetCookie(w, c)
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     "session",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   h.cfg.SessionCookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

// getClientIP returns the client IP from RemoteAddr. The TrustedRealIP
// middleware populates RemoteAddr from X-Forwarded-For / X-Real-IP only when the
// peer is a configured trusted proxy, so reading RemoteAddr here never trusts
// spoofable headers from arbitrary clients (which would bypass per-IP limits).
func getClientIP(r *http.Request) string {
	addr := r.RemoteAddr
	if idx := strings.LastIndex(addr, ":"); idx != -1 {
		// Strip the port, but keep bracketed IPv6 addresses intact.
		host := addr[:idx]
		host = strings.TrimPrefix(host, "[")
		host = strings.TrimSuffix(host, "]")
		return host
	}
	return addr
}

// extractToken gets session token from cookie or Authorization header.
func extractToken(r *http.Request) string {
	cookie, err := r.Cookie("session")
	if err == nil && cookie.Value != "" {
		return cookie.Value
	}
	authHeader := r.Header.Get("Authorization")
	if strings.HasPrefix(authHeader, "Bearer ") {
		return strings.TrimPrefix(authHeader, "Bearer ")
	}
	return ""
}

// ── Middleware closures ────────────────────────────────────────────

func rateLimitAuthMiddleware(rl *middleware.RateLimiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ipAddr := getClientIP(r)
			if !rl.AllowRequest(ipAddr) {
				writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests from this IP")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// requireAuth authenticates the request via session cookie or bearer token and
// injects the resolved user (id and full object) into the request context.
func (h *Handler) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := extractToken(r)
		if token == "" {
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid session")
			return
		}

		sess, err := h.sessionStore.Get(r.Context(), token)
		if err != nil {
			h.log.Warn("invalid session", "error", err)
			writeError(w, http.StatusUnauthorized, "unauthorized", "session expired or invalid")
			return
		}

		user, err := h.userStore.GetByID(r.Context(), sess.UserID)
		if err != nil || !user.IsActive {
			writeError(w, http.StatusForbidden, "forbidden", "account inactive or not found")
			return
		}

		ctx := WithUser(r.Context(), user.ID)
		ctx = WithUserObj(ctx, user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// Authenticate resolves the user from a session cookie or bearer token without
// writing a response. Returns the user id and true on success. Used by streaming
// handlers that also accept signed URLs.
func (h *Handler) Authenticate(r *http.Request) (string, bool) {
	token := extractToken(r)
	if token == "" {
		return "", false
	}
	sess, err := h.sessionStore.Get(r.Context(), token)
	if err != nil {
		return "", false
	}
	user, err := h.userStore.GetByID(r.Context(), sess.UserID)
	if err != nil || !user.IsActive {
		return "", false
	}
	return user.ID, true
}

// RequireAuth is the exported session-authentication middleware, for other
// packages (e.g. the scanner admin routes) to protect their endpoints.
func (h *Handler) RequireAuth(next http.Handler) http.Handler { return h.requireAuth(next) }

// RequireAdmin is the exported admin-role middleware. It MUST be chained after
// RequireAuth (which populates the authenticated user in the context).
func (h *Handler) RequireAdmin(next http.Handler) http.Handler { return h.requireAdmin(next) }

// requireAdmin must run after requireAuth; it rejects non-admin users with 403.
func (h *Handler) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserObjFromContext(r.Context())
		if !ok {
			writeError(w, http.StatusUnauthorized, "unauthorized", "authentication required")
			return
		}
		if user.Role != "admin" {
			writeError(w, http.StatusForbidden, "forbidden", "admin access required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ── Request/Response types ────────────────────────────────────────

type loginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type registerRequest struct {
	InviteCode string `json:"invite_code"`
	Username   string `json:"username"`
	Password   string `json:"password"`
}

type createUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
}

type updateUserPatch struct {
	Role   *string `json:"role,omitempty"`
	Active *bool   `json:"active,omitempty"`
}

type resetPasswordRequest struct {
	NewPassword string `json:"new_password"`
}

// msgPasswordTooShort derives from MinPasswordLength so the message can never
// drift from the rule again (it used to say 12 while the check was 8).
var msgPasswordTooShort = fmt.Sprintf("password must be at least %d characters", MinPasswordLength)

// ── HTTP Handlers ──────────────────────────────────────────────────

// Login handles POST /api/v1/auth/login.
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing username or password")
		return
	}

	ipAddr := getClientIP(r)

	// Check account lockout
	if h.rateLimiter.IsAccountLocked(req.Username) {
		h.log.Warn("login attempt on locked account", "username", req.Username, "ip", ipAddr)
		writeError(w, http.StatusTooManyRequests, "account_locked", "account temporarily locked due to too many failed attempts")
		return
	}

	ctx := r.Context()
	user, err := h.userStore.GetByUsername(ctx, req.Username)
	// Spend a bcrypt comparison even when the user doesn't exist, so response
	// timing doesn't reveal whether a username is registered (enumeration).
	if (err != nil && !VerifyDummy(req.Password)) || (err == nil && !Verify(user.PasswordHash, req.Password)) {
		h.rateLimiter.RecordFailedLogin(req.Username)
		h.log.Warn("failed login", "username", req.Username, "ip", ipAddr)
		writeError(w, http.StatusUnauthorized, "unauthorized", "invalid credentials")
		return
	}

	token, err := h.sessionStore.Create(ctx, user.ID, r.UserAgent(), ipAddr)
	if err != nil {
		h.log.Error("session creation failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not create session")
		return
	}

	// Successful login clears any accumulated failed-attempt counter.
	h.rateLimiter.RemoveFailedLogin(req.Username)

	h.setSessionCookie(w, token)

	// The session token is delivered only as an HttpOnly cookie — never in the
	// body — so JavaScript (and any XSS) can't read it.
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user":       userInfoFromUser(user),
		"cookie_set": true,
	})
}

// Register handles POST /api/v1/auth/register.
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req registerRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing fields in request body")
		return
	}

	ctx := r.Context()

	// Validate username: 3-32 chars, alphanumeric + underscore
	if !ValidateUsername(req.Username) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "username must be 3-32 characters of letters, digits, or underscores")
		return
	}

	// Validate password length
	if !ValidatePassword(req.Password) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", msgPasswordTooShort)
		return
	}

	// Check invite code validity
	invite, err := h.inviteStore.GetByCode(ctx, req.InviteCode)
	if err != nil || invite == nil {
		writeError(w, http.StatusNotFound, "not_found", "invalid invite code")
		return
	}
	if invite.Status != "active" {
		statusMsg := "already used"
		if invite.Status == "expired" {
			statusMsg = "invite link has expired"
		}
		writeError(w, http.StatusBadRequest, "invalid_invite", statusMsg)
		return
	}

	// Hash password
	hashedPassword, err := Hash(req.Password)
	if err != nil {
		h.log.Error("bcrypt hash failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not process registration")
		return
	}

	// ── Transactional block: create user + mark invite + set defaults ──
	tx, err := h.userStore.Pool().Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "database error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	// 1. Create user record
	var userID string
	err = tx.QueryRow(
		ctx, `INSERT INTO users (username, password_hash, role, is_active) VALUES ($1, $2, 'user', true) RETURNING id`,
		req.Username, hashedPassword,
	).Scan(&userID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique") {
			writeError(w, http.StatusConflict, "username_taken", "username already exists")
		} else {
			writeError(w, http.StatusInternalServerError, "server_error", "registration failed")
		}
		return
	}

	// 2. Mark invite as used within the same transaction
	result, _ := tx.Exec(ctx, `UPDATE invites SET used_by = $2, used_at = now() WHERE code = $1 AND used_by IS NULL AND used_at IS NULL`, req.InviteCode, userID)
	if result.RowsAffected() == 0 {
		writeError(w, http.StatusBadRequest, "invalid_invite", "invite not found or already used")
		return
	}

	// 3. Insert default settings for the new user
	eqBytes, _ := json.Marshal(map[string]interface{}(nil))
	volBytes, _ := json.Marshal(map[string]interface{}(nil))
	audioLangPriority := []string{"en"}

	_, _ = tx.Exec(ctx,
		`INSERT INTO user_settings (user_id, theme, audio_lang_priority, equalizer_profile, playback_mode, crossfade_seconds, volume_extended) VALUES ($1, 'system', $2, $3, 'gapless', 3.0, $4)`,
		userID, audioLangPriority, eqBytes, volBytes,
	)

	err = tx.Commit(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not complete registration")
		return
	}

	// ── Create session outside transaction ──
	ipAddr := getClientIP(r)
	token, err := h.sessionStore.Create(ctx, userID, r.UserAgent(), ipAddr)
	if err != nil {
		h.log.Error("session creation failed after registration", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "session error")
		return
	}

	h.setSessionCookie(w, token)

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"user":       userInfoFromUser(&User{ID: userID, Username: req.Username, Role: "user", IsActive: true, CreatedAt: time.Now()}),
		"cookie_set": true,
	})
}

// Logout handles POST /api/v1/auth/logout.
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	token := extractToken(r)
	ctx := r.Context()

	if token != "" {
		_ = h.sessionStore.Delete(ctx, token)
	}

	h.clearSessionCookie(w)
	writeJSON(w, http.StatusOK, map[string]string{"message": "logged out"})
}

// Me returns the current authenticated user's info.
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	userID, ok := UserFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized", "")
		return
	}

	user, err := h.userStore.GetByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	writeJSON(w, http.StatusOK, userInfoFromUser(user))
}

// GetUserSettings retrieves the current user's settings.
func (h *Handler) GetUserSettings(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserFromContext(r.Context())

	// Persist defaults on first access (idempotent).
	if err := h.settingsStore.EnsureDefaults(r.Context(), userID); err != nil {
		h.log.Warn("ensure default settings failed", "error", err)
	}

	settings, err := h.settingsStore.Get(r.Context(), userID)
	if err != nil {
		h.log.Error("get settings failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not load settings")
		return
	}

	user, err := h.userStore.GetByID(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user":     userInfoFromUser(user),
		"settings": settings,
	})
}

// UpdateUserSettings handles partial PATCH updates to user settings.
func (h *Handler) UpdateUserSettings(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserFromContext(r.Context())

	var patch SettingsPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed request body")
		return
	}

	settings, err := h.settingsStore.Update(r.Context(), userID, patch)
	if err != nil {
		h.log.Error("update settings failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not update settings")
		return
	}

	writeJSON(w, http.StatusOK, settings)
}

// ── Invite endpoints ───────────────────────────────────────────────

// CreateInvite generates a new invite link.
func (h *Handler) CreateInvite(w http.ResponseWriter, r *http.Request) {
	userID, _ := UserFromContext(r.Context())

	invite, err := h.inviteStore.Create(r.Context(), userID)
	if err != nil {
		h.log.Error("create invite failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not create invite")
		return
	}

	host := "" // filled by reverse proxy; for now just return the code
	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"id":         invite.ID,
		"code":       invite.Code,
		"url":        host + "/register?invite=" + invite.Code,
		"expires_at": invite.ExpiresAt.Format(time.RFC3339),
	})
}

// ListInvites returns paginated list of invites filtered by status.
func (h *Handler) ListInvites(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	invites, err := h.inviteStore.List(r.Context(), status, limit, offset)
	if err != nil {
		h.log.Error("list invites failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not load invites")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"invites": invites,
		"total":   len(invites),
		"limit":   limit,
		"offset":  offset,
	})
}

// RevokeInvite deletes an invite link.
func (h *Handler) RevokeInvite(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	err := h.inviteStore.Revoke(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "not_found", "invite not found or already used")
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "invite revoked"})
}

// ── Admin user endpoints ───────────────────────────────────────────

// ListUsers returns paginated list of all users.
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	offset, _ := strconv.Atoi(r.URL.Query().Get("offset"))

	if limit <= 0 || limit > 100 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}

	users, err := h.userStore.List(r.Context(), limit, offset)
	if err != nil {
		h.log.Error("list users failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not load users")
		return
	}

	total, err := h.userStore.CountTotal(r.Context())
	if err != nil {
		total = int64(len(users))
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"users":  userInfoSliceFromUserSlice(users),
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// CreateUser creates a user directly (bypassing invite flow). Used for bootstrap.
func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "missing username and password")
		return
	}

	if !ValidateUsername(req.Username) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "invalid username format")
		return
	}
	if !ValidatePassword(req.Password) {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", msgPasswordTooShort)
		return
	}
	if req.Role == "" {
		req.Role = "user"
	}
	if req.Role != "admin" && req.Role != "user" {
		writeError(w, http.StatusUnprocessableEntity, "validation_error", "role must be 'admin' or 'user'")
		return
	}

	hashedPassword, err := Hash(req.Password)
	if err != nil {
		h.log.Error("bcrypt hash failed", "error", err)
		writeError(w, http.StatusInternalServerError, "server_error", "could not create user")
		return
	}

	ctx := r.Context()

	tx, err := h.userStore.Pool().Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "database error")
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var userID string
	err = tx.QueryRow(
		ctx, `INSERT INTO users (username, password_hash, role, is_active) VALUES ($1, $2, $3, true) RETURNING id`,
		req.Username, hashedPassword, req.Role,
	).Scan(&userID)
	if err != nil {
		if strings.Contains(err.Error(), "duplicate key") || strings.Contains(err.Error(), "unique") {
			writeError(w, http.StatusConflict, "username_taken", "username already exists")
			return
		}
		writeError(w, http.StatusInternalServerError, "server_error", "could not create user")
		return
	}

	// Insert default settings within transaction
	eqBytes, _ := json.Marshal(map[string]interface{}(nil))
	volBytes, _ := json.Marshal(map[string]interface{}(nil))
	audioLangPriority := []string{"en"}
	_, _ = tx.Exec(ctx,
		`INSERT INTO user_settings (user_id, theme, audio_lang_priority, equalizer_profile, playback_mode, crossfade_seconds, volume_extended) VALUES ($1, 'system', $2, $3, 'gapless', 3.0, $4)`,
		userID, audioLangPriority, eqBytes, volBytes,
	)

	err = tx.Commit(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not complete creation")
		return
	}

	writeJSON(w, http.StatusCreated, map[string]interface{}{
		"user":     userInfoFromUser(&User{ID: userID, Username: req.Username, Role: req.Role, IsActive: true}),
		"password": req.Password, // Return plaintext for bootstrap purposes
	})
}

// UpdateUser changes a user's role or active status.
func (h *Handler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	var patch updateUserPatch
	if err := json.NewDecoder(r.Body).Decode(&patch); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "malformed request body")
		return
	}

	ctx := r.Context()

	// An admin may not change their own role or deactivate themselves (avoids
	// locking the last admin out / accidental self-demotion).
	if self, _ := UserFromContext(ctx); self == id {
		if patch.Role != nil {
			writeError(w, http.StatusForbidden, "forbidden", "cannot change your own role")
			return
		}
		if patch.Active != nil && !*patch.Active {
			writeError(w, http.StatusForbidden, "forbidden", "cannot deactivate yourself")
			return
		}
	}

	if patch.Role != nil {
		if err := h.userStore.UpdateRole(ctx, id, *patch.Role); err != nil {
			writeError(w, http.StatusBadRequest, "validation_error", err.Error())
			return
		}
	}

	if patch.Active != nil {
		if err := h.userStore.ToggleActive(ctx, id, *patch.Active); err != nil {
			writeError(w, http.StatusInternalServerError, "server_error", "could not update user status")
			return
		}
	}

	user, _ := h.userStore.GetByID(ctx, id)
	writeJSON(w, http.StatusOK, userInfoFromUser(user))
}

// AnonymizeUser soft-deletes a user account.
func (h *Handler) AnonymizeUser(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	if self, _ := UserFromContext(r.Context()); self == id {
		writeError(w, http.StatusForbidden, "forbidden", "cannot delete yourself")
		return
	}

	tx, err := h.userStore.Pool().Begin(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "database error")
		return
	}
	defer tx.Rollback(r.Context()) //nolint:errcheck

	result, err := tx.Exec(r.Context(), `UPDATE users SET is_active = false, username = 'deleted_' || id WHERE id = $1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "could not anonymize user")
		return
	}
	if result.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not_found", "user not found")
		return
	}

	err = tx.Commit(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server_error", "commit failed")
		return
	}

	_, _ = h.sessionStore.DeleteByUser(r.Context(), id)
	h.log.Info("user anonymized", "user_id", id)
	writeJSON(w, http.StatusOK, map[string]string{"message": "user anonymized"})
}

// ResetPassword generates or accepts a new password for the given user.
func (h *Handler) ResetPassword(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")

	var req resetPasswordRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err == nil && req.NewPassword != "" {
		if !ValidatePassword(req.NewPassword) {
			writeError(w, http.StatusUnprocessableEntity, "validation_error", msgPasswordTooShort)
			return
		}
		hashed, _ := Hash(req.NewPassword)
		_ = h.userStore.SetPasswordHash(r.Context(), id, hashed)
		// A reset means the old credentials are compromised or lost — every
		// existing session of the account is revoked along with the password.
		_, _ = h.sessionStore.DeleteByUser(r.Context(), id)
		writeJSON(w, http.StatusOK, map[string]interface{}{
			"new_password": req.NewPassword,
		})
		return
	}

	password := generateRandomPassword()
	hashed, _ := Hash(password)
	_ = h.userStore.SetPasswordHash(r.Context(), id, hashed)
	_, _ = h.sessionStore.DeleteByUser(r.Context(), id)

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"user_id":      id,
		"new_password": password,
	})
}

// ── Bootstrap command ──────────────────────────────────────────────

type bootstrapResult struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Role     string `json:"role"`
	Created  bool   `json:"created"`
	Message  string `json:"message,omitempty"`
}

// BootstrapAdmin creates the first admin user if none exists.
func (h *Handler) BootstrapAdmin(username string) (*bootstrapResult, error) {
	if username == "" {
		username = os.Getenv("BOOTSTRAP_ADMIN_USERNAME")
	}
	if username == "" {
		return nil, errors.New("no username specified for bootstrap")
	}

	ctx := context.Background()

	hasAdmin, err := h.userStore.HasAnyAdmin(ctx)
	if err != nil {
		return nil, fmt.Errorf("check existing admins: %w", err)
	}

	if hasAdmin {
		return &bootstrapResult{
			Username: username,
			Message:  "an admin account already exists — nothing to do",
		}, nil
	}

	// Use the password from the environment if provided, otherwise generate one.
	password := os.Getenv("BOOTSTRAP_ADMIN_PASSWORD")
	if password == "" {
		password = generateRandomPassword()
	} else if !ValidatePassword(password) {
		return nil, fmt.Errorf("BOOTSTRAP_ADMIN_PASSWORD must be at least %d characters", MinPasswordLength)
	}

	hashed, err := Hash(password)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}

	tx, err := h.userStore.Pool().Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin transaction: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck

	var userID string
	err = tx.QueryRow(
		ctx, `INSERT INTO users (username, password_hash, role, is_active) VALUES ($1, $2, 'admin', true) RETURNING id`,
		username, hashed,
	).Scan(&userID)
	if err != nil {
		return nil, fmt.Errorf("create first admin: %w", err)
	}

	eqBytes, _ := json.Marshal(map[string]interface{}(nil))
	volBytes, _ := json.Marshal(map[string]interface{}(nil))
	audioLangPriority := []string{"en"}
	_, _ = tx.Exec(ctx,
		`INSERT INTO user_settings (user_id, theme, audio_lang_priority, equalizer_profile, playback_mode, crossfade_seconds, volume_extended) VALUES ($1, 'system', $2, $3, 'gapless', 3.0, $4)`,
		userID, audioLangPriority, eqBytes, volBytes,
	)

	err = tx.Commit(ctx)
	if err != nil {
		return nil, fmt.Errorf("commit bootstrap: %w", err)
	}

	h.log.Info("bootstrap admin created", "username", username, "id", userID)

	return &bootstrapResult{
		Username: username,
		Password: password,
		Role:     "admin",
		Created:  true,
	}, nil
}

// ── Helper functions ───────────────────────────────────────────────

func userInfoFromUser(u *User) interface{} {
	return map[string]interface{}{
		"id":         u.ID,
		"username":   u.Username,
		"role":       u.Role,
		"is_active":  u.IsActive,
		"created_at": u.CreatedAt.Format(time.RFC3339),
		"has_avatar": u.HasAvatar,
	}
}

func userInfoSliceFromUserSlice(users []User) []interface{} {
	result := make([]interface{}, len(users))
	for i, u := range users {
		result[i] = userInfoFromUser(&u)
	}
	return result
}

// generateRandomPassword creates a random 16-char password using crypto-secure source.
func generateRandomPassword() string {
	const chars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789!@#$%^&*()-_=+"
	b := make([]byte, 16)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			b[i] = chars[0]
		} else {
			b[i] = chars[n.Int64()]
		}
	}
	return string(b)
}
