package streaming

import (
	"testing"
	"time"
)

// A bare id in a stream URL is accepted only as a UUID: it reaches SQL and (for
// HLS) a filesystem path under HLS_DIR.
func TestMediaIDRe(t *testing.T) {
	for _, ok := range []string{"11111111-1111-1111-1111-111111111111", "ABCDEF01-2345-6789-abcd-ef0123456789"} {
		if !mediaIDRe.MatchString(ok) {
			t.Errorf("%q must be accepted", ok)
		}
	}
	for _, bad := range []string{"", ".", "..", "x", "11111111-1111-1111-1111-11111111111", "../../backups", "a-1-vod"} {
		if mediaIDRe.MatchString(bad) {
			t.Errorf("%q must be rejected", bad)
		}
	}
}

func TestTokenIDRecoversExpired(t *testing.T) {
	const secret, kind, id = "s3cr3t", "video", "11111111-1111-1111-1111-111111111111"
	// An EXPIRED token must fail verifyToken but still yield its id via tokenID
	// (the HLS session-fallback path that keeps long videos playing past TTL).
	tok := signToken(secret, kind, id, time.Now().Add(-time.Hour))
	if _, ok := verifyToken(secret, kind, tok); ok {
		t.Fatal("expired token must not verify")
	}
	got, ok := tokenID(secret, kind, tok)
	if !ok || got != id {
		t.Fatalf("tokenID = %q,%v; want %q,true", got, ok, id)
	}
	// Tampered id must be rejected (MAC covers the id).
	if _, ok := tokenID(secret, kind, "22222222.0.deadbeef"); ok {
		t.Fatal("tampered token must not yield an id")
	}
	// Wrong kind must be rejected.
	if _, ok := tokenID(secret, "audio", tok); ok {
		t.Fatal("token for a different kind must not verify")
	}
}
