package integrations

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	contractshttp "github.com/goravel/framework/contracts/http"

	"crayhr/app/core"
	"crayhr/app/lib/providers"
)

const (
	maxWebhookBody = 256 << 10
	webhookWindow  = 5 * time.Minute
)

type webhookReq struct {
	Secret string `json:"secret" validate:"omitempty,min=32,max=200"`
}

// EnableWebhook handles POST /admin/integrations/apps/{provider}/webhook: creates (or rotates) the
// secret path token and signing secret of the inbound webhook. Both are shown once.
func EnableWebhook(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	if !d.Webhook {
		return core.Fail(ctx, core.ErrValidation(map[string]string{"provider": d.Name + " does not support webhooks"}))
	}
	var req webhookReq
	if err := bindOptional(ctx, &req); err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	c, err := loadConnector(ctx, db, tenantID, d.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if c == nil || c.Status == "disconnected" {
		return core.Fail(ctx, core.ErrConflict("Connect "+d.Name+" before enabling webhooks"))
	}
	token := core.RandomToken(32)
	secret, generated := req.Secret, false
	if secret == "" {
		secret, generated = core.RandomToken(32), true
	}
	enc, err := core.Svc().Crypto.EncryptString(tenantID, webhookSecretLabel, secret)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if _, err := db.ExecContext(ctx, `UPDATE integration_connectors SET webhook_enabled=true, webhook_token_hash=$3, webhook_secret_enc=$4, webhook_rotated_at=now(), updated_at=now()
		WHERE tenant_id=$1 AND id=$2`, tenantID, c.ID, core.SHA256Hex(token), enc); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	ref, err := core.TenantByID(ctx, tenantID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.webhook.enable", ObjectType: "integration_connector", ObjectID: c.ID.String(), Sensitive: true,
		After: map[string]any{"provider": d.ID, "secret_generated": generated}})
	out := map[string]any{
		"provider": d.ID, "path": "/api/v1/public/" + ref.Slug + "/integrations/webhooks/" + d.ID + "/" + token, "token": token,
		"signature": webhookScheme(d.ID),
	}
	if generated {
		out["secret"] = secret
	}
	return core.OK(ctx, out)
}

func webhookScheme(provider string) string {
	switch provider {
	case "slack":
		return "Slack signing secret: X-Slack-Signature and X-Slack-Request-Timestamp (5 minute window)"
	case "github":
		return "GitHub webhook secret: X-Hub-Signature-256 and a unique X-GitHub-Delivery"
	case "gitlab":
		return "GitLab secret token: X-Gitlab-Token"
	}
	return "HMAC-SHA256 over timestamp + \".\" + body in X-Webhook-Signature with X-Webhook-Timestamp (5 minute window)"
}

// DisableWebhook handles DELETE /admin/integrations/apps/{provider}/webhook.
func DisableWebhook(ctx contractshttp.Context) contractshttp.Response {
	d, err := providerFromPath(ctx)
	if err != nil {
		return core.Fail(ctx, err)
	}
	tenantID := core.TenantID(ctx)
	res, err := core.DBFor(ctx).ExecContext(ctx, `UPDATE integration_connectors SET webhook_enabled=false, webhook_token_hash=NULL, webhook_secret_enc=NULL, updated_at=now()
		WHERE tenant_id=$1 AND provider=$2`, tenantID, d.ID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return core.Fail(ctx, core.ErrNotFound("Integration"))
	}
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.webhook.disable", ObjectType: "integration_connector", ObjectID: d.ID, Sensitive: true})
	return core.NoContent(ctx)
}

type normEvent struct {
	Type        string
	DeliveryID  string
	SubjectID   string
	Deactivated bool
	Challenge   string
}

