package reports

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"crayhr/app/core"
)

// The analytics blocks of the admin dashboard (headcount history, attrition, recruiting funnel, training heatmap, payroll
// cost) are grouped queries over years of history and change slowly, yet every admin opening the page paid for all of them
// (the recruiting funnel alone is a 10 to 20 ms join over every application and stage change). They are cached for a short
// time per tenant, caller and filter. Live blocks (entities, approvals, attention, provisioning, upcoming, the current
// payroll run) are never cached. The key carries the caller's id and the scope of every permission the block uses, so a
// role change or a different grant is a different key; a hit is served to the same caller only. The cache is off when
// APP_ENV is "test" (tests change data and read it straight back) and when DASHBOARD_CACHE_TTL is 0.

type dashEntry struct {
	at   time.Time
	out  map[string]any
	kpis map[string]any
}

var dashCache = struct {
	sync.Mutex
	m map[string]dashEntry
}{m: map[string]dashEntry{}}

const dashCacheMax = 2000

func dashCacheTTL() time.Duration {
	if cfg := core.AppConfig(); cfg != nil && cfg.Env == "test" {
		return 0
	}
	return core.EnvDuration("DASHBOARD_CACHE_TTL", 30*time.Second)
}

// cachedStep runs a dashboard block through the cache. perms lists every permission the block checks.
func (d *dash) cachedStep(name string, perms []string, out, kpis map[string]any, fn func(out, kpis map[string]any) error) error {
	ttl := dashCacheTTL()
	if ttl <= 0 {
		return fn(out, kpis)
	}
	var kb strings.Builder
	fmt.Fprintf(&kb, "%s|%s|%s|%v|%s|%s|%v", d.tenant, d.p.UserID, name, d.entity, d.from.Format("2006-01-02"), d.to.Format("2006-01-02"), out["currency"])
	for _, p := range perms {
		sc, ok := d.p.ScopeFor(p)
		fmt.Fprintf(&kb, "|%s:%v:%v", p, ok, sc)
	}
	// The same user seen through a support session is a different audience (read-only realm, filtered permissions).
	fmt.Fprintf(&kb, "|pay:%v|imp:%v", d.p.Has(payPerm), d.p.Impersonating)
	key := kb.String()
	now := time.Now()
	dashCache.Lock()
	e, ok := dashCache.m[key]
	dashCache.Unlock()
	if !ok || now.Sub(e.at) > ttl {
		so, sk := map[string]any{"currency": out["currency"]}, map[string]any{}
		if err := fn(so, sk); err != nil {
			return err
		}
		e = dashEntry{at: now, out: so, kpis: sk}
		dashCache.Lock()
		if len(dashCache.m) >= dashCacheMax {
			for k, v := range dashCache.m {
				if now.Sub(v.at) > ttl {
					delete(dashCache.m, k)
				}
			}
			if len(dashCache.m) >= dashCacheMax {
				dashCache.m = map[string]dashEntry{}
			}
		}
		dashCache.m[key] = e
		dashCache.Unlock()
	}
	for k, v := range e.out {
		out[k] = v
	}
	for k, v := range e.kpis {
		kpis[k] = v
	}
	return nil
}
