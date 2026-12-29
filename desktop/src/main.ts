import {
  app,
  BrowserWindow,
  dialog,
  ipcMain,
  Menu,
  nativeImage,
  protocol,
  session,
  shell,
  Tray,
  type Event as ElectronEvent,
  type IpcMainInvokeEvent,
  type MenuItemConstructorOptions,
  type NativeImage,
  type WebContents,
} from 'electron'
import { spawn, type ChildProcess } from 'node:child_process'
import { once } from 'node:events'
import { readFileSync } from 'node:fs'
import { mkdir, readFile, rename, rm, writeFile } from 'node:fs/promises'
import os from 'node:os'
import path from 'node:path'
import { createInterface } from 'node:readline'
import { buildCollectorArgs } from './cli-args.js'
import {
  parsePortInUseLine,
  parseViewerReadyLine,
  type ViewerReadyInfo,
} from './ready-line.js'
import {
  hasPortCliFlag,
  isAuthorizedRecoverySender,
  parseSavedStartupPorts,
  parseStartupPortsPayload,
  saveStartupPortsSnapshot,
  type RecoveryState,
  type StartupPorts,
  type StartupPortsInput,
} from './recovery-settings.js'
import {
  type CollectorStatus,
  type DesktopMenuAction,
  formatCollectorExitError,
  isAuthorizedRestartSender,
  isTrayHostAvailable,
  normalizeExternalHttpsUrl,
  normalizeLocalViewerUrl,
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
} from './runtime-policy.js'

const APP_NAME = 'OTel Desktop Viewer'
const RECOVERY_SCHEME = 'otel-recovery'
const RECOVERY_ORIGIN = `${RECOVERY_SCHEME}://app`
const RECOVERY_URL = `${RECOVERY_ORIGIN}/recovery.html`
const STARTUP_TIMEOUT_MS = 30_000
const SHUTDOWN_TIMEOUT_MS = 15_000
const VIEWER_VERIFY_TIMEOUT_MS = 5_000
const HEADLESS_MODE = process.env['OTEL_DESKTOP_HEADLESS'] === '1'
const TRAY_DISABLED = process.env['OTEL_DESKTOP_DISABLE_TRAY'] === '1'

type HeadlessTrayInspector = {
  getTray: () => Tray | null
  getTrayIcon: () => NativeImage | null
  getContextMenu: () => Menu | null
  hasActiveTray: () => boolean
  getCollectorStatus: () => CollectorStatus
  getCollectorGeneration: () => number | null
  getCollectorPid: () => number | null
}

declare global {
  var __otelDesktopHeadlessTray: HeadlessTrayInspector | undefined
}

protocol.registerSchemesAsPrivileged([
  {
    scheme: RECOVERY_SCHEME,
    privileges: {
      standard: true,
      secure: true,
    },
  },
])

type RunningCollector = {
  generation: number
  child: ChildProcess
  ready: ViewerReadyInfo
  stopping: boolean
  closed: boolean
}

type CollectorState =
  | { status: 'idle' }
  | {
      status: 'starting'
      controller: AbortController
      promise: Promise<void>
    }
  | { status: 'running'; origin: string; collector: RunningCollector }
  | { status: 'failed'; error: string }
  | {
      status: 'restarting'
      previousOrigin: string | null
      nextOrigin: string | null
      controller: AbortController
      promise: Promise<void>
    }
  | { status: 'quitting'; promise: Promise<void> }

type StartupPhase = 'waiting' | 'verifying' | 'settled'

const ERR_ABORTED_CODE = -3

type TrackedWindowLoad = {
  id: number
  win: BrowserWindow
  origin: string
  settled: Promise<void>
}

const liveCollectors = new Set<RunningCollector>()

let collectorState: CollectorState = { status: 'idle' }
let mainWindow: BrowserWindow | null = null
let mainWindowLoadSeq = 0
let activeMainWindowLoad: TrackedWindowLoad | null = null
let recoveryWindow: BrowserWindow | null = null
let tray: Tray | null = null
let trayIcon: NativeImage | null = null
let trayContextMenu: Menu | null = null
let openWindowWhenReady = false
let resolvedBinaryPath = ''
let resolvedCollectorArgs: string[] = []
let resolvedSettingsFilePath = ''
let fatalQuitTriggered = false
let quitCleanupDone = false
let collectorSeq = 0
let tempFileSeq = 0

function resolvePreloadPath(): string {
  return path.join(import.meta.dirname, 'preload.cjs')
}

function resolveRecoveryPreloadPath(): string {
  return path.join(import.meta.dirname, 'recovery-preload.cjs')
}

function resolveRecoveryHtmlPath(): string {
  return path.join(import.meta.dirname, 'recovery.html')
}

function resolveLinuxWindowIcon(): string | undefined {
  if (process.platform !== 'linux') {
    return undefined
  }
  return path.join(import.meta.dirname, 'icon.png')
}

function hasTrayHost(): boolean {
  return isTrayHostAvailable({
    platform: process.platform,
    env: process.env,
  })
}

function hasActiveTray(): boolean {
  if (tray === null || tray.isDestroyed()) {
    return false
  }
  return hasTrayHost()
}

function getCollectorState(): CollectorState {
  return collectorState
}

function setCollectorState(next: CollectorState): void {
  collectorState = next
  refreshTrayMenu()
}

