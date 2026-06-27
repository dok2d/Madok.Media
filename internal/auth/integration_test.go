//go:build integration

package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/dok/streaming-media-service/internal/config"
	"github.com/dok/streaming-media-service/internal/middleware"
	"github.com/go-chi/chi/v5"
	chixmw "github.com/go-chi/chi/v5/middleware"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/jackc/pgx/v5/pgxpool"
)

const integDSN = "postgres://appuser:apppass@localhost:5432/streaming_media?sslmode=disable"

type testEnv struct {
	pool   *pgxpool.Pool
	server *httptest.Server
	rl     *middleware.RateLimiter
	users  *UserStore
}

func setup(t *testing.T) *testEnv {
	t.Helper()
	if testing.Short() {
		t.Skip("skipping integration test in -short mode")
	}

	ctx := context.Background()

	// Ensure the schema exists (so this suite is independent of run order).
	migrationsPath := "file://../../migrations"
	if p := os.Getenv("AUTH_TEST_MIGRATIONS"); p != "" {
		migrationsPath = p
	}
	if m, err := migrate.New(migrationsPath, integDSN); err != nil {
		t.Fatalf("init migrator: %v", err)
	} else if err := m.Up(); err != nil && err != migrate.ErrNoChange {
		t.Fatalf("apply migrations: %v", err)
	}

	pool, err := pgxpool.New(ctx, integDSN)
	if err != nil {
		t.Fatalf("connect db: %v", err)
	}
	if err := pool.Ping(ctx); err != nil {
		t.Skipf("postgres not reachable, skipping: %v", err)
	}

	// Clean slate for the auth-related tables.
	_, err = pool.Exec(ctx, `TRUNCATE user_settings, sessions, invites, users RESTART IDENTITY CASCADE`)
	if err != nil {
		t.Fatalf("truncate: %v", err)
	}

	log := slog.New(slog.NewJSONHandler(io.Discard, &slog.HandlerOptions{Level: slog.LevelError}))
	rl := middleware.NewRateLimiter(log, 10, 5, 600, 5, 15*time.Minute)

	userStore := NewUserStore(pool, log)
	h := NewHandler(
		userStore,
		NewSessionStore(pool, log, time.Hour),
		NewInviteStore(pool, log, InviteDefaultTTL),
		NewSettingsStore(pool, log),
		rl,
		log,
		&config.Config{},
	)

	r := chi.NewRouter()
	r.Use(chixmw.RealIP)
	h.Routes(r)

	srv := httptest.NewServer(r)
	t.Cleanup(func() {
		srv.Close()
		pool.Close()
	})

	return &testEnv{pool: pool, server: srv, rl: rl, users: userStore}
}

func (e *testEnv) do(t *testing.T, method, path, token string, body any, cookies []*http.Cookie) *http.Response {
	t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, e.server.URL+path, rdr)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	// Avoid following redirects.
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("do request: %v", err)
	}
	return resp
}

func decode(t *testing.T, resp *http.Response) map[string]any {
	t.Helper()
	defer resp.Body.Close()
	var m map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&m)
	return m
}

