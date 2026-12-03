-- lifecycle module: onboarding and offboarding templates.
CREATE TABLE lifecycle_templates (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  kind        text NOT NULL CHECK (kind IN ('onboarding','offboarding')),
  name        text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
  active      boolean NOT NULL DEFAULT true,
  is_default  boolean NOT NULL DEFAULT false,
  created_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE UNIQUE INDEX lifecycle_templates_name_uq ON lifecycle_templates (tenant_id, kind, lower(name));
CREATE UNIQUE INDEX lifecycle_templates_default_uq ON lifecycle_templates (tenant_id, kind) WHERE is_default;
SELECT enable_tenant_rls('lifecycle_templates');

CREATE TABLE lifecycle_template_tasks (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  template_id    uuid NOT NULL,
  position       integer NOT NULL CHECK (position >= 0),
  key            text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{0,39}$'),
  title          text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
  description    text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
  owner_role     text NOT NULL CHECK (owner_role IN ('hr','it','manager','employee','finance')),
  task_type      text NOT NULL DEFAULT 'manual' CHECK (task_type IN ('manual','provisioning','document','asset')),
  provider       text NOT NULL DEFAULT '' CHECK (provider IN ('','google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  due_offset_days integer NOT NULL DEFAULT 0 CHECK (due_offset_days BETWEEN -365 AND 365),
  depends_on     text[] NOT NULL DEFAULT '{}',
  UNIQUE (tenant_id, template_id, key),
  FOREIGN KEY (tenant_id, template_id) REFERENCES lifecycle_templates (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('lifecycle_template_tasks');