function loadTrayIcon(): NativeImage | null {
  try {
    if (process.platform === 'linux') {
      const icon = nativeImage.createFromBuffer(
        readFileSync(path.join(import.meta.dirname, 'tray-icon@2x.png'))
      )
      return icon.isEmpty() ? null : icon
    }

    const icon = nativeImage.createEmpty()
    icon.addRepresentation({
      scaleFactor: 1.0,
      buffer: readFileSync(path.join(import.meta.dirname, 'tray-icon.png')),
    })
    icon.addRepresentation({
      scaleFactor: 2.0,
      buffer: readFileSync(path.join(import.meta.dirname, 'tray-icon@2x.png')),
    })
    icon.addRepresentation({
      scaleFactor: 3.0,
      buffer: readFileSync(path.join(import.meta.dirname, 'tray-icon@3x.png')),
    })
    if (icon.isEmpty()) {
      return null
    }
    return icon
  } catch (err) {
    console.warn(`[${APP_NAME}] Failed to load tray icon:`, err)
    return null
  }
}

function openExternalUrl(url: string): void {
  void shell.openExternal(url).catch(err => {
    const label = err instanceof Error ? err.name : 'unknown error'
    console.warn(`[${APP_NAME}] Failed to open external URL (${label}).`)
  })
}

function activeViewerBrowserUrl(): string | null {
  if (collectorState.status !== 'running') {
    return null
  }
  return normalizeLocalViewerUrl(
    collectorState.collector.ready.url,
    collectorState.origin
  )
}

function openViewerInBrowser(): void {
  if (isQuitting()) {
    return
  }
  const url = activeViewerBrowserUrl()
  if (url) {
    openExternalUrl(url)
  }
}

function buildTrayMenuTemplate(): MenuItemConstructorOptions[] {
  const capabilities = resolveTrayMenuCapabilities({
    status: collectorState.status,
    viewerBrowserUrl: activeViewerBrowserUrl(),
  })

  return [
    {
      id: 'tray-open-window',
      label: 'Open OTel Desktop Viewer',
      enabled: capabilities.canOpenWindow,
      click: () => {
        focusActiveSurface()
      },
    },
    {
      id: 'tray-open-browser',
      label: 'Open in Browser',
      enabled: capabilities.canOpenInBrowser,
      click: () => {
        openViewerInBrowser()
      },
    },
    { type: 'separator' },
    {
      id: 'tray-open-settings',
      label: 'Settings…',
      enabled: capabilities.canOpenSettings,
      click: () => {
        void sendMenuAction('open-settings')
      },
    },
    {
      id: 'tray-restart-viewer',
      label: 'Restart Viewer',
      enabled: capabilities.canRestart,
      click: () => {
        triggerRestartViewer()
      },
    },
    { type: 'separator' },
    {
      id: 'tray-quit',
      label: 'Quit',
      enabled: capabilities.canQuit,
      click: () => {
        app.quit()
      },
    },
  ]
}

function refreshTrayMenu(): void {
  if (!tray || tray.isDestroyed()) {
    trayContextMenu = null
    return
  }
  const menu = Menu.buildFromTemplate(buildTrayMenuTemplate())
  trayContextMenu = menu
  tray.setContextMenu(menu)
}

function setupTray(): void {
  if (
    TRAY_DISABLED ||
    (tray !== null && !tray.isDestroyed()) ||
    !hasTrayHost()
  ) {
    return
  }
  const icon = loadTrayIcon()
  if (!icon) {
    return
  }
  let nextTray: Tray
  try {
    nextTray = new Tray(icon)
  } catch (err) {
    console.warn(`[${APP_NAME}] Could not create tray icon:`, err)
    tray = null
    trayIcon = null
    trayContextMenu = null
    return
  }
  nextTray.setToolTip(APP_NAME)
  if (process.platform !== 'darwin') {
    nextTray.on('click', () => {
      focusActiveSurface()
    })
  }
  tray = nextTray
  trayIcon = icon
  refreshTrayMenu()
}

function destroyTray(): void {
  trayContextMenu = null
  trayIcon = null
  if (tray && !tray.isDestroyed()) {
    tray.destroy()
  }
  tray = null
}

function activeRunningCollector(): RunningCollector | null {
  return collectorState.status === 'running' ? collectorState.collector : null
}

function activeRunningOrigin(): string | null {
  return collectorState.status === 'running' ? collectorState.origin : null
}

function trustedNavigationOrigin(): string | null {
  return resolveTrustedNavigationOrigin(collectorState)
}

function getLiveWindowWebContents(
  win: BrowserWindow | null
): WebContents | null {
  if (!win || win.isDestroyed() || win.webContents.isDestroyed()) {
    return null
  }
  return win.webContents
}

function clearMainWindowState(win: BrowserWindow): void {
  if (mainWindow === win) {
    mainWindow = null
  }
  if (activeMainWindowLoad?.win === win) {
    activeMainWindowLoad = null
  }
}

function isIgnorableLoadFailure(
  win: BrowserWindow,
  err: Error | null
): boolean {
  return (
    getLiveWindowWebContents(win) === null ||
    isQuitting() ||
    (err !== null && isAbortLoadError(err))
  )
}

function isQuitting(): boolean {
  return (
    fatalQuitTriggered ||
    collectorState.status === 'quitting' ||
    quitCleanupDone
  )
}

function isAbortLoadError(err: Error): boolean {
  return 'code' in err && err.code === 'ERR_ABORTED'
}

