import { describe, expect, it } from 'vitest'
import {
  layoutOverviewBubbles,
  nsStringToMs,
  overviewBubbleRadius,
  resolveOverviewLegendClick,
} from './overview-bubble-layout'

describe('overview-bubble-layout', () => {
  it('converts nanosecond strings to milliseconds cleanly', () => {
    expect(nsStringToMs('1700000000123456789')).toBe(1700000000123)
  })

  it('scales radii sublinearly with log1p counts', () => {
    const one = overviewBubbleRadius(1, 500)
    const ten = overviewBubbleRadius(10, 500)
    const max = overviewBubbleRadius(500, 500)
    expect(one).toBeGreaterThan(4)
    expect(ten).toBeGreaterThan(one)
    expect(max).toBe(15)
    expect(overviewBubbleRadius(0, 500)).toBe(4)
  })

  it('dodges overlapping bubbles deterministically in beeswarm mode', () => {
    const items = [
      {
        id: 'a',
        groupKey: 'api',
        groupLabel: 'api',
        timeMs: 1000,
        count: 10,
        errorCount: 0,
        color: '#fff',
      },
      {
        id: 'b',
        groupKey: 'web',
        groupLabel: 'web',
        timeMs: 1000,
        count: 10,
        errorCount: 1,
        color: '#f00',
      },
      {
        id: 'c',
        groupKey: 'db',
        groupLabel: 'db',
        timeMs: 1000,
        count: 5,
        errorCount: 0,
        color: '#0f0',
      },
    ]
    const first = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width: 400,
      height: 140,
      startMs: 0,
      endMs: 2000,
    })
    const second = layoutOverviewBubbles(items, {
      mode: 'beeswarm',
      width: 400,
      height: 140,
      startMs: 0,
      endMs: 2000,
    })
    expect(first).toEqual(second)
    expect(first).toHaveLength(3)
    for (let i = 0; i < first.length; i += 1) {
      for (let j = i + 1; j < first.length; j += 1) {
        const a = first[i]!
        const b = first[j]!
        const dist = Math.hypot(a.cx - b.cx, a.cy - b.cy)
        expect(dist).toBeGreaterThanOrEqual(a.r + b.r)
      }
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
