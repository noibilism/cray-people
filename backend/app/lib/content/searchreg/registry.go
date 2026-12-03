// Package searchreg is the registry that lets modules contribute to the global /search without
// the content module importing them (and without importing core). A module registers a Provider
// from its own package, normally in an init() or in its New():
//
//	searchreg.Register(searchreg.GroupCourses, func(ctx context.Context, db searchreg.DB, q string, limit int) ([]searchreg.Hit, error) { ... })
//
// The content module calls Providers at request time, inside the caller's tenant transaction.
package searchreg

import (
	"context"
	"database/sql"
	"sync"
)

// Group names (keys of the /search response).
const (
	GroupPeople   = "people"
	GroupPolicies = "policies"
	GroupCourses  = "courses"
	GroupNews     = "news"
)

// DB is the subset of core.DBTX a provider needs (kept local so this package is core-free).
type DB interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

// Hit is one search result. Only public, directory-safe fields may be put here.
type Hit struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Href     string `json:"href,omitempty"`
}

// Provider returns at most limit hits for q. The tenant is implied by db (RLS) and providers must
// still filter by tenant. q is user text: providers must bind it as a parameter and escape LIKE wildcards.
type Provider func(ctx context.Context, db DB, tenantID string, q string, limit int) ([]Hit, error)

var (
	mu    sync.RWMutex
	provs = map[string]Provider{}
)

// Register installs (or replaces) the provider of a group.
func Register(group string, p Provider) {
	mu.Lock()
	provs[group] = p
	mu.Unlock()
}

// Get returns the provider of a group (nil when none).
func Get(group string) Provider {
	mu.RLock()
	defer mu.RUnlock()
	return provs[group]
}

// Reset removes every provider (tests).
func Reset() {
	mu.Lock()
	provs = map[string]Provider{}
	mu.Unlock()
}
