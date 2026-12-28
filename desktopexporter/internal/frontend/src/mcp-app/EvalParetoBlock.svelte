<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    ChartLineData02Icon,
  } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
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
  let selectedRunIDs = $state<string[]>([])
  let userOverrodeOverlay = $state(false)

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
    selectedRunIDs = []
    userOverrodeOverlay = false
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

  const visibleRunsByID = $derived.by(() => {
    const map = new Map<string, EvalRunSummary>()
    for (const run of visibleRuns) {
      map.set(run.id, run)
    }
    return map
  })

  const selectedRuns = $derived.by((): EvalRunSummary[] => {
    const out: EvalRunSummary[] = []
    for (const id of selectedRunIDs) {
      const run = visibleRunsByID.get(id)
      if (run) out.push(run)
    }
    return out
  })

  const hasBrushedSelection = $derived(selectedRuns.length > 1)

  const highlightRunIDs = $derived(overlay?.highlightRunIds ?? [])
  const overlayCompareMode = $derived(
    !userOverrodeOverlay &&
      (highlightRunIDs.length > 0 || Boolean(overlay?.baseRunId))
  )
  const overlayComparedRunIDs = $derived.by(() => {
    if (userOverrodeOverlay) return []
    const ids: string[] = []
    if (overlay?.baseRunId) {
      ids.push(overlay.baseRunId)
    }
    for (const id of highlightRunIDs) {
      if (!ids.includes(id)) ids.push(id)
    }
    return ids
  })

  const compareMode = $derived(hasBrushedSelection || overlayCompareMode)
  const comparedRunIDs = $derived(
    hasBrushedSelection
      ? selectedRuns.map(run => run.id)
      : overlayComparedRunIDs
  )
  const compareBaseRunID = $derived(
    hasBrushedSelection
      ? null
      : overlayCompareMode
        ? (overlay?.baseRunId ?? null)
        : null
  )

  const selectedRun = $derived(
    selectedRunID
      ? (visibleRunsByID.get(selectedRunID) ?? null)
      : selectedRuns.length === 1
        ? selectedRuns[0]!
        : null
  )

  const selectedContextKey = $derived(
    selectedRun ? `eval-run:${selectedRun.id}` : ''
  )

  const selectedDisplayName = $derived(
    selectedRun ? (displayNames.get(selectedRun.id) ?? selectedRun.name) : ''
  )

  function statsForRun(run: EvalRunSummary): EvalDetailStat[] {
    const rows: EvalDetailStat[] = []
    if (scatter.hasRepeats) {
      const passPowK = runYMetricValue(run, 'passPowK')
      const passAt1 = runYMetricValue(run, 'passAt1')
      const passAtK = runYMetricValue(run, 'passAtK')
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
      const passRate = runYMetricValue(run, 'passPowK')
      if (passRate !== null) {
        rows.push({ label: 'Pass rate', value: formatEvalPercent(passRate) })
      }
    }
    if (run.caseCount > 0) {
      rows.push({
        label: 'Cases',
        value: run.hasPassRule
          ? `${run.passedCount}/${run.caseCount}`
          : String(run.caseCount),
      })
    }
    if (run.cost !== null && Number.isFinite(run.cost)) {
      rows.push({
        label: 'Cost',
        value: formatEvalCost(run.cost, run.costCurrency, currencyMode),
      })
    }
    if (run.totalTokens !== null) {
      rows.push({
        label: 'Tokens',
        value: formatEvalTokens(run.totalTokens),
      })
    }
    if (run.duration !== null) {
      rows.push({
        label: 'Duration',
        value: formatEvalCompactDuration(run.duration),
      })
    }
    return rows
  }

  const selectedStats = $derived(selectedRun ? statsForRun(selectedRun) : [])

  const multiContextKey = $derived(
    selectedRuns.length > 1
      ? `eval-runs:${selectedRuns
          .map(run => run.id)
          .sort()
          .join(',')}`
      : ''
  )

  const isMultiAttached = $derived(
    Boolean(multiContextKey && attachedKeys.has(multiContextKey))
  )

  function runRowPassText(run: EvalRunSummary): string | null {
    const score =
      runYMetricValue(run, yMetric) ?? runYMetricValue(run, 'passPowK')
    return score !== null ? formatEvalPercent(score) : null
  }

  function runRowSecondaryText(run: EvalRunSummary): string {
    const parts: string[] = []
    if (run.cost !== null && Number.isFinite(run.cost)) {
      parts.push(formatEvalCost(run.cost, run.costCurrency, currencyMode))
    }
    if (run.totalTokens !== null) {
      parts.push(formatEvalTokens(run.totalTokens))
    }
    if (
      (xMetric === 'duration' || parts.length === 0) &&
      run.duration !== null
    ) {
      parts.push(formatEvalCompactDuration(run.duration))
    }
    return parts.join(' · ')
  }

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
    userOverrodeOverlay = true
    selectedRunIDs = []
    selectedRunID = selectedRunID === runID ? null : runID
  }

  function applySelectionIDs(nextIDs: readonly string[]) {
    if (nextIDs.length === 0) {
      selectedRunID = null
      selectedRunIDs = []
      return
    }
    if (nextIDs.length === 1) {
      selectedRunID = nextIDs[0]!
      selectedRunIDs = []
      return
    }
    selectedRunID = null
    selectedRunIDs = [...nextIDs]
  }

  function handleAddCompareRuns(runIDs: readonly string[], additive: boolean) {
    userOverrodeOverlay = true
    const valid: string[] = []
    for (const id of runIDs) {
      if (visibleRunsByID.has(id) && !valid.includes(id)) {
        valid.push(id)
      }
    }
    if (valid.length === 0) return
    if (!additive) {
      applySelectionIDs(valid)
      return
    }
    const combined: string[] =
      selectedRuns.length > 0
        ? selectedRuns.map(run => run.id)
        : selectedRun !== null
          ? [selectedRun.id]
          : []
    for (const id of valid) {
      if (!combined.includes(id)) {
        combined.push(id)
      }
    }
    applySelectionIDs(combined)
  }

  function handleStartCompareRun(runID: string) {
    handleAddCompareRuns([runID], true)
  }

  function handleToggleCompareRun(runID: string) {
    if (!visibleRunsByID.has(runID)) return
    const base =
      selectedRuns.length > 0
        ? selectedRuns.map(run => run.id)
        : overlayComparedRunIDs.filter(id => visibleRunsByID.has(id))
    userOverrodeOverlay = true
    const idx = base.indexOf(runID)
    if (idx >= 0) {
      base.splice(idx, 1)
    } else {
      base.push(runID)
    }
    applySelectionIDs(base)
  }

  function clearMultiSelection() {
    userOverrodeOverlay = true
    selectedRunIDs = []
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

  function handleToggleAttachMulti() {
    if (selectedRuns.length <= 1 || !multiContextKey) return
    const lines = [`Eval runs (${selectedRuns.length}): ${headerTitle}`]
    for (const run of selectedRuns) {
      const name = displayNames.get(run.id) ?? run.name
      const model = evalRunModelQualifier(run)
      const parts = [name, `runId=${run.id}`]
      if (run.dataset) parts.push(`dataset=${run.dataset}`)
      if (model) parts.push(`model=${model}`)
      for (const stat of statsForRun(run)) {
        parts.push(`${stat.label}: ${stat.value}`)
      }
      lines.push(`- ${parts.join(' | ')}`)
    }
    onToggleAttachContext(
      multiContextKey,
      `${headerTitle} (${selectedRuns.length} runs)`,
      lines.join('\n')
    )
  }
</script>

{#snippet runsIcon()}
  <HugeiconsIcon
    icon={ChartLineData02Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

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
    <ErrorNotice message={decodeError} class="px-4 py-6" />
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
        showCompareBase={!hasBrushedSelection}
        activeRunID={compareMode ? null : (selectedRun?.id ?? null)}
        activeRingRunID={hasBrushedSelection ? null : (selectedRun?.id ?? null)}
        {compareBaseRunID}
        comparedRunIDs={compareMode ? comparedRunIDs : []}
        hoveredFamilyKey={effectiveHoveredLegendFamilyKey}
        filteredByLegend={hiddenFamilies.size > 0}
        legend={paretoLegend}
        onChangeYMetric={next => (yMetric = next)}
        onChangeXMetric={next => (xMetric = next)}
        onChangeXScaleMode={next => (xScaleMode = next)}
        onSelectRun={handleSelectRun}
        onFocusCompareRun={handleSelectRun}
        onStartCompareRun={handleStartCompareRun}
        onToggleCompareRun={handleToggleCompareRun}
        onAddCompareRuns={handleAddCompareRuns}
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
        onClose={() => {
          userOverrodeOverlay = true
          selectedRunID = null
          selectedRunIDs = []
        }}
      />
    {:else if selectedRuns.length > 1}
      <section class="mcp-eval-selection" aria-label="Selected runs">
        <DetailBubble label="Selected runs" icon={runsIcon}>
          {#snippet labelSuffix()}
            <span class="badge-count tabular-nums">
              [{selectedRuns.length} runs]
            </span>
          {/snippet}
          {#snippet action()}
            <div
              class="header-icon-controls"
              role="group"
              aria-label="Selected runs actions"
            >
              {#if canAttachContext}
                <button
                  type="button"
                  class="header-icon-button mcp-attach-btn tooltip tooltip-left"
                  class:mcp-attach-btn--active={isMultiAttached}
                  aria-pressed={isMultiAttached}
                  aria-label={isMultiAttached
                    ? 'Remove selected runs from chat'
                    : 'Add all to chat'}
                  data-tip={isMultiAttached
                    ? 'Remove from chat'
                    : 'Add all to chat'}
                  onclick={handleToggleAttachMulti}
                >
                  <HugeiconsIcon
                    icon={BubbleChatAddIcon}
                    altIcon={BubbleChatDoneIcon}
                    showAlt={isMultiAttached}
                    size={16}
                    strokeWidth={1.5}
                    aria-hidden="true"
                  />
                </button>
              {/if}
              <button
                type="button"
                class="header-icon-button tooltip tooltip-left"
                aria-label="Clear selected runs"
                data-tip="Clear selection"
                onclick={clearMultiSelection}
              >
                <HugeiconsIcon
                  icon={Cancel01Icon}
                  size={16}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              </button>
            </div>
          {/snippet}

          <div
            class="mcp-eval-selection__list"
            role="list"
            aria-label="Selected evaluation runs"
          >
            {#each selectedRuns as run (run.id)}
              {@const color = runColors.get(run.id) ?? 'var(--color-primary)'}
              {@const passText = runRowPassText(run)}
              {@const secondaryText = runRowSecondaryText(run)}
              <div class="mcp-eval-selection__item" role="listitem">
                <button
                  type="button"
                  class="mcp-eval-selection__row"
                  style:--run-color={color}
                  onclick={() => handleSelectRun(run.id)}
                >
                  <span class="mcp-eval-selection__identity">
                    <EvalFamilyIcon
                      model={run.model}
                      {color}
                      fallbackDot
                      size={14}
                    />
                    <span class="mcp-eval-selection__name">
                      {displayNames.get(run.id) ?? run.name}
                    </span>
                  </span>
                  <span class="mcp-eval-selection__values">
                    {#if passText}
                      <span
                        class="mcp-eval-selection__score"
                        class:mcp-eval-selection__score--error={run.hasError}
                      >
                        {passText}
                      </span>
                    {/if}
                    {#if secondaryText}
                      <span class="mcp-eval-selection__meta">
                        {secondaryText}
                      </span>
                    {/if}
                  </span>
                </button>
              </div>
            {/each}
          </div>
        </DetailBubble>
      </section>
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

  .mcp-eval-selection {
    @apply mt-2 flex flex-col gap-2;
  }

  .mcp-eval-selection :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-eval-selection__list {
    @apply flex flex-col gap-1.5 py-2.5 text-sm font-normal;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-eval-selection__item {
    @apply min-w-0;
  }

  .mcp-eval-selection__row {
    @apply flex w-full min-w-0 cursor-pointer flex-wrap items-baseline justify-between gap-x-3 gap-y-0.5 border-0 px-2.5 py-1.5 text-left font-sans text-sm font-normal transition-colors;
    background: color-mix(in srgb, var(--run-color) 6%, transparent);
    border-radius: var(--radius-lg);
  }

  @media (hover: hover) {
    .mcp-eval-selection__row:hover {
      background-color: var(--item-hover-bg);
    }
  }

  .mcp-eval-selection__row:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .mcp-eval-selection__identity {
    @apply flex min-w-0 items-center gap-1.5;
  }

  .mcp-eval-selection__name {
    @apply min-w-0 truncate text-base-content;
  }

  .mcp-eval-selection__values {
    @apply flex shrink-0 flex-wrap items-baseline gap-x-2.5 gap-y-0.5 tabular-nums;
  }

  .mcp-eval-selection__score {
    @apply text-base-content;
  }

  .mcp-eval-selection__score--error {
    color: var(--color-error);
  }

  .mcp-eval-selection__meta {
    @apply text-xs text-subtle;
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }
</style>
