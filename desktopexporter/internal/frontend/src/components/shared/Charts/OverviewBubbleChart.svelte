<script module lang="ts">
  export type OverviewLegendGroup = {
    key: string
    label: string
    color: string
    count: number
    colorIdentity?: string
  }
</script>

<script lang="ts" generics="T extends OverviewBubbleDatum">
  import { onDestroy, type Snippet } from 'svelte'
  import {
    layoutOverviewBubbles,
    resolveOverviewLegendClick,
    type OverviewBubbleDatum,
    type OverviewBubbleMode,
    type OverviewPlacedBubble,
  } from './overview-bubble-layout'
  import { formatChartAxisTime } from '@/features/metrics/Charts/chart-time-axis'
  import { resolveTimezoneName } from '@/utils/time'
  import { getTimeContextOptional } from '@/contexts/time-context.svelte'

  type Props = {
    items: readonly T[]
    mode?: OverviewBubbleMode
    legendGroups?: readonly OverviewLegendGroup[]
    height?: number
    startMs?: number | null
    endMs?: number | null
    yMin?: number
    yMax?: number
    formatYTick?: (value: number) => string
    categories?: readonly string[]
    ariaLabel?: string
    emptyMessage?: string
    filteredEmptyMessage?: string
    hiddenGroupKeys?: ReadonlySet<string>
    hoveredGroupKey?: string | null
    onHiddenGroupKeysChange?: (next: Set<string>) => void
    onHoverGroupChange?: (key: string | null) => void
    onZoomRange?: (startMs: number, endMs: number) => void
    onBubbleClick?: (datum: T) => void
    bubbleLabel?: (datum: T) => string
    bare?: boolean
    leading?: Snippet
    controls?: Snippet
    notice?: Snippet
    tooltip?: Snippet<[datum: T]>
  }

  const MIN_BRUSH_DRAG_PX = 4
  const DEFAULT_HEIGHT = 136
  const DEFAULT_WIDTH = 560
  const PAD_TOP_BEESWARM = 14
  const PAD_TOP_Y_AXIS = 24
  const PAD_BOTTOM_BEESWARM = 24
  const PAD_BOTTOM_Y_AXIS = 38
  const PAD_LEFT_BEESWARM = 24
  const PAD_LEFT_Y_AXIS = 72
  const PAD_LEFT_CATEGORICAL = 92
  const PAD_RIGHT = 24
  const TOOLTIP_OFFSET_PX = 12
  const TOOLTIP_MARGIN_PX = 8
  const AXIS_CORNER_RADIUS_PX = 12

  let {
    items,
    mode = 'beeswarm',
    legendGroups = [],
    height = DEFAULT_HEIGHT,
    startMs = null,
    endMs = null,
    yMin,
    yMax,
    formatYTick,
    categories,
    ariaLabel = 'Overview timeline',
    emptyMessage = 'No telemetry in this time range.',
    filteredEmptyMessage = 'No items match the active legend filters.',
    hiddenGroupKeys = $bindable<ReadonlySet<string>>(new Set()),
    hoveredGroupKey = $bindable<string | null>(null),
    onHiddenGroupKeysChange,
    onHoverGroupChange,
    onZoomRange,
    onBubbleClick,
    bubbleLabel,
    bare = false,
    leading,
    controls,
    notice,
    tooltip,
  }: Props = $props()

  const timeContext = getTimeContextOptional()
  const activeTimezone = $derived(timeContext?.tz ?? 'UTC')

  let plotWidth = $state(0)
  let svgEl = $state<SVGSVGElement | null>(null)
  let tooltipWidth = $state(240)
  let tooltipHeight = $state(96)
  let activeBubble = $state<OverviewPlacedBubble<T> | null>(null)
  let brushStartX = $state<number | null>(null)
  let brushEndX = $state<number | null>(null)
  let brushPointerId = $state<number | null>(null)
  let suppressBubbleClick = false

  const isBeeswarm = $derived(mode === 'beeswarm')
  const padTop = $derived(isBeeswarm ? PAD_TOP_BEESWARM : PAD_TOP_Y_AXIS)
  const padBottom = $derived(
    isBeeswarm ? PAD_BOTTOM_BEESWARM : PAD_BOTTOM_Y_AXIS
  )
  const padLeft = $derived(
    isBeeswarm
      ? PAD_LEFT_BEESWARM
      : mode === 'categorical'
        ? PAD_LEFT_CATEGORICAL
        : PAD_LEFT_Y_AXIS
  )
  const effectiveWidth = $derived(plotWidth > 0 ? plotWidth : DEFAULT_WIDTH)
  const innerWidth = $derived(Math.max(1, effectiveWidth - padLeft - PAD_RIGHT))
  const innerHeight = $derived(Math.max(1, height - padTop - padBottom))

  const categoryLanes = $derived.by(() => {
    if (mode !== 'categorical' || !categories || categories.length === 0) {
      return []
    }
    const bandHeight = innerHeight / categories.length
    return categories.map((label, idx) => ({
      label,
      y: padTop + (idx + 0.5) * bandHeight,
    }))
  })

  const visibleItems = $derived.by(() => {
    if (hiddenGroupKeys.size === 0) return items
    const next: T[] = []
    for (const item of items) {
      if (!hiddenGroupKeys.has(item.groupKey)) {
        next.push(item)
      }
    }
    return next
  })

  const timeDomain = $derived.by(() => {
    if (
      startMs !== null &&
      endMs !== null &&
      Number.isFinite(startMs) &&
      Number.isFinite(endMs) &&
      endMs > startMs
    ) {
      return { start: startMs, end: endMs }
    }
    let minMs = Infinity
    let maxMs = -Infinity
    for (const item of items) {
      if (item.timeMs < minMs) minMs = item.timeMs
      if (item.timeMs > maxMs) maxMs = item.timeMs
    }
    if (!Number.isFinite(minMs) || !Number.isFinite(maxMs)) {
      return null
    }
    if (minMs === maxMs) {
      return { start: minMs - 30_000, end: maxMs + 30_000 }
    }
    return { start: minMs, end: maxMs }
  })

  const placedBubbles = $derived.by(() => {
    if (!timeDomain || visibleItems.length === 0) return []
    return layoutOverviewBubbles(visibleItems, {
      mode,
      width: effectiveWidth,
      height,
      startMs: timeDomain.start,
      endMs: timeDomain.end,
      padTop,
      padBottom,
      padLeft,
      padRight: PAD_RIGHT,
      yMin,
      yMax,
      categories,
    })
  })

  const chartMaskID = $props.id()
  const errorRingMaskID = `${chartMaskID}-error-ring-mask`

  // Render larger bubbles first so smaller neighbours stay visible and clickable
  // on top. Error rings render in a separate masked layer behind all bubble
  // fills so a red ring never slices across another circle's fill.
  const stackedBubbles = $derived.by(() =>
    [...placedBubbles].sort((a, b) => {
      if (b.r !== a.r) return b.r - a.r
      return a.datum.id < b.datum.id ? -1 : a.datum.id > b.datum.id ? 1 : 0
    })
  )

  const errorRingBubbles = $derived(
    stackedBubbles.filter(bubble => bubble.datum.errorCount > 0)
  )

  const axisTicks = $derived.by(() => {
    if (!timeDomain) return []
    const tickCount = Math.max(2, Math.min(6, Math.floor(innerWidth / 110)))
    const span = timeDomain.end - timeDomain.start
    const dayMs = 24 * 60 * 60 * 1000
    const timeZone = resolveTimezoneName(activeTimezone)
    const multiDay = span >= dayMs
    const mediumSpan = multiDay && span < 3 * dayMs
    const formatTick = (ms: number) => {
      if (!multiDay) return formatChartAxisTime(ms, activeTimezone)
      const dateLabel = new Intl.DateTimeFormat('en', {
        month: 'short',
        day: 'numeric',
        timeZone,
      }).format(new Date(ms))
      if (!mediumSpan) return dateLabel
      const timeLabel = new Intl.DateTimeFormat('en', {
        hour: '2-digit',
        minute: '2-digit',
        hour12: false,
        timeZone,
      }).format(new Date(ms))
      return `${dateLabel} ${timeLabel}`
    }
    const ticks: {
      ms: number
      x: number
      label: string
      anchor: 'start' | 'middle' | 'end'
    }[] = []
    for (let i = 0; i < tickCount; i += 1) {
      const ratio = tickCount === 1 ? 0.5 : i / (tickCount - 1)
      const ms = timeDomain.start + span * ratio
      const x = padLeft + ratio * innerWidth
      const anchor =
        !isBeeswarm || mediumSpan
          ? i === 0
            ? 'start'
            : i === tickCount - 1
              ? 'end'
              : 'middle'
          : 'middle'
      ticks.push({
        ms,
        x,
        label: formatTick(ms),
        anchor,
      })
    }
    return ticks
  })

  const yAxisTicks = $derived.by(() => {
    if (mode !== 'continuous') return []
    const minVal = yMin !== undefined && Number.isFinite(yMin) ? yMin : 0
    const maxVal = yMax !== undefined && Number.isFinite(yMax) ? yMax : 1
    const span = maxVal - minVal
    const fmt = formatYTick ?? ((v: number) => v.toLocaleString())
    if (span <= 0) {
      return [
        { value: minVal, y: padTop + innerHeight / 2, label: fmt(minVal) },
      ]
    }
    const midVal = minVal + span / 2
    return [
      { value: maxVal, y: padTop, label: fmt(maxVal) },
      { value: midVal, y: padTop + innerHeight / 2, label: fmt(midVal) },
      { value: minVal, y: plotBottomY, label: fmt(minVal) },
    ]
  })

  const brushRect = $derived.by(() => {
    if (brushStartX === null || brushEndX === null) return null
    const x = Math.min(brushStartX, brushEndX)
    const width = Math.abs(brushEndX - brushStartX)
    if (width < 1) return null
    return { x, width }
  })

  const tooltipStyle = $derived.by(() => {
    if (!activeBubble || !svgEl) return null
    const rect = svgEl.getBoundingClientRect()
    const viewportWidth =
      typeof window === 'undefined' ? 1280 : window.innerWidth
    const viewportHeight =
      typeof window === 'undefined' ? 720 : window.innerHeight
    const scaleX = effectiveWidth > 0 ? rect.width / effectiveWidth : 1
    const scaleY = height > 0 ? rect.height / height : 1
    const anchorX = rect.left + activeBubble.cx * scaleX
    const anchorY = rect.top + activeBubble.cy * scaleY
    let left = anchorX + activeBubble.r + TOOLTIP_OFFSET_PX
    if (left + tooltipWidth + TOOLTIP_MARGIN_PX > viewportWidth) {
      left = anchorX - activeBubble.r - TOOLTIP_OFFSET_PX - tooltipWidth
    }
    left = Math.max(
      TOOLTIP_MARGIN_PX,
      Math.min(viewportWidth - tooltipWidth - TOOLTIP_MARGIN_PX, left)
    )
    let top = anchorY - tooltipHeight / 2
    top = Math.max(
      TOOLTIP_MARGIN_PX,
      Math.min(viewportHeight - tooltipHeight - TOOLTIP_MARGIN_PX, top)
    )
    return `left: ${Math.round(left)}px; top: ${Math.round(top)}px;`
  })

  function setHoveredGroup(key: string | null) {
    if (hoveredGroupKey === key) return
    hoveredGroupKey = key
    onHoverGroupChange?.(key)
  }

  function handleLegendClick(clickedKey: string, additive: boolean) {
    const keys: string[] = []
    for (const group of legendGroups) {
      keys.push(group.key)
    }
    const next = resolveOverviewLegendClick(keys, hiddenGroupKeys, clickedKey, {
      additive,
    })
    hiddenGroupKeys = next
    onHiddenGroupKeysChange?.(next)
  }

  function clientXToPlotX(clientX: number): number {
    if (!svgEl) return padLeft
    const rect = svgEl.getBoundingClientRect()
    const scaleX = rect.width > 0 ? effectiveWidth / rect.width : 1
    const raw = (clientX - rect.left) * scaleX
    return Math.max(padLeft, Math.min(padLeft + innerWidth, raw))
  }

  function plotXToMs(x: number): number {
    if (!timeDomain) return 0
    const ratio = (x - padLeft) / innerWidth
    const clamped = Math.max(0, Math.min(1, ratio))
    return timeDomain.start + clamped * (timeDomain.end - timeDomain.start)
  }

  function resetBrush() {
    brushStartX = null
    brushEndX = null
    brushPointerId = null
  }

  let clearSuppressClickTimer: ReturnType<typeof setTimeout> | null = null

  function clearSuppressClickTimeout() {
    if (clearSuppressClickTimer !== null) {
      clearTimeout(clearSuppressClickTimer)
      clearSuppressClickTimer = null
    }
  }

  function scheduleClearSuppressBubbleClick() {
    clearSuppressClickTimeout()
    clearSuppressClickTimer = setTimeout(() => {
      clearSuppressClickTimer = null
      suppressBubbleClick = false
    }, 0)
  }

  onDestroy(() => {
    clearSuppressClickTimeout()
  })

  function handleBrushPointerDown(event: PointerEvent) {
    if (!onZoomRange || !timeDomain || event.button !== 0) return
    clearSuppressClickTimeout()
    const x = clientXToPlotX(event.clientX)
    brushStartX = x
    brushEndX = x
    brushPointerId = event.pointerId
    suppressBubbleClick = false
    activeBubble = null
    const target = event.currentTarget
    if (target instanceof Element && 'setPointerCapture' in target) {
      try {
        target.setPointerCapture(event.pointerId)
      } catch {
        // Ignore pointer capture failures in synthetic environments.
      }
    }
  }

  function handleBrushPointerMove(event: PointerEvent) {
    if (brushPointerId === null || event.pointerId !== brushPointerId) return
    brushEndX = clientXToPlotX(event.clientX)
    if (
      brushStartX !== null &&
      Math.abs(brushEndX - brushStartX) >= MIN_BRUSH_DRAG_PX
    ) {
      suppressBubbleClick = true
    }
  }

  function handleBrushPointerUp(event: PointerEvent) {
    if (brushPointerId === null || event.pointerId !== brushPointerId) return
    const startX = brushStartX
    const endX = clientXToPlotX(event.clientX)
    resetBrush()
    if (startX === null || !onZoomRange || !timeDomain) {
      scheduleClearSuppressBubbleClick()
      return
    }
    const dragDistance = Math.abs(endX - startX)
    if (dragDistance < MIN_BRUSH_DRAG_PX) {
      scheduleClearSuppressBubbleClick()
      return
    }
    suppressBubbleClick = true
    scheduleClearSuppressBubbleClick()
    const rawStart = Math.floor(plotXToMs(Math.min(startX, endX)))
    const rawEnd = Math.ceil(plotXToMs(Math.max(startX, endX)))
    if (rawEnd > rawStart) {
      onZoomRange(rawStart, rawEnd)
    }
  }

  function handleBrushPointerCancel(event: PointerEvent) {
    if (brushPointerId === null || event.pointerId !== brushPointerId) return
    resetBrush()
    scheduleClearSuppressBubbleClick()
  }

  function handleBubbleEnter(bubble: OverviewPlacedBubble<T>) {
    if (brushPointerId !== null) return
    activeBubble = bubble
    setHoveredGroup(bubble.datum.groupKey)
  }

  function handleBubbleLeave(bubble: OverviewPlacedBubble<T>) {
    if (activeBubble?.datum.id === bubble.datum.id) {
      activeBubble = null
    }
    if (hoveredGroupKey === bubble.datum.groupKey) {
      setHoveredGroup(null)
    }
  }

  function handleBubbleActivate(datum: T) {
    if (suppressBubbleClick) {
      suppressBubbleClick = false
      return
    }
    onBubbleClick?.(datum)
  }

  function defaultBubbleLabel(datum: T): string {
    const timeLabel = formatChartAxisTime(datum.timeMs, activeTimezone)
    const errText = datum.errorCount > 0 ? `, ${datum.errorCount} errors` : ''
    return `${datum.groupLabel} at ${timeLabel}: ${datum.count}${errText}`
  }

  const centerLineY = $derived(padTop + innerHeight / 2)
  const plotBottomY = $derived(padTop + innerHeight)
  const axisStartX = $derived(isBeeswarm ? 0 : padLeft)
  const brushSurfaceWidth = $derived(isBeeswarm ? effectiveWidth : innerWidth)
  const axisCornerRadius = $derived(
    !isBeeswarm
      ? Math.min(AXIS_CORNER_RADIUS_PX, innerWidth / 2, innerHeight / 2)
      : 0
  )
  const axisFramePath = $derived(
    !isBeeswarm
      ? axisCornerRadius > 0
        ? `M ${padLeft} ${padTop} L ${padLeft} ${plotBottomY - axisCornerRadius} A ${axisCornerRadius} ${axisCornerRadius} 0 0 0 ${padLeft + axisCornerRadius} ${plotBottomY} L ${effectiveWidth} ${plotBottomY}`
        : `M ${padLeft} ${padTop} L ${padLeft} ${plotBottomY} L ${effectiveWidth} ${plotBottomY}`
      : ''
  )

  function horizontalGridStartX(y: number): number {
    if (
      isBeeswarm ||
      axisCornerRadius <= 0 ||
      y <= plotBottomY - axisCornerRadius
    ) {
      return padLeft
    }
    const dy = y - (plotBottomY - axisCornerRadius)
    return (
      padLeft +
      axisCornerRadius -
      Math.sqrt(Math.max(0, axisCornerRadius * axisCornerRadius - dy * dy))
    )
  }

  function verticalGridEndY(x: number): number {
    if (
      isBeeswarm ||
      axisCornerRadius <= 0 ||
      x >= padLeft + axisCornerRadius
    ) {
      return plotBottomY
    }
    const dx = padLeft + axisCornerRadius - x
    return (
      plotBottomY -
      axisCornerRadius +
      Math.sqrt(Math.max(0, axisCornerRadius * axisCornerRadius - dx * dx))
    )
  }
