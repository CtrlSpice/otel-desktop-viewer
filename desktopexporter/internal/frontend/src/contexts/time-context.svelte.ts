import { createContext } from 'svelte'
import {
  type Timezone,
  isDateTimestamp,
  normalizeTimezone,
  recordRecentTimeRange,
} from '@/utils/time'
import {
  navigateCurrentRoute,
  readRoute,
  subscribeToRoute,
  withQueryPatch,
  type RouteQuery,
} from '@/route'

export const TIME_RANGE_PRESETS = [
  { label: 'All', shortLabel: 'All', durationMs: undefined },
  { label: '5 min', shortLabel: '5m', durationMs: 300_000 },
  { label: '15 min', shortLabel: '15m', durationMs: 900_000 },
  { label: '30 min', shortLabel: '30m', durationMs: 1_800_000 },
  { label: '1 hr', shortLabel: '1h', durationMs: 3_600_000 },
  { label: '6 hr', shortLabel: '6h', durationMs: 21_600_000 },
  { label: '24 hr', shortLabel: '24h', durationMs: 86_400_000 },
  { label: '7 days', shortLabel: '7d', durationMs: 604_800_000 },
] as const

const [getTimeContext, setTimeContext] = createContext<TimeContext>()

export type PresetAnchor = 'now' | 'latest'

export type PresetAnchorOptions = {
  presetAnchor?: PresetAnchor
  latestDataMs?: number | null
}

export type PresetDurationMs = Exclude<
  (typeof TIME_RANGE_PRESETS)[number]['durationMs'],
  undefined
>

const DEFAULT_TIME_SELECTION: TimeSelection = {
  type: 'preset',
  durationMs: 3_600_000,
}

type TimeSelection =
  | { type: 'all' }
  | { type: 'preset'; durationMs: PresetDurationMs }
  | { type: 'custom' | 'recent'; start: number; end: number }

export type QueryTimeRangeMs = {
  startTime: number | null
  endTime: number | null
}

export type QueryTimeRangeNs = {
  startTime: bigint | null
  endTime: bigint | null
}

/**
 * Unix ms range for picker persistence, URL state and display adapters.
 * Presets store their duration and are anchored at `nowMs` or `latestDataMs`.
 * Custom and recent use the stored bounds as-is.
 */
export function selectionToQueryRangeMs(
  selection: TimeSelection,
  nowMs: number,
  options?: PresetAnchorOptions
): QueryTimeRangeMs {
  if (selection.type === 'all') {
    return { startTime: null, endTime: null }
  }
  if (selection.type === 'preset') {
    const endMs =
      options?.presetAnchor === 'latest' && options.latestDataMs != null
        ? options.latestDataMs
        : nowMs
    return {
      startTime: Math.max(0, endMs - selection.durationMs),
      endTime: Math.max(0, endMs),
    }
  }
  return { startTime: selection.start, endTime: selection.end }
}

const MAX_UINT64_NS = (1n << 64n) - 1n

function toNonNegativeNs(ms: number | null): bigint | null {
  if (ms === null) return null
  const ns = BigInt(ms) * 1_000_000n
  if (ns < 0n) return 0n
  return ns > MAX_UINT64_NS ? MAX_UINT64_NS : ns
}

/** Convert a picker selection to the absolute Unix nanoseconds query APIs use. */
export function selectionToQueryRangeNs(
  selection: TimeSelection,
  nowMs: number,
  options?: PresetAnchorOptions
): QueryTimeRangeNs {
  const { startTime, endTime } = selectionToQueryRangeMs(
    selection,
    nowMs,
    options
  )
  return {
    startTime: toNonNegativeNs(startTime),
    endTime: toNonNegativeNs(endTime),
  }
}

interface TimeContext {
  selection: TimeSelection
  tz: Timezone
  presetAnchor: PresetAnchor
  latestDataMs: number | null
  lastPresetDurationMs: PresetDurationMs
  setSelection: (selection: TimeSelection) => void
  setPresetAnchor: (anchor: PresetAnchor) => void
  snapToLiveWindow: () => boolean
  setLatestDataNs: (latestNs: bigint | null) => void
  resetSessionLatestData: () => void
  adoptUrlWindow: (query: RouteQuery) => void
  setTz: (tz: Timezone) => void
}

