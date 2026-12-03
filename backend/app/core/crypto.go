package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/google/uuid"
	"golang.org/x/crypto/hkdf"
)

// Field encryption envelope: "enc:v1:<keyid>:<base64url(nonce||ciphertext||tag)>".
// The key id is part of every stored value so keys can be rotated. The AES-256
// key is derived per tenant with HKDF-SHA256 from the keyring key and the
// tenant id; the additional authenticated data binds the ciphertext to the
// tenant and to a caller supplied label (for example "people.bank.account_number"),
// so a value copied to another tenant or column fails to decrypt.
const envelopePrefix = "enc:v1:"

// Crypto is the field-encryption keyring.
type Crypto struct {
	keys   []DataKey
	mu     sync.RWMutex
	cached map[string]cipher.AEAD
}

// NewCrypto builds a keyring. The first key is the active one.
func NewCrypto(keys []DataKey) (*Crypto, error) {
	if len(keys) == 0 {
		return nil, errors.New("core: no data keys configured")
	}
	for _, k := range keys {
		if len(k.Key) != 32 || k.ID == "" || strings.Contains(k.ID, ":") {
			return nil, errors.New("core: invalid data key")
		}
	}
	return &Crypto{keys: keys, cached: map[string]cipher.AEAD{}}, nil
}

// ActiveKeyID is the key id used for new encryptions.
func (c *Crypto) ActiveKeyID() string { return c.keys[0].ID }

func (c *Crypto) keyByID(id string) ([]byte, bool) {
	for _, k := range c.keys {
		if k.ID == id {
			return k.Key, true
		}
	}
	return nil, false
}

// DeriveTenantKey derives the 32 byte tenant key for the given keyring key id.
func (c *Crypto) DeriveTenantKey(keyID string, tenantID uuid.UUID) ([]byte, error) {
	master, ok := c.keyByID(keyID)
	if !ok {
		return nil, fmt.Errorf("core: unknown data key id %q", keyID)
	}
	return hkdfDerive(master, []byte("cray-people/field-encryption/v1"), []byte("tenant:"+tenantID.String()), 32)
}

