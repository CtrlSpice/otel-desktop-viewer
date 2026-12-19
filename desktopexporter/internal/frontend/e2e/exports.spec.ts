import { routeTelemetry } from './telemetry-fixtures'
import { readFile } from 'node:fs/promises'
import type { Route } from '@playwright/test'
import { mockDataChanges, notifyDataChanged } from './data-changes'
import { expect, test } from './test-fixtures'
import type { LogFixture } from '../src/test/fixtures/telemetry-fixture-types'

const logRef = '00000000-0000-0000-0000-000000000001'
const log: LogFixture = {
  logRef,
  timestamp: '1700000000000000000',
  observedTimestamp: '1700000000000000000',
  traceId: null,
  spanId: null,
  severityText: 'INFO',
  severityNumber: 9,
  body: { kind: 'double', value: -0 },
  resource: {
    attributes: [
      { key: 'service.name', value: { kind: 'string', value: 'checkout-api' } },
    ],
    droppedAttributesCount: 0,
  },
  scope: { name: '', version: '', attributes: [], droppedAttributesCount: 0 },
  attributes: [],
  droppedAttributesCount: 0,
  flags: 0,
  eventName: '',
}

function rpcFixture(method: string) {
  if (method === 'discoverTelemetry') return { rows: [], truncated: false }
  if (method === 'getLogsOverview')
    return { startTime: null, endTime: null, bucketWidthNs: null, buckets: [] }
  if (method === 'getLog') return log
  if (method === 'getLogErrorNavigation')
    return { count: 0, index: null, previous: null, next: null }
  if (method === 'searchLogSummaries' || method === 'searchLogPage') {
    const logs = [
      {
        logRef,
        timestamp: log.timestamp,
        serviceName: 'checkout-api',
        severityText: 'INFO',
        severityNumber: 9,
        bodyPreview: '-0',
      },
    ]
    return method === 'searchLogPage' ? { total: logs.length, logs } : logs
  }
  if (method === 'getStats') {
    return {
      storage: { sizeBytes: 0, maxSizeBytes: 0 },
      traces: {
        traceCount: 0,
        spanCount: 0,
        serviceCount: 0,
        errorCount: 0,
        lastReceived: null,
      },
      logs: { logCount: 1, errorCount: 0, lastReceived: null },
      metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
      rejections: [],
    }
  }
  return []
}

test.beforeEach(async ({ page }) => {
  await mockDataChanges(page)
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    await route.fulfill({
      contentType: 'application/json',
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result: rpcFixture(request.method),
      },
    })
  })
  await page.goto(`/logs/${logRef}`)
  await expect(page.getByRole('button', { name: 'Download log' })).toBeVisible()
  const section = page.locator('[data-detail-section="log"]')
  const sectionHeading = section.locator('.detail-bubble__heading')
  await expect(sectionHeading).toHaveCSS('border-radius', '12px')
  const downloadLayout = await section.evaluate(bubble => {
    const header = bubble.querySelector('.detail-bubble__heading')!
    const action = bubble.querySelector('.detail-bubble__action')!
    const bounds = header.getBoundingClientRect()
    const download = bubble
      .querySelector('[aria-label="Download log"]')!
      .getBoundingClientRect()
    const copy = bubble
      .querySelector('[aria-label="Copy log"]')!
      .getBoundingClientRect()
    const style = getComputedStyle(header)
    return {
      inset: bounds.right - download.right,
      paddingLeft: parseFloat(style.paddingLeft),
      paddingRight: parseFloat(style.paddingRight),
      actionWidth: action.getBoundingClientRect().width,
      afterCopy: download.left >= copy.right,
      centred:
        Math.abs(
          bounds.top + bounds.height / 2 - download.top - download.height / 2
        ) < 1,
    }
  })
  // The shared single-row header places actions beside the title sub-row.
  expect(downloadLayout.paddingLeft).toBe(16)
  expect(downloadLayout.paddingRight).toBeGreaterThanOrEqual(
    downloadLayout.actionWidth + 16
  )
  expect(Math.round(downloadLayout.inset)).toBe(16)
  expect(downloadLayout.afterCopy).toBe(true)
  expect(downloadLayout.centred).toBe(true)
  await expect(
    section.getByRole('tab', { name: 'Properties', exact: true })
  ).toHaveAttribute('aria-selected', 'true')
  const darkest = await page.evaluate(() => {
    const probe = document.createElement('span')
    probe.style.backgroundColor = 'var(--color-base-100)'
    document.body.append(probe)
    const color = getComputedStyle(probe).backgroundColor
    probe.remove()
    return color
  })
  await expect(page.locator('.page-layout__main-chrome')).toHaveCSS(
    'background-color',
    darkest
  )
  await expect(page.locator('.page-layout__main-chrome')).toHaveCSS(
    'border-width',
    '0px'
  )
})

