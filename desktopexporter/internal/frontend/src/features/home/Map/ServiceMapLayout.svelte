<script lang="ts">
  import { untrack, type Snippet } from 'svelte'
  import { getChartContext } from 'layerchart'
  import {
    serviceIdentity,
    type ServiceSummary,
    type ServiceConnection,
  } from '@/services/discovery/discovery-types'
  import type {
    ServiceMapOffsets,
    ServiceMapOrientation,
  } from '@/state/service-map-preferences.svelte'
  import {
    connectionIdentity,
    serviceGraphLayout,
    serviceGraphBounds,
    fitServiceGraph,
    constrainServiceGraph,
    STANDALONE_HEADER_HEIGHT,
    type ServiceBounds,
    type ServiceLayout,
    type ServiceSizes,
    type ServicePoint,
  } from './service-map'

  let {
    services,
    connections,
    viewRevision,
    orientation = 'lr',
    offsets = new Map(),
    sizes = new Map(),
    children,
  }: {
    services: ServiceSummary[]
    connections: ServiceConnection[]
    viewRevision: number
    orientation?: ServiceMapOrientation
    offsets?: ServiceMapOffsets
    sizes?: ServiceSizes
    children: Snippet<[ServiceLayout]>
  } = $props()

  const chart = getChartContext()
  let layout = $state<ServiceLayout>({
    positions: new Map(),
    paths: new Map(),
    connectedIds: new Set(),
    standaloneServices: [],
    standaloneShelfY: null,
    standaloneShelfLeft: 0,
  })
  let fitRevision = $state(0)
  let previousTopologyKey = ''
  let camera:
    | {
        width: number
        height: number
        revision: number
        fitRevision: number
        fitted: ReturnType<typeof fitServiceGraph>
      }
    | undefined

  function includeShelfHeader(
    rawBounds: ServiceBounds | undefined,
    currentLayout: ServiceLayout
  ): ServiceBounds | undefined {
    if (!rawBounds) return undefined
    if (
      currentLayout.standaloneServices.length === 0 ||
      currentLayout.standaloneShelfY === null
    ) {
      return rawBounds
    }
    return {
      ...rawBounds,
      top: Math.min(
        rawBounds.top,
        currentLayout.standaloneShelfY - STANDALONE_HEADER_HEIGHT
      ),
    }
  }

  const bounds = $derived(
    includeShelfHeader(serviceGraphBounds(layout.positions, sizes), layout)
  )

  export function constrain(view: { scale: number; translate: ServicePoint }) {
    if (!bounds || chart.width <= 0 || chart.height <= 0) return view
    const viewport = { width: chart.width, height: chart.height }
    const fitted = fitServiceGraph(bounds, viewport)
    const scale = Math.max(Math.min(0.1, fitted.scale), Math.min(6, view.scale))
    return {
      scale,
      translate: constrainServiceGraph(bounds, viewport, scale, view.translate),
    }
  }

  $effect.pre(() => {
    const items = services
    const edges = connections
    const dimensions = sizes
    const width = chart.width
    const height = chart.height
    const activeOrientation = orientation
    const activeOffsets = offsets
    if (width <= 0 || height <= 0) return
    untrack(() => {
      layout = serviceGraphLayout(
        items,
        edges,
        dimensions,
        { width, height },
        { orientation: activeOrientation, offsets: activeOffsets }
      )
      const topologyKey = `${activeOrientation}|${items
        .map(serviceIdentity)
        .join(',')}|${edges.map(connectionIdentity).sort().join(';')}`
      if (topologyKey !== previousTopologyKey) {
        previousTopologyKey = topologyKey
        fitRevision += 1
      }
    })
  })

  $effect(() => {
    const content = bounds
    const transform = chart.transform
    const width = chart.width
    const height = chart.height
    const revision = viewRevision
    const currentFitRevision = fitRevision
    if (!content || width <= 0 || height <= 0 || transform.mode !== 'canvas') {
      return
    }
    const viewport = { width, height }
    const fitted = fitServiceGraph(content, viewport)
    if (
      camera &&
      camera.width === width &&
      camera.height === height &&
      camera.revision === revision &&
      camera.fitRevision === currentFitRevision
    ) {
      return
    }
    untrack(() => {
      if (
        camera &&
        camera.revision === revision &&
        camera.fitRevision === currentFitRevision &&
        (Math.abs(transform.scale - camera.fitted.scale) > 0.0001 ||
          Math.abs(transform.translate.x - camera.fitted.translate.x) > 0.5 ||
          Math.abs(transform.translate.y - camera.fitted.translate.y) > 0.5)
      ) {
        transform.translate = {
          x: transform.translate.x + (width - camera.width) / 2,
          y: transform.translate.y + (height - camera.height) / 2,
        }
        return
      }
      transform.scale = fitted.scale
      transform.translate = fitted.translate
    })
    camera = {
      width,
      height,
      revision,
      fitted,
      fitRevision: currentFitRevision,
    }
  })
</script>

{#if services.every(service => layout.positions.has(serviceIdentity(service)))}
  {@render children(layout)}
{/if}
