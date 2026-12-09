<script module lang="ts">
  function isFiniteStepNumber(
    value: number | string | Date | boolean | null | undefined
  ): value is number {
    return typeof value === 'number' && Number.isFinite(value)
  }
</script>

<script lang="ts">
  import {
    AreaChart,
    LineChart,
    Line,
    Spline,
    Tooltip,
    type ChartState,
  } from 'layerchart'
  import { scaleLinear } from 'd3-scale'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import MetricChartPlot, {
    axisValue,
  } from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import ChartKeyboardSurface from '@/features/metrics/Charts/ChartKeyboardSurface.svelte'
  import { measureChartAxisGutter } from '@/features/metrics/Charts/chart-axis-gutter'
  import {
    isChartActivationKey,
    lineCursorAt,
    lineCursorCommandForKey,
  } from '@/features/metrics/Charts/chart-keyboard-cursor'
  import { createLineChartKeyboardCursor } from '@/features/metrics/Charts/chart-keyboard-state.svelte'
  import { formatEvalCost } from '../eval-format'
  import type { EvalStepJumpRequest } from '../eval-steps'
  import {
    EVAL_STEP_CHART_METRIC_LABELS,
    buildEvalStepChartModel,
    buildStepChartTicks,
    formatStepAxisTokens,
    nearestStepChartPointAtPointer,
    type EvalStepChartGroupInput,
    type EvalStepChartMetric,
    type EvalStepChartPoint,
  } from './eval-step-chart'

  type Props = {
    groups: readonly EvalStepChartGroupInput[]
    resetKey?: string | number | object | null
    selectedStep?: {
      readonly groupKey: string
      readonly stepIndex: number
    } | null
    onSelectStep?: (jump: EvalStepJumpRequest) => void
  }

  type ChartContextRef = ChartState<EvalStepChartPoint>

  const FALLBACK_PADDING = {
    top: 22,
    right: 12,
    bottom: 24,
    left: 36,
  } as const

  const POINT_HIT_RADIUS_PX = 24
  const CHART_HEIGHT_PX = 176

  let {
    groups,
    resetKey = null,
    selectedStep = null,
    onSelectStep,
  }: Props = $props()

  const chartInstanceID = $props.id()
  const keyboardSurfaceID = `eval-step-chart-keyboard-${chartInstanceID}`
  let userMetric = $state<EvalStepChartMetric>('total')
  let lastResetKey = $state<string | number | object | null | undefined>(
    undefined
  )
  let yAxisInset = $state<number>(FALLBACK_PADDING.left)
  let chartContext = $state<ChartContextRef | undefined>(undefined)
  let hoveredLegendKey = $state<string | null>(null)
  let jumpSeq = 0

  $effect.pre(() => {
    if (resetKey !== lastResetKey) {
      lastResetKey = resetKey
      userMetric = 'total'
      hoveredLegendKey = null
    }
  })

  const xLinearScale = scaleLinear()
  const tooltipContext = { mode: 'bisect-x' } as const

  let model = $derived(buildEvalStepChartModel(groups, userMetric))

  let chartTitle = $derived(
    model.metric === 'cost' ? 'Cost per step' : 'Tokens per step'
  )

  let chartPadding = $derived({
    ...FALLBACK_PADDING,
    left: yAxisInset,
  })

  let visibleLineSeries = $derived(
    model.series.filter(series => series.points.length > 0)
  )

  let singleAreaSeries = $derived(
    visibleLineSeries[0]
      ? [
          {
            key: 'value',
            label: EVAL_STEP_CHART_METRIC_LABELS[model.metric],
            color: visibleLineSeries[0].color,
            value: 'value' as const,
          },
        ]
      : []
  )

  let multiLineSeries = $derived(
    visibleLineSeries.map(series => ({
      key: series.groupKey,
      label: series.label,
      color: series.color,
      data: [...series.points],
    }))
  )

  let xTickValues = $derived(buildStepChartTicks(model.maxStepCount))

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

  let chartXDomain = $derived<[number, number]>([
    model.xDomain[0],
    model.xDomain[1],
  ])

  let areaProps = $derived({
    fillOpacity: 0.22,
    line: {
      class: 'metric-series-line',
      strokeWidth: 1.75,
      'stroke-linecap': 'round' as const,
    },
  })

  let chartAxisProps = $derived({
    xAxis: {
      rule: false as const,
      ticks: xTickValues,
      format: (tick: number) => String(tick),
      tickLabelProps: { dy: 6, textAnchor: 'middle' as const },
    },
    yAxis: {
      ...axisValue(model.yAxisLabel),
      ticks: 3,
      format: (value: number) => (value === 0 ? '' : formatYTick(value)),
    },
  })

  let areaChartProps = $derived({
    ...chartAxisProps,
    area: areaProps,
  })

  // Keyboard navigation across plotted step points (same contract as MetricTimeSeriesChart).
  let keyboardLines = $derived(
    visibleLineSeries.map(series => ({
      key: series.groupKey,
      points: series.points.map(point => ({
        key: `${series.groupKey}:${encodeURIComponent(point.stepID)}`,
        timestampMs: point.stepOrder,
      })),
    }))
  )

  let initialKeyboardCursor = $derived.by(() => {
    if (!selectedStep) return null
    const series = visibleLineSeries.find(
      item => item.groupKey === selectedStep.groupKey
    )
    if (!series) return null
    const point = series.points.find(
      item => item.stepIndex === selectedStep.stepIndex
    )
    if (!point) return null
    return lineCursorAt(keyboardLines, {
      lineKey: series.groupKey,
      pointKey: `${series.groupKey}:${encodeURIComponent(point.stepID)}`,
      timestampMs: point.stepOrder,
      requireExact: true,
    })
  })

  const keyboardNavigation = createLineChartKeyboardCursor(
    () => keyboardLines,
    () => initialKeyboardCursor
  )

  let activeKeyboardCursor = $derived(keyboardNavigation.current)
  let keyboardFocused = $derived(keyboardNavigation.focused)

  let keyboardPoint = $derived.by((): EvalStepChartPoint | null => {
    const cursor = activeKeyboardCursor
    if (!cursor) return null
    const series = visibleLineSeries.find(
      item => item.groupKey === cursor.lineKey
    )
    return series?.points[cursor.pointIndex] ?? null
  })

  function pointValueSummary(point: EvalStepChartPoint): string {
    if (model.metric === 'cost') {
      return point.formattedCost
    }
    return point.formattedValue ? `${point.formattedValue} tokens` : ''
  }

  let keyboardReadout = $derived.by((): string => {
    const cursor = activeKeyboardCursor
    const point = keyboardPoint
    if (!cursor || !point) return ''
    const seriesPart =
      visibleLineSeries.length > 1 ? `, ${point.seriesLabel}` : ''
    const valPart = pointValueSummary(point)
    return `Step ${point.stepOrder} · ${point.stepName}${seriesPart}. ${valPart}.`
  })

  let keyboardShortcuts = [
    'ArrowLeft',
    'ArrowRight',
    'ArrowUp',
    'ArrowDown',
    'Home',
    'End',
    'Control+Home',
    'Control+End',
    'Meta+Home',
    'Meta+End',
    'Enter',
    'Space',
  ]

  let keyboardInstructions =
    'Use Left and Right to inspect steps. Use Up and Down to switch runs. Enter or Space selects the step.'

  function emitSelectPoint(point: EvalStepChartPoint) {
    onSelectStep?.({
      nonce: ++jumpSeq,
      runID: point.runID,
      caseID: point.caseID,
      resultID: point.resultID,
      startIndex: point.stepIndex,
      endIndex: point.stepIndex + 1,
    })
  }

  function handleChartKeyboard(event: KeyboardEvent) {
    const command = lineCursorCommandForKey(event)
    if (command) {
      event.preventDefault()
      event.stopPropagation()
      keyboardNavigation.move(command)
      return
    }
    if (isChartActivationKey(event.key) && keyboardPoint) {
      event.preventDefault()
      event.stopPropagation()
      emitSelectPoint(keyboardPoint)
    }
  }

  function pointerPlotCoords(
    event: MouseEvent,
    context: ChartContextRef
  ): { readonly x: number; readonly y: number } | null {
    const target = event.target
    if (!(target instanceof Element)) return null
    const root = target.closest('.lc-root-container')
    if (!root) return null
    const bounds = root.getBoundingClientRect()
    return {
      x: event.clientX - bounds.left - context.padding.left,
      y: event.clientY - bounds.top - context.padding.top,
    }
  }

  function lineKeyForEvent(event: MouseEvent): string | undefined {
    return event.target instanceof Element
      ? event.target.closest<SVGPathElement>('.metric-series-line')?.dataset
          .seriesKey
      : undefined
  }

  function resolvePointFromDatum(
    rawDatum:
      | EvalStepChartPoint
      | { readonly stepOrder?: number; readonly seriesKey?: string }
      | null
      | undefined,
    preferredSeriesKey?: string
  ): EvalStepChartPoint | null {
    if (!rawDatum) return null
    const order = rawDatum.stepOrder
    if (!isFiniteStepNumber(order)) return null
    const seriesKey =
      preferredSeriesKey ??
      ('seriesKey' in rawDatum && rawDatum.seriesKey
        ? rawDatum.seriesKey
        : undefined)
    if (seriesKey) {
      const matchedSeries = visibleLineSeries.find(
        series => series.groupKey === seriesKey
      )
      const pt = matchedSeries?.points.find(p => p.stepOrder === order)
      if (pt) return pt
    }
    for (const series of visibleLineSeries) {
      const pt = series.points.find(p => p.stepOrder === order)
      if (pt) return pt
    }
    return null
  }

  function handleAreaPointClick(
    event: MouseEvent,
    details: { readonly data: EvalStepChartPoint }
  ) {
    const pt = resolvePointFromDatum(details.data)
    if (pt) {
      event.stopPropagation()
      emitSelectPoint(pt)
    }
  }

  function handleLinePointClick(
    event: MouseEvent,
    details: {
      readonly data: { readonly x?: number; readonly stepOrder?: number }
      readonly series?: { readonly key: string }
      readonly point?: { readonly seriesKey?: string }
    }
  ) {
    const seriesKey = details.point?.seriesKey ?? details.series?.key
    const stepOrder = isFiniteStepNumber(details.data.stepOrder)
      ? details.data.stepOrder
      : isFiniteStepNumber(details.data.x)
        ? details.data.x
        : undefined
    if (stepOrder === undefined) return
    const pt = resolvePointFromDatum({ stepOrder }, seriesKey)
    if (pt) {
      event.stopPropagation()
      emitSelectPoint(pt)
    }
  }

  function handleChartTooltipClick(
    event: MouseEvent,
    detail: {
      readonly data:
        | EvalStepChartPoint
        | { readonly stepOrder?: number; readonly seriesKey?: string }
    }
  ) {
    const context = chartContext
    const lineKey = lineKeyForEvent(event)
    if (context) {
      const pointer = pointerPlotCoords(event, context)
      if (pointer) {
        const hit = nearestStepChartPointAtPointer(
          visibleLineSeries,
          pointer.x,
          pointer.y,
          value => context.xScale(value),
          value => context.yScale(value),
          lineKey
        )
        if (hit && hit.distance <= POINT_HIT_RADIUS_PX) {
          event.stopPropagation()
          emitSelectPoint(hit.point)
          return
        }
      }
    }
    const pt = resolvePointFromDatum(detail.data, lineKey)
    if (pt) {
      event.stopPropagation()
      emitSelectPoint(pt)
    }
  }

  function handlePlotClick(event: MouseEvent) {
    const context = chartContext
    if (!context) return
    const pointer = pointerPlotCoords(event, context)
    if (!pointer) return
    const xMin = Math.min(...context.xRange)
    const xMax = Math.max(...context.xRange)
    const yMin = Math.min(...context.yRange)
    const yMax = Math.max(...context.yRange)
    if (
      pointer.x < xMin ||
      pointer.x > xMax ||
      pointer.y < yMin ||
      pointer.y > yMax
    ) {
      return
    }
    const hit = nearestStepChartPointAtPointer(
      visibleLineSeries,
      pointer.x,
      pointer.y,
      value => context.xScale(value),
      value => context.yScale(value),
      lineKeyForEvent(event)
    )
    if (hit && hit.distance <= POINT_HIT_RADIUS_PX) {
      event.stopPropagation()
      emitSelectPoint(hit.point)
    }
  }

  let hoveredSeriesKey = $derived.by((): string | null => {
    if (hoveredLegendKey !== null) return hoveredLegendKey
    if (keyboardFocused && keyboardPoint) return keyboardPoint.groupKey
    return null
  })

  type HoverTooltipItem = {
    readonly key: string
    readonly label: string
    readonly color?: string
    readonly valueText: string
  }

  type HoverTooltipSummary = {
    readonly header: string
    readonly items: readonly HoverTooltipItem[]
  }

  function buildHoverSummaryForOrder(
    stepOrder: number,
    datum: EvalStepChartPoint | null
  ): HoverTooltipSummary | null {
    if (model.mode === 'area') {
      const point =
        datum && datum.stepOrder === stepOrder
          ? datum
          : (visibleLineSeries[0]?.points.find(
              p => p.stepOrder === stepOrder
            ) ?? null)
      if (!point) return null
      const header = `Step ${point.stepOrder} · ${point.stepName}`
      const items: HoverTooltipItem[] = []
      if (point.formattedTotalTokens) {
        items.push({
          key: 'total',
          label: 'Total',
          valueText: point.formattedTotalTokens,
        })
      }
      if (point.formattedInputTokens) {
        items.push({
          key: 'input',
          label: 'Input',
          valueText: point.formattedInputTokens,
        })
      }
      if (point.formattedOutputTokens) {
        items.push({
          key: 'output',
          label: 'Output',
          valueText: point.formattedOutputTokens,
        })
      }
      if (point.rawCacheTokens != null && point.rawCacheTokens > 0n) {
        items.push({
          key: 'cache',
          label: 'Cache',
          valueText: point.formattedCacheTokens,
        })
      }
      if (point.rawReasoningTokens != null && point.rawReasoningTokens > 0n) {
        items.push({
          key: 'reasoning',
          label: 'Reasoning',
          valueText: point.formattedReasoningTokens,
        })
      }
      if (point.formattedCost) {
        items.push({
          key: 'cost',
          label: 'Cost',
          valueText: point.formattedCost,
        })
      }
      if (items.length === 0) return null
      return { header, items }
    }

    const items: HoverTooltipItem[] = []
    let commonName: string | null = null
    let namesSame = true
    for (const series of visibleLineSeries) {
      const point = series.points.find(p => p.stepOrder === stepOrder)
      if (!point) continue
      if (commonName === null) commonName = point.stepName
      else if (commonName !== point.stepName) namesSame = false
      const valueText = point.formattedValue
      if (!valueText) continue
      items.push({
        key: series.groupKey,
        label: series.label,
        color: series.color,
        valueText,
      })
    }
    if (items.length === 0) return null
    const header =
      namesSame && commonName
        ? `Step ${stepOrder} · ${commonName}`
        : `Step ${stepOrder}`
    return { header, items }
  }
