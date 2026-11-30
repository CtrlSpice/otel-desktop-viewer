import assert from 'node:assert/strict'
import test from 'node:test'
import {
  formatCollectorExitError,
  isAuthorizedRestartSender,
  isPublicBuildFeaturesJson,
  isPublicFeaturesJson,
  normalizeExternalHttpsUrl,
  resolveBinaryPath,
  resolveRestartTargetUrl,
  resolveSettingsFilePath,
  sameOrigin,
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

test('isPublicFeaturesJson and isPublicBuildFeaturesJson accept only Evals-off manifests', () => {
  assert.equal(isPublicFeaturesJson('{"evals":{"enabled":false}}'), true)
  assert.equal(isPublicFeaturesJson('{"evals":{"enabled":true}}'), false)
  assert.equal(isPublicFeaturesJson('{}'), false)
  assert.equal(isPublicFeaturesJson('not-json'), false)

  assert.equal(isPublicBuildFeaturesJson('{"evals":false}'), true)
  assert.equal(isPublicBuildFeaturesJson('{"evals":true}'), false)
  assert.equal(isPublicBuildFeaturesJson('null'), false)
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
