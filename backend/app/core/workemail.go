package core

import (
	"context"

	"github.com/google/uuid"
)

// WorkEmailService is how the people module asks the mail directory (Google Workspace) about work email
// addresses without depending on the integrations module. The integrations module registers it at start-up.
type WorkEmailService interface {
	// Domain returns the mail domain new addresses are created on and whether a directory is connected.
	Domain(ctx context.Context, db DBTX, tenant uuid.UUID) (domain string, connected bool, err error)
	// Exists reports whether the address is already taken in the directory.
	Exists(ctx context.Context, db DBTX, tenant uuid.UUID, email string) (bool, error)
}

// WorkEmails is set by the integrations module; nil when it is not running.
var WorkEmails WorkEmailService
