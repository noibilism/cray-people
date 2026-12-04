package expenses

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type qb struct{ args []any }

func (q *qb) add(v any) string {
	q.args = append(q.args, v)
	return "$" + strconv.Itoa(len(q.args))
}

func (q *qb) scope(s core.Scope, userCol, entityCol string) string {
	frag, a := s.SQL(userCol, entityCol, len(q.args)+1)
	q.args = append(q.args, a...)
	return frag
}

// surface says who is looking and therefore which claims are visible.
type surface struct {
	kind  string // me | team | admin
	emp   *empRef
	scope core.Scope
}

func (s surface) cond(q *qb) string {
	switch s.kind {
	case "me":
		return "c.employee_id = " + q.add(s.emp.ID)
	case "team":
		return "e.manager_id = " + q.add(s.emp.ID) + " AND c.status <> 'draft'"
	case "admin":
		return q.scope(s.scope, "e.user_id", "c.entity_id") + " AND c.status <> 'draft'"
	}
	return "FALSE"
}

const claimCols = `c.id, c.claim_number, c.employee_id, e.first_name || ' ' || e.last_name, coalesce(d.name,''), c.entity_id, en.name,
	cat.code, cat.name, c.merchant, c.description, c.amount_minor, c.currency, c.expense_date, c.status, array_to_string(c.flags, ','),
	c.policy_message, c.receipts_count, c.submitted_at, c.paid_at, c.created_at, c.info_message, c.reject_reason, coalesce(c.payout_ref,''), coalesce(dp.path,'')`

const claimFrom = ` FROM expense_claims c
	JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id
	JOIN entities en ON en.tenant_id=c.tenant_id AND en.id=c.entity_id
	JOIN expense_categories cat ON cat.tenant_id=c.tenant_id AND cat.id=c.category_id
	LEFT JOIN departments d ON d.tenant_id=c.tenant_id AND d.id=e.department_id
	LEFT JOIN department_paths dp ON dp.tenant_id=c.tenant_id AND dp.id=e.department_id`

func scanClaim(row interface{ Scan(...any) error }) (claimOut, error) {
	var c claimOut
	var flags string
	var date time.Time
	var submitted, paid sql.NullTime
	err := row.Scan(&c.ID, &c.ClaimNumber, &c.EmployeeID, &c.EmployeeName, &c.Department, &c.EntityID, &c.EntityName,
		&c.Category, &c.CategoryName, &c.Merchant, &c.Description, &c.AmountMinor, &c.Currency, &date, &c.Status, &flags,
		&c.PolicyMessage, &c.ReceiptsCount, &submitted, &paid, &c.CreatedAt, &c.InfoMessage, &c.RejectReason, &c.PayoutRef, &c.DepartmentPath)
	if err != nil {
		return c, err
	}
	c.Date = date.Format("2006-01-02")
	c.Flags = splitFlags(flags)
	if submitted.Valid {
		t := submitted.Time
		c.SubmittedAt = &t
	}
	if paid.Valid {
		t := paid.Time
		c.PaidAt = &t
	}
	return c, nil
}