test('coalesces Live and Refresh through raw JSON size, body and formatting reads', async ({
  page,
}) => {
  let listRefreshes = 0
  await routeTelemetry(page, route => {
    if (route.request().postDataJSON().method === 'searchLogPage')
      listRefreshes++
    return route.fallback()
  })
  const body = '{"body":{"stringValue":"committed body"}}'
  const headers = {
    'Content-Type': 'application/json',
    'Content-Length': String(Buffer.byteLength(body)),
  }
  let head: Route | undefined
  let preview: Route | undefined
  let completed = false
  const failed: string[] = []
  page.on('requestfailed', request => {
    if (request.method() === 'GET' && request.url().includes('/export/logs/'))
      failed.push(request.url())
  })
  await page.route('**/export/logs/**', route => {
    if (completed)
      return route.fulfill({
        headers,
        body: route.request().method() === 'HEAD' ? '' : body,
      })
    if (route.request().method() === 'HEAD') head = route
    else preview = route
  })
  await page.getByRole('tab', { name: 'JSON', exact: true }).click()
  await expect.poll(() => !!head).toBe(true)
  await page.getByRole('button', { name: 'Live', exact: true }).click()
  for (let i = 0; i < 5; i++) await notifyDataChanged(page)
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  expect(listRefreshes).toBe(0)
  expect(failed).toEqual([])
  await head!.fulfill({ headers })
  await expect.poll(() => !!preview).toBe(true)
  await notifyDataChanged(page)
  expect(listRefreshes).toBe(0)
  expect(failed).toEqual([])
  completed = true
  await preview!.fulfill({ headers, body })
  await expect(page.locator('.raw-inspector .cm-content')).toContainText(
    'committed body'
  )
  await expect.poll(() => listRefreshes).toBe(1)
  expect(failed).toEqual([])
})

test('downloads exact JSON bytes with one activation from the signal header', async ({
  page,
}) => {
  const body = Buffer.from(
    '{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"doubleValue":-0.0}}]}]}]}\n'
  )
  let requestCount = 0
  let releaseResponse!: () => void
  const responseReady = new Promise<void>(resolve => {
    releaseResponse = resolve
  })
  await page.route(`**/export/logs/${logRef}`, async route => {
    requestCount++
    await responseReady
    await route.fulfill({
      contentType: 'application/json',
      body,
    })
  })
  const trigger = page.getByRole('button', { name: 'Download log' })
  const style = await trigger.evaluate(element => ({
    radius: parseFloat(getComputedStyle(element).borderTopLeftRadius),
    width: element.getBoundingClientRect().width,
  }))
  expect(style.radius).toBeGreaterThanOrEqual(style.width / 2)
  await trigger.focus()
  const downloaded = page.waitForEvent('download')
  await page.keyboard.press('Enter')
  try {
    await expect(trigger).toHaveAttribute('aria-busy', 'true')
    await expect(trigger).toBeFocused()
    await page.keyboard.press('Enter')
    await expect(page.getByRole('menu')).toHaveCount(0)
  } finally {
    releaseResponse()
  }
  const download = await downloaded
  expect(download.suggestedFilename()).toBe(`log-${logRef}.json`)
  const path = await download.path()
  expect(path).not.toBeNull()
  expect(await readFile(path!)).toEqual(body)
  await expect(trigger).toHaveAttribute('aria-busy', 'false')
  await expect(trigger).toBeFocused()
  expect(requestCount).toBe(1)
})

