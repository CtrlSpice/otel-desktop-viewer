<script module lang="ts">
  import type { EvalStep } from '@/types/eval-types'

  export type EvalStepsBubbleGroup = {
    readonly runID: string
    readonly caseID: string
    readonly compareCaseID?: string
    readonly resultID?: string | null
    readonly groupKey: string
    readonly name: string
    readonly trialLabel?: string | null
    readonly modelLabel: string | null
    readonly runModel?: string | null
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
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import JsonEditor from '@/components/shared/Code/JsonEditor.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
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
  import { MODEL_WRAPPER_TOKENS, tokenizeModelIdentifier } from '../eval-format'
  import {
    atomicTraceRef,
    isEvalStepFailed,
    isModelStepKind,
    isToolStepKind,
    stepDisplayName,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalTraceRef,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import { floatingTooltip } from '../floating-tooltip'
  import CompareStepTintedCard from './CompareStepTintedCard.svelte'
  import EvalInlineDiff from './EvalInlineDiff.svelte'
  import EvalStepChart from './EvalStepChart.svelte'
  import {
    pairCompareStepItems,
    type DiffMode,
    type EvalCompareStepPairing,
  } from './eval-diff'
  import {
    areAttributeValuesEqual,
    formatSingleCost,
    formatTokenBreakdown,
    isPresentAttributeValue,
    splitTokenBreakdown,
    type TokenBreakdownParts,
  } from './eval-details'
  import {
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

  type CompareStepFieldKey = 'error_message' | 'input' | 'output' | 'extras'

  type CompareStepAttributeItem = {
    readonly id: string
    readonly runID: string
    readonly isBase: boolean
    readonly trialLabel: string | null
    readonly entry: CompareRunStepEntry
    readonly value: AttributeValue
    readonly sourceKey: string
  }

  type CompareStepAttributeField = {
    readonly key: 'input' | 'output' | 'extras'
    readonly items: readonly CompareStepAttributeItem[]
    readonly sharedValue: AttributeValue | null
    readonly sharedSourceKey?: string
    readonly pairing: EvalCompareStepPairing<CompareStepAttributeItem> | null
  }

  type CompareStepMetricRow = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly text: string
    readonly tokenParts?: TokenBreakdownParts | null
    readonly delta: EvalDeltaBadge | null
  }

  type CompareStepActionCell = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly name: string
    readonly kind: string | null
    readonly traceRef: EvalTraceRef | null
  }

  type CompareStepRunCard<T> = {
    readonly runID: string
    readonly runName: string
    readonly color: string
    readonly isBase: boolean
    readonly side: 'base' | 'target' | undefined
    readonly hasMultipleAttempts: boolean
    readonly items: readonly T[]
  }

  type CompareStepTraceItem = {
    readonly id: string
    readonly entry: CompareRunStepEntry
    readonly ref: EvalTraceRef
  }

  type Props = {
    groups: readonly EvalStepsBubbleGroup[]
    resetKey?: unknown
    scrollResetNonce?: number
    textDiffMode?: DiffMode
    jumpRequest?: EvalStepJumpRequest | null
    focusedStep?: EvalFocusedStep | null
    matchedStepIDs?: ReadonlySet<string> | null
    hydratedStepPayloads?: ReadonlyMap<string, EvalStepDetail>
    onRequestStepDetail?: (runID: string, stepID: string) => void
    onJumpApplied?: (jump: EvalStepJumpRequest) => void
    onUserSelectStep?: (step: EvalUserSelectedStep) => void
    onDisplayedStepChange?: (step: EvalUserSelectedStep | null) => void
    onHasComparableFieldsChange?: (hasComparable: boolean) => void
  }

  let {
    groups,
    resetKey = null,
    scrollResetNonce = 0,
    textDiffMode = 'read',
    jumpRequest = null,
    focusedStep = null,
    matchedStepIDs = null,
    hydratedStepPayloads,
    onRequestStepDetail,
    onJumpApplied,
    onUserSelectStep,
    onDisplayedStepChange,
    onHasComparableFieldsChange,
  }: Props = $props()

  let bodyEl = $state<HTMLDivElement | null>(null)
  let scrollEl = $state<HTMLDivElement | null>(null)
  let userMetric = $state<EvalStepChartMetric>('tokens')
  let selectedGroupKey = $state<string | null>(null)
  let selectedLocalIndex = $state<number | null>(null)
  let pendingJump = $state.raw<EvalStepJumpRequest | null>(null)
  let pendingFocus = $state.raw<EvalFocusedStep | null>(null)
  let lastResetKey = $state<unknown>(undefined)
  let lastScrollResetNonce = 0
  let lastSeenJumpNonce = 0
  let lastSeenFocusNonce = 0
  let userSelectedStep = false
  const requestedStepByKey = new Map<string, EvalStep>()

  function stepPayloadKey(runID: string, stepID: string): string {
    return `${encodeURIComponent(runID)}:${encodeURIComponent(stepID)}`
  }

  function resolveStep(group: EvalStepsBubbleGroup, step: EvalStep): EvalStep {
    const detail = hydratedStepPayloads?.get(
      stepPayloadKey(group.runID, step.id)
    )
    if (!detail) return step
    return {
      ...detail.step,
      errorPatternKey: detail.step.errorPatternKey ?? step.errorPatternKey,
    }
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

  let distinctRunCount = $derived(
    new Set(resolvedGroups.map(g => g.runID)).size
  )
  let isCompareMode = $derived(resolvedGroups.length > 1)
  let isSingleRunRepeats = $derived(
    resolvedGroups.length > 1 && distinctRunCount === 1
  )
  let isCrossRunCompare = $derived(distinctRunCount > 1)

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

    if (resetKey !== lastResetKey) {
      lastResetKey = resetKey
      pendingJump = null
      pendingFocus = focusedStep ?? null
      if (focusedStep) {
        lastSeenFocusNonce = focusedStep.nonce
      }
      userMetric = 'tokens'
      userSelectedStep = false
      requestedStepByKey.clear()
      untrack(() => {
        if (scrollEl) scrollEl.scrollTop = 0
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
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = targetIdx
      resetStepScroll()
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
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = targetIdx
      resetStepScroll()
    })
  })

  $effect(() => {
    if (scrollResetNonce !== lastScrollResetNonce) {
      lastScrollResetNonce = scrollResetNonce
      resetStepScroll()
    }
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

  function findBaseStepFor(
    targetEntry: CompareRunStepEntry
  ): CompareRunStepEntry | null {
    const trial = targetEntry.group.trialLabel?.trim() || null
    if (trial) {
      const matched = presentRunSteps.find(
        entry =>
          entry.group.isBase &&
          (entry.group.trialLabel?.trim() || null) === trial
      )
      if (matched) return matched
    }
    return baseStepEntry
  }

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

  let chartModel = $derived(buildEvalStepChartModel(resolvedGroups, userMetric))

  let activeGroupFailedIndices = $derived.by((): number[] => {
    if (!activeGroup) return []
    const out: number[] = []
    for (let i = 0; i < activeGroup.steps.length; i++) {
      const step = activeGroup.steps[i]!
      if (!isEvalStepFailed(step)) continue
      if (matchedStepIDs !== null && !matchedStepIDs.has(step.id)) continue
      out.push(i)
    }
    return out
  })

  let compareFailedSlotIndices = $derived.by((): number[] => {
    if (!isCompareMode) return []
    const out: number[] = []
    for (let i = 0; i < maxLoadedCompareSteps; i++) {
      if (
        resolvedGroups.some(g => {
          const step = g.steps[i]
          if (!step || !isEvalStepFailed(step)) return false
          return matchedStepIDs !== null ? matchedStepIDs.has(step.id) : true
        })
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

  function resetStepScroll() {
    if (scrollEl) scrollEl.scrollTop = 0
    void tick().then(() => {
      if (scrollEl) scrollEl.scrollTop = 0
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
      userSelectedStep = true
      selectedGroupKey = group.groupKey
      selectedLocalIndex = clampedIndex
      notifyUserSelectStep(notifyGroup, clampedIndex)
      resetStepScroll()
      return
    }
    if (group.steps.length === 0) return
    const clampedIndex = Math.max(
      0,
      Math.min(group.steps.length - 1, stepIndex)
    )
    userSelectedStep = true
    selectedGroupKey = group.groupKey
    selectedLocalIndex = clampedIndex
    notifyUserSelectStep(group, clampedIndex)
    resetStepScroll()
  }

  function stripProviderPrefix(value: string): string {
    const trimmed = value.trim()
    const slash = trimmed.indexOf('/')
    return slash > 0 && slash < trimmed.length - 1
      ? trimmed.slice(slash + 1).trim()
      : trimmed
  }

  function conciseStepActionName(
    step: EvalStep,
    group: EvalStepsBubbleGroup
  ): string {
    if (!isModelStepKind(step.kind)) return stepDisplayName(step)
    const rawName = step.name?.trim() ?? ''
    if (!rawName || rawName.toLowerCase() === 'model') return 'model'

    const rawLower = rawName.toLowerCase()
    const rawStrippedLower = stripProviderPrefix(rawName).toLowerCase()

    for (const candidate of [group.runModel, group.modelLabel]) {
      const cand = candidate?.trim() ?? ''
      if (!cand) continue
      const candLower = cand.toLowerCase()
      const candStrippedLower = stripProviderPrefix(cand).toLowerCase()
      if (
        rawLower === candLower ||
        rawStrippedLower === candLower ||
        rawLower === candStrippedLower ||
        rawStrippedLower === candStrippedLower
      ) {
        return 'model'
      }
    }

    const stepTokens = tokenizeModelIdentifier(rawStrippedLower)
    const nonWrapperTokens = stepTokens.filter(
      token => !MODEL_WRAPPER_TOKENS.has(token)
    )
    const coreTokens =
      nonWrapperTokens.length > 0 ? nonWrapperTokens : stepTokens
    const groupNameTokens = new Set(tokenizeModelIdentifier(group.name))
    if (
      coreTokens.length > 0 &&
      coreTokens.every(token => groupNameTokens.has(token))
    ) {
      return 'model'
    }

    return stepDisplayName(step)
  }

  function joinStepQualifiers(
    position: string | undefined,
    kind: string | null | undefined
  ): string | undefined {
    const parts: string[] = []
    if (position) parts.push(position)
    if (kind) parts.push(kind)
    return parts.length > 0 ? parts.join(' · ') : undefined
  }

  function groupCompareItemsByRun<
    T extends { readonly entry: CompareRunStepEntry },
  >(items: readonly T[]): CompareStepRunCard<T>[] {
    if (items.length === 0) return []
    const orderedRunIDs: string[] = []
    const metaByRunID = new Map<
      string,
      {
        readonly runName: string
        readonly color: string
        readonly isBase: boolean
        readonly groupCount: number
      }
    >()
    const passGroups = (wantBase: boolean) => {
      for (const group of resolvedGroups) {
        if (group.isBase !== wantBase) continue
        const existing = metaByRunID.get(group.runID)
        if (existing) {
          metaByRunID.set(group.runID, {
            ...existing,
            groupCount: existing.groupCount + 1,
          })
          continue
        }
        orderedRunIDs.push(group.runID)
        metaByRunID.set(group.runID, {
          runName: group.name,
          color: group.color,
          isBase: group.isBase,
          groupCount: 1,
        })
      }
    }
    passGroups(true)
    passGroups(false)

    const itemsByRunID = new Map<string, T[]>()
    for (const item of items) {
      const runID = item.entry.group.runID
      const list = itemsByRunID.get(runID)
      if (list) {
        list.push(item)
      } else {
        itemsByRunID.set(runID, [item])
      }
    }

    const cards: CompareStepRunCard<T>[] = []
    for (const runID of orderedRunIDs) {
      const runItems = itemsByRunID.get(runID)
      if (!runItems || runItems.length === 0) continue
      const meta = metaByRunID.get(runID)!
      const hasMultipleAttempts =
        meta.groupCount > 1 ||
        runItems.some(it => Boolean(it.entry.group.trialLabel?.trim()))
      cards.push({
        runID,
        runName: meta.runName,
        color: meta.color,
        isBase: meta.isBase,
        side:
          distinctRunCount === 2
            ? meta.isBase
              ? 'base'
              : 'target'
            : undefined,
        hasMultipleAttempts,
        items: runItems,
      })
    }
    return cards
  }

  let totalStepSlots = $derived.by((): number => {
    if (isCompareMode) {
      return Math.max(maxCompareSteps, maxLoadedCompareSteps)
    }
    if (!activeGroup) return 0
    const activeDisplayCount = Math.max(
      activeGroup.stepCount,
      activeGroup.steps.length
    )
    return Math.max(
      activeDisplayCount - (activeGroup.stepOffset ?? 0),
      activeGroup.steps.length
    )
  })

  let stepPositionText = $derived(
    activeIndex !== null && totalStepSlots > 0
      ? `${activeIndex + 1} / ${totalStepSlots}`
      : undefined
  )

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

  let hasHeaderAction = $derived(activeFailedIndices.length > 0)
  let hasTopRightControls = $derived(hasHeaderAction)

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
        runID: entry.group.runID,
        isBase: entry.group.isBase,
        trialLabel: entry.group.trialLabel ?? null,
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
      pairing: isShared ? null : pairCompareStepItems(items, field),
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

  function toCompareStepActionCell(
    entry: CompareRunStepEntry
  ): CompareStepActionCell {
    return {
      id: `${entry.group.groupKey}:${entry.step.id}:action`,
      entry,
      name: conciseStepActionName(entry.step, entry.group),
      kind: entry.step.kind?.trim() || null,
      traceRef: atomicTraceRef(entry.step),
    }
  }

  let compareSharedStep = $derived.by((): CompareSharedStepInfo | null => {
    if (!isCompareMode || presentRunSteps.length === 0) {
      return null
    }
    if (presentRunSteps.some(e => e.stepFailed)) return null
    if (
      compareTraceItems.length > 0 &&
      (compareTraceItems.length !== presentRunSteps.length ||
        compareSharedTrace === null)
    ) {
      return null
    }
    const first = presentRunSteps[0]!
    const firstName = conciseStepActionName(first.step, first.group)
    const firstKind = first.step.kind?.trim() || null
    for (const entry of presentRunSteps) {
      if (conciseStepActionName(entry.step, entry.group) !== firstName) {
        return null
      }
      if ((entry.step.kind?.trim() || null) !== firstKind) return null
    }
    return {
      name: firstName,
      kind: firstKind,
      sourceKey: `compare-step:${first.stepIndex}:${firstName}`,
    }
  })

  let compareStepActionCells = $derived(
    isCompareMode && compareSharedStep === null && presentRunSteps.length > 0
      ? presentRunSteps.map(toCompareStepActionCell)
      : []
  )

  let compareStepActionCards = $derived(
    isCrossRunCompare && compareStepActionCells.length > 0
      ? groupCompareItemsByRun(compareStepActionCells)
      : []
  )

  let compareErroredSteps = $derived.by((): CompareStepAttributeItem[] => {
    if (!isCompareMode) return []
    const out: CompareStepAttributeItem[] = []
    for (const entry of presentRunSteps) {
      const msg = entry.step.errorMessage?.trim()
      if (!msg) continue
      out.push({
        id: `${entry.group.groupKey}:${entry.step.id}:err`,
        runID: entry.group.runID,
        isBase: entry.group.isBase,
        trialLabel: entry.group.trialLabel ?? null,
        entry,
        value: { kind: 'string', value: msg },
        sourceKey: `${entry.group.groupKey}:${entry.step.id}:error:${msg}`,
      })
    }
    return out
  })

  let compareErrorPairing = $derived(
    isCrossRunCompare && compareErroredSteps.length > 0
      ? pairCompareStepItems(compareErroredSteps, 'error_message')
      : null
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

  function pairingHasStepDiffs(
    pairing: EvalCompareStepPairing<CompareStepAttributeItem> | null
  ): boolean {
    return Boolean(pairing && pairing.canDiff && pairing.hasDiffs)
  }

  let hasComparableStepFields = $derived(
    isCrossRunCompare &&
      (pairingHasStepDiffs(compareErrorPairing) ||
        pairingHasStepDiffs(compareInputField?.pairing ?? null) ||
        pairingHasStepDiffs(compareOutputField?.pairing ?? null) ||
        pairingHasStepDiffs(compareExtrasField?.pairing ?? null))
  )

  $effect(() => {
    const cb = onHasComparableFieldsChange
    const hasComparable = hasComparableStepFields
    if (!cb) return
    untrack(() => cb(hasComparable))
    return () => {
      untrack(() => cb(false))
    }
  })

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
      const matchingBase = isCrossRunCompare ? findBaseStepFor(entry) : null
      const delta =
        isCrossRunCompare && !entry.group.isBase && matchingBase !== null
          ? formatDurationDelta(matchingBase.step.duration, entry.step.duration)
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
    const out: CompareStepMetricRow[] = []
    for (const entry of presentRunSteps) {
      const tokenParts = splitTokenBreakdown(
        entry.step.totalTokens,
        entry.step.inputTokens,
        entry.step.outputTokens,
        entry.step.cacheTokens,
        entry.step.reasoningTokens
      )
      if (!tokenParts) continue
      const text = tokenParts.detailText
        ? `${tokenParts.primaryText} ${tokenParts.detailText}`
        : tokenParts.primaryText
      const matchingBase = isCrossRunCompare ? findBaseStepFor(entry) : null
      const baseTotal = matchingBase
        ? effectiveStepTotalTokens(matchingBase.step)
        : null
      const delta =
        isCrossRunCompare && !entry.group.isBase && matchingBase !== null
          ? formatTokenDelta(baseTotal, effectiveStepTotalTokens(entry.step))
          : null
      out.push({
        id: `${entry.group.groupKey}:tokens`,
        entry,
        text,
        tokenParts,
        delta,
      })
    }
    return out
  })

  let compareCostRows = $derived.by((): CompareStepMetricRow[] => {
    if (!isCompareMode) return []
    const out: CompareStepMetricRow[] = []
    for (const entry of presentRunSteps) {
      const currency = entry.step.costCurrency ?? entry.group.currency ?? null
      const text = formatSingleCost(entry.step.cost, currency)
      if (!text) continue
      const matchingBase = isCrossRunCompare ? findBaseStepFor(entry) : null
      const baseCurr = matchingBase
        ? (matchingBase.step.costCurrency ??
          matchingBase.group.currency ??
          null)
        : null
      const delta =
        isCrossRunCompare && !entry.group.isBase && matchingBase !== null
          ? formatCostDelta(
              matchingBase.step.cost,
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

  function sharedSingleRunMetricText(
    rows: readonly CompareStepMetricRow[],
    totalGroups: number,
    singleRunRepeats: boolean
  ): string | null {
    if (!singleRunRepeats || rows.length === 0 || rows.length !== totalGroups) {
      return null
    }
    const first = rows[0]!.text
    return rows.every(row => row.text === first) ? first : null
  }

  let sharedRepeatDurationText = $derived(
    sharedSingleRunMetricText(
      compareDurationRows,
      resolvedGroups.length,
      isSingleRunRepeats
    )
  )

  let sharedRepeatTokensText = $derived(
    sharedSingleRunMetricText(
      compareTokenRows,
      resolvedGroups.length,
      isSingleRunRepeats
    )
  )

  let sharedRepeatCostText = $derived(
    sharedSingleRunMetricText(
      compareCostRows,
      resolvedGroups.length,
      isSingleRunRepeats
    )
  )

  let compareDurationCards = $derived(
    isCrossRunCompare && compareDurationRows.length > 0
      ? groupCompareItemsByRun(compareDurationRows)
      : []
  )

  let compareTokenCards = $derived(
    isCrossRunCompare && compareTokenRows.length > 0
      ? groupCompareItemsByRun(compareTokenRows)
      : []
  )

  let compareCostCards = $derived(
    isCrossRunCompare && compareCostRows.length > 0
      ? groupCompareItemsByRun(compareCostRows)
      : []
  )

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
      compareTraceItems.length !== presentRunSteps.length
    ) {
      return null
    }
    const first = compareTraceItems[0]!.ref
    return compareTraceItems.every(
      item =>
        item.ref.traceId === first.traceId && item.ref.spanId === first.spanId
    )
      ? first
      : null
  })
</script>

{#snippet topRightControls()}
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
{/snippet}

{#snippet stepTintedCard(
  fieldKey: CompareStepFieldKey,
  item: CompareStepAttributeItem,
  side: 'base' | 'target' | undefined,
  suppressTrialLabel: boolean
)}
  {@const isError = fieldKey === 'error_message'}
  {@const isOutput = fieldKey === 'output'}
  {@const isTool = isOutput && isToolStepKind(item.entry.step.kind)}
  <CompareStepTintedCard
    runName={item.entry.group.name}
    trialLabel={suppressTrialLabel ? null : item.entry.group.trialLabel}
    isBase={item.entry.group.isBase}
    {side}
    color={item.entry.group.color}
    fieldName={fieldKey}
    value={item.value}
    preformatted={!isError && isOutput && isTool}
    markdown={!isError && isOutput && !isTool}
    sourceKey={item.sourceKey}
    path={`step-${fieldKey}-${item.entry.group.groupKey}-${item.entry.step.id}`}
    tone={isError ? 'error' : undefined}
  />
{/snippet}

{#snippet comparePairedFieldSection(
  fieldKey: CompareStepFieldKey,
  pairing: EvalCompareStepPairing<CompareStepAttributeItem>
)}
  {@const alignTwoColumns = isCrossRunCompare}
  <tr class="detail-property" data-field={fieldKey} data-field-kind="field">
    <td class="detail-property__cell" colspan="1">
      <div class="detail-property__card" role="group" aria-label={fieldKey}>
        <div class="detail-property__header">
          <div class="detail-property__heading">
            <span class="detail-property__key">{fieldKey}</span>
          </div>
        </div>
        <div class="detail-property__body">
          {#if textDiffMode !== 'read' && pairing.canDiff}
            <div class="compare-step-diff-list">
              {#each pairing.entries as row (row.id)}
                {#if row.kind === 'pair'}
                  {@const mono =
                    fieldKey === 'extras' ||
                    row.diff.isStructured ||
                    (fieldKey === 'output' &&
                      (isToolStepKind(row.baseItem.entry.step.kind) ||
                        isToolStepKind(row.targetItem.entry.step.kind)))}
                  {#snippet pairReadCards()}
                    <div class="compare-read-pair">
                      {@render stepTintedCard(
                        fieldKey,
                        row.baseItem,
                        'base',
                        false
                      )}
                      {@render stepTintedCard(
                        fieldKey,
                        row.targetItem,
                        'target',
                        false
                      )}
                    </div>
                  {/snippet}
                  <div class="compare-step-attempt">
                    {#if row.attemptLabel && textDiffMode === 'unified'}
                      <div
                        class="compare-attempt-heading text-xs text-subtle tabular-nums"
                      >
                        {row.attemptLabel}
                      </div>
                    {/if}
                    <EvalInlineDiff
                      mode={textDiffMode}
                      diff={row.diff}
                      baseRun={{
                        name: row.baseItem.entry.group.name,
                        isBase: true,
                        color: row.baseItem.entry.group.color,
                        trialLabel: row.attemptLabel,
                      }}
                      targetRun={{
                        name: row.targetItem.entry.group.name,
                        isBase: false,
                        color: row.targetItem.entry.group.color,
                        trialLabel: row.attemptLabel,
                      }}
                      {mono}
                      showSplitTrialLabel={true}
                      baseCopyText={attributeValueCopy(row.baseItem.value)}
                      targetCopyText={attributeValueCopy(row.targetItem.value)}
                      copyFieldLabel={fieldKey}
                      diffRegionPrefix="step"
                      identicalMessage={row.attemptLabel
                        ? `${row.attemptLabel} · Identical to base`
                        : 'Identical to base'}
                      tooLargeMessage={`Diff skipped: ${fieldKey} too large`}
                      readContent={pairReadCards}
                    />
                  </div>
                {:else}
                  <div class="compare-step-attempt">
                    <div class:compare-read-pair={alignTwoColumns}>
                      {@render stepTintedCard(
                        fieldKey,
                        row.item,
                        alignTwoColumns ? row.side : undefined,
                        false
                      )}
                    </div>
                  </div>
                {/if}
              {/each}
            </div>
          {:else if pairing.hasAttempts}
            <div
              class="compare-step-tinted-list compare-step-tinted-list--attempts"
            >
              {#each pairing.entries as row (row.id)}
                <div
                  class:compare-read-pair={row.kind === 'pair' ||
                    alignTwoColumns}
                >
                  {#if row.kind === 'pair'}
                    {@render stepTintedCard(
                      fieldKey,
                      row.baseItem,
                      'base',
                      false
                    )}
                    {@render stepTintedCard(
                      fieldKey,
                      row.targetItem,
                      'target',
                      false
                    )}
                  {:else}
                    {@render stepTintedCard(
                      fieldKey,
                      row.item,
                      alignTwoColumns ? row.side : undefined,
                      false
                    )}
                  {/if}
                </div>
              {/each}
            </div>
          {:else}
            <div class="compare-step-tinted-list">
              {#each pairing.entries as row (row.id)}
                <div
                  class:compare-read-pair={row.kind === 'pair' ||
                    alignTwoColumns}
                >
                  {#if row.kind === 'pair'}
                    {@render stepTintedCard(
                      fieldKey,
                      row.baseItem,
                      'base',
                      false
                    )}
                    {@render stepTintedCard(
                      fieldKey,
                      row.targetItem,
                      'target',
                      false
                    )}
                  {:else}
                    {@render stepTintedCard(
                      fieldKey,
                      row.item,
                      alignTwoColumns ? row.side : undefined,
                      false
                    )}
                  {/if}
                </div>
              {/each}
            </div>
          {/if}
        </div>
      </div>
    </td>
  </tr>
{/snippet}

{#snippet singleRunRepeatFieldRow(
  entry: CompareRunStepEntry,
  content: import('svelte').Snippet,
  actions?: import('svelte').Snippet
)}
  <div class="eval-trial-row item-state">
    <div class="eval-trial-row__gutter">
      <span
        class="inline-flex items-center gap-1.5 text-xs text-subtle tabular-nums"
        style:min-height="1.375rem"
      >
        <span
          class="eval-dot shrink-0"
          style:background-color={entry.group.color}
          aria-hidden="true"
        ></span>
        <span>{entry.group.trialLabel ?? ''}</span>
      </span>
    </div>
    <div class="eval-trial-row__value min-w-0">
      {@render content()}
    </div>
    <div class="eval-trial-row__actions">
      {#if actions}{@render actions()}{/if}
    </div>
  </div>
{/snippet}

{#snippet singleRunRepeatAttributeCard(field: CompareStepAttributeField)}
  {#if field.sharedValue}
    {@const isOutput = field.key === 'output'}
    {@const sharedAllTool =
      isOutput &&
      field.items.length > 0 &&
      field.items.every(item => isToolStepKind(item.entry.step.kind))}
    {@const sharedAnyTool =
      isOutput &&
      field.items.some(item => isToolStepKind(item.entry.step.kind))}
    <DetailProperty
      fieldName={field.key}
      fieldType={field.sharedValue.kind}
      typedValue={field.sharedValue}
      jsonText={structuredValueText(field.sharedValue)}
      showType={field.key !== 'input' && field.key !== 'output'}
      preformatted={sharedAllTool}
      markdown={isOutput && !sharedAnyTool}
      clampValue={false}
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
            <div class="eval-trial-list">
              {#each field.items as item (item.id)}
                {@const isOutput = field.key === 'output'}
                {@const isTool =
                  isOutput && isToolStepKind(item.entry.step.kind)}
                {@const structuredText = structuredValueText(item.value)}
                {#snippet attrContent()}
                  {#if structuredText !== undefined}
                    <JsonEditor
                      text={structuredText}
                      label={`JSON value of ${field.key}`}
                      defaultOpenDepth={1}
                    />
                  {:else}
                    <AttributeValueView
                      value={item.value}
                      path={`step-${field.key}-${item.entry.group.groupKey}-${item.entry.step.id}`}
                      preformatted={isOutput && isTool}
                      markdown={isOutput && !isTool}
                    />
                  {/if}
                {/snippet}
                {#snippet attrActions()}
                  <ValueCopyButton
                    label={`${item.entry.group.trialLabel ?? 'Attempt'} ${field.key}`}
                    tooltip={`Copy ${field.key}`}
                    loadText={async () => attributeValueCopy(item.value)}
                    sourceKey={item.sourceKey}
                    contextual
                  />
                {/snippet}
                {@render singleRunRepeatFieldRow(
                  item.entry,
                  attrContent,
                  attrActions
                )}
              {/each}
            </div>
          </div>
        </div>
      </td>
    </tr>
  {/if}
{/snippet}

{#snippet metricValueContent(row: CompareStepMetricRow)}
  {#if row.tokenParts}
    <span class="text-base-content">
      {row.tokenParts.primaryText}
    </span>{#if row.tokenParts.detailText}<span class="text-subtle">
        {' '}{row.tokenParts.detailText}
      </span>{/if}
  {:else}
    <span class="text-base-content">{row.text}</span>
  {/if}
{/snippet}

{#snippet stepActionCellContent(
  cell: CompareStepActionCell,
  showKind: boolean,
  traceVariant: 'icon' | 'named'
)}
  <span class="inline-flex min-w-0 max-w-full items-center gap-1.5 text-sm">
    <EvalStepIcon
      kind={cell.entry.step.kind}
      hasError={cell.entry.stepFailed}
      color={cell.entry.group.color}
      tintOnError={true}
    />
    <span class="min-w-0 truncate" class:text-error={cell.entry.stepFailed}>
      {cell.name}
    </span>
    {#if showKind && cell.kind && cell.kind !== cell.name}
      <span class="shrink-0 text-xs text-subtle">· {cell.kind}</span>
    {/if}
    {#if cell.traceRef}
      <span class="shrink-0">
        <StepTraceLink
          variant={traceVariant}
          traceId={cell.traceRef.traceId}
          spanId={cell.traceRef.spanId}
        />
      </span>
    {/if}
  </span>
{/snippet}

{#snippet compareRunCardHeader(runName: string, color: string, isBase: boolean)}
  <div class="compare-step-metric-card__head">
    <div
      class="compare-step-metric-card__lead"
      use:floatingTooltip={isBase ? `${runName} · base` : runName}
    >
      <span
        class="eval-dot shrink-0"
        style:background-color={color}
        aria-hidden="true"
      ></span>
      <span class="min-w-0 truncate text-sm text-base-content">
        {runName}
      </span>
      {#if isBase}
        <span class="shrink-0 text-xs text-secondary">· base</span>
      {/if}
    </div>
  </div>
{/snippet}

{#snippet compareMetricRunCards(
  cards: readonly CompareStepRunCard<CompareStepMetricRow>[]
)}
  <div
    class="compare-step-tinted-list"
    class:compare-read-pair={distinctRunCount === 2}
  >
    {#each cards as card (card.runID)}
      <div
        class="compare-step-metric-card"
        data-compare-side={card.side}
        style:--run-color={card.color}
      >
        {@render compareRunCardHeader(card.runName, card.color, card.isBase)}
        {#if !card.hasMultipleAttempts && card.items.length === 1}
          {@const item = card.items[0]!}
          <div class="compare-step-metric-card__single tabular-nums text-sm">
            <span class="sr-only">
              {card.runName}{card.isBase ? ' (base)' : ''}:{' '}
            </span>
            <span class="compare-step-metric-card__val-group">
              {@render metricValueContent(item)}
              {#if !card.isBase && item.delta}
                <span class="delta-badge delta-badge--{item.delta.tone}">
                  {item.delta.text}
                </span>
              {/if}
            </span>
          </div>
        {:else}
          <div class="compare-step-metric-card__rows">
            {#each card.items as item (item.id)}
              <div class="compare-step-metric-card__row">
                <span class="text-xs text-subtle tabular-nums shrink-0">
                  {item.entry.group.trialLabel ?? ''}
                </span>
                <span class="sr-only">
                  {card.runName}{card.isBase ? ' (base)' : ''}:{' '}
                </span>
                <span
                  class="compare-step-metric-card__val-group compare-step-metric-card__val-group--right tabular-nums text-sm"
                >
                  <span>{@render metricValueContent(item)}</span>
                  {#if !card.isBase && item.delta}
                    <span class="delta-badge delta-badge--{item.delta.tone}">
                      {item.delta.text}
                    </span>
                  {/if}
                </span>
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </div>
{/snippet}

{#snippet compareStepActionRunCards(
  cards: readonly CompareStepRunCard<CompareStepActionCell>[]
)}
  <div
    class="compare-step-tinted-list"
    class:compare-read-pair={distinctRunCount === 2}
  >
    {#each cards as card (card.runID)}
      <div
        class="compare-step-metric-card"
        data-compare-side={card.side}
        style:--run-color={card.color}
      >
        {@render compareRunCardHeader(card.runName, card.color, card.isBase)}
        {#if !card.hasMultipleAttempts && card.items.length === 1}
          {@const item = card.items[0]!}
          <div class="compare-step-metric-card__single">
            <span class="sr-only">
              {card.runName}{card.isBase ? ' (base)' : ''}:{' '}
            </span>
            {@render stepActionCellContent(item, true, 'named')}
          </div>
        {:else}
          <div class="compare-step-metric-card__rows">
            {#each card.items as item (item.id)}
              <div
                class="compare-step-metric-card__row compare-step-metric-card__row--step"
              >
                <span class="text-xs text-subtle tabular-nums shrink-0">
                  {item.entry.group.trialLabel ?? ''}
                </span>
                <span class="sr-only">
                  {card.runName}{card.isBase ? ' (base)' : ''}:{' '}
                </span>
                {@render stepActionCellContent(item, true, 'icon')}
              </div>
            {/each}
          </div>
        {/if}
      </div>
    {/each}
  </div>
{/snippet}

{#snippet singleRunRepeatMetricRows(rows: readonly CompareStepMetricRow[])}
  <div class="eval-single-metric-rows">
    {#each rows as row (row.id)}
      <div class="eval-single-metric-row">
        <span
          class="inline-flex shrink-0 items-center gap-1.5 text-xs text-subtle tabular-nums"
        >
          <span
            class="eval-dot shrink-0"
            style:background-color={row.entry.group.color}
            aria-hidden="true"
          ></span>
          <span>{row.entry.group.trialLabel ?? ''}</span>
        </span>
        <span class="text-right tabular-nums text-sm">
          {@render metricValueContent(row)}
        </span>
      </div>
    {/each}
  </div>
{/snippet}

{#snippet singleRunRepeatActionRows(cells: readonly CompareStepActionCell[])}
  <div class="eval-single-metric-rows">
    {#each cells as cell (cell.id)}
      <div class="eval-single-metric-row eval-single-metric-row--step">
        <span
          class="inline-flex shrink-0 items-center gap-1.5 text-xs text-subtle tabular-nums"
        >
          <span
            class="eval-dot shrink-0"
            style:background-color={cell.entry.group.color}
            aria-hidden="true"
          ></span>
          <span>{cell.entry.group.trialLabel ?? ''}</span>
        </span>
        {@render stepActionCellContent(cell, true, 'named')}
      </div>
    {/each}
  </div>
{/snippet}

{#snippet singleRunRepeatMetricCard(
  fieldName: 'duration' | 'tokens' | 'cost',
  sharedText: string | null,
  rows: readonly CompareStepMetricRow[]
)}
  {#if sharedText !== null}
    <DetailProperty
      {fieldName}
      fieldType=""
      fieldValue={sharedText}
      showType={false}
      clampValue={false}
      sourceKey={`shared:${fieldName}:${activeIndex ?? 0}:${sharedText}`}
    />
  {:else if rows.length > 0}
    <tr class="detail-property" data-field={fieldName} data-field-kind="field">
      <td class="detail-property__cell" colspan="1">
        <div class="detail-property__card" role="group" aria-label={fieldName}>
          <div class="detail-property__header">
            <div class="detail-property__heading">
              <span class="detail-property__key">{fieldName}</span>
            </div>
          </div>
          <div class="detail-property__body">
            {@render singleRunRepeatMetricRows(rows)}
          </div>
        </div>
      </td>
    </tr>
  {/if}
{/snippet}

{#snippet compareMetricCard(
  fieldName: 'duration' | 'tokens' | 'cost',
  cards: readonly CompareStepRunCard<CompareStepMetricRow>[]
)}
  <tr class="detail-property" data-field={fieldName} data-field-kind="field">
    <td class="detail-property__cell" colspan="1">
      <div class="detail-property__card" role="group" aria-label={fieldName}>
        <div class="detail-property__header">
          <div class="detail-property__heading">
            <span class="detail-property__key">{fieldName}</span>
          </div>
        </div>
        <div class="detail-property__body">
          {@render compareMetricRunCards(cards)}
        </div>
      </div>
    </td>
  </tr>
{/snippet}

{#snippet compareAttributeCard(field: CompareStepAttributeField)}
  {#if field.sharedValue}
    {@const isOutput = field.key === 'output'}
    {@const sharedAllTool =
      isOutput &&
      field.items.length > 0 &&
      field.items.every(item => isToolStepKind(item.entry.step.kind))}
    {@const sharedAnyTool =
      isOutput &&
      field.items.some(item => isToolStepKind(item.entry.step.kind))}
    <DetailProperty
      fieldName={field.key}
      fieldType={field.sharedValue.kind}
      typedValue={field.sharedValue}
      jsonText={structuredValueText(field.sharedValue)}
      showType={field.key !== 'input' && field.key !== 'output'}
      preformatted={sharedAllTool}
      markdown={isOutput && !sharedAnyTool}
      clampValue={false}
      sourceKey={field.sharedSourceKey}
    />
  {:else if field.pairing}
    {@render comparePairedFieldSection(field.key, field.pairing)}
  {/if}
{/snippet}

<div bind:this={bodyEl} class="eval-steps-body">
  <div class="eval-steps-bubble__scroll" bind:this={scrollEl}>
    {#if chartModel.hasChartContent}
      <EvalStepChart
        model={chartModel}
        groups={resolvedGroups}
        activeGroupKey={activeGroup?.groupKey ?? null}
        activeStepIndex={activeIndex}
        {matchedStepIDs}
        topRight={hasTopRightControls ? topRightControls : undefined}
        onChangeMetric={next => {
          userMetric = next
        }}
        onSelectStep={selectStepInGroup}
      />
    {:else if hasTopRightControls}
      <div class="eval-steps-bubble__error-bar">
        {@render topRightControls()}
      </div>
    {/if}

    {#if isSingleRunRepeats && activeIndex !== null && presentRunSteps.length > 0}
      <div class="step-fields-wrap">
        <table class="detail-fields w-full" aria-label="Selected step fields">
          <tbody>
            {#if compareSharedStep}
              <DetailProperty
                fieldName="step"
                qualifier={joinStepQualifiers(
                  stepPositionText,
                  compareSharedStep.kind &&
                    compareSharedStep.kind !== compareSharedStep.name
                    ? compareSharedStep.kind
                    : null
                )}
                fieldType=""
                fieldValue={compareSharedStep.name}
                showType={false}
                clampValue={false}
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
                          traceId={compareSharedTrace.traceId}
                          spanId={compareSharedTrace.spanId}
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
                    class="detail-property__card"
                    role="group"
                    aria-label="step"
                  >
                    <div class="detail-property__header">
                      <div class="detail-property__heading">
                        <span class="detail-property__key">
                          step{#if stepPositionText}<span class="text-subtle">
                              {' · '}
                            </span><span
                              class="detail-property__qualifier tabular-nums"
                            >
                              {stepPositionText}
                            </span>{/if}
                        </span>
                      </div>
                    </div>
                    <div class="detail-property__body">
                      {#if compareStepActionCells.length > 0}
                        {@render singleRunRepeatActionRows(
                          compareStepActionCells
                        )}
                      {/if}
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
                        <span class="detail-property__key">error_message</span>
                      </div>
                    </div>
                    <div class="detail-property__body">
                      <div class="eval-trial-list">
                        {#each compareErroredSteps as errItem (errItem.id)}
                          {@const msg = attributeValueCopy(errItem.value)}
                          {#snippet errContent()}
                            <div
                              class="min-w-0 text-sm text-error whitespace-pre-wrap"
                              style:overflow-wrap="anywhere"
                            >
                              {msg}
                            </div>
                          {/snippet}
                          {#snippet errActions()}
                            <ValueCopyButton
                              label={`${errItem.entry.group.trialLabel ?? 'Attempt'} error_message`}
                              tooltip="Copy error_message"
                              loadText={async () => msg}
                              sourceKey={errItem.sourceKey}
                              contextual
                            />
                          {/snippet}
                          {@render singleRunRepeatFieldRow(
                            errItem.entry,
                            errContent,
                            errActions
                          )}
                        {/each}
                      </div>
                    </div>
                  </div>
                </td>
              </tr>
            {/if}

            {#if compareInputField}
              {@render singleRunRepeatAttributeCard(compareInputField)}
            {/if}

            {#if compareOutputField}
              {@render singleRunRepeatAttributeCard(compareOutputField)}
            {/if}

            {#if compareSharedStatus}
              <DetailProperty
                fieldName="status"
                fieldType="string"
                fieldValue={compareSharedStatus}
                showType={false}
                clampValue={false}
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
                    class="detail-property__card"
                    role="group"
                    aria-label="status"
                  >
                    <div class="detail-property__header">
                      <div class="detail-property__heading">
                        <span class="detail-property__key">status</span>
                      </div>
                    </div>
                    <div class="detail-property__body">
                      <div class="eval-trial-list">
                        {#each compareStatusEntries as stItem (stItem.id)}
                          {#snippet statusContent()}
                            <span class="min-w-0 text-sm text-base-content">
                              {stItem.label}
                            </span>
                          {/snippet}
                          {@render singleRunRepeatFieldRow(
                            stItem.entry,
                            statusContent
                          )}
                        {/each}
                      </div>
                    </div>
                  </div>
                </td>
              </tr>
            {/if}

            {@render singleRunRepeatMetricCard(
              'duration',
              sharedRepeatDurationText,
              compareDurationRows
            )}

            {@render singleRunRepeatMetricCard(
              'tokens',
              sharedRepeatTokensText,
              compareTokenRows
            )}

            {@render singleRunRepeatMetricCard(
              'cost',
              sharedRepeatCostText,
              compareCostRows
            )}

            {#if compareExtrasField}
              {@render singleRunRepeatAttributeCard(compareExtrasField)}
            {/if}
          </tbody>
        </table>
      </div>
    {:else if isCrossRunCompare && activeIndex !== null && presentRunSteps.length > 0}
      <div class="step-fields-wrap">
        <table class="detail-fields w-full" aria-label="Selected step fields">
          <tbody>
            {#if compareSharedStep}
              <DetailProperty
                fieldName="step"
                qualifier={joinStepQualifiers(
                  stepPositionText,
                  compareSharedStep.kind &&
                    compareSharedStep.kind !== compareSharedStep.name
                    ? compareSharedStep.kind
                    : null
                )}
                fieldType=""
                fieldValue={compareSharedStep.name}
                showType={false}
                clampValue={false}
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
                          traceId={compareSharedTrace.traceId}
                          spanId={compareSharedTrace.spanId}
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
                    class="detail-property__card"
                    role="group"
                    aria-label="step"
                  >
                    <div class="detail-property__header">
                      <div class="detail-property__heading">
                        <span class="detail-property__key">
                          step{#if stepPositionText}<span class="text-subtle">
                              {' · '}
                            </span><span
                              class="detail-property__qualifier tabular-nums"
                            >
                              {stepPositionText}
                            </span>{/if}
                        </span>
                      </div>
                    </div>
                    <div class="detail-property__body">
                      {#if compareStepActionCards.length > 0}
                        {@render compareStepActionRunCards(
                          compareStepActionCards
                        )}
                      {/if}
                    </div>
                  </div>
                </td>
              </tr>
            {/if}

            {#if compareErrorPairing}
              {@render comparePairedFieldSection(
                'error_message',
                compareErrorPairing
              )}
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
                clampValue={false}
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
                    class="detail-property__card"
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
                              {#if stItem.entry.group.trialLabel}
                                <span
                                  class="shrink-0 text-xs text-subtle tabular-nums"
                                >
                                  {stItem.entry.group.trialLabel}
                                </span>
                              {/if}
                              <span class="min-w-0 text-sm text-base-content">
                                {stItem.label}
                              </span>
                              {#if stItem.entry.group.isBase}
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
                </td>
              </tr>
            {/if}

            {#if compareDurationCards.length > 0}
              {@render compareMetricCard('duration', compareDurationCards)}
            {/if}

            {#if compareTokenCards.length > 0}
              {@render compareMetricCard('tokens', compareTokenCards)}
            {/if}

            {#if compareCostCards.length > 0}
              {@render compareMetricCard('cost', compareCostCards)}
            {/if}

            {#if compareExtrasField}
              {@render compareAttributeCard(compareExtrasField)}
            {/if}
          </tbody>
        </table>
      </div>
    {:else if activeGroup && activeStep && activeIndex !== null}
      {@const activeKind = activeStep.kind?.trim()}
      {@const activeName = conciseStepActionName(activeStep, activeGroup)}

      <div class="step-fields-wrap">
        <table class="detail-fields w-full" aria-label="Selected step fields">
          <tbody>
            <DetailProperty
              fieldName="step"
              qualifier={joinStepQualifiers(
                stepPositionText,
                activeKind && activeKind !== activeName ? activeKind : null
              )}
              fieldType=""
              fieldValue={activeName}
              showType={false}
              clampValue={false}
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
                        traceId={stepTraceRef.traceId}
                        spanId={stepTraceRef.spanId}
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
                valueColor="var(--color-error)"
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if stepInput}
              <DetailProperty
                fieldName="input"
                fieldType={stepInput.kind}
                typedValue={stepInput}
                jsonText={structuredValueText(stepInput)}
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if stepOutput}
              {@const isTool = isToolStepKind(activeStep.kind)}
              <DetailProperty
                fieldName="output"
                fieldType={stepOutput.kind}
                typedValue={stepOutput}
                jsonText={structuredValueText(stepOutput)}
                showType={false}
                preformatted={isTool}
                markdown={!isTool}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if stepStatusLabel}
              <DetailProperty
                fieldName="status"
                fieldType="string"
                fieldValue={stepStatusLabel}
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if activeStep.duration !== null}
              <DetailProperty
                fieldName="duration"
                fieldType=""
                fieldValue={formatDuration(activeStep.duration)}
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if activeStepTokensText}
              <DetailProperty
                fieldName="tokens"
                fieldType=""
                fieldValue={activeStepTokensText}
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if activeStepCostText}
              <DetailProperty
                fieldName="cost"
                fieldType=""
                fieldValue={activeStepCostText}
                showType={false}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
            {#if stepExtras}
              <DetailProperty
                fieldName="extras"
                fieldType={stepExtras.kind}
                typedValue={stepExtras}
                jsonText={structuredValueText(stepExtras)}
                clampValue={false}
                sourceKey={stepSourceKey}
              />
            {/if}
          </tbody>
        </table>
      </div>
    {/if}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-steps-body {
    container: steps-detail / inline-size;
    @apply flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden;
  }

  .eval-steps-bubble__error-bar {
    @apply flex flex-wrap items-center justify-end pt-2;
    gap: 0.375rem 0.5rem;
    padding-inline: var(--pane-inline-inset);
  }

  .eval-trial-list {
    @apply flex flex-col;
    gap: 0.125rem;
  }

  .eval-trial-row {
    --json-editor-background: transparent;
    display: grid;
    grid-template-columns: 2.75rem minmax(0, 1fr) auto;
    column-gap: 0.5rem;
    align-items: start;
    border-radius: 0.5rem;
    padding: 0.25rem 0.375rem;
    margin-inline: -0.375rem;
    min-width: 0;
  }

  .eval-trial-row__gutter,
  .eval-trial-row__value {
    min-width: 0;
  }

  .eval-trial-row__actions {
    @apply flex shrink-0 items-center gap-1;
  }

  .eval-trial-row__actions :global(.value-copy) {
    @apply size-5;
  }

  .eval-trial-row:is(:hover, :focus-within)
    > .eval-trial-row__actions
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  @container steps-detail (max-width: 375px) {
    .eval-steps-body :global(.error-nav) {
      gap: 0.25rem;
      font-size: 0.75rem;
    }

    .eval-steps-body :global(.error-nav__button) {
      width: 1.5rem;
      height: 1.75rem;
    }
  }

  .eval-steps-bubble__scroll {
    @apply min-h-0 min-w-0 flex-1 overflow-y-auto pb-2;
    scrollbar-width: thin;
  }

  .step-fields-wrap {
    @apply min-w-0 pt-1;
  }

  .detail-property {
    scroll-margin-block: 3rem 3rem;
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

  .detail-property__qualifier {
    color: var(--color-subtle);
  }

  .compare-step-metric-card {
    --json-editor-background: transparent;
    margin-inline: -0.625rem;
    min-width: 0;
    overflow-x: hidden;
    border-radius: var(--radius-lg);
    background: color-mix(
      in srgb,
      var(--run-color) var(--eval-run-tint-pct, 6%),
      transparent
    );
    padding: 0.5rem 0.625rem;
    display: flex;
    flex-direction: column;
    gap: 0.25rem;
    transition: background-color var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .compare-step-metric-card:where(:hover, :focus-within) {
    background: color-mix(
      in srgb,
      var(--run-color) calc(var(--eval-run-tint-pct, 6%) + 4%),
      transparent
    );
  }

  :global(.eval-compare-details--plain) .compare-step-metric-card {
    background: transparent;
  }

  :global(.eval-compare-details--plain)
    .compare-step-metric-card:where(:hover, :focus-within) {
    background: var(--item-hover-bg);
  }

  .compare-step-metric-card__head {
    @apply flex min-w-0 w-full items-center justify-between gap-2;
    min-height: 1.25rem;
  }

  .compare-step-metric-card__lead {
    @apply flex min-w-0 flex-1 items-center gap-1.5 text-sm;
    line-height: 1.5;
  }

  .compare-step-metric-card__single {
    @apply flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5;
    line-height: 1.5;
  }

  .compare-step-metric-card__rows {
    @apply flex min-w-0 flex-col gap-1;
  }

  .compare-step-metric-card__row {
    @apply flex min-w-0 items-baseline justify-between gap-3;
    line-height: 1.45;
  }

  .compare-step-metric-card__row--step {
    @apply justify-start gap-2.5;
  }

  .compare-step-metric-card__val-group {
    @apply inline-flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5;
  }

  .compare-step-metric-card__val-group--right {
    @apply justify-end text-right;
  }

  .eval-single-metric-rows {
    @apply flex flex-col gap-1 pt-0.5;
  }

  .eval-single-metric-row {
    @apply flex min-w-0 items-baseline justify-between gap-3;
    line-height: 1.45;
  }

  .eval-single-metric-row--step {
    @apply justify-start gap-2.5;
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

  .compare-step-tinted-list--attempts,
  .compare-step-diff-list {
    @apply mt-1.5 flex flex-col gap-2.5;
  }

  .compare-step-attempt {
    @apply flex min-w-0 flex-col gap-1;
  }

  .compare-attempt-heading {
    @apply leading-snug;
  }

  .compare-read-pair {
    @apply flex min-w-0 flex-col gap-1.5;
  }

  @container steps-detail (min-width: 560px) {
    .compare-read-pair {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      align-items: stretch;
      gap: 0.5rem 0.625rem;
    }

    .compare-read-pair > :global([data-compare-side='base']) {
      grid-column: 1;
    }

    .compare-read-pair > :global([data-compare-side='target']) {
      grid-column: 2;
    }

    .compare-read-pair > :global(:only-child),
    .compare-read-pair > :global([data-compare-side]:only-child) {
      grid-column: 1 / -1;
    }

    .compare-read-pair > :global(.compare-step-tinted-card),
    .compare-read-pair > .compare-step-metric-card {
      margin-inline: 0;
      max-width: 100%;
    }
  }
</style>
