// @vitest-environment jsdom
import { describe, expect, it, vi, afterEach } from 'vitest'
import { tick } from 'svelte'
import { screen } from '@testing-library/svelte'
import type { TimeContext } from '@/contexts/time-context.svelte'
import {
  selectionToQueryRangeMs,
  selectionToQueryRangeNs,
  TIME_RANGE_PRESETS,
} from '@/contexts/time-context.svelte'
import { loadRecentTimeRanges, normalizeTimezone } from '@/utils/time'
import TimeProbe from '@/test/harnesses/TimeProbe.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import { navigate, parseRoute } from '@/route'

/** Renders the probe and returns the live time context it captured. */
function renderProbe(): TimeContext {
  let captured: TimeContext | undefined
  renderWithContexts(TimeProbe, {
    onContext: (context: TimeContext) => {
      captured = context
    },
  })
  if (!captured) throw new Error('TimeProbe did not report a context')
  return captured
}

function selectionType(): string {
  return screen.getByTestId('selection-type').textContent ?? ''
}

function selectionStart(): number {
  return Number(screen.getByTestId('selection-start').textContent)
}

function selectionEnd(): number {
  return Number(screen.getByTestId('selection-end').textContent)
}

function selectionDuration(): number {
  return Number(screen.getByTestId('selection-duration').textContent)
}

function reportedTz(): string {
  return screen.getByTestId('tz').textContent ?? ''
}

describe('time context default load', () => {
  it('defaults to the 1 hr preset and now anchor with no saved selection or URL params', () => {
    setTestUrl('/traces')
    const context = renderProbe()
    expect(selectionType()).toBe('preset')
    expect(selectionDuration()).toBe(3_600_000)
    expect(context.presetAnchor).toBe('now')
    expect(context.latestDataMs).toBeNull()
  })
})

describe('time context localStorage restore', () => {
  it('restores a saved custom selection from localStorage', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(111)
    expect(selectionEnd()).toBe(222)
  })

  it('falls back to All when the saved selection is corrupted JSON', () => {
    localStorage.setItem('time-selection', '{not valid json')
    setTestUrl('/traces')
    expect(() => renderProbe()).not.toThrow()
    expect(selectionType()).toBe('all')
  })

  it('does not migrate the old preset storage shape', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ type: 'preset', presetIndex: 2, durationMs: 900_000 })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('restores a preset from its duration', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ type: 'preset', durationMs: 900_000 })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('preset')
    expect(selectionDuration()).toBe(900_000)
  })

  for (const preset of TIME_RANGE_PRESETS) {
    if (preset.durationMs === undefined) continue
    it(`restores the current ${preset.label} preset`, () => {
      localStorage.setItem(
        'time-selection',
        JSON.stringify({
          type: 'preset',
          durationMs: preset.durationMs,
        })
      )
      setTestUrl('/traces')
      renderProbe()
      expect(selectionType()).toBe('preset')
      expect(selectionDuration()).toBe(preset.durationMs)
    })
  }

  it('rejects a duration that is not a preset', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'preset',
        durationMs: 123,
      })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('rejects saved selections with fields outside their exact variant', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: 111,
        end: 222,
        durationMs: 111,
      })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('rejects saved selections whose fields have the wrong runtime types', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'preset',
        durationMs: '900000',
      })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('rejects non-finite saved bounds', () => {
    localStorage.setItem(
      'time-selection',
      '{"type":"recent","start":null,"end":111}'
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('rejects fractional saved millisecond bounds', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ type: 'custom', start: 1.5, end: 2 })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('rejects reversed saved bounds', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ type: 'recent', start: 222, end: 111 })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('accepts bounds at the edge of the Date timestamp domain', () => {
    const maxDateTimestamp = 8_640_000_000_000_000
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: maxDateTimestamp - 1,
        end: maxDateTimestamp,
      })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionStart()).toBe(maxDateTimestamp - 1)
    expect(selectionEnd()).toBe(maxDateTimestamp)
  })

  it('rejects bounds outside the Date timestamp domain', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: 0,
        end: 8_640_000_000_000_001,
      })
    )
    setTestUrl('/traces')
    renderProbe()
    expect(selectionType()).toBe('all')
  })
})

