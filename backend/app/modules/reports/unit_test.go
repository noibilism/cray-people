package reports

import (
	"archive/zip"
	"bytes"
	"database/sql"
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

func TestCSVFormulaInjectionIsNeutralised(t *testing.T) {
	for in, want := range map[string]string{"=SUM(A1)": "'=SUM(A1)", "+1": "'+1", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "plain": "plain", "": "", "a=b": "a=b"} {
		require.Equal(t, want, csvSafe(in))
	}
	c := Column{Key: "x", Type: tText}
	require.Equal(t, "'=cmd|' /C calc'!A0", cellString(c, "=cmd|' /C calc'!A0", ""))
}

func TestMoneyFormattingFollowsTheCurrencyExponent(t *testing.T) {
	require.Equal(t, "1234.56", formatMinor(123456, "NGN"))
	require.Equal(t, "-0.05", formatMinor(-5, "KES"))
	require.Equal(t, "0.00", formatMinor(0, "GHS"))
	require.Equal(t, "5000", formatMinor(5000, "JPY"))
	require.Equal(t, "1.234", formatMinor(1234, "KWD"))
	require.Equal(t, 12.34, majorFloat(1234, "CAD"))
	require.Equal(t, 0, currencyExponent("xof"))
	require.Equal(t, 3, currencyExponent("BHD"))
	require.Equal(t, 2, currencyExponent("NGN"))
}

func TestCellStringAndNumericCoercion(t *testing.T) {
	require.Equal(t, "12.50", cellString(Column{Type: tMoney}, int64(1250), "NGN"))
	require.Equal(t, "7", cellString(Column{Type: tInt}, 7, ""))
	require.Equal(t, "3.50", cellString(Column{Type: tNumber}, 3.5, ""))
	require.Equal(t, "12.00", cellString(Column{Type: tPercent}, int64(12), ""))
	require.Equal(t, "true", cellString(Column{Type: tBool}, true, ""))
	require.Equal(t, "", cellString(Column{Type: tText}, nil, ""))
	require.Equal(t, "x", cellString(Column{Type: tMoney}, "x", ""))
	n, ok := toInt(json.Number("42"))
	require.True(t, ok)
	require.EqualValues(t, 42, n)
	n, ok = toInt(json.Number("4.5"))
	require.True(t, ok)
	require.EqualValues(t, 4, n)
	_, ok = toInt("x")
	require.False(t, ok)
	f, ok := toFloat(json.Number("2.5"))
	require.True(t, ok)
	require.Equal(t, 2.5, f)
	_, ok = toFloat(int64(3))
	require.True(t, ok)
	_, ok = toFloat(3)
	require.True(t, ok)
	_, ok = toFloat("x")
	require.False(t, ok)
	_, ok = toInt(3.9)
	require.True(t, ok)
}

func TestParamsParsingAndDefaults(t *testing.T) {
	today := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)
	decl := []Param{
		{Key: "from", Type: pDate, Default: "-12m"}, {Key: "to", Type: pDate, Default: "today"}, {Key: "fm", Type: pMonth, Default: "-11m"}, {Key: "tm", Type: pMonth, Default: "this_month"},
		{Key: "y", Type: pYear}, {Key: "n", Type: pInt}, {Key: "id", Type: pUUID}, {Key: "b", Type: pBool}, {Key: "e", Type: pEnum, Enum: []string{"a", "b"}},
		{Key: "c", Type: pCurrency}, {Key: "s", Type: pString},
	}
	got, err := parseParams(decl, map[string]string{"y": "2025", "n": "-5", "id": uuid.NewString(), "b": "yes", "e": "a", "c": "ngn", "s": "hello world"}, today)
	require.NoError(t, err)
	require.Equal(t, time.Date(2025, 12, 1, 0, 0, 0, 0, time.UTC), got["from"])
	require.Equal(t, today, got["to"])
	require.Equal(t, time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), got["fm"])
	require.Equal(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), got["tm"])
	require.Equal(t, 2025, got["y"])
	require.Equal(t, true, got["b"])
	require.Equal(t, "NGN", got["c"])
	require.Equal(t, "hello world", got["s"])
	for k, v := range map[string]string{"from": "2026-02-30", "fm": "2026-13", "y": "1800", "n": "x", "id": "nope", "b": "maybe", "e": "z", "c": "NAIRA", "s": "x;drop table", "to": "1980-01-01"} {
		_, err := parseParams(decl, map[string]string{k: v}, today)
		require.Error(t, err, k)
	}
	_, err = parseParams(decl, map[string]string{"unknown": "1"}, today)
	require.Error(t, err)
	_, err = parseParams(decl, map[string]string{"s": strings.Repeat("x", 200)}, today)
	require.Error(t, err)
	_, err = parseParams(decl, map[string]string{"from": "2026-12-01", "to": "2026-01-01"}, today)
	require.Error(t, err, "to before from")

	raw, err := rawParams(map[string]any{"a": "x", "b": true, "c": float64(3), "d": nil})
	require.NoError(t, err)
	require.Equal(t, map[string]string{"a": "x", "b": "true", "c": "3"}, raw)
	_, err = rawParams(map[string]any{"a": 1.5})
	require.Error(t, err)
	_, err = rawParams(map[string]any{"a": []any{1}})
	require.Error(t, err)
}

