package payroll

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type runOut struct {
	ID              uuid.UUID  `json:"id"`
	Entity          uuid.UUID  `json:"entity"`
	EntityName      string     `json:"entity_name"`
	EntityCode      string     `json:"entity_code"`
	PayGroup        uuid.UUID  `json:"pay_group"`
	PayGroupName    string     `json:"pay_group_name"`
	Period          string     `json:"period"`
	Status          string     `json:"status"`
	Currency        string     `json:"currency"`
	PayDate         string     `json:"pay_date"`
	CreatedBy       uuid.UUID  `json:"created_by"`
	CreatedByName   *string    `json:"created_by_name"`
	CreatedAt       time.Time  `json:"created_at"`
	CalculatedAt    *time.Time `json:"calculated_at"`
	SubmittedBy     *uuid.UUID `json:"submitted_by"`
	SubmittedAt     *time.Time `json:"submitted_at"`
	ApprovedBy      *uuid.UUID `json:"approved_by"`
	ApprovedByName  *string    `json:"approved_by_name"`
	ApprovedAt      *time.Time `json:"approved_at"`
	RejectedByName  *string    `json:"rejected_by_name"`
	RejectedAt      *time.Time `json:"rejected_at"`
	RejectReason    *string    `json:"reject_reason"`
	PaidAt          *time.Time `json:"paid_at"`
	ReversedAt      *time.Time `json:"reversed_at"`
	ReverseReason   *string    `json:"reverse_reason"`
	EmployeeCount   int        `json:"employee_count"`
	GrossMinor      int64      `json:"total_gross_minor"`
	NetMinor        int64      `json:"total_net_minor"`
	DeductionsMinor int64      `json:"total_deductions_minor"`
	PAYEMinor       int64      `json:"total_paye_minor"`
	PensionEEMinor  int64      `json:"total_pension_employee_minor"`
	PensionERMinor  int64      `json:"total_pension_employer_minor"`
	EmployerCost    int64      `json:"employer_cost_minor"`
	FlaggedCount    int        `json:"flagged_count"`
	IssueCount      int        `json:"issue_count"`
	CalcVersion     int        `json:"calc_version"`
	RulesVersions   []string   `json:"rules_versions"`
	Mock            bool       `json:"mock"`
	Provider        *string    `json:"provider"`
	PayoutStatus    string     `json:"payout_status"`

	Inputs   []inputOut   `json:"inputs,omitempty"`
	Events   []eventOut   `json:"events,omitempty"`
	Journals []journalOut `json:"journals,omitempty"`
	Issues   []issueOut   `json:"issues,omitempty"`

	// Bank hold exceptions (detail only): lines not paid because the bank account is on hold or missing, and
	// accounts changed in the hold window. ExceptionSummary is always present in the detail.
	Exceptions       []exceptionOut    `json:"exceptions,omitempty"`
	ExceptionSummary *exceptionSummary `json:"exception_summary,omitempty"`
}

type inputOut struct {
	ID           uuid.UUID `json:"id"`
	EmployeeID   uuid.UUID `json:"employee_id"`
	EmployeeName string    `json:"employee_name"`
	Kind         string    `json:"kind"`
	Code         string    `json:"code"`
	Label        string    `json:"label"`
	AmountMinor  int64     `json:"amount_minor"`
	Currency     string    `json:"currency"`
	Taxable      bool      `json:"taxable"`
	PreTax       bool      `json:"pre_tax"`
	CreatedBy    uuid.UUID `json:"created_by"`
	CreatedAt    time.Time `json:"created_at"`
}

type eventOut struct {
	ID        uuid.UUID  `json:"id"`
	Action    string     `json:"action"`
	ActorID   *uuid.UUID `json:"actor_id"`
	ActorName *string    `json:"actor_name"`
	Note      string     `json:"note"`
	CreatedAt time.Time  `json:"created_at"`
}

type journalOut struct {
	Kind       string     `json:"kind"`
	Key        string     `json:"idempotency_key"`
	Status     string     `json:"status"`
	ExternalID *string    `json:"external_id"`
	PostedAt   *time.Time `json:"posted_at"`
}

type issueOut struct {
	EmployeeID *uuid.UUID `json:"employee_id"`
	Code       string     `json:"code"`
	Message    string     `json:"message"`
}

