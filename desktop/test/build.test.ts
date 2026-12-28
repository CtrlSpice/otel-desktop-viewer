import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import { buildElectronBuilderConfig, resolveVersion } from '../scripts/build.ts'

test('resolveVersion strips v prefix and falls back to 0.0.0 for non-semver values', () => {
  assert.equal(resolveVersion({ OTEL_DESKTOP_VERSION: 'v0.9.0' }), '0.9.0')
  assert.equal(resolveVersion({ GITHUB_REF_NAME: 'v1.2.3-rc.1' }), '1.2.3-rc.1')
  assert.equal(
    resolveVersion({ OTEL_DESKTOP_VERSION: 'feature-branch' }),
    '0.0.0'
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

  assert.equal(
    unsignedLocal.linux?.artifactName,
    'OTel-Desktop-Viewer-${version}-${arch}.${ext}'
  )
  assert.deepEqual(unsignedLocal.linux?.target, [
    { target: 'AppImage', arch: ['arm64'] },
  ])

  const linuxX64 = buildElectronBuilderConfig({
    version: '0.11.0',
    binaryName: 'otel-desktop-viewer',
    arch: 'x64',
    hasMacSigning: false,
    notarizeMac: false,
    testFuses: false,
  })
  assert.equal(
    linuxX64.linux?.artifactName,
    'OTel-Desktop-Viewer-${version}-${arch}.${ext}'
  )
  assert.deepEqual(linuxX64.linux?.target, [
    { target: 'AppImage', arch: ['x64'] },
  ])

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

test('buildElectronBuilderConfig switches only inspect fuse when reusing staged binary', () => {
  const shared = {
    version: '0.11.0',
    binaryName: 'otel-desktop-viewer',
    arch: 'x64',
    hasMacSigning: false,
    notarizeMac: false,
  }
  const testBuild = buildElectronBuilderConfig({
    ...shared,
    testFuses: true,
  })
  const releaseBuild = buildElectronBuilderConfig({
    ...shared,
    testFuses: false,
  })

  assert.equal(testBuild.electronFuses?.enableNodeCliInspectArguments, true)
  assert.equal(releaseBuild.electronFuses?.enableNodeCliInspectArguments, false)
  assert.deepEqual(testBuild.extraResources, [
    { from: 'stage', to: '.', filter: ['otel-desktop-viewer'] },
  ])
  assert.deepEqual(releaseBuild.extraResources, testBuild.extraResources)
  assert.deepEqual(
    {
      ...testBuild,
      electronFuses: {
        ...testBuild.electronFuses,
        enableNodeCliInspectArguments: false,
      },
    },
    releaseBuild
  )
})

test('package.json defines self-contained package and release-fused package:reuse-binary scripts', () => {
  const raw = readFileSync(new URL('../package.json', import.meta.url), 'utf8')
  const parsed: unknown = JSON.parse(raw)
  assert.ok(
    typeof parsed === 'object' && parsed !== null && 'scripts' in parsed
  )
  const { scripts: rawScripts } = parsed
  assert.ok(typeof rawScripts === 'object' && rawScripts !== null)
  const scripts = new Map<string, string>()
  for (const [name, command] of Object.entries(rawScripts)) {
    if (typeof command === 'string') {
      scripts.set(name, command)
    }
  }

  assert.equal(
    scripts.get('package:dir'),
    'node scripts/build.ts --test-fuses && electron-builder --dir --publish never -c electron-builder.json'
  )
  assert.equal(
    scripts.get('package'),
    'npm run build && electron-builder --publish never -c electron-builder.json'
  )
  assert.equal(
    scripts.get('package:reuse-binary'),
    'node scripts/build.ts --skip-go && electron-builder --publish never -c electron-builder.json'
  )
})
