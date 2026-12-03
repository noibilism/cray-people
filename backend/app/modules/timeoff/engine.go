package timeoff

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// valErr is a 422 whose message is shown to the person as the form error.
func valErr(field, msg string) *core.AppError {
	e := core.ErrValidation(map[string]string{field: msg})
	e.Message = msg
	return e
}

// ---------------------------------------------------------------------------------------------- provisioning

// provisionType writes the grants, accruals and carry-over a (employee, type) needs up to leave year upTo.
// It is idempotent (ref_key) and must run inside the employee lock when it follows a balance check.
func provisionType(ctx context.Context, db core.DBTX, tenant uuid.UUID, emp *empRow, pol *policy, upTo int, asOf time.Time) error {
	if pol == nil || pol.Accrual == "none" {
		return nil
	}
	first := emp.Start.Year()
	if first < upTo-2 {
		first = upTo - 2
	}
	existing := map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT ref_key FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND leave_type_id=$3 AND period_year BETWEEN $4 AND $5 AND ref_key IS NOT NULL`,
		tenant, emp.ID, pol.TypeID, first-1, upTo)
	if err != nil {
		return err
	}
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return err
		}
		existing[k] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for y := first; y <= upTo; y++ {
		hasPrev := emp.Start.Year() < y
		var prev Days
		carryKey := fmt.Sprintf("carry:%d:in", y)
		if hasPrev && pol.CarryMax > 0 && !existing[carryKey] {
			var n int64
			if err := db.QueryRowContext(ctx, `SELECT coalesce(`+hund("sum(days)")+`,0) FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND leave_type_id=$3 AND period_year=$4 AND entry_type <> 'carry_out'`,
				tenant, emp.ID, pol.TypeID, y-1).Scan(&n); err != nil {
				return err
			}
			prev = Days(n)
		}
		for _, e := range planYear(*pol, emp.Start, y, asOf, prev, hasPrev) {
			if existing[e.RefKey] {
				continue
			}
			if _, err := insertEntry(ctx, db, tenant, emp.ID, pol.TypeID, e, nil, nil); err != nil {
				return err
			}
			existing[e.RefKey] = true
		}
	}
	return expireCarry(ctx, db, tenant, emp.ID, pol.TypeID, asOf)
}

// expireCarry removes the unused part of carry-overs whose expiry date has passed.
func expireCarry(ctx context.Context, db core.DBTX, tenant, emp, typeID uuid.UUID, asOf time.Time) error {
	type due struct {
		year  int
		carry Days
		exp   time.Time
	}
	rows, err := db.QueryContext(ctx, `SELECT c.period_year, `+hund("c.days")+`, c.expires_on FROM leave_ledger c
		WHERE c.tenant_id=$1 AND c.employee_id=$2 AND c.leave_type_id=$3 AND c.entry_type='carry_over' AND c.expires_on <= $4::date
		  AND NOT EXISTS (SELECT 1 FROM leave_ledger x WHERE x.tenant_id=c.tenant_id AND x.employee_id=c.employee_id AND x.leave_type_id=c.leave_type_id AND x.ref_key = 'exp:' || c.period_year::text)`,
		tenant, emp, typeID, fmtDate(asOf))
	if err != nil {
		return err
	}
	var dues []due
	for rows.Next() {
		var d due
		var c int64
		if err := rows.Scan(&d.year, &c, &d.exp); err != nil {
			rows.Close()
			return err
		}
		d.carry, d.exp = Days(c), day(d.exp)
		dues = append(dues, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	for _, d := range dues {
		var used int64
		if err := db.QueryRowContext(ctx, `SELECT coalesce(-`+hund("sum(days)")+`,0) FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND leave_type_id=$3 AND period_year=$4
			AND entry_type IN ('usage','reversal') AND effective_date <= $5::date`, tenant, emp, typeID, d.year, fmtDate(d.exp)).Scan(&used); err != nil {
			return err
		}
		if e := planExpiry(d.carry, d.exp, d.year, Days(used), asOf); e != nil {
			if _, err := insertEntry(ctx, db, tenant, emp, typeID, *e, nil, nil); err != nil {
				return err
			}
		}
	}
	return nil
}

// provisionEmployee brings every applicable type of one employee up to date for asOf's year. It first
// checks with a single query whether anything is missing, so repeated calls are cheap.
func provisionEmployee(ctx context.Context, db core.DBTX, tenant uuid.UUID, emp *empRow, pols []policy, asOf time.Time) error {
	year := asOf.Year()
	have := map[uuid.UUID]map[string]bool{}
	rows, err := db.QueryContext(ctx, `SELECT leave_type_id, ref_key FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND period_year=$3 AND ref_key IS NOT NULL AND (ref_key LIKE 'grant:%' OR ref_key LIKE 'acc:%' OR ref_key LIKE 'exp:%')`,
		tenant, emp.ID, year)
	if err != nil {
		return err
	}
	for rows.Next() {
		var t uuid.UUID
		var k string
		if err := rows.Scan(&t, &k); err != nil {
			rows.Close()
			return err
		}
		if have[t] == nil {
			have[t] = map[string]bool{}
		}
		have[t][k] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()
	seen := map[uuid.UUID]bool{}
	for _, p := range pols {
		if seen[p.TypeID] {
			continue
		}
		seen[p.TypeID] = true
		pol := pickPolicy(pols, p.TypeID, emp.EntityID, emp.GradeID, asOf)
		if pol == nil || pol.Accrual == "none" || emp.Start.Year() > year {
			continue
		}
		var key string
		if pol.Accrual == "upfront" {
			key = fmt.Sprintf("grant:%d", year)
		} else {
			key = fmt.Sprintf("acc:%d-%02d", year, int(asOf.Month()))
		}
		if have[pol.TypeID][key] {
			if pol.CarryExpiryMonths > 0 {
				if err := expireCarry(ctx, db, tenant, emp.ID, pol.TypeID, asOf); err != nil {
					return err
				}
			}
			continue
		}
		if err := provisionType(ctx, db, tenant, emp, pol, year, asOf); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------------------------- balances

type balanceOut struct {
	Type              string   `json:"type"`
	TypeID            string   `json:"type_id"`
	Name              string   `json:"name"`
	Color             string   `json:"color"`
	Paid              bool     `json:"paid"`
	Year              int      `json:"year"`
	Allowed           float64  `json:"allowed"`
	Accrued           float64  `json:"accrued"`
	Taken             float64  `json:"taken"`
	Scheduled         float64  `json:"scheduled"`
	Pending           float64  `json:"pending"`
	Balance           float64  `json:"balance"`
	Remaining         float64  `json:"remaining"`
	Adjustments       float64  `json:"adjustments"`
	CarryOver         float64  `json:"carry_over"`
	CarryOverExpires  *string  `json:"carry_over_expires"`
	Accrual           string   `json:"accrual"`
	EnforceBalance    bool     `json:"enforce_balance"`
	HalfDayAllowed    bool     `json:"half_day_allowed"`
	RequiresAttach    bool     `json:"requires_attachment"`
	AttachmentAfter   *float64 `json:"attachment_after_days"`
	Policy            string   `json:"policy"`
	MaxDaysPerRequest *float64 `json:"max_days_per_request"`
	Unlimited         bool     `json:"unlimited"`
}

// computeBalances derives balances for one employee and year purely from the ledger and pending requests.
func computeBalances(ctx context.Context, db core.DBTX, tenant uuid.UUID, emp *empRow, year int, asOf time.Time) ([]balanceOut, error) {
	types, err := loadTypes(ctx, db, tenant, true)
	if err != nil {
		return nil, err
	}
	pols, err := loadPolicies(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	type agg struct {
		accrual, carry, adj, out, taken, sched, carryIn int64
		exp                                             sql.NullTime
		entries                                         int64
	}
	aggs := map[uuid.UUID]*agg{}
	rows, err := db.QueryContext(ctx, `SELECT leave_type_id,
		coalesce(`+hund("sum(days) FILTER (WHERE entry_type='accrual')")+`,0),
		coalesce(`+hund("sum(days) FILTER (WHERE entry_type='carry_over')")+`,0),
		coalesce(`+hund("sum(days) FILTER (WHERE entry_type='adjustment')")+`,0),
		coalesce(`+hund("sum(days) FILTER (WHERE entry_type IN ('carry_out','expiry'))")+`,0),
		coalesce(-`+hund("sum(days) FILTER (WHERE entry_type IN ('usage','reversal') AND effective_date <= $4::date)")+`,0),
		coalesce(-`+hund("sum(days) FILTER (WHERE entry_type IN ('usage','reversal') AND effective_date > $4::date)")+`,0),
		max(expires_on) FILTER (WHERE entry_type='carry_over'), count(*)
		FROM leave_ledger WHERE tenant_id=$1 AND employee_id=$2 AND period_year=$3 GROUP BY leave_type_id`,
		tenant, emp.ID, year, fmtDate(asOf))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id uuid.UUID
		a := &agg{}
		if err := rows.Scan(&id, &a.accrual, &a.carry, &a.adj, &a.out, &a.taken, &a.sched, &a.exp, &a.entries); err != nil {
			rows.Close()
			return nil, err
		}
		aggs[id] = a
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	pend := map[uuid.UUID]int64{}
	prow, err := db.QueryContext(ctx, `SELECT r.leave_type_id, round(sum((v.value)::numeric)*100)::bigint
		FROM leave_requests r CROSS JOIN LATERAL jsonb_each_text(r.year_days) v
		WHERE r.tenant_id=$1 AND r.employee_id=$2 AND r.status='pending' AND v.key=$3 GROUP BY r.leave_type_id`, tenant, emp.ID, strconv.Itoa(year))
	if err != nil {
		return nil, err
	}
	for prow.Next() {
		var id uuid.UUID
		var n int64
		if err := prow.Scan(&id, &n); err != nil {
			prow.Close()
			return nil, err
		}
		pend[id] = n
	}
	if err := prow.Err(); err != nil {
		prow.Close()
		return nil, err
	}
	prow.Close()
	out := []balanceOut{}
	for _, t := range types {
		pol := pickPolicy(pols, t.ID, emp.EntityID, emp.GradeID, time.Date(year, 12, 31, 0, 0, 0, 0, time.UTC))
		a := aggs[t.ID]
		if pol == nil && a == nil {
			continue
		}
		if a == nil {
			a = &agg{}
		}
		allowed := Days(a.accrual + a.carry + a.adj + a.out)
		taken, sched, pending := Days(a.taken), Days(a.sched), Days(pend[t.ID])
		b := balanceOut{
			Type: t.Code, TypeID: t.ID.String(), Name: t.Name, Color: t.Color, Paid: t.Paid, Year: year,
			Allowed: allowed.Float(), Accrued: Days(a.accrual).Float(), Taken: taken.Float(), Scheduled: sched.Float(), Pending: pending.Float(),
			Balance: (allowed - taken - sched).Float(), Remaining: (allowed - taken - sched - pending).Float(),
			Adjustments: Days(a.adj).Float(), CarryOver: Days(a.carry).Float(),
			HalfDayAllowed: t.AllowHalf, RequiresAttach: t.AttachAfter != nil,
		}
		if a.exp.Valid {
			s := fmtDate(a.exp.Time)
			b.CarryOverExpires = &s
		}
		if t.AttachAfter != nil {
			f := t.AttachAfter.Float()
			b.AttachmentAfter = &f
		}
		if pol != nil && !pol.Enforce {
			// Types without a balance limit (unpaid, maternity...) show what was taken and never a deficit.
			b.Unlimited = true
			b.Allowed, b.Balance, b.Remaining = (taken + sched).Float(), 0, 0
		}
		if pol != nil {
			b.Accrual, b.EnforceBalance, b.Policy = pol.Accrual, pol.Enforce, pol.Name
			if pol.MaxPerRequest != nil {
				f := pol.MaxPerRequest.Float()
				b.MaxDaysPerRequest = &f
			}
		}
		out = append(out, b)
	}
	return out, nil
}

// ---------------------------------------------------------------------------------------------- requests

type attachmentOut struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Size int    `json:"size"`
	Type string `json:"content_type"`
}

type requestOut struct {
	ID                 string          `json:"id"`
	EmployeeID         string          `json:"employee_id"`
	EmployeeName       string          `json:"employee_name"`
	EntityID           string          `json:"entity_id,omitempty"`
	Type               string          `json:"type"`
	TypeName           string          `json:"type_name"`
	Start              string          `json:"start"`
	End                string          `json:"end"`
	Days               float64         `json:"days"`
	HalfDay            *string         `json:"half_day"`
	Reason             string          `json:"reason"`
	Status             string          `json:"status"`
	ApproverName       *string         `json:"approver_name"`
	DecisionNote       string          `json:"decision_note"`
	DecidedAt          *time.Time      `json:"decided_at"`
	DecidedAs          *string         `json:"decided_as"`
	AttachmentRequired bool            `json:"attachment_required"`
	AttachmentCount    int             `json:"attachment_count"`
	Attachments        []attachmentOut `json:"attachments"`
	Warnings           []string        `json:"warnings,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	startDate          time.Time
}

