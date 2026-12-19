// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest'
import {
  SERVICE_MAP_OFFSETS_KEY,
  SERVICE_MAP_ORIENTATION_KEY,
  serviceMapPreferences,
} from './service-map-preferences.svelte'

describe('service-map-preferences', () => {
  beforeEach(() => {
    localStorage.clear()
    serviceMapPreferences.syncFromStorage()
  })

  it('defaults to lr orientation and empty offsets', () => {
    expect(serviceMapPreferences.orientation).toBe('lr')
    expect(serviceMapPreferences.offsets.size).toBe(0)
  })

  it('persists offsets and clears them when switching orientation', () => {
    serviceMapPreferences.setOffset('svc-a', { dx: 24, dy: -12 })
    expect(serviceMapPreferences.offsets.get('svc-a')).toEqual({
      dx: 24,
      dy: -12,
    })
    expect(
      JSON.parse(localStorage.getItem(SERVICE_MAP_OFFSETS_KEY) ?? '[]')
    ).toEqual([['svc-a', 24, -12]])

    // Clicking the active orientation keeps offsets.
    serviceMapPreferences.setOrientation('lr')
    expect(serviceMapPreferences.offsets.get('svc-a')).toEqual({
      dx: 24,
      dy: -12,
    })

    // Switching orientation clears offsets and persists new direction.
    serviceMapPreferences.setOrientation('tb')
    expect(serviceMapPreferences.orientation).toBe('tb')
    expect(localStorage.getItem(SERVICE_MAP_ORIENTATION_KEY)).toBe('tb')
    expect(serviceMapPreferences.offsets.size).toBe(0)
  })

  it('clears offsets explicitly via clearOffsets', () => {
    serviceMapPreferences.setOffset('svc-b', { dx: 10, dy: 20 })
    serviceMapPreferences.clearOffsets()
    expect(serviceMapPreferences.offsets.size).toBe(0)
    expect(localStorage.getItem(SERVICE_MAP_OFFSETS_KEY)).toBeNull()
  })
})
