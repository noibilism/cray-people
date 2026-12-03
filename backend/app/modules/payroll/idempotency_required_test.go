package payroll_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

// SEC-003: money moving payroll routes refuse a request without an Idempotency-Key and reject malformed keys.
func TestMoneyMovingRoutesRequireIdempotencyKey(t *testing.T) {
	a := who(t)
	const id = "00000000-0000-0000-0000-000000000001"
	for _, c := range []struct{ path, token string }{
		{"/admin/payroll/runs/" + id + "/pay", a.fin.Access},
		{"/admin/payroll/runs/" + id + "/approve", a.fin.Access},
		{"/admin/payroll/runs/" + id + "/reject", a.fin.Access},
		{"/admin/payroll/runs/" + id + "/reverse", a.owner.Access},
	} {
		r := testkit.Do(t, testkit.Req{Method: "POST", Path: c.path, Token: c.token, Body: map[string]any{}})
		require.Equal(t, 400, r.Status, "%s: %s", c.path, r.Body)
		require.Contains(t, string(r.Body), "Idempotency-Key")
		r = testkit.Do(t, testkit.Req{Method: "POST", Path: c.path, Token: c.token, Body: map[string]any{}, Headers: map[string]string{"Idempotency-Key": "bad key!"}})
		require.Equal(t, 400, r.Status, "%s: %s", c.path, r.Body)
	}
}
