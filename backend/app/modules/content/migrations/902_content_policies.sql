-- content module: policies and documents library with versions, files and acknowledgements.
CREATE TABLE policies (
  id                       uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id                uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  kind                     text NOT NULL DEFAULT 'policy' CHECK (kind IN ('policy','document')),
  title                    text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
  category                 text NOT NULL DEFAULT 'General' CHECK (char_length(category) BETWEEN 1 AND 80),
  owner                    text NOT NULL DEFAULT '' CHECK (char_length(owner) <= 120),
  status                   text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','archived')),
  requires_acknowledgement boolean NOT NULL DEFAULT false,
  ack_due_days             integer NOT NULL DEFAULT 14 CHECK (ack_due_days BETWEEN 1 AND 365),
  current_version          integer NOT NULL DEFAULT 0 CHECK (current_version >= 0),
  review_date              date,
  last_reminded_at         timestamptz,
  created_by               uuid,
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  published_at             timestamptz,
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE INDEX policies_list_idx ON policies (tenant_id, status, lower(title), id);
CREATE INDEX policies_updated_idx ON policies (tenant_id, updated_at DESC, id DESC);
CREATE INDEX policies_category_idx ON policies (tenant_id, category);
SELECT enable_tenant_rls('policies');

CREATE TABLE policy_files (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  policy_id     uuid NOT NULL,
  storage_key   text NOT NULL CHECK (storage_key LIKE 'tenants/%' AND storage_key NOT LIKE '%..%'),
  original_name text NOT NULL CHECK (char_length(original_name) BETWEEN 1 AND 120),
  content_type  text NOT NULL,
  size_bytes    bigint NOT NULL CHECK (size_bytes > 0),
  sha256        text NOT NULL CHECK (char_length(sha256) = 64),
  uploaded_by   uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, policy_id)   REFERENCES policies (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, uploaded_by) REFERENCES users (tenant_id, id)    ON DELETE SET NULL (uploaded_by)
);
CREATE INDEX policy_files_policy_idx ON policy_files (tenant_id, policy_id);
SELECT enable_tenant_rls('policy_files');

CREATE TABLE policy_versions (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  policy_id    uuid NOT NULL,
  version      integer NOT NULL CHECK (version >= 1),
  status       text NOT NULL CHECK (status IN ('draft','published','superseded')),
  body         text NOT NULL DEFAULT '' CHECK (char_length(body) <= 200000),
  change_note  text NOT NULL DEFAULT '' CHECK (char_length(change_note) <= 500),
  file_id      uuid,
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  published_at timestamptz,
  published_by uuid,
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, policy_id, version),
  FOREIGN KEY (tenant_id, policy_id)   REFERENCES policies (tenant_id, id)      ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, file_id)     REFERENCES policy_files (tenant_id, id)  ON DELETE SET NULL (file_id),
  FOREIGN KEY (tenant_id, created_by)  REFERENCES users (tenant_id, id)         ON DELETE SET NULL (created_by),
  FOREIGN KEY (tenant_id, published_by) REFERENCES users (tenant_id, id)        ON DELETE SET NULL (published_by),
  CHECK ((status = 'draft') = (published_at IS NULL))
);
CREATE UNIQUE INDEX policy_versions_one_published ON policy_versions (tenant_id, policy_id) WHERE status = 'published';
CREATE UNIQUE INDEX policy_versions_one_draft ON policy_versions (tenant_id, policy_id) WHERE status = 'draft';
SELECT enable_tenant_rls('policy_versions');

CREATE TABLE policy_audience (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  policy_id     uuid NOT NULL,
  entity_id     uuid,
  department_id uuid,
  FOREIGN KEY (tenant_id, policy_id)     REFERENCES policies (tenant_id, id)    ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, entity_id)     REFERENCES entities (tenant_id, id)    ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id) ON DELETE CASCADE,
  CHECK ((entity_id IS NULL) <> (department_id IS NULL))
);
CREATE UNIQUE INDEX policy_audience_entity_uq ON policy_audience (tenant_id, policy_id, entity_id) WHERE entity_id IS NOT NULL;
CREATE UNIQUE INDEX policy_audience_dept_uq ON policy_audience (tenant_id, policy_id, department_id) WHERE department_id IS NOT NULL;
SELECT enable_tenant_rls('policy_audience');

CREATE TABLE policy_acknowledgements (
  id              uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id       uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  policy_id       uuid NOT NULL,
  version         integer NOT NULL,
  employee_id     uuid NOT NULL,
  user_id         uuid,
  acknowledged_at timestamptz NOT NULL DEFAULT now(),
  ip              text NOT NULL DEFAULT '' CHECK (char_length(ip) <= 64),
  FOREIGN KEY (tenant_id, policy_id, version) REFERENCES policy_versions (tenant_id, policy_id, version) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id)        REFERENCES employees (tenant_id, id)                       ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, user_id)            REFERENCES users (tenant_id, id)                           ON DELETE SET NULL (user_id)
);
CREATE UNIQUE INDEX policy_acks_once_uq ON policy_acknowledgements (tenant_id, policy_id, version, employee_id);
CREATE INDEX policy_acks_policy_idx ON policy_acknowledgements (tenant_id, policy_id, version, acknowledged_at DESC);
CREATE INDEX policy_acks_employee_idx ON policy_acknowledgements (tenant_id, employee_id, acknowledged_at DESC);
SELECT enable_tenant_rls('policy_acknowledgements');
