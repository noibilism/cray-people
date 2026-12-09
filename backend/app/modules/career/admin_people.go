package career

import (
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type adminPersonRow struct {
	EmployeeID     uuid.UUID  `json:"employee_id"`
	EmployeeNumber string     `json:"employee_number"`
	Name           string     `json:"name"`
	JobTitle       string     `json:"job_title"`
	EntityID       uuid.UUID  `json:"entity_id"`
	EntityName     string     `json:"entity_name"`
	Grade          *gradeRef  `json:"grade"`
	Family         *familyBit `json:"family"`
	Level          *levelBit  `json:"level"`
	LevelGrade     *gradeRef  `json:"level_grade"`
	GradeDiffers   bool       `json:"grade_differs"`
	MappedAt       *time.Time `json:"mapped_at"`
	PlanStatus     *string    `json:"plan_status"`
	PlanDue        *string    `json:"plan_due"`
	PlanOverdue    bool       `json:"plan_overdue"`
	sortLast       string
	sortFirst      string
}

// AdminPeople handles GET /admin/career/people?unmapped=true&entity=&q=&family_id=&limit=&cursor=.
func AdminPeople(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	last, first, cid, hasCur, err := nameCursor(pq)
	if err != nil {
		return core.Fail(ctx, err)
	}
	r := ctx.Request()
	b := &qb{}
	b.add("e.tenant_id = ?", core.TenantID(ctx))
	b.scope(sc, "e.user_id", "e.entity_id")
	b.add("e.status <> 'terminated'")
	switch v := trim(r.Query("unmapped")); v {
	case "", "false":
	case "true":
		b.add("el.employee_id IS NULL")
	default:
		return core.Fail(ctx, core.ErrValidation(map[string]string{"unmapped": "must be true or false"}))
	}
	ent, err := resolveEntity(ctx, r.Query("entity"))
	if err != nil {
		return core.Fail(ctx, err)
	}
	if ent != nil {
		b.add("e.entity_id = ?", *ent)
	}
	if fid, e := talent.QueryUUID(ctx, "family_id"); e != nil {
		return core.Fail(ctx, e)
	} else if fid != nil {
		b.add("el.family_id = ?", *fid)
	}
	if q := trim(r.Query("q")); q != "" {
		if len([]rune(q)) > 100 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
		}
		b.add(`(e.first_name || ' ' || e.last_name ILIKE ? ESCAPE '\' OR e.employee_number ILIKE ? ESCAPE '\' OR e.work_email ILIKE ? ESCAPE '\')`, talent.Like(q), talent.Like(q), talent.Like(q))
	}
	const from = ` FROM employees e JOIN entities en ON en.tenant_id=e.tenant_id AND en.id=e.entity_id
		LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
		LEFT JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id
		LEFT JOIN career_levels lv ON lv.tenant_id=el.tenant_id AND lv.id=el.level_id
		LEFT JOIN grades lg ON lg.tenant_id=lv.tenant_id AND lg.id=lv.grade_id
		LEFT JOIN career_families f ON f.tenant_id=el.tenant_id AND f.id=el.family_id
		LEFT JOIN career_plans p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status<>'archived'`
	db := core.DBFor(ctx)
	var total *int64
	if !hasCur {
		var n int64
		if err := db.QueryRowContext(ctx, `SELECT count(*)`+from+` WHERE `+b.where(), b.args...).Scan(&n); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		total = core.Total(n)
	}
	if hasCur {
		b.add("(lower(e.last_name), lower(e.first_name), e.id) > (?, ?, ?)", last, first, cid)
	}
	args := append(b.args, pq.Limit+1)
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.employee_number, e.first_name || ' ' || e.last_name, e.job_title, e.entity_id, en.name, g.id, g.name, g.code,
		f.id, f.name, lv.id, lv.title, lv.rank, lg.id, lg.name, lg.code, el.mapped_at, p.status, lower(e.last_name), lower(e.first_name), `+planDueSQL+`, `+planOverdueSQL+from+
		` WHERE `+b.where()+` ORDER BY lower(e.last_name), lower(e.first_name), e.id LIMIT $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []*adminPersonRow{}
	for rows.Next() {
		var x adminPersonRow
		var gID, fID, lID, lgID uuid.NullUUID
		var gName, gCode, fName, lTitle, lgName, lgCode *string
		var lRank *int
		var planDue *time.Time
		if err := rows.Scan(&x.EmployeeID, &x.EmployeeNumber, &x.Name, &x.JobTitle, &x.EntityID, &x.EntityName, &gID, &gName, &gCode,
			&fID, &fName, &lID, &lTitle, &lRank, &lgID, &lgName, &lgCode, &x.MappedAt, &x.PlanStatus, &x.sortLast, &x.sortFirst, &planDue, &x.PlanOverdue); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		x.PlanDue = dateOut(planDue)
		if gID.Valid && gName != nil && gCode != nil {
			x.Grade = &gradeRef{ID: gID.UUID, Name: *gName, Code: *gCode}
		}
		if fID.Valid && lID.Valid && fName != nil && lTitle != nil && lRank != nil {
			x.Family = &familyBit{ID: fID.UUID, Name: *fName}
			x.Level = &levelBit{ID: lID.UUID, Title: *lTitle, Rank: *lRank}
			if lgID.Valid && lgName != nil && lgCode != nil {
				x.LevelGrade = &gradeRef{ID: lgID.UUID, Name: *lgName, Code: *lgCode}
				x.GradeDiffers = x.Grade == nil || x.Grade.ID != lgID.UUID
			}
		}
		out = append(out, &x)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit, Total: total}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		l := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(l.sortLast, l.sortFirst, l.EmployeeID.String())
	}
	return core.PageReply(ctx, out, info)
}

