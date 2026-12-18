<script lang="ts">
  import Identifier from '@/components/shared/Identifier.svelte'
  import TableValueCell from '@/components/shared/Tables/TableValueCell.svelte'
  import { columnLabel, type WaterfallColumn } from './waterfall-columns'
  import type { WaterfallSpan as SpanData } from '@/types/api-types'
  import type { WaterfallRowData } from './waterfall-layout'
  import { formatDuration } from '@/utils/time'
  import TreeRowIdentity from '@/components/shared/Tree/TreeRowIdentity.svelte'
  import SpanBar from '@/components/shared/Visuals/SpanBar.svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { BiohazardIcon, FocusIcon } from '@hugeicons/core-free-icons'
  import TimelineMarkers from './TimelineMarkers.svelte'
  import WaterfallTimeGuides from './WaterfallTimeGuides.svelte'
  import type { WaterfallAxis } from './WaterfallTimeAxisHeader.svelte'
  import {
    BAR_LABEL_GAP_REM,
    DURATION_GUTTER_REM,
    MARKER_CLUSTER_DISTANCE_REM,
    OUTSIDE_RECORD_SLOT_REM,
    TIMELINE_LEFT_INSET_REM,
    WATERFALL_BAR_HEIGHT_REM,
    clusterTimelineRecords,
  } from './timeline-markers'
  import { remToPx } from '@/state/panel-width'
  import { columnCell, type SizedWaterfallColumn } from './waterfall-columns'

  type Props = {
    row: WaterfallRowData
    selected: boolean
    highlighted?: boolean
    dimmed?: boolean
    tabbable: boolean
    visible: boolean
    subtreeCollapsed: boolean
    rowIndex: number
    spanColWidth: number
    optionalColumns?: SizedWaterfallColumn[]
    timelineWidth: number
    timeAxis: WaterfallAxis
    traceStart: bigint
    traceEnd: bigint
    matched?: boolean
    matchBefore?: boolean
    matchAfter?: boolean
    onRowClick: () => void
    onInspectColumn?: (column: WaterfallColumn) => void
    onFocusSubtree?: () => void
    onToggleExpand: () => void
    onSelectTimelineRecord: (
      record: import('./timeline-markers').TimelineRecord
    ) => void
  }

  let {
    row,
    selected,
    highlighted = false,
    dimmed = false,
    tabbable,
    visible,
    subtreeCollapsed,
    rowIndex,
    spanColWidth,
    optionalColumns = [],
    timelineWidth,
    timeAxis,
    traceStart,
    traceEnd,
    matched = false,
    matchBefore = false,
    matchAfter = false,
    onRowClick,
    onInspectColumn,
    onFocusSubtree,
    onToggleExpand,
    onSelectTimelineRecord,
  }: Props = $props()

  let span = $derived(row.spanNode.spanData)

  /**
   * Two different messages, because the spans are in two different positions.
   * Every span in a stranded subtree is *affected*: it was recovered by the
   * cycle-aware walk and would otherwise be missing entirely. Exactly one is
   * the retained cycle point: its reported parent is at or below it in the
   * recovered branch, but that does not identify which parent link is wrong.
   */
  let cycleLabel = $derived(
    row.spanNode.salvaged
      ? row.spanNode.cyclePoint
        ? "Cycle detected: this span's reported parent is at or below it in " +
          'the recovered branch, so following parent IDs would loop instead ' +
          'of reaching the trace root. Check the parent assignments in the ' +
          'emitting service.'
        : 'Recovered from a broken part of this trace: a parent link forms a ' +
          'loop, so these spans have no place under the root.'
      : ''
  )
  let durationLabel = $derived(formatDuration(span.endTime - span.startTime))

  let hasChildren = $derived(row.tree.childrenCount > 0)
  let ariaLevel = $derived(row.spanNode.depth + 1)

  let markers = $derived(
    clusterTimelineRecords(
      row.records,
      traceStart,
      traceEnd,
      timelineWidth,
      remToPx(MARKER_CLUSTER_DISTANCE_REM)
    )
  )
</script>

