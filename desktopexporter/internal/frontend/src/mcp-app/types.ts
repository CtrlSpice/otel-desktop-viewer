import type {
  HomeOverview,
  ServiceConnection,
  ServiceSummary,
} from '@/services/discovery/discovery-types'
import type {
  LogsOverview,
  MetricsOverview,
  TracesOverview,
} from '@/types/api-types'

export type PresentationMode = 'stack' | 'tabs'

export type Tone = 'neutral' | 'positive' | 'warning' | 'danger' | 'accent'

export type BlockKind =
  | 'trace_waterfall'
  | 'metric_chart'
  | 'overview_bubble'
  | 'service_map'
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

export type OverviewBubbleSignal = 'home' | 'traces' | 'logs' | 'metrics'

export type OverviewBubbleBlockData =
  | {
      signal: 'home'
      serviceName?: string
      bucketCount: number
      overview: HomeOverview
    }
  | {
      signal: 'traces'
      serviceName?: string
      bucketCount: number
      overview: TracesOverview
    }
  | {
      signal: 'logs'
      serviceName?: string
      bucketCount: number
      overview: LogsOverview
    }
  | {
      signal: 'metrics'
      serviceName?: string
      bucketCount: number
      overview: MetricsOverview
    }

export type ServiceMapOrientation = 'lr' | 'tb'

export interface ServiceMapOverlay {
  focusService?: string
  orientation?: ServiceMapOrientation
}

export interface ServiceMapBlockData {
  services: ServiceSummary[]
  connections: ServiceConnection[]
  totalServices: number
  truncated?: boolean
  scopedService?: string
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

export type EvalStepInspectResult = {
  runId?: string
  stepId: string
  encoding: FrameEncoding
  stepFrame?: string
  stepHandleId?: string
}

type ResolvedBlockBase = {
  id: string
  title?: string
  note?: string
  tone?: Tone
  notice?: string
  summary: string
}

export type NonOkBlockStatus = 'empty' | 'truncated' | 'error'

export type NonOkResolvedBlock = ResolvedBlockBase & {
  kind: BlockKind
  status: NonOkBlockStatus
}

export type OkResolvedBlock =
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'trace_waterfall'
      traceWaterfall: TraceWaterfallBlockData
      overlay?: TraceWaterfallOverlay
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'metric_chart'
      metricChart: MetricChartBlockData
      overlay?: MetricChartOverlay
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'overview_bubble'
      overviewBubble: OverviewBubbleBlockData
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'service_map'
      serviceMap: ServiceMapBlockData
      overlay?: ServiceMapOverlay
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_pareto'
      evalPareto: EvalParetoBlockData
      overlay?: EvalParetoOverlay
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_run_tree'
      evalRunTree: EvalRunTreeBlockData
      overlay?: EvalRunTreeOverlay
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_step_chart'
      evalStepChart: EvalStepChartBlockData
      overlay?: EvalStepChartOverlay
    })

export type ResolvedBlock = OkResolvedBlock | NonOkResolvedBlock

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

