import { routeTelemetry, type FixtureRoute } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'
import type { Page } from '@playwright/test'
import { THEMES, themeRgb } from './theme-colours'
import type { ThemeName } from '../src/themes'
import graphPalette from '../src/themes/graph-palette.json' with { type: 'json' }
import {
  GRAPH_INKS,
  GRAPH_PALETTE_VERSION,
  GRAPH_SWATCHES,
  graphSwatch,
} from '../src/themes/graph-inks'
import type {
  AggregateFixture,
  PointFixture,
  SeriesFixture,
  MetricFixture,
} from '../src/test/fixtures/telemetry-fixture-types'
import type { MetricSummary } from '../src/types/api-types'

// The test transport encodes these readable timestamp fixtures as native Arrow.
type MetricSummaryFixture = Omit<MetricSummary, 'lastSeen'> & {
  lastSeen: string | null
}

const startMs = 1_700_000_000_000
const startNs = String(BigInt(startMs) * 1_000_000n)
const endNs = String(BigInt(startMs + 40_000) * 1_000_000n)

function rgb(hex: string) {
  return `rgb(${[1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16)).join(', ')})`
}

function accentRgb(theme: ThemeName) {
  return themeRgb(theme, 'primary')
}

const countRamps: Record<number, { day: string[]; night: string[] }> =
  graphPalette.heatmap.ramps
function countRamp(theme: ThemeName, steps: number) {
  return countRamps[steps]![theme.endsWith('-hiru') ? 'day' : 'night']
}

const resource = {
  attributes: [
    {
      key: 'service.name',
      value: { kind: 'string' as const, value: 'checkout-api' },
    },
  ],
  droppedAttributesCount: 0,
}
const timeseries: SeriesFixture[] = ['first', 'second'].map(name => ({
  seriesRef: name,
  attributes: [{ key: 'route', value: { kind: 'string', value: `/${name}` } }],
  resource,
  datapoints: Array.from({ length: 40 }, (_, index) => ({
    id: `${name}-${index}`,
    metricType: 'Gauge',
    timestamp: String(BigInt(startMs + index * 1000) * 1_000_000n),
    timestampMs: startMs + index * 1000,
    startTime: startNs,
    flags: 0,
    exemplars: [],
    doubleValue: index + 1,
    intValue: null,
    valueType: 'Double',
  })),
  stats: null,
  datapointCount: 40,
  lastSeenNs: endNs,
  rateStats: null,
  views: null,
  sparkline: null,
}))
const metric: MetricFixture = {
  metricRef: 'series-layout',
  name: 'request.duration',
  description: '',
  metadata: [],
  unit: 'ms',
  metricType: 'Gauge',
  aggregationTemporalityCode: null,
  aggregationTemporality: null,
  isMonotonic: null,
  resourceDroppedAttributesCount: 0,
  resourceSchemaUrl: '',
  resource,
  scopeName: '',
  scopeVersion: '',
  scopeSchemaUrl: '',
  scopeDroppedAttributesCount: 0,
  scope: { name: '', version: '', attributes: [], droppedAttributesCount: 0 },
  timeseries,
  aggregate: null,
  scalarAggregate: null,
  datapointCount: 80,
  boundsMismatch: null,
  lastSeenNs: endNs,
  window: {
    requested: { startNs: null, endNs: null },
    effective: { startNs, endNs },
  },
}
const summary: MetricSummaryFixture = {
  metricRef: metric.metricRef,
  name: metric.name,
  unit: metric.unit,
  metricType: 'Gauge',
  aggregationTemporalityCode: null,
  aggregationTemporality: null,
  isMonotonic: null,
  serviceName: 'checkout-api',
  seriesCount: 2,
  seriesCardinality: 2,
  dataPointCount: 80,
  lastValue: 40,
  lastSeen: endNs,
}

function exactMetricFixture(value: MetricFixture) {
  return {
    ...value,
    series: value.timeseries.map(series => ({
      seriesRef: series.seriesRef,
      attributes: series.attributes,
      datapointCount: series.datapointCount,
      firstDatapointTimestamp: series.datapoints[0]?.timestamp ?? null,
      lastDatapointTimestamp: series.datapoints.at(-1)?.timestamp ?? null,
    })),
  }
}

test.beforeEach(async ({ page }) => {
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method === 'getMetric') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: exactMetricFixture(metric),
        },
      })
      return
    }
    const result =
      request.method === 'getMetricView'
        ? metric
        : request.method === 'getMetricsOverview'
          ? {
              startTime: null,
              endTime: null,
              bucketWidthNs: null,
              buckets: [],
            }
          : request.method === 'searchMetricSummaries'
            ? [summary]
            : request.method === 'getMetricAggregateView'
              ? { aggregate: null, scalarAggregate: null }
              : request.method === 'getStats'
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
                    metrics: {
                      metricCount: 1,
                      dataPointCount: 80,
                      lastReceived: null,
                    },
                    rejections: [],
                  }
                : request.method === 'discoverTelemetry'
                  ? { rows: [], truncated: false }
                  : []
    await route.fulfill({ json: { jsonrpc: '2.0', id: request.id, result } })
  })
})

for (const metricType of ['Gauge', 'Sum'] as const) {
  test(`${metricType} shared visibility overrides preferences and restores through reload and history`, async ({
    page,
    browser,
  }) => {
    const value: MetricFixture = {
      ...metric,
      metricType,
      aggregationTemporalityCode: metricType === 'Sum' ? 1 : null,
      aggregationTemporality: metricType === 'Sum' ? 'Delta' : null,
      isMonotonic: metricType === 'Sum' ? true : null,
      timeseries: timeseries.map(series => ({
        ...series,
        datapoints: series.datapoints.map(point => {
          if (point.metricType !== 'Gauge')
            throw new Error('Expected a Gauge fixture')
          return metricType === 'Sum'
            ? {
                ...point,
                metricType,
                aggregationTemporalityCode: 1,
                aggregationTemporality: 'Delta',
                isMonotonic: true,
              }
            : point
        }),
      })),
    }
    async function mockLinkedMetric(target: Page) {
      const chartRequests: string[][] = []
      await routeTelemetry(target, async route => {
        const { id, method, params } = route.request().postDataJSON()
        function resultForRequest() {
          if (method === 'getMetric') return exactMetricFixture(value)
          if (method === 'getMetricView') {
            if (params.targetBuckets > 0)
              chartRequests.push(params.datapointSeriesRefs)
            return {
              ...value,
              timeseries: value.timeseries
                .filter(
                  series =>
                    !params.seriesRefs ||
                    params.seriesRefs.includes(series.seriesRef)
                )
                .map(series => ({
                  ...series,
                  datapoints:
                    !params.datapointSeriesRefs ||
                    params.datapointSeriesRefs.includes(series.seriesRef)
                      ? series.datapoints
                      : [],
                })),
            }
          }
          if (method === 'getMetricAggregateView')
            return { aggregate: null, scalarAggregate: null }
          if (method === 'searchMetricSummaries')
            return [
              {
                ...summary,
                metricType,
                aggregationTemporalityCode: value.aggregationTemporalityCode,
                aggregationTemporality: value.aggregationTemporality,
                isMonotonic: value.isMonotonic,
              },
            ]
          if (method === 'getStats')
            return {
              traces: {
                traceCount: 0,
                spanCount: 0,
                serviceCount: 0,
                errorCount: 0,
                lastReceived: null,
              },
              logs: { logCount: 0, errorCount: 0, lastReceived: null },
              metrics: {
                metricCount: 1,
                dataPointCount: 80,
                lastReceived: null,
              },
              rejections: [],
            }
          return []
        }
        await route.fulfill({
          json: { jsonrpc: '2.0', id, result: resultForRequest() },
        })
      })
      return chartRequests
    }
    const requests = await mockLinkedMetric(page)
    await page.addInitScript(() => {
      localStorage.setItem('signal-detail:open', 'true')
      localStorage.setItem(
        'metrics:view:series-layout',
        JSON.stringify({ visibleKeys: ['first'] })
      )
    })
    await page.setViewportSize({ width: 1920, height: 1100 })
    const query = new URLSearchParams({
      time: 'all',
      q: 'name = "request.duration"',
      agg: 'raw',
      visible: 'second',
      series: 'first',
      dp: 'first-0',
    })
    await page.goto(`/metrics/${metric.metricRef}?${query}`)
    const lines = page.locator('.metric-series-line')
    await expect(lines).toHaveCount(1)
    await expect(lines).toHaveAttribute('data-series-key', 'second')
    await expect(page.locator('[data-dp-id="first-0"]')).toHaveAttribute(
      'aria-expanded',
      'true'
    )
    expect(requests[0]).toEqual(['second'])
    const copied = page.url()
    const fresh = await browser.newContext({
      viewport: { width: 1920, height: 1100 },
    })
    try {
      const opened = await fresh.newPage()
      const freshRequests = await mockLinkedMetric(opened)
      await opened.goto(copied)
      await expect(opened.locator('.metric-series-line')).toHaveCount(1)
      await expect(opened.locator('.metric-series-line')).toHaveAttribute(
        'data-series-key',
        'second'
      )
      expect(freshRequests[0]).toEqual(['second'])
      await page.reload()
      await expect(lines).toHaveCount(1)
      await expect(lines).toHaveAttribute('data-series-key', 'second')
      await expect(page).toHaveURL(copied)

      await page
        .getByRole('checkbox', {
          name: 'Show route: /second in chart',
          exact: true,
        })
        .uncheck()
      await expect(lines).toHaveCount(0)
      expect(new URL(page.url()).searchParams.get('visible')).toBe('none')
      await opened.goto(page.url())
      await expect(
        opened.getByRole('checkbox', {
          name: 'Show route: /first in chart',
          exact: true,
        })
      ).not.toBeChecked()
      await expect(
        opened.getByRole('checkbox', {
          name: 'Show route: /second in chart',
          exact: true,
        })
      ).not.toBeChecked()
      expect(freshRequests.at(-1)).toEqual([])

      await page
        .getByRole('checkbox', {
          name: 'Show route: /first in chart',
          exact: true,
        })
        .check()
      await expect(lines).toHaveCount(1)
      const beforeInspection = page.url()
      await page
        .getByRole('button', { name: 'Select route: /second', exact: true })
        .click()
      await page
        .getByRole('checkbox', {
          name: 'Show route: /second in chart',
          exact: true,
        })
        .check()
      await expect(lines).toHaveCount(2)
      const afterInspection = page.url()
      await page.goBack()
      await expect(page).toHaveURL(beforeInspection)
      await expect(lines).toHaveCount(1)
      await expect(page.locator('[data-dp-id="first-0"]')).toHaveAttribute(
        'aria-expanded',
        'true'
      )
      await page.goForward()
      await expect(page).toHaveURL(afterInspection)
      await expect(lines).toHaveCount(2)
      expect(new URL(page.url()).searchParams.get('q')).toBe(query.get('q'))
    } finally {
      await fresh.close()
    }
  })
}

test('retained datapoints identify their owner through a failed series switch and retry', async ({
  page,
}) => {
  const received = timeseries.map((series, index) => ({
    ...series,
    datapointCount: 1,
    datapoints: [{ ...series.datapoints[0]!, doubleValue: index ? 999 : 7 }],
  }))
  let replacement: FixtureRoute | undefined
  let retry = false
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    if (method !== 'getMetricView') return route.fallback()
    if (
      params.targetBuckets === 0 &&
      params.seriesRefs?.[0] === 'second' &&
      !retry
    ) {
      replacement = route
      return
    }
    const rows =
      params.targetBuckets === 0
        ? received.filter(series =>
            params.seriesRefs.includes(series.seriesRef)
          )
        : received
    await route.fulfill({
      json: { jsonrpc: '2.0', id, result: { ...metric, timeseries: rows } },
    })
  })
  await page.setViewportSize({ width: 1920, height: 1100 })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  await page.goto('/metrics/series-layout?time=all&series=first')
  const section = page.locator('[data-detail-section="datapoints"]')
  const owner = section.getByLabel('Displayed datapoint series')
  const oldRow = section.locator('[data-dp-id="first-0"]')
  await expect(oldRow).toBeVisible()
  await expect(owner).toHaveCount(0)
  await page
    .getByRole('button', { name: 'Select route: /second', exact: true })
    .click()
  await expect.poll(() => Boolean(replacement)).toBe(true)
  await expect(
    page.locator('[data-series-key="second"][aria-selected="true"]')
  ).toBeVisible()
  await expect(oldRow).toBeVisible()
  await expect(owner).toBeVisible()
  await expect(owner).toContainText('request.duration')
  await expect(owner).toContainText('route: /first')
  await expect(owner).not.toContainText('series-layout')
  await expect(owner).not.toContainText('second')
  await replacement!.fulfill({
    json: {
      jsonrpc: '2.0',
      id: replacement!.request().postDataJSON().id,
      error: { code: -32603, message: 'replacement unavailable' },
    },
  })
  await expect(section).toContainText('Could not load datapoints.')
  await expect(oldRow).toBeVisible()
  await expect(owner).toBeVisible()
  await expect(owner).toContainText('route: /first')
  retry = true
  await section.getByRole('button', { name: 'Retry datapoints' }).click()
  await expect(section.locator('[data-dp-id="second-0"]')).toBeVisible()
  await expect(oldRow).toHaveCount(0)
  await expect(owner).toHaveCount(0)
})

test('a fresh metric deep link opens while its list is pending and survives list failure', async ({
  page,
}) => {
  let pendingList: FixtureRoute | undefined
  let exactReads = 0
  await routeTelemetry(page, async route => {
    const { method } = route.request().postDataJSON()
    if (method === 'searchMetricSummaries') {
      pendingList = route
      return
    }
    if (method === 'getMetric') exactReads++
    await route.fallback()
  })
  await page.goto(`/metrics/${metric.metricRef}?time=all`)
  const chart = page.locator('.metrics-page__chart')
  await expect(chart.locator('.metric-series-line')).toHaveCount(2)
  expect(exactReads).toBe(1)
  expect(pendingList).toBeDefined()
  const mountedChart = await chart.elementHandle()
  const failedList = page.waitForResponse(response =>
    response.url().endsWith('/api/data/searchMetricSummaries')
  )
  await pendingList!.fulfill({
    json: {
      jsonrpc: '2.0',
      id: pendingList!.request().postDataJSON().id,
      error: { code: -32603, message: 'metric list unavailable' },
    },
  })
  await (await failedList).finished()
  await expect(page.getByText('Loading metrics…', { exact: true })).toHaveCount(
    0
  )
  await expect(chart.locator('.metric-series-line')).toHaveCount(2)
  expect(await mountedChart!.evaluate(element => element.isConnected)).toBe(
    true
  )
  await expect(
    page.getByRole('button', { name: 'Download metric', exact: true })
  ).toBeEnabled()
  expect(exactReads).toBe(1)
})

for (const statistics of ['pending', 'failed'] as const) {
  test(`metric lists and details remain usable with ${statistics} freshness statistics`, async ({
    page,
  }) => {
    await page.addInitScript(() =>
      localStorage.setItem('signal-detail:open', 'true')
    )
    let statsRequests = 0
    let listRequests = 0
    await routeTelemetry(page, async route => {
      const { id, method } = route.request().postDataJSON()
      if (method === 'getStats') {
        statsRequests++
        if (statistics === 'failed') {
          await route.fulfill({
            json: {
              jsonrpc: '2.0',
              id,
              error: { code: -32603, message: 'statistics unavailable' },
            },
          })
        }
      } else if (method === 'searchMetricSummaries') {
        listRequests++
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id,
            result: [
              {
                ...summary,
                name: listRequests === 1 ? summary.name : 'refreshed.metric',
              },
            ],
          },
        })
      } else await route.fallback()
    })
    await page.goto('/metrics?time=all')
    await expect(
      page.getByRole('button', { name: new RegExp(summary.name) })
    ).toBeVisible()
    const fields = page.getByRole('table', { name: 'Metric fields' })
    await expect(fields).toContainText(metric.name)
    await expect(
      page.getByRole('button', { name: 'Download metric', exact: true })
    ).toBeEnabled()
    expect(statsRequests).toBeGreaterThan(0)
    const initialFields = await fields.elementHandle()
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await expect(
      page.getByRole('button', { name: /refreshed.metric/ })
    ).toBeVisible()
    await expect(fields).toContainText(metric.name)
    expect(
      await fields.evaluate((node, before) => node === before, initialFields)
    ).toBe(true)
    await expect(
      page.getByText('Loading metrics…', { exact: true })
    ).toHaveCount(0)
    await expect(
      page.getByText('statistics unavailable', { exact: true })
    ).toHaveCount(0)
  })
}

test('a failed metric search retains the mounted chart and selected datapoint through recovery', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1100 })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  let failSearch = false
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    if (method === 'searchMetricSummaries' && failSearch) {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          error: { code: -32603, message: 'metric search unavailable' },
        },
      })
    } else await route.fallback()
  })
  await page.goto(
    `/metrics/${metric.metricRef}?time=all&series=first&dp=first-0`
  )
  const chart = page.locator('.metrics-page__chart')
  const line = chart.locator('.metric-series-line[data-series-key="first"]')
  const datapoint = page.locator('[data-dp-id="first-0"]')
  await expect(line).toBeVisible()
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  const originalChart = await chart.elementHandle()
  const originalLine = await line.elementHandle()
  failSearch = true
  const editor = page.getByRole('textbox', {
    name: 'Search metrics',
    exact: true,
  })
  await editor.fill('name = "current"')
  await editor.press('Enter')
  await expect(page.getByRole('alert')).toContainText(
    'metric search unavailable'
  )
  expect(
    await chart.evaluate((node, before) => node === before, originalChart)
  ).toBe(true)
  expect(
    await line.evaluate((node, before) => node === before, originalLine)
  ).toBe(true)
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  expect(new URL(page.url()).searchParams.get('dp')).toBe('first-0')
  failSearch = false
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(page.getByRole('alert')).toHaveCount(0)
  expect(
    await chart.evaluate((node, before) => node === before, originalChart)
  ).toBe(true)
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  expect(new URL(page.url()).searchParams.get('q')).toBe('name = "current"')
})

test('compact series labels retain hidden rows and load exact context only on disclosure', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1100 })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  const receivedContext = 'received context not included in the series labels'
  const contextRequests: Record<string, unknown>[] = []
  const comparisonRequests: Record<string, unknown>[] = []
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    if (method === 'getMetricView') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: {
            ...metric,
            timeseries: timeseries.map(series => ({
              ...series,
              attributesComplete: false,
              labelPreviews: [
                {
                  key: 'route',
                  text: series.seriesRef === 'first' ? '/first' : '/second',
                },
              ],
            })),
          },
        },
      })
    } else if (method === 'getMetricSeriesOrder') {
      comparisonRequests.push(params)
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result:
            params.direction === 'asc'
              ? ['first', 'second']
              : ['second', 'first'],
        },
      })
    } else if (method === 'getMetricSeries') {
      contextRequests.push(params)
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: {
            ...metric,
            seriesRef: params.seriesRef,
            datapoints: [],
            attributes: [
              ...timeseries.find(
                series => series.seriesRef === params.seriesRef
              )!.attributes,
              {
                key: 'full.context',
                value: { kind: 'string', value: receivedContext },
              },
            ],
          },
        },
      })
    } else await route.fallback()
  })
  await page.goto(`/metrics/${metric.metricRef}?time=all`)
  const table = page.getByRole('grid', { name: 'Metric series', exact: true })
  await expect(table).toContainText('/first')
  expect(contextRequests).toHaveLength(0)
  expect(comparisonRequests).toHaveLength(0)
  await table
    .getByRole('checkbox', { name: 'Show route: /second in chart' })
    .uncheck()
  await expect(
    table.getByRole('button', { name: 'Select route: /first', exact: true })
  ).toBeVisible()
  await expect(
    table.getByRole('button', { name: 'Select route: /second', exact: true })
  ).toBeVisible()
  const sort = table.getByRole('button', { name: 'Sort by route', exact: true })
  await sort.click()
  await expect.poll(() => comparisonRequests.length).toBe(1)
  await expect(table.locator('th[aria-sort="ascending"]')).toContainText(
    'route'
  )
  expect(comparisonRequests[0]).toEqual({
    metricRef: metric.metricRef,
    startTime: metric.window.requested.startNs,
    endTime: metric.window.requested.endNs,
    seriesRefs: ['first', 'second'],
    key: 'route',
    direction: 'asc',
  })
  await sort.click()
  await expect(table.locator('tr[data-series-key]').first()).toHaveAttribute(
    'data-series-key',
    'second'
  )
  expect(comparisonRequests).toHaveLength(2)
  await expect(
    table.getByRole('checkbox', { name: 'Show route: /second in chart' })
  ).not.toBeChecked()
  await table
    .getByRole('button', { name: 'Expand attributes for route: /first' })
    .click()
  await expect(table).toContainText(receivedContext)
  expect(contextRequests).toEqual([
    {
      metricRef: metric.metricRef,
      seriesRef: 'first',
      startTime: null,
      endTime: null,
      includeDatapoints: false,
    },
  ])
})

