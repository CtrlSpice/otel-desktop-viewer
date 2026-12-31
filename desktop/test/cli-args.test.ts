import assert from 'node:assert/strict'
import test from 'node:test'
import { buildCollectorArgs } from '../src/cli-args.ts'

test('buildCollectorArgs passes no flags when no user flags are given', () => {
  assert.deepEqual(buildCollectorArgs([]), [])
})

test('buildCollectorArgs strips Electron, Chromium, and macOS LaunchServices flags and positional args', () => {
  const args = buildCollectorArgs([
    '-psn_0_123456',
    '-NSDocumentRevisionsDebugMode',
    'YES',
    '-AppleLanguages',
    '(en)',
    '--inspect=0',
    '--remote-debugging-port=9222',
    '--user-data-dir=/tmp/profile',
    '--user-data-dir',
    '/tmp/profile-2',
    '--no-sandbox',
    '--in-process-gpu',
    '--disable-gpu',
    '--enable-features=WaylandWindowDecorations',
    '/tmp/report=1.json',
  ])
  assert.deepEqual(args, [])
})

test('buildCollectorArgs keeps flag values intact when --user-data-dir has no value before another flag', () => {
  const args = buildCollectorArgs(['--user-data-dir', '--browser-port', '9000'])
  assert.deepEqual(args, ['--browser-port', '9000'])
})

test('buildCollectorArgs forwards --open-browser in bare, =, and space-separated forms', () => {
  assert.deepEqual(buildCollectorArgs(['--open-browser']), ['--open-browser'])
  assert.deepEqual(buildCollectorArgs(['--open-browser=true']), [
    '--open-browser=true',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser=false']), [
    '--open-browser=false',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser', 'true']), [
    '--open-browser=true',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser', 'false']), [
    '--open-browser=false',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser', 'FALSE']), [
    '--open-browser=false',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser', 'True']), [
    '--open-browser=true',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser=FALSE']), [
    '--open-browser=false',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser=TRUE']), [
    '--open-browser=true',
  ])
  assert.deepEqual(buildCollectorArgs(['--open-browser=False']), [
    '--open-browser=false',
  ])
  assert.deepEqual(
    buildCollectorArgs(['--open-browser', '--browser-port', '9000']),
    ['--open-browser', '--browser-port', '9000']
  )
  assert.deepEqual(buildCollectorArgs(['--open-browser', '--http', '4318']), [
    '--open-browser',
    '--http',
    '4318',
  ])
  assert.deepEqual(
    buildCollectorArgs(['--open-browser', '/tmp/report=1.json']),
    ['--open-browser']
  )
})

test('buildCollectorArgs forwards explicit viewer flags in both = and space-separated forms', () => {
  const args = buildCollectorArgs([
    '--host=127.0.0.1',
    '--allowed-host',
    'otel.internal',
    '--allowed-host=.ts.net,192.168.1.50',
    '--allowed-host',
    '[2001:db8::1]',
    '--browser-port',
    '8123',
    '--http=14318',
    '--grpc',
    '14317',
    '--db',
    '/tmp/trace=1.duckdb',
    '--db-max-size=500MB',
    '--db-max-memory',
    '1GB',
    '--redact-key-pattern',
    '(?i)^customer_id$',
    '--redact-value-pattern',
    '-secret-token-',
    '--redact-value-pattern=/Users/moya',
  ])
  assert.deepEqual(args, [
    '--host=127.0.0.1',
    '--allowed-host',
    'otel.internal',
    '--allowed-host=.ts.net,192.168.1.50',
    '--allowed-host',
    '[2001:db8::1]',
    '--browser-port',
    '8123',
    '--http=14318',
    '--grpc',
    '14317',
    '--db',
    '/tmp/trace=1.duckdb',
    '--db-max-size=500MB',
    '--db-max-memory',
    '1GB',
    '--redact-key-pattern=(?i)^customer_id$',
    '--redact-value-pattern=-secret-token-',
    '--redact-value-pattern=/Users/moya',
  ])
})

test('buildCollectorArgs rejects invalid --open-browser values, out-of-range ports, and unknown flags', () => {
  assert.throws(
    () => buildCollectorArgs(['--open-browser=']),
    /Invalid boolean "" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=yes']),
    /Invalid boolean "yes" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=1']),
    /Invalid boolean "1" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=0']),
    /Invalid boolean "0" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=no']),
    /Invalid boolean "no" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', '0']),
    /Invalid boolean "0" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', '1']),
    /Invalid boolean "1" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'no']),
    /Invalid boolean "no" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'YES']),
    /Invalid boolean "YES" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'off']),
    /Invalid boolean "off" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'ON']),
    /Invalid boolean "ON" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 't']),
    /Invalid boolean "t" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'T']),
    /Invalid boolean "T" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'f']),
    /Invalid boolean "f" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser', 'F']),
    /Invalid boolean "F" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=t']),
    /Invalid boolean "t" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=T']),
    /Invalid boolean "T" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=f']),
    /Invalid boolean "f" for --open-browser/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser=F']),
    /Invalid boolean "F" for --open-browser/
  )
  assert.throws(() => buildCollectorArgs(['--browser-port=0']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--http', '70000']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--grpc', 'abc']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--db']), /Missing value/)
  assert.throws(() => buildCollectorArgs(['--allowed-host']), /Missing value/)
  assert.throws(() => buildCollectorArgs(['--allowed-host=']), /Missing value/)
  assert.throws(
    () => buildCollectorArgs(['--allowed-host', '--browser-port']),
    /Missing value/
  )
  assert.throws(
    () => buildCollectorArgs(['--redact-key-pattern', '--browser-port']),
    /Missing value/
  )
  assert.throws(
    () => buildCollectorArgs(['--redact-value-pattern', '--open-browser']),
    /Missing value/
  )
  assert.throws(
    () =>
      buildCollectorArgs(['--redact-value-pattern', '--open-browser=false']),
    /Missing value/
  )
  assert.throws(
    () => buildCollectorArgs(['--unknown-flag=1']),
    /Unsupported desktop launch flag/
  )
  assert.throws(
    () => buildCollectorArgs(['--open-browser-extra']),
    /Unsupported desktop launch flag/
  )
})