export function isEvalStepInspectResult(
  value: unknown
): value is EvalStepInspectResult {
  if (typeof value !== 'object' || value === null) return false
  if (!('stepId' in value) || !('encoding' in value)) return false
  if (typeof value.stepId !== 'string') return false
  if ('runId' in value && !isOptionalString(value.runId)) return false
  if (!isFrameEncoding(value.encoding)) return false
  if ('stepFrame' in value && !isOptionalString(value.stepFrame)) return false
  if ('stepHandleId' in value && !isOptionalString(value.stepHandleId)) {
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

const DECIMAL_NS_RE = /^\d+$/

function isDecimalNsString(value: unknown): value is string {
  return isString(value) && DECIMAL_NS_RE.test(value)
}

function isNullableDecimalNsString(value: unknown): value is string | null {
  return value === null || isDecimalNsString(value)
}

function isOptionalBoolean(value: unknown): value is boolean | undefined {
  return value === undefined || typeof value === 'boolean'
}

function isOptionalFiniteNumber(value: unknown): value is number | undefined {
  return (
    value === undefined || (typeof value === 'number' && Number.isFinite(value))
  )
}

function isBlockStatus(value: unknown): value is BlockStatus {
  return (
    value === 'ok' ||
    value === 'empty' ||
    value === 'truncated' ||
    value === 'error'
  )
}

function isOptionalTone(value: unknown): value is Tone | undefined {
  return (
    value === undefined ||
    value === 'neutral' ||
    value === 'positive' ||
    value === 'warning' ||
    value === 'danger' ||
    value === 'accent'
  )
}

function isMetricChartViewMode(value: unknown): value is MetricChartViewMode {
  return (
    value === 'values' ||
    value === 'rate' ||
    value === 'heatmap' ||
    value === 'histogram'
  )
}

function isServiceMapOrientation(
  value: unknown
): value is ServiceMapOrientation {
  return value === 'lr' || value === 'tb'
}

function isEvalParetoYMetric(value: unknown): value is EvalParetoYMetric {
  return value === 'passPowK' || value === 'passAt1' || value === 'passAtK'
}

function isEvalParetoXMetric(value: unknown): value is EvalParetoXMetric {
  return value === 'cost' || value === 'tokens' || value === 'duration'
}

function isEvalParetoXScaleMode(value: unknown): value is EvalParetoXScaleMode {
  return value === 'linear' || value === 'log'
}

function isEvalRunTreeOutcome(value: unknown): value is EvalRunTreeOutcome {
  return (
    value === 'regressed' ||
    value === 'improved' ||
    value === 'all_failed' ||
    value === 'all_passed'
  )
}

function isEvalStepChartOverlayMetric(
  value: unknown
): value is EvalStepChartOverlayMetric {
  return value === 'tokens' || value === 'cost'
}

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function isFiniteInteger(value: unknown): value is number {
  return typeof value === 'number' && Number.isInteger(value)
}

function isNonArrayObject(value: unknown): value is object {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

type WireOverlay<T> = T | null | undefined

type WireResolvedBlock =
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'trace_waterfall'
      traceWaterfall: TraceWaterfallBlockData
      overlay?: WireOverlay<TraceWaterfallOverlay>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'metric_chart'
      metricChart: MetricChartBlockData
      overlay?: WireOverlay<MetricChartOverlay>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'overview_bubble'
      overviewBubble: OverviewBubbleBlockData
      overlay?: WireOverlay<object>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'service_map'
      serviceMap: ServiceMapBlockData
      overlay?: WireOverlay<ServiceMapOverlay>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_pareto'
      evalPareto: EvalParetoBlockData
      overlay?: WireOverlay<EvalParetoOverlay>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_run_tree'
      evalRunTree: EvalRunTreeBlockData
      overlay?: WireOverlay<EvalRunTreeOverlay>
    })
  | (ResolvedBlockBase & {
      status: 'ok'
      kind: 'eval_step_chart'
      evalStepChart: EvalStepChartBlockData
      overlay?: WireOverlay<EvalStepChartOverlay>
    })
  | (ResolvedBlockBase & {
      kind: BlockKind
      status: NonOkBlockStatus
      overlay?: WireOverlay<object>
    })

export type WireResolvedIllustration = {
  version: number
  title: string
  mode: PresentationMode
  blocks: WireResolvedBlock[]
}

function isValidTraceWaterfallOverlay(
  value: unknown
): value is WireOverlay<TraceWaterfallOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if ('focusSpanId' in value && !isOptionalString(value.focusSpanId)) {
    return false
  }
  if (
    'highlightSpanIds' in value &&
    !isOptionalStringArray(value.highlightSpanIds)
  ) {
    return false
  }
  if ('fields' in value && !isOptionalStringArray(value.fields)) return false
  return true
}

function isValidMetricChartOverlay(
  value: unknown
): value is WireOverlay<MetricChartOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if (
    'view' in value &&
    value.view !== undefined &&
    !isMetricChartViewMode(value.view)
  ) {
    return false
  }
  return true
}

function isValidServiceMapOverlay(
  value: unknown
): value is WireOverlay<ServiceMapOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if ('focusService' in value && !isOptionalString(value.focusService)) {
    return false
  }
  if (
    'orientation' in value &&
    value.orientation !== undefined &&
    !isServiceMapOrientation(value.orientation)
  ) {
    return false
  }
  return true
}

