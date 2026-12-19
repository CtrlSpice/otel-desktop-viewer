import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

test('empty Home database shows Lulu hero, hides empty chrome, renders env card, prompts, and one featured dropzone, and passes dark-mode axe', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))

  await page.addInitScript(() => {
    localStorage.setItem('theme-mode', 'dark')
    localStorage.setItem('theme-season', 'aki')
    localStorage.setItem('odv.overviewOpen', 'true')
    localStorage.setItem('signal-drawer:open', 'true')
  })

  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 54318, otlpGrpcPort: 54317 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 0,
            spanCount: 0,
            serviceCount: 0,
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
      if (method === 'discoverTelemetry') return { rows: [], truncated: false }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/?time=all')

  const overview = page.getByRole('region', { name: 'Home overview' })
  await expect(overview.locator('.home-empty-hero')).toBeVisible()
  await expect(
    overview.getByRole('heading', { name: 'OTel Desktop Viewer' })
  ).toBeVisible()
  await expect(overview).toContainText('We have OpenTelemetry at home')

  await expect(page.locator('#signal-drawer-panel')).toBeHidden()
  await expect(page.getByRole('region', { name: 'Service map' })).toHaveCount(0)

  const emptyState = page.getByRole('region', { name: 'Get started' })
  await expect(emptyState).toBeVisible()
  await expect(emptyState.getByRole('tab', { name: 'HTTP' })).toBeVisible()
  await expect(emptyState.getByRole('tab', { name: 'gRPC' })).toBeVisible()
  await expect(
    emptyState.getByRole('textbox', { name: 'OTLP environment variables' })
  ).toContainText('export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54318"')

  await emptyState.getByRole('tab', { name: 'gRPC' }).click()
  await expect(
    emptyState.getByRole('textbox', { name: 'OTLP environment variables' })
  ).toContainText('export OTEL_EXPORTER_OTLP_ENDPOINT="http://localhost:54317"')

  await emptyState.getByRole('tab', { name: 'HTTP' }).click()

  for (const label of [
    'Copy Instrument this repo',
    'Copy Send a test trace',
    'Copy Inspect with OTel',
    'Copy Import an eval run',
  ]) {
    await expect(emptyState.getByRole('button', { name: label })).toBeVisible()
  }

  const importButtons = page.getByRole('button', { name: /^Import files\./ })
  await expect(importButtons).toHaveCount(1)
  await expect(importButtons).toHaveClass(/import-featured/)
  await expect(page.getByLabel('Choose telemetry JSON files')).toHaveCount(1)

  const axeScan = await new AxeBuilder({ page }).include('#app').analyze()
  expect(axeScan.violations).toEqual([])

  await expect(
    page.getByRole('button', { name: 'Overview', exact: true })
  ).toBeDisabled()
  await expect(importButtons).toHaveCount(1)
  await expect(importButtons).toHaveClass(/import-featured/)
  await expect(page.getByLabel('Choose telemetry JSON files')).toHaveCount(1)
  expect(errors).toEqual([])
})

test('empty Home keeps the Lulu header visible even when overviewOpen is false', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  await page.addInitScript(() => {
    localStorage.setItem('theme-mode', 'dark')
    localStorage.setItem('theme-season', 'aki')
    localStorage.setItem('odv.overviewOpen', 'false')
  })
  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 4318, otlpGrpcPort: 4317 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 0,
            spanCount: 0,
            serviceCount: 0,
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
      if (method === 'discoverTelemetry') return { rows: [], truncated: false }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/')
  await expect(
    page.getByRole('heading', { name: 'OTel Desktop Viewer', level: 1 })
  ).toBeVisible()
  await expect(page.getByRole('region', { name: 'Get started' })).toBeVisible()
  await expect(
    page.getByRole('button', { name: 'Overview', exact: true })
  ).toBeDisabled()
})

test('populated database with no matching search keeps Services, Service map, and the filtered empty message', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 960 })
  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 4318, otlpGrpcPort: 4317 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 3,
            spanCount: 5,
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
      if (method === 'discoverTelemetry') return { rows: [], truncated: false }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/?time=all&q=missing')

  await expect(page.locator('#signal-drawer-panel')).toBeVisible()
  await expect(page.getByRole('region', { name: 'Service map' })).toBeVisible()
  await expect(
    page.getByText('No services match this search and time range.')
  ).toBeVisible()
  await expect(page.getByRole('region', { name: 'Get started' })).toHaveCount(0)
  await expect(
    page.getByRole('button', { name: /^Import files\./ })
  ).toHaveCount(1)
  await expect(
    page.getByRole('button', { name: /^Import files\./ })
  ).not.toHaveClass(/import-featured/)
})
