package recruitment

import (
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type interviewReq struct {
	StartsAt    string `json:"starts_at" validate:"required,max=40"`
	DurationMin *int   `json:"duration_min" validate:"omitempty,min=5,max=600"`
	Type        string `json:"type" validate:"omitempty,oneof=phone video onsite panel technical"`
	Panel       string `json:"panel" validate:"max=300"`
	Location    string `json:"location" validate:"max=300"`
}

type interviewPatch struct {
	StartsAt    *string `json:"starts_at" validate:"omitempty,max=40"`
	DurationMin *int    `json:"duration_min" validate:"omitempty,min=5,max=600"`
	Type        *string `json:"type" validate:"omitempty,oneof=phone video onsite panel technical"`
	Panel       *string `json:"panel" validate:"omitempty,max=300"`
	Location    *string `json:"location" validate:"omitempty,max=300"`
	Status      *string `json:"status" validate:"omitempty,oneof=scheduled completed cancelled"`
}

func parseWhen(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return t, core.ErrValidation(map[string]string{"starts_at": "must be a date and time like 2026-12-10T10:00:00Z"})
	}
	if t.After(time.Now().AddDate(1, 0, 0)) {
		return t, core.ErrValidation(map[string]string{"starts_at": "is too far in the future"})
	}
	return t.UTC(), nil
}

func scanInterview(row interface{ Scan(...any) error }) (interviewOut, error) {
	var i interviewOut
	err := row.Scan(&i.ID, &i.StartsAt, &i.DurationMin, &i.Type, &i.Panel, &i.Location, &i.Status)
	return i, err
}

const interviewCols = `id, starts_at, duration_min, type, panel, location, status`

// AdminInterviewCreate handles POST /admin/recruitment/applications/{id}/interviews.
func AdminInterviewCreate(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req interviewReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	when, err := parseWhen(req.StartsAt)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if when.Before(time.Now().Add(-5 * time.Minute)) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"starts_at": "must be in the future"}))
	}
	db, p, a, err := writableApplication(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if a.StageKind == KindRejected || a.StageKind == KindHired {
		return core.Fail(ctx, core.ErrConflict("Interviews cannot be scheduled for a candidate who is "+a.StageKind+"."))
	}
	typ, dur := req.Type, 45
	if typ == "" {
		typ = "video"
	}
	if req.DurationMin != nil {
		dur = *req.DurationMin
	}
	row := db.QueryRowContext(ctx, `INSERT INTO interviews (tenant_id, application_id, starts_at, duration_min, type, panel, location, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+interviewCols, p.TenantID, id, when, dur, typ, strings.TrimSpace(req.Panel), strings.TrimSpace(req.Location), p.UserID)
	i, err := scanInterview(row)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.interview.schedule", "interview", i.ID, nil, nil, map[string]any{"starts_at": when.Format(time.RFC3339), "type": typ}, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	return core.Created(ctx, i)
}

// AdminInterviewPatch handles PATCH /admin/recruitment/applications/{id}/interviews/{iid}.
func AdminInterviewPatch(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	iid, err := routeUUID(ctx, "iid", "Interview")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req interviewPatch
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	db, p, a, err := writableApplication(ctx, id, false)
	if err != nil {
		return core.Fail(ctx, err)
	}
	cur, err := scanInterview(db.QueryRowContext(ctx, `SELECT `+interviewCols+` FROM interviews WHERE tenant_id=$1 AND application_id=$2 AND id=$3 FOR UPDATE`, p.TenantID, id, iid))
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Interview"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if cur.Status != "scheduled" {
		return core.Fail(ctx, core.ErrConflict("A "+cur.Status+" interview cannot be changed.").WithDetail("status", cur.Status))
	}
	q := &qb{}
	sets := []string{}
	if req.StartsAt != nil {
		when, err := parseWhen(*req.StartsAt)
		if err != nil {
			return core.Fail(ctx, err)
		}
		sets = append(sets, "starts_at="+q.add(when))
	}
	if req.DurationMin != nil {
		sets = append(sets, "duration_min="+q.add(*req.DurationMin))
	}
	if req.Type != nil {
		sets = append(sets, "type="+q.add(*req.Type))
	}
	if req.Panel != nil {
		sets = append(sets, "panel="+q.add(strings.TrimSpace(*req.Panel)))
	}
	if req.Location != nil {
		sets = append(sets, "location="+q.add(strings.TrimSpace(*req.Location)))
	}
	if req.Status != nil {
		sets = append(sets, "status="+q.add(*req.Status))
	}
	if len(sets) == 0 {
		return core.OK(ctx, cur)
	}
	sets = append(sets, "updated_at=now()")
	i, err := scanInterview(db.QueryRowContext(ctx, `UPDATE interviews SET `+strings.Join(sets, ", ")+` WHERE tenant_id=`+q.add(p.TenantID)+` AND id=`+q.add(iid)+` AND status='scheduled' RETURNING `+interviewCols, q.args...))
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrConflict("The interview changed while you were working on it. Reload and try again."))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.interview.update", "interview", iid, nil, map[string]any{"status": cur.Status}, map[string]any{"status": i.Status}, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	return core.OK(ctx, i)
}

var _ = uuid.Nil
