-- Audit viewer filters by action (exact or prefix such as "payroll.") newest first. A plain btree on (tenant_id, action, ...)
-- cannot serve LIKE 'prefix%' unless the database collation is C, and Railway/Postgres defaults to en_US.UTF-8, so the prefix
-- filter fell back to scanning the tenant's whole chain (143k rows: 40 ms, growing with the log). text_pattern_ops makes the
-- prefix and equality filters indexable on any collation, and seq DESC gives the viewer's ORDER BY without a sort.
CREATE INDEX IF NOT EXISTS audit_tenant_action_pattern_idx ON audit_log (tenant_id, action text_pattern_ops, seq DESC);