func hkdfDerive(secret, salt, info []byte, n int) ([]byte, error) {
	r := hkdf.New(sha256.New, secret, salt, info)
	out := make([]byte, n)
	if _, err := io.ReadFull(r, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (c *Crypto) aead(keyID string, tenantID uuid.UUID) (cipher.AEAD, error) {
	ck := keyID + "|" + tenantID.String()
	c.mu.RLock()
	a, ok := c.cached[ck]
	c.mu.RUnlock()
	if ok {
		return a, nil
	}
	k, err := c.DeriveTenantKey(keyID, tenantID)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(k)
	if err != nil {
		return nil, err
	}
	g, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.cached[ck] = g
	c.mu.Unlock()
	return g, nil
}

func aad(tenantID uuid.UUID, label string) []byte {
	return []byte(tenantID.String() + "|" + label)
}

// Encrypt seals plaintext for a tenant and label.
func (c *Crypto) Encrypt(tenantID uuid.UUID, label string, plaintext []byte) (string, error) {
	if tenantID == uuid.Nil {
		return "", errors.New("core: encrypt requires a tenant")
	}
	kid := c.ActiveKeyID()
	g, err := c.aead(kid, tenantID)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, g.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := g.Seal(nonce, nonce, plaintext, aad(tenantID, label))
	return envelopePrefix + kid + ":" + base64.RawURLEncoding.EncodeToString(sealed), nil
}

// EncryptString is Encrypt for strings.
func (c *Crypto) EncryptString(tenantID uuid.UUID, label, s string) (string, error) {
	return c.Encrypt(tenantID, label, []byte(s))
}

// ParseKeyID returns the key id stored in an envelope.
func ParseKeyID(envelope string) (string, error) {
	rest, ok := strings.CutPrefix(envelope, envelopePrefix)
	if !ok {
		return "", errors.New("core: not an encrypted envelope")
	}
	kid, _, ok := strings.Cut(rest, ":")
	if !ok || kid == "" {
		return "", errors.New("core: malformed envelope")
	}
	return kid, nil
}

// Decrypt opens an envelope. Any failure returns a generic error.
func (c *Crypto) Decrypt(tenantID uuid.UUID, label, envelope string) ([]byte, error) {
	errBad := errors.New("core: decryption failed")
	rest, ok := strings.CutPrefix(envelope, envelopePrefix)
	if !ok {
		return nil, errBad
	}
	kid, b64, ok := strings.Cut(rest, ":")
	if !ok {
		return nil, errBad
	}
	raw, err := base64.RawURLEncoding.DecodeString(b64)
	if err != nil {
		return nil, errBad
	}
	g, err := c.aead(kid, tenantID)
	if err != nil {
		return nil, errBad
	}
	if len(raw) < g.NonceSize()+g.Overhead() {
		return nil, errBad
	}
	pt, err := g.Open(nil, raw[:g.NonceSize()], raw[g.NonceSize():], aad(tenantID, label))
	if err != nil {
		return nil, errBad
	}
	return pt, nil
}

// DecryptString is Decrypt returning a string.
func (c *Crypto) DecryptString(tenantID uuid.UUID, label, envelope string) (string, error) {
	b, err := c.Decrypt(tenantID, label, envelope)
	return string(b), err
}

// Rewrap re-encrypts an envelope under the active key (key rotation).
func (c *Crypto) Rewrap(tenantID uuid.UUID, label, envelope string) (string, error) {
	pt, err := c.Decrypt(tenantID, label, envelope)
	if err != nil {
		return "", err
	}
	return c.Encrypt(tenantID, label, pt)
}

// BlindIndex returns a deterministic keyed hash of value for equality search over
// encrypted columns (for example a national id lookup). Tenant and label scoped.
func (c *Crypto) BlindIndex(tenantID uuid.UUID, label, value string) string {
	k, _ := c.DeriveTenantKey(c.ActiveKeyID(), tenantID)
	return hex.EncodeToString(HMACSHA256(k, []byte("blind:"+label+":"+strings.ToLower(strings.TrimSpace(value)))))
}

// MaskTail masks all but the last n runes: "0123456789" -> "******6789".
func MaskTail(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return strings.Repeat("*", len(r))
	}
	return strings.Repeat("*", len(r)-n) + string(r[len(r)-n:])
}

// HMACSHA256 computes HMAC-SHA256.
func HMACSHA256(key, msg []byte) []byte {
	m := hmac.New(sha256.New, key)
	m.Write(msg)
	return m.Sum(nil)
}

// HMACHex is HMACSHA256 hex encoded.
func HMACHex(key []byte, msg string) string { return hex.EncodeToString(HMACSHA256(key, []byte(msg))) }

// ConstantTimeEqual compares two strings without leaking length-independent timing.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// ConstantTimeEqualBytes compares byte slices in constant time.
func ConstantTimeEqualBytes(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// VerifyHMAC checks a MAC in constant time.
func VerifyHMAC(key, msg, mac []byte) bool { return hmac.Equal(HMACSHA256(key, msg), mac) }

// RandomBytes returns n cryptographically secure random bytes.
func RandomBytes(n int) []byte {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("core: entropy source failed: " + err.Error())
	}
	return b
}

// RandomToken returns a URL-safe random token with n bytes of entropy.
func RandomToken(n int) string { return base64.RawURLEncoding.EncodeToString(RandomBytes(n)) }

// DeriveKey derives a purpose-bound 32 byte key from a secret with HKDF.
func DeriveKey(secret string, purpose string) []byte {
	k, _ := hkdfDerive([]byte(secret), []byte("cray-people/keys/v1"), []byte(purpose), 32)
	return k
}

// SHA256Hex hashes s.
func SHA256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}