function isValidEvalParetoOverlay(
  value: unknown
): value is WireOverlay<EvalParetoOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if (
    'yMetric' in value &&
    value.yMetric !== undefined &&
    !isEvalParetoYMetric(value.yMetric)
  ) {
    return false
  }
  if (
    'xMetric' in value &&
    value.xMetric !== undefined &&
    !isEvalParetoXMetric(value.xMetric)
  ) {
    return false
  }
  if (
    'xScaleMode' in value &&
    value.xScaleMode !== undefined &&
    !isEvalParetoXScaleMode(value.xScaleMode)
  ) {
    return false
  }
  if (
    'highlightRunIds' in value &&
    !isOptionalStringArray(value.highlightRunIds)
  ) {
    return false
  }
  if ('baseRunId' in value && !isOptionalString(value.baseRunId)) return false
  return true
}

function isValidEvalRunTreeOverlay(
  value: unknown
): value is WireOverlay<EvalRunTreeOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if ('failedOnly' in value && !isOptionalBoolean(value.failedOnly)) {
    return false
  }
  if (
    'outcomes' in value &&
    value.outcomes !== undefined &&
    (!Array.isArray(value.outcomes) ||
      !value.outcomes.every(isEvalRunTreeOutcome))
  ) {
    return false
  }
  if ('focusCaseId' in value && !isOptionalString(value.focusCaseId)) {
    return false
  }
  return true
}

function isValidEvalStepChartOverlay(
  value: unknown
): value is WireOverlay<EvalStepChartOverlay> {
  if (value === undefined || value === null) return true
  if (!isNonArrayObject(value)) return false
  if (
    'metric' in value &&
    value.metric !== undefined &&
    !isEvalStepChartOverlayMetric(value.metric)
  ) {
    return false
  }
  if (
    'activeStepIndex' in value &&
    value.activeStepIndex !== undefined &&
    !isFiniteInteger(value.activeStepIndex)
  ) {
    return false
  }
  return true
}

function isValidMetricChartData(value: unknown): value is MetricChartBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('metricRef' in value) ||
    typeof value.metricRef !== 'string' ||
    !('name' in value) ||
    typeof value.name !== 'string' ||
    !('metricType' in value) ||
    typeof value.metricType !== 'string' ||
    !('encoding' in value) ||
    !isFrameEncoding(value.encoding)
  ) {
    return false
  }
  if ('description' in value && !isOptionalString(value.description)) {
    return false
  }
  if ('unit' in value && !isOptionalString(value.unit)) return false
  if (
    'aggregationTemporality' in value &&
    !isOptionalString(value.aggregationTemporality)
  ) {
    return false
  }
  if ('isMonotonic' in value && !isOptionalBoolean(value.isMonotonic)) {
    return false
  }
  if ('serviceName' in value && !isOptionalString(value.serviceName)) {
    return false
  }
  if ('seriesCount' in value && !isOptionalFiniteNumber(value.seriesCount)) {
    return false
  }
  if (
    'visibleSeriesCount' in value &&
    !isOptionalFiniteNumber(value.visibleSeriesCount)
  ) {
    return false
  }
  if (
    'datapointCount' in value &&
    !isOptionalFiniteNumber(value.datapointCount)
  ) {
    return false
  }
  if ('metricFrame' in value && !isOptionalString(value.metricFrame)) {
    return false
  }
  if ('aggregateFrame' in value && !isOptionalString(value.aggregateFrame)) {
    return false
  }
  if (
    'aggregateSummaryFrame' in value &&
    !isOptionalString(value.aggregateSummaryFrame)
  ) {
    return false
  }
  if ('metricHandleId' in value && !isOptionalString(value.metricHandleId)) {
    return false
  }
  if (
    'aggregateHandleId' in value &&
    !isOptionalString(value.aggregateHandleId)
  ) {
    return false
  }
  if (
    'aggregateSummaryHandleId' in value &&
    !isOptionalString(value.aggregateSummaryHandleId)
  ) {
    return false
  }
  return true
}

function isValidTraceWaterfallData(
  value: unknown
): value is TraceWaterfallBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('traceId' in value) ||
    typeof value.traceId !== 'string' ||
    !('encoding' in value) ||
    !isFrameEncoding(value.encoding)
  ) {
    return false
  }
  if ('spanCount' in value && !isOptionalFiniteNumber(value.spanCount)) {
    return false
  }
  if ('logCount' in value && !isOptionalFiniteNumber(value.logCount)) {
    return false
  }
  if ('durationNs' in value && !isOptionalString(value.durationNs)) {
    return false
  }
  if ('traceFrame' in value && !isOptionalString(value.traceFrame)) {
    return false
  }
  if ('logsFrame' in value && !isOptionalString(value.logsFrame)) return false
  if ('traceHandleId' in value && !isOptionalString(value.traceHandleId)) {
    return false
  }
  if ('logsHandleId' in value && !isOptionalString(value.logsHandleId)) {
    return false
  }
  return true
}

