import { test as base } from '@playwright/test'
export { expect } from '@playwright/test'

export const test = base.extend({
  page: async ({ page }, use) => {
    await page.route('**/api/features', route =>
      route.fulfill({ json: { evals: { enabled: false } } })
    )
    await page.route('**/api/changes', route =>
      route.fulfill({ status: 204, body: '' })
    )
    await page.route('**/api/databases', route =>
      route.fulfill({ json: { managed: false, active: '', databases: [] } })
    )
    await page.route('**/api/settings', route =>
      route.fulfill({
        json: {
          effective: {
            host: 'localhost',
            httpPort: 4318,
            grpcPort: 4317,
            browserPort: 8000,
            openBrowser: true,
            dbMaxSize: '2GB',
            dbMaxMemory: '2GB',
            selfTelemetryEndpoint: '',
            blockedKeyPatterns: [],
            blockedValues: [],
          },
          saved: {},
          defaults: {
            host: 'localhost',
            httpPort: 4318,
            grpcPort: 4317,
            browserPort: 8000,
            openBrowser: true,
            dbMaxSize: '2GB',
            dbMaxMemory: '2GB',
            selfTelemetryEndpoint: '',
            blockedKeyPatterns: [],
            blockedValues: [],
          },
          sources: {
            host: 'default',
            httpPort: 'default',
            grpcPort: 'default',
            browserPort: 'default',
            openBrowser: 'default',
            dbMaxSize: 'default',
            dbMaxMemory: 'default',
            selfTelemetryEndpoint: 'default',
            blockedKeyPatterns: 'default',
            blockedValues: 'default',
          },
          restartRequired: false,
          restartRequiredFields: [],
        },
      })
    )
    await use(page)
  },
})
