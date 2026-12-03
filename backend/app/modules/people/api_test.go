package people_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/people"
	"crayhr/app/testkit"
)

func inTenant(t *testing.T, slug string, fn func(ctx context.Context, db core.DBTX, tenant uuid.UUID)) {
	t.Helper()
	testkit.Boot(t)
	tid := testkit.TenantID(t, slug)
	require.NoError(t, core.WithTenantTx(context.Background(), tid, func(ctx context.Context, db core.DBTX) error {
		fn(ctx, db, tid)
		return nil
	}))
}

func TestExportedReadHelpers(t *testing.T) {
	tunde := uuid.MustParse(meID(t, empTok(t)))
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		b, err := people.EmployeeBriefByID(ctx, db, tenant, tunde)
		require.NoError(t, err)
		require.Equal(t, "Tunde Bello", b.FirstName+" "+b.LastName)
		require.NotNil(t, b.ManagerID)
		require.NotNil(t, b.UserID)

		_, err = people.EmployeeBriefByID(ctx, db, tenant, uuid.New())
		require.Error(t, err)
		bu, err := people.EmployeeBriefByUser(ctx, db, tenant, *b.UserID)
		require.NoError(t, err)
		require.Equal(t, tunde, bu.ID)
		_, err = people.EmployeeBriefByUser(ctx, db, tenant, uuid.New())
		require.Error(t, err)

		m, err := people.EmployeeBriefs(ctx, db, tenant, []uuid.UUID{tunde, *b.ManagerID, uuid.New()})
		require.NoError(t, err)
		require.Len(t, m, 2)
		empty, err := people.EmployeeBriefs(ctx, db, tenant, nil)
		require.NoError(t, err)
		require.Empty(t, empty)

		reps, err := people.DirectReports(ctx, db, tenant, *b.ManagerID)
		require.NoError(t, err)
		found := false
		for _, r := range reps {
			found = found || r.ID == tunde
			require.NotEqual(t, "terminated", r.Status)
		}
		require.True(t, found)

		chain, err := people.ManagerChain(ctx, db, tenant, tunde, 10)
		require.NoError(t, err)
		require.NotEmpty(t, chain)
		require.Equal(t, *b.ManagerID, chain[0].ID)
		one, err := people.ManagerChain(ctx, db, tenant, tunde, 1)
		require.NoError(t, err)
		require.Len(t, one, 1)

		// another tenant sees nothing of this person
	})
	inTenant(t, "acme", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		_, err := people.EmployeeBriefByID(ctx, db, tenant, tunde)
		require.Error(t, err)
		m, err := people.EmployeeBriefs(ctx, db, tenant, []uuid.UUID{tunde})
		require.NoError(t, err)
		require.Empty(t, m)
	})
}

func TestGlobalSearch(t *testing.T) {
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		hits := people.Search(ctx, db, "tunde bello", 5)
		require.NotEmpty(t, hits)
		require.Equal(t, "person", hits[0].Type)
		require.Contains(t, hits[0].Title, "Tunde")
		require.LessOrEqual(t, len(people.Search(ctx, db, "a", 3)), 3)
		require.Empty(t, people.Search(ctx, db, "", 5))
		require.Empty(t, people.Search(ctx, db, "zzzqqq", 5))
		require.NotPanics(t, func() { people.Search(ctx, db, "%'; drop table employees; --", 5) })
	})
	inTenant(t, "acme", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		require.Empty(t, people.Search(ctx, db, "tunde bello", 5))
	})
}

func TestExpiringDocumentsAndAnniversaries(t *testing.T) {
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		docs, err := people.ExpiringDocuments(ctx, db, tenant, 60, 50)
		require.NoError(t, err)
		require.NotEmpty(t, docs, "the seed contains documents that are expired or expire soon")
		last := time.Time{}
		for _, d := range docs {
			require.False(t, d.ExpiresAt.Before(last), "sorted by expiry")
			last = d.ExpiresAt
			require.LessOrEqual(t, d.ExpiresAt, time.Now().AddDate(0, 0, 61))
		}
		some, err := people.ExpiringDocuments(ctx, db, tenant, 3650, 5)
		require.NoError(t, err)
		require.LessOrEqual(t, len(some), 5)
		an, err := people.Anniversaries(ctx, db, tenant, time.Now().AddDate(-1, 0, 0), time.Now(), 500)
		require.NoError(t, err)
		_ = an
	})
}

