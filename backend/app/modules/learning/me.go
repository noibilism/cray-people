package learning

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// ---------------------------------------------------------------------------------------------
// shared loaders
// ---------------------------------------------------------------------------------------------

type lessonOut map[string]any

// loadLessons returns the lessons of a course in order. With an enrolment the progress and resume
// position of that enrolment are included. Files get a short lived signed URL.
func loadLessons(ctx contractshttp.Context, course uuid.UUID, enrolment *uuid.UUID, sg *signer) ([]lessonOut, error) {
	var enr any
	if enrolment != nil {
		enr = *enrolment
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT l.id, l.position, l.title, l.kind, l.body, l.duration_minutes, l.file_id, f.original_name, f.size_bytes,
		coalesce(p.status='completed', false), coalesce(p.position_seconds, 0)
		FROM learn_lessons l LEFT JOIN learn_files f ON f.tenant_id=l.tenant_id AND f.id=l.file_id
		LEFT JOIN learn_lesson_progress p ON p.tenant_id=l.tenant_id AND p.lesson_id=l.id AND p.enrolment_id=$3
		WHERE l.tenant_id=$1 AND l.course_id=$2 ORDER BY l.position`, core.TenantID(ctx), course, enr)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	out := []lessonOut{}
	for rows.Next() {
		var id uuid.UUID
		var pos, mins, secs int
		var title, kind string
		var body, fname *string
		var fid *uuid.UUID
		var size *int64
		var done bool
		if err := rows.Scan(&id, &pos, &title, &kind, &body, &mins, &fid, &fname, &size, &done, &secs); err != nil {
			return nil, core.ErrInternal(err)
		}
		typ := kind
		if kind == "text" {
			typ = "document"
		}
		l := lessonOut{"id": id, "position": pos, "title": title, "type": typ, "kind": kind, "duration_minutes": mins, "complete": done, "completed": done,
			"position_seconds": secs, "body": body, "content_url": nil}
		if fid != nil {
			l["content_url"] = sg.URL(*fid)
			l["file"] = map[string]any{"name": fname, "size_bytes": size}
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// loadQuizAdmin is the editor view of a quiz: it includes which options are correct.
func loadQuizAdmin(ctx contractshttp.Context, course uuid.UUID) (map[string]any, error) {
	return loadQuiz(ctx, course, true)
}

// loadQuiz returns the quiz of a course, or nil. Employees never receive is_correct.
func loadQuiz(ctx contractshttp.Context, course uuid.UUID, admin bool) (map[string]any, error) {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var qid uuid.UUID
	var title string
	var pass, cooldown, maxFail int
	err := db.QueryRowContext(ctx, `SELECT id, title, pass_mark, cooldown_minutes, max_failures FROM learn_quizzes WHERE tenant_id=$1 AND course_id=$2`, tid, course).Scan(&qid, &title, &pass, &cooldown, &maxFail)
	if talent.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	rows, err := db.QueryContext(ctx, `SELECT q.id, q.prompt, q.multiple, o.id, o.label, o.is_correct FROM learn_questions q
		JOIN learn_options o ON o.tenant_id=q.tenant_id AND o.question_id=q.id WHERE q.tenant_id=$1 AND q.quiz_id=$2 ORDER BY q.position, o.position`, tid, qid)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	questions := []map[string]any{}
	var cur map[string]any
	var curID uuid.UUID
	for rows.Next() {
		var q, o uuid.UUID
		var prompt, label string
		var multiple, correct bool
		if err := rows.Scan(&q, &prompt, &multiple, &o, &label, &correct); err != nil {
			return nil, core.ErrInternal(err)
		}
		if cur == nil || q != curID {
			cur = map[string]any{"id": q, "prompt": prompt, "text": prompt, "multiple": multiple, "options": []map[string]any{}}
			curID = q
			questions = append(questions, cur)
		}
		opt := map[string]any{"id": o, "label": label, "text": label}
		if admin {
			opt["is_correct"] = correct
		}
		cur["options"] = append(cur["options"].([]map[string]any), opt)
	}
	return map[string]any{"id": qid, "title": title, "pass_mark": pass, "cooldown_minutes": cooldown, "max_failures": maxFail, "questions": questions}, rows.Err()
}

type enrolment struct {
	ID          uuid.UUID
	Course      uuid.UUID
	Mandatory   bool
	Due         *time.Time
	Status      string
	Progress    int
	Completion  int
	CompletedAt *time.Time
	ExpiresAt   *time.Time
	BestScore   *int
}

func (e enrolment) expired(now time.Time) bool {
	return e.Status == "completed" && e.ExpiresAt != nil && !e.ExpiresAt.After(now)
}

// ensureEnrolment returns the caller's enrolment in a course, creating it on first use and locking the
// row so lesson progress and quiz attempts of one person run one at a time. An expired completion is
// reset (a renewal): progress restarts and a new certificate will be issued on completion.
func ensureEnrolment(ctx contractshttp.Context, emp *talent.Emp, course uuid.UUID, source string) (e enrolment, created bool, err error) {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	res, err := db.ExecContext(ctx, `INSERT INTO learn_enrolments (tenant_id, course_id, employee_id, source) VALUES ($1,$2,$3,$4) ON CONFLICT (tenant_id, course_id, employee_id) DO NOTHING`, tid, course, emp.ID, source)
	if err != nil {
		return e, false, core.ErrInternal(err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		created = true
	}
	e, err = lockEnrolment(ctx, emp.ID, course)
	if err != nil {
		return e, false, err
	}
	if e.expired(time.Now()) {
		if _, err := db.ExecContext(ctx, `DELETE FROM learn_lesson_progress WHERE tenant_id=$1 AND enrolment_id=$2`, tid, e.ID); err != nil {
			return e, false, core.ErrInternal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE learn_enrolments SET status='enrolled', progress_pct=0, completion_no=completion_no+1, cycle_started_at=now(), completed_at=NULL, expires_at=NULL, started_at=NULL, best_score=NULL, updated_at=now() WHERE tenant_id=$1 AND id=$2`, tid, e.ID); err != nil {
			return e, false, core.ErrInternal(err)
		}
		e, err = lockEnrolment(ctx, emp.ID, course)
	}
	return e, created, err
}

