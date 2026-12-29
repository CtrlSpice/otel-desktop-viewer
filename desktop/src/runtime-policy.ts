import { execFileSync } from 'node:child_process'
import { existsSync } from 'node:fs'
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
  collectorState: CollectorLifecycleState
}

export type ImportConfigPayload = {
  otlpHttpPort: number
}

export type ViewerVerifyOptions = {
  timeoutMs?: number
  fetchFn?: typeof fetch
}

export type StartupWindowPolicyOptions = {
  openBrowser: boolean | undefined
  hasTray: boolean
  platform: NodeJS.Platform
}

export type WindowAllClosedPolicyOptions = {
  hasTray: boolean
  platform: NodeJS.Platform
}

export type CollectorStatus =
  'idle' | 'starting' | 'running' | 'restarting' | 'failed' | 'quitting'

export type CollectorLifecycleState =
  | { status: 'idle' }
  | { status: 'starting' }
  | { status: 'running'; origin: string }
  | {
      status: 'restarting'
      previousOrigin: string | null
      nextOrigin: string | null
    }
  | { status: 'failed' }
  | { status: 'quitting' }

export type FocusSurfaceAction =
  | 'none'
  | 'focus-or-open-recovery'
  | 'open-or-focus-main'
  | 'focus-existing-main'
  | 'defer-open-until-ready'

export type FocusSurfacePolicyOptions = {
  status: CollectorStatus
  isQuitting: boolean
  hasMainWindow: boolean
}

export type TrayMenuCapabilitiesOptions = {
  status: CollectorStatus
  viewerBrowserUrl: string | null
}

export type TrayMenuCapabilities = {
  canOpenWindow: boolean
  canOpenInBrowser: boolean
  canOpenSettings: boolean
  canRestart: boolean
  canQuit: boolean
}

export type LinuxStatusNotifierTool = 'dbus-send' | 'gdbus'

export type LinuxDbusReplyKind = 'boolean' | 'variant-boolean'

export type LinuxTrayProbeExecOptions = {
  encoding: 'utf8'
  timeout: number
  env: NodeJS.ProcessEnv
  stdio: ['ignore', 'pipe', 'ignore']
}

export type LinuxTrayProbeCommandRunner = (
  file: LinuxStatusNotifierTool,
  args: ReadonlyArray<string>,
  options: LinuxTrayProbeExecOptions
) => string

export type TrayHostAvailabilityOptions = {
  platform: NodeJS.Platform
  env: NodeJS.ProcessEnv
  runCommand?: LinuxTrayProbeCommandRunner
  fileExists?: (filePath: string) => boolean
  timeoutMs?: number
  now?: () => number
}

const MAX_EXTERNAL_URL_LENGTH = 2048
const PORT_MIN = 1
const PORT_MAX = 65535
const DEFAULT_VIEWER_VERIFY_TIMEOUT_MS = 5_000
const DEFAULT_LINUX_TRAY_PROBE_TIMEOUT_MS = 500
const STRIPPED_LINUX_PROBE_ENV_KEYS = new Set([
  'APPIMAGE',
  'APPDIR',
  'LD_LIBRARY_PATH',
  'LD_PRELOAD',
  'GIO_MODULE_DIR',
])
const DBUS_SEND_WATCHER_OWNER_ARGS: ReadonlyArray<string> = [
  '--session',
  '--dest=org.freedesktop.DBus',
  '--type=method_call',
  '--print-reply=literal',
  '/org/freedesktop/DBus',
  'org.freedesktop.DBus.NameHasOwner',
  'string:org.kde.StatusNotifierWatcher',
]
const DBUS_SEND_HOST_REGISTERED_ARGS: ReadonlyArray<string> = [
  '--session',
  '--dest=org.kde.StatusNotifierWatcher',
  '--type=method_call',
  '--print-reply=literal',
  '/StatusNotifierWatcher',
  'org.freedesktop.DBus.Properties.Get',
  'string:org.kde.StatusNotifierWatcher',
  'string:IsStatusNotifierHostRegistered',
]
const GDBUS_WATCHER_OWNER_ARGS: ReadonlyArray<string> = [
  'call',
  '--session',
  '--dest',
  'org.freedesktop.DBus',
  '--object-path',
  '/org/freedesktop/DBus',
  '--method',
  'org.freedesktop.DBus.NameHasOwner',
  'org.kde.StatusNotifierWatcher',
]
const GDBUS_HOST_REGISTERED_ARGS: ReadonlyArray<string> = [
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
]
const INVALID_IMPORT_CONFIG_ERROR =
  'The bundled viewer returned an invalid import-config payload.'

export function isValidImportConfigPayload(
  value: unknown
): value is ImportConfigPayload {
  return (
    typeof value === 'object' &&
    value !== null &&
    !Array.isArray(value) &&
    'otlpHttpPort' in value &&
    typeof value.otlpHttpPort === 'number' &&
    Number.isInteger(value.otlpHttpPort) &&
    value.otlpHttpPort >= PORT_MIN &&
    value.otlpHttpPort <= PORT_MAX
  )
}

