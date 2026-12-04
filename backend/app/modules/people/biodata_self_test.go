package people_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestBioSelfServiceViewAndChangeRequest(t *testing.T) {
	hr, emp := hrTok(t), empTok(t)
	me := meID(t, emp)
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+me+"/profile", map[string]any{"blood_group": "O+", "genotype": "AS", "marital_status": "single", "city": "Lagos"}).Status)

	// the employee sees own bio data but never the health fields
	p := get(t, emp, "/me/profile")
	require.Equal(t, 200, p.Status, string(p.Body))
	require.Equal(t, "single", p.Data()["marital_status"])
	require.Equal(t, "Lagos", p.Data()["city"])
	require.NotContains(t, string(p.Body), "blood_group")
	require.NotContains(t, string(p.Body), "genotype")

	// health fields cannot be requested either
	for _, f := range []string{"blood_group", "genotype"} {
		require.Equal(t, 422, send(t, "POST", emp, "/me/change-requests", map[string]any{"field": f, "value": "AA"}).Status, f)
	}
	// bad values name the problem
	for field, val := range map[string]string{"gender": "robot", "marital_status": "complicated", "nationality": "NGA", "next_of_kin_phone": "call me"} {
		r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": field, "value": val})
		require.Equal(t, 422, r.Status, field)
	}

	// request, see it pending, HR approves, the value applies and shows up for both
	r := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "marital_status", "value": "married", "reason": "Wedding in June"})
	require.Equal(t, 201, r.Status, string(r.Body))
	require.Equal(t, "Marital status", r.Data()["label"])
	require.Equal(t, "single", r.Data()["current"])
	require.Equal(t, "married", r.Data()["requested"])
	id := str(r.Data(), "id")
	require.Equal(t, "single", get(t, emp, "/me/profile").Data()["marital_status"], "unchanged until approved")
	require.Equal(t, 403, send(t, "POST", emp, "/admin/change-requests/"+id+"/approve", nil).Status)
	ap := send(t, "POST", hr, "/admin/change-requests/"+id+"/approve", nil)
	require.Equal(t, 200, ap.Status, string(ap.Body))
	require.Equal(t, "married", get(t, emp, "/me/profile").Data()["marital_status"])
	require.Equal(t, "married", get(t, hr, "/admin/people/"+me).Data()["overview"].(map[string]any)["marital_status"])
	require.Equal(t, "O+", get(t, hr, "/admin/people/"+me).Data()["overview"].(map[string]any)["blood_group"], "health fields untouched")

	// next of kin through a request; country codes are upper cased; a newer request supersedes the open one
	one := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "nationality", "value": "gh"})
	require.Equal(t, 201, one.Status, string(one.Body))
	two := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "nationality", "value": "ng"})
	require.Equal(t, 201, two.Status)
	require.Equal(t, "GH", one.Data()["requested"])
	pend := get(t, emp, "/me/change-requests?status=pending").List()
	n := 0
	for _, x := range pend {
		if x.(map[string]any)["field"] == "nationality" {
			n++
		}
	}
	require.Equal(t, 1, n)
	require.Equal(t, 200, send(t, "POST", hr, "/admin/change-requests/"+str(two.Data(), "id")+"/approve", nil).Status)
	require.Equal(t, "NG", get(t, emp, "/me/profile").Data()["nationality"])

	// rejection leaves the value alone and needs a reason
	rj := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": "next_of_kin_name", "value": "Ada Obi"})
	require.Equal(t, 201, rj.Status)
	require.Equal(t, 422, send(t, "POST", hr, "/admin/change-requests/"+str(rj.Data(), "id")+"/reject", map[string]any{}).Status)
	require.Equal(t, 200, send(t, "POST", hr, "/admin/change-requests/"+str(rj.Data(), "id")+"/reject", map[string]any{"reason": "Please give a full name"}).Status)
	require.NotEqual(t, "Ada Obi", get(t, emp, "/me/profile").Data()["next_of_kin_name"])

	// the approval is audited
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	au := get(t, owner, "/admin/audit?limit=5&action=people.change_request.approve")
	require.Equal(t, 200, au.Status)
	require.NotEmpty(t, au.List())
}

