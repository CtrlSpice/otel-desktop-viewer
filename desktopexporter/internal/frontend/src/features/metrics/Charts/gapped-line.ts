import { scaleLinear, type ScaleLinear } from 'd3-scale'
import { curveLinear, line, type CurveFactory } from 'd3-shape'

type Point = { date: Date; value: number; breakBefore?: true }

export const LINE_POINT_HIT_RADIUS = 6

const EXTREME_DOMAIN_THRESHOLD = 1e150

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
    const spansExtremeOppositeSigns =
      minVal < 0 && maxVal > 0 && maxAbs > EXTREME_DOMAIN_THRESHOLD
    factor = spansExtremeOppositeSigns
      ? Math.pow(10, Math.floor(Math.log10(maxAbs)))
      : 1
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
    const out: number[] = []
    for (const tick of inner.ticks(count)) {
      const unscaled = tick * factor
      if (Number.isFinite(unscaled)) out.push(unscaled)
    }
    return out
  }

  function tickFormat(
    count?: number,
    specifier?: string
  ): (d: number) => string {
    if (factor === 1) return inner.tickFormat(count, specifier)
    return (value: number) => String(value)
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
        return value * factor
      })
    }
    return scale
  }

  function invert(value: number): number {
    return inner.invert(value) * factor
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
 * Linear value scale that normalizes extreme opposite-sign domains by a
 * shared finite power of 10 so d3 span arithmetic and ticks never hit NaN.
 */
export function normalizedLinearScale(): NormalizedLinearScale {
  return wrapLinearScale(scaleLinear<number, number>(), [0, 1], 1)
}

function lineSections(points: readonly Point[]): Point[][] {
  const sections: Point[][] = []
  let start = 0
  for (let i = 0; i < points.length; i++) {
    const point = points[i]!
    const finite = Number.isFinite(point.value)
    if (point.breakBefore || !finite) {
      if (i > start) sections.push(points.slice(start, i))
      start = i
    }
    if (!finite) start = i + 1
  }
  if (start < points.length) sections.push(points.slice(start))
  return sections
}

/** Keep both real endpoints. A break starts a new path, not an undefined point. */
export function gappedLinePath(
  points: readonly Point[],
  x: (date: Date) => number,
  y: (value: number) => number,
  curve: CurveFactory = curveLinear
): string {
  const draw = line<Point>()
    .x(p => x(p.date))
    .y(p => y(p.value))
    .curve(curve)
  return lineSections(points)
    .map(section => {
      if (section.length !== 1) return draw(section) ?? ''
      const point = section[0]!
      return `M${x(point.date)},${y(point.value)}l0,0`
    })
    .join('')
}

/** Clip ink, not coordinates, to leave a stroke-width opening at each break. */
export function gappedLineClips(
  points: readonly Point[],
  x: (date: Date) => number,
  strokeWidth: number,
  left: number,
  right: number
): { x: number; width: number }[] {
  const clips: { x: number; width: number }[] = []
  let start = left
  for (let i = 1; i < points.length; i++) {
    if (!points[i]!.breakBefore) continue
    const middle = (x(points[i - 1]!.date) + x(points[i]!.date)) / 2
    const end = Math.min(right, middle - strokeWidth / 2)
    if (end > start) clips.push({ x: start, width: end - start })
    start = Math.max(start, middle + strokeWidth / 2)
  }
  if (right > start) clips.push({ x: start, width: right - start })
  return clips
}

/** A real endpoint is inspectable; a time strictly inside a gap has no value. */
export function insideLineGap(points: readonly Point[], date: Date): boolean {
  return insideLineGapAtX(points, date.getTime(), date => date.getTime())
}

function firstPointAtOrAfterX(
  points: readonly Point[],
  pointerX: number,
  x: (date: Date) => number
): number {
  let low = 0
  let high = points.length
  while (low < high) {
    const mid = Math.floor((low + high) / 2)
    if (x(points[mid]!.date) < pointerX) low = mid + 1
    else high = mid
  }
  return low
}

/** Compare drawing coordinates directly: Date would truncate fractional milliseconds. */
export function insideLineGapAtX(
  points: readonly Point[],
  pointerX: number,
  x: (date: Date) => number
): boolean {
  const low = firstPointAtOrAfterX(points, pointerX, x)
  return (
    low > 0 &&
    low < points.length &&
    points[low]!.breakBefore === true &&
    x(points[low - 1]!.date) < pointerX &&
    pointerX < x(points[low]!.date)
  )
}

/** A circular hit target, including the gap-facing side of a real endpoint. */
export function pointWithinHitRadius<T extends Point>(
  points: readonly T[],
  pointerX: number,
  pointerY: number,
  x: (date: Date) => number,
  y: (value: number) => number
): T | undefined {
  let nearest: T | undefined
  let distance = LINE_POINT_HIT_RADIUS
  const start = firstPointAtOrAfterX(
    points,
    pointerX - LINE_POINT_HIT_RADIUS,
    x
  )
  for (let i = start; i < points.length; i++) {
    const point = points[i]!
    const px = x(point.date)
    if (px > pointerX + LINE_POINT_HIT_RADIUS) break
    const candidateDistance = Math.hypot(
      px - pointerX,
      y(point.value) - pointerY
    )
    if (candidateDistance <= distance) {
      nearest = point
      distance = candidateDistance
    }
  }
  return nearest
}
