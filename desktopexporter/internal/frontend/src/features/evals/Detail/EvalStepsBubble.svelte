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
  import type { AttributeValue } from '@/types/api-types'
  import ErrorNavigationBadge from '@/components/shared/Cards/ErrorNavigationBadge.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import DetailNav from '@/components/shared/Detail/DetailNav.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import { structuredValueText } from '@/components/shared/Detail/detail-value'
  import { formatDuration } from '@/utils/time'
  import type { EvalStepDetail } from '@/types/eval-types'
  import EvalStepIcon from '../EvalStepIcon.svelte'
  import StepTraceLink from '../StepTraceLink.svelte'
  import {
    formatCostDelta,
    formatDurationDelta,
    formatTokenDelta,
    type EvalDeltaBadge,
  } from '../eval-compare'
  import {
    atomicTraceRef,
    isEvalStepFailed,
    stepDisplayName,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalTraceRef,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import { floatingTooltip } from '../floating-tooltip'
  import CompareStepTintedCard from './CompareStepTintedCard.svelte'
  import EvalStepChart from './EvalStepChart.svelte'
  import {
    areAttributeValuesEqual,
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

  type CompareRunStepEntry = {
    readonly group: EvalStepsBubbleGroup
    readonly step: EvalStep
    readonly stepIndex: number
    readonly stepFailed: boolean
  }

  type CompareSharedStepInfo = {
    readonly name: string
    readonly kind: string | null
    readonly sourceKey: string
  }

  type CompareStepAttributeItem = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly value: AttributeValue
    readonly sourceKey: string
  }

  type CompareStepAttributeField = {
    readonly key: 'input' | 'output' | 'extras'
    readonly items: readonly CompareStepAttributeItem[]
    readonly sharedValue: AttributeValue | null
    readonly sharedSourceKey?: string
  }

  type CompareStepMetricRow = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly text: string
    readonly delta: EvalDeltaBadge | null
  }

  type CompareStepTraceItem = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly ref: EvalTraceRef
  }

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

  let isCompareMode = $derived(resolvedGroups.length > 1)

  let maxCompareSteps = $derived.by(() => {
    let max = 0
    for (const g of resolvedGroups) {
      const count = Math.max(g.stepCount, g.steps.length)
      if (count > max) max = count
    }
    return max
  })

  let maxLoadedCompareSteps = $derived.by(() => {
    let max = 0
    for (const g of resolvedGroups) {
      if (g.steps.length > max) max = g.steps.length
    }
    return max
  })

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

  function defaultCompareSlotIndex(
    list: readonly EvalStepsBubbleGroup[]
  ): number | null {
    let maxLoaded = 0
    for (const g of list) {
      if (g.steps.length > maxLoaded) maxLoaded = g.steps.length
    }
    if (maxLoaded === 0) return null
    for (let i = 0; i < maxLoaded; i++) {
      if (list.some(g => g.steps[i] && isEvalStepFailed(g.steps[i]!))) {
        return i
      }
    }
    return 0
  }

  function defaultGroupForSlot(
    list: readonly EvalStepsBubbleGroup[],
    slotIndex: number | null
  ): EvalStepsBubbleGroup | null {
    if (slotIndex !== null) {
      for (const g of list) {
        const st = g.steps[slotIndex]
        if (st && isEvalStepFailed(st)) return g
      }
      for (const g of list) {
        if (g.steps[slotIndex]) return g
      }
    }
    return defaultGroupFor(list)
  }

  function applyDefaultSelection(list: readonly EvalStepsBubbleGroup[]) {
    if (list.length > 1) {
      const slotIndex = defaultCompareSlotIndex(list)
      selectedLocalIndex = slotIndex
      selectedGroupKey = defaultGroupForSlot(list, slotIndex)?.groupKey ?? null
      return
    }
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

    if (resolvedGroups.length > 1) {
      if (maxLoadedCompareSteps === 0) {
        selectedLocalIndex = null
      } else if (
        selectedLocalIndex === null ||
        selectedLocalIndex < 0 ||
        selectedLocalIndex >= maxLoadedCompareSteps
      ) {
        selectedLocalIndex = defaultCompareSlotIndex(resolvedGroups)
      }
      if (
        selectedGroupKey === null ||
        !resolvedGroups.some(g => g.groupKey === selectedGroupKey)
      ) {
        selectedGroupKey =
          defaultGroupForSlot(resolvedGroups, selectedLocalIndex)?.groupKey ??
          null
      }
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
    if (isCompareMode) {
      if (maxLoadedCompareSteps === 0) return null
      if (
        selectedLocalIndex !== null &&
        selectedLocalIndex >= 0 &&
        selectedLocalIndex < maxLoadedCompareSteps
      ) {
        return selectedLocalIndex
      }
      return defaultCompareSlotIndex(resolvedGroups)
    }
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

  let presentRunSteps = $derived.by((): CompareRunStepEntry[] => {
    if (!isCompareMode || activeIndex === null) return []
    const out: CompareRunStepEntry[] = []
    for (const group of resolvedGroups) {
      const step = group.steps[activeIndex]
      if (!step) continue
      out.push({
        group,
        step,
        stepIndex: activeIndex,
        stepFailed: isEvalStepFailed(step),
      })
    }
    return out
  })

  let baseStepEntry = $derived(
    presentRunSteps.find(entry => entry.group.isBase) ?? null
  )

  let displayedCompareEntry = $derived.by((): CompareRunStepEntry | null => {
    if (!isCompareMode || presentRunSteps.length === 0) return null
    return (
      presentRunSteps.find(e => e.group.groupKey === activeGroup?.groupKey) ??
      presentRunSteps[0] ??
      null
    )
  })

  function requestStepPayloadIfMissing(
    group: EvalStepsBubbleGroup,
    index: number
  ) {
    if (!onRequestStepDetail) return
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
  }

  $effect(() => {
    const index = activeIndex
    if (index === null || !onRequestStepDetail) return
    if (isCompareMode) {
      for (const group of resolvedGroups) {
        requestStepPayloadIfMissing(group, index)
      }
      return
    }
    if (activeGroup) {
      requestStepPayloadIfMissing(activeGroup, index)
    }
  })

  $effect(() => {
    const cb = onDisplayedStepChange
    if (!cb) return
    const group = isCompareMode
      ? (displayedCompareEntry?.group ?? null)
      : activeGroup
    const step = isCompareMode
      ? (displayedCompareEntry?.step ?? null)
      : activeStep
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

  let stepMeasurementKey = $derived.by(() => {
    if (isCompareMode) {
      if (activeIndex === null) return null
      return `${activeIndex}:${presentRunSteps
        .map(
          e =>
            `${e.group.groupKey}:${e.step.id}:${Boolean(e.step.payloadsLoaded)}`
        )
        .join('|')}`
    }
    return activeStep
      ? `${activeStep.id}:${Boolean(activeStep.payloadsLoaded)}`
      : null
  })

  $effect(() => {
    const el = fieldsTableEl
    const key = stepMeasurementKey
    if (!el || key === null) return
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

  let compareFailedSlotIndices = $derived.by((): number[] => {
    if (!isCompareMode) return []
    const out: number[] = []
    for (let i = 0; i < maxLoadedCompareSteps; i++) {
      if (
        resolvedGroups.some(g => g.steps[i] && isEvalStepFailed(g.steps[i]!))
      ) {
        out.push(i)
      }
    }
    return out
  })

  let activeFailedIndices = $derived(
    isCompareMode ? compareFailedSlotIndices : activeGroupFailedIndices
  )

  let currentFailureOrdinal = $derived.by((): number | null => {
    if (activeIndex === null) return null
    const pos = activeFailedIndices.indexOf(activeIndex)
    return pos >= 0 ? pos + 1 : null
  })

  let prevFailureIndex = $derived.by((): number | null => {
    if (activeIndex === null) return null
    return activeFailedIndices.findLast(idx => idx < activeIndex) ?? null
  })

  let nextFailureIndex = $derived.by((): number | null => {
    if (activeIndex === null) return activeFailedIndices[0] ?? null
    return activeFailedIndices.find(idx => idx > activeIndex) ?? null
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
    if (!group) return
    if (isCompareMode) {
      if (maxLoadedCompareSteps === 0) return
      const clampedIndex = Math.max(
        0,
        Math.min(maxLoadedCompareSteps - 1, stepIndex)
      )
      const notifyGroup = group.steps[clampedIndex]
        ? group
        : defaultGroupForSlot(resolvedGroups, clampedIndex)
      if (!notifyGroup) return
      preserveScrollAnchor(() => {
        userSelectedStep = true
        selectedGroupKey = group.groupKey
        selectedLocalIndex = clampedIndex
        notifyUserSelectStep(notifyGroup, clampedIndex)
      })
      return
    }
    if (group.steps.length === 0) return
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

  function selectCompareSlot(stepIndex: number) {
    if (maxLoadedCompareSteps === 0) return
    const clampedIndex = Math.max(
      0,
      Math.min(maxLoadedCompareSteps - 1, stepIndex)
    )
    const targetGroup =
      activeGroup && activeGroup.steps[clampedIndex]
        ? activeGroup
        : defaultGroupForSlot(resolvedGroups, clampedIndex)
    if (targetGroup) {
      selectStepInGroup(targetGroup.groupKey, clampedIndex)
    }
  }

  function stepBy(delta: number) {
    if (isCompareMode) {
      if (activeIndex === null) return
      selectCompareSlot(activeIndex + delta)
      return
    }
    if (!activeGroup || activeIndex === null) return
    selectStepInGroup(activeGroup.groupKey, activeIndex + delta)
  }

  function goPrevFailure() {
    if (prevFailureIndex === null) return
    if (isCompareMode) {
      const targetGroup = defaultGroupForSlot(resolvedGroups, prevFailureIndex)
      if (targetGroup) {
        selectStepInGroup(targetGroup.groupKey, prevFailureIndex)
      }
      return
    }
    if (activeGroup) {
      selectStepInGroup(activeGroup.groupKey, prevFailureIndex)
    }
  }

  function goNextFailure() {
    if (nextFailureIndex === null) return
    if (isCompareMode) {
      const targetGroup = defaultGroupForSlot(resolvedGroups, nextFailureIndex)
      if (targetGroup) {
        selectStepInGroup(targetGroup.groupKey, nextFailureIndex)
      }
      return
    }
    if (activeGroup) {
      selectStepInGroup(activeGroup.groupKey, nextFailureIndex)
    }
  }

  let singleGroupDisplayCount = $derived(
    resolvedGroups.length === 1
      ? Math.max(resolvedGroups[0]!.stepCount, resolvedGroups[0]!.steps.length)
      : 0
  )

  let hasHeaderAction = $derived(
    activeFailedIndices.length > 0 || chartModel.showMetricToggle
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
  function stepStatusLabelFor(step: EvalStep): string | null {
    const raw = step.status?.trim() || null
    if (!raw) return null
    const norm = raw.toLowerCase()
    if (norm === 'ok' && !isEvalStepFailed(step)) return null
    if ((norm === 'error' || norm === 'failed') && step.errorMessage?.trim()) {
      return null
    }
    return raw
  }

  function effectiveStepTotalTokens(step: EvalStep): bigint | null {
    if (step.totalTokens !== null) return step.totalTokens
    if (step.inputTokens !== null || step.outputTokens !== null) {
      return (step.inputTokens ?? 0n) + (step.outputTokens ?? 0n)
    }
    return null
  }

  function buildCompareAttributeField(
    field: 'input' | 'output' | 'extras',
    entries: readonly CompareRunStepEntry[],
    totalGroups: number
  ): CompareStepAttributeField | null {
    const items: CompareStepAttributeItem[] = []
    for (const entry of entries) {
      const value = entry.step[field]
      if (!isPresentAttributeValue(value)) continue
      const sourceKey = `${entry.group.groupKey}:${entry.step.id}:${field}:${entry.step.payloadsLoaded ? 'full' : 'meta'}`
      items.push({
        id: `${entry.group.groupKey}:${field}`,
        entry,
        value,
        sourceKey,
      })
    }
    if (items.length === 0) return null
    const first = items[0]!
    const isShared =
      items.length === totalGroups &&
      items.every(item => areAttributeValuesEqual(first.value, item.value))
    return {
      key: field,
      items,
      sharedValue: isShared ? first.value : null,
      sharedSourceKey: isShared
        ? `compare:${field}:${entries[0]?.stepIndex ?? 0}:${items.map(i => i.sourceKey).join('|')}`
        : undefined,
    }
  }

  let stepStatusLabel = $derived(
    activeStep ? stepStatusLabelFor(activeStep) : null
  )

  let stepSourceKey = $derived(
    activeGroup && activeStep
      ? `${activeGroup.groupKey}:${activeStep.id}:${activeStep.payloadsLoaded ? 'full' : 'meta'}`
      : undefined
  )

  let compareSharedStep = $derived.by((): CompareSharedStepInfo | null => {
    if (
      !isCompareMode ||
      presentRunSteps.length === 0 ||
      presentRunSteps.length !== resolvedGroups.length
    ) {
      return null
    }
    if (presentRunSteps.some(e => e.stepFailed)) return null
    if (compareTraceItems.length > 0 && compareSharedTrace === null) {
      return null
    }
    const first = presentRunSteps[0]!
    const firstName = stepDisplayName(first.step)
    const firstKind = first.step.kind?.trim() || null
    for (const entry of presentRunSteps) {
      if (stepDisplayName(entry.step) !== firstName) return null
      if ((entry.step.kind?.trim() || null) !== firstKind) return null
    }
    return {
      name: firstName,
      kind: firstKind,
      sourceKey: `compare-step:${first.stepIndex}:${firstName}`,
    }
  })

  let compareErroredSteps = $derived.by(
    (): {
      readonly id: string
      readonly entry: CompareRunStepEntry
      readonly message: string
      readonly sourceKey: string
    }[] => {
      if (!isCompareMode) return []
      const out: {
        readonly id: string
        readonly entry: CompareRunStepEntry
        readonly message: string
        readonly sourceKey: string
      }[] = []
      for (const entry of presentRunSteps) {
        const msg = entry.step.errorMessage?.trim()
        if (!msg) continue
        out.push({
          id: `${entry.group.groupKey}:${entry.step.id}:err`,
          entry,
          message: msg,
          sourceKey: `${entry.group.groupKey}:${entry.step.id}:error:${msg}`,
        })
      }
      return out
    }
  )

  let compareInputField = $derived(
    isCompareMode
      ? buildCompareAttributeField(
          'input',
          presentRunSteps,
          resolvedGroups.length
        )
      : null
  )

  let compareOutputField = $derived(
    isCompareMode
      ? buildCompareAttributeField(
          'output',
          presentRunSteps,
          resolvedGroups.length
        )
      : null
  )

  let compareExtrasField = $derived(
    isCompareMode
      ? buildCompareAttributeField(
          'extras',
          presentRunSteps,
          resolvedGroups.length
        )
      : null
  )

  let compareStatusEntries = $derived.by(
    (): {
      readonly id: string
      readonly entry: CompareRunStepEntry
      readonly label: string
    }[] => {
      if (!isCompareMode) return []
      const out: {
        readonly id: string
        readonly entry: CompareRunStepEntry
        readonly label: string
      }[] = []
      for (const entry of presentRunSteps) {
        const label = stepStatusLabelFor(entry.step)
        if (!label) continue
        out.push({ id: `${entry.group.groupKey}:status`, entry, label })
      }
      return out
    }
  )

  let compareSharedStatus = $derived.by((): string | null => {
    if (
      compareStatusEntries.length === 0 ||
      compareStatusEntries.length !== resolvedGroups.length
    ) {
      return null
    }
    const first = compareStatusEntries[0]!.label
    return compareStatusEntries.every(item => item.label === first)
      ? first
      : null
  })

  let compareDurationRows = $derived.by((): CompareStepMetricRow[] => {
    if (!isCompareMode) return []
    const out: CompareStepMetricRow[] = []
    for (const entry of presentRunSteps) {
      if (entry.step.duration === null) continue
      const delta =
        !entry.group.isBase && baseStepEntry !== null
          ? formatDurationDelta(
              baseStepEntry.step.duration,
              entry.step.duration
            )
          : null
      out.push({
        id: `${entry.group.groupKey}:duration`,
        entry,
        text: formatDuration(entry.step.duration),
        delta,
      })
    }
    return out
  })

  let compareTokenRows = $derived.by((): CompareStepMetricRow[] => {
    if (!isCompareMode) return []
    const baseTotal = baseStepEntry
      ? effectiveStepTotalTokens(baseStepEntry.step)
      : null
    const out: CompareStepMetricRow[] = []
    for (const entry of presentRunSteps) {
      const text = formatTokenBreakdown(
        entry.step.totalTokens,
        entry.step.inputTokens,
        entry.step.outputTokens,
        entry.step.cacheTokens,
        entry.step.reasoningTokens
      )
      if (!text) continue
      const delta =
        !entry.group.isBase && baseStepEntry !== null
          ? formatTokenDelta(baseTotal, effectiveStepTotalTokens(entry.step))
          : null
      out.push({
        id: `${entry.group.groupKey}:tokens`,
        entry,
        text,
        delta,
      })
    }
    return out
  })

  let compareCostRows = $derived.by((): CompareStepMetricRow[] => {
    if (!isCompareMode) return []
    const out: CompareStepMetricRow[] = []
    const baseCurr = baseStepEntry
      ? (baseStepEntry.step.costCurrency ??
        baseStepEntry.group.currency ??
        null)
      : null
    for (const entry of presentRunSteps) {
      const currency = entry.step.costCurrency ?? entry.group.currency ?? null
      const text = formatSingleCost(entry.step.cost, currency)
      if (!text) continue
      const delta =
        !entry.group.isBase && baseStepEntry !== null
          ? formatCostDelta(
              baseStepEntry.step.cost,
              baseCurr,
              entry.step.cost,
              currency,
              chartModel.currencyMode
            )
          : null
      out.push({
        id: `${entry.group.groupKey}:cost`,
        entry,
        text,
        delta,
      })
    }
    return out
  })

  let compareTraceItems = $derived.by((): CompareStepTraceItem[] => {
    if (!isCompareMode) return []
    const out: CompareStepTraceItem[] = []
    for (const entry of presentRunSteps) {
      const ref = atomicTraceRef(entry.step)
      if (!ref) continue
      out.push({
        id: `${entry.group.groupKey}:${entry.step.id}:trace`,
        entry,
        ref,
      })
    }
    return out
  })

  let compareSharedTrace = $derived.by((): EvalTraceRef | null => {
    if (
      compareTraceItems.length === 0 ||
      compareTraceItems.length !== resolvedGroups.length
    ) {
      return null
    }
    const first = compareTraceItems[0]!.ref
    return compareTraceItems.every(
      item =>
        item.ref.traceID === first.traceID && item.ref.spanID === first.spanID
    )
      ? first
      : null
  })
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
  {#if activeFailedIndices.length > 0}
    <ErrorNavigationBadge
      count={activeFailedIndices.length}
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

{#snippet compareMetricCard(
  fieldName: string,
  metricRows: readonly CompareStepMetricRow[]
)}
  <tr class="detail-property" data-field={fieldName} data-field-kind="field">
    <td class="detail-property__cell" colspan="1">
      <div
        class="detail-property__card item-state"
        role="group"
        aria-label={fieldName}
      >
        <div class="detail-property__header">
          <div class="detail-property__heading">
            <span class="detail-property__key">{fieldName}</span>
          </div>
        </div>
        <div class="detail-property__body">
          <div class="dot-metric-list">
            {#each metricRows as mRow (mRow.id)}
              <div
                class="dot-metric-row"
                use:floatingTooltip={mRow.entry.group.isBase
                  ? `${mRow.entry.group.name} · base`
                  : mRow.entry.group.name}
              >
                <div class="dot-metric-row__left">
                  <span
                    class="eval-dot dot-metric-row__dot shrink-0"
                    style:background-color={mRow.entry.group.color}
                    aria-hidden="true"
                  ></span>
                  <span class="sr-only">
                    {mRow.entry.group.name}{mRow.entry.group.isBase
                      ? ' (base)'
                      : ''}:{' '}
                  </span>
                  <span class="min-w-0 tabular-nums text-sm text-base-content">
                    {mRow.text}
                  </span>
                  {#if mRow.entry.group.isBase}
                    <span class="shrink-0 text-xs text-secondary">· base</span>
                  {/if}
                </div>
                {#if !mRow.entry.group.isBase && mRow.delta}
                  <span
                    class="ml-auto shrink-0 delta-badge delta-badge--{mRow.delta
                      .tone}"
                  >
                    {mRow.delta.text}
                  </span>
                {/if}
              </div>
            {/each}
          </div>
        </div>
      </div>
    </td>
  </tr>
{/snippet}

{#snippet compareAttributeCard(field: CompareStepAttributeField)}
  {#if field.sharedValue}
    <DetailProperty
      fieldName={field.key}
      fieldType={field.sharedValue.kind}
      typedValue={field.sharedValue}
      jsonText={structuredValueText(field.sharedValue)}
      clampStructured={true}
      sourceKey={field.sharedSourceKey}
    />
  {:else}
    <tr class="detail-property" data-field={field.key} data-field-kind="field">
      <td class="detail-property__cell" colspan="1">
        <div class="detail-property__card" role="group" aria-label={field.key}>
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">{field.key}</span>
            </div>
          </div>
          <div class="detail-property__body">
            <div class="compare-step-tinted-list">
              {#each field.items as item (item.id)}
                <CompareStepTintedCard
                  runName={item.entry.group.name}
                  isBase={item.entry.group.isBase}
                  color={item.entry.group.color}
                  fieldName={field.key}
                  value={item.value}
                  sourceKey={item.sourceKey}
                  path={`step-${field.key}-${item.entry.group.runID}-${item.entry.step.id}`}
                />
              {/each}
            </div>
          </div>
        </div>
      </td>
    </tr>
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

        {#if isCompareMode && activeIndex !== null && presentRunSteps.length > 0}
          <div class="flex items-center justify-center pt-1 pb-0.5">
            <DetailNav
              index={activeIndex}
              total={Math.max(maxCompareSteps, maxLoadedCompareSteps)}
              label="step"
              onFirst={() => selectCompareSlot(0)}
              onPrev={() => stepBy(-1)}
              onNext={() => stepBy(1)}
              onLast={() =>
                selectCompareSlot(Math.max(0, maxLoadedCompareSteps - 1))}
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
                {#if compareSharedStep}
                  <DetailProperty
                    fieldName="step"
                    qualifier={compareSharedStep.kind &&
                    compareSharedStep.kind !== compareSharedStep.name
                      ? compareSharedStep.kind
                      : undefined}
                    fieldType=""
                    fieldValue={compareSharedStep.name}
                    showType={false}
                    sourceKey={compareSharedStep.sourceKey}
                  >
                    {#snippet value()}
                      <span
                        class="flex w-full min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1"
                      >
                        <span class="inline-flex min-w-0 items-center gap-1.5">
                          <EvalStepIcon
                            kind={compareSharedStep.kind}
                            hasError={false}
                            color="var(--color-subtle)"
                          />
                          <span class="min-w-0">{compareSharedStep.name}</span>
                        </span>
                        {#if compareSharedTrace}
                          <span class="ml-auto shrink-0">
                            <StepTraceLink
                              variant="named"
                              traceID={compareSharedTrace.traceID}
                              spanID={compareSharedTrace.spanID}
                            />
                          </span>
                        {/if}
                      </span>
                    {/snippet}
                  </DetailProperty>
                {:else}
                  <tr
                    class="detail-property"
                    data-field="step"
                    data-field-kind="field"
                  >
                    <td class="detail-property__cell" colspan="1">
                      <div
                        class="detail-property__card item-state"
                        role="group"
                        aria-label="step"
                      >
                        <div class="detail-property__header">
                          <div class="detail-property__heading">
                            <span class="detail-property__key">step</span>
                          </div>
                        </div>
                        <div class="detail-property__body">
                          <div class="dot-metric-list">
                            {#each presentRunSteps as entry (entry.group.groupKey)}
                              {@const stepName = stepDisplayName(entry.step)}
                              {@const stepKind =
                                entry.step.kind?.trim() || null}
                              {@const stepTrace = atomicTraceRef(entry.step)}
                              <div
                                class="dot-metric-row"
                                use:floatingTooltip={entry.group.isBase
                                  ? `${entry.group.name} · base`
                                  : entry.group.name}
                              >
                                <div class="dot-metric-row__left">
                                  <span
                                    class="eval-dot dot-metric-row__dot shrink-0"
                                    style:background-color={entry.group.color}
                                    aria-hidden="true"
                                  ></span>
                                  <span class="sr-only">
                                    {entry.group.name}{entry.group.isBase
                                      ? ' (base)'
                                      : ''}:{' '}
                                  </span>
                                  <span
                                    class="inline-flex min-w-0 items-center gap-1.5 text-sm text-base-content"
                                  >
                                    <EvalStepIcon
                                      kind={entry.step.kind}
                                      hasError={entry.stepFailed}
                                      color={entry.group.color}
                                    />
                                    <span class="min-w-0 truncate">
                                      {stepName}
                                    </span>
                                  </span>
                                  {#if stepKind && stepKind !== stepName}
                                    <span class="shrink-0 text-xs text-subtle">
                                      · {stepKind}
                                    </span>
                                  {/if}
                                  {#if entry.group.isBase}
                                    <span
                                      class="shrink-0 text-xs text-secondary"
                                    >
                                      · base
                                    </span>
                                  {/if}
                                </div>
                                {#if stepTrace}
                                  <span class="ml-auto shrink-0">
                                    <StepTraceLink
                                      variant="named"
                                      traceID={stepTrace.traceID}
                                      spanID={stepTrace.spanID}
                                    />
                                  </span>
                                {/if}
                              </div>
                            {/each}
                          </div>
                        </div>
                      </div>
                    </td>
                  </tr>
                {/if}

                {#if compareErroredSteps.length > 0}
                  <tr
                    class="detail-property"
                    data-field="error_message"
                    data-field-kind="field"
                  >
                    <td class="detail-property__cell" colspan="1">
                      <div
                        class="detail-property__card"
                        role="group"
                        aria-label="error_message"
                      >
                        <div class="detail-property__header">
                          <div class="detail-property__heading">
                            <span class="detail-property__key">
                              error_message
                            </span>
                          </div>
                        </div>
                        <div class="detail-property__body">
                          <div class="compare-step-tinted-list">
                            {#each compareErroredSteps as errItem (errItem.id)}
                              <CompareStepTintedCard
                                runName={errItem.entry.group.name}
                                isBase={errItem.entry.group.isBase}
                                color={errItem.entry.group.color}
                                fieldName="error_message"
                                value={{
                                  kind: 'string',
                                  value: errItem.message,
                                }}
                                sourceKey={errItem.sourceKey}
                                path={`step-err-${errItem.entry.group.runID}-${errItem.entry.step.id}`}
                                tone="error"
                              />
                            {/each}
                          </div>
                        </div>
                      </div>
                    </td>
                  </tr>
                {/if}

                {#if compareInputField}
                  {@render compareAttributeCard(compareInputField)}
                {/if}

                {#if compareOutputField}
                  {@render compareAttributeCard(compareOutputField)}
                {/if}

                {#if compareSharedStatus}
                  <DetailProperty
                    fieldName="status"
                    fieldType="string"
                    fieldValue={compareSharedStatus}
                    showType={false}
                    sourceKey={`compare-status:${activeIndex}:${compareSharedStatus}`}
                  />
                {:else if compareStatusEntries.length > 0}
                  <tr
                    class="detail-property"
                    data-field="status"
                    data-field-kind="field"
                  >
                    <td class="detail-property__cell" colspan="1">
                      <div
                        class="detail-property__card item-state"
                        role="group"
                        aria-label="status"
                      >
                        <div class="detail-property__header">
                          <div class="detail-property__heading">
                            <span class="detail-property__key">status</span>
                          </div>
                        </div>
                        <div class="detail-property__body">
                          <div class="dot-metric-list">
                            {#each compareStatusEntries as stItem (stItem.id)}
                              <div
                                class="dot-metric-row"
                                use:floatingTooltip={stItem.entry.group.isBase
                                  ? `${stItem.entry.group.name} · base`
                                  : stItem.entry.group.name}
                              >
                                <div class="dot-metric-row__left">
                                  <span
                                    class="eval-dot dot-metric-row__dot shrink-0"
                                    style:background-color={stItem.entry.group
                                      .color}
                                    aria-hidden="true"
                                  ></span>
                                  <span class="sr-only">
                                    {stItem.entry.group.name}{stItem.entry.group
                                      .isBase
                                      ? ' (base)'
                                      : ''}:{' '}
                                  </span>
                                  <span
                                    class="min-w-0 text-sm text-base-content"
                                  >
                                    {stItem.label}
                                  </span>
                                  {#if stItem.entry.group.isBase}
                                    <span
                                      class="shrink-0 text-xs text-secondary"
                                    >
                                      · base
                                    </span>
                                  {/if}
                                </div>
                              </div>
                            {/each}
                          </div>
                        </div>
                      </div>
                    </td>
                  </tr>
                {/if}

                {#if compareDurationRows.length > 0}
                  {@render compareMetricCard('duration', compareDurationRows)}
                {/if}

                {#if compareTokenRows.length > 0}
                  {@render compareMetricCard('tokens', compareTokenRows)}
                {/if}

                {#if compareCostRows.length > 0}
                  {@render compareMetricCard('cost', compareCostRows)}
                {/if}

                {#if compareExtrasField}
                  {@render compareAttributeCard(compareExtrasField)}
                {/if}
              </tbody>
            </table>
          </div>
        {:else if activeGroup && activeStep && activeIndex !== null}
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
                  fieldType=""
                  fieldValue={activeName}
                  showType={false}
                  sourceKey={stepSourceKey}
                >
                  {#snippet value()}
                    <span
                      class="flex w-full min-w-0 flex-wrap items-center justify-between gap-x-3 gap-y-1"
                    >
                      <span class="inline-flex min-w-0 items-center gap-1.5">
                        <EvalStepIcon
                          kind={activeStep.kind}
                          hasError={activeStepFailed}
                          color={activeGroup.color}
                        />
                        <span class="min-w-0">{activeName}</span>
                      </span>
                      {#if stepTraceRef}
                        <span class="ml-auto shrink-0">
                          <StepTraceLink
                            variant="named"
                            traceID={stepTraceRef.traceID}
                            spanID={stepTraceRef.spanID}
                          />
                        </span>
                      {/if}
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

  .detail-property {
    scroll-margin-block: 3rem 0.5rem;
  }

  .detail-property__cell {
    @apply p-0 pb-1 align-top text-sm;
    max-width: 0;
  }

  .detail-property__card {
    --json-editor-background: transparent;
    @apply relative min-w-0 rounded-xl py-2;
    padding-inline: var(--pane-inline-inset);
  }

  .detail-property__header {
    @apply flex min-h-5 min-w-0 items-center gap-2;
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
    align-self: flex-start;
    margin-top: calc((1lh - 0.5rem) / 2);
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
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

  .compare-step-tinted-list {
    @apply mt-1 flex flex-col gap-1.5;
  }
</style>
