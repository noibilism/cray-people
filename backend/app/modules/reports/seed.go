package reports

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"math/rand"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Seed tops up the history the other modules' seeds leave thin so that the reports have three
// years of movement to show: leavers (people), closed requisitions with their applicants
// (recruitment) and a long audit trail. It inspects what is there first and adds only what is
// missing, so running it again changes nothing. All inserts are set based or batched.
//
// Deviation from "reports reads, never writes other modules' tables": there is no API that can
// create a leaver dated three years ago, so the seed writes those rows directly. The rows are
// ordinary employees, history and vacancy rows; nothing in this module depends on them being
// special, and the employee numbers carry an X marker to tell them apart.
func (*Module) Seed(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	start := time.Now()
	var staff int
	if err := tx.QueryRowContext(ctx, `SELECT count(*)::int FROM employees WHERE tenant_id = $1 AND status <> 'terminated'`, sc.TenantID).Scan(&staff); err != nil {
		return err
	}
	if staff == 0 {
		return nil
	}
	now := time.Now().UTC().Truncate(time.Second)
	if err := seedLeavers(ctx, tx, sc.TenantID, staff, now); err != nil {
		return fmt.Errorf("reports seed leavers: %w", err)
	}
	if err := seedRecruitingHistory(ctx, tx, sc.TenantID, staff, now); err != nil {
		return fmt.Errorf("reports seed recruitment: %w", err)
	}
	n, err := seedAudit(ctx, tx, sc.TenantID, staff, now)
	if err != nil {
		return fmt.Errorf("reports seed audit: %w", err)
	}
	log.Printf("reports seed %s: %d audit rows added, total %s", sc.TenantSlug, n, time.Since(start).Round(time.Millisecond))
	return nil
}

// ---------------------------------------------------------------------------------------------
// Leavers
// ---------------------------------------------------------------------------------------------

var (
	firstNames = []string{"Adaeze", "Kofi", "Wanjiru", "Emeka", "Abena", "Tariq", "Folake", "Kwesi", "Njeri", "Segun", "Efua", "Baraka", "Ifeoma", "Yaw", "Achieng", "Obinna", "Ama", "Otieno", "Chiamaka", "Kojo", "Wambui", "Tobenna", "Akosua", "Juma"}
	lastNames  = []string{"Adeyemi", "Boateng", "Kamau", "Nwosu", "Owusu", "Mwangi", "Balogun", "Asante", "Otieno", "Ikenna", "Mensah", "Njoroge", "Eze", "Quaye", "Wekesa", "Adebayo", "Darko", "Kiprop", "Okoro", "Agyeman", "Chebet", "Ogunleye", "Amponsah", "Wafula"}
	leaveWhy   = []string{"Resigned: new opportunity", "Resigned: relocation", "Resigned: career change", "End of fixed term contract", "Dismissed: performance", "Resigned: further study", "Resigned: compensation", "Redundancy", "Retired", "Resigned: family reasons"}
)

