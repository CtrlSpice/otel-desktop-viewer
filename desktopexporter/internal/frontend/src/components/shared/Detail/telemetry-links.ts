import { telemetryAPI } from '@/services/telemetry-service'
import {
  EVAL_ITEM_QUERY_PARAMS,
  SIGNAL_ITEM_QUERY_PARAMS,
  itemHref,
  readRoute,
  signalHref,
  withQueryPatch,
  withoutParams,
} from '@/route'
import type { SpanTiming, TraceSummary } from '@/types/api-types'

export type TelemetryCheckResult = {
  readonly spanTiming: SpanTiming | null
  readonly traceSummary: TraceSummary | null
  readonly traceMissing: boolean
  readonly spanMissing: boolean
  readonly logCount: number
  readonly firstLogRef: string | null
}

type CachedEntry = TelemetryCheckResult & {
  readonly logsResolved: boolean
}

const MAX_CACHE_ENTRIES = 500

type InFlightEntry = {
  readonly promise: Promise<CachedEntry>
  readonly controller: AbortController
  readonly flightKey: string
  waiters: number
}

const completedCache = new Map<string, CachedEntry>()
const inFlightCache = new Map<string, InFlightEntry>()

export function telemetryCacheKey(
  traceId: string,
  spanId: string | null
): string {
  const normalizedTrace = traceId.trim().toLowerCase()
  const normalizedSpan = spanId?.trim() || ''
  return `${normalizedTrace}\0${normalizedSpan}`
}

export function buildCorrelatedLogsQuery(
  traceId: string,
  spanId: string | null
): string {
  const normalizedTrace = traceId.trim()
  const normalizedSpan = spanId?.trim() || null
  return normalizedSpan
    ? `traceId = ${JSON.stringify(normalizedTrace)} AND spanId = ${JSON.stringify(normalizedSpan)}`
    : `traceId = ${JSON.stringify(normalizedTrace)}`
}

export function correlatedLogsHref(
  traceId: string,
  spanId: string | null,
  firstLogRef: string | null
): string {
  const currentQuery = readRoute().query
  const stripped = withoutParams(currentQuery, [
    'q',
    ...SIGNAL_ITEM_QUERY_PARAMS,
    ...EVAL_ITEM_QUERY_PARAMS,
  ])
  const nextQuery = withQueryPatch(stripped, {
    q: buildCorrelatedLogsQuery(traceId, spanId),
  })
  return firstLogRef
    ? itemHref('logs', firstLogRef, undefined, nextQuery)
    : signalHref('logs', nextQuery)
}

export function clearTelemetryCache(): void {
  completedCache.clear()
  for (const entry of inFlightCache.values()) {
    entry.controller.abort()
  }
  inFlightCache.clear()
}

function setBoundedCache(key: string, result: CachedEntry): void {
  const existing = completedCache.get(key)
  if (existing?.logsResolved && !result.logsResolved) {
    return
  }
  if (completedCache.has(key)) {
    completedCache.delete(key)
  } else if (completedCache.size >= MAX_CACHE_ENTRIES) {
    const oldest = completedCache.keys().next().value
    if (oldest !== undefined) completedCache.delete(oldest)
  }
  completedCache.set(key, result)
}

function abortError(): DOMException {
  return new DOMException('Aborted', 'AbortError')
}

function releaseInFlightWaiter(entry: InFlightEntry): void {
  entry.waiters = Math.max(0, entry.waiters - 1)
  if (entry.waiters === 0) {
    if (inFlightCache.get(entry.flightKey) === entry) {
      inFlightCache.delete(entry.flightKey)
    }
    entry.controller.abort()
  }
}

function awaitWithSignal<T>(
  promise: Promise<T>,
  signal: AbortSignal,
  onAbortWaiter: () => void
): Promise<T> {
  if (signal.aborted) {
    onAbortWaiter()
    return Promise.reject(abortError())
  }
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => {
      onAbortWaiter()
      reject(abortError())
    }
    signal.addEventListener('abort', onAbort, { once: true })
    promise.then(
      value => {
        signal.removeEventListener('abort', onAbort)
        resolve(value)
      },
      err => {
        signal.removeEventListener('abort', onAbort)
        reject(err)
      }
    )
  })
}

async function lookupTraceAndSpan(
  traceId: string,
  spanId: string | null,
  signal: AbortSignal
): Promise<{
  readonly spanTiming: SpanTiming | null
  readonly traceSummary: TraceSummary | null
  readonly traceMissing: boolean
  readonly spanMissing: boolean
}> {
  if (spanId) {
    const spans = await telemetryAPI.getSpanTimings(
      [{ traceId, spanId }],
      signal
    )
    signal.throwIfAborted()
    const matched =
      spans.find(s => s.traceId === traceId && s.spanId === spanId) ??
      spans[0] ??
      null
    if (matched) {
      return {
        spanTiming: matched,
        traceSummary: null,
        traceMissing: false,
        spanMissing: false,
      }
    }
    const traceSummary = await telemetryAPI.getTraceSummary(traceId, signal)
    signal.throwIfAborted()
    return {
      spanTiming: null,
      traceSummary,
      traceMissing: traceSummary === null,
      spanMissing: traceSummary !== null,
    }
  }

  const traceSummary = await telemetryAPI.getTraceSummary(traceId, signal)
  signal.throwIfAborted()
  return {
    spanTiming: null,
    traceSummary,
    traceMissing: traceSummary === null,
    spanMissing: false,
  }
}

