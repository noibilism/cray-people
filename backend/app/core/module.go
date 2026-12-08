package core

import (
	"context"
	"io/fs"
	"sort"
	"sync"

	"github.com/google/uuid"
	"github.com/goravel/framework/contracts/route"
)

// Module is the contract every feature package implements (ARCHITECTURE.md section 4).
// Modules are listed ONLY in app/modules/registry.go.
type Module interface {
	// Name is the module key ("people", "payroll", ...). It selects the migration number range.
	Name() string
	// Migrations returns an FS containing a "migrations" directory of NNN_<module>_<what>.sql files.
	Migrations() fs.FS
	// Register adds the module's routes. r is rooted at /api/v1 and carries NO
	// auth middleware: compose groups with core.Me, core.Admin, core.Team, core.Authed, core.Public.
	Register(r route.Router)
}

// Seeder is optionally implemented by modules that load demo data (SEED=true).
// Seed is called once per tenant, inside a transaction with the tenant RLS
// context applied. It must be idempotent (ON CONFLICT DO NOTHING / upsert).
type Seeder interface {
	// SeedOrder orders seeders (core uses 0; people 100; payroll 250; ...). Use the module's migration range start.
	SeedOrder() int
	Seed(ctx context.Context, tx DBTX, sc SeedCtx) error
}

// PermissionProvider is optionally implemented by modules that add permissions
// beyond the core catalogue or want default role grants.
type PermissionProvider interface {
	Permissions() []Permission
	// RoleGrants maps system role keys to extra permissions they should receive.
	RoleGrants() map[string][]string
}

// SeedCtx is passed to Seeder.Seed for one tenant.
type SeedCtx struct {
	Env          string
	TenantID     uuid.UUID
	TenantSlug   string
	Entities     map[string]uuid.UUID // by entity code
	Users        map[string]uuid.UUID // by email
	RoleIDs      map[string]uuid.UUID // by role key
	DemoPassword string
	TOTPSecret   string
	Crypto       *Crypto
	Hasher       *PasswordHasher
}

// moduleRanges are the migration number ranges (ARCHITECTURE.md section 4).
var moduleRanges = map[string][2]int{
	"core":         {0, 49},
	"platform":     {50, 99},
	"people":       {100, 199},
	"timeoff":      {200, 249},
	"payroll":      {250, 349},
	"benefits":     {350, 399},
	"expenses":     {400, 449},
	"recruitment":  {450, 499},
	"performance":  {500, 549},
	"learning":     {550, 599},
	"career":       {600, 649},
	"surveys":      {650, 699},
	"assets":       {700, 749},
	"integrations": {750, 849},
	"reports":      {850, 899},
	"content":      {900, 949},
	"lifecycle":    {950, 999},
}

var (
	modMu   sync.RWMutex
	modules []Module
)

// SetModules registers the module list (called once by app/modules.All wiring).
func SetModules(m []Module) {
	modMu.Lock()
	modules = m
	modMu.Unlock()
	resetModulePerms()
}

// Modules returns the registered modules.
func Modules() []Module {
	modMu.RLock()
	defer modMu.RUnlock()
	out := make([]Module, len(modules))
	copy(out, modules)
	return out
}

func seeders() []Seeder {
	var out []Seeder
	for _, m := range Modules() {
		if s, ok := m.(Seeder); ok {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SeedOrder() < out[j].SeedOrder() })
	return out
}
