// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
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
import type { TraceFixture } from '@/test/fixtures/telemetry-fixture-types'
import McpCanvasApp from './McpCanvasApp.svelte'
import type {
  AttachedContextItem,
  ResolvedIllustration,
  SpanInspectResult,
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
  const overlay: NonNullable<
    ResolvedIllustration['blocks'][number]['overlay']
  > = {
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
      expect(screen.getByText('db.query')).toBeInTheDocument()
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
      expect(screen.getByText('db.query')).toBeInTheDocument()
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
})
