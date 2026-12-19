import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

const OVERVIEW_START = '1700000000000000000'
const OVERVIEW_END = '1700000060000000000'

const SAMPLE_OVERVIEW = {
  startTime: OVERVIEW_START,
  endTime: OVERVIEW_END,
  bucketWidthNs: '10000000000',
  buckets: [
    {
      bucketStart: '1700000000000000000',
      serviceIdentity: 'a'.repeat(64),
      serviceName: 'checkout-api',
      serviceNamespace: 'prod',
      severityCategory: 'FATAL',
      logCount: 1,
      errorCount: 1,
    },
    {
      bucketStart: '1700000010000000000',
      serviceIdentity: 'a'.repeat(64),
      serviceName: 'checkout-api',
      serviceNamespace: 'prod',
      severityCategory: 'ERROR',
      logCount: 4,
      errorCount: 4,
    },
    {
      bucketStart: '1700000020000000000',
      serviceIdentity: 'b'.repeat(64),
      serviceName: 'worker',
      serviceNamespace: 'jobs',
      severityCategory: 'WARN',
      logCount: 3,
      errorCount: 0,
    },
    {
      bucketStart: '1700000030000000000',
      serviceIdentity: 'b'.repeat(64),
      serviceName: 'worker',
      serviceNamespace: 'jobs',
      severityCategory: 'INFO',
      logCount: 12,
      errorCount: 0,
    },
    {
      bucketStart: '1700000040000000000',
      serviceIdentity: 'c'.repeat(64),
      serviceName: 'billing',
      serviceNamespace: '',
      severityCategory: 'DEBUG',
      logCount: 5,
      errorCount: 0,
    },
    {
      bucketStart: '1700000050000000000',
      serviceIdentity: 'c'.repeat(64),
      serviceName: 'billing',
      serviceNamespace: '',
      severityCategory: 'TRACE',
      logCount: 2,
      errorCount: 0,
    },
  ],
}

test('hides empty logs overview chrome when no logs are stored', async ({
  page,
}) => {
  await page.addInitScript(() => {
    localStorage.setItem('odv.overviewOpen', 'true')
    localStorage.setItem('color-scheme', 'dark')
  })
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 0, maxSizeBytes: 0 },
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
      if (method === 'searchLogPage') return { total: 0, logs: [] }
      if (method === 'getLogsOverview')
        return {
          startTime: null,
          endTime: null,
          bucketWidthNs: null,
          buckets: [],
        }
      if (method === 'getLogErrorNavigation')
        return { count: 0, index: null, previous: null, next: null }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/logs?time=all')
  await expect(
    page.getByText('No logs match this search and time range.')
  ).toBeVisible()
  await expect(page.getByRole('region', { name: 'Logs overview' })).toHaveCount(
    0
  )
  await expect(page.getByRole('button', { name: 'Overview' })).toBeDisabled()
})

test('renders dark-mode categorical logs overview with lane labels, legend, tooltip, and zero axe violations', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'reduce' })
  await page.addInitScript(() => {
    localStorage.setItem('odv.overviewOpen', 'true')
    localStorage.setItem('color-scheme', 'dark')
  })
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
          logs: { logCount: 27, errorCount: 5, lastReceived: OVERVIEW_END },
          metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
          rejections: [],
        }
      if (method === 'searchLogPage')
        return {
          total: 1,
          logs: [
            {
              logRef: '00000000-0000-0000-0000-000000000001',
              timestamp: '1700000010000000000',
              severityText: 'ERROR',
              severityNumber: 17,
              serviceName: 'checkout-api',
              bodyPreview: 'payment declined',
              bodyType: 'string',
              eventName: '',
            },
          ],
        }
      if (method === 'getLog')
        return {
          logRef: '00000000-0000-0000-0000-000000000001',
          timestamp: '1700000010000000000',
          observedTimestamp: '0',
          traceId: null,
          spanId: null,
          severityText: 'ERROR',
          severityNumber: 17,
          body: { kind: 'string', value: 'payment declined' },
          resource: { attributes: [], droppedAttributesCount: 0 },
          scope: {
            name: '',
            version: '',
            attributes: [],
            droppedAttributesCount: 0,
          },
          attributes: [],
          droppedAttributesCount: 0,
          flags: 0,
          eventName: '',
        }
      if (method === 'getLogsOverview') return SAMPLE_OVERVIEW
      if (method === 'getLogErrorNavigation')
        return {
          count: 1,
          index: null,
          previous: null,
          next: { logRef: '00000000-0000-0000-0000-000000000001', offset: 0 },
        }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/logs?time=all')

  const overview = page.getByRole('region', { name: 'Logs overview' })
  await expect(overview).toBeVisible()
  await expect(overview.locator('svg.overview-bubble__svg')).toHaveAttribute(
    'role',
    'group'
  )

  const laneLabels = await overview
    .locator('.overview-bubble__category-label')
    .allTextContents()
  expect(laneLabels.map(text => text.trim())).toEqual([
    'FATAL',
    'ERROR',
    'WARN',
    'INFO',
    'DEBUG',
    'TRACE',
  ])

  await expect(
    overview.getByRole('button', { name: /checkout-api \[5\]/i })
  ).toBeVisible()
  await expect(
    overview.getByRole('button', { name: /worker \[15\]/i })
  ).toBeVisible()
  await expect(
    overview.getByRole('button', { name: /billing \[7\]/i })
  ).toBeVisible()

  const errorBubble = overview.locator('[data-bubble-id*="ERROR"]')
  await errorBubble.focus()
  const tooltip = page.getByRole('tooltip')
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toContainText('checkout-api')
  await expect(tooltip).toContainText('prod')
  await expect(tooltip).toContainText('ERROR')
  await expect(tooltip).toContainText('4 logs')
  await expect(tooltip).toContainText('4 errors')

  const axeResults = await new AxeBuilder({ page })
    .include('[aria-label="Logs overview"]')
    .analyze()
  expect(axeResults.violations).toEqual([])
})
