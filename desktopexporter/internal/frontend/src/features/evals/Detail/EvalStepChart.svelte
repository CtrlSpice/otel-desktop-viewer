<script lang="ts">
  import { scaleLinear } from 'd3-scale'
  import {
    ChartClipPath,
    LineChart,
    Tooltip,
    type ChartState,
  } from 'layerchart'
  import ChartAxisControl, {
    estimateChartAxisControlWidth,
    measureAxisControlWidth,
    type ChartAxisOption,
  } from '@/components/shared/Charts/ChartAxisControl.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import MetricChartPlot, {
    axisValue,
  } from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import { measureChartAxisGutter } from '@/features/metrics/Charts/chart-axis-gutter'
  import {
    isChartActivationKey,
    orderedCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createOrderedChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import { formatEvalCost } from '../eval-format'
  import {
    EVAL_STEP_CHART_METRICS,
    buildEvalStepAreaPathData,
    buildEvalStepLinePathData,
    buildEvalStepLineSeries,
    buildStepHoverTooltipSummary,
    collectVisibleStepHighlightDots,
    computeNumericStepTicks,
    computeStepChartFullDomain,
    computeStepChartYDomainMax,
    formatStepAxisTokens,
    formatStepChartYAxisControlLabel,
    formatStepChartYAxisOptionLabel,
    resolveClosestGroupBarAtY,
    resolveErrorDotY,
    type EvalStepChartBar,
    type EvalStepChartGroupInput,
    type EvalStepChartMetric,
    type EvalStepChartModel,
    type EvalStepChartSlot,
  } from './eval-step-chart'

  type Props = {
    model: EvalStepChartModel
    groups: readonly EvalStepChartGroupInput[]
    activeGroupKey: string | null
    activeStepIndex: number | null
    matchedStepIDs?: ReadonlySet<string> | null
    onChangeMetric?: (next: EvalStepChartMetric) => void
    onSelectStep: (groupKey: string, stepIndex: number) => void
  }

  const CHART_HEIGHT_PX = 172
  const DEFAULT_PLOT_WIDTH_PX = 360
  const FALLBACK_PADDING = { top: 36, bottom: 36, left: 42 }

  let {
    model,
    groups,
    activeGroupKey,
    activeStepIndex,
    matchedStepIDs = null,
    onChangeMetric,
    onSelectStep,
  }: Props = $props()

  const linearXScale = scaleLinear()

  const componentUID = $props.id()
  const safePrefix = componentUID.replace(/[^a-zA-Z0-9_-]/g, '')
  const keyboardSurfaceID = `eval-step-chart-keyboard-${safePrefix}`

  let parentWidth = $state(0)
  let xControlWidth = $state(0)
  let plotHostEl = $state<HTMLDivElement | null>(null)
  let chartContext = $state<ChartState<EvalStepChartSlot> | undefined>(
    undefined
  )
  let yAxisInset = $state<number>(FALLBACK_PADDING.left)

  let chartWidth = $derived(
    parentWidth > 0 ? Math.max(220, parentWidth) : DEFAULT_PLOT_WIDTH_PX
  )
  let resolvedXControlWidth = $derived(
    xControlWidth > 0
      ? xControlWidth
      : estimateChartAxisControlWidth('Step', false)
  )
  let plotRightPadding = $derived.by(() => {
    const maxAllowed = Math.max(44, Math.floor(chartWidth * 0.4))
    return Math.min(maxAllowed, Math.max(44, resolvedXControlWidth + 16))
  })
  let chartPadding = $derived({
    top: FALLBACK_PADDING.top,
    right: plotRightPadding,
    bottom: FALLBACK_PADDING.bottom,
    left: Math.max(40, yAxisInset),
  })
  let plotInnerWidth = $derived(
    Math.max(80, chartWidth - chartPadding.left - chartPadding.right)
  )
  let plotInnerHeight = $derived(
    Math.max(40, CHART_HEIGHT_PX - chartPadding.top - chartPadding.bottom)
  )

  let isMultiGroup = $derived(groups.length > 1)
  let chartData = $derived([...model.slots])
  let lineSeries = $derived(buildEvalStepLineSeries(model, groups))
  let soloGroupKeys = $derived.by(() => {
    const keys = new Set<string>()
    for (const series of lineSeries) {
      if (series.points.length === 1) {
        keys.add(series.groupKey)
      }
    }
    return keys
  })

  let fullXDomain = $derived(computeStepChartFullDomain(model.maxStepCount))

  let maxDataValue = $derived.by(() => {
    let best = 0
    for (const slot of model.slots) {
      if (slot.maxValue > best) best = slot.maxValue
    }
    return best
  })

  let yDomainMax = $derived(
    computeStepChartYDomainMax(maxDataValue, model.metric)
  )

  let yTicks = $derived.by(() => {
    const raw = scaleLinear().domain([0, yDomainMax]).ticks(3)
    const positive = raw.filter(v => v > 0)
    return positive.length > 0 ? positive : [yDomainMax]
  })

  function formatYTick(value: number): string {
    if (value <= 0) return ''
    if (model.metric === 'cost') {
      const currency =
        model.currencyMode.kind === 'single'
          ? model.currencyMode.currency
          : null
      return formatEvalCost(value, currency, model.currencyMode)
    }
    return formatStepAxisTokens(value)
  }

  let visibleXTicks = $derived(
    computeNumericStepTicks(
      fullXDomain[0],
      fullXDomain[1],
      model.maxStepCount,
      plotInnerWidth
    )
  )

  let yAxisControlLabel = $derived(formatStepChartYAxisControlLabel(model))

  let yAxisOptions = $derived<readonly ChartAxisOption<EvalStepChartMetric>[]>(
    model.showMetricToggle && onChangeMetric
      ? EVAL_STEP_CHART_METRICS.map(metric => ({
          id: metric,
          label: formatStepChartYAxisOptionLabel(metric, model.currencyMode),
        }))
      : []
  )
  let yAxisInteractive = $derived(
    yAxisOptions.length > 1 && onChangeMetric !== undefined
  )
  let yControlLeft = $derived(
    yAxisInteractive ? Math.max(0, chartPadding.left - 8) : chartPadding.left
  )

  let positiveGridYTicks = $derived(yTicks.filter(value => value > 0))

  let slotKeys = $derived(model.slots.map(slot => slot.key))

  const keyboardNavigation = createOrderedChartKeyboardCursor(
    () => slotKeys,
    () =>
      activeStepIndex !== null
        ? (model.slots[activeStepIndex]?.key ?? null)
        : (model.slots[0]?.key ?? null)
  )
  let activeKeyboardCursor = $derived(keyboardNavigation.current)
  let keyboardFocused = $derived(keyboardNavigation.focused)

  let keyboardSlot = $derived.by((): EvalStepChartSlot | null => {
    const cursor = activeKeyboardCursor
    if (!cursor) return null
    return model.slotByKey.get(String(cursor.key)) ?? null
  })

  let activeSlot = $derived(
    activeStepIndex !== null ? (model.slots[activeStepIndex] ?? null) : null
  )

  function resolveSlotFromTooltipData(
    slot: EvalStepChartSlot | null | undefined
  ): EvalStepChartSlot | null {
    return slot ? (model.slotByKey.get(slot.key) ?? null) : null
  }

  function formatReadoutForSlot(slot: EvalStepChartSlot | null): string {
    if (!slot) return ''
    const targetBar =
      slot.bars.find(b => b.groupKey === activeGroupKey) ?? slot.bars[0] ?? null
    if (!targetBar) {
      return `Step ${slot.stepOrder} of ${model.maxStepCount}.`
    }
    const runPart = isMultiGroup ? ` · ${targetBar.seriesLabel}` : ''
    const errPart = targetBar.hasError ? ' · failed' : ''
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
    return `Step ${slot.stepOrder} of ${model.maxStepCount} · ${targetBar.stepName}${runPart}${errPart}.${valPart}`
  }

  let keyboardReadout = $derived(formatReadoutForSlot(keyboardSlot))

  const keyboardShortcuts = [
    'ArrowLeft',
    'ArrowRight',
    'Home',
    'End',
    'Enter',
    'Space',
  ]

  function isBarActive(bar: EvalStepChartBar): boolean {
    if (activeStepIndex === null) return false
    if (bar.stepIndex !== activeStepIndex) return false
    return isMultiGroup ? bar.groupKey === activeGroupKey : true
  }

  function isMutedErrorBar(bar: EvalStepChartBar): boolean {
    if (!bar.hasError || matchedStepIDs === null) return false
    return !matchedStepIDs.has(bar.stepID)
  }

  function activateSlotBar(
    slot: EvalStepChartSlot,
    preferredBar: EvalStepChartBar | null
  ) {
    const target =
      preferredBar ??
      slot.bars.find(b => b.groupKey === activeGroupKey) ??
      slot.bars[0] ??
      null
    if (target) {
      onSelectStep(target.groupKey, slot.stepIndex)
      return
    }
    const fallbackGroupKey = activeGroupKey ?? groups[0]?.groupKey ?? null
    if (fallbackGroupKey) {
      onSelectStep(fallbackGroupKey, slot.stepIndex)
    }
  }

  function handleChartKeydown(event: KeyboardEvent) {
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
      activateSlotBar(keyboardSlot, null)
    }
  }

  function handlePlotClick(event: MouseEvent) {
    if (!chartContext) return
    const targetEl = event.target instanceof Element ? event.target : null
    if (
      targetEl?.closest(
        '.eval-step-chart__y-control, .eval-step-chart__x-control'
      )
    )
      return
    const rootEl =
      plotHostEl?.querySelector<HTMLElement>('.lc-root-container') ?? plotHostEl
    if (!rootEl) return
    const rect = rootEl.getBoundingClientRect()
    const pointerPlotX = event.clientX - rect.left - chartPadding.left
    if (pointerPlotX < -4 || pointerPlotX > plotInnerWidth + 4) return
    const clampedPlotX = Math.max(0, Math.min(plotInnerWidth, pointerPlotX))
    const rawInverted = chartContext.xScale.invert?.(clampedPlotX)
    if (rawInverted === undefined) return
    const inverted = Number(rawInverted)
    if (!Number.isFinite(inverted)) return
    const stepOrder = Math.max(
      1,
      Math.min(model.maxStepCount, Math.round(inverted))
    )
    const slot = model.slots[stepOrder - 1]
    if (!slot) return
    const rawBaselineY = chartContext.yScale(0)
    const baselineY =
      rawBaselineY !== undefined && Number.isFinite(rawBaselineY)
        ? Number(rawBaselineY)
        : plotInnerHeight
    const rawPlotY = event.clientY - rect.top - chartPadding.top
    const clampedPlotY = Math.max(0, Math.min(plotInnerHeight, rawPlotY))
    const hitBar = resolveClosestGroupBarAtY(
      slot,
      clampedPlotY,
      chartContext.yScale,
      baselineY,
      activeGroupKey
    )
    activateSlotBar(slot, hitBar)
  }

  function handleAxisGutter(nextLeft: number) {
    const clamped = Math.max(FALLBACK_PADDING.left, nextLeft)
    if (clamped !== yAxisInset) {
      yAxisInset = clamped
    }
  }

  let chartAxesProps = $derived({
    xAxis: {
      rule: false as const,
      tickLength: 0,
      ticks: visibleXTicks,
      tickLabelProps: { dy: 13, textAnchor: 'middle' as const },
      format: (num: number) =>
        Number.isInteger(num) && num >= 1 ? String(num) : '',
    },
    yAxis: {
      ...axisValue(''),
      label: '',
      rule: false as const,
      tickLength: 0,
      ticks: yTicks,
      format: (value: number) => formatYTick(value),
    },
    grid: {
      yTicks: positiveGridYTicks,
    },
  })
