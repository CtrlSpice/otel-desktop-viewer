// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import EvalsWorkspace from './EvalsWorkspace.svelte'
import EvalParetoChart from './EvalParetoChart.svelte'
import EvalFamilyIcon, { hasEvalFamilyIcon } from './EvalFamilyIcon.svelte'
import EvalRunCard from './EvalRunCard.svelte'
import EvalRunTree from './EvalRunTree.svelte'
import EvalAnnotationRows from './Detail/EvalAnnotationRows.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import { JsonRpcError } from '@/services/service-error'
import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
import { overviewPreference } from '@/state/overview-preference.svelte'
import { clearEvalTelemetryCache } from './eval-telemetry-links'
import { resetEvalCollapseStoreForTests } from './eval-collapse-store'
import {
  EVAL_FALLBACK_RUN_COLOR_SCOPE,
  EVAL_FAMILY_COLOR_SCOPE,
  evalFamilyColor,
} from './eval-compare'
import {
  EVAL_OVERVIEW_METRIC_HELP,
  MAX_COMPARE_RUNS,
  buildParetoScatterData,
} from './eval-overview'
import type { SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalCase,
  EvalCaseDetail,
  EvalRunDetail,
  EvalRunSummary,
  EvalStep,
  EvalStepDetail,
  EvalStepErrorFacets,
} from '@/types/eval-types'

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

const {
  listEvalRuns,
  getEvalRun,
  getEvalCase,
  getEvalStep,
  getEvalDatasetOverview,
  getEvalDatasetCaseOutcomes,
  getEvalStepErrorFacets,
  addEvalTag,
  removeEvalTag,
  setEvalNote,
  listEvalTags,
  deleteEvalRun,
  clearEvals,
  getEvalAttributeDefinitions,
  getTraceSummary,
  getSpanTimings,
  getTraceLogSummaries,
  getSpanLogs,
} = vi.hoisted(() => ({
  listEvalRuns: vi.fn(),
  getEvalRun: vi.fn(),
  getEvalCase: vi.fn(),
  getEvalStep: vi.fn(),
  getEvalDatasetOverview: vi.fn(),
  getEvalDatasetCaseOutcomes: vi.fn(),
  getEvalStepErrorFacets: vi.fn(),
  addEvalTag: vi.fn(),
  removeEvalTag: vi.fn(),
  setEvalNote: vi.fn(),
  listEvalTags: vi.fn(),
  deleteEvalRun: vi.fn(),
  clearEvals: vi.fn(),
  getEvalAttributeDefinitions: vi.fn(),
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
      listEvalRuns,
      getEvalRun,
      getEvalCase,
      getEvalStep,
      getEvalDatasetOverview,
      getEvalDatasetCaseOutcomes,
      getEvalStepErrorFacets,
      addEvalTag,
      removeEvalTag,
      setEvalNote,
      listEvalTags,
      deleteEvalRun,
      clearEvals,
      getEvalAttributeDefinitions,
      getTraceSummary,
      getSpanTimings,
      getTraceLogSummaries,
      getSpanLogs,
    },
  }
})

const workspaceTraceSummary: TraceSummary = {
  traceId: 'cccccccccccccccccccccccccccccccc',
  hasRootSpan: true,
  rootSpan: { name: 'root.eval', serviceName: 'agent' },
  startTime: 1_700_000_000_000_000_000n,
  durationNs: 100_000_000n,
  spanCount: 2,
  errorCount: 0,
}

const workspaceSpanTiming: SpanTiming = {
  traceId: 'cccccccccccccccccccccccccccccccc',
  spanId: '1111111111111111',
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
      traceId: run.traceId,
      spanId: run.spanId,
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
          traceId: null,
          spanId: null,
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
    traceId: null,
    spanId: null,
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
            traceId: null,
            spanId: null,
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
                traceId: null,
                spanId: null,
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
                traceId: null,
                spanId: null,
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
                traceId: null,
                spanId: null,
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
                traceId: null,
                spanId: null,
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
                traceId: null,
                spanId: null,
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
            traceId: null,
            spanId: null,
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
                traceId: null,
                spanId: null,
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
            traceId: null,
            spanId: null,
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
                traceId: null,
                spanId: null,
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
            traceId: null,
            spanId: null,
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
                traceId: null,
                spanId: null,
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
            traceId: null,
            spanId: null,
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
                traceId: null,
                spanId: null,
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

const EMPTY_STEP_ERROR_FACETS: EvalStepErrorFacets = {
  totalFailingSteps: 0,
  totalAffectedCases: 0,
  toolFacets: [],
  errorPatterns: [],
  matches: [],
}

beforeEach(() => {
  clearEvalTelemetryCache()
  listEvalRuns.mockReset()
  getEvalRun.mockReset()
  getEvalCase.mockReset()
  getEvalStep.mockReset()
  getEvalDatasetOverview.mockReset()
  getEvalDatasetCaseOutcomes.mockReset()
  getEvalStepErrorFacets.mockReset().mockResolvedValue(EMPTY_STEP_ERROR_FACETS)
  addEvalTag.mockReset().mockResolvedValue({
    scopeKind: 'case',
    evaluation: '',
    scopeKey: '',
    tags: [],
    updatedAt: 1,
  })
  removeEvalTag.mockReset().mockResolvedValue({
    scopeKind: 'case',
    evaluation: '',
    scopeKey: '',
    tags: [],
    updatedAt: 1,
  })
  setEvalNote.mockReset().mockResolvedValue({
    scopeKind: 'case',
    evaluation: '',
    scopeKey: '',
    note: '',
    updatedAt: 1,
  })
  listEvalTags.mockReset().mockResolvedValue({ tags: [] })
  deleteEvalRun.mockReset()
  clearEvals.mockReset().mockResolvedValue('Evals cleared successfully')
  getEvalAttributeDefinitions.mockReset()
  getEvalAttributeDefinitions.mockResolvedValue([])
  getTraceSummary.mockReset().mockResolvedValue(workspaceTraceSummary)
  getSpanTimings.mockReset().mockResolvedValue([workspaceSpanTiming])
  getTraceLogSummaries.mockReset().mockResolvedValue([])
  getSpanLogs.mockReset().mockResolvedValue([])
  for (const scope of [
    EVAL_FAMILY_COLOR_SCOPE,
    EVAL_FALLBACK_RUN_COLOR_SCOPE,
  ]) {
    for (const [identity] of graphColorOverrides.entries(scope)) {
      graphColorOverrides.set(scope, identity, null)
    }
  }
  localStorage.clear()
  overviewPreference.syncFromStorage()
  resetEvalCollapseStoreForTests()
})

describe('EvalRunCard', () => {
  it('renders 3-row Start + Duration card and Imported fallback with colour picker and zero checkboxes in Browse mode', async () => {
    setTestUrl('/evals')
    const [scored, unscored] = makeSummaryRuns()

    const first = renderWithContexts(EvalRunCard, {
      run: scored,
      runColor: '#1e5d88',
      selected: true,
    })

    expect(screen.getByText('gpt-5 + desktop-viewer')).toBeVisible()
    expect(screen.getByText('[50% · 2/4]')).toBeVisible()
    expect(screen.getByText('[50% · 2/4]')).not.toHaveClass('text-error')
    expect(first.container.querySelector('.eval-card-dot')).toBeNull()
    expect(screen.getByText('orca-bench-rca · gpt-5 · codex-cli')).toBeVisible()
    expect(screen.getByText('harbor')).toBeVisible()
    expect(screen.getByText('Start:')).toBeVisible()
    expect(screen.getByText('Duration:')).toBeVisible()
    expect(screen.queryByRole('checkbox')).toBeNull()
    const picker = screen.getByRole('button', {
      name: 'Colour for gpt-5 + desktop-viewer',
    })
    expect(picker).toHaveClass('tooltip-right')
    first.unmount()

    const noModelFallbackCard = renderWithContexts(EvalRunCard, {
      run: { ...scored, model: null },
      displayName: 'Unnamed fallback',
      fallbackIdentityName: 'Unnamed fallback',
      selected: true,
    })
    expect(
      screen.getByRole('button', { name: 'Colour for Unnamed fallback' })
    ).toBeVisible()
    noModelFallbackCard.unmount()

    const zeroPctCard = renderWithContexts(EvalRunCard, {
      run: { ...scored, passedCount: 0, failedCount: 4, hasError: true },
      runColor: '#1e5d88',
      selected: false,
    })
    expect(zeroPctCard.container.querySelector('.eval-card-dot')).toBeNull()
    expect(screen.getByText('[0% · 0/4]')).toHaveClass('text-error')
    zeroPctCard.unmount()

    const emptyCrashCard = renderWithContexts(EvalRunCard, {
      run: {
        ...unscored,
        caseCount: 0,
        passedCount: 0,
        failedCount: 0,
        hasPassRule: false,
        hasError: true,
        primaryMetric: null,
      },
      selected: false,
    })
    expect(emptyCrashCard.container.querySelector('.eval-card-dot')).toBeNull()
    expect(screen.getByText('[0 cases]')).toHaveClass('text-error')
    emptyCrashCard.unmount()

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
    expect(
      screen.getByRole('button', { name: 'Colour for o3-mini leaderboard' })
    ).toBeVisible()
    second.unmount()

    const comparableInCompare = renderWithContexts(EvalRunCard, {
      run: scored,
      compareMode: true,
      comparable: true,
      checked: false,
      runColor: '#4b7535',
    })
    expect(
      screen.queryByRole('button', {
        name: 'Colour for gpt-5 + desktop-viewer',
      })
    ).toBeNull()
    const compareCheckbox = screen.getByRole('checkbox', {
      name: 'Compare gpt-5 + desktop-viewer',
    })
    expect(compareCheckbox.closest('.selection-checkbox')).toHaveAttribute(
      'style',
      expect.stringContaining('--checkbox-accent: #4b7535')
    )
    comparableInCompare.unmount()

    const nonComparableInCompare = renderWithContexts(EvalRunCard, {
      run: unscored,
      compareMode: true,
      comparable: false,
      checked: false,
      runColor: '#4b7535',
    })
    expect(
      screen.queryByRole('button', { name: 'Colour for o3-mini leaderboard' })
    ).toBeNull()
    const disabledCheckbox = screen.getByRole('checkbox', {
      name: 'o3-mini leaderboard (no shared test cases)',
    })
    expect(disabledCheckbox).toBeDisabled()
    expect(disabledCheckbox.closest('.selection-checkbox')).not.toHaveClass(
      'selection-checkbox--colored'
    )
    nonComparableInCompare.unmount()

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
    expect(
      within(withMatches.container).getByText('[3 matching cases]')
    ).toBeVisible()
    withMatches.unmount()

    const onSelectSingle = vi.fn()
    const onStartCompare = vi.fn()
    const hoverCompareCard = renderWithContexts(EvalRunCard, {
      run: scored,
      selected: false,
      comparable: true,
      runColor: '#4b7535',
      onclick: onSelectSingle,
      onStartCompare,
    })
    expect(
      screen.queryByRole('button', { name: 'Compare gpt-5 + desktop-viewer' })
    ).toBeNull()
    expect(
      screen.queryByRole('button', {
        name: 'Colour for gpt-5 + desktop-viewer',
      })
    ).toBeNull()
    const hoverCompareWrap = hoverCompareCard.container.querySelector(
      '.eval-run-card__hover-compare'
    )
    expect(hoverCompareWrap).not.toBeNull()
    expect(
      hoverCompareWrap?.querySelector(
        '.eval-run-card__hover-glyph svg[color], .eval-run-card__hover-glyph .eval-dot'
      )
    ).not.toBeNull()
    const hoverCheckbox = screen.getByRole('checkbox', {
      name: 'Compare gpt-5 + desktop-viewer',
    })
    expect(hoverCheckbox).not.toBeChecked()
    expect(hoverCheckbox.closest('.selection-checkbox')).toHaveAttribute(
      'style',
      expect.stringContaining('--checkbox-accent: #4b7535')
    )
    await fireEvent.click(hoverCheckbox)
    expect(onStartCompare).toHaveBeenCalledWith(scored.id)
    expect(onSelectSingle).not.toHaveBeenCalled()

    await fireEvent.click(
      screen.getByRole('button', { name: /^gpt-5 \+ desktop-viewer / }),
      { metaKey: true }
    )
    expect(onStartCompare).toHaveBeenCalledTimes(2)
    expect(onSelectSingle).not.toHaveBeenCalled()

    await fireEvent.click(
      screen.getByRole('button', { name: /^gpt-5 \+ desktop-viewer / })
    )
    expect(onSelectSingle).toHaveBeenCalledWith(scored.id)
    hoverCompareCard.unmount()

    const incompatibleSingleCard = renderWithContexts(EvalRunCard, {
      run: unscored,
      selected: false,
      comparable: false,
      onclick: onSelectSingle,
      onStartCompare,
    })
    expect(
      screen.queryByRole('button', { name: 'Compare o3-mini leaderboard' })
    ).toBeNull()
    expect(screen.queryByRole('checkbox')).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Colour for o3-mini leaderboard' })
    ).toBeVisible()
    expect(document.querySelector('.eval-run-card--dimmed')).toBeNull()
    incompatibleSingleCard.unmount()

    const onToggleLimit = vi.fn()
    const limitBlockedCard = renderWithContexts(EvalRunCard, {
      run: scored,
      compareMode: true,
      comparable: true,
      checked: false,
      compareLimitReached: true,
      onToggleCompare: onToggleLimit,
    })
    const limitCheckbox = screen.getByRole('checkbox', {
      name: 'Compare gpt-5 + desktop-viewer',
    })
    expect(limitCheckbox).toBeDisabled()
    expect(limitCheckbox.closest('.eval-run-card__checkbox')).toHaveAttribute(
      'title',
      'Compare limit reached (22 runs)'
    )
    expect(limitCheckbox.closest('.selection-checkbox')).not.toHaveClass(
      'selection-checkbox--colored'
    )
    await fireEvent.click(limitCheckbox)
    await fireEvent.click(
      screen.getByRole('button', { name: /^gpt-5 \+ desktop-viewer / })
    )
    expect(onToggleLimit).not.toHaveBeenCalled()
    limitBlockedCard.unmount()

    const checkedAtLimitCard = renderWithContexts(EvalRunCard, {
      run: scored,
      compareMode: true,
      comparable: true,
      checked: true,
      compareLimitReached: true,
      runColor: '#4b7535',
      onToggleCompare: onToggleLimit,
    })
    const checkedLimitBox = screen.getByRole('checkbox', {
      name: 'Compare gpt-5 + desktop-viewer',
    })
    expect(checkedLimitBox).not.toBeDisabled()
    await fireEvent.click(checkedLimitBox)
    expect(onToggleLimit).toHaveBeenCalledWith(scored.id)
    checkedAtLimitCard.unmount()
  })
})

