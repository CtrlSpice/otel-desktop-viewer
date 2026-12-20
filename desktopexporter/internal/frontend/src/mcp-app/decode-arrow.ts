import { tableFromIPC } from 'apache-arrow'
import { ArrowFrame } from '@/services/arrow/arrow-data'
import { traceData, traceWaterfallData } from '@/services/arrow/arrow-traces'
import { traceLogSummary } from '@/services/arrow/arrow-summaries'
import { metricAggregateView, metricView } from '@/services/arrow/arrow-metrics'
import {
  evalCaseDetail,
  evalRunSummaries,
  evalRunView,
  evalStepDetail,
} from '@/services/arrow/arrow-evals'
import { rowViews } from '@/services/arrow/arrow-values'
import type {
  MetricAggregateViewData,
  MetricViewData,
  SpanData,
  TraceLogSummary,
  TraceWaterfallData,
} from '@/types/api-types'
import type {
  EvalCaseDetail,
  EvalRunDetail,
  EvalRunSummary,
  EvalStepDetail,
} from '@/types/eval-types'

export function decodeBase64ToBytes(encoded: string): Uint8Array {
  const binary = atob(encoded)
  const out = new Uint8Array(binary.length)
  for (let i = 0; i < binary.length; i++) {
    out[i] = binary.charCodeAt(i)
  }
  return out
}

function frameFromBase64(encoded: string): ArrowFrame {
  const bytes = decodeBase64ToBytes(encoded)
  const table = tableFromIPC(bytes)
  return new ArrowFrame(table)
}

export function decodeTraceWaterfallBase64(
  encoded: string
): TraceWaterfallData {
  return traceWaterfallData(frameFromBase64(encoded))
}

export function decodeTraceLogsBase64(encoded: string): TraceLogSummary[] {
  return rowViews(frameFromBase64(encoded), traceLogSummary)
}

export function decodeSpanBase64(encoded: string): SpanData | null {
  const frame = frameFromBase64(encoded)
  return frame.length ? (traceData(frame).spans[0]?.spanData ?? null) : null
}

export function decodeMetricViewBase64(encoded: string): MetricViewData {
  return metricView(frameFromBase64(encoded))
}

export function decodeMetricAggregateBase64(
  encoded: string
): MetricAggregateViewData {
  return metricAggregateView(frameFromBase64(encoded))
}

export function decodeEvalRunSummariesBase64(
  encoded: string
): EvalRunSummary[] {
  return evalRunSummaries(frameFromBase64(encoded))
}

export function decodeEvalRunViewBase64(encoded: string): EvalRunDetail {
  return evalRunView(frameFromBase64(encoded))
}

export function decodeEvalCaseDetailBase64(encoded: string): EvalCaseDetail {
  return evalCaseDetail(frameFromBase64(encoded))
}

export function decodeEvalStepDetailBase64(encoded: string): EvalStepDetail {
  return evalStepDetail(frameFromBase64(encoded))
}
