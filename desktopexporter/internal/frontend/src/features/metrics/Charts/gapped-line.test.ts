import { describe, expect, it } from 'vitest'
import type { ChartPoint } from '@/features/metrics/metric-chart-types'
import {
  gappedLineClips,
  gappedLinePath,
  insideLineGap,
  insideLineGapAtX,
  pointWithinHitRadius,
} from './gapped-line'
import { normalizedLinearScale } from './normalized-linear-scale'

const x = (date: Date) => date.getTime()
const y = (value: number) => value
const points: ChartPoint[] = [
  { date: new Date(0), value: 0 },
  { date: new Date(10), value: 42 },
  { date: new Date(40), value: 45, breakBefore: true },
  { date: new Date(50), value: 0 },
]

describe('gap-preserving lines', () => {
  it('keeps both boundary points but never connects across the gap', () => {
    expect(gappedLinePath(points, x, y)).toBe('M0,0L10,42M40,45L50,0')
    expect(points.map(p => p.date.getTime())).toEqual([0, 10, 40, 50])
  })

  it('keeps isolated samples visible as zero-length round-capped strokes', () => {
    expect(gappedLinePath(points.slice(1, 3), x, y)).toBe(
      'M10,42l0,0M40,45l0,0'
    )
  })

  it('leaves a stroke-width opening when gap endpoints project less than a pixel apart', () => {
    const clips = gappedLineClips(points, date => x(date) / 100, 1.75, -2, 3)
    expect(clips).toEqual([
      { x: -2, width: 1.375 },
      { x: 1.125, width: 1.875 },
    ])
    expect(clips[1]!.x - (clips[0]!.x + clips[0]!.width)).toBe(1.75)
  })

  it('coalesces overlapping minimum-width openings without negative rectangles', () => {
    const dense = [0, 1, 2, 10].map((time, i): ChartPoint => {
      const point: ChartPoint = { date: new Date(time), value: time }
      if (i === 1 || i === 2) point.breakBefore = true
      return point
    })
    expect(gappedLineClips(dense, x, 4, 0, 10)).toEqual([
      { x: 3.5, width: 6.5 },
    ])
  })

  it('allows exact endpoints and continuous intervals, but not times inside a gap', () => {
    for (const time of [0, 5, 10, 40, 45, 50])
      expect(insideLineGap(points, new Date(time))).toBe(false)
    for (const time of [11, 25, 39])
      expect(insideLineGap(points, new Date(time))).toBe(true)
  })

  it('does not turn zero into a gap and still breaks on non-finite values', () => {
    expect(
      gappedLinePath(
        [
          { date: new Date(0), value: 0 },
          { date: new Date(1), value: 0 },
          { date: new Date(2), value: NaN },
          { date: new Date(3), value: 0 },
        ],
        x,
        y
      )
    ).toBe('M0,0L1,0M3,0l0,0')
  })

  it('detects fractional-millisecond positions without rounding to an endpoint', () => {
    const short = [0, 1, 3, 4].map((time, i): ChartPoint => {
      const point: ChartPoint = { date: new Date(time), value: 0 }
      if (i === 2) point.breakBefore = true
      return point
    })
    const scale = (date: Date) => date.getTime() * 100
    expect(insideLineGapAtX(short, 150, scale)).toBe(true)
    expect(insideLineGapAtX(short, 100, scale)).toBe(false)
    expect(insideLineGapAtX(short, 300, scale)).toBe(false)
    expect(pointWithinHitRadius(short, 150, 0, scale, y)).toBeUndefined()
    expect(pointWithinHitRadius(short, 105, 0, scale, y)).toBe(short[1])
    expect(pointWithinHitRadius(short, 295, 0, scale, y)).toBe(short[2])
  })

  it('uses a six-pixel circle rather than a full-height endpoint strip', () => {
    const endpoint = points[1]!
    expect(pointWithinHitRadius(points, 16, 42, x, y)).toBe(endpoint)
    expect(pointWithinHitRadius(points, 13, 46, x, y)).toBe(endpoint)
    expect(pointWithinHitRadius(points, 15, 47, x, y)).toBeUndefined()
    expect(pointWithinHitRadius(points, 16.01, 42, x, y)).toBeUndefined()
  })

  it('chooses by distance among coincident timestamps and ignores non-finite values', () => {
    const coincident = [NaN, 10, 20].map(value => ({
      date: new Date(10),
      value,
    }))
    expect(pointWithinHitRadius(coincident, 12, 19, x, y)).toBe(coincident[2])
    expect(pointWithinHitRadius(coincident, 12, 11, x, y)).toBe(coincident[1])
  })

  it('scales extreme opposite-sign gauge domains without NaN coordinates or ticks', () => {
    for (const [min, max] of [
      [-1e308, 1e308],
      [-9e307, 9e307],
      [-Number.MAX_VALUE, Number.MAX_VALUE],
    ] as const) {
      const exactScale = normalizedLinearScale()
        .domain([min, max])
        .range([200, 0])
      expect(exactScale(min)).toBe(200)
      expect(exactScale(0)).toBe(100)
      expect(exactScale(max)).toBe(0)

      const scale = exactScale.copy().nice()
      const [niceMin, niceMax] = scale.domain()
      expect(scale(niceMin!)).toBe(200)
      expect(scale(0)).toBe(100)
      expect(scale(niceMax!)).toBe(0)
      expect(Number.isFinite(scale(min))).toBe(true)
      expect(Number.isFinite(scale(max))).toBe(true)

      const ticks = scale.ticks(5)
      expect(ticks.length).toBeGreaterThanOrEqual(3)
      expect(ticks.every(Number.isFinite)).toBe(true)
      expect(Number.isFinite(scale.invert(100))).toBe(true)

      const path = gappedLinePath(
        [
          { date: new Date(0), value: min },
          { date: new Date(10), value: 0 },
          { date: new Date(20), value: max },
        ],
        x,
        exactScale
      )
      expect(path).toBe('M0,200L10,100L20,0')
      expect(path).not.toContain('NaN')
    }
  })
})
