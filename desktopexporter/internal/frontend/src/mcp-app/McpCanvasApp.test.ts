// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { App, type McpUiStyles } from '@modelcontextprotocol/ext-apps'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/svelte'
import { tick } from 'svelte'
import { tableToIPC } from 'apache-arrow'
import { telemetryDataset } from '@/test/fixtures/native-telemetry-fixtures'
import {
  evalCaseDetailTable,
  evalRunSummariesTable,
  evalRunViewTable,
  evalStepDetailTable,
} from '@/test/fixtures/eval-arrow-fixtures'
import type { TraceFixture } from '@/test/fixtures/telemetry-fixture-types'
import { resetEvalCollapseStoreForTests } from '@/features/evals/eval-collapse-store'
import { SERVICE_MAP_ARROW_PATH } from '@/features/home/Map/service-map'
import type { ServiceSummary } from '@/services/discovery/discovery-types'
import { setThemeMode } from '@/state/theme.svelte'
import McpCanvasApp from './McpCanvasApp.svelte'
import {
  isEvalCaseInspectResult,
  isEvalStepInspectResult,
  isResolvedIllustration,
  isWireResolvedIllustration,
  normalizeResolvedIllustration,
  type AttachedContextItem,
  type EvalCaseInspectResult,
  type EvalStepInspectResult,
  type ResolvedIllustration,
  type SpanInspectResult,
  type TraceWaterfallOverlay,
} from './types'

vi.mock('@humanspeak/svelte-virtual-list', async () => {
  const { default: MockVirtualList } =
    await import('@/test/harnesses/MockVirtualList.svelte')
  return { default: MockVirtualList }
})

function encodeBase64(bytes: Uint8Array): string {
  let binary = ''
  for (let i = 0; i < bytes.length; i++) {
    binary += String.fromCharCode(bytes[i]!)
  }
  return btoa(binary)
}

const TRACE_ID = '00000000000000000000000000000002'

function buildTraceFixture(): TraceFixture {
  return {
    traceId: TRACE_ID,
    traceStart: '2000000000',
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
      1: {
        attributes: [
          {
            key: 'service.name',
            value: { kind: 'string', value: 'db' },
          },
        ],
        droppedAttributesCount: 0,
      },
    },
    scopes: {
      0: {
        name: 'shop.instrumentation',
        version: '1.0',
        attributes: [],
        droppedAttributesCount: 0,
      },
    },
    spans: [
      {
        depth: 0,
        matched: false,
        spanData: {
          spanId: '0000000000000001',
          parentSpanId: null,
          name: 'POST /checkout',
          r: 0,
          s: 0,
          start: 0,
          dur: 800_000_000,
          traceState: '',
          flags: 0,
          kind: 'Server',
          kindCode: 2,
          attributes: [
            {
              key: 'http.route',
              value: { kind: 'string', value: '/checkout' },
            },
          ],
          events: [],
          links: [],
          droppedAttributesCount: 0,
          droppedEventsCount: 0,
          droppedLinksCount: 0,
          statusCode: 'Ok',
          statusCodeValue: 1,
          statusMessage: '',
        },
      },
      {
        depth: 1,
        matched: false,
        spanData: {
          spanId: '0000000000000002',
          parentSpanId: '0000000000000001',
          name: 'db.query',
          r: 1,
          s: 0,
          start: 100_000_000,
          dur: 500_000_000,
          traceState: '',
          flags: 0,
          kind: 'Client',
          kindCode: 3,
          attributes: [
            {
              key: 'error.type',
              value: { kind: 'string', value: 'PaymentDeclinedError' },
            },
            {
              key: 'server.address',
              value: { kind: 'string', value: 'api.stripe.com' },
            },
          ],
          events: [],
          links: [],
          droppedAttributesCount: 0,
          droppedEventsCount: 0,
          droppedLinksCount: 0,
          statusCode: 'Error',
          statusCodeValue: 2,
          statusMessage: 'timeout',
        },
      },
    ],
  }
}

function buildTraceArrowBase64(): string {
  const table = telemetryDataset('getTraceView', buildTraceFixture())
  return encodeBase64(new Uint8Array(tableToIPC(table, 'stream')))
}

function buildSpanArrowBase64(spanId: string): string {
  const full = buildTraceFixture()
  const single: TraceFixture = {
    ...full,
    spans: full.spans.filter(node => node.spanData.spanId === spanId),
  }
  const table = telemetryDataset('getSpan', single)
  return encodeBase64(new Uint8Array(tableToIPC(table, 'stream')))
}

function buildIllustration(fields?: string[]): ResolvedIllustration {
  const overlay: TraceWaterfallOverlay = {
    highlightSpanIds: ['0000000000000002'],
  }
  if (fields) {
    overlay.fields = fields
  }
  return {
    version: 1,
    title: 'Checkout latency regression',
    mode: 'tabs',
    blocks: [
      {
        id: 'b1',
        kind: 'trace_waterfall',
        title: 'Slow checkout trace',
        note: 'Retry span caused tail latency',
        status: 'ok',
        summary: 'Trace 00000000, 2 spans, 800 ms',
        overlay,
        traceWaterfall: {
          traceId: TRACE_ID,
          spanCount: 2,
          logCount: 0,
          encoding: 'arrow-ipc-base64',
          traceFrame: buildTraceArrowBase64(),
        },
      },
      {
        id: 'b2',
        kind: 'trace_waterfall',
        title: 'Pruned trace',
        status: 'empty',
        notice: 'Trace 00000000 was not found in the active session.',
        summary: 'Trace 00000000: not found',
      },
    ],
  }
}

