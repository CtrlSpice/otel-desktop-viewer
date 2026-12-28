<script module lang="ts">
  import {
    compareByOptionalBigintField,
    compareByStringField,
    compareByTimestampField,
  } from '@/utils/compare'
  import { traceSummaryDurationNs } from '@/utils/time'
  import type { TraceSummary } from '@/types/api-types'

  export type TraceSummarySortColumn =
    | 'serviceName'
    | 'rootSpanName'
    | 'startTime'
    | 'duration'
    | 'spanCount'
    | 'errorCount'

  export type TraceSummarySortDirection = 'asc' | 'desc'

  /** Primary key by column + direction; tie-break on trace ID. */
  function compareTraceSummaries(
    a: TraceSummary,
    b: TraceSummary,
    col: TraceSummarySortColumn,
    dir: TraceSummarySortDirection
  ): number {
    const cmp =
      col === 'serviceName'
        ? compareByStringField(a, b, t => t.rootSpan?.serviceName)
        : col === 'rootSpanName'
          ? compareByStringField(a, b, t => t.rootSpan?.name)
          : col === 'startTime'
            ? compareByTimestampField(a, b, t => t.startTime)
            : col === 'duration'
              ? compareByOptionalBigintField(a, b, traceSummaryDurationNs)
              : col === 'spanCount'
                ? a.spanCount - b.spanCount
                : a.errorCount - b.errorCount

    return cmp !== 0
      ? dir === 'asc'
        ? cmp
        : -cmp
      : a.traceId.localeCompare(b.traceId)
  }

  function nsStringToFloatMs(value: string): number {
    return Number(BigInt(value)) / 1_000_000
  }

  function formatDurationTickMs(ms: number): string {
    if (!Number.isFinite(ms) || ms <= 0) return '0 ms'
    if (ms >= 60_000) return `${Number((ms / 60_000).toFixed(1))} m`
    if (ms >= 1_000) return `${Number((ms / 1_000).toFixed(2))} s`
    if (ms >= 1) return `${Number(ms.toFixed(1))} ms`
    const us = ms * 1_000
    if (us >= 1) return `${Number(us.toFixed(1))} μs`
    return `${Math.round(ms * 1_000_000)} ns`
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ChartScatterIcon } from '@hugeicons/core-free-icons'
  import { createRead, createReadMap } from '@/services/reads'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { confirmDeleteAll } from '@/utils/confirm-delete'
  import { formatDateTimeMs, formatDuration } from '@/utils/time'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import { overviewPreference } from '@/state/overview-preference.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import {
    getTimeContext,
    selectionToQueryRangeNs,
  } from '@/contexts/time-context.svelte'
  import { getRouteContext } from '@/contexts/route-context.svelte'
  import {
    navigateToItem,
    getSpanFromQuery,
    setSpanInQuery,
    setEventInQuery,
    setLogInQuery,
    parseEventIndex,
    SPAN_PARAM,
    FOCUS_PARAM,
    readRoute,
    EVENT_PARAM,
    LOG_PARAM,
  } from '@/route'
  import type {
    TraceWaterfallData,
    SpanData,
    TraceColumnPreview,
    TraceStats,
    TraceLogSummary,
    TracesOverview,
    TracesOverviewBucket,
  } from '@/types/api-types'
  import type {
    FieldDefinition,
    ParsedSearchRequest,
    QueryNode,
  } from '@/search/model'
  import type { TimelineRecord } from '@/features/traces/Waterfall/timeline-markers'
  import { createSignalListPage } from '@/contexts/signal-list-page.svelte'

  import IconButton from '@/components/shared/IconButton.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import OverviewSection from '@/components/shared/Layout/OverviewSection.svelte'
  import OverviewBubbleChart, {
    type OverviewLegendGroup,
  } from '@/components/shared/Charts/OverviewBubbleChart.svelte'
  import {
    nsStringToMs,
    type OverviewBubbleDatum,
  } from '@/components/shared/Charts/overview-bubble-layout'
  import DrawerSearchPanel from '@/components/shared/Drawer/DrawerSearchPanel.svelte'
  import DrawerSortControl from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import TelemetryListFilters from '@/components/shared/Search/TelemetryListFilters.svelte'
  import SignalDrawerFooter from '@/components/shared/Drawer/SignalDrawerFooter.svelte'
  import TraceCard from '@/features/traces/TraceCard.svelte'
  import DetailView from '@/features/traces/Detail/TraceDetailView.svelte'
  import WaterfallView from '@/features/traces/Waterfall/WaterfallView.svelte'
  import ExportButton from '@/components/shared/Detail/ExportButton.svelte'
  import type { WaterfallColumn } from '@/features/traces/Waterfall/waterfall-columns'
  import type { DetailFieldTarget } from '@/components/shared/Detail/reveal-detail-field'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import type { ImportFailure } from '@/types/import-types'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { createDebouncedDetailFetcher } from '@/components/shared/utils/debounced-detail-fetcher.svelte'
  import {
    columnID,
    loadColumns,
  } from '@/features/traces/Waterfall/waterfall-columns'

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()

  type TraceBubbleDatum = OverviewBubbleDatum & {
    bucket: TracesOverviewBucket
  }

  let timeContext = getTimeContext()
  const routeContext = getRouteContext()
  const readGroup = createPageReadGroup(() => page.handleRefresh())
  overviewPreference.syncFromStorage()
  const overviewOpen = $derived(overviewPreference.open)
  const overviewRead = createRead<TracesOverview>({
    group: readGroup,
    formatError: String,
  })
  let displayedOverview = $state.raw<TracesOverview | null>(null)
  let hiddenServiceIdentities = $state<ReadonlySet<string>>(new Set())
  let hoveredServiceIdentity = $state<string | null>(null)
  let lastOverviewRequest = $state<{
    startTime: string | null
    endTime: string | null
    query: QueryNode | null
  }>({ startTime: null, endTime: null, query: null })
  let activeOverviewQuery = $state(false)

  function loadOverview(
    startTime: string | null,
    endTime: string | null,
    queryTree: QueryNode | null
  ) {
    lastOverviewRequest = { startTime, endTime, query: queryTree }
    return overviewRead.load(
      signal =>
        telemetryAPI.getTracesOverview(
          {
            startTime,
            endTime,
            targetBuckets: 48,
            query: queryTree,
          },
          signal
        ),
      value => {
        displayedOverview = value
      }
    )
  }

  const statsRead = createRead<
    Awaited<ReturnType<typeof telemetryAPI.getStats>>
  >({ group: null })
  const traceRead = createRead<TraceWaterfallData>({
    formatError: error => {
      console.error('Failed to fetch trace detail:', error)
      return 'Could not load the selected trace.'
    },
  })
  const previews = createRead<TraceColumnPreview[]>({
    formatError: () => 'Could not load waterfall column previews.',
  })

  let baselineStats = $state<TraceStats | null>(null)
  let polledStats = $state<TraceStats | null>(null)
  let listStarted = false
  let actionError = $state<string | null>(null)
  let query = $state('')
  let submittedText = $state('')
  let fields = $state<FieldDefinition[]>([])
  let submittedRequest: ParsedSearchRequest | null = null
  let requestedQueryTree = $state<QueryNode | undefined>(undefined)
  let traceRefreshKey = $state(0)
  const page = createSignalListPage<TraceSummary, TraceSummarySortColumn>({
    signal: 'traces',
    preserveMissingSelection: true,
    getItemID: trace => trace.traceId,
    itemQueryFor: id => routeContext.traceSelections.get(id),
    initialSort: { column: 'startTime', direction: 'desc' },
    compare: compareTraceSummaries,
    fetchList: async signal => {
      const request = submittedRequest
      // A known route does not depend on the list. Search/refresh starts a new
      // activation immediately; list completion must not start it a second time.
      if (listStarted || request?.predicate)
        traceRefreshKey = untrack(() => traceRefreshKey) + 1
      requestedQueryTree = request?.predicate ?? undefined
      activeOverviewQuery = Boolean(request?.predicate)
      listStarted = true
      statsRead.clear()
      const stats = statsRead.load(signal => telemetryAPI.getStats(signal))
      const { startTime, endTime } = selectionToQueryRangeNs(
        timeContext.selection,
        Date.now(),
        {
          presetAnchor: timeContext.presetAnchor,
          latestDataMs: timeContext.latestDataMs,
        }
      )
      void loadOverview(
        startTime?.toString() ?? null,
        endTime?.toString() ?? null,
        request?.predicate ?? null
      )
      try {
        const results = await telemetryAPI.searchTraceSummaries(
          startTime,
          endTime,
          request?.predicate ?? undefined,
          request?.limit ?? undefined,
          untrack(() => ({
            field: page.sortColumn,
            direction: page.sortDirection,
          })),
          signal
        )
        if (!signal.aborted) {
          baselineStats = null
          void stats.then(() => {
            if (signal.aborted) return
            const result = statsRead.data
            if (result) {
              baselineStats = result.traces
              polledStats = result.traces
            }
          })
        }
        return results
      } catch (error) {
        if (!signal.aborted) statsRead.cancel()
        throw error
      }
    },
    statsPending: () => statsRead.pending,
    refreshStats: () =>
      statsRead.load(
        signal => telemetryAPI.getStats(signal),
        stats => {
          baselineStats ??= stats.traces
          polledStats = stats.traces
        }
      ),
  })
  const freshness = $derived.by(() => {
    if (!baselineStats || !polledStats) return { pulse: false, tip: '' }
    const parts: string[] = []
    const traceDelta = polledStats.traceCount - baselineStats.traceCount
    if (traceDelta > 0) {
      parts.push(
        `+${traceDelta.toLocaleString()} trace${traceDelta !== 1 ? 's' : ''}`
      )
    }
    const spanDelta = polledStats.spanCount - baselineStats.spanCount
    if (spanDelta > 0) {
      parts.push(
        `+${spanDelta.toLocaleString()} span${spanDelta !== 1 ? 's' : ''}`
      )
    }
    return { pulse: parts.length > 0, tip: parts.join(', ') }
  })
  let services = $derived([
    ...new Set(
      page.items.flatMap(trace =>
        trace.rootSpan?.serviceName ? [trace.rootSpan.serviceName] : []
      )
    ),
  ])

  // `/traces/<traceId>?span=<spanId>&event=<index>` keeps span/event in query string.
  let selectedSpanId = $derived(routeContext.route.query[SPAN_PARAM] ?? null)
  let selectedEventRaw = $derived(routeContext.route.query[EVENT_PARAM])
  let selectedEventIndex = $derived(parseEventIndex(selectedEventRaw))
  let selectedLogRef = $derived(routeContext.route.query[LOG_PARAM] ?? null)
  let traceData = $state<TraceWaterfallData | null>(null)
  // Only requested/displayed traces own log readings. This also lets a retained
  // Details retry settle without cancelling another trace's independent work.
  const logReadings = createReadMap<string, TraceLogSummary[]>({
    formatError: () => 'Could not load correlated logs.',
  })
  const requestedLogs = $derived(
    page.selectedID ? logReadings.get(page.selectedID) : undefined
  )
  const traceLogs = $derived(requestedLogs?.data ?? [])
  const traceLogsTraceId = $derived(
    requestedLogs?.data ? page.selectedID : null
  )
  const traceLogsPending = $derived(requestedLogs?.pending ?? false)
  const traceLogsError = $derived(requestedLogs?.error ?? '')
  const detailLoading = $derived(traceRead.pending)
  const detailError = $derived(traceRead.error ?? '')
  let activeQueryTree = $state<QueryNode | undefined>(undefined)

  let hasTraceRows = $derived(page.items.length > 0)
  let displayError = $derived(page.error ?? actionError)

  let currentTraceData = $derived(page.selectedID ? traceData : null)
  const waterfallLogs = $derived(
    currentTraceData
      ? logReadings.get(currentTraceData.traceId)?.data
      : undefined
  )
  // Requested and displayed identities stay separate during a handoff.
  let retainedTreeSpanId = $state<string | null>(null)
  let displayingRequestedTrace = $derived(
    currentTraceData?.traceId === page.selectedID
  )
  $effect.pre(() => {
    if (displayingRequestedTrace) {
      retainedTreeSpanId = selectedSpanId
    }
  })
  let focusedSpanId = $derived(
    displayingRequestedTrace ? routeContext.route.query[FOCUS_PARAM] : undefined
  )
  let displayedSpanId = $derived(
    displayingRequestedTrace ? selectedSpanId : retainedTreeSpanId
  )
  let selectedNode = $derived(
    currentTraceData?.spans.find(n => n.spanData.spanId === displayedSpanId) ??
      currentTraceData?.spans[0] ??
      undefined
  )
  let selectedSpan = $derived(selectedNode?.spanData)
  const spanCache = new Map<string, SpanData>()
  let detailEpoch = $state(0)
  const spanDetails = createDebouncedDetailFetcher<
    { traceId: string; spanId: string; epoch: number },
    { span: SpanData; epoch: number }
  >({
    keysEqual: (a, b) =>
      a.traceId === b.traceId && a.spanId === b.spanId && a.epoch === b.epoch,
    sameIdentity: (a, b) => a.traceId === b.traceId && a.spanId === b.spanId,
    onError: key => {
      if (
        displayedDetail &&
        (displayedDetail.span.traceId !== key.traceId ||
          displayedDetail.span.spanId !== key.spanId)
      ) {
        displayedDetail = undefined
      }
    },
    fetch: async (key, signal) => {
      const id = `${key.traceId}/${key.spanId}`
      const cached = spanCache.get(id)
      if (cached) {
        spanCache.delete(id)
        spanCache.set(id, cached)
        return { span: cached, epoch: key.epoch }
      }
      const result = await telemetryAPI.getSpan(key.traceId, key.spanId, signal)
      if (!result) throw new Error('The selected span was not found.')
      if (result.traceId !== key.traceId || result.spanId !== key.spanId)
        throw new Error(
          'The span Details response did not match the requested identity.'
        )
      if (!signal.aborted && key.epoch === detailEpoch) {
        spanCache.set(id, result)
        if (spanCache.size > 16)
          spanCache.delete(spanCache.keys().next().value!)
      }
      return { span: result, epoch: key.epoch }
    },
  })
  let detailIdentity = $derived(
    page.selectedID &&
      (selectedSpanId ||
        (displayingRequestedTrace ? selectedSpan?.spanId : null))
      ? {
          traceId: page.selectedID!,
          spanId: (selectedSpanId || selectedSpan?.spanId)!,
          epoch: detailEpoch,
        }
      : null
  )
  let fullSpan = $derived(
    spanDetails.data?.span.traceId === detailIdentity?.traceId &&
      spanDetails.data?.span.spanId === detailIdentity?.spanId &&
      spanDetails.data?.epoch === detailIdentity?.epoch
      ? spanDetails.data?.span
      : undefined
  )

  let selectedColumns = $state<WaterfallColumn[]>(loadColumns())
  let previewValues = $state<TraceColumnPreview[]>([])
  const previewError = $derived(previews.error ?? '')
  let previewTraceId = $state('')
  let loadedPreviewKey = $state('')
  const previewColumns = $derived(
    selectedColumns
      .filter(column => !column.field)
      .map(({ source, key }) => ({ source, key }))
  )
  $effect(() => {
    const trace = currentTraceData
    const columns = previewColumns
    if (!trace) return
    const key = JSON.stringify([trace.traceId, columns])
    if (key === loadedPreviewKey) return
    void previews.load(
      signal =>
        telemetryAPI.getTraceColumnPreviews(trace.traceId, columns, signal),
      values => {
        previewTraceId = trace.traceId
        previewValues = values
        loadedPreviewKey = key
      }
    )
    return () => previews.cancel()
  })
  let waterfallSpans = $derived.by(() => {
    const bySpan = new Map<string, TraceColumnPreview[]>()
    if (previewTraceId === currentTraceData?.traceId)
      for (const cell of previewValues) {
        const cells = bySpan.get(cell.spanId) ?? []
        cells.push(cell)
        bySpan.set(cell.spanId, cells)
      }
    return (
      currentTraceData?.spans.map(node =>
        'columnValues' in node.spanData
          ? {
              ...node,
              spanData: {
                ...node.spanData,
                columnValues: bySpan.get(node.spanData.spanId) ?? [],
              },
            }
          : node
      ) ?? []
    )
  })
  const eventSpan = $derived(
    fullSpan ??
      (displayingRequestedTrace &&
      selectedSpan?.traceId === detailIdentity?.traceId &&
      selectedSpan?.spanId === detailIdentity?.spanId
        ? selectedSpan
        : undefined)
  )
  let resolvedEventIndex = $derived.by((): number | null => {
    const span = eventSpan
    const index = selectedEventIndex
    if (index === null || !span) return null
    if (index >= span.events.length) return null
    return index
  })
  let resolvedLogRef = $derived.by((): string | null => {
    const logRef = selectedLogRef
    const identity = detailIdentity
    if (!logRef || !identity || traceLogsTraceId !== identity.traceId)
      return null
    return traceLogs.some(
      log => log.logRef === logRef && log.spanId === identity.spanId
    )
      ? logRef
      : null
  })

  $effect(() => {
    const raw = selectedEventRaw
    if (detailLoading || !displayingRequestedTrace || currentTraceData === null)
      return
    // Only completed data for this native owner can confirm absence. The
    // waterfall includes event indexes; logs supply their own span correlation.
    if (raw !== undefined && !eventSpan) return

    if (resolvedEventIndex !== null) {
      if (selectedLogRef !== null) setEventInQuery(resolvedEventIndex)
      return
    }

    if (
      selectedLogRef !== null &&
      (traceLogsPending ||
        traceLogsError ||
        page.selectedID !== detailIdentity?.traceId ||
        traceLogsTraceId !== page.selectedID)
    )
      return

    if (resolvedLogRef !== null) {
      if (raw !== undefined) setLogInQuery(resolvedLogRef)
      return
    }

    if (raw !== undefined) setEventInQuery(null)
    else if (selectedLogRef !== null) setLogInQuery(null)
  })

  function selectTrace(traceId: string) {
    page.selectItem(traceId)
  }

  function handleSelectSpan(
    spanId: string,
    focus: string | null | undefined = focusedSpanId
  ) {
    const traceId = currentTraceData?.traceId
    if (!traceId) return
    fieldRequest = undefined
    detailPanel.reveal()
    navigateToItem('traces', traceId, 'push', {
      [SPAN_PARAM]: spanId,
      [FOCUS_PARAM]: focus ?? undefined,
    })
  }

  function handleSelectTimelineRecord(spanId: string, record: TimelineRecord) {
    const traceId = currentTraceData?.traceId
    if (!traceId) return
    fieldRequest = undefined
    detailPanel.reveal()
    if (record.kind === 'event') {
      navigateToItem('traces', traceId, 'push', {
        [SPAN_PARAM]: spanId,
        [FOCUS_PARAM]: focusedSpanId,
        [EVENT_PARAM]: String(record.eventIndex),
      })
    } else if (record.kind === 'log') {
      navigateToItem('traces', traceId, 'push', {
        [SPAN_PARAM]: spanId,
        [FOCUS_PARAM]: focusedSpanId,
        [LOG_PARAM]: record.log.logRef,
      })
    }
  }

  let fieldRequest = $state<{
    traceId: string | null
    spanId: string
    target: DetailFieldTarget
  }>()

  function handleInspectColumn(spanId: string, column: WaterfallColumn) {
    const traceId = currentTraceData?.traceId
    if (!traceId) return
    handleSelectSpan(spanId)
    fieldRequest = {
      traceId,
      spanId,
      target: {
        source: column.source,
        key: column.key,
        kind: column.field ? 'field' : 'attribute',
      },
    }
  }

  $effect(() => {
    if (
      fieldRequest &&
      (fieldRequest.spanId !== selectedSpanId ||
        fieldRequest.traceId !== page.selectedID)
    )
      fieldRequest = undefined
  })

  // Publish the complete Details presentation together. Pending requests retain
  // its own span, activity, links and action targets, never a new selection's
  // metadata combined with the previous record's values.
  let displayedDetail = $state.raw<{
    span: SpanData
    logs: TraceLogSummary[]
    logsKnown: boolean
    logsPending: boolean
    logsError: string
    logsRequestKey?: number
    rootSpanId?: string
    fieldTarget?: DetailFieldTarget
    salvaged: boolean
    cyclePoint: boolean
    selectedEventIndex: number | null
    selectedLogRef: string | null
  }>()
  $effect.pre(() => {
    if (!page.selectedID) {
      displayedDetail = undefined
      return
    }
    const previous = untrack(() => displayedDetail)
    const span = fullSpan ?? previous?.span
    if (!span) return
    const retained =
      previous?.span.traceId === span.traceId &&
      previous.span.spanId === span.spanId
        ? previous
        : undefined
    const logsReading = logReadings.get(span.traceId)
    const logs = logsReading?.data
    const activity = {
      logs:
        logs?.filter(log => log.spanId === span.spanId) ?? retained?.logs ?? [],
      logsKnown: logs !== undefined || (retained?.logsKnown ?? false),
      logsPending: logsReading?.pending ?? false,
      logsError: logsReading
        ? (logsReading.error ?? '')
        : (retained?.logsError ?? ''),
      logsRequestKey: logsReading?.requestKey ?? retained?.logsRequestKey,
    }
    // A trace-wide request also belongs to the retained span in that trace.
    // Publish its settlement while another exact span is pending and keep
    // every span-specific value, selection and action target unchanged.
    if (!fullSpan) {
      if (previous) displayedDetail = { ...previous, ...activity }
      return
    }
    displayedDetail = {
      span: fullSpan,
      ...activity,
      rootSpanId: displayingRequestedTrace
        ? currentTraceData?.spans.find(node => !node.spanData.parentSpanId)
            ?.spanData.spanId
        : undefined,
      fieldTarget:
        fieldRequest?.traceId === fullSpan.traceId &&
        fieldRequest.spanId === fullSpan.spanId
          ? fieldRequest.target
          : undefined,
      salvaged: displayingRequestedTrace && (selectedNode?.salvaged ?? false),
      cyclePoint:
        displayingRequestedTrace && (selectedNode?.cyclePoint ?? false),
      selectedEventIndex: resolvedEventIndex,
      selectedLogRef: resolvedLogRef,
    }
  })
  const retryLogs = $derived.by(() => {
    const traceId = displayedDetail?.span.traceId
    if (!traceId) return undefined
    return () => {
      if (displayedDetail?.span.traceId === traceId)
        void fetchTraceLogs(traceId)
    }
  })

  $effect.pre(() => {
    const owners = new Set([
      page.selectedID,
      currentTraceData?.traceId,
      displayedDetail?.span.traceId,
    ])
    untrack(() => {
      for (const traceId of logReadings.keys()) {
        if (owners.has(traceId)) continue
        logReadings.delete(traceId)
      }
    })
  })

  // Abort superseded detail queries so they release the store read lock.
  let requestedTraceId: string | null = null

  function clearTraceDetail() {
    traceRead.clear()
    logReadings.clear()
    requestedTraceId = null
    spanCache.clear()
    spanDetails.select(null)
    displayedDetail = undefined
    traceData = null
    previewValues = []
    previewTraceId = ''
    loadedPreviewKey = ''
    previews.clear()
  }

  async function fetchTraceLogs(traceId: string) {
    await logReadings
      .for(traceId)
      .load(signal => telemetryAPI.getTraceLogSummaries(traceId, signal))
  }

  async function fetchTraceDetail(traceId: string, queryTree?: QueryNode) {
    const retainedSpanId = untrack(() => getSpanFromQuery())
    const requestedColumns = untrack(() => previewColumns)
    if (requestedTraceId !== null) {
      spanCache.clear()
      detailEpoch = untrack(() => detailEpoch) + 1
    }
    requestedTraceId = traceId
    void fetchTraceLogs(traceId)

    previews.clearError()
    await traceRead.load(
      signal =>
        telemetryAPI.getTraceView(traceId, queryTree, signal, requestedColumns),
      result => {
        traceData = result
        activeQueryTree = queryTree
        previewTraceId = traceId
        previewValues = result.spans.flatMap(node =>
          'columnValues' in node.spanData ? node.spanData.columnValues : []
        )
        loadedPreviewKey = JSON.stringify([traceId, requestedColumns])
        const spanIds = result.spans.map(n => n.spanData.spanId)
        const urlSpan = getSpanFromQuery()
        const focus = readRoute().query[FOCUS_PARAM]
        let desired: string | null
        if (
          retainedSpanId &&
          retainedSpanId === urlSpan &&
          spanIds.includes(retainedSpanId)
        ) {
          desired = retainedSpanId
        } else if (
          focus &&
          spanIds.includes(focus) &&
          !spanIds.includes(urlSpan ?? '')
        ) {
          desired = focus
        } else if (queryTree) {
          const firstMatch = result.spans.find(n => n.matched)
          desired = firstMatch?.spanData.spanId ?? spanIds[0] ?? null
        } else if (urlSpan && spanIds.includes(urlSpan)) {
          desired = urlSpan
        } else {
          desired = spanIds[0] ?? null
        }
        if (desired !== urlSpan) setSpanInQuery(desired)
      },
      {
        onError: () => {
          if (traceData && traceData.traceId !== traceId) {
            traceData = null
            previewValues = []
            previewTraceId = ''
            loadedPreviewKey = ''
            previews.clear()
          }
          if (
            displayedDetail &&
            displayedDetail.span.traceId !== traceId &&
            detailIdentity?.traceId !== traceId
          ) {
            displayedDetail = undefined
          }
        },
      }
    )
  }

  async function handleDeleteAllTraces() {
    if (!confirmDeleteAll('trace')) return
    actionError = null
    try {
      await telemetryAPI.clearTraces()
      routeContext.traceSelections.clear()
      clearTraceDetail()
      navigateToItem('traces', null, 'replace')
      await page.runListFetch()
    } catch (err) {
      actionError =
        err instanceof Error ? err.message : 'Failed to delete traces'
      console.error('Error deleting traces:', err)
    }
  }

  async function handleDeleteTrace(traceId: string) {
    actionError = null
    try {
      await telemetryAPI.deleteTraces([traceId])
      routeContext.traceSelections.delete(traceId)
      if (page.selectedID === traceId) {
        clearTraceDetail()
        navigateToItem('traces', null, 'replace')
      }
      await page.runListFetch()
    } catch (err) {
      actionError =
        err instanceof Error ? err.message : 'Failed to delete trace'
      console.error('Error deleting trace:', err)
    }
  }

  function deleteSelectedTrace() {
    if (currentTraceData) handleDeleteTrace(currentTraceData.traceId)
  }

  $effect.pre(() => {
    const traceId = page.selectedID
    const queryTree = requestedQueryTree
    void traceRefreshKey
    untrack(() => {
      if (traceId) void fetchTraceDetail(traceId, queryTree)
      else clearTraceDetail()
    })
  })

  const hasStoredTraces = $derived(
    (polledStats?.traceCount ?? baselineStats?.traceCount ?? 0) > 0 ||
      page.items.length > 0 ||
      (displayedOverview?.buckets.length ?? 0) > 0
  )
  const canToggleOverview = $derived(
    hasStoredTraces || activeOverviewQuery || Boolean(overviewRead.error)
  )
  const showOverviewSection = $derived(overviewOpen && canToggleOverview)

  const overviewItems = $derived.by((): TraceBubbleDatum[] => {
    const buckets = displayedOverview?.buckets ?? []
    const items: TraceBubbleDatum[] = []
    for (const bucket of buckets) {
      if (bucket.traceCount <= 0 || bucket.medianDurationNs === null) continue
      const label = bucket.serviceName || 'Unnamed service'
      items.push({
        id: `${bucket.serviceIdentity}:${bucket.bucketStart}`,
        groupKey: bucket.serviceIdentity,
        groupLabel: label,
        timeMs: nsStringToMs(bucket.bucketStart),
        count: bucket.traceCount,
        errorCount: bucket.errorCount,
        yValue: nsStringToFloatMs(bucket.medianDurationNs),
        color: traceServiceColor(bucket.serviceName, themeSignal.value),
        bucket,
      })
    }
    return items
  })

  const overviewLegendGroups = $derived.by((): OverviewLegendGroup[] => {
    const grouped = new Map<string, OverviewLegendGroup>()
    for (const item of overviewItems) {
      const existing = grouped.get(item.groupKey)
      if (existing) {
        existing.count += item.count
      } else {
        grouped.set(item.groupKey, {
          key: item.groupKey,
          label: item.groupLabel,
          color: item.color,
          count: item.count,
        })
      }
    }
    return [...grouped.values()].sort(
      (a, b) => b.count - a.count || a.label.localeCompare(b.label)
    )
  })

  const overviewStartMs = $derived(
    displayedOverview?.startTime
      ? nsStringToMs(displayedOverview.startTime)
      : lastOverviewRequest.startTime
        ? nsStringToMs(lastOverviewRequest.startTime)
        : null
  )
  const overviewEndMs = $derived(
    displayedOverview?.endTime
      ? nsStringToMs(displayedOverview.endTime)
      : lastOverviewRequest.endTime
        ? nsStringToMs(lastOverviewRequest.endTime)
        : null
  )
  const overviewYMinMs = $derived(
    displayedOverview?.yMinNs !== null &&
      displayedOverview?.yMinNs !== undefined
      ? nsStringToFloatMs(displayedOverview.yMinNs)
      : 0
  )
  const overviewYMaxMs = $derived(
    displayedOverview?.yMaxNs !== null &&
      displayedOverview?.yMaxNs !== undefined
      ? nsStringToFloatMs(displayedOverview.yMaxNs)
      : 1
  )

  function handleZoomRange(startMs: number, endMs: number) {
    if (endMs > startMs) {
      timeContext.setSelection({ type: 'custom', start: startMs, end: endMs })
    }
  }

  function formatTraceBubbleLabel(datum: TraceBubbleDatum): string {
    const bucket = datum.bucket
    const timeLabel = formatDateTimeMs(datum.timeMs, timeContext.tz)
    const parts = [
      bucket.serviceName || 'Unnamed service',
      `at ${timeLabel.dateTime} ${timeLabel.timezone}`,
      `${bucket.traceCount.toLocaleString()} ${bucket.traceCount === 1 ? 'trace' : 'traces'}`,
    ]
    if (bucket.errorCount > 0) {
      parts.push(
        `${bucket.errorCount.toLocaleString()} ${bucket.errorCount === 1 ? 'error trace' : 'error traces'}`
      )
    }
    if (bucket.medianDurationNs !== null) {
      parts.push(`median ${formatDuration(BigInt(bucket.medianDurationNs))}`)
    }
    if (bucket.maxDurationNs !== null) {
      parts.push(`max ${formatDuration(BigInt(bucket.maxDurationNs))}`)
    }
    return parts.join(', ')
  }

  // Activate the new reading before consulting its within-activation cache.
  $effect.pre(() => spanDetails.select(detailIdentity))
