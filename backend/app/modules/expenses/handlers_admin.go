package expenses

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

func adminSurface(ctx contractshttp.Context, perm string) (surface, error) {
	p := core.PrincipalFrom(ctx)
	sc, ok := p.ScopeFor(perm)
	if !ok {
		return surface{}, core.ErrForbidden("You do not have permission to do that")
	}
	return surface{kind: "admin", scope: sc}, nil
}

// AdminQueue handles GET /admin/expenses (the finance queue).
func AdminQueue(ctx contractshttp.Context) contractshttp.Response {
	s, err := adminSurface(ctx, "expenses:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := parseFilter(ctx, queueStatuses, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return listClaims(ctx, s, f)
}

// AdminHistory handles GET /admin/expenses/history.
func AdminHistory(ctx contractshttp.Context) contractshttp.Response {
	s, err := adminSurface(ctx, "expenses:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	f, err := parseFilter(ctx, nil, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return listClaims(ctx, s, f)
}

// AdminGet handles GET /admin/expenses/{id}.
func AdminGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeID(ctx, "id")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := adminSurface(ctx, "expenses:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := detailFor(ctx, s, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// AdminReceiptGet handles GET /admin/expenses/{id}/receipts/{rid}.
func AdminReceiptGet(ctx contractshttp.Context) contractshttp.Response {
	s, err := adminSurface(ctx, "expenses:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return receiptFile(ctx, s)
}

// AdminApprove handles POST /admin/expenses/{id}/approve (finance approval).
func AdminApprove(ctx contractshttp.Context) contractshttp.Response {
	s, err := adminSurface(ctx, "expenses:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleFinance, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return financeApprove(ctx, db, t, a, l)
	})
}

// AdminReject handles POST /admin/expenses/{id}/reject {reason}.
func AdminReject(ctx contractshttp.Context) contractshttp.Response {
	var req reasonReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := adminSurface(ctx, "expenses:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleFinance, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return rejectClaim(ctx, db, t, a, l, roleFinance, req.Reason)
	})
}

// AdminRequestInfo handles POST /admin/expenses/{id}/request-info {message}.
func AdminRequestInfo(ctx contractshttp.Context) contractshttp.Response {
	var req messageReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := adminSurface(ctx, "expenses:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	return decide(ctx, s, roleFinance, func(db core.DBTX, t uuid.UUID, a actor, l *locked) error {
		return requestInfo(ctx, db, t, a, l, roleFinance, req.Message)
	})
}

// AdminBatchPay handles POST /admin/expenses/batch-pay {ids, reference?}.
func AdminBatchPay(ctx contractshttp.Context) contractshttp.Response {
	var req batchPayReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := adminSurface(ctx, "expenses:approve")
	if err != nil {
		return core.Fail(ctx, err)
	}
	ids, err := parseUUIDs(req.IDs)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.Reference != "" {
		for _, r := range req.Reference {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.') {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"reference": "may only contain letters, digits, - _ and ."}))
			}
		}
	}
	p := core.PrincipalFrom(ctx)
	batches, err := batchPay(ctx, dbFor(ctx), p.TenantID, actorOf(ctx), s.scope, ids, req.Reference)
	if err != nil {
		return core.Fail(ctx, err)
	}
	paid := make([]uuid.UUID, 0, len(ids))
	for _, b := range batches {
		paid = append(paid, b.ClaimIDs...)
	}
	return core.OK(ctx, map[string]any{"batches": batches, "paid": paid, "paid_count": len(paid)})
}

// ---- stats ----

