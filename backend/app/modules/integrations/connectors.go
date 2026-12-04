package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
)

type webhookOut struct {
	Supported   bool       `json:"supported"`
	Enabled     bool       `json:"enabled"`
	LastEventAt *time.Time `json:"last_event_at"`
}

type appOut struct {
	Provider       string            `json:"provider"`
	Name           string            `json:"name"`
	Description    string            `json:"description"`
	Status         string            `json:"status"`
	Mode           string            `json:"mode"`
	Simulated      bool              `json:"simulated"`
	Manual         bool              `json:"manual"`
	LiveAvailable  bool              `json:"live_available"`
	CredentialsSet bool              `json:"credentials_set"`
	SecretMask     string            `json:"secret_mask,omitempty"`
	Config         map[string]string `json:"config"`
	LastTestAt     *time.Time        `json:"last_test_at"`
	LastTestOK     *bool             `json:"last_test_ok"`
	LastTestMsg    string            `json:"last_test_message"`
	LastSyncAt     *time.Time        `json:"last_sync_at"`
	Failures       int               `json:"failures"`
	Accounts       int               `json:"accounts"`
	Webhook        webhookOut        `json:"webhook"`
}

// failureWindow is how far back failed actions count against a connector's health.
const failureWindow = 30 * 24 * time.Hour

func appView(c *connector, pc platformConfig, failures, accounts int) appOut {
	status := c.Status
	if status == "connected" {
		switch {
		case c.Def.Manual:
			status = "manual"
		case failures > 0:
			status = "failing"
		}
	}
	cfg := c.Settings
	if cfg == nil {
		cfg = map[string]string{}
	}
	out := appOut{
		Provider: c.Def.ID, Name: c.Def.Name, Description: c.Def.Description, Status: status, Mode: c.Mode,
		Simulated: c.Status != "disconnected" && c.Mode == "simulated" && !c.Def.Manual,
		Manual:    c.Def.Manual, LiveAvailable: pc.liveAllowed(c.Def), CredentialsSet: c.SecretsEnc != "", Config: cfg,
		LastTestAt: c.LastTestAt, LastTestOK: c.LastTestOK, LastTestMsg: c.LastTestMsg, LastSyncAt: c.LastSyncAt,
		Failures: failures, Accounts: accounts,
		Webhook: webhookOut{Supported: c.Def.Webhook, Enabled: c.WebhookEnabled, LastEventAt: c.LastWebhookAt},
	}
	if out.CredentialsSet {
		out.SecretMask = "••••••••"
	}
	return out
}

type appCounts struct{ failures, accounts int }

// loadCounts returns recent failed actions and managed accounts per provider (two queries, any number of apps).
func loadCounts(ctx context.Context, db core.DBTX, tenantID uuid.UUID) (map[string]appCounts, error) {
	out := map[string]appCounts{}
	rows, err := db.QueryContext(ctx, `SELECT provider, count(*) FROM integration_actions WHERE tenant_id=$1 AND status='failed' AND created_at > $2 GROUP BY provider`, tenantID, time.Now().Add(-failureWindow))
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			rows.Close()
			return nil, err
		}
		c := out[p]
		c.failures = n
		out[p] = c
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	rows, err = db.QueryContext(ctx, `SELECT provider, count(*) FROM integration_accounts WHERE tenant_id=$1 AND state <> 'deleted' AND verified GROUP BY provider`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		var n int
		if err := rows.Scan(&p, &n); err != nil {
			return nil, err
		}
		c := out[p]
		c.accounts = n
		out[p] = c
	}
	return out, rows.Err()
}

