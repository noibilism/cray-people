package recruitment

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
)

const appCols = `a.id, a.vacancy_id, v.title, a.candidate_id, c.first_name, c.last_name, c.email, c.phone, c.location, a.stage_key, st.name, st.kind,
	a.applied_at, a.stage_changed_at,
	(SELECT avg(s.overall)::float8 FROM scorecards s WHERE s.tenant_id=a.tenant_id AND s.application_id=a.id),
	(EXISTS (SELECT 1 FROM interviews i WHERE i.tenant_id=a.tenant_id AND i.application_id=a.id AND i.status <> 'cancelled' AND i.starts_at < now())
		AND NOT EXISTS (SELECT 1 FROM scorecards s WHERE s.tenant_id=a.tenant_id AND s.application_id=a.id)),
	(a.cv_key <> ''),
	(SELECT i.starts_at FROM interviews i WHERE i.tenant_id=a.tenant_id AND i.application_id=a.id AND i.status='scheduled' AND i.starts_at > now() ORDER BY i.starts_at LIMIT 1),
	(SELECT o.status FROM offers o WHERE o.tenant_id=a.tenant_id AND o.application_id=a.id AND o.status IN ('draft','sent') LIMIT 1),
	a.employee_id, (c.anonymised_at IS NOT NULL), a.reject_reason, a.version`

const appFrom = ` FROM applications a
	JOIN vacancies v ON v.tenant_id=a.tenant_id AND v.id=a.vacancy_id
	JOIN candidates c ON c.tenant_id=a.tenant_id AND c.id=a.candidate_id
	JOIN recruitment_stages st ON st.tenant_id=a.tenant_id AND st.key=a.stage_key`

func scanApplication(row interface{ Scan(...any) error }) (applicationOut, error) {
	var a applicationOut
	var score sql.NullFloat64
	var hasCV bool
	var next sql.NullTime
	var offer sql.NullString
	var emp uuid.NullUUID
	if err := row.Scan(&a.ID, &a.VacancyID, &a.VacancyTitle, &a.CandidateID, &a.FirstName, &a.LastName, &a.Email, &a.Phone, &a.Location, &a.Stage, &a.StageName, &a.StageKind,
		&a.AppliedAt, &a.StageChanged, &score, &a.ScorecardDue, &hasCV, &next, &offer, &emp, &a.Anonymised, &a.RejectReason, &a.Version); err != nil {
		return a, err
	}
	a.CandidateName = strings.TrimSpace(a.FirstName + " " + a.LastName)
	if score.Valid {
		v := float64(int(score.Float64*100+0.5)) / 100
		a.Score = &v
	}
	if hasCV && !a.Anonymised {
		u := "/admin/recruitment/applications/" + a.ID.String() + "/cv"
		a.CVURL = &u
	}
	switch {
	case next.Valid:
		s := "Interview " + next.Time.UTC().Format("2 Jan 15:04") + " UTC"
		a.NextStep = &s
	case offer.Valid && offer.String == OfferSent:
		s := "Offer sent, awaiting reply"
		a.NextStep = &s
	case offer.Valid:
		s := "Offer in draft"
		a.NextStep = &s
	}
	if emp.Valid {
		id := emp.UUID
		a.EmployeeID = &id
	}
	return a, nil
}