func lockEnrolment(ctx contractshttp.Context, emp, course uuid.UUID) (enrolment, error) {
	var e enrolment
	var best *int16
	var prog, comp int16
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, course_id, mandatory, due_date, status, progress_pct, completion_no, completed_at, expires_at, best_score
		FROM learn_enrolments WHERE tenant_id=$1 AND course_id=$2 AND employee_id=$3 FOR UPDATE`, core.TenantID(ctx), course, emp).
		Scan(&e.ID, &e.Course, &e.Mandatory, &e.Due, &e.Status, &prog, &comp, &e.CompletedAt, &e.ExpiresAt, &best)
	if err != nil {
		return e, core.ErrInternal(err)
	}
	e.Progress, e.Completion = int(prog), int(comp)
	if best != nil {
		v := int(*best)
		e.BestScore = &v
	}
	return e, nil
}

type courseInfo struct {
	ID         uuid.UUID
	Title      string
	Desc       *string
	Category   *string
	Level      string
	Status     string
	Mandatory  bool
	PassMark   int
	CertMonths *int
	Minutes    int
	QuizID     *uuid.UUID
}

// courseFor loads a course the caller may see: published, or any status when they are enrolled.
func courseFor(ctx contractshttp.Context, emp *talent.Emp, id uuid.UUID) (courseInfo, error) {
	var c courseInfo
	var months *int16
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT c.id, c.title, c.description, c.category, c.level, c.status, c.mandatory, c.pass_mark, c.certificate_months, c.duration_minutes, z.id
		FROM learn_courses c LEFT JOIN learn_quizzes z ON z.tenant_id=c.tenant_id AND z.course_id=c.id
		WHERE c.tenant_id=$1 AND c.id=$2 AND (c.status='published' OR (c.status='archived' AND EXISTS (SELECT 1 FROM learn_enrolments x WHERE x.tenant_id=c.tenant_id AND x.course_id=c.id AND x.employee_id=$3)))`,
		core.TenantID(ctx), id, emp.ID).Scan(&c.ID, &c.Title, &c.Desc, &c.Category, &c.Level, &c.Status, &c.Mandatory, &c.PassMark, &months, &c.Minutes, &c.QuizID)
	if talent.IsNoRows(err) {
		return c, core.ErrNotFound("Course")
	}
	if err != nil {
		return c, core.ErrInternal(err)
	}
	if months != nil {
		v := int(*months)
		c.CertMonths = &v
	}
	return c, nil
}