type TimeSelectionFields = {
  type?: unknown
  durationMs?: unknown
  start?: unknown
  end?: unknown
}

function isTimeSelectionFields(value: unknown): value is TimeSelectionFields {
  return value !== null && typeof value === 'object'
}

function hasOnlyKeys(
  value: TimeSelectionFields,
  keys: readonly string[]
): boolean {
  const actual = Object.keys(value)
  return actual.length === keys.length && keys.every(key => key in value)
}

function isBoundedSelection(
  value: TimeSelectionFields
): value is Extract<TimeSelection, { type: 'custom' | 'recent' }> {
  return (
    (value.type === 'custom' || value.type === 'recent') &&
    hasOnlyKeys(value, ['type', 'start', 'end']) &&
    isDateTimestamp(value.start) &&
    isDateTimestamp(value.end) &&
    value.start < value.end
  )
}

function isTimeSelection(value: unknown): value is TimeSelection {
  if (!isTimeSelectionFields(value)) return false
  if (value.type === 'all') return hasOnlyKeys(value, ['type'])
  if (isBoundedSelection(value)) return true
  if (value.type !== 'preset' || !hasOnlyKeys(value, ['type', 'durationMs'])) {
    return false
  }
  return (
    typeof value.durationMs === 'number' &&
    TIME_RANGE_PRESETS.some(preset => preset.durationMs === value.durationMs)
  )
}

/** Restore a valid persisted selection, default fresh sessions to 1 hr, or fall back to All on invalid data. */
function loadTimeSelection(raw: string | null): TimeSelection {
  if (raw === null) return DEFAULT_TIME_SELECTION
  if (!raw) return { type: 'all' }

  try {
    const parsed: unknown = JSON.parse(raw)
    return isTimeSelection(parsed) ? parsed : { type: 'all' }
  } catch {
    return { type: 'all' }
  }
}

function parseTimezone(value: string | null): Timezone | null {
  return value ? normalizeTimezone(value) : null
}

function parsePresetAnchor(value: string | null): PresetAnchor | null {
  return value === 'now' || value === 'latest' ? value : null
}

type RouteTimeSnapshot =
  { type: 'all' } | { type: 'bounded'; start: number; end: number }

/** Parse explicit All or a bounded `start`/`end` pair from the route. */
function parseTimeQuery(query: RouteQuery): RouteTimeSnapshot | null {
  if (query.time === 'all') return { type: 'all' }
  const start = Number(query.start)
  const end = Number(query.end)
  if (
    !query.start ||
    !query.end ||
    !isDateTimestamp(start) ||
    !isDateTimestamp(end) ||
    start >= end
  ) {
    return null
  }
  return { type: 'bounded', start, end }
}

function sameRouteTime(
  left: RouteTimeSnapshot | null,
  right: RouteTimeSnapshot | null
): boolean {
  if (left?.type !== right?.type) return false
  if (!left || !right || left.type === 'all' || right.type === 'all') {
    return left?.type === right?.type
  }
  return left.start === right.start && left.end === right.end
}

/**
 * Read/write localStorage; hold reactive selection + tz.
 *
 * The active window is also mirrored to the URL so a link shared alongside the
 * DuckDB snapshot reopens the same range. Precedence on load is URL > localStorage
 * > default. The URL is only written when the user changes the window (not on
 * load), so users who never touch the picker keep their live localStorage preset.
 */
