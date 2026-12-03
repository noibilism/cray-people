package lifecycle

import (
	"context"
	"os"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// RunRetention archives offboarding cases whose 90 day retention window has passed: exit interview notes, final pay notes
// and the handover list are erased, the checklist and audit trail stay. It is idempotent.
func RunRetention(ctx context.Context, tenantID uuid.UUID, now time.Time) (int, error) {
	n := 0
	err := core.WithTenantTx(ctx, tenantID, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `UPDATE lifecycle_cases SET purged_at=$2, handover='[]'::jsonb, exit_notes='', final_pay_notes='', updated_at=$2
			WHERE tenant_id=$1 AND kind='offboarding' AND purged_at IS NULL AND retention_until <= $3::date RETURNING id, employee_id`, tenantID, now, now.Format(dayLayout))
		if err != nil {
			return err
		}
		type pair struct{ id, emp uuid.UUID }
		var ps []pair
		for rows.Next() {
			var p pair
			if err := rows.Scan(&p.id, &p.emp); err != nil {
				rows.Close()
				return err
			}
			ps = append(ps, p)
		}
		rows.Close()
		for _, p := range ps {
			n++
			if err := core.Audit.Record(c, core.AuditEvent{TenantID: tenantID, Action: "lifecycle.offboarding.purge", ObjectType: "lifecycle_case", ObjectID: p.id.String(),
				After: map[string]any{"employee_id": p.emp.String(), "reason": "retention period ended"}}); err != nil {
				return err
			}
			if err := core.Emit(c, db, tenantID, core.DomainEvent{Name: "offboarding.retention.purged", ObjectType: "lifecycle_case", ObjectID: p.id,
				Payload: map[string]any{"employee_id": p.emp.String(), "case_id": p.id.String()}, IdempotencyKey: "offboarding-purged:" + p.id.String()}); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}

// RunAllTenants runs the retention job for every active tenant.
func RunAllTenants(ctx context.Context, now time.Time) (int, error) {
	var ids []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active' ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, id := range ids {
		n, err := RunRetention(ctx, id, now)
		total += n
		if err != nil {
			core.Log().Error("lifecycle retention failed", "tenant", id.String(), "err", err.Error())
		}
	}
	return total, nil
}

var jobsOnce sync.Once

// StartJobs launches the daily retention job. Safe to call more than once.
func StartJobs(ctx context.Context) {
	jobsOnce.Do(func() {
		go func() {
			t := time.NewTicker(6 * time.Hour)
			defer t.Stop()
			for {
				if n, err := RunAllTenants(ctx, time.Now().UTC()); err != nil {
					core.Log().Error("lifecycle retention tick failed", "err", err.Error())
				} else if n > 0 {
					core.Log().Info("offboarding cases archived", "count", n)
				}
				select {
				case <-ctx.Done():
					return
				case <-t.C:
				}
			}
		}()
	})
}

func startJobsFromEnv() {
	if os.Getenv("LIFECYCLE_JOBS") == "false" {
		return
	}
	if cfg := core.AppConfig(); cfg != nil && cfg.Env == "test" {
		return
	}
	StartJobs(context.Background())
}
