package payroll_test

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"crayhr/app/lib/payengine"
	"crayhr/app/modules/payroll"
)

func approvedRun(t *testing.T, a actors, code, period string) (fixture, string) {
	t.Helper()
	f := entityFx(t, code)
	id := newRun(t, a.owner.Access, f, period)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	return f, id
}

func TestFilesContentCachingAndSignedLinks(t *testing.T) {
	a := who(t)
	_, id := approvedRun(t, a, "ERL", "2031-11")
	n := scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND net_minor>0`, tenantID(t), id)

	bank := ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.Contains(t, bank.Header.Get("Content-Type"), "text/csv")
	require.Contains(t, bank.Header.Get("Content-Disposition"), "attachment")
	require.Equal(t, "no-store", bank.Header.Get("Cache-Control"))
	require.Equal(t, int(n)+1, strings.Count(strings.TrimSpace(string(bank.Body)), "\n")+1, "one row per payable employee plus the header")
	require.Regexp(t, `\d{10}`, string(bank.Body), "bank files carry the real account numbers")
	require.NotContains(t, string(get(t, runPath(id, "/lines?limit=100"), a.fin.Access).Body), "account_number")

	for _, k := range []string{"paye", "pension", "nhf"} {
		r := ok(t, get(t, runPath(id, "/files/"+k), a.fin.Access), 200)
		require.Contains(t, string(r.Body), ",", k)
	}
	require.Regexp(t, `PEN\d{12}`, string(ok(t, get(t, runPath(id, "/files/pension"), a.fin.Access), 200).Body), "statutory schedules carry the decrypted ids")
	j := ok(t, get(t, runPath(id, "/files/journal?format=json"), a.fin.Access), 200)
	require.Contains(t, j.Header.Get("Content-Type"), "application/json")
	require.Contains(t, string(j.Body), "payroll:")
	jc := ok(t, get(t, runPath(id, "/files/journal"), a.fin.Access), 200)
	require.True(t, strings.HasPrefix(string(jc.Body), "account,side,amount_minor"))

	z := ok(t, get(t, runPath(id, "/files/payslips"), a.fin.Access), 200)
	zr, err := zip.NewReader(bytes.NewReader(z.Body), int64(len(z.Body)))
	require.NoError(t, err)
	require.EqualValues(t, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id), len(zr.File))
	f0, err := zr.File[0].Open()
	require.NoError(t, err)
	head := make([]byte, 5)
	_, _ = f0.Read(head)
	require.Equal(t, "%PDF-", string(head))

	// stored once, served from storage afterwards
	require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM payroll_files WHERE tenant_id=$1 AND run_id=$2 AND kind='bank'`, tenantID(t), id))
	path1 := scalar[string](t, `SELECT storage_path FROM payroll_files WHERE tenant_id=$1 AND run_id=$2 AND kind='bank'`, tenantID(t), id)
	require.True(t, strings.HasPrefix(path1, "tenants/"+tenantID(t).String()+"/payroll/"))
	// SEC-004: the stored copy is sealed with the tenant key (mode 0600), never the plaintext bank file
	raw, rerr := os.ReadFile(filepath.Join("storage/app", filepath.FromSlash(path1)))
	require.NoError(t, rerr)
	require.True(t, strings.HasPrefix(string(raw), "enc:v1:"), "stored payroll file must be encrypted")
	require.NotContains(t, string(raw), "account")
	st, serr := os.Stat(filepath.Join("storage/app", filepath.FromSlash(path1)))
	require.NoError(t, serr)
	require.Equal(t, os.FileMode(0o600), st.Mode().Perm())
	again := ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 200)
	require.Equal(t, bank.Body, again.Body)
	require.Equal(t, path1, scalar[string](t, `SELECT storage_path FROM payroll_files WHERE tenant_id=$1 AND run_id=$2 AND kind='bank'`, tenantID(t), id))

	// access control
	ok(t, get(t, runPath(id, "/files/bank"), a.emp.Access), 403)
	ok(t, get(t, runPath(id, "/files/bank"), a.hr.Access), 403)
	ok(t, get(t, runPath(id, "/files/bank"), a.acme.Access), 404)
	ok(t, get(t, runPath(id, "/files/bank"), ""), 401)

	// signed link: short lived, bound to the user and the file
	l := ok(t, post(t, runPath(id, "/files/bank/link"), a.fin.Access, nil), 201)
	url, tok, fid := str(l.Data(), "url"), str(l.Data(), "token"), str(l.Data(), "file_id")
	require.NotEmpty(t, tok)
	exp, err := time.Parse(time.RFC3339, str(l.Data(), "expires_at"))
	require.NoError(t, err)
	require.WithinDuration(t, time.Now().Add(5*time.Minute), exp, 10*time.Second)
	dl := ok(t, get(t, strings.TrimPrefix(url, "/api/v1"), a.fin.Access), 200)
	require.Equal(t, bank.Body, dl.Body)
	ok(t, get(t, strings.TrimPrefix(url, "/api/v1"), a.fin.Access), 403)                       // SEC-010: a link works once
	ok(t, get(t, "/admin/payroll/files/"+fid+"/download?token="+tok, a.owner.Access), 403)     // another user cannot use it
	ok(t, get(t, "/admin/payroll/files/"+fid+"/download?token="+tok+"x", a.fin.Access), 403)   // tampered
	ok(t, get(t, "/admin/payroll/files/"+fid+"/download", a.fin.Access), 403)                  // missing
	ok(t, get(t, "/admin/payroll/files/"+newUUID()+"/download?token="+tok, a.fin.Access), 403) // another file
	ok(t, get(t, "/admin/payroll/files/"+fid+"/download?token="+tok, a.acme.Access), 403)      // another tenant
	ok(t, get(t, "/admin/payroll/files/"+fid+"/download?token="+tok, a.emp.Access), 403)
	ok(t, post(t, runPath(id, "/files/bank/link"), a.acme.Access, nil), 404)
	ok(t, post(t, runPath(id, "/files/nope/link"), a.fin.Access, nil), 404)

	// a paid run's files keep working; recalculation of a draft invalidates the cache
	au := ok(t, get(t, "/admin/audit?action=payroll.file.download&limit=5", a.owner.Access), 200)
	require.Contains(t, string(au.Body), id)
}

