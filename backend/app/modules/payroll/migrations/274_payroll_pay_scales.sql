-- Pay structures: what a level (grade) earns, either everywhere (department_id NULL) or in one department
-- (and its sub departments, nearest department wins). One amount per level, department scope and currency.
-- An employee's pay is filled from the best match when they join, and can be re-applied from the employee page.
-- Same sensitivity as the rest of payroll configuration: platform and impersonation realms read zero rows.

CREATE TABLE payroll_pay_scales (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  grade_id       uuid NOT NULL,
  department_id  uuid,
  currency       char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  gross_minor    bigint NOT NULL CHECK (gross_minor BETWEEN 1 AND 4503599627370496),
  structure_id   uuid,
  status         text NOT NULL DEFAULT 'active' CHECK (status IN ('active','archived')),
  updated_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, grade_id)      REFERENCES grades (tenant_id, id)              ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id)         ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, structure_id)  REFERENCES payroll_structures (tenant_id, id)  ON DELETE RESTRICT
);
-- at most one active amount per level, department scope and currency (department NULL = global)
CREATE UNIQUE INDEX payroll_pay_scales_key ON payroll_pay_scales
  (tenant_id, grade_id, currency, COALESCE(department_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE status = 'active';
CREATE INDEX payroll_pay_scales_dept_idx ON payroll_pay_scales (tenant_id, department_id) WHERE department_id IS NOT NULL;
SELECT enable_tenant_rls('payroll_pay_scales', true);

-- where an employee's pay came from: filled from a pay structure, or typed in by hand
ALTER TABLE payroll_pay_profiles ADD COLUMN IF NOT EXISTS pay_source text NOT NULL DEFAULT 'manual' CHECK (pay_source IN ('scale','manual'));
ALTER TABLE payroll_pay_profiles ADD COLUMN IF NOT EXISTS scale_id uuid;
