<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { FilterIcon, Tag01Icon } from '@hugeicons/core-free-icons'
  import { QuestionMarkIcon } from '@/icons'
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
  import ValueSyntax from '@/components/shared/Code/ValueSyntax.svelte'
  import { compactValueTokens } from '@/components/shared/Detail/detail-value'
  import type {
    EvalCase,
    EvalResult,
    EvalRunDetail,
    EvalStep,
    EvalStepErrorFacets,
  } from '@/types/eval-types'
  import { evalRunDisplayName, resolveRunCurrencyMode } from './eval-format'
  import StepsBarcode from './StepsBarcode.svelte'
  import StepsAggregateBar from './StepsAggregateBar.svelte'
  import WaterfallTimeRuler from '@/features/traces/Waterfall/WaterfallTimeRuler.svelte'
  import WaterfallTimeGuides from '@/features/traces/Waterfall/WaterfallTimeGuides.svelte'
  import EvalStepIcon from './EvalStepIcon.svelte'
  import StepTraceLink from './StepTraceLink.svelte'
  import {
    atomicTraceRef,
    buildPhaseErrorTicks,
    computeStepsRulerAxis,
    findClosestVisibleStepID,
    findFirstFailedResultAndTurn,
    isEvalStepFailed,
    resolveAncestorTurnIDs,
    resolvePrimaryFailedChildStepID,
    resolveTargetTurnStep,
    type EvalFocusFailedStepTarget,
    type EvalFocusedStep,
    type StepsAggregateSegment,
  } from './eval-steps'
  import {
    buildResultErrorTickOptions,
    collectMatchedStepIDs,
    collectMatchingSingleRunCaseIDs,
    collectUnhydratedStepErrorInfo,
    evalStepToolKey,
    formatErrorPatternFacetTitle,
    formatToolErrorFacetTitle,
    hasActiveStepErrorFilter,
    resolveSingleRunFilterFocus,
    type EvalStepErrorSelection,
  } from './eval-step-error-filters'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'
  import { themeSignal } from '@/state/theme.svelte'
  import { defaultEvalRunColor } from './eval-compare'
  import {
    buildEvalColumnCatalog,
    buildEvalTreeRows,
    buildRowColumnSpans,
    caseTopLevelStepCount,
    columnOptionsForPicker,
    computeTreeAriaPositions,
    defaultEvalTreeSort,
    defaultEvalTreeSortDirection,
    evalCaseRowID,
    evalColumnOverrideToken,
    evalRepeatRowID,
    evalStepRowID,
    filterEvalRunCases,
    graderHasPassRule,
    isFailedTestCase,
    parseEvalCaseIDFromRowID,
    parseEvalToggleKey,
    resolveTreeRowKeyAction,
    resultStepCount,
    resultTurnCount,
    sortEvalCases,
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
  import {
    getEvalCollapseState,
    setEvalCollapseState,
    singleRunCollapseScope,
  } from './eval-collapse-store'

  type EvalCaseFilterMode = 'all' | 'failed'

  type Props = {
    run: EvalRunDetail
    displayName?: string
    hasActiveSearch?: boolean
    showTraceLinks?: boolean
    selectedRowID?: string | null
    runColor?: string
    stepErrorFacets?: EvalStepErrorFacets | null
    stepErrorFacetsError?: string | null
    disabledDefaultColumnIDs?: SvelteSet<string>
    enabledOptionalColumnIDs?: SvelteSet<string>
    onColumnOverridesChange?: () => void
    onRetryStepErrorFacets?: () => void
    onRequestCaseSteps?: (runID: string, caseID: string) => void
    onExpandAllSteps?: (runID: string, caseIDs: readonly string[]) => void
    onFilterFocus?: (target: EvalFocusedStep | null) => void
    onFocusFailedStep?: (target: EvalFocusFailedStepTarget | null) => void
    onStepErrorSelectionChange?: (selection: EvalStepErrorSelection) => void
  }

  let {
    run: incomingRun,
    displayName: providedDisplayName,
    hasActiveSearch = false,
    showTraceLinks = true,
    selectedRowID = $bindable<string | null>(null),
    runColor,
    stepErrorFacets = null,
    stepErrorFacetsError = null,
    disabledDefaultColumnIDs: providedDisabledDefaultColumnIDs,
    enabledOptionalColumnIDs: providedEnabledOptionalColumnIDs,
    onColumnOverridesChange,
    onRetryStepErrorFacets,
    onRequestCaseSteps,
    onExpandAllSteps,
    onFilterFocus,
    onFocusFailedStep,
    onStepErrorSelectionChange,
  }: Props = $props()

  // Retain the last valid run across outgoing branch teardown when the
  // persistent workspace header evaluates before main unmounts this tree.
  let retainedRun = $state.raw<EvalRunDetail>(untrack(() => incomingRun))
  let retainedRunColor = $state.raw<string | undefined>(untrack(() => runColor))
  $effect.pre(() => {
    if (incomingRun) {
      retainedRun = incomingRun
      retainedRunColor = runColor
    }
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
  let stepFocusSeq = 0

  type PendingBarcodeReveal = {
    readonly caseID: string
    readonly resultID: string | null
    readonly targetIndex: number
    readonly stepID?: string
    readonly preferFailedStep?: boolean
    readonly focusFailedTool?: boolean
  }

  let pendingBarcodeReveal = $state.raw<PendingBarcodeReveal | null>(null)

  const EMPTY_INNER_KEYS: ReadonlySet<string> = new Set()
  const collapsedStepKeys = new SvelteSet<string>()
  const localDisabledDefaultColumnIDs = new SvelteSet<string>()
  const localEnabledOptionalColumnIDs = new SvelteSet<string>()
  let disabledDefaultColumnIDs = $derived(
    providedDisabledDefaultColumnIDs ?? localDisabledDefaultColumnIDs
  )
  let enabledOptionalColumnIDs = $derived(
    providedEnabledOptionalColumnIDs ?? localEnabledOptionalColumnIDs
  )

  function resultNeedsStepHydration(res: EvalResult): boolean {
    return (
      res.steps.length === 0 &&
      (resultStepCount(res) > 0 ||
        (res.stepCount === undefined && resultTurnCount(res) > 0))
    )
  }

  function caseNeedsStepHydration(caseID: string): boolean {
    const tc = run.cases.find(item => item.id === caseID)
    if (!tc) return false
    return tc.results.some(resultNeedsStepHydration)
  }

  function isCaseExpandedForHydration(
    tc: EvalRunDetail['cases'][number]
  ): boolean {
    const active = readActiveCollapseState()
    if (tc.id !== active.openCaseID) return false
    if (tc.results.length > 1) {
      return tc.results.some(
        res =>
          resultNeedsStepHydration(res) &&
          active.openInnerKeys.has(evalRepeatRowID(tc.id, res.id))
      )
    }
    return tc.results.length === 1 && resultNeedsStepHydration(tc.results[0]!)
  }

  function openCaseAndHydrate(caseID: string) {
    setOpenCaseID(caseID)
    const tc = run.cases.find(item => item.id === caseID)
    if (tc && isCaseExpandedForHydration(tc)) {
      onRequestCaseSteps?.(run.id, caseID)
    }
  }

  let collapseScope = $derived(singleRunCollapseScope(run.id))
  let storedCollapse = $derived(getEvalCollapseState(collapseScope))

  function computeInitialOpenCaseID(cases: readonly EvalCase[]): string | null {
    const firstVisible = cases[0]
    return firstVisible && firstVisible.results.length > 1
      ? firstVisible.id
      : null
  }

  function readActiveCollapseState() {
    return (
      getEvalCollapseState(collapseScope) ?? {
        openCaseID: computeInitialOpenCaseID(visibleCases),
        openInnerKeys: EMPTY_INNER_KEYS,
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

  $effect.pre(() => {
    if (run.id !== lastRunID) {
      lastRunID = run.id
      lastHydrationRunRef = run
      caseFilter = 'all'
      selectedLocalTags.clear()
      filterHasNote = false
      filterUntagged = false
      selectedStoredFacets.clear()
      selectedToolKeys.clear()
      selectedPatternKeys.clear()
      toolSearch = ''
      patternSearch = ''
      collapsedStepKeys.clear()
      pendingBarcodeReveal = null
      const scope = singleRunCollapseScope(run.id)
      const nextCatalog = buildEvalColumnCatalog(run)
      const initialSort =
        userSort !== null &&
        (userSort.key === 'name' ||
          nextCatalog.some(col => col.id === userSort?.key))
          ? userSort
          : defaultEvalTreeSort(run)
      const sortedInitial = sortEvalCases(
        run.cases,
        initialSort,
        run.graders[0] ?? null
      )
      const defaultCases = hasActiveSearch
        ? sortedInitial.filter(tc => tc.matched !== false)
        : sortedInitial
      const firstCase = sortedInitial[0]
      const existingCollapse = getEvalCollapseState(scope)
      if (existingCollapse === undefined) {
        untrack(() => {
          setEvalCollapseState(scope, {
            openCaseID: computeInitialOpenCaseID(defaultCases),
            openInnerKeys: new Set(),
          })
        })
      }
      selectedRowID = firstCase ? evalCaseRowID(firstCase.id) : null
      lastCaseHydrationSnapshots = new Map(
        run.cases.map(tc => [tc.id, caseHydrationSnapshot(tc)])
      )
      if (existingCollapse !== undefined) {
        const restoredRehydrateIDs = run.cases
          .filter(tc => isCaseExpandedForHydration(tc))
          .map(tc => tc.id)
        if (restoredRehydrateIDs.length > 0) {
          untrack(() => {
            if (onExpandAllSteps) {
              onExpandAllSteps(run.id, restoredRehydrateIDs)
            } else {
              for (const caseID of restoredRehydrateIDs) {
                onRequestCaseSteps?.(run.id, caseID)
              }
            }
          })
        }
      }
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
    if (run.id === lastRunID && pendingBarcodeReveal) {
      const pending = pendingBarcodeReveal
      const tc = run.cases.find(item => item.id === pending.caseID)
      const res = tc
        ? pending.resultID
          ? tc.results.find(r => r.id === pending.resultID)
          : tc.results[0]
        : undefined
      if (res && res.steps.length > 0) {
        pendingBarcodeReveal = null
        untrack(() => {
          revealAndSelectBarcodeStep(
            pending.caseID,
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
  })

  let primaryGraderName = $derived(run.graders[0] ?? null)
  let currencyMode = $derived(resolveRunCurrencyMode(run))
  let catalog = $derived(buildEvalColumnCatalog(run, currencyMode))
  let pickerOptions = $derived(columnOptionsForPicker(catalog))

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

  function isDefaultColumn(col: EvalTreeColumnDef): boolean {
    if (col.kind === 'steps') return true
    if (col.kind === 'grader') return col.key === primaryGraderName
    return col.kind === defaultMetricKind
  }

  let activeColumnIDs = $derived(
    catalog.flatMap(col => {
      const token = evalColumnOverrideToken(col, primaryGraderName)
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

  let effectiveRunColor = $derived(
    retainedRunColor ??
      defaultEvalRunColor(run.id, themeSignal.value, run.model)
  )

  let maxTopLevelSteps = $derived.by(() => {
    let max = 0
    for (const tc of visibleCases) {
      const count = caseTopLevelStepCount(tc)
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

  let openCaseID = $derived(
    storedCollapse !== undefined
      ? storedCollapse.openCaseID
      : computeInitialOpenCaseID(visibleCases)
  )
  let openInnerKeys = $derived(
    storedCollapse?.openInnerKeys ?? EMPTY_INNER_KEYS
  )
  let collapsedKeys = $derived.by(() => {
    const out = new Set<string>(collapsedStepKeys)
    for (const tc of visibleCases) {
      const caseKey = evalCaseRowID(tc.id)
      if (tc.id !== openCaseID) {
        out.add(caseKey)
      }
      if (tc.results.length > 1) {
        for (const res of tc.results) {
          const repKey = evalRepeatRowID(tc.id, res.id)
          if (!openInnerKeys.has(repKey)) {
            out.add(repKey)
          }
        }
      }
    }
    return out
  })

  let rows = $derived(
    buildEvalTreeRows(
      run,
      visibleCases,
      collapsedKeys,
      currencyMode,
      runColor,
      effectiveSort
    )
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
      const token = evalColumnOverrideToken(col, primaryGraderName)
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

  function toggleCollapse(key: string) {
    pendingBarcodeReveal = null
    const parsed = parseEvalToggleKey(key)
    if (!parsed) return
    if (parsed.kind === 'case') {
      if (openCaseID === parsed.caseID) {
        setOpenCaseID(null)
        return
      }
      openCaseAndHydrate(parsed.caseID)
      return
    }
    if (parsed.kind === 'repeat') {
      const opened = toggleInnerKey(key)
      if (opened && caseNeedsStepHydration(parsed.caseID)) {
        onRequestCaseSteps?.(run.id, parsed.caseID)
      }
      return
    }
    if (collapsedStepKeys.has(key)) collapsedStepKeys.delete(key)
    else collapsedStepKeys.add(key)
  }

  async function focusRowByID(rowID: string) {
    await tick()
    const tr = hostEl?.querySelector<HTMLElement>(
      `tr[data-eval-row-id="${escapeForSelector(rowID)}"]`
    )
    tr?.focus({ preventScroll: true })
    tr?.scrollIntoView?.({ block: 'nearest' })
  }

  function uncollapseStepAncestors(
    steps: readonly EvalStep[],
    parentKey: string,
    targetStepID: string
  ) {
    for (const ancestorID of resolveAncestorTurnIDs(steps, targetStepID)) {
      collapsedStepKeys.delete(evalStepRowID(parentKey, ancestorID))
    }
  }

  function focusAndScrollRunRow(targetRowID: string) {
    void tick().then(() => {
      const tr = hostEl?.querySelector<HTMLElement>(
        `tr[data-eval-row-id="${escapeForSelector(targetRowID)}"]`
      )
      if (!tr) return
      tr.focus({ preventScroll: true })
      tr.scrollIntoView?.({ block: 'center', inline: 'nearest' })
    })
  }

  function revealAndSelectBarcodeStep(
    caseID: string,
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
    const tc = run.cases.find(item => item.id === caseID)
    const hasRepeats = (tc?.results.length ?? 0) > 1
    const caseKey = evalCaseRowID(caseID)
    setOpenCaseID(caseID)
    if (hasRepeats && resultID) {
      addInnerKeys([evalRepeatRowID(caseID, resultID)])
    }
    const parentKey =
      hasRepeats && resultID ? evalRepeatRowID(caseID, resultID) : caseKey
    uncollapseStepAncestors(steps, parentKey, targetStep.id)
    const targetRowID = evalStepRowID(parentKey, targetStep.id)
    selectedRowID = targetRowID
    focusAndScrollRunRow(targetRowID)
    if (focusFailedTool) {
      const resolvedResultID =
        resultID ??
        tc?.results.find(r => r.steps.some(s => s.id === targetStep.id))?.id ??
        tc?.results[0]?.id ??
        null
      const failedChildStepID = resolvePrimaryFailedChildStepID(
        steps,
        targetStep.id
      )
      if (resolvedResultID && failedChildStepID) {
        onFocusFailedStep?.({
          runID: run.id,
          caseID,
          resultID: resolvedResultID,
          stepID: failedChildStepID,
        })
      }
    }
    return true
  }

  function autoCollapseOrOpenForCaseSwitch(
    targetCaseID: string,
    prevCaseID: string | null
  ) {
    if (targetCaseID === prevCaseID) return
    const tc = run.cases.find(item => item.id === targetCaseID)
    if (tc && tc.results.length > 1) {
      openCaseAndHydrate(targetCaseID)
    } else if (openCaseID !== null && openCaseID !== targetCaseID) {
      setOpenCaseID(null)
    }
  }

  function selectTreeRow(targetRow: EvalTreeRow) {
    pendingBarcodeReveal = null
    onFocusFailedStep?.(null)
    const prevCaseID = selectedCaseID
    selectedRowID = targetRow.id
    autoCollapseOrOpenForCaseSwitch(targetRow.caseID, prevCaseID)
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
        onFilterFocus?.(focus)
        return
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
    selectTreeRow(resolved.target)
    void focusRowByID(resolved.target.id)
  }

  function syncCaseFilterSelection() {
    pendingBarcodeReveal = null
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
      const tc = run.cases.find(item => item.id === focus.caseID)
      const res = tc
        ? focus.resultID
          ? tc.results.find(item => item.id === focus.resultID)
          : tc.results[0]
        : undefined
      if (
        res &&
        res.steps.length > 0 &&
        revealAndSelectBarcodeStep(
          focus.caseID,
          res.id,
          res.steps,
          0,
          focus.stepID
        )
      ) {
        onFilterFocus?.(focus)
        return
      }
      selectedRowID = selectTargetRowForFocus(focus.caseID, focus.resultID)
      if (caseNeedsStepHydration(focus.caseID)) {
        pendingBarcodeReveal = {
          caseID: focus.caseID,
          resultID: focus.resultID,
          targetIndex: 0,
          stepID: focus.stepID,
        }
        onRequestCaseSteps?.(run.id, focus.caseID)
      }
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
    pendingBarcodeReveal = null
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
      setOpenCaseID(caseID)
      return evalRepeatRowID(caseID, resultID)
    }
    if (openCaseID !== null && openCaseID !== caseID) {
      setOpenCaseID(null)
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
    pendingBarcodeReveal = null
    if (!visibleCaseSet.has(caseID)) {
      caseFilter = 'all'
      selectedLocalTags.clear()
      filterHasNote = false
      filterUntagged = false
      selectedStoredFacets.clear()
    }
    const prevCaseID = selectedCaseID
    let rowID = evalCaseRowID(caseID)
    let handledFocus = false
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
        handledFocus = true
      }
    }
    if (!handledFocus) {
      autoCollapseOrOpenForCaseSwitch(caseID, prevCaseID)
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
      case 'passPowK':
      case 'steps':
        return undefined
    }
  }

  function isColumnCellEmpty(
    row: EvalTreeRow,
    col: EvalTreeColumnDef
  ): boolean {
    if (col.kind === 'grader') {
      const cell = row.graderCells[col.id]
      return !cell || (!cell.valueText && !cell.qualifier)
    }
    if (col.kind === 'passPowK') {
      return !row.passPowKCell.valueText && !row.passPowKCell.qualifier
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
    row: EvalTreeRow,
    columns: readonly EvalTreeColumnDef[]
  ): number {
    let count = 0
    for (const col of columns) {
      if (!isColumnCellEmpty(row, col)) break
      count++
    }
    return count
  }

  function toggleLabelForRow(row: EvalTreeRow): string | undefined {
    if (!row.toggleKey) return undefined
    const action = row.subtreeCollapsed ? 'Expand' : 'Collapse'
    const count = row.tree.childrenCount
    const childNoun =
      row.kind === 'case' && row.resultID === null
        ? count === 1
          ? 'repeat'
          : 'repeats'
        : count === 1
          ? 'step'
          : 'steps'
    return `${action} ${row.label}, ${count} ${childNoun}`
  }

  function resolveRunCaseSegments(
    bar: NonNullable<EvalTreeRow['stepsBar']>
  ): readonly StepsAggregateSegment[] {
    const segments = bar.segments ?? []
    const matches = stepErrorFacets?.matches ?? []
    const needsFacetTicks = stepErrorActive || matches.length > 0
    const tc = needsFacetTicks
      ? run.cases.find(item => item.id === bar.caseID)
      : undefined
    return segments.map(seg => {
      if (!tc) {
        return {
          ...seg,
          color: effectiveRunColor,
        }
      }
      const res = tc.results.find(item => item.id === seg.id)
      if (!res) {
        return {
          ...seg,
          color: effectiveRunColor,
        }
      }
      return {
        ...seg,
        color: effectiveRunColor,
        errorTicks: buildPhaseErrorTicks({
          ...buildResultErrorTickOptions(
            res,
            seg.stepCount,
            seg.hasError,
            stepErrorSelection,
            matches,
            {
              runID: run.id,
              caseID: bar.caseID,
              resultID: res.id,
            }
          ),
          resultID: res.id,
        }),
      }
    })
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
      class:eval-grader-cell--child={isChild}
      class:eval-grader-cell--fail={isFail}
    >
      {#if isFail}<span class="eval-dot eval-dot--fail" aria-hidden="true"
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

<div bind:this={hostEl} class="eval-run-tree">
  <PaneHeader
    pill
    mode="title"
    title={displayName}
    ariaLabel="Evaluation results"
  >
    {#snippet titleTrailing()}
      {#if showTraceLinks && runTraceRef}
        <span class="ml-1 shrink-0">
          <StepTraceLink
            variant="icon"
            traceId={runTraceRef.traceId}
            spanId={runTraceRef.spanId}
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
      storageKey="eval-run-tree:widths:v15"
      caption={`${displayName} test cases`}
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
                <div class="eval-run-tree__th-help-group">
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
                    class="eval-run-tree__th-help-btn"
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
          {@const toggleKey = row.toggleKey}
          {@const ariaMeta = rowAriaMeta[rowIdx]}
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
                selectTreeRow(row)
              },
            }}
            onkeydown={event => handleRowKeydown(event, row)}
          >
            <td
              colspan={leadingEmpty > 0 ? 1 + leadingEmpty : undefined}
              class="table-cell eval-run-tree__tree-cell"
              class:table-cell--pinned={!spanAllColumns &&
                layout.pinned.case !== undefined}
              style:left={!spanAllColumns && layout.pinned.case !== undefined
                ? `${layout.pinned.case}px`
                : undefined}
            >
              <TreeRowIdentity
                name={row.label}
                depth={row.depth}
                tree={row.tree}
                color={row.kind === 'step' &&
                row.tree.childrenCount === 0 &&
                row.hasError
                  ? 'var(--color-error)'
                  : effectiveRunColor}
                subtreeCollapsed={row.subtreeCollapsed}
                toggleLabel={toggleLabelForRow(row)}
                onToggle={toggleKey
                  ? () => toggleCollapse(toggleKey)
                  : undefined}
                titleClass="flex items-center overflow-hidden"
              >
                <span class="flex min-w-0 flex-1 items-center overflow-hidden">
                  <span
                    class="min-w-0 truncate text-base-content"
                    class:eval-run-tree__case-label={row.kind === 'case'}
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
                  {#if showTraceLinks && row.traceRef !== null}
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
                {@const graderCell = row.graderCells[col.id]}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    graderCell,
                    row.depth > 0,
                    graderCell?.dot === 'fail' || row.hasError
                  )}
                </td>
              {:else if col.kind === 'passPowK'}
                <td class="table-cell truncate text-right tabular-nums">
                  {@render renderGraderContent(
                    row.passPowKCell,
                    row.depth > 0,
                    row.passPowKCell.dot === 'fail'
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
                                  runID: run.id,
                                  caseID: bar.caseID,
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
                        {#if hasSegments}
                          <StepsAggregateBar
                            segments={resolveRunCaseSegments(bar)}
                            {barRatio}
                            contiguous={true}
                            groupLabel={`Trials for ${row.label}`}
                            onSelectSegment={segID => {
                              pendingBarcodeReveal = null
                              setOpenCaseID(bar.caseID)
                              const targetID = evalRepeatRowID(
                                bar.caseID,
                                segID
                              )
                              selectedRowID = targetID
                              focusAndScrollRunRow(targetID)
                            }}
                            onSelectErrorTick={(segID, tick) => {
                              const tc = run.cases.find(
                                item => item.id === bar.caseID
                              )
                              const targetResultID = tick.resultID ?? segID
                              const res = tc?.results.find(
                                r => r.id === targetResultID
                              )
                              const fallback = tc
                                ? findFirstFailedResultAndTurn(tc.results)
                                : null
                              const targetIndex =
                                tick.turnIndex ?? fallback?.turnIndex ?? 0
                              if (res && res.steps.length > 0) {
                                pendingBarcodeReveal = null
                                revealAndSelectBarcodeStep(
                                  bar.caseID,
                                  res.id,
                                  res.steps,
                                  targetIndex,
                                  undefined,
                                  true,
                                  true
                                )
                                return
                              }
                              const repID = evalRepeatRowID(
                                bar.caseID,
                                targetResultID
                              )
                              setOpenCaseID(bar.caseID)
                              addInnerKeys([repID])
                              selectedRowID = repID
                              pendingBarcodeReveal = {
                                caseID: bar.caseID,
                                resultID: targetResultID,
                                targetIndex,
                                preferFailedStep: true,
                                focusFailedTool: true,
                              }
                              if (caseNeedsStepHydration(bar.caseID)) {
                                onRequestCaseSteps?.(run.id, bar.caseID)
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
                                      runID: run.id,
                                      caseID: bar.caseID,
                                      resultID: bar.resultID,
                                    }
                                  )
                                : null}
                              unhydratedErrorOrders={unhydratedErrors?.errorOrders}
                              matchedUnhydratedErrorOrders={unhydratedErrors?.matchedErrorOrders ??
                                null}
                              hasErrorFallback={Boolean(bar.hasError)}
                              runColor={effectiveRunColor}
                              groupLabel={`Steps for ${row.label}`}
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
                                  revealAndSelectBarcodeStep(
                                    bar.caseID,
                                    bar.resultID,
                                    bar.steps,
                                    targetIndex,
                                    undefined,
                                    isErrorJump,
                                    isErrorJump
                                  )
                                } else {
                                  selectedRowID = row.id
                                  setOpenCaseID(bar.caseID)
                                  if (row.kind === 'repeat' && bar.resultID) {
                                    addInnerKeys([row.id])
                                  }
                                  pendingBarcodeReveal = {
                                    caseID: bar.caseID,
                                    resultID: bar.resultID,
                                    targetIndex,
                                    preferFailedStep: isErrorJump,
                                    focusFailedTool: isErrorJump,
                                  }
                                  if (caseNeedsStepHydration(bar.caseID)) {
                                    onRequestCaseSteps?.(run.id, bar.caseID)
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
              {hasActiveSearch && matchedCases.length === 0
                ? 'No test cases match the current search.'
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

  .eval-run-tree {
    --waterfall-gutter-col: 18px;
    --waterfall-gutter-tail: 2px;
    @apply flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-base-100;
  }

  .eval-run-tree :global(.table-cell) {
    padding-inline: 0.5rem;
  }

  .eval-run-tree :global(tr[data-eval-row-id]) {
    scroll-margin-top: var(--table-row-h, 2.5rem);
  }

  .eval-run-tree__th-help-group {
    @apply flex min-w-0 items-center justify-end gap-0.5;
  }

  .eval-run-tree__th-help-group :global(.table-sort) {
    width: auto;
    flex: 0 1 auto;
  }

  .eval-run-tree__th-help-btn {
    @apply inline-flex size-5 shrink-0 cursor-help items-center justify-center rounded-full transition-colors;
    color: var(--color-subtle);
  }

  .eval-run-tree__th-help-btn:hover,
  .eval-run-tree__th-help-btn:focus-visible {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .eval-run-tree__th-help-btn:focus-visible {
    outline: 2px solid var(--color-primary);
    outline-offset: -1px;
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

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }

  .eval-run-tree__case-label {
    flex: 0 1 auto;
    min-width: 0;
  }

  .eval-tree-local-tags {
    @apply ml-2 inline-flex max-w-44 items-center gap-1 font-normal;
    flex: 0 100 auto;
    min-width: 0;
    font-size: var(--text-sm);
    color: var(--color-subtle);
  }
</style>
