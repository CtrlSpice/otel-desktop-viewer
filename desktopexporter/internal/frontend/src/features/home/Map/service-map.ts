import { ChevronRightIcon } from '@hugeicons/core-free-icons'
import {
  serviceIdentity,
  type ServiceConnection,
  type ServiceSummary,
  type DiscoveryOptions,
} from '@/services/discovery/discovery-types'
import type {
  ServiceMapOffsets,
  ServiceMapOrientation,
} from '@/state/service-map-preferences.svelte'

export type ConnectionReading = {
  connection: ServiceConnection
  options: Pick<DiscoveryOptions, 'queries' | 'startTime' | 'endTime'>
  revision: number
}
export type MapSelection =
  | { kind: 'service'; service: ServiceSummary }
  | ({ kind: 'connection' } & ConnectionReading)

export const SERVICE_PILL_WIDTH = 192
export const SERVICE_PILL_HEIGHT = 36
export const SERVICE_CARD_WIDTH = SERVICE_PILL_WIDTH
export const SERVICE_CARD_HEIGHT = SERVICE_PILL_HEIGHT
export type ServiceSize = { width: number; height: number }
export type ServiceSizes = Map<string, ServiceSize>
export type ServicePoint = { x: number; y: number }
export type ServicePositions = Map<string, ServicePoint>
export type ServiceLayoutOptions = {
  orientation?: ServiceMapOrientation
  offsets?: ServiceMapOffsets
}
export type ServiceLayout = {
  positions: ServicePositions
  paths: Map<string, string>
  connectedIds: Set<string>
  standaloneServices: ServiceSummary[]
  standaloneShelfY: number | null
  standaloneShelfLeft: number
}
export type ServiceBounds = {
  left: number
  right: number
  top: number
  bottom: number
}
export const SERVICE_MAP_PADDING = 32
export const STANDALONE_HEADER_HEIGHT = 28

function extractChevronPath(): string {
  const entry = ChevronRightIcon.find(([tag]) => tag === 'path')
  const d = entry?.[1].d
  if (d === undefined) {
    throw new Error('ChevronRightIcon is missing its path data')
  }
  return String(d)
}

export const SERVICE_MAP_ARROW_PATH = extractChevronPath()
export const SERVICE_MAP_ARROW_VIEWBOX = '0 0 24 24'
export const SERVICE_MAP_ARROW_REF_X = 14.5
export const SERVICE_MAP_ARROW_REF_Y = 12
export const SERVICE_MAP_ARROW_SIZE = 15
export const SERVICE_MAP_ARROW_STROKE_WIDTH = 2.4

const LAYER_GAP_LR = 76
const CROSS_GAP_LR = 20
const LAYER_GAP_TB = 56
const CROSS_GAP_TB = 28
const SHELF_GAP_X = 16
const SHELF_GAP_Y = 14
const SHELF_MARGIN_TOP = 52
const EDGE_CLEARANCE = 4
const RECIPROCAL_PORT_OFFSET_LR = 8
const RECIPROCAL_PORT_OFFSET_TB = 16
const RECIPROCAL_BOW_OFFSET = 22
const MAX_BARYCENTRE_PASSES = 3

export function connectionIdentity(connection: ServiceConnection): string {
  return JSON.stringify([
    serviceIdentity(connection.source),
    serviceIdentity(connection.target),
  ])
}

export function compareServices(a: ServiceSummary, b: ServiceSummary): number {
  const nsDiff = a.serviceNamespace.localeCompare(b.serviceNamespace)
  if (nsDiff !== 0) return nsDiff
  const nameDiff = a.serviceName.localeCompare(b.serviceName)
  if (nameDiff !== 0) return nameDiff
  return serviceIdentity(a).localeCompare(serviceIdentity(b))
}

