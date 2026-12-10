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

export type EvalTelemetryCheckResult = {
  readonly spanTiming: SpanTiming | null
  readonly traceSummary: TraceSummary | null
  readonly traceMissing: boolean
  readonly spanMissing: boolean
  readonly logCount: number
  readonly firstLogRef: string | null
}

const MAX_CACHE_ENTRIES = 500

type InFlightEntry = {
  readonly promise: Promise<EvalTelemetryCheckResult>
  readonly controller: AbortController
}

const completedCache = new Map<string, EvalTelemetryCheckResult>()
const inFlightCache = new Map<string, InFlightEntry>()

export function evalTelemetryCacheKey(
  traceID: string,
  spanID: string | null
): string {
  const normalizedTrace = traceID.trim()
  const normalizedSpan = spanID?.trim() || ''
  return `${normalizedTrace}\0${normalizedSpan}`
}

export function buildCorrelatedLogsQuery(
  traceID: string,
  spanID: string | null
): string {
  const normalizedTrace = traceID.trim()
  const normalizedSpan = spanID?.trim() || null
  return normalizedSpan
    ? `traceID = ${JSON.stringify(normalizedTrace)} AND spanID = ${JSON.stringify(normalizedSpan)}`
    : `traceID = ${JSON.stringify(normalizedTrace)}`
}

export function correlatedLogsHref(
  traceID: string,
  spanID: string | null,
  firstLogRef: string | null
): string {
  const currentQuery = readRoute().query
  const stripped = withoutParams(currentQuery, [
    'q',
    ...SIGNAL_ITEM_QUERY_PARAMS,
    ...EVAL_ITEM_QUERY_PARAMS,
  ])
  const nextQuery = withQueryPatch(stripped, {
    q: buildCorrelatedLogsQuery(traceID, spanID),
  })
  return firstLogRef
    ? itemHref('logs', firstLogRef, undefined, nextQuery)
    : signalHref('logs', nextQuery)
}

export function clearEvalTelemetryCache(): void {
  completedCache.clear()
  for (const entry of inFlightCache.values()) {
    entry.controller.abort()
  }
  inFlightCache.clear()
}

function setBoundedCache(key: string, result: EvalTelemetryCheckResult): void {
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

function awaitWithSignal<T>(
  promise: Promise<T>,
  signal: AbortSignal
): Promise<T> {
  if (signal.aborted) {
    return Promise.reject(abortError())
  }
  return new Promise<T>((resolve, reject) => {
    const onAbort = () => {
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
  traceID: string,
  spanID: string | null,
  signal: AbortSignal
): Promise<{
  readonly spanTiming: SpanTiming | null
  readonly traceSummary: TraceSummary | null
  readonly traceMissing: boolean
  readonly spanMissing: boolean
}> {
  if (spanID) {
    const spans = await telemetryAPI.getSpanTimings(
      [{ traceID, spanID }],
      signal
    )
    signal.throwIfAborted()
    const matched =
      spans.find(s => s.traceID === traceID && s.spanID === spanID) ??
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
    const traceSummary = await telemetryAPI.getTraceSummary(traceID, signal)
    signal.throwIfAborted()
    return {
      spanTiming: null,
      traceSummary,
      traceMissing: traceSummary === null,
      spanMissing: traceSummary !== null,
    }
  }

  const traceSummary = await telemetryAPI.getTraceSummary(traceID, signal)
  signal.throwIfAborted()
  return {
    spanTiming: null,
    traceSummary,
    traceMissing: traceSummary === null,
    spanMissing: false,
  }
}

async function lookupCorrelatedLogs(
  traceID: string,
  spanID: string | null,
  signal: AbortSignal
): Promise<{
  readonly logCount: number
  readonly firstLogRef: string | null
}> {
  try {
    if (spanID) {
      const logs = await telemetryAPI.getSpanLogs(traceID, spanID, signal)
      if (!Array.isArray(logs) || logs.length === 0) {
        return { logCount: 0, firstLogRef: null }
      }
      return {
        logCount: logs.length,
        firstLogRef: logs[0]?.logRef ?? null,
      }
    }
    const logs = await telemetryAPI.getTraceLogSummaries(traceID, signal)
    if (!Array.isArray(logs) || logs.length === 0) {
      return { logCount: 0, firstLogRef: null }
    }
    return {
      logCount: logs.length,
      firstLogRef: logs[0]?.logRef ?? null,
    }
  } catch {
    return { logCount: 0, firstLogRef: null }
  }
}

async function fetchTelemetryInfo(
  traceID: string,
  spanID: string | null,
  signal: AbortSignal
): Promise<EvalTelemetryCheckResult> {
  const [traceResult, logResult] = await Promise.all([
    lookupTraceAndSpan(traceID, spanID, signal),
    lookupCorrelatedLogs(traceID, spanID, signal),
  ])
  signal.throwIfAborted()
  return {
    ...traceResult,
    ...logResult,
  }
}

export async function resolveEvalTelemetryInfo(
  traceID: string,
  spanID: string | null,
  signal: AbortSignal
): Promise<EvalTelemetryCheckResult> {
  const normalizedTrace = traceID.trim()
  const normalizedSpan = spanID?.trim() || null
  const key = evalTelemetryCacheKey(normalizedTrace, normalizedSpan)

  const cached = completedCache.get(key)
  if (cached !== undefined) {
    setBoundedCache(key, cached)
    return cached
  }

  let entry = inFlightCache.get(key)
  if (!entry) {
    const controller = new AbortController()
    const promise = fetchTelemetryInfo(
      normalizedTrace,
      normalizedSpan,
      controller.signal
    ).then(
      result => {
        if (inFlightCache.get(key) === entry) {
          inFlightCache.delete(key)
        }
        setBoundedCache(key, result)
        return result
      },
      err => {
        if (inFlightCache.get(key) === entry) {
          inFlightCache.delete(key)
        }
        throw err
      }
    )
    entry = { promise, controller }
    inFlightCache.set(key, entry)
  }

  return awaitWithSignal(entry.promise, signal)
}
