-- content module: news posts (worked example for module authors).
CREATE TABLE news_posts (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  title        text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
  summary      text NOT NULL DEFAULT '' CHECK (char_length(summary) <= 500),
  body         text NOT NULL DEFAULT '' CHECK (char_length(body) <= 50000),
  status       text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','archived')),
  pinned       boolean NOT NULL DEFAULT false,
  author_id    uuid,
  published_at timestamptz,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, author_id) REFERENCES users (tenant_id, id) ON DELETE SET NULL (author_id)
);
CREATE INDEX news_posts_feed_idx ON news_posts (tenant_id, status, pinned DESC, published_at DESC, id DESC);
SELECT enable_tenant_rls('news_posts');
