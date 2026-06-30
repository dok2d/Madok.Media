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

// dummyHash is a valid bcrypt hash (cost 12) of a value no user can have. It is
// used to spend an equivalent bcrypt comparison when a username is unknown, so
// login timing doesn't reveal whether an account exists.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("madok-timing-equalizer-\x00-not-a-password"), bcryptCost)

// VerifyDummy runs a throwaway bcrypt comparison to equalize timing on the
// user-not-found path. Always returns false.
func VerifyDummy(password string) bool {
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
	return false
}