export function graphServices(
  services: readonly ServiceSummary[],
  connections: readonly ServiceConnection[]
) {
  const byID = new Map(
    services.map(service => [serviceIdentity(service), service])
  )
  for (const edge of connections) {
    for (const service of [edge.source, edge.target]) {
      const identity = serviceIdentity(service)
      if (!byID.has(identity)) byID.set(identity, service)
    }
  }
  return [...byID.values()].sort(compareServices)
}

function pillSize(sizes: ServiceSizes, identity: string): ServiceSize {
  return (
    sizes.get(identity) ?? {
      width: SERVICE_PILL_WIDTH,
      height: SERVICE_PILL_HEIGHT,
    }
  )
}

export function serviceGraphBounds(
  positions: ServicePositions,
  sizes: ServiceSizes
): ServiceBounds | undefined {
  if (!positions.size) return undefined
  const bounds = {
    left: Infinity,
    right: -Infinity,
    top: Infinity,
    bottom: -Infinity,
  }
  for (const [identity, point] of positions) {
    const size = pillSize(sizes, identity)
    bounds.left = Math.min(bounds.left, point.x - size.width / 2)
    bounds.right = Math.max(bounds.right, point.x + size.width / 2)
    bounds.top = Math.min(bounds.top, point.y - size.height / 2)
    bounds.bottom = Math.max(bounds.bottom, point.y + size.height / 2)
  }
  return bounds
}

export function fitServiceGraph(bounds: ServiceBounds, viewport: ServiceSize) {
  const width = Math.max(1, bounds.right - bounds.left)
  const height = Math.max(1, bounds.bottom - bounds.top)
  const scale = Math.min(
    1,
    Math.max(1, viewport.width - SERVICE_MAP_PADDING * 2) / width,
    Math.max(1, viewport.height - SERVICE_MAP_PADDING * 2) / height
  )
  return {
    scale,
    translate: {
      x: (viewport.width - (bounds.left + bounds.right) * scale) / 2,
      y: SERVICE_MAP_PADDING - bounds.top * scale,
    },
  }
}

/** Allow free inspection, but keep part of the graph within reach. */
export function constrainServiceGraph(
  bounds: ServiceBounds,
  viewport: ServiceSize,
  scale: number,
  translate: ServicePoint
): ServicePoint {
  const visibleWidth = Math.min(
    SERVICE_MAP_PADDING * 2,
    viewport.width / 2,
    (bounds.right - bounds.left) * scale
  )
  const visibleHeight = Math.min(
    SERVICE_MAP_PADDING * 2,
    viewport.height / 2,
    (bounds.bottom - bounds.top) * scale
  )
  return {
    x: Math.max(
      visibleWidth - bounds.right * scale,
      Math.min(viewport.width - visibleWidth - bounds.left * scale, translate.x)
    ),
    y: Math.max(
      visibleHeight - bounds.bottom * scale,
      Math.min(
        viewport.height - visibleHeight - bounds.top * scale,
        translate.y
      )
    ),
  }
}

