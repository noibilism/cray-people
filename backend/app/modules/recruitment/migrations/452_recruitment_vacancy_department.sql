-- A vacancy keeps its free text department (shown on the public careers page) and now optionally points at a real
-- department too, so recruitment reports and filters can roll a parent department up over its sub departments and a hire
-- lands in the right department. The foreign key stops a department with open or past vacancies being deleted.
ALTER TABLE vacancies ADD COLUMN IF NOT EXISTS department_id uuid;
ALTER TABLE vacancies DROP CONSTRAINT IF EXISTS vacancies_department_fk;
ALTER TABLE vacancies ADD CONSTRAINT vacancies_department_fk FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id) ON DELETE RESTRICT;
CREATE INDEX IF NOT EXISTS vacancies_department_idx ON vacancies (tenant_id, department_id) WHERE department_id IS NOT NULL;
