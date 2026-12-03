package benefits

import (
	"database/sql"
	"regexp"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

var monthRe = regexp.MustCompile(`^\d{4}-(0[1-9]|1[0-2])$`)

// ---------------------------------------------------------------------------------------------- open enrolment

type adminOpenOut struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	OpensOn               string  `json:"opens_on"`
	ClosesOn              string  `json:"closes_on"`
	EffectiveDate         string  `json:"effective_date"`
	EntityID              *string `json:"entity_id"`
	Status                string  `json:"status"`
	Open                  bool    `json:"open"`
	EligibleCount         int     `json:"eligible_count"`
	EnrolledCount         int     `json:"enrolled_count"`
	EnrolledPct           int     `json:"enrolled_pct"`
	DependantsVerifiedPct int     `json:"dependants_verified_pct"`
	NotChosenCount        int     `json:"not_chosen_count"`
}

func pct(a, b int) int {
	if b <= 0 {
		return 0
	}
	return (a*100 + b/2) / b
}

// windowMetrics fills the progress numbers for a window: employees in scope (active, in the window entity),
// how many hold a live HMO enrolment, and the share of their dependants whose document is verified.
func windowMetrics(ctx contractshttp.Context, tenant uuid.UUID, sc core.Scope, userID uuid.UUID, w *window, now time.Time) (adminOpenOut, error) {
	o := adminOpenOut{ID: w.ID.String(), Name: w.Name, OpensOn: fmtDate(w.Opens), ClosesOn: fmtDate(w.Closes), EffectiveDate: fmtDate(w.Effective), Status: w.Status, Open: w.open(now)}
	if w.EntityID != nil {
		s := w.EntityID.String()
		o.EntityID = &s
	}
	b := &qb{}
	b.and("e.tenant_id = %s", tenant)
	b.where = append(b.where, "e.status IN ('active','on_leave','notice')")
	if w.EntityID != nil {
		b.and("e.entity_id = %s", *w.EntityID)
	}
	b.scope(sc, "e.user_id", "e.entity_id")
	sqlText := `SELECT count(*), count(*) FILTER (WHERE EXISTS (SELECT 1 FROM benefit_enrolments en WHERE en.tenant_id=e.tenant_id AND en.employee_id=e.id AND en.category='hmo' AND en.status='active'))
		FROM employees e WHERE ` + b.sql()
	if err := core.DBFor(ctx).QueryRowContext(ctx, sqlText, b.args...).Scan(&o.EligibleCount, &o.EnrolledCount); err != nil {
		return o, err
	}
	o.NotChosenCount = o.EligibleCount - o.EnrolledCount
	o.EnrolledPct = pct(o.EnrolledCount, o.EligibleCount)
	b2 := &qb{}
	b2.and("d.tenant_id = %s", tenant)
	b2.where = append(b2.where, "d.deleted_at IS NULL")
	if w.EntityID != nil {
		b2.and("e.entity_id = %s", *w.EntityID)
	}
	b2.scope(sc, "e.user_id", "e.entity_id")
	var total, verified int
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE d.document_status='verified') FROM benefit_dependants d
		JOIN employees e ON e.tenant_id=d.tenant_id AND e.id=d.employee_id WHERE `+b2.sql(), b2.args...).Scan(&total, &verified)
	o.DependantsVerifiedPct = pct(verified, total)
	return o, err
}

// AdminOpenEnrolment handles GET /admin/benefits/open-enrolment. It returns the window that is open now, else
// the latest active window, else null.
func AdminOpenEnrolment(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	now := today()
	w, err := scanWindow(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+winCols+` FROM benefit_open_enrolments w WHERE w.tenant_id=$1 AND w.status='active' AND w.closes_on >= $2::date
		ORDER BY (w.opens_on <= $2::date) DESC, w.opens_on, w.id LIMIT 1`, p.TenantID, fmtDate(now)))
	if err == sql.ErrNoRows {
		return core.OK(ctx, nil)
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out, err := windowMetrics(ctx, p.TenantID, sc, p.UserID, w, now)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

type openCreate struct {
	Name          string  `json:"name" validate:"required,notblank,max=120"`
	OpensOn       string  `json:"opens_on" validate:"required"`
	ClosesOn      string  `json:"closes_on" validate:"required"`
	EffectiveDate string  `json:"effective_date" validate:"omitempty"`
	EntityID      *string `json:"entity_id" validate:"omitempty,uuid"`
}

// AdminOpenEnrolmentCreate handles POST /admin/benefits/open-enrolment.
func AdminOpenEnrolmentCreate(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req openCreate
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	opens, e1 := parseDate(req.OpensOn)
	closes, e2 := parseDate(req.ClosesOn)
	if e1 != nil {
		return core.Fail(ctx, valErr("opens_on", "must be a date (YYYY-MM-DD)"))
	}
	if e2 != nil {
		return core.Fail(ctx, valErr("closes_on", "must be a date (YYYY-MM-DD)"))
	}
	if closes.Before(opens) {
		return core.Fail(ctx, valErr("closes_on", "Closing date must be after the opening date"))
	}
	if closes.Before(today()) {
		return core.Fail(ctx, valErr("closes_on", "Closing date is in the past"))
	}
	if closes.Sub(opens) > 120*24*time.Hour {
		return core.Fail(ctx, valErr("closes_on", "A window cannot run longer than 120 days"))
	}
	eff := firstOfNextMonth(closes)
	if req.EffectiveDate != "" {
		d, err := parseDate(req.EffectiveDate)
		if err != nil {
			return core.Fail(ctx, valErr("effective_date", "must be a date (YYYY-MM-DD)"))
		}
		if !d.After(closes) {
			return core.Fail(ctx, valErr("effective_date", "Must be after the closing date"))
		}
		eff = d
	}
	var entity *uuid.UUID
	if req.EntityID != nil && *req.EntityID != "" {
		id, _ := uuid.Parse(*req.EntityID)
		if !sc.Allows(p.UserID, entityPtr(id), false) {
			return core.Fail(ctx, valErr("entity_id", "Unknown entity"))
		}
		entity = &id
	} else if sc.Kind != core.ScopeGroup {
		return core.Fail(ctx, valErr("entity_id", "Choose an entity"))
	}
	db := core.DBFor(ctx)
	if _, err := db.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, 0))`, "benefits-window:"+p.TenantID.String()); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var clash bool
	err = db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM benefit_open_enrolments w WHERE w.tenant_id=$1 AND w.status='active' AND w.opens_on <= $3::date AND w.closes_on >= $2::date
		AND (w.entity_id IS NULL OR $4::uuid IS NULL OR w.entity_id = $4::uuid))`, p.TenantID, fmtDate(opens), fmtDate(closes), entity).Scan(&clash)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if clash {
		return core.Fail(ctx, core.ErrConflict("Another open enrolment overlaps these dates"))
	}
	var id uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO benefit_open_enrolments (tenant_id, name, opens_on, closes_on, effective_date, entity_id, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		p.TenantID, req.Name, fmtDate(opens), fmtDate(closes), fmtDate(eff), entity, p.UserID).Scan(&id)
	if core.IsFKViolation(err) {
		return core.Fail(ctx, valErr("entity_id", "Unknown entity"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.open_enrolment.create", ObjectType: "benefit_open_enrolment", ObjectID: id.String(), EntityID: entity,
		After: map[string]any{"name": req.Name, "opens_on": fmtDate(opens), "closes_on": fmtDate(closes), "effective_date": fmtDate(eff)}})
	w := &window{ID: id, Name: req.Name, Opens: opens, Closes: closes, Effective: eff, EntityID: entity, Status: "active"}
	out, err := windowMetrics(ctx, p.TenantID, sc, p.UserID, w, today())
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.Created(ctx, out)
}

// AdminOpenEnrolmentClose handles POST /admin/benefits/open-enrolment/{id}/close.
func AdminOpenEnrolmentClose(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, ok := parseUUID(ctx.Request().Route("id"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Open enrolment"))
	}
	db := core.DBFor(ctx)
	w, err := scanWindow(db.QueryRowContext(ctx, `SELECT `+winCols+` FROM benefit_open_enrolments w WHERE w.tenant_id=$1 AND w.id=$2 FOR UPDATE`, p.TenantID, id))
	if err == sql.ErrNoRows || (err == nil && !sc.Allows(p.UserID, w.EntityID, false)) {
		return core.Fail(ctx, core.ErrNotFound("Open enrolment"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if w.Status == "closed" {
		return core.Fail(ctx, core.ErrConflict("This open enrolment is already closed"))
	}
	if _, err := db.ExecContext(ctx, `UPDATE benefit_open_enrolments SET status='closed', closed_at=now() WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "benefits.open_enrolment.close", ObjectType: "benefit_open_enrolment", ObjectID: id.String(), EntityID: w.EntityID})
	w.Status = "closed"
	out, err := windowMetrics(ctx, p.TenantID, sc, p.UserID, w, today())
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// ---------------------------------------------------------------------------------------------- premiums

