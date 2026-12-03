-- Global permission catalogue (synced from Go at migrate time). Not tenant owned.
CREATE TABLE permissions (
  key          text PRIMARY KEY CHECK (key ~ '^[a-z_]+(:[a-z_]+)?$'),
  module       text NOT NULL,
  description  text NOT NULL DEFAULT '',
  admin        boolean NOT NULL DEFAULT true,
  sensitive    boolean NOT NULL DEFAULT false
);

CREATE TABLE roles (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  key         text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{1,40}$'),
  name        text NOT NULL,
  description text NOT NULL DEFAULT '',
  system      boolean NOT NULL DEFAULT false,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, key)
);
SELECT enable_tenant_rls('roles');

CREATE TABLE role_permissions (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  role_id     uuid NOT NULL,
  perm        text NOT NULL REFERENCES permissions(key) ON DELETE RESTRICT,
  PRIMARY KEY (role_id, perm),
  FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX role_permissions_tenant_idx ON role_permissions (tenant_id, role_id);
SELECT enable_tenant_rls('role_permissions');

CREATE TABLE users (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  email                 text NOT NULL,
  name                  text NOT NULL,
  password_hash         text,
  status                text NOT NULL DEFAULT 'invited' CHECK (status IN ('invited','active','disabled')),
  entity_id             uuid,
  manager_user_id       uuid,
  employee_id           uuid,
  failed_attempts       integer NOT NULL DEFAULT 0,
  locked_until          timestamptz,
  admin_locked          boolean NOT NULL DEFAULT false,
  last_login_at         timestamptz,
  last_seen_at          timestamptz,
  password_changed_at   timestamptz,
  must_change_password  boolean NOT NULL DEFAULT false,
  mfa_enabled           boolean NOT NULL DEFAULT false,
  mfa_secret_enc        text,
  mfa_pending_secret_enc text,
  mfa_last_step         bigint NOT NULL DEFAULT 0,
  mfa_enrolled_at       timestamptz,
  created_at            timestamptz NOT NULL DEFAULT now(),
  updated_at            timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, manager_user_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (manager_user_id)
);
CREATE UNIQUE INDEX users_email_uq ON users (tenant_id, lower(email));
CREATE INDEX users_manager_idx ON users (tenant_id, manager_user_id) WHERE manager_user_id IS NOT NULL;
CREATE INDEX users_entity_idx ON users (tenant_id, entity_id) WHERE entity_id IS NOT NULL;
CREATE INDEX users_list_idx ON users (tenant_id, lower(name), id);
SELECT enable_tenant_rls('users');

CREATE TABLE user_roles (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id     uuid NOT NULL,
  role_id     uuid NOT NULL,
  entity_id   uuid,
  granted_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE CASCADE
);
CREATE UNIQUE INDEX user_roles_uq ON user_roles (user_id, role_id, coalesce(entity_id, '00000000-0000-0000-0000-000000000000'::uuid));
CREATE INDEX user_roles_user_idx ON user_roles (tenant_id, user_id);
CREATE INDEX user_roles_role_idx ON user_roles (tenant_id, role_id);
SELECT enable_tenant_rls('user_roles');

-- Sessions are refresh-token families. kind = 'impersonation' sessions are
-- read-only, time boxed and visible to the tenant.
CREATE TABLE sessions (
  id                    uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id             uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id               uuid NOT NULL,
  kind                  text NOT NULL DEFAULT 'user' CHECK (kind IN ('user','impersonation')),
  refresh_hash          text,
  prev_refresh_hash     text,
  refresh_expires_at    timestamptz,
  absolute_expires_at   timestamptz NOT NULL,
  mfa_verified          boolean NOT NULL DEFAULT false,
  ip                    text,
  user_agent            text,
  created_at            timestamptz NOT NULL DEFAULT now(),
  last_used_at          timestamptz NOT NULL DEFAULT now(),
  rotated_at            timestamptz,
  revoked_at            timestamptz,
  revoke_reason         text,
  impersonated_by       uuid,
  impersonation_reason  text,
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX sessions_user_idx ON sessions (tenant_id, user_id, created_at DESC);
CREATE INDEX sessions_active_idx ON sessions (tenant_id, user_id) WHERE revoked_at IS NULL;
SELECT enable_tenant_rls('sessions');

CREATE TABLE auth_tokens (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id     uuid NOT NULL,
  purpose     text NOT NULL CHECK (purpose IN ('password_reset','invite')),
  token_hash  text NOT NULL,
  expires_at  timestamptz NOT NULL,
  used_at     timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX auth_tokens_user_idx ON auth_tokens (tenant_id, user_id, purpose);
SELECT enable_tenant_rls('auth_tokens');

CREATE TABLE mfa_recovery_codes (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id     uuid NOT NULL,
  code_hash   text NOT NULL,
  used_at     timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX mfa_recovery_user_idx ON mfa_recovery_codes (tenant_id, user_id);
SELECT enable_tenant_rls('mfa_recovery_codes');

CREATE TABLE notifications (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  user_id     uuid NOT NULL,
  kind        text NOT NULL,
  title       text NOT NULL,
  body        text NOT NULL DEFAULT '',
  link        text,
  data        jsonb NOT NULL DEFAULT '{}'::jsonb,
  read_at     timestamptz,
  created_at  timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX notifications_user_idx ON notifications (tenant_id, user_id, created_at DESC, id DESC);
CREATE INDEX notifications_unread_idx ON notifications (tenant_id, user_id) WHERE read_at IS NULL;
SELECT enable_tenant_rls('notifications');
