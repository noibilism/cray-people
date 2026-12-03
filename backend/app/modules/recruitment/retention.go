package recruitment

import (
	"context"
	"database/sql"
	"os"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
)

const (
	defaultRetentionDays = 365
	maxRetentionDays     = 3650
	anonymisedDomain     = "anonymised.invalid"
	jobInterval          = 6 * time.Hour
	jobBatch             = 500
)

// RetentionDays is how long candidate details are kept after the last application
// (env RECRUITMENT_RETENTION_DAYS, default 365, between 30 and 3650).
func RetentionDays() int {
	n, err := strconv.Atoi(os.Getenv("RECRUITMENT_RETENTION_DAYS"))
	if err != nil || n < 30 {
		return defaultRetentionDays
	}
	if n > maxRetentionDays {
		return maxRetentionDays
	}
	return n
}

// AnonymiseCandidate erases a candidate's personal details, CVs, free text notes and scorecard
// comments. Stage history, ratings and counts stay so funnel reports remain correct. Idempotent.
func AnonymiseCandidate(ctx context.Context, db core.DBTX, tenant, candidate uuid.UUID) (bool, error) {
	res, err := db.ExecContext(ctx, `UPDATE candidates SET first_name='Anonymised', last_name='Candidate', email='anonymised-' || id::text || '@`+anonymisedDomain+`',
			phone='', location='', anonymised_at=now() WHERE tenant_id=$1 AND id=$2 AND anonymised_at IS NULL`, tenant, candidate)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	rows, err := db.QueryContext(ctx, `UPDATE applications a SET cv_key='', cv_ext='', cv_sha256='', cv_size=0, cover_note='', updated_at=now()
		FROM (SELECT id, cv_key FROM applications WHERE tenant_id=$1 AND candidate_id=$2 FOR UPDATE) old
		WHERE a.tenant_id=$1 AND a.id=old.id RETURNING old.cv_key`, tenant, candidate)
	if err != nil {
		return true, err
	}
	var keys []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			rows.Close()
			return true, err
		}
		if k != "" {
			keys = append(keys, k)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return true, err
	}
	if _, err := db.ExecContext(ctx, `DELETE FROM application_notes WHERE tenant_id=$1 AND application_id IN (SELECT id FROM applications WHERE tenant_id=$1 AND candidate_id=$2)`, tenant, candidate); err != nil {
		return true, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE scorecards SET comment='' WHERE tenant_id=$1 AND application_id IN (SELECT id FROM applications WHERE tenant_id=$1 AND candidate_id=$2)`, tenant, candidate); err != nil {
		return true, err
	}
	for _, k := range keys {
		if files.TenantOf(k) == tenant.String() {
			_ = files.Default().Delete(ctx, k)
		}
	}
	return true, nil
}

// AnonymiseExpired anonymises candidates whose retention date has passed and who have no application
// still in progress. At most limit candidates per call. Returns the ids it anonymised.
func AnonymiseExpired(ctx context.Context, db core.DBTX, tenant uuid.UUID, limit int) ([]uuid.UUID, error) {
	rows, err := db.QueryContext(ctx, `SELECT c.id FROM candidates c WHERE c.tenant_id=$1 AND c.anonymised_at IS NULL AND c.retention_until < current_date
		AND NOT EXISTS (SELECT 1 FROM applications a JOIN recruitment_stages st ON st.tenant_id=a.tenant_id AND st.key=a.stage_key
			WHERE a.tenant_id=c.tenant_id AND a.candidate_id=c.id AND st.kind IN ('initial','active','offer'))
		ORDER BY c.retention_until, c.id LIMIT $2 FOR UPDATE OF c SKIP LOCKED`, tenant, limit)
	if err != nil {
		return nil, err
	}
	var ids []uuid.UUID
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	done := make([]uuid.UUID, 0, len(ids))
	for _, id := range ids {
		ok, err := AnonymiseCandidate(ctx, db, tenant, id)
		if err != nil {
			return done, err
		}
		if ok {
			done = append(done, id)
		}
	}
	return done, nil
}

// RunTenantJobs expires overdue offers and anonymises candidates past retention for one tenant.
func RunTenantJobs(ctx context.Context, tenant uuid.UUID) (offers int64, anonymised int, err error) {
	err = core.WithTenantTx(ctx, tenant, func(c context.Context, db core.DBTX) error {
		var e error
		if offers, e = ExpireOffers(c, db, tenant); e != nil {
			return e
		}
		ids, e := AnonymiseExpired(c, db, tenant, jobBatch)
		anonymised = len(ids)
		if e != nil {
			return e
		}
		for _, id := range ids {
			_ = core.Audit.Record(c, core.AuditEvent{TenantID: tenant, Action: "recruitment.candidate.anonymise", ObjectType: "candidate", ObjectID: id.String(),
				Meta: map[string]any{"reason": "retention_expired"}})
		}
		return nil
	})
	return
}

// StartJobs runs the offer expiry and retention jobs for every active tenant until ctx ends.
// Wire it once from the application bootstrap (see docs/modules/recruitment.md).
func StartJobs(ctx context.Context) {
	go func() {
		t := time.NewTicker(jobInterval)
		defer t.Stop()
		for {
			runAllTenants(ctx)
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

func runAllTenants(ctx context.Context) {
	var ids []uuid.UUID
	if err := core.WithSystemTx(ctx, func(c context.Context, db core.DBTX) error {
		rows, err := db.QueryContext(c, `SELECT id FROM tenants WHERE status='active'`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id uuid.UUID
			if err := rows.Scan(&id); err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return rows.Err()
	}); err != nil {
		core.Log().Error("recruitment jobs: list tenants", "err", err)
		return
	}
	for _, id := range ids {
		if _, _, err := RunTenantJobs(ctx, id); err != nil {
			core.Log().Error("recruitment jobs", "tenant", id.String(), "err", err)
		}
	}
}

// candidateInScope checks every application of the candidate is visible to the caller.
// ok=false with a nil error means not found; forbidden means partly outside the scope.
func candidateInScope(ctx context.Context, db core.DBTX, tenant, id uuid.UUID, scope core.Scope) (ok, forbidden bool, err error) {
	q := &qb{}
	var total, visible int
	err = db.QueryRowContext(ctx, `SELECT count(*), count(*) FILTER (WHERE `+q.vacancyScope(scope, "v.entity_id")+`) FROM applications a JOIN vacancies v ON v.tenant_id=a.tenant_id AND v.id=a.vacancy_id
		WHERE a.tenant_id=`+q.add(tenant)+` AND a.candidate_id=`+q.add(id), q.args...).Scan(&total, &visible)
	if err != nil {
		return false, false, err
	}
	if total == 0 {
		var one int
		e := db.QueryRowContext(ctx, `SELECT 1 FROM candidates WHERE tenant_id=$1 AND id=$2`, tenant, id).Scan(&one)
		if e == sql.ErrNoRows {
			return false, false, nil
		}
		return e == nil && scope.Kind == core.ScopeGroup, e == nil && scope.Kind != core.ScopeGroup, e
	}
	if visible == 0 {
		return false, false, nil
	}
	return true, visible < total, nil
}

// AdminCandidateAnonymise handles POST /admin/recruitment/candidates/{id}/anonymise.
func AdminCandidateAnonymise(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Candidate")
	if err != nil {
		return core.Fail(ctx, err)
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	ok, forbidden, err := candidateInScope(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok && !forbidden {
		return core.Fail(ctx, core.ErrNotFound("Candidate"))
	}
	if forbidden {
		return core.Fail(ctx, core.ErrForbidden("This candidate has applications outside your entities"))
	}
	var active int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM applications a JOIN recruitment_stages st ON st.tenant_id=a.tenant_id AND st.key=a.stage_key
		WHERE a.tenant_id=$1 AND a.candidate_id=$2 AND st.kind IN ('initial','active','offer')`, p.TenantID, id).Scan(&active); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if active > 0 {
		return core.Fail(ctx, core.ErrConflict("Reject or hire the candidate's open applications before anonymising.").WithDetail("open_applications", itoa(active)))
	}
	done, err := AnonymiseCandidate(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if done {
		audit(ctx, "recruitment.candidate.anonymise", "candidate", id, nil, nil, nil, map[string]any{"reason": "requested"})
	}
	return core.OK(ctx, map[string]any{"candidate_id": id, "anonymised": true})
}

