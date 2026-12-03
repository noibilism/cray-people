-- payroll module: runs, inputs, lines (payslip snapshots), events, files, payouts.

CREATE TABLE payroll_runs (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id              uuid NOT NULL,
  pay_group_id           uuid NOT NULL,
  period                 char(7) NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  currency               char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  status                 text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','calculated','submitted','approved','paid','reversed')),
  pay_date               date NOT NULL,
  created_by             uuid NOT NULL,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  calculated_by          uuid,
  calculated_at          timestamptz,
  submitted_by           uuid,
  submitted_at           timestamptz,
  approved_by            uuid,
  approved_at            timestamptz,
  rejected_by            uuid,
  rejected_at            timestamptz,
  reject_reason          text,
  paid_by                uuid,
  paid_at                timestamptz,
  reversed_by            uuid,
  reversed_at            timestamptz,
  reverse_reason         text,
  employee_count         integer NOT NULL DEFAULT 0 CHECK (employee_count >= 0),
  total_gross_minor      bigint NOT NULL DEFAULT 0 CHECK (total_gross_minor >= 0),
  total_net_minor        bigint NOT NULL DEFAULT 0 CHECK (total_net_minor >= 0),
  total_deductions_minor bigint NOT NULL DEFAULT 0 CHECK (total_deductions_minor >= 0),
  total_paye_minor       bigint NOT NULL DEFAULT 0 CHECK (total_paye_minor >= 0),
  total_pension_ee_minor bigint NOT NULL DEFAULT 0 CHECK (total_pension_ee_minor >= 0),
  total_pension_er_minor bigint NOT NULL DEFAULT 0 CHECK (total_pension_er_minor >= 0),
  employer_cost_minor    bigint NOT NULL DEFAULT 0 CHECK (employer_cost_minor >= 0),
  flagged_count          integer NOT NULL DEFAULT 0 CHECK (flagged_count >= 0),
  issue_count            integer NOT NULL DEFAULT 0 CHECK (issue_count >= 0),
  calc_version           integer NOT NULL DEFAULT 0 CHECK (calc_version >= 0),
  rules_versions         text[] NOT NULL DEFAULT '{}',
  mock                   boolean NOT NULL DEFAULT true,
  provider               text,
  payout_status          text NOT NULL DEFAULT 'none' CHECK (payout_status IN ('none','partial','failed','completed')),
  prev_run_id            uuid,
  variance               jsonb NOT NULL DEFAULT '{}'::jsonb,
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, entity_id)    REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, pay_group_id) REFERENCES payroll_pay_groups (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by)   REFERENCES users (tenant_id, id) ON DELETE RESTRICT
);
-- one live run per entity + pay group + period (a reversed run frees the slot)
CREATE UNIQUE INDEX payroll_runs_period_uq ON payroll_runs (tenant_id, entity_id, pay_group_id, period) WHERE status <> 'reversed';
CREATE INDEX payroll_runs_list_idx ON payroll_runs (tenant_id, period DESC, id DESC);
CREATE INDEX payroll_runs_entity_idx ON payroll_runs (tenant_id, entity_id, period DESC, id DESC);
CREATE INDEX payroll_runs_status_idx ON payroll_runs (tenant_id, status, period DESC);
CREATE INDEX payroll_runs_group_idx ON payroll_runs (tenant_id, pay_group_id, period DESC);
SELECT enable_tenant_rls('payroll_runs', true);

