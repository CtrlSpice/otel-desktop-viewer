// Client router: read/write URL state via the History API.

import {
  EVAL_ITEM_QUERY_PARAMS,
  SIGNAL_ITEM_QUERY_PARAMS,
  type SignalItemQueryParam,
} from './query-params'

export type ItemQueryPatch = Partial<Record<SignalItemQueryParam, string>>

export type SignalName = 'traces' | 'metrics' | 'logs'

/**
 * How a URL write interacts with browser history.
 *
 * - `'push'` — new history entry; back returns to the previous URL.
 *   For navigation: selecting an item, switching signals, picking a tab.
 * - `'replace'` — overwrite the current entry; invisible to back.
 *   For adjustments: tweaking aggregation, scope, or the time window.
 *
 * The same vocabulary flows through every layer (router, query modules,
 * contexts) so the mode is never re-encoded or inverted along the way.
 */
export type HistoryMode = 'push' | 'replace'

export interface RouteQuery {
  [name: string]: string | undefined
}

export type Route = {
  path: string
  query: RouteQuery
}

function signalPath(signal: SignalName): string {
  return `/${signal}`
}

type RouteListener = () => void

const routeListeners = new Set<RouteListener>()

/**
 * Splits a URL into pathname and query params.
 *
 * @param href - full or relative URL string
 * @returns `{ path, query }` parsed from the href
 *
 * @example `/traces/abc?span=1` → `{ path: '/traces/abc', query: { span: '1' } }`
 */
export function parseRoute(href: string): Route {
  const url = new URL(href, 'http://local')
  return { path: url.pathname, query: Object.fromEntries(url.searchParams) }
}

/**
 * Builds a URL search string from a query record.
 *
 * @param query - flat string key/value map
 * @returns search string such as `?a=1&b=2`, or an empty string
 *
 * @remarks Empty, null, and undefined values are omitted.
 *
 * @example `{ a: '1' }` → `?a=1`
 */
export function buildSearch(
  query: Record<string, string | null | undefined>
): string {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== null && value !== '') {
      params.set(key, String(value))
    }
  }
  const search = params.toString()
  return search ? `?${search}` : ''
}

/**
 * Applies one or more query param updates without mutating the input.
 *
 * @param query - source query object
 * @param patch - param keys mapped to new values
 * @returns new query object
 *
 * @remarks Patch values of `null` or `undefined` clear those keys. A single-key patch is fine.
 */
export function withQueryPatch(
  query: RouteQuery,
  patch: Record<string, string | null | undefined>
): RouteQuery {
  const next = { ...query }
  for (const [name, value] of Object.entries(patch)) {
    const v = value ?? null
    if (v) next[name] = v
    else delete next[name]
  }
  return next
}

/**
 * Drops listed query keys without mutating the input.
 *
 * @param query - source query object
 * @param params - param keys to remove
 * @returns new query object
 *
 * @example Used to clear item-scoped params when the selected trace or metric changes.
 */
export function withoutParams(
  query: RouteQuery,
  params: readonly string[]
): RouteQuery {
  const next = { ...query }
  for (const param of params) delete next[param]
  return next
}

/**
 * Extracts the selected item id from a signal path.
 *
 * @param signal - traces, metrics, or logs
 * @param path - current URL pathname
 * @returns decoded item id, or `null` for the bare list path
 *
 * @example `('traces', '/traces/abc')` → `'abc'`
 * @example `('traces', '/traces')` → `null`
 */
export function signalIdFromPath(
  signal: SignalName,
  path: string
): string | null {
  const prefix = `${signalPath(signal)}/`
  if (!path.startsWith(prefix)) return null
  const segment = path.slice(prefix.length).split('/')[0]
  if (!segment) return null
  let id: string
  try {
    id = decodeURIComponent(segment)
  } catch (err) {
    if (err instanceof URIError) return null
    throw err
  }
  // Trace responses use lowercase, undashed OTLP IDs. Normalize accepted URL
  // spellings before selection and exact Details identity checks.
  if (
    signal === 'traces' &&
    /^(?:[\da-f]{32}|[\da-f]{8}(?:-[\da-f]{4}){3}-[\da-f]{12})$/i.test(id)
  )
    return id.replaceAll('-', '').toLowerCase()
  return id
}

/**
 * Returns the current browser URL as path and query.
 *
 * @returns live {@link Route}
 *
 * @remarks Reads `window.location`; no history writes.
 */
export function readRoute(): Route {
  return parseRoute(window.location.href)
}

function notifyRouteListeners(): void {
  // Subscription changes during notification apply to the next notification.
  for (const listener of Array.from(routeListeners)) listener()
}

if (typeof window !== 'undefined') {
  window.addEventListener('popstate', notifyRouteListeners)
}

/**
 * Registers for URL change notifications.
 *
 * @param onChange - callback invoked on subscribe and on every route change
 * @returns unsubscribe function
 *
 * @remarks Also fires on browser back/forward via `popstate`.
 */
export function subscribeToRoute(onChange: () => void): () => void {
  routeListeners.add(onChange)
  onChange()
  return () => {
    routeListeners.delete(onChange)
  }
}

