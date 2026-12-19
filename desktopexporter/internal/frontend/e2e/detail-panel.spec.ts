import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'
import type {
  LogFixture,
  TraceFixture,
} from '../src/test/fixtures/telemetry-fixture-types'

const traceId = '12345678901234567890123456789012'
const spanId = '1234567890123456'
const trace: TraceFixture = {
  traceId,
  traceStart: '1700000000000000000',
  resources: {
    0: {
      attributes: [
        {
          key: 'service.name',
          value: { kind: 'string', value: 'checkout-api' },
        },
      ],
      droppedAttributesCount: 0,
    },
  },
  scopes: {
    0: {
      name: 'test-scope',
      version: '1.2',
      attributes: [],
      droppedAttributesCount: 0,
    },
  },
  unplacedSpanCount: 0,
  spans: [
    {
      depth: 0,
      matched: true,
      spanData: {
        spanId,
        parentSpanId: null,
        traceState: '',
        flags: 0,
        name: 'detail target',
        kindCode: 1,
        kind: 'Internal',
        start: '0',
        dur: '1000000000',
        r: 0,
        s: 0,
        attributes: [],
        links: [],
        events: [
          {
            name: 'target event',
            timestamp: '1700000000500000000',
            attributes: [],
            droppedAttributesCount: 0,
          },
        ],
        droppedAttributesCount: 0,
        droppedEventsCount: 0,
        droppedLinksCount: 0,
        statusCodeValue: 0,
        statusCode: 'Unset',
        statusMessage: '',
      },
    },
  ],
}

