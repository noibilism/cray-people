-- integrations module: inbound webhook deliveries (replay protection and audit trail).
CREATE TABLE integration_webhook_events (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  connector_id        uuid NOT NULL,
  provider            text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  delivery_id         text NOT NULL CHECK (char_length(delivery_id) BETWEEN 1 AND 200),
  event_type          text NOT NULL DEFAULT '' CHECK (char_length(event_type) <= 120),
  subject_external_id text NOT NULL DEFAULT '' CHECK (char_length(subject_external_id) <= 200),
  outcome             text NOT NULL DEFAULT 'accepted' CHECK (outcome IN ('accepted','ignored','applied')),
  received_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, provider, delivery_id),
  FOREIGN KEY (tenant_id, connector_id) REFERENCES integration_connectors (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX integration_webhook_events_recent_idx ON integration_webhook_events (tenant_id, received_at DESC);
SELECT enable_tenant_rls('integration_webhook_events');
