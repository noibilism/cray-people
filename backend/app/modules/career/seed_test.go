package career_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"crayhr/app/core"
	"crayhr/app/modules/career"
	"crayhr/app/testkit"
)

func seedCtx(t *testing.T, ten, env string) core.SeedCtx {
	return core.SeedCtx{Env: env, TenantID: testkit.TenantID(t, ten), TenantSlug: ten}
}

func runSeed(t *testing.T, ten, env string) {
	t.Helper()
	sc := seedCtx(t, ten, env)
	require.NoError(t, core.WithTenantTx(context.Background(), sc.TenantID, func(ctx context.Context, db core.DBTX) error {
		return career.New().Seed(ctx, db, sc)
	}))
}

func TestSeedStructureIdempotentAndNeverProduction(t *testing.T) {
	// the demo boot already seeded both tenants: the ladder is there and a second run changes nothing
	snap := func(ten string) [5]int {
		return [5]int{
			count(t, ten, `SELECT count(*) FROM career_levels`), count(t, ten, `SELECT count(*) FROM career_families`),
			count(t, ten, `SELECT count(*) FROM career_competencies`), count(t, ten, `SELECT count(*) FROM career_level_notes`),
			count(t, ten, `SELECT count(*) FROM grades`),
		}
	}
	for _, ten := range []string{"cray", "acme"} {
		before := snap(ten)
		require.GreaterOrEqual(t, before[0], 12)
		runSeed(t, ten, "test")
		runSeed(t, ten, "test")
		require.Equal(t, before, snap(ten), ten)
	}

	// the ladder the plan asks for, in order, with the titles inside their grades
	rows := map[string]string{}
	order := []string{}
	inTx(t, "acme", func(ctx context.Context, db core.DBTX) error {
		r, err := db.QueryContext(ctx, `SELECT l.title, g.name FROM career_levels l JOIN grades g ON g.id=l.grade_id WHERE l.rank <= 12 ORDER BY l.rank`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var title, grade string
			if err := r.Scan(&title, &grade); err != nil {
				return err
			}
			rows[title] = grade
			order = append(order, title)
		}
		return r.Err()
	})
	require.Equal(t, []string{"Junior Associate", "Associate", "Senior Associate", "Assistant Manager", "Manager", "Senior Manager", "General Manager",
		"Director", "Senior Director", "Vice President", "Senior Vice President", "President"}, order)
	for title, grade := range map[string]string{"Junior Associate": "Associate", "Senior Associate": "Associate", "Assistant Manager": "Assistant Manager",
		"General Manager": "Manager", "Senior Director": "Director", "Senior Vice President": "Vice President", "President": "President"} {
		require.Equal(t, grade, rows[title], title)
	}
	// nobody is mapped by the seed: HR decides
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_employee_levels`))
	require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_plans`))
	// every title of every family has its one line
	require.Equal(t, count(t, "acme", `SELECT count(*) FROM career_levels`)*count(t, "acme", `SELECT count(*) FROM career_families`), count(t, "acme", `SELECT count(*) FROM career_level_notes`))

	// production and staging are never seeded, even with SEED_PROD: wipe acme's framework and prove it
	wipe := func() {
		sqlExec(t, "acme", `DELETE FROM career_level_notes`)
		sqlExec(t, "acme", `DELETE FROM career_competencies`)
		sqlExec(t, "acme", `DELETE FROM career_families`)
		sqlExec(t, "acme", `DELETE FROM career_levels`)
	}
	wipe()
	t.Cleanup(func() { wipe(); runSeed(t, "acme", "test") })
	for _, env := range []string{"production", "staging"} {
		runSeed(t, "acme", env)
		require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_levels`), env)
		require.Equal(t, 0, count(t, "acme", `SELECT count(*) FROM career_families`), env)
	}
	// the grades the seed created at boot (none of these names existed) are there, after the demo grades; a reseed reuses them by name
	require.Equal(t, 6, count(t, "acme", `SELECT count(*) FROM grades WHERE code IN ('ASSOC','ASSTMGR','MGR','DIR','VP','PRES') AND level > 8`))
	grades := count(t, "acme", `SELECT count(*) FROM grades`)
	runSeed(t, "acme", "test")
	require.Equal(t, 12, count(t, "acme", `SELECT count(*) FROM career_levels`))
	require.Equal(t, grades, count(t, "acme", `SELECT count(*) FROM grades`), "existing grades are mapped by name, none is added")
	require.Equal(t, 2, count(t, "acme", `SELECT count(*) FROM career_levels l JOIN grades g ON g.id=l.grade_id WHERE g.code='DIR'`))
	// a grade that already exists under another code is found by its name (case insensitive)
	sqlExec(t, "acme", `UPDATE grades SET code='DIR-OLD', name='DIRECTOR' WHERE code='DIR'`)
	wipe()
	runSeed(t, "acme", "test")
	require.Equal(t, grades, count(t, "acme", `SELECT count(*) FROM grades`))
	require.Equal(t, 2, count(t, "acme", `SELECT count(*) FROM career_levels l JOIN grades g ON g.id=l.grade_id WHERE g.code='DIR-OLD'`))
	t.Cleanup(func() { sqlExec(t, "acme", `UPDATE grades SET code='DIR', name='Director' WHERE code='DIR-OLD'`) })
}
