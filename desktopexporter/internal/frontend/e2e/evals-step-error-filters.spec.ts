import { routeTelemetry } from './telemetry-fixtures'
import { expect, test } from './test-fixtures'

test('filters Evals single-run repeat trials by failing tool and focuses step details', async ({
  page,
}) => {
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

  const runID = '0195a000-0000-7000-8000-000000000001'
  const case1ID = '0195a000-0000-7000-8000-000000000101'
  const case2ID = '0195a000-0000-7000-8000-000000000102'
  const res1PassID = '0195a000-0000-7000-8000-000000000201'
  const res1FailID = '0195a000-0000-7000-8000-000000000202'
  const res2FailID = '0195a000-0000-7000-8000-000000000203'

  const runSummary = {
    id: runID,
    evaluation: 'orca-bench-rca',
    name: 'gpt-5 + desktop-viewer',
    source: 'harbor',
    model: 'gpt-5',
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_298_000_000_000n,
    duration: 198_000_000_000n,
    caseCount: 2,
    resultCount: 3,
    repeatCount: 2,
    minRepeats: 1,
    maxRepeats: 2,
    repeatScope: 'partial' as const,
    passedCount: 1,
    failedCount: 1,
    hasPassRule: true,
    hasError: true,
    passAt1: 0.5,
    passPowK: 0,
    passAtK: 0.5,
    primaryMetricName: 'reward',
    primaryMetricMean: 0.5,
    toolCallCount: 3,
    hasToolError: true,
  }

  const runView = {
    run: runSummary,
    comparableRunIDs: [],
    graders: ['reward'],
    cases: [
      {
        id: case1ID,
        sourceCaseID: 'case-repeats',
        ordinal: 0,
        name: 'repeat-timeout-case',
        matched: true,
        hasInput: true,
        inputPreview: 'Investigate PromQL timeout across repeats',
        hasError: true,
        toolCallCount: 2,
        hasToolError: true,
      },
      {
        id: case2ID,
        sourceCaseID: 'case-second',
        ordinal: 1,
        name: 'loki-only-failure',
        matched: true,
        hasInput: true,
        inputPreview: 'Check Loki 429 rate limit',
        hasError: true,
        toolCallCount: 1,
        hasToolError: true,
      },
    ],
    results: [
      {
        id: res1PassID,
        caseID: case1ID,
        repeatIndex: 0,
        ordinal: 0,
        status: 'passed',
        hasError: false,
        stepCount: 1,
        toolCallCount: 1,
        hasToolError: false,
      },
      {
        id: res1FailID,
        caseID: case1ID,
        repeatIndex: 1,
        ordinal: 1,
        status: 'failed',
        hasError: true,
        errorMessage: 'timeout after 5000ms',
        stepCount: 1,
        toolCallCount: 1,
        hasToolError: true,
      },
      {
        id: res2FailID,
        caseID: case2ID,
        repeatIndex: 0,
        ordinal: 0,
        status: 'failed',
        hasError: true,
        errorMessage: 'rate limit 429',
        stepCount: 1,
        toolCallCount: 1,
        hasToolError: true,
      },
    ],
    grades: [
      {
        id: 'grade-1p',
        resultID: res1PassID,
        caseID: case1ID,
        name: 'reward',
        score: 1,
        passed: true,
      },
      {
        id: 'grade-1f',
        resultID: res1FailID,
        caseID: case1ID,
        name: 'reward',
        score: 0,
        passed: false,
      },
      {
        id: 'grade-2f',
        resultID: res2FailID,
        caseID: case2ID,
        name: 'reward',
        score: 0,
        passed: false,
      },
    ],
    steps: [
      {
        id: 'st-pass',
        resultID: res1PassID,
        caseID: case1ID,
        ordinal: 0,
        kind: 'tool',
        name: 'grafana_query_prometheus',
        status: 'ok',
        hasError: false,
        toolCallCount: 1,
      },
      {
        id: 'st-fail',
        resultID: res1FailID,
        caseID: case1ID,
        ordinal: 0,
        kind: 'tool',
        name: 'grafana_query_prometheus',
        status: 'error',
        hasError: true,
        toolCallCount: 1,
      },
      {
        id: 'st-loki',
        resultID: res2FailID,
        caseID: case2ID,
        ordinal: 0,
        kind: 'tool',
        name: 'loki_query',
        status: 'error',
        hasError: true,
        toolCallCount: 1,
      },
    ],
  }

  const caseDetails = new Map([
    [
      case1ID,
      {
        case: {
          id: case1ID,
          sourceCaseID: 'case-repeats',
          ordinal: 0,
          name: 'repeat-timeout-case',
          input: {
            kind: 'string' as const,
            value: 'Investigate PromQL timeout across repeats',
          },
        },
        runs: [
          {
            runID,
            evaluation: runSummary.evaluation,
            name: runSummary.name,
            source: runSummary.source,
            model: runSummary.model,
            agent: runSummary.agent,
            observedTimestamp: runSummary.observedTimestamp,
            caseFound: true,
            caseID: case1ID,
            caseOrdinal: 0,
            caseName: 'repeat-timeout-case',
            hasError: true,
            toolCallCount: 2,
            hasToolError: true,
          },
        ],
        results: [
          {
            runID,
            id: res1PassID,
            caseID: case1ID,
            repeatIndex: 0,
            ordinal: 0,
            status: 'passed',
            hasError: false,
            toolCallCount: 1,
            hasToolError: false,
          },
          {
            runID,
            id: res1FailID,
            caseID: case1ID,
            repeatIndex: 1,
            ordinal: 1,
            status: 'failed',
            hasError: true,
            errorMessage: 'timeout after 5000ms',
            toolCallCount: 1,
            hasToolError: true,
          },
        ],
        grades: [
          {
            runID,
            id: 'grade-1p',
            resultID: res1PassID,
            caseID: case1ID,
            name: 'reward',
            passed: true,
            score: 1,
          },
          {
            runID,
            id: 'grade-1f',
            resultID: res1FailID,
            caseID: case1ID,
            name: 'reward',
            passed: false,
            score: 0,
          },
        ],
        steps: [
          {
            runID,
            id: 'st-pass',
            resultID: res1PassID,
            caseID: case1ID,
            ordinal: 0,
            kind: 'tool',
            name: 'grafana_query_prometheus',
            status: 'ok',
            hasError: false,
            toolCallCount: 1,
          },
          {
            runID,
            id: 'st-fail',
            resultID: res1FailID,
            caseID: case1ID,
            ordinal: 0,
            kind: 'tool',
            name: 'grafana_query_prometheus',
            status: 'error',
            errorMessage: 'timeout after 5000ms',
            hasError: true,
            errorPatternKey: 'pat-timeout',
            toolCallCount: 1,
          },
        ],
      },
    ],
    [
      case2ID,
      {
        case: {
          id: case2ID,
          sourceCaseID: 'case-second',
          ordinal: 1,
          name: 'loki-only-failure',
          input: {
            kind: 'string' as const,
            value: 'Check Loki 429 rate limit',
          },
        },
        runs: [
          {
            runID,
            evaluation: runSummary.evaluation,
            name: runSummary.name,
            source: runSummary.source,
            model: runSummary.model,
            agent: runSummary.agent,
            observedTimestamp: runSummary.observedTimestamp,
            caseFound: true,
            caseID: case2ID,
            caseOrdinal: 1,
            caseName: 'loki-only-failure',
            hasError: true,
            toolCallCount: 1,
            hasToolError: true,
          },
        ],
        results: [
          {
            runID,
            id: res2FailID,
            caseID: case2ID,
            repeatIndex: 0,
            ordinal: 0,
            status: 'failed',
            hasError: true,
            errorMessage: 'rate limit 429',
            toolCallCount: 1,
            hasToolError: true,
          },
        ],
        grades: [
          {
            runID,
            id: 'grade-2f',
            resultID: res2FailID,
            caseID: case2ID,
            name: 'reward',
            passed: false,
            score: 0,
          },
        ],
        steps: [
          {
            runID,
            id: 'st-loki',
            resultID: res2FailID,
            caseID: case2ID,
            ordinal: 0,
            kind: 'tool',
            name: 'loki_query',
            status: 'error',
            errorMessage: 'rate limit 429',
            hasError: true,
            errorPatternKey: 'pat-429',
            toolCallCount: 1,
          },
        ],
      },
    ],
  ])

  const stepDetails = new Map([
    [
      'st-fail',
      {
        id: 'st-fail',
        runID,
        caseID: case1ID,
        resultID: res1FailID,
        ordinal: 0,
        kind: 'tool',
        name: 'grafana_query_prometheus',
        status: 'error',
        errorMessage: 'timeout after 5000ms',
        hasError: true,
        input: {
          kind: 'string' as const,
          value: 'rate(http_requests_total[5m])',
        },
        output: { kind: 'string' as const, value: 'timeout after 5000ms' },
      },
    ],
    [
      'st-pass',
      {
        id: 'st-pass',
        runID,
        caseID: case1ID,
        resultID: res1PassID,
        ordinal: 0,
        kind: 'tool',
        name: 'grafana_query_prometheus',
        status: 'ok',
        hasError: false,
        input: { kind: 'string' as const, value: 'up' },
        output: { kind: 'string' as const, value: '1' },
      },
    ],
    [
      'st-loki',
      {
        id: 'st-loki',
        runID,
        caseID: case2ID,
        resultID: res2FailID,
        ordinal: 0,
        kind: 'tool',
        name: 'loki_query',
        status: 'error',
        errorMessage: 'rate limit 429',
        hasError: true,
        input: { kind: 'string' as const, value: '{service="api"}' },
        output: { kind: 'string' as const, value: 'rate limit 429' },
      },
    ],
  ])

  await routeTelemetry(page, route => {
    const req = route.request().postDataJSON()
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
      return route.fulfill({ json: { result: [runSummary] } })
    }
    if (req.method === 'getEvalRunView') {
      return route.fulfill({ json: { result: runView } })
    }
    if (req.method === 'getEvalCase') {
      const requestedCaseID = String(req.params?.caseID ?? case1ID)
      return route.fulfill({
        json: {
          result: caseDetails.get(requestedCaseID) ?? caseDetails.get(case1ID),
        },
      })
    }
    if (req.method === 'getEvalStep') {
      const requestedStepID = String(req.params?.stepID ?? 'st-fail')
      return route.fulfill({
        json: {
          result:
            stepDetails.get(requestedStepID) ?? stepDetails.get('st-fail'),
        },
      })
    }
    if (req.method === 'getEvalStepErrorFacets') {
      return route.fulfill({
        json: {
          result: {
            totalFailingSteps: 2,
            totalAffectedCases: 2,
            toolFacets: [
              {
                kind: 'tool',
                name: 'grafana_query_prometheus',
                rawName: 'grafana_query_prometheus',
                stepCount: 1,
                resultCount: 1,
                caseCount: 1,
                runCount: 1,
                tracedStepCount: 0,
              },
              {
                kind: 'tool',
                name: 'loki_query',
                rawName: 'loki_query',
                stepCount: 1,
                resultCount: 1,
                caseCount: 1,
                runCount: 1,
                tracedStepCount: 0,
              },
            ],
            errorPatterns: [
              {
                patternKey: 'pat-timeout',
                displayPattern: 'timeout after <dur>',
                normalizedPattern: 'timeout after <dur>',
                sampleMessage: 'timeout after 5000ms',
                stepCount: 1,
                resultCount: 1,
                caseCount: 1,
                runCount: 1,
                tracedStepCount: 0,
              },
              {
                patternKey: 'pat-429',
                displayPattern: 'rate limit 429',
                normalizedPattern: 'rate limit 429',
                sampleMessage: 'rate limit 429',
                stepCount: 1,
                resultCount: 1,
                caseCount: 1,
                runCount: 1,
                tracedStepCount: 0,
              },
            ],
            matches: [
              {
                runID,
                caseID: case1ID,
                compareKey: 'case-repeats',
                resultID: res1FailID,
                stepKind: 'tool',
                stepName: 'grafana_query_prometheus',
                patternKey: 'pat-timeout',
                hitCount: 1,
                firstStepID: 'st-fail',
                firstStepOrder: 0,
              },
              {
                runID,
                caseID: case2ID,
                compareKey: 'case-second',
                resultID: res2FailID,
                stepKind: 'tool',
                stepName: 'loki_query',
                patternKey: 'pat-429',
                hitCount: 1,
                firstStepID: 'st-loki',
                firstStepOrder: 0,
              },
            ],
          },
        },
      })
    }
    return route.fulfill({ json: { jsonrpc: '2.0', id: req.id, result: [] } })
  })

  await page.goto(`/evals/${runID}`)
  const grid = page.getByRole('treegrid', {
    name: 'gpt-5 + desktop-viewer test cases',
  })
  await expect(grid).toBeVisible()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${case1ID}"]`)
  ).toBeVisible()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${case2ID}"]`)
  ).toBeVisible()

  await page.getByRole('button', { name: 'Case filter', exact: true }).click()
  const popover = page.getByRole('group', { name: 'Case filter options' })
  const promTool = popover.getByRole('button', {
    name: /grafana_query_prometheus \[1\]/,
  })
  const timeoutPattern = popover.getByRole('button', {
    name: /timeout after <dur> \[1\]/,
  })
  await expect(promTool).toBeVisible()
  await expect(timeoutPattern).toBeVisible()

  await expect(popover.getByRole('button', { name: 'Apply' })).toHaveCount(0)
  await promTool.click()

  await expect(
    page.getByRole('button', { name: 'Case filter [1]', exact: true })
  ).toBeVisible()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${case2ID}"]`)
  ).toHaveCount(0)
  await expect(
    grid.getByRole('row', { name: 'Totals for shown test cases' })
  ).toContainText('[1]')
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${case1ID}:rep:${res1FailID}"]`)
  ).toHaveAttribute('aria-selected', 'true')
  await expect(page.getByText('rate(http_requests_total[5m])')).toBeVisible()

  // Clear resets live filter immediately and closes the popover.
  await popover.getByRole('button', { name: 'Clear case filters' }).click()
  await expect(popover).toBeHidden()
  await expect(
    page.getByRole('button', { name: 'Case filter', exact: true })
  ).toBeVisible()
  await expect(
    grid.locator(`tr[data-eval-row-id="case:${case2ID}"]`)
  ).toBeVisible()
})
