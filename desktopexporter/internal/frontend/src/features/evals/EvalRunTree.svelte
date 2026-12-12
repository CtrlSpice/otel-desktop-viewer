<script module lang="ts">
  export { MAX_EXPAND_ALL_STEPS } from './eval-tree'
</script>

<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    FilterIcon,
    Tag01Icon,
    UnfoldLessIcon,
    UnfoldMoreIcon,
  } from '@hugeicons/core-free-icons'
  import PaneHeader from '@/components/shared/Layout/WorkspaceHeader.svelte'
  import ErrorNavigationBadge from '@/components/shared/Cards/ErrorNavigationBadge.svelte'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import ResizableTable, {
    type ResizableTableColumn,
  } from '@/components/shared/Tables/ResizableTable.svelte'
  import TableColumnsPicker from '@/components/shared/Tables/TableColumnsPicker.svelte'
  import TableSortButton from '@/components/shared/Tables/TableSortButton.svelte'
  import TableColumnHeading from '@/components/shared/Tables/TableColumnHeading.svelte'
  import { selectableTableRow } from '@/components/shared/Tables/selectable-table-row'
  import { escapeForSelector } from '@/components/shared/Tables/table-keyboard-nav'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import TreeRowIdentity from '@/components/shared/Tree/TreeRowIdentity.svelte'
  import type {
    EvalCase,
    EvalRunDetail,
    EvalStepErrorFacets,
  } from '@/types/eval-types'
  import {
    evalHeaderSubmeta,
    evalRunDisplayName,
    resolveRunCurrencyMode,
  } from './eval-format'
  import StepsBarcode from './StepsBarcode.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import StepTraceLink from './StepTraceLink.svelte'
  import {
    atomicTraceRef,
    findClosestVisibleStepID,
    type EvalFocusedStep,
    type EvalStepJumpRequest,
    type EvalUserSelectedStep,
  } from './eval-steps'
  import {
    collectMatchedStepIDs,
    collectMatchingSingleRunCaseIDs,
    evalStepToolKey,
    formatErrorPatternFacetTitle,
    formatToolErrorFacetTitle,
    hasActiveStepErrorFilter,
    resolveSingleRunFilterFocus,
    type EvalStepErrorSelection,
  } from './eval-step-error-filters'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'
  import {
    MAX_EXPAND_ALL_STEPS,
    buildEvalColumnCatalog,
    buildEvalTreeRows,
    columnOptionsForPicker,
    computeEvalRunFooterTotals,
    computeTreeAriaPositions,
    countCasesSteps,
    defaultEvalTreeSort,
    EMPTY_TEXT_CELL,
    evalCaseRowID,
    evalRepeatRowID,
    evalStepRowID,
    evalTreeRowDotColor,
    expandableTreeKeys,
    filterEvalRunCases,
    graderHasPassRule,
    isFailedTestCase,
    parseEvalCaseIDFromRowID,
    parseEvalToggleKey,
    resolveTreeRowKeyAction,
    resultStepCount,
    sortEvalCases,
    type EvalFooterTotals,
    type EvalGraderCell,
    type EvalTextCell,
    type EvalTreeColumnDef,
    type EvalTreeRow,
    type EvalTreeSort,
  } from './eval-tree'
  import {
    collectLocalAnnotationFacets,
    collectRunStoredFacets,
  } from './eval-annotations'
  import EvalTreeFilterSections from './EvalTreeFilterSections.svelte'

  type EvalCaseFilterMode = 'all' | 'failed'

  type Props = {
    run: EvalRunDetail
    displayName?: string
    hasActiveSearch?: boolean
    selectedRowID?: string | null
    runColor?: string
    stepErrorFacets?: EvalStepErrorFacets | null
    stepErrorFacetsError?: string | null
    disabledDefaultColumnIDs?: SvelteSet<string>
    enabledOptionalColumnIDs?: SvelteSet<string>
    onRetryStepErrorFacets?: () => void
    onRequestCaseSteps?: (runID: string, caseID: string) => void
    onExpandAllSteps?: (runID: string, caseIDs: readonly string[]) => void
    onCollapseAllSteps?: () => void
    onSelectStepRange?: (jump: EvalStepJumpRequest) => void
    onFilterFocus?: (target: EvalFocusedStep | null) => void
    onStepErrorSelectionChange?: (selection: EvalStepErrorSelection) => void
  }

  let {
    run: incomingRun,
    displayName: providedDisplayName,
    hasActiveSearch = false,
    selectedRowID = $bindable<string | null>(null),
    runColor,
    stepErrorFacets = null,
    stepErrorFacetsError = null,
    disabledDefaultColumnIDs: providedDisabledDefaultColumnIDs,
    enabledOptionalColumnIDs: providedEnabledOptionalColumnIDs,
    onRetryStepErrorFacets,
    onRequestCaseSteps,
    onExpandAllSteps,
    onCollapseAllSteps,
    onSelectStepRange,
    onFilterFocus,
    onStepErrorSelectionChange,
  }: Props = $props()

  // Retain the last valid run across outgoing branch teardown when the
  // persistent workspace header evaluates before main unmounts this tree.
  let retainedRun = $state.raw<EvalRunDetail>(untrack(() => incomingRun))
  $effect.pre(() => {
    if (incomingRun) retainedRun = incomingRun
  })
  let run = $derived(incomingRun ?? retainedRun)

  type CaseHydrationSnapshot = {
    readonly sig: string
    readonly hydrated: boolean
  }

  function caseHydrationSnapshot(tc: EvalCase): CaseHydrationSnapshot {
    return {
      sig: tc.results
        .map(res => `${encodeURIComponent(res.id)}:${resultStepCount(res)}`)
        .join(','),
      hydrated: tc.results.every(
        res => res.steps.length > 0 || resultStepCount(res) === 0
      ),
    }
  }

  let hostEl = $state<HTMLDivElement | null>(null)
  let userSort = $state<EvalTreeSort | null>(null)
  let lastRunID = $state<string | null>(null)
  let lastHydrationRunRef: EvalRunDetail | null = null
  let lastCaseHydrationSnapshots = new Map<string, CaseHydrationSnapshot>()
  let caseFilter = $state<EvalCaseFilterMode>('all')
  const selectedLocalTags = new SvelteSet<string>()
  let filterHasNote = $state(false)
  let filterUntagged = $state(false)
  const selectedStoredFacets = new SvelteSet<string>()
  const selectedToolKeys = new SvelteSet<string>()
  const selectedPatternKeys = new SvelteSet<string>()
  let toolSearch = $state('')
  let patternSearch = $state('')
  let filterOpenNonce = $state(0)
  let stepJumpSeq = 0
  let stepFocusSeq = 0

  const collapsedKeys = new SvelteSet<string>()
  const localDisabledDefaultColumnIDs = new SvelteSet<string>()
  const localEnabledOptionalColumnIDs = new SvelteSet<string>()
  let disabledDefaultColumnIDs = $derived(
    providedDisabledDefaultColumnIDs ?? localDisabledDefaultColumnIDs
  )
  let enabledOptionalColumnIDs = $derived(
    providedEnabledOptionalColumnIDs ?? localEnabledOptionalColumnIDs
  )

  const AUTO_COLLAPSE_STEP_THRESHOLD = 200

  function countRunStepRows(detail: EvalRunDetail): number {
    let count = 0
    for (const tc of detail.cases) {
      for (const res of tc.results) {
        count += resultStepCount(res)
      }
    }
    return count
  }

  function caseNeedsStepHydration(caseID: string): boolean {
    const tc = run.cases.find(item => item.id === caseID)
    if (!tc) return false
    return tc.results.some(
      res => res.steps.length === 0 && resultStepCount(res) > 0
    )
  }

  function isCaseExpandedForHydration(
    tc: EvalRunDetail['cases'][number]
  ): boolean {
    if (tc.results.length > 1) {
      return tc.results.some(
        res =>
          res.steps.length === 0 &&
          resultStepCount(res) > 0 &&
          !collapsedKeys.has(evalRepeatRowID(tc.id, res.id))
      )
    }
    return (
      tc.results.length === 1 &&
      tc.results[0]!.steps.length === 0 &&
      resultStepCount(tc.results[0]!) > 0 &&
      !collapsedKeys.has(evalCaseRowID(tc.id))
    )
  }

  $effect.pre(() => {
    if (run.id !== lastRunID) {
      lastRunID = run.id
      lastHydrationRunRef = run
      userSort = null
      caseFilter = 'all'
      selectedLocalTags.clear()
      filterHasNote = false
      filterUntagged = false
      selectedStoredFacets.clear()
      selectedToolKeys.clear()
      selectedPatternKeys.clear()
      toolSearch = ''
      patternSearch = ''
      collapsedKeys.clear()
      if (countRunStepRows(run) > AUTO_COLLAPSE_STEP_THRESHOLD) {
        for (const key of expandableTreeKeys(run)) {
          collapsedKeys.add(key)
        }
      } else {
        for (const tc of run.cases) {
          const caseKey = evalCaseRowID(tc.id)
          if (tc.results.length > 1) {
            for (const res of tc.results) {
              if (res.steps.length === 0 && resultStepCount(res) > 0) {
                collapsedKeys.add(evalRepeatRowID(tc.id, res.id))
              }
            }
          } else if (
            tc.results.length === 1 &&
            tc.results[0].steps.length === 0 &&
            resultStepCount(tc.results[0]) > 0
          ) {
            collapsedKeys.add(caseKey)
          }
        }
      }
      const firstCase = sortEvalCases(
        run.cases,
        defaultEvalTreeSort(run),
        run.graders[0] ?? null
      )[0]
      selectedRowID = firstCase ? evalCaseRowID(firstCase.id) : null
      lastCaseHydrationSnapshots = new Map(
        run.cases.map(tc => [tc.id, caseHydrationSnapshot(tc)])
      )
    } else if (run !== lastHydrationRunRef) {
      lastHydrationRunRef = run
      const nextSnapshots = new Map<string, CaseHydrationSnapshot>()
      const rehydrateIDs: string[] = []
      for (const tc of run.cases) {
        const snap = caseHydrationSnapshot(tc)
        nextSnapshots.set(tc.id, snap)
        if (!isCaseExpandedForHydration(tc)) continue
        const prev = lastCaseHydrationSnapshots.get(tc.id)
        if (!prev || prev.sig !== snap.sig || prev.hydrated) {
          rehydrateIDs.push(tc.id)
        }
      }
      lastCaseHydrationSnapshots = nextSnapshots
      if (rehydrateIDs.length > 0) {
        untrack(() => onExpandAllSteps?.(run.id, rehydrateIDs))
      }
    }
  })

  let primaryGraderName = $derived(run.graders[0] ?? null)
  let currencyMode = $derived(resolveRunCurrencyMode(run))
  let catalog = $derived(buildEvalColumnCatalog(run, currencyMode))
  let pickerOptions = $derived(columnOptionsForPicker(catalog))

  function isDefaultColumn(col: EvalTreeColumnDef): boolean {
    if (col.kind === 'steps') return true
    if (col.kind === 'grader') return col.key === primaryGraderName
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

  let effectiveSort = $derived.by<EvalTreeSort>(() => {
    if (userSort !== null) {
      if (
        userSort.key === 'name' ||
        catalog.some(col => col.id === userSort?.key)
      ) {
        return userSort
      }
    }
    return defaultEvalTreeSort(run)
  })

  let sortedCases = $derived(
    sortEvalCases(run.cases, effectiveSort, primaryGraderName)
  )

  let primaryHasPassRule = $derived(
    primaryGraderName !== null &&
      graderHasPassRule(run.cases, primaryGraderName, true)
  )

  let matchedCases = $derived(
    hasActiveSearch
      ? sortedCases.filter(tc => tc.matched !== false)
      : sortedCases
  )

  let failedCaseIDs = $derived(
    matchedCases.flatMap(tc =>
      isFailedTestCase(tc, primaryGraderName, primaryHasPassRule) ? [tc.id] : []
    )
  )
  let failedCaseSet = $derived(new Set(failedCaseIDs))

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

  let matchedStepCaseSet = $derived(
    collectMatchingSingleRunCaseIDs(
      stepErrorFacets?.matches ?? [],
      stepErrorSelection,
      run.id
    )
  )

  let localAnnotationFacets = $derived(
    collectLocalAnnotationFacets(matchedCases)
  )
  let storedAnnotationFacets = $derived(
    collectRunStoredFacets({ ...run, cases: matchedCases })
  )

  function filterVisibleCasesFor(
    statusFilter: EvalCaseFilterMode,
    selection: EvalStepErrorSelection
  ): EvalCase[] {
    const stepCaseSet = collectMatchingSingleRunCaseIDs(
      stepErrorFacets?.matches ?? [],
      selection,
      run.id
    )
    return filterEvalRunCases(run, matchedCases, {
      failedOnly: statusFilter === 'failed',
      primaryGrader: run.graders[0] ?? null,
      primaryHasPassRule,
      localTags: [...selectedLocalTags],
      hasNote: filterHasNote,
      untagged: filterUntagged,
      selectedStoredFacets: new Set(selectedStoredFacets),
      stepErrorCaseIDs: stepCaseSet,
    })
  }

  let visibleCases = $derived(
    filterVisibleCasesFor(caseFilter, stepErrorSelection)
  )
  let visibleCaseSet = $derived(new Set(visibleCases.map(tc => tc.id)))
  let visibleFailedCaseIDs = $derived(
    visibleCases.flatMap(tc => (failedCaseSet.has(tc.id) ? [tc.id] : []))
  )
  let visibleFailedCaseSet = $derived(new Set(visibleFailedCaseIDs))

  let rows = $derived(
    buildEvalTreeRows(run, visibleCases, collapsedKeys, currencyMode)
  )

  let rowAriaMeta = $derived(computeTreeAriaPositions(rows))

  $effect.pre(() => {
    if (rows.length === 0) {
      if (selectedRowID !== null) selectedRowID = null
      return
    }
    if (selectedRowID !== null && rows.some(r => r.id === selectedRowID)) {
      return
    }
    const parsedToggle = selectedRowID
      ? parseEvalToggleKey(selectedRowID)
      : null
    if (parsedToggle?.kind === 'step' && parsedToggle.stepID) {
      const tc = run.cases.find(item => item.id === parsedToggle.caseID)
      const res = parsedToggle.resultID
        ? tc?.results.find(item => item.id === parsedToggle.resultID)
        : tc?.results.length === 1
          ? tc.results[0]
          : undefined
      if (res) {
        const parentKey = parsedToggle.resultID
          ? evalRepeatRowID(parsedToggle.caseID, parsedToggle.resultID)
          : evalCaseRowID(parsedToggle.caseID)
        const visibleStepIDs = new Set<string>()
        for (const row of rows) {
          if (
            row.kind === 'step' &&
            row.stepID &&
            row.caseID === parsedToggle.caseID
          ) {
            visibleStepIDs.add(row.id)
          }
        }
        const closestID = findClosestVisibleStepID(
          res.steps,
          parsedToggle.stepID,
          id => visibleStepIDs.has(evalStepRowID(parentKey, id))
        )
        if (closestID !== null) {
          selectedRowID = evalStepRowID(parentKey, closestID)
          return
        }
      }
    }
    const selCaseID = parseEvalCaseIDFromRowID(selectedRowID)
    const fallbackRow =
      (selCaseID !== null
        ? (rows.find(
            r =>
              (r.kind === 'repeat' || r.kind === 'case') &&
              r.caseID === selCaseID &&
              selectedRowID?.startsWith(`${r.id}:`)
          ) ?? rows.find(r => r.kind === 'case' && r.caseID === selCaseID))
        : undefined) ?? rows[0]!
    selectedRowID = fallbackRow.id
  })

  let maxVisibleDepth = $derived(
    Math.min(
      8,
      rows.reduce((max, row) => Math.max(max, row.depth), 0)
    )
  )
  let treeColMin = $derived(Math.max(176, (maxVisibleDepth + 1) * 22 + 128))
  let resizableColumns = $derived<ResizableTableColumn[]>([
    {
      id: 'case',
      label: 'Test case',
      min: treeColMin,
      width: Math.max(220, treeColMin),
    },
    ...activeColumns.map(col => ({
      id: col.id,
      label: col.label,
      min: col.minWidth,
      width: col.defaultWidth,
    })),
  ])

  let expandableKeys = $derived(
    expandableTreeKeys({ ...run, cases: matchedCases })
  )
  let matchedStepCount = $derived(countCasesSteps(matchedCases))
  let expandAllBlocked = $derived(matchedStepCount > MAX_EXPAND_ALL_STEPS)
  let hasExtraCaseFilters = $derived(
    selectedLocalTags.size > 0 ||
      filterHasNote ||
      filterUntagged ||
      selectedStoredFacets.size > 0
  )
  let totals = $derived.by<EvalFooterTotals>(() => {
    if (
      hasActiveSearch ||
      caseFilter !== 'all' ||
      hasExtraCaseFilters ||
      stepErrorActive
    ) {
      if (visibleCases.length === 0 && run.cases.length > 0) {
        return {
          caseCount: 0,
          graderCells: {},
          durationText: '',
          toolsCell: EMPTY_TEXT_CELL,
          tokensText: '',
          costText: '',
        }
      }
      return computeEvalRunFooterTotals(
        {
          ...run,
          cases: visibleCases,
          hasError: visibleCases.some(tc => tc.hasError),
        },
        currencyMode
      )
    }
    return computeEvalRunFooterTotals(run, currencyMode)
  })

  let headerSubmeta = $derived(evalHeaderSubmeta(run))
  let runTraceRef = $derived(atomicTraceRef(run))
  let displayName = $derived(providedDisplayName ?? evalRunDisplayName(run))

  let selectedCaseID = $derived.by<string | null>(() => {
    if (!selectedRowID) return null
    const matchedRow = rows.find(row => row.id === selectedRowID)
    if (matchedRow) return matchedRow.caseID
    return parseEvalCaseIDFromRowID(selectedRowID)
  })

  let selectedCaseOrderIndex = $derived(
    selectedCaseID === null
      ? -1
      : visibleCases.findIndex(tc => tc.id === selectedCaseID)
  )

  let selectedFailureIndex = $derived(
    selectedCaseID === null ? -1 : visibleFailedCaseIDs.indexOf(selectedCaseID)
  )

  let previousFailedCaseID = $derived.by<string | null>(() => {
    if (selectedCaseOrderIndex <= 0) return null
    const prior = visibleCases
      .slice(0, selectedCaseOrderIndex)
      .findLast(tc => visibleFailedCaseSet.has(tc.id))
    return prior?.id ?? null
  })

  let nextFailedCaseID = $derived.by<string | null>(() => {
    const startIndex =
      selectedCaseOrderIndex < 0 ? 0 : selectedCaseOrderIndex + 1
    const next = visibleCases
      .slice(startIndex)
      .find(tc => visibleFailedCaseSet.has(tc.id))
    return next?.id ?? null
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

  function toggleCollapse(key: string) {
    const parsed = parseEvalToggleKey(key)
    if (collapsedKeys.has(key)) {
      collapsedKeys.delete(key)
      if (
        parsed &&
        parsed.kind !== 'step' &&
        caseNeedsStepHydration(parsed.caseID)
      ) {
        onRequestCaseSteps?.(run.id, parsed.caseID)
      }
    } else {
      collapsedKeys.add(key)
    }
  }

  function setAllCollapsed(collapse: boolean) {
    if (!collapse && expandAllBlocked) return
    collapsedKeys.clear()
    if (collapse) {
      for (const key of expandableKeys) {
        collapsedKeys.add(key)
      }
      onCollapseAllSteps?.()
      return
    }
    const missingCaseIDs = matchedCases
      .filter(tc => caseNeedsStepHydration(tc.id))
      .map(tc => tc.id)
    if (missingCaseIDs.length > 0) {
      onExpandAllSteps?.(run.id, missingCaseIDs)
    }
  }

  async function focusRowByID(rowID: string) {
    await tick()
    const tr = hostEl?.querySelector<HTMLElement>(
      `tr[data-eval-row-id="${escapeForSelector(rowID)}"]`
    )
    tr?.focus({ preventScroll: true })
  }

  function selectTreeRow(
    targetRow: EvalTreeRow,
    redirectCaseToRepeat: boolean
  ) {
    selectedRowID = targetRow.id
    if (
      stepErrorActive &&
      (targetRow.kind === 'case' || targetRow.kind === 'repeat')
    ) {
      const focus = emitStepFocusForCase(
        targetRow.caseID,
        targetRow.kind === 'repeat' ? (targetRow.resultID ?? null) : null,
        stepErrorSelection,
        visibleCases
      )
      if (focus) {
        if (redirectCaseToRepeat && targetRow.kind === 'case') {
          selectedRowID = selectTargetRowForFocus(focus.caseID, focus.resultID)
        }
        onFilterFocus?.(focus)
      }
    }
  }

  function handleRowKeydown(event: KeyboardEvent, row: EvalTreeRow) {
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
      if (row.toggleKey) toggleCollapse(row.toggleKey)
      return
    }
    selectTreeRow(resolved.target, false)
    void focusRowByID(resolved.target.id)
  }

  function syncCaseFilterSelection() {
    const nextSelection: EvalStepErrorSelection = {
      selectedToolKeys: new Set(selectedToolKeys),
      selectedPatternKeys: new Set(selectedPatternKeys),
    }
    if (!hasActiveStepErrorFilter(nextSelection)) {
      onFilterFocus?.(null)
      return
    }
    const nextVisible = filterVisibleCasesFor(caseFilter, nextSelection)
    const focus = resolveSingleRunFilterFocus({
      runID: run.id,
      visibleCases: nextVisible,
      selection: nextSelection,
      matches: stepErrorFacets?.matches ?? [],
      nonce: ++stepFocusSeq,
      preferredCaseID: selectedCaseID,
    })
    if (focus) {
      selectedRowID = selectTargetRowForFocus(focus.caseID, focus.resultID)
      onFilterFocus?.(focus)
    } else {
      onFilterFocus?.(null)
    }
  }

  function setCaseFilter(next: EvalCaseFilterMode) {
    if (caseFilter === next) return
    caseFilter = next
    syncCaseFilterSelection()
  }

  function toggleLocalTagFilter(tag: string) {
    if (selectedLocalTags.has(tag)) selectedLocalTags.delete(tag)
    else selectedLocalTags.add(tag)
    syncCaseFilterSelection()
  }

  function toggleHasNoteFilter() {
    filterHasNote = !filterHasNote
    syncCaseFilterSelection()
  }

  function toggleUntaggedFilter() {
    filterUntagged = !filterUntagged
    syncCaseFilterSelection()
  }

  function toggleStoredFacetFilter(encodedKey: string) {
    if (selectedStoredFacets.has(encodedKey))
      selectedStoredFacets.delete(encodedKey)
    else selectedStoredFacets.add(encodedKey)
    syncCaseFilterSelection()
  }

  function toggleToolFilter(key: string) {
    if (selectedToolKeys.has(key)) selectedToolKeys.delete(key)
    else selectedToolKeys.add(key)
    syncCaseFilterSelection()
  }

  function togglePatternFilter(key: string) {
    if (selectedPatternKeys.has(key)) selectedPatternKeys.delete(key)
    else selectedPatternKeys.add(key)
    syncCaseFilterSelection()
  }

  function clearCaseFilters(close: () => void) {
    caseFilter = 'all'
    selectedLocalTags.clear()
    filterHasNote = false
    filterUntagged = false
    selectedStoredFacets.clear()
    selectedToolKeys.clear()
    selectedPatternKeys.clear()
    onFilterFocus?.(null)
    close()
  }

  function selectTargetRowForFocus(
    caseID: string,
    resultID: string | null
  ): string {
    const tc = run.cases.find(item => item.id === caseID)
    if (tc && tc.results.length > 1 && resultID) {
      collapsedKeys.delete(evalCaseRowID(caseID))
      return evalRepeatRowID(caseID, resultID)
    }
    return evalCaseRowID(caseID)
  }

  function emitStepFocusForCase(
    caseID: string,
    resultID: string | null,
    selection: EvalStepErrorSelection,
    casesToCheck: readonly EvalCase[]
  ): EvalFocusedStep | null {
    return resolveSingleRunFilterFocus({
      runID: run.id,
      visibleCases: casesToCheck,
      selection,
      matches: stepErrorFacets?.matches ?? [],
      nonce: ++stepFocusSeq,
      preferredCaseID: caseID,
      preferredResultID: resultID,
    })
  }

  async function selectCaseAndReveal(caseID: string) {
    if (!visibleCaseSet.has(caseID)) {
      caseFilter = 'all'
      selectedLocalTags.clear()
      filterHasNote = false
      filterUntagged = false
      selectedStoredFacets.clear()
    }
    let rowID = evalCaseRowID(caseID)
    if (stepErrorActive) {
      const focus = emitStepFocusForCase(
        caseID,
        null,
        stepErrorSelection,
        visibleCases
      )
      if (focus) {
        rowID = selectTargetRowForFocus(focus.caseID, focus.resultID)
        onFilterFocus?.(focus)
      }
    }
    selectedRowID = rowID
    await tick()
    const tr = hostEl?.querySelector<HTMLElement>(
      `tr[data-eval-row-id="${escapeForSelector(rowID)}"]`
    )
    tr?.scrollIntoView?.({ block: 'nearest' })
  }

  function selectPreviousFailure() {
    if (previousFailedCaseID !== null) {
      void selectCaseAndReveal(previousFailedCaseID)
    }
  }

  function selectNextFailure() {
    if (nextFailedCaseID !== null) {
      void selectCaseAndReveal(nextFailedCaseID)
    }
  }

  export function syncStepSelectionRowID(
    target: EvalUserSelectedStep
  ): string | null {
    if (target.runID !== run.id || selectedCaseID !== target.caseID) {
      return null
    }
    const tc = run.cases.find(item => item.id === target.caseID)
    if (!tc) return null
    const res =
      tc.results.length > 1
        ? target.resultID
          ? tc.results.find(item => item.id === target.resultID)
          : undefined
        : tc.results[0]
    if (!res) return null
    const currentRow = rows.find(r => r.id === selectedRowID)
    if (tc.results.length > 1 && currentRow?.kind === 'case') {
      return null
    }
    const parentKey =
      tc.results.length > 1
        ? evalRepeatRowID(tc.id, res.id)
        : evalCaseRowID(tc.id)
    const exactID = evalStepRowID(parentKey, target.stepID)
    if (rows.some(r => r.id === exactID)) {
      return exactID
    }
    if (currentRow?.kind !== 'step') return null
    const visibleStepIDs = new Set<string>()
    for (const row of rows) {
      if (
        row.kind === 'step' &&
        row.caseID === tc.id &&
        row.id.startsWith(`${parentKey}:`)
      ) {
        visibleStepIDs.add(row.id)
      }
    }
    if (visibleStepIDs.size === 0) return null
    const closestID = findClosestVisibleStepID(res.steps, target.stepID, id =>
      visibleStepIDs.has(evalStepRowID(parentKey, id))
    )
    return closestID !== null ? evalStepRowID(parentKey, closestID) : null
  }

  function cellForColumn(
    row: EvalTreeRow,
    col: EvalTreeColumnDef
  ): EvalTextCell | undefined {
    switch (col.kind) {
      case 'metadata':
        return row.metaCells[col.id]
      case 'duration':
        return row.durationCell
      case 'tools':
        return row.toolsCell
      case 'tokens':
        return row.tokensCell
      case 'cost':
        return row.costCell
      case 'grader':
      case 'steps':
        return undefined
    }
  }

  function toggleLabelForRow(row: EvalTreeRow): string | undefined {
    if (!row.toggleKey) return undefined
    const action = row.subtreeCollapsed ? 'Expand' : 'Collapse'
    const count = row.tree.childrenCount
    const childNoun =
      row.kind === 'case' && row.qualifier.startsWith('×')
        ? count === 1
          ? 'repeat'
          : 'repeats'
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

<div bind:this={hostEl} class="eval-run-tree">
  <PaneHeader
    pill
    mode="title"
    title={displayName}
    ariaLabel="Evaluation results"
  >
    {#snippet titleTrailing()}
      {#if headerSubmeta}
        <span class="eval-run-tree__submeta-group">
          <span class="shrink-0 text-subtle" aria-hidden="true">·</span>
          <span class="eval-run-tree__submeta" title={headerSubmeta}>
            {headerSubmeta}
          </span>
        </span>
      {/if}
      {#if runTraceRef}
        <span class="ml-1 shrink-0">
          <StepTraceLink
            variant="icon"
            traceID={runTraceRef.traceID}
            spanID={runTraceRef.spanID}
          />
        </span>
      {/if}
    {/snippet}

    {#snippet metaCenter()}
      {#if visibleFailedCaseIDs.length > 0}
        <ErrorNavigationBadge
          count={visibleFailedCaseIDs.length}
          index={selectedFailureIndex >= 0 ? selectedFailureIndex + 1 : null}
          previous={previousFailedCaseID !== null}
          next={nextFailedCaseID !== null}
          onPrevious={selectPreviousFailure}
          onNext={selectNextFailure}
          unit="fail"
          noun="failure"
        />
      {/if}
    {/snippet}

    {#snippet metaRight()}
      {@const activeFilterCount =
        (caseFilter === 'all' ? 0 : 1) +
        selectedLocalTags.size +
        (filterHasNote ? 1 : 0) +
        (filterUntagged ? 1 : 0) +
        selectedStoredFacets.size +
        selectedToolKeys.size +
        selectedPatternKeys.size}
      <FilterPopover
        label="Case filter"
        tooltip="Filter cases"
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
            aria-label="Clear case filters"
            disabled={activeFilterCount === 0}
            onclick={() => clearCaseFilters(close)}
          >
            Clear
          </button>
        {/snippet}

        <FieldGroup label="Outcomes" bare>
          <div class="filter-options">
            <FilterOption
              selected={caseFilter === 'all'}
              onclick={() => setCaseFilter('all')}
            >
              <span>All cases</span>
              <span class="tabular-nums text-subtle">
                [{matchedCases.length}]
              </span>
            </FilterOption>
            <FilterOption
              selected={caseFilter === 'failed'}
              onclick={() => setCaseFilter('failed')}
            >
              <span>Failed cases</span>
              <span class="tabular-nums text-subtle">
                [{failedCaseIDs.length}]
              </span>
            </FilterOption>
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
                    <span class="filter-dot bg-error" aria-hidden="true"></span>
                    <span class="min-w-0 truncate">{facet.displayPattern}</span>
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
          onclick={() => setAllCollapsed(true)}
          disabled={expandableKeys.length === 0}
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
          onclick={() => setAllCollapsed(false)}
          disabled={expandableKeys.length === 0 || expandAllBlocked}
          aria-label="Expand all"
          data-tip={expandAllBlocked
            ? `Filter to ${MAX_EXPAND_ALL_STEPS} or fewer steps to expand all`
            : 'Expand all'}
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
    {/snippet}
  </PaneHeader>

  {#if run.cases.length === 0}
    <div class="p-6 text-sm text-subtle">
      <p>No test cases recorded for this run.</p>
    </div>
  {:else}
    <ResizableTable
      columns={resizableColumns}
      storageKey="eval-run-tree:widths:v10"
      caption={`${displayName} test cases`}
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
            class="table-cell eval-run-tree__first-head"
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
            </th>
          {/each}
        </tr>
      {/snippet}

      {#snippet children(layout)}
        {#each rows as row, rowIdx (row.id)}
          {@const toggleKey = row.toggleKey}
          {@const ariaMeta = rowAriaMeta[rowIdx]}
          {@const rowColor = evalTreeRowDotColor(row, runColor)}
          <tr
            class="table-row item-state"
            class:table-row--selected={selectedRowID === row.id}
            aria-level={ariaMeta?.level}
            aria-posinset={ariaMeta?.posInSet}
            aria-setsize={ariaMeta?.setSize}
            aria-selected={selectedRowID === row.id}
            aria-expanded={toggleKey ? !row.subtreeCollapsed : undefined}
            data-eval-row-id={row.id}
            data-selectable-row
            use:floatingTooltip={row.tooltip}
            use:selectableTableRow={{
              selected: selectedRowID === row.id,
              arrowMove: false,
              onSelect: () => {
                selectTreeRow(row, true)
              },
            }}
            onkeydown={event => handleRowKeydown(event, row)}
          >
            <td
              class="table-cell eval-run-tree__tree-cell"
              class:table-cell--pinned={layout.pinned.case !== undefined}
              style:left="{layout.pinned.case}px"
            >
              <TreeRowIdentity
                name={row.label}
                depth={row.depth}
                tree={row.tree}
                color={rowColor}
                subtreeCollapsed={row.subtreeCollapsed}
                toggleLabel={toggleLabelForRow(row)}
                onToggle={toggleKey
                  ? () => toggleCollapse(toggleKey)
                  : undefined}
                titleClass="flex items-center overflow-hidden"
              >
                <span class="flex min-w-0 flex-1 items-center overflow-hidden">
                  <span class="min-w-0 truncate text-base-content">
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
                  {#if row.qualifier}
                    <span
                      class="ml-2 shrink-0"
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
                {@const graderCell = row.graderCells[col.id]}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    graderCell,
                    row.depth > 0,
                    graderCell?.dot === 'fail' || row.hasError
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
                      runColor={runColor ?? 'var(--color-muted)'}
                      groupLabel={`Steps for ${row.label}`}
                      onSelectSlot={slot => {
                        selectedRowID = row.id
                        if (caseNeedsStepHydration(bar.caseID)) {
                          onRequestCaseSteps?.(run.id, bar.caseID)
                        }
                        onSelectStepRange?.({
                          nonce: ++stepJumpSeq,
                          runID: run.id,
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
              {hasActiveSearch && matchedCases.length === 0
                ? 'No test cases match the current search.'
                : 'No test cases match the current filter.'}
            </td>
          </tr>
        {/each}
      {/snippet}

      {#snippet footer(layout)}
        <tr
          class="eval-run-tree__totals"
          aria-label="Totals for shown test cases"
        >
          <th
            scope="row"
            class="table-cell eval-run-tree__first-head text-left font-normal text-base-content"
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
                {@render renderGraderContent(totals.graderCells[col.id], false)}
              </td>
            {:else if col.kind === 'steps'}
              <td class="table-cell"></td>
            {:else if col.kind === 'duration'}
              <td class="table-cell text-right tabular-nums">
                {totals.durationText}
              </td>
            {:else if col.kind === 'tools'}
              <td class="table-cell text-right tabular-nums">
                {totals.toolsCell.text}
              </td>
            {:else if col.kind === 'tokens'}
              <td class="table-cell text-right tabular-nums">
                {totals.tokensText}
              </td>
            {:else if col.kind === 'cost'}
              <td class="table-cell text-right tabular-nums">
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

  .eval-run-tree {
    @apply flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-base-100;
  }

  .eval-run-tree :global(.table-cell) {
    padding-inline: 0.5rem;
  }

  .eval-run-tree__submeta-group {
    @apply flex min-w-0 items-center gap-2 overflow-hidden;
    flex: 0 100 auto;
  }

  @container header (max-width: 42rem) {
    .eval-run-tree__submeta-group {
      display: none;
    }
  }

  .eval-run-tree__submeta {
    @apply min-w-0 truncate text-sm font-normal;
    color: var(--color-subtle);
  }

  .eval-run-tree__tree-cell {
    padding-block: 0;
    padding-inline: 0.5rem;
  }

  .eval-run-tree__first-head {
    padding-left: calc(
      0.5rem + var(--waterfall-gutter-col) + var(--waterfall-gutter-tail) +
        0.25rem
    );
  }

  .eval-run-tree :global(.resizable-table__table tfoot) {
    position: sticky;
    bottom: 0;
    z-index: 5;
    background-color: var(--color-base-100);
  }

  .eval-run-tree :global(.resizable-table__table tfoot :is(th, td)) {
    font-weight: 400;
  }

  .eval-run-tree__totals {
    height: var(--table-row-h);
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
