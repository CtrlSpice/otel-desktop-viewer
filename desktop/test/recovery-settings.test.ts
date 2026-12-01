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

test('parseStartupPortsPayload validates unknown IPC payloads', () => {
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
})

test('mergeStartupPortsIntoSettingsJson preserves unrelated settings fields', () => {
  const existing = JSON.stringify({
    host: '127.0.0.1',
    browserPort: 8000,
    dbMaxSize: '500MB',
    openBrowser: false,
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
    openBrowser: false,
  })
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
