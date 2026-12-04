-- Pay components: the building blocks of pay. Earnings (basic, housing, transport and so on) and deductions
-- (cooperative, union dues and so on) are defined once per tenant, or for one entity, and then carried as lines by
-- pay structures (what a level earns) and by each employee's pay record.
-- Tax and pension are not components: they stay calculated by the country rules at every run.
-- Same sensitivity as the rest of payroll configuration: platform and impersonation realms read zero rows.

CREATE TABLE payroll_components (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id     uuid,                       -- NULL = every entity of the tenant
  code          text NOT NULL CHECK (code ~ '^[A-Za-z0-9_-]{1,30}$'),
  name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
  kind          text NOT NULL CHECK (kind IN ('earning','deduction')),
  calc          text NOT NULL DEFAULT 'fixed' CHECK (calc IN ('fixed','percent_basic','percent_gross')),
  default_minor bigint NOT NULL DEFAULT 0 CHECK (default_minor BETWEEN 0 AND 4503599627370496),
  default_bp    integer NOT NULL DEFAULT 0 CHECK (default_bp BETWEEN 0 AND 10000),
  is_basic      boolean NOT NULL DEFAULT false,
  taxable       boolean NOT NULL DEFAULT true,
  pensionable   boolean NOT NULL DEFAULT false,
  pre_tax       boolean NOT NULL DEFAULT false,
  prorate       boolean NOT NULL DEFAULT true,
  sort_order    integer NOT NULL DEFAULT 100,
  status        text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  -- basic pay is an earning with a fixed amount; a gross based percentage only makes sense for deductions
  CHECK (NOT is_basic OR (kind = 'earning' AND calc = 'fixed')),
  CHECK (kind = 'deduction' OR calc <> 'percent_gross')
);
CREATE UNIQUE INDEX payroll_components_code_uq ON payroll_components (tenant_id, upper(code));
-- at most one active basic pay component per scope (tenant wide, or one entity)
CREATE UNIQUE INDEX payroll_components_basic_uq ON payroll_components
  (tenant_id, COALESCE(entity_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE is_basic AND status = 'active';
SELECT enable_tenant_rls('payroll_components', true);

-- the lines of a pay structure: one amount (or percentage) per component
CREATE TABLE payroll_pay_scale_lines (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  scale_id      uuid NOT NULL,
  component_id  uuid NOT NULL,
  amount_minor  bigint NOT NULL DEFAULT 0 CHECK (amount_minor BETWEEN 0 AND 4503599627370496),
  percent_bp    integer NOT NULL DEFAULT 0 CHECK (percent_bp BETWEEN 0 AND 10000),
  PRIMARY KEY (scale_id, component_id),
  FOREIGN KEY (tenant_id, scale_id)     REFERENCES payroll_pay_scales (tenant_id, id)     ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, component_id) REFERENCES payroll_components (tenant_id, id)     ON DELETE RESTRICT
);
CREATE INDEX payroll_pay_scale_lines_comp_idx ON payroll_pay_scale_lines (tenant_id, component_id);
SELECT enable_tenant_rls('payroll_pay_scale_lines', true);

ALTER TABLE payroll_pay_profiles DROP CONSTRAINT IF EXISTS payroll_pay_profiles_scale_fk;
ALTER TABLE payroll_pay_profiles ADD CONSTRAINT payroll_pay_profiles_scale_fk
  FOREIGN KEY (tenant_id, scale_id) REFERENCES payroll_pay_scales (tenant_id, id) ON DELETE SET NULL (scale_id);
