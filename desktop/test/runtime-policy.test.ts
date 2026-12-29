import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildCleanLinuxProbeEnv,
  formatCollectorExitError,
  hasLinuxStatusNotifierHost,
  isAuthorizedRestartSender,
  isTrayHostAvailable,
  normalizeExternalHttpsUrl,
  normalizeLocalViewerUrl,
  parseLinuxDbusBooleanReply,
  resolveAuthorizedRestartOrigins,
  resolveBinaryPath,
  resolveFocusSurfaceAction,
  resolveRestartTargetUrl,
  resolveSettingsFilePath,
  resolveTrayMenuCapabilities,
  resolveTrustedNavigationOrigin,
  sameOrigin,
  shouldOpenWindowOnStartup,
  shouldQuitOnAllWindowsClosed,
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

test('resolveTrustedNavigationOrigin exposes only active or next restart origins', () => {
  assert.equal(resolveTrustedNavigationOrigin({ status: 'idle' }), null)
  assert.equal(resolveTrustedNavigationOrigin({ status: 'starting' }), null)
  assert.equal(
    resolveTrustedNavigationOrigin({
      status: 'running',
      origin: 'http://127.0.0.1:8000',
    }),
    'http://127.0.0.1:8000'
  )
  assert.equal(
    resolveTrustedNavigationOrigin({
      status: 'restarting',
      previousOrigin: 'http://127.0.0.1:8000',
      nextOrigin: null,
    }),
    null
  )
  assert.equal(
    resolveTrustedNavigationOrigin({
      status: 'restarting',
      previousOrigin: 'http://127.0.0.1:8000',
      nextOrigin: 'http://127.0.0.1:8001',
    }),
    'http://127.0.0.1:8001'
  )
  assert.equal(resolveTrustedNavigationOrigin({ status: 'failed' }), null)
  assert.equal(resolveTrustedNavigationOrigin({ status: 'quitting' }), null)
})

test('resolveAuthorizedRestartOrigins deduplicates restart origins and rejects inactive states', () => {
  assert.deepEqual(resolveAuthorizedRestartOrigins({ status: 'idle' }), [])
  assert.deepEqual(resolveAuthorizedRestartOrigins({ status: 'starting' }), [])
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'running',
      origin: 'http://127.0.0.1:8000',
    }),
    ['http://127.0.0.1:8000']
  )
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'restarting',
      previousOrigin: null,
      nextOrigin: null,
    }),
    []
  )
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'restarting',
      previousOrigin: 'http://127.0.0.1:8000',
      nextOrigin: null,
    }),
    ['http://127.0.0.1:8000']
  )
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'restarting',
      previousOrigin: null,
      nextOrigin: 'http://127.0.0.1:8001',
    }),
    ['http://127.0.0.1:8001']
  )
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'restarting',
      previousOrigin: 'http://127.0.0.1:8000',
      nextOrigin: 'http://127.0.0.1:8000',
    }),
    ['http://127.0.0.1:8000']
  )
  assert.deepEqual(
    resolveAuthorizedRestartOrigins({
      status: 'restarting',
      previousOrigin: 'http://127.0.0.1:8000',
      nextOrigin: 'http://127.0.0.1:8001',
    }),
    ['http://127.0.0.1:8000', 'http://127.0.0.1:8001']
  )
  assert.deepEqual(resolveAuthorizedRestartOrigins({ status: 'failed' }), [])
  assert.deepEqual(resolveAuthorizedRestartOrigins({ status: 'quitting' }), [])
})

