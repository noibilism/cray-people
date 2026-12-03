-- People: employment history (effective dated, supports scheduled changes) and change requests.

CREATE TABLE employment_history (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id    uuid NOT NULL,
  kind           text NOT NULL CHECK (kind IN ('hired','job_change','promotion','transfer','manager_change','status_change','termination','profile')),
  state          text NOT NULL DEFAULT 'applied' CHECK (state IN ('applied','scheduled','cancelled')),
  effective_date date NOT NULL,
  description    text NOT NULL,
  changes        jsonb NOT NULL DEFAULT '{}'::jsonb,
  reason         text,
  actor_user_id  uuid,
  actor_name     text,
  applied_at     timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id)   REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, actor_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (actor_user_id)
);
CREATE INDEX employment_history_emp_idx ON employment_history (tenant_id, employee_id, effective_date DESC, created_at DESC);
CREATE INDEX employment_history_due_idx ON employment_history (tenant_id, effective_date) WHERE state = 'scheduled';
CREATE INDEX employment_history_recent_idx ON employment_history (tenant_id, effective_date DESC, kind);
SELECT enable_tenant_rls('employment_history');

CREATE TABLE change_requests (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id     uuid NOT NULL,
  field           text NOT NULL CHECK (field IN ('legal_name','date_of_birth','address','emergency_contact_name','emergency_contact_phone','emergency_contact_relationship','bank_account','phone')),
  current_display text,
  new_value       text,
  new_value_enc   text,
  details         jsonb NOT NULL DEFAULT '{}'::jsonb,
  status          text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','approved','rejected','cancelled')),
  reason          text,
  requested_by    uuid,
  decided_by      uuid,
  decided_at      timestamptz,
  created_at      timestamptz NOT NULL DEFAULT now(),
  updated_at      timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK ((new_value IS NOT NULL) <> (new_value_enc IS NOT NULL)),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, requested_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (requested_by),
  FOREIGN KEY (tenant_id, decided_by)   REFERENCES users (tenant_id, id) ON DELETE SET NULL (decided_by)
);
CREATE UNIQUE INDEX change_requests_pending_uq ON change_requests (tenant_id, employee_id, field) WHERE status = 'pending';
CREATE INDEX change_requests_emp_idx ON change_requests (tenant_id, employee_id, created_at DESC, id);
CREATE INDEX change_requests_status_idx ON change_requests (tenant_id, status, created_at DESC, id);
SELECT enable_tenant_rls('change_requests', true);
