package learning

import (
	"context"
	"strings"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// SearchHit is one result of the global search (see docs/CROSS-MODULE.md section 9).
type SearchHit struct {
	Type     string    `json:"type"`
	ID       uuid.UUID `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	Href     string    `json:"href,omitempty"`
}

// Search finds published courses by title, description or category for the caller's tenant. db must be
// a tenant transaction (the request transaction), so row level security limits the result to the
// tenant. limit is capped at 50.
func Search(ctx context.Context, db core.DBTX, q string, limit int) ([]SearchHit, error) {
	q = strings.TrimSpace(q)
	if len(q) < 2 {
		return []SearchHit{}, nil
	}
	if limit < 1 || limit > 50 {
		limit = 10
	}
	esc := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(q)
	rows, err := db.QueryContext(ctx, `SELECT id, title, coalesce(category,'') FROM learn_courses WHERE status='published' AND
		(title ILIKE $1 ESCAPE '\' OR description ILIKE $1 ESCAPE '\' OR category ILIKE $1 ESCAPE '\')
		ORDER BY (lower(title) LIKE lower($2) || '%') DESC, title LIMIT $3`, "%"+esc+"%", esc, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SearchHit{}
	for rows.Next() {
		var h SearchHit
		if err := rows.Scan(&h.ID, &h.Title, &h.Subtitle); err != nil {
			return nil, err
		}
		h.Type, h.Href = "course", "/learning/"+h.ID.String()
		out = append(out, h)
	}
	return out, rows.Err()
}
