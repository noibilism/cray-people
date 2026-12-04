package surveys

import (
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// marker is the one way participation marker: a keyed HMAC of (tenant, survey, employee). It is stored
// only in survey_participation, never next to an answer, and cannot be reversed without the tenant key.
func marker(tenant, survey, employee uuid.UUID) string {
	return core.Svc().Crypto.BlindIndex(tenant, "surveys.participation."+survey.String(), employee.String())
}

func isUnique(err error) bool { return core.IsUniqueViolation(err) }

// audienceOK checks the survey is live, in date and targets this employee.
// A survey that targets a department also reaches everyone in its sub departments.
func audienceOK(ctx contractshttp.Context, s surveyRow, e *talent.Emp) bool {
	if Targeted(s.TargetType, s.TargetIDs, e.EntityID, e.DepartmentID) {
		return true
	}
	if s.TargetType == "department" && e.DepartmentID != nil {
		anc, err := core.DeptAncestorIDs(ctx, core.DBFor(ctx), *e.DepartmentID)
		if err != nil {
			return false
		}
		for _, a := range anc {
			if Targeted(s.TargetType, s.TargetIDs, e.EntityID, &a) {
				return true
			}
		}
	}
	return false
}

func participated(ctx contractshttp.Context, survey, employee uuid.UUID) (bool, error) {
	var n int
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT count(*) FROM survey_participation WHERE tenant_id=$1 AND survey_id=$2 AND marker=$3`,
		core.TenantID(ctx), survey, marker(core.TenantID(ctx), survey, employee)).Scan(&n)
	return n > 0, err
}

// MyList handles GET /me/surveys: live surveys that target me, with whether I have already answered.
func MyList(ctx contractshttp.Context) contractshttp.Response {
	e, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	rows, err := core.DBFor(ctx).QueryContext(ctx, `SELECT `+surveyCols+surveyFrom+` WHERE s.tenant_id=$1 AND s.status='live' AND (s.closes_at IS NULL OR s.closes_at > now())
		AND (s.target_type='all' OR (s.target_type='entity' AND $2 = ANY(s.target_ids)) OR (s.target_type='department' AND $3::uuid IS NOT NULL AND s.target_ids && ARRAY(SELECT department_ancestors($3::uuid))))
		ORDER BY s.launched_at DESC, s.id DESC LIMIT 100`, core.TenantID(ctx), e.EntityID, e.DepartmentID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var list []surveyRow
	for rows.Next() {
		s, err := scanSurvey(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		list = append(list, s)
	}
	rows.Close()
	out := make([]map[string]any, 0, len(list))
	if len(list) > 0 {
		ids := make([]uuid.UUID, len(list))
		markers := make([]string, len(list))
		for i, s := range list {
			ids[i] = s.ID
			markers[i] = marker(core.TenantID(ctx), s.ID, e.ID)
		}
		done := map[uuid.UUID]bool{}
		prow, err := core.DBFor(ctx).QueryContext(ctx, `SELECT p.survey_id FROM survey_participation p JOIN unnest($2::uuid[], $3::text[]) AS t(sid, m) ON t.sid=p.survey_id AND t.m=p.marker WHERE p.tenant_id=$1`,
			core.TenantID(ctx), uuidArray(ids), "{"+strings.Join(markers, ",")+"}")
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		for prow.Next() {
			var id uuid.UUID
			if prow.Scan(&id) == nil {
				done[id] = true
			}
		}
		prow.Close()
		for _, s := range list {
			m := s.json()
			// employees do not see response counts of a running survey
			delete(m, "responses")
			delete(m, "response_rate")
			m["answered"] = done[s.ID]
			out = append(out, m)
		}
	}
	return core.OK(ctx, out)
}

// MyGet handles GET /surveys/{id}: the questions of a live survey that targets me.
func MyGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	e, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if s.Status != "live" || !audienceOK(ctx, s, e) {
		return core.Fail(ctx, core.ErrNotFound("Survey"))
	}
	qs, err := loadQuestions(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	done, err := participated(ctx, id, e.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	list := make([]map[string]any, 0, len(qs))
	for _, q := range qs {
		list = append(list, questionJSON(q, false))
	}
	m := s.json()
	delete(m, "responses")
	delete(m, "response_rate")
	m["questions"] = list
	m["answered"] = done
	return core.OK(ctx, m)
}

type respondReq struct {
	Answers []RawAnswer `json:"answers" validate:"required,min=1,max=60,dive"`
}

// Respond handles POST /surveys/{id}/respond. In one transaction it claims the participation marker
// (a second response hits the primary key and gets 409), then stores the response. For anonymous
// surveys the response carries no employee id; the only link between a person and the survey is the
// one way marker. The cohort attributes (entity, department) are snapshotted for breakdowns.
func Respond(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Survey")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req respondReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	e, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	s, err := loadSurvey(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !audienceOK(ctx, s, e) {
		return core.Fail(ctx, core.ErrNotFound("Survey"))
	}
	if s.Status == "draft" {
		return core.Fail(ctx, core.ErrNotFound("Survey"))
	}
	if s.Status != "live" || (s.ClosesAt != nil && !s.ClosesAt.After(nowFn())) {
		return core.Fail(ctx, core.ErrConflict("This survey is not open"))
	}
	qs, err := loadQuestions(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	answers, verrs := ParseAnswers(qs, req.Answers)
	if len(verrs) > 0 {
		return core.Fail(ctx, core.ErrValidation(verrs))
	}
	db := core.DBFor(ctx)
	tenant := core.TenantID(ctx)
	if _, err := db.ExecContext(ctx, `INSERT INTO survey_participation (tenant_id, survey_id, marker) VALUES ($1,$2,$3)`, tenant, id, marker(tenant, id, e.ID)); err != nil {
		if isUnique(err) {
			return core.Fail(ctx, core.ErrConflict("You have already responded to this survey"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	var respondent any
	if !s.Anonymous {
		respondent = e.ID
	}
	var rid uuid.UUID
	if err := db.QueryRowContext(ctx, `INSERT INTO survey_responses (tenant_id, survey_id, respondent_employee_id, entity_id, department_id) VALUES ($1,$2,$3,$4,$5) RETURNING id`,
		tenant, id, respondent, e.EntityID, e.DepartmentID).Scan(&rid); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, a := range answers {
		if _, err := db.ExecContext(ctx, `INSERT INTO survey_answers (tenant_id, response_id, question_id, value_num, value_text) VALUES ($1,$2,$3,$4,$5)`,
			tenant, rid, a.QuestionID, a.Num, a.Text); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	// The audit record names the survey and the actor but never the answers, and for anonymous surveys
	// it is not written at all so that audit timing cannot be matched to a response.
	if !s.Anonymous {
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "surveys.response.submit", ObjectType: "survey", ObjectID: id.String()})
	}
	return core.Created(ctx, map[string]any{"submitted": true, "survey_id": id, "anonymous": s.Anonymous})
}
