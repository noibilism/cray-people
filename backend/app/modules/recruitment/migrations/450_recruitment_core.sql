-- recruitment module (ATS): stages, vacancies, candidates, applications, history, notes,
-- scorecards, interviews, offers. Every table carries tenant_id with forced RLS.

CREATE TABLE recruitment_stages (
  id         uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id  uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  key        text NOT NULL CHECK (key ~ '^[a-z][a-z0-9_]{1,29}$'),
  name       text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 60),
  -- initial: where applications land; active: in progress; offer: offer made; hired; rejected
  kind       text NOT NULL CHECK (kind IN ('initial','active','offer','hired','rejected')),
  position   integer NOT NULL DEFAULT 0,
  active     boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, key)
);
SELECT enable_tenant_rls('recruitment_stages');

CREATE TABLE vacancies (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  title            text NOT NULL CHECK (char_length(title) BETWEEN 2 AND 160),
  department       text NOT NULL DEFAULT '' CHECK (char_length(department) <= 80),
  location         text NOT NULL DEFAULT '' CHECK (char_length(location) <= 120),
  entity_id        uuid,
  employment_type  text NOT NULL DEFAULT 'full_time' CHECK (employment_type IN ('full_time','part_time','contract','internship')),
  work_mode        text NOT NULL DEFAULT 'on_site' CHECK (work_mode IN ('on_site','hybrid','remote')),
  description      text NOT NULL DEFAULT '' CHECK (char_length(description) <= 20000),
  requirements     text NOT NULL DEFAULT '' CHECK (char_length(requirements) <= 20000),
  status           text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','open','closed')),
  openings         integer NOT NULL DEFAULT 1 CHECK (openings BETWEEN 1 AND 500),
  salary_min_minor bigint CHECK (salary_min_minor IS NULL OR salary_min_minor >= 0),
  salary_max_minor bigint CHECK (salary_max_minor IS NULL OR salary_max_minor >= 0),
  salary_currency  char(3) CHECK (salary_currency IS NULL OR salary_currency ~ '^[A-Z]{3}$'),
  salary_visible   boolean NOT NULL DEFAULT false,
  posted_at        timestamptz,
  closes_at        date,
  closed_at        timestamptz,
  created_by       uuid,
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  version          integer NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, id),
  CHECK (salary_min_minor IS NULL OR salary_max_minor IS NULL OR salary_min_minor <= salary_max_minor),
  CHECK ((salary_min_minor IS NULL AND salary_max_minor IS NULL) OR salary_currency IS NOT NULL),
  FOREIGN KEY (tenant_id, entity_id) REFERENCES entities (tenant_id, id) ON DELETE RESTRICT
);
CREATE INDEX vacancies_status_idx ON vacancies (tenant_id, status, posted_at DESC, id);
SELECT enable_tenant_rls('vacancies');

CREATE TABLE candidates (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  first_name     text NOT NULL CHECK (char_length(first_name) BETWEEN 1 AND 80),
  last_name      text NOT NULL CHECK (char_length(last_name) BETWEEN 1 AND 80),
  email          text NOT NULL CHECK (char_length(email) BETWEEN 3 AND 254),
  phone          text NOT NULL DEFAULT '' CHECK (char_length(phone) <= 40),
  location       text NOT NULL DEFAULT '' CHECK (char_length(location) <= 120),
  -- candidate PII is anonymised once retention_until passes (or on request)
  retention_until date NOT NULL,
  anonymised_at  timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE UNIQUE INDEX candidates_email_uq ON candidates (tenant_id, lower(email));
CREATE INDEX candidates_retention_idx ON candidates (tenant_id, retention_until) WHERE anonymised_at IS NULL;
SELECT enable_tenant_rls('candidates', true);

CREATE TABLE applications (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  vacancy_id       uuid NOT NULL,
  candidate_id     uuid NOT NULL,
  stage_key        text NOT NULL,
  cv_key           text NOT NULL DEFAULT '',
  cv_ext           text NOT NULL DEFAULT '',
  cv_sha256        text NOT NULL DEFAULT '',
  cv_size          integer NOT NULL DEFAULT 0,
  cover_note       text NOT NULL DEFAULT '' CHECK (char_length(cover_note) <= 5000),
  source           text NOT NULL DEFAULT 'careers' CHECK (char_length(source) <= 40),
  reject_reason    text NOT NULL DEFAULT '' CHECK (char_length(reject_reason) <= 500),
  employee_id      uuid,
  hired_at         timestamptz,
  applied_at       timestamptz NOT NULL DEFAULT now(),
  stage_changed_at timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  version          integer NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, vacancy_id, candidate_id),
  FOREIGN KEY (tenant_id, vacancy_id)   REFERENCES vacancies (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, candidate_id) REFERENCES candidates (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, stage_key)    REFERENCES recruitment_stages (tenant_id, key) ON DELETE RESTRICT ON UPDATE CASCADE,
  FOREIGN KEY (tenant_id, employee_id)  REFERENCES employees (tenant_id, id) ON DELETE SET NULL (employee_id)
);
CREATE INDEX applications_vacancy_idx ON applications (tenant_id, vacancy_id, applied_at DESC, id);
CREATE INDEX applications_stage_idx ON applications (tenant_id, stage_key, applied_at DESC, id);
CREATE INDEX applications_candidate_idx ON applications (tenant_id, candidate_id);
SELECT enable_tenant_rls('applications', true);

