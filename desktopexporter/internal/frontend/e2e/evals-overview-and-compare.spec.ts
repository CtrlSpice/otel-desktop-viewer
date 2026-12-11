import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

test('renders collapsible Pareto overview with log X-axis, 2D brush-to-compare, Compare Pass^k/Pass@1 columns, and non-clipped 239 hubs', async ({
  page,
}) => {
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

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

  // Single-Run omits Pass^k and Pass@1 columns.
  await expect(
    singleGrid.getByRole('columnheader', { name: /Pass\^k/ })
  ).toHaveCount(0)
  await expect(
    singleGrid.getByRole('columnheader', { name: /Pass@1/ })
  ).toHaveCount(0)

  // Verify 239-child root pill expands beyond 22px and never clips inside its cell.
  const firstGutterRow = singleGrid
    .locator(`tr[data-eval-row-id="case:${runAID}-c1"]`)
    .first()
  await firstGutterRow.getByRole('button', { name: /Expand/ }).click()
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

  // Run card shows compact percentage + fraction badge and middle header shows repeat count.
  await expect(page.locator(`[data-run-id="${runAID}"]`)).toContainText(
    '[100% · 2/2]'
  )
  await expect(page.locator(`[data-run-id="${runAID}"]`)).toContainText(
    'cheap-run'
  )
  const middleHeader = page.getByRole('region', { name: 'Evaluation results' })
  await expect(middleHeader).toContainText('2 repeats')

  // Selecting the 239-step row renders the pane-fitted EvalStepChart line graph with clip path,
  // flush-left interactive Y axis control, inline non-overlapping X label, and crisp 1px guide lines.
  await singleGrid.getByText('root-239-steps-case').first().click()
  const stepChart = page.locator('.eval-step-chart')
  await expect(stepChart).toBeVisible()
  await expect(stepChart.locator('.histogram-chart-scroll')).toHaveCount(0)
  await expect(
    stepChart.locator('.lc-clip-path-g .eval-step-lines .eval-step-line')
  ).toHaveCount(1)
  const stepLabel = stepChart.locator('.eval-step-chart__x-control')
  await expect(stepLabel).toHaveText('Step')

  const stepAlignment = await stepChart.evaluate(root => {
    const yCtrl = root
      .querySelector('.eval-step-chart__y-control')!
      .getBoundingClientRect()
    const yLabelText =
      root.querySelector(
        '.eval-step-chart__y-control .chart-axis-control__trigger'
      ) ?? root.querySelector('.eval-step-chart__y-control')!
    const yCtrlPaddingLeft =
      Number.parseFloat(getComputedStyle(yLabelText).paddingLeft) || 0
    const yCtrlTextLeft = yCtrl.left + yCtrlPaddingLeft
    const xCtrl = root
      .querySelector('.eval-step-chart__x-control')!
      .getBoundingClientRect()
    const xTickRects = [
      ...root.querySelectorAll('.lc-axis-tick-label'),
    ].flatMap(el =>
      /^\d+$/.test(el.textContent?.trim() ?? '')
        ? [el.getBoundingClientRect()]
        : []
    )
    const rightmostXTick = xTickRects.sort((a, b) => b.right - a.right)[0]!
    const gridLines = [
      ...root.querySelectorAll('.eval-step-plot .lc-grid-y-rule'),
    ]
    const axesRect = root.querySelector('.metric-axes')!.getBoundingClientRect()
    return {
      axesLeft: axesRect.left,
      axesTop: axesRect.top,
      axesRight: axesRect.right,
      axesBottom: axesRect.bottom,
      yCtrlTextLeft,
      yCtrlBottom: yCtrl.bottom,
      rightmostTickRight: rightmostXTick.right,
      xCtrlLeft: xCtrl.left,
      xCtrlCenterY: (xCtrl.top + xCtrl.bottom) / 2,
      gridStrokeWidths: gridLines.map(el => getComputedStyle(el).strokeWidth),
      lowestGridY: Math.max(
        ...gridLines.map(el => el.getBoundingClientRect().bottom)
      ),
    }
  })
  expect(
    Math.abs(stepAlignment.yCtrlTextLeft - stepAlignment.axesLeft)
  ).toBeLessThanOrEqual(3)
  expect(stepAlignment.yCtrlBottom).toBeLessThanOrEqual(
    stepAlignment.axesTop - 5
  )
  expect(
    Math.abs(stepAlignment.xCtrlCenterY - stepAlignment.axesBottom)
  ).toBeLessThanOrEqual(3)
  expect(
    stepAlignment.xCtrlLeft - stepAlignment.axesRight
  ).toBeGreaterThanOrEqual(5)
  expect(stepAlignment.xCtrlLeft).toBeGreaterThan(
    stepAlignment.rightmostTickRight + 2
  )
  expect(stepAlignment.gridStrokeWidths.length).toBeGreaterThan(0)
  for (const sw of stepAlignment.gridStrokeWidths) {
    expect(sw).toBe('1px')
  }
  expect(stepAlignment.lowestGridY).toBeLessThan(stepAlignment.axesBottom - 4)

  await stepChart.getByRole('button', { name: 'Tokens filter' }).click()
  await stepChart.getByRole('button', { name: 'Cost (USD)' }).click()
  await expect(
    stepChart.getByRole('button', { name: 'Cost (USD) filter' })
  ).toBeVisible()

  // Re-verify Y-spine & X-baseline anchor alignment holds after switching to wider Cost (USD) tick labels.
  const costAlignment = await stepChart.evaluate(root => {
    const yCtrl = root
      .querySelector('.eval-step-chart__y-control')!
      .getBoundingClientRect()
    const yTrigger = root.querySelector(
      '.eval-step-chart__y-control .chart-axis-control__trigger'
    )!
    const yCtrlPaddingLeft =
      Number.parseFloat(getComputedStyle(yTrigger).paddingLeft) || 0
    const xCtrl = root
      .querySelector('.eval-step-chart__x-control')!
      .getBoundingClientRect()
    const axesRect = root.querySelector('.metric-axes')!.getBoundingClientRect()
    return {
      axesLeft: axesRect.left,
      axesTop: axesRect.top,
      axesRight: axesRect.right,
      axesBottom: axesRect.bottom,
      yCtrlTextLeft: yCtrl.left + yCtrlPaddingLeft,
      yCtrlBottom: yCtrl.bottom,
      xCtrlLeft: xCtrl.left,
      xCtrlCenterY: (xCtrl.top + xCtrl.bottom) / 2,
    }
  })
  expect(
    Math.abs(costAlignment.yCtrlTextLeft - costAlignment.axesLeft)
  ).toBeLessThanOrEqual(3)
  expect(costAlignment.yCtrlBottom).toBeLessThanOrEqual(
    costAlignment.axesTop - 5
  )
  expect(
    Math.abs(costAlignment.xCtrlCenterY - costAlignment.axesBottom)
  ).toBeLessThanOrEqual(3)
  expect(
    costAlignment.xCtrlLeft - costAlignment.axesRight
  ).toBeGreaterThanOrEqual(5)

  // Step pager sits sticky at the bottom of the Steps bubble below the selected step fields.
  const stepsSection = page.locator('[data-detail-section="steps"]')
  const stickyPager = stepsSection.locator('.eval-steps-bubble__pager')
  await expect(stickyPager).toBeVisible()
  await expect(stickyPager).toHaveCSS('position', 'sticky')
  const pagerFollowsFields = await stepsSection.evaluate(section => {
    const fields = section.querySelector(
      'table[aria-label="Selected step fields"]'
    )
    const pager = section.querySelector('.eval-steps-bubble__pager')
    if (!fields || !pager) return false
    return Boolean(
      fields.compareDocumentPosition(pager) & Node.DOCUMENT_POSITION_FOLLOWING
    )
  })
  expect(pagerFollowsFields).toBe(true)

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
  await expect(navOverviewBtn).toHaveAttribute('aria-pressed', 'false')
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

  // Toggle seamless full-width header Overview shelf above Drawer, Main and Details.
  await navOverviewBtn.click()
  await expect(navOverviewBtn).toHaveAttribute('aria-pressed', 'true')
  const overviewSection = page.getByRole('region', {
    name: 'Dataset overview',
  })
  await expect(overviewSection).toBeVisible()
  await expect(overviewSection.locator('text=/runs? staged/i')).toHaveCount(0)
  await expect(
    overviewSection.locator('dl[aria-label="Dataset summary"]')
  ).toBeVisible()
  await expect(overviewSection).toContainText('Average Pass^k')
  await expect(overviewSection).toContainText('50.0%')
  await expect(overviewSection).toContainText('Average Pass@1')
  await expect(overviewSection).toContainText('66.7%')
  await expect(overviewSection).toContainText('Median run cost')
  await expect(overviewSection).toContainText('$1.20')
  await expect(overviewSection).toContainText('Runs · 2 cases')
  await expect(overviewSection).toContainText('3')
  await expect(overviewSection).not.toContainText('Models')
  const overviewSideGeom = await overviewSection.evaluate(section => {
    const chartRect = section
      .querySelector('.overview-section__chart')!
      .getBoundingClientRect()
    const summaryEl = section.querySelector('.overview-section__summary')!
    const summaryRect = summaryEl.getBoundingClientRect()
    const dl = summaryEl.querySelector('.eval-overview-summary')!
    const firstRow = dl.querySelector('.eval-overview-summary__row')!
    const firstDt = firstRow.querySelector('dt')!.getBoundingClientRect()
    const firstDd = firstRow.querySelector('dd')!.getBoundingClientRect()
    return {
      summaryRight: summaryRect.right,
      chartLeft: chartRect.left,
      cols: getComputedStyle(dl).gridTemplateColumns.trim().split(/\s+/).length,
      labelAboveValue: firstDt.bottom <= firstDd.top + 1,
    }
  })
  expect(overviewSideGeom.chartLeft).toBeGreaterThanOrEqual(
    overviewSideGeom.summaryRight
  )
  expect(overviewSideGeom.cols).toBe(2)
  expect(overviewSideGeom.labelAboveValue).toBe(true)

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
    const yTrigger = root.querySelector(
      '.eval-pareto-chart__y-control .chart-axis-control__trigger'
    )!
    const yCtrlPaddingLeft =
      Number.parseFloat(getComputedStyle(yTrigger).paddingLeft) || 0
    const xCtrlRect = root
      .querySelector('.eval-pareto-chart__x-control')!
      .getBoundingClientRect()
    const ticks: Array<{ text: string; left: number; right: number }> = []
    for (const el of root.querySelectorAll('.lc-axis-tick-label')) {
      const text = el.textContent?.trim() ?? ''
      if (text.startsWith('$')) {
        const rect = el.getBoundingClientRect()
        ticks.push({ text, left: rect.left, right: rect.right })
      }
    }
    ticks.sort((a, b) => a.left - b.left)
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
      yCtrlTextLeft: yCtrl.left + yCtrlPaddingLeft,
      yCtrlBottom: yCtrl.bottom,
      ticks,
      xCtrlLeft: xCtrlRect.left,
      xCtrlCenterY: (xCtrlRect.top + xCtrlRect.bottom) / 2,
    }
  })
  expect(paretoGridGeom.gridCount).toBe(2)
  expect(paretoGridGeom.axesHeight).toBeGreaterThanOrEqual(90)
  expect(paretoGridGeom.axesHeight).toBeLessThanOrEqual(102)
  expect(
    Math.abs(paretoGridGeom.yCtrlTextLeft - paretoGridGeom.axesLeft)
  ).toBeLessThanOrEqual(3)
  expect(paretoGridGeom.yCtrlBottom).toBeLessThanOrEqual(
    paretoGridGeom.axesTop - 5
  )
  expect(
    Math.abs(paretoGridGeom.xCtrlCenterY - paretoGridGeom.axesBottom)
  ).toBeLessThanOrEqual(3)
  expect(
    paretoGridGeom.xCtrlLeft - paretoGridGeom.axesRight
  ).toBeGreaterThanOrEqual(5)
  for (const sw of paretoGridGeom.gridStrokeWidths) {
    expect(sw).toBe('1px')
  }
  expect(paretoGridGeom.lowestGridY).toBeLessThan(paretoGridGeom.axesBottom - 4)

  // Wide cost spread defaults to Log scale ("Cost (USD) · log"), has non-overlapping ticks,
  // and keeps rightmost X tick well left of the inline X-axis pill control.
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
  ).toBeLessThan(paretoGridGeom.xCtrlLeft - 2)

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

  // Pass^k and Pass@1 appear in Compare without truncated header text.
  const passAt1Heading = compareGrid
    .getByRole('columnheader', { name: /Pass@1/ })
    .locator('.table-column-heading, span')
    .first()
  await expect(passAt1Heading).toBeVisible()
  const overflow = await passAt1Heading.evaluate(
    el => el.scrollWidth - el.clientWidth
  )
  expect(overflow).toBeLessThanOrEqual(1)

  // Compare header omits Base dropdown and exposes a quiet 2 runs exit pill.
  const compareHeader = page.getByRole('region', {
    name: 'Evaluation comparison',
  })
  await expect(
    compareHeader.getByRole('button', { name: /^Base:/ })
  ).toHaveCount(0)
  const compareExitPill = compareHeader.getByRole('button', {
    name: 'Exit compare mode',
  })
  await expect(compareExitPill).toHaveText(/2 runs/)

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

  const midRunCard = page.locator(`[data-run-id="${runBID}"]`)
  const setMidBaseBtn = midRunCard.getByRole('button', { name: 'Set as base' })
  await midRunCard.hover()
  await expect(setMidBaseBtn).toHaveCSS('opacity', '1')
  await setMidBaseBtn.click()
  await expect(
    midRunCard.getByRole('checkbox', { name: /mid-run \(base run\)/ })
  ).toBeChecked()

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

  // Move pointer off midRunCard onto heavyRunCard: resting unselected compatible card shows dot (not checkbox) with zero inline Compare text.
  await heavyRunCard.hover()
  await expect(
    midRunCard.getByRole('button', { name: 'Compare mid-run' })
  ).toHaveCount(0)
  const midHoverDot = midRunCard.locator('.eval-run-card__hover-dot')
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

  // Clicking the header 2 runs pill exits Compare cleanly back to single-run view on heavy-run.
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
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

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

  const views = new Map(summaries.map(s => [s.id, buildView(s)]))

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

  // Single-Run table fits viewport without horizontal overflow, Steps column has 136px room,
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
  expect(singleLayoutBefore.stepsWidth).toBe(136)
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

  // Open Overview on trimmed linear Cost (USD): drag directly from the top rim of the 100% dot (run1)
  // down-right across the 75% dot (run2) and enter Compare mode seamlessly.
  await page.getByRole('button', { name: 'Overview' }).click()
  const overview = page.getByRole('region', { name: 'Dataset overview' })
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
