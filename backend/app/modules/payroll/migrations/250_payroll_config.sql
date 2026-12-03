-- payroll module: configuration (settings, pay groups, salary structures, pay profiles, catalogues, loans).
-- Everything here is sensitive: platform and impersonation realms read zero rows.
-- Money is bigint minor units + char(3) currency; salary and bank numbers are encrypted by the application.

CREATE TABLE payroll_settings (
  tenant_id          uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
  payout_provider    text NOT NULL DEFAULT 'mock' CHECK (payout_provider IN ('mock','cray')),
  ledger_provider    text NOT NULL DEFAULT 'noop' CHECK (ledger_provider IN ('noop','ledgertrack')),
  cash_account       text NOT NULL DEFAULT 'main' CHECK (cash_account ~ '^[a-z0-9_-]{1,40}$'),
  variance_flag_pct  integer NOT NULL DEFAULT 10 CHECK (variance_flag_pct BETWEEN 1 AND 100),
  updated_by         uuid,
  updated_at         timestamptz NOT NULL DEFAULT now()
);
SELECT enable_tenant_rls('payroll_settings', true);

CREATE TABLE payroll_pay_groups (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id   uuid NOT NULL,
  code        text NOT NULL CHECK (code ~ '^[A-Za-z0-9_-]{1,40}$'),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  currency    char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  frequency   text NOT NULL DEFAULT 'monthly' CHECK (frequency IN ('monthly','bi_weekly','weekly')),
  pay_day     integer NOT NULL DEFAULT 25 CHECK (pay_day BETWEEN 1 AND 31),
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, entity_id, code),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
SELECT enable_tenant_rls('payroll_pay_groups', true);

CREATE TABLE payroll_structures (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name                text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description         text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
  basic_percent       integer NOT NULL CHECK (basic_percent BETWEEN 1 AND 100),
  allowances_percent  integer NOT NULL CHECK (allowances_percent BETWEEN 0 AND 99),
  components          jsonb NOT NULL DEFAULT '[]'::jsonb,
  status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, name),
  CHECK (basic_percent + allowances_percent = 100)
);
SELECT enable_tenant_rls('payroll_structures', true);

