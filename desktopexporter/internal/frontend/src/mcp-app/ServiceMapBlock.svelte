<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { Chart, Svg, type ChartState } from 'layerchart'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BarChartHorizontalIcon,
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    CenterFocusIcon,
    ChartHistogramIcon,
    Structure01Icon,
    Structure04Icon,
  } from '@hugeicons/core-free-icons'
  import { LogIcon } from '@/icons'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import ServiceMapLayout from '@/features/home/Map/ServiceMapLayout.svelte'
  import {
    connectionIdentity,
    graphServices,
    partitionServicesByConnections,
    SERVICE_MAP_ARROW_PATH,
    SERVICE_MAP_ARROW_REF_X,
    SERVICE_MAP_ARROW_REF_Y,
    SERVICE_MAP_ARROW_SIZE,
    SERVICE_MAP_ARROW_STROKE_WIDTH,
    SERVICE_MAP_ARROW_VIEWBOX,
    SERVICE_PILL_HEIGHT,
    SERVICE_PILL_WIDTH,
    type ServicePoint,
  } from '@/features/home/Map/service-map'
  import {
    serviceIdentity,
    type ServiceConnection,
    type ServiceSummary,
  } from '@/services/discovery/discovery-types'
  import { themeSignal } from '@/state/theme.svelte'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import type {
    ServiceMapBlockData,
    ServiceMapOrientation,
    ServiceMapOverlay,
  } from './types'

  type LocalSelection =
    | { kind: 'service'; service: ServiceSummary }
    | { kind: 'connection'; connection: ServiceConnection }

  type Props = {
    blockId: string
    data: ServiceMapBlockData
    overlay?: ServiceMapOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  const ORIENTATION_OPTIONS: readonly {
    readonly id: ServiceMapOrientation
    readonly label: string
    readonly icon: typeof Structure04Icon
  }[] = [
    { id: 'lr', label: 'Left to right', icon: Structure04Icon },
    { id: 'tb', label: 'Top to bottom', icon: Structure01Icon },
  ]

  let {
    blockId,
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onToggleAttachContext,
  }: Props = $props()

  const markerID = $props.id()
  const markerPrimaryID = `${markerID}-primary`
  const markerErrorID = `${markerID}-error`
  const edgeMaskID = `${markerID}-edge-mask`
  const EDGE_MASK_MARGIN = 2000
  const EDGE_MASK_PAD = 2

  function computeEdgeMaskBounds(positions: ReadonlyMap<string, ServicePoint>) {
    let minX = Infinity
    let minY = Infinity
    let maxX = -Infinity
    let maxY = -Infinity
    for (const point of positions.values()) {
      if (point.x < minX) minX = point.x
      if (point.y < minY) minY = point.y
      if (point.x > maxX) maxX = point.x
      if (point.y > maxY) maxY = point.y
    }
    if (!Number.isFinite(minX)) {
      return {
        x: -EDGE_MASK_MARGIN,
        y: -EDGE_MASK_MARGIN,
        width: EDGE_MASK_MARGIN * 2,
        height: EDGE_MASK_MARGIN * 2,
      }
    }
    return {
      x: minX - EDGE_MASK_MARGIN,
      y: minY - EDGE_MASK_MARGIN,
      width: maxX - minX + EDGE_MASK_MARGIN * 2,
      height: maxY - minY + EDGE_MASK_MARGIN * 2,
    }
  }

  let chart = $state<ChartState>()
  let layoutController = $state<ServiceMapLayout>()
  let orientationGroupEl = $state<HTMLDivElement | null>(null)
  let activeOrientation = $state<ServiceMapOrientation>('lr')
  let selected = $state.raw<LocalSelection | null>(null)
  let hoveredIdentity = $state<string | null>(null)
  let focusedEdgeKey = $state<string | null>(null)
  let viewRevision = $state(0)

  const nodes = $derived(graphServices(data.services, data.connections))
  const partitionedNodes = $derived(
    partitionServicesByConnections(nodes, data.connections)
  )
  const connectedNodes = $derived(partitionedNodes.connected)
  const standaloneNodes = $derived(partitionedNodes.standalone)
  const connectedNodeIds = $derived(
    new Set(connectedNodes.map(node => serviceIdentity(node)))
  )
  const hasConnectedGraph = $derived(connectedNodes.length > 0)
  const spotlightIdentity = $derived(
    hoveredIdentity && connectedNodeIds.has(hoveredIdentity)
      ? hoveredIdentity
      : null
  )
  const focusedEdge = $derived(
    focusedEdgeKey
      ? (data.connections.find(
          edge => connectionIdentity(edge) === focusedEdgeKey
        ) ?? null)
      : null
  )
  const hasSpotlight = $derived(
    spotlightIdentity !== null || focusedEdge !== null
  )
  const headerTitle = $derived(stackTitle || 'Service map')
  const mapContextKey = $derived(
    `service-map:${blockId}:${data.scopedService ?? ''}:${data.services.length}:${data.connections.length}`
  )
  const isMapAttached = $derived(attachedKeys.has(mapContextKey))

  const canvasHeightPx = $derived(
    connectedNodes.length > 8
      ? 380
      : connectedNodes.length > 4
        ? 300
        : connectedNodes.length > 2
          ? 210
          : 150
  )

  const connectedToSpotlight = $derived.by((): ReadonlySet<string> => {
    const out = new Set<string>()
    if (!spotlightIdentity) return out
    out.add(spotlightIdentity)
    for (const edge of data.connections) {
      const sourceID = serviceIdentity(edge.source)
      const targetID = serviceIdentity(edge.target)
      if (sourceID === spotlightIdentity || targetID === spotlightIdentity) {
        out.add(sourceID)
        out.add(targetID)
      }
    }
    return out
  })

  function displayServiceName(service: ServiceSummary): string {
    return service.serviceName || 'Unnamed service'
  }

  function fullServiceName(service: ServiceSummary): string {
    const name = displayServiceName(service)
    return service.serviceNamespace
      ? `${name} · ${service.serviceNamespace}`
      : name
  }

  function constrainView(view: { scale: number; translate: ServicePoint }) {
    return layoutController?.constrain(view) ?? view
  }

  function panView(x: number, y: number, deltaX: number, deltaY: number) {
    return constrainView({
      scale: chart?.transform.scale ?? 1,
      translate: { x: x + deltaX, y: y + deltaY },
    }).translate
  }

  function findFocusService(
    items: readonly ServiceSummary[],
    focus: string | undefined
  ): ServiceSummary | null {
    const trimmed = focus?.trim()
    if (!trimmed) return null
    const lower = trimmed.toLowerCase()
    for (const node of items) {
      if (serviceIdentity(node) === trimmed) return node
      if (node.serviceName.toLowerCase() === lower) return node
    }
    return null
  }

  $effect(() => {
    const current = data
    const nextOrientation = overlay?.orientation ?? 'lr'
    const focus = overlay?.focusService
    activeOrientation = nextOrientation
    hoveredIdentity = null
    focusedEdgeKey = null
    const match = findFocusService(
      graphServices(current.services, current.connections),
      focus
    )
    untrack(() => {
      if (match) {
        selected = { kind: 'service', service: match }
      } else {
        selected = null
      }
      viewRevision += 1
    })
  })

  function handleOrientationChange(next: ServiceMapOrientation) {
    if (next === activeOrientation) return
    activeOrientation = next
    viewRevision += 1
  }

  async function handleOrientationKeydown(event: KeyboardEvent) {
    const currentIndex = ORIENTATION_OPTIONS.findIndex(
      option => option.id === activeOrientation
    )
    const idx = currentIndex === -1 ? 0 : currentIndex
    let nextIndex = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (idx + 1) % ORIENTATION_OPTIONS.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex =
        (idx - 1 + ORIENTATION_OPTIONS.length) % ORIENTATION_OPTIONS.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = ORIENTATION_OPTIONS.length - 1
    } else {
      return
    }
    event.preventDefault()
    const next = ORIENTATION_OPTIONS[nextIndex]
    if (!next) return
    handleOrientationChange(next.id)
    await tick()
    const radios =
      orientationGroupEl?.querySelectorAll<HTMLButtonElement>('[role="radio"]')
    radios?.[nextIndex]?.focus()
  }

  function handleSelectService(service: ServiceSummary) {
    const identity = serviceIdentity(service)
    if (
      selected?.kind === 'service' &&
      serviceIdentity(selected.service) === identity
    ) {
      selected = null
      return
    }
    selected = { kind: 'service', service }
  }

  function handleSelectConnection(edge: ServiceConnection) {
    const key = connectionIdentity(edge)
    if (
      selected?.kind === 'connection' &&
      connectionIdentity(selected.connection) === key
    ) {
      selected = null
      return
    }
    selected = { kind: 'connection', connection: edge }
  }

  function closeSelection() {
    selected = null
  }

  function panKey(event: KeyboardEvent) {
    const transform = chart?.transform
    if (!transform) return
    let x = 0
    let y = 0
    switch (event.key) {
      case 'ArrowLeft':
        x = -48
        break
      case 'ArrowRight':
        x = 48
        break
      case 'ArrowUp':
        y = -48
        break
      case 'ArrowDown':
        y = 48
        break
      default:
        return
    }
    event.preventDefault()
    transform.translate = constrainView({
      scale: transform.scale,
      translate: {
        x: transform.translate.x + x,
        y: transform.translate.y + y,
      },
    }).translate
  }

  const selectedContextItem = $derived.by(() => {
    if (!selected) return null
    if (selected.kind === 'service') {
      const s = selected.service
      const name = displayServiceName(s)
      const lines = [
        `Service: ${fullServiceName(s)}`,
        `Traces: ${s.traceCount}`,
        `Spans: ${s.spanCount}`,
        `Error spans: ${s.errorSpanCount}`,
        `Logs: ${s.logCount}`,
        `Error logs: ${s.errorLogCount}`,
        `Metrics: ${s.metricCount}`,
        `Data points: ${s.dataPointCount}`,
      ]
      return {
        key: `service:${blockId}:${serviceIdentity(s)}`,
        label: `${name} (service)`,
        text: lines.join('\n'),
      }
    }
    const edge = selected.connection
    const src = displayServiceName(edge.source)
    const dst = displayServiceName(edge.target)
    const lines = [
      `Connection: ${src} → ${dst}`,
      `Parent service: ${fullServiceName(edge.source)}`,
      `Child service: ${fullServiceName(edge.target)}`,
      `Parent-child spans: ${edge.spanCount}`,
      `Traces: ${edge.traceCount}`,
      `Error child spans: ${edge.errorSpanCount}`,
    ]
    return {
      key: `connection:${blockId}:${connectionIdentity(edge)}`,
      label: `${src} → ${dst}`,
      text: lines.join('\n'),
    }
  })

  function handleToggleMapAttach() {
    const lines = [
      headerTitle,
      `Observed span dependencies (${data.services.length} of ${data.totalServices} services, ${data.connections.length} connections)`,
    ]
    if (data.scopedService) {
      lines.push(`Scoped service: ${data.scopedService}`)
    }
    for (const edge of data.connections) {
      const src = displayServiceName(edge.source)
      const dst = displayServiceName(edge.target)
      lines.push(
        `${src} → ${dst}: ${edge.spanCount} parent-child spans, ${edge.traceCount} traces, ${edge.errorSpanCount} error child spans`
      )
    }
    onToggleAttachContext(mapContextKey, headerTitle, lines.join('\n'))
  }
