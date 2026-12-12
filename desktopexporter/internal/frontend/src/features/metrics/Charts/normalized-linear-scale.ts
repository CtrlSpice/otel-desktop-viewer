import { scaleLinear, type ScaleLinear } from 'd3-scale'

const EXTREME_LARGE_THRESHOLD = 1e150
const EXTREME_SMALL_THRESHOLD = 1e-290
const MAX_FACTOR_EXPONENT = 300

export type NormalizedLinearScale = {
  (value: number): number
  domain(): number[]
  domain(values: readonly number[]): NormalizedLinearScale
  range(): number[]
  range(values: readonly number[]): NormalizedLinearScale
  rangeRound(values: readonly number[]): NormalizedLinearScale
  clamp(): boolean
  clamp(clamp: boolean): NormalizedLinearScale
  interpolate(): (a: number, b: number) => (t: number) => number
  interpolate(
    interpolate: (a: number, b: number) => (t: number) => number
  ): NormalizedLinearScale
  ticks(count?: number): number[]
  tickFormat(count?: number, specifier?: string): (d: number) => string
  nice(count?: number): NormalizedLinearScale
  invert(value: number): number
  copy(): NormalizedLinearScale
}

function wrapLinearScale(
  inner: ScaleLinear<number, number>,
  initialDomain: number[],
  initialFactor: number
): NormalizedLinearScale {
  let rawDomain = initialDomain.slice()
  let factor = initialFactor

  function domain(): number[]
  function domain(values: readonly number[]): NormalizedLinearScale
  function domain(
    values?: readonly number[]
  ): number[] | NormalizedLinearScale {
    if (values === undefined) return rawDomain.slice()
    const next = Array.from(values, Number)
    let minVal = Infinity
    let maxVal = -Infinity
    let maxAbs = 0
    for (const value of next) {
      if (!Number.isFinite(value)) continue
      if (value < minVal) minVal = value
      if (value > maxVal) maxVal = value
      maxAbs = Math.max(maxAbs, Math.abs(value))
    }
    const span = maxAbs > 0 ? maxVal - minVal : 0
    const needsNormalization =
      maxAbs > EXTREME_LARGE_THRESHOLD ||
      (maxAbs > 0 &&
        (maxAbs < EXTREME_SMALL_THRESHOLD ||
          (span > 0 && span < EXTREME_SMALL_THRESHOLD)))
    if (needsNormalization) {
      const exponent = Math.floor(Math.log10(maxAbs))
      const clampedExponent = Math.max(
        -MAX_FACTOR_EXPONENT,
        Math.min(MAX_FACTOR_EXPONENT, exponent)
      )
      factor = 10 ** clampedExponent
    } else {
      factor = 1
    }
    rawDomain = next
    inner.domain(next.map(value => value / factor))
    return scale
  }

  function range(): number[]
  function range(values: readonly number[]): NormalizedLinearScale
  function range(values?: readonly number[]): number[] | NormalizedLinearScale {
    if (values === undefined) return inner.range()
    inner.range(values)
    return scale
  }

  function rangeRound(values: readonly number[]): NormalizedLinearScale {
    inner.rangeRound(values)
    return scale
  }

  function clamp(): boolean
  function clamp(enabled: boolean): NormalizedLinearScale
  function clamp(enabled?: boolean): boolean | NormalizedLinearScale {
    if (enabled === undefined) return inner.clamp()
    inner.clamp(enabled)
    return scale
  }

  function interpolate(): (a: number, b: number) => (t: number) => number
  function interpolate(
    factory: (a: number, b: number) => (t: number) => number
  ): NormalizedLinearScale
  function interpolate(
    factory?: (a: number, b: number) => (t: number) => number
  ): ((a: number, b: number) => (t: number) => number) | NormalizedLinearScale {
    if (factory === undefined) return inner.interpolate()
    inner.interpolate(factory)
    return scale
  }

  function ticks(count?: number): number[] {
    if (
      rawDomain.length >= 2 &&
      rawDomain[0] === rawDomain[rawDomain.length - 1]
    ) {
      return [rawDomain[0]!]
    }
    if (factor === 1) return inner.ticks(count)
    const out: number[] = []
    for (const tick of inner.ticks(count)) {
      const unscaled = tick * factor
      const clean = unscaled === 0 ? 0 : unscaled
      if (
        Number.isFinite(clean) &&
        (out.length === 0 || out[out.length - 1] !== clean)
      ) {
        out.push(clean)
      }
    }
    return out
  }

  function tickFormat(
    count?: number,
    specifier?: string
  ): (d: number) => string {
    if (factor !== 1 && specifier?.endsWith('s')) {
      return scaleLinear().domain(rawDomain).tickFormat(count, specifier)
    }
    return inner.tickFormat(count, specifier)
  }

  function nice(count?: number): NormalizedLinearScale {
    if (factor === 1) {
      inner.nice(count)
      rawDomain = inner.domain()
      return scale
    }
    const scaled = inner.domain()
    const niced = inner.copy().nice(count).domain()
    const last = scaled.length - 1
    if (last >= 1) {
      const next = scaled.slice()
      if (Number.isFinite(niced[0]! * factor)) next[0] = niced[0]!
      if (Number.isFinite(niced[last]! * factor)) next[last] = niced[last]!
      inner.domain(next)
      rawDomain = next.map((value, index) => {
        if (index === 0 && next[0] === scaled[0]) return rawDomain[0]!
        if (index === last && next[last] === scaled[last]) {
          return rawDomain[last]!
        }
        const unscaled = value * factor
        return unscaled === 0 ? 0 : unscaled
      })
    }
    return scale
  }

  function invert(value: number): number {
    if (factor === 1) return inner.invert(value)
    const unscaled = inner.invert(value) * factor
    return unscaled === 0 ? 0 : unscaled
  }

  function copy(): NormalizedLinearScale {
    return wrapLinearScale(inner.copy(), rawDomain, factor)
  }

  const scale: NormalizedLinearScale = Object.assign(
    (value: number) => inner(value / factor),
    {
      domain,
      range,
      rangeRound,
      clamp,
      interpolate,
      ticks,
      tickFormat,
      nice,
      invert,
      copy,
    }
  )
  return scale
}

/**
 * Linear value scale that normalizes extreme large or tiny/subnormal domains
 * by a clamped finite power of 10 so d3 span arithmetic and ticks stay finite.
 */
export function normalizedLinearScale(): NormalizedLinearScale {
  return wrapLinearScale(scaleLinear<number, number>(), [0, 1], 1)
}
