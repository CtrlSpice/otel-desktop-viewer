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
    await use(page)
  },
})
