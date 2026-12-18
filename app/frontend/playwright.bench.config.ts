import { defineConfig, devices } from "@playwright/test";
import { harnessPort } from "./tests/e2e/_harness";

// The bench lane is single-rig by construction (scripts/test-e2e.sh forces one
// worker for RK_E2E_LANE=bench). Uses full Chromium (`channel: "chromium"`) so
// CDP SystemInfo.getProcessInfo and software WebGL are available.
const port = harnessPort();

export default defineConfig({
  testDir: "./tests/bench",
  testMatch: "*.spec.ts",
  timeout: 300_000,
  retries: 0,
  fullyParallel: false,
  workers: 1,
  globalTeardown: "./tests/e2e/global-teardown.ts",
  outputDir: "test-results-bench",
  use: {
    baseURL: `http://localhost:${port}`,
    viewport: { width: 1440, height: 900 },
    contextOptions: { reducedMotion: "no-preference" },
    launchOptions: { channel: "chromium" },
  },
  projects: [
    {
      name: "chromium",
      use: {
        ...devices["Desktop Chrome"],
        viewport: { width: 1440, height: 900 },
        launchOptions: { channel: "chromium" },
      },
    },
  ],
  webServer: {
    command: `echo "webServer managed externally"`,
    port,
    reuseExistingServer: true,
    timeout: 20_000,
  },
});
