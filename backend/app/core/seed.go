package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
)

// GlobalSeeder is optionally implemented by modules that seed data outside any
// tenant (for example the platform super admin). It runs once, in the system realm,
// before the per-tenant seeders.
type GlobalSeeder interface {
	SeedGlobal(ctx context.Context, tx DBTX, sc SeedCtx) error
}

const defaultDevTOTP = "JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP"

type seedEntity struct{ Code, Name, Legal, Country, Currency, TZ string }

type seedUser struct {
	Email, Name string
	Roles       []string
	Entity      string
	Manager     string
}

type seedTenant struct {
	Slug, Name, Country, Currency string
	Entities                      []seedEntity
	Users                         []seedUser
}

var seedTenants = []seedTenant{
	{Slug: "cray", Name: "Cray Group", Country: "NG", Currency: "NGN",
		Entities: []seedEntity{
			{"GPAY", "GPay Instant Solutions", "GPay Instant Solutions Limited", "NG", "NGN", "Africa/Lagos"},
			{"BLOC", "Bloc MFB", "Bloc Microfinance Bank Limited", "NG", "NGN", "Africa/Lagos"},
			{"ERL", "ERL Payments", "ERL Payments Limited", "NG", "NGN", "Africa/Lagos"},
			{"MAMLAKA", "Mamlaka", "Mamlaka Limited", "KE", "KES", "Africa/Nairobi"},
			{"GACCEL", "Global Accelerex", "Global Accelerex Limited", "GH", "GHS", "Africa/Accra"},
			{"UVA", "UVA Global", "UVA Global Inc.", "CA", "CAD", "America/Toronto"},
		},
		Users: []seedUser{
			{"owner@cray.test", "Cray Owner", []string{RoleTenantOwner}, "GPAY", ""},
			{"amina.okafor@cray.test", "Amina Okafor", []string{RoleHRAdmin}, "GPAY", ""},
			{"kwame.mensah@cray.test", "Kwame Mensah", []string{RoleManager}, "GACCEL", ""},
			{"tunde.bello@cray.test", "Tunde Bello", nil, "GACCEL", "kwame.mensah@cray.test"},
			{"ngozi.amadi@cray.test", "Ngozi Amadi", []string{RoleFinance}, "BLOC", ""},
			{"chidi.eze@cray.test", "Chidi Eze", []string{RoleITAdmin}, "GPAY", ""},
		}},
	{Slug: "acme", Name: "Acme Holdings", Country: "GB", Currency: "GBP",
		Entities: []seedEntity{
			{"ACME-NG", "Acme Nigeria", "Acme Nigeria Limited", "NG", "NGN", "Africa/Lagos"},
			{"ACME-UK", "Acme UK", "Acme UK Ltd", "GB", "GBP", "Europe/London"},
		},
		Users: []seedUser{
			{"admin@acme.test", "Acme Admin", []string{RoleTenantOwner}, "ACME-UK", ""},
			{"jane.doe@acme.test", "Jane Doe", nil, "ACME-UK", "admin@acme.test"},
		}},
}

var seedPlans = []struct {
	ID, Name string
	Limits   string
}{
	{"starter", "Starter", `{"max_employees": 50}`},
	{"growth", "Growth", `{"max_employees": 500}`},
	{"enterprise", "Enterprise", `{"max_employees": 10000}`},
}

var seedDepartments = [][2]string{{"ENG", "Engineering"}, {"PROD", "Product"}, {"FIN", "Finance"}, {"PEO", "People and Culture"}, {"OPS", "Operations"}, {"CMP", "Compliance"}, {"CS", "Customer Success"}, {"SAL", "Sales"}}

