<script lang="ts">
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import EvalParetoChart from '@/features/evals/EvalParetoChart.svelte'
  import EvalFamilyIcon from '@/features/evals/EvalFamilyIcon.svelte'
  import { assignEvalRunColors } from '@/features/evals/eval-compare'
  import {
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatEvalCompactDuration,
    formatEvalCost,
    formatEvalPercent,
    formatEvalTokens,
  } from '@/features/evals/eval-format'
  import {
    buildOverviewLegendModel,
    buildParetoScatterData,
    filterOverviewRunsByLegend,
    resolveLegendFamilyClick,
    resolveOverviewCurrencyMode,
    runYMetricValue,
    type EvalOverviewXMetric,
    type EvalOverviewXScaleMode,
    type EvalOverviewYMetric,
  } from '@/features/evals/eval-overview'
  import { floatingTooltip } from '@/features/evals/floating-tooltip'
  import { themeSignal } from '@/state/theme.svelte'
  import type { EvalRunSummary } from '@/types/eval-types'
  import { decodeEvalRunSummariesBase64 } from './decode-arrow'
  import McpEvalDetail, {
    type EvalDetailIdentifier,
    type EvalDetailStat,
  } from './McpEvalDetail.svelte'
  import type { EvalParetoBlockData, EvalParetoOverlay } from './types'

  type Props = {
    data: EvalParetoBlockData
    overlay?: EvalParetoOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onFetchArrowFrame,
    onToggleAttachContext,
  }: Props = $props()

  let allRuns = $state.raw<EvalRunSummary[]>([])
  let decodeError = $state('')
  let loadingFrames = $state(false)

  let yMetric = $state<EvalOverviewYMetric>('passPowK')
  let xMetric = $state<EvalOverviewXMetric>('cost')
  let xScaleMode = $state<EvalOverviewXScaleMode | null>(null)
  let hiddenFamilies = $state<Set<string>>(new Set())
  let hoveredLegendFamilyKey = $state<string | null>(null)
  let selectedRunID = $state<string | null>(null)

  function pickDefaultXMetric(
    runs: readonly EvalRunSummary[]
  ): EvalOverviewXMetric {
    const currencyMode = resolveOverviewCurrencyMode(runs)
    const hasCost =
      currencyMode.kind !== 'mixed' &&
      runs.some(run => run.cost !== null && Number.isFinite(run.cost))
    if (hasCost) return 'cost'
    if (runs.some(run => run.totalTokens !== null && run.totalTokens >= 0n)) {
      return 'tokens'
    }
    return 'duration'
  }

  $effect(() => {
    const current = data
    const requestedY = overlay?.yMetric
    const requestedX = overlay?.xMetric
    const requestedScale = overlay?.xScaleMode ?? null
    decodeError = ''
    hiddenFamilies = new Set()
    hoveredLegendFamilyKey = null
    selectedRunID = null
    xScaleMode = requestedScale

    let cancelled = false

    async function load() {
      loadingFrames = true
      try {
        let frameBase64 = current.runsFrame ?? ''
        if (
          !frameBase64 &&
          current.encoding === 'arrow-handle' &&
          current.runsHandleId &&
          onFetchArrowFrame
        ) {
          frameBase64 = await onFetchArrowFrame(current.runsHandleId)
        }
        if (cancelled) return
        if (!frameBase64) {
          allRuns = []
          decodeError = 'Eval summary Arrow frame is unavailable.'
          return
        }
        const decoded = decodeEvalRunSummariesBase64(frameBase64)
        let scoped = decoded
        if (current.runIds && current.runIds.length > 0) {
          const allowed = new Set(current.runIds)
          const filtered: EvalRunSummary[] = []
          for (const run of decoded) {
            if (allowed.has(run.id)) filtered.push(run)
          }
          scoped = filtered
        }
        allRuns = scoped
        yMetric = requestedY ?? 'passPowK'
        xMetric = requestedX ?? pickDefaultXMetric(scoped)
      } catch (err) {
        if (!cancelled) {
          allRuns = []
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

  const currencyMode = $derived(resolveOverviewCurrencyMode(allRuns))

  const displayNames = $derived(evalRunDisplayNames(allRuns))

  const headerTitle = $derived.by(() => {
    if (stackTitle) return stackTitle
    const seen = new Set<string>()
    const datasets: string[] = []
    const source =
      data.datasets && data.datasets.length > 0
        ? data.datasets
        : allRuns.map(run => run.dataset)
    for (const raw of source) {
      const trimmed = raw.trim()
      if (!trimmed || seen.has(trimmed)) continue
      seen.add(trimmed)
      datasets.push(trimmed)
    }
    if (datasets.length === 1) return datasets[0]!
    if (datasets.length > 1) return datasets.join(', ')
    return 'Evaluation overview'
  })

  const runCountLabel = $derived(
    allRuns.length === 1 ? '[1 run]' : `[${allRuns.length} runs]`
  )

  const runColors = $derived.by(() => {
    const ids = allRuns.map(run => run.id)
    const models = new Map<string, string | null>(
      allRuns.map(run => [run.id, run.model])
    )
    return assignEvalRunColors(ids, themeSignal.value, models)
  })

  const legendModel = $derived(
    buildOverviewLegendModel({
      runs: allRuns,
      yMetric,
      runColors,
      theme: themeSignal.value,
    })
  )

  const visibleRuns = $derived(
    filterOverviewRunsByLegend(allRuns, {
      hiddenFamilies,
      reasoningLevels: new Set(),
      promptVariants: new Set(),
    })
  )

  const scatter = $derived(
    buildParetoScatterData({
      runs: visibleRuns,
      yMetric,
      xMetric,
      colorMap: runColors,
      theme: themeSignal.value,
    })
  )

  const highlightRunIDs = $derived(overlay?.highlightRunIds ?? [])
  const compareMode = $derived(
    highlightRunIDs.length > 0 || Boolean(overlay?.baseRunId)
  )
  const comparedRunIDs = $derived.by(() => {
    const ids: string[] = []
    if (overlay?.baseRunId) {
      ids.push(overlay.baseRunId)
    }
    for (const id of highlightRunIDs) {
      if (!ids.includes(id)) ids.push(id)
    }
    return ids
  })

  const selectedRun = $derived(
    selectedRunID
      ? (allRuns.find(run => run.id === selectedRunID) ?? null)
      : null
  )

  const selectedContextKey = $derived(
    selectedRun ? `eval-run:${selectedRun.id}` : ''
  )

  const selectedDisplayName = $derived(
    selectedRun ? (displayNames.get(selectedRun.id) ?? selectedRun.name) : ''
  )

  const selectedStats = $derived.by((): EvalDetailStat[] => {
    if (!selectedRun) return []
    const rows: EvalDetailStat[] = []
    if (scatter.hasRepeats) {
      const passPowK = runYMetricValue(selectedRun, 'passPowK')
      const passAt1 = runYMetricValue(selectedRun, 'passAt1')
      const passAtK = runYMetricValue(selectedRun, 'passAtK')
      if (passPowK !== null) {
        rows.push({ label: 'Pass^k', value: formatEvalPercent(passPowK) })
      }
      if (passAt1 !== null) {
        rows.push({ label: 'Pass@1', value: formatEvalPercent(passAt1) })
      }
      if (passAtK !== null) {
        rows.push({ label: 'Pass@k', value: formatEvalPercent(passAtK) })
      }
    } else {
      const passRate = runYMetricValue(selectedRun, 'passPowK')
      if (passRate !== null) {
        rows.push({ label: 'Pass rate', value: formatEvalPercent(passRate) })
      }
    }
    if (selectedRun.caseCount > 0) {
      rows.push({
        label: 'Cases',
        value: selectedRun.hasPassRule
          ? `${selectedRun.passedCount}/${selectedRun.caseCount}`
          : String(selectedRun.caseCount),
      })
    }
    if (selectedRun.cost !== null && Number.isFinite(selectedRun.cost)) {
      rows.push({
        label: 'Cost',
        value: formatEvalCost(
          selectedRun.cost,
          selectedRun.costCurrency,
          currencyMode
        ),
      })
    }
    if (selectedRun.totalTokens !== null) {
      rows.push({
        label: 'Tokens',
        value: formatEvalTokens(selectedRun.totalTokens),
      })
    }
    if (selectedRun.duration !== null) {
      rows.push({
        label: 'Duration',
        value: formatEvalCompactDuration(selectedRun.duration),
      })
    }
    return rows
  })

  const selectedIdentifiers = $derived.by((): EvalDetailIdentifier[] => {
    if (!selectedRun) return []
    return [{ label: 'runId', value: selectedRun.id }]
  })

  const selectedModel = $derived(
    selectedRun ? (evalRunModelQualifier(selectedRun) ?? undefined) : undefined
  )

  const effectiveHoveredLegendFamilyKey = $derived.by(() => {
    if (!hoveredLegendFamilyKey) return null
    if (hiddenFamilies.has(hoveredLegendFamilyKey)) return null
    const row = legendModel.families.find(
      candidate => candidate.key === hoveredLegendFamilyKey
    )
    if (!row || row.disabled) return null
    return hoveredLegendFamilyKey
  })

  function handleLegendFamilyClick(familyKey: string, additive = false) {
    const row = legendModel.families.find(
      candidate => candidate.key === familyKey
    )
    if (!row || row.disabled) return
    const next = resolveLegendFamilyClick(
      legendModel.families.map(candidate => candidate.key),
      hiddenFamilies,
      familyKey,
      { additive }
    )
    if (next.has(familyKey) && hoveredLegendFamilyKey === familyKey) {
      hoveredLegendFamilyKey = null
    }
    hiddenFamilies = next
  }

  function handleLegendFamilyEnter(row: {
    readonly key: string
    readonly disabled: boolean
  }) {
    if (row.disabled || hiddenFamilies.has(row.key)) return
    hoveredLegendFamilyKey = row.key
  }

  function handleLegendFamilyLeave(familyKey: string) {
    if (hoveredLegendFamilyKey === familyKey) {
      hoveredLegendFamilyKey = null
    }
  }

  function handleSelectRun(runID: string) {
    selectedRunID = selectedRunID === runID ? null : runID
  }

  function handleToggleAttach() {
    if (!selectedRun) return
    const lines = [`Eval run: ${selectedDisplayName}`]
    if (selectedRun.dataset) lines.push(`Dataset: ${selectedRun.dataset}`)
    if (selectedModel) lines.push(`Model: ${selectedModel}`)
    for (const stat of selectedStats) {
      lines.push(`${stat.label}: ${stat.value}`)
    }
    lines.push(`runId: ${selectedRun.id}`)
    onToggleAttachContext(
      selectedContextKey,
      selectedDisplayName,
      lines.join('\n')
    )
  }
</script>

{#snippet paretoLegend()}
  {#if legendModel.families.length > 0}
    <div class="eval-overview-legend" aria-label="Overview legend">
      <div
        class="eval-overview-legend__families"
        role="group"
        aria-label="Model families"
      >
        {#each legendModel.families as row (row.key)}
          {@const isVisible = !hiddenFamilies.has(row.key)}
          <div
            class="eval-overview-legend__family-item"
            class:eval-overview-legend__family-item--hidden={!row.disabled &&
              !isVisible}
            class:eval-overview-legend__family-item--disabled={row.disabled}
          >
            <button
              type="button"
              class="eval-overview-legend__family"
              class:eval-overview-legend__family--hidden={!row.disabled &&
                !isVisible}
              aria-pressed={isVisible}
              disabled={row.disabled}
              use:floatingTooltip={row.bestScoreText
                ? `${row.label} · best ${row.bestScoreText}`
                : row.label}
              onmouseenter={() => handleLegendFamilyEnter(row)}
              onmouseleave={() => handleLegendFamilyLeave(row.key)}
              onfocus={() => handleLegendFamilyEnter(row)}
              onblur={() => handleLegendFamilyLeave(row.key)}
              onclick={event =>
                handleLegendFamilyClick(
                  row.key,
                  event.metaKey || event.ctrlKey
                )}
            >
              <EvalFamilyIcon
                family={row.label}
                color={row.color}
                fallbackDot
                size={14}
                class="eval-overview-legend__glyph"
                dotClass="eval-overview-legend__dot"
              />
              <span class="eval-overview-legend__name">{row.label}</span>
              <span
                class="badge-count eval-overview-legend__count shrink-0 text-right text-xs tabular-nums"
              >
                [{row.runCount}]
              </span>
            </button>
          </div>
        {/each}
      </div>
    </div>
  {/if}
{/snippet}

<div class="mcp-eval-pareto-block">
  {#if loadingFrames}
    <p class="mcp-eval-pareto-block__state">Loading eval overview…</p>
  {:else if decodeError}
    <p class="mcp-eval-pareto-block__state text-papaya" role="alert">
      {decodeError}
    </p>
  {:else if allRuns.length === 0}
    <p class="mcp-eval-pareto-block__state">No evaluation runs available.</p>
  {:else}
    <PaneHeader
      pill
      mode="title"
      title={headerTitle}
      ariaLabel="Evaluation Pareto overview"
      badges={[{ label: runCountLabel }]}
    />
    <div class="mcp-eval-pareto-block__chart">
      <EvalParetoChart
        {scatter}
        {yMetric}
        {xMetric}
        {xScaleMode}
        {compareMode}
        activeRunID={compareMode ? null : selectedRunID}
        activeRingRunID={selectedRunID}
        compareBaseRunID={compareMode ? (overlay?.baseRunId ?? null) : null}
        comparedRunIDs={compareMode ? comparedRunIDs : []}
        hoveredFamilyKey={effectiveHoveredLegendFamilyKey}
        filteredByLegend={hiddenFamilies.size > 0}
        legend={paretoLegend}
        onChangeYMetric={next => (yMetric = next)}
        onChangeXMetric={next => (xMetric = next)}
        onChangeXScaleMode={next => (xScaleMode = next)}
        onSelectRun={handleSelectRun}
        onFocusCompareRun={handleSelectRun}
      />
    </div>
    {#if selectedRun}
      <McpEvalDetail
        kind="run"
        label="Run"
        labelSuffixText={selectedRun.dataset || undefined}
        title={selectedDisplayName}
        subtitle={selectedModel}
        isError={selectedRun.hasError}
        stats={selectedStats}
        identifiers={selectedIdentifiers}
        {canAttachContext}
        isAttached={attachedKeys.has(selectedContextKey)}
        onToggleAttach={handleToggleAttach}
        onClose={() => (selectedRunID = null)}
      />
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-eval-pareto-block {
    @apply flex flex-col gap-2 overflow-hidden bg-transparent;
  }

  .mcp-eval-pareto-block__chart {
    @apply min-w-0 px-1;
  }

  .mcp-eval-pareto-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }

  .eval-overview-legend {
    @apply flex min-w-0 flex-col items-start;
    gap: 0.25rem;
  }

  .eval-overview-legend__families {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.25rem 0.75rem;
    margin-left: -0.375rem;
    max-width: calc(100% + 0.375rem);
  }

  .eval-overview-legend__family-item {
    @apply inline-flex min-w-0 max-w-full items-center;
  }

  .eval-overview-legend__family {
    @apply inline-flex min-w-0 max-w-full cursor-pointer items-center rounded-full border-0 bg-transparent text-left font-sans text-xs font-normal;
    column-gap: 0.375rem;
    color: var(--color-base-content);
    padding: 0.1875rem 0.375rem;
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      opacity var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  @media (hover: hover) {
    .eval-overview-legend__family:not(:disabled):hover {
      background-color: var(--item-hover-bg);
    }
  }

  .eval-overview-legend__family-item--hidden:not(
      .eval-overview-legend__family-item--disabled
    )
    :global(.eval-overview-legend__dot),
  .eval-overview-legend__family-item--hidden:not(
      .eval-overview-legend__family-item--disabled
    )
    :global(.eval-overview-legend__glyph),
  .eval-overview-legend__family--hidden:not(:disabled) {
    opacity: 0.48;
  }

  .eval-overview-legend__family-item--disabled
    :global(.eval-overview-legend__dot),
  .eval-overview-legend__family-item--disabled
    :global(.eval-overview-legend__glyph),
  .eval-overview-legend__family:disabled {
    opacity: 0.28;
  }

  .eval-overview-legend__family:disabled {
    cursor: default;
  }

  .eval-overview-legend__family:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: -1px;
  }

  :global(.eval-overview-legend__dot) {
    @apply size-2 shrink-0 rounded-full;
    margin-inline: 0.1875rem;
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .eval-overview-legend__name {
    @apply min-w-0 truncate text-left;
  }

  .eval-overview-legend__count {
    @apply shrink-0 text-right text-xs tabular-nums;
  }
</style>
