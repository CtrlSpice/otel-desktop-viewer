import { getContext, onDestroy, onMount, setContext } from 'svelte'
import { telemetryAPI } from '@/services/telemetry-service'
import { getDataChanges } from '@/contexts/data-changes.svelte'
import { getTimeContextOptional } from '@/contexts/time-context.svelte'
import { createRefreshCoordinator } from '@/services/refresh-coordinator'
import { createRead } from '@/services/reads'

export type NavigationCounts = Partial<
  Record<'home' | 'traces' | 'metrics' | 'logs' | 'evals', number>
>
const key = Symbol('navigation-counts')

function maxTimestampNs(timestamps: readonly (bigint | null)[]): bigint | null {
  let max: bigint | null = null
  for (const timestamp of timestamps) {
    if (timestamp !== null && (max === null || timestamp > max)) {
      max = timestamp
    }
  }
  return max
}

/** A database-wide reading, independent of route filters and incoming telemetry. */
export function createNavigationCounts() {
  const time = getTimeContextOptional()
  let counts = $state<NavigationCounts>({})
  let homeCounts = $state<NavigationCounts | null>(null)
  let homeSearchActive = $state(false)
  let homeLinks = $state<Partial<Record<keyof NavigationCounts, string>>>({})
  const statsRead = createRead<
    Awaited<ReturnType<typeof telemetryAPI.getStats>>
  >({ group: null })
  const homeRead = createRead<number>({ group: null })
  async function fetchCounts() {
    function publish(value: NavigationCounts) {
      counts = { ...counts, ...value }
    }
    await Promise.allSettled([
      statsRead.load(
        signal => telemetryAPI.getStats(signal),
        stats => {
          publish({
            traces: stats.traces.traceCount,
            metrics: stats.metrics.metricCount,
            logs: stats.logs.logCount,
          })
          time?.setLatestDataNs(
            maxTimestampNs([
              stats.traces.lastReceived,
              stats.logs.lastReceived,
              stats.metrics.lastReceived,
            ])
          )
        }
      ),
      homeRead.load(
        signal => telemetryAPI.getServiceCount(signal),
        home => publish({ home })
      ),
    ])
  }
  const coordinator = createRefreshCoordinator(fetchCounts)
  const refresh = coordinator.request
  function resetForSession() {
    counts = {}
    homeCounts = null
    homeLinks = {}
    homeSearchActive = false
    statsRead.clear()
    homeRead.clear()
    time?.resetSessionLatestData()
  }
  const changes = getDataChanges()
  if (changes) {
    onDestroy(changes.subscribeSession(resetForSession))
    onDestroy(changes.subscribe(() => void refresh()))
  }
  const state = {
    get counts() {
      return homeCounts ? { ...counts, ...homeCounts } : counts
    },
    get matching() {
      return homeCounts !== null && homeSearchActive
    },
    get links() {
      return homeLinks
    },
    setHomeCounts(
      value: NavigationCounts | null,
      links: typeof homeLinks = {},
      searchActive = false
    ) {
      homeCounts = value
      homeLinks = links
      homeSearchActive = searchActive
    },
    refresh,
  }
  setContext(key, state)
  onMount(() => {
    void refresh()
  })
  onDestroy(() => {
    coordinator.dispose()
  })
  return state
}

export function getNavigationCounts() {
  return getContext<ReturnType<typeof createNavigationCounts> | undefined>(key)
}