test('resolveFocusSurfaceAction maps all collector statuses, quitting, and window presence', () => {
  for (const status of [
    'idle',
    'starting',
    'running',
    'restarting',
    'failed',
    'quitting',
  ] as const) {
    for (const hasMainWindow of [false, true]) {
      assert.equal(
        resolveFocusSurfaceAction({
          status,
          isQuitting: true,
          hasMainWindow,
        }),
        'none'
      )
    }
  }

  assert.equal(
    resolveFocusSurfaceAction({
      status: 'quitting',
      isQuitting: false,
      hasMainWindow: true,
    }),
    'none'
  )
  assert.equal(
    resolveFocusSurfaceAction({
      status: 'quitting',
      isQuitting: false,
      hasMainWindow: false,
    }),
    'none'
  )

  for (const hasMainWindow of [false, true]) {
    assert.equal(
      resolveFocusSurfaceAction({
        status: 'failed',
        isQuitting: false,
        hasMainWindow,
      }),
      'focus-or-open-recovery'
    )
    assert.equal(
      resolveFocusSurfaceAction({
        status: 'running',
        isQuitting: false,
        hasMainWindow,
      }),
      'open-or-focus-main'
    )
    assert.equal(
      resolveFocusSurfaceAction({
        status: 'idle',
        isQuitting: false,
        hasMainWindow,
      }),
      'defer-open-until-ready'
    )
    assert.equal(
      resolveFocusSurfaceAction({
        status: 'starting',
        isQuitting: false,
        hasMainWindow,
      }),
      'defer-open-until-ready'
    )
  }

  assert.equal(
    resolveFocusSurfaceAction({
      status: 'restarting',
      isQuitting: false,
      hasMainWindow: true,
    }),
    'focus-existing-main'
  )
  assert.equal(
    resolveFocusSurfaceAction({
      status: 'restarting',
      isQuitting: false,
      hasMainWindow: false,
    }),
    'defer-open-until-ready'
  )
})

test('isAuthorizedRestartSender requires live window, mainFrame match, and authorized collector origin', () => {
  const runningState = {
    status: 'running' as const,
    origin: 'http://127.0.0.1:8000',
  }
  const restartingState = {
    status: 'restarting' as const,
    previousOrigin: 'http://127.0.0.1:8000',
    nextOrigin: 'http://127.0.0.1:8001',
  }
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/settings',
      collectorState: runningState,
    }),
    true
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/settings',
      collectorState: restartingState,
    }),
    true
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8001/settings',
      collectorState: restartingState,
    }),
    true
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'https://evil.example',
      collectorState: restartingState,
    }),
    false
  )
  for (const inactiveState of [
    { status: 'idle' as const },
    { status: 'starting' as const },
    { status: 'failed' as const },
    { status: 'quitting' as const },
  ]) {
    assert.equal(
      isAuthorizedRestartSender({
        hasWindow: true,
        sameWebContents: true,
        sameMainFrame: true,
        frameUrl: 'http://127.0.0.1:8000/settings',
        collectorState: inactiveState,
      }),
      false
    )
  }
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: false,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/settings',
      collectorState: runningState,
    }),
    false
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: false,
      sameMainFrame: true,
      frameUrl: 'http://127.0.0.1:8000/settings',
      collectorState: runningState,
    }),
    false
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: false,
      frameUrl: 'http://127.0.0.1:8000/settings',
      collectorState: runningState,
    }),
    false
  )
  assert.equal(
    isAuthorizedRestartSender({
      hasWindow: true,
      sameWebContents: true,
      sameMainFrame: true,
      frameUrl: 'https://evil.example',
      collectorState: runningState,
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

test('normalizeLocalViewerUrl allows only the trusted bare http origin', () => {
  const origin = 'http://127.0.0.1:8123'
  assert.equal(normalizeLocalViewerUrl(origin, origin), `${origin}/`)
  assert.equal(normalizeLocalViewerUrl(`${origin}/`, origin), `${origin}/`)
  assert.equal(
    normalizeLocalViewerUrl('http://[::1]:8123', 'http://[::1]:8123'),
    'http://[::1]:8123/'
  )
  assert.equal(normalizeLocalViewerUrl(undefined, origin), null)
  assert.equal(normalizeLocalViewerUrl(null, origin), null)
  assert.equal(normalizeLocalViewerUrl('', origin), null)
  assert.equal(normalizeLocalViewerUrl(origin, null), null)
  assert.equal(normalizeLocalViewerUrl(origin, ''), null)
  assert.equal(normalizeLocalViewerUrl('https://127.0.0.1:8123', origin), null)
  assert.equal(
    normalizeLocalViewerUrl('http://user:pass@127.0.0.1:8123/', origin),
    null
  )
  assert.equal(
    normalizeLocalViewerUrl('http://127.0.0.1:8123/traces', origin),
    null
  )
  assert.equal(
    normalizeLocalViewerUrl('http://127.0.0.1:8123/?a=1', origin),
    null
  )
  assert.equal(
    normalizeLocalViewerUrl('http://127.0.0.1:8123/#frag', origin),
    null
  )
  assert.equal(normalizeLocalViewerUrl('http://127.0.0.1:9999', origin), null)
  assert.equal(normalizeLocalViewerUrl('not a url', origin), null)
})

test('shouldOpenWindowOnStartup honors openBrowser and avoids stranding tray-less Win/Linux apps', () => {
  for (const platform of ['darwin', 'win32', 'linux'] as const) {
    assert.equal(
      shouldOpenWindowOnStartup({
        openBrowser: true,
        hasTray: false,
        platform,
      }),
      true
    )
    assert.equal(
      shouldOpenWindowOnStartup({
        openBrowser: undefined,
        hasTray: true,
        platform,
      }),
      true
    )
    assert.equal(
      shouldOpenWindowOnStartup({
        openBrowser: false,
        hasTray: true,
        platform,
      }),
      false
    )
  }

  assert.equal(
    shouldOpenWindowOnStartup({
      openBrowser: false,
      hasTray: false,
      platform: 'darwin',
    }),
    false
  )
  assert.equal(
    shouldOpenWindowOnStartup({
      openBrowser: false,
      hasTray: false,
      platform: 'win32',
    }),
    true
  )
  assert.equal(
    shouldOpenWindowOnStartup({
      openBrowser: false,
      hasTray: false,
      platform: 'linux',
    }),
    true
  )
})

test('shouldQuitOnAllWindowsClosed keeps macOS and tray-backed apps alive', () => {
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: false,
      platform: 'darwin',
    }),
    false
  )
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: true,
      platform: 'darwin',
    }),
    false
  )
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: true,
      platform: 'win32',
    }),
    false
  )
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: true,
      platform: 'linux',
    }),
    false
  )
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: false,
      platform: 'win32',
    }),
    true
  )
  assert.equal(
    shouldQuitOnAllWindowsClosed({
      hasTray: false,
      platform: 'linux',
    }),
    true
  )
})

