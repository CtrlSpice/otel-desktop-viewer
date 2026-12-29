<script module lang="ts">
  import type { LogSummary } from '@/types/api-types'
  import {
    compareByStringField,
    compareByTimestampField,
  } from '@/utils/compare'

  import type {
    LogSortColumn,
    LogSortDirection,
  } from '@/features/logs/log-table'
  export type {
    LogSortColumn,
    LogSortDirection,
  } from '@/features/logs/log-table'

  // Summaries include serviceName, so sorting does not require full log data.
  function compareLogs(
    a: LogSummary,
    b: LogSummary,
    col: LogSortColumn,
    dir: LogSortDirection
  ): number {
    const cmp =
      col === 'timestamp'
        ? compareByTimestampField(a, b, l => l.timestamp)
        : col === 'severity'
          ? a.severityNumber - b.severityNumber
          : col === 'body'
            ? compareByStringField(a, b, l => l.bodyPreview)
            : col === 'name'
              ? compareByStringField(a, b, l => l.eventName ?? '')
              : compareByStringField(a, b, l => l.serviceName)

    return cmp !== 0
      ? dir === 'asc'
        ? cmp
        : -cmp
      : a.logRef.localeCompare(b.logRef)
  }
</script>

<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ChartScatterIcon } from '@hugeicons/core-free-icons'
  import { createRead } from '@/services/reads'
  import { createPageReadGroup } from '@/contexts/page-read-group.svelte'
  import { serializeNanoseconds } from '@/services/telemetry-request'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { confirmDeleteAll } from '@/utils/confirm-delete'
  import {
    getTimeContext,
    selectionToQueryRangeNs,
  } from '@/contexts/time-context.svelte'
  import { navigateToItem } from '@/route'
  import type {
    LogData,
    LogTableRow,
    LogErrorNavigation,
    LogErrorTarget,
    LogSeverityCategory,
    LogsOverview,
    LogsOverviewBucket,
  } from '@/types/api-types'
  import { createSignalListPage } from '@/contexts/signal-list-page.svelte'
  import { createDebouncedDetailFetcher } from '@/components/shared/utils/debounced-detail-fetcher.svelte'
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
  import LogTable from '@/features/logs/LogTable.svelte'
  import { loadLogColumns, logColumnRequests } from '@/features/logs/log-table'
  import LogFilters from '@/features/logs/LogFilters.svelte'
  import type {
    FieldDefinition,
    ParsedSearchRequest,
    QueryNode,
  } from '@/search/model'
  import type { DetailFieldTarget } from '@/components/shared/Detail/reveal-detail-field'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { overviewPreference } from '@/state/overview-preference.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import { serviceColorIdentity } from '@/utils/colours/service-color-identity'
  import { formatDateTimeMs } from '@/utils/time'
  import LogDetailPanel from '@/features/logs/LogDetailView.svelte'
  import type { DetailViewMode } from '@/components/shared/Detail/DetailViewTabs.svelte'
  import Pagination from '@/components/shared/Tables/Pagination.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import type { ImportFailure } from '@/types/import-types'

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()

  const LOG_SEVERITY_CATEGORIES: readonly LogSeverityCategory[] = [
    'FATAL',
    'ERROR',
    'WARN',
    'INFO',
    'DEBUG',
    'TRACE',
  ]

  type LogsBubbleDatum = OverviewBubbleDatum & {
    bucket: LogsOverviewBucket
  }

  type OverviewRequest = {
    startTime: bigint | null
    endTime: bigint | null
    query: QueryNode | null
  }

  overviewPreference.syncFromStorage()
  const overviewOpen = $derived(overviewPreference.open)

  let timeContext = getTimeContext()
  const readGroup = createPageReadGroup(handleRefresh)
  const overviewRead = createRead<LogsOverview>({
    group: readGroup,
    errorMessage: 'Failed to load logs overview',
  })
  const statsRead = createRead<
    Awaited<ReturnType<typeof telemetryAPI.getStats>>
  >({ group: null })
  const pagination = createRead<
    Awaited<ReturnType<typeof telemetryAPI.searchLogPage>>
  >({ errorMessage: 'Failed to load logs' })
  const navigationRead = createRead<LogErrorNavigation>({
    errorMessage: 'Could not load error navigation',
  })

  let baselineLogCount = $state(0)
  let polledLogCount = $state(0)
  let actionError = $state<string | null>(null)
  let detailView = $state<DetailViewMode>('fields')
  let query = $state('')
  let fields = $state<FieldDefinition[]>([])
  let selectedColumns = $state(loadLogColumns())
  let selectionMode = $state(false)
  let checkedIDs = $state<string[]>([])
  let deletingSelected = $state(false)
  let submittedQuery: ParsedSearchRequest | null = null
  let submittedText = $state('')
  let pageNumber = $state(1)
  let pageSize = $state(100)
  let total = $state<number | null>(null)
  let listVersion = $state(0)
  let errorNavigation = $state<LogErrorNavigation | null>(null)
  const errorNavigationError = $derived(navigationRead.error ?? '')
  const errorNavigationLoading = $derived(navigationRead.pending)
  let requestedPage = 1
  const pageLoading = $derived(pagination.pending)
  const pageRequestKey = $derived(pagination.requestKey)
  const pageError = $derived(pagination.error)
  let lastTimeSelection = untrack(() => timeContext.selection)
  let lastPresetAnchor = untrack(() => timeContext.presetAnchor)
  let lastPresetLatestDataMs = untrack(() =>
    timeContext.selection.type === 'preset' &&
    timeContext.presetAnchor === 'latest'
      ? timeContext.latestDataMs
      : null
  )
  let queryWindow: ReturnType<typeof selectionToQueryRangeNs> | null = null
  let services = $state<string[]>([])
  type Reading = {
    window: ReturnType<typeof selectionToQueryRangeNs>
    query: ParsedSearchRequest | null
    text: string
    sort: { field: LogSortColumn; direction: LogSortDirection }
    columns: ReturnType<typeof logColumnRequests>
  }
  let displayed = $state<Reading | null>(null)
  let displayedOverview = $state.raw<LogsOverview | null>(null)
  let lastOverviewRequest: OverviewRequest | null = null
  let hiddenServiceIdentities = $state<ReadonlySet<string>>(new Set())
  let hoveredServiceIdentity = $state<string | null>(null)
  let inspection = $state<{ id: string; target: DetailFieldTarget } | null>(
    null
  )

  function loadOverview(
    startTime: bigint | null,
    endTime: bigint | null,
    queryNode: QueryNode | null
  ) {
    lastOverviewRequest = { startTime, endTime, query: queryNode }
    return overviewRead.load(
      signal =>
        telemetryAPI.getLogsOverview(
          {
            startTime: serializeNanoseconds(startTime),
            endTime: serializeNanoseconds(endTime),
            targetBuckets: 48,
            query: queryNode,
          },
          signal
        ),
      value => {
        displayedOverview = value
      }
    )
  }

  const page = createSignalListPage<LogTableRow, LogSortColumn>({
    signal: 'logs',
    getItemID: log => log.logRef,
    initialSort: { column: 'severity', direction: 'desc' },
    preserveMissingSelection: true,
    serverSorted: true,
    compare: compareLogs,
    fetchList: async (signal): Promise<LogTableRow[]> => {
      statsRead.cancel()
      const request = untrack(() => {
        const presetLatestDataMs =
          timeContext.selection.type === 'preset' &&
          timeContext.presetAnchor === 'latest'
            ? timeContext.latestDataMs
            : null
        if (
          lastTimeSelection !== timeContext.selection ||
          lastPresetAnchor !== timeContext.presetAnchor ||
          lastPresetLatestDataMs !== presetLatestDataMs
        ) {
          requestedPage = 1
          queryWindow = null
          lastTimeSelection = timeContext.selection
          lastPresetAnchor = timeContext.presetAnchor
          lastPresetLatestDataMs = presetLatestDataMs
        }
        queryWindow ??= selectionToQueryRangeNs(
          timeContext.selection,
          Date.now(),
          {
            presetAnchor: timeContext.presetAnchor,
            latestDataMs: timeContext.latestDataMs,
          }
        )
        return {
          ...queryWindow,
          number: requestedPage,
          size: pageSize,
          query: submittedQuery,
          text: submittedText,
          sort: { field: page.sortColumn, direction: page.sortDirection },
          columns: logColumnRequests(selectedColumns),
        }
      })
      void loadOverview(
        request.startTime,
        request.endTime,
        request.query?.predicate ?? null
      )
      const fetchPage = (number: number) =>
        telemetryAPI.searchLogPage(
          request.startTime,
          request.endTime,
          request.size,
          (number - 1) * request.size,
          request.query?.predicate ?? undefined,
          request.query?.limit ?? undefined,
          request.sort,
          request.columns,
          signal
        )
      let result = await fetchPage(request.number)
      signal.throwIfAborted()
      const lastPage = Math.max(1, Math.ceil(result.total / request.size))
      if (request.number > lastPage) {
        request.number = lastPage
        result = await fetchPage(lastPage)
      }
      signal.throwIfAborted()
      pagination.clear()
      errorNavigation = null
      displayed = {
        window: { startTime: request.startTime, endTime: request.endTime },
        query: request.query,
        text: request.text,
        sort: request.sort,
        columns: request.columns,
      }
      total = result.total
      pageNumber = request.number
      pageSize = request.size
      requestedPage = request.number
      listVersion++
      // Stats are only a freshness indicator; a failed read must not hide a page.
      void statsRead.load(
        signal => telemetryAPI.getStats(signal),
        stats => {
          baselineLogCount = stats.logs.logCount
          polledLogCount = stats.logs.logCount
        }
      )
      return result.logs
    },
    statsPending: () => statsRead.pending,
    refreshStats: () =>
      statsRead.load(
        signal => telemetryAPI.getStats(signal),
        stats => {
          polledLogCount = stats.logs.logCount
        }
      ),
    refreshFromStats: () => {
      const delta = polledLogCount - baselineLogCount
      const pending = delta > 0 ? delta : 0
      return {
        pulse: pending > 0,
        tip:
          pending > 0
            ? `+${pending.toLocaleString()} log${pending !== 1 ? 's' : ''}`
            : '',
      }
    },
  })

  // Debouncing avoids a detail request for every row during keyboard navigation.
  const detailFetcher = createDebouncedDetailFetcher<string, LogData>({
    fetch: (id, signal) => telemetryAPI.getLog(id, signal),
    keysEqual: (a, b) => a === b,
    fallbackErrorMessage: 'Failed to load log details',
  })

  let displayError = $derived(page.error ?? pageError ?? actionError)
  let listLoading = $derived(page.loading || pageLoading)
  let selectedLog = $derived(
    page.selectedID ? (detailFetcher.data ?? undefined) : undefined
  )
  let keyboardDetailID: string | null = null

  const overviewItems = $derived.by((): LogsBubbleDatum[] => {
    const buckets = displayedOverview?.buckets ?? []
    const items: LogsBubbleDatum[] = []
    for (const bucket of buckets) {
      if (bucket.logCount <= 0) continue
      items.push({
        id: `${bucket.serviceIdentity}:${bucket.severityCategory}:${bucket.bucketStart}`,
        groupKey: bucket.serviceIdentity,
        groupLabel: bucket.serviceName || 'Unnamed service',
        timeMs: nsStringToMs(bucket.bucketStart),
        count: bucket.logCount,
        errorCount: bucket.errorCount,
        color: traceServiceColor(bucket.serviceName, themeSignal.value),
        yCategory: bucket.severityCategory,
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
          colorIdentity: serviceColorIdentity(item.bucket.serviceName),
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
      : displayed?.window.startTime !== null &&
          displayed?.window.startTime !== undefined
        ? Number(displayed.window.startTime / 1_000_000n)
        : null
  )
  const overviewEndMs = $derived(
    displayedOverview?.endTime
      ? nsStringToMs(displayedOverview.endTime)
      : displayed?.window.endTime !== null &&
          displayed?.window.endTime !== undefined
        ? Number(displayed.window.endTime / 1_000_000n)
        : null
  )
  const hasActiveQuery = $derived(
    Boolean(displayed?.query?.predicate || displayed?.text?.trim())
  )
  const overviewHasBuckets = $derived(
    (displayedOverview?.buckets.length ?? 0) > 0
  )
  const hasStoredLogs = $derived(
    Math.max(baselineLogCount, polledLogCount, total ?? 0) > 0 ||
      overviewHasBuckets
  )
  const canToggleOverview = $derived(
    overviewHasBuckets ||
      hasActiveQuery ||
      Boolean(overviewRead.error) ||
      (displayedOverview !== null && hasStoredLogs)
  )
  const showOverview = $derived(overviewOpen && canToggleOverview)
  const overviewEmptyMessage = $derived(
    hasActiveQuery
      ? 'No logs match this query and time range.'
      : 'No logs in this time range.'
  )

  function handleZoomRange(startMs: number, endMs: number) {
    if (endMs > startMs) {
      timeContext.setSelection({ type: 'custom', start: startMs, end: endMs })
    }
  }

  function formatLogBubbleLabel(datum: LogsBubbleDatum): string {
    const { bucket } = datum
    const service = bucket.serviceNamespace
      ? `${bucket.serviceName || 'Unnamed service'} (${bucket.serviceNamespace})`
      : bucket.serviceName || 'Unnamed service'
    const formatted = formatDateTimeMs(datum.timeMs, timeContext.tz)
    const errText =
      bucket.errorCount > 0
        ? `, ${bucket.errorCount.toLocaleString()} ${bucket.errorCount === 1 ? 'error' : 'errors'}`
        : ''
    return `${service}, ${bucket.severityCategory} at ${formatted.dateTime} ${formatted.timezone}: ${bucket.logCount.toLocaleString()} ${bucket.logCount === 1 ? 'log' : 'logs'}${errText}`
  }

  $effect(() => {
    const names = page.items.map(log => log.serviceName).filter(Boolean)
    services = [...new Set([...untrack(() => services), ...names])]
  })

  $effect.pre(() => {
    const id = page.selectedID
    untrack(() => {
      detailFetcher.select(id, keyboardDetailID === id)
      keyboardDetailID = null
    })
  })

  $effect(() => {
    void listVersion
    const selected = page.selectedID
    const mounted = page.mounted
    const reading = displayed
    navigationRead.clearError()
    if (!mounted || !reading) {
      return
    }
    const request = untrack(() => ({
      window: reading.window,
      query: reading.query,
      sort: reading.sort,
    }))
    void navigationRead.load(
      signal =>
        telemetryAPI.getLogErrorNavigation(
          request.window.startTime,
          request.window.endTime,
          selected,
          request.query?.predicate ?? undefined,
          request.query?.limit ?? undefined,
          request.sort,
          signal
        ),
      result => {
        errorNavigation = result
      },
      {
        onError: () => {
          errorNavigation = null
        },
      }
    )
    return () => navigationRead.cancel()
  })

  function selectError(target: LogErrorTarget) {
    const number = Math.floor(target.offset / pageSize) + 1
    selectLog(target.logRef, true)
    if (number !== pageNumber) void fetchDisplayedPage(number, pageSize)
  }

  function selectLog(logRef: string, keyboard = false) {
    keyboardDetailID = keyboard ? logRef : null
    inspection = null
    page.selectItem(logRef, keyboard ? 'replace' : 'push')
  }

  function inspectLog(id: string, target: DetailFieldTarget) {
    keyboardDetailID = null
    inspection = { id, target: { ...target } }
    detailPanel.reveal()
    page.selectItem(id)
  }

  // The stable log ID does not retrigger the detail fetch when the list reloads.
  function handleRefresh() {
    queryWindow = null
    page.handleRefresh()
    detailFetcher.refresh()
  }

  function changePage(number: number) {
    if (number === pageNumber) return
    void fetchDisplayedPage(number, pageSize)
  }

  function changePageSize(size: number) {
    void fetchDisplayedPage(1, size)
  }

  async function fetchDisplayedPage(number: number, size: number) {
    const reading = displayed
    if (!reading) return
    await pagination.load(
      async signal => {
        const fetchPage = (number: number) =>
          telemetryAPI.searchLogPage(
            reading.window.startTime,
            reading.window.endTime,
            size,
            (number - 1) * size,
            reading.query?.predicate ?? undefined,
            reading.query?.limit ?? undefined,
            reading.sort,
            reading.columns,
            signal
          )
        let result = await fetchPage(number)
        signal.throwIfAborted()
        const lastPage = Math.max(1, Math.ceil(result.total / size))
        if (number > lastPage) {
          number = lastPage
          result = await fetchPage(number)
        }
        return result
      },
      result => {
        total = result.total
        pageNumber = number
        pageSize = size
        if (
          reading.text === submittedText &&
          reading.sort.field === page.sortColumn &&
          reading.sort.direction === page.sortDirection &&
          reading.window.startTime === queryWindow?.startTime &&
          reading.window.endTime === queryWindow?.endTime
        ) {
          requestedPage = number
        }
        page.publishItems(result.logs)
        listVersion++
      }
    )
  }

  function changeSort(column: LogSortColumn, direction: LogSortDirection) {
    requestedPage = 1
    page.handleSortChange(column, direction)
    void page.runListFetch()
  }

  async function handleDeleteLog(logRef: string) {
    actionError = null
    try {
      await telemetryAPI.deleteLogsByRefs(logRef)
      if (page.selectedID === logRef) {
        navigateToItem('logs', null, 'replace')
      }
      await page.runListFetch()
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Failed to delete log'
    }
  }

  async function handleDeleteAllLogs() {
    if (!confirmDeleteAll('log')) return
    actionError = null
    try {
      await telemetryAPI.clearLogs()
      navigateToItem('logs', null, 'replace')
      await page.runListFetch()
    } catch (err) {
      actionError = err instanceof Error ? err.message : 'Failed to delete logs'
    }
  }

  async function handleDeleteSelectedLogs() {
    if (!checkedIDs.length || deletingSelected || page.loading) return
    const ids = [...checkedIDs]
    deletingSelected = true
    actionError = null
    try {
      await telemetryAPI.deleteLogsByRefs(...ids)
      checkedIDs = []
      if (page.selectedID && ids.includes(page.selectedID))
        navigateToItem('logs', null, 'replace')
      await page.runListFetch()
    } catch (err) {
      actionError =
        err instanceof Error ? err.message : 'Failed to delete selected logs'
    } finally {
      deletingSelected = false
    }
  }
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
  {#snippet overviewNotice()}
    {#if overviewRead.error}
      <ErrorNotice
        surface="inset"
        message={overviewRead.error}
        onRetry={() => {
          const req = lastOverviewRequest
          void loadOverview(
            req?.startTime ?? null,
            req?.endTime ?? null,
            req?.query ?? null
          )
        }}
      />
    {/if}
  {/snippet}
  <OverviewSection open={showOverview} ariaLabel="Logs overview">
    {#if overviewItems.length === 0 && overviewRead.error}
      <ErrorNotice
        message={overviewRead.error}
        onRetry={() => {
          const req = lastOverviewRequest
          void loadOverview(
            req?.startTime ?? null,
            req?.endTime ?? null,
            req?.query ?? null
          )
        }}
      />
    {:else}
      <OverviewBubbleChart
        items={overviewItems}
        mode="categorical"
        categories={LOG_SEVERITY_CATEGORIES}
        height={210}
        legendGroups={overviewLegendGroups}
        startMs={overviewStartMs}
        endMs={overviewEndMs}
        ariaLabel="Logs severity overview"
        emptyMessage={overviewEmptyMessage}
        bind:hiddenGroupKeys={hiddenServiceIdentities}
        bind:hoveredGroupKey={hoveredServiceIdentity}
        onZoomRange={handleZoomRange}
        bubbleLabel={formatLogBubbleLabel}
        notice={overviewRead.error ? overviewNotice : undefined}
      >
        {#snippet tooltip(datum)}
          {@const formatted = formatDateTimeMs(datum.timeMs, timeContext.tz)}
          {@const bucket = datum.bucket}
          <div class="logs-tooltip__header">
            <span
              class="logs-tooltip__dot"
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
            {bucket.severityCategory} · {formatted.dateTime}
            {formatted.timezone}
          </div>
          <div class="text-xs text-base-content tabular-nums">
            {bucket.logCount.toLocaleString()}
            {bucket.logCount === 1 ? 'log' : 'logs'}
          </div>
          {#if bucket.errorCount > 0}
            <div class="text-xs text-error tabular-nums">
              {bucket.errorCount.toLocaleString()}
              {bucket.errorCount === 1 ? 'error' : 'errors'}
            </div>
          {/if}
        {/snippet}
      </OverviewBubbleChart>
    {/if}
  </OverviewSection>
{/snippet}

<PageLayout
  mainTitle="Logs"
  hideDrawer
  mainSurface="base"
  items={page.sortedItems}
  selectedID={page.selectedID}
  drawerID="signal-drawer"
  drawerLabel="Filters"
  onRefresh={() => void readGroup.refresh()}
  refreshPulse={page.refreshPulse}
  refreshAsideTip={page.refreshAsideTip}
  loading={listLoading}
  loadingRequestKey={`${page.requestKey}:${pageRequestKey}:${detailFetcher.requestKey}`}
  loadingMessage={detailFetcher.loading
    ? 'Loading selected log…'
    : listLoading
      ? 'Loading logs…'
      : undefined}
  itemKey={l => l.logRef}
  {navigationLeadingAfter}
  {overview}
>
  {#snippet drawerSearch()}
    <DrawerSearchPanel
      segment="search"
      signal="logs"
      onSearchReady={api => (page.searchEditorApi = api)}
      onQueryChange={(text, availableFields) => {
        query = text
        fields = availableFields
      }}
      onQuerySubmit={text => {
        if (text !== submittedText) {
          requestedPage = 1
          queryWindow = null
          submittedText = text
        }
      }}
      onSearchRequest={request => {
        submittedQuery = request
        void page.runListFetch()
      }}
    />
  {/snippet}

  {#snippet main()}
    {#if displayError}
      <ErrorNotice
        message={`Error: ${displayError}`}
        class="mt-[var(--layout-gap)] shrink-0"
      />
    {:else if importFailure}
      <ErrorNotice
        message={`Import issue in ${importFailure.fileName}.`}
        class="mt-[var(--layout-gap)] shrink-0"
      >
        {#snippet action()}
          <a href="/#{INGESTION_ISSUES_ID}" onclick={onViewIssue}>
            View issue
          </a>
        {/snippet}
      </ErrorNotice>
    {/if}
    <div class="logs-page__table">
      <LogTable
        {total}
        {pageNumber}
        {pageSize}
        {errorNavigation}
        {errorNavigationError}
        {errorNavigationLoading}
        onSelectError={selectError}
        logs={page.sortedItems}
        selectedID={page.selectedID}
        sortColumn={displayed?.sort.field ?? page.sortColumn}
        sortDirection={displayed?.sort.direction ?? page.sortDirection}
        loading={listLoading}
        loadingRequestKey={`${page.requestKey}:${pageRequestKey}`}
        onSelect={selectLog}
        onInspect={inspectLog}
        onSort={changeSort}
        {fields}
        bind:selectedColumns
        bind:selectionMode
        bind:checkedIDs
        selectionBusy={deletingSelected}
        onColumnsChange={() => void page.runListFetch()}
      >
        {#snippet filters()}<LogFilters
            {query}
            appliedQuery={displayed?.text ?? ''}
            {fields}
            {services}
            editor={page.searchEditorApi}
          />{/snippet}
      </LogTable>
    </div>
    <Pagination
      page={pageNumber}
      {pageSize}
      {total}
      loading={listLoading}
      onPage={changePage}
      onPageSize={changePageSize}
      onDeleteAll={handleDeleteAllLogs}
      {selectionMode}
      selectedCount={checkedIDs.length}
      deleting={deletingSelected}
      onDeleteSelected={handleDeleteSelectedLogs}
    />
  {/snippet}

  {#snippet detail()}
    <LogDetailPanel
      loading={detailFetcher.loading}
      error={page.selectedID ? (detailFetcher.error ?? '') : ''}
      log={selectedLog}
      bind:detailView
      fieldTarget={inspection?.id === selectedLog?.logRef
        ? inspection?.target
        : undefined}
    >
      {#snippet footer()}
        {#if selectedLog}
          {@const logRef = selectedLog.logRef}
          <SignalFooter label="log" onDelete={() => handleDeleteLog(logRef)} />
        {/if}
      {/snippet}
    </LogDetailPanel>
  {/snippet}
</PageLayout>

<style lang="postcss">
  @reference "../../app.css";

  .logs-page__table {
    @apply min-h-0 min-w-0 flex-1;
  }

  .logs-tooltip__header {
    @apply flex items-center gap-1.5;
    margin-bottom: 0.2rem;
  }

  .logs-tooltip__dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