describe('time context URL precedence', () => {
  it('prefers valid start/end URL params over a saved localStorage selection', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?start=333&end=444')
    renderProbe()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(333)
    expect(selectionEnd()).toBe(444)
  })

  it('prefers explicit time=all over localStorage and bounded params', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?time=all&start=333&end=444')
    renderProbe()
    expect(selectionType()).toBe('all')
  })

  it('keeps a bounded epoch-start URL as custom', () => {
    setTestUrl('/traces?start=0&end=444')
    renderProbe()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(0)
    expect(selectionEnd()).toBe(444)
  })

  it('falls back to localStorage when the URL is missing the end param', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?start=333')
    renderProbe()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(111)
    expect(selectionEnd()).toBe(222)
  })

  it('falls back to localStorage when the URL params are non-numeric', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?start=abc&end=def')
    renderProbe()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(111)
    expect(selectionEnd()).toBe(222)
  })

  it('falls back to localStorage when URL bounds exceed the Date domain', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?start=333&end=8640000000000001')
    renderProbe()
    expect(selectionStart()).toBe(111)
    expect(selectionEnd()).toBe(222)
  })

  it('falls back to localStorage when URL bounds are fractional milliseconds', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ start: 111, end: 222, type: 'custom' })
    )
    setTestUrl('/traces?start=333.5&end=444')
    renderProbe()
    expect(selectionStart()).toBe(111)
    expect(selectionEnd()).toBe(222)
  })
})

describe('time context setSelection', () => {
  it('updates the reactive selection', async () => {
    setTestUrl('/traces')
    const context = renderProbe()
    context.setSelection({ type: 'custom', start: 1000, end: 2000 })
    await tick()
    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(1000)
    expect(selectionEnd()).toBe(2000)
  })

  it('persists the selection to localStorage', () => {
    setTestUrl('/traces')
    const context = renderProbe()
    context.setSelection({ type: 'custom', start: 1000, end: 2000 })
    expect(JSON.parse(localStorage.getItem('time-selection')!)).toEqual({
      start: 1000,
      end: 2000,
      type: 'custom',
    })
  })

  it('records a custom time range', () => {
    setTestUrl('/traces')
    const context = renderProbe()
    context.setSelection({ type: 'custom', start: 1000, end: 2000 })
    const recents = loadRecentTimeRanges()
    expect(recents.some(r => r.start === 1000 && r.end === 2000)).toBe(true)
  })

  it('promotes a reused recent range', () => {
    localStorage.setItem(
      'datetime-filter-recent',
      JSON.stringify([
        { start: 1000, end: 2000, usedAt: 2 },
        { start: 3000, end: 4000, usedAt: 1 },
      ])
    )
    setTestUrl('/traces')
    const context = renderProbe()

    context.setSelection({ type: 'recent', start: 3000, end: 4000 })

    expect(loadRecentTimeRanges().map(range => range.start)).toEqual([
      3000, 1000,
    ])
  })

  it('mirrors the window into the URL without adding a history entry', () => {
    setTestUrl('/traces')
    const context = renderProbe()
    const before = window.history.length
    context.setSelection({ type: 'custom', start: 1000, end: 2000 })
    expect(window.history.length).toBe(before)
    const params = new URLSearchParams(window.location.search)
    expect(params.get('start')).toBe('1000')
    expect(params.get('end')).toBe('2000')
  })

  it('writes explicit time=all, clears bounds, and does not add a recent', () => {
    setTestUrl('/traces?start=1000&end=2000')
    const context = renderProbe()
    context.setSelection({ type: 'all' })
    const params = new URLSearchParams(window.location.search)
    expect(params.get('time')).toBe('all')
    expect(params.get('start')).toBeNull()
    expect(params.get('end')).toBeNull()
    expect(loadRecentTimeRanges()).toEqual([])
  })
})

describe('time context preset anchoring on write', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('mirrors a preset window ending at the current time with the preset duration', () => {
    const createdAt = new Date('2024-06-01T12:00:00Z').getTime()
    vi.useFakeTimers()
    vi.setSystemTime(createdAt)

    setTestUrl('/traces')
    const context = renderProbe()

    // Advance time between context creation and the write, to prove the
    // anchor is computed at write-time rather than at creation-time.
    const writtenAt = createdAt + 5 * 60_000
    vi.setSystemTime(writtenAt)

    const oneHourMs = 3_600_000
    context.setSelection({
      type: 'preset',
      durationMs: oneHourMs,
    })

    const params = new URLSearchParams(window.location.search)
    expect(params.get('end')).toBe(String(writtenAt))
    expect(params.get('start')).toBe(String(writtenAt - oneHourMs))
    expect(loadRecentTimeRanges()).toEqual([])
  })
})

