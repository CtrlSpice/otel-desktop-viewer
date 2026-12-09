// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/svelte'
import EvalCompareTree from './EvalCompareTree.svelte'
import { renderWithContexts } from '@/test/render-helpers'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'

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
    traceID: null,
    spanID: null,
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
    traceID: null,
    spanID: null,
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
    traceID: '0123456789abcdef0123456789abcdef',
    spanID: '0123456789abcdef',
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
    traceID: null,
    spanID: null,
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
      within(header).getByRole('button', { name: 'Collapse all' })
    ).toBeVisible()
    expect(
      within(header).getByRole('button', { name: 'Expand all' })
    ).toBeVisible()

    // Columns picker button does NOT show [5] count.
    const colsBtn = within(header).getByRole('button', { name: 'Columns' })
    expect(colsBtn.textContent?.trim()).toBe('')

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const defaultHeaders = within(grid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(defaultHeaders).toEqual(['Test case', 'reward', 'Steps'])

    // Toggle all optional metric columns on via Tree columns picker.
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

    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Tool calls' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Tokens' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Cost' })
    )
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

    // Depth 0 rows show delta + verdict and compact signed deltas.
    const regressedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-1"]'
    )!
    expect(regressedRow).not.toBeNull()
    expect(regressedRow.textContent).toContain('-1.00 (Regressed)')
    expect(regressedRow.textContent).toContain('+500.0 ms')
    expect(regressedRow.textContent).toContain('+$0.01')

    const unchangedRow = grid.querySelector(
      'tr[data-eval-compare-row-id="case:c-2"]'
    )!
    expect(unchangedRow.textContent).toContain('0.00 (Both pass)')

    // Depth 1 Run child rows show trailing · base and live GraphColorPicker color.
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

    // Expand Depth 2 steps on target run child row: healthy steps omit dots; errored steps keep --color-error.
    const targetChildRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-1:run-target"]'
    )!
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
    expect(modelStepRow.querySelector('.gutter__dot')).toBeNull()
    expect(toolStepRow.querySelector('.gutter__dot')).not.toBeNull()
    expect(modelStepRow.querySelectorAll('td')[4]?.textContent?.trim()).toBe('')
    expect(toolStepRow.querySelectorAll('td')[4]?.textContent?.trim()).toBe('1')
    expect(
      toolStepRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('var(--color-error)')

    // Totals footer row shows [2 to 1 pass] and summed visible deltas.
    const totalsRow = within(grid).getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).toContain('[2]')
    expect(totalsRow.textContent).toContain('-0.50 [2 to 1 pass]')
  })

  it('renders 3+ runs with [P/N pass], ASCII min to max ranges, and blank Depth 0 metric deltas when optional columns are enabled', async () => {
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

    const c1Row = grid.querySelector('tr[data-eval-compare-row-id="case:c-1"]')!
    const c2Row = grid.querySelector('tr[data-eval-compare-row-id="case:c-2"]')!

    expect(c1Row.textContent).toContain('0.20 to 0.90')
    expect(c1Row.textContent).not.toContain('–')
    expect(c2Row.textContent).toContain('[3/3 pass]')

    // Steps and Tool calls show counts while Duration, Tokens, Cost cells on Depth 0 are blank for 3+ runs.
    const c1Cells = c1Row.querySelectorAll('td')
    expect(c1Cells[2]?.textContent?.trim()).toBe('1')
    expect(c1Cells[3]?.textContent?.trim()).toBe('')
    expect(c1Cells[4]?.textContent?.trim()).toBe('1')
    expect(c1Cells[5]?.textContent?.trim()).toBe('')
    expect(c1Cells[6]?.textContent?.trim()).toBe('')

    const totalsRow = within(grid).getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).toContain('0.60 to 0.95')
    expect(totalsRow.textContent).not.toContain('–')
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

    const totalsRow = within(grid).getByRole('row', {
      name: 'Totals for shown test cases',
    })
    expect(totalsRow.textContent).not.toContain('pass]')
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
    const onCollapseAllSteps = vi.fn()

    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [targetRun],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
      onRequestCaseSteps,
      onExpandAllSteps,
      onCollapseAllSteps,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const targetRow = grid.querySelector(
      'tr[data-eval-compare-row-id="run:uuid-base-1:run-target"]'
    )!
    const stepToggle = within(targetRow as HTMLElement).getByRole('button', {
      name: 'Expand deepseek, 7 steps',
    })
    await fireEvent.click(stepToggle)
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      'run-target',
      'uuid-target-1'
    )

    await fireEvent.click(screen.getByRole('button', { name: 'Expand all' }))
    expect(onExpandAllSteps).toHaveBeenCalledWith([
      { runID: 'run-base', caseID: 'uuid-base-1' },
      { runID: 'run-target', caseID: 'uuid-target-1' },
    ])

    await fireEvent.click(screen.getByRole('button', { name: 'Collapse all' }))
    expect(onCollapseAllSteps).toHaveBeenCalled()
  })

  it('filters multi-run comparisons with the non-overlapping Outcomes popover, emits step jumps on barcode pill clicks, and folds 3+ failed tool turns into Depth-2 loops', async () => {
    const failedTurn = (idx: number): EvalStep[] => [
      makeStep({
        id: `m-${idx}`,
        ordinal: idx * 2,
        kind: 'model',
        name: 'gpt-5',
      }),
      makeStep({
        id: `t-${idx}`,
        ordinal: idx * 2 + 1,
        kind: 'tool',
        name: 'bash_command',
        hasError: true,
        errorMessage: 'permission denied',
      }),
    ]
    const loopSteps = [...failedTurn(1), ...failedTurn(2), ...failedTurn(3)]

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
      caseFixture('c-regressed', false, 116, 190, loopSteps),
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

    const onSelectStepRange = vi.fn()
    renderWithContexts(EvalCompareTree, {
      baseRun,
      targetRuns: [candA, candB],
      runColors: new Map([
        ['run-1', '#68a5d5'],
        ['run-2', '#bcd943'],
        ['run-3', '#edb667'],
      ]),
      onSelectStepRange,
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

    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Outcome Regressed [1]' })
    )
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Outcome Improved [1]' })
    )
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Apply' })
    )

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

    // Click Depth-1 Steps pill -> fires onSelectStepRange
    const run2Row = grid.querySelector(
      'tr[data-eval-compare-row-id="run:c-regressed:run-2"]'
    ) as HTMLElement
    const firstPill = run2Row.querySelector('button.seg-pill') as HTMLElement
    await fireEvent.pointerEnter(firstPill)
    expect(
      document.querySelector('.madoromi-tooltip')?.getAttribute('data-open')
    ).toBe('true')
    await fireEvent.click(firstPill)
    expect(onSelectStepRange).toHaveBeenCalledWith(
      expect.objectContaining({
        runID: 'run-2',
        caseID: 'c-regressed',
      })
    )

    // Expand Depth-2 on run-2 -> shows folded bash_command retry loop, hover tooltip, and expand to Depth-3
    await fireEvent.click(
      within(run2Row).getByRole('button', { name: 'Expand gpt-5-run, 6 steps' })
    )
    const loopRow = grid.querySelector(
      'tr[data-eval-compare-row-id*="c-regressed:run-2:res:"][data-eval-compare-row-id*=":loop:"]'
    ) as HTMLElement
    expect(loopRow).not.toBeNull()
    expect(loopRow.textContent).toContain('bash_command')
    expect(loopRow.textContent).toContain('retry loop · 3 failed')
    expect(loopRow.textContent).not.toContain('err')

    await fireEvent.click(
      within(loopRow).getByRole('button', {
        name: 'Expand bash_command, 6 steps',
      })
    )
    expect(
      grid.querySelectorAll('tr[data-eval-compare-row-id*=":step:"]')
    ).toHaveLength(6)

    // Clear + Apply restores all 4 cases
    await fireEvent.click(outcomesBtn)
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Clear outcomes filter' })
    )
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Apply' })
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

  it('folds 2+ healthy same-tool turns into dotless streaks with subtle qualifier in Compare tree', async () => {
    const healthyTurn = (idx: number): EvalStep[] => [
      makeStep({
        id: `hm-${idx}`,
        ordinal: idx * 2,
        kind: 'model',
        name: 'gpt-5',
      }),
      makeStep({
        id: `ht-${idx}`,
        ordinal: idx * 2 + 1,
        kind: 'tool',
        name: 'grep_repo',
        hasError: false,
      }),
    ]
    const baseRun = makeRun('run-1', 'sonnet', [
      makeCase({
        id: 'c-streak',
        name: 'c-streak',
        results: [
          makeResult({
            id: 'r-1',
            caseID: 'c-streak',
            steps: [...healthyTurn(0), ...healthyTurn(1)],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-2', 'gpt-5', [
      makeCase({
        id: 'c-streak',
        name: 'c-streak',
        results: [makeResult({ id: 'r-2', caseID: 'c-streak', steps: [] })],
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
      'tr[data-eval-compare-row-id="run:c-streak:run-1"]'
    ) as HTMLElement
    expect(run1Row.querySelector('.gutter__dot')).not.toBeNull()
    await fireEvent.click(
      within(run1Row).getByRole('button', { name: 'Expand sonnet, 4 steps' })
    )

    const streakRow = grid.querySelector(
      'tr[data-eval-compare-row-id*="c-streak:run-1:res:"][data-eval-compare-row-id*=":loop:"]'
    ) as HTMLElement
    expect(streakRow).not.toBeNull()
    expect(streakRow.querySelector('.gutter__dot')).toBeNull()
    const qual = within(streakRow).getByText('· 2 turns')
    expect(qual).toHaveClass('text-subtle')
    expect(qual).not.toHaveClass('eval-qualifier--error')
  })
})