function isOverviewEnvelope(value: unknown): value is { buckets: unknown[] } {
  if (typeof value !== 'object' || value === null) return false
  if (!('buckets' in value) || !Array.isArray(value.buckets)) return false
  if ('startTime' in value && !isNullableDecimalNsString(value.startTime)) {
    return false
  }
  if ('endTime' in value && !isNullableDecimalNsString(value.endTime)) {
    return false
  }
  if (
    'bucketWidthNs' in value &&
    !isNullableDecimalNsString(value.bucketWidthNs)
  ) {
    return false
  }
  return true
}

type OverviewBucketBase = {
  bucketStart: string
  serviceIdentity: string
  serviceName: string
  serviceNamespace: string
}

function isOverviewBucketBase(value: unknown): value is OverviewBucketBase {
  if (typeof value !== 'object' || value === null) return false
  return (
    'bucketStart' in value &&
    isDecimalNsString(value.bucketStart) &&
    'serviceIdentity' in value &&
    isString(value.serviceIdentity) &&
    'serviceName' in value &&
    isString(value.serviceName) &&
    'serviceNamespace' in value &&
    isString(value.serviceNamespace)
  )
}

function isLogSeverityCategory(
  value: unknown
): value is LogsOverview['buckets'][number]['severityCategory'] {
  return (
    value === 'FATAL' ||
    value === 'ERROR' ||
    value === 'WARN' ||
    value === 'INFO' ||
    value === 'DEBUG' ||
    value === 'TRACE'
  )
}

function isHomeOverviewBucket(
  value: unknown
): value is HomeOverview['buckets'][number] {
  if (!isOverviewBucketBase(value)) return false
  return (
    'traceCount' in value &&
    typeof value.traceCount === 'number' &&
    'metricDatapointCount' in value &&
    typeof value.metricDatapointCount === 'number' &&
    'logCount' in value &&
    typeof value.logCount === 'number' &&
    'totalCount' in value &&
    typeof value.totalCount === 'number' &&
    'errorSpanCount' in value &&
    typeof value.errorSpanCount === 'number' &&
    'errorLogCount' in value &&
    typeof value.errorLogCount === 'number' &&
    'errorCount' in value &&
    typeof value.errorCount === 'number'
  )
}

function isTracesOverviewBucket(
  value: unknown
): value is TracesOverview['buckets'][number] {
  if (!isOverviewBucketBase(value)) return false
  return (
    'traceCount' in value &&
    typeof value.traceCount === 'number' &&
    'errorCount' in value &&
    typeof value.errorCount === 'number' &&
    'medianDurationNs' in value &&
    isNullableDecimalNsString(value.medianDurationNs) &&
    'maxDurationNs' in value &&
    isNullableDecimalNsString(value.maxDurationNs)
  )
}

function isLogsOverviewBucket(
  value: unknown
): value is LogsOverview['buckets'][number] {
  if (!isOverviewBucketBase(value)) return false
  return (
    'severityCategory' in value &&
    isLogSeverityCategory(value.severityCategory) &&
    'logCount' in value &&
    typeof value.logCount === 'number' &&
    'errorCount' in value &&
    typeof value.errorCount === 'number'
  )
}

function isMetricsOverviewBucket(
  value: unknown
): value is MetricsOverview['buckets'][number] {
  if (!isOverviewBucketBase(value)) return false
  return (
    'metricCount' in value &&
    typeof value.metricCount === 'number' &&
    'datapointCount' in value &&
    typeof value.datapointCount === 'number'
  )
}

