package auth

import (
	"golang.org/x/crypto/bcrypt"
)

// bcryptCost is the minimum cost for bcrypt hashing.
// SPEC §18 requires cost >= 12.
const bcryptCost = 12

// Hash generates a bcrypt hash of the given password with cost ≥ 12.
func Hash(password string) (string, error) {
	bytes, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	if err != nil {
		return "", err
	}
	return string(bytes), nil
}

// Verify checks that the password matches the hash.
func Verify(hash, password string) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hash), []byte(password))
	return err == nil
}
