import AxeBuilder from '@axe-core/playwright'
import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'
import { themeRgb } from './theme-colours'

test('renders collapsible Pareto overview with log X-axis, 2D brush-to-compare, Compare Pass^k/Pass@1 columns, and non-clipped 239 hubs', async ({
  page,
}) => {
  const runAID = '0195a100-0000-7000-8000-000000000001'
  const runBID = '0195a100-0000-7000-8000-000000000002'
  const runCID = '0195a100-0000-7000-8000-000000000003'
  const case1SourceID = 'case-steady'
  const case2SourceID = 'case-flaky'

  const makeStepsForCase = (
    runID: string,
    caseID: string,
    resultID: string,
    count: number
  ) =>
    Array.from({ length: count }, (_, idx) => ({
      id: `${runID}-st-${idx}`,
      resultID,
      caseID,
      ordinal: idx,
      kind: 'tool' as const,
      name: `step_${idx}`,
      status: 'ok',
      hasError: false,
      totalTokens: 1_200n + BigInt(idx * 5),
      inputTokens: 900n,
      outputTokens: 300n + BigInt(idx * 5),
      cost: 0.01,
      costCurrency: 'USD',
      toolCallCount: idx === 0 ? 1 : 0,
    }))

  const makeSummary = (opts: {
    id: string
    name: string
    model: string
    cost: number
    passPowK: number
    passAt1: number
    passedCount: number
  }) => ({
    id: opts.id,
    evaluation: 'o11y-bench',
    name: opts.name,
    source: 'harbor',
    model: opts.model,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_220_000_000_000n,
    duration: 120_000_000_000n,
    totalCost: opts.cost,
    costCurrency: 'USD',
    caseCount: 2,
    resultCount: 4,
    repeatCount: 2,
    minRepeats: 2,
    maxRepeats: 2,
    repeatScope: 'uniform' as const,
    passedCount: opts.passedCount,
    failedCount: 2 - opts.passedCount,
    hasPassRule: true,
    hasError: opts.passedCount < 2,
    passAt1: opts.passAt1,
    passPowK: opts.passPowK,
    passAtK: opts.passAt1,
    primaryMetricName: 'reward',
    primaryMetricMean: opts.passAt1,
    toolCallCount: 2,
    hasToolError: false,
  })

  const runASummary = makeSummary({
    id: runAID,
    name: 'cheap-run',
    model: 'haiku',
    cost: 0.05,
    passPowK: 1.0,
    passAt1: 1.0,
    passedCount: 2,
  })
  const runBSummary = makeSummary({
    id: runBID,
    name: 'mid-run',
    model: 'sonnet',
    cost: 1.2,
    passPowK: 0.5,
    passAt1: 0.75,
    passedCount: 1,
  })
  const runCSummary = makeSummary({
    id: runCID,
    name: 'heavy-run',
    model: 'opus',
    cost: 340,
    passPowK: 0.0,
    passAt1: 0.25,
    passedCount: 0,
  })

  const summaries = [runASummary, runBSummary, runCSummary]

  const buildRunView = (
    summary: (typeof summaries)[number],
    c1Passes: [boolean, boolean],
    c2Passes: [boolean, boolean],
    c1StepCount: number
  ) => {
    const c1ID = `${summary.id}-c1`
    const c2ID = `${summary.id}-c2`
    const r1a = `${summary.id}-r1a`
    const r1b = `${summary.id}-r1b`
    const r2a = `${summary.id}-r2a`
    const r2b = `${summary.id}-r2b`
    const comparable: string[] = []
    for (const s of summaries) {
      if (s.id !== summary.id) comparable.push(s.id)
    }
    return {
      run: summary,
      comparableRunIDs: comparable,
      graders: ['reward'],
      cases: [
        {
          id: c1ID,
          sourceCaseID: case1SourceID,
          ordinal: 0,
          name: 'root-239-steps-case',
          matched: true,
          hasInput: true,
          inputPreview: 'Check 239 steps hub width',
          hasError: !c1Passes[0] || !c1Passes[1],
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          id: c2ID,
          sourceCaseID: case2SourceID,
          ordinal: 1,
          name: 'flaky-compare-case',
          matched: true,
          hasInput: true,
          inputPreview: 'Check cross-run Pass^k',
          hasError: !c2Passes[0] || !c2Passes[1],
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: r1a,
          caseID: c1ID,
          repeatIndex: 0,
          ordinal: 0,
          status: c1Passes[0] ? 'passed' : 'failed',
          hasError: false,
          cost: summary.totalCost / 4,
          costCurrency: 'USD',
          stepCount: c1StepCount,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          id: r1b,
          caseID: c1ID,
          repeatIndex: 1,
          ordinal: 1,
          status: c1Passes[1] ? 'passed' : 'failed',
          hasError: false,
          cost: summary.totalCost / 4,
          costCurrency: 'USD',
          stepCount: 0,
          toolCallCount: 0,
          hasToolError: false,
        },
        {
          id: r2a,
          caseID: c2ID,
          repeatIndex: 0,
          ordinal: 0,
          status: c2Passes[0] ? 'passed' : 'failed',
          hasError: false,
          cost: summary.totalCost / 4,
          costCurrency: 'USD',
          stepCount: 1,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          id: r2b,
          caseID: c2ID,
          repeatIndex: 1,
          ordinal: 1,
          status: c2Passes[1] ? 'passed' : 'failed',
          hasError: false,
          cost: summary.totalCost / 4,
          costCurrency: 'USD',
          stepCount: 1,
          toolCallCount: 0,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${summary.id}-g1a`,
          resultID: r1a,
          caseID: c1ID,
          name: 'reward',
          score: c1Passes[0] ? 1 : 0,
          passed: c1Passes[0],
        },
        {
          id: `${summary.id}-g1b`,
          resultID: r1b,
          caseID: c1ID,
          name: 'reward',
          score: c1Passes[1] ? 1 : 0,
          passed: c1Passes[1],
        },
        {
          id: `${summary.id}-g2a`,
          resultID: r2a,
          caseID: c2ID,
          name: 'reward',
          score: c2Passes[0] ? 1 : 0,
          passed: c2Passes[0],
        },
        {
          id: `${summary.id}-g2b`,
          resultID: r2b,
          caseID: c2ID,
          name: 'reward',
          score: c2Passes[1] ? 1 : 0,
          passed: c2Passes[1],
        },
      ],
      steps: [
        ...makeStepsForCase(summary.id, c1ID, r1a, c1StepCount),
        ...makeStepsForCase(summary.id, c2ID, r2a, 1),
      ],
    }
  }

  const viewsByRunID = new Map([
    [runAID, buildRunView(runASummary, [true, true], [true, true], 239)],
    [runBID, buildRunView(runBSummary, [true, true], [true, false], 2)],
    [runCID, buildRunView(runCSummary, [true, false], [false, false], 2)],
  ])

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const requestedID = String(req.params?.runID ?? runAID)
      return route.fulfill({
        json: {
          result: viewsByRunID.get(requestedID) ?? viewsByRunID.get(runAID),
        },
      })
    }
    if (req.method === 'getEvalCase') {
      const requestedRunIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? runAID)]
      const requestedCaseKey = String(req.params?.caseID ?? `${runAID}-c1`)
      type RunView = ReturnType<typeof buildRunView>
      const activeViews: RunView[] = []
      for (const id of requestedRunIDs) {
        const found = viewsByRunID.get(id)
        if (found) activeViews.push(found)
      }
      if (activeViews.length === 0) {
        activeViews.push(viewsByRunID.get(runAID)!)
      }
      const primaryView = activeViews[0]!
      const primaryCase =
        primaryView.cases.find(
          c => c.id === requestedCaseKey || c.sourceCaseID === requestedCaseKey
        ) ?? primaryView.cases[0]!
      const matchKey = primaryCase.sourceCaseID ?? primaryCase.id
      const runsPayload = []
      const resultsPayload = []
      const gradesPayload = []
      const stepsPayload = []
      for (const view of activeViews) {
        const cMatch =
          view.cases.find(
            c =>
              (c.sourceCaseID ?? c.id) === matchKey || c.id === requestedCaseKey
          ) ?? view.cases[0]!
        runsPayload.push({
          runID: view.run.id,
          evaluation: view.run.evaluation,
          name: view.run.name,
          source: view.run.source,
          model: view.run.model,
          agent: view.run.agent,
          observedTimestamp: view.run.observedTimestamp,
          caseFound: true,
          caseID: cMatch.id,
          caseOrdinal: cMatch.ordinal,
          caseName: cMatch.name,
          hasError: cMatch.hasError,
          toolCallCount: cMatch.toolCallCount,
          hasToolError: cMatch.hasToolError,
        })
        for (const r of view.results) {
          if (r.caseID === cMatch.id) {
            resultsPayload.push({ ...r, runID: view.run.id })
          }
        }
        for (const g of view.grades) {
          if (g.caseID === cMatch.id) {
            gradesPayload.push({ ...g, runID: view.run.id })
          }
        }
        for (const s of view.steps) {
          if (s.caseID === cMatch.id) {
            stepsPayload.push({ ...s, runID: view.run.id })
          }
        }
      }
      return route.fulfill({
        json: {
          result: {
            case: primaryCase,
            runs: runsPayload,
            results: resultsPayload,
            grades: gradesPayload,
            steps: stepsPayload,
          },
        },
      })
    }
    if (req.method === 'getEvalStep') {
      const requestedRunID = String(req.params?.runID ?? runAID)
      const requestedStepID = String(req.params?.stepID ?? '')
      const view = viewsByRunID.get(requestedRunID) ?? viewsByRunID.get(runAID)!
      const matchedStep =
        view.steps.find(s => s.id === requestedStepID) ?? view.steps[0]!
      return route.fulfill({
        json: {
          result: {
            ...matchedStep,
            runID: view.run.id,
          },
        },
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
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 3,
              modelCount: 3,
              distinctCaseCount: 2,
              totalResultCount: 12,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 3,
              storedCostRunCount: 3,
              computedCostRunCount: 0,
              storedDurationRunCount: 3,
              computedDurationRunCount: 0,
              meanPassAt1: 2 / 3,
              meanPassPowK: 0.5,
              meanPassAtK: 2 / 3,
              medianRunCost: 1.2,
              costCurrency: 'USD',
              medianRunDuration: 120_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.goto(`/evals/${runAID}`)
  const singleGrid = page.getByRole('treegrid', {
    name: 'cheap-run test cases',
  })
  await expect(singleGrid).toBeVisible()

  // k>1 Single-Run leaves optional Pass^k and Pass@1 off by default while showing Steps, reward, and Cost · USD, and left drawer cards omit red/green .eval-card-dot.
  await expect(
    singleGrid.getByRole('columnheader', { name: /Cost/ })
  ).toBeVisible()
  await expect(
    singleGrid.getByRole('columnheader', { name: /Pass\^k/ })
  ).toHaveCount(0)
  await expect(
    singleGrid.getByRole('columnheader', { name: /Pass@1/ })
  ).toHaveCount(0)
  await expect(page.locator('.eval-card-dot')).toHaveCount(0)
  await expect(
    page.locator(`[data-run-id="${runCID}"] .badge-count`)
  ).toHaveClass(/text-error/)
  await expect(
    page.locator(`[data-run-id="${runBID}"] .badge-count`)
  ).not.toHaveClass(/text-error/)

  // K>1 cases open one level to repeat trials (#1 shows wide 239 hub) while leaving 239 tool steps collapsed.
  const firstCaseRow = singleGrid
    .locator(`tr[data-eval-row-id="case:${runAID}-c1"]`)
    .first()
  await expect(
    firstCaseRow.getByRole('button', { name: /Collapse/ })
  ).toBeVisible()
  const firstRepeatRow = singleGrid
    .locator(`tr[data-eval-row-id="case:${runAID}-c1:rep:${runAID}-r1a"]`)
    .first()
  await expect(
    firstRepeatRow.getByRole('button', { name: /Expand/ })
  ).toBeVisible()
  const repeatGutter = singleGrid
    .locator('.gutter__dot--hub--wide')
    .filter({ hasText: '239' })
    .first()
  await expect(repeatGutter).toBeVisible()
  const repeatGeom = await repeatGutter.evaluate(el => {
    const dotRect = el.getBoundingClientRect()
    const cellRect = el.closest('td')!.getBoundingClientRect()
    const countRect = el
      .querySelector('.tree-child-count')!
      .getBoundingClientRect()
    return {
      dotWidth: dotRect.width,
      dotLeft: dotRect.left,
      dotRight: dotRect.right,
      cellLeft: cellRect.left,
      countLeft: countRect.left,
      countRight: countRect.right,
    }
  })
  expect(repeatGeom.dotWidth).toBeGreaterThanOrEqual(30)
  expect(repeatGeom.dotLeft).toBeGreaterThanOrEqual(repeatGeom.cellLeft)
  expect(repeatGeom.countLeft).toBeGreaterThanOrEqual(repeatGeom.dotLeft)
  expect(repeatGeom.countRight).toBeLessThanOrEqual(repeatGeom.dotRight)

  // Run card shows compact percentage + fraction badge and middle header shows clean run name without submeta clutter.
  await expect(page.locator(`[data-run-id="${runAID}"]`)).toContainText(
    '[100% · 2/2]'
  )
  await expect(page.locator(`[data-run-id="${runAID}"]`)).toContainText(
    'cheap-run'
  )
  const middleHeader = page.getByRole('region', { name: 'Evaluation results' })
  await expect(middleHeader).toContainText('cheap-run')
  await expect(middleHeader.locator('.eval-run-tree__submeta')).toHaveCount(0)

  // Single-run Detail omits tabs/charts and opens Step 1-to-1 when clicking a Steps barcode tick on repeat #1.
  const detailsPane = page.getByRole('region', { name: 'Evaluation details' })
  await singleGrid.getByText('root-239-steps-case').first().click()
  await expect(detailsPane.getByRole('tab')).toHaveCount(0)
  await expect(detailsPane.locator('[data-detail-section]')).toHaveCount(1)
  await expect(
    detailsPane.locator('summary.detail-bubble__heading')
  ).toHaveCount(1)
  await expect(
    detailsPane.locator('summary.detail-bubble__heading')
  ).toContainText('Result')

  const stepPillMetrics = await firstRepeatRow
    .locator('button.seg-pill--left')
    .evaluateAll(pills =>
      pills.map(pill => {
        const style = getComputedStyle(pill)
        const rect = pill.getBoundingClientRect()
        return {
          height: Math.round(rect.height),
          width: rect.width,
          borderRadius: style.borderTopLeftRadius,
        }
      })
    )
  expect(stepPillMetrics).toHaveLength(1)
  expect(new Set(stepPillMetrics.map(p => p.height))).toEqual(new Set([8]))
  for (const pill of stepPillMetrics) {
    expect(pill.width).toBeGreaterThanOrEqual(8)
    expect(pill.borderRadius).toBe('9999px')
  }

  await firstRepeatRow.locator('button.seg-pill').first().click()
  await expect(firstRepeatRow).toHaveAttribute('aria-expanded', 'true')
  const firstStepRow = singleGrid.locator(
    `tr[data-eval-row-id="case:${runAID}-c1:rep:${runAID}-r1a:step:${runAID}-st-0"]`
  )
  await expect(firstStepRow).toHaveAttribute('aria-selected', 'true')
  await expect(
    detailsPane.locator('summary.detail-bubble__heading')
  ).toContainText('Step 1 (Trial 1)')
  await expect(detailsPane.locator('.eval-step-chart')).toHaveCount(0)
  await expect(detailsPane.locator('.eval-steps-bubble__pager')).toHaveCount(0)
  await expect(
    detailsPane.getByRole('button', { name: 'Show more' })
  ).toHaveCount(0)
  await expect(
    detailsPane.getByRole('table', { name: 'Selected step fields' })
  ).toContainText('step_0')

  // Drawer keeps Evals clean on the left with Sort and Filters only (no Compare button). Middle header has neither Overview nor Compare. Circular Overview toggle sits beside Primary nav tabs.
  const drawerHeader = page.getByRole('region', { name: 'Evals list header' })
  const topNavHeader = page.getByRole('toolbar', {
    name: 'Workspace controls',
  })
  await expect(
    drawerHeader.locator('.pane-header__top .pane-header__title-action')
  ).toHaveCount(0)
  const drawerControlsGroup = drawerHeader.getByRole('group', {
    name: 'Evals list controls',
  })
  await expect(
    drawerControlsGroup.getByRole('button', { name: /Compare/i })
  ).toHaveCount(0)
  await expect(
    drawerControlsGroup.getByRole('button', { name: 'Filters' })
  ).toBeVisible()
  await expect(
    middleHeader.getByRole('button', { name: 'Overview' })
  ).toHaveCount(0)
  await expect(
    middleHeader.getByRole('button', { name: /Compare/i })
  ).toHaveCount(0)
  const navOverviewBtn = topNavHeader.getByRole('button', { name: 'Overview' })
  await expect(navOverviewBtn).toBeVisible()
  await expect(navOverviewBtn).toHaveAttribute('aria-pressed', 'true')
  const overviewSection = page.getByRole('region', {
    name: 'Dataset overview',
  })
  await expect(overviewSection).toBeVisible()
  const navOrder = await topNavHeader.evaluate(toolbar => {
    const leading = toolbar.querySelector('.workspace-toolbar__leading')
    const primary = toolbar.querySelector('nav[aria-label="Primary"]')
    const overview = toolbar.querySelector('button[aria-label="Overview"]')
    if (!leading || !primary || !overview) return false
    return (
      leading.contains(overview) &&
      Boolean(
        overview.compareDocumentPosition(primary) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    )
  })
  expect(navOrder).toBe(true)

  // Toggling Overview closed persists across reload, and reopening stays sticky too.
  await navOverviewBtn.click()
  await expect(navOverviewBtn).toHaveAttribute('aria-pressed', 'false')
  await expect(overviewSection).toBeHidden()
  await page.reload()
  await expect(
    topNavHeader.getByRole('button', { name: 'Overview' })
  ).toHaveAttribute('aria-pressed', 'false')
  await expect(overviewSection).toBeHidden()
  await topNavHeader.getByRole('button', { name: 'Overview' }).click()
  await expect(
    topNavHeader.getByRole('button', { name: 'Overview' })
  ).toHaveAttribute('aria-pressed', 'true')
  await expect(overviewSection).toBeVisible()
  await expect(overviewSection.locator('text=/runs? staged/i')).toHaveCount(0)
  await expect(
    overviewSection.locator('dl[aria-label="Dataset summary"]')
  ).toHaveCount(0)
  await expect(overviewSection).not.toContainText('Model families')
  await expect(
    overviewSection.getByRole('group', { name: 'Model families' })
  ).toBeVisible()
  const claudeFamilyBtn = overviewSection.getByRole('button', {
    name: /^Claude \[3\]$/,
  })
  await expect(claudeFamilyBtn).toBeVisible()
  await expect(claudeFamilyBtn).not.toContainText('100.0%')
  await expect(
    overviewSection.locator('.eval-overview-legend__footer')
  ).toHaveCount(0)
  await expect(
    overviewSection.getByRole('button', { name: /^Reasoning/ })
  ).toHaveCount(0)
  await expect(
    overviewSection.getByRole('button', { name: /^Prompt/ })
  ).toHaveCount(0)
  await expect(
    overviewSection.getByRole('button', { name: 'Reset' })
  ).toHaveCount(0)
  await expect(
    overviewSection.locator('.overview-section__summary')
  ).toHaveCount(0)
  await expect(
    overviewSection.locator('.eval-pareto-chart__aside')
  ).toHaveCount(0)
  await expect(
    overviewSection.locator('.eval-overview-legend__heading')
  ).toHaveCount(0)
  const overviewStripGeom = await overviewSection.evaluate(section => {
    const cardEl = section.querySelector('.eval-pareto-chart')!
    const headerEl = section.querySelector('.eval-pareto-chart__header')!
    const mainEl = section.querySelector('.eval-pareto-chart__main')!
    const controlsEl = section.querySelector('.eval-pareto-chart__controls')!
    const axisGroupEl = section.querySelector('.eval-pareto-chart__axis-group')!
    const axisSepEl = section.querySelector('.eval-pareto-chart__axis-sep')!
    const legendEl = section.querySelector('.eval-pareto-chart__legend')!
    const yCtrlEl = section.querySelector('.eval-pareto-chart__y-control')!
    const xCtrlEl = section.querySelector('.eval-pareto-chart__x-control')!
    const legendWrap = legendEl.querySelector('.eval-overview-legend')!
    const familiesEl = legendEl.querySelector(
      '.eval-overview-legend__families'
    )!
    const familyItem = legendEl.querySelector(
      '.eval-overview-legend__family-item'
    )!
    const familyBtn = familyItem.querySelector('.eval-overview-legend__family')!
    const familyDot = familyItem.querySelector(
      '.eval-overview-legend__glyph, .eval-overview-legend__dot'
    )!
    const nameEl = familyBtn.querySelector('.eval-overview-legend__name')!
    const cardStyle = getComputedStyle(cardEl)
    const familyStyle = getComputedStyle(familyBtn)
    const nameStyle = getComputedStyle(nameEl)
    const headerRect = headerEl.getBoundingClientRect()
    const controlsRect = controlsEl.getBoundingClientRect()
    const mainRect = mainEl.getBoundingClientRect()
    const legendRect = legendEl.getBoundingClientRect()
    const familiesRect = familiesEl.getBoundingClientRect()
    const yCtrlRect = yCtrlEl.getBoundingClientRect()
    const xCtrlRect = xCtrlEl.getBoundingClientRect()
    return {
      hasLayout: section.querySelector('.eval-pareto-chart__layout') !== null,
      hasBottomBar:
        section.querySelector('.eval-pareto-chart__bottom-bar') !== null,
      cardBg: cardStyle.backgroundColor,
      cardRadius: cardStyle.borderTopLeftRadius,
      headerDisplay: getComputedStyle(headerEl).display,
      axisSepText: axisSepEl.textContent?.trim() ?? '',
      axisGroupContainsBoth:
        axisGroupEl.contains(yCtrlEl) && axisGroupEl.contains(xCtrlEl),
      legendDisplay: getComputedStyle(legendWrap).display,
      familiesDisplay: getComputedStyle(familiesEl).display,
      legendTop: legendRect.top,
      legendBottom: legendRect.bottom,
      legendRight: legendRect.right,
      legendDotLeft: familyDot.getBoundingClientRect().left,
      legendLeft: legendRect.left,
      familiesTop: familiesRect.top,
      familiesBottom: familiesRect.bottom,
      headerBottom: headerRect.bottom,
      controlsLeft: controlsRect.left,
      controlsRight: controlsRect.right,
      mainTop: mainRect.top,
      mainBottom: mainRect.bottom,
      mainLeft: mainRect.left,
      mainRight: mainRect.right,
      mainHeight: mainRect.height,
      yCtrlLeft: yCtrlRect.left,
      yCtrlRight: yCtrlRect.right,
      yCtrlTop: yCtrlRect.top,
      yCtrlBottom: yCtrlRect.bottom,
      xCtrlLeft: xCtrlRect.left,
      xCtrlRight: xCtrlRect.right,
      xCtrlTop: xCtrlRect.top,
      xCtrlBottom: xCtrlRect.bottom,
      familyBg: familyStyle.backgroundColor,
      familyBorderWidth: familyStyle.borderTopWidth,
      nameColor: nameStyle.color,
      nameFontWeight: nameStyle.fontWeight,
      theme: document.documentElement.getAttribute('data-theme') ?? '',
    }
  })
  expect(overviewStripGeom.hasLayout).toBe(false)
  expect(overviewStripGeom.hasBottomBar).toBe(false)
  expect(overviewStripGeom.cardRadius).toBe('12px')
  expect(overviewStripGeom.cardBg).not.toBe('rgba(0, 0, 0, 0)')
  expect(overviewStripGeom.headerDisplay).toBe('flex')
  expect(overviewStripGeom.axisSepText).toBe('vs')
  expect(overviewStripGeom.axisGroupContainsBoth).toBe(true)
  expect(overviewStripGeom.legendDisplay).toBe('flex')
  expect(overviewStripGeom.familiesDisplay).toBe('flex')
  expect(overviewStripGeom.controlsLeft).toBeGreaterThanOrEqual(
    overviewStripGeom.legendRight - 1
  )
  expect(
    Math.abs(overviewStripGeom.legendDotLeft - overviewStripGeom.legendLeft)
  ).toBeLessThanOrEqual(2)
  expect(overviewStripGeom.headerBottom).toBeLessThanOrEqual(
    overviewStripGeom.mainTop + 1
  )
  expect(overviewStripGeom.yCtrlBottom).toBeLessThanOrEqual(
    overviewStripGeom.mainTop + 1
  )
  expect(overviewStripGeom.xCtrlBottom).toBeLessThanOrEqual(
    overviewStripGeom.mainTop + 1
  )
  expect(
    Math.abs(overviewStripGeom.xCtrlRight - overviewStripGeom.mainRight)
  ).toBeLessThanOrEqual(2)
  expect(overviewStripGeom.xCtrlLeft).toBeGreaterThan(
    overviewStripGeom.yCtrlRight
  )
  expect(overviewStripGeom.mainHeight).toBeGreaterThanOrEqual(118)
  expect(overviewStripGeom.mainHeight).toBeLessThanOrEqual(126)
  expect(overviewStripGeom.familyBorderWidth).toBe('0px')
  expect(overviewStripGeom.familyBg).toBe('rgba(0, 0, 0, 0)')
  expect(overviewStripGeom.nameFontWeight).toBe('400')
  expect(overviewStripGeom.nameColor).toBe(
    themeRgb(overviewStripGeom.theme, 'text')
  )

  // Hovering a legend family chip reveals best score in tooltip without flashing/dimming scatter dots.
  const firstFamilyRow = overviewSection
    .locator('.eval-overview-legend__family')
    .first()
  await firstFamilyRow.hover()
  await expect(page.locator('#madoromi-floating-tooltip')).toContainText(
    'best 100.0%'
  )
  await expect(
    overviewSection.locator('.eval-pareto-dot[data-dimmed="true"]')
  ).toHaveCount(0)

  const layoutGeom = await page.evaluate(() => {
    const overviewEl = document.querySelector(
      '[aria-label="Dataset overview"]'
    )!
    const overview = overviewEl.getBoundingClientRect()
    const overviewStyle = getComputedStyle(overviewEl)
    const header = document
      .querySelector('.workspace-toolbar-header')!
      .getBoundingClientRect()
    const drawer = document
      .querySelector('.drawer-side')!
      .getBoundingClientRect()
    const region = document
      .querySelector('.page-layout__region')!
      .getBoundingClientRect()
    return {
      overviewLeft: overview.left,
      overviewRight: overview.right,
      overviewTop: overview.top,
      overviewBottom: overview.bottom,
      overviewHeight: overview.height,
      borderRadius: overviewStyle.borderTopLeftRadius,
      borderBottomWidth: overviewStyle.borderBottomWidth,
      headerBottom: header.bottom,
      drawerLeft: drawer.left,
      drawerTop: drawer.top,
      regionTop: region.top,
      regionRight: region.right,
    }
  })
  expect(layoutGeom.borderRadius).toBe('0px')
  expect(layoutGeom.borderBottomWidth).toBe('0px')
  expect(layoutGeom.overviewHeight).toBeGreaterThanOrEqual(120)
  expect(layoutGeom.overviewHeight).toBeLessThanOrEqual(195)
  expect(layoutGeom.overviewTop).toBeGreaterThanOrEqual(
    layoutGeom.headerBottom - 1
  )
  expect(layoutGeom.overviewLeft).toBeLessThanOrEqual(layoutGeom.drawerLeft + 2)
  expect(layoutGeom.overviewBottom).toBeLessThanOrEqual(
    layoutGeom.drawerTop + 1
  )
  expect(layoutGeom.overviewBottom).toBeLessThanOrEqual(
    layoutGeom.regionTop + 1
  )
  expect(layoutGeom.overviewRight).toBeGreaterThanOrEqual(
    layoutGeom.regionRight - 2
  )

  // Collapsing and reopening the left sidebar preserves full-width Overview alignment.
  await topNavHeader.getByRole('button', { name: 'Collapse sidebar' }).click()
  const collapsedGeom = await page.evaluate(() => {
    const overview = document
      .querySelector('[aria-label="Dataset overview"]')!
      .getBoundingClientRect()
    const header = document
      .querySelector('.workspace-toolbar-header')!
      .getBoundingClientRect()
    return {
      overviewLeft: overview.left,
      overviewRight: overview.right,
      headerLeft: header.left,
      headerRight: header.right,
    }
  })
  expect(
    Math.abs(collapsedGeom.overviewLeft - collapsedGeom.headerLeft)
  ).toBeLessThanOrEqual(1)
  expect(
    Math.abs(collapsedGeom.overviewRight - collapsedGeom.headerRight)
  ).toBeLessThanOrEqual(1)
  await topNavHeader.getByRole('button', { name: 'Open sidebar' }).click()

  // Hit-target circles have computed stroke === 'none' (no accidental giant rings),
  // grid lines are crisp 1px hairlines, and y = 0 draws no line across the rounded MetricAxes corner.
  const hitDots = overviewSection.locator('.eval-pareto-dot__hit')
  await expect(hitDots).toHaveCount(3)
  const hitStrokes = await hitDots.evaluateAll(els =>
    els.map(el => getComputedStyle(el).stroke)
  )
  expect(hitStrokes.length).toBe(3)
  for (const stroke of hitStrokes) {
    expect(stroke).toBe('none')
  }

  const paretoGridGeom = await overviewSection.evaluate(root => {
    const lines = [
      ...root.querySelectorAll('.eval-pareto-plot .lc-grid-y-rule'),
    ]
    const axesRect = root.querySelector('.metric-axes')!.getBoundingClientRect()
    const yCtrl = root
      .querySelector('.eval-pareto-chart__y-control')!
      .getBoundingClientRect()
    const legendRect = root
      .querySelector('.eval-pareto-chart__legend')!
      .getBoundingClientRect()
    const xCtrlRect = root
      .querySelector('.eval-pareto-chart__x-control')!
      .getBoundingClientRect()
    const ticks: Array<{ text: string; left: number; right: number }> = []
    const yTicks: Array<{ text: string; left: number; right: number }> = []
    for (const el of root.querySelectorAll('.lc-axis-tick-label')) {
      const text = el.textContent?.trim() ?? ''
      if (text.startsWith('$')) {
        const rect = el.getBoundingClientRect()
        ticks.push({ text, left: rect.left, right: rect.right })
      } else if (text.endsWith('%')) {
        const rect = el.getBoundingClientRect()
        yTicks.push({ text, left: rect.left, right: rect.right })
      }
    }
    ticks.sort((a, b) => a.left - b.left)
    const mainRect = root
      .querySelector('.eval-pareto-chart__main')!
      .getBoundingClientRect()
    const mainLeft = mainRect.left
    return {
      gridCount: lines.length,
      gridStrokeWidths: lines.map(el => getComputedStyle(el).strokeWidth),
      lowestGridY: Math.max(
        ...lines.map(el => el.getBoundingClientRect().bottom)
      ),
      axesLeft: axesRect.left,
      axesTop: axesRect.top,
      axesRight: axesRect.right,
      axesBottom: axesRect.bottom,
      axesHeight: axesRect.height,
      mainLeft,
      mainRight: mainRect.right,
      mainBottom: mainRect.bottom,
      yCtrlLeft: yCtrl.left,
      yCtrlTop: yCtrl.top,
      yCtrlBottom: yCtrl.bottom,
      yCtrlRight: yCtrl.right,
      legendRight: legendRect.right,
      yTicks,
      ticks,
      xCtrlLeft: xCtrlRect.left,
      xCtrlRight: xCtrlRect.right,
      xCtrlTop: xCtrlRect.top,
      xCtrlBottom: xCtrlRect.bottom,
    }
  })
  expect(paretoGridGeom.gridCount).toBe(2)
  expect(paretoGridGeom.axesHeight).toBeGreaterThanOrEqual(90)
  expect(paretoGridGeom.axesHeight).toBeLessThanOrEqual(98)
  expect(paretoGridGeom.yCtrlBottom).toBeLessThanOrEqual(paretoGridGeom.axesTop)
  expect(paretoGridGeom.xCtrlBottom).toBeLessThanOrEqual(paretoGridGeom.axesTop)
  expect(paretoGridGeom.yCtrlLeft).toBeGreaterThanOrEqual(
    paretoGridGeom.legendRight + 16
  )
  expect(paretoGridGeom.yTicks.length).toBe(3)
  for (const yTick of paretoGridGeom.yTicks) {
    expect(yTick.left).toBeGreaterThanOrEqual(paretoGridGeom.mainLeft - 1)
    expect(yTick.right).toBeLessThan(paretoGridGeom.axesLeft)
  }
  expect(
    Math.abs(paretoGridGeom.xCtrlRight - paretoGridGeom.mainRight)
  ).toBeLessThanOrEqual(2)
  expect(paretoGridGeom.xCtrlLeft).toBeGreaterThan(paretoGridGeom.yCtrlRight)
  for (const sw of paretoGridGeom.gridStrokeWidths) {
    expect(sw).toBe('1px')
  }
  expect(paretoGridGeom.lowestGridY).toBeLessThan(paretoGridGeom.axesBottom - 4)

  // Wide cost spread defaults to Log scale ("Cost (USD) · log"), has non-overlapping ticks,
  // and keeps ticks within the full-width plot above the tucked bottom X-axis control.
  const paretoXTrigger = overviewSection.getByRole('button', {
    name: 'Cost (USD) · log filter',
  })
  await expect(paretoXTrigger).toContainText('Cost (USD) · log')
  expect(paretoGridGeom.ticks.length).toBeGreaterThanOrEqual(3)
  for (let i = 1; i < paretoGridGeom.ticks.length; i++) {
    expect(paretoGridGeom.ticks[i]!.left).toBeGreaterThanOrEqual(
      paretoGridGeom.ticks[i - 1]!.right - 1
    )
  }
  expect(
    paretoGridGeom.ticks[paretoGridGeom.ticks.length - 1]!.right
  ).toBeLessThanOrEqual(paretoGridGeom.mainRight + 4)
  await expect(overviewSection.locator('.eval-pareto-label')).toHaveCount(0)
  await expect(overviewSection.locator('.eval-pareto-dot__halo')).toHaveCount(0)
  await expect(overviewSection.locator('.eval-pareto-dot__ring')).toHaveCount(0)
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${runAID}"]`
    )
  ).toHaveCount(1)

  // Hovering within 26px near a scatter dot snaps hover, draws X/Y crosshairs, dims non-hovered dots to 0.32, shows LayerChart tooltip, and highlights the left run card.
  const dotBInitialBox = (await overviewSection
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runBID}"]`)
    .boundingBox())!
  await page.mouse.move(
    dotBInitialBox.x + dotBInitialBox.width / 2 + 12,
    dotBInitialBox.y + dotBInitialBox.height / 2 + 8
  )
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__hit[data-scatter-run-id="${runBID}"]`
    )
  ).toHaveAttribute('data-hovered', 'true')
  const midCrosshair = overviewSection.locator(
    `.eval-pareto-crosshair[data-crosshair-run-id="${runBID}"]`
  )
  await expect(midCrosshair).toBeVisible()
  await expect(
    midCrosshair.locator('.eval-pareto-crosshair__line')
  ).toHaveCount(2)
  await expect(
    overviewSection.locator('.eval-pareto-dot[data-dimmed="true"]').first()
  ).toHaveCSS('opacity', '0.32')
  const scatterHoverCard = page.locator('.chart-hover-card')
  await expect(scatterHoverCard).toBeVisible()
  await expect(scatterHoverCard).toContainText('mid-run')
  await expect(scatterHoverCard).toContainText('Pass^k')
  await expect(scatterHoverCard).toContainText('$1.20')
  await expect(page.locator(`[data-run-id="${runBID}"]`)).toHaveAttribute(
    'data-hovered',
    'true'
  )

  // Hovering a run card in the left list lights up its matching dot and crosshairs on the scatter.
  await page.locator(`[data-run-id="${runCID}"]`).hover()
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__hit[data-scatter-run-id="${runCID}"]`
    )
  ).toHaveAttribute('data-hovered', 'true')
  await expect(
    overviewSection.locator(
      `.eval-pareto-crosshair[data-crosshair-run-id="${runCID}"]`
    )
  ).toBeVisible()
  await page.mouse.move(10, 10)
  await expect(overviewSection.locator('.eval-pareto-crosshair')).toHaveCount(0)

  // X-axis popover lists Cost (USD), Tokens, and Duration plus Scale: Log / Linear.
  await paretoXTrigger.click()
  const paretoXMenu = page.getByRole('group', {
    name: 'Cost (USD) · log options',
  })
  await expect(
    paretoXMenu.getByRole('button', { name: 'Cost (USD)' })
  ).toBeVisible()
  await expect(
    paretoXMenu.getByRole('button', { name: 'Tokens' })
  ).toBeVisible()
  await expect(
    paretoXMenu.getByRole('button', { name: 'Duration' })
  ).toBeVisible()

  // Switching to Tokens shows compact token ticks; switching back to Cost + Linear keeps dots cleanly separated.
  await paretoXMenu.getByRole('button', { name: 'Tokens' }).click()
  const tokensTrigger = overviewSection.getByRole('button', {
    name: /^Tokens/,
  })
  await expect(tokensTrigger).toBeVisible()
  await tokensTrigger.click()
  await page
    .getByRole('group', { name: 'Tokens options' })
    .getByRole('button', { name: 'Cost (USD)', exact: true })
    .click()

  await overviewSection
    .getByRole('button', { name: 'Cost (USD) · log filter' })
    .click()
  const scaleMenu = page.getByRole('group', { name: 'Scale' })
  await expect(scaleMenu.getByRole('button', { name: 'Log' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await scaleMenu.getByRole('button', { name: 'Linear' }).click()
  await expect(
    overviewSection.getByRole('button', { name: 'Cost (USD) filter' })
  ).toBeVisible()

  // Plain dot click switches open run in EvalRunTree below while keeping Overview open.
  await overviewSection
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runBID}"]`)
    .click()
  await expect(
    page.getByRole('treegrid', { name: 'mid-run test cases' })
  ).toBeVisible()
  await expect(overviewSection).toBeVisible()

  // Dragging 2D brush across dots B and C (starting inside .lc-brush-context and sweeping across boundary points) highlights them and enters Compare mode on release.
  const brushBox = (await overviewSection
    .locator('.lc-brush-context')
    .boundingBox())!
  const dotBBox = (await overviewSection
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runBID}"]`)
    .boundingBox())!
  const dotCBox = (await overviewSection
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runCID}"]`)
    .boundingBox())!

  const startX = Math.min(
    brushBox.x + brushBox.width - 4,
    Math.max(dotBBox.x + dotBBox.width, dotCBox.x + dotCBox.width) + 12
  )
  const startY = Math.max(brushBox.y + 4, Math.min(dotBBox.y, dotCBox.y) - 12)
  const endX = Math.min(dotBBox.x, dotCBox.x) - 12
  const endY =
    Math.max(dotBBox.y + dotBBox.height, dotCBox.y + dotCBox.height) + 12

  await page.mouse.move(startX, startY)
  await page.mouse.down()
  await page.mouse.move(endX, endY, { steps: 6 })
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__hit[data-scatter-run-id="${runCID}"]`
    )
  ).toHaveAttribute('data-brushed', 'true')
  await page.mouse.up()

  const compareGrid = page.getByRole('treegrid', {
    name: 'Evaluation run comparison',
  })
  await expect(compareGrid).toBeVisible()
  await expect(overviewSection).toBeVisible()

  // Compare cards replace duplicate colour dot buttons with one run-coloured checkbox.
  const compareRunCard = page.locator(`[data-run-id="${runAID}"]`)
  await expect(
    compareRunCard.getByRole('button', { name: /^Colour for / })
  ).toHaveCount(0)
  await expect(compareRunCard.getByRole('checkbox')).toBeVisible()

  // Optional Pass^k and Pass@1 stay off by default in Compare, and enabling Pass^k keeps its header untruncated.
  await expect(
    compareGrid.getByRole('columnheader', { name: /Pass\^k/ })
  ).toHaveCount(0)
  await expect(
    compareGrid.getByRole('columnheader', { name: /Pass@1/ })
  ).toHaveCount(0)
  const compareColsBtn = page
    .getByRole('region', { name: 'Evaluation comparison', exact: true })
    .getByRole('button', { name: 'Columns', exact: true })
  await compareColsBtn.click()
  await page
    .getByRole('group', { name: 'Tree columns' })
    .getByRole('checkbox', { name: 'cross-run: Pass^k' })
    .click()
  await compareColsBtn.click()
  const passPowKHeading = compareGrid
    .getByRole('columnheader', { name: /Pass\^k/ })
    .locator('.table-column-heading, span')
    .first()
  await expect(passPowKHeading).toBeVisible()
  const overflow = await passPowKHeading.evaluate(
    el => el.scrollWidth - el.clientWidth
  )
  expect(overflow).toBeLessThanOrEqual(1)

  // Compare tree header exposes Base picker beside the 2 runs exit pill (replacing truncated dataset title),
  // while Overview and Compare Detail's PaneHeader stay uncluttered,
  // Overview dims uncompared dots, and Base tooltip marks "· base".
  const compareHeader = page.getByRole('region', {
    name: 'Evaluation comparison',
    exact: true,
  })
  const compareBaseBtn = compareHeader.getByRole('button', {
    name: 'Base mid-run',
  })
  await expect(compareBaseBtn).toBeVisible()
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${runBID}"]`
    )
  ).toHaveCount(1)
  await expect(
    overviewSection.getByRole('button', { name: /^Base / })
  ).toHaveCount(0)
  const detailRegionForBase = page.getByRole('region', {
    name: 'Evaluation comparison details',
  })
  await expect(
    detailRegionForBase.getByRole('button', { name: /^Base / })
  ).toHaveCount(0)
  const baseTreeHeaderGeom = await compareHeader.evaluate(region => {
    const headerRect = region.getBoundingClientRect()
    const leading = region
      .querySelector('.pane-header__leading')!
      .getBoundingClientRect()
    const baseTriggerEl = region.querySelector(
      '.eval-overview-base-picker__trigger'
    )!
    const exitPillEl = region.querySelector('.eval-compare-tree__exit-pill')!
    const baseTrigger = baseTriggerEl.getBoundingClientRect()
    const exitPill = exitPillEl.getBoundingClientRect()
    const baseStyle = getComputedStyle(baseTriggerEl)
    const exitStyle = getComputedStyle(exitPillEl)
    const titleEl = region.querySelector('.pane-header__title')
    return {
      hasTitle: titleEl !== null,
      leadingRight: leading.right,
      baseLeft: baseTrigger.left,
      baseRight: baseTrigger.right,
      exitLeft: exitPill.left,
      exitRight: exitPill.right,
      headerTop: headerRect.top,
      headerBottom: headerRect.bottom,
      baseTop: baseTrigger.top,
      baseBottom: baseTrigger.bottom,
      baseHeight: baseTrigger.height,
      exitHeight: exitPill.height,
      baseRadius: baseStyle.borderTopLeftRadius,
      exitRadius: exitStyle.borderTopLeftRadius,
      baseBg: baseStyle.backgroundColor,
      exitBg: exitStyle.backgroundColor,
    }
  })
  expect(baseTreeHeaderGeom.hasTitle).toBe(false)
  expect(baseTreeHeaderGeom.baseLeft).toBeGreaterThanOrEqual(
    baseTreeHeaderGeom.leadingRight
  )
  expect(baseTreeHeaderGeom.baseRight).toBeLessThanOrEqual(
    baseTreeHeaderGeom.exitLeft
  )
  expect(baseTreeHeaderGeom.baseTop).toBeGreaterThanOrEqual(
    baseTreeHeaderGeom.headerTop - 1
  )
  expect(baseTreeHeaderGeom.baseBottom).toBeLessThanOrEqual(
    baseTreeHeaderGeom.headerBottom + 1
  )
  expect(baseTreeHeaderGeom.baseRadius).toBe(baseTreeHeaderGeom.exitRadius)
  expect(Number.parseFloat(baseTreeHeaderGeom.baseRadius)).toBeGreaterThan(100)
  expect(
    Math.abs(baseTreeHeaderGeom.baseHeight - baseTreeHeaderGeom.exitHeight)
  ).toBeLessThanOrEqual(1)
  expect(baseTreeHeaderGeom.baseBg).toBe(baseTreeHeaderGeom.exitBg)
  await expect(compareHeader.getByLabel(/test cases/i)).toHaveCount(0)

  // Verify roundness split: chart-header-control & PaintBucket icon button are rounded-full while PrimaryNavigation tabs stay 8px (rounded-lg) and detail tabs are absent.
  const roundnessGeom = await page.evaluate(() => {
    const readRadius = (el: Element | null) =>
      el ? Number.parseFloat(getComputedStyle(el).borderTopLeftRadius) : -1
    const chartCtrl = document.querySelector(
      '[aria-label="Evaluation comparison"] .btn.chart-header-control'
    )
    const paintBucketBtn = document.querySelector(
      '[aria-label="Evaluation comparison details"] [aria-label="Hide run colour backdrops"]'
    )
    const detailTabCount = document.querySelectorAll(
      '[aria-label="Evaluation comparison details"] .btn.header-tab'
    ).length
    const navTab = document.querySelector('.primary-navigation .tab')
    return {
      chartCtrlRadius: readRadius(chartCtrl),
      paintBucketRadius: readRadius(paintBucketBtn),
      detailTabCount,
      navTabRadius: readRadius(navTab),
    }
  })
  expect(roundnessGeom.chartCtrlRadius).toBeGreaterThan(100)
  expect(roundnessGeom.paintBucketRadius).toBeGreaterThan(100)
  expect(roundnessGeom.detailTabCount).toBe(0)
  expect(roundnessGeom.navTabRadius).toBe(8)

  // Single-family runs get distinct automatic run colours while keeping matching
  // icon/dot/gutter/swatch colours per run and shared --eval-run-tint-pct values.
  const readCompareColorAndTint = async () =>
    page.evaluate(
      ({ baseID, targetID, thirdID }) => {
        const readGlyphColor = (el: Element | null) =>
          el instanceof SVGElement
            ? getComputedStyle(el).color
            : el
              ? getComputedStyle(el).backgroundColor
              : ''
        const legendDot = document.querySelector(
          '.eval-overview-legend__family-item .eval-overview-legend__glyph, .eval-overview-legend__family-item .eval-overview-legend__dot'
        )
        const readDotFill = (id: string) => {
          const hit = document.querySelector(
            `.eval-pareto-dot__hit[data-scatter-run-id="${id}"]`
          )
          const dot = hit?.previousElementSibling
          return dot instanceof SVGElement ? getComputedStyle(dot).fill : ''
        }
        const readGutter = (id: string) => {
          const dot = document.querySelector(
            `tr[data-eval-compare-row-id$=":${id}"] .gutter__dot`
          )
          if (!dot) return ''
          const style = getComputedStyle(dot)
          return dot.classList.contains('gutter__dot--hub')
            ? style.borderTopColor
            : style.backgroundColor
        }
        const basePickerDot = document.querySelector(
          '.eval-overview-base-picker__trigger svg, .eval-overview-base-picker__trigger .eval-dot'
        )
        const baseGrade = document.querySelector(
          '[aria-label="Evaluation comparison details"] .compare-grade-item[data-is-base="true"]'
        )
        const targetGrade = document.querySelector(
          '[aria-label="Evaluation comparison details"] .compare-grade-item[data-is-base="false"]'
        )
        const baseSwatch = baseGrade?.querySelector('.series-colour-edit span')
        const targetSwatch = targetGrade?.querySelector(
          '.series-colour-edit span'
        )
        return {
          scheme:
            document.documentElement.getAttribute('data-color-scheme') ?? '',
          legendColor: readGlyphColor(legendDot),
          dotAFill: readDotFill(thirdID),
          dotBFill: readDotFill(baseID),
          dotCFill: readDotFill(targetID),
          basePickerColor: readGlyphColor(basePickerDot),
          baseGutter: readGutter(baseID),
          targetGutter: readGutter(targetID),
          baseSwatch: baseSwatch
            ? getComputedStyle(baseSwatch).backgroundColor
            : '',
          targetSwatch: targetSwatch
            ? getComputedStyle(targetSwatch).backgroundColor
            : '',
          baseTintPct: baseGrade
            ? getComputedStyle(baseGrade)
                .getPropertyValue('--eval-run-tint-pct')
                .trim()
            : '',
          targetTintPct: targetGrade
            ? getComputedStyle(targetGrade)
                .getPropertyValue('--eval-run-tint-pct')
                .trim()
            : '',
          baseBg: baseGrade ? getComputedStyle(baseGrade).backgroundColor : '',
          targetBg: targetGrade
            ? getComputedStyle(targetGrade).backgroundColor
            : '',
        }
      },
      { baseID: runBID, targetID: runCID, thirdID: runAID }
    )

  const initialColorAndTint = await readCompareColorAndTint()
  expect(initialColorAndTint.legendColor).not.toBe('')
  expect(
    new Set([
      initialColorAndTint.dotAFill,
      initialColorAndTint.dotBFill,
      initialColorAndTint.dotCFill,
    ]).size
  ).toBe(3)
  expect([
    initialColorAndTint.dotAFill,
    initialColorAndTint.dotBFill,
    initialColorAndTint.dotCFill,
  ]).toContain(initialColorAndTint.legendColor)
  expect(initialColorAndTint.basePickerColor).toBe(initialColorAndTint.dotBFill)
  expect(initialColorAndTint.baseGutter).toBe(initialColorAndTint.dotBFill)
  expect(initialColorAndTint.targetGutter).toBe(initialColorAndTint.dotCFill)
  expect(initialColorAndTint.baseSwatch).toBe(initialColorAndTint.dotBFill)
  expect(initialColorAndTint.targetSwatch).toBe(initialColorAndTint.dotCFill)
  expect(initialColorAndTint.baseTintPct).toBe(
    initialColorAndTint.scheme === 'light' ? '6.25%' : '7.5%'
  )
  expect(initialColorAndTint.targetTintPct).toBe(
    initialColorAndTint.scheme === 'light' ? '6.25%' : '7.5%'
  )
  expect(initialColorAndTint.baseBg).not.toBe(initialColorAndTint.targetBg)

  const flippedScheme =
    initialColorAndTint.scheme === 'light' ? 'dark' : 'light'
  await page.emulateMedia({ colorScheme: flippedScheme })
  const flippedColorAndTint = await readCompareColorAndTint()
  expect(flippedColorAndTint.scheme).toBe(flippedScheme)
  expect(flippedColorAndTint.baseTintPct).toBe(
    flippedScheme === 'light' ? '6.25%' : '7.5%'
  )
  expect(flippedColorAndTint.targetTintPct).toBe(
    flippedScheme === 'light' ? '6.25%' : '7.5%'
  )
  expect(flippedColorAndTint.baseBg).not.toBe(flippedColorAndTint.targetBg)
  await page.emulateMedia({
    colorScheme: initialColorAndTint.scheme === 'light' ? 'light' : 'dark',
  })

  await expect(page.locator('.page-layout__footer')).toHaveCount(0)
  await expect(
    detailRegionForBase.getByRole('group', { name: 'compared run navigation' })
  ).toHaveCount(0)
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__hit[data-scatter-run-id="${runAID}"]`
    )
  ).toHaveAttribute('data-dimmed', 'true')
  const dotBBoxForHover = (await overviewSection
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runBID}"]`)
    .boundingBox())!
  await page.mouse.move(
    dotBBoxForHover.x + dotBBoxForHover.width / 2,
    dotBBoxForHover.y + dotBBoxForHover.height / 2
  )
  await expect(scatterHoverCard).toContainText('mid-run · base')
  await page.mouse.move(10, 10)
  const compareExitPill = compareHeader.getByRole('button', {
    name: 'Exit compare mode',
  })
  await expect(compareExitPill).toHaveText(/2 runs/)
  await compareExitPill.hover()
  await expect(page.locator('#madoromi-floating-tooltip')).toContainText(
    'Clear comparison'
  )
  const drawerClearBtn = drawerHeader.getByRole('button', {
    name: 'Clear comparison',
  })
  await expect(drawerClearBtn).toBeVisible()
  await expect(drawerClearBtn).toHaveText('Clear')
  await drawerClearBtn.hover()
  await expect(page.locator('#madoromi-floating-tooltip')).toContainText(
    'Exit compare mode'
  )

  // Hovering a checked target card reveals Set as base and swaps base without unchecking.
  const heavyRunCard = page.locator(`[data-run-id="${runCID}"]`)
  const setHeavyBaseBtn = heavyRunCard.getByRole('button', {
    name: 'Set as base',
  })
  await expect(setHeavyBaseBtn).toHaveCSS('opacity', '0')
  await heavyRunCard.hover()
  await expect(setHeavyBaseBtn).toHaveCSS('opacity', '1')
  const setBaseGeom = await heavyRunCard.evaluate(card => {
    const title = card
      .querySelector('.signal-row__title')!
      .getBoundingClientRect()
    const badge = card
      .querySelector('.signal-row__badge')!
      .getBoundingClientRect()
    const btn = card
      .querySelector('.eval-run-card__set-base')!
      .getBoundingClientRect()
    return {
      titleRight: title.right,
      btnLeft: btn.left,
      btnRight: btn.right,
      badgeLeft: badge.left,
    }
  })
  expect(setBaseGeom.btnLeft).toBeGreaterThanOrEqual(setBaseGeom.titleRight - 2)
  expect(setBaseGeom.btnLeft - setBaseGeom.titleRight).toBeLessThanOrEqual(20)
  expect(setBaseGeom.btnRight).toBeLessThanOrEqual(setBaseGeom.badgeLeft + 1)
  await setHeavyBaseBtn.click()
  await expect(
    heavyRunCard.getByRole('checkbox', { name: /heavy-run \(base run\)/ })
  ).toBeChecked()
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${runCID}"]`
    )
  ).toHaveCount(1)

  const midRunCard = page.locator(`[data-run-id="${runBID}"]`)
  const setMidBaseBtn = midRunCard.getByRole('button', { name: 'Set as base' })
  await midRunCard.hover()
  await expect(setMidBaseBtn).toHaveCSS('opacity', '1')
  await setMidBaseBtn.click()
  await expect(
    midRunCard.getByRole('checkbox', { name: /mid-run \(base run\)/ })
  ).toBeChecked()
  await expect(
    overviewSection.locator(
      `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${runBID}"]`
    )
  ).toHaveCount(1)

  // Unchecking the active base checkbox when only 1 target remains promotes heavy-run and auto-exits Compare back to single-run view.
  await midRunCard.getByRole('checkbox').click()
  await expect(compareHeader).toHaveCount(0)
  await expect(
    page.getByRole('treegrid', { name: 'heavy-run test cases' })
  ).toBeVisible()
  await expect(
    heavyRunCard.getByRole('button', { name: 'Colour for heavy-run' })
  ).toBeVisible()
  await expect(heavyRunCard.getByRole('checkbox')).toHaveCount(0)

  // Move pointer off midRunCard onto heavyRunCard: resting unselected compatible card shows icon (not checkbox) with zero inline Compare text.
  await heavyRunCard.hover()
  await expect(
    midRunCard.getByRole('button', { name: 'Compare mid-run' })
  ).toHaveCount(0)
  const midHoverDot = midRunCard.locator('.eval-run-card__hover-glyph')
  const midHoverCheckboxWrap = midRunCard.locator(
    '.eval-run-card__hover-checkbox'
  )
  await expect(midHoverDot).toHaveCSS('opacity', '1')
  await expect(midHoverCheckboxWrap).toHaveCSS('opacity', '0')

  // Hovering an unselected compatible card in single-run mode morphs its dot into a coloured checkbox that enters Compare directly without changing single-run selection.
  await midRunCard.hover()
  await expect(midHoverDot).toHaveCSS('opacity', '0')
  await expect(midHoverCheckboxWrap).toHaveCSS('opacity', '1')
  await midRunCard.getByRole('checkbox', { name: 'Compare mid-run' }).click()
  await expect(compareGrid).toBeVisible()
  await expect(compareExitPill).toHaveText(/2 runs/)

  // Clicking Clear in the Evals drawer header exits Compare cleanly in one click and unchecks all compared runs.
  await expect(drawerClearBtn).toBeVisible()
  await drawerClearBtn.click()
  await expect(compareHeader).toHaveCount(0)
  await expect(drawerClearBtn).toHaveCount(0)
  await expect(heavyRunCard.getByRole('checkbox')).toHaveCount(0)

  // Re-enter Compare and verify clicking the middle header 2 runs pill also exits cleanly back to heavy-run.
  await midRunCard.hover()
  await midRunCard.getByRole('checkbox', { name: 'Compare mid-run' }).click()
  await expect(compareExitPill).toHaveText(/2 runs/)
  await compareExitPill.click()
  await expect(compareHeader).toHaveCount(0)
  await expect(
    page.getByRole('treegrid', { name: 'heavy-run test cases' })
  ).toBeVisible()

  // Clicking the body of mid-run in single-run view still opens mid-run normally.
  await midRunCard.getByRole('button', { name: /^mid-run / }).click()
  await expect(
    page.getByRole('treegrid', { name: 'mid-run test cases' })
  ).toBeVisible()
})

