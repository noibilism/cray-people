package surveys

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

type surveyRow struct {
	ID          uuid.UUID
	Title       string
	Description *string
	Kind        string
	Status      string
	Anonymous   bool
	TargetType  string
	TargetIDs   []uuid.UUID
	MinCohort   int
	Invited     int
	LaunchedAt  *time.Time
	ClosesAt    *time.Time
	ClosedAt    *time.Time
	CreatedAt   time.Time
	Responses   int
	Questions   int
}

const surveyCols = `s.id, s.title, s.description, s.kind, s.status, s.anonymous, s.target_type, array_to_string(s.target_ids, ','), s.min_cohort, s.invited_count,
	s.launched_at, s.closes_at, s.closed_at, s.created_at, coalesce(rc.n,0), coalesce(qc.n,0)`

const surveyFrom = ` FROM surveys s
	LEFT JOIN LATERAL (SELECT count(*)::int AS n FROM survey_responses r WHERE r.tenant_id=s.tenant_id AND r.survey_id=s.id) rc ON true
	LEFT JOIN LATERAL (SELECT count(*)::int AS n FROM survey_questions q WHERE q.tenant_id=s.tenant_id AND q.survey_id=s.id) qc ON true`

type scanner interface{ Scan(...any) error }

func scanSurvey(r scanner) (surveyRow, error) {
	var s surveyRow
	var ids string
	if err := r.Scan(&s.ID, &s.Title, &s.Description, &s.Kind, &s.Status, &s.Anonymous, &s.TargetType, &ids, &s.MinCohort, &s.Invited,
		&s.LaunchedAt, &s.ClosesAt, &s.ClosedAt, &s.CreatedAt, &s.Responses, &s.Questions); err != nil {
		return s, err
	}
	for _, p := range strings.Split(ids, ",") {
		if id, err := uuid.Parse(p); err == nil {
			s.TargetIDs = append(s.TargetIDs, id)
		}
	}
	return s, nil
}

func (s surveyRow) json() map[string]any {
	m := map[string]any{
		"id": s.ID, "title": s.Title, "description": s.Description, "kind": s.Kind, "status": s.Status, "anonymous": s.Anonymous,
		"target_type": s.TargetType, "target_ids": nonNil(s.TargetIDs), "min_cohort": s.MinCohort, "invited": s.Invited,
		"responses": s.Responses, "response_rate": ResponseRate(s.Responses, s.Invited), "question_count": s.Questions,
		"launched_at": s.LaunchedAt, "closes_at": s.ClosesAt, "closed_at": s.ClosedAt, "created_at": s.CreatedAt,
	}
	return m
}

func nonNil(ids []uuid.UUID) []uuid.UUID {
	if ids == nil {
		return []uuid.UUID{}
	}
	return ids
}

func loadSurvey(ctx contractshttp.Context, id uuid.UUID, lock bool) (surveyRow, error) {
	q := `SELECT ` + surveyCols + surveyFrom + ` WHERE s.tenant_id=$1 AND s.id=$2`
	if lock {
		// lock the survey row only (not the lateral counts)
		var x uuid.UUID
		if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id FROM surveys WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, core.TenantID(ctx), id).Scan(&x); err != nil {
			if talent.IsNoRows(err) {
				return surveyRow{}, core.ErrNotFound("Survey")
			}
			return surveyRow{}, core.ErrInternal(err)
		}
	}
	s, err := scanSurvey(core.DBFor(ctx).QueryRowContext(ctx, q, core.TenantID(ctx), id))
	if talent.IsNoRows(err) {
		return s, core.ErrNotFound("Survey")
	}
	return s, talent.Internal(err)
}