test('metric replacement keeps its displayed identity and mounted headers during delayed loading', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.setViewportSize({ width: 1920, height: 1100 })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  const replacement = {
    ...metric,
    metricRef: 'replacement',
    name: 'replacement.metric',
  }
  let release: (() => Promise<void>) | undefined
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    if (method === 'searchMetricSummaries') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: [
            summary,
            {
              ...summary,
              metricRef: replacement.metricRef,
              name: replacement.name,
            },
          ],
        },
      })
    } else if (
      method === 'getMetricView' &&
      params.metricRef === replacement.metricRef
    ) {
      release = () =>
        route.fulfill({ json: { jsonrpc: '2.0', id, result: replacement } })
    } else await route.fallback()
  })
  await page.goto(`/metrics/${metric.metricRef}?time=all&series=first`)
  const fields = page.getByRole('table', { name: 'Metric fields' })
  const header = page.locator('.page-layout__main-chrome > .pane-header')
  await expect(fields).toContainText(metric.name)
  const datapoint = page.locator('[data-dp-id="first-0"]')
  await expect(datapoint).toBeVisible()
  const nodes = await page.evaluateHandle(() => [
    document.querySelector('.page-layout__main-chrome > .pane-header'),
    document.querySelector('[aria-label="Metric fields"]'),
    document.querySelector('#metric-chart-tabpanel'),
  ])
  await page.clock.install()
  await page.clock.pauseAt(new Date())
  await page
    .locator('#signal-drawer-panel')
    .getByRole('button', { name: /replacement.metric/ })
    .click()
  await expect.poll(() => !!release).toBe(true)
  const requestedURL = page.url()
  await expect(header).toContainText(metric.name)
  await expect(fields).toContainText(metric.name)
  await expect(page.getByText('Loading selected metric…')).toHaveCount(0)
  await page.clock.runFor(200)
  await expect(page.getByText('Loading selected metric…')).toBeVisible()
  await page.clock.resume()
  await datapoint.click()
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  expect(page.url()).toBe(requestedURL)
  await page.getByRole('group', { name: 'asDouble', exact: true }).hover()
  await page.getByRole('button', { name: 'Copy asDouble', exact: true }).click()
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe('1')
  await datapoint.press('Enter')
  await expect(datapoint).toHaveAttribute('aria-expanded', 'false')
  await datapoint.press('Space')
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  expect(page.url()).toBe(requestedURL)
  expect(
    await nodes.evaluate(original => original.every(node => node?.isConnected))
  ).toBe(true)
  await release!()
  await expect(header).toContainText(replacement.name)
  await expect(fields).toContainText(replacement.name)
  await expect(page.getByText('Loading selected metric…')).toHaveCount(0)
  expect(
    await nodes.evaluate(original => original.every(node => node?.isConnected))
  ).toBe(true)
})

test('datapoints remain interactive when a chart response reuses the received-series cache', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1100 })
  await page.addInitScript(() => {
    localStorage.setItem('signal-detail:open', 'true')
    localStorage.setItem(
      'metrics:view:series-layout',
      JSON.stringify({ visibleKeys: ['first'] })
    )
  })
  let viewRequests = 0
  let rawRequests = 0
  let release: (() => Promise<void>) | undefined
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    if (method !== 'getMetricView') return route.fallback()
    if (params.targetBuckets === 0) {
      rawRequests++
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: { ...metric, timeseries: [timeseries[0]] },
        },
      })
    }
    if (++viewRequests === 1) {
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: {
            ...metric,
            timeseries: [timeseries[0], { ...timeseries[1], datapoints: [] }],
          },
        },
      })
    }
    release = () =>
      route.fulfill({ json: { jsonrpc: '2.0', id, result: metric } })
  })
  await page.goto(
    `/metrics/${metric.metricRef}?time=all&series=first&dp=first-0`
  )
  const datapoint = page.locator('[data-dp-id="first-0"]')
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  const original = await datapoint.elementHandle()
  await page
    .getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
    .check()
  await expect.poll(() => !!release).toBe(true)
  await release!()
  await expect(page.getByText('Loading selected metric…')).toHaveCount(0)
  await expect(
    page.locator('#metric-chart-tabpanel .metric-series-line')
  ).toHaveCount(2)
  expect(rawRequests).toBe(1)
  expect(
    await datapoint.evaluate((node, before) => node === before, original)
  ).toBe(true)
  await datapoint.press('Enter')
  await expect(datapoint).toHaveAttribute('aria-expanded', 'false')
  expect(new URL(page.url()).searchParams.has('dp')).toBe(false)
  await datapoint.click()
  await expect(datapoint).toHaveAttribute('aria-expanded', 'true')
  expect(new URL(page.url()).searchParams.get('dp')).toBe('first-0')
})

for (const change of ['series', 'refresh'] as const) {
  test(`empty datapoints recover through a failed ${change} request and retry`, async ({
    page,
    context,
  }) => {
    await context.grantPermissions(['clipboard-read', 'clipboard-write'])
    await page.setViewportSize({ width: 1920, height: 1100 })
    await page.addInitScript(() =>
      localStorage.setItem('signal-detail:open', 'true')
    )
    let requests = 0
    const pending: FixtureRoute[] = []
    await routeTelemetry(page, async route => {
      const { id, method, params } = route.request().postDataJSON()
      if (method !== 'getMetricView' || params.targetBuckets !== 0)
        return route.fallback()
      if (++requests === 1) {
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id,
            result: { ...metric, timeseries: [], datapointCount: 0 },
          },
        })
      } else pending.push(route)
    })
    await page.goto(`/metrics/${metric.metricRef}?time=all&series=first`)
    const section = page.locator('[data-detail-section="datapoints"]')
    await expect(section).toHaveAttribute('data-detail-group', 'inactive')
    await expect(section).toContainText('[0]')
    if (change === 'series') {
      await page
        .getByRole('button', { name: 'Select route: /second', exact: true })
        .click()
    } else
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await expect.poll(() => pending.length).toBe(1)
    await expect(section).not.toHaveAttribute('data-detail-group', 'inactive')
    await expect(section).not.toContainText('[0]')
    await expect(
      page.getByText('Loading datapoints…', { exact: true })
    ).toBeVisible()
    const failed = pending[0]!
    await failed.fulfill({
      json: {
        jsonrpc: '2.0',
        id: failed.request().postDataJSON().id,
        error: { code: -32603, message: 'raw series unavailable' },
      },
    })
    await expect(section).toContainText('Could not load datapoints.')
    await page
      .getByRole('button', { name: 'Retry datapoints', exact: true })
      .click()
    await expect.poll(() => pending.length).toBe(2)
    const next = pending[1]!
    const seriesRef = change === 'series' ? 'second' : 'first'
    await next.fulfill({
      json: {
        jsonrpc: '2.0',
        id: next.request().postDataJSON().id,
        result: {
          ...metric,
          timeseries: timeseries.filter(
            series => series.seriesRef === seriesRef
          ),
        },
      },
    })
    const point = page.locator(`[data-dp-id="${seriesRef}-0"]`)
    await expect(point).toBeVisible()
    await expect(section.locator('summary')).toContainText('[40]')
    await point.click()
    await expect(point).toHaveAttribute('aria-expanded', 'true')
    expect(new URL(page.url()).searchParams.get('dp')).toBe(`${seriesRef}-0`)
    await page.getByRole('group', { name: 'asDouble', exact: true }).hover()
    await page
      .getByRole('button', { name: 'Copy asDouble', exact: true })
      .click()
    await expect
      .poll(() => page.evaluate(() => navigator.clipboard.readText()))
      .toBe('1')
  })
}

test('series IDs stay on one line beside a separate compact colour column', async ({
  page,
}) => {
  const ids = [
    '888d17a7-2d32-4945-bc9c-2f4bd2aab16f',
    '47801e24-eb28-4964-b691-79ca4638f84e',
  ]
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON()
    if (request.method !== 'getMetricView') return route.fallback()
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result: {
          ...metric,
          timeseries: timeseries.map((series, index) => ({
            ...series,
            attributes: [
              {
                key: 'session.id',
                value: { kind: 'string', value: ids[index] },
              },
            ],
          })),
        },
      },
    })
  })
  await page.setViewportSize({ width: 1440, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const row = page.locator('.ts-row[data-series-key]').first()
  const identifier = row.locator('.ts-row__attrs .identifier')
  await expect(identifier).toHaveAttribute('title', ids[0]!)
  await expect(identifier.locator('[aria-hidden="true"]')).toHaveText(
    '888d17a7…d2aab16f'
  )
  await expect(identifier).toHaveCSS('white-space', 'nowrap')
  const spacing = await row.evaluate(row => {
    const picker = row.querySelector('.series-colour-edit')!
    const dot = picker.querySelector('.rounded-full')!
    const identifier = row.querySelector('.identifier')!
    return {
      separate: picker.closest('td') !== identifier.closest('td'),
      gap:
        identifier.getBoundingClientRect().left -
        dot.getBoundingClientRect().right,
    }
  })
  expect(spacing.separate).toBe(true)
  expect(spacing.gap).toBeGreaterThanOrEqual(8)
  expect(spacing.gap).toBeLessThanOrEqual(16)
  await row
    .getByRole('button', { name: `Select session.id: ${ids[0]}` })
    .click()
  await expect(
    page
      .getByRole('region', { name: 'Selected series datapoints' })
      .locator('tr[data-dp-id]')
  ).toHaveCount(25)
  await row
    .getByRole('button', {
      name: `Expand attributes for session.id: ${ids[0]}`,
    })
    .click()
  await expect(
    page.locator(
      '[data-series-attributes="first"] [data-field="session.id"] .detail-property__body'
    )
  ).toHaveText(ids[0]!)
})

async function expectRoundedAxes(page: Page, colour: string) {
  const axes = page.locator('.metric-axes')
  await expect(axes).toHaveCount(1)
  await expect(axes).toHaveCSS('border-left-width', '1px')
  await expect(axes).toHaveCSS('border-bottom-width', '1px')
  await expect(axes).toHaveCSS('border-left-color', colour)
  await expect(axes).toHaveCSS('border-bottom-left-radius', '12px')
  await expect(axes).toHaveCSS('pointer-events', 'none')
  await expect(axes).toHaveAttribute('aria-hidden', 'true')
  await expect(page.locator('.metric-chart-view .lc-axis-rule')).toHaveCount(0)
  await expect(page.locator('.metric-dot-grid')).toHaveCount(0)
  await expect(page.locator('.metric-chart-view .lc-grid')).toHaveCount(0)
}

async function expectMeasuredAxisGutter(page: Page) {
  const chart = page
    .locator('#metric-chart-tabpanel svg.lc-layout-svg')
    .filter({ has: page.locator('.placement-left') })
  await expect(chart).toBeVisible()
  await page.evaluate(() => document.fonts.ready)
  await expect
    .poll(() =>
      chart.evaluate(svg => {
        const bounds = svg.getBoundingClientRect()
        const root = svg.closest('.metric-chart-plot, .heatmap-wrapper')!
        const axis = root.querySelector('.metric-axes')!.getBoundingClientRect()
        const labels = [
          ...svg.querySelectorAll('.placement-left .lc-axis-tick-label'),
        ]
        const xLabels = [
          ...svg.querySelectorAll('.placement-bottom .lc-axis-tick-label'),
        ]
        const unit = svg
          .querySelector('.placement-left .lc-axis-label')!
          .getBoundingClientRect()
        return {
          labelsPresent: labels.length > 0,
          aligned: labels.every(
            label =>
              Math.abs(axis.left - label.getBoundingClientRect().right - 7.5) <
              1
          ),
          unitAligned: Math.abs(unit.left - axis.left) < 1,
          unitAbove: unit.bottom < axis.top && unit.top >= bounds.top - 1,
          valuesFit: labels.every(
            label => label.getBoundingClientRect().left >= bounds.left - 1
          ),
          xFit: xLabels.every(
            label => label.getBoundingClientRect().left >= bounds.left - 1
          ),
        }
      })
    )
    .toEqual({
      labelsPresent: true,
      aligned: true,
      unitAligned: true,
      unitAbove: true,
      valuesFit: true,
      xFit: true,
    })
}

