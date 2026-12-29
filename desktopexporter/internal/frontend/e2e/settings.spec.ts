import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'
import type { DesktopMenuAction } from '../src/services/desktop-bridge'
import type { SavedSettings, SettingsSnapshot } from '../src/types/api-types'

const DEFAULTS = {
  host: 'localhost',
  httpPort: 4318,
  grpcPort: 4317,
  browserPort: 8000,
  openBrowser: true,
  dbMaxSize: '2GB',
  dbMaxMemory: '2GB',
  selfTelemetryEndpoint: '',
  blockedKeyPatterns: [] as string[],
  blockedValues: [] as string[],
}

const EMPTY_STATS = {
  storage: { sizeBytes: 0, maxSizeBytes: 0 },
  traces: {
    traceCount: 0,
    spanCount: 0,
    serviceCount: 0,
    errorCount: 0,
    lastReceived: null,
  },
  logs: { logCount: 0, errorCount: 0, lastReceived: null },
  metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
  rejections: [],
}

async function routeEmptyTelemetry(page: Parameters<typeof routeTelemetry>[0]) {
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON() as {
      id: number
      method: string
    }
    const result =
      method === 'getStats'
        ? EMPTY_STATS
        : method === 'getServiceCount'
          ? 0
          : method === 'discoverTelemetry'
            ? { rows: [], truncated: false }
            : []
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
}

async function expectTooltipInsideContainer(
  button: ReturnType<Parameters<typeof routeTelemetry>[0]['locator']>,
  containerSelector: string
) {
  await button.hover()
  await expect
    .poll(() => button.evaluate(el => getComputedStyle(el, '::before').opacity))
    .toBe('1')

  const box = await button.evaluate((el, selector) => {
    const rect = el.getBoundingClientRect()
    const tip = getComputedStyle(el, '::before')
    const matrix = new DOMMatrixReadOnly(
      tip.transform === 'none' ? undefined : tip.transform
    )
    const parsePx = (value: string) => Number.parseFloat(value) || 0
    const width = parsePx(tip.width)
    const height = parsePx(tip.height)
    const leftOffset =
      tip.left !== 'auto'
        ? parsePx(tip.left)
        : tip.right !== 'auto'
          ? rect.width - parsePx(tip.right) - width
          : 0
    const topOffset =
      tip.top !== 'auto'
        ? parsePx(tip.top)
        : tip.bottom !== 'auto'
          ? rect.height - parsePx(tip.bottom) - height
          : 0
    const left = rect.left + leftOffset + matrix.m41
    const top = rect.top + topOffset + matrix.m42
    const container = el.closest(selector)?.getBoundingClientRect()
    if (!container) {
      throw new Error(`Missing tooltip container ${selector}`)
    }
    return {
      left,
      top,
      right: left + width,
      bottom: top + height,
      containerLeft: container.left,
      containerTop: container.top,
      containerRight: container.right,
      containerBottom: container.bottom,
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
    }
  }, containerSelector)

  expect(box.left).toBeGreaterThanOrEqual(box.containerLeft - 0.5)
  expect(box.right).toBeLessThanOrEqual(box.containerRight + 0.5)
  expect(box.top).toBeGreaterThanOrEqual(box.containerTop - 0.5)
  expect(box.bottom).toBeLessThanOrEqual(box.containerBottom + 0.5)
  expect(box.left).toBeGreaterThanOrEqual(0)
  expect(box.right).toBeLessThanOrEqual(box.viewportWidth)
  expect(box.top).toBeGreaterThanOrEqual(0)
  expect(box.bottom).toBeLessThanOrEqual(box.viewportHeight)
}