type mapReq struct {
	EmployeeIDs []string `json:"employee_ids" validate:"required,min=1,max=500,dive,max=64"`
	FamilyID    string   `json:"family_id" validate:"required,uuid"`
	LevelID     string   `json:"level_id" validate:"required,uuid"`
}

type mapRow struct {
	EmployeeID    string    `json:"employee_id"`
	Name          string    `json:"name,omitempty"`
	Result        string    `json:"result"` // mapped | unchanged | not_found
	EmployeeGrade *gradeRef `json:"employee_grade"`
	LevelGrade    *gradeRef `json:"level_grade"`
	Warning       string    `json:"warning,omitempty"`
}

// AdminMap handles POST /admin/career/map: bulk map employees to a family and level. HR decides; nothing is guessed.
// Employees outside the caller's scope or unknown come back as not_found. A level whose grade differs from the
// employee's grade is allowed and flagged with a warning.
func AdminMap(ctx contractshttp.Context) contractshttp.Response {
	pr, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req mapReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	famID, _ := uuid.Parse(req.FamilyID)
	lvID, _ := uuid.Parse(req.LevelID)
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	fe := fieldErrs{}
	var famActive bool
	if err := db.QueryRowContext(ctx, `SELECT active FROM career_families WHERE tenant_id=$1 AND id=$2`, tenant, famID).Scan(&famActive); talent.IsNoRows(err) {
		fe["family_id"] = "is not a known family"
	} else if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !famActive {
		fe["family_id"] = "is archived"
	}
	var lg gradeRef
	var lvTitle string
	var lvActive bool
	if err := db.QueryRowContext(ctx, `SELECT l.title, l.active, g.id, g.name, g.code FROM career_levels l JOIN grades g ON g.tenant_id=l.tenant_id AND g.id=l.grade_id WHERE l.tenant_id=$1 AND l.id=$2`, tenant, lvID).
		Scan(&lvTitle, &lvActive, &lg.ID, &lg.Name, &lg.Code); talent.IsNoRows(err) {
		fe["level_id"] = "is not a known level"
	} else if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	} else if !lvActive {
		fe["level_id"] = "is archived"
	}
	seen := map[uuid.UUID]bool{}
	ids := make([]uuid.UUID, 0, len(req.EmployeeIDs))
	for _, s := range req.EmployeeIDs {
		id, e := uuid.Parse(s)
		if e != nil {
			fe["employee_ids"] = "must all be valid ids"
			break
		}
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	if err := fe.err(); err != nil {
		return core.Fail(ctx, err)
	}

	// who of these is in scope, with their grade and current mapping
	b := &qb{}
	b.add("e.tenant_id = ?", tenant)
	b.add("e.id = ANY(?::uuid[])", uuidArray(ids))
	b.scope(sc, "e.user_id", "e.entity_id")
	rows, err := db.QueryContext(ctx, `SELECT e.id, e.first_name || ' ' || e.last_name, e.entity_id, g.id, g.name, g.code, el.family_id, el.level_id
		FROM employees e LEFT JOIN grades g ON g.tenant_id=e.tenant_id AND g.id=e.grade_id
		LEFT JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id WHERE `+b.where()+` FOR UPDATE OF e`, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	type found struct {
		name   string
		entity uuid.UUID
		grade  *gradeRef
		fam    uuid.NullUUID
		lv     uuid.NullUUID
	}
	have := map[uuid.UUID]found{}
	for rows.Next() {
		var id uuid.UUID
		var f found
		var gID uuid.NullUUID
		var gName, gCode *string
		if err := rows.Scan(&id, &f.name, &f.entity, &gID, &gName, &gCode, &f.fam, &f.lv); err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if gID.Valid && gName != nil && gCode != nil {
			f.grade = &gradeRef{ID: gID.UUID, Name: *gName, Code: *gCode}
		}
		have[id] = f
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}

	sum := map[string]int{"mapped": 0, "unchanged": 0, "not_found": 0, "warnings": 0}
	out := make([]mapRow, 0, len(ids))
	for _, id := range ids {
		f, ok := have[id]
		if !ok {
			sum["not_found"]++
			out = append(out, mapRow{EmployeeID: id.String(), Result: "not_found"})
			continue
		}
		lgc := lg
		row := mapRow{EmployeeID: id.String(), Name: f.name, EmployeeGrade: f.grade, LevelGrade: &lgc}
		if f.grade == nil {
			row.Warning = "The employee has no grade on record"
		} else if f.grade.ID != lg.ID {
			row.Warning = "The employee's grade " + f.grade.Name + " differs from the grade of this level (" + lg.Name + ")"
		}
		if row.Warning != "" {
			sum["warnings"]++
		}
		if f.fam.Valid && f.lv.Valid && f.fam.UUID == famID && f.lv.UUID == lvID {
			row.Result = "unchanged"
			sum["unchanged"]++
			out = append(out, row)
			continue
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO career_employee_levels (tenant_id, employee_id, family_id, level_id, mapped_by, mapped_at) VALUES ($1,$2,$3,$4,$5,now())
			ON CONFLICT (tenant_id, employee_id) DO UPDATE SET family_id=EXCLUDED.family_id, level_id=EXCLUDED.level_id, mapped_by=EXCLUDED.mapped_by, mapped_at=now()`,
			tenant, id, famID, lvID, pr.UserID); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		ent := f.entity
		var before any
		if f.fam.Valid && f.lv.Valid {
			before = map[string]any{"family_id": f.fam.UUID.String(), "level_id": f.lv.UUID.String()}
		}
		recordEvent(ctx, "career.employee.map", "employee", id, &ent, before, map[string]any{"family_id": famID.String(), "level_id": lvID.String(), "level": lvTitle},
			map[string]any{"employee_id": id.String(), "grade_warning": row.Warning != ""})
		row.Result = "mapped"
		sum["mapped"]++
		out = append(out, row)
	}
	return core.OK(ctx, map[string]any{"results": out, "summary": sum})
}

func uuidArray(ids []uuid.UUID) string {
	s := "{"
	for i, id := range ids {
		if i > 0 {
			s += ","
		}
		s += id.String()
	}
	return s + "}"
}

type adminEmployeeOut struct {
	Employee struct {
		ID         uuid.UUID `json:"id"`
		Number     string    `json:"employee_number"`
		Name       string    `json:"name"`
		JobTitle   string    `json:"job_title"`
		EntityID   uuid.UUID `json:"entity_id"`
		EntityName string    `json:"entity_name"`
		Grade      string    `json:"grade"`
	} `json:"employee"`
	*ladderOut
	Plan *planOut `json:"plan"`
}

// AdminEmployee handles GET /admin/career/employees/{id}: the ladder and the plan of one person, for HR. Audited as a view.
func AdminEmployee(ctx contractshttp.Context) contractshttp.Response {
	pr, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	id, err := talent.ParamUUID(ctx, "id", "Employee")
	if err != nil {
		return core.Fail(ctx, err)
	}
	p, err := adminPerson(ctx, sc, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	l, err := loadLadder(ctx, db, tenant, p)
	if err != nil {
		return core.Fail(ctx, err)
	}
	plan, err := loadPlan(ctx, db, tenant, p.ID, pr.UserID)
	if err != nil {
		return core.Fail(ctx, err)
	}
	auditView(ctx, p, "hr")
	out := adminEmployeeOut{ladderOut: l, Plan: plan}
	e := &out.Employee
	e.ID, e.Number, e.Name, e.JobTitle, e.EntityID, e.EntityName, e.Grade = p.ID, p.Number, p.Name, p.JobTitle, p.EntityID, p.EntityName, p.GradeName
	return core.OK(ctx, out)
}

type coverageRow struct {
	EntityID                 uuid.UUID `json:"entity_id"`
	EntityName               string    `json:"entity_name"`
	EntityCode               string    `json:"entity_code"`
	Employees                int       `json:"employees"`
	Mapped                   int       `json:"mapped"`
	WithActivePlan           int       `json:"with_active_plan"`
	WithPlanOverdue          int       `json:"with_plan_overdue"`
	GoalsTotal               int       `json:"goals_total"`
	GoalsWithCourse          int       `json:"goals_with_course"`
	GoalsDone                int       `json:"goals_done"`
	CoursesCompletedFromPlan int       `json:"courses_completed_from_plans"`
}

// AdminCoverage handles GET /admin/career/coverage?entity=: counts per entity in the caller's scope. Employees who left are not counted.
func AdminCoverage(ctx contractshttp.Context) contractshttp.Response {
	_, sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	ent, err := resolveEntity(ctx, ctx.Request().Query("entity"))
	if err != nil {
		return core.Fail(ctx, err)
	}
	b := &qb{}
	b.add("en.tenant_id = ?", core.TenantID(ctx))
	b.scope(sc, "", "en.id")
	if ent != nil {
		b.add("en.id = ?", *ent)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT en.id, en.name, en.code,
		(SELECT count(*) FROM employees e WHERE e.tenant_id=en.tenant_id AND e.entity_id=en.id AND e.status<>'terminated')::int,
		(SELECT count(*) FROM employees e JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id WHERE e.tenant_id=en.tenant_id AND e.entity_id=en.id AND e.status<>'terminated')::int,
		(SELECT count(*) FROM employees e JOIN career_plans p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status='active' WHERE e.tenant_id=en.tenant_id AND e.entity_id=en.id AND e.status<>'terminated')::int,
		(SELECT count(*) FROM employees e JOIN career_employee_levels el ON el.tenant_id=e.tenant_id AND el.employee_id=e.id
			LEFT JOIN career_plans p ON p.tenant_id=e.tenant_id AND p.employee_id=e.id AND p.status<>'archived'
			WHERE e.tenant_id=en.tenant_id AND e.entity_id=en.id AND e.status<>'terminated' AND `+planOverdueSQL+`)::int,
		coalesce(gl.total,0), coalesce(gl.with_course,0), coalesce(gl.done,0), coalesce(gl.courses_done,0)
		FROM entities en LEFT JOIN LATERAL (
			SELECT count(*)::int AS total, count(*) FILTER (WHERE cg.course_id IS NOT NULL)::int AS with_course, count(*) FILTER (WHERE cg.status='done')::int AS done,
				count(*) FILTER (WHERE cg.course_id IS NOT NULL AND x.status='completed')::int AS courses_done
			FROM career_goals cg
			JOIN career_plans p ON p.tenant_id=cg.tenant_id AND p.id=cg.plan_id AND p.status<>'archived'
			JOIN employees e ON e.tenant_id=p.tenant_id AND e.id=p.employee_id AND e.entity_id=en.id AND e.status<>'terminated'
			LEFT JOIN learn_enrolments x ON x.tenant_id=cg.tenant_id AND x.course_id=cg.course_id AND x.employee_id=p.employee_id
			WHERE cg.tenant_id=en.tenant_id) gl ON true
		WHERE `+b.where()+` ORDER BY lower(en.name), en.id`, b.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []coverageRow{}
	for rows.Next() {
		var c coverageRow
		if err := rows.Scan(&c.EntityID, &c.EntityName, &c.EntityCode, &c.Employees, &c.Mapped, &c.WithActivePlan, &c.WithPlanOverdue, &c.GoalsTotal, &c.GoalsWithCourse, &c.GoalsDone, &c.CoursesCompletedFromPlan); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, out)
}
