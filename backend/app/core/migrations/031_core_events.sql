-- Domain events: written in the same transaction as the change that caused them.
-- Synchronous in-process subscribers run inside that transaction (atomic).
-- Rows also act as an outbox for asynchronous consumers (ledger, provisioning, notifications).
CREATE TABLE domain_events (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name         text NOT NULL,
  entity_id    uuid,
  object_type  text NOT NULL,
  object_id    uuid,
  actor_id     uuid,
  payload      jsonb NOT NULL DEFAULT '{}'::jsonb,
  idempotency_key text,
  status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','processing','done','failed')),
  attempts     integer NOT NULL DEFAULT 0,
  next_attempt_at timestamptz NOT NULL DEFAULT now(),
  last_error   text,
  created_at   timestamptz NOT NULL DEFAULT now(),
  processed_at timestamptz
);
CREATE UNIQUE INDEX domain_events_idem_idx ON domain_events (tenant_id, name, idempotency_key) WHERE idempotency_key IS NOT NULL;
CREATE INDEX domain_events_pending_idx ON domain_events (status, next_attempt_at) WHERE status IN ('pending','failed');
CREATE INDEX domain_events_object_idx ON domain_events (tenant_id, object_type, object_id);
SELECT enable_tenant_rls('domain_events');