async function lookupCorrelatedLogs(
  traceId: string,
  spanId: string | null,
  signal: AbortSignal
): Promise<{
  readonly logCount: number
  readonly firstLogRef: string | null
  readonly ok: boolean
}> {
  try {
    if (spanId) {
      const logs = await telemetryAPI.getSpanLogs(traceId, spanId, signal)
      signal.throwIfAborted()
      if (!Array.isArray(logs) || logs.length === 0) {
        return { logCount: 0, firstLogRef: null, ok: true }
      }
      return {
        logCount: logs.length,
        firstLogRef: logs[0]?.logRef ?? null,
        ok: true,
      }
    }
    const logs = await telemetryAPI.getTraceLogSummaries(traceId, signal)
    signal.throwIfAborted()
    if (!Array.isArray(logs) || logs.length === 0) {
      return { logCount: 0, firstLogRef: null, ok: true }
    }
    return {
      logCount: logs.length,
      firstLogRef: logs[0]?.logRef ?? null,
      ok: true,
    }
  } catch (err) {
    if (
      signal.aborted ||
      (err instanceof DOMException && err.name === 'AbortError')
    ) {
      throw err
    }
    return { logCount: 0, firstLogRef: null, ok: false }
  }
}

async function fetchTelemetryInfo(
  traceId: string,
  spanId: string | null,
  includeLogs: boolean,
  cachedTraceOnly: CachedEntry | undefined,
  signal: AbortSignal
): Promise<CachedEntry> {
  const tracePromise = cachedTraceOnly
    ? Promise.resolve({
        spanTiming: cachedTraceOnly.spanTiming,
        traceSummary: cachedTraceOnly.traceSummary,
        traceMissing: cachedTraceOnly.traceMissing,
        spanMissing: cachedTraceOnly.spanMissing,
      })
    : lookupTraceAndSpan(traceId, spanId, signal)
  const logsPromise = includeLogs
    ? lookupCorrelatedLogs(traceId, spanId, signal)
    : Promise.resolve({ logCount: 0, firstLogRef: null, ok: false })
  const [traceResult, logResult] = await Promise.all([
    tracePromise,
    logsPromise,
  ])
  signal.throwIfAborted()
  return {
    ...traceResult,
    logCount: logResult.logCount,
    firstLogRef: logResult.firstLogRef,
    logsResolved: includeLogs && logResult.ok,
  }
}

export async function resolveTelemetryInfo(
  traceId: string,
  spanId: string | null,
  signal: AbortSignal,
  includeLogs = true
): Promise<TelemetryCheckResult> {
  if (signal.aborted) {
    throw abortError()
  }
  const normalizedTrace = traceId.trim()
  const normalizedSpan = spanId?.trim() || null
  const key = telemetryCacheKey(normalizedTrace, normalizedSpan)

  const cached = completedCache.get(key)
  if (cached !== undefined && (!includeLogs || cached.logsResolved)) {
    setBoundedCache(key, cached)
    return cached
  }

  const flightKey = `${key}\0${includeLogs ? '1' : '0'}`
  let entry =
    inFlightCache.get(flightKey) ??
    (!includeLogs ? inFlightCache.get(`${key}\x001`) : undefined)
  if (!entry) {
    const controller = new AbortController()
    let created: InFlightEntry | undefined
    const promise = fetchTelemetryInfo(
      normalizedTrace,
      normalizedSpan,
      includeLogs,
      cached,
      controller.signal
    ).then(
      result => {
        if (created && inFlightCache.get(flightKey) === created) {
          inFlightCache.delete(flightKey)
        }
        setBoundedCache(key, result)
        return result
      },
      err => {
        if (created && inFlightCache.get(flightKey) === created) {
          inFlightCache.delete(flightKey)
        }
        throw err
      }
    )
    created = { promise, controller, flightKey, waiters: 0 }
    entry = created
    inFlightCache.set(flightKey, entry)
  }

  const activeEntry = entry
  activeEntry.waiters += 1
  let released = false
  const releaseOnce = () => {
    if (released) return
    released = true
    releaseInFlightWaiter(activeEntry)
  }
  return awaitWithSignal(activeEntry.promise, signal, releaseOnce).finally(
    () => {
      if (!released) {
        released = true
        activeEntry.waiters = Math.max(0, activeEntry.waiters - 1)
      }
    }
  )
}
