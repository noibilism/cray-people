package core

import (
	"database/sql"
	"encoding/json"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"
)

var roleKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_]{1,40}$`)

var colorRe = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

type brandingDTO struct {
	LogoURL      *string `json:"logo_url" validate:"omitempty,max=500"`
	PrimaryColor *string `json:"primary_color" validate:"omitempty,len=7"`
	AccentColor  *string `json:"accent_color" validate:"omitempty,len=7"`
}

type tenantSettingsDTO struct {
	MFAPolicy       *string   `json:"mfa_policy" validate:"omitempty,oneof=optional required"`
	RetentionDays   *int      `json:"retention_days" validate:"omitempty,min=30,max=3650"`
	WorkingWeek     *[]string `json:"working_week" validate:"omitempty,max=7,dive,oneof=mon tue wed thu fri sat sun"`
	FiscalYearStart *string   `json:"fiscal_year_start" validate:"omitempty,len=5"` // MM-DD
	Currencies      *[]string `json:"currencies" validate:"omitempty,max=20,dive,len=3,uppercase"`
	EmailSender     *string   `json:"email_sender" validate:"omitempty,email,max=254"`
	CareersSlug     *string   `json:"careers_slug" validate:"omitempty,slug"`
}

type patchTenantReq struct {
	Name               *string            `json:"name" validate:"omitempty,notblank,max=120"`
	Branding           *brandingDTO       `json:"branding"`
	Settings           *tenantSettingsDTO `json:"settings"`
	DefaultCurrency    *string            `json:"default_currency" validate:"omitempty,len=3,uppercase"`
	Country            *string            `json:"country" validate:"omitempty,len=2,uppercase"`
	AllowSupportAccess *bool              `json:"allow_support_access"`
}

// GetAdminTenant handles GET /admin/tenant.
func GetAdminTenant(ctx contractshttp.Context) contractshttp.Response {
	p := PrincipalFrom(ctx)
	out, err := tenantView(ctx, p.TenantID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return OK(ctx, out)
}

func tenantView(ctx contractshttp.Context, tid uuid.UUID) (map[string]any, error) {
	db := DBFor(ctx)
	var (
		slug, name, status                  string
		plan, cur, cty                      sql.NullString
		branding, settings, limits, modules []byte
		allow                               bool
		created                             time.Time
	)
	err := db.QueryRowContext(ctx, `SELECT slug, name, status, plan_id, default_currency, country, branding, settings, limits, to_json(modules)::text, allow_support_access, created_at
		FROM tenants WHERE id=$1`, tid).Scan(&slug, &name, &status, &plan, &cur, &cty, &branding, &settings, &limits, &modules, &allow, &created)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT s.id, s.created_at, s.absolute_expires_at, s.impersonation_reason, s.revoked_at, u.email
		FROM sessions s JOIN users u ON u.tenant_id=s.tenant_id AND u.id=s.user_id
		WHERE s.tenant_id=$1 AND s.kind='impersonation' ORDER BY s.created_at DESC LIMIT 20`, tid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	support := []map[string]any{}
	for rows.Next() {
		var id uuid.UUID
		var created, exp time.Time
		var reason, email string
		var revoked sql.NullTime
		if err := rows.Scan(&id, &created, &exp, &reason, &revoked, &email); err != nil {
			return nil, err
		}
		active := !revoked.Valid && exp.After(time.Now())
		support = append(support, map[string]any{"id": id, "started_at": created, "expires_at": exp, "reason": reason, "as_user": email, "active": active, "revoked_at": nullTime(revoked)})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return map[string]any{
		"id": tid, "slug": slug, "name": name, "status": status, "plan": plan.String, "default_currency": cur.String, "country": cty.String,
		"branding": rawJSON(branding), "settings": rawJSON(settings), "limits": rawJSON(limits), "modules": rawJSON(modules),
		"allow_support_access": allow, "created_at": created, "support_sessions": support,
	}, nil
}

func nullTime(t sql.NullTime) any {
	if t.Valid {
		return t.Time
	}
	return nil
}

