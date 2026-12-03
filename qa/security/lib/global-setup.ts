import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';
import { loginAllToCache } from './principals';

export default async function globalSetup(): Promise<void> {
  for (const f of fs.readdirSync(os.tmpdir())) if (/^cray-qa-(lock-|totp-)/.test(f)) fs.rmSync(path.join(os.tmpdir(), f), { recursive: true, force: true });
  await loginAllToCache();
}