// ---------------------------------------------------------------------------------------------
// catalogue and my learning
// ---------------------------------------------------------------------------------------------

type cardRow struct {
	course                  courseInfo
	enrolled                bool
	mandatory               bool
	due                     *time.Time
	status                  string
	progress, lessons, done int
	completedAt, expiresAt  *time.Time
	certID                  *uuid.UUID
	hasQuiz                 bool
	best                    *int
	seconds                 int
	enrolmentID             *uuid.UUID
	enrolledStatus          *string
}

func (c cardRow) json(now time.Time) map[string]any {
	mand := c.course.Mandatory || c.mandatory
	completed := c.enrolledStatus != nil && *c.enrolledStatus == "completed"
	expired := completed && c.expiresAt != nil && !c.expiresAt.After(now)
	st := Status(c.enrolled, c.progress, completed, expired)
	if expired {
		c.progress = 0
	}
	m := map[string]any{"id": c.course.ID, "title": c.course.Title, "summary": c.course.Desc, "description": c.course.Desc, "category": c.course.Category, "level": c.course.Level,
		"duration_minutes": c.course.Minutes, "mandatory": mand, "due_date": dateOrNil(c.due), "enrolled": c.enrolled, "progress": c.progress, "status": st,
		"lessons_count": c.lessons, "lessons_done": c.done, "has_quiz": c.hasQuiz, "certificate_id": nil}
	if c.certID != nil && completed && !expired {
		m["certificate_id"] = *c.certID
	}
	if c.expiresAt != nil && completed {
		m["expires_at"] = c.expiresAt
	}
	return m
}

const cardSelect = `SELECT c.id, c.title, c.description, c.category, c.level, c.status, c.mandatory, c.pass_mark, c.duration_minutes,
	x.id, x.status, coalesce(x.mandatory,false), x.due_date, coalesce(x.progress_pct,0), x.completed_at, x.expires_at, x.best_score, coalesce(x.seconds_spent,0),
	(SELECT count(*) FROM learn_lessons l WHERE l.tenant_id=c.tenant_id AND l.course_id=c.id)::int,
	(SELECT count(*) FROM learn_lesson_progress p JOIN learn_lessons l ON l.tenant_id=p.tenant_id AND l.id=p.lesson_id WHERE p.tenant_id=c.tenant_id AND p.enrolment_id=x.id AND p.status='completed')::int,
	EXISTS (SELECT 1 FROM learn_quizzes z WHERE z.tenant_id=c.tenant_id AND z.course_id=c.id),
	(SELECT k.id FROM learn_certificates k WHERE k.tenant_id=c.tenant_id AND k.enrolment_id=x.id AND k.revoked_at IS NULL ORDER BY k.completion_no DESC LIMIT 1)
	FROM learn_courses c LEFT JOIN learn_enrolments x ON x.tenant_id=c.tenant_id AND x.course_id=c.id AND x.employee_id=$2`

func scanCard(r interface{ Scan(...any) error }) (cardRow, error) {
	var c cardRow
	var best *int16
	var prog int16
	var months any
	_ = months
	var pm int
	var enrolID *uuid.UUID
	if err := r.Scan(&c.course.ID, &c.course.Title, &c.course.Desc, &c.course.Category, &c.course.Level, &c.course.Status, &c.course.Mandatory, &pm, &c.course.Minutes,
		&enrolID, &c.enrolledStatus, &c.mandatory, &c.due, &prog, &c.completedAt, &c.expiresAt, &best, &c.seconds, &c.lessons, &c.done, &c.hasQuiz, &c.certID); err != nil {
		return c, err
	}
	c.course.PassMark = pm
	c.enrolmentID = enrolID
	c.enrolled = enrolID != nil
	c.progress = int(prog)
	if best != nil {
		v := int(*best)
		c.best = &v
	}
	return c, nil
}

