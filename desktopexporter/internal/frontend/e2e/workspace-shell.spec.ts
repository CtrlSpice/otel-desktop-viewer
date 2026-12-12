import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

const shellSelectors = [
  '.page-layout',
  'header[aria-label="Workspace navigation and search"]',
  'nav[aria-label="Primary"]',
  '#signal-drawer-panel',
  '.page-layout__main-chrome',
  '.page-layout__main-chrome > .pane-header',
  '.page-layout__main-chrome > .pane-header .pane-header__top',
  'button[aria-label^="Change time range"]',
  '#signal-drawer-detail',
]

for (const reducedMotion of ['no-preference', 'reduce'] as const) {
  test(`navigation preserves shell identity and saved geometry (${reducedMotion})`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1000 })
    await page.emulateMedia({ reducedMotion })
    const errors: string[] = []
    page.on('pageerror', error => errors.push(error.message))
    await page.addInitScript(() => {
      localStorage.setItem('signal-drawer:open', 'true')
      localStorage.setItem('signal-detail:open', 'true')
      localStorage.setItem('signal-drawer-width', '24')
      localStorage.setItem('signal-detail-width', '30')
    })
    let evalsEnabled = true
    await page.route('**/api/features', route =>
      route.fulfill({ json: { evals: { enabled: evalsEnabled } } })
    )
    let releaseLogs!: () => void
    const logsGate = new Promise<void>(resolve => {
      releaseLogs = resolve
    })
    await page.route('**/api/import-config', route =>
      route.fulfill({ json: { otlpHttpPort: 4318 } })
    )
    await routeTelemetry(page, async route => {
      const { id, method } = route.request().postDataJSON()
      if (method === 'searchLogPage') {
        await logsGate
        await route.fulfill({
          json: {
            jsonrpc: '2.0',
            id,
            error: { code: -32000, message: 'shell test failure' },
          },
        })
        return
      }
      const result =
        method === 'getStats'
          ? {
              traces: {
                traceCount: 0,
                spanCount: 0,
                serviceCount: 0,
                errorCount: 0,
                lastReceived: null,
              },
              logs: { logCount: 0, errorCount: 0, lastReceived: null },
              metrics: {
                metricCount: 0,
                dataPointCount: 0,
                lastReceived: null,
              },
              rejections: [],
            }
          : method === 'discoverTelemetry'
            ? { rows: [], truncated: false }
            : []
      await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
    })
    await page.goto('/?time=all')
    await expect(
      page.getByRole('region', { name: 'Service map', exact: true })
    ).toBeVisible()
    const nodes = await page.evaluateHandle(
      selectors => selectors.map(selector => document.querySelector(selector)),
      shellSelectors
    )
    const main = page.locator('.page-layout__main-chrome')
    const details = page.locator('#signal-drawer-detail')
    const list = page.locator('#signal-drawer-panel')
    await expect
      .poll(async () => (await details.boundingBox())?.width)
      .toBe(480)
    const homeBounds = (await main.boundingBox())!

    async function assertShell(listOpen = 'true') {
      expect(
        await nodes.evaluate(
          (original, selectors) =>
            original.every(
              (node, index) =>
                node?.isConnected &&
                node === document.querySelector(selectors[index])
            ),
          shellSelectors
        )
      ).toBe(true)
      await expect(page.locator('.workspace-shell')).toHaveCount(1)
      await expect(main.locator(':scope > .pane-header')).toHaveCSS(
        'height',
        '48px'
      )
      if (await list.isVisible()) {
        expect((await list.boundingBox())!.y).toBeCloseTo(
          (await main.boundingBox())!.y,
          0
        )
        const controls = page.locator('.signal-drawer__controls')
        if (await controls.isVisible()) {
          await expect(controls.locator('.pane-header')).toHaveCSS(
            'height',
            '48px'
          )
          expect((await controls.boundingBox())!.y).toBeCloseTo(
            (await main.boundingBox())!.y,
            0
          )
        }
      }
      expect(
        await page.evaluate(() => [
          localStorage.getItem('signal-drawer-width'),
          localStorage.getItem('signal-detail-width'),
          localStorage.getItem('signal-drawer:open'),
        ])
      ).toEqual(['24', '30', listOpen])
      expect(
        await page
          .locator('.page-layout')
          .evaluate(
            node =>
              node
                .getAnimations({ subtree: true })
                .filter(
                  animation =>
                    animation instanceof CSSTransition &&
                    [
                      'width',
                      'height',
                      'flex-basis',
                      'flex-grow',
                      'gap',
                    ].includes(animation.transitionProperty)
                ).length
          )
      ).toBe(0)
    }

    const nav = page.getByRole('navigation', { name: 'Primary' })
    for (const name of ['Traces', 'Metrics']) {
      const link = nav.getByRole('link', {
        name: new RegExp(`^${name}(?: \\[|$)`),
      })
      await link.focus()
      await link.press('Enter')
      await expect(link).toHaveAttribute('aria-current', 'page')
      await expect(link).toBeFocused()
      await assertShell()
      await expect
        .poll(async () => (await main.boundingBox())?.width)
        .toBe(homeBounds.width)
    }

    await nav.getByRole('link', { name: /^Logs(?: \[|$)/ }).click()
    await expect(list).toBeHidden()
    await assertShell()
    await expect
      .poll(async () => (await details.boundingBox())?.width)
      .toBe(480)
    const logsBounds = (await main.boundingBox())!
    expect(logsBounds.width).toBeGreaterThan(homeBounds.width)
    releaseLogs()
    await expect(page.getByText('Error: shell test failure')).toBeVisible()
    await assertShell()
    expect((await main.boundingBox())!.width).toBe(logsBounds.width)

    if (process.env.EVALS === '1') {
      let releaseModule!: () => void
      const moduleGate = new Promise<void>(resolve => {
        releaseModule = resolve
      })
      await page.route(
        '**/src/features/evals/EvalsWorkspace.svelte*',
        async route => {
          await moduleGate
          await route.continue()
        }
      )
      await nav.getByRole('link', { name: /^Evals \[experimental\]/ }).click()
      await expect(page.getByText('Opening Evals…')).toBeVisible()
      await assertShell()
      await expect
        .poll(async () => (await main.boundingBox())?.width)
        .toBe(homeBounds.width)
      releaseModule()
      await expect(page.getByText('Opening Evals…')).toHaveCount(0)
      await assertShell()

      // A destination without Details gives its space to Main and retains
      // both the Details node and its saved open/width preferences.
      evalsEnabled = false
      await expect(page.getByText('Evals is not enabled')).toBeVisible({
        timeout: 10000,
      })
      await expect(details).toHaveAttribute('aria-hidden', 'true')
      await assertShell()
      expect((await main.boundingBox())!.width).toBeGreaterThan(
        homeBounds.width
      )
      expect(
        await page.evaluate(() => localStorage.getItem('signal-detail:open'))
      ).toBe('true')
    } else {
      await expect(
        nav.getByRole('link', { name: /^Evals \[experimental\]/ })
      ).toHaveCount(0)
    }

    await nav.getByRole('link', { name: /^Home(?: \[|$)/ }).click()
    await expect(
      page.getByRole('region', { name: 'Service map', exact: true })
    ).toBeVisible()
    await assertShell()
    await expect.poll(async () => (await list.boundingBox())?.width).toBe(384)
    await expect
      .poll(async () => (await main.boundingBox())?.width)
      .toBe(homeBounds.width)

    // Responsive direction changes must retain the same Main and Details nodes.
    await page.setViewportSize({ width: 1000, height: 1000 })
    await expect(
      page.getByRole('separator', { name: 'Resize the panels', exact: true })
    ).toHaveAttribute('aria-orientation', 'horizontal')
    await assertShell()
    await page.setViewportSize({ width: 1920, height: 1000 })
    await expect
      .poll(async () => (await details.boundingBox())?.width)
      .toBe(480)
    await assertShell()

    await page
      .getByRole('button', { name: 'Collapse sidebar', exact: true })
      .press('Enter')
    await page
      .getByRole('button', { name: 'Collapse details', exact: true })
      .press('Enter')
    await nav.getByRole('link', { name: /^Logs(?: \[|$)/ }).click()
    await nav.getByRole('link', { name: /^Home(?: \[|$)/ }).click()
    await expect(
      page.getByRole('button', { name: 'Open sidebar', exact: true })
    ).toBeVisible()
    await expect(
      page.getByRole('button', { name: 'Open details', exact: true })
    ).toBeVisible()
    await assertShell('false')
    await page
      .getByRole('button', { name: 'Open sidebar', exact: true })
      .press('Enter')
    await page
      .getByRole('button', { name: 'Open details', exact: true })
      .press('Enter')
    await expect.poll(async () => (await list.boundingBox())?.width).toBe(384)
    await expect
      .poll(async () => (await details.boundingBox())?.width)
      .toBe(480)
    await assertShell()
    expect(errors).toEqual([])
  })
}

test('narrow viewports keep main and detail usable and toggle list as a dismissible overlay', async ({
  page,
}) => {
  await page.setViewportSize({ width: 430, height: 800 })
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  await page.addInitScript(() => {
    localStorage.setItem('signal-drawer:open', 'true')
    localStorage.setItem('signal-detail:open', 'true')
    localStorage.setItem('signal-drawer-width', '28')
  })
  await page.route('**/api/import-config', route =>
    route.fulfill({ json: { otlpHttpPort: 4318 } })
  )
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    const traceID = 'a'.repeat(32)
    const spanID = '1'.repeat(16)
    const result =
      method === 'getStats'
        ? {
            traces: {
              traceCount: 1,
              spanCount: 1,
              serviceCount: 1,
              errorCount: 0,
              lastReceived: '1700000000000000000',
            },
            logs: { logCount: 0, errorCount: 0, lastReceived: null },
            metrics: {
              metricCount: 0,
              dataPointCount: 0,
              lastReceived: null,
            },
            rejections: [],
          }
        : method === 'discoverTelemetry'
          ? { rows: [], truncated: false }
          : method === 'searchTraceSummaries'
            ? [
                {
                  traceID,
                  hasRootSpan: true,
                  rootSpan: {
                    name: 'GET /checkout',
                    serviceName: 'checkout',
                  },
                  startTime: '1700000000000000000',
                  durationNs: '120000000',
                  spanCount: 1,
                  errorCount: 0,
                  serviceBreakdown: [
                    { key: 'service:checkout', label: 'checkout', count: 1 },
                  ],
                },
              ]
            : method === 'getTraceView'
              ? {
                  traceID,
                  traceStart: '1700000000000000000',
                  unplacedSpanCount: 0,
                  resources: {
                    0: {
                      attributes: [
                        {
                          key: 'service.name',
                          value: { kind: 'string', value: 'checkout' },
                        },
                      ],
                      droppedAttributesCount: 0,
                    },
                  },
                  scopes: {
                    0: {
                      name: 'checkout',
                      version: '',
                      attributes: [],
                      droppedAttributesCount: 0,
                    },
                  },
                  spans: [
                    {
                      depth: 0,
                      matched: true,
                      spanData: {
                        spanID,
                        parentSpanID: null,
                        name: 'GET /checkout',
                        traceState: '',
                        flags: 1,
                        kindCode: 2,
                        kind: 'Server',
                        start: '0',
                        dur: '120000000',
                        r: 0,
                        s: 0,
                        attributes: [],
                        links: [],
                        events: [],
                        droppedAttributesCount: 0,
                        droppedEventsCount: 0,
                        droppedLinksCount: 0,
                        statusCodeValue: 1,
                        statusCode: 'Ok',
                        statusMessage: '',
                      },
                    },
                  ],
                }
              : []
    await route.fulfill({ json: { jsonrpc: '2.0', id, result } })
  })

  await page.goto('/traces?time=all')

  const main = page.locator('.page-layout__main-chrome')
  const details = page.locator('#signal-drawer-detail')
  const panel = page.locator('#signal-drawer-panel')
  const drawerSide = page.locator('.signal-drawer--overlay .drawer-side')
  const openSidebar = page.getByRole('button', {
    name: 'Open sidebar',
    exact: true,
  })

  await expect(openSidebar).toBeVisible()
  await expect(openSidebar).toHaveAttribute('aria-expanded', 'false')
  await expect(drawerSide).toHaveCSS('position', 'absolute')
  await expect(drawerSide).toHaveCSS('z-index', '40')
  await expect(drawerSide).toHaveCSS('pointer-events', 'none')
  await expect(panel).toBeHidden()
  await expect(
    page.getByRole('button', { name: 'Close list drawer', exact: true })
  ).toHaveCount(0)

  await expect
    .poll(async () => (await main.boundingBox())?.width ?? 0)
    .toBeGreaterThan(300)
  await expect
    .poll(async () => (await details.boundingBox())?.width ?? 0)
    .toBeGreaterThan(300)

  await openSidebar.click()

  const collapseSidebar = page.getByRole('button', {
    name: 'Collapse sidebar',
    exact: true,
  })
  const backdrop = page.getByRole('button', {
    name: 'Close list drawer',
    exact: true,
  })
  await expect(collapseSidebar).toHaveAttribute('aria-expanded', 'true')
  await expect(backdrop).toBeVisible()
  await expect(panel).toBeVisible()
  await expect(
    page.locator('#signal-drawer-panel .signal-drawer__resize')
  ).toBeHidden()

  const panelBox = (await panel.boundingBox())!
  expect(panelBox.width).toBeGreaterThan(0)
  expect(panelBox.width).toBeLessThanOrEqual(430 * 0.85)
  expect((await main.boundingBox())!.width).toBeGreaterThan(300)
  expect((await details.boundingBox())!.width).toBeGreaterThan(300)

  await backdrop.click()
  await expect(openSidebar).toHaveAttribute('aria-expanded', 'false')
  await expect(backdrop).toHaveCount(0)
  await expect(panel).toBeHidden()

  await openSidebar.click()
  await expect(collapseSidebar).toHaveAttribute('aria-expanded', 'true')
  await page.keyboard.press('Escape')
  await expect(openSidebar).toHaveAttribute('aria-expanded', 'false')
  await expect(openSidebar).toBeFocused()
  await expect(panel).toBeHidden()

  expect(
    await page.evaluate(() => localStorage.getItem('signal-drawer:open'))
  ).toBe('true')
  expect(errors).toEqual([])
})
