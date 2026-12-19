<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Cancel01Icon,
    FilterIcon,
    GitCompareIcon,
    Tag01Icon,
  } from '@hugeicons/core-free-icons'
  import { QuestionMarkIcon } from '@/icons'
  import PaneHeader from '@/components/shared/Layout/WorkspaceHeader.svelte'
  import ErrorNavigationBadge from '@/components/shared/Cards/ErrorNavigationBadge.svelte'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import ResizableTable, {
    type ResizableTableColumn,
  } from '@/components/shared/Tables/ResizableTable.svelte'
  import TableColumnsPicker from '@/components/shared/Tables/TableColumnsPicker.svelte'
  import TableSortButton from '@/components/shared/Tables/TableSortButton.svelte'
  import TableColumnHeading from '@/components/shared/Tables/TableColumnHeading.svelte'
  import { selectableTableRow } from '@/components/shared/Tables/selectable-table-row'
  import { escapeForSelector } from '@/components/shared/Tables/table-keyboard-nav'
  import TreeRowIdentity from '@/components/shared/Tree/TreeRowIdentity.svelte'
  import ValueSyntax from '@/components/shared/Code/ValueSyntax.svelte'
  import { compactValueTokens } from '@/components/shared/Detail/detail-value'
  import { themeSignal } from '@/state/theme.svelte'
  import type {
    EvalRunDetail,
    EvalStep,
    EvalStepErrorFacets,
  } from '@/types/eval-types'
  import { evalRunDisplayName, formatCompareRunTitle } from './eval-format'
  import OverviewCompareBasePicker, {
    type OverviewCompareBaseOption,
  } from './OverviewCompareBasePicker.svelte'
  import StepsBarcode from './StepsBarcode.svelte'
  import StepsAggregateBar from './StepsAggregateBar.svelte'
  import WaterfallTimeRuler from '@/features/traces/Waterfall/WaterfallTimeRuler.svelte'
  import WaterfallTimeGuides from '@/features/traces/Waterfall/WaterfallTimeGuides.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import EvalFamilyIcon from './EvalFamilyIcon.svelte'
  import StepTraceLink from './StepTraceLink.svelte'
  import {
    buildCombinedErrorTicks,
    buildPhaseErrorTicks,
    computeStepsRulerAxis,
    findClosestVisibleStepID,
    findFirstFailedResultAndTurn,
    isEvalStepFailed,
    resolveAncestorTurnIDs,
    resolvePrimaryFailedChildStepID,
    resolveTargetTurnStep,
    type CombinedErrorTickPart,
    type EvalFocusFailedStepTarget,
    type EvalFocusedStep,
    type StepsAggregateSegment,
  } from './eval-steps'
  import {
    buildResultErrorTickOptions,
    collectMatchedStepIDs,
    collectMatchingCompareKeys,
    collectUnhydratedStepErrorInfo,
    evalStepToolKey,
    formatErrorPatternFacetTitle,
    formatToolErrorFacetTitle,
    hasActiveStepErrorFilter,
    resolveCompareFilterFocus,
    type EvalStepErrorSelection,
  } from './eval-step-error-filters'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'
  import {
    buildRowColumnSpans,
    computeTreeAriaPositions,
    defaultEvalTreeSortDirection,
    evalColumnOverrideToken,
    resolveTreeRowKeyAction,
    resultHasStepError,
    resultStepCount,
    resultTurnCount,
    type EvalGraderCell,
    type EvalTextCell,
  } from './eval-tree'
  import {
    buildEvalCompareColumnCatalog,
    buildEvalCompareTreeRows,
    buildEvalComparison,
    caseIDFromCompareRowID,
    compareCaseOutcomeCategory,
    compareCaseRowID,
    compareCaseStatus,
    compareColumnOptionsForPicker,
    compareRepeatRowID,
    compareRowTopLevelStepCount,
    compareRunRowID,
    compareStepRowID,
    countCompareOutcomes,
    defaultEvalCompareTreeSort,
    defaultEvalRunColor,
    filterEvalCompareRows,
    parseCompareRowID,
    sortEvalCompareTreeCases,
    type EvalCompareCaseEntry,
    type EvalCompareColumnDef,
    type EvalCompareGraderTone,
    type EvalCompareOutcomeCategory,
    type EvalCompareSort,
    type EvalCompareTreeRow,
  } from './eval-compare'
  import {
    collectCompareStoredFacets,
    collectLocalAnnotationFacets,
  } from './eval-annotations'
  import EvalTreeFilterSections from './EvalTreeFilterSections.svelte'
  import {
    compareCollapseScope,
    getEvalCollapseState,
    setEvalCollapseState,
    type EvalTreeCollapseState,
  } from './eval-collapse-store'

  const OUTCOME_OPTIONS: readonly {
    readonly id: EvalCompareOutcomeCategory
    readonly label: string
  }[] = [
    { id: 'regressed', label: 'Regressed' },
    { id: 'improved', label: 'Improved' },
    { id: 'all_failed', label: 'All failed' },
    { id: 'all_passed', label: 'All passed' },
  ]

  export type EvalCompareRunError = {
    readonly runID: string
    readonly label: string
    readonly error: string
  }

  export type EvalCompareRevealSelectionRequest = {
    readonly nonce: number
    readonly caseID: string
    readonly runID: string | null
    readonly repeatOrdinal: number | null
  }

  type Props = {
    baseRun: EvalRunDetail
    baseDisplayName?: string
    runDisplayNames?: ReadonlyMap<string, string>
    targetRuns: readonly EvalRunDetail[]
    runColors: ReadonlyMap<string, string>
    activeTargetRunID?: string | null
    baseOptions?: readonly OverviewCompareBaseOption[]
    onChangeBase?: (runID: string) => void
    hoveredRunID?: string | null
    onHoverRunChange?: (runID: string | null) => void
    selectedRowID?: string | null
    revealSelectionRequest?: EvalCompareRevealSelectionRequest | null
    pendingTargets?: boolean
    hasActiveSearch?: boolean
    compareErrors?: readonly EvalCompareRunError[]
    stepErrorFacets?: EvalStepErrorFacets | null
    stepErrorFacetsError?: string | null
    disabledDefaultColumnIDs?: SvelteSet<string>
    enabledOptionalColumnIDs?: SvelteSet<string>
    onColumnOverridesChange?: () => void
    onRetryStepErrorFacets?: () => void
    onRetryCompareRun?: (runID: string) => void
    onRemoveCompareRun?: (runID: string) => void
    onRequestCaseSteps?: (runID: string, caseID: string) => void
    onExpandAllSteps?: (
      pairs: readonly { readonly runID: string; readonly caseID: string }[]
    ) => void
    onFilterFocus?: (target: EvalFocusedStep | null) => void
    onFocusFailedStep?: (target: EvalFocusFailedStepTarget | null) => void
    onStepErrorSelectionChange?: (selection: EvalStepErrorSelection) => void
    onExitCompare?: () => void
  }

  let {
    baseRun: incomingBase,
    baseDisplayName,
    runDisplayNames,
    targetRuns,
    runColors,
    activeTargetRunID: _activeTargetRunID = null,
    baseOptions,
    onChangeBase,
    hoveredRunID = null,
    onHoverRunChange,
    selectedRowID = $bindable<string | null>(null),
    revealSelectionRequest = null,
    pendingTargets = false,
    hasActiveSearch = false,
    compareErrors = [],
    stepErrorFacets = null,
    stepErrorFacetsError = null,
    disabledDefaultColumnIDs: providedDisabledDefaultColumnIDs,
    enabledOptionalColumnIDs: providedEnabledOptionalColumnIDs,
    onColumnOverridesChange,
    onRetryStepErrorFacets,
    onRetryCompareRun,
    onRemoveCompareRun,
    onRequestCaseSteps,
    onExpandAllSteps,
    onFilterFocus,
    onFocusFailedStep,
    onStepErrorSelectionChange,
    onExitCompare,
  }: Props = $props()

  // Retain the last valid base run across outgoing branch teardown when the
  // persistent workspace header evaluates before main unmounts this tree.
  let retainedBase = $state.raw<EvalRunDetail>(untrack(() => incomingBase))
  $effect.pre(() => {
    if (incomingBase) retainedBase = incomingBase
  })
  let baseRun = $derived(incomingBase ?? retainedBase)

  type CaseHydrationSnapshot = {
    readonly sig: string
    readonly hydrated: boolean
  }

  function entryNeedsStepHydration(entry: EvalCompareCaseEntry): boolean {
    return (
      (entry.stepCount > 0 ||
        entry.evalCase.results.some(res => resultStepCount(res) > 0)) &&
      (entry.steps.length === 0 ||
        entry.evalCase.results.some(
          res => res.steps.length === 0 && resultStepCount(res) > 0
        ))
    )
  }

  function entryHydrationSnapshot(
    entry: EvalCompareCaseEntry
  ): CaseHydrationSnapshot {
    return {
      sig: entry.evalCase.results
        .map(res => `${encodeURIComponent(res.id)}:${resultStepCount(res)}`)
        .join(','),
      hydrated: !entryNeedsStepHydration(entry),
    }
  }

  let hostEl = $state<HTMLDivElement | null>(null)
  let userSort = $state<EvalCompareSort | null>(null)
  let lastBaseID = $state<string | null>(null)
  let lastCompareSnapshots = new Map<string, CaseHydrationSnapshot>()
  let stepFocusSeq = 0

  type PendingCompareBarcodeReveal = {
    readonly caseID: string
    readonly evalCaseID: string
    readonly runID: string
    readonly resultID: string | null
    readonly targetIndex: number
    readonly stepID?: string
    readonly preferFailedStep?: boolean
    readonly focusFailedTool?: boolean
  }

  let pendingBarcodeReveal = $state.raw<PendingCompareBarcodeReveal | null>(
    null
  )

  const EMPTY_INNER_KEYS: ReadonlySet<string> = new Set()
  const collapsedStepKeys = new SvelteSet<string>()
  const selectedOutcomes = new SvelteSet<EvalCompareOutcomeCategory>()
  const selectedLocalTags = new SvelteSet<string>()
  let filterHasNote = $state(false)
  let filterUntagged = $state(false)
  const selectedStoredFacets = new SvelteSet<string>()
  const selectedToolKeys = new SvelteSet<string>()
  const selectedPatternKeys = new SvelteSet<string>()
  let toolSearch = $state('')
  let patternSearch = $state('')
  let filterOpenNonce = $state(0)
  const localDisabledDefaultColumnIDs = new SvelteSet<string>()
  const localEnabledOptionalColumnIDs = new SvelteSet<string>()
  let disabledDefaultColumnIDs = $derived(
    providedDisabledDefaultColumnIDs ?? localDisabledDefaultColumnIDs
  )
  let enabledOptionalColumnIDs = $derived(
    providedEnabledOptionalColumnIDs ?? localEnabledOptionalColumnIDs
  )

  let resolvedBaseOptions = $derived.by(
    (): readonly OverviewCompareBaseOption[] => {
      if (baseOptions && baseOptions.length >= 2) {
        return baseOptions
      }
      const runs = [baseRun, ...targetRuns]
      if (runs.length < 2) return []
      return runs.map((run, index) => ({
        id: run.id,
        label:
          (index === 0 ? baseDisplayName : undefined) ??
          runDisplayNames?.get(run.id) ??
          evalRunDisplayName(run),
        color:
          runColors.get(run.id) ??
          defaultEvalRunColor(run.id, themeSignal.value, run.model),
        model: run.model,
      }))
    }
  )

  let showBasePicker = $derived(
    Boolean(onChangeBase && resolvedBaseOptions.length >= 2)
  )

  let baseRunColor = $derived(
    runColors.get(baseRun.id) ??
      defaultEvalRunColor(baseRun.id, themeSignal.value, baseRun.model)
  )

  let model = $derived(buildEvalComparison(baseRun, targetRuns))
  let catalog = $derived(buildEvalCompareColumnCatalog(model))
  let pickerOptions = $derived(compareColumnOptionsForPicker(catalog))

  let hasCostColumnData = $derived(
    catalog.some(col => col.kind === 'cost' && col.count > 0)
  )
  let hasTokensColumnData = $derived(
    catalog.some(col => col.kind === 'tokens' && col.count > 0)
  )
  let hasDurationColumnData = $derived(
    catalog.some(col => col.kind === 'duration' && col.count > 0)
  )
  let defaultMetricKind = $derived<'cost' | 'tokens' | 'duration' | null>(
    hasCostColumnData
      ? 'cost'
      : hasTokensColumnData
        ? 'tokens'
        : hasDurationColumnData
          ? 'duration'
          : null
  )

  function isDefaultColumn(col: EvalCompareColumnDef): boolean {
    if (col.kind === 'steps') return true
    if (col.kind === 'grader') return col.key === model.primaryGraderName
    return col.kind === defaultMetricKind
  }

  let activeColumnIDs = $derived(
    catalog.flatMap(col => {
      const token = evalColumnOverrideToken(col, model.primaryGraderName)
      const enabled = isDefaultColumn(col)
        ? !disabledDefaultColumnIDs.has(token) &&
          !disabledDefaultColumnIDs.has(col.id)
        : enabledOptionalColumnIDs.has(token) ||
          enabledOptionalColumnIDs.has(col.id)
      return enabled ? [col.id] : []
    })
  )

  let activeColumns = $derived.by(() => {
    const selected = new Set(activeColumnIDs)
    return catalog.filter(col => selected.has(col.id))
  })

  let effectiveSort = $derived.by<EvalCompareSort>(() => {
    if (userSort !== null) {
      if (
        userSort.key === 'name' ||
        catalog.some(col => col.id === userSort?.key)
      ) {
        return userSort
      }
    }
    return defaultEvalCompareTreeSort(model)
  })

  let searchMatchedRows = $derived(
    hasActiveSearch
      ? model.rows.filter(row =>
          model.runs.some(run => {
            const entry = row.entriesByRunID.get(run.id)
            return entry !== undefined && entry.evalCase.matched !== false
          })
        )
      : model.rows
  )

  let toolFacets = $derived(stepErrorFacets?.toolFacets ?? [])
  let errorPatternFacets = $derived(stepErrorFacets?.errorPatterns ?? [])

  let visibleToolFacets = $derived.by(() => {
    const query = toolSearch.trim().toLowerCase()
    if (!query) return toolFacets
    return toolFacets.filter(
      f =>
        f.name.toLowerCase().includes(query) ||
        f.kind.toLowerCase().includes(query)
    )
  })

  let visiblePatternFacets = $derived.by(() => {
    const query = patternSearch.trim().toLowerCase()
    if (!query) return errorPatternFacets
    return errorPatternFacets.filter(
      p =>
        p.displayPattern.toLowerCase().includes(query) ||
        p.normalizedPattern.toLowerCase().includes(query) ||
        (p.sampleMessage?.toLowerCase().includes(query) ?? false)
    )
  })

  let stepErrorSelection = $derived<EvalStepErrorSelection>({
    selectedToolKeys: new Set(selectedToolKeys),
    selectedPatternKeys: new Set(selectedPatternKeys),
  })

  $effect(() => {
    const selection = stepErrorSelection
    untrack(() => {
      onStepErrorSelectionChange?.(selection)
    })
  })

  let stepErrorActive = $derived(hasActiveStepErrorFilter(stepErrorSelection))

  let outcomeCounts = $derived(countCompareOutcomes(model, searchMatchedRows))
  let localAnnotationFacets = $derived(
    collectLocalAnnotationFacets(searchMatchedRows)
  )
  let storedAnnotationFacets = $derived(
    collectCompareStoredFacets(searchMatchedRows, model.runs)
  )
  let hasExtraCompareFilters = $derived(
    selectedLocalTags.size > 0 ||
      filterHasNote ||
      filterUntagged ||
      selectedStoredFacets.size > 0
  )

  function filterModelRowsFor(
    outcomes: ReadonlySet<EvalCompareOutcomeCategory>,
    selection: EvalStepErrorSelection
  ) {
    const matchedKeys = collectMatchingCompareKeys(
      stepErrorFacets?.matches ?? [],
      selection
    )
    return filterEvalCompareRows(
      model,
      {
        outcomes,
        localTags: [...selectedLocalTags],
        hasNote: filterHasNote,
        untagged: filterUntagged,
        selectedStoredFacets: new Set(selectedStoredFacets),
        stepErrorCompareKeys: matchedKeys,
      },
      searchMatchedRows
    )
  }

  let filteredModelRows = $derived(
    filterModelRowsFor(selectedOutcomes, stepErrorSelection)
  )

  let sortedVisibleCases = $derived(
    sortEvalCompareTreeCases(filteredModelRows, effectiveSort, model)
  )

  let maxTopLevelSteps = $derived.by(() => {
    let max = 0
    for (const r of sortedVisibleCases) {
      const count = compareRowTopLevelStepCount(r, model.runs)
      if (count > max) max = count
    }
    return max
  })
  let stepsPlotWidth = $state(0)
  let stepsTargetTickCount = $derived(
    stepsPlotWidth > 0 ? Math.max(1, Math.floor(stepsPlotWidth / 80)) : 2
  )
  let stepsAxis = $derived(
    computeStepsRulerAxis(maxTopLevelSteps, stepsTargetTickCount)
  )

  let collapseScope = $derived(
    compareCollapseScope(
      baseRun.id,
      targetRuns.map(r => r.id)
    )
  )
  let storedCollapse = $derived(getEvalCollapseState(collapseScope))
  let openCaseID = $derived(
    storedCollapse !== undefined
      ? storedCollapse.openCaseID
      : (sortedVisibleCases[0]?.caseID ?? null)
  )
  let openInnerKeys = $derived(
    storedCollapse?.openInnerKeys ?? EMPTY_INNER_KEYS
  )
  let collapsedCaseKeys = $derived.by(() => {
    const out = new Set<string>()
    for (const r of sortedVisibleCases) {
      if (r.caseID !== openCaseID) {
        out.add(compareCaseRowID(r.caseID))
      }
    }
    return out
  })

  function readActiveCollapseState() {
    return (
      getEvalCollapseState(collapseScope) ?? {
        openCaseID,
        openInnerKeys,
      }
    )
  }

  function setOpenCaseID(nextCaseID: string | null) {
    const current = readActiveCollapseState()
    setEvalCollapseState(collapseScope, {
      openCaseID: nextCaseID,
      openInnerKeys: current.openInnerKeys,
    })
  }

  function addInnerKeys(keys: readonly string[]) {
    if (keys.length === 0) return
    const current = readActiveCollapseState()
    const next = new Set(current.openInnerKeys)
    for (const key of keys) next.add(key)
    setEvalCollapseState(collapseScope, {
      openCaseID: current.openCaseID,
      openInnerKeys: next,
    })
  }

  function toggleInnerKey(key: string): boolean {
    const current = readActiveCollapseState()
    const next = new Set(current.openInnerKeys)
    const opened = !next.has(key)
    if (opened) next.add(key)
    else next.delete(key)
    setEvalCollapseState(collapseScope, {
      openCaseID: current.openCaseID,
      openInnerKeys: next,
    })
    return opened
  }

  let rows = $derived(
    buildEvalCompareTreeRows(
      model,
      sortedVisibleCases,
      collapsedCaseKeys,
      openInnerKeys,
      runColors,
      themeSignal.value,
      collapsedStepKeys,
      effectiveSort
    )
  )

  let rowAriaMeta = $derived(computeTreeAriaPositions(rows))

  let maxVisibleDepth = $derived(
    Math.min(
      8,
      rows.reduce((max, row) => Math.max(max, row.depth), 0)
    )
  )
  let treeColMin = $derived(Math.max(188, (maxVisibleDepth + 1) * 22 + 136))
  let resizableColumns = $derived<ResizableTableColumn[]>([
    {
      id: 'case',
      label: 'Test case',
      min: treeColMin,
      width: Math.max(248, treeColMin),
    },
    ...activeColumns.map(col => ({
      id: col.id,
      label: col.label,
      min: col.minWidth,
      width: col.defaultWidth,
    })),
  ])

  let regressedCaseIDs = $derived(
    sortedVisibleCases.flatMap(r =>
      compareCaseStatus(r, model) === 'regressed' ? [r.caseID] : []
    )
  )
  let regressedSet = $derived(new Set(regressedCaseIDs))

  let lastBaseRef: EvalRunDetail | null = null
  let lastTargetRefs: readonly EvalRunDetail[] = []
  let lastCollapseScope = $state<string | null>(null)

  function runsRefsChanged(
    nextBase: EvalRunDetail,
    nextTargets: readonly EvalRunDetail[]
  ): boolean {
    if (
      nextBase !== lastBaseRef ||
      nextTargets.length !== lastTargetRefs.length
    ) {
      return true
    }
    for (let i = 0; i < nextTargets.length; i++) {
      if (nextTargets[i] !== lastTargetRefs[i]) return true
    }
    return false
  }

  function isCompareEntryStepsExpanded(
    caseID: string,
    runID: string,
    entry: EvalCompareCaseEntry,
    innerKeys: ReadonlySet<string>
  ): boolean {
    const runKey = compareRunRowID(caseID, runID)
    if (!innerKeys.has(runKey)) return false
    if (entry.evalCase.results.length <= 1) return true
    return entry.evalCase.results.some(res =>
      innerKeys.has(compareRepeatRowID(caseID, runID, res.id))
    )
  }

  function requestComparePairs(
    pairs: readonly { readonly runID: string; readonly caseID: string }[]
  ) {
    if (pairs.length === 0) return
    if (onExpandAllSteps) {
      onExpandAllSteps(pairs)
    } else {
      for (const pair of pairs) {
        onRequestCaseSteps?.(pair.runID, pair.caseID)
      }
    }
  }

  function hydrateExpandedEntriesForCase(caseID: string) {
    const compareRow = model.rows.find(r => r.caseID === caseID)
    if (!compareRow) return
    const activeInnerKeys = readActiveCollapseState().openInnerKeys
    const pairs: { readonly runID: string; readonly caseID: string }[] = []
    for (const run of model.runs) {
      const entry = compareRow.entriesByRunID.get(run.id)
      if (!entry) continue
      if (
        isCompareEntryStepsExpanded(
          compareRow.caseID,
          run.id,
          entry,
          activeInnerKeys
        ) &&
        entryNeedsStepHydration(entry)
      ) {
        pairs.push({ runID: run.id, caseID: entry.evalCase.id })
      }
    }
    requestComparePairs(pairs)
  }

  function collectExpandedComparePairs(
    activeCollapse: EvalTreeCollapseState,
    prevSnapshots: ReadonlyMap<string, CaseHydrationSnapshot> | null
  ) {
    const nextSnapshots = new Map<string, CaseHydrationSnapshot>()
    const pairs: { readonly runID: string; readonly caseID: string }[] = []
    for (const compareRow of model.rows) {
      for (const run of model.runs) {
        const entry = compareRow.entriesByRunID.get(run.id)
        if (!entry) continue
        const snapKey = `${encodeURIComponent(run.id)}:${encodeURIComponent(entry.evalCase.id)}`
        const snap = entryHydrationSnapshot(entry)
        nextSnapshots.set(snapKey, snap)
        if (compareRow.caseID !== activeCollapse.openCaseID) continue
        const stepsExpanded = isCompareEntryStepsExpanded(
          compareRow.caseID,
          run.id,
          entry,
          activeCollapse.openInnerKeys
        )
        if (!stepsExpanded || snap.hydrated) continue
        if (prevSnapshots) {
          const prev = prevSnapshots.get(snapKey)
          if (prev && prev.sig === snap.sig && !prev.hydrated) continue
        }
        pairs.push({ runID: run.id, caseID: entry.evalCase.id })
      }
    }
    return { nextSnapshots, pairs }
  }

  $effect.pre(() => {
    const baseChanged = baseRun.id !== lastBaseID
    if (baseChanged) {
      lastBaseID = baseRun.id
      lastBaseRef = baseRun
      lastTargetRefs = targetRuns
      lastCompareSnapshots = new Map()
      pendingBarcodeReveal = null
      userSort = null
      collapsedStepKeys.clear()
      selectedOutcomes.clear()
      selectedLocalTags.clear()
      filterHasNote = false
      filterUntagged = false
      selectedStoredFacets.clear()
      selectedToolKeys.clear()
      selectedPatternKeys.clear()
      toolSearch = ''
      patternSearch = ''
      lastCompareSnapshots = collectExpandedComparePairs(
        { openCaseID: null, openInnerKeys: EMPTY_INNER_KEYS },
        null
      ).nextSnapshots
    }

    let handledScopeHydration = false
    if (collapseScope !== lastCollapseScope) {
      lastCollapseScope = collapseScope
      pendingBarcodeReveal = null
      const existingCollapse = getEvalCollapseState(collapseScope)
      if (existingCollapse === undefined) {
        const defaultCaseID = untrack(
          () => sortedVisibleCases[0]?.caseID ?? null
        )
        untrack(() => {
          setEvalCollapseState(collapseScope, {
            openCaseID: defaultCaseID,
            openInnerKeys: new Set(),
          })
        })
      } else {
        const { nextSnapshots, pairs } = collectExpandedComparePairs(
          existingCollapse,
          null
        )
        lastCompareSnapshots = nextSnapshots
        handledScopeHydration = true
        if (pairs.length > 0) {
          untrack(() => requestComparePairs(pairs))
        }
      }
    }

    if (
      !handledScopeHydration &&
      !baseChanged &&
      runsRefsChanged(baseRun, targetRuns)
    ) {
      lastBaseRef = baseRun
      lastTargetRefs = targetRuns
      const activeCollapse = untrack(() => readActiveCollapseState())
      const { nextSnapshots, pairs } = collectExpandedComparePairs(
        activeCollapse,
        lastCompareSnapshots
      )
      lastCompareSnapshots = nextSnapshots
      if (pairs.length > 0) {
        untrack(() => onExpandAllSteps?.(pairs))
      }
    }

    if (!baseChanged && pendingBarcodeReveal) {
      const pending = pendingBarcodeReveal
      const entry = model.rows
        .find(r => r.caseID === pending.caseID)
        ?.entriesByRunID.get(pending.runID)
      if (!entry) {
        pendingBarcodeReveal = null
      } else {
        const res = pending.resultID
          ? entry.evalCase.results.find(r => r.id === pending.resultID)
          : entry.evalCase.results[0]
        if (res && res.steps.length > 0) {
          pendingBarcodeReveal = null
          untrack(() => {
            revealAndSelectCompareStep(
              pending.caseID,
              pending.runID,
              res.id,
              res.steps,
              pending.targetIndex,
              pending.stepID,
              Boolean(pending.preferFailedStep),
              Boolean(pending.focusFailedTool)
            )
          })
        }
      }
    }
  })

  function focusAndScrollCompareRow(targetRowID: string) {
    void tick().then(() => {
      const tr = hostEl?.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${escapeForSelector(targetRowID)}"]`
      )
      if (!tr) return
      tr.focus({ preventScroll: true })
      tr.scrollIntoView?.({ block: 'center', inline: 'nearest' })
    })
  }

  let lastRevealNonce = $state(
    untrack(() => revealSelectionRequest?.nonce ?? 0)
  )

  function applyCompareRevealSelection(req: EvalCompareRevealSelectionRequest) {
    pendingBarcodeReveal = null
    onFocusFailedStep?.(null)
    setOpenCaseID(req.caseID)
    if (req.runID === null) {
      const targetRowID = compareCaseRowID(req.caseID)
      selectedRowID = targetRowID
      focusAndScrollCompareRow(targetRowID)
      return
    }
    const compareRow = model.rows.find(r => r.caseID === req.caseID)
    let targetRowID = compareRunRowID(req.caseID, req.runID)
    if (req.repeatOrdinal !== null) {
      const clickedEntry = compareRow?.entriesByRunID.get(req.runID)
      if (clickedEntry && clickedEntry.evalCase.results.length > 1) {
        addInnerKeys([compareRunRowID(req.caseID, req.runID)])
        const clickedResult = clickedEntry.evalCase.results.find(
          (res, idx) => (res.repeatIndex ?? idx) + 1 === req.repeatOrdinal
        )
        if (clickedResult) {
          targetRowID = compareRepeatRowID(
            req.caseID,
            req.runID,
            clickedResult.id
          )
        }
      }
    }
    selectedRowID = targetRowID
    focusAndScrollCompareRow(targetRowID)
  }

  $effect.pre(() => {
    const req = revealSelectionRequest
    if (!req || req.nonce === lastRevealNonce) return
    lastRevealNonce = req.nonce
    untrack(() => {
      applyCompareRevealSelection(req)
    })
  })

  $effect.pre(() => {
    if (rows.length === 0) {
      if (selectedRowID !== null) selectedRowID = null
      return
    }
    if (selectedRowID !== null && rows.some(r => r.id === selectedRowID)) {
      return
    }
    const parsed = parseCompareRowID(selectedRowID)
    if (parsed?.kind === 'step') {
      const entry = model.rows
        .find(r => r.caseID === parsed.caseID)
        ?.entriesByRunID.get(parsed.runID)
      const res = entry?.evalCase.results.find(r => r.id === parsed.resultID)
      if (res) {
        const visibleIDs = new Set<string>()
        for (const r of rows) {
          if (r.kind === 'step' && r.caseID === parsed.caseID) {
            visibleIDs.add(r.id)
          }
        }
        const closestID = findClosestVisibleStepID(
          res.steps,
          parsed.stepID,
          id =>
            visibleIDs.has(
              compareStepRowID(parsed.caseID, parsed.runID, parsed.resultID, id)
            )
        )
        if (closestID !== null) {
          selectedRowID = compareStepRowID(
            parsed.caseID,
            parsed.runID,
            parsed.resultID,
            closestID
          )
          return
        }
      }
    }
    const fallbackRow =
      (parsed
        ? ((parsed.kind === 'step' && parsed.runID && parsed.resultID
            ? rows.find(
                r =>
                  r.kind === 'repeat' &&
                  r.caseID === parsed.caseID &&
                  r.runID === parsed.runID &&
                  r.resultID === parsed.resultID
              )
            : undefined) ??
          ((parsed.kind === 'step' || parsed.kind === 'repeat') && parsed.runID
            ? rows.find(
                r =>
                  r.kind === 'run' &&
                  r.caseID === parsed.caseID &&
                  r.runID === parsed.runID
              )
            : undefined) ??
          rows.find(r => r.kind === 'case' && r.caseID === parsed.caseID))
        : undefined) ?? rows[0]!
    selectedRowID = fallbackRow.id
  })

  let selectedCaseID = $derived(caseIDFromCompareRowID(selectedRowID))

  let selectedOrderIndex = $derived(
    selectedCaseID === null
      ? -1
      : sortedVisibleCases.findIndex(r => r.caseID === selectedCaseID)
  )

  let selectedRegressionIndex = $derived(
    selectedCaseID === null ? -1 : regressedCaseIDs.indexOf(selectedCaseID)
  )

  let previousRegressedCaseID = $derived.by<string | null>(() => {
    if (selectedOrderIndex <= 0) return null
    const prior = sortedVisibleCases
      .slice(0, selectedOrderIndex)
      .findLast(r => regressedSet.has(r.caseID))
    return prior?.caseID ?? null
  })

  let nextRegressedCaseID = $derived.by<string | null>(() => {
    const startIdx = selectedOrderIndex < 0 ? 0 : selectedOrderIndex + 1
    const next = sortedVisibleCases
      .slice(startIdx)
      .find(r => regressedSet.has(r.caseID))
    return next?.caseID ?? null
  })

  function handleColumnsChange(nextIDs: string[]) {
    const previousActive = new Set(activeColumnIDs)
    const addedID = nextIDs.find(id => !previousActive.has(id))
    const chosen = new Set(nextIDs)
    for (const col of catalog) {
      const token = evalColumnOverrideToken(col, model.primaryGraderName)
      if (!isDefaultColumn(col)) {
        if (chosen.has(col.id)) enabledOptionalColumnIDs.add(token)
        else {
          enabledOptionalColumnIDs.delete(token)
          enabledOptionalColumnIDs.delete(col.id)
        }
      } else if (chosen.has(col.id)) {
        disabledDefaultColumnIDs.delete(token)
        disabledDefaultColumnIDs.delete(col.id)
      } else {
        disabledDefaultColumnIDs.add(token)
      }
    }
    onColumnOverridesChange?.()
    if (addedID) {
      void tick().then(() => {
        const scrollEl = hostEl?.querySelector<HTMLElement>(
          '.resizable-table__scroll'
        )
        const th = hostEl?.querySelector<HTMLElement>(
          `th[data-col-id="${escapeForSelector(addedID)}"]`
        )
        if (!scrollEl || !th) return
        const rightEdge = th.offsetLeft + th.offsetWidth
        if (rightEdge > scrollEl.scrollLeft + scrollEl.clientWidth) {
          scrollEl.scrollLeft = Math.max(0, rightEdge - scrollEl.clientWidth)
        }
      })
    }
  }

  function toggleSort(key: string) {
    if (effectiveSort.key === key) {
      userSort = {
        key,
        direction: effectiveSort.direction === 'asc' ? 'desc' : 'asc',
      }
    } else {
      userSort = { key, direction: defaultEvalTreeSortDirection(key) }
    }
  }

  function toggleNode(row: EvalCompareTreeRow) {
    pendingBarcodeReveal = null
    const key = row.toggleKey
    if (!key) return
    if (row.kind === 'case') {
      if (openCaseID === row.caseID) {
        setOpenCaseID(null)
        return
      }
      setOpenCaseID(row.caseID)
      hydrateExpandedEntriesForCase(row.caseID)
      return
    }
    if (row.kind === 'step') {
      if (collapsedStepKeys.has(key)) collapsedStepKeys.delete(key)
      else collapsedStepKeys.add(key)
      return
    }
    if (row.kind === 'run' || row.kind === 'repeat') {
      const opened = toggleInnerKey(key)
      if (opened && row.runID) {
        const entry = model.rows
          .find(r => r.caseID === row.caseID)
          ?.entriesByRunID.get(row.runID)
        const revealsTurns =
          row.kind === 'repeat' || (entry?.evalCase.results.length ?? 0) <= 1
        if (revealsTurns && entry && entryNeedsStepHydration(entry)) {
          onRequestCaseSteps?.(row.runID, entry.evalCase.id)
        }
      }
    }
  }

  let pointerHoveredRunID = $state<string | null>(null)

  function setPointerHoveredRunID(next: string | null) {
    const prev = pointerHoveredRunID
    if (prev === next) return
    pointerHoveredRunID = next
    if (next !== null) {
      onHoverRunChange?.(next)
    } else if (prev !== null) {
      onHoverRunChange?.(null)
    }
  }

  onDestroy(() => {
    if (pointerHoveredRunID !== null && hoveredRunID === pointerHoveredRunID) {
      onHoverRunChange?.(null)
    }
  })

  function uncollapseCompareStepAncestors(
    caseID: string,
    runID: string,
    resultID: string,
    steps: readonly EvalStep[],
    targetStepID: string
  ) {
    for (const ancestorID of resolveAncestorTurnIDs(steps, targetStepID)) {
      collapsedStepKeys.delete(
        compareStepRowID(caseID, runID, resultID, ancestorID)
      )
    }
  }

  function revealAndSelectCompareStep(
    caseID: string,
    runID: string,
    resultID: string | null,
    steps: readonly EvalStep[],
    targetIndex: number,
    stepIDOverride?: string,
    preferFailedStep = false,
    focusFailedTool = false
  ): boolean {
    const targetStep = resolveTargetTurnStep(
      steps,
      targetIndex,
      stepIDOverride,
      preferFailedStep
    )
    if (!targetStep) return false
    const entry = model.rows
      .find(r => r.caseID === caseID)
      ?.entriesByRunID.get(runID)
    const resolvedResultID =
      resultID ??
      entry?.evalCase.results.find(r =>
        r.steps.some(s => s.id === targetStep.id)
      )?.id ??
      (entry?.evalCase.results.length === 1
        ? entry.evalCase.results[0]!.id
        : null)
    if (!resolvedResultID) return false
    setOpenCaseID(caseID)
    const keysToOpen = [compareRunRowID(caseID, runID)]
    if ((entry?.evalCase.results.length ?? 0) > 1) {
      keysToOpen.push(compareRepeatRowID(caseID, runID, resolvedResultID))
    }
    addInnerKeys(keysToOpen)
    uncollapseCompareStepAncestors(
      caseID,
      runID,
      resolvedResultID,
      steps,
      targetStep.id
    )
    const targetRowID = compareStepRowID(
      caseID,
      runID,
      resolvedResultID,
      targetStep.id
    )
    selectedRowID = targetRowID
    focusAndScrollCompareRow(targetRowID)
    if (focusFailedTool && entry) {
      const failedChildStepID = resolvePrimaryFailedChildStepID(
        steps,
        targetStep.id
      )
      if (failedChildStepID) {
        onFocusFailedStep?.({
          runID,
          caseID: entry.evalCase.id,
          resultID: resolvedResultID,
          stepID: failedChildStepID,
        })
      }
    }
    return true
  }

  function syncCompareFilterSelection() {
    pendingBarcodeReveal = null
    const nextSelection: EvalStepErrorSelection = {
      selectedToolKeys: new Set(selectedToolKeys),
      selectedPatternKeys: new Set(selectedPatternKeys),
    }
    if (!hasActiveStepErrorFilter(nextSelection)) {
      onFilterFocus?.(null)
      return
    }
    const nextVisible = sortEvalCompareTreeCases(
      filterModelRowsFor(selectedOutcomes, nextSelection),
      effectiveSort,
      model
    )
    const targetRow =
      (selectedCaseID
        ? nextVisible.find(r => r.caseID === selectedCaseID)
        : undefined) ?? nextVisible[0]
    if (!targetRow) {
      onFilterFocus?.(null)
      return
    }
    const focus = focusForCompareRow(targetRow, nextSelection)
    if (focus) {
      const entry = targetRow.entriesByRunID.get(focus.runID)
      const res = entry
        ? focus.resultID
          ? entry.evalCase.results.find(r => r.id === focus.resultID)
          : entry.evalCase.results[0]
        : undefined
      if (
        res &&
        res.steps.length > 0 &&
        revealAndSelectCompareStep(
          targetRow.caseID,
          focus.runID,
          res.id,
          res.steps,
          0,
          focus.stepID
        )
      ) {
        onFilterFocus?.(focus)
        return
      }
      setOpenCaseID(targetRow.caseID)
      const keysToOpen = [compareRunRowID(targetRow.caseID, focus.runID)]
      if (entry && entry.evalCase.results.length > 1 && focus.resultID) {
        const repID = compareRepeatRowID(
          targetRow.caseID,
          focus.runID,
          focus.resultID
        )
        keysToOpen.push(repID)
        selectedRowID = repID
      } else {
        selectedRowID = compareRunRowID(targetRow.caseID, focus.runID)
      }
      addInnerKeys(keysToOpen)
      if (entry && entryNeedsStepHydration(entry)) {
        pendingBarcodeReveal = {
          caseID: targetRow.caseID,
          evalCaseID: entry.evalCase.id,
          runID: focus.runID,
          resultID: focus.resultID,
          targetIndex: 0,
          stepID: focus.stepID,
        }
        onRequestCaseSteps?.(focus.runID, entry.evalCase.id)
      }
      onFilterFocus?.(focus)
      return
    }
    setOpenCaseID(targetRow.caseID)
    selectedRowID = compareCaseRowID(targetRow.caseID)
    onFilterFocus?.(null)
  }

  function toggleOutcomeFilter(category: EvalCompareOutcomeCategory) {
    if (selectedOutcomes.has(category)) selectedOutcomes.delete(category)
    else selectedOutcomes.add(category)
    syncCompareFilterSelection()
  }

  function toggleLocalTagFilter(tag: string) {
    if (selectedLocalTags.has(tag)) selectedLocalTags.delete(tag)
    else selectedLocalTags.add(tag)
    syncCompareFilterSelection()
  }

  function toggleHasNoteFilter() {
    filterHasNote = !filterHasNote
    syncCompareFilterSelection()
  }

  function toggleUntaggedFilter() {
    filterUntagged = !filterUntagged
    syncCompareFilterSelection()
  }

  function toggleStoredFacetFilter(encodedKey: string) {
    if (selectedStoredFacets.has(encodedKey))
      selectedStoredFacets.delete(encodedKey)
    else selectedStoredFacets.add(encodedKey)
    syncCompareFilterSelection()
  }

  function toggleToolFilter(key: string) {
    if (selectedToolKeys.has(key)) selectedToolKeys.delete(key)
    else selectedToolKeys.add(key)
    syncCompareFilterSelection()
  }

  function togglePatternFilter(key: string) {
    if (selectedPatternKeys.has(key)) selectedPatternKeys.delete(key)
    else selectedPatternKeys.add(key)
    syncCompareFilterSelection()
  }

  function clearCompareFilters(close: () => void) {
    pendingBarcodeReveal = null
    selectedOutcomes.clear()
    selectedLocalTags.clear()
    filterHasNote = false
    filterUntagged = false
    selectedStoredFacets.clear()
    selectedToolKeys.clear()
    selectedPatternKeys.clear()
    onFilterFocus?.(null)
    close()
  }

  function focusForCompareRow(
    compareRow: (typeof model.rows)[number],
    selection: EvalStepErrorSelection,
    preferredRunID?: string | null
  ): EvalFocusedStep | null {
    if (!hasActiveStepErrorFilter(selection)) return null
    const failingRunIDs = new Set<string>()
    for (const [runID, entry] of compareRow.entriesByRunID) {
      if (
        entry.outcome === 'fail' ||
        entry.evalCase.hasError ||
        entry.stepErrorCount > 0
      ) {
        failingRunIDs.add(runID)
      }
    }
    return resolveCompareFilterFocus({
      compareKey: compareRow.compareKey,
      baseRunID: model.baseRun.id,
      runIDsInOrder: model.runs.map(r => r.id),
      regressedRunIDs: new Set(compareRow.regressedRunIDs),
      failingRunIDs,
      selection,
      matches: stepErrorFacets?.matches ?? [],
      nonce: ++stepFocusSeq,
      preferredRunID,
    })
  }

  async function focusRowByID(rowID: string) {
    await tick()
    const tr = hostEl?.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${escapeForSelector(rowID)}"]`
    )
    tr?.focus({ preventScroll: true })
    tr?.scrollIntoView?.({ block: 'nearest' })
  }

  function selectCompareRow(targetRow: EvalCompareTreeRow) {
    pendingBarcodeReveal = null
    onFocusFailedStep?.(null)
    const prevCaseID = selectedCaseID
    selectedRowID = targetRow.id
    if (targetRow.caseID !== prevCaseID) {
      setOpenCaseID(targetRow.caseID)
      hydrateExpandedEntriesForCase(targetRow.caseID)
    }
    if (
      stepErrorActive &&
      (targetRow.kind === 'case' ||
        targetRow.kind === 'run' ||
        targetRow.kind === 'repeat')
    ) {
      const compareRow = sortedVisibleCases.find(
        r => r.caseID === targetRow.caseID
      )
      if (compareRow) {
        const focus = focusForCompareRow(
          compareRow,
          stepErrorSelection,
          targetRow.kind === 'run' || targetRow.kind === 'repeat'
            ? (targetRow.runID ?? null)
            : null
        )
        if (focus) {
          onFilterFocus?.(focus)
          return
        }
      }
    }
  }

  function handleRowKeydown(event: KeyboardEvent, row: EvalCompareTreeRow) {
    if (event.target !== event.currentTarget) return
    if (
      event.altKey ||
      event.metaKey ||
      event.shiftKey ||
      (event.ctrlKey && event.key !== 'Home' && event.key !== 'End')
    ) {
      return
    }
    const resolved = resolveTreeRowKeyAction(rows, row, event.key)
    if (!resolved) return
    event.preventDefault()
    if (resolved.action === 'toggle') {
      toggleNode(row)
      return
    }
    selectCompareRow(resolved.target)
    void focusRowByID(resolved.target.id)
  }

  async function selectCaseAndReveal(caseID: string) {
    pendingBarcodeReveal = null
    setOpenCaseID(caseID)
    hydrateExpandedEntriesForCase(caseID)
    const rowID = compareCaseRowID(caseID)
    selectedRowID = rowID
    if (stepErrorActive) {
      const compareRow = sortedVisibleCases.find(r => r.caseID === caseID)
      if (compareRow) {
        const focus = focusForCompareRow(compareRow, stepErrorSelection)
        if (focus) {
          onFilterFocus?.(focus)
        }
      }
    }
    await tick()
    const tr = hostEl?.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${escapeForSelector(rowID)}"]`
    )
    tr?.scrollIntoView?.({ block: 'nearest' })
  }

  function selectPreviousRegression() {
    if (previousRegressedCaseID !== null) {
      void selectCaseAndReveal(previousRegressedCaseID)
    }
  }

  function selectNextRegression() {
    if (nextRegressedCaseID !== null) {
      void selectCaseAndReveal(nextRegressedCaseID)
    }
  }

  function cellForColumn(
    row: EvalCompareTreeRow,
    col: EvalCompareColumnDef
  ): EvalTextCell | undefined {
    switch (col.kind) {
      case 'metadata':
        return row.metaCells.get(col.id)
      case 'duration':
        return row.durationCell
      case 'tools':
        return row.toolsCell
      case 'tokens':
        return row.tokensCell
      case 'cost':
        return row.costCell
      case 'grader':
      case 'passPowK':
      case 'passAt1':
      case 'steps':
        return undefined
    }
  }

  function isColumnCellEmpty(
    row: EvalCompareTreeRow,
    col: EvalCompareColumnDef
  ): boolean {
    if (col.kind === 'grader') {
      const cell = row.graderCells.get(col.id)
      return !cell || (!cell.valueText && !cell.qualifier)
    }
    if (col.kind === 'passPowK') {
      return !row.passPowKCell.valueText && !row.passPowKCell.qualifier
    }
    if (col.kind === 'passAt1') {
      return !row.passAt1Cell.valueText && !row.passAt1Cell.qualifier
    }
    if (col.kind === 'steps') {
      return (
        !row.stepsBar &&
        !row.stepsCell.text &&
        !(row.kind === 'step' && Boolean(row.inputPreview))
      )
    }
    const cell = cellForColumn(row, col)
    return !cell || !cell.text
  }

  function countLeadingEmptyColumns(
    row: EvalCompareTreeRow,
    columns: readonly EvalCompareColumnDef[]
  ): number {
    let count = 0
    for (const col of columns) {
      if (!isColumnCellEmpty(row, col)) break
      count++
    }
    return count
  }

  function toggleLabelForRow(row: EvalCompareTreeRow): string | undefined {
    if (!row.toggleKey) return undefined
    const action = row.subtreeCollapsed ? 'Expand' : 'Collapse'
    const count = row.tree.childrenCount
    const entry = row.runID
      ? model.rows
          .find(r => r.caseID === row.caseID)
          ?.entriesByRunID.get(row.runID)
      : undefined
    const isMultiAttemptRun =
      row.kind === 'run' && (entry?.evalCase.results.length ?? 0) > 1
    const childNoun =
      row.kind === 'case'
        ? count === 1
          ? 'run'
          : 'runs'
        : isMultiAttemptRun
          ? count === 1
            ? 'attempt'
            : 'attempts'
          : count === 1
            ? 'step'
            : 'steps'
    return `${action} ${row.label}, ${count} ${childNoun}`
  }
  function resolveCompareBarSegments(
    row: EvalCompareTreeRow,
    bar: NonNullable<EvalCompareTreeRow['stepsBar']>
  ): readonly StepsAggregateSegment[] {
    const segments = bar.segments ?? []
    const matches = stepErrorFacets?.matches ?? []
    if (!stepErrorActive && matches.length === 0) {
      return segments
    }
    const compareRow = model.rows.find(r => r.caseID === bar.caseID)
    if (!compareRow) return segments
    if (row.kind === 'run') {
      const entry = compareRow.entriesByRunID.get(bar.runID)
      if (!entry) return segments
      return segments.map(seg => {
        const res = entry.evalCase.results.find(item => item.id === seg.id)
        if (!res) return seg
        return {
          ...seg,
          errorTicks: buildPhaseErrorTicks({
            ...buildResultErrorTickOptions(
              res,
              seg.stepCount,
              seg.hasError,
              stepErrorSelection,
              matches,
              {
                runID: bar.runID,
                caseID: bar.evalCaseID,
                compareKey: bar.caseID,
                resultID: res.id,
              }
            ),
            resultID: res.id,
          }),
        }
      })
    }
    return segments.map(seg => {
      const entry = compareRow.entriesByRunID.get(seg.id)
      if (!entry) return seg
      const parts: CombinedErrorTickPart[] = []
      for (const res of entry.evalCase.results) {
        const weight = resultTurnCount(res)
        if (weight <= 0) continue
        parts.push({
          weight,
          resultID: res.id,
          options: {
            ...buildResultErrorTickOptions(
              res,
              weight,
              resultHasStepError(res),
              stepErrorSelection,
              matches,
              {
                runID: seg.id,
                caseID: entry.evalCase.id,
                compareKey: bar.caseID,
                resultID: res.id,
              }
            ),
            resultID: res.id,
          },
        })
      }
      return {
        ...seg,
        errorTicks: buildCombinedErrorTicks(parts),
      }
    })
  }
