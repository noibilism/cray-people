-- Payroll lines keep the department NAME as paid (a snapshot). This adds the department id as well so a report or a
-- filter on a parent department can include its sub departments. Older lines have no id and are matched by name.
-- No foreign key: the line is history and must survive a department being renamed or removed.
ALTER TABLE payroll_lines ADD COLUMN IF NOT EXISTS department_id uuid;
CREATE INDEX IF NOT EXISTS payroll_lines_dept_idx ON payroll_lines (tenant_id, department_id);
