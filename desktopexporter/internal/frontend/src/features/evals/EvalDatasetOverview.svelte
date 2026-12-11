<script lang="ts">
  import type { Snippet } from 'svelte'
  import { untrack } from 'svelte'
  import PaneHeader from '@/components/shared/Layout/WorkspaceHeader.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import type { EvalDatasetOverview, EvalRunSummary } from '@/types/eval-types'
  import EvalParetoChart from './EvalParetoChart.svelte'
  import EvalHardestCasesTable from './EvalHardestCasesTable.svelte'
  import {
    buildParetoScatterData,
    type EvalOverviewDatasetScope,
    type EvalOverviewXMetric,
    type EvalOverviewYMetric,
  } from './eval-overview'

  type Props = {
    runs: readonly EvalRunSummary[]
    datasetScope: EvalOverviewDatasetScope
    overview: EvalDatasetOverview | null
    pending: boolean
    error: string | null
    runColors: ReadonlyMap<string, string>
    stagedRunIDs: readonly string[]
    selectedCaseKey: string | null
    right?: Snippet
    onSelectDataset: (dataset: string) => void
    onToggleStageRun: (runID: string) => void
    onInspectRun: (runID: string) => void
    onSelectCase: (canonicalCaseKey: string) => void
    onRetry?: () => void
  }

  let {
    runs,
    datasetScope,
    overview,
    pending,
    error,
    runColors,
    stagedRunIDs,
    selectedCaseKey,
    right,
    onSelectDataset,
    onToggleStageRun,
    onInspectRun,
    onSelectCase,
    onRetry,
  }: Props = $props()

  let yMetric = $state<EvalOverviewYMetric>('passPowK')
  let xMetric = $state<EvalOverviewXMetric>('cost')

  let scatter = $derived(
    buildParetoScatterData({
      runs,
      yMetric,
      xMetric,
      colorMap: runColors,
      summaryCostCurrency: overview?.summary.costCurrency ?? null,
    })
  )

  // Switch off Cost automatically only when currencies conflict cleanly once on entry.
  $effect(() => {
    if (
      scatter.hasMixedCurrencies &&
      untrack(() => xMetric) === 'cost' &&
      runs.some(r => r.duration !== null)
    ) {
      xMetric = 'duration'
    }
  })

  let headerBadges = $derived.by(() => {
    if (!overview && runs.length === 0) return []
    const runCount = overview?.summary.runCount ?? runs.length
    const caseCount = overview?.summary.distinctCaseCount ?? 0
    return [
      {
        label: `${runCount} ${runCount === 1 ? 'run' : 'runs'} · ${caseCount} ${caseCount === 1 ? 'case' : 'cases'}`,
      },
    ]
  })
</script>

<div class="eval-dataset-overview">
  <PaneHeader
    pill
    mode="title"
    title={datasetScope.title}
    badges={headerBadges}
    ariaLabel="Dataset overview"
    {right}
  >
    {#snippet titleTrailing()}
      {#if datasetScope.availableSwitchDatasets.length > 1}
        <FilterPopover
          label="Dataset scope"
          anchor="inward"
          showHeader={false}
          triggerClass="btn btn-xs chart-header-control rounded-full text-xs text-subtle font-normal"
        >
          {#snippet children(close)}
            <div class="filter-options">
              {#each datasetScope.availableSwitchDatasets as ds (ds)}
                <FilterOption
                  selected={datasetScope.activeDatasets.includes(ds)}
                  onclick={() => {
                    onSelectDataset(ds)
                    close()
                  }}
                >
                  <span>{ds}</span>
                </FilterOption>
              {/each}
            </div>
          {/snippet}
        </FilterPopover>
      {/if}
    {/snippet}
  </PaneHeader>

  {#if runs.length === 0 && !pending && !error}
    <div class="p-6 text-sm text-subtle">
      <p>No runs match the current search or dataset filter.</p>
    </div>
  {:else}
    <div class="eval-dataset-overview__scroll">
      <EvalParetoChart
        {scatter}
        {yMetric}
        {xMetric}
        {stagedRunIDs}
        onChangeYMetric={next => (yMetric = next)}
        onChangeXMetric={next => (xMetric = next)}
        {onToggleStageRun}
        {onInspectRun}
      />

      {#if error && !overview}
        <div
          class="flex items-center justify-between gap-2 px-4 py-3 text-sm text-error"
          role="alert"
        >
          <span>{error}</span>
          {#if onRetry}
            <button
              type="button"
              class="btn btn-ghost btn-xs font-normal"
              onclick={onRetry}
            >
              Retry
            </button>
          {/if}
        </div>
      {:else if pending && !overview}
        <div class="px-4 py-6">
          <LoadingStatus pending label="Loading dataset overview…" />
        </div>
      {:else if overview}
        {#if error}
          <div
            class="flex items-center justify-between gap-2 px-4 py-2 text-xs text-error"
            role="alert"
          >
            <span>{error}</span>
            {#if onRetry}
              <button
                type="button"
                class="btn btn-ghost btn-xs font-normal"
                onclick={onRetry}
              >
                Retry
              </button>
            {/if}
          </div>
        {/if}
        <EvalHardestCasesTable
          cases={overview.cases}
          {selectedCaseKey}
          currencyMode={scatter.currencyMode}
          {onSelectCase}
        />
      {/if}
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../app.css";

  .eval-dataset-overview {
    @apply flex min-h-0 flex-1 flex-col;
  }

  .eval-dataset-overview__scroll {
    @apply min-h-0 flex-1 overflow-y-auto;
  }
</style>
