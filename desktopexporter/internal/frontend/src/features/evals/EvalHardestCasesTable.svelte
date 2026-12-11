<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { HelpCircleIcon } from '@hugeicons/core-free-icons'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import ResizableTable, {
    type ResizableTableColumn,
  } from '@/components/shared/Tables/ResizableTable.svelte'
  import TableColumnHeading from '@/components/shared/Tables/TableColumnHeading.svelte'
  import TableSortButton from '@/components/shared/Tables/TableSortButton.svelte'
  import { selectableTableRow } from '@/components/shared/Tables/selectable-table-row'
  import type { EvalOverviewCase } from '@/types/eval-types'
  import type { EvalCurrencyMode } from './eval-format'
  import { floatingTooltip } from './floating-tooltip'
  import {
    EVAL_OVERVIEW_METRIC_HELP,
    filterHardestCases,
    formatOverviewCost,
    formatOverviewDuration,
    formatOverviewPercent,
    overviewCaseDisplayTitle,
    overviewCaseDot,
    sortHardestCases,
    type EvalHardestCaseFilter,
    type EvalHardestCaseSort,
    type EvalHardestCaseSortField,
  } from './eval-overview'

  type Props = {
    cases: readonly EvalOverviewCase[]
    selectedCaseKey: string | null
    currencyMode: EvalCurrencyMode
    onSelectCase: (canonicalCaseKey: string) => void
  }

  const COLUMNS: ResizableTableColumn[] = [
    { id: 'caseName', label: 'Test case', min: 140, width: 220 },
    { id: 'passPowK', label: 'Pass^k', min: 112, width: 124 },
    { id: 'passAt1', label: 'Pass@1', min: 96, width: 104 },
    { id: 'meanCost', label: 'Cost', min: 72, width: 80 },
    { id: 'meanDuration', label: 'Duration', min: 92, width: 96 },
  ]

  const FILTER_OPTIONS: readonly {
    readonly id: EvalHardestCaseFilter
    readonly label: string
  }[] = [
    { id: 'all', label: 'All cases' },
    { id: 'lowPass', label: '<25% pass' },
    { id: 'hasErrors', label: 'Has errors' },
  ]

  let { cases, selectedCaseKey, currencyMode, onSelectCase }: Props = $props()

  let filter = $state<EvalHardestCaseFilter>('all')
  let sort = $state<EvalHardestCaseSort>({
    field: 'passPowK',
    direction: 'asc',
  })

  let lowPassCount = $derived(filterHardestCases(cases, 'lowPass').length)
  let errorCaseCount = $derived(filterHardestCases(cases, 'hasErrors').length)

  let visibleCases = $derived(
    sortHardestCases(filterHardestCases(cases, filter), sort)
  )

  let activeFilterLabel = $derived(
    FILTER_OPTIONS.find(opt => opt.id === filter)?.label ?? 'All cases'
  )

  function toggleSort(field: EvalHardestCaseSortField) {
    if (sort.field === field) {
      sort = {
        field,
        direction: sort.direction === 'asc' ? 'desc' : 'asc',
      }
      return
    }
    sort = {
      field,
      direction:
        field === 'meanCost' || field === 'meanDuration' ? 'desc' : 'asc',
    }
  }

  function sortDirectionFor(
    field: EvalHardestCaseSortField
  ): 'asc' | 'desc' | undefined {
    return sort.field === field ? sort.direction : undefined
  }
</script>