// Catalogue handles GET /learning/catalogue?q=&category=&page=&limit= : published courses with my own
// state on each. Courses I must still complete come first. The UI does not paginate, so the default
// limit is 100.
func Catalogue(ctx contractshttp.Context) contractshttp.Response {
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	limit := talent.PageLimit(ctx, pq, 100)
	args := []any{core.TenantID(ctx), emp.ID}
	q := cardSelect + ` WHERE c.tenant_id=$1 AND c.status='published'`
	if v := strings.TrimSpace(ctx.Request().Query("q")); v != "" {
		args = append(args, talent.Like(v))
		q += fmt.Sprintf(` AND (c.title ILIKE $%d ESCAPE '\' OR c.description ILIKE $%d ESCAPE '\')`, len(args), len(args))
	}
	if v := strings.TrimSpace(ctx.Request().Query("category")); v != "" {
		args = append(args, v)
		q += fmt.Sprintf(` AND c.category=$%d`, len(args))
	}
	args = append(args, limit+1, pq.Offset)
	q += fmt.Sprintf(` ORDER BY ((x.mandatory OR c.mandatory) AND NOT coalesce(x.status='completed' AND (x.expires_at IS NULL OR x.expires_at > now()), false) AND x.id IS NOT NULL) DESC,
		(x.id IS NOT NULL AND x.status<>'completed') DESC, c.title, c.id LIMIT $%d OFFSET $%d`, len(args)-1, len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	now := time.Now()
	out := []map[string]any{}
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, c.json(now))
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: limit}
	if len(out) > limit {
		out = out[:limit]
		info.NextCursor = fmt.Sprint(pq.Offset/limit + 2) // next page number
	}
	return core.PageReply(ctx, out, info)
}