test('resolveTrayMenuCapabilities gates each item on collector status and viewer URL', () => {
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'idle',
      viewerBrowserUrl: 'http://127.0.0.1:8000/',
    }),
    {
      canOpenWindow: false,
      canOpenInBrowser: false,
      canOpenSettings: false,
      canRestart: false,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'starting',
      viewerBrowserUrl: null,
    }),
    {
      canOpenWindow: false,
      canOpenInBrowser: false,
      canOpenSettings: false,
      canRestart: false,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'running',
      viewerBrowserUrl: 'http://127.0.0.1:8000/',
    }),
    {
      canOpenWindow: true,
      canOpenInBrowser: true,
      canOpenSettings: true,
      canRestart: true,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'running',
      viewerBrowserUrl: null,
    }),
    {
      canOpenWindow: true,
      canOpenInBrowser: false,
      canOpenSettings: true,
      canRestart: true,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'failed',
      viewerBrowserUrl: 'http://127.0.0.1:8000/',
    }),
    {
      canOpenWindow: true,
      canOpenInBrowser: false,
      canOpenSettings: false,
      canRestart: true,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'restarting',
      viewerBrowserUrl: null,
    }),
    {
      canOpenWindow: false,
      canOpenInBrowser: false,
      canOpenSettings: false,
      canRestart: false,
      canQuit: true,
    }
  )
  assert.deepEqual(
    resolveTrayMenuCapabilities({
      status: 'quitting',
      viewerBrowserUrl: 'http://127.0.0.1:8000/',
    }),
    {
      canOpenWindow: false,
      canOpenInBrowser: false,
      canOpenSettings: false,
      canRestart: false,
      canQuit: false,
    }
  )
})

