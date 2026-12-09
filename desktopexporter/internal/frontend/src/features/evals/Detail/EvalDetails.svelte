<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowLeft01Icon, Download01Icon } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import IconButton from '@/components/shared/IconButton.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { isPlainLeftClick, itemHref, navigateToItem } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { createRead } from '@/services/reads'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalStepDetail } from '@/types/eval-types'
  import { themeSignal } from '@/state/theme.svelte'
  import { nonErrorRunPalette } from '../eval-compare'
  import { evalRunDisplayName, evalRunModelQualifier } from '../eval-format'
  import { isEvalStepFailed, type EvalStepJumpRequest } from '../eval-steps'
  import { resultStepCount } from '../eval-tree'
  import EvalStepsBubble, {
    type EvalStepsBubbleGroup,
  } from './EvalStepsBubble.svelte'
  import EvalStepMetricsBubble from './EvalStepMetricsBubble.svelte'
  import type { EvalStepChartGroupInput } from './eval-step-chart'
  import {
    buildEvalDetailGraders,
    buildEvalDetailHeader,
    buildEvalDetailMetadata,
    evalSelectionDownloadFilename,
    isPresentAttributeValue,
    serializeEvalSelectionJSON,
    type EvalDetailSelection,
  } from './eval-details'

  type Props = {
    selection: EvalDetailSelection | null
    loading?: boolean
    error?: string | null
    runColor?: string
    runDisplayName?: string
    stepJumpRequest?: EvalStepJumpRequest | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onConsumeStepJump?: (nonce: number) => void
    onRetry?: () => void
    backLabel?: string
    onBackToCase?: () => void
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

  let {
    selection,
    loading = false,
    error = null,
    runColor = 'var(--color-primary)',
    runDisplayName,
    stepJumpRequest = null,
    hydratedStepPayloads,
    onRequestStepDetail,
    onConsumeStepJump,
    onRetry,
    backLabel = 'Back to case',
    onBackToCase,
  }: Props = $props()

  // Retain the displayed selection during refreshes so Copy and Download
  // always serialize the record currently shown in the pane.
  let displayedSelection = $state.raw<EvalDetailSelection | null>(
    untrack(() => selection)
  )

  $effect.pre(() => {
    if (selection !== null) {
      displayedSelection = selection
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

  let showBackButton = $derived(
    Boolean(
      onBackToCase &&
      displayedSelection &&
      (displayedSelection.kind === 'step' || displayedSelection.kind === 'loop')
    )
  )

  let header = $derived(
    displayedSelection ? buildEvalDetailHeader(displayedSelection) : null
  )

  let graders = $derived(
    displayedSelection &&
      (displayedSelection.kind === 'case' ||
        displayedSelection.kind === 'repeat')
      ? buildEvalDetailGraders(displayedSelection)
      : []
  )

  let metadataFields = $derived(
    displayedSelection ? buildEvalDetailMetadata(displayedSelection) : []
  )

  let copyLabel = $derived(
    displayedSelection?.kind === 'step'
      ? 'step'
      : displayedSelection?.kind === 'loop'
        ? 'retry loop'
        : displayedSelection?.kind === 'repeat'
          ? 'repeat'
          : 'test case'
  )

  let stepsGroups = $derived.by((): EvalStepsBubbleGroup[] => {
    const current = displayedSelection
    if (!current || current.kind === 'step') return []
    const resolvedName = runDisplayName ?? evalRunDisplayName(current.run)
    if (current.kind === 'loop') {
      const { run, result, loop } = current
      return [
        {
          runID: run.id,
          caseID: current.evalCase.id,
          resultID: result.id,
          groupKey: loop.key,
          name: resolvedName,
          modelLabel: evalRunModelQualifier(run),
          isBase: false,
          color: runColor,
          allowColorPick: false,
          stepCount: loop.steps.length,
          errorCount: loop.errCount,
          steps: loop.steps.map(entry => entry.step),
          stepOffset: loop.startIndex,
        },
      ]
    }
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
      const repSuffix = hasRepeats ? ` · #${(res.repeatIndex ?? idx) + 1}` : ''
      out.push({
        runID: current.run.id,
        caseID: current.evalCase.id,
        resultID: res.id,
        groupKey: `${encodeURIComponent(current.run.id)}:${encodeURIComponent(res.id)}`,
        name: `${resolvedName}${repSuffix}`,
        modelLabel: evalRunModelQualifier(current.run),
        isBase: false,
        color: runColor,
        allowColorPick: false,
        stepCount: count,
        errorCount: errCount,
        steps: res.steps,
      })
    }
    return out
  })

  function stepJumpMatchesSelection(
    sel: EvalDetailSelection | null,
    jump: EvalStepJumpRequest
  ): boolean {
    if (!sel || sel.kind === 'step') return false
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
  let activeChartStep = $state.raw<{
    readonly groupKey: string
    readonly stepIndex: number
  } | null>(null)

  let stepsResetKey = $derived(
    displayedSelection?.kind === 'loop'
      ? displayedSelection.loop.key
      : displayedSelection?.kind === 'repeat'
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
    const current = displayedSelection
    if (
      !current ||
      (current.kind !== 'case' && current.kind !== 'repeat') ||
      stepsGroups.length === 0
    ) {
      return []
    }
    const palette = nonErrorRunPalette(themeSignal.value)
    const multiRepeat = stepsGroups.length > 1
    const results = current.evalCase.results
    const out: EvalStepChartGroupInput[] = []
    for (let idx = 0; idx < stepsGroups.length; idx++) {
      const grp = stepsGroups[idx]!
      const res =
        current.kind === 'repeat'
          ? current.result
          : results.find(item => item.id === grp.resultID)
      const color = multiRepeat ? palette[idx % palette.length]! : grp.color
      out.push({
        runID: grp.runID,
        caseID: grp.caseID,
        resultID: res?.id ?? null,
        groupKey: grp.groupKey,
        name: grp.name,
        isBase: grp.isBase,
        color,
        currency: res?.costCurrency ?? current.run.costCurrency,
        steps: grp.steps,
      })
    }
    return out
  })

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
    if (!current || current.kind === 'step' || current.kind === 'loop') {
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
    if (!current || current.kind === 'step' || current.kind === 'loop') {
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

  function openTrace(event: MouseEvent, traceID: string) {
    if (!isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem('traces', traceID, 'push')
  }

  let caseTarget = $derived.by((): AttributeValue | null => {
    const current = displayedSelection
    if (!current || current.kind === 'step' || current.kind === 'loop') {
      return null
    }
    return isPresentAttributeValue(current.evalCase.target)
      ? current.evalCase.target
      : null
  })

  let caseInput = $derived.by((): AttributeValue | null => {
    const current = displayedSelection
    if (!current || current.kind === 'step' || current.kind === 'loop') {
      return null
    }
    return isPresentAttributeValue(current.evalCase.input)
      ? current.evalCase.input
      : null
  })

  let stepErrorMessage = $derived(
    displayedSelection?.kind === 'step'
      ? displayedSelection.step.errorMessage?.trim() || null
      : null
  )

  let stepOutput = $derived(
    displayedSelection?.kind === 'step' &&
      isPresentAttributeValue(displayedSelection.step.output)
      ? displayedSelection.step.output
      : null
  )

  let stepInput = $derived(
    displayedSelection?.kind === 'step' &&
      isPresentAttributeValue(displayedSelection.step.input)
      ? displayedSelection.step.input
      : null
  )
</script>

<div class="eval-detail-panel">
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
    {:else}
      <p class="eval-details__empty">
        Select a test case or step to view details
      </p>
    {/if}
  {:else}
    {#snippet backButton()}
      <IconButton
        label={backLabel}
        tooltip={backLabel}
        onclick={() => onBackToCase?.()}
      >
        <HugeiconsIcon
          icon={ArrowLeft01Icon}
          size={16}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      </IconButton>
    {/snippet}

    <PaneHeader
      pill
      mode="title"
      title={header.title}
      ariaLabel="Evaluation details"
      leading={showBackButton ? backButton : undefined}
    >
      {#snippet titleTrailing()}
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
          <span class="eval-dot eval-dot--{header.dot}" aria-hidden="true"
          ></span>
        {/if}
        {#if header.badgeText}
          <span class="badge-count shrink-0 text-sm">{header.badgeText}</span>
        {/if}
      {/snippet}

      {#snippet metaRight()}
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

    <div class="eval-detail-panel__scroll">
      {#if displayedSelection.kind === 'step'}
        {#if stepErrorMessage || stepOutput || stepInput}
          <div class="eval-details__section">
            <table class="detail-fields w-full" aria-label="Step fields">
              <tbody>
                {#if stepErrorMessage}
                  <DetailProperty
                    fieldName="error_message"
                    fieldType="string"
                    fieldValue={stepErrorMessage}
                    valueTone="error"
                    showType={true}
                    sourceKey={displayedSelection}
                  />
                {/if}
                {#if stepOutput}
                  <DetailProperty
                    fieldName="output"
                    fieldType={stepOutput.kind}
                    typedValue={stepOutput}
                    jsonText={structuredValueText(stepOutput)}
                    sourceKey={displayedSelection}
                  />
                {/if}
                {#if stepInput}
                  <DetailProperty
                    fieldName="input"
                    fieldType={stepInput.kind}
                    typedValue={stepInput}
                    jsonText={structuredValueText(stepInput)}
                    sourceKey={displayedSelection}
                  />
                {/if}
              </tbody>
            </table>
          </div>
        {/if}

        <div class="eval-details__bubble">
          <DetailBubble label="Metadata" disabled={metadataFields.length === 0}>
            {#if metadataFields.length > 0}
              <table class="detail-fields w-full" aria-label="Step metadata">
                <tbody>
                  {#each metadataFields as field (field.id)}
                    {#if field.traceID}
                      {@const traceID = field.traceID}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      >
                        {#snippet value()}
                          <a
                            class="eval-trace-link"
                            href={itemHref('traces', traceID)}
                            title={traceID}
                            aria-label={`Open trace ${traceID}`}
                            onclick={event => openTrace(event, traceID)}
                          >
                            <Identifier value={traceID} />
                          </a>
                        {/snippet}
                      </DetailProperty>
                    {:else}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      />
                    {/if}
                  {/each}
                </tbody>
              </table>
            {/if}
          </DetailBubble>
        </div>
      {:else if displayedSelection.kind === 'loop'}
        <EvalStepsBubble
          groups={stepsGroups}
          resetKey={stepsResetKey}
          {hydratedStepPayloads}
          {onRequestStepDetail}
        />

        <div class="eval-details__bubble">
          <DetailBubble label="Metadata" disabled={metadataFields.length === 0}>
            {#if metadataFields.length > 0}
              <table
                class="detail-fields w-full"
                aria-label="Retry loop metadata"
              >
                <tbody>
                  {#each metadataFields as field (field.id)}
                    {#if field.traceID}
                      {@const traceID = field.traceID}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      >
                        {#snippet value()}
                          <a
                            class="eval-trace-link"
                            href={itemHref('traces', traceID)}
                            title={traceID}
                            aria-label={`Open trace ${traceID}`}
                            onclick={event => openTrace(event, traceID)}
                          >
                            <Identifier value={traceID} />
                          </a>
                        {/snippet}
                      </DetailProperty>
                    {:else}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      />
                    {/if}
                  {/each}
                </tbody>
              </table>
            {/if}
          </DetailBubble>
        </div>
      {:else}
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
                  </span>
                  <span class="eval-grader-row__score">
                    {#if grader.scoreText}
                      <span>{grader.scoreText}</span>
                    {/if}
                    {#if grader.verdictText}
                      <span class="text-subtle">{grader.verdictText}</span>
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
            <table class="detail-fields w-full" aria-label="Test case fields">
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

        <EvalStepsBubble
          groups={stepsGroups}
          resetKey={stepsResetKey}
          jumpRequest={effectiveStepJump}
          {hydratedStepPayloads}
          {onRequestStepDetail}
          onJumpApplied={handleJumpApplied}
          onSelectedStepChange={step => {
            activeChartStep = step
          }}
        />

        <EvalStepMetricsBubble
          groups={stepChartGroups}
          resetKey={stepsResetKey}
          selectedStep={activeChartStep}
          onSelectStep={handleChartStepSelect}
        />

        <div class="eval-details__bubble">
          <DetailBubble label="Input" initialOpen={false} disabled={!caseInput}>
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
        </div>

        <div class="eval-details__bubble">
          <DetailBubble label="Metadata" disabled={metadataFields.length === 0}>
            {#if metadataFields.length > 0}
              <table
                class="detail-fields w-full"
                aria-label="Test case metadata"
              >
                <tbody>
                  {#each metadataFields as field (field.id)}
                    {#if field.traceID}
                      {@const traceID = field.traceID}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      >
                        {#snippet value()}
                          <a
                            class="eval-trace-link"
                            href={itemHref('traces', traceID)}
                            title={traceID}
                            aria-label={`Open trace ${traceID}`}
                            onclick={event => openTrace(event, traceID)}
                          >
                            <Identifier value={traceID} />
                          </a>
                        {/snippet}
                      </DetailProperty>
                    {:else}
                      <DetailProperty
                        fieldName={field.key}
                        qualifier={field.qualifier}
                        fieldType={field.type ?? ''}
                        fieldValue={field.value}
                        showType={false}
                        sourceKey={displayedSelection}
                      />
                    {/if}
                  {/each}
                </tbody>
              </table>
            {/if}
          </DetailBubble>
        </div>
      {/if}
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-detail-panel {
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  .eval-detail-panel__scroll {
    @apply flex min-h-0 flex-1 flex-col gap-2 overflow-y-auto pt-2 pb-4;
    scrollbar-width: thin;
  }

  .eval-details__empty {
    @apply p-4 text-sm;
    color: var(--color-subtle);
  }

  .eval-detail-panel :global(.pane-header__title) {
    flex: 0 1 auto;
    min-width: min(5.5rem, 100%);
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

  .eval-details__input-body {
    @apply min-w-0 py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .eval-trace-link {
    @apply cursor-pointer whitespace-nowrap underline underline-offset-2;
    color: var(--color-primary);
  }

  .eval-trace-link:hover {
    opacity: 0.85;
  }

  .eval-details__bubble {
    @apply min-w-0;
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
