package payroll

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/payengine"
)

const (
	fileTokenTTL  = 5 * time.Minute
	maxPDFWorkers = 8
)

var fileKinds = map[string]struct {
	formats []string
	min     []string // run statuses that may produce the file
}{
	"bank":     {[]string{"csv"}, []string{StatusApproved, StatusPaid}},
	"payslips": {[]string{"zip"}, []string{StatusApproved, StatusPaid}},
	"paye":     {[]string{"csv"}, []string{StatusCalculated, StatusSubmitted, StatusApproved, StatusPaid}},
	"pension":  {[]string{"csv"}, []string{StatusCalculated, StatusSubmitted, StatusApproved, StatusPaid}},
	"nhf":      {[]string{"csv"}, []string{StatusCalculated, StatusSubmitted, StatusApproved, StatusPaid}},
	"journal":  {[]string{"csv", "json"}, []string{StatusCalculated, StatusSubmitted, StatusApproved, StatusPaid}},
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func storageRoot() string {
	if d := os.Getenv("PAYROLL_STORAGE_DIR"); d != "" {
		return d
	}
	return "storage/app"
}

// storedMagic marks a payroll file encrypted at rest (SEC-004). Files written before the change are plain and
// still readable; they are re-encrypted when the run's output is next regenerated.
const storedMagic = "enc:v1:"

const fileCryptoLabel = "payroll-file"

// writeStored seals b with the tenant key (AES-256-GCM, via core crypto) and writes it with mode 0600.
func writeStored(tenant uuid.UUID, full string, b []byte) error {
	env, err := core.Svc().Crypto.Encrypt(tenant, fileCryptoLabel, b)
	if err != nil {
		return err
	}
	return os.WriteFile(full, []byte(env), 0o600)
}

// readStored reads a stored payroll file, decrypting it when sealed.
func readStored(tenant uuid.UUID, full string) ([]byte, error) {
	raw, err := os.ReadFile(full) // #nosec G304 -- path is storageRoot joined with a server generated key from payroll_files
	if err != nil {
		return nil, err
	}
	if !bytes.HasPrefix(raw, []byte(storedMagic)) {
		return raw, nil
	}
	return core.Svc().Crypto.Decrypt(tenant, fileCryptoLabel, string(raw))
}

func contentTypeFor(format string) string {
	switch format {
	case "json":
		return "application/json"
	case "zip":
		return "application/zip"
	}
	return "text/csv; charset=utf-8"
}

// withIdentifiers copies tax/pension/NHF ids and the real bank account onto slips (stored slips are sanitised).
func withIdentifiers(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID, rows []slipRow) ([]*payengine.Payslip, error) {
	rs, err := db.QueryContext(ctx, `SELECT p.employee_id, p.pay_enc FROM payroll_pay_profiles p
		WHERE p.tenant_id=$1 AND p.employee_id IN (SELECT employee_id FROM payroll_lines WHERE tenant_id=$1 AND run_id=$2)`, tenant, runID)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	secrets := map[uuid.UUID]paySecrets{}
	for rs.Next() {
		var eid uuid.UUID
		var enc string
		if err := rs.Scan(&eid, &enc); err != nil {
			return nil, err
		}
		s, err := decryptSecrets(tenant, enc)
		if err != nil {
			return nil, err
		}
		secrets[eid] = s
	}
	if err := rs.Err(); err != nil {
		return nil, err
	}
	out := make([]*payengine.Payslip, 0, len(rows))
	for _, r := range rows {
		if s, ok := secrets[r.EmployeeID]; ok {
			r.Slip.Employee.TaxID, r.Slip.Employee.PensionID, r.Slip.Employee.PFA, r.Slip.Employee.NHFNumber = s.TaxID, s.PensionID, s.PFA, s.NHFNumber
		}
		out = append(out, r.Slip)
	}
	return out, nil
}

func journalCSV(j *payengine.Journal) ([]byte, error) {
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	_ = w.Write([]string{"account", "side", "amount_minor", "currency", "description", "idempotency_key"})
	for _, p := range j.Postings {
		_ = w.Write([]string{csvSafe(p.Account), string(p.Side), strconv.FormatInt(p.Amount.Minor, 10), p.Amount.Currency, csvSafe(j.Description), j.IdempotencyKey})
	}
	w.Flush()
	return b.Bytes(), w.Error()
}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

func payslipZip(slips []*payengine.Payslip, brand payengine.Branding) ([]byte, error) {
	type res struct {
		b   []byte
		err error
	}
	results := make([]res, len(slips))
	var wg sync.WaitGroup
	sem := make(chan struct{}, maxPDFWorkers)
	for i, s := range slips {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, s *payengine.Payslip) {
			defer wg.Done()
			defer func() { <-sem }()
			b, err := payengine.RenderPayslipPDF(s, brand)
			results[i] = res{b, err}
		}(i, s)
	}
	wg.Wait()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i, s := range slips {
		if results[i].err != nil {
			return nil, results[i].err
		}
		name := fmt.Sprintf("%04d-%s.pdf", i+1, slugCode(s.Employee.Name))
		f, err := zw.Create(name)
		if err != nil {
			return nil, err
		}
		if _, err := f.Write(results[i].b); err != nil {
			return nil, err
		}
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// generateFile builds the bytes of one file kind for a run.
func generateFile(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, kind, format string) ([]byte, error) {
	rows, err := loadSlipRows(ctx, db, tenant, r.ID, false, kind == "bank")
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, core.ErrConflict("the run has no lines yet; calculate it first")
	}
	var slips []*payengine.Payslip
	if kind == "bank" || kind == "journal" || kind == "payslips" {
		for _, sr := range rows {
			slips = append(slips, sr.Slip)
		}
	}
	switch kind {
	case "bank":
		// only lines whose account is effective today go into the file; held and missing accounts are left out (they show as run exceptions)
		payRows, _, _, err := planRelease(ctx, db, tenant, r, rows, false)
		if err != nil {
			return nil, err
		}
		var payable []*payengine.Payslip
		for _, sr := range payRows {
			payable = append(payable, sr.Slip)
		}
		b, err := payengine.BankFile(r.Country, payable, payengine.BankFileOptions{Reference: "SAL-" + r.Period + "-" + r.EntityCode, Narration: "Salary " + r.Period})
		if err != nil {
			return nil, core.ErrValidation(map[string]string{"bank": core.Truncate(bankProblem(err, rows), 300)})
		}
		return b, nil
	case "payslips":
		return payslipZip(slips, payengine.Branding{CompanyName: r.EntityName, Footer: "Confidential. Generated by Happy People."})
	case "journal":
		j, err := accrualJournal(r, slips)
		if err != nil {
			return nil, engineErr(err)
		}
		if format == "json" {
			return json.Marshal(j)
		}
		return journalCSV(j)
	}
	all, err := withIdentifiers(ctx, db, tenant, r.ID, rows)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "paye":
		return payengine.PAYEScheduleCSV(payengine.BuildPAYESchedule(all, false))
	case "pension":
		pr, err := payengine.BuildPensionSchedule(all)
		if err != nil {
			return nil, engineErr(err)
		}
		return payengine.PensionScheduleCSV(pr)
	default:
		return payengine.NHFScheduleCSV(payengine.BuildNHFSchedule(all))
	}
}

