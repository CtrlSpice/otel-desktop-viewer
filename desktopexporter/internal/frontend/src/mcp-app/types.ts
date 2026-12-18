export type PresentationMode = 'stack' | 'tabs'

export type Tone = 'neutral' | 'positive' | 'warning' | 'danger' | 'accent'

export type BlockKind = 'trace_waterfall' | 'metric_chart'

export type BlockStatus = 'ok' | 'empty' | 'truncated' | 'error'

export type FrameEncoding = 'arrow-ipc-base64' | 'arrow-handle'

export interface TraceWaterfallOverlay {
  focusSpanId?: string
  highlightSpanIds?: string[]
  fields?: string[]
}

export type MetricChartViewMode = 'values' | 'rate' | 'heatmap' | 'histogram'

export type MetricChartOverlay = {
  view?: MetricChartViewMode
}

export type MetricChartBlockData = {
  metricRef: string
  name: string
  description?: string
  unit?: string
  metricType: string
  aggregationTemporality?: string
  isMonotonic?: boolean
  serviceName?: string
  seriesCount: number
  visibleSeriesCount: number
  datapointCount: number
  encoding: FrameEncoding
  metricFrame?: string
  aggregateFrame?: string
  aggregateSummaryFrame?: string
  metricHandleId?: string
  aggregateHandleId?: string
  aggregateSummaryHandleId?: string
}

export interface TraceWaterfallBlockData {
  traceId: string
  spanCount: number
  logCount: number
  durationNs?: string
  encoding: FrameEncoding
  traceFrame?: string
  logsFrame?: string
  traceHandleId?: string
  logsHandleId?: string
}

export interface ResolvedBlock {
  id: string
  kind: BlockKind
  title?: string
  note?: string
  tone?: Tone
  status: BlockStatus
  notice?: string
  summary: string
  overlay?: TraceWaterfallOverlay & MetricChartOverlay
  traceWaterfall?: TraceWaterfallBlockData
  metricChart?: MetricChartBlockData
}

export interface ResolvedIllustration {
  version: number
  title: string
  mode: PresentationMode
  blocks: ResolvedBlock[]
}

export interface AttachedContextItem {
  key: string
  label: string
  text: string
}

export interface SpanInspectResult {
  traceId: string
  spanId: string
  encoding: FrameEncoding
  spanFrame?: string
  spanHandleId?: string
}

export function isSpanInspectResult(
  value: unknown
): value is SpanInspectResult {
  if (typeof value !== 'object' || value === null) return false
  if (!('traceId' in value) || !('spanId' in value) || !('encoding' in value)) {
    return false
  }
  if (typeof value.traceId !== 'string' || typeof value.spanId !== 'string') {
    return false
  }
  if (
    value.encoding !== 'arrow-ipc-base64' &&
    value.encoding !== 'arrow-handle'
  ) {
    return false
  }
  if (
    'spanFrame' in value &&
    value.spanFrame !== undefined &&
    typeof value.spanFrame !== 'string'
  ) {
    return false
  }
  if (
    'spanHandleId' in value &&
    value.spanHandleId !== undefined &&
    typeof value.spanHandleId !== 'string'
  ) {
    return false
  }
  return true
}

export function isArrowFrameResponse(
  value: unknown
): value is { frame: string } {
  return (
    typeof value === 'object' &&
    value !== null &&
    'frame' in value &&
    typeof value.frame === 'string'
  )
}

function isFrameEncoding(value: unknown): value is FrameEncoding {
  return value === 'arrow-ipc-base64' || value === 'arrow-handle'
}

function isResolvedBlock(value: unknown): value is ResolvedBlock {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('id' in value) ||
    !('kind' in value) ||
    !('status' in value) ||
    !('summary' in value)
  ) {
    return false
  }
  if (
    typeof value.id !== 'string' ||
    typeof value.status !== 'string' ||
    typeof value.summary !== 'string'
  ) {
    return false
  }
  if (value.kind !== 'trace_waterfall' && value.kind !== 'metric_chart') {
    return false
  }
  if (value.kind === 'metric_chart' && value.status === 'ok') {
    if (
      !('metricChart' in value) ||
      typeof value.metricChart !== 'object' ||
      value.metricChart === null
    ) {
      return false
    }
    const mc = value.metricChart
    if (
      !('metricRef' in mc) ||
      typeof mc.metricRef !== 'string' ||
      !('name' in mc) ||
      typeof mc.name !== 'string' ||
      !('metricType' in mc) ||
      typeof mc.metricType !== 'string' ||
      !('encoding' in mc) ||
      !isFrameEncoding(mc.encoding)
    ) {
      return false
    }
  }
  if (value.kind === 'trace_waterfall' && value.status === 'ok') {
    if (
      !('traceWaterfall' in value) ||
      typeof value.traceWaterfall !== 'object' ||
      value.traceWaterfall === null
    ) {
      return false
    }
    const wf = value.traceWaterfall
    if (
      !('traceId' in wf) ||
      typeof wf.traceId !== 'string' ||
      !('encoding' in wf) ||
      !isFrameEncoding(wf.encoding)
    ) {
      return false
    }
  }
  return true
}

export function isResolvedIllustration(
  value: unknown
): value is ResolvedIllustration {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('version' in value) ||
    !('title' in value) ||
    !('mode' in value) ||
    !('blocks' in value)
  ) {
    return false
  }
  const version = value.version
  const title = value.title
  const mode = value.mode
  const blocks = value.blocks
  return (
    typeof version === 'number' &&
    typeof title === 'string' &&
    (mode === 'stack' || mode === 'tabs') &&
    Array.isArray(blocks) &&
    blocks.every(isResolvedBlock)
  )
}
