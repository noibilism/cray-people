-- The unfiltered applications list is ORDER BY applied_at DESC, id DESC LIMIT n for the whole tenant. The existing indexes lead
-- with (tenant_id, vacancy_id) or (tenant_id, stage_key), so without a vacancy or stage filter the list sorted every application
-- of the tenant (12k rows at the seeded volume, far more for a recruiter-heavy tenant).
CREATE INDEX IF NOT EXISTS applications_tenant_applied_idx ON applications (tenant_id, applied_at DESC, id DESC);