test('time-series Y-axis labels sit beside the axis and remeasure after resize and larger text', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?time=all&agg=raw`)
  const header = page.getByRole('region', { name: 'Metric chart', exact: true })
  await expect(header.locator('.pane-header__subtitle')).toHaveCount(0)
  await expect(header.getByRole('img', { name: 'checkout-api' })).toBeVisible()
  await expectMeasuredAxisGutter(page)
  for (const width of [1200, 900, 1920]) {
    await page.setViewportSize({ width, height: 1000 })
    await expectMeasuredAxisGutter(page)
  }
  const axes = page.locator('.metric-axes')
  const before = await axes.evaluate(element =>
    parseFloat((element as HTMLElement).style.left)
  )
  await page
    .locator('html')
    .evaluate(element => (element.style.fontSize = '24px'))
  await expectMeasuredAxisGutter(page)
  await expect
    .poll(() =>
      axes.evaluate(element => parseFloat((element as HTMLElement).style.left))
    )
    .toBeGreaterThan(before)
  await expect(
    page.locator('.placement-left .lc-axis-tick-label').first()
  ).toHaveCSS('font-size', '21px')
})

test('metric descriptions stay in Details rather than summary cards', async ({
  page,
}) => {
  const description =
    'Synthetic heatmap playground, same samples as the explicit histogram: Load burst'
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    if (method === 'searchMetricSummaries')
      return route.fulfill({
        json: { jsonrpc: '2.0', id, result: [{ ...summary, description }] },
      })
    if (method === 'getMetricView')
      return route.fulfill({
        json: { jsonrpc: '2.0', id, result: { ...metric, description } },
      })
    return route.fallback()
  })
  await page.setViewportSize({ width: 1920, height: 1080 })
  await page.goto(`/metrics/${metric.metricRef}`)
  const card = page.getByRole('button', { name: /^request\.duration/ })
  await expect(card).toBeVisible()
  await expect(card).not.toContainText(description)
  await expect(
    card.locator('.signal-row__lead, .signal-row__description')
  ).toHaveCount(0)
  await expect(card.locator('.signal-row__meta-row')).toHaveCount(0)
  const date = card.locator('.signal-row__date')
  await expect(date).toHaveText(/Last seen:.*Last value: 40 ms/)
  await page.evaluate(() => document.fonts.ready)
  const layout = await date.evaluate(element => {
    const [seen, value] = [...element.children].map(child =>
      child.getBoundingClientRect()
    )
    return {
      seen: seen!.toJSON(),
      value: value!.toJSON(),
      overflow: element.scrollWidth > element.clientWidth,
    }
  })
  expect(layout.seen.y).toBeCloseTo(layout.value.y, 0)
  expect(layout.value.x - layout.seen.right).toBeGreaterThanOrEqual(16)
  expect(layout.overflow).toBe(false)
  await expect(
    page
      .getByRole('table', { name: 'Metric fields' })
      .getByText(description, { exact: true })
  ).toBeVisible()
})

test('series header hover and keyboard focus emphasize only the corresponding visible line', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const headers = page.locator('.ts-row[data-series-key]')
  const first = page.locator('.metric-series-line[data-series-key="first"]')
  const second = page.locator('.metric-series-line[data-series-key="second"]')
  await expect(first).toBeVisible()
  const url = page.url()
  const path = await first.getAttribute('d')
  await headers.first().hover()
  await expect(first).toHaveAttribute('data-emphasized', 'true')
  await expect(second).toHaveAttribute('data-emphasized', 'false')
  await expect(headers.first().locator('..')).not.toHaveAttribute('open')
  await page.getByRole('region', { name: 'Metric chart', exact: true }).hover()
  await expect(first).toHaveAttribute('data-emphasized', 'false')
  await headers.nth(1).focus()
  await expect(second).toHaveAttribute('data-emphasized', 'true')
  await expect(first).toHaveAttribute('data-emphasized', 'false')
  await headers.nth(1).getByRole('checkbox').focus()
  await expect(second).toHaveAttribute('data-emphasized', 'true')
  await page
    .getByRole('button', { name: 'Download metric', exact: true })
    .focus()
  await expect(second).toHaveAttribute('data-emphasized', 'false')
  await expect(first).toHaveAttribute('d', path!)
  expect(page.url()).toBe(url)
  await headers.first().getByRole('checkbox').uncheck()
  await expect(first).toHaveCount(0)
  await headers.first().hover()
  await expect(second).toHaveAttribute('data-emphasized', 'false')
})

test('time-series axes use the shared rounded Muted border', async ({
  page,
}) => {
  await page.addInitScript(() =>
    localStorage.setItem('theme', 'madoromi-fuyu-yoru')
  )
  await page.goto(`/metrics/${metric.metricRef}`)
  await expect(page.locator('.metric-time-series-chart')).toBeVisible()
  await expectRoundedAxes(page, themeRgb('madoromi-fuyu-yoru', 'muted'))
})

for (const { id: theme } of THEMES) {
  test(`categorical series keep their saved colours across season changes and reloads in ${theme}`, async ({
    page,
  }) => {
    await page.addInitScript(
      ({ theme, version }) => {
        localStorage.setItem('theme', theme)
        const key = `graph-colour-slots:${version}:224:metric:series-layout`
        if (!localStorage.getItem(key))
          localStorage.setItem(
            key,
            JSON.stringify([
              ['first', 0],
              ['second', 1],
            ])
          )
      },
      { theme, version: GRAPH_PALETTE_VERSION }
    )
    await page.setViewportSize({ width: 1920, height: 1000 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
    const lines = page.locator('.metric-series-line')
    await expect(lines).toHaveCount(2)
    await expect(lines.first()).toBeVisible()
    const drawing = () =>
      lines.evaluateAll(elements =>
        elements.map(element => ({
          key: element.getAttribute('data-series-key'),
          path: element.getAttribute('d'),
          colour: getComputedStyle(element).stroke,
        }))
      )
    const original = await drawing()
    const official = GRAPH_INKS.flatMap(ink => ink.swatches)
    expect(official).toHaveLength(224)
    expect(original.map(line => line.colour)).toEqual(
      [0, 1].map(slot => rgb(GRAPH_SWATCHES[slot]!.color))
    )
    expect(new Set(original.map(line => line.colour)).size).toBe(2)

    await expect(
      page.getByRole('button', { name: /^Colour for route:/ })
    ).toHaveCount(2)
    const second = page.getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
    await second.uncheck()
    await expect(lines).toHaveCount(1)
    await second.check()
    await expect(lines).toHaveCount(2)

    await page.getByRole('button', { name: 'Settings' }).click()
    const settings = page.getByRole('dialog', { name: 'Settings' })
    await settings.getByRole('tab', { name: 'Appearance' }).click()
    await settings.getByRole('button', { name: 'Winter' }).click()
    await page.keyboard.press('Escape')
    await expect.poll(drawing).toEqual(original)
    await page.reload()
    await expect(lines).toHaveCount(2)
    await page.getByRole('button', { name: 'Settings' }).click()
    await settings.getByRole('tab', { name: 'Appearance' }).click()
    await settings.getByRole('radio', { name: 'Night', exact: true }).click()
    await page.keyboard.press('Escape')
    await expect.poll(drawing).toEqual(original)
  })
}

test('series colour picker overrides persist independently of visibility and disclosure and reset to automatic', async ({
  page,
}) => {
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON()
    if (request.method !== 'getMetricView') return route.fallback()
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result: {
          ...metric,
          timeseries: timeseries.map(series => ({
            ...series,
            attributes: [
              ...series.attributes,
              {
                key: 'session.id',
                value: {
                  kind: 'string',
                  value: `long-session-identifier-${series.seriesRef}`,
                },
              },
              { key: 'common', value: { kind: 'string', value: 'same' } },
            ],
          })),
        },
      },
    })
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const first = page.locator('.metric-series-line[data-series-key="first"]')
  const second = page.locator('.metric-series-line[data-series-key="second"]')
  await expect(first).toBeVisible()
  const original = await first.evaluate(
    element => getComputedStyle(element).stroke
  )
  const other = await second.evaluate(
    element => getComputedStyle(element).stroke
  )
  const picker = page.getByLabel('Colour for route: /first', { exact: true })
  const hex = page.getByRole('textbox', {
    name: 'Colour value',
    exact: true,
  })
  const disclosure = page.locator('.ts-row[data-series-key]').first()
  await expect(disclosure.locator('.ts-row__attrs')).toHaveText('/first')
  await expect(disclosure.locator('.ts-row__attrs')).toHaveAttribute(
    'title',
    /session.id: long-session-identifier-first/
  )
  const attributeDisclosure = disclosure.locator('.ts-row__caret')
  const wasOpen = await attributeDisclosure.evaluate(element =>
    element.getAttribute('aria-expanded')
  )
  const title = (await disclosure.locator('.ts-row__attrs').boundingBox())!
  const edit = (await picker.boundingBox())!
  expect(edit.x + edit.width).toBeLessThanOrEqual(title.x)
  const dot = disclosure.locator('.series-colour-edit > span')
  await page.mouse.move(0, 0)
  await expect(dot).toBeVisible()
  await picker.focus()
  await picker.click()
  await expect(hex).toBeFocused()
  const hue = page.getByRole('slider', { name: 'Hue', exact: true })
  const before = await hue.getAttribute('aria-valuenow')
  await hue.focus()
  await hue.press('ArrowRight')
  await expect(hue).not.toHaveAttribute('aria-valuenow', before!)
  await expect(first).not.toHaveCSS('stroke', original)
  await page.keyboard.press('Escape')
  await expect(picker).toBeFocused()
  expect(await attributeDisclosure.getAttribute('aria-expanded')).toBe(wasOpen)
  await expect(disclosure).toHaveAttribute('aria-selected', 'false')
  const visible = page.getByRole('checkbox', {
    name: 'Show route: /first in chart',
    exact: true,
  })
  await picker.click()
  await hex.fill('#123abc')
  await expect(first).toHaveCSS('stroke', rgb('#123abc'))
  await expect(second).toHaveCSS('stroke', other)
  await expect(dot).toHaveCSS('background-color', rgb('#123abc'))
  await expect(visible).toHaveCSS(
    'color',
    await page
      .getByRole('checkbox', {
        name: 'Show route: /second in chart',
        exact: true,
      })
      .evaluate(element => getComputedStyle(element).color)
  )
  await expect(visible).toHaveCSS('background-color', 'rgba(0, 0, 0, 0)')
  await expect(visible).toBeChecked()
  expect(await attributeDisclosure.getAttribute('aria-expanded')).toBe(wasOpen)
  await page.keyboard.press('Escape')
  await visible.uncheck()
  await expect(picker).toBeVisible()
  await expect(visible).not.toBeChecked()
  await expect(disclosure.locator('.ts-row__attrs')).toHaveText('/first')
  await picker.click()
  await hex.fill('#654321')
  await expect(dot).toHaveCSS('background-color', rgb('#654321'))
  await expect(first).toHaveCount(0)
  await expect(visible).not.toBeChecked()
  await page
    .getByRole('button', {
      name: 'Reset colour for route: /first to automatic',
      exact: true,
    })
    .click()
  await expect(dot).toHaveCSS('background-color', original)
  await hex.fill('#123abc')
  await page.keyboard.press('Escape')
  await visible.check()
  await expect(first).toHaveCSS('stroke', rgb('#123abc'))
  await picker.click()
  await hex.fill('#a234bc')
  await expect(first).toHaveCSS('stroke', rgb('#a234bc'))
  await page.reload()
  await picker.click()
  await expect(hex).toHaveValue('#a234bc')
  await expect(first).toHaveCSS('stroke', rgb('#a234bc'))
  await disclosure.hover()
  await page
    .getByRole('button', {
      name: 'Reset colour for route: /first to automatic',
      exact: true,
    })
    .click()
  await expect(first).toHaveCSS('stroke', original)
  await expect(second).toHaveCSS('stroke', other)
  await page.reload()
  await expect(first).toHaveCSS('stroke', original)
})

test('series table sorts attributes while retaining checked choices and colours', async ({
  page,
}) => {
  const samples = [
    { key: 'a', model: 'haiku', type: 'input' },
    { key: 'b', model: 'haiku', type: 'output' },
    { key: 'c', model: 'sonnet', type: 'input' },
  ]
  const received: MetricFixture = {
    ...metric,
    timeseries: samples.map(sample => ({
      ...timeseries[0]!,
      seriesRef: sample.key,
      attributes: [
        { key: 'model', value: { kind: 'string', value: sample.model } },
        { key: 'type', value: { kind: 'string', value: sample.type } },
      ],
      datapoints: timeseries[0]!.datapoints.map((point, index) => ({
        ...point,
        id: `${sample.key}-${index}`,
      })),
    })),
  }
  let requested: string[] = []
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON()
    if (request.method === 'getMetricView')
      return route.fulfill({
        json: { jsonrpc: '2.0', id: request.id, result: received },
      })
    if (request.method === 'getMetricSeriesOrder') {
      const { key, direction } = request.params
      const order =
        key === 'model'
          ? direction === 'asc'
            ? ['a', 'b', 'c']
            : ['c', 'a', 'b']
          : direction === 'asc'
            ? ['a', 'c', 'b']
            : ['b', 'a', 'c']
      return route.fulfill({
        json: { jsonrpc: '2.0', id: request.id, result: order },
      })
    }
    if (request.method === 'getMetricAggregateView') {
      requested = request.params.seriesRefs
      expect(request.params.selectedSeriesRefs).toEqual([])
    }
    return route.fallback()
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const grid = page.getByRole('grid', { name: 'Metric series', exact: true })
  const rows = grid.locator('.ts-row:visible')
  const lines = page.locator('.metric-series-line')
  await expect(lines).toHaveCount(3)
  const colors = await lines.evaluateAll(elements =>
    Object.fromEntries(
      elements.map(element => [
        element.getAttribute('data-series-key'),
        getComputedStyle(element).stroke,
      ])
    )
  )
  await grid.getByRole('button', { name: 'Sort by model', exact: true }).click()
  await grid.getByRole('button', { name: 'Sort by model', exact: true }).click()
  await expect(rows.first()).toHaveAttribute('data-series-key', 'c')
  await expect(
    grid.getByRole('columnheader').filter({
      has: page.getByRole('button', { name: 'Sort by model', exact: true }),
    })
  ).toHaveAttribute('aria-sort', 'descending')
  await expect(grid.getByRole('button', { name: /^Filter / })).toHaveCount(0)
  await expect(rows).toHaveCount(3)
  await expect(lines).toHaveCount(3)
  await grid
    .getByRole('checkbox', {
      name: 'Show model: haiku · type: input in chart',
      exact: true,
    })
    .uncheck()
  await grid.getByRole('button', { name: 'Sort by type', exact: true }).click()
  await grid.getByRole('button', { name: 'Sort by type', exact: true }).click()
  await expect(rows.first()).toHaveAttribute('data-series-key', 'b')
  await expect(rows).toHaveCount(3)
  await expect(lines).toHaveCount(2)
  expect(requested).toEqual([])
  await expect(
    grid.getByRole('checkbox', {
      name: 'Show model: haiku · type: input in chart',
      exact: true,
    })
  ).not.toBeChecked()
  for (const key of ['b', 'c'])
    await expect(
      page.locator(`.metric-series-line[data-series-key="${key}"]`)
    ).toHaveCSS('stroke', colors[key]!)
  await expect(
    grid.getByRole('button', { name: 'Sort by model', exact: true })
  ).toBeVisible()
  await expect(
    grid.getByRole('button', { name: 'Sort by type', exact: true })
  ).toBeVisible()
  await page
    .getByRole('checkbox', { name: 'Show combined average', exact: true })
    .check()
  await expect.poll(() => requested).toEqual(['b', 'c'])
  await expect(
    page.getByRole('checkbox', { name: /across all series/ })
  ).toHaveCount(0)
  await page.setViewportSize({ width: 390, height: 844 })
  await page
    .getByRole('button', { name: 'Collapse sidebar', exact: true })
    .click()
  await expect(
    page.getByRole('region', {
      name: 'Metric series table viewport',
      exact: true,
    })
  ).toBeVisible()
  expect(
    await grid.evaluate(element => element.getBoundingClientRect().width)
  ).toBeGreaterThan(300)
})

test.describe('independent histogram aggregate loading', () => {
  const bucket: AggregateFixture = {
    timestamp: startNs,
    startTime: startNs,
    count: 12,
    sum: 18,
    min: 0,
    max: 4,
    quantiles: { '0.5': 1.5, '0.95': 1.9, '0.99': 2 },
    explicitBounds: [1, 2],
    bucketCounts: [2, 7, 3],
  }

  for (const metricType of ['Histogram', 'ExponentialHistogram'] as const) {
    test(`${metricType} links restore 100 visible series without a selection cap`, async ({
      page,
    }) => {
      const keys = Array.from(
        { length: 100 },
        (_, index) =>
          `00000000-0000-4000-8000-${index.toString(16).padStart(12, '0')}`
      )
      const distribution =
        metricType === 'Histogram'
          ? { explicitBounds: [1, 2], bucketCounts: [2, 7, 3] }
          : {
              scale: 0,
              zeroCount: 2,
              zeroThreshold: 0.1,
              positiveBucketOffset: 0,
              positiveBucketCounts: [7, 3],
              negativeBucketOffset: 0,
              negativeBucketCounts: [],
            }
      const value: MetricFixture = {
        ...metric,
        metricType,
        aggregationTemporalityCode: 1,
        aggregationTemporality: 'Delta',
        timeseries: keys.map((key, index) => ({
          ...timeseries[0]!,
          seriesRef: key,
          attributes: [
            { key: 'index', value: { kind: 'int64', value: String(index) } },
          ],
          datapoints: [],
        })),
      }
      const selected: string[][] = []
      const initial: string[][] = []
      await routeTelemetry(page, async route => {
        const { id, method, params } = route.request().postDataJSON()
        function resultForRequest() {
          if (method === 'getMetric') return exactMetricFixture(value)
          if (method === 'getMetricView') {
            initial.push(params.datapointSeriesRefs)
            return value
          }
          if (method === 'searchMetricSummaries')
            return [
              {
                ...summary,
                metricType,
                aggregationTemporalityCode: 1,
                aggregationTemporality: 'Delta',
                seriesCount: keys.length,
                seriesCardinality: keys.length,
              },
            ]
          if (method === 'getMetricAggregateView') {
            selected.push(params.seriesRefs)
            return {
              aggregate: [{ ...bucket, ...distribution }],
              scalarAggregate: null,
            }
          }
        }
        const result = resultForRequest()
        if (result === undefined) return route.fallback()
        await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
      })
      const query = new URLSearchParams({
        time: 'all',
        htab: 'quantiles',
        hscope: 'window',
        visible: keys.join(','),
      })
      await page.goto(`/metrics/${metric.metricRef}?${query}`)
      await expect(page.locator('.heatmap-cell').first()).toBeVisible()
      expect(initial[0]).toEqual(keys)
      expect(selected).toHaveLength(2)
      expect(
        selected.every(
          selection => JSON.stringify(selection) === JSON.stringify(keys)
        )
      ).toBe(true)
      const url = new URL(page.url())
      expect(url.searchParams.get('visible')).toBe(keys.join(','))
      expect(url.searchParams.get('htab')).toBe('heatmap')
      expect(url.searchParams.has('hscope')).toBe(false)
      await page.reload()
      await expect(page.locator('.heatmap-cell').first()).toBeVisible()
      await expect(page).toHaveURL(url.href)
      expect(selected).toHaveLength(4)
      expect(selected.at(-1)).toEqual(keys)
    })
  }

  async function holdAggregates(
    page: Page,
    includeNextMetric = false,
    cumulativeReadings?: number
  ) {
    const pending: { route: FixtureRoute; wholeWindow: boolean }[] = []
    const temporality =
      cumulativeReadings === undefined
        ? { aggregationTemporalityCode: 1, aggregationTemporality: 'Delta' }
        : {
            aggregationTemporalityCode: 2,
            aggregationTemporality: 'Cumulative',
          }
    const histogramMetric: MetricFixture = {
      ...metric,
      metricType: 'Histogram',
      ...temporality,
      timeseries: timeseries.map(series => ({
        ...series,
        datapointCount: cumulativeReadings ?? series.datapointCount,
        datapoints: series.datapoints
          .slice(0, cumulativeReadings ?? 1)
          .map(datapoint => ({
            ...datapoint,
            metricType: 'Histogram',
            ...temporality,
            count: '12',
            sum: 18,
            min: 0,
            max: 4,
            explicitBounds: [1, 2],
            bucketCounts: ['2', '7', '3'],
            quantiles: bucket.quantiles,
          })),
      })),
    }
    const histogramSummary: MetricSummaryFixture = {
      ...summary,
      metricType: 'Histogram',
      ...temporality,
    }
    await routeTelemetry(page, async route => {
      const request = route.request().postDataJSON()
      if (request.method === 'getMetric') {
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id: request.id,
            result: exactMetricFixture(histogramMetric),
          },
        })
        return
      }
      if (request.method === 'getMetricAggregateView') {
        pending.push({ route, wholeWindow: request.params.targetBuckets === 1 })
        return
      }
      const result =
        request.method === 'getMetricView'
          ? {
              ...histogramMetric,
              metricRef: request.params.metricRef,
              timeseries: histogramMetric.timeseries
                .filter(
                  series =>
                    !request.params.seriesRefs ||
                    request.params.seriesRefs.includes(series.seriesRef)
                )
                .map(series =>
                  cumulativeReadings === undefined
                    ? series
                    : {
                        ...series,
                        datapoints:
                          request.params.targetBuckets === 0
                            ? series.datapoints.map(point => ({
                                ...point,
                                quantiles: undefined,
                              }))
                            : series.datapoints.slice(1).map(point => ({
                                ...point,
                                count: '0',
                                sum: 0,
                                bucketCounts: ['0', '0', '0'],
                                quantiles: null,
                              })),
                      }
                ),
            }
          : request.method === 'searchMetricSummaries'
            ? [
                histogramSummary,
                ...(includeNextMetric
                  ? [
                      {
                        ...histogramSummary,
                        metricRef: `${metric.metricRef}-next`,
                        name: 'next.histogram',
                        lastSeen: String(BigInt(endNs) - 1n),
                      },
                    ]
                  : []),
              ]
            : undefined
      if (result === undefined) return route.fallback()
      await route.fulfill({ json: { jsonrpc: '2.0', id: request.id, result } })
    })
    await page.goto(
      `/metrics/${metric.metricRef}?time=all&htab=heatmap&hscope=window`
    )
    await expect.poll(() => pending.length).toBe(2)
    return pending
  }

  async function respond(route: FixtureRoute, value = bucket, fail = false) {
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: route.request().postDataJSON().id,
        ...(fail
          ? { error: { code: -32603, message: 'Aggregate unavailable' } }
          : { result: { aggregate: [value], scalarAggregate: null } }),
      },
    })
  }

  for (const outcome of ['success', 'failure'] as const) {
    test(`a fast detail refresh retains each histogram chart's own data and query scope through aggregate ${outcome}`, async ({
      page,
    }) => {
      await page.setViewportSize({ width: 1920, height: 1100 })
      await page.addInitScript(() =>
        localStorage.setItem('signal-detail:open', 'true')
      )
      const pending = await holdAggregates(page)
      await Promise.all(pending.map(({ route }) => respond(route)))
      const chart = page.locator('#metric-chart-tabpanel')
      const cells = chart.locator('.heatmap-cell')
      await expect(cells).toHaveCount(3)
      const originalCell = await cells.nth(1).elementHandle()
      const nextStart = String(BigInt(startNs) + 3_600_000_000_000n)
      const nextEnd = String(BigInt(endNs) + 3_600_000_000_000n)
      const columns: Record<string, unknown>[] = []
      await routeTelemetry(page, async route => {
        const { id, method, params } = route.request().postDataJSON()
        if (method !== 'getMetricView') return route.fallback()
        if (params.targetBuckets === 1) {
          columns.push(params)
          return route.fallback()
        }
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id,
            result: {
              ...metric,
              metricType: 'Histogram',
              aggregationTemporality: 'Delta',
              aggregationTemporalityCode: 1,
              unit: 's',
              description: 'fresh independent metadata',
              timeseries: timeseries.map(series => ({
                ...series,
                datapoints: [],
              })),
              window: {
                requested: { startNs: null, endNs: null },
                effective: { startNs: nextStart, endNs: nextEnd },
              },
            },
          },
        })
      })
      await page.getByRole('button', { name: 'Refresh', exact: true }).click()
      await expect.poll(() => pending.length).toBe(4)
      await expect(
        page.getByRole('table', { name: 'Metric fields' })
      ).toContainText('fresh independent metadata')
      await expect(cells).toHaveCount(3)
      expect(
        await cells
          .nth(1)
          .evaluate((node, before) => node === before, originalCell)
      ).toBe(true)
      await expect(chart.getByText('value (ms)', { exact: true })).toBeVisible()
      const cellBounds = (await cells.nth(1).boundingBox())!
      await page.mouse.click(
        cellBounds.x + cellBounds.width / 2,
        cellBounds.y + cellBounds.height / 2
      )
      await expect.poll(() => columns.length).toBe(1)
      expect(columns[0]).toMatchObject({
        metricRef: metric.metricRef,
        startTime: startNs,
        endTime: endNs,
      })

      const summaryRequest = pending
        .slice(2)
        .find(request => request.wholeWindow)!
      const heatmapRequest = pending
        .slice(2)
        .find(request => !request.wholeWindow)!
      await respond(summaryRequest.route, {
        ...bucket,
        count: 21,
        bucketCounts: [5, 11, 5],
        timestamp: nextStart,
      })
      await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
      await expect(chart.getByText('value (s)', { exact: true })).toBeVisible()
      await expect(chart.locator('.lc-bars-bar')).toHaveCount(3)
      await page.getByRole('tab', { name: 'Heatmap', exact: true }).click()
      await expect(chart.getByText('value (ms)', { exact: true })).toBeVisible()
      const returnedCell = await cells.nth(1).elementHandle()
      await respond(
        heatmapRequest.route,
        { ...bucket, timestamp: nextStart },
        outcome === 'failure'
      )
      if (outcome === 'failure') {
        await expect(
          page.getByText('Could not load the chart aggregate.')
        ).toBeVisible()
        await expect(
          chart.getByText('value (ms)', { exact: true })
        ).toBeVisible()
        expect(
          await cells
            .nth(1)
            .evaluate((node, before) => node === before, returnedCell)
        ).toBe(true)
      } else {
        await expect(
          chart.getByText('value (s)', { exact: true })
        ).toBeVisible()
      }
      await expect(cells).toHaveCount(3)
      await expect(
        page.getByRole('table', { name: 'Metric fields' })
      ).toContainText('fresh independent metadata')
    })
  }

  test('retains histogram aggregates while pending and clears them on a failed metric replacement', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    const pending = await holdAggregates(page, true)
    await Promise.all(pending.map(({ route }) => respond(route)))
    const bars = page.locator('.heatmap-cell')
    await expect(bars).toHaveCount(3)
    const before = await bars.evaluateAll(elements =>
      elements.map(element => getComputedStyle(element).fill)
    )
    let replacement: FixtureRoute | undefined
    await routeTelemetry(page, route => {
      const request = route.request().postDataJSON()
      if (
        request.method === 'getMetricView' &&
        request.params.metricRef === `${metric.metricRef}-next`
      ) {
        replacement = route
        return
      }
      return route.fallback()
    })
    await page.getByRole('button', { name: /next.histogram/ }).click()
    await expect.poll(() => Boolean(replacement)).toBe(true)
    await expect(bars).toHaveCount(3)
    expect(
      await bars.evaluateAll(elements =>
        elements.map(element => getComputedStyle(element).fill)
      )
    ).toEqual(before)
    await replacement!.fulfill({
      json: {
        jsonrpc: '2.0',
        id: replacement!.request().postDataJSON().id,
        error: { code: -32603, message: 'replacement unavailable' },
      },
    })
    await expect(
      page.getByText('Could not load the selected metric.')
    ).toBeVisible()
    await expect(bars).toHaveCount(0)
    await expect(
      page.getByRole('table', { name: 'Metric fields' })
    ).toHaveCount(0)
  })

  test('histogram and heatmap gutters fit long counts and high-precision bucket labels', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    const pending = await holdAggregates(page)
    const large: AggregateFixture = {
      ...bucket,
      count: 9_000_000_000_000_000,
      sum: 1e20,
      min: 0,
      max: 246_913,
      quantiles: null,
      explicitBounds: [123_456.7890123451, 123_456.7890123452],
      bucketCounts: [
        3_000_000_000_000_000, 3_000_000_000_000_000, 3_000_000_000_000_000,
      ],
    }
    for (const { route } of pending) await respond(route, large)
    for (const tab of ['Heatmap', 'Histogram']) {
      await page.getByRole('tab', { name: tab, exact: true }).click()
      await expectMeasuredAxisGutter(page)
      await page.setViewportSize({ width: 900, height: 1000 })
      await expectMeasuredAxisGutter(page)
      await page.setViewportSize({ width: 1440, height: 1000 })
    }
  })

  test('one count ramp retains exact colours and geometry across seasons and reloads', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1000 })
    await page.emulateMedia({ colorScheme: 'light', reducedMotion: 'reduce' })
    const pending = await holdAggregates(page)
    for (const { route } of pending) await respond(route)
    // Fulfil subsequent navigation/reload requests with the same distribution.
    await routeTelemetry(page, route =>
      route.request().postDataJSON().method === 'getMetricAggregateView'
        ? respond(route)
        : route.fallback()
    )
    await expect(page.locator('html')).toHaveAttribute(
      'data-theme',
      'madoromi-aki-hiru'
    )
    const geometry = () =>
      page
        .locator('.heatmap-cell')
        .evaluateAll(cells =>
          cells.map(cell =>
            ['x', 'y', 'width', 'height'].map(attr => cell.getAttribute(attr))
          )
        )
    await expect(page.locator('.heatmap-cell')).toHaveCount(3)
    await expect(page.locator('.heatmap-cell').first()).toBeVisible()
    const original = await geometry()
    const assertCountInk = async () => {
      // Closing a picker can leave the pointer over a cell's hover highlight.
      await page.mouse.move(0, 0)
      const ramp = countRamp('madoromi-aki-hiru', 4)
      await expect
        .poll(() =>
          page
            .locator('.heatmap-legend__swatch')
            .evaluateAll(dots =>
              dots.map(dot => getComputedStyle(dot).backgroundColor)
            )
        )
        .toEqual(ramp.map(rgb))
      const fills = ramp.map(rgb)
      await expect
        .poll(() =>
          page
            .locator('.heatmap-cell')
            .evaluateAll(cells =>
              cells.map(cell => getComputedStyle(cell).fill).sort()
            )
        )
        .toEqual([fills[0], fills[1], fills[3]].sort())
      expect(await geometry()).toEqual(original)
    }
    await assertCountInk()
    await expect(
      page.getByRole('button', { name: 'Histogram count palette', exact: true })
    ).toHaveCount(0)
    const settingsBtn = page.getByRole('button', { name: 'Settings' })
    await settingsBtn.click()
    const settings = page.getByRole('dialog', { name: 'Settings' })
    await settings.getByRole('tab', { name: 'Appearance' }).click()
    await settings.getByRole('radio', { name: 'Night', exact: true }).click()
    await page.keyboard.press('Escape')
    await expect(page.locator('html')).toHaveAttribute(
      'data-theme',
      'madoromi-aki-yoru'
    )
    await expect
      .poll(() =>
        page
          .locator('.heatmap-legend__swatch')
          .evaluateAll(dots =>
            dots.map(dot => getComputedStyle(dot).backgroundColor)
          )
      )
      .toEqual(countRamp('madoromi-aki-yoru', 4).map(rgb))
    await settingsBtn.click()
    await settings.getByRole('tab', { name: 'Appearance' }).click()
    await settings.getByRole('radio', { name: 'Day', exact: true }).click()
    await expect(page.locator('html')).toHaveAttribute(
      'data-theme',
      'madoromi-aki-hiru'
    )
    await settings.getByRole('button', { name: 'Winter' }).click()
    await assertCountInk()
    await expect(settings).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(settingsBtn).toBeFocused()
    await expect(settings).not.toBeVisible()
    await page.reload()
    await assertCountInk()
    await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
    await expect
      .poll(() =>
        page
          .locator('.lc-bars-bar')
          .evaluateAll(bars => bars.map(bar => getComputedStyle(bar).fill))
      )
      .toEqual(
        [0, 3, 1].map(index => rgb(countRamp('madoromi-aki-hiru', 4)[index]!))
      )
  })

  for (let steps = 1; steps <= 12; steps++) {
    test(`count ink adapts to ${steps} distinct counts without changing bucket order`, async ({
      page,
    }) => {
      await page.addInitScript(() =>
        localStorage.setItem('theme', 'madoromi-aki-hiru')
      )
      const pending = await holdAggregates(page)
      for (const { route } of pending)
        await respond(route, {
          ...bucket,
          count: (steps * (steps + 1)) / 2,
          explicitBounds: Array.from(
            { length: steps - 1 },
            (_, index) => index + 1
          ),
          bucketCounts: Array.from({ length: steps }, (_, index) => index + 1),
        })
      for (const tab of ['Heatmap', 'Histogram']) {
        await page.getByRole('tab', { name: tab, exact: true }).click()
        const legend = page.getByRole('list', {
          name: `${tab} count scale`,
          exact: true,
        })
        await expect(legend.getByRole('listitem')).toHaveText(
          Array.from({ length: steps }, (_, index) => String(index + 1))
        )
        expect(
          await legend
            .locator('.heatmap-legend__swatch')
            .evaluateAll(dots =>
              dots.map(dot => getComputedStyle(dot).backgroundColor)
            )
        ).toEqual(countRamp('madoromi-aki-hiru', steps).map(rgb))
        const marks = page.locator(
          tab === 'Heatmap' ? '.heatmap-cell' : '.lc-bars-bar'
        )
        await expect(marks).toHaveCount(steps)
        const expected = countRamp('madoromi-aki-hiru', steps).map(rgb)
        expect(
          await marks.evaluateAll(marks =>
            marks.map(mark => getComputedStyle(mark).fill)
          )
        ).toEqual(expected)
      }
    })
  }

  for (const [readings, message] of [
    [
      2,
      'No interval observations in this range. Cumulative charts show changes between readings; recorded totals are available in Details.',
    ],
    [
      1,
      'Not enough cumulative readings to calculate interval activity. Recorded totals are available in Details.',
    ],
    [0, 'No bucket data in range'],
  ] as const) {
    test(`cumulative histogram empty state distinguishes ${readings} received readings`, async ({
      page,
    }) => {
      const pending = await holdAggregates(page, false, readings)
      // A received empty result must not restart detail/aggregate fetches each
      // time the 120ms newly-visible-series debounce expires.
      await page.waitForTimeout(400)
      expect(pending).toHaveLength(2)
      for (const { route } of pending) {
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id: route.request().postDataJSON().id,
            result: {
              aggregate:
                readings > 1
                  ? [
                      {
                        ...bucket,
                        count: 0,
                        sum: 0,
                        bucketCounts: [0, 0, 0],
                        quantiles: null,
                        min: undefined,
                        max: undefined,
                      },
                    ]
                  : [],
              scalarAggregate: null,
            },
          },
        })
      }
      for (const tab of ['Heatmap', 'Histogram']) {
        const button = page.getByRole('tab', { name: tab, exact: true })
        await button.click()
        await expect(button).toHaveAttribute('aria-selected', 'true')
        await expect(
          page.locator('#metric-chart-tabpanel').getByRole('status')
        ).toHaveText(message)
        await expect(
          page.locator('.heatmap-cell, .histogram-hover-column')
        ).toHaveCount(0)
      }
      if (readings === 2) {
        const series = page.getByRole('region', {
          name: 'Timeseries',
          exact: true,
        })
        await series.locator('.ts-row').first().click()
        const datapoints = page.getByRole('region', {
          name: 'Selected series datapoints',
        })
        await expect(datapoints.locator('.dp-list__range').first()).toHaveCount(
          0
        )
        const rows = datapoints.locator('tr[data-dp-id]')
        await expect(rows).toHaveCount(2)
        for (const row of await rows.all()) {
          await expect(row.locator('td').nth(1)).toHaveText('12')
          await expect(row.locator('td').nth(2)).toHaveText('18')
        }
      }
    })
  }

  test('empty reduced series load once when newly checked and refresh explicitly', async ({
    page,
  }) => {
    await page.addInitScript(() => {
      localStorage.setItem('metrics:view:storage-version', '1')
      localStorage.setItem(
        'metrics:view:series-layout',
        JSON.stringify({ visibleKeys: ['first'] })
      )
    })
    const requests: { datapointSeriesRefs?: string[] }[] = []
    page.on('request', request => {
      if (!request.url().endsWith('/api/data/getMetricView')) return
      const body = request.postDataJSON()
      requests.push(body)
    })
    const pending = await holdAggregates(page, false, 1)
    for (const { route } of pending) await respond(route)
    await routeTelemetry(page, route =>
      route.request().postDataJSON().method === 'getMetricAggregateView'
        ? respond(route)
        : route.fallback()
    )
    const checkbox = page.getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
    await expect(checkbox).not.toBeChecked()
    await page.waitForTimeout(400)
    expect(requests).toHaveLength(1)
    expect(requests[0]!.datapointSeriesRefs).toEqual(['first'])
    await checkbox.check()
    await expect.poll(() => requests.length).toBe(2)
    expect(requests[1]!.datapointSeriesRefs).toEqual(['first', 'second'])
    await page.waitForTimeout(400)
    expect(requests).toHaveLength(2)
    await checkbox.uncheck()
    await checkbox.check()
    await page.waitForTimeout(400)
    expect(requests).toHaveLength(2)
    await page.getByRole('button', { name: 'Refresh', exact: true }).click()
    await expect.poll(() => requests.length).toBe(3)
    await page.waitForTimeout(400)
    expect(requests).toHaveLength(3)
  })

  test('selected contributions paint behind intersecting heatmap quantiles', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1440, height: 1000 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    const pending = await holdAggregates(page)
    await Promise.all(pending.map(({ route }) => respond(route)))
    const cells = page.locator('.heatmap-cell')
    const quantiles = page.locator('.heatmap-quantile-line')
    await expect(cells).toHaveCount(3)
    await expect(quantiles).toHaveCount(3)
    const cellGeometry = () =>
      cells.evaluateAll(elements =>
        elements.map(element =>
          ['x', 'y', 'width', 'height', 'fill'].map(attr =>
            element.getAttribute(attr)
          )
        )
      )
    const paths = () =>
      quantiles.evaluateAll(elements =>
        elements.map(element => element.getAttribute('d'))
      )
    const originalCells = await cellGeometry()
    const originalPaths = await paths()
    await routeTelemetry(page, async route => {
      const request = route.request().postDataJSON()
      if (request.method !== 'getMetricAggregateView') return route.fallback()
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: {
            aggregate: [bucket],
            scalarAggregate: null,
            contribution: [bucket],
          },
        },
      })
    })
    // Route-selected Details datapoints use the same contribution request as a
    // selection in the Details table, without chart pinning changing the source.
    await page.goto(
      `/metrics/${metric.metricRef}?time=all&htab=heatmap&hscope=window&series=first&dp=first-0`
    )
    const textures = page.locator('.heatmap-contribution-texture')
    await expect(textures).toHaveCount(3)
    await expect(
      page.locator('.heatmap-cell[data-contribution-count]')
    ).toHaveCount(3)
    expect(await cellGeometry()).toEqual(originalCells)
    expect(await paths()).toEqual(originalPaths)
    expect(
      await quantiles.first().evaluate(element => {
        const line = element as SVGPathElement
        const point = line.getPointAtLength(line.getTotalLength() / 2)
        const screenPoint = new DOMPoint(point.x, point.y).matrixTransform(
          line.getScreenCTM()!
        )
        const contributions = document.querySelector('.heatmap-contributions')!
        const overlays = line.closest('.heatmap-quantile-overlays')!
        const intersects = [
          ...contributions.querySelectorAll<SVGPathElement>(
            'g[clip-path] > path:first-child'
          ),
        ].some(fill =>
          fill.isPointInFill(
            screenPoint.matrixTransform(fill.getScreenCTM()!.inverse())
          )
        )
        return {
          intersects,
          sameLayer:
            (contributions.closest('.heatmap-filled-layers') ?? contributions)
              .parentElement === overlays.parentElement,
          contributionsFirst: Boolean(
            contributions.compareDocumentPosition(overlays) &
            Node.DOCUMENT_POSITION_FOLLOWING
          ),
        }
      })
    ).toEqual({ intersects: true, sameLayer: true, contributionsFirst: true })
    const graph = page.getByRole('application', {
      name: 'Histogram heatmap',
      exact: true,
    })
    await graph.focus()
    await graph.press('ArrowRight')
    await expect(page.locator('.chart-keyboard-cursor-cell')).toBeVisible()
    await graph.press('Enter')
    await expect(page.locator('.heatmap-cell[data-selected]')).toHaveCount(1)
    expect(await cellGeometry()).toEqual(originalCells)
    expect(await paths()).toEqual(originalPaths)
  })

  for (const { id: theme } of THEMES) {
    const colour = themeRgb(theme, 'muted')
    test(`rounded axes and chart-surface count legends stay legible in ${theme}`, async ({
      page,
    }) => {
      await page.addInitScript(
        theme => localStorage.setItem('theme', theme),
        theme
      )
      await page.setViewportSize({ width: 1440, height: 1000 })
      await page.emulateMedia({ reducedMotion: 'reduce' })
      const pending = await holdAggregates(page)
      for (const { route } of pending) await respond(route)
      for (const tab of ['Heatmap', 'Histogram']) {
        await page.getByRole('tab', { name: tab, exact: true }).click()
        const header = page.getByRole('region', {
          name: 'Metric chart',
          exact: true,
        })
        const chart = page.locator('#metric-chart-tabpanel')
        const legend = chart.getByRole('list', {
          name: `${tab} count scale`,
          exact: true,
        })
        await expect(legend).toBeVisible()
        await expect(
          legend.locator('.heatmap-legend__swatch').first()
        ).toHaveCSS('width', '8px')
        await expect(
          legend.locator('.heatmap-legend__swatch').first()
        ).toHaveCSS('height', '8px')
        await expect(
          legend.locator('.heatmap-legend__swatch').first()
        ).toHaveCSS('border-top-width', '0px')
        await expect(legend).toHaveCSS('font-size', '14px')
        await expect(legend).toHaveCSS('font-weight', '400')
        await expect(legend.getByRole('listitem')).toHaveText([
          '1\u2009–\u20092',
          '3\u2009–\u20094',
          '5\u2009–\u20096',
          '7',
        ])
        expect(
          await legend
            .locator('.heatmap-legend__swatch')
            .evaluateAll(dots =>
              dots.map(dot => getComputedStyle(dot).backgroundColor)
            )
        ).toEqual(countRamp(theme, 4).map(rgb))
        await expect(
          header.locator('[aria-label="Chart time range"]')
        ).toHaveCount(0)
        await expect(header.locator('.heatmap-legend')).toHaveCount(0)
        const legendBox = (await legend.boundingBox())!
        const headerBox = (await header.boundingBox())!
        const plotBox = (await chart
          .locator('.metric-chart-view__plot-host')
          .boundingBox())!
        expect(legendBox.y).toBeGreaterThan(headerBox.y + headerBox.height)
        expect(legendBox.y + legendBox.height).toBeLessThan(plotBox.y)
        const labels = chart.locator('.lc-axis text')
        expect(await labels.count()).toBeGreaterThan(0)
        for (const label of await labels.all())
          await expect(label).toHaveCSS('font-size', '14px')
        await expectRoundedAxes(page, colour)
      }
      await page.setViewportSize({ width: 900, height: 1000 })
      const chart = page.locator('#metric-chart-tabpanel')
      const entries = chart.locator('.legend-rows')
      await expect(entries).toHaveCSS('flex-direction', 'column')
      await expect
        .poll(() =>
          chart.evaluate(e => {
            const chart = e.getBoundingClientRect()
            return [...e.querySelectorAll('.legend-rows__entry')].every(
              entry => {
                const box = entry.getBoundingClientRect()
                return (
                  box.left >= chart.left &&
                  box.right <= chart.right &&
                  box.bottom <= chart.bottom
                )
              }
            )
          })
        )
        .toBe(true)
      await expectRoundedAxes(page, colour)
    })
  }

  for (const theme of ['madoromi-aki-hiru', 'madoromi-aki-yoru']) {
    test(`zero-count heatmap selection stays visible after focus leaves in ${theme}`, async ({
      page,
    }) => {
      await page.setViewportSize({ width: 1920, height: 1000 })
      await page.addInitScript(
        theme => localStorage.setItem('theme', theme),
        theme
      )
      const pending = await holdAggregates(page)
      for (const { route } of pending)
        await respond(route, { ...bucket, bucketCounts: [4, 0, 2], count: 6 })
      const graph = page.getByRole('application', {
        name: 'Histogram heatmap',
        exact: true,
      })
      await graph.focus()
      await graph.press('ArrowDown')
      await expect(page.locator('.chart-keyboard-readout')).toContainText(
        'Count 0.'
      )
      const cursor = page.locator('.chart-keyboard-cursor-cell')
      const bounds = (await cursor.boundingBox())!
      await graph.press('Enter')
      await expect(page.locator('.heatmap-selected-cell')).toContainText(
        /count\s*0/
      )
      await page.getByRole('button', { name: 'Refresh', exact: true }).focus()
      await page.mouse.move(0, 0)
      await expect(cursor).toHaveCount(0)
      const selected = page.locator('.heatmap-cell[data-selected]')
      await expect(selected).toHaveCount(1)
      await expect(selected).toBeVisible()
      await expect(selected).toHaveCSS('fill', 'rgba(0, 0, 0, 0)')
      await expect(selected).toHaveCSS('stroke', 'none')
      const selectedBounds = (await selected.boundingBox())!
      expect(Math.abs(selectedBounds.x - bounds.x)).toBeLessThanOrEqual(1)
      expect(Math.abs(selectedBounds.y - bounds.y)).toBeLessThanOrEqual(1)
      expect(Math.abs(selectedBounds.width - bounds.width)).toBeLessThanOrEqual(
        2
      )
      expect(
        Math.abs(selectedBounds.height - bounds.height)
      ).toBeLessThanOrEqual(2)
      const track = page.locator(
        '.heatmap-column-tracks .value-bucket-pin-highlight'
      )
      const selectedFrame = page.locator('.heatmap-cell-selected-frame')
      await expect(track).toBeVisible()
      await expect(track).toHaveCSS('fill', themeRgb(theme, 'highlightMedium'))
      await expect(track).toHaveCSS('fill-opacity', '1')
      await expect(selectedFrame).toBeVisible()
      await page.mouse.move(bounds.x + bounds.width - 4, bounds.y + 4)
      await expect(page.locator('.heatmap-hover-cell')).toContainText(
        /count\s*0/
      )
      await expect(selected).toHaveAttribute('data-hovered', 'true')
      await expect(track).toHaveCSS('fill', themeRgb(theme, 'highlightMedium'))
      await expect(selectedFrame).toBeVisible()
      await page.mouse.move(0, 0)
      await expect(selected).not.toHaveAttribute('data-hovered')
      await expect(track).toHaveCSS('fill', themeRgb(theme, 'highlightMedium'))
      await expect(selectedFrame).toBeVisible()
      await page
        .getByRole('button', { name: 'Dismiss pinned bucket description' })
        .click()
      await expect(selected).toHaveCount(0)
      await expect(track).toHaveCount(0)
      await expect(selectedFrame).toHaveCount(0)
    })
  }

  test('pinned heatmap descriptions dismiss by pointer and keyboard and can reopen', async ({
    page,
  }) => {
    const pending = await holdAggregates(page)
    for (const { route } of pending) await respond(route)
    const graph = page.getByRole('application', {
      name: 'Histogram heatmap',
      exact: true,
    })
    const card = page.locator('.metric-heatmap-chart .chart-sticky__card')
    const close = page.getByRole('button', {
      name: 'Dismiss pinned bucket description',
    })
    const url = page.url()
    await graph.focus()
    await graph.press('Enter')
    await expect(card).toBeVisible()
    await expect(card.locator('.heatmap-selected-cell')).toBeVisible()
    await close.click()
    await expect(card).toHaveCount(0)
    await expect(page.locator('.heatmap-cell[data-selected]')).toHaveCount(0)
    await expect(graph).toBeFocused()
    expect(page.url()).toBe(url)
    await graph.press('Enter')
    await expect(card).toBeVisible()
    await close.focus()
    await close.press('Enter')
    await expect(card).toHaveCount(0)
    await expect(graph).toBeFocused()
    expect(page.url()).toBe(url)
  })

  test('resizing Details preserves visible heatmap end labels without overriding a scrolled position', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 2400, height: 1000 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    const pending = await holdAggregates(page)
    const aggregate = Array.from({ length: 100 }, (_, column) => ({
      ...bucket,
      timestamp: String(BigInt(startMs + column * 1000) * 1_000_000n),
    }))
    for (const { route } of pending)
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: route.request().postDataJSON().id,
          result: { aggregate, scalarAggregate: null },
        },
      })
    const viewport = page.locator('.heatmap-scroll')
    const labels = page.locator('.heatmap-quantile-label')
    await expect(labels).toHaveCount(3)
    await expect
      .poll(() => viewport.evaluate(e => e.scrollWidth - e.clientWidth))
      .toBe(0)
    const url = page.url()
    const resize = page
      .getByRole('separator', { name: 'Resize the panels', exact: true })
      .last()
    const handle = (await resize.boundingBox())!
    await page.mouse.move(
      handle.x + handle.width / 2,
      handle.y + handle.height / 2
    )
    await page.mouse.down()
    await page.mouse.move(handle.x - 700, handle.y + handle.height / 2, {
      steps: 20,
    })
    await page.mouse.up()
    await expect
      .poll(() => viewport.evaluate(e => e.scrollLeft))
      .toBeGreaterThan(100)
    await expect
      .poll(() =>
        viewport.evaluate(e => e.scrollWidth - e.clientWidth - e.scrollLeft)
      )
      .toBeLessThanOrEqual(1)
    const bounds = (await viewport.boundingBox())!
    for (const label of await labels.all()) {
      const box = (await label.boundingBox())!
      expect(box.x + box.width).toBeLessThanOrEqual(bounds.x + bounds.width)
    }
    await expect(viewport).toHaveClass(/chart-scroll-discoverable/)
    await viewport.evaluate(e => {
      e.scrollLeft = 30
    })
    await expect.poll(() => viewport.evaluate(e => e.scrollLeft)).toBe(30)
    await page.setViewportSize({ width: 1800, height: 1000 })
    await expect
      .poll(() => viewport.evaluate(e => e.clientWidth))
      .toBeLessThan(bounds.width)
    expect(await viewport.evaluate(e => e.scrollLeft)).toBe(30)
    expect(page.url()).toBe(url)
    await expect(page.locator('.heatmap-cell')).toHaveCount(300)
  })

  test('heatmaps layer higher counts over lower counts with directional rounding at every density', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 2400, height: 1000 })
    const pending = await holdAggregates(page)
    const joins = [10, 20, 30, 50]
    // The 296-count cell at 2026-10-07 10:22 PDT and its lower-count neighbours,
    // clockwise from the top left. Rotate the same junction through all corners.
    const joinCounts = [260, 296, 254, 236]
    const counts = [1, 28, 55, 82, 109, 136, 163, 190, 217, 244, 271, 298]
    const aggregate = Array.from({ length: 81 }, (_, column) => ({
      ...bucket,
      timestamp: String(BigInt(startMs + column * 1000) * 1_000_000n),
      explicitBounds: [1, 2, 3, 4],
      bucketCounts: Array.from({ length: 5 }, (_, row) => {
        if (column === 70 || (column === 40 && row === 2)) return 0
        const rotation = joins.findIndex(
          start => column === start || column === start + 1
        )
        if (rotation >= 0 && (row === 1 || row === 2)) {
          const quadrant =
            column === joins[rotation] ? (row === 2 ? 0 : 3) : row === 2 ? 1 : 2
          return joinCounts[(quadrant + rotation) % 4]!
        }
        return counts[(column + row) % counts.length]!
      }),
    }))
    for (const { route } of pending)
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: route.request().postDataJSON().id,
          result: { aggregate, scalarAggregate: null },
        },
      })
    const group = page.locator('.heatmap-blobs')
    await expect(page.locator('.heatmap-cell')).toHaveCount(399)
    const cells = () =>
      page.locator('.heatmap-cell').evaluateAll(elements =>
        elements
          .map(element => {
            const rect = element as SVGRectElement
            return {
              column: Math.round(
                rect.x.baseVal.value / rect.width.baseVal.value
              ),
              row: Math.round(rect.y.baseVal.value / rect.height.baseVal.value),
              fill: getComputedStyle(rect).fill,
            }
          })
          .sort((a, b) => a.column - b.column || a.row - b.row)
      )
    const originalCells = await cells()
    for (const width of [1200, 2400]) {
      await page.setViewportSize({ width, height: 1000 })
      expect(await cells()).toEqual(originalCells)
      await expect(page.locator('.heatmap-count-layer')).toHaveCount(12)
      const contours = page.locator('.heatmap-contour')
      for (const contour of await contours.all())
        await expect(contour).toHaveAttribute('d', /Q/)
      const perimeter = page
        .locator('.heatmap-blobs > defs clipPath path')
        .first()
      expect(
        await perimeter.evaluate(
          element => (element.getAttribute('d')!.match(/M/g) ?? []).length
        )
      ).toBe(3)
      const joinsPaintCorrectly = await group.evaluate((element, joins) => {
        const cells = [
          ...element.querySelectorAll<SVGRectElement>('.heatmap-cell'),
        ]
        const pitch = cells[0]!.width.baseVal.value
        const height = cells[0]!.height.baseVal.value
        const radius = Math.min(2, pitch / 2, height / 2)
        const layers = [
          ...element.querySelectorAll<SVGPathElement>('.heatmap-contour'),
        ].reverse()
        const colourAt = (x: number, y: number) => {
          const top = layers.find(layer =>
            layer.isPointInFill(new DOMPoint(x, y))
          )
          return top ? getComputedStyle(top).fill : null
        }
        const cellColour = (column: number, row: number) =>
          getComputedStyle(
            cells.find(
              cell =>
                Math.round(cell.x.baseVal.value / pitch) === column &&
                Math.round(cell.y.baseVal.value / height) === row
            )!
          ).fill
        return joins
          .map((column, rotation) => {
            const vertex = { x: (column + 1) * pitch, y: 3 * height }
            const middleQuadrant = (4 - rotation) % 4
            const quadrantOffsets = [
              [-1, -1],
              [1, -1],
              [1, 1],
              [-1, 1],
            ] as const
            const [mx, my] = quadrantOffsets[middleQuadrant]!
            const middle = cellColour(column + (mx > 0 ? 1 : 0), my > 0 ? 3 : 2)
            return quadrantOffsets.every(
              ([dx, dy]) =>
                colourAt(
                  vertex.x + (dx * radius) / 8,
                  vertex.y + (dy * radius) / 8
                ) === middle &&
                colourAt(
                  vertex.x + dx * radius * 0.8,
                  vertex.y + dy * radius * 0.8
                ) === cellColour(column + (dx > 0 ? 1 : 0), dy > 0 ? 3 : 2)
            )
          })
          .concat([
            colourAt(40.5 * pitch, 2.5 * height) === null,
            colourAt(70.5 * pitch, 2.5 * height) === null,
          ])
      }, joins)
      expect(joinsPaintCorrectly).toEqual([true, true, true, true, true, true])
      expect(
        await group
          .locator('path, rect')
          .evaluateAll(elements =>
            elements.every(
              element => getComputedStyle(element).stroke === 'none'
            )
          )
      ).toBe(true)
      await expect(page.locator('.heatmap-cell').first()).toHaveCSS(
        'fill-opacity',
        '1'
      )
      await expect(page.locator('.metric-dot-grid')).toHaveCount(0)
    }
  })

  test('count legends keep at most six aligned columns as available width changes', async ({
    page,
  }) => {
    await page.setViewportSize({ width: 2400, height: 1000 })
    const pending = await holdAggregates(page)
    for (const { route } of pending)
      await respond(route, {
        ...bucket,
        count: 78,
        explicitBounds: Array.from({ length: 11 }, (_, index) => index + 1),
        bucketCounts: Array.from({ length: 12 }, (_, index) => index + 1),
      })
    for (const tab of ['Heatmap', 'Histogram']) {
      await page.getByRole('tab', { name: tab, exact: true }).click()
      const legend = page.getByRole('list', {
        name: `${tab} count scale`,
        exact: true,
      })
      await expect(legend.getByRole('listitem')).toHaveCount(12)
      const labels = await legend.getByRole('listitem').allTextContents()
      const dimensions = await legend.evaluate(element => ({
        widths: [...element.querySelectorAll('.legend-rows__entry')].map(
          entry => entry.getBoundingClientRect().width
        ),
        gap: Number.parseFloat(getComputedStyle(element).columnGap),
      }))
      for (const [count, expected] of [
        [12, [6, 6]],
        [9, [6, 6]],
        [6, [6, 6]],
        [5, [5, 5, 2]],
        [3, [3, 3, 3, 3]],
        [12, [6, 6]],
      ] as const) {
        const available = Math.ceil(
          count * Math.max(...dimensions.widths) + (count - 1) * dimensions.gap
        )
        await legend.evaluate((element, width) => {
          element.style.maxWidth = `${width}px`
        }, available)
        await expect
          .poll(() =>
            legend
              .locator('.legend-rows__row')
              .evaluateAll(rows =>
                rows.map(
                  row => row.querySelectorAll('.legend-rows__entry').length
                )
              )
          )
          .toEqual(expected)
        await expect
          .poll(() =>
            legend.evaluate(element => {
              const bounds = element.getBoundingClientRect()
              return [...element.querySelectorAll('.legend-rows__entry')].every(
                entry =>
                  entry.getBoundingClientRect().right <= bounds.right + 0.5
              )
            })
          )
          .toBe(true)
        expect(await legend.getByRole('listitem').allTextContents()).toEqual(
          labels
        )
        const dotColumns = await legend
          .locator('.legend-rows__row')
          .evaluateAll(rows =>
            rows.map(row =>
              [...row.querySelectorAll('.heatmap-legend__swatch')].map(
                dot => dot.getBoundingClientRect().left
              )
            )
          )
        for (const row of dotColumns.slice(1))
          for (const [column, x] of row.entries())
            expect(x).toBeCloseTo(dotColumns[0]![column]!, 1)
      }
      await legend.evaluate(element =>
        element.style.removeProperty('max-width')
      )
    }
  })

  for (const navigation of ['list', 'footer']) {
    test(`initial load and ${navigation} navigation fetch aggregates without advancing the debounce clock`, async ({
      page,
    }) => {
      const now = new Date('2026-10-18T12:00:00Z')
      await page.clock.install({ time: now })
      await page.clock.pauseAt(now)
      const pending = await holdAggregates(page, true)
      if (navigation === 'list') {
        await page
          .getByRole('button', { name: /next\.histogram/ })
          .click({ force: true })
      } else {
        await page
          .getByRole('button', { name: 'Next metric', exact: true })
          .click({ force: true })
      }
      await expect.poll(() => pending.length).toBe(4)
      for (const { route } of pending.slice(2)) {
        expect(route.request().postDataJSON().params.metricRef).toBe(
          `${metric.metricRef}-next`
        )
      }
    })
  }

  test('pointer checkbox changes start each replacement immediately', async ({
    page,
  }) => {
    const now = new Date('2026-10-18T12:00:00Z')
    await page.clock.install({ time: now })
    await page.clock.pauseAt(now)
    const pending = await holdAggregates(page)
    const checkbox = page.getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
    await expect(checkbox).toBeAttached()
    // Allow deferred panel measurements to place the checkbox before clicking.
    await page.clock.runFor(32)
    await expect(checkbox).toBeVisible()
    await checkbox.uncheck({ force: true })
    await expect.poll(() => pending.length).toBe(4)
    for (const { route } of pending.slice(2)) {
      expect(route.request().postDataJSON().params.seriesRefs).toEqual([
        'first',
      ])
    }
    await checkbox.check({ force: true })
    await expect.poll(() => pending.length).toBe(6)
    for (const { route } of pending.slice(4)) {
      expect(route.request().postDataJSON().params.seriesRefs).toEqual([
        'first',
        'second',
      ])
    }
  })

  for (const fail of [false, true]) {
    test(`heatmap renders before the window summary ${fail ? 'fails' : 'arrives'}`, async ({
      page,
    }) => {
      const pending = await holdAggregates(page)
      await respond(pending.find(request => !request.wholeWindow)!.route)
      await expect(page.locator('.heatmap-cell')).toHaveCount(3)
      await expect(page.locator('.heatmap-cell').first()).toBeVisible()
      const paths = await page
        .locator('.heatmap-blobs > defs clipPath path')
        .evaluateAll(elements => elements.map(el => el.getAttribute('d')))
      await respond(
        pending.find(request => request.wholeWindow)!.route,
        bucket,
        fail
      )
      await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
      if (fail)
        await expect(
          page.getByText('Could not load the histogram aggregate.', {
            exact: true,
          })
        ).toBeVisible()
      else await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
      await page.getByRole('tab', { name: 'Heatmap', exact: true }).click()
      await expect(page.locator('.heatmap-cell')).toHaveCount(3)
      expect(
        await page
          .locator('.heatmap-blobs > defs clipPath path')
          .evaluateAll(elements => elements.map(el => el.getAttribute('d')))
      ).toEqual(paths)
    })
  }

  test('window summary renders while time buckets are pending', async ({
    page,
  }) => {
    const pending = await holdAggregates(page)
    await respond(pending.find(request => request.wholeWindow)!.route)
    await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
    await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
    await respond(
      pending.find(request => !request.wholeWindow)!.route,
      bucket,
      true
    )
    await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
  })

  test('pending and failed selection aggregates retain both charts without claiming empty data', async ({
    page,
  }) => {
    const pending = await holdAggregates(page)
    await expect(
      page.getByText('No bucket data in range', { exact: true })
    ).toHaveCount(0)
    await expect(page.getByText('Loading chart aggregate…')).toBeVisible()
    for (const { route } of pending) await respond(route)
    await expect(page.locator('.heatmap-cell')).toHaveCount(3)
    await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
    await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
    const canvas = await page.locator('.lc-bars-bar').first().elementHandle()
    await page
      .getByRole('checkbox', {
        name: 'Show route: /second in chart',
        exact: true,
      })
      .uncheck()
    await expect.poll(() => pending.length).toBe(4)
    await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
    await expect(page.getByText('Loading chart aggregate…')).toBeVisible()
    expect(await canvas!.evaluate(node => node.isConnected)).toBe(true)
    for (const { route } of pending.slice(2)) await respond(route, bucket, true)
    await expect(
      page.getByText('Could not load the histogram aggregate.')
    ).toBeVisible()
    await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
    expect(await canvas!.evaluate(node => node.isConnected)).toBe(true)
    await page.getByRole('tab', { name: 'Heatmap', exact: true }).click()
    await expect(page.locator('.heatmap-cell')).toHaveCount(3)
    await expect(
      page.getByText('Could not load the chart aggregate.')
    ).toBeVisible()
    await expect(
      page.getByText('No bucket data in range', { exact: true })
    ).toHaveCount(0)
  })

  for (const fail of [false, true]) {
    test(`late aggregate ${fail ? 'errors' : 'results'} cannot replace a newer checked selection`, async ({
      page,
    }) => {
      const pending = await holdAggregates(page)
      const cancelled = Promise.all(
        pending.map(({ route }) =>
          page.waitForEvent('requestfailed', {
            predicate: request => request === route.originalRequest(),
          })
        )
      )
      await page
        .getByRole('checkbox', {
          name: 'Show route: /second in chart',
          exact: true,
        })
        .uncheck()
      await expect.poll(() => pending.length).toBe(4)
      for (const request of pending.slice(2)) await respond(request.route)
      await expect(page.locator('.heatmap-cell')).toHaveCount(3)
      for (const request of pending.slice(0, 2)) {
        await respond(
          request.route,
          { ...bucket, explicitBounds: [2], bucketCounts: [4, 8] },
          fail
        )
      }
      for (const request of await cancelled)
        expect(request.failure()?.errorText).toContain('ABORTED')
      await page.evaluate(
        () =>
          new Promise(resolve =>
            requestAnimationFrame(() => requestAnimationFrame(resolve))
          )
      )
      await expect(page.locator('.heatmap-cell')).toHaveCount(3)
      await page.getByRole('tab', { name: 'Histogram', exact: true }).click()
      await expect(page.locator('.lc-bars-bar')).toHaveCount(3)
    })
  }
})

