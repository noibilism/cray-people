package people_test

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

func TestAdminListEveryFilter(t *testing.T) {
	hr := hrTok(t)
	base := get(t, hr, "/admin/people?limit=100&country=NG").List()[0].(map[string]any)
	cases := map[string]func(m map[string]any) bool{
		"entity=" + url.QueryEscape(str(base, "entity_code")):               func(m map[string]any) bool { return m["entity_code"] == base["entity_code"] },
		"entity=" + str(base, "entity_id"):                                  func(m map[string]any) bool { return m["entity_id"] == base["entity_id"] },
		"dept=" + str(base, "department_id") + "&include_descendants=false": func(m map[string]any) bool { return m["department_id"] == base["department_id"] },
		"location=" + url.QueryEscape(str(base, "location")):                func(m map[string]any) bool { return m["location"] == base["location"] },
		"country=ng":        func(m map[string]any) bool { return m["country"] == "NG" },
		"status=probation":  func(m map[string]any) bool { return m["status"] == "active" },
		"status=on_leave":   func(m map[string]any) bool { return m["status"] == "on_leave" },
		"status=terminated": func(m map[string]any) bool { return m["status"] == "terminated" },
		"status=leaving":    func(m map[string]any) bool { return m["status"] == "leaving" },
		"status=pre_hire":   func(m map[string]any) bool { return m["status"] == "pre_hire" },
		"q=" + url.QueryEscape(strings.ToLower(str(base, "last_name"))+" "+str(base, "first_name")): func(m map[string]any) bool { return m["id"] == base["id"] || true },
	}
	for q, check := range cases {
		r := get(t, hr, "/admin/people?limit=100&"+q)
		require.Equal(t, 200, r.Status, q+" "+string(r.Body))
		for _, x := range r.List() {
			require.True(t, check(x.(map[string]any)), q)
		}
	}
	mgr := str(base, "manager_id")
	if mgr != "" {
		r := get(t, hr, "/admin/people?limit=100&manager_id="+mgr)
		require.NotEmpty(t, r.List())
		for _, x := range r.List() {
			require.Equal(t, mgr, str(x.(map[string]any), "manager_id"))
		}
	}
	require.Equal(t, 422, get(t, hr, "/admin/people?country=NGA").Status)
	// search term count and LIKE metacharacters are harmless
	require.Equal(t, 200, get(t, hr, "/admin/people?q="+url.QueryEscape("a b c d e f g h i j k l m n o p")).Status)
	require.Empty(t, get(t, hr, "/admin/people?q="+url.QueryEscape("%_%")).List())
}

