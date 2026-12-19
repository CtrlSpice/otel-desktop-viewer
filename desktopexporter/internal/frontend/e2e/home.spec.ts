import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

test('Home service nodes retain card controls and keep incoming imports out of the current reading', async ({
  page,
}) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  let serviceReads = 0
  let serviceCountReads = 0
  const services = Array.from({ length: 8 }, (_, index) => ({
    serviceName: index === 0 ? 'checkout' : `worker-${index}`,
    serviceNamespace: 'storefront',
    traceCount: 42,
    spanCount: 248,
    errorSpanCount: 3,
    logCount: 36,
    errorLogCount: 2,
    logSeverityCounts: {
      trace: 0,
      debug: 0,
      info: 30,
      warn: 4,
      error: 1,
      fatal: 1,
      other: 0,
    },
    metricCount: 8,
    dataPointCount: 640,
    exemplarCount: 12,
    lastSeen: '1792692000000000000',
  }))

  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 54318 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method, params } = route.request().postDataJSON()
    const result = (() => {
      if (method === 'getHomeOverview')
        return {
          startTime: null,
          endTime: null,
          bucketWidthNs: null,
          buckets: [],
        }
      if (method === 'getServiceCount') {
        serviceCountReads++
        return services.length
      }
      if (method === 'searchLogPage') return { total: 0, logs: [] }
      if (method === 'getStats')
        return {
          storage: { sizeBytes: 4096, maxSizeBytes: 0 },
          traces: {
            traceCount: 8,
            spanCount: 248,
            errorCount: 3,
            serviceCount: 8,
            lastReceived: null,
          },
          logs: { logCount: 36, errorCount: 2, lastReceived: null },
          metrics: { metricCount: 8, dataPointCount: 640, lastReceived: null },
          rejections: [],
        }
      if (method === 'discoverTelemetry') {
        const options = params.options
        if (options.kind === 'connections')
          return { rows: [], truncated: false }
        if (options.kind === 'services') {
          serviceReads++
          return {
            rows: services.map(service => [service]),
            truncated: false,
            totals: { home: services.length, traces: 42, metrics: 8, logs: 36 },
          }
        }
        return { rows: [], truncated: false }
      }
      return []
    })()
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })
  await page.route('http://127.0.0.1:54318/v1/logs', route =>
    route.fulfill({ json: {}, headers: { 'Access-Control-Allow-Origin': '*' } })
  )
  await page.addInitScript(() => {
    localStorage.setItem('signal-drawer:open', 'true')
    localStorage.setItem('signal-detail:open', 'true')
    localStorage.setItem('signal-drawer-width', '40')
  })
  await page.setViewportSize({ width: 1600, height: 1000 })
  await page.goto('/?time=all')
  const serviceCards = page.locator('#signal-drawer-panel .signal-row')
  await expect(serviceCards).toHaveCount(8)
  await expect(page.locator('.service-map__canvas .service-pill')).toHaveCount(
    8
  )
  const homeTab = page.getByRole('link', { name: /^Home(?: \[|$)/ })
  await expect(homeTab).toHaveAccessibleDescription('Stored services: [8]')
  await expect.poll(() => serviceCountReads).toBe(1)
  expect(serviceReads).toBe(1)
  const card = page
    .locator('#signal-drawer-panel')
    .getByRole('button', { name: /^checkout/ })
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await page.getByRole('button', { name: 'Reset service map layout' }).click()
  const orientationControls = page.getByRole('radiogroup', {
    name: 'Service map orientation',
  })
  await expect(orientationControls.getByRole('radio')).toHaveCount(2)
  const mapControls = page.getByRole('group', { name: 'Service map view' })
  await expect(mapControls).toHaveCSS('gap', '2px')
  await expect(mapControls.getByRole('button')).toHaveCount(4)
  for (const button of await mapControls.getByRole('button').all()) {
    await expect(button).toHaveCSS('width', '32px')
    await expect(button).toHaveCSS('height', '32px')
  }
  await expect(card.locator('.signal-row__title')).toHaveCSS(
    'font-size',
    '17px'
  )
  await expect(card.locator('.signal-row__title')).toHaveCSS(
    'font-weight',
    '400'
  )
  await expect(card.locator('.signal-row__title')).toHaveCSS(
    'font-family',
    /Atkinson Hyperlegible Next/
  )
  await expect(card.getByRole('link')).toHaveCount(0)
  await expect(card.getByRole('button')).toHaveCount(0)
  await expect(page.getByRole('button', { name: /^Colour for/ })).toHaveCount(8)
  const picker = page.getByLabel('Colour for checkout', { exact: true })
  const colourDot = picker.locator('span')
  expect(
    await picker.evaluate(element =>
      Boolean(element.parentElement?.closest('button'))
    )
  ).toBe(false)
  await expect(colourDot).toHaveCSS('width', '8px')
  await expect(colourDot).toHaveCSS('height', '8px')
  const dotBox = (await colourDot.boundingBox())!
  const mapScale = dotBox.width / 8
  const titleBox = (await card
    .locator('.signal-row__title > span > span:last-child')
    .boundingBox())!
  expect((titleBox.x - dotBox.x - dotBox.width) / mapScale).toBeCloseTo(8, 0)
  const dateBox = (await card.locator('.signal-date').boundingBox())!
  expect(dateBox.x).toBeCloseTo(titleBox.x, 0)
  await expect(card.locator('svg')).toHaveCount(0)
  const cardBox = (await card.boundingBox())!
  const countsBox = (await card.locator('.signal-row__badge').boundingBox())!
  expect(countsBox.x).toBeGreaterThanOrEqual(titleBox.x + titleBox.width)
  expect(countsBox.x + countsBox.width).toBeCloseTo(
    cardBox.x + cardBox.width - 16 * mapScale,
    0
  )
  expect(countsBox.y + countsBox.height / 2).toBeCloseTo(
    titleBox.y + titleBox.height / 2,
    0
  )
  const automaticColour = await colourDot.evaluate(
    element => getComputedStyle(element).backgroundColor
  )
  await page.getByRole('button', { name: 'Settings' }).click()
  const settings = page.getByRole('dialog', { name: 'Settings' })
  await settings.getByRole('tab', { name: 'Appearance' }).click()
  await settings.getByRole('button', { name: 'Winter' }).click()
  await page.keyboard.press('Escape')
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await expect(colourDot).toHaveCSS('background-color', automaticColour)
  await picker.click()
  const hex = page.getByRole('textbox', {
    name: 'Colour value',
    exact: true,
  })
  await expect(hex).toBeFocused()
  await hex.fill('#123abc')
  await expect(colourDot).toHaveCSS('background-color', 'rgb(18, 58, 188)')
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await page.reload()
  await expect(colourDot).toHaveCSS('background-color', 'rgb(18, 58, 188)')
  await picker.click()
  const reset = page.getByRole('button', {
    name: 'Reset colour for checkout to automatic',
    exact: true,
  })
  const dialog = page.getByRole('dialog', {
    name: 'Colour for checkout options',
    exact: true,
  })
  await expect(dialog.locator('[data-ink-family]')).toHaveCount(0)
  await expect(
    dialog.getByRole('slider', { name: 'Alpha', exact: true })
  ).toHaveCount(0)
  const shades = dialog
    .getByRole('group', { name: /ink shades$/ })
    .getByRole('button')
  await expect(shades).toHaveCount(7)
  const shade = shades.nth(3)
  await expect(shade.locator('span')).toHaveCSS('width', '8px')
  const shadeColour = await shade
    .locator('span')
    .evaluate(element => getComputedStyle(element).backgroundColor)
  await shade.focus()
  await shade.press('Enter')
  await expect(colourDot).toHaveCSS('background-color', shadeColour)
  await expect(shade).toHaveAttribute('aria-pressed', 'true')
  await page.keyboard.press('Escape')
  await picker.click()
  await expect(shade).toHaveAttribute('aria-pressed', 'true')
  await reset.focus()
  await reset.click()
  await expect(colourDot).toHaveCSS('background-color', automaticColour)
  await page.keyboard.press('Escape')
  await expect(picker).toBeFocused()
  await expect(card.locator('.signal-row__lead')).toHaveText(
    '42 traces · 8 metrics · 36 logs'
  )
  await expect(card.locator('.signal-row__badge')).toHaveText('[5 err]')
  await expect(
    card.getByLabel('3 error spans · 2 error or fatal logs')
  ).toBeVisible()
  await expect(card.locator('.signal-row__meta-row')).toHaveCount(0)
  const serviceHeader = page.getByRole('region', {
    name: 'Service map',
    exact: true,
  })
  const details = page.getByRole('region', { name: 'Home details' })
  await expect(details).toHaveCSS('width', '448px')
  await expect(
    details.getByRole('grid', { name: 'Attributes', exact: true })
  ).toHaveCount(0)
  const left = page.locator('#signal-drawer-panel')
  await expect(
    page.getByRole('button', { name: /^Import files\./ })
  ).toBeVisible()
  await expect(left.locator('[data-detail-section="guide"]')).toHaveCount(0)
  await expect(left.locator('[data-detail-section="storage"]')).toHaveCount(0)
  await expect(serviceHeader).toHaveCSS('border-width', '0px')
  const worker = page
    .locator('.service-map__canvas')
    .getByRole('button', { name: /^worker-1(?:\s|·)/ })
  await worker.focus()
  await worker.press('Enter')
  await expect(worker).toHaveAttribute('aria-pressed', 'true')
  await card.focus()
  await card.press('Enter')
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  const imported = page.waitForResponse('http://127.0.0.1:54318/v1/logs')
  services.push({ ...services[0]!, serviceName: 'new-worker' })
  await page.getByLabel('Choose telemetry JSON files').setInputFiles({
    name: 'logs.json',
    mimeType: 'application/json',
    buffer: Buffer.from('{"resourceLogs":[{}]}'),
  })
  await imported
  await expect(page).toHaveURL(/\/\?time=all$/)
  expect(serviceReads).toBe(2) // Home pages only, including the persistence reload.
  expect(serviceCountReads).toBe(2)
  await expect(homeTab).toHaveAccessibleDescription('Stored services: [8]')
  await expect(serviceCards).toHaveCount(8)
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect.poll(() => serviceReads).toBe(3)
  await expect.poll(() => serviceCountReads).toBe(3)
  await expect(homeTab).toHaveAccessibleDescription('Stored services: [9]')
  await expect(serviceCards).toHaveCount(9)
  // Workspace navigation carries the submitted Home query. Service cards
  // select Details; individual telemetry cards navigate to exact records.
  const search = page.getByRole('searchbox', { name: 'Search telemetry' })
  await search.fill(
    'resource.attributes["service.namespace"]::VARCHAR = "storefront"'
  )
  await search.press('Enter')
  const logs = page
    .getByRole('navigation', { name: 'Primary' })
    .getByRole('link', { name: /^Logs(?: \[|$)/ })
  await expect(logs).toHaveAttribute('href', /service.namespace/)
  const destination = new URL((await logs.getAttribute('href'))!, page.url())
  expect(destination.pathname).toBe('/logs')
  expect(destination.searchParams.get('q')).toContain(
    `resource.attributes["service.namespace"]::VARCHAR = 'storefront'`
  )
  await logs.click()
  await expect
    .poll(() => new URL(page.url()).searchParams.get('q'))
    .toBe(destination.searchParams.get('q'))
  await expect(page.locator('.cm-content[contenteditable="true"]')).toHaveText(
    "service.namespace · Resource · String = 'storefront'"
  )
  await page.getByRole('button', { name: 'Clear search', exact: true }).click()
  await expect.poll(() => new URL(page.url()).searchParams.get('q')).toBeNull()
  await page.reload()
  await expect(
    page.locator('.cm-content[contenteditable="true"] .cm-placeholder')
  ).toBeVisible()
  expect(errors).toEqual([])
})
