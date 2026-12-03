import * as fs from 'node:fs';
import * as path from 'node:path';
import { authRoot } from './env';
import { stateDir } from './lock';

/** Clears cached logins and TOTP/lock state from a previous run so every run starts from real logins. */
export default async function globalSetup(): Promise<void> {
  fs.rmSync(authRoot(), { recursive: true, force: true });
  fs.mkdirSync(stateDir(), { recursive: true });
  for (const f of fs.readdirSync(stateDir())) {
    if (/^cray-qa-(lock-|totp-)/.test(f)) fs.rmSync(path.join(stateDir(), f), { recursive: true, force: true });
  }
}
