import assert from 'node:assert/strict'
import test from 'node:test'
import {
  buildElectronBuilderConfig,
  findForbiddenBuildInfo,
  findForbiddenGoDependencies,
  resolveVersion,
} from '../scripts/build.ts'

test('resolveVersion strips v prefix and falls back to 0.0.0 for non-semver values', () => {
  assert.equal(resolveVersion({ OTEL_DESKTOP_VERSION: 'v0.9.0' }), '0.9.0')
  assert.equal(resolveVersion({ GITHUB_REF_NAME: 'v1.2.3-rc.1' }), '1.2.3-rc.1')
  assert.equal(
    resolveVersion({ OTEL_DESKTOP_VERSION: 'feature-branch' }),
    '0.0.0'
  )
})

test('findForbiddenGoDependencies and findForbiddenBuildInfo flag Evals or OpenFeature packages', () => {
  assert.equal(
    findForbiddenGoDependencies(
      'github.com/CtrlSpice/otel-desktop-viewer/internal/collector\n'
    ),
    null
  )
  assert.equal(
    findForbiddenGoDependencies(
      'github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/server/evals\n'
    ),
    '/internal/server/evals'
  )
  assert.equal(
    findForbiddenGoDependencies(
      'github.com/CtrlSpice/otel-desktop-viewer/desktopexporter/internal/store/evals/subpkg\n'
    ),
    '/internal/store/evals/'
  )
  assert.equal(
    findForbiddenGoDependencies('modernc.org/sqlite\n'),
    'modernc.org/'
  )
  assert.equal(
    findForbiddenGoDependencies('modernc.org/libc\n'),
    'modernc.org/'
  )
  assert.equal(
    findForbiddenBuildInfo(
      '\tbuild\t-tags=evals\n\tdep\tgithub.com/open-feature/go-sdk\tv1.0.0\n'
    ),
    'build\t-tags=evals'
  )
  assert.equal(
    findForbiddenBuildInfo(
      '\tbuild\t-tags=\n\tdep\tgithub.com/open-feature/go-sdk\tv1.0.0\n'
    ),
    '\tdep\tgithub.com/open-feature/'
  )
  assert.equal(
    findForbiddenBuildInfo(
      '\tbuild\t-tags=\n\tdep\tmodernc.org/sqlite\tv1.37.0\n'
    ),
    '\tdep\tmodernc.org/'
  )
  assert.equal(
    findForbiddenBuildInfo(
      '\tbuild\t-tags=\n\tdep\tmodernc.org/libc\tv1.75.7\n'
    ),
    '\tdep\tmodernc.org/'
  )
  assert.equal(
    findForbiddenBuildInfo(
      '\tbuild\t-tags=\n\tdep\tgo.uber.org/zap\tv1.27.0\n'
    ),
    null
  )
})

test('buildElectronBuilderConfig configures release fuses, ad-hoc unsigned macOS, and signed macOS entitlements', () => {
  const unsignedLocal = buildElectronBuilderConfig({
    version: '0.0.0',
    binaryName: 'otel-desktop-viewer',
    arch: 'arm64',
    hasMacSigning: false,
    notarizeMac: true,
    testFuses: true,
  })
  assert.equal(unsignedLocal.forceCodeSigning, false)
  assert.deepEqual(unsignedLocal.electronFuses, {
    runAsNode: false,
    enableCookieEncryption: false,
    enableNodeOptionsEnvironmentVariable: false,
    enableNodeCliInspectArguments: true,
    enableEmbeddedAsarIntegrityValidation: true,
    onlyLoadAppFromAsar: true,
    grantFileProtocolExtraPrivileges: false,
    resetAdHocDarwinSignature: true,
  })
  assert.equal(unsignedLocal.mac?.identity, '-')
  assert.equal(unsignedLocal.mac?.hardenedRuntime, false)
  assert.equal(unsignedLocal.mac?.notarize, false)
  assert.equal(unsignedLocal.mac?.entitlements, undefined)

  const signedRelease = buildElectronBuilderConfig({
    version: '0.9.0',
    binaryName: 'otel-desktop-viewer',
    arch: 'arm64',
    hasMacSigning: true,
    notarizeMac: true,
    testFuses: false,
  })
  assert.equal(signedRelease.forceCodeSigning, true)
  assert.equal(
    signedRelease.electronFuses?.enableNodeCliInspectArguments,
    false
  )
  assert.equal(signedRelease.electronFuses?.resetAdHocDarwinSignature, false)
  assert.equal(signedRelease.mac?.identity, undefined)
  assert.equal(signedRelease.mac?.hardenedRuntime, true)
  assert.equal(signedRelease.mac?.entitlements, 'build/entitlements.mac.plist')
  assert.equal(
    signedRelease.mac?.entitlementsInherit,
    'build/entitlements.mac.inherit.plist'
  )
  assert.equal(signedRelease.mac?.notarize, undefined)

  const signedDispatch = buildElectronBuilderConfig({
    version: '0.9.0',
    binaryName: 'otel-desktop-viewer',
    arch: 'arm64',
    hasMacSigning: true,
    notarizeMac: false,
    testFuses: false,
  })
  assert.equal(signedDispatch.mac?.notarize, false)
})