</script>

<div class="eval-step-chart" bind:clientWidth={parentWidth}>
  <div
    class="eval-step-chart__y-control"
    style:top="{chartPadding.top - 24 - 8}px"
    style:left="{yControlLeft}px"
  >
    <ChartAxisControl
      label={yAxisControlLabel}
      value={model.metric}
      options={yAxisOptions}
      anchor="inward"
      menuMinWidth="8.5rem"
      onChange={onChangeMetric}
    />
  </div>

  <!-- svelte-ignore a11y_click_events_have_key_events -->
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    bind:this={plotHostEl}
    class="eval-step-chart__plot chart-keyboard-surface-host"
    style:height="{CHART_HEIGHT_PX}px"
    style:width="{chartWidth}px"
    use:measureChartAxisGutter={handleAxisGutter}
    onclick={handlePlotClick}
  >
    <MetricChartPlot
      class="eval-step-plot"
      height={CHART_HEIGHT_PX}
      width={chartWidth}
      padding={chartPadding}
    >
      <LineChart
        bind:context={chartContext}
        width={chartWidth}
        height={CHART_HEIGHT_PX}
        data={chartData}
        x="stepOrder"
        y="maxValue"
        xScale={linearXScale}
        xDomain={fullXDomain}
        yDomain={[0, yDomainMax]}
        padding={chartPadding}
        tooltipContext={{ mode: 'bisect-x' }}
        highlight={false}
        grid={{
          x: false,
          y: { strokeWidth: 1, class: 'eval-chart-grid-line' },
        }}
        rule={false}
        props={chartAxesProps}
      >
        {#snippet marks({ context })}
          {@const hoveredSlot = resolveSlotFromTooltipData(
            context.tooltip?.data
          )}
          {@const hoveredSummary = hoveredSlot
            ? buildStepHoverTooltipSummary(model, hoveredSlot, isMultiGroup)
            : null}
          {@const showHoverTrack =
            hoveredSlot !== null &&
            hoveredSummary !== null &&
            hoveredSummary.items.length > 0}
          {@const rawBaselineY = context.yScale(0)}
          {@const baselineY =
            rawBaselineY !== undefined && Number.isFinite(rawBaselineY)
              ? Number(rawBaselineY)
              : Math.max(0, context.height)}
          {@const activeCenterPx = activeSlot
            ? context.xScale(activeSlot.stepOrder)
            : null}
          {@const hoverCenterPx =
            showHoverTrack && hoveredSlot
              ? context.xScale(hoveredSlot.stepOrder)
              : null}
          {@const keyboardCenterPx =
            keyboardFocused && keyboardSlot
              ? context.xScale(keyboardSlot.stepOrder)
              : null}
          {@const highlightDots = collectVisibleStepHighlightDots(
            [
              activeSlot,
              showHoverTrack ? hoveredSlot : null,
              keyboardFocused ? keyboardSlot : null,
            ],
            soloGroupKeys
          )}

          <ChartClipPath>
            {#if hoverCenterPx !== null && Number.isFinite(hoverCenterPx) && hoveredSlot?.key !== activeSlot?.key}
              <line
                class="eval-step-rule eval-step-rule--hover"
                x1={hoverCenterPx}
                y1={0}
                x2={hoverCenterPx}
                y2={Math.max(0, context.height)}
              />
            {/if}

            {#if activeCenterPx !== null && Number.isFinite(activeCenterPx)}
              <line
                class="eval-step-rule eval-step-rule--pin"
                x1={activeCenterPx}
                y1={0}
                x2={activeCenterPx}
                y2={Math.max(0, context.height)}
              />
            {/if}

            {#if groups.length === 1 && lineSeries.length === 1}
              {@const soleSeries = lineSeries[0]!}
              {@const areaD = buildEvalStepAreaPathData(
                soleSeries.points,
                context.xScale,
                context.yScale,
                baselineY
              )}
              {#if areaD}
                <g class="eval-step-areas" aria-hidden="true">
                  <path
                    class="eval-step-area"
                    d={areaD}
                    fill={soleSeries.color}
                    fill-opacity="0.08"
                    stroke="none"
                  />
                </g>
              {/if}
            {/if}

            <g class="eval-step-lines">
              {#each lineSeries as series (series.groupKey)}
                {@const lineD = buildEvalStepLinePathData(
                  series.points,
                  context.xScale,
                  context.yScale
                )}
                {#if lineD}
                  <path
                    class="eval-step-line"
                    class:eval-step-line--emphasized={!isMultiGroup ||
                      activeGroupKey === series.groupKey}
                    d={lineD}
                    fill="none"
                    stroke={series.color}
                    data-step-series={series.groupKey}
                    style:--step-series-color={series.color}
                  />
                {/if}
              {/each}
            </g>

            <g class="eval-step-dots">
              {#each lineSeries as series (series.groupKey)}
                {#if series.points.length === 1 && !series.points[0]!.bar.hasError}
                  {@const pt = series.points[0]!}
                  {@const px = context.xScale(pt.stepOrder)}
                  {@const py = context.yScale(pt.value)}
                  {#if px !== undefined && py !== undefined && Number.isFinite(px) && Number.isFinite(py)}
                    <circle
                      class="eval-step-dot eval-step-dot--solo"
                      class:eval-step-dot--active={hoveredSlot?.key ===
                        String(pt.stepOrder)}
                      class:eval-step-dot--pinned={isBarActive(pt.bar)}
                      cx={px}
                      cy={py}
                      r={isBarActive(pt.bar) ? 4.5 : 3.5}
                      data-step-bar={`${pt.bar.runID}:${pt.bar.stepID}`}
                      style:--step-dot-color={series.color}
                    />
                  {/if}
                {/if}
              {/each}

              {#each highlightDots as dot (dot.key)}
                {@const px = context.xScale(dot.bar.stepOrder)}
                {@const py =
                  dot.bar.value !== null
                    ? context.yScale(dot.bar.value)
                    : undefined}
                {#if px !== undefined && py !== undefined && Number.isFinite(px) && Number.isFinite(py)}
                  <circle
                    class="eval-step-dot"
                    class:eval-step-dot--active={hoveredSlot?.key ===
                      dot.slotKey}
                    class:eval-step-dot--pinned={isBarActive(dot.bar)}
                    cx={px}
                    cy={py}
                    r={isBarActive(dot.bar) ? 4.5 : 3.5}
                    data-step-bar={`${dot.bar.runID}:${dot.bar.stepID}`}
                    style:--step-dot-color={dot.bar.groupColor}
                  />
                {/if}
              {/each}

              {#each model.slots as slot (slot.key)}
                {@const px = context.xScale(slot.stepOrder)}
                {#if px !== undefined && Number.isFinite(px)}
                  {#each slot.bars as bar (`${bar.groupKey}:${bar.stepID}`)}
                    {#if bar.hasError}
                      {@const errY = resolveErrorDotY(
                        bar,
                        context.yScale,
                        baselineY
                      )}
                      {@const mutedError = isMutedErrorBar(bar)}
                      {#if errY !== null}
                        <circle
                          class="eval-step-error-dot"
                          class:eval-step-dot--active={hoveredSlot?.key ===
                            slot.key}
                          class:eval-step-dot--pinned={isBarActive(bar)}
                          class:eval-step-dot--muted-error={mutedError}
                          cx={px}
                          cy={errY}
                          r={isBarActive(bar) ? 4.5 : 4}
                          data-step-bar={`${bar.runID}:${bar.stepID}`}
                          data-step-bar-error="true"
                          data-step-bar-muted={mutedError ? 'true' : undefined}
                          style:--step-dot-color="var(--color-error)"
                        />
                      {/if}
                    {/if}
                  {/each}
                {/if}
              {/each}
            </g>

            {#if keyboardCenterPx !== null && Number.isFinite(keyboardCenterPx)}
              <g class="chart-keyboard-cursor-band" aria-hidden="true">
                <line
                  class="chart-keyboard-cursor-guide"
                  x1={keyboardCenterPx}
                  y1={0}
                  x2={keyboardCenterPx}
                  y2={Math.max(0, context.height)}
                />
              </g>
            {/if}
          </ChartClipPath>
        {/snippet}

        {#snippet tooltip({ context })}
          {@const hovered = resolveSlotFromTooltipData(context.tooltip?.data)}
          {@const summary = hovered
            ? buildStepHoverTooltipSummary(model, hovered, isMultiGroup)
            : null}
          {#if hovered && summary && summary.items.length > 0}
            <Tooltip.Root {context} class="chart-hover-card">
              {#snippet children()}
                <Tooltip.Header value={summary.header} />
                <Tooltip.List>
                  {#each summary.items as item (item.key)}
                    <Tooltip.Item
                      label={item.label}
                      value={item.valueText}
                      color={item.color}
                      valueAlign="right"
                    />
                  {/each}
                </Tooltip.List>
              {/snippet}
            </Tooltip.Root>
          {/if}
        {/snippet}
      </LineChart>
    </MetricChartPlot>

    <div
      class="eval-step-chart__x-control"
      use:measureAxisControlWidth={width => {
        xControlWidth = width
      }}
      style:top="{CHART_HEIGHT_PX - chartPadding.bottom}px"
      style:left="{chartWidth - chartPadding.right + 8}px"
      aria-hidden="true"
    >
      <ChartAxisControl label="Step" />
    </div>

    <ChartKeyboardSurface
      id={keyboardSurfaceID}
      label={`Step ${model.metric} chart`}
      instructions="Use Left and Right arrows to step across steps, and press Enter or Space to open the selected step."
      readout={keyboardReadout}
      shortcuts={keyboardShortcuts}
      onKeydown={handleChartKeydown}
      onFocusChange={keyboardNavigation.setFocused}
    />
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-step-chart {
    @apply relative w-full min-w-0 pt-0.5;
  }

  .eval-step-chart__y-control {
    @apply absolute z-[2];
  }

  .eval-step-chart__plot {
    @apply relative w-full min-w-0;
    cursor: pointer;
  }

  .eval-step-chart__plot :global(.lc-grid-y-rule),
  .eval-step-chart__plot :global(.eval-chart-grid-line) {
    stroke-width: 1;
    stroke: color-mix(in srgb, var(--color-muted) 40%, transparent);
    --stroke-color: color-mix(in srgb, var(--color-muted) 40%, transparent);
  }

  .eval-step-chart__x-control {
    @apply pointer-events-none absolute z-[2];
    transform: translateY(-50%);
  }

  .eval-step-rule {
    pointer-events: none;
  }

  .eval-step-rule--pin {
    stroke: color-mix(in oklab, var(--color-base-content) 22%, transparent);
    stroke-width: 1;
  }

  .eval-step-rule--hover {
    stroke: color-mix(in oklab, var(--color-base-content) 14%, transparent);
    stroke-width: 1;
    stroke-dasharray: 2 2;
  }

  .eval-step-area {
    pointer-events: none;
  }

  .eval-step-line {
    fill: none;
    stroke-width: 2;
    stroke-linecap: round;
    stroke-linejoin: round;
    stroke-opacity: 0.72;
    pointer-events: none;
    transition: stroke-opacity 120ms ease;
  }

  .eval-step-line--emphasized {
    stroke-opacity: 1;
  }

  .eval-step-dot {
    fill: var(--color-base-100);
    stroke: var(--step-dot-color);
    stroke-width: 2;
    pointer-events: none;
  }

  .eval-step-dot--pinned,
  .eval-step-dot--solo {
    fill: var(--step-dot-color);
    stroke: var(--color-base-100);
    stroke-width: 1.5;
  }

  .eval-step-error-dot {
    fill: var(--color-error);
    stroke: var(--color-base-100);
    stroke-width: 1.5;
    pointer-events: none;
    transition: opacity 120ms ease;
  }

  .eval-step-dot--muted-error {
    opacity: 0.45;
  }

  .eval-step-chart__plot:has(> :global(.chart-keyboard-surface:focus))
    .eval-step-lines {
    opacity: 0.94;
  }
</style>
