package core

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
	contractshttp "github.com/goravel/framework/contracts/http"
)

type jwtRegistered = jwt.RegisteredClaims

func rawJSON(b []byte) json.RawMessage {
	if len(b) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}

type bearer struct {
	token      string
	fromCookie bool
}

// accessTokenFrom reads the Authorization bearer token, else the access cookie.
func accessTokenFrom(r *http.Request) bearer {
	if h := r.Header.Get("Authorization"); h != "" {
		if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
			return bearer{token: strings.TrimSpace(h[7:])}
		}
		return bearer{}
	}
	if c, err := r.Cookie(CookieAccess); err == nil && c.Value != "" {
		return bearer{token: c.Value, fromCookie: true}
	}
	return bearer{}
}

// OriginGuard rejects browser requests whose Origin is neither allowlisted nor
// the API's own origin. Requests without Origin (non-browser) pass.
func OriginGuard(ctx contractshttp.Context) error {
	r := ctx.Request().Origin()
	origin := r.Header.Get("Origin")
	if origin == "" || !isUnsafeMethod(r.Method) {
		return nil
	}
	if OriginAllowed(origin) {
		return nil
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	if strings.EqualFold(origin, scheme+"://"+r.Host) {
		return nil
	}
	return ErrForbidden("Cross-origin request blocked")
}

// csrfCheck validates the double-submit token for cookie authenticated unsafe requests.
func csrfCheck(ctx contractshttp.Context, sid string) error {
	r := ctx.Request().Origin()
	if err := OriginGuard(ctx); err != nil {
		return err
	}
	hdr := r.Header.Get("X-CSRF-Token")
	ck, err := r.Cookie(CookieCSRF)
	if err != nil || hdr == "" || !ConstantTimeEqual(hdr, ck.Value) || !validCSRF(hdr, sid) {
		return ErrForbidden("CSRF validation failed")
	}
	return nil
}