function makeEnoentError(): Error & { code: string } {
  return Object.assign(new Error('spawn ENOENT'), { code: 'ENOENT' })
}

test('buildCleanLinuxProbeEnv strips AppImage loader variables and undefined entries', () => {
  const cleaned = buildCleanLinuxProbeEnv({
    PATH: '/usr/bin:/bin',
    DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus',
    XDG_RUNTIME_DIR: '/run/user/1000',
    APPIMAGE: '/tmp/app.AppImage',
    APPDIR: '/tmp/.mount_app',
    LD_LIBRARY_PATH: '/tmp/.mount_app/usr/lib',
    LD_PRELOAD: '/tmp/.mount_app/preload.so',
    GIO_MODULE_DIR: '/tmp/.mount_app/gio',
    UNSET_VAR: undefined,
  })
  assert.deepEqual(cleaned, {
    PATH: '/usr/bin:/bin',
    DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus',
    XDG_RUNTIME_DIR: '/run/user/1000',
  })
  assert.equal('UNSET_VAR' in cleaned, false)
})

test('parseLinuxDbusBooleanReply handles boolean and variant-boolean replies strictly', () => {
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'boolean', '   boolean true\n'),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'boolean', 'boolean true'),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'boolean', 'variant boolean true'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'boolean', '   boolean false\n'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'boolean', 'boolean true extra'),
    false
  )
  assert.equal(parseLinuxDbusBooleanReply('dbus-send', 'boolean', ''), false)

  assert.equal(
    parseLinuxDbusBooleanReply(
      'dbus-send',
      'variant-boolean',
      '   boolean true\n'
    ),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply(
      'dbus-send',
      'variant-boolean',
      '   variant boolean true\n'
    ),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply(
      'dbus-send',
      'variant-boolean',
      'variant boolean false\n'
    ),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply(
      'dbus-send',
      'variant-boolean',
      'variant boolean true extra'
    ),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('dbus-send', 'variant-boolean', ''),
    false
  )

  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'boolean', '(true,)\n'),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'boolean', ' ( true ) '),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'boolean', '(<true>,)\n'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'boolean', '(false,)\n'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'boolean', '(true, true)'),
    false
  )
  assert.equal(parseLinuxDbusBooleanReply('gdbus', 'boolean', ''), false)

  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'variant-boolean', '(<true>,)\n'),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'variant-boolean', ' ( < true > ) '),
    true
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'variant-boolean', '(true,)\n'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'variant-boolean', '(<false>,)\n'),
    false
  )
  assert.equal(
    parseLinuxDbusBooleanReply('gdbus', 'variant-boolean', ''),
    false
  )
})

test('hasLinuxStatusNotifierHost honors env overrides and headless CI default', () => {
  let called = false
  const runCommand = () => {
    called = true
    return 'boolean false\n'
  }
  assert.equal(
    hasLinuxStatusNotifierHost({
      env: { OTEL_DESKTOP_LINUX_TRAY_HOST: ' 1 ' },
      runCommand,
    }),
    true
  )
  assert.equal(
    hasLinuxStatusNotifierHost({
      env: { OTEL_DESKTOP_LINUX_TRAY_HOST: '0', OTEL_DESKTOP_HEADLESS: '1' },
      runCommand,
    }),
    false
  )
  assert.equal(
    hasLinuxStatusNotifierHost({
      env: { OTEL_DESKTOP_HEADLESS: '1' },
      runCommand,
    }),
    true
  )
  assert.equal(called, false)
})

test('hasLinuxStatusNotifierHost returns false without DBus address or runtime bus socket', () => {
  let called = false
  const runCommand = () => {
    called = true
    return 'boolean true\n'
  }
  const checkedPaths: string[] = []
  assert.equal(
    hasLinuxStatusNotifierHost({
      env: {
        DBUS_SESSION_BUS_ADDRESS: '   ',
        XDG_RUNTIME_DIR: '/run/user/1000',
      },
      fileExists: filePath => {
        checkedPaths.push(filePath)
        return false
      },
      runCommand,
    }),
    false
  )
  assert.deepEqual(checkedPaths, ['/run/user/1000/bus'])

  assert.equal(
    hasLinuxStatusNotifierHost({
      env: { XDG_RUNTIME_DIR: 'relative/dir' },
      fileExists: () => {
        throw new Error('relative XDG_RUNTIME_DIR should not be probed')
      },
      runCommand,
    }),
    false
  )
  assert.equal(called, false)
})

