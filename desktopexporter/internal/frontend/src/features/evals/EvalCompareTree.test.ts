// @vitest-environment jsdom
import { tick } from 'svelte'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import EvalCompareTree from './EvalCompareTree.svelte'
import {
  compareRepeatRowID,
  compareRunRowID,
  compareStepRowID,
  defaultEvalRunColor,
} from './eval-compare'
import { resetEvalCollapseStoreForTests } from './eval-collapse-store'
import { clearEvalTelemetryCache } from './eval-telemetry-links'
import { renderWithContexts } from '@/test/render-helpers'
import type { SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
  EvalStepErrorFacets,
} from '@/types/eval-types'

const { getTraceSummary, getSpanTimings, getTraceLogSummaries, getSpanLogs } =
  vi.hoisted(() => ({
    getTraceSummary: vi.fn(),
    getSpanTimings: vi.fn(),
    getTraceLogSummaries: vi.fn(),
    getSpanLogs: vi.fn(),
  }))

vi.mock('@/services/telemetry-service', async importOriginal => {
  const actual =
    await importOriginal<typeof import('@/services/telemetry-service')>()
  return {
    ...actual,
    telemetryAPI: {
      ...actual.telemetryAPI,
      getTraceSummary,
      getSpanTimings,
      getTraceLogSummaries,
      getSpanLogs,
    },
  }
})

function headerNamesFromGrid(grid: HTMLElement): string[] {
  return within(grid)
    .getAllByRole('columnheader')
    .map(el => {
      const rulerBtn = el.querySelector<HTMLElement>(
        'button.eval-steps-ruler-btn'
      )
      if (rulerBtn) return rulerBtn.getAttribute('aria-label') ?? ''
      return el.textContent?.replace(/[↑↓]/g, '').trim() ?? ''
    })
}

const defaultTraceSummary: TraceSummary = {
  traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  hasRootSpan: true,
  rootSpan: { name: 'GET /eval', serviceName: 'api' },
  startTime: 1_700_000_000_000_000_000n,
  durationNs: 100_000_000n,
  spanCount: 2,
  errorCount: 0,
}

const defaultSpanTiming: SpanTiming = {
  traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  spanId: '1111111111111111',
  name: 'agent.run',
  serviceName: 'api',
  startTime: 1_700_000_000_000_000_000n,
  endTime: 1_700_000_000_050_000_000n,
  statusCodeValue: 1,
}

beforeEach(() => {
  resetEvalCollapseStoreForTests()
  clearEvalTelemetryCache()
  getTraceSummary.mockReset().mockResolvedValue(defaultTraceSummary)
  getSpanTimings.mockReset().mockResolvedValue([defaultSpanTiming])
  getTraceLogSummaries.mockReset().mockResolvedValue([])
  getSpanLogs.mockReset().mockResolvedValue([])
})

function makeGrade(overrides: Partial<EvalGrade> = {}): EvalGrade {
  return {
    id: 'g-1',
    sourceGradeID: null,
    name: 'reward',
    rawName: 'reward',
    grader: 'verifier',
    passed: true,
    score: 1,
    explanation: 'Matched expected root cause.',
    traceId: null,
    spanId: null,
    observedTimestamp: null,
    extras: null,
    ...overrides,
  }
}

function makeStep(overrides: Partial<EvalStep> = {}): EvalStep {
  return {
    id: 's-1',
    sourceStepID: null,
    ordinal: 0,
    kind: 'tool',
    name: 'lookup_order',
    status: 'ok',
    errorMessage: null,
    hasError: false,
    input: null,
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
    traceId: null,
    spanId: null,
    extras: null,
    ...overrides,
  }
}

function makeResult(overrides: Partial<EvalResult> = {}): EvalResult {
  return {
    id: 'res-1',
    caseID: 'c-1',
    sourceResultID: null,
    repeatIndex: null,
    ordinal: 0,
    status: 'ok',
    errorMessage: null,
    hasError: false,
    output: { kind: 'string', value: 'fixed pool exhaustion' },
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 1_200_000_000n,
    inputTokens: 800n,
    outputTokens: 200n,
    totalTokens: 1_000n,
    cost: 0.02,
    costCurrency: 'USD',
    traceId: '0123456789abcdef0123456789abcdef',
    spanId: '0123456789abcdef',
    extras: null,
    toolCallCount: 1,
    hasToolError: false,
    steps: [makeStep()],
    grades: [makeGrade()],
    ...overrides,
  }
}

function makeCase(overrides: Partial<EvalCase> = {}): EvalCase {
  return {
    id: 'c-1',
    sourceCaseID: null,
    ordinal: 0,
    name: 'checkout-500',
    input: { kind: 'string', value: 'Debug 500 error' },
    target: { kind: 'string', value: 'pool exhaustion' },
    metadata: null,
    hasError: false,
    toolCallCount: 1,
    hasToolError: false,
    results: [makeResult()],
    ...overrides,
  }
}

function makeRun(
  id: string,
  name: string,
  cases: EvalCase[],
  overrides: Partial<EvalRunDetail> = {}
): EvalRunDetail {
  return {
    id,
    dataset: 'orca-bench',
    name,
    source: 'harbor',
    sourceEvalID: null,
    model: 'gpt-5',
    agent: 'codex-cli',
    promptVariant: null,
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: 1_700_000_000_000_000_000n,
    endTime: 1_700_000_005_000_000_000n,
    duration: 5_000_000_000n,
    inputTokens: 1_000n,
    outputTokens: 500n,
    totalTokens: 1_500n,
    cost: 0.05,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: cases.length,
    resultCount: cases.length,
    repeatCount: null,
    passedCount: cases.length,
    failedCount: 0,
    hasPassRule: true,
    hasError: false,
    toolCallCount: 1,
    hasToolError: false,
    primaryMetric: { name: 'reward', meanScore: 0.9 },
    traceId: null,
    spanId: null,
    config: null,
    metadata: null,
    graders: ['reward', 'accuracy'],
    comparableRunIDs: [],
    cases,
    ...overrides,
  }
}

