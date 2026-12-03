package core

import (
	"context"
	"database/sql"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TenantRef is the minimal tenant record used for resolution.
type TenantRef struct {
	ID     uuid.UUID
	Slug   string
	Name   string
	Status string
}

type tenantCache struct {
	mu     sync.RWMutex
	bySlug map[string]cachedRef
	byID   map[uuid.UUID]cachedRef
	ttl    time.Duration
}

type cachedRef struct {
	ref TenantRef
	at  time.Time
}

var tcache = &tenantCache{bySlug: map[string]cachedRef{}, byID: map[uuid.UUID]cachedRef{}, ttl: 30 * time.Second}

func (c *tenantCache) put(r TenantRef) {
	now := time.Now()
	c.mu.Lock()
	if len(c.bySlug) > 5000 {
		c.bySlug, c.byID = map[string]cachedRef{}, map[uuid.UUID]cachedRef{}
	}
	c.bySlug[r.Slug] = cachedRef{r, now}
	c.byID[r.ID] = cachedRef{r, now}
	c.mu.Unlock()
}

func (c *tenantCache) invalidateID(id uuid.UUID) {
	c.mu.Lock()
	if e, ok := c.byID[id]; ok {
		delete(c.bySlug, e.ref.Slug)
	}
	delete(c.byID, id)
	c.mu.Unlock()
}

// InvalidateTenantCache forgets cached slug/id lookups for a tenant.
func InvalidateTenantCache(id uuid.UUID) { tcache.invalidateID(id) }

// ErrTenantUnknown is returned when no tenant matches.
var ErrTenantUnknown = ErrNotFound("Tenant")

// TenantBySlug resolves a slug (cached 30 s; suspension also invalidates explicitly).
func TenantBySlug(ctx context.Context, slug string) (TenantRef, error) {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if !IsSlug(slug) {
		return TenantRef{}, ErrTenantUnknown
	}
	tcache.mu.RLock()
	e, ok := tcache.bySlug[slug]
	tcache.mu.RUnlock()
	if ok && time.Since(e.at) < tcache.ttl {
		return e.ref, nil
	}
	var ref TenantRef
	err := WithSystemTx(ctx, func(ctx context.Context, db DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id, slug, name, status FROM tenants WHERE lower(slug) = $1`, slug).Scan(&ref.ID, &ref.Slug, &ref.Name, &ref.Status)
	})
	if err != nil {
		if err == sql.ErrNoRows {
			return TenantRef{}, ErrTenantUnknown
		}
		return TenantRef{}, err
	}
	tcache.put(ref)
	return ref, nil
}

// TenantByID resolves a tenant id.
func TenantByID(ctx context.Context, id uuid.UUID) (TenantRef, error) {
	tcache.mu.RLock()
	e, ok := tcache.byID[id]
	tcache.mu.RUnlock()
	if ok && time.Since(e.at) < tcache.ttl {
		return e.ref, nil
	}
	var ref TenantRef
	err := WithSystemTx(ctx, func(ctx context.Context, db DBTX) error {
		return db.QueryRowContext(ctx, `SELECT id, slug, name, status FROM tenants WHERE id = $1`, id).Scan(&ref.ID, &ref.Slug, &ref.Name, &ref.Status)
	})
	if err != nil {
		if err == sql.ErrNoRows {
			return TenantRef{}, ErrTenantUnknown
		}
		return TenantRef{}, err
	}
	tcache.put(ref)
	return ref, nil
}

var reservedHostLabels = map[string]bool{"api": true, "www": true, "app": true, "platform": true, "admin": true, "localhost": true}

// HostSlug extracts the tenant slug from "{slug}.<APP_DOMAIN>" ("" if none).
func HostSlug(host, appDomain string) string {
	host = strings.ToLower(host)
	if i := strings.LastIndex(host, ":"); i > 0 && !strings.Contains(host[i:], "]") {
		host = host[:i]
	}
	appDomain = strings.ToLower(appDomain)
	if appDomain == "" || !strings.HasSuffix(host, "."+appDomain) {
		return ""
	}
	label := strings.TrimSuffix(host, "."+appDomain)
	if strings.Contains(label, ".") || reservedHostLabels[label] || !IsSlug(label) {
		return ""
	}
	return label
}

// RequestedTenantSlug is the slug named by the request host, or by the X-Tenant
// header in dev/test only. It is a hint to cross-check against the token, never an authority.
func RequestedTenantSlug(r *http.Request) string {
	cfg := AppConfig()
	if cfg == nil {
		return ""
	}
	if s := HostSlug(r.Host, cfg.AppDomain); s != "" {
		return s
	}
	if cfg.IsDev() {
		if h := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Tenant"))); IsSlug(h) {
			return h
		}
	}
	return ""
}