// verifyWebhook checks the provider specific signature and returns the delivery id (replay key).
func verifyWebhook(provider, secret string, h http.Header, body []byte, now time.Time) (string, error) {
	switch provider {
	case "slack":
		if err := providers.VerifySlack(secret, h.Get("X-Slack-Request-Timestamp"), h.Get("X-Slack-Signature"), body, now, webhookWindow); err != nil {
			return "", err
		}
		return "", nil // event id comes from the body
	case "github":
		if err := providers.VerifyGitHub(secret, h.Get("X-Hub-Signature-256"), body); err != nil {
			return "", err
		}
		id := h.Get("X-GitHub-Delivery")
		if id == "" {
			return "", providers.ErrMissingHeader
		}
		return id, nil
	case "gitlab":
		tok := h.Get("X-Gitlab-Token")
		if tok == "" || !core.ConstantTimeEqual(tok, secret) {
			return "", providers.ErrBadSignature
		}
		if id := h.Get("X-Gitlab-Event-UUID"); id != "" {
			return id, nil
		}
		return "sha256:" + core.SHA256Hex(string(body)), nil
	}
	if err := providers.VerifyHMAC(secret, body, h.Get("X-Webhook-Timestamp"), h.Get("X-Webhook-Signature"), now, webhookWindow); err != nil {
		return "", err
	}
	if id := h.Get("X-Webhook-Id"); id != "" {
		return id, nil
	}
	return "sig:" + core.SHA256Hex(h.Get("X-Webhook-Signature")+"|"+h.Get("X-Webhook-Timestamp")), nil
}

func str(m map[string]any, k string) string {
	switch v := m[k].(type) {
	case string:
		return v
	case float64:
		return strings.TrimSuffix(strings.TrimSuffix(jsonNumber(v), ".0"), ".00")
	}
	return ""
}

func jsonNumber(f float64) string {
	b, _ := json.Marshal(f)
	return string(b)
}

func obj(m map[string]any, k string) map[string]any {
	o, _ := m[k].(map[string]any)
	return o
}

// normalize extracts the few facts the platform acts on from a vendor payload. Unknown shapes are accepted and ignored.
func normalize(provider string, h http.Header, body []byte, ev *normEvent) {
	var m map[string]any
	if json.Unmarshal(body, &m) != nil {
		return
	}
	switch provider {
	case "slack":
		if str(m, "type") == "url_verification" {
			ev.Challenge = str(m, "challenge")
			ev.Type = "url_verification"
			return
		}
		ev.DeliveryID = str(m, "event_id")
		e := obj(m, "event")
		ev.Type = str(e, "type")
		if u := obj(e, "user"); u != nil {
			ev.SubjectID = str(u, "id")
			if del, _ := u["deleted"].(bool); del {
				ev.Deactivated = true
			}
		}
	case "github":
		ev.Type = h.Get("X-GitHub-Event")
		if a := str(m, "action"); a != "" {
			ev.Type += "." + a
		}
		if u := obj(obj(m, "membership"), "user"); u != nil {
			ev.SubjectID = str(u, "id")
		}
		ev.Deactivated = ev.Type == "organization.member_removed"
	case "gitlab":
		ev.Type = str(m, "event_name")
		ev.SubjectID = str(m, "user_id")
		ev.Deactivated = ev.Type == "user_remove_from_group" || ev.Type == "user_destroy" || ev.Type == "user_block"
	default:
		ev.Type = str(m, "webhookEvent")
		if ev.Type == "" {
			ev.Type = str(m, "event")
		}
		if u := obj(m, "user"); u != nil {
			ev.SubjectID = str(u, "accountId")
		}
		ev.Deactivated = ev.Type == "user_deleted" || ev.Type == "user_deactivated"
	}
	ev.Type = truncate(ev.Type, 120)
	ev.SubjectID = truncate(ev.SubjectID, 200)
}

func denyWebhook(ctx contractshttp.Context, provider, reason string) contractshttp.Response {
	_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.webhook.rejected", ObjectType: "integration_connector", ObjectID: provider, Result: core.ResultDenied,
		Meta: map[string]any{"provider": provider, "reason": reason}})
	return core.Fail(ctx, core.ErrUnauthenticated("Invalid webhook signature"))
}

