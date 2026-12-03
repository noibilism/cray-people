-- Performance: cycles, reviews, calibration audit, goals/OKRs, feedback, 1:1s.
-- Ratings, review text, feedback and 1:1 notes are sensitive: platform and support realms read nothing.

CREATE TABLE perf_cycles (
  id                   uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id            uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  name                 text NOT NULL CHECK (char_length(name) BETWEEN 3 AND 160),
  status               text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','closed')),
  phase                text NOT NULL DEFAULT 'self' CHECK (phase IN ('self','manager','calibration')),
  start_date           date NOT NULL,
  end_date             date NOT NULL,
  self_review_due      date NOT NULL,
  manager_review_due   date NOT NULL,
  calibration_due      date NOT NULL,
  rating_scale         smallint NOT NULL DEFAULT 5 CHECK (rating_scale BETWEEN 3 AND 10),
  created_by           uuid,
  opened_at            timestamptz,
  closed_at            timestamptz,
  created_at           timestamptz NOT NULL DEFAULT now(),
  updated_at           timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK (end_date >= start_date),
  CHECK (self_review_due >= start_date AND manager_review_due >= self_review_due AND calibration_due >= manager_review_due)
);
CREATE INDEX perf_cycles_list_idx ON perf_cycles (tenant_id, start_date DESC, id DESC);
CREATE INDEX perf_cycles_status_idx ON perf_cycles (tenant_id, status, start_date DESC);
SELECT enable_tenant_rls('perf_cycles', true);

CREATE TABLE perf_reviews (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  cycle_id           uuid NOT NULL,
  employee_id        uuid NOT NULL,
  entity_id          uuid NOT NULL,
  department_id      uuid,
  manager_id         uuid,
  status             text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','self_submitted','manager_submitted','calibrated','completed')),
  self_summary       text,
  self_strengths     text,
  self_improvements  text,
  self_rating        smallint CHECK (self_rating BETWEEN 1 AND 10),
  self_submitted_at  timestamptz,
  mgr_comment        text,
  mgr_rating         smallint CHECK (mgr_rating BETWEEN 1 AND 10),
  mgr_submitted_at   timestamptz,
  mgr_submitted_by   uuid,
  final_rating       smallint CHECK (final_rating BETWEEN 1 AND 10),
  calibrated_at      timestamptz,
  calibrated_by      uuid,
  version            integer NOT NULL DEFAULT 1,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, cycle_id, employee_id),
  FOREIGN KEY (tenant_id, cycle_id)    REFERENCES perf_cycles (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)   ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id)   REFERENCES entities (tenant_id, id)    ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, manager_id)  REFERENCES employees (tenant_id, id)   ON DELETE SET NULL (manager_id)
);
CREATE INDEX perf_reviews_cycle_status_idx ON perf_reviews (tenant_id, cycle_id, status);
CREATE INDEX perf_reviews_employee_idx ON perf_reviews (tenant_id, employee_id, created_at DESC);
CREATE INDEX perf_reviews_manager_idx ON perf_reviews (tenant_id, manager_id, cycle_id);
CREATE INDEX perf_reviews_dept_idx ON perf_reviews (tenant_id, cycle_id, department_id);
CREATE INDEX perf_reviews_entity_idx ON perf_reviews (tenant_id, cycle_id, entity_id);
SELECT enable_tenant_rls('perf_reviews', true);

