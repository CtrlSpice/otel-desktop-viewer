<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    ChartHistogramIcon,
    ChartLineData02Icon,
  } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ChartAggregateSummaryRows from '@/features/metrics/Charts/ChartAggregateSummaryRows.svelte'
  import type { DockedChartSelection } from '@/features/metrics/Charts/chart-selection-attach-context'

  type Props = {
    selection: DockedChartSelection
    isHistogram: boolean
    activeView: string
    canAttachContext: boolean
    isAttached: boolean
    onToggleAttach: () => void
    onClose: () => void
  }

  let {
    selection,
    isHistogram,
    activeView,
    canAttachContext,
    isAttached,
    onToggleAttach,
    onClose,
  }: Props = $props()

  const bubbleLabel = $derived(
    isHistogram ? 'Bucket' : activeView === 'rate' ? 'Rate' : 'Datapoint'
  )

  const flatColumnRows = $derived(
    selection.rowColumns.flatMap(column => column)
  )

  function isPercentileRow(row: { key: string; label: string }): boolean {
    return /^p\d/i.test(row.key) || /^p\d/i.test(row.label)
  }

  function hasSemanticColor(color: string | undefined): boolean {
    return Boolean(
      color && color !== 'transparent' && color !== 'var(--color-base-content)'
    )
  }

  const statColumnRows = $derived(
    flatColumnRows.filter(row => !isPercentileRow(row))
  )

  const percentileColumnRows = $derived(
    flatColumnRows.filter(row => isPercentileRow(row))
  )
</script>

{#snippet bubbleIcon()}
  <HugeiconsIcon
    icon={isHistogram ? ChartHistogramIcon : ChartLineData02Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
  />
{/snippet}

{#snippet statRow(row: (typeof flatColumnRows)[number])}
  <span class="inline-flex items-center gap-1.5">
    {#if hasSemanticColor(row.color)}
      <span
        class="mcp-metric-row__dot"
        style:--dot-color={row.color}
        aria-hidden="true"
      ></span>
    {/if}
    {#if row.glyph}
      <span class="text-subtle">{row.glyph}</span>
    {/if}
    <span class="text-subtle">{row.label}</span>
    <span class="text-base-content">{row.valueText}</span>
  </span>
{/snippet}

<section class="mcp-metric-detail" aria-label="Selected chart reading">
  <DetailBubble bare label={bubbleLabel} icon={bubbleIcon}>
    {#snippet labelSuffix()}
      {#if selection.timestamp}
        <span class="text-subtle tabular-nums"> · {selection.timestamp}</span>
      {/if}
    {/snippet}
    {#snippet action()}
      <div
        class="header-icon-controls"
        role="group"
        aria-label="Reading actions"
      >
        {#if canAttachContext}
          <button
            type="button"
            class="header-icon-button mcp-attach-btn tooltip tooltip-left"
            class:mcp-attach-btn--active={isAttached}
            aria-pressed={isAttached}
            aria-label={isAttached
              ? 'Remove reading from chat'
              : 'Add reading to chat'}
            data-tip={isAttached ? 'Remove from chat' : 'Add to chat'}
            onclick={onToggleAttach}
          >
            <HugeiconsIcon
              icon={BubbleChatAddIcon}
              altIcon={BubbleChatDoneIcon}
              showAlt={isAttached}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
        {/if}
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label="Close selection details"
          data-tip="Close selection details"
          onclick={onClose}
        >
          <HugeiconsIcon
            icon={Cancel01Icon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      </div>
    {/snippet}

    <div class="mcp-metric-summary">
      {#if selection.metaRows.length > 0}
        <div class="mcp-metric-summary__stats">
          {#each selection.metaRows as meta (`${meta.label}:${meta.valueText}`)}
            <span class="inline-flex items-baseline gap-1.5">
              <span class="text-subtle">{meta.label}</span>
              <span class="text-base-content">{meta.valueText}</span>
            </span>
          {/each}
        </div>
      {/if}

      {#if flatColumnRows.length > 0}
        {#if statColumnRows.length > 0}
          <div class="mcp-metric-summary__stats">
            {#each statColumnRows as row (row.key)}
              {@render statRow(row)}
            {/each}
          </div>
        {/if}
        {#if percentileColumnRows.length > 0}
          <div class="mcp-metric-summary__stats">
            {#each percentileColumnRows as row (row.key)}
              {@render statRow(row)}
            {/each}
          </div>
        {/if}
      {:else if selection.rows.length > 0}
        <ul class="m-0 flex list-none flex-col gap-1 p-0 tabular-nums">
          {#each selection.rows as row (row.key)}
            <li class="flex min-w-0 items-center gap-2">
              {#if hasSemanticColor(row.color)}
                <span
                  class="mcp-metric-row__dot"
                  style:--dot-color={row.color}
                  aria-hidden="true"
                ></span>
              {/if}
              <span
                class="min-w-0 flex-1 truncate text-subtle"
                title={row.label}
              >
                {#if row.glyph}
                  <span class="mr-1">{row.glyph}</span>
                {/if}
                {row.label}
              </span>
              <span class="shrink-0 text-base-content">{row.valueText}</span>
            </li>
          {/each}
        </ul>
      {/if}

      {#if selection.aggregateRows.length > 0}
        <ChartAggregateSummaryRows rows={selection.aggregateRows} />
      {/if}
    </div>
  </DetailBubble>
</section>

<style lang="postcss">
  @reference "../app.css";

  .mcp-metric-detail {
    @apply flex flex-col gap-2;
  }

  .mcp-metric-detail :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-metric-summary {
    @apply flex flex-col gap-1.5 py-2 text-sm;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-metric-summary__stats {
    @apply flex flex-wrap items-baseline gap-x-5 gap-y-1 tabular-nums;
  }

  .mcp-metric-row__dot {
    @apply size-2 shrink-0 rounded-full;
    background-color: var(--dot-color);
  }

  .mcp-metric-detail :global(.chart-aggregate-summary) {
    list-style: none;
    margin: 0.35rem 0 0;
    padding: 0.3rem 0 0;
    border-top: 1px solid var(--color-border);
    display: grid;
    grid-template-columns: auto minmax(0, 1fr) auto;
    column-gap: 0.4rem;
    row-gap: 0.18rem;
    align-items: baseline;
    font-size: var(--text-base);
    line-height: var(--text-base--line-height);
  }

  .mcp-metric-detail :global(.chart-aggregate-summary__row) {
    display: contents;
  }

  .mcp-metric-detail :global(.chart-aggregate-summary__line) {
    width: 1.125rem;
    align-self: center;
    border-top: 2px dashed var(--agg-color, var(--color-primary));
  }

  .mcp-metric-detail :global(.chart-aggregate-summary__label) {
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    color: var(--color-subtle);
  }

  .mcp-metric-detail :global(.chart-aggregate-summary__value) {
    font-variant-numeric: tabular-nums;
    font-weight: 400;
    text-align: right;
    white-space: nowrap;
    color: var(--color-base-content);
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }
</style>
