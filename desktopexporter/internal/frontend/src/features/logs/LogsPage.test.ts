// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { act, fireEvent, screen, waitFor } from '@testing-library/svelte'
import { tick } from 'svelte'
import LogsPage from './LogsPage.svelte'
import type {
  LogSummary,
  LogData,
  LogsOverview,
  Stats,
} from '@/types/api-types'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import { navigateToItem } from '@/route'
import { overviewPreference } from '@/state/overview-preference.svelte'

const {
  searchLogPage,
  getLog,
  getLogsOverview,
  getStats,
  getLogAttributeDefinitions,
  getLogErrorNavigation,
} = vi.hoisted(() => ({
  searchLogPage: vi.fn(),
  getLog: vi.fn(),
  getLogsOverview: vi.fn(),
  getStats: vi.fn(),
  getLogAttributeDefinitions: vi.fn(),
  getLogErrorNavigation: vi.fn(),
}))

vi.mock('@/services/telemetry-service', async importOriginal => {
  const actual =
    await importOriginal<typeof import('@/services/telemetry-service')>()
  return {
    ...actual,
    telemetryAPI: {
      ...actual.telemetryAPI,
      searchLogPage,
      getLog,
      getLogsOverview,
      getStats,
      getLogAttributeDefinitions,
      getLogErrorNavigation,
    },
  }
})

function makeLogSummary(): LogSummary {
  return {
    logRef: 'log-1',
    timestamp: 1_700_000_000_000_000_000n,
    severityText: 'ERROR',
    severityNumber: 17,
    serviceName: 'checkout-api',
    bodyPreview: 'payment declined',
  }
}

function makeLogData(body: string): LogData {
  return {
    logRef: 'log-1',
    timestamp: 1_700_000_000_000_000_000n,
    observedTimestamp: 1_700_000_000_000_000_000n,
    traceId: null,
    spanId: null,
    severityText: 'ERROR',
    severityNumber: 17,
    body: { kind: 'string', value: body },
    resource: { attributes: [], droppedAttributesCount: 0 },
    scope: { name: '', version: '', attributes: [], droppedAttributesCount: 0 },
    attributes: [],
    droppedAttributesCount: 0,
    flags: 0,
    eventName: '',
  }
}

function makeStats(): Stats {
  return {
    traces: {
      traceCount: 0,
      spanCount: 0,
      serviceCount: 0,
      errorCount: 0,
      lastReceived: null,
    },
    logs: { logCount: 1, errorCount: 1, lastReceived: null },
    metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
    rejections: [],
  }
}

const EMPTY_OVERVIEW: LogsOverview = {
  startTime: null,
  endTime: null,
  bucketWidthNs: null,
  buckets: [],
}

beforeEach(() => {
  localStorage.clear()
  overviewPreference.setOpen(true)
  searchLogPage.mockReset()
  getLog.mockReset()
  getLogsOverview.mockReset()
  getLogsOverview.mockResolvedValue(EMPTY_OVERVIEW)
  getStats.mockReset()
  getLogAttributeDefinitions.mockReset()
  getLogAttributeDefinitions.mockResolvedValue([])
  getLogErrorNavigation.mockReset()
  getLogErrorNavigation.mockResolvedValue({
    count: 0,
    index: null,
    previous: null,
    next: null,
  })
})

afterEach(() => vi.useRealTimers())

async function renderSelectedLog() {
  searchLogPage.mockResolvedValue({ logs: [makeLogSummary()], total: 1 })
  getStats.mockResolvedValue(makeStats())
  getLog.mockResolvedValue(makeLogData('payment declined'))
  setTestUrl('/logs/log-1')
  renderWithContexts(LogsPage)
  await waitFor(() => expect(getLog).toHaveBeenCalledTimes(1))
}

