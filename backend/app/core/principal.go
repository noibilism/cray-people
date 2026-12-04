package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// TenantInfo is the tenant snapshot attached to a principal.
type TenantInfo struct {
	ID           uuid.UUID
	Slug         string
	Name         string
	Status       string
	Modules      map[string]bool
	Limits       map[string]any
	AllowSupport bool
	MFAPolicy    string
}

// permGrant says where a permission applies: group wide, or only for some entities.
type permGrant struct {
	Group    bool
	Entities map[uuid.UUID]bool
}

// Principal is the authenticated tenant user of a request.
type Principal struct {
	UserID         uuid.UUID
	TenantID       uuid.UUID
	SessionID      uuid.UUID
	Email          string
	Name           string
	EntityID       *uuid.UUID
	Roles          []string
	MFAEnabled     bool
	MFAVerified    bool
	Impersonating  bool
	ImpersonatorID uuid.UUID
	Tenant         *TenantInfo
	grants         map[string]*permGrant
	loadedAt       time.Time
}

// Has reports whether the principal holds perm (any scope).
func (p *Principal) Has(perm string) bool {
	_, ok := p.grants[perm]
	return ok
}

// Permissions returns the permission keys, sorted.
func (p *Principal) Permissions() []string {
	out := make([]string, 0, len(p.grants))
	for k := range p.grants {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// HasRole reports whether the principal has a role key.
func (p *Principal) HasRole(key string) bool {
	for _, r := range p.Roles {
		if r == key {
			return true
		}
	}
	return false
}

// IsAdmin is true when the principal holds any admin permission.
func (p *Principal) IsAdmin() bool {
	for k := range p.grants {
		if IsAdminPermission(k) {
			return true
		}
	}
	return false
}

// Principal returns the authenticated principal from ctx (nil if none).
func PrincipalFrom(ctx context.Context) *Principal {
	if st := stateFrom(ctx); st != nil {
		return st.Principal
	}
	return nil
}

// impersonationDenied are permission prefixes an impersonating super admin can never hold.
var impersonationDenied = []string{"payroll:", "people:reveal", "audit:read"}

func filterForImpersonation(g map[string]*permGrant) {
	for k := range g {
		for _, d := range impersonationDenied {
			if strings.HasPrefix(k, d) {
				delete(g, k)
				break
			}
		}
	}
}

type cachedPrincipal struct {
	p *Principal
}

type principalCache struct {
	mu  sync.RWMutex
	m   map[uuid.UUID]*Principal // by session id
	ttl time.Duration
}

var pcache = &principalCache{m: map[uuid.UUID]*Principal{}}

func (c *principalCache) get(sid uuid.UUID) *Principal {
	if c.ttl <= 0 {
		return nil
	}
	c.mu.RLock()
	p := c.m[sid]
	c.mu.RUnlock()
	if p == nil || time.Since(p.loadedAt) > c.ttl {
		return nil
	}
	return p
}

func (c *principalCache) put(p *Principal) {
	if c.ttl <= 0 {
		return
	}
	p.loadedAt = time.Now()
	c.mu.Lock()
	if len(c.m) > 20000 {
		c.m = map[uuid.UUID]*Principal{}
	}
	c.m[p.SessionID] = p
	c.mu.Unlock()
}

// InvalidateSession drops cached auth state for a session.
func InvalidateSession(sid uuid.UUID) {
	pcache.mu.Lock()
	delete(pcache.m, sid)
	pcache.mu.Unlock()
}

// InvalidateUser drops cached auth state for all sessions of a user (role, lock or status change).
func InvalidateUser(uid uuid.UUID) {
	pcache.mu.Lock()
	for k, p := range pcache.m {
		if p.UserID == uid {
			delete(pcache.m, k)
		}
	}
	pcache.mu.Unlock()
}

// InvalidateTenant drops cached auth state for every session of a tenant (suspension takes effect at once).
func InvalidateTenant(tid uuid.UUID) {
	pcache.mu.Lock()
	for k, p := range pcache.m {
		if p.TenantID == tid {
			delete(pcache.m, k)
		}
	}
	pcache.mu.Unlock()
	tcache.invalidateID(tid)
}

var errSessionInvalid = errors.New("session invalid")

// loadPrincipal loads and validates the session, user, tenant and permissions.
// Every failure maps to the same unauthenticated error for the caller.
func loadPrincipal(ctx context.Context, db DBTX, c *Claims) (*Principal, error) {
	sid, err1 := uuid.Parse(c.SID)
	tid, err2 := uuid.Parse(c.TID)
	uid, err3 := uuid.Parse(c.Subject)
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, errSessionInvalid
	}
	if p := pcache.get(sid); p != nil && p.TenantID == tid && p.UserID == uid {
		return p, nil
	}
	var (
		uStatus, uEmail, uName, sKind, tStatus, tSlug, tName, tPolicy string
		adminLocked, mfaEnabled, sMFA, allowSupport, ended            bool
		lockedUntil, revokedAt                                        sql.NullTime
		absExp                                                        time.Time
		entityID, impBy                                               uuid.NullUUID
		modulesJSON, limitsJSON                                       []byte
	)
	err := db.QueryRowContext(ctx, `
		SELECT u.status, u.email, u.name, u.admin_locked, u.locked_until, u.entity_id, u.mfa_enabled,
		       s.revoked_at, s.absolute_expires_at, s.kind, s.mfa_verified, s.impersonated_by,
		       t.status, t.slug, t.name, to_json(t.modules)::text, t.limits, t.allow_support_access, coalesce(t.settings->>'mfa_policy',''),
		       `+employmentEndedSQL+`
		FROM sessions s
		JOIN users u ON u.tenant_id = s.tenant_id AND u.id = s.user_id
		JOIN tenants t ON t.id = s.tenant_id
		WHERE s.id = $1 AND s.tenant_id = $2 AND s.user_id = $3`, sid, tid, uid).Scan(
		&uStatus, &uEmail, &uName, &adminLocked, &lockedUntil, &entityID, &mfaEnabled,
		&revokedAt, &absExp, &sKind, &sMFA, &impBy,
		&tStatus, &tSlug, &tName, &modulesJSON, &limitsJSON, &allowSupport, &tPolicy, &ended)
	if err != nil {
		return nil, errSessionInvalid
	}
	now := time.Now()
	if revokedAt.Valid || !now.Before(absExp) || uStatus != "active" || adminLocked || tStatus != "active" || ended {
		return nil, errSessionInvalid
	}
	if lockedUntil.Valid && lockedUntil.Time.After(now) {
		return nil, errSessionInvalid
	}
	p := &Principal{
		UserID: uid, TenantID: tid, SessionID: sid, Email: uEmail, Name: uName,
		MFAEnabled: mfaEnabled, MFAVerified: sMFA,
		Impersonating: sKind == "impersonation",
		grants:        map[string]*permGrant{},
	}
	if entityID.Valid {
		e := entityID.UUID
		p.EntityID = &e
	}
	if impBy.Valid {
		p.ImpersonatorID = impBy.UUID
	}
	ti := &TenantInfo{ID: tid, Slug: tSlug, Name: tName, Status: tStatus, Modules: map[string]bool{}, AllowSupport: allowSupport, MFAPolicy: tPolicy}
	for _, m := range parseJSONStrings(modulesJSON) {
		ti.Modules[m] = true
	}
	ti.Limits = parseJSONMap(limitsJSON)
	p.Tenant = ti

	rows, err := db.QueryContext(ctx, `
		SELECT r.key, rp.perm, ur.entity_id
		FROM user_roles ur
		JOIN roles r ON r.tenant_id = ur.tenant_id AND r.id = ur.role_id
		LEFT JOIN role_permissions rp ON rp.tenant_id = r.tenant_id AND rp.role_id = r.id
		WHERE ur.tenant_id = $1 AND ur.user_id = $2`, tid, uid)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seenRole := map[string]bool{}
	for rows.Next() {
		var key string
		var perm sql.NullString
		var ent uuid.NullUUID
		if err := rows.Scan(&key, &perm, &ent); err != nil {
			return nil, err
		}
		if !seenRole[key] {
			seenRole[key] = true
			p.Roles = append(p.Roles, key)
		}
		if !perm.Valid {
			continue
		}
		g := p.grants[perm.String]
		if g == nil {
			g = &permGrant{Entities: map[uuid.UUID]bool{}}
			p.grants[perm.String] = g
		}
		if ent.Valid {
			g.Entities[ent.UUID] = true
		} else {
			g.Group = true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.Strings(p.Roles)
	if p.Impersonating {
		filterForImpersonation(p.grants)
	}
	pcache.put(p)
	return p, nil
}

func parseJSONMap(b []byte) map[string]any {
	m := map[string]any{}
	if len(b) > 0 {
		_ = json.Unmarshal(b, &m)
	}
	return m
}

func parseJSONStrings(b []byte) []string {
	var out []string
	if len(b) > 0 {
		_ = json.Unmarshal(b, &out)
	}
	return out
}
