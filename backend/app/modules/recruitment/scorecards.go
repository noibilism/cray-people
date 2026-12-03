package recruitment

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type ratingIn struct {
	Criterion string `json:"criterion" validate:"required,max=60"`
	Score     int    `json:"score" validate:"required,min=1,max=5"`
}

type scorecardReq struct {
	Recommendation string     `json:"recommendation" validate:"required,oneof=strong_yes yes no strong_no"`
	Ratings        []ratingIn `json:"ratings" validate:"required,min=1,max=12,dive"`
	Comment        string     `json:"comment" validate:"max=5000"`
	InterviewID    *uuid.UUID `json:"interview_id"`
}

type scorecardPatch struct {
	Recommendation *string    `json:"recommendation" validate:"omitempty,oneof=strong_yes yes no strong_no"`
	Ratings        []ratingIn `json:"ratings" validate:"omitempty,min=1,max=12,dive"`
	Comment        *string    `json:"comment" validate:"omitempty,max=5000"`
}

func checkRatings(in []ratingIn) (float64, []rating, error) {
	seen := map[string]bool{}
	out := make([]rating, 0, len(in))
	sum := 0
	for i, r := range in {
		c := strings.TrimSpace(r.Criterion)
		key := strings.ToLower(c)
		if c == "" {
			return 0, nil, core.ErrValidation(map[string]string{"ratings": "criterion is required"})
		}
		if seen[key] {
			return 0, nil, core.ErrValidation(map[string]string{"ratings": "criterion " + c + " is repeated"})
		}
		seen[key] = true
		_ = i
		out = append(out, rating{Criterion: c, Score: r.Score})
		sum += r.Score
	}
	return math.Round(float64(sum)/float64(len(out))*100) / 100, out, nil
}

