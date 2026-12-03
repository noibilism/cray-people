// Package platform is the SaaS operator console (super admin realm): separate
// login with mandatory MFA, tenant lifecycle, plans, usage, health and audited
// read-only impersonation. It never reads payroll, salary or bank data.
package platform

import (
	"context"
	"embed"
	"io/fs"
	"os"
	"strings"

	"github.com/goravel/framework/contracts/route"

	"crayhr/app/core"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module, core.GlobalSeeder.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// Name is the module key.
func (*Module) Name() string { return "platform" }

// Migrations returns the embedded migrations.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts /platform/... on r (rooted at /api/v1).
func (*Module) Register(r route.Router) {
	// public, unauthenticated platform auth endpoints
	auth := r.Prefix("/platform/auth")
	auth.Post("/login", Login)
	auth.Post("/mfa/verify", MFAVerify)
	auth.Post("/refresh", Refresh)
	auth.Post("/logout", Logout)
	auth.Post("/password/reset", PasswordReset)

	// MFA enrolment: step token (first login) or authenticated session
	mfa := r.Prefix("/platform/auth/mfa").Middleware(optionalMW{})
	mfa.Post("/enroll", MFAEnrol)
	mfa.Post("/confirm", MFAConfirm)

	// everything else: authenticated super admin with a verified MFA session
	p := r.Prefix("/platform").Middleware(RequirePlatform())
	p.Get("/auth/me", Me)
	p.Get("/tenants", ListTenants)
	p.Post("/tenants", CreateTenant)
	p.Get("/tenants/{id}", GetTenant)
	p.Patch("/tenants/{id}", PatchTenant)
	p.Post("/tenants/{id}/suspend", Lifecycle("suspend"))
	p.Post("/tenants/{id}/reactivate", Lifecycle("reactivate"))
	p.Post("/tenants/{id}/schedule-deletion", Lifecycle("schedule-deletion"))
	p.Post("/tenants/{id}/cancel-deletion", Lifecycle("cancel-deletion"))
	p.Post("/tenants/{id}/invite-admin", InviteAdmin)
	p.Get("/tenants/{id}/usage", Usage)
	p.Post("/tenants/{id}/impersonate", Impersonate)
	p.Get("/plans", ListPlans)
	p.Post("/plans", CreatePlan)
	p.Patch("/plans/{id}", PatchPlan)
	p.Get("/audit", ListAudit)
	p.Get("/audit/verify", VerifyAudit)
	p.Get("/admins", ListAdmins)
	p.Post("/admins", CreateAdmin)
	p.Get("/health", Health)
}

const defaultSuperEmail = "super@cray-platform.test"

// SeedGlobal creates the demo platform super admin (SEED=true; refuses production without explicit secrets).
func (*Module) SeedGlobal(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	email := strings.ToLower(os.Getenv("SEED_PLATFORM_EMAIL"))
	if email == "" {
		email = defaultSuperEmail
	}
	hash, err := sc.Hasher.Hash(sc.DemoPassword)
	if err != nil {
		return err
	}
	enc, err := sc.Crypto.EncryptString(cryptoID, mfaLabel, sc.TOTPSecret)
	if err != nil {
		return err
	}
	_, err = db.ExecContext(ctx, `INSERT INTO platform_admins (email, name, password_hash, status, mfa_enabled, mfa_secret_enc) VALUES ($1,'Platform Super Admin',$2,'active',true,$3)
		ON CONFLICT (lower(email)) DO NOTHING`, email, hash, enc)
	return err
}