// MyLearning handles GET /me/learning: {assigned, in_progress, completed, certificates, stats}.
func MyLearning(ctx contractshttp.Context) contractshttp.Response {
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	rows, err := db.QueryContext(ctx, cardSelect+` WHERE c.tenant_id=$1 AND x.id IS NOT NULL AND c.status IN ('published','archived') ORDER BY x.due_date NULLS LAST, c.title LIMIT 500`, tid, emp.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	now := time.Now()
	assigned, inProg, completed := []map[string]any{}, []map[string]any{}, []map[string]any{}
	mandTotal, mandDone := 0, 0
	for rows.Next() {
		c, err := scanCard(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		m := c.json(now)
		switch m["status"] {
		case "completed":
			completed = append(completed, m)
		case "in_progress":
			inProg = append(inProg, m)
		default: // enrolled, expired (renewal due)
			assigned = append(assigned, m)
		}
		if m["mandatory"] == true && c.course.Status == "published" {
			mandTotal++
			if m["status"] == "completed" {
				mandDone++
			}
		}
	}
	rows.Close()
	certs := []map[string]any{}
	crow, err := db.QueryContext(ctx, `SELECT id, course_id, course_title, code, issued_at, expires_at, (expires_at IS NOT NULL AND expires_at <= now()) FROM learn_certificates
		WHERE tenant_id=$1 AND employee_id=$2 AND revoked_at IS NULL ORDER BY issued_at DESC LIMIT 100`, tid, emp.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for crow.Next() {
		var id, cid uuid.UUID
		var title, code string
		var issued time.Time
		var exp *time.Time
		var expired bool
		if err := crow.Scan(&id, &cid, &title, &code, &issued, &exp, &expired); err != nil {
			crow.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		certs = append(certs, map[string]any{"id": id, "course_id": cid, "course_title": title, "title": title, "code": code, "issued_at": issued, "expires_at": exp, "expired": expired})
	}
	crow.Close()
	var secs, groupSecs float64
	if err := db.QueryRowContext(ctx, `SELECT coalesce((SELECT sum(seconds_spent) FROM learn_enrolments WHERE tenant_id=$1 AND employee_id=$2),0)::float8,
		coalesce((SELECT avg(s) FROM (SELECT sum(x.seconds_spent) AS s FROM learn_enrolments x JOIN employees e ON e.tenant_id=x.tenant_id AND e.id=x.employee_id
		   WHERE x.tenant_id=$1 AND e.department_id IS NOT DISTINCT FROM $3::uuid GROUP BY x.employee_id) g),0)::float8`, tid, emp.ID, emp.DepartmentID).Scan(&secs, &groupSecs); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"assigned": assigned, "in_progress": inProg, "completed": completed, "certificates": certs,
		"stats": map[string]any{"mandatory_done": mandDone, "mandatory_total": mandTotal, "hours": Round1(secs / 3600), "group_average_hours": Round1(groupSecs / 3600)}})
}

// ---------------------------------------------------------------------------------------------
// course detail, enrol
// ---------------------------------------------------------------------------------------------

// GetCourse handles GET /learning/courses/{id}.
func GetCourse(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	row := core.DBFor(ctx).QueryRowContext(ctx, cardSelect+` WHERE c.tenant_id=$1 AND c.id=$3 AND (c.status='published' OR (c.status='archived' AND x.id IS NOT NULL))`, core.TenantID(ctx), emp.ID, id)
	card, err := scanCard(row)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Course"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	sg, err := newSigner(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	lessons, err := loadLessons(ctx, id, card.enrolmentID, sg)
	if err != nil {
		return core.Fail(ctx, err)
	}
	quiz, err := loadQuiz(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	m := card.json(time.Now())
	m["lessons"] = lessons
	m["quiz"] = quiz
	m["passed"] = card.enrolledStatus != nil && *card.enrolledStatus == "completed" && m["status"] == "completed"
	if card.best != nil {
		m["passed"] = *card.best >= card.course.PassMark
	}
	var resume any
	for _, l := range lessons {
		if l["complete"] == false && l["position_seconds"].(int) > 0 {
			resume = map[string]any{"lesson_id": l["id"], "position_seconds": l["position_seconds"]}
			break
		}
	}
	m["resume"] = resume
	return core.OK(ctx, m)
}

// Enrol handles POST /learning/courses/{id}/enrol. Repeating it is harmless (200 with the existing enrolment).
func Enrol(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Course")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	c, err := courseFor(ctx, emp, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if c.Status != "published" {
		return core.Fail(ctx, core.ErrConflict("This course is no longer open for enrolment"))
	}
	e, created, err := ensureEnrolment(ctx, emp, id, "self")
	if err != nil {
		return core.Fail(ctx, err)
	}
	body := map[string]any{"enrolled": true, "enrolment_id": e.ID, "course_id": id, "status": e.Status, "progress": e.Progress}
	if created {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.enrolment.create", ObjectType: "course", ObjectID: id.String(), After: map[string]any{"source": "self"}})
		return core.Created(ctx, body)
	}
	return core.OK(ctx, body)
}

// ---------------------------------------------------------------------------------------------
// lesson progress
// ---------------------------------------------------------------------------------------------

type progressReq struct {
	Status          string `json:"status" validate:"omitempty,oneof=in_progress completed"`
	PositionSeconds *int   `json:"position_seconds" validate:"omitempty,min=0,max=864000"`
	SpentSeconds    int    `json:"spent_seconds" validate:"omitempty,min=0,max=3600"`
	Score           *int   `json:"score" validate:"omitempty,min=0,max=100"`
}

// LessonProgress handles POST /learning/lessons/{id}/progress {status, position_seconds}. The caller
// is enrolled on first use. A completed lesson stays completed. When the last lesson is done and the
// course has no quiz (or the quiz is passed) the course completes and a certificate is issued.
func LessonProgress(ctx contractshttp.Context) contractshttp.Response {
	lid, err := talent.ParamUUID(ctx, "id", "Lesson")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req progressReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if req.Status == "" && req.PositionSeconds == nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "is required"}))
	}
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var course uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT course_id FROM learn_lessons WHERE tenant_id=$1 AND id=$2`, tid, lid).Scan(&course); err != nil {
		if talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrNotFound("Lesson"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := courseFor(ctx, emp, course)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Lesson"))
	}
	if c.Status != "published" {
		return core.Fail(ctx, core.ErrConflict("This course is no longer open"))
	}
	e, _, err := ensureEnrolment(ctx, emp, course, "self")
	if err != nil {
		return core.Fail(ctx, err)
	}
	pos := 0
	if req.PositionSeconds != nil {
		pos = *req.PositionSeconds
	}
	status := req.Status
	if status == "" {
		status = "in_progress"
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO learn_lesson_progress (tenant_id, enrolment_id, lesson_id, status, position_seconds, score, completed_at)
		VALUES ($1,$2,$3,$4,$5,$6, CASE WHEN $4='completed' THEN now() END)
		ON CONFLICT (enrolment_id, lesson_id) DO UPDATE SET
		  status = CASE WHEN learn_lesson_progress.status='completed' THEN 'completed' ELSE EXCLUDED.status END,
		  position_seconds = CASE WHEN $7 THEN EXCLUDED.position_seconds ELSE learn_lesson_progress.position_seconds END,
		  score = coalesce(EXCLUDED.score, learn_lesson_progress.score),
		  completed_at = coalesce(learn_lesson_progress.completed_at, EXCLUDED.completed_at), updated_at = now()`,
		tid, e.ID, lid, status, pos, req.Score, req.PositionSeconds != nil); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if req.SpentSeconds > 0 {
		if _, err := db.ExecContext(ctx, `UPDATE learn_enrolments SET seconds_spent=seconds_spent+$3 WHERE tenant_id=$1 AND id=$2`, tid, e.ID, req.SpentSeconds); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	res, err := recompute(ctx, emp, c, e)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var done bool
	var secs int
	if err := db.QueryRowContext(ctx, `SELECT status='completed', position_seconds FROM learn_lesson_progress WHERE tenant_id=$1 AND enrolment_id=$2 AND lesson_id=$3`, tid, e.ID, lid).Scan(&done, &secs); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	res["lesson_id"], res["complete"], res["position_seconds"] = lid, done, secs
	return core.OK(ctx, res)
}

