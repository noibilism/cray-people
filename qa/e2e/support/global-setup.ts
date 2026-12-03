import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { QA_ROOT } from './env';

/** Clears cached logins and TOTP/lock state from a previous run so every run starts from real logins. */
export default async function globalSetup(): Promise<void> {
  fs.rmSync(path.join(QA_ROOT, 'e2e', '.auth'), { recursive: true, force: true });
  for (const f of fs.readdirSync(os.tmpdir())) {
    if (/^cray-qa-(lock-|totp-)/.test(f)) fs.rmSync(path.join(os.tmpdir(), f), { recursive: true, force: true });
  }
}
