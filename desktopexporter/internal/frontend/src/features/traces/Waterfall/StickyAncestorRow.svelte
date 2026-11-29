<script lang="ts">
  import TreeRowIdentity from '@/components/shared/Tree/TreeRowIdentity.svelte'
  import SpanBar from '@/components/shared/Visuals/SpanBar.svelte'
  import TimelineMarkers from './TimelineMarkers.svelte'
  import WaterfallTimeGuides from './WaterfallTimeGuides.svelte'
  import type { WaterfallAxis } from './WaterfallTimeAxisHeader.svelte'
  import type { WaterfallRowData } from './waterfall-layout'
  import { columnCell, type SizedWaterfallColumn } from './waterfall-columns'
  import { formatDuration } from '@/utils/time'
  import {
    BAR_LABEL_GAP_REM,
    DURATION_GUTTER_REM,
    MARKER_CLUSTER_DISTANCE_REM,
    OUTSIDE_RECORD_SLOT_REM,
    TIMELINE_LEFT_INSET_REM,
    WATERFALL_BAR_HEIGHT_REM,
    clusterTimelineRecords,
    type TimelineRecord,
  } from './timeline-markers'
  import { remToPx } from '@/state/panel-width'

  let {
    row,
    selected,
    spanColWidth,
    optionalColumns,
    timeAxis,
    timelineWidth,
    traceStart,
    traceEnd,
    showStem = true,
    onSelect,
    onSelectTimelineRecord,
  }: {
    row: WaterfallRowData
    selected: boolean
    spanColWidth: number
    optionalColumns: SizedWaterfallColumn[]
    timeAxis: WaterfallAxis
    timelineWidth: number
    traceStart: bigint
    traceEnd: bigint
    showStem?: boolean
    onSelect: () => void
    onSelectTimelineRecord: (record: TimelineRecord) => void
  } = $props()
  const span = $derived(row.spanNode.spanData)
  const duration = $derived(
    span.endTime < span.startTime
      ? 'Invalid timing'
      : formatDuration(span.endTime - span.startTime)
  )
  const columns = $derived(
    [spanColWidth, ...optionalColumns.map(column => column.width)]
      .map(width => `${width}px`)
      .join(' ') + ' minmax(0, 1fr)'
  )
  const markers = $derived(
    clusterTimelineRecords(
      row.records,
      traceStart,
      traceEnd,
      timelineWidth,
      remToPx(MARKER_CLUSTER_DISTANCE_REM)
    )
  )
</script>

<div class="sticky-ancestor-row-shell" data-sticky-span={span.spanID}>
  <button
    type="button"
    class="sticky-ancestor-row item-state"
    class:table-row--selected={selected}
    aria-label="Go to ancestor {span.name}, level {row.spanNode.depth + 1}"
    aria-current={selected ? 'true' : undefined}
    title="Go to {span.name} · {span.spanID}"
    style:grid-template-columns={columns}
    onclick={onSelect}
  >
    <span class="sticky-ancestor-row__name" aria-hidden="true">
      <TreeRowIdentity
        name={span.name}
        depth={row.spanNode.depth}
        tree={row.tree}
        color={row.color}
        {showStem}
      >
        <span class="block truncate">{span.name}</span>
      </TreeRowIdentity>
    </span>
    {#each optionalColumns as column (column.id)}
      {@const cell = columnCell(span, column)}
      <span class="sticky-ancestor-row__attribute" aria-hidden="true">
        {cell.text}
      </span>
    {/each}
    <span
      class="sticky-ancestor-row__bar-area"
      aria-hidden="true"
      style:--bar-color={row.color}
      style:--waterfall-bar-height="{WATERFALL_BAR_HEIGHT_REM}rem"
    >
      <span
        class="sticky-ancestor-row__timeline"
        style:left="{TIMELINE_LEFT_INSET_REM}rem"
        style:right="{DURATION_GUTTER_REM + OUTSIDE_RECORD_SLOT_REM}rem"
      >
        <WaterfallTimeGuides axis={timeAxis} />
        <SpanBar
          offsetPercent={row.offsetPercent}
          widthPercent={row.widthPercent}
        />
        <span
          class="sticky-ancestor-row__duration"
          style:left="calc({row.offsetPercent + row.widthPercent}% + {BAR_LABEL_GAP_REM}rem)"
        >
          {duration}
        </span>
      </span>
    </span>
  </button>
  {#if markers.length > 0}
    <div
      class="sticky-ancestor-row__markers-grid"
      style:grid-template-columns={columns}
      style:--timeline-left-inset="{TIMELINE_LEFT_INSET_REM}rem"
      style:--duration-gutter="{DURATION_GUTTER_REM}rem"
      style:--outside-record-slot="{OUTSIDE_RECORD_SLOT_REM}rem"
    >
      <div class="sticky-ancestor-row__markers-bar">
        <div class="sticky-ancestor-row__markers-frame">
          <TimelineMarkers
            {markers}
            spanColor={row.color}
            spanStartTime={span.startTime}
            onSelectRecord={onSelectTimelineRecord}
          />
        </div>
      </div>
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference "../../../app.css";
  .sticky-ancestor-row-shell {
    @apply relative w-full;
    height: var(--sticky-row-height, var(--table-row-h));
    background-color: var(--color-base-100);
  }
  .sticky-ancestor-row {
    @apply relative grid h-full w-full cursor-pointer items-center border-0 p-0 text-left text-sm font-normal text-base-content;
    --item-idle-bg: transparent;
    pointer-events: auto;
    outline-offset: -2px;
  }
  .sticky-ancestor-row__name {
    @apply min-w-0 overflow-hidden px-2;
  }
  .sticky-ancestor-row__attribute {
    @apply block min-w-0 truncate;
    padding-inline: var(--table-cell-inline-padding);
  }
  .sticky-ancestor-row__bar-area {
    @apply relative h-full min-w-0;
  }
  .sticky-ancestor-row__timeline {
    @apply absolute top-0 bottom-0;
  }
  .sticky-ancestor-row__duration {
    @apply absolute whitespace-nowrap text-base leading-none tabular-nums;
    top: 50%;
    transform: translateY(-50%);
  }
  .sticky-ancestor-row__markers-grid {
    @apply pointer-events-none absolute inset-0 grid;
  }
  .sticky-ancestor-row__markers-bar {
    @apply relative h-full min-w-0;
    grid-column: -2 / -1;
  }
  .sticky-ancestor-row__markers-frame {
    @apply absolute top-0 bottom-0 overflow-visible;
    left: var(--timeline-left-inset);
    right: calc(var(--duration-gutter) + var(--outside-record-slot));
  }
</style>
