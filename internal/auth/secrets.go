// Package auth handles panel authentication, API keys and client tokens.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"

	"golang.org/x/crypto/argon2"
)

// RandomToken returns a URL-safe random string with n bytes of entropy.
func RandomToken(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// HashToken hashes a high-entropy token for storage.
func HashToken(tok string) []byte {
	h := sha256.Sum256([]byte(tok))
	return h[:]
}

// NewAPIKey returns a new key ("oc_live_…" / "oc_test_…") and its display prefix.
func NewAPIKey(mode string) (key, prefix string) {
	key = "oc_" + mode + "_" + RandomToken(30)
	return key, key[:len("oc_"+mode+"_")+6]
}

// MgmtTokenPrefix starts every management token.
const MgmtTokenPrefix = "oc_mgmt_"

// NewMgmtToken returns a new management token ("oc_mgmt_" and 256 random
// bits) and its display prefix.
func NewMgmtToken() (token, prefix string) {
	token = MgmtTokenPrefix + RandomToken(32)
	return token, token[:len(MgmtTokenPrefix)+6]
}

// NewClientToken returns a browser token.
func NewClientToken() string { return "oc_ct_" + RandomToken(30) }

// Password hashing parameters (argon2id, RFC 9106 second recommendation).
const (
	argonTime    = 3
	argonMemory  = 64 * 1024
	argonThreads = 2
	argonKeyLen  = 32
)

// MinPasswordLength is the minimum length of a password that is set or changed. Existing passwords still sign in.
const MinPasswordLength = 12

// CheckPasswordPolicy validates a new password.
func CheckPasswordPolicy(pw string) error {
	if len([]rune(pw)) < MinPasswordLength {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLength)
	}
	if len(pw) > 256 {
		return errors.New("password is too long")
	}
	return nil
}

// HashPassword returns an encoded argon2id hash.
// hashSlots caps concurrent argon2id work (64 MiB each) so a flood of sign-in
// attempts queues instead of exhausting memory.
var hashSlots = make(chan struct{}, max(2, min(runtime.NumCPU(), 8)))

func argonKey(pw, salt []byte, t, m uint32, p uint8, n uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey(pw, salt, t, m, p, n)
}

func HashPassword(pw string) string {
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		panic(err)
	}
	key := argonKey([]byte(pw), salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key))
}

// dummyHash is compared against when a user does not exist, to keep timing similar.
var dummyHash = HashPassword(RandomToken(16))

// VerifyPassword checks pw against an encoded hash. An empty hash never matches.
func VerifyPassword(encoded, pw string) bool {
	if encoded == "" {
		VerifyPassword(dummyHash, pw)
		return false
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var m uint32
	var t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false
	}
	got := argonKey([]byte(pw), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1
}