test('hasLinuxStatusNotifierHost verifies watcher ownership and host registration via dbus-send with clean env', () => {
  const seen: Array<{
    file: string
    args: ReadonlyArray<string>
    env: NodeJS.ProcessEnv
    timeout: number
    encoding: string
    stdio: ReadonlyArray<string>
  }> = []
  let tick = 0
  const clock = [1000, 1000, 1120]
  const result = hasLinuxStatusNotifierHost({
    env: {
      PATH: '/usr/bin',
      XDG_RUNTIME_DIR: '/run/user/1000',
      APPIMAGE: '/tmp/viewer.AppImage',
      LD_LIBRARY_PATH: '/tmp/lib',
    },
    timeoutMs: 250,
    now: () => clock[tick++] ?? 1120,
    fileExists: filePath => filePath === '/run/user/1000/bus',
    runCommand: (file, args, options) => {
      seen.push({
        file,
        args,
        env: options.env,
        timeout: options.timeout,
        encoding: options.encoding,
        stdio: options.stdio,
      })
      return seen.length === 1
        ? '   boolean true\n'
        : '   variant boolean true\n'
    },
  })
  assert.equal(result, true)
  assert.equal(seen.length, 2)
  assert.equal(seen[0]?.file, 'dbus-send')
  assert.deepEqual(seen[0]?.args, [
    '--session',
    '--dest=org.freedesktop.DBus',
    '--type=method_call',
    '--print-reply=literal',
    '/org/freedesktop/DBus',
    'org.freedesktop.DBus.NameHasOwner',
    'string:org.kde.StatusNotifierWatcher',
  ])
  assert.equal(seen[0]?.timeout, 250)
  assert.equal(seen[0]?.encoding, 'utf8')
  assert.deepEqual(seen[0]?.stdio, ['ignore', 'pipe', 'ignore'])
  assert.deepEqual(seen[0]?.env, {
    PATH: '/usr/bin',
    XDG_RUNTIME_DIR: '/run/user/1000',
  })

  assert.equal(seen[1]?.file, 'dbus-send')
  assert.deepEqual(seen[1]?.args, [
    '--session',
    '--dest=org.kde.StatusNotifierWatcher',
    '--type=method_call',
    '--print-reply=literal',
    '/StatusNotifierWatcher',
    'org.freedesktop.DBus.Properties.Get',
    'string:org.kde.StatusNotifierWatcher',
    'string:IsStatusNotifierHostRegistered',
  ])
  assert.equal(seen[1]?.timeout, 130)

  const literalHostResult = hasLinuxStatusNotifierHost({
    env: { DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' },
    runCommand: (_file, args) =>
      args.includes('org.freedesktop.DBus.Properties.Get')
        ? 'boolean true\n'
        : 'boolean true\n',
  })
  assert.equal(literalHostResult, true)

  const hostUnregisteredResult = hasLinuxStatusNotifierHost({
    env: { DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' },
    runCommand: (_file, args) =>
      args.includes('org.freedesktop.DBus.Properties.Get')
        ? 'variant boolean false\n'
        : 'boolean true\n',
  })
  assert.equal(hostUnregisteredResult, false)
})

test('hasLinuxStatusNotifierHost stops on unowned watcher, Step 2 errors, or exhausted timeout budget', () => {
  const env = { DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' }
  const callsFalse: string[] = []
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: file => {
        callsFalse.push(file)
        return '   boolean false\n'
      },
    }),
    false
  )
  assert.deepEqual(callsFalse, ['dbus-send'])

  const callsError: string[] = []
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: file => {
        callsError.push(file)
        throw new Error('timeout')
      },
    }),
    false
  )
  assert.deepEqual(callsError, ['dbus-send'])

  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: (_file, args) => {
        if (args.includes('org.freedesktop.DBus.Properties.Get')) {
          throw new Error('dbus error')
        }
        return 'boolean true\n'
      },
    }),
    false
  )

  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: (_file, args) =>
        args.includes('org.freedesktop.DBus.Properties.Get')
          ? 'unexpected output'
          : 'boolean true\n',
    }),
    false
  )

  let step2Calls = 0
  let tick = 0
  const exhaustedClock = [1000, 1000, 1250]
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      timeoutMs: 250,
      now: () => exhaustedClock[tick++] ?? 1250,
      runCommand: (_file, args, options) => {
        assert.ok(options.timeout > 0)
        if (args.includes('org.freedesktop.DBus.Properties.Get')) {
          step2Calls += 1
        }
        return 'boolean true\n'
      },
    }),
    false
  )
  assert.equal(step2Calls, 0)

  let zeroBudgetCalls = 0
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      timeoutMs: 0,
      now: () => 1000,
      runCommand: () => {
        zeroBudgetCalls += 1
        return 'boolean true\n'
      },
    }),
    false
  )
  assert.equal(zeroBudgetCalls, 0)
})

