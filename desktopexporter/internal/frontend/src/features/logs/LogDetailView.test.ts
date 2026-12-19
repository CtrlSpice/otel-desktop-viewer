// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { tick } from 'svelte'
import { screen, waitFor, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import LogDetailView from './LogDetailView.svelte'
import { clearTelemetryCache } from '@/components/shared/Detail/telemetry-links'
import type { LogData } from '@/types/api-types'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

const { getTraceSummary, getSpanTimings } = vi.hoisted(() => ({
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
}))

vi.mock('@/services/telemetry-service', async importOriginal => {
  const actual =
    await importOriginal<typeof import('@/services/telemetry-service')>()
  return {
    ...actual,
    telemetryAPI: {
      ...actual.telemetryAPI,
      getTraceSummary,
      getSpanTimings,
    },
  }
})

beforeEach(() => {
  clearTelemetryCache()
  getTraceSummary.mockReset().mockResolvedValue({
    traceId: 'trace-abc',
    hasRootSpan: true,
    rootSpan: { name: 'POST /checkout', serviceName: 'checkout' },
    startTime: 1_700_000_000_000_000_000n,
    durationNs: 100_000_000n,
    spanCount: 2,
    errorCount: 0,
  })
  getSpanTimings.mockReset().mockResolvedValue([
    {
      traceId: 'trace-abc',
      spanId: 'span-xyz',
      name: 'POST /checkout',
      serviceName: 'checkout',
      startTime: 1_700_000_000_000_000_000n,
      endTime: 1_700_000_000_100_000_000n,
      statusCodeValue: 1,
    },
  ])
})

function makeLog(overrides: Partial<LogData> = {}): LogData {
  return {
    logRef: 'log-1',
    timestamp: 1_700_000_000_000_000_000n,
    observedTimestamp: 1_700_000_000_000_000_000n,
    traceId: 'trace-abc',
    spanId: 'span-xyz',
    severityText: 'INFO',
    severityNumber: 9,
    body: { kind: 'string', value: 'hello' },
    resource: {
      attributes: [
        { key: 'service.name', value: { kind: 'string', value: 'checkout' } },
      ],
      droppedAttributesCount: 0,
    },
    scope: {
      name: 'checkout',
      version: '1.0',
      attributes: [],
      droppedAttributesCount: 0,
    },
    attributes: [],
    droppedAttributesCount: 0,
    flags: 0,
    eventName: '',
    ...overrides,
  }
}

function renderLog(log: LogData) {
  setTestUrl('/logs/log-1?start=0&end=1&span=stale-span&event=3')
  return renderWithContexts(LogDetailView, { log })
}

describe('LogDetailView trace correlation', () => {
  it.each([
    [1, 'neutral'],
    [5, 'success'],
    [9, 'info'],
    [13, 'warning'],
    [17, 'error'],
    [21, 'error'],
  ] as const)(
    'uses coloured dots with neutral received severity values for level %s',
    (severityNumber, colour) => {
      const { container } = renderLog(
        makeLog({
          traceId: null,
          spanId: null,
          severityNumber,
          severityText: 'received custom label',
        })
      )
      for (const name of ['severityText', 'severityNumber']) {
        const row = container.querySelector<HTMLElement>(
          `[data-field="${name}"]`
        )!
        expect(
          row.style.getPropertyValue('--detail-property-value-color')
        ).toBe('')
        expect(
          row.querySelector<HTMLElement>('.log-severity__dot')?.style
            .backgroundColor
        ).toBe(`var(--color-${colour})`)
      }
      expect(
        container.querySelector('[data-field="severityText"]')
      ).toHaveTextContent('received custom label')
    }
  )

  it('offers scroll to top for a scrolled log without changing the route or log', async () => {
    const view = renderLog(makeLog())
    await tick()
    const viewport = view.container.querySelector<HTMLElement>(
      '.log-detail-panel__scroll'
    )!
    const scroll = vi.spyOn(viewport, 'scrollTo')
    const route = window.location.href
    expect(
      screen.queryByRole('button', { name: 'Scroll log to top' })
    ).not.toBeInTheDocument()
    viewport.scrollTop = 200
    viewport.dispatchEvent(new Event('scroll'))
    await tick()
    screen.getByRole('button', { name: 'Scroll log to top' }).click()
    expect(scroll).toHaveBeenCalledWith({ top: 0, behavior: 'smooth' })
    expect(window.location.href).toBe(route)
    expect(screen.getByRole('table', { name: 'Log fields' })).toHaveTextContent(
      'hello'
    )
    viewport.scrollTop = 0
    viewport.dispatchEvent(new Event('scroll'))
    await tick()
    expect(
      screen.queryByRole('button', { name: 'Scroll log to top' })
    ).not.toBeInTheDocument()
    scroll.mockRestore()
  })

  it('shows readable millisecond timestamps above unchanged raw nanoseconds', () => {
    const { container } = renderLog(
      makeLog({ timestamp: 1_700_000_000_123_456_789n })
    )
    const field = container.querySelector('[data-field="timeUnixNano"]')!
    expect(field.querySelector('.detail-property__value')!.textContent).toMatch(
      /\.123\s/
    )
    expect(
      field.querySelector('.detail-property__value')!.textContent
    ).not.toContain('.123456789')
    expect(
      field.querySelector('.detail-property__raw-timestamp')
    ).toHaveTextContent('1700000000123456789')
  })

  it('places the whole-record export in the main log header', () => {
    const { container } = renderLog(makeLog())
    const header = container.querySelector<HTMLElement>(
      '[data-detail-section="log"] .detail-bubble__heading'
    )!
    const actions = container.querySelector<HTMLElement>(
      '[data-detail-section="log"] .detail-bubble__action'
    )!
    const button = within(actions).getByRole('button', { name: 'Download log' })
    expect(
      within(button.closest<HTMLElement>('.header-icon-controls')!)
        .getAllByRole('button')
        .at(-1)
    ).toBe(button)
    expect(button).toBeEnabled()
    expect(button).toHaveClass('header-icon-button')
    expect(button).toHaveTextContent('')
    const tabs = within(actions).getByRole('tablist', { name: 'Detail view' })
    expect(within(header).queryByLabelText('Log timestamp')).toBeNull()
    expect(header.querySelector('.badge')).toBeNull()
    expect(
      within(tabs).getByRole('tab', { name: 'Properties' })
    ).toHaveAttribute('aria-selected', 'true')
    expect(within(tabs).getByRole('tab', { name: 'JSON' })).toBeInTheDocument()
    const title = within(header).getByText('Log', { exact: true })
    expect(
      title.compareDocumentPosition(button) & Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)
    expect(
      screen.getAllByRole('button', { name: 'Download log' })
    ).toHaveLength(1)
  })

  it('shows a visible Trace context section below the Log header instead of an icon-only header link', async () => {
    const { container } = renderLog(makeLog())
    const region = screen.getByRole('region', { name: 'Trace context' })
    const headings = container.querySelectorAll(
      'summary.detail-bubble__heading'
    )
    expect(headings).toHaveLength(2)
    expect(headings[0]).toHaveTextContent('Log')
    expect(headings[1]).toHaveTextContent('Trace context')
    const actions = container.querySelector<HTMLElement>(
      '[data-detail-section="log"] .detail-bubble__action'
    )!
    expect(within(actions).queryAllByRole('link')).toHaveLength(0)
    const traceLink = await within(region).findByRole('link', {
      name: 'Open span span-xyz in trace trace-abc',
    })
    expect(traceLink).toHaveAttribute(
      'href',
      '/traces/trace-abc?start=0&end=1&span=span-xyz'
    )
    expect(region.querySelector('[data-field="traceId"]')).toHaveTextContent(
      'trace-abc'
    )
    expect(region.querySelector('[data-field="spanId"]')).toHaveTextContent(
      'span-xyz'
    )
    const fields = screen.getByRole('table', { name: 'Log fields' })
    expect(fields.querySelector('[data-field="traceId"]')).toBeNull()
    expect(container.querySelector('.waterfall-view')).toBeNull()
  })

  it('omits Trace context when the log has no trace ID', () => {
    renderLog(makeLog({ traceId: null, spanId: null }))
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    expect(screen.queryByRole('link', { name: /^Open span/ })).toBeNull()
    expect(screen.queryByRole('link', { name: /^Open trace/ })).toBeNull()
  })

  it('links Trace context directly to the trace when span ID is absent', async () => {
    renderLog(makeLog({ spanId: null }))
    const region = screen.getByRole('region', { name: 'Trace context' })
    const traceLink = await within(region).findByRole('link', {
      name: 'Open trace trace-abc',
    })
    expect(traceLink).toHaveAttribute('href', '/traces/trace-abc?start=0&end=1')
    expect(region.querySelector('[data-field="traceId"]')).toHaveTextContent(
      'trace-abc'
    )
    expect(region.querySelector('[data-field="spanId"]')).toBeNull()
  })

  it('drops stale trace state when navigating to the correlated span', async () => {
    renderLog(makeLog())
    const historyLength = window.history.length

    await userEvent.click(
      await screen.findByRole('link', {
        name: 'Open span span-xyz in trace trace-abc',
      })
    )

    expect(window.location.pathname).toBe('/traces/trace-abc')
    expect(window.location.search).toBe('?start=0&end=1&span=span-xyz')
    expect(window.history.length).toBe(historyLength + 1)
  })

  it('shows trace unavailable without a link when the trace is missing from storage', async () => {
    getSpanTimings.mockResolvedValue([])
    getTraceSummary.mockResolvedValue(null)
    renderLog(makeLog())
    const region = screen.getByRole('region', { name: 'Trace context' })
    await waitFor(() => {
      expect(within(region).getByText('Trace unavailable')).toBeVisible()
    })
    expect(within(region).getByText('[unavailable]')).toBeVisible()
    expect(within(region).queryAllByRole('link')).toHaveLength(0)
  })

  it('renders span id as plain text in Log fields when trace id is missing', () => {
    renderLog(makeLog({ traceId: null }))
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    expect(screen.queryByRole('link', { name: 'span-xyz' })).toBeNull()
    const fields = screen.getByRole('table', { name: 'Log fields' })
    expect(fields.querySelector('[data-field="spanId"]')).toHaveTextContent(
      'span-xyz'
    )
  })
})
