export type ServiceMapOrientation = 'lr' | 'tb'
export type ServiceMapOffset = { dx: number; dy: number }
export type ServiceMapOffsets = ReadonlyMap<string, ServiceMapOffset>

export const SERVICE_MAP_ORIENTATION_KEY = 'odv.serviceMapOrientation'
export const SERVICE_MAP_OFFSETS_KEY = 'odv.serviceMapOffsets'
const MAX_STORED_OFFSETS = 200

function isValidOrientation(
  value: string | null
): value is ServiceMapOrientation {
  return value === 'lr' || value === 'tb'
}

function isSavedOffsetEntry(value: unknown): value is [string, number, number] {
  return (
    Array.isArray(value) &&
    value.length === 3 &&
    typeof value[0] === 'string' &&
    typeof value[1] === 'number' &&
    Number.isFinite(value[1]) &&
    typeof value[2] === 'number' &&
    Number.isFinite(value[2])
  )
}

function readStoredOrientation(): ServiceMapOrientation {
  try {
    const value = globalThis.localStorage?.getItem(SERVICE_MAP_ORIENTATION_KEY)
    return value && isValidOrientation(value) ? value : 'lr'
  } catch {
    return 'lr'
  }
}

function readStoredOffsets(): ServiceMapOffsets {
  try {
    const raw = globalThis.localStorage?.getItem(SERVICE_MAP_OFFSETS_KEY)
    if (!raw) return new Map()
    const parsed: unknown = JSON.parse(raw)
    if (!Array.isArray(parsed)) return new Map()
    const clean = new Map<string, ServiceMapOffset>()
    for (const entry of parsed) {
      if (clean.size >= MAX_STORED_OFFSETS) break
      if (!isSavedOffsetEntry(entry)) continue
      clean.set(entry[0], { dx: entry[1], dy: entry[2] })
    }
    return clean
  } catch {
    return new Map()
  }
}

function writeStoredOrientation(value: ServiceMapOrientation) {
  try {
    globalThis.localStorage?.setItem(SERVICE_MAP_ORIENTATION_KEY, value)
  } catch {
    // Ignore storage quota or blocked-storage errors.
  }
}

function writeStoredOffsets(value: ServiceMapOffsets) {
  try {
    const entries: [string, number, number][] = [...value.entries()].map(
      ([identity, offset]) => [identity, offset.dx, offset.dy]
    )
    if (entries.length === 0) {
      globalThis.localStorage?.removeItem(SERVICE_MAP_OFFSETS_KEY)
    } else {
      globalThis.localStorage?.setItem(
        SERVICE_MAP_OFFSETS_KEY,
        JSON.stringify(entries)
      )
    }
  } catch {
    // Ignore storage quota or blocked-storage errors.
  }
}

let orientation = $state<ServiceMapOrientation>(readStoredOrientation())
let offsets = $state<ServiceMapOffsets>(readStoredOffsets())

function setOrientation(next: ServiceMapOrientation) {
  if (next === orientation) return
  orientation = next
  offsets = new Map()
  writeStoredOrientation(next)
  writeStoredOffsets(offsets)
}

function setOffset(identity: string, offset: ServiceMapOffset) {
  const next = new Map(offsets)
  next.delete(identity)
  next.set(identity, offset)
  while (next.size > MAX_STORED_OFFSETS) {
    const oldest = next.keys().next().value
    if (oldest === undefined) break
    next.delete(oldest)
  }
  offsets = next
  writeStoredOffsets(offsets)
}

function clearOffsets() {
  offsets = new Map()
  writeStoredOffsets(offsets)
}

function syncFromStorage() {
  orientation = readStoredOrientation()
  offsets = readStoredOffsets()
}

export const serviceMapPreferences = {
  get orientation() {
    return orientation
  },
  get offsets() {
    return offsets
  },
  setOrientation,
  setOffset,
  clearOffsets,
  syncFromStorage,
}
