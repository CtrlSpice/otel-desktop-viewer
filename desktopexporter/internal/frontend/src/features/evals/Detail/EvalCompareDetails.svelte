<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowDown01Icon, PaintBucketIcon } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ValueCopyButton from '@/components/shared/ValueCopyButton.svelte'
  import DetailProperty from '@/components/shared/Detail/DetailProperty.svelte'
  import AttributeValueView from '@/components/shared/Detail/AttributeValue.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import GraphColorPicker from '@/components/shared/Visuals/GraphColorPicker.svelte'
  import {
    createPopoverID,
    setupAnchorPopover,
  } from '@/components/shared/utils/anchor-popover'
  import {
    attributeValueCopy,
    structuredValueText,
  } from '@/components/shared/Detail/detail-value'
  import { themeSignal } from '@/state/theme.svelte'
  import '../eval-steps.css'
  import type { AttributeValue } from '@/types/api-types'
  import type { EvalCase, EvalResult } from '@/types/eval-types'
  import {
    evalRunDisplayName,
    evalRunDisplayNames,
    evalRunModelQualifier,
    formatCompareRunTitle,
  } from '../eval-format'
  import { atomicTraceRef, type EvalTraceRef } from '../eval-steps'
  import CompareStepTintedCard from './CompareStepTintedCard.svelte'
  import SharedPromptValue from './SharedPromptValue.svelte'
  import StepTraceLink from '../StepTraceLink.svelte'
  import EvalAnnotationRows from './EvalAnnotationRows.svelte'
  import {
    resolveCaseAnnotationTarget,
    type EvalAnnotationDraftTarget,
    type EvalAnnotationHandlers,
    type EvalAnnotationTargetStatus,
  } from '../eval-annotations'
  import {
    compareCaseRowID,
    defaultEvalRunColor,
    formatScoreDelta,
    numericCellScore,
    resolveCompareTargetRunID,
    resolveEvalColorTarget,
    scopeEvalCompareModel,
    type EvalCompareCaseEntry,
    type EvalCompareModel,
    type EvalCompareOutputItem,
    type EvalCompareRow,
    type EvalDeltaBadge,
  } from '../eval-compare'
  import {
    computeResultGraderCellWithDot,
    type EvalGraderCell,
  } from '../eval-tree'
  import {
    buildEvalCompareStoredMetadata,
    compareCardSelect,
    isPresentAttributeValue,
    splitSharedCasePromptPrefix,
    type EvalCompareMetadataGroup,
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
  import CompareDetailRunPicker, {
    type CompareDetailRunOption,
  } from './CompareDetailRunPicker.svelte'

  type CompareDetailState = {
    readonly fullModel: EvalCompareModel
    readonly fullRow: EvalCompareRow
    readonly model: EvalCompareModel
    readonly row: EvalCompareRow
    readonly repeatOrdinal: number | null
  }

  type CompareCardSelectionTarget = {
    readonly caseID: string
    readonly runID: string
    readonly repeatOrdinal: number | null
  }

  type Props = {
    model: EvalCompareModel | null
    row: EvalCompareRow | null
    compareRuns?: readonly CompareDetailRunOption[]
    activeTargetRunID?: string | null
    selectedRepeatOrdinal?: number | null
    showRunBackdrops?: boolean
    runColors: ReadonlyMap<string, string>
    runDisplayNames?: ReadonlyMap<string, string>
    fallbackIdentityNames?: ReadonlyMap<string, string | null>
    loading?: boolean
    error?: string | null
    annotations?: EvalAnnotationHandlers
    onRetry?: () => void
    onSelectComparedRun?: (target: CompareCardSelectionTarget) => void
    onSelectTargetRun?: (targetRunID: string) => void
  }

  let {
    model,
    row,
    compareRuns,
    activeTargetRunID = null,
    selectedRepeatOrdinal = null,
    showRunBackdrops = $bindable(true),
    runColors,
    runDisplayNames: providedRunDisplayNames,
    fallbackIdentityNames,
    loading = false,
    error = null,
    annotations,
    onRetry,
    onSelectComparedRun,
    onSelectTargetRun,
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
      return {
        fullModel: nextModel,
        fullRow: nextRow,
        model: nextModel,
        row: nextRow,
        repeatOrdinal,
      }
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
    return {
      fullModel: nextModel,
      fullRow: nextRow,
      model: scopedModel,
      row: scopedRow,
      repeatOrdinal,
    }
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

  const trialPopoverID = createPopoverID('eval-compare-trial-picker')
  let trialTrigger = $state<HTMLButtonElement>()
  let trialPopover = $state<HTMLDivElement>()
  let trialOpen = $state(false)
  let manualTrialOrdinal = $state<number | null>(null)
  let lastTrialScopeKey = $state<string | null>(null)

  const trialScopeKey = $derived(
    displayedState
      ? `${displayedState.row.caseID}\0${displayedState.row.compareKey}`
      : null
  )

  $effect.pre(() => {
    if (trialScopeKey !== lastTrialScopeKey) {
      lastTrialScopeKey = trialScopeKey
      manualTrialOrdinal = null
    }
  })

  const availableTrialOrdinals = $derived.by((): readonly number[] => {
    const current = displayedState
    if (!current) return []
    const ordinals = new Set<number>()
    for (const run of current.model.runs) {
      const entry = current.row.entriesByRunID.get(run.id)
      if (!entry || entry.evalCase.results.length <= 1) continue
      for (let idx = 0; idx < entry.evalCase.results.length; idx++) {
        const res = entry.evalCase.results[idx]!
        ordinals.add((res.repeatIndex ?? idx) + 1)
      }
    }
    return [...ordinals].sort((a, b) => a - b)
  })

  const isMultiTrialPair = $derived(availableTrialOrdinals.length > 0)

  const activeTrialOrdinal = $derived.by((): number | null => {
    if (!isMultiTrialPair) return null
    if (
      manualTrialOrdinal !== null &&
      availableTrialOrdinals.includes(manualTrialOrdinal)
    ) {
      return manualTrialOrdinal
    }
    const propOrdinal = displayedState?.repeatOrdinal ?? null
    if (propOrdinal !== null && availableTrialOrdinals.includes(propOrdinal)) {
      return propOrdinal
    }
    return availableTrialOrdinals[0] ?? null
  })

  $effect(() => {
    if (!isMultiTrialPair || !trialTrigger || !trialPopover) {
      trialOpen = false
      return
    }
    const currentPopover = trialPopover
    const cleanupAnchor = setupAnchorPopover({
      trigger: trialTrigger,
      popover: currentPopover,
      anchor: 'inward',
      onOpenChange: value => {
        trialOpen = value
        if (value) {
          currentPopover
            .querySelector<HTMLButtonElement>(
              '[aria-pressed="true"], [aria-checked="true"]'
            )
            ?.focus({ preventScroll: true })
        }
      },
    })
    return () => {
      cleanupAnchor()
    }
  })

  function closeTrialPicker() {
    trialPopover?.hidePopover()
    trialTrigger?.focus({ preventScroll: true })
  }

  function toggleTrialMenu(event: MouseEvent) {
    event.preventDefault()
    trialPopover?.togglePopover()
  }

  function cardSelectAction(
    caseID: string,
    runID: string,
    repeatOrdinal: number | null
  ): (() => void) | undefined {
    const handler = onSelectComparedRun
    if (!handler) return undefined
    return () => handler({ caseID, runID, repeatOrdinal })
  }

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
    targetModel: EvalCompareModel,
    targetRow: EvalCompareRow,
    repeatOrdinal: number | null,
    runID: string,
    graderName: string
  ): CompareGraderDisplay {
    const entry = targetRow.entriesByRunID.get(runID)
    if (!entry) {
      return {
        cell: undefined,
        explanation: null,
        delta: null,
        traceRef: null,
        emptyLabel: 'Not in run',
      }
    }
    if (repeatOrdinal === null) {
      return {
        cell: entry.graderCells.get(graderName),
        explanation:
          entry.evalCase.results.length > 1
            ? null
            : (entry.graderExplanations.get(graderName) ?? null),
        delta: entry.graderDeltas.get(graderName) ?? null,
        traceRef: entry.graderTraceRefs.get(graderName) ?? null,
        emptyLabel: 'No grade',
      }
    }
    const res = resolveEntryRepeatResult(entry, repeatOrdinal)
    if (!res) {
      return {
        cell: undefined,
        explanation: null,
        delta: null,
        traceRef: null,
        emptyLabel: 'No grade',
      }
    }
    const isBase = runID === targetModel.baseRun.id
    const isPrimary = graderName === targetModel.primaryGraderName
    const hasPassRule =
      targetModel.passRuleByRunID.get(runID)?.get(graderName) ?? false
    const cell = computeResultGraderCellWithDot(
      res,
      graderName,
      isPrimary,
      hasPassRule
    )
    const grade = res.grades.find(g => g.name === graderName)
    let delta: EvalDeltaBadge | null = null
    if (!isBase) {
      const baseEntry = targetRow.entriesByRunID.get(targetModel.baseRun.id)
      const baseRes = resolveEntryRepeatResult(baseEntry, repeatOrdinal)
      if (baseRes) {
        const baseHasPassRule =
          targetModel.passRuleByRunID
            .get(targetModel.baseRun.id)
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
      displayedState?.fullModel.runs.find(r => r.id === runID)?.model ?? null
    return (
      runColors.get(runID) ??
      defaultEvalRunColor(runID, themeSignal.value, runModel)
    )
  }

  let runDisplayNames = $derived.by(() => {
    if (!displayedState) return new Map<string, string>()
    const localNames = evalRunDisplayNames(displayedState.fullModel.runs)
    if (!providedRunDisplayNames || providedRunDisplayNames.size === 0) {
      return localNames
    }
    const merged = new Map(localNames)
    for (const run of displayedState.fullModel.runs) {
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

  function colorTargetForRun(runID: string, fallbackDisplayName: string) {
    const run = displayedState?.fullModel.runs.find(
      candidate => candidate.id === runID
    )
    return resolveEvalColorTarget({
      runID,
      model: run?.model ?? null,
      fallbackIdentityName: fallbackIdentityNames?.get(runID) ?? null,
      displayName: run ? labelForRun(run) : fallbackDisplayName,
    })
  }

  let erroredRuns = $derived.by(() => {
    const current = displayedState
    const trialOrdinal = activeTrialOrdinal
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
      if (trialOrdinal !== null) {
        const scopedRes = resolveEntryRepeatResult(entry, trialOrdinal)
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
    const trialOrdinal = activeTrialOrdinal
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
      if (trialOrdinal !== null) {
        const scopedRes = resolveEntryRepeatResult(rawEntry, trialOrdinal)
        if (!scopedRes) continue
        if (rawEntry.evalCase.results.length > 1) {
          const expectedQualifier = `Trial ${trialOrdinal}`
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

  let panelEl = $state<HTMLDivElement | null>(null)

  const activeRepeatOrdinal = $derived(activeTrialOrdinal)
  const resultScrollScopeKey = $derived(
    displayedState
      ? `${diffScopeKey ?? ''}\0${activeTrialOrdinal ?? 'all'}`
      : null
  )
  let lastResultScrollScopeKey = $state<string | null>(
    untrack(() => resultScrollScopeKey)
  )

  $effect(() => {
    if (resultScrollScopeKey !== lastResultScrollScopeKey) {
      lastResultScrollScopeKey = resultScrollScopeKey
      const disclosure = panelEl?.querySelector<HTMLElement>(
        '.detail-bubble__disclosure'
      )
      if (disclosure) disclosure.scrollTop = 0
    }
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
    const trialOrdinal = activeTrialOrdinal
    if (!current) return []
    const inputs = current.model.runs.map(run => {
      const entry = current.row.entriesByRunID.get(run.id)
      const scopedRes =
        trialOrdinal !== null
          ? resolveEntryRepeatResult(entry, trialOrdinal)
          : null
      const evalCase = entry
        ? trialOrdinal !== null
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
      hasComparableMetadataDiffs
  )

  const compareTextMode = $derived<DiffMode>(
    hasComparableTextFields ? (manualTextMode ?? 'read') : 'read'
  )

  const active = $derived(displayedState)

  const pickerRunOptions = $derived.by(
    (): readonly CompareDetailRunOption[] => {
      if (compareRuns && compareRuns.length >= 2) return compareRuns
      const sourceModel =
        model && model.runs.length >= 2 ? model : active?.fullModel
      if (!sourceModel || sourceModel.runs.length < 2) return []
      const sourceRow = row ?? active?.fullRow ?? null
      const sourceNames = evalRunDisplayNames(sourceModel.runs)
      return sourceModel.runs.map(run => {
        const label =
          providedRunDisplayNames?.get(run.id) ??
          sourceNames.get(run.id) ??
          evalRunDisplayName(run)
        const color =
          runColors.get(run.id) ??
          defaultEvalRunColor(run.id, themeSignal.value, run.model)
        return {
          id: run.id,
          label,
          color,
          isBase: run.id === sourceModel.baseRun.id,
          disabled: sourceRow ? !sourceRow.entriesByRunID.has(run.id) : false,
        }
      })
    }
  )

  const pickerActiveTargetRunID = $derived(
    active?.model.targetRuns[0]?.id ??
      (activeTargetRunID &&
      pickerRunOptions.some(opt => !opt.isBase && opt.id === activeTargetRunID)
        ? activeTargetRunID
        : pickerRunOptions.find(opt => !opt.isBase)?.id) ??
      null
  )

  const compareAnnotationTarget = $derived(
    active
      ? resolveCaseAnnotationTarget(active.fullModel.baseRun.dataset, {
          id: active.fullRow.caseID,
          sourceCaseID: active.fullRow.sourceCaseID,
          compareKey: active.fullRow.compareKey,
        })
      : null
  )
  const hasCompareResultsBody = $derived(
    active
      ? active.fullModel.graders.length > 0 ||
          active.model.graders.length > 0 ||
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
  {@const onSelect = cardSelectAction(caseID, item.runID, activeRepeatOrdinal)}
  {@const colorTarget = colorTargetForRun(item.runID, item.name)}
  <div
    class="stacked-output-card"
    data-is-base={item.isBase ? 'true' : 'false'}
    data-compare-side={side ?? undefined}
    data-clickable={onSelect ? 'true' : undefined}
    style:--run-color={colorForRun(item.runID)}
    use:compareCardSelect={onSelect}
  >
    <div class="stacked-output-card__head">
      <GraphColorPicker
        scope={colorTarget.scope}
        identity={colorTarget.identity}
        label={colorTarget.label}
        color={colorForRun(item.runID)}
        compact
        anchor="inward"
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
  bind:this={panelEl}
  class="eval-compare-details"
  class:eval-compare-details--plain={!showRunBackdrops}
  data-empty-results={!hasCompareTopBody ? 'true' : undefined}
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
    {#snippet compareHeaderPicker()}
      {#if pickerActiveTargetRunID && pickerRunOptions.length >= 2}
        <CompareDetailRunPicker
          mode="compare"
          activeTargetRunID={pickerActiveTargetRunID}
          options={pickerRunOptions}
          onSelectTargetRun={targetRunID => onSelectTargetRun?.(targetRunID)}
        />
      {/if}
    {/snippet}

    {#snippet compareGraderGroup(
      targetModel: EvalCompareModel,
      targetRow: EvalCompareRow,
      graderName: string,
      repeatOrdinal: number | null,
      groupLabel: string
    )}
      <div class="detail-property__group" role="group" aria-label={groupLabel}>
        <div class="detail-property__header">
          <div class="detail-property__heading">
            <span class="detail-property__key">{graderName}</span>
          </div>
        </div>
        <div class="compare-grade-list">
          {#each targetModel.runs as run (run.id)}
            {@const isBase = run.id === targetModel.baseRun.id}
            {@const runLabel = labelForRun(run)}
            {@const modelLabel = evalRunModelQualifier(run)}
            {@const gradeDisplay = resolveCompareGraderDisplay(
              targetModel,
              targetRow,
              repeatOrdinal,
              run.id,
              graderName
            )}
            {@const cell = gradeDisplay.cell}
            {@const explanation = gradeDisplay.explanation}
            {@const delta = gradeDisplay.delta}
            {@const graderTraceRef = gradeDisplay.traceRef}
            {@const gradeSelect = cardSelectAction(
              targetRow.caseID,
              run.id,
              repeatOrdinal
            )}
            {@const colorTarget = colorTargetForRun(run.id, runLabel)}
            <div
              class="compare-grade-item"
              data-is-base={isBase ? 'true' : 'false'}
              data-clickable={gradeSelect ? 'true' : undefined}
              style:--run-color={colorForRun(run.id)}
              use:compareCardSelect={gradeSelect}
            >
              <div class="compare-grade-head">
                <GraphColorPicker
                  scope={colorTarget.scope}
                  identity={colorTarget.identity}
                  label={colorTarget.label}
                  color={colorForRun(run.id)}
                  compact
                  anchor="inward"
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
                      class:compare-verdict__score--pass={cell.dot === 'pass'}
                      class:compare-verdict__score--warn={cell.dot === 'warn'}
                      class:compare-verdict__score--fail={cell.dot === 'fail'}
                    >
                      <span>
                        {cell.valueText}{#if cell.qualifier}{cell.valueText
                            ? ` ${cell.qualifier}`
                            : cell.qualifier}{/if}
                      </span>
                    </span>
                  {/if}
                  {#if !isBase && delta}
                    <span class="delta-badge delta-badge--{delta.tone}">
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
    {/snippet}

    {#snippet compareErrorMessagesSection()}
      {#if erroredRuns.length > 0 && active}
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
              {@const errSelect = cardSelectAction(
                active.row.caseID,
                errRun.runID,
                activeRepeatOrdinal
              )}
              {@const colorTarget = colorTargetForRun(
                errRun.runID,
                errRun.name
              )}
              <div
                class="compare-error-row"
                data-is-base={errRun.isBase ? 'true' : 'false'}
                data-compare-side={active.model.runs.length === 2
                  ? errRun.isBase
                    ? 'base'
                    : 'target'
                  : undefined}
                data-clickable={errSelect ? 'true' : undefined}
                style:--run-color={colorForRun(errRun.runID)}
                use:compareCardSelect={errSelect}
              >
                <div class="compare-error-row__head">
                  <GraphColorPicker
                    scope={colorTarget.scope}
                    identity={colorTarget.identity}
                    label={colorTarget.label}
                    color={colorForRun(errRun.runID)}
                    compact
                    anchor="inward"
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
                      <div class="text-sm text-error whitespace-pre-wrap">
                        {msg}
                      </div>
                    </div>
                  </div>
                {/each}
              </div>
            {/each}
          </div>
        </div>
      {/if}
    {/snippet}

    {#snippet compareOutputComparisonSection()}
      {#if outputEntries.length > 0 && active}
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
                  {@const fallbackOutSelect = cardSelectAction(
                    active.row.caseID,
                    targetOutputEntry.runID,
                    activeRepeatOrdinal
                  )}
                  {@const colorTarget = colorTargetForRun(
                    targetOutputEntry.runID,
                    targetOutputEntry.name
                  )}
                  <div
                    class="stacked-output-card"
                    data-is-base="false"
                    data-clickable={fallbackOutSelect ? 'true' : undefined}
                    style:--run-color={colorForRun(targetOutputEntry.runID)}
                    use:compareCardSelect={fallbackOutSelect}
                  >
                    <div class="stacked-output-card__head">
                      <GraphColorPicker
                        scope={colorTarget.scope}
                        identity={colorTarget.identity}
                        label={colorTarget.label}
                        color={colorForRun(targetOutputEntry.runID)}
                        compact
                        anchor="inward"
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

    {#snippet compareResultsSection()}
      <DetailBubble
        label="Results"
        layoutKey="Results"
        titleAction={pickerActiveTargetRunID && pickerRunOptions.length >= 2
          ? compareHeaderPicker
          : undefined}
        action={compareHeaderActions}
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

        {#if hasCompareResultsBody}
          <div class="eval-compare-details__results">
            {#if active.fullModel.graders.length > 0}
              <div class="eval-compare-details__section">
                {#each active.fullModel.graders as graderName (graderName)}
                  {@render compareGraderGroup(
                    active.fullModel,
                    active.fullRow,
                    graderName,
                    null,
                    `${graderName} comparison`
                  )}
                {/each}
              </div>
            {/if}

            {#if isMultiTrialPair && activeTrialOrdinal !== null}
              <div class="compare-trial-bar">
                <button
                  bind:this={trialTrigger}
                  type="button"
                  class="eval-detail-run-picker__trigger"
                  aria-label="Selected trial for comparison"
                  aria-expanded={trialOpen}
                  aria-controls={trialPopoverID}
                  onclick={toggleTrialMenu}
                >
                  <span class="eval-detail-run-picker__name tabular-nums">
                    Trial {activeTrialOrdinal}
                  </span>
                  <HugeiconsIcon
                    icon={ArrowDown01Icon}
                    size={13}
                    strokeWidth={1.75}
                    class="popover-indicator shrink-0 {trialOpen
                      ? 'popover-indicator--open'
                      : ''}"
                    aria-hidden="true"
                  />
                </button>
                <div
                  bind:this={trialPopover}
                  id={trialPopoverID}
                  popover="auto"
                  role="group"
                  aria-label="Comparison trial options"
                  class="anchor-popover anchor-popover--anchored filter-popover eval-detail-run-picker__popover"
                >
                  <div class="eval-detail-run-picker__menu">
                    <div class="filter-options eval-detail-run-picker__options">
                      {#each availableTrialOrdinals as ordinal (ordinal)}
                        <FilterOption
                          label={`Trial ${ordinal}`}
                          selected={ordinal === activeTrialOrdinal}
                          onclick={() => {
                            manualTrialOrdinal = ordinal
                            closeTrialPicker()
                          }}
                        >
                          <span class="min-w-0 flex-1 truncate tabular-nums">
                            Trial {ordinal}
                          </span>
                        </FilterOption>
                      {/each}
                    </div>
                  </div>
                </div>
              </div>

              {#if active.model.graders.length > 0}
                <div class="eval-compare-details__section">
                  {#each active.model.graders as graderName (graderName)}
                    {@render compareGraderGroup(
                      active.model,
                      active.row,
                      graderName,
                      activeTrialOrdinal,
                      `${graderName} trial ${activeTrialOrdinal} comparison`
                    )}
                  {/each}
                </div>
              {/if}

              {@render compareErrorMessagesSection()}
              {@render compareOutputComparisonSection()}
            {:else}
              {@render compareErrorMessagesSection()}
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
                        clampValue={false}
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
                        onSelect={cardSelectAction(
                          active.row.caseID,
                          item.runID,
                          activeRepeatOrdinal
                        )}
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

            {#if !isMultiTrialPair}
              {@render compareOutputComparisonSection()}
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
                      clampValue={false}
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
                      onSelect={cardSelectAction(
                        active.row.caseID,
                        item.runID,
                        activeRepeatOrdinal
                      )}
                    />
                  {/each}
                </div>
              </div>
            {/if}

            {#if compareAnnotationTarget && active}
              {@const annState = resolveAnnotationStatus(
                compareAnnotationTarget,
                active.fullRow.localTags,
                active.fullRow.localNote
              )}
              {@const runCount = active.fullModel.runs.length}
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
                              jsonText={structuredValueText(group.sharedValue)}
                              showType={false}
                              clampValue={false}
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
                                      color: colorForRun(item.targetRow.runID),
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
                                    onSelect={cardSelectAction(
                                      active.row.caseID,
                                      item.row.runID,
                                      activeRepeatOrdinal
                                    )}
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
                                    onSelect={cardSelectAction(
                                      active.row.caseID,
                                      item.baseRow.runID,
                                      activeRepeatOrdinal
                                    )}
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
                                    onSelect={cardSelectAction(
                                      active.row.caseID,
                                      item.targetRow.runID,
                                      activeRepeatOrdinal
                                    )}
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
                                    onSelect={cardSelectAction(
                                      active.row.caseID,
                                      item.row.runID,
                                      activeRepeatOrdinal
                                    )}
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
                                    onSelect={cardSelectAction(
                                      active.row.caseID,
                                      item.row.runID,
                                      activeRepeatOrdinal
                                    )}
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
                                    {mRow.label}{mRow.isBase && !mRow.qualifier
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
      </DetailBubble>
    {/snippet}
    <DetailStack
      label="Evaluation comparison details"
      storageKey="eval-compare-detail-section-sizes"
      sections={[{ id: 'results', content: compareResultsSection }]}
    />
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

  .eval-compare-details__results {
    @apply flex min-w-0 flex-col gap-1 pt-1;
  }

  .compare-trial-bar {
    @apply flex items-center gap-2;
    padding-inline: var(--pane-inline-inset);
    padding-block: 0.25rem;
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

  .compare-grade-item[data-clickable='true'],
  .stacked-output-card[data-clickable='true'],
  .compare-error-row[data-clickable='true'] {
    cursor: pointer;
  }

  .compare-grade-item[data-is-base='true'],
  .stacked-output-card[data-is-base='true'],
  .compare-error-row[data-is-base='true'] {
    --eval-run-tint-pct: 3.5%;
  }

  .compare-grade-item[data-is-base='false'],
  .stacked-output-card[data-is-base='false'],
  .compare-error-row[data-is-base='false'] {
    --eval-run-tint-pct: 7.5%;
  }

  :global(html[data-color-scheme='light'])
    :is(
      .compare-grade-item[data-is-base='true'],
      .stacked-output-card[data-is-base='true'],
      .compare-error-row[data-is-base='true']
    ) {
    --eval-run-tint-pct: 3%;
  }

  :global(html[data-color-scheme='light'])
    :is(
      .compare-grade-item[data-is-base='false'],
      .stacked-output-card[data-is-base='false'],
      .compare-error-row[data-is-base='false']
    ) {
    --eval-run-tint-pct: 6.25%;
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
