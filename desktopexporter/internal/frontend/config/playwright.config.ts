import { defineConfig, devices } from '@playwright/test'

const port = 3002
const baseURL = `http://127.0.0.1:${port}`

export default defineConfig({
  testDir: '../e2e',
  outputDir: '../test-results',
  fullyParallel: true,
  forbidOnly: Boolean(process.env.CI),
  retries: process.env.CI ? 2 : 0,
  workers: process.env.CI ? 2 : undefined,
  reporter: [
    ['list'],
    ['html', { open: 'never', outputFolder: '../playwright-report' }],
  ],
  use: {
    baseURL,
    screenshot: 'only-on-failure',
    trace: 'retain-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: { ...devices['Desktop Chrome'] },
    },
  ],
  webServer: {
    command: `npm run dev -- --host 127.0.0.1 --port ${port}`,
    cwd: '..',
    env: { VIEWER_VITE_CACHE_DIR: 'node_modules/.vite-playwright' },
    url: baseURL,
    reuseExistingServer: false,
    timeout: 120_000,
  },
})
