package career_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/testkit"
)

const (
	tenant   = "cray"
	hrEmail  = "amina.okafor@cray.test"
	mgrEmail = "kwame.mensah@cray.test"
	empEmail = "tunde.bello@cray.test"
)

func tok(t *testing.T, ten, email string) string { return testkit.Demo(t, ten, email).Access }

func do(t *testing.T, method, path, token string, body any) *testkit.Resp {
	t.Helper()
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body})
}

func must(t *testing.T, r *testkit.Resp, status int) *testkit.Resp {
	t.Helper()
	require.Equal(t, status, r.Status, string(r.Body))
	return r
}

func inTx(t testing.TB, ten string, fn func(ctx context.Context, db core.DBTX) error) {
	t.Helper()
	require.NoError(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, ten), fn))
}

func sqlRow(t *testing.T, ten, q string, args []any, dest ...any) {
	t.Helper()
	inTx(t, ten, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, q, args...).Scan(dest...)
	})
}

func sqlExec(t testing.TB, ten, q string, args ...any) {
	t.Helper()
	inTx(t, ten, func(ctx context.Context, db core.DBTX) error {
		_, err := db.ExecContext(ctx, q, args...)
		return err
	})
}

func count(t *testing.T, ten, q string, args ...any) int {
	var n int
	sqlRow(t, ten, q, args, &n)
	return n
}

func empID(t *testing.T, email string) string {
	var id string
	sqlRow(t, tenant, `SELECT id::text FROM employees WHERE lower(work_email)=lower($1)`, []any{email}, &id)
	return id
}

// resetEmployee removes every career row of an employee so a test starts clean (and leaves nothing behind).
func resetEmployee(t testing.TB, emp string) {
	t.Helper()
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		for _, q := range []string{
			`DELETE FROM career_plans WHERE employee_id=$1`,
			`DELETE FROM career_employee_levels WHERE employee_id=$1`,
		} {
			if _, err := db.ExecContext(ctx, q, emp); err != nil {
				return err
			}
		}
		return nil
	})
}

var rankMu sync.Mutex

// fixture is a family and three consecutive levels (two in one grade, one in the next) created through the API.
type fixture struct {
	family         string
	l1, l2, l3     string
	grade1, grade2 string
	hr             string
}

// newFixture builds a private ladder piece at the end of the tenant ladder and archives it when the test ends, so other
// tests and the next run see the ladder as before.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	rankMu.Lock()
	defer rankMu.Unlock()
	hr := tok(t, tenant, hrEmail)
	var g1, g2 string
	sqlRow(t, tenant, `SELECT (SELECT id::text FROM grades ORDER BY level, id LIMIT 1), (SELECT id::text FROM grades ORDER BY level DESC, id LIMIT 1)`, nil, &g1, &g2)
	f := &fixture{hr: hr, grade1: g1, grade2: g2}
	var top int
	sqlRow(t, tenant, `SELECT coalesce(max(rank),0) FROM career_levels`, nil, &top)
	fam := must(t, do(t, "POST", "/admin/career/families", hr, map[string]any{"name": "QA family " + testkit.Unique(), "code": "QA" + testkit.Unique()}), 201)
	f.family = fam.Data()["id"].(string)
	mk := func(grade string, rank int) string {
		r := must(t, do(t, "POST", "/admin/career/levels", hr, map[string]any{"grade_id": grade, "title": "QA level " + testkit.Unique(), "rank": rank}), 201)
		return r.Data()["id"].(string)
	}
	f.l1 = mk(g1, top+1)
	f.l2 = mk(g1, top+2)
	f.l3 = mk(g2, top+3)
	t.Cleanup(func() {
		sqlExec(t, tenant, `UPDATE career_levels SET active=false WHERE id = ANY($1::uuid[])`, fmt.Sprintf("{%s,%s,%s}", f.l1, f.l2, f.l3))
		sqlExec(t, tenant, `UPDATE career_families SET active=false WHERE id=$1`, f.family)
	})
	return f
}

func mapEmp(t *testing.T, f *fixture, level string, emps ...string) *testkit.Resp {
	t.Helper()
	return must(t, do(t, "POST", "/admin/career/map", f.hr, map[string]any{"employee_ids": emps, "family_id": f.family, "level_id": level}), 200)
}

// scopedHR creates an hr_admin login limited to one entity.
func scopedHR(t *testing.T, entity string) string {
	t.Helper()
	email, pw := testkit.NewUser(t, tenant, "hr_admin")
	login := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/login", Tenant: tenant, Body: map[string]any{"email": email, "password": pw, "token_delivery": "body"}})
	require.Equal(t, 200, login.Status, string(login.Body))
	step := login.Str("mfa_token")
	enrol := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/enroll", Tenant: tenant, Body: map[string]any{"mfa_token": step}})
	require.Equal(t, 200, enrol.Status, string(enrol.Body))
	code, err := core.TOTPCode(enrol.Str("secret"), time.Now())
	require.NoError(t, err)
	ok := testkit.Do(t, testkit.Req{Method: "POST", Path: "/auth/mfa/confirm", Tenant: tenant, Body: map[string]any{"mfa_token": step, "code": code, "token_delivery": "body"}})
	require.Equal(t, 200, ok.Status, string(ok.Body))
	var uid uuid.UUID
	sqlRow(t, tenant, `SELECT id FROM users WHERE email=$1`, []any{email}, &uid)
	owner := tok(t, tenant, "owner@cray.test")
	r := do(t, "POST", "/admin/users/"+uid.String()+"/roles", owner, map[string]any{"roles": []map[string]any{{"role": "hr_admin", "entity_id": entity}}})
	require.Equal(t, 200, r.Status, string(r.Body))
	return ok.Str("access_token")
}

// employeeIn returns an active employee of an entity other than the given ones (skip rows first).
func employeeIn(t *testing.T, entity string, skip int) string {
	var id string
	sqlRow(t, tenant, `SELECT id::text FROM employees WHERE entity_id=$1 AND status='active' ORDER BY employee_number OFFSET $2 LIMIT 1`, []any{entity, skip}, &id)
	return id
}

func entityOf(t *testing.T, emp string) string {
	var id string
	sqlRow(t, tenant, `SELECT entity_id::text FROM employees WHERE id=$1`, []any{emp}, &id)
	return id
}