async function setupHistogramHighlightPage(
  page: Page,
  metricType: 'Histogram' | 'ExponentialHistogram',
  theme: ThemeName
) {
  const datapoints: PointFixture[] = [0, 1].map(index => {
    const common = {
      id: `hist-${index}`,
      timestamp: String(BigInt(startMs + index * 1000) * 1_000_000n),
      timestampMs: startMs + index * 1000,
      startTime: startNs,
      flags: 0,
      exemplars: [],
      count: '12',
      sum: 18,
      min: 0,
      max: 4,
      quantiles: { '0.5': 100, '0.95': 200, '0.99': 300 },
      aggregationTemporalityCode: 1,
      aggregationTemporality: 'Delta',
    }
    return metricType === 'Histogram'
      ? {
          ...common,
          metricType,
          explicitBounds: [1, 2],
          bucketCounts: ['2', '7', '3'],
        }
      : {
          ...common,
          metricType,
          scale: 0,
          zeroCount: '2',
          zeroThreshold: 0.1,
          positiveBucketOffset: 0,
          positiveBucketCounts: ['7', '3'],
          negativeBucketOffset: 0,
          negativeBucketCounts: [],
        }
  })
  const aggregate: AggregateFixture[] = datapoints.map(point => ({
    timestamp: point.timestamp,
    startTime: startNs,
    count: 12,
    sum: 18,
    min: 0,
    max: 4,
    quantiles: { '0.5': 1.5, '0.95': 1.9, '0.99': 2 },
    ...(point.metricType === 'Histogram'
      ? { explicitBounds: [1, 2], bucketCounts: [2, 7, 3] }
      : {
          scale: 0,
          zeroCount: 2,
          zeroThreshold: 0.1,
          positiveBucketOffset: 0,
          positiveBucketCounts: [7, 3],
          negativeBucketOffset: 0,
          negativeBucketCounts: [],
        }),
  }))
  const histogramMetric: MetricFixture = {
    ...metric,
    metricType,
    aggregationTemporalityCode: 1,
    aggregationTemporality: 'Delta',
    datapointCount: 2,
    timeseries: [{ ...timeseries[0]!, datapoints, datapointCount: 2 }],
  }
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method === 'getMetric') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: exactMetricFixture(histogramMetric),
        },
      })
      return
    }
    const result =
      request.method === 'getMetricView'
        ? histogramMetric
        : request.method === 'getMetricAggregateView'
          ? { aggregate, scalarAggregate: null }
          : request.method === 'searchMetricSummaries'
            ? [
                {
                  ...summary,
                  metricType,
                  aggregationTemporalityCode: 1,
                  aggregationTemporality: 'Delta',
                  seriesCount: 1,
                  seriesCardinality: 1,
                  dataPointCount: 2,
                },
              ]
            : undefined
    if (result === undefined) return route.fallback()
    await route.fulfill({
      json: { jsonrpc: '2.0', id: request.id, result },
    })
  })
  await page.addInitScript(theme => localStorage.setItem('theme', theme), theme)
  await page.setViewportSize({ width: 1440, height: 1200 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
}

for (const { id: theme } of THEMES) {
  const hoverColour = themeRgb(theme, 'highlightLow')
  const selectedColour = themeRgb(theme, 'highlightMedium')
  const subtleColour = themeRgb(theme, 'subtle')
  const textColour = themeRgb(theme, 'text')
  const canvasColour = themeRgb(theme, 'canvas')
  const hoverOpacity = theme.endsWith('-hiru') ? '0.68' : '0.65'
  for (const metricType of ['Histogram', 'ExponentialHistogram'] as const) {
    test(`${metricType} graph highlights use rounded neutral interaction roles in ${theme}`, async ({
      page,
    }) => {
      await setupHistogramHighlightPage(page, metricType, theme)

      for (const [
        tab,
        markSelector,
        hoverSelector,
        selectionSelector,
        keyboardSelector,
        chartLabel,
      ] of [
        [
          'histogram',
          '.lc-bars-bar',
          '.histogram-hover-column',
          '.value-bucket-pin-highlight',
          '.chart-keyboard-cursor-band',
          'Histogram distribution chart',
        ],
        [
          'heatmap',
          '.heatmap-cell',
          '.heatmap-cell[data-hovered]',
          '.heatmap-column-tracks .value-bucket-pin-highlight',
          '.chart-keyboard-cursor-cell',
          'Histogram heatmap',
        ],
      ]) {
        await page.goto(
          `/metrics/${metric.metricRef}?htab=${tab}&hscope=window`
        )
        const mark = page.locator(markSelector).first()
        await expect(mark).toBeVisible()
        await expect(
          page.locator('.pane-header .chart-stat-overlays-toggle')
        ).toHaveCount(1)
        await expect(
          page.locator('.metric-chart-view .chart-stat-overlays-toggle')
        ).toHaveCount(0)
        if (tab === 'heatmap') {
          const layers = page.locator('.heatmap-count-layer')
          await expect(layers).toHaveCount(3)
          for (const layer of await layers.all()) {
            await expect(layer.locator('.heatmap-cell')).toHaveCount(2)
            await expect(layer.locator('.heatmap-cell').first()).toHaveCSS(
              'fill-opacity',
              '1'
            )
            const clipped = await layer.evaluate(element => {
              const id = element.getAttribute('clip-path')!.slice(5, -1)
              return (
                document
                  .getElementById(id)
                  ?.querySelector('path')
                  ?.getAttribute('d') ?? ''
              )
            })
            expect(clipped).toContain('Q')
            expect(clipped.match(/M/g)).toHaveLength(1)
          }
          const legend = page.getByRole('list', { name: 'Heatmap count scale' })
          await expect(legend).toBeVisible()
          const legendBox = (await page
            .locator('.heatmap-legend')
            .boundingBox())!
          const chartBox = (await page
            .locator('.metric-heatmap-chart')
            .boundingBox())!
          expect(legendBox.y + legendBox.height).toBeLessThanOrEqual(chartBox.y)
          const titleColour = await page
            .locator('.pane-header__title')
            .first()
            .evaluate(title => getComputedStyle(title).color)
          await expect(legend).toHaveCSS('color', titleColour)
          await expect(
            legend.locator('.heatmap-legend__swatch').first()
          ).toHaveCSS('width', '8px')
          expect(await legend.innerText()).not.toMatch(/[()[\]]/)
        }
        const dataFill = await mark.evaluate(
          element => getComputedStyle(element).fill
        )
        const ramp = countRamp(theme, 4)
        const fills = ramp.map(rgb)
        expect(dataFill).toBe(fills[0])
        const marks = page.locator(markSelector)
        await expect(marks).toHaveCount(tab === 'heatmap' ? 6 : 3)
        const expectedFills = [fills[0], fills[3], fills[1]]
        expect(
          await marks.evaluateAll(elements =>
            elements.map(element => getComputedStyle(element).fill).sort()
          )
        ).toEqual(
          (tab === 'heatmap'
            ? [...expectedFills, ...expectedFills]
            : expectedFills
          ).sort()
        )
        const box = (await mark.boundingBox())!
        await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
        const hover = page.locator(hoverSelector)
        await expect(hover).toBeVisible()
        if (tab === 'heatmap') {
          await expect(mark).toHaveAttribute('data-hovered', 'true')
          await expect(mark).toHaveCSS('fill-opacity', '1')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(hover).toHaveCount(1)
          const hoverColumn = page.locator(
            '.heatmap-column-tracks .histogram-hover-column'
          )
          await expect(hoverColumn).toHaveCSS('fill', hoverColour)
          await expect(hoverColumn).toHaveCSS('fill-opacity', hoverOpacity)
          await expect(hoverColumn).toHaveCSS('rx', '8px')
          const hoverFrame = page.locator('.heatmap-cell-hover-frame')
          await expect(hoverFrame).toBeVisible()
          const hoverFrameBox = (await hoverFrame.boundingBox())!
          expect(Math.abs(hoverFrameBox.x - box.x)).toBeLessThanOrEqual(2)
          expect(Math.abs(hoverFrameBox.y - box.y)).toBeLessThanOrEqual(2)
          await expect(page.locator('.heatmap-selection')).toHaveCount(0)
        } else {
          await expect(hover).toHaveCSS('fill', hoverColour)
          await expect(hover).toHaveCSS('fill-opacity', hoverOpacity)
          await expect(hover).toHaveCSS('stroke', 'none')
          await expect(hover).toHaveCSS('rx', '8px')
          await expect(hover).toHaveCSS('pointer-events', 'none')
        }
        await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2)
        const selection = page.locator(selectionSelector)
        await expect(selection).toBeVisible()
        if (tab === 'heatmap') {
          await expect(mark).toHaveAttribute('data-selected', 'true')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(selection).toHaveCount(1)
          await expect(selection).toHaveCSS('fill', selectedColour)
          await expect(selection).toHaveCSS('fill-opacity', '1')
          await expect(selection).toHaveCSS('rx', '8px')
          const selectedFrame = page.locator('.heatmap-cell-selected-frame')
          await expect(selectedFrame).toBeVisible()
          await expect(
            selectedFrame.locator('.heatmap-cell-selected-frame__inner')
          ).toHaveCSS('stroke', canvasColour)
          await expect(
            selectedFrame.locator('.heatmap-cell-selected-frame__outer')
          ).toHaveCSS('stroke', textColour)
          // Data cell colours stay unwashed when hovered over a pinned column.
          await page.mouse.move(box.x + box.width / 2, box.y + 8)
          await expect(mark).toHaveAttribute('data-hovered', 'true')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(selection).toHaveCSS('fill', selectedColour)
          await page.mouse.move(0, 0)
          await expect(mark).not.toHaveAttribute('data-hovered')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(selection).toHaveCSS('fill', selectedColour)
          const card = page.locator('.metric-heatmap-chart .chart-sticky__card')
          await expect(card).toBeVisible()
          const cellDetails = card.locator('.heatmap-selected-cell')
          await expect(cellDetails.locator('dd').nth(1)).toHaveText('2')
          await expect(
            card.locator('.chart-selection-legend__value').first()
          ).toHaveText('12')
          await expect
            .poll(async () => {
              const cardBox = (await card.boundingBox())!
              return Math.abs(
                cardBox.y + cardBox.height / 2 - (box.y + box.height / 2)
              )
            })
            .toBeLessThan(1)
          await expect
            .poll(async () => {
              const cardBox = (await card.boundingBox())!
              const columnBox = (await selection.boundingBox())!
              const plot = await page
                .locator('.heatmap-cell')
                .evaluateAll(cells => {
                  const boxes = cells.map(cell => cell.getBoundingClientRect())
                  return {
                    left: Math.min(...boxes.map(box => box.left)),
                    right: Math.max(...boxes.map(box => box.right)),
                  }
                })
              const rightGap = cardBox.x - (columnBox.x + columnBox.width)
              const leftGap = columnBox.x - (cardBox.x + cardBox.width)
              const roomBeside =
                plot.right - columnBox.x - columnBox.width >=
                  cardBox.width + 12 ||
                columnBox.x - plot.left >= cardBox.width + 12
              if (roomBeside)
                return (
                  Math.min(Math.abs(rightGap - 12), Math.abs(leftGap - 12)) < 1
                )
              // At 14px working text the readout can exceed the data plot.
              // Keep it inside the chart viewport in that case, as specified by
              // the heatmap-card-position narrow-pane regression.
              const viewport = (await page
                .locator('.metric-heatmap-chart .chart-sticky')
                .boundingBox())!
              const fitsPlot = cardBox.width <= plot.right - plot.left
              return (
                cardBox.x >= (fitsPlot ? plot.left : viewport.x + 8) - 1 &&
                cardBox.x + cardBox.width <=
                  (fitsPlot ? plot.right : viewport.x + viewport.width - 8) +
                    1 &&
                rightGap <= 0 &&
                leftGap <= 0
              )
            })
            .toBe(true)
          // A different row in the same column updates the picked cell,
          // rather than toggling the column pin off.
          const x = await mark.getAttribute('x')
          const y = Number(await mark.getAttribute('y'))
          const height = Number(await mark.getAttribute('height'))
          const nextCell = page.locator(
            `.heatmap-cell[x="${x}"][y="${y - height}"]`
          )
          const nextBox = (await nextCell.boundingBox())!
          await page.mouse.click(
            nextBox.x + nextBox.width / 2,
            nextBox.y + nextBox.height / 2
          )
          await expect(selection).toBeVisible()
          await expect(selection).toHaveCount(1)
          await expect(mark).not.toHaveAttribute('data-selected')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(cellDetails.locator('dd').nth(1)).toHaveText('7')
          await expect
            .poll(async () => {
              const cardBox = (await card.boundingBox())!
              return Math.abs(
                cardBox.y +
                  cardBox.height / 2 -
                  (nextBox.y + nextBox.height / 2)
              )
            })
            .toBeLessThan(1)
        } else {
          await expect(selection).toHaveCSS('fill', selectedColour)
          await expect(selection).toHaveCSS('stroke', 'none')
          await expect(selection).toHaveCSS('fill-opacity', '1')
          await expect(selection).toHaveCSS('rx', '8px')
          await expect(selection).toHaveCSS('pointer-events', 'none')
          await expect(mark).toHaveCSS('fill', dataFill)
        }
        const keyboard = page.getByRole('application', {
          name: chartLabel,
          exact: true,
        })
        await keyboard.focus()
        await keyboard.press('ArrowRight')
        if (tab === 'heatmap') {
          await expect(page.locator(keyboardSelector)).toHaveCSS(
            'stroke',
            textColour
          )
          await expect(page.locator(keyboardSelector)).toHaveCSS('rx', '2px')
          await expect(page.locator(keyboardSelector)).toHaveCSS(
            'stroke-dasharray',
            '3px, 2px'
          )
        } else {
          const cursorBand = page.locator(keyboardSelector)
          await expect(cursorBand).toHaveCSS('pointer-events', 'none')
          await expect(
            cursorBand.locator('.chart-keyboard-cursor-guide')
          ).toHaveCSS('stroke', subtleColour)
          await expect(
            cursorBand.locator('.chart-keyboard-cursor-caret')
          ).toHaveCSS('fill', textColour)
        }
        if (tab === 'heatmap') {
          await keyboard.press('Control+Home')
          await keyboard.press('Enter')
          await expect(
            page.locator('.heatmap-selected-cell dd').nth(1)
          ).toHaveText('3')
        }
        await keyboard.press('Escape')
        await expect(selection).toHaveCount(0)
        if (tab === 'heatmap') {
          await page.mouse.move(0, 0)
          await expect(mark).not.toHaveAttribute('data-hovered')
          await expect(mark).not.toHaveAttribute('data-selected')
          await expect(mark).toHaveCSS('fill', dataFill)
          await expect(mark).toHaveCSS('fill-opacity', '1')
        } else {
          await page.mouse.move(0, 0)
          await keyboard.evaluate(element => (element as HTMLElement).blur())
          await expect(mark).toHaveCSS('fill', dataFill)
        }
        const quantileLines = page.locator(
          tab === 'heatmap' ? '.heatmap-quantile-line' : '.quantile-line'
        )
        const quantileColours = [
          'shin-ryoku:6',
          'daikokuten:2',
          'benzaiten:2',
        ].map(id => rgb(graphSwatch(id)!.color))
        await expect(quantileLines).toHaveCount(3)
        for (const [index, line] of (await quantileLines.all()).entries()) {
          await expect(line).toHaveCSS('stroke', quantileColours[index]!)
          await expect(line).toHaveCSS('stroke-width', '2px')
          await expect(line).toHaveCSS('opacity', '0.35')
          await expect(line).toHaveCSS('pointer-events', 'none')
        }
        expect(
          await quantileLines.evaluateAll(lines =>
            lines.map(line => getComputedStyle(line).strokeDasharray)
          )
        ).toEqual(['6px, 4px', '6px, 4px', '6px, 4px'])
        if (tab === 'heatmap') {
          const overlays = page.locator('.heatmap-quantile-line')
          await expect(overlays).toHaveCount(3)
          const channels = page.locator('.heatmap-quantile-channel')
          await expect(channels).toHaveCount(3)
          expect(
            await channels.evaluateAll(paths =>
              paths.map(path => path.getAttribute('d'))
            )
          ).toEqual(
            await overlays.evaluateAll(paths =>
              paths.map(path => path.getAttribute('d'))
            )
          )
          for (const channel of await channels.all()) {
            await expect(channel).toHaveCSS('stroke-width', '4px')
          }
          await expect(page.locator('.heatmap-blobs')).toHaveAttribute(
            'mask',
            /^url\(#.+\)$/
          )
          for (const line of await overlays.all()) {
            await expect(line).toHaveCSS('fill', 'none')
            await expect(line).toHaveCSS('pointer-events', 'none')
            // Each estimate stays inside its original populated bucket's
            // geometry; visual channels do not change the data coordinates.
            expect(
              await line.evaluate(element => {
                const path = element as SVGPathElement
                const point = path.getPointAtLength(path.getTotalLength() / 4)
                const screen = new DOMPoint(point.x, point.y).matrixTransform(
                  path.getScreenCTM()!
                )
                return [...document.querySelectorAll('.heatmap-cell')].some(
                  cell => {
                    const box = cell.getBoundingClientRect()
                    return (
                      screen.x >= box.left - 0.5 &&
                      screen.x <= box.right + 0.5 &&
                      screen.y >= box.top - 0.5 &&
                      screen.y <= box.bottom + 0.5
                    )
                  }
                )
              })
            ).toBe(true)
          }
          await expect(
            page.getByRole('tab', { name: 'Quantiles', exact: true })
          ).toHaveCount(0)
        }
        const countLegend = page.getByRole('list', {
          name:
            tab === 'histogram'
              ? 'Histogram count scale'
              : 'Heatmap count scale',
          exact: true,
        })
        await expect(countLegend).toBeVisible()
        const quantileLabels = page.locator(
          tab === 'heatmap' ? '.heatmap-quantile-label' : '.series-stat-tooltip'
        )
        await expect(quantileLabels).toHaveCount(3)
        const emphasis = page.getByRole('button', {
          name: 'Emphasize p95 overlay',
          exact: true,
        })
        const urlBeforeEmphasis = page.url()
        await expect(quantileLines).toHaveCount(3)
        const geometry = await quantileLines.evaluateAll(lines =>
          lines.map(line =>
            ['d', 'x1', 'x2', 'y1', 'y2'].map(attr => line.getAttribute(attr))
          )
        )
        await emphasis.click()
        await expect(emphasis).toHaveAttribute('aria-pressed', 'true')
        await expect(quantileLines.nth(1)).toHaveCSS('stroke-width', '4px')
        await expect(quantileLines.nth(1)).toHaveCSS('opacity', '0.95')
        await expect(quantileLines.first()).toHaveCSS('stroke-width', '2px')
        await expect(page.locator('.quantile-line-backing').nth(1)).toHaveCSS(
          'stroke-width',
          '8px'
        )
        if (tab === 'heatmap')
          await expect(
            page.locator('.heatmap-quantile-channel').nth(1)
          ).toHaveCSS('stroke-width', '8px')
        await expect(page).toHaveURL(urlBeforeEmphasis)
        expect(
          await quantileLines.evaluateAll(lines =>
            lines.map(line =>
              ['d', 'x1', 'x2', 'y1', 'y2'].map(attr => line.getAttribute(attr))
            )
          )
        ).toEqual(geometry)
        await emphasis.press('Space')
        await expect(emphasis).toHaveAttribute('aria-pressed', 'false')
        await expect(quantileLines.nth(1)).toHaveCSS('stroke-width', '2px')
        await expect(quantileLines.nth(1)).toHaveCSS('opacity', '0.35')
        await expect(page.locator('.quantile-line-backing').nth(1)).toHaveCSS(
          'stroke-width',
          '4px'
        )
        if (tab === 'heatmap')
          await expect(
            page.locator('.heatmap-quantile-channel').nth(1)
          ).toHaveCSS('stroke-width', '4px')
        const overlaysToggle = page.getByRole('checkbox', {
          name: 'Show Percentiles',
          exact: true,
        })
        await overlaysToggle.uncheck()
        await expect(quantileLines).toHaveCount(0)
        await expect(quantileLabels).toHaveCount(0)
        await expect(page.locator('.heatmap-quantile-channel')).toHaveCount(0)
        await expect(countLegend).toBeVisible()
        await overlaysToggle.check()
        await expect(quantileLines).toHaveCount(3)
      }
      await page.goto(
        `/metrics/${metric.metricRef}?htab=quantiles&hscope=window&series=first&dp=hist-0`
      )
      await expect(
        page.getByRole('tab', { name: 'Heatmap', exact: true })
      ).toHaveAttribute('aria-selected', 'true')
      await expect(page.locator('.heatmap-quantile-line')).toHaveCount(3)
      expect(new URL(page.url()).searchParams.get('dp')).toBe('hist-0')
    })
  }
}

for (const metricType of ['Histogram', 'ExponentialHistogram'] as const) {
  test(`${metricType} percentile overlay toggle persists across reload in madoromi-fuyu-yoru`, async ({
    page,
  }) => {
    await setupHistogramHighlightPage(page, metricType, 'madoromi-fuyu-yoru')
    for (const [tab, lineSelector, legendLabel] of [
      ['histogram', '.quantile-line', 'Histogram count scale'],
      ['heatmap', '.heatmap-quantile-line', 'Heatmap count scale'],
    ] as const) {
      await page.goto(`/metrics/${metric.metricRef}?htab=${tab}&hscope=window`)
      const quantileLines = page.locator(lineSelector)
      const countLegend = page.getByRole('list', {
        name: legendLabel,
        exact: true,
      })
      await expect(quantileLines).toHaveCount(3)
      await expect(countLegend).toBeVisible()
      const overlaysToggle = page.getByRole('checkbox', {
        name: 'Show Percentiles',
        exact: true,
      })
      await overlaysToggle.uncheck()
      await expect(quantileLines).toHaveCount(0)
      await expect(countLegend).toBeVisible()
      const url = page.url()
      await page.reload()
      await expect(overlaysToggle).not.toBeChecked()
      await expect(countLegend).toBeVisible()
      await expect(quantileLines).toHaveCount(0)
      await expect(page).toHaveURL(url)
      await overlaysToggle.check()
      await expect(quantileLines).toHaveCount(3)
      await page.reload()
      await expect(overlaysToggle).toBeChecked()
      await expect(quantileLines).toHaveCount(3)
    }
  })
}

test('Histogram percentile toggle stays visible without overflow at narrow width', async ({
  page,
}) => {
  await setupHistogramHighlightPage(page, 'Histogram', 'madoromi-fuyu-yoru')
  await page.goto(
    `/metrics/${metric.metricRef}?htab=quantiles&hscope=window&series=first&dp=hist-0`
  )
  await expect(
    page.getByRole('tab', { name: 'Heatmap', exact: true })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(page.locator('.heatmap-quantile-line')).toHaveCount(3)
  await page
    .getByRole('button', { name: 'Collapse sidebar', exact: true })
    .click()
  await page
    .getByRole('button', { name: 'Collapse details', exact: true })
    .click()
  await page
    .getByRole('checkbox', {
      name: 'Show Percentiles',
      exact: true,
    })
    .uncheck()
  await page.setViewportSize({ width: 390, height: 1000 })
  await expect(
    page.getByRole('checkbox', {
      name: 'Show Percentiles',
      exact: true,
    })
  ).not.toBeChecked()
  await expect(
    page.locator('.pane-header').getByRole('checkbox', {
      name: 'Show Percentiles',
      exact: true,
    })
  ).toBeVisible()
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= window.innerWidth
    )
  ).toBe(true)
  expect(new URL(page.url()).searchParams.get('dp')).toBe('hist-0')
})