/**
 * Updates the browser history entry for the current tab.
 *
 * @param to - destination URL (path plus optional search)
 * @param mode - {@link HistoryMode}; defaults to `'push'`
 *
 * @remarks Notifies route listeners after writing history.
 */
export function navigate(to: string, mode: HistoryMode = 'push'): void {
  history[mode === 'replace' ? 'replaceState' : 'pushState'](null, '', to)
  notifyRouteListeners()
}

/**
 * Navigates on the current path with an updated query.
 *
 * @param query - full query object for the current pathname
 * @param mode - {@link HistoryMode}; defaults to `'push'`
 *
 * @remarks Reads the live route, then delegates to {@link navigate}.
 */
export function navigateCurrentRoute(
  query: RouteQuery,
  mode: HistoryMode = 'push'
): void {
  const route = readRoute()
  navigate(route.path + buildSearch(query), mode)
}

/**
 * Strips stale item-scoped params, then applies an optional caller patch.
 *
 * @remarks Used by {@link navigateToItem} and {@link itemHref}. Preserves the time window.
 */
export function mergeItemQuery(
  query: RouteQuery,
  itemQuery?: ItemQueryPatch
): RouteQuery {
  let next = withoutParams(query, [
    ...SIGNAL_ITEM_QUERY_PARAMS,
    ...EVAL_ITEM_QUERY_PARAMS,
  ])
  if (itemQuery) next = withQueryPatch(next, itemQuery)
  return next
}

/** Item links keep a search only within its owning signal workspace. */
function itemDestinationQuery(signal: SignalName): RouteQuery {
  const route = readRoute()
  const base = signalPath(signal)
  return route.path === base || route.path.startsWith(`${base}/`)
    ? route.query
    : withoutParams(route.query, ['q'])
}

/**
 * Builds an href for a signal item path with optional item-scoped query params.
 *
 * @param signal - traces, metrics, or logs
 * @param id - item id
 * @param itemQuery - optional scoped params (e.g. span, event) applied after strip
 * @param sourceQuery - query owned by the displayed reading; defaults to the current workspace
 */
export function itemHref(
  signal: SignalName,
  id: string,
  itemQuery?: ItemQueryPatch,
  sourceQuery: RouteQuery = itemDestinationQuery(signal)
): string {
  const query = mergeItemQuery(sourceQuery, itemQuery)
  const path = `${signalPath(signal)}/${encodeURIComponent(id)}`
  return path + buildSearch(query)
}

/** Builds a list href. Explicit query state belongs to the destination signal. */
export function signalHref(
  signal: SignalName,
  query: RouteQuery = itemDestinationQuery(signal)
): string {
  return signalPath(signal) + buildSearch(mergeItemQuery(query))
}

/** True when an anchor click should be handled by the client-side router. */
export function isPlainLeftClick(event: MouseEvent): boolean {
  return (
    !event.defaultPrevented &&
    event.button === 0 &&
    !event.metaKey &&
    !event.ctrlKey &&
    !event.shiftKey &&
    !event.altKey
  )
}

/**
 * Navigates to a signal item or bare list path.
 *
 * @param signal - traces, metrics, or logs
 * @param id - item id, or `null` for the list path
 * @param mode - {@link HistoryMode}; defaults to `'push'`
 * @param itemQuery - optional scoped params (e.g. span, event) applied after strip
 *
 * @remarks Clears all signal item-scoped params (span, event, metric view) and preserves the time window.
 */
export function navigateToItem(
  signal: SignalName,
  id: string | null,
  mode: HistoryMode = 'push',
  itemQuery?: ItemQueryPatch
): void {
  const query = mergeItemQuery(itemDestinationQuery(signal), itemQuery)
  const base = signalPath(signal)
  const path = id ? `${base}/${encodeURIComponent(id)}` : base
  navigate(path + buildSearch(query), mode)
}

/**
 * Navigates to the bare signal list path.
 *
 * @param signal - traces, metrics, or logs
 * @param mode - {@link HistoryMode}; defaults to `'push'`
 *
 * @example `navigateToSignal('traces')` → `/traces?start=...&end=...`
 */
export function navigateToSignal(
  signal: SignalName,
  mode: HistoryMode = 'push'
): void {
  navigateToItem(signal, null, mode)
}

const SESSION_BASE_ROUTES = ['/traces', '/metrics', '/logs', '/evals'] as const

const SESSION_SWITCH_STRIPPED_PARAMS = [
  ...SIGNAL_ITEM_QUERY_PARAMS,
  ...EVAL_ITEM_QUERY_PARAMS,
] as const

/**
 * Normalizes a route across a database switch: strips detail path segments and
 * item-scoped query params while preserving time and list-level params.
 */
export function sessionSwitchHref(route: Route): string {
  let path = '/'
  for (const base of SESSION_BASE_ROUTES) {
    if (route.path === base || route.path.startsWith(`${base}/`)) {
      path = base
      break
    }
  }
  const query = withoutParams(route.query, SESSION_SWITCH_STRIPPED_PARAMS)
  return path + buildSearch(query)
}
