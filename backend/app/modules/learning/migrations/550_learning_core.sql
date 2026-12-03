-- Learning (LMS): courses, lessons, uploaded content, quizzes, assignments, enrolments, progress,
-- attempts and certificates. All tables are tenant scoped with forced RLS and composite foreign keys.

CREATE TABLE learn_courses (
  id                 uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id          uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  title              text NOT NULL CHECK (char_length(title) BETWEEN 2 AND 200),
  description        text,
  category           text,
  level              text NOT NULL DEFAULT 'beginner' CHECK (level IN ('beginner','intermediate','advanced')),
  status             text NOT NULL DEFAULT 'draft' CHECK (status IN ('draft','published','archived')),
  mandatory          boolean NOT NULL DEFAULT false,
  pass_mark          smallint NOT NULL DEFAULT 70 CHECK (pass_mark BETWEEN 1 AND 100),
  certificate_months smallint CHECK (certificate_months IS NULL OR certificate_months BETWEEN 1 AND 120),
  duration_minutes   integer NOT NULL DEFAULT 0 CHECK (duration_minutes >= 0),
  created_by         uuid,
  published_at       timestamptz,
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id)
);
CREATE INDEX learn_courses_list_idx ON learn_courses (tenant_id, created_at DESC, id DESC);
CREATE INDEX learn_courses_status_idx ON learn_courses (tenant_id, status, category);
CREATE INDEX learn_courses_title_idx ON learn_courses (tenant_id, lower(title) text_pattern_ops);
SELECT enable_tenant_rls('learn_courses');

