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

async function runBackgroundStartupCase(options: {
  settingsOpenBrowser: boolean
  extraLaunchArgs: ReadonlyArray<string>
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

    try {
      const settingsUrl = `http://127.0.0.1:${uiPort}/api/settings`
      await expect
        .poll(
          async () => {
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
          },
          { timeout: 35_000 }
        )
        .toBe(false)

      // No window should open during background startup
      assert.equal(electronApp.windows().length, 0)

      // Packaged tray icons load cleanly from app.asar
      const trayIconCheck = await electronApp.evaluate(
        ({ app, nativeImage }) => {
          const fs = process.getBuiltinModule('node:fs')
          const pathMod = process.getBuiltinModule('node:path')
          const outDir = pathMod.join(app.getAppPath(), 'out')
          const icon = nativeImage.createEmpty()
          icon.addRepresentation({
            scaleFactor: 1.0,
            buffer: fs.readFileSync(pathMod.join(outDir, 'tray-icon.png')),
          })
          icon.addRepresentation({
            scaleFactor: 2.0,
            buffer: fs.readFileSync(pathMod.join(outDir, 'tray-icon@2x.png')),
          })
          icon.addRepresentation({
            scaleFactor: 3.0,
            buffer: fs.readFileSync(pathMod.join(outDir, 'tray-icon@3x.png')),
          })
          return {
            isEmpty: icon.isEmpty(),
            size: icon.getSize(),
            scaleFactors: icon.getScaleFactors(),
          }
        }
      )
      assert.equal(trayIconCheck.isEmpty, false)
      assert.deepEqual(trayIconCheck.size, { width: 16, height: 16 })
      if (process.platform === 'darwin') {
        assert.deepEqual(trayIconCheck.scaleFactors, [1, 2, 3])
      }

      // Collector still ingests OTLP data while running with zero windows
      const fixtureDir = path.join(repoRoot, 'testdata', 'otlp', 'small')
      const manifest = JSON.parse(
        await readFile(path.join(fixtureDir, 'manifest.json'), 'utf8')
      ) as FixtureManifest
      const [firstRequest] = manifest.requests
      assert.ok(firstRequest)
      const payload = await readFile(
        path.join(fixtureDir, firstRequest.file),
        'utf8'
      )
      const ingestRes: Response = await fetch(
        `http://127.0.0.1:${httpPort}/v1/${firstRequest.signal}`,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: payload,
        }
      )
      assert.equal(ingestRes.status, 200)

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

      // Triggering open-settings from a cold closed state opens the window and displays Settings
      const windowPromise = electronApp.waitForEvent('window', {
        timeout: 20_000,
      })
      await electronApp.evaluate(({ Menu }) => {
        const item = Menu.getApplicationMenu()?.getMenuItemById('open-settings')
        item?.click(item, undefined, {})
      })
      const page = await windowPromise
      const dialogLoc = page.getByRole('dialog', { name: 'Settings' })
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
    } finally {
      await electronApp.close()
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

test('packaged desktop app stays in background when openBrowser is false in settings.json or overridden via --open-browser=false', async () => {
  await runBackgroundStartupCase({
    settingsOpenBrowser: false,
    extraLaunchArgs: [],
  })
  await runBackgroundStartupCase({
    settingsOpenBrowser: true,
    extraLaunchArgs: ['--open-browser=false'],
  })
})