func seedLeavers(ctx context.Context, tx core.DBTX, tid uuid.UUID, staff int, now time.Time) error {
	want := staff * 13 / 100 // about 13% annual attrition over the three years shown
	var have int
	if err := tx.QueryRowContext(ctx, `SELECT count(*)::int FROM employees WHERE tenant_id = $1 AND status = 'terminated'`, tid).Scan(&have); err != nil {
		return err
	}
	if have >= want || want == 0 {
		return nil
	}
	n := want - have
	var prefix, domain string
	if err := tx.QueryRowContext(ctx, `SELECT split_part(employee_number, '-', 1), split_part(work_email, '@', 2) FROM employees WHERE tenant_id = $1 AND status <> 'terminated' ORDER BY employee_number LIMIT 1`, tid).Scan(&prefix, &domain); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
	WITH tpl AS (
		SELECT e.*, row_number() OVER (ORDER BY md5(e.id::text)) AS rn, count(*) OVER () AS total
		FROM employees e WHERE e.tenant_id = $1 AND e.status <> 'terminated' AND e.employee_number NOT LIKE '%-X%'
	), pick AS (
		SELECT t.*, g.n + $6 AS n FROM generate_series(1, $2::int) g(n) JOIN tpl t ON t.rn = ((g.n - 1) % t.total) + 1
	), calc AS (
		SELECT p.*, ($3::date - (20 + ((p.n * 37) % 1000))::int) AS ended, (150 + ((p.n * 53) % 1300))::int AS tenure,
			($4::text[])[1 + (p.n * 7) % cardinality($4::text[])] AS fn, ($5::text[])[1 + (p.n * 11) % cardinality($5::text[])] AS ln,
			($8::text[])[1 + (p.n * 5) % cardinality($8::text[])] AS why
		FROM pick p
	), ins AS (
		INSERT INTO employees (id, tenant_id, entity_id, employee_number, first_name, last_name, work_email, department_id, grade_id, location_id, cost_centre_id, manager_id,
			job_title, employment_type, status, start_date, end_date, country, pay_currency, created_at, updated_at)
		SELECT gen_random_uuid(), $1, c.entity_id, $7 || '-X' || lpad(c.n::text, 4, '0'), c.fn, c.ln, lower(c.fn || '.' || c.ln || '.x' || c.n) || '@' || $9, c.department_id, c.grade_id, c.location_id, c.cost_centre_id, c.manager_id,
			c.job_title, c.employment_type, 'terminated', c.ended - c.tenure, c.ended, c.country, c.pay_currency, (c.ended - c.tenure)::timestamptz, c.ended::timestamptz
		FROM calc c
		ON CONFLICT DO NOTHING
		RETURNING id, start_date, end_date, job_title, employee_number
	), reasons AS (
		SELECT i.id, i.start_date, i.end_date, i.job_title, c.why FROM ins i JOIN calc c ON c.employee_number IS NOT NULL AND $7 || '-X' || lpad(c.n::text, 4, '0') = i.employee_number
	), h1 AS (
		INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, reason, actor_name, applied_at, created_at)
		SELECT $1, r.id, 'hired', 'applied', r.start_date, 'Employee created: joined as ' || r.job_title, '{"source":"seed"}'::jsonb, '', 'System (seed)', r.start_date::timestamptz, r.start_date::timestamptz FROM reasons r
		RETURNING 1
	)
	INSERT INTO employment_history (tenant_id, employee_id, kind, state, effective_date, description, changes, reason, actor_name, applied_at, created_at)
	SELECT $1, r.id, 'termination', 'applied', r.end_date, 'Employment ended', jsonb_build_object('source', 'seed', 'status', 'terminated', 'end_date', r.end_date), r.why, 'System (seed)', r.end_date::timestamptz, r.end_date::timestamptz FROM reasons r`,
		tid, n, now, textArray(firstNames), textArray(lastNames), have, prefix, textArray(leaveWhy), domain)
	return err
}

// textArray renders a Go slice as a Postgres text[] literal.
func textArray(in []string) string {
	b, _ := json.Marshal(in)
	s := string(b)
	return "{" + strings.ReplaceAll(strings.Trim(s, "[]"), `\"`, `"`) + "}"
}

// ---------------------------------------------------------------------------------------------
// Recruitment history
// ---------------------------------------------------------------------------------------------

type histRole struct{ title, dept, loc string }

var histRoles = []histRole{
	{"Backend Engineer", "Engineering", "Lagos"}, {"Frontend Engineer", "Engineering", "Lagos"}, {"Data Analyst", "Product", "Nairobi"}, {"Product Manager", "Product", "Lagos"},
	{"Financial Controller", "Finance", "Lagos"}, {"Payments Operations Lead", "Operations", "Accra"}, {"Compliance Analyst", "Compliance", "Lagos"}, {"Customer Success Manager", "Customer Success", "Nairobi"},
	{"Sales Executive", "Sales", "Accra"}, {"Risk Analyst", "Compliance", "Lagos"}, {"QA Engineer", "Engineering", "Lagos"}, {"HR Business Partner", "People and Culture", "Lagos"},
	{"Treasury Analyst", "Finance", "Lagos"}, {"Support Specialist", "Customer Success", "Accra"},
}

var (
	histSources = []string{"careers", "careers", "careers", "referral", "linkedin", "agency"}
	histReject  = []string{"Not enough relevant experience", "Skills assessment below threshold", "Salary expectations out of range", "Did not pass screening call", "Role filled by another candidate", "Withdrew from process"}
	stageOrder  = []string{"applied", "screening", "interview", "offer", "hired"}
	stageDays   = []int{0, 3, 9, 16, 0}
)

type bulk struct {
	sb   strings.Builder
	args []any
	n    int
	cols int
}

func (b *bulk) row(vals ...any) {
	if b.n > 0 {
		b.sb.WriteByte(',')
	}
	b.sb.WriteByte('(')
	for i, v := range vals {
		if i > 0 {
			b.sb.WriteByte(',')
		}
		b.args = append(b.args, v)
		b.sb.WriteString("$" + strconv.Itoa(len(b.args)))
	}
	b.sb.WriteByte(')')
	b.n++
	b.cols = len(vals)
}

func (b *bulk) full(max int) bool { return b.n > 0 && len(b.args)+b.cols > max }

func (b *bulk) reset() { b.sb.Reset(); b.args, b.n = nil, 0 }

func flush(ctx context.Context, tx core.DBTX, b *bulk, head, tail string) error {
	if b.n == 0 {
		return nil
	}
	_, err := tx.ExecContext(ctx, head+b.sb.String()+tail, b.args...)
	b.reset()
	return err
}

func seedRecruitingHistory(ctx context.Context, tx core.DBTX, tid uuid.UUID, staff int, now time.Time) error {
	wantV := staff / 20
	if wantV > len(histRoles) {
		wantV = len(histRoles)
	}
	if wantV == 0 {
		return nil
	}
	var have int
	if err := tx.QueryRowContext(ctx, `SELECT count(*)::int FROM vacancies WHERE tenant_id = $1 AND status = 'closed' AND posted_at < $2`, tid, now.AddDate(0, 0, -100)).Scan(&have); err != nil {
		return err
	}
	if have >= wantV {
		return nil
	}
	var stages int
	if err := tx.QueryRowContext(ctx, `SELECT count(*)::int FROM recruitment_stages WHERE tenant_id = $1 AND key = ANY($2::text[])`, tid, "{applied,screening,interview,offer,hired,rejected}").Scan(&stages); err != nil {
		return err
	}
	if stages < 6 {
		return nil
	}
	rows, err := tx.QueryContext(ctx, `SELECT id FROM entities WHERE tenant_id = $1 ORDER BY code, id`, tid)
	if err != nil {
		return err
	}
	var entities []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		entities = append(entities, id)
	}
	rows.Close()
	if len(entities) == 0 {
		return nil
	}
	rng := rand.New(rand.NewSource(int64(tid[0])<<8 | int64(tid[1]))) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)
	var vac, cand, app, hist bulk
	const maxArgs = 30000
	flushAll := func() error {
		if err := flush(ctx, tx, &vac, `INSERT INTO vacancies (id, tenant_id, title, department, location, entity_id, employment_type, work_mode, status, openings, posted_at, closes_at, closed_at, created_at, updated_at) VALUES `, ``); err != nil {
			return err
		}
		if err := flush(ctx, tx, &cand, `INSERT INTO candidates (id, tenant_id, first_name, last_name, email, location, retention_until, created_at) VALUES `, ` ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		if err := flush(ctx, tx, &app, `INSERT INTO applications (id, tenant_id, vacancy_id, candidate_id, stage_key, source, reject_reason, hired_at, applied_at, stage_changed_at, updated_at) VALUES `, ` ON CONFLICT DO NOTHING`); err != nil {
			return err
		}
		return flush(ctx, tx, &hist, `INSERT INTO application_stage_history (tenant_id, application_id, from_stage, to_stage, actor_name, created_at) VALUES `, ``)
	}
	for i := have; i < wantV; i++ {
		role := histRoles[i%len(histRoles)]
		vid := core.NewID()
		posted := now.AddDate(0, 0, -(120 + i*55)).Truncate(24 * time.Hour).Add(9 * time.Hour)
		openings := 1 + i%2
		type pending struct {
			id, cid               uuid.UUID
			stage, source, reason string
			applied               time.Time
			hiredAt               *time.Time
			changed               time.Time
			path                  []struct {
				from, to string
				at       time.Time
			}
			fn, ln, email string
		}
		var apps []pending
		nApps := 14 + (i*7)%22
		hired := 0
		var lastEvent time.Time
		for j := 0; j < nApps; j++ {
			a := pending{id: core.NewID(), cid: core.NewID(), source: histSources[rng.Intn(len(histSources))]}
			a.applied = posted.Add(time.Duration(rng.Intn(38*24)) * time.Hour)
			a.fn, a.ln = firstNames[rng.Intn(len(firstNames))], lastNames[rng.Intn(len(lastNames))]
			a.email = strings.ToLower(fmt.Sprintf("hist%d.%d.%s.%s@candidates.example.test", i+1, j+1, a.fn, a.ln))
			reach := 0
			switch r := rng.Intn(100); {
			case hired < openings && j >= nApps-openings-2 && r < 80:
				reach, hired = 4, hired+1
			case r < 38:
				reach = 0
			case r < 66:
				reach = 1
			case r < 86:
				reach = 2
			default:
				reach = 3
			}
			at := a.applied
			prev := ""
			for s := 0; s <= reach; s++ {
				if s > 0 {
					at = at.Add(time.Duration(stageDays[s]+rng.Intn(3)) * 24 * time.Hour)
					if s == 4 {
						at = a.applied.Add(time.Duration(24+rng.Intn(45)) * 24 * time.Hour)
					}
				}
				a.path = append(a.path, struct {
					from, to string
					at       time.Time
				}{prev, stageOrder[s], at})
				prev = stageOrder[s]
			}
			if reach == 4 {
				t := at
				a.hiredAt, a.stage = &t, "hired"
			} else {
				at = at.Add(time.Duration(2+rng.Intn(6)) * 24 * time.Hour)
				a.path = append(a.path, struct {
					from, to string
					at       time.Time
				}{prev, "rejected", at})
				a.stage, a.reason = "rejected", histReject[rng.Intn(len(histReject))]
				if reach == 3 && rng.Intn(3) == 0 {
					a.reason = "Candidate declined the offer"
				}
			}
			a.changed = at
			if at.After(lastEvent) {
				lastEvent = at
			}
			apps = append(apps, a)
		}
		closed := lastEvent.Add(24 * time.Hour)
		if closed.After(now) {
			closed = now.Add(-time.Hour)
		}
		vac.row(vid, tid, role.title, role.dept, role.loc, entities[i%len(entities)], "full_time", []string{"on_site", "hybrid", "remote"}[i%3], "closed", openings, posted, closed.AddDate(0, 0, 0), closed, posted, closed)
		for _, a := range apps {
			cand.row(a.cid, tid, a.fn, a.ln, a.email, role.loc, a.applied.AddDate(3, 0, 0), a.applied)
			app.row(a.id, tid, vid, a.cid, a.stage, a.source, a.reason, a.hiredAt, a.applied, a.changed, a.changed)
			for _, p := range a.path {
				var from any
				if p.from != "" {
					from = p.from
				}
				hist.row(tid, a.id, from, p.to, "System (seed)", p.at)
			}
		}
		if len(vac.args)+len(cand.args)+len(app.args)+len(hist.args) > maxArgs || i == wantV-1 {
			if err := flushAll(); err != nil {
				return err
			}
		}
	}
	return flushAll()
}