test('edits, saves, resets, discloses help, and passes accessibility checks on Settings dialog', async ({
  page,
}) => {
  let saved: SavedSettings = {}
  const makeSnapshot = (): SettingsSnapshot => {
    const fields = [
      'browserPort',
      'dbMaxSize',
      'dbMaxMemory',
      'host',
      'httpPort',
      'grpcPort',
      'openBrowser',
      'selfTelemetryEndpoint',
    ] as const
    const changed = fields.filter(field => {
      const value = saved[field]
      return value !== undefined && value !== null && value !== DEFAULTS[field]
    })
    return {
      effective: {
        ...DEFAULTS,
        httpPort: 5318,
        blockedKeyPatterns: saved.blockedKeyPatterns ?? [],
        blockedValues: saved.blockedValues ?? [],
      },
      saved,
      defaults: { ...DEFAULTS },
      sources: {
        host: 'default',
        httpPort: 'flag',
        grpcPort: 'default',
        browserPort: 'default',
        openBrowser: 'default',
        dbMaxSize: 'default',
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: saved.blockedKeyPatterns?.length
          ? 'file'
          : 'default',
        blockedValues: saved.blockedValues?.length ? 'file' : 'default',
      },
      restartRequired: changed.length > 0,
      restartRequiredFields: changed,
    }
  }

  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 5318 } })
  )
  await page.route('**/api/settings', async route => {
    if (route.request().method() === 'PUT') {
      saved = route.request().postDataJSON() as SavedSettings
    }
    await route.fulfill({ json: makeSnapshot() })
  })
  await routeEmptyTelemetry(page)

  await page.goto('/?time=all')

  const trigger = page.getByRole('button', { name: 'Settings' })
  await trigger.click()

  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('tab')).toHaveCount(3)
  await expect(dialog.getByRole('tab', { name: 'Startup' })).toHaveAttribute(
    'aria-selected',
    'true'
  )

  const flagBadge = 'currently: 5318 (flag)'
  const httpHelpText = 'Receives OTLP telemetry over HTTP.'
  await expect(dialog.getByText(flagBadge)).toBeVisible()
  await expect(dialog.getByText(httpHelpText)).toBeHidden()
  await expect(
    dialog.getByRole('button', { name: 'About Open browser on startup' })
  ).toHaveCount(0)
  await expect(
    dialog.getByRole('button', { name: 'About Viewer telemetry' })
  ).toHaveCount(0)

  const surfaceBg = await dialog.evaluate(el => ({
    dialog: getComputedStyle(el).backgroundColor,
    header: getComputedStyle(el.querySelector('.pane-header')!).backgroundColor,
  }))
  expect(surfaceBg.header).toBe(surfaceBg.dialog)

  // Keyboard Tab moves from OTLP HTTP port input directly to its pure ? button.
  const httpPortInput = dialog.getByRole('textbox', { name: 'OTLP HTTP port' })
  await httpPortInput.focus()
  await page.keyboard.press('Tab')
  const httpHelpBtn = dialog.getByRole('button', {
    name: 'About OTLP HTTP port',
  })
  await expect(httpHelpBtn).toBeFocused()
  await page.keyboard.press('Space')
  await expect(httpHelpBtn).toHaveAttribute('aria-expanded', 'true')
  await expect(dialog.getByText(httpHelpText)).toBeVisible()
  await dialog.getByText(httpHelpText).click()
  await expect(dialog.getByText(httpHelpText)).toBeVisible()

  // Accessibility scan in light mode with running value badge and help card visible.
  const lightResults = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(lightResults.violations).toEqual([])

  // Escape closes the disclosure row first without closing the dialog.
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()
  await expect(httpHelpBtn).toHaveAttribute('aria-expanded', 'false')
  await expect(dialog.getByText(httpHelpText)).toBeHidden()

  // Clean dialog has zero Discard, Apply, or Reset buttons and fills control width 100%.
  await expect(dialog.getByRole('button', { name: /^Discard / })).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: /^Apply/ })).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: 'Reset' })).toHaveCount(0)
  await expect(dialog.locator('.settings-dialog__footer')).toHaveCount(0)

  const cleanWidthCheck = await dialog
    .locator('[data-field-row="host"] .settings-row__control')
    .evaluate(control => {
      const surface = control.querySelector('.input-surface')!
      return {
        controlWidth: control.getBoundingClientRect().width,
        surfaceWidth: surface.getBoundingClientRect().width,
      }
    })
  expect(cleanWidthCheck.surfaceWidth).toBeCloseTo(
    cleanWidthCheck.controlWidth,
    1
  )

  // Clean-equivalent whitespace hides actions and normalizes on blur.
  const hostInput = dialog.getByRole('textbox', { name: 'Host' })
  await hostInput.fill('  localhost  ')
  await expect(dialog.getByRole('button', { name: 'Apply Host' })).toHaveCount(
    0
  )
  await hostInput.press('Tab')
  await expect(hostInput).toHaveValue('localhost')

  // Port collision error callout card passes Axe in light mode and disables only that row's Apply.
  const browserPortInput = dialog.getByRole('textbox', {
    name: 'Browser UI port',
  })
  await browserPortInput.fill('4318')
  await expect(
    dialog.getByText('Already used by OTLP HTTP port.')
  ).toBeVisible()
  await expect(
    dialog.getByRole('button', { name: 'Discard Browser UI port changes' })
  ).toBeEnabled()
  await expect(
    dialog.getByRole('button', { name: 'Apply Browser UI port' })
  ).toBeDisabled()
  const lightErrorResults = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(lightErrorResults.violations).toEqual([])

  // Editing back to baseline hides Discard and Apply immediately without clicking.
  await browserPortInput.fill('8000')
  await expect(
    dialog.getByRole('button', { name: 'Apply Browser UI port' })
  ).toHaveCount(0)

  await dialog.getByRole('button', { name: 'About Host' }).press('Space')
  await expect(
    dialog.getByText('Bind address for the web UI and OTLP receivers.')
  ).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()

  await browserPortInput.fill('8085')
  const storageLimitInput = dialog.getByRole('textbox', {
    name: 'Storage limit',
  })
  const memoryLimitInput = dialog.getByRole('textbox', {
    name: 'Memory limit',
  })

  // Storage limit allows 0 (unlimited), while Memory limit rejects 0 below 128MB.
  await storageLimitInput.fill('0')
  await memoryLimitInput.fill('0')
  await expect(dialog.getByText('Minimum memory limit is 128MB.')).toBeVisible()
  await expect(
    dialog.getByText('Enter a whole number (like 2), or 0 for no limit.')
  ).toHaveCount(0)
  await expect(
    dialog.getByRole('button', { name: 'Discard Memory limit changes' })
  ).toBeEnabled()
  await expect(
    dialog.getByRole('button', { name: 'Apply Memory limit' })
  ).toBeDisabled()

  // Escape inside dirty Memory limit discards only Memory limit without closing Settings or clearing siblings.
  await memoryLimitInput.focus()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeVisible()
  await expect(memoryLimitInput).toHaveValue('2')
  await expect(storageLimitInput).toHaveValue('0')
  await expect(browserPortInput).toHaveValue('8085')

  await storageLimitInput.fill('512')
  await dialog
    .getByLabel('Storage limit unit', { exact: true })
    .selectOption('MB')

  // Top-row and sibling tooltips never clip inside .settings-dialog__body or viewport.
  await hostInput.fill('127.0.0.1')
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Discard Host changes' }),
    '.settings-dialog__body'
  )
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Host' }),
    '.settings-dialog__body'
  )
  await dialog.getByRole('button', { name: 'Discard Host changes' }).click()

  // Applying Storage limit via Enter persists only Storage limit while preserving dirty Browser UI port.
  await storageLimitInput.focus()
  await storageLimitInput.press('Enter')
  await expect(dialog.getByText('Saved · restart to apply')).toBeVisible()
  expect(saved).toEqual({ dbMaxSize: '512MB' })
  await expect(browserPortInput).toHaveValue('8085')
  await expect(
    dialog.getByRole('button', { name: 'Apply Browser UI port' })
  ).toBeEnabled()

  // Open browser checkbox inline actions align flush right with text inputs above and clear clean width.
  const openBrowserBox = dialog.getByRole('checkbox', {
    name: 'Open browser on startup',
  })
  await openBrowserBox.uncheck()
  const rightAlign = await dialog.evaluate(() => {
    const portControl = document
      .querySelector('[data-field-row="browserPort"] .settings-row__control')!
      .getBoundingClientRect()
    const checkControl = document
      .querySelector('[data-field-row="openBrowser"] .settings-row__control')!
      .getBoundingClientRect()
    return { portRight: portControl.right, checkRight: checkControl.right }
  })
  expect(
    Math.abs(rightAlign.checkRight - rightAlign.portRight)
  ).toBeLessThanOrEqual(1)
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Open browser on startup' }),
    '.settings-dialog__body'
  )
  await dialog
    .getByRole('button', { name: 'Discard Open browser on startup changes' })
    .click()
  await expect(openBrowserBox).toBeChecked()

  await dialog.getByRole('button', { name: 'Apply Browser UI port' }).click()
  await expect(
    dialog.getByRole('button', { name: 'Apply Browser UI port' })
  ).toHaveCount(0)
  expect(saved).toEqual({ dbMaxSize: '512MB', browserPort: 8085 })

  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(
    page.getByRole('button', { name: 'Settings (restart required)' })
  ).toBeVisible()

  // Switch theme to dark mode via Appearance and verify Axe + pending restart note on reopened dialog.
  await page
    .getByRole('button', { name: 'Settings (restart required)' })
    .click()
  await expect(dialog).toBeVisible()
  await dialog.getByRole('tab', { name: 'Appearance' }).click()
  await dialog.getByRole('radio', { name: 'Night', exact: true }).click()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await page
    .getByRole('button', { name: 'Settings (restart required)' })
    .click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByText('Saved · restart to apply')).toHaveCount(0)
  await expect(dialog.getByText('Restart to apply')).toBeVisible()
  await expect(dialog.getByText('currently: 8000')).toBeVisible()
  await expect(dialog.getByText('currently: 2GB')).toBeVisible()

  const browserHelpBtn = dialog.getByRole('button', {
    name: 'About Browser UI port',
  })
  await expect(browserHelpBtn).toHaveCSS('opacity', '0')
  await expect(httpHelpBtn).toHaveCSS('opacity', '0')
  await browserHelpBtn.press('Space')
  await expect(
    dialog.getByText('Serves the web UI and viewer API.')
  ).toBeVisible()

  const darkResults = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(darkResults.violations).toEqual([])

  await page.keyboard.press('Escape')
  await expect(browserHelpBtn).toHaveAttribute('aria-expanded', 'false')

  // Reset persists defaults immediately without requiring a separate Apply button.
  await dialog.getByRole('button', { name: 'Reset' }).click()
  await expect(dialog.getByText('Settings saved.')).toBeVisible()
  expect(saved).toEqual({})
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('button', { name: 'Settings' })).toBeVisible()

  // Checking Viewer telemetry lets Collector endpoint own Discard/Apply, and bottom tooltips never clip.
  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(dialog).toBeVisible()
  const telemetryCheckbox = dialog.getByRole('checkbox', {
    name: 'Viewer telemetry',
  })
  await telemetryCheckbox.check()
  const endpointInput = dialog.getByRole('textbox', {
    name: 'Collector endpoint',
  })
  await expect(endpointInput).toBeVisible()
  await expect(dialog.getByRole('alert')).toHaveCount(0)
  await expect(
    dialog.getByRole('button', { name: 'Apply Viewer telemetry' })
  ).toHaveCount(0)
  await expect(
    dialog.getByRole('button', { name: 'Discard Collector endpoint changes' })
  ).toBeEnabled()
  await expect(
    dialog.getByRole('button', { name: 'Apply Collector endpoint' })
  ).toBeDisabled()
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Discard Collector endpoint changes' }),
    '.settings-dialog__body'
  )
  await endpointInput.focus()
  await page.keyboard.press('Tab')
  await expect(dialog.getByRole('alert')).toHaveText(
    'Enter a host:port (like localhost:4327) or http(s) URL.'
  )
  const darkErrorResults = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(darkErrorResults.violations).toEqual([])

  // Save valid endpoint, then uncheck Viewer telemetry to verify checkbox-row Discard/Apply and zero clipping.
  await endpointInput.fill('localhost:4327')
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Collector endpoint' }),
    '.settings-dialog__body'
  )
  await dialog.getByRole('button', { name: 'Apply Collector endpoint' }).click()
  await expect(
    dialog.getByRole('button', { name: 'Apply Collector endpoint' })
  ).toHaveCount(0)
  expect(saved).toEqual({ selfTelemetryEndpoint: 'localhost:4327' })

  await telemetryCheckbox.uncheck()
  await expect(endpointInput).toHaveCount(0)
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Viewer telemetry' }),
    '.settings-dialog__body'
  )
  await dialog.getByRole('button', { name: 'Apply Viewer telemetry' }).click()
  await expect(
    dialog.getByRole('button', { name: 'Apply Viewer telemetry' })
  ).toHaveCount(0)
  expect(saved).toEqual({})

  // Remaining Startup fields (OTLP HTTP port and OTLP gRPC port) support inline Apply too.
  const grpcInput = dialog.getByRole('textbox', { name: 'OTLP gRPC port' })
  await grpcInput.fill('5317')
  await grpcInput.press('Enter')
  await expect(
    dialog.getByRole('button', { name: 'Apply OTLP gRPC port' })
  ).toHaveCount(0)
  expect(saved).toEqual({ grpcPort: 5317 })
  await httpPortInput.fill('6318')
  await dialog.getByRole('button', { name: 'Apply OTLP HTTP port' }).click()
  await expect(
    dialog.getByRole('button', { name: 'Apply OTLP HTTP port' })
  ).toHaveCount(0)
  expect(saved).toEqual({ grpcPort: 5317, httpPort: 6318 })

  // Redaction tab supports independent per-field multiline commit, full-width textarea, and unclipped tooltips.
  await dialog.getByRole('tab', { name: 'Redaction' }).click()
  const keyPatternsInput = dialog.getByRole('textbox', {
    name: 'Blocked key patterns',
  })
  const valuePatternsInput = dialog.getByRole('textbox', {
    name: 'Blocked value patterns',
  })
  await keyPatternsInput.fill('(?i)^customer_id$')
  await valuePatternsInput.fill('/Users/moya')
  await valuePatternsInput.press('Enter')
  await expect(valuePatternsInput).toHaveValue('/Users/moya\n')
  const redactionSurfaceWidth = await dialog
    .locator('[data-field-row="blockedKeyPatterns"]')
    .evaluate(row => {
      const box = row.getBoundingClientRect()
      const surface = row
        .querySelector('.settings-textarea-surface')!
        .getBoundingClientRect()
      return { rowWidth: box.width, surfaceWidth: surface.width }
    })
  expect(redactionSurfaceWidth.surfaceWidth).toBeCloseTo(
    redactionSurfaceWidth.rowWidth,
    1
  )
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Blocked key patterns' }),
    '.settings-dialog__body'
  )
  await expectTooltipInsideContainer(
    dialog.getByRole('button', { name: 'Apply Blocked value patterns' }),
    '.settings-dialog__body'
  )
  await dialog
    .getByRole('button', { name: 'Apply Blocked key patterns' })
    .click()
  await expect(
    dialog.getByRole('button', { name: 'Apply Blocked key patterns' })
  ).toHaveCount(0)
  expect(saved).toEqual({
    grpcPort: 5317,
    httpPort: 6318,
    blockedKeyPatterns: ['(?i)^customer_id$'],
  })
  await expect(valuePatternsInput).toHaveValue('/Users/moya\n')
  await valuePatternsInput.focus()
  await page.keyboard.press('Control+Enter')
  await expect(
    dialog.getByRole('button', { name: 'Apply Blocked value patterns' })
  ).toHaveCount(0)
  expect(saved).toEqual({
    grpcPort: 5317,
    httpPort: 6318,
    blockedKeyPatterns: ['(?i)^customer_id$'],
    blockedValues: ['/Users/moya'],
  })
  await dialog.getByRole('button', { name: 'Reset' }).click()
  await expect(dialog.getByRole('button', { name: 'Reset' })).toHaveCount(0)
  expect(saved).toEqual({ grpcPort: 5317, httpPort: 6318 })
})

