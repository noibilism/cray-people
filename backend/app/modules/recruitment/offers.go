package recruitment

import (
	"context"
	"database/sql"
	"strconv"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

const (
	offerLabel      = "recruitment.offer.salary"
	maxSalaryMinor  = int64(1e14)
	maxOfferHorizon = 90 * 24 * time.Hour
)

type offerReq struct {
	SalaryMinor int64  `json:"salary_minor" validate:"required,gt=0"`
	Currency    string `json:"currency" validate:"required,len=3"`
	StartDate   string `json:"start_date" validate:"required,max=10"`
	ExpiresAt   string `json:"expires_at" validate:"required,max=40"`
	Draft       bool   `json:"draft"`
}

// effective status turns a sent offer past its expiry into expired without waiting for the job.
const offerCols = `o.id, o.salary_enc, o.currency, o.start_date, o.expires_at,
	CASE WHEN o.status='sent' AND o.expires_at <= now() THEN 'expired' ELSE o.status END, o.sent_at, o.responded_at, o.created_at, o.version`

func scanOffer(ctx context.Context, tenant uuid.UUID, row interface{ Scan(...any) error }) (*offerOut, error) {
	var o offerOut
	var enc string
	var start time.Time
	var sent, resp sql.NullTime
	if err := row.Scan(&o.ID, &enc, &o.Currency, &start, &o.ExpiresAt, &o.Status, &sent, &resp, &o.CreatedAt, &o.Version); err != nil {
		return nil, err
	}
	plain, err := core.Svc().Crypto.DecryptString(tenant, offerLabel, enc)
	if err != nil {
		return nil, err
	}
	o.SalaryMinor, err = strconv.ParseInt(plain, 10, 64)
	if err != nil {
		return nil, err
	}
	o.StartDate = start.Format("2006-01-02")
	if sent.Valid {
		t := sent.Time
		o.SentAt = &t
	}
	if resp.Valid {
		t := resp.Time
		o.RespondedAt = &t
	}
	return &o, nil
}

// latestOffer returns the most recent offer of an application, or nil.
func latestOffer(ctx context.Context, db core.DBTX, tenant, appID uuid.UUID) (*offerOut, error) {
	o, err := scanOffer(ctx, tenant, db.QueryRowContext(ctx, `SELECT `+offerCols+` FROM offers o WHERE o.tenant_id=$1 AND o.application_id=$2 ORDER BY o.created_at DESC, o.id DESC LIMIT 1`, tenant, appID))
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return o, err
}

// AdminOfferCreate handles POST /admin/recruitment/applications/{id}/offer. The offer is sent
// unless draft=true. One live (draft or sent) offer per application.
func AdminOfferCreate(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req offerReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	errs := map[string]string{}
	if req.SalaryMinor > maxSalaryMinor {
		errs["salary_minor"] = "is too large"
	}
	if !currencies[req.Currency] {
		errs["currency"] = "is not a supported currency"
	}
	start, e1 := parseDate(req.StartDate)
	if e1 != nil {
		errs["start_date"] = "must be a date like 2026-12-31"
	} else if start.Before(timeNow().Truncate(24 * time.Hour)) {
		errs["start_date"] = "cannot be in the past"
	}
	exp, e2 := time.Parse(time.RFC3339, req.ExpiresAt)
	if e2 != nil {
		if d, e3 := parseDate(req.ExpiresAt); e3 == nil {
			exp, e2 = d.Add(23*time.Hour+59*time.Minute), nil
		}
	}
	if e2 != nil {
		errs["expires_at"] = "must be a date or a date and time"
	} else if !exp.After(time.Now()) {
		errs["expires_at"] = "must be in the future"
	} else if exp.After(time.Now().Add(maxOfferHorizon)) {
		errs["expires_at"] = "cannot be more than 90 days away"
	}
	if len(errs) > 0 {
		return core.Fail(ctx, core.ErrValidation(errs))
	}
	db, p, a, err := writableApplication(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if a.StageKind != KindOffer {
		return core.Fail(ctx, core.ErrConflict("Move the candidate to the offer stage before making an offer.").WithDetail("stage", a.Stage))
	}
	// an unanswered offer past its expiry no longer blocks a new one
	if _, err := db.ExecContext(ctx, `UPDATE offers SET status='expired', responded_at=now(), updated_at=now(), version=version+1
		WHERE tenant_id=$1 AND application_id=$2 AND status='sent' AND expires_at <= now()`, p.TenantID, id); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	enc, err := core.Svc().Crypto.EncryptString(p.TenantID, offerLabel, strconv.FormatInt(req.SalaryMinor, 10))
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	status := OfferSent
	if req.Draft {
		status = OfferDraft
	}
	var oid uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO offers (tenant_id, application_id, salary_enc, currency, start_date, expires_at, status, sent_at, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7, CASE WHEN $7='sent' THEN now() END, $8)
		ON CONFLICT (tenant_id, application_id) WHERE status IN ('draft','sent') DO NOTHING RETURNING id`,
		p.TenantID, id, enc, req.Currency, start, exp.UTC(), status, p.UserID).Scan(&oid)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrConflict("This candidate already has a live offer. Withdraw it before making another."))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	// salary is deliberately left out of the audit trail
	audit(ctx, "recruitment.offer.create", "offer", oid, nil, nil, map[string]any{"status": status, "currency": req.Currency}, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	o, err := latestOffer(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.Created(ctx, o)
}

// offerTransition moves the application's live offer to a new status with a compare and swap.
func offerTransition(ctx contractshttp.Context, to string) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Application")
	if err != nil {
		return core.Fail(ctx, err)
	}
	db, p, a, err := writableApplication(ctx, id, true)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var oid uuid.UUID
	var cur string
	var expired bool
	err = db.QueryRowContext(ctx, `SELECT id, status, (status='sent' AND expires_at <= now()) FROM offers WHERE tenant_id=$1 AND application_id=$2 AND status IN ('draft','sent') FOR UPDATE`, p.TenantID, id).Scan(&oid, &cur, &expired)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrConflict("There is no live offer to "+verbFor(to)+"."))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if expired && to != OfferWithdrawn {
		// the expiry is persisted by the offer job; refuse the response now
		return core.Fail(ctx, core.ErrConflict("This offer has expired.").WithDetail("status", OfferExpired))
	}
	if !CanOfferTransition(cur, to) {
		return core.Fail(ctx, core.ErrConflict("A "+cur+" offer cannot be "+pastFor(to)+".").WithDetail("status", cur))
	}
	res, err := db.ExecContext(ctx, `UPDATE offers SET status=$3, sent_at=CASE WHEN $3='sent' THEN now() ELSE sent_at END,
			responded_at=CASE WHEN $3 IN ('accepted','declined','withdrawn') THEN now() ELSE responded_at END, updated_at=now(), version=version+1
		WHERE tenant_id=$1 AND id=$2 AND status=$4`, p.TenantID, oid, to, cur)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrConflict("The offer changed while you were working on it. Reload and try again."))
	}
	audit(ctx, "recruitment.offer."+verbFor(to), "offer", oid, nil, map[string]any{"status": cur}, map[string]any{"status": to}, map[string]any{"application_id": id.String(), "vacancy_id": a.VacancyID.String()})
	o, err := latestOffer(ctx, db, p.TenantID, id)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, o)
}

func verbFor(to string) string {
	switch to {
	case OfferSent:
		return "send"
	case OfferAccepted:
		return "accept"
	case OfferDeclined:
		return "decline"
	case OfferWithdrawn:
		return "withdraw"
	}
	return to
}

func pastFor(to string) string {
	if to == OfferSent {
		return "sent"
	}
	return to
}

// AdminOfferSend handles POST .../offer/send (draft to sent).
func AdminOfferSend(ctx contractshttp.Context) contractshttp.Response {
	return offerTransition(ctx, OfferSent)
}

// AdminOfferAccept handles POST .../offer/accept (the candidate accepted).
func AdminOfferAccept(ctx contractshttp.Context) contractshttp.Response {
	return offerTransition(ctx, OfferAccepted)
}

// AdminOfferDecline handles POST .../offer/decline (the candidate declined).
func AdminOfferDecline(ctx contractshttp.Context) contractshttp.Response {
	return offerTransition(ctx, OfferDeclined)
}

// AdminOfferWithdraw handles POST .../offer/withdraw.
func AdminOfferWithdraw(ctx contractshttp.Context) contractshttp.Response {
	return offerTransition(ctx, OfferWithdrawn)
}

// ExpireOffers marks sent offers past their expiry as expired. Returns how many changed.
func ExpireOffers(ctx context.Context, db core.DBTX, tenant uuid.UUID) (int64, error) {
	res, err := db.ExecContext(ctx, `UPDATE offers SET status='expired', responded_at=now(), updated_at=now(), version=version+1
		WHERE tenant_id=$1 AND status='sent' AND expires_at <= now()`, tenant)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
