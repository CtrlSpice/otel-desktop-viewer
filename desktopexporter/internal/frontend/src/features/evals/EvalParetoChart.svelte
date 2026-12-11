<script lang="ts">
  import { scaleLinear } from 'd3-scale'
  import { curveStepAfter } from 'd3-shape'
  import { ScatterChart, Spline, Tooltip, type ChartState } from 'layerchart'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { HelpCircleIcon } from '@hugeicons/core-free-icons'
  import MetricChartPlot from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import {
    isChartActivationKey,
    orderedCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createOrderedChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import { formatEvalCost } from './eval-format'
  import { floatingTooltip } from './floating-tooltip'
  import {
    EVAL_OVERVIEW_Y_OPTIONS,
    computeParetoLabelLayout,
    formatOverviewAxisTick,
    formatOverviewDuration,
    formatOverviewPercent,
    type EvalOverviewXMetric,
    type EvalOverviewYMetric,
    type ParetoPoint,
    type ParetoScatterModel,
  } from './eval-overview'

  type Props = {
    scatter: ParetoScatterModel
    yMetric: EvalOverviewYMetric
    xMetric: EvalOverviewXMetric
    stagedRunIDs: readonly string[]
    onChangeYMetric: (next: EvalOverviewYMetric) => void
    onChangeXMetric: (next: EvalOverviewXMetric) => void
    onToggleStageRun: (runID: string) => void
    onInspectRun: (runID: string) => void
  }

  const PLOT_HEIGHT = 276
  const DEFAULT_PLOT_WIDTH = 640
  const PLOT_PADDING = { top: 38, right: 20, bottom: 30, left: 48 }

  let {
    scatter,
    yMetric,
    xMetric,
    stagedRunIDs,
    onChangeYMetric,
    onChangeXMetric,
    onToggleStageRun,
    onInspectRun,
  }: Props = $props()

  let parentWidth = $state(0)
  let chartContext = $state<ChartState<ParetoPoint> | undefined>(undefined)

  let stagedSet = $derived(new Set(stagedRunIDs))
  let plotWidth = $derived(
    parentWidth > 0 ? Math.max(280, parentWidth) : DEFAULT_PLOT_WIDTH
  )
  let innerWidth = $derived(
    Math.max(80, plotWidth - PLOT_PADDING.left - PLOT_PADDING.right)
  )
  let innerHeight = $derived(
    Math.max(80, PLOT_HEIGHT - PLOT_PADDING.top - PLOT_PADDING.bottom)
  )

  let linearXScale = $derived(scaleLinear())
  let linearYScale = $derived(scaleLinear())

  let xDomain = $derived.by((): [number, number] => {
    if (scatter.points.length === 0) return [0, 1]
    let maxX = 0
    for (const pt of scatter.points) {
      if (pt.x > maxX) maxX = pt.x
    }
    return [0, maxX > 0 ? maxX * 1.08 : 1]
  })

  let hoveredRunID = $derived(chartContext?.tooltip.data?.runID ?? null)

  let tooltipPointByID = $derived.by(() => {
    const map = new Map<string, ParetoPoint>()
    for (const pt of scatter.points) {
      map.set(pt.runID, pt)
    }
    return map
  })

  let chartAxes = $derived({
    xAxis: {
      rule: false as const,
      tickLength: 0,
      ticks: 5,
      tickLabelProps: { dy: 10, textAnchor: 'middle' as const },
      format: (value: number) =>
        formatOverviewAxisTick(
          value,
          xMetric,
          scatter.currencyMode,
          scatter.durationUnit
        ),
    },
    yAxis: {
      label: '',
      rule: false as const,
      tickLength: 0,
      ticks: [0, 25, 50, 75, 100],
      tickLabelProps: { dx: -8, textAnchor: 'end' as const },
      format: (value: number) => `${value}%`,
    },
  })

  let keyboardRunIDs = $derived.by(() => {
    const sorted = [...scatter.points].sort((a, b) => a.x - b.x || b.y - a.y)
    return sorted.map(pt => pt.runID)
  })

  const keyboardNavigation = createOrderedChartKeyboardCursor(
    () => keyboardRunIDs,
    () => stagedRunIDs[0] ?? null
  )
  let activeKeyboardCursor = $derived(keyboardNavigation.current)
  let keyboardFocused = $derived(keyboardNavigation.focused)

  let keyboardPoint = $derived.by((): ParetoPoint | null => {
    const cursor = activeKeyboardCursor
    if (!cursor) return null
    return tooltipPointByID.get(String(cursor.key)) ?? null
  })

  let keyboardReadout = $derived.by(() => {
    const pt = keyboardPoint
    if (!pt) return ''
    const score = formatOverviewPercent(pt.yRatio)
    const xText =
      xMetric === 'cost'
        ? formatEvalCost(pt.cost, pt.costCurrency, scatter.currencyMode)
        : formatOverviewDuration(pt.duration)
    const stagedText = stagedSet.has(pt.runID) ? ', staged for comparison' : ''
    const paretoText = pt.isFrontier ? ', Pareto optimal' : ''
    return `${pt.label}${paretoText}${stagedText}: ${score}${xText ? `, ${xText}` : ''}.`
  })

  const keyboardShortcuts = [
    'ArrowLeft',
    'ArrowRight',
    'Home',
    'End',
    'Enter',
    'Space',
  ]

  function handleChartKeydown(event: KeyboardEvent) {
    const command = orderedCursorCommandForKey(event)
    if (command) {
      event.preventDefault()
      event.stopPropagation()
      keyboardNavigation.move(command)
      return
    }
    if (isChartActivationKey(event.key) && keyboardPoint) {
      event.preventDefault()
      event.stopPropagation()
      if (event.shiftKey) {
        onInspectRun(keyboardPoint.runID)
      } else {
        onToggleStageRun(keyboardPoint.runID)
      }
    }
  }

  function handlePointClick(runID: string, event: MouseEvent) {
    event.stopPropagation()
    if (event.shiftKey) {
      onInspectRun(runID)
      return
    }
    onToggleStageRun(runID)
  }

  let omittedSummaryText = $derived.by(() => {
    if (scatter.omittedCount <= 0) return ''
    if (scatter.hasMixedCurrencies && xMetric === 'cost') {
      return `${scatter.mixedCurrencyCount} omitted (mixed currencies)`
    }
    const noun = scatter.omittedCount === 1 ? 'run' : 'runs'
    return `${scatter.omittedCount} ${noun} omitted`
  })
</script>

<section class="eval-pareto-chart" aria-label="Pareto scatter overview">
  <div class="eval-pareto-chart__canvas" bind:clientWidth={parentWidth}>
    <div class="eval-pareto-chart__y-control">
      <FilterPopover
        label={scatter.yAxisLabel}
        anchor="inward"
        showHeader={false}
        focusSelected={true}
        triggerClass="btn btn-ghost btn-sm rounded-full text-sm font-normal eval-pareto-axis-trigger"
      >
        {#snippet children(close)}
          <div class="filter-options eval-pareto-axis-menu">
            {#each EVAL_OVERVIEW_Y_OPTIONS as option (option.id)}
              <div class="eval-pareto-axis-option-row">
                <FilterOption
                  selected={yMetric === option.id}
                  onclick={() => {
                    onChangeYMetric(option.id)
                    close()
                  }}
                >
                  <span>{option.label}</span>
                </FilterOption>
                <button
                  type="button"
                  class="eval-pareto-help-btn"
                  aria-label={`Explain ${option.label}`}
                  use:floatingTooltip={option.helpText}
                >
                  <HugeiconsIcon
                    icon={HelpCircleIcon}
                    size={14}
                    strokeWidth={1.6}
                    aria-hidden="true"
                  />
                </button>
              </div>
            {/each}
          </div>
        {/snippet}
      </FilterPopover>
    </div>

    {#if scatter.points.length === 0}
      <div class="eval-pareto-chart__empty">
        {#if scatter.hasMixedCurrencies && xMetric === 'cost'}
          <p class="text-sm text-subtle">
            Runs use mixed cost currencies. Switch the X axis to Duration to
            compare timing across currencies.
          </p>
        {:else}
          <p class="text-sm text-subtle">
            No graded runs have {xMetric === 'cost' ? 'cost' : 'duration'} metrics
            to plot yet.
          </p>
        {/if}
      </div>
    {:else}
      <div class="eval-pareto-chart__host chart-keyboard-surface-host">
        <div
          class="eval-pareto-chart__plot-host"
          style:height="{PLOT_HEIGHT}px"
          style:width="{plotWidth}px"
        >
          <MetricChartPlot
            class="eval-pareto-plot"
            height={PLOT_HEIGHT}
            width={plotWidth}
            padding={PLOT_PADDING}
          >
            <ScatterChart
              bind:context={chartContext}
              width={plotWidth}
              height={PLOT_HEIGHT}
              data={[...scatter.points]}
              x="x"
              y="y"
              xScale={linearXScale}
              yScale={linearYScale}
              {xDomain}
              yDomain={[0, 100]}
              padding={PLOT_PADDING}
              tooltipContext
              highlight={false}
              grid={{ x: false, y: true }}
              rule={false}
              props={chartAxes}
            >
              {#snippet marks({ context })}
                {@const positioned = scatter.points.map(pt => ({
                  point: pt,
                  runID: pt.runID,
                  label: pt.label,
                  isFrontier: pt.isFrontier,
                  xPx: context.xScale(pt.x),
                  yPx: context.yScale(pt.y),
                }))}
                {@const labels = computeParetoLabelLayout({
                  points: positioned,
                  width: innerWidth,
                  height: innerHeight,
                })}

                {#if scatter.frontierLine.length >= 2}
                  <Spline
                    data={[...scatter.frontierLine]}
                    x="x"
                    y="y"
                    curve={curveStepAfter}
                    class="eval-pareto-frontier-halo"
                  />
                  <Spline
                    data={[...scatter.frontierLine]}
                    x="x"
                    y="y"
                    curve={curveStepAfter}
                    class="eval-pareto-frontier-line"
                  />
                {/if}

                <g class="eval-pareto-dots">
                  {#each positioned as item (item.runID)}
                    {@const isStaged = stagedSet.has(item.runID)}
                    {@const isActive =
                      hoveredRunID === item.runID ||
                      (keyboardFocused && keyboardPoint?.runID === item.runID)}
                    {@const radius = item.point.isFrontier ? 6 : 5}
                    {#if isStaged}
                      <circle
                        cx={item.xPx}
                        cy={item.yPx}
                        r={radius + 4}
                        fill="none"
                        stroke={item.point.color}
                        stroke-width="1.5"
                        stroke-opacity="0.72"
                        class="eval-pareto-dot__stage-ring"
                      />
                    {/if}
                    {#if isActive && !isStaged}
                      <circle
                        cx={item.xPx}
                        cy={item.yPx}
                        r={radius + 3.5}
                        fill="none"
                        stroke={item.point.color}
                        stroke-width="1.25"
                        stroke-opacity="0.45"
                      />
                    {/if}
                    <circle
                      cx={item.xPx}
                      cy={item.yPx}
                      r={isActive ? radius + 1 : radius}
                      fill={item.point.color}
                      stroke="var(--color-base-100)"
                      stroke-width="1.5"
                      class="eval-pareto-dot"
                    />
                    <!-- Pointer hit target complements ChartKeyboardSurface navigation -->
                    <!-- svelte-ignore a11y_click_events_have_key_events -->
                    <!-- svelte-ignore a11y_no_static_element_interactions -->
                    <circle
                      cx={item.xPx}
                      cy={item.yPx}
                      r={14}
                      fill="transparent"
                      class="eval-pareto-dot__hit"
                      data-scatter-run-id={item.runID}
                      data-staged={isStaged ? 'true' : undefined}
                      data-pareto={item.isFrontier ? 'true' : undefined}
                      onclick={event => handlePointClick(item.runID, event)}
                    />
                  {/each}
                </g>

                <g class="eval-pareto-labels" aria-hidden="true">
                  {#each labels as item (item.runID)}
                    <text
                      x={item.x}
                      y={item.y}
                      text-anchor={item.textAnchor}
                      class="eval-pareto-label"
                    >
                      {item.label}
                    </text>
                  {/each}
                </g>
              {/snippet}

              {#snippet tooltip({ context })}
                {@const pt = hoveredRunID
                  ? (tooltipPointByID.get(hoveredRunID) ?? null)
                  : null}
                <Tooltip.Root {context} class="chart-hover-card">
                  {#snippet children()}
                    {#if pt}
                      <Tooltip.Header value={pt.label} />
                      <Tooltip.List>
                        <Tooltip.Item
                          label="Pass^k"
                          value={pt.passPowK !== null
                            ? `${formatOverviewPercent(pt.passPowK)}${pt.repeatBadge ? ` (${pt.repeatBadge})` : ''}`
                            : ''}
                          color={pt.color}
                          valueAlign="right"
                        />
                        {#if pt.passAt1 !== null}
                          <Tooltip.Item
                            label="Pass@1"
                            value={formatOverviewPercent(pt.passAt1)}
                            valueAlign="right"
                          />
                        {/if}
                        {#if pt.cost !== null}
                          <Tooltip.Item
                            label="Cost"
                            value={formatEvalCost(
                              pt.cost,
                              pt.costCurrency,
                              scatter.currencyMode
                            )}
                            valueAlign="right"
                          />
                        {/if}
                        {#if pt.duration !== null}
                          <Tooltip.Item
                            label="Duration"
                            value={formatOverviewDuration(pt.duration)}
                            valueAlign="right"
                          />
                        {/if}
                      </Tooltip.List>
                    {/if}
                  {/snippet}
                </Tooltip.Root>
              {/snippet}
            </ScatterChart>
          </MetricChartPlot>
        </div>
        <ChartKeyboardSurface
          id="eval-pareto-scatter"
          label={`Pareto scatter plotting ${scatter.yAxisLabel} versus ${scatter.xAxisLabel}`}
          instructions="Use Left and Right arrows to step across runs. Press Enter or Space to stage a run for comparison, or Shift plus Enter to open it."
          readout={keyboardReadout}
          shortcuts={keyboardShortcuts}
          onKeydown={handleChartKeydown}
          onFocusChange={keyboardNavigation.setFocused}
        />
      </div>
    {/if}

    <div class="eval-pareto-chart__bottom-bar">
      <div class="eval-pareto-chart__status text-xs text-subtle">
        {#if omittedSummaryText}
          <span>{omittedSummaryText}</span>
        {:else if stagedRunIDs.length > 0}
          <span class="tabular-nums">
            {stagedRunIDs.length}
            {stagedRunIDs.length === 1 ? 'run' : 'runs'} staged
          </span>
        {/if}
      </div>

      <FilterPopover
        label={scatter.xAxisLabel}
        anchor="below-end"
        showHeader={false}
        focusSelected={true}
        triggerClass="btn btn-ghost btn-sm rounded-full text-sm font-normal eval-pareto-axis-trigger"
      >
        {#snippet children(close)}
          <div class="filter-options eval-pareto-axis-menu">
            <FilterOption
              selected={xMetric === 'cost'}
              disabled={scatter.hasMixedCurrencies}
              onclick={() => {
                onChangeXMetric('cost')
                close()
              }}
            >
              <span>Cost</span>
              {#if scatter.hasMixedCurrencies}
                <span class="text-xs text-subtle">(mixed currencies)</span>
              {/if}
            </FilterOption>
            <FilterOption
              selected={xMetric === 'duration'}
              onclick={() => {
                onChangeXMetric('duration')
                close()
              }}
            >
              <span>Duration</span>
            </FilterOption>
          </div>
        {/snippet}
      </FilterPopover>
    </div>
  </div>
</section>

<style lang="postcss">
  @reference "../../app.css";

  .eval-pareto-chart {
    @apply relative w-full px-4 pt-3 pb-2;
  }

  .eval-pareto-chart__canvas {
    @apply relative w-full rounded-xl bg-base-100;
  }

  .eval-pareto-chart__y-control {
    @apply absolute top-1 left-2 z-[2];
  }

  .eval-pareto-chart__host {
    @apply relative w-full;
  }

  .eval-pareto-chart__plot-host {
    @apply relative w-full;
  }

  .eval-pareto-chart__empty {
    @apply flex min-h-56 items-center justify-center px-6 py-12 text-center;
  }

  .eval-pareto-chart__bottom-bar {
    @apply flex items-center justify-between gap-2 px-2 pt-0.5;
  }

  .eval-pareto-chart__status {
    @apply min-w-0 truncate;
  }

  :global(.eval-pareto-axis-trigger) {
    color: var(--color-subtle);
    height: 1.75rem;
    min-height: 1.75rem;
    padding-inline: 0.6rem;
  }

  :global(.eval-pareto-axis-trigger:hover) {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .eval-pareto-axis-menu {
    min-width: 12rem;
  }

  .eval-pareto-axis-option-row {
    @apply flex items-center gap-1 pr-1;
  }

  .eval-pareto-axis-option-row :global(.filter-option) {
    @apply min-w-0 flex-1;
  }

  .eval-pareto-help-btn {
    @apply inline-flex size-6 shrink-0 cursor-help items-center justify-center rounded-md transition-colors;
    color: var(--color-subtle);
  }

  .eval-pareto-help-btn:hover,
  .eval-pareto-help-btn:focus-visible {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  :global(.eval-pareto-frontier-halo) {
    fill: none;
    stroke: var(--color-base-100);
    stroke-opacity: 0.72;
    stroke-width: 4;
    stroke-linecap: round;
    pointer-events: none;
  }

  :global(.eval-pareto-frontier-line) {
    fill: none;
    stroke: var(--color-primary);
    stroke-opacity: 0.78;
    stroke-width: 1.75;
    stroke-dasharray: 5 4;
    pointer-events: none;
  }

  .eval-pareto-dot {
    pointer-events: none;
    transition: r 120ms ease;
  }

  .eval-pareto-dot__stage-ring {
    pointer-events: none;
  }

  .eval-pareto-dot__hit {
    cursor: pointer;
  }

  .eval-pareto-label {
    font-size: 0.72rem;
    fill: var(--color-subtle);
    paint-order: stroke;
    stroke: var(--color-base-100);
    stroke-width: 3px;
    stroke-linejoin: round;
    pointer-events: none;
  }
</style>