describe('EvalCompareTree', () => {
  beforeEach(() => {
    window.localStorage.clear()
  })

  it('shows the calm prompt when only base is checked', () => {
    const baseRun = makeRun('run-base', 'gpt-5', [makeCase()])
    const colors = new Map([['run-base', '#68a5d5']])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [],
      runColors: colors,
    })

    expect(
      screen.getByText(
        'Select another run on the left to compare against gpt-5'
      )
    ).toBeVisible()
    expect(screen.queryByRole('table')).not.toBeInTheDocument()
  })

  it('renders 6-column comparison outline tree with 3 levels, live run colours, real picker counts, and visible-case totals', async () => {
    const baseRun = makeRun('run-base', 'claude-sonnet-4.5', [
      makeCase({
        id: 'c-1',
        name: 'checkout-500-spike',
        ordinal: 0,
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'service',
              value: { kind: 'string', value: 'checkout-api' },
            },
          ],
        },
        toolCallCount: 2,
        results: [
          makeResult({
            id: 'r-b-1',
            caseID: 'c-1',
            duration: 1_000_000_000n,
            totalTokens: 1_000n,
            cost: 0.02,
            toolCallCount: 2,
            grades: [
              makeGrade({ name: 'reward', score: 1, passed: true }),
              makeGrade({
                id: 'g-b2',
                name: 'accuracy',
                score: 0.9,
                passed: true,
              }),
            ],
            steps: [],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'cart-timeout',
        ordinal: 1,
        metadata: null,
        toolCallCount: 1,
        results: [
          makeResult({
            id: 'r-b-2',
            caseID: 'c-2',
            duration: 2_000_000_000n,
            totalTokens: 2_000n,
            cost: 0.04,
            toolCallCount: 1,
            grades: [
              makeGrade({ id: 'g-b3', name: 'reward', score: 1, passed: true }),
            ],
            steps: [],
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'gpt-5 + desktop-viewer', [
      makeCase({
        id: 'c-1',
        name: 'checkout-500-spike',
        ordinal: 0,
        toolCallCount: 2,
        hasToolError: true,
        results: [
          makeResult({
            id: 'r-t-1',
            caseID: 'c-1',
            duration: 1_500_000_000n,
            totalTokens: 1_400n,
            cost: 0.03,
            toolCallCount: 2,
            hasToolError: true,
            grades: [
              makeGrade({
                id: 'g-t1',
                name: 'reward',
                score: 0,
                passed: false,
              }),
              makeGrade({
                id: 'g-t2',
                name: 'accuracy',
                score: 0.4,
                passed: false,
              }),
            ],
            steps: [
              makeStep({
                id: 's-m1',
                ordinal: 0,
                kind: 'model',
                name: 'gpt-5',
                duration: 400_000_000n,
                totalTokens: 900n,
                cost: 0.02,
                costCurrency: 'USD',
              }),
              makeStep({
                id: 's-t1',
                ordinal: 1,
                kind: 'tool',
                name: 'search_traces',
                hasError: true,
                errorMessage: 'timeout',
                duration: null,
              }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'cart-timeout',
        ordinal: 1,
        toolCallCount: 1,
        results: [
          makeResult({
            id: 'r-t-2',
            caseID: 'c-2',
            duration: 1_800_000_000n,
            totalTokens: 1_900n,
            cost: 0.04,
            toolCallCount: 1,
            grades: [
              makeGrade({ id: 'g-t3', name: 'reward', score: 1, passed: true }),
            ],
            steps: [],
          }),
        ],
      }),
    ])

    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#caace5'],
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: colors,
    })

    const header = screen.getByRole('region', { name: 'Evaluation comparison' })
    expect(within(header).getByText('orca-bench')).toBeVisible()
    expect(
      within(header).getByRole('group', { name: 'Regression navigation' })
    ).toHaveTextContent('[1/1 regressed]')
    expect(within(header).queryByText('[2 runs]')).not.toBeInTheDocument()
    expect(
      within(header).queryByRole('group', { name: 'Comparison filter' })
    ).not.toBeInTheDocument()
    expect(
      within(header).queryByRole('button', { name: /All/ })
    ).not.toBeInTheDocument()
    expect(
      within(header).queryByRole('button', { name: /Changed/ })
    ).not.toBeInTheDocument()
    expect(within(header).queryByText('Swap base')).not.toBeInTheDocument()
    expect(within(header).queryByText('Compare')).not.toBeInTheDocument()
    expect(
      within(header).queryByRole('group', { name: 'Tree disclosure' })
    ).toBeNull()
    expect(
      within(header).queryByRole('button', { name: 'Collapse all' })
    ).toBeNull()
    expect(
      within(header).queryByRole('button', { name: 'Expand all cases' })
    ).toBeNull()

    // Columns picker button does NOT show [5] count.
    const colsBtn = within(header).getByRole('button', { name: 'Columns' })
    expect(colsBtn.textContent?.trim()).toBe('')

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const defaultHeaders = headerNamesFromGrid(grid)
    expect(defaultHeaders).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Cost · USD',
    ])
    const stepsHeader = within(grid).getByRole('columnheader', {
      name: /steps/i,
    })
    expect(stepsHeader).toBeVisible()
    expect(
      within(stepsHeader).getByRole('button', { name: /steps/i })
    ).toBeVisible()

    // Toggle all optional metric columns on via Tree columns picker (Cost is already enabled by default).
    await fireEvent.click(colsBtn)
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    const serviceLabel = within(picker)
      .getByRole('checkbox', { name: 'test case metadata: service' })
      .closest('label')!
    expect(serviceLabel.textContent).toContain('1')
    const accuracyLabel = within(picker)
      .getByRole('checkbox', { name: 'graders: accuracy' })
      .closest('label')!
    expect(accuracyLabel.textContent).toContain('1')

    expect(
      within(picker).getByRole('checkbox', { name: 'run fields: Cost' })
    ).toBeChecked()
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'cross-run: Pass^k' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Tool calls' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Tokens' })
    )
    await fireEvent.click(colsBtn)

    const columnHeaders = headerNamesFromGrid(grid)
    expect(columnHeaders).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Pass^k',
      'Duration',
      'Tool calls',
      'Tokens',
      'Cost · USD',
    ])

    // Depth 0 rows keep base run identity colour in left gutter (never green/red/yellow), while failed cells carry error tints.
    const regressedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-1"]'
    )!
    expect(regressedRow).not.toBeNull()
    expect(regressedRow.textContent).toContain('-1.00 (Regressed)')
    expect(regressedRow.textContent).toContain('2.50 s')
    expect(regressedRow.textContent).toContain('2.4k')
    expect(regressedRow.textContent).toContain('$0.0500')
    expect(regressedRow.querySelectorAll('td')[5]?.textContent?.trim()).toBe(
      '4'
    )
    expect(regressedRow.querySelectorAll('td')[5]).toHaveClass('text-error')
    expect(
      regressedRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#68a5d5')
    expect(
      regressedRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-error)')

    const unchangedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-2"]'
    )!
    expect(unchangedRow.textContent).toContain('0.00 (Both pass)')
    expect(
      unchangedRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#68a5d5')
    expect(
      unchangedRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--eval-pass-color)')
    expect(
      unchangedRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-accent)')

    // Passing run keeps solid run-colour .gutter__dot without an error halo.
    const baseChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-base"]'
    )!
    expect(baseChildRow).not.toBeNull()
    expect(within(baseChildRow as HTMLElement).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(baseChildRow.textContent).not.toContain('base · ')
    expect(
      baseChildRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#68a5d5')
    expect(baseChildRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(
      baseChildRow.querySelector('.eval-compare-run-error-halo')
    ).toBeNull()

    // Failed run child row keeps its identifying run-colour .gutter__dot while tinting the failed grader score cell and failed StepsBarcode ticks.
    const targetChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-target"]'
    )!
    expect(
      targetChildRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#caace5')
    expect(targetChildRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(
      targetChildRow.querySelector('.eval-grader-cell--fail')
    ).not.toBeNull()
    expect(baseChildRow.querySelector('.eval-grader-cell--fail')).toBeNull()
    expect(
      targetChildRow.querySelector('.eval-compare-run-error-halo')
    ).toBeNull()
    const targetBarcode = targetChildRow.querySelector('.seg-track')!
    expect(targetBarcode.getAttribute('style')).toContain('#caace5')
    const targetPills = [...targetBarcode.querySelectorAll('button.seg-pill')]
    expect(targetPills.length).toBeGreaterThan(0)
    expect(
      targetPills.some(pill => !pill.classList.contains('seg-pill--err'))
    ).toBe(true)
    expect(
      targetPills.some(pill => pill.classList.contains('seg-pill--err'))
    ).toBe(true)
    const stepToggle = within(targetChildRow as HTMLElement).getByRole(
      'button',
      { name: 'Expand gpt-5 + desktop-viewer, 2 steps' }
    )
    await fireEvent.click(stepToggle)

    const modelStepRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-target:res:r-t-1:step:s-m1"]'
    )!
    const toolStepRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-target:res:r-t-1:step:s-t1"]'
    )!
    expect(modelStepRow).not.toBeNull()
    expect(toolStepRow).not.toBeNull()
    expect(modelStepRow.querySelector('.gutter__dot--leaf')).not.toBeNull()
    expect(toolStepRow.querySelector('.gutter__dot--leaf')).not.toBeNull()
    const modelIcon = within(modelStepRow as HTMLElement).getByRole('img', {
      name: 'model step',
    })
    const toolIcon = within(toolStepRow as HTMLElement).getByRole('img', {
      name: 'tool step, failed',
    })
    expect(modelIcon).toHaveAttribute('data-step-kind', 'model')
    expect(modelIcon.getAttribute('style')).toContain('var(--color-muted)')
    expect(toolIcon).toHaveAttribute('data-step-kind', 'tool')
    expect(toolIcon.getAttribute('style')).toContain('var(--color-error)')
    expect(
      modelStepRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#caace5')
    expect(
      toolStepRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('var(--color-error)')
    expect(modelStepRow.textContent).not.toContain('model')
    expect(toolStepRow.textContent).not.toContain('tool')
    // Leading empty columns (Steps, reward, Pass^k) collapse cleanly via colspan on cell 0, while populated right metrics keep exact columns.
    const modelTds = [...modelStepRow.querySelectorAll('td')]
    const toolTds = [...toolStepRow.querySelectorAll('td')]
    expect(modelTds[0]).toHaveAttribute('colspan', '4')
    expect(modelTds[1]?.textContent?.trim()).toBe('400.0 ms')
    expect(modelTds[2]?.textContent?.trim()).toBe('')
    expect(modelTds[3]?.textContent?.trim()).toBe('900')
    expect(modelTds[4]?.textContent?.trim()).toBe('$0.0200')
    expect(toolTds[0]).toHaveAttribute('colspan', '5')
    expect(toolTds[1]?.textContent?.trim()).toBe('1')
    expect(toolTds[1]).toHaveClass('text-error')
    expect(toolTds[2]?.textContent?.trim()).toBe('')
    expect(toolTds[3]?.textContent?.trim()).toBe('')

    // Sticky table tfoot and PaneHeader case-count badge are omitted cleanly.
    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(grid.querySelector('tfoot')).toBeNull()
    expect(screen.queryByLabelText(/test cases/i)).toBeNull()
  })

  it('renders 3+ runs with [P/N pass], ASCII min to max ranges, and summed Depth 0 totals when optional columns are enabled', async () => {
    const baseRun = makeRun('run-a', 'sonnet', [
      makeCase({
        id: 'c-1',
        name: 'scored-only',
        results: [
          makeResult({
            id: 'r-a',
            grades: [makeGrade({ name: 'reward', score: 0.2, passed: null })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'all-pass-case',
        results: [
          makeResult({
            id: 'r-a2',
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
          }),
        ],
      }),
    ])
    const runB = makeRun('run-b', 'gpt-5', [
      makeCase({
        id: 'c-1',
        name: 'scored-only',
        results: [
          makeResult({
            id: 'r-b',
            grades: [makeGrade({ name: 'reward', score: 0.8, passed: null })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'all-pass-case',
        results: [
          makeResult({
            id: 'r-b2',
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
          }),
        ],
      }),
    ])
    const runC = makeRun('run-c', 'flash', [
      makeCase({
        id: 'c-1',
        name: 'scored-only',
        results: [
          makeResult({
            id: 'r-c',
            grades: [makeGrade({ name: 'reward', score: 0.9, passed: null })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'all-pass-case',
        results: [
          makeResult({
            id: 'r-c2',
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
          }),
        ],
      }),
    ])

    const colors = new Map([
      ['run-a', '#68a5d5'],
      ['run-b', '#caace5'],
      ['run-c', '#7bc6c4'],
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [runB, runC],
      runColors: colors,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const colsBtn = screen.getByRole('button', { name: 'Columns' })
    await fireEvent.click(colsBtn)
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    for (const label of [
      'cross-run: Pass^k',
      'run fields: Duration',
      'run fields: Tool calls',
      'run fields: Tokens',
    ]) {
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: label })
      )
    }
    await fireEvent.click(colsBtn)

    const c1Row = grid.querySelector('tr[data-eval-compare-row-id="case:c-1"]')!
    const c2Row = grid.querySelector('tr[data-eval-compare-row-id="case:c-2"]')!

    expect(c1Row.textContent).toContain('0.20 to 0.90')
    expect(c1Row.textContent).not.toContain('–')
    expect(c2Row.textContent).toContain('3/3 pass')
    expect(c2Row.textContent).not.toContain('[3/3 pass]')

    // Columns: [Test case (0), Steps (1), rca_accuracy (2), Pass^k (3), Duration (4), Tool calls (5), Tokens (6), Cost (7)]
    const c1Cells = c1Row.querySelectorAll('td')
    expect(c1Cells[1]?.textContent?.trim()).toBe('3')
    expect(c1Cells[2]?.textContent?.trim()).toBe('0.20 to 0.90')
    expect(c1Cells[3]?.textContent?.trim()).toBe('')
    expect(c1Cells[4]?.textContent?.trim()).toBe('3.60 s')
    expect(c1Cells[5]?.textContent?.trim()).toBe('3')
    expect(c1Cells[6]?.textContent?.trim()).toBe('3.0k')
    expect(c1Cells[7]?.textContent?.trim()).toBe('$0.0600')

    expect(c2Row.textContent).toContain('100.0% (3/3)')
    expect(c2Row.textContent).toContain('100.0%')

    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(screen.queryByLabelText(/test cases/i)).toBeNull()
  })

  it('keeps stored run names verbatim with subtle trailing model qualifiers and aligns sourceCaseID without [0 to 0 pass]', () => {
    const baseRun = makeRun(
      'run-a',
      '2026-05-05__04-10-26',
      [
        makeCase({
          id: 'uuid-a-1',
          sourceCaseID: 'orca-bench/task-1',
          name: 'task-1',
          results: [
            makeResult({
              id: 'r-a',
              caseID: 'uuid-a-1',
              grades: [
                makeGrade({
                  id: 'ga-1',
                  name: 'rca_accuracy',
                  score: 1,
                  passed: null,
                }),
                makeGrade({
                  id: 'ga-2',
                  name: 'reward',
                  score: 1,
                  passed: true,
                }),
              ],
              steps: [],
            }),
          ],
        }),
      ],
      {
        model: 'anthropic-claude-4.6-sonnet',
        graders: ['rca_accuracy', 'reward'],
      }
    )

    const emptyView = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [],
      runColors: new Map([['run-a', '#68a5d5']]),
    })
    expect(
      screen.getByText(
        'Select another run on the left to compare against 2026-05-05__04-10-26'
      )
    ).toBeVisible()
    emptyView.unmount()

    const dupRun = makeRun(
      'run-b',
      '2026-05-06__05-20-30',
      [
        makeCase({
          id: 'uuid-b-1',
          sourceCaseID: 'orca-bench/task-1',
          name: 'task-1',
          results: [
            makeResult({
              id: 'r-b',
              caseID: 'uuid-b-1',
              grades: [
                makeGrade({
                  id: 'gb-1',
                  name: 'rca_accuracy',
                  score: 0,
                  passed: null,
                }),
                makeGrade({
                  id: 'gb-2',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
              steps: [],
            }),
          ],
        }),
      ],
      {
        model: 'anthropic-claude-4.6-sonnet',
        graders: ['rca_accuracy', 'reward'],
      }
    )

    const sameNameRun = makeRun(
      'run-c',
      'gpt-5',
      [
        makeCase({
          id: 'uuid-c-1',
          sourceCaseID: 'orca-bench/task-1',
          name: 'task-1',
          results: [
            makeResult({
              id: 'r-c',
              caseID: 'uuid-c-1',
              grades: [
                makeGrade({
                  id: 'gc-1',
                  name: 'rca_accuracy',
                  score: 0.5,
                  passed: null,
                }),
                makeGrade({
                  id: 'gc-2',
                  name: 'reward',
                  score: 1,
                  passed: true,
                }),
              ],
              steps: [],
            }),
          ],
        }),
      ],
      {
        model: 'gpt-5',
        graders: ['rca_accuracy', 'reward'],
      }
    )

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [dupRun, sameNameRun],
      runColors: new Map([
        ['run-a', '#68a5d5'],
        ['run-b', '#caace5'],
        ['run-c', '#7bc6c4'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const rows = grid.querySelectorAll('tr[data-eval-compare-row-id^="case:"]')
    expect(rows).toHaveLength(1)

    const baseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:uuid-a-1:run-a"]'
    ) as HTMLElement
    const baseName = within(baseRow).getByText('2026-05-05__04-10-26')
    const baseModel = within(baseRow).getByText('· anthropic-claude-4.6-sonnet')
    const baseMarker = within(baseRow).getByText('· base')
    expect(baseRow).toHaveAttribute('aria-level', '2')
    expect(baseRow).toHaveAttribute('aria-posinset', '1')
    expect(baseRow).toHaveAttribute('aria-setsize', '3')
    expect(baseName).toHaveClass(
      'min-w-0',
      'truncate',
      'eval-compare-tree__run-label'
    )
    expect(baseModel).toHaveClass('eval-compare-tree__model')
    expect(baseModel).not.toHaveClass('shrink-0')
    expect(baseMarker).toHaveClass('shrink-0', 'text-secondary')
    expect(
      Boolean(
        baseName.compareDocumentPosition(baseModel) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        baseModel.compareDocumentPosition(baseMarker) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)

    const dupRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:uuid-a-1:run-b"]'
    ) as HTMLElement
    expect(within(dupRow).getByText('2026-05-06__05-20-30')).toBeVisible()
    expect(
      within(dupRow).getByText('· anthropic-claude-4.6-sonnet')
    ).toBeVisible()
    expect(within(dupRow).queryByText('· base')).toBeNull()

    const sameRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:uuid-a-1:run-c"]'
    ) as HTMLElement
    expect(within(sameRow).getByText('gpt-5')).toBeVisible()
    expect(within(sameRow).queryByText('· gpt-5')).toBeNull()

    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(screen.queryByLabelText(/test cases/i)).toBeNull()
  })

  it('shows unhydrated stepCount chevrons on Depth-1 runs and requests lazy step hydration with that run case ID', async () => {
    const baseRun = makeRun('run-base', 'sonnet', [
      makeCase({
        id: 'uuid-base-1',
        sourceCaseID: 'orca-bench/task-1',
        name: 'task-1',
        results: [
          makeResult({
            id: 'r-b',
            caseID: 'uuid-base-1',
            stepCount: 4,
            steps: [],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'deepseek', [
      makeCase({
        id: 'uuid-target-1',
        sourceCaseID: 'orca-bench/task-1',
        name: 'task-1',
        results: [
          makeResult({
            id: 'r-t',
            caseID: 'uuid-target-1',
            stepCount: 7,
            steps: [],
          }),
        ],
      }),
    ])
    const onRequestCaseSteps = vi.fn()
    const onExpandAllSteps = vi.fn()

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
      onRequestCaseSteps,
      onExpandAllSteps,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(screen.queryByRole('group', { name: 'Tree disclosure' })).toBeNull()

    // Collapse then re-expand the case row directly; expanding Level 1 per-run rows does not trigger step hydration.
    const caseRow = grid.querySelector(
      'tr[data-eval-compare-row-id^="case:"]'
    ) as HTMLElement
    await fireEvent.click(
      within(caseRow).getByRole('button', { name: 'Collapse task-1, 2 runs' })
    )
    expect(
      grid.querySelector(
        'tr[data-eval-compare-row-id="run:uuid-base-1:run-target"]'
      )
    ).toBeNull()

    await fireEvent.click(
      within(caseRow).getByRole('button', { name: 'Expand task-1, 2 runs' })
    )
    expect(onExpandAllSteps).not.toHaveBeenCalled()
    expect(onRequestCaseSteps).not.toHaveBeenCalled()
    expect(
      grid.querySelector(
        'tr[data-eval-compare-row-id="run:uuid-base-1:run-base"]'
      )
    ).not.toBeNull()
    expect(
      grid.querySelector(
        'tr[data-eval-compare-row-id="run:uuid-base-1:run-target"]'
      )
    ).not.toBeNull()
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(0)

    const targetRowAfterExpand = grid.querySelector(
      'tr[data-eval-compare-row-id="run:uuid-base-1:run-target"]'
    )!
    const stepToggle = within(targetRowAfterExpand as HTMLElement).getByRole(
      'button',
      { name: 'Expand deepseek, 7 steps' }
    )
    await fireEvent.click(stepToggle)
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      'run-target',
      'uuid-target-1'
    )
  })

  it('filters multi-run comparisons with the non-overlapping Outcomes popover, emits step jumps on barcode pill clicks, and expands/collapses nested step branches', async () => {
    const nestedSteps: EvalStep[] = [
      makeStep({
        id: 'm-root',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 2,
        kind: 'model',
        name: 'glm-5',
      }),
      makeStep({
        id: 't-bash',
        ordinal: 1,
        parentStepID: 'm-root',
        depth: 1,
        childCount: 1,
        kind: 'tool',
        name: 'bash_command',
        hasError: true,
        errorMessage: 'permission denied',
      }),
      makeStep({
        id: 'o-out',
        ordinal: 2,
        parentStepID: 't-bash',
        depth: 2,
        childCount: 0,
        kind: 'observation',
        name: null,
      }),
      makeStep({
        id: 't-read',
        ordinal: 3,
        parentStepID: 'm-root',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'read_file',
      }),
    ]

    const caseFixture = (
      id: string,
      passed: boolean,
      toolCount: number,
      stepCount: number,
      steps: EvalStep[] = []
    ) =>
      makeCase({
        id,
        sourceCaseID: id,
        name: id,
        toolCallCount: toolCount,
        hasToolError: !passed,
        results: [
          makeResult({
            id: `r-${id}`,
            caseID: id,
            toolCallCount: toolCount,
            hasToolError: !passed,
            stepCount,
            steps,
            grades: [
              makeGrade({ name: 'reward', score: passed ? 1 : 0, passed }),
            ],
          }),
        ],
      })

    const baseRun = makeRun('run-1', 'sonnet', [
      caseFixture('c-regressed', true, 45, 61),
      caseFixture('c-improved', false, 50, 70),
      caseFixture('c-all-fail', false, 80, 120),
      caseFixture('c-all-pass', true, 30, 50),
    ])
    const candA = makeRun('run-2', 'gpt-5-run', [
      caseFixture('c-regressed', false, 116, 190, nestedSteps),
      caseFixture('c-improved', true, 60, 80),
      caseFixture('c-all-fail', false, 90, 130),
      caseFixture('c-all-pass', true, 35, 55),
    ])
    const candB = makeRun('run-3', 'glm-5', [
      caseFixture('c-regressed', true, 70, 95),
      caseFixture('c-improved', false, 55, 75),
      caseFixture('c-all-fail', false, 100, 140),
      caseFixture('c-all-pass', true, 40, 60),
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candA, candB],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#bcd943'],
        ['run-3', '#edb667'],
      ]),
    })

    const outcomesBtn = screen.getByRole('button', { name: 'Outcomes' })
    await fireEvent.click(outcomesBtn)
    const popover = screen.getByRole('group', { name: 'Outcomes options' })
    expect(within(popover).getByText('Outcomes')).toBeVisible()
    expect(
      within(popover).getByRole('button', { name: 'Outcome Regressed [1]' })
        .textContent
    ).toContain('[1]')
    expect(
      within(popover).getByRole('button', { name: 'Outcome Improved [1]' })
        .textContent
    ).toContain('[1]')
    expect(
      within(popover).getByRole('button', { name: 'Outcome All failed [1]' })
        .textContent
    ).toContain('[1]')
    expect(
      within(popover).getByRole('button', { name: 'Outcome All passed [1]' })
        .textContent
    ).toContain('[1]')

    expect(within(popover).queryByRole('button', { name: 'Apply' })).toBeNull()
    const clearBtn = within(popover).getByRole('button', {
      name: 'Clear outcomes filter',
    })
    expect(clearBtn).toBeDisabled()

    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Outcome Regressed [1]' })
    )
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Outcome Improved [1]' })
    )

    expect(clearBtn).not.toBeDisabled()
    expect(outcomesBtn.textContent).toContain('[2]')
    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:c-regressed"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:c-improved"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:c-all-pass"]')
    ).toBeNull()

    // Clear resets all outcomes immediately and returns focus to trigger cleanly.
    await fireEvent.click(clearBtn)
    expect(outcomesBtn.textContent).not.toContain('[2]')
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:c-all-pass"]')
    ).not.toBeNull()

    // Re-filter for downstream Steps pill test
    await fireEvent.click(outcomesBtn)
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Outcome Regressed [1]' })
    )
    await fireEvent.click(outcomesBtn)

    // Click Depth-1 Phase capsules -> expands run-2 and selects corresponding turns
    const run2Row = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-regressed:run-2"]'
    ) as HTMLElement
    const firstPill = run2Row.querySelector('button.seg-pill') as HTMLElement
    await fireEvent.pointerEnter(firstPill)
    expect(
      document.querySelector('.madoromi-tooltip')?.getAttribute('data-open')
    ).toBe('true')
    const errorPill = run2Row.querySelector(
      'button.seg-pill--err'
    ) as HTMLElement
    expect(errorPill).not.toBeNull()
    await fireEvent.click(errorPill)
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(4)

    const failedToolRow = grid.querySelector(
      'tr[data-eval-compare-row-id$=":step:t-bash"]'
    ) as HTMLElement
    expect(failedToolRow).toHaveAttribute('aria-selected', 'true')
    const rootModelRow = grid.querySelector(
      'tr[data-eval-compare-row-id$=":step:m-root"]'
    ) as HTMLElement
    const leafToolRow = grid.querySelector(
      'tr[data-eval-compare-row-id$=":step:t-read"]'
    ) as HTMLElement
    const obsRow = grid.querySelector(
      'tr[data-eval-compare-row-id$=":step:o-out"]'
    ) as HTMLElement
    expect(
      rootModelRow
        .querySelector('.gutter__dot--hub .tree-child-count')
        ?.textContent?.trim()
    ).toBe('2')
    expect(rootModelRow.querySelector('.gutter__count')).toBeNull()
    expect(leafToolRow.querySelector('.tree-child-count')).toBeNull()
    expect(leafToolRow.querySelector('.gutter__dot--leaf')).not.toBeNull()
    expect(
      within(obsRow).getByRole('img', { name: 'observation step' })
    ).toHaveAttribute('data-step-kind', 'observation')

    await fireEvent.click(
      within(rootModelRow).getByRole('button', {
        name: 'Collapse glm-5, 2 steps',
      })
    )
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(1)

    await fireEvent.click(
      within(rootModelRow).getByRole('button', {
        name: 'Expand glm-5, 2 steps',
      })
    )
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(4)

    // Clear restores all 4 cases immediately and closes the popover
    await fireEvent.click(outcomesBtn)
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Clear outcomes filter' })
    )
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:c-all-pass"]')
    ).not.toBeNull()
  })

  it('surfaces compareErrors with Retry and Uncheck actions, filters by matched when searching, and supports tree keyboard nav with tabindex="0"', async () => {
    const baseRun = makeRun('run:base', 'sonnet', [
      makeCase({
        id: 'suite:case:1',
        name: 'matched-case',
        matched: true,
        results: [
          makeResult({
            id: 'res:1',
            caseID: 'suite:case:1',
            steps: [
              makeStep({
                id: 'step:1',
                ordinal: 0,
                kind: 'tool',
                name: 'grep',
              }),
            ],
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
      makeCase({
        id: 'suite:case:2',
        name: 'unmatched-case',
        matched: false,
        results: [
          makeResult({
            id: 'res:2',
            caseID: 'suite:case:2',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run:target', 'gpt-5', [
      makeCase({
        id: 'suite:case:1',
        name: 'matched-case',
        matched: true,
        results: [
          makeResult({
            id: 'res:t1',
            caseID: 'suite:case:1',
            steps: [
              makeStep({
                id: 'step:t1',
                ordinal: 0,
                kind: 'tool',
                name: 'cat',
              }),
            ],
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
      makeCase({
        id: 'suite:case:2',
        name: 'unmatched-case',
        matched: false,
      }),
    ])
    const onRetryCompareRun = vi.fn()
    const onRemoveCompareRun = vi.fn()

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run:base', '#68a5d5'],
        ['run:target', '#bcd943'],
      ]),
      hasActiveSearch: true,
      compareErrors: [
        {
          runID: 'run:failed',
          label: 'broken-run',
          error: 'Could not load compared evaluation run.',
        },
      ],
      onRetryCompareRun,
      onRemoveCompareRun,
    })

    const alert = screen.getByRole('alert')
    expect(alert.textContent).toContain(
      'broken-run: Could not load compared evaluation run.'
    )
    await fireEvent.click(
      within(alert).getByRole('button', { name: 'Retry broken-run' })
    )
    expect(onRetryCompareRun).toHaveBeenCalledWith('run:failed')
    await fireEvent.click(
      within(alert).getByRole('button', { name: 'Uncheck broken-run' })
    )
    expect(onRemoveCompareRun).toHaveBeenCalledWith('run:failed')

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:suite%3Acase%3A1"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:suite%3Acase%3A2"]')
    ).toBeNull()

    // Expand via ArrowRight, step via ArrowRight into run child, expand run steps, select child step, then collapse via tree toggle.
    const caseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:suite%3Acase%3A1"]'
    ) as HTMLElement
    expect(caseRow).toHaveAttribute('aria-level', '1')
    expect(caseRow).toHaveAttribute('aria-posinset', '1')
    expect(caseRow).toHaveAttribute('aria-setsize', '1')
    expect(caseRow).toHaveAttribute('aria-expanded', 'true')
    expect(caseRow).toHaveAttribute('tabindex', '0')

    // ArrowLeft collapses case row cleanly.
    caseRow.focus()
    await fireEvent.keyDown(caseRow, { key: 'ArrowLeft' })
    expect(caseRow).toHaveAttribute('aria-expanded', 'false')

    // ArrowRight re-expands case row.
    await fireEvent.keyDown(caseRow, { key: 'ArrowRight' })
    expect(caseRow).toHaveAttribute('aria-level', '1')
    expect(caseRow).toHaveAttribute('aria-posinset', '1')
    expect(caseRow).toHaveAttribute('aria-setsize', '1')
    expect(caseRow).toHaveAttribute('aria-expanded', 'true')

    const targetRunRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:suite%3Acase%3A1:run%3Atarget"]'
    ) as HTMLElement
    await fireEvent.click(targetRunRow)
    expect(targetRunRow).toHaveAttribute('aria-expanded', 'false')
    targetRunRow.focus()
    await fireEvent.keyDown(targetRunRow, { key: 'ArrowRight' })
    expect(targetRunRow).toHaveAttribute('aria-expanded', 'true')

    const stepRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:suite%3Acase%3A1:run%3Atarget:res:res%3At1:step:step%3At1"]'
    ) as HTMLElement
    await fireEvent.click(stepRow)
    expect(stepRow).toHaveAttribute('tabindex', '0')

    // ArrowLeft on leaf step moves selection & focus up to parent run row; collapsing keeps tabindex="0" on visible ancestor!
    stepRow.focus()
    await fireEvent.keyDown(stepRow, { key: 'ArrowLeft' })
    expect(targetRunRow).toHaveAttribute('tabindex', '0')
    expect(targetRunRow).toHaveFocus()

    await fireEvent.keyDown(caseRow, { key: 'ArrowLeft' })
    expect(caseRow).toHaveAttribute('aria-expanded', 'false')
    expect(
      grid.querySelectorAll('tr[data-selectable-row][tabindex="0"]')
    ).toHaveLength(1)

    // ArrowDown and ArrowUp move both selection and focus consistently with ArrowLeft/ArrowRight.
    await fireEvent.keyDown(caseRow, { key: 'ArrowRight' })
    expect(caseRow).toHaveAttribute('aria-expanded', 'true')
    const baseRunRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:suite%3Acase%3A1:run%3Abase"]'
    ) as HTMLElement
    caseRow.focus()
    await fireEvent.keyDown(caseRow, { key: 'ArrowDown' })
    expect(baseRunRow).toHaveAttribute('aria-selected', 'true')
    expect(baseRunRow).toHaveAttribute('tabindex', '0')
    expect(baseRunRow).toHaveFocus()
    await fireEvent.keyDown(baseRunRow, { key: 'ArrowUp' })
    expect(caseRow).toHaveAttribute('aria-selected', 'true')
    expect(caseRow).toHaveAttribute('tabindex', '0')
    expect(caseRow).toHaveFocus()
  })

  it('renders custom fallback icons for unknown step kinds and keeps clean stored step names in Compare tree', async () => {
    const baseRun = makeRun('run-1', 'sonnet', [
      makeCase({
        id: 'c-custom',
        name: 'c-custom',
        results: [
          makeResult({
            id: 'r-1',
            caseID: 'c-custom',
            steps: [
              makeStep({
                id: 'st-custom',
                ordinal: 0,
                parentStepID: null,
                depth: 0,
                childCount: 0,
                kind: 'checkpoint',
                name: 'save_state',
                hasError: false,
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-2', 'gpt-5', [
      makeCase({
        id: 'c-custom',
        name: 'c-custom',
        results: [makeResult({ id: 'r-2', caseID: 'c-custom', steps: [] })],
      }),
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#bcd943'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const run1Row = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-custom:run-1"]'
    ) as HTMLElement
    expect(run1Row.querySelector('.gutter__dot')).not.toBeNull()
    await fireEvent.click(
      within(run1Row).getByRole('button', { name: 'Expand sonnet, 1 step' })
    )

    const customRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-custom:run-1:res:r-1:step:st-custom"]'
    ) as HTMLElement
    expect(customRow).not.toBeNull()
    expect(customRow.querySelector('.gutter__dot--leaf')).not.toBeNull()
    expect(customRow.querySelector('.gutter')?.getAttribute('style')).toContain(
      '#68a5d5'
    )
    const icon = within(customRow).getByRole('img', {
      name: 'checkpoint step',
    })
    expect(icon).toHaveAttribute('data-step-kind', 'unknown')
    expect(icon.getAttribute('style')).toContain('var(--color-muted)')
    expect(customRow.textContent).toContain('save_state')
    expect(customRow.textContent).not.toContain('checkpoint')
  })

  it('keeps identifying run-colour dots on failed run rows without halo outlines even on improved cases or empty runColors while tinting failed score cells', () => {
    const baseRun = makeRun(
      'run-base',
      'sonnet',
      [
        makeCase({
          id: 'c-improved',
          name: 'improved-case',
          hasError: true,
          results: [
            makeResult({
              id: 'r-b-1',
              caseID: 'c-improved',
              status: 'error',
              hasError: true,
              grades: [
                makeGrade({ name: 'accuracy', score: 0.5, passed: null }),
              ],
              steps: [
                makeStep({
                  id: 's-b-ok',
                  ordinal: 0,
                  kind: 'model',
                  name: 'sonnet',
                  hasError: false,
                }),
                makeStep({
                  id: 's-b-err',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'lookup',
                  hasError: true,
                }),
              ],
            }),
          ],
        }),
      ],
      { graders: ['accuracy'] }
    )
    const targetRun = makeRun(
      'run-target',
      'gpt-5',
      [
        makeCase({
          id: 'c-improved',
          name: 'improved-case',
          hasError: false,
          results: [
            makeResult({
              id: 'r-t-1',
              caseID: 'c-improved',
              status: 'passed',
              hasError: false,
              grades: [makeGrade({ name: 'accuracy', score: 1, passed: true })],
              steps: [],
            }),
          ],
        }),
      ],
      { graders: ['accuracy'] }
    )

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map(),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const caseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-improved"]'
    )!
    const defaultBaseColor = defaultEvalRunColor(
      'run-base',
      'madoromi-aki-yoru',
      baseRun.model
    )
    expect(caseRow.querySelector('.gutter')?.getAttribute('style')).toContain(
      defaultBaseColor
    )
    expect(
      caseRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-error)')
    expect(
      caseRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-accent)')

    const failedBaseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-improved:run-base"]'
    )!
    expect(
      failedBaseRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain(defaultBaseColor)
    expect(failedBaseRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(
      failedBaseRow.querySelector('.eval-grader-cell--fail')
    ).not.toBeNull()
    expect(caseRow.querySelector('.eval-grader-cell--fail')).toBeNull()
    expect(
      failedBaseRow.querySelector('.eval-compare-run-error-halo')
    ).toBeNull()
    const barcode = failedBaseRow.querySelector('.seg-track')!
    expect(barcode.getAttribute('style')).toContain(defaultBaseColor)
    expect(barcode.getAttribute('style')).not.toContain('var(--color-error)')
    const pills = [...barcode.querySelectorAll('button.seg-pill')]
    expect(pills.length).toBeGreaterThan(0)
    expect(pills.some(pill => !pill.classList.contains('seg-pill--err'))).toBe(
      true
    )
    expect(pills.some(pill => pill.classList.contains('seg-pill--err'))).toBe(
      true
    )

    const passingTargetRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-improved:run-target"]'
    )!
    expect(
      passingTargetRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain(
      defaultEvalRunColor('run-target', 'madoromi-aki-yoru', targetRun.model)
    )
    expect(passingTargetRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(
      passingTargetRow.querySelector('.eval-compare-run-error-halo')
    ).toBeNull()
  })

  it('renders semantic .eval-dot markers on fail and improved grader cells, keeps child text calm, and omits (Fail) when grade.passed is null', () => {
    const baseRun = makeRun(
      'run-base',
      'sonnet',
      [
        makeCase({
          id: 'c-scored-err',
          name: 'scored-err-case',
          hasError: false,
          results: [
            makeResult({
              id: 'r-b-1',
              caseID: 'c-scored-err',
              hasError: false,
              grades: [
                makeGrade({ name: 'accuracy', score: 0.85, passed: true }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-both-pass',
          name: 'both-pass-case',
          hasError: false,
          results: [
            makeResult({
              id: 'r-b-2',
              caseID: 'c-both-pass',
              hasError: false,
              grades: [makeGrade({ name: 'accuracy', score: 1, passed: true })],
            }),
          ],
        }),
      ],
      { graders: ['accuracy'] }
    )

    const targetRun = makeRun(
      'run-target',
      'gpt-5',
      [
        makeCase({
          id: 'c-scored-err',
          name: 'scored-err-case',
          hasError: true,
          results: [
            makeResult({
              id: 'r-t-1',
              caseID: 'c-scored-err',
              status: 'error',
              hasError: true,
              grades: [
                makeGrade({ name: 'accuracy', score: 0.25, passed: null }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-both-pass',
          name: 'both-pass-case',
          hasError: false,
          results: [
            makeResult({
              id: 'r-t-2',
              caseID: 'c-both-pass',
              hasError: false,
              grades: [makeGrade({ name: 'accuracy', score: 1, passed: true })],
            }),
          ],
        }),
      ],
      { graders: ['accuracy'] }
    )

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    // Semantic dots render only on fail/improved grader cells. Default passing cells have zero .eval-dot elements.
    expect(
      grid.querySelectorAll('.eval-grader-cell .eval-dot--fail')
    ).toHaveLength(2)
    expect(
      grid.querySelectorAll('.eval-grader-cell .eval-dot--improved')
    ).toHaveLength(0)

    const caseErrRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-scored-err"]'
    ) as HTMLElement
    const caseGraderCell = caseErrRow.querySelector(
      '.eval-grader-cell'
    ) as HTMLElement
    expect(caseGraderCell.textContent?.trim()).toBe('-0.60 (Regressed)')
    expect(
      caseGraderCell
        .querySelector('.eval-grader-cell__qual')
        ?.textContent?.trim()
    ).toBe('(Regressed)')

    const baseChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-scored-err:run-base"]'
    ) as HTMLElement
    const baseGraderCell = baseChildRow.querySelector(
      '.eval-grader-cell'
    ) as HTMLElement
    expect(baseGraderCell.textContent?.trim()).toBe('0.85 (Pass)')
    expect(
      baseGraderCell
        .querySelector('.eval-grader-cell__qual')
        ?.textContent?.trim()
    ).toBe('(Pass)')

    // Errored score-only trial displays only numeric score 0.25 with no (Fail), keeps identifying run dot in left gutter, and tints the errored score cell.
    const targetChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-scored-err:run-target"]'
    ) as HTMLElement
    expect(
      targetChildRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('#caace5')
    expect(targetChildRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(
      targetChildRow.querySelector('.eval-compare-run-error-halo')
    ).toBeNull()
    const targetGraderCell = targetChildRow.querySelector(
      '.eval-grader-cell'
    ) as HTMLElement
    expect(targetGraderCell.textContent?.trim()).toBe('0.25')
    expect(targetGraderCell).toHaveClass('eval-grader-cell--child')
    expect(targetGraderCell).toHaveClass('eval-grader-cell--fail')
    expect(targetGraderCell.querySelector('.eval-dot--fail')).not.toBeNull()
    expect(baseGraderCell).toHaveClass('eval-grader-cell--child')
    expect(baseGraderCell).not.toHaveClass('eval-grader-cell--fail')
    expect(baseGraderCell.querySelector('.eval-dot')).toBeNull()
    expect(caseGraderCell).not.toHaveClass('eval-grader-cell--child')
    expect(caseGraderCell).toHaveClass('eval-grader-cell--fail')
    expect(caseGraderCell.querySelector('.eval-dot--fail')).not.toBeNull()
    expect(targetGraderCell.querySelector('.eval-grader-cell__qual')).toBeNull()

    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(screen.queryByLabelText(/test cases/i)).toBeNull()
  })

  it('renders compact TraceReferenceLinks in expanded step rows when step traceId is stored and keeps unlinked steps blank', async () => {
    const linkedTrace = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    const linkedSpan = '1111111111111111'
    const missingTrace = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
    const missingSpan = '2222222222222222'

    getSpanTimings.mockImplementation(
      async (refs: ReadonlyArray<{ traceId: string; spanId: string }>) =>
        refs.some(r => r.traceId === linkedTrace && r.spanId === linkedSpan)
          ? [defaultSpanTiming]
          : []
    )
    getTraceSummary.mockImplementation(async (traceId: string) =>
      traceId === linkedTrace ? defaultTraceSummary : null
    )

    const baseRun = makeRun(
      'run-base',
      'gpt-5',
      [
        makeCase({
          id: 'c-1',
          name: 'linked-case',
          results: [
            makeResult({
              id: 'res-base',
              traceId: 'cccccccccccccccccccccccccccccccc',
              spanId: '3333333333333333',
              steps: [
                makeStep({
                  id: 's-b-1',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'linked_step',
                  traceId: linkedTrace,
                  spanId: linkedSpan,
                }),
                makeStep({
                  id: 's-b-2',
                  ordinal: 1,
                  kind: 'model',
                  name: 'unlinked_step',
                  traceId: null,
                  spanId: null,
                }),
                makeStep({
                  id: 's-b-3',
                  ordinal: 2,
                  kind: 'tool',
                  name: 'missing_trace_step',
                  traceId: missingTrace,
                  spanId: missingSpan,
                }),
              ],
            }),
          ],
        }),
      ],
      {
        traceId: 'dddddddddddddddddddddddddddddddd',
        spanId: '4444444444444444',
      }
    )
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'c-1',
        name: 'linked-case',
        results: [
          makeResult({
            id: 'res-target',
            steps: [
              makeStep({
                id: 's-t-1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
              }),
            ],
          }),
        ],
      }),
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const baseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-base"]'
    ) as HTMLElement
    // Compare run row shows result-level trace link cleanly on its tree identity cell.
    expect(
      within(baseRow).getByRole('link', {
        name: 'Open span 3333333333333333 in trace cccccccccccccccccccccccccccccccc',
      })
    ).toHaveAttribute(
      'href',
      '/traces/cccccccccccccccccccccccccccccccc?span=3333333333333333'
    )
    await fireEvent.click(
      within(baseRow).getByRole('button', { name: 'Expand gpt-5, 3 steps' })
    )

    const linkedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-base:res:res-base:step:s-b-1"]'
    ) as HTMLElement
    const unlinkedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-base:res:res-base:step:s-b-2"]'
    ) as HTMLElement
    const missingRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-base:res:res-base:step:s-b-3"]'
    ) as HTMLElement

    const linkedFirstCell = linkedRow.querySelectorAll('td')[0] as HTMLElement
    const stepLink = within(linkedFirstCell).getByRole('link', {
      name: `Open span ${linkedSpan} in trace ${linkedTrace}`,
    })
    expect(stepLink).toHaveAttribute(
      'href',
      `/traces/${linkedTrace}?span=${linkedSpan}`
    )
    expect(stepLink).toHaveClass('step-trace-link', 'step-trace-link--icon')
    expect(stepLink.textContent?.trim()).toBe('')
    expect(linkedRow.querySelectorAll('td')).toHaveLength(1)
    expect(linkedFirstCell).toHaveAttribute('colspan', '4')
    expect(linkedFirstCell).not.toHaveClass('table-cell--pinned')

    // Unlinked step has no link in Test case and spans across all empty default columns cleanly.
    const unlinkedFirstCell = unlinkedRow.querySelectorAll(
      'td'
    )[0] as HTMLElement
    expect(within(unlinkedFirstCell).queryAllByRole('link')).toHaveLength(0)
    expect(unlinkedRow.querySelectorAll('td')).toHaveLength(1)
    expect(unlinkedFirstCell).toHaveAttribute('colspan', '4')
    expect(unlinkedFirstCell).not.toHaveClass('table-cell--pinned')

    // Missing trace degrades to zero links in the trailing slot while spanning across all empty default columns.
    const missingFirstCell = missingRow.querySelectorAll('td')[0] as HTMLElement
    await waitFor(() => {
      expect(
        within(missingFirstCell).getByRole('img', { name: 'Trace unavailable' })
      ).toBeVisible()
      expect(within(missingFirstCell).getByText('(unavailable)')).toBeVisible()
    })
    expect(within(missingFirstCell).queryAllByRole('link')).toHaveLength(0)
    expect(missingRow.querySelectorAll('td')).toHaveLength(1)
    expect(missingFirstCell).toHaveAttribute('colspan', '4')
    expect(missingFirstCell).not.toHaveClass('table-cell--pinned')
  })

  it('tints 0.0% all-fail Pass^k and Pass@1 cells and error numeric Steps cells in var(--color-error) without tinting tree gutters', async () => {
    const baseRun = makeRun(
      'run-base',
      'base-run',
      [
        makeCase({
          id: 'c-all-fail',
          name: 'all-fail-case',
          hasError: true,
          hasToolError: true,
          results: [
            makeResult({
              id: 'b-r1',
              repeatIndex: 0,
              hasError: true,
              hasToolError: true,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [
                makeStep({
                  id: 'b-s1',
                  kind: 'tool',
                  name: 'check',
                  hasError: true,
                }),
              ],
            }),
            makeResult({
              id: 'b-r2',
              repeatIndex: 1,
              hasError: false,
              hasToolError: false,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [
                makeStep({ id: 'b-s2', kind: 'model', name: 'gpt-5' }),
                makeStep({ id: 'b-s3', kind: 'tool', name: 'check' }),
              ],
            }),
          ],
        }),
      ],
      { graders: ['reward'] }
    )
    const targetRun = makeRun(
      'run-target',
      'target-run',
      [
        makeCase({
          id: 'c-all-fail',
          name: 'all-fail-case',
          hasError: false,
          hasToolError: false,
          results: [
            makeResult({
              id: 't-r1',
              repeatIndex: 0,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [makeStep({ id: 't-s1', kind: 'model', name: 'sonnet' })],
            }),
            makeResult({
              id: 't-r2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [makeStep({ id: 't-s2', kind: 'model', name: 'sonnet' })],
            }),
          ],
        }),
      ],
      { graders: ['reward'] }
    )

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const caseRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-all-fail"]'
    ) as HTMLElement
    // 0=Test case, 1=Steps, 2=reward, 3=Cost · USD by default (Pass^k & Pass@1 optional OFF).
    const initialTds = [...caseRow.querySelectorAll('td')]
    expect(initialTds).toHaveLength(4)
    expect(initialTds[1]?.querySelector('.eval-steps-cell__count')).toHaveClass(
      'text-error'
    )

    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
    const failPicker = screen.getByRole('group', { name: 'Tree columns' })
    await fireEvent.click(
      within(failPicker).getByRole('checkbox', { name: 'cross-run: Pass^k' })
    )
    await fireEvent.click(
      within(failPicker).getByRole('checkbox', { name: 'cross-run: Pass@1' })
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
    const tdsWithCrossRun = [...caseRow.querySelectorAll('td')]
    expect(tdsWithCrossRun[3]?.querySelector('.eval-grader-cell')).toHaveClass(
      'eval-grader-cell--fail'
    )
    expect(tdsWithCrossRun[4]?.querySelector('.eval-grader-cell')).toHaveClass(
      'eval-grader-cell--fail'
    )

    const baseChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-all-fail:run-base"]'
    ) as HTMLElement
    const targetChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-all-fail:run-target"]'
    ) as HTMLElement
    expect(
      baseChildRow
        .querySelectorAll('td')[1]
        ?.querySelector('.eval-steps-cell__count')
    ).toHaveClass('text-error')
    expect(
      targetChildRow
        .querySelectorAll('td')[1]
        ?.querySelector('.eval-steps-cell__count')
    ).toHaveClass('eval-cell--subtle')
  })

  it('pins Test case across overflow, places metadata after run fields, and populates 3-run footer ranges', async () => {
    const desc = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'clientWidth'
    )
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get: () => 560,
    })
    try {
      const makeRunWithMetrics = (
        id: string,
        name: string,
        durNs: bigint,
        tokens: bigint,
        cost: number,
        score: number
      ) =>
        makeRun(
          id,
          name,
          [
            makeCase({
              id: `c-${id}`,
              sourceCaseID: 'c-1',
              name: 'pinned-case',
              metadata: {
                kind: 'map',
                value: [
                  {
                    key: 'region',
                    value: { kind: 'string', value: 'us-west' },
                  },
                ],
              },
              results: [
                makeResult({
                  id: `r-${id}`,
                  caseID: `c-${id}`,
                  duration: durNs,
                  totalTokens: tokens,
                  cost,
                  costCurrency: 'USD',
                  toolCallCount: id === 'r1' ? 2 : 4,
                  grades: [
                    makeGrade({
                      name: 'rca_accuracy',
                      score,
                      passed: score >= 0.8,
                    }),
                  ],
                }),
              ],
            }),
          ],
          { graders: ['rca_accuracy'], costCurrency: 'USD' }
        )

      const r1 = makeRunWithMetrics(
        'r1',
        'run-1',
        1_200_000_000n,
        1_000n,
        0.005,
        1
      )
      const r2 = makeRunWithMetrics(
        'r2',
        'run-2',
        2_400_000_000n,
        2_000n,
        0.01,
        0.5
      )
      const r3 = makeRunWithMetrics(
        'r3',
        'run-3',
        3_000_000_000n,
        3_000n,
        0.015,
        0
      )

      renderWithContexts(EvalCompareTree, {
        baseRun: r1,
        targetRuns: [r2, r3],
        runColors: new Map([
          ['r1', '#68a5d5'],
          ['r2', '#8bd3b3'],
          ['r3', '#edb667'],
        ]),
      })

      const grid = screen.getByRole('treegrid', {
        name: 'Evaluation run comparison',
      })
      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
      const picker = screen.getByRole('group', { name: 'Tree columns' })
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'cross-run: Pass^k' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Tokens' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', {
          name: 'test case metadata: region',
        })
      )
      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))

      const headers = headerNamesFromGrid(grid)
      expect(headers).toEqual([
        'Test case',
        'Steps',
        'rca_accuracy',
        'Pass^k',
        'Duration',
        'Tokens',
        'Cost · USD',
        'region',
      ])

      const pinnedHead = grid.querySelector(
        'thead th.eval-compare-tree__first-head'
      )
      const pinnedRowCell = grid.querySelector(
        'tbody td.eval-compare-tree__tree-cell'
      )
      expect(pinnedHead).toHaveClass('table-cell--pinned')
      expect(pinnedRowCell).toHaveClass('table-cell--pinned')
      expect(grid.querySelector('tfoot')).toBeNull()
      expect(
        within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
      ).toBeNull()
      expect(screen.queryByLabelText(/test cases/i)).toBeNull()
    } finally {
      if (desc) {
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', desc)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth')
      }
    }
  })

  it('filters Compare cases by Failing tools and Error patterns, preserves case pass ratios, renders inline [count] without hit text, and prioritizes regressed target run focus', async () => {
    const baseRun = makeRun('run-base', 'sonnet', [
      makeCase({
        id: 'b-1',
        sourceCaseID: 'case-shared-1',
        name: 'checkout-timeout',
        hasError: false,
        toolCallCount: 2,
        hasToolError: false,
        results: [
          makeResult({
            id: 'br-1',
            caseID: 'b-1',
            grades: [makeGrade({ id: 'bg-1', passed: true, score: 1 })],
            steps: [
              makeStep({
                id: 'bs-1',
                name: 'grafana_query_prometheus',
                hasError: false,
              }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'b-2',
        sourceCaseID: 'case-shared-2',
        name: 'loki-rate-limit',
        hasError: true,
        toolCallCount: 1,
        hasToolError: true,
        results: [
          makeResult({
            id: 'br-2',
            caseID: 'b-2',
            hasError: true,
            hasToolError: true,
            grades: [makeGrade({ id: 'bg-2', passed: false, score: 0 })],
            steps: [
              makeStep({
                id: 'bs-2',
                name: 'loki_query',
                hasError: true,
                errorMessage: 'rate limit 429',
              }),
            ],
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'gpt-5', [
      makeCase({
        id: 't-1',
        sourceCaseID: 'case-shared-1',
        name: 'checkout-timeout',
        hasError: true,
        toolCallCount: 3,
        hasToolError: true,
        results: [
          makeResult({
            id: 'tr-1',
            caseID: 't-1',
            hasError: true,
            hasToolError: true,
            grades: [makeGrade({ id: 'tg-1', passed: false, score: 0 })],
            steps: [
              makeStep({
                id: 'ts-1',
                name: 'grafana_query_prometheus',
                hasError: true,
                errorMessage: 'timeout after 5000ms',
              }),
            ],
          }),
          makeResult({
            id: 'tr-1b',
            caseID: 't-1',
            hasError: false,
            hasToolError: false,
            grades: [makeGrade({ id: 'tg-1b', passed: true, score: 1 })],
            steps: [
              makeStep({
                id: 'ts-1b',
                name: 'grafana_query_prometheus',
                hasError: false,
              }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 't-2',
        sourceCaseID: 'case-shared-2',
        name: 'loki-rate-limit',
        hasError: true,
        toolCallCount: 1,
        hasToolError: true,
        results: [
          makeResult({
            id: 'tr-2',
            caseID: 't-2',
            hasError: true,
            hasToolError: true,
            grades: [makeGrade({ id: 'tg-2', passed: false, score: 0 })],
            steps: [
              makeStep({
                id: 'ts-2',
                name: 'loki_query',
                hasError: true,
                errorMessage: 'rate limit 429',
              }),
            ],
          }),
        ],
      }),
    ])

    const extraTools = Array.from({ length: 7 }, (_, i) => ({
      kind: 'tool',
      name: i === 0 ? 'grafana_query_prometheus' : `tool_extra_${i}`,
      rawName: i === 0 ? 'grafana_query_prometheus' : `tool_extra_${i}`,
      stepCount: i === 0 ? 4 : 1,
      resultCount: i === 0 ? 2 : 1,
      caseCount: i === 0 ? 2 : 1,
      runCount: 2,
      tracedStepCount: 1,
      sampleTraceId: 'trace-1',
      sampleSpanId: 'span-1',
    }))

    const facets: EvalStepErrorFacets = {
      totalFailingSteps: 5,
      totalAffectedCases: 2,
      toolFacets: extraTools,
      errorPatterns: [
        {
          patternKey: 'pat-timeout',
          displayPattern: 'timeout after <dur>',
          normalizedPattern: 'timeout after <dur>',
          sampleMessage: 'timeout after 5000ms',
          stepCount: 4,
          resultCount: 2,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 1,
          sampleTraceId: null,
          sampleSpanId: null,
        },
        {
          patternKey: 'pat-429',
          displayPattern: 'rate limit 429',
          normalizedPattern: 'rate limit 429',
          sampleMessage: 'rate limit 429',
          stepCount: 2,
          resultCount: 2,
          caseCount: 1,
          runCount: 2,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      matches: [
        {
          runID: 'run-base',
          caseID: 'b-1',
          compareKey: 'case-shared-1',
          resultID: 'br-1',
          stepKind: 'tool',
          stepName: 'grafana_query_prometheus',
          patternKey: 'pat-other',
          hitCount: 1,
          firstStepID: 'bs-1',
          firstStepOrder: 0,
          firstTraceId: null,
          firstSpanId: null,
        },
        {
          runID: 'run-target',
          caseID: 't-1',
          compareKey: 'case-shared-1',
          resultID: 'tr-1',
          stepKind: 'tool',
          stepName: 'grafana_query_prometheus',
          patternKey: 'pat-timeout',
          hitCount: 1,
          firstStepID: 'ts-1',
          firstStepOrder: 2,
          firstTraceId: null,
          firstSpanId: null,
        },
        {
          runID: 'run-target',
          caseID: 't-2',
          compareKey: 'case-shared-2',
          resultID: 'tr-2',
          stepKind: 'tool',
          stepName: 'loki_query',
          patternKey: 'pat-429',
          hitCount: 1,
          firstStepID: 'ts-2',
          firstStepOrder: 1,
          firstTraceId: null,
          firstSpanId: null,
        },
      ],
    }

    const onFilterFocus = vi.fn()
    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      stepErrorFacets: facets,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#edb667'],
      ]),
      onFilterFocus,
    })

    const outcomesBtn = screen.getByRole('button', { name: 'Outcomes' })
    await fireEvent.click(outcomesBtn)
    const popover = screen.getByRole('group', { name: 'Outcomes options' })

    // > 6 tool facets renders ListFilter search input cleanly
    expect(
      within(popover).getByRole('button', { name: 'Find failing tools' })
    ).toBeVisible()

    const toolOption = within(popover).getByRole('button', {
      name: 'Failing tool grafana_query_prometheus [2]',
    })
    expect(toolOption).toHaveAttribute(
      'title',
      'grafana_query_prometheus · 4 hits across 2 trials in 2 cases'
    )
    // CRITICAL LOCKED UI OVERRIDE: no right-aligned "N hits" text inside option button
    expect(toolOption.textContent).not.toMatch(/\bhit/)
    expect(toolOption.textContent).toContain('grafana_query_prometheus')
    expect(toolOption.textContent).toContain('[2]')

    const patternOption = within(popover).getByRole('button', {
      name: 'Error pattern timeout after <dur> [1]',
    })
    expect(patternOption).toHaveAttribute(
      'title',
      'timeout after <dur> · Sample: timeout after 5000ms · 4 hits across 2 trials in 1 case'
    )
    expect(patternOption.textContent).not.toMatch(/\bhit/)

    expect(within(popover).queryByRole('button', { name: 'Apply' })).toBeNull()
    await fireEvent.click(toolOption)
    await fireEvent.click(patternOption)

    expect(outcomesBtn.textContent).toContain('[2]')

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:b-1"]')
    ).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="case:b-2"]')
    ).toBeNull()

    // Regression navigation recomputes strictly over visibleCases without a table tfoot or header case-count badge.
    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(screen.queryByLabelText(/test cases/i)).toBeNull()
    expect(
      screen.getByRole('group', { name: 'Regression navigation' })
    ).toHaveTextContent('[1/1 regressed]')

    // Stored/computed pass ratio on case-shared-1 target child stays truthful (1/2)
    const targetRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:b-1:run-target"]'
    ) as HTMLElement
    expect(targetRow.textContent).toContain('1/2 pass')

    // Emitted focus prefers the failing/regressed target run (run-target) over base
    expect(onFilterFocus).toHaveBeenCalledWith(
      expect.objectContaining({
        runID: 'run-target',
        caseID: 't-1',
        compareCaseID: 'case-shared-1',
        resultID: 'tr-1',
        stepID: 'ts-1',
      })
    )

    // Keyboard row navigation (ArrowDown / ArrowUp / Home / End) emits step focus handoff.
    // Clear closes the currently open live popover, then reopen to filter on firstTool.
    await fireEvent.click(
      within(popover).getByRole('button', {
        name: 'Clear outcomes filter',
      })
    )
    await fireEvent.click(outcomesBtn)
    const clearPopover = screen.getByRole('group', {
      name: 'Outcomes options',
    })
    const firstTool = within(clearPopover).getByRole('button', {
      name: 'Failing tool grafana_query_prometheus [2]',
    })
    await fireEvent.click(firstTool)
    await fireEvent.click(outcomesBtn)
    onFilterFocus.mockClear()

    const caseOneRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:b-1"]'
    )!
    caseOneRow.focus()
    await fireEvent.keyDown(caseOneRow, { key: 'ArrowDown' })
    expect(onFilterFocus).toHaveBeenLastCalledWith(
      expect.objectContaining({
        runID: 'run-base',
        caseID: 'b-1',
        stepID: 'bs-1',
      })
    )
    const baseRunRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:b-1:run-base"]'
    )!
    await fireEvent.keyDown(baseRunRow, { key: 'ArrowDown' })
    expect(onFilterFocus).toHaveBeenLastCalledWith(
      expect.objectContaining({
        runID: 'run-target',
        caseID: 't-1',
        stepID: 'ts-1',
      })
    )
    const targetRunRowEl = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:b-1:run-target"]'
    )!
    await fireEvent.keyDown(targetRunRowEl, { key: 'Home' })
    expect(onFilterFocus).toHaveBeenLastCalledWith(
      expect.objectContaining({
        runID: 'run-target',
        caseID: 't-1',
        stepID: 'ts-1',
      })
    )
  })

  it('surfaces inline step error facet failure with Retry inside Outcomes popover', async () => {
    const baseRun = makeRun('run-base', 'Base', [
      makeCase({
        id: 'b-1',
        sourceCaseID: 'c1',
        results: [makeResult({ id: 'br-1', caseID: 'b-1', hasError: false })],
      }),
    ])
    const targetRun = makeRun('run-target', 'Target', [
      makeCase({
        id: 't-1',
        sourceCaseID: 'c1',
        hasError: true,
        results: [makeResult({ id: 'tr-1', caseID: 't-1', hasError: true })],
      }),
    ])
    const onRetryStepErrorFacets = vi.fn()
    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#edb667'],
      ]),
      stepErrorFacetsError: 'Facet query failed',
      onRetryStepErrorFacets,
    })

    await fireEvent.click(screen.getByRole('button', { name: 'Outcomes' }))
    const popover = screen.getByRole('group', { name: 'Outcomes options' })
    const alert = within(popover).getByRole('alert')
    expect(alert.textContent).toContain('Could not load step error filters.')
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(onRetryStepErrorFacets).toHaveBeenCalledOnce()
  })

  it('shows Pass^k and Pass@1 help tooltips, sorts by cross-run rates, and toggles columns in picker', async () => {
    const baseRun = makeRun('run-1', 'run-1', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'flaky-case',
        ordinal: 0,
        results: [
          makeResult({
            id: 'r1-1',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r1-2',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        sourceCaseID: 'case-2',
        name: 'steady-case',
        ordinal: 1,
        results: [
          makeResult({
            id: 'r1-3',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r1-4',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])
    const run2 = makeRun('run-2', 'run-2', [
      makeCase({
        id: 'c-1-2',
        sourceCaseID: 'case-1',
        name: 'flaky-case',
        ordinal: 0,
        results: [
          makeResult({
            id: 'r2-1',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r2-2',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2-2',
        sourceCaseID: 'case-2',
        name: 'steady-case',
        ordinal: 1,
        results: [
          makeResult({
            id: 'r2-3',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r2-4',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])
    const run3 = makeRun('run-3', 'run-3', [
      makeCase({
        id: 'c-1-3',
        sourceCaseID: 'case-1',
        name: 'flaky-case',
        ordinal: 0,
        results: [
          makeResult({
            id: 'r3-1',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
          makeResult({
            id: 'r3-2',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2-3',
        sourceCaseID: 'case-2',
        name: 'steady-case',
        ordinal: 1,
        results: [
          makeResult({
            id: 'r3-3',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r3-4',
            repeatIndex: 1,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [run2, run3],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#caace5'],
        ['run-3', '#edb667'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(screen.queryByRole('button', { name: 'Explain Pass^k' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Explain Pass@1' })).toBeNull()

    // Enable optional Pass^k and Pass@1 from Columns picker.
    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    const passPowKToggle = within(picker).getByRole('checkbox', {
      name: 'cross-run: Pass^k',
    })
    const passAt1Toggle = within(picker).getByRole('checkbox', {
      name: 'cross-run: Pass@1',
    })
    expect(passPowKToggle).not.toBeChecked()
    expect(passAt1Toggle).not.toBeChecked()
    await fireEvent.click(passPowKToggle)
    await fireEvent.click(passAt1Toggle)
    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))

    expect(within(grid).getByText('33.3%')).toBeVisible()
    expect(within(grid).getByText('(1/3)')).toBeVisible()
    expect(within(grid).getByText('(3/3)')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Explain Pass^k' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Explain Pass@1' })).toBeVisible()

    // Sort Pass@1 descending puts steady-case (100.0%) before flaky-case (50.0%).
    await fireEvent.click(
      screen.getByRole('button', { name: 'Sort by Pass@1' })
    )
    await fireEvent.click(
      screen.getByRole('button', { name: 'Sort by Pass@1' })
    )
    const sortedRows = grid.querySelectorAll(
      'tbody tr[data-eval-compare-row-id^="case:"]'
    )
    expect(sortedRows[0]).toHaveAttribute(
      'data-eval-compare-row-id',
      'case:c-2'
    )
    expect(sortedRows[1]).toHaveAttribute(
      'data-eval-compare-row-id',
      'case:c-1'
    )

    // Columns picker disables cross-run columns cleanly.
    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
    await fireEvent.click(
      within(screen.getByRole('group', { name: 'Tree columns' })).getByRole(
        'checkbox',
        { name: 'cross-run: Pass@1' }
      )
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
    const afterHeaders = within(grid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(afterHeaders).not.toContain('Pass@1')
  })

  it('renders Base picker beside N runs exit pill in Compare header when onChangeBase is provided', async () => {
    const baseRun = makeRun('run-1', 'gpt-5-run', [
      makeCase({ id: 'c-1', sourceCaseID: 'case-1', name: 'case-1' }),
    ])
    const targetRun = makeRun('run-2', 'claude-run', [
      makeCase({ id: 'c-2', sourceCaseID: 'case-1', name: 'case-1' }),
    ])
    const onChangeBase = vi.fn()
    const onExitCompare = vi.fn()

    renderWithContexts(EvalCompareTree, {
      baseRun: { ...baseRun, dataset: 'shop-checkout-rca' },
      baseDisplayName: 'gpt-5-run',
      runDisplayNames: new Map([
        ['run-1', 'gpt-5-run'],
        ['run-2', 'claude-run'],
      ]),
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#caace5'],
      ]),
      onChangeBase,
      onExitCompare,
    })

    const header = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    expect(within(header).queryByText('shop-checkout-rca')).toBeNull()
    const baseBtn = within(header).getByRole('button', {
      name: 'Base gpt-5-run',
    })
    expect(baseBtn).toBeVisible()
    const exitBtn = within(header).getByRole('button', {
      name: 'Exit compare mode, 2 runs',
    })
    expect(exitBtn).toBeVisible()

    await fireEvent.click(baseBtn)
    const menu = screen.getByRole('group', { name: 'Base run options' })
    await fireEvent.click(
      within(menu).getByRole('button', { name: 'claude-run' })
    )
    expect(onChangeBase).toHaveBeenCalledWith('run-2')
  })

  it('falls back to base run name in Compare header while target runs are still loading', () => {
    const baseRun = makeRun('run-1', 'gpt-5-run', [
      makeCase({ id: 'c-1', sourceCaseID: 'case-1', name: 'case-1' }),
    ])

    renderWithContexts(EvalCompareTree, {
      baseRun: { ...baseRun, dataset: 'shop-checkout-rca' },
      baseDisplayName: 'gpt-5-run',
      targetRuns: [],
      runColors: new Map([['run-1', '#68a5d5']]),
      onChangeBase: vi.fn(),
    })

    const header = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    expect(within(header).getByText('gpt-5-run')).toBeVisible()
    expect(within(header).queryByRole('button', { name: /^Base / })).toBeNull()
  })

  it('constrains width to viewport and keeps Test case pinned when adding optional columns', async () => {
    const desc = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'clientWidth'
    )
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get: () => 960,
    })
    localStorage.setItem(
      'eval-compare-tree:widths:v11',
      JSON.stringify({ case: 960, steps: 260 })
    )
    try {
      const r1 = makeRun(
        'r1',
        'run-1',
        [
          makeCase({
            id: 'c-1',
            sourceCaseID: 'case-1',
            name: 'checkout-500-spike',
            metadata: {
              kind: 'map',
              value: [
                {
                  key: 'region',
                  value: { kind: 'string', value: 'us-west' },
                },
              ],
            },
            results: [
              makeResult({
                id: 'res-1',
                caseID: 'c-1',
                duration: 1_200_000_000n,
                totalTokens: 1_000n,
                cost: 0.05,
                costCurrency: 'USD',
                grades: [
                  makeGrade({
                    name: 'rca_accuracy',
                    score: 1,
                    passed: true,
                  }),
                ],
              }),
            ],
          }),
        ],
        { graders: ['rca_accuracy'], costCurrency: 'USD' }
      )
      const r2 = makeRun(
        'r2',
        'run-2',
        [
          makeCase({
            id: 'c-2',
            sourceCaseID: 'case-1',
            name: 'checkout-500-spike',
            results: [
              makeResult({
                id: 'res-2',
                caseID: 'c-2',
                duration: 1_400_000_000n,
                totalTokens: 1_200n,
                cost: 0.06,
                costCurrency: 'USD',
                grades: [
                  makeGrade({
                    name: 'rca_accuracy',
                    score: 0.5,
                    passed: false,
                  }),
                ],
              }),
            ],
          }),
        ],
        { graders: ['rca_accuracy'], costCurrency: 'USD' }
      )

      renderWithContexts(EvalCompareTree, {
        baseRun: r1,
        targetRuns: [r2],
        runColors: new Map([
          ['r1', '#68a5d5'],
          ['r2', '#caace5'],
        ]),
      })

      const grid = screen.getByRole('treegrid', {
        name: 'Evaluation run comparison',
      })
      const initialWidth = Number.parseFloat(
        (grid as HTMLElement).style.width || '0'
      )
      expect(initialWidth).toBe(960)
      const initialStepsWidth = Number.parseFloat(
        grid.querySelectorAll<HTMLElement>('colgroup col')[1]?.style.width ||
          '0'
      )

      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
      const picker = screen.getByRole('group', { name: 'Tree columns' })
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Tokens' })
      )
      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))

      const updatedWidth = Number.parseFloat(
        (grid as HTMLElement).style.width || '0'
      )
      const updatedStepsWidth = Number.parseFloat(
        grid.querySelectorAll<HTMLElement>('colgroup col')[1]?.style.width ||
          '0'
      )
      expect(updatedWidth).toBe(960)
      expect(updatedStepsWidth).toBeLessThan(initialStepsWidth)
      expect(
        grid.querySelector('thead th.eval-compare-tree__first-head')
      ).toHaveClass('table-cell--pinned')
      expect(
        grid.querySelector('tbody td.eval-compare-tree__tree-cell')
      ).toHaveClass('table-cell--pinned')
    } finally {
      if (desc) {
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', desc)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth')
      }
      localStorage.removeItem('eval-compare-tree:widths:v11')
      localStorage.removeItem('eval-compare-tree:widths:v12')
      localStorage.removeItem('eval-compare-tree:widths:v13')
      localStorage.removeItem('eval-compare-tree:widths:v14')
      localStorage.removeItem('eval-compare-tree:widths:v15')
      localStorage.removeItem('eval-compare-tree:widths:v16')
      localStorage.removeItem('eval-compare-tree:widths:v17')
      localStorage.removeItem('eval-compare-tree:widths:v18')
    }
  })

  it('renders a quiet {N} runs exit pill in the Compare header when onExitCompare is provided', async () => {
    const baseRun = makeRun('run-1', 'gpt-5-run', [
      makeCase({ id: 'c-1', sourceCaseID: 'case-1', name: 'case-1' }),
    ])
    const targetRun = makeRun('run-2', 'claude-run', [
      makeCase({ id: 'c-2', sourceCaseID: 'case-1', name: 'case-1' }),
    ])
    const onExitCompare = vi.fn()

    const first = renderWithContexts(EvalCompareTree, {
      baseRun: { ...baseRun, dataset: 'o11y-bench' },
      baseDisplayName: 'gpt-5-run',
      runDisplayNames: new Map([
        ['run-1', 'gpt-5-run'],
        ['run-2', 'claude-run'],
      ]),
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#caace5'],
      ]),
      onExitCompare,
    })

    const header = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    const exitBtn = within(header).getByRole('button', {
      name: /^Exit compare mode/,
    })
    expect(exitBtn).toBeVisible()
    expect(exitBtn).toHaveTextContent('2 runs')
    await fireEvent.click(exitBtn)
    expect(onExitCompare).toHaveBeenCalledTimes(1)
    first.unmount()

    const withoutExit = renderWithContexts(EvalCompareTree, {
      baseRun: { ...baseRun, dataset: 'o11y-bench' },
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#caace5'],
      ]),
    })
    expect(
      screen.queryByRole('button', { name: /^Exit compare mode/ })
    ).toBeNull()
    withoutExit.unmount()
  })

  it('expands k>1 Compare runs into Trial 1, Trial 2 attempt rows before tool steps and falls back step -> repeat -> run on collapse', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'checkout-k3',
        results: [
          makeResult({
            id: 'r-b-1',
            caseID: 'c-1',
            repeatIndex: 0,
            stepCount: 1,
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
            steps: [
              makeStep({
                id: 's-b-1',
                ordinal: 0,
                kind: 'model',
                name: 'gpt-5',
              }),
            ],
          }),
          makeResult({
            id: 'r-b-2',
            caseID: 'c-1',
            repeatIndex: 1,
            stepCount: 2,
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
            steps: [
              makeStep({
                id: 's-b-2a',
                ordinal: 0,
                kind: 'model',
                name: 'gpt-5',
              }),
              makeStep({
                id: 's-b-2b',
                ordinal: 1,
                kind: 'tool',
                name: 'read_logs',
              }),
            ],
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'claude-cand', [
      makeCase({
        id: 'c-1-c',
        sourceCaseID: 'case-1',
        name: 'checkout-k3',
        results: [
          makeResult({
            id: 'r-c-1',
            caseID: 'c-1-c',
            repeatIndex: 0,
            stepCount: 1,
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
            steps: [
              makeStep({
                id: 's-c-1',
                ordinal: 0,
                kind: 'model',
                name: 'claude',
              }),
            ],
          }),
          makeResult({
            id: 'r-c-2',
            caseID: 'c-1-c',
            repeatIndex: 1,
            stepCount: 2,
            hasError: true,
            grades: [makeGrade({ name: 'reward', score: 0, passed: false })],
            steps: [
              makeStep({
                id: 's-c-2a',
                ordinal: 0,
                kind: 'model',
                name: 'claude',
              }),
              makeStep({
                id: 's-c-2b',
                ordinal: 1,
                kind: 'tool',
                name: 'query_pgbouncer',
                hasError: true,
                errorMessage: 'connection refused',
              }),
            ],
          }),
        ],
      }),
    ])
    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
      runDisplayNames: new Map([
        ['run-base', 'gpt-5-base'],
        ['run-cand', 'claude-cand'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const candRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-1', 'run-cand')}"]`
    )!
    expect(candRunRow).not.toBeNull()
    expect(candRunRow.querySelector('.seg-track--left')).toBeNull()
    expect(
      candRunRow.querySelectorAll('button.eval-steps-bar__seg')
    ).toHaveLength(2)
    expect(candRunRow).toHaveTextContent('3')
    const stepsHeader = grid.querySelector<HTMLElement>(
      'th[data-col-id="steps"]'
    )!
    expect(stepsHeader).not.toHaveClass('text-right')
    expect(candRunRow.querySelectorAll('td')[1]).not.toHaveClass('text-right')

    // Expand run -> reveals Trial 1 and Trial 2 collapsed by default with per-attempt barcodes and unique group labels.
    await fireEvent.click(
      within(candRunRow).getByRole('button', {
        name: 'Expand claude-cand, 2 attempts',
      })
    )
    const rep1Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-cand', 'r-c-1')}"]`
    )!
    const rep2Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-cand', 'r-c-2')}"]`
    )!
    expect(rep1Row).toHaveAttribute('aria-level', '3')
    expect(rep2Row).toHaveAttribute('aria-level', '3')
    expect(
      within(rep2Row).getByRole('group', {
        name: 'Steps for claude-cand Trial 2',
      })
    ).toBeVisible()
    expect(within(rep2Row).getByText('0.00')).toBeVisible()
    expect(within(rep2Row).getByText('(Fail)')).toBeVisible()
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(0)

    // Clicking repeat row selects Trial 2 cleanly.
    await fireEvent.click(rep2Row)
    expect(rep2Row).toHaveAttribute('aria-selected', 'true')

    // Clicking Trial 2's StepsBarcode pill expands Trial 2 and directly selects target step s-c-2b without repeating "Trial 2" qualifiers.
    const rep2Pills = rep2Row.querySelectorAll('button.seg-pill')
    await fireEvent.click(rep2Pills[rep2Pills.length - 1]!)
    const stepRowID = compareStepRowID('c-1', 'run-cand', 'r-c-2', 's-c-2b')
    const stepRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${stepRowID}"]`
    )!
    expect(stepRow).toHaveAttribute('aria-level', '4')
    expect(stepRow).toHaveAttribute('aria-selected', 'true')
    expect(stepRow).toHaveTextContent('query_pgbouncer')
    expect(stepRow.textContent).not.toContain('Trial 2')

    // Collapse Trial 2 -> falls back selection to Trial 2 repeat row; collapse run -> falls back to run row.
    await fireEvent.click(
      within(rep2Row).getByRole('button', { name: 'Collapse Trial 2, 2 steps' })
    )
    expect(rep2Row).toHaveAttribute('aria-selected', 'true')
    await fireEvent.click(
      within(candRunRow).getByRole('button', {
        name: 'Collapse claude-cand, 2 attempts',
      })
    )
    expect(candRunRow).toHaveAttribute('aria-selected', 'true')
  })

  it('reports run hover to parent without adding cross-case data-hovered row highlights', async () => {
    const baseRun = makeRun('run-base', 'sonnet', [
      makeCase({
        id: 'c-1',
        results: [
          makeResult({
            id: 'r-b',
            steps: [makeStep({ id: 's-b', name: 'read_logs' })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        results: [
          makeResult({
            id: 'r-b-2',
            steps: [makeStep({ id: 's-b-2', name: 'read_logs' })],
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'qwen', [
      makeCase({
        id: 'c-1',
        results: [
          makeResult({
            id: 'r-c',
            steps: [makeStep({ id: 's-c', name: 'query_metrics' })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        results: [
          makeResult({
            id: 'r-c-2',
            steps: [makeStep({ id: 's-c-2', name: 'query_metrics' })],
          }),
        ],
      }),
    ])
    const onHoverRunChange = vi.fn()
    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
      hoveredRunID: null,
      onHoverRunChange,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    // Only first visible case starts unfolded. Expanding c-2 auto-folds c-1.
    const candRunRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-1:run-cand"]'
    )!
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="run:c-2:run-cand"]')
    ).toBeNull()
    expect(candRunRow).not.toHaveAttribute('data-hovered')

    await fireEvent.pointerEnter(candRunRow)
    expect(onHoverRunChange).toHaveBeenCalledWith('run-cand')
    await fireEvent.pointerLeave(candRunRow)
    expect(onHoverRunChange).toHaveBeenCalledWith(null)

    await view.rerender({
      component: EvalCompareTree,
      componentProps: {
        baseRun,
        targetRuns: [candRun],
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-cand', '#caace5'],
        ]),
        hoveredRunID: 'run-cand',
        onHoverRunChange,
      },
    })
    expect(candRunRow).not.toHaveAttribute('data-hovered')

    await fireEvent.click(candRunRow)
    expect(candRunRow).toHaveAttribute('aria-selected', 'true')
    expect(candRunRow).not.toHaveAttribute('data-hovered')

    const c2Row = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-2"]'
    )!
    await fireEvent.click(c2Row)
    const candRunRow2 = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-2:run-cand"]'
    )!
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="run:c-1:run-cand"]')
    ).toBeNull()
    expect(candRunRow2).not.toHaveAttribute('data-hovered')

    view.unmount()
  })

  it('tints improved cells green, regressed/failed cells red, and unchanged cells neutral across case, run, and repeat rows', async () => {
    const baseRun = makeRun('run-base', 'sonnet-base', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'c-1',
        name: 'pool-fix',
        results: [
          makeResult({
            id: 'b-r1',
            repeatIndex: 0,
            status: 'failed',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
          makeResult({
            id: 'b-r2',
            repeatIndex: 1,
            status: 'passed',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        sourceCaseID: 'c-2',
        name: 'steady-pass',
        results: [
          makeResult({
            id: 'b-2',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-cand', 'qwen-cand', [
      makeCase({
        id: 't-1',
        sourceCaseID: 'c-1',
        name: 'pool-fix',
        results: [
          makeResult({
            id: 't-r1',
            repeatIndex: 0,
            status: 'passed',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 't-r2',
            repeatIndex: 1,
            status: 'failed',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
      makeCase({
        id: 't-2',
        sourceCaseID: 'c-2',
        name: 'steady-pass',
        results: [
          makeResult({
            id: 't-2',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const steadyCaseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-2"]'
    )!
    const steadyCell = steadyCaseRow.querySelector('.eval-grader-cell')!
    expect(steadyCell).not.toHaveClass('eval-grader-cell--improved')
    expect(steadyCell).not.toHaveClass('eval-grader-cell--fail')

    const candRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-1', 'run-cand')}"]`
    )!
    await fireEvent.click(
      within(candRunRow).getByRole('button', {
        name: 'Expand qwen-cand, 2 attempts',
      })
    )

    const rep1Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-cand', 't-r1')}"]`
    )!
    const rep2Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-cand', 't-r2')}"]`
    )!
    const rep1Cell = rep1Row.querySelector('.eval-grader-cell')!
    const rep2Cell = rep2Row.querySelector('.eval-grader-cell')!
    expect(rep1Cell).toHaveClass('eval-grader-cell--child')
    expect(rep1Cell).toHaveClass('eval-grader-cell--improved')
    expect(rep1Cell.querySelector('.eval-dot--improved')).not.toBeNull()
    expect(rep2Cell).toHaveClass('eval-grader-cell--child')
    expect(rep2Cell).toHaveClass('eval-grader-cell--fail')
    expect(rep2Cell.querySelector('.eval-dot--fail')).not.toBeNull()

    view.unmount()
  })

  it('keeps pinned step rows restricted to column 0 without colspan overlap over Duration', async () => {
    const desc = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'clientWidth'
    )
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get: () => 560,
    })
    try {
      const baseRun = makeRun('run-base', 'qwen-base', [
        makeCase({
          id: 'b-1',
          sourceCaseID: 'c-1',
          name: 'auth-token-refresh',
          results: [
            makeResult({
              id: 'b-r1',
              duration: 2_500_000_000n,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 'b-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                  duration: 1_200_000_000n,
                }),
              ],
            }),
          ],
        }),
      ])
      const targetRun = makeRun('run-cand', 'haiku-cand', [
        makeCase({
          id: 't-1',
          sourceCaseID: 'c-1',
          name: 'auth-token-refresh',
          results: [
            makeResult({
              id: 't-r1',
              duration: 1_800_000_000n,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 't-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                  duration: 900_000_000n,
                }),
              ],
            }),
          ],
        }),
      ])

      const view = renderWithContexts(EvalCompareTree, {
        baseRun,
        targetRuns: [targetRun],
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-cand', '#caace5'],
        ]),
      })

      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
      const picker = screen.getByRole('group', { name: 'Tree columns' })
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
      )
      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))

      const grid = screen.getByRole('treegrid', {
        name: 'Evaluation run comparison',
      })
      const baseRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareRunRowID('b-1', 'run-base')}"]`
      )!
      await fireEvent.click(
        within(baseRow).getByRole('button', {
          name: 'Expand qwen-base, 1 step',
        })
      )

      const stepRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareStepRowID('b-1', 'run-base', 'b-r1', 'b-s1')}"]`
      )!
      const cells = [...stepRow.querySelectorAll('td')]
      expect(cells[0]).not.toHaveAttribute('colspan')
      expect(cells[0]).toHaveClass('table-cell--pinned')
      expect(cells[1]).not.toHaveClass('table-cell--pinned')
      expect(cells[1]?.textContent?.trim()).toBe('')
      expect(cells[2]?.textContent?.trim()).toBe('')
      expect(cells[3]?.textContent?.trim()).toBe('1.20 s')

      view.unmount()
    } finally {
      if (desc) {
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', desc)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth')
      }
      localStorage.removeItem('eval-compare-tree:widths:v13')
      localStorage.removeItem('eval-compare-tree:widths:v14')
      localStorage.removeItem('eval-compare-tree:widths:v15')
      localStorage.removeItem('eval-compare-tree:widths:v16')
      localStorage.removeItem('eval-compare-tree:widths:v17')
      localStorage.removeItem('eval-compare-tree:widths:v18')
    }
  })

  it('highlights failed StepsBarcode pills and step counts on collapsed unhydrated rows using stepErrorFacets orders', () => {
    const baseRun = makeRun('run-base', 'base', [
      makeCase({
        id: 'c-base',
        sourceCaseID: 'case-1',
        name: 'collapsed-error-case',
        results: [
          makeResult({
            id: 'res-base',
            stepCount: 4,
            steps: [],
            hasError: true,
            hasToolError: true,
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'cand', [
      makeCase({
        id: 'c-cand',
        sourceCaseID: 'case-1',
        name: 'collapsed-error-case',
        results: [
          makeResult({
            id: 'res-cand',
            stepCount: 4,
            steps: [],
            hasError: false,
            hasToolError: false,
          }),
        ],
      }),
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#6e8efb'],
        ['run-cand', '#f0a65b'],
      ]),
      stepErrorFacets: {
        totalFailingSteps: 1,
        totalAffectedCases: 1,
        toolFacets: [],
        errorPatterns: [],
        matches: [
          {
            runID: 'run-base',
            caseID: 'c-base',
            compareKey: 'case-1',
            resultID: 'res-base',
            stepKind: 'tool',
            stepName: 'bash',
            patternKey: 'pat-exit',
            hitCount: 1,
            firstStepID: 'st-2',
            firstStepOrder: 1,
            firstTraceId: null,
            firstSpanId: null,
          },
        ],
      },
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const baseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-base:run-base"]'
    )!
    const basePills = [
      ...baseRow.querySelectorAll<HTMLButtonElement>('button.seg-pill'),
    ]
    expect(basePills.map(p => p.classList.contains('seg-pill--err'))).toEqual([
      false,
      true,
      false,
    ])
    expect(baseRow.querySelector('.eval-steps-cell__count')).toHaveClass(
      'text-error'
    )

    const candRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-base:run-cand"]'
    )!
    expect(candRow.querySelectorAll('button.seg-pill--err')).toHaveLength(0)
    expect(candRow.querySelector('.eval-steps-cell__count')).not.toHaveClass(
      'text-error'
    )

    view.unmount()
  })

  it('highlights both Base and partner Trial N rows on repeat selection and expands/selects target rows via revealSelectionRequest', async () => {
    const baseRun = makeRun('run-base', 'sonnet-base', [
      makeCase({
        id: 'c-k2',
        sourceCaseID: 'c-k2',
        name: 'multi-trial-pair',
        results: [
          makeResult({ id: 'b-r1', repeatIndex: 0 }),
          makeResult({ id: 'b-r2', repeatIndex: 1 }),
        ],
      }),
    ])
    const cand1Run = makeRun('run-cand-1', 'qwen-cand-1', [
      makeCase({
        id: 'c-k2-t1',
        sourceCaseID: 'c-k2',
        name: 'multi-trial-pair',
        results: [
          makeResult({ id: 't1-r1', repeatIndex: 0 }),
          makeResult({ id: 't1-r2', repeatIndex: 1 }),
        ],
      }),
    ])
    const cand2Run = makeRun('run-cand-2', 'gemini-cand-2', [
      makeCase({
        id: 'c-k2-t2',
        sourceCaseID: 'c-k2',
        name: 'multi-trial-pair',
        results: [
          makeResult({ id: 't2-r1', repeatIndex: 0 }),
          makeResult({ id: 't2-r2', repeatIndex: 1 }),
        ],
      }),
    ])

    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-cand-1', '#caace5'],
      ['run-cand-2', '#f0a65b'],
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [cand1Run, cand2Run],
      activeTargetRunID: 'run-cand-2',
      runColors,
      revealSelectionRequest: null,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })

    // Reveal Trial 2 for Base -> uncollapses case and ONLY Base (not partner run-cand-2),
    // and selects Base Trial 2 without pairing or highlighting Partner Trial 2.
    await view.rerender({
      component: EvalCompareTree,
      componentProps: {
        baseRun,
        targetRuns: [cand1Run, cand2Run],
        activeTargetRunID: 'run-cand-2',
        runColors,
        revealSelectionRequest: {
          nonce: 1,
          caseID: 'c-k2',
          runID: 'run-base',
          repeatOrdinal: 2,
        },
      },
    })

    const baseTrial2 = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-k2', 'run-base', 'b-r2')}"]`
    )!
    expect(baseTrial2).toHaveClass('table-row--selected')
    expect(baseTrial2).toHaveAttribute('aria-selected', 'true')
    expect(baseTrial2).toHaveAttribute('tabindex', '0')
    expect(
      grid.querySelector(
        `tr[data-eval-compare-row-id="${compareRepeatRowID('c-k2', 'run-cand-2', 't2-r2')}"]`
      )
    ).toBeNull()

    // Reveal Run row directly when repeatOrdinal is null.
    await view.rerender({
      component: EvalCompareTree,
      componentProps: {
        baseRun,
        targetRuns: [cand1Run, cand2Run],
        activeTargetRunID: 'run-cand-2',
        runColors,
        revealSelectionRequest: {
          nonce: 2,
          caseID: 'c-k2',
          runID: 'run-cand-1',
          repeatOrdinal: null,
        },
      },
    })

    const cand1RunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-k2', 'run-cand-1')}"]`
    )!
    expect(cand1RunRow).toHaveClass('table-row--selected')
    expect(cand1RunRow).toHaveAttribute('aria-selected', 'true')
    expect(baseTrial2).not.toHaveClass('table-row--selected')

    view.unmount()
  })

  it('renders Phase capsules from turnMask/turnCount, collapses turnStepID model+tool steps to 1 turn row, and resolves error capsule jumps to owning root turns', async () => {
    const turnSteps: EvalStep[] = [
      makeStep({
        id: 'm-1',
        ordinal: 0,
        depth: 0,
        childCount: 1,
        kind: 'model',
        name: 'claude-sonnet',
        duration: 300_000_000n,
      }),
      makeStep({
        id: 't-1',
        ordinal: 1,
        turnStepID: 'm-1',
        parentStepID: 'm-1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'bash',
        hasError: true,
        errorMessage: 'invalid command',
        duration: 150_000_000n,
      }),
      makeStep({
        id: 'm-2',
        ordinal: 2,
        depth: 0,
        childCount: 0,
        kind: 'model',
        name: 'claude-sonnet',
        duration: 200_000_000n,
      }),
    ]
    const baseRun = makeRun('run-base', 'sonnet-base', [
      makeCase({
        id: 'c-turn',
        sourceCaseID: 'c-turn',
        name: 'turn-case',
        toolCallCount: 1,
        hasToolError: true,
        results: [
          makeResult({
            id: 'res-base',
            caseID: 'c-turn',
            turnCount: 4,
            turnMask: 'tEta',
            stepCount: 8,
            steps: [],
            hasToolError: true,
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'sonnet-cand', [
      makeCase({
        id: 'c-cand-turn',
        sourceCaseID: 'c-turn',
        name: 'turn-case',
        toolCallCount: 1,
        hasToolError: true,
        results: [
          makeResult({
            id: 'res-cand',
            caseID: 'c-cand-turn',
            turnCount: 2,
            turnMask: 'Ea',
            stepCount: turnSteps.length,
            steps: turnSteps,
            hasToolError: true,
          }),
        ],
      }),
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
    })
    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })

    // Unhydrated Base run uses turnMask='tEta' -> 4 shapes (tool, error, tool, answer) & turnCount 4.
    const baseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-turn:run-base"]'
    )!
    expect(baseRow.querySelector('.eval-steps-cell__count')).toHaveTextContent(
      '4'
    )
    const baseCapsules = [
      ...baseRow.querySelectorAll<HTMLButtonElement>('button.phase-capsule'),
    ]
    expect(
      baseCapsules.map(el =>
        el.classList.contains('phase-capsule--error') ? 'error' : 'tool'
      )
    ).toEqual(['tool', 'error', 'tool'])

    // Hydrated Candidate run shows turnCount 2 (Ea) and expands into 2 unified turn rows.
    const candRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-turn:run-cand"]'
    )!
    expect(candRow.querySelector('.eval-steps-cell__count')).toHaveTextContent(
      '2'
    )
    const candErrBead = candRow.querySelector<HTMLButtonElement>(
      'button.phase-capsule--error'
    )!
    await fireEvent.click(candErrBead)

    const turn1Row = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id$=":step:m-1"]'
    )!
    expect(turn1Row).toHaveAttribute('aria-selected', 'true')
    expect(turn1Row).toHaveTextContent('bash')
    expect(turn1Row.querySelector('.gutter__dot--leaf')).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-compare-row-id$=":step:t-1"]')
    ).toBeNull()

    view.unmount()
  })

  it('renders StepsRulerHeader ticks, sortable Steps header, Level 1 run segments, and Level 2 trial segments with click-to-expand selection, and falls back to plain Steps when zero steps', async () => {
    const baseRun = makeRun('run-base', 'base-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'multi-trial-compare',
        results: [
          makeResult({
            id: 'r-b-1',
            caseID: 'c-1',
            repeatIndex: 0,
            turnCount: 4,
            stepCount: 4,
            turnMask: 'ttta',
            steps: [],
            hasError: false,
            hasToolError: false,
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
          }),
          makeResult({
            id: 'r-b-2',
            caseID: 'c-1',
            repeatIndex: 1,
            turnCount: 6,
            stepCount: 6,
            turnMask: 'ttEtEa',
            steps: [],
            hasError: true,
            hasToolError: true,
            grades: [makeGrade({ name: 'reward', score: 0, passed: false })],
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'cand-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'multi-trial-compare',
        results: [
          makeResult({
            id: 'r-c-1',
            caseID: 'c-1',
            repeatIndex: 0,
            turnCount: 5,
            stepCount: 5,
            turnMask: 'tttta',
            steps: [],
            hasError: false,
            hasToolError: false,
            grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
          }),
        ],
      }),
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    // totalSteps across runs = 10 + 5 = 15 -> interval 5 -> ticks 0, 5, 10, 15.
    const stepsHeader = within(grid).getByRole('columnheader', {
      name: /steps/i,
    })
    expect(stepsHeader).toHaveAttribute('aria-sort', 'none')
    const stepsSortBtn = within(stepsHeader).getByRole('button', {
      name: /steps/i,
    })
    expect(
      [...stepsHeader.querySelectorAll('.waterfall-time-ruler__label')].map(
        el => el.textContent?.trim()
      )
    ).toEqual(['0', '10'])
    expect(stepsHeader).toHaveTextContent(/Steps/)

    // Wider plot width (320px) derives targetTickCount = floor(320 / 80) = 4 -> ticks 0, 5, 10, 15.
    const descPlot = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'clientWidth'
    )
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get: () => 320,
    })
    try {
      const wideView = renderWithContexts(EvalCompareTree, {
        baseRun: makeRun('run-base-wide', 'base-wide', [...baseRun.cases]),
        targetRuns: [makeRun('run-cand-wide', 'cand-wide', [...candRun.cases])],
        runColors: new Map(),
      })
      const wideGrid = screen.getAllByRole('treegrid', {
        name: 'Evaluation run comparison',
      })[1]!
      const wideStepsHeader = within(wideGrid).getByRole('columnheader', {
        name: /steps/i,
      })
      expect(
        [
          ...wideStepsHeader.querySelectorAll('.waterfall-time-ruler__label'),
        ].map(el => el.textContent?.trim())
      ).toEqual(['0', '5', '10', '15'])
      wideView.unmount()
    } finally {
      if (descPlot) {
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', descPlot)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth')
      }
    }

    await fireEvent.click(stepsSortBtn)
    expect(stepsHeader).toHaveAttribute('aria-sort', 'descending')
    expect(
      stepsHeader.querySelector('.eval-steps-ruler-sort')
    ).toHaveTextContent('↓')

    // Case row renders Level 1 separated run SpanBar pills (base=10, cand=5) and inline count 15 without text-right.
    const caseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-1"]'
    )!
    const caseStepsTd = caseRow.querySelectorAll('td')[1]!
    expect(caseStepsTd).toHaveClass('eval-steps-td')
    expect(caseStepsTd).not.toHaveClass('text-right')
    expect(
      caseStepsTd.querySelectorAll('.waterfall-time-guides span').length
    ).toBeGreaterThan(0)
    expect(caseRow.querySelector('.eval-steps-bar')).not.toHaveClass(
      'eval-steps-bar--contiguous'
    )
    const caseSegs = [
      ...caseRow.querySelectorAll<HTMLButtonElement>(
        'button.eval-steps-bar__seg'
      ),
    ]
    expect(caseSegs).toHaveLength(2)
    expect(caseSegs[0]?.querySelector('.span-bar')).not.toBeNull()
    expect(caseSegs[0]).toHaveAttribute(
      'aria-label',
      'base-run · 10 steps (error)'
    )
    expect(caseSegs[1]).toHaveAttribute('aria-label', 'cand-run · 5 steps')
    expect(caseRow.querySelector('.eval-steps-cell__count')).toHaveTextContent(
      '15'
    )
    expect(caseRow.querySelector('.eval-steps-cell__count')).toHaveClass(
      'text-error'
    )

    // Collapse case, then click Level 1 candidate segment -> expands case and selects candRun row.
    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Collapse multi-trial-compare, 2 runs',
      })
    )
    expect(
      grid.querySelector('tr[data-eval-compare-row-id="run:c-1:run-cand"]')
    ).toBeNull()
    await fireEvent.click(caseSegs[1]!)
    const candRunRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-1:run-cand"]'
    )!
    expect(candRunRow).toHaveAttribute('aria-selected', 'true')

    // Level 2 multi-trial baseRun row renders a contiguous unbroken bar with 2 slices (4 ok, 6 error) preserving run colour plus overlay errorTick.
    const baseRunRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:c-1:run-base"]'
    )!
    expect(baseRunRow.querySelector('.eval-steps-bar')).toHaveClass(
      'eval-steps-bar--contiguous'
    )
    expect(
      within(baseRunRow).getByRole('group', { name: 'Trials for base-run' })
    ).toBeVisible()
    const baseSegs = [
      ...baseRunRow.querySelectorAll<HTMLButtonElement>(
        'button.eval-steps-bar__seg'
      ),
    ]
    expect(baseSegs).toHaveLength(2)
    expect(baseSegs[0]?.style.getPropertyValue('--bar-color')).toBe('#68a5d5')
    expect(baseSegs[1]?.style.getPropertyValue('--bar-color')).toBe('#68a5d5')
    expect(baseSegs[0]?.querySelectorAll('.eval-steps-bar__tick')).toHaveLength(
      2
    )
    expect(caseSegs[0]?.querySelectorAll('.eval-steps-bar__tick')).toHaveLength(
      2
    )
    expect(baseSegs[0]).toHaveAttribute(
      'aria-label',
      'Trial 2 · 6 steps (error)'
    )
    expect(baseSegs[1]).toHaveAttribute('aria-label', 'Trial 1 · 4 steps')
    await fireEvent.click(baseSegs[0]!)
    const trial2Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-base', 'r-b-2')}"]`
    )!
    expect(trial2Row).toHaveAttribute('aria-selected', 'true')
    expect(
      trial2Row.querySelector('.eval-steps-cell__count')
    ).toHaveTextContent('6')

    view.unmount()

    // Zero-step cases fall back to standard Steps heading.
    const zeroBase = makeRun('run-zb', 'zero-base', [
      makeCase({
        id: 'c-z',
        sourceCaseID: 'case-z',
        results: [makeResult({ id: 'rz-b', stepCount: 0, steps: [] })],
      }),
    ])
    const zeroCand = makeRun('run-zc', 'zero-cand', [
      makeCase({
        id: 'c-z',
        sourceCaseID: 'case-z',
        results: [makeResult({ id: 'rz-c', stepCount: 0, steps: [] })],
      }),
    ])
    const zeroView = renderWithContexts(EvalCompareTree, {
      baseRun: zeroBase,
      targetRuns: [zeroCand],
      runColors: new Map(),
    })
    const zeroGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const zeroStepsHeader = within(zeroGrid).getByRole('columnheader', {
      name: /steps/i,
    })
    expect(zeroStepsHeader.querySelector('.eval-steps-ruler-btn')).toBeNull()
    expect(zeroStepsHeader).toHaveTextContent('Steps')
    zeroView.unmount()
  })

  it('renders unbroken contiguous trial pills without break-left gaps or interior rounding and overlays red error ticks', async () => {
    const baseRun = makeRun('run-base', 'base-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'trial-breaks',
        results: [
          makeResult({
            id: 'r-1',
            caseID: 'c-1',
            repeatIndex: 0,
            turnCount: 3,
            stepCount: 3,
            hasError: false,
            hasToolError: false,
            steps: [],
          }),
          makeResult({
            id: 'r-2',
            caseID: 'c-1',
            repeatIndex: 1,
            turnCount: 3,
            stepCount: 3,
            hasError: false,
            hasToolError: false,
            steps: [],
          }),
          makeResult({
            id: 'r-3',
            caseID: 'c-1',
            repeatIndex: 2,
            turnCount: 2,
            stepCount: 2,
            hasError: true,
            hasToolError: false,
            steps: [
              makeStep({
                id: 's-1',
                kind: 'model',
                name: 'claude-sonnet',
                ordinal: 0,
                hasError: false,
              }),
              makeStep({
                id: 's-2',
                kind: 'model',
                name: 'claude-sonnet',
                ordinal: 1,
                hasError: false,
              }),
            ],
          }),
          makeResult({
            id: 'r-4',
            caseID: 'c-1',
            repeatIndex: 3,
            turnCount: 3,
            stepCount: 3,
            hasError: false,
            hasToolError: false,
            steps: [],
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'cand-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'trial-breaks',
        results: [
          makeResult({
            id: 'r-c',
            caseID: 'c-1',
            turnCount: 2,
            stepCount: 2,
            steps: [],
          }),
        ],
      }),
    ])

    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const baseRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-1', 'run-base')}"]`
    )!
    const segs = [
      ...baseRunRow.querySelectorAll<HTMLButtonElement>(
        'button.eval-steps-bar__seg'
      ),
    ]
    expect(segs).toHaveLength(4)

    // Unbroken contiguous bar: only first segment rounds left, only last segment rounds right, zero break-left gaps, and Trial 3 (sorted first) keeps run colour with overlay tick.
    expect(segs[0]).toHaveClass('eval-steps-bar__seg--error')
    expect(segs[0]).toHaveClass('eval-steps-bar__seg--round-left')
    expect(segs[0]).not.toHaveClass('eval-steps-bar__seg--round-right')
    expect(segs[0]?.style.getPropertyValue('--bar-color')).toBe('#68a5d5')
    expect(segs[0]?.querySelectorAll('.eval-steps-bar__tick')).toHaveLength(1)
    expect(segs[1]).not.toHaveClass('eval-steps-bar__seg--round-left')
    expect(segs[1]).not.toHaveClass('eval-steps-bar__seg--round-right')
    expect(segs[2]).not.toHaveClass('eval-steps-bar__seg--round-left')
    expect(segs[2]).not.toHaveClass('eval-steps-bar__seg--round-right')
    expect(segs[3]).not.toHaveClass('eval-steps-bar__seg--round-left')
    expect(segs[3]).toHaveClass('eval-steps-bar__seg--round-right')
    for (const seg of segs) {
      expect(seg).not.toHaveClass('eval-steps-bar__seg--break-left')
    }

    // Expanding Trial 3 (hydrated healthy steps with trial-level hasError: true) keeps red count + Failed turn bead.
    await fireEvent.click(
      within(baseRunRow).getByRole('button', {
        name: 'Expand base-run, 4 attempts',
      })
    )
    const trial3Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-1', 'run-base', 'r-3')}"]`
    )!
    expect(trial3Row.querySelector('.eval-steps-cell__count')).toHaveClass(
      'text-error'
    )
    const capsules = [
      ...trial3Row.querySelectorAll<HTMLButtonElement>('button.phase-capsule'),
    ]
    expect(capsules).toHaveLength(2)
    expect(capsules[1]).toHaveAttribute('aria-label', 'Turn 2 · Failed turn')
    expect(capsules[1]).toHaveClass('phase-capsule--error')

    // Expanding Trial 3 renders turn rows with legible label + compact ValueSyntax inputPreview.
    const trial3WithPreview = {
      ...baseRun,
      cases: [
        {
          ...baseRun.cases[0]!,
          results: [
            ...baseRun.cases[0]!.results.slice(0, 2),
            {
              ...baseRun.cases[0]!.results[2]!,
              steps: [
                {
                  ...baseRun.cases[0]!.results[2]!.steps[0]!,
                  id: 'st-1',
                  kind: 'model',
                  name: 'claude-sonnet',
                },
                {
                  ...baseRun.cases[0]!.results[2]!.steps[1]!,
                  id: 'st-1t',
                  turnStepID: 'st-1',
                  kind: 'tool',
                  name: 'bash',
                  inputPreview: '{command: "otel-desktop-viewer stats"}',
                },
                baseRun.cases[0]!.results[2]!.steps[1]!,
              ],
            },
            baseRun.cases[0]!.results[3]!,
          ],
        },
      ],
    }
    await view.rerender({
      component: EvalCompareTree,
      componentProps: {
        baseRun: trial3WithPreview,
        targetRuns: [candRun],
        runColors: new Map([
          ['run-base', '#6e8efb'],
          ['run-cand', '#f0a65b'],
        ]),
      },
    })
    await fireEvent.click(
      within(trial3Row).getByRole('button', { name: 'Expand Trial 3, 2 steps' })
    )
    const compareStepRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-base', 'r-3', 'st-1')}"]`
    )!
    const compareStepCells = compareStepRow.querySelectorAll('td')
    expect(compareStepCells[0]).toHaveTextContent('bash')
    expect(compareStepCells[0]).not.toHaveTextContent(
      '{command: "otel-desktop-viewer stats"}'
    )
    expect(compareStepCells[1]).toHaveClass('eval-steps-td')
    expect(compareStepCells[1]?.querySelector('.eval-steps-cell')).toHaveClass(
      'eval-steps-cell--preview'
    )
    expect(compareStepCells[1]).toHaveAttribute('colspan')
    expect(compareStepCells[1]).toHaveTextContent(
      '{command: "otel-desktop-viewer stats"}'
    )
    const previewEl = compareStepCells[1]?.querySelector<HTMLElement>(
      '.eval-steps-cell__preview'
    )
    expect(previewEl).not.toBeNull()
    expect(previewEl).toHaveClass('min-w-0', 'flex-1', 'truncate', 'text-left')
    expect(previewEl).toHaveAttribute(
      'title',
      '{command: "otel-desktop-viewer stats"}'
    )
    expect(
      previewEl?.querySelector('.value-syntax .detail-code--key')
    ).toHaveTextContent('command')
    expect(compareStepCells[1]?.querySelector('.eval-steps-plot')).toBeNull()

    view.unmount()
  })

  it('defaults fourth Compare column via Cost -> Tokens -> Duration fallback when Cost is absent', async () => {
    const tokensBase = makeRun('run-tok-b', 'tok-base', [
      makeCase({
        id: 'c-tok',
        results: [
          makeResult({
            id: 'r-tok-b',
            cost: null,
            costCurrency: null,
            totalTokens: 1_500n,
            duration: 900_000_000n,
          }),
        ],
      }),
    ])
    const tokensTarget = makeRun('run-tok-t', 'tok-target', [
      makeCase({
        id: 'c-tok',
        results: [
          makeResult({
            id: 'r-tok-t',
            cost: null,
            costCurrency: null,
            totalTokens: 2_500n,
            duration: 1_200_000_000n,
          }),
        ],
      }),
    ])
    const tokensView = renderWithContexts(EvalCompareTree, {
      baseRun: tokensBase,
      targetRuns: [tokensTarget],
      runColors: new Map([
        ['run-tok-b', '#68a5d5'],
        ['run-tok-t', '#caace5'],
      ]),
    })
    const tokensGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(headerNamesFromGrid(tokensGrid)).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Tokens',
    ])
    tokensView.unmount()

    const durBase = makeRun('run-dur-b', 'dur-base', [
      makeCase({
        id: 'c-dur',
        results: [
          makeResult({
            id: 'r-dur-b',
            cost: null,
            costCurrency: null,
            inputTokens: null,
            outputTokens: null,
            totalTokens: null,
            duration: 900_000_000n,
          }),
        ],
      }),
    ])
    const durTarget = makeRun('run-dur-t', 'dur-target', [
      makeCase({
        id: 'c-dur',
        results: [
          makeResult({
            id: 'r-dur-t',
            cost: null,
            costCurrency: null,
            inputTokens: null,
            outputTokens: null,
            totalTokens: null,
            duration: 1_200_000_000n,
          }),
        ],
      }),
    ])
    const durView = renderWithContexts(EvalCompareTree, {
      baseRun: durBase,
      targetRuns: [durTarget],
      runColors: new Map([
        ['run-dur-b', '#68a5d5'],
        ['run-dur-t', '#caace5'],
      ]),
    })
    const durGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    expect(headerNamesFromGrid(durGrid)).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Duration',
    ])
    durView.unmount()
  })

  it('spans step inputPreview across consecutive empty columns and stops before Cost · USD', async () => {
    const baseRun = makeRun('run-span-b', 'base-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'span-case',
        results: [
          makeResult({
            id: 'r-b',
            caseID: 'c-1',
            cost: 0.05,
            costCurrency: 'USD',
            steps: [
              makeStep({
                id: 's-priced',
                kind: 'model',
                name: 'gpt-5',
                ordinal: 0,
                cost: 0.02,
                costCurrency: 'USD',
              }),
              makeStep({
                id: 's-priced-tool',
                turnStepID: 's-priced',
                kind: 'tool',
                name: 'bash',
                ordinal: 1,
                inputPreview: '{command: "ls -la"}',
              }),
              makeStep({
                id: 's-unpriced',
                kind: 'model',
                name: 'gpt-5',
                ordinal: 2,
                cost: null,
                costCurrency: null,
              }),
              makeStep({
                id: 's-unpriced-tool',
                turnStepID: 's-unpriced',
                kind: 'tool',
                name: 'grep',
                ordinal: 3,
                inputPreview: '{pattern: "oom"}',
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-span-t', 'target-run', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'case-1',
        name: 'span-case',
        results: [
          makeResult({
            id: 'r-t',
            caseID: 'c-1',
            cost: 0.04,
            costCurrency: 'USD',
            steps: [],
          }),
        ],
      }),
    ])

    const spanView = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-span-b', '#68a5d5'],
        ['run-span-t', '#caace5'],
      ]),
    })
    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    await fireEvent.click(
      within(grid).getByRole('button', { name: 'Expand base-run, 2 steps' })
    )

    // Columns: [0=Test case, 1=Steps, 2=reward, 3=Cost · USD]
    const pricedRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-span-b', 'r-b', 's-priced')}"]`
    )!
    const pricedCells = pricedRow.querySelectorAll('td')
    expect(pricedCells).toHaveLength(3)
    expect(pricedCells[1]).toHaveAttribute('colspan', '2')
    expect(pricedCells[1]).toHaveTextContent('{command: "ls -la"}')
    expect(pricedCells[2]).toHaveTextContent('$0.0200')

    // When Cost · USD is also empty, Steps absorbs both reward and Cost · USD and becomes :last-child.
    const unpricedRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-span-b', 'r-b', 's-unpriced')}"]`
    )!
    const unpricedCells = unpricedRow.querySelectorAll('td')
    expect(unpricedCells).toHaveLength(2)
    expect(unpricedCells[1]).toHaveAttribute('colspan', '3')
    expect(unpricedCells[1]).toHaveTextContent('{pattern: "oom"}')
    expect(unpricedRow.querySelector('td:last-child')).toBe(unpricedCells[1])

    spanView.unmount()
  })

  it('surfaces stepErrorFacets ticks and dimming on Compare aggregate bars and completes unhydrated StepsBarcode click-to-step navigation', async () => {
    const baseRun = makeRun('run-base', 'base-run', [
      makeCase({
        id: 'c-unhy',
        sourceCaseID: 'case-unhy',
        name: 'unhydrated-ticks',
        results: [
          makeResult({
            id: 'r-u1',
            caseID: 'c-unhy',
            repeatIndex: 0,
            stepCount: 4,
            steps: [],
            hasError: true,
            hasToolError: true,
          }),
          makeResult({
            id: 'r-u2',
            caseID: 'c-unhy',
            repeatIndex: 1,
            stepCount: 4,
            steps: [],
            hasError: true,
            hasToolError: true,
          }),
        ],
      }),
    ])
    const candRun = makeRun('run-cand', 'cand-run', [
      makeCase({
        id: 'c-unhy',
        sourceCaseID: 'case-unhy',
        name: 'unhydrated-ticks',
        results: [
          makeResult({
            id: 'r-c1',
            caseID: 'c-unhy',
            stepCount: 4,
            steps: [],
            hasError: false,
            hasToolError: false,
          }),
        ],
      }),
    ])
    const stepErrorFacets: EvalStepErrorFacets = {
      totalFailingSteps: 2,
      totalAffectedCases: 1,
      toolFacets: [
        {
          kind: 'tool',
          name: 'bash',
          rawName: 'bash',
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
        {
          kind: 'tool',
          name: 'grep',
          rawName: 'grep',
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      errorPatterns: [],
      matches: [
        {
          runID: 'run-base',
          caseID: 'c-unhy',
          compareKey: 'case-unhy',
          resultID: 'r-u1',
          stepKind: 'tool',
          stepName: 'bash',
          patternKey: 'pat-1',
          hitCount: 1,
          firstStepID: 'st-b1',
          firstStepOrder: 1,
          firstTraceId: null,
          firstSpanId: null,
        },
        {
          runID: 'run-base',
          caseID: 'c-unhy',
          compareKey: 'case-unhy',
          resultID: 'r-u2',
          stepKind: 'tool',
          stepName: 'grep',
          patternKey: 'pat-2',
          hitCount: 1,
          firstStepID: 'st-g2',
          firstStepOrder: 2,
          firstTraceId: null,
          firstSpanId: null,
        },
      ],
    }
    const onRequestCaseSteps = vi.fn()
    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
      onRequestCaseSteps,
      stepErrorFacets,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const baseRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-unhy', 'run-base')}"]`
    )!
    const runSegs = [
      ...baseRunRow.querySelectorAll<HTMLButtonElement>(
        'button.eval-steps-bar__seg'
      ),
    ]
    expect(runSegs).toHaveLength(2)
    // Legacy unhydrated orders 1/4 (25%) and 2/4 (50%) are preserved without turnMask.
    expect(
      runSegs[0]
        ?.querySelector<HTMLElement>('.eval-steps-bar__tick')
        ?.style.getPropertyValue('--tick-left')
    ).toBe('25%')
    expect(
      runSegs[1]
        ?.querySelector<HTMLElement>('.eval-steps-bar__tick')
        ?.style.getPropertyValue('--tick-left')
    ).toBe('50%')

    // Filter by 'bash' -> r-u2 tick (grep) dims on both case and run aggregate bars.
    const outcomesBtn = screen.getByRole('button', { name: 'Outcomes' })
    await fireEvent.click(outcomesBtn)
    const popover = screen.getByRole('group', { name: 'Outcomes options' })
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Failing tool bash [1]' })
    )
    await fireEvent.click(outcomesBtn)

    const caseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-unhy"]'
    )!
    const caseBaseTicks = [
      ...caseRow
        .querySelectorAll<HTMLButtonElement>('button.eval-steps-bar__seg')[0]!
        .querySelectorAll<HTMLElement>('.eval-steps-bar__tick'),
    ]
    expect(caseBaseTicks).toHaveLength(2)
    expect(caseBaseTicks[0]).not.toHaveClass('eval-steps-bar__tick--dimmed')
    expect(caseBaseTicks[1]).toHaveClass('eval-steps-bar__tick--dimmed')

    // Click Trial 2 segment -> expands run and selects Trial 2; then click Trial 2 error capsule -> requests hydration and reveals target step once hydrated.
    await fireEvent.click(runSegs[1]!)
    const trial2Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-unhy', 'run-base', 'r-u2')}"]`
    )!
    expect(trial2Row).toHaveAttribute('aria-selected', 'true')

    const trial2ErrorPill = trial2Row.querySelector<HTMLButtonElement>(
      'button.phase-capsule--error'
    )!
    await fireEvent.click(trial2ErrorPill)
    expect(onRequestCaseSteps).toHaveBeenCalledWith('run-base', 'c-unhy')

    const hydratedBase: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseRun.cases[0]!,
          results: [
            baseRun.cases[0]!.results[0]!,
            {
              ...baseRun.cases[0]!.results[1]!,
              steps: [
                makeStep({ id: 'st-g0', kind: 'model', name: 'gpt-5' }),
                makeStep({ id: 'st-g1', kind: 'model', name: 'gpt-5' }),
                makeStep({
                  id: 'st-g2',
                  kind: 'tool',
                  name: 'grep',
                  hasError: true,
                  errorMessage: 'missing file',
                }),
                makeStep({ id: 'st-g3', kind: 'model', name: 'gpt-5' }),
              ],
            },
          ],
        },
      ],
    }
    await view.rerender({
      component: EvalCompareTree,
      componentProps: {
        baseRun: hydratedBase,
        targetRuns: [candRun],
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-cand', '#caace5'],
        ]),
        onRequestCaseSteps,
        stepErrorFacets,
      },
    })

    const targetStepRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareStepRowID('c-unhy', 'run-base', 'r-u2', 'st-g2')}"]`
    )!
    expect(targetStepRow).toHaveAttribute('aria-selected', 'true')
    view.unmount()
  })

  it('re-hydrates unhydrated inner run or repeat rows when reopening a collapsed compare case', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'c-single-open',
        sourceCaseID: 'case-single-open',
        name: 'case-single-open',
        results: [
          makeResult({
            id: 'r-base-single',
            caseID: 'c-single-open',
            stepCount: 2,
            steps: [],
          }),
        ],
      }),
      makeCase({
        id: 'c-repeat-open',
        sourceCaseID: 'case-repeat-open',
        name: 'case-repeat-open',
        results: [
          makeResult({
            id: 'r-base-rep-1',
            caseID: 'c-repeat-open',
            repeatIndex: 0,
            stepCount: 2,
            steps: [],
          }),
          makeResult({
            id: 'r-base-rep-2',
            caseID: 'c-repeat-open',
            repeatIndex: 1,
            stepCount: 2,
            steps: [],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-cand', 'claude-sonnet', [
      makeCase({
        id: 'c-cand-single',
        sourceCaseID: 'case-single-open',
        name: 'case-single-open',
        results: [
          makeResult({
            id: 'r-cand-single',
            caseID: 'c-cand-single',
            stepCount: 2,
            steps: [],
          }),
        ],
      }),
      makeCase({
        id: 'c-cand-repeat',
        sourceCaseID: 'case-repeat-open',
        name: 'case-repeat-open',
        results: [
          makeResult({
            id: 'r-cand-rep-1',
            caseID: 'c-cand-repeat',
            repeatIndex: 0,
            stepCount: 2,
            steps: [],
          }),
          makeResult({
            id: 'r-cand-rep-2',
            caseID: 'c-cand-repeat',
            repeatIndex: 1,
            stepCount: 2,
            steps: [],
          }),
        ],
      }),
    ])

    const onRequestCaseSteps = vi.fn()
    const onExpandAllSteps = vi.fn()
    const view = renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ]),
      onRequestCaseSteps,
      onExpandAllSteps,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const baseSingleRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-single-open', 'run-base')}"]`
    )!
    await fireEvent.click(
      within(baseSingleRow).getByRole('button', {
        name: 'Expand gpt-5, 2 steps',
      })
    )
    expect(onRequestCaseSteps).toHaveBeenCalledWith('run-base', 'c-single-open')

    // Collapse the single-result case, then reopen it while steps remain unhydrated.
    const singleCaseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-single-open"]'
    )!
    await fireEvent.click(
      within(singleCaseRow).getByRole('button', {
        name: 'Collapse case-single-open, 2 runs',
      })
    )
    onRequestCaseSteps.mockClear()
    onExpandAllSteps.mockClear()

    await fireEvent.click(
      within(singleCaseRow).getByRole('button', {
        name: 'Expand case-single-open, 2 runs',
      })
    )
    expect(onExpandAllSteps).toHaveBeenCalledWith([
      { runID: 'run-base', caseID: 'c-single-open' },
    ])

    // Expand the multi-repeat case, expand one repeat row inside targetRun, collapse the case, then reopen it.
    const repeatCaseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:c-repeat-open"]'
    )!
    await fireEvent.click(
      within(repeatCaseRow).getByRole('button', {
        name: 'Expand case-repeat-open, 2 runs',
      })
    )
    const candRepeatRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRunRowID('c-repeat-open', 'run-cand')}"]`
    )!
    await fireEvent.click(
      within(candRepeatRunRow).getByRole('button', {
        name: 'Expand claude-sonnet, 2 attempts',
      })
    )
    const candTrial1Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="${compareRepeatRowID('c-repeat-open', 'run-cand', 'r-cand-rep-1')}"]`
    )!
    await fireEvent.click(
      within(candTrial1Row).getByRole('button', {
        name: 'Expand Trial 1, 2 steps',
      })
    )

    await fireEvent.click(
      within(repeatCaseRow).getByRole('button', {
        name: 'Collapse case-repeat-open, 2 runs',
      })
    )
    onExpandAllSteps.mockClear()
    onRequestCaseSteps.mockClear()

    await fireEvent.click(
      within(repeatCaseRow).getByRole('button', {
        name: 'Expand case-repeat-open, 2 runs',
      })
    )
    expect(onExpandAllSteps).toHaveBeenCalledWith([
      { runID: 'run-cand', caseID: 'c-cand-repeat' },
    ])

    view.unmount()
  })

  it('colours only failed leaf step dots red, centres and focuses jumped rows, and jumps to failing tool steps from hydrated and unhydrated error ticks', async () => {
    const parentTurn = makeStep({
      id: 'st-parent',
      ordinal: 0,
      kind: 'model',
      name: 'subagent',
      hasError: true,
      errorMessage: 'child failed',
    })
    const leafCleanTurn = makeStep({
      id: 'st-leaf-ok',
      ordinal: 1,
      parentStepID: 'st-parent',
      kind: 'model',
      name: 'gpt-5',
    })
    const leafFailTurn = makeStep({
      id: 'st-leaf-fail',
      ordinal: 2,
      parentStepID: 'st-parent',
      kind: 'model',
      name: 'gpt-5',
    })
    const leafFailTool = makeStep({
      id: 'st-leaf-tool-fail',
      ordinal: 3,
      turnStepID: 'st-leaf-fail',
      kind: 'tool',
      name: 'bash',
      hasError: true,
      errorMessage: 'exit 1',
    })

    const baseRun = makeRun(
      'run-base',
      'base',
      [
        makeCase({
          id: 'c-1',
          sourceCaseID: 'c-1',
          name: 'case-hydrated',
          hasError: true,
          results: [
            makeResult({
              id: 'r-b-1',
              hasError: true,
              stepCount: 4,
              turnCount: 3,
              turnMask: 'EtE',
              steps: [parentTurn, leafCleanTurn, leafFailTurn, leafFailTool],
              grades: [
                makeGrade({
                  id: 'g-b-1',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-2',
          sourceCaseID: 'c-2',
          name: 'case-unhydrated',
          hasError: true,
          results: [
            makeResult({
              id: 'r-b-2',
              hasError: true,
              stepCount: 2,
              turnCount: 2,
              turnMask: 'tE',
              steps: [],
              grades: [
                makeGrade({
                  id: 'g-b-2',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
            }),
          ],
        }),
      ],
      { model: 'gpt-5' }
    )
    const candRun = makeRun(
      'run-cand',
      'cand',
      [
        makeCase({
          id: 'c-1-cand',
          sourceCaseID: 'c-1',
          name: 'case-hydrated',
          results: [
            makeResult({
              id: 'r-c-1',
              stepCount: 1,
              turnCount: 1,
              steps: [makeStep({ id: 'st-c-ok', ordinal: 0, kind: 'model' })],
              grades: [
                makeGrade({
                  id: 'g-c-1',
                  name: 'reward',
                  score: 1,
                  passed: true,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-2-cand',
          sourceCaseID: 'c-2',
          name: 'case-unhydrated',
          results: [
            makeResult({
              id: 'r-c-2',
              stepCount: 1,
              turnCount: 1,
              steps: [],
              grades: [
                makeGrade({
                  id: 'g-c-2',
                  name: 'reward',
                  score: 1,
                  passed: true,
                }),
              ],
            }),
          ],
        }),
      ],
      { model: 'claude-sonnet' }
    )

    const onFocusFailedStep = vi.fn()
    const onRequestCaseSteps = vi.fn()
    const scrollSpy = vi.fn()
    const origScrollIntoView = HTMLElement.prototype.scrollIntoView
    HTMLElement.prototype.scrollIntoView = scrollSpy

    try {
      const view = renderWithContexts(EvalCompareTree, {
        baseRun,
        targetRuns: [candRun],
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-cand', '#caace5'],
        ]),
        onFocusFailedStep,
        onRequestCaseSteps,
      })

      const grid = screen.getByRole('treegrid', {
        name: 'Evaluation run comparison',
      })
      // Error ticks must never render nested <button> elements.
      expect(
        grid.querySelectorAll('.eval-steps-bar__ticks button')
      ).toHaveLength(0)

      // Click the second error tick (turnIndex 2 -> leafFailTurn with failing child tool) on the collapsed case-1 StepsAggregateBar.
      const case1Row = grid.querySelector<HTMLElement>(
        'tr[data-eval-compare-row-id="case:c-1"]'
      )!
      const case1Ticks = case1Row.querySelectorAll<HTMLElement>(
        '.eval-steps-bar__tick[data-error-tick-index]'
      )
      expect(case1Ticks.length).toBeGreaterThanOrEqual(2)
      await fireEvent.click(case1Ticks[1]!)
      await tick()

      const leafFailRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-base', 'r-b-1', 'st-leaf-fail')}"]`
      )!
      expect(leafFailRow).not.toBeNull()
      expect(leafFailRow).toHaveAttribute('aria-selected', 'true')
      expect(document.activeElement).toBe(leafFailRow)
      expect(scrollSpy).toHaveBeenCalledWith({
        block: 'center',
        inline: 'nearest',
      })
      expect(onFocusFailedStep).toHaveBeenCalledWith({
        runID: 'run-base',
        caseID: 'c-1',
        resultID: 'r-b-1',
        stepID: 'st-leaf-tool-fail',
      })

      // Non-leaf failed parent step hub keeps run colour; failed leaf step dot turns var(--color-error); clean leaf keeps run colour.
      const parentStepRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-base', 'r-b-1', 'st-parent')}"]`
      )!
      const leafOkRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareStepRowID('c-1', 'run-base', 'r-b-1', 'st-leaf-ok')}"]`
      )!
      expect(
        parentStepRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('#68a5d5')
      expect(
        leafOkRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('#68a5d5')
      expect(
        leafFailRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('var(--color-error)')

      // Unhydrated error tick click on case-2 requests hydration and completes jump + onFocusFailedStep once steps arrive.
      onFocusFailedStep.mockClear()
      onRequestCaseSteps.mockClear()
      const case2Row = grid.querySelector<HTMLElement>(
        'tr[data-eval-compare-row-id="case:c-2"]'
      )!
      const case2Tick = case2Row.querySelector<HTMLElement>(
        '.eval-steps-bar__tick[data-error-tick-index]'
      )!
      expect(case2Tick).not.toBeNull()
      await fireEvent.click(case2Tick)
      expect(onRequestCaseSteps).toHaveBeenCalledWith('run-base', 'c-2')

      const hydratedBaseRun: EvalRunDetail = {
        ...baseRun,
        cases: baseRun.cases.map(c =>
          c.id === 'c-2'
            ? {
                ...c,
                results: c.results.map(r => ({
                  ...r,
                  steps: [
                    makeStep({ id: 'u-t0', ordinal: 0, kind: 'model' }),
                    makeStep({ id: 'u-t1', ordinal: 1, kind: 'model' }),
                    makeStep({
                      id: 'u-t1-tool',
                      ordinal: 2,
                      turnStepID: 'u-t1',
                      kind: 'tool',
                      name: 'fetch',
                      hasError: true,
                      errorMessage: '500',
                    }),
                  ],
                })),
              }
            : c
        ),
      }
      await view.rerender({
        component: EvalCompareTree,
        componentProps: {
          baseRun: hydratedBaseRun,
          targetRuns: [candRun],
          runColors: new Map([
            ['run-base', '#68a5d5'],
            ['run-cand', '#caace5'],
          ]),
          onFocusFailedStep,
          onRequestCaseSteps,
        },
      })
      await tick()

      const hydratedFailRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="${compareStepRowID('c-2', 'run-base', 'r-b-2', 'u-t1')}"]`
      )!
      expect(hydratedFailRow).not.toBeNull()
      expect(hydratedFailRow).toHaveAttribute('aria-selected', 'true')
      expect(onFocusFailedStep).toHaveBeenCalledWith({
        runID: 'run-base',
        caseID: 'c-2',
        resultID: 'r-b-2',
        stepID: 'u-t1-tool',
      })

      view.unmount()
    } finally {
      HTMLElement.prototype.scrollIntoView = origScrollIntoView
    }
  })
})
