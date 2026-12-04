package people_test

import (
	"encoding/csv"
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/testkit"
)

const importHeader = "first_name,last_name,email,job_title,department,location,employment_type,start_date\n"

func importCSV(t *testing.T, tok, query string, body string) map[string]any {
	t.Helper()
	rec := multipartReq(t, "/admin/people/import"+query, tok, "people.csv", "text/csv", []byte(body), nil)
	require.Equal(t, 200, rec.Code, rec.Body.String())
	return jsonOf(t, rec.Body.Bytes())["data"].(map[string]any)
}

func TestImportDryRunCommitAndIdempotency(t *testing.T) {
	hr := hrTok(t)
	u := strings.ToLower(testkit.Unique())
	a, b := "imp.a."+u+"@cray.test", "imp.b."+u+"@cray.test"
	csvBody := importHeader +
		"Ada,Import," + a + ",Analyst,Engineering,Lagos HQ,full_time,2026-02-02\n" +
		"Bola,Import," + b + ",Analyst,Finance,Lagos HQ,contract,2026-02-03\n" +
		"Bad,Row,not-an-email,Analyst,Engineering,Lagos HQ,full_time,2026-02-02\n" +
		"Date,Row,imp.c." + u + "@cray.test,Analyst,Engineering,Lagos HQ,full_time,02/02/2026\n" +
		"Dup,Row," + a + ",Analyst,Engineering,Lagos HQ,full_time,2026-02-02\n"

	// dry run reports row errors and writes nothing
	dry := importCSV(t, hr, "?dry_run=true", csvBody)
	require.Equal(t, true, dry["dry_run"])
	require.Equal(t, false, dry["committed"])
	require.EqualValues(t, 3, dry["failed"])
	require.EqualValues(t, 2, dry["created"])
	errs := dry["errors"].([]any)
	require.Len(t, errs, 3)
	rows := map[float64]bool{}
	for _, e := range errs {
		rows[e.(map[string]any)["row"].(float64)] = true
	}
	require.True(t, rows[4] && rows[5] && rows[6], fmt.Sprint(errs))
	require.Empty(t, get(t, hr, "/admin/people?q="+a).List())

	// a real run with failures commits nothing unless partial is requested
	strict := importCSV(t, hr, "", csvBody)
	require.Equal(t, false, strict["committed"])
	require.Empty(t, get(t, hr, "/admin/people?q="+a).List())

	part := importCSV(t, hr, "?partial=true", csvBody)
	require.Equal(t, true, part["committed"])
	require.EqualValues(t, 2, part["created"])
	require.Len(t, get(t, hr, "/admin/people?q="+a).List(), 1)
	require.Len(t, get(t, hr, "/admin/people?q="+b).List(), 1)

	// replaying the file is idempotent: nobody new, existing rows are updated or skipped
	again := importCSV(t, hr, "?partial=true", csvBody)
	require.EqualValues(t, 0, again["created"])
	require.Len(t, get(t, hr, "/admin/people?q="+a).List(), 1)

	// an update through import changes the job title
	upd := importCSV(t, hr, "", importHeader+"Ada,Import,"+a+",Principal Analyst,Engineering,Lagos HQ,full_time,2026-02-02\n")
	require.EqualValues(t, 1, upd["updated"], fmt.Sprint(upd))
	require.Equal(t, "Principal Analyst", get(t, hr, "/admin/people?q="+a).List()[0].(map[string]any)["job_title"])
}

func TestImportRejectsBadFiles(t *testing.T) {
	hr := hrTok(t)
	cases := []struct {
		name, file, ctype, body string
		want                    int
	}{
		{"unknown column", "p.csv", "text/csv", "first_name,salary\nA,100\n", 422},
		{"duplicate column", "p.csv", "text/csv", "first_name,first_name\nA,B\n", 422},
		{"empty", "p.csv", "text/csv", "", 422},
		{"not csv name", "p.exe", "text/csv", importHeader, 422},
		{"binary", "p.csv", "text/csv", "first_name,last_name\n\xff\xfe\x00\x01\n", 422},
		{"header only", "p.csv", "text/csv", importHeader, 422},
	}
	for _, c := range cases {
		rec := multipartReq(t, "/admin/people/import", hr, c.file, c.ctype, []byte(c.body), nil)
		require.Equal(t, c.want, rec.Code, c.name+": "+rec.Body.String())
	}
	// too many rows
	var sb strings.Builder
	sb.WriteString(importHeader)
	for i := 0; i < 2001; i++ {
		fmt.Fprintf(&sb, "A,B,x%d@cray.test,T,Engineering,Lagos HQ,full_time,2026-02-02\n", i)
	}
	require.Equal(t, 422, multipartReq(t, "/admin/people/import?dry_run=true", hr, "p.csv", "text/csv", []byte(sb.String()), nil).Code)
	// json body is not accepted, employees cannot import, other tenant rows never touch cray
	require.Equal(t, 415, send(t, "POST", hr, "/admin/people/import", map[string]any{}).Status)
	require.Equal(t, 403, multipartReq(t, "/admin/people/import", empTok(t), "p.csv", "text/csv", []byte(importHeader), nil).Code)
	acme := importCSV(t, acmeTok(t), "?dry_run=true", importHeader+"A,B,imp.acme."+strings.ToLower(testkit.Unique())+"@acme.test,T,Engineering,Lagos HQ,full_time,2026-02-02\n")
	require.EqualValues(t, 1, acme["created"], fmt.Sprint(acme))
}