type premiumRow struct {
	PlanID        string  `json:"plan_id"`
	PlanName      string  `json:"plan_name"`
	Category      string  `json:"category"`
	ProviderName  *string `json:"provider_name"`
	EnrolledCount int     `json:"enrolled_count"`
	EmployeeTotal int64   `json:"employee_total_minor"`
	EmployerTotal int64   `json:"employer_total_minor"`
	Total         int64   `json:"total_minor"`
	Currency      string  `json:"currency"`
}

type currencyTotal struct {
	Currency string `json:"currency"`
	Employee int64  `json:"employee_minor"`
	Employer int64  `json:"employer_minor"`
	Total    int64  `json:"total_minor"`
	Enrolled int    `json:"enrolled_count"`
}

type premiumSummary struct {
	Period     string          `json:"period"`
	Currency   *string         `json:"currency"`
	Employee   int64           `json:"employee_minor"`
	Employer   int64           `json:"employer_minor"`
	Total      int64           `json:"total_minor"`
	ByCurrency []currencyTotal `json:"by_currency"`
}

// monthEnd returns the last day of a YYYY-MM period.
func monthEnd(period string) (time.Time, error) {
	t, err := time.Parse("2006-01", period)
	if err != nil {
		return t, err
	}
	return t.AddDate(0, 1, -1), nil
}

