package content_test

import (
	"bytes"
	"context"
	"fmt"
	"mime/multipart"
	"net/textproto"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/content"
	"crayhr/app/testkit"
)

const tenant = "cray"

func inTx(t testing.TB, slug string, fn func(ctx context.Context, db core.DBTX) error) {
	t.Helper()
	testkit.Boot(t)
	require.NoError(t, core.WithTenantTx(context.Background(), testkit.TenantID(t, slug), fn))
}

func employeeOf(t testing.TB, slug, email string) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT e.id FROM employees e JOIN users u ON u.tenant_id=e.tenant_id AND u.id=e.user_id WHERE u.email=$1`, email).Scan(&id)
	})
	return id
}

// entityOf returns the entity and department of an employee.
func entityOf(t testing.TB, slug string, emp uuid.UUID) (uuid.UUID, uuid.UUID) {
	t.Helper()
	var ent, dept uuid.UUID
	inTx(t, slug, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT entity_id, coalesce(department_id, '00000000-0000-0000-0000-000000000000'::uuid) FROM employees WHERE id=$1`, emp).Scan(&ent, &dept)
	})
	return ent, dept
}

func otherEntity(t testing.TB, not uuid.UUID) uuid.UUID {
	t.Helper()
	var id uuid.UUID
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id FROM entities WHERE id<>$1 ORDER BY code LIMIT 1`, not).Scan(&id)
	})
	return id
}

type actors struct {
	hr, emp, it, owner, acme, acmeEmp testkit.Tokens
}

func login(t testing.TB) actors {
	return actors{
		hr:      testkit.Demo(t, tenant, "amina.okafor@cray.test"),
		emp:     testkit.Demo(t, tenant, "tunde.bello@cray.test"),
		it:      testkit.Demo(t, tenant, "chidi.eze@cray.test"),
		owner:   testkit.Demo(t, tenant, "owner@cray.test"),
		acme:    testkit.Demo(t, "acme", "admin@acme.test"),
		acmeEmp: testkit.Demo(t, "acme", "jane.doe@acme.test"),
	}
}

func api(t testing.TB, method, path, token string, body any, hdr ...string) *testkit.Resp {
	t.Helper()
	h := map[string]string{}
	for i := 0; i+1 < len(hdr); i += 2 {
		h[hdr[i]] = hdr[i+1]
	}
	return testkit.Do(t, testkit.Req{Method: method, Path: path, Token: token, Body: body, Headers: h})
}

func idOf(r *testkit.Resp) string { return r.Data()["id"].(string) }

func ids(items []any) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.(map[string]any)["id"].(string))
	}
	return out
}

func contains(items []any, id string) bool {
	for _, x := range ids(items) {
		if x == id {
			return true
		}
	}
	return false
}

func auditHas(t testing.TB, action, object string) bool {
	t.Helper()
	owner := testkit.Demo(t, tenant, "owner@cray.test")
	r := api(t, "GET", "/admin/audit?action="+action+"&limit=100", owner.Access, nil)
	require.Equal(t, 200, r.Status, string(r.Body))
	return bytes.Contains(r.Body, []byte(object))
}

func notificationCount(t testing.TB, kind string, titleLike string) int {
	var n int
	inTx(t, tenant, func(ctx context.Context, db core.DBTX) error {
		return db.QueryRowContext(ctx, `SELECT count(*) FROM notifications WHERE kind=$1 AND title LIKE $2`, kind, titleLike).Scan(&n)
	})
	return n
}

// memStore is an in memory Storage that remembers every key it was given.
type memStore struct {
	mu   sync.Mutex
	data map[string][]byte
}

func newMemStore() *memStore { return &memStore{data: map[string][]byte{}} }
func (m *memStore) Put(_ context.Context, k string, b []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[k] = append([]byte(nil), b...)
	return nil
}
func (m *memStore) Get(_ context.Context, k string) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, ok := m.data[k]
	if !ok {
		return nil, fmt.Errorf("missing %s", k)
	}
	return b, nil
}
func (m *memStore) Delete(_ context.Context, k string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, k)
	return nil
}
func (m *memStore) keys() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.data {
		out = append(out, k)
	}
	return out
}

var _ content.Storage = (*memStore)(nil)

func multipartBody(t testing.TB, field, name, ctype string, data []byte) (string, []byte) {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, field, name))
	h.Set("Content-Type", ctype)
	p, err := w.CreatePart(h)
	require.NoError(t, err)
	_, err = p.Write(data)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return w.FormDataContentType(), buf.Bytes()
}

func upload(t testing.TB, path, token, name, ctype string, data []byte) *testkit.Resp {
	ct, body := multipartBody(t, "file", name, ctype, data)
	return testkit.Do(t, testkit.Req{Method: "POST", Path: path, Token: token, Raw: body, Headers: map[string]string{"Content-Type": ct}})
}

func pdf(extra int) []byte {
	return append([]byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF\n"), bytes.Repeat([]byte(" "), extra)...)
}

func newPolicy(t testing.TB, token string, body map[string]any) string {
	t.Helper()
	b := map[string]any{"title": "Policy " + testkit.Unique(), "body": "Body text.", "owner": "Legal", "category": "Testing", "requires_acknowledgement": true, "publish": true}
	for k, v := range body {
		b[k] = v
	}
	r := api(t, "POST", "/admin/policies", token, b)
	require.Equal(t, 201, r.Status, string(r.Body))
	return idOf(r)
}

func short(s string) string { return strings.TrimSpace(s) }
