package core

import (
	"context"
	"database/sql"
	"sort"
	"strings"
	"sync"

	"github.com/google/uuid"
)

// Permission is one entry of the global permission catalogue ("module:action").
type Permission struct {
	Key         string
	Module      string
	Description string
	Admin       bool // holding it makes the user an "admin" (needs MFA, can enter /admin)
	Sensitive   bool // touches pay, bank or identity data
}

// Role keys (system roles created for every tenant).
const (
	RoleEmployee     = "employee"
	RoleManager      = "manager"
	RoleHRAdmin      = "hr_admin"
	RolePayrollAdmin = "payroll_admin"
	RoleFinance      = "finance"
	RoleITAdmin      = "it_admin"
	RoleRecruiter    = "recruiter"
	RoleTenantOwner  = "tenant_owner"
)

// Self-service (non admin) permissions.
const (
	PermMeAccess   = "me:access"
	PermTeamAccess = "team:access"
)

var corePermissions = []Permission{
	{PermMeAccess, "core", "Use the employee portal", false, false},
	{PermTeamAccess, "core", "Manage direct reports", false, false},
	{"settings", "core", "Tenant settings, entities, roles, users", true, false},
	{"audit:read", "core", "Read the audit log and verify the chain", true, true},
	{"dashboard:read", "core", "Admin dashboard", true, false},
	{"reports:read", "reports", "Reports and exports", true, false},
	{"people:read", "people", "Read employee records", true, false},
	{"people:write", "people", "Create and edit employee records", true, false},
	{"people:reveal", "people", "Reveal masked bank and identity data (audited)", true, true},
	{"timeoff:manage", "timeoff", "Leave policies, adjustments, all requests", true, false},
	{"payroll:read", "payroll", "Read payroll runs, salary structures and lines", true, true},
	{"payroll:run", "payroll", "Create and calculate payroll runs", true, true},
	{"payroll:approve", "payroll", "Approve payroll runs (maker-checker)", true, true},
	{"payroll:pay", "payroll", "Release payroll payments", true, true},
	{"benefits:manage", "benefits", "Benefit plans and enrolments", true, false},
	{"expenses:read", "expenses", "Expense history and statistics", true, false},
	{"expenses:approve", "expenses", "Approve and pay expenses", true, false},
	{"expenses:policy", "expenses", "Expense policy and categories", true, false},
	{"recruit:read", "recruitment", "View vacancies, applications and offers", true, false},
	{"recruit:write", "recruitment", "Move candidates, post vacancies, make offers", true, false},
	{"performance:manage", "performance", "Performance cycles and calibration", true, false},
	{"learning:manage", "learning", "Courses and assignments", true, false},
	{"career:manage", "career", "Career families, levels, competencies and employee mapping", true, false},
	{"surveys:manage", "surveys", "Surveys and results", true, false},
	{"assets:manage", "assets", "Device inventory and assignment", true, false},
	{"lifecycle:manage", "lifecycle", "Onboarding and offboarding", true, false},
	{"integrations:manage", "integrations", "Connectors, access packs, provisioning", true, true},
	{"content:manage", "content", "News, policies and intranet content", true, false},
}

// roleDef is a system role template.
type roleDef struct {
	Key, Name, Description string
	Perms                  []string
}

func allAdminPerms() []string {
	var out []string
	for _, p := range allPermissions() {
		if p.Admin {
			out = append(out, p.Key)
		}
	}
	return out
}

func systemRoles() []roleDef {
	return []roleDef{
		{RoleEmployee, "Employee", "Every employee", []string{PermMeAccess}},
		{RoleManager, "Manager", "People managers", []string{PermMeAccess, PermTeamAccess}},
		{RoleHRAdmin, "HR admin", "HR operations", []string{PermMeAccess, "settings", "dashboard:read", "reports:read", "people:read", "people:write", "people:reveal", "timeoff:manage", "benefits:manage", "recruit:read", "performance:manage", "learning:manage", "career:manage", "surveys:manage", "lifecycle:manage", "content:manage", "audit:read", "expenses:read", "recruit:write"}},
		{RolePayrollAdmin, "Payroll admin", "Prepares payroll", []string{PermMeAccess, "dashboard:read", "reports:read", "people:read", "payroll:read", "payroll:run"}},
		{RoleFinance, "Finance", "Approves and pays", []string{PermMeAccess, "dashboard:read", "reports:read", "payroll:read", "payroll:approve", "payroll:pay", "expenses:read", "expenses:approve", "expenses:policy"}},
		{RoleITAdmin, "IT admin", "Devices and access", []string{PermMeAccess, "dashboard:read", "assets:manage", "integrations:manage", "lifecycle:manage"}},
		{RoleRecruiter, "Recruiter", "Hiring", []string{PermMeAccess, "recruit:read", "recruit:write", "dashboard:read"}},
		{RoleTenantOwner, "Tenant owner", "Full control of the tenant", nil}, // all admin permissions, filled dynamically
	}
}

