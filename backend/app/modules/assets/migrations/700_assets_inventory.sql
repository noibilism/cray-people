-- assets module: device inventory, assignment ledger, issues, leaver recovery cases, stocktakes.
-- Money is (bigint minor units, char(3) currency). Every table is tenant scoped with forced RLS.

CREATE TABLE assets (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id            uuid NOT NULL,
  asset_tag            text NOT NULL CHECK (char_length(asset_tag) BETWEEN 1 AND 40),
  type                 text NOT NULL CHECK (type IN ('laptop','desktop','phone','tablet','monitor','hardware_key','peripheral','access_card','sim','other')),
  make                 text NOT NULL DEFAULT '' CHECK (char_length(make) <= 80),
  model                text NOT NULL DEFAULT '' CHECK (char_length(model) <= 120),
  serial               text CHECK (serial IS NULL OR char_length(serial) BETWEEN 1 AND 80),
  status               text NOT NULL DEFAULT 'in_stock' CHECK (status IN ('in_stock','assigned','repair','retired','lost')),
  condition            text NOT NULL DEFAULT 'good' CHECK (condition IN ('new','good','fair','poor','damaged')),
  location             text NOT NULL DEFAULT '' CHECK (char_length(location) <= 100),
  supplier             text NOT NULL DEFAULT '' CHECK (char_length(supplier) <= 120),
  purchase_date        date,
  purchase_cost_minor  bigint CHECK (purchase_cost_minor IS NULL OR purchase_cost_minor >= 0),
  purchase_currency    char(3),
  warranty_end         date,
  notes                text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 2000),
  assigned_employee_id uuid,
  assigned_at          timestamptz,
  ack_at               timestamptz,
  retired_at           timestamptz,
  retire_reason        text CHECK (retire_reason IS NULL OR char_length(retire_reason) <= 500),
  version              integer NOT NULL DEFAULT 1,
  created_by           uuid,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, entity_id)            REFERENCES entities (tenant_id, id)  ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, assigned_employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by)           REFERENCES users (tenant_id, id)     ON DELETE SET NULL (created_by),
  CHECK ((status = 'assigned') = (assigned_employee_id IS NOT NULL)),
  CHECK ((purchase_cost_minor IS NULL) = (purchase_currency IS NULL)),
  CHECK (status <> 'retired' OR retired_at IS NOT NULL)
);
CREATE UNIQUE INDEX assets_tag_uq ON assets (tenant_id, lower(asset_tag));
CREATE UNIQUE INDEX assets_serial_uq ON assets (tenant_id, lower(serial)) WHERE serial IS NOT NULL;
CREATE INDEX assets_list_idx ON assets (tenant_id, created_at DESC, id DESC);
CREATE INDEX assets_status_idx ON assets (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX assets_entity_idx ON assets (tenant_id, entity_id, created_at DESC, id DESC);
CREATE INDEX assets_holder_idx ON assets (tenant_id, assigned_employee_id) WHERE assigned_employee_id IS NOT NULL;
CREATE INDEX assets_warranty_idx ON assets (tenant_id, warranty_end) WHERE warranty_end IS NOT NULL;
SELECT enable_tenant_rls('assets');

-- One row per assignment. At most one open (returned_at IS NULL) row per asset.
CREATE TABLE asset_assignments (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  asset_id         uuid NOT NULL,
  employee_id      uuid NOT NULL,
  assigned_by      uuid,
  assigned_at      timestamptz NOT NULL DEFAULT now(),
  notes            text NOT NULL DEFAULT '' CHECK (char_length(notes) <= 500),
  acknowledged_at  timestamptz,
  acknowledged_by  uuid,
  returned_at      timestamptz,
  returned_by      uuid,
  return_condition text CHECK (return_condition IS NULL OR return_condition IN ('new','good','fair','poor','damaged')),
  return_notes     text NOT NULL DEFAULT '' CHECK (char_length(return_notes) <= 500),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, asset_id)    REFERENCES assets (tenant_id, id)    ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, assigned_by) REFERENCES users (tenant_id, id)     ON DELETE SET NULL (assigned_by),
  FOREIGN KEY (tenant_id, acknowledged_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (acknowledged_by),
  FOREIGN KEY (tenant_id, returned_by) REFERENCES users (tenant_id, id)     ON DELETE SET NULL (returned_by),
  CHECK (returned_at IS NULL OR returned_at >= assigned_at)
);
CREATE UNIQUE INDEX asset_assignments_open_uq ON asset_assignments (tenant_id, asset_id) WHERE returned_at IS NULL;
CREATE INDEX asset_assignments_asset_idx ON asset_assignments (tenant_id, asset_id, assigned_at DESC);
CREATE INDEX asset_assignments_emp_idx ON asset_assignments (tenant_id, employee_id, returned_at);
SELECT enable_tenant_rls('asset_assignments');

