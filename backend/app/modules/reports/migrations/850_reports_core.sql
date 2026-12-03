-- Reports module: saved report definitions, run history (with the generated file), schedules and
-- the record of each scheduled run. Everything is tenant scoped with forced RLS. The generated
-- files can contain payroll data, so that table uses the sensitive policy (platform and
-- impersonation realms read zero rows).

CREATE TABLE report_definitions (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE RESTRICT,
    owner_user_id uuid NOT NULL,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 120),
    description   text NOT NULL DEFAULT '' CHECK (length(description) <= 500),
    dataset       text NOT NULL CHECK (length(dataset) BETWEEN 1 AND 60),
    definition    jsonb NOT NULL,
    shared        boolean NOT NULL DEFAULT false,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, owner_user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX report_definitions_name_uq ON report_definitions (tenant_id, owner_user_id, lower(name));
CREATE INDEX report_definitions_list_idx ON report_definitions (tenant_id, shared, created_at DESC);
SELECT enable_tenant_rls('report_definitions');

CREATE TABLE report_schedules (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE RESTRICT,
    owner_user_id uuid NOT NULL,
    report_key    text,
    definition_id uuid,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 160),
    frequency     text NOT NULL CHECK (frequency IN ('daily', 'weekly', 'monthly')),
    day_of_week   smallint CHECK (day_of_week BETWEEN 0 AND 6),
    day_of_month  smallint CHECK (day_of_month BETWEEN 1 AND 28),
    time_of_day   text NOT NULL CHECK (time_of_day ~ '^([01][0-9]|2[0-3]):[0-5][0-9]$'),
    timezone      text NOT NULL DEFAULT 'UTC',
    recipients    text[] NOT NULL DEFAULT '{}' CHECK (cardinality(recipients) <= 20),
    format        text NOT NULL DEFAULT 'csv' CHECK (format IN ('csv', 'xlsx')),
    params        jsonb NOT NULL DEFAULT '{}'::jsonb,
    active        boolean NOT NULL DEFAULT true,
    next_run_at   timestamptz,
    last_run_at   timestamptz,
    last_status   text CHECK (last_status IN ('recorded', 'failed')),
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CHECK ((report_key IS NOT NULL) <> (definition_id IS NOT NULL)),
    FOREIGN KEY (tenant_id, owner_user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, definition_id) REFERENCES report_definitions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX report_schedules_due_idx ON report_schedules (tenant_id, next_run_at) WHERE active;
CREATE INDEX report_schedules_owner_idx ON report_schedules (tenant_id, owner_user_id, created_at DESC);
SELECT enable_tenant_rls('report_schedules');

CREATE TABLE report_runs (
    id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id     uuid NOT NULL REFERENCES tenants (id) ON DELETE RESTRICT,
    user_id       uuid NOT NULL,
    report_key    text,
    definition_id uuid,
    schedule_id   uuid,
    name          text NOT NULL,
    perm          text NOT NULL DEFAULT '',
    params        jsonb NOT NULL DEFAULT '{}'::jsonb,
    columns       jsonb NOT NULL DEFAULT '[]'::jsonb,
    format        text NOT NULL DEFAULT 'csv' CHECK (format IN ('csv', 'xlsx')),
    status        text NOT NULL CHECK (status IN ('completed', 'failed')),
    source        text NOT NULL DEFAULT 'manual' CHECK (source IN ('manual', 'schedule')),
    row_count     integer NOT NULL DEFAULT 0 CHECK (row_count >= 0),
    truncated     boolean NOT NULL DEFAULT false,
    sensitive     boolean NOT NULL DEFAULT false,
    size_bytes    integer NOT NULL DEFAULT 0 CHECK (size_bytes >= 0),
    sha256        text NOT NULL DEFAULT '',
    error         text NOT NULL DEFAULT '',
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, definition_id) REFERENCES report_definitions (tenant_id, id) ON DELETE SET NULL (definition_id),
    FOREIGN KEY (tenant_id, schedule_id) REFERENCES report_schedules (tenant_id, id) ON DELETE SET NULL (schedule_id)
);
CREATE INDEX report_runs_user_idx ON report_runs (tenant_id, user_id, created_at DESC, id DESC);
CREATE INDEX report_runs_age_idx ON report_runs (tenant_id, created_at);
SELECT enable_tenant_rls('report_runs');

-- The generated file (gzip compressed CSV). Payroll reports land here, hence sensitive.
CREATE TABLE report_run_files (
    tenant_id uuid NOT NULL REFERENCES tenants (id) ON DELETE RESTRICT,
    run_id    uuid NOT NULL,
    content   bytea NOT NULL,
    PRIMARY KEY (tenant_id, run_id),
    FOREIGN KEY (tenant_id, run_id) REFERENCES report_runs (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('report_run_files', true);

CREATE TABLE report_schedule_runs (
    id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
    tenant_id   uuid NOT NULL REFERENCES tenants (id) ON DELETE RESTRICT,
    schedule_id uuid NOT NULL,
    run_id      uuid,
    status      text NOT NULL CHECK (status IN ('recorded', 'failed')),
    delivery    text NOT NULL DEFAULT 'not_sent' CHECK (delivery IN ('not_sent', 'sent')),
    recipients  text[] NOT NULL DEFAULT '{}',
    error       text NOT NULL DEFAULT '',
    ran_at      timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (tenant_id, schedule_id) REFERENCES report_schedules (tenant_id, id) ON DELETE CASCADE,
    FOREIGN KEY (tenant_id, run_id) REFERENCES report_runs (tenant_id, id) ON DELETE SET NULL (run_id)
);
CREATE INDEX report_schedule_runs_idx ON report_schedule_runs (tenant_id, schedule_id, ran_at DESC);
SELECT enable_tenant_rls('report_schedule_runs');