describe('time context external URL adoption', () => {
  it('adopts a URL window changed behind its back as a custom selection', async () => {
    setTestUrl('/traces?start=100&end=200')
    renderProbe()
    expect(selectionType()).toBe('custom')

    window.history.replaceState(null, '', '/traces?start=500&end=900')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await tick()

    expect(selectionType()).toBe('custom')
    expect(selectionStart()).toBe(500)
    expect(selectionEnd()).toBe(900)
  })

  it('adopts explicit All after a bounded snapshot', async () => {
    setTestUrl('/traces?start=100&end=200')
    renderProbe()

    window.history.replaceState(null, '', '/traces?time=all')
    window.dispatchEvent(new PopStateEvent('popstate'))
    await tick()

    expect(selectionType()).toBe('all')
  })
})

describe('time context own-write echo', () => {
  it('keeps live presets across ordinary signal and item navigation', async () => {
    setTestUrl('/traces')
    const context = renderProbe()
    context.setSelection({ type: 'preset', durationMs: 300_000 })
    await tick()
    const query = window.location.search
    const writtenAt = Number(new URLSearchParams(query).get('end'))
    for (const path of ['/logs', '/logs/one', '/metrics', '/traces']) {
      navigate(path + query)
      await tick()
      expect(context.selection).toEqual({ type: 'preset', durationMs: 300_000 })
      expect(
        selectionToQueryRangeMs(context.selection, writtenAt + 300_000)
      ).toEqual({
        startTime: writtenAt,
        endTime: writtenAt + 300_000,
      })
    }
  })

  it('adopts an exact reading equal to the picker snapshot without changing the saved preset', async () => {
    setTestUrl('/')
    const context = renderProbe()
    context.setSelection({ type: 'preset', durationMs: 300_000 })
    await tick()
    const saved = localStorage.getItem('time-selection')
    const destination = '/logs' + window.location.search
    const query = parseRoute(destination).query
    context.adoptUrlWindow(query)
    navigate(destination)
    await tick()
    expect(
      selectionToQueryRangeMs(context.selection, Number(query.end) + 161)
    ).toEqual({
      startTime: Number(query.start),
      endTime: Number(query.end),
    })
    expect(context.selection.type).toBe('custom')
    expect(localStorage.getItem('time-selection')).toBe(saved)
  })

  it('does not re-adopt the URL window it just wrote as an external change', async () => {
    setTestUrl('/traces')
    const context = renderProbe()

    context.setSelection({
      type: 'preset',
      durationMs: 3_600_000,
    })
    await tick()
    expect(selectionType()).toBe('preset')

    // A popstate carrying the same window we just wrote (e.g. a stray
    // history event) must not flip the selection to 'custom'.
    window.dispatchEvent(new PopStateEvent('popstate'))
    await tick()

    expect(selectionType()).toBe('preset')
  })
})

describe('time context setTz', () => {
  it('updates the reactive tz and persists it to localStorage', async () => {
    setTestUrl('/traces')
    const context = renderProbe()
    context.setTz('UTC')
    await tick()
    expect(reportedTz()).toBe('UTC')
    expect(localStorage.getItem('time-tz')).toBe('UTC')
  })

  it('falls back to local when the saved tz value is invalid', () => {
    localStorage.setItem('time-tz', 'Mars/Standard')
    setTestUrl('/traces')
    renderProbe()
    expect(reportedTz()).toBe('local')
    expect(localStorage.getItem('time-tz')).toBeNull()
  })

  it('restores a named IANA timezone', () => {
    localStorage.setItem('time-tz', 'America/New_York')
    setTestUrl('/traces')
    renderProbe()
    expect(reportedTz()).toBe('America/New_York')
  })

  it('persists a canonical named IANA timezone', async () => {
    const timezone = normalizeTimezone('America/New_York')
    if (!timezone) throw new Error('Test runtime lacks America/New_York')
    setTestUrl('/traces')
    const context = renderProbe()
    context.setTz(timezone)
    await tick()
    expect(reportedTz()).toBe('America/New_York')
    expect(localStorage.getItem('time-tz')).toBe('America/New_York')
  })
})

