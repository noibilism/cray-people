package integrations

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

type workEmails struct{}

func init() { core.WorkEmails = workEmails{} }

func (workEmails) connector(ctx context.Context, db core.DBTX, tenant uuid.UUID) (*connector, error) {
	c, err := loadConnector(ctx, db, tenant, "google_workspace")
	if err != nil || c == nil || c.Status == "disconnected" {
		return nil, err
	}
	return c, nil
}

func (w workEmails) Domain(ctx context.Context, db core.DBTX, tenant uuid.UUID) (string, bool, error) {
	c, err := w.connector(ctx, db, tenant)
	if err != nil || c == nil {
		return "", false, err
	}
	d := strings.ToLower(strings.TrimSpace(c.Settings["domain"]))
	if d == "" {
		if at := strings.LastIndex(c.Settings["admin_email"], "@"); at >= 0 {
			d = strings.ToLower(strings.TrimSpace(c.Settings["admin_email"][at+1:]))
		}
	}
	return d, true, nil
}

func (w workEmails) Exists(ctx context.Context, db core.DBTX, tenant uuid.UUID, email string) (bool, error) {
	c, err := w.connector(ctx, db, tenant)
	if err != nil || c == nil {
		return false, err
	}
	p, err := providerFor(tenant, c, loadPlatformConfig())
	if err != nil {
		return false, err
	}
	l, ok := p.(providers.UserLookup)
	if !ok {
		return false, nil
	}
	cx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return l.UserExists(cx, email)
}