type retentionReq struct {
	RetentionUntil string `json:"retention_until" validate:"required,max=10"`
}

// AdminCandidateRetention handles POST /admin/recruitment/candidates/{id}/retention {retention_until}.
func AdminCandidateRetention(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Candidate")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req retentionReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	until, perr := parseDate(req.RetentionUntil)
	if perr != nil || until.Before(timeNow().Truncate(24*time.Hour)) || until.After(timeNow().AddDate(0, 0, maxRetentionDays)) {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"retention_until": "must be a date from today up to 10 years ahead"}))
	}
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	ok, forbidden, err := candidateInScope(ctx, db, p.TenantID, id, scope)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if !ok && !forbidden {
		return core.Fail(ctx, core.ErrNotFound("Candidate"))
	}
	if forbidden {
		return core.Fail(ctx, core.ErrForbidden("This candidate has applications outside your entities"))
	}
	res, err := db.ExecContext(ctx, `UPDATE candidates SET retention_until=$3 WHERE tenant_id=$1 AND id=$2 AND anonymised_at IS NULL`, p.TenantID, id, until)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrConflict("This candidate has already been anonymised."))
	}
	audit(ctx, "recruitment.candidate.retention", "candidate", id, nil, nil, map[string]any{"retention_until": req.RetentionUntil}, nil)
	return core.OK(ctx, map[string]any{"candidate_id": id, "retention_until": req.RetentionUntil})
}

// AdminRetentionRun handles POST /admin/recruitment/retention/run: runs the offer expiry and
// anonymisation jobs for the caller's tenant now.
func AdminRetentionRun(ctx contractshttp.Context) contractshttp.Response {
	scope, err := adminScope(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if scope.Kind != core.ScopeGroup {
		return core.Fail(ctx, core.ErrForbidden("Only a tenant wide recruiter can run retention jobs"))
	}
	db := dbFor(ctx)
	p := core.PrincipalFrom(ctx)
	offers, err := ExpireOffers(ctx, db, p.TenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ids, err := AnonymiseExpired(ctx, db, p.TenantID, jobBatch)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	for _, id := range ids {
		audit(ctx, "recruitment.candidate.anonymise", "candidate", id, nil, nil, nil, map[string]any{"reason": "retention_expired"})
	}
	return core.OK(ctx, map[string]any{"offers_expired": offers, "candidates_anonymised": len(ids)})
}
