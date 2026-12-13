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
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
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
  import { themeSignal } from '@/state/theme.svelte'
  import '../eval-steps.css'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalCase, EvalStepDetail } from '@/types/eval-types'
  import {
    evalRunDisplayName,
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatCompareRunTitle,
  } from '../eval-format'
  import {
    isEvalStepFailed,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import CompareStepTintedCard from './CompareStepTintedCard.svelte'
  import StepTraceLink from '../StepTraceLink.svelte'
  import EvalStepsBubble, {
    type EvalStepsBubbleGroup,
  } from './EvalStepsBubble.svelte'
  import EvalAnnotationRows from './EvalAnnotationRows.svelte'
  import {
    resolveCaseAnnotationTarget,
    type EvalAnnotationDraftTarget,
    type EvalAnnotationHandlers,
    type EvalAnnotationTargetStatus,
  } from '../eval-annotations'
  import {
    EVAL_COLOR_SCOPE,
    defaultEvalRunColor,
    evalComparisonDownloadFilename,
    serializeEvalComparisonJSON,
    type EvalCompareCaseEntry,
    type EvalCompareModel,
    type EvalCompareRow,
  } from '../eval-compare'
  import {
    buildEvalCompareStoredMetadata,
    isPresentAttributeValue,
    type EvalCompareMetadataGroup,
  } from './eval-details'
  import EvalInlineDiff from './EvalInlineDiff.svelte'
  import {
    diffOutputValues,
    findMatchingBaseOutput,
    type StructuredOutputDiffResult,
  } from './eval-diff'
  import { floatingTooltip } from '../floating-tooltip'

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
    focusedStep?: EvalFocusedStep | null
    matchedStepIDs?: ReadonlySet<string> | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    annotations?: EvalAnnotationHandlers
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onConsumeStepJump?: (nonce: number) => void
    onUserSelectStep?: (step: EvalUserSelectedStep) => void
    onDisplayedStepChange?: (step: EvalUserSelectedStep | null) => void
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
    focusedStep = null,
    matchedStepIDs = null,
    hydratedStepPayloads,
    annotations,
    onRequestStepDetail,
    onConsumeStepJump,
    onUserSelectStep,
    onDisplayedStepChange,
    onRetry,
  }: Props = $props()

  function resolveAnnotationStatus(
    target: EvalAnnotationDraftTarget,
    fallbackTags?: readonly string[],
    fallbackNote?: string | null
  ): EvalAnnotationTargetStatus {
    if (annotations?.getState) {
      return annotations.getState(target, fallbackTags, fallbackNote)
    }
    return {
      tags: fallbackTags ?? [],
      note: fallbackNote ?? null,
      tagPending: false,
      notePending: false,
      tagError: null,
      noteError: null,
      noteSaved: false,
    }
  }

  // Retain the last valid compared case across refreshes so Copy and Download
  // always serialize the comparison currently shown in the pane.
  let displayedState = $state.raw<CompareDetailState | null>(
    untrack(() => (model && row ? { model, row } : null))
  )

  $effect.pre(() => {
    if (model && row) {
      if (displayedState?.model !== model || displayedState?.row !== row) {
        displayedState = { model, row }
      }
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

  let baseOutputItems = $derived.by(() => {
    const baseItem = outputEntries.find(item => item.isBase)
    return baseItem ? baseItem.entry.outputs : []
  })

  let outputDiffs = $derived.by(() => {
    const byKey = new Map<string, StructuredOutputDiffResult>()
    if (baseOutputItems.length === 0) {
      return {
        byKey,
        hasComparablePairs: false,
        hasAutoDiff: false,
      }
    }
    let hasComparablePairs = false
    let hasAutoDiff = false
    for (const item of outputEntries) {
      if (item.isBase) continue
      for (const outItem of item.entry.outputs) {
        const basePair = findMatchingBaseOutput(baseOutputItems, outItem)
        if (!basePair) continue
        hasComparablePairs = true
        const result = diffOutputValues(basePair.value, outItem.value)
        byKey.set(`${item.runID}\0${outItem.id}`, result)
        if (result.kind === 'diff') {
          hasAutoDiff = true
        }
      }
    }
    return {
      byKey,
      hasComparablePairs,
      hasAutoDiff,
    }
  })

  let manualDiffOverride = $state<boolean | null>(null)
  let lastDiffScopeKey = $state<string | null>(null)

  const diffScopeKey = $derived(
    displayedState
      ? `${displayedState.model.baseRun.id}\0${displayedState.row.caseID}\0${displayedState.row.compareKey}`
      : null
  )

  $effect.pre(() => {
    if (diffScopeKey !== lastDiffScopeKey) {
      lastDiffScopeKey = diffScopeKey
      manualDiffOverride = null
    }
  })

  const canToggleOutputDiff = $derived(outputDiffs.hasComparablePairs)
  const outputDiffEnabled = $derived(
    canToggleOutputDiff && (manualDiffOverride ?? outputDiffs.hasAutoDiff)
  )

  type CompareCaseAttributeEntry = {
    readonly runID: string
    readonly name: string
    readonly isBase: boolean
    readonly value: AttributeValue
  }

  function collectPresentCaseFieldEntries(
    state: CompareDetailState | null,
    pick: (tc: EvalCase) => AttributeValue | null
  ): CompareCaseAttributeEntry[] {
    if (!state) return []
    const out: CompareCaseAttributeEntry[] = []
    for (const run of state.model.runs) {
      const entry = state.row.entriesByRunID.get(run.id)
      if (!entry) continue
      const val = pick(entry.evalCase)
      if (!isPresentAttributeValue(val)) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        isBase: run.id === state.model.baseRun.id,
        value: val,
      })
    }
    return out
  }

  let targetEntries = $derived(
    collectPresentCaseFieldEntries(displayedState, tc => tc.target)
  )
  let inputEntries = $derived(
    collectPresentCaseFieldEntries(displayedState, tc => tc.input)
  )

  const loadAllInputsText = $derived.by(() => {
    const entries = inputEntries
    if (entries.length === 0) return undefined
    return async (signal: AbortSignal) => {
      signal.throwIfAborted()
      return entries
        .map(item => `${item.name}: ${attributeValueCopy(item.value)}`)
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
        currency: entry.costCurrency ?? run.costCurrency,
        stepCount: count,
        errorCount: errCount,
        steps: rawSteps,
      })
    }
    return groups
  })

  type CompareMetadataRenderBlock =
    | {
        readonly kind: 'shared'
        readonly id: string
        readonly items: readonly EvalCompareMetadataGroup[]
      }
    | {
        readonly kind: 'diff'
        readonly id: string
        readonly group: EvalCompareMetadataGroup
      }

  let compareMetadataGroups = $derived.by((): EvalCompareMetadataGroup[] => {
    const current = displayedState
    if (!current) return []
    const inputs = current.model.runs.map(run => {
      const entry = current.row.entriesByRunID.get(run.id)
      return {
        runID: run.id,
        label: labelForRun(run),
        isBase: run.id === current.model.baseRun.id,
        evalCase: entry?.evalCase ?? null,
      }
    })
    return buildEvalCompareStoredMetadata(inputs)
  })

  let compareMetadataBlocks = $derived.by((): CompareMetadataRenderBlock[] => {
    const blocks: CompareMetadataRenderBlock[] = []
    let sharedBatch: EvalCompareMetadataGroup[] = []
    const flushShared = () => {
      if (sharedBatch.length === 0) return
      blocks.push({
        kind: 'shared',
        id: `shared:${sharedBatch[0]!.id}`,
        items: sharedBatch,
      })
      sharedBatch = []
    }
    for (const group of compareMetadataGroups) {
      if (group.sharedValue !== null) {
        sharedBatch.push(group)
      } else {
        flushShared()
        blocks.push({
          kind: 'diff',
          id: group.id,
          group,
        })
      }
    }
    flushShared()
    return blocks
  })

  const active = $derived(displayedState)
  const compareAnnotationTarget = $derived(
    active
      ? resolveCaseAnnotationTarget(active.model.baseRun.dataset, {
          id: active.row.caseID,
          sourceCaseID: active.row.sourceCaseID,
          compareKey: active.row.compareKey,
        })
      : null
  )
  const hasCompareResultsBody = $derived(
    active
      ? active.model.graders.length > 0 ||
          erroredRuns.length > 0 ||
          outputEntries.length > 0 ||
          targetEntries.length > 0 ||
          inputEntries.length > 0 ||
          compareMetadataGroups.length > 0 ||
          compareAnnotationTarget !== null
      : false
  )
  const hasCompareTopBody = $derived(
    hasCompareResultsBody || Boolean(error) || Boolean(downloadRead.error)
  )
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

