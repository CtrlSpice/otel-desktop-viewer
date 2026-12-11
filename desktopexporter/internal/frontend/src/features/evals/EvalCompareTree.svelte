<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Cancel01Icon,
    FilterIcon,
    GitCompareIcon,
    HelpCircleIcon,
    Tag01Icon,
    UnfoldLessIcon,
    UnfoldMoreIcon,
  } from '@hugeicons/core-free-icons'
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
  import { themeSignal } from '@/state/theme.svelte'
  import type { EvalRunDetail, EvalStepErrorFacets } from '@/types/eval-types'
  import { evalRunDisplayName, formatCompareRunTitle } from './eval-format'
  import StepsBarcode from './StepsBarcode.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import StepTraceLink from './StepTraceLink.svelte'
  import {
    findClosestVisibleStepID,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalUserSelectedStep,
  } from './eval-steps'
  import {
    collectMatchedStepIDs,
    collectMatchingCompareKeys,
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
    computeTreeAriaPositions,
    evalTreeRowDotColor,
    resolveTreeRowKeyAction,
    resultStepCount,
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
    compareRunRowID,
    compareStepRowID,
    computeCompareFooterTotals,
    countCompareOutcomes,
    defaultEvalCompareTreeSort,
    defaultEvalRunColor,
    expandableCompareCaseKeys,
    expandableCompareStepKeys,
    filterEvalCompareRows,
    parseCompareRowID,
    sortEvalCompareTreeCases,
    type EvalCompareCaseEntry,
    type EvalCompareColumnDef,
    type EvalCompareOutcomeCategory,
    type EvalCompareSort,
    type EvalCompareTreeRow,
  } from './eval-compare'
  import {
    collectCompareStoredFacets,
    collectLocalAnnotationFacets,
  } from './eval-annotations'
  import EvalTreeFilterSections from './EvalTreeFilterSections.svelte'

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

  type Props = {
    baseRun: EvalRunDetail
    baseDisplayName?: string
    runDisplayNames?: ReadonlyMap<string, string>
    targetRuns: readonly EvalRunDetail[]
    runColors: ReadonlyMap<string, string>
    selectedRowID?: string | null
    pendingTargets?: boolean
    hasActiveSearch?: boolean
    compareErrors?: readonly EvalCompareRunError[]
    stepErrorFacets?: EvalStepErrorFacets | null
    stepErrorFacetsError?: string | null
    disabledDefaultColumnIDs?: SvelteSet<string>
    enabledOptionalColumnIDs?: SvelteSet<string>
    onRetryStepErrorFacets?: () => void
    onRetryCompareRun?: (runID: string) => void
    onRemoveCompareRun?: (runID: string) => void
    onRequestCaseSteps?: (runID: string, caseID: string) => void
    onExpandAllSteps?: (
      pairs: readonly { readonly runID: string; readonly caseID: string }[]
    ) => void
    onCollapseAllSteps?: () => void
    onSelectStepRange?: (jump: EvalStepJumpRequest) => void
    onFilterFocus?: (target: EvalFocusedStep | null) => void
    onStepErrorSelectionChange?: (selection: EvalStepErrorSelection) => void
    onExitCompare?: () => void
  }

  let {
    baseRun: incomingBase,
    baseDisplayName,
    runDisplayNames,
    targetRuns,
    runColors,
    selectedRowID = $bindable<string | null>(null),
    pendingTargets = false,
    hasActiveSearch = false,
    compareErrors = [],
    stepErrorFacets = null,
    stepErrorFacetsError = null,
    disabledDefaultColumnIDs: providedDisabledDefaultColumnIDs,
    enabledOptionalColumnIDs: providedEnabledOptionalColumnIDs,
    onRetryStepErrorFacets,
    onRetryCompareRun,
    onRemoveCompareRun,
    onRequestCaseSteps,
    onExpandAllSteps,
    onCollapseAllSteps,
    onSelectStepRange,
    onFilterFocus,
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
      entry.stepCount > 0 &&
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
  let stepJumpSeq = 0
  let stepFocusSeq = 0

  const collapsedCaseKeys = new SvelteSet<string>()
  const expandedStepRunKeys = new SvelteSet<string>()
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

  let model = $derived(buildEvalComparison(baseRun, targetRuns))
  let catalog = $derived(buildEvalCompareColumnCatalog(model))
  let pickerOptions = $derived(compareColumnOptionsForPicker(catalog))

  function isDefaultColumn(col: EvalCompareColumnDef): boolean {
    if (col.kind === 'steps') return true
    if (col.kind === 'passPowK' || col.kind === 'passAt1') return true
    if (col.kind === 'grader') return col.key === model.primaryGraderName
    return false
  }

  let activeColumnIDs = $derived(
    catalog.flatMap(col => {
      const enabled = isDefaultColumn(col)
        ? !disabledDefaultColumnIDs.has(col.id)
        : enabledOptionalColumnIDs.has(col.id)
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

  let rows = $derived(
    buildEvalCompareTreeRows(
      model,
      sortedVisibleCases,
      collapsedCaseKeys,
      expandedStepRunKeys,
      runColors,
      themeSignal.value,
      collapsedStepKeys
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

  let expandableCaseKeys = $derived(
    expandableCompareCaseKeys(model, sortedVisibleCases)
  )
  let expandableStepKeys = $derived(
    expandableCompareStepKeys(model, sortedVisibleCases)
  )
  let totals = $derived(computeCompareFooterTotals(model, sortedVisibleCases))

  let regressedCaseIDs = $derived(
    sortedVisibleCases.flatMap(r =>
      compareCaseStatus(r, model) === 'regressed' ? [r.caseID] : []
    )
  )
  let regressedSet = $derived(new Set(regressedCaseIDs))

  let lastBaseRef: EvalRunDetail | null = null
  let lastTargetRefs: readonly EvalRunDetail[] = []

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

  $effect.pre(() => {
    const baseChanged = baseRun.id !== lastBaseID
    if (baseChanged) {
      lastBaseID = baseRun.id
      lastBaseRef = baseRun
      lastTargetRefs = targetRuns
      lastCompareSnapshots = new Map()
      userSort = null
      collapsedCaseKeys.clear()
      expandedStepRunKeys.clear()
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
      const nextSnapshots = new Map<string, CaseHydrationSnapshot>()
      for (const compareRow of model.rows) {
        for (const run of model.runs) {
          const entry = compareRow.entriesByRunID.get(run.id)
          if (!entry) continue
          const snapKey = `${encodeURIComponent(run.id)}:${encodeURIComponent(entry.evalCase.id)}`
          nextSnapshots.set(snapKey, entryHydrationSnapshot(entry))
        }
      }
      lastCompareSnapshots = nextSnapshots
    } else if (runsRefsChanged(baseRun, targetRuns)) {
      lastBaseRef = baseRun
      lastTargetRefs = targetRuns
      const nextSnapshots = new Map<string, CaseHydrationSnapshot>()
      const pairs: { readonly runID: string; readonly caseID: string }[] = []
      for (const compareRow of model.rows) {
        for (const run of model.runs) {
          const entry = compareRow.entriesByRunID.get(run.id)
          if (!entry) continue
          const snapKey = `${encodeURIComponent(run.id)}:${encodeURIComponent(entry.evalCase.id)}`
          const snap = entryHydrationSnapshot(entry)
          nextSnapshots.set(snapKey, snap)
          const runKey = compareRunRowID(compareRow.caseID, run.id)
          if (!expandedStepRunKeys.has(runKey) || snap.hydrated) continue
          const prev = lastCompareSnapshots.get(snapKey)
          if (!prev || prev.sig !== snap.sig || prev.hydrated) {
            pairs.push({ runID: run.id, caseID: entry.evalCase.id })
          }
        }
      }
      lastCompareSnapshots = nextSnapshots
      if (pairs.length > 0) {
        untrack(() => onExpandAllSteps?.(pairs))
      }
    }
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
        ? ((parsed.kind === 'step' && parsed.runID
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
      if (!isDefaultColumn(col)) {
        if (chosen.has(col.id)) enabledOptionalColumnIDs.add(col.id)
        else enabledOptionalColumnIDs.delete(col.id)
      } else if (chosen.has(col.id)) {
        disabledDefaultColumnIDs.delete(col.id)
      } else {
        disabledDefaultColumnIDs.add(col.id)
      }
    }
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
      userSort = { key, direction: 'asc' }
    }
  }

  function toggleNode(row: EvalCompareTreeRow) {
    const key = row.toggleKey
    if (!key) return
    if (row.kind === 'case') {
      if (collapsedCaseKeys.has(key)) collapsedCaseKeys.delete(key)
      else collapsedCaseKeys.add(key)
      return
    }
    if (row.kind === 'step') {
      if (collapsedStepKeys.has(key)) collapsedStepKeys.delete(key)
      else collapsedStepKeys.add(key)
      return
    }
    if (row.kind === 'run') {
      if (expandedStepRunKeys.has(key)) {
        expandedStepRunKeys.delete(key)
      } else {
        expandedStepRunKeys.add(key)
        if (row.runID) {
          const entry = model.rows
            .find(r => r.caseID === row.caseID)
            ?.entriesByRunID.get(row.runID)
          if (entry && entryNeedsStepHydration(entry)) {
            onRequestCaseSteps?.(row.runID, entry.evalCase.id)
          }
        }
      }
    }
  }

  function collapseAll() {
    collapsedCaseKeys.clear()
    expandedStepRunKeys.clear()
    collapsedStepKeys.clear()
    for (const key of expandableCaseKeys) {
      collapsedCaseKeys.add(key)
    }
    onCollapseAllSteps?.()
  }

  function expandAll() {
    collapsedCaseKeys.clear()
    expandedStepRunKeys.clear()
    collapsedStepKeys.clear()
    for (const key of expandableStepKeys) {
      expandedStepRunKeys.add(key)
    }
    const pairs: { readonly runID: string; readonly caseID: string }[] = []
    for (const row of sortedVisibleCases) {
      for (const run of model.runs) {
        const entry = row.entriesByRunID.get(run.id)
        if (entry && entryNeedsStepHydration(entry)) {
          pairs.push({ runID: run.id, caseID: entry.evalCase.id })
        }
      }
    }
    if (pairs.length > 0) {
      onExpandAllSteps?.(pairs)
    }
  }

  function syncCompareFilterSelection() {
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
    selectedRowID = compareCaseRowID(targetRow.caseID)
    onFilterFocus?.(focusForCompareRow(targetRow, nextSelection))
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
  }

  function selectCompareRow(targetRow: EvalCompareTreeRow) {
    selectedRowID = targetRow.id
    if (
      stepErrorActive &&
      (targetRow.kind === 'case' || targetRow.kind === 'run')
    ) {
      const compareRow = sortedVisibleCases.find(
        r => r.caseID === targetRow.caseID
      )
      if (compareRow) {
        const focus = focusForCompareRow(
          compareRow,
          stepErrorSelection,
          targetRow.kind === 'run' ? (targetRow.runID ?? null) : null
        )
        if (focus) onFilterFocus?.(focus)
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
    const rowID = compareCaseRowID(caseID)
    selectedRowID = rowID
    if (stepErrorActive) {
      const compareRow = sortedVisibleCases.find(r => r.caseID === caseID)
      if (compareRow) {
        const focus = focusForCompareRow(compareRow, stepErrorSelection)
        if (focus) onFilterFocus?.(focus)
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

  export function syncStepSelectionRowID(
    target: EvalUserSelectedStep
  ): string | null {
    const targetCaseID = target.compareCaseID ?? target.caseID
    if (selectedCaseID !== targetCaseID) return null
    const entry = model.rows
      .find(r => r.caseID === targetCaseID)
      ?.entriesByRunID.get(target.runID)
    if (!entry) return null
    const res = target.resultID
      ? entry.evalCase.results.find(item => item.id === target.resultID)
      : entry.evalCase.results.length === 1
        ? entry.evalCase.results[0]
        : undefined
    if (!res) return null
    const currentRow = rows.find(r => r.id === selectedRowID)
    if (currentRow?.kind === 'run') return null
    const exactID = compareStepRowID(
      targetCaseID,
      target.runID,
      res.id,
      target.stepID
    )
    if (rows.some(r => r.id === exactID)) {
      return exactID
    }
    if (currentRow?.kind !== 'step') return null
    const visibleStepIDs = new Set<string>()
    for (const row of rows) {
      if (
        row.kind === 'step' &&
        row.caseID === targetCaseID &&
        row.runID === target.runID &&
        row.resultID === res.id
      ) {
        visibleStepIDs.add(row.id)
      }
    }
    if (visibleStepIDs.size === 0) return null
    const closestID = findClosestVisibleStepID(res.steps, target.stepID, id =>
      visibleStepIDs.has(
        compareStepRowID(targetCaseID, target.runID, res.id, id)
      )
    )
    return closestID !== null
      ? compareStepRowID(targetCaseID, target.runID, res.id, closestID)
      : null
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

  function toggleLabelForRow(row: EvalCompareTreeRow): string | undefined {
    if (!row.toggleKey) return undefined
    const action = row.subtreeCollapsed ? 'Expand' : 'Collapse'
    const count = row.tree.childrenCount
    const childNoun =
      row.kind === 'case'
        ? count === 1
          ? 'run'
          : 'runs'
        : count === 1
          ? 'step'
          : 'steps'
    return `${action} ${row.label}, ${count} ${childNoun}`
  }
</script>

{#snippet renderGraderContent(
  cell: EvalGraderCell | undefined,
  isChild: boolean,
  isFail: boolean = false
)}
  {#if cell && (cell.valueText || cell.qualifier)}
    <span
      class="eval-grader-cell"
      class:eval-grader-cell--child={isChild && !isFail}
      class:eval-grader-cell--fail={isFail}
    >
      {cell.valueText}{#if cell.qualifier}<span class="eval-grader-cell__qual">
          {cell.valueText ? ` ${cell.qualifier}` : cell.qualifier}
        </span>{/if}
    </span>
  {/if}
{/snippet}

<div bind:this={hostEl} class="eval-compare-tree">
  <PaneHeader
    pill
    mode="title"
    title={baseRun.dataset.trim() || 'Compare'}
    ariaLabel="Evaluation comparison"
  >
    {#snippet leading()}
      <HugeiconsIcon
        icon={GitCompareIcon}
        size={16}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    {/snippet}

    {#snippet titleTrailing()}
      {#if onExitCompare}
        {@const totalRunCount = 1 + targetRuns.length}
        <button
          type="button"
          class="eval-compare-tree__exit-pill"
          aria-label="Exit compare mode"
          title="Exit compare"
          onclick={onExitCompare}
        >
          <span class="tabular-nums">
            {totalRunCount === 1 ? '1 run' : `${totalRunCount} runs`}
          </span>
          <HugeiconsIcon
            icon={Cancel01Icon}
            size={12}
            strokeWidth={1.75}
            aria-hidden="true"
          />
        </button>
      {/if}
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
        <div
          class="header-icon-controls"
          role="group"
          aria-label="Tree disclosure"
        >
          <button
            type="button"
            class="btn btn-xs chart-header-control tooltip tooltip-left"
            onclick={collapseAll}
            disabled={expandableCaseKeys.length === 0 &&
              expandableStepKeys.length === 0}
            aria-label="Collapse all"
            data-tip="Collapse all"
          >
            <HugeiconsIcon
              icon={UnfoldLessIcon}
              size="1em"
              strokeWidth={1.5}
              class="h-4 w-4"
              aria-hidden="true"
            />
          </button>
          <button
            type="button"
            class="btn btn-xs chart-header-control tooltip tooltip-left"
            onclick={expandAll}
            disabled={expandableCaseKeys.length === 0 &&
              expandableStepKeys.length === 0}
            aria-label="Expand all"
            data-tip="Expand all"
          >
            <HugeiconsIcon
              icon={UnfoldMoreIcon}
              size="1em"
              strokeWidth={1.5}
              class="h-4 w-4"
              aria-hidden="true"
            />
          </button>
        </div>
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
      storageKey="eval-compare-tree:widths:v12"
      caption="Evaluation run comparison"
      pinnedCount={1}
      fillColumn="case"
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
            <th
              scope="col"
              data-col-id={col.id}
              class="table-cell"
              class:text-right={col.numeric}
              aria-sort={effectiveSort.key === col.id
                ? effectiveSort.direction === 'asc'
                  ? 'ascending'
                  : 'descending'
                : 'none'}
            >
              {#if col.helpText}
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
                    <HugeiconsIcon
                      icon={HelpCircleIcon}
                      size={12}
                      strokeWidth={1.6}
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
          {@const isFailedRow = row.dot === 'fail' || row.hasError}
          {@const dotColor =
            row.kind === 'case'
              ? isFailedRow
                ? 'var(--color-error)'
                : row.dot === 'pass'
                  ? 'var(--eval-pass-color)'
                  : 'var(--color-muted)'
              : evalTreeRowDotColor(row)}
          {@const stepRunColor =
            (row.runID ? runColors.get(row.runID) : undefined) ??
            (row.kind === 'run' ? row.customDotColor : undefined) ??
            (row.runID
              ? defaultEvalRunColor(row.runID, themeSignal.value)
              : 'var(--color-primary)')}
          <tr
            class="table-row item-state"
            class:table-row--selected={selectedRowID === row.id}
            aria-level={ariaMeta?.level}
            aria-posinset={ariaMeta?.posInSet}
            aria-setsize={ariaMeta?.setSize}
            aria-selected={selectedRowID === row.id}
            aria-expanded={row.toggleKey ? !row.subtreeCollapsed : undefined}
            data-eval-compare-row-id={row.id}
            data-selectable-row
            use:floatingTooltip={row.tooltip}
            use:selectableTableRow={{
              selected: selectedRowID === row.id,
              arrowMove: false,
              onSelect: () => {
                selectCompareRow(row)
              },
            }}
            onkeydown={event => handleRowKeydown(event, row)}
          >
            <td
              class="table-cell eval-compare-tree__tree-cell"
              class:table-cell--pinned={layout.pinned.case !== undefined}
              style:left="{layout.pinned.case}px"
            >
              <TreeRowIdentity
                name={row.kind === 'run'
                  ? formatCompareRunTitle(row.label, row.modelLabel, row.isBase)
                  : row.label}
                depth={row.depth}
                tree={row.tree}
                color={row.kind === 'run' ? stepRunColor : dotColor}
                subtreeCollapsed={row.subtreeCollapsed}
                toggleLabel={toggleLabelForRow(row)}
                onToggle={row.toggleKey ? () => toggleNode(row) : undefined}
                titleClass="flex min-w-0 items-center overflow-hidden"
              >
                <span class="flex min-w-0 flex-1 items-center overflow-hidden">
                  <span
                    class="min-w-0 truncate"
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
                        tintOnError={false}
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
                        traceID={row.traceRef.traceID}
                        spanID={row.traceRef.spanID}
                      />
                    </span>
                  {/if}
                </span>
              </TreeRowIdentity>
            </td>

            {#each activeColumns as col (col.id)}
              {#if col.kind === 'grader'}
                {@const graderCell = row.graderCells.get(col.id)}
                {@const isImprovedCaseCell =
                  graderCell !== undefined &&
                  'status' in graderCell &&
                  graderCell.status === 'improved'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    graderCell,
                    row.depth > 0,
                    (graderCell?.dot === 'fail' && !isImprovedCaseCell) ||
                      (row.kind === 'run' && row.hasError)
                  )}
                </td>
              {:else if col.kind === 'passPowK'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    row.passPowKCell,
                    row.depth > 0,
                    false
                  )}
                </td>
              {:else if col.kind === 'passAt1'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    row.passAt1Cell,
                    row.depth > 0,
                    false
                  )}
                </td>
              {:else if col.kind === 'steps'}
                <td class="table-cell text-left tabular-nums">
                  {#if row.stepsBar}
                    {@const bar = row.stepsBar}
                    <StepsBarcode
                      variant="left"
                      stepCount={bar.stepCount}
                      maxSteps={bar.maxSteps}
                      steps={bar.steps}
                      matchedStepIDs={stepErrorActive
                        ? collectMatchedStepIDs(
                            bar.steps,
                            stepErrorSelection,
                            stepErrorFacets?.matches ?? []
                          )
                        : null}
                      runColor={runColors.get(bar.runID) ??
                        row.customDotColor ??
                        defaultEvalRunColor(bar.runID, themeSignal.value)}
                      groupLabel={`Steps for ${row.label}`}
                      onSelectSlot={slot => {
                        selectedRowID = compareCaseRowID(bar.caseID)
                        if (
                          bar.steps.length < bar.stepCount &&
                          bar.stepCount > 0
                        ) {
                          onRequestCaseSteps?.(bar.runID, bar.evalCaseID)
                        }
                        onSelectStepRange?.({
                          nonce: ++stepJumpSeq,
                          runID: bar.runID,
                          caseID: bar.caseID,
                          resultID: bar.resultID,
                          startIndex: slot.startIndex,
                          endIndex: slot.endIndex,
                        })
                      }}
                    />
                  {:else if row.stepsCell.text}
                    <span class="eval-cell--subtle">{row.stepsCell.text}</span>
                  {/if}
                </td>
              {:else}
                {@const cell = cellForColumn(row, col)}
                <td
                  class="table-cell truncate"
                  class:text-right={col.numeric}
                  class:tabular-nums={col.numeric}
                  class:eval-cell--subtle={(row.depth > 0 && col.numeric) ||
                    Boolean(cell?.subtle)}
                >
                  {#if cell && cell.text}
                    {#if cell.hasError}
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

      {#snippet footer(layout)}
        <tr
          class="eval-compare-tree__totals"
          aria-label="Totals for shown test cases"
        >
          <th
            scope="row"
            class="table-cell eval-compare-tree__first-head text-left font-normal text-base-content"
            class:table-cell--pinned={layout.pinned.case !== undefined}
            style:left="{layout.pinned.case}px"
          >
            Total
            <span class="ml-1 tabular-nums text-subtle">
              [{totals.caseCount}]
            </span>
          </th>
          {#each activeColumns as col (col.id)}
            {#if col.kind === 'grader'}
              <td class="table-cell truncate text-right tabular-nums">
                {@render renderGraderContent(
                  totals.graderCells.get(col.id),
                  false
                )}
              </td>
            {:else if col.kind === 'passPowK'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.passPowKText || undefined}
              >
                {totals.passPowKText}
              </td>
            {:else if col.kind === 'passAt1'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.passAt1Text || undefined}
              >
                {totals.passAt1Text}
              </td>
            {:else if col.kind === 'steps'}
              <td class="table-cell"></td>
            {:else if col.kind === 'duration'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.durationText || undefined}
              >
                {totals.durationText}
              </td>
            {:else if col.kind === 'tools'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.toolsText || undefined}
              >
                {totals.toolsText}
              </td>
            {:else if col.kind === 'tokens'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.tokensText || undefined}
              >
                {totals.tokensText}
              </td>
            {:else if col.kind === 'cost'}
              <td
                class="table-cell truncate text-right tabular-nums"
                title={totals.costText || undefined}
              >
                {totals.costText}
              </td>
            {:else}
              <td class="table-cell"></td>
            {/if}
          {/each}
        </tr>
      {/snippet}
    </ResizableTable>
  {/if}
</div>

<style lang="postcss">
  @reference "../../app.css";

  .eval-compare-tree {
    @apply flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-base-100;
  }

  .eval-compare-tree__exit-pill {
    @apply inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-md border-0 px-2 text-xs font-normal whitespace-nowrap transition-colors;
    background-color: color-mix(
      in oklab,
      var(--color-base-content) 7%,
      transparent
    );
    color: var(--color-subtle);
  }

  .eval-compare-tree__exit-pill:hover,
  .eval-compare-tree__exit-pill:focus-visible {
    background-color: color-mix(
      in oklab,
      var(--color-base-content) 12%,
      transparent
    );
    color: var(--color-base-content);
  }

  .eval-compare-tree :global(.table-cell) {
    padding-inline: 0.5rem;
  }

  .eval-compare-tree__th-help-group {
    @apply flex min-w-0 items-center justify-end gap-0.5;
  }

  .eval-compare-tree__th-help-group :global(.table-sort) {
    width: auto;
    flex: 0 1 auto;
  }

  .eval-compare-tree__th-help-btn {
    @apply inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded transition-colors;
    color: var(--color-subtle);
  }

  .eval-compare-tree__th-help-btn:hover,
  .eval-compare-tree__th-help-btn:focus-visible {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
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

  .eval-compare-tree :global(.resizable-table__table tfoot) {
    position: sticky;
    bottom: 0;
    z-index: 5;
    background-color: var(--color-base-100);
  }

  .eval-compare-tree :global(.resizable-table__table tfoot :is(th, td)) {
    font-weight: 400;
  }

  .eval-compare-tree__totals {
    height: var(--table-row-h);
  }

  .eval-compare-tree__child-label {
    color: var(--color-subtle);
  }

  .eval-compare-tree__run-label {
    flex: 0 1 auto;
    min-width: min(6.5rem, 50%);
  }

  .eval-compare-tree__model {
    @apply min-w-0 truncate;
    flex: 0 2 auto;
    min-width: min(5rem, 45%);
    color: var(--color-subtle);
  }

  .eval-grader-cell {
    @apply whitespace-nowrap tabular-nums;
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

  .eval-grader-cell--fail,
  .eval-grader-cell--fail .eval-grader-cell__qual {
    color: var(--color-error);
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

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }

  .eval-tree-local-tags {
    @apply ml-2 inline-flex min-w-0 max-w-44 shrink items-center gap-1 font-normal;
    font-size: var(--text-sm);
    color: var(--color-subtle);
  }
</style>
