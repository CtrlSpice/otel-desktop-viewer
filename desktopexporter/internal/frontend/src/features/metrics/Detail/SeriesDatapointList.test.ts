// @vitest-environment jsdom
import { describe, expect, it, beforeEach, vi } from 'vitest'
import { screen, waitFor, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import { tick } from 'svelte'
import type {
  DataPoint,
  HistogramDataPoint,
  SumDataPoint,
  SpanTiming,
} from '@/types/api-types'
import type { MetricViewContext } from '@/features/metrics/metric-view-context.svelte'
import SeriesDatapointListHarness from '@/test/harnesses/SeriesDatapointListHarness.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

const { getSpanTimings, getTraceSummary } = vi.hoisted(() => ({
  getSpanTimings: vi.fn(),
  getTraceSummary: vi.fn(),
}))
vi.mock('@/services/telemetry-service', () => ({
  telemetryAPI: { getSpanTimings, getTraceSummary },
}))
beforeEach(() => {
  getSpanTimings.mockReset().mockRejectedValue(new Error('Lookup unavailable'))
  getTraceSummary.mockReset().mockRejectedValue(new Error('Lookup unavailable'))
})

function makeDatapoint(overrides: Partial<SumDataPoint> = {}): SumDataPoint {
  return {
    id: 'dp-1',
    timestamp: 1_700_000_000_000_000_000n,
    timestampMs: 1_700_000_000_000,
    startTime: 1_700_000_000_000_000_000n,
    flags: 0,
    metricType: 'Sum',
    doubleValue: 42,
    intValue: null,
    valueType: 'double',
    isMonotonic: true,
    aggregationTemporalityCode: 2,
    aggregationTemporality: 'Cumulative',
    exemplars: [
      {
        valueType: 'Double',
        doubleValue: 42,
        intValue: null,
        timestamp: 1_700_000_000_000_000_000n,
        traceID: 'trace-ex',
        spanID: 'span-ex',
        filteredAttributes: [],
      },
    ],
    ...overrides,
  }
}

function makeDatapoints(count: number): SumDataPoint[] {
  return Array.from({ length: count }, (_, index) => {
    const timestamp = 1_700_000_000_000_000_000n + BigInt(index) * 1_000_000n
    return makeDatapoint({
      id: `dp-${index + 1}`,
      timestamp,
      timestampMs: Number(timestamp / 1_000_000n),
      doubleValue: index + 1,
      exemplars: [],
    })
  })
}

function renderedDatapointIDs(): string[] {
  return [
    ...document.querySelectorAll<HTMLTableRowElement>('tr[data-dp-id]'),
  ].map(row => row.dataset.dpId!)
}

function datapointRow(id: string): HTMLTableRowElement {
  const row = document.querySelector<HTMLTableRowElement>(
    `tr[data-dp-id="${id}"]`
  )
  expect(row, `Datapoint row for ${id} should exist`).not.toBeNull()
  return row!
}

function renderListView(datapoints: DataPoint[], unit = '1') {
  let context: MetricViewContext | undefined
  const oncontext = (ctx: MetricViewContext) => {
    context = ctx
  }
  const view = renderWithContexts(SeriesDatapointListHarness, {
    datapoints,
    unit,
    oncontext,
  })
  if (!context) throw new Error('harness did not report a metric view context')
  return {
    context,
    rerender: (nextDatapoints: DataPoint[]) =>
      view.rerender({
        componentProps: { datapoints: nextDatapoints, unit, oncontext },
      }),
  }
}

function renderList(datapoints: DataPoint[], unit = '1'): MetricViewContext {
  return renderListView(datapoints, unit).context
}

function makeHistogramDatapoint(
  id: string,
  sum: number | null
): HistogramDataPoint {
  return {
    id,
    timestamp: 1_700_000_000_000_000_000n,
    timestampMs: 1_700_000_000_000,
    startTime: 1_700_000_000_000_000_000n,
    flags: 0,
    metricType: 'Histogram',
    count: 1n,
    sum,
    min: null,
    max: null,
    bucketCounts: [1n],
    explicitBounds: [],
    aggregationTemporalityCode: 1,
    aggregationTemporality: 'Delta',
    exemplars: [],
  }
}

describe('SeriesDatapointList pagination and keyboard access', () => {
  beforeEach(() => {
    setTestUrl('/metrics/m1?start=0&end=1')
  })

  it('shows 25 rows by default in incoming order with a visible range', () => {
    const datapoints = makeDatapoints(61).reverse()
    renderList(datapoints)

    expect(
      screen.getByRole('table', { name: 'Datapoints' })
    ).toBeInTheDocument()
    expect(
      screen
        .getAllByRole('columnheader')
        .map(header => header.textContent?.trim())
    ).toEqual(['Time', 'Value'])
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(0, 25).map(dp => dp.id)
    )
    expect(screen.getByText('1-25 of 61 datapoints')).toBeInTheDocument()
    expect(screen.getByText('1 / 3 pages')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Rows per page' })).toHaveValue(
      '25'
    )
    const pagination = document.querySelector<HTMLElement>(
      '.dp-list__pagination'
    )!
    expect(pagination.children[0]).toHaveClass('dp-list__range')
    expect(pagination.children[1]).toHaveClass('dp-list__page-nav')
    expect(pagination.children[2]).toHaveClass('dp-list__page-size')
    expect(
      screen.getAllByRole('option').map(option => option.getAttribute('value'))
    ).toEqual(['25', '50', '100'])
    expect(screen.queryByRole('columnheader', { name: 'Action' })).toBeNull()
    expect(screen.getAllByRole('row', { name: /^Datapoint at / })).toHaveLength(
      25
    )
    expect(datapointRow('dp-61')).toHaveAccessibleName(/value 61, ID dp-61$/)
  })

  it('shows the shared metric unit once in the Value header', () => {
    renderList(makeDatapoints(2), 'ms')

    expect(
      screen
        .getAllByRole('columnheader')
        .map(header => header.textContent?.trim())
    ).toEqual(['Time', 'Value (ms)'])
    expect(datapointRow('dp-1')).toHaveTextContent('1')
    expect(datapointRow('dp-1')).not.toHaveTextContent('ms')
    expect(datapointRow('dp-1')).toHaveAccessibleName(/value 1 ms, ID dp-1$/)
  })

  it.each(['Histogram', 'ExponentialHistogram'] as const)(
    'separates %s counts and sums, preserving exact counts, omitted sums and zero',
    metricType => {
      const datapoints = [
        {
          ...makeHistogramDatapoint('hist-absent', null),
          count: 18_446_744_073_709_551_615n,
        },
        makeHistogramDatapoint('hist-zero', 0),
      ]
      renderList(
        datapoints.map(dp =>
          metricType === 'Histogram'
            ? dp
            : {
                ...dp,
                metricType,
                scale: 0,
                zeroCount: 0n,
                zeroThreshold: 0,
                positiveBucketOffset: 0,
                positiveBucketCounts: [dp.count],
                negativeBucketOffset: 0,
                negativeBucketCounts: [],
              }
        ),
        'ms'
      )

      expect(
        screen
          .getAllByRole('columnheader')
          .map(header => header.textContent?.trim())
      ).toEqual(['Time', 'Count', 'Sum (ms)'])
      const absent = within(datapointRow('hist-absent')).getAllByRole('cell')
      expect(absent[1]).toHaveTextContent(/^18446744073709551615$/)
      expect(absent[2]).toHaveTextContent(/^—$/)
      const zero = within(datapointRow('hist-zero')).getAllByRole('cell')
      expect(zero[1]).toHaveTextContent(/^1$/)
      expect(zero[2]).toHaveTextContent(/^0$/)
      expect(datapointRow('hist-zero')).toHaveAccessibleName(
        /count 1, sum 0 ms/
      )
    }
  )

  it('keeps Details hidden unless any datapoint in the set has details', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(26)
    datapoints[25] = makeDatapoint({ id: 'dp-26' })
    renderList(datapoints)

    expect(
      screen.getByRole('columnheader', { name: 'Details' })
    ).toBeInTheDocument()
    expect(screen.queryByText('1 ex')).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.getByText('1 ex')).toBeInTheDocument()
  })

  it('gives same-millisecond, same-value datapoints unique accessible names', () => {
    const timestamp = 1_700_000_000_000_000_000n
    renderList([
      makeDatapoint({
        id: 'dp-same-1',
        timestamp: timestamp + 1n,
        timestampMs: 1_700_000_000_000,
        exemplars: [],
      }),
      makeDatapoint({
        id: 'dp-same-2',
        timestamp: timestamp + 2n,
        timestampMs: 1_700_000_000_000,
        exemplars: [],
      }),
    ])

    const firstName = datapointRow('dp-same-1').getAttribute('aria-label')
    const secondName = datapointRow('dp-same-2').getAttribute('aria-label')
    expect(firstName).toMatch(/value 42, ID dp-same-1$/)
    expect(secondName).toMatch(/value 42, ID dp-same-2$/)
    expect(firstName).not.toBe(secondName)
  })

  it('uses DetailNav for first, previous, next, and last pages', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(61)
    renderList(datapoints)

    expect(screen.getByRole('button', { name: 'First page' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Previous page' })).toBeDisabled()

    await user.click(screen.getByRole('button', { name: 'Next page' }))
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(25, 50).map(dp => dp.id)
    )
    expect(screen.getByText('26-50 of 61 datapoints')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Last page' }))
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(50).map(dp => dp.id)
    )
    expect(screen.getByText('51-61 of 61 datapoints')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Last page' })).toBeDisabled()

    await user.click(screen.getByRole('button', { name: 'Previous page' }))
    expect(screen.getByText('26-50 of 61 datapoints')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'First page' }))
    expect(screen.getByText('1-25 of 61 datapoints')).toBeInTheDocument()
  })

  it('allows every paginator move while a datapoint remains selected', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(61)
    const context = renderList(datapoints)
    await user.click(datapointRow('dp-1'))

    await user.click(screen.getByRole('button', { name: 'Next page' }))
    expect(screen.getByText('26-50 of 61 datapoints')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Last page' }))
    expect(screen.getByText('51-61 of 61 datapoints')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'Previous page' }))
    expect(screen.getByText('26-50 of 61 datapoints')).toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'First page' }))
    expect(screen.getByText('1-25 of 61 datapoints')).toBeInTheDocument()
    expect(context.selectedDatapointID).toBe('dp-1')
  })

  it('offers 50 and 100 row page sizes', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(120)
    renderList(datapoints)
    const pageSize = screen.getByRole('combobox', { name: 'Rows per page' })

    await user.selectOptions(pageSize, '50')
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(0, 50).map(dp => dp.id)
    )
    expect(screen.getByText('1-50 of 120 datapoints')).toBeInTheDocument()

    await user.selectOptions(pageSize, '100')
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(0, 100).map(dp => dp.id)
    )
    expect(screen.getByText('1-100 of 120 datapoints')).toBeInTheDocument()
  })

  it('keeps the page-size reset after selecting a datapoint on the last page', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(61)
    const context = renderList(datapoints)

    await user.click(screen.getByRole('button', { name: 'Last page' }))
    await user.click(datapointRow('dp-61'))
    await user.selectOptions(
      screen.getByRole('combobox', { name: 'Rows per page' }),
      '50'
    )

    expect(screen.getByText('1-50 of 61 datapoints')).toBeInTheDocument()
    expect(renderedDatapointIDs()).toEqual(
      datapoints.slice(0, 50).map(datapoint => datapoint.id)
    )
    expect(context.selectedDatapointID).toBe('dp-61')
  })

  it('moves focus without selecting and activates rows with Enter or Space', async () => {
    const user = userEvent.setup()
    const context = renderList(makeDatapoints(3))
    const first = datapointRow('dp-1')
    const second = datapointRow('dp-2')

    first.focus()
    await user.keyboard('{ArrowDown}')
    expect(second).toHaveFocus()
    expect(context.selectedDatapointID).toBeNull()

    await user.keyboard('{Enter}')
    expect(context.selectedDatapointID).toBe('dp-2')
    expect(second).toHaveAttribute('aria-selected', 'true')

    await user.keyboard(' ')
    expect(context.selectedDatapointID).toBeNull()
    expect(second).toHaveAttribute('aria-selected', 'false')
  })

  it('moves focus across page boundaries without activating a row', async () => {
    const user = userEvent.setup()
    const context = renderList(makeDatapoints(26))

    datapointRow('dp-25').focus()
    await user.keyboard('{ArrowDown}')

    await waitFor(() => expect(datapointRow('dp-26')).toHaveFocus())
    expect(renderedDatapointIDs()).toEqual(['dp-26'])
    expect(context.selectedDatapointID).toBeNull()

    await user.keyboard('{ArrowUp}')
    await waitFor(() => expect(datapointRow('dp-25')).toHaveFocus())
    expect(renderedDatapointIDs()[0]).toBe('dp-1')
    expect(context.selectedDatapointID).toBeNull()
  })

  it('moves keyboard focus across page boundaries without following the active selection', async () => {
    const user = userEvent.setup()
    const context = renderList(makeDatapoints(26))

    await user.click(datapointRow('dp-25'))
    await user.keyboard('{ArrowDown}')

    await waitFor(() => expect(datapointRow('dp-26')).toHaveFocus())
    expect(renderedDatapointIDs()).toEqual(['dp-26'])
    expect(context.selectedDatapointID).toBe('dp-25')

    await user.keyboard('{ArrowUp}')
    await waitFor(() => expect(datapointRow('dp-25')).toHaveFocus())
    expect(screen.getByText('1-25 of 26 datapoints')).toBeInTheDocument()
    expect(context.selectedDatapointID).toBe('dp-25')
  })

  it('moves focus to an externally selected row when the old page is removed', async () => {
    const datapoints = makeDatapoints(60)
    const context = renderList(datapoints)
    datapointRow('dp-1').focus()

    context.onDatapointClick(datapoints[39]!)

    await waitFor(() => expect(datapointRow('dp-40')).toHaveFocus())
    expect(screen.getByText('26-50 of 60 datapoints')).toBeInTheDocument()
  })

  it('moves focus to the nearest remaining row when the page clamps', async () => {
    const user = userEvent.setup()
    const datapoints = makeDatapoints(51)
    const view = renderListView(datapoints)
    await user.click(screen.getByRole('button', { name: 'Last page' }))
    datapointRow('dp-51').focus()

    await view.rerender(datapoints.slice(0, 30))

    await waitFor(() => expect(datapointRow('dp-30')).toHaveFocus())
    expect(screen.getByText('26-30 of 30 datapoints')).toBeInTheDocument()
  })

  it('reveals a selected datapoint without stealing focus', async () => {
    const datapoints = makeDatapoints(60)
    const context = renderList(datapoints)
    const outside = document.createElement('button')
    document.body.append(outside)
    outside.focus()

    context.onDatapointClick(datapoints[39]!)

    await waitFor(() =>
      expect(screen.getByText('26-50 of 60 datapoints')).toBeInTheDocument()
    )
    expect(datapointRow('dp-40')).toHaveAttribute('aria-selected', 'true')
    expect(outside).toHaveFocus()
    outside.remove()
  })

  it('re-reveals a selected datapoint when replacement data moves it', async () => {
    const datapoints = makeDatapoints(60)
    const view = renderListView(datapoints)
    view.context.onDatapointClick(datapoints[0]!)
    await tick()

    await view.rerender([...datapoints.slice(1), datapoints[0]!])

    await waitFor(() =>
      expect(screen.getByText('51-60 of 60 datapoints')).toBeInTheDocument()
    )
    expect(datapointRow('dp-1')).toHaveAttribute('aria-selected', 'true')
  })

  it('does not rescan every datapoint when selection changes', async () => {
    const datapoints = makeDatapoints(5_000)
    let idReads = 0
    for (const datapoint of datapoints) {
      const id = datapoint.id
      Object.defineProperty(datapoint, 'id', {
        configurable: true,
        get() {
          idReads++
          return id
        },
      })
    }
    const context = renderList(datapoints)
    await tick()
    idReads = 0

    context.onDatapointClick(datapoints[4_999]!)

    await waitFor(() =>
      expect(datapointRow('dp-5000')).toHaveAttribute('aria-selected', 'true')
    )
    // A linear lookup would read all 5,000 preceding IDs.
    expect(idReads).toBeLessThan(1_000)
  })

  it('expands details for a flags-only datapoint through its row', async () => {
    const user = userEvent.setup()
    renderList([makeDatapoint({ id: 'dp-flags', flags: 4, exemplars: [] })])
    const row = datapointRow('dp-flags')

    expect(row).toHaveAttribute('aria-expanded', 'false')
    await user.click(row)

    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('4')).toBeInTheDocument()
  })

  it('expands and collapses exemplar details through its row', async () => {
    const user = userEvent.setup()
    renderList([makeDatapoint()])
    const row = datapointRow('dp-1')

    await user.click(row)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(
      screen.getByRole('link', { name: 'trace: trace-ex' })
    ).toBeInTheDocument()

    await user.click(row)
    expect(row).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.queryByRole('link', { name: 'trace: trace-ex' })
    ).not.toBeInTheDocument()
  })

  it('renders integer exemplars exactly and empty exemplars without a zero', () => {
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [
        makeDatapoint({
          exemplars: [
            {
              valueType: 'Int',
              doubleValue: null,
              intValue: 9_223_372_036_854_775_807n,
              timestamp: 1_700_000_000_000_000_000n,
              traceID: null,
              spanID: null,
              filteredAttributes: [],
            },
            {
              valueType: 'Empty',
              doubleValue: null,
              intValue: null,
              timestamp: 1_700_000_000_000_000_001n,
              traceID: null,
              spanID: null,
              filteredAttributes: [],
            },
          ],
        }),
      ],
      expandDatapointID: 'dp-1',
    })

    expect(screen.getByText('value: 9223372036854775807')).toBeInTheDocument()
    expect(screen.getByText('value: —')).toBeInTheDocument()
  })

  it('renders an integer datapoint exactly beyond the JavaScript safe range', () => {
    renderList([
      makeDatapoint({
        doubleValue: null,
        intValue: 9_223_372_036_854_775_807n,
        valueType: 'Int',
        exemplars: [],
      }),
    ])

    expect(datapointRow('dp-1')).toHaveTextContent('9223372036854775807')
    expect(datapointRow('dp-1')).toHaveAccessibleName(
      /value 9223372036854775807, ID dp-1$/
    )
  })

  it('preserves double precedence, zero values, and absent-value units', () => {
    renderList(
      [
        makeDatapoint({
          id: 'double',
          doubleValue: 1.23456789,
          intValue: 9_223_372_036_854_775_807n,
          exemplars: [],
        }),
        makeDatapoint({ id: 'double-zero', doubleValue: 0, exemplars: [] }),
        makeDatapoint({
          id: 'int-zero',
          doubleValue: null,
          intValue: 0n,
          valueType: 'Int',
          exemplars: [],
        }),
        makeDatapoint({
          id: 'absent',
          doubleValue: null,
          intValue: null,
          exemplars: [],
        }),
      ],
      'ms'
    )

    expect(datapointRow('double')).toHaveAccessibleName(
      /value 1\.234568 ms, ID double$/
    )
    expect(datapointRow('double-zero')).toHaveAccessibleName(
      /value 0 ms, ID double-zero$/
    )
    expect(datapointRow('int-zero')).toHaveAccessibleName(
      /value 0 ms, ID int-zero$/
    )
    expect(datapointRow('absent')).toHaveAccessibleName(/value —, ID absent$/)
  })
})

