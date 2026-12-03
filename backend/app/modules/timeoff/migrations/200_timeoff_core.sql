-- timeoff: leave types, policies, public holidays, requests, attachments and the balance ledger.
-- Day quantities are numeric(7,2) (half days = 0.50). Balances are NEVER stored as a counter:
-- they are the sum of leave_ledger rows per (employee, leave type, period_year).

CREATE TABLE leave_types (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  code                text NOT NULL CHECK (code ~ '^[a-z][a-z0-9_]{1,31}$'),
  name                text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  description         text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
  paid                boolean NOT NULL DEFAULT true,
  allow_half_day      boolean NOT NULL DEFAULT true,
  attachment_after_days numeric(5,2) CHECK (attachment_after_days IS NULL OR attachment_after_days >= 0),
  backdate_days       integer NOT NULL DEFAULT 0 CHECK (backdate_days BETWEEN 0 AND 90),
  is_private          boolean NOT NULL DEFAULT false,
  color               text NOT NULL DEFAULT '#1E498F' CHECK (color ~ '^#[0-9A-Fa-f]{6}$'),
  sort_order          integer NOT NULL DEFAULT 100,
  active              boolean NOT NULL DEFAULT true,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code)
);
SELECT enable_tenant_rls('leave_types');

CREATE TABLE leave_policies (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  leave_type_id        uuid NOT NULL,
  entity_id            uuid,
  grade_id             uuid,
  name                 text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  annual_days          numeric(6,2) NOT NULL DEFAULT 0 CHECK (annual_days >= 0 AND annual_days <= 366),
  accrual              text NOT NULL DEFAULT 'upfront' CHECK (accrual IN ('upfront','monthly','none')),
  carry_over_max       numeric(6,2) NOT NULL DEFAULT 0 CHECK (carry_over_max >= 0),
  carry_over_expiry_months integer NOT NULL DEFAULT 0 CHECK (carry_over_expiry_months BETWEEN 0 AND 24),
  balance_cap          numeric(6,2) CHECK (balance_cap IS NULL OR balance_cap >= 0),
  enforce_balance      boolean NOT NULL DEFAULT true,
  max_days_per_request numeric(6,2) CHECK (max_days_per_request IS NULL OR max_days_per_request > 0),
  effective_from       date NOT NULL DEFAULT DATE '2000-01-01',
  active               boolean NOT NULL DEFAULT true,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, grade_id) REFERENCES grades (tenant_id, id) ON DELETE RESTRICT
);
-- one policy per (type, entity, grade, effective_from)
CREATE UNIQUE INDEX leave_policies_scope_uq ON leave_policies
  (tenant_id, leave_type_id, COALESCE(entity_id, '00000000-0000-0000-0000-000000000000'::uuid), COALESCE(grade_id, '00000000-0000-0000-0000-000000000000'::uuid), effective_from);
CREATE INDEX leave_policies_type_idx ON leave_policies (tenant_id, leave_type_id, active);
SELECT enable_tenant_rls('leave_policies');

CREATE TABLE public_holidays (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  country     char(2) NOT NULL CHECK (country ~ '^[A-Z]{2}$'),
  holiday_date date NOT NULL,
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  created_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, country, holiday_date)
);
CREATE INDEX public_holidays_range_idx ON public_holidays (tenant_id, country, holiday_date);
SELECT enable_tenant_rls('public_holidays');

