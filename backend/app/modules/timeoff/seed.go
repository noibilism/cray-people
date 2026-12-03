package timeoff

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// SeedOrder places the timeoff seed after the people foundation seed (100).
func (*Module) SeedOrder() int { return 200 }

type seedType struct {
	Code, Name, Desc    string
	Paid, Half, Private bool
	AttachAfter         *float64
	Backdate            int
	Color               string
	Sort                int
}

func fp(f float64) *float64 { return &f }

var seedTypes = []seedType{
	{"annual", "Annual leave", "Paid annual leave", true, true, false, nil, 0, "#1E498F", 10},
	{"sick", "Sick leave", "Paid sick leave. A medical note is needed after 2 days.", true, true, true, fp(2), 7, "#F76C6C", 20},
	{"compassionate", "Compassionate leave", "Bereavement and family emergencies", true, false, true, nil, 3, "#B4CDED", 30},
	{"maternity", "Maternity leave", "Statutory maternity leave", true, false, true, nil, 0, "#F6CD58", 40},
	{"paternity", "Paternity leave", "Paternity leave", true, false, false, nil, 0, "#4F6A94", 50},
	{"unpaid", "Unpaid leave", "Approved leave without pay", false, true, false, nil, 0, "#0B2E66", 60},
}

type seedPolicy struct {
	Type, Entity, Grade, Name string
	Annual, CarryMax          float64
	CarryMonths               int
	Accrual                   string
	Enforce                   bool
	MaxPerReq                 *float64
}

var seedPolicies = []seedPolicy{
	{"annual", "", "", "Annual leave (group standard)", 20, 5, 3, "upfront", true, nil},
	{"annual", "MAMLAKA", "", "Annual leave (Kenya)", 21, 5, 3, "upfront", true, nil},
	{"annual", "UVA", "", "Annual leave (Canada)", 15, 5, 3, "upfront", true, nil},
	{"annual", "GACCEL", "", "Annual leave (Ghana)", 20, 5, 3, "upfront", true, nil},
	{"annual", "", "G6", "Annual leave (senior)", 22, 5, 3, "upfront", true, nil},
	{"annual", "", "G7", "Annual leave (senior)", 22, 5, 3, "upfront", true, nil},
	{"annual", "", "G8", "Annual leave (leadership)", 25, 5, 3, "upfront", true, nil},
	{"sick", "", "", "Sick leave", 10, 0, 0, "upfront", true, nil},
	{"compassionate", "", "", "Compassionate leave", 5, 0, 0, "upfront", true, nil},
	{"paternity", "", "", "Paternity leave", 0, 0, 0, "none", false, fp(10)},
	{"maternity", "", "", "Maternity leave", 0, 0, 0, "none", false, fp(120)},
	{"unpaid", "", "", "Unpaid leave", 0, 0, 0, "none", false, fp(30)},
}

