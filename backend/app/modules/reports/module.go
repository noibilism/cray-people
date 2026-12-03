// Package reports is a stub module owned by its module agent. It compiles, registers
// nothing yet and ships no migrations. Copy the pattern from the content module.
package reports

import (
	"embed"
	"io/fs"

	"github.com/goravel/framework/contracts/route"
)

//go:embed all:migrations
var migrationsFS embed.FS

// Module implements core.Module.
type Module struct{}

// New returns the module.
func New() *Module { return &Module{} }

// Name is the module key (selects the migration number range).
func (*Module) Name() string { return "reports" }

// Migrations returns the embedded migrations directory.
func (*Module) Migrations() fs.FS { return migrationsFS }

// Register mounts the module routes on r (rooted at /api/v1, no auth middleware).
func (*Module) Register(r route.Router) {}
