import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

type RpcRequestBody = {
  readonly id?: number
  readonly method: string
  readonly params?: {
    readonly scopeKind?: string
    readonly evaluation?: string
    readonly scopeKey?: string
    readonly tag?: string
    readonly note?: string
    readonly runID?: string
    readonly caseID?: string
    readonly stepID?: string
  }
}

type StoredTagRecord = {
  tags: string[]
}

test('supports keyboard local tagging, note saving, unified live filters, and passes axe accessibility checks', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'dark' })

  const baseRunID = '0195b000-0000-7000-8000-000000000001'
  const candRunID = '0195b000-0000-7000-8000-000000000002'
  const baseCase1ID = '0195b000-0000-7000-8000-000000000101'
  const baseCase2ID = '0195b000-0000-7000-8000-000000000102'
  const candCase1ID = '0195b000-0000-7000-8000-000000000201'
  const candCase2ID = '0195b000-0000-7000-8000-000000000202'

  const tagsByScope = new Map<string, StoredTagRecord>([
    [`experiment\0\0${baseRunID}`, { tags: ['candidate'] }],
    [`case\0orca-bench-rca\0case-timeout`, { tags: ['flaky'] }],
  ])
  let setEvalNoteCalls = 0
  let failNextSetEvalNote = false
  const notesByScope = new Map<string, string>([
    [`case\0orca-bench-rca\0case-timeout`, 'Verify DNS backoff'],
  ])

  function scopeKeyFor(
    scopeKind: string,
    evaluation: string,
    scopeKey: string
  ): string {
    return `${scopeKind}\0${evaluation.trim()}\0${scopeKey.trim()}`
  }

  function currentTagsFor(
    scopeKind: string,
    evaluation: string,
    scopeKey: string
  ): string[] {
    return [
      ...(tagsByScope.get(scopeKeyFor(scopeKind, evaluation, scopeKey))?.tags ??
        []),
    ]
  }

  function currentNoteFor(
    scopeKind: string,
    evaluation: string,
    scopeKey: string
  ): string | null {
    return (
      notesByScope.get(scopeKeyFor(scopeKind, evaluation, scopeKey)) ?? null
    )
  }

  function buildCaseTagFacets() {
    const counts = new Map<string, number>()
    for (const key of ['case-timeout', 'case-ok']) {
      for (const tag of currentTagsFor('case', 'orca-bench-rca', key)) {
        counts.set(tag, (counts.get(tag) ?? 0) + 1)
      }
    }
    return [...counts.entries()].map(([tag, count]) => ({ tag, count }))
  }

  function buildTaggedCaseCount(): number {
    let count = 0
    for (const key of ['case-timeout', 'case-ok']) {
      const hasTags = currentTagsFor('case', 'orca-bench-rca', key).length > 0
      const hasNote = Boolean(
        currentNoteFor('case', 'orca-bench-rca', key)?.trim()
      )
      if (hasTags || hasNote) count++
    }
    return count
  }

  function makeSummary(
    id: string,
    name: string,
    model: string,
    failed: number
  ) {
    return {
      id,
      evaluation: 'orca-bench-rca',
      name,
      source: 'harbor',
      model,
      agent: 'codex-cli',
      observedTimestamp:
        id === baseRunID
          ? 1_700_000_200_000_000_000n
          : 1_700_000_300_000_000_000n,
      startTime: 1_700_000_100_000_000_000n,
      endTime: 1_700_000_220_000_000_000n,
      duration: 120_000_000_000n,
      caseCount: 2,
      resultCount: 2,
      passedCount: 2 - failed,
      failedCount: failed,
      hasPassRule: true,
      hasError: failed > 0,
      passRate: (2 - failed) / 2,
      toolCallCount: 2,
      hasToolError: failed > 0,
      localTags: currentTagsFor('experiment', '', id),
      localNote: currentNoteFor('experiment', '', id),
      taggedCaseCount: buildTaggedCaseCount(),
      availableLocalTags: buildCaseTagFacets(),
    }
  }

  function makeRunView(id: string) {
    const isBase = id === baseRunID
    const case1ID = isBase ? baseCase1ID : candCase1ID
    const case2ID = isBase ? baseCase2ID : candCase2ID
    const res1ID = isBase ? 'res-b1' : 'res-c1'
    const res2ID = isBase ? 'res-b2' : 'res-c2'
    const case1Passed = isBase
    return {
      run: makeSummary(
        id,
        isBase ? 'baseline-run' : 'candidate-run',
        isBase ? 'gpt-5' : 'claude-sonnet',
        isBase ? 0 : 1
      ),
      comparableRunIDs: [isBase ? candRunID : baseRunID],
      graders: ['reward'],
      storedFacets: [
        { key: 'category', value: 'networking', count: 1 },
        { key: 'category', value: 'routing', count: 1 },
        { key: 'difficulty', value: 'hard', count: 1 },
        { key: 'difficulty', value: 'easy', count: 1 },
      ],
      localTagFacets: buildCaseTagFacets(),
      cases: [
        {
          id: case1ID,
          sourceCaseID: 'case-timeout',
          compareKey: 'case-timeout',
          ordinal: 0,
          name: 'case-timeout',
          hasInput: true,
          metadata: {
            kind: 'map' as const,
            value: [
              {
                key: 'difficulty',
                value: { kind: 'string' as const, value: 'hard' },
              },
              {
                key: 'category',
                value: { kind: 'string' as const, value: 'networking' },
              },
            ],
          },
          hasError: !case1Passed,
          toolCallCount: 1,
          hasToolError: !case1Passed,
          localTags: currentTagsFor('case', 'orca-bench-rca', 'case-timeout'),
          localNote: currentNoteFor('case', 'orca-bench-rca', 'case-timeout'),
        },
        {
          id: case2ID,
          sourceCaseID: 'case-ok',
          compareKey: 'case-ok',
          ordinal: 1,
          name: 'case-ok',
          hasInput: true,
          metadata: {
            kind: 'map' as const,
            value: [
              {
                key: 'difficulty',
                value: { kind: 'string' as const, value: 'easy' },
              },
              {
                key: 'category',
                value: { kind: 'string' as const, value: 'routing' },
              },
            ],
          },
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
          localTags: currentTagsFor('case', 'orca-bench-rca', 'case-ok'),
          localNote: currentNoteFor('case', 'orca-bench-rca', 'case-ok'),
        },
      ],
      results: [
        {
          id: res1ID,
          caseID: case1ID,
          ordinal: 0,
          status: case1Passed ? 'passed' : 'failed',
          hasError: !case1Passed,
          toolCallCount: 1,
          hasToolError: !case1Passed,
        },
        {
          id: res2ID,
          caseID: case2ID,
          ordinal: 0,
          status: 'passed',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${res1ID}-g`,
          resultID: res1ID,
          caseID: case1ID,
          name: 'reward',
          rawName: 'reward',
          grader: 'verifier',
          score: case1Passed ? 1 : 0,
          passed: case1Passed,
        },
        {
          id: `${res2ID}-g`,
          resultID: res2ID,
          caseID: case2ID,
          name: 'reward',
          rawName: 'reward',
          grader: 'verifier',
          score: 1,
          passed: true,
        },
      ],
      steps: [],
    }
  }

  function makeCaseDetail(requestedCaseID: string) {
    const isTimeout =
      requestedCaseID === baseCase1ID || requestedCaseID === candCase1ID
    const compareKey = isTimeout ? 'case-timeout' : 'case-ok'
    return {
      case: {
        id: isTimeout ? baseCase1ID : baseCase2ID,
        sourceCaseID: compareKey,
        compareKey,
        ordinal: isTimeout ? 0 : 1,
        name: compareKey,
        input: {
          kind: 'string' as const,
          value: isTimeout ? 'Debug DNS retry timeout' : 'Check healthy route',
        },
        localTags: currentTagsFor('case', 'orca-bench-rca', compareKey),
        localNote: currentNoteFor('case', 'orca-bench-rca', compareKey),
      },
      runs: [
        {
          runID: baseRunID,
          evaluation: 'orca-bench-rca',
          name: 'baseline-run',
          source: 'harbor',
          model: 'gpt-5',
          agent: 'codex-cli',
          observedTimestamp: 1_700_000_200_000_000_000n,
          caseFound: true,
          caseID: isTimeout ? baseCase1ID : baseCase2ID,
          caseOrdinal: isTimeout ? 0 : 1,
          caseName: compareKey,
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          runID: candRunID,
          evaluation: 'orca-bench-rca',
          name: 'candidate-run',
          source: 'harbor',
          model: 'claude-sonnet',
          agent: 'codex-cli',
          observedTimestamp: 1_700_000_300_000_000_000n,
          caseFound: true,
          caseID: isTimeout ? candCase1ID : candCase2ID,
          caseOrdinal: isTimeout ? 0 : 1,
          caseName: compareKey,
          hasError: isTimeout,
          toolCallCount: 1,
          hasToolError: isTimeout,
        },
      ],
      results: [
        {
          runID: baseRunID,
          id: isTimeout ? 'res-b1' : 'res-b2',
          caseID: isTimeout ? baseCase1ID : baseCase2ID,
          ordinal: 0,
          status: 'passed',
          hasError: false,
          output: { kind: 'string' as const, value: 'Resolved cleanly' },
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          runID: candRunID,
          id: isTimeout ? 'res-c1' : 'res-c2',
          caseID: isTimeout ? candCase1ID : candCase2ID,
          ordinal: 0,
          status: isTimeout ? 'failed' : 'passed',
          hasError: isTimeout,
          errorMessage: isTimeout ? 'Upstream DNS timeout' : null,
          output: {
            kind: 'string' as const,
            value: isTimeout ? 'Timed out' : 'Resolved cleanly',
          },
          toolCallCount: 1,
          hasToolError: isTimeout,
        },
      ],
      grades: [
        {
          runID: baseRunID,
          id: isTimeout ? 'gb1' : 'gb2',
          resultID: isTimeout ? 'res-b1' : 'res-b2',
          caseID: isTimeout ? baseCase1ID : baseCase2ID,
          name: 'reward',
          rawName: 'reward',
          grader: 'verifier',
          passed: true,
          score: 1,
        },
        {
          runID: candRunID,
          id: isTimeout ? 'gc1' : 'gc2',
          resultID: isTimeout ? 'res-c1' : 'res-c2',
          caseID: isTimeout ? candCase1ID : candCase2ID,
          name: 'reward',
          rawName: 'reward',
          grader: 'verifier',
          passed: !isTimeout,
          score: isTimeout ? 0 : 1,
        },
      ],
      steps: [],
    }
  }

  await routeTelemetry(page, route => {
    // SAFETY: route.request().postDataJSON() decodes the viewer's JSON-RPC or POST body.
    const req = route.request().postDataJSON() as RpcRequestBody
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: req.id,
          result: {
            storage: { sizeBytes: 1024, maxSizeBytes: 2_000_000_000 },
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
          },
        },
      })
    }
    if (req.method === 'getEvalAttributeDefinitions') {
      return route.fulfill({ json: { result: [] } })
    }
    if (req.method === 'searchEvalRunSummaries') {
      return route.fulfill({
        json: {
          result: [
            makeSummary(baseRunID, 'baseline-run', 'gpt-5', 0),
            makeSummary(candRunID, 'candidate-run', 'claude-sonnet', 1),
          ],
        },
      })
    }
    if (req.method === 'getEvalRunView') {
      const requestedRunID = String(req.params?.runID ?? baseRunID)
      return route.fulfill({ json: { result: makeRunView(requestedRunID) } })
    }
    if (req.method === 'getEvalCase') {
      const requestedCaseID = String(req.params?.caseID ?? baseCase1ID)
      return route.fulfill({
        json: { result: makeCaseDetail(requestedCaseID) },
      })
    }
    if (req.method === 'getEvalStepErrorFacets') {
      return route.fulfill({
        json: {
          result: {
            totalFailingSteps: 0,
            totalAffectedCases: 0,
            toolFacets: [],
            errorPatterns: [],
            matches: [],
          },
        },
      })
    }
    if (req.method === 'listEvalTags') {
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: req.id,
          result: {
            tags: buildCaseTagFacets().map(f => ({
              tag: f.tag,
              scopeKind: 'case',
              count: f.count,
              lastUsedAt: 1700000300,
            })),
          },
        },
      })
    }
    if (req.method === 'addEvalTag') {
      const scopeKind = String(req.params?.scopeKind ?? 'case')
      const evaluation = String(req.params?.evaluation ?? '')
      const scopeKey = String(req.params?.scopeKey ?? '')
      const normalized = String(req.params?.tag ?? '')
        .trim()
        .replace(/\s+/g, ' ')
        .toLowerCase()
      const key = scopeKeyFor(scopeKind, evaluation, scopeKey)
      const prev = tagsByScope.get(key)?.tags ?? []
      const next = prev.includes(normalized) ? prev : [...prev, normalized]
      tagsByScope.set(key, { tags: next })
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: req.id,
          result: {
            scopeKind,
            evaluation,
            scopeKey,
            tag: normalized,
            tags: next,
            updatedAt: 1700000301,
          },
        },
      })
    }
    if (req.method === 'removeEvalTag') {
      const scopeKind = String(req.params?.scopeKind ?? 'case')
      const evaluation = String(req.params?.evaluation ?? '')
      const scopeKey = String(req.params?.scopeKey ?? '')
      const tag = String(req.params?.tag ?? '')
      const key = scopeKeyFor(scopeKind, evaluation, scopeKey)
      const prev = tagsByScope.get(key)?.tags ?? []
      const next = prev.filter(t => t !== tag)
      tagsByScope.set(key, { tags: next })
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: req.id,
          result: {
            scopeKind,
            evaluation,
            scopeKey,
            tags: next,
            updatedAt: 1700000302,
          },
        },
      })
    }
    if (req.method === 'setEvalNote') {
      setEvalNoteCalls += 1
      if (failNextSetEvalNote) {
        failNextSetEvalNote = false
        return route.fulfill({
          status: 500,
          body: 'Failed to persist local note',
        })
      }
      const scopeKind = String(req.params?.scopeKind ?? 'case')
      const evaluation = String(req.params?.evaluation ?? '')
      const scopeKey = String(req.params?.scopeKey ?? '')
      const trimmed = String(req.params?.note ?? '').trim()
      const key = scopeKeyFor(scopeKind, evaluation, scopeKey)
      if (trimmed) notesByScope.set(key, trimmed)
      else notesByScope.delete(key)
      return route.fulfill({
        json: {
          jsonrpc: '2.0',
          id: req.id,
          result: {
            scopeKind,
            evaluation,
            scopeKey,
            note: trimmed,
            updatedAt: 1700000303,
          },
        },
      })
    }
    return route.fulfill({ json: { jsonrpc: '2.0', id: req.id, result: [] } })
  })

  await page.goto(`/evals/${baseRunID}`)

  // Run card shows subtle tag indicator cleanly.
  const baseCard = page.locator(`[data-run-id="${baseRunID}"]`)
  await expect(baseCard).toContainText('candidate [1 tagged]')

  // Tree row displays muted inline tag text with zero borders.
  const grid = page.getByRole('treegrid')
  const timeoutRow = grid.locator(`tr[data-eval-row-id="case:${baseCase1ID}"]`)
  await expect(timeoutRow).toContainText('flaky')
  const inlineTagWrap = timeoutRow.locator('.eval-tree-local-tags')
  await expect(inlineTagWrap).toHaveCSS('border-top-width', '0px')

  // Open unified Case filter popover and verify Outcomes, Local tags, Metadata, zero Apply button, and live filter.
  await page.getByRole('button', { name: 'Case filter', exact: true }).click()
  const popover = page.getByRole('group', { name: 'Case filter options' })
  await expect(popover).toBeVisible()
  await expect(popover.getByRole('button', { name: 'Apply' })).toHaveCount(0)
  await expect(popover.getByText('Outcomes', { exact: true })).toBeVisible()
  await expect(popover.getByText('Local tags', { exact: true })).toBeVisible()
  await expect(popover.getByText('Metadata', { exact: true })).toBeVisible()

  await popover.getByRole('button', { name: 'difficulty: hard [1]' }).click()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${baseCase2ID}"]`)
  ).toHaveCount(0)

  const singleRunOpenPopoverAxe = await new AxeBuilder({ page })
    .include('#app')
    .analyze()
  expect(singleRunOpenPopoverAxe.violations).toEqual([])

  await popover.getByRole('button', { name: 'Clear case filters' }).click()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${baseCase2ID}"]`)
  ).toHaveCount(1)

  // Single-run uses a single DetailBubble ("Result") with inline input and zero nested tabs/summaries.
  const detailsRegion = page.getByRole('region', {
    name: 'Evaluation details',
  })
  await expect(detailsRegion.getByRole('tab')).toHaveCount(0)
  await expect(detailsRegion.locator('[data-detail-section]')).toHaveCount(1)
  await expect(
    detailsRegion.locator('summary.detail-bubble__heading')
  ).toHaveCount(1)
  await expect(
    detailsRegion.locator('summary.detail-bubble__heading')
  ).toContainText('Result')
  await expect(
    detailsRegion.getByRole('table', { name: 'Test case fields' })
  ).toContainText('Debug DNS retry timeout')

  // Keyboard-only tagging and note saving inside Detail pane.
  const detailsTable = page.getByRole('table', { name: 'Local annotations' })
  await expect(
    detailsTable.locator('.detail-pair__value--clamped')
  ).toHaveCount(0)
  await detailsTable.getByRole('button', { name: 'add tag' }).click()
  const tagSurface = detailsTable.locator('.eval-tag-input-surface')
  await expect(tagSurface).toHaveCSS('height', '32px')
  const tagInput = detailsTable.getByRole('textbox', { name: 'Add local tag' })
  await tagInput.fill('Bad Grader')
  await tagInput.press('Enter')
  await expect(timeoutRow).toContainText('flaky, bad grader')

  async function expectNoteTooltipWithinBounds(
    button: ReturnType<typeof page.locator>
  ) {
    await button.hover()
    await expect
      .poll(() =>
        button.evaluate(el => getComputedStyle(el, '::before').opacity)
      )
      .toBe('1')
    const bounds = await button.evaluate(el => {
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
      const disclosureEl = el.closest('.detail-bubble__disclosure')!
      const disclosure = disclosureEl.getBoundingClientRect()
      const headingEl = disclosureEl.querySelector(
        ':scope > summary.detail-bubble__heading'
      )
      const headingBottom =
        headingEl && headingEl.getBoundingClientRect().height > 0
          ? headingEl.getBoundingClientRect().bottom
          : disclosure.top
      const section = el
        .closest('[data-detail-section]')!
        .getBoundingClientRect()
      return {
        left,
        top,
        right: left + width,
        bottom: top + height,
        disclosureLeft: disclosure.left,
        disclosureTop: disclosure.top,
        disclosureRight: disclosure.right,
        disclosureBottom: disclosure.bottom,
        headingBottom,
        sectionLeft: section.left,
        sectionTop: section.top,
        sectionRight: section.right,
        sectionBottom: section.bottom,
        viewportWidth: window.innerWidth,
        viewportHeight: window.innerHeight,
      }
    })

    expect(bounds.left).toBeGreaterThanOrEqual(bounds.disclosureLeft - 0.5)
    expect(bounds.right).toBeLessThanOrEqual(bounds.disclosureRight + 0.5)
    expect(bounds.top).toBeGreaterThanOrEqual(bounds.disclosureTop - 0.5)
    expect(bounds.top).toBeGreaterThanOrEqual(bounds.headingBottom - 0.5)
    expect(bounds.bottom).toBeLessThanOrEqual(bounds.disclosureBottom + 0.5)
    expect(bounds.left).toBeGreaterThanOrEqual(bounds.sectionLeft - 0.5)
    expect(bounds.right).toBeLessThanOrEqual(bounds.sectionRight + 0.5)
    expect(bounds.top).toBeGreaterThanOrEqual(bounds.sectionTop - 0.5)
    expect(bounds.bottom).toBeLessThanOrEqual(bounds.sectionBottom + 0.5)
    expect(bounds.left).toBeGreaterThanOrEqual(0)
    expect(bounds.right).toBeLessThanOrEqual(bounds.viewportWidth)
    expect(bounds.top).toBeGreaterThanOrEqual(0)
    expect(bounds.bottom).toBeLessThanOrEqual(bounds.viewportHeight)
  }

  const noteInput = detailsTable.getByRole('textbox', {
    name: 'Local triage note',
  })
  await expect(
    detailsTable.locator('.detail-property__card.item-state')
  ).toHaveCount(0)
  await expect(
    detailsTable.getByRole('button', { name: 'Copy note' })
  ).toHaveCount(1)
  await expect(detailsTable.locator('.eval-note-surface')).not.toHaveClass(
    /eval-note-surface--multiline/
  )

  // Clean note hides Discard/Apply, spans full row width, and normalizes stray whitespace on blur.
  await expect(
    detailsTable.getByRole('button', { name: 'Discard note changes' })
  ).toHaveCount(0)
  await expect(
    detailsTable.getByRole('button', { name: 'Apply note' })
  ).toHaveCount(0)
  const cleanNoteWidth = await detailsTable
    .locator('.eval-note-row')
    .evaluate(row => {
      const surface = row.querySelector('.eval-note-surface')!
      return {
        rowWidth: row.getBoundingClientRect().width,
        surfaceWidth: surface.getBoundingClientRect().width,
      }
    })
  expect(cleanNoteWidth.surfaceWidth).toBeCloseTo(cleanNoteWidth.rowWidth, 1)

  const initialNote = await noteInput.inputValue()
  await noteInput.fill(`  ${initialNote}  `)
  await expect(
    detailsTable.getByRole('button', { name: 'Apply note' })
  ).toHaveCount(0)
  await noteInput.press('Tab')
  await expect(noteInput).toHaveValue(initialNote)
  expect(setEvalNoteCalls).toBe(0)

  // Dirty edit does NOT save on blur, hides buttons when reverted manually, and prevents clipped tooltips.
  await noteInput.fill('Temporary draft')
  const discardSingle = detailsTable.getByRole('button', {
    name: 'Discard note changes',
  })
  const applySingle = detailsTable.getByRole('button', { name: 'Apply note' })
  await expect(discardSingle).toBeEnabled()
  await expect(applySingle).toBeEnabled()
  await noteInput.press('Tab')
  expect(setEvalNoteCalls).toBe(0)
  await expect(applySingle).toBeEnabled()

  // Over-limit note enables Discard and disables Apply, then Escape or Discard restores baseline cleanly.
  await noteInput.fill('x'.repeat(2005))
  await expect(
    detailsTable.getByText('Notes must be 2000 characters or fewer.')
  ).toBeVisible()
  await expect(discardSingle).toBeEnabled()
  await expect(applySingle).toBeDisabled()
  await discardSingle.click()
  await expect(noteInput).toHaveValue(initialNote)
  await expect(applySingle).toHaveCount(0)

  // Edit back to saved hides buttons immediately without clicking.
  await noteInput.fill('Transient change')
  await expect(applySingle).toBeEnabled()
  await noteInput.fill(initialNote)
  await expect(applySingle).toHaveCount(0)

  // Shift+Enter keeps multiline without saving, tooltips stay unclipped, and Control+Enter commits.
  await noteInput.fill('Confirmed DNS retry regression')
  await noteInput.press('Shift+Enter')
  await noteInput.pressSequentially('Observed across 3 retries')
  expect(setEvalNoteCalls).toBe(0)
  await expect(detailsTable.locator('.eval-note-row')).toHaveClass(
    /eval-note-row--multiline/
  )
  await expectNoteTooltipWithinBounds(discardSingle)
  await expectNoteTooltipWithinBounds(applySingle)

  const dirtySingleAxe = await new AxeBuilder({ page })
    .include('#app')
    .analyze()
  expect(dirtySingleAxe.violations).toEqual([])

  await noteInput.press('Control+Enter')
  await expect.poll(() => setEvalNoteCalls).toBe(1)
  await expect(applySingle).toHaveCount(0)
  await expect(noteInput).toHaveValue(
    'Confirmed DNS retry regression\nObserved across 3 retries'
  )

  await noteInput.fill('Confirmed DNS retry regression')
  await noteInput.press('Enter')
  await expect.poll(() => setEvalNoteCalls).toBe(2)
  await expect(applySingle).toHaveCount(0)
  await expect(detailsTable.getByText('saved')).toHaveCount(0)
  await expect(
    detailsTable.getByRole('button', { name: 'Copy note' })
  ).toHaveCount(1)

  // Soft-wrapped single-line note (no newline) activates multiline radius and top-right alignment.
  await noteInput.fill(
    'Confirmed DNS retry regression across multiple retries and nodes without any newline'
  )
  await expect(detailsTable.locator('.eval-note-row')).toHaveClass(
    /eval-note-row--multiline/
  )
  await expect(detailsTable.locator('.eval-note-surface')).toHaveClass(
    /eval-note-surface--multiline/
  )
  await expect(detailsTable.locator('.eval-note-surface')).toHaveCSS(
    'border-radius',
    '12px'
  )
  const softWrapTopAlign = await detailsTable
    .locator('.eval-note-row')
    .evaluate(row => {
      const surface = row.querySelector('.eval-note-surface')!
      const applyBtn = row.querySelector('[aria-label="Apply note"]')!
      return {
        surfaceTop: surface.getBoundingClientRect().top,
        applyTop: applyBtn.getBoundingClientRect().top,
      }
    })
  expect(
    Math.abs(softWrapTopAlign.applyTop - softWrapTopAlign.surfaceTop)
  ).toBeLessThanOrEqual(1)

  // Scrolling Local triage note right under sticky DetailBubble heading at a tight viewport still keeps tooltips unclipped.
  await page.setViewportSize({ width: 1280, height: 500 })
  await detailsRegion.locator('.detail-bubble__disclosure').evaluate(el => {
    el.scrollTop = el.scrollHeight
  })
  await expectNoteTooltipWithinBounds(discardSingle)
  await expectNoteTooltipWithinBounds(applySingle)
  await detailsRegion.locator('.detail-bubble__disclosure').evaluate(el => {
    const heading = el
      .querySelector(':scope > summary.detail-bubble__heading')!
      .getBoundingClientRect()
    const row = el.querySelector('.eval-note-row')!.getBoundingClientRect()
    el.scrollTop += row.top - heading.bottom - 14
  })
  await expectNoteTooltipWithinBounds(discardSingle)
  await expectNoteTooltipWithinBounds(applySingle)
  await page.setViewportSize({ width: 1280, height: 720 })

  // HTTP 500 on Enter commit preserves unsaved note draft, shows error, and clears error after case switch.
  failNextSetEvalNote = true
  await noteInput.fill('Unsaved failed note draft')
  await noteInput.focus()
  await noteInput.press('Enter')
  await expect.poll(() => setEvalNoteCalls).toBe(3)
  await expect(detailsTable.getByRole('alert')).toContainText(
    'HTTP error! status: 500'
  )
  await expect(noteInput).toHaveValue('Unsaved failed note draft')
  await expect(discardSingle).toBeEnabled()
  await expect(applySingle).toBeEnabled()
  await discardSingle.click()
  await expect(noteInput).toHaveValue('Confirmed DNS retry regression')

  // Switching away clears stale error on the previous case.
  failNextSetEvalNote = true
  await noteInput.fill('Transient error draft')
  await noteInput.press('Enter')
  await expect.poll(() => setEvalNoteCalls).toBe(4)
  await expect(detailsTable.getByRole('alert')).toContainText(
    'HTTP error! status: 500'
  )
  const okRow = grid.locator(`tr[data-eval-row-id="case:${baseCase2ID}"]`)
  await okRow.click()
  await expect(
    detailsTable.locator('.detail-property__card.item-state')
  ).toHaveCount(0)
  await expect(
    detailsTable.getByRole('button', { name: 'Copy tags' })
  ).toHaveCount(0)
  await expect(
    detailsTable.getByRole('button', { name: 'Copy note' })
  ).toHaveCount(0)
  await timeoutRow.click()
  await expect(detailsTable.getByRole('alert')).toHaveCount(0)
  await expect(noteInput).toHaveValue('Confirmed DNS retry regression')

  const singleRunDetailAxe = await new AxeBuilder({ page })
    .include('#app')
    .analyze()
  expect(singleRunDetailAxe.violations).toEqual([])

  // Enter Compare mode and verify shared annotation qualifier and Compare filter popover.
  const candRunCard = page.locator(`[data-run-id="${candRunID}"]`)
  await candRunCard.hover()
  await candRunCard
    .getByRole('checkbox', { name: 'Compare candidate-run' })
    .click()

  const compareAnnotations = page.getByRole('table', {
    name: 'Local annotations',
  })
  await expect(compareAnnotations).toContainText('local · across 2 runs')
  await expect(compareAnnotations).toContainText('bad grader')

  // Compare mode Local triage note uses inline Discard/Apply cleanly with zero tooltip clipping.
  const compareNoteInput = compareAnnotations.getByRole('textbox', {
    name: 'Local triage note',
  })
  await expect(
    compareAnnotations.getByRole('button', { name: 'Apply note' })
  ).toHaveCount(0)
  await compareNoteInput.fill('Shared compare draft')
  const compareDiscard = compareAnnotations.getByRole('button', {
    name: 'Discard note changes',
  })
  const compareApply = compareAnnotations.getByRole('button', {
    name: 'Apply note',
  })
  await expectNoteTooltipWithinBounds(compareDiscard)
  await expectNoteTooltipWithinBounds(compareApply)
  await compareNoteInput.focus()
  await page.keyboard.press('Escape')
  await expect(compareNoteInput).toHaveValue('Confirmed DNS retry regression')
  await expect(compareApply).toHaveCount(0)

  await compareNoteInput.fill('Confirmed compare regression')
  await compareApply.click()
  await expect.poll(() => setEvalNoteCalls).toBe(5)
  await expect(compareApply).toHaveCount(0)

  const compareRegion = page.getByRole('region', {
    name: 'Evaluation comparison details',
  })
  await expect(compareRegion.getByRole('tab')).toHaveCount(0)
  await expect(compareRegion.locator('[data-detail-section]')).toHaveCount(1)
  await expect(
    compareRegion.locator('summary.detail-bubble__heading')
  ).toHaveCount(1)
  await expect(
    compareRegion.locator('summary.detail-bubble__heading')
  ).toContainText('Results')
  await expect(
    compareRegion.getByRole('table', { name: 'Test case input' })
  ).toContainText('Debug DNS retry timeout')

  await page.getByRole('button', { name: 'Outcomes', exact: true }).click()
  const outcomesPopover = page.getByRole('group', { name: 'Outcomes options' })
  await expect(
    outcomesPopover.getByRole('button', { name: 'Apply' })
  ).toHaveCount(0)
  await expect(
    outcomesPopover.getByRole('button', { name: 'Local tag bad grader [1]' })
  ).toBeVisible()
  await expect(candRunCard.locator('.eval-run-card__inline-action')).toHaveCSS(
    'opacity',
    '0'
  )

  const compareAxe = await new AxeBuilder({ page }).include('#app').analyze()
  expect(compareAxe.violations).toEqual([])
})