-- One pay profile per employee. pay_enc holds the encrypted salary blob (gross, tax ids, pension ids),
-- bank_enc the encrypted account number. Only last4 is stored in clear for masked display.
CREATE TABLE payroll_pay_profiles (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id    uuid NOT NULL,
  pay_group_id   uuid NOT NULL,
  structure_id   uuid,
  currency       char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  pay_enc        text NOT NULL,
  bank_code      text NOT NULL DEFAULT '' CHECK (char_length(bank_code) <= 12),
  bank_name      text NOT NULL DEFAULT '' CHECK (char_length(bank_name) <= 120),
  account_name   text NOT NULL DEFAULT '' CHECK (char_length(account_name) <= 160),
  account_last4  text NOT NULL DEFAULT '' CHECK (char_length(account_last4) <= 4),
  bank_enc       text,
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended')),
  effective_from date NOT NULL DEFAULT current_date,
  updated_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id)  REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, pay_group_id) REFERENCES payroll_pay_groups (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, structure_id) REFERENCES payroll_structures (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_profiles_group_idx ON payroll_pay_profiles (tenant_id, pay_group_id, status);
CREATE INDEX payroll_profiles_structure_idx ON payroll_pay_profiles (tenant_id, structure_id) WHERE structure_id IS NOT NULL;
SELECT enable_tenant_rls('payroll_pay_profiles', true);

CREATE TABLE payroll_bonuses (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  code         text NOT NULL CHECK (code ~ '^[A-Za-z0-9_-]{1,30}$'),
  type         text NOT NULL DEFAULT 'one_off' CHECK (type IN ('one_off','recurring')),
  amount_minor bigint NOT NULL DEFAULT 0 CHECK (amount_minor >= 0),
  currency     char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  taxable      boolean NOT NULL DEFAULT true,
  pensionable  boolean NOT NULL DEFAULT false,
  status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX payroll_bonuses_code_uq ON payroll_bonuses (tenant_id, lower(code));
SELECT enable_tenant_rls('payroll_bonuses', true);

CREATE TABLE payroll_deductions (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  code         text NOT NULL CHECK (code ~ '^[A-Za-z0-9_-]{1,30}$'),
  method       text NOT NULL DEFAULT 'fixed' CHECK (method IN ('fixed','percent')),
  amount_minor bigint NOT NULL DEFAULT 0 CHECK (amount_minor >= 0),
  percent      numeric(6,2) NOT NULL DEFAULT 0 CHECK (percent >= 0 AND percent <= 100),
  currency     char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  pre_tax      boolean NOT NULL DEFAULT false,
  status       text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK ((method = 'fixed' AND percent = 0) OR (method = 'percent' AND amount_minor = 0))
);
CREATE UNIQUE INDEX payroll_deductions_code_uq ON payroll_deductions (tenant_id, lower(code));
SELECT enable_tenant_rls('payroll_deductions', true);

-- Recurring bonus / deduction assigned to one employee (applied to every run in [start_period, end_period]).
CREATE TABLE payroll_recurring_items (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id   uuid NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('bonus','deduction')),
  bonus_id      uuid,
  deduction_id  uuid,
  amount_minor  bigint CHECK (amount_minor IS NULL OR amount_minor >= 0),
  start_period  char(7) NOT NULL CHECK (start_period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  end_period    char(7) CHECK (end_period IS NULL OR end_period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','stopped')),
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK ((kind = 'bonus' AND bonus_id IS NOT NULL AND deduction_id IS NULL) OR (kind = 'deduction' AND deduction_id IS NOT NULL AND bonus_id IS NULL)),
  CHECK (end_period IS NULL OR end_period >= start_period),
  FOREIGN KEY (tenant_id, employee_id)  REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, bonus_id)     REFERENCES payroll_bonuses (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, deduction_id) REFERENCES payroll_deductions (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_recurring_emp_idx ON payroll_recurring_items (tenant_id, employee_id, status);
SELECT enable_tenant_rls('payroll_recurring_items', true);

CREATE TABLE payroll_loans (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id    uuid NOT NULL,
  label          text NOT NULL DEFAULT 'Staff loan' CHECK (char_length(label) BETWEEN 1 AND 120),
  principal_minor bigint NOT NULL CHECK (principal_minor > 0),
  instalment_minor bigint NOT NULL CHECK (instalment_minor > 0),
  interest_bp    integer NOT NULL DEFAULT 0 CHECK (interest_bp BETWEEN 0 AND 100000),
  currency       char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  start_period   char(7) NOT NULL CHECK (start_period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','cleared','cancelled')),
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX payroll_loans_emp_idx ON payroll_loans (tenant_id, employee_id, status);
CREATE INDEX payroll_loans_list_idx ON payroll_loans (tenant_id, created_at DESC, id DESC);
SELECT enable_tenant_rls('payroll_loans', true);

CREATE TABLE payroll_loan_installments (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  loan_id         uuid NOT NULL,
  period          char(7) NOT NULL CHECK (period ~ '^[0-9]{4}-(0[1-9]|1[0-2])$'),
  amount_minor    bigint NOT NULL CHECK (amount_minor > 0),
  deducted_minor  bigint NOT NULL DEFAULT 0 CHECK (deducted_minor >= 0),
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','deducted','partial')),
  run_id          uuid,
  UNIQUE (tenant_id, loan_id, period),
  FOREIGN KEY (tenant_id, loan_id) REFERENCES payroll_loans (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX payroll_installments_due_idx ON payroll_loan_installments (tenant_id, period, status);
SELECT enable_tenant_rls('payroll_loan_installments', true);
