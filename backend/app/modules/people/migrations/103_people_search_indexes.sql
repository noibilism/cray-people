-- People: search column and indexes on employees (columns are only added, never renamed or dropped).

ALTER TABLE employees ADD COLUMN IF NOT EXISTS search_text text GENERATED ALWAYS AS (
  lower(first_name || ' ' || last_name || ' ' || coalesce(preferred_name, '') || ' ' || work_email || ' ' || job_title || ' ' || employee_number)
) STORED;

-- Trigram index for substring search. pg_trgm is a trusted extension on PostgreSQL 13+; when it cannot be created the
-- queries still work (ILIKE on search_text), only slower.
DO $$
BEGIN
  BEGIN
    CREATE EXTENSION IF NOT EXISTS pg_trgm;
  EXCEPTION WHEN OTHERS THEN
    RAISE NOTICE 'pg_trgm unavailable: %', SQLERRM;
  END;
  IF EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'pg_trgm') THEN
    EXECUTE 'CREATE INDEX IF NOT EXISTS employees_search_trgm_idx ON employees USING gin (search_text gin_trgm_ops)';
  END IF;
END $$;

CREATE INDEX IF NOT EXISTS employees_country_idx ON employees (tenant_id, country);
CREATE INDEX IF NOT EXISTS employees_grade_idx ON employees (tenant_id, grade_id) WHERE grade_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS employees_location_idx ON employees (tenant_id, location_id) WHERE location_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS employees_cost_centre_idx ON employees (tenant_id, cost_centre_id) WHERE cost_centre_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS employees_start_id_idx ON employees (tenant_id, start_date, id);
CREATE INDEX IF NOT EXISTS employees_notice_idx ON employees (tenant_id, end_date) WHERE status = 'notice';
CREATE INDEX IF NOT EXISTS employees_onboarding_idx ON employees (tenant_id, start_date) WHERE status = 'onboarding';
