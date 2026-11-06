package middleware

import (
	"log/slog"
	"sync"
	"time"
)

// RateLimiter is an in-memory sliding-window rate limiter with account lockout support.
type RateLimiter struct {
	mu          sync.Mutex
	ipBuckets   map[string]*tokenBucket // IP → bucket
	accountLock map[string]accountState // username → state
	lastSweep   time.Time               // last stale-bucket sweep (see sweepLocked)
	log         *slog.Logger

	// Config
	ipLimit         int // requests per window
	windowSize      time.Duration
	burstSize       int           // burst allowance above limit
	accountFailMax  int           // max failed logins before lockout
	lockoutDuration time.Duration // how long to lock out after failMax failures

	// Global API rate limit
	apiLimitPerIP int
}

type tokenBucket struct {
	tokens float64
	last   time.Time
}

type accountState struct {
	failCount    int
	lockUntil    time.Time
	lastFailTime time.Time
}

// NewRateLimiter creates a new rate limiter instance.
func NewRateLimiter(log *slog.Logger, ipLimit, burst, apiLimitPerIP int, accountFailMax int, lockoutDur time.Duration) *RateLimiter {
	if ipLimit <= 0 {
		ipLimit = 10
	}
	if burst < 0 {
		burst = 5
	}
	if apiLimitPerIP <= 0 {
		apiLimitPerIP = 600
	}
	if accountFailMax <= 0 {
		accountFailMax = 5
	}
	if lockoutDur <= 0 {
		lockoutDur = 15 * time.Minute
	}

	return &RateLimiter{
		ipBuckets:       make(map[string]*tokenBucket),
		accountLock:     make(map[string]accountState),
		log:             log,
		ipLimit:         ipLimit,
		windowSize:      time.Minute,
		burstSize:       burst,
		accountFailMax:  accountFailMax,
		lockoutDuration: lockoutDur,
		apiLimitPerIP:   apiLimitPerIP,
	}
}

// AllowRequest checks if a request from the given IP is allowed.
// Returns (allowed, remaining tokens).
func (rl *RateLimiter) AllowRequest(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	tb, exists := rl.ipBuckets[ip]
	if !exists {
		tb = &tokenBucket{tokens: float64(rl.burstSize + rl.ipLimit), last: now}
		rl.ipBuckets[ip] = tb
	}

	// Refill tokens based on elapsed time
	elapsed := now.Sub(tb.last).Seconds()
	refill := elapsed / rl.windowSize.Seconds() * float64(rl.ipLimit)
	tb.tokens += refill
	if tb.tokens > float64(rl.burstSize+rl.ipLimit) {
		tb.tokens = float64(rl.burstSize + rl.ipLimit)
	}
	tb.last = now

	if tb.tokens < 1 {
		return false
	}

	tb.tokens--
	return true
}

// AllowAPIRequest checks global API rate limit for an IP.
func (rl *RateLimiter) AllowAPIRequest(ip string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()
	rl.sweepLocked(now)
	tb, exists := rl.ipBuckets["__api:"+ip]
	if !exists {
		tb = &tokenBucket{tokens: float64(rl.apiLimitPerIP), last: now}
		rl.ipBuckets["__api:"+ip] = tb
	}

	elapsed := now.Sub(tb.last).Seconds()
	refill := elapsed / rl.windowSize.Seconds() * float64(rl.apiLimitPerIP)
	tb.tokens += refill
	if tb.tokens > float64(rl.apiLimitPerIP) {
		tb.tokens = float64(rl.apiLimitPerIP)
	}
	tb.last = now

	if tb.tokens < 1 {
		return false
	}
	tb.tokens-- // the request consumes a token — without this the limit never triggered
	return true
}

// sweepLocked drops buckets idle long enough to be fully refilled — otherwise
// the map grows one entry per unique client IP forever. Runs at most every 10
// minutes; the caller must hold rl.mu.
func (rl *RateLimiter) sweepLocked(now time.Time) {
	if now.Sub(rl.lastSweep) < 10*time.Minute {
		return
	}
	rl.lastSweep = now
	stale := 10 * time.Minute
	if rl.windowSize > stale {
		stale = rl.windowSize
	}
	for ip, tb := range rl.ipBuckets {
		if now.Sub(tb.last) > stale {
			delete(rl.ipBuckets, ip)
		}
	}
	// accountLock тоже растёт по одной записи на КАЖДЫЙ присланный username
	// (включая несуществующие) — поток логинов со случайными именами
	// неограниченно раздувал карту. Чистим записи вне окна блокировки и без
	// свежих неудач.
	for user, st := range rl.accountLock {
		if st.lockUntil.Before(now) && now.Sub(st.lastFailTime) > stale {
			delete(rl.accountLock, user)
		}
	}
}

// RecordFailedLogin records a failed login attempt and returns whether the account is locked.
func (rl *RateLimiter) RecordFailedLogin(username string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	state, exists := rl.accountLock[username]
	if !exists {
		state = accountState{}
	}

	// Check if still in lockout period
	if state.lockUntil.After(time.Now()) {
		state.failCount++ // increment even during lockout for tracking
		rl.accountLock[username] = state
		return true // locked
	}

	// Reset counter if enough time has passed since last failure (>1 min gap)
	if state.failCount > 0 && !state.lastFailTime.IsZero() && time.Since(state.lastFailTime).Minutes() > 1 {
		state.failCount = 0
	}

	state.failCount++
	state.lastFailTime = time.Now()
	if state.failCount >= rl.accountFailMax {
		state.lockUntil = time.Now().Add(rl.lockoutDuration)
		rl.log.Warn("account locked due to too many failures", "username", username, "lock_until", state.lockUntil.Format(time.RFC3339))
	}
	rl.accountLock[username] = state
	return false
}

// IsAccountLocked returns whether the given account is currently locked.
func (rl *RateLimiter) IsAccountLocked(username string) bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	state, exists := rl.accountLock[username]
	if !exists {
		return false
	}
	return state.lockUntil.After(time.Now())
}

// RemoveFailedLogin clears failed login count (after successful auth).
func (rl *RateLimiter) RemoveFailedLogin(username string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	delete(rl.accountLock, username)
}
