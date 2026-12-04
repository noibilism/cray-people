-- People: bank account hold (a changed account waits 3 working days before payroll may use it) and free-text
-- history notes written by HR from the employee record.

ALTER TABLE employee_bank_accounts ADD COLUMN effective_from date;

ALTER TABLE employment_history DROP CONSTRAINT employment_history_kind_check;
ALTER TABLE employment_history ADD CONSTRAINT employment_history_kind_check
  CHECK (kind IN ('hired','job_change','promotion','transfer','manager_change','status_change','termination','profile','note'));
