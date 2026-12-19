import assert from 'node:assert/strict'
import test from 'node:test'
import { buildCollectorArgs, requestsTray } from '../src/cli-args.ts'

test('buildCollectorArgs passes only --open-browser=false when no user flags are given', () => {
  assert.deepEqual(buildCollectorArgs([]), ['--open-browser=false'])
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
    '--open-browser',
    'true',
    '/tmp/report=1.json',
  ])
  assert.deepEqual(args, ['--open-browser=false'])
})

test('buildCollectorArgs keeps flag values intact when --user-data-dir has no value before another flag', () => {
  const args = buildCollectorArgs(['--user-data-dir', '--browser-port', '9000'])
  assert.deepEqual(args, ['--open-browser=false', '--browser-port', '9000'])
})

test('buildCollectorArgs forwards explicit viewer flags in both = and space-separated forms', () => {
  const args = buildCollectorArgs([
    '--host=127.0.0.1',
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
    '--open-browser=false',
    '--host=127.0.0.1',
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

test('buildCollectorArgs rejects out-of-range ports and unknown flags', () => {
  assert.throws(() => buildCollectorArgs(['--browser-port=0']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--http', '70000']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--grpc', 'abc']), /Invalid port/)
  assert.throws(() => buildCollectorArgs(['--db']), /Missing value/)
  assert.throws(
    () => buildCollectorArgs(['--redact-key-pattern', '--browser-port']),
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

test('--start-in-tray applies only to the desktop app', () => {
  assert.equal(requestsTray([]), false)
  const args = ['--http', '4318', '--start-in-tray', '--grpc=4317']
  assert.equal(requestsTray(args), true)
  assert.deepEqual(buildCollectorArgs(args), [
    '--open-browser=false',
    '--http',
    '4318',
    '--grpc=4317',
  ])
  assert.throws(
    () => buildCollectorArgs(['--redact-key-pattern', '--start-in-tray']),
    /Missing value for --redact-key-pattern/
  )
  assert.throws(
    () => buildCollectorArgs(['--start-in-tray', '--http=0']),
    /Invalid port/
  )
})
