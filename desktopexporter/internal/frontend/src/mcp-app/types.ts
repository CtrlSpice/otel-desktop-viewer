export type PresentationMode = 'stack' | 'tabs'

export type Tone = 'neutral' | 'positive' | 'warning' | 'danger' | 'accent'

export type BlockKind = 'trace_waterfall'

export type BlockStatus = 'ok' | 'empty' | 'truncated' | 'error'

export type FrameEncoding = 'arrow-ipc-base64' | 'arrow-handle'

export interface TraceWaterfallOverlay {
  focusSpanId?: string
  highlightSpanIds?: string[]
  fields?: string[]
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
  overlay?: TraceWaterfallOverlay
  traceWaterfall?: TraceWaterfallBlockData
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

export function isResolvedIllustration(
  value: unknown
): value is ResolvedIllustration {
  if (typeof value !== 'object' || value === null) return false
  if (!('version' in value) || !('title' in value) || !('blocks' in value)) {
    return false
  }
  const version = value.version
  const title = value.title
  const blocks = value.blocks
  return (
    typeof version === 'number' &&
    typeof title === 'string' &&
    Array.isArray(blocks)
  )
}
