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
    let releaseLogs!: () => void
    const logsGate = new Promise<void>(resolve => {
      releaseLogs = resolve
    })
    await page.route('**/api/import-config', route =>
      route.fulfill({ json: { otlpHttpPort: 4318 } })
    )
    await routeTelemetry(page, async route => {
      const { id, method, params } = route.request().postDataJSON()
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
                traceCount: 1,
                spanCount: 1,
                serviceCount: 1,
                errorCount: 0,
                lastReceived: null,
              },
              logs: { logCount: 0, errorCount: 0, lastReceived: null },
              metrics: {
                metricCount: 0,
                dataPointCount: 0,
                lastReceived: null,
              },
              evals: {
                runCount: 0,
                caseCount: 0,
                resultCount: 0,
                errorCount: 0,
                lastReceived: null,
              },
              rejections: [],
            }
          : method === 'discoverTelemetry'
            ? params?.options?.kind === 'services'
              ? {
                  rows: [
                    [
                      {
                        serviceName: 'checkout',
                        serviceNamespace: '',
                        serviceNameKind: 'string',
                        serviceNamespaceKind: 'string',
                        serviceIdentity: JSON.stringify([
                          { kind: 'string', value: 'checkout' },
                        ]),
                        traceCount: 1,
                        spanCount: 1,
                        errorSpanCount: 0,
                        logCount: 0,
                        errorLogCount: 0,
                        logSeverityCounts: {},
                        metricCount: 0,
                        dataPointCount: 0,
                        exemplarCount: 0,
                        lastSeen: null,
                      },
                    ],
                  ],
                  truncated: false,
                  totals: { home: 1, traces: 1, metrics: 0, logs: 0 },
                }
              : { rows: [], truncated: false }
            : method === 'getEvalStepErrorFacets'
              ? {
                  totalFailingSteps: 0,
                  totalAffectedCases: 0,
                  toolFacets: [],
                  errorPatterns: [],
                  matches: [],
                }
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
    await nav.getByRole('link', { name: /^Evals(?: \[|$)/ }).click()
    await expect(page.getByText('Opening Evals…')).toBeVisible()
    await assertShell()
    await expect
      .poll(async () => (await main.boundingBox())?.width)
      .toBe(homeBounds.width)
    releaseModule()
    await expect(page.getByText('Opening Evals…')).toHaveCount(0)
    await assertShell()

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