func loadQuestions(ctx contractshttp.Context, survey uuid.UUID) ([]Question, error) {
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT id, position, kind, prompt, required, scale_min, scale_max, options::text, coalesce(category,'')
		FROM survey_questions WHERE tenant_id=$1 AND survey_id=$2 ORDER BY position`, core.TenantID(ctx), survey)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	defer rows.Close()
	var out []Question
	for rows.Next() {
		var q Question
		var opts string
		if err := rows.Scan(&q.ID, &q.Position, &q.Kind, &q.Prompt, &q.Required, &q.Min, &q.Max, &opts, &q.Category); err != nil {
			return nil, core.ErrInternal(err)
		}
		_ = json.Unmarshal([]byte(opts), &q.Options)
		out = append(out, q)
	}
	return out, rows.Err()
}

func questionJSON(q Question, admin bool) map[string]any {
	m := map[string]any{"id": q.ID, "position": q.Position, "type": q.Kind, "kind": q.Kind, "prompt": q.Prompt, "text": q.Prompt, "required": q.Required,
		"scale_min": q.Min, "scale_max": q.Max}
	opts := make([]map[string]string, 0, len(q.Options))
	for _, o := range q.Options {
		opts = append(opts, map[string]string{"value": o, "label": o})
	}
	m["options"] = opts
	if admin {
		m["category"] = q.Category
	}
	return m
}

// AdminList handles GET /admin/surveys?status=&kind= (newest first, cursor paged).
func AdminList(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	args := []any{core.TenantID(ctx)}
	q := `SELECT ` + surveyCols + surveyFrom + ` WHERE s.tenant_id=$1`
	if v := ctx.Request().Query("status"); v != "" {
		if v != "draft" && v != "live" && v != "closed" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"status": "must be draft, live or closed"}))
		}
		args = append(args, v)
		q += ` AND s.status=$` + strconv.Itoa(len(args))
	}
	if v := ctx.Request().Query("kind"); v != "" {
		if v != "pulse" && v != "engagement" && v != "enps" {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"kind": "must be pulse, engagement or enps"}))
		}
		args = append(args, v)
		q += ` AND s.kind=$` + strconv.Itoa(len(args))
	}
	if len(pq.Cursor) != 0 {
		if len(pq.Cursor) != 2 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		args = append(args, ts, id)
		q += fmt.Sprintf(` AND (s.created_at, s.id) < ($%d,$%d)`, len(args)-1, len(args))
	}
	args = append(args, pq.Limit+1)
	q += ` ORDER BY s.created_at DESC, s.id DESC LIMIT $` + strconv.Itoa(len(args))
	rows, err := core.DBFor(ctx).QueryContext(ctx, q, args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	var list []surveyRow
	for rows.Next() {
		s, err := scanSurvey(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		list = append(list, s)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(list) > pq.Limit {
		list = list[:pq.Limit]
		last := list[len(list)-1]
		info.NextCursor = core.EncodeCursor(last.CreatedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	out := make([]map[string]any, 0, len(list))
	for _, s := range list {
		out = append(out, s.json())
	}
	return core.PageReply(ctx, out, info)
}

type questionReq struct {
	Text     string   `json:"text" validate:"omitempty,max=500"`
	Prompt   string   `json:"prompt" validate:"omitempty,max=500"`
	Type     string   `json:"type" validate:"required,oneof=scale enps text choice"`
	Required *bool    `json:"required"`
	ScaleMin *int     `json:"scale_min" validate:"omitempty,min=0,max=1"`
	ScaleMax *int     `json:"scale_max" validate:"omitempty,min=3,max=10"`
	Options  []string `json:"options" validate:"omitempty,max=10,dive,notblank,max=100"`
	Category string   `json:"category" validate:"omitempty,max=60"`
}

type surveyReq struct {
	Title       string        `json:"title" validate:"required,notblank,min=3,max=200"`
	Description *string       `json:"description" validate:"omitempty,max=2000"`
	Kind        string        `json:"kind" validate:"omitempty,oneof=pulse engagement enps"`
	Anonymous   bool          `json:"anonymous"`
	TargetType  string        `json:"target_type" validate:"omitempty,oneof=all entity department"`
	TargetIDs   []string      `json:"target_ids" validate:"omitempty,max=50,dive,uuid"`
	ClosesAt    *string       `json:"closes_at" validate:"omitempty,datetime=2006-01-02T15:04:05Z07:00"`
	MinCohort   int           `json:"min_cohort" validate:"omitempty,min=5,max=50"`
	Questions   []questionReq `json:"questions" validate:"required,min=1,max=60,dive"`
}

// buildQuestions turns the request into validated Question values with defaults applied.
func buildQuestions(in []questionReq) ([]Question, error) {
	out := make([]Question, 0, len(in))
	for i, q := range in {
		text := strings.TrimSpace(q.Text)
		if text == "" {
			text = strings.TrimSpace(q.Prompt)
		}
		field := fmt.Sprintf("questions[%d]", i)
		if text == "" {
			return nil, core.ErrValidation(map[string]string{field + ".text": "is required"})
		}
		v := Question{Position: i + 1, Kind: q.Type, Prompt: text, Required: q.Type != "text", Min: 1, Max: 5, Category: strings.TrimSpace(q.Category)}
		if q.Required != nil {
			v.Required = *q.Required
		}
		switch q.Type {
		case "enps":
			v.Min, v.Max = 0, 10
		case "scale":
			if q.ScaleMin != nil {
				v.Min = *q.ScaleMin
			}
			if q.ScaleMax != nil {
				v.Max = *q.ScaleMax
			}
			if v.Max <= v.Min {
				return nil, core.ErrValidation(map[string]string{field + ".scale_max": "must be greater than scale_min"})
			}
		case "choice":
			if len(q.Options) < 2 {
				return nil, core.ErrValidation(map[string]string{field + ".options": "a choice question needs at least two options"})
			}
			seen := map[string]bool{}
			for _, o := range q.Options {
				o = strings.TrimSpace(o)
				if seen[o] {
					return nil, core.ErrValidation(map[string]string{field + ".options": "options must be unique"})
				}
				seen[o] = true
				v.Options = append(v.Options, o)
			}
			v.Min, v.Max = 0, 1
		case "text":
			v.Min, v.Max = 0, 1
		}
		out = append(out, v)
	}
	return out, nil
}

// checkTargets verifies that target ids exist in this tenant (entities or departments).
func checkTargets(ctx contractshttp.Context, typ string, ids []string) ([]uuid.UUID, error) {
	if typ == "" || typ == "all" {
		if len(ids) > 0 {
			return nil, core.ErrValidation(map[string]string{"target_ids": "must be empty when everyone is targeted"})
		}
		return nil, nil
	}
	if len(ids) == 0 {
		return nil, core.ErrValidation(map[string]string{"target_ids": "choose at least one " + typ})
	}
	parsed := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		id, err := uuid.Parse(s)
		if err != nil {
			return nil, core.ErrValidation(map[string]string{"target_ids": "must be valid ids"})
		}
		parsed = append(parsed, id)
	}
	table := "entities"
	if typ == "department" {
		table = "departments" // static identifier chosen above, never from input
	}
	var n int
	if err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE tenant_id=$1 AND id = ANY($2::uuid[])`, core.TenantID(ctx), uuidArray(parsed)).Scan(&n); err != nil {
		return nil, core.ErrInternal(err)
	}
	if n != len(uniqueIDs(parsed)) {
		return nil, core.ErrValidation(map[string]string{"target_ids": "contains an unknown " + typ})
	}
	return uniqueIDs(parsed), nil
}