type fileRec struct {
	ID          uuid.UUID
	Path, CT    string
	Size        int64
	CalcVersion int
	RunStatus   string
}

// ensureFile returns the stored file for (run, kind, format), regenerating it when the run changed since.
func ensureFile(ctx context.Context, db core.DBTX, tenant uuid.UUID, r *runInfo, kind, format string, actorID uuid.UUID) (*fileRec, []byte, error) {
	var f fileRec
	var stored string
	err := db.QueryRowContext(ctx, `SELECT id, storage_path, content_type, size_bytes, calc_version, run_status, sha256 FROM payroll_files
		WHERE tenant_id=$1 AND run_id=$2 AND kind=$3 AND format=$4`, tenant, r.ID, kind, format).Scan(&f.ID, &f.Path, &f.CT, &f.Size, &f.CalcVersion, &f.RunStatus, &stored)
	if err != nil && !isNoRows(err) {
		return nil, nil, err
	}
	// a bank file depends on which accounts are effective today (the bank hold), so it is rebuilt on every request and
	// the stored copy is only reused when the content is identical
	if err == nil && kind != "bank" && f.CalcVersion == r.CalcVersion && f.RunStatus == r.Status {
		if b, rerr := readStored(tenant, filepath.Join(storageRoot(), filepath.FromSlash(f.Path))); rerr == nil {
			return &f, b, nil
		}
	}
	b, err := generateFile(ctx, db, tenant, r, kind, format)
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(b)
	if kind == "bank" && stored == hex.EncodeToString(sum[:]) && f.CalcVersion == r.CalcVersion && f.RunStatus == r.Status {
		if _, rerr := readStored(tenant, filepath.Join(storageRoot(), filepath.FromSlash(f.Path))); rerr == nil {
			return &f, b, nil
		}
	}
	rel := fmt.Sprintf("tenants/%s/payroll/%s/%s-%s.%s", tenant, r.ID, kind, core.RandomToken(9), format)
	full := filepath.Join(storageRoot(), filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return nil, nil, err
	}
	if err := writeStored(tenant, full, b); err != nil {
		return nil, nil, err
	}
	f = fileRec{Path: rel, CT: contentTypeFor(format), Size: int64(len(b)), CalcVersion: r.CalcVersion, RunStatus: r.Status}
	err = db.QueryRowContext(ctx, `INSERT INTO payroll_files (tenant_id, run_id, kind, format, storage_path, content_type, size_bytes, sha256, calc_version, run_status, generated_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		ON CONFLICT (tenant_id, run_id, kind, format) DO UPDATE SET storage_path=EXCLUDED.storage_path, content_type=EXCLUDED.content_type, size_bytes=EXCLUDED.size_bytes,
			sha256=EXCLUDED.sha256, calc_version=EXCLUDED.calc_version, run_status=EXCLUDED.run_status, generated_by=EXCLUDED.generated_by, generated_at=now()
		RETURNING id`, tenant, r.ID, kind, format, rel, f.CT, f.Size, hex.EncodeToString(sum[:]), r.CalcVersion, r.Status, actorID).Scan(&f.ID)
	if err != nil {
		return nil, nil, err
	}
	return &f, b, nil
}

