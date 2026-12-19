import assert from 'node:assert/strict'
import test from 'node:test'
import {
  formatCollectorExitError,
  isAuthorizedRestartSender,
  normalizeExternalHttpsUrl,
  resolveBinaryPath,
  resolveRestartTargetUrl,
  resolveSettingsFilePath,
  sameOrigin,
  shouldOpenInitialWindow,
  shouldQuitOnLastWindowClosed,
  verifyViewerOriginRequest,
} from '../src/runtime-policy.ts'

test('sameOrigin matches identical origins only', () => {
  assert.equal(
    sameOrigin('http://127.0.0.1:8000/traces', 'http://127.0.0.1:8000'),
    true
  )
  assert.equal(
    sameOrigin('http://127.0.0.1:8001/traces', 'http://127.0.0.1:8000'),
    false
  )
  assert.equal(sameOrigin('about:blank', 'http://127.0.0.1:8000'), false)
  assert.equal(sameOrigin('http://127.0.0.1:8000', null), false)
})

test('normalizeExternalHttpsUrl permits only external credential-free HTTPS URLs', () => {
  const origin = 'http://127.0.0.1:8000'
  assert.equal(
    normalizeExternalHttpsUrl('https://opentelemetry.io/docs/', origin),
    'https://opentelemetry.io/docs/'
  )
  assert.equal(normalizeExternalHttpsUrl('http://example.com', origin), null)
  assert.equal(
    normalizeExternalHttpsUrl('https://user:pass@example.com', origin),
    null
  )
  assert.equal(normalizeExternalHttpsUrl('file:///etc/passwd', origin), null)
  assert.equal(
    normalizeExternalHttpsUrl('https://example.com', 'https://example.com'),
    null
  )
  assert.equal(
    normalizeExternalHttpsUrl(
      `https://example.com/${'a'.repeat(2050)}`,
      origin
    ),
    null
  )
})

test('resolveRestartTargetUrl preserves same-origin paths safely and blocks protocol-relative bypasses', () => {
  const nextReady = 'http://127.0.0.1:9001'
  const nextOrigin = 'http://127.0.0.1:9001'
  assert.equal(
    resolveRestartTargetUrl(
      'http://127.0.0.1:8000/traces/abc?q=1#frag',
      'http://127.0.0.1:8000',
      nextReady,
      nextOrigin
    ),
    'http://127.0.0.1:9001/traces/abc?q=1#frag'
  )
  assert.equal(
    resolveRestartTargetUrl(
      'about:blank',
      'http://127.0.0.1:8000',
      nextReady,
      nextOrigin
    ),
    nextReady
  )
  assert.equal(
    resolveRestartTargetUrl(
      'https://evil.example/steal',
      'http://127.0.0.1:8000',
      nextReady,
      nextOrigin
    ),
    nextReady
  )
})

test('resolveBinaryPath locks packaged builds to resourcesPath and allows env override only in dev', () => {
  assert.equal(
    resolveBinaryPath({
      isPackaged: true,
      platform: 'darwin',
      resourcesPath: '/Applications/OTel.app/Contents/Resources',
      devModuleDir: '/repo/desktop/out',
      envOverride: '/tmp/evil-bin',
    }),
    '/Applications/OTel.app/Contents/Resources/otel-desktop-viewer'
  )
  assert.equal(
    resolveBinaryPath({
      isPackaged: true,
      platform: 'win32',
      resourcesPath: 'C:\\App\\resources',
      devModuleDir: '/repo/desktop/out',
      envOverride: 'C:\\evil.exe',
    }),
    'C:\\App\\resources\\otel-desktop-viewer.exe'
  )
  assert.equal(
    resolveBinaryPath({
      isPackaged: false,
      platform: 'darwin',
      resourcesPath: '/ignored',
      devModuleDir: '/repo/desktop/out',
      envOverride: '/tmp/custom-viewer',
    }),
    '/tmp/custom-viewer'
  )
  assert.equal(
    resolveBinaryPath({
      isPackaged: false,
      platform: 'darwin',
      resourcesPath: '/ignored',
      devModuleDir: '/repo/desktop/out',
      envOverride: undefined,
    }),
    '/repo/otel-desktop-viewer'
  )
})

test('resolveSettingsFilePath matches OS app-data locations', () => {
  assert.equal(
    resolveSettingsFilePath('darwin', {}, '/Users/mila'),
    '/Users/mila/Library/Application Support/com.ctrlspice.otel-desktop-viewer/settings/settings.json'
  )
  assert.equal(
    resolveSettingsFilePath(
      'win32',
      { LOCALAPPDATA: 'C:\\Users\\mila\\Local' },
      'C:\\Users\\mila'
    ),
    'C:\\Users\\mila\\Local\\OTel Desktop Viewer\\settings\\settings.json'
  )
  assert.equal(
    resolveSettingsFilePath('win32', {}, 'C:\\Users\\mila'),
    'C:\\Users\\mila\\AppData\\Local\\OTel Desktop Viewer\\settings\\settings.json'
  )
  assert.equal(
    resolveSettingsFilePath(
      'linux',
      { XDG_DATA_HOME: '/custom/data' },
      '/home/mila'
    ),
    '/custom/data/otel-desktop-viewer/settings/settings.json'
  )
  assert.equal(
    resolveSettingsFilePath(
      'linux',
      { XDG_DATA_HOME: 'relative/path' },
      '/home/mila'
    ),
    '/home/mila/.local/share/otel-desktop-viewer/settings/settings.json'
  )
})