func uniqueIDs(in []uuid.UUID) []uuid.UUID {
	seen := map[uuid.UUID]bool{}
	var out []uuid.UUID
	for _, id := range in {
		if !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	return out
}

// uuidArray renders ids as a Postgres array literal (UUIDs contain only hex digits and dashes).
func uuidArray(ids []uuid.UUID) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = id.String()
	}
	return "{" + strings.Join(parts, ",") + "}"
}

func insertQuestions(ctx contractshttp.Context, survey uuid.UUID, qs []Question) error {
	for _, q := range qs {
		opts, _ := json.Marshal(nonNilStrings(q.Options))
		var cat any
		if q.Category != "" {
			cat = q.Category
		}
		if _, err := core.DBFor(ctx).ExecContext(ctx, `INSERT INTO survey_questions (tenant_id, survey_id, position, kind, prompt, required, scale_min, scale_max, options, category)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::jsonb,$10)`, core.TenantID(ctx), survey, q.Position, q.Kind, q.Prompt, q.Required, q.Min, q.Max, string(opts), cat); err != nil {
			return core.ErrInternal(err)
		}
	}
	return nil
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// AdminCreate handles POST /admin/surveys. Surveys start as drafts.
func AdminCreate(ctx contractshttp.Context) contractshttp.Response {
	var req surveyReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	qs, err := buildQuestions(req.Questions)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.TargetType == "" {
		req.TargetType = "all"
	}
	targets, err := checkTargets(ctx, req.TargetType, req.TargetIDs)
	if err != nil {
		return core.Fail(ctx, err)
	}
	kind := req.Kind
	if kind == "" {
		kind = "pulse"
	}
	if req.MinCohort == 0 {
		req.MinCohort = MinCohort
	}
	var closes any
	if req.ClosesAt != nil {
		t, _ := time.Parse(time.RFC3339, *req.ClosesAt)
		if !t.After(time.Now()) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"closes_at": "must be in the future"}))
		}
		closes = t
	}
	p := core.PrincipalFrom(ctx)
	var id uuid.UUID
	if err := core.DBFor(ctx).QueryRowContext(ctx, `INSERT INTO surveys (tenant_id, title, description, kind, anonymous, target_type, target_ids, min_cohort, closes_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::uuid[],$8,$9,$10) RETURNING id`,
		p.TenantID, strings.TrimSpace(req.Title), req.Description, kind, req.Anonymous, req.TargetType, uuidArray(targets), req.MinCohort, closes, p.UserID).Scan(&id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if err := insertQuestions(ctx, id, qs); err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "surveys.survey.create", ObjectType: "survey", ObjectID: id.String(),
		After: map[string]any{"title": s.Title, "anonymous": s.Anonymous, "kind": s.Kind, "questions": len(qs)}})
	return core.Created(ctx, s.json())
}

