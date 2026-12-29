<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import {
    evalRunDisplayNames,
    evalRunModelQualifier,
  } from '@/features/evals/eval-format'
  import PaneHeader, {
    paneTabID,
    type PaneTab,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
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
  import { buildConciseRunLabels, conciseStepToken } from './eval-step-labels'
  import { createHeightTransitionController } from './tab-height-transition'
  import { isEvalStepFailed } from '@/features/evals/eval-steps'
  import { themeSignal } from '@/state/theme.svelte'
  import type { EvalCaseDetail, EvalStep } from '@/types/eval-types'
  import { decodeEvalCaseDetailBase64 } from './decode-arrow'
  import {
    fetchEvalStepPayload,
    stepNeedsPayloadFetch,
  } from './eval-step-payload'
  import McpEvalDetail, {
    type EvalComparisonDetailRow,
    type EvalComparisonFilterOption,
    type EvalDetailIdentifier,
    type EvalDetailStat,
    type EvalStepPayloadSection,
  } from './McpEvalDetail.svelte'
  import type {
    EvalStepChartBlockData,
    EvalStepChartOverlay,
    EvalStepInspectResult,
  } from './types'

  type Props = {
    data: EvalStepChartBlockData
    overlay?: EvalStepChartOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onInspectEvalStep?: (
      runId: string,
      stepId: string
    ) => Promise<EvalStepInspectResult | null>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onFetchArrowFrame,
    onInspectEvalStep,
    onToggleAttachContext,
  }: Props = $props()

  const chartPanelID = $props.id()

  let caseDetail = $state.raw<EvalCaseDetail | null>(null)
  let stepDetailsByKey = $state.raw<Map<string, EvalStep>>(new Map())
  let decodeError = $state('')
  let stepError = $state('')
  let loadingFrames = $state(false)
  let loadingSteps = $state(false)
  let stepRequestKey = $state('')
  let requestedMetric = $state<EvalStepChartMetric>('tokens')
  let activeGroupKey = $state<string | null>(null)
  let activeStepIndex = $state<number | null>(null)
  let surfaceEl = $state<HTMLDivElement | null>(null)
  const heightTransition = createHeightTransitionController()
  let transitionEpoch = 0

  function animateSurfaceOnTabSwitch() {
    const myEpoch = ++transitionEpoch
    const prevHeight = surfaceEl
      ? Math.round(surfaceEl.getBoundingClientRect().height)
      : 0
    void tick().then(() => {
      if (myEpoch !== transitionEpoch) return
      heightTransition.animateNow(surfaceEl, prevHeight)
    })
  }

  onDestroy(() => {
    transitionEpoch += 1
    heightTransition.reset()
  })

  const inFlightSteps = new Map<string, Promise<EvalStep | null>>()
  let loadGeneration = 0
  let stepLoadGeneration = 0

  function stepCacheKey(runId: string, stepId: string): string {
    return `${runId}:${stepId}`
  }

  $effect(() => {
    const current = data
    const overlayMetric = overlay?.metric
    const overlayStepIndex = overlay?.activeStepIndex
    loadGeneration += 1
    stepLoadGeneration += 1
    decodeError = ''
    stepError = ''
    loadingSteps = false
    stepRequestKey = ''
    stepDetailsByKey = new Map()
    inFlightSteps.clear()
    activeGroupKey = null
    transitionEpoch += 1
    heightTransition.reset()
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

  const runDisplayNames = $derived.by(() =>
    evalRunDisplayNames(
      distinctRuns.map(info => ({
        id: info.runID,
        name: info.name,
        model: info.model,
        agent: info.agent,
        promptVariant: info.promptVariant,
      }))
    )
  )

  const conciseRunLabels = $derived.by(() =>
    buildConciseRunLabels(
      distinctRuns.map(info => ({
        id: info.runID,
        name: runDisplayNames.get(info.runID) ?? info.name,
      }))
    )
  )

  const isCrossRun = $derived(distinctRuns.length > 1)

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
    let baseAssigned = false
    for (const info of distinctRuns) {
      const runID = info.runID
      const runCase = caseDetail.casesByRunID.get(runID)
      if (!runCase) continue
      const hasAnySteps = runCase.results.some(res => res.steps.length > 0)
      if (!hasAnySteps) continue
      const isBaseRun = !baseAssigned
      baseAssigned = true
      const color = runColors.get(runID) ?? 'var(--color-primary)'
      const displayName = runDisplayNames.get(runID) ?? info.name
      const modelLabel = evalRunModelQualifier({
        name: displayName,
        model: info.model,
      })
      const multiTrial = runCase.results.length > 1
      let isFirstStepResult = true
      for (let i = 0; i < runCase.results.length; i += 1) {
        const res = runCase.results[i]!
        if (res.steps.length === 0) continue
        const isBase = isCrossRun ? isBaseRun : isFirstStepResult
        isFirstStepResult = false
        const trialLabel = multiTrial
          ? `R${res.repeatIndex !== null ? res.repeatIndex + 1 : i + 1}`
          : null
        out.push({
          runID,
          caseID: runCase.id,
          resultID: res.id,
          groupKey: `${runID}:${res.id}`,
          name: displayName,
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

  const repeatLabels = $derived.by((): string[] => {
    if (!isCrossRun) return []
    const seen = new Set<string>()
    const out: string[] = []
    for (const group of groups) {
      const label = group.trialLabel?.trim()
      if (label && !seen.has(label)) {
        seen.add(label)
        out.push(label)
      }
    }
    return out
  })

  const hasRepeatSwitcher = $derived(repeatLabels.length > 1)

  const activeRepeatLabel = $derived.by((): string | null => {
    if (!hasRepeatSwitcher || !selectedSlot) return null
    const barTrial = selectedBar?.trialLabel?.trim()
    if (barTrial && repeatLabels.includes(barTrial)) return barTrial
    for (const label of repeatLabels) {
      if (selectedSlot.bars.some(bar => bar.trialLabel === label)) {
        return label
      }
    }
    return repeatLabels[0] ?? null
  })

  const comparisonFilterOptions = $derived.by(
    (): EvalComparisonFilterOption[] => {
      if (!hasRepeatSwitcher || !selectedSlot) return []
      return repeatLabels.map(label => {
        let count = 0
        let hasError = false
        for (const bar of selectedSlot.bars) {
          if (bar.trialLabel !== label) continue
          count += 1
          if (bar.hasError) hasError = true
        }
        return {
          id: label,
          label,
          hasError,
          disabled: count === 0,
        }
      })
    }
  )

  const visibleComparisonBars = $derived.by((): readonly EvalStepChartBar[] => {
    if (groups.length <= 1 || !selectedSlot) return []
    if (!hasRepeatSwitcher || !activeRepeatLabel) return selectedSlot.bars
    const filtered: EvalStepChartBar[] = []
    for (const bar of selectedSlot.bars) {
      if (bar.trialLabel === activeRepeatLabel || bar.trialLabel === null) {
        filtered.push(bar)
      }
    }
    return filtered.length > 0 ? filtered : selectedSlot.bars
  })

  function formatComparisonMetricValue(bar: EvalStepChartBar): string {
    if (effectiveMetric === 'cost') {
      if (bar.formattedCost) return bar.formattedCost
      if (bar.formattedTotalTokens) return `${bar.formattedTotalTokens} tok`
    } else {
      if (bar.formattedTotalTokens) return `${bar.formattedTotalTokens} tok`
      if (bar.formattedCost) return bar.formattedCost
    }
    return bar.hasError ? 'Error' : '—'
  }

  const groupByKey = $derived(
    new Map(groups.map(item => [item.groupKey, item]))
  )

  const selectedComparisonRows = $derived.by((): EvalComparisonDetailRow[] => {
    if (visibleComparisonBars.length === 0) return []
    const baseBar = visibleComparisonBars.find(bar => bar.isBase) ?? null
    return visibleComparisonBars.map(bar => {
      const group = groupByKey.get(bar.groupKey)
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
      const noteText =
        bar.hasError || step?.errorMessage?.trim()
          ? step?.errorMessage?.trim() || null
          : null
      const label =
        !isCrossRun && bar.trialLabel
          ? bar.trialLabel
          : (conciseRunLabels.get(bar.runID) ?? bar.rawName)
      const fullTitle = bar.trialLabel
        ? `${bar.rawName} ${bar.trialLabel}`
        : bar.rawName
      return {
        key: bar.groupKey,
        label,
        title: fullTitle,
        badgeText: isCrossRun ? bar.trialLabel : null,
        detailText: conciseStepToken(bar),
        model: bar.model,
        color: bar.groupColor,
        isBase: bar.isBase,
        selected: selectedBar?.groupKey === bar.groupKey,
        valueText: formatComparisonMetricValue(bar),
        deltaText: delta?.text ?? null,
        deltaTone: delta?.tone,
        metaText: null,
        noteText,
        isError: bar.hasError,
      }
    })
  })

  const selectedStep = $derived.by((): EvalStep | null => {
    if (!selectedBar) return null
    const group = groupByKey.get(selectedBar.groupKey)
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

  function loadStepDetail(
    runId: string,
    stepId: string,
    fetcher: NonNullable<Props['onInspectEvalStep']>,
    myLoadGen: number
  ): Promise<EvalStep | null> {
    const cacheKey = stepCacheKey(runId, stepId)
    const existing = inFlightSteps.get(cacheKey)
    if (existing) return existing
    let promise: Promise<EvalStep | null> | null = null
    promise = (async () => {
      try {
        const decoded = await fetchEvalStepPayload(
          runId,
          stepId,
          fetcher,
          onFetchArrowFrame
        )
        if (decoded && myLoadGen === loadGeneration) {
          const next = new Map(stepDetailsByKey)
          next.set(cacheKey, decoded)
          stepDetailsByKey = next
        }
        return decoded
      } finally {
        if (promise !== null && inFlightSteps.get(cacheKey) === promise) {
          inFlightSteps.delete(cacheKey)
        }
      }
    })()
    inFlightSteps.set(cacheKey, promise)
    return promise
  }

  $effect(() => {
    const bar = selectedBar
    const step = selectedStep
    const fetcher = onInspectEvalStep
    const myLoadGen = loadGeneration
    stepError = ''
    if (!bar || !step) {
      loadingSteps = false
      stepRequestKey = ''
      return
    }
    const cacheKey = stepCacheKey(bar.runID, step.id)
    const cachedMap = untrack(() => stepDetailsByKey)
    if (!fetcher || cachedMap.has(cacheKey) || !stepNeedsPayloadFetch(step)) {
      loadingSteps = false
      stepRequestKey = selectedContextKey
      return
    }
    const myStepGen = ++stepLoadGeneration
    let cancelled = false
    loadingSteps = true
    stepRequestKey = selectedContextKey

    async function hydrateSelectedStep() {
      try {
        await loadStepDetail(bar!.runID, step!.id, fetcher!, myLoadGen)
      } catch (err) {
        if (
          !cancelled &&
          myLoadGen === loadGeneration &&
          myStepGen === stepLoadGeneration
        ) {
          stepError = err instanceof Error ? err.message : String(err)
        }
      } finally {
        if (
          !cancelled &&
          myLoadGen === loadGeneration &&
          myStepGen === stepLoadGeneration
        ) {
          loadingSteps = false
        }
      }
    }

    void hydrateSelectedStep()
    return () => {
      cancelled = true
    }
  })

  const selectedStepPayloads = $derived.by((): EvalStepPayloadSection[] => {
    if (!selectedBar || !selectedStep) {
      return []
    }
    const hydrated =
      stepDetailsByKey.get(stepCacheKey(selectedBar.runID, selectedStep.id)) ??
      selectedStep
    return [
      {
        key: stepCacheKey(selectedBar.runID, selectedStep.id),
        label: selectedBar.stepName,
        stepKind: selectedBar.kind,
        runId: selectedBar.runID,
        stepId: selectedStep.id,
        input: hydrated.input,
        output: hydrated.output,
        extras: hydrated.extras,
      },
    ]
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

  function handleSelectComparisonRow(groupKey: string) {
    activeGroupKey = groupKey
  }

  function handleSelectComparisonRepeat(repeatLabel: string) {
    if (!selectedSlot) return
    const currentRunID = selectedBar?.runID ?? null
    const sameRunMatch = currentRunID
      ? selectedSlot.bars.find(
          bar => bar.runID === currentRunID && bar.trialLabel === repeatLabel
        )
      : undefined
    const fallback = selectedSlot.bars.find(
      bar => bar.trialLabel === repeatLabel
    )
    const target = sameRunMatch ?? fallback
    if (target) {
      activeGroupKey = target.groupKey
    }
  }

  function handleToggleAttach() {
    if (!selectedBar) return
    const lines = [
      `Eval step ${selectedBar.stepOrder}: ${selectedBar.stepName}`,
      `Run: ${groups.length > 1 ? selectedBar.seriesLabel : selectedBar.rawName}`,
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
    if (selectedComparisonRows.length > 0) {
      lines.push('Comparison:')
      for (const row of selectedComparisonRows) {
        const baseLabel = row.title ?? row.label
        const parts = [row.isBase ? `${baseLabel} (base)` : baseLabel]
        if (row.detailText) parts.push(row.detailText)
        parts.push(row.valueText)
        if (row.deltaText) parts.push(`delta ${row.deltaText}`)
        if (row.noteText) parts.push(`error: ${row.noteText}`)
        lines.push(`- ${parts.join(' · ')}`)
      }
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
    <ErrorNotice surface="bare" message={decodeError} />
  {:else if !caseDetail || groups.length === 0}
    <p class="mcp-eval-step-block__state">No eval step data available.</p>
  {:else}
    <div class="mcp-eval-step-block__surface" bind:this={surfaceEl}>
      {#if showMetricTabs}
        <PaneHeader
          bare
          mode="title-tabs"
          title={headerTitle}
          ariaLabel="Eval step chart"
          tabs={metricTabs}
          activeID={effectiveMetric}
          onSelect={id => {
            if (id === 'tokens' || id === 'cost') {
              animateSurfaceOnTabSwitch()
              requestedMetric = id
            }
          }}
          tabPanelID={chartPanelID}
        />
      {:else}
        <PaneHeader
          bare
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
          bare
          model={chartModel}
          {groups}
          {activeGroupKey}
          {activeStepIndex}
          onSelectStep={handleSelectStep}
        />
      </div>
    </div>

    {#if selectedBar}
      <McpEvalDetail
        kind="step"
        label="Step"
        labelSuffixText={String(selectedBar.stepOrder)}
        stepKind={selectedBar.kind}
        title={selectedBar.stepName}
        subtitle={selectedBar.seriesLabel}
        isError={selectedBar.hasError}
        errorMessage={selectedStep?.errorMessage ?? null}
        comparisonRows={selectedComparisonRows}
        comparisonFilterLabel="Repeat"
        {comparisonFilterOptions}
        activeComparisonFilter={activeRepeatLabel}
        onSelectComparisonFilter={hasRepeatSwitcher
          ? handleSelectComparisonRepeat
          : undefined}
        onSelectComparisonRow={selectedComparisonRows.length > 0
          ? handleSelectComparisonRow
          : undefined}
        stats={selectedStats}
        identifiers={selectedIdentifiers}
        stepPayloads={selectedStepPayloads}
        loading={loadingSteps}
        error={stepError}
        requestKey={stepRequestKey}
        {canAttachContext}
        {attachedKeys}
        isAttached={attachedKeys.has(selectedContextKey)}
        onToggleAttach={handleToggleAttach}
        onToggleFieldAttach={onToggleAttachContext}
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

  .mcp-eval-step-block__surface {
    @apply flex min-w-0 flex-col gap-2;
  }

  .mcp-eval-step-block__chart {
    @apply min-w-0 px-1;
    min-height: 8.5rem;
  }

  .mcp-eval-step-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }
</style>
