package career

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// StagingDemo wires Career and Growth test data into one tenant on STAGING only: the ladder (when missing), a spread of mapped
// employees, and a few plans with goals, course links and comments, so testers have something to open. It refuses every
// environment except staging, and only runs when CAREER_DEMO_SEED=true. Idempotent: a tenant that already has a mapped employee is
// left alone. Unlike the demo seed, mapping people here is on purpose: it is test data, not what HR does in production.
func StagingDemo(ctx context.Context) error {
	cfg := core.Svc().Cfg
	if !core.EnvBool("CAREER_DEMO_SEED", false) {
		return nil
	}
	if cfg.Env != "staging" {
		return fmt.Errorf("career demo data only loads when APP_ENV is staging (got %q)", cfg.Env)
	}
	slug := strings.TrimSpace(os.Getenv("CAREER_DEMO_TENANT"))
	if slug == "" {
		slug = "cray"
	}
	var tenantID uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id FROM tenants WHERE lower(slug)=lower($1)`, slug).Scan(&tenantID)
	}); err != nil {
		return fmt.Errorf("career demo: tenant %q: %w", slug, err)
	}
	return core.WithTenantTx(ctx, tenantID, func(c context.Context, db core.DBTX) error { return LoadDemo(c, db, tenantID) })
}

// LoadDemo adds the ladder when missing, then maps people and builds plans once. It checks no environment: the caller does.
func LoadDemo(ctx context.Context, db core.DBTX, tenantID uuid.UUID) error {
	if err := seedLadder4(ctx, db, tenantID); err != nil {
		return err
	}
	var mapped bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM career_employee_levels WHERE tenant_id=$1)`, tenantID).Scan(&mapped); err != nil {
		return err
	}
	if mapped {
		return nil
	}
	return loadDemoPeople(ctx, db, tenantID)
}

type demoEmp struct {
	id                uuid.UUID
	userID, managerID uuid.NullUUID
}