</script>

<section class="overview-bubble" aria-label={ariaLabel}>
  <div class="overview-bubble__card" class:overview-bubble__card--bare={bare}>
    {#if leading}
      <div class="overview-bubble__leading">
        {@render leading()}
      </div>
    {/if}

    <div class="overview-bubble__main">
      {#if notice}
        <div class="overview-bubble__notice">
          {@render notice()}
        </div>
      {/if}
      {#if legendGroups.length > 0 || controls}
        <div class="overview-bubble__header">
          {#if legendGroups.length > 0}
            <div
              class="overview-bubble__legend"
              role="group"
              aria-label="Series legend"
            >
              {#each legendGroups as group (group.key)}
                {@const isVisible = !hiddenGroupKeys.has(group.key)}
                <button
                  type="button"
                  class="overview-bubble__legend-item"
                  class:overview-bubble__legend-item--hidden={!isVisible}
                  aria-pressed={isVisible}
                  onmouseenter={() => setHoveredGroup(group.key)}
                  onmouseleave={() => {
                    if (hoveredGroupKey === group.key) setHoveredGroup(null)
                  }}
                  onfocus={() => setHoveredGroup(group.key)}
                  onblur={() => {
                    if (hoveredGroupKey === group.key) setHoveredGroup(null)
                  }}
                  onclick={event =>
                    handleLegendClick(
                      group.key,
                      event.metaKey || event.ctrlKey
                    )}
                >
                  <span
                    class="overview-bubble__legend-dot"
                    style:background-color={group.color}
                    aria-hidden="true"
                  ></span>
                  <span class="overview-bubble__legend-label">
                    {group.label}
                  </span>
                  <span class="badge-count overview-bubble__legend-count">
                    [{group.count.toLocaleString()}]
                  </span>
                </button>
              {/each}
            </div>
          {/if}

          {#if controls}
            <div class="overview-bubble__controls">
              {@render controls()}
            </div>
          {/if}
        </div>
      {/if}

      {#if placedBubbles.length > 0 || !notice}
        <div class="overview-bubble__plot-wrap" bind:clientWidth={plotWidth}>
          {#if placedBubbles.length === 0}
            <div class="overview-bubble__empty" style:min-height="{height}px">
              <p class="text-sm text-subtle">
                {items.length > 0 ? filteredEmptyMessage : emptyMessage}
              </p>
            </div>
          {:else}
            <svg
              bind:this={svgEl}
              class="overview-bubble__svg"
              class:overview-bubble__svg--brushable={Boolean(onZoomRange)}
              width="100%"
              {height}
              viewBox={`0 0 ${effectiveWidth} ${height}`}
              role="group"
              aria-label={ariaLabel}
            >
              <g class="overview-bubble__grid" aria-hidden="true">
                {#if isBeeswarm}
                  <line
                    x1={0}
                    x2={effectiveWidth}
                    y1={centerLineY}
                    y2={centerLineY}
                    class="overview-bubble__grid-line"
                  />
                {/if}
                {#if mode === 'continuous'}
                  {#each yAxisTicks as tick (tick.y)}
                    {#if tick.y < plotBottomY - 0.5}
                      <line
                        x1={horizontalGridStartX(tick.y)}
                        x2={effectiveWidth}
                        y1={tick.y}
                        y2={tick.y}
                        class="overview-bubble__grid-line overview-bubble__grid-line--horizontal"
                      />
                    {/if}
                  {/each}
                {/if}
                {#each categoryLanes as lane (lane.label)}
                  <line
                    x1={horizontalGridStartX(lane.y)}
                    x2={effectiveWidth}
                    y1={lane.y}
                    y2={lane.y}
                    class="overview-bubble__grid-line overview-bubble__grid-line--lane"
                  />
                {/each}
                {#if isBeeswarm}
                  <line
                    x1={axisStartX}
                    x2={effectiveWidth}
                    y1={plotBottomY}
                    y2={plotBottomY}
                    class="overview-bubble__grid-line"
                  />
                {:else}
                  <path d={axisFramePath} class="overview-bubble__axis-frame" />
                {/if}
                {#each axisTicks as tick (tick.ms)}
                  {#if isBeeswarm || tick.x > padLeft + 0.5}
                    <line
                      x1={tick.x}
                      x2={tick.x}
                      y1={padTop}
                      y2={verticalGridEndY(tick.x)}
                      class="overview-bubble__grid-line overview-bubble__grid-line--vertical"
                    />
                  {/if}
                {/each}
              </g>

              <!-- Horizontal drag-to-zoom complements keyboard-focusable bubbles and the time picker. -->
              <!-- svelte-ignore a11y_no_static_element_interactions -->
              <rect
                x={axisStartX}
                y={padTop}
                width={brushSurfaceWidth}
                height={innerHeight}
                fill="transparent"
                stroke="none"
                class="overview-bubble__brush-surface"
                onpointerdown={handleBrushPointerDown}
                onpointermove={handleBrushPointerMove}
                onpointerup={handleBrushPointerUp}
                onpointercancel={handleBrushPointerCancel}
              />

              {#if brushRect}
                <rect
                  x={brushRect.x}
                  y={padTop}
                  width={brushRect.width}
                  height={innerHeight}
                  class="overview-bubble__brush-range"
                  pointer-events="none"
                />
              {/if}

              {#if errorRingBubbles.length > 0}
                <defs>
                  <mask
                    id={errorRingMaskID}
                    maskUnits="userSpaceOnUse"
                    x={0}
                    y={0}
                    width={effectiveWidth}
                    {height}
                    style="mask-type: luminance"
                  >
                    <rect
                      x={0}
                      y={0}
                      width={effectiveWidth}
                      {height}
                      fill="white"
                    />
                    {#each stackedBubbles as bubble (bubble.datum.id)}
                      <circle
                        cx={bubble.cx}
                        cy={bubble.cy}
                        r={bubble.datum.errorCount > 0
                          ? bubble.r + 1.5
                          : bubble.r + 1}
                        fill="black"
                      />
                    {/each}
                  </mask>
                </defs>
                <g
                  class="overview-bubble__error-rings"
                  mask={`url(#${errorRingMaskID})`}
                  aria-hidden="true"
                >
                  {#each errorRingBubbles as bubble (bubble.datum.id)}
                    {@const isActive =
                      activeBubble?.datum.id === bubble.datum.id}
                    {@const isDimmed =
                      hoveredGroupKey !== null &&
                      bubble.datum.groupKey !== hoveredGroupKey &&
                      !isActive}
                    <circle
                      cx={bubble.cx}
                      cy={bubble.cy}
                      r={bubble.r + 3.5}
                      fill="none"
                      stroke="var(--color-error)"
                      stroke-width="1.75"
                      class="overview-bubble__error-ring"
                      class:overview-bubble__node--dimmed={isDimmed}
                      data-error-ring-for={bubble.datum.id}
                    />
                  {/each}
                </g>
              {/if}

              <g class="overview-bubble__bubbles">
                {#each stackedBubbles as bubble (bubble.datum.id)}
                  {@const isActive = activeBubble?.datum.id === bubble.datum.id}
                  {@const isDimmed =
                    hoveredGroupKey !== null &&
                    bubble.datum.groupKey !== hoveredGroupKey &&
                    !isActive}
                  {@const hasError = bubble.datum.errorCount > 0}
                  <g
                    class="overview-bubble__node"
                    class:overview-bubble__node--dimmed={isDimmed}
                    role="button"
                    tabindex="0"
                    aria-label={bubbleLabel
                      ? bubbleLabel(bubble.datum)
                      : defaultBubbleLabel(bubble.datum)}
                    data-bubble-id={bubble.datum.id}
                    data-group-key={bubble.datum.groupKey}
                    data-dimmed={isDimmed ? 'true' : undefined}
                    onmouseenter={() => handleBubbleEnter(bubble)}
                    onmouseleave={() => handleBubbleLeave(bubble)}
                    onfocus={() => handleBubbleEnter(bubble)}
                    onblur={() => handleBubbleLeave(bubble)}
                    onclick={() => handleBubbleActivate(bubble.datum)}
                    onkeydown={event => {
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault()
                        onBubbleClick?.(bubble.datum)
                      }
                    }}
                  >
                    <circle
                      cx={bubble.cx}
                      cy={bubble.cy}
                      r={Math.max(bubble.r + 4, 12)}
                      fill="transparent"
                      stroke="none"
                      class="overview-bubble__hit"
                    />
                    <circle
                      cx={bubble.cx}
                      cy={bubble.cy}
                      r={bubble.r}
                      fill={bubble.datum.color}
                      fill-opacity={isActive ? 1 : 0.9}
                      stroke={hasError
                        ? isActive
                          ? 'var(--color-base-content)'
                          : 'none'
                        : isActive
                          ? 'var(--color-base-content)'
                          : bare
                            ? 'none'
                            : 'var(--color-base-200)'}
                      stroke-width={hasError
                        ? isActive
                          ? 1.5
                          : 0
                        : isActive
                          ? 1.5
                          : bare
                            ? 0
                            : 1.5}
                      class="overview-bubble__circle"
                    />
                  </g>
                {/each}
              </g>

              {#if mode === 'continuous' && yAxisTicks.length > 0}
                <g class="overview-bubble__y-axis" aria-hidden="true">
                  {#each yAxisTicks as tick (tick.y)}
                    <text
                      x={padLeft - 8}
                      y={tick.y}
                      text-anchor="end"
                      dominant-baseline="central"
                      class="overview-bubble__tick-label overview-bubble__y-tick-label"
                    >
                      {tick.label}
                    </text>
                  {/each}
                </g>
              {/if}

              <g class="overview-bubble__axis" aria-hidden="true">
                {#each categoryLanes as lane (lane.label)}
                  <text
                    x={padLeft - 22}
                    y={lane.y}
                    text-anchor="end"
                    dominant-baseline="middle"
                    class="overview-bubble__category-label"
                  >
                    {lane.label}
                  </text>
                {/each}
                {#each axisTicks as tick (tick.ms)}
                  <text
                    x={tick.x}
                    y={height - 4}
                    text-anchor={tick.anchor}
                    class="overview-bubble__tick-label"
                  >
                    {tick.label}
                  </text>
                {/each}
              </g>
            </svg>
          {/if}
        </div>
      {/if}
    </div>
  </div>

  {#if activeBubble && tooltipStyle}
    <div
      class="chart-hover-card overview-bubble__tooltip"
      style={tooltipStyle}
      role="tooltip"
      bind:offsetWidth={tooltipWidth}
      bind:offsetHeight={tooltipHeight}
    >
      {#if tooltip}
        {@render tooltip(activeBubble.datum)}
      {:else}
        <div class="overview-bubble__tooltip-header">
          <span
            class="overview-bubble__legend-dot"
            style:background-color={activeBubble.datum.color}
            aria-hidden="true"
          ></span>
          <span>{activeBubble.datum.groupLabel}</span>
        </div>
        <div class="text-xs text-subtle tabular-nums">
          {formatChartAxisTime(activeBubble.datum.timeMs, activeTimezone)}
        </div>
        <div class="text-xs tabular-nums">
          {activeBubble.datum.count.toLocaleString()}
          {#if activeBubble.datum.errorCount > 0}
            <span class="text-error">
              {' '}· {activeBubble.datum.errorCount.toLocaleString()} err
            </span>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .overview-bubble {
    @apply relative w-full min-w-0;
    container-type: inline-size;
  }

  .overview-bubble__card {
    @apply flex w-full min-w-0 flex-wrap items-center rounded-xl bg-base-200;
    padding: var(--header-padding) var(--header-padding-inline);
    gap: 0.75rem 1.25rem;
  }

  .overview-bubble__card--bare {
    background-color: transparent;
    border-radius: 0;
    padding: 0.25rem var(--header-padding-inline);
  }

  .overview-bubble__leading {
    @apply shrink-0;
  }

  .overview-bubble__main {
    @apply flex min-w-0 flex-col;
    flex: 1 1 22rem;
    gap: 0.375rem;
  }

  .overview-bubble__notice {
    @apply w-full min-w-0;
  }

  .overview-bubble__header {
    @apply flex min-w-0 flex-wrap items-center justify-between;
    min-height: var(--pane-header-row-h);
    gap: 0.25rem 1rem;
  }

  .overview-bubble__legend {
    @apply flex min-w-0 flex-wrap items-center;
    gap: 0.125rem 0.625rem;
    margin-left: -0.375rem;
  }

  .overview-bubble__legend-item {
    @apply inline-flex min-w-0 max-w-full cursor-pointer items-center rounded-full border-0 bg-transparent text-left font-sans text-xs font-normal;
    column-gap: 0.375rem;
    color: var(--color-base-content);
    padding: 0.1875rem 0.375rem 0.1875rem 0.375rem;
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      opacity var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  @media (hover: hover) {
    .overview-bubble__legend-item:hover {
      background-color: var(--item-hover-bg);
    }
  }

  .overview-bubble__legend-item--hidden {
    opacity: 0.48;
  }

  .overview-bubble__legend-item:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: -1px;
  }

  .overview-bubble__legend-dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .overview-bubble__legend-label {
    @apply min-w-0 truncate text-left;
  }

  .overview-bubble__legend-count {
    @apply shrink-0 text-right text-xs tabular-nums;
  }

  .overview-bubble__controls {
    @apply ml-auto flex min-w-0 shrink-0 items-center;
    gap: 0.5rem;
  }

  .overview-bubble__plot-wrap {
    @apply relative w-full min-w-0;
  }

  .overview-bubble__empty {
    @apply flex items-center justify-center px-3 py-2 text-center;
  }

  .overview-bubble__svg {
    @apply block w-full select-none overflow-visible;
    touch-action: pan-y;
  }

  .overview-bubble__brush-surface {
    pointer-events: all;
  }

  .overview-bubble__svg--brushable .overview-bubble__brush-surface {
    cursor: crosshair;
  }

  .overview-bubble__axis-frame {
    fill: none;
    stroke: var(--color-muted);
    stroke-width: 1;
    pointer-events: none;
  }

  .overview-bubble__grid-line {
    stroke: color-mix(in srgb, var(--color-muted) 40%, transparent);
    stroke-width: 1;
    pointer-events: none;
  }

  .overview-bubble__grid-line--vertical,
  .overview-bubble__grid-line--horizontal {
    stroke: color-mix(in srgb, var(--color-muted) 24%, transparent);
  }

  .overview-bubble__grid-line--lane {
    stroke: color-mix(in srgb, var(--color-muted) 18%, transparent);
  }

  .overview-bubble__brush-range {
    fill: color-mix(in oklch, var(--color-primary) 12%, transparent);
    stroke: color-mix(in oklch, var(--color-primary) 72%, transparent);
    stroke-width: 1;
  }

  .overview-bubble__node {
    cursor: pointer;
    outline: none;
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .overview-bubble__node--dimmed {
    opacity: 0.32;
  }

  .overview-bubble__node:focus-visible .overview-bubble__circle {
    stroke: var(--color-primary);
    stroke-width: 2;
  }

  .overview-bubble__error-ring {
    pointer-events: none;
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .overview-bubble__circle {
    pointer-events: none;
    transition:
      fill-opacity var(--motion-feedback-duration) var(--motion-settle-easing),
      stroke var(--motion-feedback-duration) var(--motion-settle-easing);
  }

  .overview-bubble__tick-label,
  .overview-bubble__category-label {
    fill: var(--color-subtle);
    stroke: none;
    font-size: var(--text-base);
    font-weight: 400;
    font-variant-numeric: tabular-nums;
    pointer-events: none;
  }

  .overview-bubble__tooltip {
    position: fixed;
    z-index: 50;
    pointer-events: none;
  }

  .overview-bubble__tooltip-header {
    @apply flex items-center gap-1.5;
    margin-bottom: 0.2rem;
  }
</style>
