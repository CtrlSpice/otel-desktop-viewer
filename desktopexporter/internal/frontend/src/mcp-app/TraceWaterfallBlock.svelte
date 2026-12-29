<script lang="ts">
  import WaterfallView from '@/features/traces/Waterfall/WaterfallView.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import { getTraceBounds } from '@/features/traces/Waterfall/waterfall-layout'
  import type { TimelineRecord } from '@/features/traces/Waterfall/timeline-markers'
  import { createRead } from '@/services/reads'
  import type {
    SpanData,
    TraceLogSummary,
    TraceWaterfallData,
    WaterfallSpanNode,
  } from '@/types/api-types'
  import {
    decodeSpanBase64,
    decodeTraceLogsBase64,
    decodeTraceWaterfallBase64,
  } from './decode-arrow'
  import McpSpanDetail from './McpSpanDetail.svelte'
  import type {
    SpanInspectResult,
    TraceWaterfallBlockData,
    TraceWaterfallOverlay,
  } from './types'

  type Props = {
    data: TraceWaterfallBlockData
    overlay?: TraceWaterfallOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onInspectSpan?: (
      traceId: string,
      spanId: string
    ) => Promise<SpanInspectResult | null>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onFetchArrowFrame,
    onInspectSpan,
    onToggleAttachContext,
  }: Props = $props()

  let waterfall = $state<TraceWaterfallData | null>(null)
  let logs = $state<TraceLogSummary[]>([])
  let decodeError = $state('')
  let loadingFrames = $state(false)

  let selectedSpanId = $state<string | null>(null)
  let focusedSpanId = $state<string | null>(null)
  let selectedEventIndex = $state<number | null>(null)
  let selectedLogRef = $state<string | null>(null)
  let visibleRowCount = $state<number | null>(null)

  const spanRead = createRead<SpanData | null>()

  const highlightedSpanIds = $derived(
    overlay?.highlightSpanIds && overlay.highlightSpanIds.length > 0
      ? new Set(overlay.highlightSpanIds)
      : undefined
  )

  const requestedFields = $derived(overlay?.fields ?? [])

  const effectiveRowCount = $derived(
    Math.max(1, visibleRowCount ?? waterfall?.spans.length ?? 1)
  )

  const canvasHeightPx = $derived(
    waterfall
      ? Math.min(468, effectiveRowCount * 40 + (focusedSpanId ? 124 : 92))
      : 132
  )

  const traceStartTime = $derived(
    waterfall ? getTraceBounds(waterfall.spans).start : 0n
  )

  const availableSpanIds = $derived(
    waterfall
      ? new Set(waterfall.spans.map(node => node.spanData.spanId))
      : new Set<string>()
  )

  const selectedSpanNode = $derived.by((): WaterfallSpanNode | null => {
    if (!selectedSpanId || !waterfall) return null
    for (const node of waterfall.spans) {
      if (node.spanData.spanId === selectedSpanId) return node
    }
    return null
  })

  const displayedSpan = $derived(
    spanRead.data?.spanId === selectedSpanId ? spanRead.data : null
  )

  const selectedSpanLogs = $derived(
    selectedSpanId ? logs.filter(log => log.spanId === selectedSpanId) : []
  )

  const selectedContextKey = $derived(
    selectedSpanNode
      ? `span:${selectedSpanNode.spanData.traceId}:${selectedSpanNode.spanData.spanId}`
      : ''
  )

  $effect(() => {
    const current = data
    const initialFocus = overlay?.focusSpanId ?? null
    focusedSpanId = initialFocus
    selectedSpanId = null
    selectedEventIndex = null
    selectedLogRef = null
    visibleRowCount = null
    spanRead.clear()
    decodeError = ''

    let cancelled = false

    async function load() {
      loadingFrames = true
      try {
        let traceBase64 = current.traceFrame ?? ''
        if (
          !traceBase64 &&
          current.encoding === 'arrow-handle' &&
          current.traceHandleId &&
          onFetchArrowFrame
        ) {
          traceBase64 = await onFetchArrowFrame(current.traceHandleId)
        }
        if (cancelled) return
        if (!traceBase64) {
          waterfall = null
          logs = []
          decodeError = 'Trace Arrow frame is unavailable.'
          return
        }
        waterfall = decodeTraceWaterfallBase64(traceBase64)

        let logsBase64 = current.logsFrame ?? ''
        if (
          !logsBase64 &&
          current.encoding === 'arrow-handle' &&
          current.logsHandleId &&
          onFetchArrowFrame
        ) {
          logsBase64 = await onFetchArrowFrame(current.logsHandleId)
        }
        if (cancelled) return
        logs = logsBase64 ? decodeTraceLogsBase64(logsBase64) : []
      } catch (err) {
        if (!cancelled) {
          waterfall = null
          logs = []
          decodeError = err instanceof Error ? err.message : String(err)
        }
      } finally {
        if (!cancelled) loadingFrames = false
      }
    }

    void load()
    return () => {
      cancelled = true
    }
  })

  function clearSelection() {
    selectedSpanId = null
    selectedEventIndex = null
    selectedLogRef = null
    spanRead.clear()
  }

  function loadSpanDetail(traceId: string, spanId: string) {
    if (!onInspectSpan) return
    void spanRead.load(async signal => {
      const result = await onInspectSpan(traceId, spanId)
      signal.throwIfAborted()
      if (!result) return null
      let frameBase64 = result.spanFrame ?? ''
      if (
        !frameBase64 &&
        result.encoding === 'arrow-handle' &&
        result.spanHandleId &&
        onFetchArrowFrame
      ) {
        frameBase64 = await onFetchArrowFrame(result.spanHandleId)
        signal.throwIfAborted()
      }
      return frameBase64 ? decodeSpanBase64(frameBase64) : null
    })
  }

  function handleSelectSpan(spanId: string, focus?: string | null) {
    if (!waterfall || !availableSpanIds.has(spanId)) return
    if (focus === undefined && selectedSpanId === spanId) {
      clearSelection()
      return
    }
    selectedSpanId = spanId
    selectedEventIndex = null
    selectedLogRef = null
    if (focus !== undefined) {
      focusedSpanId = focus
    }
    loadSpanDetail(waterfall.traceId, spanId)
  }

  function handleSelectTimelineRecord(spanId: string, record: TimelineRecord) {
    if (!waterfall || !availableSpanIds.has(spanId)) return
    const nextEventIndex = record.kind === 'event' ? record.eventIndex : null
    const nextLogRef = record.kind === 'log' ? record.log.logRef : null
    if (selectedSpanId !== spanId) {
      selectedSpanId = spanId
      loadSpanDetail(waterfall.traceId, spanId)
    }
    selectedEventIndex = nextEventIndex
    selectedLogRef = nextLogRef
  }
