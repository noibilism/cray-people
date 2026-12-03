package learning

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"crayhr/app/core"
)

// Seed loads about 40 courses with lessons and quizzes, then three years of enrolments and completions
// for every employee. Mandatory courses (AML/CFT, data protection, information security, PCI DSS and
// others) give about 82 percent valid compliance: completions are spread over three years, a share has
// lapsed (certificates expire after 12 or 24 months), and the demo personas have not completed any
// mandatory course (not started or in progress). The first option of every seeded quiz question is the
// correct one. Everything is derived from hashes of employee number and course, so it is deterministic,
// and runs as a handful of set-based statements. A tenant that already has the first course is skipped.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	var exists bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM learn_courses WHERE tenant_id=$1 AND title=$2)`, sc.TenantID, seedCourses[0].title).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}
	var emps int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees WHERE tenant_id=$1`, sc.TenantID).Scan(&emps); err != nil {
		return err
	}
	for i, c := range seedCourses {
		if err := seedCourse1(ctx, db, sc, i, c); err != nil {
			return fmt.Errorf("seed course %q: %w", c.title, err)
		}
	}
	if emps == 0 {
		return nil
	}
	demo := make([]string, 0, len(sc.Users))
	for _, u := range sc.Users {
		demo = append(demo, u.String())
	}
	return seedEnrolments(ctx, db, sc.TenantID, "{"+joinStr(demo)+"}")
}

func joinStr(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ","
		}
		out += v
	}
	return out
}

func seedCourse1(ctx context.Context, db core.DBTX, sc core.SeedCtx, i int, c seedCourse) error {
	var months any
	if c.months > 0 {
		months = c.months
	}
	var cid uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO learn_courses (tenant_id, title, description, category, level, status, mandatory, pass_mark, certificate_months, duration_minutes, published_at, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,'published',$6,70,$7,$8, '2023-02-01'::timestamptz + $9 * interval '17 days', '2023-02-01'::timestamptz + $9 * interval '17 days', '2023-02-01'::timestamptz + $9 * interval '17 days')
		RETURNING id`, sc.TenantID, c.title, c.summary, c.category, c.level, c.mandatory, months, c.minutes, i).Scan(&cid); err != nil {
		return err
	}
	for p, l := range c.lessons {
		if _, err := db.ExecContext(ctx, `INSERT INTO learn_lessons (tenant_id, course_id, position, title, kind, body, duration_minutes) VALUES ($1,$2,$3,$4,'text',$5,$6)`,
			sc.TenantID, cid, p+1, l, lessonBody(c, l, p), maxInt(5, c.minutes/len(c.lessons))); err != nil {
			return err
		}
	}
	var qid uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO learn_quizzes (tenant_id, course_id, title, pass_mark) VALUES ($1,$2,'Quiz',70) RETURNING id`, sc.TenantID, cid).Scan(&qid); err != nil {
		return err
	}
	qs := c.qs
	if len(qs) < 3 {
		qs = append(append([]seedQuestion{}, qs...), generic(c.title, c.category)...)[:max(3, len(qs))]
	}
	for p, q := range qs {
		var qrow uuid.UUID
		if err := db.QueryRowContext(ctx, `INSERT INTO learn_questions (tenant_id, quiz_id, position, prompt, multiple) VALUES ($1,$2,$3,$4,false) RETURNING id`, sc.TenantID, qid, p+1, q.prompt).Scan(&qrow); err != nil {
			return err
		}
		if _, err := db.ExecContext(ctx, `INSERT INTO learn_options (tenant_id, question_id, position, label, is_correct)
			SELECT $1, $2, o.n, o.label, o.n = 1 FROM unnest($3::text[]) WITH ORDINALITY AS o(label, n)`, sc.TenantID, qrow, pgText(q.opts[:])); err != nil {
			return err
		}
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// pgText renders strings as a Postgres text[] literal.
func pgText(in []string) string {
	out := "{"
	for i, s := range in {
		if i > 0 {
			out += ","
		}
		q := ""
		for _, r := range s {
			if r == '"' || r == '\\' {
				q += "\\"
			}
			q += string(r)
		}
		out += `"` + q + `"`
	}
	return out + "}"
}

// seedEnrolments builds one plan row per (employee, course) wanted and turns the plan into
// assignments, enrolments, lesson progress, attempts and certificates.
func seedEnrolments(ctx context.Context, db core.DBTX, tenant uuid.UUID, demoUsers string) error {
	steps := []struct {
		name string
		sql  string
		args []any
	}{
		{"plan", `CREATE TEMP TABLE seed_plan ON COMMIT DROP AS
