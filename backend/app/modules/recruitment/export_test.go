package recruitment

import (
	"context"
	"database/sql"
	"sync/atomic"

	"crayhr/app/core"
)

type countingDB struct {
	core.DBTX
	n *int64
}

func (c countingDB) ExecContext(ctx context.Context, q string, a ...any) (sql.Result, error) {
	atomic.AddInt64(c.n, 1)
	return c.DBTX.ExecContext(ctx, q, a...)
}

func (c countingDB) QueryContext(ctx context.Context, q string, a ...any) (*sql.Rows, error) {
	atomic.AddInt64(c.n, 1)
	return c.DBTX.QueryContext(ctx, q, a...)
}

func (c countingDB) QueryRowContext(ctx context.Context, q string, a ...any) *sql.Row {
	atomic.AddInt64(c.n, 1)
	return c.DBTX.QueryRowContext(ctx, q, a...)
}

// CountQueries runs fn and returns how many statements the module issued through its request transaction.
func CountQueries(fn func()) int {
	var n int64
	prev := dbFor
	dbFor = func(ctx context.Context) core.DBTX { return countingDB{DBTX: prev(ctx), n: &n} }
	defer func() { dbFor = prev }()
	fn()
	return int(atomic.LoadInt64(&n))
}

// Re-exports for the external test package.

// Stage is a pipeline stage for tests.
type Stage struct {
	Key, Name string
	Position  int
}

// Cumulative exposes cumulativeFunnel.
func Cumulative(in []Stage, byPos map[int]int, total int) []int {
	ss := make([]stage, len(in))
	for i, s := range in {
		ss[i] = stage{Key: s.Key, Name: s.Name, Position: s.Position}
	}
	out := cumulativeFunnel(ss, byPos, total)
	counts := make([]int, len(out))
	for i, o := range out {
		counts[i] = o.Count
	}
	return counts
}

// SetApplyCaps lowers the per vacancy and per tenant apply caps for a test and returns the restore function.
func SetApplyCaps(perVacancyHour, perTenantDay int) func() {
	v, t := applyPerVacancyPerHour, applyPerTenantPerDay
	applyPerVacancyPerHour, applyPerTenantPerDay = perVacancyHour, perTenantDay
	return func() { applyPerVacancyPerHour, applyPerTenantPerDay = v, t }
}
