<script module lang="ts">
  import type { EvalStep } from '@/types/eval-types'

  export type EvalStepsBubbleGroup = {
    readonly runID: string
    readonly caseID: string
    readonly compareCaseID?: string
    readonly resultID?: string | null
    readonly groupKey: string
    readonly name: string
    readonly modelLabel: string | null
    readonly isBase: boolean
    readonly color: string
    readonly allowColorPick: boolean
    readonly currency?: string | null
    readonly stepCount: number
    readonly errorCount: number
    readonly steps: readonly EvalStep[]
    readonly stepOffset?: number
  }
</script>

<script lang="ts">
  import { tick, untrack } from 'svelte'
  import ErrorNavigationBadge from '@/components/shared/Cards/ErrorNavigationBadge.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailNav from '@/components/shared/Detail/DetailNav.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import TraceReferenceLink from '@/components/shared/Detail/TraceReferenceLink.svelte'
  import { structuredValueText } from '@/components/shared/Detail/detail-value'
  import { formatDuration } from '@/utils/time'
  import type { EvalStepDetail } from '@/types/eval-types'
  import EvalStepIcon from '../EvalStepIcon.svelte'
  import {
    isEvalStepFailed,
    stepDisplayName,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import EvalStepChart from './EvalStepChart.svelte'
  import {
    atomicTraceRef,
    formatSingleCost,
    formatTokenBreakdown,
    isPresentAttributeValue,
  } from './eval-details'
  import {
    EVAL_STEP_CHART_METRICS,
    EVAL_STEP_CHART_METRIC_LABELS,
    buildEvalStepChartModel,
    type EvalStepChartMetric,
  } from './eval-step-chart'

  type Props = {
    groups: readonly EvalStepsBubbleGroup[]
    resetKey?: unknown
    jumpRequest?: EvalStepJumpRequest | null
    focusedStep?: EvalFocusedStep | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onJumpApplied?: (jump: EvalStepJumpRequest) => void
    onUserSelectStep?: (step: EvalUserSelectedStep) => void
    onDisplayedStepChange?: (step: EvalUserSelectedStep | null) => void
  }

  let {
    groups,
    resetKey = null,
    jumpRequest = null,
    focusedStep = null,
    hydratedStepPayloads,
    onRequestStepDetail,
    onJumpApplied,
    onUserSelectStep,
    onDisplayedStepChange,
  }: Props = $props()

  let rootEl = $state<HTMLDivElement | null>(null)
  let fieldsTableEl = $state<HTMLTableElement | null>(null)
  let minFieldsHeightPx = $state(0)
  let userMetric = $state<EvalStepChartMetric>('tokens')
  let selectedGroupKey = $state<string | null>(null)
  let selectedLocalIndex = $state<number | null>(null)
  let forceOpenNonce = $state(0)
  let pendingJump = $state.raw<EvalStepJumpRequest | null>(null)
  let pendingFocus = $state.raw<EvalFocusedStep | null>(null)
  let lastResetKey = $state<unknown>(undefined)
  let lastSeenJumpNonce = 0
  let lastSeenFocusNonce = 0
  let userSelectedStep = false
  let initializedStepsState = false
  let lastHasSteps = false
  const requestedStepByKey = new Map<string, EvalStep>()

  function stepPayloadKey(runID: string, stepID: string): string {
    return `${encodeURIComponent(runID)}:${encodeURIComponent(stepID)}`
  }

  function resolveStep(group: EvalStepsBubbleGroup, step: EvalStep): EvalStep {
    const detail = hydratedStepPayloads?.get(
      stepPayloadKey(group.runID, step.id)
    )
    return detail ? detail.step : step
  }

  function stepHasLoadedPayload(
    group: EvalStepsBubbleGroup,
    step: EvalStep
  ): boolean {
    if (step.payloadsLoaded === true) return true
    if (hydratedStepPayloads?.has(stepPayloadKey(group.runID, step.id))) {
      return true
    }
    if (step.payloadsLoaded === false) return false
    return step.input !== null || step.output !== null || step.extras !== null
  }

  let resolvedGroups = $derived.by((): EvalStepsBubbleGroup[] =>
    groups.map(group => {
      if (group.steps.length === 0 || !hydratedStepPayloads) return group
      let changed = false
      const nextSteps = group.steps.map(step => {
        const resolved = resolveStep(group, step)
        if (resolved !== step) changed = true
        return resolved
      })
      return changed ? { ...group, steps: nextSteps } : group
    })
  )

  let totalStepCount = $derived.by(() => {
    let sum = 0
    for (const g of resolvedGroups) {
      sum += Math.max(g.stepCount, g.steps.length)
    }
    return sum
  })

  function groupErrorCount(group: EvalStepsBubbleGroup): number {
    if (group.steps.length === 0) return group.errorCount
    let count = 0
    for (const st of group.steps) {
      if (isEvalStepFailed(st)) count++
    }
    return count
  }

  function defaultGroupFor(
    list: readonly EvalStepsBubbleGroup[]
  ): EvalStepsBubbleGroup | null {
    for (const g of list) {
      if (groupErrorCount(g) > 0 && g.steps.length > 0) return g
    }
    for (const g of list) {
      if (g.steps.length > 0) return g
    }
    return list[0] ?? null
  }

  function defaultStepIndexForGroup(
    group: EvalStepsBubbleGroup | null
  ): number | null {
    if (!group || group.steps.length === 0) return null
    for (let i = 0; i < group.steps.length; i++) {
      if (isEvalStepFailed(group.steps[i]!)) return i
    }
    return 0
  }

  function applyDefaultSelection(list: readonly EvalStepsBubbleGroup[]) {
    const target = defaultGroupFor(list)
    selectedGroupKey = target?.groupKey ?? null
    selectedLocalIndex = defaultStepIndexForGroup(target)
  }

  $effect.pre(() => {
    const hasLoadedSteps = resolvedGroups.some(g => g.steps.length > 0)
    const hasAnySteps = totalStepCount > 0
    if (!initializedStepsState) {
      initializedStepsState = true
      lastHasSteps = hasAnySteps
    } else {
      if (hasAnySteps && !lastHasSteps) {
        forceOpenNonce++
      }
      lastHasSteps = hasAnySteps
    }

    if (resetKey !== lastResetKey) {
      lastResetKey = resetKey
      minFieldsHeightPx = 0
      pendingJump = null
      if (pendingFocus?.nonce !== focusedStep?.nonce) {
        pendingFocus = null
      }
      userMetric = 'tokens'
      userSelectedStep = false
      requestedStepByKey.clear()
      untrack(() => {
        if (hasLoadedSteps) {
          applyDefaultSelection(resolvedGroups)
        } else {
          selectedGroupKey = resolvedGroups[0]?.groupKey ?? null
          selectedLocalIndex = null
        }
      })
      return
    }

    if (
      hasLoadedSteps &&
      !userSelectedStep &&
      (selectedGroupKey === null || selectedLocalIndex === null)
    ) {
      untrack(() => applyDefaultSelection(resolvedGroups))
      return
    }

    if (selectedGroupKey !== null) {
      const current = resolvedGroups.find(g => g.groupKey === selectedGroupKey)
      if (!current) {
        untrack(() => applyDefaultSelection(resolvedGroups))
      } else if (current.steps.length === 0) {
        selectedLocalIndex = null
      } else if (
        selectedLocalIndex === null ||
        selectedLocalIndex < 0 ||
        selectedLocalIndex >= current.steps.length
      ) {
        selectedLocalIndex = defaultStepIndexForGroup(current)
      }
    }
  })

  function findGroupForTarget(target: {
    readonly runID: string
    readonly caseID: string
    readonly compareCaseID?: string
    readonly resultID?: string | null
  }): EvalStepsBubbleGroup | undefined {
    const matchingCase = resolvedGroups.filter(
      g =>
        g.caseID === target.caseID ||
        g.compareCaseID === target.caseID ||
        (target.compareCaseID !== undefined &&
          (g.caseID === target.compareCaseID ||
            g.compareCaseID === target.compareCaseID))
    )
    if (matchingCase.length === 0) return undefined
    const runMatches = matchingCase.filter(g => g.runID === target.runID)
    if (runMatches.length === 0) return undefined
    if (target.resultID) {
      const exactResultMatch = runMatches.find(
        g => g.resultID === target.resultID
      )
      if (exactResultMatch) return exactResultMatch
      if (runMatches.length > 1) return undefined
    }
    return runMatches[0]
  }

  $effect(() => {
    const incoming = jumpRequest
    if (!incoming || incoming.nonce === lastSeenJumpNonce) return
    lastSeenJumpNonce = incoming.nonce
    const currentGroups = resolvedGroups
    if (
      currentGroups.length > 0 &&
      !currentGroups.some(
        g => g.caseID === incoming.caseID || g.compareCaseID === incoming.caseID
      )
    ) {
      return
    }
    untrack(() => {
      pendingJump = incoming
    })
  })

  $effect(() => {
    const jump = pendingJump
    if (!jump) return
    const group = findGroupForTarget(jump)
    if (!group || group.steps.length === 0) return
    const end = Math.min(
      group.steps.length,
      Math.max(jump.startIndex + 1, jump.endIndex)
    )
    let targetIdx = Math.max(
      0,
      Math.min(group.steps.length - 1, jump.startIndex)
    )
    for (let i = targetIdx; i < end; i++) {
      if (isEvalStepFailed(group.steps[i]!)) {
        targetIdx = i
        break
      }
    }
    untrack(() => {
      pendingJump = null
      const detailsEl = rootEl?.querySelector<HTMLDetailsElement>(
        'details.detail-bubble__disclosure'
      )
      if (detailsEl && !detailsEl.open) {
        forceOpenNonce++
      }
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = targetIdx
      onJumpApplied?.(jump)
    })
  })

  $effect(() => {
    const incoming = focusedStep
    if (!incoming) {
      untrack(() => {
        pendingFocus = null
      })
      return
    }
    if (incoming.nonce === lastSeenFocusNonce) return
    lastSeenFocusNonce = incoming.nonce
    untrack(() => {
      pendingFocus = incoming
    })
  })

  $effect(() => {
    const focus = pendingFocus
    if (!focus) return
    const group = findGroupForTarget(focus)
    if (!group || group.steps.length === 0) return
    const targetIdx = group.steps.findIndex(st => st.id === focus.stepID)
    if (targetIdx === -1) return
    untrack(() => {
      pendingFocus = null
      const detailsEl = rootEl?.querySelector<HTMLDetailsElement>(
        'details.detail-bubble__disclosure'
      )
      if (detailsEl && !detailsEl.open) {
        forceOpenNonce++
      }
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = targetIdx
      void tick().then(() => {
        rootEl
          ?.querySelector<HTMLElement>('.detail-bubble__heading')
          ?.scrollIntoView?.({ block: 'nearest' })
        rootEl
          ?.querySelector<HTMLElement>('.detail-nav')
          ?.scrollIntoView?.({ block: 'nearest' })
      })
    })
  })

  let activeGroup = $derived.by((): EvalStepsBubbleGroup | null => {
    if (resolvedGroups.length === 0) return null
    if (selectedGroupKey !== null) {
      const matched = resolvedGroups.find(g => g.groupKey === selectedGroupKey)
      if (matched) return matched
    }
    return defaultGroupFor(resolvedGroups)
  })

  let activeIndex = $derived.by((): number | null => {
    if (!activeGroup || activeGroup.steps.length === 0) return null
    if (
      selectedLocalIndex !== null &&
      selectedLocalIndex >= 0 &&
      selectedLocalIndex < activeGroup.steps.length
    ) {
      return selectedLocalIndex
    }
    return defaultStepIndexForGroup(activeGroup)
  })

  let activeStep = $derived(
    activeGroup && activeIndex !== null
      ? (activeGroup.steps[activeIndex] ?? null)
      : null
  )

  $effect(() => {
    const group = activeGroup
    const index = activeIndex
    if (!group || index === null || !onRequestStepDetail) return
    const rawGroup = groups.find(g => g.groupKey === group.groupKey)
    const rawStep = rawGroup?.steps[index]
    const resolved = group.steps[index]
    if (!rawStep || !resolved) return
    if (stepHasLoadedPayload(group, resolved)) return
    const key = stepPayloadKey(group.runID, rawStep.id)
    if (requestedStepByKey.get(key) === rawStep) return
    requestedStepByKey.set(key, rawStep)
    untrack(() => {
      onRequestStepDetail(group.runID, rawStep.id)
    })
  })

  $effect(() => {
    const group = activeGroup
    const step = activeStep
    const cb = onDisplayedStepChange
    if (!cb) return
    untrack(() => {
      cb(
        group && step
          ? {
              runID: group.runID,
              caseID: group.caseID,
              compareCaseID: group.compareCaseID,
              resultID: group.resultID ?? null,
              stepID: step.id,
            }
          : null
      )
    })
  })

  $effect(() => {
    const el = fieldsTableEl
    const stepID = activeStep?.id ?? null
    const loaded = activeStep?.payloadsLoaded ?? false
    void stepID
    void loaded
    if (!el || stepID === null) return
    let cancelled = false
    void tick().then(() => {
      if (cancelled || !fieldsTableEl) return
      const measured = fieldsTableEl.getBoundingClientRect().height
      if (measured > 0) {
        const clamped = Math.min(measured, 320)
        if (clamped > minFieldsHeightPx) {
          minFieldsHeightPx = clamped
        }
      }
    })
    return () => {
      cancelled = true
    }
  })

  let chartModel = $derived(buildEvalStepChartModel(resolvedGroups, userMetric))

  let activeGroupFailedIndices = $derived.by((): number[] => {
    if (!activeGroup) return []
    const out: number[] = []
    for (let i = 0; i < activeGroup.steps.length; i++) {
      if (isEvalStepFailed(activeGroup.steps[i]!)) out.push(i)
    }
    return out
  })

  let currentFailureOrdinal = $derived.by((): number | null => {
    if (activeIndex === null) return null
    const pos = activeGroupFailedIndices.indexOf(activeIndex)
    return pos >= 0 ? pos + 1 : null
  })

  let prevFailureIndex = $derived.by((): number | null => {
    if (activeIndex === null) return null
    return activeGroupFailedIndices.findLast(idx => idx < activeIndex) ?? null
  })

  let nextFailureIndex = $derived.by((): number | null => {
    if (activeIndex === null) return activeGroupFailedIndices[0] ?? null
    return activeGroupFailedIndices.find(idx => idx > activeIndex) ?? null
  })

  function notifyUserSelectStep(
    group: EvalStepsBubbleGroup,
    stepIndex: number
  ) {
    const step = group.steps[stepIndex]
    if (!step || !onUserSelectStep) return
    onUserSelectStep({
      runID: group.runID,
      caseID: group.caseID,
      compareCaseID: group.compareCaseID,
      resultID: group.resultID ?? null,
      stepID: step.id,
    })
  }

  function findScrollableParent(el: HTMLElement): HTMLElement | null {
    let cur = el.parentElement
    while (cur) {
      if (cur.scrollHeight > cur.clientHeight) {
        const overflowY = getComputedStyle(cur).overflowY
        if (overflowY === 'auto' || overflowY === 'scroll') return cur
      }
      cur = cur.parentElement
    }
    return null
  }

  function preserveScrollAnchor(applyChange: () => void) {
    const beforeTop = rootEl?.getBoundingClientRect().top ?? null
    applyChange()
    if (beforeTop === null || !rootEl) return
    void tick().then(() => {
      if (!rootEl) return
      const scroller = findScrollableParent(rootEl)
      if (!scroller) return
      const afterTop = rootEl.getBoundingClientRect().top
      const delta = afterTop - beforeTop
      if (Math.abs(delta) > 0.5) {
        scroller.scrollTop += delta
      }
    })
  }

  function selectStepInGroup(groupKey: string, stepIndex: number) {
    const group = resolvedGroups.find(g => g.groupKey === groupKey)
    if (!group || group.steps.length === 0) return
    const clampedIndex = Math.max(
      0,
      Math.min(group.steps.length - 1, stepIndex)
    )
    preserveScrollAnchor(() => {
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = clampedIndex
      notifyUserSelectStep(group, clampedIndex)
    })
  }

  function stepBy(delta: number) {
    if (!activeGroup || activeIndex === null) return
    selectStepInGroup(activeGroup.groupKey, activeIndex + delta)
  }

  function goPrevFailure() {
    if (activeGroup && prevFailureIndex !== null) {
      selectStepInGroup(activeGroup.groupKey, prevFailureIndex)
    }
  }

  function goNextFailure() {
    if (activeGroup && nextFailureIndex !== null) {
      selectStepInGroup(activeGroup.groupKey, nextFailureIndex)
    }
  }

  let singleGroupDisplayCount = $derived(
    resolvedGroups.length === 1
      ? Math.max(resolvedGroups[0]!.stepCount, resolvedGroups[0]!.steps.length)
      : 0
  )

  let hasHeaderAction = $derived(
    activeGroupFailedIndices.length > 0 || chartModel.showMetricToggle
  )

  let activeStepFailed = $derived(
    activeStep ? isEvalStepFailed(activeStep) : false
  )

  let activeStepCostText = $derived.by(() => {
    if (!activeStep || !activeGroup) return null
    return formatSingleCost(
      activeStep.cost,
      activeStep.costCurrency ?? activeGroup.currency ?? null
    )
  })

  let activeStepTokensText = $derived(
    activeStep
      ? formatTokenBreakdown(
          activeStep.totalTokens,
          activeStep.inputTokens,
          activeStep.outputTokens,
          activeStep.cacheTokens,
          activeStep.reasoningTokens
        )
      : null
  )

  let stepErrorMessage = $derived(activeStep?.errorMessage?.trim() || null)
  let stepOutput = $derived(
    activeStep && isPresentAttributeValue(activeStep.output)
      ? activeStep.output
      : null
  )
  let stepInput = $derived(
    activeStep && isPresentAttributeValue(activeStep.input)
      ? activeStep.input
      : null
  )
  let stepExtras = $derived(
    activeStep && isPresentAttributeValue(activeStep.extras)
      ? activeStep.extras
      : null
  )
  let stepTraceRef = $derived(activeStep ? atomicTraceRef(activeStep) : null)
  let stepStatusLabel = $derived.by(() => {
    const raw = activeStep?.status?.trim() || null
    if (!raw) return null
    const norm = raw.toLowerCase()
    if (norm === 'ok' && !activeStepFailed) return null
    if ((norm === 'error' || norm === 'failed') && stepErrorMessage) {
      return null
    }
    return raw
  })

  let stepSourceKey = $derived(
    activeGroup && activeStep
      ? `${activeGroup.groupKey}:${activeStep.id}:${activeStep.payloadsLoaded ? 'full' : 'meta'}`
      : undefined
  )
</script>

{#snippet singleCountSuffix()}
  {#if resolvedGroups.length === 1 && singleGroupDisplayCount > 0}
    <span
      class="badge-count shrink-0"
      aria-label={`${singleGroupDisplayCount.toLocaleString()} steps`}
    >
      [{singleGroupDisplayCount.toLocaleString()}]
    </span>
  {/if}
{/snippet}

{#snippet headerAction()}
  {#if activeGroupFailedIndices.length > 0}
    <ErrorNavigationBadge
      count={activeGroupFailedIndices.length}
      index={currentFailureOrdinal}
      previous={prevFailureIndex !== null}
      next={nextFailureIndex !== null}
      onPrevious={goPrevFailure}
      onNext={goNextFailure}
      unit="err"
      noun="error"
    />
  {/if}
  {#if chartModel.showMetricToggle}
    <div class="steps-filter-tabs" role="group" aria-label="Step chart metric">
      {#each EVAL_STEP_CHART_METRICS as metric (metric)}
        <button
          type="button"
          class="steps-filter-tab"
          aria-pressed={chartModel.metric === metric}
          onclick={() => {
            userMetric = metric
          }}
        >
          {EVAL_STEP_CHART_METRIC_LABELS[metric]}
        </button>
      {/each}
    </div>
  {/if}
{/snippet}

<div bind:this={rootEl} class="eval-steps-bubble">
  {#key forceOpenNonce}
    <DetailBubble
      label="Steps"
      labelSuffix={resolvedGroups.length === 1 && singleGroupDisplayCount > 0
        ? singleCountSuffix
        : undefined}
      action={hasHeaderAction ? headerAction : undefined}
      initialOpen={totalStepCount > 0}
      disabled={totalStepCount === 0}
    >
      <div class="eval-steps-body">
        {#if chartModel.hasChartContent}
          <EvalStepChart
            model={chartModel}
            groups={resolvedGroups}
            activeGroupKey={activeGroup?.groupKey ?? null}
            activeStepIndex={activeIndex}
            {resetKey}
            onSelectStep={selectStepInGroup}
          />
        {/if}

        {#if activeGroup && activeStep && activeIndex !== null}
          {@const activeDisplayCount = Math.max(
            activeGroup.stepCount,
            activeGroup.steps.length
          )}
          {@const activeKind = activeStep.kind?.trim()}
          {@const activeName = stepDisplayName(activeStep)}

          <div class="flex items-center justify-center pt-1 pb-0.5">
            <DetailNav
              index={activeIndex}
              total={Math.max(
                activeDisplayCount - (activeGroup.stepOffset ?? 0),
                activeGroup.steps.length
              )}
              label="step"
              onFirst={() => selectStepInGroup(activeGroup.groupKey, 0)}
              onPrev={() => stepBy(-1)}
              onNext={() => stepBy(1)}
              onLast={() =>
                selectStepInGroup(
                  activeGroup.groupKey,
                  Math.max(0, activeGroup.steps.length - 1)
                )}
            />
          </div>

          <div
            class="step-fields-wrap"
            style:min-height={minFieldsHeightPx > 0
              ? `${minFieldsHeightPx}px`
              : undefined}
          >
            <table
              bind:this={fieldsTableEl}
              class="detail-fields w-full"
              aria-label="Selected step fields"
            >
              <tbody>
                <DetailProperty
                  fieldName="step"
                  qualifier={activeKind && activeKind !== activeName
                    ? activeKind
                    : undefined}
                  origin={resolvedGroups.length > 1
                    ? activeGroup.isBase
                      ? `${activeGroup.name} · base`
                      : activeGroup.name
                    : undefined}
                  fieldType=""
                  fieldValue={activeName}
                  showType={false}
                  sourceKey={stepSourceKey}
                >
                  {#snippet value()}
                    <span class="inline-flex min-w-0 items-center gap-1.5">
                      <EvalStepIcon
                        kind={activeStep.kind}
                        hasError={activeStepFailed}
                        color={activeGroup.color}
                      />
                      <span class="min-w-0">{activeName}</span>
                    </span>
                  {/snippet}
                </DetailProperty>
                {#if stepErrorMessage}
                  <DetailProperty
                    fieldName="error_message"
                    fieldType="string"
                    fieldValue={stepErrorMessage}
                    valueTone="error"
                    showType={true}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if stepInput}
                  <DetailProperty
                    fieldName="input"
                    fieldType={stepInput.kind}
                    typedValue={stepInput}
                    jsonText={structuredValueText(stepInput)}
                    clampStructured={true}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if stepOutput}
                  <DetailProperty
                    fieldName="output"
                    fieldType={stepOutput.kind}
                    typedValue={stepOutput}
                    jsonText={structuredValueText(stepOutput)}
                    clampStructured={true}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if stepStatusLabel}
                  <DetailProperty
                    fieldName="status"
                    fieldType="string"
                    fieldValue={stepStatusLabel}
                    showType={false}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if activeStep.duration !== null}
                  <DetailProperty
                    fieldName="duration"
                    fieldType=""
                    fieldValue={formatDuration(activeStep.duration)}
                    showType={false}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if activeStepTokensText}
                  <DetailProperty
                    fieldName="tokens"
                    fieldType=""
                    fieldValue={activeStepTokensText}
                    showType={false}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if activeStepCostText}
                  <DetailProperty
                    fieldName="cost"
                    fieldType=""
                    fieldValue={activeStepCostText}
                    showType={false}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if stepExtras}
                  <DetailProperty
                    fieldName="extras"
                    fieldType={stepExtras.kind}
                    typedValue={stepExtras}
                    jsonText={structuredValueText(stepExtras)}
                    clampStructured={true}
                    sourceKey={stepSourceKey}
                  />
                {/if}
                {#if stepTraceRef}
                  <DetailProperty
                    fieldName="trace_id"
                    fieldType=""
                    fieldValue={stepTraceRef.traceID}
                    showType={false}
                    sourceKey={stepSourceKey}
                  >
                    {#snippet value()}
                      <TraceReferenceLink
                        traceID={stepTraceRef.traceID}
                        spanID={stepTraceRef.spanID}
                      />
                    {/snippet}
                  </DetailProperty>
                {/if}
              </tbody>
            </table>
          </div>
        {/if}
      </div>
    </DetailBubble>
  {/key}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-steps-bubble {
    @apply min-w-0;
  }

  @container header (max-width: 375px) {
    .eval-steps-bubble :global(.detail-bubble__heading) {
      padding-inline: 0.75rem;
    }

    .eval-steps-bubble :global(.detail-bubble__heading--action) {
      padding-inline-end: calc(
        0.75rem + var(--detail-action-width, 2rem) + 0.375rem
      );
    }

    .eval-steps-bubble :global(.detail-bubble__title-row) {
      gap: 0.375rem;
    }

    .eval-steps-bubble :global(.detail-bubble__action) {
      right: 0.75rem;
      gap: 0.25rem;
    }

    .eval-steps-bubble :global(.error-nav) {
      gap: 0.25rem;
      font-size: 0.75rem;
    }

    .eval-steps-bubble :global(.error-nav__button) {
      width: 1.5rem;
      height: 1.75rem;
    }

    .steps-filter-tab {
      padding-inline: 0.3125rem;
    }
  }

  .steps-filter-tabs {
    @apply inline-flex items-center gap-0.5;
  }

  .steps-filter-tab {
    @apply inline-flex h-6 min-h-6 cursor-pointer items-center justify-center rounded-md border-0 bg-transparent px-1.5 text-xs font-normal tabular-nums whitespace-nowrap;
    color: var(--color-subtle);
  }

  .steps-filter-tab:hover {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .steps-filter-tab[aria-pressed='true'] {
    background: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  .eval-steps-body {
    @apply flex min-w-0 flex-col gap-1 pb-1;
  }

  .step-fields-wrap {
    @apply min-w-0 pt-0.5;
  }
</style>
