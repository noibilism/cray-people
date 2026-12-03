package integrations

import (
	"net"
	"net/url"
	"os"
	"sort"
	"strings"
	"unicode"

	"crayhr/app/lib/providers"
)

// providerDef describes one app the platform can provision into. The contract uses
// the external id (google_workspace, zoho_books, microsoft_365); the providers library
// uses Registry names (google, zoho, microsoft).
type providerDef struct {
	ID          string
	Registry    string
	Name        string
	Description string
	Manual      bool // no provisioning API: every action becomes a manual task
	// PrimarySecret is the registry secret key that the request field "token" maps to.
	PrimarySecret string
	SecretKeys    []string // extra secrets accepted in "secrets"
	SettingKeys   []string // non-secret keys accepted in "config"
	URLKeys       []string // setting keys whose value must be an https URL (never fetched unless allowlisted by the operator)
	Webhook       bool     // inbound webhooks supported
	DefaultKind   string   // default access item kind
}

var catalogue = []providerDef{
	{ID: "google_workspace", Registry: "google", Name: "Google Workspace", Description: "Email, calendar, Drive", PrimarySecret: "service_account_json",
		SettingKeys: []string{"domain", "admin_email", "org_unit_path"}, DefaultKind: "group"},
	{ID: "slack", Registry: "slack", Name: "Slack", Description: "Messaging and channels", PrimarySecret: "token",
		SettingKeys: []string{"team_id", "mode"}, Webhook: true, DefaultKind: "channel"},
	{ID: "jira", Registry: "jira", Name: "Jira and Confluence", Description: "Projects and wiki", PrimarySecret: "scim_token",
		SecretKeys: []string{"admin_token"}, SettingKeys: []string{"org_id", "directory_id", "site_url"}, URLKeys: []string{"site_url"}, Webhook: true, DefaultKind: "group"},
	{ID: "github", Registry: "github", Name: "GitHub", Description: "Code, org and teams", PrimarySecret: "token",
		SettingKeys: []string{"org"}, Webhook: true, DefaultKind: "team"},
	{ID: "gitlab", Registry: "gitlab", Name: "GitLab", Description: "Code and CI", PrimarySecret: "token",
		SettingKeys: []string{"group", "base_url"}, URLKeys: []string{"base_url"}, Webhook: true, DefaultKind: "group"},
	{ID: "zoho_books", Registry: "zoho", Name: "Zoho Books", Description: "Accounting and journals", PrimarySecret: "client_secret",
		SecretKeys: []string{"refresh_token"}, SettingKeys: []string{"client_id", "organization_id", "data_center"}, DefaultKind: "role"},
	{ID: "microsoft_365", Registry: "microsoft", Name: "Microsoft 365", Description: "Email, Teams, SharePoint", PrimarySecret: "client_secret",
		SettingKeys: []string{"tenant_id", "client_id", "usage_location"}, DefaultKind: "group"},
	{ID: "notion", Registry: "notion", Name: "Notion", Description: "Docs and wikis", Manual: true, PrimarySecret: "token", DefaultKind: "group"},
	{ID: "figma", Registry: "figma", Name: "Figma", Description: "Design files", Manual: true, PrimarySecret: "token", SettingKeys: []string{"team_id"}, DefaultKind: "team"},
	{ID: "zoom", Registry: "zoom", Name: "Zoom", Description: "Video meetings", Manual: true, PrimarySecret: "token", SettingKeys: []string{"account_id"}, DefaultKind: "license"},
	{ID: "aws_iam", Registry: "aws_iam", Name: "AWS IAM Identity Center", Description: "Cloud access", Manual: true, PrimarySecret: "token", SettingKeys: []string{"region"}, DefaultKind: "role"},
}

var catalogueByID = func() map[string]*providerDef {
	m := make(map[string]*providerDef, len(catalogue))
	for i := range catalogue {
		m[catalogue[i].ID] = &catalogue[i]
	}
	return m
}()

var catalogueByRegistry = func() map[string]*providerDef {
	m := make(map[string]*providerDef, len(catalogue))
	for i := range catalogue {
		m[catalogue[i].Registry] = &catalogue[i]
	}
	return m
}()