func TestQueryBuilderBindsEveryValue(t *testing.T) {
	q := newQB(uuid.New(), zeroScopeGroup(), false, map[string]any{"status": "paid", "entity": uuid.NewString(), "flag": true, "n": 3, "d": time.Now()})
	require.Equal(t, "$2", q.arg("x"))
	require.True(t, q.has("status"))
	require.Equal(t, "paid", q.str("status"))
	require.True(t, q.flag("flag"))
	require.Equal(t, 3, q.num("n"))
	require.False(t, q.date("d").IsZero())
	sql := q.eq("e.status", "status")
	require.Contains(t, sql, "e.status = $")
	require.NotContains(t, sql, "paid")
	require.Equal(t, "", q.eq("e.x", "missing"))
	require.Equal(t, "TRUE", q.entityScope("e.entity_id"))
	dr := (&qb{args: []any{1}, p: map[string]any{"from": time.Now(), "to": time.Now()}}).dateRange("c.d", "from", "to")
	require.Contains(t, dr, "c.d >= $2")
	require.Contains(t, dr, "c.d < $3")
}

func TestXLSXWorkbookIsValidAndTextIsEscaped(t *testing.T) {
	var buf bytes.Buffer
	x, err := newXLSXSink(&buf, "Test: [report]/with*bad?chars that is far too long to be a sheet name")
	require.NoError(t, err)
	cols := []Column{{Key: "t", Label: "Text <&>", Type: tText}, {Key: "m", Label: "Money", Type: tMoney}, {Key: "cur", Label: "Cur", Type: tText}, {Key: "d", Label: "Date", Type: tDate},
		{Key: "dt", Label: "At", Type: tDateTime}, {Key: "i", Label: "Int", Type: tInt}, {Key: "p", Label: "Pct", Type: tPercent}, {Key: "b", Label: "Bool", Type: tBool}, {Key: "n", Label: "Num", Type: tNumber}}
	require.NoError(t, x.Header(cols))
	require.NoError(t, x.Row(cols, []any{"=1+1 & <b>\x01</b>", int64(123456), "NGN", "2026-01-31", "2026-01-31T10:00:00Z", int64(5), 12.5, true, 1.25}))
	require.NoError(t, x.Row(cols, []any{nil, nil, nil, nil, nil, nil, nil, nil, nil}))
	require.NoError(t, x.Close())
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	var sheet string
	for _, f := range zr.File {
		rc, err := f.Open()
		require.NoError(t, err)
		b, _ := io.ReadAll(rc)
		rc.Close()
		if f.Name == "xl/worksheets/sheet1.xml" {
			sheet = string(b)
		}
		if strings.HasSuffix(f.Name, ".xml") || strings.HasSuffix(f.Name, ".rels") {
			var v any
			require.NoError(t, xmlWellFormed(b), f.Name)
			_ = v
		}
	}
	require.Contains(t, sheet, "&lt;b&gt;")
	require.Contains(t, sheet, "&amp;")
	require.NotContains(t, sheet, "\x01")
	require.Contains(t, sheet, `t="inlineStr"><is><t xml:space="preserve">=1+1`, "text starting with = is stored as a string, never as a formula")
	require.NotContains(t, sheet, "<f>")
	require.Equal(t, "A", colRef(0))
	require.Equal(t, "AA", colRef(26))
	require.Equal(t, "AB", colRef(27))
	require.LessOrEqual(t, len(sheetName("a/b*c?d[e]f:g"+strings.Repeat("x", 50))), 31)
	require.NotContains(t, sheetName("a/b*c?d[e]f:g"), "/")
	require.Equal(t, 46023.0, excelSerial(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)))
}