// seedAdmin creates an admin user directly and returns a valid bearer token.
func (e *testEnv) seedAdmin(t *testing.T, username, password string) string {
	t.Helper()
	ctx := context.Background()
	hash, _ := Hash(password)
	var id string
	err := e.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash, role, is_active) VALUES ($1,$2,'admin',true) RETURNING id`,
		username, hash).Scan(&id)
	if err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	ss := NewSessionStore(e.pool, slog.Default(), time.Hour)
	tok, err := ss.Create(ctx, id, "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("seed admin session: %v", err)
	}
	return tok
}

func TestRegisterRequiresInvite(t *testing.T) {
	e := setup(t)

	resp := e.do(t, "POST", "/api/v1/auth/register", "", map[string]string{
		"invite_code": "does-not-exist",
		"username":    "newuser",
		"password":    "supersecret123",
	}, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("register without valid invite: got %d, want 404", resp.StatusCode)
	}
}

func TestFullRegisterLoginFlow(t *testing.T) {
	e := setup(t)
	adminTok := e.seedAdmin(t, "admin", "adminpassword123")

	// Admin creates an invite.
	resp := e.do(t, "POST", "/api/v1/admin/invites", adminTok, nil, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create invite: got %d, want 201", resp.StatusCode)
	}
	inv := decode(t, resp)
	code, _ := inv["code"].(string)
	if code == "" {
		t.Fatal("invite code empty")
	}

	// Register with the invite.
	resp = e.do(t, "POST", "/api/v1/auth/register", "", map[string]string{
		"invite_code": code,
		"username":    "alice",
		"password":    "alicepassword123",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("register: got %d, want 201", resp.StatusCode)
	}
	regCookies := resp.Cookies()
	reg := decode(t, resp)
	if reg["token"] == nil || reg["token"] == "" {
		t.Fatal("register did not return a token")
	}
	var sessionCookieSet bool
	for _, c := range regCookies {
		if c.Name == "session" && c.Value != "" {
			sessionCookieSet = true
		}
	}
	if !sessionCookieSet {
		t.Fatal("register did not set a valid session cookie")
	}

	// Re-using the same invite must fail.
	resp = e.do(t, "POST", "/api/v1/auth/register", "", map[string]string{
		"invite_code": code,
		"username":    "bob",
		"password":    "bobpassword12345",
	}, nil)
	if resp.StatusCode == http.StatusCreated {
		t.Fatal("invite reuse should not succeed")
	}

	// Login as alice.
	resp = e.do(t, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "alice",
		"password": "alicepassword123",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login: got %d, want 200", resp.StatusCode)
	}
	loginCookies := resp.Cookies()
	login := decode(t, resp)
	bearer, _ := login["token"].(string)
	if bearer == "" {
		t.Fatal("login did not return a token")
	}

	// /me via bearer.
	resp = e.do(t, "GET", "/api/v1/auth/me", bearer, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me via bearer: got %d, want 200", resp.StatusCode)
	}
	me := decode(t, resp)
	if me["username"] != "alice" {
		t.Fatalf("me via bearer: got username %v, want alice", me["username"])
	}

	// /me via cookie.
	resp = e.do(t, "GET", "/api/v1/auth/me", "", nil, loginCookies)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("me via cookie: got %d, want 200", resp.StatusCode)
	}
	me = decode(t, resp)
	if me["username"] != "alice" {
		t.Fatalf("me via cookie: got username %v, want alice", me["username"])
	}

	// Logout (via bearer), then /me must fail.
	resp = e.do(t, "POST", "/api/v1/auth/logout", bearer, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("logout: got %d, want 200", resp.StatusCode)
	}
	resp = e.do(t, "GET", "/api/v1/auth/me", bearer, nil, nil)
	if resp.StatusCode == http.StatusOK {
		t.Fatal("me should fail after logout")
	}
}

func TestExpiredInviteRejected(t *testing.T) {
	e := setup(t)
	adminTok := e.seedAdmin(t, "admin", "adminpassword123")

	// Insert an already-expired invite directly.
	ctx := context.Background()
	var adminID string
	_ = e.pool.QueryRow(ctx, `SELECT id FROM users WHERE username='admin'`).Scan(&adminID)
	code := "expiredcode_000000000000"
	_, err := e.pool.Exec(ctx,
		`INSERT INTO invites (code, created_by, expires_at) VALUES ($1,$2, now() - interval '1 hour')`,
		code, adminID)
	if err != nil {
		t.Fatalf("insert expired invite: %v", err)
	}
	_ = adminTok

	resp := e.do(t, "POST", "/api/v1/auth/register", "", map[string]string{
		"invite_code": code,
		"username":    "charlie",
		"password":    "charliepass1234",
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("expired invite register: got %d, want 400", resp.StatusCode)
	}
}

func TestAccountLockoutAfterFailures(t *testing.T) {
	e := setup(t)
	// Create a normal user.
	ctx := context.Background()
	hash, _ := Hash("rightpassword123")
	_, err := e.pool.Exec(ctx,
		`INSERT INTO users (username, password_hash, role, is_active) VALUES ('dave',$1,'user',true)`, hash)
	if err != nil {
		t.Fatalf("seed user: %v", err)
	}

	// 5 wrong attempts.
	for i := 0; i < 5; i++ {
		resp := e.do(t, "POST", "/api/v1/auth/login", "", map[string]string{
			"username": "dave", "password": "wrong",
		}, nil)
		resp.Body.Close()
	}

	// 6th attempt — even with the correct password — must be locked.
	resp := e.do(t, "POST", "/api/v1/auth/login", "", map[string]string{
		"username": "dave", "password": "rightpassword123",
	}, nil)
	if resp.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("locked account login: got %d, want 429", resp.StatusCode)
	}
}

func TestNonAdminForbiddenOnAdminRoutes(t *testing.T) {
	e := setup(t)

	// Seed a regular user and a session token.
	ctx := context.Background()
	hash, _ := Hash("userpassword1234")
	var id string
	_ = e.pool.QueryRow(ctx,
		`INSERT INTO users (username, password_hash, role, is_active) VALUES ('regular',$1,'user',true) RETURNING id`,
		hash).Scan(&id)
	ss := NewSessionStore(e.pool, slog.Default(), time.Hour)
	tok, _ := ss.Create(ctx, id, "test", "127.0.0.1")

	resp := e.do(t, "GET", "/api/v1/admin/users", tok, nil, nil)
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-admin on admin route: got %d, want 403", resp.StatusCode)
	}

	// Unauthenticated → 401.
	resp = e.do(t, "GET", "/api/v1/admin/users", "", nil, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated on admin route: got %d, want 401", resp.StatusCode)
	}
}

func TestAdminUserManagement(t *testing.T) {
	e := setup(t)
	adminTok := e.seedAdmin(t, "admin", "adminpassword123")

	// Create a user via admin endpoint.
	resp := e.do(t, "POST", "/api/v1/admin/users", adminTok, map[string]string{
		"username": "managed", "password": "managedpass1234", "role": "user",
	}, nil)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("admin create user: got %d, want 201", resp.StatusCode)
	}
	created := decode(t, resp)
	userObj, _ := created["user"].(map[string]any)
	uid, _ := userObj["id"].(string)
	if uid == "" {
		t.Fatal("created user id empty")
	}

	// Promote to admin.
	resp = e.do(t, "PATCH", "/api/v1/admin/users/"+uid, adminTok, map[string]any{
		"role": "admin",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch role: got %d, want 200", resp.StatusCode)
	}

	// Reset password.
	resp = e.do(t, "POST", "/api/v1/admin/users/"+uid+"/reset-password", adminTok, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reset password: got %d, want 200", resp.StatusCode)
	}
	rp := decode(t, resp)
	if np, _ := rp["new_password"].(string); len(np) < MinPasswordLength {
		t.Fatalf("reset password returned weak password: %q", rp["new_password"])
	}

	// Soft-delete (anonymize).
	resp = e.do(t, "DELETE", "/api/v1/admin/users/"+uid, adminTok, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("anonymize: got %d, want 200", resp.StatusCode)
	}
}

func TestSettingsLifecycle(t *testing.T) {
	e := setup(t)
	adminTok := e.seedAdmin(t, "admin", "adminpassword123")

	// GET creates defaults.
	resp := e.do(t, "GET", "/api/v1/users/me/settings", adminTok, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get settings: got %d, want 200", resp.StatusCode)
	}

	// PATCH theme.
	resp = e.do(t, "PATCH", "/api/v1/users/me/settings", adminTok, map[string]any{
		"theme": "dark",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("patch settings: got %d, want 200", resp.StatusCode)
	}
	out := decode(t, resp)
	if out["theme"] != "dark" {
		t.Fatalf("patch settings theme: got %v, want dark", out["theme"])
	}
}

func TestMain(m *testing.M) {
	os.Exit(m.Run())
}