describe('LogsPage refresh', () => {
  it('restarts projected-cell feedback for each real list replacement while pending stays true', async () => {
    await renderSelectedLog()
    await waitFor(() =>
      expect(document.querySelector('[data-log-ref="log-1"]')).not.toBeNull()
    )
    const row = document.querySelector('[data-log-ref="log-1"]')!
    const requests: Array<{
      signal: AbortSignal
      resolve: (value: unknown) => void
    }> = []
    searchLogPage.mockImplementation(
      (...args: unknown[]) =>
        new Promise(resolve => {
          requests.push({ signal: args.at(-1) as AbortSignal, resolve })
        })
    )
    vi.useFakeTimers()
    const advance = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Log field: flags', hidden: true })
    )
    await tick()
    expect(requests).toHaveLength(1)
    expect(screen.queryByText('Loading…', { exact: true })).toBeNull()
    await advance(200)
    expect(screen.getByText('Loading…', { exact: true })).toBeInTheDocument()
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Log: Trace context', hidden: true })
    )
    await tick()
    expect(requests).toHaveLength(2)
    expect(requests[0]!.signal.aborted).toBe(true)
    expect(screen.queryByText('Loading…', { exact: true })).toBeNull()
    expect(document.querySelector('[data-log-ref="log-1"]')).toBe(row)
    await advance(199)
    expect(screen.queryByText('Loading…', { exact: true })).toBeNull()
    await advance(1)
    expect(screen.getAllByText('Loading…', { exact: true })).toHaveLength(2)
    requests[1]!.resolve({
      logs: [
        {
          ...makeLogSummary(),
          columnValues: [
            {
              kind: 'field',
              source: 'log',
              key: 'flags',
              present: true,
              valueType: 'int64',
              preview: '3',
            },
            {
              kind: 'field',
              source: 'log',
              key: 'traceId',
              present: true,
              valueType: 'bytes',
              preview: 'trace-new',
            },
            {
              kind: 'field',
              source: 'log',
              key: 'spanId',
              present: true,
              valueType: 'bytes',
              preview: 'span-new',
            },
          ],
        },
      ],
      total: 1,
    })
    await vi.waitFor(() =>
      expect(screen.queryAllByText('Loading…', { exact: true })).toHaveLength(0)
    )
    expect(
      screen.getByRole('link', {
        name: 'Open span span-new in trace trace-new',
      })
    ).toHaveAttribute('href', '/traces/trace-new?span=span-new')
    await advance(300)
    expect(screen.queryByText('Loading…', { exact: true })).toBeNull()
  })
  it('cancels superseded and unmounted detail requests', async () => {
    searchLogPage.mockResolvedValue({ logs: [makeLogSummary()], total: 1 })
    getStats.mockResolvedValue(makeStats())
    const signals: AbortSignal[] = []
    const resolve: ((data: LogData) => void)[] = []
    getLog.mockImplementation((_id: string, signal: AbortSignal) => {
      signals.push(signal)
      return new Promise<LogData>(done => resolve.push(done))
    })
    setTestUrl('/logs/log-1')
    const view = renderWithContexts(LogsPage)
    await waitFor(() => expect(signals).toHaveLength(1))
    navigateToItem('logs', 'log-2')
    await waitFor(() => expect(signals).toHaveLength(2))
    expect(signals[0].aborted).toBe(true)
    expect(signals[1].aborted).toBe(false)
    resolve[1](makeLogData('replacement'))
    await waitFor(() =>
      expect(
        screen.getByRole('table', { name: 'Log fields' })
      ).toHaveTextContent('replacement')
    )
    resolve[0](makeLogData('stale'))
    await view.unmount()
    expect(signals[1].aborted).toBe(true)
  })

  it('queries the default 1 hr range with numeric severity descending by default', async () => {
    await renderSelectedLog()
    expect(searchLogPage).toHaveBeenCalledWith(
      expect.any(BigInt),
      expect.any(BigInt),
      100,
      0,
      undefined,
      undefined,
      { field: 'severity', direction: 'desc' },
      [],
      expect.any(AbortSignal)
    )
    const [startTime, endTime] = searchLogPage.mock.calls[0]!
    expect(endTime - startTime).toBe(3_600_000_000_000n)
  })

  it('refetches the open record, not just the list', async () => {
    await renderSelectedLog()

    const refresh = screen.getByRole('button', { name: /refresh/i })
    refresh.click()

    await waitFor(() =>
      expect(searchLogPage.mock.calls.length).toBeGreaterThan(1)
    )
    await waitFor(() => expect(getLog).toHaveBeenCalledTimes(2))
  })

  it('does not refetch a record nobody has selected', async () => {
    searchLogPage.mockResolvedValue({ logs: [], total: 0 })
    getStats.mockResolvedValue(makeStats())
    getLog.mockResolvedValue(makeLogData('payment declined'))
    setTestUrl('/logs')
    renderWithContexts(LogsPage)
    await waitFor(() => expect(searchLogPage).toHaveBeenCalled())

    const refresh = screen.getByRole('button', { name: /refresh/i })
    refresh.click()

    await waitFor(() =>
      expect(searchLogPage.mock.calls.length).toBeGreaterThan(1)
    )
    // A detail fetch with no selection would race the pane's empty state.
    expect(getLog).not.toHaveBeenCalled()
  })
})