async function readSettingsSnapshot(
  filePath: string
): Promise<Uint8Array | null> {
  try {
    return await readFile(filePath)
  } catch (err) {
    if (err instanceof Error && 'code' in err && err.code === 'ENOENT') {
      return null
    }
    throw err
  }
}

async function writeSettingsSnapshot(
  filePath: string,
  bytes: Uint8Array
): Promise<void> {
  const dir = path.dirname(filePath)
  await mkdir(dir, { recursive: true, mode: 0o700 })
  const tempPath = path.join(
    dir,
    `.settings.json.${process.pid}.${Date.now()}.${++tempFileSeq}.tmp`
  )
  try {
    await writeFile(tempPath, bytes, { mode: 0o600 })
    await rename(tempPath, filePath)
  } catch (err) {
    await rm(tempPath, { force: true }).catch(() => {})
    throw err
  }
}

function reportError(message: string): void {
  if (HEADLESS_MODE) {
    console.error(`[${APP_NAME}] ${message}`)
  } else {
    dialog.showErrorBox(APP_NAME, message)
  }
}

function failAndQuit(message: string): void {
  if (isQuitting()) {
    return
  }
  fatalQuitTriggered = true
  reportError(message)
  app.quit()
}

async function verifyViewerOrigin(
  origin: string,
  signal: AbortSignal
): Promise<void> {
  await verifyViewerOriginRequest(origin, signal, {
    timeoutMs: VIEWER_VERIFY_TIMEOUT_MS,
  })
}

function configureDefaultSession(): void {
  const defaultSession = session.defaultSession
  defaultSession.setPermissionRequestHandler((_wc, _permission, callback) => {
    callback(false)
  })
  defaultSession.setPermissionCheckHandler(() => false)
  void defaultSession.setProxy({ mode: 'direct' }).catch(() => {})
  defaultSession.protocol.handle(RECOVERY_SCHEME, async request => {
    const url = new URL(request.url)
    if (url.hostname !== 'app') {
      return new Response('Not Found', { status: 404 })
    }
    if (url.pathname === '/recovery.html') {
      const html = await readFile(resolveRecoveryHtmlPath())
      return new Response(html, {
        headers: { 'content-type': 'text/html; charset=utf-8' },
      })
    }
    if (url.pathname === '/recovery-renderer.js') {
      const js = await readFile(
        path.join(import.meta.dirname, 'recovery-renderer.js')
      )
      return new Response(js, {
        headers: { 'content-type': 'application/javascript; charset=utf-8' },
      })
    }
    return new Response('Not Found', { status: 404 })
  })
}

function openExternalIfHttps(url: string): void {
  const normalized = normalizeExternalHttpsUrl(url, trustedNavigationOrigin())
  if (normalized) {
    openExternalUrl(normalized)
  }
}

function focusAppAndWindow(win: BrowserWindow): void {
  if (HEADLESS_MODE || win.isDestroyed()) {
    return
  }
  if (process.platform === 'darwin') {
    app.show()
    app.focus({ steal: true })
  }
  if (win.isMinimized()) {
    win.restore()
  }
  win.show()
  win.focus()
}

function startMainWindowLoad(
  win: BrowserWindow,
  targetUrl: string,
  targetOrigin: string,
  shouldFailOnError: () => boolean
): Promise<void> {
  const loadId = ++mainWindowLoadSeq
  const settled = win
    .loadURL(targetUrl)
    .catch(err => {
      const error = err instanceof Error ? err : null
      if (
        mainWindow === win &&
        activeMainWindowLoad?.id === loadId &&
        !isIgnorableLoadFailure(win, error) &&
        shouldFailOnError()
      ) {
        failAndQuit('Could not open the local viewer window.')
      }
    })
    .finally(() => {
      if (activeMainWindowLoad?.id === loadId) {
        activeMainWindowLoad = null
      }
    })
  activeMainWindowLoad = { id: loadId, win, origin: targetOrigin, settled }
  return settled
}

function loadViewerUrl(
  win: BrowserWindow,
  targetUrl: string,
  targetOrigin: string
): void {
  void startMainWindowLoad(
    win,
    targetUrl,
    targetOrigin,
    () =>
      !isQuitting() &&
      collectorState.status !== 'restarting' &&
      collectorState.status !== 'failed'
  )
}

function openOrFocusWindow(): BrowserWindow | null {
  const collector = activeRunningCollector()
  if (!collector || isQuitting()) {
    return null
  }
  const initialOrigin = collector.ready.origin
  const targetUrl = collector.ready.url

  const existingMain = mainWindow
  const existingWc = getLiveWindowWebContents(existingMain)
  if (existingMain && existingWc) {
    const alreadyLoadingInitialOrigin =
      activeMainWindowLoad?.win === existingMain &&
      activeMainWindowLoad.origin === initialOrigin
    if (
      !sameOrigin(existingWc.mainFrame.url, initialOrigin) &&
      !alreadyLoadingInitialOrigin
    ) {
      loadViewerUrl(existingMain, targetUrl, initialOrigin)
    }
    focusAppAndWindow(existingMain)
    return existingMain
  }

  const win = new BrowserWindow({
    title: APP_NAME,
    width: 1280,
    height: 840,
    show: !HEADLESS_MODE,
    icon: resolveLinuxWindowIcon(),
    webPreferences: {
      preload: resolvePreloadPath(),
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
    },
  })
  mainWindow = win

  win.webContents.setWindowOpenHandler(({ url }) => {
    openExternalIfHttps(url)
    return { action: 'deny' }
  })

  win.webContents.on('will-navigate', (event, url) => {
    if (!sameOrigin(url, trustedNavigationOrigin())) {
      event.preventDefault()
      openExternalIfHttps(url)
    }
  })

  win.webContents.on('will-redirect', (event, url) => {
    if (!sameOrigin(url, trustedNavigationOrigin())) {
      event.preventDefault()
    }
  })

  win.webContents.on('will-frame-navigate', details => {
    if (!sameOrigin(details.url, trustedNavigationOrigin())) {
      details.preventDefault()
    }
  })

  win.on('closed', () => {
    clearMainWindowState(win)
  })

  focusAppAndWindow(win)
  loadViewerUrl(win, targetUrl, initialOrigin)

  return win
}

