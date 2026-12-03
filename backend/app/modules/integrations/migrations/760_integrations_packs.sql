-- integrations module: access packs (role/department/entity/grade -> per app grants).
CREATE TABLE integration_access_packs (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  description  text NOT NULL DEFAULT '' CHECK (char_length(description) <= 500),
  department   text NOT NULL DEFAULT '' CHECK (char_length(department) <= 120),
  entity       text NOT NULL DEFAULT '' CHECK (char_length(entity) <= 120),
  grade        text NOT NULL DEFAULT '' CHECK (char_length(grade) <= 120),
  role_key     text NOT NULL DEFAULT '' CHECK (char_length(role_key) <= 120),
  auto_assign  boolean NOT NULL DEFAULT true,
  baseline     boolean NOT NULL DEFAULT false,
  active       boolean NOT NULL DEFAULT true,
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE UNIQUE INDEX integration_access_packs_name_uq ON integration_access_packs (tenant_id, lower(name));
CREATE UNIQUE INDEX integration_access_packs_baseline_uq ON integration_access_packs (tenant_id) WHERE baseline;
CREATE INDEX integration_access_packs_list_idx ON integration_access_packs (tenant_id, baseline DESC, lower(name), id);
SELECT enable_tenant_rls('integration_access_packs');

CREATE TABLE integration_pack_apps (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  pack_id           uuid NOT NULL,
  provider          text NOT NULL CHECK (provider IN ('google_workspace','slack','jira','github','gitlab','zoho_books','microsoft_365','notion','figma','zoom','aws_iam')),
  items             jsonb NOT NULL DEFAULT '[]'::jsonb,
  approval_required boolean NOT NULL DEFAULT false,
  created_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, pack_id, provider),
  FOREIGN KEY (tenant_id, pack_id) REFERENCES integration_access_packs (tenant_id, id) ON DELETE RESTRICT
);
SELECT enable_tenant_rls('integration_pack_apps');
