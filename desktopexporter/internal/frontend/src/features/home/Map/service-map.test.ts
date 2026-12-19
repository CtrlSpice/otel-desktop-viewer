import { describe, expect, it } from 'vitest'
import {
  SERVICE_PILL_HEIGHT,
  SERVICE_PILL_WIDTH,
  STANDALONE_HEADER_HEIGHT,
  connectionIdentity,
  constrainServiceGraph,
  fitServiceGraph,
  serviceGraphBounds,
  serviceGraphLayout,
  type ServicePositions,
} from './service-map'
import {
  serviceIdentity,
  type ServiceConnection,
  type ServiceSummary,
} from '@/services/discovery/discovery-types'

const service = (name: string, namespace = ''): ServiceSummary => ({
  serviceName: name,
  serviceNamespace: namespace,
  traceCount: 1,
  spanCount: 1,
  errorSpanCount: 0,
  logCount: 0,
  errorLogCount: 0,
  logSeverityCounts: {
    trace: 0,
    debug: 0,
    info: 0,
    warn: 0,
    error: 0,
    fatal: 0,
    other: 0,
  },
  metricCount: 0,
  dataPointCount: 0,
  exemplarCount: 0,
  lastSeen: null,
})

const edge = (
  source: ServiceSummary,
  target: ServiceSummary,
  errorSpanCount = 0
): ServiceConnection => ({
  source,
  target,
  spanCount: 1,
  traceCount: 1,
  errorSpanCount,
})

function expectNoOverlap(positions: ServicePositions) {
  const points = [...positions.values()]
  for (let i = 0; i < points.length; i += 1) {
    for (let j = i + 1; j < points.length; j += 1) {
      expect(
        Math.abs(points[i]!.x - points[j]!.x) >= SERVICE_PILL_WIDTH ||
          Math.abs(points[i]!.y - points[j]!.y) >= SERVICE_PILL_HEIGHT
      ).toBe(true)
    }
  }
}