function assignLayers(
  connected: readonly ServiceSummary[],
  outgoing: ReadonlyMap<string, readonly string[]>,
  incoming: ReadonlyMap<string, readonly string[]>
): string[][] {
  const orderedIds = connected.map(serviceIdentity)
  const serviceById = new Map(
    connected.map(node => [serviceIdentity(node), node])
  )
  const compareIds = (a: string, b: string) =>
    compareServices(serviceById.get(a)!, serviceById.get(b)!)

  // DFS back-edge detection produces an acyclic subgraph for layer assignment.
  const state = new Map<string, 1 | 2>()
  const acyclicOut = new Map<string, string[]>()
  const acyclicIn = new Map<string, string[]>()
  for (const id of orderedIds) {
    acyclicOut.set(id, [])
    acyclicIn.set(id, [])
  }
  const postorder: string[] = []

  const visit = (start: string) => {
    const stack: { id: string; nextIndex: number }[] = [
      { id: start, nextIndex: 0 },
    ]
    state.set(start, 1)
    while (stack.length > 0) {
      const frame = stack[stack.length - 1]!
      const targets = outgoing.get(frame.id) ?? []
      if (frame.nextIndex >= targets.length) {
        state.set(frame.id, 2)
        postorder.push(frame.id)
        stack.pop()
        continue
      }
      const next = targets[frame.nextIndex]!
      frame.nextIndex += 1
      const nextState = state.get(next)
      if (nextState === 1) {
        continue
      }
      acyclicOut.get(frame.id)!.push(next)
      acyclicIn.get(next)!.push(frame.id)
      if (!nextState) {
        state.set(next, 1)
        stack.push({ id: next, nextIndex: 0 })
      }
    }
  }

  // Start DFS from roots first so entry points sit naturally in layer 0.
  const roots = orderedIds.filter(id => (incoming.get(id)?.length ?? 0) === 0)
  for (const id of roots) {
    if (!state.has(id)) visit(id)
  }
  for (const id of orderedIds) {
    if (!state.has(id)) visit(id)
  }

  const topo = postorder.reverse()
  const layerOf = new Map<string, number>()
  for (const id of topo) {
    let best = 0
    for (const parent of acyclicIn.get(id) ?? []) {
      const candidate = (layerOf.get(parent) ?? 0) + 1
      if (candidate > best) best = candidate
    }
    layerOf.set(id, best)
  }

  // Pull pure sources rightward/downward right next to their earliest child.
  for (let i = topo.length - 1; i >= 0; i -= 1) {
    const id = topo[i]!
    const parents = acyclicIn.get(id) ?? []
    const children = acyclicOut.get(id) ?? []
    if (parents.length === 0 && children.length > 0) {
      let minChildLayer = Infinity
      for (const child of children) {
        const layer = layerOf.get(child) ?? 0
        if (layer < minChildLayer) minChildLayer = layer
      }
      if (Number.isFinite(minChildLayer)) {
        layerOf.set(id, Math.max(0, minChildLayer - 1))
      }
    }
  }

  let minLayer = Infinity
  for (const layer of layerOf.values()) {
    if (layer < minLayer) minLayer = layer
  }
  if (!Number.isFinite(minLayer)) minLayer = 0

  const layers: string[][] = []
  for (const id of orderedIds) {
    const idx = (layerOf.get(id) ?? 0) - minLayer
    while (layers.length <= idx) layers.push([])
    layers[idx]!.push(id)
  }
  for (const layer of layers) {
    layer.sort(compareIds)
  }

  // Barycentre crossing minimization across forward and backward sweeps.
  const sortLayerByNeighbours = (
    layerIndex: number,
    refLayerIndex: number,
    neighbourMap: ReadonlyMap<string, readonly string[]>
  ) => {
    const current = layers[layerIndex]!
    const ref = layers[refLayerIndex]!
    const refPos = new Map<string, number>()
    ref.forEach((id, idx) => refPos.set(id, idx))

    const currentPos = new Map<string, number>()
    current.forEach((id, idx) => currentPos.set(id, idx))

    const scores = new Map<string, number>()
    for (const id of current) {
      const neighbours = neighbourMap.get(id) ?? []
      let sum = 0
      let count = 0
      for (const neighbour of neighbours) {
        const pos = refPos.get(neighbour)
        if (pos !== undefined) {
          sum += pos
          count += 1
        }
      }
      scores.set(id, count > 0 ? sum / count : (currentPos.get(id) ?? 0))
    }

    current.sort((a, b) => {
      const diff = (scores.get(a) ?? 0) - (scores.get(b) ?? 0)
      if (Math.abs(diff) > 1e-6) return diff
      return compareIds(a, b)
    })
  }

  if (layers.length > 1) {
    for (let pass = 0; pass < MAX_BARYCENTRE_PASSES; pass += 1) {
      for (let l = 1; l < layers.length; l += 1) {
        sortLayerByNeighbours(l, l - 1, incoming)
      }
      for (let l = layers.length - 2; l >= 0; l -= 1) {
        sortLayerByNeighbours(l, l + 1, outgoing)
      }
    }
  }

  return layers
}

