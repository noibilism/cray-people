package core

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/crypto/argon2"
)

// PasswordHasher hashes passwords with argon2id over HMAC-SHA256(pepper, password).
// The pre-hash caps input length (no long-password DoS) and binds hashes to the
// server-side pepper so a database leak alone cannot be attacked offline.
type PasswordHasher struct {
	pepper  []byte
	memory  uint32
	time    uint32
	threads uint8
	sem     chan struct{}
}

// NewPasswordHasher builds a hasher. Concurrent hashes are capped at GOMAXPROCS (never fewer than two), which follows the
// container CPU limit: each one allocates 19 MiB of fresh memory, so a cap based on the host's core count (runtime.NumCPU
// reports the host on shared platforms) could spike memory by gigabytes under a burst of logins.
func NewPasswordHasher(pepper string, memoryKB, timeCost uint32, threads uint8) *PasswordHasher {
	n := runtime.GOMAXPROCS(0)
	if n < 2 {
		n = 2
	}
	return &PasswordHasher{pepper: []byte(pepper), memory: memoryKB, time: timeCost, threads: threads, sem: make(chan struct{}, n)}
}

func (h *PasswordHasher) prehash(pw string) []byte {
	m := hmac.New(sha256.New, h.pepper)
	m.Write([]byte(pw))
	return m.Sum(nil)
}

// Hash returns "$argon2id$v=19$m=..,t=..,p=..$salt$hash".
func (h *PasswordHasher) Hash(pw string) (string, error) {
	h.sem <- struct{}{}
	defer func() { <-h.sem }()
	salt := RandomBytes(16)
	sum := argon2.IDKey(h.prehash(pw), salt, h.time, h.memory, h.threads, 32)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, h.memory, h.time, h.threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(sum)), nil
}

// Verify checks pw against an encoded hash in constant time. needsRehash is true
// when the stored parameters differ from the current ones.
func (h *PasswordHasher) Verify(pw, encoded string) (ok bool, needsRehash bool) {
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, false
	}
	var ver int
	if _, err := fmt.Sscanf(parts[2], "v=%d", &ver); err != nil || ver != argon2.Version {
		return false, false
	}
	var m, t uint32
	var p uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &m, &t, &p); err != nil {
		return false, false
	}
	// Refuse absurd parameters from a corrupted row (memory DoS).
	if m > 1<<20 || t > 10 || p > 16 || m < 8 || t < 1 || p < 1 {
		return false, false
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, false
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil || len(want) < 16 {
		return false, false
	}
	h.sem <- struct{}{}
	defer func() { <-h.sem }()
	got := argon2.IDKey(h.prehash(pw), salt, t, m, p, uint32(len(want))) // #nosec G115 -- length of a stored argon2 hash, bounded far below 2^32
	ok = subtle.ConstantTimeCompare(got, want) == 1
	return ok, ok && (m != h.memory || t != h.time || p != h.threads)
}

// DummyVerify burns comparable CPU time so unknown accounts are not distinguishable by latency.
func (h *PasswordHasher) DummyVerify(pw string) {
	h.sem <- struct{}{}
	defer func() { <-h.sem }()
	_ = argon2.IDKey(h.prehash(pw), []byte("dummy-salt-16byt"), h.time, h.memory, h.threads, 32)
}

var commonPasswords = map[string]bool{
	"password": true, "password1": true, "123456789012": true, "qwertyuiopas": true, "letmein12345": true,
	"welcome12345": true, "administrator": true, "changeme1234": true, "passw0rd1234": true, "iloveyou1234": true,
	"password1234": true, "password12345": true, "123456789abc": true, "abcdefghijkl": true, "111111111111": true,
}

// ValidatePasswordPolicy enforces: 12-128 chars, not a common password, not
// derived from the email, at least three of four character classes.
func ValidatePasswordPolicy(pw, email string) error {
	if len([]rune(pw)) < 12 {
		return errors.New("must be at least 12 characters")
	}
	if len(pw) > 128 {
		return errors.New("must be at most 128 characters")
	}
	lower := strings.ToLower(pw)
	if commonPasswords[lower] {
		return errors.New("is too common")
	}
	if local, _, ok := strings.Cut(strings.ToLower(email), "@"); ok && len(local) >= 4 && strings.Contains(lower, local) {
		return errors.New("must not contain your email name")
	}
	var up, lo, di, sy bool
	for _, r := range pw {
		switch {
		case unicode.IsUpper(r):
			up = true
		case unicode.IsLower(r):
			lo = true
		case unicode.IsDigit(r):
			di = true
		default:
			sy = true
		}
	}
	n := 0
	for _, b := range []bool{up, lo, di, sy} {
		if b {
			n++
		}
	}
	if n < 3 {
		return errors.New("must mix at least three of: upper case, lower case, digits, symbols")
	}
	return nil
}