// AdminGet handles GET /admin/surveys/{id}: the definition with its questions (no responses).
func AdminGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	qs, err := loadQuestions(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	m := s.json()
	list := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		list = append(list, questionJSON(q, true))
	}
	m["questions"] = list
	return core.OK(ctx, m)
}

type surveyPatch struct {
	Title       *string        `json:"title" validate:"omitempty,notblank,min=3,max=200"`
	Description *string        `json:"description" validate:"omitempty,max=2000"`
	Kind        *string        `json:"kind" validate:"omitempty,oneof=pulse engagement enps"`
	Anonymous   *bool          `json:"anonymous"`
	TargetType  *string        `json:"target_type" validate:"omitempty,oneof=all entity department"`
	TargetIDs   *[]string      `json:"target_ids" validate:"omitempty,max=50,dive,uuid"`
	ClosesAt    *string        `json:"closes_at" validate:"omitempty,datetime=2006-01-02T15:04:05Z07:00"`
	MinCohort   *int           `json:"min_cohort" validate:"omitempty,min=5,max=50"`
	Questions   *[]questionReq `json:"questions" validate:"omitempty,min=1,max=60,dive"`
}

// AdminPatch handles PATCH /admin/surveys/{id}. Only drafts can be edited; a title or description
// can be fixed on a live survey, nothing else.
func AdminPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req surveyPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := loadSurvey(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	structural := req.Anonymous != nil || req.Kind != nil || req.TargetType != nil || req.TargetIDs != nil || req.ClosesAt != nil || req.MinCohort != nil || req.Questions != nil
	if cur.Status == "closed" || (structural && !CanEdit(cur.Status)) {
		return core.Fail(ctx, core.ErrConflict("Only a draft survey can be changed; a launched survey allows title and description edits only"))
	}
	typ := cur.TargetType
	if req.TargetType != nil {
		typ = *req.TargetType
	}
	var tids []string
	if req.TargetIDs != nil {
		tids = *req.TargetIDs
	} else if req.TargetType == nil {
		for _, t := range cur.TargetIDs {
			tids = append(tids, t.String())
		}
	}
	targets := cur.TargetIDs
	if structural {
		if targets, err = checkTargets(ctx, typ, tids); err != nil {
			return core.Fail(ctx, err)
		}
	}
	var closes any
	if req.ClosesAt != nil {
		t, _ := time.Parse(time.RFC3339, *req.ClosesAt)
		if !t.After(time.Now()) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"closes_at": "must be in the future"}))
		}
		closes = t
	}
	var qs []Question
	if req.Questions != nil {
		if qs, err = buildQuestions(*req.Questions); err != nil {
			return core.Fail(ctx, err)
		}
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE surveys SET title=coalesce($3,title), description=coalesce($4,description), kind=coalesce($5,kind), anonymous=coalesce($6,anonymous),
		target_type=$7, target_ids=$8::uuid[], min_cohort=coalesce($9,min_cohort), closes_at=coalesce($10,closes_at), updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		core.TenantID(ctx), id, trimPtr(req.Title), req.Description, req.Kind, req.Anonymous, typ, uuidArray(targets), req.MinCohort, closes); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if qs != nil {
		if _, err := core.DBFor(ctx).ExecContext(ctx, `DELETE FROM survey_questions WHERE tenant_id=$1 AND survey_id=$2`, core.TenantID(ctx), id); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if err := insertQuestions(ctx, id, qs); err != nil {
			return core.Fail(ctx, err)
		}
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "surveys.survey.update", ObjectType: "survey", ObjectID: id.String(), After: map[string]any{"title": s.Title, "status": s.Status}})
	return core.OK(ctx, s.json())
}

