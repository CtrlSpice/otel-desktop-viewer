// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { foldedRanges } from '@codemirror/language'
import EvalCompareDetails from './EvalCompareDetails.svelte'
import CompareStepTintedCard from './CompareStepTintedCard.svelte'
import { jsonEditorView } from '@/test/json-editor-helpers'
import {
  buildEvalComparison,
  serializeEvalComparisonJSON,
} from '../eval-compare'
import { renderWithContexts } from '@/test/render-helpers'
import { clearEvalTelemetryCache } from '../eval-telemetry-links'
import type { LogSummary, SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'

const {
  copyText,
  getTraceSummary,
  getSpanTimings,
  getTraceLogSummaries,
  getSpanLogs,
} = vi.hoisted(() => ({
  copyText: vi.fn(),
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
  getTraceLogSummaries: vi.fn(),
  getSpanLogs: vi.fn(),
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
      getTraceLogSummaries,
      getSpanLogs,
    },
  }
})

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
  spanId: '2222222222222222',
  name: 'agent.run',
  serviceName: 'api',
  startTime: 1_700_000_000_000_000_000n,
  endTime: 1_700_000_000_050_000_000n,
  statusCodeValue: 1,
}

beforeEach(() => {
  clearEvalTelemetryCache()
  copyText.mockReset()
  copyText.mockResolvedValue(undefined)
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
    explanation: 'Correctly identified pool exhaustion.',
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
    traceId: null,
    spanId: null,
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
    traceId: '11111111111111111111111111111111',
    spanId: '2222222222222222',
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
    traceId: null,
    spanId: null,
    config: null,
    metadata: null,
    graders: ['reward'],
    comparableRunIDs: [],
    cases,
    ...overrides,
  }
}