test('line stickies stay near their marker and avoid measured stat labels after resizing', async ({
  page,
}) => {
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method !== 'getMetricView') return route.fallback()
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result: {
          ...metric,
          timeseries: metric.timeseries.map(series => ({
            ...series,
            stats: { count: 40, min: 1, max: 40, sum: 820, avg: 20.5 },
          })),
        },
      },
    })
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(
    `/metrics/${metric.metricRef}?agg=raw&series=first&dp=first-0`
  )
  const card = page.locator('.chart-sticky__card')
  await expect(card).toBeVisible()
  await expect(
    page.locator('.series-stat-tooltip[title^="min "]')
  ).toBeVisible()
  for (const width of [1920, 1280]) {
    await page.setViewportSize({ width, height: 1000 })
    await expect
      .poll(() =>
        page.evaluate(() => {
          const card = document
            .querySelector('.chart-sticky__card')!
            .getBoundingClientRect()
          const marker = document
            .querySelector('.selection-dot--selected')!
            .getBoundingClientRect()
          const x = marker.left + marker.width / 2
          const y = marker.top + marker.height / 2
          const overlaps = (rect: DOMRect) =>
            card.left < rect.right &&
            card.right > rect.left &&
            card.top < rect.bottom &&
            card.bottom > rect.top
          return {
            labelOverlap: [
              ...document.querySelectorAll('.series-stat-tooltip'),
            ].some(label => overlaps(label.getBoundingClientRect())),
            markerOverlap: overlaps(marker),
            nearby:
              Math.hypot(
                Math.max(card.left - x, x - card.right, 0),
                Math.max(card.top - y, y - card.bottom, 0)
              ) <= 48,
          }
        })
      )
      .toEqual({ labelOverlap: false, markerOverlap: false, nearby: true })
  }
  for (const theme of ['madoromi-aki-hiru', 'madoromi-aki-yoru']) {
    await page.evaluate(theme => {
      document.documentElement.setAttribute('data-theme', theme)
      document.documentElement.setAttribute(
        'data-color-scheme',
        theme.endsWith('hiru') ? 'light' : 'dark'
      )
    }, theme)
    expect(
      await card.locator('.chart-selection-legend').evaluate(element => {
        const probe = document.createElement('div')
        probe.className = 'popover-surface'
        document.body.append(probe)
        const actual = getComputedStyle(element)
        const expected = getComputedStyle(probe)
        const matches =
          actual.backgroundColor === expected.backgroundColor &&
          actual.border === expected.border &&
          actual.boxShadow === expected.boxShadow
        probe.remove()
        return matches
      })
    ).toBe(true)
  }
})

