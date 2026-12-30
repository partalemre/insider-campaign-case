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
  // Three browsers at a time: the files are independent, and each test makes
  // its own campaigns. On the four cores of CI two workers took 93 seconds.
  workers: 3,
  reporter: 'list',
  use: { baseURL: process.env.APP_URL },
  projects: [{ name: 'chromium', use: { ...devices['Desktop Chrome'] } }],
})