async function waitForMainFrameLoad(win: BrowserWindow): Promise<void> {
  if (win.isDestroyed()) {
    return
  }
  if (activeMainWindowLoad?.win === win) {
    while (!win.isDestroyed()) {
      const activeLoad = activeMainWindowLoad
      if (activeLoad?.win !== win) {
        return
      }
      await new Promise<void>(resolve => {
        const onClosed = (): void => {
          resolve()
        }
        win.once('closed', onClosed)
        void activeLoad.settled.finally(() => {
          if (!win.isDestroyed()) {
            win.removeListener('closed', onClosed)
          }
          resolve()
        })
      })
    }
    return
  }

  const wc = getLiveWindowWebContents(win)
  if (!wc || !wc.isLoadingMainFrame()) {
    return
  }
  const shouldWaitForActiveLoad = await new Promise<boolean>(resolve => {
    let done = false
    const settle = (retryWithActiveLoad: boolean): void => {
      if (done) {
        return
      }
      done = true
      if (!wc.isDestroyed()) {
        wc.removeListener('did-finish-load', onFinish)
        wc.removeListener('did-stop-loading', onStopLoading)
        wc.removeListener('did-fail-load', onFail)
      }
      if (!win.isDestroyed()) {
        win.removeListener('closed', onClosed)
      }
      resolve(retryWithActiveLoad)
    }
    const onFinish = (): void => {
      settle(activeMainWindowLoad?.win === win)
    }
    const onStopLoading = (): void => {
      settle(activeMainWindowLoad?.win === win)
    }
    const onClosed = (): void => {
      settle(false)
    }
    const onFail = (
      _event: ElectronEvent,
      errorCode: number,
      _errorDescription: string,
      _validatedURL: string,
      isMainFrame: boolean
    ): void => {
      if (!isMainFrame) {
        return
      }
      if (
        errorCode === ERR_ABORTED_CODE &&
        win === mainWindow &&
        activeMainWindowLoad?.win === win
      ) {
        settle(true)
        return
      }
      settle(false)
    }
    wc.once('did-finish-load', onFinish)
    wc.once('did-stop-loading', onStopLoading)
    wc.on('did-fail-load', onFail)
    win.once('closed', onClosed)
  })
  if (shouldWaitForActiveLoad) {
    await waitForMainFrameLoad(win)
  }
}

async function sendMenuAction(action: DesktopMenuAction): Promise<void> {
  if (!activeRunningOrigin()) {
    return
  }
  const win = openOrFocusWindow()
  if (!win) {
    return
  }
  await waitForMainFrameLoad(win)
  const originBeforeActivation = activeRunningOrigin()
  const wcBeforeActivation = getLiveWindowWebContents(win)
  if (
    !originBeforeActivation ||
    !wcBeforeActivation ||
    !sameOrigin(wcBeforeActivation.mainFrame.url, originBeforeActivation)
  ) {
    return
  }
  if (action === 'import-otlp') {
    // Grant transient user activation so `<input type="file">.click()` succeeds outside Playwright.
    try {
      await wcBeforeActivation.mainFrame.executeJavaScript('0', true)
    } catch {
      return
    }
  }
  const originAfterActivation = activeRunningOrigin()
  const wcAfterActivation = getLiveWindowWebContents(win)
  if (
    !originAfterActivation ||
    !wcAfterActivation ||
    !sameOrigin(wcAfterActivation.mainFrame.url, originAfterActivation)
  ) {
    return
  }
  wcAfterActivation.send('otel-desktop:menu-action', action)
}

async function stopCollector(instance: RunningCollector): Promise<void> {
  instance.stopping = true
  const { child } = instance
  if (instance.closed) {
    liveCollectors.delete(instance)
    return
  }
  if (child.pid === undefined) {
    instance.closed = true
    liveCollectors.delete(instance)
    return
  }

  const closePromise = once(child, 'close')
  child.stdin?.end()
  if (
    process.platform !== 'win32' &&
    child.exitCode === null &&
    child.signalCode === null
  ) {
    child.kill('SIGTERM')
  }

  const killTimer = setTimeout(() => {
    if (
      !instance.closed &&
      child.exitCode === null &&
      child.signalCode === null
    ) {
      child.kill('SIGKILL')
    }
  }, SHUTDOWN_TIMEOUT_MS)

  try {
    await closePromise
  } finally {
    clearTimeout(killTimer)
  }
}

