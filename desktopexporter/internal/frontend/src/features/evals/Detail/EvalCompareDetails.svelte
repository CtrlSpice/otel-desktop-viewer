<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Download01Icon,
    GitCompareIcon,
    PaintBucketIcon,
  } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { createRead } from '@/services/reads'
  import { isPlainLeftClick, itemHref, navigateToItem } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import type { EvalStepDetail } from '@/types/eval-types'
  import {
    evalRunDisplayName,
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatCompareRunTitle,
  } from '../eval-format'
  import { isEvalStepFailed, type EvalStepJumpRequest } from '../eval-steps'
  import EvalStepsBubble, {
    type EvalStepsBubbleGroup,
  } from './EvalStepsBubble.svelte'
  import EvalStepMetricsBubble from './EvalStepMetricsBubble.svelte'
  import type { EvalStepChartGroupInput } from './eval-step-chart'
  import {
    EVAL_COLOR_SCOPE,
    defaultEvalRunColor,
    evalComparisonDownloadFilename,
    formatCostDelta,
    formatCountDelta,
    formatDurationDelta,
    formatTokenDelta,
    serializeEvalComparisonJSON,
    type EvalCompareCaseEntry,
    type EvalCompareModel,
    type EvalCompareRow,
    type EvalDeltaBadge,
  } from '../eval-compare'

  type CompareDetailState = {
    readonly model: EvalCompareModel
    readonly row: EvalCompareRow
  }

  type Props = {
    model: EvalCompareModel | null
    row: EvalCompareRow | null
    runColors: ReadonlyMap<string, string>
    runDisplayNames?: ReadonlyMap<string, string>
    loading?: boolean
    error?: string | null
    showRunBackdrops?: boolean
    stepJumpRequest?: EvalStepJumpRequest | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onConsumeStepJump?: (nonce: number) => void
    onRetry?: () => void
  }

  let {
    model,
    row,
    runColors,
    runDisplayNames: providedRunDisplayNames,
    loading = false,
    error = null,
    showRunBackdrops = $bindable(true),
    stepJumpRequest = null,
    hydratedStepPayloads,
    onRequestStepDetail,
    onConsumeStepJump,
    onRetry,
  }: Props = $props()

  // Retain the last valid compared case across refreshes so Copy and Download
  // always serialize the comparison currently shown in the pane.
  let displayedState = $state.raw<CompareDetailState | null>(
    untrack(() => (model && row ? { model, row } : null))
  )

  $effect.pre(() => {
    if (model && row) {
      displayedState = { model, row }
    } else if (!loading) {
      displayedState = null
    }
  })

  const downloadRead = createRead<void>({
    group: null,
    errorMessage: 'Download failed',
  })

  $effect(() => {
    void displayedState
    downloadRead.clear()
  })

  function colorForRun(runID: string): string {
    return runColors.get(runID) ?? defaultEvalRunColor(runID, themeSignal.value)
  }

  const loadComparisonJSON = $derived.by(() => {
    const current = displayedState
    return current
      ? async (signal: AbortSignal) => {
          signal.throwIfAborted()
          return serializeEvalComparisonJSON(current.model, current.row)
        }
      : undefined
  })

  async function downloadComparison() {
    const current = displayedState
    if (!current || downloadRead.pending) return
    await downloadRead.load(async signal => {
      signal.throwIfAborted()
      const text = serializeEvalComparisonJSON(current.model, current.row)
      signal.throwIfAborted()
      if (displayedState !== current) return
      const blob = new Blob([text], { type: 'application/json' })
      const objectURL = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = objectURL
      anchor.download = evalComparisonDownloadFilename(current.row)
      try {
        document.body.append(anchor)
        anchor.click()
      } finally {
        anchor.remove()
        setTimeout(() => URL.revokeObjectURL(objectURL), 1000)
      }
    })
  }

  let runDisplayNames = $derived.by(() => {
    if (!displayedState) return new Map<string, string>()
    const localNames = evalRunDisplayNames(displayedState.model.runs)
    if (!providedRunDisplayNames || providedRunDisplayNames.size === 0) {
      return localNames
    }
    const merged = new Map(localNames)
    for (const run of displayedState.model.runs) {
      const provided = providedRunDisplayNames.get(run.id)
      if (provided) merged.set(run.id, provided)
    }
    return merged
  })

  function labelForRun(run: {
    readonly id: string
    readonly name: string
    readonly model: string | null
  }): string {
    return runDisplayNames.get(run.id) ?? evalRunDisplayName(run)
  }

  let erroredRuns = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly name: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly messages: readonly string[]
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.errorMessages.length === 0) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        messages: entry.errorMessages,
      })
    }
    return out
  })

  let outputEntries = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly name: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly entry: EvalCompareCaseEntry
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.outputs.length === 0) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        entry,
      })
    }
    return out
  })

  const loadAllOutputsText = $derived.by(() => {
    const entries = outputEntries
    if (entries.length === 0) return undefined
    return async (signal: AbortSignal) => {
      signal.throwIfAborted()
      return entries
        .map(item => {
          const text = item.entry.outputs
            .map(o =>
              o.qualifier
                ? `${o.qualifier}: ${attributeValueCopy(o.value)}`
                : attributeValueCopy(o.value)
            )
            .join('\n')
          return `${item.name}: ${text}`
        })
        .join('\n\n')
    }
  })

  function stepJumpMatchesCompare(
    state: CompareDetailState | null,
    jump: EvalStepJumpRequest
  ): boolean {
    if (!state) return false
    if (state.row.caseID !== jump.caseID) return false
    return state.model.runs.some(r => r.id === jump.runID)
  }

  let mergedJumpSeq = 0
  let lastAcceptedExternalNonce = 0
  let lastJumpCaseID = $state<string | null>(null)
  const externalNonceByMerged = new Map<number, number>()
  let effectiveStepJump = $state.raw<EvalStepJumpRequest | null>(null)
  let activeChartStep = $state.raw<{
    readonly groupKey: string
    readonly stepIndex: number
  } | null>(null)

  $effect.pre(() => {
    const currentCaseID = displayedState?.row.caseID ?? null
    if (currentCaseID !== lastJumpCaseID) {
      lastJumpCaseID = currentCaseID
      effectiveStepJump = null
      externalNonceByMerged.clear()
    }
    if (
      stepJumpRequest &&
      stepJumpRequest.nonce !== lastAcceptedExternalNonce &&
      stepJumpMatchesCompare(displayedState, stepJumpRequest)
    ) {
      lastAcceptedExternalNonce = stepJumpRequest.nonce
      const nextNonce = ++mergedJumpSeq
      externalNonceByMerged.set(nextNonce, stepJumpRequest.nonce)
      effectiveStepJump = { ...stepJumpRequest, nonce: nextNonce }
    }
  })

  function handleChartStepSelect(jump: EvalStepJumpRequest) {
    effectiveStepJump = { ...jump, nonce: ++mergedJumpSeq }
  }

  function handleJumpApplied(applied: EvalStepJumpRequest) {
    if (effectiveStepJump?.nonce === applied.nonce) {
      effectiveStepJump = null
    }
    const externalNonce = externalNonceByMerged.get(applied.nonce)
    if (externalNonce !== undefined) {
      externalNonceByMerged.delete(applied.nonce)
      onConsumeStepJump?.(externalNonce)
    }
  }

  let stepChartGroups = $derived.by((): EvalStepChartGroupInput[] => {
    const current = displayedState
    if (!current) return []
    const out: EvalStepChartGroupInput[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.steps.length === 0) continue
      out.push({
        runID: run.id,
        caseID: entry.evalCase.id,
        resultID: entry.steps[0]?.resultID ?? null,
        groupKey: `${encodeURIComponent(current.row.caseID)}:${encodeURIComponent(run.id)}`,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        color: colorForRun(run.id),
        currency: entry.costCurrency ?? run.costCurrency,
        steps: entry.steps.map(item => item.step),
      })
    }
    return out
  })

  let stepsBubbleGroups = $derived.by((): EvalStepsBubbleGroup[] => {
    const current = displayedState
    if (!current) return []
    const groups: EvalStepsBubbleGroup[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry) continue
      const count = Math.max(entry.stepCount, entry.steps.length)
      if (count === 0) continue
      const rawSteps = entry.steps.map(item => item.step)
      let errCount = 0
      if (rawSteps.length > 0) {
        for (const st of rawSteps) {
          if (isEvalStepFailed(st)) errCount++
        }
      } else if (entry.hasToolError) {
        errCount = 1
      }
      groups.push({
        runID: run.id,
        caseID: entry.evalCase.id,
        compareCaseID: current.row.caseID,
        resultID: entry.steps[0]?.resultID ?? null,
        groupKey: `${encodeURIComponent(current.row.caseID)}:${encodeURIComponent(run.id)}`,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        color: colorForRun(run.id),
        allowColorPick: true,
        stepCount: count,
        errorCount: errCount,
        steps: rawSteps,
      })
    }
    return groups
  })

  type MetricComparisonRow = {
    readonly runID: string
    readonly label: string
    readonly modelLabel: string | null
    readonly isBase: boolean
    readonly valueText: string
    readonly delta: EvalDeltaBadge | null
  }

  type MetricComparisonGroup = {
    readonly key: string
    readonly rows: readonly MetricComparisonRow[]
  }

  let metadataMetricGroups = $derived.by<MetricComparisonGroup[]>(() => {
    const current = displayedState
    if (!current) return []
    const { model: m, row: r } = current
    const baseEntry = r.entriesByRunID.get(m.baseRun.id) ?? null

    const buildRows = (
      pickValue: (entry: EvalCompareCaseEntry) => string | null,
      computeDelta: (
        base: EvalCompareCaseEntry,
        target: EvalCompareCaseEntry
      ) => EvalDeltaBadge | null
    ): MetricComparisonRow[] => {
      const rows: MetricComparisonRow[] = []
      for (const run of m.runs) {
        const entry = r.entriesByRunID.get(run.id)
        if (!entry) continue
        const val = pickValue(entry)
        if (!val) continue
        const isBase = run.id === m.baseRun.id
        rows.push({
          runID: run.id,
          label: labelForRun(run),
          modelLabel: evalRunModelQualifier(run),
          isBase,
          valueText: val,
          delta: !isBase && baseEntry ? computeDelta(baseEntry, entry) : null,
        })
      }
      return rows
    }

    const groups: MetricComparisonGroup[] = []

    const durationRows = buildRows(
      e => e.durationText || null,
      (b, t) => formatDurationDelta(b.duration, t.duration)
    )
    if (durationRows.length > 0) {
      groups.push({ key: 'duration', rows: durationRows })
    }

    const toolRows = buildRows(
      e =>
        e.toolCallCount > 0 || e.hasToolError ? String(e.toolCallCount) : null,
      (b, t) => formatCountDelta(b.toolCallCount, t.toolCallCount)
    )
    if (toolRows.length > 0) {
      groups.push({ key: 'Tool calls', rows: toolRows })
    }

    const tokenRows = buildRows(
      e => e.totalTokensText,
      (b, t) => formatTokenDelta(b.totalTokens, t.totalTokens)
    )
    if (tokenRows.length > 0) {
      groups.push({ key: 'total_tokens', rows: tokenRows })
    }

    const costRows = buildRows(
      e => e.costText,
      (b, t) =>
        formatCostDelta(
          b.cost,
          b.costCurrency,
          t.cost,
          t.costCurrency,
          m.currencyMode
        )
    )
    if (costRows.length > 0) {
      groups.push({ key: 'cost', rows: costRows })
    }

    return groups
  })

  let traceIDRows = $derived.by(() => {
    const current = displayedState
    if (!current) return []
    const out: {
      readonly runID: string
      readonly label: string
      readonly modelLabel: string | null
      readonly isBase: boolean
      readonly traceID: string
      readonly origin: 'experiment' | null
    }[] = []
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      const resultTraceID = entry?.traceID ?? null
      const experimentTraceID = !resultTraceID
        ? (run.traceID?.trim() ?? null)
        : null
      const traceID = resultTraceID ?? experimentTraceID
      if (!traceID) continue
      out.push({
        runID: run.id,
        label: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        traceID,
        origin: resultTraceID ? null : 'experiment',
      })
    }
    return out
  })

  function openTrace(event: MouseEvent, traceID: string) {
    if (!isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem('traces', traceID, 'push')
  }
</script>

{#snippet renderCompareCardTitle(
  name: string,
  modelLabel: string | null,
  isBase: boolean,
  className: string
)}
  <span
    class={className}
    title={formatCompareRunTitle(name, modelLabel, isBase)}
  >
    <span class="min-w-0 truncate">{name}</span>{#if isBase}<span
        class="shrink-0 text-secondary"
      >
        · base
      </span>{/if}
  </span>
{/snippet}

{#snippet renderCompareRunLabel(
  name: string,
  modelLabel: string | null,
  isBase: boolean,
  className: string,
  modelClass: string = 'text-subtle',
  prefix: string | null = null
)}
  <span
    class={className}
    title={formatCompareRunTitle(name, modelLabel, isBase, prefix)}
  >
    {#if prefix}<span class="shrink-0 {modelClass}">{prefix} ·</span>{/if}<span
      class="min-w-0 truncate"
    >
      {name}
    </span>{#if modelLabel}<span class="shrink-0 {modelClass}">
        · {modelLabel}
      </span>{/if}{#if isBase}<span class="shrink-0 text-secondary">
        · base
      </span>{/if}
  </span>
{/snippet}

<div
  class="eval-compare-details"
  class:eval-compare-details--plain={!showRunBackdrops}
>
  {#if !displayedState}
    <PaneHeader
      pill
      mode="title"
      title="Details"
      ariaLabel="Evaluation comparison details"
    />
    {#if error}
      <div
        class="flex items-center justify-between gap-2 p-4 text-sm text-error"
        role="alert"
      >
        <span class="min-w-0">{error}</span>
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
    {:else}
      <p class="eval-compare-details__empty">
        Select a test case to compare run details
      </p>
    {/if}
  {:else}
    {@const active = displayedState}
    <PaneHeader
      pill
      mode="title"
      title={active.row.name}
      ariaLabel="Evaluation comparison details"
    >
      {#snippet leading()}
        <HugeiconsIcon
          icon={GitCompareIcon}
          size={16}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      {/snippet}

      {#snippet metaRight()}
        <div
          class="header-icon-controls"
          role="group"
          aria-label="Comparison detail actions"
        >
          <button
            type="button"
            class="header-icon-button item-state tooltip tooltip-left"
            class:text-primary={showRunBackdrops}
            aria-pressed={showRunBackdrops}
            aria-label={showRunBackdrops
              ? 'Hide run colour backdrops'
              : 'Show run colour backdrops'}
            data-tip={showRunBackdrops
              ? 'Hide run colour backdrops'
              : 'Show run colour backdrops'}
            onclick={() => {
              showRunBackdrops = !showRunBackdrops
            }}
          >
            <HugeiconsIcon
              icon={PaintBucketIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
          <ValueCopyButton
            label="comparison"
            tooltip="Copy comparison JSON"
            loadText={loadComparisonJSON}
            sourceKey={active}
          />
          <IconButton
            label="Download comparison"
            tooltip="Download comparison JSON"
            aria-busy={downloadRead.pending}
            aria-disabled={downloadRead.pending}
            disabled={!displayedState}
            onclick={() => void downloadComparison()}
          >
            <HugeiconsIcon
              icon={Download01Icon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </IconButton>
        </div>
      {/snippet}
    </PaneHeader>

    {#if error}
      <div
        class="flex items-center justify-between gap-2 px-4 pt-2 text-xs text-error"
        role="alert"
      >
        <span class="min-w-0 truncate">{error}</span>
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

    {#if downloadRead.error}
      <p class="px-4 pt-2 text-xs text-error" role="alert">
        {downloadRead.error}
      </p>
    {/if}

    <div class="eval-compare-details__scroll">
      {#if active.model.graders.length > 0}
        <div class="eval-compare-details__section">
          {#each active.model.graders as graderName (graderName)}
            <div
              class="detail-property__group"
              role="group"
              aria-label={`${graderName} comparison`}
            >
              <div class="detail-property__header">
                <div class="detail-property__heading">
                  <span class="detail-property__key">{graderName}</span>
                </div>
              </div>
              <div class="compare-grade-list">
                {#each active.model.runs as run (run.id)}
                  {@const entry = active.row.entriesByRunID.get(run.id)}
                  {@const isBase = run.id === active.model.baseRun.id}
                  {@const runLabel = labelForRun(run)}
                  {@const modelLabel = evalRunModelQualifier(run)}
                  {@const cell = entry?.graderCells.get(graderName)}
                  {@const explanation =
                    entry?.graderExplanations.get(graderName) ?? null}
                  {@const delta = entry?.graderDeltas.get(graderName) ?? null}
                  <div
                    class="compare-grade-item"
                    style:--run-color={colorForRun(run.id)}
                  >
                    <div class="compare-grade-head">
                      <GraphColorPicker
                        scope={EVAL_COLOR_SCOPE}
                        identity={run.id}
                        label={`Colour for ${runLabel}`}
                        color={colorForRun(run.id)}
                        compact
                      />
                      {@render renderCompareCardTitle(
                        runLabel,
                        modelLabel,
                        isBase,
                        'compare-run-name'
                      )}
                      <span class="compare-verdict">
                        {#if !entry || !cell || (!cell.valueText && !cell.qualifier)}
                          <span class="text-xs text-subtle">
                            {entry ? 'No grade' : 'Not in run'}
                          </span>
                        {:else}
                          <span class="compare-verdict__score">
                            {#if cell.dot !== 'none'}
                              <span
                                class="eval-dot eval-dot--{cell.dot}"
                                aria-hidden="true"
                              ></span>
                            {/if}
                            <span>
                              {cell.valueText}{#if cell.qualifier}{cell.valueText
                                  ? ` ${cell.qualifier}`
                                  : cell.qualifier}{/if}
                            </span>
                          </span>
                        {/if}
                      </span>
                    </div>
                    {#if modelLabel || (!isBase && delta)}
                      <div class="compare-card-sub">
                        {#if modelLabel}
                          <span class="min-w-0 truncate">{modelLabel}</span>
                        {:else}
                          <span></span>
                        {/if}
                        {#if !isBase && delta}
                          <span class="delta-badge delta-badge--{delta.tone}">
                            {delta.text}
                          </span>
                        {/if}
                      </div>
                    {/if}
                    {#if explanation}
                      <p class="grade-explanation">{explanation}</p>
                    {/if}
                  </div>
                {/each}
              </div>
            </div>
          {/each}
        </div>
      {/if}

      {#if erroredRuns.length > 0}
        <div
          class="detail-property__group"
          role="group"
          aria-label="error_message"
        >
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">error_message</span>
            </div>
          </div>
          <div class="compare-error-list">
            {#each erroredRuns as errRun (errRun.runID)}
              <div
                class="compare-error-row"
                style:--run-color={colorForRun(errRun.runID)}
              >
                <div class="compare-error-row__head">
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={errRun.runID}
                    label={`Colour for ${errRun.name}`}
                    color={colorForRun(errRun.runID)}
                    compact
                  />
                  {@render renderCompareCardTitle(
                    errRun.name,
                    errRun.modelLabel,
                    errRun.isBase,
                    'compare-error-row__name'
                  )}
                  <div class="compare-error-row__copy">
                    <ValueCopyButton
                      label={`${errRun.name} error_message`}
                      tooltip="Copy error_message"
                      text={errRun.messages.join('\n')}
                      sourceKey={`${encodeURIComponent(errRun.runID)}:${encodeURIComponent(active.row.caseID)}:error`}
                      contextual
                    />
                  </div>
                </div>
                {#if errRun.modelLabel}
                  <div class="compare-card-sub">
                    <span class="min-w-0 truncate">{errRun.modelLabel}</span>
                  </div>
                {/if}
                {#each errRun.messages as msg, idx (`${errRun.runID}-${idx}`)}
                  <div class="compare-error-row__body">
                    <span class="compare-error-row__dot" aria-hidden="true"
                    ></span>
                    <div class="compare-error-row__msg">
                      <ExpandableValue
                        value={msg}
                        identity={`${encodeURIComponent(errRun.runID)}:${encodeURIComponent(active.row.caseID)}:err:${idx}:${msg}`}
                        valueClass="text-sm text-base-content whitespace-pre-wrap"
                      />
                    </div>
                  </div>
                {/each}
              </div>
            {/each}
          </div>
        </div>
      {/if}

      {#if outputEntries.length > 0}
        <div
          class="detail-property__group"
          role="group"
          aria-label="output comparison"
        >
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">output</span>
            </div>
            <ValueCopyButton
              label="compared outputs"
              tooltip="Copy compared outputs"
              loadText={loadAllOutputsText}
              sourceKey={active}
            />
          </div>
          <div class="stacked-outputs">
            {#each outputEntries as item (item.runID)}
              {@const singleText = item.entry.outputs
                .map(o =>
                  o.qualifier
                    ? `${o.qualifier}: ${attributeValueCopy(o.value)}`
                    : attributeValueCopy(o.value)
                )
                .join('\n')}
              <div
                class="stacked-output-card"
                style:--run-color={colorForRun(item.runID)}
              >
                <div class="stacked-output-card__head">
                  <GraphColorPicker
                    scope={EVAL_COLOR_SCOPE}
                    identity={item.runID}
                    label={`Colour for ${item.name}`}
                    color={colorForRun(item.runID)}
                    compact
                  />
                  {@render renderCompareCardTitle(
                    item.name,
                    item.modelLabel,
                    item.isBase,
                    'stacked-output-card__name'
                  )}
                  <div class="stacked-output-card__copy">
                    <ValueCopyButton
                      label={`${item.name} output`}
                      tooltip="Copy output"
                      text={singleText}
                      sourceKey={`${encodeURIComponent(item.runID)}:${encodeURIComponent(active.row.caseID)}`}
                      contextual
                    />
                  </div>
                </div>
                {#if item.modelLabel}
                  <div class="compare-card-sub">
                    <span class="min-w-0 truncate">{item.modelLabel}</span>
                  </div>
                {/if}
                <div class="stacked-output-card__body">
                  {#each item.entry.outputs as outItem (outItem.id)}
                    {#if outItem.qualifier}
                      <div class="text-xs text-subtle">{outItem.qualifier}</div>
                    {/if}
                    <AttributeValueView
                      value={outItem.value}
                      path={`output-${item.runID}-${outItem.id}`}
                    />
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        </div>
      {/if}

      {#if active.row.target}
        <div class="eval-compare-details__section">
          <table class="detail-fields w-full" aria-label="Test case target">
            <tbody>
              <DetailProperty
                fieldName="target"
                fieldType={active.row.target.kind}
                typedValue={active.row.target}
                jsonText={structuredValueText(active.row.target)}
                sourceKey={active}
              />
            </tbody>
          </table>
        </div>
      {/if}

      <div class="eval-compare-details__bubble">
        <EvalStepsBubble
          groups={stepsBubbleGroups}
          resetKey={active.row.caseID}
          jumpRequest={effectiveStepJump}
          {hydratedStepPayloads}
          {onRequestStepDetail}
          onJumpApplied={handleJumpApplied}
          onSelectedStepChange={step => {
            activeChartStep = step
          }}
        />
      </div>

      <div class="eval-compare-details__bubble">
        <EvalStepMetricsBubble
          groups={stepChartGroups}
          resetKey={active.row.caseID}
          selectedStep={activeChartStep}
          onSelectStep={handleChartStepSelect}
        />
      </div>

      <div class="eval-compare-details__bubble">
        <DetailBubble
          label="Metadata"
          disabled={metadataMetricGroups.length === 0 &&
            traceIDRows.length === 0}
        >
          <div class="compare-metadata-fields">
            {#each metadataMetricGroups as group (group.key)}
              <div
                class="detail-property__card item-state"
                role="group"
                aria-label={group.key}
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">{group.key}</span>
                  </div>
                </div>
                <div class="detail-property__body">
                  <div class="metric-runs-list">
                    {#each group.rows as mRow (mRow.runID)}
                      <div class="metric-runs-row">
                        <GraphColorPicker
                          scope={EVAL_COLOR_SCOPE}
                          identity={mRow.runID}
                          label={`Colour for ${mRow.label}`}
                          color={colorForRun(mRow.runID)}
                          compact
                        />
                        <span class="metric-runs-row__val">
                          {mRow.valueText}
                        </span>
                        {#if !mRow.isBase && mRow.delta}
                          <span
                            class="delta-badge delta-badge--{mRow.delta.tone}"
                          >
                            {mRow.delta.text}
                          </span>
                        {/if}
                        {@render renderCompareRunLabel(
                          mRow.label,
                          mRow.modelLabel,
                          mRow.isBase,
                          'metric-runs-row__right metric-runs-row__run text-subtle',
                          'text-subtle',
                          null
                        )}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            {/each}

            {#if traceIDRows.length > 0}
              <div
                class="detail-property__card item-state"
                role="group"
                aria-label="trace_id"
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">trace_id</span>
                  </div>
                </div>
                <div class="detail-property__body">
                  <div class="metric-runs-list">
                    {#each traceIDRows as tRow (tRow.runID)}
                      <div class="metric-runs-row">
                        <GraphColorPicker
                          scope={EVAL_COLOR_SCOPE}
                          identity={tRow.runID}
                          label={`Colour for ${tRow.label}`}
                          color={colorForRun(tRow.runID)}
                          compact
                        />
                        <a
                          class="trace-link"
                          href={itemHref('traces', tRow.traceID)}
                          title={tRow.traceID}
                          aria-label={`Open trace ${tRow.traceID}`}
                          onclick={event => openTrace(event, tRow.traceID)}
                        >
                          <Identifier value={tRow.traceID} />
                        </a>
                        {@render renderCompareRunLabel(
                          tRow.label,
                          tRow.modelLabel,
                          tRow.isBase,
                          'metric-runs-row__right metric-runs-row__run text-subtle',
                          'text-subtle',
                          tRow.origin === 'experiment' ? 'experiment' : null
                        )}
                      </div>
                    {/each}
                  </div>
                </div>
              </div>
            {/if}
          </div>
        </DetailBubble>
      </div>

      <div class="eval-compare-details__bubble">
        <DetailBubble
          label="Input"
          initialOpen={false}
          disabled={!active.row.input}
        >
          {#snippet action()}
            {#if active.row.input}
              <ValueCopyButton
                label="input"
                tooltip="Copy input"
                text={attributeValueCopy(active.row.input)}
                sourceKey={active}
              />
            {/if}
          {/snippet}
          {#if active.row.input}
            <div class="compare-input-body">
              <AttributeValueView value={active.row.input} path="input" />
            </div>
          {/if}
        </DetailBubble>
      </div>
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-compare-details {
    --eval-run-tint-pct: 6%;
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  :global(html[data-color-scheme='light']) .eval-compare-details {
    --eval-run-tint-pct: 5%;
  }

  .eval-compare-details__empty {
    @apply p-4 text-sm;
    color: var(--color-subtle);
  }

  .eval-compare-details__scroll {
    @apply flex min-h-0 flex-1 flex-col gap-1 overflow-y-auto pt-1 pb-4;
    scrollbar-width: thin;
  }

  .eval-compare-details__section,
  .eval-compare-details__bubble {
    @apply min-w-0;
  }

  .detail-property__group {
    @apply relative min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__header {
    @apply flex min-h-5 min-w-0 items-center gap-2;
  }

  .detail-property__header > :global(.value-copy) {
    @apply ml-auto size-5 shrink-0 self-start;
  }

  .detail-property__heading {
    min-width: 0;
    flex: 1;
    overflow-wrap: anywhere;
  }

  .detail-property__key {
    @apply min-w-0 font-sans text-xs;
    color: var(--color-primary);
    overflow-wrap: anywhere;
  }

  .detail-property__type {
    color: var(--color-subtle);
  }

  .compare-grade-list,
  .stacked-outputs,
  .compare-error-list {
    @apply mt-1.5 flex flex-col gap-2;
  }

  .compare-grade-item,
  .stacked-output-card,
  .compare-error-row {
    --json-editor-background: transparent;
    border-radius: var(--radius-lg);
    background: color-mix(
      in srgb,
      var(--run-color) var(--eval-run-tint-pct),
      transparent
    );
    padding: 0.625rem 0.75rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .compare-grade-item:hover,
  .compare-grade-item:focus-within,
  .stacked-output-card:hover,
  .stacked-output-card:focus-within,
  .compare-error-row:hover,
  .compare-error-row:focus-within {
    background: color-mix(
      in srgb,
      var(--run-color) calc(var(--eval-run-tint-pct) + 4%),
      transparent
    );
  }

  .eval-compare-details--plain .compare-grade-item,
  .eval-compare-details--plain .stacked-output-card,
  .eval-compare-details--plain .compare-error-row {
    background: transparent;
  }

  .eval-compare-details--plain .compare-grade-item:hover,
  .eval-compare-details--plain .compare-grade-item:focus-within,
  .eval-compare-details--plain .stacked-output-card:hover,
  .eval-compare-details--plain .stacked-output-card:focus-within,
  .eval-compare-details--plain .compare-error-row:hover,
  .eval-compare-details--plain .compare-error-row:focus-within {
    background: var(--item-hover-bg);
  }

  .compare-grade-head {
    @apply flex min-w-0 items-center gap-2 tabular-nums;
  }

  .compare-grade-head :global(.series-colour-edit--compact),
  .compare-error-row__head :global(.series-colour-edit--compact),
  .stacked-output-card__head :global(.series-colour-edit--compact) {
    margin-left: -0.5rem;
    margin-right: -0.5rem;
  }

  .compare-card-sub {
    @apply flex min-w-0 items-center justify-between gap-2 text-xs;
    padding-left: 1rem;
    color: var(--color-subtle);
  }

  .compare-run-name {
    @apply inline-flex min-w-0 flex-1 items-center gap-1.5 text-sm text-base-content;
  }

  .compare-verdict {
    @apply ml-auto inline-flex shrink-0 items-center gap-2 text-base-content;
  }

  .compare-verdict__score {
    @apply inline-flex items-center gap-1.5 whitespace-nowrap;
  }

  .grade-explanation {
    @apply m-0 text-sm;
    padding-left: 1rem;
    color: var(--color-subtle);
    line-height: 1.45;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .delta-badge {
    @apply shrink-0 text-xs tabular-nums;
  }

  .delta-badge--neg {
    color: var(--color-error);
  }

  .delta-badge--pos {
    color: var(--color-accent);
  }

  .delta-badge--flat {
    color: var(--color-subtle);
  }

  .compare-error-row__head {
    @apply flex min-w-0 items-center gap-2;
  }

  .compare-error-row__name {
    @apply inline-flex min-w-0 flex-1 items-center gap-1.5 text-sm text-base-content;
  }

  .compare-error-row__copy {
    @apply ml-auto shrink-0;
  }

  .compare-error-row__copy :global(.value-copy) {
    @apply size-6;
  }

  .compare-error-row:hover :global(.value-copy--contextual),
  .compare-error-row:focus-within :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .compare-error-row__body {
    display: grid;
    grid-template-columns: 0.5rem minmax(0, 1fr);
    column-gap: 0.5rem;
  }

  .compare-error-row__dot {
    @apply size-2 rounded-full bg-error;
    margin-top: calc((1lh - 0.5rem) / 2);
  }

  .compare-error-row__msg {
    @apply min-w-0 text-sm text-base-content;
    line-height: 1.5;
  }

  .compare-input-body {
    @apply min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .stacked-output-card__head {
    @apply flex min-w-0 items-center gap-2 text-sm;
    color: var(--color-base-content);
  }

  .stacked-output-card__name {
    @apply inline-flex min-w-0 flex-1 items-center gap-1.5 text-sm text-base-content;
  }

  .stacked-output-card__copy {
    @apply ml-auto shrink-0;
  }

  .stacked-output-card__copy :global(.value-copy) {
    @apply size-6;
  }

  .stacked-output-card:hover :global(.value-copy--contextual),
  .stacked-output-card:focus-within :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .stacked-output-card__body {
    @apply min-w-0 text-base-content;
    padding-left: 1rem;
    line-height: 1.5;
  }

  .compare-metadata-fields {
    @apply flex flex-col gap-0.5 pb-1;
  }

  .detail-property__card {
    @apply relative min-w-0 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__body {
    @apply min-w-0 pt-0.5;
  }

  .metric-runs-list {
    @apply flex flex-col gap-1 pt-0.5 tabular-nums;
  }

  .metric-runs-row {
    @apply flex min-h-5.5 min-w-0 items-center gap-1.5;
  }

  .metric-runs-row__val {
    @apply text-base-content;
  }

  .metric-runs-row__right {
    @apply ml-auto text-xs;
  }

  .metric-runs-row__run {
    @apply inline-flex min-w-0 items-center gap-1;
  }

  .trace-link {
    @apply shrink-0 cursor-pointer whitespace-nowrap underline underline-offset-2;
    color: var(--color-primary);
  }

  .trace-link:hover {
    opacity: 0.85;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-dot--pass {
    background-color: var(--color-accent);
  }

  .eval-dot--warn {
    background-color: var(--color-warning);
  }

  .eval-dot--fail {
    background-color: var(--color-error);
  }
</style>
