// Package bulk inserts many rows with few round trips (seeds and imports).
package bulk

import (
	"context"
	"fmt"
	"strings"

	"crayhr/app/core"
)

// Insert inserts rows in chunks. tmpl holds one SQL expression per column with
// a single %s for the placeholder (for example "string_to_array(%s, ',')").
func Insert(ctx context.Context, db core.DBTX, table string, cols []string, tmpl []string, rows [][]any) error {
	if len(rows) == 0 {
		return nil
	}
	per := 60000 / len(cols)
	if per > 400 {
		per = 400
	}
	for start := 0; start < len(rows); start += per {
		end := start + per
		if end > len(rows) {
			end = len(rows)
		}
		var sb strings.Builder
		sb.WriteString("INSERT INTO " + table + " (" + strings.Join(cols, ",") + ") VALUES ")
		args := make([]any, 0, (end-start)*len(cols))
		for i := start; i < end; i++ {
			if i > start {
				sb.WriteByte(',')
			}
			sb.WriteByte('(')
			for c := range cols {
				if c > 0 {
					sb.WriteByte(',')
				}
				args = append(args, rows[i][c])
				ph := fmt.Sprintf("$%d", len(args))
				if tmpl != nil && tmpl[c] != "" {
					sb.WriteString(strings.Replace(tmpl[c], "%s", ph, 1))
				} else {
					sb.WriteString(ph)
				}
			}
			sb.WriteByte(')')
		}
		if _, err := db.ExecContext(ctx, sb.String(), args...); err != nil {
			return err
		}
	}
	return nil
}