describe('selectionToQueryRangeMs', () => {
  it('converts All to independently unbounded bounds', () => {
    expect(selectionToQueryRangeMs({ type: 'all' }, 1234)).toEqual({
      startTime: null,
      endTime: null,
    })
  })

  it('reanchors a finite preset every time it is converted', () => {
    const preset = {
      type: 'preset',
      durationMs: 300_000,
    } as const
    expect(selectionToQueryRangeMs(preset, 1_000_000)).toEqual({
      startTime: 700_000,
      endTime: 1_000_000,
    })
    expect(selectionToQueryRangeMs(preset, 1_060_000)).toEqual({
      startTime: 760_000,
      endTime: 1_060_000,
    })
  })

  it('clamps preset lower bound near epoch to 0', () => {
    expect(
      selectionToQueryRangeMs(
        { type: 'preset', durationMs: 3_600_000 },
        9_000_000,
        { presetAnchor: 'latest', latestDataMs: 1 }
      )
    ).toEqual({ startTime: 0, endTime: 1 })
  })

  it('keeps an epoch-start custom range bounded', () => {
    expect(
      selectionToQueryRangeMs({ type: 'custom', start: 0, end: 1000 }, 9999)
    ).toEqual({ startTime: 0, endTime: 1000 })
  })
})

describe('selectionToQueryRangeNs', () => {
  it('keeps All unbounded', () => {
    expect(selectionToQueryRangeNs({ type: 'all' }, 1234)).toEqual({
      startTime: null,
      endTime: null,
    })
  })

  it('converts picker milliseconds to absolute Unix nanoseconds', () => {
    expect(
      selectionToQueryRangeNs(
        { type: 'custom', start: 1_234, end: 5_678 },
        9999
      )
    ).toEqual({
      startTime: 1_234_000_000n,
      endTime: 5_678_000_000n,
    })
  })

  it('converts a relative preset using the supplied current time', () => {
    expect(
      selectionToQueryRangeNs(
        { type: 'preset', durationMs: 300_000 },
        1_000_000
      )
    ).toEqual({
      startTime: 700_000_000_000n,
      endTime: 1_000_000_000_000n,
    })
  })

  it('clamps negative bounds to epoch zero for the uint64 query domain', () => {
    expect(
      selectionToQueryRangeNs({ type: 'custom', start: -1, end: 0 }, 9999)
    ).toEqual({ startTime: 0n, endTime: 0n })
    expect(
      selectionToQueryRangeNs({ type: 'custom', start: -1, end: 5 }, 9999)
    ).toEqual({ startTime: 0n, endTime: 5_000_000n })
    expect(
      selectionToQueryRangeNs(
        { type: 'preset', durationMs: 3_600_000 },
        9_000_000,
        { presetAnchor: 'latest', latestDataMs: 1 }
      )
    ).toEqual({ startTime: 0n, endTime: 1_000_000n })
  })

  it('rejects fractional milliseconds instead of rounding an exact bound', () => {
    expect(() =>
      selectionToQueryRangeNs({ type: 'custom', start: 1.5, end: 2 }, 9999)
    ).toThrow(RangeError)
  })

  it('anchors presets to latestDataMs when presetAnchor is latest', () => {
    expect(
      selectionToQueryRangeNs(
        { type: 'preset', durationMs: 300_000 },
        9_000_000,
        { presetAnchor: 'latest', latestDataMs: 1_000_000 }
      )
    ).toEqual({
      startTime: 700_000_000_000n,
      endTime: 1_000_000_000_000n,
    })
  })

  it('clamps millisecond ceiling and Date bounds to 2^64 - 1 ns for uint64 RPC serialization', () => {
    const uint64Max = (1n << 64n) - 1n
    const latestCeilingMs = Number((uint64Max + 999_999n) / 1_000_000n)
    expect(
      selectionToQueryRangeNs(
        { type: 'preset', durationMs: 300_000 },
        9_000_000,
        { presetAnchor: 'latest', latestDataMs: latestCeilingMs }
      )
    ).toEqual({
      startTime: BigInt(latestCeilingMs - 300_000) * 1_000_000n,
      endTime: uint64Max,
    })

    const maxDateMs = 8_640_000_000_000_000
    expect(
      selectionToQueryRangeNs(
        { type: 'custom', start: maxDateMs - 1, end: maxDateMs },
        9_000_000
      )
    ).toEqual({
      startTime: uint64Max,
      endTime: uint64Max,
    })
  })
})

