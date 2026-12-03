package reports

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// target is what a run, preview or schedule points at.
type target struct {
	Key          string // catalogue report key
	DefinitionID *uuid.UUID
	Inline       *Definition
}

// prepared is a target resolved for one caller: the report shape, bound query and display name.
type prepared struct {
	name      string
	key       string
	defID     *uuid.UUID
	perm      string
	sensitive bool // payroll data is part of the result
	rep       *Report
	q         *qb
	inner     string
	params    map[string]any // typed parameters actually used
	rawParams map[string]string
}

var errNoReport = core.ErrNotFound("Report")

// resolveTarget loads whatever the target names and builds the query for p.
func resolveTarget(ctx context.Context, db core.DBTX, p *core.Principal, tenant uuid.UUID, t target, raw map[string]string) (*prepared, error) {
	switch {
	case t.Key != "":
		rep, ok := lookup(t.Key)
		if !ok || !rep.allowed(p) {
			return nil, errNoReport
		}
		params, err := parseParams(rep.Params, raw, nowFn().UTC())
		if err != nil {
			return nil, err
		}
		scope, ok := p.ScopeFor(rep.Perm)
		if !ok {
			return nil, errNoReport
		}
		q := newQB(tenant, scope, p.Has(payPerm), params)
		pr := &prepared{name: rep.Title, key: rep.Key, perm: rep.Perm, rep: rep, q: q, params: params, rawParams: raw}
		pr.inner = rep.Build(q)
		pr.sensitive = rep.Pay
		for _, c := range rep.visibleCols(p) {
			if c.Perm == payPerm {
				pr.sensitive = true
			}
		}
		return pr, nil
	case t.DefinitionID != nil:
		d, err := loadDefinition(ctx, db, p, tenant, *t.DefinitionID)
		if err != nil {
			return nil, err
		}
		pr, err := resolveInline(p, tenant, d.Definition)
		if err != nil {
			return nil, err
		}
		pr.name, pr.defID = d.Name, t.DefinitionID
		return pr, nil
	case t.Inline != nil:
		pr, err := resolveInline(p, tenant, *t.Inline)
		if err != nil {
			return nil, err
		}
		pr.name = "Custom report"
		return pr, nil
	}
	return nil, errNoReport
}

func resolveInline(p *core.Principal, tenant uuid.UUID, def Definition) (*prepared, error) {
	if err := core.Validate(&def); err != nil {
		return nil, err
	}
	c, err := compileDefinition(newQB(tenant, core.Scope{}, false, nil), p, def)
	if err != nil {
		return nil, err
	}
	pr := &prepared{key: c.rep.Key, perm: c.rep.Perm, rep: c.rep, q: c.q, inner: c.inner, params: map[string]any{}}
	for _, col := range c.rep.Cols {
		if col.Perm == payPerm {
			pr.sensitive = true
		}
	}
	return pr, nil
}

// exec runs a prepared target.
func (pr *prepared) exec(ctx context.Context, db core.DBTX, p *core.Principal, rq runReq, sink func([]any) error) (*runOut, error) {
	cols := pr.rep.visibleCols(p)
	rq.rep = pr.rep
	return execute(ctx, db, pr.q, pr.inner, cols, pr.rep, rq, sink)
}

// ---------------------------------------------------------------------------------------------
// Definitions (saved builder reports)
// ---------------------------------------------------------------------------------------------

type definitionRow struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Dataset     string     `json:"dataset"`
	Definition  Definition `json:"definition"`
	Shared      bool       `json:"shared"`
	OwnerID     uuid.UUID  `json:"owner_id"`
	Owner       string     `json:"owner"`
	Mine        bool       `json:"mine"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

const defSelect = `SELECT d.id, d.name, d.description, d.dataset, d.definition, d.shared, d.owner_user_id, coalesce(u.name, ''), d.created_at, d.updated_at
	FROM report_definitions d LEFT JOIN users u ON u.tenant_id = d.tenant_id AND u.id = d.owner_user_id`

func scanDef(r interface{ Scan(...any) error }, me uuid.UUID) (*definitionRow, error) {
	var d definitionRow
	var raw []byte
	if err := r.Scan(&d.ID, &d.Name, &d.Description, &d.Dataset, &raw, &d.Shared, &d.OwnerID, &d.Owner, &d.CreatedAt, &d.UpdatedAt); err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &d.Definition); err != nil {
		return nil, err
	}
	d.Mine = d.OwnerID == me
	return &d, nil
}

// loadDefinition returns a definition the caller owns or that is shared, 404 otherwise.
func loadDefinition(ctx context.Context, db core.DBTX, p *core.Principal, tenant, id uuid.UUID) (*definitionRow, error) {
	row := db.QueryRowContext(ctx, defSelect+` WHERE d.tenant_id = $1 AND d.id = $2 AND (d.owner_user_id = $3 OR d.shared)`, tenant, id, p.UserID)
	d, err := scanDef(row, p.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, core.ErrNotFound("Report definition")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if ds, ok := datasets[d.Dataset]; !ok || !ds.allowed(p) {
		return nil, core.ErrNotFound("Report definition")
	}
	return d, nil
}

// ---------------------------------------------------------------------------------------------
// Runs
// ---------------------------------------------------------------------------------------------

// runRecord is the stored metadata of a run.
type runRecord struct {
	ID        uuid.UUID `json:"id"`
	ReportID  string    `json:"report_id"`
	Name      string    `json:"name"`
	Format    string    `json:"format"`
	Status    string    `json:"status"`
	RowCount  int       `json:"row_count"`
	Truncated bool      `json:"truncated"`
	Sensitive bool      `json:"sensitive"`
	Source    string    `json:"source"`
	SizeBytes int       `json:"size_bytes"`
	SHA256    string    `json:"sha256"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