func validLogoURL(s string) bool {
	if s == "" {
		return true
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	if strings.HasPrefix(s, "/") && !strings.HasPrefix(s, "//") {
		return true
	}
	return u.Scheme == "https" && u.Host != ""
}

// PatchAdminTenant handles PATCH /admin/tenant (name, branding, settings, support access).
func PatchAdminTenant(ctx contractshttp.Context) contractshttp.Response {
	var req patchTenantReq
	if err := Bind(ctx, &req); err != nil {
		return Fail(ctx, err)
	}
	p := PrincipalFrom(ctx)
	fields := map[string]string{}
	if req.Branding != nil {
		if req.Branding.LogoURL != nil && !validLogoURL(*req.Branding.LogoURL) {
			fields["branding.logo_url"] = "must be an https URL or a site-relative path"
		}
		for k, c := range map[string]*string{"branding.primary_color": req.Branding.PrimaryColor, "branding.accent_color": req.Branding.AccentColor} {
			if c != nil && !colorRe.MatchString(*c) {
				fields[k] = "must be a hex colour like #0B2E66"
			}
		}
	}
	if req.Settings != nil && req.Settings.FiscalYearStart != nil {
		if _, err := time.Parse("01-02", *req.Settings.FiscalYearStart); err != nil {
			fields["settings.fiscal_year_start"] = "must be MM-DD"
		}
	}
	if len(fields) > 0 {
		return Fail(ctx, ErrValidation(fields))
	}
	db := DBFor(ctx)
	var branding, settings []byte
	var oldAllow bool
	var oldName string
	if err := db.QueryRowContext(ctx, `SELECT branding, settings, allow_support_access, name FROM tenants WHERE id=$1 FOR UPDATE`, p.TenantID).Scan(&branding, &settings, &oldAllow, &oldName); err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	b, s := parseJSONMap(branding), parseJSONMap(settings)
	if req.Branding != nil {
		setIf(b, "logo_url", req.Branding.LogoURL)
		setIf(b, "primary_color", req.Branding.PrimaryColor)
		setIf(b, "accent_color", req.Branding.AccentColor)
	}
	if req.Settings != nil {
		setIf(s, "mfa_policy", req.Settings.MFAPolicy)
		setIf(s, "retention_days", req.Settings.RetentionDays)
		setIf(s, "working_week", req.Settings.WorkingWeek)
		setIf(s, "fiscal_year_start", req.Settings.FiscalYearStart)
		setIf(s, "currencies", req.Settings.Currencies)
		setIf(s, "email_sender", req.Settings.EmailSender)
		setIf(s, "careers_slug", req.Settings.CareersSlug)
	}
	bj, _ := json.Marshal(b)
	sj, _ := json.Marshal(s)
	_, err := db.ExecContext(ctx, `UPDATE tenants SET name=coalesce($2,name), branding=$3::jsonb, settings=$4::jsonb,
		default_currency=coalesce($5,default_currency), country=coalesce($6,country), allow_support_access=coalesce($7,allow_support_access), updated_at=now() WHERE id=$1`,
		p.TenantID, req.Name, string(bj), string(sj), req.DefaultCurrency, req.Country, req.AllowSupportAccess)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	InvalidateTenantCache(p.TenantID)
	pcache.mu.Lock()
	for k, v := range pcache.m {
		if v.TenantID == p.TenantID {
			delete(pcache.m, k)
		}
	}
	pcache.mu.Unlock()
	sensitive := req.AllowSupportAccess != nil && *req.AllowSupportAccess != oldAllow
	_ = Audit.Record(ctx, AuditEvent{Action: "admin.tenant.update", ObjectType: "tenant", ObjectID: p.TenantID.String(), Sensitive: sensitive,
		Before: map[string]any{"name": oldName, "allow_support_access": oldAllow}, After: req})
	out, err := tenantView(ctx, p.TenantID)
	if err != nil {
		return Fail(ctx, ErrInternal(err))
	}
	return OK(ctx, out)
}

// setIf stores *v under key when v is non-nil.
func setIf[T any](m map[string]any, key string, v *T) {
	if v != nil {
		m[key] = *v
	}
}
