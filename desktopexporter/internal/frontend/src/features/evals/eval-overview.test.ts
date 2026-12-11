import { describe, expect, it } from 'vitest'
import type { EvalOverviewCase, EvalRunSummary } from '@/types/eval-types'
import { evalCardBadgeText } from './eval-format'
import {
  EVAL_OVERVIEW_METRIC_HELP,
  buildParetoScatterData,
  computeParetoFrontier,
  computeParetoLabelLayout,
  filterHardestCases,
  formatOutcomeVerdict,
  formatOverviewAxisTick,
  overviewCaseDisplayTitle,
  overviewCaseDot,
  resolveDurationAxisUnit,
  resolveOverviewCurrencyMode,
  resolveOverviewDatasetScope,
  sortHardestCases,
  validateCompareLaunchFromOverview,
} from './eval-overview'

function makeRun(overrides: Partial<EvalRunSummary> = {}): EvalRunSummary {
  return {
    id: 'run-1',
    dataset: 'orca-bench-rca',
    name: 'claude-sonnet-4-6',
    source: 'harbor',
    sourceEvalID: null,
    model: 'claude-sonnet-4-6',
    agent: null,
    promptVariant: null,
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: null,
    endTime: null,
    duration: 12_000_000_000n,
    inputTokens: null,
    outputTokens: null,
    totalTokens: null,
    cost: 0.4,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: 10,
    resultCount: 30,
    repeatCount: 3,
    minRepeats: 3,
    maxRepeats: 3,
    repeatScope: 'uniform',
    passedCount: 6,
    failedCount: 4,
    errorCount: 0,
    hasPassRule: true,
    hasError: false,
    passRate: 0.6,
    passAt1: 0.72,
    passPowK: 0.6,
    passAtK: 0.85,
    toolCallCount: 12,
    hasToolError: false,
    primaryMetric: { name: 'reward', meanScore: 0.6 },
    ...overrides,
  }
}

function makeCase(overrides: Partial<EvalOverviewCase> = {}): EvalOverviewCase {
  return {
    canonicalCaseKey: 'case-1',
    sourceCaseID: 'case-1',
    caseName: 'Checkout timeout retry loop',
    minOrdinal: 0,
    runCount: 4,
    evaluatedRunCount: 4,
    passedAllRuns: 1,
    passedAnyRuns: 2,
    failedAllRuns: 2,
    errorRuns: 0,
    totalTrials: 12,
    passedTrials: 4,
    failedTrials: 8,
    errorTrials: 0,
    ungradedTrials: 0,
    passAt1: 0.3333,
    passPowK: 0.25,
    passAtK: 0.5,
    meanScore: 0.4,
    meanCost: 0.22,
    costCurrency: 'USD',
    meanDuration: 8_500_000_000n,
    meanToolCalls: 4.5,
    ...overrides,
  }
}

