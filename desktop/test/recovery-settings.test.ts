import assert from 'node:assert/strict'
import { mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'
import {
  DEFAULT_STARTUP_PORTS,
  hasPortCliFlag,
  isAuthorizedRecoverySender,
  mergeStartupPortsIntoSettingsJson,
  parseSavedStartupPorts,
  parseStartupPortsPayload,
  saveStartupPortsSnapshot,
  validateStartupPorts,
} from '../src/recovery-settings.ts'

test('parseSavedStartupPorts falls back to defaults for missing or invalid settings', () => {
  assert.deepEqual(parseSavedStartupPorts(null), DEFAULT_STARTUP_PORTS)
  assert.deepEqual(parseSavedStartupPorts('not json'), DEFAULT_STARTUP_PORTS)
  assert.deepEqual(
    parseSavedStartupPorts(
      JSON.stringify({ browserPort: 8123, httpPort: 0, grpcPort: 'bad' })
    ),
    { browserPort: 8123, httpPort: 4318, grpcPort: 4317 }
  )
})

test('validateStartupPorts enforces valid range and distinct ports', () => {
  assert.equal(
    validateStartupPorts({ browserPort: 8080, httpPort: 4318, grpcPort: 4317 }),
    null
  )
  assert.match(
    validateStartupPorts({ browserPort: 0, httpPort: 4318, grpcPort: 4317 }) ??
      '',
    /Browser UI port/
  )
  assert.match(
    validateStartupPorts({
      browserPort: 8000,
      httpPort: 70000,
      grpcPort: 4317,
    }) ?? '',
    /OTLP HTTP port/
  )
  assert.match(
    validateStartupPorts({
      browserPort: 8000,
      httpPort: 4318,
      grpcPort: 8000,
    }) ?? '',
    /different/
  )
})

test('parseStartupPortsPayload validates strict integer payloads without coercion', () => {
  assert.deepEqual(
    parseStartupPortsPayload({
      browserPort: 8080,
      httpPort: 14318,
      grpcPort: 14317,
    }),
    { browserPort: 8080, httpPort: 14318, grpcPort: 14317 }
  )
  assert.throws(() => parseStartupPortsPayload(null), /object/)
  assert.throws(
    () =>
      parseStartupPortsPayload({
        browserPort: 8000,
        httpPort: 8000,
        grpcPort: 4317,
      }),
    /different/
  )
  assert.throws(
    () =>
      parseStartupPortsPayload({
        browserPort: 8000.5,
        httpPort: 4318,
        grpcPort: 4317,
      }),
    /Browser UI port/
  )
  assert.throws(
    () =>
      parseStartupPortsPayload({
        browserPort: Number.NaN,
        httpPort: 4318,
        grpcPort: 4317,
      }),
    /Browser UI port/
  )
  const coercedInput = JSON.parse(
    '{"browserPort": true, "httpPort": "4318", "grpcPort": [4317]}'
  ) as { browserPort?: number; httpPort?: number; grpcPort?: number }
  assert.throws(() => parseStartupPortsPayload(coercedInput), /Browser UI port/)
})

test('mergeStartupPortsIntoSettingsJson preserves valid fields and drops invalid saved strings', () => {
  const existing = JSON.stringify({
    host: '127.0.0.1',
    browserPort: 8000,
    dbMaxSize: '500MB',
    dbMaxMemory: '1GB',
    openBrowser: false,
    selfTelemetryEndpoint: 'http://127.0.0.1:4318',
  })
  const merged = JSON.parse(
    mergeStartupPortsIntoSettingsJson(existing, {
      browserPort: 8099,
      httpPort: 14318,
      grpcPort: 14317,
    })
  ) as Record<string, unknown>

  assert.deepEqual(merged, {
    host: '127.0.0.1',
    browserPort: 8099,
    httpPort: 14318,
    grpcPort: 14317,
    dbMaxSize: '500MB',
    dbMaxMemory: '1GB',
    openBrowser: false,
    selfTelemetryEndpoint: 'http://127.0.0.1:4318',
  })

  const corrupted = JSON.stringify({
    host: 'http://localhost',
    dbMaxSize: 'not-a-size',
    dbMaxMemory: '64MB',
    selfTelemetryEndpoint: 'http://collector\u0085:4318',
    browserPort: 8000,
  })
  const repaired = JSON.parse(
    mergeStartupPortsIntoSettingsJson(corrupted, {
      browserPort: 8099,
      httpPort: 14318,
      grpcPort: 14317,
    })
  ) as Record<string, unknown>

  assert.deepEqual(repaired, {
    browserPort: 8099,
    httpPort: 14318,
    grpcPort: 14317,
  })

  // Preserves valid non-canonical IPv6, underscore host, bare byte integer sizes, and custom redaction rules
  const validEdgeCases = JSON.parse(
    mergeStartupPortsIntoSettingsJson(
      JSON.stringify({
        host: ' 2001:0db8::1 ',
        dbMaxSize: '104857600',
        selfTelemetryEndpoint: 'otel_collector:4318',
        blockedKeyPatterns: [
          '  (?i)^customer_id$  ',
          '(?i)^customer_id$',
          '(?P<id>secret_[0-9]+)',
          '\\10',
          '\\377',
          '\\p{Han}',
          '.*',
        ],
        blockedValues: [
          '/Users/moya',
          '(?U:BEGIN.+END)',
          '\\x{41}+',
          '\\QC:\\Users\\moya\\E',
          '\\P{Latin}',
          '\\p{Old_Italic}',
          '\\p{Old-Italic}',
          '\\p{Old Italic}',
          '\\p{Common}',
          '\\p{Inherited}',
          '\\pl',
          '[\\10-\\20]',
          '\\b',
        ],
      }),
      { browserPort: 8099, httpPort: 14318, grpcPort: 14317 }
    )
  ) as Record<string, unknown>
  assert.deepEqual(validEdgeCases, {
    host: '2001:0db8::1',
    dbMaxSize: '104857600',
    selfTelemetryEndpoint: 'otel_collector:4318',
    blockedKeyPatterns: [
      '(?i)^customer_id$',
      '(?P<id>secret_[0-9]+)',
      '\\10',
      '\\377',
      '\\p{Han}',
    ],
    blockedValues: [
      '/Users/moya',
      '(?U:BEGIN.+END)',
      '\\x{41}+',
      '\\QC:\\Users\\moya\\E',
      '\\P{Latin}',
      '\\p{Old_Italic}',
      '\\p{Old-Italic}',
      '\\p{Old Italic}',
      '\\p{Common}',
      '\\p{Inherited}',
      '\\pl',
      '[\\10-\\20]',
    ],
    browserPort: 8099,
    httpPort: 14318,
    grpcPort: 14317,
  })

  // Drops values Go's internal/settings rejects on startup
  for (const invalidCase of [
    { dbMaxSize: '1.5GB' },
    { dbMaxSize: '512MiB' },
    { dbMaxSize: '9999999999TB' },
    { dbMaxMemory: '0' },
    { dbMaxMemory: '0MB' },
    { dbMaxMemory: '64MB' },
    { dbMaxMemory: '134217727' },
    { dbMaxMemory: '1.5GB' },
    { dbMaxMemory: '9999999999TB' },
    { selfTelemetryEndpoint: 'http://localhost:4318/v1/traces' },
    { selfTelemetryEndpoint: 'http://x/.' },
    { selfTelemetryEndpoint: 'http://x/..' },
    { selfTelemetryEndpoint: 'http://x/./' },
    { selfTelemetryEndpoint: 'http://x/a/..' },
    { selfTelemetryEndpoint: 'http://x//' },
    { selfTelemetryEndpoint: 'localhost:0' },
    { selfTelemetryEndpoint: 'http://user:pass@localhost:4318' },
    { selfTelemetryEndpoint: 'http://localhost:' },
    { blockedKeyPatterns: ['.*'] },
    { blockedKeyPatterns: ['\\1'] },
    { blockedKeyPatterns: ['\\7'] },
    { blockedKeyPatterns: ['\\18'] },
    { blockedKeyPatterns: ['[\\1]'] },
    { blockedValues: ['(unclosed'] },
    { blockedValues: ['\\p{Emoji}'] },
    { blockedValues: ['\\p{White_Space}'] },
    { blockedValues: ['\\p{Script=Han}'] },
    { blockedValues: ['\\p{Hani}'] },
  ]) {
    const cleaned = JSON.parse(
      mergeStartupPortsIntoSettingsJson(JSON.stringify(invalidCase), {
        browserPort: 8099,
        httpPort: 14318,
        grpcPort: 14317,
      })
    ) as Record<string, unknown>
    assert.deepEqual(cleaned, {
      browserPort: 8099,
      httpPort: 14318,
      grpcPort: 14317,
    })
  }
})

test('hasPortCliFlag detects explicit port flags', () => {
  assert.equal(
    hasPortCliFlag(['--open-browser=false', '--watch-parent']),
    false
  )
  assert.equal(hasPortCliFlag(['--browser-port', '8080']), true)
  assert.equal(hasPortCliFlag(['--http=14318']), true)
  assert.equal(hasPortCliFlag(['--grpc=14317']), true)
})

test('isAuthorizedRecoverySender allows only the bundled recovery window main frame', () => {
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'otel-recovery://app/recovery.html',
    }),
    true
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: false,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'otel-recovery://app/recovery.html',
    }),
    false
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: false,
      frameUrl: 'otel-recovery://app/recovery.html',
    }),
    false
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'otel-recovery://app:8080/recovery.html',
    }),
    false
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'otel-recovery://user@app/recovery.html',
    }),
    false
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/',
    }),
    false
  )
  assert.equal(
    isAuthorizedRecoverySender({
      hasWindow: true,
      sameWebContents: false,
      sameMainFrame: true,
      frameUrl: 'otel-recovery://app/recovery.html',
    }),
    false
  )
})

