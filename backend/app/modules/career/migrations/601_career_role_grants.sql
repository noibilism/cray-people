-- career module: give the new permission to the existing system roles.
-- New tenants get career:manage from core/rbac.go; tenants that already exist keep their role rows, so hr_admin and
-- tenant_owner are topped up here. Custom roles are never touched. The permission row is created first (the catalogue sync
-- runs after migrations; both write the same values). role_permissions has FORCE ROW LEVEL SECURITY, so a migration without
-- a tenant context sees no rows: FORCE is lifted for this one statement and put back inside this transaction.
INSERT INTO permissions (key, module, description, admin, sensitive)
VALUES ('career:manage', 'career', 'Career families, levels, competencies and employee mapping', true, false)
ON CONFLICT (key) DO NOTHING;

ALTER TABLE role_permissions NO FORCE ROW LEVEL SECURITY;

INSERT INTO role_permissions (tenant_id, role_id, perm)
SELECT r.tenant_id, r.id, 'career:manage'
  FROM roles r
 WHERE r.system AND r.key IN ('hr_admin', 'tenant_owner')
ON CONFLICT DO NOTHING;

ALTER TABLE role_permissions FORCE ROW LEVEL SECURITY;
