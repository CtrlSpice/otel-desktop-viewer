import { execFileSync } from 'node:child_process'
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdirSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import path from 'node:path'
import type { Configuration } from 'electron-builder'

const desktopDir = path.resolve(import.meta.dirname, '..')
const repoRoot = path.resolve(desktopDir, '..')
const outDir = path.join(desktopDir, 'out')
const stageDir = path.join(desktopDir, 'stage')
const binaryName =
  process.platform === 'win32'
    ? 'otel-desktop-viewer.exe'
    : 'otel-desktop-viewer'
const stagedBinary = path.join(stageDir, binaryName)

export type VersionEnv = {
  OTEL_DESKTOP_VERSION?: string
  GITHUB_REF_NAME?: string
}

export type BuilderConfigOptions = {
  version: string
  binaryName: string
  arch: string
  hasMacSigning: boolean
  notarizeMac: boolean
  testFuses: boolean
}

export function resolveVersion(env: VersionEnv): string {
  const fromEnv =
    env.OTEL_DESKTOP_VERSION?.trim() || env.GITHUB_REF_NAME?.trim() || ''
  const stripped = fromEnv.replace(/^v/, '')
  if (/^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/.test(stripped)) {
    return stripped
  }
  return '0.0.0'
}

export function buildElectronBuilderConfig(
  options: BuilderConfigOptions
): Configuration {
  const linuxArch = options.arch === 'arm64' ? 'arm64' : 'x64'
  return {
    appId: 'com.ctrlspice.otel-desktop-viewer',
    productName: 'OTel Desktop Viewer',
    asar: true,
    npmRebuild: false,
    forceCodeSigning: options.hasMacSigning,
    toolsets: {
      appimage: '1.0.3',
    },
    extraMetadata: {
      version: options.version,
    },
    directories: {
      output: 'dist',
      buildResources: 'build',
    },
    electronFuses: {
      runAsNode: false,
      enableCookieEncryption: false,
      enableNodeOptionsEnvironmentVariable: false,
      enableNodeCliInspectArguments: options.testFuses,
      enableEmbeddedAsarIntegrityValidation: true,
      onlyLoadAppFromAsar: true,
      grantFileProtocolExtraPrivileges: false,
      resetAdHocDarwinSignature: !options.hasMacSigning,
    },
    files: ['out/**/*', 'package.json'],
    extraResources: [
      {
        from: 'stage',
        to: '.',
        filter: [options.binaryName],
      },
    ],
    mac: {
      category: 'public.app-category.developer-tools',
      darkModeSupport: true,
      hardenedRuntime: options.hasMacSigning,
      icon: 'build/icon.icns',
      identity: options.hasMacSigning ? undefined : '-',
      entitlements: options.hasMacSigning
        ? 'build/entitlements.mac.plist'
        : undefined,
      entitlementsInherit: options.hasMacSigning
        ? 'build/entitlements.mac.inherit.plist'
        : undefined,
      notarize:
        options.hasMacSigning && options.notarizeMac ? undefined : false,
      artifactName: 'OTel-Desktop-Viewer-${version}-mac-${arch}.${ext}',
      target: [{ target: 'dmg', arch: ['arm64'] }],
    },
    win: {
      icon: 'build/icon.ico',
      artifactName:
        'OTel-Desktop-Viewer-Setup-${version}-windows-${arch}.${ext}',
      target: [{ target: 'nsis', arch: ['x64'] }],
      verifyUpdateCodeSignature: false,
    },
    nsis: {
      oneClick: false,
      allowToChangeInstallationDirectory: true,
    },
    linux: {
      executableName: 'otel-desktop-viewer-app',
      category: 'Development',
      synopsis:
        'Friendly OpenTelemetry desktop app for traces, metrics, logs, and evals',
      icon: 'build/icons',
      artifactName: 'OTel-Desktop-Viewer-${version}-${arch}.${ext}',
      target: [{ target: 'AppImage', arch: [linuxArch] }],
    },
  }
}

function stageCollectorBinary(version: string): void {
  rmSync(stageDir, { recursive: true, force: true })
  mkdirSync(stageDir, { recursive: true })

  const prebuilt = process.env['OTEL_DESKTOP_PREBUILT_BINARY']?.trim()
  if (prebuilt) {
    const resolvedPrebuilt = path.resolve(repoRoot, prebuilt)
    if (!existsSync(resolvedPrebuilt)) {
      throw new Error(
        `OTEL_DESKTOP_PREBUILT_BINARY does not exist: ${resolvedPrebuilt}`
      )
    }
    copyFileSync(resolvedPrebuilt, stagedBinary)
  } else {
    execFileSync(
      'go',
      [
        'build',
        '-trimpath',
        '-ldflags',
        `-s -w -X main.version=${version}`,
        '-o',
        stagedBinary,
        '.',
      ],
      {
        cwd: repoRoot,
        env: { ...process.env, CGO_ENABLED: '1' },
        stdio: 'inherit',
      }
    )
  }

  if (process.platform !== 'win32') {
    chmodSync(stagedBinary, 0o755)
  }
}

function compileTypeScript(): void {
  const tscBin = path.join(
    desktopDir,
    'node_modules',
    'typescript',
    'bin',
    'tsc'
  )
  rmSync(outDir, { recursive: true, force: true })

  execFileSync(
    process.execPath,
    [tscBin, '-p', path.join(desktopDir, 'tsconfig.json')],
    {
      cwd: desktopDir,
      stdio: 'inherit',
    }
  )

  copyFileSync(
    path.join(desktopDir, 'build', 'icons', '512x512.png'),
    path.join(outDir, 'icon.png')
  )
  copyFileSync(
    path.join(desktopDir, 'build', 'icons', '16x16.png'),
    path.join(outDir, 'tray-icon.png')
  )
  copyFileSync(
    path.join(desktopDir, 'build', 'icons', '32x32.png'),
    path.join(outDir, 'tray-icon@2x.png')
  )
  copyFileSync(
    path.join(desktopDir, 'build', 'icons', '48x48.png'),
    path.join(outDir, 'tray-icon@3x.png')
  )
  copyFileSync(
    path.join(desktopDir, 'src', 'recovery.html'),
    path.join(outDir, 'recovery.html')
  )
}

function writeBuilderConfig(version: string, testFuses: boolean): void {
  const hasMacSigning = Boolean(process.env['CSC_LINK']?.trim())
  const notarizeMac = process.env['OTEL_DESKTOP_NOTARIZE'] !== '0'
  const config = buildElectronBuilderConfig({
    version,
    binaryName,
    arch: process.arch,
    hasMacSigning,
    notarizeMac,
    testFuses,
  })

  writeFileSync(
    path.join(desktopDir, 'electron-builder.json'),
    JSON.stringify(config, null, 2) + '\n'
  )
}

function main(): void {
  const version = resolveVersion({
    OTEL_DESKTOP_VERSION: process.env['OTEL_DESKTOP_VERSION'],
    GITHUB_REF_NAME: process.env['GITHUB_REF_NAME'],
  })
  const skipBinary = process.argv.includes('--skip-go')
  const testFuses = process.argv.includes('--test-fuses')
  compileTypeScript()
  if (!skipBinary) {
    stageCollectorBinary(version)
  }
  writeBuilderConfig(version, testFuses)
}

if (import.meta.main) {
  main()
}
