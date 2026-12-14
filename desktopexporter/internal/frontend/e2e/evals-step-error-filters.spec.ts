import AxeBuilder from '@axe-core/playwright'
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
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 1,
              modelCount: 1,
              distinctCaseCount: 2,
              totalResultCount: 3,
              partialRepeatRunCount: 1,
              ungradedResultCount: 0,
              errorResultCount: 2,
              storedCostRunCount: 0,
              computedCostRunCount: 0,
              storedDurationRunCount: 1,
              computedDurationRunCount: 0,
              meanPassAt1: 0.5,
              meanPassPowK: 0,
              meanPassAtK: 0.5,
              medianRunCost: null,
              costCurrency: 'USD',
              medianRunDuration: 198_000_000_000n,
            },
            cases: [],
          },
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
  await expect(grid.locator('tfoot')).toHaveCount(0)
  await expect(
    page
      .getByRole('region', { name: 'Evaluation results' })
      .getByLabel(/test cases/i)
  ).toHaveCount(0)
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

test('renders Evals Markdown output with Show more clamping, monospace tool CLI tables, JSON folding, and two-section detail layout', async ({
  page,
}) => {
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

  const baseRunID = '0195c000-0000-7000-8000-000000000001'
  const candRunID = '0195c000-0000-7000-8000-000000000002'
  const baseCaseID = '0195c000-0000-7000-8000-000000000101'
  const candCaseID = '0195c000-0000-7000-8000-000000000201'

  const baseMdOutput = [
    '# Checkout 500 Diagnosis',
    '',
    'The root cause was **connection pool exhaustion** in `checkout-api`.',
    '',
    '- Active connections hit max `32` limit across worker pods',
    '- Upstream payment gateway calls waited over `5000ms`',
    '- Restarting idle workers cleared transient locks briefly',
    '',
    '| Service | Status | Replicas |',
    '| --- | --- | --- |',
    '| checkout-api | degraded | 3/3 |',
    '| worker-pool | saturated | 2/2 |',
  ].join('\n')

  const candMdOutput = [
    '# Checkout 500 Diagnosis',
    '',
    'The root cause was **connection pool exhaustion** and `DNS timeout` in `checkout-api`.',
    '',
    '- Active connections hit max `32` limit across worker pods',
    '- CoreDNS retries amplified tail latency beyond `5000ms`',
    '- Scaling replicas resolved queue saturation cleanly',
  ].join('\n')

  const nestedJsonInput =
    '{"incident":{"service":"checkout-api","window":{"minutes":15}},"thresholds":{"p99Ms":2500}}'
  const modelStepMd = [
    '## Model Reasoning Summary',
    '',
    'Inspected pod table from `kubectl_get_pods`:',
    '',
    '- Pod `checkout-7d9b` is **running cleanly**',
    '- Pod `checkout-8a1c` hit `CrashLoopBackOff` with 4 restarts',
  ].join('\n')
  const toolCliTableBase = [
    'NAMESPACE     NAME                                  READY   STATUS             RESTARTS   AGE',
    'prod          checkout-api-7d9b5f8c9b-xk42p         1/1     Running            0          14d',
    'prod          checkout-worker-8a1c3d2e4f-m9p1q      0/1     CrashLoopBackOff   4          12m',
    'prod          payment-gateway-5f4e3d2c1b-z8n7w      1/1     Running            1          6d',
  ].join('\n')
  const toolCliTableCand = [
    'NAMESPACE     NAME                                  READY   STATUS             RESTARTS   AGE',
    'prod          checkout-api-7d9b5f8c9b-xk42p         1/1     Running            0          14d',
    'prod          checkout-worker-8a1c3d2e4f-m9p1q      1/1     Running            5          15m',
  ].join('\n')

  const makeSummary = (
    id: string,
    name: string,
    model: string,
    passed: boolean
  ) => ({
    id,
    evaluation: 'orca-bench-rca',
    name,
    source: 'harbor',
    model,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_220_000_000_000n,
    duration: 120_000_000_000n,
    caseCount: 1,
    resultCount: 1,
    repeatCount: 1,
    minRepeats: 1,
    maxRepeats: 1,
    repeatScope: 'uniform' as const,
    passedCount: passed ? 1 : 0,
    failedCount: passed ? 0 : 1,
    hasPassRule: true,
    hasError: !passed,
    passAt1: passed ? 1 : 0,
    passPowK: passed ? 1 : 0,
    passAtK: passed ? 1 : 0,
    primaryMetricName: 'reward',
    primaryMetricMean: passed ? 1 : 0,
    toolCallCount: 1,
    hasToolError: false,
  })

  const summaries = [
    makeSummary(baseRunID, 'gpt-5-run', 'gpt-5', true),
    makeSummary(candRunID, 'claude-sonnet-run', 'claude-sonnet', false),
  ]

  const buildRunView = (runID: string) => {
    const isBase = runID === baseRunID
    const caseID = isBase ? baseCaseID : candCaseID
    const resID = isBase ? 'res-base' : 'res-cand'
    return {
      run: summaries[isBase ? 0 : 1]!,
      comparableRunIDs: [isBase ? candRunID : baseRunID],
      graders: ['reward'],
      cases: [
        {
          id: caseID,
          sourceCaseID: 'case-cli-md',
          compareKey: 'case-cli-md',
          ordinal: 0,
          name: 'checkout-500-diagnosis',
          matched: true,
          hasInput: true,
          inputPreview: 'checkout-api incident',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: resID,
          caseID,
          ordinal: 0,
          status: isBase ? 'passed' : 'failed',
          hasError: false,
          stepCount: 2,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: `${resID}-g1`,
          resultID: resID,
          caseID,
          name: 'reward',
          score: isBase ? 1 : 0,
          passed: isBase,
        },
      ],
      steps: [
        {
          id: `${resID}-s0`,
          resultID: resID,
          caseID,
          ordinal: 0,
          kind: 'model',
          name: summaries[isBase ? 0 : 1]!.model,
          status: 'ok',
          hasError: false,
          toolCallCount: 0,
        },
        {
          id: `${resID}-s1`,
          resultID: resID,
          caseID,
          ordinal: 1,
          kind: 'tool',
          name: 'kubectl_get_pods',
          status: 'ok',
          hasError: false,
          toolCallCount: 1,
        },
      ],
    }
  }

  const buildStepsForRun = (runID: string) => {
    const isBase = runID === baseRunID
    const caseID = isBase ? baseCaseID : candCaseID
    const resID = isBase ? 'res-base' : 'res-cand'
    return [
      {
        runID,
        id: `${resID}-s0`,
        resultID: resID,
        caseID,
        ordinal: 0,
        kind: 'model',
        name: summaries[isBase ? 0 : 1]!.model,
        status: 'ok',
        hasError: false,
        input: { kind: 'string' as const, value: 'Check failing pods in prod' },
        output: { kind: 'string' as const, value: modelStepMd },
        toolCallCount: 0,
      },
      {
        runID,
        id: `${resID}-s1`,
        resultID: resID,
        caseID,
        ordinal: 1,
        kind: 'tool',
        name: 'kubectl_get_pods',
        status: 'ok',
        hasError: false,
        input: { kind: 'string' as const, value: 'kubectl get pods -n prod' },
        output: {
          kind: 'string' as const,
          value: isBase ? toolCliTableBase : toolCliTableCand,
        },
        toolCallCount: 1,
      },
    ]
  }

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
      const id = String(req.params?.runID ?? baseRunID)
      return route.fulfill({ json: { result: buildRunView(id) } })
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
      const requestedIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? baseRunID)]
      const primaryRunID = requestedIDs[0] ?? baseRunID
      const isCompare = requestedIDs.length > 1
      const resultsPayload = requestedIDs.map(runID => {
        const isBase = runID === baseRunID
        const caseID = isBase ? baseCaseID : candCaseID
        return {
          runID,
          id: isBase ? 'res-base' : 'res-cand',
          caseID,
          ordinal: 0,
          status: isBase ? 'passed' : 'failed',
          hasError: false,
          output: {
            kind: 'string' as const,
            value: isBase ? baseMdOutput : candMdOutput,
          },
          toolCallCount: 1,
          hasToolError: false,
        }
      })
      const gradesPayload = requestedIDs.map(runID => {
        const isBase = runID === baseRunID
        return {
          runID,
          id: `${isBase ? 'res-base' : 'res-cand'}-g1`,
          resultID: isBase ? 'res-base' : 'res-cand',
          caseID: isBase ? baseCaseID : candCaseID,
          name: 'reward',
          score: isBase ? 1 : 0,
          passed: isBase,
        }
      })
      const stepsPayload = requestedIDs.flatMap(runID =>
        buildStepsForRun(runID)
      )
      return route.fulfill({
        json: {
          result: {
            case: {
              id: primaryRunID === baseRunID ? baseCaseID : candCaseID,
              sourceCaseID: 'case-cli-md',
              compareKey: 'case-cli-md',
              ordinal: 0,
              name: 'checkout-500-diagnosis',
              input: { kind: 'string' as const, value: nestedJsonInput },
              target: {
                kind: 'string' as const,
                value:
                  '**Expected**: identify checkout connection pool saturation',
              },
              metadata: {
                kind: 'map' as const,
                value: [
                  {
                    key: 'service',
                    value: { kind: 'string' as const, value: 'checkout-api' },
                  },
                ],
              },
            },
            runs: requestedIDs.map(runID => {
              const s = summaries[runID === baseRunID ? 0 : 1]!
              const cID = runID === baseRunID ? baseCaseID : candCaseID
              return {
                runID,
                evaluation: s.evaluation,
                name: s.name,
                source: s.source,
                model: s.model,
                agent: s.agent,
                observedTimestamp: s.observedTimestamp,
                caseFound: true,
                caseID: cID,
                caseOrdinal: 0,
                caseName: 'checkout-500-diagnosis',
                hasError: false,
                toolCallCount: 1,
                hasToolError: false,
              }
            }),
            results: resultsPayload,
            grades: gradesPayload,
            steps: isCompare ? stepsPayload : buildStepsForRun(primaryRunID),
          },
        },
      })
    }
    if (req.method === 'getEvalDatasetOverview') {
      return route.fulfill({
        json: {
          result: {
            summary: {
              runCount: 2,
              modelCount: 2,
              distinctCaseCount: 1,
              totalResultCount: 2,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 0,
              storedCostRunCount: 0,
              computedCostRunCount: 0,
              storedDurationRunCount: 2,
              computedDurationRunCount: 0,
              meanPassAt1: 0.5,
              meanPassPowK: 0.5,
              meanPassAtK: 0.5,
              medianRunCost: null,
              costCurrency: 'USD',
              medianRunDuration: 120_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    if (req.method === 'getEvalStep') {
      const requestedRunID = String(req.params?.runID ?? baseRunID)
      const requestedStepID = String(req.params?.stepID ?? '')
      const allSteps = [
        ...buildStepsForRun(baseRunID),
        ...buildStepsForRun(candRunID),
      ]
      const matched =
        allSteps.find(
          s => s.runID === requestedRunID && s.id === requestedStepID
        ) ??
        allSteps.find(s => s.id === requestedStepID) ??
        allSteps[0]!
      return route.fulfill({
        json: { jsonrpc: '2.0', id: req.id, result: matched },
      })
    }
    return route.fulfill({ json: { jsonrpc: '2.0', id: req.id, result: [] } })
  })

  await page.setViewportSize({ width: 1440, height: 900 })
  await page.goto(`/evals/${baseRunID}?time=all`)

  const detailsRegion = page.getByRole('region', { name: 'Evaluation details' })
  await expect(detailsRegion).toBeVisible()

  // Verify 2-tab single-run layout (Result | Steps [2], zero stacked Result/Steps/Input/Metadata summaries).
  await expect(detailsRegion.locator('[data-detail-section]')).toHaveCount(0)
  await expect(detailsRegion.locator('summary')).toHaveCount(0)
  await expect(
    detailsRegion.getByRole('tab', { name: 'Result' })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(
    detailsRegion.getByRole('tab', { name: /^Steps \[2\]/ })
  ).toHaveAttribute('aria-selected', 'false')
  await expect(
    detailsRegion.locator('.eval-detail-tabbody--steps')
  ).toBeHidden()

  // Verify inline JSON input retains JsonEditor Collapse/Expand folding and inline metadata renders cleanly.
  const caseFields = detailsRegion.getByRole('table', {
    name: 'Test case fields',
  })
  const inputGroup = caseFields.getByRole('group', { name: 'input' })
  await expect(inputGroup.locator('.cm-editor')).toBeVisible()
  await inputGroup
    .getByRole('button', { name: 'Expand all input JSON' })
    .click()
  await expect(inputGroup.locator('.cm-editor')).toContainText('"p99Ms": 2500')
  await inputGroup
    .getByRole('button', { name: 'Collapse all input JSON' })
    .click()
  await expect(
    detailsRegion.getByRole('table', { name: 'Test case metadata' })
  ).toContainText('checkout-api')

  // Verify Markdown output renders HTML prose and clamps cleanly with Show more / Show less.
  const outputGroup = caseFields.getByRole('group', { name: 'output' })
  await expect(
    outputGroup.locator('.markdown-text [role="heading"]')
  ).toHaveText('Checkout 500 Diagnosis')
  const clampedValue = outputGroup.locator('.detail-pair__value--clamped-block')
  await expect(clampedValue).toBeVisible()
  const clampedDims = await clampedValue.evaluate(el => ({
    scrollHeight: el.scrollHeight,
    clientHeight: el.clientHeight,
    maxHeight: getComputedStyle(el).maxHeight,
  }))
  expect(clampedDims.scrollHeight).toBeGreaterThan(clampedDims.clientHeight)
  expect(clampedDims.maxHeight).not.toBe('none')

  const showMoreBtn = outputGroup.getByRole('button', { name: 'Show more' })
  await showMoreBtn.click()
  await expect(
    outputGroup.getByRole('button', { name: 'Show less' })
  ).toBeVisible()
  await expect(outputGroup.locator('.markdown-text table')).toContainText(
    'checkout-api'
  )
  await outputGroup.getByRole('button', { name: 'Show less' }).click()
  await expect(
    outputGroup.locator('.detail-pair__value--clamped-block')
  ).toBeVisible()

  // Switch to Steps tab: model output renders Markdown and tool output renders aligned monospace pre block while Result is hidden.
  await detailsRegion.getByRole('tab', { name: /^Steps \[2\]/ }).click()
  const stepsSection = detailsRegion.locator('.eval-detail-tabbody--steps')
  await expect(stepsSection).toBeVisible()
  await expect(
    detailsRegion.locator('.eval-detail-tabbody--result')
  ).toBeHidden()
  await expect(
    stepsSection.locator('.markdown-text [role="heading"]')
  ).toHaveText('Model Reasoning Summary')

  const singleStepSurface = stepsSection.getByRole('application', {
    name: /^Step .* scatter chart$/,
  })
  await singleStepSurface.focus()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Enter')
  const toolPre = stepsSection.locator('pre.attribute-value__pre')
  await expect(toolPre).toBeVisible()
  const preMetrics = await toolPre.evaluate(el => {
    const cs = getComputedStyle(el)
    return {
      whiteSpace: cs.whiteSpace,
      overflowX: cs.overflowX,
      fontFamily: cs.fontFamily,
      clientWidth: el.clientWidth,
      scrollWidth: el.scrollWidth,
      lines: (el.textContent ?? '').split('\n').length,
      scrollHeight: el.scrollHeight,
      lineHeight: Number.parseFloat(cs.lineHeight) || 21,
    }
  })
  expect(preMetrics.whiteSpace).toBe('pre')
  expect(preMetrics.overflowX).toBe('auto')
  expect(preMetrics.fontFamily.toLowerCase()).toMatch(
    /mono|ibm plex|ui-monospace/
  )
  // Aligned 4-line table should not wrap onto extra lines regardless of horizontal overflow.
  expect(preMetrics.scrollHeight).toBeLessThanOrEqual(
    preMetrics.lines * preMetrics.lineHeight + 8
  )

  // Enter Compare mode -> 2 sections (Results + Steps), non-diffed Markdown output, and aligned Compare tool pre blocks.
  const candCard = page.locator(`[data-run-id="${candRunID}"]`)
  await candCard.hover()
  await candCard
    .getByRole('checkbox', { name: 'Compare claude-sonnet-run' })
    .click()

  const compareRegion = page.getByRole('region', {
    name: 'Evaluation comparison details',
  })
  await expect(compareRegion).toBeVisible()
  await expect(compareRegion.locator('[data-detail-section]')).toHaveCount(0)
  await expect(compareRegion.locator('summary')).toHaveCount(0)
  await expect(
    compareRegion.getByRole('tab', { name: 'Results' })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(
    compareRegion.getByRole('tab', { name: /^Steps \[2\]/ })
  ).toHaveAttribute('aria-selected', 'false')
  await expect(
    compareRegion.locator('.eval-detail-tabbody--steps')
  ).toBeHidden()
  await expect(
    compareRegion
      .getByRole('table', { name: 'Test case input' })
      .locator('.cm-editor')
  ).toBeVisible()

  // Compare header carries Read | Unified diff | Split diff switcher defaulting to Read and PaintBucket backdrop toggle (no per-field switchers).
  await expect(
    compareRegion.getByRole('button', { name: 'Hide run colour backdrops' })
  ).toBeVisible()
  await expect(
    compareRegion.getByRole('radiogroup', { name: 'output diff view' })
  ).toHaveCount(0)
  await expect(compareRegion.getByRole('radiogroup')).toHaveCount(1)
  const headerSwitcher = compareRegion.getByRole('radiogroup', {
    name: 'Comparison diff view',
  })
  await expect(headerSwitcher).toBeVisible()
  await expect(
    headerSwitcher.getByRole('radio', { name: 'Read' })
  ).toHaveAttribute('aria-checked', 'true')
  const headerControlGeom = await compareRegion.evaluate(region => {
    const radios = [...region.querySelectorAll('.diff-mode-switcher__option')]
    const tabs = [...region.querySelectorAll('.btn.header-tab')]
    return {
      radioMetrics: radios.map(el => {
        const rect = el.getBoundingClientRect()
        return {
          width: Math.round(rect.width),
          height: Math.round(rect.height),
          radius: Number.parseFloat(getComputedStyle(el).borderTopLeftRadius),
        }
      }),
      tabRadii: tabs.map(el =>
        Number.parseFloat(getComputedStyle(el).borderTopLeftRadius)
      ),
    }
  })
  expect(headerControlGeom.radioMetrics).toHaveLength(3)
  for (const metric of headerControlGeom.radioMetrics) {
    expect(metric.width).toBe(32)
    expect(metric.height).toBe(32)
    expect(metric.radius).toBeGreaterThan(100)
  }
  expect(headerControlGeom.tabRadii).toEqual([8, 8])
  await expect(
    compareRegion.locator(
      '.stacked-output-card .markdown-text [role="heading"]'
    )
  ).toHaveCount(2)

  // Selecting Split diff at default 28rem width (< 560px) stays in Unified fallback without crushing columns.
  await headerSwitcher.getByRole('radio', { name: 'Split diff' }).click()
  const outputDiffEl = compareRegion
    .getByRole('group', { name: 'output comparison' })
    .locator('.eval-diff')
  await expect(outputDiffEl).toHaveAttribute(
    'data-requested-diff-mode',
    'split'
  )
  await expect(outputDiffEl).toHaveAttribute('data-diff-mode', 'unified')

  // Collapse the left sidebar and widen the Detail panel >= 560px so Split renders two columns cleanly.
  await page.getByRole('button', { name: 'Collapse sidebar' }).click()
  const panelDivider = page.getByRole('separator', {
    name: 'Resize the panels',
  })
  const divBox = (await panelDivider.boundingBox())!
  await page.mouse.move(
    divBox.x + divBox.width / 2,
    divBox.y + divBox.height / 2
  )
  await page.mouse.down()
  await page.mouse.move(divBox.x - 260, divBox.y + divBox.height / 2, {
    steps: 6,
  })
  await page.mouse.up()

  await expect(outputDiffEl).toHaveAttribute('data-diff-mode', 'split')
  const splitRegion = compareRegion.getByRole('region', { name: 'Split diff' })
  await expect(splitRegion).toBeVisible()
  const splitCols = await splitRegion.evaluate(el => {
    const heads = [...el.querySelectorAll('.eval-diff__col-head')].map(node =>
      node.getBoundingClientRect()
    )
    return {
      width: el.getBoundingClientRect().width,
      leftCol: heads[0] ?? null,
      rightCol: heads[1] ?? null,
    }
  })
  expect(splitCols.width).toBeGreaterThanOrEqual(560)
  expect(splitCols.leftCol).not.toBeNull()
  expect(splitCols.rightCol).not.toBeNull()
  expect(splitCols.leftCol!.right).toBeLessThanOrEqual(
    splitCols.rightCol!.left + 1
  )

  const axeDiffResult = await new AxeBuilder({ page }).include('#app').analyze()
  expect(axeDiffResult.violations).toEqual([])

  // Wide Read mode places Base and Target side-by-side in 2 columns when >= 560px.
  await headerSwitcher.getByRole('radio', { name: 'Read' }).click()
  const wideReadRects = await compareRegion
    .locator('.stacked-outputs .stacked-output-card')
    .evaluateAll(els => els.map(el => el.getBoundingClientRect()))
  expect(wideReadRects).toHaveLength(2)
  expect(wideReadRects[0]!.right).toBeLessThanOrEqual(
    wideReadRects[1]!.left + 1
  )
  expect(Math.abs(wideReadRects[0]!.top - wideReadRects[1]!.top)).toBeLessThan(
    4
  )

  // Switch to Compare Steps tab and advance to tool step: Read stays side-by-side when wide with pre.attribute-value__pre,
  // and shrinking sidebar back stacks Base and Target vertically (< 560px).
  await compareRegion.getByRole('tab', { name: /^Steps \[2\]/ }).click()
  const compareSteps = compareRegion.locator('.eval-detail-tabbody--steps')
  await expect(compareSteps).toBeVisible()
  await expect(
    compareRegion.locator('.eval-detail-tabbody--result')
  ).toBeHidden()
  const compareStepSurface = compareSteps.getByRole('application', {
    name: /^Step .* scatter chart$/,
  })
  await compareStepSurface.focus()
  await page.keyboard.press('ArrowRight')
  await page.keyboard.press('Enter')
  await expect(
    compareSteps.getByRole('radiogroup', { name: 'step output diff view' })
  ).toHaveCount(0)
  await expect(compareSteps.locator('pre.attribute-value__pre')).toHaveCount(2)
  const stepWideRects = await compareSteps
    .locator('.compare-step-tinted-card')
    .evaluateAll(els => els.map(el => el.getBoundingClientRect()))
  expect(stepWideRects).toHaveLength(2)
  expect(stepWideRects[0]!.right).toBeLessThanOrEqual(
    stepWideRects[1]!.left + 1
  )

  // Unified mode on tool step keeps CLI table lines white-space: pre + horizontal scroll without wrapping or noisy header bar.
  await headerSwitcher.getByRole('radio', { name: 'Unified diff' }).click()
  const toolDiff = compareSteps
    .getByRole('group', { name: 'output' })
    .locator('.eval-diff--mono')
  await expect(toolDiff).toBeVisible()
  await expect(toolDiff.locator('.eval-diff__unified-head')).toHaveCount(0)
  const toolMonoMetrics = await toolDiff.evaluate(el => {
    const body = el.querySelector('.eval-diff__unified-body')!
    const text = el.querySelector('.eval-diff__text')!
    const bs = getComputedStyle(body)
    const ts = getComputedStyle(text)
    return {
      bodyOverflowX: bs.overflowX,
      textWhiteSpace: ts.whiteSpace,
      scrollHeight: body.scrollHeight,
      lineCount: el.querySelectorAll('.eval-diff__u-row').length,
      lineHeight: parseFloat(ts.lineHeight) || 21,
    }
  })
  expect(toolMonoMetrics.bodyOverflowX).toBe('auto')
  expect(toolMonoMetrics.textWhiteSpace).toBe('pre')
  expect(toolMonoMetrics.scrollHeight).toBeLessThanOrEqual(
    toolMonoMetrics.lineCount * (toolMonoMetrics.lineHeight + 4) + 12
  )

  // Re-open sidebar (< 560px) and switch back to Read -> Base and Target stack vertically cleanly.
  await page.getByRole('button', { name: 'Open sidebar' }).click()
  await headerSwitcher.getByRole('radio', { name: 'Read' }).click()
  await expect(compareSteps.locator('pre.attribute-value__pre')).toHaveCount(2)
  await expect
    .poll(() =>
      compareSteps.locator('.compare-step-tinted-card').evaluateAll(els => {
        if (els.length !== 2) return false
        const r0 = els[0]!.getBoundingClientRect()
        const r1 = els[1]!.getBoundingClientRect()
        return r1.top >= r0.bottom - 1
      })
    )
    .toBe(true)

  const baseStepCard = compareSteps.locator('.compare-step-tinted-card').first()
  await baseStepCard.hover()
  const compareGeom = await baseStepCard.evaluate(card => {
    const cardRect = card.getBoundingClientRect()
    const header = card
      .querySelector('.compare-step-tinted-card__header')!
      .getBoundingClientRect()
    const lead = card
      .querySelector('.compare-step-tinted-card__lead')!
      .getBoundingClientRect()
    const body = card
      .querySelector('.compare-step-tinted-card__body')!
      .getBoundingClientRect()
    const preEl = card.querySelector('pre.attribute-value__pre')!
    const pre = preEl.getBoundingClientRect()
    const aside = card
      .querySelector('.compare-step-tinted-card__aside')!
      .getBoundingClientRect()
    const baseTag = card
      .querySelector('.compare-step-tinted-card__lead > .text-secondary')!
      .getBoundingClientRect()
    const copyBtn = card
      .querySelector('.compare-step-tinted-card__copy')!
      .getBoundingClientRect()
    return {
      cardLeft: cardRect.left,
      cardRight: cardRect.right,
      headerBottom: header.bottom,
      leadRight: lead.right,
      bodyTop: body.top,
      bodyLeft: body.left,
      bodyRight: body.right,
      preScrollWidth: preEl.scrollWidth,
      preClientWidth: preEl.clientWidth,
      preRight: pre.right,
      bodyOverflowX: getComputedStyle(
        card.querySelector('.compare-step-tinted-card__body')!
      ).overflowX,
      asideLeft: aside.left,
      copyLeft: copyBtn.left,
      baseLeft: baseTag.left,
    }
  })
  expect(compareGeom.bodyOverflowX).toBe('clip')
  expect(compareGeom.bodyTop).toBeGreaterThanOrEqual(
    compareGeom.headerBottom - 1
  )
  expect(compareGeom.asideLeft).toBeGreaterThanOrEqual(
    compareGeom.leadRight - 1
  )
  expect(compareGeom.baseLeft).toBeLessThan(compareGeom.copyLeft)
  expect(compareGeom.bodyLeft - compareGeom.cardLeft).toBeLessThanOrEqual(12)
  expect(compareGeom.cardRight - compareGeom.bodyRight).toBeLessThanOrEqual(12)
  expect(compareGeom.preScrollWidth).toBeGreaterThan(compareGeom.preClientWidth)
  expect(compareGeom.preRight).toBeLessThanOrEqual(compareGeom.bodyRight + 1)

  // Clicking the Compare Case row auto-switches back to Results; clicking a Depth 2 Step row auto-switches to Steps.
  const compareTree = page.getByRole('treegrid', {
    name: 'Evaluation run comparison',
  })
  const compareCaseRow = compareTree
    .locator('tr[data-eval-compare-row-id^="case:"]')
    .first()
  await compareCaseRow.click()
  await expect(
    compareRegion.getByRole('tab', { name: 'Results' })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(compareSteps).toBeHidden()

  const compareRunRow = compareTree
    .locator(
      `tr[data-eval-compare-row-id^="run:"][data-eval-compare-row-id$=":${baseRunID}"]`
    )
    .first()
  await compareRunRow.getByRole('button', { name: /Expand/i }).click()
  const firstStepRow = compareTree
    .locator('tr[data-eval-compare-row-id$=":step:res-base-s0"]')
    .first()
  await firstStepRow.click()
  await expect(
    compareRegion.getByRole('tab', { name: /^Steps \[2\]/ })
  ).toHaveAttribute('aria-selected', 'true')
  await expect(compareSteps).toBeVisible()

  const axeResult = await new AxeBuilder({ page }).include('#app').analyze()
  expect(axeResult.violations).toEqual([])
})

test('pairs differing k=3 repeat extras metadata by repeat index under the Results header switcher', async ({
  page,
}) => {
  test.skip(process.env.EVALS !== '1', 'Requires EVALS=1 build')
  await page.emulateMedia({ colorScheme: 'dark' })
  await page.route('**/api/features', route =>
    route.fulfill({ json: { evals: { enabled: true } } })
  )

  const baseRunID = '0195d000-0000-7000-8000-000000000001'
  const candRunID = '0195d000-0000-7000-8000-000000000002'
  const baseCaseID = '0195d000-0000-7000-8000-000000000101'
  const candCaseID = '0195d000-0000-7000-8000-000000000201'

  const makeSummary = (
    id: string,
    name: string,
    model: string,
    passed: number
  ) => ({
    id,
    evaluation: 'repeat-extras-suite',
    name,
    source: 'harbor',
    model,
    agent: 'codex-cli',
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_220_000_000_000n,
    duration: 120_000_000_000n,
    caseCount: 1,
    resultCount: 3,
    repeatCount: 3,
    minRepeats: 3,
    maxRepeats: 3,
    repeatScope: 'uniform' as const,
    passedCount: passed,
    failedCount: 3 - passed,
    hasPassRule: true,
    hasError: passed < 3,
    passAt1: passed / 3,
    passPowK: passed === 3 ? 1 : 0,
    passAtK: passed > 0 ? 1 : 0,
    primaryMetricName: 'reward',
    primaryMetricMean: passed / 3,
    toolCallCount: 0,
    hasToolError: false,
  })

  const summaries = [
    makeSummary(baseRunID, 'gpt-repeat-run', 'gpt-5', 3),
    makeSummary(candRunID, 'claude-repeat-run', 'claude-sonnet', 2),
  ]

  const buildRepeatResults = (runID: string) => {
    const isBase = runID === baseRunID
    const caseID = isBase ? baseCaseID : candCaseID
    return [0, 1, 2].map(repeatIndex => ({
      runID,
      id: `${runID}-r${repeatIndex}`,
      caseID,
      repeatIndex,
      ordinal: repeatIndex,
      status: !isBase && repeatIndex === 2 ? 'failed' : 'passed',
      hasError: false,
      extras: {
        kind: 'map' as const,
        value: [
          {
            key: 'agent_execution',
            value: {
              kind: 'map' as const,
              value: [
                {
                  key: 'sandbox',
                  value: {
                    kind: 'string' as const,
                    value: isBase
                      ? `base-worker-${repeatIndex + 1}`
                      : `cand-worker-${repeatIndex + 1}`,
                  },
                },
                {
                  key: 'attempt',
                  value: {
                    kind: 'int64' as const,
                    value: BigInt(repeatIndex + 1),
                  },
                },
              ],
            },
          },
        ],
      },
      toolCallCount: 0,
      hasToolError: false,
    }))
  }

  const buildRunView = (runID: string) => {
    const isBase = runID === baseRunID
    const caseID = isBase ? baseCaseID : candCaseID
    const results = buildRepeatResults(runID)
    return {
      run: summaries[isBase ? 0 : 1]!,
      comparableRunIDs: [isBase ? candRunID : baseRunID],
      graders: ['reward'],
      cases: [
        {
          id: caseID,
          sourceCaseID: 'case-k3-extras',
          compareKey: 'case-k3-extras',
          ordinal: 0,
          name: 'repeat-extras-case',
          matched: true,
          hasInput: true,
          inputPreview: 'Inspect k=3 extras',
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
      ],
      results,
      grades: results.map((r, idx) => ({
        id: `${r.id}-g`,
        resultID: r.id,
        caseID,
        name: 'reward',
        score: !isBase && idx === 2 ? 0 : 1,
        passed: isBase || idx !== 2,
      })),
      steps: [],
    }
  }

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
      const id = String(req.params?.runID ?? baseRunID)
      return route.fulfill({ json: { result: buildRunView(id) } })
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
              runCount: 2,
              modelCount: 2,
              distinctCaseCount: 1,
              totalResultCount: 6,
              partialRepeatRunCount: 0,
              ungradedResultCount: 0,
              errorResultCount: 1,
              storedCostRunCount: 0,
              computedCostRunCount: 0,
              storedDurationRunCount: 2,
              computedDurationRunCount: 0,
              meanPassAt1: 0.833,
              meanPassPowK: 0.5,
              meanPassAtK: 1,
              medianRunCost: null,
              costCurrency: 'USD',
              medianRunDuration: 120_000_000_000n,
            },
            cases: [],
          },
        },
      })
    }
    if (req.method === 'getEvalCase') {
      const requestedIDs: string[] = Array.isArray(req.params?.runIDs)
        ? req.params.runIDs.map((v: unknown) => String(v))
        : [String(req.params?.runID ?? baseRunID)]
      const primaryRunID = requestedIDs[0] ?? baseRunID
      return route.fulfill({
        json: {
          result: {
            case: {
              id: primaryRunID === baseRunID ? baseCaseID : candCaseID,
              sourceCaseID: 'case-k3-extras',
              compareKey: 'case-k3-extras',
              ordinal: 0,
              name: 'repeat-extras-case',
              input: { kind: 'string' as const, value: 'Check repeat extras' },
            },
            runs: requestedIDs.map(runID => {
              const s = summaries[runID === baseRunID ? 0 : 1]!
              return {
                runID,
                evaluation: s.evaluation,
                name: s.name,
                source: s.source,
                model: s.model,
                agent: s.agent,
                observedTimestamp: s.observedTimestamp,
                caseFound: true,
                caseID: runID === baseRunID ? baseCaseID : candCaseID,
                caseOrdinal: 0,
                caseName: 'repeat-extras-case',
                hasError: false,
                toolCallCount: 0,
                hasToolError: false,
              }
            }),
            results: requestedIDs.flatMap(runID => buildRepeatResults(runID)),
            grades: requestedIDs.flatMap(runID => {
              const isBase = runID === baseRunID
              const cID = isBase ? baseCaseID : candCaseID
              return [0, 1, 2].map(idx => ({
                runID,
                id: `${runID}-r${idx}-g`,
                resultID: `${runID}-r${idx}`,
                caseID: cID,
                name: 'reward',
                score: !isBase && idx === 2 ? 0 : 1,
                passed: isBase || idx !== 2,
              }))
            }),
            steps: [],
          },
        },
      })
    }
    return route.fulfill({ json: { result: [] } })
  })

  await page.setViewportSize({ width: 1520, height: 920 })
  await page.goto(`/evals/${baseRunID}?time=all`)

  const candCard = page.locator(`[data-run-id="${candRunID}"]`)
  await candCard.hover()
  await candCard
    .getByRole('checkbox', { name: 'Compare claude-repeat-run' })
    .click()

  const compareRegion = page.getByRole('region', {
    name: 'Evaluation comparison details',
  })
  const extrasGroup = compareRegion.getByRole('group', {
    name: 'agent_execution',
  })
  await expect(extrasGroup).toBeVisible()
  await expect(extrasGroup.locator('.compare-step-tinted-card')).toHaveCount(6)
  await expect(extrasGroup.locator('.eval-diff')).toHaveCount(0)
  await expect(extrasGroup).not.toContainText('(base)')

  const headerSwitcher = compareRegion.getByRole('radiogroup', {
    name: 'Comparison diff view',
  })
  await expect(
    headerSwitcher.getByRole('radio', { name: 'Read' })
  ).toHaveAttribute('aria-checked', 'true')
  const headerControlGeom = await compareRegion.evaluate(region => {
    const radios = [...region.querySelectorAll('.diff-mode-switcher__option')]
    const tabs = [...region.querySelectorAll('.btn.header-tab')]
    return {
      radioMetrics: radios.map(el => {
        const rect = el.getBoundingClientRect()
        return {
          width: Math.round(rect.width),
          height: Math.round(rect.height),
          radius: Number.parseFloat(getComputedStyle(el).borderTopLeftRadius),
        }
      }),
      tabRadii: tabs.map(el =>
        Number.parseFloat(getComputedStyle(el).borderTopLeftRadius)
      ),
    }
  })
  expect(headerControlGeom.radioMetrics).toHaveLength(3)
  for (const metric of headerControlGeom.radioMetrics) {
    expect(metric.width).toBe(32)
    expect(metric.height).toBe(32)
    expect(metric.radius).toBeGreaterThan(100)
  }
  expect(headerControlGeom.tabRadii).toEqual([8, 8])

  // Switching Results header to Unified diff collapses 6 repeat JSON cards into 3 paired monospace diffs (#1, #2, #3) with no noisy header bar.
  await headerSwitcher.getByRole('radio', { name: 'Unified diff' }).click()
  await expect(extrasGroup.locator('.compare-step-tinted-card')).toHaveCount(0)
  await expect(extrasGroup.locator('.eval-diff__unified-head')).toHaveCount(0)
  await expect(extrasGroup.locator('.eval-diff--mono')).toHaveCount(3)
  await expect(extrasGroup).toContainText('#1')
  await expect(extrasGroup).toContainText('#2')
  await expect(extrasGroup).toContainText('#3')
  await expect(extrasGroup).toContainText('base-worker-2')
  await expect(extrasGroup).toContainText('cand-worker-2')

  const axeResult = await new AxeBuilder({ page }).include('#app').analyze()
  expect(axeResult.violations).toEqual([])
})
