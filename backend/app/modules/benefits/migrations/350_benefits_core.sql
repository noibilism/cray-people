-- benefits: providers, plans, eligibility, dependants, open-enrolment windows and enrolments.
-- Money is bigint minor units with a char(3) currency. Premiums are per employee per month.

CREATE TABLE benefit_providers (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  kind          text NOT NULL DEFAULT 'hmo' CHECK (kind IN ('hmo','insurer','pension','wellness','other')),
  contact_email text CHECK (contact_email IS NULL OR char_length(contact_email) <= 200),
  phone         text CHECK (phone IS NULL OR char_length(phone) <= 40),
  active        boolean NOT NULL DEFAULT true,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX benefit_providers_name_uq ON benefit_providers (tenant_id, lower(name));
SELECT enable_tenant_rls('benefit_providers');

CREATE TABLE benefit_plans (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  provider_id           uuid,
  name                  text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  category              text NOT NULL DEFAULT 'hmo' CHECK (category IN ('hmo','pension_addon','life','wellness')),
  description           text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
  currency              char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  employee_premium_minor bigint NOT NULL DEFAULT 0 CHECK (employee_premium_minor >= 0),
  employer_premium_minor bigint NOT NULL DEFAULT 0 CHECK (employer_premium_minor >= 0),
  per_dependant_minor   bigint NOT NULL DEFAULT 0 CHECK (per_dependant_minor >= 0),
  max_dependants        integer NOT NULL DEFAULT 0 CHECK (max_dependants BETWEEN 0 AND 12),
  min_grade_level       integer CHECK (min_grade_level IS NULL OR min_grade_level BETWEEN 1 AND 20),
  active                boolean NOT NULL DEFAULT true,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, provider_id) REFERENCES benefit_providers (tenant_id, id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX benefit_plans_name_uq ON benefit_plans (tenant_id, lower(name), currency);
CREATE INDEX benefit_plans_list_idx ON benefit_plans (tenant_id, category, active, lower(name));
CREATE INDEX benefit_plans_provider_idx ON benefit_plans (tenant_id, provider_id);
SELECT enable_tenant_rls('benefit_plans');

-- Eligibility by entity: no rows = every entity whose currency matches the plan.
CREATE TABLE benefit_plan_entities (
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_id   uuid NOT NULL,
  entity_id uuid NOT NULL,
  PRIMARY KEY (tenant_id, plan_id, entity_id),
  FOREIGN KEY (tenant_id, plan_id) REFERENCES benefit_plans (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX benefit_plan_entities_entity_idx ON benefit_plan_entities (tenant_id, entity_id);
SELECT enable_tenant_rls('benefit_plan_entities');

CREATE TABLE benefit_dependants (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id           uuid NOT NULL,
  name                  text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 120),
  relationship          text NOT NULL CHECK (relationship IN ('spouse','child','parent','other')),
  dob                   date NOT NULL,
  document_status       text NOT NULL DEFAULT 'missing' CHECK (document_status IN ('missing','submitted','verified','rejected')),
  document_key          text,
  document_name         text,
  document_content_type text,
  document_uploaded_at  timestamptz,
  verified_by           uuid,
  verified_at           timestamptz,
  review_note           text NOT NULL DEFAULT '' CHECK (char_length(review_note) <= 500),
  deleted_at            timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, verified_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (verified_by)
);
CREATE UNIQUE INDEX benefit_dependants_uq ON benefit_dependants (tenant_id, employee_id, lower(name), dob) WHERE deleted_at IS NULL;
CREATE INDEX benefit_dependants_emp_idx ON benefit_dependants (tenant_id, employee_id, created_at, id) WHERE deleted_at IS NULL;
CREATE INDEX benefit_dependants_review_idx ON benefit_dependants (tenant_id, document_status) WHERE deleted_at IS NULL;
SELECT enable_tenant_rls('benefit_dependants', true);

CREATE TABLE benefit_open_enrolments (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name           text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  opens_on       date NOT NULL,
  closes_on      date NOT NULL,
  effective_date date NOT NULL,
  entity_id      uuid,
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','closed')),
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  closed_at      timestamptz,
  UNIQUE (tenant_id, id),
  CHECK (closes_on >= opens_on),
  CHECK (effective_date > closes_on),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE INDEX benefit_open_enrolments_idx ON benefit_open_enrolments (tenant_id, status, opens_on DESC, id DESC);
SELECT enable_tenant_rls('benefit_open_enrolments');

-- status: 'active' or 'cancelled'. An active row whose effective_date is in the future is shown as pending.
CREATE TABLE benefit_enrolments (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id            uuid NOT NULL,
  entity_id              uuid NOT NULL,
  plan_id                uuid NOT NULL,
  category               text NOT NULL CHECK (category IN ('hmo','pension_addon','life','wellness')),
  window_id              uuid,
  status                 text NOT NULL DEFAULT 'active' CHECK (status IN ('active','cancelled')),
  effective_date         date NOT NULL,
  end_date               date,
  employee_premium_minor bigint NOT NULL CHECK (employee_premium_minor >= 0),
  employer_premium_minor bigint NOT NULL CHECK (employer_premium_minor >= 0),
  currency               char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  dependants_count       integer NOT NULL DEFAULT 0 CHECK (dependants_count >= 0),
  cancel_reason          text NOT NULL DEFAULT '' CHECK (char_length(cancel_reason) <= 500),
  source                 text NOT NULL DEFAULT 'app' CHECK (source IN ('app','seed','admin','system')),
  created_by             uuid,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK ((status = 'cancelled') = (end_date IS NOT NULL)),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, plan_id) REFERENCES benefit_plans (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, window_id) REFERENCES benefit_open_enrolments (tenant_id, id) ON DELETE SET NULL (window_id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
-- one live enrolment per employee and category
CREATE UNIQUE INDEX benefit_enrolments_live_uq ON benefit_enrolments (tenant_id, employee_id, category) WHERE status = 'active';
CREATE INDEX benefit_enrolments_emp_idx ON benefit_enrolments (tenant_id, employee_id, created_at DESC, id DESC);
CREATE INDEX benefit_enrolments_plan_idx ON benefit_enrolments (tenant_id, plan_id, status);
CREATE INDEX benefit_enrolments_entity_idx ON benefit_enrolments (tenant_id, entity_id, status, effective_date DESC, id DESC);
CREATE INDEX benefit_enrolments_payroll_idx ON benefit_enrolments (tenant_id, entity_id, effective_date, end_date);
SELECT enable_tenant_rls('benefit_enrolments', true);

CREATE TABLE benefit_enrolment_dependants (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  enrolment_id  uuid NOT NULL,
  dependant_id  uuid NOT NULL,
  PRIMARY KEY (tenant_id, enrolment_id, dependant_id),
  FOREIGN KEY (tenant_id, enrolment_id) REFERENCES benefit_enrolments (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, dependant_id) REFERENCES benefit_dependants (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX benefit_enrolment_dependants_dep_idx ON benefit_enrolment_dependants (tenant_id, dependant_id);
SELECT enable_tenant_rls('benefit_enrolment_dependants', true);
