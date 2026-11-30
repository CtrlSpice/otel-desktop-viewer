import path from 'node:path'

export type DesktopMenuAction = 'open-settings' | 'import-otlp'

export type BinaryPathOptions = {
  isPackaged: boolean
  platform: NodeJS.Platform
  resourcesPath: string
  devModuleDir: string
  envOverride: string | undefined
}

export type SettingsPathEnv = {
  LOCALAPPDATA?: string
  XDG_DATA_HOME?: string
}

export type CollectorExitErrorOptions = {
  busyPort: number | null
  recentLines: ReadonlyArray<string>
  code: number | null
  signal: NodeJS.Signals | null
  duringStartup: boolean
}

export type RestartSenderOptions = {
  hasWindow: boolean
  sameWebContents: boolean
  sameMainFrame: boolean
  frameUrl: string
  trustedOrigin: string | null
}

type FeaturesJsonPayload = {
  evals: {
    enabled: boolean
  }
}

type BuildFeaturesJsonPayload = {
  evals: boolean
}

const MAX_EXTERNAL_URL_LENGTH = 2048

function isPlainObject(value: unknown): value is object {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isPublicFeaturesPayload(value: unknown): value is FeaturesJsonPayload {
  if (!isPlainObject(value) || !('evals' in value)) {
    return false
  }
  const evalsValue = value.evals
  if (!isPlainObject(evalsValue) || !('enabled' in evalsValue)) {
    return false
  }
  return evalsValue.enabled === false
}

function isPublicBuildFeaturesPayload(
  value: unknown
): value is BuildFeaturesJsonPayload {
  if (!isPlainObject(value) || !('evals' in value)) {
    return false
  }
  return value.evals === false
}

export function sameOrigin(
  rawUrl: string,
  expectedOrigin: string | null
): boolean {
  if (!expectedOrigin) {
    return false
  }
  try {
    return new URL(rawUrl).origin === expectedOrigin
  } catch {
    return false
  }
}

export function normalizeExternalHttpsUrl(
  rawUrl: string,
  allowedOrigin: string | null
): string | null {
  if (rawUrl.length > MAX_EXTERNAL_URL_LENGTH) {
    return null
  }
  try {
    const parsed = new URL(rawUrl)
    if (parsed.protocol !== 'https:') {
      return null
    }
    if (parsed.username !== '' || parsed.password !== '') {
      return null
    }
    if (parsed.origin === allowedOrigin) {
      return null
    }
    return parsed.toString()
  } catch {
    return null
  }
}

export function resolveRestartTargetUrl(
  currentRawUrl: string,
  previousOrigin: string | null,
  nextReadyUrl: string,
  nextOrigin: string
): string {
  if (!sameOrigin(currentRawUrl, previousOrigin)) {
    return nextReadyUrl
  }
  try {
    const currentUrl = new URL(currentRawUrl)
    if (currentUrl.protocol !== 'http:' && currentUrl.protocol !== 'https:') {
      return nextReadyUrl
    }
    const target = new URL(nextOrigin)
    target.pathname = '/' + currentUrl.pathname.replace(/^\/+/, '')
    target.search = currentUrl.search
    target.hash = currentUrl.hash
    return target.origin === nextOrigin ? target.toString() : nextReadyUrl
  } catch {
    return nextReadyUrl
  }
}

export function resolveBinaryPath(options: BinaryPathOptions): string {
  const pathApi = options.platform === 'win32' ? path.win32 : path.posix
  const binaryName =
    options.platform === 'win32'
      ? 'otel-desktop-viewer.exe'
      : 'otel-desktop-viewer'
  if (options.isPackaged) {
    return pathApi.join(options.resourcesPath, binaryName)
  }
  const override = options.envOverride?.trim()
  if (override) {
    return pathApi.resolve(override)
  }
  return pathApi.resolve(options.devModuleDir, '..', '..', binaryName)
}

export function resolveSettingsFilePath(
  platform: NodeJS.Platform,
  env: SettingsPathEnv,
  homeDir: string
): string {
  const pathApi = platform === 'win32' ? path.win32 : path.posix
  if (platform === 'darwin') {
    return pathApi.join(
      homeDir,
      'Library',
      'Application Support',
      'com.ctrlspice.otel-desktop-viewer',
      'settings',
      'settings.json'
    )
  }
  if (platform === 'win32') {
    const localAppData =
      env.LOCALAPPDATA?.trim() || pathApi.join(homeDir, 'AppData', 'Local')
    return pathApi.join(
      localAppData,
      'OTel Desktop Viewer',
      'settings',
      'settings.json'
    )
  }
  const xdgDataHome = env.XDG_DATA_HOME?.trim()
  const baseDir =
    xdgDataHome && pathApi.isAbsolute(xdgDataHome)
      ? xdgDataHome
      : pathApi.join(homeDir, '.local', 'share')
  return pathApi.join(
    baseDir,
    'otel-desktop-viewer',
    'settings',
    'settings.json'
  )
}

export function isPublicFeaturesJson(rawJson: string): boolean {
  try {
    const parsed: unknown = JSON.parse(rawJson)
    return isPublicFeaturesPayload(parsed)
  } catch {
    return false
  }
}

export function isPublicBuildFeaturesJson(rawJson: string): boolean {
  try {
    const parsed: unknown = JSON.parse(rawJson)
    return isPublicBuildFeaturesPayload(parsed)
  } catch {
    return false
  }
}

export function formatCollectorExitError(
  options: CollectorExitErrorOptions
): string {
  if (options.busyPort !== null) {
    return `Port ${options.busyPort} is already in use.`
  }
  if (!options.duringStartup) {
    return 'The bundled viewer stopped unexpectedly.'
  }
  return (
    options.recentLines.at(-1)?.trim() ||
    `The bundled viewer exited before becoming ready (code ${options.code ?? 'null'}, signal ${options.signal ?? 'null'}).`
  )
}

export function isAuthorizedRestartSender(
  options: RestartSenderOptions
): boolean {
  return (
    options.hasWindow &&
    options.sameWebContents &&
    options.sameMainFrame &&
    sameOrigin(options.frameUrl, options.trustedOrigin)
  )
}
