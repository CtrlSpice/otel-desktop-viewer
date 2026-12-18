export type PresentationMode = 'stack' | 'tabs'

export type Tone = 'neutral' | 'positive' | 'warning' | 'danger' | 'accent'

export type BlockKind =
  | 'trace_waterfall'
  | 'metric_chart'
  | 'eval_pareto'
  | 'eval_run_tree'
  | 'eval_step_chart'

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

export type EvalParetoYMetric = 'passPowK' | 'passAt1' | 'passAtK'

export type EvalParetoXMetric = 'cost' | 'tokens' | 'duration'

export type EvalParetoXScaleMode = 'linear' | 'log'

export type EvalParetoOverlay = {
  yMetric?: EvalParetoYMetric
  xMetric?: EvalParetoXMetric
  xScaleMode?: EvalParetoXScaleMode
  highlightRunIds?: string[]
  baseRunId?: string
}

export type EvalRunTreeOutcome =
  'regressed' | 'improved' | 'all_failed' | 'all_passed'

export type EvalRunTreeOverlay = {
  failedOnly?: boolean
  outcomes?: EvalRunTreeOutcome[]
  focusCaseId?: string
}

export type EvalStepChartOverlayMetric = 'tokens' | 'cost'

export type EvalStepChartOverlay = {
  metric?: EvalStepChartOverlayMetric
  activeStepIndex?: number
}

export type EvalParetoBlockData = {
  runCount: number
  datasets?: string[]
  runIds?: string[]
  encoding: FrameEncoding
  runsFrame?: string
  runsHandleId?: string
}

export type EvalRunFrameRef = {
  runId: string
  frame?: string
  handleId?: string
}

export type EvalRunTreeBlockData = {
  baseRunId: string
  compareRunIds?: string[]
  encoding: FrameEncoding
  runFrames: EvalRunFrameRef[]
}

export type EvalStepChartBlockData = {
  runIds: string[]
  caseId: string
  encoding: FrameEncoding
  caseFrame?: string
  caseHandleId?: string
}

export type EvalCaseInspectResult = {
  runIds: string[]
  caseId: string
  encoding: FrameEncoding
  caseFrame?: string
  caseHandleId?: string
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
  overlay?: TraceWaterfallOverlay &
    MetricChartOverlay &
    EvalParetoOverlay &
    EvalRunTreeOverlay &
    EvalStepChartOverlay
  traceWaterfall?: TraceWaterfallBlockData
  metricChart?: MetricChartBlockData
  evalPareto?: EvalParetoBlockData
  evalRunTree?: EvalRunTreeBlockData
  evalStepChart?: EvalStepChartBlockData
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

function isString(value: unknown): value is string {
  return typeof value === 'string'
}

function isOptionalString(value: unknown): value is string | undefined {
  return value === undefined || isString(value)
}

function isStringArray(value: unknown): value is string[] {
  return Array.isArray(value) && value.every(isString)
}

function isOptionalStringArray(value: unknown): value is string[] | undefined {
  return value === undefined || isStringArray(value)
}

function isEvalRunFrameRef(value: unknown): value is EvalRunFrameRef {
  if (typeof value !== 'object' || value === null) return false
  if (!('runId' in value) || typeof value.runId !== 'string') return false
  if ('frame' in value && !isOptionalString(value.frame)) return false
  if ('handleId' in value && !isOptionalString(value.handleId)) return false
  return true
}

export function isEvalCaseInspectResult(
  value: unknown
): value is EvalCaseInspectResult {
  if (typeof value !== 'object' || value === null) return false
  if (!('runIds' in value) || !('caseId' in value) || !('encoding' in value)) {
    return false
  }
  if (!isStringArray(value.runIds) || typeof value.caseId !== 'string') {
    return false
  }
  if (!isFrameEncoding(value.encoding)) return false
  if ('caseFrame' in value && !isOptionalString(value.caseFrame)) return false
  if ('caseHandleId' in value && !isOptionalString(value.caseHandleId)) {
    return false
  }
  return true
}

function isFrameEncoding(value: unknown): value is FrameEncoding {
  return value === 'arrow-ipc-base64' || value === 'arrow-handle'
}

function isValidEvalParetoData(value: unknown): value is EvalParetoBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('runCount' in value) ||
    typeof value.runCount !== 'number' ||
    !('encoding' in value) ||
    !isFrameEncoding(value.encoding)
  ) {
    return false
  }
  if ('datasets' in value && !isOptionalStringArray(value.datasets)) {
    return false
  }
  if ('runIds' in value && !isOptionalStringArray(value.runIds)) return false
  if ('runsFrame' in value && !isOptionalString(value.runsFrame)) return false
  if ('runsHandleId' in value && !isOptionalString(value.runsHandleId)) {
    return false
  }
  return true
}

function isValidEvalRunTreeData(value: unknown): value is EvalRunTreeBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('baseRunId' in value) ||
    typeof value.baseRunId !== 'string' ||
    !('encoding' in value) ||
    !isFrameEncoding(value.encoding) ||
    !('runFrames' in value) ||
    !Array.isArray(value.runFrames) ||
    !value.runFrames.every(isEvalRunFrameRef)
  ) {
    return false
  }
  if ('compareRunIds' in value && !isOptionalStringArray(value.compareRunIds)) {
    return false
  }
  return true
}

function isValidEvalStepChartData(
  value: unknown
): value is EvalStepChartBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('runIds' in value) ||
    !isStringArray(value.runIds) ||
    !('caseId' in value) ||
    typeof value.caseId !== 'string' ||
    !('encoding' in value) ||
    !isFrameEncoding(value.encoding)
  ) {
    return false
  }
  if ('caseFrame' in value && !isOptionalString(value.caseFrame)) return false
  if ('caseHandleId' in value && !isOptionalString(value.caseHandleId)) {
    return false
  }
  return true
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
  if (
    value.kind !== 'trace_waterfall' &&
    value.kind !== 'metric_chart' &&
    value.kind !== 'eval_pareto' &&
    value.kind !== 'eval_run_tree' &&
    value.kind !== 'eval_step_chart'
  ) {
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
  if (value.kind === 'eval_pareto' && value.status === 'ok') {
    if (!('evalPareto' in value) || !isValidEvalParetoData(value.evalPareto)) {
      return false
    }
  }
  if (value.kind === 'eval_run_tree' && value.status === 'ok') {
    if (
      !('evalRunTree' in value) ||
      !isValidEvalRunTreeData(value.evalRunTree)
    ) {
      return false
    }
  }
  if (value.kind === 'eval_step_chart' && value.status === 'ok') {
    if (
      !('evalStepChart' in value) ||
      !isValidEvalStepChartData(value.evalStepChart)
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
