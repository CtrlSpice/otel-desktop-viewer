<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { PaintBucketIcon } from '@hugeicons/core-free-icons'
  import PaneHeader, {
    paneTabID,
    type PaneTab,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import ExpandableValue from '@/components/shared/Detail/ExpandableValue.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { themeSignal } from '@/state/theme.svelte'
  import '../eval-steps.css'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalCase, EvalResult, EvalStepDetail } from '@/types/eval-types'
  import {
    evalRunDisplayName,
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatCompareRunTitle,
  } from '../eval-format'
  import {
    atomicTraceRef,
    isEvalStepFailed,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalTraceRef,
    type EvalUserSelectedStep,
  } from '../eval-steps'
  import CompareStepTintedCard from './CompareStepTintedCard.svelte'
  import SharedPromptValue from './SharedPromptValue.svelte'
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
    compareCaseRowID,
    defaultEvalRunColor,
    formatScoreDelta,
    numericCellScore,
    resolveCompareTargetRunID,
    scopeEvalCompareModel,
    type EvalCompareCaseEntry,
    type EvalCompareModel,
    type EvalCompareOutputItem,
    type EvalCompareRow,
    type EvalDeltaBadge,
  } from '../eval-compare'
  import {
    computeResultGraderCellWithDot,
    resultStepCount,
    type EvalGraderCell,
  } from '../eval-tree'
  import {
    buildEvalCompareStoredMetadata,
    isPresentAttributeValue,
    splitSharedCasePromptPrefix,
    type EvalCompareMetadataGroup,
    type EvalDetailTab,
    type EvalDetailTabRequest,
  } from './eval-details'
  import DiffModeSwitcher from './DiffModeSwitcher.svelte'
  import EvalInlineDiff from './EvalInlineDiff.svelte'
  import {
    buildValueLineDiff,
    findMatchingBaseOutput,
    pairCompareMetadataRows,
    pairCompareOutputs,
    type DiffMode,
    type EvalCompareMetadataPairing,
    type StructuredLineDiffResult,
  } from './eval-diff'
  import { floatingTooltip } from '../floating-tooltip'

  type CompareDetailState = {
    readonly model: EvalCompareModel
    readonly row: EvalCompareRow
    readonly repeatOrdinal: number | null
  }

  type Props = {
    model: EvalCompareModel | null
    row: EvalCompareRow | null
    activeTargetRunID?: string | null
    selectedRepeatOrdinal?: number | null
    showRunBackdrops?: boolean
    runColors: ReadonlyMap<string, string>
    runDisplayNames?: ReadonlyMap<string, string>
    loading?: boolean
    error?: string | null
    stepJumpRequest?: EvalStepJumpRequest | null
    focusedStep?: EvalFocusedStep | null
    tabRequest?: EvalDetailTabRequest | null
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
    activeTargetRunID = null,
    selectedRepeatOrdinal = null,
    showRunBackdrops = $bindable(true),
    runColors,
    runDisplayNames: providedRunDisplayNames,
    loading = false,
    error = null,
    stepJumpRequest = null,
    focusedStep = null,
    tabRequest = null,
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

  function resolveScopedCompareState(
    nextModel: EvalCompareModel | null,
    nextRow: EvalCompareRow | null,
    nextTargetRunID: string | null,
    nextRepeatOrdinal: number | null
  ): CompareDetailState | null {
    if (!nextModel || !nextRow) return null
    const repeatOrdinal = nextRepeatOrdinal ?? null
    if (nextModel.runs.length <= 2) {
      return { model: nextModel, row: nextRow, repeatOrdinal }
    }
    const targetID =
      nextTargetRunID &&
      nextModel.targetRuns.some(run => run.id === nextTargetRunID)
        ? nextTargetRunID
        : resolveCompareTargetRunID(nextModel, compareCaseRowID(nextRow.caseID))
    const scopedModel = scopeEvalCompareModel(nextModel, targetID) ?? nextModel
    const scopedRow =
      scopedModel.rows.find(
        candidate =>
          candidate.caseID === nextRow.caseID ||
          candidate.compareKey === nextRow.compareKey
      ) ?? nextRow
    return { model: scopedModel, row: scopedRow, repeatOrdinal }
  }

  // Retain the last valid compared case across refreshes so displayed cards
  // and per-card copy buttons stay bound to what is shown in the pane.
  let displayedState = $state.raw<CompareDetailState | null>(
    untrack(() =>
      resolveScopedCompareState(
        model,
        row,
        activeTargetRunID,
        selectedRepeatOrdinal
      )
    )
  )
  let lastIncomingModel = untrack(() => model)
  let lastIncomingRow = untrack(() => row)
  let lastIncomingTargetRunID = untrack(() => activeTargetRunID)
  let lastIncomingRepeatOrdinal = untrack(() => selectedRepeatOrdinal)

  $effect.pre(() => {
    const nextScoped = resolveScopedCompareState(
      model,
      row,
      activeTargetRunID,
      selectedRepeatOrdinal
    )
    if (nextScoped) {
      if (
        !displayedState ||
        model !== lastIncomingModel ||
        row !== lastIncomingRow ||
        activeTargetRunID !== lastIncomingTargetRunID ||
        selectedRepeatOrdinal !== lastIncomingRepeatOrdinal
      ) {
        lastIncomingModel = model
        lastIncomingRow = row
        lastIncomingTargetRunID = activeTargetRunID
        lastIncomingRepeatOrdinal = selectedRepeatOrdinal
        displayedState = nextScoped
      }
    } else if (!loading) {
      lastIncomingModel = model
      lastIncomingRow = row
      lastIncomingTargetRunID = activeTargetRunID
      lastIncomingRepeatOrdinal = selectedRepeatOrdinal
      displayedState = null
    }
  })

  function resolveEntryRepeatResult(
    entry: EvalCompareCaseEntry | undefined,
    ordinal: number | null
  ): EvalResult | null {
    if (!entry || ordinal === null) return null
    const results = entry.evalCase.results
    if (results.length === 0) return null
    if (results.length === 1) return results[0] ?? null
    return (
      results.find((res, idx) => (res.repeatIndex ?? idx) + 1 === ordinal) ??
      null
    )
  }

  type CompareGraderDisplay = {
    readonly cell: EvalGraderCell | undefined
    readonly explanation: string | null
    readonly delta: EvalDeltaBadge | null
    readonly traceRef: EvalTraceRef | null
    readonly emptyLabel: string
  }

  function resolveCompareGraderDisplay(
    state: CompareDetailState,
    runID: string,
    graderName: string
  ): CompareGraderDisplay {
    const entry = state.row.entriesByRunID.get(runID)
    if (!entry) {
      return {
        cell: undefined,
        explanation: null,
        delta: null,
        traceRef: null,
        emptyLabel: 'Not in run',
      }
    }
    if (state.repeatOrdinal === null) {
      return {
        cell: entry.graderCells.get(graderName),
        explanation: entry.graderExplanations.get(graderName) ?? null,
        delta: entry.graderDeltas.get(graderName) ?? null,
        traceRef: entry.graderTraceRefs.get(graderName) ?? null,
        emptyLabel: 'No grade',
      }
    }
    const res = resolveEntryRepeatResult(entry, state.repeatOrdinal)
    if (!res) {
      return {
        cell: undefined,
        explanation: null,
        delta: null,
        traceRef: null,
        emptyLabel: 'No grade',
      }
    }
    const isBase = runID === state.model.baseRun.id
    const isPrimary = graderName === state.model.primaryGraderName
    const hasPassRule =
      state.model.passRuleByRunID.get(runID)?.get(graderName) ?? false
    const cell = computeResultGraderCellWithDot(
      res,
      graderName,
      isPrimary,
      hasPassRule
    )
    const grade = res.grades.find(g => g.name === graderName)
    let delta: EvalDeltaBadge | null = null
    if (!isBase) {
      const baseEntry = state.row.entriesByRunID.get(state.model.baseRun.id)
      const baseRes = resolveEntryRepeatResult(baseEntry, state.repeatOrdinal)
      if (baseRes) {
        const baseHasPassRule =
          state.model.passRuleByRunID
            .get(state.model.baseRun.id)
            ?.get(graderName) ?? false
        const baseCell = computeResultGraderCellWithDot(
          baseRes,
          graderName,
          isPrimary,
          baseHasPassRule
        )
        delta = formatScoreDelta(
          numericCellScore(baseCell),
          numericCellScore(cell)
        )
      }
    }
    return {
      cell: cell.valueText || cell.qualifier ? cell : undefined,
      explanation: grade?.explanation?.trim() || null,
      delta,
      traceRef: atomicTraceRef(grade),
      emptyLabel: 'No grade',
    }
  }

  function colorForRun(runID: string): string {
    const runModel =
      displayedState?.model.runs.find(r => r.id === runID)?.model ?? null
    return (
      runColors.get(runID) ??
      defaultEvalRunColor(runID, themeSignal.value, runModel)
    )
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
      if (!entry) continue
      let messages: readonly string[]
      if (current.repeatOrdinal !== null) {
        const scopedRes = resolveEntryRepeatResult(entry, current.repeatOrdinal)
        const msg = scopedRes?.errorMessage?.trim()
        messages = msg ? [msg] : []
      } else {
        messages = entry.errorMessages
      }
      if (messages.length === 0) continue
      out.push({
        runID: run.id,
        name: labelForRun(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === current.model.baseRun.id,
        messages,
      })
    }
    return out
  })

  let splitCompareInput = $derived.by(() => {
    const current = displayedState
    const input = current?.row.input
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
    for (const modelRow of current.model.rows) {
      let rowFull: string | null =
        modelRow.input?.kind === 'string' && modelRow.input.value.trim()
          ? modelRow.input.value
          : null
      let rowPreview: string | null = null
      for (const entry of modelRow.entriesByRunID.values()) {
        if (
          rowFull === null &&
          entry.evalCase.input?.kind === 'string' &&
          entry.evalCase.input.value.trim()
        ) {
          rowFull = entry.evalCase.input.value
        }
        if (rowPreview === null) {
          const preview = entry.evalCase.inputPreview?.trim()
          if (preview) rowPreview = preview
        }
        if (rowFull !== null && rowPreview !== null) break
      }
      if (rowFull !== null) fullInputs.push(rowFull)
      if (rowPreview !== null) previews.push(rowPreview)
    }
    return splitSharedCasePromptPrefix(input.value, { fullInputs, previews })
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
      const rawEntry = current.row.entriesByRunID.get(run.id)
      if (!rawEntry || rawEntry.outputs.length === 0) continue
      let entry = rawEntry
      if (current.repeatOrdinal !== null) {
        const scopedRes = resolveEntryRepeatResult(
          rawEntry,
          current.repeatOrdinal
        )
        if (!scopedRes) continue
        if (rawEntry.evalCase.results.length > 1) {
          const expectedQualifier = `#${current.repeatOrdinal}`
          const scopedOutputs = rawEntry.outputs
            .filter(
              item =>
                item.id === scopedRes.id || item.qualifier === expectedQualifier
            )
            .map(item => ({ ...item, qualifier: null }))
          if (scopedOutputs.length === 0) continue
          entry = { ...rawEntry, outputs: scopedOutputs }
        }
      }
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

  let baseOutputEntry = $derived(
    outputEntries.find(item => item.isBase) ?? null
  )
  let targetOutputEntry = $derived(
    outputEntries.find(item => !item.isBase) ?? null
  )
  let baseOutputItems = $derived(
    baseOutputEntry ? baseOutputEntry.entry.outputs : []
  )
  let outputPairing = $derived(
    pairCompareOutputs(
      baseOutputEntry?.entry.outputs ?? [],
      targetOutputEntry?.entry.outputs ?? []
    )
  )

  let outputDiffs = $derived.by(() => {
    const byKey = new Map<string, StructuredLineDiffResult>()
    if (
      !baseOutputEntry ||
      !targetOutputEntry ||
      baseOutputItems.length === 0
    ) {
      return {
        byKey,
        hasComparablePairs: false,
        hasAutoDiff: false,
      }
    }
    let hasComparablePairs = false
    let hasAutoDiff = false
    for (const outItem of targetOutputEntry.entry.outputs) {
      const basePair = findMatchingBaseOutput(baseOutputItems, outItem)
      if (!basePair) continue
      hasComparablePairs = true
      const result = buildValueLineDiff(basePair.value, outItem.value)
      byKey.set(`${targetOutputEntry.runID}\0${outItem.id}`, result)
      if (result.kind === 'diff') {
        hasAutoDiff = true
      }
    }
    return {
      byKey,
      hasComparablePairs,
      hasAutoDiff,
    }
  })

  let manualTextMode = $state<DiffMode | null>(null)
  let stepsHasComparableFields = $state(false)
  let lastDiffScopeKey = $state<string | null>(null)

  const diffScopeKey = $derived(
    displayedState
      ? `${displayedState.model.baseRun.id}\0${displayedState.model.targetRuns[0]?.id ?? ''}\0${displayedState.row.caseID}\0${displayedState.row.compareKey}`
      : null
  )

  $effect.pre(() => {
    if (diffScopeKey !== lastDiffScopeKey) {
      lastDiffScopeKey = diffScopeKey
      manualTextMode = null
    }
  })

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
  let baseInputEntry = $derived(inputEntries.find(item => item.isBase) ?? null)
  let targetInputEntry = $derived(
    inputEntries.find(item => !item.isBase) ?? null
  )
  let inputDiff = $derived(
    displayedState &&
      !displayedState.row.input &&
      baseInputEntry &&
      targetInputEntry
      ? buildValueLineDiff(baseInputEntry.value, targetInputEntry.value)
      : null
  )
  const canToggleInputDiff = $derived(
    inputDiff !== null && inputDiff.kind !== 'identical'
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
      const runColor = colorForRun(run.id)
      const results = entry.evalCase.results
      if (results.length > 1) {
        for (let idx = 0; idx < results.length; idx++) {
          const res = results[idx]!
          const ordinal = (res.repeatIndex ?? idx) + 1
          if (
            current.repeatOrdinal !== null &&
            ordinal !== current.repeatOrdinal
          ) {
            continue
          }
          const count = resultStepCount(res)
          if (count === 0) continue
          let errCount = 0
          if (res.steps.length > 0) {
            for (const st of res.steps) {
              if (isEvalStepFailed(st)) errCount++
            }
          } else if (res.hasError || entry.hasToolError) {
            errCount = 1
          }
          const trialLabel = `#${(res.repeatIndex ?? idx) + 1}`
          groups.push({
            runID: run.id,
            caseID: entry.evalCase.id,
            compareCaseID: current.row.caseID,
            resultID: res.id,
            groupKey: `${encodeURIComponent(current.row.caseID)}:${encodeURIComponent(run.id)}:${encodeURIComponent(res.id)}`,
            name: labelForRun(run),
            trialLabel,
            modelLabel: evalRunModelQualifier(run),
            runModel: run.model,
            isBase: run.id === current.model.baseRun.id,
            color: runColor,
            allowColorPick: true,
            currency:
              res.costCurrency ?? entry.costCurrency ?? run.costCurrency,
            stepCount: count,
            errorCount: errCount,
            steps: res.steps,
          })
        }
        continue
      }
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
        trialLabel: null,
        modelLabel: evalRunModelQualifier(run),
        runModel: run.model,
        isBase: run.id === current.model.baseRun.id,
        color: runColor,
        allowColorPick: true,
        currency: entry.costCurrency ?? run.costCurrency,
        stepCount: count,
        errorCount: errCount,
        steps: rawSteps,
      })
    }
    return groups
  })

  const comparePanelUID = $props.id()
  const compareTabPanelID = `${comparePanelUID}-panel`
  let activeTab = $state<EvalDetailTab>('result')
  let stepsScrollResetNonce = $state(0)
  let resultBodyEl = $state<HTMLDivElement | null>(null)
  let lastTabScopeKey = $state<string | null>(null)
  let lastSeenTabReqNonce = 0
  let lastSeenTabJumpNonce = 0
  let lastSeenTabFocusNonce = 0

  const stepsTabCount = $derived.by(() => {
    let max = 0
    for (const group of stepsBubbleGroups) {
      const count = Math.max(group.stepCount, group.steps.length)
      if (count > max) max = count
    }
    return max
  })
  const hasSteps = $derived(stepsBubbleGroups.length > 0 && stepsTabCount > 0)

  function focusedStepMatchesCompare(
    state: CompareDetailState | null,
    focus: EvalFocusedStep | null
  ): boolean {
    if (!state || !focus) return false
    if (
      focus.compareCaseID !== undefined &&
      state.row.caseID === focus.compareCaseID
    ) {
      return true
    }
    return (
      state.row.caseID === focus.caseID ||
      state.row.entriesByRunID.get(focus.runID)?.evalCase?.id === focus.caseID
    )
  }

  $effect.pre(() => {
    const scopeKey = diffScopeKey
    const scopeChanged = scopeKey !== lastTabScopeKey
    lastTabScopeKey = scopeKey

    let incomingJump = false
    if (
      stepJumpRequest &&
      stepJumpRequest.nonce !== lastSeenTabJumpNonce &&
      stepJumpMatchesCompare(displayedState, stepJumpRequest)
    ) {
      lastSeenTabJumpNonce = stepJumpRequest.nonce
      incomingJump = true
    }

    let incomingFocus = false
    if (focusedStep && focusedStep.nonce !== lastSeenTabFocusNonce) {
      lastSeenTabFocusNonce = focusedStep.nonce
      incomingFocus = true
    }

    let incomingTabReq: EvalDetailTabRequest | null = null
    if (tabRequest && tabRequest.nonce !== lastSeenTabReqNonce) {
      lastSeenTabReqNonce = tabRequest.nonce
      incomingTabReq = tabRequest
    }

    if (incomingJump || incomingFocus) {
      activeTab = 'steps'
      stepsScrollResetNonce++
      return
    }
    if (incomingTabReq) {
      activeTab = incomingTabReq.tab
      if (incomingTabReq.tab === 'steps') {
        stepsScrollResetNonce++
      } else if (resultBodyEl) {
        resultBodyEl.scrollTop = 0
      }
      return
    }
    if (scopeChanged) {
      if (
        focusedStepMatchesCompare(displayedState, focusedStep) ||
        (stepJumpRequest !== null &&
          stepJumpMatchesCompare(displayedState, stepJumpRequest))
      ) {
        activeTab = 'steps'
        stepsScrollResetNonce++
      } else {
        activeTab = 'result'
        if (resultBodyEl) resultBodyEl.scrollTop = 0
      }
    }
  })

  const activeRepeatOrdinal = $derived(displayedState?.repeatOrdinal ?? null)
  const resultScrollScopeKey = $derived(
    displayedState
      ? `${diffScopeKey ?? ''}\0${displayedState.repeatOrdinal ?? 'all'}`
      : null
  )
  let lastResultScrollScopeKey = $state<string | null>(null)

  $effect.pre(() => {
    if (resultScrollScopeKey !== lastResultScrollScopeKey) {
      lastResultScrollScopeKey = resultScrollScopeKey
      if (resultBodyEl) resultBodyEl.scrollTop = 0
    }
  })

  const resolvedTab = $derived<EvalDetailTab>(
    activeTab === 'steps' && hasSteps ? 'steps' : 'result'
  )

  function selectCompareTab(nextID: string) {
    const nextTab: EvalDetailTab =
      nextID === 'steps' && hasSteps ? 'steps' : 'result'
    activeTab = nextTab
    if (nextTab === 'steps') {
      stepsScrollResetNonce++
    } else if (resultBodyEl) {
      resultBodyEl.scrollTop = 0
    }
  }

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
      const scopedRes =
        current.repeatOrdinal !== null
          ? resolveEntryRepeatResult(entry, current.repeatOrdinal)
          : null
      const evalCase = entry
        ? current.repeatOrdinal !== null
          ? {
              ...entry.evalCase,
              results: scopedRes ? [scopedRes] : [],
            }
          : entry.evalCase
        : null
      return {
        runID: run.id,
        label: labelForRun(run),
        isBase: run.id === current.model.baseRun.id,
        evalCase,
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

  let metadataPairingByGroup = $derived.by(
    (): ReadonlyMap<string, EvalCompareMetadataPairing> => {
      const out = new Map<string, EvalCompareMetadataPairing>()
      for (const block of compareMetadataBlocks) {
        if (block.kind !== 'diff') continue
        out.set(block.group.id, pairCompareMetadataRows(block.group))
      }
      return out
    }
  )

  const hasComparableMetadataDiffs = $derived.by(() => {
    for (const pairing of metadataPairingByGroup.values()) {
      if (pairing.canDiff && pairing.hasDiffs) return true
    }
    return false
  })

  const hasComparableTextFields = $derived(
    outputDiffs.hasComparablePairs ||
      canToggleInputDiff ||
      hasComparableMetadataDiffs ||
      stepsHasComparableFields
  )

  const compareTextMode = $derived<DiffMode>(
    hasComparableTextFields ? (manualTextMode ?? 'read') : 'read'
  )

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
  const hasCompareTopBody = $derived(hasCompareResultsBody || Boolean(error))
</script>

{#snippet outputReadCard(
  caseID: string,
  item: (typeof outputEntries)[number],
  outItem: EvalCompareOutputItem,
  side: 'base' | 'target' | null,
  attemptLabel: string | null
)}
  {@const cardText = attributeValueCopy(outItem.value)}
  <div
    class="stacked-output-card"
    data-compare-side={side ?? undefined}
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
        'stacked-output-card__name',
        attemptLabel
      )}
      <div class="stacked-output-card__copy">
        <ValueCopyButton
          label={attemptLabel
            ? `${item.name} ${attemptLabel} output`
            : `${item.name} output`}
          tooltip={attemptLabel ? `Copy ${attemptLabel} output` : 'Copy output'}
          text={cardText}
          sourceKey={`${encodeURIComponent(item.runID)}:${encodeURIComponent(caseID)}:${encodeURIComponent(outItem.id)}`}
          contextual
        />
      </div>
    </div>
    <div class="stacked-output-card__body">
      <AttributeValueView
        value={outItem.value}
        path={`output-${item.runID}-${outItem.id}`}
        markdown={true}
      />
    </div>
  </div>
{/snippet}