const reqCols = `r.id, r.employee_id, e.first_name, e.last_name, r.entity_id, t.code, t.name, r.start_date, r.end_date, ` + `round(r.days*100)::bigint` + `, r.half_day, r.reason, r.status,
	coalesce(du.name, nullif(trim(ap.first_name || ' ' || ap.last_name), '')), r.decision_note, r.decided_at, r.decided_as, r.attachment_required,
	(SELECT count(*) FROM leave_attachments a WHERE a.tenant_id=r.tenant_id AND a.request_id=r.id), r.created_at`

const reqFrom = ` FROM leave_requests r
	JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id
	JOIN leave_types t ON t.tenant_id=r.tenant_id AND t.id=r.leave_type_id
	LEFT JOIN employees ap ON ap.tenant_id=r.tenant_id AND ap.id=r.approver_employee_id
	LEFT JOIN users du ON du.tenant_id=r.tenant_id AND du.id=r.decided_by_user_id`

func scanRequest(r interface{ Scan(...any) error }) (*requestOut, error) {
	var o requestOut
	var fn, ln string
	var s, e time.Time
	var d int64
	var cnt int
	if err := r.Scan(&o.ID, &o.EmployeeID, &fn, &ln, &o.EntityID, &o.Type, &o.TypeName, &s, &e, &d, &o.HalfDay, &o.Reason, &o.Status,
		&o.ApproverName, &o.DecisionNote, &o.DecidedAt, &o.DecidedAs, &o.AttachmentRequired, &cnt, &o.CreatedAt); err != nil {
		return nil, err
	}
	o.EmployeeName = fn + " " + ln
	o.Start, o.End, o.startDate = fmtDate(s), fmtDate(e), day(s)
	o.Days = Days(d).Float()
	o.AttachmentCount = cnt
	o.Attachments = []attachmentOut{}
	return &o, nil
}