func fileRequest(ctx contractshttp.Context) (id uuid.UUID, kind, format string, err error) {
	id, err = pathID(ctx, "id", "Payroll run")
	if err != nil {
		return
	}
	kind = ctx.Request().Route("kind")
	spec, ok := fileKinds[kind]
	if !ok {
		err = notFound("File")
		return
	}
	format = ctx.Request().Query("format", spec.formats[0])
	if !contains(spec.formats, format) {
		err = validation("format", "must be one of "+strings.Join(spec.formats, ", "))
	}
	return
}

func loadRunForFile(ctx contractshttp.Context, id uuid.UUID, kind string) (*runInfo, error) {
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	if _, err := runDetailLite(ctx, db, tenant, id, "payroll:read"); err != nil {
		return nil, err
	}
	r, err := lockRun(ctx, db, tenant, id, "payroll:read")
	if err != nil {
		return nil, err
	}
	if !contains(fileKinds[kind].min, r.Status) {
		return nil, core.ErrConflict(fmt.Sprintf("the %s file is not available while the run is %s", kind, r.Status)).WithDetail("status", r.Status)
	}
	return r, nil
}

func fileName(r *runInfo, kind, format string) string {
	return fmt.Sprintf("payroll-%s-%s-%s.%s", strings.ToLower(r.EntityCode), r.Period, kind, format)
}

