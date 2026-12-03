-- People: saved list views (filters and sort), CSV import batches, step-up MFA bookkeeping for reveals.

CREATE TABLE people_saved_views (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id    uuid NOT NULL,
  name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
  filters    jsonb NOT NULL DEFAULT '{}'::jsonb,
  sort       text NOT NULL DEFAULT 'name' CHECK (sort IN ('name','-name','start_date','-start_date','number')),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX people_saved_views_name_uq ON people_saved_views (tenant_id, user_id, lower(name));
SELECT enable_tenant_rls('people_saved_views');

CREATE TABLE people_import_batches (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  actor_user_id uuid,
  filename      text NOT NULL,
  sha256        char(64) NOT NULL,
  dry_run       boolean NOT NULL,
  total_rows    integer NOT NULL,
  created_count integer NOT NULL,
  updated_count integer NOT NULL,
  skipped_count integer NOT NULL,
  failed_count  integer NOT NULL,
  errors        jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, actor_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (actor_user_id)
);
CREATE INDEX people_import_batches_idx ON people_import_batches (tenant_id, created_at DESC);
SELECT enable_tenant_rls('people_import_batches');

CREATE TABLE people_stepup (
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id   uuid NOT NULL,
  last_step bigint NOT NULL DEFAULT 0,
  used_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, user_id),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('people_stepup');
