package streaming

import (
	"testing"
	"time"
)

func TestSignVerifyToken(t *testing.T) {
	secret := "s3cr3t"
	id := "11111111-2222-3333-4444-555555555555"

	tok := signToken(secret, "audio", id, time.Now().Add(time.Minute))
	got, ok := verifyToken(secret, "audio", tok)
	if !ok || got != id {
		t.Fatalf("verify valid token: ok=%v id=%q", ok, got)
	}

	if _, ok := verifyToken(secret, "video", tok); ok {
		t.Error("token for kind=audio must not verify for kind=video")
	}
	if _, ok := verifyToken("other", "audio", tok); ok {
		t.Error("token must not verify with a different secret")
	}

	expired := signToken(secret, "audio", id, time.Now().Add(-time.Second))
	if _, ok := verifyToken(secret, "audio", expired); ok {
		t.Error("expired token must not verify")
	}

	if _, ok := verifyToken(secret, "audio", tok+"x"); ok {
		t.Error("tampered token must not verify")
	}
	if _, ok := verifyToken(secret, "audio", "garbage"); ok {
		t.Error("malformed token must not verify")
	}
}
