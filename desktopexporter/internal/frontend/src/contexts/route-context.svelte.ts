import { createContext } from 'svelte'
import {
  readRoute,
  signalIdFromPath,
  type ItemQueryPatch,
  subscribeToRoute,
  type Route,
  type SignalName,
} from '@/route'

const [getRouteContext, setRouteContext] = createContext<RouteContext>()

export interface RouteContext {
  readonly traceSelections: Map<string, Pick<ItemQueryPatch, 'span' | 'focus'>>
  get route(): Route
  queryFor(signal: SignalName): string | undefined
}

export function createRouteContext(): RouteContext {
  let route = $state<Route>(readRoute())
  const queries = $state<Partial<Record<SignalName, string>>>({})
  const traceSelections: RouteContext['traceSelections'] = new Map()
  function remember(current: Route) {
    const traceID = signalIdFromPath('traces', current.path)
    if (traceID) {
      const { span, focus } = current.query
      if (span || focus) traceSelections.set(traceID, { span, focus })
      else traceSelections.delete(traceID)
    }
    for (const signal of ['traces', 'metrics', 'logs'] as const) {
      if (
        current.path === `/${signal}` ||
        current.path.startsWith(`/${signal}/`)
      )
        queries[signal] = current.query.q ?? ''
    }
  }
  remember(readRoute())

  $effect(() => {
    return subscribeToRoute(() => {
      const current = readRoute()
      route = current
      remember(current)
    })
  })

  const ctx: RouteContext = {
    traceSelections,
    queryFor(signal) {
      return queries[signal] || undefined
    },
    get route() {
      return route
    },
  }

  setRouteContext(ctx)
  return ctx
}

export { getRouteContext }
export type { Route }