describe('McpCanvasApp', () => {
  it('renders compact span summary with only opt-in overlay.fields inline and full context on attach', async () => {
    const pendingInspections: Promise<SpanInspectResult>[] = []
    const onInspectSpan = vi.fn(
      (traceId: string, spanId: string): Promise<SpanInspectResult> => {
        const promise = Promise.resolve({
          traceId,
          spanId,
          encoding: 'arrow-ipc-base64' as const,
          spanFrame: buildSpanArrowBase64(spanId),
        })
        pendingInspections.push(promise)
        return promise
      }
    )
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: buildIllustration([
          'error.type',
          'server.address',
        ]),
        onInspectSpan,
        onAttachedContextsChange,
      },
    })

    // No invented outer heading or block note
    expect(screen.queryByRole('heading', { level: 1 })).toBeNull()
    expect(screen.queryByText('Retry span caused tail latency')).toBeNull()

    // Bare PaneHeader tab strip with tabpanel wiring
    const tablist = screen.getByRole('tablist', {
      name: 'Checkout latency regression',
    })
    expect(tablist).toHaveClass('header-tabs')
    const firstTab = within(tablist).getByRole('tab', {
      name: 'Slow checkout trace',
    })
    expect(firstTab).toHaveAttribute('aria-selected', 'true')
    const panelId = firstTab.getAttribute('aria-controls')
    expect(panelId).toBeTruthy()
    expect(screen.getByRole('tabpanel')).toHaveAttribute('id', panelId!)

    // WaterfallView PaneHeader renders title and span count badge
    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000002"]')
      ).toBeInTheDocument()
    })
    const wfHeader = screen.getByRole('region', { name: 'Trace waterfall' })
    expect(within(wfHeader).getByText('POST /checkout')).toBeInTheDocument()
    expect(within(wfHeader).getByText('[2 spans]')).toBeInTheDocument()

    const rootRow = container.querySelector(
      'tr[data-span-id="0000000000000001"]'
    )
    const dbRow = container.querySelector('tr[data-span-id="0000000000000002"]')
    expect(dbRow).toHaveAttribute('data-highlighted', 'true')
    expect(rootRow).toHaveClass('waterfall-row--dimmed')

    // Click db.query -> compact summary + only the 2 requested DetailProperty rows
    await fireEvent.click(dbRow!)
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    expect(within(detail).getByText('Span')).toBeInTheDocument()
    expect(within(detail).getByText('db.query')).toBeInTheDocument()
    expect(within(detail).getByText('(db)')).toBeInTheDocument()
    expect(within(detail).getByText('2 (Error)')).toBeInTheDocument()
    expect(within(detail).getByText('timeout')).toBeInTheDocument()
    expect(within(detail).getByText('Duration:')).toBeInTheDocument()
    expect(within(detail).getByText('500.000')).toBeInTheDocument()
    expect(within(detail).getByText('ms')).toBeInTheDocument()

    await waitFor(() => {
      expect(
        within(detail).getByText('PaymentDeclinedError')
      ).toBeInTheDocument()
    })
    expect(within(detail).getByText('api.stripe.com')).toBeInTheDocument()
    expect(detail.querySelectorAll('tr[data-field]')).toHaveLength(2)

    // No unrequested OTLP boilerplate or Events section
    expect(
      detail.querySelector('tr[data-field="startTimeUnixNano"]')
    ).toBeNull()
    expect(detail.querySelector('tr[data-field="traceId"]')).toBeNull()
    expect(within(detail).queryByText('shop.instrumentation')).toBeNull()
    expect(within(detail).queryByText('Events')).toBeNull()

    // Toggle attach for db.query
    const addBtn = within(detail).getByRole('button', {
      name: 'Add span to chat',
    })
    expect(addBtn).toHaveAttribute('aria-pressed', 'false')
    const initialIconMarkup = addBtn.querySelector('svg')?.innerHTML
    await fireEvent.click(addBtn)
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.label).toBe('db.query (db)')
    expect(latestAttached[0]?.text).toContain('kind: 3 (Client)')
    expect(latestAttached[0]?.text).toContain('status.code: 2 (Error)')
    expect(latestAttached[0]?.text).toContain('error.type=PaymentDeclinedError')
    const removeBtn = within(detail).getByRole('button', {
      name: 'Remove span from chat',
    })
    expect(removeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(removeBtn.querySelector('svg')?.innerHTML).not.toBe(
      initialIconMarkup
    )

    // Click POST /checkout -> compact summary only, no http.route inline, full context on attach
    await fireEvent.click(rootRow!)
    expect(within(detail).getByText('POST /checkout')).toBeInTheDocument()
    expect(within(detail).getByText('(checkout)')).toBeInTheDocument()
    expect(within(detail).getByText('1 (Ok)')).toBeInTheDocument()
    expect(within(detail).getByText('Duration:')).toBeInTheDocument()
    expect(within(detail).getByText('· root')).toBeInTheDocument()
    await waitFor(() => {
      expect(onInspectSpan).toHaveBeenCalledWith(TRACE_ID, '0000000000000001')
    })
    await Promise.all(pendingInspections)
    await tick()
    expect(detail.querySelectorAll('tr[data-field]')).toHaveLength(0)
    expect(within(detail).queryByText('/checkout')).toBeNull()
    expect(within(detail).queryByText('PaymentDeclinedError')).toBeNull()

    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Add span to chat' })
    )
    expect(latestAttached).toHaveLength(2)
    expect(latestAttached[1]?.label).toBe('POST /checkout (checkout)')
    expect(latestAttached[1]?.text).toContain('http.route=/checkout')

    // Toggle POST /checkout off
    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Remove span from chat' })
    )
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.label).toBe('db.query (db)')

    // Close via Close span details button
    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Close span details' })
    )
    expect(
      screen.queryByRole('region', { name: 'Selected span details' })
    ).toBeNull()

    // Re-open db.query, then toggle closed via row click
    await fireEvent.click(dbRow!)
    expect(
      await screen.findByRole('region', { name: 'Selected span details' })
    ).toBeInTheDocument()
    await fireEvent.click(dbRow!)
    expect(
      screen.queryByRole('region', { name: 'Selected span details' })
    ).toBeNull()

    // Switch to Tab 2: Empty block renders notice cleanly
    await fireEvent.click(
      within(tablist).getByRole('tab', { name: 'Pruned trace' })
    )
    expect(screen.getByRole('status')).toHaveTextContent(
      'Trace 00000000 was not found in the active session.'
    )
  })

  it('renders only the compact summary card and zero DetailProperty rows when overlay.fields is omitted', async () => {
    const pendingInspections: Promise<SpanInspectResult>[] = []
    const onInspectSpan = vi.fn(
      (traceId: string, spanId: string): Promise<SpanInspectResult> => {
        const promise = Promise.resolve({
          traceId,
          spanId,
          encoding: 'arrow-ipc-base64' as const,
          spanFrame: buildSpanArrowBase64(spanId),
        })
        pendingInspections.push(promise)
        return promise
      }
    )

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: buildIllustration(),
        onInspectSpan,
      },
    })

    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000002"]')
      ).toBeInTheDocument()
    })
    const dbRow = container.querySelector('tr[data-span-id="0000000000000002"]')
    await fireEvent.click(dbRow!)

    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    expect(within(detail).getByText('db.query')).toBeInTheDocument()
    expect(within(detail).getByText('(db)')).toBeInTheDocument()
    expect(within(detail).getByText('2 (Error)')).toBeInTheDocument()
    expect(within(detail).getByText('timeout')).toBeInTheDocument()
    expect(within(detail).getByText('Duration:')).toBeInTheDocument()
    await waitFor(() => {
      expect(onInspectSpan).toHaveBeenCalledWith(TRACE_ID, '0000000000000002')
    })
    await Promise.all(pendingInspections)
    await tick()
    expect(detail.querySelectorAll('tr[data-field]')).toHaveLength(0)
    expect(within(detail).queryByText('PaymentDeclinedError')).toBeNull()
  })

  it('renders scalar Sum metric_chart opening on Rate and toggles attaching a pinned reading', async () => {
    const t0 = 1_700_000_000_000_000_000n
    const t1 = 1_700_000_010_000_000_000n
    const metricTable = telemetryDataset('getMetricView', {
      metricRef: 'metric-sum-1',
      name: 'http.server.requests',
      description: 'Total HTTP requests',
      unit: '1',
      metricType: 'Sum',
      aggregationTemporalityCode: 2,
      isMonotonic: true,
      lastSeenNs: t1.toString(),
      datapointCount: 2,
      resource: {
        attributes: [
          {
            key: 'service.name',
            value: { kind: 'string', value: 'checkout' },
          },
        ],
      },
      scope: { name: 'http', version: '1.0' },
      window: {
        requested: { startNs: t0.toString(), endNs: t1.toString() },
        effective: { startNs: t0.toString(), endNs: t1.toString() },
      },
      timeseries: [
        {
          seriesRef: 'series-a',
          attributes: [
            {
              key: 'http.route',
              value: { kind: 'string', value: '/checkout' },
            },
          ],
          datapointCount: 2,
          lastSeenNs: t1.toString(),
          datapoints: [
            {
              id: 'dp-1',
              metricType: 'Sum',
              timestamp: t0.toString(),
              startTime: t0.toString(),
              flags: 0,
              valueType: 'Double',
              doubleValue: 10,
              intValue: null,
              aggregationTemporalityCode: 2,
              isMonotonic: true,
              delta: 0,
              isReset: false,
            },
            {
              id: 'dp-2',
              metricType: 'Sum',
              timestamp: t1.toString(),
              startTime: t0.toString(),
              flags: 0,
              valueType: 'Double',
              doubleValue: 30,
              intValue: null,
              aggregationTemporalityCode: 2,
              isMonotonic: true,
              delta: 20,
              isReset: false,
            },
          ],
          stats: { count: 2, min: 10, max: 30, sum: 40, avg: 20 },
          rateStats: { min: 2, max: 2, avg: 2 },
          views: [
            {
              bucketStart: t0.toString(),
              sampleCount: 1,
              sum: 10,
              avg: 10,
              rate: 1,
              slope: null,
              hasReset: false,
            },
            {
              bucketStart: t1.toString(),
              sampleCount: 1,
              sum: 30,
              avg: 30,
              rate: 2,
              slope: 0.1,
              hasReset: false,
            },
          ],
          sparkline: null,
        },
      ],
    })
    const aggTable = telemetryDataset('getMetricAggregateView', {
      aggregate: null,
      scalarAggregate: {
        selected: [
          {
            bucketStart: t0.toString(),
            sampleCount: 1,
            sum: 10,
            avg: 10,
            rate: 1,
            slope: null,
            hasReset: false,
          },
          {
            bucketStart: t1.toString(),
            sampleCount: 1,
            sum: 30,
            avg: 30,
            rate: 2,
            slope: 0.1,
            hasReset: false,
          },
        ],
        all: [
          {
            bucketStart: t0.toString(),
            sampleCount: 1,
            sum: 10,
            avg: 10,
            rate: 1,
            slope: null,
            hasReset: false,
          },
          {
            bucketStart: t1.toString(),
            sampleCount: 1,
            sum: 30,
            avg: 30,
            rate: 2,
            slope: 0.1,
            hasReset: false,
          },
        ],
      },
    })

    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const illustration: ResolvedIllustration = {
      version: 1,
      title: 'Request rate spike',
      mode: 'stack',
      blocks: [
        {
          id: 'm1',
          kind: 'metric_chart',
          status: 'ok',
          summary: 'http.server.requests',
          overlay: { view: 'rate' },
          metricChart: {
            metricRef: 'metric-sum-1',
            name: 'http.server.requests',
            unit: '1',
            metricType: 'Sum',
            aggregationTemporality: 'Cumulative',
            isMonotonic: true,
            serviceName: 'checkout',
            seriesCount: 1,
            visibleSeriesCount: 1,
            datapointCount: 2,
            encoding: 'arrow-ipc-base64',
            metricFrame: encodeBase64(
              new Uint8Array(tableToIPC(metricTable, 'stream'))
            ),
            aggregateFrame: encodeBase64(
              new Uint8Array(tableToIPC(aggTable, 'stream'))
            ),
          },
        },
      ],
    }

    render(McpCanvasApp, {
      props: {
        initialIllustration: illustration,
        onAttachedContextsChange,
      },
    })

    const header = await screen.findByRole('region', { name: 'Metric chart' })
    expect(within(header).getByText('http.server.requests')).toBeInTheDocument()
    const valuesTab = within(header).getByRole('tab', { name: 'Values' })
    const rateTab = within(header).getByRole('tab', { name: 'Rate' })
    expect(rateTab).toHaveAttribute('aria-selected', 'true')
    expect(valuesTab).toHaveAttribute('aria-selected', 'false')

    // Focus the chart and press Enter to pin a reading into the docked DetailBubble
    const surface = await screen.findByRole('application', {
      name: 'Metric time series chart',
    })
    await fireEvent.focus(surface)
    await tick()
    await fireEvent.keyDown(surface, { key: 'Enter' })

    const detail = await screen.findByRole('region', {
      name: 'Selected chart reading',
    })
    expect(detail).toHaveClass('mcp-metric-detail')
    expect(document.querySelector('.chart-selection-legend')).toBeNull()

    const addBtn = within(detail).getByRole('button', {
      name: 'Add reading to chat',
    })
    expect(addBtn).toHaveAttribute('aria-pressed', 'false')
    const initialSvg = addBtn.querySelector('svg')?.innerHTML
    await fireEvent.click(addBtn)

    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.label).toContain('http.server.requests')
    expect(latestAttached[0]?.text).toContain('Metric: http.server.requests')
    expect(latestAttached[0]?.text).toContain('View: rate')

    const removeBtn = within(detail).getByRole('button', {
      name: 'Remove reading from chat',
    })
    expect(removeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(removeBtn.querySelector('svg')?.innerHTML).not.toBe(initialSvg)

    await fireEvent.click(removeBtn)
    expect(latestAttached).toHaveLength(0)
    expect(
      within(detail).getByRole('button', { name: 'Add reading to chat' })
    ).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Close selection details' })
    )
    expect(
      screen.queryByRole('region', { name: 'Selected chart reading' })
    ).toBeNull()
  })

  it('renders Histogram metric_chart with Heatmap and Histogram tabs opening directly on Histogram', async () => {
    const t0 = 1_700_000_000_000_000_000n
    const t1 = 1_700_000_010_000_000_000n
    const quantiles = { '0.5': 30, '0.95': 80, '0.99': 88 }
    const bucket = {
      timestamp: t1.toString(),
      startTime: t0.toString(),
      count: '6',
      sum: 210,
      min: 5,
      max: 90,
      explicitBounds: [10, 50, 100],
      bucketCounts: ['1', '3', '2', '0'],
      quantiles,
    }
    const metricTable = telemetryDataset('getMetricView', {
      metricRef: 'metric-hist-1',
      name: 'http.server.duration',
      description: 'HTTP latency histogram',
      unit: 'ms',
      metricType: 'Histogram',
      aggregationTemporalityCode: 2,
      lastSeenNs: t1.toString(),
      datapointCount: 1,
      resource: {
        attributes: [
          {
            key: 'service.name',
            value: { kind: 'string', value: 'checkout' },
          },
        ],
      },
      scope: { name: 'http', version: '1.0' },
      window: {
        requested: { startNs: t0.toString(), endNs: t1.toString() },
        effective: { startNs: t0.toString(), endNs: t1.toString() },
      },
      timeseries: [
        {
          seriesRef: 'hist-series-1',
          attributes: [],
          datapointCount: 1,
          lastSeenNs: t1.toString(),
          datapoints: [
            {
              id: 'hdp-1',
              metricType: 'Histogram',
              timestamp: t1.toString(),
              startTime: t0.toString(),
              flags: 0,
              valueType: 'Empty',
              aggregationTemporalityCode: 2,
              count: '6',
              sum: 210,
              min: 5,
              max: 90,
              explicitBounds: [10, 50, 100],
              bucketCounts: ['1', '3', '2', '0'],
              quantiles,
            },
          ],
          stats: null,
          rateStats: null,
          views: null,
          sparkline: null,
        },
      ],
    })
    const aggTable = telemetryDataset('getMetricAggregateView', {
      aggregate: [bucket],
      scalarAggregate: null,
    })
    const summaryTable = telemetryDataset('getMetricAggregateView', {
      aggregate: [bucket],
      scalarAggregate: null,
    })

    const illustration: ResolvedIllustration = {
      version: 1,
      title: 'Checkout latency distribution',
      mode: 'stack',
      blocks: [
        {
          id: 'h1',
          kind: 'metric_chart',
          status: 'ok',
          summary: 'http.server.duration',
          overlay: { view: 'histogram' },
          metricChart: {
            metricRef: 'metric-hist-1',
            name: 'http.server.duration',
            unit: 'ms',
            metricType: 'Histogram',
            aggregationTemporality: 'Cumulative',
            serviceName: 'checkout',
            seriesCount: 1,
            visibleSeriesCount: 1,
            datapointCount: 1,
            encoding: 'arrow-ipc-base64',
            metricFrame: encodeBase64(
              new Uint8Array(tableToIPC(metricTable, 'stream'))
            ),
            aggregateFrame: encodeBase64(
              new Uint8Array(tableToIPC(aggTable, 'stream'))
            ),
            aggregateSummaryFrame: encodeBase64(
              new Uint8Array(tableToIPC(summaryTable, 'stream'))
            ),
          },
        },
      ],
    }

    render(McpCanvasApp, {
      props: {
        initialIllustration: illustration,
      },
    })

    const header = await screen.findByRole('region', { name: 'Metric chart' })
    expect(within(header).getByText('http.server.duration')).toBeInTheDocument()
    const heatmapTab = within(header).getByRole('tab', { name: 'Heatmap' })
    const histogramTab = within(header).getByRole('tab', { name: 'Histogram' })
    expect(histogramTab).toHaveAttribute('aria-selected', 'true')
    expect(heatmapTab).toHaveAttribute('aria-selected', 'false')

    // When onAttachedContextsChange is absent, attach controls stay hidden
    expect(
      screen.queryByRole('button', { name: 'Add reading to chat' })
    ).toBeNull()
  })

  it('validates eval block payloads and eval case inspect results at runtime', () => {
    expect(
      isEvalCaseInspectResult({
        runIds: ['run-1'],
        caseId: 'case-1',
        encoding: 'arrow-ipc-base64',
        caseFrame: 'abc',
      })
    ).toBe(true)
    expect(
      isEvalCaseInspectResult({
        runIds: [123],
        caseId: 'case-1',
        encoding: 'arrow-ipc-base64',
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Eval panel',
        mode: 'tabs',
        blocks: [
          {
            id: 'p1',
            kind: 'eval_pareto',
            status: 'ok',
            summary: '2 runs',
            evalPareto: {
              runCount: 2,
              datasets: ['bench-a'],
              encoding: 'arrow-ipc-base64',
              runsFrame: 'abc',
            },
          },
          {
            id: 't1',
            kind: 'eval_run_tree',
            status: 'ok',
            summary: '1 run',
            evalRunTree: {
              baseRunId: 'run-1',
              encoding: 'arrow-ipc-base64',
              runFrames: [{ runId: 'run-1', frame: 'abc' }],
            },
          },
          {
            id: 's1',
            kind: 'eval_step_chart',
            status: 'ok',
            summary: 'case-1',
            evalStepChart: {
              runIds: ['run-1'],
              caseId: 'case-1',
              encoding: 'arrow-ipc-base64',
              caseFrame: 'abc',
            },
          },
        ],
      })
    ).toBe(true)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid eval block',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-1',
            kind: 'eval_run_tree',
            status: 'ok',
            summary: 'missing runFrames',
            evalRunTree: {
              baseRunId: 'run-1',
              encoding: 'arrow-ipc-base64',
            },
          },
        ],
      })
    ).toBe(false)
  })

  it('uses eval-specific fallback tab labels instead of Trace N', () => {
    const runsFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalRunSummariesTable([
            {
              id: 'run-1',
              evaluation: 'bench-alpha',
              name: 'sonnet-run',
              source: 'harbor',
              model: 'claude-sonnet-4-6',
              observedTimestamp: 1_700_000_000_000_000_000n,
              duration: 12_000_000_000n,
              totalTokens: 1_200n,
              totalCost: 0.12,
              costCurrency: 'USD',
              caseCount: 2,
              resultCount: 2,
              passedCount: 2,
              failedCount: 0,
              hasPassRule: true,
              hasError: false,
              passRate: 1,
              toolCallCount: 1,
              hasToolError: false,
            },
          ]),
          'stream'
        )
      )
    )
    const illustration: ResolvedIllustration = {
      version: 1,
      title: 'Eval tabs',
      mode: 'tabs',
      blocks: [
        {
          id: 'ep',
          kind: 'eval_pareto',
          status: 'ok',
          summary: 'overview',
          evalPareto: {
            runCount: 1,
            datasets: ['bench-alpha'],
            encoding: 'arrow-ipc-base64',
            runsFrame,
          },
        },
        {
          id: 'er',
          kind: 'eval_run_tree',
          status: 'empty',
          summary: 'empty run',
          notice: 'No run rows',
        },
        {
          id: 'es',
          kind: 'eval_step_chart',
          status: 'empty',
          summary: 'empty case',
          notice: 'No step rows',
        },
      ],
    }

    render(McpCanvasApp, { props: { initialIllustration: illustration } })
    const tablist = screen.getByRole('tablist', { name: 'Eval tabs' })
    expect(
      within(tablist).getByRole('tab', { name: 'bench-alpha' })
    ).toBeInTheDocument()
    expect(
      within(tablist).getByRole('tab', { name: 'Eval run 2' })
    ).toBeInTheDocument()
    expect(
      within(tablist).getByRole('tab', { name: 'Eval steps 3' })
    ).toBeInTheDocument()
    expect(within(tablist).queryByRole('tab', { name: /Trace / })).toBeNull()
  })

  it('renders eval_pareto with static-dot family filtering and docked run detail attach toggle', async () => {
    const runsTable = evalRunSummariesTable([
      {
        id: 'run-claude',
        evaluation: 'orca-bench',
        name: 'sonnet-v2',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_100_000_000_000n,
        duration: 45_000_000_000n,
        totalTokens: 12_000n,
        totalCost: 0.25,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 3,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        passRate: 0.75,
        passAt1: 0.75,
        passPowK: 0.75,
        passAtK: 0.75,
        toolCallCount: 4,
        hasToolError: false,
      },
      {
        id: 'run-gpt',
        evaluation: 'orca-bench',
        name: 'gpt-baseline',
        source: 'harbor',
        model: 'gpt-4o',
        observedTimestamp: 1_700_000_200_000_000_000n,
        duration: 30_000_000_000n,
        totalTokens: 9_000n,
        totalCost: 0.18,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 2,
        failedCount: 2,
        hasPassRule: true,
        hasError: false,
        passRate: 0.5,
        passAt1: 0.5,
        passPowK: 0.5,
        passAtK: 0.5,
        toolCallCount: 2,
        hasToolError: false,
      },
      {
        id: 'run-excluded',
        evaluation: 'orca-bench',
        name: 'excluded-run',
        source: 'harbor',
        model: 'gemini-2.5-pro',
        observedTimestamp: 1_700_000_300_000_000_000n,
        duration: 10_000_000_000n,
        totalTokens: 3_000n,
        totalCost: 0.05,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 4,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        passRate: 1,
        toolCallCount: 1,
        hasToolError: false,
      },
    ])
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Pareto overview',
          mode: 'stack',
          blocks: [
            {
              id: 'pareto-1',
              kind: 'eval_pareto',
              status: 'ok',
              summary: '2 runs',
              overlay: {
                yMetric: 'passPowK',
                xMetric: 'tokens',
                xScaleMode: 'linear',
                highlightRunIds: ['run-claude'],
                baseRunId: 'run-claude',
              },
              evalPareto: {
                runCount: 2,
                datasets: ['orca-bench'],
                runIds: ['run-claude', 'run-gpt'],
                encoding: 'arrow-ipc-base64',
                runsFrame: encodeBase64(
                  new Uint8Array(tableToIPC(runsTable, 'stream'))
                ),
              },
            },
          ],
        },
        onAttachedContextsChange,
      },
    })

    const header = await screen.findByRole('region', {
      name: 'Evaluation Pareto overview',
    })
    expect(within(header).getByText('orca-bench')).toBeInTheDocument()
    expect(within(header).getByText('[2 runs]')).toBeInTheDocument()
    expect(container.querySelector('.series-colour-edit')).toBeNull()

    const families = screen.getByRole('group', { name: 'Model families' })
    expect(
      within(families).getByRole('button', { name: /Claude/i })
    ).toBeTruthy()
    expect(within(families).getByRole('button', { name: /GPT/i })).toBeTruthy()
    expect(
      within(families).queryByRole('button', { name: /Gemini/i })
    ).toBeNull()

    const claudeBtn = within(families).getByRole('button', { name: /Claude/i })
    const gptBtn = within(families).getByRole('button', { name: /GPT/i })

    await fireEvent.mouseEnter(gptBtn)
    expect(
      container.querySelector('[data-scatter-run-id="run-claude"]')
    ).toHaveAttribute('data-dimmed', 'true')
    expect(
      container.querySelector('[data-scatter-run-id="run-gpt"]')
    ).not.toHaveAttribute('data-dimmed', 'true')
    await fireEvent.mouseLeave(gptBtn)
    expect(
      container.querySelector('[data-scatter-run-id="run-claude"]')
    ).not.toHaveAttribute('data-dimmed', 'true')
    expect(
      container.querySelector('[data-scatter-run-id="run-gpt"]')
    ).toHaveAttribute('data-dimmed', 'true')

    await fireEvent.click(claudeBtn)
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'false')
    expect(
      container.querySelector('[data-scatter-run-id="run-gpt"]')
    ).toBeNull()

    await fireEvent.click(gptBtn)
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'false')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')

    await fireEvent.click(claudeBtn, { metaKey: true })
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')

    await fireEvent.click(gptBtn, { ctrlKey: true })
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(claudeBtn, { metaKey: true })
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')

    const dot = container.querySelector('[data-scatter-run-id="run-claude"]')
    expect(dot).toBeTruthy()
    await fireEvent.click(dot!)

    const detail = await screen.findByRole('region', {
      name: 'Selected run details',
    })
    expect(within(detail).getByText('sonnet-v2')).toBeInTheDocument()
    expect(within(detail).getByText('75.0%')).toBeInTheDocument()
    expect(within(detail).getByText('$0.2500')).toBeInTheDocument()
    expect(within(detail).getByText('run-claude')).toBeInTheDocument()

    const attachBtn = within(detail).getByRole('button', {
      name: 'Add run to chat',
    })
    await fireEvent.click(attachBtn)
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.text).toContain('runId: run-claude')
    expect(
      within(detail).getByRole('button', { name: 'Remove run from chat' })
    ).toHaveAttribute('aria-pressed', 'true')

    const gptDot = container.querySelector('[data-scatter-run-id="run-gpt"]')
    expect(gptDot).toBeTruthy()
    await fireEvent.click(gptDot!)
    expect(
      container.querySelector('[data-scatter-active-ring-run-id="run-gpt"]')
    ).toBeTruthy()
    expect(
      container.querySelector('[data-scatter-active-ring-run-id="run-claude"]')
    ).toBeNull()
    expect(gptDot?.previousElementSibling).not.toHaveAttribute(
      'data-dimmed',
      'true'
    )
  })

  it('keeps baseRunId undimmed in compare mode when omitted from highlightRunIds and disables brush without callback', async () => {
    const runsTable = evalRunSummariesTable([
      {
        id: 'run-claude',
        evaluation: 'orca-bench',
        name: 'sonnet-v2',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_100_000_000_000n,
        duration: 20_000_000_000n,
        totalTokens: 12_000n,
        totalCost: 0.25,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 3,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        passRate: 0.75,
        toolCallCount: 4,
        hasToolError: false,
      },
      {
        id: 'run-gpt',
        evaluation: 'orca-bench',
        name: 'gpt-baseline',
        source: 'harbor',
        model: 'gpt-4o',
        observedTimestamp: 1_700_000_200_000_000_000n,
        duration: 30_000_000_000n,
        totalTokens: 9_000n,
        totalCost: 0.18,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 2,
        failedCount: 2,
        hasPassRule: true,
        hasError: false,
        passRate: 0.5,
        toolCallCount: 2,
        hasToolError: false,
      },
    ])

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Base undimmed check',
          mode: 'stack',
          blocks: [
            {
              id: 'pareto-base',
              kind: 'eval_pareto',
              status: 'ok',
              summary: '2 runs',
              overlay: {
                yMetric: 'passAt1',
                xMetric: 'tokens',
                xScaleMode: 'linear',
                baseRunId: 'run-claude',
                highlightRunIds: ['run-gpt'],
              },
              evalPareto: {
                runCount: 2,
                datasets: ['orca-bench'],
                runIds: ['run-claude', 'run-gpt'],
                encoding: 'arrow-ipc-base64',
                runsFrame: encodeBase64(
                  new Uint8Array(tableToIPC(runsTable, 'stream'))
                ),
              },
            },
          ],
        },
      },
    })

    await screen.findByRole('region', { name: 'Evaluation Pareto overview' })
    const baseDot = container.querySelector(
      '[data-scatter-run-id="run-claude"]'
    )
    expect(baseDot).toBeTruthy()
    expect(baseDot?.previousElementSibling).not.toHaveAttribute(
      'data-dimmed',
      'true'
    )
    expect(container.querySelector('.lc-brush-context')).toBeNull()

    await fireEvent.click(baseDot!)
    const detail = await screen.findByRole('region', {
      name: 'Selected run details',
    })
    expect(within(detail).getByText('sonnet-v2')).toBeInTheDocument()
    expect(within(detail).getByText('run-claude')).toBeInTheDocument()
  })

  it('renders eval_run_tree without trace links, lazily loads steps on expand, and attaches detail', async () => {
    resetEvalCollapseStoreForTests()
    const runTable = evalRunViewTable({
      run: {
        id: 'run-tree-1',
        evaluation: 'orca-bench',
        name: 'sonnet-tree',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_000_000_000_000n,
        caseCount: 2,
        resultCount: 2,
        passedCount: 1,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        primaryMetricName: 'reward',
        primaryMetricMean: 0.5,
        toolCallCount: 1,
        hasToolError: false,
        traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      },
      comparableRunIDs: [],
      graders: ['reward'],
      cases: [
        {
          id: 'case-pass',
          sourceCaseID: 'case-pass',
          ordinal: 0,
          name: 'Passing case',
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
        {
          id: 'case-fail',
          sourceCaseID: 'case-fail',
          ordinal: 1,
          name: 'Failing checkout case',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      results: [
        {
          id: 'res-pass',
          caseID: 'case-pass',
          ordinal: 0,
          status: 'passed',
          hasError: false,
          stepCount: 1,
          turnCount: 1,
          toolCallCount: 0,
          hasToolError: false,
        },
        {
          id: 'res-fail',
          caseID: 'case-fail',
          ordinal: 0,
          status: 'failed',
          hasError: true,
          errorMessage: 'Tool timeout',
          duration: 2_500_000_000n,
          totalTokens: 1_400n,
          cost: 0.04,
          costCurrency: 'USD',
          traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
          stepCount: 1,
          turnCount: 1,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      grades: [
        {
          id: 'g-pass',
          resultID: 'res-pass',
          caseID: 'case-pass',
          name: 'reward',
          score: 1,
          passed: true,
        },
        {
          id: 'g-fail',
          resultID: 'res-fail',
          caseID: 'case-fail',
          name: 'reward',
          score: 0,
          passed: false,
        },
      ],
      steps: [],
    })

    const caseDetailBase64 = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalCaseDetailTable({
            case: {
              id: 'case-fail',
              sourceCaseID: 'case-fail',
              ordinal: 1,
              name: 'Failing checkout case',
              metadata: { kind: 'empty', value: null },
            },
            runs: [
              {
                runID: 'run-tree-1',
                evaluation: 'orca-bench',
                name: 'sonnet-tree',
                source: 'harbor',
                model: 'claude-sonnet-4-6',
                observedTimestamp: 1_700_000_000_000_000_000n,
                costCurrency: 'USD',
                caseFound: true,
                caseID: 'case-fail',
                caseOrdinal: 1,
                caseName: 'Failing checkout case',
                hasError: true,
                toolCallCount: 1,
                hasToolError: true,
              },
            ],
            results: [
              {
                runID: 'run-tree-1',
                id: 'res-fail',
                caseID: 'case-fail',
                ordinal: 0,
                status: 'failed',
                hasError: true,
                errorMessage: 'Tool timeout',
                duration: 2_500_000_000n,
                totalTokens: 1_400n,
                cost: 0.04,
                costCurrency: 'USD',
                traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
                toolCallCount: 1,
                hasToolError: true,
              },
            ],
            grades: [
              {
                runID: 'run-tree-1',
                id: 'g-fail',
                resultID: 'res-fail',
                caseID: 'case-fail',
                name: 'reward',
                score: 0,
                passed: false,
              },
            ],
            steps: [
              {
                runID: 'run-tree-1',
                id: 'step-lazy-1',
                resultID: 'res-fail',
                caseID: 'case-fail',
                ordinal: 0,
                kind: 'tool',
                name: 'sql_query',
                status: 'error',
                hasError: true,
                errorMessage: 'Connection refused',
                duration: 800_000_000n,
                totalTokens: 400n,
                cost: 0.01,
                costCurrency: 'USD',
                traceId: 'cccccccccccccccccccccccccccccccc',
                toolCallCount: 1,
              },
            ],
          }),
          'stream'
        )
      )
    )

    const onInspectEvalCase = vi.fn(
      async (
        runIds: string[],
        caseId: string
      ): Promise<EvalCaseInspectResult | null> => ({
        runIds,
        caseId,
        encoding: 'arrow-ipc-base64',
        caseFrame: caseDetailBase64,
      })
    )

    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Failed cases',
          mode: 'stack',
          blocks: [
            {
              id: 'tree-1',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '1 failed case',
              overlay: { failedOnly: true },
              evalRunTree: {
                baseRunId: 'run-tree-1',
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-tree-1',
                    frame: encodeBase64(
                      new Uint8Array(tableToIPC(runTable, 'stream'))
                    ),
                  },
                ],
              },
            },
          ],
        },
        onInspectEvalCase,
        onAttachedContextsChange,
      },
    })

    await waitFor(() => {
      expect(screen.getByText('Failing checkout case')).toBeInTheDocument()
    })
    expect(screen.queryByText('Passing case')).toBeNull()
    expect(container.querySelector('.telemetry-icon-link')).toBeNull()

    const caseRow = container.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-fail"]'
    )
    expect(caseRow).toBeTruthy()
    const expandBtn = within(caseRow!).getByRole('button', {
      name: /Expand/i,
    })
    await fireEvent.click(expandBtn)

    await waitFor(() => {
      expect(onInspectEvalCase).toHaveBeenCalledTimes(1)
      expect(onInspectEvalCase).toHaveBeenCalledWith(
        ['run-tree-1'],
        'case-fail'
      )
      expect(screen.getByText('sql_query')).toBeInTheDocument()
    })

    // Collapse and re-expand uses the in-memory cache with zero extra RPC calls
    await fireEvent.click(
      within(caseRow!).getByRole('button', { name: /Collapse/i })
    )
    await fireEvent.click(
      within(caseRow!).getByRole('button', { name: /Expand/i })
    )
    expect(onInspectEvalCase).toHaveBeenCalledTimes(1)

    await fireEvent.click(screen.getByText('sql_query'))
    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    expect(within(detail).getByText('sql_query')).toBeInTheDocument()
    expect(within(detail).getByText('· 1')).toBeInTheDocument()
    expect(within(detail).queryByText(/Step 1/)).toBeNull()
    expect(within(detail).getByText('Connection refused')).toBeInTheDocument()
    expect(within(detail).getByText('step-lazy-1')).toBeInTheDocument()

    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Add step to chat' })
    )
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.text).toContain('stepId: step-lazy-1')
  })

  it('renders eval_run_tree compare mode filtered by overlay.outcomes with zero trace links', async () => {
    resetEvalCollapseStoreForTests()
    const makeRun = (
      id: string,
      name: string,
      regressedPassed: boolean,
      improvedPassed: boolean
    ) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalRunViewTable({
              run: {
                id,
                evaluation: 'orca-bench',
                name,
                source: 'harbor',
                observedTimestamp: 1_700_000_000_000_000_000n,
                caseCount: 2,
                resultCount: 2,
                passedCount:
                  (regressedPassed ? 1 : 0) + (improvedPassed ? 1 : 0),
                failedCount:
                  (regressedPassed ? 0 : 1) + (improvedPassed ? 0 : 1),
                hasPassRule: true,
                hasError: false,
                toolCallCount: 0,
                hasToolError: false,
                traceId: 'dddddddddddddddddddddddddddddddd',
              },
              comparableRunIDs: [],
              graders: ['reward'],
              cases: [
                {
                  id: `${id}-reg`,
                  sourceCaseID: 'case-reg',
                  compareKey: 'case-reg',
                  ordinal: 0,
                  name: 'Regressed case',
                  hasError: !regressedPassed,
                  toolCallCount: 0,
                  hasToolError: false,
                },
                {
                  id: `${id}-imp`,
                  sourceCaseID: 'case-imp',
                  compareKey: 'case-imp',
                  ordinal: 1,
                  name: 'Improved case',
                  hasError: !improvedPassed,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              results: [
                {
                  id: `${id}-r-reg`,
                  caseID: `${id}-reg`,
                  ordinal: 0,
                  status: regressedPassed ? 'passed' : 'failed',
                  hasError: !regressedPassed,
                  traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
                  stepCount: 0,
                  toolCallCount: 0,
                  hasToolError: false,
                },
                {
                  id: `${id}-r-imp`,
                  caseID: `${id}-imp`,
                  ordinal: 0,
                  status: improvedPassed ? 'passed' : 'failed',
                  hasError: !improvedPassed,
                  stepCount: 0,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              grades: [
                {
                  id: `${id}-g-reg`,
                  resultID: `${id}-r-reg`,
                  caseID: `${id}-reg`,
                  name: 'reward',
                  score: regressedPassed ? 1 : 0,
                  passed: regressedPassed,
                },
                {
                  id: `${id}-g-imp`,
                  resultID: `${id}-r-imp`,
                  caseID: `${id}-imp`,
                  name: 'reward',
                  score: improvedPassed ? 1 : 0,
                  passed: improvedPassed,
                },
              ],
              steps: [],
            }),
            'stream'
          )
        )
      )

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Regression comparison',
          mode: 'stack',
          blocks: [
            {
              id: 'cmp-1',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '2 runs compared',
              overlay: { outcomes: ['regressed'] },
              evalRunTree: {
                baseRunId: 'run-base',
                compareRunIds: ['run-target'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-base',
                    frame: makeRun('run-base', 'base', true, false),
                  },
                  {
                    runId: 'run-target',
                    frame: makeRun('run-target', 'target', false, true),
                  },
                ],
              },
            },
          ],
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByText('Regressed case')).toBeInTheDocument()
    })
    expect(screen.queryByText('Improved case')).toBeNull()
    expect(container.querySelector('.telemetry-icon-link')).toBeNull()
  })

  it('shows the clicked tool turn row label and kind instead of the paired model step in compare mode', async () => {
    resetEvalCollapseStoreForTests()
    const makeRun = (
      id: string,
      name: string,
      model: string,
      passed: boolean
    ) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalRunViewTable({
              run: {
                id,
                evaluation: 'orca-bench',
                name,
                source: 'harbor',
                model,
                observedTimestamp: 1_700_000_000_000_000_000n,
                caseCount: 1,
                resultCount: 1,
                passedCount: passed ? 1 : 0,
                failedCount: passed ? 0 : 1,
                hasPassRule: true,
                hasError: !passed,
                toolCallCount: 1,
                hasToolError: !passed,
                traceId: '11111111111111111111111111111111',
              },
              comparableRunIDs: [],
              graders: ['reward'],
              cases: [
                {
                  id: `${id}-case`,
                  sourceCaseID: 'case-pair',
                  compareKey: 'case-pair',
                  ordinal: 0,
                  name: 'Paired turn case',
                  hasError: !passed,
                  toolCallCount: 1,
                  hasToolError: !passed,
                },
              ],
              results: [
                {
                  id: `${id}-res`,
                  caseID: `${id}-case`,
                  ordinal: 0,
                  status: passed ? 'passed' : 'failed',
                  hasError: !passed,
                  stepCount: 2,
                  turnCount: 1,
                  toolCallCount: 1,
                  hasToolError: !passed,
                },
              ],
              grades: [
                {
                  id: `${id}-grade`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  name: 'reward',
                  score: passed ? 1 : 0,
                  passed,
                },
              ],
              steps: [
                {
                  id: `${id}-model`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  ordinal: 0,
                  kind: 'model',
                  name: 'openai/gpt-5-mini',
                  status: 'ok',
                  hasError: false,
                  duration: 900_000_000n,
                  totalTokens: 500n,
                  cost: 0.01,
                  costCurrency: 'USD',
                  toolCallCount: 1,
                },
                {
                  id: `${id}-tool`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  turnStepID: `${id}-model`,
                  ordinal: 1,
                  kind: 'tool',
                  name: 'read_file',
                  status: passed ? 'ok' : 'error',
                  hasError: !passed,
                  duration: 200_000_000n,
                  toolCallCount: 1,
                },
              ],
            }),
            'stream'
          )
        )
      )

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Turn row detail check',
          mode: 'stack',
          blocks: [
            {
              id: 'cmp-turn',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '2 runs compared',
              evalRunTree: {
                baseRunId: 'run-base',
                compareRunIds: ['run-target'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-base',
                    frame: makeRun(
                      'run-base',
                      'orca-claude-sonnet',
                      'claude-sonnet-4-6',
                      true
                    ),
                  },
                  {
                    runId: 'run-target',
                    frame: makeRun(
                      'run-target',
                      'orca-gpt5-mini',
                      'openai/gpt-5-mini',
                      false
                    ),
                  },
                ],
              },
            },
          ],
        },
      },
    })

    await waitFor(() => {
      expect(screen.getByText('Paired turn case')).toBeInTheDocument()
    })

    const caseRow = screen.getByText('Paired turn case').closest('tr')
    expect(caseRow).toBeTruthy()
    const caseExpand = within(caseRow!).queryByRole('button', {
      name: /Expand/i,
    })
    if (caseExpand) {
      await fireEvent.click(caseExpand)
    }

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const targetRunRow = await waitFor(() => {
      const row = within(grid).getByText('orca-gpt5-mini').closest('tr')
      expect(row).toBeTruthy()
      return row!
    })
    const runExpand = within(targetRunRow).queryByRole('button', {
      name: /Expand/i,
    })
    if (runExpand) {
      await fireEvent.click(runExpand)
    }

    const toolLabel = await screen.findByText('read_file')
    await fireEvent.click(toolLabel)

    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    expect(within(detail).getByText('read_file')).toBeInTheDocument()
    expect(within(detail).getByText('tool')).toBeInTheDocument()
    expect(within(detail).getByText('· 1')).toBeInTheDocument()
    expect(within(detail).queryByText('openai/gpt-5-mini')).toBeNull()
    expect(within(detail).queryByText(/Step 1/)).toBeNull()
    expect(within(detail).getByText('run-target-tool')).toBeInTheDocument()
  })

  it('assigns distinct per-run colours with no Family/Run toggle and shows coloured family icons', async () => {
    const runsTable = evalRunSummariesTable([
      {
        id: 'qwen-a',
        evaluation: 'orca-bench',
        name: 'qwen3-8b',
        source: 'harbor',
        model: 'qwen/qwen3-8b',
        observedTimestamp: 1_700_000_100_000_000_000n,
        duration: 20_000_000_000n,
        totalTokens: 5_000n,
        totalCost: 0.05,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 2,
        failedCount: 2,
        hasPassRule: true,
        hasError: false,
        passRate: 0.5,
        toolCallCount: 2,
        hasToolError: false,
      },
      {
        id: 'qwen-b',
        evaluation: 'orca-bench',
        name: 'qwen3-32b',
        source: 'harbor',
        model: 'qwen/qwen3-32b',
        observedTimestamp: 1_700_000_200_000_000_000n,
        duration: 30_000_000_000n,
        totalTokens: 9_000n,
        totalCost: 0.12,
        costCurrency: 'USD',
        caseCount: 4,
        resultCount: 4,
        passedCount: 3,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        passRate: 0.75,
        toolCallCount: 3,
        hasToolError: false,
      },
    ])

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Qwen runs',
          mode: 'stack',
          blocks: [
            {
              id: 'pareto-qwen',
              kind: 'eval_pareto',
              status: 'ok',
              summary: '2 runs',
              evalPareto: {
                runCount: 2,
                datasets: ['orca-bench'],
                runIds: ['qwen-a', 'qwen-b'],
                encoding: 'arrow-ipc-base64',
                runsFrame: encodeBase64(
                  new Uint8Array(tableToIPC(runsTable, 'stream'))
                ),
              },
            },
          ],
        },
      },
    })

    await screen.findByRole('region', { name: 'Evaluation Pareto overview' })
    expect(screen.queryByRole('group', { name: 'Colour mode' })).toBeNull()

    const legend = screen.getByRole('group', { name: 'Model families' })
    expect(legend.querySelector('svg[color]')).toBeTruthy()

    const dotA = container
      .querySelector('[data-scatter-run-id="qwen-a"]')
      ?.previousElementSibling?.getAttribute('fill')
    const dotB = container
      .querySelector('[data-scatter-run-id="qwen-b"]')
      ?.previousElementSibling?.getAttribute('fill')
    expect(dotA).toBeTruthy()
    expect(dotB).toBeTruthy()
    expect(dotA).not.toBe(dotB)
  })

  it('renders tinted multi-run comparison rows for selected compare case and multi-run step slot', async () => {
    resetEvalCollapseStoreForTests()
    const makeRun = (
      id: string,
      name: string,
      model: string,
      score: number,
      passed: boolean
    ) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalRunViewTable({
              run: {
                id,
                evaluation: 'orca-bench',
                name,
                source: 'harbor',
                model,
                observedTimestamp: 1_700_000_000_000_000_000n,
                caseCount: 1,
                resultCount: 1,
                passedCount: passed ? 1 : 0,
                failedCount: passed ? 0 : 1,
                hasPassRule: true,
                hasError: !passed,
                toolCallCount: 1,
                hasToolError: !passed,
              },
              comparableRunIDs: [],
              graders: ['reward'],
              cases: [
                {
                  id: `${id}-case`,
                  sourceCaseID: 'case-rows',
                  compareKey: 'case-rows',
                  ordinal: 0,
                  name: 'Tinted verdict case',
                  hasError: !passed,
                  toolCallCount: 1,
                  hasToolError: !passed,
                },
              ],
              results: [
                {
                  id: `${id}-res`,
                  caseID: `${id}-case`,
                  ordinal: 0,
                  status: passed ? 'passed' : 'failed',
                  hasError: !passed,
                  cost: passed ? 0.02 : 0.05,
                  costCurrency: 'USD',
                  stepCount: 1,
                  turnCount: 1,
                  toolCallCount: 1,
                  hasToolError: !passed,
                },
              ],
              grades: [
                {
                  id: `${id}-grade`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  name: 'reward',
                  score,
                  passed,
                },
              ],
              steps: [],
            }),
            'stream'
          )
        )
      )

    const caseTable = evalCaseDetailTable({
      case: {
        id: 'case-rows',
        sourceCaseID: 'case-rows',
        ordinal: 0,
        name: 'Tinted step case',
        metadata: { kind: 'empty', value: null },
      },
      runs: [
        {
          runID: 'run-base',
          evaluation: 'orca-bench',
          name: 'claude-base',
          source: 'harbor',
          model: 'claude-sonnet-4-6',
          observedTimestamp: 1_700_000_000_000_000_000n,
          costCurrency: 'USD',
          caseFound: true,
          caseID: 'run-base-case',
          caseOrdinal: 0,
          caseName: 'Tinted step case',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          runID: 'run-target',
          evaluation: 'orca-bench',
          name: 'gpt-target',
          source: 'harbor',
          model: 'gpt-5',
          observedTimestamp: 1_700_000_000_000_000_000n,
          costCurrency: 'USD',
          caseFound: true,
          caseID: 'run-target-case',
          caseOrdinal: 0,
          caseName: 'Tinted step case',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      results: [
        {
          runID: 'run-base',
          id: 'res-b',
          caseID: 'run-base-case',
          status: 'passed',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          runID: 'run-target',
          id: 'res-t',
          caseID: 'run-target-case',
          status: 'failed',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      grades: [],
      steps: [
        {
          runID: 'run-base',
          id: 'step-b1',
          resultID: 'res-b',
          caseID: 'run-base-case',
          ordinal: 0,
          kind: 'tool',
          name: 'read_file',
          status: 'ok',
          hasError: false,
          totalTokens: 300n,
          cost: 0.01,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
        {
          runID: 'run-target',
          id: 'step-t1',
          resultID: 'res-t',
          caseID: 'run-target-case',
          ordinal: 0,
          kind: 'tool',
          name: 'bash',
          status: 'error',
          hasError: true,
          errorMessage: 'Exit code 1',
          totalTokens: 800n,
          cost: 0.03,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
      ],
    })

    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Multi-run tinted rows',
          mode: 'stack',
          blocks: [
            {
              id: 'cmp-rows',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '2 runs compared',
              evalRunTree: {
                baseRunId: 'run-base',
                compareRunIds: ['run-target'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-base',
                    frame: makeRun(
                      'run-base',
                      'claude-base',
                      'claude-sonnet-4-6',
                      1,
                      true
                    ),
                  },
                  {
                    runId: 'run-target',
                    frame: makeRun(
                      'run-target',
                      'gpt-target',
                      'gpt-5',
                      0,
                      false
                    ),
                  },
                ],
              },
            },
            {
              id: 'sc-rows',
              kind: 'eval_step_chart',
              status: 'ok',
              summary: '2 runs compared',
              overlay: { metric: 'tokens', activeStepIndex: 0 },
              evalStepChart: {
                runIds: ['run-base', 'run-target'],
                caseId: 'case-rows',
                encoding: 'arrow-ipc-base64',
                caseFrame: encodeBase64(
                  new Uint8Array(tableToIPC(caseTable, 'stream'))
                ),
              },
            },
          ],
        },
        onAttachedContextsChange,
      },
    })

    const caseLabel = await screen.findByText('Tinted verdict case')
    await fireEvent.click(caseLabel)
    const caseDetail = await screen.findByRole('region', {
      name: 'Selected case details',
    })
    const caseList = within(caseDetail).getByRole('list', {
      name: 'Run comparison',
    })
    const caseItems = within(caseList).getAllByRole('listitem')
    expect(caseItems).toHaveLength(2)
    expect(within(caseItems[0]!).getByText('claude-base')).toBeInTheDocument()
    expect(within(caseItems[0]!).getByText('· base')).toBeInTheDocument()
    expect(within(caseItems[1]!).getByText('gpt-target')).toBeInTheDocument()
    expect(within(caseItems[1]!).getByText('-1.00')).toBeInTheDocument()

    await fireEvent.click(
      within(caseDetail).getByRole('button', { name: 'Add case to chat' })
    )
    expect(latestAttached[0]?.text).toContain('claude-base (base)')
    expect(latestAttached[0]?.text).toContain('gpt-target')

    const stepDetail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    const stepList = within(stepDetail).getByRole('list', {
      name: 'Run comparison',
    })
    const stepItems = within(stepList).getAllByRole('listitem')
    expect(stepItems).toHaveLength(2)
    expect(within(stepItems[0]!).getByText('claude-base')).toBeInTheDocument()
    expect(within(stepItems[0]!).getAllByText('· base')).toHaveLength(1)
    expect(stepItems[0]!.textContent).not.toContain('· base · base')
    expect(within(stepItems[0]!).getByText('read_file')).toBeInTheDocument()
    expect(within(stepItems[1]!).getByText('bash')).toBeInTheDocument()
    expect(within(stepItems[1]!).getByText('+500')).toBeInTheDocument()
    expect(within(stepItems[1]!).getByText('Exit code 1')).toBeInTheDocument()

    await fireEvent.click(
      within(stepDetail).getByRole('button', { name: 'Add step to chat' })
    )
    expect(latestAttached).toHaveLength(2)
    expect(latestAttached[1]?.text).toContain('read_file')
    expect(latestAttached[1]?.text).toContain('bash')
    expect(latestAttached[1]?.text).toContain('Exit code 1')
  })

  it('switches the compare base run via OverviewCompareBasePicker and preserves the selected case row', async () => {
    resetEvalCollapseStoreForTests()
    const makeRun = (
      id: string,
      name: string,
      model: string,
      passed: boolean
    ) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalRunViewTable({
              run: {
                id,
                evaluation: 'orca-bench',
                name,
                source: 'harbor',
                model,
                observedTimestamp: 1_700_000_000_000_000_000n,
                caseCount: 1,
                resultCount: 1,
                passedCount: passed ? 1 : 0,
                failedCount: passed ? 0 : 1,
                hasPassRule: true,
                hasError: !passed,
                toolCallCount: 0,
                hasToolError: false,
              },
              comparableRunIDs: [],
              graders: ['reward'],
              cases: [
                {
                  id: `${id}-case`,
                  sourceCaseID: 'case-shared',
                  compareKey: 'case-shared',
                  ordinal: 0,
                  name: 'Shared switch case',
                  hasError: !passed,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              results: [
                {
                  id: `${id}-res`,
                  caseID: `${id}-case`,
                  ordinal: 0,
                  status: passed ? 'passed' : 'failed',
                  hasError: !passed,
                  stepCount: 0,
                  turnCount: 0,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              grades: [
                {
                  id: `${id}-grade`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  name: 'reward',
                  score: passed ? 1 : 0,
                  passed,
                },
              ],
              steps: [],
            }),
            'stream'
          )
        )
      )

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Compare base switch',
          mode: 'stack',
          blocks: [
            {
              id: 'cmp-base',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '2 runs compared',
              evalRunTree: {
                baseRunId: 'run-base',
                compareRunIds: ['run-target'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-base',
                    frame: makeRun(
                      'run-base',
                      'orca-claude-sonnet',
                      'claude-sonnet-4-6',
                      true
                    ),
                  },
                  {
                    runId: 'run-target',
                    frame: makeRun(
                      'run-target',
                      'orca-gpt5-mini',
                      'openai/gpt-5-mini',
                      false
                    ),
                  },
                ],
              },
            },
          ],
        },
      },
    })

    const caseLabel = await screen.findByText('Shared switch case')
    await fireEvent.click(caseLabel)
    const detail = await screen.findByRole('region', {
      name: 'Selected case details',
    })
    expect(within(detail).getByText('Shared switch case')).toBeInTheDocument()

    const baseTrigger = screen.getByRole('button', {
      name: 'Base orca-claude-sonnet',
    })
    await fireEvent.click(baseTrigger)
    const optionsGroup = screen.getByRole('group', { name: 'Base run options' })
    await fireEvent.click(
      within(optionsGroup).getByRole('button', { name: 'orca-gpt5-mini' })
    )

    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Base orca-gpt5-mini' })
      ).toBeInTheDocument()
    })
    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const promotedRow = within(grid).getByText('orca-gpt5-mini').closest('tr')
    expect(promotedRow).toBeTruthy()
    expect(within(promotedRow!).getByText('· base')).toBeInTheDocument()

    const keptDetail = screen.getByRole('region', {
      name: 'Selected case details',
    })
    expect(
      within(keptDetail).getByText('Shared switch case')
    ).toBeInTheDocument()
  })

  it('renders eval_step_chart with metric tabs, activeStepIndex overlay, and step detail attach toggle', async () => {
    const caseTable = evalCaseDetailTable({
      case: {
        id: 'case-steps-1',
        sourceCaseID: 'checkout-500',
        ordinal: 0,
        name: 'Checkout timeout',
        metadata: { kind: 'empty', value: null },
      },
      runs: [
        {
          runID: 'run-s1',
          evaluation: 'orca-bench',
          name: 'sonnet',
          source: 'harbor',
          model: 'claude-sonnet-4-6',
          observedTimestamp: 1_700_000_000_000_000_000n,
          costCurrency: 'USD',
          caseFound: true,
          caseID: 'case-steps-1',
          caseOrdinal: 0,
          caseName: 'Checkout timeout',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      results: [
        {
          runID: 'run-s1',
          id: 'res-s1',
          caseID: 'case-steps-1',
          status: 'failed',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      grades: [],
      steps: [
        {
          runID: 'run-s1',
          id: 'step-a',
          resultID: 'res-s1',
          caseID: 'case-steps-1',
          ordinal: 0,
          kind: 'model',
          name: 'plan_fix',
          status: 'ok',
          hasError: false,
          duration: 1_200_000_000n,
          totalTokens: 900n,
          cost: 0.02,
          costCurrency: 'USD',
          traceId: '11111111111111111111111111111111',
          toolCallCount: 0,
        },
        {
          runID: 'run-s1',
          id: 'step-b',
          resultID: 'res-s1',
          caseID: 'case-steps-1',
          ordinal: 1,
          kind: 'tool',
          name: 'run_sql',
          status: 'error',
          hasError: true,
          errorMessage: 'Pool exhausted',
          duration: 500_000_000n,
          totalTokens: 300n,
          cost: 0.005,
          costCurrency: 'USD',
          traceId: '22222222222222222222222222222222',
          toolCallCount: 1,
        },
      ],
    })

    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Step breakdown',
          mode: 'stack',
          blocks: [
            {
              id: 'sc-1',
              kind: 'eval_step_chart',
              status: 'ok',
              summary: '2 steps',
              overlay: { metric: 'cost', activeStepIndex: 1 },
              evalStepChart: {
                runIds: ['run-s1'],
                caseId: 'case-steps-1',
                encoding: 'arrow-ipc-base64',
                caseFrame: encodeBase64(
                  new Uint8Array(tableToIPC(caseTable, 'stream'))
                ),
              },
            },
          ],
        },
        onAttachedContextsChange,
      },
    })

    const header = await screen.findByRole('region', {
      name: 'Eval step chart',
    })
    expect(within(header).getByText('Checkout timeout')).toBeInTheDocument()
    const tokensTab = within(header).getByRole('tab', { name: 'Tokens' })
    const costTab = within(header).getByRole('tab', { name: 'Cost' })
    expect(costTab).toHaveAttribute('aria-selected', 'true')
    expect(tokensTab).toHaveAttribute('aria-selected', 'false')

    await fireEvent.click(tokensTab)
    expect(tokensTab).toHaveAttribute('aria-selected', 'true')

    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    expect(within(detail).getByText('run_sql')).toBeInTheDocument()
    expect(within(detail).getByText('· 2')).toBeInTheDocument()
    expect(within(detail).queryByText(/Step 2/)).toBeNull()
    expect(within(detail).getByText('Pool exhausted')).toBeInTheDocument()
    expect(within(detail).getByText('step-b')).toBeInTheDocument()

    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Add step to chat' })
    )
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.text).toContain('stepId: step-b')
    expect(latestAttached[0]?.text).toContain(
      'traceId: 22222222222222222222222222222222'
    )
  })

  it('validates overview_bubble and service_map payloads at runtime', () => {
    const sampleService: ServiceSummary = {
      serviceIdentity: '["prod","checkout"]',
      serviceNamespace: 'prod',
      serviceName: 'checkout',
      traceCount: 4,
      spanCount: 12,
      errorSpanCount: 2,
      logCount: 3,
      errorLogCount: 1,
      logSeverityCounts: {
        trace: 0,
        debug: 0,
        info: 2,
        warn: 0,
        error: 1,
        fatal: 0,
        other: 0,
      },
      metricCount: 2,
      dataPointCount: 20,
      exemplarCount: 0,
      lastSeen: '1700000000000000000',
    }
    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Valid new blocks',
        mode: 'tabs',
        blocks: [
          {
            id: 'ob-home',
            kind: 'overview_bubble',
            status: 'ok',
            summary: 'home overview',
            overviewBubble: {
              signal: 'home',
              bucketCount: 1,
              overview: {
                startTime: '1700000000000000000',
                endTime: '1700000060000000000',
                bucketWidthNs: '60000000000',
                buckets: [
                  {
                    bucketStart: '1700000000000000000',
                    serviceIdentity: '["prod","checkout"]',
                    serviceName: 'checkout',
                    serviceNamespace: 'prod',
                    traceCount: 2,
                    metricDatapointCount: 10,
                    logCount: 1,
                    totalCount: 13,
                    errorSpanCount: 1,
                    errorLogCount: 0,
                    errorCount: 1,
                  },
                ],
              },
            },
          },
          {
            id: 'sm-1',
            kind: 'service_map',
            status: 'ok',
            summary: 'service map',
            serviceMap: {
              services: [sampleService],
              connections: [],
              totalServices: 1,
            },
          },
        ],
      })
    ).toBe(true)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid overview signal',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-ob',
            kind: 'overview_bubble',
            status: 'ok',
            summary: 'bad',
            overviewBubble: {
              signal: 'invalid',
              bucketCount: 0,
              overview: {
                startTime: null,
                endTime: null,
                bucketWidthNs: null,
                buckets: [],
              },
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid overview timestamps',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-ts-1',
            kind: 'overview_bubble',
            status: 'ok',
            summary: 'bad startTime',
            overviewBubble: {
              signal: 'home',
              bucketCount: 0,
              overview: {
                startTime: 'not-a-number',
                endTime: '1700000060000000000',
                bucketWidthNs: '60000000000',
                buckets: [],
              },
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid traces median duration',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-ts-2',
            kind: 'overview_bubble',
            status: 'ok',
            summary: 'bad medianDurationNs',
            overviewBubble: {
              signal: 'traces',
              bucketCount: 1,
              overview: {
                startTime: '1700000000000000000',
                endTime: '1700000060000000000',
                bucketWidthNs: '60000000000',
                yMinNs: '0',
                yMaxNs: '1000000000',
                buckets: [
                  {
                    bucketStart: '1700000000000000000',
                    serviceIdentity: '["prod","checkout"]',
                    serviceName: 'checkout',
                    serviceNamespace: 'prod',
                    traceCount: 1,
                    errorCount: 0,
                    medianDurationNs: '12.5',
                    maxDurationNs: '1000',
                  },
                ],
              },
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid bucketStart',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-ts-3',
            kind: 'overview_bubble',
            status: 'ok',
            summary: 'bad bucketStart',
            overviewBubble: {
              signal: 'logs',
              bucketCount: 1,
              overview: {
                startTime: '1700000000000000000',
                endTime: '1700000060000000000',
                bucketWidthNs: '60000000000',
                buckets: [
                  {
                    bucketStart: 'bad-ns',
                    serviceIdentity: '["prod","checkout"]',
                    serviceName: 'checkout',
                    serviceNamespace: 'prod',
                    severityCategory: 'ERROR',
                    logCount: 1,
                    errorCount: 1,
                  },
                ],
              },
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        version: 1,
        title: 'Invalid service map',
        mode: 'stack',
        blocks: [
          {
            id: 'bad-sm',
            kind: 'service_map',
            status: 'ok',
            summary: 'bad',
            serviceMap: {
              services: [{ serviceName: 'only-name' }],
              connections: [],
              totalServices: 1,
            },
          },
        ],
      })
    ).toBe(false)
  })

  it('renders overview_bubble across all 4 signals without Lulu and toggles attach context', async () => {
    const startNs = '1700000000000000000'
    const endNs = '1700000120000000000'
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const illustration: ResolvedIllustration = {
      version: 1,
      title: 'Signal overviews',
      mode: 'tabs',
      blocks: [
        {
          id: 'ov-home',
          kind: 'overview_bubble',
          status: 'ok',
          summary: 'home',
          overviewBubble: {
            signal: 'home',
            bucketCount: 2,
            overview: {
              startTime: startNs,
              endTime: endNs,
              bucketWidthNs: '60000000000',
              buckets: [
                {
                  bucketStart: startNs,
                  serviceIdentity: '["prod","checkout"]',
                  serviceName: 'checkout',
                  serviceNamespace: 'prod',
                  traceCount: 4,
                  metricDatapointCount: 12,
                  logCount: 3,
                  totalCount: 19,
                  errorSpanCount: 1,
                  errorLogCount: 1,
                  errorCount: 2,
                },
                {
                  bucketStart: endNs,
                  serviceIdentity: '["prod","payments"]',
                  serviceName: 'payments',
                  serviceNamespace: 'prod',
                  traceCount: 2,
                  metricDatapointCount: 6,
                  logCount: 0,
                  totalCount: 8,
                  errorSpanCount: 0,
                  errorLogCount: 0,
                  errorCount: 0,
                },
              ],
            },
          },
        },
        {
          id: 'ov-traces',
          kind: 'overview_bubble',
          status: 'ok',
          summary: 'traces',
          overviewBubble: {
            signal: 'traces',
            bucketCount: 1,
            overview: {
              startTime: startNs,
              endTime: endNs,
              bucketWidthNs: '60000000000',
              yMinNs: '0',
              yMaxNs: '1000000000',
              buckets: [
                {
                  bucketStart: startNs,
                  serviceIdentity: '["prod","checkout"]',
                  serviceName: 'checkout',
                  serviceNamespace: 'prod',
                  traceCount: 5,
                  errorCount: 1,
                  medianDurationNs: '250000000',
                  maxDurationNs: '800000000',
                },
              ],
            },
          },
        },
        {
          id: 'ov-logs',
          kind: 'overview_bubble',
          status: 'ok',
          summary: 'logs',
          overviewBubble: {
            signal: 'logs',
            bucketCount: 1,
            overview: {
              startTime: startNs,
              endTime: endNs,
              bucketWidthNs: '60000000000',
              buckets: [
                {
                  bucketStart: startNs,
                  serviceIdentity: '["prod","checkout"]',
                  serviceName: 'checkout',
                  serviceNamespace: 'prod',
                  severityCategory: 'ERROR',
                  logCount: 3,
                  errorCount: 3,
                },
              ],
            },
          },
        },
        {
          id: 'ov-metrics',
          kind: 'overview_bubble',
          status: 'ok',
          summary: 'metrics',
          overviewBubble: {
            signal: 'metrics',
            bucketCount: 2,
            overview: {
              startTime: startNs,
              endTime: endNs,
              bucketWidthNs: '60000000000',
              buckets: [
                {
                  bucketStart: startNs,
                  serviceIdentity: '["prod","checkout"]',
                  serviceName: 'checkout',
                  serviceNamespace: 'prod',
                  metricCount: 2,
                  datapointCount: 15,
                },
                {
                  bucketStart: startNs,
                  serviceIdentity: '["staging","checkout"]',
                  serviceName: 'checkout',
                  serviceNamespace: 'staging',
                  metricCount: 1,
                  datapointCount: 5,
                },
              ],
            },
          },
        },
      ],
    }

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: illustration,
        onAttachedContextsChange,
      },
    })

    const tablist = screen.getByRole('tablist', { name: 'Signal overviews' })

    // Home signal (beeswarm, no Lulu)
    expect(
      screen.getByRole('region', { name: 'Home telemetry overview' })
    ).toBeInTheDocument()
    expect(container.querySelector('.lulu, [aria-label*="Lulu" i]')).toBeNull()
    expect(screen.queryByText('We have OpenTelemetry at home')).toBeNull()
    expect(screen.queryByText('OTel Desktop Viewer')).toBeNull()
    await fireEvent.click(
      screen.getByRole('button', { name: 'Add overview to chat' })
    )
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.text).toContain('Telemetry overview (home)')

    // Traces signal (continuous Y-axis duration ticks)
    await fireEvent.click(
      within(tablist).getByRole('tab', { name: 'Traces overview' })
    )
    expect(
      screen.getByRole('region', { name: 'Traces duration overview' })
    ).toBeInTheDocument()
    expect(
      container.querySelector('.overview-bubble__y-axis')
    ).toBeInTheDocument()
    expect(screen.getByText('1 s')).toBeInTheDocument()

    // Logs signal (categorical severity lanes)
    await fireEvent.click(
      within(tablist).getByRole('tab', { name: 'Logs overview' })
    )
    expect(
      screen.getByRole('region', { name: 'Logs severity overview' })
    ).toBeInTheDocument()
    const laneLabels = [
      ...container.querySelectorAll('.overview-bubble__category-label'),
    ].map(node => node.textContent?.trim())
    expect(laneLabels).toEqual([
      'FATAL',
      'ERROR',
      'WARN',
      'INFO',
      'DEBUG',
      'TRACE',
    ])

    // Metrics signal (beeswarm with namespace disambiguation)
    await fireEvent.click(
      within(tablist).getByRole('tab', { name: 'Metrics overview' })
    )
    expect(
      screen.getByRole('region', { name: 'Metrics activity over time' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /checkout \(prod\) \[15\]/i })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /checkout \(staging\) \[5\]/i })
    ).toBeInTheDocument()
    const metricBubbleLabels = [
      ...container.querySelectorAll('.overview-bubble__node'),
    ].map(node => node.getAttribute('aria-label') ?? '')
    expect(
      metricBubbleLabels.some(label => label.startsWith('checkout (prod) at '))
    ).toBe(true)
    expect(
      metricBubbleLabels.some(label => label.includes('checkout (prod) · prod'))
    ).toBe(false)
    expect(container.querySelector('.lulu, [aria-label*="Lulu" i]')).toBeNull()
  })

  it('renders service_map with error edges, truncated label, focusService spotlight, and docked detail', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(900)
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(360)

    const baseCounts = {
      logSeverityCounts: {
        trace: 0,
        debug: 0,
        info: 0,
        warn: 0,
        error: 0,
        fatal: 0,
        other: 0,
      },
      exemplarCount: 0,
      lastSeen: '1700000000000000000',
    }
    const checkout: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","checkout"]',
      serviceNamespace: 'prod',
      serviceName: 'checkout',
      traceCount: 12,
      spanCount: 30,
      errorSpanCount: 3,
      logCount: 8,
      errorLogCount: 2,
      metricCount: 4,
      dataPointCount: 120,
    }
    const payments: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","payments"]',
      serviceNamespace: 'prod',
      serviceName: 'payments',
      traceCount: 10,
      spanCount: 20,
      errorSpanCount: 1,
      logCount: 2,
      errorLogCount: 0,
      metricCount: 2,
      dataPointCount: 60,
    }
    const inventory: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","inventory"]',
      serviceNamespace: 'prod',
      serviceName: 'inventory',
      traceCount: 3,
      spanCount: 3,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 1,
      dataPointCount: 12,
    }

    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Service dependencies',
          mode: 'stack',
          blocks: [
            {
              id: 'sm-1',
              kind: 'service_map',
              status: 'ok',
              summary: '3 of 7 services',
              overlay: { focusService: 'checkout', orientation: 'lr' },
              serviceMap: {
                services: [checkout, payments, inventory],
                connections: [
                  {
                    source: checkout,
                    target: payments,
                    spanCount: 18,
                    traceCount: 10,
                    errorSpanCount: 2,
                  },
                ],
                totalServices: 7,
                truncated: true,
              },
            },
          ],
        },
        onAttachedContextsChange,
      },
    })

    const header = await screen.findByRole('region', { name: 'Service map' })
    expect(
      within(header).getByText('Observed span dependencies')
    ).toBeInTheDocument()
    expect(within(header).getByText('[3 of 7 services]')).toBeInTheDocument()

    // Orientation radios reflect overlay.orientation and Fit view button is present
    const lrRadio = within(header).getByRole('radio', { name: 'Left to right' })
    const tbRadio = within(header).getByRole('radio', { name: 'Top to bottom' })
    expect(lrRadio).toHaveAttribute('aria-checked', 'true')
    expect(
      within(header).getByRole('button', { name: 'Fit service map view' })
    ).toBeInTheDocument()
    await fireEvent.click(tbRadio)
    expect(tbRadio).toHaveAttribute('aria-checked', 'true')

    // focusService selects checkout without dimming unrelated inventory pill at rest
    await waitFor(() => {
      expect(
        container.querySelector(
          '[data-service-identity=\'["prod","checkout"]\']'
        )
      ).toHaveAttribute('aria-pressed', 'true')
    })
    const checkoutPill = container.querySelector(
      '[data-service-identity=\'["prod","checkout"]\']'
    )!
    const inventoryPill = container.querySelector(
      '[data-service-identity=\'["prod","inventory"]\']'
    )!
    expect(inventoryPill).not.toHaveAttribute('data-dimmed')
    expect(
      container.querySelector('[data-edge-error="true"]')
    ).toBeInTheDocument()

    // Pills match ServiceMap style (error dot only, no inline error count badge)
    expect(checkoutPill.querySelector('.service-pill__error-dot')).toBeTruthy()
    expect(checkoutPill.querySelector('.service-pill__error-badge')).toBeNull()

    // Markers use Hugeicons chevron with userSpaceOnUse and fill="none"
    const markers = [...container.querySelectorAll('defs marker')]
    expect(markers).toHaveLength(3)
    for (const marker of markers) {
      expect(marker).toHaveAttribute('markerUnits', 'userSpaceOnUse')
      const markerPath = marker.querySelector('path')!
      expect(markerPath).toHaveAttribute('fill', 'none')
      expect(markerPath).toHaveAttribute('d', SERVICE_MAP_ARROW_PATH)
    }

    // Active hover dims unrelated nodes, mouse leave restores them
    await vi.dynamicImportSettled()
    const liveCheckoutPill = container.querySelector(
      '[data-service-identity=\'["prod","checkout"]\']'
    )!
    const liveInventoryPill = container.querySelector(
      '[data-service-identity=\'["prod","inventory"]\']'
    )!
    await fireEvent.mouseEnter(liveCheckoutPill)
    expect(liveInventoryPill).toHaveAttribute('data-dimmed', 'true')
    await fireEvent.mouseLeave(liveCheckoutPill)
    expect(liveInventoryPill).not.toHaveAttribute('data-dimmed')

    const serviceDetail = screen.getByRole('region', {
      name: 'Selected service details',
    })
    expect(within(serviceDetail).getByText('Service')).toBeInTheDocument()
    expect(within(serviceDetail).getByText('checkout')).toBeInTheDocument()
    expect(within(serviceDetail).getByText('· prod')).toBeInTheDocument()
    expect(within(serviceDetail).getByText('Last seen:')).toBeInTheDocument()
    expect(serviceDetail.textContent).toMatch(
      /12\s+traces\s+·\s+30\s+spans\s+·\s+3\s+errors/
    )
    expect(within(serviceDetail).getByText('3 errors')).toBeInTheDocument()
    expect(serviceDetail.textContent).toMatch(
      /4\s+metrics\s+·\s+120\s+data points/
    )
    expect(serviceDetail.textContent).toMatch(/8\s+logs\s+·\s+2\s+errors/)
    expect(within(serviceDetail).getByText('2 errors')).toBeInTheDocument()
    expect(serviceDetail.querySelector('.service-pill__error-dot')).toBeNull()

    // Clicking the error edge swaps docked DetailBubble to connection counts
    const edgeButton = screen.getByRole('button', {
      name: /checkout → payments: 18 spans in 10 traces, 2 error spans/,
    })
    await fireEvent.click(edgeButton)
    const connDetail = await screen.findByRole('region', {
      name: 'Selected connection details',
    })
    expect(within(connDetail).getByText('Connection')).toBeInTheDocument()
    expect(within(connDetail).getByText('checkout')).toBeInTheDocument()
    expect(within(connDetail).getByText('payments')).toBeInTheDocument()
    expect(within(connDetail).getByText('→')).toBeInTheDocument()
    expect(within(connDetail).queryByText('Parent service')).toBeNull()
    expect(within(connDetail).queryByText('Child service')).toBeNull()
    expect(connDetail.textContent).toMatch(
      /10\s+traces\s+·\s+18\s+parent-child spans\s+·\s+2\s+errors/
    )
    expect(within(connDetail).getByText('2 errors')).toBeInTheDocument()
    expect(connDetail.querySelector('.service-pill__error-dot')).toBeNull()

    await fireEvent.click(
      within(connDetail).getByRole('button', { name: 'Add selection to chat' })
    )
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.key).toContain('connection:sm-1:')
    expect(latestAttached[0]?.text).toContain('Connection: checkout → payments')
    expect(latestAttached[0]?.text).toContain('Error child spans: 2')

    await fireEvent.click(
      within(connDetail).getByRole('button', {
        name: 'Close selection details',
      })
    )
    expect(
      screen.queryByRole('region', { name: 'Selected connection details' })
    ).toBeNull()
  })

  it('renders span events, correlated logs, and links in McpSpanDetail and reveals timeline markers', async () => {
    const richFixture: TraceFixture = {
      traceId: TRACE_ID,
      traceStart: '2000000000',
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
        1: {
          attributes: [
            {
              key: 'service.name',
              value: { kind: 'string', value: 'db' },
            },
          ],
          droppedAttributesCount: 0,
        },
      },
      scopes: {
        0: {
          name: 'shop.instrumentation',
          version: '1.0',
          attributes: [],
          droppedAttributesCount: 0,
        },
      },
      spans: [
        {
          depth: 0,
          matched: false,
          spanData: {
            spanId: '0000000000000001',
            parentSpanId: null,
            name: 'POST /checkout',
            r: 0,
            s: 0,
            start: 0,
            dur: 800_000_000,
            traceState: '',
            flags: 0,
            kind: 'Server',
            kindCode: 2,
            attributes: [],
            events: [
              {
                name: 'exception',
                timestamp: '2150000000',
                attributes: [
                  {
                    key: 'exception.type',
                    value: { kind: 'string', value: 'CardDeclinedError' },
                  },
                  {
                    key: 'exception.message',
                    value: { kind: 'string', value: 'card declined' },
                  },
                ],
                droppedAttributesCount: 0,
              },
            ],
            links: [
              {
                traceId: TRACE_ID,
                spanId: '0000000000000002',
                traceState: '',
                attributes: [
                  {
                    key: 'link.reason',
                    value: { kind: 'string', value: 'retry' },
                  },
                ],
                droppedAttributesCount: 0,
                flags: 0,
              },
              {
                traceId: TRACE_ID,
                spanId: 'ffffffffffffffff',
                traceState: '',
                attributes: [],
                droppedAttributesCount: 0,
                flags: 0,
              },
            ],
            droppedAttributesCount: 0,
            droppedEventsCount: 0,
            droppedLinksCount: 0,
            statusCode: 'Ok',
            statusCodeValue: 1,
            statusMessage: '',
          },
        },
        {
          depth: 1,
          matched: false,
          spanData: {
            spanId: '0000000000000002',
            parentSpanId: '0000000000000001',
            name: 'db.query',
            r: 1,
            s: 0,
            start: 100_000_000,
            dur: 500_000_000,
            traceState: '',
            flags: 0,
            kind: 'Client',
            kindCode: 3,
            attributes: [],
            events: [],
            links: [],
            droppedAttributesCount: 0,
            droppedEventsCount: 0,
            droppedLinksCount: 0,
            statusCode: 'Error',
            statusCodeValue: 2,
            statusMessage: 'timeout',
          },
        },
      ],
    }

    const traceFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(telemetryDataset('getTraceView', richFixture), 'stream')
      )
    )
    const logsFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          telemetryDataset('getTraceLogSummaries', [
            {
              logRef: 'log-1',
              spanId: '0000000000000001',
              timestamp: '2200000000',
              severityText: 'ERROR',
              severityNumber: 17,
              serviceName: 'checkout',
              bodyPreview: 'payment gateway rejected charge',
              eventName: 'payment.failed',
            },
          ]),
          'stream'
        )
      )
    )
    const onInspectSpan = vi.fn(
      (traceId: string, spanId: string): Promise<SpanInspectResult> => {
        const single: TraceFixture = {
          ...richFixture,
          spans: richFixture.spans.filter(
            node => node.spanData.spanId === spanId
          ),
        }
        return Promise.resolve({
          traceId,
          spanId,
          encoding: 'arrow-ipc-base64',
          spanFrame: encodeBase64(
            new Uint8Array(
              tableToIPC(telemetryDataset('getSpan', single), 'stream')
            )
          ),
        })
      }
    )

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Unified span cards',
          mode: 'stack',
          blocks: [
            {
              id: 'wf-1',
              kind: 'trace_waterfall',
              status: 'ok',
              summary: 'Trace with events, log, and link',
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 2,
                logCount: 1,
                encoding: 'arrow-ipc-base64',
                traceFrame,
                logsFrame,
              },
            },
          ],
        },
        onInspectSpan,
      },
    })

    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000002"]')
      ).toBeInTheDocument()
    })

    // Click the event marker on the waterfall to select the span and reveal the event card
    const eventMarker = container.querySelector(
      'button[aria-label="Select 1 event"]'
    )
    expect(eventMarker).toBeInTheDocument()
    await fireEvent.click(eventMarker!)

    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    await waitFor(() => {
      expect(within(detail).getByText('exception')).toBeInTheDocument()
    })
    expect(within(detail).getByText('[error]')).toBeInTheDocument()
    expect(
      within(detail).getAllByText('card declined').length
    ).toBeGreaterThanOrEqual(2)
    expect(
      within(detail).getByText('payment gateway rejected charge')
    ).toBeInTheDocument()
    expect(within(detail).getByText('+200.000 ms')).toBeInTheDocument()

    // Event card is auto-revealed and shows its attributes
    const eventSection = detail.querySelector<HTMLElement>('#span-event-0')!
    const exceptionButton = within(eventSection).getByRole('button', {
      name: /Span event exception/i,
    })
    expect(exceptionButton).toHaveAttribute('aria-expanded', 'true')

    // Separate DetailBubble regions exist for Span, Events, and Links
    const detailBubbles = detail.querySelectorAll(
      'details.detail-bubble__disclosure'
    )
    expect(detailBubbles).toHaveLength(3)
    expect(within(detail).getByText('Events')).toBeInTheDocument()
    expect(within(detail).getByText('Links')).toBeInTheDocument()

    // Click the log marker on the waterfall to highlight and expand the correlated log card
    const logMarker = container.querySelector(
      'button[aria-label="Select 1 log"]'
    )
    expect(logMarker).toBeInTheDocument()
    await fireEvent.click(logMarker!)
    const logButton = await within(detail).findByRole('button', {
      name: /payment gateway rejected charge/i,
    })
    await waitFor(() => {
      expect(logButton).toHaveAttribute('data-selected', 'true')
    })
    const logTable = await within(detail).findByRole('table', {
      name: 'Log summary details',
    })
    expect(within(logTable).getByText('payment.failed')).toBeInTheDocument()
    expect(within(logTable).queryByText('log-1')).toBeNull()
    await fireEvent.click(logButton)
    expect(
      within(detail).queryByRole('table', { name: 'Log summary details' })
    ).toBeNull()
    await fireEvent.click(logButton)
    expect(
      within(detail).getByRole('table', { name: 'Log summary details' })
    ).toBeInTheDocument()

    // Unavailable same-trace link renders non-interactive Identifier (no button)
    const linksRegion = detail.querySelector<HTMLElement>(
      '[aria-label="Span links"]'
    )!
    const linkCardButtons = [
      ...linksRegion.querySelectorAll<HTMLButtonElement>('button.signal-row'),
    ]
    const missingLinkCardBtn = linkCardButtons.find(btn =>
      btn.textContent?.includes('ffffffffffffffff')
    )!
    await fireEvent.click(missingLinkCardBtn)
    const missingLinkTable = within(linksRegion).getByRole('table', {
      name: `Link ${TRACE_ID}`,
    })
    expect(missingLinkTable.querySelector('button.link-primary')).toBeNull()

    // Expand valid link card and click the same-trace spanId button to switch spans
    const linkCardBtn = linkCardButtons.find(
      btn => !btn.textContent?.includes('ffffffffffffffff')
    )!
    await fireEvent.click(linkCardBtn)
    expect(within(linksRegion).getByText('link.reason')).toBeInTheDocument()
    expect(within(linksRegion).getByText('retry')).toBeInTheDocument()
    const linkSpanRows = linksRegion.querySelectorAll('tr[data-field="spanId"]')
    const validLinkSpanRow = [...linkSpanRows].find(row =>
      row.textContent?.includes('0000000000000002')
    )!
    await fireEvent.click(
      validLinkSpanRow.querySelector('button.link-primary')!
    )
    await waitFor(() => {
      expect(onInspectSpan).toHaveBeenCalledWith(TRACE_ID, '0000000000000002')
    })
  })

  it('keeps missing parentSpanId non-interactive without closing span detail', async () => {
    const missingParentFixture: TraceFixture = {
      ...buildTraceFixture(),
      spans: [
        {
          depth: 0,
          matched: false,
          spanData: {
            ...buildTraceFixture().spans[1]!.spanData,
            parentSpanId: 'eeeeeeeeeeeeeeee',
          },
        },
      ],
    }
    const traceFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          telemetryDataset('getTraceView', missingParentFixture),
          'stream'
        )
      )
    )
    const onInspectSpan = vi.fn(
      (traceId: string, spanId: string): Promise<SpanInspectResult> =>
        Promise.resolve({
          traceId,
          spanId,
          encoding: 'arrow-ipc-base64',
          spanFrame: encodeBase64(
            new Uint8Array(
              tableToIPC(
                telemetryDataset('getSpan', missingParentFixture),
                'stream'
              )
            )
          ),
        })
    )

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Missing parent span',
          mode: 'stack',
          blocks: [
            {
              id: 'wf-missing-parent',
              kind: 'trace_waterfall',
              status: 'ok',
              summary: 'Trace with missing parent',
              overlay: { fields: ['parentSpanId'] },
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 1,
                logCount: 0,
                encoding: 'arrow-ipc-base64',
                traceFrame,
              },
            },
          ],
        },
        onInspectSpan,
      },
    })

    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000002"]')
      ).toBeInTheDocument()
    })
    await fireEvent.click(
      container.querySelector('tr[data-span-id="0000000000000002"]')!
    )
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    await waitFor(() => {
      expect(
        detail.querySelector('tr[data-field="parentSpanId"]')
      ).toBeInTheDocument()
    })
    const parentRow = detail.querySelector('tr[data-field="parentSpanId"]')!
    expect(parentRow.textContent).toContain('eeeeeeeeeeeeeeee')
    expect(parentRow.querySelector('button.link-primary')).toBeNull()
  })

  it('toggles per-field Add to chat on span attributes and EventsPanel event fields', async () => {
    const richFixture: TraceFixture = {
      ...buildTraceFixture(),
      spans: [
        {
          ...buildTraceFixture().spans[0]!,
          spanData: {
            ...buildTraceFixture().spans[0]!.spanData,
            attributes: [
              {
                key: 'http.response.status_code',
                value: { kind: 'int64', value: 500n },
              },
            ],
            events: [
              {
                name: 'exception',
                timestamp: '2150000000',
                attributes: [
                  {
                    key: 'exception.type',
                    value: { kind: 'string', value: 'CardDeclinedError' },
                  },
                ],
                droppedAttributesCount: 0,
              },
            ],
          },
        },
      ],
    }

    const traceFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(telemetryDataset('getTraceView', richFixture), 'stream')
      )
    )
    const onInspectSpan = vi.fn(
      (traceId: string, spanId: string): Promise<SpanInspectResult> =>
        Promise.resolve({
          traceId,
          spanId,
          encoding: 'arrow-ipc-base64',
          spanFrame: encodeBase64(
            new Uint8Array(
              tableToIPC(telemetryDataset('getSpan', richFixture), 'stream')
            )
          ),
        })
    )
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Field attach test',
          mode: 'stack',
          blocks: [
            {
              id: 'wf-field-attach',
              kind: 'trace_waterfall',
              status: 'ok',
              summary: 'Trace with span and event attributes',
              overlay: { fields: ['http.response.status_code'] },
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 1,
                logCount: 0,
                encoding: 'arrow-ipc-base64',
                traceFrame,
              },
            },
          ],
        },
        onInspectSpan,
        onAttachedContextsChange,
      },
    })

    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000001"]')
      ).toBeInTheDocument()
    })
    await fireEvent.click(
      container.querySelector('tr[data-span-id="0000000000000001"]')!
    )
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    await waitFor(() => {
      expect(
        detail.querySelector('tr[data-field="http.response.status_code"]')
      ).toBeInTheDocument()
    })

    const statusBtn = within(detail).getByRole('button', {
      name: 'Add http.response.status_code to chat',
    })
    await fireEvent.click(statusBtn)
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.key).toBe(
      `span-field:${TRACE_ID}:0000000000000001::http.response.status_code:500`
    )
    expect(latestAttached[0]?.label).toBe(
      'POST /checkout · http.response.status_code'
    )
    expect(latestAttached[0]?.text).toContain(
      'Span field: http.response.status_code (int64)'
    )
    expect(latestAttached[0]?.text).toContain('Span: POST /checkout (checkout)')
    expect(latestAttached[0]?.text).toContain(
      `trace_id=${TRACE_ID} span_id=0000000000000001`
    )
    expect(latestAttached[0]?.text).toContain('http.response.status_code=500')

    // Expand exception event and toggle exception.type
    const eventSection = detail.querySelector<HTMLElement>('#span-event-0')!
    await fireEvent.click(
      within(eventSection).getByRole('button', {
        name: /Span event exception/i,
      })
    )
    const excBtn = await within(eventSection).findByRole('button', {
      name: 'Add exception.type to chat',
    })
    await fireEvent.click(excBtn)
    expect(latestAttached).toHaveLength(2)
    expect(latestAttached[1]?.key).toBe(
      `event-field:${TRACE_ID}:0000000000000001:0:2150000000::exception.type:CardDeclinedError`
    )
    expect(latestAttached[1]?.label).toBe('exception · exception.type')
    expect(latestAttached[1]?.text).toContain('Event field: exception.type')
    expect(latestAttached[1]?.text).toContain(
      'exception.type=CardDeclinedError'
    )

    // Toggle both off
    await fireEvent.click(
      within(eventSection).getByRole('button', {
        name: 'Remove exception.type from chat',
      })
    )
    expect(latestAttached).toHaveLength(1)
    await fireEvent.click(
      within(detail).getByRole('button', {
        name: 'Remove http.response.status_code from chat',
      })
    )
    expect(latestAttached).toHaveLength(0)
  })

  it('validates eval step inspect results at runtime', () => {
    expect(
      isEvalStepInspectResult({
        runId: 'run-1',
        stepId: 'step-1',
        encoding: 'arrow-ipc-base64',
        stepFrame: 'abc',
      })
    ).toBe(true)
    expect(
      isEvalStepInspectResult({
        stepId: 'step-1',
        encoding: 'arrow-handle',
        stepHandleId: 'h-1',
      })
    ).toBe(true)
    expect(
      isEvalStepInspectResult({
        runId: 123,
        stepId: 'step-1',
        encoding: 'arrow-ipc-base64',
      })
    ).toBe(false)
    expect(
      isEvalStepInspectResult({
        stepId: 'step-1',
        encoding: 'unknown',
      })
    ).toBe(false)
  })

  it('hydrates tool call step JSON payloads in EvalRunTreeBlock and attaches fields to chat', async () => {
    resetEvalCollapseStoreForTests()
    const runTable = evalRunViewTable({
      run: {
        id: 'run-step-tree',
        evaluation: 'orca-bench',
        name: 'sonnet-step-tree',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_000_000_000_000n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 0,
        failedCount: 1,
        hasPassRule: true,
        hasError: true,
        toolCallCount: 1,
        hasToolError: true,
      },
      comparableRunIDs: [],
      graders: ['reward'],
      cases: [
        {
          id: 'case-tool-1',
          sourceCaseID: 'case-tool-1',
          ordinal: 0,
          name: 'Inspect DB timeout',
          hasError: true,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      results: [
        {
          id: 'res-tool-1',
          caseID: 'case-tool-1',
          ordinal: 0,
          status: 'failed',
          hasError: true,
          stepCount: 1,
          turnCount: 1,
          toolCallCount: 1,
          hasToolError: true,
        },
      ],
      grades: [
        {
          id: 'g-tool-1',
          resultID: 'res-tool-1',
          caseID: 'case-tool-1',
          name: 'reward',
          score: 0,
          passed: false,
        },
      ],
      steps: [
        {
          id: 'step-tool-1',
          resultID: 'res-tool-1',
          caseID: 'case-tool-1',
          ordinal: 0,
          kind: 'tool',
          name: 'sql_query',
          status: 'error',
          hasError: true,
          duration: 650_000_000n,
          totalTokens: 280n,
          cost: 0.004,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
      ],
    })

    const stepFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalStepDetailTable({
            id: 'step-tool-1',
            runID: 'run-step-tree',
            caseID: 'case-tool-1',
            resultID: 'res-tool-1',
            ordinal: 0,
            kind: 'tool',
            name: 'sql_query',
            status: 'error',
            hasError: true,
            errorMessage: 'Connection refused',
            input: {
              kind: 'map',
              value: [
                {
                  key: 'query',
                  value: {
                    kind: 'string',
                    value: 'select count(*) from orders',
                  },
                },
                {
                  key: 'params',
                  value: {
                    kind: 'map',
                    value: [
                      {
                        key: 'timeout_ms',
                        value: { kind: 'int64', value: '500' },
                      },
                    ],
                  },
                },
              ],
            },
            output: {
              kind: 'map',
              value: [
                {
                  key: 'error',
                  value: { kind: 'string', value: 'ECONNREFUSED' },
                },
                { key: 'rows', value: { kind: 'int64', value: '0' } },
              ],
            },
            extras: {
              kind: 'map',
              value: [
                { key: 'retryable', value: { kind: 'bool', value: true } },
              ],
            },
          }),
          'stream'
        )
      )
    )

    const onInspectEvalStep = vi.fn(
      async (
        runId: string,
        stepId: string
      ): Promise<EvalStepInspectResult | null> => ({
        runId,
        stepId,
        encoding: 'arrow-ipc-base64',
        stepFrame,
      })
    )
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Tool step detail',
          mode: 'stack',
          blocks: [
            {
              id: 'tree-step-1',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '1 run',
              evalRunTree: {
                baseRunId: 'run-step-tree',
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-step-tree',
                    frame: encodeBase64(
                      new Uint8Array(tableToIPC(runTable, 'stream'))
                    ),
                  },
                ],
              },
            },
          ],
        },
        onInspectEvalStep,
        onAttachedContextsChange,
      },
    })

    await waitFor(() => {
      expect(screen.getByText('Inspect DB timeout')).toBeInTheDocument()
    })
    const caseRow = container.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-tool-1"]'
    )
    await fireEvent.click(
      within(caseRow!).getByRole('button', { name: /Expand/i })
    )
    await fireEvent.click(await screen.findByText('sql_query'))

    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    await waitFor(() => {
      expect(onInspectEvalStep).toHaveBeenCalledTimes(1)
      expect(onInspectEvalStep).toHaveBeenCalledWith(
        'run-step-tree',
        'step-tool-1'
      )
      expect(detail.querySelector('tr[data-field="input"]')).toBeInTheDocument()
    })
    expect(detail.querySelector('tr[data-field="output"]')).toBeInTheDocument()
    expect(detail.querySelector('tr[data-field="extras"]')).toBeInTheDocument()
    expect(detail.textContent).toContain('select count(*) from orders')
    expect(detail.textContent).toContain('ECONNREFUSED')
    expect(detail.textContent).toContain('retryable')

    const attachInputBtn = within(detail).getByRole('button', {
      name: 'Add input to chat',
    })
    await fireEvent.click(attachInputBtn)
    expect(latestAttached).toHaveLength(1)
    expect(latestAttached[0]?.key).toContain(
      'eval-step-field:run-step-tree:step-tool-1:input:'
    )
    expect(latestAttached[0]?.label).toBe('sql_query · input')
    expect(latestAttached[0]?.text).toContain('run_id=run-step-tree')
    expect(latestAttached[0]?.text).toContain('step_id=step-tool-1')
    expect(latestAttached[0]?.text).toContain('select count(*) from orders')

    // Closing and reopening uses the in-memory cache without re-fetching
    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Close selection details' })
    )
    await fireEvent.click(screen.getByText('sql_query'))
    await screen.findByRole('region', { name: 'Selected step details' })
    expect(onInspectEvalStep).toHaveBeenCalledTimes(1)
  })

  it('handles spilled arrow-handle step payloads, loading, and errors in EvalStepChartBlock', async () => {
    const caseTable = evalCaseDetailTable({
      case: {
        id: 'case-spill-step',
        sourceCaseID: 'case-spill-step',
        ordinal: 0,
        name: 'Spilled step case',
        metadata: { kind: 'empty', value: null },
      },
      runs: [
        {
          runID: 'run-spill-1',
          evaluation: 'orca-bench',
          name: 'sonnet-spill',
          source: 'harbor',
          model: 'claude-sonnet-4-6',
          observedTimestamp: 1_700_000_000_000_000_000n,
          costCurrency: 'USD',
          caseFound: true,
          caseID: 'case-spill-step',
          caseOrdinal: 0,
          caseName: 'Spilled step case',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          runID: 'run-spill-1',
          id: 'res-spill-1',
          caseID: 'case-spill-step',
          status: 'passed',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [],
      steps: [
        {
          runID: 'run-spill-1',
          id: 'step-spill-ok',
          resultID: 'res-spill-1',
          caseID: 'case-spill-step',
          ordinal: 0,
          kind: 'tool',
          name: 'read_file',
          status: 'ok',
          hasError: false,
          totalTokens: 120n,
          cost: 0.002,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
        {
          runID: 'run-spill-1',
          id: 'step-spill-err',
          resultID: 'res-spill-1',
          caseID: 'case-spill-step',
          ordinal: 1,
          kind: 'tool',
          name: 'write_file',
          status: 'error',
          hasError: true,
          totalTokens: 80n,
          cost: 0.001,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
      ],
    })

    const spilledFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalStepDetailTable({
            id: 'step-spill-ok',
            runID: 'run-spill-1',
            caseID: 'case-spill-step',
            resultID: 'res-spill-1',
            ordinal: 0,
            kind: 'tool',
            name: 'read_file',
            status: 'ok',
            hasError: false,
            input: {
              kind: 'map',
              value: [
                { key: 'path', value: { kind: 'string', value: 'src/app.ts' } },
              ],
            },
            output: { kind: 'string', value: 'export const ok = true' },
          }),
          'stream'
        )
      )
    )

    let resolveStep!: (value: EvalStepInspectResult | null) => void
    const onInspectEvalStep = vi.fn(
      (
        runId: string,
        stepId: string
      ): Promise<EvalStepInspectResult | null> => {
        if (stepId === 'step-spill-err') {
          return Promise.reject(new Error('Step payload evicted'))
        }
        return new Promise(resolve => {
          resolveStep = resolve
        })
      }
    )
    const onFetchArrowFrame = vi.fn(async (handleId: string) => {
      expect(handleId).toBe('handle-step-1')
      return spilledFrame
    })

    const { rerender } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Spilled step chart',
          mode: 'stack',
          blocks: [
            {
              id: 'sc-spill-1',
              kind: 'eval_step_chart',
              status: 'ok',
              summary: '2 steps',
              overlay: { metric: 'tokens', activeStepIndex: 0 },
              evalStepChart: {
                runIds: ['run-spill-1'],
                caseId: 'case-spill-step',
                encoding: 'arrow-ipc-base64',
                caseFrame: encodeBase64(
                  new Uint8Array(tableToIPC(caseTable, 'stream'))
                ),
              },
            },
          ],
        },
        onInspectEvalStep,
        onFetchArrowFrame,
      },
    })

    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    await waitFor(() => {
      expect(onInspectEvalStep).toHaveBeenCalledWith(
        'run-spill-1',
        'step-spill-ok'
      )
    })
    resolveStep({
      runId: 'run-spill-1',
      stepId: 'step-spill-ok',
      encoding: 'arrow-handle',
      stepHandleId: 'handle-step-1',
    })
    await waitFor(() => {
      expect(onFetchArrowFrame).toHaveBeenCalledWith('handle-step-1')
      expect(detail.querySelector('tr[data-field="input"]')).toBeInTheDocument()
    })
    expect(detail.textContent).toContain('src/app.ts')
    expect(detail.textContent).toContain('export const ok = true')

    // Selecting a failing step surfaces the fetch error in the detail drawer.
    await rerender({
      initialIllustration: {
        version: 1,
        title: 'Spilled step chart',
        mode: 'stack',
        blocks: [
          {
            id: 'sc-spill-2',
            kind: 'eval_step_chart',
            status: 'ok',
            summary: '2 steps',
            overlay: { metric: 'tokens', activeStepIndex: 1 },
            evalStepChart: {
              runIds: ['run-spill-1'],
              caseId: 'case-spill-step',
              encoding: 'arrow-ipc-base64',
              caseFrame: encodeBase64(
                new Uint8Array(tableToIPC(caseTable, 'stream'))
              ),
            },
          },
        ],
      },
      onInspectEvalStep,
      onFetchArrowFrame,
    })

    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Step payload evicted'
      )
    })
  })

  it('hydrates multi-step turns in order with separate headings and non-colliding field attach keys', async () => {
    resetEvalCollapseStoreForTests()
    const runTable = evalRunViewTable({
      run: {
        id: 'run-multi',
        evaluation: 'orca-bench',
        name: 'sonnet-multi',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_000_000_000_000n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 1,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        toolCallCount: 2,
        hasToolError: false,
      },
      comparableRunIDs: [],
      graders: ['reward'],
      cases: [
        {
          id: 'case-multi',
          sourceCaseID: 'case-multi',
          ordinal: 0,
          name: 'Multi-tool turn case',
          hasError: false,
          toolCallCount: 2,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: 'res-multi',
          caseID: 'case-multi',
          ordinal: 0,
          status: 'passed',
          hasError: false,
          stepCount: 3,
          turnCount: 1,
          toolCallCount: 2,
          hasToolError: false,
        },
      ],
      grades: [],
      steps: [
        {
          id: 'm-1',
          resultID: 'res-multi',
          caseID: 'case-multi',
          ordinal: 0,
          kind: 'model',
          name: 'claude-sonnet',
          status: 'ok',
          hasError: false,
          totalTokens: 500n,
          cost: 0.01,
          costCurrency: 'USD',
          toolCallCount: 0,
        },
        {
          id: 't-1',
          resultID: 'res-multi',
          caseID: 'case-multi',
          turnStepID: 'm-1',
          ordinal: 1,
          kind: 'tool',
          name: 'grep_logs',
          status: 'ok',
          hasError: false,
          toolCallCount: 1,
        },
        {
          id: 't-2',
          resultID: 'res-multi',
          caseID: 'case-multi',
          turnStepID: 'm-1',
          ordinal: 2,
          kind: 'tool',
          name: 'read_file',
          status: 'ok',
          hasError: false,
          toolCallCount: 1,
        },
      ],
    })

    const makeStepFrame = (
      id: string,
      kind: string,
      name: string,
      input: { kind: 'string'; value: string } | null,
      output: { kind: 'string'; value: string } | null
    ) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalStepDetailTable({
              id,
              runID: 'run-multi',
              caseID: 'case-multi',
              resultID: 'res-multi',
              ordinal: 0,
              kind,
              name,
              status: 'ok',
              hasError: false,
              input,
              output,
            }),
            'stream'
          )
        )
      )

    const frames = new Map<string, string>([
      [
        'm-1',
        makeStepFrame('m-1', 'model', 'claude-sonnet', null, {
          kind: 'string',
          value: 'Checking logs and config.',
        }),
      ],
      [
        't-1',
        makeStepFrame(
          't-1',
          'tool',
          'grep_logs',
          { kind: 'string', value: 'same-input' },
          { kind: 'string', value: 'found 2 hits' }
        ),
      ],
      [
        't-2',
        makeStepFrame(
          't-2',
          'tool',
          'read_file',
          { kind: 'string', value: 'same-input' },
          { kind: 'string', value: 'port: 8080' }
        ),
      ],
    ])

    const onInspectEvalStep = vi.fn(
      async (
        runId: string,
        stepId: string
      ): Promise<EvalStepInspectResult | null> => ({
        runId,
        stepId,
        encoding: 'arrow-ipc-base64',
        stepFrame: frames.get(stepId),
      })
    )
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Multi-step turn',
          mode: 'stack',
          blocks: [
            {
              id: 'tree-multi',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: '1 run',
              evalRunTree: {
                baseRunId: 'run-multi',
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-multi',
                    frame: encodeBase64(
                      new Uint8Array(tableToIPC(runTable, 'stream'))
                    ),
                  },
                ],
              },
            },
          ],
        },
        onInspectEvalStep,
        onAttachedContextsChange,
      },
    })

    await waitFor(() => {
      expect(screen.getByText('Multi-tool turn case')).toBeInTheDocument()
    })
    const caseRow = container.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-multi"]'
    )
    await fireEvent.click(
      within(caseRow!).getByRole('button', { name: /Expand/i })
    )
    const turnRow = await waitFor(() => {
      const row = container.querySelector<HTMLElement>(
        'tr[data-eval-row-id="case:case-multi:step:m-1"]'
      )
      expect(row).toBeTruthy()
      return row!
    })
    await fireEvent.click(turnRow)

    const detail = await screen.findByRole('region', {
      name: 'Selected step details',
    })
    await waitFor(() => {
      expect(onInspectEvalStep).toHaveBeenCalledTimes(3)
      expect(
        detail.querySelectorAll('tbody.mcp-eval-payload-group')
      ).toHaveLength(3)
    })
    const groups = detail.querySelectorAll<HTMLElement>(
      'tbody.mcp-eval-payload-group'
    )
    expect(groups[0]?.textContent).toContain('claude-sonnet')
    expect(groups[0]?.textContent).toContain('Checking logs and config.')
    expect(groups[1]?.textContent).toContain('grep_logs')
    expect(groups[1]?.textContent).toContain('found 2 hits')
    expect(groups[2]?.textContent).toContain('read_file')
    expect(groups[2]?.textContent).toContain('port: 8080')

    // Attaching identical input strings from two different tool calls creates distinct keys
    await fireEvent.click(
      within(groups[1]!).getByRole('button', { name: 'Add input to chat' })
    )
    await fireEvent.click(
      within(groups[2]!).getByRole('button', { name: 'Add input to chat' })
    )
    expect(latestAttached).toHaveLength(2)
    expect(latestAttached[0]?.key).not.toBe(latestAttached[1]?.key)
    expect(latestAttached[0]?.label).toBe('grep_logs · input')
    expect(latestAttached[1]?.label).toBe('read_file · input')
  })

  it('renders block.notice on ok blocks and preserves authored block.title for single-block stack illustrations', async () => {
    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Outer wrapper title',
          mode: 'stack',
          blocks: [
            {
              id: 'wf-single',
              kind: 'trace_waterfall',
              title: 'Authored trace title',
              status: 'ok',
              notice: 'Showing the first 2 spans.',
              summary: '2 spans',
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 2,
                logCount: 0,
                encoding: 'arrow-ipc-base64',
                traceFrame: buildTraceArrowBase64(),
              },
            },
          ],
        },
      },
    })

    expect(screen.getByRole('status')).toHaveTextContent(
      'Showing the first 2 spans.'
    )
    const wfHeader = await screen.findByRole('region', {
      name: 'Trace waterfall',
    })
    expect(
      within(wfHeader).getByText('Authored trace title')
    ).toBeInTheDocument()
  })

  it('renders bracketed [1 run] badge for single-run eval_pareto', async () => {
    const runsTable = evalRunSummariesTable([
      {
        id: 'run-solo',
        evaluation: 'orca-bench',
        name: 'solo-run',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_100_000_000_000n,
        duration: 12_000_000_000n,
        totalTokens: 4_000n,
        totalCost: 0.08,
        costCurrency: 'USD',
        caseCount: 2,
        resultCount: 2,
        passedCount: 2,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        passRate: 1,
        toolCallCount: 1,
        hasToolError: false,
      },
    ])

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Solo pareto',
          mode: 'stack',
          blocks: [
            {
              id: 'pareto-solo',
              kind: 'eval_pareto',
              status: 'ok',
              summary: '1 run',
              evalPareto: {
                runCount: 1,
                datasets: ['orca-bench'],
                encoding: 'arrow-ipc-base64',
                runsFrame: encodeBase64(
                  new Uint8Array(tableToIPC(runsTable, 'stream'))
                ),
              },
            },
          ],
        },
      },
    })

    const header = await screen.findByRole('region', {
      name: 'Evaluation Pareto overview',
    })
    expect(within(header).getByText('[1 run]')).toBeInTheDocument()
  })

  it('spotlights edge endpoints and dims unrelated nodes and edges on keyboard focus of a service_map edge', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(900)
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(360)
    const baseCounts = {
      logSeverityCounts: {
        trace: 0,
        debug: 0,
        info: 0,
        warn: 0,
        error: 0,
        fatal: 0,
        other: 0,
      },
      exemplarCount: 0,
      lastSeen: '1700000000000000000',
    }
    const api: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","api"]',
      serviceNamespace: 'prod',
      serviceName: 'api',
      traceCount: 5,
      spanCount: 10,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
    }
    const db: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","db"]',
      serviceNamespace: 'prod',
      serviceName: 'db',
      traceCount: 5,
      spanCount: 5,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
    }
    const worker: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","worker"]',
      serviceNamespace: 'prod',
      serviceName: 'worker',
      traceCount: 3,
      spanCount: 3,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
    }
    const queue: ServiceSummary = {
      ...baseCounts,
      serviceIdentity: '["prod","queue"]',
      serviceNamespace: 'prod',
      serviceName: 'queue',
      traceCount: 3,
      spanCount: 3,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
    }

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Service map focus',
          mode: 'stack',
          blocks: [
            {
              id: 'sm-focus',
              kind: 'service_map',
              status: 'ok',
              summary: '4 services',
              serviceMap: {
                services: [api, db, worker, queue],
                connections: [
                  {
                    source: api,
                    target: db,
                    spanCount: 5,
                    traceCount: 5,
                    errorSpanCount: 0,
                  },
                  {
                    source: worker,
                    target: queue,
                    spanCount: 3,
                    traceCount: 3,
                    errorSpanCount: 0,
                  },
                ],
                totalServices: 4,
              },
            },
          ],
        },
      },
    })

    const edgeTargets = await waitFor(() => {
      const targets = [
        ...container.querySelectorAll<SVGPathElement>(
          '.service-map__edge-target'
        ),
      ]
      expect(targets).toHaveLength(2)
      return targets
    })

    await fireEvent.focus(edgeTargets[0]!)
    const apiPill = container.querySelector(
      '[data-service-identity=\'["prod","api"]\']'
    )!
    const dbPill = container.querySelector(
      '[data-service-identity=\'["prod","db"]\']'
    )!
    const workerPill = container.querySelector(
      '[data-service-identity=\'["prod","worker"]\']'
    )!
    const edges = [...container.querySelectorAll('.service-map__edge')]
    expect(apiPill).not.toHaveAttribute('data-dimmed')
    expect(dbPill).not.toHaveAttribute('data-dimmed')
    expect(workerPill).toHaveAttribute('data-dimmed', 'true')
    expect(edges[0]).not.toHaveAttribute('data-dimmed')
    expect(edges[1]).toHaveAttribute('data-dimmed', 'true')

    await fireEvent.blur(edgeTargets[0]!)
    expect(workerPill).not.toHaveAttribute('data-dimmed')
    expect(edges[1]).not.toHaveAttribute('data-dimmed')
  })

  it('honours stackTitle in eval_run_tree compare mode and ignores header clicks for userInteracted', async () => {
    resetEvalCollapseStoreForTests()
    const makeRun = (id: string, name: string, model: string) =>
      encodeBase64(
        new Uint8Array(
          tableToIPC(
            evalRunViewTable({
              run: {
                id,
                evaluation: 'orca-bench',
                name,
                source: 'harbor',
                model,
                observedTimestamp: 1_700_000_000_000_000_000n,
                caseCount: 1,
                resultCount: 1,
                passedCount: 1,
                failedCount: 0,
                hasPassRule: true,
                hasError: false,
                toolCallCount: 0,
                hasToolError: false,
              },
              comparableRunIDs: [],
              graders: ['reward'],
              cases: [
                {
                  id: `${id}-case`,
                  sourceCaseID: 'case-1',
                  compareKey: 'case-1',
                  ordinal: 0,
                  name: 'Header interaction case',
                  hasError: false,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              results: [
                {
                  id: `${id}-res`,
                  caseID: `${id}-case`,
                  ordinal: 0,
                  status: 'passed',
                  hasError: false,
                  stepCount: 0,
                  turnCount: 0,
                  toolCallCount: 0,
                  hasToolError: false,
                },
              ],
              grades: [
                {
                  id: `${id}-grade`,
                  resultID: `${id}-res`,
                  caseID: `${id}-case`,
                  name: 'reward',
                  score: 1,
                  passed: true,
                },
              ],
              steps: [],
            }),
            'stream'
          )
        )
      )

    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Compare wrapper',
          mode: 'stack',
          blocks: [
            {
              id: 'cmp-title',
              kind: 'eval_run_tree',
              title: 'Authored compare title',
              status: 'ok',
              summary: '2 runs',
              evalRunTree: {
                baseRunId: 'run-a',
                compareRunIds: ['run-b'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  {
                    runId: 'run-a',
                    frame: makeRun('run-a', 'alpha', 'claude-sonnet-4-6'),
                  },
                  {
                    runId: 'run-b',
                    frame: makeRun('run-b', 'beta', 'openai/gpt-5-mini'),
                  },
                ],
              },
            },
          ],
        },
      },
    })

    const header = await screen.findByRole('region', {
      name: 'Evaluation comparison',
    })
    expect(
      within(header).getByText('Authored compare title')
    ).toBeInTheDocument()

    // Clicking a header control must not open the detail drawer
    const baseTrigger = within(header).getByRole('button', {
      name: 'Base alpha',
    })
    await fireEvent.click(baseTrigger)
    expect(
      screen.queryByRole('region', { name: 'Selected case details' })
    ).toBeNull()

    // Clicking the case row itself opens the detail drawer
    const caseLabel = await screen.findByText('Header interaction case')
    await fireEvent.click(caseLabel)
    expect(
      await screen.findByRole('region', { name: 'Selected case details' })
    ).toBeInTheDocument()
  })

  it('shows span loading and errors without overlay.fields, disables attach while loading, and scopes event, log, and link attach keys', async () => {
    let resolveSpan!: (result: SpanInspectResult | null) => void
    const onInspectSpan = vi.fn(
      () =>
        new Promise<SpanInspectResult | null>(resolve => {
          resolveSpan = resolve
        })
    )
    const richFixture: TraceFixture = {
      ...buildTraceFixture(),
      spans: [
        {
          ...buildTraceFixture().spans[0]!,
          spanData: {
            ...buildTraceFixture().spans[0]!.spanData,
            events: [
              {
                name: 'retry',
                timestamp: '2150000000',
                attributes: [
                  {
                    key: 'retry.reason',
                    value: { kind: 'string', value: 'timeout' },
                  },
                ],
                droppedAttributesCount: 0,
              },
              {
                name: 'retry',
                timestamp: '2250000000',
                attributes: [
                  {
                    key: 'retry.reason',
                    value: { kind: 'string', value: 'timeout' },
                  },
                ],
                droppedAttributesCount: 0,
              },
            ],
            links: [
              {
                traceId: '11111111111111111111111111111111',
                spanId: 'aaaaaaaaaaaaaaaa',
                traceState: 'rojo=00f067aa0ba902b7',
                attributes: [
                  {
                    key: 'link.kind',
                    value: { kind: 'string', value: 'follows_from' },
                  },
                ],
                droppedAttributesCount: 0,
                flags: 0,
              },
            ],
          },
        },
      ],
    }
    const logsFixture = [
      {
        logRef: 'log-ref-1',
        spanId: '0000000000000001',
        timestamp: '2200000000',
        severityNumber: 17,
        severityText: 'ERROR',
        eventName: 'checkout.failed',
        serviceName: 'checkout',
        bodyPreview: 'Payment timed out',
      },
    ]
    const traceFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(telemetryDataset('getTraceView', richFixture), 'stream')
      )
    )
    const logsFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          telemetryDataset('getTraceLogSummaries', logsFixture),
          'stream'
        )
      )
    )
    let latestAttached: AttachedContextItem[] = []
    const onAttachedContextsChange = vi.fn((items: AttachedContextItem[]) => {
      latestAttached = items
    })

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Span scopes',
          mode: 'stack',
          blocks: [
            {
              id: 'wf-scopes',
              kind: 'trace_waterfall',
              status: 'ok',
              summary: '1 span',
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 1,
                logCount: 1,
                encoding: 'arrow-ipc-base64',
                traceFrame,
                logsFrame,
              },
            },
          ],
        },
        onInspectSpan,
        onAttachedContextsChange,
      },
    })

    const row = await waitFor(() => {
      const el = container.querySelector('tr[data-span-id="0000000000000001"]')
      expect(el).toBeTruthy()
      return el!
    })
    await fireEvent.click(row)

    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    // Loading state visible and attach disabled even when overlay.fields is empty
    const addSpanBtn = within(detail).getByRole('button', {
      name: 'Add span to chat',
    })
    expect(addSpanBtn).toBeDisabled()
    expect(await within(detail).findByRole('status')).toHaveTextContent(
      'Loading span…'
    )

    // Resolve full span and verify attach becomes enabled
    resolveSpan({
      traceId: TRACE_ID,
      spanId: '0000000000000001',
      encoding: 'arrow-ipc-base64',
      spanFrame: encodeBase64(
        new Uint8Array(
          tableToIPC(telemetryDataset('getSpan', richFixture), 'stream')
        )
      ),
    })
    await waitFor(() => {
      expect(addSpanBtn).not.toBeDisabled()
    })

    // Expand both events with identical retry.reason=timeout attributes
    const event0 = detail.querySelector<HTMLElement>('#span-event-0')!
    const event1 = detail.querySelector<HTMLElement>('#span-event-1')!
    await fireEvent.click(
      within(event0).getByRole('button', { name: /Span event retry/i })
    )
    await fireEvent.click(
      within(event1).getByRole('button', { name: /Span event retry/i })
    )
    await fireEvent.click(
      await within(event0).findByRole('button', {
        name: 'Add retry.reason to chat',
      })
    )
    await fireEvent.click(
      await within(event1).findByRole('button', {
        name: 'Add retry.reason to chat',
      })
    )
    expect(latestAttached).toHaveLength(2)
    expect(latestAttached[0]?.key).not.toBe(latestAttached[1]?.key)
    expect(latestAttached[0]?.text).toContain('Event field: retry.reason')
    expect(latestAttached[1]?.text).toContain('Event field: retry.reason')

    // Expand correlated log and attach its bodyPreview field
    const logSection = detail.querySelector<HTMLElement>('#span-log-log-ref-1')!
    await fireEvent.click(
      logSection.querySelector<HTMLButtonElement>('.signal-row')!
    )
    await fireEvent.click(
      await within(logSection).findByRole('button', {
        name: 'Add bodyPreview to chat',
      })
    )
    expect(latestAttached).toHaveLength(3)
    expect(latestAttached[2]?.key).toContain('log-field:log-ref-1:')
    expect(latestAttached[2]?.text).toContain('Log field: bodyPreview')

    // Expand link and attach its link.kind attribute
    const linksRegion = within(detail).getByLabelText('Span links')
    await fireEvent.click(
      linksRegion.querySelector<HTMLButtonElement>('.signal-row')!
    )
    await fireEvent.click(
      await within(linksRegion).findByRole('button', {
        name: 'Add link.kind to chat',
      })
    )
    expect(latestAttached).toHaveLength(4)
    expect(latestAttached[3]?.key).toContain('link-field:')
    expect(latestAttached[3]?.text).toContain('Link field: link.kind')
  })

  it('surfaces inspect_span error even when overlay.fields is empty', async () => {
    const onInspectSpan = vi.fn(() =>
      Promise.reject(new Error('Span lookup failed'))
    )
    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: buildIllustration(),
        onInspectSpan,
      },
    })
    const dbRow = await waitFor(() => {
      const el = container.querySelector('tr[data-span-id="0000000000000002"]')
      expect(el).toBeTruthy()
      return el!
    })
    await fireEvent.click(dbRow)
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    await waitFor(() => {
      expect(within(detail).getByRole('alert')).toHaveTextContent(
        'Span lookup failed'
      )
    })
  })

  it('validates block status, tone, optional strings, per-kind overlay, and optional frame fields strictly', () => {
    const validBase = {
      version: 1,
      title: 'Strict validation',
      mode: 'stack' as const,
      blocks: [
        {
          id: 'b1',
          kind: 'trace_waterfall' as const,
          title: 'Trace',
          note: 'Note',
          notice: 'Notice',
          tone: 'warning' as const,
          status: 'ok' as const,
          summary: 'ok',
          overlay: {
            focusSpanId: 'sp1',
            highlightSpanIds: ['sp1'],
            fields: ['http.route'],
          },
          traceWaterfall: {
            traceId: TRACE_ID,
            spanCount: 1,
            logCount: 0,
            encoding: 'arrow-handle' as const,
            traceHandleId: 'h1',
          },
        },
      ],
    }
    expect(isResolvedIllustration(validBase)).toBe(true)

    const withBlock = (override: Record<string, unknown>) =>
      isResolvedIllustration({
        ...validBase,
        blocks: [{ ...validBase.blocks[0], ...override }],
      })

    expect(withBlock({ status: 'unknown' })).toBe(false)
    expect(withBlock({ tone: 'loud' })).toBe(false)
    expect(withBlock({ title: 123 })).toBe(false)
    expect(withBlock({ note: false })).toBe(false)
    expect(withBlock({ notice: {} })).toBe(false)
    expect(withBlock({ overlay: { highlightSpanIds: [123] } })).toBe(false)
    expect(withBlock({ overlay: { fields: 'http.route' } })).toBe(false)
    expect(
      withBlock({
        traceWaterfall: {
          traceId: TRACE_ID,
          encoding: 'arrow-handle',
          traceHandleId: 42,
        },
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'm1',
            kind: 'metric_chart',
            status: 'ok',
            summary: 'm',
            overlay: { view: 'bogus' },
            metricChart: {
              metricRef: 'r',
              name: 'n',
              metricType: 'Sum',
              encoding: 'arrow-ipc-base64',
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'm2',
            kind: 'metric_chart',
            status: 'ok',
            summary: 'm',
            metricChart: {
              metricRef: 'r',
              name: 'n',
              metricType: 'Sum',
              encoding: 'arrow-ipc-base64',
              isMonotonic: 'yes',
            },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'm3',
            kind: 'metric_chart',
            status: 'ok',
            summary: 'm',
            metricChart: {
              metricRef: 'r',
              name: 'n',
              metricType: 'Sum',
              encoding: 'arrow-ipc-base64',
              serviceName: 'checkout',
              unit: 'ms',
              isMonotonic: true,
              metricFrame: 'abc',
              aggregateHandleId: 'h2',
            },
          },
        ],
      })
    ).toBe(true)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'sm',
            kind: 'service_map',
            status: 'truncated',
            summary: 'sm',
            overlay: { orientation: 'diagonal' },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'p1',
            kind: 'eval_pareto',
            status: 'truncated',
            summary: 'p',
            overlay: { xScaleMode: 'sqrt' },
          },
        ],
      })
    ).toBe(false)

    expect(
      isResolvedIllustration({
        ...validBase,
        blocks: [
          {
            id: 'rt',
            kind: 'eval_run_tree',
            status: 'truncated',
            summary: 'rt',
            overlay: { outcomes: ['invalid_outcome'] },
          },
        ],
      })
    ).toBe(false)

    for (const badIndex of [1.5, Number.NaN, Number.POSITIVE_INFINITY, '0']) {
      expect(
        isResolvedIllustration({
          ...validBase,
          blocks: [
            {
              id: 'sc',
              kind: 'eval_step_chart',
              status: 'truncated',
              summary: 'sc',
              overlay: { metric: 'tokens', activeStepIndex: badIndex },
            },
          ],
        })
      ).toBe(false)
    }
  })
})

