<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { SvelteSet } from 'svelte/reactivity'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    FilterIcon,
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
  import TreeRowIdentity from '@/components/shared/Tree/TreeRowIdentity.svelte'
  import type { EvalCase, EvalRunDetail } from '@/types/eval-types'
  import {
    evalHeaderSubmeta,
    evalRunDisplayName,
    resolveRunCurrencyMode,
  } from './eval-format'
  import StepsBarcode from './StepsBarcode.svelte'
  import type { EvalStepJumpRequest } from './eval-steps'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'
  import {
    buildEvalColumnCatalog,
    buildEvalTreeRows,
    caseCouldHaveRetryLoop,
    caseHasRetryLoop,
    columnOptionsForPicker,
    computeEvalRunFooterTotals,
    computeTreeAriaPositions,
    defaultEvalTreeSort,
    EMPTY_TEXT_CELL,
    evalCaseRowID,
    evalRepeatRowID,
    expandableLoopKeys,
    expandableTreeKeys,
    graderHasPassRule,
    isFailedTestCase,
    parseEvalCaseIDFromRowID,
    parseEvalToggleKey,
    resultStepCount,
    sortEvalCases,
    type EvalFooterTotals,
    type EvalGraderCell,
    type EvalTextCell,
    type EvalTreeColumnDef,
    type EvalTreeRow,
    type EvalTreeSort,
  } from './eval-tree'

  type EvalCaseFilterMode = 'all' | 'failed' | 'loops'

  type Props = {
    run: EvalRunDetail
    displayName?: string
    hasActiveSearch?: boolean
    selectedRowID?: string | null
    runColor?: string
    onRequestCaseSteps?: (runID: string, caseID: string) => void
    onExpandAllSteps?: (runID: string, caseIDs: readonly string[]) => void
    onCollapseAllSteps?: () => void
    onSelectStepRange?: (jump: EvalStepJumpRequest) => void
  }

  let {
    run: incomingRun,
    displayName: providedDisplayName,
    hasActiveSearch = false,
    selectedRowID = $bindable<string | null>(null),
    runColor = 'var(--color-primary)',
    onRequestCaseSteps,
    onExpandAllSteps,
    onCollapseAllSteps,
    onSelectStepRange,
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
  let pendingExpandAllLoops = $state(false)
  let stepJumpSeq = 0

  const collapsedKeys = new SvelteSet<string>()
  const expandedLoopKeys = new SvelteSet<string>()
  const disabledDefaultColumnIDs = new SvelteSet<string>()
  const enabledOptionalColumnIDs = new SvelteSet<string>()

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
      pendingExpandAllLoops = false
      collapsedKeys.clear()
      expandedLoopKeys.clear()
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

  $effect.pre(() => {
    if (!pendingExpandAllLoops) return
    const loadedLoops = expandableLoopKeys(run.cases)
    untrack(() => {
      for (const key of loadedLoops) {
        expandedLoopKeys.add(key)
      }
    })
  })

  let primaryGraderName = $derived(run.graders[0] ?? null)
  let currencyMode = $derived(resolveRunCurrencyMode(run))
  let catalog = $derived(buildEvalColumnCatalog(run, currencyMode))
  let pickerOptions = $derived(columnOptionsForPicker(catalog))

  function isDefaultColumn(col: EvalTreeColumnDef): boolean {
    if (col.kind === 'metadata') return false
    if (col.kind === 'grader') return col.key === primaryGraderName
    if (col.kind === 'cost' && col.count === 0) return false
    return true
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

  let resizableColumns = $derived<ResizableTableColumn[]>([
    {
      id: 'case',
      label: 'Test case',
      min: 130,
      width: 184,
    },
    ...activeColumns.map(col => ({
      id: col.id,
      label: col.label,
      min: col.minWidth,
      width: col.defaultWidth,
    })),
  ])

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

  let retryLoopCaseIDs = $derived(
    matchedCases.flatMap(tc => (caseHasRetryLoop(tc) ? [tc.id] : []))
  )
  let retryLoopCaseSet = $derived(new Set(retryLoopCaseIDs))

  let unhydratedLoopCandidateIDs = $derived(
    matchedCases.flatMap(tc =>
      caseCouldHaveRetryLoop(tc) &&
      !retryLoopCaseSet.has(tc.id) &&
      tc.results.some(res => res.steps.length === 0)
        ? [tc.id]
        : []
    )
  )

  function ensureLoopCandidatesHydrated() {
    if (unhydratedLoopCandidateIDs.length > 0) {
      onExpandAllSteps?.(run.id, unhydratedLoopCandidateIDs)
    }
  }

  let visibleCases = $derived.by(() => {
    if (caseFilter === 'failed') {
      return matchedCases.filter(tc => failedCaseSet.has(tc.id))
    }
    if (caseFilter === 'loops') {
      return matchedCases.filter(tc => retryLoopCaseSet.has(tc.id))
    }
    return matchedCases
  })
  let visibleCaseSet = $derived(new Set(visibleCases.map(tc => tc.id)))

  let rows = $derived(
    buildEvalTreeRows(
      run,
      visibleCases,
      collapsedKeys,
      expandedLoopKeys,
      currencyMode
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

  let anyCaseHasChildren = $derived(
    rows.some(row => row.depth === 0 && row.tree.childrenCount > 0)
  )

  let countDigits = $derived(
    String(
      rows.reduce(
        (maximum, row) => Math.max(maximum, row.tree.childrenCount),
        1
      )
    ).length
  )

  let expandableKeys = $derived(
    expandableTreeKeys({ ...run, cases: matchedCases })
  )
  let totals = $derived.by<EvalFooterTotals>(() => {
    if (hasActiveSearch || caseFilter !== 'all') {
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
      : matchedCases.findIndex(tc => tc.id === selectedCaseID)
  )

  let selectedFailureIndex = $derived(
    selectedCaseID === null ? -1 : failedCaseIDs.indexOf(selectedCaseID)
  )

  let previousFailedCaseID = $derived.by<string | null>(() => {
    if (selectedCaseOrderIndex <= 0) return null
    const prior = matchedCases
      .slice(0, selectedCaseOrderIndex)
      .findLast(tc => failedCaseSet.has(tc.id))
    return prior?.id ?? null
  })

  let nextFailedCaseID = $derived.by<string | null>(() => {
    const startIndex =
      selectedCaseOrderIndex < 0 ? 0 : selectedCaseOrderIndex + 1
    const next = matchedCases
      .slice(startIndex)
      .find(tc => failedCaseSet.has(tc.id))
    return next?.id ?? null
  })

  function handleColumnsChange(nextIDs: string[]) {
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
    if (parsed?.kind === 'loop') {
      pendingExpandAllLoops = false
      if (expandedLoopKeys.has(key)) {
        expandedLoopKeys.delete(key)
      } else {
        expandedLoopKeys.add(key)
      }
      return
    }
    if (collapsedKeys.has(key)) {
      collapsedKeys.delete(key)
      if (parsed?.caseID && caseNeedsStepHydration(parsed.caseID)) {
        onRequestCaseSteps?.(run.id, parsed.caseID)
      }
    } else {
      collapsedKeys.add(key)
    }
  }

  function setAllCollapsed(collapse: boolean) {
    collapsedKeys.clear()
    expandedLoopKeys.clear()
    if (collapse) {
      pendingExpandAllLoops = false
      for (const key of expandableKeys) {
        collapsedKeys.add(key)
      }
      onCollapseAllSteps?.()
      return
    }
    pendingExpandAllLoops = true
    for (const key of expandableLoopKeys(matchedCases)) {
      expandedLoopKeys.add(key)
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

  function handleRowKeydown(event: KeyboardEvent, row: EvalTreeRow) {
    if (event.target !== event.currentTarget) return
    if (event.altKey || event.ctrlKey || event.metaKey || event.shiftKey) return
    if (event.key === 'ArrowRight') {
      if (row.toggleKey && row.subtreeCollapsed) {
        event.preventDefault()
        toggleCollapse(row.toggleKey)
      } else if (row.toggleKey && !row.subtreeCollapsed) {
        const idx = rows.indexOf(row)
        const next = rows[idx + 1]
        if (next && next.depth > row.depth) {
          event.preventDefault()
          selectedRowID = next.id
          void focusRowByID(next.id)
        }
      }
      return
    }
    if (event.key === 'ArrowLeft') {
      if (row.toggleKey && !row.subtreeCollapsed) {
        event.preventDefault()
        toggleCollapse(row.toggleKey)
      } else if (row.depth > 0) {
        const idx = rows.indexOf(row)
        for (let i = idx - 1; i >= 0; i--) {
          if (rows[i]!.depth < row.depth) {
            event.preventDefault()
            const parent = rows[i]!
            selectedRowID = parent.id
            void focusRowByID(parent.id)
            break
          }
        }
      }
    }
  }

  async function selectCaseAndReveal(caseID: string) {
    if (!visibleCaseSet.has(caseID)) {
      caseFilter = 'all'
    }
    const rowID = evalCaseRowID(caseID)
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
  isChild: boolean
)}
  {#if cell && (cell.valueText || cell.qualifier)}
    <span class="eval-grader-cell" class:eval-grader-cell--child={isChild}>
      {#if !isChild && cell.dot !== 'none'}
        <span class="eval-dot eval-dot--{cell.dot}" aria-hidden="true"></span>
      {/if}
      <span>
        {cell.valueText}{#if cell.qualifier}<span
            class="eval-grader-cell__qual"
          >
            {cell.valueText ? ` ${cell.qualifier}` : cell.qualifier}
          </span>{/if}
      </span>
    </span>
  {/if}
{/snippet}

<div
  bind:this={hostEl}
  class="eval-run-tree"
  class:eval-run-tree--has-branches={anyCaseHasChildren}
  style:--tree-count-width={countDigits > 1
    ? `max(var(--waterfall-gutter-col), calc(${countDigits + 2}ch + 0.5rem))`
    : undefined}
>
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
    {/snippet}

    {#snippet metaCenter()}
      {#if failedCaseIDs.length > 0}
        <ErrorNavigationBadge
          count={failedCaseIDs.length}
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
      <FilterPopover
        label="Case filter"
        tooltip="Filter cases"
        popoverClass="filter-popover--choices"
        compact
        showHeader={false}
        showCount
        count={caseFilter === 'all' ? 0 : 1}
        onOpenChange={open => {
          if (open) ensureLoopCandidatesHydrated()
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
        {#snippet children(close)}
          <FieldGroup label="Case filter" bare>
            <div class="filter-options">
              <FilterOption
                selected={caseFilter === 'all'}
                onclick={() => {
                  caseFilter = 'all'
                  close()
                }}
              >
                <span>All cases</span>
                <span class="tabular-nums text-subtle">
                  [{matchedCases.length}]
                </span>
              </FilterOption>
              <FilterOption
                selected={caseFilter === 'failed'}
                onclick={() => {
                  caseFilter = 'failed'
                  close()
                }}
              >
                <span>Failed cases</span>
                <span class="tabular-nums text-subtle">
                  [{failedCaseIDs.length}]
                </span>
              </FilterOption>
              <FilterOption
                selected={caseFilter === 'loops'}
                onclick={() => {
                  ensureLoopCandidatesHydrated()
                  caseFilter = 'loops'
                  close()
                }}
              >
                <span>Retry loops</span>
                <span class="tabular-nums text-subtle">
                  [{retryLoopCaseIDs.length}]
                </span>
              </FilterOption>
            </div>
          </FieldGroup>
        {/snippet}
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
          disabled={expandableKeys.length === 0}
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
    {/snippet}
  </PaneHeader>

  {#if run.cases.length === 0}
    <div class="p-6 text-sm text-subtle">
      <p>No test cases recorded for this run.</p>
    </div>
  {:else}
    <ResizableTable
      columns={resizableColumns}
      storageKey="eval-run-tree:widths"
      caption={`${displayName} test cases`}
      fillColumn="case"
      selectable
      tableRole="treegrid"
    >
      {#snippet header()}
        <tr>
          <th
            scope="col"
            class="table-cell eval-run-tree__first-head"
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

      {#snippet children()}
        {#each rows as row, rowIdx (row.id)}
          {@const toggleKey = row.toggleKey}
          {@const ariaMeta = rowAriaMeta[rowIdx]}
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
              onSelect: () => {
                selectedRowID = row.id
              },
            }}
            onkeydown={event => handleRowKeydown(event, row)}
          >
            <td class="table-cell eval-run-tree__tree-cell">
              <TreeRowIdentity
                name={row.label}
                depth={row.depth}
                tree={row.tree}
                color={row.nodeColor}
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
                    class:eval-run-tree__loop-label={row.kind === 'loop'}
                  >
                    {row.label}
                  </span>
                  {#if row.qualifier}
                    <span
                      class="ml-2"
                      class:shrink-0={row.kind !== 'loop'}
                      class:eval-run-tree__loop-qual={row.kind === 'loop'}
                      class:eval-qualifier--error={row.qualifierTone ===
                        'error'}
                      class:text-subtle={row.qualifierTone !== 'error'}
                    >
                      {row.qualifier}
                    </span>
                  {/if}
                </span>
              </TreeRowIdentity>
            </td>

            {#each activeColumns as col (col.id)}
              {#if col.kind === 'grader'}
                <td class="table-cell text-right tabular-nums">
                  {@render renderGraderContent(
                    row.graderCells[col.id],
                    row.depth > 0
                  )}
                </td>
              {:else if col.kind === 'steps'}
                <td class="table-cell text-right tabular-nums">
                  {#if row.stepsBar}
                    {@const bar = row.stepsBar}
                    <StepsBarcode
                      variant="left"
                      stepCount={bar.stepCount}
                      maxSteps={bar.maxSteps}
                      steps={bar.steps}
                      {runColor}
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

      {#snippet footer()}
        <tr
          class="eval-run-tree__totals"
          aria-label="Totals for shown test cases"
        >
          <th
            scope="row"
            class="table-cell eval-run-tree__first-head text-left font-normal text-base-content"
          >
            Total
            <span class="ml-1 tabular-nums text-subtle">
              [{totals.caseCount}]
            </span>
          </th>
          {#each activeColumns as col (col.id)}
            {#if col.kind === 'grader'}
              <td class="table-cell text-right tabular-nums">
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
    --waterfall-gutter-col: 14px;
    --waterfall-gutter-tail: 2px;
    --tree-count-width: 18px;
  }

  .eval-run-tree :global(.table-cell),
  .eval-run-tree :global(.tree-row-identity__title),
  .eval-run-tree :global(.table-sort) {
    font-size: 0.75rem;
  }

  .eval-run-tree :global(.table-cell) {
    padding-inline: 0.25rem;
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
    padding-inline: 0.25rem;
  }

  .eval-run-tree__first-head {
    padding-left: calc(
      0.25rem + var(--waterfall-gutter-col) + var(--waterfall-gutter-tail) +
        0.25rem
    );
  }

  .eval-run-tree--has-branches .eval-run-tree__first-head {
    padding-left: calc(
      0.25rem + var(--tree-count-width) + var(--waterfall-gutter-col) +
        var(--waterfall-gutter-tail) + 0.25rem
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
    @apply inline-flex min-w-0 items-center justify-end gap-2 whitespace-nowrap tabular-nums;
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

  .eval-run-tree__loop-label {
    flex: 0 1 auto;
    min-width: 2.75rem;
  }

  .eval-run-tree__loop-qual {
    @apply min-w-0 truncate;
    flex: 0 1 auto;
    min-width: 2.5rem;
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