function isTimeoutError(cause: unknown): boolean {
  return (
    (cause instanceof DOMException || cause instanceof Error) &&
    cause.name === 'TimeoutError'
  )
}

export async function verifyViewerOriginRequest(
  origin: string,
  signal: AbortSignal,
  options: ViewerVerifyOptions = {}
): Promise<void> {
  const timeoutMs = options.timeoutMs ?? DEFAULT_VIEWER_VERIFY_TIMEOUT_MS
  const fetchFn = options.fetchFn ?? fetch
  const combined = AbortSignal.any([signal, AbortSignal.timeout(timeoutMs)])

  let res: Response
  try {
    res = await fetchFn(`${origin}/api/import-config`, {
      signal: combined,
      redirect: 'error',
    })
  } catch (err) {
    if (!signal.aborted && (combined.aborted || isTimeoutError(err))) {
      throw new Error('Timed out verifying the bundled viewer endpoint.')
    }
    throw err
  }

  if (!res.ok) {
    await res.body?.cancel().catch(() => {})
    throw new Error(`Viewer verification endpoint returned HTTP ${res.status}.`)
  }

  let payload: unknown
  try {
    payload = await res.json()
  } catch (err) {
    if (!signal.aborted && (combined.aborted || isTimeoutError(err))) {
      throw new Error('Timed out verifying the bundled viewer endpoint.')
    }
    if (signal.aborted) {
      throw err
    }
    throw new Error(INVALID_IMPORT_CONFIG_ERROR)
  }

  if (!isValidImportConfigPayload(payload)) {
    throw new Error(INVALID_IMPORT_CONFIG_ERROR)
  }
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

export function normalizeLocalViewerUrl(
  rawUrl: string | null | undefined,
  trustedOrigin: string | null
): string | null {
  if (!rawUrl || !trustedOrigin) {
    return null
  }
  try {
    const parsed = new URL(rawUrl)
    if (parsed.protocol !== 'http:') {
      return null
    }
    if (
      parsed.username !== '' ||
      parsed.password !== '' ||
      parsed.pathname !== '/' ||
      parsed.search !== '' ||
      parsed.hash !== ''
    ) {
      return null
    }
    if (parsed.origin !== trustedOrigin) {
      return null
    }
    return parsed.toString()
  } catch {
    return null
  }
}

export function shouldOpenWindowOnStartup(
  options: StartupWindowPolicyOptions
): boolean {
  if (options.openBrowser !== false) {
    return true
  }
  return !options.hasTray && options.platform !== 'darwin'
}

export function shouldQuitOnAllWindowsClosed(
  options: WindowAllClosedPolicyOptions
): boolean {
  if (options.platform === 'darwin') {
    return false
  }
  return !options.hasTray
}

export function resolveTrayMenuCapabilities(
  options: TrayMenuCapabilitiesOptions
): TrayMenuCapabilities {
  const running = options.status === 'running'
  const failed = options.status === 'failed'
  const quitting = options.status === 'quitting'
  return {
    canOpenWindow: running || failed,
    canOpenInBrowser: running && options.viewerBrowserUrl !== null,
    canOpenSettings: running,
    canRestart: running || failed,
    canQuit: !quitting,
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

export function resolveTrustedNavigationOrigin(
  state: CollectorLifecycleState
): string | null {
  switch (state.status) {
    case 'running':
      return state.origin
    case 'restarting':
      return state.nextOrigin
    default:
      return null
  }
}

export function resolveAuthorizedRestartOrigins(
  state: CollectorLifecycleState
): ReadonlyArray<string> {
  if (state.status === 'running') {
    return [state.origin]
  }
  if (state.status === 'restarting') {
    const origins: string[] = []
    if (state.previousOrigin !== null) {
      origins.push(state.previousOrigin)
    }
    if (
      state.nextOrigin !== null &&
      state.nextOrigin !== state.previousOrigin
    ) {
      origins.push(state.nextOrigin)
    }
    return origins
  }
  return []
}

export function resolveFocusSurfaceAction(
  options: FocusSurfacePolicyOptions
): FocusSurfaceAction {
  if (options.isQuitting || options.status === 'quitting') {
    return 'none'
  }
  switch (options.status) {
    case 'failed':
      return 'focus-or-open-recovery'
    case 'running':
      return 'open-or-focus-main'
    case 'restarting':
      return options.hasMainWindow
        ? 'focus-existing-main'
        : 'defer-open-until-ready'
    case 'idle':
    case 'starting':
      return 'defer-open-until-ready'
  }
}

export function isAuthorizedRestartSender(
  options: RestartSenderOptions
): boolean {
  if (
    !options.hasWindow ||
    !options.sameWebContents ||
    !options.sameMainFrame
  ) {
    return false
  }
  const authorizedOrigins = resolveAuthorizedRestartOrigins(
    options.collectorState
  )
  return authorizedOrigins.some(origin => sameOrigin(options.frameUrl, origin))
}

export function buildCleanLinuxProbeEnv(
  env: NodeJS.ProcessEnv
): NodeJS.ProcessEnv {
  const cleanEnv: NodeJS.ProcessEnv = {}
  for (const [key, value] of Object.entries(env)) {
    if (value === undefined || STRIPPED_LINUX_PROBE_ENV_KEYS.has(key)) {
      continue
    }
    cleanEnv[key] = value
  }
  return cleanEnv
}

export function parseLinuxDbusBooleanReply(
  tool: LinuxStatusNotifierTool,
  kind: LinuxDbusReplyKind,
  stdout: string
): boolean {
  if (tool === 'dbus-send') {
    return kind === 'boolean'
      ? /^\s*boolean\s+true\s*$/.test(stdout)
      : /^\s*(?:variant\s+)?boolean\s+true\s*$/.test(stdout)
  }
  return kind === 'boolean'
    ? /^\s*\(\s*true\s*,?\s*\)\s*$/.test(stdout)
    : /^\s*\(\s*<\s*true\s*>\s*,?\s*\)\s*$/.test(stdout)
}

const defaultLinuxTrayProbeRunner: LinuxTrayProbeCommandRunner = (
  file,
  args,
  options
) => execFileSync(file, args, options)

function isCommandNotFoundError(cause: unknown): boolean {
  return cause instanceof Error && 'code' in cause && cause.code === 'ENOENT'
}

export function hasLinuxStatusNotifierHost(
  options: Omit<TrayHostAvailabilityOptions, 'platform'>
): boolean {
  const override = options.env['OTEL_DESKTOP_LINUX_TRAY_HOST']?.trim()
  if (override === '1') {
    return true
  }
  if (override === '0') {
    return false
  }
  if (options.env['OTEL_DESKTOP_HEADLESS'] === '1') {
    return true
  }

  const fileExists = options.fileExists ?? existsSync
  const hasDbusAddress = Boolean(
    options.env['DBUS_SESSION_BUS_ADDRESS']?.trim()
  )
  const xdgRuntimeDir = options.env['XDG_RUNTIME_DIR']?.trim()
  const hasRuntimeBusSocket =
    xdgRuntimeDir !== undefined &&
    xdgRuntimeDir !== '' &&
    path.posix.isAbsolute(xdgRuntimeDir) &&
    fileExists(path.posix.join(xdgRuntimeDir, 'bus'))
  if (!hasDbusAddress && !hasRuntimeBusSocket) {
    return false
  }

  const runCommand = options.runCommand ?? defaultLinuxTrayProbeRunner
  const now = options.now ?? Date.now
  const deadline =
    now() + (options.timeoutMs ?? DEFAULT_LINUX_TRAY_PROBE_TIMEOUT_MS)
  const cleanEnv = buildCleanLinuxProbeEnv(options.env)

  const invokeProbe = (
    tool: LinuxStatusNotifierTool,
    args: ReadonlyArray<string>
  ): string | null => {
    const remaining = Math.floor(deadline - now())
    if (remaining < 1) {
      return null
    }
    return runCommand(tool, args, {
      encoding: 'utf8',
      timeout: remaining,
      env: cleanEnv,
      stdio: ['ignore', 'pipe', 'ignore'],
    })
  }

  let selectedTool: LinuxStatusNotifierTool | null = null
  let ownerStdout: string | null = null
  try {
    ownerStdout = invokeProbe('dbus-send', DBUS_SEND_WATCHER_OWNER_ARGS)
    if (ownerStdout === null) {
      return false
    }
    selectedTool = 'dbus-send'
  } catch (err) {
    if (!isCommandNotFoundError(err)) {
      return false
    }
  }

  if (selectedTool === null) {
    try {
      ownerStdout = invokeProbe('gdbus', GDBUS_WATCHER_OWNER_ARGS)
      if (ownerStdout === null) {
        return false
      }
      selectedTool = 'gdbus'
    } catch {
      return false
    }
  }

  if (
    ownerStdout === null ||
    !parseLinuxDbusBooleanReply(selectedTool, 'boolean', ownerStdout)
  ) {
    return false
  }

  const hostArgs =
    selectedTool === 'dbus-send'
      ? DBUS_SEND_HOST_REGISTERED_ARGS
      : GDBUS_HOST_REGISTERED_ARGS
  try {
    const hostStdout = invokeProbe(selectedTool, hostArgs)
    if (hostStdout === null) {
      return false
    }
    return parseLinuxDbusBooleanReply(
      selectedTool,
      'variant-boolean',
      hostStdout
    )
  } catch {
    return false
  }
}

export function isTrayHostAvailable(
  options: TrayHostAvailabilityOptions
): boolean {
  if (options.platform !== 'linux') {
    return true
  }
  return hasLinuxStatusNotifierHost(options)
}
