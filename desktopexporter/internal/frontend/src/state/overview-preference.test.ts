// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'

const KEY = 'odv.overviewOpen'

async function freshPreference() {
  vi.resetModules()
  return (await import('./overview-preference.svelte')).overviewPreference
}

describe('overview visibility preference', () => {
  beforeEach(() => localStorage.clear())

  it('defaults to true when unset and restores persisted open and closed states', async () => {
    expect((await freshPreference()).open).toBe(true)

    localStorage.setItem(KEY, 'false')
    expect((await freshPreference()).open).toBe(false)

    localStorage.setItem(KEY, 'true')
    expect((await freshPreference()).open).toBe(true)
  })

  it('persists toggles and explicit setOpen updates under odv.overviewOpen', async () => {
    const pref = await freshPreference()
    expect(pref.open).toBe(true)

    pref.toggle()
    expect(pref.open).toBe(false)
    expect(localStorage.getItem(KEY)).toBe('false')
    expect((await freshPreference()).open).toBe(false)

    pref.setOpen(true)
    expect(pref.open).toBe(true)
    expect(localStorage.getItem(KEY)).toBe('true')
    expect((await freshPreference()).open).toBe(true)
  })

  it('syncs from updated storage without overriding in-memory state when storage throws', async () => {
    const pref = await freshPreference()
    localStorage.setItem(KEY, 'false')
    pref.syncFromStorage()
    expect(pref.open).toBe(false)

    const readSpy = vi
      .spyOn(Storage.prototype, 'getItem')
      .mockImplementation(() => {
        throw new DOMException('Blocked', 'SecurityError')
      })
    const writeSpy = vi
      .spyOn(Storage.prototype, 'setItem')
      .mockImplementation(() => {
        throw new DOMException('QuotaExceeded', 'QuotaExceededError')
      })
    try {
      pref.syncFromStorage()
      expect(pref.open).toBe(false)
      pref.toggle()
      expect(pref.open).toBe(true)
    } finally {
      readSpy.mockRestore()
      writeSpy.mockRestore()
    }

    vi.stubGlobal('localStorage', undefined)
    try {
      const noStoragePref = await freshPreference()
      expect(noStoragePref.open).toBe(true)
      noStoragePref.toggle()
      expect(noStoragePref.open).toBe(false)
      noStoragePref.syncFromStorage()
      expect(noStoragePref.open).toBe(false)
    } finally {
      vi.unstubAllGlobals()
    }
  })
})
