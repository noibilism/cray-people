-- Surveys: pulse, engagement and eNPS. Responses are cohort data: an anonymous survey never links an
-- answer to a person. Single response enforcement uses survey_participation, a table of one way
-- markers (keyed HMAC of survey and employee) that holds no answer, no timestamp and no employee id.

CREATE TABLE surveys (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  title         text NOT NULL CHECK (char_length(title) BETWEEN 3 AND 200),
  description   text,
  kind          text NOT NULL DEFAULT 'pulse' CHECK (kind IN ('pulse','engagement','enps')),
  status        text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','live','closed')),
  anonymous     boolean NOT NULL DEFAULT false,
  target_type   text NOT NULL DEFAULT 'all' CHECK (target_type IN ('all','entity','department')),
  target_ids    uuid[] NOT NULL DEFAULT '{}',
  min_cohort    smallint NOT NULL DEFAULT 5 CHECK (min_cohort >= 5),
  invited_count integer NOT NULL DEFAULT 0 CHECK (invited_count >= 0),
  launched_at   timestamptz,
  closes_at     timestamptz,
  closed_at     timestamptz,
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  updated_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  CHECK (target_type = 'all' OR cardinality(target_ids) > 0)
);
CREATE INDEX surveys_list_idx ON surveys (tenant_id, created_at DESC, id DESC);
CREATE INDEX surveys_status_idx ON surveys (tenant_id, status, kind, coalesce(closed_at, launched_at) DESC);
SELECT enable_tenant_rls('surveys');

-- The anonymity flag and targeting cannot change once a survey has left draft.
CREATE OR REPLACE FUNCTION surveys_freeze() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF OLD.status <> 'draft' AND (NEW.anonymous IS DISTINCT FROM OLD.anonymous OR NEW.target_type IS DISTINCT FROM OLD.target_type
      OR NEW.target_ids IS DISTINCT FROM OLD.target_ids OR NEW.min_cohort IS DISTINCT FROM OLD.min_cohort) THEN
    RAISE EXCEPTION 'anonymity, targeting and cohort size are frozen once a survey is launched';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER surveys_freeze_trg BEFORE UPDATE ON surveys FOR EACH ROW EXECUTE FUNCTION surveys_freeze();

CREATE TABLE survey_questions (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  survey_id  uuid NOT NULL,
  position   smallint NOT NULL CHECK (position >= 1),
  kind       text NOT NULL CHECK (kind IN ('scale','enps','text','choice')),
  prompt     text NOT NULL CHECK (char_length(prompt) BETWEEN 1 AND 500),
  required   boolean NOT NULL DEFAULT true,
  scale_min  smallint NOT NULL DEFAULT 1,
  scale_max  smallint NOT NULL DEFAULT 5,
  options    jsonb NOT NULL DEFAULT '[]'::jsonb,
  category   text,
  UNIQUE (tenant_id, id),
  UNIQUE (survey_id, position),
  CHECK (scale_max > scale_min AND scale_max <= 10 AND scale_min >= 0),
  FOREIGN KEY (tenant_id, survey_id) REFERENCES surveys (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX survey_questions_survey_idx ON survey_questions (tenant_id, survey_id, position);
SELECT enable_tenant_rls('survey_questions');

-- One way participation markers: PK (survey_id, marker) makes a second response impossible.
CREATE TABLE survey_participation (
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  survey_id  uuid NOT NULL,
  marker     text NOT NULL CHECK (char_length(marker) >= 32),
  PRIMARY KEY (survey_id, marker),
  FOREIGN KEY (tenant_id, survey_id) REFERENCES surveys (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX survey_participation_tenant_idx ON survey_participation (tenant_id, survey_id);
SELECT enable_tenant_rls('survey_participation', true);

CREATE TABLE survey_responses (
  id                     uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id              uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  survey_id              uuid NOT NULL,
  respondent_employee_id uuid,            -- always NULL for anonymous surveys (trigger below)
  entity_id              uuid,            -- cohort attributes at submission time, used for breakdowns
  department_id          uuid,
  submitted_on           date NOT NULL DEFAULT current_date,   -- day precision only, so it cannot be matched to a login time
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, survey_id) REFERENCES surveys (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, respondent_employee_id) REFERENCES employees (tenant_id, id) ON DELETE SET NULL (respondent_employee_id)
);
CREATE INDEX survey_responses_survey_idx ON survey_responses (tenant_id, survey_id);
CREATE INDEX survey_responses_dept_idx ON survey_responses (tenant_id, survey_id, department_id);
CREATE INDEX survey_responses_entity_idx ON survey_responses (tenant_id, survey_id, entity_id);
SELECT enable_tenant_rls('survey_responses', true);

CREATE OR REPLACE FUNCTION survey_response_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE anon boolean;
BEGIN
  SELECT anonymous INTO anon FROM surveys WHERE tenant_id = NEW.tenant_id AND id = NEW.survey_id;
  IF anon AND NEW.respondent_employee_id IS NOT NULL THEN
    RAISE EXCEPTION 'anonymous survey responses must not carry a respondent';
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER survey_response_guard_trg BEFORE INSERT OR UPDATE ON survey_responses FOR EACH ROW EXECUTE FUNCTION survey_response_guard();

CREATE TABLE survey_answers (
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  response_id  uuid NOT NULL,
  question_id  uuid NOT NULL,
  value_num    smallint,
  value_text   text,
  PRIMARY KEY (response_id, question_id),
  CHECK (value_num IS NOT NULL OR value_text IS NOT NULL),
  FOREIGN KEY (tenant_id, response_id) REFERENCES survey_responses (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, question_id) REFERENCES survey_questions (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX survey_answers_question_idx ON survey_answers (tenant_id, question_id);
SELECT enable_tenant_rls('survey_answers', true);
