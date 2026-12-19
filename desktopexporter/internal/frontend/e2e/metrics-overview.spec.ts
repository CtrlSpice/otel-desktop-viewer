import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

const EMPTY_OVERVIEW = {
  startTime: null,
  endTime: null,
  bucketWidthNs: null,
  buckets: [],
}

const POPULATED_OVERVIEW = {
  startTime: '1700000000000000000',
  endTime: '1700000120000000000',
  bucketWidthNs: '60000000000',
  buckets: [
    {
      bucketStart: '1700000000000000000',
      serviceIdentity: 'svc-checkout',
      serviceName: 'checkout-api',
      serviceNamespace: 'prod',
      metricCount: 2,
      datapointCount: 9,
    },
    {
      bucketStart: '1700000060000000000',
      serviceIdentity: 'svc-billing',
      serviceName: 'billing-worker',
      serviceNamespace: 'prod',
      metricCount: 1,
      datapointCount: 4,
    },
  ],
}

const SUMMARY = {
  metricRef: '00000000-0000-0000-0000-000000000001',
  name: 'http.server.duration',
  unit: 'ms',
  metricType: 'Gauge',
  aggregationTemporalityCode: null,
  aggregationTemporality: null,
  isMonotonic: null,
  serviceName: 'checkout-api',
  seriesCount: 1,
  seriesCardinality: 1,
  dataPointCount: 9,
  lastValue: 42,
  lastSeen: '1700000060000000000',
}

const METRIC_VIEW = {
  metricRef: SUMMARY.metricRef,
  name: SUMMARY.name,
  description: '',
  metadata: [],
  unit: 'ms',
  metricType: 'Gauge',
  aggregationTemporality: null,
  aggregationTemporalityCode: null,
  isMonotonic: null,
  resourceDroppedAttributesCount: 0,
  resourceSchemaUrl: '',
  resource: {
    attributes: [
      {
        key: 'service.name',
        value: { kind: 'string' as const, value: 'checkout-api' },
      },
    ],
    droppedAttributesCount: 0,
  },
  scopeName: '',
  scopeVersion: '',
  scopeSchemaUrl: '',
  scopeDroppedAttributesCount: 0,
  scope: { name: '', version: '', attributes: [], droppedAttributesCount: 0 },
  timeseries: [
    {
      seriesRef: '00000000-0000-0000-0000-000000000010',
      attributes: [],
      resource: { attributes: [], droppedAttributesCount: 0 },
      datapoints: [
        {
          id: 'dp-1',
          metricType: 'Gauge',
          timestamp: '1700000000000000000',
          startTime: '1700000000000000000',
          flags: 0,
          exemplars: [],
          valueType: 'double',
          doubleValue: 42,
          intValue: null,
        },
      ],
      stats: null,
      views: null,
      rateStats: null,
      sparkline: null,
      datapointCount: 1,
      lastSeenNs: '1700000000000000000',
    },
  ],
  aggregate: null,
  scalarAggregate: null,
  datapointCount: 1,
  boundsMismatch: null,
  lastSeenNs: '1700000000000000000',
  window: {
    requested: { startNs: null, endNs: null },
    effective: {
      startNs: '1700000000000000000',
      endNs: '1700000060000000000',
    },
  },
}

test('hides metrics overview chrome when no metrics are stored', async ({
  page,
}) => {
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
      if (method === 'getMetricsOverview') return EMPTY_OVERVIEW
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.addInitScript(() => {
    localStorage.setItem('theme', 'madoromi-fuyu-yoru')
    localStorage.setItem('odv.overviewOpen', 'true')
  })

  await page.goto('/metrics?time=all')
  await expect(page.getByText('No metrics in this time range')).toBeVisible()
  await expect(
    page.getByRole('region', { name: 'Metrics overview' })
  ).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Overview' })).toHaveCount(0)
})

test('renders dark-mode metrics beeswarm overview with legend, tooltip, and clean axe check', async ({
  page,
}) => {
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
          metrics: { metricCount: 1, dataPointCount: 13, lastReceived: null },
          rejections: [],
        }
      if (method === 'getMetricsOverview') return POPULATED_OVERVIEW
      if (method === 'searchMetricSummaries') return [SUMMARY]
      if (method === 'getMetricView') return METRIC_VIEW
      if (method === 'getMetricAggregateView')
        return { aggregate: null, scalarAggregate: null }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.addInitScript(() => {
    localStorage.setItem('theme', 'madoromi-fuyu-yoru')
    localStorage.setItem('odv.overviewOpen', 'true')
  })
  await page.setViewportSize({ width: 1440, height: 900 })

  await page.goto('/metrics?time=all')
  const region = page.getByRole('region', { name: 'Metrics overview' })
  await expect(region).toBeVisible()

  const checkoutLegend = region.getByRole('button', {
    name: /checkout-api \[9\]/i,
  })
  const billingLegend = region.getByRole('button', {
    name: /billing-worker \[4\]/i,
  })
  await expect(checkoutLegend).toBeVisible()
  await expect(billingLegend).toBeVisible()

  const svg = region.locator('svg.overview-bubble__svg')
  await expect(svg).toHaveAttribute('role', 'group')

  const bubble = region.locator(
    '[data-bubble-id="svc-checkout:1700000000000000000"]'
  )
  await expect(bubble).toBeVisible()
  await bubble.focus()

  const tooltip = page.getByRole('tooltip')
  await expect(tooltip).toBeVisible()
  await expect(tooltip).toContainText('checkout-api')
  await expect(tooltip).toContainText('prod')
  await expect(tooltip).toContainText('2 metrics')
  await expect(tooltip).toContainText('9 datapoints')

  await checkoutLegend.click()
  await expect(checkoutLegend).toHaveAttribute('aria-pressed', 'true')
  await expect(billingLegend).toHaveAttribute('aria-pressed', 'false')
  await expect(region.locator('[data-bubble-id]')).toHaveCount(1)

  await checkoutLegend.click()
  await expect(billingLegend).toHaveAttribute('aria-pressed', 'true')
  await expect(region.locator('[data-bubble-id]')).toHaveCount(2)

  const axe = await new AxeBuilder({ page })
    .include('[aria-label="Metrics overview"]')
    .analyze()
  expect(axe.violations).toEqual([])
})
