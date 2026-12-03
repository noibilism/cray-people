-- Core foundation: RLS context helpers.
-- app.tenant_id / app.realm / app.actor_id are set per transaction with
-- set_config(..., true) by core.WithTx / the per-request transaction.

CREATE OR REPLACE FUNCTION app_tenant_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT nullif(current_setting('app.tenant_id', true), '')::uuid $$;

CREATE OR REPLACE FUNCTION app_realm() RETURNS text
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT coalesce(nullif(current_setting('app.realm', true), ''), 'none') $$;

CREATE OR REPLACE FUNCTION app_actor_id() RETURNS uuid
LANGUAGE sql STABLE PARALLEL SAFE AS
$$ SELECT nullif(current_setting('app.actor_id', true), '')::uuid $$;

-- enable_tenant_rls(tbl, sensitive): turns on and FORCES row level security on a
-- tenant-owned table (it must have a tenant_id uuid column) and installs the
-- isolation policy. With sensitive => true the platform (super admin) and
-- impersonation realms are additionally denied at the database level: use it for
-- payroll, salary, bank and national-id tables.
CREATE OR REPLACE FUNCTION enable_tenant_rls(tbl regclass, sensitive boolean DEFAULT false)
RETURNS void LANGUAGE plpgsql AS
$fn$
DECLARE
  expr text := '(tenant_id = (SELECT app_tenant_id()))';
BEGIN
  IF NOT EXISTS (
    SELECT 1 FROM pg_attribute
    WHERE attrelid = tbl AND attname = 'tenant_id' AND NOT attisdropped
  ) THEN
    RAISE EXCEPTION 'table % has no tenant_id column', tbl;
  END IF;
  IF sensitive THEN
    expr := expr || ' AND ((SELECT app_realm()) NOT IN (''platform'',''impersonation''))';
  END IF;
  EXECUTE format('ALTER TABLE %s ENABLE ROW LEVEL SECURITY', tbl);
  EXECUTE format('ALTER TABLE %s FORCE ROW LEVEL SECURITY', tbl);
  EXECUTE format('DROP POLICY IF EXISTS tenant_isolation ON %s', tbl);
  EXECUTE format('CREATE POLICY tenant_isolation ON %s FOR ALL USING (%s) WITH CHECK (%s)', tbl, expr, expr);
END
$fn$;

-- The non-owner application role. Creation needs CREATEROLE; where the migration
-- user lacks it the runtime role must be provisioned by an operator (see docs).
DO $$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'cray_app') THEN
    BEGIN
      CREATE ROLE cray_app NOLOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE;
    EXCEPTION WHEN insufficient_privilege THEN
      RAISE NOTICE 'cannot create role cray_app (no CREATEROLE); provision it manually';
    END;
  END IF;
END
$$;
