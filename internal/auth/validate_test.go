package auth

import "testing"

func TestValidateUsername(t *testing.T) {
	valid := []string{"abc", "user_1", "ABC123", "a_b_c", "abcdefghijklmnopqrstuvwxyz012345"} // last = 32 chars
	for _, u := range valid {
		if !ValidateUsername(u) {
			t.Errorf("ValidateUsername(%q) = false, want true", u)
		}
	}

	invalid := []string{
		"",                                  // empty
		"ab",                                // too short
		"abcdefghijklmnopqrstuvwxyz0123456", // 33 chars, too long
		"has space",                         // space
		"with-dash",                         // dash
		"with.dot",                          // dot
		"emoji😀",                            // non-ascii
		"tab\tname",                         // control char
	}
	for _, u := range invalid {
		if ValidateUsername(u) {
			t.Errorf("ValidateUsername(%q) = true, want false", u)
		}
	}
}

func TestValidatePassword(t *testing.T) {
	if ValidatePassword("short") { // 5 chars
		t.Error("ValidatePassword(short) = true, want false")
	}
	if ValidatePassword("01234567890") { // 11 chars
		t.Error("ValidatePassword(11 chars) = true, want false")
	}
	if !ValidatePassword("012345678901") { // exactly 12
		t.Error("ValidatePassword(12 chars) = false, want true")
	}
	if !ValidatePassword("a-very-long-and-secure-password") {
		t.Error("ValidatePassword(long) = false, want true")
	}
}

func TestGenerateToken(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		tok, err := generateToken()
		if err != nil {
			t.Fatalf("generateToken: %v", err)
		}
		if len(tok) == 0 {
			t.Fatal("generateToken returned empty token")
		}
		if seen[tok] {
			t.Fatalf("generateToken produced a duplicate token: %q", tok)
		}
		seen[tok] = true
	}
}

func TestGenerateCode(t *testing.T) {
	seen := make(map[string]bool)
	for i := 0; i < 100; i++ {
		code, err := generateCode()
		if err != nil {
			t.Fatalf("generateCode: %v", err)
		}
		if len(code) == 0 {
			t.Fatal("generateCode returned empty code")
		}
		if seen[code] {
			t.Fatalf("generateCode produced a duplicate code: %q", code)
		}
		seen[code] = true
	}
}

func TestGenerateRandomPassword(t *testing.T) {
	p := generateRandomPassword()
	if !ValidatePassword(p) {
		t.Errorf("generated password %q does not meet minimum length", p)
	}
	if p == generateRandomPassword() {
		t.Error("generateRandomPassword produced identical consecutive passwords")
	}
}
