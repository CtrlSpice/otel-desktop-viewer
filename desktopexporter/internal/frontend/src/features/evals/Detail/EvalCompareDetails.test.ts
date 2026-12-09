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
  it('renders stacked graders without model subtitles, outputs, target, Steps without active-step-banner, hoisted Trace context, collapsed Input, and omits empty Metadata', async () => {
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

    const targetRun = makeRun(
      'run-target',
      'claude-sonnet',
      [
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
              inputTokens: 1_200n,
              outputTokens: 450n,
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
      ],
      { model: 'anthropic-claude-4.6-sonnet' }
    )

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

    // Top Results DetailBubble starts open and collapses cleanly on click.
    const resultsSummary = screen
      .getByText('Results', { selector: 'summary span' })
      .closest('summary')!
    const resultsDetails = resultsSummary.closest('details')!
    expect(resultsDetails.open).toBe(true)

    // Graders stacked with clean single-line header (run name + · base on left, score + delta on right, no model subtitle)
    const graderGroup = screen.getByRole('group', {
      name: 'reward comparison',
    })
    expect(graderGroup.querySelector('.compare-card-sub')).toBeNull()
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
    expect(
      within(targetGradeCard).queryByText('anthropic-claude-4.6-sonnet')
    ).toBeNull()
    expect(within(targetGradeCard).getByText('-0.75')).toBeVisible()
    expect(
      within(graderGroup).getByText('Correctly identified pool exhaustion.')
    ).toBeVisible()
    expect(
      within(graderGroup).getByText('Missed connection pool metric.')
    ).toBeVisible()

    // Stored result error_message rendered with the same run-colour card and backdrop var
    expect(document.querySelector('.eval-details__error-section')).toBeNull()
    const errorGroup = document
      .querySelector('.compare-error-row')!
      .closest<HTMLElement>('[role="group"][aria-label="error_message"]')!
    expect(within(errorGroup).getByText('error_message')).toBeVisible()
    const errorCard = errorGroup.querySelector('.compare-error-row')!
    expect(errorCard).not.toBeNull()
    expect(errorCard.getAttribute('style')).toContain('--run-color: #f0a65b')
    expect(
      within(errorGroup).queryByText('anthropic-claude-4.6-sonnet')
    ).toBeNull()
    expect(
      within(errorGroup).getByText('upstream gateway timeout')
    ).toBeVisible()
    expect(
      within(errorGroup).getByRole('button', {
        name: 'Copy claude-sonnet error_message',
      })
    ).toBeVisible()

    // Outputs + visible shared target (plain output heading, no model subtitles)
    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(outputGroup).toBeVisible()
    expect(within(outputGroup).getByText('output')).toBeVisible()
    expect(within(outputGroup).queryByText('string')).toBeNull()
    expect(
      within(outputGroup).queryByText('anthropic-claude-4.6-sonnet')
    ).toBeNull()
    expect(
      screen.getByText('Timeout before identifying root cause')
    ).toBeVisible()
    expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()

    // Steps DetailBubble starts open with hoisted ErrorNavigationBadge, no active-step-banner, and centered pager
    expect(screen.queryByText('Tokens per step')).toBeNull()
    expect(screen.queryByText('Cost per step')).toBeNull()
    const stepsSummary = screen.getByText('Steps').closest('summary')!
    const stepsDetails = stepsSummary.closest('details')!
    const stepsBubble = stepsDetails.closest('.detail-bubble') as HTMLElement
    expect(stepsDetails.open).toBe(true)
    expect(stepsDetails.querySelector('.active-step-banner')).toBeNull()
    expect(
      within(stepsBubble).getByRole('group', { name: 'Error navigation' })
    ).toHaveTextContent('[1/1 err]')
    const stepsPager = within(stepsBubble).getByRole('group', {
      name: 'step navigation',
    })
    expect(stepsPager).toHaveTextContent('2 / 2 steps')
    const stepFields = within(stepsBubble).getByRole('table', {
      name: 'Selected step fields',
    })
    const stepIdentityRow = within(stepFields).getByRole('group', {
      name: 'step',
    })
    expect(stepIdentityRow).toHaveTextContent('tool')
    expect(stepIdentityRow).toHaveTextContent('claude-sonnet')
    expect(stepIdentityRow).toHaveTextContent('fetch_traces')
    expect(
      within(stepsDetails).getByText('context deadline exceeded')
    ).toBeVisible()

    await fireEvent.click(
      within(stepsPager).getByRole('button', { name: 'Previous step' })
    )
    await waitFor(() => {
      expect(stepsPager).toHaveTextContent('1 / 2 steps')
      expect(
        within(stepFields).getByRole('group', { name: 'step' })
      ).toHaveTextContent('reason')
    })

    // Trace context sits right after Steps and before Input and Metadata, listing differing trace links cleanly
    const traceRegion = screen.getByRole('region', { name: 'Trace context' })
    expect(within(traceRegion).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(
      within(traceRegion).getByRole('link', {
        name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      })
    ).toHaveAttribute(
      'href',
      '/traces/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa?span=2222222222222222'
    )
    expect(
      within(traceRegion).getByRole('link', {
        name: 'Open span 2222222222222222 in trace bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
      })
    ).toHaveAttribute(
      'href',
      '/traces/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb?span=2222222222222222'
    )

    // Empty Metadata is omitted completely when case.metadata and result.extras are null.
    expect(document.querySelector('.compare-metadata-fields')).toBeNull()
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()

    // Section order: Steps -> Trace context -> Input
    const scrollContainer = document.querySelector(
      '.eval-compare-details__scroll'
    ) as HTMLElement
    const stepsWrap = stepsBubble.closest('.eval-compare-details__bubble')!
    const traceWrap = traceRegion.closest('.eval-compare-details__bubble')!
    const inputSummary = screen.getByText('Input').closest('summary')!
    const inputDetails = inputSummary.closest('details')!
    const inputWrap = inputDetails.closest('.eval-compare-details__bubble')!
    expect([...scrollContainer.children].slice(-3)).toEqual([
      stepsWrap,
      traceWrap,
      inputWrap,
    ])

    await fireEvent.click(resultsSummary)
    await waitFor(() => {
      expect(resultsDetails.open).toBe(false)
    })

    // Input collapsed by default, opens on click, and has no repeated inner input row
    expect(inputDetails.open).toBe(false)
    await fireEvent.click(inputSummary)
    await waitFor(() => {
      expect(inputDetails.open).toBe(true)
      expect(screen.getByText('Investigate checkout 500s')).toBeVisible()
    })
    expect(within(inputDetails).queryByRole('table')).not.toBeInTheDocument()
  })

  it('deduplicates shared stored metadata and labels base rows on differing Compare metadata attributes', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'service',
              value: { kind: 'string', value: 'checkout-api' },
            },
            { key: 'region', value: { kind: 'string', value: 'west' } },
          ],
        },
        results: [
          makeResult({
            id: 'res-base',
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'sandbox',
                  value: { kind: 'string', value: 'docker-1' },
                },
                {
                  key: 'region',
                  value: { kind: 'string', value: 'us-west-2' },
                },
              ],
            },
            steps: [makeStep({ id: 's-b', name: 'read_metrics' })],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'service',
              value: { kind: 'string', value: 'checkout-api' },
            },
            { key: 'region', value: { kind: 'string', value: 'west' } },
          ],
        },
        results: [
          makeResult({
            id: 'res-target',
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'sandbox',
                  value: { kind: 'string', value: 'firecracker' },
                },
                {
                  key: 'region',
                  value: { kind: 'string', value: 'ca-central-1' },
                },
              ],
            },
            steps: [makeStep({ id: 's-t', name: 'read_metrics' })],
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

    const metadataFields = document.querySelector(
      '.compare-metadata-fields'
    ) as HTMLElement
    expect(metadataFields).not.toBeNull()
    expect(
      within(metadataFields).queryByRole('group', { name: 'duration' })
    ).toBeNull()
    expect(
      within(metadataFields).queryByRole('group', { name: 'tool_calls' })
    ).toBeNull()
    expect(
      within(metadataFields).queryByRole('group', { name: 'total_tokens' })
    ).toBeNull()
    expect(
      within(metadataFields).queryByRole('group', { name: 'cost' })
    ).toBeNull()
    expect(
      within(metadataFields).queryByRole('group', { name: 'trace_id' })
    ).toBeNull()

    // Shared identical case.metadata attributes render once in the metadata table.
    const sharedTable = within(metadataFields).getByRole('table', {
      name: 'Test case metadata',
    })
    expect(within(sharedTable).getAllByText('checkout-api')).toHaveLength(1)
    expect(within(sharedTable).getAllByText('west')).toHaveLength(1)

    // Differing extras render dot-keyed cards with sr-only labels, floatingTooltip, and visible · base tag.
    const sandboxGroup = within(metadataFields).getByRole('group', {
      name: 'sandbox',
    })
    expect(within(sandboxGroup).getByText('docker-1')).toBeVisible()
    expect(within(sandboxGroup).getByText('firecracker')).toBeVisible()
    expect(within(sandboxGroup).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(within(sandboxGroup).getByText('gpt-5 (base):')).toHaveClass(
      'sr-only'
    )
    expect(within(sandboxGroup).getByText('claude-sonnet:')).toHaveClass(
      'sr-only'
    )

    const sandboxRows = sandboxGroup.querySelectorAll('.dot-metric-row')
    await fireEvent.pointerEnter(sandboxRows[0]!)
    expect(
      document.getElementById('madoromi-floating-tooltip')?.textContent
    ).toBe('gpt-5 · base')
    await fireEvent.pointerEnter(sandboxRows[1]!)
    expect(
      document.getElementById('madoromi-floating-tooltip')?.textContent
    ).toBe('claude-sonnet')
    await fireEvent.pointerLeave(sandboxRows[1]!)

    // Colliding extras key preserves · extras origin badge cleanly separately from shared case metadata.
    const regionGroups = within(metadataFields).getAllByRole('group', {
      name: 'region',
    })
    expect(regionGroups).toHaveLength(2)
    expect(within(regionGroups[0]!).getByText('west')).toBeVisible()
    const extrasRegionGroup = regionGroups[1]!
    expect(within(extrasRegionGroup).getByText('extras')).toBeVisible()
    expect(within(extrasRegionGroup).getByText('us-west-2')).toBeVisible()
    expect(within(extrasRegionGroup).getByText('ca-central-1')).toBeVisible()
  })

  it('renders ONE shared AssociatedTrace after Steps when all compared runs share the same (traceID, spanID)', async () => {
    const baseRun = makeRun(
      'run-base',
      '2026-12-09__sonnet-4.6',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-base',
              traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanID: '2222222222222222',
              steps: [makeStep({ id: 's-b', name: 'read_metrics' })],
            }),
          ],
        }),
      ],
      { model: 'anthropic-claude-4.6-sonnet' }
    )

    const targetRun = makeRun(
      'run-target',
      '2026-12-09__opus-4.7',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-target',
              traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanID: '2222222222222222',
              steps: [makeStep({ id: 's-t', name: 'query_logs' })],
            }),
          ],
        }),
      ],
      { model: 'anthropic-claude-opus-4.7' }
    )

    const model = buildEvalComparison(baseRun, [targetRun])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: new Map([
        ['run-base', '#6e8efb'],
        ['run-target', '#f0a65b'],
      ]),
    })

    const traceRegion = await screen.findByRole('region', {
      name: 'Trace context',
    })
    expect(traceRegion).toHaveClass('trace-context')
    expect(traceRegion.querySelectorAll('.compare-trace-row')).toHaveLength(0)
    expect(
      within(traceRegion).getByRole('link', {
        name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      })
    ).toBeVisible()

    // Model-encoded Harbor names suppress redundant model qualifiers across all detail sections
    expect(screen.queryByRole('list', { name: 'Metadata runs' })).toBeNull()
    expect(screen.queryByText('anthropic-claude-4.6-sonnet')).toBeNull()
    expect(screen.queryByText('anthropic-claude-opus-4.7')).toBeNull()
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
    const stepsSection =
      stepsSummary.closest<HTMLElement>('.eval-steps-bubble')!
    expect(stepsSection.querySelector('.active-step-banner')).toBeNull()
    expect(
      within(stepsSection).queryByRole('group', { name: 'Error navigation' })
    ).toBeNull()
    expect(within(stepsSummary).queryByText(/err/)).toBeNull()
    const stepsPager = within(stepsSection).getByRole('group', {
      name: 'step navigation',
    })
    expect(stepsPager).toHaveTextContent('1 / 1 step')
    const stepFields = within(stepsSection).getByRole('table', {
      name: 'Selected step fields',
    })
    const stepRow = within(stepFields).getByRole('group', { name: 'step' })
    expect(stepRow).toHaveTextContent('query_logs')
    expect(stepRow).toHaveTextContent('gpt-5 · base')

    const traceRegion = screen.getByRole('region', { name: 'Trace context' })
    expect(within(traceRegion).getByText('· experiment')).toBeVisible()
  })

  it('displays verbatim run names cleanly without repeating model subtitles while keeping non-redundant model qualifiers in Metadata cards and raw serialized JSON', async () => {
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

    const stepsBubble = screen
      .getByText('Steps')
      .closest<HTMLElement>('.eval-steps-bubble')!
    expect(
      within(stepsBubble).queryByRole('list', { name: 'Compared runs' })
    ).toBeNull()
    expect(
      within(stepsBubble).getByRole('group', { name: 'step' })
    ).toHaveTextContent('2026-05-05__04-10-26 · base')

    const cardSections = [
      screen.getByRole('group', { name: 'reward comparison' }),
      screen.getByRole('group', { name: 'error_message' }),
      screen.getByRole('group', { name: 'output comparison' }),
    ]

    for (const section of cardSections) {
      const baseName = within(section).getByText('2026-05-05__04-10-26')
      const baseBadge = within(section).getByText('· base')
      expect(baseName).toHaveClass('min-w-0', 'truncate')
      expect(baseBadge).toHaveClass('shrink-0', 'text-secondary')
      expect(
        Boolean(
          baseName.compareDocumentPosition(baseBadge) &
          Node.DOCUMENT_POSITION_FOLLOWING
        )
      ).toBe(true)

      expect(within(section).getByText('2026-05-06__05-20-30')).toBeVisible()
      expect(
        within(section).queryByText('anthropic-claude-4.6-sonnet')
      ).toBeNull()
      expect(within(section).queryByText('deepseek-v4-pro')).toBeNull()
      expect(within(section).queryByText('· gpt-5')).toBeNull()
    }

    const traceSection = screen.getByRole('region', { name: 'Trace context' })
    expect(within(traceSection).getByText('2026-05-05__04-10-26')).toBeVisible()
    expect(within(traceSection).getByText('· base')).toHaveClass(
      'text-secondary'
    )
    expect(within(traceSection).getByText('· experiment')).toBeVisible()
    expect(within(traceSection).getByText('2026-05-06__05-20-30')).toBeVisible()
    expect(within(traceSection).getByText('gpt-5')).toBeVisible()

    expect(document.querySelector('.compare-metadata-fields')).toBeNull()
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()

    const parsed = JSON.parse(serializeEvalComparisonJSON(model, row))
    expect(parsed.runs[0].name).toBe('2026-05-05__04-10-26')
    expect(parsed.runs[1].name).toBe('2026-05-06__05-20-30')
  })

  it('opens collapsed Steps on stepJumpRequest and hydrates step payload via onRequestStepDetail', async () => {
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
      expect(
        screen.getByRole('group', { name: 'step navigation' })
      ).toHaveTextContent('1 / 2 steps')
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

  it('renders simultaneous two-layer grouped bars across all compared runs, hides Tokens | Cost without cost, and selects runs on bar or legend click', async () => {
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

      expect(screen.queryByText('Tokens per step')).toBeNull()
      const stepsSection = screen
        .getByText('Steps')
        .closest<HTMLElement>('.eval-steps-bubble')!
      expect(stepsSection).toBeVisible()

      // Cost is null everywhere, so the metric toggle is completely hidden and zero swatch legends exist.
      expect(
        within(stepsSection).queryByRole('group', { name: 'Step chart metric' })
      ).toBeNull()
      expect(within(stepsSection).queryByText('Input')).toBeNull()
      expect(within(stepsSection).queryByText('Output')).toBeNull()

      // All compared runs' bars render simultaneously as unified-border two-layer capsules in their run colours.
      expect(stepsSection.querySelectorAll('.lc-area')).toHaveLength(0)
      expect(stepsSection.querySelectorAll('.chart-svg circle')).toHaveLength(0)
      const baseBar1 = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      ) as SVGGElement
      const targetBar1 = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m1"]'
      ) as SVGGElement
      const targetBar2 = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m2"]'
      ) as SVGGElement
      expect(baseBar1).not.toBeNull()
      expect(targetBar1).not.toBeNull()
      expect(targetBar2).not.toBeNull()
      expect(baseBar1.getAttribute('style')).toContain('#68a5d5')
      expect(targetBar1.getAttribute('style')).toContain('#bcd943')
      expect(baseBar1.querySelector('clipPath')).toBeNull()
      expect(baseBar1.querySelector('rect.histogram-bar__fill')).not.toBeNull()
      expect(
        targetBar1.querySelector('rect.histogram-bar__fill')
      ).not.toBeNull()
      expect(
        baseBar1.querySelectorAll('rect.histogram-bar__liner')
      ).toHaveLength(0)

      expect(
        within(stepsSection).queryByRole('list', { name: 'Compared runs' })
      ).toBeNull()
      expect(stepsSection.querySelector('.eval-step-chart__top-cue')).toBeNull()

      // Clicking target run's Step 2 bar selects deepseek (2 / 2 steps) while keeping ALL runs' bars visible.
      const plotRoot = stepsSection.querySelector('.lc-root-container')!
      expect(plotRoot).not.toBeNull()
      await fireEvent.click(plotRoot, { clientX: 290, clientY: 64 })
      await waitFor(() => {
        expect(onRequestStepDetail).toHaveBeenCalledWith('run-target', 't-m2')
        const pager = within(stepsSection).getByRole('group', {
          name: 'step navigation',
        })
        expect(pager).toHaveTextContent('2 / 2 steps')
        const stepRow = within(stepsSection).getByRole('group', {
          name: 'step',
        })
        expect(stepRow).toHaveTextContent('deepseek')
        expect(
          stepsSection.querySelector('[data-step-bar="run-target:t-m2"]')
        ).toHaveClass('histogram-bar--pinned')
      })
      expect(
        stepsSection.querySelector('[data-step-bar="run-base:b-m1"]')
      ).not.toBeNull()

      // Clicking base run's Step 1 bar switches the active step back to sonnet · base while keeping all bars visible.
      await fireEvent.click(plotRoot, { clientX: 60, clientY: 64 })
      await waitFor(() => {
        const pager = within(stepsSection).getByRole('group', {
          name: 'step navigation',
        })
        expect(pager).toHaveTextContent('1 / 2 steps')
        const stepRow = within(stepsSection).getByRole('group', {
          name: 'step',
        })
        expect(stepRow).toHaveTextContent('sonnet · base')
        expect(
          stepsSection.querySelector('[data-step-bar="run-target:t-m2"]')
        ).not.toBeNull()
      })
    } finally {
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('marks only failed run bars with small error dots while keeping run colours intact on grouped Compare charts', async () => {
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
              steps: [
                makeStep({
                  id: 'b-m1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'sonnet',
                  totalTokens: 2_000n,
                  inputTokens: 1_500n,
                  outputTokens: 500n,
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
              steps: [
                makeStep({
                  id: 't-m1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'deepseek',
                  hasError: true,
                  errorMessage: 'context limit hit',
                  totalTokens: 3_000n,
                  inputTokens: 2_400n,
                  outputTokens: 600n,
                }),
              ],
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
          ['run-target', '#bcd943'],
        ]),
      })

      const stepsSection = screen
        .getByText('Steps')
        .closest<HTMLElement>('.eval-steps-bubble')!
      // Passing bar keeps its run colour; failed bar paints var(--color-error) directly without overlay pills.
      const baseBar = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      )!
      expect(baseBar.getAttribute('data-step-bar-error')).toBeNull()
      expect(baseBar.getAttribute('style')).toContain('#68a5d5')

      const failedBar = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m1"]'
      )!
      expect(failedBar.getAttribute('data-step-bar-error')).toBe('true')
      expect(failedBar.getAttribute('style')).toContain(
        '--histogram-bar-color: var(--color-error)'
      )
      expect(
        stepsSection.querySelectorAll('rect.eval-step-bar__error-pill')
      ).toHaveLength(0)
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

    // Explicit runDisplayNames override disambiguates labels across comparison cards and Steps legend.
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
    const graderGroup = screen.getByRole('group', { name: 'reward comparison' })
    expect(within(graderGroup).getByText('sonnet (prompt-a)')).toBeVisible()
    expect(within(graderGroup).getByText('gpt-5 (prompt-b)')).toBeVisible()
    expect(
      within(screen.getByRole('group', { name: 'step' })).getByText(
        'sonnet (prompt-a) · base'
      )
    ).toBeVisible()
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

    const traceGroup = screen.getByRole('region', { name: 'Trace context' })
    await waitFor(() => {
      expect(within(traceGroup).getByText('(unavailable)')).toBeVisible()
    })
    // Experiment fallback takes run.traceID + run.spanID, NEVER orphan-entry-span.
    // Stored trace exists while span is missing: links only trace ID without ?span=.
    expect(within(traceGroup).queryByTitle('orphan-entry-span')).toBeNull()
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open trace dddddddddddddddddddddddddddddddd',
      })
    ).toHaveAttribute('href', '/traces/dddddddddddddddddddddddddddddddd')
    expect(
      within(traceGroup).queryByRole('link', { name: /^Open span/ })
    ).toBeNull()
    expect(
      within(traceGroup).getByTitle('eeeeeeeeeeeeeeee').closest('a')
    ).toBeNull()
    // Target trace with spanID=null falls back to trace link without ?span=.
    expect(
      within(traceGroup).getByRole('link', {
        name: 'Open trace ffffffffffffffffffffffffffffffff',
      })
    ).toHaveAttribute('href', '/traces/ffffffffffffffffffffffffffffffff')
  })

  it('renders zero links in trace_id rows when referenced traces are missing from storage', async () => {
    getSpanTimings.mockResolvedValue([])
    getTraceSummary.mockResolvedValue(null)

    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base',
            traceID: 'dddddddddddddddddddddddddddddddd',
            spanID: 'eeeeeeeeeeeeeeee',
          }),
        ],
      }),
    ])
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

    const traceGroup = screen.getByRole('region', { name: 'Trace context' })
    await waitFor(() => {
      expect(within(traceGroup).getAllByText('(unavailable)')).toHaveLength(2)
    })
    expect(within(traceGroup).queryAllByRole('link')).toHaveLength(0)
    expect(
      within(traceGroup).getByTitle('dddddddddddddddddddddddddddddddd')
    ).toBeVisible()
    expect(within(traceGroup).getByTitle('eeeeeeeeeeeeeeee')).toBeVisible()
    expect(
      within(traceGroup).getByTitle('ffffffffffffffffffffffffffffffff')
    ).toBeVisible()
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

    const traceGroup = screen.getByRole('region', { name: 'Trace context' })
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
    expect(within(traceGroup).getByText('· #1')).toBeVisible()
    expect(within(traceGroup).getByText('· #3')).toBeVisible()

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
    expect(within(traceGroup).getByText('· experiment')).toBeVisible()
  })
})