func TestFilesNeedTheRightRunState(t *testing.T) {
	a := who(t)
	f := entityFx(t, "UVA")
	id := newRun(t, a.owner.Access, f, "2031-12")
	for _, k := range []string{"bank", "payslips", "paye", "journal"} {
		ok(t, get(t, runPath(id, "/files/"+k), a.fin.Access), 409) // nothing calculated yet
	}
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, get(t, runPath(id, "/files/bank"), a.fin.Access), 409)     // not approved
	ok(t, get(t, runPath(id, "/files/payslips"), a.fin.Access), 409) // not approved
	paye1 := ok(t, get(t, runPath(id, "/files/paye"), a.fin.Access), 200)
	ok(t, get(t, runPath(id, "/files/paye"), a.fin.Access), 200)
	path1 := scalar[string](t, `SELECT storage_path FROM payroll_files WHERE tenant_id=$1 AND run_id=$2 AND kind='paye'`, tenantID(t), id)
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, get(t, runPath(id, "/files/paye"), a.fin.Access), 200)
	path2 := scalar[string](t, `SELECT storage_path FROM payroll_files WHERE tenant_id=$1 AND run_id=$2 AND kind='paye'`, tenantID(t), id)
	require.NotEqual(t, path1, path2, "a recalculation regenerates the stored file")
	require.NotEmpty(t, paye1.Body)
}

func TestPartialPayoutFailureAndRetry(t *testing.T) {
	a := who(t)
	f, id := approvedRun(t, a, "GACCEL", "2031-09")
	t.Cleanup(func() { freshPeriod(t, f, "2031-09") })
	payroll.SetPayoutProvider("mock", &payengine.MockProvider{PartialFailure: true, FailEvery: 4})
	t.Cleanup(func() { payroll.SetPayoutProvider("mock", payengine.NewMockProvider()) })
	r := ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	require.Equal(t, "approved", str(r.Data(), "status"), "a partly failed batch keeps the run approved")
	require.Equal(t, "partial", str(r.Data(), "payout_status"))
	failed := scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND pay_status='failed'`, tenantID(t), id)
	require.Positive(t, failed)
	require.NotEmpty(t, scalar[string](t, `SELECT failure_code FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND pay_status='failed' LIMIT 1`, tenantID(t), id))
	// retry with a healthy provider pays only the failed lines
	payroll.SetPayoutProvider("mock", payengine.NewMockProvider())
	r = ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	require.Equal(t, "paid", str(r.Data(), "status"))
	require.EqualValues(t, 2, scalar[int64](t, `SELECT count(*) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id))
	require.EqualValues(t, 0, scalar[int64](t, `SELECT count(*) FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2 AND pay_status<>'success'`, tenantID(t), id))
	var paidTotal int64 = scalar[int64](t, `SELECT sum(succeeded_minor) FROM payroll_payouts WHERE tenant_id=$1 AND run_id=$2`, tenantID(t), id)
	require.Equal(t, scalar[int64](t, `SELECT total_net_minor FROM payroll_runs WHERE tenant_id=$1 AND id=$2`, tenantID(t), id), paidTotal, "every naira is paid exactly once")
}

