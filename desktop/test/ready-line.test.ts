import assert from 'node:assert/strict'
import test from 'node:test'
import { parsePortInUseLine, parseViewerReadyLine } from '../src/ready-line.ts'

test('parseViewerReadyLine parses console-encoded Zap ready lines', () => {
  const line =
    '2026-11-29T20:00:00.000-0700\tinfo\tduckdbextension/extension.go:221\tViewer ready\t{"url": "http://127.0.0.1:8123", "otlp_http_port": 14318, "otlp_grpc_port": 14317}'
  assert.deepEqual(parseViewerReadyLine(line), {
    url: 'http://127.0.0.1:8123',
    origin: 'http://127.0.0.1:8123',
    otlpHttpPort: 14318,
    otlpGrpcPort: 14317,
  })
})

test('parseViewerReadyLine parses JSON-encoded Zap ready lines and IPv6 origins', () => {
  const line = JSON.stringify({
    level: 'info',
    msg: 'Viewer ready',
    url: 'http://[::1]:8000/',
    otlp_http_port: 4318,
    otlp_grpc_port: 4317,
  })
  assert.deepEqual(parseViewerReadyLine(line), {
    url: 'http://[::1]:8000',
    origin: 'http://[::1]:8000',
    otlpHttpPort: 4318,
    otlpGrpcPort: 4317,
  })
})

test('parseViewerReadyLine ignores unrelated lines, credentials, paths, and non-http URLs', () => {
  assert.equal(
    parseViewerReadyLine(
      'Everything is ready. Begin running and processing data.'
    ),
    null
  )
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Viewer ready","url":"file:///etc/passwd"}'
    ),
    null
  )
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Viewer ready","url":"https://127.0.0.1:8000"}'
    ),
    null
  )
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Viewer ready","url":"http://user:pass@127.0.0.1:8000/"}'
    ),
    null
  )
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Viewer ready","url":"http://127.0.0.1:8000/evil"}'
    ),
    null
  )
  assert.equal(
    parseViewerReadyLine(
      '{"level":"info","msg":"Other","url":"http://localhost:8000"}'
    ),
    null
  )
})

test('parseViewerReadyLine preserves boolean open_browser and ignores non-boolean values', () => {
  const openTrue = JSON.stringify({
    level: 'info',
    msg: 'Viewer ready',
    url: 'http://127.0.0.1:8000',
    open_browser: true,
  })
  assert.deepEqual(parseViewerReadyLine(openTrue), {
    url: 'http://127.0.0.1:8000',
    origin: 'http://127.0.0.1:8000',
    openBrowser: true,
  })

  const openFalse =
    '2026-11-29T20:00:00.000-0700\tinfo\tduckdbextension/extension.go:221\tViewer ready\t{"url": "http://127.0.0.1:8123", "open_browser": false}'
  assert.deepEqual(parseViewerReadyLine(openFalse), {
    url: 'http://127.0.0.1:8123',
    origin: 'http://127.0.0.1:8123',
    openBrowser: false,
  })

  const omitted = JSON.stringify({
    level: 'info',
    msg: 'Viewer ready',
    url: 'http://127.0.0.1:8000',
  })
  const omittedInfo = parseViewerReadyLine(omitted)
  assert.ok(omittedInfo)
  assert.equal('openBrowser' in omittedInfo, false)

  for (const invalid of ['false', 'true', 0, 1, null, {}, []]) {
    const line = JSON.stringify({
      level: 'info',
      msg: 'Viewer ready',
      url: 'http://127.0.0.1:8000',
      open_browser: invalid,
    })
    const info = parseViewerReadyLine(line)
    assert.ok(info)
    assert.equal('openBrowser' in info, false)
  }
})

test('parsePortInUseLine extracts conflicting ports across Unix and Windows socket errors', () => {
  assert.equal(
    parsePortInUseLine(
      'Error: listen tcp 127.0.0.1:4318: bind: address already in use'
    ),
    4318
  )
  assert.equal(
    parsePortInUseLine(
      'Error: listen tcp [::1]:8000: bind: address already in use'
    ),
    8000
  )
  assert.equal(
    parsePortInUseLine(
      'Error: listen tcp 127.0.0.1:4317: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted.'
    ),
    4317
  )
  assert.equal(
    parsePortInUseLine(
      'Error: listen tcp 127.0.0.1:9005: bind: An attempt was made to access a socket in a way forbidden by its access permissions.'
    ),
    9005
  )
  assert.equal(parsePortInUseLine('Normal startup log line'), null)
})