describe('EvalCompareDetails', () => {
  it('renders two-section layout with inline input and stacked graders, omits empty metadata, and renders Steps without active-step-banner', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base',
            traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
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
              traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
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
    expect(
      within(header).getByText('Results', { selector: 'summary span' })
    ).toBeVisible()
    expect(
      within(header).queryByLabelText('Compared runs legend')
    ).not.toBeInTheDocument()
    expect(
      within(header).getByRole('button', { name: 'Copy comparison' })
    ).toBeVisible()
    expect(
      within(header).getByRole('button', { name: 'Download comparison' })
    ).toBeVisible()

    // Top collapsible DetailBubble is labeled "Results".
    const topSummary = screen
      .getByText('Results', { selector: 'summary span' })
      .closest('summary')!
    const topDetails = topSummary.closest('details')!
    expect(topDetails.open).toBe(true)

    const backdropBtn = within(header).getByRole('button', {
      name: 'Hide run colour backdrops',
    })
    await fireEvent.click(backdropBtn)
    expect(topDetails.open).toBe(true)
    await fireEvent.click(
      within(header).getByRole('button', { name: 'Show run colour backdrops' })
    )

    await fireEvent.click(topSummary)
    await waitFor(() => {
      expect(topDetails.open).toBe(false)
    })
    await fireEvent.click(topSummary)
    await waitFor(() => {
      expect(topDetails.open).toBe(true)
    })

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

    // Trace context section is removed; traces and correlated logs live in-situ on rows and graders.
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()

    // Empty Metadata is omitted completely when case.metadata and result.extras are null.
    expect(document.querySelector('.compare-metadata-fields')).toBeNull()
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()

    // Section order: exactly two DetailBubble sections (Results -> Steps) with shared input inline inside Results.
    const scrollContainer = document.querySelector(
      '.detail-stack'
    ) as HTMLElement
    const topWrap = topDetails.closest<HTMLElement>(
      '[data-detail-section="results"]'
    )!
    const stepsWrap = stepsBubble.closest('[data-detail-section="steps"]')!
    expect([...scrollContainer.children]).toEqual([topWrap, stepsWrap])
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()

    const sharedInputTable = within(topWrap).getByRole('table', {
      name: 'Test case input',
    })
    expect(
      within(sharedInputTable).getByText('Investigate checkout 500s')
    ).toBeVisible()
    expect(
      within(sharedInputTable).getByRole('button', { name: 'Copy input' })
    ).toBeVisible()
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

    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    const resultsWrap = document.querySelector(
      '[data-detail-section="results"]'
    ) as HTMLElement
    const metadataFields = resultsWrap.querySelector(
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

    // Shared identical case.metadata attributes render once in the inline metadata table with origin.
    const sharedTable = within(metadataFields).getByRole('table', {
      name: 'Test case metadata',
    })
    expect(within(sharedTable).getAllByText('checkout-api')).toHaveLength(1)
    expect(within(sharedTable).getAllByText('west')).toHaveLength(1)
    expect(
      within(sharedTable).getByRole('button', {
        name: 'Copy service (metadata)',
      })
    ).toBeVisible()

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

  it('omits Trace context and keeps non-redundant model subtitles suppressed across compared runs', async () => {
    const baseRun = makeRun(
      'run-base',
      '2026-12-09__sonnet-4.6',
      [
        makeCase({
          results: [
            makeResult({
              id: 'res-base',
              traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanId: '2222222222222222',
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
              traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanId: '2222222222222222',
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

    expect(
      screen.getByText('Results', { selector: 'summary span' })
    ).toBeVisible()
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()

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

    expect(
      screen.getByText('Results', { selector: 'summary span' })
    ).toBeVisible()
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
      makeCase({
        id: 'case-2',
        name: 'cart-timeout',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-cart-base',
            caseID: 'case-2',
            output: { kind: 'string', value: 'cart-timeout output' },
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({ id: 'case-1', name: 'checkout-500-spike', ordinal: 0 }),
      makeCase({
        id: 'case-2',
        name: 'cart-timeout',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-cart-target',
            caseID: 'case-2',
            output: { kind: 'string', value: 'cart-timeout output' },
          }),
        ],
      }),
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

    expect(screen.getAllByText('cart-timeout output')).toHaveLength(2)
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

  it('hides Steps error badge when zero step errors exist and omits Trace context', () => {
    const baseRun = makeRun(
      'run-base',
      'gpt-5',
      [
        makeCase({
          results: [
            makeResult({
              traceId: null,
              steps: [makeStep({ id: 's-ok', hasError: false })],
            }),
          ],
        }),
      ],
      { traceId: 'dddddddddddddddddddddddddddddddd' }
    )
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'r-t',
            traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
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
    const stepsSection = stepsSummary.closest<HTMLElement>(
      '[data-detail-section="steps"]'
    )!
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
    expect(stepRow).not.toHaveTextContent('gpt-5 · base')
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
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
              traceId: null,
              steps: [makeStep({ id: 's-b', name: 'base_step' })],
            }),
          ],
        }),
      ],
      {
        model: 'anthropic-claude-4.6-sonnet',
        traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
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
              traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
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
              traceId: 'cccccccccccccccccccccccccccccccc',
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
      .closest<HTMLElement>('[data-detail-section="steps"]')!
    expect(
      within(stepsBubble).queryByRole('list', { name: 'Compared runs' })
    ).toBeNull()
    const stepGroup = within(stepsBubble).getByRole('group', { name: 'step' })
    expect(
      within(stepGroup).getByText('2026-05-05__04-10-26 (base):')
    ).toHaveClass('sr-only')
    expect(within(stepGroup).getByText('base_step')).toBeVisible()
    expect(within(stepGroup).getByText('· base')).toHaveClass('text-secondary')
    expect(within(stepGroup).getByText('2026-05-06__05-20-30:')).toHaveClass(
      'sr-only'
    )
    expect(within(stepGroup).getByText('target_step')).toBeVisible()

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

    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()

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
        .closest<HTMLElement>('[data-detail-section="steps"]')!
      expect(stepsSection).toBeVisible()

      // Cost is null everywhere, so the in-axis metric renders as plain text without a dropdown trigger and zero swatch legends exist.
      expect(
        within(stepsSection).queryByRole('button', { name: /Tokens/ })
      ).toBeNull()
      expect(within(stepsSection).getByText('Tokens')).toBeVisible()
      expect(within(stepsSection).queryByText('Input')).toBeNull()
      expect(within(stepsSection).queryByText('Output')).toBeNull()

      // All compared runs render crisp continuous trajectories (or solo dots) in their run colours with zero area fills.
      expect(stepsSection.querySelectorAll('.lc-area')).toHaveLength(0)
      expect(stepsSection.querySelectorAll('.eval-step-area')).toHaveLength(0)
      expect(
        stepsSection.querySelectorAll('rect.histogram-bar__fill')
      ).toHaveLength(0)
      const targetLine = stepsSection.querySelector(
        'path.eval-step-line[data-step-series="case-1:run-target"]'
      ) as SVGPathElement
      expect(targetLine).not.toBeNull()
      expect(targetLine.getAttribute('stroke')).toBe('#bcd943')
      expect(targetLine.getAttribute('fill')).toBe('none')

      const baseSoloDot = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      ) as SVGCircleElement
      expect(baseSoloDot).not.toBeNull()
      expect(baseSoloDot.tagName.toLowerCase()).toBe('circle')
      expect(baseSoloDot.getAttribute('style')).toContain('#68a5d5')

      expect(
        within(stepsSection).queryByRole('list', { name: 'Compared runs' })
      ).toBeNull()
      expect(stepsSection.querySelector('.eval-step-chart__top-cue')).toBeNull()

      // Clicking Step 2 selects Step 2 (2 / 2 steps) while keeping ALL runs' series visible.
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
        ).toHaveClass('eval-step-dot--pinned')
      })
      expect(
        stepsSection.querySelector('[data-step-bar="run-base:b-m1"]')
      ).not.toBeNull()

      // Clicking Step 1 near the top (y=36) snaps to base run (higher or preferred); clicking Step 1 selects Step 1 across both runs.
      await fireEvent.click(plotRoot, { clientX: 60, clientY: 64 })
      await waitFor(() => {
        const pager = within(stepsSection).getByRole('group', {
          name: 'step navigation',
        })
        expect(pager).toHaveTextContent('1 / 2 steps')
        const stepRow = within(stepsSection).getByRole('group', {
          name: 'step',
        })
        expect(within(stepRow).getByText('sonnet (base):')).toHaveClass(
          'sr-only'
        )
        expect(within(stepRow).getByText('· base')).toHaveClass(
          'text-secondary'
        )
        expect(within(stepRow).getByText('deepseek:')).toHaveClass('sr-only')
        expect(
          stepsSection.querySelector(
            'path.eval-step-line[data-step-series="case-1:run-target"]'
          )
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
        .closest<HTMLElement>('[data-detail-section="steps"]')!
      // Passing point keeps its run colour; failed step paints a red error dot directly.
      const baseDot = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      )!
      expect(baseDot.tagName.toLowerCase()).toBe('circle')
      expect(baseDot.getAttribute('data-step-bar-error')).toBeNull()
      expect(baseDot.getAttribute('style')).toContain('#68a5d5')

      const failedDot = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m1"]'
      )!
      expect(failedDot.tagName.toLowerCase()).toBe('circle')
      expect(failedDot).toHaveClass('eval-step-error-dot')
      expect(failedDot.getAttribute('data-step-bar-error')).toBe('true')
      expect(failedDot.getAttribute('style')).toContain(
        '--step-dot-color: var(--color-error)'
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
            output: { kind: 'string', value: 'other-case output' },
            steps: [
              makeStep({ id: 'b-s2', ordinal: 0, kind: 'tool', name: 'cat' }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'gpt-5', [
      makeCase({ id: 'c-1' }),
      makeCase({
        id: 'c-2',
        name: 'other-case',
        results: [
          makeResult({
            id: 'res-t2',
            caseID: 'c-2',
            output: { kind: 'string', value: 'other-case output' },
          }),
        ],
      }),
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
    expect(screen.getAllByText('other-case output')).toHaveLength(2)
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
    const disambiguatedStepGroup = screen.getByRole('group', { name: 'step' })
    expect(
      within(disambiguatedStepGroup).getByText('sonnet (prompt-a) (base):')
    ).toHaveClass('sr-only')
    expect(
      within(disambiguatedStepGroup).getByText('gpt-5 (prompt-b):')
    ).toHaveClass('sr-only')
    view.unmount()
  })

  it('hydrates all runs at active slot, deduplicates identical step fields, renders calm single-state tinted payload cards + backdrop toggle, and shows per-run metric deltas', async () => {
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(240)
    const onRequestStepDetail = vi.fn()

    try {
      const baseRun = makeRun(
        'run-base',
        'gpt-5',
        [
          makeCase({
            results: [
              makeResult({
                id: 'res-b',
                steps: [
                  makeStep({
                    id: 'b-s1',
                    ordinal: 0,
                    kind: 'model',
                    name: 'reason',
                    input: {
                      kind: 'string',
                      value: 'Shared prompt for step 1',
                    },
                    output: {
                      kind: 'map',
                      value: [
                        {
                          key: 'action',
                          value: { kind: 'string', value: 'check metrics' },
                        },
                      ],
                    },
                    duration: 1_000_000_000n,
                    inputTokens: 400n,
                    outputTokens: 100n,
                    totalTokens: 500n,
                    cost: 0.01,
                    traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                    spanId: '1111111111111111',
                  }),
                  makeStep({
                    id: 'b-s2',
                    ordinal: 1,
                    kind: 'tool',
                    name: 'query_logs',
                    payloadsLoaded: false,
                    input: null,
                    output: null,
                    duration: 500_000_000n,
                    inputTokens: 200n,
                    outputTokens: 50n,
                    totalTokens: 250n,
                    cost: 0.005,
                  }),
                ],
              }),
            ],
          }),
        ],
        { costCurrency: 'USD' }
      )

      const targetRun = makeRun(
        'run-target',
        'claude-sonnet',
        [
          makeCase({
            results: [
              makeResult({
                id: 'res-t',
                steps: [
                  makeStep({
                    id: 't-s1',
                    ordinal: 0,
                    kind: 'model',
                    name: 'reason',
                    input: {
                      kind: 'string',
                      value: 'Shared prompt for step 1',
                    },
                    output: {
                      kind: 'map',
                      value: [
                        {
                          key: 'action',
                          value: { kind: 'string', value: 'inspect logs' },
                        },
                      ],
                    },
                    duration: 1_500_000_000n,
                    inputTokens: 600n,
                    outputTokens: 200n,
                    totalTokens: 800n,
                    cost: 0.02,
                    traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
                    spanId: '2222222222222222',
                  }),
                  makeStep({
                    id: 't-s2',
                    ordinal: 1,
                    kind: 'tool',
                    name: 'query_metrics',
                    hasError: true,
                    errorMessage: 'upstream metric store timeout',
                    payloadsLoaded: false,
                    input: null,
                    output: null,
                    duration: 900_000_000n,
                    inputTokens: 150n,
                    outputTokens: 50n,
                    totalTokens: 200n,
                    cost: 0.003,
                  }),
                ],
              }),
            ],
          }),
        ],
        { costCurrency: 'USD' }
      )

      const model = buildEvalComparison(baseRun, [targetRun])
      renderWithContexts(EvalCompareDetails, {
        model,
        row: model.rows[0],
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-target', '#f0a65b'],
        ]),
        onRequestStepDetail,
      })

      const stepsSection = screen
        .getByText('Steps')
        .closest<HTMLElement>('[data-detail-section="steps"]')!

      // Defaults to Step 2 where target failed, and hydrates BOTH runs present at Step 2!
      expect(
        within(stepsSection).getByRole('group', { name: 'step navigation' })
      ).toHaveTextContent('2 / 2 steps')
      expect(
        within(stepsSection).getByRole('group', { name: 'Error navigation' })
      ).toHaveTextContent('[1/1 err]')
      expect(onRequestStepDetail).toHaveBeenCalledWith('run-base', 'b-s2')
      expect(onRequestStepDetail).toHaveBeenCalledWith('run-target', 't-s2')
      expect(
        within(stepsSection).getByText('upstream metric store timeout')
      ).toBeVisible()

      expect(
        within(stepsSection).queryByRole('button', { name: 'Show more' })
      ).toBeNull()

      // Step 1 shows deduplicated shared `step` and shared `input`, differing tinted `output` without Show more, and per-run deltas.
      await fireEvent.click(
        within(stepsSection).getByRole('button', { name: 'Previous step' })
      )
      await waitFor(() => {
        expect(
          within(stepsSection).getByRole('group', { name: 'step navigation' })
        ).toHaveTextContent('1 / 2 steps')
      })

      const stepGroup = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(stepGroup).toHaveTextContent('reason')
      // Differing traceId/spanId pairs prevent collapsing identical tool/model names into one shared step row.
      expect(within(stepGroup).getByText('· base')).toBeVisible()
      const baseStepLink = within(stepGroup).getByRole('link', {
        name: /Open span 1111111111111111 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa$/,
      })
      expect(baseStepLink).toHaveClass(
        'step-trace-link',
        'step-trace-link--named'
      )
      expect(baseStepLink).toBeVisible()
      await waitFor(() => {
        expect(baseStepLink).toHaveTextContent('agent.run')
        expect(baseStepLink).toHaveAccessibleName(
          'agent.run: Open span 1111111111111111 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
        )
      })
      const targetStepLink = within(stepGroup).getByRole('link', {
        name: /Open span 2222222222222222 in trace bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb$/,
      })
      expect(targetStepLink).toHaveClass(
        'step-trace-link',
        'step-trace-link--named'
      )
      expect(targetStepLink).toBeVisible()

      const inputGroup = within(stepsSection).getByRole('group', {
        name: 'input',
      })
      expect(
        within(inputGroup).getAllByText('Shared prompt for step 1')
      ).toHaveLength(1)
      expect(
        inputGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(0)

      const outputGroup = within(stepsSection).getByRole('group', {
        name: 'output',
      })
      const tintedCards = outputGroup.querySelectorAll(
        '.compare-step-tinted-card'
      )
      expect(tintedCards).toHaveLength(2)
      expect(tintedCards[0]!.getAttribute('style')).toContain(
        '--run-color: #68a5d5'
      )
      expect(
        within(tintedCards[0]! as HTMLElement).getByText('base')
      ).toBeVisible()
      expect(tintedCards[1]!.getAttribute('style')).toContain(
        '--run-color: #f0a65b'
      )
      expect(
        within(outputGroup).queryByRole('button', { name: 'Show more' })
      ).toBeNull()
      expect(
        within(outputGroup).queryByRole('button', { name: 'Show less' })
      ).toBeNull()
      expect(
        within(stepsSection).queryByRole('button', { name: 'Show more' })
      ).toBeNull()
      // Flat 1-level maps in tinted cards omit JSON fold buttons.
      expect(
        within(outputGroup).queryByRole('group', { name: /JSON folding/ })
      ).toBeNull()

      // Tinted cards obey EvalCompareDetails plain-backdrop toggle cleanly.
      await fireEvent.click(
        screen.getByRole('button', { name: 'Hide run colour backdrops' })
      )
      expect(document.querySelector('.eval-compare-details')).toHaveClass(
        'eval-compare-details--plain'
      )

      // Per-run duration, tokens, cost, and trace_id render dot-keyed rows with deltas and · base label.
      const durationGroup = within(stepsSection).getByRole('group', {
        name: 'duration',
      })
      expect(within(durationGroup).getByText('1.000 s')).toBeVisible()
      expect(within(durationGroup).getByText('1.500 s')).toBeVisible()
      expect(within(durationGroup).getByText('+500.0 ms')).toBeVisible()
      expect(within(durationGroup).getByText('· base')).toBeVisible()

      const tokensGroup = within(stepsSection).getByRole('group', {
        name: 'tokens',
      })
      expect(
        within(tokensGroup).getByText('500 (400 in / 100 out)')
      ).toBeVisible()
      expect(
        within(tokensGroup).getByText('800 (600 in / 200 out)')
      ).toBeVisible()
      expect(within(tokensGroup).getByText('+300')).toBeVisible()

      const costGroup = within(stepsSection).getByRole('group', {
        name: 'cost',
      })
      expect(within(costGroup).getByText('$0.0100')).toBeVisible()
      expect(within(costGroup).getByText('$0.0200')).toBeVisible()
      expect(within(costGroup).getByText('+$0.0100')).toBeVisible()

      expect(
        within(stepsSection).queryByRole('group', { name: 'trace_id' })
      ).toBeNull()
    } finally {
      scrollHeightSpy.mockRestore()
    }
  })

  it('deduplicates Compare step row with one inline TraceReferenceLink when step name, kind, and trace match across runs', async () => {
    const sharedTrace = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    const sharedSpan = '1111111111111111'
    getSpanTimings.mockResolvedValue([
      {
        ...defaultSpanTiming,
        traceId: sharedTrace,
        spanId: sharedSpan,
      },
    ])
    getTraceSummary.mockResolvedValue({
      ...defaultTraceSummary,
      traceId: sharedTrace,
    })

    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-b',
            steps: [
              makeStep({
                id: 'b-s1',
                ordinal: 0,
                kind: 'tool',
                name: 'bash_command',
                traceId: sharedTrace,
                spanId: sharedSpan,
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-t',
            steps: [
              makeStep({
                id: 't-s1',
                ordinal: 0,
                kind: 'tool',
                name: 'bash_command',
                traceId: sharedTrace,
                spanId: sharedSpan,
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
        ['run-target', '#f0a65b'],
      ]),
    })

    const stepsSection = screen
      .getByText('Steps')
      .closest<HTMLElement>('[data-detail-section="steps"]')!
    const stepGroup = within(stepsSection).getByRole('group', { name: 'step' })
    expect(within(stepGroup).queryByText('· base')).toBeNull()
    expect(within(stepGroup).getByText('bash_command')).toBeVisible()
    const sharedStepLink = within(stepGroup).getByRole('link', {
      name: `Open span ${sharedSpan} in trace ${sharedTrace}`,
    })
    expect(sharedStepLink).toHaveAttribute(
      'href',
      `/traces/${sharedTrace}?span=${sharedSpan}`
    )
    expect(sharedStepLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--named'
    )
    await waitFor(() => {
      expect(sharedStepLink).toHaveTextContent('agent.run')
    })
    expect(sharedStepLink.textContent).not.toContain(sharedTrace.slice(0, 8))
    expect(
      within(stepsSection).queryByRole('group', { name: 'trace_id' })
    ).toBeNull()

    // CompareStepTintedCard renders JSON fold controls only for nested JSON structures.
    const nestedTinted = renderWithContexts(CompareStepTintedCard, {
      runName: 'gpt-5',
      isBase: true,
      color: '#68a5d5',
      fieldName: 'output',
      path: 'nested-output',
      value: {
        kind: 'map',
        value: [
          {
            key: 'nested',
            value: {
              kind: 'map',
              value: [{ key: 'ok', value: { kind: 'bool', value: true } }],
            },
          },
        ],
      },
    })
    expect(
      screen.getByRole('group', { name: 'JSON folding for gpt-5 output' })
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Collapse all gpt-5 output JSON' })
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Expand all gpt-5 output JSON' })
    ).toBeVisible()
    nestedTinted.unmount()
  })

  it('renders quiet inline grader trace and correlated log icons in .compare-grade-head, ignoring orphan spans and unavailable traces', async () => {
    const gradeLog: LogSummary = {
      logRef: 'log-grade-1',
      timestamp: 1_700_000_000_050_000_000n,
      severityText: 'WARN',
      severityNumber: 13,
      bodyPreview: 'grader evaluated partial trace',
      serviceName: 'grader-svc',
      eventName: '',
    }
    getSpanTimings.mockResolvedValue([defaultSpanTiming])
    getSpanLogs.mockImplementation(async (traceId: string, spanId: string) =>
      traceId === 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa' &&
      spanId === '2222222222222222'
        ? [gradeLog]
        : []
    )
    getTraceSummary.mockResolvedValue({ ...defaultTraceSummary })

    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base',
            grades: [
              makeGrade({
                id: 'g-linked',
                name: 'reward',
                traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                spanId: '2222222222222222',
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-target',
            grades: [
              makeGrade({
                id: 'g-orphan',
                name: 'reward',
                traceId: null,
                spanId: 'orphan-grade-span',
              }),
            ],
          }),
        ],
      }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ]),
    })

    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    const traceIconLink = await screen.findByRole('link', {
      name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
    })
    expect(traceIconLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--icon'
    )
    expect(traceIconLink.closest('.compare-grade-head')).not.toBeNull()
    expect(traceIconLink.textContent?.trim()).toBe('')

    const logIconLink = await screen.findByRole('link', {
      name: 'Open 1 span log for trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
    })
    expect(logIconLink).toHaveClass('step-trace-link', 'step-trace-link--icon')
    expect(logIconLink.closest('.compare-grade-head')).not.toBeNull()
    const logIconUrl = new URL(
      logIconLink.getAttribute('href')!,
      'http://localhost'
    )
    expect(logIconUrl.pathname).toBe('/logs/log-grade-1')
    expect(logIconUrl.searchParams.get('q')).toBe(
      'traceId = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" AND spanId = "2222222222222222"'
    )
    expect(screen.queryByTitle('orphan-grade-span')).toBeNull()
    view.unmount()

    // Unavailable grader traces emit zero trace or log links.
    clearEvalTelemetryCache()
    getSpanTimings.mockResolvedValue([])
    getSpanLogs.mockResolvedValue([])
    getTraceSummary.mockResolvedValue(null)
    const missingRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-missing',
            grades: [
              makeGrade({
                id: 'g-missing',
                name: 'reward',
                traceId: 'ffffffffffffffffffffffffffffffff',
                spanId: '9999999999999999',
              }),
            ],
          }),
        ],
      }),
    ])
    const missingModel = buildEvalComparison(missingRun, [
      makeRun('run-target', 'claude-sonnet', [makeCase()]),
    ])
    const missingView = renderWithContexts(EvalCompareDetails, {
      model: missingModel,
      row: missingModel.rows[0],
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ]),
    })
    await waitFor(() => {
      expect(getTraceSummary).toHaveBeenCalled()
    })
    expect(screen.queryByRole('link', { name: /^Open span/ })).toBeNull()
    expect(screen.queryByRole('link', { name: /^Open trace/ })).toBeNull()
    expect(
      screen.queryByRole('link', { name: /^Open \d+ (span|trace) logs?/ })
    ).toBeNull()
    missingView.unmount()
  })

  it('splits drifted target and input with per-run tinted cards inline inside Results, while keeping matching input and target deduplicated', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'case-shared',
        sourceCaseID: 'case-shared',
        name: 'shared-case',
        input: { kind: 'string', value: 'Investigate checkout 500s' },
        target: { kind: 'string', value: 'pool exhaustion' },
      }),
      makeCase({
        id: 'case-drifted',
        sourceCaseID: 'case-drifted',
        name: 'drifted-case',
        input: { kind: 'string', value: 'Prompt v1 for root cause' },
        target: { kind: 'string', value: 'Expected v1' },
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'case-shared',
        sourceCaseID: 'case-shared',
        name: 'shared-case',
        input: { kind: 'string', value: 'Investigate checkout 500s' },
        target: { kind: 'string', value: 'pool exhaustion' },
      }),
      makeCase({
        id: 'case-drifted',
        sourceCaseID: 'case-drifted',
        name: 'drifted-case',
        input: { kind: 'string', value: 'Prompt v2 with extra context' },
        target: { kind: 'string', value: 'Expected v2' },
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])
    const sharedRow = model.rows.find(r => r.compareKey === 'case-shared')!
    const driftedRow = model.rows.find(r => r.compareKey === 'case-drifted')!

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: sharedRow,
      runColors,
    })

    // Shared case: single Test case target and Test case input tables inline inside Results.
    const resultsWrap = document.querySelector(
      '[data-detail-section="results"]'
    ) as HTMLElement
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()
    expect(
      within(resultsWrap).getByRole('table', { name: 'Test case target' })
    ).toHaveTextContent('pool exhaustion')
    expect(
      within(resultsWrap).queryByRole('group', { name: 'target comparison' })
    ).toBeNull()
    const sharedInputTable = within(resultsWrap).getByRole('table', {
      name: 'Test case input',
    })
    expect(sharedInputTable).toHaveTextContent('Investigate checkout 500s')
    expect(
      within(resultsWrap).queryByRole('group', { name: 'input comparison' })
    ).toBeNull()

    // Drifted case: target and input both split into per-run tinted cards inside Results.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: driftedRow,
        runColors,
      },
    })

    expect(
      within(resultsWrap).queryByRole('table', { name: 'Test case target' })
    ).toBeNull()
    const targetCompareGroup = within(resultsWrap).getByRole('group', {
      name: 'target comparison',
    })
    expect(
      targetCompareGroup.querySelectorAll('.compare-step-tinted-card')
    ).toHaveLength(2)
    expect(within(targetCompareGroup).getByText('Expected v1')).toBeVisible()
    expect(within(targetCompareGroup).getByText('Expected v2')).toBeVisible()
    expect(within(targetCompareGroup).getByText('base')).toBeVisible()

    expect(
      within(resultsWrap).queryByRole('table', { name: 'Test case input' })
    ).toBeNull()
    const inputCompareGroup = within(resultsWrap).getByRole('group', {
      name: 'input comparison',
    })
    expect(inputCompareGroup).toHaveTextContent(/differs/)
    expect(
      inputCompareGroup.querySelectorAll('.compare-step-tinted-card')
    ).toHaveLength(2)
    expect(
      within(inputCompareGroup).getByText('Prompt v1 for root cause')
    ).toBeVisible()
    expect(
      within(inputCompareGroup).getByText('Prompt v2 with extra context')
    ).toBeVisible()

    await fireEvent.click(
      within(inputCompareGroup).getByRole('button', {
        name: 'Copy compared inputs',
      })
    )
    expect(copyText).toHaveBeenCalledWith(
      'gpt-5: Prompt v1 for root cause\n\nclaude-sonnet: Prompt v2 with extra context'
    )

    view.unmount()
  })

  it('renders shared local tags across runs and editable note inside Results while excluding annotations from comparison JSON', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'base-case-1',
        sourceCaseID: null,
        compareKey: 'shared-case-key',
        localTags: ['flaky'],
        localNote: 'Shared compare note',
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'target-case-1',
        sourceCaseID: null,
        compareKey: 'shared-case-key',
        localTags: ['flaky'],
        localNote: 'Shared compare note',
      }),
    ])
    const model = buildEvalComparison(baseRun, [targetRun])
    const row = model.rows[0]!
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])

    const onAddTag = vi.fn(async () => true)
    const onSaveNote = vi.fn(async () => true)

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row,
      runColors,
      annotations: {
        getState: () => ({
          tags: ['flaky'],
          note: 'Shared compare note',
          tagPending: false,
          notePending: false,
          tagError: null,
          noteError: null,
          noteSaved: false,
        }),
        onAddTag,
        onSaveNote,
      },
    })

    const table = screen.getByRole('table', { name: 'Local annotations' })
    expect(within(table).getByText('local · across 2 runs')).toBeVisible()
    expect(within(table).getByText('flaky')).toBeVisible()

    await fireEvent.click(
      within(table).getByRole('button', { name: 'add tag' })
    )
    const tagInput = within(table).getByRole('textbox', {
      name: 'Add local tag',
    })
    await fireEvent.input(tagInput, { target: { value: 'regression' } })
    await fireEvent.keyDown(tagInput, { key: 'Enter' })
    expect(onAddTag).toHaveBeenCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'shared-case-key',
      },
      'regression'
    )

    const noteInput = within(table).getByRole('textbox', {
      name: 'Local triage note',
    })
    await fireEvent.input(noteInput, { target: { value: 'Updated note' } })
    await fireEvent.keyDown(noteInput, { key: 'Enter' })
    expect(onSaveNote).toHaveBeenCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'shared-case-key',
      },
      'Updated note'
    )

    const serialized = serializeEvalComparisonJSON(model, row)
    expect(serialized).not.toContain('Shared compare note')
    expect(serialized).not.toContain('flaky')

    view.unmount()
  })

  it('auto-enables inline output diff on overlapping text, renders base cleanly, preserves canonical copy, and resets manual override on case or base switch', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'case-overlap',
        sourceCaseID: 'case-overlap',
        name: 'overlap-case',
        ordinal: 0,
        results: [
          makeResult({
            id: 'res-b-1',
            caseID: 'case-overlap',
            output: {
              kind: 'string',
              value: 'Check connection pool metrics and restart checkout-api.',
            },
          }),
        ],
      }),
      makeCase({
        id: 'case-unrelated',
        sourceCaseID: 'case-unrelated',
        name: 'unrelated-case',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-b-2',
            caseID: 'case-unrelated',
            output: {
              kind: 'string',
              value:
                'Python emphasizes readability through clear indentation and dynamic typing.',
            },
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'case-overlap',
        sourceCaseID: 'case-overlap',
        name: 'overlap-case',
        ordinal: 0,
        results: [
          makeResult({
            id: 'res-t-1',
            caseID: 'case-overlap',
            output: {
              kind: 'string',
              value: 'Check connection pool metrics and scale checkout-db.',
            },
          }),
        ],
      }),
      makeCase({
        id: 'case-unrelated',
        sourceCaseID: 'case-unrelated',
        name: 'unrelated-case',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-t-2',
            caseID: 'case-unrelated',
            output: {
              kind: 'string',
              value:
                'HTTP/2 multiplexes binary frames over a single TCP stream.',
            },
          }),
        ],
      }),
    ])

    const modelFromBase = buildEvalComparison(baseRun, [targetRun])
    const modelFromTargetAsBase = buildEvalComparison(targetRun, [baseRun])
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])

    const view = renderWithContexts(EvalCompareDetails, {
      model: modelFromBase,
      row: modelFromBase.rows[0]!,
      runColors,
    })

    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    const diffBtn = within(outputGroup).getByRole('button', { name: 'Diff' })
    expect(diffBtn).toHaveAttribute('aria-pressed', 'true')

    const cards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    expect(cards).toHaveLength(2)
    const baseCard = cards[0]!
    const targetCard = cards[1]!

    // Base card stays reference AttributeValueView without <del>/<ins>
    expect(baseCard.querySelector('del')).toBeNull()
    expect(baseCard.querySelector('ins')).toBeNull()
    expect(
      within(baseCard).getByText(
        'Check connection pool metrics and restart checkout-api.'
      )
    ).toBeVisible()

    // Target card shows quiet inline <del> and <ins> segments
    const delText = Array.from(targetCard.querySelectorAll('del')).map(
      el => el.textContent
    )
    const insText = Array.from(targetCard.querySelectorAll('ins')).map(
      el => el.textContent
    )
    expect(delText).toEqual(['restart', 'api'])
    expect(insText).toEqual(['scale', 'db'])

    // Copy actions stay bound to canonical telemetry outputs even when Diff is ON
    await fireEvent.click(
      within(targetCard).getByRole('button', {
        name: 'Copy claude-sonnet output',
      })
    )
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(
        'Check connection pool metrics and scale checkout-db.'
      )
    })

    copyText.mockClear()
    await fireEvent.click(
      within(outputGroup).getByRole('button', { name: 'Copy compared outputs' })
    )
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(
        'gpt-5: Check connection pool metrics and restart checkout-api.\n\nclaude-sonnet: Check connection pool metrics and scale checkout-db.'
      )
    })

    // Manual OFF override switches target card back to plain AttributeValueView
    await fireEvent.click(diffBtn)
    expect(diffBtn).toHaveAttribute('aria-pressed', 'false')
    expect(targetCard.querySelector('del')).toBeNull()
    expect(
      within(targetCard).getByText(
        'Check connection pool metrics and scale checkout-db.'
      )
    ).toBeVisible()

    // Switching to an unrelated-prose case resets manual override and auto-disables Diff
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: modelFromBase,
        row: modelFromBase.rows[1]!,
        runColors,
      },
    })
    const unrelatedDiffBtn = within(
      screen.getByRole('group', { name: 'output comparison' })
    ).getByRole('button', { name: 'Diff' })
    expect(unrelatedDiffBtn).toHaveAttribute('aria-pressed', 'false')

    // Manual ON on low-overlap case shows muted skip note + plain output
    await fireEvent.click(unrelatedDiffBtn)
    expect(unrelatedDiffBtn).toHaveAttribute('aria-pressed', 'true')
    expect(
      screen.getByText('Diff skipped: outputs differ completely')
    ).toBeVisible()
    expect(
      screen.getByText(
        'HTTP/2 multiplexes binary frames over a single TCP stream.'
      )
    ).toBeVisible()

    // Switching base run resets manual override back to auto behavior
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: modelFromTargetAsBase,
        row: modelFromTargetAsBase.rows[1]!,
        runColors,
      },
    })
    expect(
      within(
        screen.getByRole('group', { name: 'output comparison' })
      ).getByRole('button', { name: 'Diff' })
    ).toHaveAttribute('aria-pressed', 'false')
    expect(
      screen.queryByText('Diff skipped: outputs differ completely')
    ).toBeNull()

    view.unmount()
  })

  it('diffs key-sorted JSON without fake key-order noise and hides Diff when base or candidate output is absent', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'case-json-same',
        sourceCaseID: 'case-json-same',
        ordinal: 0,
        results: [
          makeResult({
            id: 'res-js-b',
            caseID: 'case-json-same',
            output: {
              kind: 'map',
              value: [
                { key: 'z', value: { kind: 'int64', value: 1n } },
                { key: 'a', value: { kind: 'string', value: 'ok' } },
              ],
            },
          }),
        ],
      }),
      makeCase({
        id: 'case-json-edit',
        sourceCaseID: 'case-json-edit',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-je-b',
            caseID: 'case-json-edit',
            output: {
              kind: 'string',
              value: '{"service":"checkout-api","status":500}',
            },
          }),
        ],
      }),
      makeCase({
        id: 'case-no-base-out',
        sourceCaseID: 'case-no-base-out',
        ordinal: 2,
        results: [
          makeResult({
            id: 'res-nb-b',
            caseID: 'case-no-base-out',
            output: null,
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'case-json-same',
        sourceCaseID: 'case-json-same',
        ordinal: 0,
        results: [
          makeResult({
            id: 'res-js-t',
            caseID: 'case-json-same',
            output: { kind: 'string', value: '{"a":"ok","z":1}' },
          }),
        ],
      }),
      makeCase({
        id: 'case-json-edit',
        sourceCaseID: 'case-json-edit',
        ordinal: 1,
        results: [
          makeResult({
            id: 'res-je-t',
            caseID: 'case-json-edit',
            output: {
              kind: 'string',
              value: '{"status":503,"service":"checkout-api"}',
            },
          }),
        ],
      }),
      makeCase({
        id: 'case-no-base-out',
        sourceCaseID: 'case-no-base-out',
        ordinal: 2,
        results: [
          makeResult({
            id: 'res-nb-t',
            caseID: 'case-no-base-out',
            output: { kind: 'string', value: 'only candidate produced output' },
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])

    // Identical after key sorting -> Diff starts OFF, shows Identical to base when toggled ON
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors,
    })
    const diffBtnSame = screen.getByRole('button', { name: 'Diff' })
    expect(diffBtnSame).toHaveAttribute('aria-pressed', 'false')
    await fireEvent.click(diffBtnSame)
    expect(screen.getByText('Identical to base')).toBeVisible()

    // Reordered keys + single changed value -> Diff auto-ON, highlights only 500 -> 503
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1]!,
        runColors,
      },
    })
    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(
      within(outputGroup).getByRole('button', { name: 'Diff' })
    ).toHaveAttribute('aria-pressed', 'true')
    const targetCard = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )[1]!
    expect(
      Array.from(targetCard.querySelectorAll('del')).map(el => el.textContent)
    ).toEqual(['500'])
    expect(
      Array.from(targetCard.querySelectorAll('ins')).map(el => el.textContent)
    ).toEqual(['503'])

    // No base output -> Diff button omitted
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[2]!,
        runColors,
      },
    })
    expect(
      within(
        screen.getByRole('group', { name: 'output comparison' })
      ).queryByRole('button', { name: 'Diff' })
    ).toBeNull()

    view.unmount()
  })

  it('pairs k=3 multi-trial outputs by qualifier, handles too-large fallback, and supports expandable long diffs', async () => {
    const style = document.createElement('div').style
    style.lineHeight = '21px'
    const getComputedStyleSpy = vi
      .spyOn(window, 'getComputedStyle')
      .mockReturnValue(style)
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(240)

    try {
      const longBase = Array.from({ length: 1600 }, (_, i) => `tok${i}`).join(
        ' '
      )
      const longEdited = Array.from({ length: 1600 }, (_, i) =>
        i === 1599 ? 'edited_tok' : `tok${i}`
      ).join(' ')

      const baseRun = makeRun('run-base', 'gpt-5', [
        makeCase({
          id: 'case-k3',
          sourceCaseID: 'case-k3',
          ordinal: 0,
          results: [
            makeResult({
              id: 'b-1',
              caseID: 'case-k3',
              repeatIndex: 0,
              output: { kind: 'string', value: 'Check service A and B' },
            }),
            makeResult({
              id: 'b-2',
              caseID: 'case-k3',
              repeatIndex: 1,
              output: { kind: 'string', value: 'Exact matching trial' },
            }),
            makeResult({
              id: 'b-3',
              caseID: 'case-k3',
              repeatIndex: 2,
              output: {
                kind: 'string',
                value: 'Kubernetes pod evicted due to memory pressure',
              },
            }),
          ],
        }),
        makeCase({
          id: 'case-large',
          sourceCaseID: 'case-large',
          ordinal: 1,
          results: [
            makeResult({
              id: 'b-large',
              caseID: 'case-large',
              output: { kind: 'string', value: longBase },
            }),
          ],
        }),
      ])

      const targetRun = makeRun('run-target', 'claude-sonnet', [
        makeCase({
          id: 'case-k3',
          sourceCaseID: 'case-k3',
          ordinal: 0,
          results: [
            makeResult({
              id: 't-1',
              caseID: 'case-k3',
              repeatIndex: 0,
              output: { kind: 'string', value: 'Check service A and C' },
            }),
            makeResult({
              id: 't-2',
              caseID: 'case-k3',
              repeatIndex: 1,
              output: { kind: 'string', value: 'Exact matching trial' },
            }),
            makeResult({
              id: 't-3',
              caseID: 'case-k3',
              repeatIndex: 2,
              output: {
                kind: 'string',
                value: 'Grid columns align items vertically in CSS',
              },
            }),
          ],
        }),
        makeCase({
          id: 'case-large',
          sourceCaseID: 'case-large',
          ordinal: 1,
          results: [
            makeResult({
              id: 't-large',
              caseID: 'case-large',
              output: { kind: 'string', value: longEdited },
            }),
          ],
        }),
      ])

      const model = buildEvalComparison(baseRun, [targetRun])
      const runColors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ])

      const view = renderWithContexts(EvalCompareDetails, {
        model,
        row: model.rows[0]!,
        runColors,
      })

      const outputGroup = screen.getByRole('group', {
        name: 'output comparison',
      })
      expect(
        within(outputGroup).getByRole('button', { name: 'Diff' })
      ).toHaveAttribute('aria-pressed', 'true')

      const targetCard = outputGroup.querySelectorAll<HTMLElement>(
        '.stacked-output-card'
      )[1]!
      expect(
        Array.from(targetCard.querySelectorAll('del')).map(el => el.textContent)
      ).toEqual(['B'])
      expect(
        Array.from(targetCard.querySelectorAll('ins')).map(el => el.textContent)
      ).toEqual(['C'])
      expect(within(targetCard).getByText('Identical to base')).toBeVisible()
      expect(
        within(targetCard).getByText('Diff skipped: outputs differ completely')
      ).toBeVisible()
      expect(
        within(targetCard).getByText(
          'Grid columns align items vertically in CSS'
        )
      ).toBeVisible()

      // Long inline diff uses ExpandableValue Show more / Show less
      const showMoreBtn = within(targetCard).getByRole('button', {
        name: 'Show more',
      })
      expect(showMoreBtn).toHaveAttribute('aria-expanded', 'false')
      await fireEvent.click(showMoreBtn)
      expect(
        within(targetCard).getByRole('button', { name: 'Show less' })
      ).toHaveAttribute('aria-expanded', 'true')

      // Token-cap case (>1500 tokens): Diff starts OFF and manual ON shows too-large skip note
      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model,
          row: model.rows[1]!,
          runColors,
        },
      })
      const largeDiffBtn = within(
        screen.getByRole('group', { name: 'output comparison' })
      ).getByRole('button', { name: 'Diff' })
      expect(largeDiffBtn).toHaveAttribute('aria-pressed', 'false')

      await fireEvent.click(largeDiffBtn)
      expect(largeDiffBtn).toHaveAttribute('aria-pressed', 'true')
      expect(screen.getByText('Diff skipped: output too large')).toBeVisible()
      expect(screen.getByText(longEdited)).toBeVisible()

      view.unmount()
    } finally {
      getComputedStyleSpy.mockRestore()
      scrollHeightSpy.mockRestore()
    }
  })

  it('handles 3-run comparisons with mixed identical and diff cards and preserves multiline whitespace without injection', () => {
    const baseText = 'Line 1: check pool\n  Line 2: restart api'
    const editedText = 'Line 1: check metrics\n  Line 2: restart api'
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'r-b',
            output: { kind: 'string', value: baseText },
          }),
        ],
      }),
    ])
    const identicalRun = makeRun('run-same', 'o3-mini', [
      makeCase({
        results: [
          makeResult({
            id: 'r-s',
            output: { kind: 'string', value: baseText },
          }),
        ],
      }),
    ])
    const editedRun = makeRun('run-edit', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'r-e',
            output: { kind: 'string', value: editedText },
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [identicalRun, editedRun])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-same', '#8bd3b3'],
        ['run-edit', '#f0a65b'],
      ]),
    })

    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(
      within(outputGroup).getByRole('button', { name: 'Diff' })
    ).toHaveAttribute('aria-pressed', 'true')

    const cards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    expect(cards).toHaveLength(3)
    expect(within(cards[1]!).getByText('Identical to base')).toBeVisible()

    const editedCard = cards[2]!
    expect(
      Array.from(editedCard.querySelectorAll('del')).map(el => el.textContent)
    ).toEqual(['pool'])
    expect(
      Array.from(editedCard.querySelectorAll('ins')).map(el => el.textContent)
    ).toEqual(['metrics'])
    const diffContent = editedCard.querySelector('.detail-pair__content')
    expect(diffContent?.textContent).toBe(
      'Line 1: check poolmetrics\n  Line 2: restart api'
    )
  })

  it('keeps CompareStepTintedCard lead, body, and aside in 3 direct grid children when trialLabel is set', () => {
    const withTrial = renderWithContexts(CompareStepTintedCard, {
      runName: 'gpt-5',
      trialLabel: '#1',
      isBase: true,
      color: '#68a5d5',
      fieldName: 'output',
      path: 'trial-output',
      value: { kind: 'string', value: 'trial response' },
    })

    const cardWithTrial = withTrial.container.querySelector<HTMLElement>(
      '.compare-step-tinted-card'
    )
    expect(cardWithTrial).not.toBeNull()
    const directChildren = Array.from(cardWithTrial!.children)
    expect(directChildren).toHaveLength(3)
    expect(directChildren[0]).toHaveClass('compare-step-tinted-card__lead')
    expect(directChildren[1]).toHaveClass('compare-step-tinted-card__body')
    expect(directChildren[2]).toHaveClass('compare-step-tinted-card__aside')

    const lead = cardWithTrial!.querySelector<HTMLElement>(
      '.compare-step-tinted-card__lead'
    )!
    expect(lead.querySelector('.compare-step-tinted-card__dot')).not.toBeNull()
    expect(within(lead).getByText('#1')).toBeVisible()

    const body = cardWithTrial!.querySelector<HTMLElement>(
      '.compare-step-tinted-card__body'
    )!
    expect(within(body).getByText('trial response')).toBeVisible()

    const aside = cardWithTrial!.querySelector<HTMLElement>(
      '.compare-step-tinted-card__aside'
    )!
    const baseBadge = within(aside).getByText('base')
    const copyWrap = aside.querySelector('.compare-step-tinted-card__copy')!
    expect(baseBadge).toBeVisible()
    expect(copyWrap).not.toBeNull()
    // Keep Copy to the left of flush-right base so scrolling content never crowds base.
    expect(
      Boolean(
        copyWrap.compareDocumentPosition(baseBadge) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    withTrial.unmount()

    const withoutTrial = renderWithContexts(CompareStepTintedCard, {
      runName: 'gpt-5',
      trialLabel: null,
      isBase: false,
      color: '#68a5d5',
      fieldName: 'output',
      path: 'plain-output',
      value: { kind: 'string', value: 'plain response' },
    })
    const cardWithoutTrial = withoutTrial.container.querySelector<HTMLElement>(
      '.compare-step-tinted-card'
    )
    expect(Array.from(cardWithoutTrial!.children)).toHaveLength(3)
    withoutTrial.unmount()
  })

  it('renders non-diffed case output and input markdown via MarkdownText while keeping Diff ON inline diff and JSON folding intact', async () => {
    const mdBaseOutput = '## Root Cause\n\nCheck **pool** configuration.'
    const mdTargetOutput = '## Root Cause\n\nCheck **timeout** configuration.'
    const mdInput =
      '# Investigation Prompt\n\n- Check `checkout-api`\n- Verify retries'
    const jsonTarget = '{"nested":{"expected":true}}'

    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        input: { kind: 'string', value: mdInput },
        target: { kind: 'string', value: jsonTarget },
        results: [
          makeResult({
            id: 'r-b-md',
            output: { kind: 'string', value: mdBaseOutput },
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        input: { kind: 'string', value: mdInput },
        target: { kind: 'string', value: jsonTarget },
        results: [
          makeResult({
            id: 'r-t-md',
            output: { kind: 'string', value: mdTargetOutput },
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors,
    })

    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    const cards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    // Base output always renders via MarkdownText, while target defaults to inline Diff when overlap exists.
    expect(cards[0]!.querySelector('.markdown-text strong')).toHaveTextContent(
      'pool'
    )
    const diffBtn = within(outputGroup).getByRole('button', { name: 'Diff' })
    expect(diffBtn).toHaveAttribute('aria-pressed', 'true')
    expect(cards[1]!.querySelector('del')).toHaveTextContent('pool')
    expect(cards[1]!.querySelector('ins')).toHaveTextContent('timeout')

    // Toggling Diff OFF renders non-diffed candidate output with MarkdownText.
    await fireEvent.click(diffBtn)
    expect(diffBtn).toHaveAttribute('aria-pressed', 'false')
    expect(cards[1]!.querySelector('.markdown-text strong')).toHaveTextContent(
      'timeout'
    )

    // Inline shared Markdown input renders via MarkdownText, and nested JSON target retains JsonEditor folding.
    const inputTable = screen.getByRole('table', { name: 'Test case input' })
    expect(inputTable.querySelector('.markdown-text ul')).toHaveTextContent(
      'Check checkout-api'
    )
    const targetTable = screen.getByRole('table', { name: 'Test case target' })
    expect(foldedRanges(jsonEditorView(targetTable).state).size).toBe(1)

    view.unmount()
  })

  it('formats Compare tool step outputs as monospace pre blocks and model step outputs as Markdown across shared and differing cards', async () => {
    const cliBase = 'POD      STATUS\nweb-0    Running'
    const cliTarget = 'POD      STATUS\nweb-0    CrashLoop'
    const sharedModelMd = '### Plan\n\n- Inspect logs first'
    const nestedJsonStep = '{"tool":{"result":{"rows":2}}}'

    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base-fmt',
            steps: [
              makeStep({
                id: 's-b-1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
                output: { kind: 'string', value: sharedModelMd },
              }),
              makeStep({
                id: 's-b-2',
                ordinal: 1,
                kind: 'tool',
                name: 'kubectl_get',
                output: { kind: 'string', value: cliBase },
              }),
              makeStep({
                id: 's-b-3',
                ordinal: 2,
                kind: 'tool',
                name: 'kubectl_json',
                output: { kind: 'string', value: nestedJsonStep },
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-target-fmt',
            steps: [
              makeStep({
                id: 's-t-1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
                output: { kind: 'string', value: sharedModelMd },
              }),
              makeStep({
                id: 's-t-2',
                ordinal: 1,
                kind: 'tool',
                name: 'kubectl_get',
                output: { kind: 'string', value: cliTarget },
              }),
              makeStep({
                id: 's-t-3',
                ordinal: 2,
                kind: 'tool',
                name: 'kubectl_json',
                output: { kind: 'string', value: nestedJsonStep },
              }),
            ],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ]),
    })

    const stepsSection = screen
      .getByText('Steps')
      .closest('[data-detail-section="steps"]') as HTMLElement
    const pager = within(stepsSection).getByRole('group', {
      name: 'step navigation',
    })
    const stepFields = within(stepsSection).getByRole('table', {
      name: 'Selected step fields',
    })

    // Step 1: shared model step renders Markdown via DetailProperty.
    expect(pager).toHaveTextContent('1 / 3 steps')
    const sharedModelOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(
      sharedModelOut.querySelector('.markdown-text [role="heading"]')
    ).toHaveTextContent('Plan')

    // Step 2: differing tool outputs render aligned monospace pre in CompareStepTintedCard.
    await fireEvent.click(
      within(pager).getByRole('button', { name: 'Next step' })
    )
    await waitFor(() => {
      expect(pager).toHaveTextContent('2 / 3 steps')
    })
    const toolCompareOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    const preBlocks = toolCompareOut.querySelectorAll(
      'pre.attribute-value__pre'
    )
    expect(preBlocks).toHaveLength(2)
    expect(preBlocks[0]?.textContent).toBe(cliBase)
    expect(preBlocks[1]?.textContent).toBe(cliTarget)

    // Step 3: shared valid JSON tool output keeps JsonEditor folding intact.
    await fireEvent.click(
      within(pager).getByRole('button', { name: 'Next step' })
    )
    await waitFor(() => {
      expect(pager).toHaveTextContent('3 / 3 steps')
    })
    const jsonCompareOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(jsonCompareOut.querySelector('pre.attribute-value__pre')).toBeNull()
    expect(foldedRanges(jsonEditorView(jsonCompareOut).state).size).toBe(1)

    view.unmount()
  })
})
