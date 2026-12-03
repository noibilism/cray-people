package integrations_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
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

// newEmployee inserts a fresh employee (unique email) in a department and returns its id and email.
func (e tenantEnv) newEmployee(t *testing.T, dept string, start time.Time, status string) (uuid.UUID, string) {
	t.Helper()
	u := testkit.Unique()
	email := fmt.Sprintf("it.%s@%s.test", u, e.slug)
	var id uuid.UUID
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, `INSERT INTO employees (tenant_id, entity_id, employee_number, first_name, last_name, work_email, department_id, job_title, status, start_date, country, pay_currency)
			VALUES ($1,$2,$3,'Test',$4,$5,(SELECT id FROM departments WHERE tenant_id=$1 AND name=$6 LIMIT 1),'Engineer',$7,$8,'NG','NGN') RETURNING id`,
			e.id, e.entity, "IT-"+u, "Person"+u, email, dept, status, start).Scan(&id)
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
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, q, args...).Scan(&out)
	})
	return out
}

func (e tenantEnv) count(t *testing.T, q string, args ...any) int {
	t.Helper()
	var n int
	e.tx(t, func(c context.Context, db core.DBTX) error {
		return db.QueryRowContext(c, q, args...).Scan(&n)
	})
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

type users struct{ owner, hr, it, emp, acme testkit.Tokens }

func login(t *testing.T) users {
	return users{
		owner: testkit.Demo(t, "cray", "owner@cray.test"),
		hr:    testkit.Demo(t, "cray", "amina.okafor@cray.test"),
		it:    testkit.Demo(t, "cray", "chidi.eze@cray.test"),
		emp:   testkit.Demo(t, "cray", "tunde.bello@cray.test"),
		acme:  testkit.Demo(t, "acme", "admin@acme.test"),
	}
}

func call(t *testing.T, method, path string, tok testkit.Tokens, body any) *testkit.Resp {
	t.Helper()
	// every mutating call carries a fresh Idempotency-Key (mandatory on provisioning, secret and offboarding routes)
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: tok.Access, Body: body, Headers: map[string]string{"Idempotency-Key": "t-" + testkit.Unique() + "-key"}})
}

// fakeProvider wraps the simulator and injects scripted failures per operation.
type fakeProvider struct {
	providers.Provider
	calls atomic.Int32
	fail  func(op string, n int) error // n is the 1 based call count of this op
	count map[string]*atomic.Int32
}

func newFake(fail func(op string, n int) error) *fakeProvider {
	f := &fakeProvider{Provider: providers.NewSimulated(providers.SimConfig{Provider: "jira"}), fail: fail, count: map[string]*atomic.Int32{}}
	for _, op := range []string{"create", "update", "suspend", "activate", "delete", "add_group", "remove_group", "test"} {
		f.count[op] = new(atomic.Int32)
	}
	return f
}

func (f *fakeProvider) hit(op string) error {
	f.calls.Add(1)
	n := int(f.count[op].Add(1))
	if f.fail != nil {
		return f.fail(op, n)
	}
	return nil
}

func (f *fakeProvider) Test(ctx context.Context) error { return f.hit("test") }
func (f *fakeProvider) CreateUser(ctx context.Context, u providers.UserSpec) (providers.Result, error) {
	if err := f.hit("create"); err != nil {
		return providers.Result{}, err
	}
	return f.Provider.CreateUser(ctx, u)
}
func (f *fakeProvider) SuspendUser(ctx context.Context, u providers.UserSpec) (providers.Result, error) {
	if err := f.hit("suspend"); err != nil {
		return providers.Result{}, err
	}
	return f.Provider.SuspendUser(ctx, u)
}
func (f *fakeProvider) ActivateUser(ctx context.Context, u providers.UserSpec) (providers.Result, error) {
	if err := f.hit("activate"); err != nil {
		return providers.Result{}, err
	}
	return f.Provider.ActivateUser(ctx, u)
}
func (f *fakeProvider) AddToGroup(ctx context.Context, u providers.UserSpec, g providers.GroupRef) (providers.Result, error) {
	if err := f.hit("add_group"); err != nil {
		return providers.Result{}, err
	}
	return f.Provider.AddToGroup(ctx, u, g)
}

func hmacHex(secret string, parts ...[]byte) string {
	m := hmac.New(sha256.New, []byte(secret))
	for _, p := range parts {
		m.Write(p)
	}
	return hex.EncodeToString(m.Sum(nil))
}

func githubSig(secret string, body []byte) string { return "sha256=" + hmacHex(secret, body) }
func hmacSig(secret string, body []byte, ts string) string {
	return hmacHex(secret, []byte(ts+"."), body)
}
func slackSig(secret, ts string, body []byte) string {
	return "v0=" + hmacHex(secret, []byte("v0:"+ts+":"), body)
}
func nowUnix() string { return strconv.FormatInt(time.Now().Unix(), 10) }
func oldUnix() string { return strconv.FormatInt(time.Now().Add(-10*time.Minute).Unix(), 10) }
