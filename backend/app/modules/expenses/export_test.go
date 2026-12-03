package expenses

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