test('switches and creates managed sessions inside Settings', async ({
  page,
}) => {
  await routeEmptyTelemetry(page)
  await page.route('**/api/settings', route =>
    route.fulfill({
      status: 503,
      body: 'Settings management is not available',
    })
  )
  let sessions = {
    managed: true,
    active: 'current.duckdb',
    databases: [
      {
        name: 'current.duckdb',
        sizeBytes: 12000,
        modifiedAt: '2026-11-26T18:00:00Z',
        active: true,
      },
      {
        name: 'checkout.duckdb',
        sizeBytes: 24500,
        modifiedAt: '2026-11-26T17:00:00Z',
        active: false,
      },
    ],
  }
  await page.route('**/api/databases', async route => {
    const req = route.request()
    if (req.method() === 'POST') {
      sessions = {
        managed: true,
        active: 'after-dinner.duckdb',
        databases: [
          {
            name: 'after-dinner.duckdb',
            sizeBytes: 4096,
            modifiedAt: '2026-11-26T18:05:00Z',
            active: true,
          },
          ...sessions.databases.map(entry => ({ ...entry, active: false })),
        ],
      }
      await route.fulfill({ json: sessions, status: 201 })
      return
    }
    await route.fulfill({ json: sessions })
  })
  await page.route('**/api/databases/active', async route => {
    const body = JSON.parse(route.request().postData() ?? '{}') as {
      name?: string
    }
    sessions = {
      ...sessions,
      active: body.name ?? sessions.active,
      databases: sessions.databases.map(entry => ({
        ...entry,
        active: entry.name === body.name,
      })),
    }
    await route.fulfill({ json: sessions })
  })

  await page.goto('/?time=all')
  await page.getByRole('button', { name: 'Settings' }).click()
  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('tab')).toHaveCount(4)
  await expect(dialog.getByRole('tab', { name: 'Databases' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await expect(dialog.getByRole('button', { name: 'Apply' })).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: 'Reset' })).toHaveCount(0)

  await dialog.getByRole('button', { name: /checkout/ }).click()
  await expect(dialog).toBeHidden()

  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(
    dialog.getByRole('button', { name: /checkout/ })
  ).toHaveAttribute('aria-pressed', 'true')

  await dialog.getByLabel('New database name').fill('after-dinner')
  const databasesAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(databasesAxe.violations).toEqual([])
  await dialog.getByRole('button', { name: 'Create' }).click()
  await expect(dialog).toBeHidden()
})

