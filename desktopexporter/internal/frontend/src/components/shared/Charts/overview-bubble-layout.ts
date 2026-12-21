export type OverviewBubbleMode = 'beeswarm' | 'continuous' | 'categorical'

export type OverviewBubbleDatum = {
  id: string
  groupKey: string
  groupLabel: string
  /** Bucket start in Unix milliseconds (converted safely from decimal ns). */
  timeMs: number
  /** Numeric count driving area-proportional radius. */
  count: number
  errorCount: number
  color: string
  /** Y coordinate in domain units for continuous mode, or category index for categorical mode. */
  yValue?: number
  yCategory?: string
}

export type OverviewPlacedBubble<
  T extends OverviewBubbleDatum = OverviewBubbleDatum,
> = {
  datum: T
  cx: number
  cy: number
  r: number
}

export const OVERVIEW_MIN_BUBBLE_RADIUS = 4
export const OVERVIEW_MAX_BUBBLE_RADIUS = 15
export const OVERVIEW_RADIUS_SCALE_FLOOR = 10
export const OVERVIEW_ERROR_RING_EXTENT = 4.5
const BEESWARM_PAD_PX = 2

/**
 * Converts a decimal nanosecond string to Unix milliseconds without losing the
 * millisecond precision needed for chart positioning.
 */
export function nsStringToMs(value: string): number {
  const ns = BigInt(value)
  return Number(ns / 1_000_000n)
}

/**
 * Computes a single-stage area-proportional bubble radius anchored at count = 1
 * with a scale floor so small batches still separate meaningfully.
 */
export function overviewBubbleRadius(
  count: number,
  maxCount: number,
  minRadius = OVERVIEW_MIN_BUBBLE_RADIUS,
  maxRadius = OVERVIEW_MAX_BUBBLE_RADIUS
): number {
  if (count <= 0 || maxCount <= 0) return minRadius
  const effectiveMax = Math.max(maxCount, OVERVIEW_RADIUS_SCALE_FLOOR)
  const clamped = Math.min(effectiveMax, Math.max(1, count))
  const normalized = (clamped - 1) / (effectiveMax - 1)
  return minRadius + Math.sqrt(normalized) * (maxRadius - minRadius)
}

function visualRadius(r: number, errorCount: number): number {
  return errorCount > 0 ? r + OVERVIEW_ERROR_RING_EXTENT : r
}

/**
 * Places bubbles deterministically with greedy vertical circle-dodging around
 * the plot centreline for beeswarm mode, or maps directly to continuous /
 * categorical Y positions for Traces and Logs overviews.
 */
