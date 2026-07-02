package config

import "testing"

func TestValidateSecret(t *testing.T) {
	// Empty → auto-generated ephemeral secret (non-fatal warning).
	c := &Config{}
	warn, err := c.Validate()
	if err != nil || warn == "" || len(c.SessionCookieSecret) < 32 {
		t.Fatalf("empty secret: warn=%q err=%v secret_len=%d", warn, err, len(c.SessionCookieSecret))
	}
	// Too short → fatal.
	c2 := &Config{SessionCookieSecret: "short"}
	if _, err := c2.Validate(); err == nil {
		t.Fatal("short secret must error")
	}
	// Strong → accepted, unchanged.
	strong := "0123456789abcdef0123456789abcdef"
	c3 := &Config{SessionCookieSecret: strong}
	if warn, err := c3.Validate(); err != nil || warn != "" || c3.SessionCookieSecret != strong {
		t.Fatalf("strong secret rejected: warn=%q err=%v", warn, err)
	}
}