// ReceiveWebhook handles POST /public/{tenantSlug}/integrations/webhooks/{provider}/{token}. The tenant
// comes from the slug and the per connector secret path token; the body must carry a valid signature
// inside the replay window, and each delivery id is accepted once.
func ReceiveWebhook(ctx contractshttp.Context) contractshttp.Response {
	provider := ctx.Request().Route("provider")
	d, ok := lookupProvider(provider)
	if !ok || !d.Webhook {
		return core.Fail(ctx, core.ErrNotFound("Webhook"))
	}
	token := ctx.Request().Route("token")
	if len(token) < 20 || len(token) > 128 {
		return core.Fail(ctx, core.ErrNotFound("Webhook"))
	}
	r := ctx.Request().Origin()
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, maxWebhookBody+1))
		if err != nil || len(body) > maxWebhookBody {
			return core.Fail(ctx, core.ErrPayloadTooLarge())
		}
	}
	tenantID := core.TenantID(ctx)
	db := core.DBFor(ctx)
	var connID uuid.UUID
	var secEnc string
	err := db.QueryRowContext(ctx, `SELECT id, coalesce(webhook_secret_enc,'') FROM integration_connectors
		WHERE tenant_id=$1 AND provider=$2 AND webhook_enabled AND status <> 'disconnected' AND webhook_token_hash=$3`, tenantID, provider, core.SHA256Hex(token)).Scan(&connID, &secEnc)
	if errors.Is(err, sql.ErrNoRows) {
		return core.Fail(ctx, core.ErrNotFound("Webhook"))
	}
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	secret, err := core.Svc().Crypto.DecryptString(tenantID, webhookSecretLabel, secEnc)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	now := time.Now().UTC()
	delivery, verr := verifyWebhook(provider, secret, r.Header, body, now)
	if verr != nil {
		return denyWebhook(ctx, provider, verr.Error())
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var ev normEvent
	normalize(provider, r.Header, body, &ev)
	if ev.Challenge != "" {
		return core.Raw(ctx, 200, map[string]any{"challenge": ev.Challenge})
	}
	if delivery == "" {
		delivery = ev.DeliveryID
	}
	if delivery == "" {
		delivery = "body:" + core.SHA256Hex(string(body))
	}
	delivery = truncate(delivery, 200)
	outcome := "accepted"
	res, err := db.ExecContext(ctx, `INSERT INTO integration_webhook_events (tenant_id, connector_id, provider, delivery_id, event_type, subject_external_id, outcome)
		VALUES ($1,$2,$3,$4,$5,$6,'accepted') ON CONFLICT (tenant_id, provider, delivery_id) DO NOTHING`, tenantID, connID, provider, delivery, ev.Type, ev.SubjectID)
	if err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	if n, _ := res.RowsAffected(); n == 0 {
		// SEC-016: a replayed delivery id is acknowledged without effect and leaves an audit trail.
		_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.webhook.replayed", ObjectType: "integration_connector", ObjectID: connID.String(), Result: core.ResultDenied,
			Meta: map[string]any{"provider": provider}})
		return core.OK(ctx, map[string]any{"status": "duplicate"})
	}
	if ev.Deactivated && ev.SubjectID != "" {
		r2, err := db.ExecContext(ctx, `UPDATE integration_accounts SET state='suspended', updated_at=now(), last_action_at=now()
			WHERE tenant_id=$1 AND provider=$2 AND external_id=$3 AND state IN ('pending','active')`, tenantID, d.ID, ev.SubjectID)
		if err != nil {
			return core.Fail(ctx, core.ErrInternal(err))
		}
		if n, _ := r2.RowsAffected(); n > 0 {
			outcome = "applied"
			if _, err := db.ExecContext(ctx, `UPDATE integration_webhook_events SET outcome='applied' WHERE tenant_id=$1 AND provider=$2 AND delivery_id=$3`, tenantID, provider, delivery); err != nil {
				return core.Fail(ctx, core.ErrInternal(err))
			}
			_ = core.Audit.Record(ctx, core.AuditEvent{Action: "integrations.webhook.applied", ObjectType: "integration_connector", ObjectID: connID.String(),
				After: map[string]any{"provider": d.ID, "event": ev.Type, "accounts": n}})
		}
	}
	if _, err := db.ExecContext(ctx, `UPDATE integration_connectors SET last_webhook_at=$3 WHERE tenant_id=$1 AND id=$2`, tenantID, connID, now); err != nil {
		return core.Fail(ctx, core.ErrInternal(err))
	}
	return core.OK(ctx, map[string]any{"status": outcome})
}

var _ = context.Background
