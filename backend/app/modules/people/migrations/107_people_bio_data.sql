-- People: fuller bio data. Personal, health and next of kin fields live with the rest of the extended profile
-- (employee_profiles already uses the sensitive RLS flag, so platform and support realms read nothing).

ALTER TABLE employee_profiles
  ADD COLUMN gender                   text,
  ADD COLUMN marital_status           text,
  ADD COLUMN nationality              char(2),
  ADD COLUMN state_of_origin          text,
  ADD COLUMN lga                      text,
  ADD COLUMN blood_group              text,
  ADD COLUMN genotype                 text,
  ADD COLUMN alternate_phone          text,
  ADD COLUMN city                     text,
  ADD COLUMN state                    text,
  ADD COLUMN country_of_residence     char(2),
  ADD COLUMN next_of_kin_name         text,
  ADD COLUMN next_of_kin_relationship text,
  ADD COLUMN next_of_kin_phone        text,
  ADD COLUMN next_of_kin_address      text,
  ADD CONSTRAINT employee_profiles_gender_chk CHECK (gender IS NULL OR gender IN ('male','female','other','prefer_not_to_say')),
  ADD CONSTRAINT employee_profiles_marital_chk CHECK (marital_status IS NULL OR marital_status IN ('single','married','divorced','widowed','separated','other')),
  ADD CONSTRAINT employee_profiles_blood_chk CHECK (blood_group IS NULL OR blood_group IN ('A+','A-','B+','B-','AB+','AB-','O+','O-')),
  ADD CONSTRAINT employee_profiles_genotype_chk CHECK (genotype IS NULL OR genotype IN ('AA','AS','SS','AC','SC','CC'));

CREATE TABLE employee_dependants (
  id            uuid PRIMARY KEY DEFAULT gen_random_uuid(),
  tenant_id     uuid NOT NULL REFERENCES tenants(id) ON DELETE RESTRICT,
  employee_id   uuid NOT NULL,
  full_name     text NOT NULL CHECK (length(full_name) BETWEEN 1 AND 160),
  relationship  text NOT NULL CHECK (relationship IN ('spouse','child','parent','sibling','other')),
  date_of_birth date,
  gender        text CHECK (gender IS NULL OR gender IN ('male','female','other','prefer_not_to_say')),
  created_by    uuid,
  created_at    timestamptz NOT NULL DEFAULT now(),
  UNIQUE (tenant_id, id),
  FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id) ON DELETE RESTRICT,
  FOREIGN KEY (tenant_id, created_by)  REFERENCES users (tenant_id, id) ON DELETE SET NULL (created_by)
);
CREATE INDEX employee_dependants_emp_idx ON employee_dependants (tenant_id, employee_id);
SELECT enable_tenant_rls('employee_dependants', true);