<!-- The virtual list wraps this row in divs, so its production role must be explicit. -->
<!-- svelte-ignore a11y_no_redundant_roles -->
<tr
  role="row"
  class="waterfall-row item-state"
  class:table-row--selected={selected}
  class:waterfall-row--highlighted={highlighted}
  class:waterfall-row--matched={matched}
  class:waterfall-row--dimmed={dimmed}
  class:waterfall-row--joined-before={(matched || highlighted) && matchBefore}
  class:waterfall-row--joined-after={(matched || highlighted) && matchAfter}
  data-span-id={span.spanId}
  data-highlighted={highlighted ? 'true' : undefined}
  style:visibility={visible ? 'visible' : 'collapse'}
  tabindex={tabbable && visible ? 0 : -1}
  onclick={() => {
    if (window.getSelection()?.isCollapsed !== false) onRowClick()
  }}
  aria-hidden={!visible ? true : undefined}
  aria-level={ariaLevel}
  aria-rowindex={rowIndex}
  aria-selected={selected}
  aria-expanded={hasChildren ? !subtreeCollapsed : undefined}
>
  <td
    role="rowheader"
    class="waterfall-row__td-name px-2 py-0 align-middle"
    style:width="{spanColWidth}px"
  >
    <TreeRowIdentity
      name={span.name}
      depth={row.spanNode.depth}
      tree={row.tree}
      color={row.color}
      {subtreeCollapsed}
      onToggle={onToggleExpand}
      toggleClass="waterfall-row__tree-toggle"
      titleClass="waterfall-row__title text-base-content"
    >
      <TableValueCell
        label="span field: name"
        text={span.name}
        inset={false}
        onInspect={() =>
          onInspectColumn
            ? onInspectColumn({ source: 'span', key: 'name', field: true })
            : onRowClick()}
      />
      {#snippet trailing()}
        {#if onFocusSubtree}
          <button
            type="button"
            class="btn btn-ghost btn-xs tooltip subtree-action"
            aria-label={`Focus on ${span.name} subtree`}
            data-tip="Focus subtree"
            onclick={event => {
              event.stopPropagation()
              onFocusSubtree()
            }}
          >
            <HugeiconsIcon icon={FocusIcon} size={14} aria-hidden="true" />
          </button>
        {/if}
        {#if cycleLabel}
          <span
            class="waterfall-row__cycle"
            class:waterfall-row__cycle--cycle-point={row.spanNode.cyclePoint}
            title={cycleLabel}
            aria-label={cycleLabel}
            role="img"
          >
            {#if row.spanNode.cyclePoint}
              <HugeiconsIcon
                icon={BiohazardIcon}
                size="1em"
                strokeWidth={1.5}
                aria-hidden="true"
              />
            {:else}
              <span aria-hidden="true">{'\u26A0'}</span>
            {/if}
          </span>
        {/if}
        <span class="col-resize-marker" aria-hidden="true"></span>
      {/snippet}
    </TreeRowIdentity>
  </td>
  {#each optionalColumns as column (column.id)}
    {@const cell = columnCell(span, column)}
    <td
      role="gridcell"
      class="p-0 align-middle text-sm"
      style:width="{column.width}px"
      data-column-id={column.id}
      title={cell.title}
    >
      {#if cell.missing}
        <span
          class="waterfall-row__missing block truncate text-base-content/50"
        >
          {cell.text}
        </span>
      {:else}
        <TableValueCell
          label={columnLabel(column)}
          text={cell.text}
          numeric={cell.numeric}
          onInspect={() =>
            onInspectColumn ? onInspectColumn(column) : onRowClick()}
        >
          {#if column.field && column.source === 'span' && ['traceId', 'spanId', 'parentSpanId'].includes(column.key)}<Identifier
              value={cell.text}
            />{:else}{cell.text}{/if}
        </TableValueCell>
      {/if}
      <span class="col-resize-marker" aria-hidden="true"></span>
    </td>
  {/each}
  <td role="gridcell" class="waterfall-row__td-bar p-0 align-middle">
    <div
      class="waterfall-row__bar-area"
      style:--bar-color={row.color}
      style:--timeline-left-inset="{TIMELINE_LEFT_INSET_REM}rem"
      style:--duration-gutter="{DURATION_GUTTER_REM}rem"
      style:--outside-record-slot="{OUTSIDE_RECORD_SLOT_REM}rem"
      style:--bar-label-gap="{BAR_LABEL_GAP_REM}rem"
      style:--waterfall-bar-height="{WATERFALL_BAR_HEIGHT_REM}rem"
    >
      <div class="waterfall-row__timeline-frame">
        <WaterfallTimeGuides axis={timeAxis} />
        <SpanBar
          class="waterfall-row__bar"
          offsetPercent={row.offsetPercent}
          widthPercent={row.widthPercent}
        />
        <span
          class="waterfall-row__bar-label"
          style:left="calc({row.offsetPercent + row.widthPercent}% +
          var(--bar-label-gap))"
        >
          {durationLabel}
        </span>
        {#if markers.length > 0}
          <div class="waterfall-row__markers">
            <TimelineMarkers
              {markers}
              spanColor={row.color}
              spanStartTime={span.startTime}
              onSelectRecord={onSelectTimelineRecord}
            />
          </div>
        {/if}
      </div>
    </div>
  </td>
</tr>

<style lang="postcss">
  @reference "../../../app.css";
  @media (hover: hover) {
    .waterfall-row:not(:hover):not(:focus-within):not(.table-row--selected)
      .subtree-action {
      opacity: 0;
    }
  }
  .waterfall-row {
    @apply cursor-pointer border-none;
    height: var(--table-row-h);
  }

  .waterfall-row__missing {
    padding-inline: var(--table-cell-inline-padding, 0.5rem);
  }

  /* Marks a span the cycle-aware walk recovered. flex-none so it survives the
     title's truncation rather than being squeezed out of a narrow column --
     the badge is the reason the row is worth reading. One glyph, two colors:
     every stranded span warns in the theme's warning gold, and only the
     retained cycle point escalates to the error red. */
  .waterfall-row__cycle {
    @apply flex-none text-warning text-xs leading-none;
  }

  .waterfall-row__cycle--cycle-point {
    @apply text-error text-sm font-normal;
  }

  .waterfall-row__bar-area {
    @apply relative flex items-center;
    height: var(--table-row-h);
  }

  .waterfall-row__timeline-frame {
    @apply absolute top-0 bottom-0;
    left: var(--timeline-left-inset);
    right: calc(var(--duration-gutter) + var(--outside-record-slot));
  }

  .waterfall-row__markers {
    @apply pointer-events-none absolute inset-0 z-20 overflow-visible;
  }

  .waterfall-row__bar-label {
    @apply absolute z-[4] text-base tabular-nums whitespace-nowrap leading-none;
    top: 50%;
    transform: translateY(-50%);
    color: var(--color-base-content);
  }

  .waterfall-row--matched,
  .waterfall-row--highlighted {
    --item-idle-bg: var(--color-highlight-low);
    --item-hover-bg: var(--color-highlight-med);
    --item-selected-bg: var(--color-highlight-high);
  }

  .waterfall-row--matched.table-row--selected,
  .waterfall-row--highlighted.table-row--selected {
    --item-hover-bg: var(--color-highlight-high);
  }

  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    ) {
    color: var(--color-subtle);
  }

  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    )
    :global(.waterfall-row__title),
  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    )
    .waterfall-row__bar-label {
    color: var(--color-subtle);
  }

  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    )
    :global(.span-bar),
  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    )
    .waterfall-row__markers,
  .waterfall-row--dimmed:not(:hover):not(:focus-within):not(
      .table-row--selected
    )
    :global(.gutter__dot:not(.gutter__dot--hub)) {
    opacity: 0.35;
  }

  .waterfall-row--joined-before,
  .waterfall-row--joined-before > td:first-child,
  .waterfall-row--joined-before > td:last-child {
    border-top-left-radius: 0;
    border-top-right-radius: 0;
  }

  .waterfall-row--joined-after,
  .waterfall-row--joined-after > td:first-child,
  .waterfall-row--joined-after > td:last-child {
    border-bottom-left-radius: 0;
    border-bottom-right-radius: 0;
  }
</style>