</script>

<div class="mcp-waterfall-block">
  {#if loadingFrames}
    <p class="mcp-waterfall-block__state">Loading trace waterfall…</p>
  {:else if decodeError}
    <ErrorNotice surface="bare" message={decodeError} />
  {:else if waterfall}
    <div class="mcp-waterfall-block__canvas" style:height="{canvasHeightPx}px">
      <WaterfallView
        bare
        traceId={waterfall.traceId}
        title={stackTitle}
        spans={waterfall.spans}
        {logs}
        {selectedSpanId}
        {focusedSpanId}
        {highlightedSpanIds}
        showHeader={true}
        showColumnPicker={false}
        persistLayout={false}
        onVisibleRowCountChange={count => {
          visibleRowCount = count
        }}
        onSelectSpan={handleSelectSpan}
        onSelectTimelineRecord={handleSelectTimelineRecord}
      />
    </div>
    {#if selectedSpanNode}
      <McpSpanDetail
        spanNode={selectedSpanNode}
        span={displayedSpan}
        logs={selectedSpanLogs}
        {traceStartTime}
        {availableSpanIds}
        {requestedFields}
        {selectedEventIndex}
        {selectedLogRef}
        loading={spanRead.pending}
        error={spanRead.error ?? ''}
        requestKey={spanRead.requestKey}
        {canAttachContext}
        {attachedKeys}
        isAttached={attachedKeys.has(selectedContextKey)}
        onSelectSpan={spanId => handleSelectSpan(spanId)}
        onToggleAttach={onToggleAttachContext}
        onClose={clearSelection}
      />
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-waterfall-block {
    @apply flex flex-col bg-transparent;
  }

  .mcp-waterfall-block__canvas {
    min-height: 0;
  }

  .mcp-waterfall-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }
</style>