const runSelect = `SELECT r.id, r.entity_id, en.name, en.code, r.pay_group_id, g.name, r.period, r.status, r.currency, r.pay_date,
	r.created_by, cu.name, r.created_at, r.calculated_at, r.submitted_by, r.submitted_at, r.approved_by, au.name, r.approved_at,
	ru.name, r.rejected_at, r.reject_reason, r.paid_at, r.reversed_at, r.reverse_reason,
	r.employee_count, r.total_gross_minor, r.total_net_minor, r.total_deductions_minor, r.total_paye_minor, r.total_pension_ee_minor, r.total_pension_er_minor,
	r.employer_cost_minor, r.flagged_count, r.issue_count, r.calc_version, r.rules_versions, r.mock, r.provider, r.payout_status
	FROM payroll_runs r
	JOIN entities en ON en.tenant_id=r.tenant_id AND en.id=r.entity_id
	JOIN payroll_pay_groups g ON g.tenant_id=r.tenant_id AND g.id=r.pay_group_id
	LEFT JOIN users cu ON cu.tenant_id=r.tenant_id AND cu.id=r.created_by
	LEFT JOIN users au ON au.tenant_id=r.tenant_id AND au.id=r.approved_by
	LEFT JOIN users ru ON ru.tenant_id=r.tenant_id AND ru.id=r.rejected_by`

func scanRun(r interface{ Scan(...any) error }) (runOut, error) {
	var o runOut
	var pd time.Time
	var rules []string
	err := r.Scan(&o.ID, &o.Entity, &o.EntityName, &o.EntityCode, &o.PayGroup, &o.PayGroupName, &o.Period, &o.Status, &o.Currency, &pd,
		&o.CreatedBy, &o.CreatedByName, &o.CreatedAt, &o.CalculatedAt, &o.SubmittedBy, &o.SubmittedAt, &o.ApprovedBy, &o.ApprovedByName, &o.ApprovedAt,
		&o.RejectedByName, &o.RejectedAt, &o.RejectReason, &o.PaidAt, &o.ReversedAt, &o.ReverseReason,
		&o.EmployeeCount, &o.GrossMinor, &o.NetMinor, &o.DeductionsMinor, &o.PAYEMinor, &o.PensionEEMinor, &o.PensionERMinor,
		&o.EmployerCost, &o.FlaggedCount, &o.IssueCount, &o.CalcVersion, scanStrings(&rules), &o.Mock, &o.Provider, &o.PayoutStatus)
	o.PayDate = pd.Format("2006-01-02")
	o.RulesVersions = nonNilStrings(rules)
	return o, err
}

// scanStrings reads a Postgres text[] into a Go slice without extra dependencies.
type strArray struct{ dst *[]string }

func scanStrings(dst *[]string) *strArray { return &strArray{dst} }

func (a *strArray) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case nil:
		*a.dst = nil
		return nil
	case []string:
		*a.dst = v
		return nil
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("unsupported array source %T", src)
	}
	s = strings.TrimSpace(s)
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return fmt.Errorf("invalid array literal")
	}
	s = s[1 : len(s)-1]
	out := []string{}
	if s != "" {
		for _, p := range strings.Split(s, ",") {
			out = append(out, strings.Trim(p, `"`))
		}
	}
	*a.dst = out
	return nil
}

var runStatuses = map[string]bool{StatusDraft: true, StatusCalculated: true, StatusSubmitted: true, StatusApproved: true, StatusPaid: true, StatusReversed: true}

