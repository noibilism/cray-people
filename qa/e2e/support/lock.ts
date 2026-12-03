import { expect } from '@playwright/test';
import * as fs from 'node:fs';
import * as os from 'node:os';
import * as path from 'node:path';

/** Cross-process mutex (mkdir is atomic). Playwright restarts workers after failures, so state must live on disk. */
/** Directory for cross-process QA state (locks, TOTP steps). QA_STATE_DIR isolates concurrent runs against different stacks. */
export const stateDir = (): string => process.env.QA_STATE_DIR ?? os.tmpdir();

export async function withLock<T>(name: string, fn: () => Promise<T>): Promise<T> {
  const dir = path.join(stateDir(), `cray-qa-lock-${name.replace(/[^a-z0-9.@_-]/gi, '_')}`);
  await expect
    .poll(
      () => {
        try {
          fs.mkdirSync(dir);
          return true;
        } catch {
          // Break stale locks (crashed worker) after 60 s.
          try {
            if (Date.now() - fs.statSync(dir).mtimeMs > 60_000) fs.rmdirSync(dir);
          } catch { /* raced */ }
          return false;
        }
      },
      { timeout: 120_000, intervals: [50, 100, 250] },
    )
    .toBe(true);
  try {
    return await fn();
  } finally {
    try { fs.rmdirSync(dir); } catch { /* already gone */ }
  }
}

export const tmpState = (name: string): string => path.join(stateDir(), `cray-qa-${name.replace(/[^a-z0-9.@_-]/gi, '_')}.json`);
