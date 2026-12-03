-- lifecycle module: per employee onboarding and offboarding cases and their tasks.
CREATE TABLE lifecycle_cases (
  id                  uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id           uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  kind                text NOT NULL CHECK (kind IN ('onboarding','offboarding')),
  employee_id         uuid NOT NULL,
  template_id         uuid,
  status              text NOT NULL DEFAULT 'active' CHECK (status IN ('active','completed','cancelled')),
  anchor_date         date NOT NULL,                      -- start date (onboarding) or last day (offboarding)
  reason              text NOT NULL DEFAULT '' CHECK (reason IN ('','resignation','dismissal','redundancy','end_of_contract','retirement','other')),
  access_status       text NOT NULL DEFAULT 'scheduled' CHECK (access_status IN ('scheduled','revoking','revoked')),
  access_revoked_at   timestamptz,
  handover            jsonb NOT NULL DEFAULT '[]'::jsonb,
  final_pay_status    text NOT NULL DEFAULT '' CHECK (final_pay_status IN ('','flagged','ready','paid')),
  final_pay_currency  text NOT NULL DEFAULT '' CHECK (char_length(final_pay_currency) <= 3),
  final_pay_minor     bigint CHECK (final_pay_minor IS NULL OR final_pay_minor >= 0),
  final_pay_notes     text NOT NULL DEFAULT '' CHECK (char_length(final_pay_notes) <= 1000),
  exit_status         text NOT NULL DEFAULT '' CHECK (exit_status IN ('','scheduled','done','declined')),
  exit_scheduled_at   timestamptz,
  exit_notes          text NOT NULL DEFAULT '' CHECK (char_length(exit_notes) <= 5000),
  retention_until     date,
  purged_at           timestamptz,
  started_by          uuid,
  completed_at        timestamptz,
  created_at          timestamptz NOT NULL DEFAULT now(),
  updated_at          timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, template_id) REFERENCES lifecycle_templates (tenant_id, id) ON DELETE SET NULL (template_id)
);
CREATE UNIQUE INDEX lifecycle_cases_active_uq ON lifecycle_cases (tenant_id, kind, employee_id) WHERE status = 'active';
CREATE INDEX lifecycle_cases_list_idx ON lifecycle_cases (tenant_id, kind, status, created_at DESC, id DESC);
CREATE INDEX lifecycle_cases_emp_idx ON lifecycle_cases (tenant_id, employee_id);
CREATE INDEX lifecycle_cases_retention_idx ON lifecycle_cases (retention_until) WHERE kind = 'offboarding' AND purged_at IS NULL;
SELECT enable_tenant_rls('lifecycle_cases', true);

CREATE TABLE lifecycle_tasks (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  case_id      uuid NOT NULL,
  position     integer NOT NULL CHECK (position >= 0),
  key          text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
  title        text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
  description  text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
  owner_role   text NOT NULL CHECK (owner_role IN ('hr','it','manager','employee','finance')),
  task_type    text NOT NULL CHECK (task_type IN ('manual','provisioning','document','asset')),
  provider     text NOT NULL DEFAULT '',
  due_date     date,
  depends_on   text[] NOT NULL DEFAULT '{}',
  status       text NOT NULL DEFAULT 'open' CHECK (status IN ('open','done')),
  completed_by uuid,
  completed_at timestamptz,
  auto         boolean NOT NULL DEFAULT false,         -- completed by an event, not a person
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, case_id, key),
  FOREIGN KEY (tenant_id, case_id) REFERENCES lifecycle_cases (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX lifecycle_tasks_case_idx ON lifecycle_tasks (tenant_id, case_id, position);
SELECT enable_tenant_rls('lifecycle_tasks');

-- Devices an employee holds, kept from asset.assigned / asset.returned events (the assets module owns the asset records).
CREATE TABLE lifecycle_asset_holdings (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id  uuid NOT NULL,
  asset_id     uuid NOT NULL,
  name         text NOT NULL DEFAULT 'Device' CHECK (char_length(name) <= 200),
  tag          text NOT NULL DEFAULT '' CHECK (char_length(tag) <= 100),
  status       text NOT NULL DEFAULT 'assigned' CHECK (status IN ('assigned','returned')),
  assigned_at  timestamptz NOT NULL DEFAULT now(),
  returned_at  timestamptz,
  UNIQUE (tenant_id, asset_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX lifecycle_holdings_emp_idx ON lifecycle_asset_holdings (tenant_id, employee_id, status);
SELECT enable_tenant_rls('lifecycle_asset_holdings');