for (const kind of ['event', 'log'] as const) {
  test(`${kind} marker reveals collapsed Events while Span stays open`, async ({
    page,
  }) => {
    await page.setViewportSize({ width: 1920, height: 1000 })
    await page.emulateMedia({ reducedMotion: 'reduce' })
    const linked = structuredClone(trace)
    // The selected card is taller than the Events viewport. Its heading must
    // remain visible rather than aligning the card's bottom or middle.
    linked.spans[0]!.spanData.events[0]!.attributes = Array.from(
      { length: 12 },
      (_, index) => ({
        key: `field.${index}`,
        value: { kind: 'string' as const, value: `value ${index}` },
      })
    )
    linked.spans[0]!.spanData.links.push({
      traceId,
      spanId,
      traceState: '',
      flags: 0,
      attributes: [],
      droppedAttributesCount: 0,
    })
    const logRef = '00000000-0000-0000-0000-000000000001'
    await routeTelemetry(page, async route => {
      const { id, method } = route.request().postDataJSON()
      const result =
        method === 'getTraceView'
          ? linked
          : method === 'searchTraceSummaries'
            ? [
                {
                  traceId,
                  hasRootSpan: true,
                  rootSpan: {
                    serviceName: 'checkout-api',
                    name: 'detail target',
                  },
                  startTime: trace.traceStart,
                  durationNs: '1000000000',
                  spanCount: 1,
                  errorCount: 0,
                },
              ]
            : method === 'getTraceLogSummaries'
              ? [
                  {
                    logRef,
                    spanId,
                    timestamp: '1700000000800000000',
                    severityText: 'WARN',
                    severityNumber: 13,
                    serviceName: 'checkout-api',
                    bodyPreview: 'Selected warning',
                    eventName: '',
                  },
                ]
              : method === 'getStats'
                ? {
                    storage: { sizeBytes: 0, maxSizeBytes: 0 },
                    traces: {
                      traceCount: 1,
                      spanCount: 1,
                      serviceCount: 1,
                      errorCount: 0,
                      lastReceived: null,
                    },
                    logs: { logCount: 1, errorCount: 0, lastReceived: null },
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
    await page.goto(`/traces/${traceId}?span=${spanId}`)
    const bar = page.locator('.waterfall-row__bar').first()
    const glyph = page.locator('.timeline-marker__circle').first()
    await expect(glyph).toBeVisible()
    const barBounds = (await bar.boundingBox())!
    const glyphBounds = (await glyph.boundingBox())!
    expect(glyphBounds.y + glyphBounds.height / 2).toBeCloseTo(
      barBounds.y + barBounds.height / 2,
      0
    )
    await page.evaluate(() => {
      const states: boolean[] = []
      Object.assign(window, { revealScrollStates: states })
      const scroll = Element.prototype.scrollIntoView
      Element.prototype.scrollIntoView = function (options) {
        if (
          this.id.startsWith('span-event-') ||
          this.id.startsWith('span-log-')
        ) {
          states.push(this.closest('details')?.open ?? false)
        }
        scroll.call(this, options)
      }
    })
    const stack = page.getByRole('region', {
      name: 'Span details',
      exact: true,
    })
    const span = stack.locator('[data-detail-section="span"] > details')
    const events = stack.locator('[data-detail-section="events"] > details')
    const links = stack.locator('[data-detail-section="links"] > details')
    await expect(span).toHaveAttribute('open')
    for (let attempt = 0; attempt < 2; attempt++) {
      await page.emulateMedia({
        reducedMotion: attempt ? 'no-preference' : 'reduce',
      })
      await events
        .locator(':scope > summary')
        .dispatchEvent('click', { detail: 1 })
      if (!attempt) await expect(events).not.toHaveAttribute('open')
      await page
        .getByRole('button', { name: `Select 1 ${kind}`, exact: true })
        .click()
      await expect(events).toHaveAttribute('open')
      await expect(span).toHaveAttribute('open')
      await expect(links).toHaveAttribute('open')
      const target =
        kind === 'event'
          ? events.getByRole('table', {
              name: 'Event target event',
              exact: true,
            })
          : events.locator(`#span-log-${logRef}`)
      await expect(target).toBeVisible()
      await expect(target).toBeInViewport()
      const card = events.locator(
        kind === 'event' ? '#span-event-0' : `#span-log-${logRef}`
      )
      const headingBounds = (await events
        .locator(':scope > summary')
        .boundingBox())!
      const cardBounds = (await card.boundingBox())!
      expect(cardBounds.y).toBeGreaterThanOrEqual(
        headingBounds.y + headingBounds.height - 1
      )
      expect(cardBounds.y).toBeLessThan(
        (await events.boundingBox())!.y + (await events.boundingBox())!.height
      )
      const scrollStates = await page.evaluate(
        () =>
          (window as Window & { revealScrollStates?: boolean[] })
            .revealScrollStates ?? []
      )
      expect(scrollStates.length).toBeGreaterThan(0)
      expect(scrollStates.every(Boolean)).toBe(true)
      // The native disclosure's queued event must not undo the stack reveal.
      await expect(events.locator(':scope > summary')).not.toHaveAttribute(
        'aria-disabled',
        'true'
      )
    }
  })
}

test('detail headers keep fixed order and resize without collapsing while retaining mounted state', async ({
  page,
}) => {
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  const linked = structuredClone(trace)
  linked.spans[0]!.spanData.events[0]!.attributes.push({
    key: 'nested',
    value: {
      kind: 'string',
      value: '{"outer":{"inner":{"value":"retained"}},"other":{"value":2}}',
    },
  })
  linked.spans[0]!.spanData.links.push({
    traceId,
    spanId,
    traceState: '',
    flags: 0,
    attributes: [],
    droppedAttributesCount: 0,
  })
  await routeTelemetry(page, async route => {
    const { id, method } = route.request().postDataJSON()
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id,
        result:
          method === 'getTraceView'
            ? linked
            : method === 'searchTraceSummaries'
              ? [
                  {
                    traceId,
                    hasRootSpan: true,
                    rootSpan: {
                      serviceName: 'checkout-api',
                      name: 'detail target',
                    },
                    startTime: trace.traceStart,
                    durationNs: '1000000000',
                    spanCount: 1,
                    errorCount: 0,
                  },
                ]
              : method === 'getStats'
                ? {
                    storage: { sizeBytes: 0, maxSizeBytes: 0 },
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
                    rejections: [],
                  }
                : method === 'discoverTelemetry'
                  ? { rows: [], truncated: false }
                  : [],
      },
    })
  })
  await page.goto(`/traces/${traceId}?span=${spanId}`)
  const stack = page.getByRole('region', { name: 'Span details', exact: true })
  const sections = stack.locator('.detail-bubble--resizable')
  const span = stack.locator('[data-detail-section="span"]')
  const events = stack.locator('[data-detail-section="events"]')
  const links = stack.locator('[data-detail-section="links"]')
  const top = events.locator(':scope > details > summary')
  const bottom = links.locator(':scope > details > summary')
  const open = (section: typeof span) => section.locator(':scope > details')
  const height = (section: typeof span) =>
    section.evaluate(element => element.getBoundingClientRect().height)
  const heading = (section: typeof span) =>
    section.locator(':scope > details > summary')
  async function drag(handle: typeof top, delta: number, reverse = false) {
    const rect = (await handle.boundingBox())!
    const x = rect.x + rect.width / 2
    const y = rect.y + rect.height / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    await page.mouse.move(x, y + delta, { steps: 8 })
    if (reverse) await page.mouse.move(x, y, { steps: 8 })
    await page.mouse.up()
  }
  async function anchored() {
    const bounds = (await stack.boundingBox())!
    const first = (await sections.first().boundingBox())!
    const last = (await sections.last().boundingBox())!
    expect(first.y).toBeCloseTo(bounds.y, 0)
    expect(last.y + last.height).toBeCloseTo(bounds.y + bounds.height, 0)
    expect(
      await stack.locator('.detail-bubble__disclosure[open]').count()
    ).toBeGreaterThan(0)
    expect(
      await sections.evaluateAll(nodes =>
        nodes.map(node => (node as HTMLElement).dataset.detailSection)
      )
    ).toEqual(['span', 'events', 'links'])
  }
  await expect(sections).toHaveCount(3)
  await expect(stack.getByRole('separator')).toHaveCount(0)
  await expect(span.locator(':scope > details > summary')).not.toHaveAttribute(
    'data-resize-before'
  )
  await expect(top).toHaveAttribute('data-resize-before')
  await anchored()
  await events.getByRole('button', { name: /target event/ }).click()
  const json = events.locator('[data-field="nested"] .json-editor')
  await json.locator('.cm-foldPlaceholder').first().click()
  const editor = await json.locator('.cm-editor').elementHandle()
  const folds = await json.locator('.cm-foldPlaceholder').count()
  // Native focus can scroll the sticky summary into view. Establish the reading
  // position after focusing, before testing keyboard collapse/reopen retention.
  await heading(events).focus()
  const scrollTop = await open(events).evaluate(async element => {
    element.scrollTop = 240
    await new Promise(requestAnimationFrame)
    return element.scrollTop
  })
  expect(scrollTop).toBeGreaterThan(0)
  await heading(events).press('Enter')
  await expect(open(events)).not.toHaveAttribute('open')
  await heading(events).press('Enter')
  await expect(open(events)).toHaveAttribute('open')
  expect(
    await json
      .locator('.cm-editor')
      .evaluate((node, original) => node === original, editor)
  ).toBe(true)
  await expect(json.locator('.cm-foldPlaceholder')).toHaveCount(folds)
  expect(await open(events).evaluate(element => element.scrollTop)).toBe(
    scrollTop
  )
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  await top.click()
  await expect(open(events)).not.toHaveAttribute('open')
  await expect(events).toHaveAttribute('data-detail-group', 'closed')
  await expect(top).toBeFocused()
  await top.click()
  await expect(open(events)).toHaveAttribute('open')
  await expect(events).toHaveAttribute('data-detail-group', 'open')
  expect(await events.evaluate(element => element.getAnimations().length)).toBe(
    0
  )
  // Events must track the pointer one-for-one while pushing Links down.
  for (const delta of [80, -80, 80, -80]) {
    const before = (await bottom.boundingBox())!
    const beforeHeights = await Promise.all([
      height(span),
      height(events),
      height(links),
    ])
    const x = before.x + before.width / 2
    const y = before.y + before.height / 2
    await page.mouse.move(x, y)
    await page.mouse.down()
    await page.mouse.move(x, y + delta, { steps: 5 })
    await expect(bottom).toHaveCSS('outline-style', 'none')
    await expect(open(links)).toHaveCSS('outline-style', 'none')
    expect((await bottom.boundingBox())!.y).toBeCloseTo(before.y + delta, 0)
    expect(await height(span)).toBeCloseTo(beforeHeights[0]!, 0)
    expect(await height(events)).toBeCloseTo(beforeHeights[1]! + delta, 0)
    expect(await height(links)).toBeCloseTo(beforeHeights[2]! - delta, 0)
    await page.mouse.up()
  }
  await page.emulateMedia({ reducedMotion: 'reduce' })
  // A long drag only takes space from Events. Reversing within the same
  // gesture restores the original sizes; release never changes disclosure.
  const cascadeHeights = await Promise.all([
    height(span),
    height(events),
    height(links),
  ])
  const cascadeHandle = (await bottom.boundingBox())!
  const cascadeX = cascadeHandle.x + cascadeHandle.width / 2
  const cascadeY = cascadeHandle.y + cascadeHandle.height / 2
  await page.mouse.move(cascadeX, cascadeY)
  await page.mouse.down()
  await page.mouse.move(cascadeX, cascadeY - cascadeHeights[1]! - 180, {
    steps: 12,
  })
  await expect(open(events)).toHaveAttribute('open')
  expect(await height(span)).toBeCloseTo(cascadeHeights[0]!, 0)
  expect(await height(links)).toBeGreaterThan(cascadeHeights[2]! + 100)
  await anchored()
  await page.mouse.move(cascadeX, cascadeY, { steps: 12 })
  await page.mouse.up()
  await expect(open(events)).toHaveAttribute('open')
  for (const [index, section] of [span, events, links].entries()) {
    expect(await height(section)).toBeCloseTo(cascadeHeights[index]!, 0)
  }
  // Growing Span clamps Events at its minimum. Links must not also shrink.
  const lowerHeight = await height(links)
  const eventHeight = await height(events)
  const topRect = (await top.boundingBox())!
  await page.mouse.move(
    topRect.x + topRect.width / 2,
    topRect.y + topRect.height / 2
  )
  await page.mouse.down()
  await page.mouse.move(
    topRect.x + topRect.width / 2,
    topRect.y + topRect.height / 2 + eventHeight,
    { steps: 8 }
  )
  expect(await height(events)).toBeGreaterThan(40)
  expect(await height(links)).toBeCloseTo(lowerHeight, 0)
  await page.mouse.up()
  await expect(open(events)).toHaveAttribute('open')
  expect(await height(links)).toBeCloseTo(lowerHeight, 0)
  await top.press('0')
  await expect(events).toHaveAttribute('data-detail-group', 'open')
  const initial = await height(span)
  await drag(top, -initial - 80, true)
  await expect(open(span)).toHaveAttribute('open')
  expect(await height(span)).toBeCloseTo(initial, 0)
  const beforeDragScroll = await open(events).evaluate(async element => {
    element.scrollTop = 120
    await new Promise(requestAnimationFrame)
    return element.scrollTop
  })
  expect(beforeDragScroll).toBeGreaterThan(0)
  await drag(bottom, -(await height(events)) - 80)
  await expect(open(events)).toHaveAttribute('open')
  await expect(top).toHaveAttribute('data-resize-before')
  await anchored()
  await heading(events).click()
  await expect(open(events)).not.toHaveAttribute('open')
  await expect(open(span)).toHaveAttribute('open')
  await expect(top).not.toHaveAttribute('data-resize-before')
  await anchored()
  // Closed headers do not resize or reopen through arrow keys.
  await heading(events).press('ArrowDown')
  await expect(open(events)).not.toHaveAttribute('open')
  await heading(events).press('Enter')
  await expect(open(events)).toHaveAttribute('open')
  expect(await open(events).evaluate(element => element.scrollTop)).toBe(
    beforeDragScroll
  )

  // The top section collapses while sibling sections stay open, and never closes from boundary resizing.
  await expect(heading(span)).not.toHaveAttribute('aria-disabled', 'true')
  await heading(span).press('Enter')
  await expect(open(span)).not.toHaveAttribute('open')
  await heading(span).press('Enter')
  await expect(open(span)).toHaveAttribute('open')
  await drag(top, -(await height(span)) - 200)
  await expect(open(span)).toHaveAttribute('open')
  expect(await height(span)).toBeGreaterThan(60)
  await top.press('Home')
  await expect(open(span)).toHaveAttribute('open')
  expect(await height(span)).toBeGreaterThan(60)
  await top.press('0')

  await top.focus()
  await top.press('End')
  await expect(open(links)).toHaveAttribute('open')
  await expect(open(events)).toHaveAttribute('open')
  await expect(top).toBeFocused()
  await anchored()
  await top.press('Enter')
  await expect(open(events)).not.toHaveAttribute('open')
  const retained = await open(span).elementHandle()
  // Collapse gives space to the nearest open section above and leaves one open.
  await heading(links).click()
  await expect(open(links)).not.toHaveAttribute('open')
  await expect(open(span)).toHaveAttribute('open')
  await expect(heading(span)).toHaveAttribute('aria-disabled', 'true')
  await heading(span).press('Enter')
  await expect(open(span)).toHaveAttribute('open')
  await expect(bottom).not.toHaveAttribute('data-resize-before')
  await bottom.press('ArrowUp')
  await expect(open(links)).not.toHaveAttribute('open')
  await heading(links).click()
  await expect(open(links)).toHaveAttribute('open')
  await expect(open(events)).not.toHaveAttribute('open')
  await expect(bottom).toHaveAttribute(
    'data-resize-before',
    (await span.getAttribute('id')) as string
  )
  expect(
    await sections.evaluateAll(nodes =>
      nodes.map(node => (node as HTMLElement).dataset.detailSection)
    )
  ).toEqual(['span', 'events', 'links'])
  await anchored()
  await heading(events).click()
  await expect(open(events)).toHaveAttribute('open')
  expect(
    await open(span).evaluate((node, original) => node === original, retained)
  ).toBe(true)
  await anchored()
  await bottom.focus()
  await bottom.press('End')
  await expect(open(links)).toHaveAttribute('open')
  await bottom.press('ArrowUp')
  await expect(open(links)).toHaveAttribute('open')
  await expect(bottom).toHaveCSS('outline-style', 'solid')
  await expect(bottom).toHaveCSS('outline-offset', '-3px')
  await expect(open(links)).toHaveCSS('outline-style', 'none')
  await anchored()
  await page.setViewportSize({ width: 1440, height: 650 })
  await anchored()
  const sizes = await page.evaluate(() =>
    localStorage.getItem('trace-detail-section-sizes')
  )
  await page.reload()
  await expect(sections).toHaveCount(3)
  expect(
    await page.evaluate(() =>
      localStorage.getItem('trace-detail-section-sizes')
    )
  ).toBe(sizes)
  await anchored()
})

