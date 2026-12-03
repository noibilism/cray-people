// Shared lazy lookup of the dev credentials documented in ARCHITECTURE section 10 / backend/.env.example.
// Order: process env -> backend/.env -> backend/.env.example -> (only when QA_STACK_DEFAULTS=1) documented dev defaults.
// QA_STACK_DEFAULTS=1 is exported by qa/run-stack.sh, qa/run-all.sh and playwright.config.ts: those boot the stack with the same defaults.
const fs = require('fs');
const path = require('path');
const BACKEND = path.resolve(__dirname, '..', '..', 'backend');
const SECRET_NAMES = ['QA_TOTP_SECRET', 'SEED_TOTP_SECRET', 'MFA_DEV_SECRET', 'DEV_TOTP_SECRET', 'MFA_DEV_TOTP_SECRET'];
const PASSWORD_NAMES = ['QA_PASSWORD', 'SEED_DEMO_PASSWORD', 'SEED_PASSWORD', 'DEMO_PASSWORD'];
const DEFAULT_PASSWORD = 'CrayDemo#2025!'; // backend/app/testkit DemoPassword, also what run-stack.sh seeds with
const DEFAULT_SECRET = 'JBSWY3DPEHPK3PXPJBSWY3DPEHPK3PXP'; // "Dev value" documented in backend/.env.example

function dotenv(file) {
  try {
    return Object.fromEntries(fs.readFileSync(file, 'utf8').split(/\r?\n/).filter((l) => /^\s*[A-Za-z_][A-Za-z0-9_]*=/.test(l) && !l.trim().startsWith('#')).map((l) => {
      const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim().replace(/^["']|["']$/g, '')];
    }));
  } catch { return {}; }
}
function lookup(names) {
  for (const n of names) if (process.env[n]) return process.env[n];
  for (const f of ['.env', '.env.example']) { const e = dotenv(path.join(BACKEND, f)); for (const n of names) if (e[n]) return e[n]; }
  return undefined;
}
function exampleDevSecret() {
  try { const m = /Dev value:\s*([A-Z2-7]{16,})/.exec(fs.readFileSync(path.join(BACKEND, '.env.example'), 'utf8')); return m && m[1]; } catch { return undefined; }
}
const useDefaults = () => process.env.QA_STACK_DEFAULTS === '1';
function totpSecret() {
  const s = lookup(SECRET_NAMES) || exampleDevSecret() || (useDefaults() ? DEFAULT_SECRET : undefined);
  if (!s) throw new Error(`QA: dev TOTP secret not found. Set QA_TOTP_SECRET or fill one of [${SECRET_NAMES.join(', ')}] in backend/.env(.example) (ARCHITECTURE section 10).`);
  return s;
}
function password() {
  const p = lookup(PASSWORD_NAMES) || (useDefaults() ? DEFAULT_PASSWORD : undefined);
  if (!p) throw new Error(`QA: demo password not found. Set QA_PASSWORD or one of [${PASSWORD_NAMES.join(', ')}] in backend/.env(.example), or run through qa/run-all.sh.`);
  return p;
}
const get = (...names) => lookup(names);
module.exports = { totpSecret, password, get, dotenv, DEFAULT_PASSWORD, DEFAULT_SECRET };
