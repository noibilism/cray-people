CREATE TABLE plans (
  id          text PRIMARY KEY,
  name        text NOT NULL,
  limits      jsonb NOT NULL DEFAULT '{}'::jsonb,
  modules     text[] NOT NULL DEFAULT '{}',
  active      boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE tenants (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  slug                   text NOT NULL CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,38}[a-z0-9]$'),
  name                   text NOT NULL,
  status                 text NOT NULL DEFAULT 'active' CHECK (status IN ('active','suspended','pending_deletion','deleted')),
  plan_id                text REFERENCES plans(id),
  limits                 jsonb NOT NULL DEFAULT '{}'::jsonb,
  modules                text[] NOT NULL DEFAULT '{}',
  branding               jsonb NOT NULL DEFAULT '{}'::jsonb,
  settings               jsonb NOT NULL DEFAULT '{}'::jsonb,
  country                text,
  default_currency       text,
  allow_support_access   boolean NOT NULL DEFAULT false,
  suspended_at           timestamptz,
  suspend_reason         text,
  deletion_scheduled_at  timestamptz,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX tenants_slug_uq ON tenants (lower(slug));
CREATE INDEX tenants_status_idx ON tenants (status);

-- A tenant may see only itself; platform and system realms see all tenants.
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY tenants_access ON tenants FOR ALL
  USING (id = (SELECT app_tenant_id()) OR (SELECT app_realm()) IN ('platform','system'))
  WITH CHECK (id = (SELECT app_tenant_id()) OR (SELECT app_realm()) IN ('platform','system'));

CREATE TABLE entities (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  code        text NOT NULL,
  name        text NOT NULL,
  legal_name  text,
  country     text NOT NULL,
  currency    text NOT NULL,
  timezone    text NOT NULL DEFAULT 'UTC',
  reg_number  text,
  address     text,
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active','inactive')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code)
);
SELECT enable_tenant_rls('entities');

CREATE TABLE departments (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id   uuid,
  parent_id   uuid,
  code        text NOT NULL,
  name        text NOT NULL,
  active      boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, parent_id) REFERENCES departments (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX departments_entity_idx ON departments (tenant_id, entity_id);
CREATE INDEX departments_parent_idx ON departments (tenant_id, parent_id);
SELECT enable_tenant_rls('departments');

CREATE TABLE grades (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  code        text NOT NULL,
  name        text NOT NULL,
  level       integer NOT NULL DEFAULT 0,
  active      boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code)
);
SELECT enable_tenant_rls('grades');

CREATE TABLE locations (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id   uuid,
  code        text NOT NULL,
  name        text NOT NULL,
  address     text,
  city        text,
  country     text,
  timezone    text,
  active      boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX locations_entity_idx ON locations (tenant_id, entity_id);
SELECT enable_tenant_rls('locations');

CREATE TABLE cost_centres (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id   uuid,
  code        text NOT NULL,
  name        text NOT NULL,
  active      boolean NOT NULL DEFAULT true,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, code),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX cost_centres_entity_idx ON cost_centres (tenant_id, entity_id);
SELECT enable_tenant_rls('cost_centres');
