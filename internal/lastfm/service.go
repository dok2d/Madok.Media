package lastfm

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

const maxRetries = 20

// authStateTTL bounds how long an issued web-auth state stays valid.
const authStateTTL = 15 * time.Minute

type authState struct {
	nonce   string
	expires time.Time
}

type Service struct {
	pool   *pgxpool.Pool
	log    *slog.Logger
	client *Client
	secret string

	// Pending web-auth flows: user id → state issued with the auth URL. The
	// callback must present the same state, so a token pushed into someone
	// else's browser (a crafted ?token= link) cannot bind a foreign Last.fm
	// account to their profile.
	authMu     sync.Mutex
	authStates map[string]authState
}

func NewService(pool *pgxpool.Pool, log *slog.Logger, client *Client, secret string) *Service {
	return &Service{pool: pool, log: log, client: client, secret: secret, authStates: map[string]authState{}}
}

// newAuthState issues a fresh state for the user's web-auth flow.
func (s *Service) newAuthState(uid string) string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	st := hex.EncodeToString(b)
	s.authMu.Lock()
	defer s.authMu.Unlock()
	for u, a := range s.authStates {
		if time.Now().After(a.expires) {
			delete(s.authStates, u)
		}
	}
	s.authStates[uid] = authState{nonce: st, expires: time.Now().Add(authStateTTL)}
	return st
}

// consumeAuthState checks the callback's state against the one issued for the
// user and invalidates it (single use).
func (s *Service) consumeAuthState(uid, state string) bool {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	a, ok := s.authStates[uid]
	if !ok || state == "" || a.nonce != state || time.Now().After(a.expires) {
		return false
	}
	delete(s.authStates, uid)
	return true
}

func (s *Service) Enabled() bool { return s.client.Enabled() }

// ── Token storage (encrypted) ──────────────────────────────────────

func (s *Service) saveToken(ctx context.Context, uid, sessionKey string) error {
	enc, err := encryptToken(s.secret, sessionKey)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `UPDATE users SET lastfm_token=$2, updated_at=now() WHERE id=$1`, uid, enc)
	return err
}

func (s *Service) loadToken(ctx context.Context, uid string) (string, bool) {
	var enc []byte
	if err := s.pool.QueryRow(ctx, `SELECT lastfm_token FROM users WHERE id=$1`, uid).Scan(&enc); err != nil || enc == nil {
		return "", false
	}
	sk, err := decryptToken(s.secret, enc)
	if err != nil {
		return "", false
	}
	return sk, true
}

func (s *Service) clearToken(ctx context.Context, uid string) error {
	_, err := s.pool.Exec(ctx, `UPDATE users SET lastfm_token=NULL, updated_at=now() WHERE id=$1`, uid)
	return err
}

// Connected reports whether the user has a stored session key.
func (s *Service) Connected(ctx context.Context, uid string) bool {
	_, ok := s.loadToken(ctx, uid)
	return ok
}

// ── Track lookup ───────────────────────────────────────────────────

func (s *Service) trackScrobble(ctx context.Context, trackID string, ts int64) (Scrobble, bool, float64) {
	var artist, album *string
	var title string
	var dur *float64
	err := s.pool.QueryRow(ctx, `
		SELECT t.title, ar.name, al.title, t.duration_seconds
		FROM tracks t LEFT JOIN artists ar ON ar.id=t.artist_id LEFT JOIN albums al ON al.id=t.album_id
		WHERE t.id=$1`, trackID).Scan(&title, &artist, &album, &dur)
	if err != nil || artist == nil || *artist == "" || title == "" {
		return Scrobble{}, false, 0 // Last.fm rejects entries without artist/title
	}
	sc := Scrobble{Artist: *artist, Track: title, Timestamp: ts}
	if album != nil {
		sc.Album = *album
	}
	d := 0.0
	if dur != nil {
		d = *dur
		sc.Duration = int(d)
	}
	return sc, true, d
}