// providerIDs returns the contract provider ids in catalogue order.
func providerIDs() []string {
	out := make([]string, len(catalogue))
	for i, d := range catalogue {
		out[i] = d.ID
	}
	return out
}

func lookupProvider(id string) (*providerDef, bool) {
	d, ok := catalogueByID[id]
	return d, ok
}

func (d *providerDef) allowsSetting(k string) bool {
	for _, s := range d.SettingKeys {
		if s == k {
			return true
		}
	}
	return false
}

func (d *providerDef) isURLKey(k string) bool {
	for _, s := range d.URLKeys {
		if s == k {
			return true
		}
	}
	return false
}

func (d *providerDef) allowsSecret(k string) bool {
	if k == d.PrimarySecret {
		return true
	}
	for _, s := range d.SecretKeys {
		if s == k {
			return true
		}
	}
	return false
}

// platformConfig is the operator-controlled integration configuration (environment only).
type platformConfig struct {
	liveAll   bool
	live      map[string]bool
	extraHost []string
}

func loadPlatformConfig() platformConfig {
	pc := platformConfig{live: map[string]bool{}}
	switch v := strings.ToLower(strings.TrimSpace(os.Getenv("INTEGRATIONS_LIVE"))); v {
	case "", "false", "0", "no", "off":
	case "true", "1", "yes", "on", "*", "all":
		pc.liveAll = true
	default:
		for _, p := range strings.Split(v, ",") {
			if p = strings.TrimSpace(p); p != "" {
				pc.live[p] = true
			}
		}
	}
	for _, h := range strings.Split(os.Getenv("INTEGRATIONS_EXTRA_HOSTS"), ",") {
		if h = strings.ToLower(strings.TrimSpace(h)); h != "" {
			pc.extraHost = append(pc.extraHost, h)
		}
	}
	sort.Strings(pc.extraHost)
	return pc
}

// liveAllowed reports whether the operator permits live calls for a provider.
func (pc platformConfig) liveAllowed(d *providerDef) bool {
	if d.Manual {
		return false
	}
	return pc.liveAll || pc.live[d.ID]
}

func (pc platformConfig) hostAllowed(host string) bool {
	host = strings.ToLower(host)
	for _, h := range pc.extraHost {
		if h == host {
			return true
		}
	}
	return false
}

// validateSettingValue checks one non-secret setting (length, characters, https URL shape).
func validateSettingValue(d *providerDef, key, val string, pc platformConfig) string {
	if len(val) > 200 {
		return "must be at most 200 characters"
	}
	for _, r := range val {
		if unicode.IsControl(r) {
			return "must not contain control characters"
		}
	}
	if !d.isURLKey(key) || val == "" {
		return ""
	}
	u, err := url.Parse(val)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Hostname() == "" {
		return "must be a plain https:// address"
	}
	if badHost(u.Hostname()) && !pc.hostAllowed(u.Hostname()) {
		return "must be a public DNS name, not an IP address or internal host"
	}
	if key == "base_url" && !pc.hostAllowed(u.Hostname()) {
		// The operator decides which self-managed hosts may ever be contacted.
		return "host is not on the platform allowlist"
	}
	return ""
}

// registryConfig builds the providers library config for one connector.
func registryConfig(d *providerDef, live bool, settings, secrets map[string]string, pc platformConfig) providers.Config {
	s := map[string]string{}
	for k, v := range settings {
		s[k] = v
	}
	opts := providers.Options{ExtraAllowedHosts: pc.extraHost}
	if v, ok := s["base_url"]; ok {
		opts.BaseURL = v
		delete(s, "base_url")
	}
	return providers.Config{
		ForceSimulated: !live,
		Providers: map[string]providers.ProviderConfig{
			d.Registry: {Live: live, Settings: s, Secrets: secrets, Options: opts},
		},
	}
}

// badHost rejects IP literals, localhost and single label or internal names: they are never a vendor site.
func badHost(h string) bool {
	h = strings.ToLower(strings.TrimSuffix(h, "."))
	if net.ParseIP(h) != nil || h == "localhost" || !strings.Contains(h, ".") {
		return true
	}
	for _, suf := range []string{".local", ".internal", ".localhost", ".lan", ".home", ".corp"} {
		if strings.HasSuffix(h, suf) {
			return true
		}
	}
	return false
}