// Seed inserts types, policies, public holidays (2024-2027) and three years of leave history for a tenant.
// It is idempotent: grants and holidays use unique keys, and history is written once (source = 'seed').
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	tenant := sc.TenantID
	for _, t := range seedTypes {
		if _, err := db.ExecContext(ctx, `INSERT INTO leave_types (tenant_id, code, name, description, paid, allow_half_day, attachment_after_days, backdate_days, is_private, color, sort_order)
			VALUES ($1,$2,$3,$4,$5,$6,$7::numeric,$8,$9,$10,$11) ON CONFLICT (tenant_id, code) DO NOTHING`,
			tenant, t.Code, t.Name, t.Desc, t.Paid, t.Half, optDays(t.AttachAfter), t.Backdate, t.Private, t.Color, t.Sort); err != nil {
			return err
		}
	}
	grades := map[string]uuid.UUID{}
	rows, err := db.QueryContext(ctx, `SELECT code, id FROM grades WHERE tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	for rows.Next() {
		var c string
		var id uuid.UUID
		if err := rows.Scan(&c, &id); err != nil {
			rows.Close()
			return err
		}
		grades[c] = id
	}
	rows.Close()
	for _, p := range seedPolicies {
		var ent, gr any
		if p.Entity != "" {
			id, ok := sc.Entities[p.Entity]
			if !ok {
				continue // entity does not exist in this tenant
			}
			ent = id
		}
		if p.Grade != "" {
			id, ok := grades[p.Grade]
			if !ok {
				continue
			}
			gr = id
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO leave_policies (tenant_id, leave_type_id, entity_id, grade_id, name, annual_days, accrual, carry_over_max, carry_over_expiry_months, enforce_balance, max_days_per_request)
			SELECT $1, t.id, $3, $4, $5, $6::numeric, $7, $8::numeric, $9, $10, $11::numeric FROM leave_types t WHERE t.tenant_id=$1 AND t.code=$2
			ON CONFLICT DO NOTHING`, tenant, p.Type, ent, gr, p.Name, dec(DaysFromFloat(p.Annual)), p.Accrual, dec(DaysFromFloat(p.CarryMax)), p.CarryMonths, p.Enforce, optDays(p.MaxPerReq)); err != nil {
			return err
		}
	}
	// public holidays for every country the tenant operates in
	countries := map[string]bool{}
	crows, err := db.QueryContext(ctx, `SELECT DISTINCT country FROM entities WHERE tenant_id=$1`, tenant)
	if err != nil {
		return err
	}
	for crows.Next() {
		var c string
		if err := crows.Scan(&c); err != nil {
			crows.Close()
			return err
		}
		countries[strings.TrimSpace(c)] = true
	}
	crows.Close()
	var hrows [][]any
	cs := make([]string, 0, len(countries))
	for c := range countries {
		cs = append(cs, c)
	}
	sort.Strings(cs)
	hol := map[string]map[time.Time]string{}
	for _, c := range cs {
		hol[c] = map[time.Time]string{}
		for y := 2024; y <= 2027; y++ {
			for _, h := range GenerateHolidays(c, y) {
				if _, dup := hol[c][h.Date]; dup {
					continue
				}
				hol[c][h.Date] = h.Name
				hrows = append(hrows, []any{tenant, c, h.Date, h.Name})
			}
		}
	}
	if err := batchInsert(ctx, db, `INSERT INTO public_holidays (tenant_id, country, holiday_date, name) VALUES `, 4, hrows, ` ON CONFLICT DO NOTHING`); err != nil {
		return err
	}
	var has bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM leave_requests WHERE tenant_id=$1 AND source='seed')`, tenant).Scan(&has); err != nil {
		return err
	}
	if has {
		return nil
	}
	return seedHistory(ctx, db, tenant, hol)
}

// batchInsert inserts rows in chunks (placeholders are bound, never concatenated).
func batchInsert(ctx context.Context, db core.DBTX, prefix string, cols int, rows [][]any, suffix string) error {
	per := 3000 / cols
	for i := 0; i < len(rows); i += per {
		j := i + per
		if j > len(rows) {
			j = len(rows)
		}
		var sb strings.Builder
		sb.WriteString(prefix)
		args := make([]any, 0, (j-i)*cols)
		n := 0
		for k := i; k < j; k++ {
			if k > i {
				sb.WriteString(",")
			}
			sb.WriteString("(")
			for c := 0; c < cols; c++ {
				if c > 0 {
					sb.WriteString(",")
				}
				n++
				fmt.Fprintf(&sb, "$%d", n)
			}
			sb.WriteString(")")
			args = append(args, rows[k]...)
		}
		sb.WriteString(suffix)
		if _, err := db.ExecContext(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}

// ---------------------------------------------------------------------------------------------- history

type rng struct{ s uint64 }

func newRng(seed string) *rng {
	var h uint64 = 1469598103934665603
	for _, c := range []byte(seed) {
		h ^= uint64(c)
		h *= 1099511628211
	}
	return &rng{s: h | 1}
}

func (r *rng) next() uint64 {
	r.s ^= r.s >> 12
	r.s ^= r.s << 25
	r.s ^= r.s >> 27
	return r.s * 2685821657736338717
}

// n returns a value in [0,k).
func (r *rng) n(k int) int { return int(r.next()>>33) % k }

type seedReq struct {
	ID         uuid.UUID
	Emp        *seedEmp
	TypeID     uuid.UUID
	TypeCode   string
	TypeName   string
	Start, End time.Time
	Half       string
	Days       Days
	Split      split
	Reason     string
	Status     string
	Note       string
	Created    time.Time
	Decided    *time.Time
	ReverseToo bool
}

type seedEmp struct {
	empRow
	Number string
}

type seedLedger struct {
	Emp    uuid.UUID
	TypeID uuid.UUID
	E      entry
	Req    *uuid.UUID
}

var annualReasons = []string{"Family visit", "Rest and recovery", "Wedding in the family", "Travel", "Home leave", "Personal errand", "Moving house", "Religious observance", "Short break"}
var sickReasons = []string{"Flu", "Malaria", "Medical appointment", "Migraine", "Stomach upset"}
var rejectNotes = []string{"Team coverage needed in that period", "Month-end close, please pick other dates", "Peak trading period"}

func nextWeekday(t time.Time) time.Time {
	for isWeekend(t) {
		t = t.AddDate(0, 0, 1)
	}
	return t
}

// endAfter returns the date of the n-th weekday starting at start (n >= 1).
func endAfter(start time.Time, n int) time.Time {
	d := start
	for i := 1; i < n; i++ {
		d = nextWeekday(d.AddDate(0, 0, 1))
	}
	return d
}

type span struct{ a, b time.Time }

func overlaps(occ []span, a, b time.Time) bool {
	for _, s := range occ {
		if !a.After(s.b) && !b.Before(s.a) {
			return true
		}
	}
	return false
}

func seedHistory(ctx context.Context, db core.DBTX, tenant uuid.UUID, hol map[string]map[time.Time]string) error {
	anchor := today()
	types, err := loadTypes(ctx, db, tenant, false)
	if err != nil {
		return err
	}
	tm := map[string]*typeRow{}
	for _, t := range types {
		tm[t.Code] = t
	}
	pols, err := loadPolicies(ctx, db, tenant)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT `+empCols+`, e.employee_number, lower(e.work_email) FROM employees e WHERE e.tenant_id=$1 AND e.status <> 'terminated' AND e.start_date <= $2::date ORDER BY e.employee_number`, tenant, fmtDate(anchor))
	if err != nil {
		return err
	}
	var emps []*seedEmp
	emails := map[uuid.UUID]string{}
	for rows.Next() {
		var se seedEmp
		var email string
		if err := rows.Scan(&se.ID, &se.EntityID, &se.GradeID, &se.ManagerID, &se.UserID, &se.Country, &se.Status, &se.Start, &se.FirstName, &se.LastName, &se.Number, &email); err != nil {
			rows.Close()
			return err
		}
		se.Start = day(se.Start)
		emails[se.ID] = email
		emps = append(emps, &se)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	rows.Close()

	var reqs []*seedReq
	var ledger []seedLedger
	ns := uuid.NewSHA1(uuid.NameSpaceOID, []byte("cray-people-timeoff-seed:"+tenant.String()))
	for idx, se := range emps {
		r := newRng(se.Number)
		e := se
		persona := emails[e.ID]
		occ := []span{}
		holidays := hol[strings.TrimSpace(e.Country)]
		seq := 0
		add := func(t *typeRow, pol *policy, start, end time.Time, half, reason, status, note string, createdBack int, cancelAfterApprove bool) *seedReq {
			sp := workingDays(start, end, holidays, half != "")
			if sp.total() == 0 {
				return nil
			}
			seq++
			q := &seedReq{ID: uuid.NewSHA1(ns, []byte(fmt.Sprintf("%s:%d", e.Number, seq))), Emp: e, TypeID: t.ID, TypeCode: t.Code, TypeName: t.Name, Start: start, End: end, Half: half,
				Days: sp.total(), Split: sp, Reason: reason, Status: status, Note: note}
			q.Created = start.AddDate(0, 0, -createdBack).Add(9 * time.Hour)
			if q.Created.After(anchor.Add(9 * time.Hour)) {
				q.Created = anchor.Add(9 * time.Hour)
			}
			if status != "pending" {
				d := q.Created.Add(time.Duration(24+r.n(30)) * time.Hour)
				if d.After(time.Now().UTC()) {
					d = time.Now().UTC()
				}
				q.Decided = &d
			}
			q.ReverseToo = cancelAfterApprove
			occ = append(occ, span{start, end})
			reqs = append(reqs, q)
			return q
		}
		book := func(q *seedReq, pol *policy) {
			if q == nil || !(q.Status == "approved" || (q.Status == "cancelled" && q.ReverseToo)) {
				return
			}
			for _, y := range q.Split.years() {
				eff := q.Start
				if eff.Year() != y {
					eff = time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
				}
				id := q.ID
				ledger = append(ledger, seedLedger{e.ID, q.TypeID, entry{Type: "usage", Days: -q.Split[y], Year: y, Effective: eff, RefKey: fmt.Sprintf("use:%s:%d", q.ID, y), Note: q.TypeName}, &id})
				if q.Status == "cancelled" {
					ledger = append(ledger, seedLedger{e.ID, q.TypeID, entry{Type: "reversal", Days: q.Split[y], Year: y, Effective: eff, RefKey: fmt.Sprintf("rev:%s:%d", q.ID, y), Note: "Cancelled: " + q.TypeName}, &id})
				}
			}
		}
		statusRoll := func() (string, string, bool) {
			x := r.n(100)
			switch {
			case x < 88:
				return "approved", "", false
			case x < 94:
				return "rejected", rejectNotes[r.n(len(rejectNotes))], false
			default:
				return "cancelled", "", r.n(2) == 0
			}
		}
		// carry-over aware generation for each year, oldest first
		for _, code := range []string{"annual", "sick", "compassionate"} {
			t := tm[code]
			if t == nil {
				continue
			}
			buckets := map[int]Days{}    // balance by year before requests
			usedBefore := map[int]Days{} // net usage up to carry expiry by year
			used := map[int]Days{}
			carryOf := map[int]Days{}
			expOf := map[int]time.Time{}
			for y := anchor.Year() - 2; y <= anchor.Year(); y++ {
				pol := pickPolicy(pols, t.ID, e.EntityID, e.GradeID, time.Date(y, 12, 31, 0, 0, 0, 0, time.UTC))
				if pol == nil || e.Start.Year() > y {
					continue
				}
				prev := buckets[y-1] // balance of the previous year at the time it closed (after its usage)
				if y-1 < anchor.Year()-2 || e.Start.Year() >= y {
					prev = 0
				}
				for _, en := range planYear(*pol, e.Start, y, anchor, prev, e.Start.Year() < y && y-1 >= anchor.Year()-2) {
					ledger = append(ledger, seedLedger{e.ID, t.ID, en, nil})
					if en.Type == "carry_over" {
						carryOf[y], expOf[y] = en.Days, time.Time{}
						if en.Expires != nil {
							expOf[y] = *en.Expires
						}
					}
					if en.Year == y {
						buckets[y] += en.Days
					}
				}
				base := buckets[y]
				var accrual Days
				for _, en := range planYear(*pol, e.Start, y, anchor, 0, false) {
					if en.Type == "accrual" {
						accrual += en.Days
					}
				}
				// how many requests this year
				var n int
				switch code {
				case "annual":
					n = 2 + r.n(3)
				case "sick":
					n = r.n(3)
				default:
					if r.n(100) < 6 {
						n = 1
					}
				}
				jan1 := time.Date(y, 1, 1, 0, 0, 0, 0, time.UTC)
				last := time.Date(y, 12, 15, 0, 0, 0, 0, time.UTC)
				if y == anchor.Year() {
					last = anchor.AddDate(0, 0, -4)
				}
				span := int(last.Sub(jan1).Hours() / 24)
				if span < 10 {
					continue
				}
				starts := make([]time.Time, 0, n)
				for i := 0; i < n; i++ {
					starts = append(starts, nextWeekday(jan1.AddDate(0, 0, 3+r.n(span-3))))
				}
				sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
				for _, st := range starts {
					if st.After(last) || st.Before(e.Start) {
						continue
					}
					var length int
					switch code {
					case "annual":
						length = []int{1, 1, 2, 2, 3, 5, 5}[r.n(7)]
					case "sick":
						length = 1 + r.n(2)
					default:
						length = 2 + r.n(2)
					}
					half := ""
					if length == 1 && t.AllowHalf && r.n(6) == 0 {
						half = []string{"am", "pm"}[r.n(2)]
					}
					end := endAfter(st, length)
					if overlaps(occ, st, end) {
						continue
					}
					sp := workingDays(st, end, holidays, half != "")
					need := sp.total()
					if need == 0 || len(sp) > 1 {
						continue
					}
					status, note, rev := statusRoll()
					if status == "approved" {
						cap := accrual
						if c := carryOf[y]; c > 0 {
							if expOf[y].IsZero() || !st.After(expOf[y]) {
								cap += c
							} else {
								ub := usedBefore[y]
								if ub > c {
									ub = c
								}
								cap += ub
							}
						}
						if used[y]+need > cap || used[y]+need > base {
							status, note = "rejected", rejectNotes[r.n(len(rejectNotes))]
						}
					}
					reason := annualReasons[r.n(len(annualReasons))]
					if code == "sick" {
						reason = sickReasons[r.n(len(sickReasons))]
					} else if code == "compassionate" {
						reason = "Family bereavement"
					}
					q := add(t, pol, st, end, half, reason, status, note, 5+r.n(25), rev)
					if q == nil {
						continue
					}
					if status == "approved" {
						used[y] += need
						if !expOf[y].IsZero() && !st.After(expOf[y]) {
							usedBefore[y] += need
						}
					}
					book(q, pol)
				}
				buckets[y] = base - used[y]
				if c := carryOf[y]; c > 0 && !expOf[y].IsZero() {
					if ex := planExpiry(c, expOf[y], y, usedBefore[y], anchor); ex != nil {
						ledger = append(ledger, seedLedger{e.ID, t.ID, *ex, nil})
						buckets[y] += ex.Days
					}
				}
			}
		}
		// rare types: a few people took maternity, paternity or unpaid leave
		if idx%53 == 7 {
			addRare(tm["maternity"], e, anchor, r, add, book, pols, 84, 1)
		}
		if idx%41 == 5 {
			addRare(tm["paternity"], e, anchor, r, add, book, pols, 10, 1)
		}
		if idx%37 == 3 {
			addRare(tm["unpaid"], e, anchor, r, add, book, pols, 5, 1)
		}
		// near-term approved holiday leave and pending requests (what managers see in their queue)
		ann := tm["annual"]
		personas := map[string]bool{"tunde.bello@cray.test": true, "kwame.mensah@cray.test": true, "amina.okafor@cray.test": true}
		if ann != nil && !personas[persona] && e.Start.Before(anchor.AddDate(0, 0, -60)) {
			if idx%4 == 1 {
				st := nextWeekday(anchor.AddDate(0, 0, 14+r.n(8)))
				end := endAfter(st, 1+r.n(3))
				if !overlaps(occ, st, end) && st.Year() == anchor.Year() {
					sp := workingDays(st, end, holidays, false)
					if q := add(ann, nil, st, end, "", "Year-end break", "approved", "", 10, false); q != nil && q.Days > 0 && sp.total() > 0 {
						// only book when the balance can bear it
						if remaining(ledger, e.ID, ann.ID, st.Year()) >= q.Days+reservedFor(reqs, e.ID, ann.ID, st.Year(), q.ID) {
							book(q, nil)
						} else {
							q.Status, q.Note = "rejected", "Not enough balance"
						}
					}
				}
			}
			if idx%9 == 2 && e.ManagerID != nil {
				st := nextWeekday(anchor.AddDate(0, 0, 4+r.n(12)))
				end := endAfter(st, 1+r.n(2))
				if !overlaps(occ, st, end) && st.Year() == anchor.Year() {
					add(ann, nil, st, end, "", annualReasons[r.n(len(annualReasons))], "pending", "", 1+r.n(3), false)
				}
			}
		}
		// demo personas
		switch persona {
		case "tunde.bello@cray.test":
			add(ann, nil, nextWeekday(anchor.AddDate(0, 0, 8)), endAfter(nextWeekday(anchor.AddDate(0, 0, 8)), 2), "", "Family wedding", "pending", "", 2, false)
			add(ann, nil, nextWeekday(anchor.AddDate(0, 0, 5)), nextWeekday(anchor.AddDate(0, 0, 5)), "pm", "Dentist appointment", "pending", "", 1, false)
		case "kwame.mensah@cray.test":
			add(ann, nil, nextWeekday(anchor.AddDate(0, 0, 9)), nextWeekday(anchor.AddDate(0, 0, 9)), "", "Personal errand", "pending", "", 1, false)
		}
	}
	// requests and ledger rows go in through batched inserts
	var rrows [][]any
	for _, q := range reqs {
		yd := map[string]string{}
		for y, d := range q.Split {
			yd[fmt.Sprint(y)] = dec(d)
		}
		ydj := "{"
		first := true
		for _, y := range q.Split.years() {
			if !first {
				ydj += ","
			}
			first = false
			ydj += fmt.Sprintf(`"%d":"%s"`, y, yd[fmt.Sprint(y)])
		}
		ydj += "}"
		var half, approver, decided, decidedAs, cancelled any
		if q.Half != "" {
			half = q.Half
		}
		if q.Emp.ManagerID != nil {
			approver = *q.Emp.ManagerID
		}
		if q.Decided != nil {
			decided = *q.Decided
			if q.Status == "approved" || q.Status == "rejected" {
				decidedAs = "manager"
			}
			if q.Status == "cancelled" {
				cancelled = *q.Decided
			}
		}
		rrows = append(rrows, []any{q.ID, tenant, q.Emp.ID, q.Emp.EntityID, q.TypeID, q.Start, q.End, half, dec(q.Days), ydj, q.Reason, q.Status, approver, decided, decidedAs, q.Note, cancelled, "seed", q.Created, q.Created})
	}
	if err := batchInsert(ctx, db, `INSERT INTO leave_requests (id, tenant_id, employee_id, entity_id, leave_type_id, start_date, end_date, half_day, days, year_days, reason, status, approver_employee_id, decided_at, decided_as, decision_note, cancelled_at, source, created_at, updated_at) VALUES `, 20, rrows, ` ON CONFLICT DO NOTHING`); err != nil {
		return fmt.Errorf("seed leave requests: %w", err)
	}
	var lrows [][]any
	for _, l := range ledger {
		var exp, ref, req any
		if l.E.Expires != nil {
			exp = *l.E.Expires
		}
		if l.E.RefKey != "" {
			ref = l.E.RefKey
		}
		if l.Req != nil {
			req = *l.Req
		}
		lrows = append(lrows, []any{tenant, l.Emp, l.TypeID, l.E.Year, l.E.Type, dec(l.E.Days), l.E.Effective, exp, req, ref, l.E.Note, l.E.Effective})
	}
	if err := batchInsert(ctx, db, `INSERT INTO leave_ledger (tenant_id, employee_id, leave_type_id, period_year, entry_type, days, effective_date, expires_on, request_id, ref_key, note, created_at) VALUES `, 12, lrows, ` ON CONFLICT DO NOTHING`); err != nil {
		return fmt.Errorf("seed leave ledger: %w", err)
	}
	return nil
}

