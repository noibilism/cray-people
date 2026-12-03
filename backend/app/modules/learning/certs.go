package learning

import (
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/talent"
)

// MyCertificate handles GET /me/certificates/{id}: the PDF of one of my own certificates. Someone
// else's certificate, a revoked one or an unknown id are all a plain 404.
func MyCertificate(ctx contractshttp.Context) contractshttp.Response {
	id, err := talent.ParamUUID(ctx, "id", "Certificate")
	if err != nil {
		return core.Fail(ctx, err)
	}
	emp, err := talent.CurrentEmployee(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var code, title, holder string
	var issued time.Time
	var exp *time.Time
	err = core.DBFor(ctx).QueryRowContext(ctx, `SELECT code, course_title, holder_name, issued_at, expires_at FROM learn_certificates
		WHERE tenant_id=$1 AND id=$2 AND employee_id=$3 AND revoked_at IS NULL`, core.TenantID(ctx), id, emp.ID).Scan(&code, &title, &holder, &issued, &exp)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Certificate"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ref, err := core.TenantByID(ctx, core.TenantID(ctx))
	if err != nil {
		return core.Fail(ctx, err)
	}
	pdf := CertificatePDF(ref.Name, holder, title, code, issued, exp, ref.Slug)
	return core.Bytes(ctx, 200, "application/pdf", pdf).
		Header("Content-Disposition", `attachment; filename="certificate-`+code+`.pdf"`).
		Header("X-Content-Type-Options", "nosniff").
		Header("Cache-Control", "private, no-store")
}

// CertificatePDF renders the certificate. Text is Latin-1 only (see talent.SimplePDF).
func CertificatePDF(org, holder, course, code string, issued time.Time, exp *time.Time, slug string) []byte {
	valid := "No expiry"
	if exp != nil {
		valid = "Valid until " + exp.Format("2 January 2006")
	}
	return talent.SimplePDF("Certificate of Completion", []talent.PDFLine{
		{Text: org, Size: 16, Bold: false, Y: 500},
		{Text: "Certificate of Completion", Size: 34, Bold: true, Y: 440},
		{Text: "This certifies that", Size: 14, Y: 390},
		{Text: holder, Size: 30, Bold: true, Y: 340},
		{Text: "has successfully completed", Size: 14, Y: 295},
		{Text: course, Size: 24, Bold: true, Y: 250},
		{Text: "Issued " + issued.Format("2 January 2006") + "  |  " + valid, Size: 12, Y: 190},
		{Text: "Verification code " + code, Size: 12, Bold: true, Y: 120},
		{Text: "Verify at /api/v1/public/" + slug + "/learning/certificates/" + code, Size: 9, Y: 95},
	})
}

// VerifyCertificate handles GET /public/{tenantSlug}/learning/certificates/{code}. No sign in. It is
// rate limited per address, answers 404 for anything that is not a known code (malformed codes
// included, so the response does not teach the format) and shows only a masked name, the course and
// the dates.
func VerifyCertificate(ctx contractshttp.Context) contractshttp.Response {
	code, ok := NormalizeCode(ctx.Request().Route("code"))
	if !ok {
		return core.Fail(ctx, core.ErrNotFound("Certificate"))
	}
	var holder, title string
	var issued time.Time
	var exp, revoked *time.Time
	var id uuid.UUID
	err := core.DBFor(ctx).QueryRowContext(ctx, `SELECT id, holder_name, course_title, issued_at, expires_at, revoked_at FROM learn_certificates WHERE tenant_id=$1 AND code=$2`,
		core.TenantID(ctx), code).Scan(&id, &holder, &title, &issued, &exp, &revoked)
	if talent.IsNoRows(err) {
		return core.Fail(ctx, core.ErrNotFound("Certificate"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	status := "valid"
	switch {
	case revoked != nil:
		status = "revoked"
	case exp != nil && !exp.After(time.Now()):
		status = "expired"
	}
	return core.OK(ctx, map[string]any{"valid": status == "valid", "status": status, "code": code, "holder": MaskName(holder), "course_title": title,
		"issued_at": issued.Format("2006-01-02"), "expires_at": dateOrNil(exp)}).
		Header("Cache-Control", "no-store")
}
