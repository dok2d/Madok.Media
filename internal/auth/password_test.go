package auth

import "testing"

func TestHashAndVerify(t *testing.T) {
	password := "test-password-1234567890"

	hashed, err := Hash(password)
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	if len(hashed) == 0 {
		t.Fatal("Hash returned empty string")
	}

	if !Verify(hashed, password) {
		t.Error("Verify should return true for correct password")
	}

	if Verify(hashed, "wrong-password") {
		t.Error("Verify should return false for wrong password")
	}
}

func TestBcryptCostIsAtLeast12(t *testing.T) {
	password := "cost-test-password-1234567890"

	hashed, err := Hash(password)
	if err != nil {
		t.Fatalf("Hash failed: %v", err)
	}

	// bcrypt cost is encoded as $2a$12$ — check the prefix
	expectedPrefix := "$2a$12$"
	if len(hashed) < len(expectedPrefix) || hashed[:len(expectedPrefix)] != expectedPrefix {
		t.Errorf("Expected hash to start with %q but got %q", expectedPrefix, hashed[:min(len(expectedPrefix), len(hashed))])
	}
}