function positionLayeredNodes(
  layers: readonly (readonly string[])[],
  sizes: ServiceSizes,
  orientation: ServiceMapOrientation,
  offsets: ServiceMapOffsets
): ServicePositions {
  const positions: ServicePositions = new Map()
  if (layers.length === 0) return positions

  if (orientation === 'lr') {
    let cursorX = 0
    for (const layer of layers) {
      let colWidth = SERVICE_PILL_WIDTH
      let totalHeight = 0
      for (let i = 0; i < layer.length; i += 1) {
        const size = pillSize(sizes, layer[i]!)
        if (size.width > colWidth) colWidth = size.width
        totalHeight += size.height
        if (i > 0) totalHeight += CROSS_GAP_LR
      }
      const centerX = cursorX + colWidth / 2
      let cursorY = -totalHeight / 2
      for (const id of layer) {
        const size = pillSize(sizes, id)
        const offset = offsets.get(id)
        const dx = offset && Number.isFinite(offset.dx) ? offset.dx : 0
        const dy = offset && Number.isFinite(offset.dy) ? offset.dy : 0
        positions.set(id, {
          x: centerX + dx,
          y: cursorY + size.height / 2 + dy,
        })
        cursorY += size.height + CROSS_GAP_LR
      }
      cursorX += colWidth + LAYER_GAP_LR
    }
    return positions
  }

  let cursorY = 0
  for (const layer of layers) {
    let rowHeight = SERVICE_PILL_HEIGHT
    let totalWidth = 0
    for (let i = 0; i < layer.length; i += 1) {
      const size = pillSize(sizes, layer[i]!)
      if (size.height > rowHeight) rowHeight = size.height
      totalWidth += size.width
      if (i > 0) totalWidth += CROSS_GAP_TB
    }
    const centerY = cursorY + rowHeight / 2
    let cursorX = -totalWidth / 2
    for (const id of layer) {
      const size = pillSize(sizes, id)
      const offset = offsets.get(id)
      const dx = offset && Number.isFinite(offset.dx) ? offset.dx : 0
      const dy = offset && Number.isFinite(offset.dy) ? offset.dy : 0
      positions.set(id, {
        x: cursorX + size.width / 2 + dx,
        y: centerY + dy,
      })
      cursorX += size.width + CROSS_GAP_TB
    }
    cursorY += rowHeight + LAYER_GAP_TB
  }
  return positions
}

function routeHorizontalEdge(
  startX: number,
  startY: number,
  endX: number,
  endY: number,
  dir: 1 | -1,
  bow: number,
  straightBend: number
): string {
  if (bow === 0) {
    return `M${startX},${startY} C${startX + dir * straightBend},${startY} ${endX - dir * straightBend},${endY} ${endX},${endY}`
  }
  const midX = (startX + endX) / 2
  const midY = (startY + endY) / 2 + bow * 0.78
  const handle = Math.min(28, Math.abs(endX - startX) * 0.22)
  return `M${startX},${startY} C${startX + dir * handle},${startY} ${midX - dir * handle},${midY} ${midX},${midY} C${midX + dir * handle},${midY} ${endX - dir * handle},${endY} ${endX},${endY}`
}

function routeVerticalEdge(
  startX: number,
  startY: number,
  endX: number,
  endY: number,
  dir: 1 | -1,
  bow: number,
  straightBend: number
): string {
  if (bow === 0) {
    return `M${startX},${startY} C${startX},${startY + dir * straightBend} ${endX},${endY - dir * straightBend} ${endX},${endY}`
  }
  const midX = (startX + endX) / 2 + bow * 0.78
  const midY = (startY + endY) / 2
  const handle = Math.min(28, Math.abs(endY - startY) * 0.22)
  return `M${startX},${startY} C${startX},${startY + dir * handle} ${midX},${midY - dir * handle} ${midX},${midY} C${midX},${midY + dir * handle} ${endX},${endY - dir * handle} ${endX},${endY}`
}

