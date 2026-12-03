import { authenticator } from 'otplib';
import { expect } from '@playwright/test';
import * as fs from 'node:fs';
import { totpSecret } from './env';
import { tmpState, withLock } from './lock';

authenticator.options = { digits: 6, step: 30, window: 0 };

const step = (): number => Math.floor(Date.now() / 30_000);

/** Current code for the fixed dev secret. */
export const currentCode = (): string => authenticator.generate(totpSecret());

/**
 * Returns a code whose 30 s step has not been used yet for `key` by ANY worker process (servers reject TOTP replay
 * inside one step, and Playwright restarts workers after a failure, so the last-used step lives in a tmp file).
 * Waits for the step rollover with web-first polling instead of sleeping, and only when a replay would happen.
 */
export async function freshCode(key = 'default'): Promise<string> {
  const file = tmpState(`totp-${key}`);
  return withLock(`totp-${key}`, async () => {
    const last = fs.existsSync(file) ? Number(fs.readFileSync(file, 'utf8')) : 0;
    if (step() <= last) await expect.poll(step, { timeout: 35_000, intervals: [250, 500, 1000] }).toBeGreaterThan(last);
    fs.writeFileSync(file, String(step()));
    return currentCode();
  });
}
