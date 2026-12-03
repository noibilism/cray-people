package core

import (
	"context"

	"github.com/google/uuid"
)

// PlatformPrincipal is an authenticated platform super admin (separate realm).
type PlatformPrincipal struct {
	AdminID     uuid.UUID
	SessionID   uuid.UUID
	Email       string
	Name        string
	MFAVerified bool
}

// PlatformFrom returns the platform principal of ctx (nil if none).
func PlatformFrom(ctx context.Context) *PlatformPrincipal {
	if st := stateFrom(ctx); st != nil {
		return st.Platform
	}
	return nil
}