function routeEdgePath(
  sourceID: string,
  targetID: string,
  source: ServicePoint,
  sourceSize: ServiceSize,
  target: ServicePoint,
  targetSize: ServiceSize,
  orientation: ServiceMapOrientation,
  reciprocal: boolean
): string {
  if (sourceID === targetID) {
    const startX = source.x + sourceSize.width / 2 + EDGE_CLEARANCE
    const y = source.y
    return `M${startX},${y - 7} C${startX + 20},${y - 7} ${startX + 34},${y - 18} ${startX + 34},${y} C${startX + 34},${y + 18} ${startX + 20},${y + 7} ${startX},${y + 7}`
  }

  const pairSign = sourceID < targetID ? -1 : 1
  const dx = target.x - source.x
  const dy = target.y - source.y

  if (orientation === 'lr') {
    const minHorizontalSpan = (sourceSize.width + targetSize.width) / 2 + 12
    const portOffset = reciprocal ? pairSign * RECIPROCAL_PORT_OFFSET_LR : 0
    if (dx >= minHorizontalSpan * 0.45) {
      const startX = source.x + sourceSize.width / 2 + EDGE_CLEARANCE
      const startY = source.y + portOffset
      const endX = target.x - targetSize.width / 2 - EDGE_CLEARANCE
      const endY = target.y + portOffset
      const bend = Math.max(28, Math.abs(endX - startX) * 0.45)
      const bow = reciprocal ? pairSign * RECIPROCAL_BOW_OFFSET : 0
      return routeHorizontalEdge(startX, startY, endX, endY, 1, bow, bend)
    }
    if (-dx >= minHorizontalSpan * 0.45) {
      const startX = source.x - sourceSize.width / 2 - EDGE_CLEARANCE
      const startY = source.y + portOffset
      const endX = target.x + targetSize.width / 2 + EDGE_CLEARANCE
      const endY = target.y + portOffset
      const span = Math.abs(startX - endX)
      const bend = Math.max(32, span * 0.42)
      const bow = reciprocal
        ? pairSign * RECIPROCAL_BOW_OFFSET
        : Math.abs(dy) < SERVICE_PILL_HEIGHT * 1.4
          ? -Math.min(68, 28 + span * 0.08)
          : 0
      return routeHorizontalEdge(startX, startY, endX, endY, -1, bow, bend)
    }
    // Nodes overlap horizontally, so route cleanly between top and bottom ports.
    const startY =
      dy >= 0
        ? source.y + sourceSize.height / 2 + EDGE_CLEARANCE
        : source.y - sourceSize.height / 2 - EDGE_CLEARANCE
    const endY =
      dy >= 0
        ? target.y - targetSize.height / 2 - EDGE_CLEARANCE
        : target.y + targetSize.height / 2 + EDGE_CLEARANCE
    const sideOffset = reciprocal ? pairSign * 14 : 0
    const startX = source.x + sideOffset
    const endX = target.x + sideOffset
    const bend = Math.max(24, Math.abs(endY - startY) * 0.45)
    const dir = dy >= 0 ? 1 : -1
    const bow = reciprocal ? pairSign * 18 : 0
    return routeVerticalEdge(startX, startY, endX, endY, dir, bow, bend)
  }

  // Top-to-bottom orientation mirrors left-to-right routing.
  const minVerticalSpan = (sourceSize.height + targetSize.height) / 2 + 10
  const portOffset = reciprocal ? pairSign * RECIPROCAL_PORT_OFFSET_TB : 0
  if (dy >= minVerticalSpan * 0.45) {
    const startX = source.x + portOffset
    const startY = source.y + sourceSize.height / 2 + EDGE_CLEARANCE
    const endX = target.x + portOffset
    const endY = target.y - targetSize.height / 2 - EDGE_CLEARANCE
    const bend = Math.max(24, Math.abs(endY - startY) * 0.45)
    const bow = reciprocal ? pairSign * RECIPROCAL_BOW_OFFSET : 0
    return routeVerticalEdge(startX, startY, endX, endY, 1, bow, bend)
  }
  if (-dy >= minVerticalSpan * 0.45) {
    const startX = source.x + portOffset
    const startY = source.y - sourceSize.height / 2 - EDGE_CLEARANCE
    const endX = target.x + portOffset
    const endY = target.y + targetSize.height / 2 + EDGE_CLEARANCE
    const span = Math.abs(startY - endY)
    const bend = Math.max(28, span * 0.42)
    const bow = reciprocal
      ? pairSign * RECIPROCAL_BOW_OFFSET
      : Math.abs(dx) < SERVICE_PILL_WIDTH * 1.1
        ? -Math.min(72, 28 + span * 0.08)
        : 0
    return routeVerticalEdge(startX, startY, endX, endY, -1, bow, bend)
  }
  const startX =
    dx >= 0
      ? source.x + sourceSize.width / 2 + EDGE_CLEARANCE
      : source.x - sourceSize.width / 2 - EDGE_CLEARANCE
  const endX =
    dx >= 0
      ? target.x - targetSize.width / 2 - EDGE_CLEARANCE
      : target.x + targetSize.width / 2 + EDGE_CLEARANCE
  const sideOffset = reciprocal ? pairSign * 8 : 0
  const startY = source.y + sideOffset
  const endY = target.y + sideOffset
  const bend = Math.max(28, Math.abs(endX - startX) * 0.45)
  const dir = dx >= 0 ? 1 : -1
  const bow = reciprocal ? pairSign * 16 : 0
  return routeHorizontalEdge(startX, startY, endX, endY, dir, bow, bend)
}