SELECT e.id AS emp, e.entity_id, e.start_date, e.first_name || ' ' || e.last_name AS holder, c.id AS course, c.title, c.mandatory, c.certificate_months AS months, c.duration_minutes AS mins,
  (SELECT count(*)::int FROM learn_lessons l WHERE l.tenant_id=c.tenant_id AND l.course_id=c.id) AS lessons,
  abs(hashtext(e.employee_number || ':' || c.title)) AS h,
  coalesce(e.user_id = ANY($2::uuid[]), false) AS demo,
  NULL::text AS state, NULL::timestamptz AS completed_at, NULL::int AS done
FROM employees e CROSS JOIN learn_courses c
WHERE e.tenant_id=$1 AND c.tenant_id=$1 AND e.status IN ('active','on_leave','notice')
  AND (c.mandatory OR abs(hashtext(e.employee_number || ':' || c.title)) % 100 < 10)`, []any{tenant, demoUsers}},
		{"state", `UPDATE seed_plan SET state = CASE
  WHEN mandatory AND demo THEN CASE WHEN h % 10 < 6 THEN 'new' ELSE 'progress' END
  WHEN mandatory AND start_date > current_date - 21 THEN CASE WHEN h % 2 = 0 THEN 'new' ELSE 'progress' END
  WHEN mandatory THEN CASE WHEN h % 1000 < 815 THEN 'valid' WHEN h % 1000 < 880 THEN 'expired' WHEN h % 1000 < 940 THEN 'progress' ELSE 'new' END
  ELSE CASE WHEN (h / 100) % 100 < 60 THEN 'valid' WHEN (h / 100) % 100 < 85 THEN 'progress' ELSE 'new' END END`, nil},
		{"dates", `UPDATE seed_plan SET completed_at = greatest(
  CASE
    WHEN state = 'valid' AND mandatory THEN now() - (5 + (h / 1000) % greatest(months * 30 - 15, 1)) * interval '1 day'
    WHEN state = 'expired' THEN now() - (months * 30 + 15 + (h / 1000) % greatest(1095 - months * 30 - 15, 1)) * interval '1 day'
    ELSE now() - (3 + (h / 1000) % 1090) * interval '1 day' END,
  start_date::timestamptz + (3 + h % 20) * interval '1 day')
WHERE state IN ('valid','expired')`, nil},
		{"done", `UPDATE seed_plan SET done = CASE WHEN state IN ('valid','expired') THEN lessons WHEN state = 'progress' THEN least(lessons, 1 + (h / 11) % greatest(lessons, 1)) ELSE 0 END`, nil},
		{"assignments", `INSERT INTO learn_assignments (tenant_id, course_id, target_type, target_id, target_name, due_date, mandatory, status, audience, enrolled, created_at, finished_at)
SELECT $1, c.id, 'entity', en.id, en.name, NULL, true, 'done',
  (SELECT count(*) FROM seed_plan p WHERE p.course=c.id AND p.entity_id=en.id), (SELECT count(*) FROM seed_plan p WHERE p.course=c.id AND p.entity_id=en.id), c.created_at, c.created_at
FROM learn_courses c CROSS JOIN entities en WHERE c.tenant_id=$1 AND c.mandatory AND en.tenant_id=$1
  AND EXISTS (SELECT 1 FROM seed_plan p WHERE p.course=c.id AND p.entity_id=en.id)`, []any{tenant}},
		{"enrolments", `INSERT INTO learn_enrolments (tenant_id, course_id, employee_id, assignment_id, source, mandatory, due_date, status, progress_pct, completion_no, enrolled_at, cycle_started_at, started_at,
  completed_at, expires_at, best_score, seconds_spent, updated_at)
