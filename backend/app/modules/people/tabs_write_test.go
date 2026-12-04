package people_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func ownerTok(t *testing.T) string { return testkit.Demo(t, "cray", "owner@cray.test").Access }

func TestAdminBankNameCheckAndHold(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	path := "/admin/people/" + id + "/bank"
	// a name that is not the employee's is refused with the field reason
	bad := send(t, "PUT", hr, path, map[string]any{"bank_name": "Zenith Bank", "account_name": "Somebody Else", "account_number": "0011223344", "currency": "NGN"})
	require.Equal(t, 422, bad.Status, string(bad.Body))
	require.Contains(t, string(bad.Body), "account_name")
	require.Contains(t, string(bad.Body), "does not match")
	// first and last name in either order passes and the account is held 3 working days
	ok := send(t, "PUT", hr, path, map[string]any{"bank_name": "Zenith Bank", "account_name": strings.ToUpper(str(e, "last_name")) + " zed", "account_number": "0011223344", "currency": "NGN"})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	require.Equal(t, true, ok.Data()["on_hold"])
	eff, err := time.Parse("2006-01-02", str(ok.Data(), "effective_from"))
	require.NoError(t, err)
	n := time.Now().UTC()
	d := time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC)
	for left := 3; left > 0; {
		d = d.AddDate(0, 0, 1)
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			left--
		}
	}
	// the hold skips the tenant's public holidays as well, so it is never earlier than 3 plain working days
	require.False(t, eff.Before(d), "effective %s, earliest %s", eff, d)
	require.True(t, eff.Before(d.AddDate(0, 0, 12)))
	require.NotContains(t, string(ok.Body), "0011223344")
	// a second change supersedes the first and the pay block lists both, masked
	require.Equal(t, 200, send(t, "PUT", hr, path, map[string]any{"bank_name": "GTBank", "account_name": "Zed " + str(e, "last_name"), "account_number": "0099887766", "currency": "NGN"}).Status)
	pay := get(t, ownerTok(t), "/admin/people/"+id).Data()["pay"].(map[string]any)
	require.Equal(t, "GTBank", pay["bank_name"])
	require.Equal(t, true, pay["bank_on_hold"])
	hist := pay["bank_history"].([]any)
	require.Len(t, hist, 2)
	require.NotContains(t, jsonStr(pay), "0099887766")
	// hr_admin has no payroll:read: no pay block at all
	require.Nil(t, get(t, hr, "/admin/people/"+id).Data()["pay"])
	// unauthenticated and employee callers cannot write it
	require.Equal(t, 403, send(t, "PUT", empTok(t), path, map[string]any{"bank_name": "Z", "account_name": "Z", "account_number": "123456", "currency": "NGN"}).Status)
}

func jsonStr(m map[string]any) string {
	b, _ := json.Marshal(m)
	return string(b)
}

func TestAdminDeleteDocument(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	rec := multipartReq(t, "/admin/people/"+id+"/documents", hr, "contract.pdf", "application/pdf", []byte(pdfBytes), map[string]string{"type": "contract", "name": "Contract", "expires_at": "2030-01-01"})
	require.Equal(t, 201, rec.Code, rec.Body.String())
	doc := jsonOf(t, rec.Body.Bytes())["data"].(map[string]any)
	did := str(doc, "id")
	require.Equal(t, "verified", doc["status"])
	require.Equal(t, "2030-01-01", doc["expires_at"])
	// only people:write may delete
	require.Equal(t, 403, send(t, "DELETE", empTok(t), "/admin/people/"+id+"/documents/"+did, nil).Status)
	require.Equal(t, 404, send(t, "DELETE", acmeTok(t), "/admin/people/"+id+"/documents/"+did, nil).Status)
	require.Equal(t, 204, send(t, "DELETE", hr, "/admin/people/"+id+"/documents/"+did, nil).Status)
	require.Equal(t, 404, send(t, "DELETE", hr, "/admin/people/"+id+"/documents/"+did, nil).Status)
	require.NotContains(t, string(get(t, hr, "/admin/people/"+id).Body), did)
	require.Equal(t, 404, rawGet(t, hr, "/admin/people/"+id+"/documents/"+did+"/download").Code)
}

func TestAdminHistoryNote(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	path := "/admin/people/" + id + "/history"
	r := send(t, "POST", hr, path, map[string]any{"note": "Verbal warning about timekeeping", "effective": "2026-02-02"})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "note", r.Data()["kind"])
	require.Equal(t, "2026-02-02", r.Data()["effective_at"])
	require.Contains(t, string(get(t, hr, path).Body), "Verbal warning")
	require.Contains(t, string(get(t, hr, "/admin/people/"+id).Body), "Verbal warning")
	// validation reasons are per field
	for _, tc := range []struct {
		body  map[string]any
		field string
	}{
		{map[string]any{"note": "  "}, "note"},
		{map[string]any{}, "note"},
		{map[string]any{"note": "x", "effective": "not-a-date"}, "effective"},
		{map[string]any{"note": "x", "effective": "2999-01-01"}, "effective"},
		{map[string]any{"note": strings.Repeat("x", 1001)}, "note"},
	} {
		bad := send(t, "POST", hr, path, tc.body)
		require.Equal(t, 422, bad.Status, string(bad.Body))
		require.Contains(t, string(bad.Body), tc.field)
	}
	require.Equal(t, 403, send(t, "POST", empTok(t), path, map[string]any{"note": "x"}).Status)
	require.Equal(t, 404, send(t, "POST", acmeTok(t), path, map[string]any{"note": "tenant isolation"}).Status)
}

func TestAdminPatchStartDate(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	r := send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"start_date": "2026-01-12"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Equal(t, "2026-01-12", get(t, hr, "/admin/people/"+id).Data()["start_date"])
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"start_date": "12/01/2026"}).Status)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"start_date": nil}).Status)
	require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"start_date": "1960-01-01"}).Status)
}
