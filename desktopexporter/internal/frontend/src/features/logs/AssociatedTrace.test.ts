// @vitest-environment jsdom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import type { SpanTiming, TraceSummary } from '@/types/api-types'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import { formatTimestamp } from '@/utils/time'
import AssociatedTrace from '@/components/shared/Detail/AssociatedTrace.svelte'

const { getTraceSummary, getSpanTimings } = vi.hoisted(() => ({
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
}))
vi.mock('@/services/telemetry-service', () => ({
  telemetryAPI: { getTraceSummary, getSpanTimings },
}))

const summary: TraceSummary = {
  traceId: '00000000000000000000000000000011',
  hasRootSpan: true,
  rootSpan: { name: 'POST /checkout', serviceName: 'api' },
  startTime: 1700000000000000000n,
  durationNs: 1000000000n,
  spanCount: 5,
  errorCount: 2,
}

beforeEach(() => {
  getTraceSummary.mockReset()
  getSpanTimings.mockReset().mockResolvedValue([])
  localStorage.setItem('time-tz', 'UTC')
  setTestUrl('/logs/selected?start=1&end=2&event=3')
})

afterEach(() => {
  vi.useRealTimers()
})

describe('AssociatedTrace', () => {
  it('keeps the displayed summary and link through pending and failed replacements', async () => {
    getTraceSummary.mockResolvedValueOnce(summary)
    const view = renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: null,
    })
    const title = await screen.findByText('POST /checkout')
    const link = screen.getByRole('link')
    let reject!: (reason: Error) => void
    getTraceSummary.mockImplementationOnce(
      () =>
        new Promise((_resolve, fail) => {
          reject = fail
        })
    )
    await view.rerender({
      componentProps: { traceId: 'replacement', spanId: null },
    })
    expect(screen.getByText('POST /checkout')).toBe(title)
    expect(link).toHaveAttribute(
      'href',
      `/traces/${summary.traceId}?start=1&end=2`
    )
    expect(screen.queryByText('Loading trace context…')).toBeNull()
    await screen.findByText('Loading trace context…')
    reject(new Error('offline'))
    await screen.findByRole('alert')
    expect(screen.getByText('POST /checkout')).toBe(title)
    getTraceSummary.mockResolvedValueOnce({
      ...summary,
      traceId: 'replacement',
      rootSpan: { name: 'Replacement', serviceName: 'worker' },
    })
    await fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await screen.findByText('Replacement')
    expect(screen.getByRole('link')).toBe(link)
    expect(link).toHaveAttribute('href', '/traces/replacement?start=1&end=2')
  })

  it('summarises the linked span in a collapsible DetailBubble with relative SignalDate and no raw timestamp text', async () => {
    const spanStart = summary.startTime + 100000000n
    vi.useFakeTimers()
    vi.setSystemTime(Number(spanStart / 1_000_000n) + 2 * 3_600_000)

    getSpanTimings.mockResolvedValue([
      {
        traceId: summary.traceId,
        spanId: '0000000000000001',
        name: 'INSERT order',
        serviceName: 'database',
        startTime: spanStart,
        endTime: spanStart + 25000000n,
        statusCodeValue: 2,
      } satisfies SpanTiming,
    ])
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000001',
    })
    const link = screen.getByRole('link')
    await screen.findByText('INSERT order')

    const context = screen.getByRole('region', { name: 'Trace context' })
    const details = context.querySelector('details')!
    const summaryEl = details.querySelector('summary.detail-bubble__heading')!
    expect(details.open).toBe(true)
    expect(details.contains(link)).toBe(true)
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(screen.getByRole('link')).toBe(link)
    expect(summaryEl).toHaveTextContent('Trace context')
    expect(summaryEl).toHaveTextContent('Start: 2 hours ago')
    expect(summaryEl.querySelector('.signal-date')).toHaveAttribute(
      'title',
      `Start: ${formatTimestamp(spanStart, 'UTC')}`
    )
    expect(context.textContent).not.toMatch(/\d{4}-\d{2}-\d{2}/)

    expect(link.querySelector('[data-field="traceId"]')).toHaveTextContent(
      summary.traceId
    )
    expect(link.querySelector('[data-field="spanId"]')).toHaveTextContent(
      '0000000000000001'
    )
    expect(within(link).getByText('database')).toHaveClass('text-subtle')
    expect(link).toHaveClass('signal-row--correlated')
    const gutters = link.querySelectorAll('.signal-row__gutter')
    expect(gutters).toHaveLength(2)
    expect(gutters[0]!.querySelector('svg')).not.toBeNull()
    expect(gutters[1]!.querySelector('.rounded-full')).not.toBeNull()
    expect(within(link).getByText('[error]')).toBeVisible()
    expect(within(link).getByText('span')).toHaveClass('text-secondary')
    expect(link).not.toHaveTextContent('1 span')
    expect(link).toHaveTextContent('Duration: 25.000 ms')
    expect(context.querySelector('button')).toBeNull()
    expect(getTraceSummary).not.toHaveBeenCalled()
    expect(getSpanTimings).toHaveBeenCalledWith(
      [{ traceId: summary.traceId, spanId: '0000000000000001' }],
      expect.any(AbortSignal)
    )

    // Clicking Start relative time or the Trace context heading toggles collapse smoothly.
    await fireEvent.click(
      within(summaryEl as HTMLElement).getByText('2 hours ago')
    )
    await waitFor(() => expect(details.open).toBe(false))
    await fireEvent.click(
      within(summaryEl as HTMLElement).getByText('Trace context')
    )
    await waitFor(() => expect(details.open).toBe(true))

    vi.useRealTimers()
    await userEvent.click(screen.getByRole('link', { name: /^Open span/ }))
    expect(window.location.pathname).toBe(`/traces/${summary.traceId}`)
    expect(new URLSearchParams(window.location.search).get('span')).toBe(
      '0000000000000001'
    )
  })

  it('uses Unnamed span fallback and omits [error] badge for non-error linked spans', async () => {
    getSpanTimings.mockResolvedValue([
      {
        traceId: summary.traceId,
        spanId: '0000000000000002',
        name: '   ',
        serviceName: 'worker',
        startTime: summary.startTime,
        endTime: summary.startTime + 5000000n,
        statusCodeValue: 1,
      } satisfies SpanTiming,
    ])
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000002',
    })
    expect(await screen.findByText('Unnamed span')).toBeVisible()
    expect(screen.queryByText('[error]')).toBeNull()
    expect(screen.getByRole('link')).toHaveTextContent('Duration: 5.000 ms')
  })

  it('links the trace summary with SignalBadges and relative Start when spanId is null', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(Number(summary.startTime / 1_000_000n) + 3 * 60_000)

    getTraceSummary.mockResolvedValue(summary)
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: null,
    })

    const title = await screen.findByText('POST /checkout')
    expect(title).toBeVisible()
    const link = screen.getByRole('link', {
      name: `Open trace ${summary.traceId}`,
    })
    expect(link).toHaveAttribute(
      'href',
      `/traces/${summary.traceId}?start=1&end=2`
    )
    expect(within(link).getByText('[2 err | 5 spans]')).toBeVisible()
    expect(within(link).getByText('api')).toHaveClass('text-subtle')
    expect(within(link).getByText('trace')).toHaveClass('text-secondary')
    expect(link).toHaveTextContent('Duration: 1.000 s')
    expect(link.querySelector('[data-field="spanId"]')).toBeNull()
    expect(screen.getByText('3 minutes ago')).toBeVisible()
  })

  it('links only the trace ID without span param when the linked span is missing from a stored trace', async () => {
    getTraceSummary.mockResolvedValue(summary)
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000001',
    })
    expect(await screen.findByText('[unavailable]')).toBeVisible()
    expect(screen.getByText('POST /checkout')).toBeVisible()
    expect(screen.getByText('[2 err | 5 spans]')).toBeVisible()
    expect(screen.getByText('trace')).toHaveClass('text-secondary')
    expect(screen.getAllByTitle(summary.traceId)).toHaveLength(1)
    expect(screen.getAllByTitle('0000000000000001')).toHaveLength(1)
    expect(screen.queryByRole('link', { name: /^Open span/ })).toBeNull()
    const traceLink = screen.getByRole('link', {
      name: `Open trace ${summary.traceId}`,
    })
    expect(traceLink).toHaveTextContent('Duration: 1.000 s')
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(traceLink.querySelector('a')).toBeNull()
    expect(screen.getByTitle('0000000000000001').closest('a')).toBe(traceLink)
    expect(document.querySelector('[data-field="traceId"]')).toHaveTextContent(
      summary.traceId
    )
    expect(document.querySelector('[data-field="spanId"]')).toHaveTextContent(
      '0000000000000001'
    )
    expect(traceLink).toHaveAttribute(
      'href',
      `/traces/${summary.traceId}?start=1&end=2`
    )
    expect(getTraceSummary).toHaveBeenCalledWith(
      summary.traceId,
      expect.any(AbortSignal)
    )
    await userEvent.click(traceLink)
    expect(window.location.pathname).toBe(`/traces/${summary.traceId}`)
    const query = new URLSearchParams(window.location.search)
    expect(query.has('span')).toBe(false)
    expect(query.get('start')).toBe('1')
    expect(query.get('end')).toBe('2')
    expect(query.has('event')).toBe(false)
  })

  it('distinguishes a missing stored trace from a failed request, renders zero links, and allows retry', async () => {
    getTraceSummary
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce(null)
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: null,
    })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Unable to load the associated trace.'
    )
    expect(screen.queryByText('[unavailable]')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByText('[unavailable]')).toBeInTheDocument()
    expect(screen.getByText('Trace unavailable')).toBeVisible()
    expect(screen.queryByText('Start:')).toBeNull()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    expect(screen.getByTitle(summary.traceId)).toBeVisible()
    expect(screen.queryByRole('button', { name: /POST/ })).toBeNull()
  })

  it('renders zero links when both trace and linked span are missing from storage', async () => {
    getTraceSummary.mockResolvedValue(null)
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000001',
    })
    expect(await screen.findByText('[unavailable]')).toBeVisible()
    expect(screen.getByText('Trace unavailable')).toBeVisible()
    const unavailableRow = document.querySelector('.signal-row--unavailable')!
    expect(unavailableRow).toHaveClass('signal-row--correlated')
    expect(
      unavailableRow.querySelector('.signal-row__gutter--muted svg')
    ).not.toBeNull()
    expect(screen.queryByText('Start:')).toBeNull()
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    expect(screen.getByTitle(summary.traceId)).toBeVisible()
    expect(screen.getByTitle('0000000000000001')).toBeVisible()
  })

  it('discards stale requests when the selected log points to another trace', async () => {
    let resolveOld!: (trace: TraceSummary) => void
    getTraceSummary
      .mockImplementationOnce(
        () =>
          new Promise<TraceSummary>(resolve => {
            resolveOld = resolve
          })
      )
      .mockResolvedValueOnce({
        ...summary,
        traceId: '00000000000000000000000000000022',
        rootSpan: { name: 'New trace', serviceName: 'worker' },
      })
    const view = renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: null,
    })
    await waitFor(() => expect(getTraceSummary).toHaveBeenCalledTimes(1))
    const oldSignal = getTraceSummary.mock.calls[0]![1] as AbortSignal
    await view.rerender({
      componentProps: {
        traceId: '00000000000000000000000000000022',
        spanId: null,
      },
    })
    expect(await screen.findByText('New trace')).toBeInTheDocument()
    expect(oldSignal.aborted).toBe(true)
    resolveOld(summary)
    await waitFor(() => expect(screen.queryByText('POST /checkout')).toBeNull())
  })

  it('discards stale span results when the linked span changes within the same trace', async () => {
    let resolveOld!: (spans: SpanTiming[]) => void
    getSpanTimings
      .mockImplementationOnce(
        () =>
          new Promise<SpanTiming[]>(resolve => {
            resolveOld = resolve
          })
      )
      .mockResolvedValueOnce([])
    getTraceSummary.mockResolvedValue(summary)
    const view = renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000001',
    })
    await waitFor(() => expect(getSpanTimings).toHaveBeenCalledTimes(1))
    const oldSignal = getSpanTimings.mock.calls[0]![1] as AbortSignal
    await view.rerender({
      componentProps: {
        traceId: summary.traceId,
        spanId: '0000000000000002',
      },
    })
    await screen.findByText('[unavailable]')
    expect(oldSignal.aborted).toBe(true)
    resolveOld([
      {
        traceId: summary.traceId,
        spanId: '0000000000000001',
        name: 'Stale span',
        serviceName: 'old',
        startTime: summary.startTime,
        endTime: summary.startTime + 1n,
        statusCodeValue: 0,
      },
    ])
    await waitFor(() => expect(screen.queryByText('Stale span')).toBeNull())
    expect(getTraceSummary).toHaveBeenCalledTimes(1)
  })

  it('keeps failed span lookups distinct from absence and updates in place after retry', async () => {
    getSpanTimings
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce([
        {
          traceId: summary.traceId,
          spanId: '0000000000000001',
          name: 'Arrived span',
          serviceName: 'worker',
          startTime: summary.startTime,
          endTime: summary.startTime + 10n,
          statusCodeValue: 0,
        } satisfies SpanTiming,
      ])
    getTraceSummary.mockResolvedValue(summary)
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: '0000000000000001',
    })
    const region = screen.getByRole('region', { name: 'Trace context' })
    expect(screen.queryByText('[unavailable]')).toBeNull()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Unable to load the associated span.'
    )
    expect(screen.queryByText('[unavailable]')).toBeNull()
    expect(screen.queryByText('POST /checkout')).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    await screen.findByText('Arrived span')
    expect(screen.getByRole('region', { name: 'Trace context' })).toBe(region)
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.queryByText('[unavailable]')).toBeNull()
  })

  it('updates a compact missing reference in place when correlation props change', async () => {
    getTraceSummary.mockResolvedValue(null)
    const view = renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: null,
    })
    const region = screen.getByRole('region', { name: 'Trace context' })
    await screen.findByText('[unavailable]')
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    getTraceSummary.mockResolvedValue({ ...summary, traceId: 'arrived-trace' })
    await view.rerender({
      componentProps: { traceId: 'arrived-trace', spanId: null },
    })
    await screen.findByText('POST /checkout')
    expect(screen.getByRole('region', { name: 'Trace context' })).toBe(region)
    const link = screen.getByRole('link')
    expect(region.querySelector('details')?.contains(link)).toBe(true)
    expect(link).toHaveAccessibleName('Open trace arrived-trace')
    expect(link).toHaveAttribute('href', '/traces/arrived-trace?start=1&end=2')
    expect(link.querySelector('[data-field="spanId"]')).toBeNull()
    expect(screen.queryByText('[unavailable]')).toBeNull()
    expect(screen.queryByTitle(summary.traceId)).toBeNull()
  })

  it('retains exact received IDs and native modified-click behavior across pending and stored-trace missing-span states', async () => {
    getTraceSummary.mockResolvedValue(summary)
    const traceId = 'A'.repeat(32)
    const spanId = 'B'.repeat(16)
    renderWithContexts(AssociatedTrace, { traceId, spanId })
    const link = screen.getByRole('link')
    expect(link).toHaveAccessibleName(`Open span ${spanId} in trace ${traceId}`)
    expect(link).toHaveAttribute(
      'href',
      `/traces/${traceId}?start=1&end=2&span=${spanId}`
    )
    const originalURL = window.location.href
    expect(await fireEvent.click(link, { ctrlKey: true })).toBe(true)
    expect(window.location.href).toBe(originalURL)
    await screen.findByText('[unavailable]')
    const traceOnlyLink = screen.getByRole('link', {
      name: `Open trace ${traceId}`,
    })
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(traceOnlyLink.querySelector('a')).toBeNull()
    expect(traceOnlyLink).toHaveAttribute(
      'href',
      `/traces/${traceId}?start=1&end=2`
    )
    expect(screen.getByTitle(traceId).closest('a')).toBe(traceOnlyLink)
    expect(screen.getByTitle(spanId).closest('a')).toBe(traceOnlyLink)
    expect(await fireEvent.click(traceOnlyLink, { metaKey: true })).toBe(true)
    expect(window.location.href).toBe(originalURL)
  })

  it('shows the missing span ID as [unavailable] and links only the trace when the stored trace has no recorded root', async () => {
    getTraceSummary.mockResolvedValue({
      ...summary,
      hasRootSpan: false,
      rootSpan: undefined,
    })
    renderWithContexts(AssociatedTrace, {
      traceId: summary.traceId,
      spanId: 'missing-span',
    })
    await screen.findByText('[unavailable]')
    expect(screen.getByText('No root span')).toBeVisible()
    expect(screen.getByText('trace')).toBeVisible()
    expect(screen.queryByText('POST /checkout')).toBeNull()
    expect(screen.getAllByRole('link')).toHaveLength(1)
    const traceLink = screen.getByRole('link', {
      name: `Open trace ${summary.traceId}`,
    })
    expect(traceLink).toHaveAttribute(
      'href',
      `/traces/${summary.traceId}?start=1&end=2`
    )
    expect(traceLink.querySelector('a')).toBeNull()
    expect(screen.queryByRole('link', { name: /^Open span/ })).toBeNull()
    expect(screen.getByTitle('missing-span').closest('a')).toBe(traceLink)
  })
})