// ListRuns handles GET /admin/payroll/runs?entity&year&status&pay_group&period (history). Cursor paginated by (period, id) desc.
func ListRuns(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, sargs, ok := scopeSQL(ctx, "payroll:read", "r.entity_id", 2)
	if !ok {
		return core.Fail(ctx, core.ErrForbidden(""))
	}
	args := append([]any{core.TenantID(ctx)}, sargs...)
	where := ` WHERE r.tenant_id=$1 AND ` + scope
	add := func(frag string, v any) {
		args = append(args, v)
		where += strings.ReplaceAll(frag, "?", "$"+strconv.Itoa(len(args)))
	}
	if v := ctx.Request().Query("entity"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("entity", "must be an entity id"))
		}
		add(" AND r.entity_id=?", id)
	}
	if v := ctx.Request().Query("pay_group"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return core.Fail(ctx, validation("pay_group", "must be a pay group id"))
		}
		add(" AND r.pay_group_id=?", id)
	}
	if v := ctx.Request().Query("year"); v != "" {
		lo, hi, ok := yearRange(v)
		if !ok {
			return core.Fail(ctx, validation("year", "must be a 4 digit year"))
		}
		add(" AND r.period >= ?", lo)
		add(" AND r.period <= ?", hi)
	}
	if v := ctx.Request().Query("period"); v != "" {
		if !ValidPeriod(v) {
			return core.Fail(ctx, validation("period", "must be YYYY-MM"))
		}
		add(" AND r.period=?", v)
	}
	if v := ctx.Request().Query("status"); v != "" {
		switch v {
		case "pending_approval":
			v = StatusSubmitted
		case "review":
			v = StatusCalculated
		case "rejected": // a rejected run is a draft that carries a rejection
			where += " AND r.status='draft' AND r.rejected_at IS NOT NULL"
			v = ""
		}
		if v != "" {
			if !runStatuses[v] {
				return core.Fail(ctx, validation("status", "must be one of draft, calculated, submitted, approved, paid, reversed"))
			}
			add(" AND r.status=?", v)
		}
	}
	if len(pq.Cursor) == 2 {
		id, err := uuid.Parse(pq.Cursor[1])
		if err != nil || !ValidPeriod(pq.Cursor[0]) {
			return core.Fail(ctx, validation("cursor", "is invalid"))
		}
		args = append(args, pq.Cursor[0], id)
		where += fmt.Sprintf(" AND (r.period, r.id) < ($%d,$%d)", len(args)-1, len(args))
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, validation("cursor", "is invalid"))
	}
	args = append(args, pq.Limit+1)
	rows, err := dbFor(ctx).QueryContext(ctx, runSelect+where+fmt.Sprintf(" ORDER BY r.period DESC, r.id DESC LIMIT $%d", len(args)), args...)
	if err != nil {
		return core.Fail(ctx, internal(err))
	}
	defer rows.Close()
	out := []runOut{}
	for rows.Next() {
		o, err := scanRun(rows)
		if err != nil {
			return core.Fail(ctx, internal(err))
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, internal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.Period, last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// runDetail loads one run with inputs, events, journals and issues, honouring the entity scope of perm.
func runDetail(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, perm string) (runOut, error) {
	scope, sargs, ok := scopeSQL(ctx, perm, "r.entity_id", 3)
	if !ok {
		return runOut{}, core.ErrForbidden("")
	}
	o, err := scanRun(db.QueryRowContext(ctx, runSelect+` WHERE r.tenant_id=$1 AND r.id=$2 AND `+scope, append([]any{tenant, id}, sargs...)...))
	if err != nil {
		if isNoRows(err) {
			return o, notFound("Payroll run")
		}
		return o, internal(err)
	}
	if o.Inputs, err = listInputs(ctx, db, tenant, id); err != nil {
		return o, internal(err)
	}
	erows, err := db.QueryContext(ctx, `SELECT ev.id, ev.action, ev.actor_id, u.name, ev.note, ev.created_at FROM payroll_run_events ev
		LEFT JOIN users u ON u.tenant_id=ev.tenant_id AND u.id=ev.actor_id WHERE ev.tenant_id=$1 AND ev.run_id=$2 ORDER BY ev.created_at, ev.id LIMIT 200`, tenant, id)
	if err != nil {
		return o, internal(err)
	}
	for erows.Next() {
		var e eventOut
		if err := erows.Scan(&e.ID, &e.Action, &e.ActorID, &e.ActorName, &e.Note, &e.CreatedAt); err != nil {
			erows.Close()
			return o, internal(err)
		}
		o.Events = append(o.Events, e)
	}
	erows.Close()
	jrows, err := db.QueryContext(ctx, `SELECT j.kind, j.idempotency_key, b.status, b.external_id, b.posted_at FROM payroll_run_journals j
		JOIN ledger_outbox b ON b.tenant_id=j.tenant_id AND b.id=j.outbox_id WHERE j.tenant_id=$1 AND j.run_id=$2 ORDER BY j.created_at, j.id`, tenant, id)
	if err != nil {
		return o, internal(err)
	}
	for jrows.Next() {
		var j journalOut
		if err := jrows.Scan(&j.Kind, &j.Key, &j.Status, &j.ExternalID, &j.PostedAt); err != nil {
			jrows.Close()
			return o, internal(err)
		}
		o.Journals = append(o.Journals, j)
	}
	jrows.Close()
	if o.IssueCount > 0 {
		irows, err := db.QueryContext(ctx, `SELECT employee_id, code, message FROM payroll_run_issues WHERE tenant_id=$1 AND run_id=$2 ORDER BY code, id LIMIT 100`, tenant, id)
		if err != nil {
			return o, internal(err)
		}
		for irows.Next() {
			var i issueOut
			if err := irows.Scan(&i.EmployeeID, &i.Code, &i.Message); err != nil {
				irows.Close()
				return o, internal(err)
			}
			o.Issues = append(o.Issues, i)
		}
		irows.Close()
	}
	ex, err := runExceptions(ctx, db, tenant, &o)
	if err != nil {
		return o, internal(err)
	}
	o.Exceptions, o.ExceptionSummary = ex, summarize(ex)
	return o, nil
}

func listInputs(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID) ([]inputOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT i.id, i.employee_id, e.first_name || ' ' || e.last_name, i.kind, i.code, i.label, i.amount_minor, i.currency, i.taxable, i.pre_tax, i.created_by, i.created_at
		FROM payroll_run_inputs i JOIN employees e ON e.tenant_id=i.tenant_id AND e.id=i.employee_id
		WHERE i.tenant_id=$1 AND i.run_id=$2 ORDER BY i.created_at, i.id LIMIT 500`, tenant, runID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []inputOut{}
	for rows.Next() {
		var i inputOut
		if err := rows.Scan(&i.ID, &i.EmployeeID, &i.EmployeeName, &i.Kind, &i.Code, &i.Label, &i.AmountMinor, &i.Currency, &i.Taxable, &i.PreTax, &i.CreatedBy, &i.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

// GetRun handles GET /admin/payroll/runs/{id}.
func GetRun(ctx contractshttp.Context) contractshttp.Response {
	id, err := pathID(ctx, "id", "Payroll run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	o, err := runDetail(ctx, dbFor(ctx), core.TenantID(ctx), id, "payroll:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, o)
}

type createRunReq struct {
	Entity   string `json:"entity" validate:"omitempty,max=40"`
	EntityID string `json:"entity_id" validate:"omitempty,max=40"`
	Period   string `json:"period" validate:"required,max=7"`
	PayGroup string `json:"pay_group" validate:"required,max=40"`
}

// CreateRun handles POST /admin/payroll/runs {entity, period, pay_group}.
func CreateRun(ctx contractshttp.Context) contractshttp.Response {
	var req createRunReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	raw := req.Entity
	if raw == "" {
		raw = req.EntityID
	}
	entityID, err := uuid.Parse(raw)
	if err != nil {
		return core.Fail(ctx, validation("entity", "must be an entity id"))
	}
	groupID, err := uuid.Parse(req.PayGroup)
	if err != nil {
		return core.Fail(ctx, validation("pay_group", "must be a pay group id"))
	}
	if !ValidPeriod(req.Period) {
		return core.Fail(ctx, validation("period", "must be YYYY-MM"))
	}
	if !scopeAllowsEntity(ctx, "payroll:run", entityID) {
		return core.Fail(ctx, notFound("Entity"))
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	var gEntity uuid.UUID
	var cur, freq, status string
	var payDay int
	if err := db.QueryRowContext(ctx, `SELECT entity_id, currency, frequency, status, pay_day FROM payroll_pay_groups WHERE tenant_id=$1 AND id=$2`, tenant, groupID).
		Scan(&gEntity, &cur, &freq, &status, &payDay); err != nil {
		if isNoRows(err) {
			return core.Fail(ctx, validation("pay_group", "pay group not found"))
		}
		return core.Fail(ctx, internal(err))
	}
	if gEntity != entityID {
		return core.Fail(ctx, validation("pay_group", "the pay group belongs to a different entity"))
	}
	if status != "active" {
		return core.Fail(ctx, validation("pay_group", "the pay group is archived"))
	}
	if freq != "monthly" {
		return core.Fail(ctx, validation("pay_group", "only monthly pay groups can be run in this version"))
	}
	pd, err := payDateFor(req.Period, payDay)
	if err != nil {
		return core.Fail(ctx, validation("period", err.Error()))
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO payroll_runs (tenant_id, entity_id, pay_group_id, period, currency, pay_date, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`, tenant, entityID, groupID, req.Period, cur, pd, actor(ctx).UserID).Scan(&id)
	if err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("a payroll run already exists for this entity, pay group and period"))
		}
		if core.IsFKViolation(err) {
			return core.Fail(ctx, notFound("Entity"))
		}
		return core.Fail(ctx, internal(err))
	}
	if err := recordEvent(ctx, db, tenant, id, "created", actor(ctx).UserID, ""); err != nil {
		return core.Fail(ctx, internal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "payroll.run.create", ObjectType: "payroll_run", ObjectID: id.String(), EntityID: &entityID,
		After: map[string]any{"period": req.Period, "pay_group": groupID.String(), "currency": cur}})
	o, err := runDetail(ctx, db, tenant, id, "payroll:run")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.Created(ctx, o)
}

func recordEvent(ctx context.Context, db core.DBTX, tenant, runID uuid.UUID, action string, actorID uuid.UUID, note string) error {
	var a any
	if actorID != uuid.Nil {
		a = actorID
	}
	_, err := db.ExecContext(ctx, `INSERT INTO payroll_run_events (tenant_id, run_id, action, actor_id, note) VALUES ($1,$2,$3,$4,$5)`, tenant, runID, action, a, core.Truncate(note, 500))
	return err
}
