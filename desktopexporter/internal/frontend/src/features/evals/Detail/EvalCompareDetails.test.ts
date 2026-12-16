// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { foldedRanges } from '@codemirror/language'
import EvalCompareDetails from './EvalCompareDetails.svelte'
import CompareStepTintedCard from './CompareStepTintedCard.svelte'
import EvalStepsBubble, {
  type EvalStepsBubbleGroup,
} from './EvalStepsBubble.svelte'
import { jsonEditorView } from '@/test/json-editor-helpers'
import { evalRunDisplayNames, evalRunModelQualifier } from '../eval-format'
import { isEvalStepFailed } from '../eval-steps'
import { resultStepCount } from '../eval-tree'
import {
  buildEvalComparison,
  serializeEvalComparisonJSON,
  type EvalCompareModel,
  type EvalCompareRow,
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

function buildCompareStepsGroups(
  model: EvalCompareModel,
  row: EvalCompareRow,
  runColors: ReadonlyMap<string, string>,
  repeatOrdinal: number | null = null,
  runDisplayNamesOverride?: ReadonlyMap<string, string>
): EvalStepsBubbleGroup[] {
  const names = evalRunDisplayNames(model.runs)
  const groups: EvalStepsBubbleGroup[] = []
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    const color = runColors.get(run.id) ?? '#68a5d5'
    const label =
      runDisplayNamesOverride?.get(run.id) ?? names.get(run.id) ?? run.name
    const results = entry.evalCase.results
    if (results.length > 1) {
      for (let idx = 0; idx < results.length; idx++) {
        const res = results[idx]!
        const ordinal = (res.repeatIndex ?? idx) + 1
        if (repeatOrdinal !== null && ordinal !== repeatOrdinal) continue
        const count = resultStepCount(res)
        if (count === 0) continue
        let errCount = 0
        for (const st of res.steps) {
          if (isEvalStepFailed(st)) errCount++
        }
        groups.push({
          runID: run.id,
          caseID: entry.evalCase.id,
          compareCaseID: row.caseID,
          resultID: res.id,
          groupKey: `${encodeURIComponent(row.caseID)}:${encodeURIComponent(run.id)}:${encodeURIComponent(res.id)}`,
          name: label,
          trialLabel: `#${ordinal}`,
          modelLabel: evalRunModelQualifier(run),
          runModel: run.model,
          isBase: run.id === model.baseRun.id,
          color,
          allowColorPick: true,
          currency: res.costCurrency ?? entry.costCurrency ?? run.costCurrency,
          stepCount: count,
          errorCount: errCount,
          steps: res.steps,
        })
      }
      continue
    }
    const count = Math.max(entry.stepCount, entry.steps.length)
    if (count === 0) continue
    const rawSteps = entry.steps.map(item => item.step)
    let errCount = 0
    for (const st of rawSteps) {
      if (isEvalStepFailed(st)) errCount++
    }
    groups.push({
      runID: run.id,
      caseID: entry.evalCase.id,
      compareCaseID: row.caseID,
      resultID: entry.steps[0]?.resultID ?? null,
      groupKey: `${encodeURIComponent(row.caseID)}:${encodeURIComponent(run.id)}`,
      name: label,
      trialLabel: null,
      modelLabel: evalRunModelQualifier(run),
      runModel: run.model,
      isBase: run.id === model.baseRun.id,
      color,
      allowColorPick: true,
      currency: entry.costCurrency ?? run.costCurrency,
      stepCount: count,
      errorCount: errCount,
      steps: rawSteps,
    })
  }
  return groups
}