// recompute refreshes progress and status of an enrolment after lessons or the quiz changed, and
// completes the course when everything is done. The enrolment row must be locked by the caller.
func recompute(ctx contractshttp.Context, emp *talent.Emp, c courseInfo, e enrolment) (map[string]any, error) {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var lessons, done, touched int
	if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2),
		(SELECT count(*) FROM learn_lesson_progress p JOIN learn_lessons l ON l.tenant_id=p.tenant_id AND l.id=p.lesson_id WHERE p.tenant_id=$1 AND p.enrolment_id=$3 AND p.status='completed' AND l.course_id=$2),
		(SELECT count(*) FROM learn_lesson_progress p WHERE p.tenant_id=$1 AND p.enrolment_id=$3)`,
		tid, c.ID, e.ID).Scan(&lessons, &done, &touched); err != nil {
		return nil, core.ErrInternal(err)
	}
	hasQuiz := c.QuizID != nil
	passed := false
	if hasQuiz {
		if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM learn_attempts a JOIN learn_enrolments x ON x.tenant_id=a.tenant_id AND x.id=a.enrolment_id
			WHERE a.tenant_id=$1 AND a.enrolment_id=$2 AND a.passed AND a.created_at >= x.cycle_started_at)`, tid, e.ID).Scan(&passed); err != nil {
			return nil, core.ErrInternal(err)
		}
	}
	pct := CourseProgress(done, lessons, hasQuiz, passed)
	complete := IsComplete(done, lessons, hasQuiz, passed) && (lessons > 0 || hasQuiz)
	res := map[string]any{"progress": pct, "course_id": c.ID, "course_completed": false, "certificate_id": nil}
	if e.Status == "completed" {
		res["status"], res["progress"], res["course_completed"] = "completed", 100, true
		var cid *uuid.UUID
		_ = db.QueryRowContext(ctx, `SELECT id FROM learn_certificates WHERE tenant_id=$1 AND enrolment_id=$2 AND revoked_at IS NULL ORDER BY completion_no DESC LIMIT 1`, tid, e.ID).Scan(&cid)
		if cid != nil {
			res["certificate_id"] = *cid
		}
		return res, nil
	}
	if complete {
		cert, err := completeEnrolment(ctx, emp, c, e)
		if err != nil {
			return nil, err
		}
		res["status"], res["progress"], res["course_completed"], res["certificate_id"] = "completed", 100, true, cert
		return res, nil
	}
	st := "enrolled"
	if touched > 0 || passed || e.Status == "in_progress" {
		st = "in_progress"
	}
	if _, err := db.ExecContext(ctx, `UPDATE learn_enrolments SET progress_pct=$3, status=$4, started_at=coalesce(started_at, CASE WHEN $4='in_progress' THEN now() END), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tid, e.ID, pct, st); err != nil {
		return nil, core.ErrInternal(err)
	}
	res["status"] = st
	return res, nil
}

// completeEnrolment marks the enrolment completed, sets the certificate expiry, issues the certificate
// and emits course.completed (keyed so a retry never duplicates it).
func completeEnrolment(ctx contractshttp.Context, emp *talent.Emp, c courseInfo, e enrolment) (uuid.UUID, error) {
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	now := time.Now().UTC()
	exp := Expiry(now, c.CertMonths)
	if _, err := db.ExecContext(ctx, `UPDATE learn_enrolments SET status='completed', progress_pct=100, completed_at=$3, expires_at=$4, started_at=coalesce(started_at,$3), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tid, e.ID, now, exp); err != nil {
		return uuid.Nil, core.ErrInternal(err)
	}
	var cert uuid.UUID
	for i := 0; i < 5; i++ {
		code, err := NewCode()
		if err != nil {
			return uuid.Nil, core.ErrInternal(err)
		}
		err = db.QueryRowContext(ctx, `INSERT INTO learn_certificates (tenant_id, enrolment_id, completion_no, course_id, employee_id, code, course_title, holder_name, issued_at, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) ON CONFLICT DO NOTHING RETURNING id`, tid, e.ID, e.Completion, c.ID, emp.ID, code, c.Title, emp.Name, now, exp).Scan(&cert)
		if err == nil {
			break
		}
		if !talent.IsNoRows(err) {
			return uuid.Nil, core.ErrInternal(err)
		}
		// conflict: either this completion already has a certificate (use it) or the code collided (retry)
		if err := db.QueryRowContext(ctx, `SELECT id FROM learn_certificates WHERE tenant_id=$1 AND enrolment_id=$2 AND completion_no=$3`, tid, e.ID, e.Completion).Scan(&cert); err == nil {
			break
		}
	}
	if cert == uuid.Nil {
		return uuid.Nil, core.ErrInternal(fmt.Errorf("could not issue certificate"))
	}
	if err := core.Emit(ctx, db, tid, core.DomainEvent{Name: "course.completed", ObjectType: "course", ObjectID: c.ID,
		Payload:        map[string]any{"course_id": c.ID.String(), "employee_id": emp.ID.String()},
		IdempotencyKey: fmt.Sprintf("completed:%s:%d", e.ID, e.Completion)}); err != nil {
		return uuid.Nil, core.ErrInternal(err)
	}
	_ = core.Notify(ctx, emp.UserID, "learning.completed", "Course completed: "+c.Title, "Your certificate is ready.", "/learning/"+c.ID.String())
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "learning.course.complete", ObjectType: "course", ObjectID: c.ID.String(), After: map[string]any{"certificate_id": cert.String()}})
	return cert, nil
}

