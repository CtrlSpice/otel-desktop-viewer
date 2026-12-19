import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

const BASE_MS = Date.parse('2026-10-24T12:00:00Z')
const BASE_NS = BigInt(BASE_MS) * 1_000_000n
const END_NS = BASE_NS + 120_000_000_000n
const TRACE_ID = 'a'.repeat(32)
const SPAN_ID = '1'.repeat(16)

test('Traces overview hides empty chrome when no traces exist', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1600, height: 1000 })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    localStorage.setItem('odv.theme', 'dark')
    localStorage.setItem('odv.overviewOpen', 'true')
  })

  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result =
      method === 'getStats'
        ? {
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
        : method === 'getTracesOverview'
          ? {
              startTime: null,
              endTime: null,
              bucketWidthNs: null,
              yMinNs: null,
              yMaxNs: null,
              buckets: [],
            }
          : []
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/traces?time=all')
  await expect(page.getByText('No traces in this time range')).toBeVisible()
  await expect(
    page.getByRole('region', { name: 'Traces overview' })
  ).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Overview' })).toBeDisabled()
  expect(errors).toEqual([])
})

test('Traces overview renders continuous bubbles, Y-axis ticks, legend, tooltip, and passes axe in dark mode', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1600, height: 1000 })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    localStorage.setItem('odv.theme', 'dark')
    localStorage.setItem('odv.overviewOpen', 'true')
    localStorage.setItem('signal-drawer:open', 'true')
    localStorage.setItem('signal-detail:open', 'false')
  })

  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 4,
            spanCount: 8,
            serviceCount: 2,
            errorCount: 1,
            lastReceived: null,
          },
          logs: { logCount: 0, errorCount: 0, lastReceived: null },
          metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
          rejections: [],
        }
      if (method === 'getTracesOverview')
        return {
          startTime: BASE_NS.toString(),
          endTime: END_NS.toString(),
          bucketWidthNs: '1000000000',
          yMinNs: '0',
          yMaxNs: '120000000',
          buckets: [
            {
              bucketStart: (BASE_NS + 10_000_000_000n).toString(),
              serviceIdentity: 'svc-checkout',
              serviceName: 'checkout',
              serviceNamespace: 'prod',
              traceCount: 3,
              errorCount: 1,
              medianDurationNs: '80000000',
              maxDurationNs: '120000000',
            },
            {
              bucketStart: (BASE_NS + 60_000_000_000n).toString(),
              serviceIdentity: 'svc-worker',
              serviceName: 'worker',
              serviceNamespace: '',
              traceCount: 1,
              errorCount: 0,
              medianDurationNs: '25000000',
              maxDurationNs: '25000000',
            },
          ],
        }
      if (method === 'searchTraceSummaries')
        return [
          {
            traceId: TRACE_ID,
            hasRootSpan: true,
            rootSpan: { name: 'POST /checkout', serviceName: 'checkout' },
            startTime: (BASE_NS + 10_000_000_000n).toString(),
            durationNs: '80000000',
            spanCount: 2,
            errorCount: 1,
          },
        ]
      if (method === 'getTraceView')
        return {
          traceId: TRACE_ID,
          traceStart: (BASE_NS + 10_000_000_000n).toString(),
          unplacedSpanCount: 0,
          resources: {
            0: {
              attributes: [
                {
                  key: 'service.name',
                  value: { kind: 'string', value: 'checkout' },
                },
              ],
              droppedAttributesCount: 0,
            },
          },
          scopes: {
            0: {
              name: 'test',
              version: '',
              attributes: [],
              droppedAttributesCount: 0,
            },
          },
          spans: [
            {
              depth: 0,
              matched: true,
              spanData: {
                spanId: SPAN_ID,
                parentSpanId: null,
                name: 'POST /checkout',
                traceState: '',
                flags: 1,
                kindCode: 2,
                kind: 'Server',
                start: '0',
                dur: '80000000',
                r: 0,
                s: 0,
                attributes: [],
                links: [],
                events: [],
                droppedAttributesCount: 0,
                droppedEventsCount: 0,
                droppedLinksCount: 0,
                statusCodeValue: 2,
                statusCode: 'Error',
                statusMessage: '',
              },
            },
          ],
        }
      if (method === 'discoverTelemetry') return { rows: [], truncated: false }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/traces?time=all')
  const overview = page.getByRole('region', { name: 'Traces overview' })
  await expect(overview).toBeVisible()
  await expect(
    overview.getByRole('button', { name: /checkout \[3\]/i })
  ).toBeVisible()
  await expect(
    overview.getByRole('button', { name: /worker \[1\]/i })
  ).toBeVisible()
  await expect(overview.locator('.overview-bubble__y-tick-label')).toHaveText([
    '120 ms',
    '60 ms',
    '0 ms',
  ])

  const checkoutBubble = overview.locator(
    `[data-bubble-id="svc-checkout:${(BASE_NS + 10_000_000_000n).toString()}"]`
  )
  await checkoutBubble.focus()
  const tip = page.getByRole('tooltip')
  await expect(tip).toContainText('checkout')
  await expect(tip).toContainText('3 traces')
  await expect(tip).toContainText('1 error trace')
  await expect(tip).toContainText('median 80.000 ms')
  await expect(tip).toContainText('max 120.000 ms')
  await page.keyboard.press('Escape')

  const axeResult = await new AxeBuilder({ page })
    .include('.workspace-shell__overview')
    .analyze()
  expect(axeResult.violations).toEqual([])

  await page.getByRole('button', { name: 'Overview' }).click()
  await expect(overview).toHaveCount(0)
  expect(errors).toEqual([])
})