async function startCollector(
  binaryPath: string,
  args: ReadonlyArray<string>,
  signal: AbortSignal
): Promise<RunningCollector> {
  if (signal.aborted) {
    throw new Error('Viewer startup cancelled.')
  }

  return await new Promise<RunningCollector>((resolve, reject) => {
    const child = spawn(binaryPath, [...args], {
      stdio: ['pipe', 'ignore', 'pipe'],
      windowsHide: true,
      env: { ...process.env, OTEL_DESKTOP_WATCH_STDIN: '1' },
    })

    child.stdin?.on('error', () => {})

    const instance: RunningCollector = {
      generation: ++collectorSeq,
      child,
      ready: { url: '', origin: '' },
      stopping: false,
      closed: false,
    }
    liveCollectors.add(instance)

    let phase: StartupPhase = 'waiting'
    let busyPort: number | null = null
    const recentLines: string[] = []

    const rl = child.stderr ? createInterface({ input: child.stderr }) : null

    const cleanupListeners = (): void => {
      clearTimeout(startupTimer)
      signal.removeEventListener('abort', onAbort)
      rl?.close()
    }

    const finishReject = (err: Error): void => {
      if (phase === 'settled') {
        return
      }
      phase = 'settled'
      cleanupListeners()
      void stopCollector(instance)
        .catch(() => {})
        .finally(() => {
          reject(err)
        })
    }

    const onAbort = (): void => {
      finishReject(new Error('Viewer startup cancelled.'))
    }
    signal.addEventListener('abort', onAbort, { once: true })

    const startupTimer = setTimeout(() => {
      finishReject(
        new Error('Timed out waiting for the bundled viewer to start.')
      )
    }, STARTUP_TIMEOUT_MS)

    if (rl) {
      rl.on('line', line => {
        if (recentLines.length >= 15) {
          recentLines.shift()
        }
        recentLines.push(line)

        const conflict = parsePortInUseLine(line)
        if (conflict !== null) {
          busyPort = conflict
        }

        if (phase !== 'waiting' || instance.stopping || isQuitting()) {
          return
        }

        const readyInfo = parseViewerReadyLine(line)
        if (!readyInfo) {
          return
        }

        phase = 'verifying'
        void verifyViewerOrigin(readyInfo.origin, signal)
          .then(() => {
            if (phase !== 'verifying') {
              return
            }
            if (instance.stopping || isQuitting() || signal.aborted) {
              finishReject(new Error('Viewer startup cancelled.'))
              return
            }
            phase = 'settled'
            clearTimeout(startupTimer)
            signal.removeEventListener('abort', onAbort)
            instance.ready = readyInfo
            resolve(instance)
          })
          .catch(err => {
            finishReject(err instanceof Error ? err : new Error(String(err)))
          })
      })
    }

    child.once('error', () => {
      if (child.pid === undefined) {
        instance.closed = true
        liveCollectors.delete(instance)
      }
      finishReject(
        new Error('Could not start the bundled otel-desktop-viewer executable.')
      )
    })

    child.once('close', (code, signalName) => {
      instance.closed = true
      liveCollectors.delete(instance)

      if (phase !== 'settled') {
        finishReject(
          new Error(
            formatCollectorExitError({
              busyPort,
              recentLines,
              code,
              signal: signalName,
              duringStartup: true,
            })
          )
        )
        return
      }

      rl?.close()

      if (
        collectorState.status === 'running' &&
        collectorState.collector === instance
      ) {
        setCollectorState({ status: 'idle' })
      }

      if (!instance.stopping && !isQuitting()) {
        failAndQuit(
          formatCollectorExitError({
            busyPort,
            recentLines,
            code,
            signal: signalName,
            duringStartup: false,
          })
        )
      }
    })
  })
}

async function syncWindowAfterRestart(
  previousOrigin: string | null,
  started: RunningCollector
): Promise<void> {
  const win = mainWindow
  const wc = getLiveWindowWebContents(win)
  if (!win || !wc) {
    return
  }
  const currentUrl = wc.mainFrame.url
  if (sameOrigin(currentUrl, started.ready.origin)) {
    return
  }
  const nextUrl = resolveRestartTargetUrl(
    currentUrl,
    previousOrigin,
    started.ready.url,
    started.ready.origin
  )
  await startMainWindowLoad(
    win,
    nextUrl,
    started.ready.origin,
    () => !isQuitting() && !started.stopping && !started.closed
  )
}

function closeMainWindow(): void {
  const win = mainWindow
  if (win && !win.isDestroyed()) {
    clearMainWindowState(win)
    win.close()
  }
}

