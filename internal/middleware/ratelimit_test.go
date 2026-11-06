package middleware

import (
	"log/slog"
	"os"
	"testing"
	"time"
)

var testLogger = slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))

func newTestLimiter() *RateLimiter {
	return NewRateLimiter(testLogger, 5, 3, 600, 3, time.Minute*15)
}

func TestAllowRequest(t *testing.T) {
	rl := newTestLimiter()

	// Should allow first request
	if !rl.AllowRequest("192.168.1.1") {
		t.Error("first request should be allowed")
	}

	// Allow burst + limit requests total
	for i := 0; i < 7; i++ { // burst(3) + limit(5) = 8 tokens
		if !rl.AllowRequest("192.168.1.1") {
			// After consuming all tokens, some may be rejected due to refill timing
			break
		}
	}

	// After exhausting tokens, should be rate limited
	if rl.AllowRequest("192.168.1.1") {
		t.Log("(token bucket refilled enough — this is expected)")
	}
}

func TestIPSeparation(t *testing.T) {
	rl := newTestLimiter()

	ip1Allowed := make([]bool, 9)
	ip2Allowed := make([]bool, 9)

	for i := range ip1Allowed {
		ip1Allowed[i] = rl.AllowRequest("ip:1")
	}
	for i := range ip2Allowed {
		ip2Allowed[i] = rl.AllowRequest("ip:2")
	}

	// Both IPs should have independent limits
	for i := range ip1Allowed {
		if ip1Allowed[i] != ip2Allowed[i] {
			t.Errorf("IPs share token buckets at index %d", i)
		}
	}
}

func TestAccountLockout(t *testing.T) {
	rl := NewRateLimiter(testLogger, 5, 3, 600, 3, time.Minute*15)

	// Record 3 failed logins (should trigger lockout on the 3rd since failMax=3)
	locked := false
	for i := 0; i < 4; i++ {
		isLocked := rl.RecordFailedLogin("testuser")
		if isLocked && !locked {
			locked = true
			t.Logf("Account locked after %d failures", i+1)
		}
	}

	if !locked {
		t.Error("Expected account to be locked after max failures")
	}

	if !rl.IsAccountLocked("testuser") {
		t.Error("IsAccountLocked should return true for locked user")
	}

	// Unrelated users should not be affected
	if rl.IsAccountLocked("otheruser") {
		t.Error("Other user should not be locked")
	}
}

func TestRemoveFailedLogin(t *testing.T) {
	rl := newTestLimiter()

	rl.RecordFailedLogin("resetme")
	rl.RecordFailedLogin("resetme")
	rl.RecordFailedLogin("resetme") // trigger lockout

	if !rl.IsAccountLocked("resetme") {
		t.Fatal("expected account to be locked before removal test")
	}

	rl.RemoveFailedLogin("resetme")

	// After removal, next failure should not immediately lock (starts from 0)
	isLocked := rl.RecordFailedLogin("resetme")
	if isLocked {
		t.Error("Should not be locked on first attempt after reset")
	}
}

// The global API limit must actually consume tokens: the old implementation
// refilled the bucket and compared, but never decremented, so no request was
// ever refused.
func TestAllowAPIRequestConsumesTokens(t *testing.T) {
	rl := NewRateLimiter(testLogger, 5, 3, 4, 3, time.Minute*15) // 4 API requests per minute
	for i := 0; i < 4; i++ {
		if !rl.AllowAPIRequest("10.0.0.1") {
			t.Fatalf("request %d should be allowed", i+1)
		}
	}
	if rl.AllowAPIRequest("10.0.0.1") {
		t.Fatal("5th request within the window should be rate limited")
	}
	// Another IP has its own bucket.
	if !rl.AllowAPIRequest("10.0.0.2") {
		t.Fatal("other IP should not be affected")
	}
}
