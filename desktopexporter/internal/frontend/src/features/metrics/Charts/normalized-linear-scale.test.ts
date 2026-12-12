import { describe, expect, it } from 'vitest'
import { normalizedLinearScale } from './normalized-linear-scale'

describe('normalizedLinearScale', () => {
  it('scales and generates finite ticks for tiny subnormal-boundary domains', () => {
    const scale = normalizedLinearScale()
      .domain([1e-308, 2e-308])
      .range([200, 0])

    expect(scale(1e-308)).toBe(200)
    expect(scale(1.5e-308)).toBeCloseTo(100, 10)
    expect(scale(2e-308)).toBe(0)
    expect(scale.invert(200)).toBe(1e-308)
    expect(scale.invert(0)).toBe(2e-308)

    const ticks = scale.ticks(5)
    expect(ticks.length).toBeGreaterThanOrEqual(3)
    expect(ticks.every(Number.isFinite)).toBe(true)
    expect(ticks[0]).toBeGreaterThanOrEqual(1e-308)
    expect(ticks.at(-1)).toBeLessThanOrEqual(2e-308)
  })

  it('scales positive subnormal domains without throwing or returning empty ticks', () => {
    const scale = normalizedLinearScale()
      .domain([5e-324, 1e-323])
      .range([200, 0])

    expect(scale(5e-324)).toBe(200)
    expect(scale(1e-323)).toBe(0)
    expect(scale.invert(200)).toBe(5e-324)
    expect(scale.invert(0)).toBe(1e-323)

    const ticks = scale.ticks(5)
    expect(ticks).toEqual([5e-324, 1e-323])
  })

  it('scales symmetric subnormal domains cleanly around zero', () => {
    const scale = normalizedLinearScale()
      .domain([-5e-324, 5e-324])
      .range([200, 0])

    expect(scale(-5e-324)).toBe(200)
    expect(scale(0)).toBe(100)
    expect(scale(5e-324)).toBe(0)
    expect(scale.invert(100)).toBe(0)

    const ticks = scale.ticks(5)
    expect(ticks).toEqual([-5e-324, 0, 5e-324])
  })

  it('produces finite ticks and nices [0, 1e-320]', () => {
    const scale = normalizedLinearScale().domain([0, 1e-320]).range([200, 0])

    expect(scale(0)).toBe(200)
    expect(scale(1e-320)).toBe(0)
    expect(scale.invert(100)).toBe(5e-321)

    const ticks = scale.ticks(5)
    expect(ticks.length).toBeGreaterThanOrEqual(4)
    expect(ticks.every(Number.isFinite)).toBe(true)

    const niced = scale.copy().nice(5)
    expect(niced.domain()).toEqual([0, 1e-320])
    expect(niced.ticks(5)).toContain(1e-320)
  })

  it('inverts degenerate subnormal domains without underflowing to zero', () => {
    const scale = normalizedLinearScale()
      .domain([5e-324, 5e-324])
      .range([200, 0])

    expect(scale(5e-324)).toBe(100)
    expect(scale.invert(100)).toBe(5e-324)
    expect(scale.ticks(5)).toEqual([5e-324])
  })

  it('normalizes extreme same-sign domains so nice() does not stall or produce Infinity', () => {
    const scale = normalizedLinearScale()
      .domain([1e10, 1.7e308])
      .range([200, 0])
      .nice()

    const [niceMin, niceMax] = scale.domain()
    expect(niceMin).toBe(0)
    expect(niceMax).toBe(1.7e308)
    expect(scale(0)).toBe(200)
    expect(scale(1.7e308)).toBe(0)

    const ticks = scale.ticks(5)
    expect(ticks.length).toBeGreaterThanOrEqual(3)
    expect(ticks.every(Number.isFinite)).toBe(true)
    expect(ticks).toContain(0)
  })

  it('delegates tickFormat(count, specifier) cleanly when scaled', () => {
    const largeScale = normalizedLinearScale().domain([-1e308, 1e308])
    expect(largeScale.tickFormat(5, '.2e')(5e307)).toBe('5.00e+307')
    expect(largeScale.tickFormat(5, '.2e')(-1e308)).toBe('−1.00e+308')
    expect(largeScale.tickFormat(5, 'g')(5e307)).toBe('5e+307')
    expect(largeScale.tickFormat(5)(-5e307)).toBe('−5e+307')

    const tinyScale = normalizedLinearScale().domain([1e-308, 2e-308])
    expect(tinyScale.tickFormat(5, '.2e')(1.2e-308)).toBe('1.20e-308')
    expect(tinyScale.tickFormat(5, 'g')(1.2e-308)).toBe('1.2e-308')

    const driftScale = normalizedLinearScale().domain([1e-295, 2e-295])
    const formatted = driftScale.ticks(5).map(driftScale.tickFormat(5, ''))
    expect(formatted).toEqual([
      '1e-295',
      '1.2e-295',
      '1.4e-295',
      '1.6e-295',
      '1.8e-295',
      '2e-295',
    ])
  })
})