func addRare(t *typeRow, e *seedEmp, anchor time.Time, r *rng, add func(*typeRow, *policy, time.Time, time.Time, string, string, string, string, int, bool) *seedReq, book func(*seedReq, *policy), pols []policy, workdays int, _ int) {
	if t == nil || e.Start.After(anchor.AddDate(-1, 0, 0)) {
		return
	}
	st := nextWeekday(time.Date(anchor.Year()-1, time.Month(2+r.n(8)), 3+r.n(20), 0, 0, 0, 0, time.UTC))
	end := endAfter(st, workdays)
	if q := add(t, nil, st, end, "", t.Name, "approved", "", 30, false); q != nil {
		book(q, nil)
	}
}

// remaining is the in-memory ledger balance of a type and year (seed helper).
func remaining(ledger []seedLedger, emp, typ uuid.UUID, year int) Days {
	var s Days
	for _, l := range ledger {
		if l.Emp == emp && l.TypeID == typ && l.E.Year == year {
			s += l.E.Days
		}
	}
	return s
}

// reservedFor sums pending requests of the same employee, type and year (excluding one id).
func reservedFor(reqs []*seedReq, emp, typ uuid.UUID, year int, except uuid.UUID) Days {
	var s Days
	for _, q := range reqs {
		if q.Emp.ID == emp && q.TypeID == typ && q.Status == "pending" && q.ID != except {
			s += q.Split[year]
		}
	}
	return s
}