func TestExportIsAuditedStreamedAndSafe(t *testing.T) {
	hr := hrTok(t)
	// a formula-looking name must not execute in a spreadsheet
	e := newPerson(t, map[string]any{"first_name": "=HYPERLINK(\"http://evil\")", "last_name": "Export" + testkit.Unique()})
	rec := rawGet(t, hr, "/admin/people/export")
	require.Equal(t, 200, rec.Code)
	require.Contains(t, rec.Header().Get("Content-Type"), "text/csv")
	require.Contains(t, rec.Header().Get("Content-Disposition"), "attachment")
	require.Equal(t, "nosniff", rec.Header().Get("X-Content-Type-Options"))
	recs, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(recs), 269)
	require.NotContains(t, rec.Body.String(), "salary")
	require.NotContains(t, rec.Body.String(), "national")
	require.NotContains(t, rec.Body.String(), "@acme.test")
	found := false
	for _, row := range recs {
		if len(row) > 2 && row[2] == str(e, "last_name") {
			found = true
			require.True(t, strings.HasPrefix(row[1], "'="), row[1])
		}
	}
	require.True(t, found)
	// filters apply to the export
	f := rawGet(t, hr, "/admin/people/export?country=KE")
	require.Equal(t, 200, f.Code)
	require.NotContains(t, f.Body.String(), ",NG,")
	// audited
	owner := testkit.Demo(t, "cray", "owner@cray.test").Access
	au := get(t, owner, "/admin/audit?limit=5&action=people.export")
	require.Equal(t, 200, au.Status)
	require.NotEmpty(t, au.List())
	require.Equal(t, 401, rawGet(t, "", "/admin/people/export").Code)
	require.Equal(t, 403, rawGet(t, empTok(t), "/admin/people/export").Code)
}

// Audit rows of rolled back import work must not be written: a dry run (or rejected all-or-nothing import) leaves no
// audit entries, a real import still audits.
func TestImportAuditFollowsSavepoints(t *testing.T) {
	hr := testkit.Demo(t, "cray", "owner@cray.test").Access // its own rate limit bucket: the import route allows 20 a minute per user
	u := strings.ToLower(testkit.Unique())
	mail := "audit.imp." + u + "@cray.test"
	header := importHeader[:len(importHeader)-1] + ",blood_group\n"
	body := header + "Audit,Import," + mail + ",Analyst,Engineering,Lagos HQ,full_time,2026-02-02,O+\n"
	viaImport := `action='people.profile.update' AND payload::jsonb->'meta'->>'via'='import'`
	created := `action='people.employee.create' AND payload LIKE '%` + mail + `%'`
	before := auditCount(t, viaImport)

	dry := importCSV(t, hr, "?dry_run=true", body)
	require.Equal(t, false, dry["committed"])
	require.EqualValues(t, 1, dry["created"], fmt.Sprint(dry))
	require.Equal(t, before, auditCount(t, viaImport), "dry run must not audit")
	require.Equal(t, 0, auditCount(t, created), "dry run must not audit the creation")

	// a rejected all-or-nothing import (one bad row) audits nothing either
	bad := importCSV(t, hr, "", body+"Bad,Row,not-an-email,Analyst,Engineering,Lagos HQ,full_time,2026-02-02,O+\n")
	require.Equal(t, false, bad["committed"])
	require.Equal(t, before, auditCount(t, viaImport))
	require.Equal(t, 0, auditCount(t, created))

	real := importCSV(t, hr, "", body)
	require.Equal(t, true, real["committed"], fmt.Sprint(real))
	require.Equal(t, before+1, auditCount(t, viaImport), "a real import audits the bio write")
	require.Equal(t, 1, auditCount(t, created))
}
