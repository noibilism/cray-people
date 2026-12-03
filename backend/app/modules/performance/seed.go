package performance

import (
	"context"
	"fmt"

	"crayhr/app/core"
)

// seedCycle describes one demo cycle. Dates are fixed so the data is deterministic.
type seedCycle struct {
	name                   string
	start, end             string
	self, mgr, cal         string
	status, phase          string
	opened, closed         string
	completion             int // percent of employees with a finished review (closed cycles)
	selfPct, mgrPct, calPc int // in progress cycle: cumulative thresholds (0..100)
}

var seedCycles = []seedCycle{
	{name: "2025 Annual Review", start: "2025-11-03", end: "2026-01-30", self: "2025-12-08", mgr: "2026-01-09", cal: "2026-01-30", status: "closed", phase: "calibration", opened: "2025-11-03", closed: "2026-02-06"},
	{name: "2026 Mid-Year Review", start: "2026-05-04", end: "2026-07-31", self: "2026-06-08", mgr: "2026-07-10", cal: "2026-07-31", status: "closed", phase: "calibration", opened: "2026-05-04", closed: "2026-08-07"},
	{name: "2026 Annual Review", start: "2026-11-02", end: "2027-01-29", self: "2026-12-07", mgr: "2027-01-08", cal: "2027-01-29", status: "open", phase: "manager", opened: "2026-11-02", selfPct: 70, mgrPct: 45, calPc: 10},
}

