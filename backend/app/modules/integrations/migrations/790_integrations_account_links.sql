-- integrations module: link existing accounts (employees who already held an account before the platform managed it).
-- link_source says how the row came to be; verified=false marks a self reported handle that an admin has not confirmed yet:
-- such a row is shown in the UI but never used by the leaver or mover planner.
ALTER TABLE integration_accounts
  ADD COLUMN link_source text NOT NULL DEFAULT 'provisioned' CHECK (link_source IN ('provisioned','linked_email','linked_handle')),
  ADD COLUMN handle      text NOT NULL DEFAULT '' CHECK (char_length(handle) <= 100),
  ADD COLUMN verified    boolean NOT NULL DEFAULT true,
  ADD COLUMN linked_at   timestamptz,
  ADD COLUMN linked_by   uuid,
  ADD FOREIGN KEY (tenant_id, linked_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (linked_by);

-- one row per invite sent, so nobody is nudged twice within the cooldown
CREATE TABLE integration_link_invites (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id uuid NOT NULL,
  invited_by  uuid,
  invited_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, invited_by) REFERENCES users (tenant_id, id) ON DELETE SET NULL (invited_by)
);
CREATE INDEX integration_link_invites_emp_idx ON integration_link_invites (tenant_id, employee_id, invited_at DESC);
SELECT enable_tenant_rls('integration_link_invites');