test('shows all four tabs on desktop and surfaces an error state when /api/settings is unavailable', async ({
  page,
}) => {
  await routeEmptyTelemetry(page)
  await page.route('**/api/databases', route =>
    route.fulfill({
      json: {
        managed: true,
        active: 'current.duckdb',
        databases: [
          {
            name: 'current.duckdb',
            sizeBytes: 12000,
            modifiedAt: '2026-11-26T18:00:00Z',
            active: true,
          },
        ],
      },
    })
  )

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto('/?time=all')
  await page.getByRole('button', { name: 'Settings' }).click()

  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()
  await expect(dialog.locator('.pane-header')).not.toHaveClass(
    /pane-header--overflow/
  )
  const tabs = dialog.getByRole('tab')
  await expect(tabs).toHaveCount(4)
  await expect(tabs.nth(0)).toHaveAccessibleName('Databases')
  await expect(tabs.nth(1)).toHaveAccessibleName('Redaction')
  await expect(tabs.nth(2)).toHaveAccessibleName('Startup')
  await expect(tabs.nth(3)).toHaveAccessibleName('Appearance')

  // All four tab labels must stay visibly rendered without container sr-only clipping.
  const labelBoxes = await dialog
    .locator('.header-tab__label')
    .evaluateAll(labels =>
      labels.map(label => {
        const rect = label.getBoundingClientRect()
        return {
          text: label.textContent?.trim(),
          width: rect.width,
          height: rect.height,
        }
      })
    )
  expect(labelBoxes.map(item => item.text)).toEqual([
    'Databases',
    'Redaction',
    'Startup',
    'Appearance',
  ])
  for (const box of labelBoxes) {
    expect(box.width).toBeGreaterThan(20)
    expect(box.height).toBeGreaterThan(8)
  }

  // Redaction tab passes Axe with disclosure note open and validation error visible.
  await tabs.nth(1).click()
  await dialog
    .getByRole('button', { name: 'About Blocked key patterns' })
    .click()
  await dialog
    .getByRole('textbox', { name: 'Blocked value patterns' })
    .fill('.*')
  await expect(
    dialog.getByText(/Line 1: pattern matches empty text/)
  ).toBeVisible()
  const redactionAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(redactionAxe.violations).toEqual([])

  await tabs.nth(3).click()
  await expect(dialog.getByRole('button', { name: 'Apply' })).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: 'Reset' })).toHaveCount(0)
  await expect(
    dialog.getByRole('radio', { name: 'System', exact: true })
  ).toHaveAttribute('aria-checked', 'true')
  await dialog.getByRole('button', { name: 'Winter' }).click()
  await expect(dialog).toBeVisible()
  await expect(page.locator('html')).toHaveAttribute(
    'data-theme',
    'madoromi-fuyu-hiru'
  )

  const lightAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(lightAxe.violations).toEqual([])

  await dialog.getByRole('radio', { name: 'Night', exact: true }).click()
  await expect(page.locator('html')).toHaveAttribute(
    'data-theme',
    'madoromi-fuyu-yoru'
  )
  const darkAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(darkAxe.violations).toEqual([])

  await dialog.getByRole('radio', { name: 'System', exact: true }).click()
  await expect(page.locator('html')).toHaveAttribute(
    'data-theme',
    'madoromi-fuyu-hiru'
  )
  await page.emulateMedia({ colorScheme: 'dark' })
  await expect(page.locator('html')).toHaveAttribute(
    'data-theme',
    'madoromi-fuyu-yoru'
  )

  // Keeps Redaction, Startup, and Appearance tabs visible with an error state when /api/settings is unavailable.
  await page.route('**/api/settings', route =>
    route.fulfill({ status: 503, body: 'Settings management is not available' })
  )
  await page.route('**/api/databases', route =>
    route.fulfill({ json: { managed: false, active: '', databases: [] } })
  )
  await page.reload()
  await page.getByRole('button', { name: 'Settings' }).click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('tab')).toHaveCount(3)
  await expect(dialog.getByRole('tab', { name: 'Startup' })).toHaveAttribute(
    'aria-selected',
    'true'
  )
  await expect(dialog.getByRole('alert')).toContainText(
    'Settings management is not available'
  )
  const unavailableAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(unavailableAxe.violations).toEqual([])

  await dialog.getByRole('tab', { name: 'Appearance' }).click()
  await dialog.getByRole('button', { name: 'Spring' }).click()
  await expect(page.locator('html')).toHaveAttribute(
    'data-theme',
    'madoromi-haru-yoru'
  )
  const fallbackAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(fallbackAxe.violations).toEqual([])
})

