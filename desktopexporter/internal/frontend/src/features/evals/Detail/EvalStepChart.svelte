<script lang="ts">
  import type { Snippet } from 'svelte'
  import { scaleLinear } from 'd3-scale'
  import { ScatterChart, Tooltip, type ChartState } from 'layerchart'
  import ChartAxisControl, {
    type ChartAxisOption,
  } from '@/components/shared/Charts/ChartAxisControl.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import MetricChartPlot from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import { measureChartAxisGutter } from '@/features/metrics/Charts/chart-axis-gutter'
  import {
    isChartActivationKey,
    orderedCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createOrderedChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import EvalFamilyIcon from '../EvalFamilyIcon.svelte'
  import {
    EVAL_STEP_CHART_METRICS,
    buildStepScatterHoverDetails,
    buildStepScatterPoints,
    computeNumericStepTicks,
    computeStepScatterYAxis,
    formatStepChartYAxisControlLabel,
    formatStepChartYAxisOptionLabel,
    formatStepScatterYAxisTick,
    positionStepScatterPoints,
    resolvePreferredGroupKeyForStep,
    type EvalStepChartGroupInput,
    type EvalStepChartMetric,
    type EvalStepChartModel,
    type EvalStepScatterPoint,
    type EvalStepScatterPositionedPoint,
  } from './eval-step-chart'

  type Props = {
    model: EvalStepChartModel
    groups: readonly EvalStepChartGroupInput[]
    activeGroupKey: string | null
    activeStepIndex: number | null
    matchedStepIDs?: ReadonlySet<string> | null
    topRight?: Snippet
    onChangeMetric?: (next: EvalStepChartMetric) => void
    onSelectStep: (groupKey: string, stepIndex: number) => void
    bare?: boolean
  }

  type TooltipAnchor = {
    readonly x: number
    readonly y: number
    readonly stepOrder: number
  }

  type PointerTargetMatch = {
    readonly stepOrder: number | null
    readonly pointID: string | null
    readonly groupKey: string | null
  }

  const PLOT_HEIGHT = 104
  const DEFAULT_PLOT_WIDTH_PX = 360
  const PLOT_PADDING = { top: 8, bottom: 20, left: 44, right: 12 }
  const PLOT_LEFT_INSET_PX = 8
  const PLOT_RIGHT_INSET_PX = 6
  const PLOT_TOP_INSET_PX = 5
  const PLOT_BOTTOM_INSET_PX = 3
  const SNAP_DOT_RADIUS_PX = 12
  const X_SCALE = scaleLinear()
  const Y_SCALE = scaleLinear()
  const TOOLTIP_CONTEXT_CONFIG = { mode: 'manual' as const }

  let {
    model,
    groups,
    activeGroupKey,
    activeStepIndex,
    matchedStepIDs = null,
    topRight,
    onChangeMetric,
    onSelectStep,
    bare = false,
  }: Props = $props()

  const componentUID = $props.id()
  const safePrefix = componentUID.replace(/[^a-zA-Z0-9_-]/g, '')
  const keyboardSurfaceID = `eval-step-chart-keyboard-${safePrefix}`

  let parentWidth = $state(0)
  let yAxisInset = $state<number | null>(null)
  let plotHostEl = $state<HTMLDivElement | undefined>(undefined)
  let chartContext = $state<ChartState<EvalStepScatterPoint> | undefined>(
    undefined
  )
  let hoveredStepOrder = $state<number | null>(null)
  let hoveredPointID = $state<string | null>(null)

  let isMultiGroup = $derived(groups.length > 1)
  let isCrossRun = $derived(new Set(groups.map(g => g.runID)).size > 1)

  let plotWidth = $derived(
    parentWidth > 0 ? Math.max(180, parentWidth) : DEFAULT_PLOT_WIDTH_PX
  )
  let plotPadding = $derived.by(() => {
    const left = Math.max(PLOT_PADDING.left, yAxisInset ?? PLOT_PADDING.left)
    if (left === PLOT_PADDING.left) return PLOT_PADDING
    return { ...PLOT_PADDING, left }
  })
  let innerWidth = $derived(
    Math.max(1, plotWidth - plotPadding.left - plotPadding.right)
  )
  let innerHeight = $derived(
    Math.max(40, PLOT_HEIGHT - plotPadding.top - plotPadding.bottom)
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

  let prevXDomain: [number, number] | null = null
  let xDomain = $derived.by((): [number, number] => {
    const hi = Math.max(1.5, model.maxStepCount + 0.5)
    if (prevXDomain && prevXDomain[0] === 0.5 && prevXDomain[1] === hi) {
      return prevXDomain
    }
    prevXDomain = [0.5, hi]
    return prevXDomain
  })

  let yAxis = $derived(computeStepScatterYAxis(model))

  let prevYDomain: [number, number] | null = null
  let yDomain = $derived.by((): [number, number] => {
    const [lo, hi] = yAxis.yDomain
    if (prevYDomain && prevYDomain[0] === lo && prevYDomain[1] === hi) {
      return prevYDomain
    }
    prevYDomain = [lo, hi]
    return prevYDomain
  })

  let prevXRange: [number, number] | null = null
  let xRange = $derived.by((): [number, number] => {
    const start = PLOT_LEFT_INSET_PX
    const end = Math.max(start + 1, innerWidth - PLOT_RIGHT_INSET_PX)
    if (prevXRange && prevXRange[0] === start && prevXRange[1] === end) {
      return prevXRange
    }
    prevXRange = [start, end]
    return prevXRange
  })

  let prevYRange: [number, number] | null = null
  let yRange = $derived.by((): [number, number] => {
    const bottom = Math.max(
      PLOT_TOP_INSET_PX + 1,
      innerHeight - PLOT_BOTTOM_INSET_PX
    )
    const top = Math.min(PLOT_TOP_INSET_PX, Math.max(0, bottom - 1))
    if (prevYRange && prevYRange[0] === bottom && prevYRange[1] === top) {
      return prevYRange
    }
    prevYRange = [bottom, top]
    return prevYRange
  })

  let tickSpanWidth = $derived(
    Math.max(80, xRange[1] - xRange[0] + PLOT_RIGHT_INSET_PX + 4)
  )

  let prevVisibleXTicks: number[] | null = null
  let visibleXTicks = $derived.by(() => {
    const next = computeNumericStepTicks(
      xDomain[0],
      xDomain[1],
      model.maxStepCount,
      tickSpanWidth
    )
    if (sameNumberArray(prevVisibleXTicks, next)) {
      return prevVisibleXTicks ?? next
    }
    prevVisibleXTicks = next
    return next
  })

  let prevVisibleYTicks: number[] | null = null
  let visibleYTicks = $derived.by(() => {
    const next = model.hasPositiveMetric ? [...yAxis.yTicks] : []
    if (sameNumberArray(prevVisibleYTicks, next)) {
      return prevVisibleYTicks ?? next
    }
    prevVisibleYTicks = next
    return prevVisibleYTicks
  })

  let baseScatterPoints = $derived(buildStepScatterPoints(model))

  let stepColumnWidthPx = $derived(
    model.maxStepCount > 0
      ? (xRange[1] - xRange[0]) / Math.max(1, model.maxStepCount)
      : innerWidth
  )

  let fallbackYScale = $derived(scaleLinear().domain(yDomain).range(yRange))

  let positionedPoints = $derived.by((): EvalStepScatterPositionedPoint[] => {
    const scaleFn = chartContext?.yScale
      ? (value: number) => Number(chartContext!.yScale(value))
      : (value: number) => fallbackYScale(value)
    return positionStepScatterPoints(
      baseScatterPoints,
      scaleFn,
      stepColumnWidthPx
    )
  })

  let activeStepOrder = $derived(
    activeStepIndex !== null &&
      activeStepIndex >= 0 &&
      activeStepIndex < model.maxStepCount
      ? activeStepIndex + 1
      : null
  )

  let showMetricControl = $derived(
    model.hasPositiveMetric || model.showMetricToggle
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

  let chartAxes = $derived({
    xAxis: {
      rule: false as const,
      tickLength: 0,
      ticks: visibleXTicks,
      tickLabelProps: { dy: 11, textAnchor: 'middle' as const },
      format: (value: number) => String(Math.round(value)),
    },
    yAxis: {
      label: '',
      rule: false as const,
      tickLength: 0,
      ticks: visibleYTicks,
      tickLabelProps: {
        dx: -(PLOT_LEFT_INSET_PX + 7),
        textAnchor: 'end' as const,
      },
      format: (value: number) => formatStepScatterYAxisTick(value, model),
    },
  })

  function isMutedErrorPoint(pt: EvalStepScatterPoint): boolean {
    if (!pt.hasError || matchedStepIDs === null) return false
    return !matchedStepIDs.has(pt.bar.stepID)
  }

  let hoveredSlot = $derived(
    hoveredStepOrder !== null
      ? (model.slotByKey.get(String(hoveredStepOrder)) ?? null)
      : null
  )

  let hoveredTooltipDetails = $derived(
    hoveredSlot
      ? buildStepScatterHoverDetails(
          hoveredSlot,
          model,
          isMultiGroup,
          isCrossRun
        )
      : null
  )

  let hoveredTooltipAnchor = $derived.by((): TooltipAnchor | null => {
    if (!hoveredSlot) return null
    if (hoveredPointID) {
      const matchedPt = baseScatterPoints.find(
        pt => pt.id === hoveredPointID && pt.stepOrder === hoveredSlot.stepOrder
      )
      if (matchedPt) {
        return {
          x: matchedPt.x,
          y: matchedPt.y,
          stepOrder: hoveredSlot.stepOrder,
        }
      }
    }
    let maxY = 0
    for (const pt of baseScatterPoints) {
      if (pt.stepOrder === hoveredSlot.stepOrder && pt.y > maxY) {
        maxY = pt.y
      }
    }
    return {
      x: hoveredSlot.stepOrder,
      y: maxY,
      stepOrder: hoveredSlot.stepOrder,
    }
  })

  function readHitAttributes(
    target: EventTarget | null
  ): PointerTargetMatch | null {
    if (!(target instanceof Element)) return null
    const hit = target.closest('[data-step-hit-id]')
    if (!hit) return null
    const rawOrder = Number(hit.getAttribute('data-step-order'))
    const stepOrder =
      Number.isFinite(rawOrder) &&
      rawOrder >= 1 &&
      rawOrder <= model.maxStepCount
        ? Math.trunc(rawOrder)
        : null
    return {
      stepOrder,
      pointID: hit.getAttribute('data-step-hit-id'),
      groupKey: hit.getAttribute('data-step-group-key'),
    }
  }

  function resolvePointerMatch(
    clientX: number,
    clientY: number,
    target: EventTarget | null
  ): PointerTargetMatch {
    const directHit = readHitAttributes(target)
    if (!plotHostEl || model.maxStepCount <= 0) {
      return directHit ?? { stepOrder: null, pointID: null, groupKey: null }
    }

    const rect = plotHostEl.getBoundingClientRect()
    if (rect.width <= 0 && directHit && directHit.stepOrder !== null) {
      return directHit
    }

    const plotX = clientX - rect.left - plotPadding.left
    const plotY = clientY - rect.top - plotPadding.top
    if (rect.width > 0) {
      if (
        plotX < -10 ||
        plotX > innerWidth + 10 ||
        plotY < -6 ||
        plotY > innerHeight + 14
      ) {
        return { stepOrder: null, pointID: null, groupKey: null }
      }
    } else if (
      clientX === 0 &&
      clientY === 0 &&
      rect.left === 0 &&
      rect.top === 0
    ) {
      return directHit ?? { stepOrder: null, pointID: null, groupKey: null }
    }

    const xScale = chartContext?.xScale
    const yScale = chartContext?.yScale
    if (xScale && yScale) {
      let bestPoint: EvalStepScatterPositionedPoint | null = null
      let bestDist = SNAP_DOT_RADIUS_PX
      for (const pt of positionedPoints) {
        const px = Number(xScale(pt.x)) + pt.pxOffsetX
        const py = Number(yScale(pt.y))
        if (!Number.isFinite(px) || !Number.isFinite(py)) continue
        const dist = Math.hypot(plotX - px, plotY - py)
        if (
          dist < bestDist - 0.5 ||
          (Math.abs(dist - bestDist) <= 0.5 &&
            bestPoint !== null &&
            pt.bar.groupKey === activeGroupKey)
        ) {
          bestDist = dist
          bestPoint = pt
        }
      }
      if (bestPoint) {
        return {
          stepOrder: bestPoint.stepOrder,
          pointID: bestPoint.id,
          groupKey: bestPoint.bar.groupKey,
        }
      }
    }

    if (directHit && directHit.stepOrder !== null) {
      return directHit
    }

    const rawStep =
      xScale && xScale.invert
        ? Number(xScale.invert(plotX))
        : xDomain[0] +
          ((plotX - xRange[0]) / Math.max(1, xRange[1] - xRange[0])) *
            (xDomain[1] - xDomain[0])
    if (!Number.isFinite(rawStep)) {
      return { stepOrder: null, pointID: null, groupKey: null }
    }
    const clampedOrder = Math.max(
      1,
      Math.min(model.maxStepCount, Math.round(rawStep))
    )
    return {
      stepOrder: clampedOrder,
      pointID: null,
      groupKey: null,
    }
  }

  function selectStepAtOrder(
    stepOrder: number,
    explicitGroupKey: string | null = null
  ) {
    if (model.maxStepCount <= 0) return
    const clampedOrder = Math.max(1, Math.min(model.maxStepCount, stepOrder))
    const stepIndex = clampedOrder - 1
    const slot = model.slotByKey.get(String(clampedOrder))
    if (explicitGroupKey) {
      const targetGroup = groups.find(g => g.groupKey === explicitGroupKey)
      if (targetGroup && targetGroup.steps[stepIndex] !== undefined) {
        onSelectStep(targetGroup.groupKey, stepIndex)
        return
      }
    }
    const preferredKey = resolvePreferredGroupKeyForStep(
      groups,
      slot,
      activeGroupKey
    )
    if (preferredKey) {
      onSelectStep(preferredKey, stepIndex)
    }
  }

  function handlePlotPointerMove(event: PointerEvent) {
    const match = resolvePointerMatch(
      event.clientX,
      event.clientY,
      event.target
    )
    hoveredStepOrder = match.stepOrder
    hoveredPointID = match.pointID
  }

  function handlePlotPointerLeave() {
    hoveredStepOrder = null
    hoveredPointID = null
  }

  function handlePlotClick(event: MouseEvent) {
    const match = resolvePointerMatch(
      event.clientX,
      event.clientY,
      event.target
    )
    if (match.stepOrder === null) return
    selectStepAtOrder(match.stepOrder, match.groupKey)
  }

  let keyboardStepOrders = $derived(
    Array.from({ length: model.maxStepCount }, (_, idx) => idx + 1)
  )

  const keyboardNavigation = createOrderedChartKeyboardCursor(
    () => keyboardStepOrders,
    () => activeStepOrder
  )
  let activeKeyboardCursor = $derived(keyboardNavigation.current)
  let keyboardFocused = $derived(keyboardNavigation.focused)

  let keyboardReadout = $derived.by((): string => {
    const cursor = activeKeyboardCursor
    if (!cursor) return ''
    const stepOrder = Number(cursor.key)
    const stepIndex = stepOrder - 1
    const slot = model.slotByKey.get(String(stepOrder))
    const activeBar =
      slot?.bars.find(bar => bar.groupKey === activeGroupKey) ??
      slot?.bars[0] ??
      null
    if (!activeBar) {
      return `Step ${stepOrder} of ${model.maxStepCount}.`
    }
    const prefix =
      isMultiGroup && isCrossRun
        ? `${activeBar.seriesLabel}. `
        : isMultiGroup && activeBar.trialLabel
          ? `Attempt ${activeBar.trialLabel}. `
          : ''
    const errPart = activeBar.hasError ? ' Failed.' : ''
    let valPart = ''
    if (model.metric === 'cost' && activeBar.formattedCost) {
      valPart = ` ${activeBar.formattedCost}.`
    } else if (activeBar.formattedTotalTokens) {
      valPart = ` ${activeBar.formattedTotalTokens} tokens.`
    }
    const prefixMatch =
      stepIndex >= 0
        ? `${prefix}Step ${stepOrder} of ${model.maxStepCount} · ${activeBar.stepName}.${errPart}${valPart}`
        : ''
    return prefixMatch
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
    if (isChartActivationKey(event.key) && activeKeyboardCursor) {
      event.preventDefault()
      event.stopPropagation()
      selectStepAtOrder(Number(activeKeyboardCursor.key))
    }
  }
</script>

<div class="eval-step-chart metric-chart-view">
  {#if showMetricControl || topRight}
    <div class="eval-step-chart__controls">
      {#if showMetricControl}
        <div class="eval-step-chart__y-control">
          <ChartAxisControl
            {bare}
            label={yAxisControlLabel}
            value={model.metric}
            options={yAxisOptions}
            anchor="inward"
            menuMinWidth="8.5rem"
            onChange={onChangeMetric}
          />
        </div>
      {/if}

      {#if topRight}
        <div class="eval-step-chart__top-right">
          {@render topRight()}
        </div>
      {/if}
    </div>
  {/if}

  <div class="eval-step-chart__main" bind:clientWidth={parentWidth}>
    <div
      class="eval-step-chart__host chart-keyboard-surface-host"
      style:--step-plot-left="{plotPadding.left}px"
      style:--step-plot-right="{plotPadding.right}px"
    >
      <!-- Pointer click jumps to any step index 1 .. maxStepCount; ChartKeyboardSurface handles Left/Right/Home/End/Enter -->
      <!-- svelte-ignore a11y_click_events_have_key_events -->
      <!-- svelte-ignore a11y_no_static_element_interactions -->
      <div
        bind:this={plotHostEl}
        use:measureChartAxisGutter={left => (yAxisInset = left)}
        class="eval-step-chart__plot-host"
        style:height="{PLOT_HEIGHT}px"
        style:width="{plotWidth}px"
        onpointerenter={handlePlotPointerMove}
        onpointermove={handlePlotPointerMove}
        onpointerleave={handlePlotPointerLeave}
        onclick={handlePlotClick}
      >
        <MetricChartPlot
          class="eval-step-scatter-plot"
          height={PLOT_HEIGHT}
          width={plotWidth}
          padding={plotPadding}
        >
          <ScatterChart
            bind:context={chartContext}
            width={plotWidth}
            height={PLOT_HEIGHT}
            data={baseScatterPoints}
            x="x"
            y="y"
            xScale={X_SCALE}
            yScale={Y_SCALE}
            {xDomain}
            {yDomain}
            {xRange}
            {yRange}
            padding={plotPadding}
            tooltipContext={TOOLTIP_CONTEXT_CONFIG}
            highlight={false}
            brush={false}
            rule={false}
            props={chartAxes}
          >
            {#snippet grid({ context })}
              {#if model.hasPositiveMetric && visibleYTicks.length > 0}
                <g class="lc-grid-group" aria-hidden="true">
                  {#each visibleYTicks as tick (tick)}
                    {#if tick > 0}
                      {@const y = Number(context.yScale(tick))}
                      {#if Number.isFinite(y)}
                        <line
                          x1={0}
                          x2={context.width}
                          y1={y}
                          y2={y}
                          class="lc-grid-y-rule eval-chart-grid-line"
                        />
                      {/if}
                    {/if}
                  {/each}
                </g>
              {/if}
            {/snippet}

            {#snippet marks({ context })}
              {#if activeStepOrder !== null}
                {@const ax = Number(context.xScale(activeStepOrder))}
                {#if Number.isFinite(ax)}
                  <line
                    x1={ax}
                    x2={ax}
                    y1={0}
                    y2={context.height}
                    class="eval-step-scatter__active-guide"
                    data-active-step-guide={activeStepOrder}
                    aria-hidden="true"
                  />
                {/if}
              {/if}

              {#if hoveredStepOrder !== null && hoveredStepOrder !== activeStepOrder}
                {@const hx = Number(context.xScale(hoveredStepOrder))}
                {#if Number.isFinite(hx)}
                  <line
                    x1={hx}
                    x2={hx}
                    y1={0}
                    y2={context.height}
                    class="eval-step-scatter__hover-guide"
                    aria-hidden="true"
                  />
                {/if}
              {/if}

              {#if keyboardFocused && activeKeyboardCursor}
                {@const kx = Number(
                  context.xScale(Number(activeKeyboardCursor.key))
                )}
                {#if Number.isFinite(kx)}
                  <g class="chart-keyboard-cursor-band" aria-hidden="true">
                    <line
                      x1={kx}
                      x2={kx}
                      y1={2}
                      y2={context.height}
                      class="chart-keyboard-cursor-guide"
                    />
                    <polygon
                      class="chart-keyboard-cursor-caret"
                      points={`${kx - 3.5},${context.height + 6.5} ${kx + 3.5},${context.height + 6.5} ${kx},${context.height + 2}`}
                    />
                  </g>
                {/if}
              {/if}
            {/snippet}

            {#snippet points({ context })}
              <g class="eval-step-scatter-dots">
                {#each positionedPoints as pt (pt.id)}
                  {@const xPx = Number(context.xScale(pt.x)) + pt.pxOffsetX}
                  {@const yPx = Number(context.yScale(pt.y))}
                  {@const isOnActiveStep =
                    activeStepIndex !== null &&
                    pt.stepIndex === activeStepIndex}
                  {@const isOnHoveredStep =
                    hoveredStepOrder !== null &&
                    pt.stepOrder === hoveredStepOrder}
                  {@const isEmphasized = isOnActiveStep || isOnHoveredStep}
                  {@const isMuted = isMutedErrorPoint(pt)}
                  {#if Number.isFinite(xPx) && Number.isFinite(yPx)}
                    <circle
                      cx={xPx}
                      cy={yPx}
                      r={isEmphasized ? 4.5 : 3.5}
                      fill={pt.color}
                      stroke={bare ? 'none' : 'var(--color-base-100)'}
                      stroke-width={bare ? 0 : 1.25}
                      class="eval-step-scatter-dot"
                      class:eval-step-scatter-dot--error={pt.hasError}
                      class:eval-step-scatter-dot--muted={isMuted}
                      data-step-scatter-dot="true"
                      data-step-bar={`${pt.bar.runID}:${pt.bar.stepID}`}
                      data-step-order={pt.stepOrder}
                      data-step-group-key={pt.bar.groupKey}
                      data-step-bar-error={pt.hasError ? 'true' : undefined}
                      data-step-bar-muted={isMuted ? 'true' : undefined}
                      data-selected={isOnActiveStep ? 'true' : undefined}
                      data-hovered={isOnHoveredStep ? 'true' : undefined}
                    />
                    <circle
                      cx={xPx}
                      cy={yPx}
                      r={10}
                      fill="transparent"
                      stroke="none"
                      class="eval-step-scatter-dot__hit"
                      data-step-hit-id={pt.id}
                      data-step-order={pt.stepOrder}
                      data-step-group-key={pt.bar.groupKey}
                    />
                  {/if}
                {/each}
              </g>
            {/snippet}

            {#snippet tooltip({ context })}
              {@const details = hoveredTooltipDetails}
              <Tooltip.Root
                {context}
                data={hoveredTooltipAnchor ?? undefined}
                x="data"
                y="data"
                xOffset={12}
                yOffset={12}
                contained="window"
                class="chart-hover-card"
              >
                {#snippet children()}
                  {#if details}
                    <Tooltip.Header>
                      {details.header}
                    </Tooltip.Header>
                    {#if details.singleItems}
                      <dl class="eval-step-hover-list">
                        {#each details.singleItems as item (item.key)}
                          <dt>{item.label}</dt>
                          <dd class:eval-step-hover-list__error={item.isError}>
                            {#if item.isDot && item.color}
                              <span
                                class="eval-dot shrink-0"
                                style:background-color={item.color}
                                aria-hidden="true"
                              ></span>
                            {/if}
                            <span>{item.valueText}</span>
                          </dd>
                        {/each}
                      </dl>
                    {:else if details.rows.length > 0}
                      <dl
                        class="eval-step-hover-list eval-step-hover-list--multi"
                      >
                        {#each details.rows as row (row.key)}
                          <dt>
                            <EvalFamilyIcon
                              model={row.model}
                              color={row.color}
                              fallbackDot
                              size={13}
                            />
                            <span class="eval-step-hover-list__name">
                              {row.label}
                            </span>
                          </dt>
                          <dd
                            class:eval-step-hover-list__error={row.isError}
                            class:text-subtle={row.isSubtle}
                          >
                            {row.valueText}
                          </dd>
                        {/each}
                      </dl>
                    {/if}
                  {/if}
                {/snippet}
              </Tooltip.Root>
            {/snippet}
          </ScatterChart>
        </MetricChartPlot>
      </div>
      <ChartKeyboardSurface
        id={keyboardSurfaceID}
        label={`Step ${model.metric} scatter chart`}
        roleDescription="interactive scatter plot"
        instructions="Use Left and Right arrows to move across steps. Press Enter or Space to open the selected step."
        readout={keyboardReadout}
        shortcuts={keyboardShortcuts}
        onKeydown={handleChartKeydown}
        onFocusChange={keyboardNavigation.setFocused}
      />
    </div>
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .eval-step-chart {
    @apply relative w-full min-w-0 pt-0.5;
  }

  .eval-step-chart__controls {
    @apply flex w-full min-w-0 flex-wrap items-center justify-between;
    gap: 0.25rem 0.5rem;
    padding-inline: var(--pane-inline-inset);
    padding-top: 0.25rem;
  }

  .eval-step-chart__y-control {
    @apply shrink-0;
  }

  .eval-step-chart__top-right {
    @apply ml-auto flex max-w-full flex-wrap items-center justify-end;
    gap: 0.375rem 0.5rem;
  }

  .eval-step-chart__main {
    @apply relative w-full min-w-0;
  }

  .eval-step-chart__host {
    @apply relative w-full;
  }

  .eval-step-chart__host :global(.chart-keyboard-readout) {
    left: calc(
      var(--step-plot-left) +
        (100% - var(--step-plot-left) - var(--step-plot-right)) / 2
    );
    max-width: calc(
      100% - var(--step-plot-left) - var(--step-plot-right) - 8px
    );
  }

  .eval-step-chart__plot-host {
    @apply relative w-full cursor-pointer;
  }

  .eval-step-chart__plot-host :global(.lc-grid-y-rule),
  .eval-step-chart__plot-host :global(.eval-chart-grid-line) {
    stroke-width: 1;
    stroke: color-mix(in srgb, var(--color-muted) 40%, transparent);
    --stroke-color: color-mix(in srgb, var(--color-muted) 40%, transparent);
  }

  .eval-step-scatter__active-guide {
    stroke: color-mix(in srgb, var(--color-base-content) 22%, transparent);
    stroke-width: 1;
    stroke-dasharray: 2 2;
    pointer-events: none;
  }

  .eval-step-scatter__hover-guide {
    stroke: var(--color-highlight-med);
    stroke-width: 1;
    stroke-dasharray: 2 2;
    pointer-events: none;
  }

  .eval-step-scatter-dot {
    pointer-events: none;
    transition:
      r 120ms ease,
      opacity 120ms ease;
  }

  .eval-step-scatter-dot--muted {
    opacity: 0.35;
  }

  .eval-step-scatter-dot__hit {
    cursor: pointer;
    stroke: none;
    stroke-width: 0;
  }

  .eval-step-hover-list {
    @apply m-0 grid items-baseline gap-x-3 gap-y-0.5 whitespace-nowrap;
    grid-template-columns: auto minmax(0, auto);
  }

  .eval-step-hover-list dt {
    @apply inline-flex items-center gap-1.5;
    color: var(--color-subtle);
  }

  .eval-step-hover-list--multi dt {
    color: var(--color-base-content);
  }

  .eval-step-hover-list__name {
    max-width: 13rem;
    overflow: hidden;
    text-overflow: ellipsis;
  }

  .eval-step-hover-list dd {
    @apply m-0 inline-flex items-center justify-end gap-1.5 font-normal tabular-nums text-base-content;
  }

  .eval-step-hover-list__error {
    color: var(--color-error);
  }

  .eval-dot {
    @apply size-2 shrink-0 rounded-full;
  }
</style>
