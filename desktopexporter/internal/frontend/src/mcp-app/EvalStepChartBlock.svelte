<script lang="ts">
  import PaneHeader, {
    paneTabID,
    type PaneTab,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import EvalStepChart from '@/features/evals/Detail/EvalStepChart.svelte'
  import {
    buildEvalStepChartModel,
    detectStepChartAvailability,
    type EvalStepChartBar,
    type EvalStepChartGroupInput,
    type EvalStepChartMetric,
  } from '@/features/evals/Detail/eval-step-chart'
  import {
    assignEvalRunColors,
    formatCostDelta,
    formatTokenDelta,
  } from '@/features/evals/eval-compare'
  import { evalRunModelQualifier } from '@/features/evals/eval-format'
  import { isEvalStepFailed } from '@/features/evals/eval-steps'
  import { themeSignal } from '@/state/theme.svelte'
  import type { EvalCaseDetail, EvalStep } from '@/types/eval-types'
  import { decodeEvalCaseDetailBase64 } from './decode-arrow'
  import McpEvalDetail, {
    type EvalComparisonDetailRow,
    type EvalDetailIdentifier,
    type EvalDetailStat,
  } from './McpEvalDetail.svelte'
  import type { EvalStepChartBlockData, EvalStepChartOverlay } from './types'

  type Props = {
    data: EvalStepChartBlockData
    overlay?: EvalStepChartOverlay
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

  const chartPanelID = $props.id()

  let caseDetail = $state.raw<EvalCaseDetail | null>(null)
  let decodeError = $state('')
  let loadingFrames = $state(false)
  let requestedMetric = $state<EvalStepChartMetric>('tokens')
  let activeGroupKey = $state<string | null>(null)
  let activeStepIndex = $state<number | null>(null)

  $effect(() => {
    const current = data
    const overlayMetric = overlay?.metric
    const overlayStepIndex = overlay?.activeStepIndex
    decodeError = ''
    activeGroupKey = null
    activeStepIndex =
      overlayStepIndex !== undefined && overlayStepIndex >= 0
        ? overlayStepIndex
        : null

    let cancelled = false

    async function load() {
      loadingFrames = true
      try {
        let frameBase64 = current.caseFrame ?? ''
        if (
          !frameBase64 &&
          current.encoding === 'arrow-handle' &&
          current.caseHandleId &&
          onFetchArrowFrame
        ) {
          frameBase64 = await onFetchArrowFrame(current.caseHandleId)
        }
        if (cancelled) return
        if (!frameBase64) {
          caseDetail = null
          decodeError = 'Eval case Arrow frame is unavailable.'
          return
        }
        const decoded = decodeEvalCaseDetailBase64(frameBase64)
        caseDetail = decoded
        if (overlayMetric === 'tokens' || overlayMetric === 'cost') {
          requestedMetric = overlayMetric
        } else {
          requestedMetric = 'tokens'
        }
      } catch (err) {
        if (!cancelled) {
          caseDetail = null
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

  const distinctRuns = $derived.by(() => {
    if (!caseDetail) return []
    const order =
      data.runIds.length > 0
        ? data.runIds
        : caseDetail.runs.map(item => item.runID)
    const runInfoByID = new Map(caseDetail.runs.map(item => [item.runID, item]))
    const out: (typeof caseDetail.runs)[number][] = []
    const seen = new Set<string>()
    for (const runID of order) {
      if (seen.has(runID)) continue
      seen.add(runID)
      const info = runInfoByID.get(runID)
      if (info && caseDetail.casesByRunID.has(runID)) out.push(info)
    }
    return out
  })

  const runColors = $derived.by(() => {
    const ids = distinctRuns.map(info => info.runID)
    const models = new Map<string, string | null>(
      distinctRuns.map(info => [info.runID, info.model])
    )
    return assignEvalRunColors(ids, themeSignal.value, models)
  })

  const groups = $derived.by((): EvalStepChartGroupInput[] => {
    if (!caseDetail) return []
    const out: EvalStepChartGroupInput[] = []
    for (const info of distinctRuns) {
      const runID = info.runID
      const runCase = caseDetail.casesByRunID.get(runID)
      if (!runCase) continue
      const isBase = out.length === 0
      const color = runColors.get(runID) ?? 'var(--color-primary)'
      const modelLabel = evalRunModelQualifier({
        name: info.name,
        model: info.model,
      })
      const multiTrial = runCase.results.length > 1
      for (let i = 0; i < runCase.results.length; i += 1) {
        const res = runCase.results[i]!
        if (res.steps.length === 0) continue
        const trialLabel = multiTrial
          ? `R${res.repeatIndex !== null ? res.repeatIndex + 1 : i + 1}`
          : null
        out.push({
          runID,
          caseID: runCase.id,
          resultID: res.id,
          groupKey: `${runID}:${res.id}`,
          name: info.name,
          trialLabel,
          modelLabel,
          runModel: info.model,
          isBase,
          color,
          currency: res.costCurrency ?? info.costCurrency,
          errorCount: res.steps.filter(isEvalStepFailed).length,
          stepCount: res.steps.length,
          steps: res.steps,
        })
      }
    }
    return out
  })

  const availability = $derived(detectStepChartAvailability(groups))

  const effectiveMetric = $derived<EvalStepChartMetric>(
    availability.availableMetrics.includes(requestedMetric)
      ? requestedMetric
      : (availability.availableMetrics[0] ?? 'tokens')
  )

  const chartModel = $derived(buildEvalStepChartModel(groups, effectiveMetric))

  const showMetricTabs = $derived(availability.availableMetrics.length > 1)

  const metricTabs = $derived<PaneTab[]>(
    availability.availableMetrics.map(id => ({
      id,
      label: id === 'cost' ? 'Cost' : 'Tokens',
    }))
  )

  const headerTitle = $derived(
    stackTitle ||
      caseDetail?.name ||
      caseDetail?.sourceCaseID ||
      data.caseId ||
      'Eval steps'
  )

  const selectedSlot = $derived(
    activeStepIndex !== null
      ? (chartModel.slotByKey.get(String(activeStepIndex + 1)) ?? null)
      : null
  )

  const selectedBar = $derived.by((): EvalStepChartBar | null => {
    if (!selectedSlot) return null
    if (activeGroupKey) {
      const exact = selectedSlot.bars.find(
        bar => bar.groupKey === activeGroupKey
      )
      if (exact) return exact
    }
    return selectedSlot.bars[0] ?? null
  })

  const selectedComparisonRows = $derived.by((): EvalComparisonDetailRow[] => {
    if (groups.length <= 1 || !selectedSlot) return []
    const baseBar =
      selectedSlot.bars.find(bar => bar.isBase) ?? selectedSlot.bars[0] ?? null
    return selectedSlot.bars.map(bar => {
      const group = groups.find(item => item.groupKey === bar.groupKey)
      const step = group?.steps[bar.stepIndex] ?? null
      const delta =
        !bar.isBase && baseBar
          ? effectiveMetric === 'cost'
            ? formatCostDelta(
                baseBar.cost,
                baseBar.costCurrency,
                bar.cost,
                bar.costCurrency,
                chartModel.currencyMode
              )
            : formatTokenDelta(baseBar.rawTotalTokens, bar.rawTotalTokens)
          : null
      const metaParts: string[] = []
      if (bar.formattedTotalTokens) {
        metaParts.push(`${bar.formattedTotalTokens} tok`)
      }
      if (bar.formattedCost) {
        metaParts.push(bar.formattedCost)
      }
      const noteText =
        bar.hasError || step?.errorMessage?.trim()
          ? step?.errorMessage?.trim() || null
          : null
      return {
        key: `${bar.groupKey}:${bar.stepID}`,
        label: bar.trialLabel
          ? `${bar.rawName} ${bar.trialLabel}`
          : bar.rawName,
        model: bar.model,
        color: bar.groupColor,
        isBase: bar.isBase,
        valueText: bar.stepName,
        deltaText: delta?.text ?? null,
        deltaTone: delta?.tone,
        metaText: metaParts.join(' · ') || null,
        noteText,
        isError: bar.hasError,
      }
    })
  })

  const selectedStep = $derived.by((): EvalStep | null => {
    if (!selectedBar) return null
    const group = groups.find(item => item.groupKey === selectedBar.groupKey)
    if (!group) return null
    return group.steps[selectedBar.stepIndex] ?? null
  })

  const selectedContextKey = $derived(
    selectedBar
      ? `eval-step:${selectedBar.runID}:${selectedBar.caseID}:${selectedBar.stepID}`
      : ''
  )

  const selectedStats = $derived.by((): EvalDetailStat[] => {
    if (!selectedBar) return []
    const rows: EvalDetailStat[] = []
    if (selectedStep?.status) {
      rows.push({ label: 'Status', value: selectedStep.status })
    }
    if (selectedBar.formattedTotalTokens) {
      rows.push({ label: 'Tokens', value: selectedBar.formattedTotalTokens })
    }
    if (selectedBar.formattedCost) {
      rows.push({ label: 'Cost', value: selectedBar.formattedCost })
    }
    if (selectedBar.formattedDuration) {
      rows.push({ label: 'Duration', value: selectedBar.formattedDuration })
    }
    return rows
  })

  const selectedIdentifiers = $derived.by((): EvalDetailIdentifier[] => {
    if (!selectedBar) return []
    const rows: EvalDetailIdentifier[] = [
      { label: 'stepId', value: selectedBar.stepID },
    ]
    if (selectedStep?.traceId) {
      rows.push({ label: 'traceId', value: selectedStep.traceId })
    }
    return rows
  })

  function handleSelectStep(groupKey: string, stepIndex: number) {
    if (activeGroupKey === groupKey && activeStepIndex === stepIndex) {
      activeGroupKey = null
      activeStepIndex = null
      return
    }
    activeGroupKey = groupKey
    activeStepIndex = stepIndex
  }

  function handleToggleAttach() {
    if (!selectedBar) return
    if (selectedComparisonRows.length > 0) {
      const lines = [`Eval step ${selectedBar.stepOrder} comparison:`]
      for (const row of selectedComparisonRows) {
        const parts = [row.isBase ? `${row.label} (base)` : row.label]
        parts.push(row.valueText)
        if (row.deltaText) parts.push(`delta ${row.deltaText}`)
        if (row.metaText) parts.push(row.metaText)
        if (row.noteText) parts.push(`error: ${row.noteText}`)
        lines.push(`- ${parts.join(' · ')}`)
      }
      onToggleAttachContext(
        `eval-step-compare:${data.caseId}:${selectedBar.stepOrder}`,
        `Step ${selectedBar.stepOrder} comparison`,
        lines.join('\n')
      )
      return
    }
    const lines = [
      `Eval step ${selectedBar.stepOrder}: ${selectedBar.stepName}`,
      `Run: ${selectedBar.rawName}`,
      `Kind: ${selectedBar.kind}`,
    ]
    if (selectedStep?.errorMessage) {
      lines.push(`Error: ${selectedStep.errorMessage}`)
    }
    for (const stat of selectedStats) {
      lines.push(`${stat.label}: ${stat.value}`)
    }
    for (const id of selectedIdentifiers) {
      lines.push(`${id.label}: ${id.value}`)
    }
    onToggleAttachContext(
      selectedContextKey,
      `Step ${selectedBar.stepOrder}: ${selectedBar.stepName}`,
      lines.join('\n')
    )
  }
</script>

<div class="mcp-eval-step-block">
  {#if loadingFrames}
    <p class="mcp-eval-step-block__state">Loading eval step chart…</p>
  {:else if decodeError}
    <p class="mcp-eval-step-block__state text-papaya" role="alert">
      {decodeError}
    </p>
  {:else if !caseDetail || groups.length === 0}
    <p class="mcp-eval-step-block__state">No eval step data available.</p>
  {:else}
    {#if showMetricTabs}
      <PaneHeader
        pill
        mode="title-tabs"
        title={headerTitle}
        ariaLabel="Eval step chart"
        tabs={metricTabs}
        activeID={effectiveMetric}
        onSelect={id => {
          if (id === 'tokens' || id === 'cost') requestedMetric = id
        }}
        tabPanelID={chartPanelID}
      />
    {:else}
      <PaneHeader
        pill
        mode="title"
        title={headerTitle}
        ariaLabel="Eval step chart"
      />
    {/if}

    <div
      id={chartPanelID}
      class="mcp-eval-step-block__chart"
      role={showMetricTabs ? 'tabpanel' : undefined}
      aria-labelledby={showMetricTabs
        ? paneTabID(chartPanelID, effectiveMetric)
        : undefined}
    >
      <EvalStepChart
        model={chartModel}
        {groups}
        {activeGroupKey}
        {activeStepIndex}
        onSelectStep={handleSelectStep}
      />
    </div>

    {#if selectedBar}
      {@const isMultiCompare = selectedComparisonRows.length > 0}
      {@const attachKey = isMultiCompare
        ? `eval-step-compare:${data.caseId}:${selectedBar.stepOrder}`
        : selectedContextKey}
      <McpEvalDetail
        kind="step"
        label="Step"
        labelSuffixText={String(selectedBar.stepOrder)}
        stepKind={selectedBar.kind}
        title={isMultiCompare ? headerTitle : selectedBar.stepName}
        subtitle={isMultiCompare ? undefined : selectedBar.seriesLabel}
        isError={isMultiCompare
          ? selectedComparisonRows.some(row => row.isError)
          : selectedBar.hasError}
        errorMessage={isMultiCompare
          ? null
          : (selectedStep?.errorMessage ?? null)}
        comparisonRows={selectedComparisonRows}
        stats={isMultiCompare ? [] : selectedStats}
        identifiers={isMultiCompare ? [] : selectedIdentifiers}
        {canAttachContext}
        isAttached={attachedKeys.has(attachKey)}
        onToggleAttach={handleToggleAttach}
        onClose={() => {
          activeGroupKey = null
          activeStepIndex = null
        }}
      />
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-eval-step-block {
    @apply flex flex-col gap-2 overflow-hidden bg-transparent;
  }

  .mcp-eval-step-block__chart {
    @apply min-w-0 px-1;
  }

  .mcp-eval-step-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }
</style>
