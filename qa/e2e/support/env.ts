import * as fs from 'node:fs';
import * as path from 'node:path';

export const QA_ROOT = path.resolve(__dirname, '..', '..');
export const REPO_ROOT = path.resolve(QA_ROOT, '..');
/** Cached browser/API logins. QA_AUTH_DIR isolates concurrent runs. */
export const authRoot = (): string => process.env.QA_AUTH_DIR ?? path.join(QA_ROOT, 'e2e', '.auth');
export const REPORTS_DIR = path.join(QA_ROOT, 'reports');

export const WEB_URL = process.env.WEB_URL ?? 'http://localhost:3001';
export const API_ORIGIN = process.env.API_ORIGIN ?? 'http://localhost:3000';
export const API_URL = `${API_ORIGIN}/api/v1`;

export const TENANT_CRAY = process.env.QA_TENANT ?? 'cray';
export const TENANT_ACME = process.env.QA_TENANT_B ?? 'acme';

/** Parse a dotenv file into a map (no expansion). Returns {} if file missing. */
export function readDotenv(file: string): Record<string, string> {
  if (!fs.existsSync(file)) return {};
  const out: Record<string, string> = {};
  for (const line of fs.readFileSync(file, 'utf8').split(/\r?\n/)) {
    const m = /^\s*([A-Za-z_][A-Za-z0-9_]*)\s*=\s*(.*?)\s*$/.exec(line);
    if (!m || line.trim().startsWith('#')) continue;
    out[m[1]] = m[2].replace(/^["']|["']$/g, '');
  }
  return out;
}

/** Look up a value lazily: process env first, then backend/.env, then backend/.env.example. */
export function backendEnv(...names: string[]): string | undefined {
  const files = [
    path.join(REPO_ROOT, 'backend', '.env'),
    path.join(REPO_ROOT, 'backend', '.env.example'),
  ];
  for (const n of names) if (process.env[n]) return process.env[n];
  for (const f of files) {
    const env = readDotenv(f);
    for (const n of names) if (env[n]) return env[n];
  }
  return undefined;
}

// eslint-disable-next-line @typescript-eslint/no-var-requires
const devenv = require('../../lib/devenv.js') as { totpSecret(): string; password(): string; get(...n: string[]): string | undefined };

/**
 * Fixed dev TOTP secret (ARCHITECTURE section 10; SEED_TOTP_SECRET in backend/.env.example).
 * Read lazily so specs can be listed and type-checked before the backend exists; throws a clear message when absent.
 */
export const totpSecret = (): string => devenv.totpSecret();
export const demoPassword = (): string => devenv.password();

export type PersonaKey =
  | 'tunde' // employee
  | 'kwame' // manager
  | 'owner' // tenant owner (all admin permissions, incl. payroll:run)
  | 'amina' // hr_admin
  | 'ngozi' // finance
  | 'chidi' // it_admin
  | 'acmeAdmin' // second tenant admin
  | 'acmeEmployee' // second tenant employee
  | 'super'; // platform super admin

export interface Persona {
  key: PersonaKey;
  email: string;
  tenant: string | null; // null = platform realm
  roles: string[];
  mfa: boolean;
  realm: 'tenant' | 'platform';
}

/** Emails per ARCHITECTURE section 10. Acme emails are overridable (not documented in the architecture). */
export const PERSONAS: Record<PersonaKey, Persona> = {
  tunde: { key: 'tunde', email: 'tunde.bello@cray.test', tenant: TENANT_CRAY, roles: ['employee'], mfa: false, realm: 'tenant' },
  kwame: { key: 'kwame', email: 'kwame.mensah@cray.test', tenant: TENANT_CRAY, roles: ['manager', 'employee'], mfa: false, realm: 'tenant' },
  owner: { key: 'owner', email: 'owner@cray.test', tenant: TENANT_CRAY, roles: ['tenant_owner'], mfa: true, realm: 'tenant' },
  amina: { key: 'amina', email: 'amina.okafor@cray.test', tenant: TENANT_CRAY, roles: ['hr_admin'], mfa: true, realm: 'tenant' },
  ngozi: { key: 'ngozi', email: 'ngozi.amadi@cray.test', tenant: TENANT_CRAY, roles: ['finance'], mfa: true, realm: 'tenant' },
  chidi: { key: 'chidi', email: 'chidi.eze@cray.test', tenant: TENANT_CRAY, roles: ['it_admin'], mfa: true, realm: 'tenant' },
  acmeAdmin: { key: 'acmeAdmin', email: process.env.QA_ACME_ADMIN_EMAIL ?? 'admin@acme.test', tenant: TENANT_ACME, roles: ['hr_admin'], mfa: true, realm: 'tenant' },
  acmeEmployee: { key: 'acmeEmployee', email: process.env.QA_ACME_EMPLOYEE_EMAIL ?? 'jane.doe@acme.test', tenant: TENANT_ACME, roles: ['employee'], mfa: false, realm: 'tenant' },
  super: { key: 'super', email: process.env.QA_SUPER_EMAIL ?? 'super@cray-platform.test', tenant: null, roles: ['platform_admin'], mfa: true, realm: 'platform' },
};

/** Who plays maker and checker in payroll (maker-checker). Per backend/app/core/rbac.go: finance cannot run payroll, owner can. */
export const PAYROLL_MAKER: PersonaKey = (process.env.QA_PAYROLL_MAKER as PersonaKey) ?? 'owner'; // payroll:run is held by payroll_admin / tenant_owner
export const PAYROLL_CHECKER: PersonaKey = (process.env.QA_PAYROLL_CHECKER as PersonaKey) ?? 'ngozi'; // finance holds payroll:approve and payroll:pay

export const uniq = (prefix = 'qa'): string =>
  `${prefix}-${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 6)}`;
