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
      : a.traceID.localeCompare(b.traceID)
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { createRead, createReadMap } from '@/services/reads'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { confirmDeleteAll } from '@/utils/confirm-delete'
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
  } from '@/types/api-types'
  import type {
    FieldDefinition,
    ParsedSearchRequest,
    QueryNode,
  } from '@/search/model'
  import type { TimelineRecord } from '@/features/traces/Waterfall/timeline-markers'
  import { createSignalListPage } from '@/contexts/signal-list-page.svelte'

  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import DrawerSearchPanel from '@/components/shared/Drawer/DrawerSearchPanel.svelte'
  import DrawerSortControl from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import TelemetryListFilters from '@/components/shared/Search/TelemetryListFilters.svelte'
  import SignalDrawerFooter from '@/components/shared/Drawer/SignalDrawerFooter.svelte'
  import TraceCard from '@/features/traces/TraceCard.svelte'
  import DetailView from '@/features/traces/Detail/TraceDetailView.svelte'
  import WaterfallView from '@/features/traces/Waterfall/WaterfallView.svelte'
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

  let timeContext = getTimeContext()
  const routeContext = getRouteContext()
  const readGroup = createPageReadGroup(() => page.handleRefresh())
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
    getItemID: trace => trace.traceID,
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

  // `/traces/<traceID>?span=<spanID>&event=<index>` — span/event in query string.
  let selectedSpanID = $derived(routeContext.route.query[SPAN_PARAM] ?? null)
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
  const traceLogsTraceID = $derived(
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
      ? logReadings.get(currentTraceData.traceID)?.data
      : undefined
  )
  // Requested and displayed identities stay separate during a handoff.
  let retainedTreeSpanID = $state<string | null>(null)
  let displayingRequestedTrace = $derived(
    currentTraceData?.traceID === page.selectedID
  )
  $effect.pre(() => {
    if (displayingRequestedTrace) {
      retainedTreeSpanID = selectedSpanID
    }
  })
  let focusedSpanID = $derived(
    displayingRequestedTrace ? routeContext.route.query[FOCUS_PARAM] : undefined
  )
  let displayedSpanID = $derived(
    displayingRequestedTrace ? selectedSpanID : retainedTreeSpanID
  )
  let selectedNode = $derived(
    currentTraceData?.spans.find(n => n.spanData.spanID === displayedSpanID) ??
      currentTraceData?.spans[0] ??
      undefined
  )
  let selectedSpan = $derived(selectedNode?.spanData)
  const spanCache = new Map<string, SpanData>()
  let detailEpoch = $state(0)
  const spanDetails = createDebouncedDetailFetcher<
    { traceID: string; spanID: string; epoch: number },
    { span: SpanData; epoch: number }
  >({
    keysEqual: (a, b) =>
      a.traceID === b.traceID && a.spanID === b.spanID && a.epoch === b.epoch,
    sameIdentity: (a, b) => a.traceID === b.traceID && a.spanID === b.spanID,
    onError: key => {
      if (
        displayedDetail &&
        (displayedDetail.span.traceID !== key.traceID ||
          displayedDetail.span.spanID !== key.spanID)
      ) {
        displayedDetail = undefined
      }
    },
    fetch: async (key, signal) => {
      const id = `${key.traceID}/${key.spanID}`
      const cached = spanCache.get(id)
      if (cached) {
        spanCache.delete(id)
        spanCache.set(id, cached)
        return { span: cached, epoch: key.epoch }
      }
      const result = await telemetryAPI.getSpan(key.traceID, key.spanID, signal)
      if (!result) throw new Error('The selected span was not found.')
      if (result.traceID !== key.traceID || result.spanID !== key.spanID)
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
      (selectedSpanID ||
        (displayingRequestedTrace ? selectedSpan?.spanID : null))
      ? {
          traceID: page.selectedID!,
          spanID: (selectedSpanID || selectedSpan?.spanID)!,
          epoch: detailEpoch,
        }
      : null
  )
  let fullSpan = $derived(
    spanDetails.data?.span.traceID === detailIdentity?.traceID &&
      spanDetails.data?.span.spanID === detailIdentity?.spanID &&
      spanDetails.data?.epoch === detailIdentity?.epoch
      ? spanDetails.data?.span
      : undefined
  )

  let selectedColumns = $state<WaterfallColumn[]>(loadColumns())
  let previewValues = $state<TraceColumnPreview[]>([])
  const previewError = $derived(previews.error ?? '')
  let previewTraceID = $state('')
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
    const key = JSON.stringify([trace.traceID, columns])
    if (key === loadedPreviewKey) return
    void previews.load(
      signal =>
        telemetryAPI.getTraceColumnPreviews(trace.traceID, columns, signal),
      values => {
        previewTraceID = trace.traceID
        previewValues = values
        loadedPreviewKey = key
      }
    )
    return () => previews.cancel()
  })
  let waterfallSpans = $derived.by(() => {
    const bySpan = new Map<string, TraceColumnPreview[]>()
    if (previewTraceID === currentTraceData?.traceID)
      for (const cell of previewValues) {
        const cells = bySpan.get(cell.spanID) ?? []
        cells.push(cell)
        bySpan.set(cell.spanID, cells)
      }
    return (
      currentTraceData?.spans.map(node =>
        'columnValues' in node.spanData
          ? {
              ...node,
              spanData: {
                ...node.spanData,
                columnValues: bySpan.get(node.spanData.spanID) ?? [],
              },
            }
          : node
      ) ?? []
    )
  })
  const eventSpan = $derived(
    fullSpan ??
      (displayingRequestedTrace &&
      selectedSpan?.traceID === detailIdentity?.traceID &&
      selectedSpan?.spanID === detailIdentity?.spanID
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
    if (!logRef || !identity || traceLogsTraceID !== identity.traceID)
      return null
    return traceLogs.some(
      log => log.logRef === logRef && log.spanID === identity.spanID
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
        page.selectedID !== detailIdentity?.traceID ||
        traceLogsTraceID !== page.selectedID)
    )
      return

    if (resolvedLogRef !== null) {
      if (raw !== undefined) setLogInQuery(resolvedLogRef)
      return
    }

    if (raw !== undefined) setEventInQuery(null)
    else if (selectedLogRef !== null) setLogInQuery(null)
  })

  function selectTrace(traceID: string) {
    page.selectItem(traceID)
  }

  function handleSelectSpan(
    spanID: string,
    focus: string | null | undefined = focusedSpanID
  ) {
    const traceID = currentTraceData?.traceID
    if (!traceID) return
    fieldRequest = undefined
    detailPanel.reveal()
    navigateToItem('traces', traceID, 'push', {
      [SPAN_PARAM]: spanID,
      [FOCUS_PARAM]: focus ?? undefined,
    })
  }

  function handleSelectTimelineRecord(spanID: string, record: TimelineRecord) {
    const traceID = currentTraceData?.traceID
    if (!traceID) return
    fieldRequest = undefined
    detailPanel.reveal()
    if (record.kind === 'event') {
      navigateToItem('traces', traceID, 'push', {
        [SPAN_PARAM]: spanID,
        [FOCUS_PARAM]: focusedSpanID,
        [EVENT_PARAM]: String(record.eventIndex),
      })
    } else if (record.kind === 'log') {
      navigateToItem('traces', traceID, 'push', {
        [SPAN_PARAM]: spanID,
        [FOCUS_PARAM]: focusedSpanID,
        [LOG_PARAM]: record.log.logRef,
      })
    }
  }

  let fieldRequest = $state<{
    traceID: string | null
    spanID: string
    target: DetailFieldTarget
  }>()

  function handleInspectColumn(spanID: string, column: WaterfallColumn) {
    const traceID = currentTraceData?.traceID
    if (!traceID) return
    handleSelectSpan(spanID)
    fieldRequest = {
      traceID,
      spanID,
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
      (fieldRequest.spanID !== selectedSpanID ||
        fieldRequest.traceID !== page.selectedID)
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
    rootSpanID?: string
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
      previous?.span.traceID === span.traceID &&
      previous.span.spanID === span.spanID
        ? previous
        : undefined
    const logsReading = logReadings.get(span.traceID)
    const logs = logsReading?.data
    const activity = {
      logs:
        logs?.filter(log => log.spanID === span.spanID) ?? retained?.logs ?? [],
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
      rootSpanID: displayingRequestedTrace
        ? currentTraceData?.spans.find(node => !node.spanData.parentSpanID)
            ?.spanData.spanID
        : undefined,
      fieldTarget:
        fieldRequest?.traceID === fullSpan.traceID &&
        fieldRequest.spanID === fullSpan.spanID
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
    const traceID = displayedDetail?.span.traceID
    if (!traceID) return undefined
    return () => {
      if (displayedDetail?.span.traceID === traceID)
        void fetchTraceLogs(traceID)
    }
  })

  $effect.pre(() => {
    const owners = new Set([
      page.selectedID,
      currentTraceData?.traceID,
      displayedDetail?.span.traceID,
    ])
    untrack(() => {
      for (const traceID of logReadings.keys()) {
        if (owners.has(traceID)) continue
        logReadings.delete(traceID)
      }
    })
  })

  // Abort superseded detail queries so they release the store read lock.
  let requestedTraceID: string | null = null

  function clearTraceDetail() {
    traceRead.clear()
    logReadings.clear()
    requestedTraceID = null
    spanCache.clear()
    spanDetails.select(null)
    displayedDetail = undefined
    traceData = null
    previewValues = []
    previewTraceID = ''
    loadedPreviewKey = ''
    previews.clear()
  }

  async function fetchTraceLogs(traceID: string) {
    await logReadings
      .for(traceID)
      .load(signal => telemetryAPI.getTraceLogSummaries(traceID, signal))
  }

  async function fetchTraceDetail(traceID: string, queryTree?: QueryNode) {
    const retainedSpanID = untrack(() => getSpanFromQuery())
    const requestedColumns = untrack(() => previewColumns)
    if (requestedTraceID !== null) {
      spanCache.clear()
      detailEpoch = untrack(() => detailEpoch) + 1
    }
    requestedTraceID = traceID
    void fetchTraceLogs(traceID)

    previews.clearError()
    await traceRead.load(
      signal =>
        telemetryAPI.getTraceView(traceID, queryTree, signal, requestedColumns),
      result => {
        traceData = result
        activeQueryTree = queryTree
        previewTraceID = traceID
        previewValues = result.spans.flatMap(node =>
          'columnValues' in node.spanData ? node.spanData.columnValues : []
        )
        loadedPreviewKey = JSON.stringify([traceID, requestedColumns])
        const spanIDs = result.spans.map(n => n.spanData.spanID)
        const urlSpan = getSpanFromQuery()
        const focus = readRoute().query[FOCUS_PARAM]
        let desired: string | null
        if (
          retainedSpanID &&
          retainedSpanID === urlSpan &&
          spanIDs.includes(retainedSpanID)
        ) {
          desired = retainedSpanID
        } else if (
          focus &&
          spanIDs.includes(focus) &&
          !spanIDs.includes(urlSpan ?? '')
        ) {
          desired = focus
        } else if (queryTree) {
          const firstMatch = result.spans.find(n => n.matched)
          desired = firstMatch?.spanData.spanID ?? spanIDs[0] ?? null
        } else if (urlSpan && spanIDs.includes(urlSpan)) {
          desired = urlSpan
        } else {
          desired = spanIDs[0] ?? null
        }
        if (desired !== urlSpan) setSpanInQuery(desired)
      },
      {
        onError: () => {
          if (traceData && traceData.traceID !== traceID) {
            traceData = null
            previewValues = []
            previewTraceID = ''
            loadedPreviewKey = ''
            previews.clear()
          }
          if (
            displayedDetail &&
            displayedDetail.span.traceID !== traceID &&
            detailIdentity?.traceID !== traceID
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

  async function handleDeleteTrace(traceID: string) {
    actionError = null
    try {
      await telemetryAPI.deleteTraces([traceID])
      routeContext.traceSelections.delete(traceID)
      if (page.selectedID === traceID) {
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
    if (currentTraceData) handleDeleteTrace(currentTraceData.traceID)
  }

  $effect.pre(() => {
    const traceID = page.selectedID
    const queryTree = requestedQueryTree
    void traceRefreshKey
    untrack(() => {
      if (traceID) void fetchTraceDetail(traceID, queryTree)
      else clearTraceDetail()
    })
  })

  // Activate the new reading before consulting its within-activation cache.
  $effect.pre(() => spanDetails.select(detailIdentity))
</script>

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
  itemKey={t => t.traceID}
  sortKey={`${page.sortColumn}:${page.sortDirection}`}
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
      <p class="traces-page__placeholder" role="alert">{detailError}</p>
    {/if}
    {#if previewError}<p class="traces-page__placeholder" role="alert">
        {previewError}
      </p>{/if}
    {#if displayError || importFailure}
      <div class="traces-page__placeholder alert alert-error">
        {#if displayError}
          <span>Error: {displayError}</span>
        {:else if importFailure}
          <span>Import issue in {importFailure.fileName}.</span>
          <a class="link" href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
            View issue
          </a>
        {/if}
      </div>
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
        <div class="traces-page__unplaced alert alert-warning" role="alert">
          <span>
            {currentTraceData.unplacedSpanCount}
            {currentTraceData.unplacedSpanCount === 1 ? 'span is' : 'spans are'} missing
            from this trace. Their parent links form a loop, so they have no place
            in the tree — usually an instrumentation bug in the service that emitted
            them.
          </span>
        </div>
      {/if}
      <WaterfallView
        traceID={currentTraceData?.traceID ?? ''}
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
        selectedSpanID={displayedSpanID}
        {focusedSpanID}
        searchActive={activeQueryTree !== undefined}
        onSelectSpan={handleSelectSpan}
        onInspectColumn={handleInspectColumn}
        onSelectTimelineRecord={handleSelectTimelineRecord}
      />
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
      rootSpanID={displayedDetail?.rootSpanID}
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
    @apply mx-[var(--layout-gap)] mt-[var(--layout-gap)] mb-0 text-sm;
  }

  .traces-empty {
    @apply px-4 py-12 text-center;
    color: var(--color-subtle);
  }
</style>
