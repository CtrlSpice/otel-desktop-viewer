<script lang="ts">
  import {
    BarChart,
    Rect,
    Tooltip,
    scaleInvert,
    type ChartState,
  } from 'layerchart'
  import { scaleBand, scaleLinear, type ScaleBand } from 'd3-scale'
  import MetricChartPlot, {
    axisValue,
  } from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import { measureChartAxisGutter } from '@/features/metrics/Charts/chart-axis-gutter'
  import { chartScrollDiscovery } from '@/features/metrics/Charts/chart-scroll-discovery'
  import {
    isChartActivationKey,
    orderedCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createOrderedChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import { formatEvalCost } from '../eval-format'
  import {
    buildStepHoverTooltipSummary,
    computeStepSlotClusterLayout,
    computeStepSlotVisibleBarsGeometry,
    formatStepAxisTokens,
    resolveGroupBarAtPointer,
    type EvalStepChartBar,
    type EvalStepChartGroupInput,
    type EvalStepChartModel,
    type EvalStepChartSlot,
  } from './eval-step-chart'

  type Props = {
    model: EvalStepChartModel
    groups: readonly EvalStepChartGroupInput[]
    activeGroupKey: string | null
    activeStepIndex: number | null
    matchedStepIDs?: ReadonlySet<string> | null
    resetKey?: unknown
    onSelectStep: (groupKey: string, stepIndex: number) => void
  }

  type RenderedBar = {
    readonly key: string
    readonly slot: EvalStepChartSlot
    readonly bar: EvalStepChartBar
    readonly x: number
    readonly y: number
    readonly width: number
    readonly height: number
    readonly radius: number
  }

  const xScale = scaleBand<string>()
  const yScale = scaleLinear()

  function isBarActive(item: RenderedBar): boolean {
    return (
      item.slot.stepIndex === activeStepIndex &&
      (groups.length > 1 || item.bar.groupKey === activeGroup?.groupKey)
    )
  }

  type ChartMarksGeometry = {
    readonly bars: readonly RenderedBar[]
  }

  const FALLBACK_PADDING = {
    top: 24,
    right: 10,
    bottom: 36,
    left: 40,
  } as const

  const CHART_HEIGHT_PX = 168
  const MIN_CHART_WIDTH_PX = 240

  function histogramBandScale(context: ChartState): ScaleBand<string> {
    // SAFETY: This BarChart receives scaleBand<string>() below. LayerChart copies that
    // scale while preserving its kind, but its public context erases the type.
    return context.xScale as ScaleBand<string>
  }

  let {
    model,
    groups,
    activeGroupKey,
    activeStepIndex,
    matchedStepIDs = null,
    resetKey = null,
    onSelectStep,
  }: Props = $props()

  const chartInstanceID = $props.id()
  const safePrefix = chartInstanceID.replace(/[^a-zA-Z0-9_-]/g, '_')
  const keyboardSurfaceID = `eval-step-chart-keyboard-${safePrefix}`

  let parentWidth = $state(0)
  let yAxisInset = $state<number>(FALLBACK_PADDING.left)
  let chartContext = $state<ChartState | undefined>(undefined)
  let histogramScroll = $state<HTMLElement | undefined>(undefined)

  let chartPadding = $derived({
    ...FALLBACK_PADDING,
    left: Math.max(36, yAxisInset),
  })

  let slotWidthPx = $derived(
    groups.length > 1 ? Math.max(32, Math.ceil(groups.length * 7.5 + 10)) : 24
  )

  let chartWidth = $derived.by(() => {
    const natural = Math.max(1, model.maxStepCount) * slotWidthPx
    const lower = Math.max(
      MIN_CHART_WIDTH_PX,
      natural,
      chartPadding.left + chartPadding.right + slotWidthPx
    )
    if (parentWidth <= 0) return lower
    return Math.max(parentWidth, lower)
  })

  let plotWidth = $derived(
    Math.max(40, chartWidth - chartPadding.left - chartPadding.right)
  )

  let chartXRange = $derived.by((): [number, number] => {
    const maxSpan =
      Math.max(1, model.maxStepCount) * (groups.length > 1 ? 40 : 32)
    const usableRight = Math.max(32, plotWidth - 28)
    return [6, Math.min(usableRight, 6 + maxSpan)]
  })

  let activeGroup = $derived(
    groups.find(g => g.groupKey === activeGroupKey) ?? groups[0] ?? null
  )

  let activeSlot = $derived(
    activeStepIndex !== null ? (model.slots[activeStepIndex] ?? null) : null
  )

  let hoveredSlotKey = $derived(chartContext?.tooltip.data?.key ?? null)

  let chartMarks = $derived.by((): ChartMarksGeometry => {
    const context = chartContext
    if (!context) return { bars: [] }
    const xs = histogramBandScale(context)
    const bandwidth = xs.bandwidth()
    const baseline = context.yScale(0)
    const yTopBound = Math.min(context.yRange[0] ?? 0, context.yRange[1] ?? 0)
    const plotHeight = Math.max(1, baseline - yTopBound)
    const bars: RenderedBar[] = []

    for (const slot of model.slots) {
      const bandX = xs(slot.key)
      if (bandX === undefined) continue
      const placed = computeStepSlotVisibleBarsGeometry(
        slot,
        bandX,
        bandwidth,
        groups.length
      )
      for (const item of placed.bars) {
        const { bar, x, width } = item
        const hasPositiveValue = bar.value !== null && bar.value > 0
        if (hasPositiveValue || bar.hasError) {
          const rawH = hasPositiveValue
            ? Math.max(
                5,
                Math.max(0, baseline - context.yScale(bar.value ?? 0))
              )
            : 6
          const height = Math.min(plotHeight, rawH)
          const y = baseline - height
          const radius = Math.min(6, width / 2, height / 2)
          bars.push({
            key: `${slot.key}:${bar.groupKey}`,
            slot,
            bar,
            x,
            y,
            width,
            height,
            radius,
          })
        }
      }
    }
    return { bars }
  })

  function slotTrackBounds(
    slot: EvalStepChartSlot,
    xs: ScaleBand<string>,
    groupTotal: number
  ) {
    const x0 = xs(slot.key)
    if (x0 == null) return null
    const bandwidth = xs.bandwidth()
    const stepWidth = xs.step()
    const laneCount = groupTotal > 1 ? groupTotal : 1
    const cluster = computeStepSlotClusterLayout(
      x0,
      bandwidth,
      groupTotal,
      laneCount
    )
    const trackWidth = Math.max(
      cluster.barWidth + 6,
      Math.min(stepWidth - 2, cluster.clusterWidth + 6)
    )
    const bandCenter = x0 + bandwidth / 2
    return {
      x: bandCenter - trackWidth / 2,
      width: trackWidth,
      center: bandCenter,
    }
  }

  function formatYTick(value: number): string {
    if (model.metric === 'cost') {
      return formatEvalCost(
        value,
        model.currencyMode.kind === 'single'
          ? model.currencyMode.currency
          : null,
        model.currencyMode
      )
    }
    return formatStepAxisTokens(value)
  }

  let chartAxes = $derived({
    xAxis: {
      label: 'step',
      rule: false as const,
      tickLength: 0,
      ticks: [...model.xTickKeys],
      tickLabelProps: { dy: 15, textAnchor: 'middle' as const },
      labelProps: {
        x: plotWidth,
        y: chartContext?.yRange[0],
        dy: -8,
        textAnchor: 'end' as const,
        verticalAnchor: 'end' as const,
      },
    },
    yAxis: {
      ...axisValue(model.yAxisLabel),
      ticks: model.hasPositiveMetric
        ? chartContext?.yScale.ticks?.(3).filter((value: number) => value !== 0)
        : [],
      format: (value: number) => (value === 0 ? '' : formatYTick(value)),
    },
  })

  let keyboardSlotKeys = $derived(model.slots.map(slot => slot.key))
  const keyboardNavigation = createOrderedChartKeyboardCursor(
    () => keyboardSlotKeys,
    () => (activeSlot ? activeSlot.key : null)
  )
  let activeKeyboardCursor = $derived(keyboardNavigation.current)
  let keyboardFocused = $derived(keyboardNavigation.focused)

  let keyboardSlot = $derived.by((): EvalStepChartSlot | null => {
    const cursor = activeKeyboardCursor
    if (!cursor) return null
    return model.slotByKey.get(String(cursor.key)) ?? null
  })

  let keyboardReadout = $derived.by((): string => {
    const slot = keyboardSlot
    if (!slot) return ''
    const targetBar =
      slot.bars.find(b => b.groupKey === activeGroup?.groupKey) ??
      slot.bars[0] ??
      null
    if (!targetBar) return `Step ${slot.stepOrder} of ${model.maxStepCount}.`
    let valPart = ''
    if (model.metric === 'cost') {
      if (targetBar.formattedCost) {
        valPart = ` ${targetBar.formattedCost}.`
      }
    } else if (targetBar.formattedTotalTokens) {
      if (targetBar.formattedInputTokens || targetBar.formattedOutputTokens) {
        valPart = ` ${targetBar.formattedTotalTokens} tokens (${targetBar.formattedInputTokens || '0'} input, ${targetBar.formattedOutputTokens || '0'} output).`
      } else {
        valPart = ` ${targetBar.formattedTotalTokens} tokens.`
      }
    }
    if (!valPart && targetBar.hasError) {
      valPart = ' failed.'
    }
    const runPart = groups.length > 1 ? `, ${targetBar.seriesLabel}` : ''
    const errPart =
      targetBar.hasError && valPart !== ' failed.' ? ', failed' : ''
    return `Step ${slot.stepOrder} of ${model.maxStepCount} · ${targetBar.stepName}${runPart}${errPart}.${valPart}`
  })

  const keyboardShortcuts = [
    'ArrowLeft',
    'ArrowRight',
    'Home',
    'End',
    'Enter',
    'Space',
  ]

  function activateSlotFromKeyboard(slot: EvalStepChartSlot) {
    const matchingActive = slot.bars.find(
      b => b.groupKey === activeGroup?.groupKey
    )
    const target = matchingActive ?? slot.bars[0]
    if (target) {
      onSelectStep(target.groupKey, target.stepIndex)
    }
  }

  function handleChartKeyboard(event: KeyboardEvent) {
    const command = orderedCursorCommandForKey(event)
    if (command) {
      event.preventDefault()
      event.stopPropagation()
      keyboardNavigation.move(command)
      return
    }
    if (isChartActivationKey(event.key) && keyboardSlot) {
      event.preventDefault()
      event.stopPropagation()
      activateSlotFromKeyboard(keyboardSlot)
    }
  }

  $effect(() => {
    const slot = keyboardFocused ? keyboardSlot : activeSlot
    const viewport = histogramScroll
    const context = chartContext
    if (!viewport || !slot || !context) return
    if (
      viewport.clientWidth <= 0 ||
      viewport.scrollWidth <= viewport.clientWidth
    ) {
      return
    }
    const xs = histogramBandScale(context)
    const x = xs(slot.key)
    if (x == null) return
    const width = xs.bandwidth()
    const left = context.padding.left + x
    const right = left + width
    if (left < viewport.scrollLeft) {
      viewport.scrollLeft = Math.max(0, left - context.padding.left)
    } else if (right > viewport.scrollLeft + viewport.clientWidth) {
      viewport.scrollLeft = right - viewport.clientWidth + context.padding.right
    }
  })

  function handlePlotClick(
    event: MouseEvent & { currentTarget: HTMLDivElement }
  ) {
    if (!chartContext || model.slots.length === 0) return
    const root = event.currentTarget.querySelector('.lc-root-container')
    if (!root) return
    const rect = root.getBoundingClientRect()
    const pointX = event.clientX - rect.left
    const pointY = event.clientY - rect.top
    const { padding, xRange, yRange } = chartContext
    const xScale = histogramBandScale(chartContext)

    const plotX = pointX - padding.left
    const plotY = pointY - padding.top
    const xMin = Math.min(xRange[0], xRange[1])
    const xMax = Math.max(xRange[0], xRange[1])
    const yMin = Math.min(yRange[0], yRange[1])
    const yMax = Math.max(yRange[0], yRange[1])
    if (plotX < 0 || plotX > plotWidth || plotY < yMin || plotY > yMax) return

    const clampedX = Math.max(xMin, Math.min(xMax - 0.01, plotX))
    const key = scaleInvert(xScale, clampedX)
    if (key == null) return
    const slot = model.slotByKey.get(String(key))
    if (!slot) return
    const bandX = xScale(slot.key)
    if (bandX === undefined) return
    const hitBar = resolveGroupBarAtPointer(
      slot,
      clampedX,
      bandX,
      xScale.bandwidth(),
      groups.length
    )
    if (hitBar) {
      event.stopPropagation()
      onSelectStep(hitBar.groupKey, hitBar.stepIndex)
    } else if (slot.bars.length > 0) {
      const activeFallback =
        activeGroup && slot.stepIndex < activeGroup.steps.length
          ? activeGroup.groupKey
          : null
      const targetGroupKey = activeFallback ?? slot.bars[0]?.groupKey
      if (targetGroupKey) {
        event.stopPropagation()
        onSelectStep(targetGroupKey, slot.stepIndex)
      }
    } else if (activeGroup && slot.stepIndex < activeGroup.steps.length) {
      event.stopPropagation()
      onSelectStep(activeGroup.groupKey, slot.stepIndex)
    }
  }
</script>

<div class="eval-step-chart">
  <div
    class="eval-step-chart__plot chart-keyboard-surface-host"
    style:height="{CHART_HEIGHT_PX}px"
    bind:clientWidth={parentWidth}
  >
    <div
      class="histogram-chart-scroll"
      bind:this={histogramScroll}
      use:chartScrollDiscovery={{
        visit: resetKey ? String(resetKey) : undefined,
        overflows: parentWidth > 0 && chartWidth - parentWidth > 1,
      }}
    >
      <!-- Pointer coordinates stay on the chart-sized hit target; the
           named outer surface owns all equivalent keyboard handling. -->
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        class="histogram-chart-wrapper"
        use:measureChartAxisGutter={left => {
          const next = Math.max(36, left)
          if (next !== yAxisInset) yAxisInset = next
        }}
        style:width="{chartWidth}px"
        style:height="{CHART_HEIGHT_PX}px"
        onclick={handlePlotClick}
      >
        <MetricChartPlot
          class="eval-step-bar-chart"
          height={CHART_HEIGHT_PX}
          width={chartWidth}
          padding={chartPadding}
        >
          <BarChart
            bind:context={chartContext}
            data={model.slots}
            x="key"
            {xScale}
            xRange={chartXRange}
            y="maxValue"
            {yScale}
            yDomain={model.hasPositiveMetric ? undefined : [0, 1]}
            yNice={model.hasPositiveMetric}
            padding={chartPadding}
            bandPadding={0.36}
            tooltipContext
            highlight={false}
            props={chartAxes}
          >
            {#snippet grid()}{''}{/snippet}
            {#snippet rule()}{''}{/snippet}
            {#snippet marks()}
              {#if chartContext}
                {@const xs = histogramBandScale(chartContext)}
                {@const yTop = Math.min(
                  chartContext.yRange[0],
                  chartContext.yRange[1]
                )}
                {@const yBot = Math.max(
                  chartContext.yRange[0],
                  chartContext.yRange[1]
                )}
                {@const groupTotal = Math.max(1, groups.length)}
                {#if activeSlot}
                  {@const pinTrack = slotTrackBounds(
                    activeSlot,
                    xs,
                    groupTotal
                  )}
                  {#if pinTrack}
                    <Rect
                      x={pinTrack.x}
                      y={yTop}
                      width={pinTrack.width}
                      height={Math.abs(yBot - yTop)}
                      class="value-bucket-pin-highlight"
                    />
                  {/if}
                {/if}
                {#if hoveredSlotKey != null && hoveredSlotKey !== activeSlot?.key}
                  {@const hoveredSlot = model.slotByKey.get(
                    String(hoveredSlotKey)
                  )}
                  {@const hoverTrack = hoveredSlot
                    ? slotTrackBounds(hoveredSlot, xs, groupTotal)
                    : null}
                  {#if hoverTrack}
                    <Rect
                      x={hoverTrack.x}
                      y={yTop}
                      width={hoverTrack.width}
                      height={Math.abs(yBot - yTop)}
                      class="histogram-hover-column"
                    />
                  {/if}
                {/if}
                {#if keyboardFocused && keyboardSlot}
                  {@const kbTrack = slotTrackBounds(
                    keyboardSlot,
                    xs,
                    groupTotal
                  )}
                  {#if kbTrack}
                    {@const caretTop = yBot + 2}
                    <g class="chart-keyboard-cursor-band" aria-hidden="true">
                      <line
                        x1={kbTrack.center}
                        x2={kbTrack.center}
                        y1={yTop + 2}
                        y2={yBot}
                        class="chart-keyboard-cursor-guide"
                      />
                      <polygon
                        class="chart-keyboard-cursor-caret"
                        points={`${kbTrack.center - 3.5},${caretTop + 4.5} ${kbTrack.center + 3.5},${caretTop + 4.5} ${kbTrack.center},${caretTop}`}
                      />
                    </g>
                  {/if}
                {/if}
              {/if}
              {#each chartMarks.bars as item (item.key)}
                {@const mutedError =
                  matchedStepIDs !== null &&
                  item.bar.hasError &&
                  !matchedStepIDs.has(item.bar.stepID)}
                <g
                  class="histogram-bar"
                  class:histogram-bar--active={hoveredSlotKey ===
                    item.slot.key ||
                    (keyboardFocused && keyboardSlot?.key === item.slot.key)}
                  class:histogram-bar--pinned={isBarActive(item)}
                  class:histogram-bar--muted-error={mutedError}
                  style:--histogram-bar-color={item.bar.hasError
                    ? 'var(--color-error)'
                    : item.bar.groupColor}
                  data-step-bar={`${item.bar.runID}:${item.bar.stepID}`}
                  data-step-bar-error={item.bar.hasError ? 'true' : undefined}
                  data-step-bar-muted={mutedError ? 'true' : undefined}
                >
                  <rect
                    class="histogram-bar__fill"
                    x={item.x}
                    y={item.y}
                    width={item.width}
                    height={item.height}
                    rx={item.radius}
                  />
                </g>
              {/each}
            {/snippet}

            {#snippet tooltip({ context })}
              {@const rawDatum = context.tooltip.data}
              {@const slot = rawDatum
                ? (model.slotByKey.get(String(rawDatum.key)) ?? null)
                : null}
              {@const summary = slot
                ? buildStepHoverTooltipSummary(model, slot, groups.length > 1)
                : null}
              <Tooltip.Root {context} class="chart-hover-card">
                {#snippet children()}
                  {#if summary}
                    <Tooltip.Header value={summary.header} />
                    <Tooltip.List>
                      {#each summary.items as item (item.key)}
                        <Tooltip.Item
                          value={item.valueText}
                          color={item.color}
                          valueAlign="right"
                        >
                          {#snippet label()}
                            <span class="chart-series-label" title={item.label}>
                              {item.label}
                            </span>
                          {/snippet}
                        </Tooltip.Item>
                      {/each}
                    </Tooltip.List>
                  {/if}
                {/snippet}
              </Tooltip.Root>
            {/snippet}
          </BarChart>
        </MetricChartPlot>
      </div>
    </div>
    <ChartKeyboardSurface
      id={keyboardSurfaceID}
      label={model.metric === 'cost' ? 'Step cost chart' : 'Step tokens chart'}
      roleDescription="interactive step bar chart"
      instructions="Use Left and Right to move between steps. Home and End jump to the first and last step. Enter or Space selects the step."
      readout={keyboardReadout}
      shortcuts={keyboardShortcuts}
      onKeydown={handleChartKeyboard}
      onFocusChange={focused => keyboardNavigation.setFocused(focused)}
    />
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-step-chart {
    @apply flex min-w-0 flex-col gap-1 pt-1;
    padding-inline: var(--pane-inline-inset);
  }

  .eval-step-chart__plot {
    @apply relative min-w-0 w-full overflow-hidden;
  }

  .histogram-chart-scroll {
    @apply h-full w-full overflow-x-auto overflow-y-hidden rounded-lg;
  }

  .histogram-chart-wrapper {
    cursor: pointer;
  }

  .histogram-bar {
    pointer-events: none;
  }

  .histogram-bar--muted-error {
    opacity: 0.45;
  }

  .histogram-bar__fill {
    fill: var(--histogram-bar-color);
    stroke: none;
  }

  .eval-step-chart
    :global(:is(.value-bucket-pin-highlight, .histogram-hover-column)) {
    rx: 4;
    ry: 4;
  }
</style>
