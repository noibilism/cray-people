// Lighthouse CI puppeteer hook: signs in through the real UI before auditing authenticated routes.
// `/careers` is public (no login). `/` uses the employee persona, `/admin` the hr_admin persona (TOTP).
const fs = require('fs');
const path = require('path');
const { authenticator } = require('otplib');
const root = path.resolve(__dirname, '..', '..', '..');
const dotenv = (f) => { try { return Object.fromEntries(fs.readFileSync(f, 'utf8').split(/\r?\n/).filter((l) => /^\s*[A-Z_]+=/.test(l)).map((l) => { const i = l.indexOf('='); return [l.slice(0, i).trim(), l.slice(i + 1).trim()]; })); } catch { return {}; } };
const env = { ...dotenv(path.join(root, 'backend/.env.example')), ...dotenv(path.join(root, 'backend/.env')), ...process.env };
const devenv = require('../../lib/devenv.js');

module.exports = async (browser, context) => {
  const url = new URL(context.url);
  const isPublic = url.pathname.startsWith('/careers') || url.pathname.startsWith('/login');
  const admin = url.pathname.startsWith('/admin');
  const email = admin ? 'amina.okafor@cray.test' : 'tunde.bello@cray.test';
  const password = devenv.password();
  const page = await browser.newPage();
  // Start every run from a clean session so each URL signs in as its own persona.
  await (await page.createCDPSession()).send('Network.clearBrowserCookies');
  if (isPublic) { await page.close(); return; }
  await page.goto(`${url.origin}/login`, { waitUntil: 'networkidle0' });
  const t = await page.$('[data-testid="field-tenant"]');
  if (t && process.env.QA_TENANT) { await t.click({ clickCount: 3 }); await t.type(process.env.QA_TENANT); }
  await page.type('[data-testid="field-email"]', email);
  await page.type('[data-testid="field-password"]', password);
  await page.click('[data-testid="btn-login"]');
  if (admin) {
    const secret = devenv.totpSecret();
    await page.waitForSelector('[data-testid="field-mfa-code"]');
    await page.type('[data-testid="field-mfa-code"]', authenticator.generate(secret));
    await page.click('[data-testid="btn-mfa-verify"]');
  }
  await page.waitForSelector('[data-testid="user-menu"]');
  await page.close();
};
