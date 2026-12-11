<script lang="ts">
  import { scaleLinear, scaleSymlog } from 'd3-scale'
  import { curveStepAfter } from 'd3-shape'
  import { ScatterChart, Spline, Tooltip, type ChartState } from 'layerchart'
  import ChartAxisControl, {
    estimateChartAxisControlWidth,
    measureAxisControlWidth,
    type ChartAxisOption,
  } from '@/components/shared/Charts/ChartAxisControl.svelte'
  import MetricChartPlot from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import {
    isChartActivationKey,
    orderedCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createOrderedChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import { formatEvalCost, formatEvalTokens } from './eval-format'
  import {
    EVAL_OVERVIEW_Y_OPTIONS,
    computeParetoLabelLayout,
    computeParetoLinearTicks,
    computeParetoLogTicks,
    computeParetoXDomain,
    defaultParetoXScaleMode,
    formatOverviewAxisTick,
    formatOverviewCostAxisLabel,
    formatOverviewDuration,
    formatOverviewPercent,
    resolveSymlogConstant,
    type EvalOverviewXMetric,
    type EvalOverviewXScaleMode,
    type EvalOverviewYMetric,
    type ParetoPoint,
    type ParetoScatterModel,
  } from './eval-overview'

  type ParetoBrushState = NonNullable<ChartState<ParetoPoint>['brushState']>

  type DotModifiers = {
    readonly shiftKey: boolean
    readonly metaKey: boolean
    readonly ctrlKey: boolean
  }

  type PendingDotPress = DotModifiers & {
    readonly runID: string
  }

  type Props = {
    scatter: ParetoScatterModel
    yMetric: EvalOverviewYMetric
    xMetric: EvalOverviewXMetric
    xScaleMode?: EvalOverviewXScaleMode | null
    compareMode?: boolean
    activeRunID?: string | null
    comparedRunIDs?: readonly string[]
    onChangeYMetric: (next: EvalOverviewYMetric) => void
    onChangeXMetric: (next: EvalOverviewXMetric) => void
    onChangeXScaleMode?: (next: EvalOverviewXScaleMode) => void
    onSelectRun: (runID: string) => void
    onStartCompareRun?: (runID: string) => void
    onToggleCompareRun?: (runID: string) => void
    onAddCompareRuns?: (runIDs: readonly string[]) => void
  }

  const PLOT_HEIGHT = 160
  const DEFAULT_PLOT_WIDTH = 640
  const BASE_PLOT_PADDING = { top: 36, bottom: 28, left: 48 }
  const MIN_BRUSH_DRAG_PX = 4

  let {
    scatter,
    yMetric,
    xMetric,
    xScaleMode = null,
    compareMode = false,
    activeRunID = null,
    comparedRunIDs = [],
    onChangeYMetric,
    onChangeXMetric,
    onChangeXScaleMode,
    onSelectRun,
    onStartCompareRun,
    onToggleCompareRun,
    onAddCompareRuns,
  }: Props = $props()

  let parentWidth = $state(0)
  let xControlWidth = $state(0)
  let plotHostEl = $state<HTMLDivElement | undefined>(undefined)
  let chartContext = $state<ChartState<ParetoPoint> | undefined>(undefined)
  let brushedRunIDs = $state<Set<string>>(new Set())

  let pendingDotPress: PendingDotPress | null = null
  let pointerMovedBeyondTap = false
  let brushGestureStarted = false
  let lastPointerActivated: { runID: string; at: number } | null = null

  let comparedSet = $derived(new Set(comparedRunIDs))
  let plotWidth = $derived(
    parentWidth > 0 ? Math.max(280, parentWidth) : DEFAULT_PLOT_WIDTH
  )
  let xValues = $derived(scatter.points.map(pt => pt.x))
  let effectiveXScaleMode = $derived<EvalOverviewXScaleMode>(
    xScaleMode ?? defaultParetoXScaleMode(xValues)
  )
  let xAxisControlLabel = $derived(
    effectiveXScaleMode === 'log'
      ? `${scatter.xAxisLabel} · log`
      : scatter.xAxisLabel
  )
  let resolvedXControlWidth = $derived(
    xControlWidth > 0
      ? xControlWidth
      : estimateChartAxisControlWidth(xAxisControlLabel, true)
  )
  let plotRightPadding = $derived.by(() => {
    const maxAllowed = Math.max(88, Math.floor(plotWidth * 0.45))
    return Math.min(maxAllowed, Math.max(88, resolvedXControlWidth + 16))
  })
  let plotPadding = $derived({
    ...BASE_PLOT_PADDING,
    right: plotRightPadding,
  })
  let innerWidth = $derived(
    Math.max(80, plotWidth - plotPadding.left - plotPadding.right)
  )
  let innerHeight = $derived(
    Math.max(80, PLOT_HEIGHT - plotPadding.top - plotPadding.bottom)
  )

  let maxPlotX = $derived.by(() => {
    let max = 0
    for (const value of xValues) {
      if (value > max) max = value
    }
    return max
  })

  let yAxisOptions = $derived(scatter.hasRepeats ? EVAL_OVERVIEW_Y_OPTIONS : [])
  let xAxisOptions = $derived<readonly ChartAxisOption<EvalOverviewXMetric>[]>([
    {
      id: 'cost',
      label: formatOverviewCostAxisLabel(scatter.currencyMode),
      disabled: scatter.hasMixedCurrencies,
      hint: scatter.hasMixedCurrencies ? '(mixed currencies)' : undefined,
    },
    {
      id: 'tokens',
      label: 'Tokens',
    },
    {
      id: 'duration',
      label: 'Duration',
    },
  ])

  let xAxisScaleGroup = $derived(
    onChangeXScaleMode
      ? {
          label: 'Scale',
          value: effectiveXScaleMode,
          options: [
            { id: 'log' as const, label: 'Log' },
            { id: 'linear' as const, label: 'Linear' },
          ],
          onChange: onChangeXScaleMode,
        }
      : undefined
  )
  let symlogConstant = $derived(
    resolveSymlogConstant(xValues, xMetric, scatter.durationUnit)
  )
  let activeXScale = $derived(
    effectiveXScaleMode === 'log'
      ? scaleSymlog().constant(symlogConstant)
      : scaleLinear()
  )
  let linearYScale = $derived(scaleLinear())

  let xDomain = $derived.by((): [number, number] =>
    computeParetoXDomain(xValues, effectiveXScaleMode)
  )

  let logXTicks = $derived(
    effectiveXScaleMode === 'log'
      ? computeParetoLogTicks(
          maxPlotX,
          xDomain[1],
          symlogConstant,
          xMetric,
          scatter.currencyMode,
          scatter.durationUnit,
          innerWidth,
          xDomain[0]
        )
      : null
  )

  let visibleXTicks = $derived(
    logXTicks ??
      computeParetoLinearTicks(
        xDomain,
        xMetric,
        scatter.currencyMode,
        scatter.durationUnit,
        innerWidth
      )
  )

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
      ticks: visibleXTicks,
      tickLabelProps: { dy: 13, textAnchor: 'middle' as const },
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
      ticks: [0, 50, 100],
      tickLabelProps: { dx: -8, textAnchor: 'end' as const },
      format: (value: number) => `${value}%`,
    },
    grid: {
      yTicks: [50, 100],
    },
  })

  let keyboardRunIDs = $derived.by(() => {
    const sorted = [...scatter.points].sort((a, b) => a.x - b.x || b.y - a.y)
    return sorted.map(pt => pt.runID)
  })

  const keyboardNavigation = createOrderedChartKeyboardCursor(
    () => keyboardRunIDs,
    () => (compareMode ? (comparedRunIDs[0] ?? null) : (activeRunID ?? null))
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
        : xMetric === 'tokens'
          ? formatEvalTokens(pt.totalTokens)
          : formatOverviewDuration(pt.duration)
    const selectedText = compareMode
      ? comparedSet.has(pt.runID)
        ? ', in comparison'
        : ''
      : activeRunID === pt.runID
        ? ', open run'
        : ''
    const paretoText = pt.isFrontier ? ', Pareto optimal' : ''
    return `${pt.label}${paretoText}${selectedText}: ${score}${xText ? `, ${xText}` : ''}.`
  })

  const keyboardShortcuts = [
    'ArrowLeft',
    'ArrowRight',
    'Home',
    'End',
    'Enter',
    'Space',
  ]

  function activatePointByID(runID: string, modifiers: DotModifiers) {
    if (compareMode) {
      onToggleCompareRun?.(runID)
      return
    }
    if (modifiers.shiftKey || modifiers.metaKey || modifiers.ctrlKey) {
      if (runID !== activeRunID) {
        onStartCompareRun?.(runID)
      }
      return
    }
    onSelectRun(runID)
  }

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
      activatePointByID(keyboardPoint.runID, {
        shiftKey: event.shiftKey,
        metaKey: event.metaKey,
        ctrlKey: event.ctrlKey,
      })
    }
  }

  const DOT_CLICK_MAX_DRAG_PX = 5

  function dotPointer(node: SVGCircleElement, runID: string) {
    let currentRunID = runID
    const onPointerDown = (event: PointerEvent) => {
      handlePointPointerDown(currentRunID, event)
    }
    node.addEventListener('pointerdown', onPointerDown)
    return {
      update(nextRunID: string) {
        currentRunID = nextRunID
      },
      destroy() {
        node.removeEventListener('pointerdown', onPointerDown)
      },
    }
  }

  function clampNumber(value: number, min: number, max: number): number {
    return Math.min(max, Math.max(min, value))
  }

  function plotValueAtClient(
    clientX: number,
    clientY: number
  ): { readonly x: number; readonly y: number } | null {
    const xScale = chartContext?.xScale
    const yScale = chartContext?.yScale
    if (!plotHostEl || !xScale?.invert || !yScale?.invert) return null
    const rect = plotHostEl.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) return null
    const localX = clampNumber(
      clientX - rect.left - plotPadding.left,
      0,
      innerWidth
    )
    const localY = clampNumber(
      clientY - rect.top - plotPadding.top,
      0,
      innerHeight
    )
    const xVal = Number(xScale.invert(localX))
    const yVal = Number(yScale.invert(localY))
    if (!Number.isFinite(xVal) || !Number.isFinite(yVal)) return null
    return { x: xVal, y: yVal }
  }

  function handlePointPointerDown(runID: string, event: PointerEvent) {
    if (event.button !== 0) {
      return
    }
    brushGestureStarted = false
    let edgeBrushActive = false
    const press = {
      runID,
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
    }
    pendingDotPress = press
    const startX = event.clientX
    const startY = event.clientY
    const startPlotValue = plotValueAtClient(startX, startY)
    const pointerId = event.pointerId
    const targetWindow = event.view ?? window

    const cleanup = () => {
      targetWindow.removeEventListener('pointermove', onWindowPointerMove)
      targetWindow.removeEventListener('pointerup', onWindowPointerUp)
      targetWindow.removeEventListener('pointercancel', onWindowPointerCancel)
    }

    const onWindowPointerMove = (moveEvent: PointerEvent) => {
      if (moveEvent.pointerId !== pointerId || brushGestureStarted) {
        return
      }
      const movedPx = Math.hypot(
        moveEvent.clientX - startX,
        moveEvent.clientY - startY
      )
      if (movedPx < MIN_BRUSH_DRAG_PX) {
        return
      }
      const brush = chartContext?.brushState
      const curPlotValue = plotValueAtClient(
        moveEvent.clientX,
        moveEvent.clientY
      )
      if (!brush || !startPlotValue || !curPlotValue) {
        return
      }
      edgeBrushActive = true
      brush.setRange(startPlotValue, curPlotValue)
      handleBrushChange(brush)
    }

    const onWindowPointerUp = (upEvent: PointerEvent) => {
      if (upEvent.pointerId !== pointerId) {
        return
      }
      cleanup()
      if (edgeBrushActive) {
        edgeBrushActive = false
        const brush = chartContext?.brushState
        if (brush) {
          handleBrushEnd(brush)
        }
        return
      }
      const movedPx = Math.hypot(
        upEvent.clientX - startX,
        upEvent.clientY - startY
      )
      if (movedPx >= DOT_CLICK_MAX_DRAG_PX || pointerMovedBeyondTap) {
        return
      }
      if (pendingDotPress?.runID !== press.runID) {
        return
      }
      pendingDotPress = null
      brushedRunIDs = new Set()
      pointerMovedBeyondTap = false
      lastPointerActivated = { runID: press.runID, at: Date.now() }
      activatePointByID(press.runID, press)
    }

    const onWindowPointerCancel = (cancelEvent: PointerEvent) => {
      if (cancelEvent.pointerId !== pointerId) {
        return
      }
      cleanup()
      if (edgeBrushActive) {
        edgeBrushActive = false
        brushedRunIDs = new Set()
        pointerMovedBeyondTap = false
        chartContext?.brushState?.reset()
      }
      if (pendingDotPress?.runID === press.runID) {
        pendingDotPress = null
      }
    }

    targetWindow.addEventListener('pointermove', onWindowPointerMove)
    targetWindow.addEventListener('pointerup', onWindowPointerUp)
    targetWindow.addEventListener('pointercancel', onWindowPointerCancel)
  }

  function handlePointClick(runID: string, event: MouseEvent) {
    event.stopPropagation()
    if (
      lastPointerActivated !== null &&
      (lastPointerActivated.runID === '*' ||
        lastPointerActivated.runID === runID) &&
      Date.now() - lastPointerActivated.at < 250
    ) {
      lastPointerActivated = null
      return
    }
    lastPointerActivated = null
    activatePointByID(runID, {
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
    })
  }

  function isMeaningfulBrushDrag(brush: ParetoBrushState): boolean {
    if (!brush.active) return false
    const { width, height } = brush.range
    return (
      (Number.isFinite(width) && Math.abs(width) >= MIN_BRUSH_DRAG_PX) ||
      (Number.isFinite(height) && Math.abs(height) >= MIN_BRUSH_DRAG_PX)
    )
  }

  function collectBrushedRunIDs(brush: ParetoBrushState): string[] {
    if (!brush.active) return []
    const xScale = chartContext?.xScale
    const yScale = chartContext?.yScale
    if (xScale && yScale) {
      const { x, y, width, height } = brush.range
      const minPxX = Math.min(x, x + width)
      const maxPxX = Math.max(x, x + width)
      const minPxY = Math.min(y, y + height)
      const maxPxY = Math.max(y, y + height)
      if (
        Number.isFinite(minPxX) &&
        Number.isFinite(maxPxX) &&
        Number.isFinite(minPxY) &&
        Number.isFinite(maxPxY)
      ) {
        const matched: string[] = []
        for (const pt of scatter.points) {
          const pxX = Number(xScale(pt.x))
          const pxY = Number(yScale(pt.y))
          if (!Number.isFinite(pxX) || !Number.isFinite(pxY)) continue
          const radius = pt.isFrontier ? 5.5 : 4.5
          const dx = Math.max(minPxX - pxX, 0, pxX - maxPxX)
          const dy = Math.max(minPxY - pxY, 0, pxY - maxPxY)
          if (Math.hypot(dx, dy) <= radius) {
            matched.push(pt.runID)
          }
        }
        return matched
      }
    }

    const matched: string[] = []
    for (const pt of scatter.points) {
      if (brush.contains({ x: pt.x, y: pt.y })) {
        matched.push(pt.runID)
      }
    }
    return matched
  }

  function handleBrushStart() {
    brushGestureStarted = true
    pointerMovedBeyondTap = false
    brushedRunIDs = new Set()
  }

  function handleBrushChange(brush: ParetoBrushState) {
    if (isMeaningfulBrushDrag(brush)) {
      pointerMovedBeyondTap = true
      brushedRunIDs = new Set(collectBrushedRunIDs(brush))
      return
    }
    if (brushedRunIDs.size > 0) {
      brushedRunIDs = new Set()
    }
  }

  function handleBrushEnd(brush: ParetoBrushState) {
    const tapPress = pendingDotPress
    pendingDotPress = null
    const wasDragGesture = pointerMovedBeyondTap
    brushGestureStarted = false

    if (isMeaningfulBrushDrag(brush)) {
      const matched = collectBrushedRunIDs(brush)
      brushedRunIDs = new Set()
      pointerMovedBeyondTap = false
      lastPointerActivated = { runID: '*', at: Date.now() }
      brush.reset()
      if (matched.length > 0) {
        onAddCompareRuns?.(matched)
      }
      return
    }

    brushedRunIDs = new Set()
    pointerMovedBeyondTap = false
    if (brush.active) {
      brush.reset()
    }
    if (tapPress && !wasDragGesture) {
      lastPointerActivated = { runID: tapPress.runID, at: Date.now() }
      activatePointByID(tapPress.runID, tapPress)
    }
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
    <div
      class="eval-pareto-chart__y-control"
      style:top="{plotPadding.top - 24 - 8}px"
      style:left="{scatter.hasRepeats
        ? Math.max(0, plotPadding.left - 8)
        : plotPadding.left}px"
    >
      <ChartAxisControl
        label={scatter.yAxisLabel}
        value={yMetric}
        options={yAxisOptions}
        anchor="inward"
        menuMinWidth="12rem"
        onChange={onChangeYMetric}
      />
    </div>

    {#if omittedSummaryText}
      <div class="eval-pareto-chart__status text-xs text-subtle">
        <span>{omittedSummaryText}</span>
      </div>
    {/if}

    {#if scatter.points.length === 0}
      <div class="eval-pareto-chart__empty">
        {#if scatter.hasMixedCurrencies && xMetric === 'cost'}
          <p class="text-sm text-subtle">
            Runs use mixed cost currencies. Switch the X axis to Duration to
            compare timing across currencies.
          </p>
        {:else}
          <p class="text-sm text-subtle">
            No graded runs have {xMetric === 'cost'
              ? 'cost'
              : xMetric === 'tokens'
                ? 'token'
                : 'duration'} metrics to plot yet.
          </p>
        {/if}
      </div>
    {:else}
      <div class="eval-pareto-chart__host chart-keyboard-surface-host">
        <div
          bind:this={plotHostEl}
          class="eval-pareto-chart__plot-host"
          style:height="{PLOT_HEIGHT}px"
          style:width="{plotWidth}px"
        >
          <MetricChartPlot
            class="eval-pareto-plot"
            height={PLOT_HEIGHT}
            width={plotWidth}
            padding={plotPadding}
          >
            <ScatterChart
              bind:context={chartContext}
              width={plotWidth}
              height={PLOT_HEIGHT}
              data={[...scatter.points]}
              x="x"
              y="y"
              xScale={activeXScale}
              yScale={linearYScale}
              {xDomain}
              yDomain={[0, 100]}
              padding={plotPadding}
              tooltipContext
              highlight={false}
              brush={{
                axis: 'both',
                zoomOnBrush: false,
                classes: { range: 'eval-pareto-brush-range' },
                onBrushStart: () => handleBrushStart(),
                onChange: ({ brush }) => handleBrushChange(brush),
                onBrushEnd: ({ brush }) => handleBrushEnd(brush),
              }}
              grid={{
                x: false,
                y: { strokeWidth: 1, class: 'eval-chart-grid-line' },
              }}
              rule={false}
              props={chartAxes}
            >
              {#snippet marks()}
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
              {/snippet}

              {#snippet points({ context })}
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

                <g class="eval-pareto-dots">
                  {#each positioned as item (item.runID)}
                    {@const isHighlighted = compareMode
                      ? comparedSet.has(item.runID)
                      : activeRunID === item.runID}
                    {@const isBrushed = brushedRunIDs.has(item.runID)}
                    {@const isActive =
                      hoveredRunID === item.runID ||
                      (keyboardFocused && keyboardPoint?.runID === item.runID)}
                    {@const radius = item.point.isFrontier ? 5.5 : 4.5}
                    {#if isBrushed}
                      <circle
                        cx={item.xPx}
                        cy={item.yPx}
                        r={radius + 4}
                        fill="none"
                        stroke="var(--color-primary)"
                        stroke-width="2"
                        stroke-opacity="0.95"
                        class="eval-pareto-dot__ring"
                      />
                    {:else if isHighlighted}
                      <circle
                        cx={item.xPx}
                        cy={item.yPx}
                        r={radius + 3.5}
                        fill="none"
                        stroke={item.point.color}
                        stroke-width="1.5"
                        stroke-opacity="0.88"
                        class="eval-pareto-dot__ring"
                      />
                    {:else if isActive}
                      <circle
                        cx={item.xPx}
                        cy={item.yPx}
                        r={radius + 3.5}
                        fill="none"
                        stroke={item.point.color}
                        stroke-width="1.25"
                        stroke-opacity="0.45"
                        class="eval-pareto-dot__ring"
                      />
                    {/if}
                    <circle
                      cx={item.xPx}
                      cy={item.yPx}
                      r={isActive || isBrushed ? radius + 1 : radius}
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
                      stroke="none"
                      class="eval-pareto-dot__hit"
                      data-scatter-run-id={item.runID}
                      data-active={isHighlighted ? 'true' : undefined}
                      data-brushed={isBrushed ? 'true' : undefined}
                      data-pareto={item.isFrontier ? 'true' : undefined}
                      use:dotPointer={item.runID}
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
                        {#if scatter.hasRepeats}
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
                        {:else}
                          <Tooltip.Item
                            label="Pass rate"
                            value={formatOverviewPercent(pt.yRatio)}
                            color={pt.color}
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
                        {#if pt.totalTokens !== null}
                          <Tooltip.Item
                            label="Tokens"
                            value={formatEvalTokens(pt.totalTokens)}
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
          instructions="Use Left and Right arrows to step across runs. Press Enter or Space to open a run, or Shift plus Enter to compare it with the open run."
          readout={keyboardReadout}
          shortcuts={keyboardShortcuts}
          onKeydown={handleChartKeydown}
          onFocusChange={keyboardNavigation.setFocused}
        />
      </div>
    {/if}

    <div
      class="eval-pareto-chart__x-control"
      use:measureAxisControlWidth={width => {
        xControlWidth = width
      }}
      style:top="{PLOT_HEIGHT - plotPadding.bottom}px"
      style:left="{plotWidth - plotPadding.right + 8}px"
    >
      <ChartAxisControl
        label={xAxisControlLabel}
        value={xMetric}
        options={xAxisOptions}
        secondaryGroup={xAxisScaleGroup}
        anchor="below-end"
        menuMinWidth="12rem"
        onChange={onChangeXMetric}
      />
    </div>
  </div>
</section>

<style lang="postcss">
  @reference "../../app.css";

  .eval-pareto-chart {
    @apply relative w-full px-1 pt-0.5 pb-0.5;
  }

  .eval-pareto-chart__canvas {
    @apply relative w-full rounded-xl bg-base-100;
  }

  .eval-pareto-chart__y-control {
    @apply absolute z-[2];
  }

  .eval-pareto-chart__status {
    @apply pointer-events-none absolute z-[2] max-w-[45%] truncate;
    top: 4px;
    right: 8px;
  }

  .eval-pareto-chart__x-control {
    @apply absolute z-[2];
    transform: translateY(-50%);
  }

  .eval-pareto-chart__host {
    @apply relative w-full;
  }

  .eval-pareto-chart__plot-host {
    @apply relative w-full;
  }

  .eval-pareto-chart__empty {
    @apply flex items-center justify-center px-6 py-6 text-center;
    min-height: 160px;
  }

  .eval-pareto-chart__plot-host :global(.lc-grid-y-rule),
  .eval-pareto-chart__plot-host :global(.eval-chart-grid-line) {
    stroke-width: 1;
    stroke: color-mix(in srgb, var(--color-muted) 40%, transparent);
    --stroke-color: color-mix(in srgb, var(--color-muted) 40%, transparent);
  }

  :global(.eval-pareto-brush-range) {
    background: color-mix(in oklch, var(--color-primary) 12%, transparent);
    border: 1px solid color-mix(in oklch, var(--color-primary) 72%, transparent);
  }

  .eval-pareto-chart__plot-host :global(.lc-brush-context) {
    cursor: crosshair;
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

  .eval-pareto-dot__ring {
    pointer-events: none;
  }

  .eval-pareto-dot__hit {
    cursor: pointer;
    stroke: none;
    stroke-width: 0;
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
