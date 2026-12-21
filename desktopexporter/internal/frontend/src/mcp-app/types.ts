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
    ServiceMapOverlay &
    EvalParetoOverlay &
    EvalRunTreeOverlay &
    EvalStepChartOverlay
  traceWaterfall?: TraceWaterfallBlockData
  metricChart?: MetricChartBlockData
  overviewBubble?: OverviewBubbleBlockData
  serviceMap?: ServiceMapBlockData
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

function isOptionalFiniteInteger(value: unknown): value is number | undefined {
  return (
    value === undefined ||
    (typeof value === 'number' && Number.isInteger(value))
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

function isValidBlockOverlay(
  kind: BlockKind,
  value: unknown
): value is ResolvedBlock['overlay'] {
  if (value === undefined) return true
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false
  }
  switch (kind) {
    case 'trace_waterfall':
      if ('focusSpanId' in value && !isOptionalString(value.focusSpanId)) {
        return false
      }
      if (
        'highlightSpanIds' in value &&
        !isOptionalStringArray(value.highlightSpanIds)
      ) {
        return false
      }
      if ('fields' in value && !isOptionalStringArray(value.fields)) {
        return false
      }
      return true
    case 'metric_chart':
      if (
        'view' in value &&
        value.view !== undefined &&
        !isMetricChartViewMode(value.view)
      ) {
        return false
      }
      return true
    case 'overview_bubble':
      return true
    case 'service_map':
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
    case 'eval_pareto':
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
      if ('baseRunId' in value && !isOptionalString(value.baseRunId)) {
        return false
      }
      return true
    case 'eval_run_tree':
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
    case 'eval_step_chart':
      if (
        'metric' in value &&
        value.metric !== undefined &&
        !isEvalStepChartOverlayMetric(value.metric)
      ) {
        return false
      }
      if (
        'activeStepIndex' in value &&
        !isOptionalFiniteInteger(value.activeStepIndex)
      ) {
        return false
      }
      return true
  }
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
    !isBlockStatus(value.status) ||
    typeof value.summary !== 'string'
  ) {
    return false
  }
  if ('title' in value && !isOptionalString(value.title)) return false
  if ('note' in value && !isOptionalString(value.note)) return false
  if ('notice' in value && !isOptionalString(value.notice)) return false
  if ('tone' in value && !isOptionalTone(value.tone)) return false
  if (
    value.kind !== 'trace_waterfall' &&
    value.kind !== 'metric_chart' &&
    value.kind !== 'overview_bubble' &&
    value.kind !== 'service_map' &&
    value.kind !== 'eval_pareto' &&
    value.kind !== 'eval_run_tree' &&
    value.kind !== 'eval_step_chart'
  ) {
    return false
  }
  if ('overlay' in value && !isValidBlockOverlay(value.kind, value.overlay)) {
    return false
  }
  if (value.kind === 'metric_chart' && value.status === 'ok') {
    if (
      !('metricChart' in value) ||
      !isValidMetricChartData(value.metricChart)
    ) {
      return false
    }
  }
  if (value.kind === 'trace_waterfall' && value.status === 'ok') {
    if (
      !('traceWaterfall' in value) ||
      !isValidTraceWaterfallData(value.traceWaterfall)
    ) {
      return false
    }
  }
  if (value.kind === 'overview_bubble' && value.status === 'ok') {
    if (
      !('overviewBubble' in value) ||
      !isValidOverviewBubbleData(value.overviewBubble)
    ) {
      return false
    }
  }
  if (value.kind === 'service_map' && value.status === 'ok') {
    if (!('serviceMap' in value) || !isValidServiceMapData(value.serviceMap)) {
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
