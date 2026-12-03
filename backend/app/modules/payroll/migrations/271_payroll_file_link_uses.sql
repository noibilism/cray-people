-- One-time use marker for signed payroll file download links (SEC-010): the first redemption of a link id
-- inserts a row, a replay finds it and is refused. Rows are pruned after the link would have expired anyway.
CREATE TABLE payroll_file_link_uses (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  jti         text NOT NULL CHECK (char_length(jti) BETWEEN 8 AND 64),
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, jti)
);
CREATE INDEX payroll_file_link_uses_expiry_idx ON payroll_file_link_uses (expires_at);
SELECT enable_tenant_rls('payroll_file_link_uses', true);