describe('SeriesDatapointList exemplar trace correlation', () => {
  beforeEach(() => {
    setTestUrl(
      '/metrics/m1?start=0&end=1&agg=rate&htab=heatmap&hscope=bucket&dp=stale-dp&series=stale-series'
    )
  })

  it('links exemplar trace and span ids with span in the href', () => {
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [makeDatapoint()],
      expandDatapointID: 'dp-1',
    })
    expect(
      screen.getByRole('link', { name: 'trace: trace-ex' })
    ).toHaveAttribute('href', '/traces/trace-ex?start=0&end=1&span=span-ex')
    expect(screen.getByRole('link', { name: 'span: span-ex' })).toHaveAttribute(
      'href',
      '/traces/trace-ex?start=0&end=1&span=span-ex'
    )
  })

  it.each([null, 'B'.repeat(16)])(
    'renders zero links when the referenced trace is missing without changing exemplar evidence (span: %s)',
    async spanID => {
      getSpanTimings.mockResolvedValue([])
      getTraceSummary.mockResolvedValue(null)
      const dp = makeDatapoint()
      dp.exemplars = [
        {
          ...dp.exemplars[0]!,
          traceID: 'A'.repeat(32),
          spanID,
          filteredAttributes: [
            { key: 'sample', value: { kind: 'string', value: 'recorded' } },
          ],
        },
      ]
      renderWithContexts(SeriesDatapointListHarness, {
        datapoints: [dp],
        expandDatapointID: dp.id,
      })
      await screen.findByText('(unavailable)')
      expect(screen.getByText('value: 42')).toBeVisible()
      expect(screen.getByText(/^time:/)).toBeVisible()
      expect(screen.getByText('sample: recorded')).toBeVisible()
      expect(screen.getByTitle('A'.repeat(32))).toBeVisible()
      if (spanID) expect(screen.getByTitle(spanID)).toBeVisible()
      expect(screen.queryAllByRole('link')).toHaveLength(0)
    }
  )

  it('links only the trace ID without span param when an exemplar span is missing from a stored trace', async () => {
    const traceID = 'A'.repeat(32)
    const spanID = 'B'.repeat(16)
    getSpanTimings.mockResolvedValue([])
    getTraceSummary.mockResolvedValue({
      traceID,
      hasRootSpan: true,
      rootSpan: { name: 'GET /items', serviceName: 'api' },
      startTime: 1_700_000_000_000_000_000n,
      durationNs: 100_000_000n,
      spanCount: 2,
      errorCount: 0,
    })
    const dp = makeDatapoint()
    dp.exemplars = [
      {
        ...dp.exemplars[0]!,
        traceID,
        spanID,
      },
    ]
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [dp],
      expandDatapointID: dp.id,
    })
    await screen.findByText('(unavailable)')
    expect(screen.queryByRole('link', { name: /^Open span/ })).toBeNull()
    const traceLink = screen.getByRole('link', {
      name: `Open trace ${traceID}`,
    })
    expect(screen.getAllByRole('link')).toHaveLength(1)
    expect(traceLink).toHaveAttribute(
      'href',
      `/traces/${traceID}?start=0&end=1`
    )
    expect(screen.getByTitle(spanID).closest('a')).toBeNull()

    await userEvent.click(traceLink)
    expect(window.location.pathname).toBe(`/traces/${traceID}`)
    expect(window.location.search).toBe('?start=0&end=1')
  })

  it('does not mark pending or failed exemplar lookups unavailable', async () => {
    let fail!: (reason: Error) => void
    getSpanTimings.mockReturnValue(
      new Promise((_resolve, reject) => {
        fail = reject
      })
    )
    const view = renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [makeDatapoint()],
      expandDatapointID: 'dp-1',
    })
    await waitFor(() => expect(getSpanTimings).toHaveBeenCalledOnce())
    expect(screen.queryByText('(unavailable)')).toBeNull()
    fail(new Error('offline'))
    await tick()
    expect(screen.queryByText('(unavailable)')).toBeNull()
    expect(screen.getByRole('link', { name: 'span: span-ex' })).toBeVisible()

    getSpanTimings.mockResolvedValue([])
    let failSummary!: (reason: Error) => void
    getTraceSummary.mockReturnValue(
      new Promise((_resolve, reject) => {
        failSummary = reject
      })
    )
    const dp = makeDatapoint()
    await view.rerender({
      componentProps: {
        datapoints: [{ ...dp, exemplars: dp.exemplars.map(ex => ({ ...ex })) }],
        expandDatapointID: dp.id,
      },
    })
    await waitFor(() => expect(getTraceSummary).toHaveBeenCalledOnce())
    expect(screen.queryByText('(unavailable)')).toBeNull()
    failSummary(new Error('offline'))
    await tick()
    expect(screen.queryByText('(unavailable)')).toBeNull()
    expect(screen.getByRole('link', { name: 'span: span-ex' })).toBeVisible()
  })

  it('refreshes the reference in place when refreshed exemplar data arrives', async () => {
    getSpanTimings.mockResolvedValueOnce([]).mockResolvedValueOnce([
      {
        traceID: 'trace-ex',
        spanID: 'span-ex',
        name: 'Arrived span',
        serviceName: 'worker',
        startTime: 0n,
        endTime: 1n,
        statusCodeValue: 0,
      } satisfies SpanTiming,
    ])
    getTraceSummary.mockResolvedValueOnce(null)
    const dp = makeDatapoint()
    const view = renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [dp],
      expandDatapointID: dp.id,
    })
    await screen.findByText('(unavailable)')
    const row = datapointRow(dp.id)
    const evidence = screen.getByText('value: 42')
    await view.rerender({
      componentProps: {
        datapoints: [{ ...dp, exemplars: dp.exemplars.map(ex => ({ ...ex })) }],
        expandDatapointID: dp.id,
      },
    })
    await waitFor(() => expect(getSpanTimings).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(screen.queryByText('(unavailable)')).toBeNull())
    expect(datapointRow(dp.id)).toBe(row)
    expect(row).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('value: 42')).toBe(evidence)
    expect(screen.getByRole('link', { name: 'span: span-ex' })).toBeVisible()
  })

  // The store caps how many exemplars a datapoint ships. The reader has to be
  // able to tell a datapoint that held three from one that held three hundred,
  // or the missing trace links look like traces that were never recorded.
  it('says how many exemplars were withheld when the store capped the list', () => {
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [makeDatapoint({ exemplarCount: 64 })],
      expandDatapointID: 'dp-1',
    })
    expect(screen.getByText(/1 of 64 ex/)).toBeInTheDocument()
    expect(screen.getByText(/showing 1 of 64/)).toBeInTheDocument()
  })

  it('names only the count it has when nothing was withheld', () => {
    // No exemplarCount at all, which is what the store sends when the list is
    // complete -- the overwhelmingly common case, and the one that must not
    // render a "showing 1 of undefined" notice.
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [makeDatapoint()],
      expandDatapointID: 'dp-1',
    })
    expect(screen.getByText('1 ex')).toBeInTheDocument()
    expect(screen.queryByText(/showing/)).not.toBeInTheDocument()
  })

  it('drops metric view state when navigating to an exemplar span', async () => {
    renderWithContexts(SeriesDatapointListHarness, {
      datapoints: [makeDatapoint()],
      expandDatapointID: 'dp-1',
    })
    const historyLength = window.history.length

    await userEvent.click(screen.getByRole('link', { name: 'span: span-ex' }))

    expect(window.location.pathname).toBe('/traces/trace-ex')
    expect(window.location.search).toBe('?start=0&end=1&span=span-ex')
    expect(window.history.length).toBe(historyLength + 1)
  })
})
