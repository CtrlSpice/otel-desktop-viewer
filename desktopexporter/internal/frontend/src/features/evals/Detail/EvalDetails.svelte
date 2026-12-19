<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Download01Icon, TestTube01Icon } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import DisclosureSignalCard from '@/components/shared/Cards/DisclosureSignalCard.svelte'
  import ValueSyntax from '@/components/shared/Code/ValueSyntax.svelte'
  import {
    compactValueTokens,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { createRead } from '@/services/reads'
  import type { AttributeValue } from '@/types/api-types'
  import type {
    EvalRunDetail,
    EvalStep,
    EvalStepDetail,
  } from '@/types/eval-types'
  import { escapeForSelector } from '@/components/shared/Tables/table-keyboard-nav'
  import { formatDuration } from '@/utils/time'
  import '../eval-steps.css'
  import { evalRunDisplayName } from '../eval-format'
  import {
    atomicTraceRef,
    isEvalStepFailed,
    isToolStepKind,
    resolveEvalStepTree,
    resolveTurnGroupForStep,
    stepDisplayName,
    toolStepPreviewDescription,
    type EvalFocusFailedStepRequest,
  } from '../eval-steps'
  import EvalStepIcon from '../EvalStepIcon.svelte'
  import StepTraceLink from '../StepTraceLink.svelte'
  import ReferencedTracesRow from './ReferencedTracesRow.svelte'
  import SharedPromptValue from './SharedPromptValue.svelte'
  import EvalAnnotationRows from './EvalAnnotationRows.svelte'
  import CompareDetailRunPicker, {
    type CompareDetailRunOption,
  } from './CompareDetailRunPicker.svelte'
  import {
    resolveCaseAnnotationTarget,
    resolveExperimentAnnotationTarget,
    type EvalAnnotationDraftTarget,
    type EvalAnnotationHandlers,
    type EvalAnnotationTargetStatus,
  } from '../eval-annotations'
  import {
    buildEvalDetailGraders,
    buildEvalStepExtrasAttributes,
    buildEvalStoredMetadataAttributes,
    evalSelectionDownloadFilename,
    formatSingleCost,
    isPresentAttributeValue,
    serializeEvalSelectionJSON,
    splitSharedCasePromptPrefix,
    splitTokenBreakdown,
    type EvalDetailSelection,
  } from './eval-details'

  type Props = {
    selection: EvalDetailSelection | null
    run?: EvalRunDetail | null
    loading?: boolean
    error?: string | null
    runColor?: string
    runDisplayName?: string
    showRunQualifier?: boolean
    compareRuns?: readonly CompareDetailRunOption[]
    regionLabel?: string
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    focusFailedStepRequest?: EvalFocusFailedStepRequest | null
    onConsumeFocusFailedStep?: (nonce: number) => void
    annotations?: EvalAnnotationHandlers
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onSelectCompareRun?: (runID: string) => void
    onRetry?: () => void
  }

  type OutputEntry = {
    readonly id: string
    readonly qualifier?: string
    readonly value: AttributeValue
    readonly traceId?: string | null
  }

  type ErrorEntry = {
    readonly id: string
    readonly qualifier?: string
    readonly message: string
  }

  let {
    selection,
    run = null,
    loading = false,
    error = null,
    runColor = 'var(--color-primary)',
    runDisplayName,
    showRunQualifier = false,
    compareRuns,
    regionLabel = 'Evaluation details',
    hydratedStepPayloads,
    focusFailedStepRequest = null,
    onConsumeFocusFailedStep,
    annotations,
    onRequestStepDetail,
    onSelectCompareRun,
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
    }
  }

  function stepPayloadKey(runID: string, stepID: string): string {
    return `${encodeURIComponent(runID)}:${encodeURIComponent(stepID)}`
  }

  function sameSelection(
    left: EvalDetailSelection | null,
    right: EvalDetailSelection | null
  ): boolean {
    if (left === right) return true
    if (!left || !right) return false
    if (
      left.kind !== right.kind ||
      left.run !== right.run ||
      left.evalCase !== right.evalCase ||
      left.caseIndex !== right.caseIndex
    ) {
      return false
    }
    if (left.kind === 'case') return true
    if (left.kind === 'repeat' && right.kind === 'repeat') {
      return (
        left.result === right.result && left.repeatIndex === right.repeatIndex
      )
    }
    if (left.kind === 'step' && right.kind === 'step') {
      return (
        left.result === right.result &&
        left.step === right.step &&
        left.repeatIndex === right.repeatIndex &&
        left.stepIndex === right.stepIndex &&
        left.turnSteps === right.turnSteps
      )
    }
    return false
  }

  // Retain the displayed selection during refreshes so Copy and Download
  // always serialize the record currently shown in the pane.
  let displayedSelection = $state.raw<EvalDetailSelection | null>(
    untrack(() => selection)
  )

  $effect.pre(() => {
    if (selection !== null) {
      if (!sameSelection(displayedSelection, selection)) {
        displayedSelection = selection
      }
    } else if (!loading) {
      displayedSelection = null
    }
  })

  const downloadRead = createRead<void>({
    group: null,
    errorMessage: 'Download failed',
  })

  $effect(() => {
    void displayedSelection
    downloadRead.clear()
  })

  function selectionIdentityKey(
    sel: EvalDetailSelection | null
  ): string | null {
    if (!sel) return null
    if (sel.kind === 'step') {
      return `step:${encodeURIComponent(sel.run.id)}:${encodeURIComponent(sel.evalCase.id)}:${encodeURIComponent(sel.result.id)}:${encodeURIComponent(sel.step.id)}`
    }
    if (sel.kind === 'repeat') {
      return `repeat:${encodeURIComponent(sel.run.id)}:${encodeURIComponent(sel.evalCase.id)}:${encodeURIComponent(sel.result.id)}`
    }
    return `case:${encodeURIComponent(sel.run.id)}:${encodeURIComponent(sel.evalCase.id)}`
  }

  let panelEl = $state<HTMLDivElement | null>(null)
  let lastScrollIdentityKey = $state<string | null>(
    untrack(() => selectionIdentityKey(displayedSelection))
  )

  $effect(() => {
    const key = selectionIdentityKey(displayedSelection)
    if (key !== lastScrollIdentityKey) {
      lastScrollIdentityKey = key
      for (const disclosure of panelEl?.querySelectorAll<HTMLElement>(
        '.detail-bubble__disclosure'
      ) ?? []) {
        disclosure.scrollTop = 0
      }
    }
  })

  let lastFocusFailedStepNonce = 0

  $effect(() => {
    const req = focusFailedStepRequest
    const current = displayedSelection
    if (!req || req.nonce === lastFocusFailedStepNonce) return
    if (
      current?.kind !== 'step' ||
      current.run.id !== req.runID ||
      current.evalCase.id !== req.caseID ||
      current.result.id !== req.resultID
    ) {
      return
    }
    const hasMatchingChild = displayedTurnSteps.some(s => s.id === req.stepID)
    if (!hasMatchingChild) return
    const host = panelEl
    if (!host) return
    const selector = `[data-turn-tool-step="${escapeForSelector(req.stepID)}"]`
    const targetEl = host.querySelector<HTMLElement>(selector)
    if (!targetEl) return
    lastFocusFailedStepNonce = req.nonce
    onConsumeFocusFailedStep?.(req.nonce)
    const details = targetEl.closest<HTMLDetailsElement>(
      'details.detail-bubble__disclosure'
    )
    const wasClosed = Boolean(details && !details.open)
    const scrollTargetIntoView = () => {
      const latest = panelEl?.querySelector<HTMLElement>(selector)
      latest?.scrollIntoView?.({ block: 'center', inline: 'nearest' })
    }
    if (wasClosed && details) {
      let settled = false
      const finish = () => {
        if (settled) return
        settled = true
        details.removeEventListener('toggle', finish)
        // Wait two ticks so DetailBubble's ontoggle scroll restoration runs first.
        void tick()
          .then(() => tick())
          .then(scrollTargetIntoView)
      }
      details.addEventListener('toggle', finish, { once: true })
      const summary = details.querySelector<HTMLElement>(
        ':scope > summary.detail-bubble__heading'
      )
      if (summary) summary.click()
      else details.open = true
      setTimeout(finish, 50)
    }
    const expandBtn = targetEl.querySelector<HTMLButtonElement>(
      'button[aria-expanded="false"]'
    )
    expandBtn?.click()
    if (!wasClosed) {
      void tick().then(scrollTargetIntoView)
    }
  })

  function mergeHydratedStep(runID: string, rawStep: EvalStep): EvalStep {
    const detail = hydratedStepPayloads?.get(stepPayloadKey(runID, rawStep.id))
    if (!detail) return rawStep
    return {
      ...detail.step,
      errorPatternKey: detail.step.errorPatternKey ?? rawStep.errorPatternKey,
      inputPreview: detail.step.inputPreview ?? rawStep.inputPreview,
    }
  }

  let rawTurnGroup = $derived.by(() => {
    const current = displayedSelection
    if (current?.kind !== 'step') return null
    const resolved = resolveTurnGroupForStep(
      current.result.steps,
      current.step.id
    )
    if (resolved) {
      if (
        resolved.turnSteps.length === 0 &&
        (current.turnSteps?.length ?? 0) > 0
      ) {
        return {
          rootStep: resolved.rootStep,
          turnSteps: current.turnSteps!,
        }
      }
      return resolved
    }
    return {
      rootStep: current.step,
      turnSteps: current.turnSteps ?? [],
    }
  })

  let displayedStep = $derived.by((): EvalStep | null => {
    const current = displayedSelection
    const group = rawTurnGroup
    if (current?.kind !== 'step' || !group) return null
    return mergeHydratedStep(current.run.id, group.rootStep)
  })

  let displayedTurnSteps = $derived.by((): readonly EvalStep[] => {
    const current = displayedSelection
    const group = rawTurnGroup
    if (current?.kind !== 'step' || !group || group.turnSteps.length === 0) {
      return []
    }
    return group.turnSteps.map(ts => mergeHydratedStep(current.run.id, ts))
  })

  let effectiveSelection = $derived.by((): EvalDetailSelection | null => {
    const current = displayedSelection
    if (!current) return null
    if (current.kind === 'step' && displayedStep) {
      return {
        ...current,
        step: displayedStep,
        turnSteps: displayedTurnSteps,
      }
    }
    return current
  })

  function stepHasLoadedPayload(runID: string, step: EvalStep): boolean {
    if (step.payloadsLoaded === true) return true
    if (hydratedStepPayloads?.has(stepPayloadKey(runID, step.id))) {
      return true
    }
    if (step.payloadsLoaded === false) return false
    return step.input !== null || step.output !== null || step.extras !== null
  }

  const seenHydratedKeys = new Set<string>()
  const requestedStepByKey = new Map<string, EvalStep>()

  $effect(() => {
    const currentPayloads = hydratedStepPayloads
    for (const seenKey of seenHydratedKeys) {
      if (!currentPayloads?.has(seenKey)) {
        seenHydratedKeys.delete(seenKey)
        requestedStepByKey.delete(seenKey)
      }
    }
    if (currentPayloads) {
      for (const key of currentPayloads.keys()) {
        seenHydratedKeys.add(key)
      }
    }

    const current = displayedSelection
    const group = rawTurnGroup
    if (current?.kind !== 'step' || !group || !onRequestStepDetail) return
    const runID = current.run.id
    const rawSteps = [group.rootStep, ...group.turnSteps]
    for (const rawStep of rawSteps) {
      const merged = mergeHydratedStep(runID, rawStep)
      if (stepHasLoadedPayload(runID, merged)) continue
      const key = stepPayloadKey(runID, rawStep.id)
      if (requestedStepByKey.get(key) !== rawStep) {
        requestedStepByKey.set(key, rawStep)
        untrack(() => {
          onRequestStepDetail(runID, rawStep.id)
        })
      }
    }
  })

  let resolvedRepeatIndex = $derived.by((): number => {
    const current = effectiveSelection
    if (!current || current.kind === 'case') return 0
    if (current.kind === 'repeat') return current.repeatIndex
    if (current.repeatIndex !== undefined) return current.repeatIndex
    const idx = current.evalCase.results.findIndex(
      r => r.id === current.result.id
    )
    return current.result.repeatIndex ?? Math.max(0, idx)
  })

  let resolvedStepIndex = $derived.by((): number => {
    const current = effectiveSelection
    if (!current || current.kind !== 'step') return 0
    const grouped = resolveEvalStepTree(current.result.steps)
    const rootIdx = grouped.findIndex(node => node.step.id === current.step.id)
    if (rootIdx >= 0) return rootIdx
    if (current.stepIndex !== undefined) return current.stepIndex
    const idx = current.result.steps.findIndex(s => s.id === current.step.id)
    if (idx >= 0) return idx
    return Math.max(0, current.step.ordinal ?? 0)
  })

  let graders = $derived(
    effectiveSelection && effectiveSelection.kind !== 'step'
      ? buildEvalDetailGraders(effectiveSelection)
      : []
  )

  let storedMetadataAttributes = $derived(
    effectiveSelection
      ? buildEvalStoredMetadataAttributes(effectiveSelection)
      : []
  )

  let copyLabel = $derived(
    effectiveSelection?.kind === 'step'
      ? 'step'
      : effectiveSelection?.kind === 'repeat'
        ? 'repeat'
        : 'test case'
  )

  const loadRecordJSON = $derived.by(() => {
    const current = effectiveSelection
    return current
      ? async (signal: AbortSignal) => {
          signal.throwIfAborted()
          return serializeEvalSelectionJSON(current)
        }
      : undefined
  })

  async function downloadRecord() {
    const current = effectiveSelection
    if (!current || downloadRead.pending) return
    await downloadRead.load(async signal => {
      signal.throwIfAborted()
      const text = serializeEvalSelectionJSON(current)
      signal.throwIfAborted()
      if (effectiveSelection !== current) return
      const blob = new Blob([text], { type: 'application/json' })
      const objectURL = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = objectURL
      anchor.download = evalSelectionDownloadFilename(current)
      try {
        document.body.append(anchor)
        anchor.click()
      } finally {
        anchor.remove()
        setTimeout(() => URL.revokeObjectURL(objectURL), 1000)
      }
    })
  }

  let caseOutputs = $derived.by((): OutputEntry[] => {
    const current = effectiveSelection
    if (!current || current.kind === 'step') {
      return []
    }
    if (current.kind === 'repeat') {
      return isPresentAttributeValue(current.result.output)
        ? [
            {
              id: current.result.id,
              value: current.result.output,
              traceId: current.result.traceId,
            },
          ]
        : []
    }
    const results = current.evalCase.results
    if (results.length === 1) {
      const only = results[0]
      return isPresentAttributeValue(only.output)
        ? [{ id: only.id, value: only.output, traceId: only.traceId }]
        : []
    }
    return []
  })

  let caseErrors = $derived.by((): ErrorEntry[] => {
    const current = effectiveSelection
    if (!current || current.kind === 'step') {
      return []
    }
    if (current.kind === 'repeat') {
      const msg = current.result.errorMessage?.trim()
      return msg ? [{ id: current.result.id, message: msg }] : []
    }
    const results = current.evalCase.results
    if (results.length === 1) {
      const only = results[0]
      const msg = only.errorMessage?.trim()
      return msg ? [{ id: only.id, message: msg }] : []
    }
    return []
  })

  let caseTarget = $derived.by((): AttributeValue | null => {
    const current = effectiveSelection
    if (!current || current.kind === 'step') {
      return null
    }
    return isPresentAttributeValue(current.evalCase.target)
      ? current.evalCase.target
      : null
  })

  let caseInput = $derived.by((): AttributeValue | null => {
    const current = effectiveSelection
    if (!current || current.kind === 'step') {
      return null
    }
    return isPresentAttributeValue(current.evalCase.input)
      ? current.evalCase.input
      : null
  })

  let splitCaseInput = $derived.by(() => {
    const current = effectiveSelection
    const input = caseInput
    if (
      !current ||
      !input ||
      input.kind !== 'string' ||
      structuredValueText(input) !== undefined
    ) {
      return null
    }
    const fullInputs: string[] = []
    const previews: string[] = []
    for (const sibling of current.run.cases) {
      if (sibling.input?.kind === 'string' && sibling.input.value.trim()) {
        fullInputs.push(sibling.input.value)
      }
      const preview = sibling.inputPreview?.trim()
      if (preview) {
        previews.push(preview)
      }
    }
    return splitSharedCasePromptPrefix(input.value, { fullInputs, previews })
  })

  const caseAnnotationTarget = $derived(
    effectiveSelection && effectiveSelection.kind !== 'step'
      ? resolveCaseAnnotationTarget(
          effectiveSelection.run.dataset,
          effectiveSelection.evalCase
        )
      : null
  )
  const experimentAnnotationTarget = $derived(
    !displayedSelection && run
      ? resolveExperimentAnnotationTarget(run.id)
      : null
  )

  const repeatDuration = $derived(
    effectiveSelection?.kind === 'repeat'
      ? effectiveSelection.result.duration
      : null
  )
  const repeatTokenParts = $derived.by(() => {
    const current = effectiveSelection
    if (current?.kind !== 'repeat') return null
    const res = current.result
    return splitTokenBreakdown(
      res.totalTokens,
      res.inputTokens,
      res.outputTokens,
      res.cacheTokens ?? null,
      res.reasoningTokens ?? null
    )
  })
  const repeatTokensCopy = $derived.by(() => {
    if (!repeatTokenParts) return null
    return repeatTokenParts.detailText
      ? `${repeatTokenParts.primaryText} ${repeatTokenParts.detailText}`
      : repeatTokenParts.primaryText
  })
  const repeatCostText = $derived.by(() => {
    const current = effectiveSelection
    if (current?.kind !== 'repeat') return null
    return formatSingleCost(
      current.result.cost,
      current.result.costCurrency ?? current.run.costCurrency
    )
  })
  const repeatHasMetrics = $derived(
    effectiveSelection?.kind === 'repeat' &&
      (repeatDuration !== null ||
        repeatTokenParts !== null ||
        repeatCostText !== null)
  )

  const hasResultsBody = $derived(
    effectiveSelection?.kind === 'step'
      ? true
      : graders.length > 0 ||
          caseErrors.length > 0 ||
          caseOutputs.length > 0 ||
          repeatHasMetrics ||
          Boolean(caseTarget) ||
          Boolean(caseInput) ||
          storedMetadataAttributes.length > 0 ||
          caseAnnotationTarget !== null
  )
  const hasTopBody = $derived(
    hasResultsBody || Boolean(error) || Boolean(downloadRead.error)
  )