{#snippet renderCompareCardTitle(
  name: string,
  modelLabel: string | null,
  isBase: boolean,
  className: string,
  trialLabel: string | null = null
)}
  <span
    class={className}
    title={formatCompareRunTitle(name, modelLabel, isBase)}
  >
    <span class="min-w-0 truncate">{name}</span>{#if trialLabel}<span
        class="shrink-0 text-xs text-subtle tabular-nums"
      >
        {trialLabel}
      </span>{/if}{#if isBase}<span class="shrink-0 text-xs text-secondary">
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
    {@const compareTabs: PaneTab[] = [
      { id: 'result', label: 'Results' },
      {
        id: 'steps',
        label: 'Steps',
        count: hasSteps ? stepsTabCount : 0,
        countBrackets: true,
        disabled: !hasSteps,
      },
    ]}

    {#snippet compareHeaderMeta()}
      {#if activeRepeatOrdinal !== null}
        <span
          class="eval-compare-details__repeat text-sm text-subtle tabular-nums"
        >
          · #{activeRepeatOrdinal}
        </span>
      {/if}
    {/snippet}

    {#snippet compareHeaderActions()}
      <div
        class="header-controls"
        role="group"
        aria-label="Comparison detail actions"
      >
        {#if hasComparableTextFields}
          <DiffModeSwitcher
            mode={compareTextMode}
            label="Comparison diff view"
            onchange={next => {
              manualTextMode = next
            }}
          />
        {/if}
        <div class="header-icon-controls">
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
        </div>
      </div>
    {/snippet}

    <PaneHeader
      pill
      mode="tabs"
      tabLayout="left"
      tabs={compareTabs}
      activeID={resolvedTab}
      onSelect={selectCompareTab}
      tabPanelID={compareTabPanelID}
      ariaLabel="Evaluation comparison tabs"
      metaLeft={activeRepeatOrdinal !== null ? compareHeaderMeta : undefined}
      right={compareHeaderActions}
    />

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

    <div
      id={compareTabPanelID}
      role="tabpanel"
      aria-labelledby={paneTabID(compareTabPanelID, resolvedTab)}
      class="eval-detail-tabpanel"
    >
      <div
        class="eval-detail-tabbody eval-detail-tabbody--result"
        hidden={resolvedTab !== 'result'}
      >
        <div bind:this={resultBodyEl} class="eval-compare-details__scroll">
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
                      <div
                        class="compare-grade-list"
                        class:compare-read-pair={active.model.runs.length === 2}
                      >
                        {#each active.model.runs as run (run.id)}
                          {@const isBase = run.id === active.model.baseRun.id}
                          {@const runLabel = labelForRun(run)}
                          {@const modelLabel = evalRunModelQualifier(run)}
                          {@const gradeDisplay = resolveCompareGraderDisplay(
                            active,
                            run.id,
                            graderName
                          )}
                          {@const cell = gradeDisplay.cell}
                          {@const explanation = gradeDisplay.explanation}
                          {@const delta = gradeDisplay.delta}
                          {@const graderTraceRef = gradeDisplay.traceRef}
                          <div
                            class="compare-grade-item"
                            data-compare-side={active.model.runs.length === 2
                              ? isBase
                                ? 'base'
                                : 'target'
                              : undefined}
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
                                {#if !cell || (!cell.valueText && !cell.qualifier)}
                                  <span class="text-xs text-subtle">
                                    {gradeDisplay.emptyLabel}
                                  </span>
                                {:else}
                                  <span
                                    class="compare-verdict__score"
                                    class:compare-verdict__score--pass={cell.dot ===
                                      'pass'}
                                    class:compare-verdict__score--warn={cell.dot ===
                                      'warn'}
                                    class:compare-verdict__score--fail={cell.dot ===
                                      'fail'}
                                  >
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
                  <div
                    class="compare-error-list"
                    class:compare-read-pair={active.model.runs.length === 2}
                  >
                    {#each erroredRuns as errRun (errRun.runID)}
                      <div
                        class="compare-error-row"
                        data-compare-side={active.model.runs.length === 2
                          ? errRun.isBase
                            ? 'base'
                            : 'target'
                          : undefined}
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
                              sourceKey={`${encodeURIComponent(errRun.runID)}:${encodeURIComponent(active.row.caseID)}:error:${activeRepeatOrdinal ?? 'all'}`}
                              contextual
                            />
                          </div>
                        </div>
                        {#each errRun.messages as msg, idx (`${errRun.runID}-${idx}`)}
                          <div class="compare-error-row__body">
                            <div class="compare-error-row__msg">
                              <ExpandableValue
                                value={msg}
                                identity={`${encodeURIComponent(errRun.runID)}:${encodeURIComponent(active.row.caseID)}:err:${idx}:${msg}`}
                                valueClass="text-sm text-error whitespace-pre-wrap"
                              />
                            </div>
                          </div>
                        {/each}
                      </div>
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
                      {#if splitCompareInput && active.row.input.kind === 'string'}
                        <DetailProperty
                          fieldName="input"
                          fieldType={active.row.input.kind}
                          fieldValue={splitCompareInput.body}
                          copyValue={active.row.input.value}
                          showType={false}
                          clampValue={false}
                          markdown={true}
                          sourceKey={active}
                        >
                          {#snippet value()}
                            <SharedPromptValue
                              prefix={splitCompareInput.prefix}
                              body={splitCompareInput.body}
                              path="input"
                              resetKey={active.row.caseID}
                            />
                          {/snippet}
                        </DetailProperty>
                      {:else}
                        <DetailProperty
                          fieldName="input"
                          fieldType={active.row.input.kind}
                          typedValue={active.row.input}
                          jsonText={structuredValueText(active.row.input)}
                          showType={false}
                          markdown={true}
                          sourceKey={active}
                        />
                      {/if}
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
                    <div class="output-header-actions">
                      <ValueCopyButton
                        label="compared inputs"
                        tooltip="Copy compared inputs"
                        loadText={loadAllInputsText}
                        sourceKey={active}
                        contextual
                      />
                    </div>
                  </div>
                  {#snippet inputReadCards()}
                    <div
                      class="compare-step-tinted-list"
                      class:compare-read-pair={active.model.runs.length === 2}
                    >
                      {#each inputEntries as item (item.runID)}
                        <CompareStepTintedCard
                          runName={item.name}
                          isBase={item.isBase}
                          side={active.model.runs.length === 2
                            ? item.isBase
                              ? 'base'
                              : 'target'
                            : undefined}
                          color={colorForRun(item.runID)}
                          fieldName="input"
                          value={item.value}
                          markdown={true}
                          sourceKey={`${encodeURIComponent(item.runID)}:${encodeURIComponent(active.row.caseID)}:input`}
                          path={`input-${item.runID}`}
                        />
                      {/each}
                    </div>
                  {/snippet}
                  {#if canToggleInputDiff && inputDiff && baseInputEntry && targetInputEntry}
                    <div class="mt-1.5">
                      <EvalInlineDiff
                        mode={compareTextMode}
                        diff={inputDiff}
                        baseRun={{
                          name: baseInputEntry.name,
                          isBase: true,
                          color: colorForRun(baseInputEntry.runID),
                        }}
                        targetRun={{
                          name: targetInputEntry.name,
                          isBase: false,
                          color: colorForRun(targetInputEntry.runID),
                        }}
                        mono={inputDiff.isStructured}
                        baseCopyText={attributeValueCopy(baseInputEntry.value)}
                        targetCopyText={attributeValueCopy(
                          targetInputEntry.value
                        )}
                        copyFieldLabel="input"
                        tooLargeMessage="Diff skipped: input too large"
                        readContent={inputReadCards}
                      />
                    </div>
                  {:else}
                    {@render inputReadCards()}
                  {/if}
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
                      <ValueCopyButton
                        label="compared outputs"
                        tooltip="Copy compared outputs"
                        loadText={loadAllOutputsText}
                        sourceKey={active}
                        contextual
                      />
                    </div>
                  </div>
                  {#if compareTextMode === 'read' || !baseOutputEntry || !targetOutputEntry}
                    {@const isTwoRunOutput = active.model.runs.length === 2}
                    {#if outputPairing.hasAttempts}
                      <div class="stacked-outputs stacked-outputs--attempts">
                        {#each outputPairing.rows as pairRow (pairRow.id)}
                          <div
                            class="compare-output-attempt"
                            role="group"
                            aria-label={pairRow.attemptLabel
                              ? `Attempt ${pairRow.attemptLabel}`
                              : undefined}
                          >
                            <div class:compare-read-pair={isTwoRunOutput}>
                              {#if pairRow.baseItem && baseOutputEntry}
                                {@render outputReadCard(
                                  active.row.caseID,
                                  baseOutputEntry,
                                  pairRow.baseItem,
                                  isTwoRunOutput ? 'base' : null,
                                  pairRow.attemptLabel
                                )}
                              {/if}
                              {#if pairRow.targetItem && targetOutputEntry}
                                {@render outputReadCard(
                                  active.row.caseID,
                                  targetOutputEntry,
                                  pairRow.targetItem,
                                  isTwoRunOutput ? 'target' : null,
                                  pairRow.attemptLabel
                                )}
                              {/if}
                            </div>
                          </div>
                        {/each}
                      </div>
                    {:else}
                      <div
                        class="stacked-outputs"
                        class:compare-read-pair={isTwoRunOutput}
                      >
                        {#each outputPairing.rows as pairRow (pairRow.id)}
                          {#if pairRow.baseItem && baseOutputEntry}
                            {@render outputReadCard(
                              active.row.caseID,
                              baseOutputEntry,
                              pairRow.baseItem,
                              isTwoRunOutput ? 'base' : null,
                              null
                            )}
                          {/if}
                          {#if pairRow.targetItem && targetOutputEntry}
                            {@render outputReadCard(
                              active.row.caseID,
                              targetOutputEntry,
                              pairRow.targetItem,
                              isTwoRunOutput ? 'target' : null,
                              null
                            )}
                          {/if}
                        {/each}
                      </div>
                    {/if}
                  {:else}
                    <div class="stacked-outputs">
                      {#each targetOutputEntry.entry.outputs as outItem (outItem.id)}
                        {@const basePair = findMatchingBaseOutput(
                          baseOutputItems,
                          outItem
                        )}
                        {@const diffResult = outputDiffs.byKey.get(
                          `${targetOutputEntry.runID}\0${outItem.id}`
                        )}
                        {#if basePair && diffResult}
                          <div class="eval-output-diff-pair">
                            {#if outItem.qualifier}
                              <div
                                class="compare-attempt-heading text-xs text-subtle tabular-nums"
                              >
                                {outItem.qualifier}
                              </div>
                            {/if}
                            <EvalInlineDiff
                              mode={compareTextMode}
                              diff={diffResult}
                              baseRun={{
                                name: baseOutputEntry.name,
                                isBase: true,
                                color: colorForRun(baseOutputEntry.runID),
                                trialLabel: outItem.qualifier,
                              }}
                              targetRun={{
                                name: targetOutputEntry.name,
                                isBase: false,
                                color: colorForRun(targetOutputEntry.runID),
                                trialLabel: outItem.qualifier,
                              }}
                              mono={diffResult.isStructured}
                              showSplitTrialLabel={false}
                              baseCopyText={attributeValueCopy(basePair.value)}
                              targetCopyText={attributeValueCopy(outItem.value)}
                              copyFieldLabel="output"
                            >
                              {#snippet fallbackContent()}
                                <AttributeValueView
                                  value={outItem.value}
                                  path={`output-${targetOutputEntry.runID}-${outItem.id}`}
                                  markdown={true}
                                />
                              {/snippet}
                            </EvalInlineDiff>
                          </div>
                        {:else}
                          <div
                            class="stacked-output-card"
                            style:--run-color={colorForRun(
                              targetOutputEntry.runID
                            )}
                          >
                            <div class="stacked-output-card__head">
                              <GraphColorPicker
                                scope={EVAL_COLOR_SCOPE}
                                identity={targetOutputEntry.runID}
                                label={`Colour for ${targetOutputEntry.name}`}
                                color={colorForRun(targetOutputEntry.runID)}
                                compact
                              />
                              {@render renderCompareCardTitle(
                                targetOutputEntry.name,
                                targetOutputEntry.modelLabel,
                                false,
                                'stacked-output-card__name',
                                outItem.qualifier
                              )}
                              <div class="stacked-output-card__copy">
                                <ValueCopyButton
                                  label={outItem.qualifier
                                    ? `${targetOutputEntry.name} ${outItem.qualifier} output`
                                    : `${targetOutputEntry.name} output`}
                                  tooltip={outItem.qualifier
                                    ? `Copy ${outItem.qualifier} output`
                                    : 'Copy output'}
                                  text={attributeValueCopy(outItem.value)}
                                  sourceKey={`${encodeURIComponent(targetOutputEntry.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(outItem.id)}`}
                                  contextual
                                />
                              </div>
                            </div>
                            <div class="stacked-output-card__body">
                              <AttributeValueView
                                value={outItem.value}
                                path={`output-${targetOutputEntry.runID}-${outItem.id}`}
                                markdown={true}
                              />
                            </div>
                          </div>
                        {/if}
                      {/each}
                    </div>
                  {/if}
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
                        showType={false}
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
                  <div
                    class="compare-step-tinted-list"
                    class:compare-read-pair={active.model.runs.length === 2}
                  >
                    {#each targetEntries as item (item.runID)}
                      <CompareStepTintedCard
                        runName={item.name}
                        isBase={item.isBase}
                        side={active.model.runs.length === 2
                          ? item.isBase
                            ? 'base'
                            : 'target'
                          : undefined}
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
                                jsonText={structuredValueText(
                                  group.sharedValue
                                )}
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
                      {@const pairing = metadataPairingByGroup.get(group.id)}
                      <div
                        class="detail-property__card"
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
                          {#if compareTextMode !== 'read' && pairing && pairing.canDiff}
                            <div class="compare-metadata-diff-list">
                              {#each pairing.entries as item (item.id)}
                                {#if item.kind === 'pair'}
                                  <div class="eval-output-diff-pair">
                                    {#if item.qualifier}
                                      <div
                                        class="compare-attempt-heading text-xs text-subtle tabular-nums"
                                      >
                                        {item.qualifier}
                                      </div>
                                    {/if}
                                    <EvalInlineDiff
                                      mode={compareTextMode}
                                      diff={item.diff}
                                      baseRun={{
                                        name: item.baseRow.label,
                                        isBase: true,
                                        color: colorForRun(item.baseRow.runID),
                                        trialLabel: item.qualifier,
                                      }}
                                      targetRun={{
                                        name: item.targetRow.label,
                                        isBase: false,
                                        color: colorForRun(
                                          item.targetRow.runID
                                        ),
                                        trialLabel: item.qualifier,
                                      }}
                                      mono={true}
                                      showSplitTrialLabel={false}
                                      baseCopyText={attributeValueCopy(
                                        item.baseRow.value
                                      )}
                                      targetCopyText={attributeValueCopy(
                                        item.targetRow.value
                                      )}
                                      copyFieldLabel={group.key}
                                      diffRegionPrefix={metaOrigin}
                                      identicalMessage={item.qualifier
                                        ? `${item.qualifier} · Identical to base`
                                        : 'Identical to base'}
                                    />
                                  </div>
                                {:else}
                                  <div
                                    class:compare-read-pair={active.model.runs
                                      .length === 2}
                                  >
                                    <CompareStepTintedCard
                                      runName={item.row.label}
                                      trialLabel={item.row.qualifier ?? null}
                                      isBase={item.row.isBase}
                                      side={active.model.runs.length === 2
                                        ? item.row.isBase
                                          ? 'base'
                                          : 'target'
                                        : undefined}
                                      color={colorForRun(item.row.runID)}
                                      fieldName={group.key}
                                      value={item.row.value}
                                      sourceKey={`${encodeURIComponent(item.row.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(item.id)}`}
                                      path={`${group.key}-${item.row.id}`}
                                    />
                                  </div>
                                {/if}
                              {/each}
                            </div>
                          {:else if pairing && (pairing.hasQualifiers || pairing.hasStructured)}
                            <div class="compare-step-tinted-list">
                              {#each pairing.entries as item (item.id)}
                                {#if item.kind === 'pair'}
                                  <div class="compare-read-pair">
                                    <CompareStepTintedCard
                                      runName={item.baseRow.label}
                                      trialLabel={item.qualifier}
                                      isBase={true}
                                      side="base"
                                      color={colorForRun(item.baseRow.runID)}
                                      fieldName={group.key}
                                      value={item.baseRow.value}
                                      sourceKey={`${encodeURIComponent(item.baseRow.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(item.baseRow.id)}`}
                                      path={`${group.key}-${item.baseRow.id}`}
                                    />
                                    <CompareStepTintedCard
                                      runName={item.targetRow.label}
                                      trialLabel={item.qualifier}
                                      isBase={false}
                                      side="target"
                                      color={colorForRun(item.targetRow.runID)}
                                      fieldName={group.key}
                                      value={item.targetRow.value}
                                      sourceKey={`${encodeURIComponent(item.targetRow.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(item.targetRow.id)}`}
                                      path={`${group.key}-${item.targetRow.id}`}
                                    />
                                  </div>
                                {:else if pairing.canDiff}
                                  <div class="compare-read-pair">
                                    <CompareStepTintedCard
                                      runName={item.row.label}
                                      trialLabel={item.row.qualifier ?? null}
                                      isBase={item.row.isBase}
                                      side={item.row.isBase ? 'base' : 'target'}
                                      color={colorForRun(item.row.runID)}
                                      fieldName={group.key}
                                      value={item.row.value}
                                      sourceKey={`${encodeURIComponent(item.row.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(item.row.id)}`}
                                      path={`${group.key}-${item.row.id}`}
                                    />
                                  </div>
                                {:else}
                                  <div
                                    class:compare-read-pair={active.model.runs
                                      .length === 2}
                                  >
                                    <CompareStepTintedCard
                                      runName={item.row.label}
                                      trialLabel={item.row.qualifier ?? null}
                                      isBase={item.row.isBase}
                                      side={active.model.runs.length === 2
                                        ? item.row.isBase
                                          ? 'base'
                                          : 'target'
                                        : undefined}
                                      color={colorForRun(item.row.runID)}
                                      fieldName={group.key}
                                      value={item.row.value}
                                      sourceKey={`${encodeURIComponent(item.row.runID)}:${encodeURIComponent(active.row.caseID)}:${encodeURIComponent(item.row.id)}`}
                                      path={`${group.key}-${item.row.id}`}
                                    />
                                  </div>
                                {/if}
                              {/each}
                            </div>
                          {:else}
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
                                      {mRow.label}{mRow.isBase &&
                                      !mRow.qualifier
                                        ? ' (base)'
                                        : ''}:{' '}
                                    </span>
                                    {#if mRow.qualifier}
                                      <span
                                        class="shrink-0 text-xs text-subtle"
                                      >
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
                          {/if}
                        </div>
                      </div>
                    {/if}
                  {/each}
                </div>
              {/if}
            </div>
          {/if}
        </div>
      </div>

      {#if hasSteps}
        <div
          class="eval-detail-tabbody eval-detail-tabbody--steps"
          hidden={resolvedTab !== 'steps'}
        >
          <EvalStepsBubble
            groups={stepsBubbleGroups}
            resetKey={`${active.model.baseRun.id}:${active.model.targetRuns[0]?.id ?? ''}:${active.row.caseID}:${activeRepeatOrdinal ?? 'all'}`}
            scrollResetNonce={stepsScrollResetNonce}
            textDiffMode={compareTextMode}
            jumpRequest={effectiveStepJump}
            {focusedStep}
            {matchedStepIDs}
            {hydratedStepPayloads}
            {onRequestStepDetail}
            onJumpApplied={handleJumpApplied}
            {onUserSelectStep}
            {onDisplayedStepChange}
            onHasComparableFieldsChange={hasComparable => {
              stepsHasComparableFields = hasComparable
            }}
          />
        </div>
      {/if}
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-compare-details {
    --eval-run-tint-pct: 6%;
    container: compare-detail / inline-size;
    @apply flex h-full min-h-0 min-w-0 flex-col overflow-hidden bg-base-100;
  }

  .eval-compare-details .header-icon-button.text-primary {
    color: var(--color-primary);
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
    :global(.pane-header .header-tab__count[aria-hidden='true']) {
    display: none;
  }

  .eval-compare-details :global(.pane-header--tabs .pane-header__top) {
    flex: 0 0 auto;
    min-width: fit-content;
  }

  .eval-compare-details
    :global(.pane-header--tabs .pane-header__tab-group--left) {
    margin-right: 0;
  }

  .eval-compare-details :global(.pane-header--tabs .pane-header__meta-row) {
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-compare-details :global(.pane-header--tabs .pane-header__metadata) {
    display: flex;
    min-width: 0;
    max-width: 100%;
    align-items: center;
  }

  .eval-detail-tabpanel {
    @apply flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden;
  }

  .eval-detail-tabbody {
    @apply min-h-0 min-w-0 flex-1;
  }

  .eval-detail-tabbody[hidden] {
    display: none;
  }

  .eval-detail-tabbody--result {
    @apply flex flex-col overflow-hidden;
  }

  .eval-detail-tabbody--result[hidden] {
    display: none;
  }

  .eval-compare-details__scroll {
    @apply min-h-0 min-w-0 flex-1 overflow-y-auto pb-2;
    scrollbar-width: thin;
  }

  .eval-detail-tabbody--steps {
    @apply flex flex-col overflow-hidden;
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

  .detail-property__group
    > .detail-property__header:is(:hover, :focus-within)
    > .output-header-actions
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .eval-output-diff-pair {
    @apply flex min-w-0 flex-col gap-1;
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
    min-width: 0;
    max-width: 100%;
    overflow: hidden;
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

  .compare-verdict__score--pass {
    color: var(--color-success);
  }

  .compare-verdict__score--warn {
    color: var(--color-warning);
  }

  .compare-verdict__score--fail {
    color: var(--color-error);
  }

  .grade-explanation {
    @apply m-0 text-sm;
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

  .compare-error-row:hover
    > .compare-error-row__head
    > .compare-error-row__copy
    > :global(.value-copy--contextual),
  .compare-error-row:focus-within
    > .compare-error-row__head
    > .compare-error-row__copy
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .compare-error-row__body {
    @apply min-w-0;
  }

  .compare-error-row__msg {
    @apply min-w-0 text-sm text-error;
    color: var(--color-error);
    line-height: 1.5;
  }

  .compare-step-tinted-list {
    @apply mt-1 flex flex-col gap-1.5;
  }

  .compare-metadata-diff-list {
    @apply mt-1.5 flex flex-col gap-2;
  }

  .stacked-outputs--attempts {
    @apply gap-3;
  }

  .compare-output-attempt {
    @apply flex min-w-0 flex-col gap-1;
  }

  .compare-attempt-heading {
    @apply leading-snug;
  }

  .compare-read-pair {
    @apply flex min-w-0 flex-col gap-2;
  }

  .compare-step-tinted-list > .compare-read-pair {
    gap: 0.375rem;
  }

  @container compare-detail (min-width: 560px) {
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

    .compare-read-pair > :global(.compare-step-tinted-card) {
      margin-inline: 0;
      max-width: 100%;
    }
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

  .stacked-output-card:hover
    > .stacked-output-card__head
    > .stacked-output-card__copy
    > :global(.value-copy--contextual),
  .stacked-output-card:focus-within
    > .stacked-output-card__head
    > .stacked-output-card__copy
    > :global(.value-copy--contextual) {
    opacity: 1;
    pointer-events: auto;
  }

  .stacked-output-card__body {
    @apply min-w-0 text-base-content;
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
</style>
