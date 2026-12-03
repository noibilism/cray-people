package integrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

const (
	secretsLabel        = "integrations.connector.secrets"
	webhookSecretLabel  = "integrations.webhook.secret"
	connectorCols       = `id, provider, status, mode, settings, coalesce(secrets_enc,''), webhook_enabled, coalesce(webhook_secret_enc,''), connected_at, last_test_at, last_test_ok, last_test_message, last_sync_at, last_webhook_at, version, updated_at`
	providerCallTimeout = 30 * time.Second
)

// connector is one tenant connector row (secrets stay encrypted until buildProvider needs them).
type connector struct {
	ID               uuid.UUID
	Def              *providerDef
	Status, Mode     string
	Settings         map[string]string
	SecretsEnc       string
	WebhookEnabled   bool
	WebhookSecretEnc string
	ConnectedAt      *time.Time
	LastTestAt       *time.Time
	LastTestOK       *bool
	LastTestMsg      string
	LastSyncAt       *time.Time
	LastWebhookAt    *time.Time
	Version          int
	UpdatedAt        time.Time
}

type rowScanner interface{ Scan(...any) error }

func scanConnector(r rowScanner) (*connector, error) {
	var c connector
	var provider string
	var settings []byte
	var ca, ta, sa, wa sql.NullTime
	var ok sql.NullBool
	if err := r.Scan(&c.ID, &provider, &c.Status, &c.Mode, &settings, &c.SecretsEnc, &c.WebhookEnabled, &c.WebhookSecretEnc, &ca, &ta, &ok, &c.LastTestMsg, &sa, &wa, &c.Version, &c.UpdatedAt); err != nil {
		return nil, err
	}
	def, found := lookupProvider(provider)
	if !found {
		return nil, errors.New("integrations: unknown provider in database")
	}
	c.Def = def
	c.Settings = map[string]string{}
	_ = json.Unmarshal(settings, &c.Settings)
	if ca.Valid {
		c.ConnectedAt = &ca.Time
	}
	if ta.Valid {
		c.LastTestAt = &ta.Time
	}
	if sa.Valid {
		c.LastSyncAt = &sa.Time
	}
	if wa.Valid {
		c.LastWebhookAt = &wa.Time
	}
	if ok.Valid {
		c.LastTestOK = &ok.Bool
	}
	return &c, nil
}

// loadConnector returns the connector of a provider, or nil when none exists.
func loadConnector(ctx context.Context, db core.DBTX, tenantID uuid.UUID, provider string) (*connector, error) {
	c, err := scanConnector(db.QueryRowContext(ctx, `SELECT `+connectorCols+` FROM integration_connectors WHERE tenant_id=$1 AND provider=$2`, tenantID, provider))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return c, err
}

// ensureConnectors creates the missing disconnected rows so every provider is listed for every tenant.
func ensureConnectors(ctx context.Context, db core.DBTX, tenantID uuid.UUID) error {
	_, err := db.ExecContext(ctx, `INSERT INTO integration_connectors (tenant_id, provider)
		SELECT $1, p FROM unnest($2::text[]) AS p ON CONFLICT (tenant_id, provider) DO NOTHING`, tenantID, providerIDs())
	return err
}

// decryptSecrets returns the stored credentials of a connector.
func decryptSecrets(tenantID uuid.UUID, enc string) (map[string]string, error) {
	out := map[string]string{}
	if enc == "" {
		return out, nil
	}
	raw, err := core.Svc().Crypto.DecryptString(tenantID, secretsLabel, enc)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func encryptSecrets(tenantID uuid.UUID, secrets map[string]string) (string, error) {
	if len(secrets) == 0 {
		return "", nil
	}
	b, err := json.Marshal(secrets)
	if err != nil {
		return "", err
	}
	return core.Svc().Crypto.EncryptString(tenantID, secretsLabel, string(b))
}

// chooseMode is "live" only when the operator allows it for the provider and credentials exist.
func chooseMode(pc platformConfig, d *providerDef, secrets map[string]string) string {
	if pc.liveAllowed(d) && len(secrets) > 0 {
		return "live"
	}
	return "simulated"
}

type cachedProvider struct {
	p       providers.Provider
	version int
}

var provCache = struct {
	mu sync.Mutex
	m  map[uuid.UUID]cachedProvider
}{m: map[uuid.UUID]cachedProvider{}}

// providerFor returns the (cached) providers.Provider of a stored connector. Simulated
// connectors share one instance so the simulated directory stays coherent across actions.
func providerFor(tenantID uuid.UUID, c *connector, pc platformConfig) (providers.Provider, error) {
	provCache.mu.Lock()
	if cp, ok := provCache.m[c.ID]; ok && cp.version == c.Version {
		provCache.mu.Unlock()
		return cp.p, nil
	}
	provCache.mu.Unlock()
	secrets, err := decryptSecrets(tenantID, c.SecretsEnc)
	if err != nil {
		return nil, err
	}
	p, err := newProvider(c.Def, c.Mode == "live", c.Settings, secrets, pc)
	if err != nil {
		return nil, err
	}
	provCache.mu.Lock()
	if len(provCache.m) > 2000 {
		provCache.m = map[uuid.UUID]cachedProvider{}
	}
	provCache.m[c.ID] = cachedProvider{p: p, version: c.Version}
	provCache.mu.Unlock()
	return p, nil
}

// newProvider builds an adapter for a definition (never cached; used by connect to test credentials).
func newProvider(d *providerDef, live bool, settings, secrets map[string]string, pc platformConfig) (providers.Provider, error) {
	return providers.NewRegistry(registryConfig(d, live, settings, secrets, pc)).Get(d.Registry)
}

// manualProviderFor is the fallback adapter used when a connector is disconnected: every
// operation turns into a manual task for a human.
func manualProviderFor(d *providerDef) providers.Provider {
	return providers.NewManual(d.Registry, d.Name, "")
}

// testProvider runs the adapter's connectivity check with a bounded deadline and classifies the outcome.
func testProvider(ctx context.Context, p providers.Provider) (bool, string) {
	c, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := p.Test(c); err != nil {
		return false, describeProviderError(err)
	}
	return true, ""
}

func describeProviderError(err error) string {
	switch {
	case errors.Is(err, providers.ErrAuth):
		return "The credentials were rejected. Re-authorise the app."
	case errors.Is(err, providers.ErrBlocked):
		return "The address is not on the platform allowlist."
	case errors.Is(err, providers.ErrRateLimited):
		return "The app is rate limiting requests. Try again shortly."
	case errors.Is(err, providers.ErrTransient):
		return "The app could not be reached. Try again shortly."
	}
	return truncate(err.Error(), 300)
}