</script>

{#snippet evalIcon()}<HugeiconsIcon
    icon={TestTube01Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />{/snippet}

<div
  bind:this={panelEl}
  class="eval-detail-panel"
  data-empty-result={!hasTopBody ? 'true' : undefined}
>
  {#if !displayedSelection}
    {#if error}
      <PaneHeader
        pill
        mode="title"
        title="Details"
        leading={evalIcon}
        ariaLabel={regionLabel}
      />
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
    {:else if !loading && experimentAnnotationTarget && run}
      {@const expState = resolveAnnotationStatus(
        experimentAnnotationTarget,
        run.localTags,
        run.localNote
      )}
      {#snippet runSummarySection()}
        <DetailBubble
          label={evalRunDisplayName(run)}
          icon={evalIcon}
          layoutKey="Run"
          initialOpen={true}
        >
          <div class="eval-details__section">
            <table class="detail-fields w-full" aria-label="Local annotations">
              <tbody>
                <EvalAnnotationRows
                  target={experimentAnnotationTarget}
                  tags={expState.tags}
                  note={expState.note}
                  suggestions={annotations?.suggestions ?? []}
                  tagPending={expState.tagPending}
                  notePending={expState.notePending}
                  tagError={expState.tagError}
                  noteError={expState.noteError}
                  onAddTag={annotations?.onAddTag}
                  onRemoveTag={annotations?.onRemoveTag}
                  onSaveNote={annotations?.onSaveNote}
                  onClearErrors={annotations?.onClearErrors}
                />
              </tbody>
            </table>
          </div>
        </DetailBubble>
      {/snippet}
      <DetailStack
        label="Evaluation run details"
        storageKey="eval-run-annotation-sizes"
        sections={[{ id: 'run', content: runSummarySection }]}
      />
    {:else}
      <PaneHeader
        pill
        mode="title"
        title="Details"
        leading={evalIcon}
        ariaLabel={regionLabel}
      />
      {#if !loading}
        <p class="eval-details__empty">
          Select a test case or step to view details
        </p>
      {/if}
    {/if}
  {:else if effectiveSelection}
    {@const activeSelection = effectiveSelection}
    {@const hasComparePicker = (compareRuns?.length ?? 0) >= 2}
    {@const resolvedRunName =
      !hasComparePicker && showRunQualifier
        ? (runDisplayName ?? evalRunDisplayName(activeSelection.run))
        : null}
    {@const primaryHeadingLabel =
      activeSelection.kind === 'step'
        ? `Step ${resolvedStepIndex + 1}`
        : activeSelection.kind === 'repeat' &&
            activeSelection.evalCase.results.length > 1
          ? `Trial ${activeSelection.repeatIndex + 1}`
          : 'Result'}
    {@const headerSuffixText = (() => {
      if (
        activeSelection.kind === 'step' &&
        activeSelection.evalCase.results.length > 1
      ) {
        return resolvedRunName
          ? `(Trial ${resolvedRepeatIndex + 1}, ${resolvedRunName})`
          : `(Trial ${resolvedRepeatIndex + 1})`
      }
      if (resolvedRunName) {
        return `(${resolvedRunName})`
      }
      return null
    })()}
    {#snippet detailMetaLeft()}
      {#if headerSuffixText !== null}
        <span class="eval-details__meta min-w-0">
          <span
            class="eval-details__qualifier text-sm text-subtle tabular-nums"
            title={headerSuffixText}
          >
            {headerSuffixText}
          </span>
        </span>
      {/if}
    {/snippet}
    {#snippet detailRunPicker()}
      {#if compareRuns && compareRuns.length >= 2}
        <CompareDetailRunPicker
          mode="detail"
          activeRunID={activeSelection.run.id}
          options={compareRuns}
          onSelectRun={runID => onSelectCompareRun?.(runID)}
        />
      {/if}
    {/snippet}
    {#snippet topDetailActions()}
      <div
        class="header-icon-controls"
        role="group"
        aria-label="Evaluation detail actions"
      >
        <ValueCopyButton
          label={copyLabel}
          tooltip={`Copy ${copyLabel} JSON`}
          loadText={loadRecordJSON}
          sourceKey={activeSelection}
        />
        <IconButton
          label={`Download ${copyLabel}`}
          tooltip={`Download ${copyLabel} JSON`}
          tooltipPlacement="left"
          aria-busy={downloadRead.pending}
          aria-disabled={downloadRead.pending}
          disabled={!displayedSelection}
          onclick={() => void downloadRecord()}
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
    {#snippet mainDetailSection()}
      <DetailBubble
        label={primaryHeadingLabel}
        icon={evalIcon}
        layoutKey={activeSelection.kind === 'step' ? 'Step' : 'Result'}
        labelSuffix={headerSuffixText !== null ? detailMetaLeft : undefined}
        titleAction={hasComparePicker ? detailRunPicker : undefined}
        action={topDetailActions}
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

        {#if activeSelection.kind === 'step'}
          {@const step = activeSelection.step}
          {@const stepFailed = isEvalStepFailed(step)}
          {@const stepFieldName = step.kind?.trim().toLowerCase() || 'step'}
          {@const stepLabel = stepDisplayName(step)}
          {@const stepTraceRef = atomicTraceRef(step)}
          {@const stepError = step.errorMessage?.trim() || null}
          {@const stepInput = isPresentAttributeValue(step.input)
            ? step.input
            : null}
          {@const rawStepOutput = isPresentAttributeValue(step.output)
            ? step.output
            : null}
          {@const stepOutput =
            rawStepOutput &&
            !(
              displayedTurnSteps.length > 0 &&
              rawStepOutput.kind === 'string' &&
              rawStepOutput.value.trim() === ''
            )
              ? rawStepOutput
              : null}
          {@const stepStatus = step.status?.trim() || null}
          {@const stepTokenParts = splitTokenBreakdown(
            step.totalTokens,
            step.inputTokens,
            step.outputTokens,
            step.cacheTokens ?? null,
            step.reasoningTokens ?? null
          )}
          {@const stepTokensCopy = stepTokenParts
            ? stepTokenParts.detailText
              ? `${stepTokenParts.primaryText} ${stepTokenParts.detailText}`
              : stepTokenParts.primaryText
            : null}
          {@const stepCostText = formatSingleCost(
            step.cost,
            step.costCurrency ??
              activeSelection.result.costCurrency ??
              activeSelection.run.costCurrency
          )}
          {@const stepPayloadPending =
            (step.payloadsLoaded === false ||
              (Boolean(onRequestStepDetail) &&
                !stepHasLoadedPayload(activeSelection.run.id, step))) &&
            !hydratedStepPayloads?.has(
              stepPayloadKey(activeSelection.run.id, step.id)
            )}
          <div class="eval-details__results">
            <div class="eval-details__section">
              <table
                class="detail-fields w-full"
                aria-label="Selected step fields"
              >
                <tbody>
                  <DetailProperty
                    fieldName={stepFieldName}
                    fieldType=""
                    fieldValue={stepLabel}
                    showType={false}
                    clampValue={false}
                    sourceKey={activeSelection}
                  >
                    {#snippet value()}
                      <span
                        class="flex w-full min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1"
                      >
                        <span class="inline-flex min-w-0 items-center gap-1.5">
                          <EvalStepIcon
                            kind={step.kind}
                            hasError={stepFailed}
                            color={runColor}
                            tintOnError={true}
                          />
                          <span class="min-w-0" class:text-error={stepFailed}>
                            {stepLabel}
                          </span>
                        </span>
                        {#if stepTraceRef}
                          <span class="ml-auto shrink-0">
                            <StepTraceLink
                              variant="named"
                              traceId={stepTraceRef.traceId}
                              spanId={stepTraceRef.spanId}
                            />
                          </span>
                        {/if}
                      </span>
                    {/snippet}
                  </DetailProperty>

                  {#if stepError}
                    <DetailProperty
                      fieldName="error_message"
                      fieldType="string"
                      fieldValue={stepError}
                      copyValue={stepError}
                      valueColor="var(--color-error)"
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    >
                      {#snippet value()}
                        <div
                          class="detail-property__value text-error whitespace-pre-wrap"
                        >
                          {stepError}
                        </div>
                      {/snippet}
                    </DetailProperty>
                  {/if}

                  {#if stepInput}
                    <DetailProperty
                      fieldName="input"
                      fieldType={stepInput.kind}
                      typedValue={stepInput}
                      jsonText={structuredValueText(stepInput)}
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    />
                  {/if}

                  {#if stepOutput}
                    {@const isTool = isToolStepKind(step.kind)}
                    <DetailProperty
                      fieldName="output"
                      fieldType={stepOutput.kind}
                      typedValue={stepOutput}
                      jsonText={structuredValueText(stepOutput)}
                      showType={false}
                      preformatted={isTool}
                      markdown={!isTool}
                      clampValue={false}
                      sourceKey={activeSelection}
                    />
                    <ReferencedTracesRow
                      output={stepOutput}
                      excludeTraceId={step.traceId}
                    />
                  {/if}

                  {#if stepPayloadPending}
                    <tr class="detail-property">
                      <td class="detail-property__cell" colspan="1">
                        <p class="px-4 py-2 text-xs text-subtle">
                          Loading step details…
                        </p>
                      </td>
                    </tr>
                  {/if}

                  {#if stepStatus}
                    <DetailProperty
                      fieldName="status"
                      fieldType="string"
                      fieldValue={stepStatus}
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    />
                  {/if}

                  {#if step.duration !== null}
                    <DetailProperty
                      fieldName="duration"
                      fieldType=""
                      fieldValue={formatDuration(step.duration)}
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    />
                  {/if}

                  {#if stepTokenParts && stepTokensCopy}
                    <DetailProperty
                      fieldName="tokens"
                      fieldType=""
                      fieldValue={stepTokensCopy}
                      copyValue={stepTokensCopy}
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    >
                      {#snippet value()}
                        <div class="detail-property__value tabular-nums">
                          <span>
                            {stepTokenParts.primaryText}
                          </span>{#if stepTokenParts.detailText}<span
                              class="text-subtle"
                            >
                              {' '}{stepTokenParts.detailText}
                            </span>{/if}
                        </div>
                      {/snippet}
                    </DetailProperty>
                  {/if}

                  {#if stepCostText}
                    <DetailProperty
                      fieldName="cost"
                      fieldType=""
                      fieldValue={stepCostText}
                      showType={false}
                      clampValue={false}
                      sourceKey={activeSelection}
                    />
                  {/if}

                  {#each storedMetadataAttributes as attr (attr.id)}
                    <DetailProperty
                      fieldName={attr.key}
                      qualifier={attr.qualifier}
                      origin={attr.origin ??
                        (attr.id.startsWith('case:meta')
                          ? 'metadata'
                          : 'extras')}
                      fieldType={attr.value.kind}
                      typedValue={attr.value}
                      jsonText={structuredValueText(attr.value)}
                      showType={false}
                      clampValue={false}
                      fieldKind="attribute"
                      fieldSource="eval"
                      sourceKey={activeSelection}
                    />
                  {/each}
                </tbody>
              </table>
            </div>
          </div>
        {:else if hasResultsBody}
          <div class="eval-details__results">
            {#if graders.length > 0}
              <section class="eval-details__graders" aria-label="Graders">
                {#each graders as grader (grader.id)}
                  <div class="eval-grader-row item-state">
                    <div class="eval-grader-row__top">
                      <span class="eval-grader-row__name">
                        <span class="truncate">{grader.name}</span>
                        {#if grader.traceRef}
                          <StepTraceLink
                            variant="icon"
                            traceId={grader.traceRef.traceId}
                            spanId={grader.traceRef.spanId}
                          />
                        {/if}
                      </span>
                      <span
                        class="eval-grader-row__score"
                        class:eval-grader-row__score--pass={grader.dot ===
                          'pass'}
                        class:eval-grader-row__score--warn={grader.dot ===
                          'warn'}
                        class:eval-grader-row__score--fail={grader.dot ===
                          'fail'}
                      >
                        {#if grader.scoreText}
                          <span>{grader.scoreText}</span>
                        {/if}
                        {#if grader.verdictText}
                          <span class:text-subtle={grader.dot === 'none'}>
                            {grader.verdictText}
                          </span>
                        {/if}
                      </span>
                    </div>
                    {#if grader.explanation}
                      <p class="eval-grader-row__explanation">
                        {grader.explanation}
                      </p>
                    {/if}
                  </div>
                {/each}
              </section>
            {/if}

            {#if caseErrors.length > 0 || caseOutputs.length > 0 || repeatHasMetrics || caseTarget || caseInput}
              {#snippet caseErrorRows(
                sourceSel: Extract<
                  EvalDetailSelection,
                  { kind: 'case' | 'repeat' }
                >
              )}
                {#each caseErrors as entry (entry.id)}
                  <DetailProperty
                    fieldName="error_message"
                    qualifier={entry.qualifier}
                    fieldType="string"
                    fieldValue={entry.message}
                    valueColor="var(--color-error)"
                    showType={false}
                    clampValue={false}
                    sourceKey={sourceSel}
                  />
                {/each}
              {/snippet}
              {#snippet caseInputRow(
                sourceSel: Extract<
                  EvalDetailSelection,
                  { kind: 'case' | 'repeat' }
                >
              )}
                {#if caseInput}
                  {#if splitCaseInput && caseInput.kind === 'string'}
                    <DetailProperty
                      fieldName="input"
                      fieldType={caseInput.kind}
                      fieldValue={splitCaseInput.body}
                      copyValue={caseInput.value}
                      showType={false}
                      clampValue={false}
                      markdown={true}
                      sourceKey={sourceSel}
                    >
                      {#snippet value()}
                        <SharedPromptValue
                          prefix={splitCaseInput.prefix}
                          body={splitCaseInput.body}
                          path="input"
                          resetKey={sourceSel.evalCase.id}
                        />
                      {/snippet}
                    </DetailProperty>
                  {:else}
                    <DetailProperty
                      fieldName="input"
                      fieldType={caseInput.kind}
                      typedValue={caseInput}
                      jsonText={structuredValueText(caseInput)}
                      showType={false}
                      clampValue={false}
                      markdown={true}
                      sourceKey={sourceSel}
                    />
                  {/if}
                {/if}
              {/snippet}
              {#snippet caseOutputRows(
                sourceSel: Extract<
                  EvalDetailSelection,
                  { kind: 'case' | 'repeat' }
                >
              )}
                {#each caseOutputs as entry (entry.id)}
                  <DetailProperty
                    fieldName="output"
                    qualifier={entry.qualifier}
                    fieldType={entry.value.kind}
                    typedValue={entry.value}
                    jsonText={structuredValueText(entry.value)}
                    showType={false}
                    clampValue={false}
                    markdown={true}
                    sourceKey={sourceSel}
                  />
                  <ReferencedTracesRow
                    output={entry.value}
                    excludeTraceId={entry.traceId}
                  />
                {/each}
              {/snippet}
              {#snippet caseTargetRow(
                sourceSel: Extract<
                  EvalDetailSelection,
                  { kind: 'case' | 'repeat' }
                >
              )}
                {#if caseTarget}
                  <DetailProperty
                    fieldName="target"
                    fieldType={caseTarget.kind}
                    typedValue={caseTarget}
                    jsonText={structuredValueText(caseTarget)}
                    showType={false}
                    clampValue={false}
                    markdown={true}
                    sourceKey={sourceSel}
                  />
                {/if}
              {/snippet}
              <div class="eval-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Test case fields"
                >
                  <tbody>
                    {#if activeSelection.kind === 'repeat'}
                      {@render caseErrorRows(activeSelection)}
                      {@render caseOutputRows(activeSelection)}
                      {#if repeatDuration !== null}
                        <DetailProperty
                          fieldName="duration"
                          fieldType=""
                          fieldValue={formatDuration(repeatDuration)}
                          showType={false}
                          clampValue={false}
                          sourceKey={activeSelection}
                        />
                      {/if}
                      {#if repeatTokenParts && repeatTokensCopy}
                        <DetailProperty
                          fieldName="tokens"
                          fieldType=""
                          fieldValue={repeatTokensCopy}
                          copyValue={repeatTokensCopy}
                          showType={false}
                          clampValue={false}
                          sourceKey={activeSelection}
                        >
                          {#snippet value()}
                            <div class="detail-property__value tabular-nums">
                              <span>
                                {repeatTokenParts.primaryText}
                              </span>{#if repeatTokenParts.detailText}<span
                                  class="text-subtle"
                                >
                                  {' '}{repeatTokenParts.detailText}
                                </span>{/if}
                            </div>
                          {/snippet}
                        </DetailProperty>
                      {/if}
                      {#if repeatCostText}
                        <DetailProperty
                          fieldName="cost"
                          fieldType=""
                          fieldValue={repeatCostText}
                          showType={false}
                          clampValue={false}
                          sourceKey={activeSelection}
                        />
                      {/if}
                      {@render caseInputRow(activeSelection)}
                      {@render caseTargetRow(activeSelection)}
                    {:else}
                      {@render caseErrorRows(activeSelection)}
                      {@render caseInputRow(activeSelection)}
                      {@render caseOutputRows(activeSelection)}
                      {@render caseTargetRow(activeSelection)}
                    {/if}
                  </tbody>
                </table>
              </div>
            {/if}

            {#if storedMetadataAttributes.length > 0}
              <div class="eval-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Test case metadata"
                >
                  <tbody>
                    {#each storedMetadataAttributes as attr (attr.id)}
                      <DetailProperty
                        fieldName={attr.key}
                        qualifier={attr.qualifier}
                        origin={attr.origin ??
                          (attr.id.startsWith('case:meta')
                            ? 'metadata'
                            : 'extras')}
                        fieldType={attr.value.kind}
                        typedValue={attr.value}
                        jsonText={structuredValueText(attr.value)}
                        showType={false}
                        clampValue={false}
                        fieldKind="attribute"
                        fieldSource="eval"
                        sourceKey={activeSelection}
                      />
                    {/each}
                  </tbody>
                </table>
              </div>
            {/if}

            {#if caseAnnotationTarget}
              {@const annState = resolveAnnotationStatus(
                caseAnnotationTarget,
                activeSelection.evalCase.localTags,
                activeSelection.evalCase.localNote
              )}
              <div class="eval-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Local annotations"
                >
                  <tbody>
                    <EvalAnnotationRows
                      target={caseAnnotationTarget}
                      tags={annState.tags}
                      note={annState.note}
                      suggestions={annotations?.suggestions ?? []}
                      tagPending={annState.tagPending}
                      notePending={annState.notePending}
                      tagError={annState.tagError}
                      noteError={annState.noteError}
                      onAddTag={annotations?.onAddTag}
                      onRemoveTag={annotations?.onRemoveTag}
                      onSaveNote={annotations?.onSaveNote}
                      onClearErrors={annotations?.onClearErrors}
                    />
                  </tbody>
                </table>
              </div>
            {/if}
          </div>
        {/if}
      </DetailBubble>
    {/snippet}
    {#snippet toolFieldsRows(
      toolStep: EvalStep,
      toolName: string,
      toolFailed: boolean,
      showToolIdentityRow: boolean,
      toolTraceRef: ReturnType<typeof atomicTraceRef>,
      active = true
    )}
      {@const toolError = toolStep.errorMessage?.trim() || null}
      {@const toolInput = isPresentAttributeValue(toolStep.input)
        ? toolStep.input
        : null}
      {@const toolOutput = isPresentAttributeValue(toolStep.output)
        ? toolStep.output
        : null}
      {@const toolStatus = toolStep.status?.trim() || null}
      {@const toolExtras = buildEvalStepExtrasAttributes(
        toolStep,
        `tool:${encodeURIComponent(toolStep.id)}:extras`
      )}
      {@const toolPayloadPending =
        (toolStep.payloadsLoaded === false ||
          (Boolean(onRequestStepDetail) &&
            !stepHasLoadedPayload(activeSelection.run.id, toolStep))) &&
        !hydratedStepPayloads?.has(
          stepPayloadKey(activeSelection.run.id, toolStep.id)
        )}
      {#if showToolIdentityRow}
        <DetailProperty
          fieldName="tool"
          fieldType=""
          fieldValue={toolName}
          showType={false}
          clampValue={false}
          sourceKey={activeSelection}
        >
          {#snippet value()}
            <span class="inline-flex min-w-0 items-center gap-1.5">
              <EvalStepIcon
                kind="tool"
                hasError={toolFailed}
                color={runColor}
                tintOnError={true}
              />
              <span class="min-w-0" class:text-error={toolFailed}>
                {toolName}
              </span>
            </span>
          {/snippet}
        </DetailProperty>
      {:else if toolTraceRef}
        <DetailProperty
          fieldName="trace"
          fieldType=""
          fieldValue={toolTraceRef.spanId ?? toolTraceRef.traceId}
          showType={false}
          showCopy={false}
          clampValue={false}
          sourceKey={activeSelection}
        >
          {#snippet value()}
            <StepTraceLink
              variant="named"
              traceId={toolTraceRef.traceId}
              spanId={toolTraceRef.spanId}
            />
          {/snippet}
        </DetailProperty>
      {/if}

      {#if toolError}
        <DetailProperty
          fieldName="error_message"
          fieldType="string"
          fieldValue={toolError}
          copyValue={toolError}
          valueColor="var(--color-error)"
          showType={false}
          clampValue={false}
          sourceKey={activeSelection}
        >
          {#snippet value()}
            <div class="detail-property__value text-error whitespace-pre-wrap">
              {toolError}
            </div>
          {/snippet}
        </DetailProperty>
      {/if}

      {#if toolInput}
        <DetailProperty
          fieldName="input"
          fieldType={toolInput.kind}
          typedValue={toolInput}
          jsonText={structuredValueText(toolInput)}
          showType={false}
          clampValue={false}
          sourceKey={activeSelection}
        />
      {/if}

      {#if toolOutput}
        <DetailProperty
          fieldName="output"
          fieldType={toolOutput.kind}
          typedValue={toolOutput}
          jsonText={structuredValueText(toolOutput)}
          showType={false}
          preformatted={true}
          clampValue={false}
          sourceKey={activeSelection}
        />
        <ReferencedTracesRow
          output={toolOutput}
          excludeTraceId={toolStep.traceId}
          {active}
        />
      {/if}

      {#if toolPayloadPending}
        <tr class="detail-property">
          <td class="detail-property__cell" colspan="1">
            <p class="px-4 py-2 text-xs text-subtle">Loading step details…</p>
          </td>
        </tr>
      {/if}

      {#if toolStatus}
        <DetailProperty
          fieldName="status"
          fieldType="string"
          fieldValue={toolStatus}
          showType={false}
          clampValue={false}
          sourceKey={activeSelection}
        />
      {/if}

      {#if toolStep.duration !== null}
        <DetailProperty
          fieldName="duration"
          fieldType=""
          fieldValue={formatDuration(toolStep.duration)}
          showType={false}
          clampValue={false}
          sourceKey={activeSelection}
        />
      {/if}

      {#each toolExtras as attr (attr.id)}
        <DetailProperty
          fieldName={attr.key}
          qualifier={attr.qualifier}
          origin={attr.origin ?? 'extras'}
          fieldType={attr.value.kind}
          typedValue={attr.value}
          jsonText={structuredValueText(attr.value)}
          showType={false}
          clampValue={false}
          fieldKind="attribute"
          fieldSource="eval"
          sourceKey={activeSelection}
        />
      {/each}
    {/snippet}
    {#snippet toolCallsSection()}
      {@const anyTurnToolFailed = displayedTurnSteps.some(isEvalStepFailed)}
      {@const singleToolStep =
        displayedTurnSteps.length === 1 ? displayedTurnSteps[0]! : null}
      {@const singleToolTraceRef = singleToolStep
        ? atomicTraceRef(singleToolStep)
        : null}
      {#snippet toolCallsBubbleIcon()}
        <EvalStepIcon
          kind="tool"
          hasError={anyTurnToolFailed}
          color="var(--color-subtle)"
          tintOnError={true}
        />
      {/snippet}
      {#snippet singleToolAction()}
        {#if singleToolTraceRef}
          <StepTraceLink
            variant="named"
            traceId={singleToolTraceRef.traceId}
            spanId={singleToolTraceRef.spanId}
          />
        {/if}
      {/snippet}
      <DetailBubble
        label={displayedTurnSteps.length === 1 ? 'Tool call' : 'Tool calls'}
        layoutKey="ToolCalls"
        initialOpen={true}
        icon={toolCallsBubbleIcon}
        count={displayedTurnSteps.length > 1
          ? displayedTurnSteps.length
          : undefined}
        action={singleToolStep && singleToolTraceRef
          ? singleToolAction
          : undefined}
      >
        {#if singleToolStep}
          {@const toolName = stepDisplayName(singleToolStep)}
          {@const toolFailed = isEvalStepFailed(singleToolStep)}
          <div
            class="eval-details__section"
            data-turn-tool-step={singleToolStep.id}
          >
            <table
              class="detail-fields w-full"
              aria-label={`${toolName} tool step fields`}
            >
              <tbody>
                {@render toolFieldsRows(
                  singleToolStep,
                  toolName,
                  toolFailed,
                  true,
                  singleToolTraceRef
                )}
              </tbody>
            </table>
          </div>
        {:else}
          {#each displayedTurnSteps as toolStep, toolIdx (toolStep.id)}
            {@const toolFailed = isEvalStepFailed(toolStep)}
            {@const toolName = stepDisplayName(toolStep)}
            {@const toolTraceRef = atomicTraceRef(toolStep)}
            {@const toolPreview = toolStepPreviewDescription(toolStep)}
            {@const isStructuredPreview = Boolean(
              toolPreview && /^\s*[[{]/.test(toolPreview)
            )}
            {#snippet structuredToolLead()}
              {#if isStructuredPreview && toolPreview}
                <p
                  class="signal-row__description signal-row__description--single-line"
                  title={toolPreview}
                >
                  <ValueSyntax tokens={compactValueTokens(toolPreview, true)} />
                </p>
              {/if}
            {/snippet}
            <section
              class="w-full"
              aria-label={`${toolName} #${toolIdx + 1}`}
              data-turn-tool-step={toolStep.id}
            >
              <DisclosureSignalCard
                identity={JSON.stringify([
                  activeSelection.run.id,
                  activeSelection.kind === 'step'
                    ? activeSelection.result.id
                    : '',
                  toolStep.id,
                ])}
                title={toolName}
                description={isStructuredPreview ? undefined : toolPreview}
                singleLineDescription={!isStructuredPreview}
                descriptionIsID={false}
                lead={isStructuredPreview ? structuredToolLead : undefined}
                reveal={toolIdx === 0 || toolFailed}
              >
                {#snippet titleContent()}
                  <span
                    class="inline-flex max-w-full flex-wrap items-center gap-x-1.5 text-base-content"
                  >
                    <EvalStepIcon
                      kind="tool"
                      hasError={toolFailed}
                      color={runColor}
                      tintOnError={true}
                    />
                    <span class="truncate" class:text-error={toolFailed}>
                      {toolName}
                    </span>
                    <span class="shrink-0 text-sm text-subtle tabular-nums">
                      {`#${toolIdx + 1}`}
                    </span>
                    {#if toolFailed}
                      <span class="shrink-0 text-sm text-error">(error)</span>
                    {/if}
                  </span>
                {/snippet}
                {#snippet content(cardOpen)}
                  <table
                    class="detail-fields w-full"
                    aria-label={`${toolName} #${toolIdx + 1} tool step fields`}
                  >
                    <tbody>
                      {@render toolFieldsRows(
                        toolStep,
                        toolName,
                        toolFailed,
                        false,
                        toolTraceRef,
                        cardOpen
                      )}
                    </tbody>
                  </table>
                {/snippet}
              </DisclosureSignalCard>
            </section>
          {/each}
        {/if}
      </DetailBubble>
    {/snippet}
    {@const detailSections = [
      { id: 'detail', content: mainDetailSection },
      ...(activeSelection.kind === 'step' && displayedTurnSteps.length > 0
        ? [{ id: 'tools', content: toolCallsSection }]
        : []),
    ]}
    <DetailStack
      label={regionLabel}
      storageKey="eval-detail-section-sizes"
      defaultWeights={{
        Step: 0.42,
        ToolCalls: 0.58,
        detail: 0.42,
        tools: 0.58,
      }}
      sections={detailSections}
    />
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-detail-panel {
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  .eval-details__empty {
    @apply p-4 text-sm;
    color: var(--color-subtle);
  }

  .eval-details__meta {
    @apply inline-flex min-w-0 items-center gap-2;
  }

  .eval-details__qualifier {
    @apply min-w-0 truncate text-sm tabular-nums;
    flex: 0 100 auto;
    color: var(--color-subtle);
  }

  .eval-details__graders {
    @apply flex flex-col gap-1;
  }

  .eval-grader-row {
    @apply flex flex-col gap-1 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .eval-grader-row__top {
    @apply flex min-w-0 items-center justify-between gap-2 text-sm;
  }

  .eval-grader-row__name {
    @apply inline-flex min-w-0 items-center gap-2 text-base-content;
  }

  .eval-grader-row__score {
    @apply inline-flex shrink-0 items-center gap-1.5 whitespace-nowrap tabular-nums text-base-content;
  }

  .eval-grader-row__score--pass {
    color: var(--color-success);
  }

  .eval-grader-row__score--fail {
    color: var(--color-error);
  }

  .eval-grader-row__explanation {
    @apply m-0 text-sm leading-relaxed;
    color: var(--color-subtle);
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }

  .eval-details__section {
    @apply min-w-0;
  }

  .eval-details__results {
    @apply flex min-w-0 flex-col gap-1 pt-1;
  }
</style>