func xmlWellFormed(b []byte) error {
	d := xml.NewDecoder(bytes.NewReader(b))
	for {
		_, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func TestStoredRunReplaysToCSVAndXLSX(t *testing.T) {
	cols := []Column{{Key: "name", Label: "Name", Type: tText}, {Key: "amount", Label: "Amount", Type: tMoney}, {Key: "currency", Label: "Currency", Type: tText}}
	w := newStoreWriter()
	require.NoError(t, w.Add([]any{"a", int64(1050), "NGN"}))
	require.NoError(t, w.Add([]any{"=b", int64(-5), "NGN"}))
	content, sum, err := w.Finish()
	require.NoError(t, err)
	require.Len(t, sum, 64)
	var csvBuf bytes.Buffer
	cs := newCSVSink(&csvBuf)
	require.NoError(t, replayStored(content, cols, cs))
	require.NoError(t, cs.Close())
	lines := strings.Split(strings.TrimSpace(csvBuf.String()), "\n")
	require.Len(t, lines, 3)
	require.Contains(t, lines[1], "10.50")
	require.Contains(t, lines[2], "'=b")
	require.Contains(t, lines[2], "-0.05")
	require.Error(t, replayStored([]byte("not gzip"), cols, cs))
}

func TestSortResolutionOnlyAcceptsVisibleColumns(t *testing.T) {
	rep := &Report{Sort: "-total", Tie: []string{"name"}}
	cols := []Column{{Key: "name", Type: tText}, {Key: "total", Type: tInt}}
	s, err := resolveSort(rep, cols, "", false, false)
	require.NoError(t, err)
	require.Contains(t, s, `"total" DESC`)
	require.Contains(t, s, `"name"`)
	s, err = resolveSort(rep, cols, "name", true, false)
	require.NoError(t, err)
	require.Contains(t, s, `"name" DESC`)
	_, err = resolveSort(rep, cols, "password", false, false)
	require.Error(t, err)
	_, err = resolveSort(rep, cols, `name"; DROP TABLE x;--`, false, false)
	require.Error(t, err)
}

func TestScheduleDateArithmetic(t *testing.T) {
	// Thursday 3 December 2026, 12:00 UTC
	from := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	two := 1
	n, err := nextRun("daily", nil, nil, "13:00", "UTC", from)
	require.NoError(t, err)
	require.Equal(t, time.Date(2026, 12, 3, 13, 0, 0, 0, time.UTC), n)
	n, _ = nextRun("daily", nil, nil, "11:00", "UTC", from)
	require.Equal(t, time.Date(2026, 12, 4, 11, 0, 0, 0, time.UTC), n)
	n, _ = nextRun("weekly", &two, nil, "09:00", "UTC", from)
	require.Equal(t, time.Monday, n.Weekday())
	require.Equal(t, time.Date(2026, 12, 7, 9, 0, 0, 0, time.UTC), n)
	dom := 2
	n, _ = nextRun("monthly", nil, &dom, "09:00", "UTC", from)
	require.Equal(t, time.Date(2027, 1, 2, 9, 0, 0, 0, time.UTC), n)
	dom = 20
	n, _ = nextRun("monthly", nil, &dom, "09:00", "UTC", from)
	require.Equal(t, time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC), n)
	n, _ = nextRun("daily", nil, nil, "09:00", "Africa/Lagos", from)
	require.Equal(t, 8, n.Hour(), "09:00 in Lagos is 08:00 UTC")
	for _, bad := range []struct{ f, tod, tz string }{{"yearly", "09:00", "UTC"}, {"daily", "9am", "UTC"}, {"daily", "09:00", "Mars/Base"}, {"weekly", "09:00", "UTC"}, {"monthly", "09:00", "UTC"}} {
		_, err := nextRun(bad.f, nil, nil, bad.tod, bad.tz, from)
		require.Error(t, err, bad.f)
	}

	var dow, dm *int
	require.NoError(t, applyDay("weekly", "Fri", &dow, &dm))
	require.Equal(t, 5, *dow)
	require.NoError(t, applyDay("weekly", float64(0), &dow, &dm))
	require.Equal(t, 0, *dow)
	require.NoError(t, applyDay("weekly", "3", &dow, &dm))
	require.Equal(t, 3, *dow)
	require.NoError(t, applyDay("monthly", float64(15), &dow, &dm))
	require.Equal(t, 15, *dm)
	require.NoError(t, applyDay("daily", "monday", &dow, &dm))
	require.NoError(t, applyDay("daily", nil, &dow, &dm))
	require.NoError(t, applyDay("daily", "", &dow, &dm))
	require.Error(t, applyDay("weekly", float64(9), &dow, &dm))
	require.Error(t, applyDay("monthly", float64(0), &dow, &dm))
	require.Error(t, applyDay("weekly", "funday", &dow, &dm))
	require.Error(t, applyDay("weekly", true, &dow, &dm))

	r, err := cleanRecipients([]string{"A@b.test", "a@b.test", "c@d.test"})
	require.NoError(t, err)
	require.Equal(t, []string{"a@b.test", "c@d.test"}, r)
	_, err = cleanRecipients([]string{"Name <a@b.test>"})
	require.Error(t, err)
	require.Equal(t, []string{"x"}, jsonList([]byte(`["x"]`)))
	require.Equal(t, `[]`, jsonStrings(nil))
}

func TestDashboardHelpers(t *testing.T) {
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	require.Equal(t, "5h", waitingText(now.Add(-5*time.Hour), now))
	require.Equal(t, "0h", waitingText(now.Add(time.Hour), now))
	require.Equal(t, "3d", waitingText(now.Add(-73*time.Hour), now))
	require.Equal(t, "AWS IAM", providerName("aws_iam"))
	require.Equal(t, "Acme Cloud", providerName("acme_cloud"))
	require.Equal(t, "Unknown", providerName(""))
	require.Equal(t, "1 person", plural(1, "person", "people"))
	require.Equal(t, "3 people", plural(3, "person", "people"))
	require.Nil(t, nilIfEmpty(""))
	require.Equal(t, "x", nilIfEmpty("x"))
	require.Nil(t, pct(5, 0))
	require.Equal(t, 12.5, *pct(1, 8))
	require.Equal(t, 1.3, round1(1.25))
}

func TestAuditHelpers(t *testing.T) {
	for _, tc := range []struct {
		action, obj string
		want        bool
	}{
		{"payroll.run.approve", "payroll_run", true}, {"people.salary.reveal", "employee", true}, {"people.compensation.update", "", true},
		{"reports.run.payroll", "report", true}, {"expenses.claim.approve", "expense_claim", false}, {"auth.login", "session", false}, {"x", "payroll_line", true},
	} {
		require.Equal(t, tc.want, payrollEntry(tc.action, tc.obj), tc.action)
	}
	require.Equal(t, `a\%b\_c\\d`, escapeLike(`a%b_c\d`))
	require.Equal(t, `{"a","b c"}`, textArray([]string{"a", "b c"}))
}

func TestSlugsAndNames(t *testing.T) {
	require.Equal(t, "payroll-run-history", fileSlug("Payroll run history"))
	require.Equal(t, "report", fileSlug("///"))
	require.LessOrEqual(t, len(fileSlug(strings.Repeat("a", 300))), 80)
	require.Equal(t, "ab", truncateStr("abcdef", 2))
	require.Equal(t, "abc", truncateStr("abc", 10))
	require.Equal(t, "true", boolSQL(true))
	require.Equal(t, "false", boolSQL(false))
	require.Equal(t, "builder", repKey(nil))
	require.Equal(t, "headcount", repKey(&Report{Key: "headcount"}))
	_ = sql.ErrNoRows
}

func TestEveryReportIsWellFormed(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range sortedCatalogue() {
		require.False(t, seen[r.Key], "duplicate key %s", r.Key)
		seen[r.Key] = true
		require.NotEmpty(t, r.Title)
		require.NotEmpty(t, r.Module)
		require.NotEmpty(t, r.Perm, r.Key)
		require.NotEmpty(t, r.Cols, r.Key)
		require.NotNil(t, r.Build, r.Key)
		keys := map[string]bool{}
		for _, c := range r.Cols {
			require.False(t, keys[c.Key], "%s duplicate column %s", r.Key, c.Key)
			keys[c.Key] = true
			require.NotEmpty(t, c.Label)
		}
		if r.Pay {
			require.Equal(t, payPerm, r.Perm, r.Key)
		}
		// default parameters must parse
		raw := map[string]string{}
		_, err := parseParams(r.Params, raw, time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC))
		require.NoError(t, err, r.Key)
		// the SQL builder must bind rather than interpolate values
		q := newQB(uuid.New(), zeroScopeGroup(), true, map[string]any{})
		inner := r.Build(q)
		require.Contains(t, inner, "$1", r.Key)
		require.NotContains(t, inner, "%!", r.Key)
	}
	for id, d := range datasets {
		require.NotEmpty(t, d.Cols, id)
		q := newQB(uuid.New(), zeroScopeGroup(), true, map[string]any{})
		require.Contains(t, d.Build(q), "$1", id)
	}
}

func zeroScopeGroup() core.Scope { return core.Scope{Kind: core.ScopeGroup} }
