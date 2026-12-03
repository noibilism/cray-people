package core

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Token types (the "typ" claim). Each is only accepted where it is expected, so
// an MFA step token can never be used as an access token and vice versa.
const (
	TypAccess    = "access"
	TypMFA       = "mfa"
	TypMFAEnrol  = "mfa_enrol"
	TypPlatAcc   = "platform_access"
	TypPlatMFA   = "platform_mfa"
	TypPlatEnrol = "platform_mfa_enrol"

	Issuer      = "cray-people"
	AudTenant   = "cray-people"
	AudPlatform = "cray-people-platform"
)

// Claims are the JWT claims for all token types.
type Claims struct {
	jwt.RegisteredClaims
	Typ   string `json:"typ"`
	TID   string `json:"tid,omitempty"`
	SID   string `json:"sid,omitempty"`
	Realm string `json:"realm,omitempty"`
	// Impersonation: set only on read-only support tokens.
	ImpBy string `json:"imp_by,omitempty"`
}

type signer struct {
	cur, prev       []byte
	curKID, prevKID string
}

var tokSigner *signer

func kidOf(key []byte) string {
	s := sha256.Sum256(key)
	return hex.EncodeToString(s[:4])
}

func initSigner(cfg *Config) {
	s := &signer{cur: DeriveKey(cfg.JWTSecret, "jwt:hs256")}
	s.curKID = kidOf(s.cur)
	if cfg.JWTSecretPrev != "" {
		s.prev = DeriveKey(cfg.JWTSecretPrev, "jwt:hs256")
		s.prevKID = kidOf(s.prev)
	}
	tokSigner = s
}

// SignClaims signs claims with HS256 and the current key id.
func SignClaims(c Claims, ttl time.Duration) (string, error) {
	if tokSigner == nil {
		return "", errors.New("core: signer not initialised")
	}
	now := time.Now()
	c.Issuer = Issuer
	c.IssuedAt = jwt.NewNumericDate(now)
	c.NotBefore = jwt.NewNumericDate(now.Add(-2 * time.Second))
	c.ExpiresAt = jwt.NewNumericDate(now.Add(ttl))
	if c.ID == "" {
		c.ID = uuid.NewString()
	}
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, c)
	t.Header["kid"] = tokSigner.curKID
	return t.SignedString(tokSigner.cur)
}

// ParseClaims verifies signature, algorithm, issuer, audience, expiry and token type.
func ParseClaims(token, wantTyp, wantAud string) (*Claims, error) {
	if tokSigner == nil {
		return nil, errors.New("core: signer not initialised")
	}
	var c Claims
	_, err := jwt.ParseWithClaims(token, &c, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		switch {
		case kid == tokSigner.curKID:
			return tokSigner.cur, nil
		case tokSigner.prev != nil && kid == tokSigner.prevKID:
			return tokSigner.prev, nil
		}
		return nil, errors.New("unknown key id")
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer(Issuer), jwt.WithAudience(wantAud),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithLeeway(5*time.Second))
	if err != nil {
		return nil, err
	}
	if c.Typ != wantTyp {
		return nil, errors.New("wrong token type")
	}
	return &c, nil
}

// Opaque secret tokens: "v1.<tenant>.<id>.<secret>" (tenant is "-" for platform).
// Only an HMAC of the secret is stored, so a database leak does not reveal tokens.

func tokenHash(secret string) string {
	return HMACHex(DeriveKey(AppConfig().JWTSecret, "opaque-token"), secret)
}

type opaqueToken struct {
	Tenant uuid.UUID
	ID     uuid.UUID
	Secret string
}

func newOpaque(tenant, id uuid.UUID) (token, hash string) {
	secret := RandomToken(32)
	t := "v1." + tenant.String() + "." + id.String() + "." + secret
	return t, tokenHash(secret)
}

func parseOpaque(tok string) (opaqueToken, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 4 || parts[0] != "v1" || len(tok) > 256 {
		return opaqueToken{}, errors.New("malformed token")
	}
	t, err := uuid.Parse(parts[1])
	if err != nil {
		return opaqueToken{}, errors.New("malformed token")
	}
	i, err := uuid.Parse(parts[2])
	if err != nil {
		return opaqueToken{}, errors.New("malformed token")
	}
	if len(parts[3]) < 20 {
		return opaqueToken{}, errors.New("malformed token")
	}
	return opaqueToken{Tenant: t, ID: i, Secret: parts[3]}, nil
}

// csrfToken is "<rand>.<hmac(rand|sid)>": a double-submit token bound to the session.
func newCSRF(sid string) string {
	r := RandomToken(18)
	return r + "." + csrfMAC(r, sid)
}

func csrfMAC(r, sid string) string {
	return HMACHex(DeriveKey(AppConfig().CSRFSecret, "csrf"), r+"|"+sid)
}

func validCSRF(tok, sid string) bool {
	r, mac, ok := strings.Cut(tok, ".")
	if !ok || len(r) < 10 || len(tok) > 200 {
		return false
	}
	return ConstantTimeEqual(mac, csrfMAC(r, sid))
}

var _ = fmt.Sprintf