async function restartViewer(): Promise<void> {
  if (isQuitting()) {
    return
  }
  if (collectorState.status === 'restarting') {
    return await collectorState.promise
  }
  if (collectorState.status !== 'running') {
    throw new Error('The viewer is not running.')
  }

  const previousOrigin = collectorState.origin
  const current = collectorState.collector
  const controller = new AbortController()
  const run = Promise.resolve().then(async (): Promise<void> => {
    await stopCollector(current)
    if (isQuitting() || controller.signal.aborted) {
      return
    }

    let started: RunningCollector
    try {
      started = await startCollector(
        resolvedBinaryPath,
        resolvedCollectorArgs,
        controller.signal
      )
    } catch (startErr) {
      if (!isQuitting() && !controller.signal.aborted) {
        const message =
          startErr instanceof Error
            ? startErr.message
            : 'Could not launch the viewer.'
        setCollectorState({ status: 'failed', error: message })
        try {
          await openOrFocusRecoveryWindow(message)
        } catch {
          failAndQuit(message)
          throw startErr
        }
        if (!isQuitting() && activeRunningCollector() === null) {
          closeMainWindow()
        }
      }
      throw startErr
    }

    if (isQuitting() || controller.signal.aborted) {
      await stopCollector(started)
      return
    }
    if (
      collectorState.status === 'restarting' &&
      collectorState.promise === run
    ) {
      setCollectorState({
        status: 'restarting',
        previousOrigin,
        nextOrigin: started.ready.origin,
        controller,
        promise: run,
      })
    }
    await syncWindowAfterRestart(previousOrigin, started)
    if (isQuitting() || controller.signal.aborted) {
      await stopCollector(started)
      return
    }
    if (!started.closed) {
      setCollectorState({
        status: 'running',
        origin: started.ready.origin,
        collector: started,
      })
      if (openWindowWhenReady) {
        openWindowWhenReady = false
        openOrFocusWindow()
      }
    }
  })

  setCollectorState({
    status: 'restarting',
    previousOrigin,
    nextOrigin: null,
    controller,
    promise: run,
  })
  try {
    await run
  } finally {
    openWindowWhenReady = false
    const state = getCollectorState()
    if (state.status === 'restarting' && state.promise === run) {
      setCollectorState({ status: 'idle' })
    }
  }
}

function triggerRestartViewer(): void {
  if (collectorState.status === 'failed') {
    retryStartupFromRecovery().catch(err => {
      const message = err instanceof Error ? err.message : String(err)
      void openOrFocusRecoveryWindow(message).catch(() => {})
    })
    return
  }
  if (collectorState.status !== 'running') {
    return
  }
  restartViewer().catch(err => {
    if (collectorState.status === 'failed' || isQuitting()) {
      return
    }
    const message = err instanceof Error ? err.message : String(err)
    reportError(message)
    if (!activeRunningCollector() && liveCollectors.size === 0) {
      app.quit()
    }
  })
}

function buildMenuTemplate(): MenuItemConstructorOptions[] {
  const isMac = process.platform === 'darwin'

  const settingsItem: MenuItemConstructorOptions = {
    id: 'open-settings',
    label: 'Settings…',
    accelerator: 'CmdOrCtrl+,',
    click: () => {
      void sendMenuAction('open-settings')
    },
  }

  const importItem: MenuItemConstructorOptions = {
    id: 'import-otlp',
    label: 'Import…',
    accelerator: 'CmdOrCtrl+O',
    click: () => {
      void sendMenuAction('import-otlp')
    },
  }

  const restartItem: MenuItemConstructorOptions = {
    id: 'restart-viewer',
    label: 'Restart Viewer',
    click: () => {
      triggerRestartViewer()
    },
  }

  const template: MenuItemConstructorOptions[] = []

  if (isMac) {
    template.push({
      label: APP_NAME,
      submenu: [
        { role: 'about' },
        { type: 'separator' },
        settingsItem,
        { type: 'separator' },
        { role: 'services' },
        { type: 'separator' },
        { role: 'hide' },
        { role: 'hideOthers' },
        { role: 'unhide' },
        { type: 'separator' },
        { role: 'quit' },
      ],
    })
  }

  template.push({
    label: 'File',
    submenu: isMac
      ? [importItem, restartItem, { type: 'separator' }, { role: 'close' }]
      : [
          importItem,
          settingsItem,
          restartItem,
          { type: 'separator' },
          { role: 'quit' },
        ],
  })

  template.push({ role: 'editMenu' })
  template.push({
    label: 'View',
    submenu: [
      { role: 'resetZoom' },
      { role: 'zoomIn' },
      { role: 'zoomOut' },
      { type: 'separator' },
      { role: 'togglefullscreen' },
    ],
  })
  template.push({ role: 'windowMenu' })

  return template
}

ipcMain.handle('otel-desktop:restart', async (event: IpcMainInvokeEvent) => {
  const wc = getLiveWindowWebContents(mainWindow)
  if (
    !isAuthorizedRestartSender({
      hasWindow: wc !== null,
      sameWebContents: wc !== null && event.sender === wc,
      sameMainFrame: wc !== null && event.senderFrame === wc.mainFrame,
      frameUrl: event.senderFrame?.url ?? '',
      collectorState,
    })
  ) {
    throw new Error('Unauthorized restart request.')
  }
  await restartViewer()
})

function assertAuthorizedRecoverySender(event: IpcMainInvokeEvent): void {
  const wc = getLiveWindowWebContents(recoveryWindow)
  if (
    !isAuthorizedRecoverySender({
      hasWindow: wc !== null,
      sameWebContents: wc !== null && event.sender === wc,
      sameMainFrame: wc !== null && event.senderFrame === wc.mainFrame,
      frameUrl: event.senderFrame?.url ?? '',
    })
  ) {
    throw new Error('Unauthorized recovery request.')
  }
}

async function buildRecoveryState(error: string): Promise<RecoveryState> {
  const rawBytes = await readSettingsSnapshot(resolvedSettingsFilePath).catch(
    () => null
  )
  const rawText = rawBytes ? Buffer.from(rawBytes).toString('utf8') : null
  return {
    error,
    ports: parseSavedStartupPorts(rawText),
    hasCliPortFlags: hasPortCliFlag(resolvedCollectorArgs),
  }
}

function closeRecoveryWindow(): void {
  if (recoveryWindow && !recoveryWindow.isDestroyed()) {
    const win = recoveryWindow
    recoveryWindow = null
    win.close()
  }
}

async function openOrFocusRecoveryWindow(error: string): Promise<void> {
  if (isQuitting() || activeRunningCollector() !== null) {
    return
  }
  const state = await buildRecoveryState(error)
  if (isQuitting() || activeRunningCollector() !== null) {
    return
  }
  const existingRecovery = recoveryWindow
  const existingWc = getLiveWindowWebContents(existingRecovery)
  if (existingRecovery && existingWc) {
    existingWc.send('otel-recovery:state', state)
    focusAppAndWindow(existingRecovery)
    return
  }

  const win = new BrowserWindow({
    title: APP_NAME,
    width: 540,
    height: 520,
    resizable: false,
    show: !HEADLESS_MODE,
    icon: resolveLinuxWindowIcon(),
    webPreferences: {
      preload: resolveRecoveryPreloadPath(),
      sandbox: true,
      contextIsolation: true,
      nodeIntegration: false,
    },
  })
  recoveryWindow = win

  win.webContents.setWindowOpenHandler(() => ({ action: 'deny' }))
  win.webContents.on('will-navigate', event => {
    event.preventDefault()
  })
  win.webContents.on('will-redirect', event => {
    event.preventDefault()
  })
  win.webContents.on('will-frame-navigate', details => {
    details.preventDefault()
  })
  win.on('closed', () => {
    if (recoveryWindow === win) {
      recoveryWindow = null
    }
  })

  try {
    await win.loadURL(RECOVERY_URL)
  } catch (err) {
    const errorObj = err instanceof Error ? err : null
    const ignorable =
      isIgnorableLoadFailure(win, errorObj) || activeRunningCollector() !== null
    if (recoveryWindow === win) {
      recoveryWindow = null
    }
    if (!win.isDestroyed()) {
      win.destroy()
    }
    if (ignorable) {
      return
    }
    throw err
  }
  if (isQuitting() || activeRunningCollector() !== null) {
    if (!win.isDestroyed()) {
      win.close()
    }
    return
  }
  if (!win.isDestroyed()) {
    const latestState =
      collectorState.status === 'failed' && collectorState.error !== error
        ? await buildRecoveryState(collectorState.error)
        : state
    const liveWc = getLiveWindowWebContents(win)
    if (liveWc && !isQuitting() && activeRunningCollector() === null) {
      liveWc.send('otel-recovery:state', latestState)
      focusAppAndWindow(win)
    }
  }
}

async function retryStartupFromRecovery(ports?: StartupPorts): Promise<void> {
  if (isQuitting()) {
    return
  }
  if (collectorState.status === 'running') {
    openOrFocusWindow()
    closeRecoveryWindow()
    return
  }
  if (
    collectorState.status === 'starting' ||
    collectorState.status === 'restarting'
  ) {
    throw new Error('The viewer is already starting.')
  }

  const controller = new AbortController()
  const run = Promise.resolve().then(async (): Promise<void> => {
    try {
      if (isQuitting() || controller.signal.aborted) {
        return
      }
      if (ports) {
        const saved = await saveStartupPortsSnapshot(
          {
            read: () => readFile(resolvedSettingsFilePath),
            write: bytes =>
              writeSettingsSnapshot(resolvedSettingsFilePath, bytes),
            isAborted: () => isQuitting() || controller.signal.aborted,
          },
          ports
        )
        if (!saved) {
          return
        }
      }

      const started = await startCollector(
        resolvedBinaryPath,
        resolvedCollectorArgs,
        controller.signal
      )
      if (isQuitting() || controller.signal.aborted) {
        await stopCollector(started)
        return
      }
      setCollectorState({
        status: 'running',
        origin: started.ready.origin,
        collector: started,
      })
      openOrFocusWindow()
      closeRecoveryWindow()
    } catch (err) {
      if (isQuitting() || controller.signal.aborted) {
        return
      }
      const message =
        err instanceof Error ? err.message : 'Could not launch the viewer.'
      setCollectorState({ status: 'failed', error: message })
      throw new Error(message)
    }
  })

  setCollectorState({ status: 'starting', controller, promise: run })
  try {
    await run
  } finally {
    openWindowWhenReady = false
    const state = getCollectorState()
    if (state.status === 'starting' && state.promise === run) {
      setCollectorState({ status: 'idle' })
    }
  }
}

ipcMain.handle('otel-recovery:get-state', async (event: IpcMainInvokeEvent) => {
  assertAuthorizedRecoverySender(event)
  const error =
    collectorState.status === 'failed'
      ? collectorState.error
      : 'Could not launch the viewer.'
  return buildRecoveryState(error)
})

ipcMain.handle('otel-recovery:retry', async (event: IpcMainInvokeEvent) => {
  assertAuthorizedRecoverySender(event)
  await retryStartupFromRecovery()
})

ipcMain.handle(
  'otel-recovery:save-and-retry',
  async (
    event: IpcMainInvokeEvent,
    rawPorts: StartupPortsInput | null | undefined
  ) => {
    assertAuthorizedRecoverySender(event)
    const ports = parseStartupPortsPayload(rawPorts)
    await retryStartupFromRecovery(ports)
  }
)

ipcMain.handle('otel-recovery:quit', (event: IpcMainInvokeEvent) => {
  assertAuthorizedRecoverySender(event)
  app.quit()
})

function focusActiveSurface(): void {
  const action = resolveFocusSurfaceAction({
    status: collectorState.status,
    isQuitting: isQuitting(),
    hasMainWindow: getLiveWindowWebContents(mainWindow) !== null,
  })
  switch (action) {
    case 'none':
      return
    case 'focus-or-open-recovery':
      if (collectorState.status !== 'failed') {
        return
      }
      if (recoveryWindow && getLiveWindowWebContents(recoveryWindow) !== null) {
        focusAppAndWindow(recoveryWindow)
      } else {
        void openOrFocusRecoveryWindow(collectorState.error).catch(() => {})
      }
      return
    case 'open-or-focus-main':
      openOrFocusWindow()
      return
    case 'focus-existing-main':
      if (mainWindow && getLiveWindowWebContents(mainWindow) !== null) {
        focusAppAndWindow(mainWindow)
      }
      return
    case 'defer-open-until-ready':
      openWindowWhenReady = true
      if (!HEADLESS_MODE && process.platform === 'darwin') {
        app.show()
        app.focus({ steal: true })
      }
      return
  }
}

async function performQuitCleanup(
  previousState: CollectorState
): Promise<void> {
  destroyTray()
  if (
    previousState.status === 'starting' ||
    previousState.status === 'restarting'
  ) {
    previousState.controller.abort()
    await Promise.allSettled([previousState.promise])
  }
  const active = Array.from(liveCollectors)
  await Promise.allSettled(active.map(instance => stopCollector(instance)))
}

app.on('before-quit', event => {
  if (quitCleanupDone) {
    return
  }
  event.preventDefault()
  if (collectorState.status === 'quitting') {
    return
  }
  const previousState = collectorState
  const cleanupPromise = Promise.resolve()
    .then(() => performQuitCleanup(previousState))
    .catch(() => {})
    .finally(() => {
      quitCleanupDone = true
      app.quit()
    })
  setCollectorState({ status: 'quitting', promise: cleanupPromise })
})

app.on('window-all-closed', () => {
  if (
    shouldQuitOnAllWindowsClosed({
      hasTray: hasActiveTray(),
      platform: process.platform,
    })
  ) {
    app.quit()
  }
})

app.on('activate', () => {
  focusActiveSurface()
})

app.on('second-instance', () => {
  focusActiveSurface()
})

if (!app.requestSingleInstanceLock()) {
  app.quit()
} else {
  app
    .whenReady()
    .then(async () => {
      if (isQuitting()) {
        return
      }
      app.setName(APP_NAME)
      if (HEADLESS_MODE) {
        app.dock?.hide()
        globalThis.__otelDesktopHeadlessTray = {
          getTray: () => tray,
          getTrayIcon: () => trayIcon,
          getContextMenu: () => trayContextMenu,
          hasActiveTray,
          getCollectorStatus: () => collectorState.status,
          getCollectorGeneration: () =>
            activeRunningCollector()?.generation ?? null,
          getCollectorPid: () => activeRunningCollector()?.child.pid ?? null,
        }
      }
      configureDefaultSession()
      Menu.setApplicationMenu(Menu.buildFromTemplate(buildMenuTemplate()))
      setupTray()

      const rawArgs = app.isPackaged
        ? process.argv.slice(1)
        : process.argv.slice(2)
      resolvedBinaryPath = resolveBinaryPath({
        isPackaged: app.isPackaged,
        platform: process.platform,
        resourcesPath: process.resourcesPath,
        devModuleDir: import.meta.dirname,
        envOverride: process.env['OTEL_DESKTOP_VIEWER_BIN'],
      })
      resolvedCollectorArgs = buildCollectorArgs(rawArgs)
      resolvedSettingsFilePath = resolveSettingsFilePath(
        process.platform,
        {
          LOCALAPPDATA: process.env['LOCALAPPDATA'],
          XDG_DATA_HOME: process.env['XDG_DATA_HOME'],
        },
        os.homedir()
      )

      const controller = new AbortController()
      const startupPromise = Promise.resolve().then(async (): Promise<void> => {
        try {
          if (isQuitting() || controller.signal.aborted) {
            return
          }
          const started = await startCollector(
            resolvedBinaryPath,
            resolvedCollectorArgs,
            controller.signal
          )
          if (isQuitting() || controller.signal.aborted) {
            await stopCollector(started)
            return
          }
          setCollectorState({
            status: 'running',
            origin: started.ready.origin,
            collector: started,
          })
          const shouldOpen =
            openWindowWhenReady ||
            shouldOpenWindowOnStartup({
              openBrowser: started.ready.openBrowser,
              hasTray: hasActiveTray(),
              platform: process.platform,
            })
          openWindowWhenReady = false
          if (shouldOpen) {
            openOrFocusWindow()
          }
        } catch (err) {
          if (isQuitting() || controller.signal.aborted) {
            return
          }
          const message =
            err instanceof Error ? err.message : 'Could not launch the viewer.'
          setCollectorState({ status: 'failed', error: message })
          await openOrFocusRecoveryWindow(message)
        } finally {
          openWindowWhenReady = false
          const state = getCollectorState()
          if (state.status === 'starting' && state.promise === startupPromise) {
            setCollectorState({ status: 'idle' })
          }
        }
      })
      setCollectorState({
        status: 'starting',
        controller,
        promise: startupPromise,
      })
      await startupPromise
    })
    .catch(err => {
      const message =
        err instanceof Error ? err.message : 'Could not launch the viewer.'
      failAndQuit(message)
    })
}
