package content

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/content/notify"
)

const (
	manualRemindGap = time.Hour
	sweepRemindGap  = 7 * 24 * time.Hour
)

// pendingEmployees lists the employees inside the audience who have not acknowledged the current version.
func pendingEmployees(ctx context.Context, db core.DBTX, tenant, policy uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT e.id FROM policies p JOIN employees e ON e.tenant_id=p.tenant_id AND e.status<>'terminated' AND `+audCond+`
		LEFT JOIN policy_acknowledgements k ON k.tenant_id=p.tenant_id AND k.policy_id=p.id AND k.version=p.current_version AND k.employee_id=e.id
		WHERE p.tenant_id=$1 AND p.id=$2 AND k.id IS NULL ORDER BY e.id LIMIT $3`, tenant, policy, limit)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	var out []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// remindPolicy notifies pending employees of a published policy and stamps last_reminded_at.
// A policy cannot be chased twice within an hour.
func remindPolicy(ctx context.Context, db core.DBTX, tenant uuid.UUID, pol polRow) (int, error) {
	return remindWithGap(ctx, db, tenant, pol, manualRemindGap, true)
}

func remindWithGap(ctx context.Context, db core.DBTX, tenant uuid.UUID, pol polRow, gap time.Duration, strict bool) (int, error) {
	var last *time.Time
	if err := db.QueryRowContext(ctx, `SELECT last_reminded_at FROM policies WHERE tenant_id=$1 AND id=$2`, tenant, pol.ID).Scan(&last); err != nil {
		return 0, core.ErrInternal(err)
	}
	if last != nil && time.Since(*last) < gap {
		if strict {
			return 0, core.ErrConflict("A reminder was already sent recently")
		}
		return 0, nil
	}
	ids, err := pendingEmployees(ctx, db, tenant, pol.ID, 5000)
	if err != nil {
		return 0, err
	}
	if len(ids) > 0 {
		_, err = notify.ToEmployees(ctx, db, tenant, ids, notify.Message{Kind: "policy.reminder", Title: "Reminder: please acknowledge " + pol.Title, Body: "This policy is waiting for your acknowledgement.", Link: "/policies?doc=" + pol.ID.String()})
		if err != nil {
			return 0, core.ErrInternal(err)
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE policies SET last_reminded_at=now() WHERE tenant_id=$1 AND id=$2`, tenant, pol.ID); err != nil {
		return 0, core.ErrInternal(err)
	}
	return len(ids), nil
}

// RunReminderSweep chases overdue acknowledgements in every active tenant: policies whose due date has
// passed (or falls within three days) and that were not chased during the last seven days.
func RunReminderSweep(ctx context.Context) (int, error) {
	var tenants []uuid.UUID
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
			tenants = append(tenants, id)
		}
		return rows.Err()
	}); err != nil {
		return 0, err
	}
	total := 0
	for _, t := range tenants {
		err := core.WithTenantTx(ctx, t, func(c context.Context, db core.DBTX) error {
			rows, err := db.QueryContext(c, `SELECT id, kind, title, status, requires_acknowledgement, current_version FROM policies
				WHERE tenant_id=$1 AND status='published' AND requires_acknowledgement AND published_at + ack_due_days * interval '1 day' <= now() + interval '3 days'
				AND (last_reminded_at IS NULL OR last_reminded_at < now() - interval '7 days') ORDER BY published_at LIMIT 50`, t)
			if err != nil {
				return err
			}
			var pols []polRow
			for rows.Next() {
				var r polRow
				if err := rows.Scan(&r.ID, &r.Kind, &r.Title, &r.Status, &r.Requires, &r.Current); err != nil {
					rows.Close()
					return err
				}
				pols = append(pols, r)
			}
			rows.Close()
			for _, r := range pols {
				n, err := remindWithGap(c, db, t, r, sweepRemindGap, false)
				if err != nil {
					return err
				}
				total += n
			}
			return nil
		})
		if err != nil {
			return total, err
		}
	}
	return total, nil
}

var jobsOnce sync.Once

// StartJobs runs the reminder sweep every six hours until ctx ends. It is idempotent (only the first call
// starts the loop). Register starts it with a background context unless APP_ENV=test or CONTENT_JOBS=false.
func StartJobs(ctx context.Context) {
	jobsOnce.Do(func() { go reminderLoop(ctx) })
}

func reminderLoop(ctx context.Context) {
	{
		t := time.NewTicker(6 * time.Hour)
		defer t.Stop()
		for {
			if n, err := RunReminderSweep(ctx); err != nil {
				core.Log().Error("policy reminder sweep failed", "err", err.Error())
			} else if n > 0 {
				core.Log().Info("policy reminders sent", "count", n)
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}
}