test('formatCollectorExitError surfaces busy port, last stderr line, or fallback status', () => {
  assert.equal(
    formatCollectorExitError({
      busyPort: 8000,
      recentLines: ['listen tcp 127.0.0.1:8000: bind: address already in use'],
      code: 1,
      signal: null,
      duringStartup: true,
    }),
    'Port 8000 is already in use.'
  )
  assert.equal(
    formatCollectorExitError({
      busyPort: null,
      recentLines: ['  invalid settings.json  '],
      code: 1,
      signal: null,
      duringStartup: true,
    }),
    'invalid settings.json'
  )
  assert.equal(
    formatCollectorExitError({
      busyPort: null,
      recentLines: [],
      code: 1,
      signal: null,
      duringStartup: false,
    }),
    'The bundled viewer stopped unexpectedly.'
  )
})

test('isAuthorizedRestartSender requires live window, mainFrame match, and trusted origin', () => {
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/settings',
      trustedOrigin: 'http://127.0.0.1:8000',
    }),
    true
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: false,
      frameUrl: 'http://127.0.0.1:8000/settings',
      trustedOrigin: 'http://127.0.0.1:8000',
    }),
    false
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'https://evil.example',
      trustedOrigin: 'http://127.0.0.1:8000',
    }),
    false
  )
})

test('verifyViewerOriginRequest validates import-config payloads, cancels non-OK bodies, and distinguishes timeouts', async () => {
  const controller = new AbortController()
  let seenInit: RequestInit | undefined
  await verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
    fetchFn: async (input, init) => {
      assert.equal(input, 'http://127.0.0.1:8000/api/import-config')
      seenInit = init
      return Response.json({ otlpHttpPort: 4318, otlpGrpcPort: 4317 })
    },
  })
  assert.equal(seenInit?.redirect, 'error')

  let cancelled = false
  const body = new ReadableStream<Uint8Array>({
    cancel() {
      cancelled = true
    },
  })
  await assert.rejects(
    verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
      fetchFn: async () => new Response(body, { status: 503 }),
    }),
    /Viewer verification endpoint returned HTTP 503\./
  )
  assert.equal(cancelled, true)

  for (const invalidBody of [
    'not-json',
    'null',
    '[]',
    '{}',
    JSON.stringify({ otlpHttpPort: 0 }),
    JSON.stringify({ otlpHttpPort: 65536 }),
    JSON.stringify({ otlpHttpPort: 4318.5 }),
    JSON.stringify({ otlpHttpPort: '4318' }),
  ]) {
    await assert.rejects(
      verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
        fetchFn: async () =>
          new Response(invalidBody, {
            status: 200,
            headers: { 'content-type': 'application/json' },
          }),
      }),
      /The bundled viewer returned an invalid import-config payload\./
    )
  }

  await assert.rejects(
    verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
      timeoutMs: 5,
      fetchFn: (_input, init) =>
        new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => {
            reject(init.signal?.reason)
          })
        }),
    }),
    /Timed out verifying the bundled viewer endpoint\./
  )

  await assert.rejects(
    verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
      fetchFn: async () => {
        throw new DOMException('Request timed out', 'TimeoutError')
      },
    }),
    /Timed out verifying the bundled viewer endpoint\./
  )

  await assert.rejects(
    verifyViewerOriginRequest('http://127.0.0.1:8000', controller.signal, {
      timeoutMs: 5,
      fetchFn: (_input, init) => {
        const delayedResponse = new Response(
          new ReadableStream<Uint8Array>({
            start(streamController) {
              init?.signal?.addEventListener('abort', () => {
                streamController.error(init.signal?.reason)
              })
            },
          }),
          { status: 200, headers: { 'content-type': 'application/json' } }
        )
        return Promise.resolve(delayedResponse)
      },
    }),
    /Timed out verifying the bundled viewer endpoint\./
  )

  const callerAborted = new AbortController()
  callerAborted.abort(new DOMException('Cancelled by caller', 'AbortError'))
  await assert.rejects(
    verifyViewerOriginRequest('http://127.0.0.1:8000', callerAborted.signal, {
      fetchFn: async (_input, init) => {
        throw init?.signal?.reason
      },
    }),
    (err: unknown) => err instanceof DOMException && err.name === 'AbortError'
  )
})

test('ordinary and headless startup create a window without a tray', () => {
  const createTray = (): never => assert.fail('unexpected tray creation')
  assert.ok(
    shouldOpenInitialWindow({ headless: false, startInTray: false, createTray })
  )
  assert.ok(
    shouldOpenInitialWindow({ headless: true, startInTray: true, createTray })
  )
})

test('tray startup opens a window only if tray creation fails', () => {
  const options = { headless: false, startInTray: true }
  assert.equal(
    shouldOpenInitialWindow({ ...options, createTray: () => true }),
    false
  )
  assert.equal(
    shouldOpenInitialWindow({ ...options, createTray: () => false }),
    true
  )
})

test('last window close keeps the app running on macOS or with a tray', () => {
  for (const platform of ['linux', 'win32'] as const) {
    assert.equal(shouldQuitOnLastWindowClosed(platform, false), true)
    assert.equal(shouldQuitOnLastWindowClosed(platform, true), false)
  }
  assert.equal(shouldQuitOnLastWindowClosed('darwin', false), false)
  assert.equal(shouldQuitOnLastWindowClosed('darwin', true), false)
})
