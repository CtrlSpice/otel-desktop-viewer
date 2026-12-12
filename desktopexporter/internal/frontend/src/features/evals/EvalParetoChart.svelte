<script lang="ts">
  import { onDestroy, type Snippet } from 'svelte'
  import { scaleLinear, scaleSymlog } from 'd3-scale'
  import { curveStepAfter } from 'd3-shape'
  import { ScatterChart, Spline, Tooltip, type ChartState } from 'layerchart'
  import ChartAxisControl, {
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
    hoveredRunID?: string | null
    legend?: Snippet
    onChangeYMetric: (next: EvalOverviewYMetric) => void
    onChangeXMetric: (next: EvalOverviewXMetric) => void
    onChangeXScaleMode?: (next: EvalOverviewXScaleMode) => void
    onSelectRun: (runID: string) => void
    onStartCompareRun?: (runID: string) => void
    onToggleCompareRun?: (runID: string) => void
    onAddCompareRuns?: (runIDs: readonly string[]) => void
    onHoverRunChange?: (runID: string | null) => void
  }

  const PLOT_HEIGHT = 190
  const DEFAULT_PLOT_WIDTH = 640
  const PLOT_PADDING = { top: 30, bottom: 24, left: 48, right: 12 }
  const PLOT_LEFT_INSET_PX = 10
  const HOVER_SNAP_RADIUS_PX = 26
  const MIN_BRUSH_DRAG_PX = 4
  const Y_DOMAIN: [number, number] = [0, 100]
  const GRID_Y_TICKS = [50, 100] as const
  const Y_SCALE = scaleLinear()
  const LINEAR_X_SCALE = scaleLinear()
  const TOOLTIP_CONTEXT_CONFIG = { mode: 'manual' as const }
  const BRUSH_CLASSES = { range: 'eval-pareto-brush-range' }

  let {
    scatter,
    yMetric,
    xMetric,
    xScaleMode = null,
    compareMode = false,
    activeRunID = null,
    comparedRunIDs = [],
    hoveredRunID: externalHoveredRunID = null,
    legend,
    onChangeYMetric,
    onChangeXMetric,
    onChangeXScaleMode,
    onSelectRun,
    onStartCompareRun,
    onToggleCompareRun,
    onAddCompareRuns,
    onHoverRunChange,
  }: Props = $props()

  let parentWidth = $state(0)
  let plotHostEl = $state<HTMLDivElement | undefined>(undefined)
  let chartContext = $state<ChartState<ParetoPoint> | undefined>(undefined)
  let brushedRunIDs = $state<Set<string>>(new Set())
  let localHoveredRunID = $state<string | null>(null)
  let isBrushing = $state(false)

  let pendingDotPress: PendingDotPress | null = null
  let pointerMovedBeyondTap = false
  let brushGestureStarted = false
  let lastPointerActivated: { runID: string; at: number } | null = null

  let comparedSet = $derived(new Set(comparedRunIDs))
  let plotWidth = $derived(
    parentWidth > 0 ? Math.max(200, parentWidth) : DEFAULT_PLOT_WIDTH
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
  let innerWidth = $derived(
    Math.max(80, plotWidth - PLOT_PADDING.left - PLOT_PADDING.right)
  )
  let innerHeight = $derived(
    Math.max(80, PLOT_HEIGHT - PLOT_PADDING.top - PLOT_PADDING.bottom)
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
  function sameNumberArray(
    left: readonly number[] | null,
    right: readonly number[]
  ): boolean {
    if (!left || left.length !== right.length) return false
    for (let i = 0; i < right.length; i += 1) {
      if (left[i] !== right[i]) return false
    }
    return true
  }

  let symlogConstant = $derived(
    resolveSymlogConstant(xValues, xMetric, scatter.durationUnit)
  )

  let prevSymlogScale: ReturnType<typeof scaleSymlog> | null = null
  let prevSymlogConstant: number | null = null
  let activeXScale = $derived.by(() => {
    if (effectiveXScaleMode === 'linear') {
      return LINEAR_X_SCALE
    }
    if (prevSymlogScale && prevSymlogConstant === symlogConstant) {
      return prevSymlogScale
    }
    prevSymlogConstant = symlogConstant
    prevSymlogScale = scaleSymlog().constant(symlogConstant)
    return prevSymlogScale
  })

  let prevXDomain: [number, number] | null = null
  let xDomain = $derived.by((): [number, number] => {
    const next = computeParetoXDomain(xValues, effectiveXScaleMode)
    if (
      prevXDomain &&
      prevXDomain[0] === next[0] &&
      prevXDomain[1] === next[1]
    ) {
      return prevXDomain
    }
    prevXDomain = next
    return next
  })

  let prevXRange: [number, number] | null = null
  let xRange = $derived.by((): [number, number] => {
    const end = Math.max(PLOT_LEFT_INSET_PX + 1, innerWidth)
    if (
      prevXRange &&
      prevXRange[0] === PLOT_LEFT_INSET_PX &&
      prevXRange[1] === end
    ) {
      return prevXRange
    }
    prevXRange = [PLOT_LEFT_INSET_PX, end]
    return prevXRange
  })

  let tickSpanWidth = $derived(Math.max(80, innerWidth - PLOT_LEFT_INSET_PX))

  let logXTicks = $derived(
    effectiveXScaleMode === 'log'
      ? computeParetoLogTicks(
          maxPlotX,
          xDomain[1],
          symlogConstant,
          xMetric,
          scatter.currencyMode,
          scatter.durationUnit,
          tickSpanWidth,
          xDomain[0]
        )
      : null
  )

  let prevVisibleXTicks: number[] | null = null
  let visibleXTicks = $derived.by(() => {
    const next =
      logXTicks ??
      computeParetoLinearTicks(
        xDomain,
        xMetric,
        scatter.currencyMode,
        scatter.durationUnit,
        tickSpanWidth
      )
    if (sameNumberArray(prevVisibleXTicks, next)) {
      return prevVisibleXTicks ?? next
    }
    prevVisibleXTicks = next
    return next
  })

  let effectiveHoveredRunID = $derived(
    isBrushing ? null : (localHoveredRunID ?? externalHoveredRunID)
  )

  let tooltipPointByID = $derived.by(() => {
    const map = new Map<string, ParetoPoint>()
    for (const pt of scatter.points) {
      map.set(pt.runID, pt)
    }
    return map
  })

  let activeHoverPoint = $derived.by((): ParetoPoint | null => {
    if (!effectiveHoveredRunID) return null
    return tooltipPointByID.get(effectiveHoveredRunID) ?? null
  })

  let scatterTooltipPoint = $derived.by((): ParetoPoint | null => {
    if (isBrushing || !localHoveredRunID) return null
    return tooltipPointByID.get(localHoveredRunID) ?? null
  })

  let crosshairPoint = $derived(activeHoverPoint)

  function setLocalHoveredRunID(nextRunID: string | null) {
    if (localHoveredRunID === nextRunID) return
    localHoveredRunID = nextRunID
    onHoverRunChange?.(nextRunID)
  }

  $effect(() => {
    if (
      localHoveredRunID !== null &&
      !tooltipPointByID.has(localHoveredRunID)
    ) {
      setLocalHoveredRunID(null)
    }
  })

  let activePointerDragCleanup: (() => void) | null = null

  onDestroy(() => {
    activePointerDragCleanup?.()
    activePointerDragCleanup = null
    if (localHoveredRunID !== null) {
      onHoverRunChange?.(null)
    }
  })

  function handlePlotPointerMove(event: PointerEvent) {
    if (
      isBrushing ||
      brushGestureStarted ||
      chartContext?.brushState?.active ||
      (event.buttons & 1) !== 0
    ) {
      setLocalHoveredRunID(null)
      return
    }
    const xScale = chartContext?.xScale
    const yScale = chartContext?.yScale
    if (!plotHostEl || !xScale || !yScale) {
      setLocalHoveredRunID(null)
      return
    }
    const rect = plotHostEl.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) {
      const target = event.target
      if (target instanceof Element) {
        const hitEl = target.closest('[data-scatter-run-id]')
        if (hitEl instanceof SVGElement) {
          const hitRunID = hitEl.dataset.scatterRunId ?? null
          if (hitRunID && tooltipPointByID.has(hitRunID)) {
            setLocalHoveredRunID(hitRunID)
            return
          }
        }
      }
      setLocalHoveredRunID(null)
      return
    }
    const pointerX = event.clientX - rect.left - PLOT_PADDING.left
    const pointerY = event.clientY - rect.top - PLOT_PADDING.top
    let bestRunID: string | null = null
    let bestDistance = HOVER_SNAP_RADIUS_PX
    for (const pt of scatter.points) {
      const pxX = Number(xScale(pt.x))
      const pxY = Number(yScale(pt.y))
      if (!Number.isFinite(pxX) || !Number.isFinite(pxY)) continue
      const distance = Math.hypot(pxX - pointerX, pxY - pointerY)
      if (distance <= bestDistance) {
        bestDistance = distance
        bestRunID = pt.runID
      }
    }
    setLocalHoveredRunID(bestRunID)
  }

  function handlePlotPointerLeave() {
    setLocalHoveredRunID(null)
  }

  const Y_AXIS_CONFIG = {
    label: '',
    rule: false as const,
    tickLength: 0,
    ticks: [0, 50, 100],
    tickLabelProps: { dx: -8, textAnchor: 'end' as const },
    format: (value: number) => `${value}%`,
  }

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
    yAxis: Y_AXIS_CONFIG,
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
      clientX - rect.left - PLOT_PADDING.left,
      0,
      innerWidth
    )
    const localY = clampNumber(
      clientY - rect.top - PLOT_PADDING.top,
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
      if (activePointerDragCleanup === cleanup) {
        activePointerDragCleanup = null
      }
    }
    activePointerDragCleanup?.()
    activePointerDragCleanup = cleanup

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
      isBrushing = true
      setLocalHoveredRunID(null)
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
        isBrushing = false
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
        isBrushing = false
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
    isBrushing = true
    setLocalHoveredRunID(null)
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
    isBrushing = false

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

  type ParetoBrushEvent = {
    readonly brush: ParetoBrushState
  }

  const BRUSH_CONFIG = {
    axis: 'both' as const,
    zoomOnBrush: false,
    classes: BRUSH_CLASSES,
    onBrushStart: () => handleBrushStart(),
    onChange: (event: ParetoBrushEvent) => handleBrushChange(event.brush),
    onBrushEnd: (event: ParetoBrushEvent) => handleBrushEnd(event.brush),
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
  <div class="eval-pareto-chart__layout">
    <div class="eval-pareto-chart__main" bind:clientWidth={parentWidth}>
      <div
        class="eval-pareto-chart__y-control"
        style:top="{PLOT_PADDING.top - 24 - 6}px"
        style:left="{scatter.hasRepeats
          ? Math.max(0, PLOT_PADDING.left - 8)
          : PLOT_PADDING.left}px"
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
          <!-- Pointer snap complements ChartKeyboardSurface focus/arrow navigation -->
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            bind:this={plotHostEl}
            class="eval-pareto-chart__plot-host"
            style:height="{PLOT_HEIGHT}px"
            style:width="{plotWidth}px"
            onpointermove={handlePlotPointerMove}
            onpointerleave={handlePlotPointerLeave}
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
                data={scatter.points}
                x="x"
                y="y"
                xScale={activeXScale}
                yScale={Y_SCALE}
                {xDomain}
                yDomain={Y_DOMAIN}
                {xRange}
                padding={PLOT_PADDING}
                tooltipContext={TOOLTIP_CONTEXT_CONFIG}
                highlight={false}
                brush={BRUSH_CONFIG}
                rule={false}
                props={chartAxes}
              >
                {#snippet grid({ context })}
                  <g class="lc-grid-group" aria-hidden="true">
                    {#each GRID_Y_TICKS as tick (tick)}
                      {@const y = context.yScale(tick)}
                      <line
                        x1={0}
                        x2={context.width}
                        y1={y}
                        y2={y}
                        class="lc-grid-y-rule eval-chart-grid-line"
                      />
                    {/each}
                  </g>
                {/snippet}

                {#snippet marks()}
                  {#if scatter.frontierLine.length >= 2}
                    <Spline
                      data={scatter.frontierLine}
                      x="x"
                      y="y"
                      curve={curveStepAfter}
                      class="eval-pareto-frontier-halo"
                    />
                    <Spline
                      data={scatter.frontierLine}
                      x="x"
                      y="y"
                      curve={curveStepAfter}
                      class="eval-pareto-frontier-line"
                    />
                  {/if}
                {/snippet}

                {#snippet points({ context })}
                  {@const hasHoverFocus = activeHoverPoint !== null}
                  {#if crosshairPoint}
                    {@const cx = context.xScale(crosshairPoint.x)}
                    {@const cy = context.yScale(crosshairPoint.y)}
                    {#if Number.isFinite(cx) && Number.isFinite(cy)}
                      <g
                        class="eval-pareto-crosshair"
                        data-crosshair-run-id={crosshairPoint.runID}
                        aria-hidden="true"
                      >
                        <line
                          x1={0}
                          x2={context.width}
                          y1={cy}
                          y2={cy}
                          class="eval-pareto-crosshair__line eval-pareto-crosshair__line--x"
                        />
                        <line
                          x1={cx}
                          x2={cx}
                          y1={0}
                          y2={context.height}
                          class="eval-pareto-crosshair__line eval-pareto-crosshair__line--y"
                        />
                      </g>
                    {/if}
                  {/if}

                  <g class="eval-pareto-dots">
                    {#each scatter.points as pt (pt.runID)}
                      {@const xPx = context.xScale(pt.x)}
                      {@const yPx = context.yScale(pt.y)}
                      {@const isCompared =
                        compareMode && comparedSet.has(pt.runID)}
                      {@const isHighlighted = compareMode
                        ? isCompared
                        : activeRunID === pt.runID}
                      {@const isBrushed = brushedRunIDs.has(pt.runID)}
                      {@const isHovered = activeHoverPoint?.runID === pt.runID}
                      {@const isActive =
                        isHovered ||
                        (keyboardFocused && keyboardPoint?.runID === pt.runID)}
                      {@const isDimmed =
                        hasHoverFocus &&
                        activeHoverPoint?.runID !== pt.runID &&
                        !isCompared}
                      {@const radius = pt.isFrontier ? 5.5 : 4.5}
                      {#if pt.isFrontier}
                        <circle
                          cx={xPx}
                          cy={yPx}
                          r={radius + 2.5}
                          fill="none"
                          stroke={pt.color}
                          stroke-width="1.25"
                          stroke-opacity={isBrushed || isActive || isHighlighted
                            ? 0.28
                            : 0.36}
                          class="eval-pareto-dot__halo"
                          data-dimmed={isDimmed ? 'true' : undefined}
                        />
                      {/if}
                      {#if isBrushed}
                        <circle
                          cx={xPx}
                          cy={yPx}
                          r={radius + 4}
                          fill="none"
                          stroke="var(--color-primary)"
                          stroke-width="2"
                          stroke-opacity="0.95"
                          class="eval-pareto-dot__ring"
                          data-dimmed={isDimmed ? 'true' : undefined}
                        />
                      {:else if isActive}
                        <circle
                          cx={xPx}
                          cy={yPx}
                          r={radius + 4.25}
                          fill="none"
                          stroke={pt.color}
                          stroke-width="1.75"
                          stroke-opacity="0.92"
                          class="eval-pareto-dot__ring"
                          data-dimmed={isDimmed ? 'true' : undefined}
                        />
                      {:else if isHighlighted}
                        <circle
                          cx={xPx}
                          cy={yPx}
                          r={radius + 4.25}
                          fill="none"
                          stroke={pt.color}
                          stroke-width="1.5"
                          stroke-opacity="0.88"
                          class="eval-pareto-dot__ring"
                          data-dimmed={isDimmed ? 'true' : undefined}
                        />
                      {/if}
                      <circle
                        cx={xPx}
                        cy={yPx}
                        r={isActive || isBrushed ? radius + 1 : radius}
                        fill={pt.color}
                        stroke="var(--color-base-100)"
                        stroke-width="1.5"
                        class="eval-pareto-dot"
                        data-hovered={isHovered ? 'true' : undefined}
                        data-dimmed={isDimmed ? 'true' : undefined}
                      />
                      <!-- Pointer hit target complements ChartKeyboardSurface navigation -->
                      <!-- svelte-ignore a11y_click_events_have_key_events -->
                      <!-- svelte-ignore a11y_no_static_element_interactions -->
                      <circle
                        cx={xPx}
                        cy={yPx}
                        r={14}
                        fill="transparent"
                        stroke="none"
                        class="eval-pareto-dot__hit"
                        data-scatter-run-id={pt.runID}
                        data-active={isHighlighted ? 'true' : undefined}
                        data-hovered={isHovered ? 'true' : undefined}
                        data-dimmed={isDimmed ? 'true' : undefined}
                        data-brushed={isBrushed ? 'true' : undefined}
                        data-pareto={pt.isFrontier ? 'true' : undefined}
                        use:dotPointer={pt.runID}
                        onclick={event => handlePointClick(pt.runID, event)}
                      />
                    {/each}
                  </g>
                {/snippet}

                {#snippet tooltip({ context })}
                  {@const pt = scatterTooltipPoint}
                  <Tooltip.Root
                    {context}
                    data={pt ?? undefined}
                    x="data"
                    y="data"
                    xOffset={12}
                    yOffset={12}
                    contained="window"
                    class="chart-hover-card"
                  >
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
    </div>

    <div class="eval-pareto-chart__aside">
      {#if legend}
        <div class="eval-pareto-chart__legend">
          {@render legend()}
        </div>
      {:else}
        <div class="eval-pareto-chart__legend-spacer" aria-hidden="true"></div>
      {/if}

      <div class="eval-pareto-chart__x-control">
        <ChartAxisControl
          label={xAxisControlLabel}
          value={xMetric}
          options={xAxisOptions}
          secondaryGroup={xAxisScaleGroup}
          anchor="inward"
          menuMinWidth="12rem"
          onChange={onChangeXMetric}
        />
      </div>
    </div>
  </div>
</section>

<style lang="postcss">
  @reference "../../app.css";

  .eval-pareto-chart {
    @apply relative w-full px-0 pt-0 pb-0;
  }

  .eval-pareto-chart__layout {
    @apply flex items-stretch gap-4 rounded-xl bg-base-100;
  }

  .eval-pareto-chart__main {
    @apply relative min-w-0 flex-1;
  }

  .eval-pareto-chart__aside {
    @apply flex shrink-0 flex-col justify-between gap-2;
    width: 14rem;
    padding-bottom: 0.75rem;
  }

  .eval-pareto-chart__legend {
    @apply w-full min-w-0;
  }

  .eval-pareto-chart__legend-spacer {
    @apply flex-1;
  }

  .eval-pareto-chart__y-control {
    @apply absolute z-[2];
  }

  .eval-pareto-chart__status {
    @apply pointer-events-none absolute z-[2] max-w-[45%] truncate;
    top: 4px;
    right: 12px;
  }

  .eval-pareto-chart__x-control {
    @apply relative z-[2] shrink-0 self-start;
  }

  .eval-pareto-chart__host {
    @apply relative w-full;
  }

  .eval-pareto-chart__plot-host {
    @apply relative w-full;
  }

  .eval-pareto-chart__empty {
    @apply flex items-center justify-center px-6 py-6 text-center;
    min-height: 190px;
  }

  @media (max-width: 48rem) {
    .eval-pareto-chart__layout {
      @apply flex-col gap-3;
    }

    .eval-pareto-chart__aside {
      width: 100%;
      padding-bottom: 0;
    }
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

  .eval-pareto-crosshair {
    pointer-events: none;
  }

  .eval-pareto-crosshair__line {
    stroke: var(--color-highlight-med);
    stroke-width: 1;
    stroke-dasharray: 3 3;
    vector-effect: non-scaling-stroke;
  }

  .eval-pareto-dot {
    pointer-events: none;
    transition:
      r 120ms ease,
      opacity 120ms ease;
  }

  .eval-pareto-dot__halo,
  .eval-pareto-dot__ring {
    pointer-events: none;
    transition: opacity 120ms ease;
  }

  .eval-pareto-dot[data-dimmed='true'],
  .eval-pareto-dot__halo[data-dimmed='true'],
  .eval-pareto-dot__ring[data-dimmed='true'] {
    opacity: 0.35;
  }

  .eval-pareto-dot__hit {
    cursor: pointer;
    stroke: none;
    stroke-width: 0;
  }
</style>