function createTimeContext(): TimeContext {
  const savedSelection = localStorage.getItem('time-selection')
  const savedTz = localStorage.getItem('time-tz')
  const restoredTz = parseTimezone(savedTz)
  if (savedTz && !restoredTz) localStorage.removeItem('time-tz')
  else if (restoredTz && restoredTz !== savedTz) {
    localStorage.setItem('time-tz', restoredTz)
  }

  const savedAnchor = localStorage.getItem('time-preset-anchor')
  const restoredAnchor = parsePresetAnchor(savedAnchor)
  if (savedAnchor && !restoredAnchor) {
    localStorage.removeItem('time-preset-anchor')
  }

  const persistedSelection = loadTimeSelection(savedSelection)
  const urlTime = parseTimeQuery(readRoute().query)
  const initialSelection: TimeSelection =
    urlTime?.type === 'all'
      ? { type: 'all' }
      : urlTime?.type === 'bounded'
        ? { type: 'custom', start: urlTime.start, end: urlTime.end }
        : persistedSelection

  let selection = $state<TimeSelection>(initialSelection)
  let tz = $state<Timezone>(restoredTz ?? 'local')
  let presetAnchor = $state<PresetAnchor>(restoredAnchor ?? 'now')
  let latestDataMs = $state<number | null>(null)
  let lastPresetDurationMs = $state<PresetDurationMs>(
    initialSelection.type === 'preset'
      ? initialSelection.durationMs
      : persistedSelection.type === 'preset'
        ? persistedSelection.durationMs
        : 3_600_000
  )
  let autoAnchorEligible = restoredAnchor === null
  let explicitLiveAnchor = false

  // The absolute window currently frozen in the URL. Presets stay live in
  // memory while the URL holds this fixed start/end snapshot, so the two
  // legitimately disagree. The router subscription compares against this, not
  // the live selection, to tell external changes from our own writes.
  let urlWindowSnapshot: RouteTimeSnapshot | null = urlTime

  function syncUrl() {
    const range = selectionToQueryRangeMs(selection, Date.now(), {
      presetAnchor,
      latestDataMs,
    })
    urlWindowSnapshot =
      range.startTime === null || range.endTime === null
        ? { type: 'all' }
        : { type: 'bounded', start: range.startTime, end: range.endTime }
    navigateCurrentRoute(
      withQueryPatch(readRoute().query, {
        time: selection.type === 'all' ? 'all' : null,
        start: range.startTime === null ? null : String(range.startTime),
        end: range.endTime === null ? null : String(range.endTime),
      }),
      'replace'
    )
  }

  function setSelection(next: TimeSelection) {
    const now = Date.now()
    selection = next
    if (next.type === 'preset') {
      lastPresetDurationMs = next.durationMs
    }
    localStorage.setItem('time-selection', JSON.stringify(selection))
    const range = selectionToQueryRangeMs(selection, now, {
      presetAnchor,
      latestDataMs,
    })
    if (
      (selection.type === 'custom' || selection.type === 'recent') &&
      range.startTime !== null &&
      range.endTime !== null
    ) {
      recordRecentTimeRange(range.startTime, range.endTime, now)
    }
    syncUrl()
  }

  function setPresetAnchor(anchor: PresetAnchor) {
    presetAnchor = anchor
    autoAnchorEligible = false
    explicitLiveAnchor = false
    localStorage.setItem('time-preset-anchor', anchor)
    if (selection.type === 'preset') {
      syncUrl()
    }
  }

  function snapToLiveWindow(): boolean {
    const prevPresetAnchor = presetAnchor
    presetAnchor = 'now'
    autoAnchorEligible = false
    explicitLiveAnchor = true
    if (localStorage.getItem('time-preset-anchor')) {
      localStorage.setItem('time-preset-anchor', 'now')
    }
    if (selection.type === 'custom' || selection.type === 'recent') {
      setSelection({ type: 'preset', durationMs: lastPresetDurationMs })
      return true
    }
    if (selection.type === 'preset') {
      syncUrl()
    }
    return prevPresetAnchor !== 'now'
  }

  function setLatestDataNs(latestNs: bigint | null) {
    const prevLatestDataMs = latestDataMs
    const prevPresetAnchor = presetAnchor
    const candidateMs =
      latestNs === null || latestNs < 0n
        ? null
        : Number((latestNs + 999_999n) / 1_000_000n)
    const nextMs = isDateTimestamp(candidateMs) ? candidateMs : null
    if (latestDataMs !== nextMs) {
      latestDataMs = nextMs
    }
    if (nextMs === null) {
      if (
        !explicitLiveAnchor &&
        !parsePresetAnchor(localStorage.getItem('time-preset-anchor'))
      ) {
        presetAnchor = 'now'
        autoAnchorEligible = true
      }
    } else if (
      autoAnchorEligible &&
      !explicitLiveAnchor &&
      !parsePresetAnchor(localStorage.getItem('time-preset-anchor')) &&
      selection.type === 'preset' &&
      latestNs !== null &&
      latestNs <
        BigInt(Math.max(0, Date.now() - selection.durationMs)) * 1_000_000n
    ) {
      presetAnchor = 'latest'
      autoAnchorEligible = false
    }
    if (
      urlWindowSnapshot !== null &&
      selection.type === 'preset' &&
      (presetAnchor !== prevPresetAnchor ||
        (presetAnchor === 'latest' && latestDataMs !== prevLatestDataMs))
    ) {
      syncUrl()
    }
  }

  function resetSessionLatestData() {
    const prevLatestDataMs = latestDataMs
    const prevPresetAnchor = presetAnchor
    latestDataMs = null
    explicitLiveAnchor = false
    if (!parsePresetAnchor(localStorage.getItem('time-preset-anchor'))) {
      presetAnchor = 'now'
      autoAnchorEligible = true
    }
    if (
      urlWindowSnapshot !== null &&
      selection.type === 'preset' &&
      (presetAnchor !== prevPresetAnchor ||
        (presetAnchor === 'latest' && latestDataMs !== prevLatestDataMs))
    ) {
      syncUrl()
    }
  }

  function setTz(newTz: Timezone) {
    tz = newTz
    localStorage.setItem('time-tz', newTz)
  }

  // Reading links explicitly adopt their bounds, including a reading that
  // happens to equal the picker's snapshot. Do not persist a new preference.
  function adoptUrlWindow(query: RouteQuery) {
    const fromUrl = parseTimeQuery(query)
    if (!fromUrl) return
    urlWindowSnapshot = fromUrl
    selection =
      fromUrl.type === 'all'
        ? { type: 'all' }
        : { type: 'custom', start: fromUrl.start, end: fromUrl.end }
  }

  // Ordinary navigation carries the picker snapshot without freezing a live
  // preset. Changed URL bounds still select the explicit destination window.
  $effect(() => {
    const unsubscribe = subscribeToRoute(() => {
      const route = readRoute()
      const fromUrl = parseTimeQuery(route.query)
      if (!fromUrl) return
      if (sameRouteTime(fromUrl, urlWindowSnapshot)) return
      adoptUrlWindow(route.query)
    })
    return unsubscribe
  })

  const timeContext: TimeContext = {
    get selection() {
      return selection
    },
    get tz() {
      return tz
    },
    get presetAnchor() {
      return presetAnchor
    },
    get latestDataMs() {
      return latestDataMs
    },
    get lastPresetDurationMs() {
      return lastPresetDurationMs
    },
    setSelection,
    setPresetAnchor,
    snapToLiveWindow,
    setLatestDataNs,
    resetSessionLatestData,
    adoptUrlWindow,
    setTz,
  }

  setTimeContext(timeContext)
  return timeContext
}

/** In-memory time context for read-only embedded views without storage or URL access. */
function createReadonlyTimeContext(initialTz: Timezone = 'local'): TimeContext {
  const selection: TimeSelection = { type: 'all' }
  let tz = $state<Timezone>(initialTz)

  const timeContext: TimeContext = {
    get selection() {
      return selection
    },
    get tz() {
      return tz
    },
    presetAnchor: 'now',
    latestDataMs: null,
    lastPresetDurationMs: 3_600_000,
    setSelection() {},
    setPresetAnchor() {},
    snapToLiveWindow() {
      return false
    },
    setLatestDataNs() {},
    resetSessionLatestData() {},
    adoptUrlWindow() {},
    setTz(newTz: Timezone) {
      tz = newTz
    },
  }

  setTimeContext(timeContext)
  return timeContext
}

function getTimeContextOptional(): TimeContext | undefined {
  try {
    return getTimeContext()
  } catch {
    return undefined
  }
}

export {
  createReadonlyTimeContext,
  createTimeContext,
  getTimeContext,
  getTimeContextOptional,
}
export type { TimeContext, TimeSelection }