describe('time context presetAnchor and latestDataMs', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('restores a valid time-preset-anchor and discards invalid values', () => {
    localStorage.setItem('time-preset-anchor', 'latest')
    setTestUrl('/traces')
    expect(renderProbe().presetAnchor).toBe('latest')

    localStorage.setItem('time-preset-anchor', 'invalid')
    expect(renderProbe().presetAnchor).toBe('now')
    expect(localStorage.getItem('time-preset-anchor')).toBeNull()
  })

  it('auto-anchors historical databases to latest without locking localStorage', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    const historicalNs = BigInt(now - 6 * 86_400_000) * 1_000_000n + 1n
    context.setLatestDataNs(historicalNs)
    await tick()

    expect(context.latestDataMs).toBe(now - 6 * 86_400_000 + 1)
    expect(context.presetAnchor).toBe('latest')
    expect(localStorage.getItem('time-preset-anchor')).toBeNull()

    context.resetSessionLatestData()
    await tick()
    expect(context.latestDataMs).toBeNull()
    expect(context.presetAnchor).toBe('now')
  })

  it('keeps an explicit user anchor across session resets and syncs preset URLs', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    const latestMs = now - 86_400_000
    context.setLatestDataNs(BigInt(latestMs) * 1_000_000n)
    context.setPresetAnchor('now')
    await tick()

    expect(context.presetAnchor).toBe('now')
    expect(localStorage.getItem('time-preset-anchor')).toBe('now')

    context.setLatestDataNs(BigInt(latestMs - 1_000) * 1_000_000n)
    await tick()
    expect(context.presetAnchor).toBe('now')

    context.setPresetAnchor('latest')
    await tick()
    const params = new URLSearchParams(window.location.search)
    expect(params.get('end')).toBe(String(latestMs - 1_000))
    expect(params.get('start')).toBe(String(latestMs - 1_000 - 3_600_000))

    context.resetSessionLatestData()
    await tick()
    expect(context.presetAnchor).toBe('latest')
  })

  it('tracks lastPresetDurationMs and snaps custom or latest windows back to live', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    expect(context.lastPresetDurationMs).toBe(3_600_000)
    context.setSelection({ type: 'preset', durationMs: 300_000 })
    context.setPresetAnchor('latest')
    context.setSelection({ type: 'custom', start: now - 10_000, end: now })
    await tick()

    expect(context.lastPresetDurationMs).toBe(300_000)

    expect(context.snapToLiveWindow()).toBe(true)
    await tick()

    expect(context.presetAnchor).toBe('now')
    expect(localStorage.getItem('time-preset-anchor')).toBe('now')
    expect(context.selection).toEqual({ type: 'preset', durationMs: 300_000 })
    const params = new URLSearchParams(window.location.search)
    expect(params.get('start')).toBe(String(now - 300_000))
    expect(params.get('end')).toBe(String(now))
    expect(context.snapToLiveWindow()).toBe(false)

    context.setSelection({ type: 'all' })
    context.setPresetAnchor('latest')
    expect(context.snapToLiveWindow()).toBe(true)
    await tick()

    expect(context.presetAnchor).toBe('now')
    expect(context.selection).toEqual({ type: 'all' })
  })

  it('auto-anchors presets even after booting on a URL window and syncs active preset URLs without looping', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces?time=all')
    const context = renderProbe()

    expect(context.selection).toEqual({ type: 'all' })
    context.setSelection({ type: 'preset', durationMs: 300_000 })
    await tick()

    // Initial URL write mirrors [now - 5m, now].
    let params = new URLSearchParams(window.location.search)
    expect(params.get('end')).toBe(String(now))

    // Switching to a historical session resets and then auto-anchors to latest,
    // updating the mirrored URL without flipping selection to custom.
    context.resetSessionLatestData()
    const historicalMs = now - 3 * 86_400_000
    context.setLatestDataNs(BigInt(historicalMs) * 1_000_000n)
    await tick()

    expect(context.selection).toEqual({ type: 'preset', durationMs: 300_000 })
    expect(context.presetAnchor).toBe('latest')
    expect(context.latestDataMs).toBe(historicalMs)
    params = new URLSearchParams(window.location.search)
    expect(params.get('start')).toBe(String(historicalMs - 300_000))
    expect(params.get('end')).toBe(String(historicalMs))

    // Clearing all data resets an auto-anchored session back to now and updates the URL.
    context.setLatestDataNs(null)
    await tick()
    expect(context.latestDataMs).toBeNull()
    expect(context.presetAnchor).toBe('now')
    params = new URLSearchParams(window.location.search)
    expect(params.get('start')).toBe(String(now - 300_000))
    expect(params.get('end')).toBe(String(now))
  })

  it('rejects out-of-domain latestDataNs values and preserves saved preset duration across bounded URL boot', () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({ type: 'preset', durationMs: 300_000 })
    )
    setTestUrl('/traces?start=1000&end=2000')
    const context = renderProbe()

    expect(context.selection).toEqual({
      type: 'custom',
      start: 1000,
      end: 2000,
    })
    expect(context.lastPresetDurationMs).toBe(300_000)

    const beyondDateDomainNs = 8_640_000_000_000_001n * 1_000_000n
    context.setLatestDataNs(beyondDateDomainNs)
    expect(context.latestDataMs).toBeNull()
    expect(context.presetAnchor).toBe('now')

    expect(context.snapToLiveWindow()).toBe(true)
    expect(context.selection).toEqual({ type: 'preset', durationMs: 300_000 })
  })

  it('auto-anchors epoch-0 datasets cleanly to latestDataMs 0', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    context.setLatestDataNs(0n)
    await tick()

    expect(context.latestDataMs).toBe(0)
    expect(context.presetAnchor).toBe('latest')
    expect(
      selectionToQueryRangeNs(context.selection, now, {
        presetAnchor: context.presetAnchor,
        latestDataMs: context.latestDataMs,
      })
    ).toEqual({ startTime: 0n, endTime: 0n })

    context.setLatestDataNs(-1n)
    await tick()
    expect(context.latestDataMs).toBeNull()
    expect(context.presetAnchor).toBe('now')
  })

  it('clamps synced URL bounds to 0 when latest preset anchors near epoch', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    context.setSelection({ type: 'preset', durationMs: 3_600_000 })
    context.setLatestDataNs(1n)
    await tick()

    expect(context.latestDataMs).toBe(1)
    expect(context.presetAnchor).toBe('latest')
    expect(
      selectionToQueryRangeNs(context.selection, now, {
        presetAnchor: context.presetAnchor,
        latestDataMs: context.latestDataMs,
      })
    ).toEqual({ startTime: 0n, endTime: 1_000_000n })
    const params = new URLSearchParams(window.location.search)
    expect(params.get('start')).toBe('0')
    expect(params.get('end')).toBe('1')
    expect(context.selection).toEqual({ type: 'preset', durationMs: 3_600_000 })
  })

  it('preserves explicit snapToLiveWindow intent across empty stats polls', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    expect(localStorage.getItem('time-preset-anchor')).toBeNull()
    context.snapToLiveWindow()
    await tick()

    // Empty stats poll must not rearm auto-anchoring after explicit Live resume.
    context.setLatestDataNs(null)
    await tick()
    expect(localStorage.getItem('time-preset-anchor')).toBeNull()

    const historicalNs = BigInt(now - 6 * 86_400_000) * 1_000_000n
    context.setLatestDataNs(historicalNs)
    await tick()

    expect(context.presetAnchor).toBe('now')

    // Switching sessions clears session-only Live intent so a new historical DB can auto-anchor.
    context.resetSessionLatestData()
    context.setLatestDataNs(historicalNs)
    await tick()
    expect(context.presetAnchor).toBe('latest')
  })

  it('auto-anchors historical rows in the final sub-millisecond before the live lower bound', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    const lowerBoundNs = BigInt(now - 3_600_000) * 1_000_000n
    context.setLatestDataNs(lowerBoundNs - 1n)
    await tick()

    expect(context.presetAnchor).toBe('latest')
    expect(context.latestDataMs).toBe(now - 3_600_000)

    context.resetSessionLatestData()
    context.setLatestDataNs(lowerBoundNs)
    await tick()
    expect(context.presetAnchor).toBe('now')
  })

  it('keeps uint64 max latestDataNs anchor valid and clamps RPC range end to 2^64 - 1 ns', async () => {
    vi.useFakeTimers()
    const now = new Date('2026-12-03T12:00:00Z').getTime()
    vi.setSystemTime(now)
    setTestUrl('/traces')
    const context = renderProbe()

    const uint64Max = (1n << 64n) - 1n
    context.setPresetAnchor('latest')
    context.setLatestDataNs(uint64Max)
    await tick()

    expect(context.latestDataMs).toBe(18_446_744_073_710)
    expect(
      selectionToQueryRangeNs(context.selection, now, {
        presetAnchor: context.presetAnchor,
        latestDataMs: context.latestDataMs,
      })
    ).toEqual({
      startTime: (18_446_744_073_710n - 3_600_000n) * 1_000_000n,
      endTime: uint64Max,
    })
  })
})
