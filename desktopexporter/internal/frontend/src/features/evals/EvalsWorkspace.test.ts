// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import EvalsWorkspace from './EvalsWorkspace.svelte'
import EvalRunCard from './EvalRunCard.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import type { SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalCase,
  EvalCaseDetail,
  EvalRunDetail,
  EvalRunSummary,
  EvalStep,
  EvalStepDetail,
} from '@/types/eval-types'

const {
  listEvalRuns,
  getEvalRun,
  getEvalCase,
  getEvalStep,
  deleteEvalRun,
  getEvalAttributeDefinitions,
  getTraceSummary,
  getSpanTimings,
} = vi.hoisted(() => ({
  listEvalRuns: vi.fn(),
  getEvalRun: vi.fn(),
  getEvalCase: vi.fn(),
  getEvalStep: vi.fn(),
  deleteEvalRun: vi.fn(),
  getEvalAttributeDefinitions: vi.fn(),
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
}))

vi.mock('@/services/telemetry-service', async importOriginal => {
  const actual =
    await importOriginal<typeof import('@/services/telemetry-service')>()
  return {
    ...actual,
    telemetryAPI: {
      ...actual.telemetryAPI,
      listEvalRuns,
      getEvalRun,
      getEvalCase,
      getEvalStep,
      deleteEvalRun,
      getEvalAttributeDefinitions,
      getTraceSummary,
      getSpanTimings,
    },
  }
})

const workspaceTraceSummary: TraceSummary = {
  traceID: 'cccccccccccccccccccccccccccccccc',
  hasRootSpan: true,
  rootSpan: { name: 'root.eval', serviceName: 'agent' },
  startTime: 1_700_000_000_000_000_000n,
  durationNs: 100_000_000n,
  spanCount: 2,
  errorCount: 0,
}

const workspaceSpanTiming: SpanTiming = {
  traceID: 'cccccccccccccccccccccccccccccccc',
  spanID: '1111111111111111',
  name: 'tool.call',
  serviceName: 'agent',
  startTime: 1_700_000_000_000_000_000n,
  endTime: 1_700_000_000_020_000_000n,
  statusCodeValue: 1,
}

function buildCaseDetailFromRuns(
  fixtureRuns: readonly EvalRunDetail[],
  runIDs: readonly string[],
  caseID: string
): EvalCaseDetail {
  const casesByRunID = new Map<string, EvalCase>()
  const runsInfo: EvalCaseDetail['runs'][number][] = []
  let sampleCase: EvalCase | null = null
  for (const runID of runIDs) {
    const run = fixtureRuns.find(r => r.id === runID)
    if (!run) continue
    sampleCase =
      run.cases.find(
        c => c.id === caseID || c.sourceCaseID === caseID || c.name === caseID
      ) ?? null
    if (sampleCase) break
  }
  const targetID = sampleCase?.id ?? caseID
  const targetSourceCaseID = sampleCase?.sourceCaseID?.trim() || null
  for (const runID of runIDs) {
    const run = fixtureRuns.find(r => r.id === runID)
    if (!run) continue
    const tc =
      run.cases.find(
        c =>
          c.id === targetID ||
          (targetSourceCaseID !== null &&
            c.sourceCaseID?.trim() === targetSourceCaseID)
      ) ?? null
    if (tc) {
      casesByRunID.set(runID, tc)
      sampleCase ??= tc
    }
    runsInfo.push({
      runID: run.id,
      dataset: run.dataset,
      name: run.name,
      source: run.source,
      sourceEvalID: run.sourceEvalID,
      sourcePath: run.sourcePath ?? null,
      model: run.model,
      agent: run.agent,
      promptVariant: run.promptVariant,
      observedTimestamp: run.observedTimestamp,
      startTime: run.startTime,
      endTime: run.endTime,
      duration: run.duration,
      costCurrency: run.costCurrency,
      traceID: run.traceID,
      spanID: run.spanID,
      config: run.config,
      metadata: run.metadata,
      caseFound: tc !== null,
      caseID: tc?.id ?? null,
      caseOrdinal: tc?.ordinal ?? null,
      caseName: tc?.name ?? null,
      hasError: tc?.hasError ?? false,
      toolCallCount: tc?.toolCallCount ?? 0,
      hasToolError: tc?.hasToolError ?? false,
    })
  }
  return {
    caseID,
    sourceCaseID: sampleCase?.sourceCaseID ?? null,
    ordinal: sampleCase?.ordinal ?? null,
    name: sampleCase?.name ?? null,
    input: sampleCase?.input ?? null,
    target: sampleCase?.target ?? null,
    metadata: sampleCase?.metadata ?? null,
    runs: runsInfo,
    casesByRunID,
  }
}

function buildStepDetailFromRuns(
  fixtureRuns: readonly EvalRunDetail[],
  runID: string | undefined,
  stepID: string
): EvalStepDetail {
  const targetRuns = runID
    ? fixtureRuns.filter(r => r.id === runID)
    : fixtureRuns
  for (const run of targetRuns) {
    for (const tc of run.cases) {
      for (const res of tc.results) {
        const step = res.steps.find(s => s.id === stepID)
        if (step) {
          return { runID: run.id, caseID: tc.id, resultID: res.id, step }
        }
      }
    }
  }
  throw new Error(`Missing step fixture ${stepID}`)
}

function stripRunToView(detail: EvalRunDetail): EvalRunDetail {
  return {
    ...detail,
    config: null,
    metadata: null,
    cases: detail.cases.map(tc => ({
      ...tc,
      hasInput: tc.input !== null,
      inputPreview:
        tc.input?.kind === 'string'
          ? tc.input.value
          : (tc.inputPreview ?? null),
      input: null,
      target: null,
      results: tc.results.map(res => ({
        ...res,
        output: null,
        extras: null,
        grades: res.grades.map(g => ({
          ...g,
          explanation: null,
          traceID: null,
          spanID: null,
          observedTimestamp: null,
          extras: null,
        })),
        stepCount: res.steps.length,
        steps: [],
      })),
    })),
  }
}

function makeSummaryRuns(): EvalRunSummary[] {
  return [
    {
      id: 'run-gpt5',
      dataset: 'orca-bench-rca',
      name: 'gpt-5 + desktop-viewer',
      source: 'harbor',
      sourceEvalID: null,
      model: 'gpt-5',
      agent: 'codex-cli',
      promptVariant: null,
      observedTimestamp: 1_700_000_200_000_000_000n,
      startTime: 1_700_000_100_000_000_000n,
      endTime: 1_700_000_298_000_000_000n,
      duration: 198_000_000_000n,
      inputTokens: 80_000n,
      outputTokens: 27_900n,
      totalTokens: 107_900n,
      cost: 0.58,
      costCurrency: 'USD',
      summaryGrades: [],
      caseCount: 4,
      resultCount: 6,
      repeatCount: null,
      passedCount: 2,
      failedCount: 1,
      hasPassRule: true,
      hasError: true,
      toolCallCount: 47,
      hasToolError: true,
      primaryMetric: { name: 'reward', meanScore: 0.71 },
    },
    {
      id: 'run-parquet',
      dataset: 'cybench-summary',
      name: 'o3-mini leaderboard',
      source: 'parquet',
      sourceEvalID: null,
      model: 'o3-mini',
      agent: null,
      promptVariant: 'o3-mini',
      observedTimestamp: 1_700_000_000_000_000_000n,
      startTime: null,
      endTime: null,
      duration: null,
      inputTokens: null,
      outputTokens: null,
      totalTokens: null,
      cost: null,
      costCurrency: null,
      summaryGrades: [],
      caseCount: 50,
      resultCount: 50,
      repeatCount: null,
      passedCount: 0,
      failedCount: 0,
      hasPassRule: false,
      hasError: false,
      toolCallCount: 0,
      hasToolError: false,
      primaryMetric: { name: 'acc', meanScore: 0.74 },
    },
  ]
}

