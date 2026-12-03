package recruitment

import (
	"context"

	"crayhr/app/core"
)

// SeedOrder places recruitment seeds after people (100) and expenses (400).
func (*Module) SeedOrder() int { return 450 }

// Seed is implemented in seed_data.go.
func (*Module) Seed(ctx context.Context, db core.DBTX, sc core.SeedCtx) error {
	return seedTenant(ctx, db, sc)
}
