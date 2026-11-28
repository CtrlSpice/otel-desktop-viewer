<script lang="ts">
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import { createLoadingNotice } from '@/components/shared/utils/loading-notice.svelte'
  import { evalAPI } from '@/features/evals/services/eval-service'
  import { onMount } from 'svelte'
  import { createReadGroup, createRead } from '@/services/reads'
  import SearchEditor from '@/components/shared/Search/SearchEditor.svelte'
  import { evalSearchDefinition } from '@/features/evals/search-fields'
  import type { ParsedSearchRequest } from '@/search/model'
  import PageLayout from '@/components/shared/Layout/PageLayout.svelte'
  import EvalDetailPlaceholder from '@/features/evals/Detail/EvalDetailPlaceholder.svelte'
  import PaneHeader from '@/components/shared/Layout/WorkspaceHeader.svelte'
  import DrawerSortControl from '@/components/shared/Drawer/DrawerSortControl.svelte'
  import ListHeaderControls from '@/components/shared/Search/ListHeaderControls.svelte'
  import {
    compareEvalExperiments,
    type EvalExperimentSort,
  } from '@/features/evals/Experiments/experiment-sort'
  import EvalExperimentSummary from '@/features/evals/Experiments/EvalExperimentSummary.svelte'
  import EvalOutcomeFilter from '@/features/evals/Experiments/EvalOutcomeFilter.svelte'
  import { toExperimentCard } from '@/features/evals/Experiments/experiment-summary'
  import {
    outcomeKey,
    readExperimentOutcomeFilter,
    experimentOutcomeOptions,
  } from '@/features/evals/Experiments/experiment-outcome-filter'
  import EvalResults from '@/features/evals/Results/EvalResults.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import DetailNav from '@/components/shared/Detail/DetailNav.svelte'
  import EvalDetail from '@/features/evals/Detail/EvalDetail.svelte'
  import EvalRowDetail from '@/features/evals/Detail/EvalRowDetail.svelte'
  import {
    projectPromptfooDataset,
    type EvalSourceDataset,
    type EvalSourceProjection,
  } from '@/features/evals/Source/promptfoo-adapter'
  import {
    evalSourceFieldCopy,
    evalSourceExperimentCopy,
  } from '@/features/evals/Source/eval-source-copy'
  import { telemetryAPI } from '@/services/telemetry-service'
  import {
    buildEvalOutline,
    type EvalOutlineRow,
  } from '@/features/evals/Results/eval-outline'
  import { groupResults } from '@/features/evals/Results/group-results'
  import type { ResultSort } from '@/features/evals/Results/sort-results'
  import {
    indexEvalTraces,
    projectEvalTraceEvidence,
  } from '@/features/evals/Telemetry/eval-traces'
  import { exampleExperiments } from '@/features/evals/examples'
  import { loadEvalExperimentSource } from '@/features/evals/services/eval-experiment-source'
  import type {
    EvalExperimentSearch,
    EvalExperimentSearchPage,
    EvalStoredExperimentSummary,
  } from '@/features/evals/services/eval-experiment-types'
  import type { EvalExperimentCardData } from '@/features/evals/Experiments/experiment-summary'
  import { getRouteContext } from '@/contexts/route-context.svelte'
  import { navigate, buildSearch, withQueryPatch } from '@/route'
  import { INGESTION_ISSUES_ID } from '@/components/shared/Import/IngestionIssues.svelte'
  import type { ImportFailure } from '@/types/import-types'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import type { LogData, TraceData } from '@/types/api-types'
  import type { EvalExperiment, EvalView } from '@/features/evals/model'
  import { onEvalExperimentsChanged } from '@/services/files/import-service'
  import { evalQuery } from '@/features/evals/eval-query'
  import type { EvalRequestStatus } from '@/features/evals/eval-request-state'

  let {
    importFailure = null,
    onViewIssue,
  }: {
    importFailure?: ImportFailure | null
    onViewIssue?: (event: MouseEvent) => void
  } = $props()
  const route = getRouteContext()
  createReadGroup()
  const listRead = createRead<void>({
    errorMessage: 'Could not load experiments.',
  })
  const pagination = createRead<EvalExperimentSearchPage>({
    errorMessage: 'Could not load more experiments.',
  })
  const experimentRead = createRead<{
    summary: EvalStoredExperimentSummary
    source: EvalSourceDataset
    projected: EvalSourceProjection
    experiment: EvalExperiment
  }>({ errorMessage: 'Could not load this experiment.' })
  const query = $derived(evalQuery(route.route.query))
  const selectedExperimentID = $derived(query.experiment)
  const outcomeQuery = $derived(query.outcomes)
  let searchRequest = $state<ParsedSearchRequest | null | undefined>()
  const resultLimit = $derived(searchRequest?.limit ?? Infinity)
  $effect(() => {
    if (buildSearch(query) !== buildSearch(route.route.query))
      navigate(`/evals${buildSearch(query)}`, 'replace')
  })
  const exampleMode = $derived(query.preview === 'examples')
  const databaseMode = $derived(!exampleMode)
  const localExperiments = $derived(exampleMode ? exampleExperiments : [])
  let storedExperiments = $state<EvalStoredExperimentSummary[]>([])
  let storedFacets = $state<EvalStoredExperimentSummary['outcomes']>([])
  let experimentListHasMore = $state(false)
  const experimentListLoading = $derived(listRead.pending)
  const experimentListLoadingMore = $derived(pagination.pending)
  const experimentListError = $derived(listRead.error ?? '')
  const moreExperimentsError = $derived(pagination.error ?? '')
  let experimentListRevision = $state(0)
  const experimentListRequestKey = $derived(listRead.requestKey)
  const moreExperimentsRequestKey = $derived(pagination.requestKey)
  let displayedListRequest:
    { query: EvalExperimentSearch; limit: number } | undefined
  function cancelPagination() {
    pagination.clear()
  }
  let experimentIndexing = $state<EvalExperimentSearchPage['indexing']>({
    remaining: 0,
    unsupported: 0,
    empty: 0,
    issues: [],
    hasMoreIssues: false,
  })
  onMount(() => onEvalExperimentsChanged(() => (experimentListRevision += 1)))

  function storedExperimentCard(
    experiment: EvalStoredExperimentSummary
  ): EvalExperimentCardData {
    return {
      id: experiment.id,
      name: experiment.name,
      evaluation: experiment.evaluation,
      source: experiment.source,
      state: experiment.state,
      stateReason: experiment.stateReason,
      startedAt: experiment.startedAt ?? undefined,
      pauseReason: undefined,
      outcomes: experiment.outcomes,
      outcomeLabel: experiment.assessmentName,
      resultCount: experiment.resultCount,
    }
  }

  function requestedOutcomes(value: string | undefined): string[] {
    if (!value) return []
    try {
      const parsed: unknown = JSON.parse(value)
      return Array.isArray(parsed)
        ? parsed.filter((item): item is string => typeof item === 'string')
        : []
    } catch {
      return []
    }
  }

  const localExperimentCards = $derived(localExperiments.map(toExperimentCard))
  const databaseExperimentCards = $derived(
    storedExperiments.map(storedExperimentCard)
  )
  const outcomeOptions = $derived(
    databaseMode
      ? storedFacets.map(part => ({ ...part, key: part.key }))
      : experimentOutcomeOptions(localExperimentCards)
  )
  const selectedOutcomes = $derived(
    readExperimentOutcomeFilter(query.outcomes, outcomeOptions)
  )
  const filteredLocalExperiments = $derived(
    selectedOutcomes.length
      ? localExperimentCards.filter(item =>
          item.outcomes.some(part =>
            selectedOutcomes.includes(outcomeKey(part))
          )
        )
      : localExperimentCards
  )
  const experimentSort: EvalExperimentSort = $derived(
    query.esort === 'name' ? 'name' : 'started'
  )
  const experimentSortDirection = $derived(
    query.edir === 'asc' ? 'asc' : 'desc'
  )
  const visibleExperiments = $derived(
    databaseMode
      ? databaseExperimentCards
      : [...filteredLocalExperiments].sort((a, b) =>
          compareEvalExperiments(a, b, experimentSort, experimentSortDirection)
        )
  )
  let storedExperimentSummary = $state<EvalStoredExperimentSummary>()
  let storedExperiment = $state<EvalExperiment>()
  let storedExperimentSource = $state<EvalSourceDataset>()
  let storedExperimentProjection = $state<EvalSourceProjection>()
  const storedExperimentLoading = $derived(experimentRead.pending)
  const storedExperimentRequestKey = $derived(experimentRead.requestKey)
  const storedExperimentError = $derived(experimentRead.error ?? '')
  const loadingNotice = createLoadingNotice(
    () => storedExperimentLoading,
    () => storedExperimentRequestKey
  )
  const loadingMoreNotice = createLoadingNotice(
    () => experimentListLoadingMore,
    () => moreExperimentsRequestKey
  )

  const localExperiment = $derived(
    localExperiments.find(item => item.id === query.experiment) ??
      localExperiments[0]
  )
  const experiment = $derived(databaseMode ? storedExperiment : localExperiment)
  const selectionPending = $derived(
    databaseMode &&
      Boolean(selectedExperimentID) &&
      experiment?.id !== selectedExperimentID
  )
  // Keep the displayed row with its experiment until the next source is ready.
  let displayedSelection = $state<{ result?: string; row?: string }>({})
  $effect(() => {
    if (!selectionPending)
      displayedSelection = { result: query.result, row: query.row }
  })
  const sourceCopy = $derived.by(() => {
    if (
      databaseMode &&
      storedExperimentSource &&
      storedExperimentProjection?.status === 'supported'
    )
      return evalSourceFieldCopy(
        storedExperimentSource.payload,
        storedExperimentProjection.rows
      )
  })
  const experimentCopy = $derived.by(() => {
    if (
      databaseMode &&
      storedExperimentSummary &&
      storedExperimentSource &&
      storedExperimentProjection?.status === 'supported'
    ) {
      const copy = evalSourceExperimentCopy(
        storedExperimentSource,
        storedExperimentProjection.experimentSources
      )
      return (
        _experimentID: string,
        field: 'name' | 'evaluation' | 'source' | 'prompt'
      ) => copy(storedExperimentSummary!.adapterExperimentID, field)
    }
  })
  const result = $derived(
    experiment?.results.find(item => item.id === displayedSelection.result)
  )
  let resolvedRow = $state.raw<EvalOutlineRow>()
  let traceViews = $state.raw<TraceData[]>([])
  let toolLogs = $state.raw<LogData[]>([])
  let telemetryStatus = $state.raw<ReadonlyMap<string, EvalRequestStatus>>(
    new Map()
  )
  const telemetryLoading = $derived(
    [...telemetryStatus.values()].some(status => status === 'pending')
  )
  const telemetryNodes = $derived(indexEvalTraces(traceViews).nodes)
  const detailExperiment = $derived(
    experiment
      ? projectEvalTraceEvidence(
          experiment,
          indexEvalTraces(traceViews),
          toolLogs
        )
      : undefined
  )
  let evalView = $state<EvalView>('results')
  let resultDisclosure = $state<Record<string, Record<string, boolean>>>({})
  let resultSorts = $state<Record<string, ResultSort | undefined>>({})
  const fallbackOutline = $derived(
    experiment
      ? buildEvalOutline(
          groupResults(experiment.results, experiment.results),
          experiment,
          indexEvalTraces([])
        )
      : []
  )
  const detailRowID = $derived(
    displayedSelection.row ??
      (result
        ? (fallbackOutline.find(
            row => row.kind === 'case' && row.result?.id === result.id
          )?.id ?? `result/${result.id}`)
        : experiment
          ? `experiment/${experiment.id}`
          : undefined)
  )
  const selectedRow = $derived(
    detailRowID && resolvedRow?.id === detailRowID
      ? resolvedRow
      : detailRowID
        ? fallbackOutline.find(row => row.id === detailRowID)
        : undefined
  )
  const results = $derived.by(() => {
    if (!experiment) return []
    return experiment.results
  })
  const selectedIndex = $derived(
    results.findIndex(item => item.id === result?.id)
  )
  const selectedExperimentIndex = $derived(
    visibleExperiments.findIndex(
      item => item.id === (query.experiment ?? experiment?.id)
    )
  )
  $effect(() => {
    const enabled = databaseMode
    const request = searchRequest
    const cap = resultLimit
    const outcomes = requestedOutcomes(outcomeQuery)
    const sort = experimentSort
    const direction = experimentSortDirection
    void experimentListRevision
    if (!enabled || request === undefined) {
      cancelPagination()
      return
    }
    const search: EvalExperimentSearch = {
      criteria: request?.predicate,
      outcomes,
      sort,
      direction,
      limit: Math.min(100, cap),
      offset: 0,
    }
    void listRead.load(async (signal, publish) => {
      let page: EvalExperimentSearchPage
      do {
        signal.throwIfAborted()
        page = await evalAPI.searchEvalExperiments(search, signal)
        publish(() => {
          cancelPagination()
          displayedListRequest = { query: search, limit: cap }
          storedExperiments = page.experiments
          storedFacets = page.facets
          experimentListHasMore = page.hasMore && page.experiments.length < cap
          experimentIndexing = page.indexing
        })
      } while (page.indexing.remaining > 0)
    })
    return () => listRead.cancel()
  })

  $effect(() => {
    const enabled = databaseMode
    const id = selectedExperimentID
    experimentRead.clearError()
    if (!enabled || !id) return
    void experimentRead.load(
      async signal => {
        const { summary, source } = await loadEvalExperimentSource(id, signal)
        signal.throwIfAborted()
        const projected = projectPromptfooDataset(source)
        if (projected.status !== 'supported') throw new Error(projected.reason)
        const projectedExperiment = projected.experiments.find(
          item => item.id === summary.adapterExperimentID
        )
        if (!projectedExperiment)
          throw new Error(
            'The selected experiment was not found in its source rows.'
          )
        const experiment = {
          ...projectedExperiment,
          id: summary.id,
          name: summary.name,
          evaluation: summary.evaluation,
          source: summary.source,
          state: summary.state,
          stateReason: summary.stateReason,
          pauseReason: undefined,
          startedAt: summary.startedAt ?? undefined,
        }
        return { summary, source, projected, experiment }
      },
      reading => {
        storedExperimentSummary = reading.summary
        storedExperimentSource = reading.source
        storedExperimentProjection = reading.projected
        storedExperiment = reading.experiment
      }
    )
    return () => experimentRead.cancel()
  })

  $effect(() => {
    void experiment?.id
    resolvedRow = undefined
    traceViews = []
    toolLogs = []
    telemetryStatus = new Map()
  })

  // Store the first available experiment identity so reload/share preserves selection.
  $effect(() => {
    if (query.experiment) return
    if (databaseMode) {
      if (!experimentListLoading && storedExperiments[0])
        update({ experiment: storedExperiments[0].id }, true)
    } else if (experiment) update({ experiment: experiment.id }, true)
  })

  function update(changes: Record<string, string | null>, replace = false) {
    navigate(
      `/evals${buildSearch(withQueryPatch(query, changes))}`,
      replace ? 'replace' : 'push'
    )
  }
  function selectExperiment(id: string) {
    detailPanel.reveal()
    update({ experiment: id, result: null, row: null })
  }
  function showDetail(result: string | null) {
    if (!experiment) return
    detailPanel.reveal()
    update({ experiment: experiment.id, result: result, row: null })
  }
  function selectRow(row: EvalOutlineRow) {
    if (!experiment) return
    detailPanel.reveal()
    update({
      experiment: experiment.id,
      result: row.result?.id ?? null,
      row: row.kind === 'result' ? null : row.id,
    })
  }
  function selectIndex(index: number) {
    const item = results[index]
    if (item) showDetail(item.id)
  }
  function selectExperimentIndex(index: number) {
    const item = visibleExperiments[index]
    if (item) selectExperiment(item.id)
  }
  async function loadMoreExperiments() {
    const source = displayedListRequest
    if (
      !databaseMode ||
      !source ||
      !experimentListHasMore ||
      experimentListLoadingMore
    )
      return
    await pagination.load(
      signal =>
        evalAPI.searchEvalExperiments(
          {
            ...source.query,
            limit: Math.min(100, source.limit - storedExperiments.length),
            offset: storedExperiments.length,
          },
          signal
        ),
      page => {
        const seen = new Set(storedExperiments.map(item => item.id))
        storedExperiments = [
          ...storedExperiments,
          ...page.experiments.filter(item => !seen.has(item.id)),
        ]
        storedFacets = page.facets
        experimentListHasMore =
          page.hasMore && storedExperiments.length < source.limit
        experimentIndexing = page.indexing
      }
    )
  }