// requestByID reads one request (no visibility check: callers authorise first).
func requestByID(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*requestOut, error) {
	o, err := scanRequest(db.QueryRowContext(ctx, `SELECT `+reqCols+reqFrom+` WHERE r.tenant_id=$1 AND r.id=$2`, tenant, id))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := attachAttachments(ctx, db, tenant, []*requestOut{o}); err != nil {
		return nil, err
	}
	return o, nil
}

// attachAttachments loads the attachments of a page of requests with one query.
func attachAttachments(ctx context.Context, db core.DBTX, tenant uuid.UUID, items []*requestOut) error {
	var ids []string
	idx := map[string]*requestOut{}
	for _, it := range items {
		if it.AttachmentCount > 0 {
			ids = append(ids, it.ID)
			idx[it.ID] = it
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := db.QueryContext(ctx, `SELECT request_id::text, id::text, original_name, size_bytes, content_type FROM leave_attachments WHERE tenant_id=$1 AND request_id = ANY($2::uuid[]) ORDER BY created_at, id`,
		tenant, "{"+joinStr(ids)+"}")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var rid string
		var a attachmentOut
		if err := rows.Scan(&rid, &a.ID, &a.Name, &a.Size, &a.Type); err != nil {
			return err
		}
		idx[rid].Attachments = append(idx[rid].Attachments, a)
	}
	return rows.Err()
}

func joinStr(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}

type reqFilter struct {
	b         qb
	ascending bool
}

// listRequests runs a paginated request list. Order is start_date then id; cursor values are bound parameters.
func listRequests(ctx context.Context, db core.DBTX, tenant uuid.UUID, f *reqFilter, pq core.PageQuery) ([]*requestOut, core.PageInfo, error) {
	info := core.PageInfo{Limit: pq.Limit}
	b := &f.b
	cmp, dir := "<", "DESC"
	if f.ascending {
		cmp, dir = ">", "ASC"
	}
	if len(pq.Cursor) == 2 {
		d, e1 := parseDate(pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
		}
		b.and("(r.start_date, r.id) "+cmp+" (%s::date, %s::uuid)", fmtDate(d), id)
	} else if len(pq.Cursor) != 0 {
		return nil, info, core.ErrValidation(map[string]string{"cursor": "is invalid"})
	}
	lim := b.arg(pq.Limit + 1)
	q := `SELECT ` + reqCols + reqFrom + ` WHERE ` + b.sql() + ` ORDER BY r.start_date ` + dir + `, r.id ` + dir + ` LIMIT ` + lim
	rows, err := db.QueryContext(ctx, q, b.args...)
	if err != nil {
		return nil, info, err
	}
	var out []*requestOut
	for rows.Next() {
		o, err := scanRequest(rows)
		if err != nil {
			rows.Close()
			return nil, info, err
		}
		out = append(out, o)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, info, err
	}
	rows.Close()
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.Start, last.ID)
	}
	if err := attachAttachments(ctx, db, tenant, out); err != nil {
		return nil, info, err
	}
	if out == nil {
		out = []*requestOut{}
	}
	return out, info, nil
}

