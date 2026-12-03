package recruitment

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/exprec/files"
)

// Public application limits. Per email and per IP stop one person; the per vacancy and per tenant caps bound
// what a botnet rotating emails and addresses can store (SEC-011). Variables so tests can lower them.
const (
	applyPerEmailPerHour = 5
	applyPerIPPerHour    = 30
	maxVacancyAgeList    = 100
)

var (
	applyPerVacancyPerHour = 200
	applyPerTenantPerDay   = 2000
)

// honeypotFields are hidden form fields real people leave empty. A filled one gets a fake success.
var honeypotFields = []string{"website", "company_url", "url", "homepage"}

var applyFields = map[string]bool{
	"first_name": true, "last_name": true, "email": true, "phone": true, "location": true, "cover_note": true,
	"website": true, "company_url": true, "url": true, "homepage": true,
}

var phoneRe = regexp.MustCompile(`^[0-9+()\-. ]{5,40}$`)

const publicVacancyCols = `v.id, v.title, v.department, v.location, coalesce(en.name,''), v.employment_type, v.work_mode, v.description, v.requirements,
	v.posted_at, v.closes_at, v.salary_min_minor, v.salary_max_minor, v.salary_currency, v.salary_visible`

const publicVacancyFrom = ` FROM vacancies v LEFT JOIN entities en ON en.tenant_id=v.tenant_id AND en.id=v.entity_id`

// openCond keeps closed, draft and expired vacancies off the public site.
const openCond = ` v.status='open' AND (v.closes_at IS NULL OR v.closes_at >= current_date)`

func scanPublicVacancy(row interface{ Scan(...any) error }, tenantName string) (publicVacancy, error) {
	var v publicVacancy
	var posted, closes sql.NullTime
	var mn, mx sql.NullInt64
	var cur sql.NullString
	var vis bool
	if err := row.Scan(&v.ID, &v.Title, &v.Department, &v.Location, &v.EntityName, &v.EmploymentType, &v.WorkMode, &v.Description, &v.Requirements,
		&posted, &closes, &mn, &mx, &cur, &vis); err != nil {
		return v, err
	}
	if posted.Valid {
		t := posted.Time
		v.PostedAt = &t
	}
	if closes.Valid {
		d := closes.Time.Format("2006-01-02")
		v.ClosesAt = &d
	}
	// the salary band is only published when the recruiter switched it on
	if vis && (mn.Valid || mx.Valid) {
		b := &salaryBand{Currency: cur.String, Visible: true}
		if mn.Valid {
			b.MinMinor = &mn.Int64
		}
		if mx.Valid {
			b.MaxMinor = &mx.Int64
		}
		v.Salary = b
	}
	v.TenantName = tenantName
	return v, nil
}

func tenantProfile(ctx context.Context, db core.DBTX, tenant uuid.UUID) (name, tagline string, err error) {
	err = db.QueryRowContext(ctx, `SELECT name, coalesce(branding->>'tagline','') FROM tenants WHERE id=$1`, tenant).Scan(&name, &tagline)
	return
}

// PublicVacancyList handles GET /public/{tenantSlug}/vacancies.
func PublicVacancyList(ctx contractshttp.Context) contractshttp.Response {
	pq, err := core.ParsePage(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	name, tagline, err := tenantProfile(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, core.ErrNotFound("Organisation"))
	}
	q := &qb{}
	sqlText := `SELECT ` + publicVacancyCols + publicVacancyFrom + ` WHERE v.tenant_id=` + q.add(tenant) + ` AND` + openCond
	if len(pq.Cursor) == 2 {
		ts, e1 := time.Parse(time.RFC3339Nano, pq.Cursor[0])
		id, e2 := uuid.Parse(pq.Cursor[1])
		if e1 != nil || e2 != nil {
			return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
		}
		sqlText += " AND (coalesce(v.posted_at, v.created_at), v.id) < (" + q.add(ts) + ", " + q.add(id) + ")"
	} else if len(pq.Cursor) != 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"cursor": "is invalid"}))
	}
	sqlText += " ORDER BY coalesce(v.posted_at, v.created_at) DESC, v.id DESC LIMIT " + q.add(pq.Limit+1)
	rows, err := db.QueryContext(ctx, sqlText, q.args...)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	defer rows.Close()
	out := []publicVacancy{}
	for rows.Next() {
		v, err := scanPublicVacancy(rows, name)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	info := core.PageInfo{Limit: pq.Limit}
	if len(out) > pq.Limit {
		out = out[:pq.Limit]
		last := out[len(out)-1]
		ts := time.Now()
		if last.PostedAt != nil {
			ts = *last.PostedAt
		}
		info.NextCursor = core.EncodeCursor(ts.UTC().Format(time.RFC3339Nano), last.ID.String())
	}
	return core.JSON(ctx, 200, map[string]any{"data": out, "page": info, "tenant": map[string]any{"name": name, "tagline": tagline}})
}