describe('McpCanvasApp host bridge', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  function stubAppBridge(options?: {
    connectImpl?: () => Promise<void>
    canAttach?: boolean
  }) {
    const connectSpy = vi
      .spyOn(App.prototype, 'connect')
      .mockImplementation(() =>
        options?.connectImpl ? options.connectImpl() : Promise.resolve()
      )
    vi.spyOn(App.prototype, 'getHostContext').mockReturnValue({ theme: 'dark' })
    vi.spyOn(App.prototype, 'getHostCapabilities').mockReturnValue(
      options?.canAttach === false ? {} : { updateModelContext: {} }
    )
    const closeSpy = vi.spyOn(App.prototype, 'close').mockResolvedValue()
    return {
      get app(): App {
        const ctx = connectSpy.mock.contexts[0]
        if (!(ctx instanceof App)) {
          throw new Error('Expected App instance to be connected')
        }
        return ctx
      },
      get connected() {
        return connectSpy.mock.contexts.length > 0
      },
      closeSpy,
    }
  }

  it('handles ontoolresult errors, invalid payloads, clearing attachedItems, and teardown cleanup', async () => {
    const bridge = stubAppBridge()
    const updateSpy = vi
      .spyOn(App.prototype, 'updateModelContext')
      .mockResolvedValue({})
    const { container, unmount } = render(McpCanvasApp)

    await waitFor(() => {
      expect(bridge.connected).toBe(true)
    })

    // Deliver a valid trace illustration and attach a span
    const valid = buildIllustration()
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: valid,
    })
    const dbRow = await waitFor(() => {
      const el = container.querySelector('tr[data-span-id="0000000000000002"]')
      expect(el).toBeTruthy()
      return el!
    })
    vi.spyOn(App.prototype, 'callServerTool').mockResolvedValue({
      content: [],
      structuredContent: {
        traceId: TRACE_ID,
        spanId: '0000000000000002',
        encoding: 'arrow-ipc-base64',
        spanFrame: buildSpanArrowBase64('0000000000000002'),
      },
    })
    await fireEvent.click(dbRow)
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    const addBtn = within(detail).getByRole('button', {
      name: 'Add span to chat',
    })
    await waitFor(() => {
      expect(addBtn).not.toBeDisabled()
    })
    await fireEvent.click(addBtn)
    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledTimes(1)
    })

    // Delivering a new valid illustration clears attachedItems
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: buildIllustration(),
    })
    await tick()
    await waitFor(() => {
      expect(
        screen.queryByRole('button', { name: 'Remove span from chat' })
      ).toBeNull()
    })

    // isError: true clears the stale illustration and surfaces server text
    bridge.app.ontoolresult?.({
      isError: true,
      content: [{ type: 'text', text: 'Query timed out' }],
    })
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent('Query timed out')
    })

    // Invalid structuredContent renders error instead of staying waiting/stale
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: {
        version: 1,
        title: 'Bad',
        mode: 'stack',
        blocks: 'no',
      },
    })
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Telemetry illustration payload was invalid or missing.'
      )
    })

    expect(bridge.app.onteardown).toBeTypeOf('function')
    unmount()
    expect(bridge.closeSpy).toHaveBeenCalledTimes(1)
  })

  it('surfaces connect rejection cleanly without throwing', async () => {
    stubAppBridge({
      connectImpl: () => Promise.reject(new Error('Host refused handshake')),
    })
    render(McpCanvasApp)
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Failed to connect to MCP host: Host refused handshake'
      )
    })
  })

  it('throws server error messages when callServerTool returns isError: true', async () => {
    const bridge = stubAppBridge()
    vi.spyOn(App.prototype, 'callServerTool').mockResolvedValue({
      isError: true,
      content: [{ type: 'text', text: 'Arrow handle expired' }],
    })
    const { container } = render(McpCanvasApp)
    await waitFor(() => {
      expect(bridge.connected).toBe(true)
    })

    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: {
        version: 1,
        title: 'Spilled trace',
        mode: 'stack',
        blocks: [
          {
            id: 'spilled',
            kind: 'trace_waterfall',
            status: 'ok',
            summary: 'Spilled trace',
            traceWaterfall: {
              traceId: TRACE_ID,
              spanCount: 2,
              logCount: 0,
              encoding: 'arrow-handle',
              traceHandleId: 'expired-handle',
            },
          },
        ],
      },
    })
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Arrow handle expired'
      )
    })

    // inspect_span isError: true surfaces real server message
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: buildIllustration(),
    })
    vi.spyOn(App.prototype, 'callServerTool').mockResolvedValue({
      isError: true,
      content: [{ type: 'text', text: 'Span access denied' }],
    })
    const dbRow = await waitFor(() => {
      const el = container.querySelector('tr[data-span-id="0000000000000002"]')
      expect(el).toBeTruthy()
      return el!
    })
    await fireEvent.click(dbRow)
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    await waitFor(() => {
      expect(within(detail).getByRole('alert')).toHaveTextContent(
        'Span access denied'
      )
    })
  })

  it('rolls back attachedItems when updateModelContext fails and serializes consecutive toggles', async () => {
    const bridge = stubAppBridge()
    let rejectFirst!: (err: Error) => void
    let callCount = 0
    const updateSpy = vi
      .spyOn(App.prototype, 'updateModelContext')
      .mockImplementation(() => {
        callCount += 1
        if (callCount === 1) {
          return new Promise((_, reject) => {
            rejectFirst = reject
          })
        }
        return Promise.resolve({})
      })
    vi.spyOn(App.prototype, 'callServerTool').mockResolvedValue({
      content: [],
      structuredContent: {
        traceId: TRACE_ID,
        spanId: '0000000000000002',
        encoding: 'arrow-ipc-base64',
        spanFrame: buildSpanArrowBase64('0000000000000002'),
      },
    })
    const { container } = render(McpCanvasApp)
    await waitFor(() => {
      expect(bridge.connected).toBe(true)
    })
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: buildIllustration(),
    })
    const dbRow = await waitFor(() => {
      const el = container.querySelector('tr[data-span-id="0000000000000002"]')
      expect(el).toBeTruthy()
      return el!
    })
    await fireEvent.click(dbRow)
    const detail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    const addBtn = within(detail).getByRole('button', {
      name: 'Add span to chat',
    })
    await waitFor(() => {
      expect(addBtn).not.toBeDisabled()
    })

    // First click optimistically marks attached, then fails and rolls back
    await fireEvent.click(addBtn)
    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledTimes(1)
    })
    expect(
      within(detail).getByRole('button', { name: 'Remove span from chat' })
    ).toHaveAttribute('aria-pressed', 'true')

    rejectFirst(new Error('Context quota exceeded'))
    await waitFor(() => {
      expect(screen.getByRole('alert')).toHaveTextContent(
        'Context quota exceeded'
      )
    })
    expect(
      within(detail).getByRole('button', { name: 'Add span to chat' })
    ).toHaveAttribute('aria-pressed', 'false')

    // Second click succeeds and stays attached
    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Add span to chat' })
    )
    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledTimes(2)
      expect(
        within(detail).getByRole('button', { name: 'Remove span from chat' })
      ).toHaveAttribute('aria-pressed', 'true')
    })
  })

  it('parses overlay: null out at the boundary and rejects malformed non-null overlays', async () => {
    const baseBlock = {
      id: 'b1',
      kind: 'eval_pareto',
      status: 'empty',
      summary: 'No runs',
      overlay: null,
    }
    const withNullOverlay = {
      version: 1,
      title: 'Null overlay payload',
      mode: 'stack',
      blocks: [baseBlock],
    }
    if (!isWireResolvedIllustration(withNullOverlay)) {
      throw new Error('Expected withNullOverlay to pass wire guard')
    }
    const parsed = normalizeResolvedIllustration(withNullOverlay)
    expect('overlay' in parsed.blocks[0]).toBe(false)
    expect(isResolvedIllustration(withNullOverlay)).toBe(true)

    const bridge = stubAppBridge()
    const { container } = render(McpCanvasApp)
    await waitFor(() => {
      expect(bridge.connected).toBe(true)
    })
    bridge.app.ontoolresult?.({
      content: [],
      structuredContent: withNullOverlay,
    })
    await waitFor(() => {
      expect(container.textContent).toContain('No runs')
    })
    expect(container.textContent).not.toContain(
      'Telemetry illustration payload was invalid or missing.'
    )

    expect(
      isWireResolvedIllustration({
        version: 1,
        title: 'Bad overlay payload',
        mode: 'stack',
        blocks: [{ ...baseBlock, overlay: [] }],
      })
    ).toBe(false)
    expect(
      isWireResolvedIllustration({
        version: 1,
        title: 'Bad overlay payload',
        mode: 'stack',
        blocks: [
          {
            id: 'b1',
            kind: 'eval_step_chart',
            status: 'empty',
            summary: 'No case',
            overlay: { activeStepIndex: 1.5 },
          },
        ],
      })
    ).toBe(false)
  })

  it('partitions standalone services into an HTML shelf without dimming connected SVG nodes on hover', async () => {
    vi.spyOn(HTMLElement.prototype, 'clientWidth', 'get').mockReturnValue(900)
    vi.spyOn(HTMLElement.prototype, 'clientHeight', 'get').mockReturnValue(360)

    const mkSvc = (name: string, spans: number): ServiceSummary => ({
      serviceIdentity: name,
      serviceName: name,
      serviceNamespace: '',
      traceCount: 1,
      spanCount: spans,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
      exemplarCount: 0,
      logSeverityCounts: {
        trace: 0,
        debug: 0,
        info: 0,
        warn: 0,
        error: 0,
        fatal: 0,
        other: 0,
      },
      lastSeen: '2000',
    })
    const api = mkSvc('api', 5)
    const db = mkSvc('db', 3)
    const worker = mkSvc('worker', 2)

    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Service map shelf test',
          mode: 'stack',
          blocks: [
            {
              id: 'sm-shelf',
              kind: 'service_map',
              status: 'ok',
              summary: 'Map',
              serviceMap: {
                services: [api, db, worker],
                connections: [
                  {
                    source: api,
                    target: db,
                    spanCount: 4,
                    traceCount: 2,
                    errorSpanCount: 0,
                  },
                ],
                totalServices: 3,
                truncated: false,
              },
            },
          ],
        },
        onAttachedContextsChange: () => {},
      },
    })

    const shelf = await waitFor(() =>
      screen.getByRole('region', { name: 'Standalone services' })
    )
    expect(within(shelf).getByText('[1]')).toBeInTheDocument()
    const workerPill = within(shelf).getByRole('button', { name: 'worker' })
    const canvas = container.querySelector('.mcp-service-map__canvas')!
    const apiPill = await waitFor(() => {
      const btn = canvas.querySelector<HTMLButtonElement>('button[title="api"]')
      if (!btn) throw new Error('waiting for api pill')
      return btn
    })
    const dbPill =
      canvas.querySelector<HTMLButtonElement>('button[title="db"]')!
    expect(apiPill).not.toBeNull()
    expect(dbPill).not.toBeNull()
    expect(canvas.querySelector('button[title="worker"]')).toBeNull()

    await fireEvent.mouseEnter(workerPill)
    expect(apiPill).not.toHaveAttribute('data-dimmed')
    expect(dbPill).not.toHaveAttribute('data-dimmed')
  })

  it('hides the SVG canvas and graph controls when all services are standalone', async () => {
    const solo: ServiceSummary = {
      serviceIdentity: 'solo',
      serviceName: 'solo',
      serviceNamespace: '',
      traceCount: 1,
      spanCount: 1,
      errorSpanCount: 0,
      logCount: 0,
      errorLogCount: 0,
      metricCount: 0,
      dataPointCount: 0,
      exemplarCount: 0,
      logSeverityCounts: {
        trace: 0,
        debug: 0,
        info: 0,
        warn: 0,
        error: 0,
        fatal: 0,
        other: 0,
      },
      lastSeen: '2000',
    }
    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Solo services',
          mode: 'stack',
          blocks: [
            {
              id: 'sm-solo',
              kind: 'service_map',
              status: 'ok',
              summary: 'Solo',
              serviceMap: {
                services: [solo],
                connections: [],
                totalServices: 1,
                truncated: false,
              },
            },
          ],
        },
        onAttachedContextsChange: () => {},
      },
    })

    const shelf = await waitFor(() =>
      screen.getByRole('region', { name: 'Standalone services' })
    )
    expect(
      within(shelf).getByRole('button', { name: 'solo' })
    ).toBeInTheDocument()
    expect(container.querySelector('.mcp-service-map__canvas')).toBeNull()
    expect(
      screen.queryByRole('radiogroup', { name: 'Service map orientation' })
    ).toBeNull()
  })

  it('selects an overview bubble, attaches exact RFC3339 filters, and hides it when legend-filtered', async () => {
    const onAttach = vi.fn<(items: AttachedContextItem[]) => void>()
    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Overview click test',
          mode: 'stack',
          blocks: [
            {
              id: 'ov-click',
              kind: 'overview_bubble',
              status: 'ok',
              summary: 'Home overview',
              overviewBubble: {
                signal: 'home',
                bucketCount: 2,
                overview: {
                  startTime: '1700000000000000000',
                  endTime: '1700000120000000000',
                  bucketWidthNs: '60000000000',
                  buckets: [
                    {
                      bucketStart: '1700000000000000000',
                      serviceIdentity: 'api',
                      serviceName: 'api',
                      serviceNamespace: 'prod',
                      totalCount: 10,
                      traceCount: 4,
                      metricDatapointCount: 3,
                      logCount: 3,
                      errorSpanCount: 1,
                      errorLogCount: 0,
                      errorCount: 1,
                    },
                    {
                      bucketStart: '1700000060000000000',
                      serviceIdentity: 'db',
                      serviceName: 'db',
                      serviceNamespace: 'prod',
                      totalCount: 5,
                      traceCount: 5,
                      metricDatapointCount: 0,
                      logCount: 0,
                      errorSpanCount: 0,
                      errorLogCount: 0,
                      errorCount: 0,
                    },
                  ],
                },
              },
            },
          ],
        },
        onAttachedContextsChange: onAttach,
      },
    })

    const apiBubble = await waitFor(() =>
      container.querySelector('[data-group-key="api"]')
    )
    expect(apiBubble).not.toBeNull()
    await fireEvent.click(apiBubble!)

    const detail = await waitFor(() =>
      screen.getByRole('region', { name: 'Selected bucket details' })
    )
    await fireEvent.click(
      within(detail).getByRole('button', { name: 'Add selection to chat' })
    )
    expect(onAttach).toHaveBeenCalledTimes(1)
    const attachedText = onAttach.mock.calls[0]![0][0]!.text
    expect(attachedText).toContain('signal: home')
    expect(attachedText).toContain('serviceName: api')
    expect(attachedText).toContain('serviceNamespace: prod')
    expect(attachedText).toContain('startTime: 2023-11-14T22:13:20Z')
    expect(attachedText).toContain('endTime: 2023-11-14T22:14:20Z')

    // Isolating db in the legend hides api and removes the stale detail strip.
    const legend = screen.getByRole('group', { name: 'Series legend' })
    await fireEvent.click(within(legend).getByRole('button', { name: /db/i }))
    await waitFor(() => {
      expect(
        screen.queryByRole('region', { name: 'Selected bucket details' })
      ).toBeNull()
    })
  })

  it('keeps visited outer tabs mounted without re-fetching Arrow frames', async () => {
    const fetchFrame = vi.fn(async () => buildTraceArrowBase64())
    render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Tabbed views',
          mode: 'tabs',
          blocks: [
            {
              id: 'tab-trace',
              kind: 'trace_waterfall',
              title: 'Trace view',
              status: 'ok',
              summary: 'Trace',
              traceWaterfall: {
                encoding: 'arrow-handle',
                traceHandleId: 'h-trace-1',
                traceId: TRACE_ID,
                spanCount: 2,
                logCount: 0,
              },
            },
            {
              id: 'tab-empty',
              kind: 'service_map',
              title: 'Service view',
              status: 'ok',
              summary: 'Map',
              serviceMap: {
                services: [],
                connections: [],
                totalServices: 0,
                truncated: false,
              },
            },
          ],
        },
        onFetchArrowFrame: fetchFrame,
        onAttachedContextsChange: () => {},
      },
    })

    await waitFor(() => {
      expect(fetchFrame).toHaveBeenCalledTimes(1)
    })
    await fireEvent.click(screen.getByRole('tab', { name: 'Service view' }))
    expect(screen.getByText('No services observed.')).toBeVisible()
    await fireEvent.click(screen.getByRole('tab', { name: 'Trace view' }))
    expect(fetchFrame).toHaveBeenCalledTimes(1)
  })

  it('renders bare transparent surfaces across MCP blocks and detail bubbles without carried-over pill or join chrome', async () => {
    resetEvalCollapseStoreForTests()
    const runsTable = evalRunSummariesTable([
      {
        id: 'pareto-a',
        evaluation: 'bench',
        name: 'alpha',
        source: 'harbor',
        model: 'claude-sonnet-4-6',
        observedTimestamp: 1_700_000_100_000_000_000n,
        duration: 20_000_000_000n,
        totalTokens: 5_000n,
        totalCost: 0.05,
        costCurrency: 'USD',
        caseCount: 2,
        resultCount: 2,
        passedCount: 1,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        passRate: 0.5,
        toolCallCount: 1,
        hasToolError: false,
      },
      {
        id: 'pareto-b',
        evaluation: 'bench',
        name: 'beta',
        source: 'harbor',
        model: 'openai/gpt-5-mini',
        observedTimestamp: 1_700_000_200_000_000_000n,
        duration: 10_000_000_000n,
        totalTokens: 3_000n,
        totalCost: 0.02,
        costCurrency: 'USD',
        caseCount: 2,
        resultCount: 2,
        passedCount: 2,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        passRate: 1,
        toolCallCount: 1,
        hasToolError: false,
      },
    ])
    const runFrame = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalRunViewTable({
            run: {
              id: 'pareto-a',
              evaluation: 'bench',
              name: 'alpha',
              source: 'harbor',
              model: 'claude-sonnet-4-6',
              observedTimestamp: 1_700_000_100_000_000_000n,
              caseCount: 1,
              resultCount: 1,
              passedCount: 1,
              failedCount: 0,
              hasPassRule: true,
              hasError: false,
              toolCallCount: 0,
              hasToolError: false,
            },
            comparableRunIDs: [],
            graders: ['reward'],
            cases: [
              {
                id: 'c1',
                sourceCaseID: 'c1',
                compareKey: 'c1',
                ordinal: 0,
                name: 'Case one',
                hasError: false,
                toolCallCount: 0,
                hasToolError: false,
              },
            ],
            results: [
              {
                id: 'r1',
                caseID: 'c1',
                ordinal: 0,
                status: 'passed',
                hasError: false,
                stepCount: 0,
                turnCount: 0,
                toolCallCount: 0,
                hasToolError: false,
              },
            ],
            grades: [
              {
                id: 'g1',
                resultID: 'r1',
                caseID: 'c1',
                name: 'reward',
                score: 1,
                passed: true,
              },
            ],
            steps: [],
          }),
          'stream'
        )
      )
    )
    const runFrameB = encodeBase64(
      new Uint8Array(
        tableToIPC(
          evalRunViewTable({
            run: {
              id: 'pareto-b',
              evaluation: 'bench',
              name: 'beta',
              source: 'harbor',
              model: 'openai/gpt-5-mini',
              observedTimestamp: 1_700_000_200_000_000_000n,
              caseCount: 1,
              resultCount: 1,
              passedCount: 1,
              failedCount: 0,
              hasPassRule: true,
              hasError: false,
              toolCallCount: 0,
              hasToolError: false,
            },
            comparableRunIDs: [],
            graders: ['reward'],
            cases: [
              {
                id: 'c1-b',
                sourceCaseID: 'c1',
                compareKey: 'c1',
                ordinal: 0,
                name: 'Case one',
                hasError: false,
                toolCallCount: 0,
                hasToolError: false,
              },
            ],
            results: [
              {
                id: 'r1-b',
                caseID: 'c1-b',
                ordinal: 0,
                status: 'passed',
                hasError: false,
                stepCount: 0,
                turnCount: 0,
                toolCallCount: 0,
                hasToolError: false,
              },
            ],
            grades: [
              {
                id: 'g1-b',
                resultID: 'r1-b',
                caseID: 'c1-b',
                name: 'reward',
                score: 1,
                passed: true,
              },
            ],
            steps: [],
          }),
          'stream'
        )
      )
    )
    const { container } = render(McpCanvasApp, {
      props: {
        initialIllustration: {
          version: 1,
          title: 'Bare surface check',
          mode: 'stack',
          blocks: [
            {
              id: 'wf',
              kind: 'trace_waterfall',
              status: 'ok',
              summary: 'Trace',
              overlay: {
                highlightSpanIds: ['0000000000000001', '0000000000000002'],
              },
              traceWaterfall: {
                traceId: TRACE_ID,
                spanCount: 2,
                logCount: 0,
                encoding: 'arrow-ipc-base64',
                traceFrame: buildTraceArrowBase64(),
              },
            },
            {
              id: 'err',
              kind: 'trace_waterfall',
              status: 'error',
              notice: 'Trace load failed.',
              summary: 'Error',
            },
            {
              id: 'pareto',
              kind: 'eval_pareto',
              status: 'ok',
              summary: 'Pareto',
              evalPareto: {
                datasets: ['bench'],
                runCount: 2,
                encoding: 'arrow-ipc-base64',
                runsFrame: encodeBase64(
                  new Uint8Array(tableToIPC(runsTable, 'stream'))
                ),
              },
            },
            {
              id: 'tree-single',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: 'Single run',
              evalRunTree: {
                baseRunId: 'pareto-a',
                encoding: 'arrow-ipc-base64',
                runFrames: [{ runId: 'pareto-a', frame: runFrame }],
              },
            },
            {
              id: 'tree-compare',
              kind: 'eval_run_tree',
              status: 'ok',
              summary: 'Compare runs',
              evalRunTree: {
                baseRunId: 'pareto-a',
                compareRunIds: ['pareto-b'],
                encoding: 'arrow-ipc-base64',
                runFrames: [
                  { runId: 'pareto-a', frame: runFrame },
                  { runId: 'pareto-b', frame: runFrameB },
                ],
              },
            },
          ],
        },
      },
    })

    await waitFor(() => {
      expect(
        container.querySelector('tr[data-span-id="0000000000000002"]')
      ).toBeInTheDocument()
      expect(container.querySelector('.eval-pareto-chart')).toBeInTheDocument()
      expect(container.querySelector('.eval-run-tree')).toBeInTheDocument()
      expect(container.querySelector('.eval-compare-tree')).toBeInTheDocument()
    })

    expect(container.querySelectorAll('.pane-header--pill')).toHaveLength(0)
    expect(container.querySelector('.waterfall-view--bare')).toBeInTheDocument()
    expect(
      container.querySelector('.eval-pareto-chart--bare')
    ).toBeInTheDocument()
    expect(container.querySelector('.eval-pareto-frontier-halo')).toBeNull()
    expect(container.querySelector('.eval-run-tree--bare')).toBeInTheDocument()
    expect(
      container.querySelector('.eval-compare-tree--bare')
    ).toBeInTheDocument()
    expect(
      container.querySelectorAll('.resizable-table--bare').length
    ).toBeGreaterThanOrEqual(2)
    expect(container.querySelector('.error-notice--bare')).toBeInTheDocument()
    expect(
      container.querySelectorAll('.chart-axis-control__trigger--bare')
    ).toHaveLength(1)
    expect(
      container.querySelectorAll(
        '.chart-axis-control__trigger:not(.chart-axis-control__trigger--bare)'
      )
    ).toHaveLength(0)
    expect(
      container.querySelector('.eval-overview-base-picker__trigger--bare')
    ).toBeInTheDocument()

    const rootRow = container.querySelector(
      'tr[data-span-id="0000000000000001"]'
    )
    const dbRow = container.querySelector('tr[data-span-id="0000000000000002"]')
    expect(rootRow).toHaveAttribute('data-highlighted', 'true')
    expect(dbRow).toHaveAttribute('data-highlighted', 'true')
    expect(rootRow).not.toHaveClass('waterfall-row--joined-after')
    expect(dbRow).not.toHaveClass('waterfall-row--joined-before')

    await fireEvent.click(dbRow!)
    const spanDetail = await screen.findByRole('region', {
      name: 'Selected span details',
    })
    expect(
      spanDetail.querySelector('.detail-bubble__disclosure--bare')
    ).toBeInTheDocument()
    expect(
      spanDetail.querySelector('.detail-bubble__heading--bare')
    ).toBeInTheDocument()
  })

  it('does not persist theme mode when persist is false and tracks live host context changes', async () => {
    localStorage.clear()
    setThemeMode('dark', { animate: false, persist: false })
    expect(localStorage.getItem('theme-mode')).toBeNull()
    expect(localStorage.getItem('theme')).toBeNull()

    function hostStyles(overrides: Partial<McpUiStyles>) {
      // SAFETY: McpUiStyles is typed as a total record of optional style values
      // (`Record<key, string | undefined>`), so omitted keys mean undefined at runtime.
      return { variables: overrides as McpUiStyles }
    }

    const bridge = stubAppBridge()
    vi.spyOn(App.prototype, 'getHostContext').mockReturnValue({
      theme: 'dark',
      styles: hostStyles({
        '--color-background-primary': '#181a1f',
        '--color-text-primary': '#e6e8ec',
      }),
    })
    const { unmount } = render(McpCanvasApp)

    await waitFor(() => {
      expect(bridge.connected).toBe(true)
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'dark'
      )
    })
    expect(
      document.documentElement.style.getPropertyValue(
        '--color-background-primary'
      )
    ).toBe('#181a1f')
    expect(localStorage.getItem('theme-mode')).toBeNull()

    // Switch to light with no styles.variables: stale dark host vars are pruned.
    bridge.app.onhostcontextchanged?.({ theme: 'light' })
    expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
      'light'
    )
    expect(
      document.documentElement.style.getPropertyValue(
        '--color-background-primary'
      )
    ).toBe('')
    expect(
      document.documentElement.style.getPropertyValue('--color-text-primary')
    ).toBe('')
    expect(localStorage.getItem('theme-mode')).toBeNull()

    // Partial variables update prunes omitted tracked keys.
    bridge.app.onhostcontextchanged?.({
      theme: 'dark',
      styles: hostStyles({
        '--color-background-primary': '#101216',
        '--color-border-primary': '#2c313c',
      }),
    })
    bridge.app.onhostcontextchanged?.({
      styles: hostStyles({
        '--color-background-primary': '#12151b',
      }),
    })
    expect(
      document.documentElement.style.getPropertyValue(
        '--color-background-primary'
      )
    ).toBe('#12151b')
    expect(
      document.documentElement.style.getPropertyValue('--color-border-primary')
    ).toBe('')

    unmount()
    expect(
      document.documentElement.style.getPropertyValue(
        '--color-background-primary'
      )
    ).toBe('')
  })

  it('infers scheme from host background colour and keeps system mode when host sends neither', async () => {
    const matchListeners: Array<(event: MediaQueryListEvent) => void> = []
    let prefersDark = false
    const originalMatchMedia = window.matchMedia
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: query === '(prefers-color-scheme: dark)' ? prefersDark : false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: (
        _event: string,
        listener: (event: MediaQueryListEvent) => void
      ) => {
        matchListeners.push(listener)
      },
      removeEventListener: () => {},
      dispatchEvent: () => true,
    }))

    try {
      const bridge = stubAppBridge()
      vi.spyOn(App.prototype, 'getHostContext').mockReturnValue({})
      const { unmount } = render(McpCanvasApp)

      await waitFor(() => {
        expect(bridge.connected).toBe(true)
        expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
          'light'
        )
      })

      // OS dark change propagates because host sent no explicit theme or bg.
      prefersDark = true
      for (const listener of matchListeners) {
        listener({ matches: true } as MediaQueryListEvent)
      }
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'dark'
      )

      // Host sends only a light background variable -> switches to light.
      // SAFETY: McpUiStyles is a total record of optional values at runtime.
      bridge.app.onhostcontextchanged?.({
        styles: {
          variables: {
            '--color-background-primary': '#fefefe',
          } as McpUiStyles,
        },
      })
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'light'
      )

      // Teardown clears applied host CSS variables.
      await bridge.app.onteardown?.({}, {} as never)
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('')
      unmount()
    } finally {
      window.matchMedia = originalMatchMedia
    }
  })

  it('preserves inferred theme on unrelated partial updates, keeps same-scheme vars, and prunes on opposite-scheme flip', async () => {
    const originalMatchMedia = window.matchMedia
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => true,
    }))

    function hostStyles(overrides: Partial<McpUiStyles>) {
      // SAFETY: McpUiStyles is typed as a total record of optional style values
      // (`Record<key, string | undefined>`), so omitted keys mean undefined at runtime.
      return { variables: overrides as McpUiStyles }
    }

    try {
      const bridge = stubAppBridge()
      vi.spyOn(App.prototype, 'getHostContext').mockReturnValue({
        styles: hostStyles({
          '--color-background-primary': '#141926',
          '--color-text-primary': '#e6e8ec',
        }),
      })
      const { unmount } = render(McpCanvasApp)

      await waitFor(() => {
        expect(bridge.connected).toBe(true)
        expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
          'dark'
        )
      })
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('#141926')
      expect(
        document.documentElement.style.getPropertyValue('--color-text-primary')
      ).toBe('#e6e8ec')

      // Unrelated partial update keeps inferred dark scheme even though OS is light.
      bridge.app.onhostcontextchanged?.({
        containerDimensions: { maxHeight: 500 },
      })
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'dark'
      )
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('#141926')

      // Same-scheme explicit theme with no variables preserves active host CSS vars.
      bridge.app.onhostcontextchanged?.({ theme: 'dark' })
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'dark'
      )
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('#141926')
      expect(
        document.documentElement.style.getPropertyValue('--color-text-primary')
      ).toBe('#e6e8ec')

      // Opposite-scheme explicit theme with no variables prunes stale dark vars and flips.
      bridge.app.onhostcontextchanged?.({ theme: 'light' })
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'light'
      )
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('')
      expect(
        document.documentElement.style.getPropertyValue('--color-text-primary')
      ).toBe('')
      unmount()
    } finally {
      window.matchMedia = originalMatchMedia
    }
  })

  it('prunes stale dark host CSS variables when flipping directly from inferred dark to explicit light', async () => {
    const originalMatchMedia = window.matchMedia
    window.matchMedia = vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: () => {},
      removeListener: () => {},
      addEventListener: () => {},
      removeEventListener: () => {},
      dispatchEvent: () => true,
    }))

    function hostStyles(overrides: Partial<McpUiStyles>) {
      // SAFETY: McpUiStyles is typed as a total record of optional style values
      // (`Record<key, string | undefined>`), so omitted keys mean undefined at runtime.
      return { variables: overrides as McpUiStyles }
    }

    try {
      const bridge = stubAppBridge()
      vi.spyOn(App.prototype, 'getHostContext').mockReturnValue({
        styles: hostStyles({
          '--color-background-primary': '#141926',
          '--color-text-primary': '#e6e8ec',
        }),
      })
      const { unmount } = render(McpCanvasApp)
      await waitFor(() => {
        expect(bridge.connected).toBe(true)
        expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
          'dark'
        )
      })
      bridge.app.onhostcontextchanged?.({ theme: 'light' })
      expect(document.documentElement.getAttribute('data-color-scheme')).toBe(
        'light'
      )
      expect(
        document.documentElement.style.getPropertyValue(
          '--color-background-primary'
        )
      ).toBe('')
      expect(
        document.documentElement.style.getPropertyValue('--color-text-primary')
      ).toBe('')
      unmount()
    } finally {
      window.matchMedia = originalMatchMedia
    }
  })
})