describe('LogsPage direct selection outside the list range', () => {
  it('keeps original resource and scope keys inline with separate provenance badges', async () => {
    const log = makeLogData('flat record')
    log.resource.attributes = [
      { key: 'service.name', value: { kind: 'string', value: 'checkout-api' } },
    ]
    log.scope.name = 'test-scope'
    log.scope.version = '1.2'
    searchLogPage.mockResolvedValue({ logs: [makeLogSummary()], total: 1 })
    getStats.mockResolvedValue(makeStats())
    getLog.mockResolvedValue(log)
    setTestUrl('/logs/log-1')
    renderWithContexts(LogsPage)
    const table = await screen.findByRole('table', { name: 'Log fields' })
    for (const [key, origin, value] of [
      ['service.name', 'resource', 'checkout-api'],
      ['name', 'scope', 'test-scope'],
      ['version', 'scope', '1.2'],
    ]) {
      const row = table.querySelector(`[data-field="${key}"]`)!
      expect(row.querySelector('.detail-property__key')).toHaveTextContent(key!)
      expect(row.querySelector('.detail-property__origin')).toHaveTextContent(
        origin!
      )
      expect(row.querySelector('.detail-property__type')).toHaveTextContent(
        'string'
      )
      expect(row.querySelector('.detail-property__body')).toHaveTextContent(
        value!
      )
    }
    expect(table).not.toHaveTextContent('resource.service.name')
    expect(log.resource.attributes[0]!.key).toBe('service.name')
    expect(table.closest('details')?.open).toBe(true)
    expect(screen.queryByText('Resource', { selector: 'summary' })).toBeNull()
    expect(screen.queryByText('Scope', { selector: 'summary' })).toBeNull()
  })

  it('keeps the requested ID and renders its fetched detail', async () => {
    searchLogPage.mockResolvedValue({ logs: [], total: 0 })
    getStats.mockResolvedValue(makeStats())
    getLog.mockResolvedValue(makeLogData('outside current range'))
    setTestUrl('/logs/log-1?start=1&end=2')

    renderWithContexts(LogsPage)

    await waitFor(() =>
      expect(getLog).toHaveBeenCalledWith('log-1', expect.any(AbortSignal))
    )
    expect(window.location.pathname).toBe('/logs/log-1')
    await waitFor(() =>
      expect(
        screen.getByRole('table', { name: 'Log fields' })
      ).toHaveTextContent('outside current range')
    )
    expect(screen.queryByText('No logs in this time range')).toBeNull()
  })
})