func loadDemoPeople(ctx context.Context, db core.DBTX, tenantID uuid.UUID) error {
	fams, err := ids(ctx, db, `SELECT id FROM career_families WHERE tenant_id=$1 AND active ORDER BY sort, name`, tenantID)
	if err != nil || len(fams) == 0 {
		return err
	}
	lvls, err := ids(ctx, db, `SELECT id FROM career_levels WHERE tenant_id=$1 AND active ORDER BY rank`, tenantID)
	if err != nil || len(lvls) == 0 {
		return err
	}
	courses, err := ids(ctx, db, `SELECT id FROM learn_courses WHERE tenant_id=$1 AND status='published' ORDER BY created_at LIMIT 4`, tenantID)
	if err != nil {
		return err
	}
	rows, err := db.QueryContext(ctx, `SELECT id, user_id, manager_id FROM employees WHERE tenant_id=$1 AND status='active' ORDER BY created_at, id LIMIT 16`, tenantID)
	if err != nil {
		return err
	}
	var emps []demoEmp
	for rows.Next() {
		var e demoEmp
		if err := rows.Scan(&e.id, &e.userID, &e.managerID); err != nil {
			rows.Close()
			return err
		}
		emps = append(emps, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	var firstPlan uuid.UUID
	var firstUser uuid.NullUUID
	low := len(lvls)
	if low > 8 {
		low = 8 // spread the demo people over the first eight titles
	}
	for i, e := range emps {
		fid, lid := fams[i%len(fams)], lvls[(i*3)%low]
		if _, err := db.ExecContext(ctx, `INSERT INTO career_employee_levels (tenant_id, employee_id, family_id, level_id) VALUES ($1,$2,$3,$4)`, tenantID, e.id, fid, lid); err != nil {
			return fmt.Errorf("demo map: %w", err)
		}
		if i >= 6 { // plans for the first six only; the rest stay mapped with no plan
			continue
		}
		var planID uuid.UUID
		status := "active"
		if i == 5 {
			status = "draft"
		}
		if err := db.QueryRowContext(ctx, `INSERT INTO career_plans (tenant_id, employee_id, status, review_cycle_note, created_by) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tenantID, e.id, status, "Reviewed each quarter with the review cycle.", e.userID).Scan(&planID); err != nil {
			return fmt.Errorf("demo plan: %w", err)
		}
		if i == 0 {
			firstPlan, firstUser = planID, e.userID
		}
		goals := []struct {
			title, desc, st, by string
			agreed              bool
			days                int
			useCourse           bool
		}{
			{"Lead a settlement reconciliation end to end", "Own one full month close of the reconciliation for my family and present the exceptions.", "in_progress", "employee", false, 90, false},
			{"Complete a core course for the next level", "Finish a course from the library that the next level asks for.", "not_started", "manager", true, 120, true},
			{"Mentor one Junior Associate", "Meet every two weeks and share what I learn.", "done", "employee", true, -10, false},
		}
		if status == "draft" {
			goals = goals[:1]
		}
		for gi, g := range goals {
			var course any
			if g.useCourse && len(courses) > 0 {
				course = courses[(i+gi)%len(courses)]
			}
			var agreedBy, agreedAt any
			if g.agreed {
				if e.managerID.Valid {
					_ = db.QueryRowContext(ctx, `SELECT user_id FROM employees WHERE tenant_id=$1 AND id=$2`, tenantID, e.managerID.UUID).Scan(&agreedBy)
				}
				agreedAt = time.Now().UTC()
			}
			var goalID uuid.UUID
			if err := db.QueryRowContext(ctx, `INSERT INTO career_goals (tenant_id, plan_id, title, description, target_date, status, course_id, proposed_by, agreed, agreed_by, agreed_at, created_by)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12) RETURNING id`,
				tenantID, planID, g.title, g.desc, time.Now().UTC().AddDate(0, 0, g.days).Format("2006-01-02"), g.st, course, g.by, g.agreed, agreedBy, agreedAt, e.userID).Scan(&goalID); err != nil {
				return fmt.Errorf("demo goal: %w", err)
			}
			if gi == 0 && e.userID.Valid {
				if _, err := db.ExecContext(ctx, `INSERT INTO career_comments (tenant_id, plan_id, goal_id, author_user_id, body) VALUES ($1,$2,$3,$4,$5)`,
					tenantID, planID, goalID, e.userID.UUID, "I have the January file and will share a draft next week."); err != nil {
					return fmt.Errorf("demo comment: %w", err)
				}
			}
		}
	}
	// v1.1: a plan due date two months out (kept when HR already set one), and one check-in for the first plan that the
	// employee confirmed and the manager has not.
	if _, err := db.ExecContext(ctx, `INSERT INTO career_settings (tenant_id, plan_due_date) VALUES ($1, (now() AT TIME ZONE 'UTC')::date + 60) ON CONFLICT (tenant_id) DO NOTHING`, tenantID); err != nil {
		return fmt.Errorf("demo settings: %w", err)
	}
	if firstPlan != uuid.Nil && !firstUser.Valid { // demo employees often have no login: record any user of the tenant as the one who confirmed
		_ = db.QueryRowContext(ctx, `SELECT id FROM users WHERE tenant_id=$1 ORDER BY created_at, id LIMIT 1`, tenantID).Scan(&firstUser)
	}
	if firstPlan != uuid.Nil && firstUser.Valid {
		label, start, end := periodOf(time.Now())
		if _, err := db.ExecContext(ctx, `INSERT INTO career_checkins (tenant_id, plan_id, period, period_start, period_end, employee_confirmed_at, employee_confirmed_by, employee_note)
			VALUES ($1,$2,$3,$4,$5,now(),$6,$7) ON CONFLICT (tenant_id, plan_id, period) DO NOTHING`,
			tenantID, firstPlan, label, start, end, firstUser.UUID, "Good progress on the reconciliation goal."); err != nil {
			return fmt.Errorf("demo check-in: %w", err)
		}
	}
	return nil
}

func ids(ctx context.Context, db core.DBTX, q string, args ...any) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}