function isValidOverviewBubbleData(
  value: unknown
): value is OverviewBubbleBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('signal' in value) ||
    !('bucketCount' in value) ||
    !('overview' in value) ||
    typeof value.bucketCount !== 'number'
  ) {
    return false
  }
  if ('serviceName' in value && !isOptionalString(value.serviceName)) {
    return false
  }
  if (!isOverviewEnvelope(value.overview)) return false
  if (value.signal === 'home') {
    return value.overview.buckets.every(isHomeOverviewBucket)
  }
  if (value.signal === 'traces') {
    if (
      ('yMinNs' in value.overview &&
        !isNullableDecimalNsString(value.overview.yMinNs)) ||
      ('yMaxNs' in value.overview &&
        !isNullableDecimalNsString(value.overview.yMaxNs))
    ) {
      return false
    }
    return value.overview.buckets.every(isTracesOverviewBucket)
  }
  if (value.signal === 'logs') {
    return value.overview.buckets.every(isLogsOverviewBucket)
  }
  if (value.signal === 'metrics') {
    return value.overview.buckets.every(isMetricsOverviewBucket)
  }
  return false
}

function isServiceSummaryNode(value: unknown): value is ServiceSummary {
  if (typeof value !== 'object' || value === null) return false
  return (
    'serviceName' in value &&
    isString(value.serviceName) &&
    'serviceNamespace' in value &&
    isString(value.serviceNamespace) &&
    'traceCount' in value &&
    typeof value.traceCount === 'number' &&
    'spanCount' in value &&
    typeof value.spanCount === 'number' &&
    'errorSpanCount' in value &&
    typeof value.errorSpanCount === 'number' &&
    'logCount' in value &&
    typeof value.logCount === 'number' &&
    'errorLogCount' in value &&
    typeof value.errorLogCount === 'number' &&
    'metricCount' in value &&
    typeof value.metricCount === 'number' &&
    'dataPointCount' in value &&
    typeof value.dataPointCount === 'number'
  )
}

function isServiceConnectionEdge(value: unknown): value is ServiceConnection {
  if (typeof value !== 'object' || value === null) return false
  return (
    'source' in value &&
    isServiceSummaryNode(value.source) &&
    'target' in value &&
    isServiceSummaryNode(value.target) &&
    'spanCount' in value &&
    typeof value.spanCount === 'number' &&
    'traceCount' in value &&
    typeof value.traceCount === 'number' &&
    'errorSpanCount' in value &&
    typeof value.errorSpanCount === 'number'
  )
}

function isValidServiceMapData(value: unknown): value is ServiceMapBlockData {
  if (typeof value !== 'object' || value === null) return false
  if (
    !('services' in value) ||
    !Array.isArray(value.services) ||
    !value.services.every(isServiceSummaryNode)
  ) {
    return false
  }
  if (
    !('connections' in value) ||
    !Array.isArray(value.connections) ||
    !value.connections.every(isServiceConnectionEdge)
  ) {
    return false
  }
  if (!('totalServices' in value) || typeof value.totalServices !== 'number') {
    return false
  }
  if ('truncated' in value && !isOptionalBoolean(value.truncated)) {
    return false
  }
  if ('scopedService' in value && !isOptionalString(value.scopedService)) {
    return false
  }
  return true
}

function isBlockKind(value: unknown): value is BlockKind {
  return (
    value === 'trace_waterfall' ||
    value === 'metric_chart' ||
    value === 'overview_bubble' ||
    value === 'service_map' ||
    value === 'eval_pareto' ||
    value === 'eval_run_tree' ||
    value === 'eval_step_chart'
  )
}

function isWireResolvedBlock(value: unknown): value is WireResolvedBlock {
  if (!isNonArrayObject(value)) return false
  if (
    !('id' in value) ||
    !('kind' in value) ||
    !('status' in value) ||
    !('summary' in value)
  ) {
    return false
  }
  if (
    !isString(value.id) ||
    !isBlockKind(value.kind) ||
    !isBlockStatus(value.status) ||
    !isString(value.summary)
  ) {
    return false
  }
  if ('title' in value && !isOptionalString(value.title)) return false
  if ('note' in value && !isOptionalString(value.note)) return false
  if ('notice' in value && !isOptionalString(value.notice)) return false
  if ('tone' in value && !isOptionalTone(value.tone)) return false
  if ('overlay' in value) {
    switch (value.kind) {
      case 'trace_waterfall':
        if (!isValidTraceWaterfallOverlay(value.overlay)) return false
        break
      case 'metric_chart':
        if (!isValidMetricChartOverlay(value.overlay)) return false
        break
      case 'overview_bubble':
        if (
          value.overlay !== undefined &&
          value.overlay !== null &&
          !isNonArrayObject(value.overlay)
        ) {
          return false
        }
        break
      case 'service_map':
        if (!isValidServiceMapOverlay(value.overlay)) return false
        break
      case 'eval_pareto':
        if (!isValidEvalParetoOverlay(value.overlay)) return false
        break
      case 'eval_run_tree':
        if (!isValidEvalRunTreeOverlay(value.overlay)) return false
        break
      case 'eval_step_chart':
        if (!isValidEvalStepChartOverlay(value.overlay)) return false
        break
    }
  }
  if (value.status !== 'ok') return true

  switch (value.kind) {
    case 'trace_waterfall':
      return (
        'traceWaterfall' in value &&
        isValidTraceWaterfallData(value.traceWaterfall)
      )
    case 'metric_chart':
      return 'metricChart' in value && isValidMetricChartData(value.metricChart)
    case 'overview_bubble':
      return (
        'overviewBubble' in value &&
        isValidOverviewBubbleData(value.overviewBubble)
      )
    case 'service_map':
      return 'serviceMap' in value && isValidServiceMapData(value.serviceMap)
    case 'eval_pareto':
      return 'evalPareto' in value && isValidEvalParetoData(value.evalPareto)
    case 'eval_run_tree':
      return 'evalRunTree' in value && isValidEvalRunTreeData(value.evalRunTree)
    case 'eval_step_chart':
      return (
        'evalStepChart' in value &&
        isValidEvalStepChartData(value.evalStepChart)
      )
  }
}

