package career

import (
	"context"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type familyRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Code string    `json:"code"`
}

type gradeRef struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Code string    `json:"code"`
}

type levelRef struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Rank      int       `json:"rank"`
	Note      string    `json:"note"`
	Grade     gradeRef  `json:"grade"`
	SameGrade *bool     `json:"same_grade,omitempty"` // next_level only: the next title sits in the same grade
}

type compOut struct {
	ID               uuid.UUID  `json:"id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	ExampleBehaviour string     `json:"example_behaviour"`
	EntityID         *uuid.UUID `json:"entity_id"`
	Sort             int        `json:"sort"`
}

// ladderOut is where a person stands on the ladder and what the current and next level ask of them.
type ladderOut struct {
	Family              *familyRef `json:"family"`
	Level               *levelRef  `json:"level"`
	Grade               *gradeRef  `json:"grade"`
	NextLevel           *levelRef  `json:"next_level"`
	MappedAt            *time.Time `json:"mapped_at"`
	CompetenciesCurrent []compOut  `json:"competencies_current"`
	CompetenciesNext    []compOut  `json:"competencies_next"`
	Ladder              []stepOut  `json:"ladder"`
}

// stepOut is one level of the whole ladder (all grades, lowest rank first); Grade is the grade name.
type stepOut struct {
	ID      uuid.UUID `json:"id"`
	Title   string    `json:"title"`
	Grade   string    `json:"grade"`
	Rank    int       `json:"rank"`
	Current bool      `json:"current"`
}

// ladderSteps lists the active levels by rank, plus the person's own level even when it was archived since.
func ladderSteps(ctx context.Context, db core.DBTX, tenant, current uuid.UUID) ([]stepOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT l.id, l.title, g.name, l.rank FROM career_levels l JOIN grades g ON g.tenant_id=l.tenant_id AND g.id=l.grade_id
		WHERE l.tenant_id=$1 AND (l.active OR l.id=$2) ORDER BY l.rank, l.id`, tenant, current)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []stepOut{}
	for rows.Next() {
		var s stepOut
		if err := rows.Scan(&s.ID, &s.Title, &s.Grade, &s.Rank); err != nil {
			return nil, core.ErrInternal(err)
		}
		s.Current = s.ID == current
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	return out, nil
}

// loadLadder reads the mapping of one employee and the competencies of their grade and of the next level's grade.
func loadLadder(ctx contractshttp.Context, db core.DBTX, tenant uuid.UUID, p *person) (*ladderOut, error) {
	out := &ladderOut{CompetenciesCurrent: []compOut{}, CompetenciesNext: []compOut{}, Ladder: []stepOut{}}
	var (
		fam   familyRef
		lv    levelRef
		famID uuid.UUID
	)
	err := db.QueryRowContext(ctx, `SELECT f.id, f.name, f.code, l.id, l.title, l.rank, g.id, g.name, g.code, el.mapped_at
		FROM career_employee_levels el
		JOIN career_families f ON f.tenant_id=el.tenant_id AND f.id=el.family_id
		JOIN career_levels l ON l.tenant_id=el.tenant_id AND l.id=el.level_id
		JOIN grades g ON g.tenant_id=l.tenant_id AND g.id=l.grade_id
		WHERE el.tenant_id=$1 AND el.employee_id=$2`, tenant, p.ID).
		Scan(&famID, &fam.Name, &fam.Code, &lv.ID, &lv.Title, &lv.Rank, &lv.Grade.ID, &lv.Grade.Name, &lv.Grade.Code, &out.MappedAt)
	if talent.IsNoRows(err) {
		return out, nil
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	fam.ID = famID
	out.Family, out.Level = &fam, &lv
	g := lv.Grade
	out.Grade = &g
	if out.Ladder, err = ladderSteps(ctx, db, tenant, lv.ID); err != nil {
		return nil, err
	}

	var nx levelRef
	err = db.QueryRowContext(ctx, `SELECT l.id, l.title, l.rank, g.id, g.name, g.code FROM career_levels l JOIN grades g ON g.tenant_id=l.tenant_id AND g.id=l.grade_id
		WHERE l.tenant_id=$1 AND l.active AND l.rank > $2 ORDER BY l.rank LIMIT 1`, tenant, lv.Rank).Scan(&nx.ID, &nx.Title, &nx.Rank, &nx.Grade.ID, &nx.Grade.Name, &nx.Grade.Code)
	hasNext := err == nil
	if err != nil && !talent.IsNoRows(err) {
		return nil, core.ErrInternal(err)
	}
	if hasNext {
		same := nx.Grade.ID == lv.Grade.ID
		nx.SameGrade = &same
		out.NextLevel = &nx
	}

	// one line per title: what makes it different inside its grade
	ids := []any{tenant, famID, lv.ID}
	q := `SELECT level_id, note FROM career_level_notes WHERE tenant_id=$1 AND family_id=$2 AND level_id IN ($3`
	if hasNext {
		q += `,$4`
		ids = append(ids, nx.ID)
	}
	rows, err := db.QueryContext(ctx, q+`)`, ids...)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	for rows.Next() {
		var id uuid.UUID
		var note string
		if err := rows.Scan(&id, &note); err != nil {
			rows.Close()
			return nil, core.ErrInternal(err)
		}
		if id == lv.ID {
			lv.Note = note
		}
		if hasNext && id == nx.ID {
			nx.Note = note
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	out.Level = &lv
	if hasNext {
		n := nx
		out.NextLevel = &n
	}

	if out.CompetenciesCurrent, err = competenciesFor(ctx, db, tenant, famID, lv.Grade.ID, p.EntityID); err != nil {
		return nil, err
	}
	if hasNext {
		if out.CompetenciesNext, err = competenciesFor(ctx, db, tenant, famID, nx.Grade.ID, p.EntityID); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// competenciesFor lists the group wide competencies of a family and grade plus those the person's own entity added.
func competenciesFor(ctx contractshttp.Context, db core.DBTX, tenant, family, grade, entity uuid.UUID) ([]compOut, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, title, coalesce(description,''), coalesce(example_behaviour,''), entity_id, sort FROM career_competencies
		WHERE tenant_id=$1 AND family_id=$2 AND grade_id=$3 AND (entity_id IS NULL OR entity_id=$4) ORDER BY sort, lower(title), id`, tenant, family, grade, entity)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []compOut{}
	for rows.Next() {
		var c compOut
		if err := rows.Scan(&c.ID, &c.Title, &c.Description, &c.ExampleBehaviour, &c.EntityID, &c.Sort); err != nil {
			return nil, core.ErrInternal(err)
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, core.ErrInternal(err)
	}
	return out, nil
}
