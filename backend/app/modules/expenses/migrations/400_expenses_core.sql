-- expenses module: categories, policy, claims, lines, receipts, history, payout batches.
-- Money is bigint minor units + char(3) currency. Every table carries tenant_id with forced RLS.

CREATE TABLE expense_categories (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  code        text NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,39}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 300),
  gl_account  text NOT NULL DEFAULT '' CHECK (char_length(gl_account) <= 60),
  active      boolean NOT NULL DEFAULT true,
  sort_order  integer NOT NULL DEFAULT 0,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code)
);
SELECT enable_tenant_rls('expense_categories');

CREATE TABLE expense_settings (
  tenant_id              uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
  submission_window_days integer NOT NULL DEFAULT 30 CHECK (submission_window_days BETWEEN 0 AND 3650),
  allow_finance_override boolean NOT NULL DEFAULT true,
  distinct_approvers     boolean NOT NULL DEFAULT true,
  -- currency -> minor amount; a claim at or below it skips the finance step when it has no flags
  finance_skip_below     jsonb NOT NULL DEFAULT '{}'::jsonb,
  updated_by             uuid,
  updated_at             timestamptz NOT NULL DEFAULT now()
);
SELECT enable_tenant_rls('expense_settings');

CREATE TABLE expense_policy_rules (
  id                           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id                    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  category_id                  uuid,
  entity_id                    uuid,
  grade_id                     uuid,
  currency                     char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  per_claim_minor              bigint CHECK (per_claim_minor IS NULL OR per_claim_minor >= 0),
  per_month_minor              bigint CHECK (per_month_minor IS NULL OR per_month_minor >= 0),
  receipt_required_above_minor bigint CHECK (receipt_required_above_minor IS NULL OR receipt_required_above_minor >= 0),
  updated_at                   timestamptz NOT NULL DEFAULT now(),
  CHECK (per_claim_minor IS NOT NULL OR per_month_minor IS NOT NULL OR receipt_required_above_minor IS NOT NULL),
  FOREIGN KEY (tenant_id, category_id) REFERENCES expense_categories (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id)   REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, grade_id)    REFERENCES grades (tenant_id, id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX expense_policy_rules_key_uq ON expense_policy_rules (
  tenant_id, coalesce(category_id, '00000000-0000-0000-0000-000000000000'::uuid),
  coalesce(entity_id, '00000000-0000-0000-0000-000000000000'::uuid),
  coalesce(grade_id, '00000000-0000-0000-0000-000000000000'::uuid), currency);
SELECT enable_tenant_rls('expense_policy_rules');

CREATE TABLE expense_payout_batches (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id   uuid NOT NULL,
  reference   text NOT NULL CHECK (char_length(reference) BETWEEN 6 AND 60),
  currency    char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  total_minor bigint NOT NULL CHECK (total_minor > 0),
  claim_count integer NOT NULL CHECK (claim_count > 0),
  provider    text NOT NULL DEFAULT 'mock',
  paid_by     uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, reference),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX expense_payout_batches_idx ON expense_payout_batches (tenant_id, created_at DESC, id DESC);
SELECT enable_tenant_rls('expense_payout_batches');

CREATE TABLE expense_claims (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  claim_number         text NOT NULL CHECK (claim_number ~ '^EXP-[A-Z0-9]{6,12}$'),
  employee_id          uuid NOT NULL,
  entity_id            uuid NOT NULL,
  department_id        uuid,
  grade_id             uuid,
  category_id          uuid NOT NULL,
  description          text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 500),
  merchant             text NOT NULL DEFAULT '' CHECK (char_length(merchant) <= 120),
  amount_minor         bigint NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 100000000000000),
  currency             char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  expense_date         date NOT NULL,
  status               text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','submitted','manager_approved','finance_approved','paid','rejected','info_requested','withdrawn')),
  flags                text[] NOT NULL DEFAULT '{}',
  flag_details         jsonb NOT NULL DEFAULT '{}'::jsonb,
  policy_message       text NOT NULL DEFAULT '' CHECK (char_length(policy_message) <= 1000),
  receipts_count       integer NOT NULL DEFAULT 0 CHECK (receipts_count >= 0),
  submitted_at         timestamptz,
  manager_approved_by  uuid,
  manager_approved_at  timestamptz,
  finance_approved_by  uuid,
  finance_approved_at  timestamptz,
  info_from            text CHECK (info_from IS NULL OR info_from IN ('manager','finance')),
  info_message         text NOT NULL DEFAULT '' CHECK (char_length(info_message) <= 1000),
  reject_reason        text NOT NULL DEFAULT '' CHECK (char_length(reject_reason) <= 1000),
  rejected_by          uuid,
  rejected_at          timestamptz,
  paid_at              timestamptz,
  payout_batch_id      uuid,
  payout_ref           text,
  version              integer NOT NULL DEFAULT 1,
  created_by           uuid,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, id, currency),
  UNIQUE (tenant_id, claim_number),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id)   REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, category_id) REFERENCES expense_categories (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, payout_batch_id) REFERENCES expense_payout_batches (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX expense_claims_recent_idx   ON expense_claims (tenant_id, created_at DESC, id DESC);
CREATE INDEX expense_claims_employee_idx ON expense_claims (tenant_id, employee_id, created_at DESC, id DESC);
CREATE INDEX expense_claims_status_idx   ON expense_claims (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX expense_claims_entity_idx   ON expense_claims (tenant_id, entity_id, status, created_at DESC);
CREATE INDEX expense_claims_category_idx ON expense_claims (tenant_id, category_id);
CREATE INDEX expense_claims_batch_idx    ON expense_claims (tenant_id, payout_batch_id) WHERE payout_batch_id IS NOT NULL;
CREATE INDEX expense_claims_flagged_idx  ON expense_claims (tenant_id, status) WHERE cardinality(flags) > 0;
CREATE INDEX expense_claims_dup_idx      ON expense_claims (tenant_id, employee_id, currency, amount_minor, expense_date);
SELECT enable_tenant_rls('expense_claims');

CREATE TABLE expense_claim_lines (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  claim_id     uuid NOT NULL,
  position     integer NOT NULL DEFAULT 0 CHECK (position >= 0),
  category_id  uuid NOT NULL,
  description  text NOT NULL DEFAULT '' CHECK (char_length(description) <= 300),
  merchant     text NOT NULL DEFAULT '' CHECK (char_length(merchant) <= 120),
  expense_date date NOT NULL,
  amount_minor bigint NOT NULL CHECK (amount_minor > 0 AND amount_minor <= 100000000000000),
  currency     char(3) NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, claim_id, currency) REFERENCES expense_claims (tenant_id, id, currency) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, category_id) REFERENCES expense_categories (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX expense_lines_claim_idx ON expense_claim_lines (tenant_id, claim_id, position);
CREATE INDEX expense_lines_cat_date_idx ON expense_claim_lines (tenant_id, category_id, expense_date);
CREATE INDEX expense_lines_date_idx ON expense_claim_lines (tenant_id, expense_date);
SELECT enable_tenant_rls('expense_claim_lines');

CREATE TABLE expense_receipts (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  claim_id     uuid NOT NULL,
  line_id      uuid,
  storage_key  text NOT NULL UNIQUE CHECK (storage_key LIKE 'tenants/%/expenses/%'),
  content_type text NOT NULL CHECK (content_type IN ('application/pdf','image/png','image/jpeg','image/webp')),
  size_bytes   integer NOT NULL CHECK (size_bytes BETWEEN 1 AND 10485760),
  sha256       text NOT NULL CHECK (sha256 ~ '^[0-9a-f]{64}$'),
  uploaded_by  uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, claim_id) REFERENCES expense_claims (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, line_id)  REFERENCES expense_claim_lines (tenant_id, id) ON DELETE SET NULL (line_id)
);
CREATE INDEX expense_receipts_claim_idx ON expense_receipts (tenant_id, claim_id, created_at);
CREATE INDEX expense_receipts_hash_idx  ON expense_receipts (tenant_id, sha256);
SELECT enable_tenant_rls('expense_receipts');

CREATE TABLE expense_history (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  claim_id      uuid NOT NULL,
  action        text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 40),
  from_status   text,
  to_status     text,
  actor_user_id uuid,
  actor_name    text NOT NULL DEFAULT '' CHECK (char_length(actor_name) <= 200),
  note          text NOT NULL DEFAULT '' CHECK (char_length(note) <= 1000),
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, claim_id) REFERENCES expense_claims (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX expense_history_claim_idx ON expense_history (tenant_id, claim_id, created_at, id);
SELECT enable_tenant_rls('expense_history');