SELECT $1, p.course, p.emp, a.id, CASE WHEN p.mandatory THEN 'assigned' ELSE 'self' END, p.mandatory,
  CASE WHEN NOT p.mandatory THEN NULL
       WHEN p.state = 'valid' THEN p.completed_at::date
       WHEN p.state = 'expired' THEN (p.completed_at + p.months * interval '1 month')::date
       WHEN p.demo THEN current_date + 14 + p.h % 30
       ELSE current_date + (p.h % 80) - 25 END,
  CASE p.state WHEN 'new' THEN 'enrolled' WHEN 'progress' THEN 'in_progress' ELSE 'completed' END,
  CASE p.state WHEN 'new' THEN 0 WHEN 'progress' THEN round(p.done * 100.0 / (p.lessons + 1))::int ELSE 100 END, 0,
  CASE WHEN p.completed_at IS NOT NULL THEN greatest(p.start_date::timestamptz, p.completed_at - (2 + p.h % 20) * interval '1 day')
       ELSE least(now(), greatest(p.start_date::timestamptz + interval '1 day', now() - ((p.h / 7) % 100 + 5) * interval '1 day')) END,
  CASE WHEN p.completed_at IS NOT NULL THEN greatest(p.start_date::timestamptz, p.completed_at - (2 + p.h % 20) * interval '1 day')
       ELSE least(now(), greatest(p.start_date::timestamptz + interval '1 day', now() - ((p.h / 7) % 100 + 5) * interval '1 day')) END,
  CASE WHEN p.state = 'new' THEN NULL WHEN p.completed_at IS NOT NULL THEN greatest(p.start_date::timestamptz, p.completed_at - (1 + p.h % 15) * interval '1 day')
       ELSE least(now(), greatest(p.start_date::timestamptz + interval '2 days', now() - ((p.h / 7) % 90) * interval '1 day')) END,
  p.completed_at, CASE WHEN p.completed_at IS NOT NULL AND p.months IS NOT NULL THEN p.completed_at + p.months * interval '1 month' END,
  CASE WHEN p.completed_at IS NOT NULL THEN 80 + (p.h % 5) * 5 END,
  CASE p.state WHEN 'new' THEN 0 WHEN 'progress' THEN (p.mins * 60 * p.done / greatest(p.lessons, 1))::int ELSE (p.mins * 60 * (80 + p.h % 40) / 100)::int END,
  coalesce(p.completed_at, now())
FROM seed_plan p LEFT JOIN learn_assignments a ON a.tenant_id=$1 AND a.course_id=p.course AND a.target_id=p.entity_id AND a.target_type='entity'`, []any{tenant}},
		{"progress", `INSERT INTO learn_lesson_progress (tenant_id, enrolment_id, lesson_id, status, position_seconds, completed_at, updated_at)
SELECT $1, x.id, l.id, 'completed', 0, coalesce(p.completed_at, now() - (p.h % 40) * interval '1 day') - (l.position) * interval '10 minutes', coalesce(p.completed_at, now())
FROM seed_plan p JOIN learn_enrolments x ON x.tenant_id=$1 AND x.course_id=p.course AND x.employee_id=p.emp
JOIN learn_lessons l ON l.tenant_id=$1 AND l.course_id=p.course AND l.position <= p.done`, []any{tenant}},
		{"attempts", `INSERT INTO learn_attempts (tenant_id, quiz_id, enrolment_id, employee_id, score, passed, blank, submitted, created_at)
SELECT $1, z.id, x.id, p.emp, s.score, s.passed, false, '[]'::jsonb, s.at
FROM seed_plan p JOIN learn_enrolments x ON x.tenant_id=$1 AND x.course_id=p.course AND x.employee_id=p.emp
JOIN learn_quizzes z ON z.tenant_id=$1 AND z.course_id=p.course
CROSS JOIN LATERAL (VALUES (x.best_score::int, true, p.completed_at - interval '1 hour'), (40 + (p.h % 3) * 10, false, p.completed_at - interval '2 days')) AS s(score, passed, at)
WHERE p.completed_at IS NOT NULL AND (s.passed OR p.h % 4 = 0)`, []any{tenant}},
		{"certificates", `INSERT INTO learn_certificates (tenant_id, enrolment_id, completion_no, course_id, employee_id, code, course_title, holder_name, issued_at, expires_at)
SELECT $1, x.id, 0, p.course, p.emp,
  'CP-' || substr(c.code, 1, 4) || '-' || substr(c.code, 5, 4) || '-' || substr(c.code, 9, 4), p.title, p.holder, p.completed_at, x.expires_at
FROM seed_plan p JOIN learn_enrolments x ON x.tenant_id=$1 AND x.course_id=p.course AND x.employee_id=p.emp
CROSS JOIN LATERAL (SELECT translate(upper(substr(md5(x.id::text || 'cert'), 1, 12)), '01', 'GH') AS code) c
WHERE p.completed_at IS NOT NULL`, []any{tenant}},
	}
	for _, s := range steps {
		if _, err := db.ExecContext(ctx, s.sql, s.args...); err != nil {
			return fmt.Errorf("seed %s: %w", s.name, err)
		}
	}
	return nil
}
