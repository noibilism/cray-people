import * as fs from 'node:fs';
import * as path from 'node:path';

/** Never leave bearer tokens on disk. */
export default async function globalTeardown(): Promise<void> {
  fs.rmSync(path.join(__dirname, '..', '.cache'), { recursive: true, force: true });
}
