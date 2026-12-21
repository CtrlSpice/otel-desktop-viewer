import { describe, expect, it } from 'vitest'
import {
  OVERVIEW_ERROR_RING_EXTENT,
  OVERVIEW_MAX_BUBBLE_RADIUS,
  OVERVIEW_MIN_BUBBLE_RADIUS,
  OVERVIEW_RADIUS_SCALE_FLOOR,
  layoutOverviewBubbles,
  nsStringToMs,
  overviewBubbleRadius,
  resolveOverviewLegendClick,
} from './overview-bubble-layout'

describe('overview-bubble-layout', () => {
  it('converts nanosecond strings to milliseconds cleanly', () => {
    expect(nsStringToMs('1700000000123456789')).toBe(1700000000123)
  })

  it('scales radii with single-stage sqrt anchored at count = 1 and a scale floor', () => {
    expect(OVERVIEW_RADIUS_SCALE_FLOOR).toBe(10)
    expect(OVERVIEW_ERROR_RING_EXTENT).toBe(4.5)

    expect(overviewBubbleRadius(0, 25)).toBe(OVERVIEW_MIN_BUBBLE_RADIUS)
    expect(overviewBubbleRadius(1, 25)).toBe(OVERVIEW_MIN_BUBBLE_RADIUS)
    expect(overviewBubbleRadius(1, 5)).toBe(OVERVIEW_MIN_BUBBLE_RADIUS)

    // maxCount below floor scales against OVERVIEW_RADIUS_SCALE_FLOOR (10).
    expect(overviewBubbleRadius(5, 5)).toBeCloseTo(
      OVERVIEW_MIN_BUBBLE_RADIUS +
        Math.sqrt(4 / 9) *
          (OVERVIEW_MAX_BUBBLE_RADIUS - OVERVIEW_MIN_BUBBLE_RADIUS),
      5
    )

    const one = overviewBubbleRadius(1, 25)
    const five = overviewBubbleRadius(5, 25)
    const nine = overviewBubbleRadius(9, 25)
    const max = overviewBubbleRadius(25, 25)
    expect(five).toBeGreaterThan(one)
    expect(nine).toBeGreaterThan(five)
    expect(max).toBe(OVERVIEW_MAX_BUBBLE_RADIUS)
    expect(max - nine).toBeGreaterThan(0)
    expect(five - one).toBeGreaterThan(nine - five)
  })

  it('dodges stacked error bubbles cleanly inside default beeswarm height without ring overlap', () => {
    const items = [
      {
        id: 'checkout',
        groupKey: 'checkout',
        groupLabel: 'checkout',
        timeMs: 1000,
        count: 25,
        errorCount: 3,
        color: '#8274f7',
      },
      {
        id: 'postgres',
        groupKey: 'postgres',
        groupLabel: 'postgres',
        timeMs: 1000,
        count: 5,
        errorCount: 1,
        color: '#ffa815',
      },
    ]
    const padTop = 14
    const padBottom = 24
    const height = 136
    const first = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width: 400,
      height,
      startMs: 0,
      endMs: 2000,
      padTop,
      padBottom,
    })
    const second = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width: 400,
      height,
      startMs: 0,
      endMs: 2000,
      padTop,
      padBottom,
    })
    expect(first).toEqual(second)
    expect(first).toHaveLength(2)
    for (let i = 0; i < first.length; i += 1) {
      const a = first[i]!
      const aVisual =
        a.r + (a.datum.errorCount > 0 ? OVERVIEW_ERROR_RING_EXTENT : 0)
      expect(a.cy - aVisual).toBeGreaterThanOrEqual(padTop)
      expect(a.cy + aVisual).toBeLessThanOrEqual(height - padBottom)
      for (let j = i + 1; j < first.length; j += 1) {
        const b = first[j]!
        const bVisual =
          b.r + (b.datum.errorCount > 0 ? OVERVIEW_ERROR_RING_EXTENT : 0)
        const dist = Math.hypot(a.cx - b.cx, a.cy - b.cy)
        expect(dist).toBeGreaterThanOrEqual(aVisual + bVisual + 2)
      }
    }
  })

  it('fans crowded beeswarm columns horizontally without dropping non-error bubbles into error rings', () => {
    const items = [
      {
        id: 'err-large',
        groupKey: 'checkout',
        groupLabel: 'checkout',
        timeMs: 1000,
        count: 25,
        errorCount: 4,
        color: '#8274f7',
      },
      {
        id: 'ok-large',
        groupKey: 'gateway',
        groupLabel: 'gateway',
        timeMs: 1000,
        count: 20,
        errorCount: 0,
        color: '#46a3ff',
      },
      {
        id: 'err-mid',
        groupKey: 'payments',
        groupLabel: 'payments',
        timeMs: 1000,
        count: 12,
        errorCount: 2,
        color: '#ffa815',
      },
      {
        id: 'ok-1',
        groupKey: 'cart',
        groupLabel: 'cart',
        timeMs: 1000,
        count: 9,
        errorCount: 0,
        color: '#52c41a',
      },
      {
        id: 'ok-2',
        groupKey: 'search',
        groupLabel: 'search',
        timeMs: 1000,
        count: 7,
        errorCount: 0,
        color: '#13c2c2',
      },
      {
        id: 'ok-3',
        groupKey: 'auth',
        groupLabel: 'auth',
        timeMs: 1000,
        count: 5,
        errorCount: 0,
        color: '#eb2f96',
      },
      {
        id: 'ok-4',
        groupKey: 'shipping',
        groupLabel: 'shipping',
        timeMs: 1000,
        count: 3,
        errorCount: 0,
        color: '#fa8c16',
      },
      {
        id: 'ok-5',
        groupKey: 'mailer',
        groupLabel: 'mailer',
        timeMs: 1000,
        count: 1,
        errorCount: 0,
        color: '#722ed1',
      },
    ]
    const padTop = 14
    const padBottom = 24
    const padLeft = 24
    const padRight = 24
    const width = 560
    const height = 136
    const placed = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width,
      height,
      startMs: 0,
      endMs: 2000,
      padTop,
      padBottom,
      padLeft,
      padRight,
    })

    expect(placed).toHaveLength(items.length)
    // Deterministic across runs.
    expect(
      layoutOverviewBubbles(items, {
        mode: 'beeswarm',
        width,
        height,
        startMs: 0,
        endMs: 2000,
        padTop,
        padBottom,
        padLeft,
        padRight,
      })
    ).toEqual(placed)

    // Column stays bounded near the bucket center while avoiding overlaps.
    const centerX = padLeft + (width - padLeft - padRight) / 2
    for (let i = 0; i < placed.length; i += 1) {
      const a = placed[i]!
      const aVisual =
        a.r + (a.datum.errorCount > 0 ? OVERVIEW_ERROR_RING_EXTENT : 0)
      expect(a.cy - aVisual).toBeGreaterThanOrEqual(padTop)
      expect(a.cy + aVisual).toBeLessThanOrEqual(height - padBottom)
      expect(Math.abs(a.cx - centerX)).toBeLessThanOrEqual(36)
      for (let j = i + 1; j < placed.length; j += 1) {
        const b = placed[j]!
        const bVisual =
          b.r + (b.datum.errorCount > 0 ? OVERVIEW_ERROR_RING_EXTENT : 0)
        const dist = Math.hypot(a.cx - b.cx, a.cy - b.cy)
        expect(dist).toBeGreaterThanOrEqual(aVisual + bVisual + 2 - 1e-6)
      }
    }
  })

  it('keeps non-error bubbles outside error rings even under extreme column overflow', () => {
    const items = Array.from({ length: 12 }, (_, idx) => ({
      id: `svc-${idx}`,
      groupKey: `svc-${idx}`,
      groupLabel: `svc-${idx}`,
      timeMs: 1000,
      count: idx === 0 ? 25 : 20 - idx,
      errorCount: idx === 0 ? 5 : 0,
      color: '#8274f7',
    }))
    const placed = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width: 240,
      height: 112,
      startMs: 0,
      endMs: 2000,
      padTop: 14,
      padBottom: 24,
      padLeft: 24,
      padRight: 24,
    })

    const errorBubble = placed.find(b => b.datum.id === 'svc-0')!
    const errorRingOuter = errorBubble.r + OVERVIEW_ERROR_RING_EXTENT
    for (const bubble of placed) {
      if (bubble.datum.id === errorBubble.datum.id) continue
      const dist = Math.hypot(
        bubble.cx - errorBubble.cx,
        bubble.cy - errorBubble.cy
      )
      expect(dist).toBeGreaterThanOrEqual(errorRingOuter + bubble.r - 1e-6)
    }
  })

  it('supports continuous and categorical Y modes', () => {
    const continuous = layoutOverviewBubbles(
      [
        {
          id: '1',
          groupKey: 'api',
          groupLabel: 'api',
          timeMs: 50,
          count: 2,
          errorCount: 0,
          color: '#fff',
          yValue: 100,
        },
      ],
      {
        mode: 'continuous',
        width: 200,
        height: 100,
        startMs: 0,
        endMs: 100,
        yMin: 0,
        yMax: 100,
        padTop: 10,
        padBottom: 10,
      }
    )
    expect(continuous[0]?.cy).toBe(10)

    const categorical = layoutOverviewBubbles(
      [
        {
          id: '2',
          groupKey: 'api',
          groupLabel: 'api',
          timeMs: 50,
          count: 2,
          errorCount: 0,
          color: '#fff',
          yCategory: 'ERROR',
        },
      ],
      {
        mode: 'categorical',
        width: 200,
        height: 100,
        startMs: 0,
        endMs: 100,
        categories: ['INFO', 'ERROR'],
        padTop: 0,
        padBottom: 0,
      }
    )
    expect(categorical[0]?.cy).toBe(75)
  })

  it('isolates on plain click and toggles additively with modifier', () => {
    const keys = ['a', 'b', 'c']
    const isolated = resolveOverviewLegendClick(keys, new Set(), 'b')
    expect([...isolated].sort()).toEqual(['a', 'c'])

    const restored = resolveOverviewLegendClick(keys, isolated, 'b')
    expect(restored.size).toBe(0)

    const added = resolveOverviewLegendClick(keys, isolated, 'a', {
      additive: true,
    })
    expect([...added]).toEqual(['c'])

    const resetAll = resolveOverviewLegendClick(
      keys,
      new Set(['a', 'b']),
      'c',
      { additive: true }
    )
    expect(resetAll.size).toBe(0)
  })
})
