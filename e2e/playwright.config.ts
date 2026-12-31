import { defineConfig, devices } from '@playwright/test'

// Both addresses come from compose.test.yaml. Without them the run fails
// right here: a browser test is never skipped.
for (const name of ['APP_URL', 'APP_DB_DOWN_URL']) {
  if (!process.env[name]) throw new Error(`${name} is not set`)
}

export default defineConfig({
  // `make test` runs ./tests. ./screen is how things come onto the screen
  // and what the check does to a text; `make screen` runs it (E2E_DIR).
  testDir: process.env.E2E_DIR ?? './tests',
  // ./alone switches faults of the provider on, and a fault meets every
  // campaign that is being sent: its files run one after another.
  workers: process.env.E2E_DIR === './alone' ? 1 : undefined,
  forbidOnly: true,
  retries: 0,
  reporter: 'list',
  use: { baseURL: process.env.APP_URL },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
