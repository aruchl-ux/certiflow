// Package auth handles password hashing, JWTs and the auth middleware.
package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strings"
	"sync"

	"golang.org/x/crypto/bcrypt"
)

const bcryptCost = 10

var ErrPasswordTooLong = errors.New("password exceeds 72 bytes")

func HashPassword(pw string) (string, error) {
	if len(pw) > 72 {
		return "", ErrPasswordTooLong
	}
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

// LegacyHash is the unsalted SHA-256 hex the TS backend stored.
func LegacyHash(pw string) string {
	sum := sha256.Sum256([]byte(pw))
	return hex.EncodeToString(sum[:])
}

// VerifyPassword checks pw against a bcrypt or legacy SHA-256 hash.
// needsUpgrade is true when pw matched a legacy hash and should be re-hashed.
func VerifyPassword(stored, pw string) (ok, needsUpgrade bool) {
	if strings.HasPrefix(stored, "$2") {
		return bcrypt.CompareHashAndPassword([]byte(stored), []byte(pw)) == nil, false
	}
	ok = subtle.ConstantTimeCompare([]byte(LegacyHash(pw)), []byte(stored)) == 1
	return ok, ok
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

// DummyVerify burns one bcrypt comparison so login takes similar time whether or not the email exists.
func DummyVerify(pw string) {
	dummyOnce.Do(func() { dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dummy-password"), bcryptCost) })
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(pw))
}
