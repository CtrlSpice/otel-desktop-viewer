import { createRead } from '@/services/reads'

// Keep the displayed record while a replacement is pending or when refreshing
// the same identity fails; clear it when switching to another identity fails.

export type DebouncedDetailFetcher<K, D> = {
  select(key: K | null, debounce?: boolean): void
  readonly data: D | null
  readonly loading: boolean
  readonly requestKey: number
  readonly error: string | null
  /** Refetch the current key; no-op when the key is null. */
  refresh(): void
}

export type CreateDebouncedDetailFetcherOptions<K, D> = {
  fetch: (key: K, signal: AbortSignal) => Promise<D>
  keysEqual: (a: K, b: K) => boolean
  sameIdentity?: (a: K, b: K) => boolean
  onError?: (key: K, error: Error) => void
  /** Quiet period after a key change, in milliseconds. */
  delayMs?: number
  fallbackErrorMessage?: string
}

export function createDebouncedDetailFetcher<K, D>(
  opts: CreateDebouncedDetailFetcherOptions<K, D>
): DebouncedDetailFetcher<K, D> {
  const delayMs = opts.delayMs ?? 150
  const sameIdentity = opts.sameIdentity ?? opts.keysEqual
  let key: K | null = null
  let displayed = $state.raw<{ key: K; value: D } | null>(null)
  const read = createRead<D>({
    errorMessage: opts.fallbackErrorMessage ?? 'Failed to load details',
  })

  function schedule(forKey: K, debounce = false) {
    void read.load(
      signal => opts.fetch(forKey, signal),
      value => {
        displayed = { key: forKey, value }
      },
      {
        delayMs: debounce ? delayMs : 0,
        onError: error => {
          if (displayed !== null && !sameIdentity(displayed.key, forKey)) {
            displayed = null
          }
          opts.onError?.(forKey, error)
        },
      }
    )
  }

  return {
    select(next: K | null, debounce = false) {
      if (next === null) {
        key = null
        displayed = null
        read.clear()
        return
      }
      if (key !== null && opts.keysEqual(key, next)) return
      key = next
      schedule(next, debounce)
    },
    get data() {
      return displayed?.value ?? null
    },
    get loading() {
      return read.pending
    },
    get requestKey() {
      return read.requestKey
    },
    get error() {
      return read.error
    },
    refresh() {
      const current = key
      if (current === null) return
      schedule(current)
    },
  }
}
