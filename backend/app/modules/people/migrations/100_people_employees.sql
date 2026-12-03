-- Canonical employee record. Other modules reference employees (tenant_id, id) with composite FKs.
-- The people module may ADD columns/tables in 101+ but must not rename or drop these columns.
CREATE TABLE employees (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id       uuid NOT NULL,
  employee_number text NOT NULL,
  first_name      text NOT NULL,
  last_name       text NOT NULL,
  preferred_name  text,
  work_email      text NOT NULL,
  personal_email  text,
  phone           text,
  department_id   uuid,
  grade_id        uuid,
  location_id     uuid,
  cost_centre_id  uuid,
  manager_id      uuid,
  user_id         uuid,
  job_title       text NOT NULL,
  employment_type text NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time','part_time','contract','intern')),
  status          text NOT NULL DEFAULT 'active' CHECK (status IN ('onboarding','active','on_leave','notice','terminated')),
  start_date      date NOT NULL,
  probation_end   date,
  end_date        date,
  country         char(2) NOT NULL,
  pay_currency    char(3) NOT NULL,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, employee_number),
  FOREIGN KEY (tenant_id, entity_id)      REFERENCES entities (tenant_id, id)    ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, department_id)  REFERENCES departments (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, grade_id)       REFERENCES grades (tenant_id, id)      ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, location_id)    REFERENCES locations (tenant_id, id)   ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, cost_centre_id) REFERENCES cost_centres (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, manager_id)     REFERENCES employees (tenant_id, id)   ON DELETE SET NULL (manager_id),
  FOREIGN KEY (tenant_id, user_id)        REFERENCES users (tenant_id, id)       ON DELETE SET NULL (user_id)
);
CREATE UNIQUE INDEX employees_email_uq ON employees (tenant_id, lower(work_email));
CREATE UNIQUE INDEX employees_user_uq ON employees (tenant_id, user_id) WHERE user_id IS NOT NULL;
CREATE INDEX employees_entity_idx ON employees (tenant_id, entity_id, status);
CREATE INDEX employees_dept_idx ON employees (tenant_id, department_id);
CREATE INDEX employees_manager_idx ON employees (tenant_id, manager_id) WHERE manager_id IS NOT NULL;
CREATE INDEX employees_name_idx ON employees (tenant_id, lower(last_name), lower(first_name), id);
CREATE INDEX employees_start_idx ON employees (tenant_id, start_date);
SELECT enable_tenant_rls('employees');