// listFilter is the set of optional list filters (all values bound as parameters).
type listFilter struct {
	Statuses []string
	EntityID *uuid.UUID
	// DepartmentID filters on the department the claim was filed under; ExactDept (include_descendants=false) turns off
	// the default roll-up to sub departments.
	DepartmentID *uuid.UUID
	ExactDept    bool
	Category     string
	EmployeeID   *uuid.UUID
	Flag         string
	Q            string
	Currency     string
	From, To     string
	MinMinor     *int64
	MaxMinor     *int64
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

func (f listFilter) apply(q *qb, sb *strings.Builder) {
	if len(f.Statuses) > 0 {
		sb.WriteString(" AND c.status = ANY(" + q.add("{"+strings.Join(f.Statuses, ",")+"}") + "::text[])")
	}
	if f.EntityID != nil {
		sb.WriteString(" AND c.entity_id = " + q.add(*f.EntityID))
	}
	if f.DepartmentID != nil {
		sb.WriteString(" AND " + core.DeptFilterSQL("c.department_id", q.add(*f.DepartmentID), !f.ExactDept))
	}
	if f.Category != "" {
		sb.WriteString(" AND cat.code = " + q.add(f.Category))
	}
	if f.EmployeeID != nil {
		sb.WriteString(" AND c.employee_id = " + q.add(*f.EmployeeID))
	}
	if f.Flag != "" {
		flags := f.Flag
		if f.Flag == FlagDuplicate {
			flags = FlagDuplicate + "," + FlagDuplicateReceipt
		}
		sb.WriteString(" AND c.flags && string_to_array(" + q.add(flags) + ", ',')")
	}
	if f.Currency != "" {
		sb.WriteString(" AND c.currency = " + q.add(f.Currency))
	}
	if f.From != "" {
		sb.WriteString(" AND c.expense_date >= " + q.add(f.From) + "::date")
	}
	if f.To != "" {
		sb.WriteString(" AND c.expense_date <= " + q.add(f.To) + "::date")
	}
	if f.MinMinor != nil {
		sb.WriteString(" AND c.amount_minor >= " + q.add(*f.MinMinor))
	}
	if f.MaxMinor != nil {
		sb.WriteString(" AND c.amount_minor <= " + q.add(*f.MaxMinor))
	}
	if f.Q != "" {
		p := q.add("%" + escapeLike(strings.ToLower(f.Q)) + "%")
		sb.WriteString(" AND (lower(c.description) LIKE " + p + " OR lower(c.merchant) LIKE " + p + " OR lower(c.claim_number) LIKE " + p +
			" OR lower(e.first_name || ' ' || e.last_name) LIKE " + p + ")")
	}
}

// parseFilter reads and validates the common list query parameters.
func parseFilter(ctx contractshttp.Context, defaultStatuses []string, allowDraft bool) (listFilter, error) {
	var f listFilter
	r := ctx.Request()
	bad := map[string]string{}
	if s := r.Query("status"); s != "" {
		if s != "all" {
			for _, st := range strings.Split(s, ",") {
				st = strings.TrimSpace(st)
				if !validStatus(st) || (st == StDraft && !allowDraft) {
					bad["status"] = "is not a valid status"
					break
				}
				f.Statuses = append(f.Statuses, st)
			}
		}
	} else {
		f.Statuses = defaultStatuses
	}
	if s := r.Query("entity"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			bad["entity"] = "must be an id"
		} else {
			f.EntityID = &id
		}
	}
	if s := r.Query("department"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			bad["department"] = "must be an id"
		} else {
			f.DepartmentID = &id
		}
	}
	if incl, err := core.IncludeDescendants(ctx); err != nil {
		bad["include_descendants"] = "must be true or false"
	} else {
		f.ExactDept = !incl
	}
	if s := r.Query("employee_id"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			bad["employee_id"] = "must be an id"
		} else {
			f.EmployeeID = &id
		}
	}
	if s := r.Query("flag"); s != "" {
		if !allFlags[s] {
			bad["flag"] = "is not a known flag"
		} else {
			f.Flag = s
		}
	}
	if s := r.Query("category"); s != "" {
		if len(s) > 40 {
			bad["category"] = "is too long"
		}
		f.Category = s
	}
	if s := r.Query("currency"); s != "" {
		s = strings.ToUpper(s)
		if !ValidCurrency(s) {
			bad["currency"] = "is not supported"
		}
		f.Currency = s
	}
	for _, k := range []string{"from", "to"} {
		if s := r.Query(k); s != "" {
			if _, err := time.Parse("2006-01-02", s); err != nil {
				bad[k] = "must be YYYY-MM-DD"
			} else if k == "from" {
				f.From = s
			} else {
				f.To = s
			}
		}
	}
	for _, k := range []string{"min_minor", "max_minor"} {
		if s := r.Query(k); s != "" {
			n, err := strconv.ParseInt(s, 10, 64)
			if err != nil || n < 0 {
				bad[k] = "must be a non-negative integer"
			} else if k == "min_minor" {
				f.MinMinor = &n
			} else {
				f.MaxMinor = &n
			}
		}
	}
	if s := r.Query("q"); s != "" {
		if len(s) > 100 {
			bad["q"] = "is too long"
		}
		f.Q = s
	}
	if len(bad) > 0 {
		return f, core.ErrValidation(bad)
	}
	return f, nil
}