export function layoutOverviewBubbles<T extends OverviewBubbleDatum>(
  items: readonly T[],
  options: {
    mode: OverviewBubbleMode
    width: number
    height: number
    startMs: number
    endMs: number
    padTop?: number
    padBottom?: number
    padLeft?: number
    padRight?: number
    yMin?: number
    yMax?: number
    categories?: readonly string[]
  }
): OverviewPlacedBubble<T>[] {
  if (items.length === 0 || options.width <= 0 || options.height <= 0) {
    return []
  }

  const padTop = options.padTop ?? 8
  const padBottom = options.padBottom ?? 22
  const padLeft = options.padLeft ?? 12
  const padRight = options.padRight ?? 12
  const innerWidth = Math.max(1, options.width - padLeft - padRight)
  const innerHeight = Math.max(1, options.height - padTop - padBottom)
  const spanMs = options.endMs - options.startMs
  const centerY = padTop + innerHeight / 2

  let maxCount = 0
  for (const item of items) {
    if (item.count > maxCount) maxCount = item.count
  }

  const xFor = (timeMs: number) => {
    if (spanMs <= 0) return padLeft + innerWidth / 2
    const ratio = (timeMs - options.startMs) / spanMs
    return padLeft + Math.min(1, Math.max(0, ratio)) * innerWidth
  }

  if (options.mode === 'continuous') {
    const yMin = options.yMin ?? 0
    const yMax = options.yMax ?? 1
    const ySpan = yMax - yMin
    return items.map(datum => {
      const r = overviewBubbleRadius(datum.count, maxCount)
      const raw = datum.yValue ?? yMin
      const ratio =
        ySpan <= 0 ? 0.5 : Math.min(1, Math.max(0, (raw - yMin) / ySpan))
      const cy = padTop + (1 - ratio) * innerHeight
      return { datum, cx: xFor(datum.timeMs), cy, r }
    })
  }

  if (options.mode === 'categorical') {
    const cats = options.categories ?? []
    const bandHeight = cats.length > 0 ? innerHeight / cats.length : innerHeight
    const catIndex = new Map<string, number>()
    cats.forEach((cat, idx) => catIndex.set(cat, idx))
    const placed: OverviewPlacedBubble<T>[] = []
    const groups = new Map<string, T[]>()
    for (const datum of items) {
      const idx =
        datum.yCategory !== undefined
          ? (catIndex.get(datum.yCategory) ?? 0)
          : Math.max(
              0,
              Math.min(cats.length - 1, Math.round(datum.yValue ?? 0))
            )
      const key = `${idx}:${datum.timeMs}`
      const group = groups.get(key)
      if (group) group.push(datum)
      else groups.set(key, [datum])
    }
    for (const [key, group] of groups) {
      const idx = Number(key.split(':')[0])
      const cy = padTop + (idx + 0.5) * bandHeight
      const ordered = [...group].sort((a, b) => {
        if (b.count !== a.count) return b.count - a.count
        return a.id < b.id ? -1 : a.id > b.id ? 1 : 0
      })
      const baseSpread = ordered.length > 1 ? 8 : 0
      ordered.forEach((datum, pos) => {
        const r = overviewBubbleRadius(datum.count, maxCount)
        const offset = (pos - (ordered.length - 1) / 2) * baseSpread
        const cx = Math.min(
          padLeft + innerWidth,
          Math.max(padLeft, xFor(datum.timeMs) + offset)
        )
        placed.push({ datum, cx, cy, r })
      })
    }
    return placed
  }

  // Beeswarm mode: sort largest first, then earliest time, then id for stability.
  const ordered = [...items].sort((a, b) => {
    if (a.timeMs !== b.timeMs) return a.timeMs - b.timeMs
    if (b.count !== a.count) return b.count - a.count
    return a.id < b.id ? -1 : a.id > b.id ? 1 : 0
  })

  const placed: OverviewPlacedBubble<T>[] = []
  const minY = padTop + OVERVIEW_MIN_BUBBLE_RADIUS
  const maxY = padTop + innerHeight - OVERVIEW_MIN_BUBBLE_RADIUS

  const collides = (cx: number, cy: number, vr: number): boolean => {
    for (const other of placed) {
      const dx = cx - other.cx
      const dy = cy - other.cy
      const minDist =
        vr + visualRadius(other.r, other.datum.errorCount) + BEESWARM_PAD_PX
      if (dx * dx + dy * dy < minDist * minDist) {
        return true
      }
    }
    return false
  }

  for (const datum of ordered) {
    const cx = xFor(datum.timeMs)
    const ringExtent = datum.errorCount > 0 ? OVERVIEW_ERROR_RING_EXTENT : 0
    const r = Math.min(
      overviewBubbleRadius(datum.count, maxCount),
      Math.max(OVERVIEW_MIN_BUBBLE_RADIUS, innerHeight / 2 - ringExtent)
    )
    const vr = visualRadius(r, datum.errorCount)
    const low = Math.min(centerY, Math.max(minY, padTop + vr))
    const high = Math.max(centerY, Math.min(maxY, padTop + innerHeight - vr))

    let bestY = centerY
    if (collides(cx, centerY, vr)) {
      const maxOffset = Math.ceil(Math.max(centerY - low, high - centerY))
      let found = false
      for (let step = 1; step <= maxOffset; step += 1) {
        const up = centerY - step
        if (up >= low && !collides(cx, up, vr)) {
          bestY = up
          found = true
          break
        }
        const down = centerY + step
        if (down <= high && !collides(cx, down, vr)) {
          bestY = down
          found = true
          break
        }
      }
      if (!found) {
        // Fallback: clamp to the edge side with fewer overlaps.
        bestY = placed.length % 2 === 0 ? low : high
      }
    }
    placed.push({ datum, cx, cy: bestY, r })
  }

  return placed
}

/**
 * Matches Evals' isolate-on-click legend behaviour:
 * - Plain click isolates the clicked key, or restores all if it was already isolated.
 * - Cmd/Ctrl click toggles the clicked key additively, resetting if all would be hidden.
 */
export function resolveOverviewLegendClick(
  allKeys: readonly string[],
  hiddenKeys: ReadonlySet<string>,
  clickedKey: string,
  options: { additive?: boolean } = {}
): Set<string> {
  if (allKeys.length === 0) return new Set()
  const uniqueKeys = [...new Set(allKeys)]
  if (!uniqueKeys.includes(clickedKey)) return new Set(hiddenKeys)

  if (options.additive) {
    const next = new Set(hiddenKeys)
    if (next.has(clickedKey)) {
      next.delete(clickedKey)
    } else {
      next.add(clickedKey)
    }
    if (next.size >= uniqueKeys.length) {
      return new Set()
    }
    return next
  }

  const visible = uniqueKeys.filter(key => !hiddenKeys.has(key))
  if (visible.length === 1 && visible[0] === clickedKey) {
    return new Set()
  }
  return new Set(uniqueKeys.filter(key => key !== clickedKey))
}
