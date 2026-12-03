package reports

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// MaxExportRows caps one run or export. Anything beyond is cut and the run is flagged truncated.
const MaxExportRows = 100000

// statementTimeoutMS bounds every report query so an expensive builder definition cannot hold the pool.
const statementTimeoutMS = 30000

// runReq is one execution of a report.
type runReq struct {
	rep      *Report
	p        *core.Principal
	tenant   uuid.UUID
	params   map[string]any
	sortKey  string // empty = report default
	sortDesc bool
	limit    int // 0 = every row up to MaxExportRows
	offset   int
	total    bool // also count all matching rows and compute totals
}

// runOut is the metadata of an execution; rows go to the sink.
type runOut struct {
	Cols      []Column
	Total     int64
	Truncated bool
	Rows      int
	Totals    []map[string]any
}

func quoteIdent(k string) string { return `"` + k + `"` }

// resolveSort returns the ORDER BY text for the visible columns.
func resolveSort(rep *Report, cols []Column, key string, desc bool, useDefault bool) (string, error) {
	sk, sd := key, desc
	if useDefault || sk == "" {
		sk = rep.Sort
		sd = strings.HasPrefix(sk, "-")
		sk = strings.TrimPrefix(sk, "-")
	}
	var parts []string
	if sk != "" {
		if colIndex(cols, sk) < 0 {
			if useDefault {
				sk = ""
			} else {
				return "", core.ErrValidation(map[string]string{"sort": "is not a column of this report"})
			}
		}
	}
	if sk != "" {
		dir := "ASC NULLS LAST"
		if sd {
			dir = "DESC NULLS LAST"
		}
		parts = append(parts, quoteIdent(sk)+" "+dir)
	}
	ties := rep.Tie
	if len(ties) == 0 {
		for _, c := range cols {
			ties = append(ties, c.Key)
		}
	}
	for _, t := range ties {
		if t != sk && colIndex(cols, t) >= 0 {
			parts = append(parts, quoteIdent(t))
		}
	}
	if len(parts) == 0 {
		return "", nil
	}
	return " ORDER BY " + strings.Join(parts, ", "), nil
}

func scanDests(cols []Column) []any {
	d := make([]any, len(cols))
	for i, c := range cols {
		switch c.Type {
		case tInt, tMoney:
			d[i] = new(sql.NullInt64)
		case tNumber, tPercent:
			d[i] = new(sql.NullFloat64)
		case tDate, tDateTime:
			d[i] = new(sql.NullTime)
		case tBool:
			d[i] = new(sql.NullBool)
		default:
			d[i] = new(sql.NullString)
		}
	}
	return d
}

// value turns a scanned destination into its JSON/export value (nil for NULL).
func value(c Column, d any) any {
	switch t := d.(type) {
	case *sql.NullInt64:
		if t.Valid {
			return t.Int64
		}
	case *sql.NullFloat64:
		if t.Valid {
			return t.Float64
		}
	case *sql.NullTime:
		if t.Valid {
			if c.Type == tDate {
				return t.Time.UTC().Format("2006-01-02")
			}
			return t.Time.UTC().Format(time.RFC3339)
		}
	case *sql.NullBool:
		if t.Valid {
			return t.Bool
		}
	case *sql.NullString:
		if t.Valid {
			return t.String
		}
	}
	return nil
}

// execute runs a prepared inner query (shared by catalogue reports and builder definitions).
func execute(ctx context.Context, db core.DBTX, q *qb, inner string, cols []Column, rep *Report, rq runReq, sink func(row []any) error) (*runOut, error) {
	order, err := resolveSort(rep, cols, rq.sortKey, rq.sortDesc, rq.sortKey == "")
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `SELECT set_config('statement_timeout', $1, true)`, fmt.Sprint(statementTimeoutMS)); err != nil {
		return nil, core.ErrInternal(err)
	}
	names := make([]string, len(cols))
	for i, c := range cols {
		names[i] = quoteIdent(c.Key)
	}
	out := &runOut{Cols: cols}
	limit := rq.limit
	capped := false
	if limit <= 0 || limit > MaxExportRows {
		limit, capped = MaxExportRows, true
	}
	fetch := limit
	if capped {
		fetch = limit + 1 // one extra row tells us the result was cut
	}
	args := append(append([]any(nil), q.args...), fetch, rq.offset)
	sqlText := `SELECT ` + strings.Join(names, ", ") + ` FROM (` + inner + `) r` + order +
		fmt.Sprintf(` LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := db.QueryContext(ctx, sqlText, args...)
	if err != nil {
		return nil, core.ErrInternal(fmt.Errorf("report %s: %w", repKey(rep), err))
	}
	n := 0
	for rows.Next() {
		if capped && n >= limit {
			out.Truncated = true
			break
		}
		dests := scanDests(cols)
		if err := rows.Scan(dests...); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		vals := make([]any, len(cols))
		for i := range cols {
			vals[i] = value(cols[i], dests[i])
		}
		if err := sink(vals); err != nil {
			rows.Close()
			return nil, err
		}
		n++
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	out.Rows = n
	if rq.total {
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM (`+inner+`) r`, q.args...).Scan(&out.Total); err != nil {
			return nil, core.ErrInternal(err)
		}
		out.Totals, err = totalsFor(ctx, db, q.args, inner, cols)
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

func repKey(r *Report) string {
	if r == nil {
		return "builder"
	}
	return r.Key
}

// totalsFor adds up every Sum column over the whole result, one row per currency when the report has one.
func totalsFor(ctx context.Context, db core.DBTX, args []any, inner string, cols []Column) ([]map[string]any, error) {
	var sums []Column
	hasCur := false
	for _, c := range cols {
		if c.Sum {
			sums = append(sums, c)
		}
		if c.Key == "currency" {
			hasCur = true
		}
	}
	if len(sums) == 0 {
		return nil, nil
	}
	sel := make([]string, 0, len(sums)+1)
	if hasCur {
		sel = append(sel, `"currency"`)
	}
	for _, c := range sums {
		sel = append(sel, `coalesce(sum(`+quoteIdent(c.Key)+`),0)`)
	}
	group := ""
	if hasCur {
		group = ` GROUP BY "currency" ORDER BY "currency"`
	}
	rows, err := db.QueryContext(ctx, `SELECT `+strings.Join(sel, ", ")+` FROM (`+inner+`) r`+group, args...)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	var out []map[string]any
	for rows.Next() {
		var cur sql.NullString
		dests := make([]any, 0, len(sums)+1)
		if hasCur {
			dests = append(dests, &cur)
		}
		ints := make([]sql.NullInt64, len(sums))
		flts := make([]sql.NullFloat64, len(sums))
		for i, c := range sums {
			if c.Type == tNumber || c.Type == tPercent {
				dests = append(dests, &flts[i])
			} else {
				dests = append(dests, &ints[i])
			}
		}
		if err := rows.Scan(dests...); err != nil {
			return nil, core.ErrInternal(err)
		}
		m := map[string]any{}
		if hasCur {
			m["currency"] = cur.String
		}
		for i, c := range sums {
			if c.Type == tNumber || c.Type == tPercent {
				m[c.Key] = flts[i].Float64
			} else {
				m[c.Key] = ints[i].Int64
			}
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