describe('EvalsWorkspace and EvalRunTree', () => {
  it('renders unified outline tree, grader cells without Partial, tool step contribution 1, and sticky totals', async () => {
    setTestUrl('/evals/run-gpt5')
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
    expect(within(header).queryByText('[50% · 2/4]')).toBeNull()
    expect(
      within(header).queryByText('orca-bench-rca · gpt-5 · codex-cli')
    ).toBeNull()
    expect(header.querySelector('.eval-run-tree__submeta')).toBeNull()
    expect(
      within(header).getByRole('group', { name: 'Failure navigation' })
    ).toHaveTextContent('[1/1 fail]')

    const grid = screen.getByRole('treegrid')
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
    expect(
      within(grid).queryByRole('button', { name: 'Explain Pass^k' })
    ).toBeNull()

    const colsBtn = within(header).getByRole('button', { name: 'Columns' })
    await fireEvent.click(colsBtn)
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    for (const label of [
      'graders: Pass^k',
      'run fields: Duration',
      'run fields: Tool calls',
      'run fields: Tokens',
    ]) {
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: label })
      )
    }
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
    expect(
      within(grid).getByRole('button', { name: 'Explain Pass^k' })
    ).toBeVisible()
    expect(columnHeaders).not.toContain('Model')

    // Default sort puts Fail first (coredns-upstream-drop -> payment-retry-storm -> checkout-500-spike).
    const caseRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    )
    expect(caseRow).not.toBeNull()
    expect(caseRow?.textContent).toContain('1.00 (Pass)')
    expect(caseRow?.textContent).toContain('100%')

    // Repeated test case starts folded when preceded by a k=1 fail case, omits ×3 qualifier, and expands cleanly to its 3 repeats.
    const retryRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-retry"]'
    )
    expect(retryRow?.textContent).not.toContain('×3')
    await fireEvent.click(
      within(retryRow as HTMLElement).getByRole('button', {
        name: 'Expand payment-retry-storm, 3 repeats',
      })
    )
    expect(
      within(retryRow as HTMLElement).getByRole('button', {
        name: 'Collapse payment-retry-storm, 3 repeats',
      })
    ).toBeVisible()
    expect(retryRow?.textContent).toContain('0.83 (2/3 pass)')
    expect(
      within(retryRow as HTMLElement)
        .getByText('0%')
        .closest('.eval-grader-cell')
    ).toHaveClass('eval-grader-cell--fail')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toHaveAttribute('aria-level', '2')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toHaveAttribute('aria-posinset', '2')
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

    // Columns: 0=Test case, 1=Steps, 2=reward, 3=Pass^k, 4=Duration, 5=Tool calls...
    // Model step lacks inputPreview and has Duration (colspan=4, Tools at idx 2); tool steps place inputPreview in Steps and span empty reward, Pass^k, Duration (colspan=4, Tools at idx 2).
    const modelStepCells = modelStepRow!.querySelectorAll('td')
    const toolStepCells1 = toolStepRow1!.querySelectorAll('td')
    const toolStepCells2 = toolStepRow2!.querySelectorAll('td')
    expect(modelStepCells[0]).toHaveAttribute('colspan', '4')
    expect(modelStepCells[2]?.textContent?.trim()).toBe('')
    expect(toolStepCells1[0]).not.toHaveAttribute('colspan')
    expect(toolStepCells1[0]).not.toHaveTextContent('{service: "checkout-api"}')
    expect(toolStepCells1[1]).toHaveAttribute('colspan', '4')
    expect(toolStepCells1[1]?.querySelector('.eval-steps-cell')).toHaveClass(
      'eval-steps-cell--preview'
    )
    expect(toolStepCells1[1]).toHaveTextContent('{service: "checkout-api"}')
    expect(toolStepCells1[2]?.textContent?.trim()).toBe('1')
    expect(toolStepCells2[0]).not.toHaveAttribute('colspan')
    expect(toolStepCells2[0]).not.toHaveTextContent('span_id=abc123')
    expect(toolStepCells2[1]).toHaveAttribute('colspan', '4')
    expect(toolStepCells2[1]).toHaveTextContent('span_id=abc123')
    expect(
      toolStepCells2[1]?.querySelector('.eval-steps-cell__preview .text-subtle')
    ).toHaveTextContent('span_id=abc123')
    expect(toolStepCells2[2]?.textContent?.trim()).toBe('1')
    expect(toolStepCells2[2]).toHaveClass('text-error')

    // Sticky table tfoot and PaneHeader case-count badge are omitted cleanly.
    expect(
      screen.queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(grid.querySelector('tfoot')).toBeNull()
    expect(
      within(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).queryByLabelText(/test cases/i)
    ).toBeNull()

    // Forbidden invented labels never appear anywhere.
    expect(document.body.textContent).not.toContain('Partial')
    expect(document.body.textContent).not.toContain('Internal fault')

    // Drawer header keeps Evals, Sort, and Filters without a Compare icon. Top workspace nav carries the circular Overview toggle. Middle header has no Overview or Compare controls.
    const drawerHeader = screen.getByRole('region', {
      name: 'Evals list header',
    })
    expect(within(drawerHeader).getByText('Evals')).toBeVisible()
    expect(
      drawerHeader.querySelector('.pane-header__top .pane-header__title-action')
    ).toBeNull()
    const drawerControlsGroup = within(drawerHeader).getByRole('group', {
      name: 'Evals list controls',
    })
    expect(
      within(drawerControlsGroup).queryByRole('button', { name: /Compare/i })
    ).toBeNull()
    const drawerFilterBtn = within(drawerControlsGroup).getByRole('button', {
      name: 'Filters',
    })
    expect(
      within(drawerHeader).queryByRole('button', { name: 'Overview' })
    ).toBeNull()
    expect(
      within(drawerHeader).getByRole('button', { name: 'Sort by: Pass Rate' })
    ).toBeVisible()
    expect(drawerFilterBtn).toBeVisible()

    const topNavToolbar = screen.getByRole('banner', {
      name: 'Workspace navigation and search',
    })
    const overviewBtn = within(topNavToolbar).getByRole('button', {
      name: 'Overview',
    })
    const primaryNav = within(topNavToolbar).getByRole('navigation', {
      name: 'Primary',
    })
    expect(overviewBtn).toHaveAttribute('aria-pressed', 'true')
    expect(overviewBtn).toHaveAttribute('data-tip', 'Hide overview')
    expect(overviewBtn.closest('.workspace-toolbar__leading')).not.toBeNull()
    expect(
      overviewBtn.compareDocumentPosition(primaryNav) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)

    const middleHeader = screen.getByRole('region', {
      name: 'Evaluation results',
    })
    expect(
      within(middleHeader).queryByRole('button', { name: 'Overview' })
    ).toBeNull()
    expect(
      within(middleHeader).queryByRole('button', { name: /Compare/i })
    ).toBeNull()

    // Single-Run mode assigns and preserves per-run Madoromi colours in card and overview scatter (even across re-sorting).
    const cardSwatchSelector =
      '[data-run-id="run-gpt5"] button[aria-label^="Colour for"] svg[color], [data-run-id="run-gpt5"] button[aria-label^="Colour for"] span'
    const readSwatchColor = (el: Element | null): string =>
      el instanceof SVGElement
        ? (el.getAttribute('color') ?? '')
        : el instanceof HTMLElement
          ? el.style.backgroundColor
          : ''
    const scatterDotSelector = '[data-scatter-run-id="run-gpt5"]'
    await fireEvent.click(caseRow!)
    await waitFor(() => {
      expect(document.querySelector(cardSwatchSelector)).not.toBeNull()
    })
    const initialCardColor = readSwatchColor(
      document.querySelector(cardSwatchSelector)
    )
    expect(initialCardColor).toBeTruthy()
    expect(initialCardColor).not.toContain('var(--color-primary)')

    // Re-sorting the left drawer does not shuffle the active run's colour.
    await fireEvent.click(
      within(drawerHeader).getByRole('button', { name: 'Sort by: Pass Rate' })
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Dataset' }))
    expect(readSwatchColor(document.querySelector(cardSwatchSelector))).toBe(
      initialCardColor
    )

    // Overriding per-run colour updates Single-Run card swatch and scatter dot immediately.
    graphColorOverrides.set(
      EVAL_FALLBACK_RUN_COLOR_SCOPE,
      'run-gpt5',
      '#4b7535'
    )
    await waitFor(() => {
      const swatchColor = readSwatchColor(
        document.querySelector(cardSwatchSelector)
      )
      expect(
        swatchColor === '#4b7535' || swatchColor === 'rgb(75, 117, 53)'
      ).toBe(true)
      const scatterDot = document.querySelector(scatterDotSelector)
      if (scatterDot) {
        expect(scatterDot.getAttribute('fill')).toBe('#4b7535')
      }
    })

    // Select checkout-500-spike case row -> strict 1-to-1 Result Detail displays grader, output, target, input, and metadata cleanly without tabs.
    await fireEvent.click(caseRow!)
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).queryAllByRole('tab')).toHaveLength(0)
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Result')
      expect(
        within(details).getByText('Matched checkout-api pool exhaustion.')
      ).toBeVisible()
    })
    expect(caseRow).toHaveAttribute('aria-selected', 'true')
    expect(caseRow).toHaveClass('table-row--selected')
    expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()
    expect(
      screen.queryByText('Result', { selector: 'summary span' })
    ).not.toBeNull()
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()
    expect(
      screen.getByRole('table', { name: 'Test case fields' })
    ).toHaveTextContent('Investigate checkout 500s')

    // Select model step row -> highlight moves onto the model step row and Detail renders Step 1-to-1.
    await fireEvent.click(modelStepRow!)
    await waitFor(() => {
      expect(modelStepRow).toHaveAttribute('aria-selected', 'true')
      expect(modelStepRow).toHaveClass('table-row--selected')
      expect(caseRow).toHaveAttribute('aria-selected', 'false')
      expect(caseRow).not.toHaveClass('table-row--selected')
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 1')
      expect(
        within(details).getByRole('table', { name: 'Selected step fields' })
      ).toHaveTextContent('gpt-5')
    })
    expect(
      screen.queryByText('Matched checkout-api pool exhaustion.')
    ).toBeNull()
    expect(
      screen.getByRole('table', { name: 'Selected step fields' })
    ).toHaveTextContent('Find root cause for 500s')

    // Select errored tool step row -> highlight moves onto the tool step row and renders Step 3.
    await fireEvent.click(toolStepRow2!)
    await waitFor(() => {
      expect(toolStepRow2).toHaveAttribute('aria-selected', 'true')
      expect(toolStepRow2).toHaveClass('table-row--selected')
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 3')
      expect(screen.getByText('log store timed out')).toBeVisible()
    })
    expect(modelStepRow).toHaveAttribute('aria-selected', 'false')
    expect(caseRow).toHaveAttribute('aria-selected', 'false')

    // ArrowUp on step row moves selection onto step 2 and updates Step detail cleanly.
    ;(toolStepRow2 as HTMLElement).focus()
    await fireEvent.keyDown(toolStepRow2!, { key: 'ArrowUp' })
    await waitFor(() => {
      expect(toolStepRow1).toHaveAttribute('aria-selected', 'true')
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 2')
      expect(within(details).getByText('3 error spans found')).toBeVisible()
    })
    expect(toolStepRow2).toHaveAttribute('aria-selected', 'false')

    // Clicking the Case row directly restores row selection on the Case row and switches back to Result.
    await fireEvent.click(caseRow!)
    await waitFor(() => {
      expect(caseRow).toHaveAttribute('aria-selected', 'true')
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Result')
    })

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
        screen.getByRole('button', { name: 'Sort by: Pass Rate' })
      ).toBeVisible()
    })

    // Sort popover exposes Start Time, Duration, Dataset, and Pass Rate.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Sort by: Pass Rate' })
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
        name: 'Dataset orca-bench-rca [1]',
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

    // Clear immediately clears dataset filter and closes popover.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [1]' }))
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Clear filters' })
    )

    await waitFor(() => {
      expect(listEvalRuns).toHaveBeenLastCalledWith(
        expect.objectContaining({ datasets: undefined }),
        expect.anything()
      )
      expect(screen.getByRole('button', { name: 'Filters' })).toBeVisible()
    })

    view.unmount()
  })

  it('deletes the selected run from SignalFooter and advances to the remaining run', async () => {
    setTestUrl('/evals/run-gpt5')
    let currentSummaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    const emptyParquetRun: EvalRunDetail = {
      ...currentSummaries[currentSummaries.length - 1],
      traceId: null,
      spanId: null,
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

  it('enters Compare via hover card checkbox and Cmd+click, loads comparable runs via ReadMap, auto-exits down to 1 run, and exits via header pill', async () => {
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
      traceId: null,
      spanId: null,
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
              traceId: 'cccccccccccccccccccccccccccccccc',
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
        traceId: null,
        spanId: null,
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

    // Drawer header keeps Sort and Filters with no Compare toggle. Single-run cards stay un-dimmed, showing hover checkboxes only on unselected comparable runs.
    const drawerHeader = screen.getByRole('region', {
      name: 'Evals list header',
    })
    expect(
      within(drawerHeader).queryByRole('button', { name: /Compare/i })
    ).toBeNull()
    expect(screen.queryByRole('button', { name: /Compare / })).toBeNull()
    const gpt5SingleCard = document.querySelector('[data-run-id="run-gpt5"]')!
    expect(
      within(gpt5SingleCard as HTMLElement).getByRole('button', {
        name: 'Colour for gpt-5 + desktop-viewer',
      })
    ).toBeVisible()
    expect(
      within(gpt5SingleCard as HTMLElement).queryByRole('checkbox')
    ).toBeNull()
    const parquetSingleCard = document.querySelector(
      '[data-run-id="run-parquet"]'
    )!
    expect(parquetSingleCard).not.toHaveClass('eval-run-card--dimmed')
    expect(
      within(parquetSingleCard as HTMLElement).queryByRole('checkbox')
    ).toBeNull()
    expect(
      within(parquetSingleCard as HTMLElement).getByRole('button', {
        name: 'Colour for o3-mini leaderboard',
      })
    ).toBeVisible()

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

    // Click hover checkbox on claude-sonnet + viewer to enter Compare mode immediately with [gpt-5, claude] without changing single-run card clicks.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare claude-sonnet + viewer' })
    )

    await waitFor(() => {
      expect(getEvalRun).toHaveBeenCalledWith('run-claude', expect.anything())
      expect(
        screen.getByRole('region', { name: 'Evaluation comparison' })
      ).toBeVisible()
    })

    // Non-comparable card becomes dimmed with disabled checkbox and cue inside Compare mode.
    const parquetCheckbox = screen.getByRole('checkbox', {
      name: 'o3-mini leaderboard (no shared test cases)',
    })
    expect(parquetCheckbox).toBeDisabled()
    expect(screen.getByText('No shared test cases')).toBeVisible()
    expect(parquetSingleCard).toHaveClass('eval-run-card--dimmed')

    const compareHeader = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    const exitPill = within(compareHeader).getByRole('button', {
      name: /^Exit compare mode/,
    })
    expect(exitPill).toHaveTextContent('2 runs')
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
      expect(within(compareDetails).queryAllByRole('tab')).toHaveLength(0)
      expect(
        compareDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Results')
      expect(
        within(compareDetails).getByText(
          'Matched checkout-api pool exhaustion.'
        )
      ).toBeVisible()
    })
    expect(screen.getByText('Incorrect root cause hypothesis.')).toBeVisible()
    expect(screen.getByText('claude runner timeout')).toBeVisible()
    expect(screen.getByText('Could not isolate bottleneck')).toBeVisible()

    // Click Depth 1 Run row -> right pane switches 1-to-1 to single-run EvalDetails for that picked run!
    const claudeRunRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude"]'
    )!
    await fireEvent.click(claudeRunRow)
    await waitFor(() => {
      const compareDetailsAfterClick = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        compareDetailsAfterClick.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Result')
      expect(
        within(compareDetailsAfterClick).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        within(compareDetailsAfterClick).getByText(
          'Incorrect root cause hypothesis.'
        )
      ).toBeVisible()
      expect(
        within(compareDetailsAfterClick).getByText('claude runner timeout')
      ).toBeVisible()
    })
    expect(
      screen.queryByText('Matched checkout-api pool exhaustion.')
    ).toBeNull()

    // Expand Depth 2 steps on the Run row and click a step -> right pane switches 1-to-1 to Step Detail for that run's step!
    const stepToggle = within(claudeRunRow as HTMLElement).getByRole('button', {
      name: 'Expand claude-sonnet + viewer, 3 steps',
    })
    await fireEvent.click(stepToggle)
    const toolStepRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude:res:res-checkout-claude:step:st-3"]'
    )!
    await fireEvent.click(toolStepRow)
    await waitFor(() => {
      const compareAgain = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(within(compareAgain).queryAllByRole('tab')).toHaveLength(0)
      expect(
        compareAgain.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 3')
      expect(
        within(compareAgain).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(screen.getByText('log store timed out')).toBeVisible()
    })
    expect(document.querySelector('.active-step-banner')).toBeNull()
    expect(
      screen.getByRole('table', { name: 'Selected step fields' })
    ).toHaveTextContent('get_span_logs')
    expect(
      screen.getByRole('table', { name: 'Selected step fields' })
    ).toHaveTextContent('span_id=abc123')

    // ArrowUp on expanded Compare step row moves selection to step 2 cleanly.
    ;(toolStepRow as HTMLElement).focus()
    await fireEvent.keyDown(toolStepRow, { key: 'ArrowUp' })
    const compareModelStepRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude:res:res-checkout-claude:step:st-2"]'
    )!
    await waitFor(() => {
      const detailsRegion = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        within(detailsRegion).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        detailsRegion.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 2')
      expect(compareModelStepRow).toHaveAttribute('aria-selected', 'true')
    })

    // Return to Depth 0 Test case row -> restores Compare Results and Read default cleanly.
    await fireEvent.click(checkoutCaseRow)
    const restoredCompareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    await waitFor(() => {
      expect(
        restoredCompareDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Results')
    })
    const backdropBtn = within(restoredCompareDetails).getByRole('button', {
      name: 'Hide run colour backdrops',
    })
    expect(backdropBtn).toBeVisible()
    await fireEvent.click(backdropBtn)
    expect(restoredCompareDetails.closest('.eval-compare-details')).toHaveClass(
      'eval-compare-details--plain'
    )
    const headerSwitcher = within(restoredCompareDetails).getByRole(
      'radiogroup',
      { name: 'Comparison diff view' }
    )
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')
    await fireEvent.click(
      within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    expect(
      within(headerSwitcher).getByRole('radio', { name: 'Unified diff' })
    ).toHaveAttribute('aria-checked', 'true')
    const dnsCaseRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="case:case-dns"]'
    )!
    await fireEvent.click(dnsCaseRow)
    await waitFor(() => {
      expect(
        screen
          .getByRole('region', { name: 'Evaluation comparison details' })
          .closest('.eval-compare-details')
      ).toHaveClass('eval-compare-details--plain')
    })
    await waitFor(() => {
      expect(
        within(restoredCompareDetails).getAllByText('tool timeout').length
      ).toBeGreaterThan(0)
    })
    // case-dns has no comparable text fields so the switcher is omitted, and returning to case-checkout resets to Read default.
    expect(
      within(restoredCompareDetails).queryByRole('radiogroup', {
        name: 'Comparison diff view',
      })
    ).toBeNull()
    await fireEvent.click(checkoutCaseRow)
    await waitFor(() => {
      const refreshedSwitcher = within(restoredCompareDetails).getByRole(
        'radiogroup',
        { name: 'Comparison diff view' }
      )
      expect(
        within(refreshedSwitcher).getByRole('radio', { name: 'Read' })
      ).toHaveAttribute('aria-checked', 'true')
    })

    // Once a second run is checked, base checkbox unlocks and checked card hover Set as base swaps base in-memory.
    expect(
      within(compareHeader).queryByRole('button', { name: /Base:/ })
    ).toBeNull()
    const unlockedBaseCheckbox = screen.getByRole('checkbox', {
      name: 'gpt-5 + desktop-viewer (base run)',
    })
    expect(unlockedBaseCheckbox).not.toBeDisabled()

    const callsBeforeSwap = getEvalRun.mock.calls.length
    const claudeCard = document.querySelector<HTMLElement>(
      '[data-run-id="run-claude"]'
    )!
    await fireEvent.click(
      within(claudeCard).getByRole('button', { name: 'Set as base' })
    )

    await waitFor(() => {
      expect(window.location.pathname).toBe('/evals/run-claude')
      expect(
        screen.getByRole('checkbox', {
          name: 'claude-sonnet + viewer (base run)',
        })
      ).not.toBeDisabled()
    })
    expect(getEvalRun.mock.calls.length).toBe(callsBeforeSwap)
    expect(
      screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
    ).toBeVisible()

    // Checked target card's hover Set as base button swaps base back without redundant fetches.
    const gpt5Card = document.querySelector<HTMLElement>(
      '[data-run-id="run-gpt5"]'
    )!
    const setGpt5BaseBtn = within(gpt5Card).getByRole('button', {
      name: 'Set as base',
    })
    await fireEvent.click(setGpt5BaseBtn)
    await waitFor(() => {
      expect(window.location.pathname).toBe('/evals/run-gpt5')
      expect(
        screen.getByRole('checkbox', {
          name: 'gpt-5 + desktop-viewer (base run)',
        })
      ).toBeChecked()
    })
    expect(getEvalRun.mock.calls.length).toBe(callsBeforeSwap)

    // Unchecking the active base when only 1 target remains promotes that target AND auto-exits Compare mode cleanly.
    const baseCheckboxToUncheck = screen.getByRole('checkbox', {
      name: 'gpt-5 + desktop-viewer (base run)',
    })
    expect(baseCheckboxToUncheck).not.toBeDisabled()
    await fireEvent.click(baseCheckboxToUncheck)

    await waitFor(() => {
      expect(window.location.pathname).toBe('/evals/run-claude')
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })
    expect(
      screen.queryByRole('region', { name: 'Evaluation comparison' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('checkbox', { name: /\(base run\)/ })
    ).not.toBeInTheDocument()
    expect(
      within(claudeCard).getByRole('button', {
        name: /^Colour for claude/i,
      })
    ).toBeVisible()
    expect(within(claudeCard).queryByRole('checkbox')).toBeNull()

    // Cmd+clicking a compatible unselected card re-enters Compare directly from /evals/run-claude.
    const gpt5Btn = screen.getByRole('button', {
      name: /^gpt-5 \+ desktop-viewer /,
    })
    await fireEvent.click(gpt5Btn, { metaKey: true })

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation comparison' })
      ).toBeVisible()
    })

    // Unchecking the sole target run also auto-exits Compare back to single-run view on claude-sonnet + viewer.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare gpt-5 + desktop-viewer' })
    )
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
      expect(window.location.pathname).toBe('/evals/run-claude')
    })

    // Re-enter via hover checkbox, collapse the left sidebar, and exit cleanly via the Compare header 2 runs pill.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare gpt-5 + desktop-viewer' })
    )
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation comparison' })
      ).toBeVisible()
    })
    await fireEvent.click(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    )
    const exitHeaderPill = within(
      screen.getByRole('region', { name: 'Evaluation comparison' })
    ).getByRole('button', { name: /^Exit compare mode/ })
    expect(exitHeaderPill).toHaveTextContent('2 runs')
    await fireEvent.click(exitHeaderPill)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })
    expect(
      screen.queryByRole('region', { name: 'Evaluation comparison' })
    ).not.toBeInTheDocument()
    expect(window.location.pathname).toBe('/evals/run-claude')

    view.unmount()
  })

  it('loads case and step details on demand from lightweight run views, keeps displayed record during pending load, and cancels superseded reads', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    const fullDetail = makeGpt5Detail()
    const lightDetail = stripRunToView(fullDetail)

    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockResolvedValue(lightDetail)

    const stripStepPayloads = (detail: EvalCaseDetail): EvalCaseDetail => {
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
              extras: null,
              payloadsLoaded: false,
            })),
          })),
        })
      }
      return { ...detail, casesByRunID: stripped }
    }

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
            resolvePendingCase = value => resolve(stripStepPayloads(value))
          })
        }
        return stripStepPayloads(
          buildCaseDetailFromRuns([fullDetail], runIDs, caseID)
        )
      }
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([fullDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('tool timeout')).toBeVisible()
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
    // and clicking its child step reuses that in-flight getEvalCase request before hydrating getEvalStep.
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
    expect(within(detailsDuringLoad).getByText('tool timeout')).toBeVisible()

    // Clicking a child step keeps the same activeCaseTarget in flight and positions Step detail once resolved.
    const stepRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
    )!
    await fireEvent.click(stepRow)
    expect(capturedAbortSignal?.aborted).toBe(false)

    resolvePendingCase(
      buildCaseDetailFromRuns([fullDetail], ['run-gpt5'], 'case-checkout')
    )
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step')
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        'st-3',
        expect.any(AbortSignal)
      )
      expect(screen.getByText('log store timed out')).toBeVisible()
    })
    await fireEvent.click(checkoutRow)
    await waitFor(() => {
      expect(
        screen.getByText('Matched checkout-api pool exhaustion.')
      ).toBeVisible()
      expect(screen.getByText('checkout-api pool exhaustion')).toBeVisible()
    })

    // Switching to another case cancels a superseded pending getEvalCase request.
    const dnsRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-dns"]'
    ) as HTMLElement
    await fireEvent.click(dnsRow)
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(within(details).getByText('tool timeout')).toBeVisible()
    })
    await fireEvent.click(checkoutRow)
    await waitFor(() => {
      expect(capturedAbortSignal?.aborted).toBe(false)
    })
    await fireEvent.click(dnsRow)
    await waitFor(() => {
      expect(capturedAbortSignal?.aborted).toBe(true)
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
      traceId: null,
      spanId: null,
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
      traceId: null,
      spanId: null,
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

    // Left card keeps stored job name and subtitle, while Run tree header keeps clean title without submeta clutter.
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
      within(resultsHeader).queryByText(
        'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
      )
    ).toBeNull()
    expect(resultsHeader.querySelector('.eval-run-tree__submeta')).toBeNull()

    // Table renders zero tfoot totals and omits header case-count badge.
    const runGrid = screen.getByRole('treegrid')
    expect(
      within(runGrid).queryByRole('row', {
        name: 'Totals for shown test cases',
      })
    ).toBeNull()
    expect(runGrid.querySelector('tfoot')).toBeNull()
    expect(within(resultsHeader).queryByLabelText(/test cases/i)).toBeNull()

    // EvalDetails shows stored case.metadata inline inside Result without duplicating model or run_name.
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    const metaTable = screen.getByRole('table', { name: 'Test case metadata' })
    expect(within(metaTable).getByText('service')).toBeVisible()
    expect(within(metaTable).getByText('checkout-api')).toBeVisible()
    expect(
      within(metaTable).queryByText('anthropic-claude-4.6-sonnet')
    ).toBeNull()
    expect(within(metaTable).queryByText('run_name')).toBeNull()

    // Enter Compare mode directly via hover checkbox on DeepSeek run.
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

    // Clicking Depth-1 deepseek run fetches Base + DeepSeek and shows 1-to-1 DeepSeek Result detail including its distinct input.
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
        ['run-sonnet', 'run-deepseek'],
        'case-sonnet-uuid',
        expect.any(AbortSignal)
      )
      const details = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Result')
      expect(
        within(details).getByRole('button', {
          name: 'Selected model 2026-05-06__01-02-03',
        })
      ).toBeVisible()
      expect(within(details).getByText('rca_accuracy')).toBeVisible()
    })
    expect(screen.getByText('agent@bbb444555666:/app$ trace')).toBeVisible()

    // Returning to Depth-0 aligned Case row opens side-by-side Results with Read default and Unified input diff.
    const alignedCaseRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id^="case:"]'
    )!
    await fireEvent.click(alignedCaseRow)
    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()
    const detailsRegion = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    const compareSwitcher = within(detailsRegion).getByRole('radiogroup', {
      name: 'Comparison diff view',
    })
    expect(
      within(compareSwitcher).getByRole('radio', { name: 'Read' })
    ).toHaveAttribute('aria-checked', 'true')
    await fireEvent.click(
      within(compareSwitcher).getByRole('radio', { name: 'Unified diff' })
    )
    const inputCompareGroup = screen.getByRole('group', {
      name: 'input comparison',
    })
    await waitFor(() => {
      expect(
        within(inputCompareGroup).getByRole('region', { name: /Unified diff$/ })
      ).toBeVisible()
    })

    view.unmount()
  })

  it('filters Single-Run cases by Failed cases without Retry loops, expands nested CTE step branches, and hydrates step payloads on Steps pill jump', async () => {
    setTestUrl('/evals/run-gpt5')
    const nestedSteps: EvalStep[] = [
      {
        id: 'tree-m-1',
        sourceStepID: null,
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 2,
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
        traceId: null,
        spanId: null,
        extras: null,
      },
      {
        id: 'tree-t-1',
        sourceStepID: null,
        ordinal: 1,
        parentStepID: 'tree-m-1',
        depth: 1,
        childCount: 1,
        kind: 'tool',
        name: 'bash_command',
        status: 'error',
        errorMessage: 'permission denied',
        hasError: true,
        input: { kind: 'string', value: 'cat /etc/secret-1' },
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
        traceId: null,
        spanId: null,
        extras: null,
      },
      {
        id: 'tree-o-1',
        sourceStepID: null,
        ordinal: 2,
        parentStepID: 'tree-t-1',
        depth: 2,
        childCount: 0,
        kind: 'observation',
        name: 'stdout',
        status: 'ok',
        errorMessage: null,
        hasError: false,
        input: null,
        output: { kind: 'string', value: 'done' },
        observedTimestamp: null,
        startTime: null,
        endTime: null,
        duration: 20_000_000n,
        inputTokens: null,
        outputTokens: null,
        totalTokens: null,
        cost: null,
        costCurrency: null,
        traceId: null,
        spanId: null,
        extras: null,
      },
      {
        id: 'tree-t-2',
        sourceStepID: null,
        ordinal: 3,
        parentStepID: 'tree-m-1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'read_logs',
        status: 'ok',
        errorMessage: null,
        hasError: false,
        input: null,
        output: null,
        observedTimestamp: null,
        startTime: null,
        endTime: null,
        duration: 80_000_000n,
        inputTokens: null,
        outputTokens: null,
        totalTokens: null,
        cost: null,
        costCurrency: null,
        traceId: null,
        spanId: null,
        extras: null,
      },
    ]

    const baseDetail = makeGpt5Detail()
    const detailWithHierarchy: EvalRunDetail = {
      ...baseDetail,
      cases: [
        baseDetail.cases[0]!,
        {
          ...baseDetail.cases[1]!,
          hasError: true,
          hasToolError: true,
          toolCallCount: 2,
          results: [
            {
              ...baseDetail.cases[1]!.results[0]!,
              hasError: true,
              hasToolError: true,
              toolCallCount: 2,
              stepCount: nestedSteps.length,
              steps: nestedSteps,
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
    getEvalRun.mockResolvedValue(stripRunToView(detailWithHierarchy))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) => {
        const detail = buildCaseDetailFromRuns(
          [detailWithHierarchy],
          runIDs,
          caseID
        )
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
        buildStepDetailFromRuns([detailWithHierarchy], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Case filter offers All cases [3] and Failed cases [2] (no Retry loops option).
    const filterBtn = screen.getByRole('button', { name: 'Case filter' })
    await fireEvent.click(filterBtn)
    const filterPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    expect(
      within(filterPopover).queryByRole('button', { name: /Retry loops/i })
    ).toBeNull()
    expect(
      within(filterPopover).queryByRole('button', { name: 'Apply' })
    ).toBeNull()
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Failed cases [2]' })
    )
    await fireEvent.click(filterBtn)
    expect(filterBtn.textContent).toContain('[1]')
    expect(
      screen.getByRole('group', { name: 'Failure navigation' })
    ).toHaveTextContent('[1/2 fail]')

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const secondCaseRow = grid.querySelector(
      `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}"]`
    ) as HTMLElement
    await fireEvent.click(
      within(secondCaseRow).getByRole('button', {
        name: `Expand ${detailWithHierarchy.cases[1]!.name}, 4 steps`,
      })
    )

    await waitFor(() => {
      expect(
        grid.querySelector(
          `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-o-1"]`
        )
      ).not.toBeNull()
    })

    const rootStepRow = grid.querySelector(
      `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-m-1"]`
    ) as HTMLElement
    const failedToolRow = grid.querySelector(
      `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-t-1"]`
    ) as HTMLElement
    const obsRow = grid.querySelector(
      `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-o-1"]`
    ) as HTMLElement

    expect(
      within(rootStepRow).getByRole('img', { name: 'model step' })
    ).toHaveAttribute('data-step-kind', 'model')
    expect(
      rootStepRow
        .querySelector('.gutter__dot--hub .tree-child-count')
        ?.textContent?.trim()
    ).toBe('2')
    expect(
      within(failedToolRow)
        .getByRole('img', { name: 'tool step, failed' })
        .getAttribute('style')
    ).toContain('var(--color-error)')
    expect(
      failedToolRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-error)')
    expect(obsRow.querySelector('.tree-child-count')).toBeNull()
    expect(obsRow).toHaveAttribute('aria-level', '4')

    // Collapsing branch step tree-m-1 hides its children and grandchild, then expanding restores them.
    await fireEvent.click(
      within(rootStepRow).getByRole('button', {
        name: 'Collapse gpt-5, 2 steps',
      })
    )
    expect(
      grid.querySelector(
        `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-o-1"]`
      )
    ).toBeNull()
    await fireEvent.click(
      within(rootStepRow).getByRole('button', {
        name: 'Expand gpt-5, 2 steps',
      })
    )
    expect(
      grid.querySelector(
        `tr[data-eval-row-id="case:${detailWithHierarchy.cases[1]!.id}:step:tree-o-1"]`
      )
    ).not.toBeNull()

    // Reset filter to All cases and click a healthy step pill on checkout-500-spike -> jumps & hydrates getEvalStep!
    await fireEvent.click(filterBtn)
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'All cases [3]' })
    )
    await fireEvent.click(filterBtn)

    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    const firstPill = checkoutRow.querySelector(
      'button.seg-pill'
    ) as HTMLElement
    await fireEvent.click(firstPill)

    await waitFor(() => {
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
        )
      ).toHaveAttribute('aria-selected', 'true')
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
      traceId: null,
      spanId: null,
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

    // Enter Compare mode with run-claude -> target fails cleanly with Retry/Uncheck recovery.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare claude-sonnet + viewer' })
    )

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

    // Expanding the case row opens Level 1 per-run rows without starting bulk step hydration.
    abortedBatchSignal = undefined
    getEvalCase.mockClear()
    const compareRegion = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    expect(
      within(compareRegion).queryByRole('group', { name: 'Tree disclosure' })
    ).toBeNull()
    const compareGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const caseRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="case:case-checkout"]'
    ) as HTMLElement
    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Collapse checkout-500-spike, 2 runs',
      })
    )
    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Expand checkout-500-spike, 2 runs',
      })
    )
    expect(getEvalCase).not.toHaveBeenCalled()
    expect(abortedBatchSignal).toBeUndefined()

    // Expanding a single-run row in Compare starts a pending step hydration request.
    const gpt5CompareRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-gpt5"]'
    ) as HTMLElement
    await fireEvent.click(
      within(gpt5CompareRow).getByRole('button', {
        name: 'Expand gpt-5 + desktop-viewer, 3 steps',
      })
    )
    await waitFor(() => {
      expect(abortedBatchSignal).toBeDefined()
    })
    const batchSignal = abortedBatchSignal!

    // 2-run Compare omits the bottom pageFooter completely (no empty footer strip or run pager/delete button).
    expect(screen.queryByRole('group', { name: 'run navigation' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete this run' })).toBeNull()
    expect(document.querySelector('.page-layout__footer')).toBeNull()

    // Exit Compare -> aborts pending batch hydrations and restores SignalFooter controls.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Exit compare mode, 2 runs' })
    )
    await waitFor(() => {
      expect(batchSignal.aborted).toBe(true)
      expect(
        screen.queryByRole('region', { name: 'Evaluation comparison' })
      ).not.toBeInTheDocument()
      expect(
        screen.getByRole('button', { name: 'Delete this run' })
      ).toBeVisible()
      expect(
        screen.getByRole('group', { name: 'run navigation' })
      ).toBeVisible()
    })

    // Switch to run-parquet via SignalFooter First run after exiting Compare (sorted highest passRate first).
    await fireEvent.click(screen.getByRole('button', { name: 'First run' }))
    await waitFor(() => {
      expect(screen.queryByRole('checkbox')).not.toBeInTheDocument()
      expect(
        screen.getByRole('group', { name: 'run navigation' })
      ).toHaveTextContent('1 / 3 runs')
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
    const resultsPaneHeader = screen.getByRole('region', {
      name: 'Evaluation results',
    })
    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(within(resultsPaneHeader).queryByLabelText(/test cases/i)).toBeNull()

    // Clear search reloads getEvalRun without a query, hides [1 matching case], and restores all cases.
    await fireEvent.click(screen.getByRole('button', { name: 'Clear search' }))
    await waitFor(() => {
      expect(
        grid.querySelector('tr[data-eval-row-id="case:case-checkout"]')
      ).not.toBeNull()
      expect(within(runCard as HTMLElement).queryByText(/matching/)).toBeNull()
    })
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

  it('auto-folds sibling single-run cases without aborting in-flight fetches, caps Compare batch Refresh at concurrency 6, and aborts stale repeat hydration on Refresh', async () => {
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
        const key = `${runIDs.join(',')}:${caseID}`
        const prev = recordedCalls.get(key)
        if (!prev && !signal) {
          return Promise.resolve(
            buildCaseDetailFromRuns([fullBatchRun], runIDs, caseID)
          )
        }
        return new Promise<EvalCaseDetail>(resolve => {
          recordedCalls.set(key, {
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

    // Resolve initial selected task-0 and expand task-1..9 individually: each folds the prior case while resolving without abort.
    await waitFor(() => {
      expect(recordedCalls.has('run-batch:batch-case-0')).toBe(true)
    })
    recordedCalls.get('run-batch:batch-case-0')!.resolve()
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation details' })
      ).toHaveTextContent('Matched checkout-api pool exhaustion.')
    })

    expect(screen.queryByRole('button', { name: 'Expand all' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Collapse all' })).toBeNull()

    const initialGrid = screen.getByRole('treegrid', {
      name: 'batch-run test cases',
    })
    for (let idx = 1; idx < 10; idx++) {
      const row = initialGrid.querySelector(
        `tr[data-eval-row-id="case:batch-case-${idx}"]`
      ) as HTMLElement
      await fireEvent.click(
        within(row).getByRole('button', { name: `Expand task-${idx}, 2 steps` })
      )
      await waitFor(() => {
        expect(recordedCalls.has(`run-batch:batch-case-${idx}`)).toBe(true)
      })
      recordedCalls.get(`run-batch:batch-case-${idx}`)!.resolve()
      await waitFor(() => {
        expect(
          initialGrid.querySelector(
            `tr[data-eval-row-id="case:batch-case-${idx}:step:batch-res-${idx}-s2"]`
          )
        ).not.toBeNull()
      })
    }
    expect(
      initialGrid.querySelector(
        'tr[data-eval-row-id="case:batch-case-1:step:batch-res-1-s1"]'
      )
    ).toBeNull()
    view.unmount()

    // In 10-run Compare mode with all 10 run rows expanded inside one active Test case, Refresh batch-hydrates at concurrency 6.
    recordedCalls.clear()
    getEvalCase.mockClear()
    const batchRunIDs = Array.from(
      { length: 10 },
      (_, idx) => `run-cbatch-${idx}`
    )
    const makeCompareBatchRun = (runIdx: number, extraStep: boolean) => {
      const id = batchRunIDs[runIdx]!
      const name = `batch-model-${runIdx}`
      const summary: EvalRunSummary = {
        ...makeSummaryRuns()[0]!,
        id,
        name,
        model: `model-${runIdx}`,
        caseCount: 1,
        resultCount: 1,
      }
      const steps = [
        {
          ...templateStep,
          id: `${id}-s1`,
          ordinal: 0,
          name: 'step_1',
        },
        {
          ...templateStep,
          id: `${id}-s2`,
          ordinal: 1,
          name: 'step_2',
        },
        ...(extraStep
          ? [
              {
                ...templateStep,
                id: `${id}-s3`,
                ordinal: 2,
                name: 'step_3',
              },
            ]
          : []),
      ]
      const full: EvalRunDetail = {
        ...baseRun,
        ...summary,
        comparableRunIDs: batchRunIDs.filter(other => other !== id),
        cases: [
          {
            ...templateCase,
            id: `${id}-case-0`,
            sourceCaseID: 'shared-batch-case',
            ordinal: 0,
            name: 'shared-batch-task',
            results: [
              {
                ...templateCase.results[0]!,
                id: `${id}-res-0`,
                caseID: `${id}-case-0`,
                stepCount: steps.length,
                steps,
              },
            ],
          },
        ],
      }
      return { summary, full }
    }

    const v1Runs = batchRunIDs.map((_, idx) => makeCompareBatchRun(idx, false))
    const v2Runs = batchRunIDs.map((_, idx) => makeCompareBatchRun(idx, true))
    let activeCompareRuns = v1Runs
    listEvalRuns.mockResolvedValue(v1Runs.map(item => item.summary))
    getEvalRun.mockImplementation(async (runID: string) => {
      const found = activeCompareRuns.find(item => item.summary.id === runID)
      if (!found) throw new Error(`Unknown run ${runID}`)
      return stripRunToView(found.full)
    })
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns(
          activeCompareRuns.map(item => item.full),
          runID,
          stepID
        )
    )
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string, signal?: AbortSignal) => {
        if (runIDs.length > 1) {
          return Promise.resolve(
            buildCaseDetailFromRuns(
              activeCompareRuns.map(item => item.full),
              runIDs,
              caseID
            )
          )
        }
        const key = `${runIDs[0] ?? ''}:${caseID}`
        const prev = recordedCalls.get(key)
        return new Promise<EvalCaseDetail>(resolve => {
          recordedCalls.set(key, {
            signal,
            count: (prev?.count ?? 0) + 1,
            resolve: () =>
              resolve(
                buildCaseDetailFromRuns(
                  activeCompareRuns.map(item => item.full),
                  runIDs,
                  caseID
                )
              ),
          })
        })
      }
    )

    setTestUrl(
      `/evals/${batchRunIDs[0]}?compare=${batchRunIDs.slice(1).join(',')}`
    )
    const compareView = renderWithContexts(EvalsWorkspace)
    const compareGrid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    for (let idx = 0; idx < 10; idx++) {
      const id = batchRunIDs[idx]!
      const runRow = await waitFor(() => {
        const row = compareGrid.querySelector<HTMLElement>(
          `tr[data-eval-compare-row-id="run:${batchRunIDs[0]}-case-0:${id}"]`
        )
        expect(row).not.toBeNull()
        return row!
      })
      await fireEvent.click(
        within(runRow).getByRole('button', {
          name: `Expand batch-model-${idx}, 2 steps`,
        })
      )
      const key = `${id}:${id}-case-0`
      if (idx >= 2) {
        await waitFor(() => {
          expect(recordedCalls.has(key)).toBe(true)
        })
        recordedCalls.get(key)!.resolve()
      }
      await waitFor(() => {
        expect(
          compareGrid.querySelector(
            `tr[data-eval-compare-row-id="run:${batchRunIDs[0]}-case-0:${id}:res:${id}-res-0:step:${id}-s2"]`
          )
        ).not.toBeNull()
      })
    }

    recordedCalls.clear()
    getEvalCase.mockClear()
    activeCompareRuns = v2Runs
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))

    await waitFor(() => {
      expect(recordedCalls.size).toBe(6)
    })

    for (let wave = 0; wave < 12; wave++) {
      const nextEntry = [...recordedCalls.entries()].find(
        ([, rec]) => !rec.signal?.aborted
      )
      if (!nextEntry) break
      const [key, rec] = nextEntry
      expect(rec.signal?.aborted).toBe(false)
      rec.resolve()
      recordedCalls.delete(key)
      await Promise.resolve()
    }

    await waitFor(() => {
      for (const id of batchRunIDs) {
        expect(
          recordedCalls.get(`${id}:${id}-case-0`)?.signal?.aborted
        ).not.toBe(true)
        expect(
          compareGrid.querySelector(
            `tr[data-eval-compare-row-id="run:${batchRunIDs[0]}-case-0:${id}:res:${id}-res-0:step:${id}-s3"]`
          )
        ).not.toBeNull()
      }
    })
    const callsByRunCase = new Map<string, number>()
    for (const [reqRunIDs, caseID] of getEvalCase.mock.calls) {
      if (reqRunIDs.length !== 1) continue
      const k = `${reqRunIDs[0]}:${caseID}`
      callsByRunCase.set(k, (callsByRunCase.get(k) ?? 0) + 1)
    }
    for (const id of batchRunIDs.slice(2)) {
      expect(callsByRunCase.get(`${id}:${id}-case-0`)).toBe(1)
    }
    compareView.unmount()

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
      within(rep2Row).getByRole('button', { name: 'Expand Trial 2, 2 steps' })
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
      expect(within(headerRegion).getByText('tool timeout')).toBeVisible()
      return headerRegion.closest('.eval-detail-panel') as HTMLElement
    })

    // Fail getEvalCase on Refresh while run list/detail succeeds -> keep case detail visible with Retry!
    getEvalCase.mockRejectedValueOnce(
      new Error('transient case refresh failure')
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    const caseAlert = await within(detailPanel).findByRole('alert')
    expect(caseAlert.textContent).toContain('Could not load test case details.')
    expect(within(detailPanel).getByText('tool timeout')).toBeVisible()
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

    // Expand 8 run rows in Compare mode, invalidate via Refresh (6 batch workers pending), then collapse + re-expand drains cleanly.
    const rapidRunIDs = Array.from(
      { length: 8 },
      (_, idx) => `run-rapid-${idx}`
    )
    const baseRun = makeGpt5Detail()
    const templateCase = baseRun.cases[0]!
    const templateStep = templateCase.results[0]!.steps[0]!
    const makeRapidCompareRun = (runIdx: number, extraStep: boolean) => {
      const id = rapidRunIDs[runIdx]!
      const summary: EvalRunSummary = {
        ...makeSummaryRuns()[0]!,
        id,
        name: `rapid-${runIdx}`,
        model: `rapid-model-${runIdx}`,
        caseCount: 1,
        resultCount: 1,
      }
      const steps = [
        {
          ...templateStep,
          id: `${id}-s1`,
          ordinal: 0,
          name: 'step_1',
        },
        ...(extraStep
          ? [
              {
                ...templateStep,
                id: `${id}-s2`,
                ordinal: 1,
                name: 'step_2',
              },
            ]
          : []),
      ]
      const full: EvalRunDetail = {
        ...baseRun,
        ...summary,
        comparableRunIDs: rapidRunIDs.filter(other => other !== id),
        cases: [
          {
            ...templateCase,
            id: `${id}-case-0`,
            sourceCaseID: 'shared-rapid-case',
            ordinal: 0,
            name: 'rapid-shared-task',
            results: [
              {
                ...templateCase.results[0]!,
                id: `${id}-res-0`,
                caseID: `${id}-case-0`,
                stepCount: steps.length,
                steps,
              },
            ],
          },
        ],
      }
      return { summary, full }
    }

    const v1Rapid = rapidRunIDs.map((_, idx) => makeRapidCompareRun(idx, false))
    const v2Rapid = rapidRunIDs.map((_, idx) => makeRapidCompareRun(idx, true))
    let activeRapidRuns = v1Rapid
    let holdBatch = false
    const heldResolvers: (() => void)[] = []

    listEvalRuns.mockResolvedValue(v1Rapid.map(item => item.summary))
    getEvalRun.mockImplementation(async (id: string) => {
      const found = activeRapidRuns.find(item => item.summary.id === id)
      if (!found) throw new Error(`Unknown run ${id}`)
      return stripRunToView(found.full)
    })
    getEvalCase.mockImplementation(
      (runIDs: readonly string[], caseID: string) => {
        if (!holdBatch || runIDs.length > 1) {
          return Promise.resolve(
            buildCaseDetailFromRuns(
              activeRapidRuns.map(item => item.full),
              runIDs,
              caseID
            )
          )
        }
        return new Promise<EvalCaseDetail>(resolve => {
          heldResolvers.push(() =>
            resolve(
              buildCaseDetailFromRuns(
                activeRapidRuns.map(item => item.full),
                runIDs,
                caseID
              )
            )
          )
        })
      }
    )

    setTestUrl(
      `/evals/${rapidRunIDs[0]}?compare=${rapidRunIDs.slice(1).join(',')}`
    )
    const rapidView = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })

    for (let idx = 0; idx < 8; idx++) {
      const id = rapidRunIDs[idx]!
      const row = await waitFor(() => {
        const el = grid.querySelector<HTMLElement>(
          `tr[data-eval-compare-row-id="run:${rapidRunIDs[0]}-case-0:${id}"]`
        )
        expect(el).not.toBeNull()
        return el!
      })
      await fireEvent.click(
        within(row).getByRole('button', { name: `Expand rapid-${idx}, 1 step` })
      )
    }
    await waitFor(() => {
      expect(
        grid.querySelector(
          `tr[data-eval-compare-row-id="run:${rapidRunIDs[0]}-case-0:${rapidRunIDs[7]}:res:${rapidRunIDs[7]}-res-0:step:${rapidRunIDs[7]}-s1"]`
        )
      ).not.toBeNull()
    })

    activeRapidRuns = v2Rapid
    holdBatch = true

    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    await waitFor(() => {
      expect(heldResolvers).toHaveLength(6)
    })

    const seventhRunRow = grid.querySelector(
      `tr[data-eval-compare-row-id="run:${rapidRunIDs[0]}-case-0:${rapidRunIDs[7]}"]`
    ) as HTMLElement
    await fireEvent.click(
      within(seventhRunRow).getByRole('button', {
        name: 'Collapse rapid-7, 2 steps',
      })
    )
    holdBatch = false
    await fireEvent.click(
      within(seventhRunRow).getByRole('button', {
        name: 'Expand rapid-7, 2 steps',
      })
    )

    await waitFor(() => {
      expect(
        grid.querySelector(
          `tr[data-eval-compare-row-id="run:${rapidRunIDs[0]}-case-0:${rapidRunIDs[7]}:res:${rapidRunIDs[7]}-res-0:step:${rapidRunIDs[7]}-s2"]`
        )
      ).not.toBeNull()
    })
    for (const done of heldResolvers) done()
    rapidView.unmount()
  })

  it('renders semantic .eval-dot--fail markers on failing EvalRunTree grader cells, keeps qualifiers subtle, and omits (Fail) when grade.passed is null', async () => {
    setTestUrl('/evals/run-grader-dots')
    const baseDetail = makeGpt5Detail()
    const runSummary: EvalRunSummary = {
      ...makeSummaryRuns()[0]!,
      id: 'run-grader-dots',
      name: 'grader-cleanup-run',
      caseCount: 4,
      resultCount: 4,
      passedCount: 1,
      failedCount: 1,
    }
    const detail: EvalRunDetail = {
      ...baseDetail,
      ...runSummary,
      graders: ['reward'],
      cases: [
        {
          ...baseDetail.cases[0]!,
          id: 'case-pass',
          ordinal: 0,
          name: 'passing-case',
          hasError: false,
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-pass',
              caseID: 'case-pass',
              hasError: false,
              grades: [
                {
                  ...baseDetail.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-pass',
                  name: 'reward',
                  score: 1,
                  passed: true,
                },
              ],
              steps: [],
            },
          ],
        },
        {
          ...baseDetail.cases[2]!,
          id: 'case-fail',
          ordinal: 1,
          name: 'failing-case',
          hasError: true,
          results: [
            {
              ...baseDetail.cases[2]!.results[0]!,
              id: 'res-fail',
              caseID: 'case-fail',
              hasError: true,
              grades: [
                {
                  ...baseDetail.cases[2]!.results[0]!.grades[0]!,
                  id: 'g-fail',
                  name: 'reward',
                  score: 0.33,
                  passed: false,
                },
              ],
              steps: [],
            },
          ],
        },
        {
          ...baseDetail.cases[0]!,
          id: 'case-score-only-err',
          ordinal: 2,
          name: 'score-only-errored',
          hasError: true,
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-score-only-err',
              caseID: 'case-score-only-err',
              status: 'error',
              hasError: true,
              grades: [
                {
                  ...baseDetail.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-score-only',
                  name: 'reward',
                  score: 0.25,
                  passed: null,
                },
              ],
              steps: [],
            },
          ],
        },
        {
          ...baseDetail.cases[0]!,
          id: 'case-ungraded-fail',
          ordinal: 3,
          name: 'ungraded-status-failed',
          hasError: false,
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-ungraded-fail',
              caseID: 'case-ungraded-fail',
              status: 'failed',
              hasError: false,
              grades: [],
              steps: [],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([runSummary])
    getEvalRun.mockResolvedValue(stripRunToView(detail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'grader-cleanup-run test cases',
    })

    // Semantic fail dots render only on failing/errored grader cells, never on passing cells.
    expect(
      grid.querySelectorAll('.eval-grader-cell .eval-dot--fail')
    ).toHaveLength(2)

    const passRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-pass"]'
    ) as HTMLElement
    const passCell = passRow.querySelector('.eval-grader-cell') as HTMLElement
    expect(passCell.textContent?.trim()).toBe('1.00 (Pass)')
    expect(passCell).not.toHaveClass('eval-grader-cell--fail')
    expect(passCell.querySelector('.eval-dot')).toBeNull()
    expect(
      passCell.querySelector('.eval-grader-cell__qual')?.textContent?.trim()
    ).toBe('(Pass)')

    const failRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-fail"]'
    ) as HTMLElement
    const failCell = failRow.querySelector('.eval-grader-cell') as HTMLElement
    expect(failCell.textContent?.trim()).toBe('0.33 (Fail)')
    expect(failCell).toHaveClass('eval-grader-cell--fail')
    expect(failCell.querySelector('.eval-dot--fail')).not.toBeNull()
    expect(
      failCell.querySelector('.eval-grader-cell__qual')?.textContent?.trim()
    ).toBe('(Fail)')

    // Score-only grade (passed: null) on errored trial renders 0.25 with no (Fail), while tree gutter keeps run colour (never green/red).
    const scoreOnlyErrRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-score-only-err"]'
    ) as HTMLElement
    expect(
      scoreOnlyErrRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-error)')
    expect(
      scoreOnlyErrRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('--tree-accent:')
    const scoreOnlyCell = scoreOnlyErrRow.querySelector(
      '.eval-grader-cell'
    ) as HTMLElement
    expect(scoreOnlyCell.textContent?.trim()).toBe('0.25')
    expect(scoreOnlyCell).toHaveClass('eval-grader-cell--fail')
    expect(scoreOnlyCell.querySelector('.eval-dot--fail')).not.toBeNull()
    expect(scoreOnlyCell.querySelector('.eval-grader-cell__qual')).toBeNull()

    // Missing grade on status-failed case keeps run colour in tree gutter (no fake grader dot or text).
    const ungradedRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-ungraded-fail"]'
    ) as HTMLElement
    expect(
      ungradedRow.querySelector('.gutter')?.getAttribute('style')
    ).not.toContain('var(--color-error)')
    expect(
      ungradedRow.querySelector('.gutter')?.getAttribute('style')
    ).toContain('--tree-accent:')
    expect(ungradedRow.querySelector('.eval-grader-cell')).toBeNull()

    expect(
      within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
    ).toBeNull()
    expect(
      within(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).queryByLabelText(/test cases/i)
    ).toBeNull()

    view.unmount()
  })

  it('keeps collapsed tree rows closed on Result and expands+selects a tree step on Steps barcode click', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    const detail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockResolvedValue(stripRunToView(detail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    await fireEvent.click(checkoutRow)

    const detailsRegion = screen.getByRole('region', {
      name: 'Evaluation details',
    })
    await waitFor(() => {
      expect(
        detailsRegion.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Result')
      expect(
        within(detailsRegion).getByText('Matched checkout-api pool exhaustion.')
      ).toBeVisible()
    })

    // Selecting the case row keeps checkout-500-spike collapsed without showing step child rows.
    expect(checkoutRow).toHaveAttribute('aria-selected', 'true')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-checkout:step:st-2"]')
    ).toBeNull()

    // Clicking the first StepsBarcode pill on collapsed checkout-500-spike expands it and selects st-1 1-to-1.
    const firstPill = checkoutRow.querySelector(
      'button.seg-pill'
    ) as HTMLElement
    await fireEvent.click(firstPill)
    await waitFor(() => {
      const step1Row = grid.querySelector(
        'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
      )
      expect(step1Row).toHaveAttribute('aria-selected', 'true')
      expect(
        detailsRegion.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 1')
    })

    // Selecting step 3 updates Detail cleanly to Step 3 with its error message.
    const step3Row = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-3"]'
    ) as HTMLElement
    await fireEvent.click(step3Row)
    await waitFor(() => {
      expect(
        detailsRegion.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 3')
      expect(screen.getByText('log store timed out')).toBeVisible()
    })

    view.unmount()
  })

  it('renders compact StepTraceLink icons across run header, case result row, and linked step rows', async () => {
    setTestUrl('/evals/run-gpt5')
    const [summary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const linkedTrace = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    const linkedSpan = '1111111111111111'
    const detail: EvalRunDetail = {
      ...baseDetail,
      traceId: 'dddddddddddddddddddddddddddddddd',
      spanId: '4444444444444444',
      cases: [
        {
          ...baseDetail.cases[0]!,
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
              spanId: '5555555555555555',
              steps: [
                {
                  ...baseDetail.cases[0]!.results[0]!.steps[0]!,
                  traceId: linkedTrace,
                  spanId: linkedSpan,
                },
                ...baseDetail.cases[0]!.results[0]!.steps.slice(1),
              ],
            },
          ],
        },
        ...baseDetail.cases.slice(1),
      ],
    }

    listEvalRuns.mockResolvedValue([summary])
    getEvalRun.mockResolvedValue(stripRunToView(detail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )
    getSpanTimings.mockImplementation(
      async (refs: Array<{ traceId: string; spanId: string }>) =>
        refs.map(ref => ({
          ...workspaceSpanTiming,
          traceId: ref.traceId,
          spanId: ref.spanId,
        }))
    )
    getTraceSummary.mockResolvedValue({
      ...workspaceTraceSummary,
      traceId: linkedTrace,
    })

    const view = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const resultsHeader = screen.getByRole('region', {
      name: 'Evaluation results',
    })
    const runHeaderLink = await within(resultsHeader).findByRole('link', {
      name: 'Open span 4444444444444444 in trace dddddddddddddddddddddddddddddddd',
    })
    expect(runHeaderLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--icon'
    )

    const checkoutRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout"]'
    ) as HTMLElement
    const resultLink = await within(checkoutRow).findByRole('link', {
      name: 'Open span 5555555555555555 in trace eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
    })
    expect(resultLink).toHaveClass('step-trace-link', 'step-trace-link--icon')
    await fireEvent.click(
      within(checkoutRow).getByRole('button', {
        name: 'Expand checkout-500-spike, 3 steps',
      })
    )

    const linkedStepRow = await waitFor(() => {
      const row = grid.querySelector(
        'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
      )
      expect(row).not.toBeNull()
      return row as HTMLElement
    })
    const unlinkedStepRow = grid.querySelector(
      'tr[data-eval-row-id="case:case-checkout:step:st-2"]'
    ) as HTMLElement

    // Column 0 collapses empty leading columns up to populated Cost · USD on st-1 (colspan=3); st-2 renders inputPreview in Steps and spans empty reward and Cost · USD (colspan=3).
    const linkedFirstCell = linkedStepRow.querySelectorAll(
      'td'
    )[0] as HTMLElement
    const link = within(linkedFirstCell).getByRole('link', {
      name: `Open span ${linkedSpan} in trace ${linkedTrace}`,
    })
    expect(link).toHaveAttribute(
      'href',
      `/traces/${linkedTrace}?span=${linkedSpan}`
    )
    expect(link).toHaveClass('step-trace-link', 'step-trace-link--icon')
    expect(link.textContent?.trim()).toBe('')
    expect(linkedStepRow.querySelectorAll('td')).toHaveLength(2)
    expect(linkedFirstCell).toHaveAttribute('colspan', '3')
    expect(linkedFirstCell).not.toHaveClass('table-cell--pinned')
    expect(linkedStepRow.querySelectorAll('td')[1]?.textContent?.trim()).toBe(
      '$0.0400'
    )
    const unlinkedFirstCell = unlinkedStepRow.querySelectorAll(
      'td'
    )[0] as HTMLElement
    expect(within(unlinkedFirstCell).queryAllByRole('link')).toHaveLength(0)
    expect(unlinkedStepRow.querySelectorAll('td')).toHaveLength(2)
    expect(unlinkedFirstCell).not.toHaveAttribute('colspan')
    expect(unlinkedFirstCell).not.toHaveClass('table-cell--pinned')
    const unlinkedStepsCell = unlinkedStepRow.querySelectorAll('td')[1]!
    expect(unlinkedStepsCell).toHaveAttribute('colspan', '3')
    expect(unlinkedStepsCell).toHaveTextContent('{service: "checkout-api"}')

    view.unmount()
  })

  it('toggles collapsible Pareto scatter above Single-Run and Compare, fixes hit rings, supports log/linear X scale, opens runs on click, and toggles Compare on dots', async () => {
    setTestUrl('/evals/run-gpt5')
    const [gpt5, cybench] = makeSummaryRuns()
    const gpt5OverviewRun: EvalRunSummary = {
      ...gpt5,
      cost: 12.5,
      duration: 198_000_000_000n,
      passPowK: 0.5,
      passAt1: 0.7,
      passAtK: 0.85,
      repeatScope: 'uniform',
      minRepeats: 3,
      maxRepeats: 3,
    }
    const claudeOverviewRun: EvalRunSummary = {
      ...gpt5,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet-4-6',
      agent: 'claude-code',
      cost: 0.25,
      duration: 120_000_000_000n,
      passPowK: 0.4,
      passAt1: 0.6,
      passAtK: 0.75,
      repeatScope: 'partial',
      minRepeats: 1,
      maxRepeats: 3,
    }
    const cheapRun: EvalRunSummary = {
      ...gpt5,
      id: 'run-haiku',
      name: 'claude-haiku + viewer',
      model: 'claude-haiku-4-5',
      agent: 'claude-code',
      cost: 0.05,
      duration: 45_000_000_000n,
      passPowK: 0.2,
      passAt1: 0.35,
      passAtK: 0.5,
      repeatScope: 'uniform',
      minRepeats: 3,
      maxRepeats: 3,
    }
    const baseGpt5 = makeGpt5Detail()
    const gpt5Detail: EvalRunDetail = {
      ...baseGpt5,
      comparableRunIDs: [claudeOverviewRun.id, cheapRun.id],
    }
    const claudeDetail: EvalRunDetail = {
      ...baseGpt5,
      id: claudeOverviewRun.id,
      name: claudeOverviewRun.name,
      model: claudeOverviewRun.model,
      agent: claudeOverviewRun.agent,
      comparableRunIDs: [gpt5.id, cheapRun.id],
    }
    const haikuDetail: EvalRunDetail = {
      ...baseGpt5,
      id: cheapRun.id,
      name: cheapRun.name,
      model: cheapRun.model,
      agent: cheapRun.agent,
      comparableRunIDs: [gpt5.id, claudeOverviewRun.id],
    }

    listEvalRuns.mockResolvedValue([
      gpt5OverviewRun,
      claudeOverviewRun,
      cheapRun,
      cybench,
    ])
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === claudeOverviewRun.id) return stripRunToView(claudeDetail)
      if (id === cheapRun.id) return stripRunToView(haikuDetail)
      return stripRunToView(gpt5Detail)
    })
    getEvalCase.mockImplementation(async (runIDs: string[], caseID: string) =>
      buildCaseDetailFromRuns(
        [gpt5Detail, claudeDetail, haikuDetail],
        runIDs,
        caseID
      )
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 3,
        modelCount: 2,
        distinctCaseCount: 2,
        totalResultCount: 12,
        partialRepeatRunCount: 1,
        ungradedResultCount: 0,
        errorResultCount: 2,
        storedCostRunCount: 3,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: 0.55,
        meanPassPowK: 0.367,
        meanPassAtK: 0.7,
        medianRunCost: 0.25,
        costCurrency: 'USD',
        medianRunDuration: 120_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Single-Run k>1 includes Cost · USD by default while leaving optional Pass^k and cross-run Pass@1 off.
    const singleGrid = screen.getByRole('treegrid', {
      name: /test cases/i,
    })
    const singleHeaders = within(singleGrid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(singleHeaders).toContain('Cost · USD')
    expect(singleHeaders).not.toContain('Pass^k')
    expect(singleHeaders).not.toContain('Pass@1')

    // Overview starts open by default when runs exist and shows clickable model-family legend without redundant count footer.
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    expect(overviewRegion).toBeVisible()
    await waitFor(() => {
      expect(getEvalDatasetOverview).toHaveBeenCalledTimes(1)
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(3)
    })
    expect(
      overviewRegion.querySelector('.eval-overview-legend__footer')
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Reasoning/ })
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Prompt/ })
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: 'Reset' })
    ).toBeNull()
    expect(
      overviewRegion.querySelector('dl[aria-label="Dataset summary"]')
    ).toBeNull()

    expect(
      overviewRegion.querySelector('.overview-section__summary')
    ).toBeNull()
    const paretoChart = overviewRegion.querySelector('.eval-pareto-chart')
    const paretoHeader = overviewRegion.querySelector(
      '.eval-pareto-chart__header'
    )
    const paretoControls = overviewRegion.querySelector(
      '.eval-pareto-chart__controls'
    )
    const paretoAxisGroup = overviewRegion.querySelector(
      '.eval-pareto-chart__axis-group'
    )
    const paretoAxisSep = overviewRegion.querySelector(
      '.eval-pareto-chart__axis-sep'
    )
    const paretoPlotRow = overviewRegion.querySelector(
      '.eval-pareto-chart__plot-row'
    )
    const paretoYControl = overviewRegion.querySelector(
      '.eval-pareto-chart__y-control'
    )
    const paretoMain = overviewRegion.querySelector('.eval-pareto-chart__main')
    const paretoLegend = overviewRegion.querySelector(
      '.eval-pareto-chart__legend'
    )
    const paretoXControl = overviewRegion.querySelector(
      '.eval-pareto-chart__x-control'
    )
    expect(paretoChart).not.toBeNull()
    expect(paretoHeader).not.toBeNull()
    expect(paretoControls).not.toBeNull()
    expect(paretoAxisGroup).not.toBeNull()
    expect(paretoAxisSep).toHaveTextContent('vs')
    expect(paretoPlotRow).not.toBeNull()
    expect(paretoYControl).not.toBeNull()
    expect(paretoMain).not.toBeNull()
    expect(
      overviewRegion.querySelector('.eval-pareto-chart__layout')
    ).toBeNull()
    expect(
      overviewRegion.querySelector('.eval-pareto-chart__bottom-bar')
    ).toBeNull()
    expect(overviewRegion.querySelector('.eval-pareto-chart__aside')).toBeNull()
    expect(paretoLegend).not.toBeNull()
    expect(paretoXControl).not.toBeNull()
    expect(paretoHeader!.contains(paretoLegend!)).toBe(true)
    expect(paretoHeader!.contains(paretoControls!)).toBe(true)
    expect(paretoControls!.contains(paretoYControl!)).toBe(true)
    expect(paretoControls!.contains(paretoXControl!)).toBe(true)
    expect(paretoMain!.contains(paretoYControl!)).toBe(false)
    expect(
      Boolean(
        paretoLegend!.compareDocumentPosition(paretoControls!) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        paretoYControl!.compareDocumentPosition(paretoXControl!) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        paretoHeader!.compareDocumentPosition(paretoPlotRow!) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(overviewRegion).not.toHaveTextContent('Model families')
    expect(overviewRegion.querySelectorAll('.eval-pareto-label')).toHaveLength(
      0
    )
    const frontierHits = overviewRegion.querySelectorAll(
      '.eval-pareto-dot__hit[data-pareto="true"]'
    )
    expect(frontierHits.length).toBeGreaterThanOrEqual(1)
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__halo')
    ).toHaveLength(0)
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__ring')
    ).toHaveLength(0)
    const familyGroup = within(paretoLegend! as HTMLElement).getByRole(
      'group',
      {
        name: 'Model families',
      }
    )
    const gptBtn = within(familyGroup).getByRole('button', {
      name: /^GPT \[1\]$/,
    })
    const claudeBtn = within(familyGroup).getByRole('button', {
      name: /^Claude \[2\]$/,
    })
    expect(gptBtn).not.toHaveTextContent('50.0%')
    expect(claudeBtn).not.toHaveTextContent('40.0%')
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')

    // Hover spotlights the matching family and dims non-matching dots until leave.
    await fireEvent.mouseEnter(claudeBtn)
    expect(
      overviewRegion.querySelector(
        `[data-scatter-run-id="${gpt5OverviewRun.id}"]`
      )
    ).toHaveAttribute('data-dimmed', 'true')
    expect(
      overviewRegion.querySelector(
        `[data-scatter-run-id="${claudeOverviewRun.id}"]`
      )
    ).not.toHaveAttribute('data-dimmed', 'true')
    await fireEvent.mouseLeave(claudeBtn)
    expect(
      overviewRegion.querySelector(
        `[data-scatter-run-id="${gpt5OverviewRun.id}"]`
      )
    ).not.toHaveAttribute('data-dimmed', 'true')

    // Plain click isolates Claude (2 runs, keeping Claude family colour on the first).
    await fireEvent.click(claudeBtn)
    expect(gptBtn).toHaveAttribute('aria-pressed', 'false')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(2)
    const soloClaudeDotFill = overviewRegion
      .querySelector(`[data-scatter-run-id="${claudeOverviewRun.id}"]`)
      ?.previousElementSibling?.getAttribute('fill')
    const soloHaikuDotFill = overviewRegion
      .querySelector(`[data-scatter-run-id="${cheapRun.id}"]`)
      ?.previousElementSibling?.getAttribute('fill')
    expect(soloClaudeDotFill).toBe(evalFamilyColor('Claude'))
    expect(soloHaikuDotFill).toBeTruthy()
    expect(soloHaikuDotFill).not.toBe(soloClaudeDotFill)
    expect(
      within(overviewRegion).queryByRole('button', { name: 'Reset' })
    ).toBeNull()

    // Plain click on a hidden family switches isolation to GPT.
    await fireEvent.click(gptBtn)
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'false')
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(1)

    // Plain click on the sole visible family resets to show all 3 runs.
    await fireEvent.click(gptBtn)
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(3)

    // Cmd/Ctrl-click toggles additively and resets to show all rather than emptying the chart.
    await fireEvent.click(gptBtn, { metaKey: true })
    expect(gptBtn).toHaveAttribute('aria-pressed', 'false')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(2)
    await fireEvent.click(claudeBtn, { ctrlKey: true })
    expect(gptBtn).toHaveAttribute('aria-pressed', 'true')
    expect(claudeBtn).toHaveAttribute('aria-pressed', 'true')
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(3)
    expect(
      overviewRegion
        .querySelector(`[data-scatter-run-id="${claudeOverviewRun.id}"]`)
        ?.previousElementSibling?.getAttribute('fill')
    ).toBe(evalFamilyColor('Claude'))
    expect(
      overviewRegion
        .querySelector(`[data-scatter-run-id="${cheapRun.id}"]`)
        ?.previousElementSibling?.getAttribute('fill')
    ).not.toBe(evalFamilyColor('Claude'))

    const mainRegion = document.querySelector('.page-layout__region')!
    const drawerSide = document.querySelector<HTMLElement>('.drawer-side')!
    expect(
      within(drawerSide).queryByRole('button', { name: 'Clear comparison' })
    ).toBeNull()
    expect(overviewRegion.closest('.workspace-shell__overview')).not.toBeNull()
    expect(mainRegion).not.toContainElement(overviewRegion)
    expect(drawerSide).not.toContainElement(overviewRegion)
    expect(
      overviewRegion.compareDocumentPosition(drawerSide) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)
    expect(window.location.search).not.toContain('view=overview')
    expect(screen.getByRole('button', { name: 'Overview' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
    expect(screen.getByRole('button', { name: 'Overview' })).toHaveAttribute(
      'data-tip',
      'Hide overview'
    )
    expect(
      screen.getByRole('region', { name: 'Evaluation results' })
    ).toBeVisible()
    expect(screen.getByRole('button', { name: 'Last run' })).toBeVisible()
    expect(screen.queryByRole('heading', { name: 'Hardest cases' })).toBeNull()

    // Every scatter hit target explicitly sets stroke="none" so SVG currentColor rings never appear,
    // and horizontal grid lines show only 50% and 100% (excluding y = 0).
    const hitCircles = document.querySelectorAll('.eval-pareto-dot__hit')
    expect(hitCircles.length).toBe(3)
    for (const circle of hitCircles) {
      expect(circle).toHaveAttribute('stroke', 'none')
    }
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-plot .lc-grid-y-rule')
    ).toHaveLength(2)

    // Scatter hover draws crosshairs, dims non-hovered dots, shows LayerChart tooltip, and syncs card hover.
    await waitFor(() => {
      expect(overviewRegion.querySelector('.lc-brush-context')).not.toBeNull()
    })
    const plotHost = overviewRegion.querySelector<HTMLElement>(
      '.eval-pareto-chart__plot-host'
    )!
    const claudeHitInitial = overviewRegion.querySelector<Element>(
      `[data-scatter-run-id="${claudeOverviewRun.id}"]`
    )!
    const gpt5HitInitial = overviewRegion.querySelector<Element>(
      `[data-scatter-run-id="${gpt5OverviewRun.id}"]`
    )!
    const haikuHitInitial = overviewRegion.querySelector<Element>(
      `[data-scatter-run-id="${cheapRun.id}"]`
    )!
    await fireEvent.pointerMove(claudeHitInitial)
    expect(claudeHitInitial).toHaveAttribute('data-hovered', 'true')
    expect(
      overviewRegion.querySelector(
        `.eval-pareto-crosshair[data-crosshair-run-id="${claudeOverviewRun.id}"]`
      )
    ).not.toBeNull()
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-crosshair__line')
    ).toHaveLength(2)
    expect(gpt5HitInitial).toHaveAttribute('data-dimmed', 'true')
    expect(haikuHitInitial).toHaveAttribute('data-dimmed', 'true')
    const hoverCard = document.querySelector('.chart-hover-card')
    expect(hoverCard).not.toBeNull()
    expect(hoverCard).toHaveTextContent(claudeOverviewRun.name)
    expect(hoverCard).toHaveTextContent('Pass^k')
    expect(hoverCard).toHaveTextContent('Cost')
    const claudeCard = document.querySelector<HTMLElement>(
      `[data-run-id="${claudeOverviewRun.id}"]`
    )!
    expect(claudeCard).toHaveAttribute('data-hovered', 'true')
    await fireEvent.pointerLeave(plotHost)
    expect(overviewRegion.querySelector('.eval-pareto-crosshair')).toBeNull()
    expect(claudeCard).not.toHaveAttribute('data-hovered')

    // Hovering a run card in the left list lights up its matching dot and crosshairs on the scatter.
    const gpt5Card = document.querySelector<HTMLElement>(
      `[data-run-id="${gpt5OverviewRun.id}"]`
    )!
    await fireEvent.pointerEnter(gpt5Card)
    expect(gpt5Card).toHaveAttribute('data-hovered', 'true')
    expect(gpt5HitInitial).toHaveAttribute('data-hovered', 'true')
    expect(
      overviewRegion.querySelector(
        `.eval-pareto-crosshair[data-crosshair-run-id="${gpt5OverviewRun.id}"]`
      )
    ).not.toBeNull()
    await fireEvent.pointerLeave(gpt5Card)
    expect(overviewRegion.querySelector('.eval-pareto-crosshair')).toBeNull()

    // Spread of $12.5 / $0.25 = 50 >= 5 auto-defaults X scale to Log ("Cost (USD) · log") and switches to Linear inside the same popover.
    expect(screen.queryByRole('group', { name: 'X-axis scale' })).toBeNull()
    const logXTrigger = screen.getByRole('button', {
      name: 'Cost (USD) · log filter',
    })
    expect(logXTrigger).toHaveTextContent('Cost (USD) · log')
    await fireEvent.click(logXTrigger)
    const xMenu = screen.getByRole('group', {
      name: 'Cost (USD) · log options',
    })
    const scaleGroup = within(xMenu).getByRole('group', { name: 'Scale' })
    expect(
      within(scaleGroup).getByRole('button', { name: 'Log' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(scaleGroup).getByRole('button', { name: 'Linear' })
    ).toHaveAttribute('aria-pressed', 'false')
    await fireEvent.click(
      within(scaleGroup).getByRole('button', { name: 'Linear' })
    )
    const linearXTrigger = screen.getByRole('button', {
      name: 'Cost (USD) filter',
    })
    expect(linearXTrigger).toHaveTextContent('Cost (USD)')

    // Y-axis and X-axis ChartAxisControls expose aria-description help, second-line hints, and axis switching without nested buttons.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Pass^k (%) filter' })
    )
    const yOptions = screen.getByRole('group', { name: 'Pass^k (%) options' })
    const passPowKChoice = within(yOptions).getByRole('button', {
      name: /Pass\^k/,
    })
    const passAt1Choice = within(yOptions).getByRole('button', {
      name: /Pass@1/,
    })
    expect(passPowKChoice).toHaveAccessibleDescription(
      EVAL_OVERVIEW_METRIC_HELP.passPowK
    )
    expect(passAt1Choice).toHaveAccessibleDescription(
      EVAL_OVERVIEW_METRIC_HELP.passAt1
    )
    expect(within(passPowKChoice).getByText('All repeats pass')).toBeVisible()
    expect(passPowKChoice.querySelector('button')).toBeNull()
    expect(
      within(yOptions).queryByRole('button', { name: /Explain / })
    ).toBeNull()
    await fireEvent.click(passAt1Choice)
    expect(
      screen.getByRole('button', { name: 'Pass@1 (%) filter' })
    ).toBeVisible()

    await fireEvent.click(linearXTrigger)
    const xMenuCost = screen.getByRole('group', { name: 'Cost (USD) options' })
    expect(
      within(xMenuCost).getByRole('button', { name: 'Cost (USD)' })
    ).toBeVisible()
    expect(
      within(xMenuCost).getByRole('button', { name: 'Tokens' })
    ).toBeVisible()
    expect(
      within(xMenuCost).getByRole('button', { name: 'Duration' })
    ).toBeVisible()

    // Switching X-axis to Tokens formats token ticks and preserves independent scale mode.
    await fireEvent.click(
      within(xMenuCost).getByRole('button', { name: 'Tokens' })
    )
    const tokensTrigger = screen.getByRole('button', { name: 'Tokens filter' })
    expect(tokensTrigger).toHaveTextContent('Tokens')
    await fireEvent.click(tokensTrigger)
    await fireEvent.click(
      within(screen.getByRole('group', { name: 'Tokens options' })).getByRole(
        'button',
        { name: 'Duration' }
      )
    )
    expect(
      screen.getByRole('button', { name: 'Duration (m) filter' })
    ).toBeVisible()

    // Plain dot click in Single-Run opens that run in EvalRunTree and draws the active outer ring on that dot.
    const dotClaude = document.querySelector(
      `[data-scatter-run-id="${claudeOverviewRun.id}"]`
    ) as Element
    expect(dotClaude).not.toBeNull()
    await fireEvent.click(dotClaude)
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/evals/${claudeOverviewRun.id}`)
      expect(dotClaude).toHaveAttribute('data-active', 'true')
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__active-ring')
      ).toHaveLength(1)
      expect(
        overviewRegion.querySelector(
          `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${claudeOverviewRun.id}"]`
        )
      ).not.toBeNull()
    })
    expect(
      screen.getByRole('region', { name: 'Dataset overview' })
    ).toBeVisible()

    // Shift+clicking a non-active dot in Single-Run jumps straight into Compare with Overview open and Pass^k/Pass@1 columns visible.
    const dotGpt5 = document.querySelector(
      `[data-scatter-run-id="${gpt5OverviewRun.id}"]`
    ) as Element
    await fireEvent.click(dotGpt5, { shiftKey: true })
    expect(document.body.textContent).not.toMatch(/\bruns? staged\b/i)

    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })
    expect(screen.getByRole('button', { name: 'Overview' })).toHaveAttribute(
      'aria-pressed',
      'true'
    )
    const compareRegionHeader = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    const scatterExitPill = within(compareRegionHeader).getByRole('button', {
      name: /^Exit compare mode/,
    })
    expect(scatterExitPill).toHaveTextContent('2 runs')
    const drawerClearCompare = within(drawerSide).getByRole('button', {
      name: 'Clear comparison',
    })
    expect(drawerClearCompare).toBeVisible()
    expect(drawerClearCompare).toHaveTextContent('Clear')
    const compareGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const compareHeaders = within(compareGrid)
      .getAllByRole('columnheader')
      .map(el => el.textContent?.replace(/[↑↓]/g, '').trim())
    expect(compareHeaders).toContain('Cost · USD')
    expect(compareHeaders).not.toContain('Pass^k')
    expect(compareHeaders).not.toContain('Pass@1')

    // Base picker lives in Compare Tree's PaneHeader (not Overview or Detail), while non-compared dots stay dimmed.
    const dotHaiku = document.querySelector(
      `[data-scatter-run-id="${cheapRun.id}"]`
    ) as Element
    expect(dotHaiku).toHaveAttribute('data-dimmed', 'true')
    expect(dotHaiku).not.toHaveAttribute('data-active')
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Base / })
    ).toBeNull()

    const compareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    expect(
      within(compareDetails).queryByRole('button', { name: /^Base / })
    ).toBeNull()

    const compareHeader = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    const treeBaseBtn = within(compareHeader).getByRole('button', {
      name: `Base ${claudeOverviewRun.name}`,
    })
    expect(treeBaseBtn).toBeVisible()
    expect(
      overviewRegion.querySelector(
        `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${claudeOverviewRun.id}"]`
      )
    ).not.toBeNull()
    await fireEvent.click(treeBaseBtn)
    const treeBaseMenu = screen.getByRole('group', {
      name: 'Base run options',
    })
    await fireEvent.click(
      within(treeBaseMenu).getByRole('button', {
        name: gpt5OverviewRun.name,
      })
    )
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/evals/${gpt5OverviewRun.id}`)
      expect(
        within(compareHeader).getByRole('button', {
          name: `Base ${gpt5OverviewRun.name}`,
        })
      ).toBeVisible()
      expect(
        overviewRegion.querySelector(
          `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${gpt5OverviewRun.id}"]`
        )
      ).not.toBeNull()
    })

    // Shift+clicking an uncompared dot in Compare mode adds that run to the comparison.
    await fireEvent.click(dotHaiku, { shiftKey: true })
    await waitFor(() => {
      expect(dotHaiku).toHaveAttribute('data-active', 'true')
      expect(scatterExitPill).toHaveTextContent('3 runs')
      expect(getEvalRun).toHaveBeenCalledWith(
        cheapRun.id,
        expect.any(AbortSignal)
      )
    })

    // Plain clicking a compared dot focuses that run in Compare Detail without exiting compare or changing Base.
    await fireEvent.click(dotHaiku)
    await waitFor(() => {
      const graderGroup = within(compareDetails).getByRole('group', {
        name: 'reward comparison',
      })
      expect(within(graderGroup).getByText(cheapRun.name)).toBeVisible()
      expect(within(graderGroup).getByText(gpt5OverviewRun.name)).toBeVisible()
    })
    expect(window.location.pathname).toBe(`/evals/${gpt5OverviewRun.id}`)
    expect(scatterExitPill).toHaveTextContent('3 runs')

    // Shift+clicking a compared dot removes it back out of Compare.
    await fireEvent.click(dotHaiku, { shiftKey: true })
    await waitFor(() => {
      expect(dotHaiku).not.toHaveAttribute('data-active')
      expect(scatterExitPill).toHaveTextContent('2 runs')
    })

    // Plain clicking an uncompared dot in Compare mode exits compare cleanly and opens that single run.
    await fireEvent.click(dotHaiku)
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/evals/${cheapRun.id}`)
      expect(window.location.search).not.toContain('compare=')
      expect(
        screen.queryByRole('region', { name: 'Evaluation comparison' })
      ).not.toBeInTheDocument()
      expect(dotHaiku).toHaveAttribute('data-active', 'true')
      expect(
        within(drawerSide).queryByRole('button', { name: 'Clear comparison' })
      ).toBeNull()
    })

    // Open Claude and Shift+click GPT-5 to re-enter Compare, then verify Clear comparison exits cleanly.
    await fireEvent.click(dotClaude)
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/evals/${claudeOverviewRun.id}`)
    })
    await fireEvent.click(dotGpt5, { shiftKey: true })
    await waitFor(() => {
      expect(
        within(drawerSide).getByRole('button', { name: 'Clear comparison' })
      ).toBeVisible()
    })
    await fireEvent.click(
      within(drawerSide).getByRole('button', { name: 'Clear comparison' })
    )
    await waitFor(() => {
      expect(
        screen.queryByRole('region', { name: 'Evaluation comparison' })
      ).not.toBeInTheDocument()
      expect(
        within(drawerSide).queryByRole('button', { name: 'Clear comparison' })
      ).toBeNull()
      expect(
        within(drawerSide).queryAllByRole('checkbox', { checked: true })
      ).toHaveLength(0)
      expect(within(claudeCard).queryByRole('checkbox')).toBeNull()
    })
    expect(getEvalDatasetOverview).toHaveBeenCalledTimes(1)

    view.unmount()
  })

  it('auto-defaults Pareto X-axis to Tokens when loaded runs lack cost', async () => {
    setTestUrl('/evals')
    const [gpt5] = makeSummaryRuns()
    const runLowTok: EvalRunSummary = {
      ...gpt5,
      id: 'run-tok-low',
      name: 'small-model',
      repeatCount: 1,
      minRepeats: 1,
      maxRepeats: 1,
      repeatScope: 'uniform',
      cost: null,
      costCurrency: null,
      totalTokens: 1_200n,
      passPowK: 0.4,
      passAt1: 0.4,
    }
    const runMidTok: EvalRunSummary = {
      ...gpt5,
      id: 'run-tok-mid',
      name: 'mid-model',
      repeatCount: 1,
      minRepeats: 1,
      maxRepeats: 1,
      repeatScope: 'uniform',
      startTime: 1_700_000_080_000_000_000n,
      cost: null,
      costCurrency: null,
      totalTokens: 12_000n,
      passPowK: 0.65,
      passAt1: 0.65,
    }
    const runHighTok: EvalRunSummary = {
      ...gpt5,
      id: 'run-tok-high',
      name: 'large-model',
      repeatCount: 1,
      minRepeats: 1,
      maxRepeats: 1,
      repeatScope: 'uniform',
      startTime: 1_700_000_050_000_000_000n,
      cost: null,
      costCurrency: null,
      totalTokens: 1_500_000n,
      passPowK: 0.8,
      passAt1: 0.8,
    }
    const baseDetail = {
      ...makeGpt5Detail(),
      cost: null,
      costCurrency: null,
    }
    listEvalRuns.mockResolvedValue([runLowTok, runMidTok, runHighTok])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView({
        ...baseDetail,
        id,
        name:
          id === runHighTok.id
            ? 'large-model'
            : id === runMidTok.id
              ? 'mid-model'
              : 'small-model',
      })
    )

    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 3,
        modelCount: 3,
        distinctCaseCount: 2,
        totalResultCount: 6,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 1,
        storedCostRunCount: 0,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: 0.617,
        meanPassPowK: 0.617,
        meanPassAtK: 0.617,
        medianRunCost: null,
        costCurrency: null,
        medianRunDuration: 90_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace, {})
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'small-model test cases' })
      ).toBeVisible()
    })

    // Overview starts open automatically on load by default.
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Dataset overview' })
      ).toBeVisible()
    })

    // No run has cost, while token spread 1,500,000 / 12,000 = 125 >= 5 auto-defaults X-axis to Tokens · log.
    // Single-repeat runs (k = 1) keep the Pareto Y-axis static as Pass rate (%) with interactive family legend + footer.
    const overviewRegion = screen.getByRole('region', {
      name: 'Dataset overview',
    })
    const staticYLabel = within(overviewRegion).getByText('Pass rate (%)')
    expect(staticYLabel).toHaveClass('chart-axis-control__static')
    expect(
      within(overviewRegion).queryByRole('button', { name: /Pass/ })
    ).toBeNull()
    await waitFor(() => {
      expect(
        within(overviewRegion).getByRole('button', {
          name: /^GPT \[3\]$/,
        })
      ).toBeVisible()
      expect(
        overviewRegion.querySelector('.eval-overview-legend__footer')
      ).toBeNull()
    })
    expect(overviewRegion).not.toHaveTextContent('Pass^k')
    expect(overviewRegion).not.toHaveTextContent('Pass@1')

    const tokensTrigger = screen.getByRole('button', {
      name: 'Tokens · log filter',
    })
    expect(tokensTrigger).toHaveTextContent('Tokens · log')
    expect(document.querySelectorAll('.eval-pareto-dot__hit')).toHaveLength(3)

    view.unmount()
  })

  it('filters Single-Run repeat trials by Failing tools and Error patterns, preserves pass ratios, resolves zero-hydration focus, injects drawer search clauses, and ignores stale facet responses across run switches', async () => {
    setTestUrl('/evals/run-gpt5')
    const baseDetail = makeGpt5Detail()
    const [gpt5Summary, claudeSummary] = makeSummaryRuns()
    const repeatCase: EvalCase = {
      ...baseDetail.cases[0]!,
      id: 'case-repeats',
      sourceCaseID: 'repeat-timeout',
      name: 'repeat-timeout-case',
      hasError: true,
      toolCallCount: 4,
      hasToolError: true,
      results: [
        {
          ...baseDetail.cases[0]!.results[0]!,
          id: 'res-pass',
          repeatIndex: 0,
          ordinal: 0,
          hasError: false,
          hasToolError: false,
          toolCallCount: 1,
          grades: [
            {
              ...baseDetail.cases[0]!.results[0]!.grades[0]!,
              id: 'gp-1',
              passed: true,
              score: 1,
            },
          ],
          steps: [
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-pass-1',
              ordinal: 0,
              kind: 'tool',
              name: 'grafana_query_prometheus',
              hasError: false,
              errorMessage: null,
              errorPatternKey: null,
              input: null,
              output: null,
              extras: null,
              payloadsLoaded: false,
            },
          ],
        },
        {
          ...baseDetail.cases[0]!.results[0]!,
          id: 'res-fail',
          repeatIndex: 1,
          ordinal: 1,
          hasError: true,
          hasToolError: true,
          toolCallCount: 2,
          grades: [
            {
              ...baseDetail.cases[0]!.results[0]!.grades[0]!,
              id: 'gf-1',
              passed: false,
              score: 0,
            },
          ],
          steps: [
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-other-fail',
              ordinal: 0,
              kind: 'tool',
              name: 'loki_query',
              hasError: true,
              errorMessage: 'rate limit 429',
              errorPatternKey: 'pat-429',
              traceId: null,
              spanId: null,
              input: null,
              output: null,
              extras: null,
              payloadsLoaded: false,
            },
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-target-step',
              ordinal: 1,
              kind: 'tool',
              name: 'grafana_query_prometheus',
              hasError: true,
              errorMessage: 'timeout after 5000ms',
              errorPatternKey: 'pat-timeout',
              traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanId: '1111111111111111',
              input: null,
              output: null,
              extras: null,
              payloadsLoaded: false,
            },
          ],
        },
      ],
    }

    const secondCase: EvalCase = {
      ...baseDetail.cases[1]!,
      id: 'case-second',
      sourceCaseID: 'second-case',
      name: 'loki-only-failure',
      hasError: true,
      toolCallCount: 1,
      hasToolError: true,
      results: [
        {
          ...baseDetail.cases[1]!.results[0]!,
          id: 'res-sec',
          caseID: 'case-second',
          hasError: true,
          hasToolError: true,
          steps: [
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-sec-1',
              ordinal: 0,
              kind: 'tool',
              name: 'loki_query',
              hasError: true,
              errorMessage: 'rate limit 429',
              errorPatternKey: 'pat-429',
            },
          ],
        },
      ],
    }

    const fullRun: EvalRunDetail = {
      ...baseDetail,
      cases: [repeatCase, secondCase],
    }
    const strippedRun = stripRunToView(fullRun)
    const claudeDetail: EvalRunDetail = {
      ...fullRun,
      id: claudeSummary!.id,
      name: claudeSummary!.name,
      model: claudeSummary!.model,
      cases: [
        {
          ...secondCase,
          id: 'claude-c1',
          results: secondCase.results.map(r => ({ ...r, caseID: 'claude-c1' })),
        },
      ],
    }

    const runFacets: EvalStepErrorFacets = {
      totalFailingSteps: 3,
      totalAffectedCases: 2,
      toolFacets: [
        {
          kind: 'tool',
          name: 'grafana_query_prometheus',
          rawName: 'grafana_query_prometheus',
          stepCount: 2,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 1,
          sampleTraceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          sampleSpanId: '1111111111111111',
        },
        {
          kind: 'tool',
          name: 'loki_query',
          rawName: 'loki_query',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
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
          tracedStepCount: 1,
          sampleTraceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          sampleSpanId: '1111111111111111',
        },
        {
          patternKey: 'pat-429',
          displayPattern: 'rate limit 429',
          normalizedPattern: 'rate limit 429',
          sampleMessage: 'rate limit 429',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      matches: [
        {
          runID: 'run-gpt5',
          caseID: 'case-repeats',
          compareKey: 'repeat-timeout',
          resultID: 'res-fail',
          stepKind: 'tool',
          stepName: 'grafana_query_prometheus',
          patternKey: 'pat-timeout',
          hitCount: 1,
          firstStepID: 's-target-step',
          firstStepOrder: 1,
          firstTraceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
          firstSpanId: '1111111111111111',
        },
        {
          runID: 'run-gpt5',
          caseID: 'case-repeats',
          compareKey: 'repeat-timeout',
          resultID: 'res-fail',
          stepKind: 'tool',
          stepName: 'loki_query',
          patternKey: 'pat-429',
          hitCount: 1,
          firstStepID: 's-other-fail',
          firstStepOrder: 0,
          firstTraceId: null,
          firstSpanId: null,
        },
        {
          runID: 'run-gpt5',
          caseID: 'case-second',
          compareKey: 'second-case',
          resultID: 'res-sec',
          stepKind: 'tool',
          stepName: 'loki_query',
          patternKey: 'pat-429',
          hitCount: 1,
          firstStepID: 's-sec-1',
          firstStepOrder: 0,
          firstTraceId: null,
          firstSpanId: null,
        },
      ],
    }

    const claudeFacets: EvalStepErrorFacets = {
      totalFailingSteps: 1,
      totalAffectedCases: 1,
      toolFacets: [
        {
          kind: 'tool',
          name: 'claude_unique_tool',
          rawName: 'claude_unique_tool',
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
      matches: [],
    }

    type PendingFacetsHolder = {
      resolve: ((value: EvalStepErrorFacets) => void) | null
    }
    const pendingFacets: PendingFacetsHolder = { resolve: null }

    listEvalRuns.mockResolvedValue([gpt5Summary!, claudeSummary!])
    getEvalRun.mockImplementation(async (runID: string) =>
      runID === 'run-gpt5' ? strippedRun : stripRunToView(claudeDetail)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([fullRun, claudeDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) => {
        const detail = buildStepDetailFromRuns(
          [fullRun, claudeDetail],
          runID,
          stepID
        )
        return {
          ...detail,
          step: {
            ...detail.step,
            payloadsLoaded: true,
            input: { kind: 'string', value: 'rate(http_requests_total[5m])' },
            output: { kind: 'string', value: 'timeout after 5000ms' },
          },
        }
      }
    )
    getEvalStepErrorFacets.mockImplementation(async (options = {}) => {
      if (options.runIDs?.includes('run-gpt5')) return runFacets
      if (options.runIDs?.includes(claudeSummary!.id)) {
        return new Promise<EvalStepErrorFacets>(resolve => {
          pendingFacets.resolve = resolve
        })
      }
      return runFacets
    })

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Left drawer Filters popover renders Failing tools and Error patterns with inline [caseCount]
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const drawerPopover = screen.getByRole('group', { name: 'Filters options' })
    const drawerToolBtn = within(drawerPopover).getByRole('button', {
      name: 'Failing tool grafana_query_prometheus [1]',
    })
    expect(drawerToolBtn.textContent).not.toMatch(/\bhit/)
    const drawerPatternBtn = within(drawerPopover).getByRole('button', {
      name: 'Error pattern timeout after <dur> [1]',
    })
    await fireEvent.click(drawerToolBtn)
    await fireEvent.click(drawerPatternBtn)
    await fireEvent.click(
      within(drawerPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(listEvalRuns).toHaveBeenLastCalledWith(
        expect.objectContaining({
          query: expect.objectContaining({
            type: 'group',
          }),
        }),
        expect.anything()
      )
    })

    // Clear drawer filters immediately before testing Single-Run Case filter + zero-hydration focus
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [2]' }))
    await fireEvent.click(
      within(drawerPopover).getByRole('button', { name: 'Clear filters' })
    )

    getEvalCase.mockClear()
    getEvalStep.mockClear()

    // Filter Single-Run tree live by Failing tools: grafana_query_prometheus (zero Apply button)
    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))
    const caseFilterPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    expect(
      within(caseFilterPopover).queryByRole('button', { name: 'Apply' })
    ).toBeNull()
    const treeToolBtn = within(caseFilterPopover).getByRole('button', {
      name: 'Failing tool grafana_query_prometheus [1]',
    })
    expect(treeToolBtn).toHaveAttribute(
      'title',
      'grafana_query_prometheus · 2 hits across 1 trial in 1 case'
    )
    expect(treeToolBtn.textContent).not.toMatch(/\bhit/)
    await fireEvent.click(treeToolBtn)
    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })

    await waitFor(() => {
      // Filtered to repeatCase only without tfoot or header case-count badge
      expect(
        grid.querySelector('tr[data-eval-row-id="case:case-second"]')
      ).toBeNull()
      expect(
        within(grid).queryByRole('row', { name: 'Totals for shown test cases' })
      ).toBeNull()
      expect(
        within(
          screen.getByRole('region', { name: 'Evaluation results' })
        ).queryByLabelText(/test cases/i)
      ).toBeNull()
      // Automatically expands res-fail and selects s-target-step while preserving truthful case pass ratio (1/2 pass)
      const caseRow = grid.querySelector(
        'tr[data-eval-row-id="case:case-repeats"]'
      ) as HTMLElement
      expect(caseRow.textContent).toContain('1/2 pass')
      const repeatRow = grid.querySelector(
        'tr[data-eval-row-id="case:case-repeats:rep:res-fail"]'
      )
      expect(repeatRow).toHaveAttribute('aria-expanded', 'true')
      const targetStepRow = grid.querySelector(
        'tr[data-eval-row-id="case:case-repeats:rep:res-fail:step:s-target-step"]'
      )
      expect(targetStepRow).toHaveAttribute('aria-selected', 'true')
    })

    // Filter focus expands res-fail, selects s-target-step 1-to-1, hydrates ONLY s-target-step, and displays its Step detail.
    await waitFor(() => {
      const details = screen.getByRole('region', { name: 'Evaluation details' })
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 2 (Trial 2)')
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        's-target-step',
        expect.any(AbortSignal)
      )
      expect(getEvalStep).not.toHaveBeenCalledWith(
        'run-gpt5',
        's-other-fail',
        expect.anything()
      )
      expect(screen.getByText('rate(http_requests_total[5m])')).toBeVisible()
      expect(
        screen.getAllByText('timeout after 5000ms').length
      ).toBeGreaterThan(0)
    })

    // Verify search bar autocomplete fields include Slice 2 fields
    const searchEditorEl = document.querySelector('[aria-label="Search evals"]')
    expect(searchEditorEl).not.toBeNull()

    // Switch rapidly to o3-mini run while its facets request is pending, then switch back to gpt5
    const drawerPanel = document.getElementById('signal-drawer-panel')!
    await fireEvent.click(within(drawerPanel).getByText('o3-mini leaderboard'))
    await waitFor(() => {
      expect(getEvalStepErrorFacets).toHaveBeenCalledWith(
        expect.objectContaining({ runIDs: [claudeSummary!.id] }),
        expect.anything()
      )
    })
    await fireEvent.click(
      within(drawerPanel).getByText('gpt-5 + desktop-viewer')
    )
    // Resolving superseded claudeFacets must not replace gpt5 facets
    pendingFacets.resolve?.(claudeFacets)
    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))
    const afterSwitchPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    expect(
      within(afterSwitchPopover).queryByRole('button', {
        name: /claude_unique_tool/,
      })
    ).toBeNull()
    expect(
      within(afterSwitchPopover).getByRole('button', {
        name: /grafana_query_prometheus/,
      })
    ).toBeVisible()

    view.unmount()
  })

  it('emits normalizedPattern without 88-char collision and emits step.kind for nameless failing model steps in drawer Filters', async () => {
    setTestUrl('/evals/run-gpt5')
    const baseDetail = makeGpt5Detail()
    const [gpt5Summary] = makeSummaryRuns()
    const prefix87 = 'p'.repeat(87)
    const normalizedA = `${prefix87} tail-alpha-95`
    const normalizedB = `${prefix87} tail-beta-95`
    const longFacets: EvalStepErrorFacets = {
      totalFailingSteps: 4,
      totalAffectedCases: 3,
      toolFacets: [
        {
          kind: 'model',
          name: 'model',
          rawName: 'model',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
        {
          kind: 'model',
          name: 'model',
          rawName: null,
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      errorPatterns: [
        {
          patternKey: 'pat-a',
          displayPattern: `${prefix87}…`,
          normalizedPattern: normalizedA,
          sampleMessage: normalizedA,
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
        {
          patternKey: 'pat-b',
          displayPattern: `${prefix87}…`,
          normalizedPattern: normalizedB,
          sampleMessage: normalizedB,
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      matches: [],
    }

    listEvalRuns.mockResolvedValue([gpt5Summary!])
    getEvalRun.mockResolvedValue(stripRunToView(baseDetail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], id: string) =>
        buildCaseDetailFromRuns([baseDetail], runIDs, id)
    )
    getEvalStepErrorFacets.mockResolvedValue(longFacets)

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const drawerPopover = screen.getByRole('group', { name: 'Filters options' })
    const patternA = within(drawerPopover).getByRole('button', {
      name: `Error pattern ${prefix87}… [2]`,
    })
    const patternB = within(drawerPopover).getByRole('button', {
      name: `Error pattern ${prefix87}… [1]`,
    })
    const explicitModel = within(drawerPopover).getByRole('button', {
      name: 'Failing tool model [2]',
    })
    const namelessModel = within(drawerPopover).getByRole('button', {
      name: 'Failing tool model [1]',
    })
    expect(namelessModel).toHaveAttribute(
      'title',
      'model (step kind) · 1 hit across 1 trial in 1 case'
    )

    // Clicking pattern [2] selects ONLY normalizedA, never colliding with sibling [1].
    await fireEvent.click(patternA)
    await fireEvent.click(namelessModel)
    expect(patternA).toHaveAttribute('aria-pressed', 'true')
    expect(patternB).toHaveAttribute('aria-pressed', 'false')
    expect(namelessModel).toHaveAttribute('aria-pressed', 'true')
    expect(explicitModel).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(
      within(drawerPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      const scopedCall = getEvalStepErrorFacets.mock.calls.find(
        ([opts]) => opts?.runIDs?.includes('run-gpt5') && Boolean(opts.query)
      )
      expect(scopedCall).toBeDefined()
      const serialized = JSON.stringify(scopedCall?.[0]?.query)
      expect(serialized).toContain('"name":"step.kind"')
      expect(serialized).toContain('"value":"model"')
      expect(serialized).toContain('"name":"step.errorPattern"')
      expect(serialized).toContain(normalizedA)
    })

    // Re-open Filters and verify exact roundtrip + explicit "model" OR nameless "model" combination.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [2]' }))
    const reopened = screen.getByRole('group', { name: 'Filters options' })
    expect(
      within(reopened).getByRole('button', {
        name: `Error pattern ${prefix87}… [2]`,
      })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(reopened).getByRole('button', {
        name: `Error pattern ${prefix87}… [1]`,
      })
    ).toHaveAttribute('aria-pressed', 'false')
    const reopenedExplicit = within(reopened).getByRole('button', {
      name: 'Failing tool model [2]',
    })
    const reopenedNameless = within(reopened).getByRole('button', {
      name: 'Failing tool model [1]',
    })
    expect(reopenedNameless).toHaveAttribute('aria-pressed', 'true')
    expect(reopenedExplicit).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(reopenedExplicit)
    expect(reopenedExplicit).toHaveAttribute('aria-pressed', 'true')
    expect(reopenedNameless).toHaveAttribute('aria-pressed', 'true')

    view.unmount()
  })

  it('surfaces quiet inline Retry alerts for failed dataset drawer and tree step error facet loads', async () => {
    setTestUrl('/evals/run-gpt5')
    const [gpt5Summary, cybenchSummary] = makeSummaryRuns()
    const baseGpt5 = makeGpt5Detail()
    const cybenchDetail: EvalRunDetail = {
      ...baseGpt5,
      id: cybenchSummary!.id,
      dataset: cybenchSummary!.dataset,
      name: cybenchSummary!.name,
      model: cybenchSummary!.model,
    }

    const okFacets: EvalStepErrorFacets = {
      totalFailingSteps: 1,
      totalAffectedCases: 1,
      toolFacets: [
        {
          kind: 'tool',
          name: 'loki_query',
          rawName: 'loki_query',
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
      matches: [],
    }

    let failNextDatasetFacets = false
    let failNextTreeFacets = true

    listEvalRuns.mockResolvedValue([gpt5Summary!, cybenchSummary!])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(id === cybenchSummary!.id ? cybenchDetail : baseGpt5)
    )
    getEvalStepErrorFacets.mockImplementation(async (opts = {}) => {
      if (opts.runIDs?.includes('run-gpt5') && failNextTreeFacets) {
        failNextTreeFacets = false
        throw new Error('Tree facets unavailable')
      }
      if (failNextDatasetFacets && opts.datasets?.includes('cybench-summary')) {
        throw new Error('Drawer facets unavailable')
      }
      return okFacets
    })

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Case filter' })).toBeVisible()
    })

    // Switch dataset filter to cybench-summary where dataset facets fail -> verify Retry recovery.
    failNextDatasetFacets = true
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const drawerPopover = screen.getByRole('group', { name: 'Filters options' })
    await fireEvent.click(
      within(drawerPopover).getByRole('button', {
        name: 'Dataset cybench-summary [1]',
      })
    )
    await fireEvent.click(
      within(drawerPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Filters [1]' })).toBeVisible()
    })

    await fireEvent.click(screen.getByRole('button', { name: 'Filters [1]' }))
    const retryPopover = screen.getByRole('group', { name: 'Filters options' })
    expect(
      within(retryPopover).queryByRole('button', { name: /loki_query/ })
    ).toBeNull()
    const drawerAlert = within(retryPopover).getByRole('alert')
    expect(drawerAlert.textContent).toContain(
      'Could not load step error filters.'
    )
    failNextDatasetFacets = false
    await fireEvent.click(
      within(drawerAlert).getByRole('button', { name: 'Retry' })
    )
    await waitFor(() => {
      expect(
        within(retryPopover).getByRole('button', {
          name: 'Failing tool loki_query [1]',
        })
      ).toBeVisible()
    })

    // Clear dataset filter immediately and verify tree facet error + Retry in Case filter popover.
    await fireEvent.click(
      within(retryPopover).getByRole('button', { name: 'Clear filters' })
    )

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Case filter' })).toBeVisible()
    })
    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))
    const caseFilterPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    const treeAlert = within(caseFilterPopover).getByRole('alert')
    expect(treeAlert.textContent).toContain(
      'Could not load step error filters.'
    )
    await fireEvent.click(
      within(treeAlert).getByRole('button', { name: 'Retry' })
    )
    await waitFor(() => {
      expect(
        within(caseFilterPopover).getByRole('button', {
          name: 'Failing tool loki_query [1]',
        })
      ).toBeVisible()
    })

    view.unmount()
  })

  it('emits step focus handoff during keyboard ArrowDown, ArrowUp, Home, and End navigation in EvalRunTree', async () => {
    setTestUrl('/evals/run-gpt5')
    const baseDetail = makeGpt5Detail()
    const [gpt5Summary] = makeSummaryRuns()
    const firstCase: EvalCase = {
      ...baseDetail.cases[0]!,
      id: 'case-one',
      sourceCaseID: 'case-one',
      name: 'first-case',
      hasError: true,
      toolCallCount: 1,
      hasToolError: true,
      results: [
        {
          ...baseDetail.cases[0]!.results[0]!,
          id: 'res-one',
          caseID: 'case-one',
          hasError: true,
          hasToolError: true,
          steps: [
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-one',
              ordinal: 0,
              kind: 'tool',
              name: 'loki_query',
              hasError: true,
              errorMessage: 'rate limit 429',
              errorPatternKey: 'pat-429',
              input: null,
              output: null,
              extras: null,
              payloadsLoaded: false,
            },
          ],
        },
      ],
    }
    const secondCase: EvalCase = {
      ...baseDetail.cases[1]!,
      id: 'case-two',
      sourceCaseID: 'case-two',
      name: 'second-case',
      hasError: true,
      toolCallCount: 1,
      hasToolError: true,
      results: [
        {
          ...baseDetail.cases[1]!.results[0]!,
          id: 'res-two',
          caseID: 'case-two',
          hasError: true,
          hasToolError: true,
          steps: [
            {
              ...baseDetail.cases[0]!.results[0]!.steps[0]!,
              id: 's-two',
              ordinal: 0,
              kind: 'tool',
              name: 'loki_query',
              hasError: true,
              errorMessage: 'rate limit 429',
              errorPatternKey: 'pat-429',
              input: null,
              output: null,
              extras: null,
              payloadsLoaded: false,
            },
          ],
        },
      ],
    }
    const fullRun: EvalRunDetail = {
      ...baseDetail,
      cases: [firstCase, secondCase],
    }
    const treeFacets: EvalStepErrorFacets = {
      totalFailingSteps: 2,
      totalAffectedCases: 2,
      toolFacets: [
        {
          kind: 'tool',
          name: 'loki_query',
          rawName: 'loki_query',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      errorPatterns: [
        {
          patternKey: 'pat-429',
          displayPattern: 'rate limit 429',
          normalizedPattern: 'rate limit 429',
          sampleMessage: 'rate limit 429',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      matches: [
        {
          runID: 'run-gpt5',
          caseID: 'case-one',
          compareKey: 'case-one',
          resultID: 'res-one',
          stepKind: 'tool',
          stepName: 'loki_query',
          patternKey: 'pat-429',
          hitCount: 1,
          firstStepID: 's-one',
          firstStepOrder: 0,
          firstTraceId: null,
          firstSpanId: null,
        },
        {
          runID: 'run-gpt5',
          caseID: 'case-two',
          compareKey: 'case-two',
          resultID: 'res-two',
          stepKind: 'tool',
          stepName: 'loki_query',
          patternKey: 'pat-429',
          hitCount: 1,
          firstStepID: 's-two',
          firstStepOrder: 0,
          firstTraceId: null,
          firstSpanId: null,
        },
      ],
    }

    listEvalRuns.mockResolvedValue([gpt5Summary!])
    getEvalRun.mockResolvedValue(stripRunToView(fullRun))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], id: string) =>
        buildCaseDetailFromRuns([fullRun], runIDs, id)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) => {
        const detail = buildStepDetailFromRuns([fullRun], runID, stepID)
        return {
          ...detail,
          step: {
            ...detail.step,
            payloadsLoaded: true,
            input: {
              kind: 'string',
              value:
                stepID === 's-one' ? 'keyboard-step-one' : 'keyboard-step-two',
            },
          },
        }
      }
    )
    getEvalStepErrorFacets.mockResolvedValue(treeFacets)

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Case filter' })).toBeVisible()
    })

    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))
    const popover = screen.getByRole('group', { name: 'Case filter options' })
    expect(within(popover).queryByRole('button', { name: 'Apply' })).toBeNull()
    await fireEvent.click(
      within(popover).getByRole('button', {
        name: 'Failing tool loki_query [2]',
      })
    )

    await waitFor(() => {
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        's-one',
        expect.anything()
      )
      expect(screen.getByText(/keyboard-step-one/)).toBeVisible()
    })

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const firstRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-one"]'
    )!
    const firstStepRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-one:step:s-one"]'
    )!
    const secondRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-two"]'
    )!
    expect(firstStepRow).toHaveAttribute('aria-selected', 'true')

    // ArrowDown moves to secondRow and auto-folds case-one while ArrowUp returns to firstRow.
    firstStepRow.focus()
    await fireEvent.keyDown(firstStepRow, { key: 'ArrowDown' })
    expect(secondRow).toHaveAttribute('aria-selected', 'true')
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-one:step:s-one"]')
    ).toBeNull()

    await fireEvent.keyDown(secondRow, { key: 'ArrowUp' })
    await waitFor(() => {
      expect(firstRow).toHaveAttribute('aria-selected', 'true')
    })

    // Expanding case-two auto-folds case-one and continues ArrowDown / Home / End / ArrowUp navigation across the newly open case.
    await fireEvent.click(
      within(secondRow).getByRole('button', {
        name: 'Expand second-case, 1 step',
      })
    )
    const secondStepRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-two:step:s-two"]'
    )!
    expect(secondStepRow).not.toBeNull()
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-one:step:s-one"]')
    ).toBeNull()
    getEvalStep.mockClear()

    secondRow.focus()
    await fireEvent.keyDown(secondRow, { key: 'ArrowDown' })
    await waitFor(() => {
      expect(secondStepRow).toHaveAttribute('aria-selected', 'true')
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-gpt5',
        's-two',
        expect.anything()
      )
      expect(screen.getByText(/keyboard-step-two/)).toBeVisible()
    })

    // ArrowUp returns to secondRow while End reaches secondStepRow and Home returns to firstRow to auto-fold case-two.
    await fireEvent.keyDown(secondStepRow, { key: 'ArrowUp' })
    expect(secondRow).toHaveAttribute('aria-selected', 'true')

    await fireEvent.keyDown(secondRow, { key: 'End' })
    await waitFor(() => {
      expect(secondStepRow).toHaveAttribute('aria-selected', 'true')
      expect(screen.getByText(/keyboard-step-two/)).toBeVisible()
    })

    await fireEvent.keyDown(secondStepRow, { key: 'Home' })
    await waitFor(() => {
      expect(firstRow).toHaveAttribute('aria-selected', 'true')
    })
    expect(
      grid.querySelector('tr[data-eval-row-id="case:case-two:step:s-two"]')
    ).toBeNull()

    view.unmount()
  })

  it('constrains EvalRunTree width to viewport, expands fillColumn Steps cleanly, and keeps Test case pinned when adding optional columns', async () => {
    const desc = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'clientWidth'
    )
    Object.defineProperty(HTMLElement.prototype, 'clientWidth', {
      configurable: true,
      get: () => 960,
    })
    localStorage.setItem(
      'eval-run-tree:widths:v15',
      JSON.stringify({ case: 920, steps: 240 })
    )
    try {
      const detail = makeGpt5Detail()
      renderWithContexts(EvalRunTree, {
        run: detail,
        selectedRowID: 'case:case-checkout',
      })

      const grid = screen.getByRole('treegrid', {
        name: 'gpt-5 + desktop-viewer test cases',
      })
      const initialWidth = Number.parseFloat(
        (grid as HTMLElement).style.width || '0'
      )
      expect(initialWidth).toBe(960)
      const initialCols = grid.querySelectorAll<HTMLElement>('colgroup col')
      const initialCaseWidth = Number.parseFloat(
        initialCols[0]?.style.width || '0'
      )
      const stepsWidth = Number.parseFloat(initialCols[1]?.style.width || '0')
      expect(stepsWidth).toBe(220)

      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))
      const picker = screen.getByRole('group', { name: 'Tree columns' })
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Tokens' })
      )
      await fireEvent.click(
        within(picker).getByRole('checkbox', { name: 'run fields: Cost' })
      )
      await fireEvent.click(screen.getByRole('button', { name: 'Columns' }))

      const updatedWidth = Number.parseFloat(
        (grid as HTMLElement).style.width || '0'
      )
      const updatedCaseWidth = Number.parseFloat(
        grid.querySelector<HTMLElement>('colgroup col')?.style.width || '0'
      )
      expect(updatedWidth).toBe(960)
      expect(updatedCaseWidth).toBeLessThan(initialCaseWidth)
      expect(
        grid.querySelector('thead th.eval-run-tree__first-head')
      ).toHaveClass('table-cell--pinned')
      expect(
        grid.querySelector('tbody td.eval-run-tree__tree-cell')
      ).toHaveClass('table-cell--pinned')
    } finally {
      if (desc) {
        Object.defineProperty(HTMLElement.prototype, 'clientWidth', desc)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'clientWidth')
      }
      localStorage.removeItem('eval-run-tree:widths:v9')
      localStorage.removeItem('eval-run-tree:widths:v10')
      localStorage.removeItem('eval-run-tree:widths:v11')
      localStorage.removeItem('eval-run-tree:widths:v12')
      localStorage.removeItem('eval-run-tree:widths:v13')
      localStorage.removeItem('eval-run-tree:widths:v14')
      localStorage.removeItem('eval-run-tree:widths:v15')
    }
  })

  it('supports unified Local tags/Metadata live filtering without Apply, quiet tree/card indicators, optimistic rollback, and noteDraftDirty preservation', async () => {
    setTestUrl('/evals')
    const baseDetail = makeGpt5Detail()
    const detail: EvalRunDetail = {
      ...baseDetail,
      localTags: ['candidate'],
      taggedCaseCount: 1,
      availableLocalTags: [{ tag: 'flaky', count: 1 }],
      storedFacets: [
        { key: 'difficulty', value: 'hard', count: 1 },
        { key: 'category', value: 'networking', count: 1 },
      ],
      localTagFacets: [{ tag: 'flaky', count: 1 }],
      cases: [
        {
          ...baseDetail.cases[0]!,
          localTags: ['flaky'],
          localNote: 'Timeout on upstream retry',
          metadata: {
            kind: 'map',
            value: [
              { key: 'difficulty', value: { kind: 'string', value: 'hard' } },
              {
                key: 'category',
                value: { kind: 'string', value: 'networking' },
              },
            ],
          },
        },
        {
          ...baseDetail.cases[1]!,
          localTags: [],
          localNote: null,
          metadata: {
            kind: 'map',
            value: [
              { key: 'difficulty', value: { kind: 'string', value: 'easy' } },
            ],
          },
        },
        ...baseDetail.cases.slice(2),
      ],
    }

    const baseSummaries = makeSummaryRuns()
    const summaries: EvalRunSummary[] = [
      {
        ...baseSummaries[0]!,
        localTags: ['candidate'],
        taggedCaseCount: 1,
        availableLocalTags: [{ tag: 'flaky', count: 1 }],
      },
      baseSummaries[1]!,
    ]

    listEvalRuns.mockResolvedValue(summaries)
    getEvalRun.mockResolvedValue(stripRunToView(detail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )
    listEvalTags.mockResolvedValue({
      tags: [{ tag: 'flaky', scopeKind: 'case', count: 1, lastUsedAt: 100 }],
    })

    const view = renderWithContexts(EvalsWorkspace)

    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // EvalRunCard displays subtle run-level indicator on annotated run and none on unannotated run.
    const annotatedCard = document.querySelector<HTMLElement>(
      '[data-run-id="run-gpt5"]'
    )!
    expect(annotatedCard).toHaveTextContent('candidate [1 tagged]')
    const unannotatedCard = document.querySelector<HTMLElement>(
      '[data-run-id="run-parquet"]'
    )!
    expect(unannotatedCard).not.toHaveTextContent('tagged')

    // Tree row shows quiet inline local tag indicator without borders.
    const grid = screen.getByRole('treegrid')
    const firstRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-row-id="case:${detail.cases[0]!.id}"]`
    )!
    expect(firstRow).toHaveTextContent('flaky')

    // FilterPopover opens unified sections (Outcomes, Local tags, Metadata) with NO Apply button and instant live-apply.
    await fireEvent.click(screen.getByRole('button', { name: /^Case filter/ }))
    const popover = screen.getByRole('group', { name: 'Case filter options' })
    expect(within(popover).queryByRole('button', { name: 'Apply' })).toBeNull()
    expect(within(popover).getByText('Outcomes')).toBeVisible()
    expect(within(popover).getByText('Local tags')).toBeVisible()
    expect(within(popover).getByText('Metadata')).toBeVisible()

    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Local tag flaky [1]' })
    )
    await waitFor(() => {
      expect(
        grid.querySelector(`tr[data-eval-row-id="case:${detail.cases[1]!.id}"]`)
      ).toBeNull()
    })

    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Clear case filters' })
    )
    await waitFor(() => {
      expect(
        grid.querySelector(`tr[data-eval-row-id="case:${detail.cases[1]!.id}"]`)
      ).not.toBeNull()
    })

    // Optimistic addEvalTag rolls back cleanly and renders FieldErrorMessage on RPC error.
    addEvalTag.mockRejectedValueOnce(
      new JsonRpcError(-32021, 'invalid evaluation tag')
    )
    const detailsTable = screen.getByRole('table', {
      name: 'Local annotations',
    })
    await fireEvent.click(
      within(detailsTable).getByRole('button', { name: 'add tag' })
    )
    const tagInput = within(detailsTable).getByRole('textbox', {
      name: 'Add local tag',
    })
    await fireEvent.input(tagInput, { target: { value: 'will-fail' } })
    await fireEvent.keyDown(tagInput, { key: 'Enter' })

    // Optimistic update applied immediately, then rolled back once rejection settles.
    await waitFor(() => {
      expect(within(detailsTable).getByRole('alert')).toBeVisible()
    })
    expect(within(detailsTable).queryByText('will-fail')).toBeNull()

    // In-progress note edit survives background list/run refreshes via noteDraftDirty.
    const noteInput = within(detailsTable).getByRole('textbox', {
      name: 'Local triage note',
    }) as HTMLTextAreaElement
    await fireEvent.input(noteInput, {
      target: { value: 'Unsaved local draft' },
    })
    await fireEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    await waitFor(() => {
      expect(listEvalRuns).toHaveBeenCalledTimes(2)
    })
    expect(noteInput.value).toBe('Unsaved local draft')

    view.unmount()
  })

  it('caps Compare mode at MAX_COMPARE_RUNS (22) across run cards and scatter dots and re-enables on uncheck', async () => {
    expect(MAX_COMPARE_RUNS).toBe(22)
    setTestUrl('/evals/run-1')
    const baseDetail = makeGpt5Detail()
    const summaries: EvalRunSummary[] = Array.from({ length: 23 }, (_, i) => ({
      ...makeSummaryRuns()[0]!,
      id: `run-${i + 1}`,
      name: `candidate-${i + 1}`,
      model: `model-${i + 1}`,
      cost: 0.1 * (i + 1),
      passPowK: Math.min(1, 0.2 + i * 0.03),
      passAt1: Math.min(1, 0.25 + i * 0.03),
      passAtK: Math.min(1, 0.3 + i * 0.03),
      observedTimestamp: 1_700_000_200_000_000_000n - BigInt(i * 1_000_000),
      startTime: 1_700_000_100_000_000_000n - BigInt(i * 1_000_000),
    }))
    const allIDs = summaries.map(r => r.id)
    const details = new Map<string, EvalRunDetail>(
      summaries.map(s => [
        s.id,
        {
          ...baseDetail,
          ...s,
          comparableRunIDs: allIDs.filter(id => id !== s.id),
        },
      ])
    )

    listEvalRuns.mockResolvedValue(summaries)
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 23,
        modelCount: 23,
        distinctCaseCount: 2,
        totalResultCount: 46,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 23,
        computedCostRunCount: 0,
        storedDurationRunCount: 23,
        computedDurationRunCount: 0,
        meanPassAt1: 0.58,
        meanPassPowK: 0.53,
        meanPassAtK: 0.63,
        medianRunCost: 1.2,
        costCurrency: 'USD',
        medianRunDuration: 198_000_000_000n,
      },
      cases: [],
    })
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(details.get(id) ?? details.get('run-1')!)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([...details.values()], runIDs, caseID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Enter Compare via candidate-2..5 checkboxes, then Shift+click candidate-6..22 via Pareto scatter dots (22 runs total).
    for (let idx = 2; idx <= 5; idx++) {
      await fireEvent.click(
        screen.getByRole('checkbox', { name: `Compare candidate-${idx}` })
      )
      await waitFor(() => {
        expect(
          screen.getByRole('button', { name: /^Exit compare mode/ })
        ).toHaveTextContent(`${idx} runs`)
      })
    }

    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    for (let idx = 6; idx <= 22; idx++) {
      const dot = await waitFor(() => {
        const el = overviewRegion.querySelector(
          `[data-scatter-run-id="run-${idx}"]`
        )
        expect(el).not.toBeNull()
        return el!
      })
      await fireEvent.click(dot, { shiftKey: true })
      await waitFor(() => {
        expect(
          screen.getByRole('button', { name: /^Exit compare mode/ })
        ).toHaveTextContent(`${idx} runs`)
      })
    }

    // Shift+clicking the 23rd dot keeps Compare capped at 22 runs.
    const twentyThirdDot = overviewRegion.querySelector(
      '[data-scatter-run-id="run-23"]'
    )!
    await fireEvent.click(twentyThirdDot, { shiftKey: true })
    expect(
      screen.getByRole('button', { name: /^Exit compare mode/ })
    ).toHaveTextContent('22 runs')

    // Filtering drawer to model-23 exposes the 23rd card disabled with the 22-run cap tooltip.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const filterPopover = screen.getByRole('group', { name: 'Filters options' })
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Model model-23 [1]' })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Apply' })
    )
    const twentyThirdCheckbox = await screen.findByRole('checkbox', {
      name: 'Compare candidate-23',
    })
    expect(twentyThirdCheckbox).toBeDisabled()
    expect(
      twentyThirdCheckbox.closest('.eval-run-card__checkbox')
    ).toHaveAttribute('title', 'Compare limit reached (22 runs)')

    // Clear Filters, uncheck candidate-22 via its Pareto dot to drop to 21 runs, then verify candidate-23 re-enables.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [1]' }))
    await fireEvent.click(
      within(screen.getByRole('group', { name: 'Filters options' })).getByRole(
        'button',
        { name: 'Clear filters' }
      )
    )
    const twentySecondDot = await waitFor(() => {
      const el = overviewRegion.querySelector('[data-scatter-run-id="run-22"]')
      expect(el).not.toBeNull()
      return el!
    })
    await fireEvent.click(twentySecondDot, { shiftKey: true })
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: /^Exit compare mode/ })
      ).toHaveTextContent('21 runs')
    })

    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const filterPopoverAfter = screen.getByRole('group', {
      name: 'Filters options',
    })
    await fireEvent.click(
      within(filterPopoverAfter).getByRole('button', {
        name: 'Model model-23 [1]',
      })
    )
    await fireEvent.click(
      within(filterPopoverAfter).getByRole('button', { name: 'Apply' })
    )
    const twentyThirdEnabled = await screen.findByRole('checkbox', {
      name: 'Compare candidate-23',
    })
    expect(twentyThirdEnabled).not.toBeDisabled()

    view.unmount()
  }, 20000)

  it('omits Tree disclosure header buttons while preserving single-case k=1 expansion and k>1 repeat row disclosure', async () => {
    const baseRun = makeGpt5Detail()
    const makeSingleCase = (
      id: string,
      stepCount: number,
      matched: boolean
    ): EvalCase => ({
      ...baseRun.cases[0]!,
      id,
      sourceCaseID: id,
      name: `case-${id}`,
      matched,
      results: [
        {
          ...baseRun.cases[0]!.results[0]!,
          id: `res-${id}`,
          caseID: id,
          stepCount,
          steps: [],
        },
      ],
    })

    const singleResultRun: EvalRunDetail = {
      ...baseRun,
      cases: [
        makeSingleCase('c-300', 300, true),
        makeSingleCase('c-201', 201, false),
      ],
    }

    const onRequestCaseSteps = vi.fn()
    const onExpandAllSteps = vi.fn()

    const singleView = renderWithContexts(EvalRunTree, {
      run: singleResultRun,
      hasActiveSearch: false,
      onRequestCaseSteps,
      onExpandAllSteps,
    })

    expect(screen.queryByRole('group', { name: 'Tree disclosure' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Expand all' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Collapse all' })).toBeNull()

    // Individual case expansion remains enabled and hydrates that single case.
    const grid = screen.getByRole('treegrid')
    const firstCaseRow = grid.querySelector(
      'tr[data-eval-row-id="case:c-300"]'
    ) as HTMLElement
    await fireEvent.click(
      within(firstCaseRow).getByRole('button', {
        name: 'Expand case-c-300, 300 steps',
      })
    )
    expect(onRequestCaseSteps).toHaveBeenCalledWith(singleResultRun.id, 'c-300')
    singleView.unmount()

    // k>1 repeat run expands into repeat trial rows ONLY on row toggle (never tool steps until a repeat row is expanded).
    const repeatRun: EvalRunDetail = {
      ...baseRun,
      id: 'run-repeat-disclosure',
      repeatCount: 2,
      cases: [
        {
          ...baseRun.cases[1]!,
          id: 'case-rep-disclosure',
          name: 'repeat-disclosure-case',
          results: baseRun.cases[1]!.results.slice(0, 2).map((res, idx) => ({
            ...res,
            id: `rep-d-${idx + 1}`,
            caseID: 'case-rep-disclosure',
            repeatIndex: idx,
            stepCount: 3,
            steps: [],
          })),
        },
      ],
    }

    onExpandAllSteps.mockClear()
    onRequestCaseSteps.mockClear()
    const repeatView = renderWithContexts(EvalRunTree, {
      run: repeatRun,
      hasActiveSearch: false,
      onRequestCaseSteps,
      onExpandAllSteps,
    })

    expect(screen.queryByRole('group', { name: 'Tree disclosure' })).toBeNull()
    const repCaseRow = document.querySelector(
      'tr[data-eval-row-id="case:case-rep-disclosure"]'
    ) as HTMLElement
    await fireEvent.click(
      within(repCaseRow).getByRole('button', {
        name: 'Collapse repeat-disclosure-case, 2 repeats',
      })
    )
    expect(
      document.querySelector(
        'tr[data-eval-row-id="case:case-rep-disclosure:rep:rep-d-1"]'
      )
    ).toBeNull()
    await fireEvent.click(
      within(repCaseRow).getByRole('button', {
        name: 'Expand repeat-disclosure-case, 2 repeats',
      })
    )
    expect(onExpandAllSteps).not.toHaveBeenCalled()
    expect(onRequestCaseSteps).not.toHaveBeenCalled()
    const trial1Row = document.querySelector(
      'tr[data-eval-row-id="case:case-rep-disclosure:rep:rep-d-1"]'
    ) as HTMLElement
    expect(trial1Row).not.toBeNull()
    expect(document.querySelector('tr[data-eval-row-id*=":step:"]')).toBeNull()

    onRequestCaseSteps.mockClear()
    await fireEvent.click(
      within(trial1Row).getByRole('button', { name: 'Expand Trial 1, 3 steps' })
    )
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      repeatRun.id,
      'case-rep-disclosure'
    )

    repeatView.unmount()
  })

  it('filters drawer list and Overview Pareto scatter by Dataset [count], Model, Agent, Source, and Local tags with Apply and Clear', async () => {
    setTestUrl('/evals/r-1')
    const baseSummary = makeSummaryRuns()[0]!
    const run1: EvalRunSummary = {
      ...baseSummary,
      id: 'r-1',
      dataset: 'orca-bench-rca',
      name: 'run-one',
      model: 'gpt-5',
      agent: 'codex-cli',
      source: 'harbor',
      cost: 0.2,
      passPowK: 0.8,
      passAt1: 0.85,
      passAtK: 0.9,
      localTags: ['baseline'],
      localNote: 'Healthy run',
    }
    const run2: EvalRunSummary = {
      ...baseSummary,
      id: 'r-2',
      dataset: 'orca-bench-rca',
      name: 'run-two',
      model: 'claude-sonnet',
      agent: 'claude-code',
      source: 'harbor',
      cost: 0.4,
      passPowK: 0.6,
      passAt1: 0.65,
      passAtK: 0.75,
      localTags: ['flaky'],
      localNote: null,
    }
    const run3: EvalRunSummary = {
      ...baseSummary,
      id: 'r-3',
      dataset: 'orca-bench-rca',
      name: 'run-three',
      model: 'claude-sonnet',
      agent: 'codex-cli',
      source: 'parquet',
      cost: 0.6,
      passPowK: 0.4,
      passAt1: 0.5,
      passAtK: 0.6,
      localTags: [],
      localNote: 'Note only',
    }
    // Add 5 more models (> 6 distinct models) to verify ListFilter search input appears on Model.
    const extraModelRuns: EvalRunSummary[] = Array.from(
      { length: 5 },
      (_, idx) => ({
        ...baseSummary,
        id: `r-extra-${idx}`,
        dataset: 'cybench',
        name: `extra-${idx}`,
        model: `extra-model-${idx}`,
        agent: 'codex-cli',
        source: 'harbor',
        cost: 0.8 + idx * 0.1,
        passPowK: 0.3 + idx * 0.05,
        passAt1: 0.4 + idx * 0.05,
        passAtK: 0.5 + idx * 0.05,
      })
    )

    const allSummaries = [run1, run2, run3, ...extraModelRuns]
    const baseDetail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue(allSummaries)
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 3,
        modelCount: 2,
        distinctCaseCount: 2,
        totalResultCount: 6,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 3,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: 0.67,
        meanPassPowK: 0.6,
        meanPassAtK: 0.75,
        medianRunCost: 0.4,
        costCurrency: 'USD',
        medianRunDuration: 198_000_000_000n,
      },
      cases: [],
    })
    getEvalRun.mockImplementation(async (id: string) => ({
      ...baseDetail,
      ...(allSummaries.find(r => r.id === id) ?? run1),
    }))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([baseDetail], runIDs, caseID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('region', { name: 'Evaluation results' })
      ).toBeVisible()
    })

    // Overview starts open automatically when runs exist so Pareto scatter updates alongside drawer filters.
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    await waitFor(() => {
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(3)
    })

    // Open drawer Filters popover and verify all sections, [count]s, and > 6 Model ListFilter.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const filterPopover = screen.getByRole('group', { name: 'Filters options' })
    expect(
      within(filterPopover).getByRole('button', {
        name: 'Dataset orca-bench-rca [3]',
      })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Dataset cybench [5]' })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Find models' })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', {
        name: 'Model claude-sonnet [2]',
      })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Model gpt-5 [1]' })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', {
        name: 'Agent codex-cli [7]',
      })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Source harbor [7]' })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Source parquet [1]' })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', {
        name: 'Local tag baseline [1]',
      })
    ).toBeVisible()
    expect(
      within(filterPopover).getByRole('button', { name: 'Has note [2]' })
    ).toBeVisible()

    // Select Model: gpt-5 OR claude-sonnet, AND Source: harbor, AND Local tags: has note -> matches only r-1!
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Model gpt-5 [1]' })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', {
        name: 'Model claude-sonnet [2]',
      })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Source harbor [7]' })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Has note [2]' })
    )

    // Draft filters do not apply until Apply is clicked.
    expect(document.querySelectorAll('.eval-run-card')).toHaveLength(8)

    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Filters [4]' })).toBeVisible()
      const cards = [...document.querySelectorAll('.eval-run-card')].map(el =>
        el.getAttribute('data-run-id')
      )
      expect(cards).toEqual(['r-1'])
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(1)
    })

    // Instant Clear clears all run-summary filters and closes popover.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [4]' }))
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Clear filters' })
    )
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Filters' })).toBeVisible()
      expect(document.querySelectorAll('.eval-run-card')).toHaveLength(8)
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(3)
    })

    view.unmount()

    // Single-source runs without models/agents/local annotations omit Model, Agent, Source, and Local tags sections cleanly.
    const minimalRun: EvalRunSummary = {
      ...baseSummary,
      id: 'r-minimal',
      name: 'minimal-run',
      model: null,
      agent: null,
      source: 'harbor',
      localTags: [],
      localNote: null,
    }
    listEvalRuns.mockResolvedValue([minimalRun])
    getEvalRun.mockResolvedValue({ ...baseDetail, ...minimalRun })
    const minimalView = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(screen.getByRole('button', { name: 'Filters' })).toBeVisible()
    })
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const minPopover = screen.getByRole('group', { name: 'Filters options' })
    expect(within(minPopover).queryByText('Model')).toBeNull()
    expect(within(minPopover).queryByText('Agent')).toBeNull()
    expect(within(minPopover).queryByText('Source')).toBeNull()
    expect(within(minPopover).queryByText('Local tags')).toBeNull()
    minimalView.unmount()
  })

  it('supports EvalParetoChart keyboard navigation, Shift+Enter compare activation, and pointer cleanup on unmount', async () => {
    const [baseSummary] = makeSummaryRuns()
    const lowRun: EvalRunSummary = {
      ...baseSummary,
      id: 'pareto-low',
      name: 'low-cost-run',
      cost: 0.1,
      passPowK: 0.4,
      passAt1: 0.5,
      passAtK: 0.6,
      maxRepeats: 3,
      repeatCount: 3,
      repeatScope: 'uniform',
    }
    const midRun: EvalRunSummary = {
      ...baseSummary,
      id: 'pareto-mid',
      name: 'mid-cost-run',
      cost: 0.5,
      passPowK: 0.7,
      passAt1: 0.8,
      passAtK: 0.9,
      maxRepeats: 3,
      repeatCount: 3,
      repeatScope: 'uniform',
      reasoningEffort: 'medium',
    }
    const highRun: EvalRunSummary = {
      ...baseSummary,
      id: 'pareto-high',
      name: 'high-cost-run',
      cost: 1.2,
      passPowK: 0.85,
      passAt1: 0.9,
      passAtK: 0.95,
      maxRepeats: 3,
      repeatCount: 3,
      repeatScope: 'uniform',
      reasoningEffort: null,
    }
    const scatter = buildParetoScatterData({
      runs: [highRun, lowRun, midRun],
      yMetric: 'passPowK',
      xMetric: 'cost',
    })
    const onSelectRun = vi.fn()
    const onStartCompareRun = vi.fn()

    const view = renderWithContexts(EvalParetoChart, {
      scatter,
      yMetric: 'passPowK',
      xMetric: 'cost',
      activeRunID: lowRun.id,
      onChangeYMetric: vi.fn(),
      onChangeXMetric: vi.fn(),
      onSelectRun,
      onStartCompareRun,
    })

    // Hovering a scatter dot displays Reasoning when present and omits it when null.
    await waitFor(() => {
      expect(
        document.querySelector(`[data-scatter-run-id="${midRun.id}"]`)
      ).not.toBeNull()
    })
    const midHit = document.querySelector<Element>(
      `[data-scatter-run-id="${midRun.id}"]`
    )!
    await fireEvent.pointerMove(midHit)
    const midHoverCard = document.querySelector('.chart-hover-card')
    expect(midHoverCard).not.toBeNull()
    expect(midHoverCard).toHaveTextContent('Reasoning')
    expect(midHoverCard).toHaveTextContent('medium')

    const highHit = document.querySelector<Element>(
      `[data-scatter-run-id="${highRun.id}"]`
    )!
    await fireEvent.pointerMove(highHit)
    const highHoverCard = document.querySelector('.chart-hover-card')
    expect(highHoverCard).not.toBeNull()
    expect(highHoverCard).not.toHaveTextContent('Reasoning')
    const plotHost = document.querySelector<HTMLElement>(
      '.eval-pareto-chart__plot-host'
    )!
    await fireEvent.pointerLeave(plotHost)

    const chart = screen.getByRole('application', {
      name: /Pareto scatter plotting/i,
    })
    const status = within(chart).getByRole('status')
    await fireEvent.focus(chart)
    expect(status.textContent).toContain('low-cost-run')

    await fireEvent.keyDown(chart, { key: 'End' })
    expect(status.textContent).toContain('high-cost-run')

    await fireEvent.keyDown(chart, { key: 'ArrowLeft' })
    expect(status.textContent).toContain('mid-cost-run')

    await fireEvent.keyDown(chart, { key: 'Home' })
    expect(status.textContent).toContain('low-cost-run')

    await fireEvent.keyDown(chart, { key: 'ArrowRight' })
    await fireEvent.keyDown(chart, { key: 'Enter' })
    expect(onSelectRun).toHaveBeenCalledWith(midRun.id)

    await fireEvent.keyDown(chart, { key: 'Enter', shiftKey: true })
    expect(onStartCompareRun).toHaveBeenCalledWith(midRun.id)

    // Unmounting mid-drag removes all window pointer listeners cleanly.
    const removeSpy = vi.spyOn(window, 'removeEventListener')
    const dot = document.querySelector(
      `[data-scatter-run-id="${midRun.id}"]`
    ) as SVGElement
    expect(dot).not.toBeNull()
    dot.dispatchEvent(
      new MouseEvent('pointerdown', {
        bubbles: true,
        button: 0,
        clientX: 10,
        clientY: 10,
      })
    )
    view.unmount()

    const removedTypes = removeSpy.mock.calls.map(call => call[0])
    expect(removedTypes).toContain('pointermove')
    expect(removedTypes).toContain('pointerup')
    expect(removedTypes).toContain('pointercancel')
    removeSpy.mockRestore()
  })

  it('shows mixed-currency cost empty state and lets users switch Overview X-axis to Duration', async () => {
    setTestUrl('/evals/run-usd')
    const [baseSummary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const usdRun: EvalRunSummary = {
      ...baseSummary,
      id: 'run-usd',
      name: 'usd-run',
      cost: 0.4,
      costCurrency: 'USD',
      duration: 20_000_000_000n,
      passPowK: 0.8,
      passAt1: 0.85,
      passAtK: 0.9,
      repeatCount: 2,
      minRepeats: 2,
      maxRepeats: 2,
      repeatScope: 'uniform',
    }
    const eurRun: EvalRunSummary = {
      ...baseSummary,
      id: 'run-eur',
      name: 'eur-run',
      cost: 0.35,
      costCurrency: 'EUR',
      duration: 30_000_000_000n,
      passPowK: 0.6,
      passAt1: 0.7,
      passAtK: 0.8,
      repeatCount: 2,
      minRepeats: 2,
      maxRepeats: 2,
      repeatScope: 'uniform',
    }
    listEvalRuns.mockResolvedValue([usdRun, eurRun])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView({
        ...baseDetail,
        ...(id === eurRun.id ? eurRun : usdRun),
      })
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 2,
        modelCount: 1,
        distinctCaseCount: 4,
        totalResultCount: 12,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 2,
        computedCostRunCount: 0,
        storedDurationRunCount: 2,
        computedDurationRunCount: 0,
        meanPassAt1: 0.775,
        meanPassPowK: 0.7,
        meanPassAtK: 0.85,
        medianRunCost: null,
        costCurrency: null,
        medianRunDuration: 25_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'usd-run test cases' })
      ).toBeVisible()
    })

    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    await waitFor(() => {
      expect(overviewRegion).toHaveTextContent(
        'Runs use mixed cost currencies. Switch the X axis to Duration to compare timing across currencies.'
      )
    })
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(0)

    await fireEvent.click(
      within(overviewRegion).getByRole('button', { name: 'Cost filter' })
    )
    await fireEvent.click(
      within(screen.getByRole('group', { name: 'Cost options' })).getByRole(
        'button',
        { name: 'Duration' }
      )
    )
    await waitFor(() => {
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(2)
    })
    view.unmount()
  })

  it('renders inline Overview error with Retry recovery and keeps summary stats aligned with drawer filters', async () => {
    setTestUrl('/evals/flt-1')
    const [baseSummary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const flt1: EvalRunSummary = {
      ...baseSummary,
      id: 'flt-1',
      name: 'filter-run-one',
      model: 'gpt-5',
      cost: 0.2,
      costCurrency: 'USD',
      duration: 15_000_000_000n,
      passPowK: 0.8,
      passAt1: 0.9,
      passAtK: 0.95,
      repeatCount: 2,
      minRepeats: 2,
      maxRepeats: 2,
      repeatScope: 'uniform',
    }
    const flt2: EvalRunSummary = {
      ...baseSummary,
      id: 'flt-2',
      name: 'filter-run-two',
      model: 'claude-sonnet',
      cost: 0.6,
      costCurrency: 'USD',
      duration: 25_000_000_000n,
      passPowK: 0.4,
      passAt1: 0.5,
      passAtK: 0.6,
      repeatCount: 2,
      minRepeats: 2,
      maxRepeats: 2,
      repeatScope: 'uniform',
    }
    const flt3: EvalRunSummary = {
      ...baseSummary,
      id: 'flt-3',
      name: 'filter-run-three',
      model: 'claude-sonnet',
      cost: 1.0,
      costCurrency: 'USD',
      duration: 35_000_000_000n,
      passPowK: 0.2,
      passAt1: 0.3,
      passAtK: 0.4,
      repeatCount: 2,
      minRepeats: 2,
      maxRepeats: 2,
      repeatScope: 'uniform',
    }

    listEvalRuns.mockResolvedValue([flt1, flt2, flt3])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView({
        ...baseDetail,
        ...(id === flt2.id ? flt2 : id === flt3.id ? flt3 : flt1),
      })
    )
    const unfilteredOverview = {
      summary: {
        runCount: 3,
        modelCount: 2,
        distinctCaseCount: 4,
        totalResultCount: 18,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 3,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: (0.9 + 0.5 + 0.3) / 3,
        meanPassPowK: (0.8 + 0.4 + 0.2) / 3,
        meanPassAtK: (0.95 + 0.6 + 0.4) / 3,
        medianRunCost: 0.6,
        costCurrency: 'USD',
        medianRunDuration: 25_000_000_000n,
      },
      cases: [],
    }
    getEvalDatasetOverview
      .mockRejectedValueOnce(new Error('overview down'))
      .mockResolvedValue(unfilteredOverview)

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'filter-run-one test cases' })
      ).toBeVisible()
    })

    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    const overviewAlert = await within(overviewRegion).findByRole('alert')
    expect(overviewAlert).toHaveTextContent('Could not load dataset overview.')

    await fireEvent.click(
      within(overviewAlert).getByRole('button', { name: 'Retry' })
    )
    await waitFor(() => {
      const legendPanel =
        within(overviewRegion).getByLabelText('Overview legend')
      expect(
        within(legendPanel).getByRole('button', { name: /^GPT \[1\]$/ })
      ).toBeVisible()
      expect(
        legendPanel.querySelector('.eval-overview-legend__footer')
      ).toBeNull()
    })

    // Filtering drawer runs to gpt-5 aligns both scatter dots and legend counts/runs to flt-1.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const filterPopover = screen.getByRole('group', { name: 'Filters options' })
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Model gpt-5 [1]' })
    )
    await fireEvent.click(
      within(filterPopover).getByRole('button', { name: 'Apply' })
    )

    await waitFor(() => {
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(1)
      const legendPanel =
        within(overviewRegion).getByLabelText('Overview legend')
      expect(
        within(legendPanel).getByRole('button', {
          name: /^GPT \[1\]$/,
        })
      ).toBeVisible()
      expect(
        legendPanel.querySelector('.eval-overview-legend__footer')
      ).toBeNull()
    })
    view.unmount()
  })

  it('disables Set as base until target run loads and preserves Compare targets across Browser Back', async () => {
    setTestUrl('/evals/run-gpt5')
    const [baseSummary] = makeSummaryRuns()
    const baseDetail: EvalRunDetail = {
      ...makeGpt5Detail(),
      comparableRunIDs: ['run-claude'],
    }
    const claudeSummary: EvalRunSummary = {
      ...baseSummary,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet',
    }
    const claudeDetail: EvalRunDetail = {
      ...baseDetail,
      ...claudeSummary,
      comparableRunIDs: ['run-gpt5'],
    }

    let resolveClaude!: (detail: EvalRunDetail) => void
    const deferredClaude = new Promise<EvalRunDetail>(resolve => {
      resolveClaude = resolve
    })
    let holdClaudePending = true

    listEvalRuns.mockResolvedValue([baseSummary, claudeSummary])
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === 'run-claude') {
        if (holdClaudePending) return deferredClaude
        return stripRunToView(claudeDetail)
      }
      return stripRunToView(baseDetail)
    })

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', {
          name: 'gpt-5 + desktop-viewer test cases',
        })
      ).toBeVisible()
    })

    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare claude-sonnet + viewer' })
    )

    const claudeCard = document.querySelector<HTMLElement>(
      '[data-run-id="run-claude"]'
    )!
    const setBaseBtn = within(claudeCard).getByRole('button', {
      name: 'Set as base',
    })
    expect(setBaseBtn).toBeDisabled()

    holdClaudePending = false
    resolveClaude(stripRunToView(claudeDetail))
    await waitFor(() => {
      expect(setBaseBtn).not.toBeDisabled()
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })

    await fireEvent.click(setBaseBtn)
    await waitFor(() => {
      expect(window.location.pathname).toBe('/evals/run-claude')
      expect(window.location.search).toContain('compare=run-gpt5')
    })

    // Browser Back restores the prior base and target in Compare mode.
    window.history.back()
    await waitFor(() => {
      expect(window.location.pathname).toBe('/evals/run-gpt5')
      expect(window.location.search).toContain('compare=run-claude')
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })

    // Clearing Compare pushes a clean URL, and Browser Back re-enters Compare with its targets intact.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Clear comparison' })
    )
    await waitFor(() => {
      expect(window.location.search).not.toContain('compare=')
      expect(
        screen.queryByRole('treegrid', { name: 'Evaluation run comparison' })
      ).not.toBeInTheDocument()
    })

    window.history.back()
    await waitFor(() => {
      expect(window.location.search).toContain('compare=run-claude')
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })
    view.unmount()
  })

  it('supports inline Discard/Apply, keyboard shortcuts, and whitespace normalization in EvalAnnotationRows', async () => {
    let finishSave!: (ok: boolean) => void
    const onSaveNote = vi.fn(
      () =>
        new Promise<boolean>(resolve => {
          finishSave = resolve
        })
    )
    const view = renderWithContexts(EvalAnnotationRows, {
      target: {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      tags: [],
      note: 'Initial note',
      onSaveNote,
    })

    const noteInput = screen.getByRole('textbox', {
      name: 'Local triage note',
    }) as HTMLTextAreaElement
    expect(
      screen.queryByRole('button', { name: 'Discard note changes' })
    ).toBeNull()
    expect(screen.queryByRole('button', { name: 'Apply note' })).toBeNull()

    // Editing back to baseline hides Discard and Apply immediately without clicking.
    await fireEvent.input(noteInput, { target: { value: 'Temporary change' } })
    expect(
      screen.getByRole('button', { name: 'Discard note changes' })
    ).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Apply note' })).toBeEnabled()
    await fireEvent.input(noteInput, { target: { value: 'Initial note' } })
    expect(screen.queryByRole('button', { name: 'Apply note' })).toBeNull()

    // Blur does not auto-save, and stray whitespace normalizes back on blur.
    await fireEvent.input(noteInput, { target: { value: '  Initial note  ' } })
    await fireEvent.blur(noteInput)
    expect(noteInput.value).toBe('Initial note')
    expect(onSaveNote).not.toHaveBeenCalled()

    // Over-length draft shows error, keeps Discard enabled, and disables Apply.
    await fireEvent.input(noteInput, { target: { value: 'x'.repeat(2005) } })
    expect(
      screen.getByText('Notes must be 2000 characters or fewer.')
    ).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Discard note changes' })
    ).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Apply note' })).toBeDisabled()
    await fireEvent.click(
      screen.getByRole('button', { name: 'Discard note changes' })
    )
    expect(noteInput.value).toBe('Initial note')
    expect(screen.queryByRole('button', { name: 'Apply note' })).toBeNull()

    // Shift+Enter inserts newline without preventing default, and Cmd+Enter commits multiline note.
    await fireEvent.focus(noteInput)
    await fireEvent.input(noteInput, {
      target: { value: 'Confirmed connection leak' },
    })
    const shiftEnter = new KeyboardEvent('keydown', {
      key: 'Enter',
      shiftKey: true,
      bubbles: true,
      cancelable: true,
    })
    noteInput.dispatchEvent(shiftEnter)
    expect(shiftEnter.defaultPrevented).toBe(false)
    expect(onSaveNote).not.toHaveBeenCalled()

    // IME composing Enter does not commit.
    const composingEnter = new KeyboardEvent('keydown', {
      key: 'Enter',
      bubbles: true,
      cancelable: true,
    })
    Object.defineProperty(composingEnter, 'isComposing', { value: true })
    noteInput.dispatchEvent(composingEnter)
    expect(onSaveNote).not.toHaveBeenCalled()

    // While in flight, both Discard and Apply are disabled and blur does not duplicate save.
    await fireEvent.keyDown(noteInput, { key: 'Enter', metaKey: true })
    expect(onSaveNote).toHaveBeenCalledTimes(1)
    expect(
      screen.getByRole('button', { name: 'Discard note changes' })
    ).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Apply note' })).toBeDisabled()
    await fireEvent.blur(noteInput)
    expect(onSaveNote).toHaveBeenCalledTimes(1)

    finishSave(true)
    await view.rerender({
      component: EvalAnnotationRows,
      componentProps: {
        target: {
          scopeKind: 'case',
          evaluation: 'orca-bench-rca',
          scopeKey: 'checkout-500',
        },
        tags: [],
        note: 'Confirmed connection leak',
        onSaveNote,
      },
    })
    expect(screen.queryByRole('button', { name: 'Apply note' })).toBeNull()
    view.unmount()
  })

  it('preserves unsaved noteDraft when Enter save fails after optimistic update and native disabled blur, and clears errors on target switch', async () => {
    const firstTarget = {
      scopeKind: 'case' as const,
      evaluation: 'orca-bench-rca',
      scopeKey: 'checkout-500',
    }
    const secondTarget = {
      scopeKind: 'case' as const,
      evaluation: 'orca-bench-rca',
      scopeKey: 'checkout-501',
    }
    let currentNote: string | null = 'Initial server note'
    let currentError: string | null = null
    let currentPending = false
    const onClearErrors = vi.fn()
    let resolveFailure!: (ok: boolean) => void

    const onSaveNote = vi.fn((_target, next: string) => {
      currentPending = true
      currentNote = next
      return new Promise<boolean>(resolve => {
        resolveFailure = resolve
      })
    })

    const view = renderWithContexts(EvalAnnotationRows, {
      target: firstTarget,
      tags: [],
      note: currentNote,
      notePending: currentPending,
      noteError: currentError,
      onSaveNote,
      onClearErrors,
    })

    const noteInput = screen.getByRole('textbox', {
      name: 'Local triage note',
    }) as HTMLTextAreaElement
    await fireEvent.focus(noteInput)
    await fireEvent.input(noteInput, {
      target: { value: 'Unsaved failed draft' },
    })
    await fireEvent.keyDown(noteInput, { key: 'Enter' })

    // Re-render optimistic pending state while firing native blur caused by textarea becoming disabled.
    await view.rerender({
      component: EvalAnnotationRows,
      componentProps: {
        target: firstTarget,
        tags: [],
        note: currentNote,
        notePending: currentPending,
        noteError: currentError,
        onSaveNote,
        onClearErrors,
      },
    })
    await fireEvent.blur(noteInput)

    // Roll back optimistic overlay and pass server error, matching HTTP 500 handler.
    currentPending = false
    currentNote = 'Initial server note'
    currentError = 'HTTP 500 saving note'
    resolveFailure(false)
    await view.rerender({
      component: EvalAnnotationRows,
      componentProps: {
        target: firstTarget,
        tags: [],
        note: currentNote,
        notePending: currentPending,
        noteError: currentError,
        onSaveNote,
        onClearErrors,
      },
    })

    expect(noteInput.value).toBe('Unsaved failed draft')
    expect(screen.getByRole('alert')).toHaveTextContent('HTTP 500 saving note')
    expect(
      screen.getByRole('button', { name: 'Discard note changes' })
    ).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Apply note' })).toBeEnabled()

    onClearErrors.mockClear()
    await view.rerender({
      component: EvalAnnotationRows,
      componentProps: {
        target: secondTarget,
        tags: [],
        note: null,
        notePending: false,
        noteError: null,
        onSaveNote,
        onClearErrors,
      },
    })
    await waitFor(() => expect(onClearErrors).toHaveBeenCalledWith(firstTarget))
    view.unmount()
  })

  it('uses shared input-surface wrappers, suppresses empty copy/hover states, and switches rounded-full to rounded-xl on multiline note', async () => {
    const emptyEditable = renderWithContexts(EvalAnnotationRows, {
      target: {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      tags: [],
      note: '',
      onAddTag: vi.fn(),
      onSaveNote: vi.fn(),
    })

    const emptyCards = emptyEditable.container.querySelectorAll(
      '.detail-property__card'
    )
    expect(emptyCards).toHaveLength(2)
    for (const card of emptyCards) {
      expect(card).not.toHaveClass('item-state')
    }
    expect(screen.queryByRole('button', { name: 'Copy tags' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Copy note' })).toBeNull()
    const emptyNoteInput = screen.getByRole('textbox', {
      name: 'Local triage note',
    })
    expect(emptyNoteInput).toHaveAttribute('placeholder', 'Add a note...')
    expect(emptyNoteInput.closest('.eval-note-surface')).not.toHaveClass(
      'eval-note-surface--multiline'
    )
    emptyEditable.unmount()

    const readOnlyView = renderWithContexts(EvalAnnotationRows, {
      target: {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      tags: ['flaky'],
      note: 'Readonly note',
    })
    const readOnlyCards = readOnlyView.container.querySelectorAll(
      '.detail-property__card'
    )
    expect(readOnlyCards).toHaveLength(2)
    for (const card of readOnlyCards) {
      expect(card).toHaveClass('item-state')
    }
    expect(screen.getByRole('button', { name: 'Copy tags' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy note' })).toBeVisible()
    readOnlyView.unmount()

    const view = renderWithContexts(EvalAnnotationRows, {
      target: {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      tags: ['flaky'],
      note: 'Check idle timeout',
      tagError: 'Tag invalid',
      noteError: 'Note invalid',
      onAddTag: vi.fn(),
      onSaveNote: vi.fn(),
    })

    const noteInput = screen.getByRole('textbox', { name: 'Local triage note' })
    expect(noteInput).toHaveClass('input-surface__input', 'eval-note-input')
    expect(noteInput).toHaveAttribute('aria-invalid', 'true')
    const noteSurface = noteInput.closest('.input-surface')
    expect(noteSurface).not.toBeNull()
    expect(noteSurface).toHaveClass('eval-note-surface')
    expect(noteSurface).not.toHaveClass('eval-note-surface--multiline')
    expect(
      view.container.querySelector('.detail-pair__value--clamped')
    ).toBeNull()
    expect(
      view.container.querySelector('.detail-pair__value--clamped-block')
    ).toBeNull()
    expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Copy tags' })).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy note' })).toBeVisible()

    await fireEvent.input(noteInput, {
      target: { value: 'Check idle\ntimeout' },
    })
    expect(noteSurface).toHaveClass('eval-note-surface--multiline')

    await fireEvent.click(screen.getByRole('button', { name: 'add tag' }))
    const tagInput = screen.getByRole('textbox', { name: 'Add local tag' })
    expect(tagInput).toHaveClass('input-surface__input', 'eval-tag-input')
    expect(tagInput).toHaveAttribute('aria-invalid', 'true')
    const tagSurface = tagInput.closest('.input-surface')
    expect(tagSurface).not.toBeNull()
    expect(tagSurface).toHaveClass('eval-tag-input-surface')

    view.unmount()
  })

  it('preserves row expansion isolation across filtered visibleCases repeats without Tree disclosure controls', async () => {
    const baseRun = makeGpt5Detail()
    const makeMixedCase = (
      id: string,
      repeatCount: number,
      passed: boolean,
      localTags: string[] = []
    ): EvalCase => ({
      ...baseRun.cases[0]!,
      id,
      sourceCaseID: id,
      name: `case-${id}`,
      matched: true,
      hasError: !passed,
      localTags,
      results: Array.from({ length: repeatCount }, (_, repIdx) => ({
        ...baseRun.cases[0]!.results[0]!,
        id: `res-${id}-${repIdx}`,
        caseID: id,
        repeatIndex: repIdx,
        status: passed ? 'passed' : 'failed',
        hasError: !passed,
        stepCount: 3,
        steps: [],
        grades: [
          {
            ...baseRun.cases[0]!.results[0]!.grades[0]!,
            passed,
            score: passed ? 1 : 0,
          },
        ],
      })),
    })

    const runWithFilteredRepeats: EvalRunDetail = {
      ...baseRun,
      graders: ['reward'],
      cases: [
        makeMixedCase('c-pass-single', 1, true, ['single-only']),
        makeMixedCase('c-fail-repeat', 2, false),
      ],
    }

    const view = renderWithContexts(EvalRunTree, {
      run: runWithFilteredRepeats,
      hasActiveSearch: false,
      onRequestCaseSteps: vi.fn(),
      onExpandAllSteps: vi.fn(),
    })

    expect(screen.queryByRole('group', { name: 'Tree disclosure' })).toBeNull()

    await fireEvent.click(screen.getByRole('button', { name: 'Case filter' }))
    const filterGroup = screen.getByRole('group', {
      name: 'Case filter options',
    })
    await fireEvent.click(
      within(filterGroup).getByRole('button', {
        name: 'Local tag single-only [1]',
      })
    )
    expect(
      document.querySelector('tr[data-eval-row-id="case:c-fail-repeat"]')
    ).toBeNull()

    await fireEvent.click(
      within(filterGroup).getByRole('button', { name: 'Clear case filters' })
    )
    const repeatCaseRow = document.querySelector(
      'tr[data-eval-row-id="case:c-fail-repeat"]'
    ) as HTMLElement
    await fireEvent.click(
      within(repeatCaseRow).getByRole('button', {
        name: 'Collapse case-c-fail-repeat, 2 repeats',
      })
    )
    await fireEvent.click(
      within(repeatCaseRow).getByRole('button', {
        name: 'Expand case-c-fail-repeat, 2 repeats',
      })
    )
    expect(
      document.querySelector(
        'tr[data-eval-row-id="case:c-fail-repeat:rep:res-c-fail-repeat-0"]'
      )
    ).not.toBeNull()
    view.unmount()
  })

  it('prunes hydrated case steps and step payloads for inactive runs on run change and Compare exit', async () => {
    setTestUrl('/evals/prune-run-1')
    const [baseSummary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const makeTwoCaseRun = (id: string, name: string, otherID: string) => {
      const summary: EvalRunSummary = {
        ...baseSummary,
        id,
        name,
        caseCount: 2,
        resultCount: 2,
      }
      const step0: EvalStep = {
        ...baseDetail.cases[0]!.results[0]!.steps[0]!,
        id: `${id}-step-0`,
        name: `${name}-step-0`,
        input: { kind: 'string', value: `${name} initial payload` },
      }
      const step1: EvalStep = {
        ...baseDetail.cases[0]!.results[0]!.steps[0]!,
        id: `${id}-step-1`,
        name: `${name}-step`,
        input: { kind: 'string', value: `${name} payload` },
      }
      const tc0: EvalCase = {
        ...baseDetail.cases[0]!,
        id: `${id}-case-0`,
        sourceCaseID: 'shared-case-0',
        ordinal: 0,
        name: `${name}-initial-case`,
        results: [
          {
            ...baseDetail.cases[0]!.results[0]!,
            id: `${id}-res-0`,
            caseID: `${id}-case-0`,
            stepCount: 1,
            steps: [step0],
          },
        ],
      }
      const tc1: EvalCase = {
        ...baseDetail.cases[0]!,
        id: `${id}-case-1`,
        sourceCaseID: 'shared-case-1',
        ordinal: 1,
        name: `${name}-case`,
        results: [
          {
            ...baseDetail.cases[0]!.results[0]!,
            id: `${id}-res-1`,
            caseID: `${id}-case-1`,
            stepCount: 1,
            steps: [step1],
          },
        ],
      }
      const full: EvalRunDetail = {
        ...baseDetail,
        ...summary,
        comparableRunIDs: [otherID],
        cases: [tc0, tc1],
      }
      return { summary, full }
    }

    const r1 = makeTwoCaseRun('prune-run-1', 'first-run', 'prune-run-2')
    const r2 = makeTwoCaseRun('prune-run-2', 'second-run', 'prune-run-1')
    const details = [r1.full, r2.full]

    const stripStepPayloads = (detail: EvalCaseDetail): EvalCaseDetail => {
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
              extras: null,
              payloadsLoaded: false,
            })),
          })),
        })
      }
      return { ...detail, casesByRunID: stripped }
    }

    listEvalRuns.mockResolvedValue([r1.summary, r2.summary])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(id === r2.summary.id ? r2.full : r1.full)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        stripStepPayloads(buildCaseDetailFromRuns(details, runIDs, caseID))
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns(details, runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'first-run test cases' })
      ).toBeVisible()
    })

    // Open step in first-run -> hydrates first-run step payload once.
    const grid1 = screen.getByRole('treegrid', { name: 'first-run test cases' })
    await fireEvent.click(
      within(grid1).getByRole('button', { name: /^Expand first-run-case/ })
    )
    await waitFor(() => {
      expect(within(grid1).getByText('first-run-step')).toBeVisible()
    })
    await fireEvent.click(within(grid1).getByText('first-run-step'))
    await waitFor(() => {
      expect(getEvalStep).toHaveBeenCalledWith(
        'prune-run-1',
        'prune-run-1-step-1',
        expect.anything()
      )
    })
    const run1StepCallsInitial = getEvalStep.mock.calls.filter(
      call => call[0] === 'prune-run-1'
    ).length

    // Switching away to second-run prunes first-run from hydrated step caches.
    await fireEvent.click(screen.getByRole('button', { name: /^second-run / }))
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'second-run test cases' })
      ).toBeVisible()
    })

    // Switching back to first-run restores first-run-case open and re-requests pruned step payloads.
    await fireEvent.click(screen.getByRole('button', { name: /^first-run / }))
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'first-run test cases' })
      ).toBeVisible()
    })
    const grid1Again = screen.getByRole('treegrid', {
      name: 'first-run test cases',
    })
    await waitFor(() => {
      expect(within(grid1Again).getByText('first-run-step')).toBeVisible()
    })
    await fireEvent.click(within(grid1Again).getByText('first-run-step'))
    await waitFor(() => {
      const countAfterReturn = getEvalStep.mock.calls.filter(
        call => call[0] === 'prune-run-1'
      ).length
      expect(countAfterReturn).toBeGreaterThan(run1StepCallsInitial)
    })

    // Entering Compare, hydrating second-run's step, and exiting Compare prunes second-run caches.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare second-run' })
    )
    const compareGrid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const compareCase1Row = compareGrid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:prune-run-1-case-1"]'
    )!
    await fireEvent.click(
      within(compareCase1Row).getByRole('button', {
        name: /^Expand first-run-case/,
      })
    )
    const secondRunCase1Row = await waitFor(() => {
      const row = compareGrid.querySelector<HTMLElement>(
        'tr[data-eval-compare-row-id="run:prune-run-1-case-1:prune-run-2"]'
      )
      expect(row).not.toBeNull()
      return row!
    })
    await fireEvent.click(
      within(secondRunCase1Row).getByRole('button', {
        name: /^Expand second-run/,
      })
    )
    const secondStepInCompare =
      await within(compareGrid).findByText('second-run-step')
    await fireEvent.click(secondStepInCompare)
    await waitFor(() => {
      expect(getEvalStep).toHaveBeenCalledWith(
        'prune-run-2',
        'prune-run-2-step-1',
        expect.anything()
      )
    })
    const run2StepCallsInCompare = getEvalStep.mock.calls.filter(
      call => call[0] === 'prune-run-2'
    ).length

    await fireEvent.click(
      screen.getByRole('button', { name: 'Clear comparison' })
    )
    await waitFor(() => {
      expect(
        screen.queryByRole('treegrid', { name: 'Evaluation run comparison' })
      ).not.toBeInTheDocument()
    })

    await fireEvent.click(screen.getByRole('button', { name: /^second-run / }))
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'second-run test cases' })
      ).toBeVisible()
    })
    const grid2 = screen.getByRole('treegrid', {
      name: 'second-run test cases',
    })
    await fireEvent.click(
      within(grid2).getByRole('button', { name: /^Expand second-run-case/ })
    )
    await waitFor(() => {
      expect(within(grid2).getByText('second-run-step')).toBeVisible()
    })
    await fireEvent.click(within(grid2).getByText('second-run-step'))
    await waitFor(() => {
      const countAfterCompareExit = getEvalStep.mock.calls.filter(
        call => call[0] === 'prune-run-2'
      ).length
      expect(countAfterCompareExit).toBeGreaterThan(run2StepCallsInCompare)
    })
    view.unmount()
  })

  it('scopes multi-run Compare Detail and step hydration to Base plus one tree-selected target run and persists Overview state across reloads', async () => {
    const [baseSummary] = makeSummaryRuns()
    const baseDetail: EvalRunDetail = {
      ...makeGpt5Detail(),
      comparableRunIDs: ['run-o3', 'run-claude'],
    }
    const o3Summary: EvalRunSummary = {
      ...baseSummary,
      id: 'run-o3',
      name: 'o3-mini + viewer',
      model: 'o3-mini',
    }
    const o3Detail: EvalRunDetail = {
      ...baseDetail,
      ...o3Summary,
      comparableRunIDs: ['run-gpt5', 'run-claude'],
      cases: baseDetail.cases.map((tc, cIdx) => ({
        ...tc,
        id: `o3-${tc.id}`,
        hasError: false,
        hasToolError: false,
        results: tc.results.map(res => ({
          ...res,
          id: `o3-${res.id}`,
          caseID: `o3-${tc.id}`,
          status: 'completed',
          errorMessage: null,
          hasError: false,
          hasToolError: false,
          output: { kind: 'string', value: `o3 response for case ${cIdx}` },
          grades: res.grades.map(g => ({ ...g, score: 1, passed: true })),
          steps: res.steps.map((st, sIdx) => ({
            ...st,
            id: `o3-step-${cIdx}-${sIdx}`,
            output: { kind: 'string', value: `o3 step output ${sIdx}` },
          })),
        })),
      })),
    }
    const claudeSummary: EvalRunSummary = {
      ...baseSummary,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet',
    }
    const claudeDetail: EvalRunDetail = {
      ...baseDetail,
      ...claudeSummary,
      comparableRunIDs: ['run-gpt5', 'run-o3'],
      cases: baseDetail.cases.map((tc, cIdx) => ({
        ...tc,
        id: `cl-${tc.id}`,
        hasError: false,
        hasToolError: false,
        results: tc.results.map(res => ({
          ...res,
          id: `cl-${res.id}`,
          caseID: `cl-${tc.id}`,
          status: 'completed',
          errorMessage: null,
          hasError: false,
          hasToolError: false,
          output: { kind: 'string', value: `claude regressed ${cIdx}` },
          grades: res.grades.map(g => ({ ...g, score: 0, passed: false })),
          steps: res.steps.map((st, sIdx) => ({
            ...st,
            id: `cl-step-${cIdx}-${sIdx}`,
            output: { kind: 'string', value: `claude step output ${sIdx}` },
          })),
        })),
      })),
    }

    listEvalRuns.mockResolvedValue([baseSummary, o3Summary, claudeSummary])
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(
        id === 'run-o3'
          ? o3Detail
          : id === 'run-claude'
            ? claudeDetail
            : baseDetail
      )
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns(
          [baseDetail, o3Detail, claudeDetail],
          runIDs,
          caseID
        )
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns(
          [baseDetail, o3Detail, claudeDetail],
          runID,
          stepID
        )
    )

    setTestUrl('/evals/run-gpt5?compare=run-o3,run-claude')
    const view1 = renderWithContexts(EvalsWorkspace)

    const compareGrid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    // Aggregate reward comparison includes all 3 runs, while output comparison and getEvalCase hydrate strictly Base + active target (run-claude).
    const rewardGroup = await screen.findByRole('group', {
      name: 'reward comparison',
    })
    await waitFor(() => {
      expect(
        within(rewardGroup).getByText('claude-sonnet + viewer')
      ).toBeVisible()
      expect(within(rewardGroup).getByText('o3-mini + viewer')).toBeVisible()
    })
    const outputGroup = await screen.findByRole('group', {
      name: 'output comparison',
    })
    expect(
      within(outputGroup).getByText('claude-sonnet + viewer')
    ).toBeVisible()
    expect(within(outputGroup).queryByText('o3-mini + viewer')).toBeNull()
    expect(within(outputGroup).queryByText('o3 response for case 0')).toBeNull()
    for (const [reqRunIDs] of getEvalCase.mock.calls) {
      expect(reqRunIDs.length).toBeLessThanOrEqual(2)
      expect(reqRunIDs).toEqual(['run-gpt5', 'run-claude'])
    }
    expect(getEvalStep.mock.calls.some(call => call[0] === 'run-o3')).toBe(
      false
    )

    // Clicking non-base o3 row in Compare Tree fetches Base + o3 and renders o3 1-to-1 in EvalDetails.
    getEvalCase.mockClear()
    const o3RunRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-o3"]'
    ) as HTMLElement
    expect(o3RunRow).not.toBeNull()
    await fireEvent.click(o3RunRow)

    const compareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-gpt5', 'run-o3'],
        'case-checkout',
        expect.any(AbortSignal)
      )
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model o3-mini + viewer',
        })
      ).toBeVisible()
      expect(
        within(compareDetails).getByText('o3 response for case 0')
      ).toBeVisible()
      expect(
        within(compareDetails).queryByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeNull()
    })

    // With active grader sort ascending (fail before pass), claude-sonnet sorts before o3-mini.
    // Keyboard ArrowUp from o3-mini switches Detail 1-to-1 to claude-sonnet.
    await fireEvent.keyDown(o3RunRow, { key: 'ArrowUp' })
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        within(compareDetails).getByText('claude regressed 0')
      ).toBeVisible()
      expect(
        within(compareDetails).queryByRole('button', {
          name: 'Selected model o3-mini + viewer',
        })
      ).toBeNull()
    })

    // Keyboard ArrowDown back to o3, then to Base row uses CompareDetailRunPicker instead of bottom SignalFooter.
    const claudeRunRow = compareGrid.querySelector(
      'tr[data-eval-compare-row-id="run:case-checkout:run-claude"]'
    ) as HTMLElement
    await fireEvent.keyDown(claudeRunRow, { key: 'ArrowDown' })
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model o3-mini + viewer',
        })
      ).toBeVisible()
    })
    await fireEvent.keyDown(o3RunRow, { key: 'ArrowUp' })
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
    })
    await fireEvent.keyDown(claudeRunRow, { key: 'ArrowUp' })
    expect(
      screen.queryByRole('group', { name: 'compared run navigation' })
    ).toBeNull()
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model gpt-5 + desktop-viewer',
        })
      ).toBeVisible()
    })

    // Switching models from the CompareDetailRunPicker in Result updates EvalCompareTree selection and Detail 1-to-1.
    await fireEvent.click(
      within(compareDetails).getByRole('button', {
        name: 'Selected model gpt-5 + desktop-viewer',
      })
    )
    const modelMenu = within(compareDetails).getByRole('group', {
      name: 'Model detail options',
    })
    await fireEvent.click(
      within(modelMenu).getByRole('button', { name: 'o3-mini + viewer' })
    )
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model o3-mini + viewer',
        })
      ).toBeVisible()
      expect(
        within(compareDetails).getByText('o3 response for case 0')
      ).toBeVisible()
      expect(o3RunRow).toHaveAttribute('aria-selected', 'true')
    })

    // Expanding o3 run row and clicking its 3rd step displays that step 1-to-1.
    await fireEvent.click(
      within(o3RunRow).getByRole('button', {
        name: 'Expand o3-mini + viewer, 3 steps',
      })
    )
    const o3Step3Row = compareGrid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="run:case-checkout:run-o3:res:o3-res-checkout:step:o3-step-0-2"]'
    )!
    await fireEvent.click(o3Step3Row)
    await waitFor(() => {
      expect(
        compareDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step')
      expect(within(compareDetails).getByText('o3 step output 2')).toBeVisible()
    })

    // CompareDetailRunPicker on Step lets you switch directly to claude-sonnet for the case.
    await fireEvent.click(
      within(compareDetails).getByRole('button', {
        name: 'Selected model o3-mini + viewer',
      })
    )
    await fireEvent.click(
      within(compareDetails).getByRole('button', {
        name: 'claude-sonnet + viewer',
      })
    )
    await waitFor(() => {
      expect(
        within(compareDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        within(compareDetails).getByText('claude regressed 0')
      ).toBeVisible()
      expect(claudeRunRow).toHaveAttribute('aria-selected', 'true')
    })

    // Toggling Overview closed persists 'false' across workspace remounts.
    expect(
      screen.getByRole('region', { name: 'Dataset overview' })
    ).toBeVisible()
    await fireEvent.click(screen.getByRole('button', { name: 'Overview' }))
    expect(localStorage.getItem('odv.overviewOpen')).toBe('false')
    view1.unmount()

    const view2 = renderWithContexts(EvalsWorkspace)
    await screen.findByRole('treegrid', { name: 'Evaluation run comparison' })
    expect(screen.getByRole('button', { name: 'Overview' })).toHaveAttribute(
      'aria-pressed',
      'false'
    )
    expect(
      screen.queryByRole('region', { name: 'Dataset overview' })
    ).not.toBeInTheDocument()
    view2.unmount()
  })

  it('places Reasoning and Prompt inside Evals drawer Filters, syncs list and Overview scatter, keeps disabled legend families, and shares family ink colours', async () => {
    setTestUrl('/evals')
    const [baseGpt5] = makeSummaryRuns()
    const runs: EvalRunSummary[] = [
      {
        ...baseGpt5,
        id: 'run-claude-low',
        name: 'claude-sonnet-low',
        model: 'anthropic/claude-sonnet-4-6',
        reasoningEffort: 'low',
        promptVariant: 'concise',
        cost: 0.12,
        passPowK: 0.55,
        passAt1: 0.72,
        caseCount: 12,
      },
      {
        ...baseGpt5,
        id: 'run-claude-high',
        name: 'claude-opus-high',
        model: 'anthropic/claude-opus-4-6',
        reasoningEffort: 'high',
        promptVariant: 'guided',
        cost: 0.85,
        passPowK: 0.94,
        passAt1: 0.96,
        caseCount: 12,
      },
      {
        ...baseGpt5,
        id: 'run-gpt-high',
        name: 'gpt-5-high',
        model: 'openai/gpt-5',
        reasoningEffort: 'high',
        promptVariant: 'guided',
        cost: 0.65,
        passPowK: 0.91,
        passAt1: 0.94,
        caseCount: 12,
      },
      {
        ...baseGpt5,
        id: 'run-deepseek-low',
        name: 'deepseek-r1-low',
        model: 'deepseek/deepseek-r1',
        reasoningEffort: 'low',
        promptVariant: 'concise',
        cost: 0.25,
        passPowK: 0.75,
        passAt1: 0.82,
        caseCount: 12,
      },
    ]

    const baseDetail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue(runs)
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView({
        ...baseDetail,
        ...(runs.find(r => r.id === id) ?? runs[0]!),
      })
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 4,
        modelCount: 4,
        distinctCaseCount: 12,
        totalResultCount: 144,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 4,
        computedCostRunCount: 0,
        storedDurationRunCount: 4,
        computedDurationRunCount: 0,
        meanPassAt1: 0.86,
        meanPassPowK: 0.7875,
        meanPassAtK: 0.92,
        medianRunCost: 0.45,
        costCurrency: 'USD',
        medianRunDuration: 30_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    await waitFor(() => {
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(4)
      expect(
        overviewRegion.querySelector('.eval-overview-legend__footer')
      ).toBeNull()
    })

    // Overview card header holds ONLY alphabetical model families and axis controls (no Reasoning/Prompt pills or funnel button).
    expect(overviewRegion.textContent).not.toMatch(/\bVariant\b/)
    expect(
      overviewRegion.querySelector('.eval-overview-legend__heading')
    ).toBeNull()
    expect(
      overviewRegion.querySelector('.eval-overview-legend__controls')
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Reasoning:/ })
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Prompt:/ })
    ).toBeNull()
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Filters/ })
    ).toBeNull()

    const headerBar = overviewRegion.querySelector(
      '.eval-pareto-chart__header'
    )!
    const chartControls = overviewRegion.querySelector(
      '.eval-pareto-chart__controls'
    )!
    const axisGroup = overviewRegion.querySelector(
      '.eval-pareto-chart__axis-group'
    )!
    const familiesGroup = within(overviewRegion).getByRole('group', {
      name: 'Model families',
    })
    expect(headerBar.contains(familiesGroup)).toBe(true)
    expect(headerBar.contains(axisGroup)).toBe(true)
    expect(chartControls.contains(axisGroup)).toBe(true)
    expect(
      Boolean(
        familiesGroup.compareDocumentPosition(axisGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      [...familiesGroup.querySelectorAll('.eval-overview-legend__name')].map(
        el => el.textContent?.trim()
      )
    ).toEqual(['Claude', 'DeepSeek', 'GPT'])

    // Reasoning and Prompt live inside the Evals drawer Filters popover and sync both list and Overview.
    const drawerFiltersBtn = screen.getByRole('button', { name: 'Filters' })
    await fireEvent.click(drawerFiltersBtn)
    const reasoningMenu = screen.getByRole('group', {
      name: 'Reasoning options',
    })
    const reasoningLowOption = within(reasoningMenu).getByRole('button', {
      name: 'Reasoning low [2]',
    })
    expect(reasoningLowOption).toBeVisible()
    const reasoningHighOption = within(reasoningMenu).getByRole('button', {
      name: 'Reasoning high [2]',
    })
    expect(reasoningHighOption).toBeVisible()
    const promptMenu = screen.getByRole('group', { name: 'Prompt options' })
    const promptConciseOption = within(promptMenu).getByRole('button', {
      name: 'Prompt concise [2]',
    })
    expect(promptConciseOption).toBeVisible()
    expect(
      within(promptMenu).getByRole('button', { name: 'Prompt guided [2]' })
    ).toBeVisible()

    // Left run cards share the exact same model-family colour for both Claude runs, distinct from GPT and DeepSeek.
    const claudeCardLow = document.querySelector<HTMLElement>(
      '[data-run-id="run-claude-low"]'
    )!
    const claudeCardHigh = document.querySelector<HTMLElement>(
      '[data-run-id="run-claude-high"]'
    )!
    const gptCard = document.querySelector<HTMLElement>(
      '[data-run-id="run-gpt-high"]'
    )!
    const readCardGlyphColor = (card: HTMLElement): string => {
      const glyph = card.querySelector(
        '.series-colour-edit svg[color], .series-colour-edit span, .eval-run-card__hover-glyph svg[color], .eval-run-card__hover-glyph .eval-dot'
      )
      return glyph instanceof SVGElement
        ? (glyph.getAttribute('color') ?? '')
        : glyph instanceof HTMLElement
          ? glyph.style.backgroundColor
          : ''
    }
    const claudeLowColor = readCardGlyphColor(claudeCardLow)
    const claudeHighColor = readCardGlyphColor(claudeCardHigh)
    const gptColor = readCardGlyphColor(gptCard)
    expect(claudeLowColor).toBeTruthy()
    expect(claudeLowColor).not.toBe(claudeHighColor)
    expect(claudeLowColor).not.toBe(gptColor)
    expect(familiesGroup.querySelectorAll('button button')).toHaveLength(0)
    const claudeLegendItem = within(familiesGroup)
      .getByRole('button', { name: /^Claude \[2\]$/ })
      .closest('.eval-overview-legend__family-item')!
    const readClaudeLegendColor = () => {
      const glyph = claudeLegendItem.querySelector(
        'svg[color], .eval-overview-legend__dot'
      )
      const p = document.createElement('span')
      if (glyph instanceof SVGElement) {
        p.style.backgroundColor = glyph.getAttribute('color') ?? ''
      } else if (glyph instanceof HTMLElement) {
        p.style.backgroundColor = glyph.style.backgroundColor
      }
      return p.style.backgroundColor
    }
    const readScatterFill = (runID: string) =>
      overviewRegion
        .querySelector<SVGCircleElement>(
          `.eval-pareto-dot__hit[data-scatter-run-id="${runID}"]`
        )
        ?.previousElementSibling?.getAttribute('fill') ?? null
    const probe = document.createElement('span')
    const claudeCardProbe = document.createElement('span')
    claudeCardProbe.style.backgroundColor = claudeLowColor
    probe.style.backgroundColor = readScatterFill('run-claude-low') ?? ''
    expect(readClaudeLegendColor()).toBeTruthy()
    expect(probe.style.backgroundColor).toBe(
      claudeCardProbe.style.backgroundColor
    )

    // Editing one Claude run's colour picker updates only that run and its scatter dot,
    // leaving sibling Claude runs unchanged, and Reset restores automatic colour.
    const claudeLowPicker = within(claudeCardLow as HTMLElement).getByRole(
      'button',
      { name: /Colour for / }
    )
    const initialClaudeLowBg = readCardGlyphColor(claudeCardLow)
    const initialClaudeHighBg = readCardGlyphColor(claudeCardHigh)
    const initialClaudeLowFill = readScatterFill('run-claude-low')
    const initialClaudeHighFill = readScatterFill('run-claude-high')
    await fireEvent.click(claudeLowPicker)
    const claudePopover = document.getElementById(
      claudeLowPicker.getAttribute('popovertarget')!
    )!
    const hexInput = within(claudePopover).getByRole('textbox', {
      name: 'Colour value',
    })
    await fireEvent.input(hexInput, { target: { value: '#4b7535' } })
    await waitFor(() => {
      const updatedLow = readCardGlyphColor(claudeCardLow)
      expect(
        updatedLow === '#4b7535' || updatedLow === 'rgb(75, 117, 53)'
      ).toBe(true)
      expect(readCardGlyphColor(claudeCardHigh)).toBe(initialClaudeHighBg)
      expect(readScatterFill('run-claude-low')).toBe('#4b7535')
      expect(readScatterFill('run-claude-high')).toBe(initialClaudeHighFill)
    })
    await fireEvent.click(
      within(claudePopover).getByRole('button', {
        name: /Reset .* to automatic/i,
      })
    )
    await waitFor(() => {
      expect(readCardGlyphColor(claudeCardLow)).toBe(initialClaudeLowBg)
      expect(readCardGlyphColor(claudeCardHigh)).toBe(initialClaudeHighBg)
      expect(readScatterFill('run-claude-low')).toBe(initialClaudeLowFill)
      expect(readScatterFill('run-claude-high')).toBe(initialClaudeHighFill)
    })

    // Applying Reasoning = high filters BOTH the Evals drawer run list and Overview scatter,
    // while keeping non-matching DeepSeek visible as disabled in the Overview legend.
    await fireEvent.click(reasoningHighOption)
    expect(reasoningHighOption).toHaveAttribute('aria-pressed', 'true')
    await fireEvent.click(screen.getByRole('button', { name: 'Apply' }))

    expect(
      screen.getByRole('button', { name: 'Filters [1]' })
    ).toBeInTheDocument()
    expect(
      document.querySelector('[data-run-id="run-claude-high"]')
    ).not.toBeNull()
    expect(
      document.querySelector('[data-run-id="run-gpt-high"]')
    ).not.toBeNull()
    expect(document.querySelector('[data-run-id="run-claude-low"]')).toBeNull()
    expect(
      document.querySelector('[data-run-id="run-deepseek-low"]')
    ).toBeNull()
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(2)
    const deepseekChip = within(familiesGroup).getByRole('button', {
      name: /^DeepSeek \[0\]$/,
    })
    expect(deepseekChip).toBeDisabled()
    expect(
      within(familiesGroup).getByRole('button', { name: /^Claude \[1\]$/ })
    ).toBeEnabled()
    await fireEvent.click(deepseekChip)
    expect(deepseekChip).toHaveAttribute('aria-pressed', 'true')
    expect(
      overviewRegion.querySelector('[data-scatter-run-id="run-claude-high"]')
    ).not.toBeNull()
    expect(
      overviewRegion.querySelector('[data-scatter-run-id="run-gpt-high"]')
    ).not.toBeNull()

    // Combining with Prompt = concise narrows to 0 matches in both list and Overview without closing Overview.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [1]' }))
    await fireEvent.click(promptConciseOption)
    await fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(
      screen.getByRole('button', { name: 'Filters [2]' })
    ).toBeInTheDocument()
    expect(
      within(overviewRegion).getByText(
        'No runs match the active legend filters.'
      )
    ).toBeVisible()
    expect(
      within(overviewRegion).queryByRole('button', { name: 'Reset' })
    ).toBeNull()

    // Clearing Filters restores all 4 runs and all 4 scatter dots.
    await fireEvent.click(screen.getByRole('button', { name: 'Filters [2]' }))
    await fireEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
    expect(screen.getByRole('button', { name: 'Filters' })).toBeInTheDocument()
    expect(
      document.querySelector('[data-run-id="run-claude-low"]')
    ).not.toBeNull()
    expect(
      document.querySelector('[data-run-id="run-deepseek-low"]')
    ).not.toBeNull()
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(4)

    view.unmount()
  })

  it('renders left family legend beside overview chart and places Base picker in Compare Tree header', async () => {
    const [baseGpt5] = makeSummaryRuns()
    const runs: EvalRunSummary[] = [
      {
        ...baseGpt5,
        id: 'run-claude',
        name: 'claude-run',
        model: 'claude-opus-4-6',
        cost: 1.2,
        passPowK: 0.956,
        passAt1: 0.956,
      },
      {
        ...baseGpt5,
        id: 'run-gpt',
        name: 'gpt-run',
        model: 'gpt-5.4',
        cost: 0.9,
        passPowK: 0.91,
        passAt1: 0.91,
      },
      {
        ...baseGpt5,
        id: 'run-gemini',
        name: 'gemini-run',
        model: 'gemini-2.5-pro',
        cost: 0.5,
        passPowK: 0.87,
        passAt1: 0.87,
      },
      {
        ...baseGpt5,
        id: 'run-deepseek',
        name: 'deepseek-run',
        model: 'deepseek-r1',
        cost: 0.3,
        passPowK: 0.81,
        passAt1: 0.81,
      },
      {
        ...baseGpt5,
        id: 'run-qwen',
        name: 'qwen-run',
        model: 'qwen3-coder',
        cost: 0.2,
        passPowK: 0.72,
        passAt1: 0.72,
      },
    ]
    const allIDs = runs.map(r => r.id)
    setTestUrl('/evals/run-claude?compare=run-gpt')
    const baseDetail = makeGpt5Detail()
    const fullRunDetails = runs.map(run => ({
      ...baseDetail,
      ...run,
      comparableRunIDs: allIDs.filter(other => other !== run.id),
    }))
    listEvalRuns.mockResolvedValue(runs)
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(
        fullRunDetails.find(r => r.id === id) ?? fullRunDetails[0]!
      )
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns(fullRunDetails, runIDs, caseID)
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 5,
        modelCount: 5,
        distinctCaseCount: 2,
        totalResultCount: 10,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 5,
        computedCostRunCount: 0,
        storedDurationRunCount: 5,
        computedDurationRunCount: 0,
        meanPassAt1: 0.85,
        meanPassPowK: 0.85,
        meanPassAtK: 0.85,
        medianRunCost: 0.5,
        costCurrency: 'USD',
        medianRunDuration: 30_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    const familiesGroup = within(overviewRegion).getByRole('group', {
      name: 'Model families',
    })
    expect(
      familiesGroup.querySelectorAll('.eval-overview-legend__family')
    ).toHaveLength(5)
    expect(
      overviewRegion.querySelector('.eval-overview-legend__controls')
    ).toBeNull()
    expect(overviewRegion).not.toHaveTextContent('Model families')
    const claudeFamilyBtn = within(familiesGroup).getByRole('button', {
      name: /^Claude \[1\]$/,
    })
    expect(claudeFamilyBtn).toBeVisible()
    expect(claudeFamilyBtn).not.toHaveTextContent('95.6%')
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Base / })
    ).toBeNull()
    await waitFor(() => {
      const compareHeader = screen.getByRole('region', {
        name: 'Evaluation comparison',
      })
      expect(
        within(compareHeader).getByRole('button', { name: 'Base claude-run' })
      ).toBeVisible()
      expect(
        within(compareHeader).getByRole('button', {
          name: 'Exit compare mode, 2 runs',
        })
      ).toBeVisible()
      expect(within(compareHeader).queryByLabelText(/test cases/i)).toBeNull()
      const compareDetails = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        within(compareDetails).queryByRole('button', { name: /^Base / })
      ).toBeNull()
      expect(
        within(compareDetails).queryByRole('group', {
          name: 'compared run navigation',
        })
      ).toBeNull()
    })

    // 2-run Compare hides the entire .page-layout__footer; exiting restores the run SignalFooter and Delete this run.
    expect(screen.queryByRole('group', { name: 'run navigation' })).toBeNull()
    expect(screen.queryByRole('button', { name: 'Delete this run' })).toBeNull()
    expect(document.querySelector('.page-layout__footer')).toBeNull()

    await fireEvent.click(
      screen.getByRole('button', { name: 'Exit compare mode, 2 runs' })
    )
    await waitFor(() => {
      expect(
        screen.getByRole('group', { name: 'run navigation' })
      ).toHaveTextContent('1 / 5 runs')
      expect(
        screen.getByRole('button', { name: 'Delete this run' })
      ).toBeVisible()
    })

    view.unmount()
  })

  it('defaults left-drawer sort to Pass Rate high-to-low and persists sort changes in localStorage', async () => {
    setTestUrl('/evals')
    const summaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    const parquetDetail: EvalRunDetail = {
      ...summaries[1]!,
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['acc'],
      comparableRunIDs: [],
      cases: [],
    }
    listEvalRuns.mockResolvedValue(summaries)
    getEvalRun.mockImplementation(async (id: string) =>
      id === 'run-parquet' ? parquetDetail : detail
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail, parquetDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail, parquetDetail], runID, stepID)
    )

    const initialView = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Sort by: Pass Rate' })
      ).toBeVisible()
      expect(window.location.pathname).toBe('/evals/run-parquet')
    })

    // Switching sort to Start Time saves 'started:desc' in localStorage.
    await fireEvent.click(
      screen.getByRole('button', { name: 'Sort by: Pass Rate' })
    )
    await fireEvent.click(
      within(screen.getByRole('group', { name: 'Sort by' })).getByRole(
        'button',
        { name: 'Start Time' }
      )
    )
    expect(
      screen.getByRole('button', { name: 'Sort by: Start Time' })
    ).toBeVisible()
    expect(localStorage.getItem('odv.evalRunSort')).toBe('started:desc')
    initialView.unmount()

    // Remount restores saved Start Time sort and places newer run-gpt5 first.
    setTestUrl('/evals')
    const restoredView = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Sort by: Start Time' })
      ).toBeVisible()
      expect(window.location.pathname).toBe('/evals/run-gpt5')
    })
    restoredView.unmount()

    // Invalid stored sort falls back safely to Pass Rate high-to-low.
    localStorage.setItem('odv.evalRunSort', 'bogus:sideways')
    setTestUrl('/evals')
    const fallbackView = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'Sort by: Pass Rate' })
      ).toBeVisible()
      expect(window.location.pathname).toBe('/evals/run-parquet')
    })
    fallbackView.unmount()
  })

  it('deletes all eval runs via SignalDrawerFooter confirmation, clears workspace/compare state, and handles cancellation safely', async () => {
    setTestUrl('/evals/run-gpt5')
    const summaries = makeSummaryRuns()
    const detail = makeGpt5Detail()
    let storedRuns: EvalRunSummary[] = [...summaries]
    listEvalRuns.mockImplementation(async () => storedRuns)
    getEvalRun.mockResolvedValue(stripRunToView(detail))
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([detail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([detail], runID, stepID)
    )
    clearEvals.mockImplementation(async () => {
      storedRuns = []
      return 'Evals cleared successfully'
    })

    const confirmSpy = vi.spyOn(window, 'confirm').mockReturnValueOnce(false)
    const view = renderWithContexts(EvalsWorkspace)
    try {
      const deleteAllBtn = await screen.findByRole('button', {
        name: 'Delete all eval runs',
      })
      expect(deleteAllBtn).toBeVisible()

      // Canceling confirmation leaves stored runs untouched and skips RPC clearEvals.
      await fireEvent.click(deleteAllBtn)
      expect(confirmSpy).toHaveBeenCalledWith(
        expect.stringContaining('delete ALL stored eval runs')
      )
      expect(clearEvals).not.toHaveBeenCalled()
      expect(
        screen.getByRole('treegrid', {
          name: 'gpt-5 + desktop-viewer test cases',
        })
      ).toBeVisible()

      // Confirming invokes clearEvals, resets route to /evals, and displays empty workspace message.
      confirmSpy.mockReturnValueOnce(true)
      await fireEvent.click(deleteAllBtn)
      await waitFor(() => {
        expect(clearEvals).toHaveBeenCalledTimes(1)
        expect(window.location.pathname).toBe('/evals')
        expect(screen.getByText('No evaluations imported yet.')).toBeVisible()
      })
    } finally {
      confirmSpy.mockRestore()
      view.unmount()
    }
  })

  it('persists eval-table-columns overrides across reloads and maps primary grader via grader:primary across datasets', async () => {
    setTestUrl('/evals/run-gpt5')
    const [gpt5, cybench] = makeSummaryRuns()
    const gpt5Detail = makeGpt5Detail()
    const cybenchDetail: EvalRunDetail = {
      ...cybench,
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['accuracy'],
      comparableRunIDs: [],
      cases: [
        {
          ...gpt5Detail.cases[0]!,
          id: 'cy-case-1',
          name: 'crypto-padding-oracle',
          results: [
            {
              ...gpt5Detail.cases[0]!.results[0]!,
              id: 'cy-res-1',
              caseID: 'cy-case-1',
              duration: 500_000_000n,
              inputTokens: null,
              outputTokens: null,
              totalTokens: null,
              cost: null,
              costCurrency: null,
              grades: [
                {
                  id: 'cy-g-1',
                  sourceGradeID: null,
                  name: 'accuracy',
                  rawName: null,
                  grader: 'judge',
                  passed: true,
                  score: 1,
                  explanation: null,
                  traceId: null,
                  spanId: null,
                  observedTimestamp: null,
                  extras: null,
                },
              ],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([gpt5, cybench])
    getEvalRun.mockImplementation(async (id: string) =>
      id === cybench.id
        ? stripRunToView(cybenchDetail)
        : stripRunToView(gpt5Detail)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([gpt5Detail, cybenchDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([gpt5Detail, cybenchDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', {
          name: 'gpt-5 + desktop-viewer test cases',
        })
      ).toBeVisible()
    })

    const header = screen.getByRole('region', { name: 'Evaluation results' })
    await fireEvent.click(
      within(header).getByRole('button', { name: 'Columns' })
    )
    const picker = screen.getByRole('group', { name: 'Tree columns' })
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'graders: reward' })
    )
    await fireEvent.click(
      within(picker).getByRole('checkbox', { name: 'run fields: Duration' })
    )
    await fireEvent.click(
      within(header).getByRole('button', { name: 'Columns' })
    )

    expect(
      JSON.parse(localStorage.getItem('eval-table-columns:v2') ?? 'null')
    ).toEqual({
      disabled: ['grader:primary'],
      enabled: ['duration'],
    })

    const gridA = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    expect(headerNamesFromGrid(gridA)).toEqual([
      'Test case',
      'Steps',
      'Duration',
      'Cost · USD',
    ])

    // Switching to another dataset without cost keeps its primary grader ('accuracy') off and Duration on.
    await fireEvent.click(
      screen.getByRole('button', { name: /^o3-mini leaderboard / })
    )
    const gridB = await screen.findByRole('treegrid', {
      name: 'o3-mini leaderboard test cases',
    })
    expect(headerNamesFromGrid(gridB)).toEqual([
      'Test case',
      'Steps',
      'Duration',
    ])
    view.unmount()

    // Remounting restores saved overrides from localStorage.
    setTestUrl('/evals/run-gpt5')
    const reloaded = renderWithContexts(EvalsWorkspace)
    const reloadedGrid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    expect(headerNamesFromGrid(reloadedGrid)).toEqual([
      'Test case',
      'Steps',
      'Duration',
      'Cost · USD',
    ])
    reloaded.unmount()
  })

  it('scopes Compare Details Results and Steps when selecting repeat and step rows in EvalCompareTree', async () => {
    const [baseGpt5] = makeSummaryRuns()
    const baseSummary: EvalRunSummary = {
      ...baseGpt5,
      caseCount: 1,
      repeatCount: 2,
      resultCount: 2,
    }
    const claudeSummary: EvalRunSummary = {
      ...baseSummary,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet-4-6',
    }
    const gpt5Sample = makeGpt5Detail()
    const baseDetail: EvalRunDetail = {
      ...gpt5Sample,
      ...baseSummary,
      comparableRunIDs: [claudeSummary.id],
      cases: [
        {
          ...gpt5Sample.cases[0]!,
          id: 'c-rep',
          sourceCaseID: 'c-rep',
          name: 'repeat-case',
          results: [
            {
              ...gpt5Sample.cases[0]!.results[0]!,
              id: 'b-r1',
              caseID: 'c-rep',
              repeatIndex: 0,
              ordinal: 0,
              output: { kind: 'string', value: 'Base attempt 1 output' },
              grades: [
                {
                  ...gpt5Sample.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-b1',
                  score: 0,
                  passed: false,
                  explanation: 'Base #1 failed',
                },
              ],
              steps: [
                {
                  ...gpt5Sample.cases[0]!.results[0]!.steps[0]!,
                  id: 'b1-s1',
                  name: 'read_logs',
                },
              ],
            },
            {
              ...gpt5Sample.cases[0]!.results[0]!,
              id: 'b-r2',
              caseID: 'c-rep',
              repeatIndex: 1,
              ordinal: 1,
              output: { kind: 'string', value: 'Base attempt 2 output' },
              grades: [
                {
                  ...gpt5Sample.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-b2',
                  score: 0,
                  passed: false,
                  explanation: 'Base #2 failed',
                },
              ],
              steps: [
                {
                  ...gpt5Sample.cases[0]!.results[0]!.steps[0]!,
                  id: 'b2-s1',
                  name: 'read_logs',
                },
                {
                  ...gpt5Sample.cases[0]!.results[0]!.steps[1]!,
                  id: 'b2-s2',
                  ordinal: 1,
                  name: 'grep_trace',
                },
              ],
            },
          ],
        },
      ],
    }

    const claudeDetail: EvalRunDetail = {
      ...baseDetail,
      ...claudeSummary,
      comparableRunIDs: [baseSummary.id],
      cases: [
        {
          ...baseDetail.cases[0]!,
          id: 'cl-c-rep',
          sourceCaseID: 'c-rep',
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 't-r1',
              caseID: 'cl-c-rep',
              output: { kind: 'string', value: 'Claude attempt 1 output' },
              grades: [
                {
                  ...baseDetail.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-t1',
                  score: 0,
                  passed: false,
                  explanation: 'Target #1 failed',
                },
              ],
              steps: [
                {
                  ...baseDetail.cases[0]!.results[0]!.steps[0]!,
                  id: 't1-s1',
                  name: 'read_logs',
                },
              ],
            },
            {
              ...baseDetail.cases[0]!.results[1]!,
              id: 't-r2',
              caseID: 'cl-c-rep',
              output: { kind: 'string', value: 'Claude attempt 2 output' },
              grades: [
                {
                  ...baseDetail.cases[0]!.results[1]!.grades[0]!,
                  id: 'g-t2',
                  score: 1,
                  passed: true,
                  explanation: 'Target #2 passed',
                },
              ],
              steps: [
                {
                  ...baseDetail.cases[0]!.results[1]!.steps[0]!,
                  id: 't2-s1',
                  name: 'read_logs',
                },
                {
                  ...baseDetail.cases[0]!.results[1]!.steps[1]!,
                  id: 't2-s2',
                  ordinal: 1,
                  name: 'query_metrics',
                  output: { kind: 'string', value: 'metric hit on #2' },
                },
              ],
            },
          ],
        },
      ],
    }

    listEvalRuns.mockResolvedValue([baseSummary, claudeSummary])
    getEvalRun.mockImplementation(async (id: string) =>
      id === claudeSummary.id ? claudeDetail : baseDetail
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([baseDetail, claudeDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([baseDetail, claudeDetail], runID, stepID)
    )

    setTestUrl(`/evals/${baseGpt5.id}?compare=${claudeSummary.id}`)
    const view = renderWithContexts(EvalsWorkspace)

    const grid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const details = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })

    // Level 1 (Case): multi-trial Test case defaults immediately to Trial 1 inside the Trial stepper without dumping Trial 2.
    await waitFor(() => {
      expect(
        details.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Results')
      expect(within(details).getByLabelText('Trial 1 of 2')).toHaveTextContent(
        '[1/2 trials]'
      )
      expect(within(details).getByText('Claude attempt 1 output')).toBeVisible()
      expect(within(details).queryByText('Claude attempt 2 output')).toBeNull()
      expect(within(details).queryByText('Target #2 passed')).toBeNull()
    })

    // Clicking a Target card on Case level selects the Target Run row (Level 2) in EvalCompareTree -> EvalDetails.
    const caseTargetGradeCard = details.querySelector<HTMLElement>(
      '.compare-grade-item[data-is-base="false"]'
    )!
    await fireEvent.click(caseTargetGradeCard)

    const targetRunRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="run:c-rep:${claudeSummary.id}"]`
    )!
    await waitFor(() => {
      const currentDetails = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(targetRunRow).toHaveAttribute('aria-selected', 'true')
      expect(
        currentDetails.querySelector('.detail-bubble__title-prefix > .truncate')
      ).toHaveTextContent(/^Result$/)
      expect(
        within(currentDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        within(currentDetails).queryByText('Claude attempt 1 output')
      ).toBeNull()
      expect(
        within(currentDetails).queryByText('Claude attempt 2 output')
      ).toBeNull()
    })

    // Level 3 (Trial 2): expanding Run and selecting Trial 2 opens single-model Result · Trial 2 in EvalDetails without pairing Base.
    await fireEvent.click(
      within(targetRunRow).getByRole('button', {
        name: `Expand ${claudeSummary.name}, 2 attempts`,
      })
    )

    const rep2Row = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="run:c-rep:${claudeSummary.id}:res:t-r2"]`
    )!
    await fireEvent.click(rep2Row)

    let singleTrialDetails!: HTMLElement
    await waitFor(() => {
      singleTrialDetails = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(within(singleTrialDetails).queryAllByRole('tab')).toHaveLength(0)
      expect(
        singleTrialDetails.querySelector(
          '.detail-bubble__title-prefix > .truncate'
        )
      ).toHaveTextContent(/^Trial 2$/)
      expect(
        within(singleTrialDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(
        singleTrialDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent(/^Trial 2$/)
      expect(
        within(singleTrialDetails).getByText('Claude attempt 2 output')
      ).toBeVisible()
      expect(
        within(singleTrialDetails).getByText('Target #2 passed')
      ).toBeVisible()
      expect(
        within(singleTrialDetails).queryByText('Base attempt 2 output')
      ).toBeNull()
      expect(
        within(singleTrialDetails).queryByText('Claude attempt 1 output')
      ).toBeNull()
    })
    expect(rep2Row).toHaveAttribute('aria-selected', 'true')
    expect(
      grid.querySelector(
        `tr[data-eval-compare-row-id="run:c-rep:${baseSummary.id}:res:b-r2"]`
      )
    ).toBeNull()

    // Switching models from CompareDetailRunPicker on Trial 2 jumps cleanly to Base Trial 2, and clicking Test case row returns to EvalCompareDetails.
    await fireEvent.click(
      within(singleTrialDetails).getByRole('button', {
        name: 'Selected model claude-sonnet + viewer',
      })
    )
    const detailModelMenu = screen.getByRole('group', {
      name: 'Model detail options',
    })
    expect(
      within(detailModelMenu).queryByRole('button', { name: 'Compare runs' })
    ).toBeNull()
    await fireEvent.click(
      within(detailModelMenu).getByRole('button', {
        name: `${baseSummary.name} · base`,
      })
    )

    const baseTrial2Row = await waitFor(() => {
      const el = grid.querySelector<HTMLElement>(
        `tr[data-eval-compare-row-id="run:c-rep:${baseSummary.id}:res:b-r2"]`
      )
      expect(el).not.toBeNull()
      return el!
    })
    expect(baseTrial2Row).toHaveClass('table-row--selected')
    expect(baseTrial2Row).toHaveAttribute('aria-selected', 'true')
    expect(rep2Row).toHaveAttribute('aria-selected', 'false')
    await waitFor(() => {
      expect(
        within(singleTrialDetails).getByText('Base attempt 2 output')
      ).toBeVisible()
      expect(
        within(singleTrialDetails).getByText('Base #2 failed')
      ).toBeVisible()
    })

    await fireEvent.click(
      grid.querySelector<HTMLElement>(
        'tr[data-eval-compare-row-id="case:c-rep"] td'
      )!
    )
    await waitFor(() => {
      const restoredCompareDetails = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        restoredCompareDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Results')
      expect(
        within(restoredCompareDetails).getByLabelText('Trial 1 of 2')
      ).toHaveTextContent('[1/2 trials]')
    })

    // Level 4 (Step): selecting Trial 2's 2nd step opens that step 1-to-1 in EvalDetails.
    await fireEvent.click(
      within(rep2Row).getByRole('button', { name: 'Expand Trial 2, 2 steps' })
    )
    const stepRow = grid.querySelector<HTMLElement>(
      `tr[data-eval-compare-row-id="run:c-rep:${claudeSummary.id}:res:t-r2:step:t2-s2"]`
    )!
    await fireEvent.click(stepRow)

    await waitFor(() => {
      const stepDetails = screen.getByRole('region', {
        name: 'Evaluation comparison details',
      })
      expect(
        stepDetails.querySelector('.detail-bubble__heading')
      ).toHaveTextContent('Step 2 (Trial 2)')
      expect(
        within(stepDetails).getByRole('button', {
          name: 'Selected model claude-sonnet + viewer',
        })
      ).toBeVisible()
      expect(within(stepDetails).getByText('metric hit on #2')).toBeVisible()
    })

    view.unmount()
  })

  it('supports multi-level Reasoning filtering (low + high while medium exists) via Evals drawer Filters and marks non-matching legend family disabled', async () => {
    setTestUrl('/evals/run-low')
    const [baseGpt5] = makeSummaryRuns()
    const runs: EvalRunSummary[] = [
      {
        ...baseGpt5,
        id: 'run-low',
        name: 'claude-low',
        model: 'claude-sonnet-4-6',
        reasoningEffort: 'low',
        cost: 0.1,
        passPowK: 0.6,
        passAt1: 0.6,
      },
      {
        ...baseGpt5,
        id: 'run-med',
        name: 'gpt-medium',
        model: 'gpt-5',
        reasoningEffort: 'medium',
        cost: 0.4,
        passPowK: 0.8,
        passAt1: 0.8,
      },
      {
        ...baseGpt5,
        id: 'run-high',
        name: 'gemini-high',
        model: 'gemini-2.5-pro',
        reasoningEffort: 'high',
        cost: 0.7,
        passPowK: 0.9,
        passAt1: 0.9,
      },
    ]
    const detail = makeGpt5Detail()
    listEvalRuns.mockResolvedValue(runs)
    getEvalRun.mockResolvedValue(stripRunToView({ ...detail, ...runs[0]! }))
    getEvalCase.mockImplementation(async (runIDs: string[], caseID: string) =>
      buildCaseDetailFromRuns(
        runs.map(r => ({ ...detail, ...r })),
        runIDs,
        caseID
      )
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 3,
        modelCount: 3,
        distinctCaseCount: 2,
        totalResultCount: 6,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 3,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: 0.767,
        meanPassPowK: 0.767,
        meanPassAtK: 0.767,
        medianRunCost: 0.4,
        costCurrency: 'USD',
        medianRunDuration: 30_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    expect(
      within(overviewRegion).queryByRole('button', { name: /^Reasoning:/ })
    ).toBeNull()

    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    const reasoningMenu = screen.getByRole('group', {
      name: 'Reasoning options',
    })
    const reasoningOptions = [
      ...reasoningMenu.querySelectorAll<HTMLButtonElement>('.filter-option'),
    ].map(btn => btn.getAttribute('aria-label'))
    expect(reasoningOptions).toEqual([
      'Reasoning low [1]',
      'Reasoning medium [1]',
      'Reasoning high [1]',
    ])

    await fireEvent.click(
      within(reasoningMenu).getByRole('button', { name: 'Reasoning low [1]' })
    )
    await fireEvent.click(
      within(reasoningMenu).getByRole('button', { name: 'Reasoning high [1]' })
    )
    await fireEvent.click(screen.getByRole('button', { name: 'Apply' }))

    expect(
      screen.getByRole('button', { name: 'Filters [2]' })
    ).toBeInTheDocument()
    expect(document.querySelector('[data-run-id="run-low"]')).not.toBeNull()
    expect(document.querySelector('[data-run-id="run-high"]')).not.toBeNull()
    expect(document.querySelector('[data-run-id="run-med"]')).toBeNull()
    expect(
      overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
    ).toHaveLength(2)
    expect(
      within(overviewRegion).getByRole('button', { name: /^GPT \[0\]$/ })
    ).toBeDisabled()

    view.unmount()
  })

  it('retains model-family colours in single-family Compare across scatter, tree, detail, and Base picker, and marks Base cards data-is-base', async () => {
    setTestUrl('/evals')
    const baseGpt5 = makeSummaryRuns()[0]!
    const geminiNeonSummary: EvalRunSummary = {
      ...baseGpt5,
      id: 'run-gem-neon',
      name: 'Gemini Neon',
      model: 'google/gemini-2.5-pro',
      cost: 0.2,
      passPowK: 0.7,
      passAt1: 0.7,
    }
    const geminiHydrogenSummary: EvalRunSummary = {
      ...baseGpt5,
      id: 'run-gem-hydro',
      name: 'Gemini Hydrogen',
      model: 'google/gemini-2.5-flash',
      cost: 0.35,
      passPowK: 0.85,
      passAt1: 0.85,
    }
    const gptPeerSummary: EvalRunSummary = {
      ...baseGpt5,
      id: 'run-gpt-peer',
      name: 'GPT Peer',
      model: 'openai/gpt-5',
      cost: 0.9,
      passPowK: 0.95,
      passAt1: 0.95,
    }
    const allIDs = [
      geminiNeonSummary.id,
      geminiHydrogenSummary.id,
      gptPeerSummary.id,
    ]
    const baseDetail = makeGpt5Detail()
    const failedHydroCases = baseDetail.cases.map((tc, idx) =>
      idx === 0
        ? {
            ...tc,
            hasError: true,
            results: tc.results.map(res => ({
              ...res,
              hasError: true,
              errorMessage: 'regressed in hydro',
              grades: res.grades.map(g =>
                g.name === 'reward' ? { ...g, score: 0, passed: false } : g
              ),
            })),
          }
        : tc
    )
    const fullDetails: EvalRunDetail[] = [
      {
        ...baseDetail,
        ...geminiNeonSummary,
        comparableRunIDs: allIDs.filter(id => id !== geminiNeonSummary.id),
      },
      {
        ...baseDetail,
        ...geminiHydrogenSummary,
        cases: failedHydroCases,
        comparableRunIDs: allIDs.filter(id => id !== geminiHydrogenSummary.id),
      },
      {
        ...baseDetail,
        ...gptPeerSummary,
        comparableRunIDs: allIDs.filter(id => id !== gptPeerSummary.id),
      },
    ]
    const detailByID = new Map<string, EvalRunDetail>(
      fullDetails.map(detail => [detail.id, stripRunToView(detail)])
    )
    const allRuns = [geminiNeonSummary, geminiHydrogenSummary, gptPeerSummary]
    listEvalRuns.mockResolvedValue(allRuns)
    getEvalRun.mockImplementation(async (runID: string) => {
      const found = detailByID.get(runID)
      if (!found) throw new Error(`Missing run ${runID}`)
      return found
    })
    getEvalCase.mockImplementation(async (runIDs: string[], caseID: string) =>
      buildCaseDetailFromRuns(fullDetails, runIDs, caseID)
    )
    getEvalDatasetOverview.mockResolvedValue({
      summary: {
        runCount: 3,
        modelCount: 3,
        distinctCaseCount: 2,
        totalResultCount: 6,
        partialRepeatRunCount: 0,
        ungradedResultCount: 0,
        errorResultCount: 0,
        storedCostRunCount: 3,
        computedCostRunCount: 0,
        storedDurationRunCount: 3,
        computedDurationRunCount: 0,
        meanPassAt1: 0.83,
        meanPassPowK: 0.83,
        meanPassAtK: 0.83,
        medianRunCost: 0.35,
        costCurrency: 'USD',
        medianRunDuration: 30_000_000_000n,
      },
      cases: [],
    })

    const view = renderWithContexts(EvalsWorkspace)
    const overviewRegion = await screen.findByRole('region', {
      name: 'Dataset overview',
    })
    await waitFor(() => {
      expect(
        overviewRegion.querySelectorAll('.eval-pareto-dot__hit')
      ).toHaveLength(3)
    })

    // In the multi-family dataset view, the first Gemini run gets the canonical Gemini colour
    // and the second Gemini run gets a distinct automatic palette colour.
    const geminiFamilyHex = evalFamilyColor('Gemini').toLowerCase()
    const getNeonHit = () =>
      overviewRegion.querySelector(
        `[data-scatter-run-id="${geminiNeonSummary.id}"]`
      )!
    const getHydroHit = () =>
      overviewRegion.querySelector(
        `[data-scatter-run-id="${geminiHydrogenSummary.id}"]`
      )!
    const neonInitialFill = getNeonHit()
      .previousElementSibling?.getAttribute('fill')
      ?.toLowerCase()
    const hydroInitialFill = getHydroHit()
      .previousElementSibling?.getAttribute('fill')
      ?.toLowerCase()
    expect(neonInitialFill).toBeTruthy()
    expect(hydroInitialFill).toBeTruthy()
    expect(neonInitialFill).not.toBe(hydroInitialFill)
    expect([neonInitialFill, hydroInitialFill]).toContain(geminiFamilyHex)

    // Enter single-family Compare between Gemini Neon and Gemini Hydrogen.
    await fireEvent.click(getNeonHit())
    await waitFor(() => {
      expect(window.location.pathname).toBe(`/evals/${geminiNeonSummary.id}`)
      expect(
        screen.getByRole('treegrid', {
          name: `${geminiNeonSummary.name} test cases`,
        })
      ).toBeVisible()
    })
    await fireEvent.click(getHydroHit(), { shiftKey: true })
    await waitFor(() => {
      expect(
        screen.getByRole('treegrid', { name: 'Evaluation run comparison' })
      ).toBeVisible()
    })

    await waitFor(() => {
      expect(
        getNeonHit().previousElementSibling?.getAttribute('fill')?.toLowerCase()
      ).toBe(neonInitialFill)
      expect(
        getHydroHit()
          .previousElementSibling?.getAttribute('fill')
          ?.toLowerCase()
      ).toBe(hydroInitialFill)
      expect(
        overviewRegion.querySelector(
          `.eval-pareto-dot__active-ring[data-scatter-active-ring-run-id="${geminiNeonSummary.id}"]`
        )
      ).not.toBeNull()
    })

    const compareHeader = screen.getByRole('region', {
      name: 'Evaluation comparison',
    })
    const baseTrigger = within(compareHeader).getByRole('button', {
      name: `Base ${geminiNeonSummary.name}`,
    })
    const baseGlyph = baseTrigger.querySelector('svg[color], .eval-dot')
    expect(baseGlyph).not.toBeNull()
    const baseProbe = document.createElement('span')
    baseProbe.style.backgroundColor =
      baseGlyph instanceof SVGElement
        ? (baseGlyph.getAttribute('color') ?? '')
        : ((baseGlyph as HTMLElement)?.style.backgroundColor ?? '')
    const baseGlyphColor = baseProbe.style.backgroundColor
    expect(baseGlyphColor).toBeTruthy()

    const compareGrid = screen.getByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    const neonGutter = compareGrid.querySelector(
      `tr[data-eval-compare-row-id="run:case-checkout:${geminiNeonSummary.id}"] .gutter`
    )
    const hydroGutter = compareGrid.querySelector(
      `tr[data-eval-compare-row-id="run:case-checkout:${geminiHydrogenSummary.id}"] .gutter`
    )
    expect(neonGutter?.getAttribute('style')?.toLowerCase()).toContain(
      neonInitialFill!
    )
    expect(hydroGutter?.getAttribute('style')?.toLowerCase()).toContain(
      hydroInitialFill!
    )

    const compareDetails = screen.getByRole('region', {
      name: 'Evaluation comparison details',
    })
    let neonPicker!: HTMLElement
    let hydroPicker!: HTMLElement
    await waitFor(() => {
      neonPicker = within(compareDetails).getAllByRole('button', {
        name: `Colour for ${geminiNeonSummary.name}`,
      })[0]!
      hydroPicker = within(compareDetails).getAllByRole('button', {
        name: `Colour for ${geminiHydrogenSummary.name}`,
      })[0]!
      expect(neonPicker).toBeTruthy()
      expect(hydroPicker).toBeTruthy()
    })
    expect(
      within(compareDetails).queryByRole('button', {
        name: 'Colour for Gemini',
      })
    ).toBeNull()
    const neonPickerColor = (
      neonPicker.querySelector('span') as HTMLElement | null
    )?.style.backgroundColor
    const hydroPickerColor = (
      hydroPicker.querySelector('span') as HTMLElement | null
    )?.style.backgroundColor
    expect(neonPickerColor).toBeTruthy()
    expect(hydroPickerColor).toBeTruthy()
    expect(hydroPickerColor).not.toBe(neonPickerColor)
    expect(baseGlyphColor).toBe(neonPickerColor)

    const baseGradeCard = compareDetails.querySelector(
      '.compare-grade-item[data-is-base="true"]'
    )
    const targetGradeCard = compareDetails.querySelector(
      '.compare-grade-item[data-is-base="false"]'
    )
    expect(baseGradeCard).toHaveTextContent(geminiNeonSummary.name)
    expect(targetGradeCard).toHaveTextContent(geminiHydrogenSummary.name)

    view.unmount()
  })

  it('surfaces turnCount Phase capsules in EvalsWorkspace, expands unified model+tool turns, and hydrates both model and tool payloads in Details', async () => {
    setTestUrl('/evals/run-turn-e2e')
    const baseDetail = makeGpt5Detail()
    const baseCase = baseDetail.cases[0]!
    const baseRes = baseCase.results[0]!
    const templateModel = baseRes.steps[0]!
    const templateTool = baseRes.steps[1]!

    const turnSteps: EvalStep[] = [
      {
        ...templateModel,
        id: 'm-turn-1',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 2,
        name: 'gpt-5',
        input: { kind: 'string', value: 'Find pool bottleneck' },
        output: { kind: 'string', value: 'Checking skill and traces' },
        duration: 400_000_000n,
        totalTokens: 1_500n,
        cost: 0.02,
      },
      {
        ...templateTool,
        id: 't-turn-1a',
        ordinal: 1,
        turnStepID: 'm-turn-1',
        parentStepID: 'm-turn-1',
        depth: 1,
        childCount: 0,
        name: 'skill',
        inputPreview: '{skill: "k8s-triage"}',
        input: { kind: 'string', value: 'k8s-triage' },
        output: { kind: 'string', value: 'loaded k8s-triage checklist' },
        duration: 100_000_000n,
      },
      {
        ...templateTool,
        id: 't-turn-1b',
        ordinal: 2,
        turnStepID: 'm-turn-1',
        parentStepID: 'm-turn-1',
        depth: 1,
        childCount: 0,
        name: 'bash',
        status: 'error',
        hasError: true,
        errorMessage: 'invalid kubeconfig path',
        input: { kind: 'string', value: 'kubectl get pods' },
        output: { kind: 'string', value: 'exit 1' },
        duration: 200_000_000n,
      },
      {
        ...templateModel,
        id: 'm-turn-2',
        ordinal: 3,
        parentStepID: null,
        depth: 0,
        childCount: 0,
        name: 'gpt-5',
        input: { kind: 'string', value: 'Summarize' },
        output: { kind: 'string', value: 'Checkout pool exhausted' },
        duration: 300_000_000n,
      },
    ]

    const fullRun: EvalRunDetail = {
      ...baseDetail,
      id: 'run-turn-e2e',
      name: 'gpt-5 + unified-turns',
      caseCount: 1,
      resultCount: 1,
      cases: [
        {
          ...baseCase,
          id: 'case-turns',
          name: 'turns-e2e-case',
          hasError: true,
          hasToolError: true,
          toolCallCount: 2,
          results: [
            {
              ...baseRes,
              id: 'res-turns',
              caseID: 'case-turns',
              hasToolError: true,
              toolCallCount: 2,
              turnCount: 2,
              turnMask: 'Ea',
              stepCount: turnSteps.length,
              steps: turnSteps,
            },
          ],
        },
      ],
    }

    const strippedRun: EvalRunDetail = {
      ...fullRun,
      cases: fullRun.cases.map(tc => ({
        ...tc,
        results: tc.results.map(res => ({
          ...res,
          steps: [],
        })),
      })),
    }

    const runSummary = {
      ...makeSummaryRuns()[0]!,
      id: 'run-turn-e2e',
      name: 'gpt-5 + unified-turns',
      caseCount: 1,
      resultCount: 1,
      hasToolError: true,
      toolCallCount: 2,
    }

    listEvalRuns.mockResolvedValue([runSummary])
    getEvalRun.mockResolvedValue(strippedRun)
    getEvalStepErrorFacets.mockResolvedValue({
      runIDs: ['run-turn-e2e'],
      toolFacets: [
        {
          kind: 'tool',
          name: 'bash',
          rawName: 'bash',
          caseCount: 1,
          resultCount: 1,
          stepCount: 1,
        },
      ],
      errorPatterns: [],
      matches: [
        {
          runID: 'run-turn-e2e',
          caseID: 'case-turns',
          compareKey: 'case-turns',
          resultID: 'res-turns',
          stepKind: 'tool',
          stepName: 'bash',
          patternKey: 'pat-kube',
          hitCount: 1,
          firstStepID: 't-turn-1b',
          firstStepOrder: 2,
          firstTraceId: null,
          firstSpanId: null,
        },
      ],
    })
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) => {
        const detail = buildCaseDetailFromRuns([fullRun], runIDs, caseID)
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
                payloadsLoaded: false,
              })),
            })),
          })
        }
        return { ...detail, casesByRunID: stripped }
      }
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([fullRun], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    const grid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + unified-turns test cases',
    })

    // Collapsed row shows Phase capsules (error bead + final answer ring) and turnCount = 2.
    const caseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-turns"]'
    )!
    expect(caseRow.querySelector('.eval-steps-cell__count')).toHaveTextContent(
      '2'
    )
    expect(caseRow.querySelectorAll('button.phase-capsule')).toHaveLength(2)
    expect(caseRow.querySelector('button.phase-capsule--error')).not.toBeNull()
    expect(caseRow.querySelector('button.phase-capsule--tool')).not.toBeNull()

    // Filter by failing tool 'bash' -> selects owning root turn row 'm-turn-1' and hydrates BOTH model + attached tools!
    const filterBtn = screen.getByRole('button', { name: 'Case filter' })
    await fireEvent.click(filterBtn)
    const filterPopover = screen.getByRole('group', {
      name: 'Case filter options',
    })
    await fireEvent.click(
      within(filterPopover).getByRole('button', {
        name: 'Failing tool bash [1]',
      })
    )
    await fireEvent.click(filterBtn)

    await waitFor(() => {
      const turn1Row = grid.querySelector<HTMLElement>(
        'tr[data-eval-row-id="case:case-turns:step:m-turn-1"]'
      )
      expect(turn1Row).toHaveAttribute('aria-selected', 'true')
      const turn1Cells = turn1Row!.querySelectorAll('td')
      expect(turn1Cells[0]).toHaveTextContent('skill · bash')
      expect(turn1Cells[0]).not.toHaveTextContent('{skill: "k8s-triage"}')
      expect(turn1Cells[1]).toHaveClass('eval-steps-td')
      expect(turn1Cells[1]).toHaveTextContent('{skill: "k8s-triage"}')
      expect(
        turn1Cells[1]?.querySelector(
          '.eval-steps-cell__preview .value-syntax .detail-code--key'
        )
      ).toHaveTextContent('skill')
      expect(turn1Row?.querySelector('.gutter__dot--leaf')).not.toBeNull()
      expect(
        grid.querySelector(
          'tr[data-eval-row-id="case:case-turns:step:t-turn-1a"]'
        )
      ).toBeNull()
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-turn-e2e',
        'm-turn-1',
        expect.any(AbortSignal)
      )
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-turn-e2e',
        't-turn-1a',
        expect.any(AbortSignal)
      )
      expect(getEvalStep).toHaveBeenCalledWith(
        'run-turn-e2e',
        't-turn-1b',
        expect.any(AbortSignal)
      )
    })

    const detailsRegion = screen.getByRole('region', {
      name: 'Evaluation details',
    })
    await waitFor(() => {
      const stepSection = detailsRegion.querySelector<HTMLElement>(
        '[data-detail-section="detail"]'
      )!
      const toolsSection = detailsRegion.querySelector<HTMLElement>(
        '[data-detail-section="tools"]'
      )!
      expect(stepSection).not.toBeNull()
      expect(toolsSection).not.toBeNull()
      expect(
        within(stepSection).getByText('Checking skill and traces')
      ).toBeVisible()
      const skillCard = toolsSection.querySelector<HTMLElement>(
        '[data-turn-tool-step="t-turn-1a"]'
      )!
      const bashCard = toolsSection.querySelector<HTMLElement>(
        '[data-turn-tool-step="t-turn-1b"]'
      )!
      expect(
        within(skillCard).getByText('loaded k8s-triage checklist')
      ).toBeVisible()
      expect(
        within(bashCard.querySelector('table')!).getByText(
          'invalid kubeconfig path'
        )
      ).toBeVisible()
    })

    view.unmount()
  })

  it('renders EvalRunTree WaterfallTimeRuler Steps header, contiguous Level 2 multi-trial segments, phase capsules with error breaks, and plain Steps fallback on zero steps', async () => {
    const baseDetail = makeGpt5Detail()
    const multiTrialDetail: EvalRunDetail = {
      ...baseDetail,
      id: 'run-level2-bars',
      cases: [
        {
          ...baseDetail.cases[0]!,
          id: 'case-multi-bar',
          name: 'multi-trial-bar-case',
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-m-1',
              repeatIndex: 0,
              turnCount: 3,
              stepCount: 3,
              turnMask: 'tta',
              hasError: false,
              hasToolError: false,
              steps: [],
            },
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-m-2',
              repeatIndex: 1,
              turnCount: 7,
              stepCount: 7,
              turnMask: 'tttEtta',
              hasError: true,
              hasToolError: true,
              steps: [],
            },
          ],
        },
      ],
    }

    const onRequestCaseSteps = vi.fn()
    const view = renderWithContexts(EvalRunTree, {
      run: multiTrialDetail,
      runColor: '#68a5d5',
      onRequestCaseSteps,
    })

    const grid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    // Max top-level case step count = 10 -> targetTickCount 2 fallback -> ticks 0, 5, 10 plus trailing Steps label.
    const stepsHeader = within(grid).getByRole('columnheader', {
      name: /steps/i,
    })
    expect(
      [...stepsHeader.querySelectorAll('.waterfall-time-ruler__label')].map(
        el => el.textContent?.trim()
      )
    ).toEqual(['0', '5', '10'])
    expect(
      stepsHeader.querySelector('.eval-steps-ruler-heading')
    ).toHaveTextContent('Steps')
    await fireEvent.click(
      within(stepsHeader).getByRole('button', { name: /steps/i })
    )
    expect(stepsHeader).toHaveAttribute('aria-sort', 'descending')

    const caseRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-multi-bar"]'
    )!
    expect(caseRow.querySelectorAll('td')[1]).not.toHaveClass('text-right')
    expect(caseRow.querySelector('.eval-steps-bar')).toHaveClass(
      'eval-steps-bar--contiguous'
    )
    const trialSegs = [
      ...caseRow.querySelectorAll<HTMLButtonElement>(
        'button.eval-steps-bar__seg'
      ),
    ]
    expect(trialSegs).toHaveLength(2)
    expect(trialSegs[0]).toHaveAttribute(
      'aria-label',
      'Trial 2 · 7 steps (error)'
    )
    expect(trialSegs[1]).toHaveAttribute('aria-label', 'Trial 1 · 3 steps')
    expect(trialSegs[0]!.style.getPropertyValue('--bar-color')).toBe('#68a5d5')
    expect(trialSegs[1]!.style.getPropertyValue('--bar-color')).toBe('#68a5d5')
    expect(trialSegs[0]).toHaveClass('eval-steps-bar__seg--error')
    expect(
      trialSegs[0]!.querySelectorAll('.eval-steps-bar__tick')
    ).toHaveLength(1)
    expect(caseRow.querySelector('.eval-steps-cell__count')).toHaveTextContent(
      '10'
    )

    // Collapse case first, then click Trial 2 segment -> expands case and selects Trial 2 row.
    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Collapse multi-trial-bar-case, 2 repeats',
      })
    )
    expect(
      grid.querySelector(
        'tr[data-eval-row-id="case:case-multi-bar:rep:res-m-2"]'
      )
    ).toBeNull()
    await fireEvent.click(trialSegs[0]!)
    const trial1Row = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-multi-bar:rep:res-m-1"]'
    )!
    const trial2Row = grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-multi-bar:rep:res-m-2"]'
    )!
    expect(trial1Row.querySelectorAll('button.phase-capsule')).toHaveLength(1)
    expect(trial2Row).toHaveAttribute('aria-selected', 'true')
    expect(
      trial2Row.querySelector('.eval-steps-cell__count')
    ).toHaveTextContent('7')
    const trial2Capsules = [
      ...trial2Row.querySelectorAll<HTMLButtonElement>('button.phase-capsule'),
    ]
    expect(
      trial2Capsules.map(el =>
        el.classList.contains('phase-capsule--error') ? 'error' : 'tool'
      )
    ).toEqual(['tool', 'error', 'tool'])

    // Clicking unhydrated error capsule triggers hydration and selects the failed turn once hydrated.
    await fireEvent.click(trial2Capsules[1]!)
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      'run-level2-bars',
      'case-multi-bar'
    )
    const templateStep = baseDetail.cases[0]!.results[0]!.steps[0]!
    const hydratedMultiTrialDetail: EvalRunDetail = {
      ...multiTrialDetail,
      cases: [
        {
          ...multiTrialDetail.cases[0]!,
          results: [
            multiTrialDetail.cases[0]!.results[0]!,
            {
              ...multiTrialDetail.cases[0]!.results[1]!,
              steps: Array.from({ length: 7 }, (_, idx) => ({
                ...templateStep,
                id: `m2-st-${idx}`,
                ordinal: idx,
                kind: idx === 3 ? 'tool' : 'model',
                name: idx === 3 ? 'bash' : 'gpt-5',
                hasError: idx === 3,
                errorMessage: idx === 3 ? 'boom' : null,
              })),
            },
          ],
        },
      ],
    }
    await view.rerender({
      component: EvalRunTree,
      componentProps: {
        run: hydratedMultiTrialDetail,
        runColor: '#68a5d5',
        onRequestCaseSteps,
      },
    })
    expect(
      grid.querySelector(
        'tr[data-eval-row-id="case:case-multi-bar:rep:res-m-2:step:m2-st-3"]'
      )
    ).toHaveAttribute('aria-selected', 'true')

    view.unmount()

    const zeroDetail: EvalRunDetail = {
      ...baseDetail,
      id: 'run-zero-steps',
      cases: [
        {
          ...baseDetail.cases[0]!,
          id: 'case-zero',
          results: [
            {
              ...baseDetail.cases[0]!.results[0]!,
              id: 'res-zero',
              turnCount: 0,
              stepCount: 0,
              steps: [],
            },
          ],
        },
      ],
    }
    const zeroView = renderWithContexts(EvalRunTree, {
      run: zeroDetail,
    })
    const zeroGrid = screen.getByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    const zeroStepsHeader = within(zeroGrid).getByRole('columnheader', {
      name: /steps/i,
    })
    expect(zeroStepsHeader.querySelector('.waterfall-time-ruler')).toBeNull()
    expect(zeroStepsHeader).toHaveTextContent('Steps')
    zeroView.unmount()
  })

  it('persists one active open case per scope in eval-collapse-store across run switches and Single/Compare toggles', async () => {
    setTestUrl('/evals/run-gpt5')
    const [gpt5Summary] = makeSummaryRuns()
    const claudeSummary: EvalRunSummary = {
      ...gpt5Summary!,
      id: 'run-claude',
      name: 'claude-sonnet + viewer',
      model: 'claude-sonnet-4',
    }
    const gpt5Detail: EvalRunDetail = {
      ...makeGpt5Detail(),
      comparableRunIDs: [claudeSummary.id],
    }
    const claudeDetail: EvalRunDetail = {
      ...gpt5Detail,
      id: claudeSummary.id,
      name: claudeSummary.name,
      model: claudeSummary.model,
      comparableRunIDs: [gpt5Summary!.id],
    }
    const runs = [gpt5Summary!, claudeSummary!]

    listEvalRuns.mockResolvedValue(runs)
    getEvalRun.mockImplementation(async (id: string) =>
      stripRunToView(id === claudeSummary!.id ? claudeDetail : gpt5Detail)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([gpt5Detail, claudeDetail], runIDs, caseID)
    )
    getEvalStep.mockImplementation(
      async (runID: string | undefined, stepID: string) =>
        buildStepDetailFromRuns([gpt5Detail, claudeDetail], runID, stepID)
    )

    const view = renderWithContexts(EvalsWorkspace)
    const gpt5Grid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })

    // Expand k>1 case-retry first, then expanding k=1 case-checkout auto-folds case-retry and opens case-checkout.
    const retryCompareBtn = within(
      gpt5Grid.querySelector<HTMLElement>(
        'tr[data-eval-row-id="case:case-retry"]'
      )!
    ).getByRole('button', { name: 'Expand payment-retry-storm, 3 repeats' })
    await fireEvent.click(retryCompareBtn)
    expect(
      gpt5Grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).not.toBeNull()
    const checkoutRow = gpt5Grid.querySelector<HTMLElement>(
      'tr[data-eval-row-id="case:case-checkout"]'
    )!
    await fireEvent.click(
      within(checkoutRow).getByRole('button', {
        name: 'Expand checkout-500-spike, 3 steps',
      })
    )
    await waitFor(() => {
      expect(
        gpt5Grid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
        )
      ).not.toBeNull()
    })
    expect(
      gpt5Grid.querySelector('tr[data-eval-row-id="case:case-retry:rep:rep-1"]')
    ).toBeNull()

    // Switch to claude-sonnet + viewer and back -> gpt-5 scope remembers open case-checkout cleanly.
    await fireEvent.click(
      screen.getByRole('button', { name: /^claude-sonnet \+ viewer / })
    )
    await screen.findByRole('treegrid', {
      name: 'claude-sonnet + viewer test cases',
    })
    await fireEvent.click(
      screen.getByRole('button', { name: /^gpt-5 \+ desktop-viewer / })
    )
    const gpt5GridAgain = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    await waitFor(() => {
      expect(
        gpt5GridAgain.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
        )
      ).not.toBeNull()
    })

    // Enter Compare mode -> opens ONLY 1 Test case at a time and remembers expanded Compare case when exiting/re-entering.
    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare claude-sonnet + viewer' })
    )
    const compareGrid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    await waitFor(() => {
      expect(
        compareGrid.querySelector(
          'tr[data-eval-compare-row-id="run:case-checkout:run-gpt5"]'
        )
      ).not.toBeNull()
    })
    expect(
      compareGrid.querySelector(
        'tr[data-eval-compare-row-id="run:case-dns:run-gpt5"]'
      )
    ).toBeNull()

    const dnsCompareRow = compareGrid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:case-dns"]'
    )!
    await fireEvent.click(
      within(dnsCompareRow).getByRole('button', {
        name: 'Expand coredns-upstream-drop, 2 runs',
      })
    )
    expect(
      compareGrid.querySelector(
        'tr[data-eval-compare-row-id="run:case-dns:run-gpt5"]'
      )
    ).not.toBeNull()
    expect(
      compareGrid.querySelector(
        'tr[data-eval-compare-row-id="run:case-checkout:run-gpt5"]'
      )
    ).toBeNull()

    await fireEvent.click(
      screen.getByRole('button', { name: /^Exit compare mode/ })
    )
    const backSingleGrid = await screen.findByRole('treegrid', {
      name: 'gpt-5 + desktop-viewer test cases',
    })
    await waitFor(() => {
      expect(
        backSingleGrid.querySelector(
          'tr[data-eval-row-id="case:case-checkout:step:st-1"]'
        )
      ).not.toBeNull()
    })

    await fireEvent.click(
      screen.getByRole('checkbox', { name: 'Compare claude-sonnet + viewer' })
    )
    const backCompareGrid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    await waitFor(() => {
      expect(
        backCompareGrid.querySelector(
          'tr[data-eval-compare-row-id="run:case-dns:run-gpt5"]'
        )
      ).not.toBeNull()
    })
    expect(
      backCompareGrid.querySelector(
        'tr[data-eval-compare-row-id="run:case-checkout:run-gpt5"]'
      )
    ).toBeNull()

    view.unmount()
  })

  it('defaults fourth Single-Run column via Cost -> Tokens -> Duration fallback when Cost or Tokens are absent', async () => {
    const [baseSummary] = makeSummaryRuns()
    const baseDetail = makeGpt5Detail()
    const stripMetrics = (
      keepTokens: boolean,
      keepDuration: boolean
    ): EvalRunDetail => ({
      ...baseDetail,
      id: keepTokens ? 'run-tokens-only' : 'run-duration-only',
      name: keepTokens ? 'tokens-only-run' : 'duration-only-run',
      cost: null,
      costCurrency: null,
      inputTokens: keepTokens ? baseDetail.inputTokens : null,
      outputTokens: keepTokens ? baseDetail.outputTokens : null,
      totalTokens: keepTokens ? baseDetail.totalTokens : null,
      duration: keepDuration ? baseDetail.duration : null,
      cases: baseDetail.cases.map(tc => ({
        ...tc,
        results: tc.results.map(res => ({
          ...res,
          cost: null,
          costCurrency: null,
          inputTokens: keepTokens ? res.inputTokens : null,
          outputTokens: keepTokens ? res.outputTokens : null,
          totalTokens: keepTokens ? res.totalTokens : null,
          duration: keepDuration ? res.duration : null,
          steps: [],
        })),
      })),
    })

    const tokensDetail = stripMetrics(true, true)
    const durDetail = stripMetrics(false, true)
    const tokensSummary: EvalRunSummary = {
      ...baseSummary,
      id: tokensDetail.id,
      name: tokensDetail.name,
      cost: null,
      costCurrency: null,
    }
    const durSummary: EvalRunSummary = {
      ...baseSummary,
      id: durDetail.id,
      name: durDetail.name,
      cost: null,
      costCurrency: null,
      inputTokens: null,
      outputTokens: null,
      totalTokens: null,
    }

    listEvalRuns.mockResolvedValue([tokensSummary, durSummary])
    getEvalRun.mockImplementation(async (id: string) =>
      id === durSummary.id
        ? stripRunToView(durDetail)
        : stripRunToView(tokensDetail)
    )
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) =>
        buildCaseDetailFromRuns([tokensDetail, durDetail], runIDs, caseID)
    )

    setTestUrl(`/evals/${tokensSummary.id}`)
    const view = renderWithContexts(EvalsWorkspace)
    const tokensGrid = await screen.findByRole('treegrid', {
      name: 'tokens-only-run test cases',
    })
    expect(headerNamesFromGrid(tokensGrid)).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Tokens',
    ])

    await fireEvent.click(
      screen.getByRole('button', { name: /^duration-only-run / })
    )
    const durGrid = await screen.findByRole('treegrid', {
      name: 'duration-only-run test cases',
    })
    expect(headerNamesFromGrid(durGrid)).toEqual([
      'Test case',
      'Steps',
      'reward',
      'Duration',
    ])

    view.unmount()
  })

  it('re-hydrates an unhydrated multi-repeat case when reopened with an expanded repeat in openInnerKeys', async () => {
    const baseDetail = makeGpt5Detail()
    const repeatRun: EvalRunDetail = {
      ...baseDetail,
      id: 'run-reopen-repeat',
      name: 'reopen-repeat-run',
      repeatCount: 2,
      cases: [
        {
          ...baseDetail.cases[1]!,
          id: 'case-reopen-rep',
          name: 'reopen-rep-case',
          results: baseDetail.cases[1]!.results.slice(0, 2).map((res, idx) => ({
            ...res,
            id: `reopen-r-${idx + 1}`,
            caseID: 'case-reopen-rep',
            repeatIndex: idx,
            stepCount: 3,
            steps: [],
          })),
        },
      ],
    }

    const onRequestCaseSteps = vi.fn()
    const view = renderWithContexts(EvalRunTree, {
      run: repeatRun,
      hasActiveSearch: false,
      onRequestCaseSteps,
    })

    const rep1Row = document.querySelector(
      'tr[data-eval-row-id="case:case-reopen-rep:rep:reopen-r-1"]'
    ) as HTMLElement
    await fireEvent.click(
      within(rep1Row).getByRole('button', { name: 'Expand Trial 1, 3 steps' })
    )
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      repeatRun.id,
      'case-reopen-rep'
    )

    const caseRow = document.querySelector(
      'tr[data-eval-row-id="case:case-reopen-rep"]'
    ) as HTMLElement
    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Collapse reopen-rep-case, 2 repeats',
      })
    )
    onRequestCaseSteps.mockClear()

    await fireEvent.click(
      within(caseRow).getByRole('button', {
        name: 'Expand reopen-rep-case, 2 repeats',
      })
    )
    expect(onRequestCaseSteps).toHaveBeenCalledWith(
      repeatRun.id,
      'case-reopen-rep'
    )

    view.unmount()
  })

  it('resolves 3-run compare target and caseID when absent from baseRun or targetRuns[0] and keeps vs picker + Retry on detail error', async () => {
    const template = makeGpt5Detail()
    const [baseSumTemplate] = makeSummaryRuns()

    const makeCaseItem = (
      id: string,
      sourceCaseID: string,
      name: string,
      ordinal: number,
      output: string
    ): EvalRunDetail['cases'][number] => ({
      ...template.cases[0]!,
      id,
      sourceCaseID,
      name,
      ordinal,
      results: [
        {
          ...template.cases[0]!.results[0]!,
          id: `res-${id}`,
          caseID: id,
          output: { kind: 'string', value: output },
          steps: [],
        },
      ],
    })

    const baseDetail: EvalRunDetail = {
      ...template,
      id: 'run-base-sparse',
      name: 'base-sparse',
      model: 'gpt-5',
      comparableRunIDs: ['run-t1-sparse', 'run-t2-sparse'],
      cases: [
        makeCaseItem('b-a', 'src-a', 'case-a', 0, 'base output a'),
        makeCaseItem('b-b', 'src-b', 'case-b', 1, 'base output b'),
      ],
    }
    const t1Detail: EvalRunDetail = {
      ...template,
      id: 'run-t1-sparse',
      name: 'target-1-sparse',
      model: 'claude-sonnet',
      comparableRunIDs: ['run-base-sparse', 'run-t2-sparse'],
      cases: [makeCaseItem('t1-a', 'src-a', 'case-a', 0, 't1 output a')],
    }
    const t2Detail: EvalRunDetail = {
      ...template,
      id: 'run-t2-sparse',
      name: 'target-2-sparse',
      model: 'o3-mini',
      comparableRunIDs: ['run-base-sparse', 'run-t1-sparse'],
      cases: [
        makeCaseItem('t2-a', 'src-a', 'case-a', 0, 't2 output a'),
        makeCaseItem('t2-b', 'src-b', 'case-b', 1, 't2 output b'),
        makeCaseItem('t2-c', 'src-c', 'case-c', 2, 't2 only output c'),
      ],
    }
    const summaries: EvalRunSummary[] = [baseDetail, t1Detail, t2Detail].map(
      detail => ({
        ...baseSumTemplate,
        id: detail.id,
        name: detail.name,
        model: detail.model,
        caseCount: detail.cases.length,
        resultCount: detail.cases.length,
      })
    )

    let failCaseC = false
    listEvalRuns.mockResolvedValue(summaries)
    getEvalRun.mockImplementation(async (id: string) => {
      if (id === t1Detail.id) return stripRunToView(t1Detail)
      if (id === t2Detail.id) return stripRunToView(t2Detail)
      return stripRunToView(baseDetail)
    })
    getEvalCase.mockImplementation(
      async (runIDs: readonly string[], caseID: string) => {
        if (failCaseC) {
          throw new JsonRpcError(-32004, 'case not found')
        }
        const detail = buildCaseDetailFromRuns(
          [baseDetail, t1Detail, t2Detail],
          runIDs,
          caseID
        )
        if (detail.casesByRunID.size === 0) {
          throw new JsonRpcError(-32004, 'case not found')
        }
        return detail
      }
    )

    setTestUrl('/evals/run-base-sparse?compare=run-t1-sparse,run-t2-sparse')
    const view = renderWithContexts(EvalsWorkspace)

    const grid = await screen.findByRole('treegrid', {
      name: 'Evaluation run comparison',
    })
    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-base-sparse', 'run-t1-sparse'],
        'b-a',
        expect.anything()
      )
    })

    // Focus target-1 explicitly via vs picker on case-a.
    const vsTrigger = await screen.findByRole('button', {
      name: 'Compared model target-1-sparse',
    })
    await fireEvent.click(vsTrigger)
    const vsMenu = screen.getByRole('group', {
      name: 'Comparison model options',
    })
    await fireEvent.click(
      within(vsMenu).getByRole('button', { name: 'vs target-1-sparse' })
    )

    // Click case-c (absent from both baseRun and target-1, present only in target-2 with id t2-c).
    // activeCompareTargetRunID must fall back to target-2 and request its UUID t2-c.
    getEvalCase.mockClear()
    const caseCRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:t2-c"]'
    )!
    await fireEvent.click(caseCRow)
    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-base-sparse', 'run-t2-sparse'],
        't2-c',
        expect.anything()
      )
    })
    expect(await screen.findByText('t2 only output c')).toBeVisible()

    // Click case-b (present in baseRun and target-2, absent from focused target-1):
    // because baseRun has case-b, focused target-1 stays selected and base UUID b-b resolves cleanly.
    getEvalCase.mockClear()
    const caseBRow = grid.querySelector<HTMLElement>(
      'tr[data-eval-compare-row-id="case:b-b"]'
    )!
    await fireEvent.click(caseBRow)
    await waitFor(() => {
      expect(getEvalCase).toHaveBeenCalledWith(
        ['run-base-sparse', 'run-t1-sparse'],
        'b-b',
        expect.anything()
      )
    })

    // When getEvalCase fails for a selected case and clears displayedCase, EvalCompareDetails keeps its vs picker and Retry banner.
    failCaseC = true
    await fireEvent.click(caseCRow)
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent('Could not load test case details.')
    expect(within(alert).getByRole('button', { name: 'Retry' })).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Compared model target-2-sparse' })
    ).toBeVisible()

    view.unmount()
  })

  it('resolves icons for grok, kimi, perplexity/sonar, nova, and phi while rendering fallback dots for icon-less models', () => {
    for (const model of [
      'xai/grok-4',
      'moonshot/kimi-k2',
      'perplexity/sonar-pro',
      'sonar-reasoning',
      'amazon/nova-pro',
      'microsoft/phi-4',
    ]) {
      expect(hasEvalFamilyIcon(model)).toBe(true)
    }

    for (const model of [
      'minimax/minimax-m2.5',
      'zhipu/glm-4.7',
      'cohere/command-r',
      'acme/custom-model',
      null,
    ]) {
      expect(hasEvalFamilyIcon(model)).toBe(false)
      const view = renderWithContexts(EvalFamilyIcon, {
        model,
        color: '#68a5d5',
        fallbackDot: true,
      })
      const dot = view.container.querySelector('.eval-dot')
      expect(dot).not.toBeNull()
      view.unmount()
    }
  })
})