export function isWireResolvedIllustration(
  value: unknown
): value is WireResolvedIllustration {
  if (!isNonArrayObject(value)) return false
  if (
    !('version' in value) ||
    !('title' in value) ||
    !('mode' in value) ||
    !('blocks' in value)
  ) {
    return false
  }
  return (
    isFiniteNumber(value.version) &&
    isString(value.title) &&
    (value.mode === 'stack' || value.mode === 'tabs') &&
    Array.isArray(value.blocks) &&
    value.blocks.every(isWireResolvedBlock)
  )
}

function normalizeBlockBase(wire: ResolvedBlockBase): ResolvedBlockBase {
  const base: ResolvedBlockBase = { id: wire.id, summary: wire.summary }
  if (wire.title !== undefined) base.title = wire.title
  if (wire.note !== undefined) base.note = wire.note
  if (wire.notice !== undefined) base.notice = wire.notice
  if (wire.tone !== undefined) base.tone = wire.tone
  return base
}

function normalizeResolvedBlock(wire: WireResolvedBlock): ResolvedBlock {
  const base = normalizeBlockBase(wire)
  if (wire.status !== 'ok') {
    return { ...base, kind: wire.kind, status: wire.status }
  }
  switch (wire.kind) {
    case 'trace_waterfall':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'trace_waterfall',
            traceWaterfall: wire.traceWaterfall,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'trace_waterfall',
            traceWaterfall: wire.traceWaterfall,
          }
    case 'metric_chart':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'metric_chart',
            metricChart: wire.metricChart,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'metric_chart',
            metricChart: wire.metricChart,
          }
    case 'overview_bubble':
      return {
        ...base,
        status: 'ok',
        kind: 'overview_bubble',
        overviewBubble: wire.overviewBubble,
      }
    case 'service_map':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'service_map',
            serviceMap: wire.serviceMap,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'service_map',
            serviceMap: wire.serviceMap,
          }
    case 'eval_pareto':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'eval_pareto',
            evalPareto: wire.evalPareto,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'eval_pareto',
            evalPareto: wire.evalPareto,
          }
    case 'eval_run_tree':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'eval_run_tree',
            evalRunTree: wire.evalRunTree,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'eval_run_tree',
            evalRunTree: wire.evalRunTree,
          }
    case 'eval_step_chart':
      return wire.overlay
        ? {
            ...base,
            status: 'ok',
            kind: 'eval_step_chart',
            evalStepChart: wire.evalStepChart,
            overlay: wire.overlay,
          }
        : {
            ...base,
            status: 'ok',
            kind: 'eval_step_chart',
            evalStepChart: wire.evalStepChart,
          }
  }
}

export function normalizeResolvedIllustration(
  wire: WireResolvedIllustration
): ResolvedIllustration {
  return {
    version: wire.version,
    title: wire.title,
    mode: wire.mode,
    blocks: wire.blocks.map(normalizeResolvedBlock),
  }
}

export function isResolvedIllustration(
  value: unknown
): value is ResolvedIllustration {
  return isWireResolvedIllustration(value)
}
