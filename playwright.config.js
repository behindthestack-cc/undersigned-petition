// Smoke Suite: real Chromium against a real server on a throwaway DB (scripts/e2e-server.sh).
const { defineConfig, devices } = require('@playwright/test');

const port = process.env.E2E_PORT || '19173';

module.exports = defineConfig({
  testDir: './e2e',
  workers: 1,
  fullyParallel: false,
  retries: 0,
  reporter: 'list',
  outputDir: 'test-results',
  use: {
    baseURL: `http://127.0.0.1:${port}`,
    trace: 'retain-on-failure',
  },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
  webServer: {
    command: 'scripts/e2e-server.sh',
    url: `http://127.0.0.1:${port}/robots.txt`,
    reuseExistingServer: false,
    timeout: 180_000,
    env: { E2E_PORT: port },
  },
});