test('uses the shared tooltip style on hover and keyboard focus without clipping', async ({
  page,
}) => {
  const trigger = page.getByRole('button', {
    name: 'Download log',
    exact: true,
  })
  const buttonBox = (await trigger.boundingBox())!
  const titleBox = (await page
    .locator('[data-detail-section="log"] .detail-bubble__heading')
    .getByText('Log', { exact: true })
    .boundingBox())!
  expect(buttonBox.x).toBeGreaterThan(titleBox.x + titleBox.width)
  await expect(trigger).toHaveAttribute('data-tip', 'Download log')
  await expect(trigger).not.toHaveAttribute('title')
  await expect(trigger.locator('svg')).toHaveAttribute('aria-hidden', 'true')
  await trigger.hover()
  await expect
    .poll(() =>
      trigger.evaluate(button => getComputedStyle(button, '::before').opacity)
    )
    .toBe('1')
  await expect(trigger).toHaveClass(/tooltip-left/)
  const tooltipBounds = await trigger.evaluate(button => {
    const bubble = button.closest('.detail-bubble')!.getBoundingClientRect()
    const tip = getComputedStyle(button, '::before')
    const width = Number.parseFloat(tip.width)
    const buttonRect = button.getBoundingClientRect()
    return {
      overflowActionY: getComputedStyle(
        button.closest('.detail-bubble__action')!
      ).overflowY,
      fitsLeftOfButtonInsideBubble: buttonRect.left - width >= bubble.left,
      staysInsideRightBubbleEdge: buttonRect.left <= bubble.right,
    }
  })
  expect(tooltipBounds.overflowActionY).toBe('visible')
  expect(tooltipBounds.fitsLeftOfButtonInsideBubble).toBe(true)
  expect(tooltipBounds.staysInsideRightBubbleEdge).toBe(true)
  await page.mouse.move(0, 0)
  await trigger.focus()
  await page.keyboard.press('Tab')
  await page.keyboard.press('Shift+Tab')
  await expect(trigger).toBeFocused()
  await expect
    .poll(() =>
      trigger.evaluate(button => getComputedStyle(button, '::before').opacity)
    )
    .toBe('1')
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
  await expect
    .poll(() =>
      trigger.evaluate(button => getComputedStyle(button, '::before').opacity)
    )
    .toBe('0')
})

test('shows an export failure instead of downloading an error document', async ({
  page,
}) => {
  await page.route('**/export/logs/**', route =>
    route.fulfill({
      status: 404,
      contentType: 'text/plain',
      body: 'export record not found',
    })
  )
  const downloads: string[] = []
  page.on('download', download => downloads.push(download.suggestedFilename()))
  const trigger = page.getByRole('button', { name: 'Download log' })
  await trigger.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('alert')).toContainText('export record not found')
  await expect(trigger).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('alert')).toContainText('export record not found')
  expect(downloads).toEqual([])
})

test('export completion does not take focus back after the user moves it', async ({
  page,
}) => {
  let releaseResponse!: () => void
  const responseReady = new Promise<void>(resolve => {
    releaseResponse = resolve
  })
  await page.route('**/export/logs/**', async route => {
    await responseReady
    await route.fulfill({ contentType: 'application/json', body: '{}' })
  })
  const trigger = page.getByRole('button', { name: 'Download log' })
  await trigger.focus()
  const downloaded = page.waitForEvent('download')
  await page.keyboard.press('Enter')
  const elsewhere = page.getByRole('link', { name: /^Traces(?: \[|$)/ })
  try {
    await expect(trigger).toHaveAttribute('aria-busy', 'true')
    await elsewhere.focus()
  } finally {
    releaseResponse()
  }
  await downloaded
  await expect(trigger).toHaveAttribute('aria-busy', 'false')
  await expect(elsewhere).toBeFocused()
})
