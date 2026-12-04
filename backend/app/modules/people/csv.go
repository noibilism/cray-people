package people

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"unicode/utf8"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// MaxImportRows bounds one import request (each row runs the full validation path).
const MaxImportRows = 2000

const maxImportBytes = 5 << 20

var importColumns = map[string]string{
	"first_name": "first_name", "last_name": "last_name", "email": "email", "work_email": "email", "entity": "entity", "entity_code": "entity",
	"job_title": "job_title", "department": "department", "grade": "grade", "location": "location", "cost_centre": "cost_centre",
	"manager_email": "manager_email", "employment_type": "employment_type", "start_date": "start_date", "probation_end": "probation_end",
	"phone": "phone", "personal_email": "personal_email", "country": "country", "pay_currency": "pay_currency", "preferred_name": "preferred_name",
	"gender": "gender", "marital_status": "marital_status", "nationality": "nationality", "state_of_origin": "state_of_origin", "lga": "lga",
	"blood_group": "blood_group", "genotype": "genotype", "alternate_phone": "alternate_phone", "city": "city", "state": "state",
	"country_of_residence": "country_of_residence", "next_of_kin_name": "next_of_kin_name", "next_of_kin_relationship": "next_of_kin_relationship",
	"next_of_kin_phone": "next_of_kin_phone", "next_of_kin_address": "next_of_kin_address",
}

// importBio validates the bio columns of a row and returns the cleaned non-empty values. Enum columns accept any
// letter case and spaces for underscores ("Prefer not to say"); the error names the column and says what is allowed.
func importBio(v map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range bioFields {
		raw := strings.TrimSpace(v[f])
		if raw == "" {
			continue
		}
		switch f {
		case "gender", "marital_status":
			raw = strings.ReplaceAll(strings.ToLower(raw), " ", "_")
		case "blood_group", "genotype":
			raw = strings.ToUpper(strings.ReplaceAll(raw, " ", ""))
		}
		n, err := normaliseBio(f, raw)
		if err != nil {
			return nil, err
		}
		if n != "" {
			out[f] = n
		}
	}
	return out, nil
}

// applyImportBio writes the bio values that differ from the record and reports whether anything changed.
func applyImportBio(ctx context.Context, db core.DBTX, p *core.Principal, e *empRec, bio map[string]string) (bool, error) {
	if len(bio) == 0 {
		return false, nil
	}
	cur, err := loadBio(ctx, db, p.TenantID, e.ID)
	if err != nil && !isNoRows(err) {
		return false, err
	}
	var changed []string
	health := false
	for _, f := range bioFields {
		nv, ok := bio[f]
		if !ok || cur[f] == nv {
			continue
		}
		if err := setProfileText(ctx, db, p.TenantID, e.ID, f, nv); err != nil {
			return false, err
		}
		changed = append(changed, f)
		if bioHealth[f] {
			health = true
		}
	}
	if len(changed) == 0 {
		return false, nil
	}
	if err := recordAudit(ctx, "people.profile.update", e, nil, map[string]any{"fields": changed}, health, map[string]any{"via": "import"}); err != nil {
		return false, err
	}
	return true, nil
}