// ---------------------------------------------------------------------------------------------
// Audit history
// ---------------------------------------------------------------------------------------------

type auditKind struct {
	action, objType string
	weight          int
	sensitive       bool
	system          bool
	result          string
	pool            string // which id pool the object comes from
	change          bool   // carries a before/after
}

var auditKinds = []auditKind{
	{"auth.login", "session", 220, false, false, "success", "user", false},
	{"auth.logout", "session", 90, false, false, "success", "user", false},
	{"auth.login.failed", "session", 14, false, false, "failure", "user", false},
	{"people.employee.view", "employee", 150, false, false, "success", "employee", false},
	{"people.employee.update", "employee", 40, false, false, "success", "employee", true},
	{"people.salary.reveal", "employee", 12, true, false, "success", "employee", false},
	{"people.change_request.approve", "change_request", 14, false, false, "success", "employee", true},
	{"timeoff.request.approve", "leave_request", 90, false, false, "success", "employee", true},
	{"timeoff.request.reject", "leave_request", 12, false, false, "success", "employee", true},
	{"expenses.claim.approve", "expense_claim", 80, false, false, "success", "claim", true},
	{"expenses.claim.reject", "expense_claim", 14, false, false, "success", "claim", true},
	{"expenses.claim.pay", "expense_claim", 40, false, false, "success", "claim", true},
	{"payroll.run.create", "payroll_run", 4, true, false, "success", "run", true},
	{"payroll.run.calculate", "payroll_run", 6, true, true, "success", "run", true},
	{"payroll.run.submit", "payroll_run", 5, true, false, "success", "run", true},
	{"payroll.run.approve", "payroll_run", 5, true, false, "success", "run", true},
	{"payroll.run.pay", "payroll_run", 5, true, false, "success", "run", true},
	{"payroll.payslip.view", "payslip", 20, true, false, "success", "employee", false},
	{"recruitment.application.move", "application", 60, false, false, "success", "employee", true},
	{"benefits.enrolment.update", "benefit_enrolment", 25, false, false, "success", "employee", true},
	{"learning.course.assign", "course", 18, false, false, "success", "employee", false},
	{"performance.review.submit", "review", 30, false, false, "success", "employee", false},
	{"assets.asset.assign", "asset", 22, false, false, "success", "employee", true},
	{"integrations.action.sync", "integration_action", 70, false, true, "success", "employee", false},
	{"integrations.action.retry", "integration_action", 6, false, false, "success", "employee", false},
	{"reports.run", "report", 24, false, false, "success", "report", false},
	{"reports.download", "report_run", 14, false, false, "success", "report", false},
	{"audit.export", "audit_log", 2, true, false, "success", "report", false},
	{"settings.role.update", "role", 3, true, false, "success", "role", true},
	{"people.employee.view", "employee", 12, false, false, "denied", "employee", false},
	{"payroll.run.view", "payroll_run", 10, true, false, "denied", "run", false},
}