-- Uploaded content. storage_key is relative to the storage root and always starts with tenants/{tenant_id}/.
CREATE TABLE learn_files (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  course_id     uuid NOT NULL,
  storage_key   text NOT NULL CHECK (storage_key LIKE 'tenants/%'),
  original_name text NOT NULL,
  content_type  text NOT NULL,
  kind          text NOT NULL CHECK (kind IN ('video','document','scorm')),
  size_bytes    bigint NOT NULL CHECK (size_bytes > 0),
  sha256        text NOT NULL,
  scan_status   text NOT NULL DEFAULT 'clean' CHECK (scan_status IN ('clean')),
  scanner       text NOT NULL,
  uploaded_by   uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (storage_key),
  FOREIGN KEY (tenant_id, course_id) REFERENCES learn_courses (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX learn_files_course_idx ON learn_files (tenant_id, course_id);
SELECT enable_tenant_rls('learn_files');

CREATE TABLE learn_lessons (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  course_id        uuid NOT NULL,
  position         smallint NOT NULL CHECK (position >= 1),
  title            text NOT NULL CHECK (char_length(title) BETWEEN 1 AND 200),
  kind             text NOT NULL CHECK (kind IN ('video','document','scorm','text')),
  body             text,
  file_id          uuid,
  duration_minutes integer NOT NULL DEFAULT 0 CHECK (duration_minutes >= 0),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (course_id, position),
  FOREIGN KEY (tenant_id, course_id) REFERENCES learn_courses (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, file_id) REFERENCES learn_files (tenant_id, id) ON DELETE SET NULL (file_id)
);
CREATE INDEX learn_lessons_course_idx ON learn_lessons (tenant_id, course_id, position);
SELECT enable_tenant_rls('learn_lessons');

-- One quiz per course. The quiz questions are the question bank.
CREATE TABLE learn_quizzes (
  id               uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  course_id        uuid NOT NULL,
  title            text NOT NULL DEFAULT 'Quiz',
  pass_mark        smallint NOT NULL DEFAULT 70 CHECK (pass_mark BETWEEN 1 AND 100),
  cooldown_minutes smallint NOT NULL DEFAULT 15 CHECK (cooldown_minutes BETWEEN 0 AND 1440),
  max_failures     smallint NOT NULL DEFAULT 3 CHECK (max_failures BETWEEN 1 AND 20),
  created_at       timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (course_id),
  FOREIGN KEY (tenant_id, course_id) REFERENCES learn_courses (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('learn_quizzes');

CREATE TABLE learn_questions (
  id        uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  quiz_id   uuid NOT NULL,
  position  smallint NOT NULL CHECK (position >= 1),
  prompt    text NOT NULL CHECK (char_length(prompt) BETWEEN 1 AND 1000),
  multiple  boolean NOT NULL DEFAULT false,
  UNIQUE (tenant_id, id),
  UNIQUE (quiz_id, position),
  FOREIGN KEY (tenant_id, quiz_id) REFERENCES learn_quizzes (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('learn_questions');

-- is_correct is only ever read by the grading code and the admin editor, never by employee endpoints.
CREATE TABLE learn_options (
  id          uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id   uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  question_id uuid NOT NULL,
  position    smallint NOT NULL CHECK (position >= 1),
  label       text NOT NULL CHECK (char_length(label) BETWEEN 1 AND 500),
  is_correct  boolean NOT NULL DEFAULT false,
  UNIQUE (tenant_id, id),
  UNIQUE (question_id, position),
  FOREIGN KEY (tenant_id, question_id) REFERENCES learn_questions (tenant_id, id) ON DELETE CASCADE
);
SELECT enable_tenant_rls('learn_options');

-- An assignment is also the fan-out job: pending until the worker has created the enrolments.
CREATE TABLE learn_assignments (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  course_id    uuid NOT NULL,
  target_type  text NOT NULL CHECK (target_type IN ('person','department','entity','role')),
  target_id    uuid NOT NULL,
  target_name  text,
  due_date     date,
  mandatory    boolean NOT NULL DEFAULT false,
  status       text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','running','done','failed')),
  attempts     smallint NOT NULL DEFAULT 0,
  last_error   text,
  audience     integer,
  enrolled     integer NOT NULL DEFAULT 0,
  scope_entities uuid[],              -- NULL: the creator could assign tenant wide
  created_by   uuid,
  created_at   timestamptz NOT NULL DEFAULT now(),
  claimed_at   timestamptz,
  finished_at  timestamptz,
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, course_id) REFERENCES learn_courses (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX learn_assignments_course_idx ON learn_assignments (tenant_id, course_id, created_at DESC);
CREATE INDEX learn_assignments_pending_idx ON learn_assignments (tenant_id, created_at) WHERE status IN ('pending','running');
SELECT enable_tenant_rls('learn_assignments');

CREATE TABLE learn_enrolments (
  id             uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id      uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  course_id      uuid NOT NULL,
  employee_id    uuid NOT NULL,
  assignment_id  uuid,
  source         text NOT NULL DEFAULT 'self' CHECK (source IN ('self','assigned')),
  mandatory      boolean NOT NULL DEFAULT false,
  due_date       date,
  status         text NOT NULL DEFAULT 'enrolled' CHECK (status IN ('enrolled','in_progress','completed')),
  progress_pct   smallint NOT NULL DEFAULT 0 CHECK (progress_pct BETWEEN 0 AND 100),
  completion_no  smallint NOT NULL DEFAULT 0,
  enrolled_at    timestamptz NOT NULL DEFAULT now(),
  cycle_started_at timestamptz NOT NULL DEFAULT now(),   -- restarts when an expired completion is renewed
  started_at     timestamptz,
  completed_at   timestamptz,
  expires_at     timestamptz,
  best_score     smallint,
  seconds_spent  integer NOT NULL DEFAULT 0,
  updated_at     timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  UNIQUE (tenant_id, course_id, employee_id),
  FOREIGN KEY (tenant_id, course_id) REFERENCES learn_courses (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, assignment_id) REFERENCES learn_assignments (tenant_id, id) ON DELETE SET NULL (assignment_id)
);
CREATE INDEX learn_enrol_employee_idx ON learn_enrolments (tenant_id, employee_id, status);
CREATE INDEX learn_enrol_course_idx ON learn_enrolments (tenant_id, course_id, status);
CREATE INDEX learn_enrol_mandatory_idx ON learn_enrolments (tenant_id, course_id) WHERE mandatory;
CREATE INDEX learn_enrol_expiry_idx ON learn_enrolments (tenant_id, expires_at) WHERE expires_at IS NOT NULL;
SELECT enable_tenant_rls('learn_enrolments');

CREATE TABLE learn_lesson_progress (
  tenant_id        uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  enrolment_id     uuid NOT NULL,
  lesson_id        uuid NOT NULL,
  status           text NOT NULL DEFAULT 'in_progress' CHECK (status IN ('in_progress','completed')),
  position_seconds integer NOT NULL DEFAULT 0 CHECK (position_seconds >= 0),
  score            smallint CHECK (score IS NULL OR score BETWEEN 0 AND 100),
  completed_at     timestamptz,
  updated_at       timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (enrolment_id, lesson_id),
  FOREIGN KEY (tenant_id, enrolment_id) REFERENCES learn_enrolments (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, lesson_id) REFERENCES learn_lessons (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX learn_progress_lesson_idx ON learn_lesson_progress (tenant_id, lesson_id);
SELECT enable_tenant_rls('learn_lesson_progress');

CREATE TABLE learn_attempts (
  id           uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id    uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  quiz_id      uuid NOT NULL,
  enrolment_id uuid NOT NULL,
  employee_id  uuid NOT NULL,
  score        smallint NOT NULL CHECK (score BETWEEN 0 AND 100),
  passed       boolean NOT NULL,
  blank        boolean NOT NULL DEFAULT false,
  submitted    jsonb NOT NULL DEFAULT '[]'::jsonb,
  created_at   timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, quiz_id) REFERENCES learn_quizzes (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, enrolment_id) REFERENCES learn_enrolments (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX learn_attempts_enrol_idx ON learn_attempts (tenant_id, enrolment_id, created_at DESC);
CREATE INDEX learn_attempts_quiz_idx ON learn_attempts (tenant_id, quiz_id);
SELECT enable_tenant_rls('learn_attempts');

CREATE TABLE learn_certificates (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  enrolment_id  uuid NOT NULL,
  completion_no smallint NOT NULL DEFAULT 0,
  course_id     uuid NOT NULL,
  employee_id   uuid NOT NULL,
  code          text NOT NULL CHECK (code ~ '^CP-[A-Z2-9]{4}-[A-Z2-9]{4}-[A-Z2-9]{4}$'),
  course_title  text NOT NULL,
  holder_name   text NOT NULL,
  issued_at     timestamptz NOT NULL DEFAULT now(),
  expires_at    timestamptz,
  revoked_at    timestamptz,
  UNIQUE (tenant_id, id),
  UNIQUE (code),
  UNIQUE (enrolment_id, completion_no),
  FOREIGN KEY (tenant_id, enrolment_id) REFERENCES learn_enrolments (tenant_id, id) ON DELETE CASCADE,
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE CASCADE
);
CREATE INDEX learn_certs_employee_idx ON learn_certificates (tenant_id, employee_id, issued_at DESC);
CREATE INDEX learn_certs_expiry_idx ON learn_certificates (tenant_id, expires_at) WHERE expires_at IS NOT NULL AND revoked_at IS NULL;
SELECT enable_tenant_rls('learn_certificates');