</script>

{#snippet servicePill(node: ServiceSummary, inGraph: boolean)}
  {@const identity = serviceIdentity(node)}
  {@const chosen =
    selected?.kind === 'service' &&
    serviceIdentity(selected.service) === identity}
  {@const errorCount = node.errorSpanCount + node.errorLogCount}
  {@const focusedEdgeEndpoint =
    focusedEdge !== null &&
    (serviceIdentity(focusedEdge.source) === identity ||
      serviceIdentity(focusedEdge.target) === identity)}
  {@const nodeSpotlit =
    connectedToSpotlight.has(identity) || focusedEdgeEndpoint}
  {@const dimmed =
    hasSpotlight &&
    !nodeSpotlit &&
    !(
      selected?.kind === 'connection' &&
      (serviceIdentity(selected.connection.source) === identity ||
        serviceIdentity(selected.connection.target) === identity)
    )}
  {@const dotColor = traceServiceColor(
    node.serviceName,
    themeSignal.value,
    node.serviceColorKey
  )}
  {@const displayName = displayServiceName(node)}
  {@const fullName = fullServiceName(node)}
  <button
    type="button"
    class="service-pill"
    class:service-pill--standalone={!inGraph}
    class:service-pill--selected={chosen}
    class:service-pill--dimmed={dimmed}
    data-service-identity={identity}
    data-dimmed={dimmed ? 'true' : undefined}
    aria-pressed={chosen}
    aria-label={errorCount > 0
      ? `${fullName}, ${errorCount.toLocaleString()} errors`
      : fullName}
    title={fullName}
    onmouseenter={inGraph ? () => (hoveredIdentity = identity) : undefined}
    onmouseleave={inGraph
      ? () => {
          if (hoveredIdentity === identity) hoveredIdentity = null
        }
      : undefined}
    onfocus={inGraph ? () => (hoveredIdentity = identity) : undefined}
    onblur={inGraph
      ? () => {
          if (hoveredIdentity === identity) hoveredIdentity = null
        }
      : undefined}
    onclick={() => handleSelectService(node)}
    onkeydown={inGraph ? panKey : undefined}
  >
    <span
      class="mcp-service-map__dot"
      style:background-color={dotColor}
      aria-hidden="true"
    ></span>
    <span class="service-pill__name">{displayName}</span>
    {#if errorCount > 0}
      <span
        class="service-pill__error-dot"
        title={`${errorCount.toLocaleString()} errors`}
        aria-hidden="true"
      ></span>
    {/if}
  </button>
{/snippet}

{#snippet detailBubbleIcon()}
  <HugeiconsIcon
    icon={Structure04Icon}
    size={16}
    class="shrink-0 text-subtle"
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

<div class="mcp-service-map-block">
  <PaneHeader bare mode="title" title={headerTitle} ariaLabel="Service map">
    {#snippet metaLeft()}
      <span class="mcp-service-map__meta">
        <span class="mcp-service-map__subtitle">
          Observed span dependencies
        </span>
        {#if data.truncated}
          <span class="badge-count tabular-nums">
            [{data.services.length.toLocaleString()} of {data.totalServices.toLocaleString()}
            services]
          </span>
        {/if}
      </span>
    {/snippet}
    {#snippet metaRight()}
      {#if hasConnectedGraph}
        <div
          bind:this={orientationGroupEl}
          class="service-map-orientation"
          role="radiogroup"
          aria-label="Service map orientation"
          tabindex="-1"
          onkeydown={event => void handleOrientationKeydown(event)}
        >
          {#each ORIENTATION_OPTIONS as option (option.id)}
            {@const checked = activeOrientation === option.id}
            <button
              type="button"
              role="radio"
              class="service-map-orientation__option tooltip tooltip-bottom"
              aria-label={option.label}
              aria-checked={checked}
              tabindex={checked ? 0 : -1}
              data-tip={option.label}
              onclick={() => handleOrientationChange(option.id)}
            >
              <span class="flex shrink-0">
                <HugeiconsIcon
                  icon={option.icon}
                  size={15}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              </span>
            </button>
          {/each}
        </div>
        <button
          type="button"
          class="header-icon-button tooltip tooltip-bottom"
          aria-label="Fit service map view"
          data-tip="Fit view"
          onclick={() => (viewRevision += 1)}
        >
          <HugeiconsIcon
            icon={CenterFocusIcon}
            size={15}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      {/if}
      {#if canAttachContext}
        <button
          type="button"
          class="header-icon-button mcp-attach-btn tooltip tooltip-left"
          class:mcp-attach-btn--active={isMapAttached}
          aria-pressed={isMapAttached}
          aria-label={isMapAttached
            ? 'Remove service map from chat'
            : 'Add service map to chat'}
          data-tip={isMapAttached ? 'Remove from chat' : 'Add to chat'}
          onclick={handleToggleMapAttach}
        >
          <HugeiconsIcon
            icon={BubbleChatAddIcon}
            altIcon={BubbleChatDoneIcon}
            showAlt={isMapAttached}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      {/if}
    {/snippet}
  </PaneHeader>

  {#if hasConnectedGraph}
    <div class="mcp-service-map__canvas" style:height="{canvasHeightPx}px">
      <Chart
        padding={0}
        bind:context={chart}
        transform={{
          mode: 'canvas',
          scrollMode: 'translate',
          motion: 'none',
          constrain: constrainView,
          processTranslate: panView,
        }}
      >
        <Svg title="Service dependencies">
          {#snippet defs()}
            <marker
              id={markerID}
              viewBox={SERVICE_MAP_ARROW_VIEWBOX}
              refX={SERVICE_MAP_ARROW_REF_X}
              refY={SERVICE_MAP_ARROW_REF_Y}
              markerWidth={SERVICE_MAP_ARROW_SIZE}
              markerHeight={SERVICE_MAP_ARROW_SIZE}
              markerUnits="userSpaceOnUse"
              orient="auto-start-reverse"
            >
              <path
                d={SERVICE_MAP_ARROW_PATH}
                fill="none"
                stroke="var(--color-muted)"
                stroke-width={SERVICE_MAP_ARROW_STROKE_WIDTH}
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </marker>
            <marker
              id={markerPrimaryID}
              viewBox={SERVICE_MAP_ARROW_VIEWBOX}
              refX={SERVICE_MAP_ARROW_REF_X}
              refY={SERVICE_MAP_ARROW_REF_Y}
              markerWidth={SERVICE_MAP_ARROW_SIZE}
              markerHeight={SERVICE_MAP_ARROW_SIZE}
              markerUnits="userSpaceOnUse"
              orient="auto-start-reverse"
            >
              <path
                d={SERVICE_MAP_ARROW_PATH}
                fill="none"
                stroke="var(--color-primary)"
                stroke-width={SERVICE_MAP_ARROW_STROKE_WIDTH}
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </marker>
            <marker
              id={markerErrorID}
              viewBox={SERVICE_MAP_ARROW_VIEWBOX}
              refX={SERVICE_MAP_ARROW_REF_X}
              refY={SERVICE_MAP_ARROW_REF_Y}
              markerWidth={SERVICE_MAP_ARROW_SIZE}
              markerHeight={SERVICE_MAP_ARROW_SIZE}
              markerUnits="userSpaceOnUse"
              orient="auto-start-reverse"
            >
              <path
                d={SERVICE_MAP_ARROW_PATH}
                fill="none"
                stroke="var(--color-error)"
                stroke-width={SERVICE_MAP_ARROW_STROKE_WIDTH}
                stroke-linecap="round"
                stroke-linejoin="round"
              />
            </marker>
          {/snippet}
          <ServiceMapLayout
            bind:this={layoutController}
            services={connectedNodes}
            connections={data.connections}
            {viewRevision}
            orientation={activeOrientation}
          >
            {#snippet children({ positions, paths })}
              {@const maskBounds = computeEdgeMaskBounds(positions)}
              <defs>
                <mask
                  id={edgeMaskID}
                  maskUnits="userSpaceOnUse"
                  x={maskBounds.x}
                  y={maskBounds.y}
                  width={maskBounds.width}
                  height={maskBounds.height}
                  style="mask-type: luminance"
                  stroke="none"
                >
                  <rect
                    x={maskBounds.x}
                    y={maskBounds.y}
                    width={maskBounds.width}
                    height={maskBounds.height}
                    fill="white"
                    stroke="none"
                  />
                  {#each connectedNodes as node (serviceIdentity(node))}
                    {@const point = positions.get(serviceIdentity(node))}
                    {#if point}
                      <rect
                        x={point.x - SERVICE_PILL_WIDTH / 2 - EDGE_MASK_PAD}
                        y={point.y - SERVICE_PILL_HEIGHT / 2 - EDGE_MASK_PAD}
                        width={SERVICE_PILL_WIDTH + EDGE_MASK_PAD * 2}
                        height={SERVICE_PILL_HEIGHT + EDGE_MASK_PAD * 2}
                        rx={SERVICE_PILL_HEIGHT / 2 + EDGE_MASK_PAD}
                        ry={SERVICE_PILL_HEIGHT / 2 + EDGE_MASK_PAD}
                        fill="black"
                        stroke="none"
                      />
                    {/if}
                  {/each}
                </mask>
              </defs>
              <g class="service-map__edges" mask={`url(#${edgeMaskID})`}>
                {#each data.connections as edge (connectionIdentity(edge))}
                  {@const sourceID = serviceIdentity(edge.source)}
                  {@const targetID = serviceIdentity(edge.target)}
                  {@const edgeKey = connectionIdentity(edge)}
                  {@const chosen =
                    selected?.kind === 'connection' &&
                    connectionIdentity(selected.connection) === edgeKey}
                  {@const hasError = edge.errorSpanCount > 0}
                  {@const edgeFocused = focusedEdgeKey === edgeKey}
                  {@const spotlit =
                    edgeFocused ||
                    (spotlightIdentity !== null &&
                      (sourceID === spotlightIdentity ||
                        targetID === spotlightIdentity))}
                  {@const dimmed = hasSpotlight && !spotlit && !chosen}
                  {@const edgeColor = hasError
                    ? 'var(--color-error)'
                    : chosen || spotlit
                      ? 'var(--color-primary)'
                      : 'var(--color-muted)'}
                  {@const edgeMarker = hasError
                    ? markerErrorID
                    : chosen || spotlit
                      ? markerPrimaryID
                      : markerID}
                  {@const path = paths.get(edgeKey) ?? ''}
                  <g
                    class="service-map__edge"
                    class:service-map__edge--selected={chosen}
                    class:service-map__edge--dimmed={dimmed}
                    data-dimmed={dimmed ? 'true' : undefined}
                    data-edge-error={hasError ? 'true' : undefined}
                  >
                    <path
                      d={path}
                      fill="none"
                      stroke={edgeColor}
                      stroke-width={chosen || edgeFocused
                        ? 2
                        : hasError || spotlit
                          ? 1.5
                          : 1}
                      marker-end={`url(#${edgeMarker})`}
                    />
                    <path
                      class="service-map__edge-target"
                      d={path}
                      fill="none"
                      stroke="transparent"
                      stroke-width="16"
                      role="button"
                      tabindex="0"
                      aria-pressed={chosen}
                      aria-label={`${displayServiceName(edge.source)} → ${displayServiceName(edge.target)}: ${edge.spanCount.toLocaleString()} spans in ${edge.traceCount.toLocaleString()} traces${hasError ? `, ${edge.errorSpanCount.toLocaleString()} error spans` : ''}`}
                      onfocus={() => (focusedEdgeKey = edgeKey)}
                      onblur={() => {
                        if (focusedEdgeKey === edgeKey) focusedEdgeKey = null
                      }}
                      onclick={() => handleSelectConnection(edge)}
                      onkeydown={event => {
                        panKey(event)
                        if (event.key === 'Enter' || event.key === ' ') {
                          event.preventDefault()
                          handleSelectConnection(edge)
                        }
                      }}
                    >
                      <title>
                        {edge.spanCount.toLocaleString()} spans · {edge.traceCount.toLocaleString()}
                        traces{hasError
                          ? ` · ${edge.errorSpanCount.toLocaleString()} error spans`
                          : ''}
                      </title>
                    </path>
                  </g>
                {/each}
              </g>

              {#each connectedNodes as node (serviceIdentity(node))}
                {@const identity = serviceIdentity(node)}
                {@const point = positions.get(identity)}
                {#if point}
                  <foreignObject
                    x={point.x - SERVICE_PILL_WIDTH / 2}
                    y={point.y - SERVICE_PILL_HEIGHT / 2}
                    width={SERVICE_PILL_WIDTH}
                    height={SERVICE_PILL_HEIGHT}
                    overflow="visible"
                  >
                    {@render servicePill(node, true)}
                  </foreignObject>
                {/if}
              {/each}
            {/snippet}
          </ServiceMapLayout>
        </Svg>
      </Chart>
    </div>
  {/if}

  {#if nodes.length === 0}
    <p class="mcp-service-map__empty">No services observed.</p>
  {/if}

  {#if standaloneNodes.length > 0}
    <section
      class="mcp-service-map__standalone"
      aria-label="Standalone services"
    >
      <div class="mcp-service-map__shelf-header">
        <span>Standalone</span>
        <span class="badge-count tabular-nums">[{standaloneNodes.length}]</span>
      </div>
      <div class="mcp-service-map__shelf-pills">
        {#each standaloneNodes as node (serviceIdentity(node))}
          {@render servicePill(node, false)}
        {/each}
      </div>
    </section>
  {/if}

  {#if selected && selectedContextItem}
    <section
      class="mcp-service-map__detail"
      aria-label={selected.kind === 'service'
        ? 'Selected service details'
        : 'Selected connection details'}
    >
      <DetailBubble
        bare
        label={selected.kind === 'service' ? 'Service' : 'Connection'}
        icon={detailBubbleIcon}
      >
        {#snippet action()}
          <div
            class="header-icon-controls"
            role="group"
            aria-label={selected?.kind === 'service'
              ? 'Service actions'
              : 'Connection actions'}
          >
            {#if canAttachContext}
              {@const itemAttached = attachedKeys.has(selectedContextItem.key)}
              <button
                type="button"
                class="header-icon-button mcp-attach-btn tooltip tooltip-left"
                class:mcp-attach-btn--active={itemAttached}
                aria-pressed={itemAttached}
                aria-label={itemAttached
                  ? 'Remove selection from chat'
                  : 'Add selection to chat'}
                data-tip={itemAttached ? 'Remove from chat' : 'Add to chat'}
                onclick={() =>
                  onToggleAttachContext(
                    selectedContextItem.key,
                    selectedContextItem.label,
                    selectedContextItem.text
                  )}
              >
                <HugeiconsIcon
                  icon={BubbleChatAddIcon}
                  altIcon={BubbleChatDoneIcon}
                  showAlt={itemAttached}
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
              onclick={closeSelection}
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

        <div
          class="mcp-service-map__summary"
          aria-label={selected.kind === 'service'
            ? 'Service counts'
            : 'Connection counts'}
        >
          {#if selected.kind === 'service'}
            {@const s = selected.service}
            {@const dotColor = traceServiceColor(
              s.serviceName,
              themeSignal.value,
              s.serviceColorKey
            )}
            <div class="mcp-service-identity">
              <div class="mcp-service-identity__main">
                <span class="mcp-service-gutter">
                  <span
                    class="mcp-service-map__dot"
                    style:background-color={dotColor}
                    aria-hidden="true"
                  ></span>
                </span>
                <span class="text-card-title font-normal text-base-content">
                  {displayServiceName(s)}
                </span>
                {#if s.serviceNamespace}
                  <span class="text-sm text-subtle">
                    · {s.serviceNamespace}
                  </span>
                {/if}
              </div>
              {#if s.lastSeen && s.lastSeen !== '0' && /^\d+$/.test(s.lastSeen)}
                <div
                  class="mcp-service-identity__time shrink-0 text-sm text-subtle tabular-nums"
                >
                  <SignalDate
                    label="Last seen"
                    timestamp={BigInt(s.lastSeen)}
                  />
                </div>
              {/if}
            </div>

            <div class="mcp-service-signals">
              <HugeiconsIcon
                icon={BarChartHorizontalIcon}
                size={16}
                strokeWidth={1.5}
                class="shrink-0 text-subtle"
                aria-hidden="true"
              />
              <span class="min-w-0">
                <span
                  class={s.traceCount > 0 ? 'text-base-content' : 'text-subtle'}
                >
                  {s.traceCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {s.traceCount === 1 ? 'trace' : 'traces'} ·
                </span>{' '}
                <span
                  class={s.spanCount > 0 ? 'text-base-content' : 'text-subtle'}
                >
                  {s.spanCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {s.spanCount === 1 ? 'span' : 'spans'}
                </span>{#if s.errorSpanCount > 0}<span class="text-subtle">
                    {' '}·{' '}
                  </span><span class="text-error">
                    {s.errorSpanCount.toLocaleString()}
                    {s.errorSpanCount === 1 ? 'error' : 'errors'}
                  </span>{/if}
              </span>

              <HugeiconsIcon
                icon={ChartHistogramIcon}
                size={16}
                strokeWidth={1.5}
                class="shrink-0 text-subtle"
                aria-hidden="true"
              />
              <span class="min-w-0">
                <span
                  class={s.metricCount > 0
                    ? 'text-base-content'
                    : 'text-subtle'}
                >
                  {s.metricCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {s.metricCount === 1 ? 'metric' : 'metrics'} ·
                </span>{' '}
                <span
                  class={s.dataPointCount > 0
                    ? 'text-base-content'
                    : 'text-subtle'}
                >
                  {s.dataPointCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {s.dataPointCount === 1 ? 'data point' : 'data points'}
                </span>
              </span>

              <LogIcon class="size-4 shrink-0 text-subtle" aria-hidden="true" />
              <span class="min-w-0">
                <span
                  class={s.logCount > 0 ? 'text-base-content' : 'text-subtle'}
                >
                  {s.logCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {s.logCount === 1 ? 'log' : 'logs'}
                </span>{#if s.errorLogCount > 0}<span class="text-subtle">
                    {' '}·{' '}
                  </span><span class="text-error">
                    {s.errorLogCount.toLocaleString()}
                    {s.errorLogCount === 1 ? 'error' : 'errors'}
                  </span>{/if}
              </span>
            </div>
          {:else}
            {@const edge = selected.connection}
            {@const sourceColor = traceServiceColor(
              edge.source.serviceName,
              themeSignal.value,
              edge.source.serviceColorKey
            )}
            {@const targetColor = traceServiceColor(
              edge.target.serviceName,
              themeSignal.value,
              edge.target.serviceColorKey
            )}
            <div class="mcp-service-identity__main">
              <span class="inline-flex min-w-0 flex-wrap items-center gap-x-2">
                <span class="mcp-service-gutter">
                  <span
                    class="mcp-service-map__dot"
                    style:background-color={sourceColor}
                    aria-hidden="true"
                  ></span>
                </span>
                <span class="text-card-title font-normal text-base-content">
                  {displayServiceName(edge.source)}
                </span>
                {#if edge.source.serviceNamespace}
                  <span class="text-sm text-subtle">
                    · {edge.source.serviceNamespace}
                  </span>
                {/if}
              </span>
              <span class="text-subtle" aria-hidden="true">→</span>
              <span class="inline-flex min-w-0 flex-wrap items-center gap-x-2">
                <span
                  class="mcp-service-map__dot"
                  style:background-color={targetColor}
                  aria-hidden="true"
                ></span>
                <span class="text-card-title font-normal text-base-content">
                  {displayServiceName(edge.target)}
                </span>
                {#if edge.target.serviceNamespace}
                  <span class="text-sm text-subtle">
                    · {edge.target.serviceNamespace}
                  </span>
                {/if}
              </span>
            </div>

            <div class="mcp-service-signals">
              <HugeiconsIcon
                icon={BarChartHorizontalIcon}
                size={16}
                strokeWidth={1.5}
                class="shrink-0 text-subtle"
                aria-hidden="true"
              />
              <span class="min-w-0">
                <span
                  class={edge.traceCount > 0
                    ? 'text-base-content'
                    : 'text-subtle'}
                >
                  {edge.traceCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {edge.traceCount === 1 ? 'trace' : 'traces'} ·
                </span>{' '}
                <span
                  class={edge.spanCount > 0
                    ? 'text-base-content'
                    : 'text-subtle'}
                >
                  {edge.spanCount.toLocaleString()}
                </span>{' '}
                <span class="text-subtle">
                  {edge.spanCount === 1
                    ? 'parent-child span'
                    : 'parent-child spans'}
                </span>{#if edge.errorSpanCount > 0}<span class="text-subtle">
                    {' '}·{' '}
                  </span><span class="text-error">
                    {edge.errorSpanCount.toLocaleString()}
                    {edge.errorSpanCount === 1 ? 'error' : 'errors'}
                  </span>{/if}
              </span>
            </div>
          {/if}
        </div>
      </DetailBubble>
    </section>
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-service-map-block {
    @apply flex flex-col gap-2 bg-transparent;
    container: service-map / inline-size;
  }

  .mcp-service-map__meta {
    @apply inline-flex min-w-0 items-center gap-2 text-sm text-subtle;
  }

  .mcp-service-map__canvas {
    @apply relative min-h-0 w-full overflow-hidden rounded-xl bg-transparent;
  }

  .mcp-service-map__detail {
    @apply flex flex-col gap-2;
  }

  .mcp-service-map__detail :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-service-map__summary {
    @apply flex flex-col gap-2 py-2.5 text-sm font-normal;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-service-identity {
    @apply flex min-w-0 flex-wrap items-center justify-between gap-x-4 gap-y-1;
  }

  .mcp-service-identity__main {
    @apply flex min-w-0 flex-wrap items-center gap-x-2 gap-y-1;
  }

  .mcp-service-gutter {
    @apply flex w-4 shrink-0 items-center justify-center;
  }

  .mcp-service-signals {
    @apply grid max-w-full items-center text-sm font-normal tabular-nums;
    width: fit-content;
    grid-template-columns: 1rem minmax(0, 1fr);
    column-gap: 0.5rem;
    row-gap: 0.375rem;
  }

  @container header (width < 34rem) {
    .mcp-service-identity__time {
      padding-inline-start: 1.5rem;
    }
  }

  .mcp-service-map__dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .service-map-orientation {
    @apply inline-grid shrink-0 grid-cols-2 items-center;
    gap: var(--control-icon-gap);
  }

  .service-map-orientation__option {
    @apply inline-flex cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 transition-colors;
    width: var(--control-target-size);
    min-width: var(--control-target-size);
    height: var(--control-target-size);
    min-height: var(--control-target-size);
    color: var(--color-base-content);
    box-shadow: none;
  }

  .service-map-orientation__option[aria-checked='true'] {
    background: var(--item-selected-bg);
    color: var(--color-primary);
  }

  @media (hover: hover) {
    .service-map-orientation__option:hover:not([aria-checked='true']) {
      background-color: var(--item-hover-bg);
    }
  }

  .service-map-orientation__option:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .service-map__edge {
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .service-map__edge--dimmed {
    opacity: 0.2;
  }

  .service-map__edge-target {
    cursor: pointer;
  }

  .service-map__edge-target:focus {
    outline: none;
  }

  .service-map__edge-target:focus-visible {
    outline: none;
    stroke: var(--focus-ring-color);
    stroke-opacity: 0.45;
    stroke-width: 6;
    stroke-linecap: round;
  }

  .mcp-service-map__standalone {
    @apply flex flex-col gap-2 pt-1;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-service-map__empty {
    @apply m-0 py-6 text-sm font-normal text-subtle;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-service-map__shelf-header {
    @apply flex items-baseline gap-1.5 text-sm font-normal text-subtle;
  }

  .mcp-service-map__shelf-pills {
    @apply flex flex-wrap gap-2;
  }

  .service-pill {
    @apply flex h-full w-full cursor-pointer items-center gap-2 rounded-full bg-transparent px-3 text-left font-sans text-sm font-normal text-base-content;
    border: 1px solid var(--color-border);
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      border-color var(--motion-feedback-duration) var(--motion-settle-easing),
      opacity var(--motion-feedback-duration) var(--motion-settle-easing);
    user-select: none;
  }

  .service-pill--standalone {
    height: 2.25rem;
    width: auto;
    min-width: 0;
    max-width: 100%;
  }

  .service-pill--selected {
    background-color: var(--item-selected-bg);
    border-color: var(--color-primary);
  }

  .service-pill--dimmed {
    opacity: 0.32;
  }

  @media (hover: hover) {
    .service-pill:hover:not(.service-pill--selected) {
      background-color: var(--item-hover-bg);
    }
  }

  .service-pill:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }

  .service-pill__name {
    @apply min-w-0 flex-1 truncate;
  }

  .service-pill__error-dot {
    @apply size-2 shrink-0 rounded-full bg-error;
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }

  @container header (width < 36rem) {
    .mcp-service-map__subtitle {
      display: none;
    }
  }

  @container service-map (width < 28rem) {
    .mcp-service-map-block > :global(.pane-header) {
      flex-wrap: wrap;
      row-gap: 0.25rem;
    }

    .mcp-service-map-block > :global(.pane-header > .pane-header__top) {
      min-width: 8.5rem;
    }

    .mcp-service-map-block > :global(.pane-header > .pane-header__meta-row) {
      flex: 1 1 auto;
      justify-content: flex-end;
    }

    .mcp-service-map-block
      > :global(.pane-header > .pane-header__meta-row:has(.badge-count)) {
      width: 100%;
      justify-content: space-between;
    }
  }
</style>