// storeRun executes the prepared target and persists the run with its file. The caller's request
// transaction (or a tenant transaction for schedules) is db.
func storeRun(ctx context.Context, db core.DBTX, p *core.Principal, tenant uuid.UUID, pr *prepared, format, source string, scheduleID *uuid.UUID) (*runRecord, [][]any, *runOut, error) {
	if _, err := db.ExecContext(ctx, `DELETE FROM report_runs WHERE tenant_id = $1 AND created_at < now() - interval '30 days'`, tenant); err != nil {
		return nil, nil, nil, core.ErrInternal(err)
	}
	sw := newStoreWriter()
	var preview [][]any
	out, err := pr.exec(ctx, db, p, runReq{tenant: tenant, p: p, params: pr.params, total: false}, func(row []any) error {
		if len(preview) < 10 {
			preview = append(preview, row)
		}
		return sw.Add(row)
	})
	if err != nil {
		return nil, nil, nil, err
	}
	content, sum, err := sw.Finish()
	if err != nil {
		return nil, nil, nil, core.ErrInternal(err)
	}
	colsJSON, _ := json.Marshal(out.Cols)
	paramsJSON, _ := json.Marshal(pr.rawParams)
	if pr.rawParams == nil {
		paramsJSON = []byte("{}")
	}
	rec := &runRecord{ID: core.NewID(), ReportID: pr.key, Name: pr.name, Format: format, Status: "completed", RowCount: out.Rows,
		Truncated: out.Truncated, Sensitive: pr.sensitive, Source: source, SizeBytes: len(content), SHA256: sum, CreatedAt: nowFn().UTC()}
	var key *string
	if pr.defID == nil && !strings.HasPrefix(pr.key, "builder:") {
		key = &pr.key
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO report_runs (id, tenant_id, user_id, report_key, definition_id, schedule_id, name, perm, params, columns, format, status, source,
			row_count, truncated, sensitive, size_bytes, sha256, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10::jsonb,$11,'completed',$12,$13,$14,$15,$16,$17,$18)`,
		rec.ID, tenant, p.UserID, key, pr.defID, scheduleID, pr.name, pr.perm, string(paramsJSON), string(colsJSON), format, source,
		rec.RowCount, rec.Truncated, rec.Sensitive, rec.SizeBytes, rec.SHA256, rec.CreatedAt); err != nil {
		return nil, nil, nil, core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO report_run_files (tenant_id, run_id, content) VALUES ($1,$2,$3)`, tenant, rec.ID, content); err != nil {
		return nil, nil, nil, core.ErrInternal(err)
	}
	return rec, preview, out, nil
}

// loadRun returns a run owned by the caller (404 for anyone else's), with its columns.
func loadRun(ctx context.Context, db core.DBTX, p *core.Principal, tenant, id uuid.UUID) (*runRecord, []Column, string, error) {
	var rec runRecord
	var cols []byte
	var key sql.NullString
	var perm string
	err := db.QueryRowContext(ctx, `SELECT id, coalesce(report_key, definition_id::text, ''), name, format, status, row_count, truncated, sensitive, source, size_bytes, sha256, error, created_at, columns, perm
		FROM report_runs WHERE tenant_id = $1 AND id = $2 AND user_id = $3`, tenant, id, p.UserID).
		Scan(&rec.ID, &key, &rec.Name, &rec.Format, &rec.Status, &rec.RowCount, &rec.Truncated, &rec.Sensitive, &rec.Source, &rec.SizeBytes, &rec.SHA256, &rec.Error, &rec.CreatedAt, &cols, &perm)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, "", core.ErrNotFound("Report run")
	}
	if err != nil {
		return nil, nil, "", core.ErrInternal(err)
	}
	rec.ReportID = key.String
	var c []Column
	if err := json.Unmarshal(cols, &c); err != nil {
		return nil, nil, "", core.ErrInternal(err)
	}
	return &rec, c, perm, nil
}

var fileSlugRe = regexp.MustCompile(`[^a-z0-9]+`)

func fileSlug(s string) string {
	s = strings.Trim(fileSlugRe.ReplaceAllString(strings.ToLower(s), "-"), "-")
	if s == "" {
		return "report"
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// renderRun converts a stored run into csv or xlsx bytes.
func renderRun(ctx context.Context, db core.DBTX, tenant uuid.UUID, rec *runRecord, cols []Column, format string) ([]byte, string, error) {
	var content []byte
	if err := db.QueryRowContext(ctx, `SELECT content FROM report_run_files WHERE tenant_id = $1 AND run_id = $2`, tenant, rec.ID).Scan(&content); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, "", core.ErrNotFound("Report file")
		}
		return nil, "", core.ErrInternal(err)
	}
	var buf bytes.Buffer
	var sink rowSink
	ctype := "text/csv; charset=utf-8"
	switch format {
	case "csv":
		sink = newCSVSink(&buf)
	case "xlsx":
		x, err := newXLSXSink(&buf, rec.Name)
		if err != nil {
			return nil, "", core.ErrInternal(err)
		}
		sink = x
		ctype = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	default:
		return nil, "", core.ErrValidation(map[string]string{"format": "must be csv or xlsx"})
	}
	if err := replayStored(content, cols, sink); err != nil {
		return nil, "", core.ErrInternal(fmt.Errorf("render run %s: %w", rec.ID, err))
	}
	return buf.Bytes(), ctype, nil
}