</script>

<PageLayout
  mainTitle="Evals"
  mainSurface="base"
  items={visibleExperiments}
  selectedID={selectedExperimentID ?? experiment?.id ?? null}
  loading={databaseMode && experimentListLoading && !visibleExperiments.length}
  drawerID="signal-drawer"
  drawerLabel="Evals"
  itemKey={item => item.id}
>
  {#snippet drawerSearch()}
    <SearchEditor
      definition={evalSearchDefinition}
      variant="drawer"
      onSearchRequest={request => {
        searchRequest = request
      }}
    />
  {/snippet}
  {#snippet drawerControls()}
    <ListHeaderControls label="Experiment controls">
      {#snippet sort()}
        <DrawerSortControl
          options={[
            { value: 'started', label: 'Started' },
            { value: 'name', label: 'Experiment name' },
          ]}
          value={experimentSort}
          direction={experimentSortDirection}
          onchange={(esort, edir) => update({ esort, edir })}
        />
      {/snippet}
      {#snippet filters()}
        <EvalOutcomeFilter
          options={outcomeOptions}
          selected={selectedOutcomes}
          onchange={keys =>
            update({ outcomes: keys.length ? JSON.stringify(keys) : null })}
        />
      {/snippet}
    </ListHeaderControls>
  {/snippet}
  {#snippet itemSnippet(item, selected)}
    <EvalExperimentSummary
      experiment={item}
      {selected}
      onclick={selectExperiment}
    />
  {/snippet}
  {#snippet drawerFooter()}
    <LoadingStatus
      pending={databaseMode &&
        experimentListLoading &&
        visibleExperiments.length > 0}
      requestKey={experimentListRequestKey}
      label="Loading experiments…"
      class="block px-3 py-2 text-sm text-subtle"
    />
    <div class="flex justify-center">
      <DetailNav
        index={selectedExperimentIndex}
        total={visibleExperiments.length}
        label="experiment"
        onFirst={() => selectExperimentIndex(0)}
        onPrev={() => selectExperimentIndex(selectedExperimentIndex - 1)}
        onNext={() => selectExperimentIndex(selectedExperimentIndex + 1)}
        onLast={() => selectExperimentIndex(visibleExperiments.length - 1)}
      />
    </div>
    {#if (databaseMode && (experimentIndexing.remaining || experimentIndexing.unsupported || experimentIndexing.empty || experimentListHasMore)) || experimentListError || moreExperimentsError}
      <div class="flex min-w-0 flex-col px-2 py-1 text-sm">
        <LoadingStatus
          pending={databaseMode && experimentIndexing.remaining > 0}
          label={`Indexing saved evaluations… [${experimentIndexing.remaining}]`}
          class="block px-2 py-1 text-subtle"
        />
        {#if databaseMode && (experimentIndexing.unsupported || experimentIndexing.empty)}<p
            class="px-2 py-1 text-subtle"
          >
            {experimentIndexing.unsupported} unsupported · {experimentIndexing.empty}
            empty
          </p>{/if}
        {#if experimentListError}<p class="px-2 py-1" role="alert">
            {experimentListError}
          </p>{/if}
        {#if moreExperimentsError}<p class="px-2 py-1" role="alert">
            {moreExperimentsError}
          </p>{/if}
        {#if databaseMode && experimentListHasMore}<button
            type="button"
            class="btn btn-ghost btn-sm w-full font-normal"
            disabled={experimentListLoadingMore}
            onclick={loadMoreExperiments}
          >
            {loadingMoreNotice.visible
              ? 'Loading experiments…'
              : 'Load more experiments'}
          </button>{/if}
      </div>
    {/if}
  {/snippet}
  {#snippet main()}
    {#if importFailure}<div class="alert alert-error">
        Import issue in {importFailure.fileName}.
        <a class="link" href={`/#${INGESTION_ISSUES_ID}`} onclick={onViewIssue}>
          View issue
        </a>
      </div>{/if}
    {#if experiment}
      <div
        class="flex min-h-0 flex-1 flex-col"
        aria-busy={databaseMode && storedExperimentLoading}
      >
        <EvalResults
          bind:viewKey={evalView}
          bind:disclosure={resultDisclosure}
          bind:sorts={resultSorts}
          {experiment}
          {results}
          selectedID={result?.id}
          selectedRowID={detailRowID}
          onSelect={selectRow}
          onResolveSelection={row => (resolvedRow = row)}
          onTraceViews={(traces, _loading, logs, status) => {
            traceViews = traces
            toolLogs = logs
            telemetryStatus = status
          }}
        >
          {#snippet loadingStatus()}
            {#if databaseMode && storedExperimentLoading && loadingNotice.visible}
              <span class="truncate text-sm text-subtle" role="status">
                Loading experiment… Showing {experiment.name} until it is ready.
              </span>
            {:else if databaseMode && storedExperimentError}
              <span class="truncate text-sm" role="alert">
                {storedExperimentError} Still showing {experiment.name}.
              </span>
            {/if}
          {/snippet}
        </EvalResults>
        {#if !results.length}<p class="p-6 text-sm text-subtle">
            No results recorded for this experiment.
          </p>{/if}
      </div>
    {:else if databaseMode && storedExperimentLoading}
      <PaneHeader
        pill
        mode="title"
        title={storedExperimentSummary?.name ?? 'Evals'}
      />
      <LoadingStatus
        pending={storedExperimentLoading}
        requestKey={storedExperimentRequestKey}
        label="Loading experiment…"
        class="p-3 text-sm text-subtle"
      />
    {:else if databaseMode && storedExperimentError}
      <PaneHeader
        pill
        mode="title"
        title={storedExperimentSummary?.name ?? 'Evals'}
      />
      <p class="p-3 text-sm" role="alert">{storedExperimentError}</p>
    {:else if experimentListLoading}
      <LoadingStatus
        pending={experimentListLoading}
        requestKey={experimentListRequestKey}
        label="Loading evals…"
        class="m-[var(--layout-gap)] px-4 py-12 text-center text-subtle"
      />
    {:else if !experimentListError}
      <div class="m-[var(--layout-gap)] px-4 py-12 text-center text-subtle">
        <p>No evals found</p>
        <p class="mt-2 text-sm">
          Import an evaluation file or clear the search and filters
        </p>
      </div>
    {/if}
  {/snippet}
  {#snippet detail()}
    {#if experiment}
      {@const rowDetails = selectedRow && selectedRow.kind !== 'experiment'}
      <div
        class="flex min-h-0 flex-1 flex-col"
        aria-busy={databaseMode && storedExperimentLoading}
      >
        <div
          class="min-h-0 flex-1 flex-col"
          class:flex={!!rowDetails}
          class:hidden={!rowDetails}
        >
          {#if fallbackOutline[0]}<EvalRowDetail
              experiment={detailExperiment ?? experiment}
              row={selectedRow ?? fallbackOutline[0]}
              {sourceCopy}
              mode={evalView}
              {telemetryNodes}
              {telemetryLoading}
              {telemetryStatus}
            />{/if}
        </div>
        <div
          class="min-h-0 flex-1 flex-col"
          class:flex={!rowDetails}
          class:hidden={!!rowDetails}
        >
          <EvalDetail
            experiment={detailExperiment ?? experiment}
            row={selectedRow?.kind === 'experiment' ? selectedRow : undefined}
            storedSummary={databaseMode ? storedExperimentSummary : undefined}
            {experimentCopy}
            {telemetryNodes}
            {telemetryLoading}
            {telemetryStatus}
          />
        </div>
      </div>
    {:else}
      <EvalDetailPlaceholder />
    {/if}
  {/snippet}
  {#snippet pageFooter()}
    <SignalFooter
      index={selectedIndex}
      total={results.length}
      label="result"
      onFirst={() => selectIndex(0)}
      onPrev={() => selectIndex(selectedIndex - 1)}
      onNext={() => selectIndex(selectedIndex + 1)}
      onLast={() => selectIndex(results.length - 1)}
    />
  {/snippet}
</PageLayout>