-- Every calibration change is recorded here and the table is append only.
CREATE TABLE perf_rating_changes (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  review_id        uuid NOT NULL,
  changed_by       uuid NOT NULL,
  changed_by_name  text NOT NULL,
  from_rating      smallint,
  to_rating        smallint NOT NULL CHECK (to_rating BETWEEN 1 AND 10),
  reason           text,
  created_at       timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, review_id) REFERENCES perf_reviews (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX perf_rating_changes_review_idx ON perf_rating_changes (tenant_id, review_id, created_at DESC);
CREATE OR REPLACE FUNCTION perf_block_mutation() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN RAISE EXCEPTION 'perf_rating_changes is append only'; END $$;
CREATE TRIGGER perf_rating_changes_immutable BEFORE UPDATE OR DELETE ON perf_rating_changes
  FOR EACH ROW EXECUTE FUNCTION perf_block_mutation();
SELECT enable_tenant_rls('perf_rating_changes', true);

CREATE TABLE perf_goals (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id  uuid NOT NULL,
  entity_id    uuid NOT NULL,
  cycle_id     uuid,
  parent_id    uuid,
  kind         text NOT NULL DEFAULT 'objective' CHECK (kind IN ('objective','key_result')),
  title        text NOT NULL CHECK (char_length(title) BETWEEN 3 AND 160),
  description  text,
  target       numeric(14,2) CHECK (target IS NULL OR target > 0),
  progress     numeric(14,2) NOT NULL DEFAULT 0 CHECK (progress >= 0),
  unit         text,
  status       text NOT NULL DEFAULT 'on_track' CHECK (status IN ('not_started','on_track','at_risk','off_track','done','cancelled')),
  due_date     date,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)  ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, entity_id)   REFERENCES entities (tenant_id, id)   ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, cycle_id)    REFERENCES perf_cycles (tenant_id, id) ON DELETE SET NULL (cycle_id),
  FOREIGN KEY (tenant_id, parent_id)   REFERENCES perf_goals (tenant_id, id)  ON DELETE SET NULL (parent_id)
);
CREATE INDEX perf_goals_employee_idx ON perf_goals (tenant_id, employee_id, created_at DESC, id DESC);
CREATE INDEX perf_goals_parent_idx ON perf_goals (tenant_id, parent_id) WHERE parent_id IS NOT NULL;
CREATE INDEX perf_goals_cycle_idx ON perf_goals (tenant_id, cycle_id) WHERE cycle_id IS NOT NULL;
SELECT enable_tenant_rls('perf_goals', true);

-- Feedback: visible to the recipient and the giver. 'manager' visibility also shows it to the recipient's manager.
CREATE TABLE perf_feedback (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  from_id      uuid NOT NULL,
  to_id        uuid NOT NULL,
  message      text NOT NULL CHECK (char_length(message) BETWEEN 1 AND 1500),
  visibility   text NOT NULL DEFAULT 'recipient' CHECK (visibility IN ('recipient','manager')),
  created_at   timestamptz NOT NULL DEFAULT now(),
  CHECK (from_id <> to_id),
  FOREIGN KEY (tenant_id, from_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, to_id)   REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX perf_feedback_to_idx ON perf_feedback (tenant_id, to_id, created_at DESC, id DESC);
CREATE INDEX perf_feedback_from_idx ON perf_feedback (tenant_id, from_id, created_at DESC, id DESC);
SELECT enable_tenant_rls('perf_feedback', true);

-- 1:1 meetings and their notes. Only the manager and the employee can read or write. Note bodies are encrypted.
CREATE TABLE perf_one_on_ones (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  manager_id    uuid NOT NULL,
  employee_id   uuid NOT NULL,
  scheduled_for timestamptz NOT NULL,
  agenda        text,
  created_by    uuid NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK (manager_id <> employee_id),
  FOREIGN KEY (tenant_id, manager_id)  REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX perf_oo_manager_idx ON perf_one_on_ones (tenant_id, manager_id, scheduled_for DESC, id DESC);
CREATE INDEX perf_oo_employee_idx ON perf_one_on_ones (tenant_id, employee_id, scheduled_for DESC, id DESC);
SELECT enable_tenant_rls('perf_one_on_ones', true);

CREATE TABLE perf_one_on_one_notes (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  one_on_one_id uuid NOT NULL,
  author_id    uuid NOT NULL,
  body_enc     text NOT NULL,
  created_at   timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, one_on_one_id) REFERENCES perf_one_on_ones (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, author_id)     REFERENCES employees (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX perf_oo_notes_idx ON perf_one_on_one_notes (tenant_id, one_on_one_id, created_at, id);
SELECT enable_tenant_rls('perf_one_on_one_notes', true);