// AdminStats handles GET /admin/expenses/stats.
func AdminStats(ctx contractshttp.Context) contractshttp.Response {
	s, err := adminSurface(ctx, "expenses:read")
	if err != nil {
		return core.Fail(ctx, err)
	}
	r := ctx.Request()
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	bad := map[string]string{}
	now := time.Now().UTC()
	from := time.Date(now.Year(), now.Month()-11, 1, 0, 0, 0, 0, time.UTC)
	to := now
	if v := r.Query("from"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err != nil {
			bad["from"] = "must be YYYY-MM-DD"
		} else {
			from = t
		}
	}
	if v := r.Query("to"); v != "" {
		if t, err := time.Parse("2006-01-02", v); err != nil {
			bad["to"] = "must be YYYY-MM-DD"
		} else {
			to = t
		}
	}
	var entity *uuid.UUID
	if v := r.Query("entity"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			bad["entity"] = "must be an id"
		} else {
			entity = &id
		}
	}
	currency := tenantDefaultCurrency(ctx, db, tenant)
	if v := r.Query("currency"); v != "" {
		v = strings.ToUpper(v)
		if !ValidCurrency(v) {
			bad["currency"] = "is not supported"
		} else {
			currency = v
		}
	}
	if len(bad) > 0 {
		return core.Fail(ctx, core.ErrValidation(bad))
	}
	spend := `c.status IN ('submitted','manager_approved','info_requested','finance_approved','paid')`
	base := func(q *qb) string {
		w := `l.tenant_id=` + q.add(tenant) + ` AND ` + spend + ` AND l.expense_date >= ` + q.add(from.Format("2006-01-02")) + `::date AND l.expense_date <= ` + q.add(to.Format("2006-01-02")) + `::date AND ` + q.scope(s.scope, "c.employee_id", "c.entity_id")
		if entity != nil {
			w += ` AND c.entity_id=` + q.add(*entity)
		}
		return w
	}
	type catRow struct {
		Category string `json:"category"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
		Count    int    `json:"count"`
		Total    int64  `json:"total_minor"`
	}
	q := &qb{}
	rows, err := db.QueryContext(ctx, `SELECT cat.code, cat.name, c.currency, count(DISTINCT c.id), sum(l.amount_minor)
		FROM expense_claim_lines l JOIN expense_claims c ON c.tenant_id=l.tenant_id AND c.id=l.claim_id
		JOIN expense_categories cat ON cat.tenant_id=l.tenant_id AND cat.id=l.category_id
		WHERE `+base(q)+` GROUP BY cat.code, cat.name, c.currency ORDER BY sum(l.amount_minor) DESC, cat.code`, q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	byCat := []catRow{}
	for rows.Next() {
		var c catRow
		if err := rows.Scan(&c.Category, &c.Name, &c.Currency, &c.Count, &c.Total); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		byCat = append(byCat, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type monthRow struct {
		Month    string `json:"month"`
		Currency string `json:"currency"`
		Count    int    `json:"count"`
		Total    int64  `json:"total_minor"`
	}
	q = &qb{}
	mrows, err := db.QueryContext(ctx, `SELECT to_char(date_trunc('month', l.expense_date), 'YYYY-MM'), c.currency, count(DISTINCT c.id), sum(l.amount_minor)
		FROM expense_claim_lines l JOIN expense_claims c ON c.tenant_id=l.tenant_id AND c.id=l.claim_id
		WHERE `+base(q)+` GROUP BY 1, 2 ORDER BY 1, 2`, q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	byMonth := []monthRow{}
	for mrows.Next() {
		var m monthRow
		if err := mrows.Scan(&m.Month, &m.Currency, &m.Count, &m.Total); err != nil {
			mrows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		byMonth = append(byMonth, m)
	}
	mrows.Close()
	if err := mrows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	// claim level summary
	type cur struct {
		Currency            string `json:"currency"`
		PendingCount        int    `json:"pending_count"`
		PendingMinor        int64  `json:"pending_minor"`
		ApprovedUnpaidCount int    `json:"approved_unpaid_count"`
		ApprovedUnpaidMinor int64  `json:"approved_unpaid_minor"`
		PaidMonthCount      int    `json:"paid_month_count"`
		PaidMonthMinor      int64  `json:"paid_month_minor"`
	}
	q = &qb{}
	srows, err := db.QueryContext(ctx, `SELECT c.currency,
			count(*) FILTER (WHERE c.status IN ('submitted','manager_approved')),
			coalesce(sum(c.amount_minor) FILTER (WHERE c.status IN ('submitted','manager_approved')),0),
			count(*) FILTER (WHERE c.status = 'finance_approved'),
			coalesce(sum(c.amount_minor) FILTER (WHERE c.status = 'finance_approved'),0),
			count(*) FILTER (WHERE c.status = 'paid' AND c.paid_at >= date_trunc('month', now())),
			coalesce(sum(c.amount_minor) FILTER (WHERE c.status = 'paid' AND c.paid_at >= date_trunc('month', now())),0),
			count(*) FILTER (WHERE c.status IN ('submitted','manager_approved','info_requested') AND cardinality(c.flags) > 0)
		FROM expense_claims c WHERE c.tenant_id=`+q.add(tenant)+` AND `+q.scope(s.scope, "c.employee_id", "c.entity_id")+` AND c.status <> 'draft'
		GROUP BY c.currency ORDER BY c.currency`, q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	by := []cur{}
	pendingTotal, flagged, unpaidTotal := 0, 0, 0
	var primary cur
	primary.Currency = currency
	for srows.Next() {
		var c cur
		var fl int
		if err := srows.Scan(&c.Currency, &c.PendingCount, &c.PendingMinor, &c.ApprovedUnpaidCount, &c.ApprovedUnpaidMinor, &c.PaidMonthCount, &c.PaidMonthMinor, &fl); err != nil {
			srows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		by = append(by, c)
		pendingTotal += c.PendingCount
		unpaidTotal += c.ApprovedUnpaidCount
		flagged += fl
		if c.Currency == currency {
			primary = c
		}
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{
		"currency": currency, "from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"),
		"by_category": byCat, "by_month": byMonth,
		"summary": map[string]any{
			"currency": currency, "pending_count": pendingTotal, "pending_minor": primary.PendingMinor, "flagged_count": flagged,
			"approved_unpaid_count": unpaidTotal, "approved_unpaid_minor": primary.ApprovedUnpaidMinor,
			"paid_month_minor": primary.PaidMonthMinor, "paid_month_count": primary.PaidMonthCount,
		},
		"by_currency": by,
	})
}

// ---- categories ----

// AdminCategories handles GET /admin/expenses/categories.
func AdminCategories(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := dbFor(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cats, err := loadCategories(ctx, db, p.TenantID, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.PageReply(ctx, cats, core.PageInfo{Limit: len(cats), Total: core.Total(int64(len(cats)))})
}

type categoryReq struct {
	Code        string `json:"code" validate:"required,max=40"`
	Name        string `json:"name" validate:"required,notblank,max=80"`
	Description string `json:"description" validate:"max=300"`
	GLAccount   string `json:"gl_account" validate:"max=60"`
	SortOrder   int    `json:"sort_order" validate:"gte=0,lte=10000"`
}

// AdminCategoryCreate handles POST /admin/expenses/categories.
func AdminCategoryCreate(ctx contractshttp.Context) contractshttp.Response {
	var req categoryReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	req.Code = strings.ToLower(strings.TrimSpace(req.Code))
	if !categoryCodeRe.MatchString(req.Code) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"code": "must be 2-40 lower case letters, digits or underscores, starting with a letter"}))
	}
	p := core.PrincipalFrom(ctx)
	db := dbFor(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var c category
	err := db.QueryRowContext(ctx, `INSERT INTO expense_categories (tenant_id, code, name, description, gl_account, sort_order) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (tenant_id, code) DO NOTHING RETURNING id, code, name, description, gl_account, active, sort_order`,
		p.TenantID, req.Code, strings.TrimSpace(req.Name), req.Description, req.GLAccount, req.SortOrder).Scan(&c.ID, &c.Code, &c.Name, &c.Description, &c.GLAccount, &c.Active, &c.SortOrder)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrConflict("A category with that code already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.category.create", ObjectType: "expense_category", ObjectID: c.ID.String(), After: map[string]any{"code": c.Code, "name": c.Name}})
	return core.Created(ctx, c)
}

type categoryPatch struct {
	Name        *string `json:"name" validate:"omitempty,notblank,max=80"`
	Description *string `json:"description" validate:"omitempty,max=300"`
	GLAccount   *string `json:"gl_account" validate:"omitempty,max=60"`
	Active      *bool   `json:"active"`
	SortOrder   *int    `json:"sort_order" validate:"omitempty,gte=0,lte=10000"`
}

// AdminCategoryPatch handles PATCH /admin/expenses/categories/{id}.
func AdminCategoryPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := uuid.Parse(ctx.Request().Route("id"))
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Category"))
	}
	var req categoryPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	var c category
	err = dbFor(ctx).QueryRowContext(ctx, `UPDATE expense_categories SET name=coalesce($3,name), description=coalesce($4,description), gl_account=coalesce($5,gl_account),
		active=coalesce($6,active), sort_order=coalesce($7,sort_order), updated_at=now() WHERE tenant_id=$1 AND id=$2
		RETURNING id, code, name, description, gl_account, active, sort_order`, p.TenantID, id, req.Name, req.Description, req.GLAccount, req.Active, req.SortOrder).
		Scan(&c.ID, &c.Code, &c.Name, &c.Description, &c.GLAccount, &c.Active, &c.SortOrder)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Category"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.category.update", ObjectType: "expense_category", ObjectID: id.String(), After: map[string]any{"code": c.Code, "name": c.Name, "active": c.Active}})
	return core.OK(ctx, c)
}

// ---- policy ----

type limitOut struct {
	ID           uuid.UUID  `json:"id"`
	Category     *string    `json:"category"`
	CategoryName *string    `json:"category_name"`
	EntityID     *uuid.UUID `json:"entity_id"`
	GradeID      *uuid.UUID `json:"grade_id"`
	Currency     string     `json:"currency"`
	PerClaim     *int64     `json:"per_claim_minor"`
	PerMonth     *int64     `json:"per_month_minor"`
	ReceiptAbove *int64     `json:"receipt_required_above_minor"`
}

func policyView(ctx context.Context, db core.DBTX, tenant uuid.UUID, currency string, all bool) (map[string]any, error) {
	st, err := loadSettings(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	q := `SELECT r.id, cat.code, cat.name, r.entity_id, r.grade_id, r.currency, r.per_claim_minor, r.per_month_minor, r.receipt_required_above_minor
		FROM expense_policy_rules r LEFT JOIN expense_categories cat ON cat.tenant_id=r.tenant_id AND cat.id=r.category_id WHERE r.tenant_id=$1`
	args := []any{tenant}
	if !all {
		q += ` AND r.currency=$2`
		args = append(args, currency)
	}
	q += ` ORDER BY r.currency, cat.sort_order NULLS FIRST, cat.code NULLS FIRST, r.entity_id NULLS FIRST, r.grade_id NULLS FIRST, r.id`
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	limits := []limitOut{}
	var general *int64
	for rows.Next() {
		var l limitOut
		var code, name sql.NullString
		var ent, gr uuid.NullUUID
		var pc, pm, ra sql.NullInt64
		if err := rows.Scan(&l.ID, &code, &name, &ent, &gr, &l.Currency, &pc, &pm, &ra); err != nil {
			return nil, err
		}
		if code.Valid {
			l.Category, l.CategoryName = &code.String, &name.String
		}
		if ent.Valid {
			v := ent.UUID
			l.EntityID = &v
		}
		if gr.Valid {
			v := gr.UUID
			l.GradeID = &v
		}
		if pc.Valid {
			l.PerClaim = &pc.Int64
		}
		if pm.Valid {
			l.PerMonth = &pm.Int64
		}
		if ra.Valid {
			l.ReceiptAbove = &ra.Int64
		}
		if l.Category == nil && l.EntityID == nil && l.GradeID == nil && l.Currency == currency && l.ReceiptAbove != nil {
			general = l.ReceiptAbove
		}
		limits = append(limits, l)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"currency": currency, "receipt_required_above_minor": general, "submission_window_days": st.WindowDays, "submit_within_days": st.WindowDays,
		"allow_finance_override": st.AllowFinanceOverride, "distinct_approvers": st.DistinctApprovers, "finance_skip_below": st.FinanceSkipBelow, "limits": limits,
	}, nil
}

// AdminPolicyGet handles GET /admin/expenses/policy.
func AdminPolicyGet(ctx contractshttp.Context) contractshttp.Response {
	p := core.PrincipalFrom(ctx)
	db := dbFor(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	currency := tenantDefaultCurrency(ctx, db, p.TenantID)
	all := false
	if v := strings.ToUpper(ctx.Request().Query("currency")); v != "" {
		if v == "ALL" {
			all = true
		} else if !ValidCurrency(v) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"currency": "is not supported"}))
		} else {
			currency = v
		}
	}
	out, err := policyView(ctx, db, p.TenantID, currency, all)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

// optInt is a JSON field that distinguishes "absent" from null (clear) and a number.
type optInt struct {
	Set bool
	Val *int64
}

func (o *optInt) UnmarshalJSON(b []byte) error {
	o.Set = true
	if string(b) == "null" {
		o.Val = nil
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	o.Val = &v
	return nil
}

type limitReq struct {
	Category     string     `json:"category" validate:"omitempty,max=40"`
	EntityID     *uuid.UUID `json:"entity_id"`
	GradeID      *uuid.UUID `json:"grade_id"`
	Currency     string     `json:"currency" validate:"omitempty,len=3"`
	PerClaim     optInt     `json:"per_claim_minor"`
	PerMonth     optInt     `json:"per_month_minor"`
	ReceiptAbove optInt     `json:"receipt_required_above_minor"`
}

type policyPatch struct {
	Currency             string           `json:"currency" validate:"omitempty,len=3"`
	ReceiptAbove         optInt           `json:"receipt_required_above_minor"`
	WindowDays           *int             `json:"submission_window_days" validate:"omitempty,gte=0,lte=3650"`
	SubmitWithinDays     *int             `json:"submit_within_days" validate:"omitempty,gte=0,lte=3650"`
	AllowFinanceOverride *bool            `json:"allow_finance_override"`
	DistinctApprovers    *bool            `json:"distinct_approvers"`
	FinanceSkipBelow     map[string]int64 `json:"finance_skip_below"`
	Limits               []limitReq       `json:"limits" validate:"omitempty,max=200,dive"`
}

// AdminPolicyPatch handles PATCH /admin/expenses/policy (upserts rules; null clears a value).
func AdminPolicyPatch(ctx contractshttp.Context) contractshttp.Response {
	var req policyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	p := core.PrincipalFrom(ctx)
	db := dbFor(ctx)
	if err := ensureDefaults(ctx, db, p.TenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	errs := map[string]string{}
	currency := strings.ToUpper(req.Currency)
	if currency == "" {
		currency = tenantDefaultCurrency(ctx, db, p.TenantID)
	}
	if !ValidCurrency(currency) {
		errs["currency"] = "is not supported"
	}
	nonNeg := func(field string, o optInt) {
		if o.Set && o.Val != nil && (*o.Val < 0 || *o.Val > maxAmountMinor) {
			errs[field] = "must be zero or more"
		}
	}
	nonNeg("receipt_required_above_minor", req.ReceiptAbove)
	for k, v := range req.FinanceSkipBelow {
		if !ValidCurrency(k) || v < 0 || v > maxAmountMinor {
			errs["finance_skip_below"] = "must map supported currencies to non-negative amounts"
		}
	}
	cats, err := loadCategories(ctx, db, p.TenantID, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	byCode, _ := categoryIndex(cats)
	type up struct {
		cat        *uuid.UUID
		ent, gr    *uuid.UUID
		cur        string
		pc, pm, ra optInt
	}
	var ups []up
	if req.ReceiptAbove.Set {
		ups = append(ups, up{cur: currency, ra: req.ReceiptAbove})
	}
	for i, l := range req.Limits {
		f := func(k string) string { return "limits." + itoa(i) + "." + k }
		u := up{ent: l.EntityID, gr: l.GradeID, cur: currency, pc: l.PerClaim, pm: l.PerMonth, ra: l.ReceiptAbove}
		if l.Currency != "" {
			u.cur = strings.ToUpper(l.Currency)
			if !ValidCurrency(u.cur) {
				errs[f("currency")] = "is not supported"
			}
		}
		if l.Category != "" {
			c, ok := byCode[l.Category]
			if !ok {
				errs[f("category")] = "is not a known category"
			} else {
				id := c.ID
				u.cat = &id
			}
		}
		nonNeg(f("per_claim_minor"), l.PerClaim)
		nonNeg(f("per_month_minor"), l.PerMonth)
		nonNeg(f("receipt_required_above_minor"), l.ReceiptAbove)
		if !l.PerClaim.Set && !l.PerMonth.Set && !l.ReceiptAbove.Set {
			errs[f("per_claim_minor")] = "set at least one limit"
		}
		ups = append(ups, u)
	}
	if len(errs) > 0 {
		return core.Fail(ctx, core.ErrValidation(errs))
	}
	zero := uuid.Nil
	for _, u := range ups {
		// load the current rule (if any) to merge unspecified attributes
		var id uuid.UUID
		var pc, pm, ra sql.NullInt64
		cat, ent, gr := zero, zero, zero
		if u.cat != nil {
			cat = *u.cat
		}
		if u.ent != nil {
			ent = *u.ent
		}
		if u.gr != nil {
			gr = *u.gr
		}
		err := db.QueryRowContext(ctx, `SELECT id, per_claim_minor, per_month_minor, receipt_required_above_minor FROM expense_policy_rules
			WHERE tenant_id=$1 AND coalesce(category_id,$2)=$2::uuid AND coalesce(entity_id,$3)=$3::uuid AND coalesce(grade_id,$4)=$4::uuid AND currency=$5 FOR UPDATE`,
			p.TenantID, cat, ent, gr, u.cur).Scan(&id, &pc, &pm, &ra)
		exists := err == nil
		if err != nil && err != sql.ErrNoRows {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		merge := func(cur sql.NullInt64, o optInt) any {
			if o.Set {
				if o.Val == nil {
					return nil
				}
				return *o.Val
			}
			if cur.Valid {
				return cur.Int64
			}
			return nil
		}
		npc, npm, nra := merge(pc, u.pc), merge(pm, u.pm), merge(ra, u.ra)
		if npc == nil && npm == nil && nra == nil {
			if exists {
				if _, err := db.ExecContext(ctx, `DELETE FROM expense_policy_rules WHERE tenant_id=$1 AND id=$2`, p.TenantID, id); err != nil {
					return core.Fail(ctx, core.ErrInternal(err))
				}
			}
			continue
		}
		if exists {
			_, err = db.ExecContext(ctx, `UPDATE expense_policy_rules SET per_claim_minor=$3, per_month_minor=$4, receipt_required_above_minor=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
				p.TenantID, id, npc, npm, nra)
		} else {
			_, err = db.ExecContext(ctx, `INSERT INTO expense_policy_rules (tenant_id, category_id, entity_id, grade_id, currency, per_claim_minor, per_month_minor, receipt_required_above_minor)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`, p.TenantID, u.cat, u.ent, u.gr, u.cur, npc, npm, nra)
		}
		if err != nil {
			if core.IsFKViolation(err) {
				return core.Fail(ctx, core.ErrValidation(map[string]string{"limits": "refers to an unknown entity or grade"}))
			}
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	days := req.WindowDays
	if req.SubmitWithinDays != nil {
		days = req.SubmitWithinDays
	}
	var skip any
	if req.FinanceSkipBelow != nil {
		b, _ := json.Marshal(req.FinanceSkipBelow)
		skip = string(b)
	}
	if _, err := db.ExecContext(ctx, `UPDATE expense_settings SET submission_window_days=coalesce($2,submission_window_days), allow_finance_override=coalesce($3,allow_finance_override),
		distinct_approvers=coalesce($4,distinct_approvers), finance_skip_below=coalesce($5::jsonb,finance_skip_below), updated_by=$6, updated_at=now() WHERE tenant_id=$1`,
		p.TenantID, days, req.AllowFinanceOverride, req.DistinctApprovers, skip, p.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "expenses.policy.update", ObjectType: "expense_policy", ObjectID: p.TenantID.String(),
		After: map[string]any{"currency": currency, "rules_changed": len(ups), "submission_window_days": days, "allow_finance_override": req.AllowFinanceOverride, "distinct_approvers": req.DistinctApprovers}})
	out, err := policyView(ctx, db, p.TenantID, currency, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}
