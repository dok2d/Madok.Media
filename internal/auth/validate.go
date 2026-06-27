package auth

import "regexp"

// MinPasswordLength is the minimum accepted password length (SPEC §7).
const MinPasswordLength = 12

var usernameRegex = regexp.MustCompile(`^[a-zA-Z0-9_]{3,32}$`)

// ValidateUsername reports whether the username is 3–32 chars of letters,
// digits or underscores.
func ValidateUsername(username string) bool {
	return usernameRegex.MatchString(username)
}

// ValidatePassword reports whether the password meets the minimum length.
func ValidatePassword(password string) bool {
	return len(password) >= MinPasswordLength
}
