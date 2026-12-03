-- integrations module: provisioning actions (status machine), accounts and manual tasks.
-- Status machine: awaiting_approval -> pending -> running -> done | failed | manual
--                 failed -> pending (retry), manual -> done (task completed), pending|awaiting_approval|failed -> cancelled.
CREATE TABLE integration_actions (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  idempotency_key  text NOT NULL CHECK (char_length(idempotency_key) BETWEEN 8 AND 128),
  employee_id      uuid,
  person_name      text NOT NULL DEFAULT '' CHECK (char_length(person_name) <= 200),
  person_email     text NOT NULL DEFAULT '' CHECK (char_length(person_email) <= 254),
  provider         text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  kind             text NOT NULL CHECK (kind IN ('create','update','suspend','activate','delete','add_group','remove_group')),
  event_kind       text NOT NULL CHECK (event_kind IN ('joiner','mover','leaver','manual')),
  anchor_date      date,
  title            text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 300),
  status           text NOT NULL DEFAULT 'pending' CHECK (status IN ('awaiting_approval','pending','running','done','failed','manual','cancelled')),
  manual           boolean NOT NULL DEFAULT false,
  user_spec        jsonb NOT NULL,
  group_ref        jsonb,
  depends_on       text[] NOT NULL DEFAULT '{}',
  run_at           timestamptz NOT NULL,
  next_attempt_at  timestamptz NOT NULL,
  attempts         integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
  max_attempts     integer NOT NULL DEFAULT 5 CHECK (max_attempts BETWEEN 1 AND 20),
  retries          integer NOT NULL DEFAULT 0 CHECK (retries >= 0),
  lease_until      timestamptz,
  last_error       text NOT NULL DEFAULT '' CHECK (char_length(last_error) <= 600),
  external_id      text NOT NULL DEFAULT '' CHECK (char_length(external_id) <= 200),
  simulated        boolean NOT NULL DEFAULT false,
  reason           text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 300),
  started_at       timestamptz,
  finished_at      timestamptz,
  approved_by      uuid,
  approved_at      timestamptz,
  requested_by     uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, idempotency_key),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, approved_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (approved_by),
  FOREIGN KEY (tenant_id, requested_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (requested_by)
);
-- activity log default sort and filters
CREATE INDEX integration_actions_log_idx ON integration_actions (tenant_id, created_at DESC, id DESC);
CREATE INDEX integration_actions_status_idx ON integration_actions (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX integration_actions_provider_idx ON integration_actions (tenant_id, provider, created_at DESC, id DESC);
-- worker claim query
CREATE INDEX integration_actions_due_idx ON integration_actions (tenant_id, next_attempt_at, id) WHERE status IN ('pending','running');
CREATE INDEX integration_actions_employee_idx ON integration_actions (tenant_id, employee_id, event_kind, created_at DESC);
CREATE INDEX integration_actions_deps_idx ON integration_actions USING gin (depends_on);
SELECT enable_tenant_rls('integration_actions');

CREATE TABLE integration_accounts (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id    uuid NOT NULL,
  provider       text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  external_id    text NOT NULL DEFAULT '' CHECK (char_length(external_id) <= 200),
  state          text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','active','suspended','deleted')),
  items          jsonb NOT NULL DEFAULT '[]'::jsonb,
  last_action_at timestamptz,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, employee_id, provider),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX integration_accounts_provider_idx ON integration_accounts (tenant_id, provider, state);
CREATE INDEX integration_accounts_external_idx ON integration_accounts (tenant_id, provider, external_id) WHERE external_id <> '';
SELECT enable_tenant_rls('integration_accounts');

CREATE TABLE integration_manual_tasks (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  provider      text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  title         text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 300),
  instructions  text NOT NULL DEFAULT '' CHECK (char_length(instructions) <= 3000),
  person_name   text NOT NULL DEFAULT '' CHECK (char_length(person_name) <= 200),
  person_email  text NOT NULL DEFAULT '' CHECK (char_length(person_email) <= 254),
  employee_id   uuid,
  action_id     uuid,
  status        text NOT NULL DEFAULT 'open' CHECK (status IN ('open','done')),
  due_date      date,
  created_by    uuid,
  completed_by  uuid,
  completed_at  timestamptz,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, action_id) REFERENCES integration_actions (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by),
  FOREIGN KEY (tenant_id, completed_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (completed_by),
  CHECK ((status = 'done') = (completed_at IS NOT NULL))
);
CREATE UNIQUE INDEX integration_manual_tasks_action_uq ON integration_manual_tasks (tenant_id, action_id) WHERE action_id IS NOT NULL;
CREATE INDEX integration_manual_tasks_list_idx ON integration_manual_tasks (tenant_id, status, due_date NULLS LAST, created_at DESC, id DESC);
SELECT enable_tenant_rls('integration_manual_tasks');
