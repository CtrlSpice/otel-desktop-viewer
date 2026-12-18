import { tableFromIPC } from 'apache-arrow'
import { ArrowFrame } from '@/services/arrow/arrow-data'
import { traceData, traceWaterfallData } from '@/services/arrow/arrow-traces'
import { traceLogSummary } from '@/services/arrow/arrow-summaries'
import { rowViews } from '@/services/arrow/arrow-values'
import type {
  SpanData,
  TraceLogSummary,
  TraceWaterfallData,
} from '@/types/api-types'

export function decodeBase64ToBytes(encoded: string): Uint8Array {
  const binary = atob(encoded)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    out[i] = binary.charCodeAt(i)
  }
  return out
}

export function decodeTraceWaterfallBase64(
  encoded: string
): TraceWaterfallData {
  const bytes = decodeBase64ToBytes(encoded)
  const table = tableFromIPC(bytes)
  return traceWaterfallData(new ArrowFrame(table))
}

export function decodeTraceLogsBase64(encoded: string): TraceLogSummary[] {
  const bytes = decodeBase64ToBytes(encoded)
  const table = tableFromIPC(bytes)
  return rowViews(new ArrowFrame(table), traceLogSummary)
}

export function decodeSpanBase64(encoded: string): SpanData | null {
  const bytes = decodeBase64ToBytes(encoded)
  const table = tableFromIPC(bytes)
  const frame = new ArrowFrame(table)
  return frame.length ? (traceData(frame).spans[0]?.spanData ?? null) : null
}
