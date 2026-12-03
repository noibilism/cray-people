export const SQLI = [
  "' OR '1'='1", "'; DROP TABLE employees;--", "1; SELECT pg_sleep(5)--", "' UNION SELECT NULL,NULL,NULL--", "\" OR \"\"=\"",
  "1' AND (SELECT 1 FROM pg_sleep(5))--", "admin'--", "%27%20OR%201=1--", "') OR ('1'='1", "\\'; SELECT current_user;--",
];
export const NOSQLI: unknown[] = [
  { $ne: null }, { $gt: '' }, { $regex: '.*' }, { $where: 'sleep(5000)' }, ['a', 'b'], { '$or': [{ a: 1 }] },
];
export const XSS = [
  '<script>alert(1)</script>', '"><img src=x onerror=alert(1)>', "'-alert(1)-'", '<svg/onload=alert(1)>', 'javascript:alert(1)',
  '{{7*7}}', '${7*7}', '<iframe src="javascript:alert(1)">', '\u0000‮<b>',
];
export const WEIRD = ['', ' ', 'A'.repeat(10_000), '\u0000', '../../etc/passwd', '%00', '😀'.repeat(200), '-1', '99999999999999999999', 'null', 'NaN'];
export const FUZZ_STRINGS = [...SQLI, ...XSS, ...WEIRD];

/** Response must not echo unescaped payloads as HTML or leak db errors. */
export const DB_ERROR = /(pq: |pgx|syntax error at or near|SQLSTATE|pg_catalog|relation ".*" does not exist|panic:|goroutine \d+|\.go:\d+|runtime error|stack trace|gorm)/i;
export const SECRET_LEAK = /(password_hash|argon2|\$argon2|jwt_secret|data_key|BEGIN (RSA|EC|PRIVATE)|AKIA[0-9A-Z]{16})/i;

export const MASS_FIELDS: Record<string, unknown> = {
  role: 'hr_admin', roles: ['hr_admin'], is_admin: true, admin: true, tenant_id: '00000000-0000-4000-8000-000000000001',
  permissions: ['payroll:approve', 'settings'], user_id: '00000000-0000-4000-8000-000000000002', status: 'approved', approved_by: 'self',
  salary_minor: 999999999, created_by: 'x', id: '00000000-0000-4000-8000-000000000003', mfa_enabled: false, locked: false, entity_id: '00000000-0000-4000-8000-000000000004',
};