// seedSubDepartments is the demo hierarchy under the root departments above: {code, name, parent code}. Parents come
// before their children. Codes and names stay unique so name lookups in the demo data are never ambiguous.
var seedSubDepartments = [][3]string{
	{"FIN-ACC", "Accounts", "FIN"}, {"FIN-SET", "Settlements", "FIN"}, {"FIN-REC", "Recon", "FIN"},
	{"FIN-ACC-AP", "Accounts Payable", "FIN-ACC"}, {"FIN-ACC-AR", "Accounts Receivable", "FIN-ACC"},
	{"ENG-PLAT", "Platform Engineering", "ENG"}, {"ENG-APPS", "Mobile and Web", "ENG"}, {"ENG-SRE", "DevOps and SRE", "ENG"}, {"ENG-QA", "Quality Assurance", "ENG"},
	{"ENG-PLAT-PAY", "Payments Core", "ENG-PLAT"}, {"ENG-PLAT-LED", "Ledger", "ENG-PLAT"},
	{"PROD-DES", "Product Design", "PROD"}, {"PROD-PM", "Product Management", "PROD"},
	{"PEO-TA", "Talent Acquisition", "PEO"}, {"PEO-OPS", "People Operations", "PEO"},
	{"OPS-PAY", "Payouts", "OPS"}, {"OPS-TRE", "Treasury and Liquidity", "OPS"},
	{"CMP-AML", "AML and Sanctions", "CMP"}, {"CMP-RISK", "Risk", "CMP"},
	{"CS-T1", "Tier 1 Support", "CS"}, {"CS-T2", "Tier 2 Support", "CS"},
	{"SAL-PART", "Partnerships", "SAL"}, {"SAL-DIR", "Direct Sales", "SAL"},
}

// SeedSubDepartmentCodes lists the child codes of a root demo department (direct children only), for the people seed.
func SeedSubDepartmentCodes(parent string) []string {
	var out []string
	for _, d := range seedSubDepartments {
		if d[2] == parent {
			out = append(out, d[0])
		}
	}
	return out
}

var seedLocations = [][4]string{{"LOS-HQ", "Lagos HQ", "Lagos", "NG"}, {"NBO", "Nairobi Office", "Nairobi", "KE"}, {"ACC", "Accra Office", "Accra", "GH"}, {"YYZ", "Toronto Office", "Toronto", "CA"}}