func TestEventsEmittedForLifecycle(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, nil)
	id := str(e, "id")
	require.Equal(t, 200, send(t, "PATCH", hr, "/admin/people/"+id, map[string]any{"job_title": "Event Tester"}).Status)
	require.Equal(t, 200, send(t, "POST", hr, "/admin/people/"+id+"/transfer", map[string]any{"department": "Finance", "effective": "2026-07-01"}).Status)
	require.Equal(t, 200, send(t, "POST", hr, "/admin/people/"+id+"/terminate", map[string]any{"last_day": recent, "reason": "resignation"}).Status)
	got := map[string]map[string]any{}
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		rows, err := db.QueryContext(ctx, `SELECT name, payload FROM domain_events WHERE tenant_id = $1 AND object_id = $2 ORDER BY created_at`, tenant, id)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var name string
			var raw []byte
			require.NoError(t, rows.Scan(&name, &raw))
			got[name] = core.ParseJSONMap(raw)
		}
		require.NoError(t, rows.Err())
	})
	for _, n := range []string{"employee.hired", "employee.updated", "employee.moved", "employee.terminated"} {
		require.Contains(t, got, n)
	}
	require.NotContains(t, got["employee.hired"], "salary")
	require.Equal(t, id, got["employee.hired"]["employee_id"])
	require.Equal(t, "resignation", got["employee.terminated"]["reason"])
}

func TestApplyDueChangesIsIdempotent(t *testing.T) {
	hr := hrTok(t)
	e := newPerson(t, map[string]any{"start_date": time.Now().AddDate(0, 0, 20).Format("2006-01-02")})
	id := str(e, "id")
	require.Equal(t, "pre_hire", get(t, hr, "/admin/people/"+id).Data()["status"])
	fut := time.Now().AddDate(0, 0, 40).Format("2006-01-02")
	require.Equal(t, 200, send(t, "POST", hr, "/admin/people/"+id+"/promote", map[string]any{"job_title": "Future Lead", "effective": fut}).Status)
	// time passes: the start date and the promotion date arrive
	inTenant(t, "cray", func(ctx context.Context, db core.DBTX, tenant uuid.UUID) {
		_, err := db.ExecContext(ctx, `UPDATE employees SET start_date = current_date - 30 WHERE tenant_id = $1 AND id = $2`, tenant, id)
		require.NoError(t, err)
		_, err = db.ExecContext(ctx, `UPDATE employment_history SET effective_date = current_date - 1 WHERE tenant_id = $1 AND employee_id = $2 AND state = 'scheduled'`, tenant, id)
		require.NoError(t, err)
		n, err := people.ApplyDueChanges(ctx, db, tenant)
		require.NoError(t, err)
		require.GreaterOrEqual(t, n, 2)
		n, err = people.ApplyDueChanges(ctx, db, tenant)
		require.NoError(t, err)
		require.Equal(t, 0, n, "second run has nothing to do")
	})
	d := get(t, hr, "/admin/people/"+id).Data()
	require.Equal(t, "active", d["status"])
	require.Equal(t, "Future Lead", d["job_title"])
}

func TestSeedDataShape(t *testing.T) {
	hr := hrTok(t)
	tunde := meID(t, empTok(t))
	d := get(t, hr, "/admin/people/"+tunde).Data()
	require.NotEmpty(t, d["documents"])
	require.NotEmpty(t, d["history"])
	pend := get(t, hr, "/admin/change-requests?status=pending&limit=100")
	require.GreaterOrEqual(t, len(pend.List()), 3)
	require.NotContains(t, string(pend.Body), "_enc")
}