// ---------------------------------------------------------------------------------------------
// quiz attempt
// ---------------------------------------------------------------------------------------------

type attemptReq struct {
	Answers []struct {
		QuestionID string   `json:"question_id" validate:"required,uuid"`
		OptionIDs  []string `json:"option_ids" validate:"omitempty,max=20,dive,uuid"`
	} `json:"answers" validate:"omitempty,max=200,dive"`
}

// Attempt handles POST /learning/quizzes/{id}/attempt {answers:[{question_id, option_ids[]}]}. Grading
// happens here, on the server, from the stored correct options; the response carries the score and
// whether it passed, never which options were right. A blank submission is a failed attempt that does
// not count toward the cooldown. After max_failures consecutive failed attempts the person waits
// cooldown_minutes. Submitting answers requires all lessons to be completed first.
func Attempt(ctx contractshttp.Context) contractshttp.Response {
	qid, err := talent.ParamUUID(ctx, "id", "Quiz")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req attemptReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, tid := core.DBFor(ctx), core.TenantID(ctx)
	var course uuid.UUID
	var pass, cooldown, maxFail int
	if err := db.QueryRowContext(ctx, `SELECT course_id, pass_mark, cooldown_minutes, max_failures FROM learn_quizzes WHERE tenant_id=$1 AND id=$2`, tid, qid).Scan(&course, &pass, &cooldown, &maxFail); err != nil {
		if talent.IsNoRows(err) {
			return core.Fail(ctx, core.ErrNotFound("Quiz"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	c, err := courseFor(ctx, emp, course)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Quiz"))
	}
	if c.Status != "published" {
		return core.Fail(ctx, core.ErrConflict("This course is no longer open"))
	}
	e, _, err := ensureEnrolment(ctx, emp, course, "self")
	if err != nil {
		return core.Fail(ctx, err)
	}
	// cooldown: leading run of failed, non blank attempts
	arow, err := db.QueryContext(ctx, `SELECT passed, created_at FROM learn_attempts WHERE tenant_id=$1 AND enrolment_id=$2 AND NOT blank ORDER BY created_at DESC, id DESC LIMIT $3`, tid, e.ID, maxFail)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	failures := 0
	var lastFail time.Time
	for arow.Next() {
		var ok bool
		var at time.Time
		if err := arow.Scan(&ok, &at); err != nil {
			arow.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if ok {
			break
		}
		if failures == 0 {
			lastFail = at
		}
		failures++
	}
	arow.Close()
	if until := InCooldown(failures, maxFail, cooldown, lastFail, time.Now()); !until.IsZero() {
		return core.Fail(ctx, core.ErrRateLimited(int(time.Until(until).Seconds())+1))
	}
	// the bank, with the correct options, read server side only
	qs, err := gradeBank(ctx, qid)
	if err != nil {
		return core.Fail(ctx, err)
	}
	subs := make([]Submitted, 0, len(req.Answers))
	for _, a := range req.Answers {
		q, _ := uuid.Parse(a.QuestionID)
		s := Submitted{QuestionID: q}
		for _, o := range a.OptionIDs {
			oid, _ := uuid.Parse(o)
			s.OptionIDs = append(s.OptionIDs, oid)
		}
		subs = append(subs, s)
	}
	score, blank, gerr := Grade(qs, subs)
	if gerr != nil {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"answers": "contains an unknown question or option, or repeats a question"}))
	}
	if !blank {
		var lessons, done int
		if err := db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM learn_lessons WHERE tenant_id=$1 AND course_id=$2),
			(SELECT count(*) FROM learn_lesson_progress p JOIN learn_lessons l ON l.tenant_id=p.tenant_id AND l.id=p.lesson_id WHERE p.tenant_id=$1 AND p.enrolment_id=$3 AND p.status='completed')`, tid, course, e.ID).Scan(&lessons, &done); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if done < lessons {
			return core.Fail(ctx, core.ErrConflict("Complete all the lessons before taking the quiz"))
		}
	}
	passed := !blank && Passed(score, pass)
	stored, _ := json.Marshal(subs)
	if _, err := db.ExecContext(ctx, `INSERT INTO learn_attempts (tenant_id, quiz_id, enrolment_id, employee_id, score, passed, blank, submitted) VALUES ($1,$2,$3,$4,$5,$6,$7,$8::jsonb)`,
		tid, qid, e.ID, emp.ID, score, passed, blank, string(stored)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE learn_enrolments SET best_score=greatest(coalesce(best_score,0),$3), status=CASE WHEN status='enrolled' THEN 'in_progress' ELSE status END,
		started_at=coalesce(started_at, now()), updated_at=now() WHERE tenant_id=$1 AND id=$2`, tid, e.ID, score); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	e.BestScore = nil
	e, err = lockEnrolment(ctx, emp.ID, course)
	if err != nil {
		return core.Fail(ctx, err)
	}
	out := map[string]any{"score": score, "passed": passed, "pass_mark": pass, "certificate_id": nil, "course_completed": false}
	if passed {
		res, err := recompute(ctx, emp, c, e)
		if err != nil {
			return core.Fail(ctx, err)
		}
		out["certificate_id"], out["course_completed"], out["progress"] = res["certificate_id"], res["course_completed"], res["progress"]
	} else if !blank {
		failures++
		left := maxFail - failures
		if left < 0 {
			left = 0
		}
		out["attempts_left"] = left
		if left == 0 && cooldown > 0 {
			out["retry_after_minutes"] = cooldown
		}
	}
	return core.OK(ctx, out)
}

func gradeBank(ctx contractshttp.Context, quiz uuid.UUID) ([]GradeQuestion, error) {
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT q.id, o.id, o.is_correct FROM learn_questions q JOIN learn_options o ON o.tenant_id=q.tenant_id AND o.question_id=q.id
		WHERE q.tenant_id=$1 AND q.quiz_id=$2 ORDER BY q.position, o.position`, core.TenantID(ctx), quiz)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	var out []GradeQuestion
	idx := map[uuid.UUID]int{}
	for rows.Next() {
		var q, o uuid.UUID
		var ok bool
		if err := rows.Scan(&q, &o, &ok); err != nil {
			return nil, core.ErrInternal(err)
		}
		i, seen := idx[q]
		if !seen {
			i = len(out)
			idx[q] = i
			out = append(out, GradeQuestion{ID: q, Options: map[uuid.UUID]bool{}})
		}
		out[i].Options[o] = ok
	}
	return out, rows.Err()
}
