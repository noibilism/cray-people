package career

import (
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// ---------- families ----------

type familyOut struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Code        string    `json:"code"`
	Description *string   `json:"description"`
	Active      bool      `json:"active"`
	Sort        int       `json:"sort"`
	MappedCount int       `json:"mapped_count"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// AdminFamilies handles GET /admin/career/families?active=true|false. mapped_count counts the people in the caller's scope.
func AdminFamilies(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.add("f.tenant_id = ?", core.TenantID(ctx))
	switch v := trim(ctx.Request().Query("active")); v {
	case "":
	case "true", "false":
		b.add("f.active = ?", v == "true")
	default:
		return core.Fail(ctx, core.ErrValidation(map[string]string{"active": "must be true or false"}))
	}
	sb := &qb{args: b.args}
	frag, sargs := sc.SQL("e.user_id", "e.entity_id", len(b.args)+1)
	sb.args = append(sb.args, sargs...)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT f.id, f.name, f.code, f.description, f.active, f.sort, f.created_at, f.updated_at,
		(SELECT count(*) FROM career_employee_levels el JOIN employees e ON e.tenant_id=el.tenant_id AND e.id=el.employee_id WHERE el.tenant_id=f.tenant_id AND el.family_id=f.id AND `+frag+`)::int
		FROM career_families f WHERE `+b.where()+` ORDER BY f.sort, lower(f.name), f.id`, sb.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []familyOut{}
	for rows.Next() {
		var f familyOut
		if err := rows.Scan(&f.ID, &f.Name, &f.Code, &f.Description, &f.Active, &f.Sort, &f.CreatedAt, &f.UpdatedAt, &f.MappedCount); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

type familyReq struct {
	Name        string  `json:"name" validate:"required,notblank,max=400"`
	Code        string  `json:"code" validate:"required,notblank,max=100"`
	Description *string `json:"description" validate:"omitempty,max=4000"`
	Active      *bool   `json:"active"`
	Sort        *int    `json:"sort"`
}

func getFamily(ctx contractshttp.Context, id uuid.UUID) (*familyOut, error) {
	var f familyOut
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, name, code, description, active, sort, created_at, updated_at FROM career_families WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id).
		Scan(&f.ID, &f.Name, &f.Code, &f.Description, &f.Active, &f.Sort, &f.CreatedAt, &f.UpdatedAt)
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Job family")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &f, nil
}

// AdminCreateFamily handles POST /admin/career/families.
func AdminCreateFamily(ctx contractshttp.Context) contractshttp.Response {
	if _, err := groupAdmin(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	var req familyReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	name := fe.text("name", req.Name, 2, 80)
	code := fe.code("code", req.Code)
	_, desc := fe.optText("description", req.Description, 500)
	fe.sortVal("sort", req.Sort)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	active := req.Active == nil || *req.Active
	sort := 0
	if req.Sort != nil {
		sort = *req.Sort
	}
	var id uuid.UUID
	err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO career_families (tenant_id, name, code, description, active, sort) VALUES ($1,$2,$3,$4,$5,$6) RETURNING id`,
		core.TenantID(ctx), name, code, desc, active, sort).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A job family with this name or code already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	f, err := getFamily(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	recordEvent(ctx, "career.family.create", "career_family", id, nil, nil, map[string]any{"name": name, "code": code, "active": active}, nil)
	return core.Created(ctx, f)
}

type familyPatch struct {
	Name        *string `json:"name" validate:"omitempty,max=400"`
	Code        *string `json:"code" validate:"omitempty,max=100"`
	Description *string `json:"description" validate:"omitempty,max=4000"`
	Active      *bool   `json:"active"`
	Sort        *int    `json:"sort"`
}

// AdminPatchFamily handles PATCH /admin/career/families/{id}.
func AdminPatchFamily(ctx contractshttp.Context) contractshttp.Response {
	if _, err := groupAdmin(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Job family")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req familyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := getFamily(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	var name, code *string
	if req.Name != nil {
		v := fe.text("name", *req.Name, 2, 80)
		name = &v
	}
	if req.Code != nil {
		v := fe.code("code", *req.Code)
		code = &v
	}
	setDesc, desc := fe.optText("description", req.Description, 500)
	fe.sortVal("sort", req.Sort)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	_, err = core.DBFor(ctx).ExecContext(ctx, `UPDATE career_families SET name=COALESCE($3,name), code=COALESCE($4,code), description=CASE WHEN $5 THEN $6 ELSE description END,
		active=COALESCE($7,active), sort=COALESCE($8,sort), updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id, name, code, setDesc, desc, req.Active, req.Sort)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("A job family with this name or code already exists"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	f, err := getFamily(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	recordEvent(ctx, "career.family.update", "career_family", id, nil, map[string]any{"name": cur.Name, "code": cur.Code, "active": cur.Active},
		map[string]any{"name": f.Name, "code": f.Code, "active": f.Active}, nil)
	return core.OK(ctx, f)
}

// AdminArchiveFamily handles DELETE /admin/career/families/{id}: the family is archived (active=false), never removed, so
// people already mapped to it keep their record. It cannot be chosen for new mappings.
func AdminArchiveFamily(ctx contractshttp.Context) contractshttp.Response {
	if _, err := groupAdmin(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Job family")
	if err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := getFamily(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if cur.Active {
		if _, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE career_families SET active=false, updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		recordEvent(ctx, "career.family.archive", "career_family", id, nil, map[string]any{"active": true}, map[string]any{"active": false}, map[string]any{"name": cur.Name})
	}
	return core.NoContent(ctx)
}

// ---------- levels ----------

type levelOut struct {
	ID          uuid.UUID `json:"id"`
	GradeID     uuid.UUID `json:"grade_id"`
	Title       string    `json:"title"`
	Rank        int       `json:"rank"`
	Active      bool      `json:"active"`
	MappedCount int       `json:"mapped_count"`
}

type gradeGroup struct {
	GradeID    uuid.UUID  `json:"grade_id"`
	GradeName  string     `json:"grade_name"`
	GradeCode  string     `json:"grade_code"`
	GradeLevel int        `json:"grade_level"`
	Levels     []levelOut `json:"levels"`
}

// AdminLevels handles GET /admin/career/levels: the ladder grouped by grade (grades in order, levels by rank). Active grades
// without levels are listed too so a title can be added to them.
func AdminLevels(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	frag, sargs := sc.SQL("e.user_id", "e.entity_id", 2)
	args := append([]any{core.TenantID(ctx)}, sargs...)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT g.id, g.name, g.code, g.level, l.id, l.title, l.rank, l.active,
		CASE WHEN l.id IS NULL THEN 0 ELSE (SELECT count(*) FROM career_employee_levels el JOIN employees e ON e.tenant_id=el.tenant_id AND e.id=el.employee_id WHERE el.tenant_id=l.tenant_id AND el.level_id=l.id AND `+frag+`)::int END
		FROM grades g LEFT JOIN career_levels l ON l.tenant_id=g.tenant_id AND l.grade_id=g.id
		WHERE g.tenant_id=$1 AND (g.active OR l.id IS NOT NULL) ORDER BY g.level, lower(g.name), g.id, l.rank`, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []gradeGroup{}
	for rows.Next() {
		var gg gradeGroup
		var lid uuid.NullUUID
		var title *string
		var rank *int
		var active *bool
		var mapped int
		if err := rows.Scan(&gg.GradeID, &gg.GradeName, &gg.GradeCode, &gg.GradeLevel, &lid, &title, &rank, &active, &mapped); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if len(out) == 0 || out[len(out)-1].GradeID != gg.GradeID {
			gg.Levels = []levelOut{}
			out = append(out, gg)
		}
		if lid.Valid && title != nil && rank != nil && active != nil {
			cur := &out[len(out)-1]
			cur.Levels = append(cur.Levels, levelOut{ID: lid.UUID, GradeID: cur.GradeID, Title: *title, Rank: *rank, Active: *active, MappedCount: mapped})
		}
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

type levelReq struct {
	GradeID string `json:"grade_id" validate:"required,uuid"`
	Title   string `json:"title" validate:"required,notblank,max=400"`
	Rank    *int   `json:"rank"`
	Active  *bool  `json:"active"`
}

func getLevel(ctx contractshttp.Context, id uuid.UUID) (*levelOut, error) {
	var l levelOut
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, grade_id, title, rank, active FROM career_levels WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id).Scan(&l.ID, &l.GradeID, &l.Title, &l.Rank, &l.Active)
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Level")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return &l, nil
}

// AdminCreateLevel handles POST /admin/career/levels. rank defaults to the end of the ladder.
func AdminCreateLevel(ctx contractshttp.Context) contractshttp.Response {
	if _, err := groupAdmin(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	var req levelReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	title := fe.text("title", req.Title, 2, 80)
	if req.Rank != nil && (*req.Rank < 1 || *req.Rank > 10000) {
		fe["rank"] = "must be between 1 and 10000"
	}
	gid, _ := uuid.Parse(req.GradeID)
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	if len(fe) == 0 {
		var ok bool
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM grades WHERE tenant_id=$1 AND id=$2)`, tenant, gid).Scan(&ok); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if !ok {
			fe["grade_id"] = "is not a known grade"
		}
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	rank := 0
	if req.Rank != nil {
		rank = *req.Rank
	} else {
		if err := db.QueryRowContext(ctx, `SELECT coalesce(max(rank),0)+1 FROM career_levels WHERE tenant_id=$1`, tenant).Scan(&rank); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if rank > 10000 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"rank": "the ladder is full"}))
		}
	}
	active := req.Active == nil || *req.Active
	var id uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO career_levels (tenant_id, grade_id, title, rank, active) VALUES ($1,$2,$3,$4,$5) RETURNING id`, tenant, gid, title, rank, active).Scan(&id)
	if core.IsUniqueViolation(err) {
		return core.Fail(ctx, core.ErrConflict("This rank is already used or the grade already has a level with this title"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	l, err := getLevel(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	recordEvent(ctx, "career.level.create", "career_level", id, nil, nil, map[string]any{"title": title, "grade_id": gid.String(), "rank": rank, "active": active}, nil)
	return core.Created(ctx, l)
}

type levelPatch struct {
	Title  *string `json:"title" validate:"omitempty,max=400"`
	Rank   *int    `json:"rank"`
	Active *bool   `json:"active"`
}

// AdminPatchLevel handles PATCH /admin/career/levels/{id}: rename, move in the ladder, or archive (active=false).
func AdminPatchLevel(ctx contractshttp.Context) contractshttp.Response {
	if _, err := groupAdmin(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Level")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req levelPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := getLevel(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	var title *string
	if req.Title != nil {
		v := fe.text("title", *req.Title, 2, 80)
		title = &v
	}
	if req.Rank != nil && (*req.Rank < 1 || *req.Rank > 10000) {
		fe["rank"] = "must be between 1 and 10000"
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE career_levels SET title=COALESCE($3,title), rank=COALESCE($4,rank), active=COALESCE($5,active), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		core.TenantID(ctx), id, title, req.Rank, req.Active); err != nil {
		if core.IsUniqueViolation(err) {
			return core.Fail(ctx, core.ErrConflict("This rank is already used or the grade already has a level with this title"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	l, err := getLevel(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	recordEvent(ctx, "career.level.update", "career_level", id, nil, map[string]any{"title": cur.Title, "rank": cur.Rank, "active": cur.Active},
		map[string]any{"title": l.Title, "rank": l.Rank, "active": l.Active}, nil)
	return core.OK(ctx, l)
}

// ---------- competencies ----------

type competencyOut struct {
	ID               uuid.UUID  `json:"id"`
	FamilyID         uuid.UUID  `json:"family_id"`
	GradeID          uuid.UUID  `json:"grade_id"`
	EntityID         *uuid.UUID `json:"entity_id"`
	Title            string     `json:"title"`
	Description      string     `json:"description"`
	ExampleBehaviour string     `json:"example_behaviour"`
	Sort             int        `json:"sort"`
}

const maxCompetenciesPerCell = 40

const compCols = `c.id, c.family_id, c.grade_id, c.entity_id, c.title, coalesce(c.description,''), coalesce(c.example_behaviour,''), c.sort`

func scanComp(r rowScanner) (*competencyOut, error) {
	var c competencyOut
	if err := r.Scan(&c.ID, &c.FamilyID, &c.GradeID, &c.EntityID, &c.Title, &c.Description, &c.ExampleBehaviour, &c.Sort); err != nil {
		return nil, err
	}
	return &c, nil
}

// compVisible adds the rule that an entity limited admin sees group competencies and those of their own entities.
func compVisible(b *qb, sc core.Scope) {
	if sc.Kind == core.ScopeGroup {
		return
	}
	frag, args := sc.SQL("", "c.entity_id", len(b.args)+1)
	b.args = append(b.args, args...)
	b.conds = append(b.conds, "(c.entity_id IS NULL OR "+frag+")")
}

// AdminCompetencies handles GET /admin/career/competencies?family_id=&grade_id=.
func AdminCompetencies(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.add("c.tenant_id = ?", core.TenantID(ctx))
	for _, f := range [][2]string{{"family_id", "c.family_id"}, {"grade_id", "c.grade_id"}} {
		v, e := talent.QueryUUID(ctx, f[0])
		if e != nil {
			return core.Fail(ctx, e)
		}
		if v != nil {
			b.add(f[1]+" = ?", *v)
		}
	}
	compVisible(b, sc)
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+compCols+` FROM career_competencies c JOIN grades g ON g.tenant_id=c.tenant_id AND g.id=c.grade_id WHERE `+b.where()+
		` ORDER BY g.level, c.sort, lower(c.title), c.id LIMIT 1000`, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []*competencyOut{}
	for rows.Next() {
		c, err := scanComp(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}

type competencyReq struct {
	FamilyID         string  `json:"family_id" validate:"required,uuid"`
	GradeID          string  `json:"grade_id" validate:"required,uuid"`
	EntityID         *string `json:"entity_id" validate:"omitempty,max=64"`
	Title            string  `json:"title" validate:"required,notblank,max=400"`
	Description      *string `json:"description" validate:"omitempty,max=4000"`
	ExampleBehaviour *string `json:"example_behaviour" validate:"omitempty,max=4000"`
	Sort             *int    `json:"sort"`
}

// competencyWriteAllowed is the rule for adding or changing a competency: an entity limited admin only works on
// competencies of their own entities; group wide ones (entity_id empty) need a group wide admin.
func competencyWriteAllowed(sc core.Scope, entity *uuid.UUID) bool {
	if sc.Kind == core.ScopeGroup {
		return true
	}
	if entity == nil {
		return false
	}
	for _, e := range sc.Entities {
		if e == *entity {
			return true
		}
	}
	return false
}

// AdminCreateCompetency handles POST /admin/career/competencies.
func AdminCreateCompetency(ctx contractshttp.Context) contractshttp.Response {
	pr, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req competencyReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	title := fe.text("title", req.Title, 2, 120)
	_, desc := fe.optText("description", req.Description, 1000)
	_, ex := fe.optText("example_behaviour", req.ExampleBehaviour, 1000)
	fe.sortVal("sort", req.Sort)
	_, entity := fe.optUUID("entity_id", req.EntityID)
	fam, _ := uuid.Parse(req.FamilyID)
	grade, _ := uuid.Parse(req.GradeID)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	if !competencyWriteAllowed(sc, entity) {
		return core.Fail(ctx, core.ErrForbidden("You can only add competencies for your own entities"))
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	var famOK, gradeOK, entOK bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM career_families WHERE tenant_id=$1 AND id=$2), EXISTS (SELECT 1 FROM grades WHERE tenant_id=$1 AND id=$3),
		($4::uuid IS NULL OR EXISTS (SELECT 1 FROM entities WHERE tenant_id=$1 AND id=$4))`, tenant, fam, grade, entity).Scan(&famOK, &gradeOK, &entOK); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !famOK {
		fe["family_id"] = "is not a known family"
	}
	if !gradeOK {
		fe["grade_id"] = "is not a known grade"
	}
	if !entOK {
		fe["entity_id"] = "is not a known entity"
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM career_competencies WHERE tenant_id=$1 AND family_id=$2 AND grade_id=$3`, tenant, fam, grade).Scan(&n); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n >= maxCompetenciesPerCell {
		return core.Fail(ctx, core.ErrConflict("A family and grade can hold at most 40 competencies"))
	}
	sort := 0
	if req.Sort != nil {
		sort = *req.Sort
	}
	var id uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO career_competencies (tenant_id, family_id, grade_id, entity_id, title, description, example_behaviour, sort, created_by) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
		tenant, fam, grade, entity, title, desc, ex, sort, pr.UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := scanComp(db.QueryRowContext(ctx, `SELECT `+compCols+` FROM career_competencies c WHERE c.tenant_id=$1 AND c.id=$2`, tenant, id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	recordEvent(ctx, "career.competency.create", "career_competency", id, entity, nil, map[string]any{"title": title, "family_id": fam.String(), "grade_id": grade.String()}, nil)
	return core.Created(ctx, c)
}

// ownedCompetency loads a competency the caller may change; others are a 404 (group wide ones need a group wide admin).
func ownedCompetency(ctx contractshttp.Context, sc core.Scope, id uuid.UUID) (*competencyOut, error) {
	c, err := scanComp(core.DBFor(ctx).QueryRowContext(ctx, `SELECT `+compCols+` FROM career_competencies c WHERE c.tenant_id=$1 AND c.id=$2`, core.TenantID(ctx), id))
	if talent.IsNoRows(err) {
		return nil, core.ErrNotFound("Competency")
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if !competencyWriteAllowed(sc, c.EntityID) {
		if c.EntityID == nil {
			return nil, core.ErrForbidden("Only group wide administrators can change group wide competencies")
		}
		return nil, core.ErrNotFound("Competency")
	}
	return c, nil
}

type competencyPatch struct {
	Title            *string `json:"title" validate:"omitempty,max=400"`
	Description      *string `json:"description" validate:"omitempty,max=4000"`
	ExampleBehaviour *string `json:"example_behaviour" validate:"omitempty,max=4000"`
	Sort             *int    `json:"sort"`
}

// AdminPatchCompetency handles PATCH /admin/career/competencies/{id}.
func AdminPatchCompetency(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Competency")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req competencyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := ownedCompetency(ctx, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	var title *string
	if req.Title != nil {
		v := fe.text("title", *req.Title, 2, 120)
		title = &v
	}
	setDesc, desc := fe.optText("description", req.Description, 1000)
	setEx, ex := fe.optText("example_behaviour", req.ExampleBehaviour, 1000)
	fe.sortVal("sort", req.Sort)
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	if _, err := db.ExecContext(ctx, `UPDATE career_competencies SET title=COALESCE($3,title), description=CASE WHEN $4 THEN $5 ELSE description END,
		example_behaviour=CASE WHEN $6 THEN $7 ELSE example_behaviour END, sort=COALESCE($8,sort), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		core.TenantID(ctx), id, title, setDesc, desc, setEx, ex, req.Sort); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := scanComp(db.QueryRowContext(ctx, `SELECT `+compCols+` FROM career_competencies c WHERE c.tenant_id=$1 AND c.id=$2`, core.TenantID(ctx), id))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	recordEvent(ctx, "career.competency.update", "career_competency", id, c.EntityID, map[string]any{"title": cur.Title}, map[string]any{"title": c.Title}, nil)
	return core.OK(ctx, c)
}