test('wraps long running values in Startup without horizontal overflow or control overlap', async ({
  page,
}) => {
  await routeEmptyTelemetry(page)
  const snapshot: SettingsSnapshot = {
    effective: {
      ...DEFAULTS,
      host: '2001:0db8:85a3:0000:0000:8a2e:0370:7334',
      selfTelemetryEndpoint:
        'https://collector.very-long-internal-observability-hostname.example.com:4317',
    },
    saved: {
      selfTelemetryEndpoint: 'localhost:4327',
    },
    defaults: { ...DEFAULTS },
    sources: {
      host: 'flag',
      httpPort: 'default',
      grpcPort: 'default',
      browserPort: 'default',
      openBrowser: 'default',
      dbMaxSize: 'default',
      dbMaxMemory: 'default',
      selfTelemetryEndpoint: 'file',
      blockedKeyPatterns: 'default',
      blockedValues: 'default',
    },
    restartRequired: true,
    restartRequiredFields: ['selfTelemetryEndpoint'],
  }

  await page.route('**/api/settings', route =>
    route.fulfill({ json: snapshot })
  )
  await page.route('**/api/databases', route =>
    route.fulfill({ json: { managed: false, active: '', databases: [] } })
  )

  await page.goto('/?time=all')
  await page
    .getByRole('button', { name: 'Settings (restart required)' })
    .click()

  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()
  await expect(
    dialog.getByText(
      'currently: 2001:0db8:85a3:0000:0000:8a2e:0370:7334 (flag)'
    )
  ).toBeVisible()
  await expect(
    dialog.getByText(
      'currently: https://collector.very-long-internal-observability-hostname.example.com:4317'
    )
  ).toBeVisible()

  const layout = await dialog.evaluate(el => {
    const body = el.querySelector('.settings-dialog__body')
    if (!body) throw new Error('missing .settings-dialog__body')
    const rows = Array.from(el.querySelectorAll('.settings-row'))
      .filter(row => row.querySelector('.settings-running-value'))
      .map(row => {
        const rowRect = row.getBoundingClientRect()
        const badge = row
          .querySelector('.settings-running-value')!
          .getBoundingClientRect()
        const control = row
          .querySelector('.settings-row__control')!
          .getBoundingClientRect()
        return {
          badgeRight: badge.right,
          controlLeft: control.left,
          controlRight: control.right,
          rowRight: rowRect.right,
        }
      })
    return {
      bodyScrollWidth: body.scrollWidth,
      bodyClientWidth: body.clientWidth,
      rows,
    }
  })

  expect(layout.bodyScrollWidth).toBeLessThanOrEqual(layout.bodyClientWidth)
  expect(layout.rows).toHaveLength(2)
  for (const row of layout.rows) {
    expect(row.controlRight).toBeLessThanOrEqual(row.rowRight + 0.5)
    expect(row.badgeRight).toBeLessThanOrEqual(row.controlLeft + 0.5)
  }
})