test('associated logs reuse summary cards and open the full log without losing the range', async ({
  page,
}) => {
  const logRef = '00000000-0000-0000-0000-000000000001'
  const log: LogFixture = {
    logRef,
    timestamp: '1700000002500000000',
    observedTimestamp: '1700000002500000000',
    traceId,
    spanId,
    severityText: 'WARN',
    severityNumber: 13,
    body: { kind: 'string', value: 'Associated warning' },
    resource: trace.resources[0]!,
    scope: trace.scopes[0]!,
    attributes: Array.from({ length: 20 }, (_, index) => ({
      key: `sample.${index}`,
      value: {
        kind: 'string' as const,
        value: `Retained log attribute ${index}`,
      },
    })),
    droppedAttributesCount: 0,
    flags: 0,
    eventName: 'order.delayed',
  }
  const summary = {
    logRef,
    timestamp: log.timestamp,
    spanId,
    severityText: log.severityText,
    severityNumber: log.severityNumber,
    serviceName: 'checkout-api',
    bodyPreview: 'Associated warning',
    eventName: log.eventName,
  }
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'true')
  )
  function fixture(method: string, params?: { sql?: string }) {
    if (method === 'getTraceView')
      return {
        ...trace,
        spans: trace.spans.map(span => ({
          ...span,
          spanData: {
            ...span.spanData,
            links: [
              {
                traceId: 'linked-trace',
                spanId: 'linked-span',
                traceState: '',
                attributes: [],
                droppedAttributesCount: 0,
                flags: 0,
                summary: {
                  target: { name: 'consume order', serviceName: 'worker' },
                },
              },
            ],
          },
        })),
      }
    if (method === 'getTraceLogSummaries' || method === 'searchLogSummaries')
      return [summary]
    if (method === 'searchLogPage') return { total: 1, logs: [summary] }
    if (method === 'getLogErrorNavigation')
      return { count: 0, index: null, previous: null, next: null }
    if (method === 'getLog') return log
    if (method === 'searchTraceSummaries')
      return [
        {
          traceId,
          hasRootSpan: true,
          rootSpan: { serviceName: 'checkout-api', name: 'detail target' },
          startTime: trace.traceStart,
          durationNs: '1000000000',
          spanCount: 1,
          errorCount: 0,
        },
      ]
    if (method === 'getStats')
      return {
        storage: { sizeBytes: 0, maxSizeBytes: 0 },
        traces: {
          traceCount: 1,
          spanCount: 1,
          serviceCount: 1,
          errorCount: 0,
          lastReceived: null,
        },
        logs: { logCount: 1, errorCount: 0, lastReceived: null },
        metrics: { metricCount: 0, dataPointCount: 0, lastReceived: null },
        rejections: [],
      }
    if (
      method === 'query' &&
      params?.sql?.includes('with requested(trace_id, span_id)')
    ) {
      return {
        rows: [
          [
            traceId,
            spanId,
            'detail target',
            'checkout-api',
            '1700000000000000000',
            '1700000001000000000',
            0,
          ],
        ],
        truncated: false,
      }
    }
    if (method === 'discoverTelemetry') return { rows: [], truncated: false }
    return []
  }
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
      params?: { sql?: string }
    }
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result: fixture(request.method, request.params),
      },
    })
  })
  const tracePath = `/traces/${traceId}?span=${spanId}&log=${logRef}&start=0&end=2000000000000`
  await page.goto(tracePath)
  const associated = page.getByRole('region', { name: 'Log summary' })
  const card = associated.getByRole('button')
  await expect(card).toBeVisible()
  const selectedRow = page.locator('.waterfall-row[aria-selected="true"]')
  const outsideLog = selectedRow.getByRole('button', {
    name: 'Select 1 log outside timeline',
    exact: true,
  })
  await expect(outsideLog).toHaveClass(/timeline-marker--outside/)
  expect(
    await selectedRow
      .locator('.span-bar')
      .evaluate(element => (element as HTMLElement).style.width)
  ).toBe('100%')
  await outsideLog.hover()
  const preview = page.getByRole('dialog', { name: 'Span activity' })
  await expect(preview).toBeVisible()
  await expect(preview).toContainText('order.delayed')
  await expect(preview).toContainText('+2.500 s')
  await page.keyboard.press('Escape')
  await expect(selectedRow).toHaveCSS('border-radius', '12px')
  await expect(selectedRow).toHaveCSS('overflow', 'visible')
  const mainHeader = page.getByRole('region', {
    name: 'Trace waterfall',
    exact: true,
  })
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
  await expect(page.locator('.waterfall-view')).toHaveCSS(
    'background-color',
    darkest
  )
  await expect(mainHeader).toHaveCSS('border-radius', '12px')
  await expect(mainHeader).toHaveCSS(
    'background-color',
    await page
      .locator('.detail-bubble__heading')
      .first()
      .evaluate(element => getComputedStyle(element).backgroundColor)
  )
  await expect(card).toHaveClass(/signal-row/)
  await expect(card).toHaveClass(/signal-row--leading-icon/)
  await expect(card).toHaveAttribute('aria-pressed', 'true')
  await expect(card.locator('.signal-row__title-cluster')).toHaveAttribute(
    'title',
    'Associated warning'
  )
  await expect(card).toContainText('WARN (13)')
  await expect(card.locator('.signal-row__badge')).toHaveText('WARN (13)')
  await expect(card.locator('.signal-row__title')).toHaveText(
    'Associated warning'
  )
  await expect(card.locator('.log-card__service')).toHaveText(
    /^\s*checkout-api\s*order\.delayed\s*$/
  )
  await expect(associated.locator(':scope > div')).toHaveCount(0)
  await expect(card.locator('.signal-row__gutter')).toHaveCount(2)
  await expect(card.locator('.signal-row__date > .signal-date')).toHaveCount(1)
  await expect(card).toContainText('Associated warning')
  await card.evaluate(element => {
    element.style.width = '260px'
  })
  const truncatedTitle = await card.evaluate(element => {
    const header = element.querySelector('.signal-row__header')!
    const title = element.querySelector('.signal-row__title')!
    const headerRect = header.getBoundingClientRect()
    const titleRect = title.getBoundingClientRect()
    const bodyRect = element
      .querySelector('.log-card__service')!
      .getBoundingClientRect()
    const lineHeight = parseFloat(getComputedStyle(title).lineHeight)
    return {
      singleLine: titleRect.height <= lineHeight + 1,
      truncated: title.scrollWidth > title.clientWidth,
      headerBottom: headerRect.bottom,
      bodyTop: bodyRect.top,
    }
  })
  expect(truncatedTitle.singleLine).toBe(true)
  expect(truncatedTitle.truncated).toBe(true)
  expect(truncatedTitle.headerBottom).toBeLessThanOrEqual(
    truncatedTitle.bodyTop
  )
  await card.evaluate(element => {
    element.style.removeProperty('width')
  })
  const fields = page.getByRole('table', { name: 'Span fields' })
  const key = fields.locator('.detail-property__key').first()
  const primary = await key.evaluate(element => {
    const probe = document.createElement('span')
    probe.style.color = 'var(--color-primary)'
    element.append(probe)
    const color = getComputedStyle(probe).color
    probe.remove()
    return color
  })
  await expect(key).toHaveCSS('color', primary)
  await expect(fields.locator('.detail-property__value').first()).not.toHaveCSS(
    'color',
    primary
  )
  await expect(
    associated.getByText('order.delayed', { exact: true })
  ).toBeVisible()
  await expect(
    card.locator('.signal-row__date-end').getByText('+2.500 s', { exact: true })
  ).toBeVisible()
  await expect(associated.locator('table, details, [data-field]')).toHaveCount(
    0
  )
  const eventCard = page
    .getByRole('region', { name: 'Event target event' })
    .locator('button[aria-expanded]')
  const eventsHeading = page
    .locator('summary.detail-bubble__heading')
    .filter({ has: page.getByText('Events', { exact: true }) })
  await expect(eventsHeading).toHaveText('Events [2]')
  await expect(eventsHeading.getByLabel('2 events')).toHaveText('[2]')
  await expect(eventsHeading.locator('svg')).toHaveCount(1)
  await expect(eventCard).toHaveClass(/signal-row--leading-icon/)
  await expect(eventCard.locator('.signal-row__title-cluster')).toHaveText(
    'target event'
  )
  await expect(
    eventCard.locator('.signal-row__badge .disclosure-card__chevron')
  ).toHaveCount(1)
  await expect(eventCard).toHaveAttribute('aria-expanded', 'false')
  await eventCard.click()
  await expect(
    page.getByRole('table', { name: 'Event target event' })
  ).toBeVisible()
  const linkCard = page.getByRole('button', {
    name: 'consume order (worker) · Link 3 fields',
  })
  await expect(linkCard).toHaveAttribute('aria-expanded', 'false')
  await linkCard.focus()
  await page.keyboard.press('Enter')
  await expect(
    page.getByRole('table', { name: 'Link linked-trace' })
  ).toBeVisible()
  await expect(eventCard).toHaveAttribute('aria-expanded', 'true')
  await expect(
    page.getByRole('link', { name: 'linked-span', exact: true })
  ).toHaveAttribute(
    'href',
    '/traces/linked-trace?start=0&end=2000000000000&span=linked-span'
  )
  await expect(associated.getByRole('link', { name: 'Open log' })).toHaveCount(
    0
  )
  await card.focus()
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(`/logs/${logRef}?start=0&end=2000000000000`)
  const traceContext = page.getByRole('region', { name: 'Trace context' })
  await expect(traceContext).toBeVisible()
  await expect(traceContext.getByText('detail target')).toBeVisible()
  await expect(
    traceContext.getByRole('link', {
      name: `Open span ${spanId} in trace ${traceId}`,
    })
  ).toHaveAttribute(
    'href',
    `/traces/${traceId}?start=0&end=2000000000000&span=${spanId}`
  )
  await expect(page.getByRole('table', { name: 'Log fields' })).toBeVisible()
  const logScroll = page.locator('.log-detail-panel__scroll')
  await logScroll.evaluate(element => {
    element.scrollTop = element.scrollHeight
  })
  await expect
    .poll(() => logScroll.evaluate(element => element.scrollTop))
    .toBeGreaterThan(0)
  await page.getByRole('button', { name: 'Scroll log to top' }).click()
  await expect
    .poll(() => logScroll.evaluate(element => element.scrollTop))
    .toBe(0)
  await expect(page).toHaveURL(`/logs/${logRef}?start=0&end=2000000000000`)
  await page.goBack()
  await expect(page).toHaveURL(tracePath)
  await expect(card).toHaveAttribute('aria-pressed', 'true')
})