var (
	permMu       sync.RWMutex
	extraPerms   = map[string]Permission{}
	extraGrants  = map[string][]string{}
	permsFromMod bool
)

// resetModulePerms forgets permissions collected from a previous module list.
func resetModulePerms() {
	permMu.Lock()
	extraPerms = map[string]Permission{}
	extraGrants = map[string][]string{}
	permsFromMod = false
	permMu.Unlock()
}

func collectModulePerms() {
	permMu.Lock()
	defer permMu.Unlock()
	for _, m := range Modules() {
		if pp, ok := m.(PermissionProvider); ok {
			for _, p := range pp.Permissions() {
				extraPerms[p.Key] = p
			}
			for role, perms := range pp.RoleGrants() {
				extraGrants[role] = append(extraGrants[role], perms...)
			}
		}
	}
	permsFromMod = true
}

func allPermissions() []Permission {
	permMu.RLock()
	defer permMu.RUnlock()
	out := append([]Permission(nil), corePermissions...)
	for _, p := range extraPerms {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

// PermissionCatalogue returns the full permission list.
func PermissionCatalogue() []Permission {
	permMu.RLock()
	done := permsFromMod
	permMu.RUnlock()
	if !done {
		collectModulePerms()
	}
	return allPermissions()
}

// IsAdminPermission reports whether holding key makes a user an admin.
func IsAdminPermission(key string) bool {
	for _, p := range PermissionCatalogue() {
		if p.Key == key {
			return p.Admin
		}
	}
	return false
}

func syncPermissions(ctx context.Context, conn *sql.Conn) error {
	for _, p := range PermissionCatalogue() {
		if _, err := conn.ExecContext(ctx, `INSERT INTO permissions (key, module, description, admin, sensitive) VALUES ($1,$2,$3,$4,$5)
			ON CONFLICT (key) DO UPDATE SET module=EXCLUDED.module, description=EXCLUDED.description, admin=EXCLUDED.admin, sensitive=EXCLUDED.sensitive`,
			p.Key, p.Module, p.Description, p.Admin, p.Sensitive); err != nil {
			return err
		}
	}
	return nil
}

// SeedTenantRoles creates (idempotently) the system roles of a tenant and returns role ids by key.
// db must be a tenant transaction for tenantID.
func SeedTenantRoles(ctx context.Context, db DBTX, tenantID uuid.UUID) (map[string]uuid.UUID, error) {
	_ = PermissionCatalogue()
	ids := map[string]uuid.UUID{}
	for _, rd := range systemRoles() {
		perms := append([]string(nil), rd.Perms...)
		if rd.Key == RoleTenantOwner {
			perms = allAdminPerms()
		}
		permMu.RLock()
		perms = append(perms, extraGrants[rd.Key]...)
		permMu.RUnlock()
		var id uuid.UUID
		err := db.QueryRowContext(ctx, `INSERT INTO roles (tenant_id, key, name, description, system) VALUES ($1,$2,$3,$4,true)
			ON CONFLICT (tenant_id, key) DO UPDATE SET updated_at = now() RETURNING id`, tenantID, rd.Key, rd.Name, rd.Description).Scan(&id)
		if err != nil {
			return nil, err
		}
		ids[rd.Key] = id
		for _, p := range perms {
			if _, err := db.ExecContext(ctx, `INSERT INTO role_permissions (tenant_id, role_id, perm) VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, tenantID, id, p); err != nil {
				return nil, err
			}
		}
	}
	return ids, nil
}

// IsValidPermission checks key against the catalogue.
func IsValidPermission(key string) bool {
	for _, p := range PermissionCatalogue() {
		if p.Key == key {
			return true
		}
	}
	return false
}

func normEmail(e string) string { return strings.ToLower(strings.TrimSpace(e)) }