// listClaims runs one keyset paginated, joined query (no per claim queries).
func listClaims(ctx contractshttp.Context, s surface, f listFilter) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	q := &qb{}
	var sb strings.Builder
	sb.WriteString(`SELECT ` + claimCols + claimFrom + ` WHERE c.tenant_id = ` + q.add(tenant) + ` AND ` + s.cond(q))
	f.apply(q, &sb)
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		sb.WriteString(" AND (c.created_at, c.id) < (" + q.add(ts) + ", " + q.add(id) + ")")
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	sb.WriteString(" ORDER BY c.created_at DESC, c.id DESC LIMIT " + q.add(pq.Limit+1))
	rows, err := dbFor(ctx).QueryContext(ctx, sb.String(), q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []claimOut{}
	for rows.Next() {
		c, err := scanClaim(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// loadVisible loads one claim the surface may see (404 semantics: ok=false).
func loadVisible(ctx context.Context, db core.DBTX, tenant uuid.UUID, s surface, id uuid.UUID) (claimOut, bool, error) {
	q := &qb{}
	sqlText := `SELECT ` + claimCols + claimFrom + ` WHERE c.tenant_id = ` + q.add(tenant) + ` AND c.id = ` + q.add(id) + ` AND ` + s.cond(q)
	c, err := scanClaim(db.QueryRowContext(ctx, sqlText, q.args...))
	if err == sql.ErrNoRows {
		return c, false, nil
	}
	return c, err == nil, err
}

// receiptURL is the API-relative download path for the surface.
func receiptURL(s surface, claimID, receiptID uuid.UUID) string {
	prefix := "/me/expenses/"
	switch s.kind {
	case "team":
		prefix = "/team/expenses/"
	case "admin":
		prefix = "/admin/expenses/"
	}
	return fmt.Sprintf("%s%s/receipts/%s", prefix, claimID, receiptID)
}

// loadDetail enriches a visible claim with lines, receipts and history.
func loadDetail(ctx context.Context, db core.DBTX, tenant uuid.UUID, s surface, base claimOut) (*claimDetail, error) {
	d := &claimDetail{claimOut: base, Lines: []lineOut{}, Receipts: []receiptOut{}, History: []historyOut{}}
	rows, err := db.QueryContext(ctx, `SELECT l.id, cat.code, cat.name, l.description, l.merchant, l.expense_date, l.amount_minor, l.currency
		FROM expense_claim_lines l JOIN expense_categories cat ON cat.tenant_id=l.tenant_id AND cat.id=l.category_id
		WHERE l.tenant_id=$1 AND l.claim_id=$2 ORDER BY l.position`, tenant, base.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l lineOut
		var dt time.Time
		if err := rows.Scan(&l.ID, &l.Category, &l.CategoryName, &l.Description, &l.Merchant, &dt, &l.AmountMinor, &l.Currency); err != nil {
			rows.Close()
			return nil, err
		}
		l.Date = dt.Format("2006-01-02")
		d.Lines = append(d.Lines, l)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rrows, err := db.QueryContext(ctx, `SELECT id, line_id, content_type, size_bytes, created_at FROM expense_receipts WHERE tenant_id=$1 AND claim_id=$2 ORDER BY created_at, id`, tenant, base.ID)
	if err != nil {
		return nil, err
	}
	for rrows.Next() {
		var r receiptOut
		var ln uuid.NullUUID
		if err := rrows.Scan(&r.ID, &ln, &r.ContentType, &r.SizeBytes, &r.UploadedAt); err != nil {
			rrows.Close()
			return nil, err
		}
		if ln.Valid {
			v := ln.UUID
			r.LineID = &v
		}
		r.URL = receiptURL(s, base.ID, r.ID)
		d.Receipts = append(d.Receipts, r)
	}
	rrows.Close()
	if err := rrows.Err(); err != nil {
		return nil, err
	}
	hrows, err := db.QueryContext(ctx, `SELECT action, coalesce(from_status,''), coalesce(to_status,''), created_at, actor_name, note
		FROM expense_history WHERE tenant_id=$1 AND claim_id=$2 ORDER BY created_at, id`, tenant, base.ID)
	if err != nil {
		return nil, err
	}
	for hrows.Next() {
		var h historyOut
		if err := hrows.Scan(&h.Action, &h.FromStatus, &h.ToStatus, &h.At, &h.By, &h.Note); err != nil {
			hrows.Close()
			return nil, err
		}
		d.History = append(d.History, h)
	}
	hrows.Close()
	if err := hrows.Err(); err != nil {
		return nil, err
	}
	var ma, fa sql.NullTime
	var details []byte
	if err := db.QueryRowContext(ctx, `SELECT manager_approved_at, finance_approved_at, flag_details FROM expense_claims WHERE tenant_id=$1 AND id=$2`, tenant, base.ID).Scan(&ma, &fa, &details); err != nil {
		return nil, err
	}
	if ma.Valid {
		t := ma.Time
		d.ManagerApprovedAt = &t
	}
	if fa.Valid {
		t := fa.Time
		d.FinanceApprovedAt = &t
	}
	if s.kind == "admin" || s.kind == "team" {
		m := map[string]any{}
		if len(details) > 0 {
			_ = jsonUnmarshal(details, &m)
		}
		d.FlagDetails = m
	}
	d.CanEdit = s.kind == "me" && (base.Status == StDraft || base.Status == StInfoRequested)
	return d, nil
}
