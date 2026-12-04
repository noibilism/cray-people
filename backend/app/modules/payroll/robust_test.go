package payroll_test

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"crayhr/app/core"
)

// Two requests setting the pay of an employee who has none yet race on the (tenant, employee) unique key. Both must
// succeed: exactly one creates the profile (201), the others replace it (200).
func TestConcurrentFirstPutProfile(t *testing.T) {
	a := who(t)
	ok(t, post(t, "/admin/payroll/components/standard", a.owner.Access, nil), 201)
	ids := componentIDs(t, a.fin.Access)
	for round := 0; round < 3; round++ {
		x := newScaleFx(t)
		path := "/admin/payroll/profiles/" + x.emp
		const n = 8
		codes := make([]int, n)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				r := call(t, "PUT", path, a.owner.Access, map[string]any{"lines": []any{
					map[string]any{"component": ids["BASIC"], "amount_minor": 10000000 + int64(i)*100, "percent_bp": 0},
				}})
				codes[i] = r.Status
			}(i)
		}
		close(start)
		wg.Wait()
		created := 0
		for i, c := range codes {
			require.Contains(t, []int{200, 201}, c, "request %d", i)
			if c == 201 {
				created++
			}
		}
		require.Equal(t, 1, created, "exactly one request creates the profile: %v", codes)
		require.EqualValues(t, 1, scalar[int64](t, `SELECT count(*) FROM payroll_pay_profiles WHERE tenant_id=$1 AND employee_id=$2`, tenantID(t), x.emp))
	}
}

// Pay structures are group wide: an admin whose payroll access is limited to one entity cannot create or edit them,
// and cannot set pay for an employee of another entity either.
func TestEntityScopedAdminCannotEditPayStructure(t *testing.T) {
	a := who(t)
	x := newScaleFx(t)
	other := entityFx(t, "UVA")
	require.NotEqual(t, other.entity, x.entity)
	sid := x.scale(t, a.owner.Access, nil, 40000000)

	uid := uuid.MustParse(scalar[string](t, `SELECT id::text FROM users WHERE tenant_id=$1 AND email='amina.okafor@cray.test'`, tenantID(t)))
	roleID := uuid.MustParse(scalar[string](t, `SELECT id::text FROM roles WHERE tenant_id=$1 AND key=$2`, tenantID(t), core.RolePayrollAdmin))
	exec(t, `INSERT INTO user_roles (tenant_id, user_id, role_id, entity_id) VALUES ($1,$2,$3,$4)`, tenantID(t), uid, roleID, other.entity)
	core.InvalidateUser(uid)
	t.Cleanup(func() {
		exec(t, `DELETE FROM user_roles WHERE tenant_id=$1 AND user_id=$2 AND role_id=$3`, tenantID(t), uid, roleID)
		core.InvalidateUser(uid)
	})

	// the scoped admin holds payroll:run for UVA only
	ok(t, get(t, "/admin/payroll/pay-scales", a.hr.Access), 200)
	r := call(t, "PATCH", "/admin/payroll/pay-scales/"+sid, a.hr.Access, map[string]any{"gross_minor": 1})
	require.Equal(t, 403, r.Status, string(r.Body))
	r = call(t, "PATCH", "/admin/payroll/pay-scales/"+sid, a.hr.Access, map[string]any{"status": "archived"})
	require.Equal(t, 403, r.Status, string(r.Body))
	r = post(t, "/admin/payroll/pay-scales", a.hr.Access, map[string]any{"grade": x.grade.String(), "department": x.other.String(), "currency": x.cur, "gross_minor": 5})
	require.Equal(t, 403, r.Status, string(r.Body))
	r = call(t, "PUT", "/admin/payroll/profiles/"+x.emp, a.hr.Access, map[string]any{"gross_minor": 100})
	require.Equal(t, 404, r.Status, "an employee of another entity is out of scope: "+string(r.Body))

	// the structure is untouched and a group wide admin still edits it
	require.EqualValues(t, 40000000, scalar[int64](t, `SELECT gross_minor FROM payroll_pay_scales WHERE tenant_id=$1 AND id=$2`, tenantID(t), sid))
	require.Equal(t, "active", scalar[string](t, `SELECT status FROM payroll_pay_scales WHERE tenant_id=$1 AND id=$2`, tenantID(t), sid))
	ok(t, call(t, "PATCH", "/admin/payroll/pay-scales/"+sid, a.owner.Access, map[string]any{"gross_minor": 41000000}), 200)
}

