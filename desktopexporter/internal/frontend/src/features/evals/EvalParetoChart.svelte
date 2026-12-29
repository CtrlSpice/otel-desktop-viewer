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
  import EvalFamilyIcon, { hasEvalFamilyIcon } from './EvalFamilyIcon.svelte'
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
    resolveNearestParetoPointID,
    resolveOverviewRunFamily,
    resolveSymlogConstant,
    type EvalOverviewXMetric,
    type EvalOverviewXScaleMode,
    type EvalOverviewYMetric,
    type ParetoNearestPointCandidate,
    type ParetoPoint,
    type ParetoScatterModel,
  } from './eval-overview'

  type ParetoBrushState = NonNullable<ChartState<ParetoPoint>['brushState']>

  type DotModifiers = {
    readonly shiftKey: boolean
    readonly metaKey: boolean
    readonly ctrlKey: boolean
  }

  type PendingPlotTap = {
    readonly pointerId: number | null
    readonly startX: number
    readonly startY: number
    readonly modifiers: DotModifiers
    readonly fallbackRunID: string | null
  }

  type Props = {
    scatter: ParetoScatterModel
    yMetric: EvalOverviewYMetric
    xMetric: EvalOverviewXMetric
    xScaleMode?: EvalOverviewXScaleMode | null
    compareMode?: boolean
    showCompareBase?: boolean
    activeRunID?: string | null
    activeRingRunID?: string | null
    compareBaseRunID?: string | null
    comparedRunIDs?: readonly string[]
    hoveredRunID?: string | null
    hoveredFamilyKey?: string | null
    filteredByLegend?: boolean
    legend?: Snippet
    onChangeYMetric: (next: EvalOverviewYMetric) => void
    onChangeXMetric: (next: EvalOverviewXMetric) => void
    onChangeXScaleMode?: (next: EvalOverviewXScaleMode) => void
    onSelectRun: (runID: string) => void
    onFocusCompareRun?: (runID: string) => void
    onStartCompareRun?: (runID: string) => void
    onToggleCompareRun?: (runID: string) => void
    onAddCompareRuns?: (runIDs: readonly string[], additive: boolean) => void
    onHoverRunChange?: (runID: string | null) => void
    bare?: boolean
  }

  const PLOT_HEIGHT = 122
  const DEFAULT_PLOT_WIDTH = 640
  const PLOT_PADDING = { top: 8, bottom: 20, left: 40, right: 12 }
  const PLOT_LEFT_INSET_PX = 10
  const PLOT_TOP_INSET_PX = 5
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
    showCompareBase = true,
    activeRunID = null,
    activeRingRunID = null,
    compareBaseRunID = null,
    comparedRunIDs = [],
    hoveredRunID: externalHoveredRunID = null,
    hoveredFamilyKey = null,
    filteredByLegend = false,
    legend,
    onChangeYMetric,
    onChangeXMetric,
    onChangeXScaleMode,
    onSelectRun,
    onFocusCompareRun,
    onStartCompareRun,
    onToggleCompareRun,
    onAddCompareRuns,
    onHoverRunChange,
    bare = false,
  }: Props = $props()

  let parentWidth = $state(0)
  let plotHostEl = $state<HTMLDivElement | undefined>(undefined)
  let chartContext = $state<ChartState<ParetoPoint> | undefined>(undefined)
  let brushedRunIDs = $state<Set<string>>(new Set())
  let localHoveredRunID = $state<string | null>(null)
  let isBrushing = $state(false)

  let pendingPlotTap: PendingPlotTap | null = null
  let gestureModifiers: DotModifiers = {
    shiftKey: false,
    metaKey: false,
    ctrlKey: false,
  }
  let pointerMovedBeyondTap = false
  let lastPointerActivated: { readonly at: number } | null = null

  let comparedSet = $derived(new Set(comparedRunIDs))
  let resolvedCompareBaseRunID = $derived(
    compareMode && showCompareBase
      ? (compareBaseRunID ?? comparedRunIDs[0] ?? activeRunID)
      : null
  )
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
    Math.max(40, PLOT_HEIGHT - PLOT_PADDING.top - PLOT_PADDING.bottom)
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

  let prevYRange: [number, number] | null = null
  let yRange = $derived.by((): [number, number] => {
    const bottom = innerHeight
    const top = Math.min(PLOT_TOP_INSET_PX, Math.max(0, bottom - 1))
    if (prevYRange && prevYRange[0] === bottom && prevYRange[1] === top) {
      return prevYRange
    }
    prevYRange = [bottom, top]
    return prevYRange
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

  function readDotModifiers(event: {
    readonly shiftKey: boolean
    readonly metaKey: boolean
    readonly ctrlKey: boolean
  }): DotModifiers {
    return {
      shiftKey: event.shiftKey,
      metaKey: event.metaKey,
      ctrlKey: event.ctrlKey,
    }
  }

  function mergeModifiers(
    left: DotModifiers,
    right: DotModifiers
  ): DotModifiers {
    return {
      shiftKey: left.shiftKey || right.shiftKey,
      metaKey: left.metaKey || right.metaKey,
      ctrlKey: left.ctrlKey || right.ctrlKey,
    }
  }

  function readHitRunID(target: EventTarget | null): string | null {
    if (!(target instanceof Element)) return null
    return (
      target
        .closest('[data-scatter-run-id]')
        ?.getAttribute('data-scatter-run-id') ?? null
    )
  }

  function resolveNearestPointAtClient(
    clientX: number,
    clientY: number,
    fallbackRunID: string | null
  ): string | null {
    const fallback =
      fallbackRunID && tooltipPointByID.has(fallbackRunID)
        ? fallbackRunID
        : null
    const xScale = chartContext?.xScale
    const yScale = chartContext?.yScale
    if (!plotHostEl || !xScale || !yScale) {
      return fallback
    }
    const rect = plotHostEl.getBoundingClientRect()
    if (
      rect.width <= 0 ||
      rect.height <= 0 ||
      (clientX === 0 && clientY === 0 && rect.left === 0 && rect.top === 0)
    ) {
      return fallback
    }
    const pointerX = clientX - rect.left - PLOT_PADDING.left
    const pointerY = clientY - rect.top - PLOT_PADDING.top
    const candidates: ParetoNearestPointCandidate[] = []
    for (const pt of scatter.points) {
      candidates.push({
        runID: pt.runID,
        pxX: Number(xScale(pt.x)),
        pxY: Number(yScale(pt.y)),
        y: pt.y,
        isFrontier: pt.isFrontier,
        isCompared: compareMode && comparedSet.has(pt.runID),
      })
    }
    return resolveNearestParetoPointID({
      pointerX,
      pointerY,
      radiusPx: HOVER_SNAP_RADIUS_PX,
      candidates,
      preferredRunID: localHoveredRunID ?? externalHoveredRunID,
    })
  }

  function handlePlotPointerMove(event: PointerEvent) {
    if (
      isBrushing ||
      pointerMovedBeyondTap ||
      chartContext?.brushState?.active ||
      (event.buttons & 1) !== 0
    ) {
      setLocalHoveredRunID(null)
      return
    }
    setLocalHoveredRunID(
      resolveNearestPointAtClient(
        event.clientX,
        event.clientY,
        readHitRunID(event.target)
      )
    )
  }

  function handlePlotPointerLeave() {
    setLocalHoveredRunID(null)
  }

  const Y_AXIS_CONFIG = {
    label: '',
    rule: false as const,
    tickLength: 0,
    ticks: [0, 50, 100],
    tickLabelProps: {
      dx: -(PLOT_LEFT_INSET_PX + 4),
      textAnchor: 'end' as const,
    },
    format: (value: number) => `${value}%`,
  }

  let chartAxes = $derived({
    xAxis: {
      rule: false as const,
      tickLength: 0,
      ticks: visibleXTicks,
      tickLabelProps: { dy: 11, textAnchor: 'middle' as const },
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
    const isAdditive =
      modifiers.shiftKey || modifiers.metaKey || modifiers.ctrlKey
    if (compareMode) {
      if (isAdditive) {
        onToggleCompareRun?.(runID)
        return
      }
      if (comparedSet.has(runID)) {
        onFocusCompareRun?.(runID)
        return
      }
      onSelectRun(runID)
      return
    }
    if (isAdditive) {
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
      activatePointByID(keyboardPoint.runID, readDotModifiers(event))
    }
  }

  function handlePlotPointerDownCapture(event: PointerEvent) {
    if (event.button !== 0) {
      return
    }
    pointerMovedBeyondTap = false
    const startMods = readDotModifiers(event)
    gestureModifiers = startMods
    const tap: PendingPlotTap = {
      pointerId: Number.isFinite(event.pointerId) ? event.pointerId : null,
      startX: event.clientX,
      startY: event.clientY,
      modifiers: startMods,
      fallbackRunID: readHitRunID(event.target),
    }
    pendingPlotTap = tap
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
      if (tap.pointerId !== null && moveEvent.pointerId !== tap.pointerId) {
        return
      }
      gestureModifiers = mergeModifiers(
        gestureModifiers,
        readDotModifiers(moveEvent)
      )
      const movedPx = Math.hypot(
        moveEvent.clientX - tap.startX,
        moveEvent.clientY - tap.startY
      )
      if (movedPx >= MIN_BRUSH_DRAG_PX) {
        pointerMovedBeyondTap = true
        pendingPlotTap = null
      }
    }

    const onWindowPointerUp = (upEvent: PointerEvent) => {
      if (tap.pointerId !== null && upEvent.pointerId !== tap.pointerId) {
        return
      }
      cleanup()
      const finalModifiers = mergeModifiers(
        gestureModifiers,
        readDotModifiers(upEvent)
      )
      gestureModifiers = finalModifiers
      const movedPx = Math.hypot(
        upEvent.clientX - tap.startX,
        upEvent.clientY - tap.startY
      )
      const brushActiveDrag = Boolean(
        onAddCompareRuns &&
        chartContext?.brushState &&
        isMeaningfulBrushDrag(chartContext.brushState)
      )
      if (
        movedPx >= MIN_BRUSH_DRAG_PX ||
        pointerMovedBeyondTap ||
        brushActiveDrag
      ) {
        pendingPlotTap = null
        lastPointerActivated = { at: Date.now() }
        return
      }
      if (pendingPlotTap !== tap) {
        return
      }
      pendingPlotTap = null
      brushedRunIDs = new Set()
      pointerMovedBeyondTap = false
      const targetRunID = resolveNearestPointAtClient(
        upEvent.clientX,
        upEvent.clientY,
        tap.fallbackRunID
      )
      lastPointerActivated = { at: Date.now() }
      if (targetRunID) {
        activatePointByID(
          targetRunID,
          mergeModifiers(tap.modifiers, readDotModifiers(upEvent))
        )
      }
    }

    const onWindowPointerCancel = (cancelEvent: PointerEvent) => {
      if (tap.pointerId !== null && cancelEvent.pointerId !== tap.pointerId) {
        return
      }
      cleanup()
      pendingPlotTap = null
      pointerMovedBeyondTap = false
      isBrushing = false
      brushedRunIDs = new Set()
      gestureModifiers = { shiftKey: false, metaKey: false, ctrlKey: false }
      chartContext?.brushState?.reset()
    }

    targetWindow.addEventListener('pointermove', onWindowPointerMove)
    targetWindow.addEventListener('pointerup', onWindowPointerUp)
    targetWindow.addEventListener('pointercancel', onWindowPointerCancel)
  }

  function handlePlotClick(event: MouseEvent) {
    if (
      lastPointerActivated !== null &&
      Date.now() - lastPointerActivated.at < 250
    ) {
      lastPointerActivated = null
      return
    }
    lastPointerActivated = null
    const targetRunID = resolveNearestPointAtClient(
      event.clientX,
      event.clientY,
      readHitRunID(event.target)
    )
    if (targetRunID) {
      activatePointByID(targetRunID, readDotModifiers(event))
    }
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
          const radius = 5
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
    if (!onAddCompareRuns) return
    isBrushing = true
    setLocalHoveredRunID(null)
    pointerMovedBeyondTap = false
    brushedRunIDs = new Set()
  }

  function handleBrushChange(brush: ParetoBrushState) {
    if (!onAddCompareRuns) return
    if (isMeaningfulBrushDrag(brush)) {
      pointerMovedBeyondTap = true
      pendingPlotTap = null
      brushedRunIDs = new Set(collectBrushedRunIDs(brush))
      return
    }
    if (brushedRunIDs.size > 0) {
      brushedRunIDs = new Set()
    }
  }

  function handleBrushEnd(brush: ParetoBrushState) {
    if (!onAddCompareRuns) return
    const additive =
      gestureModifiers.shiftKey ||
      gestureModifiers.metaKey ||
      gestureModifiers.ctrlKey
    gestureModifiers = { shiftKey: false, metaKey: false, ctrlKey: false }
    pendingPlotTap = null
    isBrushing = false

    if (isMeaningfulBrushDrag(brush)) {
      const matched = collectBrushedRunIDs(brush)
      brushedRunIDs = new Set()
      pointerMovedBeyondTap = false
      lastPointerActivated = { at: Date.now() }
      brush.reset()
      if (matched.length > 0) {
        onAddCompareRuns?.(matched, additive)
      }
      return
    }

    brushedRunIDs = new Set()
    pointerMovedBeyondTap = false
    if (brush.active) {
      brush.reset()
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

<section
  class="eval-pareto-chart"
  class:eval-pareto-chart--bare={bare}
  aria-label="Pareto scatter overview"
>
  <div class="eval-pareto-chart__header">
    {#if legend}
      <div class="eval-pareto-chart__legend">
        {@render legend()}
      </div>
    {/if}

    <div class="eval-pareto-chart__controls">
      {#if omittedSummaryText}
        <div class="eval-pareto-chart__status text-xs text-subtle">
          <span>{omittedSummaryText}</span>
        </div>
      {/if}

      <div class="eval-pareto-chart__axis-group">
        <div class="eval-pareto-chart__y-control">
          <ChartAxisControl
            {bare}
            label={scatter.yAxisLabel}
            value={yMetric}
            options={yAxisOptions}
            anchor="inward"
            menuMinWidth="12rem"
            onChange={onChangeYMetric}
          />
        </div>
        <span
          class="eval-pareto-chart__axis-sep text-xs text-subtle select-none"
          aria-hidden="true"
        >
          vs
        </span>
        <div class="eval-pareto-chart__x-control">
          <ChartAxisControl
            {bare}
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
  </div>

  <div class="eval-pareto-chart__plot-row">
    <div class="eval-pareto-chart__main" bind:clientWidth={parentWidth}>
      {#if scatter.points.length === 0}
        <div class="eval-pareto-chart__empty">
          {#if scatter.hasMixedCurrencies && xMetric === 'cost'}
            <p class="text-sm text-subtle">
              Runs use mixed cost currencies. Switch the X axis to Duration to
              compare timing across currencies.
            </p>
          {:else if filteredByLegend}
            <p class="text-sm text-subtle">
              No runs match the active legend filters.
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
          <!-- svelte-ignore a11y_click_events_have_key_events -->
          <!-- svelte-ignore a11y_no_static_element_interactions -->
          <div
            bind:this={plotHostEl}
            class="eval-pareto-chart__plot-host"
            style:height="{PLOT_HEIGHT}px"
            style:width="{plotWidth}px"
            onpointerdowncapture={handlePlotPointerDownCapture}
            onpointermove={handlePlotPointerMove}
            onpointerleave={handlePlotPointerLeave}
            onclick={handlePlotClick}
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
                {yRange}
                padding={PLOT_PADDING}
                tooltipContext={TOOLTIP_CONTEXT_CONFIG}
                highlight={false}
                brush={onAddCompareRuns ? BRUSH_CONFIG : false}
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
                    {#if !bare}
                      <Spline
                        data={scatter.frontierLine}
                        x="x"
                        y="y"
                        curve={curveStepAfter}
                        class="eval-pareto-frontier-halo"
                      />
                    {/if}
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
                  {@const hasBrushPreview = brushedRunIDs.size > 0}
                  {@const activeFamilySpotlight =
                    !isBrushing && !hasBrushPreview ? hoveredFamilyKey : null}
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
                      {@const isRingSelected =
                        activeRingRunID !== null &&
                        activeRingRunID === pt.runID}
                      {@const isHighlighted = compareMode
                        ? isCompared || isRingSelected
                        : activeRunID === pt.runID}
                      {@const isBrushed = brushedRunIDs.has(pt.runID)}
                      {@const isHovered = activeHoverPoint?.runID === pt.runID}
                      {@const isActive =
                        isHovered ||
                        (keyboardFocused && keyboardPoint?.runID === pt.runID)}
                      {@const matchesHoveredFamily =
                        activeFamilySpotlight !== null &&
                        resolveOverviewRunFamily(pt.run).key ===
                          activeFamilySpotlight}
                      {@const isDimmed = hasBrushPreview
                        ? !isBrushed
                        : activeFamilySpotlight !== null
                          ? !matchesHoveredFamily && !isHovered
                          : compareMode
                            ? !isCompared && !isRingSelected && !isHovered
                            : hasHoverFocus && !isHovered}
                      {@const isEmphasized =
                        isHighlighted || isActive || isBrushed}
                      {@const showActiveRing =
                        activeRingRunID !== null
                          ? activeRingRunID === pt.runID
                          : compareMode
                            ? resolvedCompareBaseRunID === pt.runID
                            : activeRunID === pt.runID}
                      {#if showActiveRing}
                        <circle
                          cx={xPx}
                          cy={yPx}
                          r={7.5}
                          fill="none"
                          stroke={pt.color}
                          stroke-width="1.25"
                          pointer-events="none"
                          class="eval-pareto-dot__active-ring"
                          data-dimmed={isDimmed ? 'true' : undefined}
                          data-scatter-active-ring-run-id={pt.runID}
                        />
                      {/if}
                      <circle
                        cx={xPx}
                        cy={yPx}
                        r={isEmphasized ? 5 : 4}
                        fill={pt.color}
                        stroke={bare ? 'none' : 'var(--color-base-200)'}
                        stroke-width={bare ? 0 : 1.5}
                        class="eval-pareto-dot"
                        data-hovered={isHovered ? 'true' : undefined}
                        data-dimmed={isDimmed ? 'true' : undefined}
                      />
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
                        <Tooltip.Header>
                          <span class="inline-flex items-center gap-1.5">
                            <EvalFamilyIcon
                              model={pt.run.model}
                              color={pt.color}
                              size={14}
                            />
                            <span>
                              {pt.label}{#if compareMode && resolvedCompareBaseRunID === pt.runID}{' '}
                                <span class="font-normal text-subtle">
                                  · base
                                </span>
                              {/if}
                            </span>
                          </span>
                        </Tooltip.Header>
                        <Tooltip.List>
                          {#if scatter.hasRepeats}
                            <Tooltip.Item
                              label="Pass^k"
                              value={pt.passPowK !== null
                                ? `${formatOverviewPercent(pt.passPowK)}${pt.repeatBadge ? ` (${pt.repeatBadge})` : ''}`
                                : ''}
                              color={hasEvalFamilyIcon(pt.run.model)
                                ? undefined
                                : pt.color}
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
                              color={hasEvalFamilyIcon(pt.run.model)
                                ? undefined
                                : pt.color}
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
                          {#if pt.reasoningEffort}
                            <Tooltip.Item
                              label="Reasoning"
                              value={pt.reasoningEffort}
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
  </div>
</section>

<style lang="postcss">
  @reference "../../app.css";

  .eval-pareto-chart {
    @apply relative flex w-full flex-col rounded-xl bg-base-200;
    padding: var(--header-padding) var(--header-padding-inline);
  }

  .eval-pareto-chart--bare {
    background-color: transparent;
    border-radius: 0;
  }

  .eval-pareto-chart__header {
    @apply flex min-w-0 flex-wrap items-center justify-between;
    min-height: var(--pane-header-row-h);
    gap: 0.5rem 1.25rem;
  }

  .eval-pareto-chart__legend {
    @apply flex min-w-0 items-center;
  }

  .eval-pareto-chart__controls {
    @apply ml-auto flex min-w-0 flex-wrap items-center;
    gap: 0.5rem;
  }

  .eval-pareto-chart__axis-group {
    @apply inline-flex items-center;
    gap: 0.375rem;
    margin-left: 0.375rem;
  }

  .eval-pareto-chart__plot-row {
    @apply flex w-full min-w-0 items-stretch;
    margin-top: var(--header-padding);
  }

  .eval-pareto-chart__main {
    @apply relative min-w-0 flex-1;
  }

  .eval-pareto-chart__y-control {
    @apply relative z-[2] shrink-0;
  }

  .eval-pareto-chart__status {
    @apply pointer-events-none min-w-0 truncate;
  }

  .eval-pareto-chart__x-control {
    @apply relative z-[2] shrink-0;
  }

  .eval-pareto-chart__host {
    @apply relative w-full;
  }

  .eval-pareto-chart__plot-host {
    @apply relative w-full;
  }

  .eval-pareto-chart__empty {
    @apply flex items-center justify-center px-4 py-3 text-center;
    min-height: 122px;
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
    stroke: var(--color-base-200);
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

  .eval-pareto-dot__active-ring[data-dimmed='true'],
  .eval-pareto-dot[data-dimmed='true'] {
    opacity: 0.32;
  }

  .eval-pareto-dot__hit {
    cursor: pointer;
    stroke: none;
    stroke-width: 0;
  }
</style>