CREATE TABLE leave_requests (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id        uuid NOT NULL,
  entity_id          uuid NOT NULL,
  leave_type_id      uuid NOT NULL,
  start_date         date NOT NULL,
  end_date           date NOT NULL,
  half_day           text CHECK (half_day IN ('am','pm')),
  days               numeric(7,2) NOT NULL CHECK (days >= 0),
  year_days          jsonb NOT NULL DEFAULT '{}'::jsonb,
  reason             text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
  status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','cancelled')),
  attachment_required boolean NOT NULL DEFAULT false,
  approver_employee_id uuid,
  decided_by_user_id uuid,
  decided_at         timestamptz,
  decided_as         text CHECK (decided_as IN ('manager','admin')),
  decision_note      text NOT NULL DEFAULT '' CHECK (char_length(decision_note) <= 500),
  cancelled_at       timestamptz,
  cancelled_by_user_id uuid,
  source             text NOT NULL DEFAULT 'app' CHECK (source IN ('app','seed','system')),
  version            integer NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK (end_date >= start_date),
  CHECK (half_day IS NULL OR start_date = end_date),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, approver_employee_id) REFERENCES employees (tenant_id, id) ON DELETE SET NULL (approver_employee_id),
  FOREIGN KEY (tenant_id, decided_by_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (decided_by_user_id),
  FOREIGN KEY (tenant_id, cancelled_by_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (cancelled_by_user_id)
);
CREATE INDEX leave_requests_emp_idx ON leave_requests (tenant_id, employee_id, start_date DESC, id DESC);
CREATE INDEX leave_requests_emp_active_idx ON leave_requests (tenant_id, employee_id, start_date, end_date) WHERE status IN ('pending','approved');
CREATE INDEX leave_requests_status_idx ON leave_requests (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX leave_requests_entity_idx ON leave_requests (tenant_id, entity_id, start_date DESC, id DESC);
CREATE INDEX leave_requests_range_idx ON leave_requests (tenant_id, start_date, end_date) WHERE status IN ('pending','approved');
CREATE INDEX leave_requests_approver_idx ON leave_requests (tenant_id, approver_employee_id, status) WHERE approver_employee_id IS NOT NULL;
SELECT enable_tenant_rls('leave_requests');

CREATE TABLE leave_attachments (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  request_id    uuid NOT NULL,
  storage_key   text NOT NULL,
  original_name text NOT NULL CHECK (char_length(original_name) BETWEEN 1 AND 200),
  content_type  text NOT NULL,
  size_bytes    integer NOT NULL CHECK (size_bytes > 0),
  uploaded_by   uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, request_id) REFERENCES leave_requests (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (uploaded_by)
);
CREATE INDEX leave_attachments_req_idx ON leave_attachments (tenant_id, request_id);
SELECT enable_tenant_rls('leave_attachments');

-- The ledger. Append-only: corrections are new rows (adjustment / reversal). ref_key makes grants and
-- accruals idempotent (running the accrual job twice cannot double count).
CREATE TABLE leave_ledger (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id    uuid NOT NULL,
  leave_type_id  uuid NOT NULL,
  period_year    integer NOT NULL CHECK (period_year BETWEEN 2000 AND 2100),
  entry_type     text NOT NULL CHECK (entry_type IN ('accrual','carry_over','carry_out','expiry','usage','reversal','adjustment')),
  days           numeric(7,2) NOT NULL CHECK (days <> 0),
  effective_date date NOT NULL,
  expires_on     date,
  request_id     uuid,
  ref_key        text,
  note           text NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK ((entry_type NOT IN ('usage','carry_out','expiry') OR days < 0) AND (entry_type <> 'reversal' OR days > 0)),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, request_id) REFERENCES leave_requests (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE UNIQUE INDEX leave_ledger_ref_uq ON leave_ledger (tenant_id, employee_id, leave_type_id, ref_key) WHERE ref_key IS NOT NULL;
CREATE INDEX leave_ledger_bal_idx ON leave_ledger (tenant_id, employee_id, leave_type_id, period_year);
CREATE INDEX leave_ledger_req_idx ON leave_ledger (tenant_id, request_id) WHERE request_id IS NOT NULL;
CREATE INDEX leave_ledger_expiry_idx ON leave_ledger (tenant_id, expires_on) WHERE expires_on IS NOT NULL AND entry_type = 'carry_over';
SELECT enable_tenant_rls('leave_ledger');

CREATE OR REPLACE FUNCTION leave_ledger_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'leave_ledger is append-only: add an adjustment or reversal row instead' USING ERRCODE = '42501';
END $$;
CREATE TRIGGER leave_ledger_no_update BEFORE UPDATE OR DELETE ON leave_ledger
  FOR EACH ROW EXECUTE FUNCTION leave_ledger_immutable();