test('2D brush enters Compare on trimmed linear cost from overhanging 100% dots and keeps Run/Compare tables constrained to viewport', async ({
  page,
}) => {
  const run1ID = '0195a200-0000-7000-8000-000000000001'
  const run2ID = '0195a200-0000-7000-8000-000000000002'
  const run3ID = '0195a200-0000-7000-8000-000000000003'

  const makeSummary = (opts: {
    id: string
    name: string
    cost: number
    passRate: number
    passedCount: number
  }) => ({
    id: opts.id,
    evaluation: 'shop-checkout-rca',
    name: opts.name,
    source: 'harbor',
    model: opts.name,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_152_000_000_000n,
    duration: 52_000_000_000n,
    totalCost: opts.cost,
    costCurrency: 'USD',
    caseCount: 4,
    resultCount: 4,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: opts.passedCount,
    failedCount: 4 - opts.passedCount,
    hasPassRule: true,
    hasError: opts.passedCount < 4,
    passAt1: opts.passRate,
    passPowK: opts.passRate,
    passAtK: opts.passRate,
    primaryMetricName: 'rca_accuracy',
    primaryMetricMean: opts.passRate,
    toolCallCount: 4,
    hasToolError: false,
  })

  const summaries = [
    makeSummary({
      id: run1ID,
      name: 'fast-pass',
      cost: 0.048,
      passRate: 1.0,
      passedCount: 4,
    }),
    makeSummary({
      id: run2ID,
      name: 'mid-miss',
      cost: 0.064,
      passRate: 0.75,
      passedCount: 3,
    }),
    makeSummary({
      id: run3ID,
      name: 'top-heavy',
      cost: 0.095,
      passRate: 1.0,
      passedCount: 4,
    }),
  ]

  const buildView = (summary: (typeof summaries)[number]) => {
    const cID = `${summary.id}-c1`
    const rID = `${summary.id}-r1`
    return {
      run: summary,
      comparableRunIDs: summaries.flatMap(s =>
        s.id !== summary.id ? [s.id] : []
      ),
      graders: ['rca_accuracy'],
      cases: [
        {
          id: cID,
          sourceCaseID: 'case-1',
          ordinal: 0,
          name: 'checkout-500-root-cause',
          matched: true,
          hasInput: true,
          inputPreview: 'Inspect checkout latency',
          hasError: false,
          toolCallCount: 2,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: rID,
          caseID: cID,
          repeatIndex: 0,
          ordinal: 0,
          status: 'passed',
          hasError: false,
          duration: 12_000_000_000n,
          totalTokens: 12_000n,
          cost: summary.totalCost,
          costCurrency: 'USD',
          stepCount: 2,
          toolCallCount: 2,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${summary.id}-g1`,
          resultID: rID,
          caseID: cID,
          name: 'rca_accuracy',
          score: 1,
          passed: true,
        },
      ],
      steps: [],
    }
  }

  const views = new Map<string, ReturnType<typeof buildView>>(
    summaries.map(s => [s.id, buildView(s)])
  )

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const requestedID = String(req.params?.runID ?? run1ID)
      return route.fulfill({
        json: { result: views.get(requestedID) ?? views.get(run1ID) },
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
    if (req.method === 'getEvalCase') {
      const view = views.get(run1ID)!
      return route.fulfill({
        json: {
          result: {
            case: view.cases[0]!,
            runs: [
              {
                runID: view.run.id,
                evaluation: view.run.evaluation,
                name: view.run.name,
                source: view.run.source,
                model: view.run.model,
                agent: view.run.agent,
                observedTimestamp: view.run.observedTimestamp,
                caseFound: true,
                caseID: view.cases[0]!.id,
                caseOrdinal: 0,
                caseName: view.cases[0]!.name,
                hasError: false,
                toolCallCount: 2,
                hasToolError: false,
              },
            ],
            results: [{ ...view.results[0]!, runID: view.run.id }],
            grades: [{ ...view.grades[0]!, runID: view.run.id }],
            steps: [],
          },
        },
      })
    }
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 3,
              modelCount: 3,
              distinctCaseCount: 4,
              totalResultCount: 12,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 1,
              storedCostRunCount: 3,
              computedCostRunCount: 0,
              storedDurationRunCount: 3,
              computedDurationRunCount: 0,
              meanPassAt1: 0.917,
              meanPassPowK: 0.917,
              meanPassAtK: 0.917,
              medianRunCost: 0.064,
              costCurrency: 'USD',
              medianRunDuration: 52_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1680, height: 900 })
  await page.goto(`/evals/${run1ID}?time=all`)

  // Single-Run table fits viewport without horizontal overflow, Steps column grows cleanly from 260px,
  // and adding optional columns keeps Test case pinned cleanly inside viewport.
  const singleGrid = page.getByRole('treegrid', {
    name: 'fast-pass test cases',
  })
  await expect(singleGrid).toBeVisible()
  const singleLayoutBefore = await singleGrid.evaluate(table => {
    const scroll = table.closest('.resizable-table__scroll')!
    const cols = [...table.querySelectorAll('colgroup col')].map(col =>
      Number.parseFloat((col as HTMLElement).style.width || '0')
    )
    return {
      clientWidth: scroll.clientWidth,
      scrollWidth: scroll.scrollWidth,
      stepsWidth: cols[1] ?? 0,
    }
  })
  expect(singleLayoutBefore.stepsWidth).toBeGreaterThanOrEqual(260)
  expect(singleLayoutBefore.scrollWidth).toBeLessThanOrEqual(
    singleLayoutBefore.clientWidth + 1
  )

  await page.getByRole('button', { name: 'Columns', exact: true }).click()
  const picker = page.getByRole('group', { name: 'Tree columns' })
  await picker.getByRole('checkbox', { name: 'run fields: Duration' }).click()
  await picker.getByRole('checkbox', { name: 'run fields: Tokens' }).click()
  await picker.getByRole('checkbox', { name: 'run fields: Cost' }).click()
  await page.getByRole('button', { name: 'Columns', exact: true }).click()

  const singleLayoutAfter = await singleGrid.evaluate(table => {
    const scroll = table.closest('.resizable-table__scroll')!
    const head = table.querySelector('thead th.eval-run-tree__first-head')!
    return {
      clientWidth: scroll.clientWidth,
      scrollWidth: scroll.scrollWidth,
      pinned: head.classList.contains('table-cell--pinned'),
    }
  })
  expect(singleLayoutAfter.pinned).toBe(true)
  expect(singleLayoutAfter.scrollWidth).toBeLessThanOrEqual(
    singleLayoutAfter.clientWidth + 1
  )

  // Overview defaults to open on trimmed linear Cost (USD): drag directly from the top rim of the 100% dot (run1)
  // down-right across the 75% dot (run2) and enter Compare mode seamlessly.
  const overview = page.getByRole('region', { name: 'Dataset overview' })
  await expect(page.getByRole('button', { name: 'Overview' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(overview).toBeVisible()
  await expect(
    overview.getByRole('button', { name: 'Cost (USD) filter' })
  ).toBeVisible()

  const dot1Box = (await overview
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${run1ID}"]`)
    .boundingBox())!
  const dot2Box = (await overview
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${run2ID}"]`)
    .boundingBox())!

  const rimStartX = dot1Box.x + dot1Box.width / 2
  const rimStartY = dot1Box.y + dot1Box.height / 2 - 4
  const endX = dot2Box.x + dot2Box.width / 2 + 12
  const endY = dot2Box.y + dot2Box.height / 2 + 10

  await page.mouse.move(rimStartX, rimStartY)
  await page.mouse.down()
  await page.mouse.move(endX, endY, { steps: 6 })
  await expect(
    overview.locator(`.eval-pareto-dot__hit[data-scatter-run-id="${run1ID}"]`)
  ).toHaveAttribute('data-brushed', 'true')
  await expect(
    overview.locator(`.eval-pareto-dot__hit[data-scatter-run-id="${run2ID}"]`)
  ).toHaveAttribute('data-brushed', 'true')
  await page.mouse.up()

  const compareGrid = page.getByRole('treegrid', {
    name: 'Evaluation run comparison',
  })
  await expect(compareGrid).toBeVisible()
  await expect(
    page.locator(`[data-run-id="${run2ID}"]`).getByRole('checkbox')
  ).toBeChecked()
})

test('preserves Pareto SVG DOM identity across clicks without unfold blink or extra RPCs, seats $0 inset, and wraps below 48rem', async ({
  page,
}) => {
  const run1ID = '0195a300-0000-7000-8000-000000000001'
  const run2ID = '0195a300-0000-7000-8000-000000000002'
  const run3ID = '0195a300-0000-7000-8000-000000000003'
  let overviewRpcCalls = 0

  const makeSummary = (opts: {
    id: string
    name: string
    cost: number
    passRate: number
    passedCount: number
  }) => ({
    id: opts.id,
    evaluation: 'stability-suite',
    name: opts.name,
    source: 'harbor',
    model: opts.name,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_152_000_000_000n,
    duration: 52_000_000_000n,
    totalCost: opts.cost,
    costCurrency: 'USD',
    caseCount: 2,
    resultCount: 2,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: opts.passedCount,
    failedCount: 2 - opts.passedCount,
    hasPassRule: true,
    hasError: opts.passedCount < 2,
    passAt1: opts.passRate,
    passPowK: opts.passRate,
    passAtK: opts.passRate,
    primaryMetricName: 'reward',
    primaryMetricMean: opts.passRate,
    toolCallCount: 1,
    hasToolError: false,
  })

  const summaries = [
    makeSummary({
      id: run1ID,
      name: 'zero-cost-run',
      cost: 0,
      passRate: 0.5,
      passedCount: 1,
    }),
    makeSummary({
      id: run2ID,
      name: 'mid-cost-run',
      cost: 0.05,
      passRate: 1.0,
      passedCount: 2,
    }),
    makeSummary({
      id: run3ID,
      name: 'high-cost-run',
      cost: 0.12,
      passRate: 0.5,
      passedCount: 1,
    }),
  ]

  const buildView = (summary: (typeof summaries)[number]) => {
    const cID = `${summary.id}-c1`
    const rID = `${summary.id}-r1`
    return {
      run: summary,
      comparableRunIDs: summaries.flatMap(s =>
        s.id !== summary.id ? [s.id] : []
      ),
      graders: ['reward'],
      cases: [
        {
          id: cID,
          sourceCaseID: 'shared-case-1',
          ordinal: 0,
          name: 'verify-chart-stability',
          matched: true,
          hasInput: true,
          inputPreview: 'Inspect chart stability',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: rID,
          caseID: cID,
          repeatIndex: 0,
          ordinal: 0,
          status: 'passed',
          hasError: false,
          duration: 12_000_000_000n,
          totalTokens: 1200n,
          cost: summary.totalCost,
          costCurrency: 'USD',
          stepCount: 1,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${summary.id}-g1`,
          resultID: rID,
          caseID: cID,
          name: 'reward',
          score: 1,
          passed: true,
        },
      ],
      steps: [
        {
          id: `${summary.id}-s1`,
          resultID: rID,
          caseID: cID,
          ordinal: 0,
          kind: 'tool' as const,
          name: 'inspect_step',
          status: 'ok',
          hasError: false,
          startTime: 1_700_000_100_000_000_000n,
          endTime: 1_700_000_101_000_000_000n,
          duration: 1_000_000_000n,
          totalTokens: 400n,
          inputTokens: 300n,
          outputTokens: 100n,
          cost: 0.01,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
      ],
    }
  }

  const views = new Map<string, ReturnType<typeof buildView>>(
    summaries.map(s => [s.id, buildView(s)])
  )

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const requestedID = String(req.params?.runID ?? run1ID)
      return route.fulfill({
        json: { result: views.get(requestedID) ?? views.get(run1ID) },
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
    if (req.method === 'getEvalCase') {
      const requestedRunIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? run1ID)]
      const activeView = views.get(requestedRunIDs[0]!) ?? views.get(run1ID)!
      return route.fulfill({
        json: {
          result: {
            case: activeView.cases[0]!,
            runs: activeView.cases.map(() => ({
              runID: activeView.run.id,
              evaluation: activeView.run.evaluation,
              name: activeView.run.name,
              source: activeView.run.source,
              model: activeView.run.model,
              agent: activeView.run.agent,
              observedTimestamp: activeView.run.observedTimestamp,
              caseFound: true,
              caseID: activeView.cases[0]!.id,
              caseOrdinal: 0,
              caseName: activeView.cases[0]!.name,
              hasError: false,
              toolCallCount: 1,
              hasToolError: false,
            })),
            results: [{ ...activeView.results[0]!, runID: activeView.run.id }],
            grades: [{ ...activeView.grades[0]!, runID: activeView.run.id }],
            steps: [{ ...activeView.steps[0]!, runID: activeView.run.id }],
          },
        },
      })
    }
    if (req.method === 'getEvalDatasetOverview') {
      overviewRpcCalls += 1
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 3,
              modelCount: 3,
              distinctCaseCount: 2,
              totalResultCount: 6,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 0,
              storedCostRunCount: 3,
              computedCostRunCount: 0,
              storedDurationRunCount: 3,
              computedDurationRunCount: 0,
              meanPassAt1: 0.667,
              meanPassPowK: 0.667,
              meanPassAtK: 0.667,
              medianRunCost: 0.05,
              costCurrency: 'USD',
              medianRunDuration: 52_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/evals/${run1ID}?time=all`)
  await expect(
    page.getByRole('treegrid', { name: 'zero-cost-run test cases' })
  ).toBeVisible()

  const overview = page.getByRole('region', { name: 'Dataset overview' })
  await expect(page.getByRole('button', { name: 'Overview' })).toHaveAttribute(
    'aria-pressed',
    'true'
  )
  await expect(overview).toBeVisible()
  await expect(overview.locator('.lc-brush-context')).toBeVisible()
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(3)
  expect(overviewRpcCalls).toBe(1)

  // $0 dot sits cleanly to the right of the left Y-axis spine (10px inset) rather than clipped by the border.
  const zeroDotInset = await overview.evaluate(root => {
    const axesLeft = root
      .querySelector('.metric-axes')!
      .getBoundingClientRect().left
    const hitRect = root
      .querySelector(
        '.eval-pareto-dot__hit[data-scatter-run-id="0195a300-0000-7000-8000-000000000001"]'
      )!
      .getBoundingClientRect()
    return {
      axesLeft,
      dotCenterX: hitRect.left + hitRect.width / 2,
    }
  })
  expect(
    zeroDotInset.dotCenterX - zeroDotInset.axesLeft
  ).toBeGreaterThanOrEqual(7)

  // Install DOM sentinel on the Pareto scatter SVG and an animationstart listener for overview-unfold.
  await page.evaluate(() => {
    const svg = document.querySelector('.eval-pareto-chart__plot-host svg')
    const unfoldTarget =
      document.querySelector<HTMLElement>('.overview-section')
    if (!svg || !unfoldTarget) return
    svg.setAttribute('data-sentinel', 'alive')
    unfoldTarget.dataset.unfoldReplays = '0'
    unfoldTarget.addEventListener('animationstart', event => {
      if (
        event instanceof AnimationEvent &&
        event.animationName.includes('overview-unfold')
      ) {
        const nextCount =
          Number.parseInt(unfoldTarget.dataset.unfoldReplays ?? '0', 10) + 1
        unfoldTarget.dataset.unfoldReplays = String(nextCount)
      }
    })
  })

  // Click another run card, a test case row, a step row, and enter/exit Compare mode via checkbox & Clear.
  await page
    .locator(`[data-run-id="${run2ID}"]`)
    .getByRole('button', {
      name: /^mid-cost-run /,
    })
    .click()
  await expect(
    page.getByRole('treegrid', { name: 'mid-cost-run test cases' })
  ).toBeVisible()

  const run2Grid = page.getByRole('treegrid', {
    name: 'mid-cost-run test cases',
  })
  await run2Grid
    .getByRole('button', { name: /^Expand verify-chart-stability/ })
    .click()
  await run2Grid.getByText('inspect_step').first().click()
  await expect(run2Grid.locator('tr[aria-selected="true"]')).toContainText(
    'inspect_step'
  )

  const highRunCard = page.locator(`[data-run-id="${run3ID}"]`)
  await highRunCard.hover()
  await highRunCard
    .getByRole('checkbox', { name: 'Compare high-cost-run' })
    .click()
  await expect(
    page.getByRole('treegrid', { name: 'Evaluation run comparison' })
  ).toBeVisible()
  await page.getByRole('button', { name: 'Clear comparison' }).click()
  await expect(
    page.getByRole('treegrid', { name: 'Evaluation run comparison' })
  ).toHaveCount(0)
  await expect(run2Grid).toBeVisible()
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(3)
  await page.evaluate(
    () =>
      new Promise<void>(resolve =>
        requestAnimationFrame(() => requestAnimationFrame(() => resolve()))
      )
  )

  const stability = await page.evaluate(() => {
    const svg = document.querySelector('.eval-pareto-chart__plot-host svg')
    const unfoldTarget =
      document.querySelector<HTMLElement>('.overview-section')
    return {
      sameSvgNode: svg?.getAttribute('data-sentinel') === 'alive',
      unfoldReplayCount: Number.parseInt(
        unfoldTarget?.dataset.unfoldReplays ?? '-1',
        10
      ),
    }
  })
  expect(stability.sameSvgNode).toBe(true)
  expect(stability.unfoldReplayCount).toBe(0)
  expect(overviewRpcCalls).toBe(1)

  // Narrow viewport (< 48rem) stacks top legend, Y control, plot, and X control vertically with zero horizontal overflow,
  // while the top WorkspaceToolbar remains on a single row at 920px with inactive icon tabs and full active tab.
  await page.setViewportSize({ width: 920, height: 900 })
  await expect
    .poll(() =>
      page.evaluate(() => {
        const header = document
          .querySelector('.workspace-toolbar-header')!
          .getBoundingClientRect()
        const inactiveLabel = document
          .querySelector(
            '.primary-navigation .tab:not([aria-current="page"]) .primary-navigation__label'
          )!
          .getBoundingClientRect()
        const activeLabel = document
          .querySelector(
            '.primary-navigation .tab[aria-current="page"] .primary-navigation__label'
          )!
          .getBoundingClientRect()
        return {
          singleRow: header.height <= 56,
          inactiveIconOnly:
            inactiveLabel.width <= 2 && inactiveLabel.height <= 2,
          activeLabelVisible: activeLabel.width >= 20,
        }
      })
    )
    .toEqual({
      singleRow: true,
      inactiveIconOnly: true,
      activeLabelVisible: true,
    })

  await page.setViewportSize({ width: 700, height: 900 })
  await expect
    .poll(() =>
      overview.evaluate(root => {
        const legend = root
          .querySelector('.eval-pareto-chart__legend')!
          .getBoundingClientRect()
        const yCtrl = root
          .querySelector('.eval-pareto-chart__y-control')!
          .getBoundingClientRect()
        const main = root
          .querySelector('.eval-pareto-chart__main')!
          .getBoundingClientRect()
        const xCtrl = root
          .querySelector('.eval-pareto-chart__x-control')!
          .getBoundingClientRect()
        return {
          yControlAbovePlot: main.top >= yCtrl.bottom - 1,
          xControlAbovePlot: main.top >= xCtrl.bottom - 1,
          legendAbovePlot: main.top >= legend.bottom - 1,
          noHorizontalOverflow:
            document.documentElement.scrollWidth <= window.innerWidth + 1,
          windowWidth: window.innerWidth,
        }
      })
    )
    .toEqual({
      yControlAbovePlot: true,
      xControlAbovePlot: true,
      legendAbovePlot: true,
      noHorizontalOverflow: true,
      windowWidth: 700,
    })
})

test('enforces 22-run Compare cap, row-level disclosure without Tree disclosure header buttons, tree-driven 2-run scoping, and Model/Agent/Source/Local tags drawer filters', async ({
  page,
}) => {
  const runIDs = Array.from(
    { length: 23 },
    (_, idx) =>
      `0195a400-0000-7000-8000-0000000000${String(idx + 1).padStart(2, '0')}`
  )
  const summaries = runIDs.map((id, idx) => ({
    id,
    evaluation: 'guardrails-suite',
    name: `run-${idx + 1}`,
    source: idx % 2 === 0 ? 'harbor' : 'parquet',
    model: idx < 2 ? 'gpt-5' : idx < 4 ? 'claude-sonnet' : `model-${idx + 1}`,
    agent: idx === 0 ? 'codex-cli' : 'claude-code',
    observedTimestamp: 1_700_000_200_000_000_000n - BigInt(idx * 1_000_000),
    startTime: 1_700_000_100_000_000_000n - BigInt(idx * 1_000_000),
    endTime: 1_700_000_150_000_000_000n,
    duration: 50_000_000_000n,
    totalCost: 0.1 * (idx + 1),
    costCurrency: 'USD',
    caseCount: 2,
    resultCount: 2,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: 1,
    failedCount: 1,
    hasPassRule: true,
    hasError: false,
    passAt1: 0.5,
    passPowK: 0.5,
    passAtK: 0.5,
    primaryMetricName: 'reward',
    primaryMetricMean: 0.5,
    toolCallCount: 2,
    hasToolError: false,
    localTags: idx === 0 ? ['baseline'] : idx === 2 ? ['flaky'] : [],
    localNote: idx === 0 ? 'Primary reference run' : null,
  }))

  const buildRunView = (summary: (typeof summaries)[number]) => {
    const c1ID = `${summary.id}-c1`
    const c2ID = `${summary.id}-c2`
    const r1ID = `${summary.id}-r1`
    const r2ID = `${summary.id}-r2`
    return {
      run: summary,
      comparableRunIDs: runIDs.filter(id => id !== summary.id),
      graders: ['reward'],
      cases: [
        {
          id: c1ID,
          sourceCaseID: 'guard-case-1',
          ordinal: 0,
          name: 'heavy-300-case',
          matched: true,
          hasInput: true,
          inputPreview: 'Case with 300 steps',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          id: c2ID,
          sourceCaseID: 'guard-case-2',
          ordinal: 1,
          name: 'heavy-201-case',
          matched: true,
          hasInput: true,
          inputPreview: 'Case with 201 steps',
          hasError: true,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: r1ID,
          caseID: c1ID,
          repeatIndex: 0,
          ordinal: 0,
          status: 'passed',
          hasError: false,
          stepCount: 300,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          id: r2ID,
          caseID: c2ID,
          repeatIndex: 0,
          ordinal: 0,
          status: 'failed',
          hasError: true,
          stepCount: 201,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${summary.id}-g1`,
          resultID: r1ID,
          caseID: c1ID,
          name: 'reward',
          score: 1,
          passed: true,
        },
        {
          id: `${summary.id}-g2`,
          resultID: r2ID,
          caseID: c2ID,
          name: 'reward',
          score: 0,
          passed: false,
        },
      ],
      steps: [],
    }
  }

  const views = new Map(summaries.map(s => [s.id, buildRunView(s)]))
  const singleStepHydrationRequests: string[] = []

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const requestedID = String(req.params?.runID ?? runIDs[0]!)
      return route.fulfill({
        json: { result: views.get(requestedID) ?? views.get(runIDs[0]!) },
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
    if (req.method === 'getEvalCase') {
      const requestedRunIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? runIDs[0]!)]
      const requestedCaseKey = String(req.params?.caseID ?? `${runIDs[0]!}-c1`)
      if (requestedRunIDs.length === 1) {
        singleStepHydrationRequests.push(
          `${requestedRunIDs[0]}:${requestedCaseKey}`
        )
      }
      const activeViews = requestedRunIDs.flatMap(id => {
        const found = views.get(id)
        return found ? [found] : []
      })
      const primaryView = activeViews[0] ?? views.get(runIDs[0]!)!
      const primaryCase =
        primaryView.cases.find(
          c => c.id === requestedCaseKey || c.sourceCaseID === requestedCaseKey
        ) ?? primaryView.cases[0]!
      const matchKey = primaryCase.sourceCaseID ?? primaryCase.id
      const runsPayload = []
      const resultsPayload = []
      const gradesPayload = []
      const stepsPayload = []
      for (const view of activeViews) {
        const cMatch =
          view.cases.find(
            c =>
              (c.sourceCaseID ?? c.id) === matchKey || c.id === requestedCaseKey
          ) ?? view.cases[0]!
        runsPayload.push({
          runID: view.run.id,
          evaluation: view.run.evaluation,
          name: view.run.name,
          source: view.run.source,
          model: view.run.model,
          agent: view.run.agent,
          observedTimestamp: view.run.observedTimestamp,
          caseFound: true,
          caseID: cMatch.id,
          caseOrdinal: cMatch.ordinal,
          caseName: cMatch.name,
          hasError: cMatch.hasError,
          toolCallCount: cMatch.toolCallCount,
          hasToolError: cMatch.hasToolError,
        })
        for (const r of view.results) {
          if (r.caseID === cMatch.id) {
            resultsPayload.push({ ...r, runID: view.run.id })
          }
        }
        for (const g of view.grades) {
          if (g.caseID === cMatch.id) {
            gradesPayload.push({ ...g, runID: view.run.id })
          }
        }
        const firstRes = view.results.find(r => r.caseID === cMatch.id)
        if (firstRes) {
          const stepCount = firstRes.stepCount
          for (let sIdx = 0; sIdx < stepCount; sIdx++) {
            stepsPayload.push({
              id: `${view.run.id}-${cMatch.id}-s-${sIdx}`,
              runID: view.run.id,
              resultID: firstRes.id,
              caseID: cMatch.id,
              ordinal: sIdx,
              kind: 'tool',
              name: `step_${sIdx}`,
              status: 'ok',
              hasError: false,
              toolCallCount: 0,
            })
          }
        }
      }
      return route.fulfill({
        json: {
          result: {
            case: primaryCase,
            runs: runsPayload,
            results: resultsPayload,
            grades: gradesPayload,
            steps: stepsPayload,
          },
        },
      })
    }
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 23,
              modelCount: 21,
              distinctCaseCount: 2,
              totalResultCount: 46,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 23,
              storedCostRunCount: 23,
              computedCostRunCount: 0,
              storedDurationRunCount: 23,
              computedDurationRunCount: 0,
              meanPassAt1: 0.5,
              meanPassPowK: 0.5,
              meanPassAtK: 0.5,
              medianRunCost: 1.2,
              costCurrency: 'USD',
              medianRunDuration: 50_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/evals/${runIDs[0]!}`)
  const singleHeader = page.getByRole('region', { name: 'Evaluation results' })
  await expect(singleHeader).toBeVisible()

  // Single-Run omits header Tree disclosure buttons while individual single-case expansion stays enabled.
  await expect(
    singleHeader.getByRole('group', { name: 'Tree disclosure' })
  ).toHaveCount(0)
  await expect(
    singleHeader.getByRole('button', { name: 'Expand all' })
  ).toHaveCount(0)
  await expect(
    singleHeader.getByRole('button', { name: 'Collapse all' })
  ).toHaveCount(0)

  const singleGrid = page.getByRole('treegrid', { name: 'run-1 test cases' })
  await singleGrid
    .locator(`tr[data-eval-row-id="case:${runIDs[0]!}-c2"]`)
    .getByRole('button', { name: 'Expand heavy-201-case, 201 steps' })
    .click()
  await expect(
    singleGrid.locator(
      `tr[data-eval-row-id="case:${runIDs[0]!}-c2:step:${runIDs[0]!}-${runIDs[0]!}-c2-s-0"]`
    )
  ).toBeVisible()

  // Drawer run-summary filters: Dataset [count], Model, Agent, Source, Local tags -> filters both drawer & Overview Pareto scatter.
  const overview = page.getByRole('region', { name: 'Dataset overview' })
  await expect(overview).toBeVisible()
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(23)

  const drawerHeader = page.getByRole('region', { name: 'Evals list header' })
  await drawerHeader.getByRole('button', { name: 'Filters' }).click()
  const filterPopover = page.getByRole('group', { name: 'Filters options' })
  await expect(
    filterPopover.getByRole('button', { name: 'Dataset guardrails-suite [23]' })
  ).toBeVisible()
  await filterPopover.getByRole('button', { name: 'Model gpt-5 [2]' }).click()
  await filterPopover
    .getByRole('button', { name: 'Agent codex-cli [1]' })
    .click()
  await filterPopover
    .getByRole('button', { name: 'Source harbor [12]' })
    .click()
  await filterPopover.getByRole('button', { name: 'Has note [1]' }).click()
  await filterPopover.getByRole('button', { name: 'Apply' }).click()

  await expect(
    drawerHeader.getByRole('button', { name: 'Filters [4]' })
  ).toBeVisible()
  await expect(page.locator('.eval-run-card')).toHaveCount(1)
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(1)

  await drawerHeader.getByRole('button', { name: 'Filters [4]' }).click()
  await filterPopover.getByRole('button', { name: 'Clear filters' }).click()
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(23)

  // Enter Compare via drawer cards 2..5 and Shift+click Pareto scatter dots 6..22 (22 runs total) -> 23rd caps at 22 runs.
  for (let idx = 1; idx < 5; idx++) {
    const card = page.locator(`[data-run-id="${runIDs[idx]!}"]`)
    await card.hover()
    await card.getByRole('checkbox', { name: `Compare run-${idx + 1}` }).click()
  }
  for (let idx = 5; idx < 22; idx++) {
    await overview
      .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runIDs[idx]!}"]`)
      .click({ modifiers: ['Shift'] })
  }

  const compareHeader = page.getByRole('region', {
    name: 'Evaluation comparison',
    exact: true,
  })
  await expect(
    compareHeader.getByRole('button', { name: 'Exit compare mode' })
  ).toHaveText(/22 runs/)

  // Shift+clicking the 23rd dot keeps Compare at 22 runs, and filtering to model-23 shows its card disabled at 22.
  await overview
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runIDs[22]!}"]`)
    .click({ modifiers: ['Shift'] })
  await expect(
    compareHeader.getByRole('button', { name: 'Exit compare mode' })
  ).toHaveText(/22 runs/)

  await drawerHeader.getByRole('button', { name: 'Filters' }).click()
  await filterPopover
    .getByRole('button', { name: 'Model model-23 [1]' })
    .click()
  await filterPopover.getByRole('button', { name: 'Apply' }).click()

  const run23Card = page.locator(`[data-run-id="${runIDs[22]!}"]`)
  const run23Checkbox = run23Card.getByRole('checkbox', {
    name: 'Compare run-23',
  })
  await expect(run23Checkbox).toBeDisabled()
  await expect(run23Card.locator('.eval-run-card__checkbox')).toHaveAttribute(
    'title',
    'Compare limit reached (22 runs)'
  )

  await drawerHeader.getByRole('button', { name: 'Filters [1]' }).click()
  await filterPopover.getByRole('button', { name: 'Clear filters' }).click()

  await overview
    .locator(`.eval-pareto-dot__hit[data-scatter-run-id="${runIDs[21]!}"]`)
    .click({ modifiers: ['Shift'] })
  await expect(
    compareHeader.getByRole('button', { name: 'Exit compare mode' })
  ).toHaveText(/21 runs/)

  await drawerHeader.getByRole('button', { name: 'Filters' }).click()
  await filterPopover
    .getByRole('button', { name: 'Model model-23 [1]' })
    .click()
  await filterPopover.getByRole('button', { name: 'Apply' }).click()
  await expect(run23Checkbox).toBeEnabled()
  await drawerHeader.getByRole('button', { name: 'Filters [1]' }).click()
  await filterPopover.getByRole('button', { name: 'Clear filters' }).click()

  // Compare omits header Tree disclosure buttons, and collapsing/re-expanding a case row reveals Level 1 per-run rows without bulk getEvalCase fetches.
  await expect(
    compareHeader.getByRole('group', { name: 'Tree disclosure' })
  ).toHaveCount(0)
  await expect(
    compareHeader.getByRole('button', { name: 'Collapse all' })
  ).toHaveCount(0)
  await expect(
    compareHeader.getByRole('button', { name: 'Expand all cases' })
  ).toHaveCount(0)

  singleStepHydrationRequests.length = 0
  const compareGrid = page.getByRole('treegrid', {
    name: 'Evaluation run comparison',
  })
  const firstCaseRow = compareGrid.locator(
    `tr[data-eval-compare-row-id="case:${runIDs[0]!}-c1"]`
  )
  await firstCaseRow.getByRole('button', { name: /Expand .* 21 runs/ }).click()
  await expect(
    compareGrid.locator(
      `tr[data-eval-compare-row-id="run:${runIDs[0]!}-c1:${runIDs[0]!}"]`
    )
  ).toBeVisible()
  await firstCaseRow
    .getByRole('button', { name: /Collapse .* 21 runs/ })
    .click()
  await expect(
    compareGrid.locator(
      `tr[data-eval-compare-row-id="run:${runIDs[0]!}-c1:${runIDs[0]!}"]`
    )
  ).toHaveCount(0)
  await firstCaseRow.getByRole('button', { name: /Expand .* 21 runs/ }).click()
  await expect(
    compareGrid.locator(
      `tr[data-eval-compare-row-id="run:${runIDs[0]!}-c1:${runIDs[0]!}"]`
    )
  ).toBeVisible()
  expect(singleStepHydrationRequests).toHaveLength(0)

  // Clicking a non-base run row (run-4) in Compare Tree switches Detail 1-to-1 to run-4 Result.
  await compareGrid
    .locator(
      `tr[data-eval-compare-row-id="run:${runIDs[0]!}-c1:${runIDs[3]!}"]`
    )
    .locator('td')
    .first()
    .click()
  const compareDetails = page.getByRole('region', {
    name: 'Evaluation comparison details',
  })
  await expect(
    compareDetails.locator('summary.detail-bubble__heading')
  ).toContainText('Result')
  await expect(
    compareDetails.getByRole('button', { name: 'Selected model run-4' })
  ).toBeVisible()

  // Compare omits bottom SignalFooter and switches models via CompareDetailRunPicker inside the Detail header.
  await expect(page.locator('.page-layout__footer')).toHaveCount(0)
  await compareDetails
    .getByRole('button', { name: 'Selected model run-4' })
    .click()
  await compareDetails
    .getByRole('button', { name: 'run-2', exact: true })
    .click()
  await expect(
    compareDetails.getByRole('button', { name: 'Selected model run-2' })
  ).toBeVisible()
  await expect(
    compareGrid.locator(
      `tr[data-eval-compare-row-id="run:${runIDs[0]!}-c1:${runIDs[1]!}"]`
    )
  ).toHaveAttribute('aria-selected', 'true')

  // Clicking the Test case row returns to EvalCompareDetails with all 21 aggregate grades and Compared model run-2 pill.
  await firstCaseRow.locator('td').first().click()
  await expect(
    compareDetails.getByRole('button', { name: 'Compared model run-2' })
  ).toBeVisible()
  const rewardGroup = compareDetails.getByRole('group', {
    name: 'reward comparison',
  })
  await expect(rewardGroup.locator('.compare-grade-item')).toHaveCount(21)
  await expect(rewardGroup).toContainText('run-1')
  await expect(rewardGroup).toContainText('run-2')
  await expect(rewardGroup).toContainText('run-4')
})

test('keeps 3-pane Compare middle header at 48px without overflow or clipped buttons at 1440x900', async ({
  page,
}) => {
  const baseID = '0195a500-0000-7000-8000-000000000001'
  const candID = '0195a500-0000-7000-8000-000000000002'
  const caseCount = 8

  const makeSummary = (id: string, name: string, passed: boolean) => ({
    id,
    evaluation: 'agent-benchmark-suite',
    name,
    source: 'harbor',
    model: name,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_150_000_000_000n,
    duration: 50_000_000_000n,
    totalCost: 0.25,
    costCurrency: 'USD',
    caseCount,
    resultCount: caseCount,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: passed ? caseCount : 0,
    failedCount: passed ? 0 : caseCount,
    hasPassRule: true,
    hasError: !passed,
    passAt1: passed ? 1 : 0,
    passPowK: passed ? 1 : 0,
    passAtK: passed ? 1 : 0,
    primaryMetricName: 'reward',
    primaryMetricMean: passed ? 1 : 0,
    toolCallCount: caseCount,
    hasToolError: false,
  })

  const summaries = [
    makeSummary(baseID, 'baseline-run', true),
    makeSummary(candID, 'candidate-run', false),
  ]

  const buildView = (summary: (typeof summaries)[number], passed: boolean) => {
    const cases = Array.from({ length: caseCount }, (_, idx) => ({
      id: `${summary.id}-c${idx + 1}`,
      sourceCaseID: `suite-case-${idx + 1}`,
      ordinal: idx,
      name: `case-${idx + 1}`,
      matched: true,
      hasInput: true,
      inputPreview: `Inspect case ${idx + 1}`,
      hasError: !passed,
      toolCallCount: 1,
      hasToolError: false,
    }))
    const results = cases.map(c => ({
      id: `${c.id}-r1`,
      caseID: c.id,
      repeatIndex: 0,
      ordinal: 0,
      status: passed ? 'passed' : 'failed',
      hasError: !passed,
      stepCount: 1,
      toolCallCount: 1,
      hasToolError: false,
    }))
    const grades = results.map(r => ({
      id: `${r.id}-g1`,
      resultID: r.id,
      caseID: r.caseID,
      name: 'reward',
      score: passed ? 1 : 0,
      passed,
    }))
    return {
      run: summary,
      comparableRunIDs: summaries.flatMap(s =>
        s.id !== summary.id ? [s.id] : []
      ),
      graders: ['reward'],
      cases,
      results,
      grades,
      steps: [],
    }
  }

  const views = new Map([
    [baseID, buildView(summaries[0]!, true)],
    [candID, buildView(summaries[1]!, false)],
  ])

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const requestedID = String(req.params?.runID ?? baseID)
      return route.fulfill({
        json: { result: views.get(requestedID) ?? views.get(baseID) },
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
    if (req.method === 'getEvalCase') {
      const requestedRunIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? baseID)]
      const activeViews = requestedRunIDs.flatMap(id => {
        const found = views.get(id)
        return found ? [found] : []
      })
      const primaryView = activeViews[0] ?? views.get(baseID)!
      const primaryCase = primaryView.cases[0]!
      return route.fulfill({
        json: {
          result: {
            case: primaryCase,
            runs: activeViews.map(view => ({
              runID: view.run.id,
              evaluation: view.run.evaluation,
              name: view.run.name,
              source: view.run.source,
              model: view.run.model,
              agent: view.run.agent,
              observedTimestamp: view.run.observedTimestamp,
              caseFound: true,
              caseID: view.cases[0]!.id,
              caseOrdinal: 0,
              caseName: view.cases[0]!.name,
              hasError: view.cases[0]!.hasError,
              toolCallCount: 1,
              hasToolError: false,
            })),
            results: activeViews.map(view => ({
              ...view.results[0]!,
              runID: view.run.id,
            })),
            grades: activeViews.map(view => ({
              ...view.grades[0]!,
              runID: view.run.id,
            })),
            steps: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/evals/${baseID}?time=all`)
  await expect(
    page.getByRole('treegrid', { name: 'baseline-run test cases' })
  ).toBeVisible()

  const candCard = page.locator(`[data-run-id="${candID}"]`)
  await candCard.hover()
  await candCard
    .getByRole('checkbox', { name: 'Compare candidate-run' })
    .click()

  await expect(page.locator('#signal-drawer-panel')).toBeVisible()
  await expect(page.locator('#signal-drawer-detail')).toBeVisible()

  const compareHeader = page.getByRole('region', {
    name: 'Evaluation comparison',
    exact: true,
  })
  await expect(compareHeader).toBeVisible()
  await expect(compareHeader).toContainText('[1/8 regressed]')
  await expect(compareHeader).toHaveCSS('height', '48px')
  await expect(compareHeader).not.toHaveClass(/pane-header--overflow/)
  await expect(
    compareHeader.locator(
      '.pane-header__title-row [aria-label^="Exit compare mode"]'
    )
  ).toHaveCount(0)

  const headerBox = (await compareHeader.boundingBox())!
  expect(headerBox.height).toBe(48)

  const buttonNames = [
    'Exit compare mode, 2 runs',
    'Previous regression',
    'Next regression',
    'Outcomes',
    'Columns',
  ]
  for (const name of buttonNames) {
    const button = compareHeader.getByRole('button', { name, exact: true })
    await expect(button).toBeVisible()
    const box = (await button.boundingBox())!
    expect(box.x).toBeGreaterThanOrEqual(headerBox.x)
    expect(box.x + box.width).toBeLessThanOrEqual(headerBox.x + headerBox.width)
  }
})

test('assigns non-heatmap Madoromi gradient ink family colours and slices Overview scatter live via Model families, Reasoning, and Prompt dropdowns', async ({
  page,
}) => {
  await page.emulateMedia({ colorScheme: 'dark' })

  const runSpecs = [
    {
      id: '0195e000-0000-7000-8000-000000000001',
      name: 'claude-low-concise',
      model: 'claude-sonnet-4-6',
      reasoningEffort: 'low',
      promptVariant: 'concise',
      cost: 0.42,
      score: 0.85,
    },
    {
      id: '0195e000-0000-7000-8000-000000000002',
      name: 'claude-high-step',
      model: 'claude-opus-4-6',
      reasoningEffort: 'high',
      promptVariant: 'step',
      cost: 1.65,
      score: 0.98,
    },
    {
      id: '0195e000-0000-7000-8000-000000000003',
      name: 'gpt-high-step',
      model: 'gpt-5.4',
      reasoningEffort: 'high',
      promptVariant: 'step',
      cost: 1.15,
      score: 0.94,
    },
    {
      id: '0195e000-0000-7000-8000-000000000004',
      name: 'gemini-low-concise',
      model: 'gemini-2.5-pro',
      reasoningEffort: 'low',
      promptVariant: 'concise',
      cost: 0.35,
      score: 0.88,
    },
    {
      id: '0195e000-0000-7000-8000-000000000005',
      name: 'deepseek-high-concise',
      model: 'deepseek-r1',
      reasoningEffort: 'high',
      promptVariant: 'concise',
      cost: 0.25,
      score: 0.78,
    },
  ] as const

  const summaries = runSpecs.map((spec, idx) => ({
    id: spec.id,
    evaluation: 'orca-bench-rca',
    name: spec.name,
    source: 'harbor',
    model: spec.model,
    agent: 'codex-cli',
    promptVariant: spec.promptVariant,
    reasoningEffort: spec.reasoningEffort,
    observedTimestamp: 1_700_000_200_000_000_000n - BigInt(idx * 1_000_000),
    startTime: 1_700_000_100_000_000_000n - BigInt(idx * 1_000_000),
    endTime: 1_700_000_190_000_000_000n,
    duration: 90_000_000_000n,
    totalCost: spec.cost,
    costCurrency: 'USD',
    caseCount: 10,
    resultCount: 10,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: Math.round(spec.score * 10),
    failedCount: 10 - Math.round(spec.score * 10),
    hasPassRule: true,
    hasError: false,
    passAt1: spec.score,
    passPowK: spec.score,
    passAtK: spec.score,
    primaryMetricName: 'reward',
    primaryMetricMean: spec.score,
    toolCallCount: 4,
    hasToolError: false,
  }))

  const buildView = (summary: (typeof summaries)[number]) => ({
    run: summary,
    comparableRunIDs: summaries.flatMap(s =>
      s.id !== summary.id ? [s.id] : []
    ),
    graders: ['reward'],
    cases: [
      {
        id: `${summary.id}-c1`,
        sourceCaseID: 'case-1',
        ordinal: 0,
        name: 'checkout-latency',
        matched: true,
        hasInput: true,
        inputPreview: 'Inspect checkout',
        hasError: false,
        toolCallCount: 1,
        hasToolError: false,
      },
    ],
    results: [
      {
        id: `${summary.id}-r1`,
        caseID: `${summary.id}-c1`,
        repeatIndex: 0,
        ordinal: 0,
        status: 'passed',
        hasError: false,
        stepCount: 1,
        toolCallCount: 1,
        hasToolError: false,
      },
    ],
    grades: [
      {
        id: `${summary.id}-g1`,
        resultID: `${summary.id}-r1`,
        caseID: `${summary.id}-c1`,
        name: 'reward',
        score: 1,
        passed: true,
      },
    ],
    steps: [],
  })

  const views = new Map<string, ReturnType<typeof buildView>>(
    summaries.map(s => [s.id, buildView(s)])
  )

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
    if (req.method === 'getStats') {
      return route.fulfill({
        json: {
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
      return route.fulfill({ json: { result: summaries } })
    }
    if (req.method === 'getEvalRunView') {
      const id = String(req.params?.runID ?? summaries[0]!.id)
      return route.fulfill({
        json: { result: views.get(id) ?? views.get(summaries[0]!.id) },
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
    if (req.method === 'getEvalCase') {
      const view = views.get(summaries[0]!.id)!
      return route.fulfill({
        json: {
          result: {
            case: view.cases[0]!,
            runs: [
              {
                runID: view.run.id,
                evaluation: view.run.evaluation,
                name: view.run.name,
                source: view.run.source,
                model: view.run.model,
                agent: view.run.agent,
                observedTimestamp: view.run.observedTimestamp,
                caseFound: true,
                caseID: view.cases[0]!.id,
                caseOrdinal: 0,
                caseName: view.cases[0]!.name,
                hasError: false,
                toolCallCount: 1,
                hasToolError: false,
              },
            ],
            results: [{ ...view.results[0]!, runID: view.run.id }],
            grades: [{ ...view.grades[0]!, runID: view.run.id }],
            steps: [],
          },
        },
      })
    }
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 5,
              modelCount: 5,
              distinctCaseCount: 10,
              totalResultCount: 50,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 0,
              storedCostRunCount: 5,
              computedCostRunCount: 0,
              storedDurationRunCount: 5,
              computedDurationRunCount: 0,
              meanPassAt1: 0.886,
              meanPassPowK: 0.886,
              meanPassAtK: 0.886,
              medianRunCost: 0.42,
              costCurrency: 'USD',
              medianRunDuration: 90_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/evals/${summaries[0]!.id}?time=all`)

  const overview = page.getByRole('region', { name: 'Dataset overview' })
  await expect(overview).toBeVisible()
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(5)
  await expect(overview).not.toContainText('Variant')
  await expect(overview.locator('.eval-overview-legend__footer')).toHaveCount(0)

  // Verify each run receives a distinct swatch colour, with the legend icon matching
  // the first run of each family and free of heatmap anchor colours.
  const dotColors = await overview.evaluate(() => {
    const readFill = (id: string) => {
      const hit = document.querySelector(
        `.eval-pareto-dot__hit[data-scatter-run-id="${id}"]`
      )
      const dot = hit?.previousElementSibling
      return dot instanceof SVGElement ? getComputedStyle(dot).fill : ''
    }
    const readLegend = (label: string) => {
      const btn = [
        ...document.querySelectorAll('.eval-overview-legend__family'),
      ].find(node => node.textContent?.includes(label))
      const item = btn?.closest('.eval-overview-legend__family-item')
      const dot = item?.querySelector(
        '.eval-overview-legend__glyph, .eval-overview-legend__dot'
      )
      return dot instanceof SVGElement
        ? getComputedStyle(dot).color
        : dot
          ? getComputedStyle(dot).backgroundColor
          : ''
    }
    return {
      claude1: readFill('0195e000-0000-7000-8000-000000000001'),
      claude2: readFill('0195e000-0000-7000-8000-000000000002'),
      gpt: readFill('0195e000-0000-7000-8000-000000000003'),
      gemini: readFill('0195e000-0000-7000-8000-000000000004'),
      deepseek: readFill('0195e000-0000-7000-8000-000000000005'),
      legendClaude: readLegend('Claude'),
      legendGpt: readLegend('GPT'),
    }
  })
  // Alphabetical family order: Claude, DeepSeek, Gemini, GPT.
  const orderedLabels = await overview
    .locator('.eval-overview-legend__name')
    .allTextContents()
  expect(orderedLabels.map(t => t.trim())).toEqual([
    'Claude',
    'DeepSeek',
    'Gemini',
    'GPT',
  ])
  for (const label of ['Claude [2]', 'DeepSeek [1]', 'Gemini [1]', 'GPT [1]']) {
    await expect(
      overview.getByRole('button', {
        name: new RegExp(`^${label.replaceAll(/[.*+?^${}()|[\]\\]/g, '\\$&')}`),
      })
    ).toBeVisible()
  }
  expect(dotColors.claude1).not.toBe('')
  expect(dotColors.claude1).not.toBe(dotColors.claude2)
  expect([dotColors.claude1, dotColors.claude2]).toContain(
    dotColors.legendClaude
  )
  expect(dotColors.gpt).toBe(dotColors.legendGpt)
  expect(
    new Set([
      dotColors.claude1,
      dotColors.claude2,
      dotColors.gpt,
      dotColors.gemini,
      dotColors.deepseek,
    ]).size
  ).toBe(5)

  // Pure Overview header places horizontal model families on the left and axes on the right above the plot (zero filter pills or funnel button).
  await expect(overview.locator('.eval-overview-legend__heading')).toHaveCount(
    0
  )
  await expect(overview.locator('.eval-overview-legend__controls')).toHaveCount(
    0
  )
  await expect(
    overview.getByRole('button', { name: /^Reasoning:/ })
  ).toHaveCount(0)
  await expect(overview.getByRole('button', { name: /^Prompt:/ })).toHaveCount(
    0
  )
  await expect(overview.getByRole('button', { name: /^Filters/ })).toHaveCount(
    0
  )
  const legendTopLayout = await overview.evaluate(() => {
    const yCtrl = document
      .querySelector('.eval-pareto-chart__y-control')!
      .getBoundingClientRect()
    const xCtrl = document
      .querySelector('.eval-pareto-chart__x-control')!
      .getBoundingClientRect()
    const main = document
      .querySelector('.eval-pareto-chart__main')!
      .getBoundingClientRect()
    const families = document
      .querySelector('.eval-overview-legend__families')!
      .getBoundingClientRect()
    const chips = [
      ...document.querySelectorAll('.eval-overview-legend__family'),
    ].map(btn => {
      const rect = btn.getBoundingClientRect()
      const nameEl = btn.querySelector('.eval-overview-legend__name')!
      const countEl = btn.querySelector('.eval-overview-legend__count')!
      const countRect = countEl.getBoundingClientRect()
      return {
        left: Math.round(rect.left),
        right: Math.round(rect.right),
        top: Math.round(rect.top),
        countRight: Math.round(countRect.right),
        nameTextAlign: getComputedStyle(nameEl).textAlign,
        countTextAlign: getComputedStyle(countEl).textAlign,
      }
    })
    return {
      yCtrlLeft: yCtrl.left,
      yCtrlBottom: yCtrl.bottom,
      xCtrlBottom: xCtrl.bottom,
      mainTop: main.top,
      familiesTop: families.top,
      familiesBottom: families.bottom,
      familiesRight: families.right,
      chips,
    }
  })
  expect(legendTopLayout.familiesBottom).toBeLessThanOrEqual(
    legendTopLayout.mainTop + 1
  )
  expect(legendTopLayout.yCtrlBottom).toBeLessThanOrEqual(
    legendTopLayout.mainTop + 1
  )
  expect(legendTopLayout.xCtrlBottom).toBeLessThanOrEqual(
    legendTopLayout.mainTop + 1
  )
  expect(legendTopLayout.yCtrlLeft).toBeGreaterThanOrEqual(
    legendTopLayout.familiesRight - 1
  )
  // 4 alphabetical families flow horizontally on one header row, with words left and [count] right.
  expect(legendTopLayout.chips).toHaveLength(4)
  for (const chip of legendTopLayout.chips) {
    expect(chip.nameTextAlign).toBe('left')
    expect(chip.countTextAlign).toBe('right')
  }
  for (let i = 1; i < legendTopLayout.chips.length; i++) {
    expect(legendTopLayout.chips[i]!.left).toBeGreaterThan(
      legendTopLayout.chips[i - 1]!.right - 1
    )
    expect(
      Math.abs(legendTopLayout.chips[i]!.top - legendTopLayout.chips[0]!.top)
    ).toBeLessThanOrEqual(2)
  }

  // Reasoning filter lives inside the Evals drawer Filters popover, syncs list and scatter, and disables non-matching families in Overview legend.
  const drawerFiltersBtn = page.getByRole('button', { name: 'Filters' })
  await drawerFiltersBtn.click()
  const reasoningMenu = page.getByRole('group', { name: 'Reasoning options' })
  await expect(
    reasoningMenu.getByRole('button', { name: 'Reasoning low [2]' })
  ).toBeVisible()
  await reasoningMenu
    .getByRole('button', { name: 'Reasoning high [3]' })
    .click()
  await page.getByRole('button', { name: 'Apply' }).click()

  await expect(page.getByRole('button', { name: 'Filters [1]' })).toBeVisible()
  await expect(page.locator('[data-run-id]')).toHaveCount(3)
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(3)
  const deepseekHighChip = overview.getByRole('button', {
    name: /^DeepSeek \[1\]$/,
  })
  const geminiDisabled = overview.getByRole('button', {
    name: /^Gemini \[0\]$/,
  })
  const claudeHighChip = overview.getByRole('button', {
    name: /^Claude \[1\]$/,
  })
  await expect(deepseekHighChip).toBeEnabled()
  await expect(claudeHighChip).toBeEnabled()
  await expect(geminiDisabled).toBeDisabled()
  await expect(geminiDisabled).toHaveCSS('opacity', '0.28')
  await expect(overview.getByRole('button', { name: 'Reset' })).toHaveCount(0)

  const gptChip = overview.getByRole('button', { name: /^GPT \[1\]/ })
  await expect(claudeHighChip).toHaveAttribute('aria-pressed', 'true')
  await expect(gptChip).toHaveAttribute('aria-pressed', 'true')

  await claudeHighChip.click()
  await expect(claudeHighChip).toHaveAttribute('aria-pressed', 'true')
  await expect(gptChip).toHaveAttribute('aria-pressed', 'false')
  await expect(gptChip).toHaveCSS('opacity', '0.48')
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(1)

  await claudeHighChip.click()
  await expect(claudeHighChip).toHaveAttribute('aria-pressed', 'true')
  await expect(gptChip).toHaveAttribute('aria-pressed', 'true')
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(3)
  await page.getByRole('button', { name: 'Filters [1]' }).click()
  await page.getByRole('button', { name: 'Clear filters' }).click()
  await expect(page.getByRole('button', { name: 'Filters' })).toBeVisible()
  await expect(page.locator('[data-run-id]')).toHaveCount(5)
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(5)
  await expect(overview.getByRole('button', { name: 'Reset' })).toHaveCount(0)

  // Plain clicking Claude isolates Claude (5 -> 2 runs), and clicking it again restores all 5.
  const claudeChip = overview.getByRole('button', { name: /^Claude \[2\]/ })
  await claudeChip.click()
  await expect(claudeChip).toHaveAttribute('aria-pressed', 'true')
  await expect(gptChip).toHaveAttribute('aria-pressed', 'false')
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(2)
  await claudeChip.click()
  await expect(claudeChip).toHaveAttribute('aria-pressed', 'true')
  await expect(gptChip).toHaveAttribute('aria-pressed', 'true')
  await expect(overview.locator('.eval-pareto-dot__hit')).toHaveCount(5)

  // Editing colour for the legend-matched Claude run from the drawer card updates that
  // run dot, its card icon, and the Claude legend icon while leaving the sibling run untouched.
  const nestedButtons = await overview
    .locator('.eval-overview-legend button button')
    .count()
  expect(nestedButtons).toBe(0)
  const initialClaudeColor = dotColors.legendClaude
  const targetClaude =
    dotColors.legendClaude === dotColors.claude1
      ? {
          id: '0195e000-0000-7000-8000-000000000001',
          name: 'claude-low-concise',
          otherID: '0195e000-0000-7000-8000-000000000002',
          otherColor: dotColors.claude2,
        }
      : {
          id: '0195e000-0000-7000-8000-000000000002',
          name: 'claude-high-step',
          otherID: '0195e000-0000-7000-8000-000000000001',
          otherColor: dotColors.claude1,
        }
  const claudeCard = page.locator(`[data-run-id="${targetClaude.id}"]`)
  await claudeCard
    .getByRole('button', { name: new RegExp(`^${targetClaude.name} `) })
    .click()
  await page
    .getByRole('button', { name: `Colour for ${targetClaude.name}` })
    .click()
  const hexInput = page.getByRole('textbox', { name: 'Colour value' })
  await expect(hexInput).toBeVisible()
  await hexInput.fill('#4b7535')
  await hexInput.dispatchEvent('input')
  await expect(async () => {
    const updated = await page.evaluate(
      ({ targetID, otherID }) => {
        const claudeItem = [
          ...document.querySelectorAll('.eval-overview-legend__family'),
        ]
          .find(node => node.textContent?.includes('Claude'))
          ?.closest('.eval-overview-legend__family-item')
        const legendDot = claudeItem?.querySelector(
          '.eval-overview-legend__glyph, .eval-overview-legend__dot'
        )
        const targetDot = document.querySelector(
          `.eval-pareto-dot__hit[data-scatter-run-id="${targetID}"]`
        )?.previousElementSibling
        const otherDot = document.querySelector(
          `.eval-pareto-dot__hit[data-scatter-run-id="${otherID}"]`
        )?.previousElementSibling
        const cardIcon = document
          .querySelector(`[data-run-id="${targetID}"]`)
          ?.querySelector('svg, .eval-dot')
        return {
          legendColor:
            legendDot instanceof SVGElement
              ? getComputedStyle(legendDot).color
              : legendDot
                ? getComputedStyle(legendDot).backgroundColor
                : '',
          targetFill:
            targetDot instanceof SVGElement
              ? getComputedStyle(targetDot).fill
              : '',
          otherFill:
            otherDot instanceof SVGElement
              ? getComputedStyle(otherDot).fill
              : '',
          cardIconColor:
            cardIcon instanceof SVGElement
              ? getComputedStyle(cardIcon).color
              : cardIcon
                ? getComputedStyle(cardIcon).backgroundColor
                : '',
        }
      },
      { targetID: targetClaude.id, otherID: targetClaude.otherID }
    )
    expect(updated.legendColor).toBe('rgb(75, 117, 53)')
    expect(updated.targetFill).toBe('rgb(75, 117, 53)')
    expect(updated.cardIconColor).toBe('rgb(75, 117, 53)')
    expect(updated.otherFill).toBe(targetClaude.otherColor)
  }).toPass()
  await page
    .getByRole('button', {
      name: `Reset colour for ${targetClaude.name} to automatic`,
    })
    .click()
  await page.keyboard.press('Escape')
  await expect(async () => {
    const restoredLegendColor = await overview.evaluate(() => {
      const claudeItem = [
        ...document.querySelectorAll('.eval-overview-legend__family'),
      ]
        .find(node => node.textContent?.includes('Claude'))
        ?.closest('.eval-overview-legend__family-item')
      const legendDot = claudeItem?.querySelector(
        '.eval-overview-legend__glyph, .eval-overview-legend__dot'
      )
      return legendDot instanceof SVGElement
        ? getComputedStyle(legendDot).color
        : legendDot
          ? getComputedStyle(legendDot).backgroundColor
          : ''
    })
    expect(restoredLegendColor).toBe(initialClaudeColor)
  }).toPass()

  const axeResult = await new AxeBuilder({ page }).include('#app').analyze()
  expect(axeResult.violations).toEqual([])
})
