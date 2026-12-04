-- Department roll-up filters on expense claims (department and everything below it) filter on department_id.
-- Without an index every filtered list scans all claims of the tenant.
CREATE INDEX IF NOT EXISTS expense_claims_dept_idx ON expense_claims (tenant_id, department_id, created_at DESC, id DESC);