type createInput struct {
	TypeRef string
	Start   time.Time
	End     time.Time
	Half    string // "", am, pm
	Reason  string
}

const (
	maxRangeDays   = 366
	maxAheadDays   = 730
	maxAttachments = 5
)

// createRequest validates and stores a leave request for emp. It serialises per employee so that two
// concurrent submissions can never both pass the balance check.
func createRequest(ctx context.Context, db core.DBTX, tenant uuid.UUID, emp *empRow, in createInput, now time.Time) (uuid.UUID, []string, error) {
	var warns []string
	t, err := typeByRef(ctx, db, tenant, in.TypeRef)
	if err != nil {
		return uuid.Nil, nil, err
	}
	if t == nil || !t.Active {
		return uuid.Nil, nil, valErr("type", "Choose a valid leave type")
	}
	if emp.Status == "terminated" {
		return uuid.Nil, nil, core.ErrForbidden("Terminated employees cannot request leave")
	}
	if in.End.Before(in.Start) {
		return uuid.Nil, nil, valErr("end", "End date is before the start date")
	}
	if in.End.Sub(in.Start) > maxRangeDays*24*time.Hour {
		return uuid.Nil, nil, valErr("end", "A single request can span at most 366 days")
	}
	if in.Start.After(now.AddDate(0, 0, maxAheadDays)) {
		return uuid.Nil, nil, valErr("start", "Start date is too far in the future")
	}
	if in.Start.Before(now.AddDate(0, 0, -t.Backdate)) {
		msg := "Start date is in the past"
		if t.Backdate > 0 {
			msg = fmt.Sprintf("%s requests can be backdated by at most %d days", t.Name, t.Backdate)
		}
		return uuid.Nil, nil, valErr("start", msg)
	}
	if in.Start.Before(emp.Start) {
		return uuid.Nil, nil, valErr("start", "Start date is before your employment start date")
	}
	if in.Half != "" {
		if !t.AllowHalf {
			return uuid.Nil, nil, valErr("half_day", t.Name+" cannot be taken in half days")
		}
		if !in.Start.Equal(in.End) {
			return uuid.Nil, nil, valErr("half_day", "Half days apply to a single day. Set the same start and end date.")
		}
	}
	if err := lockEmployee(ctx, db, tenant, emp.ID); err != nil {
		return uuid.Nil, nil, err
	}
	pols, err := loadPolicies(ctx, db, tenant)
	if err != nil {
		return uuid.Nil, nil, err
	}
	pol := pickPolicy(pols, t.ID, emp.EntityID, emp.GradeID, in.Start)
	if pol == nil {
		return uuid.Nil, nil, valErr("type", "No "+t.Name+" policy applies to you. Contact HR.")
	}
	hol, err := loadHolidays(ctx, db, tenant, emp.Country, in.Start, in.End)
	if err != nil {
		return uuid.Nil, nil, err
	}
	sp := workingDays(in.Start, in.End, hol, in.Half != "")
	total := sp.total()
	if total == 0 {
		warns = append(warns, "The selected dates have no working days (weekends and public holidays are not deducted).")
	}
	if pol.MaxPerRequest != nil && total > *pol.MaxPerRequest {
		return uuid.Nil, nil, valErr("end", fmt.Sprintf("A single %s request is limited to %s days", t.Name, trimFloat(pol.MaxPerRequest.Float())))
	}
	// overlap with other pending or approved requests
	orows, err := db.QueryContext(ctx, `SELECT half_day, start_date = end_date, status FROM leave_requests
		WHERE tenant_id=$1 AND employee_id=$2 AND status IN ('pending','approved') AND start_date <= $4::date AND end_date >= $3::date`,
		tenant, emp.ID, fmtDate(in.Start), fmtDate(in.End))
	if err != nil {
		return uuid.Nil, nil, err
	}
	conflict := false
	for orows.Next() {
		var hd sql.NullString
		var single bool
		var st string
		if err := orows.Scan(&hd, &single, &st); err != nil {
			orows.Close()
			return uuid.Nil, nil, err
		}
		if single && hd.Valid && in.Half != "" && hd.String != in.Half && in.Start.Equal(in.End) {
			continue // the other half of the same day
		}
		conflict = true
	}
	if err := orows.Err(); err != nil {
		orows.Close()
		return uuid.Nil, nil, err
	}
	orows.Close()
	if conflict {
		return uuid.Nil, nil, valErr("start", "These dates overlap another leave request of yours")
	}
	// balance, per leave year
	if pol.Enforce {
		for _, y := range sp.years() {
			if y > now.Year()+1 {
				return uuid.Nil, nil, valErr("start", fmt.Sprintf("Leave for %d has not opened yet. You can book up to 31 December %d.", y, now.Year()+1))
			}
			if err := provisionType(ctx, db, tenant, emp, pol, y, now); err != nil {
				return uuid.Nil, nil, err
			}
			bal, err := ledgerSum(ctx, db, tenant, emp.ID, t.ID, y)
			if err != nil {
				return uuid.Nil, nil, err
			}
			res, err := pendingReserved(ctx, db, tenant, emp.ID, t.ID, y, nil)
			if err != nil {
				return uuid.Nil, nil, err
			}
			if sp[y] > bal-res {
				avail := bal - res
				if avail < 0 {
					avail = 0
				}
				return uuid.Nil, nil, valErr("days", fmt.Sprintf("You only have %s days left of %s for %d (this request needs %s)", trimFloat(avail.Float()), t.Name, y, trimFloat(sp[y].Float())))
			}
		}
	}
	yd := map[string]string{}
	for y, d := range sp {
		yd[strconv.Itoa(y)] = dec(d)
	}
	ydj, _ := json.Marshal(yd)
	attReq := t.AttachAfter != nil && total > *t.AttachAfter
	var half any
	if in.Half != "" {
		half = in.Half
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO leave_requests (tenant_id, employee_id, entity_id, leave_type_id, start_date, end_date, half_day, days, year_days, reason, attachment_required, approver_employee_id)
		VALUES ($1,$2,$3,$4,$5::date,$6::date,$7,$8::numeric,$9::jsonb,$10,$11,$12) RETURNING id`,
		tenant, emp.ID, emp.EntityID, t.ID, fmtDate(in.Start), fmtDate(in.End), half, dec(total), string(ydj), in.Reason, attReq, emp.ManagerID).Scan(&id); err != nil {
		return uuid.Nil, nil, err
	}
	return id, warns, nil
}

func trimFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// Valid status transitions (state machine). Terminal states have no outgoing edges.
var transitions = map[string][]string{
	"pending":   {"approved", "rejected", "cancelled"},
	"approved":  {"cancelled"},
	"rejected":  {},
	"cancelled": {},
}

// canTransition reports whether the request state machine allows from -> to.
func canTransition(from, to string) bool {
	for _, t := range transitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

type lockedReq struct {
	ID          uuid.UUID
	EmployeeID  uuid.UUID
	EntityID    uuid.UUID
	TypeID      uuid.UUID
	TypeName    string
	Start, End  time.Time
	Days        Days
	YearDays    map[int]Days
	Status      string
	AttachReq   bool
	ManagerID   *uuid.UUID
	EmpUserID   *uuid.UUID
	EmpName     string
	EmpStart    time.Time
	EmpCountry  string
	EmpGradeID  *uuid.UUID
	ApproverEmp *uuid.UUID
}

// lockRequest loads a request and its employee with a row lock (FOR UPDATE on the request).
func lockRequest(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (*lockedReq, error) {
	var l lockedReq
	var yd []byte
	var days int64
	err := db.QueryRowContext(ctx, `SELECT r.id, r.employee_id, r.entity_id, r.leave_type_id, t.name, r.start_date, r.end_date, round(r.days*100)::bigint, r.year_days, r.status, r.attachment_required,
		e.manager_id, e.user_id, e.first_name || ' ' || e.last_name, e.start_date, e.country, e.grade_id, r.approver_employee_id
		FROM leave_requests r JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id JOIN leave_types t ON t.tenant_id=r.tenant_id AND t.id=r.leave_type_id
		WHERE r.tenant_id=$1 AND r.id=$2 FOR UPDATE OF r`, tenant, id).
		Scan(&l.ID, &l.EmployeeID, &l.EntityID, &l.TypeID, &l.TypeName, &l.Start, &l.End, &days, &yd, &l.Status, &l.AttachReq, &l.ManagerID, &l.EmpUserID, &l.EmpName, &l.EmpStart, &l.EmpCountry, &l.EmpGradeID, &l.ApproverEmp)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	l.Days = Days(days)
	l.Start, l.End, l.EmpStart = day(l.Start), day(l.End), day(l.EmpStart)
	raw := map[string]string{}
	if err := json.Unmarshal(yd, &raw); err != nil {
		return nil, err
	}
	l.YearDays = map[int]Days{}
	for k, v := range raw {
		y, _ := strconv.Atoi(k)
		f, _ := strconv.ParseFloat(v, 64)
		l.YearDays[y] = DaysFromFloat(f)
	}
	return &l, nil
}

func (l *lockedReq) years() []int {
	ys := make([]int, 0, len(l.YearDays))
	for y := range l.YearDays {
		ys = append(ys, y)
	}
	sort.Ints(ys)
	return ys
}

// decideApprove finalises an approval inside the transaction: balance re-check, usage entries, status change.
func decideApprove(ctx context.Context, db core.DBTX, tenant uuid.UUID, l *lockedReq, byUser uuid.UUID, asRole, note string, now time.Time) error {
	if !canTransition(l.Status, "approved") {
		return core.ErrConflict("This request is already " + l.Status)
	}
	if err := lockEmployee(ctx, db, tenant, l.EmployeeID); err != nil {
		return err
	}
	if l.AttachReq {
		var n int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM leave_attachments WHERE tenant_id=$1 AND request_id=$2`, tenant, l.ID).Scan(&n); err != nil {
			return err
		}
		if n == 0 {
			return core.ErrConflict("A supporting document is required before this request can be approved")
		}
	}
	pols, err := loadPolicies(ctx, db, tenant)
	if err != nil {
		return err
	}
	emp := &empRow{ID: l.EmployeeID, EntityID: l.EntityID, GradeID: l.EmpGradeID, Start: l.EmpStart, Country: l.EmpCountry}
	pol := pickPolicy(pols, l.TypeID, l.EntityID, l.EmpGradeID, l.Start)
	for _, y := range l.years() {
		need := l.YearDays[y]
		if err := provisionType(ctx, db, tenant, emp, pol, y, now); err != nil {
			return err
		}
		if pol != nil && pol.Enforce {
			bal, err := ledgerSum(ctx, db, tenant, l.EmployeeID, l.TypeID, y)
			if err != nil {
				return err
			}
			if bal < need {
				return core.ErrConflict(fmt.Sprintf("Not enough %s balance left for %d: %s days needed, %s available", l.TypeName, y, trimFloat(need.Float()), trimFloat(bal.Float())))
			}
		}
		if need <= 0 {
			continue
		}
		eff := l.Start
		if eff.Year() != y {
			eff = time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
		}
		if _, err := insertEntry(ctx, db, tenant, l.EmployeeID, l.TypeID, entry{Type: "usage", Days: -need, Year: y, Effective: eff, RefKey: fmt.Sprintf("use:%s:%d", l.ID, y), Note: l.TypeName}, &l.ID, &byUser); err != nil {
			return err
		}
	}
	_, err = db.ExecContext(ctx, `UPDATE leave_requests SET status='approved', decided_by_user_id=$3, decided_at=now(), decided_as=$4, decision_note=$5, version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='pending'`, tenant, l.ID, byUser, asRole, note)
	return err
}

