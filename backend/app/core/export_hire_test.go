package core

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// IssueTestToken stores a fresh invite token for a user without any status check (tests only).
func IssueTestToken(ctx context.Context, db DBTX, tenant, uid uuid.UUID) (string, string, time.Time, error) {
	return issueAuthToken(ctx, db, TenantRef{ID: tenant}, uid, "invite")
}