var auditIPs = []string{"102.89.34.12", "197.210.54.77", "41.58.201.9", "105.112.8.140", "154.113.66.31", "41.203.72.18"}
var auditAgents = []string{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_5) AppleWebKit/605.1.15 Safari/605.1.15", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/126.0 Safari/537.36", "Mozilla/5.0 (iPhone; CPU iPhone OS 17_5 like Mac OS X) Mobile/15E148"}

type auditUser struct {
	id    uuid.UUID
	label string
}

func seedAudit(ctx context.Context, tx core.DBTX, tid uuid.UUID, staff int, now time.Time) (int, error) {
	target := staff * 187
	if target < 300 {
		target = 300
	}
	if target > 50000 {
		target = 50000
	}
	var seeded int
	if err := tx.QueryRowContext(ctx, `SELECT count(*)::int FROM audit_log WHERE tenant_id = $1 AND request_id = 'seed-reports-1'`, tid).Scan(&seeded); err != nil {
		return 0, err
	}
	if seeded > 0 {
		return 0, nil
	}
	if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('audit:' || $1::text, 0))`, tid); err != nil {
		return 0, err
	}
	prev, seq := core.GenesisHash, int64(0)
	err := tx.QueryRowContext(ctx, `SELECT seq, hash FROM audit_log WHERE tenant_id = $1 ORDER BY seq DESC LIMIT 1`, tid).Scan(&seq, &prev)
	if err != nil && !strings.Contains(err.Error(), "no rows") {
		return 0, err
	}
	var users []auditUser
	rows, err := tx.QueryContext(ctx, `SELECT id, name FROM users WHERE tenant_id = $1 ORDER BY email`, tid)
	if err != nil {
		return 0, err
	}
	for rows.Next() {
		var u auditUser
		if err := rows.Scan(&u.id, &u.label); err != nil {
			rows.Close()
			return 0, err
		}
		users = append(users, u)
	}
	rows.Close()
	if len(users) == 0 {
		return 0, nil
	}
	pools := map[string][]string{"user": nil, "employee": nil, "claim": nil, "run": nil, "report": nil, "role": nil}
	load := func(key, q string) error {
		rs, err := tx.QueryContext(ctx, q, tid)
		if err != nil {
			return err
		}
		defer rs.Close()
		for rs.Next() {
			var s string
			if err := rs.Scan(&s); err != nil {
				return err
			}
			pools[key] = append(pools[key], s)
		}
		return rs.Err()
	}
	for key, q := range map[string]string{
		"employee": `SELECT id::text FROM employees WHERE tenant_id = $1 ORDER BY id LIMIT 600`,
		"claim":    `SELECT id::text FROM expense_claims WHERE tenant_id = $1 ORDER BY id LIMIT 600`,
		"run":      `SELECT id::text FROM payroll_runs WHERE tenant_id = $1 ORDER BY id LIMIT 200`,
		"role":     `SELECT key FROM roles WHERE tenant_id = $1 ORDER BY key`,
	} {
		if err := load(key, q); err != nil {
			return 0, err
		}
	}
	for _, r := range reportKeys() {
		pools["report"] = append(pools["report"], r)
	}
	var entities []uuid.UUID
	rs, err := tx.QueryContext(ctx, `SELECT id FROM entities WHERE tenant_id = $1 ORDER BY id`, tid)
	if err != nil {
		return 0, err
	}
	for rs.Next() {
		var id uuid.UUID
		if err := rs.Scan(&id); err != nil {
			rs.Close()
			return 0, err
		}
		entities = append(entities, id)
	}
	rs.Close()

	rng := rand.New(rand.NewSource(int64(tid[2])<<16 | int64(tid[3])<<8 | 7)) // #nosec G404 -- demo seed data only, never runs outside seeding (not security relevant)
	total := 0
	for _, k := range auditKinds {
		total += k.weight
	}
	// event times: weekday office hours, ascending
	end, begin := now.Add(-time.Hour), now.AddDate(-3, 0, 0)
	times := make([]time.Time, target)
	for i := range times {
		for {
			t := begin.Add(time.Duration(rng.Int63n(int64(end.Sub(begin)))))
			if wd := t.Weekday(); wd == time.Saturday || wd == time.Sunday {
				if rng.Intn(8) != 0 {
					continue
				}
			}
			if h := t.Hour(); (h < 7 || h > 18) && rng.Intn(6) != 0 {
				continue
			}
			times[i] = t.Truncate(time.Microsecond)
			break
		}
	}
	sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })

	b := &bulk{}
	const head = `INSERT INTO audit_log (id, tenant_id, seq, occurred_at, actor_type, actor_id, actor_label, action, object_type, object_id, entity_id, ip, user_agent, result, sensitive, request_id, payload, prev_hash, hash) VALUES `
	tidS := tid.String()
	for i := 0; i < target; i++ {
		pickN := rng.Intn(total)
		var k auditKind
		for _, c := range auditKinds {
			if pickN < c.weight {
				k = c
				break
			}
			pickN -= c.weight
		}
		u := users[rng.Intn(len(users))]
		actorType, actorLabel := "user", u.label
		var actor any = u.id
		actorStr := u.id.String()
		if k.system {
			actorType, actorLabel, actor, actorStr = "system", "System", nil, ""
		}
		objID := ""
		if pool := pools[k.pool]; k.pool == "user" {
			objID = u.id.String()
		} else if len(pool) > 0 {
			objID = pool[rng.Intn(len(pool))]
		}
		var ent any
		entStr := ""
		if len(entities) > 0 && k.pool != "user" && k.pool != "role" && k.pool != "report" {
			e := entities[rng.Intn(len(entities))]
			ent, entStr = e, e.String()
		}
		payload := auditPayload(rng, k)
		ip, ua := auditIPs[rng.Intn(len(auditIPs))], auditAgents[rng.Intn(len(auditAgents))]
		if k.system {
			ip, ua = "", ""
		}
		seq++
		reqID := "seed-reports-" + strconv.Itoa(i+1)
		t := times[i]
		sens := "f"
		if k.sensitive {
			sens = "t"
		}
		hash := core.ChainHash(prev, tidS, strconv.FormatInt(seq, 10), core.TimestampString(t), actorType, actorStr, actorLabel, k.action, k.objType, objID, entStr, ip, ua, k.result, sens, reqID, payload)
		b.row(core.NewID(), tid, seq, t, actorType, actor, actorLabel, k.action, k.objType, objID, ent, ip, ua, k.result, k.sensitive, reqID, payload, prev, hash)
		prev = hash
		if b.full(60000) {
			if err := flush(ctx, tx, b, head, ``); err != nil {
				return 0, err
			}
		}
	}
	if err := flush(ctx, tx, b, head, ``); err != nil {
		return 0, err
	}
	return target, nil
}

// auditPayload builds the canonical payload JSON (sorted keys, as core writes it).
func auditPayload(rng *rand.Rand, k auditKind) string {
	var before, after any
	meta := map[string]any{"seed": "reports"}
	if k.change {
		switch {
		case strings.HasPrefix(k.action, "payroll."):
			n := 40 + rng.Intn(260)
			before = map[string]any{"status": "draft", "employee_count": n}
			after = map[string]any{"status": strings.TrimPrefix(k.action, "payroll.run."), "employee_count": n, "total_net_minor": int64(n) * (30000000 + int64(rng.Intn(20000000)))}
		case strings.HasPrefix(k.action, "expenses."):
			before = map[string]any{"status": "submitted"}
			after = map[string]any{"status": strings.TrimPrefix(k.action, "expenses.claim.")}
		case strings.HasPrefix(k.action, "timeoff."):
			before = map[string]any{"status": "pending"}
			after = map[string]any{"status": strings.TrimPrefix(k.action, "timeoff.request.")}
		case k.action == "people.employee.update":
			before = map[string]any{"job_title": "Analyst"}
			after = map[string]any{"job_title": "Senior Analyst"}
		default:
			before = map[string]any{"state": "before"}
			after = map[string]any{"state": "after"}
		}
	}
	b, _ := json.Marshal(map[string]any{"before": before, "after": after, "meta": meta})
	return string(b)
}

func reportKeys() []string {
	out := make([]string, len(catalogue))
	for i, r := range catalogue {
		out[i] = r.Key
	}
	sort.Strings(out)
	return out
}
