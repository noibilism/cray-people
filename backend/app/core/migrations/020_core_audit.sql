-- Append-only, hash-chained audit log (one chain per tenant).
-- payload is canonical JSON text ({"before":..,"after":..,"meta":..}); it is kept
-- as text so the exact bytes that were hashed are the bytes that are stored.
CREATE TABLE audit_log (
  id           uuid PRIMARY KEY,
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  seq          bigint NOT NULL,
  occurred_at  timestamptz NOT NULL,
  actor_type   text NOT NULL CHECK (actor_type IN ('user','platform_admin','system')),
  actor_id     uuid,
  actor_label  text NOT NULL DEFAULT '',
  action       text NOT NULL,
  object_type  text NOT NULL DEFAULT '',
  object_id    text NOT NULL DEFAULT '',
  entity_id    uuid,
  ip           text NOT NULL DEFAULT '',
  user_agent   text NOT NULL DEFAULT '',
  result       text NOT NULL CHECK (result IN ('success','failure','denied')),
  sensitive    boolean NOT NULL DEFAULT false,
  request_id   text NOT NULL DEFAULT '',
  payload      text NOT NULL DEFAULT '{}',
  prev_hash    text NOT NULL,
  hash         text NOT NULL,
  UNIQUE (tenant_id, seq)
);
CREATE INDEX audit_tenant_time_idx ON audit_log (tenant_id, occurred_at DESC, seq DESC);
CREATE INDEX audit_tenant_action_idx ON audit_log (tenant_id, action, occurred_at DESC);
CREATE INDEX audit_tenant_actor_idx ON audit_log (tenant_id, actor_id, occurred_at DESC);
CREATE INDEX audit_tenant_object_idx ON audit_log (tenant_id, object_type, object_id);
CREATE INDEX audit_tenant_entity_idx ON audit_log (tenant_id, entity_id, occurred_at DESC) WHERE entity_id IS NOT NULL;
CREATE INDEX audit_tenant_sensitive_idx ON audit_log (tenant_id, occurred_at DESC) WHERE sensitive;
SELECT enable_tenant_rls('audit_log');

CREATE OR REPLACE FUNCTION audit_block_mutation() RETURNS trigger
LANGUAGE plpgsql AS
$$
BEGIN
  RAISE EXCEPTION 'audit log is append-only (% blocked)', TG_OP USING ERRCODE = 'integrity_constraint_violation';
END
$$;

CREATE TRIGGER audit_log_no_update_delete
  BEFORE UPDATE OR DELETE ON audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_block_mutation();
CREATE TRIGGER audit_log_no_truncate
  BEFORE TRUNCATE ON audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION audit_block_mutation();

-- Defence in depth for non-owner runtime roles.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'cray_app') THEN
    EXECUTE 'REVOKE UPDATE, DELETE, TRUNCATE ON audit_log FROM cray_app';
  END IF;
END
$$;
