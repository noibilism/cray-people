package people_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestRevealRequiresStepUpAndIsAudited(t *testing.T) {
	hr := hrTok(t)
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	pid := meID(t, empTok(t))
	path := "/admin/people/" + pid + "/reveal"
	masked := get(t, hr, "/admin/people/"+pid)
	require.NotContains(t, string(masked.Body), "1980-07-04")

	// wrong code: validation error on mfa_code, nothing revealed
	bad := send(t, "POST", hr, path, map[string]any{"field": "bank_account", "mfa_code": "000000"})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	require.Contains(t, string(bad.Body), "mfa_code")
	// missing code
	require.Equal(t, 422, send(t, "POST", hr, path, map[string]any{"field": "bank_account"}).Status)
	// unknown field, salary is never revealable
	code := testkit.Code(t)
	require.Equal(t, 422, send(t, "POST", hr, path, map[string]any{"field": "salary", "mfa_code": code}).Status)
	require.Equal(t, 422, send(t, "POST", hr, path, map[string]any{"field": "password_hash", "mfa_code": code}).Status)

	ok := send(t, "POST", hr, path, map[string]any{"field": "bank_account", "mfa_code": code})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	val := str(ok.Data(), "value")
	require.Regexp(t, `^\d{10}$`, val)
	require.Equal(t, "no-store", ok.Header.Get("Cache-Control"))
	// the same code can be reused inside the short window for another field, DOB and ids reveal too
	for _, f := range []string{"national_id", "date_of_birth", "tax_id"} {
		r := send(t, "POST", hr, path, map[string]any{"field": f, "mfa_code": code})
		require.Equal(t, 200, r.Status, f+" "+string(r.Body))
		require.NotEmpty(t, str(r.Data(), "value"))
	}
	// the value matches what the employee sees masked
	require.True(t, strings.HasSuffix(str(get(t, empTok(t), "/me/bank").Data(), "account_number_masked"), val[len(val)-4:]))

	// an employee, and a tenant admin of another tenant, cannot reveal
	require.Equal(t, 403, send(t, "POST", empTok(t), path, map[string]any{"field": "bank_account", "mfa_code": code}).Status)
	require.Equal(t, 404, send(t, "POST", acmeTok(t), path, map[string]any{"field": "bank_account", "mfa_code": testkit.Code(t)}).Status)
	require.Equal(t, 404, send(t, "POST", hr, "/admin/people/"+zeroID+"/reveal", map[string]any{"field": "bank_account", "mfa_code": code}).Status)

	// the reveal is audited without the value in the log
	au := get(t, owner, "/admin/audit?limit=10&action=people.sensitive.reveal")
	require.Equal(t, 200, au.Status, string(au.Body))
	require.Contains(t, string(au.Body), pid)
	require.NotContains(t, string(au.Body), val)
}

func TestRevealFailedAttemptsAreRateLimited(t *testing.T) {
	// a dedicated session so the limiter bucket of the other tests is untouched
	tok := testkit.Demo(t, "cray", "owner@cray.test").Access
	pid := meID(t, empTok(t))
	last := 0
	for i := 0; i < 20; i++ {
		last = send(t, "POST", tok, "/admin/people/"+pid+"/reveal", map[string]any{"field": "bank_account", "mfa_code": "111111"}).Status
		if last == 429 {
			break
		}
	}
	require.Equal(t, 429, last)
}