-- Append-only history ledger.
CREATE TABLE asset_events (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  asset_id      uuid NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('created','updated','assigned','returned','acknowledged','repair','restored','retired','lost','found','issue_reported','issue_resolved','stocktake_scanned','imported')),
  employee_id   uuid,
  actor_user_id uuid,
  detail        jsonb NOT NULL DEFAULT '{}'::jsonb,
  created_at    timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, asset_id) REFERENCES assets (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX asset_events_asset_idx ON asset_events (tenant_id, asset_id, created_at DESC, id DESC);
CREATE INDEX asset_events_emp_idx ON asset_events (tenant_id, employee_id, created_at DESC) WHERE employee_id IS NOT NULL;

CREATE FUNCTION asset_events_immutable() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  RAISE EXCEPTION 'asset_events is append-only' USING ERRCODE = 'restrict_violation';
END $$;
CREATE TRIGGER asset_events_no_update BEFORE UPDATE OR DELETE ON asset_events FOR EACH ROW EXECUTE FUNCTION asset_events_immutable();
CREATE TRIGGER asset_events_no_truncate BEFORE TRUNCATE ON asset_events FOR EACH STATEMENT EXECUTE FUNCTION asset_events_immutable();
SELECT enable_tenant_rls('asset_events');

CREATE TABLE asset_issues (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  asset_id         uuid NOT NULL,
  employee_id      uuid NOT NULL,
  reporter_user_id uuid,
  kind             text NOT NULL CHECK (kind IN ('fault','damaged','lost','stolen')),
  description      text NOT NULL CHECK (char_length(description) BETWEEN 1 AND 1000),
  status           text NOT NULL DEFAULT 'open' CHECK (status IN ('open','resolved')),
  resolution       text NOT NULL DEFAULT '' CHECK (char_length(resolution) <= 1000),
  resolved_by      uuid,
  resolved_at      timestamptz,
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, asset_id)    REFERENCES assets (tenant_id, id)    ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, reporter_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (reporter_user_id),
  FOREIGN KEY (tenant_id, resolved_by) REFERENCES users (tenant_id, id)     ON DELETE SET NULL (resolved_by),
  CHECK ((status = 'resolved') = (resolved_at IS NOT NULL))
);
CREATE INDEX asset_issues_status_idx ON asset_issues (tenant_id, status, created_at DESC, id DESC);
CREATE INDEX asset_issues_asset_idx ON asset_issues (tenant_id, asset_id, created_at DESC);
CREATE INDEX asset_issues_emp_idx ON asset_issues (tenant_id, employee_id, created_at DESC);
SELECT enable_tenant_rls('asset_issues');

-- Opened by the employee.terminated event: one recovery case per leaver.
CREATE TABLE asset_recovery_cases (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id uuid NOT NULL,
  last_day    date,
  reason      text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
  status      text NOT NULL DEFAULT 'open' CHECK (status IN ('open','closed')),
  opened_at   timestamptz NOT NULL DEFAULT now(),
  closed_at   timestamptz,
  UNIQUE (tenant_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  CHECK ((status = 'closed') = (closed_at IS NOT NULL))
);
CREATE INDEX asset_recovery_status_idx ON asset_recovery_cases (tenant_id, status, opened_at DESC);
SELECT enable_tenant_rls('asset_recovery_cases');

CREATE TABLE stocktakes (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  entity_id     uuid,
  name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 120),
  location      text NOT NULL DEFAULT '' CHECK (char_length(location) <= 100),
  status        text NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress','completed','cancelled')),
  due_date      date,
  started_by    uuid,
  started_at    timestamptz NOT NULL DEFAULT now(),
  completed_at  timestamptz,
  expected_count integer NOT NULL DEFAULT 0 CHECK (expected_count >= 0),
  counted_count  integer NOT NULL DEFAULT 0 CHECK (counted_count >= 0),
  missing_count  integer NOT NULL DEFAULT 0 CHECK (missing_count >= 0),
  unexpected_count integer NOT NULL DEFAULT 0 CHECK (unexpected_count >= 0),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, entity_id)  REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, started_by) REFERENCES users (tenant_id, id)    ON DELETE SET NULL (started_by),
  CHECK ((status = 'in_progress') = (completed_at IS NULL))
);
-- one running stocktake per entity scope (NULL entity = whole tenant)
CREATE UNIQUE INDEX stocktakes_running_uq ON stocktakes (tenant_id, coalesce(entity_id, '00000000-0000-0000-0000-000000000000'::uuid)) WHERE status = 'in_progress';
CREATE INDEX stocktakes_list_idx ON stocktakes (tenant_id, started_at DESC, id DESC);
SELECT enable_tenant_rls('stocktakes');

CREATE TABLE stocktake_items (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  stocktake_id  uuid NOT NULL,
  asset_id      uuid,
  asset_tag     text NOT NULL CHECK (char_length(asset_tag) BETWEEN 1 AND 40),
  expected      boolean NOT NULL,
  scanned       boolean NOT NULL DEFAULT false,
  scanned_at    timestamptz,
  scanned_by    uuid,
  FOREIGN KEY (tenant_id, stocktake_id) REFERENCES stocktakes (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, asset_id)     REFERENCES assets (tenant_id, id)     ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, scanned_by)   REFERENCES users (tenant_id, id)      ON DELETE SET NULL (scanned_by),
  CHECK (expected OR scanned),
  CHECK (scanned = (scanned_at IS NOT NULL))
);
CREATE UNIQUE INDEX stocktake_items_tag_uq ON stocktake_items (tenant_id, stocktake_id, lower(asset_tag));
CREATE INDEX stocktake_items_state_idx ON stocktake_items (tenant_id, stocktake_id, expected, scanned);
CREATE INDEX stocktake_items_asset_idx ON stocktake_items (tenant_id, asset_id) WHERE asset_id IS NOT NULL;
SELECT enable_tenant_rls('stocktake_items');
