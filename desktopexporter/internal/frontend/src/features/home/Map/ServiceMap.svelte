<script lang="ts">
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import type { LoadingRequestKey } from '@/components/shared/utils/loading-notice.svelte'
  import { tick, untrack, type Snippet } from 'svelte'
  import { createReadMap } from '@/services/reads'
  import { Chart, Svg, type ChartState } from 'layerchart'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Add01Icon,
    CenterFocusIcon,
    MinusSignIcon,
    RefreshIcon,
    Structure01Icon,
    Structure04Icon,
  } from '@hugeicons/core-free-icons'
  import WorkspaceHeader from '@/components/shared/Layout/WorkspaceHeader.svelte'
  import SignalFooter from '@/components/shared/Cards/SignalFooter.svelte'
  import ServiceLabelsPopover from './ServiceLabelsPopover.svelte'
  import ServiceMapLayout from './ServiceMapLayout.svelte'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import { themeSignal } from '@/state/theme.svelte'
  import {
    serviceMapPreferences,
    type ServiceMapOffset,
    type ServiceMapOffsets,
    type ServiceMapOrientation,
  } from '@/state/service-map-preferences.svelte'
  import {
    serviceIdentity,
    type ServiceSummary,
    type ServiceConnection,
    type DiscoveryOptions,
  } from '@/services/discovery/discovery-types'
  import {
    connectionIdentity,
    graphServices,
    type MapSelection,
    type ConnectionReading,
    SERVICE_MAP_ARROW_PATH,
    SERVICE_MAP_ARROW_REF_X,
    SERVICE_MAP_ARROW_REF_Y,
    SERVICE_MAP_ARROW_SIZE,
    SERVICE_MAP_ARROW_STROKE_WIDTH,
    SERVICE_MAP_ARROW_VIEWBOX,
    SERVICE_PILL_WIDTH,
    SERVICE_PILL_HEIGHT,
    type ServicePoint,
  } from './service-map'

  const DRAG_THRESHOLD_PX = 4
  const ORIENTATION_OPTIONS: readonly {
    readonly id: ServiceMapOrientation
    readonly label: string
    readonly icon: typeof Structure04Icon
  }[] = [
    { id: 'lr', label: 'Left to right', icon: Structure04Icon },
    { id: 'tb', label: 'Top to bottom', icon: Structure01Icon },
  ]

  let {
    service,
    options,
    revision,
    selection,
    onSelect,
    onUpdateSelection,
    services,
    servicesLoaded,
    totalServices,
    loadingServices,
    loadingMoreServices = false,
    servicesRequestKey,
    servicesError,
    moreServices,
    onMoreServices,
    hoveredServiceIdentity = null,
    hiddenServiceIdentities,
    onHoverServiceChange,
    emptyState,
  }: {
    service: ServiceSummary | null
    options: Pick<DiscoveryOptions, 'queries' | 'startTime' | 'endTime'>
    revision: number
    selection: MapSelection | null
    onSelect: (selection: MapSelection) => void
    onUpdateSelection?: (selection: MapSelection | null) => void
    services: ServiceSummary[]
    servicesLoaded: boolean
    totalServices?: number
    loadingServices: boolean
    loadingMoreServices?: boolean
    servicesRequestKey?: LoadingRequestKey
    servicesError: string
    moreServices: boolean
    onMoreServices: () => void
    hoveredServiceIdentity?: string | null
    hiddenServiceIdentities?: ReadonlySet<string>
    onHoverServiceChange?: (identity: string | null) => void
    emptyState?: Snippet
  } = $props()

  serviceMapPreferences.syncFromStorage()

  let received = $state.raw(
    new Map<string, { service: ServiceSummary; items: ServiceConnection[] }>()
  )
  let connectionReadings = $state.raw(
    new Map<string, ConnectionReading & { graphRevision: number }>()
  )
  const connections = $derived(
    [...connectionReadings.values()].map(reading => reading.connection)
  )
  type ConnectionPage = Pick<ConnectionReading, 'options' | 'revision'> & {
    offset: number
    more: boolean
    graphRevision: number
  }
  type ConnectionRequest = Omit<ConnectionPage, 'more'> & {
    service: ServiceSummary
    kind: 'replacement' | 'page'
  }
  let pages = $state<Record<string, ConnectionPage>>({})
  const requests = createReadMap<
    string,
    Awaited<ReturnType<typeof telemetryAPI.discoverServiceConnections>>
  >({ formatError: String })
  const readings = new Map<string, ConnectionRequest>()
  const busy = $derived(requests.pending)
  const connectionRequestKey = $derived(requests.requestKey)
  const failures = $derived(
    Object.fromEntries(
      [...requests].flatMap(([key, read]) => {
        const reading = readings.get(key)
        return reading && read.error
          ? [[key, { ...reading, message: read.error }]]
          : []
      })
    )
  )

  let chart = $state<ChartState>()
  let layoutController = $state<ServiceMapLayout>()
  let orientationGroupEl = $state<HTMLDivElement | null>(null)
  let liveDrag = $state<{ identity: string; offset: ServiceMapOffset } | null>(
    null
  )
  let localHoveredIdentity = $state<string | null>(null)
  let suppressClickIdentity: string | null = null

  const activeOrientation = $derived(serviceMapPreferences.orientation)
  const effectiveOffsets = $derived.by((): ServiceMapOffsets => {
    if (!liveDrag) return serviceMapPreferences.offsets
    const next = new Map(serviceMapPreferences.offsets)
    next.set(liveDrag.identity, liveDrag.offset)
    return next
  })
  const spotlightIdentity = $derived(
    hoveredServiceIdentity ?? localHoveredIdentity
  )

  function constrainView(view: { scale: number; translate: ServicePoint }) {
    return layoutController?.constrain(view) ?? view
  }
  // LayerChart's wheel-translation path applies processTranslate directly.
  function panView(x: number, y: number, deltaX: number, deltaY: number) {
    return constrainView({
      scale: chart?.transform.scale ?? 1,
      translate: { x: x + deltaX, y: y + deltaY },
    }).translate
  }
  const transform = $derived(chart?.transform)
  let graphRevision = $state(0)
  let viewRevision = $state(0)
  let previousScope: typeof options | undefined
  let previousRevision: number | undefined
  const attempted = new Set<string>()
  const markerID = $props.id()
  const markerPrimaryID = `${markerID}-primary`
  const markerErrorID = `${markerID}-error`
  const nodes = $derived(graphServices(services, connections))
  const inspected = $derived(
    selection?.kind === 'service' ? selection.service : service
  )
  const inspectedPage = $derived(
    inspected ? pages[serviceIdentity(inspected)] : undefined
  )
  const inspectedID = $derived(inspected ? serviceIdentity(inspected) : '')
  const serviceCount = $derived(
    servicesLoaded || nodes.length > 0 ? nodes.length : undefined
  )
  let connectionsKnown = $state(false)
  const connectionCount = $derived(
    connectionsKnown || connections.length > 0 ? connections.length : undefined
  )
  $effect(() => {
    const complete =
      servicesLoaded &&
      !loadingServices &&
      !busy &&
      !Object.keys(failures).length &&
      (services.length > 0 || !moreServices) &&
      [...services, ...(inspected ? [inspected] : [])].every(service => {
        const page = pages[serviceIdentity(service)]
        return page?.graphRevision === graphRevision && !page.more
      })
    // Retain a received count through replacement; initial empty arrays prove nothing.
    if (connections.length > 0 || complete) connectionsKnown = true
  })

  function setHoveredService(identity: string | null) {
    localHoveredIdentity = identity
    onHoverServiceChange?.(identity)
  }

  function handleOrientationChange(next: ServiceMapOrientation) {
    if (next === activeOrientation) return
    liveDrag = null
    serviceMapPreferences.setOrientation(next)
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

  function handleResetLayout() {
    liveDrag = null
    serviceMapPreferences.clearOffsets()
    viewRevision += 1
  }

  function startNodeDrag(
    event: PointerEvent,
    identity: string,
    draggable: boolean
  ) {
    event.stopPropagation()
    if (!draggable || event.button !== 0) return
    const startX = event.clientX
    const startY = event.clientY
    const baseOffset = serviceMapPreferences.offsets.get(identity) ?? {
      dx: 0,
      dy: 0,
    }
    const targetWindow = event.view ?? window
    let moved = false
    let latestOffset = baseOffset

    const cleanup = () => {
      targetWindow.removeEventListener('pointermove', onMove)
      targetWindow.removeEventListener('pointerup', onUp)
      targetWindow.removeEventListener('pointercancel', onCancel)
    }

    const onMove = (moveEvent: PointerEvent) => {
      if (moveEvent.pointerId !== event.pointerId) return
      const dxScreen = moveEvent.clientX - startX
      const dyScreen = moveEvent.clientY - startY
      if (!moved && Math.hypot(dxScreen, dyScreen) < DRAG_THRESHOLD_PX) {
        return
      }
      moved = true
      const scale = chart?.transform.scale || 1
      latestOffset = {
        dx: baseOffset.dx + dxScreen / scale,
        dy: baseOffset.dy + dyScreen / scale,
      }
      liveDrag = { identity, offset: latestOffset }
    }

    const onUp = (upEvent: PointerEvent) => {
      if (upEvent.pointerId !== event.pointerId) return
      cleanup()
      if (moved) {
        suppressClickIdentity = identity
        serviceMapPreferences.setOffset(identity, latestOffset)
        liveDrag = null
      }
    }

    const onCancel = (cancelEvent: PointerEvent) => {
      if (cancelEvent.pointerId !== event.pointerId) return
      cleanup()
      liveDrag = null
    }

    targetWindow.addEventListener('pointermove', onMove)
    targetWindow.addEventListener('pointerup', onUp)
    targetWindow.addEventListener('pointercancel', onCancel)
  }

  function handleNodeClick(node: ServiceSummary) {
    const identity = serviceIdentity(node)
    if (suppressClickIdentity === identity) {
      suppressClickIdentity = null
      return
    }
    onSelect({ kind: 'service', service: node })
  }

  function panKey(event: KeyboardEvent) {
    if (!transform) return
    let x = 0,
      y = 0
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
    transform.translate = {
      x: transform.translate.x + x,
      y: transform.translate.y + y,
    }
  }

  function requestIdentity(identity: string, kind: ConnectionRequest['kind']) {
    return JSON.stringify([identity, kind])
  }
  function expand(service: ServiceSummary) {
    attempted.add(serviceIdentity(service))
    return loadConnections({
      service,
      options,
      revision,
      graphRevision,
      offset: 0,
      kind: 'replacement',
    })
  }
  function moreConnections(service: ServiceSummary) {
    const page = pages[serviceIdentity(service)]
    if (page?.more) return loadConnections({ ...page, service, kind: 'page' })
  }
  async function loadConnections(reading: ConnectionRequest) {
    const {
      service: node,
      options: scope,
      revision: readingRevision,
      offset,
      kind,
    } = reading
    const identity = serviceIdentity(node)
    const key = requestIdentity(identity, kind)
    const request = requests.for(key)
    if (request.pending) return
    readings.set(key, reading)
    await request.load(
      signal =>
        telemetryAPI.discoverServiceConnections(
          { ...scope, serviceIdentity: identity, offset, limit: 100 },
          signal
        ),
      page => {
        if (kind === 'replacement') {
          const pageKey = requestIdentity(identity, 'page')
          requests.delete(pageKey)
          readings.delete(pageKey)
        }
        const merged = new Map(
          (offset ? (received.get(identity)?.items ?? []) : []).map(edge => [
            connectionIdentity(edge),
            edge,
          ])
        )
        for (const edge of page.items)
          merged.set(connectionIdentity(edge), edge)
        received = new Map(received).set(identity, {
          service: node,
          items: [...merged.values()],
        })
        const retained = new Set(
          [...received.values()].flatMap(page =>
            page.items.map(connectionIdentity)
          )
        )
        // Sibling pages retain membership, but older generations cannot replace
        // a newer shared edge's value or inspection context.
        const next = new Map(connectionReadings)
        for (const edge of page.items) {
          const key = connectionIdentity(edge)
          if ((next.get(key)?.graphRevision ?? -1) > reading.graphRevision)
            continue
          next.set(key, {
            connection: edge,
            options: scope,
            revision: readingRevision,
            graphRevision: reading.graphRevision,
          })
        }
        connectionReadings = new Map(
          [...next].filter(([identity]) => retained.has(identity))
        )
        if (selection?.kind === 'connection') {
          const reading = connectionReadings.get(
            connectionIdentity(selection.connection)
          )
          if (!reading) {
            const sourceID = serviceIdentity(selection.connection.source)
            const source =
              nodes.find(node => serviceIdentity(node) === sourceID) ?? nodes[0]
            onUpdateSelection?.(
              source ? { kind: 'service', service: source } : null
            )
          } else if (
            reading.connection !== selection.connection ||
            reading.options !== selection.options ||
            reading.revision !== selection.revision
          )
            onUpdateSelection?.({
              kind: 'connection',
              connection: reading.connection,
              options: reading.options,
              revision: reading.revision,
            })
        }
        pages = {
          ...pages,
          [identity]: {
            offset: offset + page.items.length,
            more: page.truncated,
            options: scope,
            revision: readingRevision,
            graphRevision: reading.graphRevision,
          },
        }
      }
    )
  }
  function inspectConnection(edge: ServiceConnection) {
    const reading = connectionReadings.get(connectionIdentity(edge))
    if (reading)
      onSelect({
        kind: 'connection',
        connection: reading.connection,
        options: reading.options,
        revision: reading.revision,
      })
  }
  $effect(() => {
    const scope = options
    const reading = revision
    const visible = services
    const selected = inspected
    const emptyConfirmed =
      servicesLoaded &&
      !loadingServices &&
      !servicesError &&
      visible.length === 0
    untrack(() => {
      const sameScope = previousScope === scope && previousRevision === reading
      previousScope = scope
      previousRevision = reading
      if (emptyConfirmed) {
        if (
          received.size > 0 ||
          connectionReadings.size > 0 ||
          Object.keys(pages).length > 0 ||
          requests.size > 0 ||
          readings.size > 0 ||
          attempted.size > 0
        ) {
          requests.clear()
          readings.clear()
          attempted.clear()
          received = new Map()
          connectionReadings = new Map()
          pages = {}
          graphRevision++
        }
        if (selection) {
          onUpdateSelection?.(null)
        }
        return
      }
      if (!sameScope) {
        for (const [key, work] of requests) {
          work.clearError()
          if (readings.get(key)?.kind === 'replacement') {
            requests.delete(key)
            readings.delete(key)
          }
        }
        graphRevision++
        attempted.clear()
        for (const page of received.values()) void expand(page.service)
      }
      for (const node of [...visible, ...(selected ? [selected] : [])]) {
        if (!attempted.has(serviceIdentity(node))) void expand(node)
      }
    })
  })
</script>

<WorkspaceHeader mode="title" title="Service map" ariaLabel="Service map" pill>
  {#snippet metaLeft()}<span
      class="service-map__counts text-sm text-subtle tabular-nums"
    >
      {#if serviceCount !== undefined}{serviceCount} services{/if}{#if serviceCount !== undefined && connectionCount !== undefined}{' · '}{/if}{#if connectionCount !== undefined}{connectionCount}
        {connectionCount === 1 ? 'connection' : 'connections'}{/if}
    </span>{/snippet}
  {#snippet metaRight()}
    {#if inspected}<ServiceLabelsPopover service={inspected} />{/if}
    {#if inspectedPage?.more}<button
        class="btn btn-ghost btn-sm"
        disabled={requests.get(requestIdentity(inspectedID, 'page'))?.pending}
        onclick={() => inspected && moreConnections(inspected)}
      >
        More connections
      </button>{/if}
    {#if !(emptyState && nodes.length === 0)}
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
      <div
        class="header-icon-controls ml-1"
        role="group"
        aria-label="Service map view"
      >
        <button
          class="header-icon-button tooltip tooltip-bottom"
          aria-label="Zoom out service map"
          data-tip="Zoom out"
          disabled={nodes.length === 0}
          onclick={() => transform?.zoomOut()}
        >
          <HugeiconsIcon icon={MinusSignIcon} size={16} />
        </button>
        <button
          class="header-icon-button tooltip tooltip-bottom"
          aria-label="Zoom in service map"
          data-tip="Zoom in"
          disabled={nodes.length === 0}
          onclick={() => transform?.zoomIn()}
        >
          <HugeiconsIcon icon={Add01Icon} size={16} />
        </button>
        <button
          class="header-icon-button tooltip tooltip-bottom"
          aria-label="Fit service map view"
          data-tip="Fit view"
          disabled={nodes.length === 0}
          onclick={() => (viewRevision += 1)}
        >
          <HugeiconsIcon icon={CenterFocusIcon} size={16} />
        </button>
        <button
          class="header-icon-button tooltip tooltip-bottom"
          aria-label="Reset service map layout"
          data-tip="Reset"
          disabled={nodes.length === 0}
          onclick={handleResetLayout}
        >
          <HugeiconsIcon icon={RefreshIcon} size={16} />
        </button>
      </div>
    {/if}
  {/snippet}
</WorkspaceHeader>
<div class="service-map" aria-busy={busy}>
  {#if servicesError}<ErrorNotice
      message={servicesError}
      class="mt-[var(--layout-gap)] shrink-0"
    />{/if}
  {#each Object.entries(failures) as [key, failure], index (key)}
    <ErrorNotice
      message={`${failure.service.serviceName || 'Unnamed service'}: ${failure.message}`}
      onRetry={() => loadConnections(failure)}
      class={servicesError || index > 0
        ? 'mt-2 shrink-0'
        : 'mt-[var(--layout-gap)] shrink-0'}
    />
  {/each}
  <LoadingStatus
    pending={loadingServices || busy}
    label="Loading service map…"
    requestKey={loadingServices ? servicesRequestKey : connectionRequestKey}
    class="block p-3 text-subtle"
  />
  {#if nodes.length}
    <div class="service-map__canvas">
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
        <Svg title="Service connections">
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
            services={nodes}
            {connections}
            {viewRevision}
            orientation={activeOrientation}
            offsets={effectiveOffsets}
          >
            {#snippet children({
              positions,
              paths,
              connectedIds,
              standaloneServices,
              standaloneShelfY,
              standaloneShelfLeft,
            })}
              {#each connections as edge (connectionIdentity(edge))}
                {@const sourceID = serviceIdentity(edge.source)}
                {@const targetID = serviceIdentity(edge.target)}
                {@const chosen =
                  selection?.kind === 'connection' &&
                  connectionIdentity(selection.connection) ===
                    connectionIdentity(edge)}
                {@const hasError = edge.errorSpanCount > 0}
                {@const hidden =
                  (hiddenServiceIdentities?.has(sourceID) ?? false) ||
                  (hiddenServiceIdentities?.has(targetID) ?? false)}
                {@const spotlit =
                  spotlightIdentity !== null &&
                  (sourceID === spotlightIdentity ||
                    targetID === spotlightIdentity)}
                {@const dimmed =
                  hidden || (spotlightIdentity !== null && !spotlit && !chosen)}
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
                {@const path = paths.get(connectionIdentity(edge)) ?? ''}
                <g
                  class="service-map__edge"
                  class:service-map__edge--selected={chosen}
                  class:service-map__edge--dimmed={dimmed}
                  data-dimmed={dimmed ? 'true' : undefined}
                >
                  <path
                    d={path}
                    fill="none"
                    stroke={edgeColor}
                    stroke-width={chosen ? 2 : hasError || spotlit ? 1.5 : 1}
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
                    aria-label={`${edge.source.serviceName || 'Unnamed service'} → ${edge.target.serviceName || 'Unnamed service'}: ${edge.spanCount} parent-child connections in ${edge.traceCount} traces${hasError ? `, ${edge.errorSpanCount} error spans` : ''}`}
                    onclick={() => inspectConnection(edge)}
                    onkeydown={event => {
                      panKey(event)
                      if (event.key === 'Enter' || event.key === ' ') {
                        event.preventDefault()
                        inspectConnection(edge)
                      }
                    }}
                  >
                    <title>
                      {edge.spanCount} parent-child connections · {edge.traceCount}
                      traces{hasError ? ` · ${edge.errorSpanCount} errors` : ''}
                    </title>
                  </path>
                </g>
              {/each}

              {#if standaloneServices.length > 0 && standaloneShelfY !== null}
                <text
                  x={standaloneShelfLeft}
                  y={standaloneShelfY - 12}
                  class="service-map__shelf-label"
                >
                  Standalone [{standaloneServices.length}]
                </text>
              {/if}

              {#each nodes as node (serviceIdentity(node))}
                {@const identity = serviceIdentity(node)}
                {@const point = positions.get(identity)!}
                {@const chosen =
                  selection?.kind === 'service' &&
                  serviceIdentity(selection.service) === identity}
                {@const draggable = connectedIds.has(identity)}
                {@const errorCount = node.errorSpanCount + node.errorLogCount}
                {@const hidden =
                  hiddenServiceIdentities?.has(identity) ?? false}
                {@const dimmed =
                  hidden ||
                  (spotlightIdentity !== null &&
                    spotlightIdentity !== identity)}
                {@const dotColor = traceServiceColor(
                  node.serviceName,
                  themeSignal.value,
                  node.serviceColorKey
                )}
                {@const displayName = node.serviceName || 'Unnamed service'}
                {@const fullName = node.serviceNamespace
                  ? `${displayName} · ${node.serviceNamespace}`
                  : displayName}
                <foreignObject
                  x={point.x - SERVICE_PILL_WIDTH / 2}
                  y={point.y - SERVICE_PILL_HEIGHT / 2}
                  width={SERVICE_PILL_WIDTH}
                  height={SERVICE_PILL_HEIGHT}
                  overflow="visible"
                >
                  <button
                    type="button"
                    class="service-pill"
                    class:service-pill--selected={chosen}
                    class:service-pill--draggable={draggable}
                    class:service-pill--dragging={liveDrag?.identity ===
                      identity}
                    class:service-pill--dimmed={dimmed}
                    data-service-identity={identity}
                    data-dimmed={dimmed ? 'true' : undefined}
                    aria-pressed={chosen}
                    aria-label={errorCount > 0
                      ? `${fullName}, ${errorCount.toLocaleString()} errors`
                      : fullName}
                    title={fullName}
                    onpointerdown={event =>
                      startNodeDrag(event, identity, draggable)}
                    ondblclick={event => event.stopPropagation()}
                    onmouseenter={() => setHoveredService(identity)}
                    onmouseleave={() => {
                      if (localHoveredIdentity === identity) {
                        setHoveredService(null)
                      }
                    }}
                    onfocus={() => setHoveredService(identity)}
                    onblur={() => {
                      if (localHoveredIdentity === identity) {
                        setHoveredService(null)
                      }
                    }}
                    onclick={() => handleNodeClick(node)}
                    onkeydown={panKey}
                  >
                    <span
                      class="service-pill__dot"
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
                </foreignObject>
              {/each}
            {/snippet}
          </ServiceMapLayout>
        </Svg>
      </Chart>
    </div>
  {:else if servicesLoaded && !loadingServices && !busy && !servicesError && !Object.keys(failures).length}{#if emptyState}{@render emptyState()}{:else}<p
        class="p-3 text-subtle"
      >
        No services match this search and time range.
      </p>{/if}{/if}
  {#if moreServices}<SignalFooter label="services" compact>
      {#snippet leading()}<span class="text-subtle">
          {services.length}{totalServices == null ? '' : ` of ${totalServices}`} services
          loaded
        </span>{/snippet}
      {#snippet trailing()}<button
          class="btn btn-ghost btn-sm"
          disabled={loadingMoreServices}
          onclick={onMoreServices}
        >
          More services
        </button>{/snippet}
    </SignalFooter>{/if}
</div>

<style lang="postcss">
  @reference '../../../app.css';
  .service-map {
    @apply flex min-h-0 flex-1 flex-col;
  }
  .service-map__canvas {
    @apply relative min-h-0 flex-1 overflow-hidden;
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
  .service-map__shelf-label {
    fill: var(--color-subtle);
    stroke: none;
    font-size: var(--text-base);
    font-weight: 400;
    font-variant-numeric: tabular-nums;
  }
  .service-pill {
    @apply flex h-full w-full cursor-pointer items-center gap-2 rounded-full bg-base-200 px-3 text-left font-sans text-sm font-normal text-base-content;
    border: 1px solid var(--color-border);
    transition:
      background-color var(--motion-feedback-duration)
        var(--motion-settle-easing),
      border-color var(--motion-feedback-duration) var(--motion-settle-easing),
      opacity var(--motion-feedback-duration) var(--motion-settle-easing);
    user-select: none;
  }
  .service-pill--draggable {
    cursor: grab;
  }
  .service-pill--dragging {
    cursor: grabbing;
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
  .service-pill__dot {
    @apply size-2 shrink-0 rounded-full;
  }
  .service-pill__name {
    @apply min-w-0 flex-1 truncate;
  }
  .service-pill__error-dot {
    @apply size-2 shrink-0 rounded-full bg-error;
  }
  @container header (width < 36rem) {
    .service-map__counts {
      display: none;
    }
  }
</style>