describe('LogsPage overview', () => {
  it('hides empty overview chrome when there are zero stored logs', async () => {
    searchLogPage.mockResolvedValue({ logs: [], total: 0 })
    getStats.mockResolvedValue({
      ...makeStats(),
      logs: { logCount: 0, errorCount: 0, lastReceived: null },
    })
    getLogsOverview.mockResolvedValue(EMPTY_OVERVIEW)
    setTestUrl('/logs?time=all')

    renderWithContexts(LogsPage)

    await waitFor(() => expect(getLogsOverview).toHaveBeenCalledTimes(1))
    expect(screen.queryByRole('region', { name: 'Logs overview' })).toBeNull()
  })

  it('renders categorical severity overview, legend, tooltip, and persists toggle state', async () => {
    const overview: LogsOverview = {
      startTime: '1700000000000000000',
      endTime: '1700000060000000000',
      bucketWidthNs: '10000000000',
      buckets: [
        {
          bucketStart: '1700000000000000000',
          serviceIdentity: 'a'.repeat(64),
          serviceName: 'checkout-api',
          serviceNamespace: 'prod',
          severityCategory: 'ERROR',
          logCount: 3,
          errorCount: 3,
        },
        {
          bucketStart: '1700000020000000000',
          serviceIdentity: 'b'.repeat(64),
          serviceName: 'worker',
          serviceNamespace: '',
          severityCategory: 'INFO',
          logCount: 7,
          errorCount: 0,
        },
      ],
    }
    searchLogPage.mockResolvedValue({ logs: [makeLogSummary()], total: 10 })
    getStats.mockResolvedValue({
      ...makeStats(),
      logs: { logCount: 10, errorCount: 3, lastReceived: null },
    })
    getLogsOverview.mockResolvedValue(overview)
    setTestUrl('/logs?time=all')

    const { container } = renderWithContexts(LogsPage)

    const region = await screen.findByRole('region', { name: 'Logs overview' })
    expect(region).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /checkout-api \[3\]/i })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /worker \[7\]/i })
    ).toBeInTheDocument()

    const bubble = container.querySelector('[data-bubble-id*="ERROR"]')!
    await fireEvent.focus(bubble)
    const tip = screen.getByRole('tooltip')
    expect(tip).toHaveTextContent('checkout-api')
    expect(tip).toHaveTextContent('prod')
    expect(tip).toHaveTextContent('ERROR')
    expect(tip).toHaveTextContent('3 logs')
    expect(tip).toHaveTextContent('3 errors')

    const toggle = screen.getByRole('button', { name: 'Overview' })
    expect(toggle).toHaveAttribute('aria-pressed', 'true')
    await fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-pressed', 'false')
    expect(localStorage.getItem('odv.overviewOpen')).toBe('false')
    expect(screen.queryByRole('region', { name: 'Logs overview' })).toBeNull()
  })

  it('wires drag-to-zoom to the page time filter', async () => {
    const overview: LogsOverview = {
      startTime: '1700000000000000000',
      endTime: '1700000060000000000',
      bucketWidthNs: '10000000000',
      buckets: [
        {
          bucketStart: '1700000000000000000',
          serviceIdentity: 'a'.repeat(64),
          serviceName: 'checkout-api',
          serviceNamespace: 'prod',
          severityCategory: 'INFO',
          logCount: 2,
          errorCount: 0,
        },
      ],
    }
    searchLogPage.mockResolvedValue({ logs: [makeLogSummary()], total: 2 })
    getStats.mockResolvedValue({
      ...makeStats(),
      logs: { logCount: 2, errorCount: 0, lastReceived: null },
    })
    getLogsOverview.mockResolvedValue(overview)
    setTestUrl('/logs?time=all')

    const { container } = renderWithContexts(LogsPage)
    await screen.findByRole('region', { name: 'Logs overview' })

    const surface = container.querySelector('.overview-bubble__brush-surface')!
    const svg = container.querySelector('svg.overview-bubble__svg')!
    vi.spyOn(svg, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      left: 0,
      top: 0,
      right: 560,
      bottom: 180,
      width: 560,
      height: 180,
      toJSON: () => ({}),
    })

    await fireEvent.pointerDown(surface, {
      button: 0,
      pointerId: 1,
      clientX: 120,
    })
    await fireEvent.pointerMove(surface, {
      pointerId: 1,
      clientX: 320,
    })
    await fireEvent.pointerUp(surface, {
      pointerId: 1,
      clientX: 320,
    })

    await waitFor(() => expect(getLogsOverview).toHaveBeenCalledTimes(2))
    const zoomed = getLogsOverview.mock.calls[1]?.[0]
    expect(BigInt(zoomed.startTime)).toBeGreaterThanOrEqual(
      1_700_000_000_000_000_000n
    )
    expect(BigInt(zoomed.endTime)).toBeLessThanOrEqual(
      1_700_000_060_000_000_000n
    )
    expect(BigInt(zoomed.endTime)).toBeGreaterThan(BigInt(zoomed.startTime))
  })

  it('shows overview error with retry when getLogsOverview fails', async () => {
    searchLogPage.mockResolvedValue({ logs: [], total: 0 })
    getStats.mockResolvedValue({
      ...makeStats(),
      logs: { logCount: 0, errorCount: 0, lastReceived: null },
    })
    getLogsOverview
      .mockRejectedValueOnce(new Error('overview boom'))
      .mockResolvedValueOnce(EMPTY_OVERVIEW)
    setTestUrl('/logs?time=all')

    renderWithContexts(LogsPage)

    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('overview boom')
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await waitFor(() => expect(getLogsOverview).toHaveBeenCalledTimes(2))
    await waitFor(() =>
      expect(screen.queryByRole('region', { name: 'Logs overview' })).toBeNull()
    )
  })
})