// AdminDeleteCompetency handles DELETE /admin/career/competencies/{id}.
func AdminDeleteCompetency(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Competency")
	if err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := ownedCompetency(ctx, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM career_competencies WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	recordEvent(ctx, "career.competency.delete", "career_competency", id, cur.EntityID, map[string]any{"title": cur.Title}, nil, nil)
	return core.NoContent(ctx)
}

// ---------- level notes ----------

type noteReq struct {
	FamilyID string `json:"family_id" validate:"required,uuid"`
	LevelID  string `json:"level_id" validate:"required,uuid"`
	Note     string `json:"note" validate:"max=2000"`
}

// AdminPutLevelNote handles PUT /admin/career/level-notes: upsert the one line that says what makes a title different in
// its grade. A blank note removes the line.
func AdminPutLevelNote(ctx contractshttp.Context) contractshttp.Response {
	pr, err := groupAdmin(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req noteReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	fe := fieldErrs{}
	note := strings.TrimSpace(req.Note)
	if n := len([]rune(note)); n > 300 {
		fe["note"] = "must be at most 300 characters"
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	fam, _ := uuid.Parse(req.FamilyID)
	lv, _ := uuid.Parse(req.LevelID)
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	var famOK, lvOK bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM career_families WHERE tenant_id=$1 AND id=$2), EXISTS (SELECT 1 FROM career_levels WHERE tenant_id=$1 AND id=$3)`, tenant, fam, lv).Scan(&famOK, &lvOK); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !famOK {
		fe["family_id"] = "is not a known family"
	}
	if !lvOK {
		fe["level_id"] = "is not a known level"
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}
	if note == "" {
		if _, err := db.ExecContext(ctx, `DELETE FROM career_level_notes WHERE tenant_id=$1 AND family_id=$2 AND level_id=$3`, tenant, fam, lv); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	} else if _, err := db.ExecContext(ctx, `INSERT INTO career_level_notes (tenant_id, family_id, level_id, note, updated_by, updated_at) VALUES ($1,$2,$3,$4,$5,now())
		ON CONFLICT (tenant_id, family_id, level_id) DO UPDATE SET note=EXCLUDED.note, updated_by=EXCLUDED.updated_by, updated_at=now()`, tenant, fam, lv, note, pr.UserID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	recordEvent(ctx, "career.level_note.put", "career_level", lv, nil, nil, map[string]any{"family_id": fam.String(), "note": note}, nil)
	return core.OK(ctx, map[string]any{"family_id": fam, "level_id": lv, "note": note})
}

// AdminLevelNotes handles GET /admin/career/level-notes?family_id=.
func AdminLevelNotes(ctx contractshttp.Context) contractshttp.Response {
	if _, _, err := adminScope(ctx); err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.add("tenant_id = ?", core.TenantID(ctx))
	if v, e := talent.QueryUUID(ctx, "family_id"); e != nil {
		return core.Fail(ctx, e)
	} else if v != nil {
		b.add("family_id = ?", *v)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT family_id, level_id, note FROM career_level_notes WHERE `+b.where()+` ORDER BY family_id, level_id LIMIT 2000`, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var f, l uuid.UUID
		var n string
		if err := rows.Scan(&f, &l, &n); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, map[string]any{"family_id": f, "level_id": l, "note": n})
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}
