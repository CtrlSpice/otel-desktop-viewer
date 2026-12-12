<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Download01Icon } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { createRead } from '@/services/reads'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalRunDetail, EvalStepDetail } from '@/types/eval-types'
  import { themeSignal } from '@/state/theme.svelte'
  import '../eval-steps.css'
  import { evalRunDisplayName, evalRunModelQualifier } from '../eval-format'
  import {
    isEvalStepFailed,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import { resultStepCount } from '../eval-tree'
  import StepTraceLink from '../StepTraceLink.svelte'
  import EvalStepsBubble, {
    type EvalStepsBubbleGroup,
  } from './EvalStepsBubble.svelte'
  import EvalAnnotationRows from './EvalAnnotationRows.svelte'
  import {
    resolveCaseAnnotationTarget,
    resolveExperimentAnnotationTarget,
    type EvalAnnotationDraftTarget,
    type EvalAnnotationHandlers,
    type EvalAnnotationTargetStatus,
  } from '../eval-annotations'
  import {
    buildEvalDetailGraders,
    buildEvalDetailHeader,
    buildEvalStoredMetadataAttributes,
    deriveRepeatTrialColor,
    evalSelectionDownloadFilename,
    isPresentAttributeValue,
    serializeEvalSelectionJSON,
    type EvalDetailSelection,
  } from './eval-details'

  type CaseOrRepeatSelection = Exclude<
    EvalDetailSelection,
    { readonly kind: 'step' }
  >

  type Props = {
    selection: EvalDetailSelection | null
    run?: EvalRunDetail | null
    loading?: boolean
    error?: string | null
    runColor?: string
    runDisplayName?: string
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

  type OutputEntry = {
    readonly id: string
    readonly qualifier?: string
    readonly value: AttributeValue
  }

  type ErrorEntry = {
    readonly id: string
    readonly qualifier?: string
    readonly message: string
  }

  function toOverviewSelection(
    sel: EvalDetailSelection | null
  ): CaseOrRepeatSelection | null {
    if (!sel) return null
    if (sel.kind !== 'step') return sel
    if (sel.evalCase.results.length > 1) {
      const idx = sel.evalCase.results.findIndex(r => r.id === sel.result.id)
      return {
        kind: 'repeat',
        run: sel.run,
        evalCase: sel.evalCase,
        caseIndex: sel.caseIndex,
        result: sel.result,
        repeatIndex: sel.result.repeatIndex ?? Math.max(0, idx),
      }
    }
    return {
      kind: 'case',
      run: sel.run,
      evalCase: sel.evalCase,
      caseIndex: sel.caseIndex,
    }
  }

  let {
    selection,
    run = null,
    loading = false,
    error = null,
    runColor = 'var(--color-primary)',
    runDisplayName,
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

  function sameOverviewSelection(
    left: CaseOrRepeatSelection | null,
    right: CaseOrRepeatSelection | null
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
    return (
      left.kind !== 'repeat' ||
      right.kind !== 'repeat' ||
      (left.result === right.result && left.repeatIndex === right.repeatIndex)
    )
  }

  // Retain the displayed selection during refreshes so Copy and Download
  // always serialize the record currently shown in the pane.
  let displayedSelection = $state.raw<CaseOrRepeatSelection | null>(
    untrack(() => toOverviewSelection(selection))
  )

  $effect.pre(() => {
    const normalized = toOverviewSelection(selection)
    if (normalized !== null) {
      if (!sameOverviewSelection(displayedSelection, normalized)) {
        displayedSelection = normalized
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

  let header = $derived(
    displayedSelection ? buildEvalDetailHeader(displayedSelection) : null
  )

  let graders = $derived(
    displayedSelection ? buildEvalDetailGraders(displayedSelection) : []
  )

  let storedMetadataAttributes = $derived(
    displayedSelection
      ? buildEvalStoredMetadataAttributes(displayedSelection)
      : []
  )

  let copyLabel = $derived(
    displayedSelection?.kind === 'repeat' ? 'repeat' : 'test case'
  )

  let stepsGroups = $derived.by((): EvalStepsBubbleGroup[] => {
    const current = displayedSelection
    if (!current) return []
    const resolvedName = runDisplayName ?? evalRunDisplayName(current.run)
    if (current.kind === 'repeat') {
      const count = resultStepCount(current.result)
      if (count === 0) return []
      let errCount = 0
      for (const st of current.result.steps) {
        if (isEvalStepFailed(st)) errCount++
      }
      return [
        {
          runID: current.run.id,
          caseID: current.evalCase.id,
          resultID: current.result.id,
          groupKey: `${encodeURIComponent(current.run.id)}:${encodeURIComponent(current.result.id)}`,
          name: resolvedName,
          modelLabel: evalRunModelQualifier(current.run),
          isBase: false,
          color: runColor,
          allowColorPick: false,
          currency: current.result.costCurrency ?? current.run.costCurrency,
          stepCount: count,
          errorCount: errCount,
          steps: current.result.steps,
        },
      ]
    }
    const out: EvalStepsBubbleGroup[] = []
    const hasRepeats = current.evalCase.results.length > 1
    for (let idx = 0; idx < current.evalCase.results.length; idx++) {
      const res = current.evalCase.results[idx]!
      const count = resultStepCount(res)
      if (count === 0) continue
      let errCount = 0
      for (const st of res.steps) {
        if (isEvalStepFailed(st)) errCount++
      }
      const trialLabel = hasRepeats ? `#${(res.repeatIndex ?? idx) + 1}` : null
      const repSuffix = trialLabel ? ` · ${trialLabel}` : ''
      const color = hasRepeats
        ? deriveRepeatTrialColor(runColor, idx)
        : runColor
      out.push({
        runID: current.run.id,
        caseID: current.evalCase.id,
        resultID: res.id,
        groupKey: `${encodeURIComponent(current.run.id)}:${encodeURIComponent(res.id)}`,
        name: `${resolvedName}${repSuffix}`,
        trialLabel,
        modelLabel: evalRunModelQualifier(current.run),
        isBase: false,
        color,
        allowColorPick: false,
        currency: res.costCurrency ?? current.run.costCurrency,
        stepCount: count,
        errorCount: errCount,
        steps: res.steps,
      })
    }
    return out
  })

  function stepJumpMatchesSelection(
    sel: CaseOrRepeatSelection | null,
    jump: EvalStepJumpRequest
  ): boolean {
    if (!sel) return false
    if (sel.run.id !== jump.runID || sel.evalCase.id !== jump.caseID) {
      return false
    }
    if (sel.kind === 'repeat' && jump.resultID) {
      return sel.result.id === jump.resultID
    }
    return true
  }

  let mergedJumpSeq = 0
  let lastAcceptedExternalNonce = 0
  let lastJumpScopeKey = $state<string | null>(null)
  const externalNonceByMerged = new Map<number, number>()
  let effectiveStepJump = $state.raw<EvalStepJumpRequest | null>(null)

  let stepsResetKey = $derived(
    displayedSelection?.kind === 'repeat'
      ? `${encodeURIComponent(displayedSelection.run.id)}:${encodeURIComponent(displayedSelection.evalCase.id)}:rep:${encodeURIComponent(displayedSelection.result.id)}`
      : displayedSelection?.kind === 'case'
        ? `${encodeURIComponent(displayedSelection.run.id)}:${encodeURIComponent(displayedSelection.evalCase.id)}`
        : null
  )

  $effect.pre(() => {
    if (stepsResetKey !== lastJumpScopeKey) {
      lastJumpScopeKey = stepsResetKey
      effectiveStepJump = null
      externalNonceByMerged.clear()
    }
    if (
      stepJumpRequest &&
      stepJumpRequest.nonce !== lastAcceptedExternalNonce &&
      stepJumpMatchesSelection(displayedSelection, stepJumpRequest)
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

  const loadRecordJSON = $derived.by(() => {
    const current = displayedSelection
    return current
      ? async (signal: AbortSignal) => {
          signal.throwIfAborted()
          return serializeEvalSelectionJSON(current)
        }
      : undefined
  })

  async function downloadRecord() {
    const current = displayedSelection
    if (!current || downloadRead.pending) return
    await downloadRead.load(async signal => {
      signal.throwIfAborted()
      const text = serializeEvalSelectionJSON(current)
      signal.throwIfAborted()
      if (displayedSelection !== current) return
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
    const current = displayedSelection
    if (!current) {
      return []
    }
    if (current.kind === 'repeat') {
      return isPresentAttributeValue(current.result.output)
        ? [{ id: current.result.id, value: current.result.output }]
        : []
    }
    const results = current.evalCase.results
    if (results.length === 1) {
      const only = results[0]
      return isPresentAttributeValue(only.output)
        ? [{ id: only.id, value: only.output }]
        : []
    }
    const entries: OutputEntry[] = []
    for (let idx = 0; idx < results.length; idx++) {
      const res = results[idx]
      if (isPresentAttributeValue(res.output)) {
        entries.push({
          id: res.id,
          qualifier: `#${(res.repeatIndex ?? idx) + 1}`,
          value: res.output,
        })
      }
    }
    return entries
  })

  let caseErrors = $derived.by((): ErrorEntry[] => {
    const current = displayedSelection
    if (!current) {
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
    const entries: ErrorEntry[] = []
    for (let idx = 0; idx < results.length; idx++) {
      const res = results[idx]
      const msg = res.errorMessage?.trim()
      if (msg) {
        entries.push({
          id: res.id,
          qualifier: `#${(res.repeatIndex ?? idx) + 1}`,
          message: msg,
        })
      }
    }
    return entries
  })

  let caseTarget = $derived.by((): AttributeValue | null => {
    const current = displayedSelection
    if (!current) {
      return null
    }
    return isPresentAttributeValue(current.evalCase.target)
      ? current.evalCase.target
      : null
  })

  let caseInput = $derived.by((): AttributeValue | null => {
    const current = displayedSelection
    if (!current) {
      return null
    }
    return isPresentAttributeValue(current.evalCase.input)
      ? current.evalCase.input
      : null
  })

  const caseAnnotationTarget = $derived(
    displayedSelection
      ? resolveCaseAnnotationTarget(
          displayedSelection.run.dataset,
          displayedSelection.evalCase
        )
      : null
  )
  const experimentAnnotationTarget = $derived(
    !displayedSelection && run
      ? resolveExperimentAnnotationTarget(run.id)
      : null
  )

  const hasResultsBody = $derived(
    graders.length > 0 ||
      caseErrors.length > 0 ||
      caseOutputs.length > 0 ||
      Boolean(caseTarget) ||
      caseAnnotationTarget !== null
  )
  const hasTopBody = $derived(
    hasResultsBody || Boolean(error) || Boolean(downloadRead.error)
  )
</script>

{#snippet metadataCountSuffix()}
  <span
    class="badge-count shrink-0"
    aria-label={`${storedMetadataAttributes.length.toLocaleString()} attributes`}
  >
    [{storedMetadataAttributes.length.toLocaleString()}]
  </span>
{/snippet}

{#snippet metadataTable(ariaLabel: string)}
  <table class="detail-fields w-full" aria-label={ariaLabel}>
    <tbody>
      {#each storedMetadataAttributes as attr (attr.id)}
        <DetailProperty
          fieldName={attr.key}
          qualifier={attr.qualifier}
          origin={attr.origin}
          fieldType={attr.value.kind}
          typedValue={attr.value}
          fieldKind="attribute"
          fieldSource="eval"
          sourceKey={displayedSelection}
        />
      {/each}
    </tbody>
  </table>
{/snippet}

<div
  class="eval-detail-panel"
  data-empty-result={!hasTopBody ? 'true' : undefined}
  role={displayedSelection && header ? 'region' : undefined}
  aria-label={displayedSelection && header ? 'Evaluation details' : undefined}
>
  {#if !displayedSelection || !header}
    <PaneHeader
      pill
      mode="title"
      title="Details"
      ariaLabel="Evaluation details"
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
    {:else if !loading && experimentAnnotationTarget && run}
      {@const expState = resolveAnnotationStatus(
        experimentAnnotationTarget,
        run.localTags,
        run.localNote
      )}
      {#snippet runSummarySection()}
        <DetailBubble
          label={evalRunDisplayName(run)}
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
                  noteSaved={expState.noteSaved}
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
      <p class="eval-details__empty">
        Select a test case or step to view details
      </p>
    {/if}
  {:else}
    {#snippet topTitleSuffix()}
      {#if header.subtitle}
        <span class="eval-details__subtitle" title={header.subtitle}>
          ({header.subtitle})
        </span>
      {/if}
      {#if header.qualifier}
        <span class="eval-details__qualifier" title={header.qualifier}>
          {header.qualifier}
        </span>
      {/if}
      {#if header.dot !== 'none'}
        <span class="eval-dot eval-dot--{header.dot}" aria-hidden="true"></span>
      {/if}
      {#if header.badgeText}
        <span class="badge-count shrink-0 text-sm">{header.badgeText}</span>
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
          sourceKey={displayedSelection}
        />
        <IconButton
          label={`Download ${copyLabel}`}
          tooltip={`Download ${copyLabel} JSON`}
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

    {#snippet resultSection()}
      <DetailBubble
        label="Result"
        layoutKey="Result"
        labelSuffix={topTitleSuffix}
        action={topDetailActions}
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

        {#if hasResultsBody}
          <div class="eval-details__results">
            {#if graders.length > 0}
              <section class="eval-details__graders" aria-label="Graders">
                {#each graders as grader (grader.id)}
                  <div class="eval-grader-row item-state">
                    <div class="eval-grader-row__top">
                      <span class="eval-grader-row__name">
                        {#if grader.dot !== 'none'}
                          <span
                            class="eval-dot eval-dot--{grader.dot}"
                            aria-hidden="true"
                          ></span>
                        {/if}
                        <span class="truncate">{grader.name}</span>
                        {#if grader.traceRef}
                          <StepTraceLink
                            variant="icon"
                            traceID={grader.traceRef.traceID}
                            spanID={grader.traceRef.spanID}
                          />
                        {/if}
                      </span>
                      <span class="eval-grader-row__score">
                        {#if grader.scoreText}
                          <span>{grader.scoreText}</span>
                        {/if}
                        {#if grader.verdictText}
                          <span class="text-subtle">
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

            {#if caseErrors.length > 0 || caseOutputs.length > 0 || caseTarget}
              <div class="eval-details__section">
                <table
                  class="detail-fields w-full"
                  aria-label="Test case fields"
                >
                  <tbody>
                    {#each caseErrors as entry (entry.id)}
                      <DetailProperty
                        fieldName="error_message"
                        qualifier={entry.qualifier}
                        fieldType="string"
                        fieldValue={entry.message}
                        valueTone="error"
                        showType={true}
                        sourceKey={displayedSelection}
                      />
                    {/each}
                    {#each caseOutputs as entry (entry.id)}
                      <DetailProperty
                        fieldName="output"
                        qualifier={entry.qualifier}
                        fieldType={entry.value.kind}
                        typedValue={entry.value}
                        jsonText={structuredValueText(entry.value)}
                        sourceKey={displayedSelection}
                      />
                    {/each}
                    {#if caseTarget}
                      <DetailProperty
                        fieldName="target"
                        fieldType={caseTarget.kind}
                        typedValue={caseTarget}
                        jsonText={structuredValueText(caseTarget)}
                        sourceKey={displayedSelection}
                      />
                    {/if}
                  </tbody>
                </table>
              </div>
            {/if}

            {#if caseAnnotationTarget && displayedSelection}
              {@const annState = resolveAnnotationStatus(
                caseAnnotationTarget,
                displayedSelection.evalCase.localTags,
                displayedSelection.evalCase.localNote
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
          </div>
        {/if}
      </DetailBubble>
    {/snippet}

    {#snippet stepsSection()}
      <EvalStepsBubble
        groups={stepsGroups}
        resetKey={stepsResetKey}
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

    {#snippet inputSection()}
      <DetailBubble label="Input" initialOpen={false}>
        {#snippet action()}
          {#if caseInput}
            <ValueCopyButton
              label="input"
              tooltip="Copy input"
              text={attributeValueCopy(caseInput)}
              sourceKey={displayedSelection}
            />
          {/if}
        {/snippet}
        {#if caseInput}
          <div class="eval-details__input-body">
            <AttributeValueView value={caseInput} path="input" />
          </div>
        {/if}
      </DetailBubble>
    {/snippet}

    {#snippet metadataSection()}
      <DetailBubble
        label="Metadata"
        labelSuffix={metadataCountSuffix}
        initialOpen={false}
      >
        {@render metadataTable('Test case metadata')}
      </DetailBubble>
    {/snippet}

    {@const visibleSections = [
      { id: 'result', content: resultSection },
      ...(stepsGroups.length > 0
        ? [{ id: 'steps', content: stepsSection }]
        : []),
      ...(caseInput ? [{ id: 'input', content: inputSection }] : []),
      ...(storedMetadataAttributes.length > 0
        ? [{ id: 'metadata', content: metadataSection }]
        : []),
    ]}
    <DetailStack
      label="Evaluation result details"
      storageKey="eval-detail-section-sizes"
      defaultWeights={{ Result: 0.45, Steps: 0.55 }}
      sections={visibleSections}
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

  .eval-detail-panel
    :global(
      [data-detail-section='result']
        > details
        > .detail-bubble__heading
        .detail-bubble__title-row
        > .truncate
    ) {
    color: var(--color-base-content);
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-detail-panel[data-empty-result='true']
    :global([data-detail-section='result'] .detail-bubble__content) {
    display: none;
  }

  .eval-details__subtitle,
  .eval-details__qualifier {
    @apply min-w-0 truncate text-sm;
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

  .eval-details__input-body {
    @apply min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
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