describe('eval-overview', () => {
  it('exposes exact plain-language copy for Pass^k, Pass@1, and Pass@k', () => {
    expect(EVAL_OVERVIEW_METRIC_HELP).toEqual({
      passPowK: 'Tasks that passed every repeat (all k tries in a row).',
      passAt1: 'Average share of individual tries that passed.',
      passAtK: 'Tasks that passed at least one repeat (best of k tries).',
    })
  })

  it('resolves dataset scope from active drawer filters or switcher override', () => {
    const runs = [
      makeRun({ id: 'r1', dataset: 'dataset-a' }),
      makeRun({ id: 'r2', dataset: 'dataset-b' }),
    ]

    expect(resolveOverviewDatasetScope(runs, [], null)).toEqual({
      activeDatasets: ['dataset-a'],
      availableSwitchDatasets: ['dataset-a', 'dataset-b'],
      title: 'dataset-a',
    })

    expect(resolveOverviewDatasetScope(runs, [], 'dataset-b')).toEqual({
      activeDatasets: ['dataset-b'],
      availableSwitchDatasets: ['dataset-a', 'dataset-b'],
      title: 'dataset-b',
    })

    expect(
      resolveOverviewDatasetScope(runs, ['dataset-b'], 'dataset-a')
    ).toEqual({
      activeDatasets: ['dataset-b'],
      availableSwitchDatasets: [],
      title: 'dataset-b',
    })
  })

  it('computes Pareto frontier keeping cost-accuracy optimal points and same-point ties', () => {
    const { frontier, line } = computeParetoFrontier([
      { id: 'cheap-low', x: 0.1, y: 40 },
      { id: 'dominated-1', x: 0.2, y: 35 },
      { id: 'tie-a', x: 0.3, y: 70 },
      { id: 'tie-b', x: 0.3, y: 70 },
      { id: 'dominated-2', x: 0.3, y: 65 },
      { id: 'best-high', x: 0.8, y: 90 },
      { id: 'dominated-3', x: 0.9, y: 85 },
    ])

    expect(frontier.map(p => p.id)).toEqual([
      'cheap-low',
      'tie-a',
      'tie-b',
      'best-high',
    ])
    expect(line.map(p => p.id)).toEqual(['cheap-low', 'tie-a', 'best-high'])
  })

  it('builds scatter data with omitted run counts, repeat badges, and axis switches', () => {
    const runs = [
      makeRun({
        id: 'r1',
        name: 'haiku',
        cost: 0.15,
        duration: 4_000_000_000n,
        passPowK: 0.5,
        passAt1: 0.65,
        passAtK: 0.8,
      }),
      makeRun({
        id: 'r2',
        name: 'sonnet',
        cost: 0.6,
        duration: 18_000_000_000n,
        repeatScope: 'partial',
        minRepeats: 1,
        maxRepeats: 3,
        passPowK: 0.78,
        passAt1: 0.84,
        passAtK: 0.92,
      }),
      makeRun({
        id: 'r-no-cost',
        name: 'missing-cost',
        cost: null,
        duration: 6_000_000_000n,
      }),
      makeRun({
        id: 'r-ungraded',
        name: 'ungraded',
        hasPassRule: false,
        passRate: null,
        passPowK: null,
        passAt1: null,
        passAtK: null,
        cost: 0.2,
      }),
    ]

    const costPowK = buildParetoScatterData({
      runs,
      yMetric: 'passPowK',
      xMetric: 'cost',
    })
    expect(costPowK.points.map(p => p.runID)).toEqual(['r1', 'r2'])
    expect(costPowK.points[0]?.y).toBeCloseTo(50)
    expect(costPowK.points[1]?.repeatBadge).toBe('k=1..3 partial')
    expect(costPowK.omittedCount).toBe(2)
    expect(costPowK.ungradedCount).toBe(1)
    expect(costPowK.missingXCount).toBe(1)
    expect(costPowK.yAxisLabel).toBe('Pass^k (%)')
    expect(costPowK.xAxisLabel).toBe('Cost (USD)')

    const durationAt1 = buildParetoScatterData({
      runs,
      yMetric: 'passAt1',
      xMetric: 'duration',
    })
    expect(durationAt1.points.map(p => p.runID)).toEqual([
      'r1',
      'r2',
      'r-no-cost',
    ])
    expect(durationAt1.omittedCount).toBe(1)
    expect(durationAt1.yAxisLabel).toBe('Pass@1 (%)')
    expect(durationAt1.xAxisLabel).toBe('Duration (s)')
    expect(durationAt1.points[0]?.y).toBeCloseTo(65)
    expect(durationAt1.points[0]?.x).toBe(4)
  })

  it('flags mixed currencies cleanly on cost scatter mode', () => {
    const runs = [
      makeRun({ id: 'r1', cost: 0.5, costCurrency: 'USD' }),
      makeRun({ id: 'r2', cost: 0.4, costCurrency: 'EUR' }),
    ]
    const mode = resolveOverviewCurrencyMode(runs)
    expect(mode).toEqual({ kind: 'mixed' })

    const model = buildParetoScatterData({
      runs,
      yMetric: 'passPowK',
      xMetric: 'cost',
    })
    expect(model.hasMixedCurrencies).toBe(true)
    expect(model.points).toHaveLength(0)
    expect(model.mixedCurrencyCount).toBe(2)
  })

  it('chooses non-overlapping direct labels on close Pareto points', () => {
    const layout = computeParetoLabelLayout({
      points: [
        {
          runID: 'r1',
          label: 'claude-sonnet-4-6',
          isFrontier: true,
          xPx: 200,
          yPx: 110,
        },
        {
          runID: 'r2',
          label: 'gpt-5-mini',
          isFrontier: true,
          xPx: 204,
          yPx: 112,
        },
      ],
      width: 560,
      height: 280,
    })

    expect(layout).toHaveLength(2)
    expect(
      layout[0]!.y !== layout[1]!.y ||
        layout[0]!.textAnchor !== layout[1]!.textAnchor
    ).toBe(true)
  })

  it('validates staged runs for launching Compare mode', () => {
    const runs = [
      makeRun({ id: 'r1', dataset: 'orca' }),
      makeRun({ id: 'r2', dataset: 'orca' }),
      makeRun({ id: 'r3', dataset: 'other' }),
    ]

    expect(validateCompareLaunchFromOverview(['r1'], runs)).toEqual({
      ok: false,
      message: 'Select at least 2 visible runs in the scatter plot to compare.',
    })
    expect(validateCompareLaunchFromOverview(['r1', 'r3'], runs)).toEqual({
      ok: false,
      message: 'Only runs from the same dataset can be compared together.',
    })
    expect(validateCompareLaunchFromOverview(['r1', 'r2'], runs)).toEqual({
      ok: true,
      baseRunID: 'r1',
      targetRunIDs: ['r2'],
    })
  })

  it('filters and sorts hardest cases keeping nulls last', () => {
    const cases = [
      makeCase({
        canonicalCaseKey: 'c-null',
        caseName: 'Ungraded case',
        passPowK: null,
        passAt1: null,
        errorRuns: 0,
      }),
      makeCase({
        canonicalCaseKey: 'c-hard',
        caseName: 'Timeout spike',
        passPowK: 0.1,
        passAt1: 0.2,
        errorRuns: 1,
        errorTrials: 2,
      }),
      makeCase({
        canonicalCaseKey: 'c-mid',
        caseName: 'Partial flake',
        passPowK: 0.5,
        passAt1: 0.75,
        errorRuns: 0,
      }),
    ]

    expect(
      filterHardestCases(cases, 'lowPass').map(c => c.canonicalCaseKey)
    ).toEqual(['c-hard'])
    expect(
      filterHardestCases(cases, 'hasErrors').map(c => c.canonicalCaseKey)
    ).toEqual(['c-hard'])

    expect(
      sortHardestCases(cases, { field: 'passPowK', direction: 'asc' }).map(
        c => c.canonicalCaseKey
      )
    ).toEqual(['c-hard', 'c-mid', 'c-null'])

    expect(
      sortHardestCases(cases, { field: 'passPowK', direction: 'desc' }).map(
        c => c.canonicalCaseKey
      )
    ).toEqual(['c-mid', 'c-hard', 'c-null'])
  })

  it('formats dots, verdicts, ticks, titles, and partial card badges', () => {
    const unit = resolveDurationAxisUnit([12_000_000_000n])
    expect(
      formatOverviewAxisTick(
        0.45,
        'cost',
        { kind: 'single', currency: 'USD' },
        unit
      )
    ).toBe('$0.45')
    expect(formatOverviewAxisTick(12, 'duration', { kind: 'none' }, unit)).toBe(
      '12s'
    )

    expect(overviewCaseDot(makeCase({ errorRuns: 1, passPowK: 0.8 }))).toBe(
      'fail'
    )
    expect(overviewCaseDot(makeCase({ errorRuns: 0, passPowK: 0.5 }))).toBe(
      'warn'
    )
    expect(overviewCaseDot(makeCase({ errorRuns: 0, passPowK: 1 }))).toBe(
      'pass'
    )

    expect(
      overviewCaseDisplayTitle({
        canonicalCaseKey: 'key-1',
        sourceCaseID: 'src-1',
        caseName: null,
      })
    ).toBe('src-1')

    expect(
      formatOutcomeVerdict({
        trialCount: 3,
        passedTrials: 2,
        errorTrials: 1,
        ungradedTrials: 0,
        passedAll: false,
        passedAny: true,
      })
    ).toEqual({ dot: 'fail', text: '1/3 err' })

    expect(
      evalCardBadgeText(
        makeRun({
          caseCount: 10,
          passedCount: 6,
          repeatScope: 'partial',
          repeatCount: null,
        })
      )
    ).toBe('[6/10 pass · partial]')
  })
})
