import { defineConfig } from "@playwright/test";

import { AUTH_FILE } from "./e2e/support/fixture.mjs";

const executablePath = process.env.PODSYNC_E2E_BROWSER_PATH;

export default defineConfig({
  testDir: "./e2e",
  fullyParallel: false,
  workers: 1,
  timeout: 60000,
  expect: { timeout: 10000 },
  globalSetup: "./e2e/global-setup.mjs",
  globalTeardown: "./e2e/global-teardown.mjs",
  reporter: [["list"]],
  use: {
    headless: true,
    trace: "retain-on-failure",
    screenshot: "only-on-failure",
    launchOptions: executablePath ? { executablePath } : {},
  },
  projects: [
    {
      name: "auth",
      testMatch: /auth\.setup\.mjs/,
    },
    {
      name: "browser-suite",
      testMatch: /.*\.spec\.mjs/,
      dependencies: ["auth"],
      use: { storageState: AUTH_FILE },
    },
  ],
});