</script>

{#if model.hasAnyData && visibleLineSeries.length > 0}
  <div class="eval-step-metrics-bubble">
    <DetailBubble label={chartTitle} initialOpen={true}>
      {#snippet action()}
        {#if model.availableMetrics.length > 1}
          <div
            class="steps-filter-tabs"
            role="group"
            aria-label="Step chart metric"
          >
            {#each model.availableMetrics as metric (metric)}
              <button
                type="button"
                class="steps-filter-tab"
                aria-pressed={model.metric === metric}
                onclick={() => {
                  userMetric = metric
                }}
              >
                {EVAL_STEP_CHART_METRIC_LABELS[metric]}
              </button>
            {/each}
          </div>
        {/if}
      {/snippet}

      <div class="eval-step-chart">
        <!-- The separate ChartKeyboardSurface provides equivalent keyboard interaction. -->
        <!-- svelte-ignore a11y_click_events_have_key_events -->
        <!-- svelte-ignore a11y_no_static_element_interactions -->
        <div
          class="eval-step-chart__plot chart-keyboard-surface-host"
          style:height="{CHART_HEIGHT_PX}px"
          use:measureChartAxisGutter={left => {
            const next = Math.max(32, left)
            if (next !== yAxisInset) yAxisInset = next
          }}
          onclick={handlePlotClick}
        >
          <MetricChartPlot height={CHART_HEIGHT_PX} padding={chartPadding}>
            {#if model.mode === 'area'}
              <AreaChart
                bind:context={chartContext}
                data={model.areaData}
                x="stepOrder"
                y="value"
                xScale={xLinearScale}
                xDomain={chartXDomain}
                yNice
                padding={chartPadding}
                {tooltipContext}
                seriesLayout="overlap"
                series={singleAreaSeries}
                points={false}
                grid={false}
                rule={false}
                highlight={{ lines: true, points: true }}
                onPointClick={handleAreaPointClick}
                onTooltipClick={handleChartTooltipClick}
                props={areaChartProps}
              >
                {#snippet aboveMarks({ context })}
                  {@render pointMarkersAndCursor(context)}
                {/snippet}
                {#snippet tooltip({ context })}
                  {@render hoverTooltipCard(context)}
                {/snippet}
              </AreaChart>
            {:else}
              <LineChart
                bind:context={chartContext}
                x="stepOrder"
                y="value"
                xScale={xLinearScale}
                xDomain={[model.xDomain[0], model.xDomain[1]]}
                yNice
                padding={chartPadding}
                {tooltipContext}
                series={multiLineSeries}
                points={false}
                grid={false}
                rule={false}
                highlight={{ lines: true, points: true }}
                onPointClick={handleLinePointClick}
                onTooltipClick={handleChartTooltipClick}
                props={chartAxisProps}
              >
                {#snippet marks()}
                  {#each multiLineSeries as series (series.key)}
                    {@const lineEmphasized = hoveredSeriesKey === series.key}
                    <Spline
                      seriesKey={series.key}
                      stroke={series.color}
                      strokeWidth={lineEmphasized ? 2.5 : 1.75}
                      stroke-linecap="round"
                      class="metric-series-line"
                      data-series-key={series.key}
                      style="--metric-series-line-opacity: {hoveredSeriesKey &&
                      !lineEmphasized
                        ? 0.35
                        : 0.9}"
                    />
                  {/each}
                {/snippet}
                {#snippet aboveMarks({ context })}
                  {@render pointMarkersAndCursor(context)}
                {/snippet}
                {#snippet tooltip({ context })}
                  {@render hoverTooltipCard(context)}
                {/snippet}
              </LineChart>
            {/if}
          </MetricChartPlot>
          <ChartKeyboardSurface
            id={keyboardSurfaceID}
            label={`${chartTitle} chart`}
            roleDescription="interactive step metrics chart"
            instructions={keyboardInstructions}
            readout={keyboardReadout}
            shortcuts={keyboardShortcuts}
            onKeydown={handleChartKeyboard}
            onFocusChange={focused => keyboardNavigation.setFocused(focused)}
          />
        </div>

        {#if model.mode === 'multi-line' && visibleLineSeries.length > 0}
          <ul class="eval-step-chart__compare-legend" aria-label="Runs">
            {#each visibleLineSeries as series (series.groupKey)}
              {@const emphasized = hoveredSeriesKey === series.groupKey}
              <li
                class="eval-step-chart__compare-row"
                class:eval-step-chart__compare-row--dimmed={hoveredSeriesKey !==
                  null && !emphasized}
                onmouseenter={() => {
                  hoveredLegendKey = series.groupKey
                }}
                onmouseleave={() => {
                  if (hoveredLegendKey === series.groupKey) {
                    hoveredLegendKey = null
                  }
                }}
              >
                <span class="eval-step-chart__compare-left">
                  <span
                    class="eval-step-chart__legend-dot"
                    style:background-color={series.color}
                    aria-hidden="true"
                  ></span>
                  <span class="truncate text-base-content" title={series.label}>
                    {series.rawName}
                  </span>
                  {#if series.isBase}
                    <span class="shrink-0 text-secondary">· base</span>
                  {/if}
                </span>
                {#if series.modelLabel}
                  <span
                    class="eval-step-chart__compare-model"
                    title={series.modelLabel}
                  >
                    {series.modelLabel}
                  </span>
                {:else if series.endValueText}
                  <span class="eval-step-chart__compare-val">
                    {series.endValueText}
                  </span>
                {/if}
              </li>
            {/each}
          </ul>
        {/if}
      </div>
    </DetailBubble>
  </div>
{/if}

{#snippet pointMarkersAndCursor(context: ChartContextRef)}
  {@const yTop = context.yRange[1]}
  {@const yBot = context.yRange[0]}
  {#each visibleLineSeries as series (series.groupKey)}
    {#if series.points.length === 1}
      {@const onlyPoint = series.points[0]!}
      {@const alreadySelected =
        selectedStep !== null &&
        selectedStep.groupKey === series.groupKey &&
        selectedStep.stepIndex === onlyPoint.stepIndex}
      {@const alreadyKeyboard =
        keyboardFocused &&
        keyboardPoint !== null &&
        keyboardPoint.groupKey === series.groupKey &&
        keyboardPoint.stepIndex === onlyPoint.stepIndex}
      {#if !alreadySelected && !alreadyKeyboard}
        {@const cx = context.xScale(onlyPoint.stepOrder)}
        {@const cy = context.yScale(onlyPoint.value)}
        {#if Number.isFinite(cx) && Number.isFinite(cy)}
          <circle
            {cx}
            {cy}
            r="3.5"
            fill={series.color}
            class="eval-step-chart__single-point"
            data-step-point={`${onlyPoint.runID}:${onlyPoint.stepID}`}
            aria-hidden="true"
          />
        {/if}
      {/if}
    {/if}
  {/each}
  {#if selectedStep !== null}
    {#each visibleLineSeries as series (series.groupKey)}
      {#if series.groupKey === selectedStep.groupKey}
        {@const selectedPoint = series.points.find(
          p => p.stepIndex === selectedStep.stepIndex
        )}
        {#if selectedPoint}
          {@const cx = context.xScale(selectedPoint.stepOrder)}
          {@const cy = context.yScale(selectedPoint.value)}
          {#if Number.isFinite(cx) && Number.isFinite(cy)}
            <g class="selection-overlay" aria-hidden="true">
              <circle {cx} {cy} r="6.5" class="selection-dot-halo" />
              <circle
                {cx}
                {cy}
                r="4.5"
                fill={series.color}
                class="selection-dot selection-dot--selected"
                data-step-point={`${selectedPoint.runID}:${selectedPoint.stepID}`}
              />
            </g>
          {/if}
        {/if}
      {/if}
    {/each}
  {/if}
  {#if keyboardFocused && keyboardPoint}
    {@const kx = context.xScale(keyboardPoint.stepOrder)}
    {@const ky = context.yScale(keyboardPoint.value)}
    {#if Number.isFinite(kx) && Number.isFinite(ky)}
      <g class="chart-keyboard-cursor" aria-hidden="true">
        <Line
          x1={kx}
          x2={kx}
          y1={yTop}
          y2={yBot}
          class="chart-keyboard-cursor-rule"
        />
        <circle
          cx={kx}
          cy={ky}
          r="5.5"
          fill={keyboardPoint.color}
          class="chart-keyboard-cursor-point"
        />
      </g>
    {/if}
  {/if}
{/snippet}

{#snippet hoverTooltipCard(context: ChartContextRef)}
  {@const rawDatum = context.tooltip.data}
  {@const xVal = rawDatum ? context.x(rawDatum) : undefined}
  {@const stepOrder = isFiniteStepNumber(xVal) ? Math.round(xVal) : null}
  {@const summary =
    stepOrder !== null ? buildHoverSummaryForOrder(stepOrder, rawDatum) : null}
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

<style lang="postcss">
  @reference "../../../app.css";

  .eval-step-metrics-bubble {
    @apply min-w-0;
  }

  .steps-filter-tabs {
    @apply inline-flex items-center gap-1;
  }

  .steps-filter-tab {
    @apply inline-flex h-6 min-h-6 cursor-pointer items-center justify-center rounded-md border-0 px-2 text-xs font-normal tabular-nums whitespace-nowrap;
    color: var(--color-subtle);
  }

  .steps-filter-tab:hover {
    background: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .steps-filter-tab[aria-pressed='true'] {
    background: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  .eval-step-chart {
    @apply flex min-w-0 flex-col gap-2 pt-1 pb-2;
    padding-inline: var(--pane-inline-inset);
  }

  .eval-step-chart__plot {
    @apply relative min-w-0 w-full cursor-pointer;
  }

  .eval-step-chart :global(.metric-series-line) {
    stroke-linecap: round;
    stroke-linejoin: round;
  }

  .eval-step-chart__compare-legend {
    @apply m-0 flex list-none flex-col gap-0.5 p-0 pt-1;
  }

  .eval-step-chart__compare-row {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: baseline;
    column-gap: 0.75rem;
    min-height: 1.375rem;
    padding: 0.125rem 0.25rem;
    border-radius: 0.375rem;
    font-size: 0.75rem;
  }

  .eval-step-chart__compare-row:hover {
    background: var(--item-hover-bg);
  }

  .eval-step-chart__compare-row--dimmed :global(.text-base-content),
  .eval-step-chart__compare-row--dimmed :global(.text-secondary) {
    color: var(--color-subtle);
  }

  .eval-step-chart__compare-row--dimmed .eval-step-chart__legend-dot {
    opacity: 0.5;
  }

  .eval-step-chart__compare-left {
    @apply flex min-w-0 items-center gap-2;
  }

  .eval-step-chart__compare-model {
    @apply min-w-0 max-w-44 truncate text-right text-subtle;
  }

  .eval-step-chart__compare-val {
    @apply shrink-0 text-right tabular-nums text-subtle;
  }

  .eval-step-chart__legend-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .eval-step-chart__single-point {
    pointer-events: none;
  }
</style>
