// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  getSeriesPalette,
  SERIES_COLOR_COUNT,
  SERIES_PALETTE_VERSION,
  THEMES,
} from '@/themes'
import { ColorSlotAllocator, colorIdentityHash } from './color-slots'
import { AUTOMATIC_COLOR_VERSION } from '@/themes/service-ink-slots'

const SIZE = SERIES_COLOR_COUNT

describe('colour-slot allocation', () => {
  it('hashes into the preferred bright pool and probes past saved and reserved colours', () => {
    const preferred = [18, 3, 22, 7, 11]
    const identity = 'new-service'
    const start = colorIdentityHash(identity) % preferred.length
    const expected = preferred[start]!
    const fresh = new ColorSlotAllocator(SIZE)
    expect(fresh.assign(identity, new Set(), preferred)).toBe(expected)
    const saved = new ColorSlotAllocator(SIZE, [['existing', expected]])
    const reserved = preferred[(start + 1) % preferred.length]!
    expect(saved.assign(identity, new Set([reserved]), preferred)).toBe(
      preferred[(start + 2) % preferred.length]
    )
    expect(saved.assign('existing', new Set(), preferred)).toBe(expected)
  })
  it('starts at the stable hash and probes forward without moving owners', () => {
    const start = colorIdentityHash('new-service') % SIZE
    const slots = new ColorSlotAllocator(SIZE, [['existing-service', start]])
    expect(slots.assign('new-service')).toBe((start + 1) % SIZE)
    expect(slots.assign('existing-service')).toBe(start)
    expect(slots.assign('new-service')).toBe((start + 1) % SIZE)
    expect(slots.reuses()).toEqual([])
  })

  it('fills every slot before reuse and preserves every previous assignment', () => {
    const slots = new ColorSlotAllocator(SIZE)
    for (let i = 0; i < SIZE; i++) slots.assign(`service-${i}`)
    const before = slots.snapshot()
    expect(new Set(before.map(([, slot]) => slot)).size).toBe(SIZE)
    slots.assign('overflow')
    expect(slots.snapshot().slice(0, SIZE)).toEqual(before)
    expect(slots.reuses()).toHaveLength(1)
    expect(slots.reuses()[0]!.identities).toContain('overflow')
  })

  it('restores saved assignments independently of subsequent encounter order', () => {
    const first = new ColorSlotAllocator(SIZE)
    first.assign('api-1')
    first.assign('api-2')
    const restored = new ColorSlotAllocator(SIZE, first.snapshot())
    expect(restored.assign('api-2')).toBe(first.assign('api-2'))
    expect(restored.assign('api-1')).toBe(first.assign('api-1'))
  })

  it('keeps exact identities, including case, whitespace and Unicode', () => {
    const slots = new ColorSlotAllocator(SIZE)
    const identities = ['api', 'API', 'api ', '', '服務', '__proto__']
    for (const identity of identities) slots.assign(identity)
    expect(slots.snapshot().map(([identity]) => identity)).toEqual(identities)
    expect(new Set(slots.snapshot().map(([, slot]) => slot)).size).toBe(
      identities.length
    )
    expect(colorIdentityHash('api')).not.toBe(colorIdentityHash('api '))
  })

  it('uses theme-independent logical slots, not stored hex colours', () => {
    const slots = new ColorSlotAllocator(SIZE)
    const slot = slots.assign('worker')
    for (const theme of THEMES) {
      expect(getSeriesPalette(theme.id)[slot]).toMatch(/^#[0-9a-f]{6}$/)
      expect(slots.assign('worker')).toBe(slot)
    }
  })

  it('rejects invalid palette sizes', () => {
    for (const size of [0, -1, 2.5, Infinity, NaN]) {
      expect(() => new ColorSlotAllocator(size)).toThrow(RangeError)
    }
  })
})

describe('saved colour slots', () => {
  beforeEach(() => {
    localStorage.clear()
    vi.resetModules()
  })

  it('survives module reloads and separates services from metric scopes', async () => {
    const first = await import('./color-slots')
    const slot = first.identityColorSlot('worker', 'services')
    first.identityColorSlot('worker', 'metric:one')
    first.identityColorSlot('worker', 'metric:two')
    expect(localStorage.length).toBe(3)
    vi.resetModules()
    const restored = await import('./color-slots')
    expect(restored.identityColorSlot('worker', 'services')).toBe(slot)
    expect(restored.colorSlotReuses('services')).toEqual([])
  })

  it('validates saved entries and preserves valid slots', async () => {
    const key = `graph-colour-slots:${SERIES_PALETTE_VERSION}:${SIZE}:services:${AUTOMATIC_COLOR_VERSION}:compact-service-names-v1`
    localStorage.setItem(
      key,
      JSON.stringify([
        ['kept', 7],
        ['negative', -1],
        ['outside', SIZE],
        ['fraction', 1.5],
        ['text', '4'],
        [null, 3],
        ['extra', 2, 3],
        '__proto__',
      ])
    )
    const { identityColorSlot } = await import('./color-slots')
    expect(identityColorSlot('kept', 'services')).toBe(7)
    identityColorSlot('new', 'services')
    expect(JSON.parse(localStorage.getItem(key)!)).toHaveLength(2)
  })

  it('retains in-memory assignments when storage is blocked', async () => {
    const { identityColorSlot } = await import('./color-slots')
    const spy = vi
      .spyOn(Storage.prototype, 'setItem')
      .mockImplementation(() => {
        throw new Error('blocked')
      })
    try {
      const slot = identityColorSlot('worker', 'blocked')
      identityColorSlot('other', 'blocked')
      expect(identityColorSlot('worker', 'blocked')).toBe(slot)
    } finally {
      spy.mockRestore()
    }
  })

  it('merges newly saved owners before assigning another identity', async () => {
    const { identityColorSlot } = await import('./color-slots')
    const key = `graph-colour-slots:${SERIES_PALETTE_VERSION}:${SIZE}:services:${AUTOMATIC_COLOR_VERSION}:compact-service-names-v1`
    const existing = identityColorSlot('existing', 'services')
    const target = colorIdentityHash('new') % SIZE
    const otherSlot = target === existing ? (target + 1) % SIZE : target
    const saved: [string, number][] = JSON.parse(localStorage.getItem(key)!)
    saved.push(['another-tab', otherSlot])
    localStorage.setItem(key, JSON.stringify(saved))
    const next = identityColorSlot('new', 'services')
    expect(next).not.toBe(existing)
    expect(next).not.toBe(otherSlot)
    expect(identityColorSlot('existing', 'services')).toBe(existing)
    expect(JSON.parse(localStorage.getItem(key)!)).toContainEqual([
      'another-tab',
      otherSlot,
    ])
  })

  it('resolves the previously colliding evaluation services consistently', async () => {
    const { traceServiceColor } = await import('./trace-service-color')
    const one = traceServiceColor('claude-code-eval', 'madoromi-fuyu-yoru')
    const two = traceServiceColor('viewer-eval', 'madoromi-fuyu-yoru')
    expect(one).not.toBe(two)
    expect(traceServiceColor('claude-code-eval', 'madoromi-fuyu-yoru')).toBe(
      one
    )
    for (const theme of THEMES) {
      const slot = getSeriesPalette('madoromi-fuyu-yoru').indexOf(one)
      expect(traceServiceColor('claude-code-eval', theme.id)).toBe(
        getSeriesPalette(theme.id)[slot]
      )
    }
  })

  it('allocates collision-free bright slots for eval-families and eval-runs across resets', async () => {
    const { identityColorSlot, colorSlotReuses } = await import('./color-slots')
    const { AUTOMATIC_COLOR_SLOTS } = await import('@/themes/service-ink-slots')
    const families = [
      'family:claude',
      'family:gpt',
      'family:gemini',
      'family:deepseek',
      'family:qwen',
      'family:minimax',
      'family:glm',
      'family:other',
    ]
    const familySlots = families.map(f => identityColorSlot(f, 'eval-families'))
    expect(new Set(familySlots).size).toBe(families.length)
    for (const slot of familySlots) {
      expect(AUTOMATIC_COLOR_SLOTS).toContain(slot)
    }
    expect(colorSlotReuses('eval-families')).toEqual([])

    const runIDs = ['run-a', 'run-b', 'run-c', 'run-d']
    const runSlots = runIDs.map(id => identityColorSlot(id, 'eval-runs'))
    expect(new Set(runSlots).size).toBe(runIDs.length)
    for (const slot of runSlots) {
      expect(AUTOMATIC_COLOR_SLOTS).toContain(slot)
    }
    expect(colorSlotReuses('eval-runs')).toEqual([])
  })
})
