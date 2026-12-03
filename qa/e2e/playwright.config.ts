import { defineConfig, devices } from '@playwright/test';
import * as path from 'node:path';

const WEB_URL = process.env.WEB_URL ?? 'http://localhost:3001';
const API_ORIGIN = process.env.API_ORIGIN ?? 'http://localhost:3000';
const reports = path.resolve(__dirname, '..', 'reports');
const runStack = path.resolve(__dirname, '..', 'run-stack.sh');

// QA_NO_STACK=1 -> the caller (run-all.sh, CI, or a dummy server) already started the stack.
const bootStack = process.env.QA_NO_STACK !== '1';
if (bootStack) process.env.QA_STACK_DEFAULTS = process.env.QA_STACK_DEFAULTS ?? '1'; // run-stack.sh seeds with the documented dev defaults

export default defineConfig({
  testDir: './tests',
  globalSetup: require.resolve('./support/global-setup'),
  outputDir: path.join(reports, 'e2e-artifacts'),
  fullyParallel: true,
  forbidOnly: true,
  // Gate: no flaky retries. A test that needs a retry is a failing test.
  retries: 0,
  workers: process.env.CI ? 4 : undefined,
  timeout: 120_000,
  expect: { timeout: 10_000 },
  reporter: [
    ['list'],
    ['html', { outputFolder: path.join(reports, 'e2e-html'), open: 'never' }],
    ['junit', { outputFile: path.join(reports, 'e2e-junit.xml') }],
  ],
  use: {
    baseURL: WEB_URL,
    trace: 'retain-on-failure',
    video: 'retain-on-failure',
    screenshot: 'only-on-failure',
    actionTimeout: 10_000,
    navigationTimeout: 20_000,
    ignoreHTTPSErrors: true,
    testIdAttribute: 'data-testid',
    // Use a system/pre-installed chromium when set (sandbox: PLAYWRIGHT_BROWSERS_PATH=/opt/pw-browsers).
    launchOptions: process.env.QA_CHROMIUM_PATH ? { executablePath: process.env.QA_CHROMIUM_PATH } : {},
  },
  projects: [
    {
      name: 'desktop',
      testIgnore: /\.mobile\.spec\.ts$/,
      use: { ...devices['Desktop Chrome'], viewport: { width: 1440, height: 900 } },
    },
    {
      // Tablet runs the smoke subset only (layout sanity at 820x1180).
      name: 'tablet',
      testMatch: /(smoke|employee\.portal|careers)\.spec\.ts$/,
      grep: /@smoke/,
      use: { ...devices['Desktop Chrome'], viewport: { width: 820, height: 1180 }, hasTouch: true },
    },
    {
      // iPhone 13 geometry on Chromium (WebKit is not installed in CI); PWA + service worker enabled.
      name: 'mobile',
      testMatch: /\.mobile\.spec\.ts$/,
      use: {
        ...devices['iPhone 13'],
        browserName: 'chromium',
        serviceWorkers: 'allow',
        defaultBrowserType: 'chromium',
      },
    },
  ],
  webServer: bootStack
    ? [
        { command: `bash ${runStack} api`, url: `${API_ORIGIN}/healthz`, reuseExistingServer: true, timeout: 240_000, stdout: 'pipe' },
        { command: `bash ${runStack} web`, url: WEB_URL, reuseExistingServer: true, timeout: 240_000, stdout: 'pipe' },
      ]
    : undefined,
});
