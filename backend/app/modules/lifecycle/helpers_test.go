package lifecycle_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

type tenantEnv struct {
	slug   string
	id     uuid.UUID
	entity uuid.UUID
}

func env(t *testing.T, slug string) tenantEnv {
	t.Helper()
	testkit.Boot(t)
	ti, err := core.TenantBySlug(context.Background(), slug)
	require.NoError(t, err)
	e := tenantEnv{slug: slug, id: ti.ID}
	require.NoError(t, core.WithTenantTx(context.Background(), ti.ID, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `SELECT id FROM entities WHERE tenant_id=$1 ORDER BY code LIMIT 1`, ti.ID).Scan(&e.entity)
	}))
	return e
}

func (e tenantEnv) tx(t *testing.T, fn func(ctx context.Context, db core.DBTX) error) {
	t.Helper()
	require.NoError(t, core.WithTenantTx(context.Background(), e.id, fn))
}

func (e tenantEnv) newEmployee(t *testing.T, dept string, start time.Time, status string) (uuid.UUID, string) {
	t.Helper()
	u := testkit.Unique()
	email := fmt.Sprintf("lc.%s@%s.test", u, e.slug)
	var id uuid.UUID
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `INSERT INTO employees (tenant_id, entity_id, employee_number, first_name, last_name, work_email, department_id, job_title, status, start_date, country, pay_currency)
			VALUES ($1,$2,$3,'Case',$4,$5,(SELECT id FROM departments WHERE tenant_id=$1 AND name=$6 LIMIT 1),'Analyst',$7,$8,'NG','NGN') RETURNING id`,
			e.id, e.entity, "LC-"+u, "Person"+u, email, dept, status, start).Scan(&id)
	})
	return id, email
}

func (e tenantEnv) emit(t *testing.T, name string, payload map[string]any) {
	t.Helper()
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return core.Emit(c, db, e.id, core.DomainEvent{Name: name, ObjectType: "test", ObjectID: uuid.New(), Payload: payload})
	})
}

func (e tenantEnv) scalar(t *testing.T, q string, args ...any) string {
	t.Helper()
	var out string
	e.tx(t, func(c context.Context, db core.DBTX) error { return db.QueryRowContext(c, q, args...).Scan(&out) })
	return out
}

func (e tenantEnv) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	e.tx(t, func(c context.Context, db core.DBTX) error { return db.QueryRowContext(c, q, args...).Scan(&n) })
	return n
}

func (e tenantEnv) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	e.tx(t, func(c context.Context, db core.DBTX) error {
		_, err := db.ExecContext(c, q, args...)
		return err
	})
}

func day(t time.Time) string { return t.Format("2006-01-02") }

func midnight(d int) time.Time {
	n := time.Now().UTC()
	return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, d)
}

type users struct{ owner, hr, it, finance, mgr, emp, acme testkit.Tokens }

func login(t *testing.T) users {
	return users{
		owner:   testkit.Demo(t, "cray", "owner@cray.test"),
		hr:      testkit.Demo(t, "cray", "amina.okafor@cray.test"),
		it:      testkit.Demo(t, "cray", "chidi.eze@cray.test"),
		finance: testkit.Demo(t, "cray", "ngozi.amadi@cray.test"),
		mgr:     testkit.Demo(t, "cray", "kwame.mensah@cray.test"),
		emp:     testkit.Demo(t, "cray", "tunde.bello@cray.test"),
		acme:    testkit.Demo(t, "acme", "admin@acme.test"),
	}
}

func call(t *testing.T, method, path string, tok testkit.Tokens, body any) *testkit.Resp {
	t.Helper()
	// every mutating call carries a fresh Idempotency-Key (mandatory on provisioning, secret and offboarding routes)
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: tok.Access, Body: body, Headers: map[string]string{"Idempotency-Key": "t-" + testkit.Unique() + "-key"}})
}

// hire creates an employee and emits employee.hired, returning the employee id and the new onboarding case id.
func (e tenantEnv) hire(t *testing.T, start time.Time) (uuid.UUID, string) {
	t.Helper()
	emp, _ := e.newEmployee(t, "Finance", start, "onboarding")
	e.emit(t, "employee.hired", map[string]any{"employee_id": emp.String(), "start_date": day(start)})
	return emp, e.scalar(t, `SELECT id::text FROM lifecycle_cases WHERE tenant_id=$1 AND employee_id=$2 AND kind='onboarding'`, e.id, emp)
}

func taskID(t *testing.T, e tenantEnv, caseID, key string) string {
	t.Helper()
	return e.scalar(t, `SELECT id::text FROM lifecycle_tasks WHERE tenant_id=$1 AND case_id=$2 AND key=$3`, e.id, caseID, key)
}
