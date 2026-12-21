// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/svelte'
import OverviewBubbleChart from './OverviewBubbleChart.svelte'
import type { OverviewBubbleDatum } from './overview-bubble-layout'

const SAMPLE_ITEMS: OverviewBubbleDatum[] = [
  {
    id: 'api-1',
    groupKey: 'api',
    groupLabel: 'api',
    timeMs: 1_700_000_000_000,
    count: 12,
    errorCount: 2,
    color: 'rgb(255, 0, 0)',
  },
  {
    id: 'worker-1',
    groupKey: 'worker',
    groupLabel: 'worker',
    timeMs: 1_700_000_060_000,
    count: 5,
    errorCount: 0,
    color: 'rgb(0, 128, 255)',
  },
]

const SAMPLE_GROUPS = [
  { key: 'api', label: 'api', color: 'rgb(255, 0, 0)', count: 12 },
  { key: 'worker', label: 'worker', color: 'rgb(0, 128, 255)', count: 5 },
]

describe('OverviewBubbleChart', () => {
  it('renders clickable legend items with [count] brackets and isolates groups', async () => {
    const onHiddenGroupKeysChange = vi.fn()
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        onHiddenGroupKeysChange,
      },
    })

    const apiButton = screen.getByRole('button', { name: /api \[12\]/i })
    const workerButton = screen.getByRole('button', { name: /worker \[5\]/i })
    expect(apiButton).toHaveAttribute('aria-pressed', 'true')
    expect(workerButton).toHaveAttribute('aria-pressed', 'true')
    expect(container.querySelectorAll('[data-bubble-id]')).toHaveLength(2)

    await fireEvent.click(apiButton)
    expect(apiButton).toHaveAttribute('aria-pressed', 'true')
    expect(workerButton).toHaveAttribute('aria-pressed', 'false')
    expect(container.querySelectorAll('[data-bubble-id]')).toHaveLength(1)
    expect(onHiddenGroupKeysChange).toHaveBeenCalledTimes(1)

    await fireEvent.click(apiButton)
    expect(workerButton).toHaveAttribute('aria-pressed', 'true')
    expect(container.querySelectorAll('[data-bubble-id]')).toHaveLength(2)

    await fireEvent.click(workerButton, { ctrlKey: true })
    expect(workerButton).toHaveAttribute('aria-pressed', 'false')
    expect(apiButton).toHaveAttribute('aria-pressed', 'true')
  })

  it('supports keyboard activation and tooltip display on bubbles', async () => {
    const onBubbleClick = vi.fn()
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        onBubbleClick,
      },
    })

    const bubble = container.querySelector('[data-bubble-id="api-1"]')!
    await fireEvent.focus(bubble)
    expect(screen.getByRole('tooltip')).toHaveTextContent('api')

    await fireEvent.keyDown(bubble, { key: 'Enter' })
    expect(onBubbleClick).toHaveBeenCalledWith(SAMPLE_ITEMS[0])

    await fireEvent.keyDown(bubble, { key: ' ' })
    expect(onBubbleClick).toHaveBeenCalledTimes(2)

    await fireEvent.blur(bubble)
    expect(screen.queryByRole('tooltip')).not.toBeInTheDocument()
  })

  it('shows filtered empty state when all bubbles are hidden', async () => {
    render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        hiddenGroupKeys: new Set(['api', 'worker']),
        filteredEmptyMessage: 'Nothing visible.',
      },
    })
    expect(screen.getByText('Nothing visible.')).toBeInTheDocument()
  })

  it('emits onZoomRange after a horizontal brush drag', async () => {
    const onZoomRange = vi.fn()
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_000,
        endMs: 11_000,
        onZoomRange,
      },
    })

    const surface = container.querySelector('.overview-bubble__brush-surface')!
    const svg = container.querySelector('svg')!
    vi.spyOn(svg, 'getBoundingClientRect').mockReturnValue({
      x: 0,
      y: 0,
      left: 0,
      top: 0,
      right: 560,
      bottom: 116,
      width: 560,
      height: 116,
      toJSON: () => ({}),
    })

    await fireEvent.pointerDown(surface, {
      button: 0,
      pointerId: 1,
      clientX: 100,
    })
    await fireEvent.pointerMove(surface, {
      pointerId: 1,
      clientX: 300,
    })
    await fireEvent.pointerUp(surface, {
      pointerId: 1,
      clientX: 300,
    })

    expect(onZoomRange).toHaveBeenCalledTimes(1)
    const [zoomStart, zoomEnd] = onZoomRange.mock.calls[0]!
    expect(zoomStart).toBeGreaterThanOrEqual(1_000)
    expect(zoomEnd).toBeLessThanOrEqual(11_000)
    expect(zoomEnd).toBeGreaterThan(zoomStart)
  })

  it('extends the horizontal x-axis past the first and last vertical tick lines', () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
      },
    })

    const horizontalLines = [
      ...container.querySelectorAll(
        '.overview-bubble__grid-line:not(.overview-bubble__grid-line--vertical)'
      ),
    ]
    const verticalLines = [
      ...container.querySelectorAll('.overview-bubble__grid-line--vertical'),
    ]
    expect(horizontalLines.length).toBe(2)
    expect(verticalLines.length).toBeGreaterThanOrEqual(2)

    const firstTickX = Number(verticalLines[0]!.getAttribute('x1'))
    const lastTickX = Number(
      verticalLines[verticalLines.length - 1]!.getAttribute('x1')
    )
    for (const line of horizontalLines) {
      expect(Number(line.getAttribute('x1'))).toBeLessThan(firstTickX)
      expect(Number(line.getAttribute('x2'))).toBeGreaterThan(lastTickX)
    }
    expect(container.querySelector('.overview-bubble__y-axis')).toBeNull()

    const svg = container.querySelector('svg.overview-bubble__svg')!
    expect(svg).toHaveAttribute('role', 'group')
    const tickLabels = [
      ...container.querySelectorAll('.overview-bubble__tick-label'),
    ]
    expect(tickLabels[0]).toHaveAttribute('text-anchor', 'middle')
    expect(tickLabels[tickLabels.length - 1]).toHaveAttribute(
      'text-anchor',
      'middle'
    )
    expect(firstTickX).toBe(24)
    expect(Number(verticalLines[0]!.getAttribute('y1'))).toBe(14)
    expect(Number(verticalLines[0]!.getAttribute('y2'))).toBe(112)
  })

  it('renders left-gutter Y-axis ticks and horizontal guides only in continuous mode', () => {
    const continuous = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS.map((item, idx) => ({
          ...item,
          yValue: idx === 0 ? 10 : 100,
        })),
        mode: 'continuous',
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        yMin: 0,
        yMax: 100,
        formatYTick: value => `${value} ms`,
      },
    })

    const yLabels = [
      ...continuous.container.querySelectorAll(
        '.overview-bubble__y-tick-label'
      ),
    ].map(node => node.textContent?.trim())
    expect(yLabels).toEqual(['100 ms', '50 ms', '0 ms'])

    const hGuides = continuous.container.querySelectorAll(
      '.overview-bubble__grid-line--horizontal'
    )
    expect(hGuides.length).toBe(2)

    const verticalLines = continuous.container.querySelectorAll(
      '.overview-bubble__grid-line--vertical'
    )
    expect(Number(verticalLines[0]!.getAttribute('x1'))).toBeGreaterThan(72)
  })

  it('uses Y-axis gutters, start/end x-tick anchors, lane guides, and category labels in categorical mode', () => {
    const categories = ['FATAL', 'ERROR', 'WARN', 'INFO', 'DEBUG', 'TRACE']
    const { container } = render(OverviewBubbleChart, {
      props: {
        mode: 'categorical',
        categories,
        height: 180,
        items: [
          {
            id: 'log-err',
            groupKey: 'api',
            groupLabel: 'api',
            timeMs: 1_700_000_000_000,
            count: 5,
            errorCount: 5,
            color: 'rgb(255, 0, 0)',
            yCategory: 'ERROR',
          },
        ],
        legendGroups: [
          { key: 'api', label: 'api', color: 'rgb(255, 0, 0)', count: 5 },
        ],
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
      },
    })

    const svg = container.querySelector('svg.overview-bubble__svg')!
    expect(svg).toHaveAttribute('role', 'group')

    const labels = [
      ...container.querySelectorAll('.overview-bubble__category-label'),
    ]
    expect(labels.map(el => el.textContent?.trim())).toEqual(categories)
    expect(Number(labels[0]!.getAttribute('x'))).toBe(70)

    const lanes = [
      ...container.querySelectorAll('.overview-bubble__grid-line--lane'),
    ]
    expect(lanes).toHaveLength(6)
    expect(Number(lanes[0]!.getAttribute('x1'))).toBe(92)

    // innerHeight = 180 - 24 - 38 = 118, bandHeight = 118 / 6, ERROR is index 1 -> 24 + 1.5 * (118 / 6) = 53.5
    const bubbleCircle = container.querySelector(
      '[data-bubble-id="log-err"] .overview-bubble__circle'
    )!
    expect(Number(bubbleCircle.getAttribute('cy'))).toBeCloseTo(53.5, 3)
    expect(Number(lanes[1]!.getAttribute('y1'))).toBeCloseTo(53.5, 3)

    const verticalLines = [
      ...container.querySelectorAll('.overview-bubble__grid-line--vertical'),
    ]
    expect(Number(verticalLines[0]!.getAttribute('x1'))).toBeGreaterThan(92)
    expect(Number(verticalLines[0]!.getAttribute('y1'))).toBe(24)
    expect(Number(verticalLines[0]!.getAttribute('y2'))).toBe(142)

    const tickLabels = [
      ...container.querySelectorAll('.overview-bubble__tick-label'),
    ]
    expect(tickLabels[0]).toHaveAttribute('text-anchor', 'start')
    expect(tickLabels[tickLabels.length - 1]).toHaveAttribute(
      'text-anchor',
      'end'
    )
  })

  it('uses role="group" on the svg so interactive bubbles are not nested inside role="img"', () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        ariaLabel: 'Metrics activity over time',
      },
    })

    const svg = container.querySelector('svg.overview-bubble__svg')!
    expect(svg).toHaveAttribute('role', 'group')
    expect(svg).toHaveAttribute('aria-label', 'Metrics activity over time')
    expect(
      screen.getByRole('group', { name: 'Metrics activity over time' })
    ).toBe(svg)
  })

  it('renders a moated orbit error ring behind bubble fills and clean stroke on healthy bubbles', async () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
      },
    })

    const errorRingsGroup = container.querySelector(
      '.overview-bubble__error-rings'
    )!
    const bubblesGroup = container.querySelector('.overview-bubble__bubbles')!
    expect(errorRingsGroup).not.toBeNull()
    expect(
      Boolean(
        errorRingsGroup.compareDocumentPosition(bubblesGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)

    const errorNode = container.querySelector('[data-bubble-id="api-1"]')!
    const errorCircle = errorNode.querySelector('.overview-bubble__circle')!
    const errorRing = container.querySelector(
      '.overview-bubble__error-ring[data-error-ring-for="api-1"]'
    )!
    const errorRadius = Number(errorCircle.getAttribute('r'))
    expect(Number(errorRing.getAttribute('r'))).toBeCloseTo(
      errorRadius + 3.5,
      3
    )
    expect(errorRing).toHaveAttribute('stroke', 'var(--color-error)')
    expect(errorRing).toHaveAttribute('stroke-width', '1.75')
    expect(errorRing).toHaveAttribute('fill', 'none')
    expect(errorRingsGroup.getAttribute('mask')).toMatch(/^url\(#.+\)$/)
    expect(errorCircle).toHaveAttribute('stroke', 'none')
    expect(errorCircle).toHaveAttribute('stroke-width', '0')
    expect(errorCircle).toHaveAttribute('fill-opacity', '0.9')

    await fireEvent.focus(errorNode)
    expect(errorCircle).toHaveAttribute('stroke', 'var(--color-base-content)')
    expect(errorCircle).toHaveAttribute('stroke-width', '1.5')
    expect(errorCircle).toHaveAttribute('fill-opacity', '1')
    expect(errorRing).toHaveAttribute('stroke', 'var(--color-error)')

    await fireEvent.blur(errorNode)
    expect(errorCircle).toHaveAttribute('stroke', 'none')
    expect(errorCircle).toHaveAttribute('stroke-width', '0')
    expect(errorCircle).toHaveAttribute('fill-opacity', '0.9')

    const healthyNode = container.querySelector('[data-bubble-id="worker-1"]')!
    const healthyCircle = healthyNode.querySelector('.overview-bubble__circle')!
    expect(
      container.querySelector(
        '.overview-bubble__error-ring[data-error-ring-for="worker-1"]'
      )
    ).toBeNull()
    expect(healthyCircle).toHaveAttribute('stroke', 'var(--color-base-200)')
    expect(healthyCircle).toHaveAttribute('stroke-width', '1.5')
    expect(container.querySelector('.overview-bubble__card--bare')).toBeNull()
  })

  it('uses a transparent error-ring mask with no opaque backing discs or resting strokes when bare is true', async () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        bare: true,
      },
    })

    expect(
      container.querySelector('.overview-bubble__card--bare')
    ).not.toBeNull()

    expect(container.querySelector('.overview-bubble__error-moat')).toBeNull()
    expect(container.querySelector('.overview-bubble__backing')).toBeNull()

    const errorRing = container.querySelector(
      '.overview-bubble__error-ring[data-error-ring-for="api-1"]'
    )!
    expect(errorRing).toHaveAttribute('stroke', 'var(--color-error)')

    const healthyNode = container.querySelector('[data-bubble-id="worker-1"]')!
    const healthyCircle = healthyNode.querySelector('.overview-bubble__circle')!
    expect(healthyCircle).toHaveAttribute('stroke', 'none')
    expect(healthyCircle).toHaveAttribute('stroke-width', '0')

    await fireEvent.focus(healthyNode)
    expect(healthyCircle).toHaveAttribute('stroke', 'var(--color-base-content)')
    expect(healthyCircle).toHaveAttribute('stroke-width', '1.5')
  })

  it('separates crowded beeswarm error rings from neighbouring bubbles in bare mode', () => {
    const t = 1_700_000_060_000
    const crowdedItems: OverviewBubbleDatum[] = [
      {
        id: 'err-a',
        groupKey: 'checkout',
        groupLabel: 'checkout',
        timeMs: t,
        count: 24,
        errorCount: 3,
        color: 'rgb(130, 116, 247)',
      },
      {
        id: 'err-b',
        groupKey: 'payments',
        groupLabel: 'payments',
        timeMs: t,
        count: 14,
        errorCount: 2,
        color: 'rgb(255, 168, 21)',
      },
      ...Array.from({ length: 5 }, (_, idx) => ({
        id: `ok-${idx}`,
        groupKey: `svc-${idx}`,
        groupLabel: `svc-${idx}`,
        timeMs: t,
        count: 18 - idx * 3,
        errorCount: 0,
        color: 'rgb(0, 128, 255)',
      })),
    ]
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: crowdedItems,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        bare: true,
      },
    })

    const errorRings = [
      ...container.querySelectorAll('.overview-bubble__error-ring'),
    ]
    expect(errorRings).toHaveLength(2)

    const circles = [...container.querySelectorAll('[data-bubble-id]')].map(
      node => {
        const circle = node.querySelector('.overview-bubble__circle')!
        const id = node.getAttribute('data-bubble-id')!
        const hasError = id.startsWith('err-')
        return {
          id,
          hasError,
          cx: Number(circle.getAttribute('cx')),
          cy: Number(circle.getAttribute('cy')),
          r: Number(circle.getAttribute('r')),
        }
      }
    )

    for (const err of circles.filter(c => c.hasError)) {
      for (const other of circles) {
        if (other.id === err.id) continue
        const dist = Math.hypot(other.cx - err.cx, other.cy - err.cy)
        const minSeparation = err.r + 4.5 + other.r
        expect(dist).toBeGreaterThanOrEqual(minSeparation - 1e-6)
      }
    }
  })

  it('renders a rounded bottom-left axis frame and clips corner gridlines in continuous and categorical modes', () => {
    const continuous = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS.map((item, idx) => ({
          ...item,
          yValue: idx === 0 ? 10 : 100,
        })),
        mode: 'continuous',
        height: 82,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        yMin: 0,
        yMax: 100,
        formatYTick: value => `${value} ms`,
      },
    })

    const continuousFrame = continuous.container.querySelector(
      '.overview-bubble__axis-frame'
    )
    expect(continuousFrame).not.toBeNull()
    expect(continuousFrame!.getAttribute('d')).toContain('A 10 10 0 0 0')
    expect(
      continuous.container.querySelectorAll(
        '.overview-bubble__grid-line--vertical'
      ).length
    ).toBeGreaterThanOrEqual(1)
    for (const line of continuous.container.querySelectorAll(
      '.overview-bubble__grid-line--vertical'
    )) {
      expect(Number(line.getAttribute('x1'))).toBeGreaterThan(72.5)
    }

    const continuousFull = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS.map((item, idx) => ({
          ...item,
          yValue: idx === 0 ? 10 : 100,
        })),
        mode: 'continuous',
        height: 136,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
        yMin: 0,
        yMax: 100,
        formatYTick: value => `${value} ms`,
      },
    })

    const fullFrame = continuousFull.container.querySelector(
      '.overview-bubble__axis-frame'
    )
    expect(fullFrame).not.toBeNull()
    expect(fullFrame!.getAttribute('d')).toBe(
      'M 72 24 L 72 86 A 12 12 0 0 0 84 98 L 560 98'
    )
    for (const line of continuousFull.container.querySelectorAll(
      '.overview-bubble__grid-line--vertical'
    )) {
      expect(Number(line.getAttribute('x1'))).toBeGreaterThan(72.5)
    }

    const categorical = render(OverviewBubbleChart, {
      props: {
        mode: 'categorical',
        categories: ['FATAL', 'ERROR', 'WARN', 'INFO', 'DEBUG', 'TRACE'],
        height: 180,
        items: [
          {
            id: 'log-trace',
            groupKey: 'api',
            groupLabel: 'api',
            timeMs: 1_700_000_000_000,
            count: 5,
            errorCount: 0,
            color: 'rgb(0, 128, 255)',
            yCategory: 'TRACE',
          },
        ],
        legendGroups: [
          { key: 'api', label: 'api', color: 'rgb(0, 128, 255)', count: 5 },
        ],
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
      },
    })

    const categoricalFrame = categorical.container.querySelector(
      '.overview-bubble__axis-frame'
    )
    expect(categoricalFrame).not.toBeNull()
    expect(categoricalFrame!.getAttribute('d')).toBe(
      'M 92 24 L 92 130 A 12 12 0 0 0 104 142 L 560 142'
    )
    const lanes = categorical.container.querySelectorAll(
      '.overview-bubble__grid-line--lane'
    )
    // TRACE lane sits at y = 24 + 5.5 * (118 / 6) = 132.1667, inside bottom 12px zone (130..142)
    const traceLaneY = Number(lanes[5]!.getAttribute('y1'))
    const expectedTraceX1 =
      92 + 12 - Math.sqrt(12 * 12 - (traceLaneY - 130) * (traceLaneY - 130))
    expect(traceLaneY).toBeGreaterThan(130)
    expect(Number(lanes[5]!.getAttribute('x1'))).toBeCloseTo(expectedTraceX1, 3)
    expect(Number(lanes[0]!.getAttribute('x1'))).toBe(92)
    for (const line of categorical.container.querySelectorAll(
      '.overview-bubble__grid-line--vertical'
    )) {
      expect(Number(line.getAttribute('x1'))).toBeGreaterThan(92.5)
    }
  })

  it('omits the rounded axis frame and keeps the straight baseline in beeswarm mode', () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        mode: 'beeswarm',
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_120_000,
      },
    })

    expect(container.querySelector('.overview-bubble__axis-frame')).toBeNull()
    const horizontalLines = container.querySelectorAll(
      '.overview-bubble__grid-line:not(.overview-bubble__grid-line--vertical)'
    )
    expect(horizontalLines).toHaveLength(2)
    expect(Number(horizontalLines[1]!.getAttribute('x1'))).toBe(0)
    expect(Number(horizontalLines[1]!.getAttribute('x2'))).toBe(560)
    expect(Number(horizontalLines[1]!.getAttribute('y1'))).toBe(112)
    expect(Number(horizontalLines[1]!.getAttribute('y2'))).toBe(112)
    const verticalLines = container.querySelectorAll(
      '.overview-bubble__grid-line--vertical'
    )
    expect(Number(verticalLines[0]!.getAttribute('x1'))).toBe(24)
  })

  it('uses a transparent SVG mask for error rings with no opaque backing discs in bare mode', () => {
    const { container } = render(OverviewBubbleChart, {
      props: {
        bare: true,
        items: [
          {
            id: 'err-b',
            groupKey: 'api',
            groupLabel: 'api',
            timeMs: 1_700_000_010_000,
            count: 10,
            errorCount: 2,
            color: 'rgb(255, 80, 80)',
          },
          {
            id: 'ok-b',
            groupKey: 'db',
            groupLabel: 'db',
            timeMs: 1_700_000_010_000,
            count: 8,
            errorCount: 0,
            color: 'rgb(80, 180, 255)',
          },
        ],
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_700_000_000_000,
        endMs: 1_700_000_020_000,
      },
    })

    const errorRings = container.querySelector('.overview-bubble__error-rings')
    expect(errorRings).not.toBeNull()
    const maskAttr = errorRings!.getAttribute('mask') ?? ''
    expect(maskAttr.startsWith('url(#')).toBe(true)
    const maskId = maskAttr.slice(5, -1)
    const mask = container.querySelector(`mask[id="${maskId}"]`)
    expect(mask).not.toBeNull()
    expect(mask!.querySelectorAll('circle').length).toBe(2)
    expect(container.querySelector('.overview-bubble__error-moat')).toBeNull()
    expect(container.querySelector('.overview-bubble__backing')).toBeNull()
  })

  it('does not swallow the next bubble click or Enter key after a brush drag', async () => {
    const onZoomRange = vi.fn()
    const onBubbleClick = vi.fn()
    const { container } = render(OverviewBubbleChart, {
      props: {
        items: SAMPLE_ITEMS,
        legendGroups: SAMPLE_GROUPS,
        startMs: 1_000,
        endMs: 11_000,
        onZoomRange,
        onBubbleClick,
      },
    })

    const surface = container.querySelector('.overview-bubble__brush-surface')!
    await fireEvent.pointerDown(surface, {
      pointerId: 1,
      button: 0,
      clientX: 100,
    })
    await fireEvent.pointerMove(surface, { pointerId: 1, clientX: 250 })
    await fireEvent.pointerUp(surface, { pointerId: 1, clientX: 250 })
    expect(onZoomRange).toHaveBeenCalledTimes(1)

    const bubble = container.querySelector('.overview-bubble__node')!
    await fireEvent.keyDown(bubble, { key: 'Enter' })
    expect(onBubbleClick).toHaveBeenCalledTimes(1)

    await new Promise(resolve => setTimeout(resolve, 10))
    await fireEvent.click(bubble)
    expect(onBubbleClick).toHaveBeenCalledTimes(2)
  })
})