func trimPtr(s *string) *string {
	if s == nil {
		return nil
	}
	t := strings.TrimSpace(*s)
	return &t
}

// audience returns the SQL predicate (and args from $2) selecting the employees a survey targets.
func audienceSQL(s surveyRow) (string, []any) {
	switch s.TargetType {
	case "entity":
		return `e.entity_id = ANY($2::uuid[])`, []any{uuidArray(s.TargetIDs)}
	case "department":
		return `e.department_id IN (SELECT department_subtree(t) FROM unnest($2::uuid[]) AS t)`, []any{uuidArray(s.TargetIDs)}
	}
	return `TRUE`, nil
}

// AdminLaunch handles POST /admin/surveys/{id}/launch: draft to live. The audience size is frozen as
// the invited count and employees with a login are notified.
func AdminLaunch(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !CanLaunch(s.Status) {
		return core.Fail(ctx, core.ErrConflict("Only a draft survey can be launched"))
	}
	if s.Questions == 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"questions": "add at least one question before launching"}))
	}
	if s.ClosesAt != nil && !s.ClosesAt.After(time.Now()) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"closes_at": "is in the past"}))
	}
	pred, aargs := audienceSQL(s)
	db := core.DBFor(ctx)
	var invited int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM employees e WHERE e.tenant_id=$1 AND e.status IN ('active','on_leave','notice') AND `+pred, append([]any{core.TenantID(ctx)}, aargs...)...).Scan(&invited); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if invited < s.MinCohort {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"target_ids": fmt.Sprintf("the audience has %d people; at least %d are needed so results can be shown", invited, s.MinCohort)}))
	}
	if _, err := db.ExecContext(ctx, `UPDATE surveys SET status='live', launched_at=now(), invited_count=$3, updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id, invited); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows, err := db.QueryContext(ctx, `SELECT e.user_id FROM employees e WHERE e.tenant_id=$1 AND e.user_id IS NOT NULL AND e.status IN ('active','on_leave','notice') AND `+pred+` LIMIT 5000`, append([]any{core.TenantID(ctx)}, aargs...)...)
	if err == nil {
		var users []uuid.UUID
		for rows.Next() {
			var u uuid.UUID
			if rows.Scan(&u) == nil {
				users = append(users, u)
			}
		}
		rows.Close()
		for _, u := range users {
			_ = core.Notify(ctx, u, "survey.launched", "New survey: "+s.Title, "Your voice matters. It takes a few minutes.", "/surveys/"+id.String())
		}
	}
	out, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "surveys.survey.launch", ObjectType: "survey", ObjectID: id.String(), After: map[string]any{"invited": invited, "anonymous": s.Anonymous}})
	return core.OK(ctx, out.json())
}

// AdminClose handles POST /admin/surveys/{id}/close: live to closed.
func AdminClose(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !CanClose(s.Status) {
		return core.Fail(ctx, core.ErrConflict("Only a live survey can be closed"))
	}
	if _, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE surveys SET status='closed', closed_at=now(), updated_at=now() WHERE tenant_id=$1 AND id=$2`, core.TenantID(ctx), id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	out, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "surveys.survey.close", ObjectType: "survey", ObjectID: id.String(), After: map[string]any{"responses": out.Responses}})
	return core.OK(ctx, out.json())
}
