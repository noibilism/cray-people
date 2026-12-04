package people_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

// A failing employee.hired handler must not abort the hire or leave partial rows: its writes are rolled back to a
// savepoint, the failure is recorded on the event row for retry, and the other handlers still run.
func TestHireSurvivesFailingHandler(t *testing.T) {
	const marker = "Isolation Probe Role"
	core.Subscribe("employee.hired", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
		if e.Payload["job_title"] != marker {
			return nil
		}
		id, _ := e.Payload["employee_id"].(string)
		// an audit entry queued before the failure must not survive the savepoint rollback
		if err := core.Audit.Record(ctx, core.AuditEvent{Action: "test.probe.rolled_back", ObjectType: "employee", ObjectID: id}); err != nil {
			return err
		}
		// a partial write, then a statement that fails inside the database (which poisons a plain transaction)
		if _, err := db.ExecContext(ctx, `UPDATE employees SET job_title='PARTIAL' WHERE tenant_id=$1 AND id=$2`, tid, id); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO employees (id, tenant_id) VALUES ($1,$2)`, uuid.New(), tid); err != nil {
			return fmt.Errorf("probe handler: %w", err)
		}
		return nil
	})

	var ran sync.Map
	core.Subscribe("employee.hired", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
		if e.Payload["job_title"] == marker {
			ran.Store(e.Payload["employee_id"], true)
		}
		return nil
	})

	r := send(t, "POST", hrTok(t), "/admin/people", map[string]any{"first_name": "Iso", "last_name": "Probe" + testkit.Unique(), "email": "iso." + strings.ToLower(testkit.Unique()) + "@cray.test",
		"job_title": marker, "start_date": "2026-01-05"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := str(r.Data(), "id")

	tid := testkit.TenantID(t, "cray")
	var title, status, lastErr string
	var attempts int
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		if err := db.QueryRowContext(ctx, `SELECT job_title FROM employees WHERE tenant_id=$1 AND id=$2`, tid, id).Scan(&title); err != nil {
			return err
		}
		return db.QueryRowContext(ctx, `SELECT status, attempts, coalesce(last_error,'') FROM domain_events WHERE tenant_id=$1 AND name='employee.hired' AND object_id=$2`, tid, id).Scan(&status, &attempts, &lastErr)
	}))
	require.Equal(t, marker, title, "the failing handler's partial write was rolled back")
	require.Equal(t, "failed", status)
	require.Equal(t, 1, attempts)
	require.Contains(t, lastErr, "probe handler")
	_, others := ran.Load(id)
	require.True(t, others, "handlers after the failing one still ran")
	require.Equal(t, 200, get(t, hrTok(t), "/admin/people/"+id).Status)

	// F1: the rolled back handler's audit is gone, the hire's own audit stays
	require.Equal(t, 0, auditCount(t, `action='test.probe.rolled_back' AND object_id=$1`, id), "audit of rolled back work must not be written")
	require.Equal(t, 1, auditCount(t, `action='people.employee.create' AND object_id=$1`, id))

	// F2: the failure is visible to HR on the response, the detail and the history
	require.Len(t, r.Data()["incomplete_steps"], 1, string(r.Body))
	d := get(t, hrTok(t), "/admin/people/"+id).Data()
	require.Len(t, d["incomplete_steps"], 1)
	found := false
	for _, h := range d["history"].([]any) {
		desc := str(h.(map[string]any), "change")
		if strings.HasPrefix(desc, "Onboarding step failed: ") && strings.HasSuffix(desc, ", needs attention") {
			found = true
		}
	}
	require.True(t, found, "history carries an onboarding failure line")
	// retrying a handler that still fails keeps it failed and changes nothing else
	rr := send(t, "POST", hrTok(t), "/admin/people/"+id+"/onboarding/retry", nil)
	require.Equal(t, 200, rr.Status, string(rr.Body))
	require.Len(t, rr.Data()["still_failing"], 1)
	require.Equal(t, 0, auditCount(t, `action='test.probe.rolled_back' AND object_id=$1`, id), "a failed retry audits nothing from the handler")
}

// A failed onboarding handler can be re-run by HR once the cause is fixed; the retry is scoped, idempotent and audited.
func TestRetryOnboarding(t *testing.T) {
	const marker = "Retry Probe Role"
	var healed atomic.Bool
	core.Subscribe("employee.hired", func(ctx context.Context, db core.DBTX, tid uuid.UUID, e core.DomainEvent) error {
		if e.Payload["job_title"] != marker {
			return nil
		}
		id, _ := e.Payload["employee_id"].(string)
		if err := core.Audit.Record(ctx, core.AuditEvent{Action: "test.retry.step", ObjectType: "employee", ObjectID: id}); err != nil {
			return err
		}
		if !healed.Load() {
			return fmt.Errorf("not ready")
		}
		return nil
	})
	hr := hrTok(t)
	r := send(t, "POST", hr, "/admin/people", map[string]any{"first_name": "Retry", "last_name": "Probe" + testkit.Unique(), "email": "retry." + strings.ToLower(testkit.Unique()) + "@cray.test",
		"job_title": marker, "start_date": "2026-01-05"})
	require.Equal(t, 201, r.Status, string(r.Body))
	id := str(r.Data(), "id")
	require.Len(t, r.Data()["incomplete_steps"], 1)
	require.Equal(t, 0, auditCount(t, `action='test.retry.step' AND object_id=$1`, id))

	// nobody outside the employee's scope or without people:write can retry
	require.Equal(t, 404, send(t, "POST", acmeTok(t), "/admin/people/"+id+"/onboarding/retry", nil).Status)
	require.Equal(t, 403, send(t, "POST", empTok(t), "/admin/people/"+id+"/onboarding/retry", nil).Status)

	healed.Store(true)
	rr := send(t, "POST", hr, "/admin/people/"+id+"/onboarding/retry", nil)
	require.Equal(t, 200, rr.Status, string(rr.Body))
	require.Len(t, rr.Data()["retried"], 1)
	require.Empty(t, rr.Data()["still_failing"])
	require.Equal(t, 1, auditCount(t, `action='test.retry.step' AND object_id=$1`, id), "the retried handler's audit is written once it succeeds")
	require.Equal(t, 1, auditCount(t, `action='people.onboarding.retry' AND object_id=$1`, id))
	d := get(t, hr, "/admin/people/"+id).Data()
	require.Empty(t, d["incomplete_steps"])

	// idempotent: nothing left to run
	again := send(t, "POST", hr, "/admin/people/"+id+"/onboarding/retry", nil)
	require.Equal(t, 200, again.Status)
	require.Empty(t, again.Data()["retried"])
	require.Equal(t, 1, auditCount(t, `action='test.retry.step' AND object_id=$1`, id))
	require.Equal(t, 1, auditCount(t, `action='people.onboarding.retry' AND object_id=$1`, id))
}

// auditCount counts audit_log rows of the cray tenant matching a WHERE clause.
func auditCount(t *testing.T, where string, args ...any) int {
	t.Helper()
	tid := testkit.TenantID(t, "cray")
	var n int
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM audit_log WHERE tenant_id=$`+fmt.Sprint(len(args)+1)+` AND `+where, append(args, tid)...).Scan(&n)
	}))
	return n
}