type auditLine struct {
	Component string `json:"component"`
	Amount    int64  `json:"amount_minor"`
	Percent   int    `json:"percent_bp"`
}

func profileAudit(t *testing.T, profileID string) []struct{ Before, After []auditLine } {
	t.Helper()
	var out []struct{ Before, After []auditLine }
	tdb(t, func(ctx ctxT, db dbT) {
		rows, err := db.QueryContext(ctx, `SELECT payload FROM audit_log WHERE tenant_id=$1 AND action='payroll.profile.upsert' AND object_id=$2 ORDER BY seq`, tenantID(t), profileID)
		require.NoError(t, err)
		defer rows.Close()
		for rows.Next() {
			var pl string
			require.NoError(t, rows.Scan(&pl))
			var p struct {
				Before struct {
					Lines []auditLine `json:"lines"`
				} `json:"before"`
				After struct {
					Lines []auditLine `json:"lines"`
				} `json:"after"`
			}
			require.NoError(t, json.Unmarshal([]byte(pl), &p), pl)
			require.False(t, strings.Contains(pl, "account"), "no bank details in the audit")
			out = append(out, struct{ Before, After []auditLine }{p.Before.Lines, p.After.Lines})
		}
	})
	return out
}

// Adding, changing and removing a pay line leaves audit records that show exactly the component, amount and
// percentage before and after.
func TestPayLineChangesAreAudited(t *testing.T) {
	a := who(t)
	ok(t, post(t, "/admin/payroll/components/standard", a.owner.Access, nil), 201)
	ids := componentIDs(t, a.fin.Access)
	x := newScaleFx(t)
	path := "/admin/payroll/profiles/" + x.emp
	line := func(code string, minor int64, bp int) map[string]any {
		return map[string]any{"component": ids[code], "amount_minor": minor, "percent_bp": bp}
	}
	put := func(code int, lines ...any) string {
		return str(ok(t, call(t, "PUT", path, a.owner.Access, map[string]any{"lines": lines}), code).Data(), "id")
	}

	pid := put(201, line("BASIC", 30000000, 0))                        // create
	put(200, line("BASIC", 30000000, 0), line("HOUSING", 10000000, 0)) // add a line
	put(200, line("BASIC", 32000000, 0), line("HOUSING", 10000000, 0)) // change an amount
	put(200, line("BASIC", 32000000, 0))                               // remove a line
	put(200, line("BASIC", 32000000, 0), line("UNION", 0, 100))        // add a percentage line

	got := profileAudit(t, pid)
	require.Len(t, got, 5)
	b := func(c string, m int64, bp int) auditLine { return auditLine{ids[c], m, bp} }
	require.Empty(t, got[0].Before)
	require.Equal(t, []auditLine{b("BASIC", 30000000, 0)}, got[0].After)
	require.Equal(t, []auditLine{b("BASIC", 30000000, 0)}, got[1].Before)
	require.Equal(t, []auditLine{b("BASIC", 30000000, 0), b("HOUSING", 10000000, 0)}, got[1].After)
	require.Equal(t, []auditLine{b("BASIC", 32000000, 0), b("HOUSING", 10000000, 0)}, got[2].After, "changed amount")
	require.Equal(t, []auditLine{b("BASIC", 32000000, 0), b("HOUSING", 10000000, 0)}, got[3].Before)
	require.Equal(t, []auditLine{b("BASIC", 32000000, 0)}, got[3].After, "removed line")
	require.Equal(t, []auditLine{b("BASIC", 32000000, 0), b("UNION", 0, 100)}, got[4].After, "percentage line")
}
