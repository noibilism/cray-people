package lifecycle

import (
	"context"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// SeedOrder places lifecycle seeds after people (100) and integrations (750), whose accounts and plans it reads.
func (*Module) SeedOrder() int { return 950 }

type seedPerson struct {
	id      uuid.UUID
	name    string
	startDt time.Time
}

// Seed loads six onboarding cases at different stages and two offboarding cases. Idempotent.
func (*Module) Seed(ctx context.Context, tx core.DBTX, sc core.SeedCtx) error {
	tid := sc.TenantID
	if _, err := ensureDefaultTemplate(ctx, tx, tid, "onboarding"); err != nil {
		return err
	}
	if _, err := ensureDefaultTemplate(ctx, tx, tid, "offboarding"); err != nil {
		return err
	}
	if err := seedOnboarding(ctx, tx, tid); err != nil {
		return err
	}
	return seedOffboarding(ctx, tx, tid)
}

func queryPeople(ctx context.Context, db core.DBTX, q string, args ...any) ([]seedPerson, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []seedPerson
	for rows.Next() {
		var p seedPerson
		if err := rows.Scan(&p.id, &p.name, &p.startDt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func markDone(ctx context.Context, db core.DBTX, tid, caseID uuid.UUID, keys ...string) error {
	_, err := db.ExecContext(ctx, `UPDATE lifecycle_tasks SET status='done', completed_at=coalesce(due_date::timestamptz, now()) + interval '10 hours'
		WHERE tenant_id=$1 AND case_id=$2 AND status='open' AND key = ANY(ARRAY(SELECT jsonb_array_elements_text($3::jsonb)))`, tid, caseID, jsonArr(keys))
	return err
}

func holding(ctx context.Context, db core.DBTX, tid, emp uuid.UUID, name, tag, status string) error {
	id := uuid.NewSHA1(uuid.NameSpaceOID, []byte(emp.String()+tag))
	var ret any
	if status == "returned" {
		ret = time.Now().UTC().Add(-48 * time.Hour)
	}
	_, err := db.ExecContext(ctx, `INSERT INTO lifecycle_asset_holdings (tenant_id, employee_id, asset_id, name, tag, status, returned_at) VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, asset_id, employee_id) DO NOTHING`, tid, emp, id, name, tag, status, ret)
	return err
}

func seedOnboarding(ctx context.Context, db core.DBTX, tid uuid.UUID) error {
	people, err := queryPeople(ctx, db, `SELECT id, first_name || ' ' || last_name, start_date FROM employees WHERE tenant_id=$1 AND status='onboarding' ORDER BY start_date, employee_number LIMIT 5`, tid)
	if err != nil {
		return err
	}
	more, err := queryPeople(ctx, db, `SELECT id, first_name || ' ' || last_name, start_date FROM employees WHERE tenant_id=$1 AND lower(work_email)='tunde.bello@cray.test'`, tid)
	if err != nil {
		return err
	}
	people = append(people, more...)
	// progress per case: task keys already done, from "just created" to "nearly finished".
	stages := [][]string{
		{"contract", "bank", "payroll", "desk", "laptop"},
		{"contract", "bank", "payroll"},
		{"contract"},
		{"contract", "bank"},
		{},
		{"contract", "bank", "payroll", "desk", "laptop", "accounts", "welcome", "handbook", "security"},
	}
	for i, p := range people {
		id, created, err := instantiate(ctx, db, tid, "onboarding", p.id, p.startDt, "", nil)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		stage := stages[i%len(stages)]
		if err := markDone(ctx, db, tid, id, stage...); err != nil {
			return err
		}
		for _, k := range stage {
			if k == "laptop" {
				if err := holding(ctx, db, tid, p.id, "Laptop (assigned at onboarding)", "ONB-"+p.id.String()[:6], "assigned"); err != nil {
					return err
				}
			}
		}
		if err := syncCase(ctx, db, tid, id); err != nil {
			return err
		}
	}
	return nil
}

func seedOffboarding(ctx context.Context, db core.DBTX, tid uuid.UUID) error {
	// Two long serving employees with no login and no direct reports, so the demo never strands anyone.
	people, err := queryPeople(ctx, db, `SELECT e.id, e.first_name || ' ' || e.last_name, e.start_date FROM employees e
		WHERE e.tenant_id=$1 AND e.status='active' AND e.user_id IS NULL AND e.start_date < current_date - 200
		  AND NOT EXISTS (SELECT 1 FROM employees r WHERE r.tenant_id=e.tenant_id AND r.manager_id=e.id)
		ORDER BY e.employee_number DESC LIMIT 2`, tid)
	if err != nil {
		return err
	}
	type spec struct {
		days   int
		reason string
	}
	specs := []spec{{12, "resignation"}, {-3, "redundancy"}}
	for i, p := range people {
		s := specs[i%len(specs)]
		last := today().AddDate(0, 0, s.days)
		id, created, err := instantiate(ctx, db, tid, "offboarding", p.id, last, s.reason, nil)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		if err := emitStarted(ctx, db, tid, id, p.id, last, s.reason, nil); err != nil {
			return err
		}
		tag := "LAP-" + p.id.String()[:6]
		if i == 0 {
			if err := holding(ctx, db, tid, p.id, "Laptop", tag, "assigned"); err != nil {
				return err
			}
			if err := holding(ctx, db, tid, p.id, "Phone", "PHN-"+p.id.String()[:6], "returned"); err != nil {
				return err
			}
			if err := markDone(ctx, db, tid, id, "notice", "handover"); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET exit_status='scheduled', exit_scheduled_at=$3,
				handover='[{"label":"Files and drives","value":"Transfer to line manager"},{"label":"Email","value":"Auto reply for 30 days, forward to team inbox"}]'::jsonb,
				final_pay_status='flagged', final_pay_notes='Includes accrued leave payout' WHERE tenant_id=$1 AND id=$2`, tid, id, last.AddDate(0, 0, -3).Add(10*time.Hour)); err != nil {
				return err
			}
		} else {
			if err := holding(ctx, db, tid, p.id, "Laptop", tag, "returned"); err != nil {
				return err
			}
			if err := markDone(ctx, db, tid, id, "notice", "handover", "exit_interview", "assets"); err != nil {
				return err
			}
			if _, err := db.ExecContext(ctx, `UPDATE lifecycle_cases SET access_status='revoked', access_revoked_at=now() - interval '3 days', exit_status='done',
				exit_scheduled_at=$3, exit_notes='Left for a role closer to home. Would recommend the team. Suggested clearer career paths.',
				handover='[{"label":"Customer accounts","value":"Reassigned to team lead"}]'::jsonb,
				final_pay_status='ready', final_pay_currency='NGN', final_pay_minor=45000000, final_pay_notes='Redundancy package per policy' WHERE tenant_id=$1 AND id=$2`,
				tid, id, last.AddDate(0, 0, -5).Add(10*time.Hour)); err != nil {
				return err
			}
		}
		if err := syncCase(ctx, db, tid, id); err != nil {
			return err
		}
	}
	return nil
}
