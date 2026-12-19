import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

test('Home shows overview band with Lulu, Services in List, layered pills in map, and Telemetry in Details', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1800, height: 1100 })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    localStorage.setItem('signal-drawer:open', 'true')
    localStorage.setItem('signal-detail:open', 'true')
    localStorage.setItem('odv.overviewOpen', 'true')
  })

  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 54318, otlpGrpcPort: 54317 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 2,
            spanCount: 2,
            serviceCount: 1,
            errorCount: 0,
            lastReceived: null,
          },
          logs: { logCount: 0, errorCount: 0, lastReceived: null },
          metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
          rejections: [],
        }
      if (method === 'getHomeOverview')
        return {
          startTime: null,
          endTime: null,
          bucketWidthNs: null,
          buckets: [],
        }
      if (method === 'discoverTelemetry') {
        const items =
          params.options.kind === 'services'
            ? [
                {
                  serviceName: 'shell-service',
                  serviceNamespace: '',
                  traceCount: 2,
                  spanCount: 2,
                  errorSpanCount: 0,
                  logCount: 0,
                  errorLogCount: 0,
                  logSeverityCounts: {},
                  metricCount: 0,
                  dataPointCount: 0,
                  exemplarCount: 0,
                  lastSeen: null,
                },
              ]
            : []
        return { rows: items.map(item => [item]), truncated: false }
      }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.goto('/?time=all')
  await expect(
    page
      .locator('.service-map__canvas')
      .getByRole('button', { name: /^shell-service/ })
  ).toBeVisible()
  const layout = await page.evaluate(() => {
    const rect = (selector: string) =>
      document.querySelector(selector)!.getBoundingClientRect().toJSON()
    return {
      mapHeader: rect('.page-layout__main-chrome .pane-header'),
      main: rect('.page-layout__main-chrome'),
      details: rect('#signal-drawer-detail'),
    }
  })
  await expect(page.locator('.home-sidebar')).toBeVisible()
  expect(layout.mapHeader.y).toBeCloseTo(layout.main.y, 0)
  expect(layout.details.y).toBeCloseTo(layout.main.y, 0)
  expect(layout.details.x).toBeGreaterThan(layout.main.x)
  await expect(
    page.getByRole('region', { name: 'Home overview' })
  ).toBeVisible()
  await expect(
    page
      .getByRole('region', { name: 'Home overview' })
      .getByRole('heading', { name: 'OTel Desktop Viewer' })
  ).toBeVisible()
  await expect(
    page.getByRole('region', { name: 'Home overview' })
  ).toContainText('We have OpenTelemetry at home')
  await expect(
    page.locator('.page-layout__main-chrome .service-map__canvas .service-pill')
  ).toHaveCount(1)
  await expect(page.locator('#signal-drawer-panel .signal-row')).toHaveCount(1)
  await expect(page.locator('#signal-drawer-panel')).toBeVisible()
  await expect(
    page.getByRole('grid', { name: 'Attributes', exact: true })
  ).toHaveCount(0)
  await expect(
    page.getByRole('table', { name: 'Service details' })
  ).toHaveCount(0)
  await expect(
    page.getByRole('region', { name: 'Home details' })
  ).toContainText('Telemetry')
  await expect(page.locator('.page-layout__footer')).toHaveCount(0)
  await expect(
    page
      .locator('.page-layout__main-chrome')
      .getByRole('tab', { name: 'Traces', exact: true })
  ).toHaveCount(0)
  await expect(page.locator('#signal-drawer-panel')).toContainText('Services')
  await expect(page.locator('#signal-drawer-panel')).toContainText(
    'Ingestion issues'
  )
  await expect(page.locator('[data-detail-section="storage"]')).toHaveCount(0)
  await expect(page.locator('[data-detail-section="guide"]')).toHaveCount(0)
  const imports = page.getByRole('button', {
    name: /^Import files\./,
  })
  await expect(imports).toBeVisible()
  await expect(imports).toHaveText(
    'Drop telemetry JSON files here or anywhere on the screen.'
  )
  expect(errors).toEqual([])
})
