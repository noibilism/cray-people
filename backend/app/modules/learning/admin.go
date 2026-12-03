package learning

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

const adminPerm = "learning:manage"

// adminScope is the row scope of the caller's learning:manage grant. Course content is tenant wide;
// everything about people (enrolments, compliance, assignments) is limited to the grant's entities.
func adminScope(ctx contractshttp.Context) (core.Scope, error) {
	p := core.PrincipalFrom(ctx)
	if p == nil {
		return core.Scope{}, core.ErrUnauthenticated("Sign in required")
	}
	sc, ok := p.ScopeFor(adminPerm)
	if !ok {
		return core.Scope{}, core.ErrForbidden("You do not have access to this")
	}
	return sc, nil
}

// scopeSQL renders the scope as a predicate on employees alias e, with args starting at $n.
func scopeSQL(sc core.Scope, n int) (string, []any) { return sc.SQL("e.user_id", "e.entity_id", n) }

type courseOut struct {
	ID         uuid.UUID  `json:"id"`
	Title      string     `json:"title"`
	Desc       *string    `json:"description"`
	Category   *string    `json:"category"`
	Level      string     `json:"level"`
	Status     string     `json:"status"`
	Mandatory  bool       `json:"mandatory"`
	PassMark   int        `json:"pass_mark"`
	CertMonths *int       `json:"certificate_months"`
	Minutes    int        `json:"duration_minutes"`
	Lessons    int        `json:"lessons_count"`
	Questions  int        `json:"questions_count"`
	Assigned   int        `json:"assigned"`
	Completion int        `json:"completion_pct"`
	Content    *string    `json:"content_type"`
	Published  *time.Time `json:"published_at"`
	Created    time.Time  `json:"created_at"`
	Updated    time.Time  `json:"updated_at"`
}

const courseSelect = `SELECT c.id, c.title, c.description, c.category, c.level, c.status, c.mandatory, c.pass_mark, c.certificate_months, c.duration_minutes,
	coalesce(l.n,0), coalesce(qq.n,0), coalesce(en.total,0), coalesce(en.valid,0), l.kind, c.published_at, c.created_at, c.updated_at
	FROM learn_courses c
	LEFT JOIN LATERAL (SELECT count(*)::int AS n, (array_agg(kind ORDER BY position))[1] AS kind FROM learn_lessons x WHERE x.tenant_id=c.tenant_id AND x.course_id=c.id) l ON true
	LEFT JOIN LATERAL (SELECT count(*)::int AS n FROM learn_quizzes z JOIN learn_questions q ON q.tenant_id=z.tenant_id AND q.quiz_id=z.id WHERE z.tenant_id=c.tenant_id AND z.course_id=c.id) qq ON true
	LEFT JOIN LATERAL (SELECT count(*)::int AS total, count(*) FILTER (WHERE x.status='completed' AND (x.expires_at IS NULL OR x.expires_at > now()))::int AS valid
	    FROM learn_enrolments x JOIN employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id WHERE x.tenant_id=c.tenant_id AND x.course_id=c.id AND %s) en ON true`

func scanCourse(r interface{ Scan(...any) error }) (courseOut, error) {
	var c courseOut
	var months *int16
	var valid int
	var ct *string
	var cm *int16
	_ = cm
	var lvl, st string
	var pm, mins int
	if err := r.Scan(&c.ID, &c.Title, &c.Desc, &c.Category, &lvl, &st, &c.Mandatory, &pm, &months, &mins, &c.Lessons, &c.Questions, &c.Assigned, &valid, &ct, &c.Published, &c.Created, &c.Updated); err != nil {
		return c, err
	}
	c.Level, c.Status, c.PassMark, c.Minutes = lvl, st, pm, mins
	if months != nil {
		v := int(*months)
		c.CertMonths = &v
	}
	c.Completion = Percent(valid, c.Assigned)
	if ct != nil {
		m := contentTypeFor(*ct)
		c.Content = &m
	}
	return c, nil
}

func contentTypeFor(kind string) string {
	switch kind {
	case "video":
		return "video"
	case "scorm":
		return "scorm"
	}
	return "document"
}

