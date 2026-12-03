package people_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestMyProfileAndSelfEdit(t *testing.T) {
	emp := empTok(t)
	p := get(t, emp, "/me/profile")
	require.Equal(t, 200, p.Status, string(p.Body))
	d := p.Data()
	require.Equal(t, "tunde.bello@cray.test", d["email"])
	// salary and bank number are never part of the profile
	require.NotContains(t, string(p.Body), "salary")
	require.NotContains(t, string(p.Body), "account_number\"")

	// direct edits
	r := send(t, "PATCH", emp, "/me/profile", map[string]any{"phone": "+2348011112222", "preferred_name": "Tee"})
	require.Equal(t, 200, r.Status, string(r.Body))
	after := get(t, emp, "/me/profile").Data()
	require.Equal(t, "+2348011112222", after["phone"])
	t.Cleanup(func() { send(t, "PATCH", emp, "/me/profile", map[string]any{"preferred_name": nil}) })

	// validation
	require.Equal(t, 422, send(t, "PATCH", emp, "/me/profile", map[string]any{"phone": "abc"}).Status)
	require.Equal(t, 422, send(t, "PATCH", emp, "/me/profile", map[string]any{"personal_email": "not-mail"}).Status)
	require.Equal(t, 422, send(t, "PATCH", emp, "/me/profile", map[string]any{"job_title": "CEO"}).Status, "job fields are not self-editable")
	require.Equal(t, 422, send(t, "PATCH", emp, "/me/profile", map[string]any{"phone": strings.Repeat("1", 80)}).Status)

	// sensitive fields become pending change requests and leave the record unchanged
	oldAddr := after["address"]
	r = send(t, "PATCH", emp, "/me/profile", map[string]any{"address": "1 New Street, Lagos"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, oldAddr, get(t, emp, "/me/profile").Data()["address"])
	crs := get(t, emp, "/me/change-requests")
	require.Equal(t, 200, crs.Status)
	var found map[string]any
	for _, x := range crs.List() {
		m := x.(map[string]any)
		if m["field"] == "address" && m["status"] == "pending" {
			found = m
		}
	}
	require.NotNil(t, found, string(crs.Body))
	require.Equal(t, "1 New Street, Lagos", found["new_value"])
	// a second request for the same field supersedes the first (one open request per field)
	send(t, "PATCH", emp, "/me/profile", map[string]any{"address": "2 Newer Street, Lagos"})
	n := 0
	for _, x := range get(t, emp, "/me/change-requests?status=pending").List() {
		if x.(map[string]any)["field"] == "address" {
			n++
		}
	}
	require.Equal(t, 1, n)
}

func TestMyBankMaskedAndChangeRequestFlow(t *testing.T) {
	emp := empTok(t)
	b := get(t, emp, "/me/bank")
	require.Equal(t, 200, b.Status, string(b.Body))
	require.Regexp(t, `^\*+\d{4}$`, b.Data()["account_number_masked"])

	// a bank change goes through approval and the number is never echoed in clear
	r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "bank_account", "value": "0123456789", "details": map[string]any{"bank_name": "Access Bank", "account_name": "Tunde Bello"}})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.NotContains(t, string(r.Body), "0123456789")
	id := str(r.Data(), "id")
	adm := get(t, hrTok(t), "/admin/change-requests?status=pending&limit=100")
	require.NotContains(t, string(adm.Body), "0123456789")
	require.Contains(t, string(adm.Body), id)

	// validation: unknown field, bad number, empty value
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "salary", "value": "1"}).Status)
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "bank_account", "value": "12ab"}).Status)
	require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "address", "value": ""}).Status)

	// self approval is refused: the requester cannot decide their own request (they have no admin rights anyway)
	require.Equal(t, 403, send(t, "POST", emp, "/admin/change-requests/"+id+"/approve", nil).Status)

	// approve applies the change
	ap := send(t, "POST", hrTok(t), "/admin/change-requests/"+id+"/approve", nil)
	require.Equal(t, 200, ap.Status, string(ap.Body))
	require.Equal(t, "approved", ap.Data()["status"])
	nb := get(t, emp, "/me/bank").Data()
	require.Equal(t, "Access Bank", nb["bank_name"])
	require.True(t, strings.HasSuffix(str(nb, "account_number_masked"), "6789"))
	// deciding twice is a conflict
	require.Equal(t, 409, send(t, "POST", hrTok(t), "/admin/change-requests/"+id+"/approve", nil).Status)
	// cancelling a decided request is a conflict
	require.Equal(t, 409, send(t, "POST", emp, "/me/change-requests/"+id+"/cancel", nil).Status)
}

func TestChangeRequestRejectCancelAndRace(t *testing.T) {
	emp, hr := empTok(t), hrTok(t)
	r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "emergency_contact_name", "value": "Jane Doe"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := str(r.Data(), "id")
	// rejecting requires a reason
	require.Equal(t, 422, send(t, "POST", hr, "/admin/change-requests/"+id+"/reject", map[string]any{"reason": ""}).Status)
	rj := send(t, "POST", hr, "/admin/change-requests/"+id+"/reject", map[string]any{"reason": "Please attach proof"})
	require.Equal(t, 200, rj.Status, string(rj.Body))
	require.Equal(t, "rejected", rj.Data()["status"])

	// cancel by the owner
	r = send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "emergency_contact_phone", "value": "+2348012345678"})
	require.Equal(t, 201, r.Status, string(r.Body))
	cid := str(r.Data(), "id")
	require.Equal(t, 204, send(t, "POST", emp, "/me/change-requests/"+cid+"/cancel", nil).Status)
	require.Equal(t, 409, send(t, "POST", hr, "/admin/change-requests/"+cid+"/approve", nil).Status)

	// approve race: exactly one winner
	r = send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "emergency_contact_relationship", "value": "Cousin"})
	require.Equal(t, 201, r.Status, string(r.Body))
	rid := str(r.Data(), "id")
	codes := make(chan int, 6)
	for i := 0; i < 6; i++ {
		go func() { codes <- send(t, "POST", hr, "/admin/change-requests/"+rid+"/approve", nil).Status }()
	}
	ok, conflict := 0, 0
	for i := 0; i < 6; i++ {
		switch <-codes {
		case 200:
			ok++
		case 409:
			conflict++
		}
	}
	require.Equal(t, 1, ok)
	require.Equal(t, 5, conflict)
	require.Equal(t, "Cousin", get(t, emp, "/me/profile").Data()["emergency_contact_relationship"])
}

func TestAdminCreatedChangeRequestAndList(t *testing.T) {
	hr := hrTok(t)
	p := findPerson(t, "ibrahim.bello")
	r := send(t, "POST", hr, "/admin/change-requests", map[string]any{"employee_id": str(p, "id"), "field": "phone", "value": "+2348099990000"})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, 404, send(t, "POST", hr, "/admin/change-requests", map[string]any{"employee_id": zeroID, "field": "phone", "value": "+2348099990000"}).Status)
	l := get(t, hr, "/admin/change-requests?status=pending&limit=2")
	require.Equal(t, 200, l.Status)
	require.LessOrEqual(t, len(l.List()), 2)
	require.Equal(t, 422, get(t, hr, "/admin/change-requests?status=bogus").Status)
	require.LessOrEqual(t, len(get(t, hr, "/admin/change-requests?limit=500").List()), 100)
}