func openVacancy(ctx context.Context, db core.DBTX, tenant, id uuid.UUID) (publicVacancy, error) {
	name, _, err := tenantProfile(ctx, db, tenant)
	if err != nil {
		return publicVacancy{}, err
	}
	return scanPublicVacancy(db.QueryRowContext(ctx, `SELECT `+publicVacancyCols+publicVacancyFrom+` WHERE v.tenant_id=$1 AND v.id=$2 AND`+openCond, tenant, id), name)
}

// PublicVacancyGet handles GET /public/{tenantSlug}/vacancies/{id}. Draft, closed and unknown ids all give 404.
func PublicVacancyGet(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Vacancy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	v, err := openVacancy(ctx, dbFor(ctx), core.TenantID(ctx), id)
	if err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Vacancy"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, v)
}

// applyReceived is the one response every apply attempt gets once the input is valid:
// new application, repeat application and honeypot hit look the same.
func applyReceived(ctx contractshttp.Context) contractshttp.Response {
	return core.Created(ctx, map[string]any{"status": "received", "message": "Thank you. Your application has been received."})
}

func hasControl(s string) bool {
	for _, r := range s {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

type applicant struct {
	First, Last, Email, Phone, Location, Note string
}

func validateApplicant(f map[string]string) (applicant, map[string]string) {
	a := applicant{
		First: strings.TrimSpace(f["first_name"]), Last: strings.TrimSpace(f["last_name"]), Email: strings.ToLower(strings.TrimSpace(f["email"])),
		Phone: strings.TrimSpace(f["phone"]), Location: strings.TrimSpace(f["location"]), Note: strings.TrimSpace(f["cover_note"]),
	}
	errs := map[string]string{}
	for k, v := range map[string]string{"first_name": a.First, "last_name": a.Last} {
		if v == "" {
			errs[k] = "is required"
		} else if len([]rune(v)) > 80 || hasControl(v) {
			errs[k] = "is not valid"
		}
	}
	if a.Email == "" {
		errs["email"] = "is required"
	} else if addr, err := mail.ParseAddress(a.Email); err != nil || addr.Address != a.Email || len(a.Email) > 254 || !strings.Contains(a.Email[strings.LastIndex(a.Email, "@"):], ".") || hasControl(a.Email) {
		errs["email"] = "must be a valid email address"
	}
	if a.Phone != "" && !phoneRe.MatchString(a.Phone) {
		errs["phone"] = "must be a valid phone number"
	}
	if len([]rune(a.Location)) > 120 || hasControl(a.Location) {
		errs["location"] = "is not valid"
	}
	if len([]rune(a.Note)) > 5000 {
		errs["cover_note"] = "is too long"
	}
	return a, errs
}

func emailKey(tenant uuid.UUID, email string) string {
	sum := sha256.Sum256([]byte(tenant.String() + "|" + email))
	return "apply:email:" + hex.EncodeToString(sum[:16])
}

// PublicApply handles POST /public/{tenantSlug}/vacancies/{id}/apply (multipart, CV required).
func PublicApply(ctx contractshttp.Context) contractshttp.Response {
	id, err := routeUUID(ctx, "id", "Vacancy")
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenant := core.TenantID(ctx)
	db := dbFor(ctx)
	if _, err := openVacancy(ctx, db, tenant, id); err == sql.ErrNoRows {
		return core.Fail(ctx, core.ErrNotFound("Vacancy"))
	} else if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	form, unknown, err := files.ParseForm(ctx.Request().Origin(), files.FormSpec{FileField: "cv", MaxFile: files.CV.MaxBytes, Allowed: applyFields,
		FieldMax: map[string]int64{"cover_note": 6000}})
	if err != nil {
		return core.Fail(ctx, uploadError(err))
	}
	for _, h := range honeypotFields {
		if strings.TrimSpace(form.Fields[h]) != "" {
			return applyReceived(ctx)
		}
	}
	if len(unknown) > 0 {
		return core.Fail(ctx, core.ErrValidation(map[string]string{unknown[0]: "is not a known field"}))
	}
	a, errs := validateApplicant(form.Fields)
	var up *files.Upload
	if form.File == nil {
		errs["cv"] = "is required"
	} else if len(errs) == 0 {
		up, err = files.CV.Check(form.FileName, form.File)
		if err != nil {
			errs["cv"] = err.Error()
		}
	}
	if len(errs) > 0 {
		return core.Fail(ctx, core.ErrValidation(errs))
	}
	if err := core.CheckRate(ctx, emailKey(tenant, a.Email), applyPerEmailPerHour, time.Hour); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.CheckRate(ctx, "apply:vac:"+tenant.String()+":"+id.String(), applyPerVacancyPerHour, time.Hour); err != nil {
		return core.Fail(ctx, err)
	}
	if err := core.CheckRate(ctx, "apply:tenant:"+tenant.String(), applyPerTenantPerDay, 24*time.Hour); err != nil {
		return core.Fail(ctx, err)
	}
	ss, err := loadStages(ctx, db, tenant)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	first, ok := firstOfKind(ss, KindInitial)
	if !ok {
		return core.Fail(ctx, core.ErrInternal(sql.ErrNoRows))
	}
	key, err := files.NewKey(tenant, "recruitment", up.Ext)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	created, err := recordApplication(ctx, db, tenant, id, first.Key, a, key, up)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if created {
		if err := files.Default().Put(ctx, key, up.Data); err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
	}
	return applyReceived(ctx)
}

// recordApplication upserts the candidate (never overwriting stored details) and inserts the
// application. It reports false when this candidate already applied to the vacancy.
func recordApplication(ctx context.Context, db core.DBTX, tenant, vacancy uuid.UUID, stageKey string, a applicant, cvKey string, up *files.Upload) (bool, error) {
	retention := time.Now().UTC().AddDate(0, 0, RetentionDays()).Format("2006-01-02")
	var cand uuid.UUID
	err := db.QueryRowContext(ctx, `INSERT INTO candidates (tenant_id, first_name, last_name, email, phone, location, retention_until)
		VALUES ($1,$2,$3,$4,$5,$6,$7) ON CONFLICT (tenant_id, lower(email)) DO NOTHING RETURNING id`,
		tenant, a.First, a.Last, a.Email, a.Phone, a.Location, retention).Scan(&cand)
	if err == sql.ErrNoRows {
		// known candidate: keep their stored details, only push retention out
		err = db.QueryRowContext(ctx, `UPDATE candidates SET retention_until = greatest(retention_until, $3::date)
			WHERE tenant_id=$1 AND lower(email)=$2 AND anonymised_at IS NULL RETURNING id`, tenant, a.Email, retention).Scan(&cand)
	}
	if err != nil {
		return false, err
	}
	var appID uuid.UUID
	err = db.QueryRowContext(ctx, `INSERT INTO applications (tenant_id, vacancy_id, candidate_id, stage_key, cv_key, cv_ext, cv_sha256, cv_size, cover_note, source)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'careers') ON CONFLICT (tenant_id, vacancy_id, candidate_id) DO NOTHING RETURNING id`,
		tenant, vacancy, cand, stageKey, cvKey, up.Ext, up.SHA256, len(up.Data), a.Note).Scan(&appID)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if _, err := db.ExecContext(ctx, `INSERT INTO application_stage_history (tenant_id, application_id, from_stage, to_stage, actor_name, note) VALUES ($1,$2,NULL,$3,'Applicant','Applied online')`,
		tenant, appID, stageKey); err != nil {
		return false, err
	}
	// no personal data in the audit trail
	audit(ctx, "recruitment.application.create", "application", appID, nil, nil, map[string]any{"stage": stageKey}, map[string]any{"vacancy_id": vacancy.String(), "source": "careers"})
	return true, nil
}

func uploadError(err error) error {
	switch {
	case errors.Is(err, files.ErrTooLarge):
		return core.ErrPayloadTooLarge()
	case errors.Is(err, files.ErrNotMultipart):
		return core.ErrUnsupportedMedia()
	}
	return core.ErrBadRequest("The upload could not be read")
}