<section class="eval-hardest-cases" aria-label="Hardest cases">
  <div class="eval-hardest-cases__header">
    <h2 class="eval-hardest-cases__title">
      <span>Hardest cases</span>
      <span class="tabular-nums text-subtle">[{visibleCases.length}]</span>
    </h2>

    <FilterPopover
      label={activeFilterLabel}
      anchor="below-end"
      showHeader={false}
      count={filter === 'all' ? 0 : 1}
      triggerClass="btn btn-ghost btn-sm rounded-full text-sm font-normal eval-hardest-cases__filter-btn"
    >
      {#snippet children(close)}
        <div class="filter-options">
          <FilterOption
            selected={filter === 'all'}
            onclick={() => {
              filter = 'all'
              close()
            }}
          >
            <span>All cases</span>
            <span class="tabular-nums text-subtle">[{cases.length}]</span>
          </FilterOption>
          <FilterOption
            selected={filter === 'lowPass'}
            onclick={() => {
              filter = 'lowPass'
              close()
            }}
          >
            <span>&lt;25% pass</span>
            <span class="tabular-nums text-subtle">[{lowPassCount}]</span>
          </FilterOption>
          <FilterOption
            selected={filter === 'hasErrors'}
            onclick={() => {
              filter = 'hasErrors'
              close()
            }}
          >
            <span>Has errors</span>
            <span class="tabular-nums text-subtle">[{errorCaseCount}]</span>
          </FilterOption>
        </div>
      {/snippet}
    </FilterPopover>
  </div>

  {#if visibleCases.length === 0}
    <p class="px-4 py-6 text-sm text-subtle">
      {cases.length === 0
        ? 'No test cases recorded for the active runs.'
        : 'No test cases match this filter.'}
    </p>
  {:else}
    <div class="eval-hardest-cases__table-wrap">
      <ResizableTable
        columns={COLUMNS}
        storageKey="eval-overview-hardest-cases"
        caption="Hardest test cases across runs"
        fillColumn="caseName"
        selectable
        constrainToViewport
      >
        {#snippet header()}
          <tr>
            <th class="eval-hardest-table__th">
              <TableSortButton
                label="Test case"
                inlineDirection={true}
                direction={sortDirectionFor('caseName')}
                onclick={() => toggleSort('caseName')}
              >
                <TableColumnHeading label="Test case" />
              </TableSortButton>
            </th>
            <th class="eval-hardest-table__th eval-hardest-table__th--right">
              <div class="eval-hardest-table__th-help-group">
                <button
                  type="button"
                  class="eval-hardest-table__help-cue"
                  aria-label="Explain Pass^k"
                  use:floatingTooltip={EVAL_OVERVIEW_METRIC_HELP.passPowK}
                >
                  <HugeiconsIcon
                    icon={HelpCircleIcon}
                    size={12}
                    strokeWidth={1.6}
                    aria-hidden="true"
                  />
                </button>
                <TableSortButton
                  label="Pass^k"
                  align="right"
                  inlineDirection={true}
                  direction={sortDirectionFor('passPowK')}
                  onclick={() => toggleSort('passPowK')}
                >
                  <TableColumnHeading label="Pass^k" align="right" />
                </TableSortButton>
              </div>
            </th>
            <th class="eval-hardest-table__th eval-hardest-table__th--right">
              <div class="eval-hardest-table__th-help-group">
                <button
                  type="button"
                  class="eval-hardest-table__help-cue"
                  aria-label="Explain Pass@1"
                  use:floatingTooltip={EVAL_OVERVIEW_METRIC_HELP.passAt1}
                >
                  <HugeiconsIcon
                    icon={HelpCircleIcon}
                    size={12}
                    strokeWidth={1.6}
                    aria-hidden="true"
                  />
                </button>
                <TableSortButton
                  label="Pass@1"
                  align="right"
                  inlineDirection={true}
                  direction={sortDirectionFor('passAt1')}
                  onclick={() => toggleSort('passAt1')}
                >
                  <TableColumnHeading label="Pass@1" align="right" />
                </TableSortButton>
              </div>
            </th>
            <th class="eval-hardest-table__th eval-hardest-table__th--right">
              <TableSortButton
                label="Cost"
                align="right"
                inlineDirection={true}
                direction={sortDirectionFor('meanCost')}
                onclick={() => toggleSort('meanCost')}
              >
                <TableColumnHeading label="Cost" align="right" />
              </TableSortButton>
            </th>
            <th class="eval-hardest-table__th eval-hardest-table__th--right">
              <TableSortButton
                label="Duration"
                align="right"
                inlineDirection={true}
                direction={sortDirectionFor('meanDuration')}
                onclick={() => toggleSort('meanDuration')}
              >
                <TableColumnHeading label="Duration" align="right" />
              </TableSortButton>
            </th>
          </tr>
        {/snippet}

        {#snippet children()}
          {#each visibleCases as item (item.canonicalCaseKey)}
            {@const dot = overviewCaseDot(item)}
            {@const title = overviewCaseDisplayTitle(item)}
            {@const powText = formatOverviewPercent(item.passPowK)}
            {@const at1Text = formatOverviewPercent(item.passAt1)}
            {@const costText = formatOverviewCost(
              item.meanCost,
              item.costCurrency,
              currencyMode
            )}
            {@const durText = formatOverviewDuration(item.meanDuration)}
            {@const selected = selectedCaseKey === item.canonicalCaseKey}
            <tr
              class="eval-hardest-row item-state"
              data-overview-case-key={item.canonicalCaseKey}
              data-selectable-row
              use:selectableTableRow={{
                selected,
                onSelect: () => onSelectCase(item.canonicalCaseKey),
              }}
            >
              <td class="eval-hardest-cell eval-hardest-cell--name">
                <span class="eval-hardest-case-name">
                  <span
                    class="eval-semantic-dot eval-semantic-dot--{dot}"
                    aria-hidden="true"
                  ></span>
                  <span class="min-w-0 truncate" {title}>{title}</span>
                </span>
              </td>
              <td class="eval-hardest-cell eval-hardest-cell--num tabular-nums">
                {#if powText}
                  <span>{powText}</span>
                  {#if item.evaluatedRunCount > 0}
                    <span class="text-subtle">
                      ({item.passedAllRuns}/{item.evaluatedRunCount})
                    </span>
                  {/if}
                {/if}
              </td>
              <td class="eval-hardest-cell eval-hardest-cell--num tabular-nums">
                {at1Text}
              </td>
              <td class="eval-hardest-cell eval-hardest-cell--num tabular-nums">
                {costText}
              </td>
              <td class="eval-hardest-cell eval-hardest-cell--num tabular-nums">
                {durText}
              </td>
            </tr>
          {/each}
        {/snippet}
      </ResizableTable>
    </div>
  {/if}
</section>

<style lang="postcss">
  @reference "../../app.css";

  .eval-hardest-cases {
    @apply flex min-w-0 flex-col pt-2;
  }

  .eval-hardest-cases__header {
    @apply flex items-center justify-between gap-2 px-4 py-1.5;
  }

  .eval-hardest-cases__title {
    @apply flex min-w-0 items-center gap-1.5 text-sm font-normal text-base-content;
  }

  :global(.eval-hardest-cases__filter-btn) {
    color: var(--color-subtle);
    height: 1.75rem;
    min-height: 1.75rem;
    padding-inline: 0.6rem;
  }

  :global(.eval-hardest-cases__filter-btn:hover) {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .eval-hardest-cases__table-wrap {
    @apply px-2 pb-4;
  }

  .eval-hardest-table__th {
    @apply text-left font-normal;
  }

  .eval-hardest-table__th--right {
    @apply text-right;
  }

  .eval-hardest-table__th-help-group {
    @apply flex items-center justify-end gap-0.5;
  }

  .eval-hardest-table__th-help-group :global(.table-sort) {
    @apply w-auto flex-initial;
  }

  .eval-hardest-table__help-cue {
    @apply inline-flex size-4 shrink-0 cursor-help items-center justify-center rounded-md transition-opacity;
    color: var(--color-subtle);
    opacity: 0;
  }

  .eval-hardest-table__th:hover .eval-hardest-table__help-cue,
  .eval-hardest-table__th:focus-within .eval-hardest-table__help-cue {
    opacity: 0.72;
  }

  .eval-hardest-table__th .eval-hardest-table__help-cue:hover,
  .eval-hardest-table__th .eval-hardest-table__help-cue:focus-visible {
    color: var(--color-base-content);
    opacity: 1;
  }

  .eval-hardest-row {
    @apply cursor-pointer rounded-lg;
  }

  .eval-hardest-cell {
    @apply px-2 py-2 text-sm text-base-content;
  }

  .eval-hardest-cell--name {
    @apply min-w-0;
  }

  .eval-hardest-cell--num {
    @apply text-right whitespace-nowrap;
  }

  .eval-hardest-case-name {
    @apply flex min-w-0 items-center gap-2;
  }

  .eval-semantic-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-semantic-dot--pass {
    background: var(--eval-pass-color);
  }

  .eval-semantic-dot--warn {
    background: var(--color-warning);
  }

  .eval-semantic-dot--fail {
    background: var(--color-error);
  }

  .eval-semantic-dot--none {
    border: 1px solid var(--color-subtle);
  }
</style>
