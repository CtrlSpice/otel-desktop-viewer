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
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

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
  await noteInput.fill('Confirmed DNS retry regression')
  await noteInput.press('Enter')
  await expect(detailsTable.getByText('saved')).toBeVisible()
  await expect(
    detailsTable.getByRole('button', { name: 'Copy note' })
  ).toHaveCount(1)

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
