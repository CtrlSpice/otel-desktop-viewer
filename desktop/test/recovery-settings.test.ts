import assert from 'node:assert/strict'
import test from 'node:test'
import {
  DEFAULT_STARTUP_PORTS,
  hasPortCliFlag,
  isAuthorizedRecoverySender,
  mergeStartupPortsIntoSettingsJson,
  parseSavedStartupPorts,
  parseStartupPortsPayload,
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
          '.*',
        ],
        blockedValues: [
          '/Users/moya',
          '(?U:BEGIN.+END)',
          '\\x{41}+',
          '\\QC:\\Users\\moya\\E',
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
    blockedKeyPatterns: ['(?i)^customer_id$', '(?P<id>secret_[0-9]+)'],
    blockedValues: [
      '/Users/moya',
      '(?U:BEGIN.+END)',
      '\\x{41}+',
      '\\QC:\\Users\\moya\\E',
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
    { selfTelemetryEndpoint: 'localhost:0' },
    { selfTelemetryEndpoint: 'http://user:pass@localhost:4318' },
    { selfTelemetryEndpoint: 'http://localhost:' },
    { blockedKeyPatterns: ['.*'] },
    { blockedValues: ['(unclosed'] },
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