/**
 * Deterministic layered DAG layout with compact service pills, barycentre
 * crossing minimization, persisted user offsets on connected nodes, and a
 * separate horizontal shelf below for standalone services.
 */
export function partitionServicesByConnections(
  services: readonly ServiceSummary[],
  connections: readonly ServiceConnection[]
) {
  const validIds = new Set(services.map(serviceIdentity))
  const connectedIds = new Set<string>()
  for (const edge of connections) {
    const sourceID = serviceIdentity(edge.source)
    const targetID = serviceIdentity(edge.target)
    if (!validIds.has(sourceID) || !validIds.has(targetID)) continue
    connectedIds.add(sourceID)
    connectedIds.add(targetID)
  }
  const connected: ServiceSummary[] = []
  const standalone: ServiceSummary[] = []
  for (const node of services) {
    if (connectedIds.has(serviceIdentity(node))) {
      connected.push(node)
    } else {
      standalone.push(node)
    }
  }
  return { connected, standalone, connectedIds }
}

export function serviceGraphLayout(
  services: readonly ServiceSummary[],
  connections: readonly ServiceConnection[],
  sizes: ServiceSizes,
  viewport: ServiceSize,
  options: ServiceLayoutOptions = {}
): ServiceLayout {
  const orientation = options.orientation ?? 'lr'
  const offsets = options.offsets ?? new Map()
  const sorted = [...services].sort(compareServices)
  const validIds = new Set(sorted.map(serviceIdentity))

  const outgoing = new Map<string, string[]>()
  const incoming = new Map<string, string[]>()
  const seenPairs = new Set<string>()

  for (const edge of connections) {
    const sourceID = serviceIdentity(edge.source)
    const targetID = serviceIdentity(edge.target)
    if (!validIds.has(sourceID) || !validIds.has(targetID)) continue
    const pairKey = connectionIdentity(edge)
    if (seenPairs.has(pairKey)) continue
    seenPairs.add(pairKey)
    if (sourceID === targetID) continue
    let outList = outgoing.get(sourceID)
    if (!outList) {
      outList = []
      outgoing.set(sourceID, outList)
    }
    outList.push(targetID)
    let inList = incoming.get(targetID)
    if (!inList) {
      inList = []
      incoming.set(targetID, inList)
    }
    inList.push(sourceID)
  }

  const {
    connected,
    standalone: standaloneServices,
    connectedIds,
  } = partitionServicesByConnections(sorted, connections)

  const layers = assignLayers(connected, outgoing, incoming)
  const positions = positionLayeredNodes(layers, sizes, orientation, offsets)
  const connectedBounds = serviceGraphBounds(positions, sizes)

  let standaloneShelfY: number | null = null
  let standaloneShelfLeft = 0

  if (standaloneServices.length > 0) {
    const usableWidth = Math.max(
      SERVICE_PILL_WIDTH,
      Math.min(Math.max(viewport.width - SERVICE_MAP_PADDING * 2, 0), 1120)
    )
    const connectedWidth = connectedBounds
      ? connectedBounds.right - connectedBounds.left
      : 0
    const maxColsByWidth = Math.max(
      1,
      Math.floor(
        (Math.max(usableWidth, connectedWidth) + SHELF_GAP_X) /
          (SERVICE_PILL_WIDTH + SHELF_GAP_X)
      )
    )
    let cols = Math.min(standaloneServices.length, maxColsByWidth)
    if (connected.length === 0 && standaloneServices.length > 6) {
      const ratio =
        viewport.height > 0
          ? Math.max(0.8, viewport.width / viewport.height)
          : 1.5
      const balanced = Math.max(
        1,
        Math.ceil(Math.sqrt(standaloneServices.length * ratio * 0.55))
      )
      cols = Math.min(
        standaloneServices.length,
        Math.max(1, Math.min(maxColsByWidth, balanced))
      )
    }
    const rowCount = Math.ceil(standaloneServices.length / cols)
    const shelfWidth = cols * SERVICE_PILL_WIDTH + (cols - 1) * SHELF_GAP_X
    const centerX = connectedBounds
      ? (connectedBounds.left + connectedBounds.right) / 2
      : 0
    standaloneShelfLeft = centerX - shelfWidth / 2
    standaloneShelfY = connectedBounds
      ? connectedBounds.bottom + SHELF_MARGIN_TOP
      : -(rowCount * SERVICE_PILL_HEIGHT + (rowCount - 1) * SHELF_GAP_Y) / 2

    for (let index = 0; index < standaloneServices.length; index += 1) {
      const node = standaloneServices[index]!
      const id = serviceIdentity(node)
      const col = index % cols
      const row = Math.floor(index / cols)
      const size = pillSize(sizes, id)
      positions.set(id, {
        x:
          standaloneShelfLeft +
          col * (SERVICE_PILL_WIDTH + SHELF_GAP_X) +
          size.width / 2,
        y:
          standaloneShelfY +
          row * (SERVICE_PILL_HEIGHT + SHELF_GAP_Y) +
          size.height / 2,
      })
    }
  }

  const paths = new Map<string, string>()
  for (const edge of connections) {
    const sourceID = serviceIdentity(edge.source)
    const targetID = serviceIdentity(edge.target)
    const source = positions.get(sourceID)
    const target = positions.get(targetID)
    if (!source || !target) continue
    const reverseKey = JSON.stringify([targetID, sourceID])
    const reciprocal = sourceID !== targetID && seenPairs.has(reverseKey)
    paths.set(
      connectionIdentity(edge),
      routeEdgePath(
        sourceID,
        targetID,
        source,
        pillSize(sizes, sourceID),
        target,
        pillSize(sizes, targetID),
        orientation,
        reciprocal
      )
    )
  }

  return {
    positions,
    paths,
    connectedIds,
    standaloneServices,
    standaloneShelfY,
    standaloneShelfLeft,
  }
}
