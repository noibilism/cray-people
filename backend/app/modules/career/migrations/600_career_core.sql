-- Career and Growth (v1): job families, one ladder of levels (titles live inside grades), competencies, HR
-- mapping of employees to a family and level, and individual development plans (IDPs).
-- Additive only: new tables, no change to existing ones. Every table is tenant scoped with forced RLS and
-- composite tenant foreign keys. Plans, goals, comments and mappings are personal data: the platform and
-- support (impersonation) realms read nothing from them.

CREATE TABLE career_families (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name        text NOT NULL CHECK (char_length(name) BETWEEN 2 AND 80),
  code        text NOT NULL CHECK (char_length(code) BETWEEN 2 AND 30),
  description text CHECK (description IS NULL OR char_length(description) <= 500),
  active      boolean NOT NULL DEFAULT true,
  sort        integer NOT NULL DEFAULT 0 CHECK (sort BETWEEN 0 AND 10000),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX career_families_code_uq ON career_families (tenant_id, lower(code));
CREATE UNIQUE INDEX career_families_name_uq ON career_families (tenant_id, lower(name));
SELECT enable_tenant_rls('career_families');

-- One ladder per tenant: rank orders every level across all grades; the next level is the next active rank.
CREATE TABLE career_levels (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  grade_id   uuid NOT NULL,
  title      text NOT NULL CHECK (char_length(title) BETWEEN 2 AND 80),
  rank       integer NOT NULL CHECK (rank BETWEEN 1 AND 10000),
  active     boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, rank),
  FOREIGN KEY (tenant_id, grade_id) REFERENCES grades (tenant_id, id) ON DELETE RESTRICT
);
CREATE UNIQUE INDEX career_levels_title_uq ON career_levels (tenant_id, grade_id, lower(title));
CREATE INDEX career_levels_grade_idx ON career_levels (tenant_id, grade_id, rank);
SELECT enable_tenant_rls('career_levels');

-- Competencies belong to a family and a grade. entity_id NULL means group wide; a value means added by that entity.
CREATE TABLE career_competencies (
  id                uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id         uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  family_id         uuid NOT NULL,
  grade_id          uuid NOT NULL,
  entity_id         uuid,
  title             text NOT NULL CHECK (char_length(title) BETWEEN 2 AND 120),
  description       text CHECK (description IS NULL OR char_length(description) <= 1000),
  example_behaviour text CHECK (example_behaviour IS NULL OR char_length(example_behaviour) <= 1000),
  sort              integer NOT NULL DEFAULT 0 CHECK (sort BETWEEN 0 AND 10000),
  created_by        uuid,
  created_at        timestamptz NOT NULL DEFAULT now(),
  updated_at        timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, family_id) REFERENCES career_families (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, grade_id)  REFERENCES grades (tenant_id, id)          ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id)        ON DELETE CASCADE
);
CREATE INDEX career_competencies_lookup_idx ON career_competencies (tenant_id, family_id, grade_id, sort, id);
SELECT enable_tenant_rls('career_competencies');

-- One line per title inside a grade: what makes this level different from its neighbours.
CREATE TABLE career_level_notes (
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  family_id  uuid NOT NULL,
  level_id   uuid NOT NULL,
  note       text NOT NULL CHECK (char_length(note) BETWEEN 1 AND 300),
  updated_by uuid,
  updated_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, family_id, level_id),
  FOREIGN KEY (tenant_id, family_id) REFERENCES career_families (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, level_id)  REFERENCES career_levels (tenant_id, id)   ON DELETE CASCADE
);
SELECT enable_tenant_rls('career_level_notes');

-- HR maps an employee to a family and level. Never guessed or derived.
CREATE TABLE career_employee_levels (
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id uuid NOT NULL,
  family_id   uuid NOT NULL,
  level_id    uuid NOT NULL,
  mapped_by   uuid,
  mapped_at   timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, employee_id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)       ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, family_id)   REFERENCES career_families (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, level_id)    REFERENCES career_levels (tenant_id, id)   ON DELETE RESTRICT
);
CREATE INDEX career_employee_levels_family_idx ON career_employee_levels (tenant_id, family_id);
CREATE INDEX career_employee_levels_level_idx ON career_employee_levels (tenant_id, level_id);
SELECT enable_tenant_rls('career_employee_levels', true);

CREATE TABLE career_plans (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id      uuid NOT NULL,
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','active','completed','archived')),
  review_cycle_note text CHECK (review_cycle_note IS NULL OR char_length(review_cycle_note) <= 300),
  created_by       uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
-- At most one plan per employee that is not archived.
CREATE UNIQUE INDEX career_plans_one_open_uq ON career_plans (tenant_id, employee_id) WHERE status <> 'archived';
CREATE INDEX career_plans_status_idx ON career_plans (tenant_id, status);
SELECT enable_tenant_rls('career_plans', true);

CREATE TABLE career_goals (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_id     uuid NOT NULL,
  title       text NOT NULL CHECK (char_length(title) BETWEEN 3 AND 160),
  description text CHECK (description IS NULL OR char_length(description) <= 1000),
  target_date date,
  status      text NOT NULL DEFAULT 'not_started' CHECK (status IN ('not_started','in_progress','done')),
  course_id   uuid,
  perf_goal_id uuid,
  proposed_by text NOT NULL CHECK (proposed_by IN ('employee','manager')),
  agreed      boolean NOT NULL DEFAULT false,
  agreed_by   uuid,
  agreed_at   timestamptz,
  created_by  uuid,
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, plan_id, id),
  CHECK (NOT agreed OR agreed_at IS NOT NULL),
  FOREIGN KEY (tenant_id, plan_id)      REFERENCES career_plans (tenant_id, id)  ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, course_id)    REFERENCES learn_courses (tenant_id, id) ON DELETE SET NULL (course_id),
  FOREIGN KEY (tenant_id, perf_goal_id) REFERENCES perf_goals (tenant_id, id)    ON DELETE SET NULL (perf_goal_id)
);
CREATE INDEX career_goals_plan_idx ON career_goals (tenant_id, plan_id, created_at, id);
CREATE INDEX career_goals_course_idx ON career_goals (tenant_id, course_id) WHERE course_id IS NOT NULL;
SELECT enable_tenant_rls('career_goals', true);

-- A comment hangs on a plan and, optionally, on one goal of it.
CREATE TABLE career_comments (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  plan_id        uuid NOT NULL,
  goal_id        uuid,
  author_user_id uuid NOT NULL,
  body           text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 1000),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, plan_id) REFERENCES career_plans (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, plan_id, goal_id) REFERENCES career_goals (tenant_id, plan_id, id) ON DELETE CASCADE
);
CREATE INDEX career_comments_plan_idx ON career_comments (tenant_id, plan_id, created_at, id);
CREATE INDEX career_comments_goal_idx ON career_comments (tenant_id, goal_id, created_at, id) WHERE goal_id IS NOT NULL;
SELECT enable_tenant_rls('career_comments', true);