test('opens Settings from Electron menu bridge and runs Restart now cleanly', async ({
  page,
}) => {
  await routeEmptyTelemetry(page)
  let saved: SavedSettings = {}
  let restarted = false

  await page.addInitScript(() => {
    const listeners = new Set<(action: DesktopMenuAction) => void>()
    ;(
      window as Window & {
        __triggerMenu?: (action: DesktopMenuAction) => void
      }
    ).__triggerMenu = action => {
      for (const fn of listeners) fn(action)
    }
    window.otelDesktop = {
      onMenuAction: (listener: (action: DesktopMenuAction) => void) => {
        listeners.add(listener)
        return () => listeners.delete(listener)
      },
      restartServer: async () => {
        await fetch('/api/test-electron-restart', { method: 'POST' })
      },
    }
  })

  await page.route('**/api/test-electron-restart', async route => {
    restarted = true
    await route.fulfill({ status: 204 })
  })
  await page.route('**/api/databases', route =>
    route.fulfill({ json: { managed: false, active: '', databases: [] } })
  )
  await page.route('**/api/settings', async route => {
    if (route.request().method() === 'PUT') {
      saved = route.request().postDataJSON() as SavedSettings
      restarted = false
    }
    const savedPort = saved.browserPort ?? undefined
    const effectiveBrowserPort =
      restarted && savedPort !== undefined ? savedPort : DEFAULTS.browserPort
    const restartRequired =
      !restarted &&
      savedPort !== undefined &&
      savedPort !== DEFAULTS.browserPort
    const snapshot: SettingsSnapshot = {
      effective: { ...DEFAULTS, browserPort: effectiveBrowserPort },
      saved,
      defaults: { ...DEFAULTS },
      sources: {
        host: 'default',
        httpPort: 'default',
        grpcPort: 'default',
        browserPort: savedPort !== undefined ? 'file' : 'default',
        openBrowser: 'default',
        dbMaxSize: 'default',
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: 'default',
        blockedValues: 'default',
      },
      restartRequired,
      restartRequiredFields: restartRequired ? ['browserPort'] : [],
    }
    await route.fulfill({ json: snapshot })
  })

  await page.goto('/?time=all')
  await page.evaluate(() => {
    ;(
      window as Window & {
        __triggerMenu?: (action: DesktopMenuAction) => void
      }
    ).__triggerMenu?.('open-settings')
  })

  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()
  const openWindowCheckbox = dialog.getByRole('checkbox', {
    name: 'Open window on startup',
  })
  await expect(openWindowCheckbox).toBeVisible()
  await expect(openWindowCheckbox).toBeChecked()
  await expect(
    dialog.getByRole('checkbox', { name: 'Open browser on startup' })
  ).toHaveCount(0)

  await openWindowCheckbox.uncheck()
  await expect(
    dialog.getByRole('button', { name: 'Apply Open window on startup' })
  ).toBeVisible()
  const discardOpenWindow = dialog.getByRole('button', {
    name: 'Discard Open window on startup changes',
  })
  await expect(discardOpenWindow).toBeVisible()
  const openWindowAxe = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(openWindowAxe.violations).toEqual([])
  await discardOpenWindow.click()
  await expect(openWindowCheckbox).toBeChecked()

  await dialog.getByRole('textbox', { name: 'Browser UI port' }).fill('8095')
  await dialog.getByRole('button', { name: 'Apply Browser UI port' }).click()
  await expect(dialog.getByText('Saved · restart to apply')).toBeVisible()

  const restartButton = dialog.getByRole('button', { name: 'Restart now' })
  await expect(restartButton).toBeVisible()

  const axeResults = await new AxeBuilder({ page })
    .include('.settings-dialog')
    .analyze()
  expect(axeResults.violations).toEqual([])

  await restartButton.click()
  await expect(dialog.getByText('Viewer restarted.')).toBeVisible()
  await expect(restartButton).toHaveCount(0)
  await expect(dialog.getByRole('button', { name: /^Apply/ })).toHaveCount(0)
})