<div
  class="eval-compare-details"
  class:eval-compare-details--plain={!showRunBackdrops}
  data-empty-results={!hasCompareTopBody ? 'true' : undefined}
  role={displayedState ? 'region' : undefined}
  aria-label={displayedState ? 'Evaluation comparison details' : undefined}
>
  {#if !active}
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
    {#snippet compareLeadingIcon()}
      <HugeiconsIcon
        icon={GitCompareIcon}
        size={16}
        strokeWidth={1.5}
        class="shrink-0 text-subtle"
        aria-hidden="true"
      />
    {/snippet}
    {#snippet compareHeaderActions()}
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

    {#snippet resultsSection()}
      <DetailBubble
        label="Results"
        layoutKey="Results"
        icon={compareLeadingIcon}
        action={compareHeaderActions}
        initialOpen={true}
      >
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

        {#if hasCompareResultsBody}
          <div class="eval-compare-details__results">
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
                        {@const delta =
                          entry?.graderDeltas.get(graderName) ?? null}
                        {@const graderTraceRef =
                          entry?.graderTraceRefs.get(graderName) ?? null}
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
                            {#if graderTraceRef}
                              <StepTraceLink
                                variant="icon"
                                traceId={graderTraceRef.traceId}
                                spanId={graderTraceRef.spanId}
                              />
                            {/if}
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
                              {#if !isBase && delta}
                                <span
                                  class="delta-badge delta-badge--{delta.tone}"
                                >
                                  {delta.text}
                                </span>
                              {/if}
                            </span>
                          </div>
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
                      {#each errRun.messages as msg, idx (`${errRun.runID}-${idx}`)}
                        <div class="compare-error-row__body">
                          <span
                            class="compare-error-row__dot"
                            aria-hidden="true"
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
                  <div class="output-header-actions">
                    {#if canToggleOutputDiff}
                      <button
                        type="button"
                        class="output-diff-toggle tooltip tooltip-left"
                        class:output-diff-toggle--active={outputDiffEnabled}
                        aria-pressed={outputDiffEnabled}
                        data-tip={outputDiffEnabled
                          ? 'Hide inline output diff'
                          : 'Show inline output diff'}
                        onclick={() => {
                          manualDiffOverride = !outputDiffEnabled
                        }}
                      >
                        Diff
                      </button>
                    {/if}
                    <ValueCopyButton
                      label="compared outputs"
                      tooltip="Copy compared outputs"
                      loadText={loadAllOutputsText}
                      sourceKey={active}
                    />
                  </div>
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
                      <div class="stacked-output-card__body">
                        {#each item.entry.outputs as outItem (outItem.id)}
                          {@const diffResult =
                            outputDiffEnabled && !item.isBase
                              ? outputDiffs.byKey.get(
                                  `${item.runID}\0${outItem.id}`
                                )
                              : undefined}
                          {#if outItem.qualifier}
                            <div class="text-xs text-subtle">
                              {outItem.qualifier}
                            </div>
                          {/if}
                          {#if diffResult?.kind === 'identical'}
                            <div class="eval-output-diff-note">
                              Identical to base
                            </div>
                          {:else if diffResult?.kind === 'diff'}
                            <EvalInlineDiff
                              segments={diffResult.segments}
                              mono={diffResult.isStructured}
                              identity={`${encodeURIComponent(active.model.baseRun.id)}:${encodeURIComponent(item.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(outItem.id)}`}
                            />
                          {:else}
                            {#if diffResult?.kind === 'low-overlap'}
                              <div class="eval-output-diff-note">
                                Diff skipped: outputs differ completely
                              </div>
                            {:else if diffResult?.kind === 'too-large'}
                              <div class="eval-output-diff-note">
                                Diff skipped: output too large
                              </div>
                            {/if}
                            <AttributeValueView
                              value={outItem.value}
                              path={`output-${item.runID}-${outItem.id}`}
                              markdown={true}
                            />
                          {/if}
                        {/each}
                      </div>
                    </div>
                  {/each}
                </div>
              </div>
            {/if}

            {#if active.row.target}
              <div class="eval-compare-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Test case target"
                >
                  <tbody>
                    <DetailProperty
                      fieldName="target"
                      fieldType={active.row.target.kind}
                      typedValue={active.row.target}
                      jsonText={structuredValueText(active.row.target)}
                      markdown={true}
                      sourceKey={active}
                    />
                  </tbody>
                </table>
              </div>
            {:else if targetEntries.length > 0}
              <div
                class="detail-property__group"
                role="group"
                aria-label="target comparison"
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">target</span>
                  </div>
                </div>
                <div class="compare-step-tinted-list">
                  {#each targetEntries as item (item.runID)}
                    <CompareStepTintedCard
                      runName={item.name}
                      isBase={item.isBase}
                      color={colorForRun(item.runID)}
                      fieldName="target"
                      value={item.value}
                      markdown={true}
                      sourceKey={`${encodeURIComponent(item.runID)}:${encodeURIComponent(active.row.caseID)}:target`}
                      path={`target-${item.runID}`}
                    />
                  {/each}
                </div>
              </div>
            {/if}

            {#if active.row.input}
              <div class="eval-compare-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Test case input"
                >
                  <tbody>
                    <DetailProperty
                      fieldName="input"
                      fieldType={active.row.input.kind}
                      typedValue={active.row.input}
                      jsonText={structuredValueText(active.row.input)}
                      markdown={true}
                      sourceKey={active}
                    />
                  </tbody>
                </table>
              </div>
            {:else if inputEntries.length > 0}
              <div
                class="detail-property__group"
                role="group"
                aria-label="input comparison"
              >
                <div class="detail-property__header">
                  <div class="detail-property__heading">
                    <span class="detail-property__key">
                      input{#if !active.row.input && inputEntries.length > 1}<span
                          class="text-subtle"
                        >
                          {' · '}
                        </span><span class="detail-property__origin">
                          differs
                        </span>{/if}
                    </span>
                  </div>
                  <ValueCopyButton
                    label="compared inputs"
                    tooltip="Copy compared inputs"
                    loadText={loadAllInputsText}
                    sourceKey={active}
                  />
                </div>
                <div class="compare-step-tinted-list">
                  {#each inputEntries as item (item.runID)}
                    <CompareStepTintedCard
                      runName={item.name}
                      isBase={item.isBase}
                      color={colorForRun(item.runID)}
                      fieldName="input"
                      value={item.value}
                      markdown={true}
                      sourceKey={`${encodeURIComponent(item.runID)}:${encodeURIComponent(active.row.caseID)}:input`}
                      path={`input-${item.runID}`}
                    />
                  {/each}
                </div>
              </div>
            {/if}

            {#if compareAnnotationTarget && active}
              {@const annState = resolveAnnotationStatus(
                compareAnnotationTarget,
                active.row.localTags,
                active.row.localNote
              )}
              {@const runCount = active.model.runs.length}
              <div class="eval-compare-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Local annotations"
                >
                  <tbody>
                    <EvalAnnotationRows
                      target={compareAnnotationTarget}
                      tags={annState.tags}
                      note={annState.note}
                      tagQualifier={`local · across ${runCount} ${runCount === 1 ? 'run' : 'runs'}`}
                      suggestions={annotations?.suggestions ?? []}
                      tagPending={annState.tagPending}
                      notePending={annState.notePending}
                      tagError={annState.tagError}
                      noteError={annState.noteError}
                      noteSaved={annState.noteSaved}
                      onAddTag={annotations?.onAddTag}
                      onRemoveTag={annotations?.onRemoveTag}
                      onSaveNote={annotations?.onSaveNote}
                      onClearErrors={annotations?.onClearErrors}
                    />
                  </tbody>
                </table>
              </div>
            {/if}

            {#if compareMetadataGroups.length > 0}
              <div class="compare-metadata-fields">
                {#each compareMetadataBlocks as block (block.id)}
                  {#if block.kind === 'shared'}
                    <table
                      class="detail-fields w-full"
                      aria-label="Test case metadata"
                    >
                      <tbody>
                        {#each block.items as group (group.id)}
                          {#if group.sharedValue}
                            <DetailProperty
                              fieldName={group.key}
                              origin={group.origin ??
                                (group.id.startsWith('meta:')
                                  ? 'metadata'
                                  : 'extras')}
                              fieldType={group.sharedValue.kind}
                              typedValue={group.sharedValue}
                              fieldKind="attribute"
                              fieldSource="eval"
                              sourceKey={active}
                            />
                          {/if}
                        {/each}
                      </tbody>
                    </table>
                  {:else}
                    {@const group = block.group}
                    {@const metaOrigin =
                      group.origin ??
                      (group.id.startsWith('meta:') ? 'metadata' : 'extras')}
                    <div
                      class="detail-property__card item-state"
                      role="group"
                      aria-label={group.key}
                    >
                      <div class="detail-property__header">
                        <div class="detail-property__heading">
                          <span class="detail-property__key">
                            {group.key}<span class="text-subtle">
                              {' · '}
                            </span><span class="detail-property__origin">
                              {metaOrigin}
                            </span>
                          </span>
                        </div>
                      </div>
                      <div class="detail-property__body">
                        <div class="dot-metric-list">
                          {#each group.rows as mRow (mRow.id)}
                            <div
                              class="dot-metric-row"
                              use:floatingTooltip={mRow.isBase
                                ? `${mRow.label} · base`
                                : mRow.label}
                            >
                              <div class="dot-metric-row__left">
                                <span
                                  class="eval-dot dot-metric-row__dot shrink-0"
                                  style:background-color={colorForRun(
                                    mRow.runID
                                  )}
                                  aria-hidden="true"
                                ></span>
                                <span class="sr-only">
                                  {mRow.label}{mRow.isBase
                                    ? ' (base)'
                                    : ''}:{' '}
                                </span>
                                {#if mRow.qualifier}
                                  <span class="shrink-0 text-xs text-subtle">
                                    {mRow.qualifier}
                                  </span>
                                {/if}
                                <div class="dot-metric-row__val min-w-0">
                                  <AttributeValueView
                                    value={mRow.value}
                                    path={`${group.key}-${mRow.id}`}
                                  />
                                </div>
                                {#if mRow.isBase}
                                  <span class="shrink-0 text-xs text-secondary">
                                    · base
                                  </span>
                                {/if}
                              </div>
                            </div>
                          {/each}
                        </div>
                      </div>
                    </div>
                  {/if}
                {/each}
              </div>
            {/if}
          </div>
        {/if}
      </DetailBubble>
    {/snippet}

    {#snippet stepsSection()}
      <EvalStepsBubble
        groups={stepsBubbleGroups}
        resetKey={active.row.caseID}
        jumpRequest={effectiveStepJump}
        {focusedStep}
        {matchedStepIDs}
        {hydratedStepPayloads}
        {onRequestStepDetail}
        onJumpApplied={handleJumpApplied}
        {onUserSelectStep}
        {onDisplayedStepChange}
      />
    {/snippet}

    {@const visibleSections = [
      { id: 'results', content: resultsSection },
      ...(stepsBubbleGroups.length > 0
        ? [{ id: 'steps', content: stepsSection }]
        : []),
    ]}
    <DetailStack
      label="Evaluation comparison section stack"
      storageKey="eval-compare-detail-section-sizes"
      defaultWeights={{ Results: 0.45, Steps: 0.55 }}
      sections={visibleSections}
    />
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

  .eval-compare-details__section {
    @apply min-w-0;
  }

  .eval-compare-details
    :global(
      [data-detail-section='results']
        > details
        > .detail-bubble__heading
        .detail-bubble__title-row
        > .truncate
    ) {
    color: var(--color-base-content);
  }

  .eval-compare-details[data-empty-results='true']
    :global([data-detail-section='results'] .detail-bubble__content) {
    display: none;
  }

  .eval-compare-details__results {
    @apply flex min-w-0 flex-col gap-1 pt-1;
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

  .output-header-actions {
    @apply ml-auto flex shrink-0 items-center gap-1 self-start;
  }

  .output-header-actions :global(.value-copy) {
    @apply size-5 shrink-0;
  }

  .output-diff-toggle {
    @apply inline-flex h-5 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent px-1.5 font-sans text-xs font-normal;
    color: var(--color-subtle);
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      color var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  .output-diff-toggle:hover {
    background-color: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .output-diff-toggle--active,
  .output-diff-toggle[aria-pressed='true'] {
    background-color: var(--item-selected-bg);
    color: var(--color-base-content);
  }

  .output-diff-toggle--active:hover,
  .output-diff-toggle[aria-pressed='true']:hover {
    background-color: var(--item-hover-bg);
  }

  .output-diff-toggle:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .eval-output-diff-note {
    @apply text-xs text-subtle;
    line-height: 1.5;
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

  .detail-property__origin {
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

  .compare-run-name {
    @apply inline-flex min-w-0 items-center gap-1.5 text-sm text-base-content;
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
    color: var(--eval-pass-color);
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

  .compare-step-tinted-list {
    @apply mt-1 flex flex-col gap-1.5;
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
    @apply flex flex-col gap-0.5 pt-1 pb-1;
  }

  .detail-property__card {
    --json-editor-background: transparent;
    @apply relative min-w-0 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__body {
    @apply min-w-0 pt-0.5;
  }

  .dot-metric-list {
    @apply flex flex-col gap-1 pt-0.5;
  }

  .dot-metric-row {
    @apply flex min-h-5.5 min-w-0 items-baseline justify-between gap-2;
  }

  .dot-metric-row__left {
    @apply flex min-w-0 items-baseline gap-2 text-sm;
  }

  .dot-metric-row__dot {
    @apply self-start;
    margin-top: calc((1lh - 0.5rem) / 2);
  }

  .dot-metric-row__val :global(.attribute-value) {
    @apply text-sm tabular-nums;
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-dot--pass {
    background-color: var(--eval-pass-color);
  }

  .eval-dot--warn {
    background-color: var(--color-warning);
  }

  .eval-dot--fail {
    background-color: var(--color-error);
  }
</style>
