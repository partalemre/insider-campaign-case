import { defineConfig, devices } from '@playwright/test'

// Both addresses come from compose.test.yaml. Without them the run fails
// right here: a browser test is never skipped.
for (const name of ['APP_URL', 'APP_DB_DOWN_URL']) {
  if (!process.env[name]) throw new Error(`${name} is not set`)
}

export default defineConfig({
  testDir: './tests',
  forbidOnly: true,
  retries: 0,
  reporter: 'list',
  use: { baseURL: process.env.APP_URL },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
