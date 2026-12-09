// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import EvalCompareDetails from './EvalCompareDetails.svelte'
import {
  buildEvalComparison,
  serializeEvalComparisonJSON,
} from '../eval-compare'
import { renderWithContexts } from '@/test/render-helpers'
import type { SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'

const { copyText, getTraceSummary, getSpanTimings } = vi.hoisted(() => ({
  copyText: vi.fn(),
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
}))

vi.mock('@/utils/clipboard', () => ({
  copyText,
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
    },
  }
})

const defaultTraceSummary: TraceSummary = {
  traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  hasRootSpan: true,
  rootSpan: { name: 'GET /eval', serviceName: 'api' },
  startTime: 1_700_000_000_000_000_000n,
  durationNs: 100_000_000n,
  spanCount: 2,
  errorCount: 0,
}

const defaultSpanTiming: SpanTiming = {
  traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  spanID: '2222222222222222',
  name: 'agent.run',
  serviceName: 'api',
  startTime: 1_700_000_000_000_000_000n,
  endTime: 1_700_000_000_050_000_000n,
  statusCodeValue: 1,
}

beforeEach(() => {
  copyText.mockReset()
  copyText.mockResolvedValue(undefined)
  getTraceSummary.mockReset().mockResolvedValue(defaultTraceSummary)
  getSpanTimings.mockReset().mockResolvedValue([defaultSpanTiming])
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
    explanation: 'Correctly identified pool exhaustion.',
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
    name: 'query_logs',
    status: 'ok',
    errorMessage: null,
    hasError: false,
    input: null,
    output: null,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 240_000_000n,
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
    caseID: 'case-1',
    sourceResultID: null,
    repeatIndex: null,
    ordinal: 0,
    status: 'ok',
    errorMessage: null,
    hasError: false,
    output: { kind: 'string', value: '{"service":"checkout-api"}' },
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 1_200_000_000n,
    inputTokens: 900n,
    outputTokens: 300n,
    totalTokens: 1_200n,
    cost: 0.024,
    costCurrency: 'USD',
    traceID: '11111111111111111111111111111111',
    spanID: '2222222222222222',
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
    id: 'case-1',
    sourceCaseID: null,
    ordinal: 0,
    name: 'checkout-500-spike',
    input: { kind: 'string', value: 'Investigate checkout 500s' },
    target: { kind: 'string', value: 'checkout-api pool exhaustion' },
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
    inputTokens: 900n,
    outputTokens: 300n,
    totalTokens: 1_200n,
    cost: 0.024,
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
    primaryMetric: { name: 'reward', meanScore: 1 },
    traceID: null,
    spanID: null,
    config: null,
    metadata: null,
    graders: ['reward'],
    comparableRunIDs: [],
    cases,
    ...overrides,
  }
}