// RunSeed loads deterministic demo data. Idempotent. Refuses production unless SEED_PROD=true.
func RunSeed(ctx context.Context) error {
	s := Svc()
	cfg := s.Cfg
	if cfg.IsProd() && !cfg.SeedProd {
		return errors.New("refusing to seed in production (set SEED_PROD=true to override)")
	}
	pw := cfg.SeedDemoPassword
	totp := cfg.DevTOTPSecret
	if cfg.IsProd() {
		if pw == "" || totp == "" {
			return errors.New("SEED_DEMO_PASSWORD and SEED_TOTP_SECRET must be set to seed in production")
		}
	}
	if pw == "" {
		pw = "CrayDemo#2025!"
	}
	if totp == "" {
		totp = defaultDevTOTP
	}
	if err := ValidatePasswordPolicy(pw, ""); err != nil {
		return fmt.Errorf("SEED_DEMO_PASSWORD: %w", err)
	}
	hash, err := s.Hasher.Hash(pw)
	if err != nil {
		return err
	}
	_ = PermissionCatalogue()

	base := SeedCtx{Env: cfg.Env, DemoPassword: pw, TOTPSecret: totp, Crypto: s.Crypto, Hasher: s.Hasher}

	// Global: plans, then module globals (platform super admin).
	if err := WithSystemTx(ctx, func(c context.Context, db DBTX) error {
		for _, p := range seedPlans {
			if _, err := db.ExecContext(c, `INSERT INTO plans (id, name, limits, modules) VALUES ($1,$2,$3::jsonb,$4) ON CONFLICT (id) DO NOTHING`, p.ID, p.Name, p.Limits, allModuleNames()); err != nil {
				return err
			}
		}
		for _, m := range Modules() {
			if g, ok := m.(GlobalSeeder); ok {
				if err := g.SeedGlobal(c, db, base); err != nil {
					return fmt.Errorf("%s global seed: %w", m.Name(), err)
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}

	for _, t := range seedTenants {
		sc, err := seedOneTenant(ctx, t, base, hash)
		if err != nil {
			return fmt.Errorf("seed tenant %s: %w", t.Slug, err)
		}
		for _, sd := range seeders() {
			if err := WithTenantTx(ctx, sc.TenantID, func(c context.Context, db DBTX) error {
				return sd.Seed(c, db, sc)
			}); err != nil {
				return fmt.Errorf("seed tenant %s module %T: %w", t.Slug, sd, err)
			}
		}
	}
	analyzeAfterSeed(ctx)
	Log().Info("seed complete", "tenants", len(seedTenants))
	return nil
}

// analyzeAfterSeed refreshes planner statistics after the bulk load. Without it a freshly seeded database has no
// statistics until autovacuum catches up, and the planner picks nested loops over million-row estimates of 1 (one
// dashboard query took 2.3 s instead of 12 ms). Best effort: uses the owner connection (ANALYZE skips tables the
// role does not own) and never fails the seed.
func analyzeAfterSeed(ctx context.Context) {
	db, err := OwnerPool()
	if err != nil || db == nil {
		db = Pool()
	}
	if db == nil {
		return
	}
	if _, err := db.ExecContext(ctx, `ANALYZE`); err != nil {
		Log().Warn("post-seed ANALYZE failed", "error", err.Error())
	}
}

// RunBootstrapPlatform is the production first-run command (`crayhr bootstrap-platform`). It loads only the
// subscription plans and the platform super admin, never the demo tenants, users or payroll data that RunSeed
// creates. Required: SEED_PLATFORM_EMAIL, SEED_DEMO_PASSWORD (the initial password, policy checked) and
// SEED_TOTP_SECRET (base32, enrols the admin's authenticator). Idempotent: an existing admin is left untouched.
func RunBootstrapPlatform(ctx context.Context) error {
	s := Svc()
	cfg := s.Cfg
	if strings.TrimSpace(os.Getenv("SEED_PLATFORM_EMAIL")) == "" {
		return errors.New("SEED_PLATFORM_EMAIL must be set to bootstrap the platform admin")
	}
	if cfg.SeedDemoPassword == "" || cfg.DevTOTPSecret == "" {
		return errors.New("SEED_DEMO_PASSWORD (initial password) and SEED_TOTP_SECRET (base32) must be set to bootstrap the platform admin")
	}
	if err := ValidatePasswordPolicy(cfg.SeedDemoPassword, ""); err != nil {
		return fmt.Errorf("SEED_DEMO_PASSWORD: %w", err)
	}
	_ = PermissionCatalogue()
	base := SeedCtx{Env: cfg.Env, DemoPassword: cfg.SeedDemoPassword, TOTPSecret: cfg.DevTOTPSecret, Crypto: s.Crypto, Hasher: s.Hasher}
	return WithSystemTx(ctx, func(c context.Context, db DBTX) error {
		for _, p := range seedPlans {
			if _, err := db.ExecContext(c, `INSERT INTO plans (id, name, limits, modules) VALUES ($1,$2,$3::jsonb,$4) ON CONFLICT (id) DO NOTHING`, p.ID, p.Name, p.Limits, allModuleNames()); err != nil {
				return err
			}
		}
		for _, m := range Modules() {
			if g, ok := m.(GlobalSeeder); ok {
				if err := g.SeedGlobal(c, db, base); err != nil {
					return fmt.Errorf("%s global seed: %w", m.Name(), err)
				}
			}
		}
		return nil
	})
}

func allModuleNames() []string {
	names := make([]string, 0, len(moduleRanges))
	for k := range moduleRanges {
		if k != "core" && k != "platform" {
			names = append(names, k)
		}
	}
	return names
}

func seedOneTenant(ctx context.Context, t seedTenant, base SeedCtx, hash string) (SeedCtx, error) {
	sc := base
	sc.TenantSlug = t.Slug
	sc.Entities = map[string]uuid.UUID{}
	sc.Users = map[string]uuid.UUID{}
	// Tenant row (system realm).
	err := WithSystemTx(ctx, func(c context.Context, db DBTX) error {
		return db.QueryRowContext(c, `INSERT INTO tenants (slug, name, plan_id, modules, country, default_currency, allow_support_access, limits, branding)
			VALUES ($1,$2,'enterprise',$3,$4,$5,$6,'{"max_employees": 10000}'::jsonb,'{"primary_color":"#0B2E66","accent_color":"#F6CD58"}'::jsonb)
			ON CONFLICT ((lower(slug))) DO UPDATE SET name=EXCLUDED.name RETURNING id`,
			t.Slug, t.Name, allModuleNames(), t.Country, t.Currency, t.Slug == "cray").Scan(&sc.TenantID)
	})
	if err != nil {
		return sc, err
	}
	err = WithTenantTx(ctx, sc.TenantID, func(c context.Context, db DBTX) error {
		roles, err := SeedTenantRoles(c, db, sc.TenantID)
		if err != nil {
			return err
		}
		sc.RoleIDs = roles
		for _, e := range t.Entities {
			var id uuid.UUID
			if err := db.QueryRowContext(c, `INSERT INTO entities (tenant_id, code, name, legal_name, country, currency, timezone) VALUES ($1,$2,$3,$4,$5,$6,$7)
				ON CONFLICT (tenant_id, code) DO UPDATE SET name=EXCLUDED.name RETURNING id`, sc.TenantID, e.Code, e.Name, e.Legal, e.Country, e.Currency, e.TZ).Scan(&id); err != nil {
				return err
			}
			sc.Entities[e.Code] = id
		}
		first := t.Entities[0].Code
		for _, d := range seedDepartments {
			if _, err := db.ExecContext(c, `INSERT INTO departments (tenant_id, code, name) VALUES ($1,$2,$3) ON CONFLICT (tenant_id, code) DO NOTHING`, sc.TenantID, d[0], d[1]); err != nil {
				return err
			}
			if _, err := db.ExecContext(c, `INSERT INTO cost_centres (tenant_id, entity_id, code, name) VALUES ($1,$2,$3,$4) ON CONFLICT (tenant_id, code) DO NOTHING`, sc.TenantID, sc.Entities[first], "CC-"+d[0], d[1]); err != nil {
				return err
			}
		}
		for _, d := range seedSubDepartments {
			if _, err := db.ExecContext(c, `INSERT INTO departments (tenant_id, code, name, parent_id) VALUES ($1,$2,$3,(SELECT id FROM departments WHERE tenant_id=$1 AND code=$4))
				ON CONFLICT (tenant_id, code) DO UPDATE SET parent_id = COALESCE(departments.parent_id, EXCLUDED.parent_id)`, sc.TenantID, d[0], d[1], d[2]); err != nil {
				return err
			}
		}
		for i := 1; i <= 8; i++ {
			if _, err := db.ExecContext(c, `INSERT INTO grades (tenant_id, code, name, level) VALUES ($1,$2,$3,$4) ON CONFLICT (tenant_id, code) DO NOTHING`, sc.TenantID, fmt.Sprintf("G%d", i), fmt.Sprintf("Grade %d", i), i); err != nil {
				return err
			}
		}
		for _, l := range seedLocations {
			if _, err := db.ExecContext(c, `INSERT INTO locations (tenant_id, code, name, city, country) VALUES ($1,$2,$3,$4,$5) ON CONFLICT (tenant_id, code) DO NOTHING`, sc.TenantID, l[0], l[1], l[2], l[3]); err != nil {
				return err
			}
		}
		for _, u := range t.Users {
			mfaEnc := ""
			roles := append([]string{RoleEmployee}, u.Roles...)
			admin := false
			for _, r := range u.Roles {
				for _, sr := range systemRoles() {
					if sr.Key == r {
						for _, p := range sr.Perms {
							admin = admin || IsAdminPermission(p)
						}
						admin = admin || r == RoleTenantOwner
					}
				}
			}
			if admin {
				if mfaEnc, err = sc.Crypto.EncryptString(sc.TenantID, mfaSecretLabel, sc.TOTPSecret); err != nil {
					return err
				}
			}
			var id uuid.UUID
			err := db.QueryRowContext(c, `INSERT INTO users (tenant_id, email, name, password_hash, status, entity_id, password_changed_at, mfa_enabled, mfa_secret_enc, mfa_enrolled_at)
				VALUES ($1,$2,$3,$4,'active',$5,now(),$6,NULLIF($7,''),CASE WHEN $6 THEN now() END)
				ON CONFLICT (tenant_id, lower(email)) DO UPDATE SET name=EXCLUDED.name RETURNING id`,
				sc.TenantID, u.Email, u.Name, hash, sc.Entities[u.Entity], admin, mfaEnc).Scan(&id)
			if err != nil {
				return err
			}
			sc.Users[u.Email] = id
			for _, r := range roles {
				if _, err := db.ExecContext(c, `INSERT INTO user_roles (tenant_id, user_id, role_id) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, sc.TenantID, id, sc.RoleIDs[r]); err != nil {
					return err
				}
			}
		}
		for _, u := range t.Users {
			if u.Manager != "" {
				if _, err := db.ExecContext(c, `UPDATE users SET manager_user_id=$3 WHERE tenant_id=$1 AND id=$2`, sc.TenantID, sc.Users[u.Email], sc.Users[u.Manager]); err != nil {
					return err
				}
			}
		}
		return nil
	})
	return sc, err
}