CREATE TABLE application_stage_history (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  application_id uuid NOT NULL,
  from_stage     text,
  to_stage       text NOT NULL,
  actor_user_id  uuid,
  actor_name     text NOT NULL DEFAULT '',
  note           text NOT NULL DEFAULT '' CHECK (char_length(note) <= 1000),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX application_stage_history_idx ON application_stage_history (tenant_id, application_id, created_at, id);
CREATE INDEX application_stage_history_stage_idx ON application_stage_history (tenant_id, to_stage, created_at);
SELECT enable_tenant_rls('application_stage_history');

CREATE TABLE application_notes (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  application_id uuid NOT NULL,
  author_user_id uuid,
  author_name    text NOT NULL DEFAULT '',
  body           text NOT NULL CHECK (char_length(body) BETWEEN 1 AND 5000),
  created_at     timestamptz NOT NULL DEFAULT now(),
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX application_notes_idx ON application_notes (tenant_id, application_id, created_at);
SELECT enable_tenant_rls('application_notes', true);

CREATE TABLE interviews (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  application_id uuid NOT NULL,
  starts_at      timestamptz NOT NULL,
  duration_min   integer NOT NULL DEFAULT 45 CHECK (duration_min BETWEEN 5 AND 600),
  type           text NOT NULL DEFAULT 'video' CHECK (type IN ('phone','video','onsite','panel','technical')),
  panel          text NOT NULL DEFAULT '' CHECK (char_length(panel) <= 300),
  location       text NOT NULL DEFAULT '' CHECK (char_length(location) <= 300),
  status         text NOT NULL DEFAULT 'scheduled' CHECK (status IN ('scheduled','completed','cancelled')),
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX interviews_app_idx ON interviews (tenant_id, application_id, starts_at);
CREATE INDEX interviews_when_idx ON interviews (tenant_id, starts_at) WHERE status = 'scheduled';
SELECT enable_tenant_rls('interviews');

CREATE TABLE scorecards (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  application_id   uuid NOT NULL,
  interviewer_id   uuid NOT NULL,
  interviewer_name text NOT NULL DEFAULT '',
  interview_id     uuid,
  ratings          jsonb NOT NULL DEFAULT '[]'::jsonb,
  overall          numeric(3,2) NOT NULL CHECK (overall BETWEEN 1 AND 5),
  recommendation   text NOT NULL CHECK (recommendation IN ('strong_yes','yes','no','strong_no')),
  comment          text NOT NULL DEFAULT '' CHECK (char_length(comment) <= 5000),
  created_at       timestamptz NOT NULL DEFAULT now(),
  updated_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, application_id, interviewer_id),
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, interview_id) REFERENCES interviews (tenant_id, id) ON DELETE SET NULL (interview_id)
);
SELECT enable_tenant_rls('scorecards', true);

CREATE TABLE offers (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  application_id uuid NOT NULL,
  -- salary is encrypted with the tenant data key (core.Crypto), never stored in clear
  salary_enc     text NOT NULL,
  currency       char(3) NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
  start_date     date NOT NULL,
  expires_at     timestamptz NOT NULL,
  status         text NOT NULL DEFAULT 'sent' CHECK (status IN ('draft','sent','accepted','declined','expired','withdrawn')),
  sent_at        timestamptz,
  responded_at   timestamptz,
  created_by     uuid,
  created_at     timestamptz NOT NULL DEFAULT now(),
  updated_at     timestamptz NOT NULL DEFAULT now(),
  version        integer NOT NULL DEFAULT 1,
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id) ON DELETE CASCADE
);
-- at most one live (draft or sent) offer per application
CREATE UNIQUE INDEX offers_live_uq ON offers (tenant_id, application_id) WHERE status IN ('draft','sent');
CREATE INDEX offers_app_idx ON offers (tenant_id, application_id, created_at DESC);
CREATE INDEX offers_expiry_idx ON offers (tenant_id, expires_at) WHERE status = 'sent';
SELECT enable_tenant_rls('offers', true);