describe('EvalCompareDetails', () => {
  it('renders legend, stacked graders, error banner, outputs, target, collapsed Steps, Metadata with trace_id, and collapsed Input', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base',
            traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            steps: [makeStep({ id: 's-base', name: 'read_metrics' })],
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-target',
            hasError: true,
            errorMessage: 'upstream gateway timeout',
            output: {
              kind: 'string',
              value: 'Timeout before identifying root cause',
            },
            duration: 2_100_000_000n,
            totalTokens: 1_650n,
            cost: 0.039,
            traceID: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
            grades: [
              makeGrade({
                id: 'g-t1',
                passed: false,
                score: 0.25,
                explanation: 'Missed connection pool metric.',
              }),
            ],
            steps: [
              makeStep({
                id: 's-t1',
                kind: 'model',
                name: 'reason',
                duration: 300_000_000n,
              }),
              makeStep({
                id: 's-t2',
                kind: 'tool',
                name: 'fetch_traces',
                hasError: true,
                errorMessage: 'context deadline exceeded',
              }),
            ],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const row = model.rows[0]
    const colors = new Map([
      ['run-base', '#6e8efb'],
      ['run-target', '#f0a65b'],
    ])

    renderWithContexts(EvalCompareDetails, { model, row, runColors: colors })

    const header = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(within(header).getByText('checkout-500-spike')).toBeVisible()
    expect(
      within(header).queryByLabelText('Compared runs legend')
    ).not.toBeInTheDocument()
    expect(
      within(header).getByRole('button', { name: 'Copy comparison' })
    ).toBeVisible()
    expect(
      within(header).getByRole('button', { name: 'Download comparison' })
    ).toBeVisible()

    // Graders stacked with 2-row cards (Row 1: run name + · base + result; Row 2: subtle model + delta)
    const graderGroup = screen.getByRole('group', {
      name: 'reward comparison',
    })
    const baseGradeCard = within(graderGroup)
      .getByText('· base')
      .closest('.compare-grade-item') as HTMLElement
    const targetGradeCard = within(graderGroup)
      .getByText('claude-sonnet')
      .closest('.compare-grade-item') as HTMLElement
    expect(within(baseGradeCard).getByText('gpt-5')).toBeVisible()
    expect(within(baseGradeCard).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(within(baseGradeCard).getByText(/1\.00.*\(Pass\)/)).toBeVisible()
    expect(within(targetGradeCard).getByText('claude-sonnet')).toBeVisible()
    expect(within(targetGradeCard).getByText('gpt-5')).toBeVisible()
    expect(within(targetGradeCard).getByText('-0.75')).toBeVisible()
    expect(
      within(graderGroup).getByText('Correctly identified pool exhaustion.')
    ).toBeVisible()
    expect(
      within(graderGroup).getByText('Missed connection pool metric.')
    ).toBeVisible()

    // Stored result error_message rendered with the same run-colour card and backdrop var
    expect(document.querySelector('.eval-details__error-section')).toBeNull()
    const errorGroup = screen.getByRole('group', { name: 'error_message' })
    expect(within(errorGroup).getByText('error_message')).toBeVisible()
    const errorCard = errorGroup.querySelector('.compare-error-row')!
    expect(errorCard).not.toBeNull()
    expect(errorCard.getAttribute('style')).toContain('--run-color: #f0a65b')
    expect(
      within(errorGroup).getByText('upstream gateway timeout')
    ).toBeVisible()
    expect(
      within(errorGroup).getByRole('button', {
        name: 'Copy claude-sonnet error_message',
      })
    ).toBeVisible()

    // Outputs + visible shared target (plain output heading)
    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(outputGroup).toBeVisible()
    expect(within(outputGroup).getByText('output')).toBeVisible()
    expect(within(outputGroup).queryByText('string')).toBeNull()
    expect(
      screen.getByText('Timeout before identifying root cause')
    ).toBeVisible()
    expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()

    // Steps DetailBubble starts open with Failed [1] | All switch, 60-slot barcodes, and failed rows
    const stepsSummary = screen.getByText('Steps').closest('summary')!
    const stepsDetails = stepsSummary.closest('details')!
    const stepsBubble = stepsDetails.closest('.detail-bubble') as HTMLElement
    expect(stepsDetails.open).toBe(true)
    expect(
      within(stepsBubble).getByRole('button', { name: 'Failed [1]' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(stepsBubble).getByRole('button', { name: 'All' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(within(stepsDetails).getByText('fetch_traces')).toBeVisible()
    expect(
      within(stepsDetails).getByText('context deadline exceeded')
    ).toBeVisible()
    expect(within(stepsDetails).queryByText('reason')).toBeNull()

    await fireEvent.click(
      within(stepsBubble).getByRole('button', { name: 'All' })
    )
    await waitFor(() => {
      expect(within(stepsDetails).getByText('reason')).toBeVisible()
    })

    // Metadata with duration, Tool calls, total_tokens, cost, trace_id link
    const durationGroup = screen.getByRole('group', { name: 'duration' })
    expect(durationGroup).toBeVisible()
    expect(within(durationGroup).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(within(durationGroup).getByText('gpt-5')).toBeVisible()
    expect(within(durationGroup).getByText('claude-sonnet')).toBeVisible()
    expect(within(durationGroup).getByText('· gpt-5')).toBeVisible()
    expect(screen.getByRole('group', { name: 'Tool calls' })).toBeVisible()
    expect(screen.getByRole('group', { name: 'total_tokens' })).toBeVisible()
    expect(screen.getByRole('group', { name: 'cost' })).toBeVisible()
    const traceIDGroup = screen.getByRole('group', { name: 'trace_id' })
    expect(within(traceIDGroup).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(
      screen.getByRole('link', {
        name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      })
    ).toHaveAttribute(
      'href',
      '/traces/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa?span=2222222222222222'
    )

    // Input collapsed by default, opens on click, and has no repeated inner input row
    const inputSummary = screen.getByText('Input').closest('summary')!
    const inputDetails = inputSummary.closest('details')!
    expect(inputDetails.open).toBe(false)
    await fireEvent.click(inputSummary)
    await waitFor(() => {
      expect(inputDetails.open).toBe(true)
      expect(screen.getByText('Investigate checkout 500s')).toBeVisible()
    })
    expect(within(inputDetails).queryByRole('table')).not.toBeInTheDocument()
  })

  it('retains displayed comparison for Copy during refresh loading', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [makeCase()])
    const targetRun = makeRun('run-target', 'claude-sonnet', [makeCase()])
    const model = buildEvalComparison(baseRun, [targetRun])
    const row = model.rows[0]
    const colors = new Map([
      ['run-base', '#6e8efb'],
      ['run-target', '#f0a65b'],
    ])

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row,
      runColors: colors,
      loading: false,
    })

    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: null,
        row: null,
        runColors: colors,
        loading: true,
      },
    })

    expect(screen.getByText('checkout-500-spike')).toBeVisible()
    expect(serializeEvalComparisonJSON(model, row)).toContain(
      'checkout-500-spike'
    )

    const copyBtn = screen.getByRole('button', { name: 'Copy comparison' })
    await fireEvent.click(copyBtn)

    await waitFor(() => {
      expect(copyText).toHaveBeenCalledTimes(1)
    })
    expect(copyText.mock.calls[0]?.[0]).toContain('checkout-500-spike')
  })

  it('toggles run colour backdrops with PaintBucketIcon and preserves state across test case selection', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({ id: 'case-1', name: 'checkout-500-spike', ordinal: 0 }),
      makeCase({ id: 'case-2', name: 'cart-timeout', ordinal: 1 }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({ id: 'case-1', name: 'checkout-500-spike', ordinal: 0 }),
      makeCase({ id: 'case-2', name: 'cart-timeout', ordinal: 1 }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#6e8efb'],
      ['run-target', '#f0a65b'],
    ])

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: colors,
    })

    const rootEl = document.querySelector('.eval-compare-details')
    expect(rootEl).not.toHaveClass('eval-compare-details--plain')

    const toggleOff = screen.getByRole('button', {
      name: 'Hide run colour backdrops',
    })
    expect(toggleOff).toHaveAttribute('aria-pressed', 'true')

    await fireEvent.click(toggleOff)

    expect(rootEl).toHaveClass('eval-compare-details--plain')
    const toggleOn = screen.getByRole('button', {
      name: 'Show run colour backdrops',
    })
    expect(toggleOn).toHaveAttribute('aria-pressed', 'false')

    // Switching test case row preserves OFF state
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
      },
    })

    expect(screen.getByText('cart-timeout')).toBeVisible()
    expect(rootEl).toHaveClass('eval-compare-details--plain')
    expect(
      screen.getByRole('button', { name: 'Show run colour backdrops' })
    ).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(
      screen.getByRole('button', { name: 'Show run colour backdrops' })
    )
    expect(rootEl).not.toHaveClass('eval-compare-details--plain')
    expect(
      screen.getByRole('button', { name: 'Hide run colour backdrops' })
    ).toHaveAttribute('aria-pressed', 'true')
  })

  it('distinguishes experiment trace_id origin and hides Steps badge when zero step errors exist', () => {
    const baseRun = makeRun(
      'run-base',
      'gpt-5',
      [
        makeCase({
          results: [
            makeResult({
              traceID: null,
              steps: [makeStep({ id: 's-ok', hasError: false })],
            }),
          ],
        }),
      ],
      { traceID: 'dddddddddddddddddddddddddddddddd' }
    )
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'r-t',
            traceID: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
            steps: [makeStep({ id: 's-ok-2', hasError: false })],
          }),
        ],
      }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#6e8efb'],
      ['run-target', '#f0a65b'],
    ])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: colors,
    })

    const stepsSummary = screen.getByText('Steps').closest('summary')!
    const stepsBubble = stepsSummary.closest<HTMLElement>('.detail-bubble')!
    expect(
      within(stepsBubble).queryByRole('group', { name: 'Step filter' })
    ).toBeNull()
    expect(within(stepsSummary).queryByText(/err/)).toBeNull()
    expect(screen.getByText('query_logs')).toBeVisible()

    const traceGroup = screen.getByRole('group', { name: 'trace_id' })
    expect(within(traceGroup).getByText('experiment ·')).toBeVisible()
  })

  it('displays verbatim run names followed by subtle model qualifiers across all compare detail sections while keeping serialized JSON raw', async () => {
    const baseRun = makeRun(
      'run-base',
      '2026-05-05__04-10-26',
      [
        makeCase({
          id: 'uuid-base',
          sourceCaseID: 'orca-bench/task-1',
          results: [
            makeResult({
              id: 'res-base',
              hasError: true,
              errorMessage: 'base timeout',
              traceID: null,
              steps: [makeStep({ id: 's-b', name: 'base_step' })],
            }),
          ],
        }),
      ],
      {
        model: 'anthropic-claude-4.6-sonnet',
        traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      }
    )
    const targetRun = makeRun(
      'run-target',
      '2026-05-06__05-20-30',
      [
        makeCase({
          id: 'uuid-cand',
          sourceCaseID: 'orca-bench/task-1',
          results: [
            makeResult({
              id: 'res-cand',
              hasError: true,
              errorMessage: 'target timeout',
              traceID: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
              steps: [makeStep({ id: 's-t', name: 'target_step' })],
            }),
          ],
        }),
      ],
      { model: 'deepseek-v4-pro' }
    )
    const sameModelRun = makeRun(
      'run-same',
      'gpt-5',
      [
        makeCase({
          id: 'uuid-same',
          sourceCaseID: 'orca-bench/task-1',
          results: [
            makeResult({
              id: 'res-same',
              traceID: 'cccccccccccccccccccccccccccccccc',
              steps: [],
            }),
          ],
        }),
      ],
      { model: 'gpt-5' }
    )
    const model = buildEvalComparison(baseRun, [targetRun, sameModelRun])
    const row = model.rows[0]
    const colors = new Map([
      ['run-base', '#6e8efb'],
      ['run-target', '#f0a65b'],
      ['run-same', '#7bc6c4'],
    ])

    renderWithContexts(EvalCompareDetails, { model, row, runColors: colors })

    const cardSections = [
      screen.getByRole('group', { name: 'reward comparison' }),
      screen.getByRole('group', { name: 'error_message' }),
      screen.getByRole('group', { name: 'output comparison' }),
      screen.getByText('Steps').closest<HTMLElement>('.detail-bubble')!,
    ]

    for (const section of cardSections) {
      const baseName = within(section).getByText('2026-05-05__04-10-26')
      const baseBadge = within(section).getByText('· base')
      const baseModel = within(section).getByText('anthropic-claude-4.6-sonnet')
      expect(baseName).toHaveClass('min-w-0', 'truncate')
      expect(baseBadge).toHaveClass('shrink-0', 'text-secondary')
      expect(
        Boolean(
          baseName.compareDocumentPosition(baseBadge) &
          Node.DOCUMENT_POSITION_FOLLOWING
        )
      ).toBe(true)
      expect(
        Boolean(
          baseBadge.compareDocumentPosition(baseModel) &
          Node.DOCUMENT_POSITION_FOLLOWING
        )
      ).toBe(true)

      expect(within(section).getByText('2026-05-06__05-20-30')).toBeVisible()
      expect(within(section).getByText('deepseek-v4-pro')).toBeVisible()
      expect(within(section).queryByText('· gpt-5')).toBeNull()
    }

    const traceSection = screen.getByRole('group', { name: 'trace_id' })
    expect(
      within(traceSection).getByText('· anthropic-claude-4.6-sonnet')
    ).toBeVisible()
    expect(within(traceSection).getByText('· base')).toHaveClass(
      'text-secondary'
    )

    const parsed = JSON.parse(serializeEvalComparisonJSON(model, row))
    expect(parsed.runs[0].name).toBe('2026-05-05__04-10-26')
    expect(parsed.runs[1].name).toBe('2026-05-06__05-20-30')
  })

  it('opens collapsed Steps, switches to All on healthy step pill jump, and hydrates step payload via onRequestStepDetail', async () => {
    const baseRun = makeRun('run-base', 'sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-b',
            steps: [
              makeStep({
                id: 's-ok',
                ordinal: 0,
                kind: 'tool',
                name: 'read_metrics',
                input: null,
                output: null,
              }),
              makeStep({
                id: 's-err',
                ordinal: 1,
                kind: 'tool',
                name: 'fetch_traces',
                hasError: true,
                errorMessage: 'timeout',
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'gpt-5', [makeCase()])
    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#bcd943'],
    ])
    const onRequestStepDetail = vi.fn()
    const hydrated = new Map()

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: colors,
      hydratedStepPayloads: hydrated,
      onRequestStepDetail,
    })

    // Collapse Steps first to prove pill jump re-opens it cleanly
    const stepsSummary = screen.getByText('Steps').closest('summary')!
    const stepsDetails = stepsSummary.closest('details')!
    await fireEvent.click(stepsSummary)
    expect(stepsDetails.open).toBe(false)

    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[0],
        runColors: colors,
        hydratedStepPayloads: hydrated,
        onRequestStepDetail,
        stepJumpRequest: {
          nonce: 1,
          runID: 'run-base',
          caseID: 'case-1',
          resultID: 'res-b',
          startIndex: 0,
          endIndex: 1,
        },
      },
    })

    await waitFor(() => {
      const updatedDetails = screen.getByText('Steps').closest('details')!
      expect(updatedDetails.open).toBe(true)
      expect(screen.getByText('read_metrics')).toBeVisible()
    })
    expect(onRequestStepDetail).toHaveBeenCalledWith('run-base', 's-ok')

    const updatedHydrated = new Map([
      [
        'run-base:s-ok',
        {
          runID: 'run-base',
          caseID: 'case-1',
          resultID: 'res-b',
          step: makeStep({
            id: 's-ok',
            ordinal: 0,
            kind: 'tool',
            name: 'read_metrics',
            input: {
              kind: 'string',
              value: 'kubectl top pods --namespace prod',
            },
          }),
        },
      ],
    ])
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[0],
        runColors: colors,
        hydratedStepPayloads: updatedHydrated,
        onRequestStepDetail,
      },
    })
    expect(screen.getByText('kubectl top pods --namespace prod')).toBeVisible()
  })

  it('renders multi-run Tokens per step Splines with assigned runColours, omits Cost when null, and jumps on point click', async () => {
    const widthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(360)
    const heightSpy = vi
      .spyOn(HTMLElement.prototype, 'clientHeight', 'get')
      .mockReturnValue(176)

    try {
      const baseRun = makeRun('run-base', 'sonnet', [
        makeCase({
          results: [
            makeResult({
              id: 'res-b',
              cost: null,
              costCurrency: null,
              steps: [
                makeStep({
                  id: 'b-m1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'sonnet',
                  totalTokens: 5_000n,
                  inputTokens: 4_000n,
                  outputTokens: 1_000n,
                  cost: null,
                  costCurrency: null,
                }),
                makeStep({
                  id: 'b-t1',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'search_traces',
                  totalTokens: null,
                  cost: null,
                }),
              ],
            }),
          ],
        }),
      ])
      const targetRun = makeRun('run-target', 'deepseek', [
        makeCase({
          results: [
            makeResult({
              id: 'res-t',
              cost: null,
              costCurrency: null,
              steps: [
                makeStep({
                  id: 't-m1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'deepseek',
                  totalTokens: 3_200n,
                  inputTokens: 2_500n,
                  outputTokens: 700n,
                  cost: null,
                  costCurrency: null,
                }),
                makeStep({
                  id: 't-m2',
                  ordinal: 1,
                  kind: 'model',
                  name: 'deepseek',
                  totalTokens: 4_100n,
                  inputTokens: 3_100n,
                  outputTokens: 1_000n,
                  cost: null,
                  costCurrency: null,
                }),
              ],
            }),
          ],
        }),
      ])

      const model = buildEvalComparison(baseRun, [targetRun])
      const colors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#bcd943'],
      ])
      const onRequestStepDetail = vi.fn()

      renderWithContexts(EvalCompareDetails, {
        model,
        row: model.rows[0],
        runColors: colors,
        onRequestStepDetail,
      })

      const chartBubble = screen
        .getByText('Tokens per step')
        .closest<HTMLElement>('.detail-bubble')!
      expect(chartBubble).toBeVisible()
      const metricToggle = within(chartBubble).getByRole('group', {
        name: 'Step chart metric',
      })
      expect(
        within(metricToggle).getByRole('button', { name: 'Total' })
      ).toHaveAttribute('aria-pressed', 'true')
      expect(
        within(metricToggle).getByRole('button', { name: 'Input' })
      ).toHaveAttribute('aria-pressed', 'false')
      expect(
        within(metricToggle).getByRole('button', { name: 'Output' })
      ).toHaveAttribute('aria-pressed', 'false')
      expect(
        within(metricToggle).queryByRole('button', { name: 'Cost' })
      ).toBeNull()

      // Switch to Output and confirm active tab updates without losing multi-run Splines.
      await fireEvent.click(
        within(metricToggle).getByRole('button', { name: 'Output' })
      )
      expect(
        within(metricToggle).getByRole('button', { name: 'Output' })
      ).toHaveAttribute('aria-pressed', 'true')
      await fireEvent.click(
        within(metricToggle).getByRole('button', { name: 'Total' })
      )

      // Compare mode uses multi-line Splines (zero overlapping Area fills).
      expect(chartBubble.querySelectorAll('.lc-area')).toHaveLength(0)
      const baseSpline = chartBubble.querySelector(
        'path[data-series-key="case-1:run-base"]'
      )
      const targetSpline = chartBubble.querySelector(
        'path[data-series-key="case-1:run-target"]'
      )
      expect(baseSpline).toHaveAttribute('stroke', '#68a5d5')
      expect(targetSpline).toHaveAttribute('stroke', '#bcd943')
      // Clean compare lines omit permanent beaded circles on multi-point series,
      // while 1-point series (run-base) render a visible single-point marker.
      expect(
        chartBubble.querySelectorAll('circle.eval-step-chart__single-point')
      ).toHaveLength(1)
      expect(
        chartBubble.querySelector(
          'circle.eval-step-chart__single-point[data-step-point="run-base:b-m1"]'
        )
      ).not.toBeNull()
      expect(
        chartBubble.querySelector('circle[data-step-point="run-target:t-m1"]')
      ).toBeNull()

      const compareLegend = within(chartBubble).getByRole('list', {
        name: 'Runs',
      })
      expect(within(compareLegend).getByText('sonnet')).toBeVisible()
      expect(within(compareLegend).getByText('· base')).toBeVisible()
      expect(within(compareLegend).getByText('deepseek')).toBeVisible()

      const plotRoot = chartBubble.querySelector('.lc-root-container')!
      expect(plotRoot).not.toBeNull()
      await fireEvent.click(plotRoot, { clientX: 348, clientY: 42 })
      expect(onRequestStepDetail).toHaveBeenCalledWith('run-target', 't-m2')
      await waitFor(() => {
        expect(
          chartBubble.querySelector('circle[data-step-point="run-target:t-m2"]')
        ).not.toBeNull()
      })
    } finally {
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('consumes matching stepJumpRequest via onConsumeStepJump and ignores jumps for another case', async () => {
    const baseRun = makeRun('run-base', 'sonnet', [
      makeCase({
        id: 'c-1',
        results: [
          makeResult({
            id: 'res-b',
            caseID: 'c-1',
            steps: [
              makeStep({ id: 'b-s1', ordinal: 0, kind: 'tool', name: 'grep' }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'c-2',
        name: 'other-case',
        results: [
          makeResult({
            id: 'res-b2',
            caseID: 'c-2',
            steps: [
              makeStep({ id: 'b-s2', ordinal: 0, kind: 'tool', name: 'cat' }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'gpt-5', [
      makeCase({ id: 'c-1' }),
      makeCase({ id: 'c-2', name: 'other-case' }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#bcd943'],
    ])
    const onConsumeStepJump = vi.fn()

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: colors,
      stepJumpRequest: {
        nonce: 7,
        runID: 'run-base',
        caseID: 'c-2',
        resultID: 'res-b2',
        startIndex: 0,
        endIndex: 1,
      },
      onConsumeStepJump,
    })

    // Jump for c-2 must NOT fire or consume while viewing c-1.
    expect(onConsumeStepJump).not.toHaveBeenCalled()

    // Switching row to c-2 matches and consumes nonce 7 once.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
        stepJumpRequest: {
          nonce: 7,
          runID: 'run-base',
          caseID: 'c-2',
          resultID: 'res-b2',
          startIndex: 0,
          endIndex: 1,
        },
        onConsumeStepJump,
      },
    })
    await waitFor(() => {
      expect(onConsumeStepJump).toHaveBeenCalledTimes(1)
      expect(onConsumeStepJump).toHaveBeenCalledWith(7)
    })

    // Transient refresh errors render inline alert + Retry while preserving the displayed comparison.
    const onRetry = vi.fn()
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
        error: 'Could not refresh comparison details.',
        onRetry,
      },
    })
    const alert = screen.getByRole('alert')
    expect(alert.textContent).toContain('Could not refresh comparison details.')
    expect(screen.getByText('other-case')).toBeVisible()
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledOnce()

    // Explicit runDisplayNames override disambiguates metric-row labels consistently with the workspace drawer.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
        runDisplayNames: new Map([
          ['run-base', 'sonnet (prompt-a)'],
          ['run-target', 'gpt-5 (prompt-b)'],
        ]),
      },
    })
    expect(
      within(screen.getByRole('group', { name: 'Tool calls' })).queryByText(
        'sonnet (prompt-a)'
      )
    ).toBeDefined()
    view.unmount()
  })

  it('uses atomic (traceID, spanID) pairs in trace_id rows without mixing orphan result spans or dropping unavailable states', async () => {
    getSpanTimings.mockResolvedValue([])
    getTraceSummary.mockResolvedValue({ ...defaultTraceSummary })

    const baseRun = makeRun(
      'run-base',
      'gpt-5',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-base',
              traceID: null,
              spanID: 'orphan-entry-span',
            }),
          ],
        }),
      ],
      {
        traceID: 'dddddddddddddddddddddddddddddddd',
        spanID: 'eeeeeeeeeeeeeeee',
      }
    )
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-target',
            traceID: 'ffffffffffffffffffffffffffffffff',
            spanID: null,
          }),
        ],
      }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ]),
    })

    const traceGroup = screen.getByRole('group', { name: 'trace_id' })
    await waitFor(() => {
      expect(within(traceGroup).getByText('(unavailable)')).toBeVisible()
    })
    // Experiment fallback takes run.traceID + run.spanID, NEVER orphan-entry-span.
    expect(within(traceGroup).queryByTitle('orphan-entry-span')).toBeNull()
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open span eeeeeeeeeeeeeeee in trace dddddddddddddddddddddddddddddddd',
      })
    ).toHaveAttribute(
      'href',
      '/traces/dddddddddddddddddddddddddddddddd?span=eeeeeeeeeeeeeeee'
    )
    // Target trace with spanID=null falls back to trace link without ?span=.
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open trace ffffffffffffffffffffffffffffffff',
      })
    ).toHaveAttribute('href', '/traces/ffffffffffffffffffffffffffffffff')
  })

  it('lists every repeat atomic (traceID, spanID) pair in trace_id rows and only falls back to experiment when none exist', async () => {
    getSpanTimings.mockResolvedValue([defaultSpanTiming])
    getTraceSummary.mockResolvedValue({ ...defaultTraceSummary })

    const baseRun = makeRun(
      'run-base',
      'gpt-5',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-b1',
              repeatIndex: 0,
              traceID: '11111111111111111111111111111111',
              spanID: 'span-r1',
              steps: [makeStep({ id: 's-b1' })],
            }),
            makeResult({
              id: 'res-b2',
              repeatIndex: 1,
              traceID: null,
              spanID: 'orphan-r2-span',
              steps: [makeStep({ id: 's-b2' })],
            }),
            makeResult({
              id: 'res-b3',
              repeatIndex: 2,
              traceID: '22222222222222222222222222222222',
              spanID: 'span-r3',
              steps: [makeStep({ id: 's-b3' })],
            }),
          ],
        }),
      ],
      {
        traceID: 'dddddddddddddddddddddddddddddddd',
        spanID: 'eeeeeeeeeeeeeeee',
      }
    )
    const targetRun = makeRun(
      'run-target',
      'claude-sonnet',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-t1',
              repeatIndex: 0,
              traceID: null,
              spanID: 'orphan-t1-span',
              steps: [makeStep({ id: 's-t1' })],
            }),
            makeResult({
              id: 'res-t2',
              repeatIndex: 1,
              traceID: null,
              spanID: null,
              steps: [makeStep({ id: 's-t2' })],
            }),
          ],
        }),
      ],
      {
        traceID: '99999999999999999999999999999999',
        spanID: '8888888888888888',
      }
    )

    const model = buildEvalComparison(baseRun, [targetRun])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ]),
    })

    const traceGroup = screen.getByRole('group', { name: 'trace_id' })
    expect(within(traceGroup).queryByTitle('orphan-r2-span')).toBeNull()
    expect(within(traceGroup).queryByTitle('orphan-t1-span')).toBeNull()

    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open span span-r1 in trace 11111111111111111111111111111111',
      })
    ).toHaveAttribute(
      'href',
      '/traces/11111111111111111111111111111111?span=span-r1'
    )
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open span span-r3 in trace 22222222222222222222222222222222',
      })
    ).toHaveAttribute(
      'href',
      '/traces/22222222222222222222222222222222?span=span-r3'
    )
    expect(within(traceGroup).getByText('#1 ·')).toBeVisible()
    expect(within(traceGroup).getByText('#3 ·')).toBeVisible()

    // Base run has case-level result traces so it does not emit an experiment fallback row.
    expect(
      within(traceGroup).queryByRole('link', {
        name: 'Open span eeeeeeeeeeeeeeee in trace dddddddddddddddddddddddddddddddd',
      })
    ).toBeNull()

    // Target run has zero valid result traces so it falls back atomically to experiment trace+span.
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open span 8888888888888888 in trace 99999999999999999999999999999999',
      })
    ).toHaveAttribute(
      'href',
      '/traces/99999999999999999999999999999999?span=8888888888888888'
    )
    expect(within(traceGroup).getByText('experiment ·')).toBeVisible()
  })
})
