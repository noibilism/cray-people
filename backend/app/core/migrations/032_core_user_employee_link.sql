-- One login per employee: users.employee_id links the login to the people record (hire-to-login, offboarding revoke).
CREATE UNIQUE INDEX IF NOT EXISTS users_employee_uq ON users (tenant_id, employee_id) WHERE employee_id IS NOT NULL;
