import { describe, expect, it } from 'vitest'
import {
  buildSavedPayload,
  differsFromRunning,
  draftFromSnapshot,
  draftFromValues,
  formatRunningValue,
  hasNonDefaultValues,
  isDraftDirty,
  overrideNote,
  validateSettingsDraft,
} from './settings-form'
import type { SettingsSnapshot, SettingsValues } from '@/types/api-types'

const DEFAULTS: SettingsValues = {
  host: 'localhost',
  httpPort: 4318,
  grpcPort: 4317,
  browserPort: 8000,
  openBrowser: true,
  dbMaxSize: '2GB',
  selfTelemetryEndpoint: '',
}

function makeSnapshot(
  overrides: Partial<SettingsSnapshot> = {}
): SettingsSnapshot {
  return {
    effective: { ...DEFAULTS },
    saved: {},
    defaults: { ...DEFAULTS },
    sources: {
      host: 'default',
      httpPort: 'default',
      grpcPort: 'default',
      browserPort: 'default',
      openBrowser: 'default',
      dbMaxSize: 'default',
      selfTelemetryEndpoint: 'default',
    },
    restartRequired: false,
    restartRequiredFields: [],
    ...overrides,
  }
}

describe('settings-form', () => {
  it('hydrates drafts from saved overrides over defaults and detects dirty state', () => {
    const snapshot = makeSnapshot({
      saved: { browserPort: 8090, openBrowser: false },
      sources: {
        host: 'default',
        httpPort: 'default',
        grpcPort: 'default',
        browserPort: 'file',
        openBrowser: 'file',
        dbMaxSize: 'default',
        selfTelemetryEndpoint: 'default',
      },
    })

    const draft = draftFromSnapshot(snapshot)
    expect(draft).toEqual({
      host: 'localhost',
      httpPort: '4318',
      grpcPort: '4317',
      browserPort: '8090',
      openBrowser: false,
      dbMaxSize: '2GB',
      selfTelemetryEndpoint: '',
    })
    expect(isDraftDirty(draft, snapshot)).toBe(false)
    expect(hasNonDefaultValues(draft, DEFAULTS)).toBe(true)

    const edited = { ...draft, host: ' 127.0.0.1 ' }
    expect(isDraftDirty(edited, snapshot)).toBe(true)
    expect(buildSavedPayload(edited, DEFAULTS)).toEqual({
      host: '127.0.0.1',
      browserPort: 8090,
      openBrowser: false,
    })

    const reset = draftFromValues(DEFAULTS)
    expect(hasNonDefaultValues(reset, DEFAULTS)).toBe(false)
    expect(buildSavedPayload(reset, DEFAULTS)).toEqual({})
  })

  it('validates hosts, distinct ports, store sizes, and self-telemetry endpoints', () => {
    const base = draftFromValues(DEFAULTS)
    expect(validateSettingsDraft(base)).toEqual({})

    expect(validateSettingsDraft({ ...base, host: '::1' })).toEqual({})
    expect(validateSettingsDraft({ ...base, host: '[::1]' }).host).toBeDefined()
    expect(
      validateSettingsDraft({ ...base, host: 'localhost:8000' }).host
    ).toBeDefined()
    expect(validateSettingsDraft({ ...base, host: '' }).host).toBeDefined()

    const portRange = validateSettingsDraft({
      ...base,
      httpPort: '0',
      grpcPort: '70000',
      browserPort: 'abc',
    })
    expect(portRange.httpPort).toBeDefined()
    expect(portRange.grpcPort).toBeDefined()
    expect(portRange.browserPort).toBeDefined()

    const collision = validateSettingsDraft({ ...base, browserPort: '4318' })
    expect(collision.browserPort).toBeDefined()
    expect(collision.httpPort).toBeDefined()
    expect(collision.grpcPort).toBeUndefined()

    expect(validateSettingsDraft({ ...base, dbMaxSize: '512MB' })).toEqual({})
    expect(validateSettingsDraft({ ...base, dbMaxSize: '0' })).toEqual({})
    expect(
      validateSettingsDraft({ ...base, dbMaxSize: 'lots' }).dbMaxSize
    ).toBeDefined()

    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEndpoint: 'http://localhost:4327',
      })
    ).toEqual({})
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEndpoint: '[::1]:4327',
      })
    ).toEqual({})
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEndpoint: 'ftp://bad:4327',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEndpoint: 'not-an-endpoint',
      }).selfTelemetryEndpoint
    ).toBeDefined()
  })

  it('reports running overrides cleanly for CLI flags and boolean/empty values', () => {
    const snapshot = makeSnapshot({
      effective: { ...DEFAULTS, browserPort: 9090, openBrowser: false },
      sources: {
        ...makeSnapshot().sources,
        browserPort: 'flag',
        openBrowser: 'flag',
      },
    })
    const draft = draftFromSnapshot(snapshot)

    expect(differsFromRunning('browserPort', draft, snapshot)).toBe(true)
    expect(differsFromRunning('openBrowser', draft, snapshot)).toBe(true)
    expect(differsFromRunning('host', draft, snapshot)).toBe(false)
    expect(formatRunningValue('openBrowser', snapshot.effective)).toBe('Off')
    expect(
      formatRunningValue('selfTelemetryEndpoint', snapshot.effective)
    ).toBe('Off')
    expect(formatRunningValue('browserPort', snapshot.effective)).toBe('9090')

    expect(overrideNote('browserPort', draft, snapshot)).toBe(
      'Currently 9090 from a CLI flag. Saving updates the default when no flag is passed.'
    )
    expect(
      overrideNote('browserPort', { ...draft, browserPort: '9090' }, snapshot)
    ).toBe(
      'Set to 9090 by a CLI flag for this run. Saving updates the default when no flag is passed.'
    )
    expect(
      overrideNote('host', { ...draft, host: '127.0.0.1' }, snapshot)
    ).toBe('Currently running: localhost.')
    expect(overrideNote('host', draft, snapshot)).toBe('')
  })
})