// liveOn is the payroll rule: an enrolment is charged for a month when it is in force on the last day of it.
const liveOn = `en.effective_date <= %s::date AND (en.end_date IS NULL OR en.end_date >= %s::date)`

// AdminPremiums handles GET /admin/benefits/premiums?month=YYYY-MM&entity_id=&plan_id=.
func AdminPremiums(ctx contractshttp.Context) contractshttp.Response {
	p, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	period := ctx.Request().Query("month")
	if period == "" {
		period = today().Format("2006-01")
	}
	if !monthRe.MatchString(period) {
		return core.Fail(ctx, valErr("month", "must be YYYY-MM"))
	}
	end, _ := monthEnd(period)
	b := &qb{}
	endArg := b.arg(fmtDate(end))
	b.and("en.tenant_id = %s", p.TenantID)
	b.where = append(b.where, "en.effective_date <= "+endArg+"::date AND (en.end_date IS NULL OR en.end_date >= "+endArg+"::date)")
	b.scope(sc, "e.user_id", "en.entity_id")
	if v := ctx.Request().Query("entity_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("entity_id", "must be a valid UUID"))
		}
		b.and("en.entity_id = %s", id)
	}
	if v := ctx.Request().Query("plan_id"); v != "" {
		id, ok := parseUUID(v)
		if !ok {
			return core.Fail(ctx, valErr("plan_id", "must be a valid UUID"))
		}
		b.and("en.plan_id = %s", id)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT p.id, p.name, p.category, pr.name, en.currency, count(*), sum(en.employee_premium_minor)::bigint, sum(en.employer_premium_minor)::bigint
		FROM benefit_enrolments en JOIN employees e ON e.tenant_id=en.tenant_id AND e.id=en.employee_id JOIN benefit_plans p ON p.tenant_id=en.tenant_id AND p.id=en.plan_id
		LEFT JOIN benefit_providers pr ON pr.tenant_id=p.tenant_id AND pr.id=p.provider_id WHERE `+b.sql()+`
		GROUP BY p.id, p.name, p.category, pr.name, en.currency ORDER BY en.currency, p.category, lower(p.name), p.id`, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	data := []premiumRow{}
	sum := premiumSummary{Period: period, ByCurrency: []currencyTotal{}}
	idx := map[string]int{}
	for rows.Next() {
		var r premiumRow
		if err := rows.Scan(&r.PlanID, &r.PlanName, &r.Category, &r.ProviderName, &r.Currency, &r.EnrolledCount, &r.EmployeeTotal, &r.EmployerTotal); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		r.Total = r.EmployeeTotal + r.EmployerTotal
		data = append(data, r)
		i, ok := idx[r.Currency]
		if !ok {
			i = len(sum.ByCurrency)
			idx[r.Currency] = i
			sum.ByCurrency = append(sum.ByCurrency, currencyTotal{Currency: r.Currency})
		}
		c := &sum.ByCurrency[i]
		c.Employee += r.EmployeeTotal
		c.Employer += r.EmployerTotal
		c.Total += r.Total
		c.Enrolled += r.EnrolledCount
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	// Top-level totals are only meaningful in one currency; with several, use by_currency.
	if len(sum.ByCurrency) == 1 {
		c := sum.ByCurrency[0]
		sum.Currency, sum.Employee, sum.Employer, sum.Total = &c.Currency, c.Employee, c.Employer, c.Total
	}
	return core.Raw(ctx, 200, map[string]any{"data": data, "summary": sum})
}