test('extrema use the series colour and the backed average stays behind the series without a data dot', async ({
  page,
}) => {
  await page.addInitScript(() =>
    localStorage.setItem('theme', 'madoromi-aki-hiru')
  )
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method !== 'getMetricView') return route.fallback()
    const withStats: MetricFixture = {
      ...metric,
      timeseries: metric.timeseries.map(series => ({
        ...series,
        stats: { count: 40, min: 1, max: 40, sum: 820, avg: 20.5 },
      })),
    }
    await route.fulfill({
      json: { jsonrpc: '2.0', id: request.id, result: withStats },
    })
  })
  await page.goto(
    `/metrics/${metric.metricRef}?agg=raw&series=first&dp=first-10`
  )
  const average = page.locator('.series-average-marker')
  await expect(average).toBeAttached()
  await expect(average.locator('circle')).toHaveCount(0)
  await expect(average.locator('.series-average-line-backing')).toHaveCSS(
    'stroke-width',
    '4px'
  )
  const averageLabel = page.locator('.series-stat-tooltip--right')
  await expect(
    averageLabel.locator('.chart-selection-legend__label')
  ).toHaveText('Series avg')
  await expect(averageLabel).toHaveAttribute('title', 'Series avg 20.5')
  await expect(
    averageLabel.locator('.chart-selection-legend--stat')
  ).toBeVisible()
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'stroke-dasharray',
    '6px, 4px'
  )
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'stroke-width',
    '2px'
  )
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'opacity',
    '0.35'
  )
  const drawing = await page
    .locator('.metric-time-series-chart')
    .evaluate(chart => {
      const min = [...chart.querySelectorAll('.series-stat-marker')].find(
        marker => marker.querySelector('title')?.textContent?.startsWith('min ')
      )!
      const max = [...chart.querySelectorAll('.series-stat-marker')].find(
        marker => marker.querySelector('title')?.textContent?.startsWith('max ')
      )!
      const minColour = getComputedStyle(min.querySelector('circle')!).fill
      const maxColour = getComputedStyle(max.querySelector('circle')!).fill
      const series = [...chart.querySelectorAll('path')].find(
        path => getComputedStyle(path).stroke === minColour
      )
      const reference = chart.querySelector('.series-average-line')!
      const label = chart.querySelector(
        '.series-stat-tooltip--right .chart-selection-legend__dot'
      )!
      const labelBox = chart
        .querySelector('.series-stat-tooltip--right')!
        .getBoundingClientRect()
      const lineBox = reference.getBoundingClientRect()
      const maxLabelBox = chart
        .querySelector('.series-stat-tooltip[title^="max "]')!
        .getBoundingClientRect()
      const plotBox = chart
        .querySelector('.metric-chart-plot')!
        .getBoundingClientRect()
      return {
        maxLabelFits:
          maxLabelBox.top >= plotBox.top &&
          maxLabelBox.bottom <= plotBox.bottom,
        extremaMatch: minColour === maxColour,
        seriesFound: !!series,
        averageAboveSeries:
          !!series &&
          !!(
            reference.compareDocumentPosition(series) &
            Node.DOCUMENT_POSITION_PRECEDING
          ),
        averageHasOwnColour: getComputedStyle(reference).stroke !== minColour,
        averageLabelMatches:
          getComputedStyle(reference).stroke ===
          getComputedStyle(label).backgroundColor,
        averageColour: getComputedStyle(reference).stroke,
        averageLabelAtRight: Math.abs(labelBox.left - lineBox.right - 8) < 1,
      }
    })
  expect(drawing).toEqual({
    maxLabelFits: true,
    extremaMatch: true,
    seriesFound: true,
    averageAboveSeries: false,
    averageHasOwnColour: true,
    averageLabelMatches: true,
    averageColour: accentRgb('madoromi-aki-hiru'),
    averageLabelAtRight: true,
  })
  const emphasis = averageLabel.getByRole('button', {
    name: 'Emphasize Series avg overlay',
  })
  const before = page.url()
  await expect(emphasis).toHaveCSS('font-weight', '400')
  for (const text of await averageLabel
    .locator('.chart-selection-legend__label, .chart-selection-legend__value')
    .all()) {
    await expect(text).toHaveCSS('font-weight', '400')
  }
  await emphasis.click()
  await expect(emphasis).toHaveCSS('font-weight', '400')
  await expect(average.locator('.series-average-line-backing')).toHaveCSS(
    'stroke-width',
    '8px'
  )
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'stroke-width',
    '4px'
  )
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'opacity',
    '0.95'
  )
  await expect(page).toHaveURL(before)
  await emphasis.click()
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'stroke-width',
    '2px'
  )
  await expect(average.locator('.series-average-line')).toHaveCSS(
    'opacity',
    '0.35'
  )
  for (const [width, fontSize] of [
    [1200, 16],
    [1920, 24],
  ] as const) {
    await page.setViewportSize({ width, height: 1100 })
    await page.locator('html').evaluate((element, size) => {
      element.style.fontSize = `${size}px`
    }, fontSize)
    await expect
      .poll(() =>
        averageLabel.evaluate(element => {
          const label = element.getBoundingClientRect()
          const plot = element
            .closest('.metric-time-series-chart__plot')!
            .getBoundingClientRect()
          return plot.right - label.right
        })
      )
      .toBeGreaterThanOrEqual(7.5)
    await expect(emphasis).toHaveText('Series avg')
    await expect(emphasis).toHaveCSS('font-size', `${fontSize * 0.875}px`)
  }
})

test('a new single-point cumulative counter opens in Raw without preferences', async ({
  page,
}) => {
  const source = timeseries[0]!.datapoints[0]!
  if (source.metricType !== 'Gauge') throw new Error('Expected a gauge fixture')
  const point = {
    ...source,
    metricType: 'Sum' as const,
    isMonotonic: true,
    aggregationTemporalityCode: 2,
    aggregationTemporality: 'Cumulative',
  }
  const counter: MetricFixture = {
    ...metric,
    metricType: 'Sum',
    isMonotonic: true,
    aggregationTemporalityCode: 2,
    aggregationTemporality: 'Cumulative',
    datapointCount: 1,
    timeseries: [{ ...timeseries[0]!, datapoints: [point], datapointCount: 1 }],
  }
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method === 'getMetric') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: exactMetricFixture(counter),
        },
      })
    } else if (request.method === 'getMetricView') {
      await route.fulfill({
        json: { jsonrpc: '2.0', id: request.id, result: counter },
      })
    } else if (request.method === 'searchMetricSummaries') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: [
            {
              ...summary,
              metricType: 'Sum',
              isMonotonic: true,
              aggregationTemporalityCode: 2,
              aggregationTemporality: 'Cumulative',
              seriesCount: 1,
              seriesCardinality: 1,
              dataPointCount: 1,
            },
          ],
        },
      })
    } else await route.fallback()
  })
  await page.goto(`/metrics/${metric.metricRef}`)
  await expect(
    page.getByRole('tab', { name: 'Values', exact: true })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(
    page.getByRole('tab', { name: 'Rate', exact: true })
  ).toHaveAttribute('aria-selected', 'false')
  await expect(page.locator('.metric-time-series-chart')).toBeVisible()
  await expect(
    page.getByText('No datapoints in selected timeseries', { exact: true })
  ).toHaveCount(0)
  await expect(
    page
      .getByRole('region', { name: 'Metric chart', exact: true })
      .locator('[aria-label="Chart time range"]')
  ).toHaveCount(0)
})

