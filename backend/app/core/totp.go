package core

import (
	"crypto/hmac"
	"crypto/sha1" // #nosec G505 -- RFC 6238 default algorithm, required for authenticator app compatibility
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// TOTP implements RFC 6238 (SHA-1, 6 digits, 30 s) for authenticator apps.
const (
	totpPeriod = 30
	totpDigits = 6
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// NewTOTPSecret returns a fresh base32 secret (160 bits).
func NewTOTPSecret() string { return b32.EncodeToString(RandomBytes(20)) }

// TOTPURI is the otpauth:// provisioning URI for QR codes.
func TOTPURI(issuer, account, secret string) string {
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", fmt.Sprint(totpDigits))
	q.Set("period", fmt.Sprint(totpPeriod))
	return "otpauth://totp/" + url.PathEscape(issuer+":"+account) + "?" + q.Encode()
}

func totpAt(secret string, step int64) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.ReplaceAll(secret, " ", "")))
	if err != nil {
		return "", err
	}
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], uint64(step)) // #nosec G115 -- RFC 6238 time step is a positive counter
	m := hmac.New(sha1.New, key)
	m.Write(buf[:])
	sum := m.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	code := (uint32(sum[off]&0x7f)<<24 | uint32(sum[off+1])<<16 | uint32(sum[off+2])<<8 | uint32(sum[off+3])) % 1000000
	return fmt.Sprintf("%0*d", totpDigits, code), nil
}

// TOTPCode returns the code for a time (used by tests and the dev seed).
func TOTPCode(secret string, t time.Time) (string, error) {
	return totpAt(secret, t.Unix()/totpPeriod)
}

// VerifyTOTP checks code against secret with +-1 step drift and returns the
// matching step so callers can reject replays (store the last used step).
func VerifyTOTP(secret, code string, now time.Time, lastStep int64) (step int64, ok bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != totpDigits {
		return 0, false
	}
	cur := now.Unix() / totpPeriod
	for d := int64(-1); d <= 1; d++ {
		s := cur + d
		want, err := totpAt(secret, s)
		if err != nil {
			return 0, false
		}
		if ConstantTimeEqual(want, code) && s > lastStep {
			return s, true
		}
	}
	return 0, false
}
