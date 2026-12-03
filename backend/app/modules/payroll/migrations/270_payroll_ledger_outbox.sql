-- Transactional outbox for the ledger seam (ARCHITECTURE section 11). A worker posts rows to the configured
-- LedgerProvider (NoopLedger by default, LedgerTrack when configured) with retry and backoff.
CREATE TABLE ledger_outbox (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id        uuid NOT NULL,
  idempotency_key  text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 1 AND 200),
  kind             text NOT NULL DEFAULT 'journal' CHECK (kind IN ('journal','reversal')),
  source_type      text NOT NULL DEFAULT '' CHECK (char_length(source_type) <= 60),
  source_id        uuid,
  payload          jsonb NOT NULL,
  status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','processing','posted','failed','dead')),
  attempts         integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  next_attempt_at  timestamptz NOT NULL DEFAULT now(),
  locked_until     timestamptz,
  last_error       text NOT NULL DEFAULT '',
  external_id      text,
  posted_at        timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, idempotency_key),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX ledger_outbox_due_idx ON ledger_outbox (next_attempt_at, id) WHERE status IN ('pending','failed','processing');
CREATE INDEX ledger_outbox_tenant_idx ON ledger_outbox (tenant_id, status, created_at DESC);
CREATE INDEX ledger_outbox_source_idx ON ledger_outbox (tenant_id, source_type, source_id);
SELECT enable_tenant_rls('ledger_outbox', true);

-- Which journals belong to a payroll run (ids are stored back here once the ledger confirms).
CREATE TABLE payroll_run_journals (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id           uuid NOT NULL,
  kind             text NOT NULL CHECK (kind IN ('accrual','payout','accrual_reversal','payout_reversal')),
  outbox_id        uuid NOT NULL,
  idempotency_key  text NOT NULL,
  created_at       timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, outbox_id) REFERENCES ledger_outbox (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_run_journals_run_idx ON payroll_run_journals (tenant_id, run_id, created_at);
SELECT enable_tenant_rls('payroll_run_journals', true);