test('detail targets reopen the panel with independent native disclosures', async ({
  page,
}) => {
  const pageErrors: string[] = []
  page.on('pageerror', error => pageErrors.push(error.message))
  await page.setViewportSize({ width: 1920, height: 1000 })
  await page.emulateMedia({ reducedMotion: 'reduce' })
  await page.addInitScript(() =>
    localStorage.setItem('signal-detail:open', 'false')
  )
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    await route.fulfill({
      json: {
        jsonrpc: '2.0',
        id: request.id,
        result:
          request.method === 'getTraceView'
            ? trace
            : request.method === 'searchTraceSummaries'
              ? [
                  {
                    traceId,
                    hasRootSpan: true,
                    rootSpan: { serviceName: null, name: 'detail target' },
                    startTime: trace.traceStart,
                    durationNs: '1000000000',
                    spanCount: 1,
                    errorCount: 0,
                  },
                ]
              : request.method === 'getStats'
                ? {
                    storage: { sizeBytes: 0, maxSizeBytes: 0 },
                    traces: {
                      traceCount: 1,
                      spanCount: 1,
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
                : request.method === 'discoverTelemetry'
                  ? { rows: [], truncated: false }
                  : [],
      },
    })
  })
  await page.goto(`/traces/${traceId}?span=${spanId}`)
  const detail = page.locator('#signal-drawer-detail')
  const span = page
    .locator('.waterfall-row')
    .filter({ hasText: 'detail target' })
  await expect(span).toBeVisible()
  // Loading a selected trace must not override the persisted collapsed state.
  await expect(detail).toBeHidden()
  const fields = detail.locator('[data-detail-section="span"] > details')
  const activity = detail.locator('[data-detail-section="events"] > details')
  const links = detail.getByRole('region', { name: 'Links', exact: true })
  const darkestSurface = await page.evaluate(() => {
    const probe = document.createElement('div')
    probe.style.backgroundColor = 'var(--color-base-100)'
    document.body.append(probe)
    const colour = getComputedStyle(probe).backgroundColor
    probe.remove()
    return colour
  })
  await expect(fields).toHaveCSS('background-color', darkestSurface)
  await expect(fields).toHaveCSS('border-top-width', '0px')
  expect(
    await fields.evaluate(element =>
      parseFloat(getComputedStyle(element).borderTopLeftRadius)
    )
  ).toBeGreaterThan(0)
  for (let selection = 0; selection < 2; selection++) {
    await span.click()
    await expect(detail).toBeVisible()
    const views = detail.getByRole('tablist', { name: 'Detail view' })
    await expect(views.getByRole('tab')).toHaveCount(2)
    await expect(
      views.getByRole('tab', { name: 'Properties', exact: true })
    ).toHaveAttribute('aria-selected', 'true')
    await expect(
      views.getByRole('tab', { name: 'JSON', exact: true })
    ).toHaveAttribute('aria-selected', 'false')
    await expect(
      detail.getByRole('tabpanel', { name: 'Properties', exact: true })
    ).toBeVisible()
    await expect(fields.locator(':scope > summary')).toHaveText('Span · root')
    await expect(fields.locator('details')).toHaveCount(0)
    const table = fields.getByRole('table', { name: 'Span fields' })
    const resource = table.locator('[data-field="service.name"]')
    await expect(resource.locator('.detail-property__key')).toHaveText(
      'service.name · string'
    )
    await expect(resource.locator('.detail-property__origin')).toHaveText(
      'resource'
    )
    const scopeName = table
      .getByRole('button', { name: 'Copy name (scope)', exact: true })
      .locator('xpath=ancestor::tr[1]')
    await expect(scopeName.locator('.detail-property__key')).toHaveText(
      'name · string'
    )
    await expect(scopeName.locator('.detail-property__origin')).toHaveText(
      'scope'
    )
    await expect(
      detail.getByRole('region', { name: 'Span details' })
    ).toHaveCSS('padding-left', '0px')
    await expect(table.locator('td').first()).toHaveCSS('padding-left', '0px')
    await expect(fields).toHaveAttribute('open')
    await expect(activity).toHaveAttribute('open')
    await expect(activity.locator('details')).toHaveCount(0)
    await expect(links).toHaveCount(0)
    for (const section of [fields, activity]) {
      await expect(
        section.locator(':scope > .detail-bubble__heading')
      ).toBeInViewport({
        ratio: 1,
      })
    }
    await expect(fields).toHaveCSS('overflow-y', 'auto')
    await fields.evaluate(element => {
      element.scrollTop = element.scrollHeight
    })
    await expect(fields.locator(':scope > summary')).toBeInViewport({
      ratio: 1,
    })
    await fields.locator(':scope > summary').focus()
    await page.keyboard.press('Enter')
    await expect(fields).not.toHaveAttribute('open')
    await expect(activity).toHaveAttribute('open')
    await page.keyboard.press('Enter')
    await expect(fields).toHaveAttribute('open')
    await page.getByRole('button', { name: 'Collapse details' }).click()
    await expect(detail).toBeHidden()
  }
  for (let selection = 0; selection < 2; selection++) {
    const marker = page.getByRole('button', {
      name: 'Select 1 event',
      exact: true,
    })
    const beforeHover = page.url()
    await marker.hover()
    const preview = page.getByRole('dialog', { name: 'Span activity' })
    await expect(preview).toBeVisible()
    await expect(preview.getByText('Span event', { exact: true })).toBeVisible()
    await expect(detail).toBeHidden()
    await expect(page).toHaveURL(beforeHover)
    await marker.click()
    await expect(detail).toBeVisible()
    await expect(activity).toHaveAttribute('open')
    await expect(fields).toHaveAttribute('open')
    await expect(
      detail.getByRole('table', { name: 'Event target event' })
    ).toBeVisible()
    await activity.locator(':scope > summary').click()
    await expect(activity).not.toHaveAttribute('open')
    await expect(fields).toHaveAttribute('open')
    await activity.locator(':scope > summary').click()
    await page.getByRole('button', { name: 'Collapse details' }).click()
    await expect(detail).toBeHidden()
  }
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  await expect(span).toBeVisible()
  await expect(detail).toBeHidden()
  await routeTelemetry(page, async route => {
    const request = route.request().postDataJSON() as {
      id: number
      method: string
    }
    if (request.method !== 'getTraceView') return route.fallback()
    const clustered = structuredClone(trace)
    const events = clustered.spans[0]!.spanData.events
    events.push({ ...events[0]!, name: 'second event' })
    await route.fulfill({
      json: { jsonrpc: '2.0', id: request.id, result: clustered },
    })
  })
  await page.getByRole('button', { name: 'Refresh', exact: true }).click()
  const cluster = page.getByRole('button', {
    name: 'Open 2 events',
    exact: true,
  })
  const preview = page.getByRole('dialog', { name: 'Span activity' })
  const beforeHover = page.url()
  await cluster.hover()
  await expect(preview).toBeVisible()
  await expect(preview.getByText('Span event', { exact: true })).toHaveCount(2)
  await expect(detail).toBeHidden()
  await expect(page).toHaveURL(beforeHover)
  const waterfallTitle = page
    .getByRole('region', { name: 'Trace waterfall' })
    .locator('.pane-header__title')
  await preview.hover()
  await expect(preview).toBeVisible()
  await waterfallTitle.hover()
  await expect(preview).toBeHidden()
  await cluster.hover()
  await cluster.click()
  await waterfallTitle.hover()
  await expect(preview).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(preview).toBeHidden()
  await expect(cluster).toBeFocused()
  await cluster.hover()
  await preview.getByRole('button', { name: /second event/ }).click()
  await expect(
    detail.getByRole('table', { name: 'Event second event' })
  ).toBeVisible()
  await page.emulateMedia({ reducedMotion: 'no-preference' })
  const resize = activity.locator(':scope > summary')
  const sectionHeight = () =>
    fields.evaluate(
      element => element.parentElement!.getBoundingClientRect().height
    )
  const originalHeight = await sectionHeight()
  const handle = (await resize.boundingBox())!
  await page.mouse.move(
    handle.x + handle.width / 2,
    handle.y + handle.height / 2
  )
  await page.mouse.down()
  await page.mouse.move(
    handle.x + handle.width / 2,
    handle.y + handle.height / 2 - 50,
    { steps: 5 }
  )
  await page.mouse.up()
  await expect.poll(sectionHeight).toBeCloseTo(originalHeight - 50, 0)
  const pairHeight =
    (await sectionHeight()) +
    (await activity.evaluate(
      element => element.parentElement!.getBoundingClientRect().height
    ))
  const headerHeight = await fields
    .locator(':scope > summary')
    .evaluate(element => element.getBoundingClientRect().height)
  const savedHeight =
    originalHeight -
    50 +
    (pairHeight - headerHeight - (await resize.boundingBox())!.height) * 0.05
  await resize.focus()
  await resize.press('Shift+ArrowDown')
  await expect.poll(sectionHeight).toBeCloseTo(savedHeight, 0)
  await fields
    .locator(':scope > summary')
    .getByText('Span', { exact: true })
    .click()
  await expect(fields).not.toHaveAttribute('open')
  await expect(resize).not.toHaveAttribute('data-resize-before')
  await expect(resize).toHaveAttribute('aria-disabled', 'true')
  await fields
    .locator(':scope > summary')
    .getByText('Span', { exact: true })
    .click()
  await expect(fields).toHaveAttribute('open')
  await expect(resize).toHaveAttribute('data-resize-before')
  await expect.poll(sectionHeight).toBeCloseTo(savedHeight, 0)
  await fields.evaluate(async element => {
    await new Promise(requestAnimationFrame)
    await Promise.all(
      element
        .parentElement!.getAnimations()
        .map(animation => animation.finished)
    )
  })
  const reopenedHeight = await sectionHeight()
  expect(reopenedHeight).toBeGreaterThan(60)
  await page.reload()
  await span.click()
  await expect.poll(sectionHeight).toBeCloseTo(reopenedHeight, 0)
  await resize.focus()
  await resize.press('0')
  await expect
    .poll(() =>
      page.evaluate(() => localStorage.getItem('trace-detail-section-sizes'))
    )
    .toBe('{}')
  expect(pageErrors).toEqual([])
})
