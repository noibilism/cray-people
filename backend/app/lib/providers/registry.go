package providers

import (
	"sort"
	"sync"
)

// ProviderConfig is the per-provider configuration. Secrets are kept apart
// from Settings so callers can load them from encrypted storage.
type ProviderConfig struct {
	// Live selects the real HTTP adapter. When false (default) the
	// deterministic simulator is used.
	Live     bool
	Settings map[string]string // non-secret: org, domain, team_id, data_center, ...
	Secrets  map[string]string // token, client_secret, service_account_json, ...
	Options  Options
	Sim      SimConfig // used when not live
}

// Config is the registry configuration.
type Config struct {
	// ForceSimulated overrides Live for every provider (dev and E2E default).
	ForceSimulated bool
	Providers      map[string]ProviderConfig
}

// Factory builds a live provider from its config.
type Factory func(ProviderConfig) (Provider, error)

var (
	factoriesMu sync.RWMutex
	factories   = map[string]Factory{
		"google": func(c ProviderConfig) (Provider, error) {
			return NewGoogle(GoogleConfig{ServiceAccountJSON: c.Secrets["service_account_json"], AdminEmail: c.Settings["admin_email"], Domain: c.Settings["domain"], OrgUnitPath: c.Settings["org_unit_path"], Options: c.Options})
		},
		"slack": func(c ProviderConfig) (Provider, error) {
			return NewSlack(SlackConfig{Token: c.Secrets["token"], TeamID: c.Settings["team_id"], Mode: c.Settings["mode"], Options: c.Options})
		},
		"jira": func(c ProviderConfig) (Provider, error) {
			return NewAtlassian(AtlassianConfig{OrgID: c.Settings["org_id"], DirectoryID: c.Settings["directory_id"], SCIMToken: c.Secrets["scim_token"], AdminToken: c.Secrets["admin_token"], Options: c.Options})
		},
		"github": func(c ProviderConfig) (Provider, error) {
			return NewGitHub(GitHubConfig{Token: c.Secrets["token"], Org: c.Settings["org"], Options: c.Options})
		},
		"gitlab": func(c ProviderConfig) (Provider, error) {
			return NewGitLab(GitLabConfig{Token: c.Secrets["token"], Options: c.Options})
		},
		"zoho": func(c ProviderConfig) (Provider, error) {
			return NewZoho(ZohoConfig{ClientID: c.Settings["client_id"], ClientSecret: c.Secrets["client_secret"], RefreshToken: c.Secrets["refresh_token"], OrganizationID: c.Settings["organization_id"], DataCenter: c.Settings["data_center"], Options: c.Options})
		},
		"microsoft": func(c ProviderConfig) (Provider, error) {
			return NewMicrosoft(MicrosoftConfig{TenantID: c.Settings["tenant_id"], ClientID: c.Settings["client_id"], ClientSecret: c.Secrets["client_secret"], UsageLocation: c.Settings["usage_location"], Options: c.Options})
		},
	}
)

// RegisterFactory adds (or replaces) a live provider factory. Call at init time.
func RegisterFactory(name string, f Factory) {
	factoriesMu.Lock()
	factories[name] = f
	factoriesMu.Unlock()
}

// Names lists every known provider name (real, manual and registered).
func Names() []string {
	factoriesMu.RLock()
	defer factoriesMu.RUnlock()
	set := map[string]bool{}
	for k := range factories {
		set[k] = true
	}
	for k := range manualDefs {
		set[k] = true
	}
	out := make([]string, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Registry constructs and caches providers by name.
type Registry struct {
	cfg   Config
	mu    sync.Mutex
	cache map[string]Provider
}

// NewRegistry returns a registry for the given config.
func NewRegistry(cfg Config) *Registry { return &Registry{cfg: cfg, cache: map[string]Provider{}} }

// Get returns the provider for name, constructing it on first use. Manual
// providers are always manual-task providers when live. A name with no
// factory and no manual definition is ErrNotFound.
func (r *Registry) Get(name string) (Provider, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.cache[name]; ok {
		return p, nil
	}
	pc := r.cfg.Providers[name]
	factoriesMu.RLock()
	f, hasFactory := factories[name]
	factoriesMu.RUnlock()
	def, isManual := manualDefs[name]
	if !hasFactory && !isManual {
		return nil, newErr(ErrNotFound, name, "registry", "unknown provider")
	}
	var (
		p   Provider
		err error
	)
	switch {
	case isManual && !hasFactory:
		p = NewManual(name, def[0], def[1])
	case r.cfg.ForceSimulated || !pc.Live:
		sc := pc.Sim
		sc.Provider = name
		p = NewSimulated(sc)
	default:
		p, err = f(pc)
		if err != nil {
			return nil, err
		}
	}
	r.cache[name] = p
	return p, nil
}

// Capabilities returns static capabilities used by the planner.
func (r *Registry) Capabilities() map[string]Capabilities {
	out := map[string]Capabilities{}
	for _, n := range Names() {
		if p, err := r.Get(n); err == nil {
			out[n] = p.Capabilities()
		}
	}
	return out
}
