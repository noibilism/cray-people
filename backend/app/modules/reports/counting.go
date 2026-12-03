package reports

import (
	"context"
	"database/sql"
	"os"
	"strconv"

	"crayhr/app/core"
)

// countingDB counts the statements a handler issues. In test mode (APP_ENV=test, or
// REPORTS_QUERY_COUNT=true) the count is returned in the X-Query-Count header so tests can pin the
// query budget of the heaviest endpoints and catch an N+1 as soon as it is introduced.
type countingDB struct {
	core.DBTX
	n int
}

func (c *countingDB) ExecContext(ctx context.Context, q string, args ...any) (sql.Result, error) {
	c.n++
	return c.DBTX.ExecContext(ctx, q, args...)
}

func (c *countingDB) QueryContext(ctx context.Context, q string, args ...any) (*sql.Rows, error) {
	c.n++
	return c.DBTX.QueryContext(ctx, q, args...)
}

func (c *countingDB) QueryRowContext(ctx context.Context, q string, args ...any) *sql.Row {
	c.n++
	return c.DBTX.QueryRowContext(ctx, q, args...)
}

func countQueries() bool {
	return os.Getenv("APP_ENV") == "test" || os.Getenv("REPORTS_QUERY_COUNT") == "true"
}

// withCount adds the query count header when counting is enabled.
func withCount(r *core.Reply, c *countingDB) *core.Reply {
	if countQueries() {
		r.Header("X-Query-Count", strconv.Itoa(c.n))
	}
	return r
}
