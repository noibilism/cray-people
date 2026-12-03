package core_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

func TestCursorsAreTamperEvident(t *testing.T) {
	testkit.Boot(t)
	c := core.EncodeCursor("a", "b")
	vals, err := core.DecodeCursor(c)
	require.NoError(t, err)
	require.Equal(t, []string{"a", "b"}, vals)
	_, err = core.DecodeCursor(c + "x")
	require.Error(t, err)
	_, err = core.DecodeCursor("")
	require.Error(t, err)
	_, err = core.DecodeCursor("!!!")
	require.Error(t, err)
	require.EqualValues(t, 5, *core.Total(5))
}

func TestOpaqueAndCSRFTokens(t *testing.T) {
	testkit.Boot(t)
	tn, id := uuid.New(), uuid.New()
	tok, hash := core.NewOpaqueToken(tn, id)
	gt, gid, secret, err := core.ParseOpaqueToken(tok)
	require.NoError(t, err)
	require.Equal(t, tn, gt)
	require.Equal(t, id, gid)
	require.Equal(t, hash, core.OpaqueTokenHash(secret))
	_, _, _, err = core.ParseOpaqueToken("v1.bad")
	require.Error(t, err)
	_, _, _, err = core.ParseOpaqueToken("v2." + tok[3:])
	require.Error(t, err)

	c := core.NewCSRFToken("sid-1")
	require.True(t, core.ValidCSRFToken(c, "sid-1"))
	require.False(t, core.ValidCSRFToken(c, "sid-2"), "CSRF token is bound to the session")
	require.False(t, core.ValidCSRFToken("forged.value", "sid-1"))

	codes := core.NewRecoveryCodes(10)
	require.Len(t, codes, 10)
	require.Equal(t, core.RecoveryCodeHash(codes[0]), core.RecoveryCodeHash(strings.ToLower(codes[0])), "case and spacing insensitive")
	require.NotEqual(t, core.RecoveryCodeHash(codes[0]), core.RecoveryCodeHash(codes[1]))

	jt, err := core.SignClaims(core.Claims{Typ: core.TypAccess, TID: tn.String(), RegisteredClaims: core.RegisteredClaims(id.String(), core.AudTenant)}, time.Minute)
	require.NoError(t, err)
	cl, err := core.ParseClaims(jt, core.TypAccess, core.AudTenant)
	require.NoError(t, err)
	require.Equal(t, tn.String(), cl.TID)
	_, err = core.ParseClaims(jt, core.TypMFA, core.AudTenant)
	require.Error(t, err, "type confusion is rejected")
	_, err = core.ParseClaims(jt, core.TypAccess, core.AudPlatform)
	require.Error(t, err, "audience confusion is rejected")
	_, err = core.ParseClaims(jt+"x", core.TypAccess, core.AudTenant)
	require.Error(t, err)
	expired, _ := core.SignClaims(core.Claims{Typ: core.TypAccess, RegisteredClaims: core.RegisteredClaims(id.String(), core.AudTenant)}, -time.Minute)
	_, err = core.ParseClaims(expired, core.TypAccess, core.AudTenant)
	require.Error(t, err)
	// alg=none is never accepted
	none := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"none","typ":"JWT"}`)) + "." + strings.Split(jt, ".")[1] + "."
	_, err = core.ParseClaims(none, core.TypAccess, core.AudTenant)
	require.Error(t, err)
}