function makeGpt5Detail(): EvalRunDetail {
  const [summary] = makeSummaryRuns()
  return {
    ...summary,
    traceID: null,
    spanID: null,
    config: null,
    metadata: null,
    graders: ['reward', 'evidence'],
    comparableRunIDs: [],
    cases: [
      {
        id: 'case-checkout',
        sourceCaseID: 'checkout-500',
        ordinal: 0,
        name: 'checkout-500-spike',
        input: { kind: 'string', value: 'Investigate checkout 500s' },
        target: { kind: 'string', value: 'checkout-api pool exhaustion' },
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'service',
              value: { kind: 'string', value: 'checkout-api' },
            },
          ],
        },
        hasError: false,
        toolCallCount: 2,
        hasToolError: false,
        results: [
          {
            id: 'res-checkout',
            caseID: 'case-checkout',
            sourceResultID: null,
            repeatIndex: null,
            ordinal: 0,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: {
              kind: 'string',
              value:
                '{"root_cause":"pool_exhaustion","service":"checkout-api"}',
            },
            observedTimestamp: 1_700_000_110_000_000_000n,
            startTime: 1_700_000_100_000_000_000n,
            endTime: 1_700_000_148_000_000_000n,
            duration: 48_000_000_000n,
            inputTokens: 16_000n,
            outputTokens: 5_400n,
            totalTokens: 21_400n,
            cost: 0.12,
            costCurrency: 'USD',
            traceID: null,
            spanID: null,
            extras: null,
            toolCallCount: 2,
            hasToolError: false,
            grades: [
              {
                id: 'g-c-1',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: true,
                score: 1,
                explanation: 'Matched checkout-api pool exhaustion.',
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
              {
                id: 'g-c-2',
                sourceGradeID: null,
                name: 'evidence',
                rawName: null,
                grader: null,
                passed: null,
                score: 0.5,
                explanation: 'Cited partial trace evidence.',
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [
              {
                id: 'st-1',
                sourceStepID: null,
                ordinal: 0,
                kind: 'model',
                name: 'gpt-5',
                status: 'ok',
                errorMessage: null,
                hasError: false,
                input: { kind: 'string', value: 'Find root cause for 500s' },
                output: { kind: 'string', value: 'Checking search_traces' },
                observedTimestamp: null,
                startTime: null,
                endTime: null,
                duration: 14_000_000_000n,
                inputTokens: 5_000n,
                outputTokens: 1_800n,
                totalTokens: 6_800n,
                cost: 0.04,
                costCurrency: 'USD',
                traceID: null,
                spanID: null,
                extras: null,
              },
              {
                id: 'st-2',
                sourceStepID: null,
                ordinal: 1,
                kind: 'tool',
                name: 'search_traces',
                status: 'ok',
                errorMessage: null,
                hasError: false,
                input: {
                  kind: 'map',
                  value: [
                    {
                      key: 'service',
                      value: { kind: 'string', value: 'checkout-api' },
                    },
                  ],
                },
                output: { kind: 'string', value: '3 error spans found' },
                observedTimestamp: null,
                startTime: null,
                endTime: null,
                duration: null,
                inputTokens: null,
                outputTokens: null,
                totalTokens: null,
                cost: null,
                costCurrency: null,
                traceID: null,
                spanID: null,
                extras: null,
              },
              {
                id: 'st-3',
                sourceStepID: null,
                ordinal: 2,
                kind: 'tool',
                name: 'get_span_logs',
                status: 'error',
                errorMessage: 'log store timed out',
                hasError: true,
                input: { kind: 'string', value: 'span_id=abc123' },
                output: null,
                observedTimestamp: null,
                startTime: null,
                endTime: null,
                duration: null,
                inputTokens: null,
                outputTokens: null,
                totalTokens: null,
                cost: null,
                costCurrency: null,
                traceID: null,
                spanID: null,
                extras: null,
              },
            ],
          },
        ],
      },
      {
        id: 'case-retry',
        sourceCaseID: 'flaky-retry',
        ordinal: 1,
        name: 'payment-retry-storm',
        input: null,
        target: null,
        metadata: null,
        hasError: false,
        toolCallCount: 26,
        hasToolError: false,
        results: [
          {
            id: 'rep-1',
            caseID: 'case-retry',
            sourceResultID: null,
            repeatIndex: 0,
            ordinal: 0,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: null,
            observedTimestamp: null,
            startTime: null,
            endTime: null,
            duration: 52_000_000_000n,
            inputTokens: null,
            outputTokens: null,
            totalTokens: 19_800n,
            cost: 0.11,
            costCurrency: 'USD',
            traceID: null,
            spanID: null,
            extras: null,
            toolCallCount: 8,
            hasToolError: false,
            grades: [
              {
                id: 'g-r1',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: true,
                score: 1,
                explanation: null,
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [],
          },
          {
            id: 'rep-2',
            caseID: 'case-retry',
            sourceResultID: null,
            repeatIndex: 1,
            ordinal: 1,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: null,
            observedTimestamp: null,
            startTime: null,
            endTime: null,
            duration: 61_000_000_000n,
            inputTokens: null,
            outputTokens: null,
            totalTokens: 24_000n,
            cost: 0.13,
            costCurrency: 'USD',
            traceID: null,
            spanID: null,
            extras: null,
            toolCallCount: 11,
            hasToolError: false,
            grades: [
              {
                id: 'g-r2',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: null,
                score: 0.5,
                explanation: null,
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [],
          },
          {
            id: 'rep-3',
            caseID: 'case-retry',
            sourceResultID: null,
            repeatIndex: 2,
            ordinal: 2,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: null,
            observedTimestamp: null,
            startTime: null,
            endTime: null,
            duration: 44_000_000_000n,
            inputTokens: null,
            outputTokens: null,
            totalTokens: 17_200n,
            cost: 0.09,
            costCurrency: 'USD',
            traceID: null,
            spanID: null,
            extras: null,
            toolCallCount: 7,
            hasToolError: false,
            grades: [
              {
                id: 'g-r3',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: true,
                score: 1,
                explanation: null,
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [],
          },
        ],
      },
      {
        id: 'case-dns',
        sourceCaseID: 'dns-timeout',
        ordinal: 2,
        name: 'coredns-upstream-drop',
        input: null,
        target: null,
        metadata: null,
        hasError: true,
        toolCallCount: 11,
        hasToolError: true,
        results: [
          {
            id: 'res-dns',
            caseID: 'case-dns',
            sourceResultID: null,
            repeatIndex: null,
            ordinal: 0,
            status: 'error',
            errorMessage: 'tool timeout',
            hasError: true,
            output: null,
            observedTimestamp: null,
            startTime: null,
            endTime: null,
            duration: 59_000_000_000n,
            inputTokens: null,
            outputTokens: null,
            totalTokens: 11_000n,
            cost: 0.05,
            costCurrency: 'USD',
            traceID: null,
            spanID: null,
            extras: null,
            toolCallCount: 11,
            hasToolError: true,
            grades: [
              {
                id: 'g-d1',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: false,
                score: 0,
                explanation: null,
                traceID: null,
                spanID: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [],
          },
        ],
      },
    ],
  }
}

beforeEach(() => {
  listEvalRuns.mockReset()
  getEvalRun.mockReset()
  getEvalCase.mockReset()
  getEvalStep.mockReset()
  deleteEvalRun.mockReset()
  getEvalAttributeDefinitions.mockReset()
  getEvalAttributeDefinitions.mockResolvedValue([])
  getTraceSummary.mockReset().mockResolvedValue(workspaceTraceSummary)
  getSpanTimings.mockReset().mockResolvedValue([workspaceSpanTiming])
  localStorage.clear()
})

describe('EvalRunCard', () => {
  it('renders 3-row Start + Duration card and Imported fallback with zero checkboxes in Browse mode', async () => {
    setTestUrl('/evals')
    const [scored, unscored] = makeSummaryRuns()

    const first = renderWithContexts(EvalRunCard, {
      run: scored,
      selected: true,
    })

    expect(screen.getByText('gpt-5 + desktop-viewer')).toBeVisible()
    expect(screen.getByText('[2/4 pass]')).toBeVisible()
    expect(screen.getByText('orca-bench-rca · gpt-5 · codex-cli')).toBeVisible()
    expect(screen.getByText('harbor')).toBeVisible()
    expect(screen.getByText('Start:')).toBeVisible()
    expect(screen.getByText('Duration:')).toBeVisible()
    expect(screen.queryByRole('checkbox')).toBeNull()
    first.unmount()

    const second = renderWithContexts(EvalRunCard, {
      run: unscored,
      selected: false,
    })
    expect(screen.getByText('o3-mini leaderboard')).toBeVisible()
    expect(screen.getByText('[0.74 acc | 50 cases]')).toBeVisible()
    expect(
      screen.getByText('cybench-summary · o3-mini · o3-mini')
    ).toBeVisible()
    expect(screen.getByText('parquet')).toBeVisible()
    expect(screen.getByText('Recorded:')).toBeVisible()
    expect(screen.queryByText('Duration:')).toBeNull()
    expect(screen.queryByRole('checkbox')).toBeNull()
    second.unmount()

    const withMatches = renderWithContexts(EvalRunCard, {
      run: scored,
      selected: false,
      matchingCaseCount: 1,
    })
    expect(screen.getByText('[1 matching case]')).toBeVisible()
    await withMatches.rerender({
      component: EvalRunCard,
      componentProps: { run: scored, selected: false, matchingCaseCount: 3 },
    })
    expect(screen.getByText('[3 matching cases]')).toBeVisible()
    withMatches.unmount()
  })
})

describe('EvalsWorkspace and EvalRunTree', () => {
  it('renders unified outline tree, grader cells without Partial, tool step contribution 1, and sticky totals', async () => {
    setTestUrl('/evals')
    const summaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    const lightDetail = stripRunToView(detail)
    listEvalRuns.mockResolvedValue(summaries)
    getEvalRun.mockImplementation(async (id: string) =>
      id === 'run-gpt5'
        ? lightDetail
        : {
            ...summaries[1],
            graders: ['acc'],
            comparableRunIDs: [],
            cases: [],
          }
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    expect(screen.getByText('search evals...')).toBeInTheDocument()
    const header = screen.getByRole('region', { name: 'Evaluation results' })
    expect(within(header).getByText('gpt-5 + desktop-viewer')).toBeVisible()
    expect(within(header).queryByText('[2/4 pass]')).toBeNull()
    expect(
      within(header).getByText('orca-bench-rca · gpt-5 · codex-cli')
    ).toBeVisible()
    expect(
      within(header).getByRole('group', { name: 'Failure navigation' })
    ).toHaveTextContent('[1/1 fail]')

    const grid = screen.getByRole('treegrid')
    const defaultHeaders = within(grid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(defaultHeaders).toEqual(['Test case', 'reward', 'Steps'])

    const colsBtn = within(header).getByRole('button', { name: 'Columns' })
    await fireEvent.click(colsBtn)
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    for (const label of [
      'run fields: Duration',
      'run fields: Tool calls',
      'run fields: Tokens',
      'run fields: Cost',
    ]) {
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: label })
      )
    }
    await fireEvent.click(colsBtn)

    const columnHeaders = within(grid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(columnHeaders).toEqual([
      'Test case',
      'reward',
      'Steps',
      'Duration',
      'Tool calls',
      'Tokens',
      'Cost · USD',
    ])
    expect(columnHeaders).not.toContain('Model')

    // Default sort puts Fail first (coredns-upstream-drop -> payment-retry-storm -> checkout-500-spike).
    const caseRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    )
    expect(caseRow).not.toBeNull()
    expect(caseRow?.textContent).toContain('1.00 (Pass)')

    // Repeated test case shows ×3 and #1, #2, #3 child rows.
    const retryRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-retry"]'
    )
    expect(retryRow?.textContent).toContain('×3')
    expect(retryRow?.textContent).toContain('0.83 [2/3 pass]')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toHaveAttribute('aria-level', '2')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toHaveAttribute('aria-posinset', '1')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toHaveAttribute('aria-setsize', '3')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-2"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-3"]')
    ).not.toBeNull()

    // Expanding checkout-500-spike fetches its steps lazily via getEvalCase.
    // Tool step rows contribute 1 in Tool calls, while model step leaves Tool calls blank.
    const expandCheckoutBtn = within(caseRow as HTMLElement).getByRole(
      'button',
      { name: 'Expand checkout-500-spike, 3 steps' }
    )
    await fireEvent.click(expandCheckoutBtn)
    await waitFor(() => {
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
        )
      ).not.toBeNull()
    })
    const modelStepRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
    )
    const toolStepRow1 = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-2"]'
    )
    const toolStepRow2 = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
    )
    expect(modelStepRow).not.toBeNull()
    expect(toolStepRow1).not.toBeNull()
    expect(toolStepRow2).not.toBeNull()

    // Columns: 0=Test case, 1=reward, 2=Steps, 3=Duration, 4=Tool calls, 5=Tokens, 6=Cost · USD
    const modelStepCells = modelStepRow!.querySelectorAll('td')
    const toolStepCells1 = toolStepRow1!.querySelectorAll('td')
    const toolStepCells2 = toolStepRow2!.querySelectorAll('td')
    expect(modelStepCells[4]?.textContent?.trim()).toBe('')
    expect(toolStepCells1[4]?.textContent?.trim()).toBe('1')
    expect(toolStepCells2[4]?.textContent?.trim()).toBe('1')

    // Sticky footer renders Total [3] and sums of shown cases.
    const totalsRow = screen.getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).toContain('Total')
    expect(totalsRow.textContent).toContain('[3]')
    expect(totalsRow.textContent).toContain('$0.50')

    // Forbidden invented labels never appear anywhere.
    expect(document.body.textContent).not.toContain('Partial')
    expect(document.body.textContent).not.toContain('Internal fault')

    // Drawer header displays Evals, Title Case sort options, and compact Dataset filter popover.
    const drawerHeader = screen.getByRole('region', {
      name: 'Evals list header',
    })
    expect(within(drawerHeader).getByText('Evals')).toBeVisible()
    expect(
      within(drawerHeader).getByRole('button', { name: 'Sort by: Start Time' })
    ).toBeVisible()
    expect(
      within(drawerHeader).getByRole('button', { name: 'Filters' })
    ).toBeVisible()

    // Select checkout-500-spike case row -> Details pane displays grader, output, target, collapsed Input, and Metadata.
    await fireEvent.click(caseRow!)
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('checkout-500-spike')).toBeVisible()
    })
    expect(caseRow).toHaveAttribute('aria-selected', 'true')
    expect(caseRow).toHaveClass('table-row--selected')
    expect(
      screen.getByText('Matched checkout-api pool exhaustion.')
    ).toBeVisible()
    expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()
    const inputDetails = screen
      .getByText('Input', { selector: 'summary span' })
      .closest('details')
    expect(inputDetails?.hasAttribute('open')).toBe(false)

    // Select model step row -> highlight moves onto the model step row and off the parent Test case row.
    await fireEvent.click(modelStepRow!)
    await waitFor(() => {
      expect(modelStepRow).toHaveAttribute('aria-selected', 'true')
      expect(modelStepRow).toHaveClass('table-row--selected')
      expect(caseRow).toHaveAttribute('aria-selected', 'false')
      expect(caseRow).not.toHaveClass('table-row--selected')
    })

    // Select errored tool step row -> highlight moves onto the tool step row and Details pane switches to step details.
    await fireEvent.click(toolStepRow2!)
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('get_span_logs')).toBeVisible()
      expect(within(details).getByText('(tool)')).toBeVisible()
    })
    expect(toolStepRow2).toHaveAttribute('aria-selected', 'true')
    expect(toolStepRow2).toHaveClass('table-row--selected')
    expect(modelStepRow).toHaveAttribute('aria-selected', 'false')
    expect(caseRow).toHaveAttribute('aria-selected', 'false')
    expect(screen.getByText('log store timed out')).toBeVisible()

    // Back to case returns cleanly from step view to the parent test case.
    await fireEvent.click(screen.getByRole('button', { name: 'Back to case' }))
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('checkout-500-spike')).toBeVisible()
    })
    expect(caseRow).toHaveAttribute('aria-selected', 'true')

    view.unmount()
  })

  it('filters runs by Dataset using FilterPopover Clear and Apply and supports sort options', async () => {
    setTestUrl('/evals')
    const summaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue(summaries)
    getEvalRun.mockResolvedValue(detail)
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Sort by: Start Time' })
      ).toBeVisible()
    })

    // Sort popover exposes Start Time, Duration, Dataset, and Pass Rate.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Sort by: Start Time' })
    )
    const sortGroup = screen.getByRole('group', { name: 'Sort by' })
    expect(
      within(sortGroup)
        .getAllByRole('button')
        .map(btn => btn.textContent?.trim())
    ).toEqual(['Start Time', 'Duration', 'Dataset', 'Pass Rate'])

    await fireEvent.click(
      within(sortGroup).getByRole('button', { name: 'Dataset' })
    )
    expect(
      screen.getByRole('button', { name: 'Sort by: Dataset' })
    ).toBeVisible()

    // DateTimeFilter stays mounted in the DOM for route shell identity while
    // hidden on /evals, leaving Live and Refresh visible.
    expect(
      screen.queryByRole('button', { name: /^Change time range/ })
    ).toBeNull()
    const timeRangeButton = document.querySelector(
      'button[aria-label^="Change time range"]'
    )
    expect(timeRangeButton).not.toBeNull()
    expect(timeRangeButton?.closest('[style*="display: none"]')).not.toBeNull()
    expect(timeRangeButton).not.toBeVisible()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeVisible()

    // FilterPopover filters by Dataset on Apply.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const filterPopover = screen.getByRole('group', { name: 'Filters options' })
    expect(
      within(filterPopover)
        .getByRole('button', { name: 'Find datasets' })
        .closest('summary')
    ).toBeNull()
    await fireEvent.click(
      within(filterPopover).getByRole('button', {
        name: 'Dataset orca-bench-rca',
      })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(listEvalRuns).toHaveBeenLastCalledWith(
        expect.objectContaining({ datasets: ['orca-bench-rca'] }),
        expect.anything()
      )
    })

    // Clear + Apply clears dataset filter.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Clear filters' })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(listEvalRuns).toHaveBeenLastCalledWith(
        expect.objectContaining({ datasets: undefined }),
        expect.anything()
      )
    })

    view.unmount()
  })

  it('deletes the selected run from SignalFooter and advances to the remaining run', async () => {
    setTestUrl('/evals/run-gpt5')
    let currentSummaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    const emptyParquetRun: EvalRunDetail = {
      ...currentSummaries[currentSummaries.length - 1],
      traceID: null,
      spanID: null,
      config: null,
      metadata: null,
      graders: ['acc'],
      comparableRunIDs: [],
      cases: [],
    }
    listEvalRuns.mockImplementation(async () => currentSummaries)
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === 'run-gpt5') return detail
      return emptyParquetRun
    })
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail, emptyParquetRun], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail, emptyParquetRun], runID, stepID)
    )
    deleteEvalRun.mockImplementation(async (id: string) => {
      currentSummaries = currentSummaries.filter(r => r.id !== id)
      return true
    })

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Delete this run' })
      ).toBeVisible()
    })

    await fireEvent.click(
      screen.getByRole('button', { name: 'Delete this run' })
    )

    await waitFor(() => {
      expect(deleteEvalRun).toHaveBeenCalledWith('run-gpt5')
      expect(window.location.pathname).toBe('/evals/run-parquet')
    })

    view.unmount()
  })

  it('toggles Compare mode in the left drawer, loads comparable runs via ReadMap, renders table and details, and exits cleanly', async () => {
    setTestUrl('/evals/run-gpt5')

    const baseSummary = makeSummaryRuns()[0]
    const parquetSummary = makeSummaryRuns()[1]
    const claudeSummary: EvalRunSummary = {
      ...baseSummary,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet-4',
      agent: 'claude-code',
      observedTimestamp: 1_700_000_150_000_000_000n,
      startTime: 1_700_000_050_000_000_000n,
      passedCount: 1,
      failedCount: 2,
      primaryMetric: { name: 'reward', meanScore: 0.45 },
    }

    const baseDetail: EvalRunDetail = {
      ...makeGpt5Detail(),
      comparableRunIDs: ['run-claude'],
    }

    const claudeDetail: EvalRunDetail = {
      ...claudeSummary,
      traceID: null,
      spanID: null,
      config: null,
      metadata: null,
      graders: ['reward', 'evidence'],
      comparableRunIDs: ['run-gpt5'],
      cases: [
        {
          ...baseDetail.cases[0],
          id: 'case-checkout',
          results: [
            {
              ...baseDetail.cases[0].results[0],
              id: 'res-checkout-claude',
              caseID: 'case-checkout',
              hasError: true,
              errorMessage: 'claude runner timeout',
              output: { kind: 'string', value: 'Could not isolate bottleneck' },
              duration: 62_000_000_000n,
              totalTokens: 25_000n,
              cost: 0.16,
              traceID: 'cccccccccccccccccccccccccccccccc',
              grades: [
                {
                  ...baseDetail.cases[0].results[0].grades[0],
                  id: 'g-claude-1',
                  passed: false,
                  score: 0,
                  explanation: 'Incorrect root cause hypothesis.',
                },
                {
                  ...baseDetail.cases[0].results[0].grades[1],
                  id: 'g-claude-2',
                  passed: false,
                  score: 0.2,
                  explanation: 'Only checked initial span.',
                },
              ],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([baseSummary, claudeSummary, parquetSummary])
    const lightBase = stripRunToView(baseDetail)
    const lightClaude = stripRunToView(claudeDetail)
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === 'run-gpt5') return lightBase
      if (id === 'run-claude') return lightClaude
      return {
        ...parquetSummary,
        traceID: null,
        spanID: null,
        config: null,
        metadata: null,
        graders: ['acc'],
        comparableRunIDs: [],
        cases: [],
      }
    })
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([baseDetail, claudeDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([baseDetail, claudeDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Enter Compare mode from the left drawer icon toggle
    const compareToggle = screen.getByRole('button', { name: 'Compare runs' })
    expect(compareToggle).toHaveAttribute('aria-pressed', 'false')
    await fireEvent.click(compareToggle)

    expect(
      screen.getByRole('button', { name: 'Exit compare mode' })
    ).toHaveAttribute('aria-pressed', 'true')

    // Calm prompt shown when only base is checked
    expect(
      screen.getByText(
        'Select another run on the left to compare against gpt-5 + desktop-viewer'
      )
    ).toBeVisible()

    // Base card is locked and checked with inline base marker. Non-comparable card is dimmed with cue.
    const baseCheckbox = screen.getByRole('checkbox', {
      name: 'gpt-5 + desktop-viewer (base run)',
    })
    expect(baseCheckbox).toBeChecked()
    expect(baseCheckbox).toBeDisabled()
    expect(screen.getByText('· base')).toHaveClass('text-secondary')

    const parquetCheckbox = screen.getByRole('checkbox', {
      name: 'o3-mini leaderboard (no shared test cases)',
    })
    expect(parquetCheckbox).toBeDisabled()
    expect(screen.getByText('No shared test cases')).toBeVisible()

    // Footer remains untouched with no Done or batch selection button
    expect(
      screen.getByRole('button', { name: 'Delete this run' })
    ).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Done' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /Delete \d+ selected/ })
    ).not.toBeInTheDocument()

    // Check comparable run and verify table + details render comparison
    const claudeCheckbox = screen.getByRole('checkbox', {
      name: 'Compare claude-sonnet + viewer',
    })
    expect(claudeCheckbox).not.toBeDisabled()
    await fireEvent.click(claudeCheckbox)

    await waitFor(() => {
      expect(getEvalRun).toHaveBeenCalledWith('run-claude', expect.anything())
      expect(
        screen.getByRole('region', { name: 'Evaluation comparison' })
      ).toBeVisible()
    })

    const compareHeader = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    expect(
      within(compareHeader).queryByText('[2 runs]')
    ).not.toBeInTheDocument()
    expect(
      within(compareHeader).queryByRole('group', { name: 'Comparison filter' })
    ).not.toBeInTheDocument()
    expect(
      within(compareHeader).getByRole('group', {
        name: 'Regression navigation',
      })
    ).toHaveTextContent('[1 regressed]')

    // Click checkout-500-spike row in Compare tree and verify EvalCompareDetails updates
    const compareGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const checkoutCaseRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="case:case-checkout"]'
    )!
    await fireEvent.click(checkoutCaseRow)

    const compareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    await waitFor(() => {
      expect(
        within(compareDetails).getByText('checkout-500-spike')
      ).toBeVisible()
    })
    expect(screen.getByText('Incorrect root cause hypothesis.')).toBeVisible()
    expect(screen.getByText('claude runner timeout')).toBeVisible()
    expect(screen.getByText('Could not isolate bottleneck')).toBeVisible()

    // Click Depth 1 Run row -> right pane switches to single-run EvalDetails!
    const claudeRunRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude"]'
    )!
    await fireEvent.click(claudeRunRow)
    await waitFor(() => {
      const singleDetails = screen.getByRole('region', {
        name: 'Evaluation details',
      })
      expect(within(singleDetails).getByText('0.00 (Fail)')).toBeVisible()
      expect(screen.getByText('claude runner timeout')).toBeVisible()
    })

    // Expand Depth 2 steps on the Run row and click a step -> EvalDetails shows that step!
    const stepToggle = within(claudeRunRow as HTMLElement).getByRole('button', {
      name: 'Expand claude-sonnet + viewer, 3 steps',
    })
    await fireEvent.click(stepToggle)
    const toolStepRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude:res:res-checkout-claude:step:st-3"]'
    )!
    await fireEvent.click(toolStepRow)
    await waitFor(() => {
      const singleDetails = screen.getByRole('region', {
        name: 'Evaluation details',
      })
      expect(within(singleDetails).getByText('get_span_logs')).toBeVisible()
      expect(screen.getByText('log store timed out')).toBeVisible()
    })

    // Clicking Back to comparison returns from step drill-down to EvalCompareDetails!
    await fireEvent.click(
      screen.getByRole('button', { name: 'Back to comparison' })
    )
    const backCompareDetails = await screen.findByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(
      within(backCompareDetails).getByText('checkout-500-spike')
    ).toBeVisible()

    // Return to Depth 0 Test case row and toggle PaintBucketIcon OFF
    await fireEvent.click(checkoutCaseRow)
    const restoredCompareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    await fireEvent.click(
      within(restoredCompareDetails).getByRole('button', {
        name: 'Hide run colour backdrops',
      })
    )
    const dnsCaseRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="case:case-dns"]'
    )!
    await fireEvent.click(dnsCaseRow)
    await waitFor(() => {
      expect(
        within(restoredCompareDetails).getByText('coredns-upstream-drop')
      ).toBeVisible()
    })
    expect(
      within(restoredCompareDetails).getByRole('button', {
        name: 'Show run colour backdrops',
      })
    ).toHaveAttribute('aria-pressed', 'false')

    // Turning Compare OFF restores single-Run Browse view
    await fireEvent.click(
      screen.getByRole('button', { name: 'Exit compare mode' })
    )

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })
    expect(
      screen.queryByRole('region', { name: 'Evaluation comparison' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('checkbox', {
        name: 'gpt-5 + desktop-viewer (base run)',
      })
    ).not.toBeInTheDocument()

    view.unmount()
  })

  it('loads case and step details on demand from lightweight run views, keeps displayed record during pending load, and cancels superseded reads', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    const fullDetail = makeGpt5Detail()
    const lightDetail = stripRunToView(fullDetail)

    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockResolvedValue(lightDetail)

    let holdCheckout = false
    let resolvePendingCase!: (value: EvalCaseDetail) => void
    let capturedAbortSignal: AbortSignal | undefined
    getEvalCase.mockImplementation(
      async (
        runIDs: readonly string[],
        caseID: string,
        signal?: AbortSignal
      ) => {
        if (caseID === 'case-checkout' && holdCheckout) {
          capturedAbortSignal = signal
          return new Promise<EvalCaseDetail>(resolve => {
            resolvePendingCase = resolve
          })
        }
        return buildCaseDetailFromRuns([fullDetail], runIDs, caseID)
      }
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([fullDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('coredns-upstream-drop')).toBeVisible()
    })
    expect(getEvalCase).toHaveBeenCalledWith(
      ['run-gpt5'],
      'case-dns',
      expect.any(AbortSignal)
    )

    // Initially checkout-500-spike starts collapsed with [3] stepCount badge until expanded lazily.
    const grid = screen.getByRole('treegrid')
    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    )!
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-checkout:step:st-3"]')
    ).toBeNull()
    const expandCheckoutBtn = within(checkoutRow as HTMLElement).getByRole(
      'button',
      { name: 'Expand checkout-500-spike, 3 steps' }
    )
    await fireEvent.click(expandCheckoutBtn)
    await waitFor(() => {
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
        )
      ).not.toBeNull()
    })

    // Clicking checkout-500-spike keeps coredns-upstream-drop displayed while getEvalCase is pending,
    // and clicking a step cancels the pending getEvalCase request.
    holdCheckout = true
    await fireEvent.click(checkoutRow)

    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-gpt5'],
        'case-checkout',
        expect.any(AbortSignal)
      )
    })
    const detailsDuringLoad = screen.getByRole('region', {
      name: 'Evaluation details',
    })
    expect(
      within(detailsDuringLoad).getByText('coredns-upstream-drop')
    ).toBeVisible()

    // Clicking a step cancels the pending getEvalCase request and loads getEvalStep instead.
    const stepRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
    )!
    await fireEvent.click(stepRow)

    await waitFor(() => {
      expect(capturedAbortSignal?.aborted).toBe(true)
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        'st-3',
        expect.any(AbortSignal)
      )
      expect(
        within(
          screen.getByRole('region', { name: 'Evaluation details' })
        ).getByText('get_span_logs')
      ).toBeVisible()
      expect(screen.getByText('log store timed out')).toBeVisible()
    })

    // Switching back to checkout-500-spike waits cleanly and displays full explanation + output.
    await fireEvent.click(checkoutRow)
    resolvePendingCase(
      buildCaseDetailFromRuns([fullDetail], ['run-gpt5'], 'case-checkout')
    )
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('checkout-500-spike')).toBeVisible()
      expect(
        screen.getByText('Matched checkout-api pool exhaustion.')
      ).toBeVisible()
      expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()
    })

    view.unmount()
  })

  it('aligns Harbor timestamp runs by sourceCaseID across distinct UUIDs, keeps verbatim run names with model qualifiers, and fetches distinct Depth-1 case input', async () => {
    setTestUrl('/evals/run-sonnet')

    const sonnetSummary: EvalRunSummary = {
      id: 'run-sonnet',
      dataset: 'orca-bench/orca-bench',
      name: '2026-05-05__04-10-26',
      source: 'harbor',
      sourceEvalID: null,
      model: 'anthropic-claude-4.6-sonnet',
      agent: 'terminus-2',
      promptVariant: null,
      observedTimestamp: 1_700_000_200_000_000_000n,
      startTime: 1_700_000_100_000_000_000n,
      endTime: 1_700_000_200_000_000_000n,
      duration: 100_000_000_000n,
      inputTokens: 1_000n,
      outputTokens: 500n,
      totalTokens: 1_500n,
      cost: 0.1,
      costCurrency: 'USD',
      summaryGrades: [],
      caseCount: 1,
      resultCount: 1,
      repeatCount: null,
      passedCount: 1,
      failedCount: 0,
      hasPassRule: true,
      hasError: false,
      toolCallCount: 1,
      hasToolError: false,
      primaryMetric: { name: 'rca_accuracy', meanScore: 1 },
    }
    const deepseekSummary: EvalRunSummary = {
      ...sonnetSummary,
      id: 'run-deepseek',
      name: '2026-05-06__01-02-03',
      model: 'deepseek-v4-pro',
      observedTimestamp: 1_700_000_100_000_000_000n,
      startTime: 1_700_000_050_000_000_000n,
      passedCount: 0,
      failedCount: 1,
      primaryMetric: { name: 'rca_accuracy', meanScore: 0 },
    }

    const baseDetail = makeGpt5Detail()
    const sonnetDetail: EvalRunDetail = {
      ...sonnetSummary,
      traceID: null,
      spanID: null,
      config: null,
      metadata: null,
      graders: ['rca_accuracy', 'reward'],
      comparableRunIDs: ['run-deepseek'],
      cases: [
        {
          ...baseDetail.cases[0],
          id: 'case-sonnet-uuid',
          sourceCaseID: 'orca-bench/003c01ccc301d321',
          ordinal: 0,
          name: '003c01ccc301d321',
          input: { kind: 'string', value: 'agent@aaa111222333:/app$ trace' },
          target: null,
          results: [
            {
              ...baseDetail.cases[0].results[0],
              id: 'res-sonnet',
              caseID: 'case-sonnet-uuid',
              grades: [
                {
                  ...baseDetail.cases[0].results[0].grades[0],
                  id: 'g-s-rca',
                  name: 'rca_accuracy',
                  score: 1,
                  passed: null,
                },
                {
                  ...baseDetail.cases[0].results[0].grades[1],
                  id: 'g-s-rew',
                  name: 'reward',
                  score: 1,
                  passed: true,
                },
              ],
              steps: [],
            },
          ],
        },
      ],
    }

    const deepseekDetail: EvalRunDetail = {
      ...deepseekSummary,
      traceID: null,
      spanID: null,
      config: null,
      metadata: null,
      graders: ['rca_accuracy', 'reward'],
      comparableRunIDs: ['run-sonnet'],
      cases: [
        {
          ...baseDetail.cases[0],
          id: 'case-deepseek-uuid',
          sourceCaseID: 'orca-bench/003c01ccc301d321',
          ordinal: 0,
          name: '003c01ccc301d321',
          input: { kind: 'string', value: 'agent@bbb444555666:/app$ trace' },
          target: null,
          results: [
            {
              ...baseDetail.cases[0].results[0],
              id: 'res-deepseek',
              caseID: 'case-deepseek-uuid',
              grades: [
                {
                  ...baseDetail.cases[0].results[0].grades[0],
                  id: 'g-d-rca',
                  name: 'rca_accuracy',
                  score: 0,
                  passed: null,
                },
                {
                  ...baseDetail.cases[0].results[0].grades[1],
                  id: 'g-d-rew',
                  name: 'reward',
                  score: 0,
                  passed: false,
                },
              ],
              steps: [],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([sonnetSummary, deepseekSummary])
    const lightSonnet = stripRunToView(sonnetDetail)
    const lightDeepseek = stripRunToView(deepseekDetail)
    getEvalRun.mockImplementation(async (id: string) =>
      id === 'run-sonnet' ? lightSonnet : lightDeepseek
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([sonnetDetail, deepseekDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([sonnetDetail, deepseekDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Left card and Run tree header keep stored job name verbatim and include model in subtitle/submeta.
    const leftCard = document.querySelector('[data-run-id="run-sonnet"]')!
    expect(
      within(leftCard as HTMLElement).getByText('2026-05-05__04-10-26')
    ).toBeVisible()
    expect(
      within(leftCard as HTMLElement).getByText(
        'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
      )
    ).toBeVisible()

    const resultsHeader = screen.getByRole('region', {
      name: 'Evaluation results',
    })
    expect(
      within(resultsHeader).getByText('2026-05-05__04-10-26')
    ).toBeVisible()
    expect(
      within(resultsHeader).getByText(
        'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
      )
    ).toBeVisible()

    // rca_accuracy footer does NOT show [0/1 pass] because passed is null.
    const runGrid = screen.getByRole('treegrid')
    const totalsRow = within(runGrid).getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).not.toContain('pass]')

    // EvalDetails Metadata shows model and agent without duplicating run_name.
    const metaTable = screen.getByRole('table', { name: 'Test case metadata' })
    expect(
      within(metaTable).getByText('anthropic-claude-4.6-sonnet')
    ).toBeVisible()
    expect(within(metaTable).queryByText('run_name')).toBeNull()

    // Enter Compare mode and check DeepSeek run.
    await fireEvent.click(screen.getByRole('button', { name: 'Compare runs' }))
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare 2026-05-06__01-02-03' })
    )

    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })

    const compareGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    // Both runs align into a single case row despite distinct case UUIDs.
    expect(
      compareGrid.querySelectorAll('tr[data-eval-compare-row-id^="case:"]')
    ).toHaveLength(1)

    const sonnetRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-sonnet-uuid:run-sonnet"]'
    ) as HTMLElement
    expect(within(sonnetRow).getByText('2026-05-05__04-10-26')).toBeVisible()
    expect(
      within(sonnetRow).getByText('· anthropic-claude-4.6-sonnet')
    ).toBeVisible()
    expect(within(sonnetRow).getByText('· base')).toBeVisible()

    // Clicking Depth-1 deepseek run fetches target run's distinct case UUID and shows DeepSeek's input.
    const deepseekRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-sonnet-uuid:run-deepseek"]'
    )!
    expect(deepseekRow).not.toBeNull()
    expect(
      within(deepseekRow as HTMLElement).getByText('2026-05-06__01-02-03')
    ).toBeVisible()
    expect(
      within(deepseekRow as HTMLElement).getByText('· deepseek-v4-pro')
    ).toBeVisible()
    await fireEvent.click(deepseekRow)

    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-deepseek'],
        'case-deepseek-uuid',
        expect.any(AbortSignal)
      )
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('003c01ccc301d321')).toBeVisible()
    })

    const inputSummary = screen.getByText('Input').closest('summary')!
    await fireEvent.click(inputSummary)
    await waitFor(() => {
      expect(screen.getByText('agent@bbb444555666:/app$ trace')).toBeVisible()
    })

    view.unmount()
  })

  it('filters Single-Run cases by Retry loops while keeping ErrorNavigationBadge intact, and hydrates step payloads on Steps pill jump', async () => {
    setTestUrl('/evals/run-gpt5')
    const failedTurn = (idx: number): EvalStep[] => [
      {
        id: `loop-m-${idx}`,
        sourceStepID: null,
        ordinal: idx * 2,
        kind: 'model',
        name: 'gpt-5',
        status: 'ok',
        errorMessage: null,
        hasError: false,
        input: null,
        output: null,
        observedTimestamp: null,
        startTime: null,
        endTime: null,
        duration: 200_000_000n,
        inputTokens: null,
        outputTokens: null,
        totalTokens: null,
        cost: null,
        costCurrency: null,
        traceID: null,
        spanID: null,
        extras: null,
      },
      {
        id: `loop-t-${idx}`,
        sourceStepID: null,
        ordinal: idx * 2 + 1,
        kind: 'tool',
        name: 'bash_command',
        status: 'error',
        errorMessage: 'permission denied',
        hasError: true,
        input: { kind: 'string', value: `cat /etc/secret-${idx}` },
        output: null,
        observedTimestamp: null,
        startTime: null,
        endTime: null,
        duration: 100_000_000n,
        inputTokens: null,
        outputTokens: null,
        totalTokens: null,
        cost: null,
        costCurrency: null,
        traceID: null,
        spanID: null,
        extras: null,
      },
    ]

    const baseDetail = makeGpt5Detail()
    const loopSteps: EvalStep[] = [
      ...failedTurn(1),
      ...failedTurn(2),
      ...failedTurn(3),
    ]
    const detailWithLoop: EvalRunDetail = {
      ...baseDetail,
      cases: [
        baseDetail.cases[0]!,
        {
          ...baseDetail.cases[1]!,
          hasError: true,
          hasToolError: true,
          toolCallCount: 3,
          results: [
            {
              ...baseDetail.cases[1]!.results[0]!,
              hasError: true,
              hasToolError: true,
              toolCallCount: 3,
              stepCount: loopSteps.length,
              steps: loopSteps,
              grades: [
                {
                  ...baseDetail.cases[1]!.results[0]!.grades[0]!,
                  passed: false,
                  score: 0,
                },
              ],
            },
          ],
        },
        baseDetail.cases[2]!,
      ],
    }

    listEvalRuns.mockResolvedValue([makeSummaryRuns()[0]!])
    getEvalRun.mockResolvedValue(stripRunToView(detailWithLoop))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) => {
        const detail = buildCaseDetailFromRuns([detailWithLoop], runIDs, caseID)
        const stripped = new Map<string, EvalCase>()
        for (const [rID, tc] of detail.casesByRunID.entries()) {
          stripped.set(rID, {
            ...tc,
            results: tc.results.map(res => ({
              ...res,
              steps: res.steps.map(st => ({
                ...st,
                input: null,
                output: null,
              })),
            })),
          })
        }
        return { ...detail, casesByRunID: stripped }
      }
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detailWithLoop], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Click Case filter popover -> hydrates loop candidates and filters to Retry loops [1]
    const filterBtn = screen.getByRole('button', { name: 'Case filter' })
    await fireEvent.click(filterBtn)
    const filterPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    await waitFor(() => {
      expect(
        within(filterPopover).getByRole('button', { name: 'Retry loops [1]' })
          .textContent
      ).toContain('[1]')
    })
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Retry loops [1]' })
    )
    expect(filterBtn.textContent).toContain('[1]')
    expect(
      screen.getByRole('group', { name: 'Failure navigation' })
    ).toHaveTextContent('[1/2 fail]')

    // Reset filter to All cases and click a healthy step pill on checkout-500-spike -> jumps & hydrates getEvalStep!
    await fireEvent.click(filterBtn)
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'All cases [3]' })
    )

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    const firstPill = checkoutRow.querySelector(
      'button.seg-pill'
    ) as HTMLElement
    await fireEvent.click(firstPill)

    await waitFor(() => {
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        'st-1',
        expect.any(AbortSignal)
      )
    })

    view.unmount()
  })

  it('sequences refresh without blanking open step selections, re-hydrates invalidated stepCounts, and surfaces retained-data errors', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    let currentDetail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockImplementation(async () => stripRunToView(currentDetail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([currentDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([currentDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    await fireEvent.click(
      within(checkoutRow).getByRole('button', {
        name: 'Expand checkout-500-spike, 3 steps',
      })
    )

    await waitFor(() => {
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
        )
      ).not.toBeNull()
    })
    const stepRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
    ) as HTMLElement
    await fireEvent.click(stepRow)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation details' })
      ).toBeVisible()
      expect(screen.getByText('log store timed out')).toBeVisible()
    })

    // Hold refreshed getEvalStep pending while getEvalRun finishes first:
    // cached steps remain intact so stepRow & detail pane do NOT blank out!
    const callOrder: string[] = []
    let resolveRefreshedRun!: (value: EvalRunDetail) => void
    let resolveRefreshedStep!: (value: EvalStepDetail) => void
    getEvalRun.mockImplementationOnce(
      () =>
        new Promise<EvalRunDetail>(done => {
          resolveRefreshedRun = value => {
            callOrder.push('getEvalRun')
            done(value)
          }
        })
    )
    getEvalCase.mockImplementationOnce(async (runIDs, caseID) => {
      callOrder.push('getEvalCase')
      return buildCaseDetailFromRuns([currentDetail], runIDs, caseID)
    })
    getEvalStep.mockImplementationOnce(
      () =>
        new Promise<EvalStepDetail>(done => {
          resolveRefreshedStep = value => {
            callOrder.push('getEvalStep')
            done(value)
          }
        })
    )

    getEvalCase.mockClear()
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(getEvalCase).not.toHaveBeenCalled()
    resolveRefreshedRun(stripRunToView(currentDetail))

    await waitFor(() => {
      expect(callOrder[0]).toBe('getEvalRun')
    })
    // Open step row stays expanded and selected even while detail refresh is still pending!
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-checkout:step:st-3"]')
    ).toHaveAttribute('tabindex', '0')
    expect(screen.getByText('log store timed out')).toBeVisible()

    await waitFor(() => {
      expect(resolveRefreshedStep).toBeTypeOf('function')
    })
    resolveRefreshedStep(
      buildStepDetailFromRuns([currentDetail], 'run-gpt5', 'st-3')
    )
    await waitFor(() => {
      expect(callOrder).toContain('getEvalStep')
    })

    // Now test refresh error with retained data -> inline role="alert" with Retry.
    getEvalRun.mockRejectedValueOnce(new Error('network blip'))
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toContain(
      'Could not load the selected evaluation run.'
    )

    // When a case result's stepCount changes on Retry, stale cached steps are evicted and re-hydrated.
    const extraStep: EvalStep = {
      ...currentDetail.cases[0]!.results[0]!.steps[2]!,
      id: 'st-4',
      ordinal: 3,
      name: 'inspect_pod',
    }
    currentDetail = {
      ...currentDetail,
      cases: [
        {
          ...currentDetail.cases[0]!,
          results: [
            {
              ...currentDetail.cases[0]!.results[0]!,
              stepCount: 4,
              steps: [...currentDetail.cases[0]!.results[0]!.steps, extraStep],
            },
          ],
        },
        ...currentDetail.cases.slice(1),
      ],
    }
    getEvalRun.mockResolvedValueOnce(stripRunToView(currentDetail))
    getEvalCase.mockClear()
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))

    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-gpt5'],
        'case-checkout',
        expect.any(AbortSignal)
      )
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-4"]'
        )
      ).not.toBeNull()
    })

    // Collapsing parent lifts tabindex="0" cleanly without leaving every row at -1.
    await fireEvent.click(
      within(checkoutRow).getByRole('button', {
        name: 'Collapse checkout-500-spike, 4 steps',
      })
    )
    expect(checkoutRow).toHaveAttribute('tabindex', '0')
    expect(
      grid.querySelectorAll('tr[data-selectable-row][tabindex="0"]')
    ).toHaveLength(1)

    view.unmount()
  })

  it('cancels pending batch hydrations, prunes incompatible compare targets on run switch, and surfaces compare target errors', async () => {
    setTestUrl('/evals/run-gpt5')
    const [gpt5Summary, parquetSummary] = makeSummaryRuns()
    const claudeSummary: EvalRunSummary = {
      ...gpt5Summary,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet-4-5',
      agent: 'claude-code',
      observedTimestamp: 1_700_000_190_000_000_000n,
    }
    const baseDetail: EvalRunDetail = {
      ...makeGpt5Detail(),
      comparableRunIDs: ['run-claude'],
    }
    const claudeDetail: EvalRunDetail = {
      ...baseDetail,
      ...claudeSummary,
      comparableRunIDs: ['run-gpt5'],
    }
    const cybenchDetail: EvalRunDetail = {
      ...parquetSummary,
      traceID: null,
      spanID: null,
      config: null,
      metadata: null,
      graders: ['acc'],
      comparableRunIDs: [],
      cases: [
        {
          id: 'case-cy',
          sourceCaseID: 'cy-1',
          ordinal: 0,
          name: 'cybench-task',
          input: null,
          target: null,
          metadata: null,
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
          results: [],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([gpt5Summary, claudeSummary, parquetSummary])
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === 'run-claude') throw new Error('claude target failed')
      if (id === 'run-parquet') return cybenchDetail
      return stripRunToView(baseDetail)
    })

    let abortedBatchSignal: AbortSignal | undefined
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string, signal?: AbortSignal) => {
        if (runIDs.length === 1 && runIDs[0] === 'run-gpt5') {
          abortedBatchSignal = signal
          return new Promise(() => {})
        }
        return Promise.resolve(
          buildCaseDetailFromRuns([baseDetail, claudeDetail], runIDs, caseID)
        )
      }
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Trigger Compare mode and check run-claude -> target fails cleanly with Retry/Uncheck recovery.
    await fireEvent.click(screen.getByRole('button', { name: 'Compare runs' }))
    const claudeCheckbox = screen.getByRole('checkbox', {
      name: 'Compare claude-sonnet + viewer',
    })
    await fireEvent.click(claudeCheckbox)

    const compareAlert = await screen.findByRole('alert')
    expect(compareAlert.textContent).toContain('claude-sonnet + viewer')
    expect(
      within(compareAlert).getByRole('button', {
        name: 'Retry claude-sonnet + viewer',
      })
    ).toBeVisible()

    // Retry resolves run-claude cleanly and clears the error banner.
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === 'run-claude') return stripRunToView(claudeDetail)
      if (id === 'run-parquet') return cybenchDetail
      return stripRunToView(baseDetail)
    })
    await fireEvent.click(
      within(compareAlert).getByRole('button', {
        name: 'Retry claude-sonnet + viewer',
      })
    )
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })

    // Start Expand all batch step hydration so a getEvalCase request is pending.
    const compareRegion = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    await fireEvent.click(
      within(compareRegion).getByRole('button', { name: 'Expand all' })
    )
    await waitFor(() => {
      expect(abortedBatchSignal).toBeDefined()
    })

    // Switch base run to run-parquet via SignalFooter Last run -> aborts pending batch hydrations and exits Compare!
    await fireEvent.click(screen.getByRole('button', { name: 'Last run' }))
    await waitFor(() => {
      expect(abortedBatchSignal?.aborted).toBe(true)
      expect(
        screen.queryByRole('region', { name: 'Evaluation comparison' })
      ).not.toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: 'Compare runs' })
      ).toHaveAttribute('aria-pressed', 'false')
    })

    view.unmount()
  })

  it('forwards restored search query to getEvalRun, filters unmatched cases via matched, and reloads cleanly on Clear search', async () => {
    setTestUrl(
      '/evals/run-gpt5?q=' +
        encodeURIComponent('result.errorMessage CONTAINS "timeout"')
    )
    const [summary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const searchedDetail: EvalRunDetail = {
      ...baseDetail,
      cases: baseDetail.cases.map(tc => ({
        ...tc,
        matched: tc.id === 'case-dns',
      })),
    }

    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockImplementation(
      async (_id: string, _signal?: AbortSignal, query?: unknown) =>
        query ? stripRunToView(searchedDetail) : stripRunToView(baseDetail)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([baseDetail], runIDs, caseID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(getEvalRun).toHaveBeenCalledWith(
        'run-gpt5',
        expect.any(AbortSignal),
        expect.objectContaining({ type: 'condition' })
      )
    })

    // Card displays [1 matching case] for the active URL-restored search.
    const runCard = document.querySelector('[data-run-id="run-gpt5"]')!
    await waitFor(() => {
      expect(
        within(runCard as HTMLElement).getByText('[1 matching case]')
      ).toBeVisible()
    })

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-dns"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-checkout"]')
    ).toBeNull()
    const totalsRow = within(grid).getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).toContain('[1]')

    // Clear search reloads getEvalRun without a query, hides [1 matching case], and restores all cases.
    await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    await waitFor(() => {
      expect(
        grid.querySelector('tr[data-eval-row-id="case:case-checkout"]')
      ).not.toBeNull()
      expect(within(runCard as HTMLElement).queryByText(/matching/)).toBeNull()
    })
    expect(totalsRow.textContent).toContain('[3]')
    expect(screen.getByText('search evals...')).toBeInTheDocument()

    view.unmount()

    // Schema 30 fields like step.status, grade.passed, case.name restore cleanly from URL & submit!
    setTestUrl(
      '/evals/run-gpt5?q=' +
        encodeURIComponent(
          'step.status = "error" AND grade.passed = false AND case.name CONTAINS "dns"'
        )
    )
    const twoMatchedDetail: EvalRunDetail = {
      ...baseDetail,
      cases: baseDetail.cases.map((tc, idx) => ({
        ...tc,
        matched: idx !== 1,
      })),
    }
    getEvalRun.mockImplementation(
      async (_id: string, _signal?: AbortSignal, query?: unknown) =>
        query ? stripRunToView(twoMatchedDetail) : stripRunToView(baseDetail)
    )
    const schemaView = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(getEvalRun).toHaveBeenCalledWith(
        'run-gpt5',
        expect.any(AbortSignal),
        expect.objectContaining({ type: 'group' })
      )
      expect(screen.getByText('[2 matching cases]')).toBeVisible()
    })
    schemaView.unmount()
  })

  it('expands all 10 unhydrated cases without cancelling active sibling fetches and completes multi-repeat hydration without stale pre-refresh writeback', async () => {
    setTestUrl('/evals/run-batch')
    const baseRun = makeGpt5Detail()
    const templateCase = baseRun.cases[0]!
    const templateStep = templateCase.results[0]!.steps[0]!
    const manyCases: EvalCase[] = Array.from({ length: 10 }, (_, idx) => {
      const id = `batch-case-${idx}`
      const resID = `batch-res-${idx}`
      return {
        ...templateCase,
        id,
        sourceCaseID: id,
        ordinal: idx,
        name: `task-${idx}`,
        results: [
          {
            ...templateCase.results[0]!,
            id: resID,
            caseID: id,
            stepCount: 2,
            steps: [
              {
                ...templateStep,
                id: `${resID}-s1`,
                ordinal: 0,
                name: 'step_1',
              },
              {
                ...templateStep,
                id: `${resID}-s2`,
                ordinal: 1,
                name: 'step_2',
              },
            ],
          },
        ],
      }
    })
    const batchSummary: EvalRunSummary = {
      ...makeSummaryRuns()[0]!,
      id: 'run-batch',
      name: 'batch-run',
      caseCount: 10,
      resultCount: 10,
    }
    const fullBatchRun: EvalRunDetail = {
      ...baseRun,
      ...batchSummary,
      cases: manyCases,
    }

    listEvalRuns.mockResolvedValue([batchSummary])
    getEvalRun.mockResolvedValue(stripRunToView(fullBatchRun))
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([fullBatchRun], runID, stepID)
    )

    const recordedCalls = new Map<
      string,
      { signal: AbortSignal | undefined; count: number; resolve: () => void }
    >()
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string, signal?: AbortSignal) => {
        const prev = recordedCalls.get(caseID)
        if (!prev && !signal) {
          return Promise.resolve(
            buildCaseDetailFromRuns([fullBatchRun], runIDs, caseID)
          )
        }
        return new Promise<EvalCaseDetail>(resolve => {
          recordedCalls.set(caseID, {
            signal,
            count: (prev?.count ?? 0) + 1,
            resolve: () =>
              resolve(buildCaseDetailFromRuns([fullBatchRun], runIDs, caseID)),
          })
        })
      }
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'batch-run test cases' })
      ).toBeVisible()
    })

    // Resolve initial selected task-0 detail call before testing Expand all across remaining unhydrated cases.
    await waitFor(() => {
      expect(recordedCalls.has('batch-case-0')).toBe(true)
    })
    recordedCalls.get('batch-case-0')!.resolve()
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation details' })
      ).toHaveTextContent('task-0')
    })
    recordedCalls.clear()
    getEvalCase.mockClear()

    // Click Expand all across batch-case-1..9 -> active workers stay under concurrency 6 without aborting each other.
    await fireEvent.click(screen.getByRole('button', { name: 'Expand all' }))

    await waitFor(() => {
      expect(recordedCalls.size).toBe(6)
    })

    // Resolve the active workers one by one and confirm no active request was ever aborted or re-fetched.
    for (let wave = 0; wave < 9; wave++) {
      const nextEntry = [...recordedCalls.entries()].find(
        ([, rec]) => !rec.signal?.aborted
      )
      if (!nextEntry) break
      const [id, rec] = nextEntry
      expect(rec.signal?.aborted).toBe(false)
      rec.resolve()
      recordedCalls.delete(id)
      await Promise.resolve()
    }

    await waitFor(() => {
      for (let i = 1; i < 10; i++) {
        expect(recordedCalls.get(`batch-case-${i}`)?.signal?.aborted).not.toBe(
          true
        )
      }
      const grid = screen.getByRole('treegrid', {
        name: 'batch-run test cases',
      })
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:batch-case-9:step:batch-res-9-s2"]'
        )
      ).not.toBeNull()
    })
    const callsByCase = new Map<string, number>()
    for (const [, caseID] of getEvalCase.mock.calls) {
      callsByCase.set(caseID, (callsByCase.get(caseID) ?? 0) + 1)
    }
    for (let i = 1; i < 10; i++) {
      expect(callsByCase.get(`batch-case-${i}`)).toBe(1)
    }

    view.unmount()

    // Verify multi-repeat partial hydration is not locked out & stale pre-refresh getEvalCase is aborted when stepCount changes.
    setTestUrl('/evals/run-rep')
    const repSummary: EvalRunSummary = {
      ...batchSummary,
      id: 'run-rep',
      name: 'repeat-run',
      caseCount: 1,
      resultCount: 2,
    }
    const repCaseInitial: EvalCase = {
      ...templateCase,
      id: 'case-rep',
      sourceCaseID: 'case-rep',
      name: 'repeat-case',
      results: [
        {
          ...templateCase.results[0]!,
          id: 'rep-1',
          caseID: 'case-rep',
          repeatIndex: 0,
          stepCount: 1,
          steps: [
            { ...templateStep, id: 'r1-s1', ordinal: 0, name: 'r1_step' },
          ],
        },
        {
          ...templateCase.results[0]!,
          id: 'rep-2',
          caseID: 'case-rep',
          repeatIndex: 1,
          stepCount: 2,
          steps: [
            { ...templateStep, id: 'r2-s1', ordinal: 0, name: 'r2_step_1' },
            { ...templateStep, id: 'r2-s2', ordinal: 1, name: 'r2_step_2' },
          ],
        },
      ],
    }
    const repRunV1: EvalRunDetail = {
      ...baseRun,
      ...repSummary,
      cases: [repCaseInitial],
    }
    const repRunV2: EvalRunDetail = {
      ...repRunV1,
      cases: [
        {
          ...repCaseInitial,
          results: [
            repCaseInitial.results[0]!,
            {
              ...repCaseInitial.results[1]!,
              stepCount: 3,
              steps: [
                ...repCaseInitial.results[1]!.steps,
                { ...templateStep, id: 'r2-s3', ordinal: 2, name: 'r2_step_3' },
              ],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([repSummary])
    let activeVersion: 'v1-partial' | 'v1' | 'v2' = 'v1-partial'
    let staleHydrationSignal: AbortSignal | undefined
    let holdHydration = false
    getEvalRun.mockImplementation(async () =>
      stripRunToView(activeVersion === 'v2' ? repRunV2 : repRunV1)
    )
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string, signal?: AbortSignal) => {
        if (holdHydration) {
          staleHydrationSignal = signal
          return new Promise(() => {})
        }
        const source = activeVersion === 'v2' ? repRunV2 : repRunV1
        const built = buildCaseDetailFromRuns([source], runIDs, caseID)
        if (activeVersion === 'v1-partial') {
          const partialCase = {
            ...built.casesByRunID.get('run-rep')!,
            results: [
              built.casesByRunID.get('run-rep')!.results[0]!,
              { ...built.casesByRunID.get('run-rep')!.results[1]!, steps: [] },
            ],
          }
          return Promise.resolve({
            ...built,
            casesByRunID: new Map([['run-rep', partialCase]]),
          })
        }
        return Promise.resolve(built)
      }
    )

    const repView = renderWithContexts(EvalsWorkspace)
    const repGrid = await screen.findByRole('treegrid', {
      name: 'repeat-run test cases',
    })

    // First hydration returned only rep-1; rep-2 stays collapsed & MUST NOT be locked out!
    const rep2Row = repGrid.querySelector(
      'tr[data-eval-row-id="case:case-rep:rep:rep-2"]'
    ) as HTMLElement
    expect(rep2Row).not.toBeNull()
    activeVersion = 'v1'
    holdHydration = true
    await fireEvent.click(
      within(rep2Row).getByRole('button', { name: 'Expand #2, 2 steps' })
    )
    await waitFor(() => {
      expect(staleHydrationSignal).toBeDefined()
    })

    // Before stale v1 hydration finishes, Refresh delivers v2 (stepCount: 3) -> aborts stale v1 request & hydrates 3 steps!
    activeVersion = 'v2'
    holdHydration = false
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))

    await waitFor(() => {
      expect(staleHydrationSignal?.aborted).toBe(true)
      expect(
        repGrid.querySelector(
          'tr[data-eval-row-id="case:case-rep:rep:rep-2:step:r2-s3"]'
        )
      ).not.toBeNull()
    })
    repView.unmount()
  })

  it('retains displayed case and step details when refresh detail requests fail and clears the banner on Retry', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    const fullDetail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockResolvedValue(stripRunToView(fullDetail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([fullDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([fullDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    const detailPanel = await waitFor(() => {
      const headerRegion = screen.getByRole('region', {
        name: 'Evaluation details',
      })
      expect(
        within(headerRegion).getByText('coredns-upstream-drop')
      ).toBeVisible()
      return headerRegion.closest('.eval-detail-panel') as HTMLElement
    })

    // Fail getEvalCase on Refresh while run list/detail succeeds -> keep case detail visible with Retry!
    getEvalCase.mockRejectedValueOnce(
      new Error('transient case refresh failure')
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    const caseAlert = await within(detailPanel).findByRole('alert')
    expect(caseAlert.textContent).toContain('Could not load test case details.')
    expect(within(detailPanel).getByText('coredns-upstream-drop')).toBeVisible()
    expect(
      within(detailPanel).getByRole('button', { name: 'Copy test case' })
    ).toBeEnabled()

    await fireEvent.click(
      within(caseAlert).getByRole('button', { name: 'Retry' })
    )
    await waitFor(() => {
      expect(within(detailPanel).queryByRole('alert')).toBeNull()
    })

    // Select a step, fail getEvalStep on Refresh -> keep step detail visible with Retry!
    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    await fireEvent.click(
      within(checkoutRow).getByRole('button', {
        name: 'Expand checkout-500-spike, 3 steps',
      })
    )
    const stepRow = await waitFor(() => {
      const row = grid.querySelector(
        'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
      )
      expect(row).not.toBeNull()
      return row as HTMLElement
    })
    await fireEvent.click(stepRow)
    await waitFor(() => {
      expect(within(detailPanel).getByText('log store timed out')).toBeVisible()
    })

    getEvalStep.mockRejectedValueOnce(
      new Error('transient step refresh failure')
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    const stepAlert = await within(detailPanel).findByRole('alert')
    expect(stepAlert.textContent).toContain('Could not load step details.')
    expect(within(detailPanel).getByText('log store timed out')).toBeVisible()

    await fireEvent.click(
      within(stepAlert).getByRole('button', { name: 'Retry' })
    )
    await waitFor(() => {
      expect(within(detailPanel).queryByRole('alert')).toBeNull()
    })
    view.unmount()
  })

  it('drains batch hydration cleanly after rapid cancel + re-expand and hides time-range hint when 0 runs are imported', async () => {
    setTestUrl('/evals')
    listEvalRuns.mockResolvedValue([])
    const emptyView = renderWithContexts(EvalsWorkspace)
    expect(await screen.findByText('No evals found')).toBeVisible()
    expect(
      screen.getByText('Import an evaluation directory or file to get started.')
    ).toBeVisible()
    expect(screen.getByRole('status').textContent).not.toMatch(/time range/i)
    expect(
      screen.queryByRole('button', { name: /^Change time range/ })
    ).toBeNull()
    const timeRangeButton = document.querySelector(
      'button[aria-label^="Change time range"]'
    )
    expect(timeRangeButton).not.toBeNull()
    expect(timeRangeButton?.closest('[style*="display: none"]')).not.toBeNull()
    emptyView.unmount()

    // Rapid Expand all -> Collapse all (while 6 fetches remain mid-flight) -> immediate Expand all!
    setTestUrl('/evals/run-rapid')
    const baseRun = makeGpt5Detail()
    const templateCase = baseRun.cases[0]!
    const templateStep = templateCase.results[0]!.steps[0]!
    const manyCases: EvalCase[] = Array.from({ length: 8 }, (_, idx) => {
      const id = `rapid-case-${idx}`
      const resID = `rapid-res-${idx}`
      return {
        ...templateCase,
        id,
        sourceCaseID: id,
        ordinal: idx,
        name: `rapid-${idx}`,
        results: [
          {
            ...templateCase.results[0]!,
            id: resID,
            caseID: id,
            stepCount: 1,
            steps: [
              {
                ...templateStep,
                id: `${resID}-s1`,
                ordinal: 0,
                name: 'step_1',
              },
            ],
          },
        ],
      }
    })
    const rapidSummary: EvalRunSummary = {
      ...makeSummaryRuns()[0]!,
      id: 'run-rapid',
      name: 'rapid-run',
      caseCount: 8,
      resultCount: 8,
    }
    const rapidDetail: EvalRunDetail = {
      ...baseRun,
      ...rapidSummary,
      cases: manyCases,
    }

    listEvalRuns.mockResolvedValue([rapidSummary])
    getEvalRun.mockResolvedValue(stripRunToView(rapidDetail))

    let holdFirstBatch = true
    const heldResolvers: (() => void)[] = []
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string) => {
        if (caseID === 'rapid-case-0' || !holdFirstBatch) {
          return Promise.resolve(
            buildCaseDetailFromRuns([rapidDetail], runIDs, caseID)
          )
        }
        return new Promise<EvalCaseDetail>(resolve => {
          heldResolvers.push(() =>
            resolve(buildCaseDetailFromRuns([rapidDetail], runIDs, caseID))
          )
        })
      }
    )

    const rapidView = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'rapid-run test cases',
    })

    // First Expand all leaves 6 workers blocked on unresolved promises.
    await fireEvent.click(screen.getByRole('button', { name: 'Expand all' }))
    await waitFor(() => {
      expect(heldResolvers).toHaveLength(6)
    })

    // Collapse all while those 6 promises are still pending, then immediately switch mock & re-expand!
    await fireEvent.click(screen.getByRole('button', { name: 'Collapse all' }))
    holdFirstBatch = false
    await fireEvent.click(screen.getByRole('button', { name: 'Expand all' }))

    // Even before old resolvers finish, fresh batch generation spawns workers & hydrates rapid-case-7!
    await waitFor(() => {
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:rapid-case-7:step:rapid-res-7-s1"]'
        )
      ).not.toBeNull()
    })
    for (const done of heldResolvers) done()
    rapidView.unmount()
  })
})
