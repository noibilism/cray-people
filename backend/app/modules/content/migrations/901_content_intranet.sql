-- content module: news categories and audiences, social feed (posts, polls, reactions, comments), moderation,
-- company calendar. Actors are employees (employees.user_id links a login to the employee).

CREATE TABLE news_categories (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  key        text NOT NULL CHECK (key ~ '^[a-z0-9][a-z0-9-]{0,39}$'),
  name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
  position   integer NOT NULL DEFAULT 0 CHECK (position >= 0),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX news_categories_key_uq ON news_categories (tenant_id, key);
CREATE UNIQUE INDEX news_categories_name_uq ON news_categories (tenant_id, lower(name));
SELECT enable_tenant_rls('news_categories');

ALTER TABLE news_posts ADD UNIQUE (tenant_id, id);
ALTER TABLE news_posts ADD COLUMN category_id uuid;
ALTER TABLE news_posts ADD COLUMN read_minutes integer NOT NULL DEFAULT 1 CHECK (read_minutes BETWEEN 1 AND 120);
ALTER TABLE news_posts ADD FOREIGN KEY (tenant_id, category_id) REFERENCES news_categories (tenant_id, id) ON DELETE SET NULL (category_id);
CREATE INDEX news_posts_category_idx ON news_posts (tenant_id, category_id, status, published_at DESC) WHERE category_id IS NOT NULL;

-- Audience rows: no row = everyone. A row targets an entity or a department.
CREATE TABLE news_audience (
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  post_id       uuid NOT NULL,
  entity_id     uuid,
  department_id uuid,
  FOREIGN KEY (tenant_id, post_id)       REFERENCES news_posts (tenant_id, id)   ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, entity_id)     REFERENCES entities (tenant_id, id)     ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id)  ON DELETE CASCADE,
  CHECK ((entity_id IS NULL) <> (department_id IS NULL))
);
CREATE UNIQUE INDEX news_audience_entity_uq ON news_audience (tenant_id, post_id, entity_id) WHERE entity_id IS NOT NULL;
CREATE UNIQUE INDEX news_audience_dept_uq ON news_audience (tenant_id, post_id, department_id) WHERE department_id IS NOT NULL;
SELECT enable_tenant_rls('news_audience');

CREATE TABLE feed_posts (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  author_employee_id uuid NOT NULL,
  kind               text NOT NULL CHECK (kind IN ('post','kudos','question','poll')),
  body               text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 2000),
  to_employee_id     uuid,
  poll_closes_at     timestamptz,
  pinned             boolean NOT NULL DEFAULT false,
  status             text NOT NULL DEFAULT 'published' CHECK (status IN ('published','removed')),
  removed_by         uuid,
  removed_at         timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, author_employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, to_employee_id)     REFERENCES employees (tenant_id, id) ON DELETE SET NULL (to_employee_id),
  FOREIGN KEY (tenant_id, removed_by)         REFERENCES users (tenant_id, id)     ON DELETE SET NULL (removed_by),
  CHECK ((status = 'removed') = (removed_at IS NOT NULL))
);
CREATE INDEX feed_posts_feed_idx ON feed_posts (tenant_id, status, pinned DESC, created_at DESC, id DESC);
CREATE INDEX feed_posts_kind_idx ON feed_posts (tenant_id, kind, status, created_at DESC, id DESC);
CREATE INDEX feed_posts_author_idx ON feed_posts (tenant_id, author_employee_id, created_at DESC);
SELECT enable_tenant_rls('feed_posts');

CREATE TABLE feed_poll_options (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  post_id   uuid NOT NULL,
  label     text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 100),
  position  smallint NOT NULL CHECK (position BETWEEN 0 AND 9),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, post_id, position),
  FOREIGN KEY (tenant_id, post_id) REFERENCES feed_posts (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('feed_poll_options');

CREATE TABLE feed_poll_votes (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  post_id     uuid NOT NULL,
  option_id   uuid NOT NULL,
  employee_id uuid NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (post_id, employee_id),
  FOREIGN KEY (tenant_id, post_id)     REFERENCES feed_posts (tenant_id, id)        ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, option_id)   REFERENCES feed_poll_options (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)         ON DELETE CASCADE
);
CREATE INDEX feed_poll_votes_option_idx ON feed_poll_votes (tenant_id, option_id);
SELECT enable_tenant_rls('feed_poll_votes');

-- Reactions and comments target either a news post or a feed post (ids are unique across both tables).
CREATE TABLE feed_reactions (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  target_type text NOT NULL CHECK (target_type IN ('news','post')),
  target_id   uuid NOT NULL,
  employee_id uuid NOT NULL,
  kind        text NOT NULL DEFAULT 'like' CHECK (kind IN ('like','celebrate','love','insightful')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, target_type, target_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX feed_reactions_target_idx ON feed_reactions (tenant_id, target_id);
SELECT enable_tenant_rls('feed_reactions');

CREATE TABLE feed_comments (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  target_type        text NOT NULL CHECK (target_type IN ('news','post')),
  target_id          uuid NOT NULL,
  author_employee_id uuid NOT NULL,
  body               text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
  status             text NOT NULL DEFAULT 'published' CHECK (status IN ('published','removed')),
  removed_by         uuid,
  removed_at         timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, author_employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, removed_by)         REFERENCES users (tenant_id, id)     ON DELETE SET NULL (removed_by),
  CHECK ((status = 'removed') = (removed_at IS NOT NULL))
);
CREATE INDEX feed_comments_target_idx ON feed_comments (tenant_id, target_id, status, created_at DESC, id DESC);
CREATE INDEX feed_comments_author_idx ON feed_comments (tenant_id, author_employee_id, created_at DESC);
SELECT enable_tenant_rls('feed_comments');

CREATE TABLE feed_reports (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  target_type          text NOT NULL CHECK (target_type IN ('post','comment')),
  target_id            uuid NOT NULL,
  reporter_employee_id uuid NOT NULL,
  reason               text NOT NULL DEFAULT '' CHECK (char_length(reason) <= 500),
  status               text NOT NULL DEFAULT 'open' CHECK (status IN ('open','removed','dismissed')),
  resolved_by          uuid,
  resolved_at          timestamptz,
  note                 text NOT NULL DEFAULT '' CHECK (char_length(note) <= 500),
  created_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, reporter_employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, resolved_by)          REFERENCES users (tenant_id, id)     ON DELETE SET NULL (resolved_by),
  CHECK ((status = 'open') = (resolved_at IS NULL))
);
CREATE UNIQUE INDEX feed_reports_once_uq ON feed_reports (tenant_id, target_type, target_id, reporter_employee_id);
CREATE INDEX feed_reports_queue_idx ON feed_reports (tenant_id, status, created_at DESC, id DESC);
SELECT enable_tenant_rls('feed_reports');

-- Company calendar: public holidays and events shown in the home widgets (country NULL = everyone).
CREATE TABLE calendar_events (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  kind       text NOT NULL CHECK (kind IN ('holiday','event')),
  title      text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 120),
  event_date date NOT NULL,
  country    char(2),
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX calendar_events_uq ON calendar_events (tenant_id, kind, event_date, title, coalesce(country, '--'));
CREATE INDEX calendar_events_date_idx ON calendar_events (tenant_id, event_date);
SELECT enable_tenant_rls('calendar_events');