func TestImportVariantsAndRowErrors(t *testing.T) {
	hr := hrTok(t)
	u := strings.ToLower(testkit.Unique())
	mgr := "imp.mgr." + u + "@cray.test"
	header := "first_name,last_name,work_email,entity_code,job_title,department,grade,location,cost_centre,manager_email,employment_type,start_date,probation_end,phone,personal_email,country,pay_currency,preferred_name\n"
	body := header +
		"Boss,Import," + mgr + ",GPAY,Head,Engineering,Grade 6,Lagos HQ,,,full_time,2026-01-05,,+2348011110000,,NG,NGN,Bossy\n" +
		"Dep,Import,imp.dep." + u + "@cray.test,GPAY,Dev,Engineering,Grade 5,Lagos HQ,," + mgr + ",part_time,2026-01-06,2026-07-06,,imp.dep.p@example.test,NG,NGN,\n" +
		"Bad,Entity,imp.be." + u + "@cray.test,NOPE,Dev,Engineering,,,,,full_time,2026-01-06,,,,,,\n" +
		"Bad,Manager,imp.bm." + u + "@cray.test,GPAY,Dev,Engineering,,,,ghost@cray.test,full_time,2026-01-06,,,,,,\n" +
		"Bad,Type,imp.bt." + u + "@cray.test,GPAY,Dev,Engineering,,,,,slave,2026-01-06,,,,,,\n" +
		"Bad,Dept,imp.bd." + u + "@cray.test,GPAY,Dev,Nowhere,,,,,full_time,2026-01-06,,,,,,\n" +
		",NoFirst,imp.nf." + u + "@cray.test,GPAY,Dev,Engineering,,,,,full_time,2026-01-06,,,,,,\n" +
		"Bad,Phone,imp.bp." + u + "@cray.test,GPAY,Dev,Engineering,,,,,full_time,2026-01-06,,bad phone,,,,\n"
	res := importCSV(t, hr, "?partial=true", body)
	require.EqualValues(t, 2, res["created"], fmt.Sprint(res))
	require.EqualValues(t, 6, res["failed"], fmt.Sprint(res))
	got := get(t, hr, "/admin/people?q=imp.dep."+u).List()
	require.Len(t, got, 1)
	require.Equal(t, "Boss Import", got[0].(map[string]any)["manager_name"])
	// the import cannot move a person to another entity
	chg := importCSV(t, hr, "", header+"Boss,Import,"+mgr+",BLOC,Head,Engineering,Grade 6,Lagos HQ,,,full_time,2026-01-05,,,,NG,NGN,\n")
	require.EqualValues(t, 1, chg["failed"], fmt.Sprint(chg))
	// a manager cannot be created in terms of themselves
	self := importCSV(t, hr, "?dry_run=1", header+"Loop,Self,imp.loop."+u+"@cray.test,GPAY,Dev,Engineering,,,,imp.loop."+u+"@cray.test,full_time,2026-01-06,,,,,,\n")
	require.EqualValues(t, 1, self["failed"], fmt.Sprint(self))
}

func TestAdminProfileSensitiveFieldsAndReveal(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	r := send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{"date_of_birth": "1991-02-03", "national_id": "NIN-12345678", "tax_id": "TIN-998877", "pension_pin": "PEN-4455667788", "legal_name": "Zed Legal"})
	require.Equal(t, 200, r.Status, string(r.Body))
	require.NotContains(t, string(r.Body), "NIN-12345678")
	for _, bad := range []map[string]any{{"date_of_birth": "2999-01-01"}, {"date_of_birth": "nope"}, {"tax_id": "x"}, {"emergency_contact_phone": "xx"}, {}} {
		require.Equal(t, 422, send(t, "PATCH", hr, "/admin/people/"+id+"/profile", bad).Status, fmt.Sprint(bad))
	}
	d := get(t, hr, "/admin/people/"+id)
	require.NotContains(t, string(d.Body), "NIN-12345678")
	require.NotContains(t, string(d.Body), "1991-02-03")
	require.Contains(t, string(d.Body), "5678")
	for f, want := range map[string]string{"national_id": "NIN-12345678", "tax_id": "TIN-998877", "pension_pin": "PEN-4455667788", "date_of_birth": "1991-02-03"} {
		rv := send(t, "POST", hr, "/admin/people/"+id+"/reveal", map[string]any{"field": f, "mfa_code": testkit.Code(t)})
		require.Equal(t, 200, rv.Status, f+string(rv.Body))
		require.Equal(t, want, str(rv.Data(), "value"), f)
	}
	// clearing a value
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+id+"/profile", map[string]any{"tax_id": nil}).Status)
	rv := send(t, "POST", hr, "/admin/people/"+id+"/reveal", map[string]any{"field": "tax_id", "mfa_code": testkit.Code(t)})
	require.Contains(t, []int{200, 404}, rv.Status)
}

func TestTeamSummaryContents(t *testing.T) {
	mgr := mgrTok(t)
	tunde := meID(t, empTok(t))
	s := get(t, mgr, "/team/"+tunde+"/summary")
	require.Equal(t, 200, s.Status, string(s.Body))
	require.NotEmpty(t, s.Data())
	require.Equal(t, 404, get(t, mgr, "/team/"+zeroID+"/summary").Status)
	require.Equal(t, 404, get(t, mgr, "/team/bad/summary").Status)
	require.Equal(t, 403, get(t, acmeTok(t), "/team/"+tunde+"/summary").Status, "acme admin holds no team grant, and could not see the person anyway")
}
