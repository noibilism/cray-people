-- integrations module: connectors (one row per tenant per provider).
-- Credentials are encrypted in the application with core.Crypto (label integrations.connector.secrets)
-- and are never returned by any API. The table is "sensitive": platform and impersonation realms see nothing.
CREATE TABLE integration_connectors (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  provider            text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  status              text NOT NULL DEFAULT 'disconnected' CHECK (status IN ('disconnected','connected','expired','failing')),
  mode                text NOT NULL DEFAULT 'simulated' CHECK (mode IN ('simulated','live')),
  settings            jsonb NOT NULL DEFAULT '{}'::jsonb,
  secrets_enc         text,
  webhook_enabled     boolean NOT NULL DEFAULT false,
  webhook_token_hash  text,
  webhook_secret_enc  text,
  webhook_rotated_at  timestamptz,
  last_webhook_at     timestamptz,
  connected_at        timestamptz,
  connected_by        uuid,
  last_test_at        timestamptz,
  last_test_ok        boolean,
  last_test_message   text NOT NULL DEFAULT '' CHECK (char_length(last_test_message) <= 500),
  last_sync_at        timestamptz,
  version             integer NOT NULL DEFAULT 1 CHECK (version >= 1),
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, provider),
  FOREIGN KEY (tenant_id, connected_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (connected_by)
);
CREATE UNIQUE INDEX integration_connectors_webhook_uq ON integration_connectors (webhook_token_hash) WHERE webhook_token_hash IS NOT NULL;
SELECT enable_tenant_rls('integration_connectors', true);