CREATE TABLE payroll_run_inputs (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id        uuid NOT NULL,
  employee_id   uuid NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('addition','deduction')),
  code          text NOT NULL CHECK (code ~ '^[A-Za-z0-9_-]{1,40}$'),
  label         text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 120),
  amount_minor  bigint NOT NULL CHECK (amount_minor > 0),
  currency      char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  taxable       boolean NOT NULL DEFAULT true,
  pre_tax       boolean NOT NULL DEFAULT false,
  created_by    uuid NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, run_id)      REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by)  REFERENCES users (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_inputs_run_idx ON payroll_run_inputs (tenant_id, run_id, created_at, id);
SELECT enable_tenant_rls('payroll_run_inputs', true);

-- Payslip snapshot per employee per run. slip holds the full engine payslip (bank number masked);
-- bank_enc keeps the encrypted account used for the payout of this run.
CREATE TABLE payroll_lines (
  id                      uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id               uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id                  uuid NOT NULL,
  employee_id             uuid NOT NULL,
  employee_name           text NOT NULL,
  employee_number         text NOT NULL,
  department              text NOT NULL DEFAULT '',
  currency                char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  basic_minor             bigint NOT NULL DEFAULT 0 CHECK (basic_minor >= 0),
  allowances_minor        bigint NOT NULL DEFAULT 0 CHECK (allowances_minor >= 0),
  bonus_minor             bigint NOT NULL DEFAULT 0 CHECK (bonus_minor >= 0),
  gross_minor             bigint NOT NULL DEFAULT 0 CHECK (gross_minor >= 0),
  tax_minor               bigint NOT NULL DEFAULT 0 CHECK (tax_minor >= 0),
  pension_employee_minor  bigint NOT NULL DEFAULT 0 CHECK (pension_employee_minor >= 0),
  pension_employer_minor  bigint NOT NULL DEFAULT 0 CHECK (pension_employer_minor >= 0),
  nhf_minor               bigint NOT NULL DEFAULT 0 CHECK (nhf_minor >= 0),
  statutory_other_minor   bigint NOT NULL DEFAULT 0 CHECK (statutory_other_minor >= 0),
  loans_minor             bigint NOT NULL DEFAULT 0 CHECK (loans_minor >= 0),
  other_deductions_minor  bigint NOT NULL DEFAULT 0 CHECK (other_deductions_minor >= 0),
  total_deductions_minor  bigint NOT NULL DEFAULT 0 CHECK (total_deductions_minor >= 0),
  net_minor               bigint NOT NULL DEFAULT 0 CHECK (net_minor >= 0),
  employer_cost_minor     bigint NOT NULL DEFAULT 0 CHECK (employer_cost_minor >= 0),
  prev_net_minor          bigint CHECK (prev_net_minor IS NULL OR prev_net_minor >= 0),
  change_note             text NOT NULL DEFAULT '',
  warnings                text[] NOT NULL DEFAULT '{}',
  slip                    jsonb NOT NULL,
  bank_enc                text,
  bank_name               text NOT NULL DEFAULT '',
  bank_last4              text NOT NULL DEFAULT '',
  pay_status              text NOT NULL DEFAULT 'pending' CHECK (pay_status IN ('pending','success','failed')),
  provider_ref            text,
  failure_code            text,
  paid_at                 timestamptz,
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, run_id, employee_id),
  CHECK (net_minor + total_deductions_minor = gross_minor),
  FOREIGN KEY (tenant_id, run_id)      REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_lines_run_idx ON payroll_lines (tenant_id, run_id, employee_name, id);
CREATE INDEX payroll_lines_emp_idx ON payroll_lines (tenant_id, employee_id, run_id);
SELECT enable_tenant_rls('payroll_lines', true);

CREATE TABLE payroll_run_issues (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id       uuid NOT NULL,
  employee_id  uuid,
  code         text NOT NULL,
  message      text NOT NULL,
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX payroll_issues_run_idx ON payroll_run_issues (tenant_id, run_id);
SELECT enable_tenant_rls('payroll_run_issues', true);

-- Lifecycle trail: also the source of the maker-checker "who touched this run" set.
CREATE TABLE payroll_run_events (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id      uuid NOT NULL,
  action      text NOT NULL CHECK (action IN ('created','input_added','input_removed','calculated','submitted','approved','rejected','paid','payment_failed','reversed')),
  actor_id    uuid,
  note        text NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX payroll_events_run_idx ON payroll_run_events (tenant_id, run_id, created_at, id);
SELECT enable_tenant_rls('payroll_run_events', true);

-- Generated files (cache of on-demand output under tenants/{tenant_id}/payroll/...). Regenerated when stale or missing.
CREATE TABLE payroll_files (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id        uuid NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('bank','payslips','paye','pension','nhf','journal')),
  format        text NOT NULL DEFAULT 'csv' CHECK (format IN ('csv','json','zip')),
  storage_path  text NOT NULL,
  content_type  text NOT NULL,
  size_bytes    bigint NOT NULL CHECK (size_bytes >= 0),
  sha256        text NOT NULL,
  calc_version  integer NOT NULL,
  run_status    text NOT NULL,
  generated_by  uuid,
  generated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, run_id, kind, format),
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('payroll_files', true);

CREATE TABLE payroll_payouts (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  run_id           uuid NOT NULL,
  attempt          integer NOT NULL CHECK (attempt >= 1),
  provider         text NOT NULL,
  idempotency_key  text NOT NULL,
  batch_ref        text,
  status           text NOT NULL CHECK (status IN ('completed','partial','failed')),
  currency         char(3) NOT NULL,
  total_minor      bigint NOT NULL CHECK (total_minor >= 0),
  succeeded_minor  bigint NOT NULL CHECK (succeeded_minor >= 0),
  failed_minor     bigint NOT NULL CHECK (failed_minor >= 0),
  created_by       uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, run_id, attempt),
  UNIQUE (tenant_id, idempotency_key),
  FOREIGN KEY (tenant_id, run_id) REFERENCES payroll_runs (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('payroll_payouts', true);