describe('EvalCompareDetails', () => {
  it('renders Results DetailBubble with inline input and stacked graders, omits empty metadata, and drops Steps tabs', async () => {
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

    renderWithContexts(EvalCompareDetails, {
      model,
      row,
      runColors: colors,
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(detailRegion).toHaveClass('detail-stack')
    const bubbles = detailRegion.querySelectorAll('.detail-bubble')
    expect(bubbles).toHaveLength(1)
    expect(
      detailRegion.querySelector('[data-detail-section="comparison"]')
    ).toBeNull()
    const bubbleEl = bubbles[0]!
    expect(
      bubbleEl.querySelector(
        '.detail-bubble__title-action .eval-detail-run-picker__static'
      )
    ).toHaveTextContent('vs claude-sonnet')
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(
      within(detailRegion).queryByLabelText('Compared runs legend')
    ).not.toBeInTheDocument()
    expect(
      within(detailRegion).queryByRole('button', { name: 'Copy comparison' })
    ).toBeNull()
    expect(
      within(detailRegion).queryByRole('button', {
        name: 'Download comparison',
      })
    ).toBeNull()

    expect(
      bubbleEl!.querySelector('.detail-bubble__heading')
    ).toHaveTextContent('Results')

    const backdropToggle = within(detailRegion).getByRole('button', {
      name: 'Hide run colour backdrops',
    })
    expect(backdropToggle).toBeVisible()
    expect(backdropToggle).toHaveAttribute('aria-pressed', 'true')
    const headerSwitcher = within(detailRegion).getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')

    const resultsBody = bubbleEl!.querySelector<HTMLElement>(
      '.detail-bubble__content'
    )!
    expect(resultsBody).toBeVisible()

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
    expect(baseGradeCard).toHaveAttribute('data-is-base', 'true')
    expect(baseGradeCard.getAttribute('style')).toContain(
      '--run-color: #6e8efb'
    )
    expect(targetGradeCard).toHaveAttribute('data-is-base', 'false')
    expect(targetGradeCard.getAttribute('style')).toContain(
      '--run-color: #f0a65b'
    )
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
    expect(errorCard).toHaveAttribute('data-is-base', 'false')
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
    expect(
      outputGroup.querySelector('.stacked-output-card[data-is-base="true"]')
    ).toHaveTextContent('gpt-5')
    expect(
      outputGroup.querySelector('.stacked-output-card[data-is-base="false"]')
    ).toHaveTextContent('claude-sonnet')
    expect(within(outputGroup).getByText('output')).toBeVisible()
    expect(within(outputGroup).queryByText('string')).toBeNull()
    expect(
      within(outputGroup).queryByText('anthropic-claude-4.6-sonnet')
    ).toBeNull()
    expect(
      screen.getByText('Timeout before identifying root cause')
    ).toBeVisible()
    expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()

    expect(screen.queryByText('Tokens per step')).toBeNull()
    expect(screen.queryByText('Cost per step')).toBeNull()
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    expect(document.querySelector('.compare-metadata-fields')).toBeNull()
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()

    const sharedInputTable = within(resultsBody).getByRole('table', {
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
      '.detail-bubble__content'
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

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(document.querySelector('.detail-bubble__heading')).toHaveTextContent(
      'Results'
    )
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()

    // Model-encoded Harbor names suppress redundant model qualifiers across all detail sections
    expect(screen.queryByRole('list', { name: 'Metadata runs' })).toBeNull()
    expect(screen.queryByText('anthropic-claude-4.6-sonnet')).toBeNull()
    expect(screen.queryByText('anthropic-claude-opus-4.7')).toBeNull()
  })

  it('omits header Copy and Download while retaining displayed cards and per-card copy during refresh loading', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        results: [
          makeResult({
            id: 'res-base',
            output: { kind: 'string', value: 'Retained base output' },
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        results: [
          makeResult({
            id: 'res-target',
            output: { kind: 'string', value: 'Retained target output' },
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

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(document.querySelector('.detail-bubble__heading')).toHaveTextContent(
      'Results'
    )
    expect(screen.queryByRole('button', { name: 'Copy comparison' })).toBeNull()
    expect(
      screen.queryByRole('button', { name: 'Download comparison' })
    ).toBeNull()
    expect(screen.getByText('Retained base output')).toBeVisible()
    expect(serializeEvalComparisonJSON(model, row)).toContain(
      'checkout-500-spike'
    )

    const copyBtn = screen.getByRole('button', {
      name: 'Copy compared outputs',
    })
    await fireEvent.click(copyBtn)

    await waitFor(() => {
      expect(copyText).toHaveBeenCalledTimes(1)
    })
    expect(copyText.mock.calls[0]?.[0]).toContain('Retained base output')
  })

  it('toggles run colour backdrops via PaintBucket button, defaults Results switcher to Read, and keeps one switcher across sections', async () => {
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

    const region = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    const panelRoot = region.closest('.eval-compare-details') as HTMLElement
    expect(panelRoot).not.toHaveClass('eval-compare-details--plain')
    const hideBackdropBtn = screen.getByRole('button', {
      name: 'Hide run colour backdrops',
    })
    expect(hideBackdropBtn).toHaveAttribute('aria-pressed', 'true')
    await fireEvent.click(hideBackdropBtn)
    const showBackdropBtn = screen.getByRole('button', {
      name: 'Show run colour backdrops',
    })
    expect(showBackdropBtn).toHaveAttribute('aria-pressed', 'false')
    expect(panelRoot).toHaveClass('eval-compare-details--plain')
    await fireEvent.click(showBackdropBtn)
    expect(panelRoot).not.toHaveClass('eval-compare-details--plain')
    expect(screen.getAllByRole('radiogroup')).toHaveLength(1)
    const headerSwitcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')

    await fireEvent.click(
      within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
    ).toHaveAttribute('aria-checked', 'true')

    // Switching test case resets manual mode back to Read default cleanly.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
      },
    })

    expect(screen.getAllByText('cart-timeout output')).toHaveLength(2)
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')
  })

  it('hides Steps error badge when zero step errors exist and omits Trace context', async () => {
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
    const stepsView = renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
    })

    const stepsSection =
      stepsView.container.querySelector<HTMLElement>('.eval-steps-body')!
    expect(stepsSection.querySelector('.active-step-banner')).toBeNull()
    expect(
      within(stepsSection).queryByRole('group', { name: 'Error navigation' })
    ).toBeNull()
    expect(
      within(stepsSection).queryByRole('group', { name: 'step navigation' })
    ).toBeNull()
    const stepFields = within(stepsSection).getByRole('table', {
      name: 'Selected step fields',
    })
    const stepRow = within(stepFields).getByRole('group', { name: 'step' })
    expect(stepRow).toHaveTextContent('1 / 1')
    expect(stepRow).toHaveTextContent('query_logs')
    expect(stepRow).not.toHaveTextContent('gpt-5 · base')
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    stepsView.unmount()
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

    const detailsView = renderWithContexts(EvalCompareDetails, {
      model,
      row,
      runColors: colors,
    })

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
    detailsView.unmount()

    const stepsBubbleView = renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, row!, colors),
    })
    const stepsBubble =
      stepsBubbleView.container.querySelector<HTMLElement>('.eval-steps-body')!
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
    stepsBubbleView.unmount()
  })

  it('opens collapsed Steps on stepJumpRequest and hydrates step payload via onRequestStepDetail in EvalStepsBubble', async () => {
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
    const groups = buildCompareStepsGroups(model, model.rows[0]!, colors)

    const view = renderWithContexts(EvalStepsBubble, {
      groups,
      hydratedStepPayloads: hydrated,
      onRequestStepDetail,
      jumpRequest: {
        nonce: 1,
        runID: 'run-base',
        caseID: 'case-1',
        resultID: 'res-b',
        startIndex: 0,
        endIndex: 1,
      },
    })

    await waitFor(() => {
      expect(screen.getByText('read_metrics')).toBeVisible()
      expect(
        screen.queryByRole('group', { name: 'step navigation' })
      ).toBeNull()
      expect(screen.getByRole('group', { name: 'step' })).toHaveTextContent(
        '1 / 2'
      )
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
      component: EvalStepsBubble,
      componentProps: {
        groups,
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

      renderWithContexts(EvalStepsBubble, {
        groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
        onRequestStepDetail,
      })

      const stepsSection =
        document.querySelector<HTMLElement>('.eval-steps-body')!
      expect(stepsSection).toBeVisible()

      // Cost is null everywhere, so the in-axis metric renders as plain text without a dropdown trigger and zero swatch legends exist.
      expect(
        within(stepsSection).queryByRole('button', { name: /Tokens/ })
      ).toBeNull()
      expect(within(stepsSection).getByText('Tokens')).toBeVisible()
      expect(within(stepsSection).queryByText('Input')).toBeNull()
      expect(within(stepsSection).queryByText('Output')).toBeNull()

      // Base (1 step) and Target (2 steps) render crisp scatter dots (without heatmaps or attempt gutters).
      expect(stepsSection.querySelectorAll('.lc-area')).toHaveLength(0)
      expect(stepsSection.querySelectorAll('.eval-step-line')).toHaveLength(0)
      expect(
        stepsSection.querySelectorAll('rect.histogram-bar__fill')
      ).toHaveLength(0)
      expect(
        stepsSection.querySelectorAll('path.heatmap-contour')
      ).toHaveLength(0)
      expect(
        stepsSection.querySelector('.eval-step-chart__y-gutter')
      ).toBeNull()

      const baseDot1 = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      ) as SVGCircleElement
      expect(baseDot1).not.toBeNull()
      expect(baseDot1.tagName.toLowerCase()).toBe('circle')
      expect(baseDot1).toHaveClass('eval-step-scatter-dot')
      expect(baseDot1.getAttribute('fill')).toBe('#68a5d5')

      const targetDot2 = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m2"]'
      ) as SVGCircleElement
      expect(targetDot2).not.toBeNull()
      expect(targetDot2.getAttribute('fill')).toBe('#bcd943')

      expect(
        within(stepsSection).queryByRole('list', { name: 'Compared runs' })
      ).toBeNull()

      // Clicking Step 2 on the scatter plot selects diverging Step 2 (2 / 2: search_traces vs deepseek model) in side-by-side tinted cards.
      const plotHost = stepsSection.querySelector(
        '.eval-step-chart__plot-host'
      ) as HTMLElement
      expect(plotHost).not.toBeNull()
      await fireEvent.click(plotHost, { clientX: 269, clientY: 24 })
      await waitFor(() => {
        expect(onRequestStepDetail).toHaveBeenCalledWith('run-target', 't-m2')
        expect(
          within(stepsSection).queryByRole('group', { name: 'step navigation' })
        ).toBeNull()
        const stepRow = within(stepsSection).getByRole('group', {
          name: 'step',
        })
        expect(stepRow).not.toHaveClass('item-state')
        expect(stepRow).toHaveTextContent('2 / 2')
        expect(within(stepRow).getByText('sonnet (base):')).toHaveClass(
          'sr-only'
        )
        expect(within(stepRow).getByText('· base')).toHaveClass(
          'text-secondary'
        )
        expect(within(stepRow).getByText('deepseek:')).toHaveClass('sr-only')
        expect(stepRow).toHaveTextContent('search_traces')
        expect(
          stepsSection.querySelector('[data-step-bar="run-target:t-m2"]')
        ).toHaveAttribute('data-selected', 'true')
      })
      expect(
        stepsSection.querySelector('[data-step-bar="run-base:b-m1"]')
      ).not.toBeNull()

      // Clicking Step 1 on Base dot selects Step 1 across both runs, collapsing matching model turns to concise `model`.
      await fireEvent.click(plotHost, { clientX: 124, clientY: 24 })
      await waitFor(() => {
        const stepRow = within(stepsSection).getByRole('group', {
          name: 'step',
        })
        expect(stepRow).toHaveTextContent('1 / 2')
        expect(stepRow).toHaveTextContent('model')
        expect(stepRow.querySelector('.compare-step-metric-card')).toBeNull()
        expect(
          stepsSection.querySelector('[data-step-bar="run-base:b-m1"]')
        ).toHaveAttribute('data-selected', 'true')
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
      const colors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#bcd943'],
      ])
      renderWithContexts(EvalStepsBubble, {
        groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
      })

      const stepsSection =
        document.querySelector<HTMLElement>('.eval-steps-body')!
      // Passing step renders run-coloured scatter dot; failed step renders crisp red var(--color-error) scatter dot.
      const baseDot = stepsSection.querySelector(
        '[data-step-bar="run-base:b-m1"]'
      )!
      expect(baseDot.tagName.toLowerCase()).toBe('circle')
      expect(baseDot.getAttribute('data-step-bar-error')).toBeNull()
      expect(baseDot).toHaveClass('eval-step-scatter-dot')
      expect(baseDot.getAttribute('fill')).toBe('#68a5d5')

      const failedDot = stepsSection.querySelector(
        '[data-step-bar="run-target:t-m1"]'
      )!
      expect(failedDot.tagName.toLowerCase()).toBe('circle')
      expect(failedDot).toHaveClass('eval-step-scatter-dot--error')
      expect(failedDot.getAttribute('data-step-bar-error')).toBe('true')
      expect(failedDot.getAttribute('fill')).toBe('var(--color-error)')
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

    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0],
      runColors: colors,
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
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledOnce()
    expect(screen.getAllByText('other-case output')).toHaveLength(2)

    // Explicit runDisplayNames override disambiguates labels across comparison cards.
    const disambiguatedNames = new Map([
      ['run-base', 'sonnet (prompt-a)'],
      ['run-target', 'gpt-5 (prompt-b)'],
    ])
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1],
        runColors: colors,
        runDisplayNames: disambiguatedNames,
      },
    })
    const graderGroup = screen.getByRole('group', { name: 'reward comparison' })
    expect(within(graderGroup).getByText('sonnet (prompt-a)')).toBeVisible()
    expect(within(graderGroup).getByText('gpt-5 (prompt-b)')).toBeVisible()
    view.unmount()

    const stepsBubbleView = renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(
        model,
        model.rows[1]!,
        colors,
        null,
        disambiguatedNames
      ),
    })
    const disambiguatedStepGroup = screen.getByRole('group', { name: 'step' })
    expect(
      within(disambiguatedStepGroup).getByText('sonnet (prompt-a) (base):')
    ).toHaveClass('sr-only')
    expect(
      within(disambiguatedStepGroup).getByText('gpt-5 (prompt-b):')
    ).toHaveClass('sr-only')
    stepsBubbleView.unmount()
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
      const colors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ])
      const groups = buildCompareStepsGroups(model, model.rows[0]!, colors)
      const view = renderWithContexts(EvalStepsBubble, {
        groups,
        textDiffMode: 'read',
        onRequestStepDetail,
      })

      const stepsSection =
        view.container.querySelector<HTMLElement>('.eval-steps-body')!

      // Defaults to Step 2 where target failed, and hydrates BOTH runs present at Step 2!
      expect(
        within(stepsSection).queryByRole('group', { name: 'step navigation' })
      ).toBeNull()
      const stepGroup = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(stepGroup).toHaveTextContent('2 / 2')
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

      // Step 1 shows deduplicated shared `step` and shared `input`, differing tinted `output`, and side-by-side tinted metric cards.
      const keyboardSurface = within(stepsSection).getByRole('application', {
        name: 'Step tokens scatter chart',
      })
      await fireEvent.focus(keyboardSurface)
      await fireEvent.keyDown(keyboardSurface, { key: 'ArrowLeft' })
      await fireEvent.keyDown(keyboardSurface, { key: 'Enter' })
      await waitFor(() => {
        expect(stepGroup).toHaveTextContent('1 / 2')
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
      expect(
        within(outputGroup).queryByRole('radiogroup', {
          name: 'step output diff view',
        })
      ).toBeNull()

      const tintedCards = outputGroup.querySelectorAll(
        '.compare-step-tinted-card'
      )
      expect(tintedCards).toHaveLength(2)
      expect(tintedCards[0]!.getAttribute('style')).toContain(
        '--run-color: #68a5d5'
      )
      expect(
        within(tintedCards[0]! as HTMLElement).getByText('· base')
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

      // Switching diff mode to Unified diff drives step output diff cleanly.
      await view.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups,
          textDiffMode: 'unified',
          onRequestStepDetail,
        },
      })
      expect(
        within(outputGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()

      // Per-run duration, tokens, and cost render side-by-side tinted cards (without outer .item-state hover or <thead> tables) and trace_id is omitted.
      const durationGroup = within(stepsSection).getByRole('group', {
        name: 'duration',
      })
      expect(durationGroup).not.toHaveClass('item-state')
      expect(durationGroup.querySelector('table')).toBeNull()
      const durationPair = durationGroup.querySelector('.compare-read-pair')!
      expect(durationPair).not.toBeNull()
      const durationBaseCard = durationPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="base"]'
      )!
      const durationTargetCard = durationPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="target"]'
      )!
      expect(durationBaseCard).toHaveTextContent('gpt-5')
      expect(durationBaseCard).toHaveTextContent('· base')
      expect(durationBaseCard).toHaveTextContent('1.000 s')
      expect(durationTargetCard).toHaveTextContent('claude-sonnet')
      expect(durationTargetCard).toHaveTextContent('1.500 s')
      expect(durationTargetCard).toHaveTextContent('+500.0 ms')

      const tokensGroup = within(stepsSection).getByRole('group', {
        name: 'tokens',
      })
      expect(tokensGroup).not.toHaveClass('item-state')
      expect(tokensGroup.querySelector('table')).toBeNull()
      const tokensPair = tokensGroup.querySelector('.compare-read-pair')!
      const tokensBaseCard = tokensPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="base"]'
      )!
      const tokensTargetCard = tokensPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="target"]'
      )!
      expect(tokensBaseCard).toHaveTextContent('500')
      expect(tokensBaseCard).toHaveTextContent('(400 in / 100 out)')
      expect(tokensTargetCard).toHaveTextContent('800')
      expect(tokensTargetCard).toHaveTextContent('(600 in / 200 out)')
      expect(tokensTargetCard).toHaveTextContent('+300')

      const costGroup = within(stepsSection).getByRole('group', {
        name: 'cost',
      })
      expect(costGroup).not.toHaveClass('item-state')
      expect(costGroup.querySelector('table')).toBeNull()
      const costPair = costGroup.querySelector('.compare-read-pair')!
      const costBaseCard = costPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="base"]'
      )!
      const costTargetCard = costPair.querySelector<HTMLElement>(
        '.compare-step-metric-card[data-compare-side="target"]'
      )!
      expect(costBaseCard).toHaveTextContent('$0.0100')
      expect(costTargetCard).toHaveTextContent('$0.0200')
      expect(costTargetCard).toHaveTextContent('+$0.0100')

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
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])
    renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
    })

    const stepsSection =
      document.querySelector<HTMLElement>('.eval-steps-body')!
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

    // Shared case: single Test case input precedes output comparison and Test case target inline inside Results.
    const resultsWrap = document.querySelector(
      '.detail-bubble__content'
    ) as HTMLElement
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()
    const sharedTargetTable = within(resultsWrap).getByRole('table', {
      name: 'Test case target',
    })
    expect(sharedTargetTable).toHaveTextContent('pool exhaustion')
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
    const sharedOutputGroup = within(resultsWrap).getByRole('group', {
      name: 'output comparison',
    })
    expect(
      Boolean(
        sharedInputTable.compareDocumentPosition(sharedOutputGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        sharedOutputGroup.compareDocumentPosition(sharedTargetTable) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)

    // Drifted case: drifted input comparison renders before output comparison and target comparison inside Results.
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
    expect(within(targetCompareGroup).getByText('· base')).toBeVisible()

    expect(
      within(resultsWrap).queryByRole('table', { name: 'Test case input' })
    ).toBeNull()
    const inputCompareGroup = within(resultsWrap).getByRole('group', {
      name: 'input comparison',
    })
    const driftedOutputGroup = within(resultsWrap).getByRole('group', {
      name: 'output comparison',
    })
    expect(
      Boolean(
        inputCompareGroup.compareDocumentPosition(driftedOutputGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        driftedOutputGroup.compareDocumentPosition(targetCompareGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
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
        metadata: {
          kind: 'map',
          value: [
            { key: 'environment', value: { kind: 'string', value: 'staging' } },
          ],
        },
        localTags: ['flaky'],
        localNote: 'Shared compare note',
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'target-case-1',
        sourceCaseID: null,
        compareKey: 'shared-case-key',
        metadata: {
          kind: 'map',
          value: [
            { key: 'environment', value: { kind: 'string', value: 'staging' } },
          ],
        },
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
        }),
        onAddTag,
        onSaveNote,
      },
    })

    const metadataTable = screen.getByRole('table', {
      name: 'Test case metadata',
    })
    const table = screen.getByRole('table', { name: 'Local annotations' })
    expect(
      Boolean(
        metadataTable.compareDocumentPosition(table) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(within(table).getByText('local · across 2 runs')).toBeVisible()
    expect(within(table).getByText('flaky')).toBeVisible()
    for (const card of table.querySelectorAll('.detail-property__card')) {
      expect(card).not.toHaveClass('item-state')
    }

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
    }) as HTMLTextAreaElement
    expect(
      within(table).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()
    await fireEvent.input(noteInput, {
      target: { value: 'Draft compare edit' },
    })
    expect(
      within(table).getByRole('button', { name: 'Discard note changes' })
    ).toBeEnabled()
    expect(
      within(table).getByRole('button', { name: 'Apply note' })
    ).toBeEnabled()

    // Editing back to baseline hides buttons immediately, and blur does not save.
    await fireEvent.input(noteInput, {
      target: { value: 'Shared compare note' },
    })
    expect(
      within(table).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()
    expect(onSaveNote).not.toHaveBeenCalled()

    await fireEvent.input(noteInput, {
      target: { value: 'Draft compare edit' },
    })
    await fireEvent.blur(noteInput)
    expect(onSaveNote).not.toHaveBeenCalled()
    await fireEvent.keyDown(noteInput, { key: 'Escape' })
    expect(noteInput.value).toBe('Shared compare note')
    expect(
      within(table).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()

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

  it('defaults Results header switcher to Read, switches to Unified diff, preserves canonical copy, supports keyboard navigation, and resets override on case or base switch', async () => {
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
    expect(
      within(outputGroup).queryByRole('radiogroup', {
        name: 'output diff view',
      })
    ).toBeNull()
    const switcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    const readRadio = within(switcher).getByRole('radio', { name: 'Read' })
    const unifiedRadio = within(switcher).getByRole('radio', {
      name: 'Unified diff',
    })
    const splitRadio = within(switcher).getByRole('radio', {
      name: 'Split diff',
    })
    expect(readRadio).toHaveAttribute('aria-checked', 'true')
    expect(unifiedRadio).toHaveAttribute('aria-checked', 'false')
    expect(splitRadio).toHaveAttribute('aria-checked', 'false')

    expect(readRadio).toHaveAttribute('data-tip', 'Read')
    expect(readRadio).toHaveClass('tooltip', 'tooltip-bottom')
    expect(unifiedRadio).toHaveAttribute('data-tip', 'Unified diff')
    expect(unifiedRadio).toHaveClass('tooltip', 'tooltip-bottom')
    expect(splitRadio).toHaveAttribute('data-tip', 'Split diff')
    expect(splitRadio).toHaveClass('tooltip', 'tooltip-bottom')

    // Read default shows Base and Target side-by-side pair structure.
    expect(
      outputGroup.querySelector('.stacked-outputs.compare-read-pair')
    ).not.toBeNull()
    const readCards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    expect(readCards).toHaveLength(2)

    // Switch to Unified via Right arrow (no noisy .eval-diff__unified-head bar).
    await fireEvent.keyDown(readRadio, { key: 'ArrowRight' })
    expect(unifiedRadio).toHaveAttribute('aria-checked', 'true')

    const unifiedSurface = within(outputGroup).getByRole('region', {
      name: /Unified diff$/,
    })
    expect(unifiedSurface.querySelector('.eval-diff__unified-head')).toBeNull()
    expect(
      within(unifiedSurface).queryByRole('button', { name: /^Copy / })
    ).toBeNull()
    expect(
      Array.from(unifiedSurface.querySelectorAll('del')).map(
        el => el.textContent
      )
    ).toEqual(['restart', 'api'])
    expect(
      Array.from(unifiedSurface.querySelectorAll('ins')).map(
        el => el.textContent
      )
    ).toEqual(['scale', 'db'])

    // Group copy action stays bound to canonical telemetry outputs in Unified mode.
    copyText.mockClear()
    await fireEvent.click(
      within(outputGroup).getByRole('button', { name: 'Copy compared outputs' })
    )
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(
        'gpt-5: Check connection pool metrics and restart checkout-api.\n\nclaude-sonnet: Check connection pool metrics and scale checkout-db.'
      )
    })

    // Switching back to Read via Left arrow renders formatted Base and Target cards with per-card copy.
    await fireEvent.keyDown(unifiedRadio, { key: 'ArrowLeft' })
    expect(readRadio).toHaveAttribute('aria-checked', 'true')
    const cards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    expect(cards).toHaveLength(2)
    expect(cards[1]!.querySelector('del')).toBeNull()
    expect(
      within(cards[1]!).getByText(
        'Check connection pool metrics and scale checkout-db.'
      )
    ).toBeVisible()
    copyText.mockClear()
    await fireEvent.click(
      within(cards[1]!).getByRole('button', {
        name: 'Copy claude-sonnet output',
      })
    )
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(
        'Check connection pool metrics and scale checkout-db.'
      )
    })

    // Switch to Unified, then switch case -> manual override resets back to Read default.
    await fireEvent.click(unifiedRadio)
    expect(unifiedRadio).toHaveAttribute('aria-checked', 'true')
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: modelFromBase,
        row: modelFromBase.rows[1]!,
        runColors,
      },
    })
    const unrelatedSwitcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(unrelatedSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')

    // Manual Unified selection on low-overlap case renders line-level diff cleanly without word noise.
    await fireEvent.click(
      within(unrelatedSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    const lowDiffSurface = within(
      screen.getByRole('group', { name: 'output comparison' })
    ).getByRole('region', { name: /Unified diff$/ })
    expect(lowDiffSurface.querySelector('del')).toBeNull()
    expect(
      within(lowDiffSurface).getByText(
        'HTTP/2 multiplexes binary frames over a single TCP stream.'
      )
    ).toBeVisible()

    // Switching base run resets manual override back to Read default.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: modelFromTargetAsBase,
        row: modelFromTargetAsBase.rows[1]!,
        runColors,
      },
    })
    const resetSwitcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(resetSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')

    view.unmount()
  })

  it('diffs key-sorted JSON without fake key-order noise and omits mode switcher when base or candidate output is absent', async () => {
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

    // Identical after key sorting -> defaults to Read, shows Identical to base in Unified.
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors,
    })
    const sameSwitcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(sameSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')
    await fireEvent.click(
      within(sameSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    expect(screen.getByText('Identical to base')).toBeVisible()

    // Reordered keys + single changed value -> resets to Read on case switch, Unified highlights only 500 -> 503 with mono enabled.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[1]!,
        runColors,
      },
    })
    const editSwitcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(editSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')
    await fireEvent.click(
      within(editSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    const diffRegion = within(outputGroup).getByRole('region', {
      name: /Unified diff$/,
    })
    expect(diffRegion.closest('.eval-diff')).toHaveClass('eval-diff--mono')
    expect(
      Array.from(diffRegion.querySelectorAll('del')).map(el => el.textContent)
    ).toEqual(['500'])
    expect(
      Array.from(diffRegion.querySelectorAll('ins')).map(el => el.textContent)
    ).toEqual(['503'])

    // No base output -> mode switcher omitted.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[2]!,
        runColors,
      },
    })
    expect(
      screen.queryByRole('radiogroup', { name: 'Comparison diff view' })
    ).toBeNull()

    view.unmount()
  })

  it('pairs k=3 multi-trial outputs, expands collapsed context blocks, supports Split at >=560px with narrow fallback, and handles too-large fallbacks', async () => {
    let mockedWidth = 680
    const clientWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockImplementation(() => mockedWidth)

    try {
      const longBase = Array.from({ length: 1600 }, (_, i) => `tok${i}`).join(
        ' '
      )
      const longEdited = Array.from({ length: 1600 }, (_, i) =>
        i === 1599 ? 'edited_tok' : `tok${i}`
      ).join(' ')
      const longLinesBase = Array.from(
        { length: 16 },
        (_, i) => `step log line ${i + 1}`
      ).join('\n')
      const longLinesTarget = Array.from({ length: 16 }, (_, i) =>
        i === 14 ? 'step log line 15 updated' : `step log line ${i + 1}`
      ).join('\n')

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
          id: 'case-context',
          sourceCaseID: 'case-context',
          ordinal: 1,
          results: [
            makeResult({
              id: 'b-ctx',
              caseID: 'case-context',
              output: { kind: 'string', value: longLinesBase },
            }),
          ],
        }),
        makeCase({
          id: 'case-large',
          sourceCaseID: 'case-large',
          ordinal: 2,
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
          id: 'case-context',
          sourceCaseID: 'case-context',
          ordinal: 1,
          results: [
            makeResult({
              id: 't-ctx',
              caseID: 'case-context',
              output: { kind: 'string', value: longLinesTarget },
            }),
          ],
        }),
        makeCase({
          id: 'case-large',
          sourceCaseID: 'case-large',
          ordinal: 2,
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

      // Multi-trial Test case defaults immediately to Trial 1 without needing a repeat row selection.
      const k3HeaderSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      expect(
        within(k3HeaderSwitcher).getByRole('radio', { name: 'Read' })
      ).toHaveAttribute('aria-checked', 'true')
      const trialNav = screen.getByRole('group', { name: 'Trial navigation' })
      expect(trialNav.querySelector('.error-nav__dot')).toBeNull()
      expect(screen.getByLabelText('Trial 1 of 3')).toHaveTextContent(
        '[1/3 trials]'
      )
      expect(
        within(trialNav).getByRole('button', { name: 'Previous trial' })
      ).toBeDisabled()
      expect(
        document.querySelector('.detail-bubble__heading')?.textContent
      ).not.toContain('· Trial 1')

      const outputGroup = screen.getByRole('group', {
        name: 'output comparison',
      })
      // Read mode scoped to Trial 1 renders aligned Base | Target cards without sibling Trial 2/3 dumps.
      expect(
        outputGroup.querySelectorAll('.compare-read-pair .stacked-output-card')
      ).toHaveLength(2)
      expect(
        within(outputGroup).getByText('Check service A and B')
      ).toBeVisible()
      expect(
        within(outputGroup).getByText('Check service A and C')
      ).toBeVisible()
      expect(within(outputGroup).queryByText('Exact matching trial')).toBeNull()
      expect(
        within(outputGroup).queryByText(
          'Kubernetes pod evicted due to memory pressure'
        )
      ).toBeNull()

      await fireEvent.click(
        within(k3HeaderSwitcher).getByRole('radio', { name: 'Unified diff' })
      )

      expect(
        Array.from(outputGroup.querySelectorAll('del')).map(
          el => el.textContent
        )
      ).toEqual(['B'])
      expect(
        Array.from(outputGroup.querySelectorAll('ins')).map(
          el => el.textContent
        )
      ).toEqual(['C'])

      // Stepping trials preserves active Unified diff mode across Trial 1 -> Trial 3 -> Trial 1.
      const nextTrialBtn = within(trialNav).getByRole('button', {
        name: 'Next trial',
      })
      const prevTrialBtn = within(trialNav).getByRole('button', {
        name: 'Previous trial',
      })
      await fireEvent.click(nextTrialBtn)
      await fireEvent.click(nextTrialBtn)
      expect(screen.getByLabelText('Trial 3 of 3')).toHaveTextContent(
        '[3/3 trials]'
      )
      expect(nextTrialBtn).toBeDisabled()
      expect(
        within(k3HeaderSwitcher).getByRole('radio', { name: 'Unified diff' })
      ).toHaveAttribute('aria-checked', 'true')
      expect(within(outputGroup).getByText(/CSS/)).toBeVisible()

      await fireEvent.click(prevTrialBtn)
      await fireEvent.click(prevTrialBtn)
      expect(screen.getByLabelText('Trial 1 of 3')).toHaveTextContent(
        '[1/3 trials]'
      )
      expect(prevTrialBtn).toBeDisabled()

      // Split mode keeps run names in column heads without duplicating Trial 1 when scoped.
      await fireEvent.click(
        within(k3HeaderSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      const k3SplitHeads = outputGroup.querySelectorAll(
        '.eval-diff__split-head'
      )
      expect(k3SplitHeads.length).toBeGreaterThan(0)
      expect(
        within(k3SplitHeads[0]! as HTMLElement).queryByText('Trial 1')
      ).toBeNull()

      // Single-trial (k=1) cases still show output comparison directly at Test case level.
      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model,
          row: model.rows[1]!,
          selectedRepeatOrdinal: null,
          runColors,
        },
      })
      const ctxSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      await fireEvent.click(
        within(ctxSwitcher).getByRole('radio', { name: 'Unified diff' })
      )
      const ctxGroup = screen.getByRole('group', { name: 'output comparison' })
      expect(within(ctxGroup).queryByText('step log line 1')).toBeNull()
      const expandContextBtn = within(ctxGroup).getByRole('button', {
        name: /Show \d+ unchanged lines/,
      })
      await fireEvent.click(expandContextBtn)
      expect(within(ctxGroup).getByText('step log line 1')).toBeVisible()

      await fireEvent.click(
        within(ctxSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      expect(
        within(ctxGroup).getByRole('region', { name: /Split diff$/ })
      ).toBeVisible()
      expect(
        ctxGroup.querySelector('.eval-diff[data-diff-mode="split"]')
      ).not.toBeNull()

      // Below 560px, Split automatically renders Unified layout so columns never crush.
      mockedWidth = 420
      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model,
          row: model.rows[2]!,
          runColors,
        },
      })
      const largeSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      expect(
        within(largeSwitcher).getByRole('radio', { name: 'Read' })
      ).toHaveAttribute('aria-checked', 'true')
      await fireEvent.click(
        within(largeSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      expect(screen.getByText('Diff skipped: output too large')).toBeVisible()
      expect(screen.getByText(longEdited)).toBeVisible()

      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model,
          row: model.rows[1]!,
          runColors,
        },
      })
      const narrowGroup = screen.getByRole('group', {
        name: 'output comparison',
      })
      const narrowSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      await fireEvent.click(
        within(narrowSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      expect(
        narrowGroup.querySelector(
          '.eval-diff[data-requested-diff-mode="split"][data-diff-mode="unified"]'
        )
      ).not.toBeNull()
      expect(
        within(narrowGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()

      view.unmount()
    } finally {
      clientWidthSpy.mockRestore()
    }
  })

  it('scopes a 3-run Compare model to Base plus activeTargetRunID and renders Unified line diff cleanly', async () => {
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
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-same', '#8bd3b3'],
      ['run-edit', '#f0a65b'],
    ])
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      activeTargetRunID: 'run-edit',
      runColors,
    })

    // Aggregate reward comparison keeps all 3 runs, while output comparison and diffs scope to Base + activeTargetRunID.
    const graderGroup = screen.getByRole('group', { name: 'reward comparison' })
    expect(graderGroup.querySelectorAll('.compare-grade-item')).toHaveLength(3)
    expect(within(graderGroup).getByText('gpt-5')).toBeVisible()
    expect(within(graderGroup).getByText('o3-mini')).toBeVisible()
    expect(within(graderGroup).getByText('claude-sonnet')).toBeVisible()

    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(within(outputGroup).getByText('gpt-5')).toBeVisible()
    expect(within(outputGroup).getByText('claude-sonnet')).toBeVisible()
    expect(within(outputGroup).queryByText('o3-mini')).toBeNull()
    const switcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    await fireEvent.click(
      within(switcher).getByRole('radio', { name: 'Unified diff' })
    )
    const unified = within(outputGroup).getByRole('region', {
      name: /Unified diff$/,
    })
    expect(
      Array.from(unified.querySelectorAll('del')).map(el => el.textContent)
    ).toEqual(['pool'])
    expect(
      Array.from(unified.querySelectorAll('ins')).map(el => el.textContent)
    ).toEqual(['metrics'])
    const removedLine = unified.querySelector('[data-diff-line-kind="removed"]')
    const addedLine = unified.querySelector('[data-diff-line-kind="added"]')
    expect(removedLine?.querySelector('.eval-diff__text')?.textContent).toBe(
      'Line 1: check pool'
    )
    expect(addedLine?.querySelector('.eval-diff__text')?.textContent).toBe(
      'Line 1: check metrics'
    )

    // Switching activeTargetRunID swaps pairwise outputs to Base + o3-mini while preserving all 3 aggregate graders.
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[0]!,
        activeTargetRunID: 'run-same',
        runColors,
      },
    })
    expect(within(graderGroup).getByText('claude-sonnet')).toBeVisible()
    expect(within(outputGroup).getByText('o3-mini')).toBeVisible()
    expect(within(outputGroup).queryByText('claude-sonnet')).toBeNull()

    view.unmount()
  })

  it('renders CompareStepTintedCard with a 2-row header-over-body flex-column layout', () => {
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
    expect(directChildren).toHaveLength(2)
    expect(directChildren[0]).toHaveClass('compare-step-tinted-card__header')
    expect(directChildren[1]).toHaveClass('compare-step-tinted-card__body')

    const header = cardWithTrial!.querySelector<HTMLElement>(
      '.compare-step-tinted-card__header'
    )!
    const lead = header.querySelector<HTMLElement>(
      '.compare-step-tinted-card__lead'
    )!
    expect(lead.querySelector('.compare-step-tinted-card__dot')).not.toBeNull()
    expect(within(lead).getByText('gpt-5')).toHaveClass(
      'compare-step-tinted-card__name'
    )
    expect(within(lead).getByText('#1')).toBeVisible()
    const baseBadge = within(lead).getByText('· base')
    expect(baseBadge).toHaveClass('text-secondary')

    const aside = header.querySelector<HTMLElement>(
      '.compare-step-tinted-card__aside'
    )!
    const copyWrap = aside.querySelector('.compare-step-tinted-card__copy')!
    expect(copyWrap).not.toBeNull()
    expect(
      Boolean(
        lead.compareDocumentPosition(aside) & Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)

    const body = cardWithTrial!.querySelector<HTMLElement>(
      '.compare-step-tinted-card__body'
    )!
    expect(within(body).getByText('trial response')).toBeVisible()
    expect(body.querySelector('.sr-only')).toBeNull()
    withTrial.unmount()

    const withoutTrial = renderWithContexts(CompareStepTintedCard, {
      runName: 'claude-sonnet',
      trialLabel: null,
      isBase: false,
      color: '#f0a65b',
      fieldName: 'output',
      path: 'plain-output',
      value: { kind: 'string', value: 'plain response' },
    })
    const cardWithoutTrial = withoutTrial.container.querySelector<HTMLElement>(
      '.compare-step-tinted-card'
    )!
    expect(Array.from(cardWithoutTrial.children)).toHaveLength(2)
    expect(within(cardWithoutTrial).getByText('claude-sonnet')).toBeVisible()
    expect(within(cardWithoutTrial).queryByText('· base')).toBeNull()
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
    expect(
      within(outputGroup).queryByRole('radiogroup', {
        name: 'output diff view',
      })
    ).toBeNull()
    const switcher = screen.getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(switcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')

    // Read default renders formatted Base and candidate MarkdownText outputs.
    const cards = outputGroup.querySelectorAll<HTMLElement>(
      '.stacked-output-card'
    )
    expect(cards[0]!.querySelector('.markdown-text strong')).toHaveTextContent(
      'pool'
    )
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

    // Switching header mode to Unified renders Markdown diff cleanly.
    await fireEvent.click(
      within(switcher).getByRole('radio', { name: 'Unified diff' })
    )
    const unified = within(outputGroup).getByRole('region', {
      name: /Unified diff$/,
    })
    expect(unified.querySelector('del')).toHaveTextContent('pool')
    expect(unified.querySelector('ins')).toHaveTextContent('timeout')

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
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#f0a65b'],
    ])
    const groups = buildCompareStepsGroups(model, model.rows[0]!, colors)
    const view = renderWithContexts(EvalStepsBubble, {
      groups,
      textDiffMode: 'read',
    })

    const stepsSection =
      view.container.querySelector<HTMLElement>('.eval-steps-body')!
    expect(
      within(stepsSection).queryByRole('group', { name: 'step navigation' })
    ).toBeNull()
    const stepFields = within(stepsSection).getByRole('table', {
      name: 'Selected step fields',
    })
    const stepGroup = within(stepFields).getByRole('group', { name: 'step' })

    // Step 1: shared model step renders Markdown via DetailProperty.
    expect(stepGroup).toHaveTextContent('1 / 3')
    const sharedModelOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(
      sharedModelOut.querySelector('.markdown-text [role="heading"]')
    ).toHaveTextContent('Plan')

    // Step 2: differing tool outputs default to Read (aligned pre blocks), and Unified enables monospace scroll diffs.
    await view.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups,
        textDiffMode: 'read',
        jumpRequest: {
          nonce: 1,
          runID: 'run-base',
          caseID: 'case-1',
          resultID: 'res-base-fmt',
          startIndex: 1,
          endIndex: 2,
        },
      },
    })
    await waitFor(() => {
      expect(stepGroup).toHaveTextContent('2 / 3')
    })
    const toolCompareOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(
      within(toolCompareOut).queryByRole('radiogroup', {
        name: 'step output diff view',
      })
    ).toBeNull()
    const preBlocks = toolCompareOut.querySelectorAll(
      'pre.attribute-value__pre'
    )
    expect(preBlocks).toHaveLength(2)
    expect(preBlocks[0]?.textContent).toBe(cliBase)
    expect(preBlocks[1]?.textContent).toBe(cliTarget)

    await view.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups,
        textDiffMode: 'unified',
      },
    })
    const toolUnified = within(toolCompareOut).getByRole('region', {
      name: /Unified diff$/,
    })
    expect(toolUnified.closest('.eval-diff')).toHaveClass('eval-diff--mono')
    expect(
      toolUnified.querySelector('.eval-diff__text.font-mono')
    ).not.toBeNull()
    expect(toolUnified.querySelector('del')).toHaveTextContent('Running')
    expect(toolUnified.querySelector('ins')).toHaveTextContent('CrashLoop')
    const equalCliText = toolUnified.querySelector(
      '[data-diff-line-kind="equal"] .eval-diff__text'
    )
    expect(equalCliText?.textContent).toBe('POD      STATUS')

    // Step 3: shared valid JSON tool output keeps JsonEditor folding intact.
    await view.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups,
        textDiffMode: 'unified',
        jumpRequest: {
          nonce: 2,
          runID: 'run-base',
          caseID: 'case-1',
          resultID: 'res-base-fmt',
          startIndex: 2,
          endIndex: 3,
        },
      },
    })
    await waitFor(() => {
      expect(stepGroup).toHaveTextContent('3 / 3')
    })
    const jsonCompareOut = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(jsonCompareOut.querySelector('pre.attribute-value__pre')).toBeNull()
    expect(foldedRanges(jsonEditorView(jsonCompareOut).state).size).toBe(1)

    view.unmount()
  })

  it('supports Unified, Read, and Split modes for differing case input and differing step input', async () => {
    const clientWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(680)

    try {
      const baseRun = makeRun('run-base', 'gpt-5', [
        makeCase({
          id: 'c-in-diff',
          input: {
            kind: 'string',
            value: 'Investigate checkout-api 500 latency\nRegion: us-east-1',
          },
          results: [
            makeResult({
              id: 'r-in-b',
              output: { kind: 'string', value: 'done' },
              steps: [
                makeStep({
                  id: 's-in-b',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'check_pods',
                  input: {
                    kind: 'string',
                    value: 'kubectl get pods -n staging',
                  },
                  output: null,
                }),
              ],
            }),
          ],
        }),
      ])
      const targetRun = makeRun('run-target', 'claude-sonnet', [
        makeCase({
          id: 'c-in-diff',
          input: {
            kind: 'string',
            value: 'Investigate checkout-api 503 latency\nRegion: us-east-1',
          },
          results: [
            makeResult({
              id: 'r-in-t',
              output: { kind: 'string', value: 'done' },
              steps: [
                makeStep({
                  id: 's-in-t',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'check_pods',
                  input: { kind: 'string', value: 'kubectl get pods -n prod' },
                  output: null,
                }),
              ],
            }),
          ],
        }),
      ])

      const model = buildEvalComparison(baseRun, [targetRun])
      const colors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ])
      const view = renderWithContexts(EvalCompareDetails, {
        model,
        row: model.rows[0]!,
        runColors: colors,
      })

      const headerSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      expect(screen.getAllByRole('radiogroup')).toHaveLength(1)
      expect(
        within(headerSwitcher).getByRole('radio', { name: 'Read' })
      ).toHaveAttribute('aria-checked', 'true')

      const resultsPanel = document.querySelector<HTMLElement>(
        '.detail-bubble__content'
      )!
      const inputGroup = within(resultsPanel).getByRole('group', {
        name: 'input comparison',
      })
      expect(
        inputGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(2)
      expect(
        inputGroup.querySelector('.compare-step-tinted-list.compare-read-pair')
      ).not.toBeNull()

      await fireEvent.click(
        within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
      )
      expect(
        within(inputGroup)
          .getByRole('region', { name: /Unified diff$/ })
          .querySelector('ins')
      ).toHaveTextContent('503')

      await fireEvent.click(
        within(headerSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      expect(
        within(inputGroup).getByRole('region', { name: /Split diff$/ })
      ).toBeVisible()

      await fireEvent.click(
        within(headerSwitcher).getByRole('radio', { name: 'Read' })
      )
      expect(
        inputGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(2)
      view.unmount()

      const stepsBubbleGroups = buildCompareStepsGroups(
        model,
        model.rows[0]!,
        colors
      )
      const stepsView = renderWithContexts(EvalStepsBubble, {
        groups: stepsBubbleGroups,
        textDiffMode: 'read',
      })
      const stepsSection =
        stepsView.container.querySelector<HTMLElement>('.eval-steps-body')!
      const stepInputGroup = within(stepsSection).getByRole('group', {
        name: 'input',
      })
      expect(
        stepInputGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(2)
      expect(
        stepInputGroup.querySelector(
          '.compare-step-tinted-list .compare-read-pair'
        )
      ).not.toBeNull()

      await stepsView.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups: stepsBubbleGroups,
          textDiffMode: 'unified',
        },
      })
      expect(
        within(stepInputGroup)
          .getByRole('region', { name: /Unified diff$/ })
          .querySelector('ins')
      ).toHaveTextContent('prod')

      await stepsView.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups: stepsBubbleGroups,
          textDiffMode: 'split',
        },
      })
      expect(
        within(stepInputGroup).getByRole('region', { name: /Split diff$/ })
      ).toBeVisible()

      await stepsView.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups: stepsBubbleGroups,
          textDiffMode: 'read',
        },
      })
      expect(
        stepInputGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(2)
      stepsView.unmount()
    } finally {
      clientWidthSpy.mockRestore()
    }
  })

  it('pairs differing k=3 repeat extras and metadata JSON through EvalInlineDiff under Unified and Split without stacking 6 cards, and suppresses double base labelling in Read mode', async () => {
    const clientWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(680)

    try {
      const execValue = (stepName: string, attempts: number) => ({
        kind: 'map' as const,
        value: [
          {
            key: 'last_tool',
            value: { kind: 'string' as const, value: stepName },
          },
          {
            key: 'attempts',
            value: { kind: 'int64' as const, value: BigInt(attempts) },
          },
        ],
      })

      const baseRun = makeRun('run-base', 'gpt-5', [
        makeCase({
          id: 'case-meta-k3',
          sourceCaseID: 'case-meta-k3',
          metadata: {
            kind: 'map',
            value: [
              {
                key: 'routing',
                value: {
                  kind: 'map',
                  value: [
                    {
                      key: 'region',
                      value: { kind: 'string', value: 'us-west' },
                    },
                  ],
                },
              },
            ],
          },
          results: [
            makeResult({
              id: 'b-r1',
              caseID: 'case-meta-k3',
              repeatIndex: 0,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  { key: 'agent_execution', value: execValue('read_logs', 1) },
                ],
              },
              steps: [],
            }),
            makeResult({
              id: 'b-r2',
              caseID: 'case-meta-k3',
              repeatIndex: 1,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'agent_execution',
                    value: execValue('read_metrics', 2),
                  },
                ],
              },
              steps: [],
            }),
            makeResult({
              id: 'b-r3',
              caseID: 'case-meta-k3',
              repeatIndex: 2,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'agent_execution',
                    value: execValue('read_traces', 3),
                  },
                ],
              },
              steps: [],
            }),
          ],
        }),
      ])

      const targetRun = makeRun('run-target', 'claude-sonnet', [
        makeCase({
          id: 'case-meta-k3',
          sourceCaseID: 'case-meta-k3',
          metadata: {
            kind: 'map',
            value: [
              {
                key: 'routing',
                value: {
                  kind: 'map',
                  value: [
                    {
                      key: 'region',
                      value: { kind: 'string', value: 'ca-central' },
                    },
                  ],
                },
              },
            ],
          },
          results: [
            makeResult({
              id: 't-r1',
              caseID: 'case-meta-k3',
              repeatIndex: 0,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  { key: 'agent_execution', value: execValue('query_logs', 1) },
                ],
              },
              steps: [],
            }),
            makeResult({
              id: 't-r2',
              caseID: 'case-meta-k3',
              repeatIndex: 1,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'agent_execution',
                    value: execValue('read_metrics', 2),
                  },
                ],
              },
              steps: [],
            }),
            makeResult({
              id: 't-r3',
              caseID: 'case-meta-k3',
              repeatIndex: 2,
              output: null,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'agent_execution',
                    value: execValue('fetch_traces', 4),
                  },
                ],
              },
              steps: [],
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

      // Test case defaults immediately to Trial 1, rendering Trial 1 differing agent_execution alongside shared case routing.
      const trial1Exec = screen.getByRole('group', { name: 'agent_execution' })
      expect(trial1Exec).not.toHaveClass('item-state')
      expect(within(trial1Exec).getByText('read_logs')).toBeVisible()
      expect(within(trial1Exec).getByText('query_logs')).toBeVisible()
      const routingAtCaseLevel = screen.getByRole('group', { name: 'routing' })
      expect(routingAtCaseLevel).not.toHaveClass('item-state')
      expect(
        routingAtCaseLevel.querySelectorAll('.compare-read-pair')
      ).toHaveLength(1)

      // Identical Trial 2 collapses into shared DetailProperty while differing Trial 3 exposes Read/Unified/Split diffs.
      const metaTrialNav = screen.getByRole('group', {
        name: 'Trial navigation',
      })
      const metaNextTrialBtn = within(metaTrialNav).getByRole('button', {
        name: 'Next trial',
      })
      await fireEvent.click(metaNextTrialBtn)
      expect(screen.getByLabelText('Trial 2 of 3')).toHaveTextContent(
        '[2/3 trials]'
      )
      expect(
        screen.getByRole('group', { name: 'agent_execution' })
      ).toHaveClass('item-state')

      await fireEvent.click(metaNextTrialBtn)
      expect(screen.getByLabelText('Trial 3 of 3')).toHaveTextContent(
        '[3/3 trials]'
      )

      const headerSwitcher = screen.getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      expect(
        within(headerSwitcher).getByRole('radio', { name: 'Read' })
      ).toHaveAttribute('aria-checked', 'true')

      const execGroup = screen.getByRole('group', { name: 'agent_execution' })
      const routingGroup = screen.getByRole('group', { name: 'routing' })
      expect(execGroup).not.toHaveClass('item-state')
      expect(routingGroup).not.toHaveClass('item-state')
      expect(execGroup.querySelectorAll('.compare-read-pair')).toHaveLength(1)
      expect(
        execGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(2)
      expect(execGroup.textContent).not.toContain('(base)')
      expect(within(execGroup).getByText('read_traces')).toBeVisible()
      expect(within(execGroup).getByText('fetch_traces')).toBeVisible()
      expect(within(execGroup).queryByText('query_logs')).toBeNull()

      // Unified mode renders a paired EvalInlineDiff for Trial 2 without noisy header bar.
      await fireEvent.click(
        within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
      )
      expect(
        execGroup.querySelectorAll('.compare-step-tinted-card')
      ).toHaveLength(0)
      expect(execGroup.querySelector('.eval-diff__unified-head')).toBeNull()
      const execDiffs = execGroup.querySelectorAll('.eval-diff')
      expect(execDiffs).toHaveLength(1)
      expect(execDiffs[0]).toHaveClass('eval-diff--mono')
      expect(
        within(execGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()
      expect(
        within(routingGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()

      // Split mode renders side-by-side .eval-diff__s-pane horizontal scroll panes cleanly.
      await fireEvent.click(
        within(headerSwitcher).getByRole('radio', { name: 'Split diff' })
      )
      const splitRegions = within(execGroup).getAllByRole('region', {
        name: /Split diff$/,
      })
      expect(splitRegions).toHaveLength(1)
      expect(
        splitRegions[0]!.querySelectorAll('.eval-diff__s-pane')
      ).toHaveLength(2)
      expect(
        within(routingGroup).getByRole('region', { name: /Split diff$/ })
      ).toBeVisible()

      view.unmount()
    } finally {
      clientWidthSpy.mockRestore()
    }
  })

  it('aligns sparse unmatched k=3 repeat outputs and extras in Read mode by attempt ordinal and side', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'case-sparse-k3',
        sourceCaseID: 'case-sparse-k3',
        results: [
          makeResult({
            id: 'b-r1',
            caseID: 'case-sparse-k3',
            repeatIndex: 0,
            output: { kind: 'string', value: 'Base attempt 1' },
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'worker_meta',
                  value: { kind: 'string', value: 'base-w1' },
                },
              ],
            },
          }),
          makeResult({
            id: 'b-r2',
            caseID: 'case-sparse-k3',
            repeatIndex: 1,
            output: null,
            extras: null,
          }),
          makeResult({
            id: 'b-r3',
            caseID: 'case-sparse-k3',
            repeatIndex: 2,
            output: { kind: 'string', value: 'Base attempt 3' },
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'worker_meta',
                  value: { kind: 'string', value: 'base-w3' },
                },
              ],
            },
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'case-sparse-k3',
        sourceCaseID: 'case-sparse-k3',
        results: [
          makeResult({
            id: 't-r1',
            caseID: 'case-sparse-k3',
            repeatIndex: 0,
            output: { kind: 'string', value: 'Target attempt 1' },
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'worker_meta',
                  value: { kind: 'string', value: 'target-w1' },
                },
              ],
            },
          }),
          makeResult({
            id: 't-r2',
            caseID: 'case-sparse-k3',
            repeatIndex: 1,
            output: { kind: 'string', value: 'Target attempt 2' },
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'worker_meta',
                  value: { kind: 'string', value: 'target-w2' },
                },
              ],
            },
          }),
          makeResult({
            id: 't-r3',
            caseID: 'case-sparse-k3',
            repeatIndex: 2,
            output: { kind: 'string', value: 'Target attempt 3' },
            extras: {
              kind: 'map',
              value: [
                {
                  key: 'worker_meta',
                  value: { kind: 'string', value: 'target-w3' },
                },
              ],
            },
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
      selectedRepeatOrdinal: 2,
      runColors,
    })

    // Sparse Trial 2 keeps missing-Base Target output and extras cards aligned on Target lane (only-child full width).
    const outputGroup = screen.getByRole('group', { name: 'output comparison' })
    expect(outputGroup.querySelectorAll('.stacked-output-card')).toHaveLength(1)
    expect(outputGroup.querySelector('.stacked-output-card')).toHaveAttribute(
      'data-compare-side',
      'target'
    )
    expect(within(outputGroup).getByText('Target attempt 2')).toBeVisible()

    const workerMetaGroup = screen.getByRole('group', { name: 'worker_meta' })
    expect(workerMetaGroup.querySelectorAll('.dot-metric-row')).toHaveLength(1)
    expect(within(workerMetaGroup).getByText('target-w2')).toBeVisible()

    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model,
        row: model.rows[0]!,
        selectedRepeatOrdinal: 3,
        runColors,
      },
    })
    expect(
      screen
        .getByRole('group', { name: 'output comparison' })
        .querySelectorAll('.compare-read-pair .stacked-output-card')
    ).toHaveLength(2)
    expect(
      screen
        .getByRole('group', { name: 'worker_meta' })
        .querySelectorAll('.dot-metric-row')
    ).toHaveLength(2)

    view.unmount()
  })

  it('aligns k=3 multi-repeat steps in Compare Steps Read mode and diffs error_message, input, tool output, and extras in Unified and Split modes', async () => {
    const clientWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockImplementation(() => 680)
    try {
      const baseRun = makeRun('run-base', 'gpt-5', [
        makeCase({
          id: 'case-steps-k3',
          sourceCaseID: 'case-steps-k3',
          results: [
            makeResult({
              id: 'b-r1',
              caseID: 'case-steps-k3',
              repeatIndex: 0,
              steps: [
                makeStep({
                  id: 'b-s1',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: true,
                  errorMessage: 'timeout on base #1',
                  input: { kind: 'string', value: 'user-1 base' },
                  output: { kind: 'string', value: '{"ok":false,"retry":1}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'base note 1' },
                      },
                    ],
                  },
                }),
              ],
            }),
            makeResult({
              id: 'b-r2',
              caseID: 'case-steps-k3',
              repeatIndex: 1,
              steps: [
                makeStep({
                  id: 'b-s2',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: true,
                  errorMessage: 'timeout on base #2',
                  input: { kind: 'string', value: 'user-2 base' },
                  output: { kind: 'string', value: '{"ok":false,"retry":2}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'base note 2' },
                      },
                    ],
                  },
                }),
              ],
            }),
            makeResult({
              id: 'b-r3',
              caseID: 'case-steps-k3',
              repeatIndex: 2,
              steps: [
                makeStep({
                  id: 'b-s3',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: false,
                  errorMessage: null,
                  input: { kind: 'string', value: 'user-3 base' },
                  output: { kind: 'string', value: '{"ok":true,"retry":0}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'base note 3' },
                      },
                    ],
                  },
                }),
              ],
            }),
          ],
        }),
      ])
      const targetRun = makeRun('run-target', 'claude-sonnet', [
        makeCase({
          id: 'case-steps-k3',
          sourceCaseID: 'case-steps-k3',
          results: [
            makeResult({
              id: 't-r1',
              caseID: 'case-steps-k3',
              repeatIndex: 0,
              steps: [
                makeStep({
                  id: 't-s1',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: true,
                  errorMessage: 'rate limit on target #1',
                  input: { kind: 'string', value: 'user-1 target' },
                  output: { kind: 'string', value: '{"ok":false,"retry":3}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'target note 1' },
                      },
                    ],
                  },
                }),
              ],
            }),
            makeResult({
              id: 't-r2',
              caseID: 'case-steps-k3',
              repeatIndex: 1,
              steps: [
                makeStep({
                  id: 't-s2',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: false,
                  errorMessage: 'recovered #2',
                  input: { kind: 'string', value: 'user-2 target' },
                  output: { kind: 'string', value: '{"ok":true,"retry":1}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'target note 2' },
                      },
                    ],
                  },
                }),
              ],
            }),
            makeResult({
              id: 't-r3',
              caseID: 'case-steps-k3',
              repeatIndex: 2,
              steps: [
                makeStep({
                  id: 't-s3',
                  kind: 'tool',
                  name: 'fetch_user',
                  hasError: false,
                  errorMessage: null,
                  input: { kind: 'string', value: 'user-3 target' },
                  output: { kind: 'string', value: '{"ok":true,"retry":1}' },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'attempt_note',
                        value: { kind: 'string', value: 'target note 3' },
                      },
                    ],
                  },
                }),
              ],
            }),
          ],
        }),
      ])

      const model = buildEvalComparison(baseRun, [targetRun])
      const colors = new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#f0a65b'],
      ])
      const groups = buildCompareStepsGroups(model, model.rows[0]!, colors)
      const view = renderWithContexts(EvalStepsBubble, {
        groups,
        textDiffMode: 'read',
      })

      const stepsPanel =
        view.container.querySelector<HTMLElement>('.eval-steps-body')!
      expect(stepsPanel).toBeVisible()

      // All #1, #2, #3 pairs render together without an Attempt switcher; Read mode puts #1..#3 in CompareStepTintedCard headers.
      expect(
        within(stepsPanel).queryByRole('radiogroup', { name: 'Attempt' })
      ).toBeNull()

      const outputGroup = within(stepsPanel).getByRole('group', {
        name: 'output',
      })
      const readPairs =
        outputGroup.querySelectorAll<HTMLElement>('.compare-read-pair')
      expect(readPairs).toHaveLength(3)
      expect(outputGroup.querySelector('.compare-attempt-heading')).toBeNull()
      expect(
        within(
          readPairs[0]!.querySelector('[data-compare-side="base"]')!
        ).getByText('#1')
      ).toBeVisible()
      expect(
        within(
          readPairs[1]!.querySelector('[data-compare-side="target"]')!
        ).getByText('#2')
      ).toBeVisible()
      expect(
        within(
          readPairs[2]!.querySelector('[data-compare-side="base"]')!
        ).getByText('#3')
      ).toBeVisible()

      expect(within(stepsPanel).getByText('timeout on base #1')).toBeVisible()
      expect(
        within(stepsPanel).getByText('rate limit on target #1')
      ).toBeVisible()
      expect(within(stepsPanel).getByText('timeout on base #2')).toBeVisible()
      expect(within(stepsPanel).getByText('recovered #2')).toBeVisible()
      expect(within(stepsPanel).getByText('user-3 base')).toBeVisible()
      expect(within(stepsPanel).getByText('user-3 target')).toBeVisible()

      // Switch to Unified diff: renders all attempt diffs with subtle attempt headings and zero .eval-diff__unified-head.
      await view.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups,
          textDiffMode: 'unified',
        },
      })
      expect(stepsPanel.querySelector('.eval-diff__unified-head')).toBeNull()

      const errorGroup = within(stepsPanel).getByRole('group', {
        name: 'error_message',
      })
      expect(errorGroup.querySelectorAll('.compare-step-attempt')).toHaveLength(
        2
      )
      expect(errorGroup.textContent).toContain('timeout on base #1')
      expect(errorGroup.textContent).toContain('timeout on base #2')
      expect(errorGroup.textContent).toContain('recovered #2')

      const outputDiffAttempts = outputGroup.querySelectorAll<HTMLElement>(
        '.compare-step-attempt'
      )
      expect(outputDiffAttempts).toHaveLength(3)
      expect(
        outputGroup.querySelectorAll('.compare-attempt-heading')
      ).toHaveLength(3)
      // Tool step output preserves monospace formatting inside diffs.
      expect(
        outputGroup.querySelectorAll('.eval-diff.eval-diff--mono')
      ).toHaveLength(3)

      const extrasGroup = within(stepsPanel).getByRole('group', {
        name: 'extras',
      })
      expect(
        extrasGroup.querySelectorAll('.compare-step-attempt')
      ).toHaveLength(3)

      // Switch to Split diff: paired diffs put #1..#3 in .eval-diff__split-head without redundant outer headings.
      await view.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups,
          textDiffMode: 'split',
        },
      })
      const splitHeads = outputGroup.querySelectorAll<HTMLElement>(
        '.eval-diff__split-head'
      )
      expect(splitHeads).toHaveLength(3)
      expect(
        outputGroup.querySelectorAll('.compare-attempt-heading')
      ).toHaveLength(0)
      expect(splitHeads[0]?.textContent).toContain('#1')
      expect(splitHeads[1]?.textContent).toContain('#2')
      expect(splitHeads[2]?.textContent).toContain('#3')

      view.unmount()
    } finally {
      clientWidthSpy.mockRestore()
    }
  })

  it('keeps PaneHeader clean without Base picker and omits compared-run DetailNav sub-footer in Results tab', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-base',
        sourceCaseID: 'case-1',
        name: 'case-1',
        results: [
          makeResult({
            id: 'r-base',
            caseID: 'c-base',
            output: { kind: 'string', value: 'Base output' },
            steps: [makeStep({ id: 's-base' })],
          }),
        ],
      }),
    ])
    const targetA = makeRun('run-a', 'claude-a', [
      makeCase({
        id: 'c-a',
        sourceCaseID: 'case-1',
        name: 'case-1',
        results: [
          makeResult({
            id: 'r-a',
            caseID: 'c-a',
            output: { kind: 'string', value: 'Target A output' },
            steps: [makeStep({ id: 's-a' })],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetA])
    const row = model.rows[0]!

    renderWithContexts(EvalCompareDetails, {
      model,
      row,
      activeTargetRunID: 'run-a',
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-a', '#caace5'],
      ]),
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    const paneHeader = detailRegion.querySelector('.detail-bubble__heading')!
    expect(paneHeader).not.toBeNull()
    expect(paneHeader).toHaveTextContent('Results')
    expect(
      within(paneHeader as HTMLElement).queryByRole('button', {
        name: /^Base /,
      })
    ).toBeNull()

    const resultsBody = detailRegion.querySelector<HTMLElement>(
      '.detail-bubble__content'
    )!
    expect(resultsBody.querySelector('.compare-results__pager')).toBeNull()
    expect(
      within(resultsBody).queryByRole('group', {
        name: 'compared run navigation',
      })
    ).toBeNull()
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
  })

  it('pairs k > 1 repeat step tokens by attempt with conditional cached/reasoning columns and renders 3-row cost/duration attempt matrices', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-base',
        sourceCaseID: 'case-1',
        name: 'case-1',
        results: [
          makeResult({
            id: 'b-r1',
            repeatIndex: 0,
            steps: [
              makeStep({
                id: 'b-r1-s1',
                ordinal: 0,
                duration: 1_000_000_000n,
                inputTokens: 400n,
                outputTokens: 100n,
                cacheTokens: 0n,
                reasoningTokens: 0n,
                totalTokens: 500n,
                cost: 0.01,
                costCurrency: 'USD',
              }),
            ],
          }),
          makeResult({
            id: 'b-r2',
            repeatIndex: 1,
            steps: [
              makeStep({
                id: 'b-r2-s1',
                ordinal: 0,
                duration: 1_100_000_000n,
                inputTokens: 420n,
                outputTokens: 110n,
                cacheTokens: 0n,
                reasoningTokens: 0n,
                totalTokens: 530n,
                cost: 0.011,
                costCurrency: 'USD',
              }),
            ],
          }),
          makeResult({
            id: 'b-r3',
            repeatIndex: 2,
            steps: [
              makeStep({
                id: 'b-r3-s1',
                ordinal: 0,
                duration: 1_200_000_000n,
                inputTokens: 450n,
                outputTokens: 120n,
                cacheTokens: 50n,
                reasoningTokens: 20n,
                totalTokens: 570n,
                cost: 0.012,
                costCurrency: 'USD',
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        id: 'c-target',
        sourceCaseID: 'case-1',
        name: 'case-1',
        results: [
          makeResult({
            id: 't-r1',
            repeatIndex: 0,
            steps: [
              makeStep({
                id: 't-r1-s1',
                ordinal: 0,
                duration: 1_500_000_000n,
                inputTokens: 600n,
                outputTokens: 200n,
                cacheTokens: 0n,
                reasoningTokens: 30n,
                totalTokens: 800n,
                cost: 0.02,
                costCurrency: 'USD',
              }),
            ],
          }),
          makeResult({
            id: 't-r2',
            repeatIndex: 1,
            steps: [
              makeStep({
                id: 't-r2-s1',
                ordinal: 0,
                duration: 1_400_000_000n,
                inputTokens: 550n,
                outputTokens: 180n,
                cacheTokens: 100n,
                reasoningTokens: 0n,
                totalTokens: 730n,
                cost: 0.018,
                costCurrency: 'USD',
              }),
            ],
          }),
          makeResult({
            id: 't-r3',
            repeatIndex: 2,
            steps: [
              makeStep({
                id: 't-r3-s1',
                ordinal: 0,
                duration: 1_600_000_000n,
                inputTokens: 650n,
                outputTokens: 220n,
                cacheTokens: 120n,
                reasoningTokens: 40n,
                totalTokens: 870n,
                cost: 0.022,
                costCurrency: 'USD',
              }),
            ],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#caace5'],
    ])
    renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
    })

    const stepsSection =
      document.querySelector<HTMLElement>('.eval-steps-body')!

    const tokensGroup = within(stepsSection).getByRole('group', {
      name: 'tokens',
    })
    expect(tokensGroup).not.toHaveClass('item-state')
    expect(tokensGroup.querySelector('table')).toBeNull()
    const tokensBaseCard = tokensGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="base"]'
    )!
    const tokensTargetCard = tokensGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="target"]'
    )!
    expect(
      [
        ...tokensBaseCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 gpt-5-base (base): 500 (400 in / 100 out)',
      '#2 gpt-5-base (base): 530 (420 in / 110 out)',
      '#3 gpt-5-base (base): 570 (450 in / 120 out / 50 cached / 20 reasoning)',
    ])
    expect(
      [
        ...tokensTargetCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 claude-target: 800 (600 in / 200 out / 30 reasoning) +300',
      '#2 claude-target: 730 (550 in / 180 out / 100 cached) +200',
      '#3 claude-target: 870 (650 in / 220 out / 120 cached / 40 reasoning) +300',
    ])

    const costGroup = within(stepsSection).getByRole('group', { name: 'cost' })
    expect(costGroup).not.toHaveClass('item-state')
    expect(costGroup.querySelector('table')).toBeNull()
    const costBaseCard = costGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="base"]'
    )!
    const costTargetCard = costGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="target"]'
    )!
    expect(
      [
        ...costBaseCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 gpt-5-base (base): $0.0100',
      '#2 gpt-5-base (base): $0.0110',
      '#3 gpt-5-base (base): $0.0120',
    ])
    expect(
      [
        ...costTargetCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 claude-target: $0.0200 +$0.0100',
      '#2 claude-target: $0.0180 +$0.0070',
      '#3 claude-target: $0.0220 +$0.0100',
    ])

    const durationGroup = within(stepsSection).getByRole('group', {
      name: 'duration',
    })
    expect(durationGroup).not.toHaveClass('item-state')
    expect(durationGroup.querySelector('table')).toBeNull()
    const durationBaseCard = durationGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="base"]'
    )!
    const durationTargetCard = durationGroup.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="target"]'
    )!
    expect(
      [
        ...durationBaseCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 gpt-5-base (base): 1.000 s',
      '#2 gpt-5-base (base): 1.100 s',
      '#3 gpt-5-base (base): 1.200 s',
    ])
    expect(
      [
        ...durationTargetCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 claude-target: 1.500 s +500.0 ms',
      '#2 claude-target: 1.400 s +300.0 ms',
      '#3 claude-target: 1.600 s +400.0 ms',
    ])
  })

  it('keeps paired left/right .compare-read-pair lanes and renders every unpaired step card as :only-child inside .compare-read-pair to span full width', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        results: [
          makeResult({
            id: 'res-b1',
            repeatIndex: 0,
            steps: [
              makeStep({
                id: 'b1-s1',
                ordinal: 0,
                name: 'reason',
                input: null,
                output: { kind: 'string', value: 'Base #1 step 1 output' },
                totalTokens: 500n,
              }),
            ],
          }),
          makeResult({
            id: 'res-b2',
            repeatIndex: 1,
            steps: [
              makeStep({
                id: 'b2-s1',
                ordinal: 0,
                name: 'reason',
                input: null,
                output: null,
                totalTokens: 500n,
              }),
            ],
          }),
          makeResult({
            id: 'res-b3',
            repeatIndex: 2,
            steps: [
              makeStep({
                id: 'b3-s1',
                ordinal: 0,
                name: 'reason',
                input: null,
                output: { kind: 'string', value: 'Base #3 step 1 output' },
                totalTokens: 500n,
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        results: [
          makeResult({
            id: 'res-t1',
            repeatIndex: 0,
            steps: [
              makeStep({
                id: 't1-s1',
                ordinal: 0,
                name: 'reason',
                input: { kind: 'string', value: 'Target-only step 1 input' },
                output: null,
                totalTokens: 600n,
              }),
              makeStep({
                id: 't1-s2',
                ordinal: 1,
                kind: 'tool',
                name: 'grep_search',
                output: {
                  kind: 'string',
                  value: 'Only target ran step 2 output',
                },
                totalTokens: 200n,
              }),
            ],
          }),
          makeResult({
            id: 'res-t2',
            repeatIndex: 1,
            steps: [
              makeStep({
                id: 't2-s1',
                ordinal: 0,
                name: 'reason',
                input: null,
                output: { kind: 'string', value: 'Target #2 step 1 output' },
                totalTokens: 600n,
              }),
            ],
          }),
          makeResult({
            id: 'res-t3',
            repeatIndex: 2,
            steps: [
              makeStep({
                id: 't3-s1',
                ordinal: 0,
                name: 'reason',
                input: null,
                output: { kind: 'string', value: 'Target #3 step 1 output' },
                totalTokens: 600n,
              }),
            ],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#caace5'],
    ])
    renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
    })

    const stepsSection =
      document.querySelector<HTMLElement>('.eval-steps-body')!

    // Index 0 sole item in input renders as :only-child inside .compare-read-pair so CSS spans 1 / -1 full width.
    const step1InputGroup = within(stepsSection).getByRole('group', {
      name: 'input',
    })
    const step1InputRow =
      step1InputGroup.querySelector<HTMLElement>('.compare-read-pair')
    expect(step1InputRow).not.toBeNull()
    expect(step1InputRow!.children).toHaveLength(1)
    expect(step1InputRow!.children[0]).toHaveAttribute(
      'data-compare-side',
      'target'
    )
    expect(step1InputRow!.children[0]).toHaveTextContent(
      'Target-only step 1 input'
    )

    // Index 0 outputs: unpaired #1 (base only), unpaired #2 (target only), and paired #3 all sit inside .compare-read-pair rows.
    const step1OutputGroup = within(stepsSection).getByRole('group', {
      name: 'output',
    })
    const step1OutputRows = [
      ...step1OutputGroup.querySelectorAll<HTMLElement>('.compare-read-pair'),
    ]
    expect(step1OutputRows).toHaveLength(3)
    expect(step1OutputRows[0]!.children).toHaveLength(1)
    expect(step1OutputRows[0]!.children[0]).toHaveAttribute(
      'data-compare-side',
      'base'
    )
    expect(step1OutputRows[1]!.children).toHaveLength(1)
    expect(step1OutputRows[1]!.children[0]).toHaveAttribute(
      'data-compare-side',
      'target'
    )
    expect(step1OutputRows[2]!.children).toHaveLength(2)
    expect(step1OutputRows[2]!.children[0]).toHaveAttribute(
      'data-compare-side',
      'base'
    )
    expect(step1OutputRows[2]!.children[1]).toHaveAttribute(
      'data-compare-side',
      'target'
    )

    // Index 1: trailing step after Base ended wraps its single card in .compare-read-pair as :only-child.
    const plotHost = stepsSection.querySelector(
      '.eval-step-chart__plot-host'
    ) as HTMLElement
    await fireEvent.click(plotHost, { clientX: 269, clientY: 24 })

    await waitFor(() => {
      expect(
        within(stepsSection).getByRole('group', { name: 'step' })
      ).toHaveTextContent('2 / 2')
    })

    const outputGroup = within(stepsSection).getByRole('group', {
      name: 'output',
    })
    const trailingPairRow =
      outputGroup.querySelector<HTMLElement>('.compare-read-pair')
    expect(trailingPairRow).not.toBeNull()
    expect(trailingPairRow!.children).toHaveLength(1)
    expect(trailingPairRow!.children[0]).toHaveAttribute(
      'data-compare-side',
      'target'
    )
    expect(trailingPairRow!.children[0]).toHaveTextContent(
      'Only target ran step 2 output'
    )
  })

  it('collapses matching provider-prefixed model turns to 1-line model, preserves sub-models, and renders k>1 diverging steps as 3-row attempt-matrix tables', async () => {
    const baseRun = makeRun(
      'run-base',
      'v2-qwen3.8-flash-high-k3',
      [
        makeCase({
          id: 'c-base',
          sourceCaseID: 'case-1',
          name: 'case-1',
          results: [
            makeResult({
              id: 'b-r1',
              repeatIndex: 0,
              steps: [
                makeStep({
                  id: 'b-r1-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                  output: { kind: 'string', value: 'Base 1 step 1' },
                }),
                makeStep({
                  id: 'b-r1-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'read',
                }),
                makeStep({
                  id: 'b-r1-s3',
                  ordinal: 2,
                  kind: 'model',
                  name: 'reason',
                }),
              ],
            }),
            makeResult({
              id: 'b-r2',
              repeatIndex: 1,
              steps: [
                makeStep({
                  id: 'b-r2-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                  output: { kind: 'string', value: 'Base 2 step 1' },
                }),
                makeStep({
                  id: 'b-r2-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'bash',
                  hasError: true,
                  errorMessage: 'exit 1',
                }),
              ],
            }),
            makeResult({
              id: 'b-r3',
              repeatIndex: 2,
              steps: [
                makeStep({
                  id: 'b-r3-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                  output: { kind: 'string', value: 'Base 3 step 1' },
                }),
                makeStep({
                  id: 'b-r3-s2',
                  ordinal: 1,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                }),
                makeStep({
                  id: 'b-r3-s3',
                  ordinal: 2,
                  kind: 'model',
                  name: 'opencode-go/qwen3.8-flash',
                }),
              ],
            }),
          ],
        }),
      ],
      { model: 'opencode-go/qwen3.8-flash' }
    )
    const targetRun = makeRun(
      'run-target',
      'v2-claude-haiku-5-5-high-k3',
      [
        makeCase({
          id: 'c-target',
          sourceCaseID: 'case-1',
          name: 'case-1',
          results: [
            makeResult({
              id: 't-r1',
              repeatIndex: 0,
              steps: [
                makeStep({
                  id: 't-r1-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                  output: { kind: 'string', value: 'Target 1 step 1' },
                }),
                makeStep({
                  id: 't-r1-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'edit',
                }),
                makeStep({
                  id: 't-r1-s3',
                  ordinal: 2,
                  kind: 'model',
                  name: 'reason',
                }),
              ],
            }),
            makeResult({
              id: 't-r2',
              repeatIndex: 1,
              steps: [
                makeStep({
                  id: 't-r2-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                  output: { kind: 'string', value: 'Target 2 step 1' },
                }),
                makeStep({
                  id: 't-r2-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'grep',
                }),
              ],
            }),
            makeResult({
              id: 't-r3',
              repeatIndex: 2,
              steps: [
                makeStep({
                  id: 't-r3-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                  output: { kind: 'string', value: 'Target 3 step 1' },
                }),
                makeStep({
                  id: 't-r3-s2',
                  ordinal: 1,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                }),
                makeStep({
                  id: 't-r3-s3',
                  ordinal: 2,
                  kind: 'model',
                  name: 'opencode-go/claude-haiku-5-5',
                  status: 'cancelled',
                }),
              ],
            }),
          ],
        }),
      ],
      { model: 'opencode-go/claude-haiku-5-5' }
    )

    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#caace5'],
    ])
    const groups = buildCompareStepsGroups(model, model.rows[0]!, colors)
    const view = renderWithContexts(EvalStepsBubble, {
      groups,
    })

    const stepsSection =
      view.container.querySelector<HTMLElement>('.eval-steps-body')!

    // Default error jump lands on Step 2 (index 1, where b-r2-s2 failed) -> side-by-side tinted Base/Target run cards without outer .item-state.
    const stepCard = within(stepsSection).getByRole('group', { name: 'step' })
    expect(stepCard).not.toHaveClass('item-state')
    expect(stepCard).toHaveTextContent('2 / 3')
    expect(stepCard.querySelector('table')).toBeNull()
    const stepBaseCard = stepCard.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="base"]'
    )!
    const stepTargetCard = stepCard.querySelector<HTMLElement>(
      '.compare-read-pair .compare-step-metric-card[data-compare-side="target"]'
    )!
    expect(stepBaseCard).toHaveTextContent('v2-qwen3.8-flash-high-k3')
    expect(stepBaseCard).toHaveTextContent('· base')
    expect(
      [
        ...stepBaseCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 v2-qwen3.8-flash-high-k3 (base): read · tool',
      '#2 v2-qwen3.8-flash-high-k3 (base): bash · tool',
      '#3 v2-qwen3.8-flash-high-k3 (base): model',
    ])
    expect(
      [
        ...stepTargetCard.querySelectorAll<HTMLElement>(
          '.compare-step-metric-card__row'
        ),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual([
      '#1 v2-claude-haiku-5-5-high-k3: edit · tool',
      '#2 v2-claude-haiku-5-5-high-k3: grep · tool',
      '#3 v2-claude-haiku-5-5-high-k3: model',
    ])
    const failedActionSpan = within(stepBaseCard).getByText('bash')
    expect(failedActionSpan).toHaveClass('text-error')

    // Jump to Step 1 (index 0): all 6 model turns match run models -> collapses cleanly to 1 line `step · 1 / 3 -> model`.
    await view.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups,
        jumpRequest: {
          nonce: 1,
          runID: 'run-base',
          caseID: 'c-base',
          resultID: 'b-r1',
          startIndex: 0,
          endIndex: 1,
        },
      },
    })
    await waitFor(() => {
      const collapsedCard = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(collapsedCard).toHaveTextContent('1 / 3')
      expect(collapsedCard).toHaveTextContent('model')
      expect(
        collapsedCard.querySelector('.compare-step-metric-card')
      ).toBeNull()
      expect(collapsedCard.textContent).not.toContain('qwen3.8-flash')
      expect(collapsedCard.textContent).not.toContain('claude-haiku')
    })

    // Jump to Step 3 (index 2, only #1 and #3 remain): #1 has distinct sub-model `reason`, #3 has `model`, rendered in side-by-side run cards.
    await view.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups,
        jumpRequest: {
          nonce: 2,
          runID: 'run-base',
          caseID: 'c-base',
          resultID: 'b-r1',
          startIndex: 2,
          endIndex: 3,
        },
      },
    })
    await waitFor(() => {
      const step3Card = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(step3Card).toHaveTextContent('3 / 3')
      const s3Base = step3Card.querySelector<HTMLElement>(
        '.compare-read-pair .compare-step-metric-card[data-compare-side="base"]'
      )!
      const s3Target = step3Card.querySelector<HTMLElement>(
        '.compare-read-pair .compare-step-metric-card[data-compare-side="target"]'
      )!
      expect(
        [
          ...s3Base.querySelectorAll<HTMLElement>(
            '.compare-step-metric-card__row'
          ),
        ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
      ).toEqual([
        '#1 v2-qwen3.8-flash-high-k3 (base): reason · model',
        '#3 v2-qwen3.8-flash-high-k3 (base): model',
      ])
      expect(
        [
          ...s3Target.querySelectorAll<HTMLElement>(
            '.compare-step-metric-card__row'
          ),
        ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
      ).toEqual([
        '#1 v2-claude-haiku-5-5-high-k3: reason · model',
        '#3 v2-claude-haiku-5-5-high-k3: model',
      ])
    })
    const statusCard = within(stepsSection).getByRole('group', {
      name: 'status',
    })
    expect(statusCard).not.toHaveClass('item-state')

    view.unmount()
  })

  it('stacks reward comparison vertically even in 2-run Compare while keeping error_message paired, and omits redundant type labels on input/target', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'c-pair',
        sourceCaseID: 'c-pair',
        input: { kind: 'string', value: 'Shared prompt' },
        target: { kind: 'string', value: 'Expected value' },
        metadata: {
          kind: 'map',
          value: [{ key: 'env', value: { kind: 'string', value: 'staging' } }],
        },
        hasError: true,
        results: [
          makeResult({
            id: 'r-b',
            hasError: true,
            errorMessage: 'Base timeout',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-sonnet', [
      makeCase({
        id: 'c-pair',
        sourceCaseID: 'c-pair',
        input: { kind: 'string', value: 'Shared prompt' },
        target: { kind: 'string', value: 'Expected value' },
        metadata: {
          kind: 'map',
          value: [{ key: 'env', value: { kind: 'string', value: 'staging' } }],
        },
        hasError: false,
        results: [
          makeResult({
            id: 'r-t',
            hasError: false,
            errorMessage: null,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])
    const twoRunModel = buildEvalComparison(baseRun, [targetRun])
    const twoRunView = renderWithContexts(EvalCompareDetails, {
      model: twoRunModel,
      row: twoRunModel.rows[0],
      runColors: new Map([
        ['run-base', '#6e8efb'],
        ['run-target', '#f0a65b'],
      ]),
    })

    const gradeList2 = document.querySelector('.compare-grade-list')!
    expect(gradeList2).not.toHaveClass('compare-read-pair')
    const gradeItems2 = [...gradeList2.querySelectorAll('.compare-grade-item')]
    expect(gradeItems2).toHaveLength(2)
    expect(gradeItems2[0]).not.toHaveAttribute('data-compare-side')
    expect(gradeItems2[1]).not.toHaveAttribute('data-compare-side')

    const errorList2 = document.querySelector('.compare-error-list')!
    expect(errorList2).toHaveClass('compare-read-pair')
    const errorRows2 = [...errorList2.querySelectorAll('.compare-error-row')]
    expect(errorRows2).toHaveLength(1)
    expect(errorRows2[0]).toHaveAttribute('data-compare-side', 'base')

    for (const tableLabel of ['Test case input', 'Test case target']) {
      const table = screen.getByRole('table', { name: tableLabel })
      expect(table.querySelector('.detail-property__type')).toBeNull()
    }
    const metaTable = screen.getByRole('table', { name: 'Test case metadata' })
    const metaEnvRow = metaTable.querySelector('tr[data-field="env"]')
    expect(metaEnvRow).not.toBeNull()
    expect(metaEnvRow?.querySelector('.detail-property__type')).toBeNull()
    expect(
      metaEnvRow?.querySelector('.detail-property__origin')
    ).toHaveTextContent('metadata')

    twoRunView.unmount()

    const oneRunModel = buildEvalComparison(baseRun, [])
    const oneRunView = renderWithContexts(EvalCompareDetails, {
      model: oneRunModel,
      row: oneRunModel.rows[0],
      runColors: new Map([['run-base', '#6e8efb']]),
    })

    expect(document.querySelector('.compare-grade-list')).not.toHaveClass(
      'compare-read-pair'
    )
    expect(document.querySelector('.compare-error-list')).not.toHaveClass(
      'compare-read-pair'
    )
    oneRunView.unmount()
  })

  it('drops status and error dots in Compare detail while tinting failed grader scores and error_message text in error colour and keeping run colour dots', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        input: { kind: 'string', value: 'Base input only' },
        results: [
          makeResult({
            id: 'r-b',
            hasError: false,
            errorMessage: null,
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            steps: [
              makeStep({
                id: 's-b',
                ordinal: 0,
                hasError: false,
                errorMessage: null,
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        input: null,
        results: [
          makeResult({
            id: 'r-t',
            hasError: true,
            errorMessage: 'target case boom',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            steps: [
              makeStep({
                id: 's-t',
                ordinal: 0,
                hasError: true,
                errorMessage: 'target step boom',
              }),
            ],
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

    // Results graders: zero status dots; passing score uses --pass, failing target score uses --fail, warn scores use --warn; run GraphColorPicker swatches remain.
    const rewardGroup = screen.getByRole('group', { name: 'reward comparison' })
    expect(rewardGroup.querySelectorAll('.eval-dot')).toHaveLength(0)
    const scores = [
      ...rewardGroup.querySelectorAll<HTMLElement>('.compare-verdict__score'),
    ]
    expect(scores).toHaveLength(2)
    expect(scores[0]).toHaveClass('compare-verdict__score--pass')
    expect(scores[1]).toHaveClass('compare-verdict__score--fail')
    expect(
      rewardGroup.querySelectorAll('button[aria-label^="Colour for "]')
    ).toHaveLength(2)

    // Results error_message: zero .compare-error-row__dot, keeps run colour picker dot, text uses text-error.
    const errorGroup = screen.getByRole('group', { name: 'error_message' })
    expect(errorGroup.querySelector('.compare-error-row__dot')).toBeNull()
    expect(
      errorGroup.querySelector('button[aria-label^="Colour for "]')
    ).not.toBeNull()
    expect(
      errorGroup.querySelector('.compare-error-row__msg .text-error')
    ).toHaveTextContent('target case boom')

    // Results sole unpaired input stretches as :only-child inside .compare-read-pair.
    const inputGroup = screen.getByRole('group', { name: 'input comparison' })
    const inputPair =
      inputGroup.querySelector<HTMLElement>('.compare-read-pair')
    expect(inputPair).not.toBeNull()
    expect(inputPair!.children).toHaveLength(1)
    expect(inputPair!.children[0]).toHaveAttribute('data-compare-side', 'base')

    // EvalStepsBubble step error_message: CompareStepTintedCard keeps run dot and tints error text via compare-step-tinted-card__error (text-error).
    const stepsView = renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors),
    })
    const stepsSection =
      stepsView.container.querySelector<HTMLElement>('.eval-steps-body')!
    const stepErrGroup = within(stepsSection).getByRole('group', {
      name: 'error_message',
    })
    expect(
      stepErrGroup.querySelector('.compare-step-tinted-card__dot')
    ).not.toBeNull()
    const stepErrText = stepErrGroup.querySelector(
      '.compare-step-tinted-card__error'
    )
    expect(stepErrText).toHaveClass('text-error')
    expect(stepErrText).toHaveTextContent('target step boom')
    stepsView.unmount()

    // Partial k>1 reward receives --warn on compare-verdict__score.
    const warnBase = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        results: [
          makeResult({
            id: 'r-w1',
            repeatIndex: 0,
            status: 'passed',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r-w2',
            repeatIndex: 1,
            status: 'failed',
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
    ])
    const warnTarget = makeRun('run-target', 'claude-target', [
      makeCase({
        results: [
          makeResult({
            id: 'r-wt1',
            repeatIndex: 0,
            status: 'passed',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
          makeResult({
            id: 'r-wt2',
            repeatIndex: 1,
            status: 'passed',
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])
    const warnModel = buildEvalComparison(warnBase, [warnTarget])
    renderWithContexts(EvalCompareDetails, {
      model: warnModel,
      row: warnModel.rows[0],
      runColors: new Map([
        ['run-base', '#6e8efb'],
        ['run-target', '#f0a65b'],
      ]),
    })
    const warnScores = [
      ...document.querySelectorAll<HTMLElement>(
        '[aria-label="reward comparison"] .compare-verdict__score'
      ),
    ]
    expect(
      warnScores.some(el =>
        el.classList.contains('compare-verdict__score--warn')
      )
    ).toBe(true)
    expect(
      warnScores.some(el =>
        el.classList.contains('compare-verdict__score--pass')
      )
    ).toBe(true)
  })

  it('folds shared leading prompt context across compared cases while keeping Copy input bound to fullInput', async () => {
    const sharedPreamble =
      '<context>\nRepository telemetry rules and database invariants shared across all benchmark tasks.\nFollow every safety check before proposing a migration.\n</context>\n\n'
    const fullCase1Input = `${sharedPreamble}Diagnose slow Postgres query in ledger-service.`
    const fullCase2Input = `${sharedPreamble}Diagnose memory spike in ingest-worker.`

    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-1',
        sourceCaseID: 'c-1',
        name: 'ledger-query',
        input: { kind: 'string', value: fullCase1Input },
      }),
      makeCase({
        id: 'c-2',
        sourceCaseID: 'c-2',
        name: 'ingest-memory',
        input: { kind: 'string', value: fullCase2Input },
        inputPreview: fullCase2Input.slice(0, 260),
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        id: 't-1',
        sourceCaseID: 'c-1',
        name: 'ledger-query',
        input: { kind: 'string', value: fullCase1Input },
      }),
      makeCase({
        id: 't-2',
        sourceCaseID: 'c-2',
        name: 'ingest-memory',
        input: { kind: 'string', value: fullCase2Input },
        inputPreview: fullCase2Input.slice(0, 260),
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
    })

    const inputGroup = screen.getByRole('group', { name: 'input' })
    const toggle = within(inputGroup).getByRole('button', {
      name: 'Shared prompt context',
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(
      within(inputGroup).getByText(
        'Diagnose slow Postgres query in ledger-service.'
      )
    ).toBeVisible()
    expect(
      within(inputGroup).queryByText(/Repository telemetry rules/)
    ).toBeNull()

    await fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(inputGroup).getByText(/Repository telemetry rules/)
    ).toBeVisible()

    await fireEvent.click(
      within(inputGroup).getByRole('button', { name: 'Copy input' })
    )
    expect(copyText).toHaveBeenCalledWith(fullCase1Input)
  })

  it('scopes Results (graders, errors, outputs) and Steps to selectedRepeatOrdinal and preserves focusedStep across repeat scope switches', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-rep',
        results: [
          makeResult({
            id: 'b-r1',
            repeatIndex: 0,
            errorMessage: 'base attempt 1 failed',
            hasError: true,
            output: { kind: 'string', value: 'Base output #1' },
            grades: [
              makeGrade({
                name: 'reward',
                passed: false,
                score: 0,
                explanation: 'Base #1 wrong',
              }),
            ],
            steps: [
              makeStep({
                id: 'b1-s1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
              }),
            ],
          }),
          makeResult({
            id: 'b-r2',
            repeatIndex: 1,
            errorMessage: 'base attempt 2 failed',
            hasError: true,
            output: { kind: 'string', value: 'Base output #2' },
            grades: [
              makeGrade({
                name: 'reward',
                passed: false,
                score: 0.25,
                explanation: 'Base #2 partial',
              }),
            ],
            steps: [
              makeStep({
                id: 'b2-s1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
              }),
              makeStep({
                id: 'b2-s2',
                ordinal: 1,
                kind: 'tool',
                name: 'read_logs',
              }),
            ],
          }),
        ],
      }),
    ])

    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        id: 'c-rep',
        results: [
          makeResult({
            id: 't-r1',
            repeatIndex: 0,
            errorMessage: 'target attempt 1 timed out',
            hasError: true,
            output: { kind: 'string', value: 'Target output #1' },
            grades: [
              makeGrade({
                name: 'reward',
                passed: false,
                score: 0,
                explanation: 'Target #1 wrong',
              }),
            ],
            steps: [
              makeStep({
                id: 't1-s1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
              }),
            ],
          }),
          makeResult({
            id: 't-r2',
            repeatIndex: 1,
            errorMessage: null,
            hasError: false,
            output: { kind: 'string', value: 'Target output #2' },
            grades: [
              makeGrade({
                name: 'reward',
                passed: true,
                score: 1,
                explanation: 'Target #2 fixed pool leak',
              }),
            ],
            steps: [
              makeStep({
                id: 't2-s1',
                ordinal: 0,
                kind: 'model',
                name: 'reason',
              }),
              makeStep({
                id: 't2-s2',
                ordinal: 1,
                kind: 'tool',
                name: 'query_metrics',
                output: { kind: 'string', value: 'metrics payload #2' },
              }),
            ],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const colors = new Map([
      ['run-base', '#68a5d5'],
      ['run-target', '#caace5'],
    ])
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      selectedRepeatOrdinal: 2,
      runColors: colors,
    })

    // Top Results bubble shows all-run aggregate scores without Trial/vs pickers, while bottom Comparison bubble hosts Trial 2 + static vs target.
    const resultsBubble = document.querySelector<HTMLElement>(
      '[data-detail-section="results"]'
    )!
    const comparisonBubble = document.querySelector<HTMLElement>(
      '[data-detail-section="comparison"]'
    )!
    expect(resultsBubble).not.toBeNull()
    expect(comparisonBubble).not.toBeNull()
    expect(document.querySelector('.compare-trial-bar')).toBeNull()
    expect(
      resultsBubble.querySelector('.detail-bubble__heading')
    ).toHaveTextContent('Results')
    expect(
      resultsBubble.querySelector('.detail-bubble__title-action')
    ).toBeNull()
    expect(
      resultsBubble.querySelector('.detail-bubble__heading')?.textContent
    ).not.toContain('· Trial 2')
    const aggRewardGroup = within(resultsBubble).getByRole('group', {
      name: 'reward comparison',
    })
    expect(within(aggRewardGroup).getByText('0.13 (0/2 pass)')).toBeVisible()
    expect(within(aggRewardGroup).getByText('0.50 (1/2 pass)')).toBeVisible()
    expect(
      screen.queryByRole('group', { name: /reward trial \d+ comparison/ })
    ).toBeNull()

    const trialNav = within(comparisonBubble).getByRole('group', {
      name: 'Trial navigation',
    })
    expect(within(trialNav).getByLabelText('Trial 2 of 2')).toHaveTextContent(
      '[2/2 trials]'
    )
    expect(
      comparisonBubble.querySelector(
        '.detail-bubble__title-action .eval-detail-run-picker__static'
      )
    ).toHaveTextContent('vs claude-target')

    const errorGroup = within(comparisonBubble).getByRole('group', {
      name: 'error_message',
    })
    expect(within(errorGroup).getByText('base attempt 2 failed')).toBeVisible()
    expect(within(errorGroup).queryByText(/attempt 1/)).toBeNull()

    const outputGroup = within(comparisonBubble).getByRole('group', {
      name: 'output comparison',
    })
    expect(within(outputGroup).getByText('Base output #2')).toBeVisible()
    expect(within(outputGroup).getByText('Target output #2')).toBeVisible()
    expect(
      within(outputGroup)
        .getByText('0.25 (Fail)')
        .closest('.compare-verdict__score')
    ).toHaveClass('compare-verdict__score--fail')
    expect(within(outputGroup).getByText('1.00 (Pass)')).toBeVisible()
    expect(within(outputGroup).getByText('+0.75')).toBeVisible()
    expect(within(outputGroup).queryByText('Base output #1')).toBeNull()
    expect(within(outputGroup).queryByText('Target output #1')).toBeNull()

    const explanationGroup = within(comparisonBubble).getByRole('group', {
      name: 'reward · explanation',
    })
    expect(within(explanationGroup).getByText('Base #2 partial')).toBeVisible()
    expect(
      within(explanationGroup).getByText('Target #2 fixed pool leak')
    ).toBeVisible()
    expect(within(explanationGroup).queryByText('Base #1 wrong')).toBeNull()

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    view.unmount()

    const scopedStepsView = renderWithContexts(EvalStepsBubble, {
      groups: buildCompareStepsGroups(model, model.rows[0]!, colors, 2),
      focusedStep: {
        nonce: 1,
        runID: 'run-target',
        caseID: 'c-rep',
        compareCaseID: 'c-rep',
        resultID: 't-r2',
        stepID: 't2-s2',
      },
    })
    const stepsSection =
      scopedStepsView.container.querySelector<HTMLElement>('.eval-steps-body')!
    await waitFor(() => {
      const stepGroup = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(stepGroup).toHaveTextContent('2 / 2')
      expect(stepGroup).toHaveTextContent('query_metrics')
      expect(within(stepsSection).getByText('metrics payload #2')).toBeVisible()
    })

    scopedStepsView.unmount()
  })

  it('invokes onSelectComparedRun on neutral card clicks across grade, error, output, and tinted cards while ignoring buttons and active text selection', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-click',
        input: { kind: 'string', value: 'Base input prompt' },
        target: { kind: 'string', value: 'Base expected target' },
        results: [
          makeResult({
            id: 'b-c1',
            hasError: true,
            errorMessage: 'base failure msg',
            output: { kind: 'string', value: 'Base output text' },
            grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-target', 'claude-target', [
      makeCase({
        id: 'c-click',
        input: { kind: 'string', value: 'Target input prompt' },
        target: { kind: 'string', value: 'Target expected target' },
        results: [
          makeResult({
            id: 't-c1',
            hasError: true,
            errorMessage: 'target failure msg',
            output: { kind: 'string', value: 'Target output text' },
            grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
          }),
        ],
      }),
    ])

    const model = buildEvalComparison(baseRun, [targetRun])
    const onSelectComparedRun = vi.fn()
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ]),
      onSelectComparedRun,
    })

    const targetGrade = document.querySelector<HTMLElement>(
      '.compare-grade-item[data-is-base="false"]'
    )!
    expect(targetGrade).toHaveAttribute('data-clickable', 'true')
    await fireEvent.click(targetGrade)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-click',
      runID: 'run-target',
      repeatOrdinal: null,
    })

    const baseError = document.querySelector<HTMLElement>(
      '.compare-error-row[data-is-base="true"]'
    )!
    await fireEvent.click(baseError)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-click',
      runID: 'run-base',
      repeatOrdinal: null,
    })

    const targetOutput = document.querySelector<HTMLElement>(
      '.stacked-output-card[data-is-base="false"]'
    )!
    await fireEvent.click(targetOutput)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-click',
      runID: 'run-target',
      repeatOrdinal: null,
    })

    const inputCards = screen
      .getByRole('group', { name: 'input comparison' })
      .querySelectorAll<HTMLElement>('.compare-step-tinted-card')
    expect(inputCards).toHaveLength(2)
    await fireEvent.click(inputCards[0]!)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-click',
      runID: 'run-base',
      repeatOrdinal: null,
    })

    // Nested interactive triggers (Copy, Colour picker) and active non-collapsed selection must not fire onSelectComparedRun.
    onSelectComparedRun.mockClear()
    await fireEvent.click(
      within(targetOutput).getByRole('button', {
        name: 'Copy claude-target output',
      })
    )
    await fireEvent.click(
      within(targetGrade).getByRole('button', {
        name: 'Colour for GPT',
      })
    )
    expect(onSelectComparedRun).not.toHaveBeenCalled()

    const selectionSpy = vi
      .spyOn(window, 'getSelection')
      .mockReturnValue({ isCollapsed: false } as Selection)
    try {
      await fireEvent.click(targetOutput)
      expect(onSelectComparedRun).not.toHaveBeenCalled()
    } finally {
      selectionSpy.mockRestore()
    }

    // Scoped Trial 2 forwards repeatOrdinal = 2 when clicking a card.
    const k2Base = makeRun('run-base', 'gpt-5-base', [
      makeCase({
        id: 'c-k2',
        results: [
          makeResult({ id: 'b-1', repeatIndex: 0 }),
          makeResult({ id: 'b-2', repeatIndex: 1 }),
        ],
      }),
    ])
    const k2Target = makeRun('run-target', 'claude-target', [
      makeCase({
        id: 'c-k2',
        results: [
          makeResult({ id: 't-1', repeatIndex: 0 }),
          makeResult({ id: 't-2', repeatIndex: 1 }),
        ],
      }),
    ])
    const k2Model = buildEvalComparison(k2Base, [k2Target])
    await view.rerender({
      component: EvalCompareDetails,
      componentProps: {
        model: k2Model,
        row: k2Model.rows[0]!,
        selectedRepeatOrdinal: 2,
        runColors: new Map([
          ['run-base', '#68a5d5'],
          ['run-target', '#caace5'],
        ]),
        onSelectComparedRun,
      },
    })
    const k2AggGroup = screen.getByRole('group', { name: 'reward comparison' })
    const k2AggBaseGrade = k2AggGroup.querySelector<HTMLElement>(
      '.compare-grade-item[data-is-base="true"]'
    )!
    await fireEvent.click(k2AggBaseGrade)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-k2',
      runID: 'run-base',
      repeatOrdinal: null,
    })

    const k2TrialGroup = screen.getByRole('group', {
      name: 'reward · explanation',
    })
    const k2TrialBaseGrade = k2TrialGroup.querySelector<HTMLElement>(
      '.compare-grade-item[data-is-base="true"]'
    )!
    await fireEvent.click(k2TrialBaseGrade)
    expect(onSelectComparedRun).toHaveBeenLastCalledWith({
      caseID: 'c-k2',
      runID: 'run-base',
      repeatOrdinal: 2,
    })

    view.unmount()

    // Fallback no-model runs target Colour for <displayName> while modeled runs target Colour for <family>.
    const noModelRun = makeRun(
      'run-nomodel',
      'custom-unnamed-run',
      [...baseRun.cases],
      { model: null }
    )
    const fallbackModel = buildEvalComparison(baseRun, [noModelRun])
    const fallbackView = renderWithContexts(EvalCompareDetails, {
      model: fallbackModel,
      row: fallbackModel.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-nomodel', '#caace5'],
      ]),
      fallbackIdentityNames: new Map([['run-nomodel', 'custom-unnamed-run']]),
    })
    const fallbackRewardGroup = screen.getByRole('group', {
      name: 'reward comparison',
    })
    expect(
      within(fallbackRewardGroup).getByRole('button', {
        name: 'Colour for GPT',
      })
    ).toBeInTheDocument()
    expect(
      within(fallbackRewardGroup).getByRole('button', {
        name: 'Colour for custom-unnamed-run',
      })
    ).toBeInTheDocument()
    fallbackView.unmount()
  })

  it('renders static target label for 2-run Compare and target-only picker for 3-run Compare', async () => {
    const baseRun = makeRun('run-base', 'gpt-5-base', [makeCase()])
    const targetOne = makeRun('run-t1', 'claude-sonnet', [makeCase()], {
      model: 'claude-sonnet-4',
    })
    const targetTwo = makeRun('run-t2', 'o3-mini', [makeCase()], {
      model: 'o3-mini',
    })

    const twoModel = buildEvalComparison(baseRun, [targetOne])
    const onSelectTargetRun = vi.fn()
    const twoView = renderWithContexts(EvalCompareDetails, {
      model: twoModel,
      row: twoModel.rows[0]!,
      compareRuns: [
        { id: 'run-base', label: 'gpt-5-base', color: '#68a5d5', isBase: true },
        {
          id: 'run-t1',
          label: 'claude-sonnet',
          color: '#caace5',
          isBase: false,
        },
      ],
      activeTargetRunID: 'run-t1',
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
      ]),
      onSelectTargetRun,
    })

    expect(
      screen.queryByRole('button', { name: 'Compared model claude-sonnet' })
    ).toBeNull()
    const staticLabel = twoView.container.querySelector(
      '.detail-bubble__title-action .eval-detail-run-picker__static'
    )
    expect(staticLabel).not.toBeNull()
    expect(staticLabel).toHaveTextContent('vs claude-sonnet')
    twoView.unmount()

    const threeModel = buildEvalComparison(baseRun, [targetOne, targetTwo])
    const threeView = renderWithContexts(EvalCompareDetails, {
      model: threeModel,
      row: threeModel.rows[0]!,
      compareRuns: [
        { id: 'run-base', label: 'gpt-5-base', color: '#68a5d5', isBase: true },
        {
          id: 'run-t1',
          label: 'claude-sonnet',
          color: '#caace5',
          isBase: false,
        },
        { id: 'run-t2', label: 'o3-mini', color: '#8ac979', isBase: false },
      ],
      activeTargetRunID: 'run-t1',
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
        ['run-t2', '#8ac979'],
      ]),
      onSelectTargetRun,
    })

    const threeTrigger = screen.getByRole('button', {
      name: 'Compared model claude-sonnet',
    })
    expect(threeTrigger).toBeEnabled()
    expect(threeTrigger.closest('summary')).toBeNull()
    await fireEvent.click(threeTrigger)
    const threeMenu = screen.getByRole('group', {
      name: 'Comparison model options',
    })
    expect(
      within(threeMenu)
        .getAllByRole('button')
        .map(el => el.textContent?.replace(/\s+/g, ' ').trim())
    ).toEqual(['vs claude-sonnet', 'vs o3-mini'])
    expect(
      within(threeMenu).queryByRole('button', { name: /gpt-5-base/ })
    ).toBeNull()
    expect(threeMenu.querySelector('.separator')).toBeNull()
    await fireEvent.click(
      within(threeMenu).getByRole('button', { name: 'vs o3-mini' })
    )
    expect(onSelectTargetRun).toHaveBeenCalledWith('run-t2')
    threeView.unmount()
  })

  it('supports 4-run k=3 comparison with two-card DetailStack, header pickers, inline trial scores in Read/Unified/Split, preserved trial across targets, and case-switch reset', async () => {
    const clientWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(860)
    try {
      const make4Run = (
        id: string,
        name: string,
        outputs: [string, string, string],
        scores: [number, number, number],
        errors: [string | null, string | null, string | null] = [
          null,
          null,
          null,
        ]
      ) =>
        makeRun(id, name, [
          makeCase({
            id: `c-${id}-a`,
            sourceCaseID: 'case-4run-a',
            name: 'case-4run-a',
            metadata: {
              kind: 'map',
              value: [
                { key: 'suite', value: { kind: 'string', value: 'orca' } },
              ],
            },
            results: [0, 1, 2].map(idx =>
              makeResult({
                id: `${id}-r${idx + 1}`,
                caseID: `c-${id}-a`,
                repeatIndex: idx,
                output: { kind: 'string', value: outputs[idx]! },
                hasError: errors[idx] !== null,
                errorMessage: errors[idx],
                traceId:
                  id === 'run-t1' && idx === 0
                    ? 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
                    : null,
                spanId:
                  id === 'run-t1' && idx === 0 ? '2222222222222222' : null,
                extras: {
                  kind: 'map',
                  value: [
                    {
                      key: 'worker',
                      value: {
                        kind: 'string',
                        value: `${name}-w${idx + 1}`,
                      },
                    },
                  ],
                },
                grades: [
                  makeGrade({
                    id: `${id}-g${idx + 1}`,
                    name: 'reward',
                    passed: scores[idx]! >= 0.5,
                    score: scores[idx]!,
                    explanation: `${name} trial ${idx + 1} reason`,
                  }),
                ],
              })
            ),
          }),
          makeCase({
            id: `c-${id}-b`,
            sourceCaseID: 'case-4run-b',
            name: 'case-4run-b',
            results: [0, 1, 2].map(idx =>
              makeResult({
                id: `${id}-b-r${idx + 1}`,
                caseID: `c-${id}-b`,
                repeatIndex: idx,
                output: { kind: 'string', value: `${name} case B #${idx + 1}` },
                grades: [
                  makeGrade({
                    id: `${id}-b-g${idx + 1}`,
                    name: 'reward',
                    passed: true,
                    score: 1,
                    explanation: null,
                  }),
                ],
              })
            ),
          }),
        ])

      const baseRun = make4Run(
        'run-base',
        'gpt-5',
        ['Base line one alpha', 'Base line two keep', 'Base line three'],
        [1, 0, 1],
        [null, 'base trial 2 error', null]
      )
      const target1 = make4Run(
        'run-t1',
        'claude-sonnet',
        ['Base line one beta', 'Base line two fix', 'Target1 line three'],
        [0, 1, 1],
        ['t1 trial 1 error', null, null]
      )
      const target2 = make4Run(
        'run-t2',
        'o3-mini',
        ['Target2 line one', 'Target2 line two', 'Target2 line three'],
        [1, 1, 0]
      )
      const target3 = make4Run(
        'run-t3',
        'gemini-pro',
        ['Target3 line one', 'Target3 line two', 'Target3 line three'],
        [0, 0, 0]
      )

      const fullModel = buildEvalComparison(baseRun, [
        target1,
        target2,
        target3,
      ])
      const runColors = new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
        ['run-t2', '#8ac979'],
        ['run-t3', '#f0a65b'],
      ])
      const onSelectTargetRun = vi.fn()
      const view = renderWithContexts(EvalCompareDetails, {
        model: fullModel,
        row: fullModel.rows[0]!,
        activeTargetRunID: 'run-t1',
        runColors,
        annotations: {
          suggestions: [],
          getState: () => ({
            tags: ['triaged'],
            note: 'Investigating retry flake',
            tagPending: false,
            notePending: false,
            tagError: null,
            noteError: null,
          }),
        },
        onSelectTargetRun,
      })

      const detailRegion = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(detailRegion.querySelectorAll('.detail-bubble')).toHaveLength(2)
      expect(document.querySelector('.compare-trial-bar')).toBeNull()
      expect(
        screen.queryByRole('group', { name: /reward trial \d+ comparison/ })
      ).toBeNull()

      // Top Results bubble: all 4 runs, annotations across 4 runs, case metadata only, no vs/Trial/DiffModeSwitcher in header.
      const resultsBubble = detailRegion.querySelector<HTMLElement>(
        '[data-detail-section="results"]'
      )!
      const comparisonBubble = detailRegion.querySelector<HTMLElement>(
        '[data-detail-section="comparison"]'
      )!
      expect(resultsBubble).not.toBeNull()
      expect(comparisonBubble).not.toBeNull()
      expect(
        resultsBubble.querySelector('.detail-bubble__title-action')
      ).toBeNull()
      expect(
        within(resultsBubble).queryByRole('radiogroup', {
          name: 'Comparison diff view',
        })
      ).toBeNull()
      expect(
        within(resultsBubble).queryByRole('group', {
          name: 'output comparison',
        })
      ).toBeNull()
      expect(
        within(resultsBubble).queryByRole('group', { name: 'worker' })
      ).toBeNull()
      expect(within(resultsBubble).getByText('orca')).toBeVisible()

      const aggReward = within(resultsBubble).getByRole('group', {
        name: 'reward comparison',
      })
      expect(aggReward.querySelectorAll('.compare-grade-item')).toHaveLength(4)
      expect(within(aggReward).getByText('gpt-5')).toBeVisible()
      expect(within(aggReward).getByText('claude-sonnet')).toBeVisible()
      expect(within(aggReward).getByText('o3-mini')).toBeVisible()
      expect(within(aggReward).getByText('gemini-pro')).toBeVisible()
      expect(
        within(resultsBubble).getByText('local · across 4 runs')
      ).toBeVisible()
      const resultsMetaTable = within(resultsBubble).getByRole('table', {
        name: 'Test case metadata',
      })
      const resultsAnnTable = within(resultsBubble).getByRole('table', {
        name: 'Local annotations',
      })
      expect(
        Boolean(
          resultsMetaTable.compareDocumentPosition(resultsAnnTable) &
          Node.DOCUMENT_POSITION_FOLLOWING
        )
      ).toBe(true)

      // Bottom Comparison bubble: Trial 1 + vs picker flush-left in header, zero duplicate reward list, inline trial scores & trace link.
      expect(
        within(comparisonBubble).queryByRole('group', {
          name: 'reward comparison',
        })
      ).toBeNull()
      expect(
        within(comparisonBubble).queryByRole('table', {
          name: 'Test case metadata',
        })
      ).toBeNull()
      const pairTitleAction = comparisonBubble.querySelector<HTMLElement>(
        '.detail-bubble__title-action'
      )!
      expect(pairTitleAction.style.left).toBe('var(--header-padding-inline)')
      const pairControls = pairTitleAction.querySelector<HTMLElement>(
        '.compare-pair-header-controls'
      )!
      const vsPicker = within(pairTitleAction).getByRole('button', {
        name: 'Compared model claude-sonnet',
      })
      const trialStepper = within(pairTitleAction).getByRole('group', {
        name: 'Trial navigation',
      })
      expect(vsPicker).toBeVisible()
      expect(pairControls.firstElementChild).toBe(vsPicker)
      expect(pairControls.lastElementChild).toBe(trialStepper)
      expect(trialStepper.querySelector('.error-nav__dot')).toBeNull()
      expect(
        within(trialStepper).getByLabelText('Trial 1 of 3')
      ).toHaveTextContent('[1/3 trials]')
      expect(
        within(trialStepper).getByRole('button', { name: 'Previous trial' })
      ).toBeDisabled()

      expect(
        within(
          within(comparisonBubble).getByRole('group', { name: 'error_message' })
        ).getByText('t1 trial 1 error')
      ).toBeVisible()
      const outputGroup = within(comparisonBubble).getByRole('group', {
        name: 'output comparison',
      })
      expect(within(outputGroup).getByText('1.00 (Pass)')).toBeVisible()
      expect(within(outputGroup).getByText('0.00 (Fail)')).toBeVisible()
      expect(within(outputGroup).getByText('-1.00')).toBeVisible()
      expect(
        await within(outputGroup).findByRole('link', {
          name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
        })
      ).toBeInTheDocument()

      const trial1Explanations = within(comparisonBubble).getByRole('group', {
        name: 'reward · explanation',
      })
      expect(
        trial1Explanations.querySelectorAll('.compare-grade-item')
      ).toHaveLength(2)
      expect(
        within(trial1Explanations).getByText('claude-sonnet trial 1 reason')
      ).toBeVisible()
      expect(within(comparisonBubble).getByText('gpt-5-w1')).toBeVisible()
      expect(
        within(comparisonBubble).getByText('claude-sonnet-w1')
      ).toBeVisible()

      // Unified & Split diff headers display primary trial scores and delta beside model names.
      const switcher = within(comparisonBubble).getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
      await fireEvent.click(
        within(switcher).getByRole('radio', { name: 'Unified diff' })
      )
      const unifiedHead = outputGroup.querySelector<HTMLElement>(
        '.eval-diff__unified-head'
      )!
      expect(unifiedHead).not.toBeNull()
      expect(within(unifiedHead).getByText('1.00 (Pass)')).toBeVisible()
      expect(within(unifiedHead).getByText('0.00 (Fail)')).toBeVisible()
      expect(within(unifiedHead).getByText('-1.00')).toBeVisible()
      expect(
        within(outputGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()
      expect(
        Array.from(outputGroup.querySelectorAll('ins')).map(
          el => el.textContent
        )
      ).toEqual(['beta'])

      await fireEvent.click(
        within(switcher).getByRole('radio', { name: 'Split diff' })
      )
      const splitHead = outputGroup.querySelector<HTMLElement>(
        '.eval-diff__split-head'
      )!
      expect(splitHead).not.toBeNull()
      expect(within(splitHead).getByText('1.00 (Pass)')).toBeVisible()
      expect(within(splitHead).getByText('0.00 (Fail)')).toBeVisible()
      expect(within(splitHead).getByText('-1.00')).toBeVisible()

      // Switch Trial 1 -> Trial 2 via shared stepper and confirm Unified diff stays active.
      await fireEvent.click(
        within(switcher).getByRole('radio', { name: 'Unified diff' })
      )
      await fireEvent.click(
        within(trialStepper).getByRole('button', { name: 'Next trial' })
      )
      expect(
        within(trialStepper).getByLabelText('Trial 2 of 3')
      ).toHaveTextContent('[2/3 trials]')
      expect(
        within(switcher).getByRole('radio', { name: 'Unified diff' })
      ).toHaveAttribute('aria-checked', 'true')
      expect(
        within(
          within(comparisonBubble).getByRole('group', { name: 'error_message' })
        ).getByText('base trial 2 error')
      ).toBeVisible()
      expect(
        Array.from(outputGroup.querySelectorAll('ins')).map(
          el => el.textContent
        )
      ).toEqual(['fix'])

      // Swap Compared model to o3-mini and verify Trial 2 stays selected.
      await fireEvent.click(
        screen.getByRole('button', { name: 'Compared model claude-sonnet' })
      )
      await fireEvent.click(
        within(
          screen.getByRole('group', { name: 'Comparison model options' })
        ).getByRole('button', { name: 'vs o3-mini' })
      )
      expect(onSelectTargetRun).toHaveBeenCalledWith('run-t2')

      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model: fullModel,
          row: fullModel.rows[0]!,
          activeTargetRunID: 'run-t2',
          runColors,
          onSelectTargetRun,
        },
      })
      expect(
        within(trialStepper).getByLabelText('Trial 2 of 3')
      ).toHaveTextContent('[2/3 trials]')
      const trial2O3Explanations = within(comparisonBubble).getByRole('group', {
        name: 'reward · explanation',
      })
      expect(
        within(trial2O3Explanations).getByText('o3-mini trial 2 reason')
      ).toBeVisible()
      expect(
        within(
          within(comparisonBubble).getByRole('group', {
            name: 'output comparison',
          })
        ).getByText('Target2 line two')
      ).toBeVisible()

      // Resizing Comparison header all the way up collapses Results body to 0 flush against Results header.
      for (const bubble of [resultsBubble, comparisonBubble]) {
        bubble.style.minHeight = '40px'
        bubble.getBoundingClientRect = () => ({ height: 240 }) as DOMRect
        bubble.querySelector('summary')!.getBoundingClientRect = () =>
          ({ height: 40 }) as DOMRect
      }
      await fireEvent.keyDown(comparisonBubble.querySelector('summary')!, {
        key: 'Home',
      })
      expect(resultsBubble.style.flex).toBe('0 1 var(--detail-header-h)')
      expect(comparisonBubble.style.flex).toBe('100 1 var(--detail-header-h)')

      // Switching to another test case resets trial back to Trial 1.
      await view.rerender({
        component: EvalCompareDetails,
        componentProps: {
          model: fullModel,
          row: fullModel.rows[1]!,
          activeTargetRunID: 'run-t2',
          runColors,
          onSelectTargetRun,
        },
      })
      expect(
        within(
          within(
            detailRegion.querySelector<HTMLElement>(
              '[data-detail-section="comparison"]'
            )!
          ).getByRole('group', { name: 'Trial navigation' })
        ).getByLabelText('Trial 1 of 3')
      ).toHaveTextContent('[1/3 trials]')

      view.unmount()
    } finally {
      clientWidthSpy.mockRestore()
    }
  })

  it('splits 4-run single-trial comparison into Results (4 runs) and Output (vs picker) bubbles', async () => {
    const makeSingleRun = (
      id: string,
      name: string,
      score: number,
      output: string,
      extraVal: string
    ) =>
      makeRun(id, name, [
        makeCase({
          id: `c-${id}`,
          sourceCaseID: 'case-4run-1t',
          metadata: {
            kind: 'map',
            value: [{ key: 'env', value: { kind: 'string', value: 'prod' } }],
          },
          results: [
            makeResult({
              id: `r-${id}`,
              caseID: `c-${id}`,
              output: { kind: 'string', value: output },
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'runner',
                    value: { kind: 'string', value: extraVal },
                  },
                ],
              },
              grades: [
                makeGrade({
                  id: `g-${id}`,
                  name: 'reward',
                  passed: score >= 0.5,
                  score,
                  explanation: `${name} explanation`,
                }),
              ],
            }),
          ],
        }),
      ])

    const model = buildEvalComparison(
      makeSingleRun('run-base', 'gpt-5', 1, 'base out', 'docker'),
      [
        makeSingleRun('run-t1', 'claude-sonnet', 0, 't1 out', 'k8s'),
        makeSingleRun('run-t2', 'o3-mini', 1, 't2 out', 'firecracker'),
        makeSingleRun('run-t3', 'gemini-pro', 0.5, 't3 out', 'vm'),
      ]
    )
    const runColors = new Map([
      ['run-base', '#68a5d5'],
      ['run-t1', '#caace5'],
      ['run-t2', '#8ac979'],
      ['run-t3', '#f0a65b'],
    ])
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      activeTargetRunID: 'run-t1',
      runColors,
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(detailRegion.querySelectorAll('.detail-bubble')).toHaveLength(2)

    const resultsBubble = detailRegion.querySelector<HTMLElement>(
      '[data-detail-section="results"]'
    )!
    const outputBubble = detailRegion.querySelector<HTMLElement>(
      '[data-detail-section="comparison"]'
    )!
    expect(
      resultsBubble.querySelector('.detail-bubble__heading')
    ).toHaveTextContent('Results')
    expect(
      resultsBubble.querySelector('.detail-bubble__title-action')
    ).toBeNull()
    expect(
      within(resultsBubble)
        .getByRole('group', { name: 'reward comparison' })
        .querySelectorAll('.compare-grade-item')
    ).toHaveLength(4)
    expect(within(resultsBubble).getByText('prod')).toBeVisible()
    expect(within(resultsBubble).queryByText('docker')).toBeNull()

    expect(
      outputBubble.querySelector('.detail-bubble__title-prefix')
    ).toHaveTextContent('Output')
    expect(
      within(outputBubble).getByRole('button', {
        name: 'Compared model claude-sonnet',
      })
    ).toBeVisible()
    expect(
      within(outputBubble).queryByRole('group', {
        name: 'Trial navigation',
      })
    ).toBeNull()
    expect(within(outputBubble).getByText('base out')).toBeVisible()
    expect(within(outputBubble).getByText('t1 out')).toBeVisible()
    expect(within(outputBubble).getByText('docker')).toBeVisible()
    expect(within(outputBubble).getByText('k8s')).toBeVisible()
    expect(within(outputBubble).queryByText('prod')).toBeNull()

    view.unmount()
  })

  it('shows static vs label in bottom Comparison bubble header for 2-run 3-trial comparisons', () => {
    const make2Run3Trial = (id: string, name: string, prefix: string) =>
      makeRun(id, name, [
        makeCase({
          id: `c-${id}`,
          sourceCaseID: 'case-2x3',
          results: [0, 1, 2].map(idx =>
            makeResult({
              id: `${id}-r${idx + 1}`,
              repeatIndex: idx,
              output: { kind: 'string', value: `${prefix} #${idx + 1}` },
            })
          ),
        }),
      ])

    const model = buildEvalComparison(
      make2Run3Trial('run-base', 'gpt-5', 'Base'),
      [make2Run3Trial('run-t1', 'claude-sonnet', 'Target')]
    )
    const view = renderWithContexts(EvalCompareDetails, {
      model,
      row: model.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
      ]),
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(detailRegion.querySelectorAll('.detail-bubble')).toHaveLength(2)
    const resultsBubble = detailRegion.querySelector<HTMLElement>(
      '[data-detail-section="results"]'
    )!
    const comparisonBubble = detailRegion.querySelector<HTMLElement>(
      '[data-detail-section="comparison"]'
    )!
    expect(
      resultsBubble.querySelector('.detail-bubble__title-action')
    ).toBeNull()
    expect(
      within(resultsBubble).queryByRole('radiogroup', {
        name: 'Comparison diff view',
      })
    ).toBeNull()
    const stepper = within(comparisonBubble).getByRole('group', {
      name: 'Trial navigation',
    })
    expect(within(stepper).getByLabelText('Trial 1 of 3')).toHaveTextContent(
      '[1/3 trials]'
    )
    expect(
      comparisonBubble.querySelector(
        '.detail-bubble__title-action .eval-detail-run-picker__static'
      )
    ).toHaveTextContent('vs claude-sonnet')
    expect(
      comparisonBubble
        .querySelector('.compare-pair-header-controls')!
        .firstElementChild?.classList.contains('eval-detail-run-picker__static')
    ).toBe(true)
    expect(
      within(comparisonBubble).queryByRole('button', {
        name: /Compared model/,
      })
    ).toBeNull()

    view.unmount()
  })

  it('renders trial grader explanations only when present on active trial', async () => {
    const baseRun = makeRun('run-base', 'gpt-5', [
      makeCase({
        id: 'c-exp',
        sourceCaseID: 'c-exp',
        results: [
          makeResult({
            id: 'b-1',
            repeatIndex: 0,
            output: { kind: 'string', value: 'Base 1' },
            grades: [
              makeGrade({
                id: 'bg-1',
                name: 'reward',
                score: 1,
                passed: true,
                explanation: null,
              }),
            ],
          }),
          makeResult({
            id: 'b-2',
            repeatIndex: 1,
            output: { kind: 'string', value: 'Base 2' },
            grades: [
              makeGrade({
                id: 'bg-2',
                name: 'reward',
                score: 1,
                passed: true,
                explanation: null,
              }),
            ],
          }),
          makeResult({
            id: 'b-3',
            repeatIndex: 2,
            output: { kind: 'string', value: 'Base 3' },
            grades: [
              makeGrade({
                id: 'bg-3',
                name: 'reward',
                score: 1,
                passed: true,
                explanation: 'Base 3 explanation',
              }),
            ],
          }),
        ],
      }),
    ])
    const targetRun = makeRun('run-t1', 'claude-sonnet', [
      makeCase({
        id: 'c-exp',
        sourceCaseID: 'c-exp',
        results: [
          makeResult({
            id: 't-1',
            repeatIndex: 0,
            output: { kind: 'string', value: 'Target 1' },
            grades: [
              makeGrade({
                id: 'tg-1',
                name: 'reward',
                score: 0,
                passed: false,
                explanation: 'Target 1 failed check',
                traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                spanId: '2222222222222222',
              }),
            ],
          }),
          makeResult({
            id: 't-2',
            repeatIndex: 1,
            output: { kind: 'string', value: 'Target 2' },
            grades: [
              makeGrade({
                id: 'tg-2',
                name: 'reward',
                score: 1,
                passed: true,
                explanation: '   ',
              }),
            ],
          }),
          makeResult({
            id: 't-3',
            repeatIndex: 2,
            output: { kind: 'string', value: 'Target 3' },
            grades: [
              makeGrade({
                id: 'tg-3',
                name: 'reward',
                score: 1,
                passed: true,
                explanation: 'Target 3 explanation',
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
        ['run-t1', '#caace5'],
      ]),
    })

    // Trial 1: only target has an explanation (plus grader trace link).
    const trial1Group = screen.getByRole('group', {
      name: 'reward · explanation',
    })
    expect(trial1Group.querySelectorAll('.compare-grade-item')).toHaveLength(1)
    expect(within(trial1Group).getByText('claude-sonnet')).toBeVisible()
    expect(within(trial1Group).queryByText('gpt-5')).toBeNull()
    expect(within(trial1Group).getByText('Target 1 failed check')).toBeVisible()
    expect(within(trial1Group).getByText('0.00 (Fail)')).toBeVisible()
    expect(
      await within(trial1Group).findByRole('link', {
        name: 'Open span 2222222222222222 in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      })
    ).toBeInTheDocument()

    // Trial 2: neither run has an explanation -> group omitted completely.
    const nextTrialBtn = screen.getByRole('button', { name: 'Next trial' })
    await fireEvent.click(nextTrialBtn)
    expect(screen.getByLabelText('Trial 2 of 3')).toHaveTextContent(
      '[2/3 trials]'
    )
    expect(
      screen.queryByRole('group', { name: 'reward · explanation' })
    ).toBeNull()

    // Trial 3: both runs have explanations -> both rendered.
    await fireEvent.click(nextTrialBtn)
    expect(screen.getByLabelText('Trial 3 of 3')).toHaveTextContent(
      '[3/3 trials]'
    )
    const trial3Group = screen.getByRole('group', {
      name: 'reward · explanation',
    })
    expect(trial3Group.querySelectorAll('.compare-grade-item')).toHaveLength(2)
    expect(within(trial3Group).getByText('Base 3 explanation')).toBeVisible()
    expect(within(trial3Group).getByText('Target 3 explanation')).toBeVisible()

    view.unmount()
  })

  it('hides bottom Comparison bubble when pair content is empty and keeps input diff switcher in Results', async () => {
    const makeEmptyRun = (
      id: string,
      name: string,
      inputText: string,
      results: EvalResult[]
    ) =>
      makeRun(id, name, [
        makeCase({
          id: `c-${id}`,
          sourceCaseID: 'case-empty-pair',
          input: { kind: 'string', value: inputText },
          results,
        }),
      ])

    const empty3RunModel = buildEvalComparison(
      makeEmptyRun('run-base', 'gpt-5', 'Input prompt base', [
        makeResult({
          id: 'b-1',
          output: null,
          errorMessage: null,
          extras: null,
          grades: [makeGrade({ explanation: null })],
        }),
      ]),
      [
        makeEmptyRun('run-t1', 'claude-sonnet', 'Input prompt target', [
          makeResult({
            id: 't1-1',
            output: null,
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
        ]),
        makeEmptyRun('run-t2', 'o3-mini', 'Input prompt other', [
          makeResult({
            id: 't2-1',
            output: null,
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
        ]),
      ]
    )
    const empty3View = renderWithContexts(EvalCompareDetails, {
      model: empty3RunModel,
      row: empty3RunModel.rows[0]!,
      activeTargetRunID: 'run-t1',
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
        ['run-t2', '#8ac979'],
      ]),
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(detailRegion.querySelectorAll('.detail-bubble')).toHaveLength(1)
    expect(
      detailRegion.querySelector('[data-detail-section="comparison"]')
    ).toBeNull()
    expect(
      within(detailRegion).getByRole('button', {
        name: 'Compared model claude-sonnet',
      })
    ).toBeVisible()
    expect(
      within(detailRegion).getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
    ).toBeVisible()
    empty3View.unmount()

    const emptyMultiTrialModel = buildEvalComparison(
      makeEmptyRun('run-base', 'gpt-5', 'Shared prompt', [
        makeResult({
          id: 'b-1',
          repeatIndex: 0,
          output: null,
          errorMessage: null,
          extras: null,
          grades: [makeGrade({ explanation: null })],
        }),
        makeResult({
          id: 'b-2',
          repeatIndex: 1,
          output: null,
          errorMessage: null,
          extras: null,
          grades: [makeGrade({ explanation: null })],
        }),
      ]),
      [
        makeEmptyRun('run-t1', 'claude-sonnet', 'Shared prompt', [
          makeResult({
            id: 't-1',
            repeatIndex: 0,
            output: null,
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
          makeResult({
            id: 't-2',
            repeatIndex: 1,
            output: { kind: 'string', value: 'Trial 2 recovered output' },
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
        ]),
      ]
    )
    const emptyMultiView = renderWithContexts(EvalCompareDetails, {
      model: emptyMultiTrialModel,
      row: emptyMultiTrialModel.rows[0]!,
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
      ]),
    })
    const multiRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(multiRegion.querySelectorAll('.detail-bubble')).toHaveLength(2)
    const multiCompBubble = multiRegion.querySelector<HTMLElement>(
      '[data-detail-section="comparison"]'
    )!
    expect(multiCompBubble).not.toBeNull()
    expect(
      within(multiCompBubble).getByText(
        'No output, errors, or notes for this trial.'
      )
    ).toBeVisible()
    expect(
      within(multiCompBubble).getByLabelText('Trial 1 of 2')
    ).toHaveTextContent('[1/2 trials]')
    expect(within(multiCompBubble).getByText('claude-sonnet')).toBeVisible()

    // Step from empty Trial 1 to populated Trial 2 and back.
    await fireEvent.click(
      within(multiCompBubble).getByRole('button', { name: 'Next trial' })
    )
    expect(
      within(multiCompBubble).getByLabelText('Trial 2 of 2')
    ).toHaveTextContent('[2/2 trials]')
    expect(
      within(multiCompBubble).getByText('Trial 2 recovered output')
    ).toBeVisible()
    emptyMultiView.unmount()

    // Split compare with non-diffable pair content (only one run has output) keeps top DiffModeSwitcher in Results when input differs.
    const splitInputDiffModel = buildEvalComparison(
      makeEmptyRun('run-base', 'gpt-5', 'Input prompt base', [
        makeResult({
          id: 'b-single',
          output: { kind: 'string', value: 'Base only output' },
          errorMessage: null,
          extras: null,
          grades: [makeGrade({ explanation: null })],
        }),
      ]),
      [
        makeEmptyRun('run-t1', 'claude-sonnet', 'Input prompt target', [
          makeResult({
            id: 't1-single',
            output: null,
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
        ]),
        makeEmptyRun('run-t2', 'o3-mini', 'Input prompt other', [
          makeResult({
            id: 't2-single',
            output: { kind: 'string', value: 'Other output' },
            errorMessage: null,
            extras: null,
            grades: [makeGrade({ explanation: null })],
          }),
        ]),
      ]
    )
    const splitInputDiffView = renderWithContexts(EvalCompareDetails, {
      model: splitInputDiffModel,
      row: splitInputDiffModel.rows[0]!,
      activeTargetRunID: 'run-t1',
      runColors: new Map([
        ['run-base', '#68a5d5'],
        ['run-t1', '#caace5'],
        ['run-t2', '#8ac979'],
      ]),
    })
    const topResultsBubble = screen
      .getByRole('region', { name: 'Evaluation comparison details' })
      .querySelector<HTMLElement>('[data-detail-section="results"]')!
    expect(
      within(topResultsBubble).getByRole('radiogroup', {
        name: 'Comparison diff view',
      })
    ).toBeVisible()
    splitInputDiffView.unmount()
  })
})
