package streaming

import (
	"testing"
	"time"
)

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