func TestPayslipsLockedUntilPayDayAndIDOR(t *testing.T) {
	a := who(t)
	// the seeded November run is paid and past its pay day
	l := ok(t, get(t, "/me/payslips?limit=50", a.emp.Access), 200)
	require.NotEmpty(t, l.List())
	var pid string
	for _, it := range l.List() {
		if m := it.(map[string]any); str(m, "period") == "2026-11" {
			require.Equal(t, false, m["locked"])
			require.Positive(t, num(m, "net_minor"))
			pid = str(m, "id")
		}
	}
	require.NotEmpty(t, pid, "the seeded November payslip is listed")
	d := ok(t, get(t, "/me/payslips/"+pid, a.emp.Access), 200)
	require.NotEmpty(t, d.Data()["earnings"])
	require.NotEmpty(t, d.Data()["deductions"])
	require.Equal(t, num(d.Data(), "gross_minor")-num(d.Data(), "total_deductions_minor"), num(d.Data(), "net_minor"))
	require.Regexp(t, `^\*+\d{4}$`, str(d.Data(), "bank_account"))
	pdf := ok(t, get(t, "/me/payslips/"+pid+"/pdf", a.emp.Access), 200)
	require.True(t, bytes.HasPrefix(pdf.Body, []byte("%PDF-")))
	require.Equal(t, "application/pdf", pdf.Header.Get("Content-Type"))

	// IDOR: another employee's payslip is a 404, as are other tenants'
	other := scalar[string](t, `SELECT l.id::text FROM payroll_lines l JOIN employees e ON e.tenant_id=l.tenant_id AND e.id=l.employee_id
		WHERE l.tenant_id=$1 AND (e.user_id IS NULL OR e.user_id<>(SELECT id FROM users WHERE tenant_id=$1 AND email='tunde.bello@cray.test')) LIMIT 1`, tenantID(t))
	ok(t, get(t, "/me/payslips/"+other, a.emp.Access), 404)
	ok(t, get(t, "/me/payslips/"+other+"/pdf", a.emp.Access), 404)
	ok(t, get(t, "/me/payslips/"+pid, a.acme.Access), 404)
	ok(t, get(t, "/me/payslips/"+newUUID(), a.emp.Access), 404)
	ok(t, get(t, "/me/payslips/not-a-uuid", a.emp.Access), 404)
	require.NotContains(t, string(ok(t, get(t, "/me/payslips?limit=100", a.acme.Access), 200).Body), pid)
	ok(t, get(t, "/me/payslips", ""), 401)

	// a paid run whose pay day is in the future stays locked
	f := entityFx(t, "GACCEL")
	id := newRun(t, a.owner.Access, f, "2032-01")
	t.Cleanup(func() { freshPeriod(t, f, "2032-01") })
	ok(t, post(t, runPath(id, "/calculate"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/submit"), a.owner.Access, nil), 200)
	ok(t, post(t, runPath(id, "/approve"), a.fin.Access, nil), 200)
	ok(t, post(t, runPath(id, "/pay"), a.fin.Access, nil), 200)
	l = ok(t, get(t, "/me/payslips?limit=50", a.emp.Access), 200)
	var lockedID string
	for _, it := range l.List() {
		m := it.(map[string]any)
		if str(m, "period") == "2032-01" {
			lockedID = str(m, "id")
			require.Equal(t, true, m["locked"])
			require.NotContains(t, m, "net_minor", "locked rows hide amounts")
		}
	}
	require.NotEmpty(t, lockedID)
	lr := ok(t, get(t, "/me/payslips/"+lockedID, a.emp.Access), 403)
	require.Contains(t, string(lr.Body), "pay day")
	ok(t, get(t, "/me/payslips/"+lockedID+"/pdf", a.emp.Access), 403)

	// draft and calculated runs never show up
	require.NotContains(t, string(ok(t, get(t, "/me/payslips?limit=100", a.emp.Access), 200).Body), "2026-12", "the in-flight December run is not visible")
}

func TestPaySummaryYearToDate(t *testing.T) {
	a := who(t)
	s := ok(t, get(t, "/me/pay-summary?year=2026", a.emp.Access), 200)
	require.EqualValues(t, 2026, num(s.Data(), "year"))
	require.Equal(t, "GHS", str(s.Data(), "currency"))
	ytd := s.Data()["ytd"].(map[string]any)
	require.Positive(t, num(ytd, "gross_minor"))
	require.Positive(t, num(ytd, "net_minor"))
	require.Greater(t, num(ytd, "gross_minor"), num(ytd, "net_minor"))
	empty := ok(t, get(t, "/me/pay-summary?year=2019", a.emp.Access), 200)
	require.Zero(t, num(empty.Data()["ytd"].(map[string]any), "gross_minor"))
	ok(t, get(t, "/me/pay-summary?year=abc", a.emp.Access), 422)
	ok(t, get(t, "/me/pay-summary", ""), 401)
	ok(t, get(t, "/me/pay-summary", a.acme.Access), 200) // a user without a pay history gets zeros
	_ = payroll.SignFileToken
}