// loadScorecards returns the scorecards of the given applications, oldest first.
func loadScorecards(ctx context.Context, db core.DBTX, tenant uuid.UUID, appIDs []uuid.UUID) ([]scorecardOut, error) {
	if len(appIDs) == 0 {
		return []scorecardOut{}, nil
	}
	ids := make([]string, len(appIDs))
	for i, id := range appIDs {
		ids[i] = id.String()
	}
	rows, err := db.QueryContext(ctx, `SELECT id, application_id, interviewer_id, interviewer_name, interview_id, recommendation, overall::float8, comment, ratings::text, created_at
		FROM scorecards WHERE tenant_id=$1 AND application_id = ANY($2::uuid[]) ORDER BY created_at, id`, tenant, "{"+strings.Join(ids, ",")+"}")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []scorecardOut{}
	for rows.Next() {
		var s scorecardOut
		var iv uuid.NullUUID
		var raw string
		if err := rows.Scan(&s.ID, &s.appID, &s.InterviewerID, &s.AuthorName, &iv, &s.Recommendation, &s.Overall, &s.Comment, &raw, &s.CreatedAt); err != nil {
			return nil, err
		}
		if iv.Valid {
			v := iv.UUID
			s.InterviewID = &v
		}
		s.Ratings = []rating{}
		if err := json.Unmarshal([]byte(raw), &s.Ratings); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func writableApplication(ctx contractshttp.Context, id uuid.UUID, lock bool) (core.DBTX, *core.Principal, applicationOut, error) {
	scope, err := adminScope(ctx)
	if err != nil {
		return nil, nil, applicationOut{}, err
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	a, ok, err := loadApplication(ctx, db, p.TenantID, id, scope, lock)
	if err != nil {
		return nil, nil, a, core.ErrInternal(err)
	}
	if !ok {
		return nil, nil, a, core.ErrNotFound("Application")
	}
	if a.Anonymised {
		return nil, nil, a, core.ErrConflict("This candidate's data has been anonymised.")
	}
	return db, p, a, nil
}

// AdminScorecardCreate handles POST /admin/recruitment/applications/{id}/scorecards. One per interviewer.
func AdminScorecardCreate(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req scorecardReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	overall, ratings, err := checkRatings(req.Ratings)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, p, a, err := writableApplication(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if req.InterviewID != nil {
		var one int
		if err := db.QueryRowContext(ctx, `SELECT 1 FROM interviews WHERE tenant_id=$1 AND application_id=$2 AND id=$3`, p.TenantID, id, *req.InterviewID).Scan(&one); err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"interview_id": "does not belong to this application"}))
		}
	}
	raw, _ := json.Marshal(ratings)
	var sc uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO scorecards (tenant_id, application_id, interviewer_id, interviewer_name, interview_id, ratings, overall, recommendation, comment)
		VALUES ($1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9) ON CONFLICT (tenant_id, application_id, interviewer_id) DO NOTHING RETURNING id`,
		p.TenantID, id, p.UserID, p.Name, req.InterviewID, string(raw), overall, req.Recommendation, strings.TrimSpace(req.Comment)).Scan(&sc)
	if err == sql.ErrNoRows {
		var existing uuid.UUID
		_ = db.QueryRowContext(ctx, `SELECT id FROM scorecards WHERE tenant_id=$1 AND application_id=$2 AND interviewer_id=$3`, p.TenantID, id, p.UserID).Scan(&existing)
		return core.Fail(ctx, core.ErrConflict("You have already submitted a scorecard for this candidate. Edit it instead.").WithDetail("scorecard_id", existing.String()))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.scorecard.create", "scorecard", sc, nil, nil, map[string]any{"recommendation": req.Recommendation, "overall": overall}, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	all, err := loadScorecards(ctx, db, p.TenantID, []uuid.UUID{id})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, s := range all {
		if s.ID == sc {
			return core.Created(ctx, s)
		}
	}
	return core.Fail(ctx, core.ErrInternal(sql.ErrNoRows))
}

// AdminScorecardPatch handles PATCH /admin/recruitment/applications/{id}/scorecards/{sid}. Author only.
func AdminScorecardPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	sid, err := routeUUID(ctx, "sid", "Scorecard")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req scorecardPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db, p, a, err := writableApplication(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var author uuid.UUID
	if err := db.QueryRowContext(ctx, `SELECT interviewer_id FROM scorecards WHERE tenant_id=$1 AND application_id=$2 AND id=$3 FOR UPDATE`, p.TenantID, id, sid).Scan(&author); err != nil {
		if err == sql.ErrNoRows {
			return core.Fail(ctx, core.ErrNotFound("Scorecard"))
		}
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if author != p.UserID {
		return core.Fail(ctx, core.ErrForbidden("Only the interviewer who wrote a scorecard can change it"))
	}
	q := &qb{}
	sets := []string{}
	if req.Recommendation != nil {
		sets = append(sets, "recommendation="+q.add(*req.Recommendation))
	}
	if req.Comment != nil {
		sets = append(sets, "comment="+q.add(strings.TrimSpace(*req.Comment)))
	}
	if req.Ratings != nil {
		overall, ratings, err := checkRatings(req.Ratings)
		if err != nil {
			return core.Fail(ctx, err)
		}
		raw, _ := json.Marshal(ratings)
		sets = append(sets, "ratings="+q.add(string(raw))+"::jsonb", "overall="+q.add(overall))
	}
	if len(sets) > 0 {
		sets = append(sets, "updated_at=now()")
		if _, err := db.ExecContext(ctx, `UPDATE scorecards SET `+strings.Join(sets, ", ")+` WHERE tenant_id=`+q.add(p.TenantID)+` AND id=`+q.add(sid), q.args...); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		audit(ctx, "recruitment.scorecard.update", "scorecard", sid, nil, nil, nil, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	}
	all, err := loadScorecards(ctx, db, p.TenantID, []uuid.UUID{id})
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, s := range all {
		if s.ID == sid {
			return core.OK(ctx, s)
		}
	}
	return core.Fail(ctx, core.ErrNotFound("Scorecard"))
}
