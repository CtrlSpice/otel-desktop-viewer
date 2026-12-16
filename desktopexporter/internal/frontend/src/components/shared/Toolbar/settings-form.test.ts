import { describe, expect, it } from 'vitest'
import {
  buildResetRedactionPayload,
  buildResetStartupPayload,
  buildSavedPayload,
  buildSavedSingleFieldPayload,
  draftFromSnapshot,
  draftFromValues,
  formatDBMaxSize,
  formatSettingValue,
  hasNonDefaultSavedRedaction,
  hasNonDefaultSavedStartup,
  hasNonDefaultValues,
  isDraftDirty,
  isSettingFieldDirty,
  mergeDraftWithSnapshot,
  parseDBMaxSize,
  revertSettingFieldDraft,
  runningValueBadge,
  SETTING_HELP,
  validateSettingsDraft,
  validateSingleSettingField,
} from './settings-form'
import type { SettingsSnapshot, SettingsValues } from '@/types/api-types'

const DEFAULTS: SettingsValues = {
  host: 'localhost',
  httpPort: 4318,
  grpcPort: 4317,
  browserPort: 8000,
  openBrowser: true,
  dbMaxSize: '2GB',
  dbMaxMemory: '2GB',
  selfTelemetryEndpoint: '',
  blockedKeyPatterns: [],
  blockedValues: [],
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
      dbMaxMemory: 'default',
      selfTelemetryEndpoint: 'default',
      blockedKeyPatterns: 'default',
      blockedValues: 'default',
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
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: 'default',
        blockedValues: 'default',
      },
    })

    const draft = draftFromSnapshot(snapshot)
    expect(draft).toEqual({
      host: 'localhost',
      httpPort: '4318',
      grpcPort: '4317',
      browserPort: '8090',
      openBrowser: false,
      dbMaxSize: '2',
      dbMaxSizeUnit: 'GB',
      dbMaxMemory: '2',
      dbMaxMemoryUnit: 'GB',
      selfTelemetryEnabled: false,
      selfTelemetryEndpoint: '',
      blockedKeyPatterns: '',
      blockedValues: '',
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

  it('parses legacy B and KB sizes up to whole MB while keeping 0 as no limit', () => {
    expect(parseDBMaxSize('0')).toEqual({ value: '0', unit: 'GB' })
    expect(parseDBMaxSize('0B')).toEqual({ value: '0', unit: 'GB' })
    expect(parseDBMaxSize('500B')).toEqual({ value: '1', unit: 'MB' })
    expect(parseDBMaxSize('1024KB')).toEqual({ value: '1', unit: 'MB' })
    expect(parseDBMaxSize('1025KB')).toEqual({ value: '2', unit: 'MB' })
    expect(parseDBMaxSize('512MB')).toEqual({ value: '512', unit: 'MB' })
    expect(parseDBMaxSize('3TB')).toEqual({ value: '3', unit: 'TB' })

    expect(formatDBMaxSize('0', 'MB')).toBe('0')
    expect(formatDBMaxSize('512', 'MB')).toBe('512MB')

    const legacySnapshot = makeSnapshot({ saved: { dbMaxSize: '500B' } })
    const legacyDraft = draftFromSnapshot(legacySnapshot)
    expect(legacyDraft.dbMaxSize).toBe('1')
    expect(legacyDraft.dbMaxSizeUnit).toBe('MB')
    expect(isDraftDirty(legacyDraft, legacySnapshot)).toBe(false)
    expect(hasNonDefaultValues(legacyDraft, DEFAULTS)).toBe(true)
    expect(
      buildSavedPayload(legacyDraft, DEFAULTS, legacySnapshot.saved).dbMaxSize
    ).toBe('500B')
    expect(
      buildSavedPayload(
        { ...legacyDraft, dbMaxSize: '512', dbMaxSizeUnit: 'MB' },
        DEFAULTS,
        legacySnapshot.saved
      ).dbMaxSize
    ).toBe('512MB')

    const zeroSnapshot = makeSnapshot({ saved: { dbMaxSize: '0' } })
    const zeroDraft = draftFromSnapshot(zeroSnapshot)
    expect(zeroDraft.dbMaxSize).toBe('0')
    expect(
      isDraftDirty({ ...zeroDraft, dbMaxSizeUnit: 'MB' }, zeroSnapshot)
    ).toBe(false)
    expect(buildSavedPayload(zeroDraft, DEFAULTS).dbMaxSize).toBe('0')

    // Valid byte sizes near MAX_INT64 clamp at MAX_INT64 / ONE_MB instead of overflowing validation.
    const maxInt64 = '9223372036854775807'
    expect(parseDBMaxSize(maxInt64)).toEqual({
      value: '8796093022207',
      unit: 'MB',
    })
    const maxSnapshot = makeSnapshot({ saved: { dbMaxSize: maxInt64 } })
    const maxDraft = draftFromSnapshot(maxSnapshot)
    expect(validateSettingsDraft(maxDraft)).toEqual({})
    expect(isDraftDirty(maxDraft, maxSnapshot)).toBe(false)
    expect(
      buildSavedPayload(maxDraft, DEFAULTS, maxSnapshot.saved).dbMaxSize
    ).toBe(maxInt64)
  })

  it('tracks selfTelemetryEnabled and compares effective endpoint strings', () => {
    const withEndpoint = makeSnapshot({
      saved: { selfTelemetryEndpoint: 'localhost:4327' },
    })
    const draft = draftFromSnapshot(withEndpoint)
    expect(draft.selfTelemetryEnabled).toBe(true)
    expect(draft.selfTelemetryEndpoint).toBe('localhost:4327')
    expect(isDraftDirty(draft, withEndpoint)).toBe(false)

    const disabled = { ...draft, selfTelemetryEnabled: false }
    expect(isDraftDirty(disabled, withEndpoint)).toBe(true)
    expect(hasNonDefaultValues(disabled, DEFAULTS)).toBe(false)
    expect(buildSavedPayload(disabled, DEFAULTS)).toEqual({})

    const enabledEmpty = {
      ...draftFromValues(DEFAULTS),
      selfTelemetryEnabled: true,
      selfTelemetryEndpoint: '   ',
    }
    expect(validateSettingsDraft(enabledEmpty).selfTelemetryEndpoint).toBe(
      'Enter a host:port (like localhost:4327) or http(s) URL.'
    )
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
    expect(collision.browserPort).toBeUndefined()
    expect(collision.httpPort).toBe('Already used by Browser UI port.')
    expect(collision.grpcPort).toBeUndefined()

    const grpcCollision = validateSettingsDraft({ ...base, grpcPort: '4318' })
    expect(grpcCollision.httpPort).toBeUndefined()
    expect(grpcCollision.grpcPort).toBe('Already used by OTLP HTTP port.')

    expect(SETTING_HELP.selfTelemetryEndpoint).toBe(
      'Exports viewer traces and metrics (e.g. localhost:4327).'
    )
    expect(SETTING_HELP.dbMaxMemory).toBe(
      'Caps memory used for queries and ingestion, minimum 128MB. Defaults to 25% of host RAM (1GB to 8GB).'
    )

    expect(
      validateSettingsDraft({ ...base, dbMaxSize: '512', dbMaxSizeUnit: 'MB' })
    ).toEqual({})
    expect(validateSettingsDraft({ ...base, dbMaxSize: '0' })).toEqual({})
    expect(
      validateSettingsDraft({ ...base, dbMaxSize: 'lots' }).dbMaxSize
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        dbMaxSize: '9999999999',
        dbMaxSizeUnit: 'TB',
      }).dbMaxSize
    ).toBeDefined()

    expect(
      validateSettingsDraft({
        ...base,
        dbMaxMemory: '128',
        dbMaxMemoryUnit: 'MB',
      })
    ).toEqual({})
    expect(
      validateSettingsDraft({ ...base, dbMaxMemory: '0' }).dbMaxMemory
    ).toBe('Minimum memory limit is 128MB.')
    expect(
      validateSettingsDraft({
        ...base,
        dbMaxMemory: '0',
        dbMaxMemoryUnit: 'MB',
      }).dbMaxMemory
    ).toBe('Minimum memory limit is 128MB.')
    expect(
      validateSettingsDraft({
        ...base,
        dbMaxMemory: '64',
        dbMaxMemoryUnit: 'MB',
      }).dbMaxMemory
    ).toBe('Minimum memory limit is 128MB.')
    expect(
      validateSettingsDraft({ ...base, dbMaxMemory: '' }).dbMaxMemory
    ).toBe('Enter a whole number (like 2), minimum 128MB.')
    expect(
      validateSettingsDraft({ ...base, dbMaxMemory: 'lots' }).dbMaxMemory
    ).toBe('Use a whole number, minimum 128MB.')

    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:4327',
      })
    ).toEqual({})
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: '[::1]:4327',
      })
    ).toEqual({})
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'ftp://bad:4327',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'not-an-endpoint',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://@localhost:4327',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:4327/v1/traces',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    for (const rawPathUrl of [
      'http://x/.',
      'http://x/..',
      'http://x/./',
      'http://x/a/..',
      'http://x//',
    ]) {
      expect(
        validateSettingsDraft({
          ...base,
          selfTelemetryEnabled: true,
          selfTelemetryEndpoint: rawPathUrl,
        }).selfTelemetryEndpoint,
        rawPathUrl
      ).toBe('Endpoint URL cannot include a path.')
    }
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:4327?',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:4327#',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost%20:4327',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost%0a:4327',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        host: 'bad<host',
      }).host
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'localhost:+4317',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: '[localhost]:4317',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: '[127.0.0.1]:4317',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://[localhost]:4317',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'bad<host:4317',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost\\',
      }).selfTelemetryEndpoint
    ).toBeDefined()
    expect(
      validateSettingsDraft({
        ...base,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'http://localhost:4327/',
      })
    ).toEqual({})
  })

  it('formats active values and builds live running value badges', () => {
    const snapshot = makeSnapshot({
      effective: {
        ...DEFAULTS,
        browserPort: 9090,
        openBrowser: false,
        selfTelemetryEndpoint: '',
        blockedKeyPatterns: ['(?i)^ssn$'],
        blockedValues: ['/Users/moya', 'acme_[0-9]+'],
      },
      saved: { host: '127.0.0.1' },
      sources: {
        host: 'file',
        httpPort: 'default',
        grpcPort: 'default',
        browserPort: 'flag',
        openBrowser: 'flag',
        dbMaxSize: 'default',
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: 'flag',
        blockedValues: 'flag',
      },
      restartRequired: true,
      restartRequiredFields: ['host'],
    })

    expect(formatSettingValue('openBrowser', snapshot.effective)).toBe('Off')
    expect(
      formatSettingValue('selfTelemetryEndpoint', snapshot.effective)
    ).toBe('Off')
    expect(runningValueBadge('host', snapshot)).toBe('currently: localhost')
    expect(runningValueBadge('browserPort', snapshot)).toBe(
      'currently: 9090 (flag)'
    )
    expect(runningValueBadge('openBrowser', snapshot)).toBe(
      'currently: Off (flag)'
    )
    expect(runningValueBadge('blockedKeyPatterns', snapshot)).toBe(
      'currently: 1 pattern (flag)'
    )
    expect(runningValueBadge('blockedValues', snapshot)).toBe(
      'currently: 2 patterns (flag)'
    )
    expect(runningValueBadge('httpPort', snapshot)).toBe('')
  })

  it('parses, deduplicates, and validates multiline custom redaction patterns', () => {
    const base = draftFromValues(DEFAULTS)
    const edited = {
      ...base,
      blockedKeyPatterns:
        '  (?i)^customer_id$  \n\n(?i)^customer_id$\n(?P<id>secret_[0-9]+)\n\\10',
      blockedValues:
        '/Users/moya\nBearer\\s+\\S+\n(?U:BEGIN.+END)\n\\x{41}+\n\\QC:\\Users\\moya\\E\n\\bacme_live_[A-Za-z0-9]{16,}\n\\p{Han}',
    }
    expect(validateSettingsDraft(edited)).toEqual({})
    expect(buildSavedPayload(edited, DEFAULTS)).toEqual({
      blockedKeyPatterns: [
        '(?i)^customer_id$',
        '(?P<id>secret_[0-9]+)',
        '\\10',
      ],
      blockedValues: [
        '/Users/moya',
        'Bearer\\s+\\S+',
        '(?U:BEGIN.+END)',
        '\\x{41}+',
        '\\QC:\\Users\\moya\\E',
        '\\bacme_live_[A-Za-z0-9]{16,}',
        '\\p{Han}',
      ],
    })

    for (const emptyMatch of [
      'foo\n.*',
      '\\b',
      '^\\b$',
      'secret|\\b',
      '\\Q\\E',
      '(?i)',
      '\\z',
    ]) {
      expect(
        validateSettingsDraft({ ...base, blockedValues: emptyMatch })
          .blockedValues
      ).toContain('pattern matches empty text')
    }
    expect(
      validateSettingsDraft({ ...base, blockedValues: 'C:\\Users\\moya' })
        .blockedValues
    ).toContain('double backslashes')
    expect(
      validateSettingsDraft({ ...base, blockedKeyPatterns: '(?=secret)' })
        .blockedKeyPatterns
    ).toContain('lookarounds')
    expect(
      validateSettingsDraft({ ...base, blockedKeyPatterns: '(unclosed' })
        .blockedKeyPatterns
    ).toContain('Line 1: invalid regular expression')
  })

  it('hydrates and resets dynamic host-derived dbMaxMemory defaults cleanly', () => {
    for (const hostDefault of [
      { raw: '1GB', value: '1', unit: 'GB' as const },
      { raw: '1536MB', value: '1536', unit: 'MB' as const },
      { raw: '4GB', value: '4', unit: 'GB' as const },
      { raw: '8GB', value: '8', unit: 'GB' as const },
    ]) {
      const dynamicDefaults: SettingsValues = {
        ...DEFAULTS,
        dbMaxMemory: hostDefault.raw,
      }
      const snapshot = makeSnapshot({
        effective: dynamicDefaults,
        defaults: dynamicDefaults,
      })
      const draft = draftFromSnapshot(snapshot)
      expect(draft.dbMaxMemory).toBe(hostDefault.value)
      expect(draft.dbMaxMemoryUnit).toBe(hostDefault.unit)
      expect(hasNonDefaultValues(draft, dynamicDefaults)).toBe(false)
      expect(buildSavedPayload(draft, dynamicDefaults)).toEqual({})

      const edited = {
        ...draft,
        dbMaxMemory: '2',
        dbMaxMemoryUnit: 'GB' as const,
      }
      expect(hasNonDefaultValues(edited, dynamicDefaults)).toBe(true)
      expect(buildSavedPayload(edited, dynamicDefaults)).toEqual({
        dbMaxMemory: '2GB',
      })
    }
  })

  it('tracks per-field dirty state, reverts single fields, validates against saved ports, and builds isolated single-field payloads', () => {
    const snapshot = makeSnapshot({
      saved: { browserPort: 8085, dbMaxSize: '500B', host: '127.0.0.1' },
    })
    const base = draftFromSnapshot(snapshot)

    expect(isSettingFieldDirty('host', base, snapshot)).toBe(false)
    expect(
      isSettingFieldDirty('host', { ...base, host: '  127.0.0.1  ' }, snapshot)
    ).toBe(false)
    expect(
      isSettingFieldDirty(
        'dbMaxSize',
        { ...base, dbMaxSize: ' 1 ', dbMaxSizeUnit: 'MB' },
        snapshot
      )
    ).toBe(false)
    expect(
      isSettingFieldDirty(
        'blockedKeyPatterns',
        { ...base, blockedKeyPatterns: '   \n  ' },
        snapshot
      )
    ).toBe(false)
    expect(
      isSettingFieldDirty(
        'blockedKeyPatterns',
        { ...base, blockedKeyPatterns: '\x0b' },
        snapshot
      )
    ).toBe(true)

    // Telemetry checkbox + endpoint coupling
    expect(
      isSettingFieldDirty(
        'selfTelemetryEndpoint',
        { ...base, selfTelemetryEnabled: true, selfTelemetryEndpoint: '' },
        snapshot
      )
    ).toBe(true)
    expect(
      validateSingleSettingField(
        'selfTelemetryEndpoint',
        { ...base, selfTelemetryEnabled: true, selfTelemetryEndpoint: '' },
        snapshot
      )
    ).toBe('Enter a host:port (like localhost:4327) or http(s) URL.')

    const revertedNewTelemetry = revertSettingFieldDraft(
      'selfTelemetryEndpoint',
      {
        ...base,
        host: '0.0.0.0',
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: 'bad',
      },
      snapshot
    )
    expect(revertedNewTelemetry.selfTelemetryEnabled).toBe(false)
    expect(revertedNewTelemetry.selfTelemetryEndpoint).toBe('')
    expect(revertedNewTelemetry.host).toBe('0.0.0.0')

    const withSavedTel = makeSnapshot({
      saved: { selfTelemetryEndpoint: 'localhost:4327' },
    })
    const telDraft = draftFromSnapshot(withSavedTel)
    expect(
      isSettingFieldDirty(
        'selfTelemetryEndpoint',
        { ...telDraft, selfTelemetryEnabled: false },
        withSavedTel
      )
    ).toBe(true)
    expect(
      isSettingFieldDirty(
        'selfTelemetryEndpoint',
        { ...telDraft, selfTelemetryEndpoint: '  localhost:4327  ' },
        withSavedTel
      )
    ).toBe(false)
    expect(
      revertSettingFieldDraft(
        'selfTelemetryEndpoint',
        { ...telDraft, selfTelemetryEnabled: false, host: '0.0.0.0' },
        withSavedTel
      )
    ).toMatchObject({
      selfTelemetryEnabled: true,
      selfTelemetryEndpoint: 'localhost:4327',
      host: '0.0.0.0',
    })

    // Single-field port validation checks against saved baseline ports, not dirty sibling edits.
    const multiDirtyPorts = {
      ...base,
      browserPort: '4318',
      httpPort: '5318',
    }
    expect(
      validateSingleSettingField('browserPort', multiDirtyPorts, snapshot)
    ).toBe('Already used by OTLP HTTP port.')
    expect(
      validateSingleSettingField('httpPort', multiDirtyPorts, snapshot)
    ).toBeUndefined()

    // Single-field payload updates only the target field on top of snapshot.saved.
    const multiDirty = {
      ...base,
      host: '0.0.0.0',
      browserPort: '9001',
      blockedKeyPatterns: 'secret',
    }
    expect(
      buildSavedSingleFieldPayload('browserPort', multiDirty, snapshot)
    ).toEqual({
      host: '127.0.0.1',
      browserPort: 9001,
      dbMaxSize: '500B',
    })
    expect(
      buildSavedSingleFieldPayload(
        'host',
        { ...multiDirty, host: 'localhost' },
        snapshot
      )
    ).toEqual({
      browserPort: 8085,
      dbMaxSize: '500B',
    })

    // Merging refreshed snapshot keeps unapplied dirty siblings intact.
    const afterPortSave = makeSnapshot({
      saved: { browserPort: 9001, dbMaxSize: '500B', host: '127.0.0.1' },
    })
    const merged = mergeDraftWithSnapshot(
      multiDirty,
      afterPortSave,
      snapshot,
      new Set(['browserPort'])
    )
    expect(merged.browserPort).toBe('9001')
    expect(merged.host).toBe('0.0.0.0')
    expect(merged.blockedKeyPatterns).toBe('secret')

    expect(hasNonDefaultSavedStartup(snapshot)).toBe(true)
    expect(hasNonDefaultSavedRedaction(snapshot)).toBe(false)
    expect(
      buildResetStartupPayload(
        makeSnapshot({
          saved: {
            browserPort: 8085,
            openBrowser: false,
            blockedKeyPatterns: ['(?i)^token$'],
          },
        }),
        { ignoreOpenBrowser: true }
      )
    ).toEqual({
      openBrowser: false,
      blockedKeyPatterns: ['(?i)^token$'],
    })
    expect(
      buildResetRedactionPayload(
        makeSnapshot({
          saved: {
            browserPort: 8085,
            blockedKeyPatterns: ['(?i)^token$'],
          },
        })
      )
    ).toEqual({
      browserPort: 8085,
    })
  })
})