func decideReject(ctx context.Context, db core.DBTX, tenant uuid.UUID, l *lockedReq, byUser uuid.UUID, asRole, reason string) error {
	if !canTransition(l.Status, "rejected") {
		return core.ErrConflict("This request is already " + l.Status)
	}
	_, err := db.ExecContext(ctx, `UPDATE leave_requests SET status='rejected', decided_by_user_id=$3, decided_at=now(), decided_as=$4, decision_note=$5, version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status='pending'`, tenant, l.ID, byUser, asRole, reason)
	return err
}

// cancelLocked cancels a locked request; approved requests get reversal entries that give the days back.
func cancelLocked(ctx context.Context, db core.DBTX, tenant uuid.UUID, l *lockedReq, byUser *uuid.UUID, note string) error {
	if !canTransition(l.Status, "cancelled") {
		return core.ErrConflict("A " + l.Status + " request cannot be cancelled")
	}
	if l.Status == "approved" {
		if err := lockEmployee(ctx, db, tenant, l.EmployeeID); err != nil {
			return err
		}
		rows, err := db.QueryContext(ctx, `SELECT period_year, `+hund("sum(days)")+`, min(effective_date) FROM leave_ledger WHERE tenant_id=$1 AND request_id=$2 AND entry_type='usage' GROUP BY period_year`, tenant, l.ID)
		if err != nil {
			return err
		}
		type rev struct {
			year int
			d    Days
			eff  time.Time
		}
		var revs []rev
		for rows.Next() {
			var r rev
			var n int64
			if err := rows.Scan(&r.year, &n, &r.eff); err != nil {
				rows.Close()
				return err
			}
			r.d, r.eff = Days(n), day(r.eff)
			revs = append(revs, r)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		for _, r := range revs {
			if r.d >= 0 {
				continue
			}
			if _, err := insertEntry(ctx, db, tenant, l.EmployeeID, l.TypeID, entry{Type: "reversal", Days: -r.d, Year: r.year, Effective: r.eff, RefKey: fmt.Sprintf("rev:%s:%d", l.ID, r.year), Note: "Cancelled: " + l.TypeName}, &l.ID, byUser); err != nil {
				return err
			}
		}
	}
	_, err := db.ExecContext(ctx, `UPDATE leave_requests SET status='cancelled', cancelled_at=now(), cancelled_by_user_id=$3, decision_note=CASE WHEN $4 <> '' THEN $4 ELSE decision_note END, version=version+1, updated_at=now()
		WHERE tenant_id=$1 AND id=$2 AND status IN ('pending','approved')`, tenant, l.ID, byUser, note)
	return err
}

// ---------------------------------------------------------------------------------------------- reconcile

// Mismatch is a request whose ledger footprint disagrees with its status.
type Mismatch struct {
	RequestID   uuid.UUID `json:"request_id"`
	EmployeeID  uuid.UUID `json:"employee_id"`
	Status      string    `json:"status"`
	RequestDays float64   `json:"request_days"`
	LedgerDays  float64   `json:"ledger_days"`
}

// Reconcile proves the ledger and the requests agree: an approved request has exactly its days booked as net
// usage, every other request has none. It returns the offending requests (empty when healthy).
func Reconcile(ctx context.Context, db core.DBTX, tenant uuid.UUID) ([]Mismatch, error) {
	rows, err := db.QueryContext(ctx, `SELECT r.id, r.employee_id, r.status, `+hund("r.days")+`, coalesce(`+hund("-l.net")+`,0)
		FROM leave_requests r LEFT JOIN (SELECT request_id, sum(days) AS net FROM leave_ledger WHERE tenant_id=$1 AND request_id IS NOT NULL GROUP BY request_id) l ON l.request_id=r.id
		WHERE r.tenant_id=$1 AND ((r.status='approved' AND round(r.days*100) <> coalesce(round(-l.net*100),0)) OR (r.status <> 'approved' AND coalesce(round(l.net*100),0) <> 0))
		ORDER BY r.id LIMIT 500`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mismatch{}
	for rows.Next() {
		var m Mismatch
		var a, b int64
		if err := rows.Scan(&m.RequestID, &m.EmployeeID, &m.Status, &a, &b); err != nil {
			return nil, err
		}
		m.RequestDays, m.LedgerDays = Days(a).Float(), Days(b).Float()
		out = append(out, m)
	}
	return out, rows.Err()
}