// Seed loads three cycles (two completed, one in progress), reviews for every employee, goals and
// OKRs, feedback and 1:1s. Everything is derived from employee numbers with hashtext(), so it is
// deterministic and runs as a handful of set-based statements. Idempotent: a tenant that already
// has the in-progress cycle is skipped.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM perf_cycles WHERE tenant_id=$1 AND name=$2)`, sc.TenantID, seedCycles[2].name).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	for _, c := range seedCycles {
		if _, err := db.ExecContext(ctx, `INSERT INTO perf_cycles (tenant_id, name, status, phase, start_date, end_date, self_review_due, manager_review_due, calibration_due, opened_at, closed_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10::date,NULLIF($11,'')::date)`,
			sc.TenantID, c.name, c.status, c.phase, c.start, c.end, c.self, c.mgr, c.cal, c.opened, c.closed); err != nil {
			return fmt.Errorf("seed cycle %s: %w", c.name, err)
		}
	}
	// reviews: every employee who had started 30 days before the cycle ended (or opened, for the live cycle)
	for i, c := range seedCycles {
		cutoff := "c.end_date - 30"
		if c.status == "open" {
			cutoff = "c.start_date"
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO perf_reviews (tenant_id, cycle_id, employee_id, entity_id, department_id, manager_id)
			SELECT e.tenant_id, c.id, e.id, e.entity_id, e.department_id, e.manager_id FROM employees e
			JOIN perf_cycles c ON c.tenant_id=e.tenant_id AND c.name=$2
			WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND e.start_date <= `+cutoff+`
			ON CONFLICT DO NOTHING`, sc.TenantID, c.name); err != nil {
			return fmt.Errorf("seed reviews %d: %w", i, err)
		}
	}
	// closed cycles: complete reviews with realistic distribution (8/24/46/17/5 percent for ratings 5..1)
	for _, c := range seedCycles[:2] {
		if _, err := db.ExecContext(ctx, `
WITH h AS (
  SELECT r.id, abs(hashtext(e.employee_number || '|mgr|' || c.name)) AS hm, abs(hashtext(e.employee_number || '|self|' || c.name)) AS hs,
         abs(hashtext(e.employee_number || '|txt|' || c.name)) AS ht, c.end_date, c.start_date, c.self_review_due, c.manager_review_due
  FROM perf_reviews r JOIN perf_cycles c ON c.tenant_id=r.tenant_id AND c.id=r.cycle_id AND c.name=$2
  JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id WHERE r.tenant_id=$1),
rated AS (
  SELECT h.*, CASE WHEN hm%100 < 8 THEN 5 WHEN hm%100 < 32 THEN 4 WHEN hm%100 < 78 THEN 3 WHEN hm%100 < 95 THEN 2 ELSE 1 END AS mgr
  FROM h)
UPDATE perf_reviews r SET status='completed',
  self_summary = (ARRAY['Delivered the main objectives of the period and supported the team through two busy releases.','Focused on reliability and customer outcomes; closed the open audit actions assigned to me.','Took on additional ownership this period and improved turnaround times across my area.','Worked closely with partner teams to ship on schedule and documented the processes I changed.'])[1 + rated.ht % 4],
  self_strengths = (ARRAY['Ownership and follow through','Collaboration across teams','Attention to detail','Clear communication'])[1 + rated.ht % 4],
  self_improvements = (ARRAY['Delegate earlier','Plan estimates with more buffer','Share progress updates more often','Invest more time in mentoring'])[1 + (rated.ht / 7) % 4],
  self_rating = least(5, greatest(1, rated.mgr + (rated.hs % 3) - 1)),
  self_submitted_at = rated.self_review_due - ((rated.hs % 9) + 1),
  mgr_rating = rated.mgr,
  mgr_comment = (ARRAY['Consistent performer who meets expectations and is dependable under pressure.','Strong period. Raised the quality bar and helped teammates grow.','Solid delivery; the next step is to broaden influence beyond the immediate team.','Good progress, with clear areas to work on in planning and stakeholder updates.'])[1 + (rated.ht / 3) % 4],
  mgr_submitted_at = rated.manager_review_due - ((rated.hm % 7) + 1),
  mgr_submitted_by = r.manager_id,
  final_rating = CASE WHEN rated.hm % 10 = 0 THEN least(5, rated.mgr + 1) WHEN rated.hm % 10 = 1 THEN greatest(1, rated.mgr - 1) ELSE rated.mgr END,
  calibrated_at = CASE WHEN rated.hm % 10 < 2 THEN rated.manager_review_due + 3 END,
  updated_at = now()
FROM rated WHERE r.id = rated.id`, sc.TenantID, c.name); err != nil {
			return fmt.Errorf("seed closed reviews: %w", err)
		}
		// audit trail of the calibration changes
		if _, err := db.ExecContext(ctx, `INSERT INTO perf_rating_changes (tenant_id, review_id, changed_by, changed_by_name, from_rating, to_rating, reason, created_at)
			SELECT r.tenant_id, r.id, u.id, u.name, r.mgr_rating, r.final_rating, 'Calibration session: aligned with peers in the same grade', r.calibrated_at
			FROM perf_reviews r JOIN perf_cycles c ON c.tenant_id=r.tenant_id AND c.id=r.cycle_id AND c.name=$2
			CROSS JOIN LATERAL (SELECT id, name FROM users WHERE tenant_id=$1 ORDER BY email LIMIT 1) u
			WHERE r.tenant_id=$1 AND r.final_rating IS NOT NULL AND r.final_rating <> r.mgr_rating`, sc.TenantID, c.name); err != nil {
			return fmt.Errorf("seed rating changes: %w", err)
		}
	}
	// the in-progress cycle
	if _, err := db.ExecContext(ctx, `
WITH h AS (
  SELECT r.id, abs(hashtext(e.employee_number || '|live')) AS hp, abs(hashtext(e.employee_number || '|livetxt')) AS ht, lower(e.work_email) AS email
  FROM perf_reviews r JOIN perf_cycles c ON c.tenant_id=r.tenant_id AND c.id=r.cycle_id AND c.name=$2
  JOIN employees e ON e.tenant_id=r.tenant_id AND e.id=r.employee_id WHERE r.tenant_id=$1),
st AS (
  SELECT h.*, CASE
    WHEN email = 'tunde.bello@cray.test' THEN 'pending'
    WHEN email = 'kwame.mensah@cray.test' THEN 'self_submitted'
    WHEN hp%100 >= $3 THEN 'pending'
    WHEN hp%100 >= $4 THEN 'self_submitted'
    WHEN hp%100 >= $5 THEN 'manager_submitted'
    ELSE 'calibrated' END AS s,
    CASE WHEN hp%100 < 10 THEN 5 WHEN hp%100 < 35 THEN 4 WHEN hp%100 < 80 THEN 3 WHEN hp%100 < 95 THEN 2 ELSE 1 END AS mgr
  FROM h)
UPDATE perf_reviews r SET status = st.s,
  self_summary = CASE WHEN st.s <> 'pending' THEN (ARRAY['Shipped the year-end priorities and supported onboarding of new joiners.','Reduced manual work in my area and closed outstanding audit findings.','Strengthened partner relationships and improved delivery predictability.'])[1 + st.ht % 3] END,
  self_rating = CASE WHEN st.s <> 'pending' THEN least(5, greatest(1, st.mgr + (st.ht % 3) - 1)) END,
  self_submitted_at = CASE WHEN st.s <> 'pending' THEN now() - ((st.ht % 20) || ' days')::interval END,
  mgr_rating = CASE WHEN st.s IN ('manager_submitted','calibrated') THEN st.mgr END,
  mgr_comment = CASE WHEN st.s IN ('manager_submitted','calibrated') THEN (ARRAY['Reliable contributor; clear growth over the year.','Exceeded expectations on delivery and collaboration.','Meets expectations; focus next on planning and stakeholder updates.'])[1 + st.ht % 3] END,
  mgr_submitted_at = CASE WHEN st.s IN ('manager_submitted','calibrated') THEN now() - ((st.ht % 10) || ' days')::interval END,
  mgr_submitted_by = CASE WHEN st.s IN ('manager_submitted','calibrated') THEN r.manager_id END,
  final_rating = CASE WHEN st.s = 'calibrated' THEN st.mgr END,
  calibrated_at = CASE WHEN st.s = 'calibrated' THEN now() - interval '2 days' END,
  updated_at = now()
FROM st WHERE r.id = st.id`, sc.TenantID, seedCycles[2].name, seedCycles[2].selfPct, seedCycles[2].mgrPct, seedCycles[2].calPc); err != nil {
		return fmt.Errorf("seed live reviews: %w", err)
	}
	// goals: one objective for everyone, a second for 40%, and one or two key results aligned to the first
	if _, err := db.ExecContext(ctx, `
WITH e AS (
  SELECT e.tenant_id, e.id, e.entity_id, e.employee_number, abs(hashtext(e.employee_number || '|goal')) AS h FROM employees e
  WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice'))
INSERT INTO perf_goals (id, tenant_id, employee_id, entity_id, kind, title, description, target, progress, unit, status, due_date, created_at, cycle_id)
SELECT md5(e.id::text || 'obj1')::uuid, e.tenant_id, e.id, e.entity_id, 'objective',
  (ARRAY['Improve settlement reliability','Reduce customer onboarding time','Strengthen compliance controls','Increase partner integration coverage','Raise platform availability','Improve reconciliation accuracy','Grow merchant activation','Cut manual operations work'])[1 + e.h % 8],
  'Company objective for the year, owned individually.', 100, (e.h % 100)::numeric, 'percent',
  (ARRAY['on_track','on_track','on_track','at_risk','off_track','done'])[1 + (e.h / 7) % 6], DATE '2026-12-31', TIMESTAMPTZ '2026-02-02 09:00:00+00' + ((e.h % 120) || ' days')::interval,
  (SELECT id FROM perf_cycles WHERE tenant_id=e.tenant_id AND name='2026 Annual Review')
FROM e ON CONFLICT DO NOTHING`, sc.TenantID); err != nil {
		return fmt.Errorf("seed objectives: %w", err)
	}
	for k := 1; k <= 2; k++ {
		if _, err := db.ExecContext(ctx, `
WITH e AS (
  SELECT e.tenant_id, e.id, e.entity_id, e.employee_number, abs(hashtext(e.employee_number || '|kr`+fmt.Sprint(k)+`')) AS h FROM employees e
  WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice'))
INSERT INTO perf_goals (id, tenant_id, employee_id, entity_id, kind, parent_id, title, target, progress, unit, status, due_date, created_at)
SELECT md5(e.id::text || 'kr`+fmt.Sprint(k)+`')::uuid, e.tenant_id, e.id, e.entity_id, 'key_result', md5(e.id::text || 'obj1')::uuid,
  (ARRAY['Close 12 audit findings','Reach 99.9% uptime','Complete 4 partner integrations','Cut average handling time by 20%','Train 3 new joiners','Automate 5 manual reports'])[1 + e.h % 6],
  (ARRAY[12,100,4,20,3,5])[1 + e.h % 6], round((ARRAY[12,100,4,20,3,5])[1 + e.h % 6] * ((e.h / 5) % 100) / 100.0, 2),
  (ARRAY['findings','percent','integrations','percent','people','reports'])[1 + e.h % 6],
  (ARRAY['on_track','on_track','at_risk','done','on_track'])[1 + (e.h / 11) % 5], DATE '2026-12-31', TIMESTAMPTZ '2026-02-09 09:00:00+00' + ((e.h % 100) || ' days')::interval
FROM e WHERE `+fmt.Sprintf("%d", k)+` = 1 OR e.h % 3 <> 0 ON CONFLICT DO NOTHING`, sc.TenantID); err != nil {
			return fmt.Errorf("seed key results: %w", err)
		}
	}
	// feedback: two items per employee from different colleagues, spread over three years
	if _, err := db.ExecContext(ctx, `
WITH emp AS (SELECT id, row_number() OVER (ORDER BY employee_number) AS rn, count(*) OVER () AS n, manager_id FROM employees WHERE tenant_id=$1 AND status IN ('active','on_leave','notice')),
pairs AS (
  SELECT a.id AS to_id, b.id AS from_id, k, abs(hashtext(a.id::text || k::text)) AS h
  FROM emp a CROSS JOIN generate_series(1,2) k JOIN emp b ON b.rn = ((a.rn * 7 + k * 13) % a.n) + 1 AND b.id <> a.id)
INSERT INTO perf_feedback (tenant_id, from_id, to_id, message, visibility, created_at)
SELECT $1, from_id, to_id,
  (ARRAY['Great job on the release. Calm under pressure and very clear updates.','Thanks for the help unblocking the reconciliation issue, it saved us a day.','Your documentation made the handover painless. Appreciate it.','Really liked how you handled the partner escalation.','Strong ownership on the audit actions, keep it up.','Helpful review comments, they made the change much better.'])[1 + h % 6],
  CASE WHEN h % 4 = 0 THEN 'manager' ELSE 'recipient' END,
  TIMESTAMPTZ '2023-12-15 10:00:00+00' + ((h % 1090) || ' days')::interval
FROM pairs ON CONFLICT DO NOTHING`, sc.TenantID); err != nil {
		return fmt.Errorf("seed feedback: %w", err)
	}
	return seedOneOnOnes(ctx, db, sc)
}

func seedOneOnOnes(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.manager_id, abs(hashtext(e.employee_number || '|oo')) FROM employees e
		WHERE e.tenant_id=$1 AND e.manager_id IS NOT NULL AND e.status IN ('active','on_leave','notice') ORDER BY e.employee_number`, sc.TenantID)
	if err != nil {
		return err
	}
	type rel struct {
		emp, mgr string
		h        int
	}
	var rels []rel
	for rows.Next() {
		var r rel
		if err := rows.Scan(&r.emp, &r.mgr, &r.h); err != nil {
			rows.Close()
			return err
		}
		rels = append(rels, r)
	}
	rows.Close()
	notes := []string{
		"Reviewed progress on goals. Agreed to focus on the reconciliation backlog first.",
		"Discussed workload and upcoming leave. No blockers this fortnight.",
		"Career conversation: interested in a lead role next year. Will shadow the team lead on planning.",
		"Feedback from the partner team was positive. Follow up on documentation before month end.",
	}
	for _, r := range rels {
		for m := 0; m < 2; m++ {
			var id string
			days := 14 + (r.h%20)*3 + m*28
			if err := db.QueryRowContext(ctx, `INSERT INTO perf_one_on_ones (tenant_id, manager_id, employee_id, scheduled_for, agenda, created_by)
				VALUES ($1,$2,$3, TIMESTAMPTZ '2026-12-01 10:00:00+00' - ($4 || ' days')::interval, $5, $2) RETURNING id::text`,
				sc.TenantID, r.mgr, r.emp, fmt.Sprint(days), "Goals, workload, development").Scan(&id); err != nil {
				return err
			}
			body := notes[(r.h+m)%len(notes)]
			enc, err := sc.Crypto.EncryptString(sc.TenantID, ooLabel, body)
			if err != nil {
				return err
			}
			author := r.mgr
			if (r.h+m)%3 == 0 {
				author = r.emp
			}
			if _, err := db.ExecContext(ctx, `INSERT INTO perf_one_on_one_notes (tenant_id, one_on_one_id, author_id, body_enc) VALUES ($1,$2,$3,$4)`, sc.TenantID, id, author, enc); err != nil {
				return err
			}
		}
	}
	return nil
}
