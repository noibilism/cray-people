package people_test

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A bank change requested by the employee goes through the same name check and hold as an HR change: the check
// runs when the request is made and again when it is approved, and the approved account is held, not effective.
func TestBankChangeRequestNameCheckAndHoldOnApproval(t *testing.T) {
	emp, hr := empTok(t), hrTok(t)
	mine := get(t, emp, "/me/bank").Data()
	before := str(mine, "account_number_masked")

	// someone else's name is refused when the request is made
	bad := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "bank_account", "value": "0123400000", "details": map[string]any{"bank_name": "Access Bank", "account_name": "Somebody Else"}})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	require.Contains(t, string(bad.Body), "account_name")
	require.Equal(t, before, str(get(t, emp, "/me/bank").Data(), "account_number_masked"), "nothing changed")

	// one shared name part is not enough either
	one := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "bank_account", "value": "0123400000", "details": map[string]any{"bank_name": "Access Bank", "account_name": "Tunde Someone"}})
	require.Equal(t, 422, one.Status, string(one.Body))

	// the employee's own name is accepted, and approval makes the account a held change
	r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "bank_account", "value": "0123400001", "details": map[string]any{"bank_name": "Access Bank", "account_name": "Bello Tunde"}})
	require.Equal(t, 201, r.Status, string(r.Body))
	ap := send(t, "POST", hr, "/admin/change-requests/"+str(r.Data(), "id")+"/approve", nil)
	require.Equal(t, 200, ap.Status, string(ap.Body))
	nb := get(t, emp, "/me/bank").Data()
	require.Equal(t, true, nb["on_hold"], "an approved change is held for 3 working days")
	require.NotEmpty(t, str(nb, "effective_from"))
	require.Equal(t, "Access Bank", nb["bank_name"])
}