test('flips inline action tooltips dynamically in narrow or short viewports and clears stale save errors across tabs', async ({
  page,
}) => {
  await routeEmptyTelemetry(page)
  const snapshot: SettingsSnapshot = {
    effective: {
      ...DEFAULTS,
      host: '127.0.0.1',
      httpPort: 5318,
      grpcPort: 4317,
      browserPort: 8000,
    },
    saved: {
      host: '0.0.0.0',
      browserPort: 8085,
      dbMaxSize: '1GB',
    },
    defaults: { ...DEFAULTS },
    sources: {
      host: 'file',
      httpPort: 'flag',
      grpcPort: 'default',
      browserPort: 'file',
      openBrowser: 'default',
      dbMaxSize: 'file',
      dbMaxMemory: 'default',
      selfTelemetryEndpoint: 'default',
      blockedKeyPatterns: 'default',
      blockedValues: 'default',
    },
    restartRequired: true,
    restartRequiredFields: ['host', 'browserPort'],
  }

  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 5318 } })
  )
  await page.route('**/api/settings', async route => {
    if (route.request().method() === 'PUT') {
      await route.fulfill({
        status: 500,
        body: 'Failed to write settings file',
      })
      return
    }
    await route.fulfill({ json: snapshot })
  })
  await page.route('**/api/databases', route =>
    route.fulfill({ json: { managed: false, active: '', databases: [] } })
  )

  await page.setViewportSize({ width: 420, height: 720 })
  await page.goto('/?time=all')
  await page
    .getByRole('button', { name: 'Settings (restart required)' })
    .click()

  const dialog = page.getByRole('dialog', { name: 'Settings' })
  await expect(dialog).toBeVisible()

  // At 420x720 with scrollTop=0 and saved overrides, Memory limit flips tooltips up to stay unclipped.
  await dialog.locator('.settings-dialog__body').evaluate(el => {
    el.scrollTop = 0
  })
  const memoryInput = dialog.getByRole('textbox', { name: 'Memory limit' })
  await memoryInput.fill('4')
  const discardMemory = dialog.getByRole('button', {
    name: 'Discard Memory limit changes',
  })
  const applyMemory = dialog.getByRole('button', { name: 'Apply Memory limit' })
  await expectTooltipInsideContainer(discardMemory, '.settings-dialog__body')
  await expectTooltipInsideContainer(applyMemory, '.settings-dialog__body')
  await discardMemory.click()

  // At 420x520, OTLP gRPC port also flips/places tooltips cleanly inside the scroll body.
  await page.setViewportSize({ width: 420, height: 520 })
  const grpcInput = dialog.getByRole('textbox', { name: 'OTLP gRPC port' })
  await grpcInput.fill('6317')
  const discardGrpc = dialog.getByRole('button', {
    name: 'Discard OTLP gRPC port changes',
  })
  const applyGrpc = dialog.getByRole('button', {
    name: 'Apply OTLP gRPC port',
  })
  await expectTooltipInsideContainer(discardGrpc, '.settings-dialog__body')
  await expectTooltipInsideContainer(applyGrpc, '.settings-dialog__body')

  // Save error clears cleanly when switching to Redaction tab and back.
  await applyGrpc.click()
  await expect(dialog.getByRole('alert')).toContainText(
    'Failed to write settings file'
  )
  await dialog.getByRole('tab', { name: 'Redaction' }).click()
  await expect(dialog.getByRole('alert')).toHaveCount(0)
  await dialog.getByRole('tab', { name: 'Startup' }).click()
  await expect(dialog.getByRole('alert')).toHaveCount(0)
})
