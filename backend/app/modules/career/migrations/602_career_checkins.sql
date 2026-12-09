-- Career and Growth v1.1: quarterly check-ins with confirmation, the company wide plan due date, and sent reminders.
-- Additive only. Check-ins carry free text notes, so the table is sensitive like career_plans: the platform and
-- support (impersonation) realms read nothing from it.

-- One check-in per plan per calendar quarter. Each side confirms on its own; a confirmation is final in v1.
-- HR confirmation is optional and records that the mapping or promotion discussion happened. It changes no level, pay or title.
CREATE TABLE career_checkins (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_id               uuid NOT NULL,
  period                text NOT NULL CHECK (period ~ '^[0-9]{4}-Q[1-4]$'),
  period_start          date NOT NULL,
  period_end            date NOT NULL,
  employee_confirmed_at timestamptz,
  employee_confirmed_by uuid,
  employee_note         text CHECK (employee_note IS NULL OR char_length(employee_note) <= 1000),
  manager_confirmed_at  timestamptz,
  manager_confirmed_by  uuid,
  manager_note          text CHECK (manager_note IS NULL OR char_length(manager_note) <= 1000),
  hr_confirmed_at       timestamptz,
  hr_confirmed_by       uuid,
  hr_note               text CHECK (hr_note IS NULL OR char_length(hr_note) <= 1000),
  created_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, plan_id, period),
  CHECK (period_end >= period_start),
  CHECK ((employee_confirmed_at IS NULL) = (employee_confirmed_by IS NULL)),
  CHECK ((manager_confirmed_at  IS NULL) = (manager_confirmed_by  IS NULL)),
  CHECK ((hr_confirmed_at       IS NULL) = (hr_confirmed_by       IS NULL)),
  CHECK (employee_note IS NULL OR employee_confirmed_at IS NOT NULL),
  CHECK (manager_note  IS NULL OR manager_confirmed_at  IS NOT NULL),
  CHECK (hr_note       IS NULL OR hr_confirmed_at       IS NOT NULL),
  FOREIGN KEY (tenant_id, plan_id) REFERENCES career_plans (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX career_checkins_period_idx ON career_checkins (tenant_id, period_start DESC);
SELECT enable_tenant_rls('career_checkins', true);

-- One row per tenant: the date by which everyone mapped should have a development plan with at least one goal.
-- Information only: nothing is ever blocked because of it.
CREATE TABLE career_settings (
  tenant_id     uuid PRIMARY KEY REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_due_date date,
  updated_by    uuid,
  updated_at    timestamptz NOT NULL DEFAULT now()
);
SELECT enable_tenant_rls('career_settings');

-- Reminders already sent. The key says which reminder to whom (never any note or goal text), so a rerun never repeats one.
CREATE TABLE career_reminders (
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  key       text NOT NULL CHECK (char_length(key) BETWEEN 1 AND 200),
  sent_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, key)
);
SELECT enable_tenant_rls('career_reminders', true);