test('hasLinuxStatusNotifierHost falls back to gdbus only on ENOENT and reuses gdbus for Step 2', () => {
  const env = { DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' }
  const seenCalls: Array<{ file: string; args: ReadonlyArray<string> }> = []
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: (file, args) => {
        seenCalls.push({ file, args })
        if (file === 'dbus-send') {
          throw makeEnoentError()
        }
        return args.includes('org.freedesktop.DBus.Properties.Get')
          ? '(<true>,)\n'
          : '(true,)\n'
      },
    }),
    true
  )
  assert.deepEqual(
    seenCalls.map(entry => entry.file),
    ['dbus-send', 'gdbus', 'gdbus']
  )
  assert.deepEqual(seenCalls[1]?.args, [
    'call',
    '--session',
    '--dest',
    'org.freedesktop.DBus',
    '--object-path',
    '/org/freedesktop/DBus',
    '--method',
    'org.freedesktop.DBus.NameHasOwner',
    'org.kde.StatusNotifierWatcher',
  ])
  assert.deepEqual(seenCalls[2]?.args, [
    'call',
    '--session',
    '--dest',
    'org.kde.StatusNotifierWatcher',
    '--object-path',
    '/StatusNotifierWatcher',
    '--method',
    'org.freedesktop.DBus.Properties.Get',
    'org.kde.StatusNotifierWatcher',
    'IsStatusNotifierHostRegistered',
  ])

  const gdbusOwnerFalseCalls: string[] = []
  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: file => {
        gdbusOwnerFalseCalls.push(file)
        if (file === 'dbus-send') {
          throw makeEnoentError()
        }
        return '(false,)\n'
      },
    }),
    false
  )
  assert.deepEqual(gdbusOwnerFalseCalls, ['dbus-send', 'gdbus'])

  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: (file, args) => {
        if (file === 'dbus-send') {
          throw makeEnoentError()
        }
        return args.includes('org.freedesktop.DBus.Properties.Get')
          ? '(<false>,)\n'
          : '(true,)\n'
      },
    }),
    false
  )

  assert.equal(
    hasLinuxStatusNotifierHost({
      env,
      runCommand: () => {
        throw makeEnoentError()
      },
    }),
    false
  )
})

test('isTrayHostAvailable gates probing to linux only', () => {
  let called = false
  const runCommand = () => {
    called = true
    return 'boolean false\n'
  }
  assert.equal(
    isTrayHostAvailable({ platform: 'darwin', env: {}, runCommand }),
    true
  )
  assert.equal(
    isTrayHostAvailable({ platform: 'win32', env: {}, runCommand }),
    true
  )
  assert.equal(called, false)
  assert.equal(
    isTrayHostAvailable({
      platform: 'linux',
      env: { DBUS_SESSION_BUS_ADDRESS: 'unix:path=/run/user/1000/bus' },
      runCommand,
    }),
    false
  )
  assert.equal(called, true)
})