test('combined average labels avoid source statistics while staying near their endpoints', async ({
  page,
}) => {
  const buckets = [0, 20, 39].map(index => ({
    bucketStart: String(BigInt(startMs + index * 1000) * 1_000_000n),
    sampleCount: 2,
    sum: 20,
    avg: 10,
    rate: null,
    slope: null,
    hasReset: false,
  }))
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const result =
      method === 'getMetricView'
        ? {
            ...metric,
            timeseries: timeseries.map(series => ({
              ...series,
              datapoints: series.datapoints.map(point => ({
                ...point,
                doubleValue: 10,
              })),
              stats: { count: 40, min: 10, max: 10, sum: 400, avg: 10 },
            })),
          }
        : method === 'getMetricAggregateView'
          ? {
              aggregate: null,
              scalarAggregate: { all: buckets, selected: buckets },
            }
          : undefined
    if (result === undefined) await route.fallback()
    else await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=avg&series=first`)
  const average = page.locator('[data-aggregate-label="__agg:avg:total__"]')
  await expect(average).toBeVisible()
  for (const width of [1920, 1280]) {
    await page.setViewportSize({ width, height: 1000 })
    await expect
      .poll(() =>
        average.evaluate(element => {
          const rect = element.getBoundingClientRect()
          const stat = document
            .querySelector('.series-stat-tooltip[title^="Series avg "]')!
            .getBoundingClientRect()
          return {
            overlap:
              rect.left < stat.right &&
              rect.right > stat.left &&
              rect.top < stat.bottom &&
              rect.bottom > stat.top,
            nearby:
              Math.hypot(
                Math.max(
                  rect.left - (stat.left - 8),
                  stat.left - 8 - rect.right,
                  0
                ),
                Math.max(
                  rect.top - (stat.top + stat.height / 2),
                  stat.top + stat.height / 2 - rect.bottom,
                  0
                )
              ) <= 48,
          }
        })
      )
      .toEqual({ overlap: false, nearby: true })
  }
  await average.getByRole('button').click()
  await expect(average.getByRole('button')).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  const sourceLabel = page
    .locator('.series-stat-tooltip[title^="Series avg "]')
    .getByRole('button')
  await expect(sourceLabel).toHaveAttribute('aria-pressed', 'false')
  await sourceLabel.click()
  await expect(sourceLabel).toHaveAttribute('aria-pressed', 'true')
  expect(new URL(page.url()).searchParams.get('series')).toBe('first')
  expect(new URL(page.url()).searchParams.has('dp')).toBe(false)
})

test('combined sum and average toggle independently and labels emphasize without changing inspection', async ({
  page,
}) => {
  const counterMetadata = {
    metricType: 'Sum' as const,
    isMonotonic: true,
    aggregationTemporalityCode: 2,
    aggregationTemporality: 'Cumulative',
  }
  const buckets = [0, 20, 39].map(index => ({
    bucketStart: String(BigInt(startMs + index * 1000) * 1_000_000n),
    sampleCount: 2,
    sum: (index + 1) * 2,
    avg: index + 1,
    rate: null,
    slope: null,
    hasReset: false,
  }))
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    if (method === 'getMetric') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result: exactMetricFixture({ ...metric, ...counterMetadata }),
        },
      })
      return
    }
    const result =
      method === 'getMetricView'
        ? {
            ...metric,
            ...counterMetadata,
            timeseries: timeseries.map(series => ({
              ...series,
              datapoints: series.datapoints.map(point => ({
                ...point,
                ...counterMetadata,
              })),
            })),
          }
        : method === 'searchMetricSummaries'
          ? [{ ...summary, ...counterMetadata }]
          : method === 'getMetricAggregateView'
            ? {
                aggregate: null,
                scalarAggregate: { all: buckets, selected: buckets },
              }
            : undefined
    if (result === undefined) await route.fallback()
    else await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(
    `/metrics/${metric.metricRef}?agg=raw&series=first&dp=first-1`
  )
  const sum = page.getByRole('checkbox', {
    name: 'Show combined sum',
    exact: true,
  })
  const average = page.getByRole('checkbox', {
    name: 'Show combined average',
    exact: true,
  })
  const source = page.locator('.metric-series-line[data-series-key="first"]')
  const sourceColour = await source.evaluate(
    element => getComputedStyle(element).stroke
  )
  await sum.check()
  await average.check()
  await expect(page.locator('[data-aggregate-label]')).toHaveCount(2)
  await expect(page).toHaveURL(/agg=sum-avg/)
  const sumLine = page.locator(
    '.metric-series-line[data-series-key="__agg:total__"]'
  )
  const avgLine = page.locator(
    '.metric-series-line[data-series-key="__agg:avg:total__"]'
  )
  await expect(sumLine).toHaveCSS('stroke-width', '2px')
  await page
    .locator('[data-aggregate-label="__agg:total__"]')
    .getByRole('button')
    .click()
  await expect(sumLine).toHaveCSS('stroke-width', '4px')
  await expect(avgLine).toHaveCSS('stroke-width', '2px')
  expect(new URL(page.url()).searchParams.get('dp')).toBe('first-1')
  expect(new URL(page.url()).searchParams.get('series')).toBe('first')
  await expect(source).toHaveCSS('stroke', sourceColour)
  await sum.uncheck()
  await expect(sumLine).toHaveCount(0)
  await expect(avgLine).toBeVisible()
  await expect(average).toBeChecked()
  await page.reload()
  await expect(average).toBeChecked()
  await expect(sum).not.toBeChecked()
  await average.uncheck()
  await expect(page.locator('[data-aggregate-label]')).toHaveCount(0)
})

test('Rate clicks pin the exact bucket and put slope at the right edge', async ({
  page,
}) => {
  await page.addInitScript(() =>
    localStorage.setItem('theme', 'madoromi-aki-hiru')
  )
  const counter: MetricFixture = {
    ...metric,
    metricType: 'Sum',
    isMonotonic: true,
    aggregationTemporalityCode: 2,
    aggregationTemporality: 'Cumulative',
    datapointCount: 4,
    timeseries: [
      {
        ...timeseries[0]!,
        datapoints: timeseries[0]!.datapoints.slice(0, 4).map(point => {
          if (point.metricType !== 'Gauge')
            throw new Error('Expected a gauge fixture')
          return {
            ...point,
            metricType: 'Sum',
            isMonotonic: true,
            aggregationTemporalityCode: 2,
            aggregationTemporality: 'Cumulative',
          }
        }),
        datapointCount: 4,
        rateStats: { min: 2, max: 6, avg: 4 },
        views: [0, 1, 2, 3].map(index => ({
          bucketStart: String(BigInt(startMs + index * 1000) * 1_000_000n),
          sampleCount: 1,
          sum: index + 1,
          avg: index + 1,
          rate: index === 0 ? null : index * 2,
          slope: index === 2 ? 2 : null,
          hasReset: false,
        })),
      },
    ],
  }
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method === 'getMetric') {
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: request.id,
          result: exactMetricFixture(counter),
        },
      })
      return
    }
    const result =
      request.method === 'getMetricView'
        ? counter
        : request.method === 'searchMetricSummaries'
          ? [
              {
                ...summary,
                metricType: 'Sum',
                isMonotonic: true,
                aggregationTemporalityCode: 2,
                aggregationTemporality: 'Cumulative',
                seriesCount: 1,
                seriesCardinality: 1,
                dataPointCount: 4,
              },
            ]
          : undefined
    if (result === undefined) await route.fallback()
    else
      await route.fulfill({ json: { jsonrpc: '2.0', id: request.id, result } })
  })
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(`/metrics/${metric.metricRef}?agg=rate`)
  await page.locator('.ts-row[data-series-key]').first().click()
  await expect(page.locator('.metric-time-series-chart')).toBeVisible()
  await expect(page.locator('.chart-sticky__card')).toHaveCount(0)
  await expect(page.locator('.selection-dot--selected')).toHaveCount(0)
  expect(new URL(page.url()).searchParams.has('dp')).toBe(false)
  const graph = page.getByRole('application', {
    name: 'Metric time series chart',
    exact: true,
  })
  await graph.focus()
  await graph.press('Home')
  await graph.press('Enter')
  const sticky = page.locator('.chart-sticky__card')
  await expect(sticky).toBeVisible()
  const firstBucket = await page
    .locator('.selection-dot--selected')
    .evaluate(point => ({
      x: Number(point.getAttribute('cx')),
      y: Number(point.getAttribute('cy')),
    }))
  await graph.press('ArrowRight')
  await graph.press('Enter')
  const slopeLabel = page.locator('.series-stat-tooltip--right')
  await expect(slopeLabel.getByText('slope', { exact: true })).toBeVisible()
  const slopeGuide = page.locator('.series-slope-line')
  await expect(slopeGuide).toHaveCSS('stroke-dasharray', '6px, 4px')
  await expect(slopeGuide).toHaveCSS('stroke-width', '2px')
  await expect(slopeGuide).toHaveCSS('opacity', '0.35')
  await expect(slopeGuide).toHaveCSS('pointer-events', 'none')
  const slopeDrawing = await page
    .locator('.metric-time-series-chart')
    .evaluate((chart, firstBucket) => {
      const guide = chart.querySelector('.series-slope-line')!
      const point = chart.querySelector('.selection-dot--selected')!
      const seriesColour = getComputedStyle(point).fill
      const series = [...chart.querySelectorAll('path')].find(
        path => getComputedStyle(path).stroke === seriesColour
      )!
      const x1 = Number(guide.getAttribute('x1'))
      const y1 = Number(guide.getAttribute('y1'))
      const x2 = Number(guide.getAttribute('x2'))
      const y2 = Number(guide.getAttribute('y2'))
      const px = Number(point.getAttribute('cx'))
      const py = Number(point.getAttribute('cy'))
      const labelBox = chart
        .querySelector('.series-stat-tooltip--right')!
        .getBoundingClientRect()
      const plotBox = chart
        .querySelector('.metric-chart-plot')!
        .getBoundingClientRect()
      return {
        labelFits: labelBox.right <= plotBox.right,
        aboveSeries: !!(
          guide.compareDocumentPosition(series) &
          Node.DOCUMENT_POSITION_PRECEDING
        ),
        coversIncomingBucket:
          Math.hypot(x2 - x1, y2 - y1) >=
          Math.hypot(px - firstBucket.x, py - firstBucket.y) - 0.01,
        distanceFromPoint:
          Math.abs((px - x1) * (y2 - y1) - (py - y1) * (x2 - x1)) /
          Math.hypot(x2 - x1, y2 - y1),
        distanceFromEnd: Math.hypot(x2 - px, y2 - py),
        colour: getComputedStyle(guide).stroke,
        cardColour: getComputedStyle(
          chart.querySelector(
            '.series-stat-tooltip--right .chart-selection-legend__dot'
          )!
        ).backgroundColor,
      }
    }, firstBucket)
  expect(slopeDrawing.aboveSeries).toBe(false)
  expect(slopeDrawing.labelFits).toBe(true)
  expect(slopeDrawing.coversIncomingBucket).toBe(true)
  expect(slopeDrawing.distanceFromPoint).toBeLessThan(0.01)
  expect(slopeDrawing.distanceFromEnd).toBeLessThan(0.01)
  expect(slopeDrawing.colour).toBe(slopeDrawing.cardColour)
  expect(slopeDrawing.colour).toBe(accentRgb('madoromi-aki-hiru'))
  const slopeEmphasis = slopeLabel.getByRole('button', {
    name: 'Emphasize slope overlay',
  })
  const urlBeforeEmphasis = page.url()
  await slopeEmphasis.click()
  await expect(slopeGuide).toHaveCSS('stroke-width', '4px')
  await expect(slopeGuide).toHaveCSS('opacity', '0.95')
  await expect(page).toHaveURL(urlBeforeEmphasis)
  await slopeEmphasis.press('Enter')
  await expect(slopeGuide).toHaveCSS('stroke-width', '2px')
  await expect(slopeGuide).toHaveCSS('opacity', '0.35')
  await expect(
    page.locator('.series-stat-tooltip').filter({ hasText: 'slope' })
  ).toHaveCount(1)
  const selected = page.locator('.selection-dot--selected')
  const box = (await selected.boundingBox())!
  const x = box.x + box.width / 2
  const y = box.y + box.height / 2
  await graph.press('Escape')
  await expect(sticky).toHaveCount(0)
  await page.mouse.move(x, y)
  await expect(page.locator('.lc-tooltip-header').first()).toBeVisible()
  await page.mouse.click(x, y)
  await expect(slopeLabel.getByText('slope', { exact: true })).toBeVisible()
  expect(new URL(page.url()).searchParams.has('dp')).toBe(false)
  await expect(page.locator('.selection-overlay .highlight-rule')).toHaveCount(
    0
  )
  const guideColors = await page
    .locator('.series-slope-line')
    .evaluateAll(lines => lines.map(line => getComputedStyle(line).stroke))
  expect(guideColors.length).toBeGreaterThan(0)
  expect(new Set(guideColors).size).toBe(1)
})

test('raw plot clicks still select source points beneath passive overlays', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  await page
    .getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
    .uncheck()
  await page
    .getByRole('button', { name: 'Select route: /first', exact: true })
    .click()
  const graph = page.getByRole('application', {
    name: 'Metric time series chart',
    exact: true,
  })
  await graph.focus()
  await graph.press('Home')
  await graph.press('ArrowRight')
  await graph.press('Enter')
  await expect(page).toHaveURL(/dp=first-/)
  const selectedID = new URL(page.url()).searchParams.get('dp')!
  const selectedMark = page.locator('.selection-dot--selected')
  await expect(selectedMark).toBeVisible()
  const mark = (await selectedMark.boundingBox())!
  const x = mark.x + mark.width / 2
  const y = mark.y + mark.height / 2
  await graph.press('Escape')
  await expect(page.locator('.chart-sticky__card')).toHaveCount(0)
  await page.mouse.move(x, y)
  await expect(page.locator('.lc-tooltip-header').first()).toBeVisible()
  await page.mouse.click(x, y)
  await expect
    .poll(() => new URL(page.url()).searchParams.get('dp'))
    .toBe(selectedID)
})

for (const mode of ['normal', 'tiny', 'fractional'] as const) {
  test(`gauge gaps retain endpoints and ${mode === 'tiny' ? 'a minimum visible opening' : `six-pixel hit targets (${mode})`}`, async ({
    page,
  }) => {
    const tiny = mode === 'tiny'
    const milliseconds =
      mode === 'fractional'
        ? [0, 1, 3, 4]
        : tiny
          ? [0, 10_000, 10_001, 100_000]
          : [0, 10_000, 40_000, 50_000]
    const values = [0, 42, 45, 0]
    const datapoints: PointFixture[] = milliseconds.map((ms, i) => {
      const point: PointFixture = {
        id: `gap-${i}`,
        metricType: 'Gauge',
        timestamp: String(BigInt(startMs + ms) * 1_000_000n),
        timestampMs: startMs + ms,
        startTime: startNs,
        flags: 0,
        exemplars: [],
        doubleValue: values[i]!,
        intValue: null,
        valueType: 'Double',
      }
      if (i === 2) point.breakBefore = true
      return point
    })
    const fixture: MetricFixture = {
      ...metric,
      datapointCount: 4,
      timeseries: [
        {
          ...timeseries[0]!,
          datapointCount: 4,
          datapoints: [...datapoints].reverse(),
          sparkline: datapoints.map((point, i) => {
            const sample: NonNullable<SeriesFixture['sparkline']>[number] = {
              timestamp: point.timestamp,
              value: values[i]!,
            }
            if (i === 2) sample.breakBefore = true
            return sample
          }),
        },
      ],
    }
    await routeTelemetry(page, async route => {
      const { method, id } = route.request().postDataJSON()
      if (method !== 'getMetricView' && method !== 'getMetric')
        return route.fallback()
      await route.fulfill({
        json: {
          jsonrpc: '2.0',
          id,
          result:
            method === 'getMetricView' ? fixture : exactMetricFixture(fixture),
        },
      })
    })
    await page.emulateMedia({ colorScheme: 'dark', reducedMotion: 'reduce' })
    await page.goto(`/metrics/${metric.metricRef}?time=all&agg=raw`)
    const line = page.locator('.metric-series-line')
    await expect(line).toHaveCount(1)
    await expect(line).toHaveAttribute('d', /M.*L.*M.*L/)
    const geometry = await line.evaluate((element, fractional) => {
      const path = element as SVGPathElement
      const points = [
        ...path.getAttribute('d')!.matchAll(/[ML](-?[\d.]+),(-?[\d.]+)/g),
      ].map(m => ({ x: Number(m[1]), y: Number(m[2]) }))
      const before = points[1]!
      const after = points[2]!
      const middle = new DOMPoint(
        before.x + (after.x - before.x) * (fractional ? 0.25 : 0.5),
        (before.y + after.y) / 2
      ).matrixTransform(path.getScreenCTM()!)
      const beforeScreen = new DOMPoint(before.x, before.y).matrixTransform(
        path.getScreenCTM()!
      )
      const afterScreen = new DOMPoint(after.x, after.y).matrixTransform(
        path.getScreenCTM()!
      )
      const clipID = path.getAttribute('clip-path')!.slice(5, -1)
      const clips = [
        ...document.getElementById(clipID)!.querySelectorAll('rect'),
      ]
      return {
        x: middle.x,
        y: middle.y,
        before: { x: beforeScreen.x, y: beforeScreen.y },
        after: { x: afterScreen.x, y: afterScreen.y },
        gapWidth: after.x - before.x,
        opening:
          Number(clips[1]!.getAttribute('x')) -
          Number(clips[0]!.getAttribute('x')) -
          Number(clips[0]!.getAttribute('width')),
        strokeWidth: Number.parseFloat(getComputedStyle(path).strokeWidth),
      }
    }, mode === 'fractional')
    expect(geometry.opening).toBeCloseTo(geometry.strokeWidth)
    if (tiny) expect(geometry.gapWidth).toBeLessThan(1)
    await expect(page.locator('.sparkline path').first()).toHaveAttribute(
      'd',
      /M.*L.*M.*L/
    )
    const preview = await page
      .locator('.ts-row__sparkline svg')
      .first()
      .evaluate(element => {
        const svg = element as SVGSVGElement
        const path = svg.querySelector('path')!
        const clips = [...svg.querySelectorAll('clipPath rect')]
        const scale = svg.getScreenCTM()!.a
        return {
          width: svg.getBoundingClientRect().width,
          opening:
            (Number(clips[1]!.getAttribute('x')) -
              Number(clips[0]!.getAttribute('x')) -
              Number(clips[0]!.getAttribute('width'))) *
            scale,
          stroke: Number.parseFloat(getComputedStyle(path).strokeWidth),
        }
      })
    expect(preview.width).toBe(96)
    expect(preview.opening).toBeCloseTo(preview.stroke)
    if (!tiny) {
      await page.mouse.move(geometry.x, geometry.y)
      await expect(page.locator('.series-hover-point')).toHaveCount(0)
      await expect(
        page.locator('.chart-hover-card .chart-series-label')
      ).toHaveCount(0)
      await page.mouse.click(geometry.x, geometry.y)
      expect(new URL(page.url()).searchParams.has('dp')).toBe(false)

      // Five pixels on each axis is outside a six-pixel circular target.
      await page.mouse.move(geometry.before.x + 5, geometry.before.y + 5)
      await expect(page.locator('.series-hover-point')).toHaveCount(0)
      await page.mouse.click(geometry.before.x + 5, geometry.before.y + 5)
      expect(new URL(page.url()).searchParams.has('dp')).toBe(false)

      // Each gap-facing half of the endpoint's six-pixel circle is reachable.
      await page.mouse.move(geometry.before.x + 3, geometry.before.y)
      await expect(page.locator('.series-hover-point')).toHaveCount(1)
      await page.mouse.click(geometry.before.x + 3, geometry.before.y)
      await expect
        .poll(() => new URL(page.url()).searchParams.get('dp'))
        .toBe('gap-1')
      // Dismiss the pinned card so it cannot cover the other endpoint.
      await page.locator('.chart-keyboard-surface').press('Escape')
      await expect
        .poll(() => new URL(page.url()).searchParams.has('dp'))
        .toBe(false)
      await page.mouse.move(0, 0)
      await page.mouse.move(geometry.after.x - 3, geometry.after.y)
      await expect(page.locator('.series-hover-point')).toHaveCount(1)
      await page.mouse.click(geometry.after.x - 3, geometry.after.y)
      await expect
        .poll(() => new URL(page.url()).searchParams.get('dp'))
        .toBe('gap-2')
    }
  })
}

test('line clicks and series rows share selection without changing visibility or disclosure', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const lines = page.locator('.metric-series-line')
  await expect(lines).toHaveCount(2)
  const second = page.locator('.metric-series-line[data-series-key="second"]')
  // The two fixture series overlap exactly. A direct hit belongs to the
  // topmost line, not the first series found at the nearest sample.
  const point = await second.evaluate(element => {
    const path = element as SVGPathElement
    const position = path.getPointAtLength(path.getTotalLength() * 0.4)
    const screen = new DOMPoint(position.x, position.y).matrixTransform(
      path.getScreenCTM()!
    )
    return { x: screen.x, y: screen.y }
  })
  await page.mouse.click(point.x, point.y)
  const rows = page.locator('.ts-row')
  await expect(
    rows.filter({
      has: page.getByRole('button', {
        name: 'Select route: /second',
        exact: true,
      }),
    })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(second).toHaveAttribute('data-emphasized', 'true')
  await expect(page).toHaveURL(/series=second/)
  await page
    .getByRole('button', { name: 'Select route: /first', exact: true })
    .click()
  await page.mouse.move(0, 0)
  await expect(
    rows.filter({
      has: page.getByRole('button', {
        name: 'Select route: /first',
        exact: true,
      }),
    })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(
    page.locator('.metric-series-line[data-series-key="first"]')
  ).toHaveAttribute('data-emphasized', 'true')
  await expect(second).toHaveAttribute('data-emphasized', 'false')
  await expect(lines).toHaveCount(2)
  await expect(
    page.getByRole('checkbox', {
      name: 'Show route: /first in chart',
      exact: true,
    })
  ).toBeChecked()
  await expect(
    page.getByRole('checkbox', {
      name: 'Show route: /second in chart',
      exact: true,
    })
  ).toBeChecked()
})

test('chart selection preserves section disclosure and the inspected series', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const details = page.getByRole('region', {
    name: 'Metric details',
    exact: true,
  })
  const series = details.locator('[data-detail-section="series"] details')
  const fields = details.locator('[data-detail-section="metric"] details')
  const datapoints = details.locator(
    '[data-detail-section="datapoints"] details'
  )
  await page
    .getByRole('button', { name: 'Select route: /first', exact: true })
    .click()
  await series.locator(':scope > summary').click()
  await expect(series).not.toHaveAttribute('open')
  await expect(fields).toHaveAttribute('open')
  const graph = page.getByRole('application', {
    name: 'Metric time series chart',
    exact: true,
  })
  await graph.focus()
  await graph.press('Home')
  await graph.press('Enter')
  await expect(series).not.toHaveAttribute('open')
  await expect(fields).toHaveAttribute('open')
  const selectedID = new URL(page.url()).searchParams.get('dp')!
  const selected = datapoints.locator(`[data-dp-id="${selectedID}"]`)
  await expect(selected).toHaveAttribute('aria-selected', 'true')
  await expect(selected).toBeInViewport()
  // Metric collapses while Datapoints is open; locking only applies to the sole open section.
  await fields
    .locator(':scope > summary')
    .getByText('Metric', { exact: true })
    .click()
  await expect(fields).not.toHaveAttribute('open')
  await fields.locator(':scope > summary').press('Enter')
  await expect(fields).toHaveAttribute('open')
  await graph.focus()
  await graph.press('Enter')
  await expect(series).not.toHaveAttribute('open')
  await expect(selected).toBeInViewport()
  await expect(fields).toHaveAttribute('open')
  await datapoints.locator(':scope > summary').click()
  await expect(datapoints).not.toHaveAttribute('open')
  await expect(fields.locator(':scope > summary')).toHaveAttribute(
    'aria-disabled',
    'true'
  )
  await fields.locator(':scope > summary').press('Enter')
  await fields.locator(':scope > summary').press('Space')
  await expect(fields).toHaveAttribute('open')
})

test('dense pinned legends scroll by wheel and keyboard at the 280px chart floor', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  // Mount the real shared card with a dense readout at the supported chart floor.
  // Raw currently pins only one series; this isolates overflow from selection policy.
  await page.evaluate(async () => {
    const path = '/src/test/harnesses/DenseChartStickyHarness.svelte'
    const { default: Harness, mount } = await import(path)
    mount(Harness, { target: document.body })
  })
  await expect(page.locator('.dense-chart-fixture')).toHaveCSS(
    'height',
    '280px'
  )
  const card = page.getByRole('region', {
    name: 'Pinned chart selection',
    exact: true,
  })
  await expect(card).toBeVisible()
  await expect(card).toHaveCSS('pointer-events', 'auto')
  await expect(page.locator('.chart-sticky')).toHaveCSS(
    'pointer-events',
    'none'
  )
  expect(
    await card.evaluate(element => element.scrollHeight > element.clientHeight)
  ).toBe(true)
  const selectedURL = page.url()
  await card.hover()
  await page.mouse.wheel(0, 160)
  await expect
    .poll(() => card.evaluate(element => element.scrollTop))
    .toBeGreaterThan(0)
  await card.focus()
  // Chromium can round scrollTop to zero before its Home animation finishes.
  // Wait for native completion before sending the opposite scroll command.
  const scrollKey = async (key: 'Home' | 'End') => {
    const finished = card.evaluate(
      element =>
        new Promise<void>(resolve => {
          element.addEventListener('scrollend', () => resolve(), { once: true })
        })
    )
    await card.press(key)
    await finished
  }
  await scrollKey('Home')
  await expect.poll(() => card.evaluate(element => element.scrollTop)).toBe(0)
  await scrollKey('End')
  await expect
    .poll(() =>
      card.evaluate(
        element =>
          element.scrollTop + element.clientHeight >= element.scrollHeight - 1
      )
    )
    .toBe(true)
  await expect(
    card.locator('.chart-selection-legend__value').last()
  ).toBeInViewport()
  await expect(page).toHaveURL(selectedURL)
  await expect(
    page.getByRole('button', { name: 'Plot selections: 0', exact: true })
  ).toBeVisible()
  // The overlay outside the card must still hit the underlying chart.
  expect(
    await page.locator('.chart-sticky').evaluate(element => {
      const box = element.getBoundingClientRect()
      const hit = document.elementFromPoint(box.left + 2, box.top + 2)
      return hit !== element && !element.contains(hit)
    })
  ).toBe(true)
  await page.mouse.click(52, 102)
  await expect(
    page.getByRole('button', { name: 'Plot selections: 1', exact: true })
  ).toBeVisible()
})

test('series selection drives a separate datapoint section with independent attributes and visibility', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const details = page.getByRole('region', {
    name: 'Metric details',
    exact: true,
  })
  const seriesBubble = details.locator(
    '[data-detail-section="series"] details.collapse'
  )
  const fieldsBubble = details.locator(
    '[data-detail-section="metric"] details.collapse'
  )
  const datapointsBubble = details.locator(
    '[data-detail-section="datapoints"] details.collapse'
  )
  const mainHeader = page.getByRole('region', {
    name: 'Metric chart',
    exact: true,
  })
  const darkest = await page.evaluate(() => {
    const probe = document.createElement('span')
    probe.style.backgroundColor = 'var(--color-base-100)'
    document.body.append(probe)
    const color = getComputedStyle(probe).backgroundColor
    probe.remove()
    return color
  })
  await expect(page.locator('.page-layout__main-chrome')).toHaveCSS(
    'background-color',
    darkest
  )
  await expect(page.locator('.page-layout__main-chrome')).toHaveCSS(
    'border-width',
    '0px'
  )
  await expect(
    page.getByRole('group', { name: 'Chart controls', exact: true })
  ).toHaveCount(0)
  await expect(mainHeader).toHaveCSS('border-radius', '12px')
  const range = mainHeader.locator('[aria-label="Chart time range"]')
  await expect(
    mainHeader.getByRole('checkbox', {
      name: 'Show combined average',
      exact: true,
    })
  ).toBeVisible()
  await expect(
    page
      .locator('.metric-chart-view')
      .getByRole('checkbox', { name: 'Show combined average' })
  ).toHaveCount(0)
  await expect(range).toHaveCount(0)
  await expect(
    page.locator('.metric-chart-view [aria-label="Chart time range"]')
  ).toHaveCount(0)
  const headerLayout = await mainHeader.evaluate(header => {
    const top = header
      .querySelector('.pane-header__top')!
      .getBoundingClientRect()
    const badges = header
      .querySelector('.pane-header__badges')!
      .getBoundingClientRect()
    const title = header
      .querySelector('.pane-header__title')!
      .getBoundingClientRect()
    const download = header
      .querySelector('[aria-label="Download metric"]')!
      .getBoundingClientRect()
    const statistics = header
      .querySelector('[aria-label="Show combined average"]')!
      .getBoundingClientRect()
    return {
      statisticsBeforeDownload: statistics.right <= download.left,
      badgesAfterTitle: badges.left >= title.right,
      badgesBeforeDownload: badges.right <= download.left,
      downloadInset: header.getBoundingClientRect().right - download.right,
      titleCenter: top.top + top.height / 2,
      statisticsCenter: statistics.top + statistics.height / 2,
    }
  })
  expect(headerLayout.badgesAfterTitle).toBe(true)
  expect(headerLayout.statisticsBeforeDownload).toBe(true)
  expect(headerLayout.badgesBeforeDownload).toBe(true)
  expect(headerLayout.downloadInset).toBeCloseTo(16, 0)
  expect(headerLayout.statisticsCenter).toBeCloseTo(headerLayout.titleCenter, 0)
  await expect(mainHeader.getByRole('tablist')).toHaveCount(0)
  await expect(mainHeader).toHaveCSS('height', '48px')
  await expect(mainHeader).toHaveCSS(
    'background-color',
    await fieldsBubble
      .locator(':scope > summary')
      .evaluate(element => getComputedStyle(element).backgroundColor)
  )
  const series = page.locator('.ts-row[data-series-key]')
  const seriesDetails = page.locator('[data-series-attributes]')
  await expect(series).toHaveCount(2)
  for (const item of await series.all()) {
    await expect(item).toHaveClass(/item-state/)
    await expect(item).toHaveAttribute('aria-selected', 'false')
  }
  const firstCheckbox = page.getByRole('checkbox', {
    name: 'Show route: /first in chart',
  })
  await firstCheckbox.uncheck()
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'false')
  await firstCheckbox.check()
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'false')
  await expect(
    series.nth(0).locator('td').last().getByRole('checkbox')
  ).toBeChecked()
  await expect(seriesBubble).toHaveAttribute('open')
  await expect(fieldsBubble).toHaveAttribute('open')
  await expect(fieldsBubble.locator(':scope > summary')).toHaveText('Metric')
  const badgeInset = await seriesBubble
    .locator(':scope > summary')
    .evaluate(element => {
      const badge = element.querySelector('.badge-count')!
      return (
        element.getBoundingClientRect().right -
        badge.getBoundingClientRect().right -
        parseFloat(getComputedStyle(element).paddingRight) -
        parseFloat(getComputedStyle(element).borderRightWidth)
      )
    })
  expect(Math.abs(badgeInset)).toBeLessThan(1)
  for (const bubble of [seriesBubble, fieldsBubble]) {
    const icon = bubble.locator(':scope > summary svg')
    await expect(icon).toHaveCSS('width', '16px')
    await expect(icon).toHaveCSS('height', '16px')
    await expect(icon).toHaveClass(/text-subtle/)
  }
  await expect(
    details.locator('.collapse-arrow, .field-group__caret')
  ).toHaveCount(0)
  await series.nth(0).locator('.ts-row__attrs').click()
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'true')
  await expect(seriesDetails).toHaveCount(0)
  await page
    .getByRole('button', {
      name: 'Expand attributes for route: /first',
      exact: true,
    })
    .click()
  await expect(seriesDetails.nth(0).locator('table')).toHaveCount(1)
  const table = datapointsBubble.getByRole('table', {
    name: 'Datapoints',
    exact: true,
  })
  const attribute = seriesDetails.nth(0).locator('[data-field="route"]')
  await expect(attribute.locator('.detail-property__key')).toHaveText(
    'route · string'
  )
  await expect(attribute.locator('.detail-property__type')).toHaveText('string')
  const fieldLayout = await attribute
    .locator('.detail-property__card')
    .evaluate(card => {
      const header = card.querySelector('.detail-property__header')!
      const key = header
        .querySelector('.detail-property__key')!
        .getBoundingClientRect()
      const type = header
        .querySelector('.detail-property__type')!
        .getBoundingClientRect()
      const copy = card
        .querySelector('.detail-property__header button')!
        .getBoundingClientRect()
      return {
        keyRight: key.right,
        typeInsideHeading: type.left >= key.left && type.right <= key.right,
        headingTop: header
          .querySelector('.detail-property__heading')!
          .getBoundingClientRect().top,
        copyTop: copy.top,
        copyLeft: copy.left,
        copyInset: header.getBoundingClientRect().right - copy.right,
      }
    })
  expect(fieldLayout.typeInsideHeading).toBe(true)
  expect(fieldLayout.copyLeft - fieldLayout.keyRight).toBeGreaterThanOrEqual(8)
  expect(fieldLayout.copyInset).toBeCloseTo(0, 0)
  expect(fieldLayout.copyTop).toBeCloseTo(fieldLayout.headingTop, 0)
  await expect(seriesDetails.nth(0)).toContainText('/first')
  await expect(table.locator('[data-field="route"]')).toHaveCount(0)
  await expect(table.locator('tr[data-dp-id]')).toHaveCount(25)
  const datapoint = table.locator('tr[data-dp-id]').first()
  await datapoint.hover()
  await expect(datapoint.locator('td').first()).toHaveCSS(
    'border-top-left-radius',
    '12px'
  )
  await expect(datapoint.locator('td').last()).toHaveCSS(
    'border-bottom-right-radius',
    '12px'
  )
  const plot = page.locator('.metric-time-series-chart__plot')
  const plotBeforeSelection = (await plot.boundingBox())!
  await datapoint.click()
  await expect(datapoint).toHaveAttribute('aria-selected', 'true')
  const sticky = page.locator('.chart-sticky__card')
  await expect(sticky).toBeVisible()
  await expect(sticky).toHaveCSS('pointer-events', 'auto')
  expect(
    await sticky.evaluate(element => {
      const box = element.getBoundingClientRect()
      const hit = document.elementFromPoint(
        box.x + box.width / 2,
        box.y + box.height / 2
      )
      return !!hit && element.contains(hit)
    })
  ).toBe(true)
  const selectedMark = page.locator('.selection-dot--selected')
  await expect(selectedMark).toBeVisible()
  const plotAfterSelection = (await plot.boundingBox())!
  expect(plotAfterSelection.height).toBeCloseTo(plotBeforeSelection.height, 0)
  const cardBox = (await sticky.boundingBox())!
  const markBox = (await selectedMark.boundingBox())!
  expect(cardBox.x).toBeGreaterThanOrEqual(plotAfterSelection.x)
  expect(cardBox.y).toBeGreaterThanOrEqual(plotAfterSelection.y)
  expect(cardBox.x + cardBox.width).toBeLessThanOrEqual(
    plotAfterSelection.x + plotAfterSelection.width + 1
  )
  expect(cardBox.y + cardBox.height).toBeLessThanOrEqual(
    plotAfterSelection.y + plotAfterSelection.height + 1
  )
  const markX = markBox.x + markBox.width / 2
  const markY = markBox.y + markBox.height / 2
  const distance = Math.hypot(
    Math.max(cardBox.x - markX, 0, markX - cardBox.x - cardBox.width),
    Math.max(cardBox.y - markY, 0, markY - cardBox.y - cardBox.height)
  )
  expect(distance).toBeLessThanOrEqual(24)
  await expect(datapoint.locator('td').first()).toHaveCSS(
    'border-top-left-radius',
    '12px'
  )
  const nextPage = datapointsBubble.getByRole('button', {
    name: 'Next page',
    exact: true,
  })
  await expect(nextPage).toBeInViewport({ ratio: 1 })
  await nextPage.click()
  await expect(table.locator('tr[data-dp-id]')).toHaveCount(15)
  await expect(table.locator('tr[data-dp-id]').first()).toHaveAttribute(
    'data-dp-id',
    'first-25'
  )
  await expect(datapointsBubble).toContainText('26-40 of 40 datapoints')
  await expect(nextPage).toBeDisabled()
  await datapointsBubble
    .getByRole('button', { name: 'First page', exact: true })
    .click()
  await expect(table.locator('tr[data-dp-id]').first()).toHaveAttribute(
    'data-dp-id',
    'first-0'
  )
  const overviewToggle = page.getByRole('button', {
    name: 'Overview',
    exact: true,
  })
  await overviewToggle.click()
  await expect(overviewToggle).toHaveAttribute('aria-pressed', 'false')
  await page.setViewportSize({ width: 1440, height: 720 })
  await expect(nextPage).toBeInViewport({ ratio: 1 })
  await datapointsBubble
    .getByRole('combobox', { name: 'Rows per page' })
    .selectOption('50')
  await expect(table.locator('tr[data-dp-id]')).toHaveCount(40)
  await expect(nextPage).toBeInViewport({ ratio: 1 })
  // Section allocation stays stable when more vertical room becomes available.
  const sectionRatio = async () => {
    const seriesHeight =
      (await seriesBubble.boundingBox())!.height -
      (await seriesBubble.locator(':scope > summary').boundingBox())!.height
    const fieldsHeight =
      (await fieldsBubble.boundingBox())!.height -
      (await fieldsBubble.locator(':scope > summary').boundingBox())!.height
    return seriesHeight / (seriesHeight + fieldsHeight)
  }
  const beforeResize = await sectionRatio()
  await page.setViewportSize({ width: 1920, height: 2400 })
  await expect(series.nth(0).locator('details')).toHaveCount(0)
  await expect(series.nth(0)).not.toContainText('service.name')
  const resource = fieldsBubble.locator('[data-field="service.name"]')
  await expect(resource.locator('.detail-property__key')).toHaveText(
    'service.name · string'
  )
  await expect(resource.locator('.detail-property__origin')).toHaveText(
    'resource'
  )
  await expect.poll(sectionRatio).toBeCloseTo(beforeResize, 2)
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page
    .getByRole('checkbox', { name: 'Show route: /first in chart' })
    .uncheck()
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'true')
  await expect(datapoint).toHaveAttribute('aria-selected', 'true')
  await series.nth(1).locator('.ts-row__attrs').click()
  await expect(series.nth(1)).toHaveAttribute('aria-selected', 'true')
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'false')
  await expect(seriesDetails.locator('table:visible')).toHaveCount(1)
  await expect(table.locator('tr[data-dp-id]').first()).toHaveAttribute(
    'data-dp-id',
    'second-0'
  )
  await expect(page).not.toHaveURL(/[?&]dp=/)
  await series.nth(0).focus()
  await page.keyboard.press('Enter')
  await expect(series.nth(0)).toHaveAttribute('aria-selected', 'true')
  await expect(series.nth(1)).toHaveAttribute('aria-selected', 'false')
  await expect(firstCheckbox).not.toBeChecked()
})

test('header tabs use icons and tooltips only when their panel is narrow', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.route('**/export/metrics/**', route =>
    route.fulfill({
      contentType: 'application/json',
      body: '{"resourceMetrics":[]}',
    })
  )
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const bubble = page
    .getByRole('region', { name: 'Metric details', exact: true })
    .locator('[data-detail-section="metric"]')
  const properties = bubble.getByRole('tab', {
    name: 'Properties',
    exact: true,
  })
  const json = bubble.getByRole('tab', { name: 'JSON', exact: true })
  const labelWidth = () =>
    properties
      .locator('.header-tab__label')
      .evaluate(element => element.getBoundingClientRect().width)
  const tooltipDisplay = () =>
    properties.evaluate(
      element => getComputedStyle(element, '::before').display
    )
  await expect.poll(labelWidth).toBeGreaterThan(20)
  await properties.hover()
  expect(await tooltipDisplay()).toBe('none')

  const resize = page.getByRole('separator', {
    name: 'Resize the panels',
    exact: true,
  })
  await resize.focus()
  await resize.press('Shift+ArrowRight')
  await resize.press('Shift+ArrowRight')
  await expect.poll(labelWidth).toBe(1)
  await expect(properties).toHaveAccessibleName('Properties')
  await expect(json).toHaveAccessibleName('JSON')
  const titleBox = (await bubble
    .locator('summary')
    .getByText('Metric', { exact: true })
    .boundingBox())!
  const controlsBox = (await bubble
    .getByRole('group', { name: 'Detail controls' })
    .boundingBox())!
  expect(controlsBox.x).toBeGreaterThan(titleBox.x + titleBox.width)
  await properties.hover()
  await expect
    .poll(() =>
      properties.evaluate(
        element => getComputedStyle(element, '::before').opacity
      )
    )
    .toBe('1')
  expect(await tooltipDisplay()).toBe('block')
  await properties.focus()
  await page.keyboard.press('ArrowRight')
  await expect(json).toBeFocused()
  await expect(json).toHaveAttribute('aria-selected', 'true')

  await resize.focus()
  await resize.press('Shift+ArrowLeft')
  await resize.press('Shift+ArrowLeft')
  await expect.poll(labelWidth).toBeGreaterThan(20)
  expect(await tooltipDisplay()).toBe('none')
  await expect(json).toHaveAttribute('aria-selected', 'true')
})

test('metric JSON loads without datapoints or a Load button while Copy and Download keep the complete metric', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.setViewportSize({ width: 1920, height: 1000 })
  const metadata =
    '{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"request.duration","gauge":{}}]}]}]}'
  const complete =
    '{"resourceMetrics":[{"scopeMetrics":[{"metrics":[{"name":"request.duration","gauge":{"dataPoints":[{"asInt":"9223372036854775807"}]}}]}]}]}'
  const requests: string[] = []
  await page.route('**/export/metrics/**', async route => {
    const url = new URL(route.request().url())
    const text =
      url.searchParams.get('includeDatapoints') === 'false'
        ? metadata
        : complete
    requests.push(`${route.request().method()} ${url.search}`)
    await route.fulfill({
      contentType: 'application/json',
      headers: { 'Content-Length': String(text.length) },
      body: route.request().method() === 'HEAD' ? '' : text,
    })
  })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const detail = page.getByRole('region', {
    name: 'Metric details',
    exact: true,
  })
  const bubble = detail.locator('[data-detail-section="metric"]')
  await bubble.getByRole('tab', { name: 'JSON', exact: true }).click()
  const json = bubble.getByRole('region', {
    name: 'Raw JSON inspector',
    exact: true,
  })
  await expect(json.locator('.cm-content')).toContainText('request.duration')
  await expect(json.locator('.cm-content')).not.toContainText('dataPoints')
  await expect(json.getByRole('button', { name: /^Load/ })).toHaveCount(0)
  expect(requests).toEqual([
    'HEAD ?includeDatapoints=false',
    'GET ?includeDatapoints=false',
  ])
  await bubble.getByRole('button', { name: 'Copy metric', exact: true }).click()
  await expect
    .poll(() => page.evaluate(() => navigator.clipboard.readText()))
    .toBe(complete)
  expect(requests.at(-1)).toBe('GET ')
  const download = page.waitForEvent('download')
  await page
    .getByRole('button', { name: 'Download metric', exact: true })
    .click()
  expect(await (await download).failure()).toBeNull()
  expect(requests.at(-1)).toBe('GET ')
})

test('Copy metric stays in its heading and copies exact OTLP only for the selected metric', async ({
  page,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.setViewportSize({ width: 1920, height: 1000 })
  const raw =
    '{"resourceMetrics":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"checkout-api"}}]},"scopeMetrics":[{"scope":{"name":"instrumentation"},"metrics":[{"name":"request.duration","gauge":{"dataPoints":[{"timeUnixNano":"18446744073709551615","asDouble":-0.0},{"asInt":"9223372036854775807"}]}}]}]}]}\n'
  let exportRequests = 0
  await page.route('**/export/metrics/**', async route => {
    expect(new URL(route.request().url()).pathname).toBe(
      `/export/metrics/${metric.metricRef}`
    )
    exportRequests++
    await route.fulfill(
      exportRequests === 1
        ? { status: 503, contentType: 'text/plain', body: 'export unavailable' }
        : { contentType: 'application/json', body: raw }
    )
  })
  await page.goto(`/metrics/${metric.metricRef}?agg=raw`)
  const detail = page.getByRole('region', {
    name: 'Metric details',
    exact: true,
  })
  const bubble = detail.locator('[data-detail-section="metric"]')
  const heading = bubble.locator('summary').first()
  const copy = bubble.getByRole('button', { name: 'Copy metric', exact: true })
  await expect(copy).toBeVisible()
  await expect(copy).toHaveCSS('opacity', '1')
  expect(exportRequests).toBe(0)
  expect(await copy.evaluate(element => element.closest('summary'))).toBeNull()
  const iconBox = (await heading.locator('svg').boundingBox())!
  const copyBox = (await copy.boundingBox())!
  const headingBox = (await heading.boundingBox())!
  expect(
    Math.abs(iconBox.y + iconBox.height / 2 - copyBox.y - copyBox.height / 2)
  ).toBeLessThan(1)
  expect(
    headingBox.x + headingBox.width - copyBox.x - copyBox.width
  ).toBeCloseTo(16, 0)
  await heading.getByText('Metric', { exact: true }).click()
  await expect(bubble.locator('details')).not.toHaveAttribute('open')
  await expect(copy).toBeVisible()
  await heading.getByText('Metric', { exact: true }).click()
  await expect(bubble.locator('details')).toHaveAttribute('open')
  await expect(copy).toBeVisible()
  await page.evaluate(() => navigator.clipboard.writeText('keep my clipboard'))
  await copy.click()
  const status = bubble.locator('.detail-bubble__action').getByRole('status')
  await expect(status).toHaveText('Could not copy metric.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    'keep my clipboard'
  )
  await copy.focus()
  await page.keyboard.press('Enter')
  await expect(status).toHaveText('Copied metric.')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(raw)
  expect(exportRequests).toBe(2)
  await expect(bubble.locator('details')).toHaveAttribute('open')
  await expect(page).toHaveURL(
    `/metrics/${metric.metricRef}?agg=raw&visible=first%2Csecond`
  )
})