// GetFile handles GET /admin/payroll/runs/{id}/files/{kind}: the file bytes, generated on demand and stored.
func GetFile(ctx contractshttp.Context) contractshttp.Response {
	id, kind, format, err := fileRequest(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, err := loadRunForFile(ctx, id, kind)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := actor(ctx)
	f, b, err := ensureFile(ctx, dbFor(ctx), core.TenantID(ctx), r, kind, format, p.UserID)
	if err != nil {
		return core.Fail(ctx, asAppErr(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.file.download", ObjectType: "payroll_file", ObjectID: f.ID.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"run_id": id.String(), "kind": kind, "format": format, "bytes": len(b)}})
	return core.Bytes(ctx, 200, f.CT, b).Header("Content-Disposition", `attachment; filename="`+fileName(r, kind, format)+`"`).Header("Cache-Control", "no-store")
}

func asAppErr(err error) error {
	if core.AsAppError(err) != nil {
		return err
	}
	return internal(err)
}

// fileSignKey is derived with its own purpose label so the link MAC key is not the JWT secret (SEC-010).
func fileSignKey() []byte { return core.DeriveKey(core.Svc().Cfg.JWTSecret, "payroll-file-link") }

// signFileToken returns "exp.jti.mac"; jti makes the link single use (see redeemFileToken).
func signFileToken(fileID, user uuid.UUID, exp time.Time) string {
	jti := core.RandomToken(12)
	e := strconv.FormatInt(exp.Unix(), 10)
	return e + "." + jti + "." + core.HMACHex(fileSignKey(), fileID.String()+"|"+user.String()+"|"+e+"|"+jti)
}

// verifyFileToken checks the MAC, the binding to file and user, and the expiry; it returns the link id.
func verifyFileToken(tok string, fileID, user uuid.UUID, now time.Time) (string, bool) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return "", false
	}
	exp, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil || now.Unix() > exp || len(parts[1]) < 8 || len(parts[1]) > 64 {
		return "", false
	}
	mac := mustHex(parts[2])
	if mac == nil || !core.VerifyHMAC(fileSignKey(), []byte(fileID.String()+"|"+user.String()+"|"+parts[0]+"|"+parts[1]), mac) {
		return "", false
	}
	return parts[1], true
}

// redeemFileToken marks the link used; false means it was already redeemed.
func redeemFileToken(ctx context.Context, db core.DBTX, tenant uuid.UUID, jti string, exp time.Time) (bool, error) {
	_, _ = db.ExecContext(ctx, `DELETE FROM payroll_file_link_uses WHERE tenant_id=$1 AND expires_at < now() - interval '1 hour'`, tenant)
	res, err := db.ExecContext(ctx, `INSERT INTO payroll_file_link_uses (tenant_id, jti, expires_at) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tenant, jti, exp)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func mustHex(s string) []byte {
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil
	}
	return b
}

// CreateFileLink handles POST /admin/payroll/runs/{id}/files/{kind}/link: a short-lived signed download URL
// bound to the caller.
func CreateFileLink(ctx contractshttp.Context) contractshttp.Response {
	id, kind, format, err := fileRequest(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	r, err := loadRunForFile(ctx, id, kind)
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := actor(ctx)
	f, _, err := ensureFile(ctx, dbFor(ctx), core.TenantID(ctx), r, kind, format, p.UserID)
	if err != nil {
		return core.Fail(ctx, asAppErr(err))
	}
	exp := time.Now().Add(fileTokenTTL)
	tok := signFileToken(f.ID, p.UserID, exp)
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.file.link", ObjectType: "payroll_file", ObjectID: f.ID.String(), EntityID: &r.EntityID, Sensitive: true,
		After: map[string]any{"run_id": id.String(), "kind": kind}})
	return core.Created(ctx, map[string]any{"url": "/api/v1/admin/payroll/files/" + f.ID.String() + "/download?token=" + tok, "token": tok, "expires_at": exp.UTC(), "file_id": f.ID, "kind": kind, "format": format})
}

// DownloadFile handles GET /admin/payroll/files/{file_id}/download?token= (token bound to file, user and expiry).
func DownloadFile(ctx contractshttp.Context) contractshttp.Response {
	fid, err := pathID(ctx, "file_id", "File")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p := actor(ctx)
	tokStr := ctx.Request().Query("token")
	jti, valid := verifyFileToken(tokStr, fid, p.UserID, time.Now())
	if !valid {
		return core.Fail(ctx, core.ErrForbidden("the download link is invalid or has expired"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	expUnix, _ := strconv.ParseInt(tokStr[:strings.IndexByte(tokStr, '.')], 10, 64)
	first, rerr := redeemFileToken(ctx, db, tenant, jti, time.Unix(expUnix, 0))
	if rerr != nil {
		return core.Fail(ctx, internal(rerr))
	}
	if !first {
		return core.Fail(ctx, core.ErrForbidden("the download link was already used; request a new one"))
	}
	var runID uuid.UUID
	var path, ct, kind, format string
	if err := db.QueryRowContext(ctx, `SELECT run_id, storage_path, content_type, kind, format FROM payroll_files WHERE tenant_id=$1 AND id=$2`, tenant, fid).Scan(&runID, &path, &ct, &kind, &format); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, notFound("File"))
		}
		return core.Fail(ctx, internal(err))
	}
	eid, err := runDetailLite(ctx, db, tenant, runID, "payroll:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	b, err := readStored(tenant, filepath.Join(storageRoot(), filepath.FromSlash(path)))
	if err != nil {
		return core.Fail(ctx, notFound("File"))
	}
	var period, code string
	_ = db.QueryRowContext(ctx, `SELECT r.period, en.code FROM payroll_runs r JOIN entities en ON en.tenant_id=r.tenant_id AND en.id=r.entity_id WHERE r.tenant_id=$1 AND r.id=$2`, tenant, runID).Scan(&period, &code)
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.file.download", ObjectType: "payroll_file", ObjectID: fid.String(), EntityID: &eid, Sensitive: true,
		After: map[string]any{"run_id": runID.String(), "kind": kind, "via": "signed_link"}})
	name := fmt.Sprintf("payroll-%s-%s-%s.%s", strings.ToLower(code), period, kind, format)
	return core.Bytes(ctx, 200, ct, b).Header("Content-Disposition", `attachment; filename="`+name+`"`).Header("Cache-Control", "no-store")
}
