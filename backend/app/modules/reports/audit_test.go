package reports_test

import (
	"net/url"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestAuditSearchFiltersAndPagination(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	first := get(t, hr, "/admin/reports/audit?limit=25")
	require.Equal(t, 200, first.Status, string(first.Body))
	require.Len(t, first.List(), 25)
	row := obj(first.List()[0])
	for _, f := range []string{"id", "seq", "at", "created_at", "actor", "actor_name", "action", "object", "object_type", "object_id", "ip", "source", "result", "sensitive", "request_id", "hash", "redacted"} {
		require.Contains(t, row, f)
	}
	require.Len(t, row["hash"], 64)
	require.NotEmpty(t, obj(first.JSON()["page"])["next_cursor"])

	// walk 400 rows by cursor: strictly descending seq, no repeats
	seen := map[string]bool{}
	prev := 1e18
	cursor := ""
	n := 0
	for n < 400 {
		r := get(t, hr, "/admin/reports/audit?limit=100"+cursorParam(cursor))
		require.Equal(t, 200, r.Status, string(r.Body))
		for _, it := range r.List() {
			m := obj(it)
			id := m["id"].(string)
			require.False(t, seen[id], "duplicate row across pages")
			seen[id] = true
			require.Less(t, m["seq"].(float64), prev)
			prev = m["seq"].(float64)
			n++
		}
		c, _ := obj(r.JSON()["page"])["next_cursor"].(string)
		require.NotEmpty(t, c)
		cursor = c
	}

	// filters
	pre := get(t, hr, "/admin/reports/audit?limit=100&action=payroll.")
	require.NotEmpty(t, pre.List())
	for _, it := range pre.List() {
		require.Regexp(t, `^payroll\.`, obj(it)["action"])
	}
	ex := get(t, hr, "/admin/reports/audit?limit=100&action=auth.login.failed")
	require.NotEmpty(t, ex.List())
	for _, it := range ex.List() {
		require.Equal(t, "auth.login.failed", obj(it)["action"])
		require.Equal(t, "failure", obj(it)["result"])
	}
	for _, it := range get(t, hr, "/admin/reports/audit?limit=100&result=denied").List() {
		require.Equal(t, "denied", obj(it)["result"])
	}
	for _, it := range get(t, hr, "/admin/reports/audit?limit=100&sensitive=true").List() {
		require.Equal(t, true, obj(it)["sensitive"])
	}
	actor := obj(first.List()[0])["actor_id"]
	if a, ok := actor.(string); ok {
		for _, it := range get(t, hr, "/admin/reports/audit?limit=50&actor="+a).List() {
			require.Equal(t, a, obj(it)["actor_id"])
		}
	}
	for _, it := range get(t, hr, "/admin/reports/audit?limit=50&q=people.salary").List() {
		require.Contains(t, obj(it)["action"], "salary")
	}
	// a time window
	from := time.Now().AddDate(0, 0, -400).UTC().Format(time.RFC3339)
	to := time.Now().AddDate(0, 0, -300).UTC().Format(time.RFC3339)
	win := get(t, hr, "/admin/reports/audit?limit=100&from="+url.QueryEscape(from)+"&to="+url.QueryEscape(to))
	require.Equal(t, 200, win.Status, string(win.Body))
	require.NotEmpty(t, win.List())
	for _, it := range win.List() {
		at, err := time.Parse(time.RFC3339Nano, obj(it)["at"].(string))
		require.NoError(t, err)
		require.True(t, !at.Before(mustParse(from)) && at.Before(mustParse(to)))
	}
	// the list is capped at 100 rows
	require.Len(t, get(t, hr, "/admin/reports/audit?limit=5000").List(), 100)

	for _, bad := range []string{"?result=maybe", "?actor=nope", "?entity=nope", "?from=yesterday", "?to=x", "?cursor=zzz", "?cursor=-5", "?page=0"} {
		r := get(t, hr, "/admin/reports/audit"+bad)
		require.Contains(t, []int{400, 422}, r.Status, bad)
	}
}

func cursorParam(c string) string {
	if c == "" {
		return ""
	}
	return "&cursor=" + url.QueryEscape(c)
}

func mustParse(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func TestAuditViewerRedactsPayrollForCallersWithoutPayrollRead(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	owner := who(t, "cray", "owner")
	h := get(t, hr, "/admin/reports/audit?limit=100&action=payroll.run.")
	require.Equal(t, 200, h.Status)
	require.NotEmpty(t, h.List())
	for _, it := range h.List() {
		m := obj(it)
		require.Equal(t, true, m["redacted"])
		require.Nil(t, m["before"])
		require.Nil(t, m["after"])
		require.NotEmpty(t, m["action"], "who did what still shows")
	}
	o := get(t, owner, "/admin/reports/audit?limit=100&action=payroll.run.approve")
	require.NotEmpty(t, o.List())
	for _, it := range o.List() {
		m := obj(it)
		require.Equal(t, false, m["redacted"])
		require.NotNil(t, m["after"])
	}
	// non payroll rows are not redacted for HR
	x := get(t, hr, "/admin/reports/audit?limit=100&action=expenses.claim.approve")
	require.NotEmpty(t, x.List())
	require.Equal(t, false, obj(x.List()[0])["redacted"])
	require.NotNil(t, obj(x.List()[0])["after"])
}

func TestAuditChainVerifiesOnTheSeededVolume(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	st := time.Now()
	r := get(t, hr, "/admin/reports/audit/verify")
	require.Equal(t, 200, r.Status, string(r.Body))
	d := r.Data()
	require.Equal(t, true, d["ok"])
	require.Equal(t, true, d["valid"])
	require.Equal(t, "valid", d["status"])
	require.Greater(t, d["checked"], 50000.0)
	require.Len(t, d["head_hash"], 64)
	require.Less(t, time.Since(st), 5*time.Second)
	// core's own verifier agrees
	c := get(t, hr, "/admin/audit/verify")
	require.Equal(t, 200, c.Status)
	require.Equal(t, true, c.Data()["ok"])
	// verifying is itself audited
	require.Equal(t, "audit.verify", obj(get(t, hr, "/admin/reports/audit?limit=1").List()[0])["action"])
}

func TestAuditExport(t *testing.T) {
	hr := who(t, "cray", "amina.okafor")
	r := get(t, hr, "/admin/audit/export?action=payroll.run.")
	require.Equal(t, 200, r.Status, string(r.Body))
	require.Contains(t, r.Header.Get("Content-Type"), "text/csv")
	require.Contains(t, r.Header.Get("Content-Disposition"), "attachment")
	rows := parseCSV(t, r.Body)
	require.Greater(t, len(rows), 10)
	head := rows[0]
	require.Equal(t, "seq", head[0])
	idx := map[string]int{}
	for i, h := range head {
		idx[h] = i
	}
	for _, row := range rows[1:] {
		require.Regexp(t, `^payroll\.run\.`, row[idx["action"]])
		require.Equal(t, "[redacted]", row[idx["after"]], "HR cannot read payroll figures through the export")
	}
	// the export is an audit event of its own, flagged sensitive
	last := obj(get(t, hr, "/admin/reports/audit?limit=1").List()[0])
	require.Equal(t, "audit.export", last["action"])
	require.Equal(t, true, last["sensitive"])

	owner := who(t, "cray", "owner")
	full := get(t, owner, "/admin/reports/audit/export?result=denied")
	require.Equal(t, 200, full.Status)
	for _, row := range parseCSV(t, full.Body)[1:] {
		require.Equal(t, "denied", row[idx["result"]])
	}
	require.Equal(t, 422, get(t, hr, "/admin/reports/audit/export?result=maybe").Status)

	// the whole log (50k seeded rows) exports in one go
	st := time.Now()
	all := get(t, owner, "/admin/reports/audit/export")
	require.Equal(t, 200, all.Status)
	require.Greater(t, len(parseCSV(t, all.Body)), 50000)
	require.Less(t, time.Since(st), 20*time.Second)
}