test('saveStartupPortsSnapshot propagates non-ENOENT read errors without wiping saved settings', async () => {
  const dir = await mkdtemp(path.join(os.tmpdir(), 'otel-recovery-test-'))
  const settingsPath = path.join(dir, 'settings.json')
  const initialContent = `${JSON.stringify(
    {
      browserPort: 8000,
      dbMaxMemory: '4GB',
      blockedKeyPatterns: ['\\10'],
      blockedValues: ['\\p{Han}'],
    },
    null,
    2
  )}\n`
  await writeFile(settingsPath, initialContent, 'utf8')

  try {
    let writeCalls = 0
    await assert.rejects(
      saveStartupPortsSnapshot(
        {
          read: () =>
            Promise.reject(
              Object.assign(new Error('i/o error'), { code: 'EIO' })
            ),
          write: async bytes => {
            writeCalls += 1
            await writeFile(settingsPath, bytes)
          },
        },
        { browserPort: 8099, httpPort: 14318, grpcPort: 14317 }
      ),
      /i\/o error/
    )
    assert.equal(writeCalls, 0)
    assert.equal(await readFile(settingsPath, 'utf8'), initialContent)

    const saved = await saveStartupPortsSnapshot(
      {
        read: () => readFile(settingsPath),
        write: bytes => writeFile(settingsPath, bytes),
      },
      { browserPort: 8099, httpPort: 14318, grpcPort: 14317 }
    )
    assert.equal(saved, true)
    assert.deepEqual(JSON.parse(await readFile(settingsPath, 'utf8')), {
      browserPort: 8099,
      httpPort: 14318,
      grpcPort: 14317,
      dbMaxMemory: '4GB',
      blockedKeyPatterns: ['\\10'],
      blockedValues: ['\\p{Han}'],
    })

    const missingPath = path.join(dir, 'missing-settings.json')
    const created = await saveStartupPortsSnapshot(
      {
        read: () => readFile(missingPath),
        write: bytes => writeFile(missingPath, bytes),
      },
      { browserPort: 8100, httpPort: 14328, grpcPort: 14327 }
    )
    assert.equal(created, true)
    assert.deepEqual(JSON.parse(await readFile(missingPath, 'utf8')), {
      browserPort: 8100,
      httpPort: 14328,
      grpcPort: 14327,
    })

    let abortedWrites = 0
    const aborted = await saveStartupPortsSnapshot(
      {
        read: () => readFile(settingsPath),
        write: async () => {
          abortedWrites += 1
        },
        isAborted: () => true,
      },
      { browserPort: 8101, httpPort: 14338, grpcPort: 14337 }
    )
    assert.equal(aborted, false)
    assert.equal(abortedWrites, 0)
  } finally {
    await rm(dir, { recursive: true, force: true })
  }
})
