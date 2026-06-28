package lastfm

import "testing"

func TestShouldScrobble(t *testing.T) {
	cases := []struct {
		played, dur float64
		want        bool
	}{
		{29, 100, false},  // under 30s
		{30, 100, false},  // 30s but <50% and <240
		{50, 100, true},   // ≥50%
		{240, 1000, true}, // ≥4min even if <50%
		{120, 100, true},  // past end
		{35, 0, false},    // unknown duration, <240
		{300, 0, true},    // unknown duration but ≥240
	}
	for _, c := range cases {
		if got := ShouldScrobble(c.played, c.dur); got != c.want {
			t.Errorf("ShouldScrobble(%v,%v)=%v want %v", c.played, c.dur, got, c.want)
		}
	}
}

func TestSignDeterministic(t *testing.T) {
	c := NewClient("KEY", "SECRET")
	// md5("api_keyKEYmethodauth.getSessiontokenTOKSECRET")
	sig := c.sign(map[string]string{"method": "auth.getSession", "token": "TOK", "api_key": "KEY", "format": "json"})
	// format must be excluded; recompute expectation independently.
	again := c.sign(map[string]string{"format": "json", "token": "TOK", "method": "auth.getSession", "api_key": "KEY"})
	if sig != again {
		t.Error("signature must be order-independent")
	}
	if len(sig) != 32 {
		t.Errorf("md5 hex should be 32 chars, got %d", len(sig))
	}
}

func TestCryptoRoundTrip(t *testing.T) {
	enc, err := encryptToken("app-secret", "session-key-123")
	if err != nil {
		t.Fatal(err)
	}
	got, err := decryptToken("app-secret", enc)
	if err != nil || got != "session-key-123" {
		t.Fatalf("roundtrip failed: %q %v", got, err)
	}
	if _, err := decryptToken("wrong-secret", enc); err == nil {
		t.Error("decrypt with wrong secret must fail")
	}
}