describe('service graph layout', () => {
  it('fits every pill inside padded wide and tall viewports', () => {
    const bounds = serviceGraphBounds(
      new Map([
        ['a', { x: -500, y: 100 }],
        ['b', { x: 1800, y: 1200 }],
      ]),
      new Map([['b', { width: SERVICE_PILL_WIDTH, height: 80 }]])
    )!
    expect(bounds).toEqual({
      left: -500 - SERVICE_PILL_WIDTH / 2,
      right: 1800 + SERVICE_PILL_WIDTH / 2,
      top: 100 - SERVICE_PILL_HEIGHT / 2,
      bottom: 1240,
    })
    for (const viewport of [
      { width: 995, height: 1100 },
      { width: 1400, height: 400 },
      { width: 300, height: 500 },
    ]) {
      const { scale, translate } = fitServiceGraph(bounds, viewport)
      expect(bounds.left * scale + translate.x).toBeGreaterThanOrEqual(
        32 - 1e-9
      )
      expect(bounds.top * scale + translate.y).toBeCloseTo(32, 6)
      expect(bounds.right * scale + translate.x).toBeLessThanOrEqual(
        viewport.width - 32 + 1e-9
      )
      expect(bounds.bottom * scale + translate.y).toBeLessThanOrEqual(
        viewport.height - 32 + 1e-9
      )
    }
  })

  it('bounds extreme panning at different zoom levels without blocking ordinary movement', () => {
    const bounds = { left: 0, right: 600, top: 0, bottom: 200 }
    const viewport = { width: 800, height: 600 }
    const fit = fitServiceGraph(bounds, viewport)
    expect(fit.translate).toEqual({ x: 100, y: 32 })
    expect(
      constrainServiceGraph(bounds, viewport, fit.scale, fit.translate)
    ).toEqual(fit.translate)
    const far = constrainServiceGraph(bounds, viewport, 1, {
      x: 10000,
      y: -10000,
    })
    expect(far.x).toBeLessThan(viewport.width)
    expect(far.y).toBeGreaterThan(-200)
  })

  it('lays out connected layers left-to-right and top-to-bottom without overlap', () => {
    const gateway = service('gateway', 'prod')
    const orders = service('orders', 'prod')
    const payments = service('payments', 'prod')
    const connections = [edge(gateway, orders), edge(orders, payments, 1)]
    const services = [gateway, orders, payments]

    const lr = serviceGraphLayout(
      services,
      connections,
      new Map(),
      { width: 900, height: 500 },
      { orientation: 'lr' }
    )
    expectNoOverlap(lr.positions)
    expect(lr.positions.get(serviceIdentity(gateway))!.x).toBeLessThan(
      lr.positions.get(serviceIdentity(orders))!.x
    )
    expect(lr.positions.get(serviceIdentity(orders))!.x).toBeLessThan(
      lr.positions.get(serviceIdentity(payments))!.x
    )
    expect(lr.paths.size).toBe(2)
    expect(lr.paths.get(connectionIdentity(connections[0]!))).toContain('C')

    const tb = serviceGraphLayout(
      services,
      connections,
      new Map(),
      { width: 900, height: 500 },
      { orientation: 'tb' }
    )
    expectNoOverlap(tb.positions)
    expect(tb.positions.get(serviceIdentity(gateway))!.y).toBeLessThan(
      tb.positions.get(serviceIdentity(orders))!.y
    )
    expect(tb.positions.get(serviceIdentity(orders))!.y).toBeLessThan(
      tb.positions.get(serviceIdentity(payments))!.y
    )
  })

  it('handles cycles, reciprocal edges, and self-loops deterministically', () => {
    const a = service('alpha', 'core')
    const b = service('beta', 'core')
    const connections = [edge(a, b), edge(b, a), edge(a, a)]
    const layout = serviceGraphLayout(
      [b, a],
      connections,
      new Map(),
      { width: 800, height: 400 },
      { orientation: 'lr' }
    )
    expect(layout.connectedIds.size).toBe(2)
    expectNoOverlap(layout.positions)
    expect(layout.paths.size).toBe(3)
    const path0 = layout.paths.get(connectionIdentity(connections[0]!))
    const path1 = layout.paths.get(connectionIdentity(connections[1]!))
    expect(path0).toBeTruthy()
    expect(path1).toBeTruthy()
    expect(path0).not.toBe(path1)
  })

  it('applies persisted drag offsets to connected nodes', () => {
    const a = service('api')
    const b = service('db')
    const aId = serviceIdentity(a)
    const base = serviceGraphLayout(
      [a, b],
      [edge(a, b)],
      new Map(),
      { width: 800, height: 400 },
      { orientation: 'lr' }
    )
    const moved = serviceGraphLayout(
      [a, b],
      [edge(a, b)],
      new Map(),
      { width: 800, height: 400 },
      {
        orientation: 'lr',
        offsets: new Map([[aId, { dx: 40, dy: -25 }]]),
      }
    )
    expect(moved.positions.get(aId)).toEqual({
      x: base.positions.get(aId)!.x + 40,
      y: base.positions.get(aId)!.y - 25,
    })
    const key = connectionIdentity(edge(a, b))
    expect(moved.paths.get(key)).not.toBe(base.paths.get(key))
  })

  it('places standalone services on a tidy shelf underneath connected layers', () => {
    const api = service('api')
    const worker = service('worker')
    const cron = service('cron')
    const metrics = service('metrics')
    const layout = serviceGraphLayout(
      [api, worker, cron, metrics],
      [edge(api, worker)],
      new Map(),
      { width: 800, height: 500 },
      { orientation: 'lr' }
    )
    expectNoOverlap(layout.positions)
    expect(layout.connectedIds.size).toBe(2)
    expect(layout.standaloneServices.map(s => s.serviceName)).toEqual([
      'cron',
      'metrics',
    ])
    expect(layout.standaloneShelfY).not.toBeNull()
    const connectedMaxY = Math.max(
      layout.positions.get(serviceIdentity(api))!.y,
      layout.positions.get(serviceIdentity(worker))!.y
    )
    expect(layout.standaloneShelfY!).toBeGreaterThan(connectedMaxY)
    expect(layout.positions.get(serviceIdentity(cron))!.y).toBeGreaterThan(
      layout.standaloneShelfY! + STANDALONE_HEADER_HEIGHT - SERVICE_PILL_HEIGHT
    )
  })

  it('packs a page of standalone pills without overlap', () => {
    const standalones = Array.from({ length: 12 }, (_, idx) =>
      service(`svc-${idx}`)
    )
    const layout = serviceGraphLayout(
      standalones,
      [],
      new Map(),
      { width: 700, height: 500 },
      { orientation: 'lr' }
    )
    expect(layout.connectedIds.size).toBe(0)
    expect(layout.standaloneServices).toHaveLength(12)
    expectNoOverlap(layout.positions)
  })
})
