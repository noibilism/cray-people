-- Platform (super admin) realm. These tables are NOT tenant owned. Row level
-- security only lets the platform and system realms touch them, so a tenant
-- request that somehow reached SQL still cannot read super admin data.

CREATE TABLE platform_admins (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  email                  text NOT NULL,
  name                   text NOT NULL,
  password_hash          text,
  status                 text NOT NULL DEFAULT 'invited' CHECK (status IN ('invited','active','disabled')),
  failed_attempts        integer NOT NULL DEFAULT 0,
  locked_until           timestamptz,
  mfa_enabled            boolean NOT NULL DEFAULT false,
  mfa_secret_enc         text,
  mfa_pending_secret_enc text,
  mfa_last_step          bigint NOT NULL DEFAULT 0,
  last_login_at          timestamptz,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now()
);
CREATE UNIQUE INDEX platform_admins_email_uq ON platform_admins (lower(email));

CREATE TABLE platform_sessions (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  admin_id             uuid NOT NULL REFERENCES platform_admins(id) ON DELETE CASCADE,
  refresh_hash         text,
  prev_refresh_hash    text,
  refresh_expires_at   timestamptz,
  absolute_expires_at  timestamptz NOT NULL,
  mfa_verified         boolean NOT NULL DEFAULT false,
  ip                   text,
  user_agent           text,
  created_at           timestamptz NOT NULL DEFAULT now(),
  last_used_at         timestamptz NOT NULL DEFAULT now(),
  revoked_at           timestamptz,
  revoke_reason        text
);
CREATE INDEX platform_sessions_admin_idx ON platform_sessions (admin_id, created_at DESC);

CREATE TABLE platform_recovery_codes (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  admin_id   uuid NOT NULL REFERENCES platform_admins(id) ON DELETE CASCADE,
  code_hash  text NOT NULL,
  used_at    timestamptz
);
CREATE INDEX platform_recovery_admin_idx ON platform_recovery_codes (admin_id);

CREATE TABLE platform_tokens (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  admin_id    uuid NOT NULL REFERENCES platform_admins(id) ON DELETE CASCADE,
  purpose     text NOT NULL CHECK (purpose IN ('invite','password_reset')),
  token_hash  text NOT NULL,
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz
);

CREATE TABLE platform_audit_log (
  id           uuid PRIMARY KEY,
  seq          bigint NOT NULL UNIQUE,
  occurred_at  timestamptz NOT NULL,
  actor_id     uuid,
  actor_label  text NOT NULL DEFAULT '',
  action       text NOT NULL,
  object_type  text NOT NULL DEFAULT '',
  object_id    text NOT NULL DEFAULT '',
  tenant_id    uuid,
  ip           text NOT NULL DEFAULT '',
  user_agent   text NOT NULL DEFAULT '',
  result       text NOT NULL CHECK (result IN ('success','failure','denied')),
  request_id   text NOT NULL DEFAULT '',
  payload      text NOT NULL DEFAULT '{}',
  prev_hash    text NOT NULL,
  hash         text NOT NULL
);
CREATE INDEX platform_audit_time_idx ON platform_audit_log (occurred_at DESC, seq DESC);
CREATE INDEX platform_audit_tenant_idx ON platform_audit_log (tenant_id, seq DESC) WHERE tenant_id IS NOT NULL;
CREATE INDEX platform_audit_actor_idx ON platform_audit_log (actor_id, seq DESC);

CREATE TRIGGER platform_audit_no_update_delete
  BEFORE UPDATE OR DELETE ON platform_audit_log
  FOR EACH ROW EXECUTE FUNCTION audit_block_mutation();
CREATE TRIGGER platform_audit_no_truncate
  BEFORE TRUNCATE ON platform_audit_log
  FOR EACH STATEMENT EXECUTE FUNCTION audit_block_mutation();

DO $$
DECLARE t text;
BEGIN
  FOREACH t IN ARRAY ARRAY['platform_admins','platform_sessions','platform_recovery_codes','platform_tokens','platform_audit_log'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY platform_only ON %I FOR ALL USING ((SELECT app_realm()) IN (''platform'',''system'')) WITH CHECK ((SELECT app_realm()) IN (''platform'',''system''))', t);
  END LOOP;
  IF EXISTS (SELECT 1 FROM pg_roles WHERE rolname = 'cray_app') THEN
    EXECUTE 'REVOKE UPDATE, DELETE, TRUNCATE ON platform_audit_log FROM cray_app';
  END IF;
END
$$;