</script>

{#snippet renderGraderContent(
  cell: EvalGraderCell | undefined,
  isChild: boolean,
  tone: EvalCompareGraderTone = 'default'
)}
  {#if cell && (cell.valueText || cell.qualifier)}
    {@const isFail = tone === 'fail'}
    {@const isImproved = tone === 'improved'}
    <span
      class="eval-grader-cell"
      class:eval-grader-cell--child={isChild}
      class:eval-grader-cell--fail={isFail}
      class:eval-grader-cell--improved={isImproved}
    >
      {#if isFail}<span class="eval-dot eval-dot--fail" aria-hidden="true"
        ></span>{:else if isImproved}<span
          class="eval-dot eval-dot--improved"
          aria-hidden="true"
        ></span>{/if}<span>
        {cell.valueText}{#if cell.qualifier}<span
            class="eval-grader-cell__qual"
          >
            {cell.valueText ? ` ${cell.qualifier}` : cell.qualifier}
          </span>{/if}
      </span>
    </span>
  {/if}
{/snippet}

<div bind:this={hostEl} class="eval-compare-tree">
  {#snippet compareTitleActions()}
    <div class="eval-compare-tree__title-actions">
      {#if showBasePicker && onChangeBase}
        <OverviewCompareBasePicker
          baseRunID={baseRun.id}
          options={resolvedBaseOptions}
          onSelectBase={onChangeBase}
        />
      {/if}
      {#if onExitCompare}
        {@const totalRunCount = 1 + targetRuns.length}
        {@const runCountLabel =
          totalRunCount === 1 ? '1 run' : `${totalRunCount} runs`}
        <button
          type="button"
          class="eval-compare-tree__exit-pill"
          aria-label={`Exit compare mode, ${runCountLabel}`}
          use:floatingTooltip={'Clear comparison'}
          onclick={onExitCompare}
        >
          <span class="tabular-nums">{runCountLabel}</span>
          <HugeiconsIcon
            icon={Cancel01Icon}
            size={12}
            strokeWidth={1.75}
            aria-hidden="true"
          />
        </button>
      {/if}
    </div>
  {/snippet}

  <PaneHeader
    pill
    mode="title"
    title={showBasePicker
      ? ''
      : onChangeBase
        ? (baseDisplayName ?? evalRunDisplayName(baseRun))
        : baseRun.dataset.trim() || 'Compare'}
    ariaLabel="Evaluation comparison"
    titleAction={showBasePicker || onExitCompare
      ? compareTitleActions
      : undefined}
  >
    {#snippet leading()}
      <HugeiconsIcon
        icon={GitCompareIcon}
        size={16}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    {/snippet}

    {#snippet metaCenter()}
      {#if targetRuns.length > 0 && regressedCaseIDs.length > 0}
        <ErrorNavigationBadge
          count={regressedCaseIDs.length}
          index={selectedRegressionIndex >= 0
            ? selectedRegressionIndex + 1
            : null}
          previous={previousRegressedCaseID !== null}
          next={nextRegressedCaseID !== null}
          onPrevious={selectPreviousRegression}
          onNext={selectNextRegression}
          unit="regressed"
          noun="regression"
        />
      {/if}
    {/snippet}

    {#snippet metaRight()}
      {#if targetRuns.length > 0}
        {@const activeFilterCount =
          selectedOutcomes.size +
          selectedLocalTags.size +
          (filterHasNote ? 1 : 0) +
          (filterUntagged ? 1 : 0) +
          selectedStoredFacets.size +
          selectedToolKeys.size +
          selectedPatternKeys.size}
        <FilterPopover
          label="Outcomes"
          tooltip="Filter outcomes"
          popoverClass="filter-popover--choices"
          compact
          showHeader={false}
          showCount
          count={activeFilterCount}
          onOpenChange={open => {
            if (open) {
              toolSearch = ''
              patternSearch = ''
              filterOpenNonce++
            }
          }}
        >
          {#snippet icon()}
            <HugeiconsIcon
              icon={FilterIcon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          {/snippet}

          {#snippet footer(close)}
            <button
              type="button"
              class="btn btn-ghost btn-sm text-sm font-normal"
              aria-label="Clear outcomes filter"
              disabled={activeFilterCount === 0}
              onclick={() => clearCompareFilters(close)}
            >
              Clear
            </button>
          {/snippet}

          <FieldGroup label="Outcomes" bare>
            <div class="filter-options">
              {#each OUTCOME_OPTIONS as option (option.id)}
                <FilterOption
                  label={`Outcome ${option.label} [${outcomeCounts[option.id]}]`}
                  selected={selectedOutcomes.has(option.id)}
                  onclick={() => toggleOutcomeFilter(option.id)}
                >
                  <span>{option.label}</span>
                  <span class="tabular-nums text-subtle">
                    [{outcomeCounts[option.id]}]
                  </span>
                </FilterOption>
              {/each}
            </div>
          </FieldGroup>

          <EvalTreeFilterSections
            localFacets={localAnnotationFacets}
            storedFacets={storedAnnotationFacets}
            {selectedLocalTags}
            {filterHasNote}
            {filterUntagged}
            {selectedStoredFacets}
            resetNonce={filterOpenNonce}
            onToggleLocalTag={toggleLocalTagFilter}
            onToggleHasNote={toggleHasNoteFilter}
            onToggleUntagged={toggleUntaggedFilter}
            onToggleStoredFacet={toggleStoredFacetFilter}
          />

          {#if stepErrorFacetsError || toolFacets.length > 0 || errorPatternFacets.length > 0}
            <span class="separator" aria-hidden="true"></span>
          {/if}

          {#if stepErrorFacetsError}
            <div
              class="flex items-center justify-between gap-2 px-2 py-1 text-xs text-error"
              role="alert"
            >
              <span class="min-w-0 truncate">
                Could not load step error filters.
              </span>
              {#if onRetryStepErrorFacets}
                <button
                  type="button"
                  class="btn btn-ghost btn-xs shrink-0 font-normal"
                  onclick={onRetryStepErrorFacets}
                >
                  Retry
                </button>
              {/if}
            </div>
          {/if}

          {#if toolFacets.length > 0}
            {#if toolFacets.length > 6}
              <ListFilter
                label="Find failing tools"
                placeholder="Find tools…"
                bind:value={toolSearch}
              >
                {#snippet children(filterToggle, filterField)}
                  <FieldGroup label="Failing tools" bare>
                    {#snippet headerAction()}
                      <span class="min-w-0 flex-1">Failing tools</span>
                      {@render filterToggle()}
                    {/snippet}
                    {@render filterField()}
                    <div
                      class="filter-options"
                      role="group"
                      aria-label="Failing tools options"
                    >
                      {#each visibleToolFacets as facet (`${facet.kind}\0${facet.name}\0${facet.rawName ?? ''}`)}
                        {@const toolKey = evalStepToolKey(
                          facet.kind,
                          facet.name
                        )}
                        <FilterOption
                          label={`Failing tool ${facet.name} [${facet.caseCount}]`}
                          title={formatToolErrorFacetTitle(facet)}
                          selected={selectedToolKeys.has(toolKey)}
                          onclick={() => toggleToolFilter(toolKey)}
                        >
                          <EvalStepIcon
                            kind={facet.kind}
                            hasError={true}
                            color="var(--color-error)"
                          />
                          <span class="min-w-0 truncate">{facet.name}</span>
                          <span class="shrink-0 tabular-nums text-subtle">
                            [{facet.caseCount}]
                          </span>
                        </FilterOption>
                      {:else}
                        <p class="filter-hint">No matching failing tools.</p>
                      {/each}
                    </div>
                  </FieldGroup>
                {/snippet}
              </ListFilter>
            {:else}
              <FieldGroup label="Failing tools" bare>
                <div
                  class="filter-options"
                  role="group"
                  aria-label="Failing tools options"
                >
                  {#each toolFacets as facet (`${facet.kind}\0${facet.name}\0${facet.rawName ?? ''}`)}
                    {@const toolKey = evalStepToolKey(facet.kind, facet.name)}
                    <FilterOption
                      label={`Failing tool ${facet.name} [${facet.caseCount}]`}
                      title={formatToolErrorFacetTitle(facet)}
                      selected={selectedToolKeys.has(toolKey)}
                      onclick={() => toggleToolFilter(toolKey)}
                    >
                      <EvalStepIcon
                        kind={facet.kind}
                        hasError={true}
                        color="var(--color-error)"
                      />
                      <span class="min-w-0 truncate">{facet.name}</span>
                      <span class="shrink-0 tabular-nums text-subtle">
                        [{facet.caseCount}]
                      </span>
                    </FilterOption>
                  {/each}
                </div>
              </FieldGroup>
            {/if}
          {/if}

          {#if errorPatternFacets.length > 0}
            {#if errorPatternFacets.length > 6}
              <ListFilter
                label="Find error patterns"
                placeholder="Find patterns…"
                bind:value={patternSearch}
              >
                {#snippet children(filterToggle, filterField)}
                  <FieldGroup label="Error patterns" bare>
                    {#snippet headerAction()}
                      <span class="min-w-0 flex-1">Error patterns</span>
                      {@render filterToggle()}
                    {/snippet}
                    {@render filterField()}
                    <div
                      class="filter-options"
                      role="group"
                      aria-label="Error patterns options"
                    >
                      {#each visiblePatternFacets as facet (facet.patternKey)}
                        <FilterOption
                          label={`Error pattern ${facet.displayPattern} [${facet.caseCount}]`}
                          title={formatErrorPatternFacetTitle(facet)}
                          selected={selectedPatternKeys.has(facet.patternKey)}
                          onclick={() => togglePatternFilter(facet.patternKey)}
                        >
                          <span class="filter-dot bg-error" aria-hidden="true"
                          ></span>
                          <span class="min-w-0 truncate">
                            {facet.displayPattern}
                          </span>
                          <span class="shrink-0 tabular-nums text-subtle">
                            [{facet.caseCount}]
                          </span>
                        </FilterOption>
                      {:else}
                        <p class="filter-hint">No matching error patterns.</p>
                      {/each}
                    </div>
                  </FieldGroup>
                {/snippet}
              </ListFilter>
            {:else}
              <FieldGroup label="Error patterns" bare>
                <div
                  class="filter-options"
                  role="group"
                  aria-label="Error patterns options"
                >
                  {#each errorPatternFacets as facet (facet.patternKey)}
                    <FilterOption
                      label={`Error pattern ${facet.displayPattern} [${facet.caseCount}]`}
                      title={formatErrorPatternFacetTitle(facet)}
                      selected={selectedPatternKeys.has(facet.patternKey)}
                      onclick={() => togglePatternFilter(facet.patternKey)}
                    >
                      <span class="filter-dot bg-error" aria-hidden="true"
                      ></span>
                      <span class="min-w-0 truncate">
                        {facet.displayPattern}
                      </span>
                      <span class="shrink-0 tabular-nums text-subtle">
                        [{facet.caseCount}]
                      </span>
                    </FilterOption>
                  {/each}
                </div>
              </FieldGroup>
            {/if}
          {/if}
        </FilterPopover>
        <TableColumnsPicker
          label="Tree columns"
          options={pickerOptions}
          selected={activeColumnIDs}
          onchange={handleColumnsChange}
        />
      {/if}
    {/snippet}
  </PaneHeader>

  {#if compareErrors.length > 0}
    <div class="eval-compare-tree__errors" role="alert">
      {#each compareErrors as err (err.runID)}
        <div class="eval-compare-tree__error-row">
          <span class="min-w-0 truncate text-error">
            {err.label}: {err.error}
          </span>
          <div class="flex shrink-0 items-center gap-1">
            {#if onRetryCompareRun}
              <button
                type="button"
                class="btn btn-ghost btn-xs font-normal"
                aria-label={`Retry ${err.label}`}
                onclick={() => onRetryCompareRun(err.runID)}
              >
                Retry
              </button>
            {/if}
            {#if onRemoveCompareRun}
              <button
                type="button"
                class="btn btn-ghost btn-xs font-normal"
                aria-label={`Uncheck ${err.label}`}
                onclick={() => onRemoveCompareRun(err.runID)}
              >
                Uncheck
              </button>
            {/if}
          </div>
        </div>
      {/each}
    </div>
  {/if}

  {#if targetRuns.length === 0}
    <div class="eval-compare-tree__empty">
      {#if pendingTargets}
        <LoadingStatus pending label="Loading compared runs…" />
      {:else}
        <p class="text-sm text-subtle">
          Select another run on the left to compare against {baseDisplayName ??
            evalRunDisplayName(baseRun)}
        </p>
      {/if}
    </div>
  {:else if model.rows.length === 0}
    <div class="eval-compare-tree__empty">
      <p class="text-sm text-subtle">No test cases available to compare.</p>
    </div>
  {:else}
    <ResizableTable
      columns={resizableColumns}
      storageKey="eval-compare-tree:widths:v18"
      caption="Evaluation run comparison"
      pinnedCount={1}
      fillColumn={activeColumns.some(col => col.kind === 'steps')
        ? 'steps'
        : 'case'}
      constrainToViewport
      selectable
      tableRole="treegrid"
    >
      {#snippet header(layout)}
        <tr>
          <th
            scope="col"
            class="table-cell eval-compare-tree__first-head"
            class:table-cell--pinned={layout.pinned.case !== undefined}
            style:left="{layout.pinned.case}px"
            aria-sort={effectiveSort.key === 'name'
              ? effectiveSort.direction === 'asc'
                ? 'ascending'
                : 'descending'
              : 'none'}
          >
            <TableSortButton
              label="Test case"
              inlineDirection
              direction={effectiveSort.key === 'name'
                ? effectiveSort.direction
                : undefined}
              onclick={() => toggleSort('name')}
            >
              <TableColumnHeading label="Test case" />
            </TableSortButton>
          </th>
          {#each activeColumns as col (col.id)}
            {@const isRulerStepsCol =
              col.kind === 'steps' && maxTopLevelSteps > 0}
            <th
              scope="col"
              data-col-id={col.id}
              aria-label={isRulerStepsCol ? col.label : undefined}
              class="table-cell"
              class:eval-steps-th={isRulerStepsCol}
              class:text-right={col.numeric && !isRulerStepsCol}
              aria-sort={effectiveSort.key === col.id
                ? effectiveSort.direction === 'asc'
                  ? 'ascending'
                  : 'descending'
                : 'none'}
            >
              {#if isRulerStepsCol}
                <div class="eval-steps-header">
                  <div
                    class="eval-steps-plot"
                    aria-hidden="true"
                    bind:clientWidth={stepsPlotWidth}
                  >
                    <WaterfallTimeRuler axis={stepsAxis} />
                  </div>
                  <button
                    type="button"
                    class="eval-steps-ruler-btn"
                    aria-label="Steps"
                    onclick={() => toggleSort(col.id)}
                  >
                    <span class="eval-steps-ruler-heading">
                      <TableColumnHeading label={col.label} align="right" />
                      {#if effectiveSort.key === col.id}
                        <span class="eval-steps-ruler-sort" aria-hidden="true">
                          {effectiveSort.direction === 'asc' ? '↑' : '↓'}
                        </span>
                      {/if}
                    </span>
                  </button>
                </div>
              {:else if col.helpText}
                <div class="eval-compare-tree__th-help-group">
                  <TableSortButton
                    label={col.label}
                    align={col.numeric ? 'right' : 'left'}
                    inlineDirection
                    direction={effectiveSort.key === col.id
                      ? effectiveSort.direction
                      : undefined}
                    onclick={() => toggleSort(col.id)}
                  >
                    <TableColumnHeading
                      label={col.label}
                      align={col.numeric ? 'right' : 'left'}
                    />
                  </TableSortButton>
                  <button
                    type="button"
                    class="eval-compare-tree__th-help-btn"
                    aria-label={`Explain ${col.label}`}
                    use:floatingTooltip={col.helpText}
                  >
                    <QuestionMarkIcon
                      class="size-3.5 shrink-0"
                      aria-hidden="true"
                    />
                  </button>
                </div>
              {:else}
                <TableSortButton
                  label={col.label}
                  align={col.numeric ? 'right' : 'left'}
                  inlineDirection
                  direction={effectiveSort.key === col.id
                    ? effectiveSort.direction
                    : undefined}
                  onclick={() => toggleSort(col.id)}
                >
                  <TableColumnHeading
                    label={col.label}
                    align={col.numeric ? 'right' : 'left'}
                  />
                </TableSortButton>
              {/if}
            </th>
          {/each}
        </tr>
      {/snippet}

      {#snippet children(layout)}
        {#each rows as row, rowIdx (row.id)}
          {@const ariaMeta = rowAriaMeta[rowIdx]}
          {@const stepRunColor =
            (row.runID ? runColors.get(row.runID) : undefined) ??
            (row.kind === 'run' ? row.customDotColor : undefined) ??
            (row.runID
              ? defaultEvalRunColor(
                  row.runID,
                  themeSignal.value,
                  row.runID === baseRun.id
                    ? baseRun.model
                    : targetRuns.find(t => t.id === row.runID)?.model
                )
              : baseRunColor)}
          {@const rowColor =
            row.kind === 'step' && row.tree.childrenCount === 0 && row.hasError
              ? 'var(--color-error)'
              : row.kind === 'case'
                ? baseRunColor
                : stepRunColor}
          {@const rawLeadingEmpty = countLeadingEmptyColumns(
            row,
            activeColumns
          )}
          {@const spanAllColumns = rawLeadingEmpty === activeColumns.length}
          {@const leadingEmpty =
            spanAllColumns || layout.pinned.case === undefined
              ? rawLeadingEmpty
              : 0}
          {@const canSpanStepsPreview =
            row.kind === 'step' && Boolean(row.inputPreview) && !row.stepsBar}
          {@const rowColumns = buildRowColumnSpans(
            activeColumns.slice(leadingEmpty),
            canSpanStepsPreview,
            col => col.kind === 'steps',
            col => isColumnCellEmpty(row, col)
          )}
          {@const isPrimarySelected = selectedRowID === row.id}
          <tr
            class="table-row item-state"
            class:table-row--selected={isPrimarySelected}
            aria-level={ariaMeta?.level}
            aria-posinset={ariaMeta?.posInSet}
            aria-setsize={ariaMeta?.setSize}
            aria-selected={isPrimarySelected}
            aria-expanded={row.toggleKey ? !row.subtreeCollapsed : undefined}
            data-eval-compare-row-id={row.id}
            data-selectable-row
            use:floatingTooltip={row.tooltip}
            use:selectableTableRow={{
              selected: isPrimarySelected,
              ariaSelected: isPrimarySelected,
              arrowMove: false,
              onSelect: () => {
                selectCompareRow(row)
              },
            }}
            onpointerenter={() => {
              if (row.runID !== null) {
                setPointerHoveredRunID(row.runID)
              } else if (pointerHoveredRunID !== null) {
                setPointerHoveredRunID(null)
              }
            }}
            onpointerleave={() => {
              if (row.runID !== null && pointerHoveredRunID === row.runID) {
                setPointerHoveredRunID(null)
              }
            }}
            onkeydown={event => handleRowKeydown(event, row)}
          >
            <td
              colspan={leadingEmpty > 0 ? 1 + leadingEmpty : undefined}
              class="table-cell eval-compare-tree__tree-cell"
              class:table-cell--pinned={!spanAllColumns &&
                layout.pinned.case !== undefined}
              style:left={!spanAllColumns && layout.pinned.case !== undefined
                ? `${layout.pinned.case}px`
                : undefined}
            >
              <TreeRowIdentity
                name={row.kind === 'run'
                  ? formatCompareRunTitle(row.label, row.modelLabel, row.isBase)
                  : row.label}
                depth={row.depth}
                tree={row.tree}
                color={rowColor}
                subtreeCollapsed={row.subtreeCollapsed}
                toggleLabel={toggleLabelForRow(row)}
                onToggle={row.toggleKey ? () => toggleNode(row) : undefined}
                titleClass="flex min-w-0 items-center overflow-hidden"
              >
                <span class="flex min-w-0 flex-1 items-center overflow-hidden">
                  {#if row.kind === 'run'}
                    {@const runModel =
                      row.runID === baseRun.id
                        ? baseRun.model
                        : (targetRuns.find(t => t.id === row.runID)?.model ??
                          row.modelLabel)}
                    <EvalFamilyIcon
                      model={runModel}
                      color={rowColor}
                      size={13}
                      class="mr-1.5"
                    />
                  {/if}
                  <span
                    class="min-w-0 truncate"
                    class:eval-compare-tree__case-label={row.kind === 'case'}
                    class:eval-compare-tree__run-label={row.kind === 'run'}
                    class:text-base-content={row.depth === 0}
                    class:eval-compare-tree__child-label={row.depth > 0}
                  >
                    {row.label}
                  </span>
                  {#if row.kind === 'step'}
                    <span class="ml-1.5 inline-flex shrink-0 items-center">
                      <EvalStepIcon
                        kind={row.stepKind}
                        hasError={row.hasError}
                        color="var(--color-muted)"
                        tintOnError={true}
                      />
                    </span>
                  {/if}
                  {#if row.modelLabel}
                    <span class="ml-1.5 eval-compare-tree__model">
                      · {row.modelLabel}
                    </span>
                  {/if}
                  {#if row.isBase}
                    <span class="ml-1.5 shrink-0 text-secondary">· base</span>
                  {/if}
                  {#if row.qualifier}
                    <span
                      class="ml-1.5 shrink-0"
                      class:eval-qualifier--error={row.qualifierTone ===
                        'error'}
                      class:text-subtle={row.qualifierTone !== 'error'}
                    >
                      {row.qualifier}
                    </span>
                  {/if}
                  {#if row.kind === 'case' && (row.localTags?.length ?? 0) > 0}
                    <span
                      class="eval-tree-local-tags"
                      aria-label={`Local tags: ${row.localTags!.join(', ')}`}
                      title={row.localTags!.join(', ')}
                    >
                      <HugeiconsIcon
                        icon={Tag01Icon}
                        size={12}
                        strokeWidth={1.6}
                        class="shrink-0"
                        aria-hidden="true"
                      />
                      <span class="truncate">{row.localTags!.join(', ')}</span>
                    </span>
                  {/if}
                  {#if row.traceRef !== null}
                    <span class="ml-1 inline-flex shrink-0 items-center">
                      <StepTraceLink
                        variant="icon"
                        traceId={row.traceRef.traceId}
                        spanId={row.traceRef.spanId}
                      />
                    </span>
                  {/if}
                </span>
              </TreeRowIdentity>
            </td>

            {#each rowColumns as { col, colspan } (col.id)}
              {#if col.kind === 'grader'}
                {@const graderCell = row.graderCells.get(col.id)}
                {@const isImprovedCaseCell =
                  graderCell !== undefined &&
                  'status' in graderCell &&
                  graderCell.status === 'improved'}
                {@const graderTone =
                  row.graderTones?.get(col.id) ??
                  (isImprovedCaseCell
                    ? 'improved'
                    : (graderCell?.dot === 'fail' && !isImprovedCaseCell) ||
                        ((row.kind === 'run' || row.kind === 'repeat') &&
                          row.hasError)
                      ? 'fail'
                      : 'default')}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    graderCell,
                    row.depth > 0,
                    graderTone
                  )}
                </td>
              {:else if col.kind === 'passPowK'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    row.passPowKCell,
                    row.depth > 0,
                    row.passPowKCell?.dot === 'fail' ? 'fail' : 'default'
                  )}
                </td>
              {:else if col.kind === 'passAt1'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    row.passAt1Cell,
                    row.depth > 0,
                    row.passAt1Cell?.dot === 'fail' ? 'fail' : 'default'
                  )}
                </td>
              {:else if col.kind === 'steps'}
                {@const showGuides = stepsAxis.ticks.length > 0}
                {@const hasStepPreview = canSpanStepsPreview}
                <td
                  colspan={colspan > 1 ? colspan : undefined}
                  class="table-cell tabular-nums"
                  class:eval-steps-td={showGuides ||
                    Boolean(row.stepsBar) ||
                    hasStepPreview}
                  class:text-right={!showGuides &&
                    !row.stepsBar &&
                    !hasStepPreview}
                >
                  {#if showGuides || row.stepsBar || hasStepPreview}
                    <div
                      class="eval-steps-cell"
                      class:eval-steps-cell--preview={hasStepPreview}
                    >
                      {#if showGuides && !hasStepPreview}
                        <div class="eval-steps-plot" aria-hidden="true">
                          <WaterfallTimeGuides axis={stepsAxis} />
                        </div>
                      {/if}
                      {#if row.stepsBar}
                        {@const bar = row.stepsBar}
                        {@const rulerDenom =
                          maxTopLevelSteps > 0
                            ? maxTopLevelSteps
                            : bar.maxSteps}
                        {@const barRatio =
                          rulerDenom > 0
                            ? Math.min(
                                1,
                                Math.max(0, bar.stepCount / rulerDenom)
                              )
                            : 0}
                        {@const hasSegments =
                          bar.segments !== undefined && bar.segments.length > 0}
                        {@const unhydratedErrors =
                          !hasSegments && bar.steps.length === 0
                            ? collectUnhydratedStepErrorInfo(
                                stepErrorFacets?.matches ?? [],
                                stepErrorSelection,
                                {
                                  runID: bar.runID,
                                  caseID: bar.evalCaseID,
                                  compareKey: bar.caseID,
                                  resultID: bar.resultID,
                                }
                              )
                            : null}
                        {@const barHasError = hasSegments
                          ? Boolean(bar.hasError) ||
                            bar.segments!.some(seg => seg.hasError)
                          : bar.steps.length > 0
                            ? Boolean(bar.hasError) ||
                              bar.steps.some(isEvalStepFailed)
                            : Boolean(bar.hasError) ||
                              Boolean(bar.turnMask?.includes('E')) ||
                              (unhydratedErrors?.errorOrders.length ?? 0) > 0}
                        {@const barcodeRunLabel =
                          runDisplayNames?.get(bar.runID) ??
                          (bar.runID === baseRun.id
                            ? evalRunDisplayName(baseRun)
                            : (() => {
                                const t = targetRuns.find(
                                  r => r.id === bar.runID
                                )
                                return t ? evalRunDisplayName(t) : bar.runID
                              })())}
                        {#if hasSegments}
                          <StepsAggregateBar
                            segments={resolveCompareBarSegments(row, bar)}
                            {barRatio}
                            contiguous={row.kind !== 'case'}
                            groupLabel={row.kind === 'case'
                              ? `Steps across runs for ${row.label}`
                              : `Trials for ${row.label}`}
                            onSelectSegment={segID => {
                              pendingBarcodeReveal = null
                              setOpenCaseID(bar.caseID)
                              let targetID: string
                              if (row.kind === 'case') {
                                targetID = compareRunRowID(bar.caseID, segID)
                              } else {
                                addInnerKeys([
                                  compareRunRowID(bar.caseID, bar.runID),
                                ])
                                targetID = compareRepeatRowID(
                                  bar.caseID,
                                  bar.runID,
                                  segID
                                )
                              }
                              selectedRowID = targetID
                              focusAndScrollCompareRow(targetID)
                            }}
                            onSelectErrorTick={(segID, tick) => {
                              const compareRow = model.rows.find(
                                r => r.caseID === bar.caseID
                              )
                              const targetRunID =
                                row.kind === 'case' ? segID : bar.runID
                              const entry =
                                compareRow?.entriesByRunID.get(targetRunID)
                              if (!entry) return
                              const fallback = findFirstFailedResultAndTurn(
                                entry.evalCase.results
                              )
                              const targetResultID =
                                row.kind === 'case'
                                  ? (tick.resultID ??
                                    fallback?.resultID ??
                                    entry.evalCase.results[0]?.id ??
                                    null)
                                  : segID
                              const res = targetResultID
                                ? entry.evalCase.results.find(
                                    r => r.id === targetResultID
                                  )
                                : entry.evalCase.results[0]
                              const targetIndex =
                                tick.turnIndex ?? fallback?.turnIndex ?? 0
                              if (res && res.steps.length > 0) {
                                pendingBarcodeReveal = null
                                revealAndSelectCompareStep(
                                  bar.caseID,
                                  targetRunID,
                                  res.id,
                                  res.steps,
                                  targetIndex,
                                  undefined,
                                  true,
                                  true
                                )
                                return
                              }
                              const runRowID = compareRunRowID(
                                bar.caseID,
                                targetRunID
                              )
                              const keysToOpen = [runRowID]
                              let fallbackSelectID = runRowID
                              if (
                                entry.evalCase.results.length > 1 &&
                                targetResultID
                              ) {
                                const repID = compareRepeatRowID(
                                  bar.caseID,
                                  targetRunID,
                                  targetResultID
                                )
                                keysToOpen.push(repID)
                                fallbackSelectID = repID
                              }
                              setOpenCaseID(bar.caseID)
                              addInnerKeys(keysToOpen)
                              selectedRowID = fallbackSelectID
                              pendingBarcodeReveal = {
                                caseID: bar.caseID,
                                evalCaseID: entry.evalCase.id,
                                runID: targetRunID,
                                resultID: targetResultID,
                                targetIndex,
                                preferFailedStep: true,
                                focusFailedTool: true,
                              }
                              if (
                                entryNeedsStepHydration(entry) ||
                                entry.stepCount > 0
                              ) {
                                onRequestCaseSteps?.(
                                  targetRunID,
                                  entry.evalCase.id
                                )
                              }
                            }}
                          />
                        {:else}
                          <div
                            class="eval-steps-bar-box"
                            style:--bar-ratio={barRatio}
                          >
                            <StepsBarcode
                              variant="left"
                              stepCount={bar.stepCount}
                              maxSteps={bar.maxSteps}
                              steps={bar.steps}
                              turnCount={bar.turnCount ?? bar.stepCount}
                              turnMask={bar.turnMask}
                              matchedStepIDs={stepErrorActive
                                ? collectMatchedStepIDs(
                                    bar.steps,
                                    stepErrorSelection,
                                    stepErrorFacets?.matches ?? [],
                                    {
                                      runID: bar.runID,
                                      caseID: bar.evalCaseID,
                                      compareKey: bar.caseID,
                                      resultID: bar.resultID,
                                    }
                                  )
                                : null}
                              unhydratedErrorOrders={unhydratedErrors?.errorOrders}
                              matchedUnhydratedErrorOrders={unhydratedErrors?.matchedErrorOrders ??
                                null}
                              hasErrorFallback={Boolean(bar.hasError)}
                              runColor={runColors.get(bar.runID) ??
                                row.customDotColor ??
                                defaultEvalRunColor(
                                  bar.runID,
                                  themeSignal.value,
                                  bar.runID === baseRun.id
                                    ? baseRun.model
                                    : targetRuns.find(t => t.id === bar.runID)
                                        ?.model
                                )}
                              groupLabel={row.kind === 'repeat'
                                ? `Steps for ${barcodeRunLabel} ${row.label}`
                                : `Steps for ${row.label}`}
                              onSelectSlot={(slot, errorTick) => {
                                const isErrorJump =
                                  errorTick !== undefined ||
                                  slot.errorIndices.length > 0
                                const targetIndex =
                                  errorTick?.turnIndex ??
                                  slot.errorIndices[0] ??
                                  slot.startIndex
                                if (bar.steps.length > 0) {
                                  pendingBarcodeReveal = null
                                  revealAndSelectCompareStep(
                                    bar.caseID,
                                    bar.runID,
                                    bar.resultID,
                                    bar.steps,
                                    targetIndex,
                                    undefined,
                                    isErrorJump,
                                    isErrorJump
                                  )
                                } else {
                                  selectedRowID =
                                    row.kind === 'repeat'
                                      ? row.id
                                      : compareRunRowID(bar.caseID, bar.runID)
                                  setOpenCaseID(bar.caseID)
                                  addInnerKeys(
                                    row.kind === 'repeat' && bar.resultID
                                      ? [
                                          compareRunRowID(
                                            bar.caseID,
                                            bar.runID
                                          ),
                                          row.id,
                                        ]
                                      : [compareRunRowID(bar.caseID, bar.runID)]
                                  )
                                  pendingBarcodeReveal = {
                                    caseID: bar.caseID,
                                    evalCaseID: bar.evalCaseID,
                                    runID: bar.runID,
                                    resultID: bar.resultID,
                                    targetIndex,
                                    preferFailedStep: isErrorJump,
                                    focusFailedTool: isErrorJump,
                                  }
                                  if (bar.stepCount > 0) {
                                    onRequestCaseSteps?.(
                                      bar.runID,
                                      bar.evalCaseID
                                    )
                                  }
                                }
                              }}
                            />
                          </div>
                        {/if}
                        <span
                          class="eval-steps-cell__count tabular-nums"
                          class:text-error={barHasError}
                          class:eval-cell--subtle={!barHasError &&
                            row.depth > 0}
                          class:text-base-content={!barHasError &&
                            row.depth === 0}
                        >
                          {bar.stepCount.toLocaleString()}
                        </span>
                      {:else if hasStepPreview && row.inputPreview}
                        <span
                          class="eval-steps-cell__preview min-w-0 flex-1 truncate text-left"
                          title={row.inputPreview}
                        >
                          {#if /^\s*[[{]/.test(row.inputPreview)}
                            <ValueSyntax
                              tokens={compactValueTokens(
                                row.inputPreview,
                                true
                              )}
                            />
                          {:else}
                            <span class="text-subtle">{row.inputPreview}</span>
                          {/if}
                        </span>
                      {/if}
                    </div>
                  {:else if row.stepsCell.text}
                    <span
                      class={row.stepsCell.hasError
                        ? 'text-error'
                        : 'eval-cell--subtle'}
                    >
                      {row.stepsCell.text}
                    </span>
                  {/if}
                </td>
              {:else}
                {@const cell = cellForColumn(row, col)}
                {@const isToolErrorCell =
                  col.kind === 'tools' && Boolean(cell?.hasError)}
                <td
                  class="table-cell truncate"
                  class:text-right={col.numeric}
                  class:tabular-nums={col.numeric}
                  class:text-error={isToolErrorCell}
                  class:eval-cell--subtle={!isToolErrorCell &&
                    ((row.depth > 0 && col.numeric) || Boolean(cell?.subtle))}
                >
                  {#if cell && cell.text}
                    {#if cell.hasError && col.kind !== 'tools'}
                      <span
                        class="inline-flex items-center justify-end gap-1.5"
                      >
                        <span class="eval-dot eval-dot--fail" aria-hidden="true"
                        ></span>
                        <span>{cell.text}</span>
                      </span>
                    {:else}
                      {cell.text}
                    {/if}
                  {/if}
                </td>
              {/if}
            {/each}
          </tr>
        {:else}
          <tr class="table-row">
            <td
              colspan={1 + activeColumns.length}
              class="p-6 text-sm text-subtle"
            >
              {hasActiveSearch && searchMatchedRows.length === 0
                ? 'No test cases match the current search.'
                : selectedOutcomes.size > 0 &&
                    !stepErrorActive &&
                    !hasExtraCompareFilters
                  ? 'No test cases match the selected outcomes.'
                  : 'No test cases match the current filter.'}
            </td>
          </tr>
        {/each}
      {/snippet}
    </ResizableTable>
  {/if}
</div>

<style lang="postcss">
  @reference "../../app.css";

  .eval-compare-tree {
    --waterfall-gutter-col: 18px;
    --waterfall-gutter-tail: 2px;
    @apply flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-base-100;
  }

  .eval-compare-tree :global(.pane-header__top > .pane-header__title-action) {
    min-width: 0;
    flex: 0 1 auto;
  }

  .eval-compare-tree__title-actions {
    @apply flex min-w-0 max-w-full items-center gap-1.5;
  }

  .eval-compare-tree__exit-pill {
    @apply inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-full border-0 font-normal whitespace-nowrap transition-colors;
    height: 1.5rem;
    min-height: 1.5rem;
    padding-inline: 0.5rem;
    font-size: 0.75rem;
    line-height: 1rem;
    color: var(--color-base-content);
    background-color: color-mix(
      in srgb,
      var(--color-highlight-low) 65%,
      transparent
    );
  }

  @media (hover: hover) {
    .eval-compare-tree__exit-pill:hover {
      background-color: var(--color-highlight-low);
      color: var(--color-base-content);
    }
  }

  .eval-compare-tree__exit-pill:focus-visible {
    background-color: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  .eval-compare-tree :global(.table-cell) {
    padding-inline: 0.5rem;
  }

  .eval-compare-tree :global(tr[data-eval-compare-row-id]) {
    scroll-margin-top: var(--table-row-h, 2.5rem);
  }

  .eval-compare-tree__th-help-group {
    @apply flex min-w-0 items-center justify-end gap-0.5;
  }

  .eval-compare-tree__th-help-group :global(.table-sort) {
    width: auto;
    flex: 0 1 auto;
  }

  .eval-compare-tree__th-help-btn {
    @apply inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded-full transition-colors;
    color: var(--color-subtle);
  }

  .eval-compare-tree__th-help-btn:hover,
  .eval-compare-tree__th-help-btn:focus-visible {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .eval-compare-tree__th-help-btn:focus-visible {
    outline: 2px solid var(--color-primary);
    outline-offset: -1px;
  }

  .eval-compare-tree__empty {
    @apply flex flex-1 items-center justify-center p-6 text-center;
  }

  .eval-compare-tree__errors {
    @apply flex flex-col gap-1 px-4 py-2 text-xs;
  }

  .eval-compare-tree__error-row {
    @apply flex min-w-0 items-center justify-between gap-2;
  }

  .eval-compare-tree__tree-cell {
    padding-block: 0;
    padding-inline: 0.5rem;
  }

  .eval-compare-tree__first-head {
    padding-left: calc(
      0.5rem + var(--waterfall-gutter-col) + var(--waterfall-gutter-tail) +
        0.25rem
    );
  }

  .eval-compare-tree__child-label {
    color: var(--color-subtle);
  }

  .eval-compare-tree__case-label {
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-compare-tree__run-label {
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-compare-tree__model {
    @apply min-w-0 truncate;
    flex: 0 100 auto;
    min-width: 0;
    color: var(--color-subtle);
  }

  .eval-grader-cell {
    @apply inline-flex items-center justify-end gap-1.5 whitespace-nowrap tabular-nums;
    color: var(--color-base-content);
  }

  .eval-grader-cell__qual {
    color: var(--color-subtle);
  }

  .eval-grader-cell--child,
  .eval-grader-cell--child .eval-grader-cell__qual,
  .eval-cell--subtle {
    color: var(--color-subtle);
  }

  .eval-qualifier--error {
    color: var(--color-error);
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-dot--fail {
    background-color: var(--color-error);
  }

  .eval-dot--improved {
    background-color: var(--color-success);
  }

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }

  .eval-tree-local-tags {
    @apply ml-2 inline-flex max-w-44 items-center gap-1 font-normal;
    flex: 0 100 auto;
    min-width: 0;
    font-size: var(--text-sm);
    color: var(--color-subtle);
  }
</style>
