package providers

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Webhook verification errors.
var (
	ErrBadSignature   = errors.New("webhook: bad signature")
	ErrStaleTimestamp = errors.New("webhook: timestamp outside tolerance")
	ErrMissingHeader  = errors.New("webhook: missing signature or timestamp")
)

// DefaultWebhookTolerance is the accepted clock skew / replay window.
const DefaultWebhookTolerance = 5 * time.Minute

func hmacHex(secret string, parts ...[]byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	for _, p := range parts {
		m.Write(p)
	}
	return hex.EncodeToString(m.Sum(nil))
}

// constantTimeEqualHex compares two hex strings without leaking where they differ.
func constantTimeEqualHex(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(strings.ToLower(a)), []byte(strings.ToLower(b))) == 1
}

func checkTimestamp(ts string, now time.Time, tol time.Duration) error {
	n, err := strconv.ParseInt(strings.TrimSpace(ts), 10, 64)
	if err != nil {
		return ErrMissingHeader
	}
	if tol <= 0 {
		tol = DefaultWebhookTolerance
	}
	d := now.Sub(time.Unix(n, 0))
	if d < 0 {
		d = -d
	}
	if d > tol {
		return ErrStaleTimestamp
	}
	return nil
}

// VerifySlack checks X-Slack-Signature (v0=hex(HMAC_SHA256(secret, "v0:"+ts+":"+body)))
// and rejects timestamps outside tolerance.
func VerifySlack(signingSecret, timestamp, signature string, body []byte, now time.Time, tol time.Duration) error {
	if signingSecret == "" || signature == "" || timestamp == "" {
		return ErrMissingHeader
	}
	if err := checkTimestamp(timestamp, now, tol); err != nil {
		return err
	}
	want := "v0=" + hmacHex(signingSecret, []byte("v0:"+timestamp+":"), body)
	if !constantTimeEqualHex(want, signature) {
		return ErrBadSignature
	}
	return nil
}

// VerifyGitHub checks X-Hub-Signature-256 ("sha256=" + hex HMAC of the raw body).
func VerifyGitHub(secret, signatureHeader string, body []byte) error {
	if secret == "" || signatureHeader == "" {
		return ErrMissingHeader
	}
	if !strings.HasPrefix(signatureHeader, "sha256=") {
		return ErrBadSignature
	}
	if !constantTimeEqualHex("sha256="+hmacHex(secret, body), signatureHeader) {
		return ErrBadSignature
	}
	return nil
}

// VerifyHMAC verifies a generic scheme: signature = hex(HMAC_SHA256(secret,
// timestamp + "." + body)), optionally prefixed "sha256=" or "v1=". Several
// space/comma separated candidates are accepted to support secret rotation.
func VerifyHMAC(secret string, body []byte, timestamp, signature string, now time.Time, tol time.Duration) error {
	if secret == "" || signature == "" || timestamp == "" {
		return ErrMissingHeader
	}
	if err := checkTimestamp(timestamp, now, tol); err != nil {
		return err
	}
	want := hmacHex(secret, []byte(timestamp+"."), body)
	ok := false
	for _, cand := range strings.FieldsFunc(signature, func(r rune) bool { return r == ',' || r == ' ' }) {
		cand = strings.TrimPrefix(strings.TrimPrefix(cand, "sha256="), "v1=")
		if constantTimeEqualHex(want, cand) {
			ok = true // keep looping: constant work per candidate
		}
	}
	if !ok {
		return ErrBadSignature
	}
	return nil
}

// SignHMAC produces the signature VerifyHMAC accepts (for tests and outbound webhooks).
func SignHMAC(secret string, body []byte, timestamp string) string {
	return hmacHex(secret, []byte(timestamp+"."), body)
}