</script>

{#snippet navigationLeadingAfter()}
  <IconButton
    label="Overview"
    aria-pressed={canToggleOverview && overviewOpen}
    tooltip={canToggleOverview && overviewOpen
      ? 'Hide overview'
      : 'Show overview'}
    disabled={!canToggleOverview}
    onclick={() => overviewPreference.toggle()}
  >
    <HugeiconsIcon
      icon={ChartScatterIcon}
      size={17}
      strokeWidth={1.5}
      class={canToggleOverview && overviewOpen ? 'text-primary' : undefined}
      aria-hidden="true"
    />
  </IconButton>
{/snippet}

{#snippet overview()}
  <OverviewSection open={showOverviewSection} ariaLabel="Traces overview">
    <OverviewBubbleChart
      items={overviewItems}
      mode="continuous"
      legendGroups={overviewLegendGroups}
      startMs={overviewStartMs}
      endMs={overviewEndMs}
      yMin={overviewYMinMs}
      yMax={overviewYMaxMs}
      formatYTick={formatDurationTickMs}
      ariaLabel="Traces duration overview"
      emptyMessage={activeOverviewQuery
        ? 'No traces match the active filters.'
        : 'No traces in this time range.'}
      bind:hiddenGroupKeys={hiddenServiceIdentities}
      bind:hoveredGroupKey={hoveredServiceIdentity}
      onZoomRange={handleZoomRange}
      bubbleLabel={formatTraceBubbleLabel}
    >
      {#snippet controls()}
        {#if overviewRead.error}
          <ErrorNotice
            size="xs"
            message={overviewRead.error}
            onRetry={() =>
              void loadOverview(
                lastOverviewRequest.startTime,
                lastOverviewRequest.endTime,
                lastOverviewRequest.query
              )}
          />
        {/if}
      {/snippet}
      {#snippet tooltip(datum)}
        {@const formatted = formatDateTimeMs(datum.timeMs, timeContext.tz)}
        {@const bucket = datum.bucket}
        <div class="traces-tooltip__header">
          <span
            class="traces-tooltip__dot"
            style:background-color={datum.color}
            aria-hidden="true"
          ></span>
          <span class="min-w-0 truncate">
            {bucket.serviceName ||
              'Unnamed service'}{#if bucket.serviceNamespace}<span
                class="text-subtle"
              >
                · {bucket.serviceNamespace}
              </span>{/if}
          </span>
        </div>
        <div class="text-xs text-subtle tabular-nums">
          {formatted.dateTime}
          {formatted.timezone}
        </div>
        <div class="text-xs text-base-content tabular-nums">
          {bucket.traceCount.toLocaleString()}
          {bucket.traceCount === 1
            ? 'trace'
            : 'traces'}{#if bucket.errorCount > 0}<span class="text-error">
              {' '}· {bucket.errorCount.toLocaleString()}
              {bucket.errorCount === 1 ? 'error trace' : 'error traces'}
            </span>{/if}
        </div>
        {#if bucket.medianDurationNs !== null || bucket.maxDurationNs !== null}
          <div class="text-xs text-subtle tabular-nums">
            {#if bucket.medianDurationNs !== null}median {formatDuration(
                BigInt(bucket.medianDurationNs)
              )}{/if}{#if bucket.medianDurationNs !== null && bucket.maxDurationNs !== null}{' · '}{/if}{#if bucket.maxDurationNs !== null}max
              {formatDuration(BigInt(bucket.maxDurationNs))}{/if}
          </div>
        {/if}
      {/snippet}
    </OverviewBubbleChart>
  </OverviewSection>
{/snippet}

<PageLayout
  mainSurface="base"
  items={page.sortedItems}
  selectedID={page.selectedID}
  drawerID="signal-drawer"
  drawerLabel="Traces"
  onRefresh={() => void readGroup.refresh()}
  refreshPulse={freshness.pulse}
  refreshAsideTip={freshness.tip}
  loading={page.loading}
  loadingRequestKey={detailLoading
    ? `tree:${page.selectedID}:${traceRefreshKey}`
    : spanDetails.loading
      ? `span:${spanDetails.requestKey}`
      : `list:${page.requestKey}`}
  loadingMessage={detailLoading
    ? 'Loading selected trace…'
    : spanDetails.loading
      ? 'Loading selected span…'
      : page.loading
        ? 'Loading traces…'
        : undefined}
  itemKey={t => t.traceId}
  sortKey={`${page.sortColumn}:${page.sortDirection}`}
  {navigationLeadingAfter}
  {overview}
>
  {#snippet drawerSearch()}
    <DrawerSearchPanel
      segment="search"
      signal="traces"
      onSearchReady={api => (page.searchEditorApi = api)}
      onQueryChange={(text, availableFields) => {
        query = text
        fields = availableFields
      }}
      onQuerySubmit={text => {
        submittedText = text
      }}
      onSearchRequest={request => {
        submittedRequest = request
        void page.runListFetch()
      }}
    />
  {/snippet}

  {#snippet drawerControls()}
    <ListHeaderControls label="Trace list controls">
      {#snippet sort()}
        <DrawerSortControl
          options={[
            { value: 'startTime', label: 'Start Time' },
            { value: 'duration', label: 'Duration' },
            { value: 'rootSpanName', label: 'Root Span Name' },
            { value: 'serviceName', label: 'Service Name' },
            { value: 'spanCount', label: 'Span Count' },
            { value: 'errorCount', label: 'Error Count' },
          ]}
          value={page.sortColumn}
          direction={page.sortDirection}
          onchange={page.handleSortChange}
        />
      {/snippet}
      {#snippet filters()}<TelemetryListFilters
          signal="traces"
          {query}
          appliedQuery={submittedText}
          {fields}
          {services}
          editor={page.searchEditorApi}
        />{/snippet}
    </ListHeaderControls>
  {/snippet}

  {#snippet itemSnippet(trace, selected)}
    <TraceCard {trace} {selected} onclick={selectTrace} />
  {/snippet}

  {#snippet drawerFooter()}
    <SignalDrawerFooter label="trace" onDeleteAll={handleDeleteAllTraces} />
  {/snippet}

  {#snippet main()}
    {#if detailError}
      <ErrorNotice message={detailError} class="m-[var(--layout-gap)]" />
    {/if}
    {#if previewError}
      <ErrorNotice message={previewError} class="m-[var(--layout-gap)]" />
    {/if}
    {#if displayError}
      <ErrorNotice
        message={`Error: ${displayError}`}
        class="m-[var(--layout-gap)]"
      />
    {:else if importFailure}
      <ErrorNotice
        message={`Import issue in ${importFailure.fileName}.`}
        class="m-[var(--layout-gap)]"
      >
        {#snippet action()}
          <a href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
            View issue
          </a>
        {/snippet}
      </ErrorNotice>
    {/if}
    {#if page.loading && !hasTraceRows && !currentTraceData}
      <div class="traces-page__placeholder traces-empty"></div>
    {:else if !page.selectedID && !page.loading && !displayError && !hasTraceRows && !currentTraceData}
      <div class="traces-page__placeholder traces-empty">
        <p class="text-subtle">No traces in this time range</p>
        <p class="mt-2 text-sm text-subtle">
          Send telemetry to the exporter or adjust the time range
        </p>
      </div>
    {:else if currentTraceData}
      {#if currentTraceData.unplacedSpanCount > 0}
        <div class="traces-page__unplaced" role="alert">
          <span>
            {currentTraceData.unplacedSpanCount}
            {currentTraceData.unplacedSpanCount === 1 ? 'span is' : 'spans are'}
            missing from this trace. Their parent links form a loop, so they have
            no place in the tree. This usually points to an instrumentation bug in
            the service that emitted them.
          </span>
        </div>
      {/if}
      <WaterfallView
        traceId={currentTraceData?.traceId ?? ''}
        spans={waterfallSpans}
        columnCatalogue={currentTraceData?.availableColumns}
        onColumnsChange={columns => {
          if (
            columns.map(columnID).join() !==
            selectedColumns.map(columnID).join()
          )
            selectedColumns = columns
        }}
        logs={waterfallLogs ?? []}
        selectedSpanId={displayedSpanId}
        {focusedSpanId}
        searchActive={activeQueryTree !== undefined}
        onSelectSpan={handleSelectSpan}
        onInspectColumn={handleInspectColumn}
        onSelectTimelineRecord={handleSelectTimelineRecord}
      >
        {#snippet headerActions()}
          {#key currentTraceData?.traceId ?? ''}
            <ExportButton signal="trace" id={currentTraceData?.traceId ?? ''} />
          {/key}
        {/snippet}
      </WaterfallView>
    {:else if detailLoading || detailError}
      <div class="traces-page__placeholder traces-empty"></div>
    {:else}
      <div class="traces-page__placeholder traces-empty">
        <p class="text-subtle">Select a trace to view details</p>
      </div>
    {/if}
  {/snippet}

  {#snippet detail()}
    <DetailView
      span={displayedDetail?.span}
      loading={(detailLoading && !fullSpan) ||
        spanDetails.loading ||
        (!!detailIdentity && !fullSpan && !spanDetails.error)}
      error={spanDetails.error ?? ''}
      rootSpanId={displayedDetail?.rootSpanId}
      fieldTarget={displayedDetail?.fieldTarget}
      salvaged={displayedDetail?.salvaged}
      cyclePoint={displayedDetail?.cyclePoint}
      selectedEventIndex={displayedDetail?.selectedEventIndex}
      selectedLogRef={displayedDetail?.selectedLogRef}
      logs={displayedDetail?.logs ?? []}
      logsKnown={displayedDetail?.logsKnown ?? false}
      logsPending={displayedDetail?.logsPending ?? false}
      logsError={displayedDetail?.logsError ?? ''}
      logsRequestKey={displayedDetail?.logsRequestKey}
      onRetryLogs={retryLogs}
    />
  {/snippet}

  {#snippet pageFooter()}
    <SignalFooter
      index={page.selectedIndex}
      total={page.sortedItems.length}
      label="trace"
      onFirst={page.selectFirst}
      onPrev={() => page.selectByOffset(-1)}
      onNext={() => page.selectByOffset(1)}
      onLast={page.selectLast}
      onDelete={currentTraceData ? deleteSelectedTrace : undefined}
    />
  {/snippet}
</PageLayout>

<style lang="postcss">
  @reference "../../app.css";

  .traces-page__placeholder {
    @apply m-[var(--layout-gap)];
  }

  /* Sits above the waterfall rather than replacing it: the spans that could
     be placed are still worth looking at, and the notice explains why the
     trace is short. */
  .traces-page__unplaced {
    @apply mx-[var(--layout-gap)] mt-[var(--layout-gap)] mb-0 rounded px-3 py-2 text-xs font-normal text-base-content tabular-nums;
    background: color-mix(in srgb, var(--color-warning) 12%, transparent);
  }

  .traces-empty {
    @apply px-4 py-12 text-center;
    color: var(--color-subtle);
  }

  .traces-tooltip__header {
    @apply flex items-center gap-1.5;
    margin-bottom: 0.2rem;
  }

  .traces-tooltip__dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