// AdminListCourses handles GET /admin/learning/courses?status=&category=&q= (newest first). The UI does
// not paginate this list, so the default limit is 100 (the maximum).
func AdminListCourses(ctx contractshttp.Context) contractshttp.Response {
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	limit := talent.PageLimit(ctx, pq, 100)
	frag, sargs := scopeSQL(sc, 2)
	args := append([]any{core.TenantID(ctx)}, sargs...)
	q := fmt.Sprintf(courseSelect, frag) + ` WHERE c.tenant_id=$1`
	if v := ctx.Request().Query("status"); v != "" {
		if v != "draft" && v != "published" && v != "archived" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, published or archived"}))
		}
		args = append(args, v)
		q += ` AND c.status=$` + strconv.Itoa(len(args))
	}
	if v := strings.TrimSpace(ctx.Request().Query("category")); v != "" {
		args = append(args, v)
		q += ` AND c.category=$` + strconv.Itoa(len(args))
	}
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		args = append(args, talent.Like(v))
		q += ` AND c.title ILIKE $` + strconv.Itoa(len(args)) + ` ESCAPE '\'`
	}
	if len(pq.Cursor) != 0 {
		ts, e1 := time.Parse(time.RFC3339Nano, firstOr(pq.Cursor, 0))
		id, e2 := uuid.Parse(firstOr(pq.Cursor, 1))
		if len(pq.Cursor) != 2 || e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, ts, id)
		q += fmt.Sprintf(` AND (c.created_at, c.id) < ($%d,$%d)`, len(args)-1, len(args))
	}
	args = append(args, limit+1)
	q += ` ORDER BY c.created_at DESC, c.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	var list []courseOut
	for rows.Next() {
		c, err := scanCourse(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: limit}
	if len(list) > limit {
		list = list[:limit]
		last := list[len(list)-1]
		info.NextCursor = core.EncodeCursor(last.Created.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	if list == nil {
		list = []courseOut{}
	}
	return core.PageReply(ctx, list, info)
}

func firstOr(s []string, i int) string {
	if i < len(s) {
		return s[i]
	}
	return ""
}

// ---------------------------------------------------------------------------------------------
// create / read / update
// ---------------------------------------------------------------------------------------------

type optionReq struct {
	Text      string `json:"text" validate:"omitempty,max=500"`
	Label     string `json:"label" validate:"omitempty,max=500"`
	IsCorrect bool   `json:"is_correct"`
}

type questionReq struct {
	Text    string      `json:"text" validate:"omitempty,max=1000"`
	Prompt  string      `json:"prompt" validate:"omitempty,max=1000"`
	Options []optionReq `json:"options" validate:"required,min=2,max=8,dive"`
}

type lessonReq struct {
	Title   string `json:"title" validate:"required,notblank,max=200"`
	Kind    string `json:"kind" validate:"omitempty,oneof=document text"`
	Body    string `json:"body" validate:"omitempty,max=50000"`
	Minutes int    `json:"duration_minutes" validate:"omitempty,min=0,max=1000"`
}

type courseReq struct {
	Title      string        `json:"title" validate:"required,notblank,min=2,max=200"`
	Desc       *string       `json:"description" validate:"omitempty,max=5000"`
	Category   *string       `json:"category" validate:"omitempty,max=60"`
	Level      string        `json:"level" validate:"omitempty,oneof=beginner intermediate advanced"`
	Mandatory  bool          `json:"mandatory"`
	PassMark   int           `json:"pass_mark" validate:"omitempty,min=1,max=100"`
	CertMonths *int          `json:"certificate_months" validate:"omitempty,min=1,max=120"`
	Minutes    int           `json:"duration_minutes" validate:"omitempty,min=0,max=10000"`
	Lessons    []lessonReq   `json:"lessons" validate:"omitempty,max=100,dive"`
	Questions  []questionReq `json:"questions" validate:"omitempty,max=100,dive"`
}

type builtQuestion struct {
	Prompt   string
	Multiple bool
	Options  []builtOption
}
type builtOption struct {
	Label   string
	Correct bool
}

func buildQuiz(in []questionReq) ([]builtQuestion, error) {
	out := make([]builtQuestion, 0, len(in))
	for i, q := range in {
		f := fmt.Sprintf("questions[%d]", i)
		prompt := strings.TrimSpace(q.Text)
		if prompt == "" {
			prompt = strings.TrimSpace(q.Prompt)
		}
		if prompt == "" {
			return nil, core.ErrValidation(map[string]string{f + ".text": "is required"})
		}
		bq := builtQuestion{Prompt: prompt}
		correct := 0
		seen := map[string]bool{}
		for j, o := range q.Options {
			label := strings.TrimSpace(o.Text)
			if label == "" {
				label = strings.TrimSpace(o.Label)
			}
			if label == "" {
				return nil, core.ErrValidation(map[string]string{fmt.Sprintf("%s.options[%d]", f, j): "is required"})
			}
			if seen[strings.ToLower(label)] {
				return nil, core.ErrValidation(map[string]string{f + ".options": "answers must be different"})
			}
			seen[strings.ToLower(label)] = true
			if o.IsCorrect {
				correct++
			}
			bq.Options = append(bq.Options, builtOption{label, o.IsCorrect})
		}
		if correct == 0 {
			return nil, core.ErrValidation(map[string]string{f + ".options": "mark at least one correct answer"})
		}
		if correct == len(q.Options) {
			return nil, core.ErrValidation(map[string]string{f + ".options": "not every answer can be correct"})
		}
		bq.Multiple = correct > 1
		out = append(out, bq)
	}
	return out, nil
}

func saveQuiz(ctx contractshttp.Context, course uuid.UUID, passMark int, qs []builtQuestion) error {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var quiz uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO learn_quizzes (tenant_id, course_id, title, pass_mark) VALUES ($1,$2,'Quiz',$3)
		ON CONFLICT (course_id) DO UPDATE SET pass_mark=EXCLUDED.pass_mark RETURNING id`, tid, course, passMark).Scan(&quiz)
	if err != nil {
		return core.ErrInternal(err)
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM learn_questions WHERE tenant_id=$1 AND quiz_id=$2`, tid, quiz); err != nil {
		return core.ErrInternal(err)
	}
	for i, q := range qs {
		var qid uuid.UUID
		if err := db.QueryRowContext(ctx, `INSERT INTO learn_questions (tenant_id, quiz_id, position, prompt, multiple) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
			tid, quiz, i+1, q.Prompt, q.Multiple).Scan(&qid); err != nil {
			return core.ErrInternal(err)
		}
		for j, o := range q.Options {
			if _, err := db.ExecContext(ctx, `INSERT INTO learn_options (tenant_id, question_id, position, label, is_correct) VALUES ($1,$2,$3,$4,$5)`, tid, qid, j+1, o.Label, o.Correct); err != nil {
				return core.ErrInternal(err)
			}
		}
	}
	if len(qs) == 0 {
		if _, err := db.ExecContext(ctx, `DELETE FROM learn_quizzes WHERE tenant_id=$1 AND id=$2`, tid, quiz); err != nil {
			return core.ErrInternal(err)
		}
	}
	return nil
}