type importRowError struct {
	Row     int    `json:"row"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

type importResult struct {
	DryRun    bool             `json:"dry_run"`
	Committed bool             `json:"committed"`
	Total     int              `json:"total"`
	Created   int              `json:"created"`
	Updated   int              `json:"updated"`
	Skipped   int              `json:"skipped"`
	Failed    int              `json:"failed"`
	Errors    []importRowError `json:"errors"`
	BatchID   string           `json:"batch_id"`
}

type csvRow struct {
	line int
	v    map[string]string
}

// parseCSV validates the file shape and returns the rows. Errors here reject the whole file.
func parseCSV(data []byte) ([]csvRow, error) {
	if len(data) == 0 {
		return nil, core.ErrValidation(map[string]string{"file": "is empty"})
	}
	if len(data) > maxImportBytes {
		return nil, core.ErrPayloadTooLarge()
	}
	if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
		return nil, core.ErrValidation(map[string]string{"file": "must be a UTF-8 text CSV file"})
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	header, err := r.Read()
	if err != nil {
		return nil, core.ErrValidation(map[string]string{"file": "has no header row"})
	}
	cols := make([]string, len(header))
	seen := map[string]bool{}
	for i, h := range header {
		k := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(h, " ", "_")))
		canon, ok := importColumns[k]
		if !ok {
			return nil, core.ErrValidation(map[string]string{"file": "unknown column \"" + cleanText(h, 40) + "\""})
		}
		if seen[canon] {
			return nil, core.ErrValidation(map[string]string{"file": "column \"" + canon + "\" appears twice"})
		}
		seen[canon] = true
		cols[i] = canon
	}
	for _, req := range []string{"first_name", "last_name", "email"} {
		if !seen[req] {
			return nil, core.ErrValidation(map[string]string{"file": "missing required column \"" + req + "\""})
		}
	}
	var rows []csvRow
	for {
		rec, err := r.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		line, _ := r.FieldPos(0)
		if err != nil {
			return nil, core.ErrValidation(map[string]string{"file": "is not valid CSV near row " + itoa(line)})
		}
		if len(rows) >= MaxImportRows {
			return nil, core.ErrValidation(map[string]string{"file": "has more than " + itoa(MaxImportRows) + " rows; split it into smaller files"})
		}
		m := map[string]string{}
		empty := true
		for i, c := range cols {
			if i < len(rec) {
				m[c] = strings.TrimSpace(rec[i])
				if m[c] != "" {
					empty = false
				}
			}
		}
		if empty {
			continue
		}
		rows = append(rows, csvRow{line: line, v: m})
	}
	if len(rows) == 0 {
		return nil, core.ErrValidation(map[string]string{"file": "has no data rows"})
	}
	return rows, nil
}

// rowFieldError extracts (field, message) from a validation error.
func rowFieldError(err error) (string, string) {
	var ae *core.AppError
	if errors.As(err, &ae) {
		if f, ok := ae.Details["fields"].(map[string]string); ok {
			for k, v := range f {
				return k, v
			}
		}
		return "", ae.Message
	}
	return "", "could not be processed"
}

// processImport runs every row inside savepoints. Dry runs and failed all-or-nothing imports roll everything back.
func processImport(ctx context.Context, db core.DBTX, p *core.Principal, scope *core.Scope, rows []csvRow, dry, partial bool) (*importResult, error) {
	res := &importResult{DryRun: dry, Total: len(rows), Errors: []importRowError{}}
	addErr := func(line int, field, msg string) {
		res.Failed++
		if len(res.Errors) < 200 {
			res.Errors = append(res.Errors, importRowError{Row: line, Field: field, Message: msg})
		}
	}
	if _, err := db.ExecContext(ctx, `SAVEPOINT imp_all`); err != nil {
		return nil, err
	}
	alloc := &numberAlloc{skipLimit: true}
	seen := map[string]int{}
	for _, row := range rows {
		email := strings.ToLower(row.v["email"])
		if prev, dup := seen[email]; dup && email != "" {
			addErr(row.line, "email", "duplicates row "+itoa(prev))
			continue
		}
		seen[email] = row.line
		if _, err := db.ExecContext(ctx, `SAVEPOINT imp_row`); err != nil {
			return nil, err
		}
		outcome, err := importRow(ctx, db, p, scope, row, alloc)
		if err != nil {
			if _, rerr := db.ExecContext(ctx, `ROLLBACK TO SAVEPOINT imp_row`); rerr != nil {
				return nil, rerr
			}
			var ae *core.AppError
			if errors.As(err, &ae) && ae.Status == 500 {
				return nil, err
			}
			f, m := rowFieldError(err)
			addErr(row.line, f, m)
			continue
		}
		if _, err := db.ExecContext(ctx, `RELEASE SAVEPOINT imp_row`); err != nil {
			return nil, err
		}
		switch outcome {
		case "created":
			res.Created++
		case "updated":
			res.Updated++
		default:
			res.Skipped++
		}
	}
	if res.Created > 0 {
		if err := checkEmployeeLimit(ctx, db, p, 0); err != nil {
			f, m := rowFieldError(err)
			addErr(0, f, m)
		}
	}
	commit := !dry && (res.Failed == 0 || partial)
	if !commit {
		if _, err := db.ExecContext(ctx, `ROLLBACK TO SAVEPOINT imp_all`); err != nil {
			return nil, err
		}
	}
	if _, err := db.ExecContext(ctx, `RELEASE SAVEPOINT imp_all`); err != nil {
		return nil, err
	}
	res.Committed = commit
	return res, nil
}

func importRow(ctx context.Context, db core.DBTX, p *core.Principal, scope *core.Scope, row csvRow, alloc *numberAlloc) (string, error) {
	v := row.v
	email := strings.ToLower(v["email"])
	if cleanText(v["first_name"], 80) == "" {
		return "", core.ErrValidation(map[string]string{"first_name": "is required"})
	}
	if cleanText(v["last_name"], 80) == "" {
		return "", core.ErrValidation(map[string]string{"last_name": "is required"})
	}
	if !validEmail(email) {
		return "", core.ErrValidation(map[string]string{"email": "must be a valid email address"})
	}
	bio, err := importBio(v)
	if err != nil {
		return "", err
	}
	var mgrID string
	if me := strings.ToLower(v["manager_email"]); me != "" {
		var id uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id = $1 AND lower(work_email) = $2`, p.TenantID, me).Scan(&id)
		if isNoRows(err) {
			return "", core.ErrValidation(map[string]string{"manager_email": "no employee has this email"})
		}
		if err != nil {
			return "", err
		}
		mgrID = id.String()
	}
	var existing uuid.UUID
	err = db.QueryRowContext(ctx, `SELECT id FROM employees WHERE tenant_id = $1 AND lower(work_email) = $2`, p.TenantID, email).Scan(&existing)
	if err != nil && !isNoRows(err) {
		return "", err
	}
	if isNoRows(err) {
		req := createEmployeeReq{FirstName: v["first_name"], LastName: v["last_name"], PreferredName: v["preferred_name"], Email: email, PersonalEmail: v["personal_email"], Phone: v["phone"],
			EntityID: v["entity"], JobTitle: v["job_title"], Department: v["department"], Grade: v["grade"], Location: v["location"], CostCentre: v["cost_centre"],
			ManagerID: mgrID, EmploymentType: strings.ToLower(v["employment_type"]), StartDate: v["start_date"], ProbationEnd: v["probation_end"], Country: v["country"], PayCurrency: v["pay_currency"]}
		if err := core.Validate(&req); err != nil {
			return "", err
		}
		ne, err := createEmployee(ctx, db, p, scope, req, "import", alloc)
		if err != nil {
			return "", err
		}
		if _, err := applyImportBio(ctx, db, p, ne, bio); err != nil {
			return "", err
		}
		return "created", nil
	}
	// existing person: update only the columns present in the file; the entity cannot change through import
	cur, err := getEmployee(ctx, db, p.TenantID, existing, false)
	if err != nil {
		return "", err
	}
	if scope != nil && !scope.Allows(p.UserID, &cur.EntityID, false) {
		return "", core.ErrForbidden("You cannot change people in this entity")
	}
	if ent := v["entity"]; ent != "" {
		eid, _, _, err := resolveEntity(ctx, db, p.TenantID, "entity", ent)
		if err != nil {
			return "", err
		}
		if eid != cur.EntityID {
			return "", core.ErrValidation(map[string]string{"entity": "cannot be changed by import; use transfer"})
		}
	}
	mk := func(s string) opt {
		if s == "" {
			return opt{}
		}
		x := s
		return opt{Set: true, Val: &x}
	}
	patch := patchEmployeeReq{FirstName: mk(v["first_name"]), LastName: mk(v["last_name"]), PreferredName: mk(v["preferred_name"]), PersonalEmail: mk(v["personal_email"]), Phone: mk(v["phone"]),
		JobTitle: mk(v["job_title"]), Department: mk(v["department"]), Grade: mk(v["grade"]), Location: mk(v["location"]), CostCentre: mk(v["cost_centre"]), ManagerID: mk(mgrID),
		EmploymentType: mk(strings.ToLower(v["employment_type"])), ProbationEnd: mk(v["probation_end"]), PayCurrency: mk(v["pay_currency"])}
	var sc core.Scope
	if scope != nil {
		sc = *scope
	} else {
		sc = core.Scope{Kind: core.ScopeGroup}
	}
	r, err := patchEmployee(ctx, db, p, sc, existing, patch)
	if err != nil {
		return "", err
	}
	bioChanged, err := applyImportBio(ctx, db, p, cur, bio)
	if err != nil {
		return "", err
	}
	if len(r.Changed) == 0 && !bioChanged {
		return "skipped", nil
	}
	return "updated", nil
}

// runImport parses, processes and records one import batch.
func runImport(ctx context.Context, db core.DBTX, p *core.Principal, scope *core.Scope, filename string, data []byte, dry, partial bool) (*importResult, error) {
	rows, err := parseCSV(data)
	if err != nil {
		return nil, err
	}
	res, err := processImport(ctx, db, p, scope, rows, dry, partial)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	errs, _ := json.Marshal(res.Errors)
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO people_import_batches (tenant_id, actor_user_id, filename, sha256, dry_run, total_rows, created_count, updated_count, skipped_count, failed_count, errors)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11) RETURNING id`,
		p.TenantID, p.UserID, cleanText(filename, 200), hex.EncodeToString(sum[:]), dry, res.Total, res.Created, res.Updated, res.Skipped, res.Failed, errs).Scan(&id)
	if err != nil {
		return nil, err
	}
	res.BatchID = id.String()
	if err := core.Audit.Record(ctx, core.AuditEvent{Action: "people.import", ObjectType: "people_import", ObjectID: id.String(), Sensitive: false,
		Meta: map[string]any{"dry_run": dry, "committed": res.Committed, "created": res.Created, "updated": res.Updated, "skipped": res.Skipped, "failed": res.Failed, "file_sha256": hex.EncodeToString(sum[:])}}); err != nil {
		return nil, err
	}
	return res, nil
}

// ---------- export ----------

var exportHeader = []string{"employee_number", "first_name", "last_name", "email", "job_title", "department", "grade", "entity", "location", "country", "status", "employment_type", "start_date", "last_day", "manager_name"}

func csvSafe(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// MaxExportRows caps one export.
const MaxExportRows = 100000

// exportCSV writes the filtered people in keyset batches of 1000, so memory stays flat per batch and the
// query never builds one huge result. It never includes salary, bank, identity numbers or date of birth.
func exportCSV(ctx context.Context, db core.DBTX, tenant uuid.UUID, scope *core.Scope, f listFilter) ([]byte, int, error) {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	if err := w.Write(exportHeader); err != nil {
		return nil, 0, err
	}
	f.Sort = "number"
	n := 0
	pq := core.PageQuery{Limit: 1000}
	for n < MaxExportRows {
		recs, next, _, err := listEmployees(ctx, db, tenant, scope, f, pq)
		if err != nil {
			return nil, 0, err
		}
		for _, e := range recs {
			last := ""
			if e.End.Valid {
				last = dateStr(e.End.Time)
			}
			row := []string{e.Number, e.First, e.Last, e.Email, e.Title, e.DeptPath, e.Grade, e.EntityName, e.Loc, e.Country, apiStatus(e.Status), e.EmpType, dateStr(e.Start), last, e.ManagerName}
			for i := range row {
				row[i] = csvSafe(row[i])
			}
			if err := w.Write(row); err != nil {
				return nil, 0, err
			}
			n++
		}
		if next == "" {
			break
		}
		cur, err := core.DecodeCursor(next)
		if err != nil {
			return nil, 0, err
		}
		pq.Cursor = cur
	}
	w.Flush()
	return buf.Bytes(), n, w.Error()
}
