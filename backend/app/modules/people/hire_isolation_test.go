package people_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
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
}