// ── Scrobbler hooks (called by history, audio only) ────────────────

func (s *Service) NowPlaying(ctx context.Context, uid, trackID string) {
	if !s.Enabled() {
		return
	}
	sk, ok := s.loadToken(ctx, uid)
	if !ok {
		return
	}
	sc, valid, _ := s.trackScrobble(ctx, trackID, time.Now().Unix())
	if !valid {
		return
	}
	if err := s.client.UpdateNowPlaying(ctx, sk, sc); err != nil {
		_ = s.client.UpdateNowPlaying(ctx, sk, sc) // one retry
	}
}

func (s *Service) MaybeScrobble(ctx context.Context, uid, trackID string, played float64, startedAt time.Time) {
	if !s.Enabled() {
		return
	}
	sk, ok := s.loadToken(ctx, uid)
	if !ok {
		return
	}
	sc, valid, dur := s.trackScrobble(ctx, trackID, startedAt.Unix())
	if !valid || !ShouldScrobble(played, dur) {
		return
	}
	if err := s.client.Scrobble(ctx, sk, []Scrobble{sc}); err != nil {
		s.enqueue(ctx, uid, sc) // offline → queue for retry
	}
}

func (s *Service) enqueue(ctx context.Context, uid string, sc Scrobble) {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO lastfm_pending_scrobbles (user_id, artist, track, album, duration, ts)
		VALUES ($1,$2,$3,$4,$5,$6)`,
		uid, sc.Artist, sc.Track, nullStr(sc.Album), nullInt(sc.Duration), sc.Timestamp)
	if err != nil {
		s.log.Warn("enqueue pending scrobble failed", "error", err)
	}
}

// ── Offline retry worker ───────────────────────────────────────────

func (s *Service) RunWorker(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushPending(ctx)
		}
	}
}

func (s *Service) flushPending(ctx context.Context) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT user_id FROM lastfm_pending_scrobbles WHERE failed=false`)
	if err != nil {
		return
	}
	var users []string
	for rows.Next() {
		var u string
		if rows.Scan(&u) == nil {
			users = append(users, u)
		}
	}
	rows.Close()

	for _, uid := range users {
		sk, ok := s.loadToken(ctx, uid)
		if !ok {
			continue
		}
		s.flushUser(ctx, uid, sk)
	}
}

func (s *Service) flushUser(ctx context.Context, uid, sk string) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, artist, track, album, duration, ts, retries FROM lastfm_pending_scrobbles
		WHERE user_id=$1 AND failed=false ORDER BY ts LIMIT 50`, uid)
	if err != nil {
		return
	}
	type pending struct {
		id      string
		sc      Scrobble
		retries int
	}
	var batch []pending
	for rows.Next() {
		var p pending
		var album *string
		var dur *int
		if err := rows.Scan(&p.id, &p.sc.Artist, &p.sc.Track, &album, &dur, &p.sc.Timestamp, &p.retries); err != nil {
			continue
		}
		if album != nil {
			p.sc.Album = *album
		}
		if dur != nil {
			p.sc.Duration = *dur
		}
		batch = append(batch, p)
	}
	rows.Close()
	if len(batch) == 0 {
		return
	}

	items := make([]Scrobble, len(batch))
	for i, p := range batch {
		items[i] = p.sc
	}
	if err := s.client.Scrobble(ctx, sk, items); err != nil {
		// Bump retries; mark failed past the cap.
		for _, p := range batch {
			failed := p.retries+1 >= maxRetries
			_, _ = s.pool.Exec(ctx,
				`UPDATE lastfm_pending_scrobbles SET retries=retries+1, last_attempt_at=now(), failed=$2 WHERE id=$1`,
				p.id, failed)
		}
		return
	}
	for _, p := range batch {
		_, _ = s.pool.Exec(ctx, `DELETE FROM lastfm_pending_scrobbles WHERE id=$1`, p.id)
	}
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
func nullInt(v int) interface{} {
	if v == 0 {
		return nil
	}
	return v
}