func TestImportBioFields(t *testing.T) {
	hr := hrTok(t)
	u := strings.ToLower(testkit.Unique())
	mail := func(n string) string { return "bio." + n + "." + u + "@cray.test" }
	header := importHeader[:len(importHeader)-1] + ",gender,marital_status,nationality,state_of_origin,lga,blood_group,genotype,alternate_phone,city,state,country_of_residence,next_of_kin_name,next_of_kin_relationship,next_of_kin_phone,next_of_kin_address\n"
	row := func(n, gender, marital, nat, blood, geno, altPhone string) string {
		return fmt.Sprintf("Bio,%s,%s,Analyst,Engineering,Lagos HQ,full_time,2026-02-02,%s,%s,%s,Ogun,Abeokuta South,%s,%s,%s,Lagos,Lagos,NG,Ada Obi,Sister,+2348055550102,12 Allen Avenue\n",
			n, mail(n), gender, marital, nat, blood, geno, altPhone)
	}
	body := header +
		row("good", "Prefer not to say", "Married", "ng", "o+", "as", "+2348055550101") +
		row("gender", "robot", "single", "NG", "O+", "AA", "+2348055550101") +
		row("blood", "male", "single", "NG", "Z+", "AA", "+2348055550101") +
		row("geno", "male", "single", "NG", "O+", "XX", "+2348055550101") +
		row("nat", "male", "single", "NGA", "O+", "AA", "+2348055550101") +
		row("phone", "male", "single", "NG", "O+", "AA", "call me")
	res := importCSV(t, hr, "?partial=true", body)
	require.EqualValues(t, 1, res["created"], fmt.Sprint(res))
	require.EqualValues(t, 5, res["failed"], fmt.Sprint(res))
	byField := map[string]string{}
	for _, e := range res["errors"].([]any) {
		m := e.(map[string]any)
		byField[m["field"].(string)] = m["message"].(string)
	}
	for _, f := range []string{"gender", "blood_group", "genotype", "nationality", "alternate_phone"} {
		require.NotEmpty(t, byField[f], f+": "+fmt.Sprint(res["errors"]))
	}
	require.Contains(t, byField["gender"], "male, female")
	// bad rows were not created
	require.Empty(t, get(t, hr, "/admin/people?q="+mail("gender")).List())

	// the good row carries normalised values
	id := str(get(t, hr, "/admin/people?q="+mail("good")).List()[0].(map[string]any), "id")
	o := get(t, hr, "/admin/people/"+id).Data()["overview"].(map[string]any)
	require.Equal(t, "prefer_not_to_say", o["gender"])
	require.Equal(t, "married", o["marital_status"])
	require.Equal(t, "NG", o["nationality"])
	require.Equal(t, "O+", o["blood_group"])
	require.Equal(t, "AS", o["genotype"])
	require.Equal(t, "Ada Obi", o["next_of_kin_name"])
	require.Equal(t, "Abeokuta South", o["lga"])

	// replaying is a no-op; a changed value is an update, blank cells leave the record alone
	again := importCSV(t, hr, "", header+row("good", "Prefer not to say", "Married", "ng", "o+", "as", "+2348055550101"))
	require.EqualValues(t, 1, again["skipped"], fmt.Sprint(again))
	upd := importCSV(t, hr, "", header+row("good", "female", "Married", "ng", "o+", "as", "+2348055550101"))
	require.EqualValues(t, 1, upd["updated"], fmt.Sprint(upd))
	blank := importCSV(t, hr, "", header+row("good", "", "", "", "", "", ""))
	require.EqualValues(t, 1, blank["skipped"], fmt.Sprint(blank))
	o = get(t, hr, "/admin/people/"+id).Data()["overview"].(map[string]any)
	require.Equal(t, "female", o["gender"])
}

// Next of kin details belong to a third party: change request audits are flagged sensitive and never carry the value,
// while the approver still sees what was requested.
func TestNextOfKinChangeAuditIsSensitive(t *testing.T) {
	emp, hr := empTok(t), hrTok(t)
	u := testkit.Unique()
	for field, val := range map[string]string{"next_of_kin_name": "Kin Name " + u, "next_of_kin_phone": "+23480" + fmt.Sprint(time.Now().UnixNano()%100000000), "next_of_kin_address": "9 Kin Street " + u} {
		cr := send(t, "POST", emp, "/me/change-requests", map[string]any{"field": field, "value": val})
		require.Equal(t, 201, cr.Status, field+": "+string(cr.Body))
		id := str(cr.Data(), "id")
		require.Equal(t, val, cr.Data()["requested"], "the requester and approver still see the value")
		require.Equal(t, 200, send(t, "POST", hr, "/admin/change-requests/"+id+"/approve", nil).Status)
		require.Equal(t, 0, auditCount(t, `payload LIKE '%'||$1||'%'`, val), field+": the value must not be in the audit chain")
		require.Equal(t, 2, auditCount(t, `sensitive AND payload LIKE '%'||$1||'%'`, id), field+": create and approve audits are sensitive")
	}
}
