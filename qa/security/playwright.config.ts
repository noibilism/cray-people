import { defineConfig } from '@playwright/test';
import * as path from 'node:path';

const reports = path.resolve(__dirname, '..', 'reports');

export default defineConfig({
  testDir: './tests',
  globalSetup: require.resolve('./lib/global-setup'),
  globalTeardown: require.resolve('./lib/global-teardown'),
  outputDir: path.join(reports, 'security-artifacts'),
  fullyParallel: false, // lockout / rate-limit probes must not race the matrix
  workers: 1,
  retries: 0,
  timeout: 120_000,
  expect: { timeout: 10_000 },
  reporter: [
    ['list'],
    ['junit', { outputFile: path.join(reports, 'security-junit.xml') }],
    [path.resolve(__dirname, 'lib', 'md-reporter.ts'), { out: path.join(reports, 'security-dynamic.md') }],
  ],
  use: { ignoreHTTPSErrors: true },
  projects: [{ name: 'security-api' }],
});