// ListApps handles GET /admin/integrations/apps.
func ListApps(ctx contractshttp.Context) contractshttp.Response {
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	if err := ensureConnectors(ctx, db, tenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	rows, err := db.QueryContext(ctx, `SELECT `+connectorCols+` FROM integration_connectors WHERE tenant_id=$1`, tenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	byID := map[string]*connector{}
	for rows.Next() {
		c, err := scanConnector(rows)
		if err != nil {
			rows.Close()
			return core.Fail(ctx, core.ErrInternal(err))
		}
		byID[c.Def.ID] = c
	}
	rows.Close()
	counts, err := loadCounts(ctx, db, tenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	pc := loadPlatformConfig()
	out := make([]appOut, 0, len(catalogue))
	for _, d := range catalogue {
		c := byID[d.ID]
		if c == nil {
			continue
		}
		n := counts[d.ID]
		out = append(out, appView(c, pc, n.failures, n.accounts))
	}
	var sum struct {
		Accounts, ThisMonth, Failures, ManualOpen int
	}
	for _, n := range counts {
		sum.Accounts += n.accounts
		sum.Failures += n.failures
	}
	now := time.Now().UTC()
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)
	if err := db.QueryRowContext(ctx, `SELECT
		(SELECT count(*) FROM integration_actions WHERE tenant_id=$1 AND status='done' AND finished_at >= $2),
		(SELECT count(*) FROM integration_manual_tasks WHERE tenant_id=$1 AND status='open')`, tenantID, monthStart).Scan(&sum.ThisMonth, &sum.ManualOpen); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.Raw(ctx, 200, map[string]any{
		"data": out,
		"summary": map[string]any{
			"accounts_managed": sum.Accounts, "provisioned_this_month": sum.ThisMonth, "failures": sum.Failures, "manual_open": sum.ManualOpen,
		},
	})
}

type connectReq struct {
	Token   string            `json:"token" validate:"max=20000"`
	Config  map[string]string `json:"config" validate:"max=20,dive,max=400"`
	Secrets map[string]string `json:"secrets" validate:"max=5,dive,max=20000"`
}

func providerFromPath(ctx contractshttp.Context) (*providerDef, error) {
	d, ok := lookupProvider(ctx.Request().Route("provider"))
	if !ok {
		return nil, core.ErrNotFound("Integration")
	}
	return d, nil
}

// Connect handles POST /admin/integrations/apps/{provider}/connect: validates, tests and stores the credentials encrypted.
func Connect(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	var req connectReq
	if err := core.Bind(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	pc := loadPlatformConfig()
	bad := map[string]string{}
	settings := map[string]string{}
	for k, v := range req.Config {
		if !d.allowsSetting(k) {
			bad["config."+k] = "is not a setting of " + d.Name
			continue
		}
		v = strings.TrimSpace(v)
		if msg := validateSettingValue(d, k, v, pc); msg != "" {
			bad["config."+k] = msg
			continue
		}
		if v != "" {
			settings[k] = v
		}
	}
	newSecrets := map[string]string{}
	for k, v := range req.Secrets {
		if !d.allowsSecret(k) {
			bad["secrets."+k] = "is not a credential of " + d.Name
			continue
		}
		if strings.TrimSpace(v) == "" {
			bad["secrets."+k] = "must not be blank"
			continue
		}
		newSecrets[k] = v
	}
	if t := strings.TrimSpace(req.Token); t != "" {
		newSecrets[d.PrimarySecret] = t
	} else if req.Token != "" {
		bad["token"] = "must not be blank"
	}
	if len(bad) > 0 {
		return core.Fail(ctx, core.ErrValidation(bad))
	}

	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	if err := ensureConnectors(ctx, db, tenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	cur, err := loadConnector(ctx, db, tenantID, d.ID)
	if err != nil || cur == nil {
		return core.Fail(ctx, core.ErrInternal(fmt.Errorf("connector row missing: %v", err)))
	}
	// Merge with what is stored: a re-connect that only changes settings keeps the credentials.
	secrets := map[string]string{}
	if cur.Status != "disconnected" {
		old, derr := decryptSecrets(tenantID, cur.SecretsEnc)
		if derr != nil {
			return core.Fail(ctx, core.ErrInternal(derr))
		}
		for k, v := range old {
			secrets[k] = v
		}
		merged := map[string]string{}
		for k, v := range cur.Settings {
			merged[k] = v
		}
		for k, v := range settings {
			merged[k] = v
		}
		for k, v := range req.Config {
			if strings.TrimSpace(v) == "" {
				delete(merged, k)
			}
		}
		settings = merged
	}
	for k, v := range newSecrets {
		secrets[k] = v
	}
	mode := chooseMode(pc, d, secrets)

	// Test before storing. In live mode this reaches the vendor through the SSRF safe client only.
	status, ok, msg := "connected", true, "Simulated adapter reachable"
	if d.Manual {
		msg = "Manual app: provisioning requests become tasks for your team"
	}
	prov, perr := newProvider(d, mode == "live", settings, secrets, pc)
	if perr != nil {
		ok, msg, status = false, describeProviderError(perr), "failing"
	} else if mode == "live" {
		if tok, m := testProvider(ctx, prov); !tok {
			ok, msg, status = false, m, "failing"
			if strings.Contains(m, "credentials were rejected") {
				status = "expired"
			}
		} else {
			msg = "Connection verified"
		}
	} else if !d.Manual {
		if tok, m := testProvider(ctx, prov); !tok {
			ok, msg, status = false, m, "failing"
		}
	}

	enc, err := encryptSecrets(tenantID, secrets)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	sj, _ := json.Marshal(settings)
	p := core.PrincipalFrom(ctx)
	row := db.QueryRowContext(ctx, `UPDATE integration_connectors SET status=$3, mode=$4, settings=$5, secrets_enc=$6,
		connected_at=now(), connected_by=$7, last_test_at=now(), last_test_ok=$8, last_test_message=$9,
		version=version+1, updated_at=now() WHERE tenant_id=$1 AND provider=$2 RETURNING `+connectorCols,
		tenantID, d.ID, status, mode, sj, nullStr(enc), p.UserID, ok, truncate(msg, 500))
	c, err := scanConnector(row)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.connector.connect", ObjectType: "integration_connector", ObjectID: c.ID.String(),
		After: map[string]any{"provider": d.ID, "mode": mode, "status": status, "credentials_set": enc != "", "config_keys": sortedKeys(settings)}, Sensitive: true})
	n := counts(ctx, db, tenantID, d.ID)
	v := appView(c, pc, n.failures, n.accounts)
	return core.OK(ctx, connectOut{appOut: v, Test: map[string]any{"ok": ok, "message": msg}})
}

type connectOut struct {
	appOut
	Test map[string]any `json:"test"`
}

func counts(ctx context.Context, db core.DBTX, tenantID uuid.UUID, provider string) appCounts {
	m, err := loadCounts(ctx, db, tenantID)
	if err != nil {
		return appCounts{}
	}
	return m[provider]
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// TestApp handles POST /admin/integrations/apps/{provider}/test. The body is ignored: the target
// is always the stored connector and the platform allowlist, never caller supplied.
func TestApp(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	c, err := loadConnector(ctx, db, tenantID, d.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if c == nil || c.Status == "disconnected" {
		return core.Fail(ctx, core.ErrConflict("Connect "+d.Name+" before testing it"))
	}
	pc := loadPlatformConfig()
	ok, msg := true, "Simulated adapter reachable"
	if c.Mode == "live" {
		msg = "Connection verified"
	}
	if d.Manual {
		msg = "Manual app: nothing to reach"
	} else {
		p, perr := providerFor(tenantID, c, pc)
		if perr != nil {
			ok, msg = false, describeProviderError(perr)
		} else if tok, m := testProvider(ctx, p); !tok {
			ok, msg = false, m
		}
	}
	status := "connected"
	if !ok {
		status = "failing"
		if strings.Contains(msg, "credentials were rejected") {
			status = "expired"
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE integration_connectors SET status=$3, last_test_at=now(), last_test_ok=$4, last_test_message=$5, updated_at=now() WHERE tenant_id=$1 AND id=$2`,
		tenantID, c.ID, status, ok, truncate(msg, 500)); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.connector.test", ObjectType: "integration_connector", ObjectID: c.ID.String(), After: map[string]any{"provider": d.ID, "ok": ok}})
	return core.OK(ctx, map[string]any{"ok": ok, "message": msg, "provider": d.ID, "mode": c.Mode})
}

// Disconnect handles POST /admin/integrations/apps/{provider}/disconnect: wipes credentials and webhook secrets.
func Disconnect(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	if err := ensureConnectors(ctx, db, tenantID); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	row := db.QueryRowContext(ctx, `UPDATE integration_connectors SET status='disconnected', mode='simulated', secrets_enc=NULL,
		webhook_enabled=false, webhook_token_hash=NULL, webhook_secret_enc=NULL, last_test_ok=NULL, last_test_message='',
		version=version+1, updated_at=now() WHERE tenant_id=$1 AND provider=$2 RETURNING `+connectorCols, tenantID, d.ID)
	c, err := scanConnector(row)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.connector.disconnect", ObjectType: "integration_connector", ObjectID: c.ID.String(), After: map[string]any{"provider": d.ID}, Sensitive: true})
	pc := loadPlatformConfig()
	n := counts(ctx, db, tenantID, d.ID)
	return core.OK(ctx, appView(c, pc, n.failures, n.accounts))
}

// errNotConnected is returned when an action needs a connector that is not connected.
var errNotConnected = errors.New("integration is not connected")