// loadApplication loads one application the caller may see (ok=false means 404).
func loadApplication(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, scope core.Scope, lock bool) (applicationOut, bool, error) {
	if lock {
		// Lock the bare row first. Locking through the joined select would let a concurrent stage change
		// make the join with recruitment_stages fail its re-check, and the row would wrongly look missing.
		var one uuid.UUID
		err := db.QueryRowContext(ctx, `SELECT id FROM applications WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenant, id).Scan(&one)
		if err == sql.ErrNoRows {
			return applicationOut{}, false, nil
		}
		if err != nil {
			return applicationOut{}, false, err
		}
	}
	q := &qb{}
	sqlText := `SELECT ` + appCols + appFrom + ` WHERE a.tenant_id=` + q.add(tenant) + ` AND a.id=` + q.add(id) + ` AND ` + q.vacancyScope(scope, "v.entity_id")
	a, err := scanApplication(db.QueryRowContext(ctx, sqlText, q.args...))
	if err == sql.ErrNoRows {
		return a, false, nil
	}
	return a, err == nil, err
}

// AdminApplicationList handles GET /admin/recruitment/applications?vacancy=&stage=&q=.
func AdminApplicationList(ctx contractshttp.Context) contractshttp.Response {
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	q := &qb{}
	var sb strings.Builder
	sb.WriteString(`SELECT ` + appCols + appFrom + ` WHERE a.tenant_id=` + q.add(tenant) + ` AND ` + q.vacancyScope(scope, "v.entity_id"))
	if s := ctx.Request().Query("vacancy"); s != "" {
		id, err := uuid.Parse(s)
		if err != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"vacancy": "must be an id"}))
		}
		sb.WriteString(" AND a.vacancy_id=" + q.add(id))
	}
	if s := ctx.Request().Query("stage"); s != "" {
		if !stageKeyRe.MatchString(s) {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"stage": "is not a stage key"}))
		}
		sb.WriteString(" AND a.stage_key=" + q.add(s))
	}
	if s := strings.TrimSpace(ctx.Request().Query("q")); s != "" {
		if len(s) > 80 {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"q": "is too long"}))
		}
		like := q.add("%" + likeEscape(s) + "%")
		sb.WriteString(" AND (c.first_name || ' ' || c.last_name ILIKE " + like + " OR c.email ILIKE " + like + ")")
	}
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		sb.WriteString(" AND (a.applied_at, a.id) < (" + q.add(ts) + ", " + q.add(id) + ")")
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	sb.WriteString(" ORDER BY a.applied_at DESC, a.id DESC LIMIT " + q.add(pq.Limit+1))
	rows, err := dbFor(ctx).QueryContext(ctx, sb.String(), q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []applicationOut{}
	for rows.Next() {
		a, err := scanApplication(rows)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, a)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		info.NextCursor = core.EncodeCursor(last.AppliedAt.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.PageReply(ctx, out, info)
}

// loadDetail enriches an application with notes, scorecards, interviews, offer and stage history.
func loadAppDetail(ctx context.Context, db core.DBTX, tenant uuid.UUID, a applicationOut) (*applicationDetail, error) {
	d := &applicationDetail{applicationOut: a, Notes: []noteOut{}, Scorecards: []scorecardOut{}, Interviews: []interviewOut{}, History: []historyOut{}}
	if err := db.QueryRowContext(ctx, `SELECT cover_note FROM applications WHERE tenant_id=$1 AND id=$2`, tenant, a.ID).Scan(&d.CoverNote); err != nil {
		return nil, err
	}
	if a.Anonymised {
		d.CoverNote = ""
	}
	rows, err := db.QueryContext(ctx, `SELECT id, author_name, body, created_at FROM application_notes WHERE tenant_id=$1 AND application_id=$2 ORDER BY created_at DESC, id`, tenant, a.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var n noteOut
		if err := rows.Scan(&n.ID, &n.AuthorName, &n.Body, &n.CreatedAt); err != nil {
			rows.Close()
			return nil, err
		}
		d.Notes = append(d.Notes, n)
	}
	rows.Close()
	if d.Scorecards, err = loadScorecards(ctx, db, tenant, []uuid.UUID{a.ID}); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, `SELECT id, starts_at, duration_min, type, panel, location, status FROM interviews WHERE tenant_id=$1 AND application_id=$2 ORDER BY starts_at, id`, tenant, a.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var i interviewOut
		if err := rows.Scan(&i.ID, &i.StartsAt, &i.DurationMin, &i.Type, &i.Panel, &i.Location, &i.Status); err != nil {
			rows.Close()
			return nil, err
		}
		d.Interviews = append(d.Interviews, i)
	}
	rows.Close()
	if d.Offer, err = latestOffer(ctx, db, tenant, a.ID); err != nil {
		return nil, err
	}
	rows, err = db.QueryContext(ctx, `SELECT from_stage, to_stage, actor_name, note, created_at FROM application_stage_history WHERE tenant_id=$1 AND application_id=$2 ORDER BY created_at, id`, tenant, a.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var h historyOut
		var from sql.NullString
		if err := rows.Scan(&from, &h.To, &h.ActorName, &h.Note, &h.CreatedAt); err != nil {
			return nil, err
		}
		if from.Valid {
			s := from.String
			h.From = &s
		}
		d.History = append(d.History, h)
	}
	return d, rows.Err()
}

// AdminApplicationGet handles GET /admin/recruitment/applications/{id}.
func AdminApplicationGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	d, err := applicationDetailFor(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

func applicationDetailFor(ctx contractshttp.Context, id uuid.UUID) (*applicationDetail, error) {
	scope, err := adminScope(ctx)
	if err != nil {
		return nil, err
	}
	db := dbFor(ctx)
	tenant := core.TenantID(ctx)
	a, ok, err := loadApplication(ctx, db, tenant, id, scope, false)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	if !ok {
		return nil, core.ErrNotFound("Application")
	}
	d, err := loadAppDetail(ctx, db, tenant, a)
	if err != nil {
		return nil, core.ErrInternal(err)
	}
	return d, nil
}

type moveReq struct {
	Stage  string `json:"stage" validate:"required,max=30"`
	Note   string `json:"note" validate:"max=1000"`
	Reason string `json:"reason" validate:"max=500"`
}

// AdminApplicationMove handles POST /admin/recruitment/applications/{id}/move {stage, note?, reason?}.
func AdminApplicationMove(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req moveReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	ss, err := loadStages(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	target, ok := stageByKey(ss, strings.TrimSpace(req.Stage))
	if !ok || !target.Active {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"stage": "is not a stage of this pipeline"}))
	}
	a, found, err := loadApplication(ctx, db, p.TenantID, id, scope, true)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !found {
		return core.Fail(ctx, core.ErrNotFound("Application"))
	}
	if err := moveStage(ctx, db, p, a, target, strings.TrimSpace(req.Note), strings.TrimSpace(req.Reason)); err != nil {
		return core.Fail(ctx, err)
	}
	d, err := applicationDetailFor(ctx, id)
	if err != nil {
		return core.Fail(ctx, err)
	}
	return core.OK(ctx, d)
}

// moveStage applies the pipeline rules and writes the history. The application row is already locked.
func moveStage(ctx context.Context, db core.DBTX, p *core.Principal, a applicationOut, target stage, note, reason string) error {
	if a.Stage == target.Key {
		return nil
	}
	if a.StageKind == KindHired {
		return core.ErrConflict("A hired candidate cannot be moved.").WithDetail("stage", a.Stage)
	}
	if target.Kind == KindHired {
		return core.ErrConflict("Use the hire action to hire a candidate.").WithDetail("stage", target.Key)
	}
	if target.Kind != KindRejected {
		reason = ""
	}
	res, err := db.ExecContext(ctx, `UPDATE applications SET stage_key=$3, reject_reason=$4, stage_changed_at=clock_timestamp(), updated_at=clock_timestamp(), version=version+1
		WHERE tenant_id=$1 AND id=$2 AND stage_key=$5`, p.TenantID, a.ID, target.Key, reason, a.Stage)
	if err != nil {
		return core.ErrInternal(err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.ErrConflict("The application changed while you were working on it. Reload and try again.")
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO application_stage_history (tenant_id, application_id, from_stage, to_stage, actor_user_id, actor_name, note, created_at) VALUES ($1,$2,$3,$4,$5,$6,$7, clock_timestamp())`,
		p.TenantID, a.ID, a.Stage, target.Key, p.UserID, p.Name, nz(note, reason)); err != nil {
		return core.ErrInternal(err)
	}
	if target.Kind == KindRejected {
		// a rejected candidate cannot hold a live offer
		if _, err := db.ExecContext(ctx, `UPDATE offers SET status='withdrawn', responded_at=now(), updated_at=now(), version=version+1
			WHERE tenant_id=$1 AND application_id=$2 AND status IN ('draft','sent')`, p.TenantID, a.ID); err != nil {
			return core.ErrInternal(err)
		}
	}
	audit(ctx, "recruitment.application.move", "application", a.ID, nil, map[string]any{"stage": a.Stage}, map[string]any{"stage": target.Key}, map[string]any{"vacancy_id": a.VacancyID.String()})
	return nil
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

type noteReq struct {
	Body string `json:"body" validate:"required,min=1,max=5000"`
}

// AdminApplicationNote handles POST /admin/recruitment/applications/{id}/notes {body}.
func AdminApplicationNote(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req noteReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	if strings.TrimSpace(req.Body) == "" {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"body": "is required"}))
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	a, ok, err := loadApplication(ctx, db, p.TenantID, id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Application"))
	}
	var n noteOut
	err = db.QueryRowContext(ctx, `INSERT INTO application_notes (tenant_id, application_id, author_user_id, author_name, body) VALUES ($1,$2,$3,$4,$5)
		RETURNING id, author_name, body, created_at`, p.TenantID, id, p.UserID, p.Name, strings.TrimSpace(req.Body)).Scan(&n.ID, &n.AuthorName, &n.Body, &n.CreatedAt)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	audit(ctx, "recruitment.application.note", "application", id, nil, nil, map[string]any{"note_id": n.ID.String()}, map[string]any{"vacancy_id": a.VacancyID.String()})
	return core.Created(ctx, n)
}

// AdminApplicationCV handles GET /admin/recruitment/applications/{id}/cv (attachment, audited).
func AdminApplicationCV(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	a, ok, err := loadApplication(ctx, db, p.TenantID, id, scope, false)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok || a.Anonymised {
		return core.Fail(ctx, core.ErrNotFound("CV"))
	}
	var key, ext string
	if err := db.QueryRowContext(ctx, `SELECT cv_key, cv_ext FROM applications WHERE tenant_id=$1 AND id=$2`, p.TenantID, id).Scan(&key, &ext); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if key == "" || files.TenantOf(key) != p.TenantID.String() {
		return core.Fail(ctx, core.ErrNotFound("CV"))
	}
	data, err := files.Default().Get(ctx, key)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("CV"))
	}
	audit(ctx, "recruitment.cv.download", "application", id, nil, nil, nil, map[string]any{"vacancy_id": a.VacancyID.String()})
	ct := map[string]string{"pdf": "application/pdf", "doc": "application/msword",
		"docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document"}[ext]
	if ct == "" {
		ct = "application/octet-stream"
	}
	return core.Bytes(ctx, 200, ct, data).
		Header("Content-Disposition", fmt.Sprintf(`attachment; filename="cv-%s.%s"`, id, ext)).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store")
}