func saveLessons(ctx contractshttp.Context, course uuid.UUID, ls []lessonReq, start int) error {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	for i, l := range ls {
		kind := l.Kind
		if kind == "" {
			kind = "text"
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO learn_lessons (tenant_id, course_id, position, title, kind, body, duration_minutes) VALUES ($1,$2,$3,$4,$5,$6,$7)`,
			tid, course, start+i+1, strings.TrimSpace(l.Title), kind, nullIfEmpty(l.Body), l.Minutes); err != nil {
			return core.ErrInternal(err)
		}
	}
	return nil
}

func nullIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func loadCourseOut(ctx contractshttp.Context, id uuid.UUID) (courseOut, error) {
	sc, err := adminScope(ctx)
	if err != nil {
		return courseOut{}, err
	}
	frag, sargs := scopeSQL(sc, 3)
	args := append([]any{core.TenantID(ctx), id}, sargs...)
	c, err := scanCourse(core.DBFor(ctx).QueryRowContext(ctx, fmt.Sprintf(courseSelect, frag)+` WHERE c.tenant_id=$1 AND c.id=$2`, args...))
	if talent.IsNoRows(err) {
		return c, core.ErrNotFound("Course")
	}
	return c, talent.Internal(err)
}

// AdminCreateCourse handles POST /admin/learning/courses. The course starts as a draft; upload content
// with POST /courses/{id}/content and publish with PATCH {status:"published"}.
func AdminCreateCourse(ctx contractshttp.Context) contractshttp.Response {
	var req courseReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	quiz, err := buildQuiz(req.Questions)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.PassMark == 0 {
		req.PassMark = 70
	}
	if req.Level == "" {
		req.Level = "beginner"
	}
	p := core.PrincipalFrom(ctx)
	var id uuid.UUID
	if err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO learn_courses (tenant_id, title, description, category, level, mandatory, pass_mark, certificate_months, duration_minutes, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`, p.TenantID, strings.TrimSpace(req.Title), req.Desc, req.Category, req.Level, req.Mandatory, req.PassMark, req.CertMonths, req.Minutes, p.UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := saveLessons(ctx, id, req.Lessons, 0); err != nil {
		return core.Fail(ctx, err)
	}
	if len(quiz) > 0 {
		if err := saveQuiz(ctx, id, req.PassMark, quiz); err != nil {
			return core.Fail(ctx, err)
		}
	}
	out, err := loadCourseOut(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.course.create", ObjectType: "course", ObjectID: id.String(), After: map[string]any{"title": out.Title, "questions": len(quiz), "lessons": len(req.Lessons)}})
	return core.Created(ctx, out)
}

// AdminGetCourse handles GET /admin/learning/courses/{id}: the editor view, with answers marked.
func AdminGetCourse(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	out, err := loadCourseOut(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	sg, err := newSigner(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	lessons, err := loadLessons(ctx, id, nil, sg)
	if err != nil {
		return core.Fail(ctx, err)
	}
	quiz, err := loadQuizAdmin(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, map[string]any{"course": out, "id": out.ID, "title": out.Title, "status": out.Status, "lessons": lessons, "quiz": quiz})
}

type coursePatch struct {
	Title      *string        `json:"title" validate:"omitempty,notblank,min=2,max=200"`
	Desc       *string        `json:"description" validate:"omitempty,max=5000"`
	Category   *string        `json:"category" validate:"omitempty,max=60"`
	Level      *string        `json:"level" validate:"omitempty,oneof=beginner intermediate advanced"`
	Mandatory  *bool          `json:"mandatory"`
	PassMark   *int           `json:"pass_mark" validate:"omitempty,min=1,max=100"`
	CertMonths *int           `json:"certificate_months" validate:"omitempty,min=1,max=120"`
	Minutes    *int           `json:"duration_minutes" validate:"omitempty,min=0,max=10000"`
	Status     *string        `json:"status" validate:"omitempty,oneof=draft published archived"`
	Lessons    *[]lessonReq   `json:"lessons" validate:"omitempty,max=100,dive"`
	Questions  *[]questionReq `json:"questions" validate:"omitempty,max=100,dive"`
}

// CanTransition is the course status machine: draft to published or archived, published to archived
// (and back from archived to published), never back to draft once it has been published.
func CanTransition(from, to string) bool {
	if from == to {
		return true
	}
	switch from {
	case "draft":
		return to == "published" || to == "archived"
	case "published":
		return to == "archived"
	case "archived":
		return to == "published"
	}
	return false
}

// AdminPatchCourse handles PATCH /admin/learning/courses/{id}.
func AdminPatchCourse(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req coursePatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var status string
	var passMark int
	if err := db.QueryRowContext(ctx, `SELECT status, pass_mark FROM learn_courses WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tid, id).Scan(&status, &passMark); err != nil {
		if talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrNotFound("Course"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if status == "archived" && (req.Status == nil || *req.Status != "published") {
		return core.Fail(ctx, core.ErrConflict("An archived course can only be republished"))
	}
	if req.Status != nil && !CanTransition(status, *req.Status) {
		return core.Fail(ctx, core.ErrConflict("A published course cannot go back to draft"))
	}
	if req.Lessons != nil && status != "draft" {
		return core.Fail(ctx, core.ErrConflict("Lessons can only be replaced while the course is a draft"))
	}
	if req.PassMark != nil {
		passMark = *req.PassMark
	}
	if req.Questions != nil {
		var attempts int
		if err := db.QueryRowContext(ctx, `SELECT count(*) FROM learn_attempts a JOIN learn_quizzes q ON q.tenant_id=a.tenant_id AND q.id=a.quiz_id WHERE a.tenant_id=$1 AND q.course_id=$2`, tid, id).Scan(&attempts); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if attempts > 0 {
			return core.Fail(ctx, core.ErrConflict("The quiz has attempts and can no longer be replaced"))
		}
		quiz, err := buildQuiz(*req.Questions)
		if err != nil {
			return core.Fail(ctx, err)
		}
		if err := saveQuiz(ctx, id, passMark, quiz); err != nil {
			return core.Fail(ctx, err)
		}
	} else if req.PassMark != nil {
		if _, err := db.ExecContext(ctx, `UPDATE learn_quizzes SET pass_mark=$3 WHERE tenant_id=$1 AND course_id=$2`, tid, id, passMark); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	if req.Lessons != nil {
		if _, err := db.ExecContext(ctx, `DELETE FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2 AND file_id IS NULL`, tid, id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		var maxPos int
		if err := db.QueryRowContext(ctx, `SELECT coalesce(max(position),0) FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2`, tid, id).Scan(&maxPos); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := saveLessons(ctx, id, *req.Lessons, maxPos); err != nil {
			return core.Fail(ctx, err)
		}
	}
	if req.Status != nil && *req.Status == "published" && status != "published" {
		var lessons, questions int
		if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2),
			(SELECT count(*) FROM learn_quizzes z JOIN learn_questions q ON q.tenant_id=z.tenant_id AND q.quiz_id=z.id WHERE z.tenant_id=$1 AND z.course_id=$2)`, tid, id).Scan(&lessons, &questions); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if lessons == 0 && questions == 0 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "add content or a quiz before publishing"}))
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE learn_courses SET title=coalesce($3,title), description=coalesce($4,description), category=coalesce($5,category), level=coalesce($6,level),
		mandatory=coalesce($7,mandatory), pass_mark=$8, certificate_months=coalesce($9,certificate_months), duration_minutes=coalesce($10,duration_minutes),
		status=coalesce($11,status), published_at=CASE WHEN $11='published' AND published_at IS NULL THEN now() ELSE published_at END, updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tid, id, trimPtr(req.Title), req.Desc, req.Category, req.Level, req.Mandatory, passMark, req.CertMonths, req.Minutes, req.Status); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out, err := loadCourseOut(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.course.update", ObjectType: "course", ObjectID: id.String(), Before: map[string]any{"status": status}, After: map[string]any{"status": out.Status, "title": out.Title}})
	return core.OK(ctx, out)
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

// ---------------------------------------------------------------------------------------------
// stats
// ---------------------------------------------------------------------------------------------

// AdminCourseStats handles GET /admin/learning/courses/{id}/stats.
func AdminCourseStats(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	sc, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if _, err := loadCourseOut(ctx, id); err != nil {
		return core.Fail(ctx, err)
	}
	frag, sargs := scopeSQL(sc, 3)
	args := append([]any{core.TenantID(ctx), id}, sargs...)
	var assigned, inProg, completed, valid, overdue, certs, attempts, passedAttempts int
	var avg *float64
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*)::int,
		count(*) FILTER (WHERE x.status='in_progress')::int,
		count(*) FILTER (WHERE x.status='completed')::int,
		count(*) FILTER (WHERE x.status='completed' AND (x.expires_at IS NULL OR x.expires_at > now()))::int,
		count(*) FILTER (WHERE NOT (x.status='completed' AND (x.expires_at IS NULL OR x.expires_at > now())) AND x.due_date < current_date)::int,
		avg(x.best_score)::float8,
		(SELECT count(*) FROM learn_certificates c JOIN employees e ON e.tenant_id=c.tenant_id AND e.id=c.employee_id WHERE c.tenant_id=$1 AND c.course_id=$2 AND c.revoked_at IS NULL AND `+frag+`)::int,
		(SELECT count(*) FROM learn_attempts a JOIN learn_quizzes z ON z.tenant_id=a.tenant_id AND z.id=a.quiz_id JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id WHERE a.tenant_id=$1 AND z.course_id=$2 AND `+frag+`)::int,
		(SELECT count(*) FROM learn_attempts a JOIN learn_quizzes z ON z.tenant_id=a.tenant_id AND z.id=a.quiz_id JOIN employees e ON e.tenant_id=a.tenant_id AND e.id=a.employee_id WHERE a.tenant_id=$1 AND z.course_id=$2 AND a.passed AND `+frag+`)::int
		FROM learn_enrolments x JOIN employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id WHERE x.tenant_id=$1 AND x.course_id=$2 AND `+frag, args...).
		Scan(&assigned, &inProg, &completed, &valid, &overdue, &avg, &certs, &attempts, &passedAttempts)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res := map[string]any{"assigned": assigned, "in_progress": inProg, "completed": completed, "overdue": overdue, "certificates": certs,
		"attempts": attempts, "completion_pct": Percent(valid, assigned), "pass_rate": Percent(passedAttempts, attempts), "avg_score": nil}
	if avg != nil {
		res["avg_score"] = Round1(*avg)
	}
	return core.OK(ctx, res)
}

// Round1 rounds to one decimal.
func Round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }
