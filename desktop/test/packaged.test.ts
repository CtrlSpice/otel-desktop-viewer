import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { once } from 'node:events'
import { mkdir, mkdtemp, readFile, rm, writeFile } from 'node:fs/promises'
import { createRequire } from 'node:module'
import net from 'node:net'
import os from 'node:os'
import path from 'node:path'
import test from 'node:test'

const desktopDir = path.resolve(import.meta.dirname, '..')
const repoRoot = path.resolve(desktopDir, '..')
const requireFromFrontend = createRequire(
  path.join(repoRoot, 'desktopexporter', 'internal', 'frontend', 'package.json')
)
const { _electron, expect } = requireFromFrontend(
  '@playwright/test'
) as typeof import('@playwright/test')

type FixtureManifest = {
  requests: Array<{ signal: string; file: string }>
  storedCounts: { spans: number; logs: number; datapoints: number }
}

type PackagedPaths = {
  electronExecutable: string
  bundledCliExecutable: string
}

function resolvePackagedPaths(): PackagedPaths {
  const distDir = path.join(desktopDir, 'dist')
  if (process.platform === 'darwin') {
    const contents = path.join(
      distDir,
      'mac-arm64',
      'OTel Desktop Viewer.app',
      'Contents'
    )
    return {
      electronExecutable: path.join(contents, 'MacOS', 'OTel Desktop Viewer'),
      bundledCliExecutable: path.join(
        contents,
        'Resources',
        'otel-desktop-viewer'
      ),
    }
  }
  if (process.platform === 'win32') {
    const unpacked = path.join(distDir, 'win-unpacked')
    return {
      electronExecutable: path.join(unpacked, 'OTel Desktop Viewer.exe'),
      bundledCliExecutable: path.join(
        unpacked,
        'resources',
        'otel-desktop-viewer.exe'
      ),
    }
  }
  const unpackedDir =
    process.arch === 'arm64' ? 'linux-arm64-unpacked' : 'linux-unpacked'
  const unpacked = path.join(distDir, unpackedDir)
  return {
    electronExecutable: path.join(unpacked, 'otel-desktop-viewer-app'),
    bundledCliExecutable: path.join(
      unpacked,
      'resources',
      'otel-desktop-viewer'
    ),
  }
}

function resolveIsolatedAppDataDir(sandboxRoot: string): string {
  if (process.platform === 'darwin') {
    return path.join(
      sandboxRoot,
      'home',
      'Library',
      'Application Support',
      'com.ctrlspice.otel-desktop-viewer'
    )
  }
  if (process.platform === 'win32') {
    return path.join(sandboxRoot, 'localappdata', 'OTel Desktop Viewer')
  }
  return path.join(sandboxRoot, 'xdg-data', 'otel-desktop-viewer')
}

function buildIsolatedEnv(sandboxRoot: string): Record<string, string> {
  const overriddenKeys =
    /^(?:home|userprofile|xdg_data_home|xdg_config_home|localappdata|appdata)$/i
  const env: Record<string, string> = {}
  for (const [key, val] of Object.entries(process.env)) {
    if (val !== undefined && !overriddenKeys.test(key)) {
      env[key] = val
    }
  }
  const fakeHome = path.join(sandboxRoot, 'home')
  env['HOME'] = fakeHome
  env['USERPROFILE'] = fakeHome
  env['XDG_DATA_HOME'] = path.join(sandboxRoot, 'xdg-data')
  env['XDG_CONFIG_HOME'] = path.join(sandboxRoot, 'xdg-config')
  env['LOCALAPPDATA'] = path.join(sandboxRoot, 'localappdata')
  env['APPDATA'] = path.join(sandboxRoot, 'appdata')
  env['OTEL_DESKTOP_HEADLESS'] = '1'
  return env
}

async function reservePorts(count: number): Promise<number[]> {
  const servers: net.Server[] = []
  for (let i = 0; i < count; i++) {
    const srv = net.createServer()
    srv.listen(0, '127.0.0.1')
    await once(srv, 'listening')
    servers.push(srv)
  }
  const ports = servers.map(srv => {
    const addr = srv.address()
    assert.ok(addr && typeof addr === 'object')
    return addr.port
  })
  await Promise.all(
    servers.map(
      srv =>
        new Promise<void>(resolve => {
          srv.close(() => resolve())
        })
    )
  )
  return ports
}

test('packaged desktop app honors settings.json, imports via menu, restarts onto free and occupied ports via recovery, intercepts links, and releases ports', async () => {
  const { electronExecutable, bundledCliExecutable } = resolvePackagedPaths()
  const [
    initialUiPort,
    nextUiPort,
    busyPort,
    recoveredUiPort,
    httpPort,
    grpcPort,
  ] = await reservePorts(6)
  assert.ok(
    initialUiPort &&
      nextUiPort &&
      busyPort &&
      recoveredUiPort &&
      httpPort &&
      grpcPort
  )

  const sandboxRoot = await mkdtemp(path.join(os.tmpdir(), 'otel-desktop-e2e-'))

  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    // Seed settings.json so launching with zero port flags reads saved settings.
    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: initialUiPort,
          httpPort,
          grpcPort,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const initialOrigin = `http://127.0.0.1:${initialUiPort}`
    const nextOrigin = `http://127.0.0.1:${nextUiPort}`
    const recoveredOrigin = `http://127.0.0.1:${recoveredUiPort}`

    const launchArgs = [`--user-data-dir=${electronUserData}`]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })

    try {
      let page = await electronApp.firstWindow({ timeout: 35_000 })
      await page.locator('main').waitFor({ timeout: 15_000 })
      assert.equal(new URL(page.url()).origin, initialOrigin)

      // 1. Native File -> Import… menu item + bundled CLI parity (discovering endpoint from settings.json)
      const fixtureDir = path.join(repoRoot, 'testdata', 'otlp', 'small')
      const manifest = JSON.parse(
        await readFile(path.join(fixtureDir, 'manifest.json'), 'utf8')
      ) as FixtureManifest
      const [firstRequest, ...remainingRequests] = manifest.requests
      assert.ok(firstRequest)

      const queryCounts = (): number[] => {
        const raw = execFileSync(
          bundledCliExecutable,
          [
            'query',
            '--json',
            'select (select count(*) from spans), (select count(*) from logs), (select count(*) from metric_datapoints)',
          ],
          { env, encoding: 'utf8' }
        )
        const parsed = JSON.parse(raw) as {
          rows: Array<Array<number | string>>
        }
        return (parsed.rows[0] ?? []).map(Number)
      }

      const chooserPromise = page.waitForEvent('filechooser')
      await electronApp.evaluate(({ Menu }) => {
        const item = Menu.getApplicationMenu()?.getMenuItemById('import-otlp')
        item?.click(item, undefined, {})
      })
      const chooser = await chooserPromise
      await chooser.setFiles(path.join(fixtureDir, firstRequest.file))
      await expect
        .poll(queryCounts, { timeout: 15_000 })
        .toEqual([manifest.storedCounts.spans, 0, 0])

      // Concurrent renderer restart requests join the same in-flight restart cleanly
      const beforeConcurrentRestart = await inspectLiveTray(electronApp)
      assert.ok(beforeConcurrentRestart.collectorGeneration !== null)
      const expectedConcurrentGeneration =
        beforeConcurrentRestart.collectorGeneration + 1
      await page.evaluate(async () => {
        const api = (
          globalThis as unknown as {
            otelDesktop: { restartServer: () => Promise<void> }
          }
        ).otelDesktop
        await Promise.all([api.restartServer(), api.restartServer()])
      })
      await page.locator('main').waitFor({ timeout: 15_000 })
      await expect
        .poll(
          async () => (await inspectLiveTray(electronApp)).collectorGeneration,
          { timeout: 15_000 }
        )
        .toBe(expectedConcurrentGeneration)

      // 2. Native Settings menu item shows desktop window-on-startup toggle and restarts cleanly onto a free port
      await electronApp.evaluate(({ Menu }) => {
        const item = Menu.getApplicationMenu()?.getMenuItemById('open-settings')
        item?.click(item, undefined, {})
      })
      let dialogLoc = page.getByRole('dialog', { name: 'Settings' })
      await dialogLoc.waitFor({ state: 'visible' })
      await dialogLoc.getByRole('tab', { name: 'Startup' }).click()
      await expect(
        dialogLoc.getByRole('checkbox', { name: 'Open window on startup' })
      ).toBeVisible()
      await expect(
        dialogLoc.getByRole('checkbox', { name: 'Open window on startup' })
      ).toBeChecked()
      await expect(
        dialogLoc.getByRole('checkbox', { name: 'Open browser on startup' })
      ).toHaveCount(0)

      await dialogLoc
        .getByRole('textbox', { name: 'Browser UI port' })
        .fill(String(nextUiPort))
      await dialogLoc.getByRole('button', { name: 'Apply' }).click()
      const restartNowBtn = dialogLoc.getByRole('button', {
        name: 'Restart now',
      })
      await restartNowBtn.waitFor({ state: 'visible' })
      await restartNowBtn.click()

      await expect
        .poll(() => new URL(page.url()).origin, { timeout: 25_000 })
        .toBe(nextOrigin)
      await page.locator('main').waitFor({ timeout: 15_000 })
      await expect
        .poll(queryCounts, { timeout: 15_000 })
        .toEqual([manifest.storedCounts.spans, 0, 0])

      // 3. Restarting onto an occupied port opens the recovery window and recovers cleanly on Save and retry
      await electronApp.evaluate(({ Menu }) => {
        const item = Menu.getApplicationMenu()?.getMenuItemById('open-settings')
        item?.click(item, undefined, {})
      })
      dialogLoc = page.getByRole('dialog', { name: 'Settings' })
      await dialogLoc.waitFor({ state: 'visible' })
      await dialogLoc.getByRole('tab', { name: 'Startup' }).click()

      const blocker = net.createServer()
      blocker.listen(busyPort, '127.0.0.1')
      await once(blocker, 'listening')
      try {
        await dialogLoc
          .getByRole('textbox', { name: 'Browser UI port' })
          .fill(String(busyPort))
        await dialogLoc.getByRole('button', { name: 'Apply' }).click()
        const failedRestartBtn = dialogLoc.getByRole('button', {
          name: 'Restart now',
        })
        await failedRestartBtn.waitFor({ state: 'visible' })

        const recoveryWindowPromise = electronApp.waitForEvent('window', {
          timeout: 35_000,
        })
        await failedRestartBtn.click()
        const recoveryPage = await recoveryWindowPromise

        await expect(
          recoveryPage.getByRole('heading', {
            name: 'Could not start OTel Desktop Viewer',
          })
        ).toBeVisible({ timeout: 15_000 })
        await expect(recoveryPage.getByRole('alert')).toContainText(
          `Port ${busyPort} is already in use.`,
          { timeout: 15_000 }
        )
        await expect
          .poll(() => electronApp.windows().length, { timeout: 15_000 })
          .toBe(1)

        const viewerWindowPromise = electronApp.waitForEvent('window', {
          timeout: 35_000,
        })
        await recoveryPage
          .getByLabel('Browser UI port')
          .fill(String(recoveredUiPort))
        await recoveryPage
          .getByRole('button', { name: 'Save and retry' })
          .click()

        page = await viewerWindowPromise
        await page.locator('main').waitFor({ timeout: 20_000 })
        assert.equal(new URL(page.url()).origin, recoveredOrigin)
        await expect
          .poll(() => electronApp.windows().length, { timeout: 15_000 })
          .toBe(1)
        await expect
          .poll(queryCounts, { timeout: 15_000 })
          .toEqual([manifest.storedCounts.spans, 0, 0])
      } finally {
        await new Promise<void>(resolve => {
          blocker.close(() => resolve())
        })
      }

      // 4. Only external HTTPS links open in OS browser and HTTP links stay blocked
      await electronApp.evaluate(({ shell }) => {
        const opened: string[] = []
        ;(globalThis as Record<string, unknown>)['__openedExternal'] = opened
        shell.openExternal = async (target: string): Promise<void> => {
          opened.push(target)
        }
      })
      await page.evaluate(() => {
        window.open('http://example.com/insecure', '_blank')
        window.open('https://opentelemetry.io/docs/', '_blank')
      })
      const externalUrls = await electronApp.evaluate(
        () =>
          (globalThis as Record<string, unknown>)[
            '__openedExternal'
          ] as string[]
      )
      assert.deepEqual(externalUrls, ['https://opentelemetry.io/docs/'])
      assert.equal(new URL(page.url()).origin, recoveredOrigin)

      // 5. On macOS, closing the window keeps the collector ingesting OTLP data until Quit
      if (process.platform === 'darwin') {
        const closeEvent = page.waitForEvent('close')
        await electronApp.evaluate(({ BrowserWindow }) => {
          BrowserWindow.getAllWindows()[0]?.close()
        })
        await closeEvent

        for (const req of remainingRequests) {
          const payload = await readFile(
            path.join(fixtureDir, req.file),
            'utf8'
          )
          const ingestRes: Response = await fetch(
            `http://127.0.0.1:${httpPort}/v1/${req.signal}`,
            {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: payload,
            }
          )
          assert.equal(ingestRes.status, 200)
        }

        const reopenedPromise = electronApp.waitForEvent('window')
        await electronApp.evaluate(({ app }) => {
          app.emit('activate')
        })
        const reopenedPage = await reopenedPromise
        await reopenedPage.locator('main').waitFor({ timeout: 15_000 })
        const { spans, logs, datapoints } = manifest.storedCounts
        await expect
          .poll(queryCounts, { timeout: 15_000 })
          .toEqual([spans, logs, datapoints])
      }
    } finally {
      await electronApp.close()
    }

    // 6. Verify all collector listeners exited and released their TCP ports
    for (const port of [nextUiPort, recoveredUiPort, httpPort, grpcPort]) {
      const probe = net.createServer()
      probe.listen(port, '127.0.0.1')
      await once(probe, 'listening')
      await new Promise<void>(resolve => {
        probe.close(() => resolve())
      })
    }
  } finally {
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
})

test('packaged desktop app opens recovery view on startup port conflict and recovers after changing port', async () => {
  const { electronExecutable } = resolvePackagedPaths()
  const [busyUiPort, freeUiPort, httpPort, grpcPort] = await reservePorts(4)
  assert.ok(busyUiPort && freeUiPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-recovery-')
  )
  const blocker = net.createServer()
  blocker.listen(busyUiPort, '127.0.0.1')
  await once(blocker, 'listening')

  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: busyUiPort,
          httpPort,
          grpcPort,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [`--user-data-dir=${electronUserData}`]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })

    try {
      const recoveryPage = await electronApp.firstWindow({ timeout: 35_000 })
      await expect(
        recoveryPage.getByRole('heading', {
          name: 'Could not start OTel Desktop Viewer',
        })
      ).toBeVisible({ timeout: 15_000 })
      await expect(recoveryPage.getByRole('alert')).toContainText(
        `Port ${busyUiPort} is already in use.`,
        { timeout: 15_000 }
      )
      assert.equal(
        await recoveryPage.evaluate(() => 'otelDesktop' in globalThis),
        false
      )

      // Retry while the port is still busy keeps the recovery view open and Quit enabled
      await recoveryPage
        .getByRole('button', { name: 'Retry', exact: true })
        .click()
      await expect(
        recoveryPage.getByRole('button', { name: 'Quit' })
      ).toBeEnabled()
      await expect(
        recoveryPage.getByRole('button', { name: 'Retry', exact: true })
      ).toBeEnabled({ timeout: 15_000 })
      await expect(recoveryPage.getByRole('alert')).toContainText(
        `Port ${busyUiPort} is already in use.`,
        { timeout: 15_000 }
      )

      const mainWindowPromise = electronApp.waitForEvent('window', {
        timeout: 35_000,
      })
      await recoveryPage.getByLabel('Browser UI port').fill(String(freeUiPort))
      await recoveryPage.getByRole('button', { name: 'Save and retry' }).click()

      const viewerPage = await mainWindowPromise
      await viewerPage.locator('main').waitFor({ timeout: 20_000 })
      assert.equal(
        new URL(viewerPage.url()).origin,
        `http://127.0.0.1:${freeUiPort}`
      )
      assert.equal(
        await viewerPage.evaluate(() => 'otelRecovery' in globalThis),
        false
      )
      await expect
        .poll(() => electronApp.windows().length, { timeout: 15_000 })
        .toBe(1)
    } finally {
      await electronApp.close()
    }

    for (const port of [freeUiPort, httpPort, grpcPort]) {
      const probe = net.createServer()
      probe.listen(port, '127.0.0.1')
      await once(probe, 'listening')
      await new Promise<void>(resolve => {
        probe.close(() => resolve())
      })
    }
  } finally {
    await new Promise<void>(resolve => {
      blocker.close(() => resolve())
    })
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
})

type ElectronApplication = Awaited<ReturnType<typeof _electron.launch>>

type TrayMenuItemSnapshot =
  | { type: 'separator' }
  | { id: string; label: string; type: string; enabled: boolean }

type LiveTraySnapshot = {
  hasTray: boolean
  hasActiveTray: boolean
  isDestroyed: boolean
  hasContextMenu: boolean
  collectorStatus: string | null
  collectorGeneration: number | null
  collectorPid: number | null
  items: TrayMenuItemSnapshot[]
}

const EXPECTED_READY_TRAY_ITEMS: ReadonlyArray<TrayMenuItemSnapshot> = [
  {
    id: 'tray-open-window',
    label: 'Open OTel Desktop Viewer',
    type: 'normal',
    enabled: true,
  },
  {
    id: 'tray-open-browser',
    label: 'Open in Browser',
    type: 'normal',
    enabled: true,
  },
  { type: 'separator' },
  {
    id: 'tray-open-settings',
    label: 'Settings…',
    type: 'normal',
    enabled: true,
  },
  {
    id: 'tray-restart-viewer',
    label: 'Restart Viewer',
    type: 'normal',
    enabled: true,
  },
  { type: 'separator' },
  {
    id: 'tray-quit',
    label: 'Quit',
    type: 'normal',
    enabled: true,
  },
]

async function inspectLiveTray(
  electronApp: ElectronApplication
): Promise<LiveTraySnapshot> {
  return await electronApp.evaluate(() => {
    const inspector = (
      globalThis as {
        __otelDesktopHeadlessTray?: {
          getTray: () => { isDestroyed: () => boolean } | null
          getContextMenu: () => {
            items: Array<{
              id: string
              label: string
              type: string
              enabled: boolean
            }>
          } | null
          hasActiveTray: () => boolean
          getCollectorStatus: () => string
          getCollectorGeneration: () => number | null
          getCollectorPid: () => number | null
        }
      }
    ).__otelDesktopHeadlessTray
    const liveTray = inspector?.getTray() ?? null
    const menu = inspector?.getContextMenu() ?? null
    return {
      hasTray: liveTray !== null,
      hasActiveTray: inspector?.hasActiveTray() ?? false,
      isDestroyed: liveTray ? liveTray.isDestroyed() : true,
      hasContextMenu: menu !== null,
      collectorStatus: inspector?.getCollectorStatus() ?? null,
      collectorGeneration: inspector?.getCollectorGeneration() ?? null,
      collectorPid: inspector?.getCollectorPid() ?? null,
      items: (menu?.items ?? []).map(item =>
        item.type === 'separator'
          ? { type: 'separator' as const }
          : {
              id: item.id,
              label: item.label,
              type: item.type,
              enabled: item.enabled,
            }
      ),
    }
  })
}

async function clickLiveTrayMenuItem(
  electronApp: ElectronApplication,
  itemId: string
): Promise<void> {
  const clicked = await electronApp.evaluate((_electron, id: string) => {
    const inspector = (
      globalThis as {
        __otelDesktopHeadlessTray?: {
          getTray: () => { isDestroyed: () => boolean } | null
          getContextMenu: () => {
            getMenuItemById: (targetId: string) => {
              enabled: boolean
              click: (...args: unknown[]) => void
            } | null
          } | null
        }
      }
    ).__otelDesktopHeadlessTray
    const liveTray = inspector?.getTray() ?? null
    const menu = inspector?.getContextMenu() ?? null
    if (!liveTray || liveTray.isDestroyed() || !menu) {
      return false
    }
    const item = menu.getMenuItemById(id)
    if (!item || !item.enabled) {
      return false
    }
    item.click(item, undefined, {})
    return true
  }, itemId)
  assert.equal(
    clicked,
    true,
    `Expected enabled live tray menu item "${itemId}"`
  )
}

async function postFixtureRequest(
  httpPort: number,
  fixtureDir: string,
  req: { signal: string; file: string }
): Promise<void> {
  const payload = await readFile(path.join(fixtureDir, req.file), 'utf8')
  const ingestRes: Response = await fetch(
    `http://127.0.0.1:${httpPort}/v1/${req.signal}`,
    {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: payload,
    }
  )
  assert.equal(ingestRes.status, 200)
}

function captureElectronDiagnostics(
  electronApp: ElectronApplication
): () => string {
  const stderrChunks: string[] = []
  let exitInfo: string | null = null
  const proc = electronApp.process()
  proc.stderr?.on('data', chunk => {
    stderrChunks.push(String(chunk))
    if (stderrChunks.length > 40) {
      stderrChunks.shift()
    }
  })
  proc.once('exit', (code, signal) => {
    exitInfo = `code=${String(code)} signal=${String(signal)}`
  })
  return () => {
    const stderr = stderrChunks.join('').trim()
    return [
      `electron exit: ${exitInfo ?? 'still running'}`,
      stderr ? `electron stderr:\n${stderr}` : 'electron stderr: <empty>',
    ].join('\n')
  }
}

async function runBackgroundStartupCase(options: {
  settingsOpenBrowser: boolean
  extraLaunchArgs: ReadonlyArray<string>
  exerciseFullTrayLifecycle: boolean
}): Promise<void> {
  const { electronExecutable, bundledCliExecutable } = resolvePackagedPaths()
  const [uiPort, httpPort, grpcPort] = await reservePorts(3)
  assert.ok(uiPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-background-')
  )
  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: uiPort,
          httpPort,
          grpcPort,
          openBrowser: options.settingsOpenBrowser,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [
      `--user-data-dir=${electronUserData}`,
      ...options.extraLaunchArgs,
    ]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })
    const getDiagnostics = captureElectronDiagnostics(electronApp)

    let exitedViaTrayQuit = false
    try {
      const uiOrigin = `http://127.0.0.1:${uiPort}`
      const settingsUrl = `${uiOrigin}/api/settings`
      const fetchEffectiveOpenBrowser = async (): Promise<boolean | null> => {
        try {
          const res = await fetch(settingsUrl)
          if (!res.ok) {
            return null
          }
          const body = (await res.json()) as {
            effective?: { openBrowser?: boolean }
          }
          return body.effective?.openBrowser ?? null
        } catch {
          return null
        }
      }

      await expect
        .poll(fetchEffectiveOpenBrowser, { timeout: 35_000 })
        .toBe(false)

      // Wait for main process to finish verifying the collector and refresh the live tray menu
      await expect
        .poll(
          async () => {
            const snap = await inspectLiveTray(electronApp)
            return {
              hasTray: snap.hasTray,
              hasActiveTray: snap.hasActiveTray,
              isDestroyed: snap.isDestroyed,
              hasContextMenu: snap.hasContextMenu,
              hasPid: snap.collectorPid !== null && snap.collectorPid > 0,
              items: snap.items,
            }
          },
          { timeout: 15_000 }
        )
        .toEqual({
          hasTray: true,
          hasActiveTray: true,
          isDestroyed: false,
          hasContextMenu: true,
          hasPid: true,
          items: EXPECTED_READY_TRAY_ITEMS,
        })

      // No window should open during background startup
      assert.equal(electronApp.windows().length, 0)
      assert.equal(
        await electronApp.evaluate(
          ({ BrowserWindow }) => BrowserWindow.getAllWindows().length
        ),
        0
      )

      // Live tray icon loads cleanly from app.asar and preserves Retina scales on macOS
      const trayIconCheck = await electronApp.evaluate(() => {
        const inspector = (
          globalThis as {
            __otelDesktopHeadlessTray?: {
              getTrayIcon: () => {
                isEmpty: () => boolean
                getSize: () => { width: number; height: number }
                getScaleFactors: () => number[]
              } | null
              hasActiveTray: () => boolean
            }
          }
        ).__otelDesktopHeadlessTray
        const icon = inspector?.getTrayIcon() ?? null
        if (!icon) {
          return null
        }
        return {
          hasActiveTray: inspector?.hasActiveTray() ?? false,
          isEmpty: icon.isEmpty(),
          size: icon.getSize(),
          scaleFactors: icon.getScaleFactors(),
        }
      })
      assert.ok(trayIconCheck, 'Expected live tray icon to be loaded')
      assert.equal(trayIconCheck.hasActiveTray, true)
      assert.equal(trayIconCheck.isEmpty, false)
      assert.deepEqual(
        trayIconCheck.size,
        process.platform === 'linux'
          ? { width: 32, height: 32 }
          : { width: 16, height: 16 }
      )
      if (process.platform === 'darwin') {
        assert.deepEqual(trayIconCheck.scaleFactors, [1, 2, 3])
      }

      // Collector ingests OTLP traces while running with zero windows
      const fixtureDir = path.join(repoRoot, 'testdata', 'otlp', 'small')
      const manifest = JSON.parse(
        await readFile(path.join(fixtureDir, 'manifest.json'), 'utf8')
      ) as FixtureManifest
      const [tracesRequest, logsRequest, metricsRequest] = manifest.requests
      assert.ok(tracesRequest && logsRequest && metricsRequest)

      await postFixtureRequest(httpPort, fixtureDir, tracesRequest)

      const queryCounts = (): number[] => {
        const raw = execFileSync(
          bundledCliExecutable,
          [
            'query',
            '--json',
            'select (select count(*) from spans), (select count(*) from logs), (select count(*) from metric_datapoints)',
          ],
          { env, encoding: 'utf8' }
        )
        const parsed = JSON.parse(raw) as {
          rows: Array<Array<number | string>>
        }
        return (parsed.rows[0] ?? []).map(Number)
      }
      await expect
        .poll(queryCounts, { timeout: 15_000 })
        .toEqual([manifest.storedCounts.spans, 0, 0])

      // Track real window-all-closed events on Electron's app instance
      await electronApp.evaluate(({ app }) => {
        let count = 0
        ;(globalThis as Record<string, unknown>)['__windowAllClosedCount'] =
          (): number => count
        app.on('window-all-closed', () => {
          count += 1
        })
      })
      const getWindowAllClosedCount = async (): Promise<number> =>
        await electronApp.evaluate(() => {
          const reader = (globalThis as Record<string, unknown>)[
            '__windowAllClosedCount'
          ] as (() => number) | undefined
          return reader ? reader() : -1
        })

      if (options.exerciseFullTrayLifecycle) {
        // Real tray menu "Open in Browser" routes the verified local viewer URL without opening an Electron window
        await electronApp.evaluate(({ shell }) => {
          const opened: string[] = []
          ;(globalThis as Record<string, unknown>)['__trayOpenedExternal'] =
            opened
          shell.openExternal = async (target: string): Promise<void> => {
            opened.push(target)
          }
        })
        await clickLiveTrayMenuItem(electronApp, 'tray-open-browser')
        await expect
          .poll(
            async () =>
              await electronApp.evaluate(
                () =>
                  (globalThis as Record<string, unknown>)[
                    '__trayOpenedExternal'
                  ] as string[]
              ),
            { timeout: 10_000 }
          )
          .toEqual([`${uiOrigin}/`])
        assert.equal(electronApp.windows().length, 0)

        // Rejected shell.openExternal from tray "Open in Browser" does not raise an unhandled rejection
        await electronApp.evaluate(({ shell }) => {
          const rejections: string[] = []
          ;(globalThis as Record<string, unknown>)['__openExternalRejections'] =
            rejections
          process.on('unhandledRejection', reason => {
            rejections.push(
              reason instanceof Error ? reason.message : String(reason)
            )
          })
          let calls = 0
          ;(globalThis as Record<string, unknown>)[
            '__openExternalRejectCalls'
          ] = (): number => calls
          shell.openExternal = async (): Promise<void> => {
            calls += 1
            throw new Error('spawn xdg-open ENOENT')
          }
        })
        await clickLiveTrayMenuItem(electronApp, 'tray-open-browser')
        await expect
          .poll(
            async () =>
              await electronApp.evaluate(() => {
                const reader = (globalThis as Record<string, unknown>)[
                  '__openExternalRejectCalls'
                ] as (() => number) | undefined
                return reader ? reader() : 0
              }),
            { timeout: 10_000 }
          )
          .toBe(1)
        await new Promise<void>(resolve => setTimeout(resolve, 100))
        const openExternalRejections = await electronApp.evaluate(
          () =>
            ((globalThis as Record<string, unknown>)[
              '__openExternalRejections'
            ] as string[] | undefined) ?? []
        )
        assert.deepEqual(openExternalRejections, [])

        // Real tray menu "Open OTel Desktop Viewer" opens mainWindow and loads the viewer UI
        const openedWindowPromise = electronApp.waitForEvent('window', {
          timeout: 20_000,
        })
        await clickLiveTrayMenuItem(electronApp, 'tray-open-window')
        const viewerPage = await openedWindowPromise
        await viewerPage.locator('main').waitFor({ timeout: 15_000 })
        assert.equal(new URL(viewerPage.url()).origin, uiOrigin)
        assert.equal(
          await viewerPage.evaluate(
            () => '__otelDesktopHeadlessTray' in globalThis
          ),
          false
        )

        // Closing mainWindow fires Electron's real window-all-closed event while the app + collector stay alive
        const viewerClosePromise = viewerPage.waitForEvent('close')
        await viewerPage.close()
        await viewerClosePromise
        await expect
          .poll(
            async () => ({
              playwrightWindows: electronApp.windows().length,
              electronWindows: await electronApp.evaluate(
                ({ BrowserWindow }) => BrowserWindow.getAllWindows().length
              ),
              windowAllClosedCount: await getWindowAllClosedCount(),
            }),
            { timeout: 15_000 }
          )
          .toEqual({
            playwrightWindows: 0,
            electronWindows: 0,
            windowAllClosedCount: 1,
          })

        // Ingest a second OTLP batch (logs) after window-all-closed while 0 windows are open
        await postFixtureRequest(httpPort, fixtureDir, logsRequest)
        await expect
          .poll(queryCounts, { timeout: 15_000 })
          .toEqual([manifest.storedCounts.spans, manifest.storedCounts.logs, 0])
      }

      // Real tray menu "Settings…" opens mainWindow straight into Settings from 0 windows.
      // In the full lifecycle run, fire Open Window and Settings… in one tick to exercise the double-open race.
      const settingsWindowPromise = electronApp.waitForEvent('window', {
        timeout: 20_000,
      })
      if (options.exerciseFullTrayLifecycle) {
        const clickedBoth = await electronApp.evaluate(() => {
          const inspector = (
            globalThis as {
              __otelDesktopHeadlessTray?: {
                getTray: () => { isDestroyed: () => boolean } | null
                getContextMenu: () => {
                  getMenuItemById: (targetId: string) => {
                    enabled: boolean
                    click: (...args: unknown[]) => void
                  } | null
                } | null
              }
            }
          ).__otelDesktopHeadlessTray
          const liveTray = inspector?.getTray() ?? null
          const menu = inspector?.getContextMenu() ?? null
          if (!liveTray || liveTray.isDestroyed() || !menu) {
            return false
          }
          const openItem = menu.getMenuItemById('tray-open-window')
          const settingsItem = menu.getMenuItemById('tray-open-settings')
          if (
            !openItem ||
            !openItem.enabled ||
            !settingsItem ||
            !settingsItem.enabled
          ) {
            return false
          }
          openItem.click(openItem, undefined, {})
          settingsItem.click(settingsItem, undefined, {})
          return true
        })
        assert.equal(
          clickedBoth,
          true,
          'Expected enabled tray-open-window and tray-open-settings menu items'
        )
      } else {
        await clickLiveTrayMenuItem(electronApp, 'tray-open-settings')
      }
      const settingsPage = await settingsWindowPromise
      const dialogLoc = settingsPage.getByRole('dialog', { name: 'Settings' })
      await dialogLoc.waitFor({ state: 'visible', timeout: 15_000 })
      await dialogLoc.getByRole('tab', { name: 'Startup' }).click()
      const startupToggle = dialogLoc.getByRole('checkbox', {
        name: 'Open window on startup',
      })
      await expect(startupToggle).toBeVisible()
      if (options.settingsOpenBrowser) {
        await expect(startupToggle).toBeChecked()
        await expect(dialogLoc.getByText('currently: Off (flag)')).toBeVisible()
      } else {
        await expect(startupToggle).not.toBeChecked()
      }

      if (options.exerciseFullTrayLifecycle) {
        // Close mainWindow again so 0 windows are open before restarting in background
        const settingsClosePromise = settingsPage.waitForEvent('close')
        await settingsPage.close()
        await settingsClosePromise
        await expect
          .poll(
            async () => ({
              playwrightWindows: electronApp.windows().length,
              electronWindows: await electronApp.evaluate(
                ({ BrowserWindow }) => BrowserWindow.getAllWindows().length
              ),
              windowAllClosedCount: await getWindowAllClosedCount(),
            }),
            { timeout: 15_000 }
          )
          .toEqual({
            playwrightWindows: 0,
            electronWindows: 0,
            windowAllClosedCount: 2,
          })

        // Real tray menu "Restart Viewer" restarts the collector in background with 0 windows open
        const beforeRestart = await inspectLiveTray(electronApp)
        const previousGeneration = beforeRestart.collectorGeneration
        assert.ok(
          previousGeneration !== null &&
            previousGeneration > 0 &&
            beforeRestart.collectorPid !== null &&
            beforeRestart.collectorPid > 0
        )
        await clickLiveTrayMenuItem(electronApp, 'tray-restart-viewer')

        await expect
          .poll(
            async () => {
              const snap = await inspectLiveTray(electronApp)
              return {
                hasTray: snap.hasTray,
                isDestroyed: snap.isDestroyed,
                restarted:
                  snap.collectorGeneration === previousGeneration + 1 &&
                  snap.collectorPid !== null &&
                  snap.collectorPid > 0,
                items: snap.items,
              }
            },
            { timeout: 35_000 }
          )
          .toEqual({
            hasTray: true,
            isDestroyed: false,
            restarted: true,
            items: EXPECTED_READY_TRAY_ITEMS,
          })

        assert.equal(electronApp.windows().length, 0)
        assert.equal(
          await electronApp.evaluate(
            ({ BrowserWindow }) => BrowserWindow.getAllWindows().length
          ),
          0
        )
        assert.equal(await fetchEffectiveOpenBrowser(), false)

        // Collector accepts OTLP metrics after the background restart
        await postFixtureRequest(httpPort, fixtureDir, metricsRequest)
        await expect
          .poll(queryCounts, { timeout: 15_000 })
          .toEqual([
            manifest.storedCounts.spans,
            manifest.storedCounts.logs,
            manifest.storedCounts.datapoints,
          ])
      }

      // Real tray menu "Quit" exits Electron cleanly with exit code 0
      const exitPromise = once(electronApp.process(), 'exit', {
        signal: AbortSignal.timeout(20_000),
      }) as Promise<[number | null, NodeJS.Signals | null]>
      const appClosePromise = electronApp.waitForEvent('close', {
        timeout: 20_000,
      })
      const [[exitCode, exitSignal]] = await Promise.all([
        exitPromise,
        appClosePromise,
        clickLiveTrayMenuItem(electronApp, 'tray-quit'),
      ])
      exitedViaTrayQuit = true
      assert.equal(exitCode, 0)
      assert.equal(exitSignal, null)
    } catch (err) {
      console.error(getDiagnostics())
      throw err
    } finally {
      if (!exitedViaTrayQuit) {
        await electronApp.close()
      }
    }

    for (const port of [uiPort, httpPort, grpcPort]) {
      const probe = net.createServer()
      probe.listen(port, '127.0.0.1')
      await once(probe, 'listening')
      await new Promise<void>(resolve => {
        probe.close(() => resolve())
      })
    }
  } finally {
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
}

test('packaged desktop app runs real tray lifecycle across background startup, window-all-closed survival, background restart, and tray quit', async () => {
  await runBackgroundStartupCase({
    settingsOpenBrowser: false,
    extraLaunchArgs: [],
    exerciseFullTrayLifecycle: false,
  })
  await runBackgroundStartupCase({
    settingsOpenBrowser: true,
    extraLaunchArgs: ['--open-browser=false'],
    exerciseFullTrayLifecycle: true,
  })
})

async function assertPortsReleased(
  ports: ReadonlyArray<number>
): Promise<void> {
  for (const port of ports) {
    const probe = net.createServer()
    probe.listen(port, '127.0.0.1')
    await once(probe, 'listening')
    await new Promise<void>(resolve => {
      probe.close(() => resolve())
    })
  }
}

async function runNoTrayHostFallbackCase(): Promise<void> {
  const { electronExecutable } = resolvePackagedPaths()
  const [uiPort, httpPort, grpcPort] = await reservePorts(3)
  assert.ok(uiPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-no-tray-')
  )
  try {
    const env = buildIsolatedEnv(sandboxRoot)
    if (process.platform === 'linux') {
      env['OTEL_DESKTOP_LINUX_TRAY_HOST'] = '0'
    } else {
      env['OTEL_DESKTOP_DISABLE_TRAY'] = '1'
    }
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: uiPort,
          httpPort,
          grpcPort,
          openBrowser: false,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [`--user-data-dir=${electronUserData}`]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })
    const getDiagnostics = captureElectronDiagnostics(electronApp)

    let exitedOnClose = false
    try {
      const uiOrigin = `http://127.0.0.1:${uiPort}`
      if (process.platform === 'darwin') {
        const settingsUrl = `${uiOrigin}/api/settings`
        const fetchEffectiveOpenBrowser = async (): Promise<boolean | null> => {
          try {
            const res = await fetch(settingsUrl)
            if (!res.ok) {
              return null
            }
            const body = (await res.json()) as {
              effective?: { openBrowser?: boolean }
            }
            return body.effective?.openBrowser ?? null
          } catch {
            return null
          }
        }
        await expect
          .poll(fetchEffectiveOpenBrowser, { timeout: 35_000 })
          .toBe(false)
        await expect
          .poll(
            async () => {
              const snap = await inspectLiveTray(electronApp)
              return {
                hasTray: snap.hasTray,
                hasActiveTray: snap.hasActiveTray,
                isDestroyed: snap.isDestroyed,
                hasContextMenu: snap.hasContextMenu,
                hasPid: snap.collectorPid !== null && snap.collectorPid > 0,
              }
            },
            { timeout: 15_000 }
          )
          .toEqual({
            hasTray: false,
            hasActiveTray: false,
            isDestroyed: true,
            hasContextMenu: false,
            hasPid: true,
          })
        assert.equal(electronApp.windows().length, 0)
        assert.equal(
          await electronApp.evaluate(
            ({ BrowserWindow }) => BrowserWindow.getAllWindows().length
          ),
          0
        )
      } else {
        const viewerPage = await electronApp.firstWindow({ timeout: 35_000 })
        await viewerPage.locator('main').waitFor({ timeout: 15_000 })
        assert.equal(new URL(viewerPage.url()).origin, uiOrigin)
        const snap = await inspectLiveTray(electronApp)
        assert.equal(snap.hasTray, false)
        assert.equal(snap.hasActiveTray, false)
        assert.equal(snap.isDestroyed, true)
        assert.equal(snap.hasContextMenu, false)

        const exitPromise = once(electronApp.process(), 'exit', {
          signal: AbortSignal.timeout(20_000),
        }) as Promise<[number | null, NodeJS.Signals | null]>
        const appClosePromise = electronApp.waitForEvent('close', {
          timeout: 20_000,
        })
        const [[exitCode, exitSignal]] = await Promise.all([
          exitPromise,
          appClosePromise,
          viewerPage.close(),
        ])
        exitedOnClose = true
        assert.equal(exitCode, 0)
        assert.equal(exitSignal, null)
      }
    } catch (err) {
      console.error(getDiagnostics())
      throw err
    } finally {
      if (!exitedOnClose) {
        await electronApp.close()
      }
    }

    await assertPortsReleased([uiPort, httpPort, grpcPort])
  } finally {
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
}

async function runLinuxTrayHostLostMidSessionCase(): Promise<void> {
  const { electronExecutable } = resolvePackagedPaths()
  const [uiPort, httpPort, grpcPort] = await reservePorts(3)
  assert.ok(uiPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-tray-lost-')
  )
  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: uiPort,
          httpPort,
          grpcPort,
          openBrowser: false,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [`--user-data-dir=${electronUserData}`]
    if (process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })
    const getDiagnostics = captureElectronDiagnostics(electronApp)

    let exitedOnClose = false
    try {
      const uiOrigin = `http://127.0.0.1:${uiPort}`
      await expect
        .poll(
          async () => {
            const snap = await inspectLiveTray(electronApp)
            return {
              hasTray: snap.hasTray,
              hasActiveTray: snap.hasActiveTray,
              isDestroyed: snap.isDestroyed,
              hasContextMenu: snap.hasContextMenu,
              hasPid: snap.collectorPid !== null && snap.collectorPid > 0,
            }
          },
          { timeout: 35_000 }
        )
        .toEqual({
          hasTray: true,
          hasActiveTray: true,
          isDestroyed: false,
          hasContextMenu: true,
          hasPid: true,
        })

      const openedWindowPromise = electronApp.waitForEvent('window', {
        timeout: 20_000,
      })
      await clickLiveTrayMenuItem(electronApp, 'tray-open-window')
      const viewerPage = await openedWindowPromise
      await viewerPage.locator('main').waitFor({ timeout: 15_000 })
      assert.equal(new URL(viewerPage.url()).origin, uiOrigin)

      await electronApp.evaluate(() => {
        process.env['OTEL_DESKTOP_LINUX_TRAY_HOST'] = '0'
      })
      const afterHostLoss = await inspectLiveTray(electronApp)
      assert.equal(afterHostLoss.hasActiveTray, false)

      const exitPromise = once(electronApp.process(), 'exit', {
        signal: AbortSignal.timeout(20_000),
      }) as Promise<[number | null, NodeJS.Signals | null]>
      const appClosePromise = electronApp.waitForEvent('close', {
        timeout: 20_000,
      })
      const [[exitCode, exitSignal]] = await Promise.all([
        exitPromise,
        appClosePromise,
        viewerPage.close(),
      ])
      exitedOnClose = true
      assert.equal(exitCode, 0)
      assert.equal(exitSignal, null)
    } catch (err) {
      console.error(getDiagnostics())
      throw err
    } finally {
      if (!exitedOnClose) {
        await electronApp.close()
      }
    }

    await assertPortsReleased([uiPort, httpPort, grpcPort])
  } finally {
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
}

test('packaged desktop app avoids stranding when no tray host is available', async () => {
  await runNoTrayHostFallbackCase()
  if (process.platform === 'linux') {
    await runLinuxTrayHostLostMidSessionCase()
  }
})

test('packaged desktop app lets --open-browser=true override saved openBrowser false', async () => {
  const { electronExecutable } = resolvePackagedPaths()
  const [uiPort, httpPort, grpcPort] = await reservePorts(3)
  assert.ok(uiPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-open-override-')
  )
  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    await writeFile(
      path.join(settingsDir, 'settings.json'),
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: uiPort,
          httpPort,
          grpcPort,
          openBrowser: false,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [
      `--user-data-dir=${electronUserData}`,
      '--open-browser=true',
    ]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })
    const getDiagnostics = captureElectronDiagnostics(electronApp)

    try {
      const uiOrigin = `http://127.0.0.1:${uiPort}`
      const page = await electronApp.firstWindow({ timeout: 35_000 })
      await page.locator('main').waitFor({ timeout: 15_000 })
      assert.equal(new URL(page.url()).origin, uiOrigin)

      const settingsRes = await fetch(`${uiOrigin}/api/settings`)
      assert.equal(settingsRes.status, 200)
      const settingsBody = (await settingsRes.json()) as {
        effective?: { openBrowser?: boolean }
      }
      assert.equal(settingsBody.effective?.openBrowser, true)

      await electronApp.evaluate(({ Menu }) => {
        const item = Menu.getApplicationMenu()?.getMenuItemById('open-settings')
        item?.click(item, undefined, {})
      })
      const dialogLoc = page.getByRole('dialog', { name: 'Settings' })
      await dialogLoc.waitFor({ state: 'visible', timeout: 15_000 })
      await dialogLoc.getByRole('tab', { name: 'Startup' }).click()
      const startupToggle = dialogLoc.getByRole('checkbox', {
        name: 'Open window on startup',
      })
      await expect(startupToggle).toBeVisible()
      await expect(startupToggle).not.toBeChecked()
      await expect(dialogLoc.getByText('currently: On (flag)')).toBeVisible()
    } catch (err) {
      console.error(getDiagnostics())
      throw err
    } finally {
      await electronApp.close()
    }

    await assertPortsReleased([uiPort, httpPort, grpcPort])
  } finally {
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
})

test('packaged desktop app stays alive when recovery window closes mid-load and reopens it from tray', async () => {
  const { electronExecutable } = resolvePackagedPaths()
  const [uiPort, busyPort, httpPort, grpcPort] = await reservePorts(4)
  assert.ok(uiPort && busyPort && httpPort && grpcPort)

  const sandboxRoot = await mkdtemp(
    path.join(os.tmpdir(), 'otel-desktop-recovery-close-')
  )
  const blocker = net.createServer()
  blocker.listen(busyPort, '127.0.0.1')
  await once(blocker, 'listening')

  try {
    const env = buildIsolatedEnv(sandboxRoot)
    const appDataDir = resolveIsolatedAppDataDir(sandboxRoot)
    const settingsDir = path.join(appDataDir, 'settings')
    await mkdir(
      path.join(sandboxRoot, 'home', 'Library', 'Application Support'),
      { recursive: true, mode: 0o700 }
    )
    await mkdir(appDataDir, { recursive: true, mode: 0o700 })
    await mkdir(settingsDir, { recursive: true, mode: 0o700 })

    const settingsFile = path.join(settingsDir, 'settings.json')
    await writeFile(
      settingsFile,
      JSON.stringify(
        {
          host: '127.0.0.1',
          browserPort: uiPort,
          httpPort,
          grpcPort,
          openBrowser: false,
        },
        null,
        2
      ),
      { mode: 0o600 }
    )

    const electronUserData = path.join(sandboxRoot, 'electron-user-data')
    const launchArgs = [`--user-data-dir=${electronUserData}`]
    if (process.platform === 'linux' && process.env['CI'] === 'true') {
      launchArgs.push('--no-sandbox')
    }

    const electronApp = await _electron.launch({
      executablePath: electronExecutable,
      args: launchArgs,
      env,
    })
    const getDiagnostics = captureElectronDiagnostics(electronApp)

    try {
      await expect
        .poll(
          async () => {
            const snap = await inspectLiveTray(electronApp)
            return {
              collectorStatus: snap.collectorStatus,
              hasTray: snap.hasTray,
            }
          },
          { timeout: 35_000 }
        )
        .toEqual({ collectorStatus: 'running', hasTray: true })

      await electronApp.evaluate(({ app }) => {
        const rejections: string[] = []
        ;(globalThis as Record<string, unknown>)['__recoveryCloseRejections'] =
          rejections
        ;(globalThis as Record<string, unknown>)['__recoveryClosedMidLoad'] =
          false
        process.on('unhandledRejection', reason => {
          rejections.push(
            reason instanceof Error ? reason.message : String(reason)
          )
        })
        app.once(
          'browser-window-created',
          (
            _event: unknown,
            win: {
              isDestroyed: () => boolean
              close: () => void
              webContents: {
                once: (event: string, listener: () => void) => void
              }
            }
          ) => {
            let closed = false
            win.webContents.once('did-start-loading', () => {
              if (!closed && !win.isDestroyed()) {
                closed = true
                ;(globalThis as Record<string, unknown>)[
                  '__recoveryClosedMidLoad'
                ] = true
                win.close()
              }
            })
          }
        )
      })

      await writeFile(
        settingsFile,
        JSON.stringify(
          {
            host: '127.0.0.1',
            browserPort: busyPort,
            httpPort,
            grpcPort,
            openBrowser: false,
          },
          null,
          2
        ),
        { mode: 0o600 }
      )

      await clickLiveTrayMenuItem(electronApp, 'tray-restart-viewer')

      await expect
        .poll(
          async () => {
            const snap = await inspectLiveTray(electronApp)
            const closedMidLoad = await electronApp.evaluate(() =>
              Boolean(
                (globalThis as Record<string, unknown>)[
                  '__recoveryClosedMidLoad'
                ]
              )
            )
            return {
              collectorStatus: snap.collectorStatus,
              closedMidLoad,
              windowCount: electronApp.windows().length,
            }
          },
          { timeout: 35_000 }
        )
        .toEqual({
          collectorStatus: 'failed',
          closedMidLoad: true,
          windowCount: 0,
        })

      await new Promise<void>(resolve => setTimeout(resolve, 100))
      assert.equal(electronApp.process().exitCode, null)
      const rejections = await electronApp.evaluate(
        () =>
          ((globalThis as Record<string, unknown>)[
            '__recoveryCloseRejections'
          ] as string[] | undefined) ?? []
      )
      assert.deepEqual(rejections, [])

      const reopenedRecoveryPromise = electronApp.waitForEvent('window', {
        timeout: 20_000,
      })
      await clickLiveTrayMenuItem(electronApp, 'tray-open-window')
      const recoveryPage = await reopenedRecoveryPromise
      await expect(
        recoveryPage.getByRole('heading', {
          name: 'Could not start OTel Desktop Viewer',
        })
      ).toBeVisible({ timeout: 15_000 })
      await expect(recoveryPage.getByRole('alert')).toContainText(
        `Port ${busyPort} is already in use.`,
        { timeout: 15_000 }
      )
    } catch (err) {
      console.error(getDiagnostics())
      throw err
    } finally {
      await electronApp.close()
    }

    await assertPortsReleased([uiPort, httpPort, grpcPort])
  } finally {
    await new Promise<void>(resolve => {
      blocker.close(() => resolve())
    })
    await rm(sandboxRoot, {
      recursive: true,
      force: true,
      maxRetries: 5,
      retryDelay: 200,
    })
  }
})
