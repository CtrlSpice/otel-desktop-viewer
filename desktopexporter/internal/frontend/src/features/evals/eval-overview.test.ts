import { describe, expect, it } from 'vitest'
import { scaleSymlog } from 'd3-scale'
import type {
  EvalOverviewCase,
  EvalOverviewSummary,
  EvalRunSummary,
} from '@/types/eval-types'
import { evalCardBadgeText, evalCardBadgeTitle } from './eval-format'
import {
  EVAL_OVERVIEW_METRIC_HELP,
  EVAL_OVERVIEW_Y_OPTIONS,
  MAX_COMPARE_RUNS,
  UNKNOWN_MODEL_FAMILY_LABEL,
  buildEvalOverviewSummaryRows,
  buildOverviewLegendModel,
  buildParetoScatterData,
  computeParetoFrontier,
  computeParetoLabelLayout,
  computeParetoLinearTicks,
  computeParetoLogTicks,
  computeParetoXDomain,
  hasOverviewRepeats,
  computePositiveMedian,
  defaultParetoXMetric,
  defaultParetoXScaleMode,
  extractEvalRunReasoningEffort,
  filterHardestCases,
  filterOverviewRunsByLegend,
  formatOutcomeVerdict,
  formatOverviewAxisTick,
  formatOverviewLegendFooter,
  formatOverviewSliceValueSummary,
  overviewCaseDisplayTitle,
  overviewCaseDot,
  resolveBrushedCompareSelection,
  resolveDurationAxisUnit,
  resolveLegendFamilyClick,
  resolveNearestParetoPointID,
  resolveOverviewCurrencyMode,
  resolveOverviewDatasetScope,
  resolveSymlogConstant,
  sortHardestCases,
  summarizeFilteredOverviewRuns,
  validateCompareLaunchFromOverview,
} from './eval-overview'
import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
import {
  EVAL_FAMILY_COLOR_SCOPE,
  defaultEvalRunColor,
  evalFamilyColor,
  evalFamilyColorIdentity,
} from './eval-compare'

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

    const partialRun = makeRun({
      caseCount: 10,
      passedCount: 6,
      repeatScope: 'partial',
      repeatCount: null,
    })
    expect(evalCardBadgeText(partialRun)).toBe('[60% · 6/10]')
    expect(evalCardBadgeTitle(partialRun)).toBe('6/10 passed · partial repeats')
  })

  it('auto-selects log vs linear X scale, derives symlog constants, and avoids overlapping log ticks', () => {
    expect(computePositiveMedian([0, 0.02, 0.4, 340])).toBeCloseTo(0.4)
    expect(computePositiveMedian([0, 0])).toBeNull()

    expect(defaultParetoXScaleMode([0, 0.02, 0.4, 340])).toBe('log')
    expect(defaultParetoXScaleMode([0.1, 0.14, 0.18, 0.25])).toBe('linear')
    expect(defaultParetoXScaleMode([0, 0])).toBe('linear')

    const secUnit = resolveDurationAxisUnit([12_000_000_000n])
    const usdConstant = resolveSymlogConstant(
      [0, 0.02, 0.4, 340],
      'cost',
      secUnit
    )
    expect(usdConstant).toBe(0.05)

    const ticksWide = computeParetoLogTicks(
      340,
      340 * 1.15,
      usdConstant,
      'cost',
      { kind: 'single', currency: 'USD' },
      secUnit,
      640
    )
    expect(ticksWide).toEqual([0, 0.05, 0.5, 5, 50])
    expect(
      ticksWide.map(v =>
        formatOverviewAxisTick(
          v,
          'cost',
          { kind: 'single', currency: 'USD' },
          secUnit
        )
      )
    ).toEqual(['$0', '$0.05', '$0.50', '$5', '$50'])

    const ticksUpTo500 = computeParetoLogTicks(
      500,
      500 * 1.15,
      usdConstant,
      'cost',
      { kind: 'single', currency: 'USD' },
      secUnit,
      720
    )
    expect(ticksUpTo500).toEqual([0, 0.05, 0.5, 5, 50, 500])

    const ticksNarrow = computeParetoLogTicks(
      340,
      340 * 1.15,
      usdConstant,
      'cost',
      { kind: 'single', currency: 'USD' },
      secUnit,
      200
    )
    expect(ticksNarrow.length).toBeLessThanOrEqual(ticksWide.length)
    expect(ticksNarrow[0]).toBe(0)
  })

  it('supports Tokens X metric, compact token tick formatting, Pareto frontier on tokens, and cost-absent fallback', () => {
    const unit = resolveDurationAxisUnit([12_000_000_000n])
    expect(formatOverviewAxisTick(0, 'tokens', { kind: 'none' }, unit)).toBe(
      '0'
    )
    expect(
      formatOverviewAxisTick(1_000, 'tokens', { kind: 'none' }, unit)
    ).toBe('1k')
    expect(
      formatOverviewAxisTick(10_000, 'tokens', { kind: 'none' }, unit)
    ).toBe('10k')
    expect(
      formatOverviewAxisTick(100_000, 'tokens', { kind: 'none' }, unit)
    ).toBe('100k')
    expect(
      formatOverviewAxisTick(1_000_000, 'tokens', { kind: 'none' }, unit)
    ).toBe('1M')
    expect(
      formatOverviewAxisTick(10_000_000, 'tokens', { kind: 'none' }, unit)
    ).toBe('10M')

    const tokenRuns = [
      makeRun({
        id: 't-cheap-low',
        name: 'small-fast',
        cost: null,
        costCurrency: null,
        totalTokens: 1_500n,
        passPowK: 0.3,
      }),
      makeRun({
        id: 't-mid-dominated',
        name: 'mid-dominated',
        cost: null,
        costCurrency: null,
        totalTokens: 25_000n,
        passPowK: 0.25,
      }),
      makeRun({
        id: 't-mid-frontier',
        name: 'mid-frontier',
        cost: null,
        costCurrency: null,
        totalTokens: 120_000n,
        passPowK: 0.75,
      }),
      makeRun({
        id: 't-heavy-frontier',
        name: 'heavy-frontier',
        cost: null,
        costCurrency: null,
        totalTokens: 2_400_000n,
        passPowK: 0.9,
      }),
      makeRun({
        id: 't-no-tokens',
        name: 'missing-tokens',
        cost: null,
        costCurrency: null,
        totalTokens: null,
        passPowK: 0.5,
      }),
    ]

    expect(defaultParetoXMetric(tokenRuns)).toBe('tokens')
    expect(
      defaultParetoXMetric([
        ...tokenRuns,
        makeRun({ id: 'has-cost', cost: 0.2, totalTokens: 50_000n }),
      ])
    ).toBe('cost')
    expect(
      defaultParetoXMetric([
        makeRun({
          id: 'dur-only',
          cost: null,
          totalTokens: null,
          duration: 4_000_000_000n,
        }),
      ])
    ).toBe('duration')

    const scatter = buildParetoScatterData({
      runs: tokenRuns,
      yMetric: 'passPowK',
      xMetric: 'tokens',
    })
    expect(scatter.xAxisLabel).toBe('Tokens')
    expect(scatter.omittedCount).toBe(1)
    expect(scatter.missingXCount).toBe(1)
    expect(scatter.points.map(p => p.runID)).toEqual([
      't-cheap-low',
      't-mid-dominated',
      't-mid-frontier',
      't-heavy-frontier',
    ])
    expect(scatter.points[0]?.x).toBe(1_500)
    expect(scatter.points[0]?.totalTokens).toBe(1_500n)
    expect(scatter.frontier.map(p => p.runID)).toEqual([
      't-cheap-low',
      't-mid-frontier',
      't-heavy-frontier',
    ])

    const tokenValues = scatter.points.map(p => p.x)
    expect(defaultParetoXScaleMode(tokenValues)).toBe('log')
    const tokConstant = resolveSymlogConstant(tokenValues, 'tokens', unit)
    const tokLogTicks = computeParetoLogTicks(
      2_400_000,
      2_400_000 * 1.15,
      tokConstant,
      'tokens',
      { kind: 'none' },
      unit,
      640
    )
    expect(tokLogTicks[0]).toBe(0)
    expect(tokLogTicks.length).toBeGreaterThanOrEqual(3)
    for (const tick of tokLogTicks) {
      expect(
        formatOverviewAxisTick(tick, 'tokens', { kind: 'none' }, unit)
      ).toMatch(/^(0|[0-9.]+[kM]?)$/)
    }
  })

  it('resolves 2D brushed compare selections for replacement and additive drags cleanly', () => {
    const sameDatasetRuns = Array.from({ length: 70 }, (_, idx) =>
      makeRun({
        id: `run-${idx + 1}`,
        dataset: 'orca-bench-rca',
        passPowK: idx === 1 ? 0.6 : idx === 2 ? 0.92 : 0.8,
      })
    )
    const crossDatasetRun = makeRun({
      id: 'run-other-ds',
      dataset: 'other-dataset',
    })
    const allRuns = [...sameDatasetRuns, crossDatasetRun]

    // Plain drag (additive = false): 0 dots -> none, 1 dot -> select-single (even when in Compare).
    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: [],
        runs: allRuns,
        compareMode: false,
        baseRunID: 'run-1',
        targetRunIDs: [],
        comparableRunIDs: [],
        enforceComparableList: false,
        activeRunID: 'run-1',
        additive: false,
      })
    ).toEqual({ kind: 'none' })

    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-4'],
        runs: allRuns,
        compareMode: true,
        baseRunID: 'run-1',
        targetRunIDs: ['run-2'],
        comparableRunIDs: ['run-2', 'run-4'],
        enforceComparableList: true,
        activeRunID: 'run-1',
        additive: false,
      })
    ).toEqual({
      kind: 'select-single',
      runID: 'run-4',
    })

    // Plain drag across 2+ runs replaces selection; keeps active/base inside box if included, else picks highest-scoring run deterministically.
    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-2', 'run-other-ds', 'run-3', 'run-2'],
        runs: allRuns,
        compareMode: false,
        baseRunID: 'run-1',
        targetRunIDs: [],
        comparableRunIDs: [],
        enforceComparableList: false,
        activeRunID: 'run-1',
        additive: false,
        yMetric: 'passPowK',
      })
    ).toEqual({
      kind: 'launch',
      baseRunID: 'run-3',
      targetRunIDs: ['run-2'],
    })

    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-2', 'run-1', 'run-3'],
        runs: allRuns,
        compareMode: true,
        baseRunID: 'run-1',
        targetRunIDs: ['run-4'],
        comparableRunIDs: ['run-2', 'run-3', 'run-4'],
        enforceComparableList: true,
        activeRunID: 'run-1',
        additive: false,
        yMetric: 'passPowK',
      })
    ).toEqual({
      kind: 'launch',
      baseRunID: 'run-1',
      targetRunIDs: ['run-2', 'run-3'],
    })

    // Plain drag caps selected runs at MAX_COMPARE_RUNS (22 total = 1 base + 21 targets).
    expect(MAX_COMPARE_RUNS).toBe(22)
    const cappedLaunch = resolveBrushedCompareSelection({
      brushedRunIDs: sameDatasetRuns.map(r => r.id),
      runs: allRuns,
      compareMode: false,
      baseRunID: 'run-1',
      targetRunIDs: [],
      comparableRunIDs: [],
      enforceComparableList: false,
      activeRunID: 'run-1',
      additive: false,
    })
    expect(cappedLaunch.kind).toBe('launch')
    if (cappedLaunch.kind === 'launch') {
      expect(1 + cappedLaunch.targetRunIDs.length).toBe(22)
    }

    // Additive drag (Shift/Cmd/Ctrl): 1 or more brushed runs in Single-Run pairs with activeRunID.
    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-4', 'run-5'],
        runs: allRuns,
        compareMode: false,
        baseRunID: 'run-1',
        targetRunIDs: [],
        comparableRunIDs: [],
        enforceComparableList: false,
        activeRunID: 'run-1',
        additive: true,
      })
    ).toEqual({
      kind: 'launch',
      baseRunID: 'run-1',
      targetRunIDs: ['run-4', 'run-5'],
    })

    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-1'],
        runs: allRuns,
        compareMode: false,
        baseRunID: 'run-1',
        targetRunIDs: [],
        comparableRunIDs: [],
        enforceComparableList: false,
        activeRunID: 'run-1',
        additive: true,
      })
    ).toEqual({ kind: 'none' })

    // Additive drag in Compare mode appends comparable targets while skipping duplicates, uncomparable runs, and respecting 22 cap.
    const added = resolveBrushedCompareSelection({
      brushedRunIDs: ['run-1', 'run-2', 'run-3', 'run-4'],
      runs: allRuns,
      compareMode: true,
      baseRunID: 'run-1',
      targetRunIDs: ['run-2'],
      comparableRunIDs: ['run-2', 'run-3'],
      enforceComparableList: true,
      activeRunID: 'run-1',
      additive: true,
    })
    expect(added).toEqual({
      kind: 'add-targets',
      addedRunIDs: ['run-3'],
    })

    const twentyExistingTargets = Array.from(
      { length: 20 },
      (_, idx) => `run-${idx + 2}`
    )
    const twentyTwoComparable = Array.from(
      { length: 23 },
      (_, idx) => `run-${idx + 2}`
    )
    // Compare mode: additive drag when already at 21 runs adds only 1 to cap at 22, and at 22 is a no-op.
    const partialCap = resolveBrushedCompareSelection({
      brushedRunIDs: ['run-22', 'run-23', 'run-24'],
      runs: allRuns,
      compareMode: true,
      baseRunID: 'run-1',
      targetRunIDs: twentyExistingTargets,
      comparableRunIDs: twentyTwoComparable,
      enforceComparableList: true,
      activeRunID: 'run-1',
      additive: true,
    })
    expect(partialCap).toEqual({
      kind: 'add-targets',
      addedRunIDs: ['run-22'],
    })

    const twentyOneExistingTargets = Array.from(
      { length: 21 },
      (_, idx) => `run-${idx + 2}`
    )
    expect(
      resolveBrushedCompareSelection({
        brushedRunIDs: ['run-23', 'run-24'],
        runs: allRuns,
        compareMode: true,
        baseRunID: 'run-1',
        targetRunIDs: twentyOneExistingTargets,
        comparableRunIDs: twentyTwoComparable,
        enforceComparableList: true,
        activeRunID: 'run-1',
        additive: true,
      })
    ).toEqual({ kind: 'none' })
  })

  it('supports isolate and additive legend clicks and unified nearest-dot snapping with deterministic tie-breaking', () => {
    const familyKeys = ['family:gpt', 'family:claude', 'family:gemini']

    // Plain click isolates the clicked family and clicking another switches isolation.
    const claudeSolo = resolveLegendFamilyClick(
      familyKeys,
      new Set(),
      'family:claude'
    )
    expect([...claudeSolo].sort()).toEqual(['family:gemini', 'family:gpt'])

    const gptSolo = resolveLegendFamilyClick(
      familyKeys,
      claudeSolo,
      'family:gpt'
    )
    expect([...gptSolo].sort()).toEqual(['family:claude', 'family:gemini'])

    // Clicking the sole visible family resets to show all families.
    const resetAll = resolveLegendFamilyClick(familyKeys, gptSolo, 'family:gpt')
    expect([...resetAll]).toEqual([])

    // Additive click adds a hidden family and hides a visible one.
    const gptAndClaude = resolveLegendFamilyClick(
      familyKeys,
      gptSolo,
      'family:claude',
      { additive: true }
    )
    expect([...gptAndClaude]).toEqual(['family:gemini'])

    const claudeOnlyAdditive = resolveLegendFamilyClick(
      familyKeys,
      gptAndClaude,
      'family:gpt',
      { additive: true }
    )
    expect([...claudeOnlyAdditive].sort()).toEqual([
      'family:gemini',
      'family:gpt',
    ])

    // Hiding the last visible family additively resets to show all instead of emptying the chart.
    const neverEmpty = resolveLegendFamilyClick(
      familyKeys,
      claudeOnlyAdditive,
      'family:claude',
      { additive: true }
    )
    expect([...neverEmpty]).toEqual([])

    // Unknown keys leave state unchanged and single-family lists stay empty.
    const unchangedUnknown = resolveLegendFamilyClick(
      familyKeys,
      claudeSolo,
      'family:unknown'
    )
    expect([...unchangedUnknown].sort()).toEqual([
      'family:gemini',
      'family:gpt',
    ])
    expect([
      ...resolveLegendFamilyClick(['family:gpt'], new Set(), 'family:gpt'),
    ]).toEqual([])
    expect([
      ...resolveLegendFamilyClick(
        ['family:gpt'],
        new Set(['family:gpt']),
        'family:gpt',
        { additive: true }
      ),
    ]).toEqual([])

    // Unified nearest-dot snap honors 26px radius, prefers active hovered dot on distance ties,
    // and breaks remaining ties cleanly by compared > frontier > highest Y.
    const overlapCandidates = [
      {
        runID: 'plain-low',
        pxX: 100,
        pxY: 50,
        y: 40,
        isFrontier: false,
        isCompared: false,
      },
      {
        runID: 'frontier-mid',
        pxX: 100,
        pxY: 50,
        y: 65,
        isFrontier: true,
        isCompared: false,
      },
      {
        runID: 'compared-run',
        pxX: 100,
        pxY: 50,
        y: 50,
        isFrontier: false,
        isCompared: true,
      },
    ] as const
    expect(
      resolveNearestParetoPointID({
        pointerX: 112,
        pointerY: 50,
        radiusPx: 26,
        candidates: overlapCandidates,
      })
    ).toBe('compared-run')

    expect(
      resolveNearestParetoPointID({
        pointerX: 112,
        pointerY: 50,
        radiusPx: 26,
        candidates: overlapCandidates,
        preferredRunID: 'frontier-mid',
      })
    ).toBe('frontier-mid')

    expect(
      resolveNearestParetoPointID({
        pointerX: 112,
        pointerY: 50,
        radiusPx: 26,
        candidates: [
          {
            runID: 'low-frontier',
            pxX: 100,
            pxY: 50,
            y: 40,
            isFrontier: true,
            isCompared: false,
          },
          {
            runID: 'high-frontier',
            pxX: 100,
            pxY: 50,
            y: 80,
            isFrontier: true,
            isCompared: false,
          },
        ],
      })
    ).toBe('high-frontier')

    expect(
      resolveNearestParetoPointID({
        pointerX: 140,
        pointerY: 50,
        radiusPx: 26,
        candidates: overlapCandidates,
      })
    ).toBeNull()
  })

  it('trims dead zero gaps on linear and log Pareto X domains when points stay far above zero', () => {
    const unit = resolveDurationAxisUnit([1_000_000_000n])

    // 24.2k..30.5k tokens trims dead 0..22k gap cleanly in linear mode.
    const tokenValues = [24_200, 27_400, 30_500]
    const linearTokenDomain = computeParetoXDomain(tokenValues, 'linear')
    expect(linearTokenDomain[0]).toBeGreaterThanOrEqual(20_000)
    expect(linearTokenDomain[0]).toBeLessThanOrEqual(24_200)
    expect(linearTokenDomain[1]).toBeGreaterThanOrEqual(30_500)
    expect(linearTokenDomain[1]).toBeLessThanOrEqual(35_000)
    const tokenTicks = computeParetoLinearTicks(
      linearTokenDomain,
      'tokens',
      { kind: 'none' },
      unit,
      480
    )
    expect(tokenTicks.every(t => t >= linearTokenDomain[0])).toBe(true)

    // Log domain trims near minX * 0.8 and generates readable in-range ticks.
    const logTokenDomain = computeParetoXDomain(tokenValues, 'log')
    expect(logTokenDomain[0]).toBeCloseTo(24_200 * 0.8, 2)
    expect(logTokenDomain[1]).toBeCloseTo(30_500 * 1.15, 2)
    const tokConst = resolveSymlogConstant(tokenValues, 'tokens', unit)
    const trimmedLogTicks = computeParetoLogTicks(
      30_500,
      logTokenDomain[1],
      tokConst,
      'tokens',
      { kind: 'none' },
      unit,
      480,
      logTokenDomain[0]
    )
    expect(trimmedLogTicks.length).toBeGreaterThanOrEqual(2)
    expect(trimmedLogTicks.every(t => t >= logTokenDomain[0])).toBe(true)
    expect(trimmedLogTicks.every(t => t <= logTokenDomain[1])).toBe(true)

    // $0.048..$0.095 cost frames tightly instead of starting at $0.
    const costDomain = computeParetoXDomain([0.048, 0.095], 'linear')
    expect(costDomain[0]).toBeGreaterThan(0.03)
    expect(costDomain[0]).toBeLessThanOrEqual(0.048)
    expect(costDomain[1]).toBeGreaterThanOrEqual(0.095)
    expect(costDomain[1]).toBeLessThanOrEqual(0.12)

    // Identical 52s durations apply symmetric +/-10% padding instead of collapsing to zero span.
    const flatDurationDomain = computeParetoXDomain([52, 52], 'linear')
    expect(flatDurationDomain[0]).toBeLessThan(52)
    expect(flatDurationDomain[0]).toBeGreaterThanOrEqual(40)
    expect(flatDurationDomain[1]).toBeGreaterThan(52)
    expect(flatDurationDomain[1]).toBeLessThanOrEqual(65)

    // Anchor to 0 only when a run sits at 0 (or minX <= maxX * 0.1 in linear mode);
    // positive log datasets always trim near minX * 0.8 instead of wasting the symlog 0..minX ramp.
    expect(computeParetoXDomain([0, 0.08], 'linear')[0]).toBe(0)
    expect(computeParetoXDomain([0, 0.5], 'log')[0]).toBe(0)
    expect(computeParetoXDomain([0.02, 0.5], 'log')).toEqual([
      0.02 * 0.8,
      0.5 * 1.15,
    ])
    expect(computeParetoXDomain([0.09, 1], 'linear')[0]).toBe(0)
    expect(computeParetoXDomain([0.3, 1], 'linear')[0]).toBeGreaterThan(0)

    // Wide positive log cost spread ($0.65..$45) eliminates dead left gap and generates clean 1-2-5 ticks.
    const widePositiveCosts = [0.65, 0.95, 1.4, 4.2, 12.5, 45]
    const wideLogDomain = computeParetoXDomain(widePositiveCosts, 'log')
    expect(wideLogDomain).toEqual([0.65 * 0.8, 45 * 1.15])
    const wideCostConstant = resolveSymlogConstant(
      widePositiveCosts,
      'cost',
      unit
    )
    const wideScale = scaleSymlog()
      .domain(wideLogDomain)
      .range([0, 640])
      .constant(wideCostConstant)
    expect(wideScale(0.65)).toBeLessThan(640 * 0.1)
    const wideTicks = computeParetoLogTicks(
      45,
      wideLogDomain[1],
      wideCostConstant,
      'cost',
      { kind: 'single', currency: 'USD' },
      unit,
      640,
      wideLogDomain[0]
    )
    expect(wideTicks).not.toContain(0)
    expect(wideTicks.length).toBeGreaterThanOrEqual(3)
    expect(wideTicks.every(t => t >= wideLogDomain[0])).toBe(true)
    expect(
      wideTicks.map(t =>
        formatOverviewAxisTick(
          t,
          'cost',
          { kind: 'single', currency: 'USD' },
          unit
        )
      )
    ).toEqual(expect.arrayContaining(['$1', '$5', '$20']))
  })

  it('builds grounded unbordered summary rows and includes concise Y-option hints', () => {
    expect(EVAL_OVERVIEW_Y_OPTIONS.map(o => o.hint)).toEqual([
      'All repeats pass',
      'Single-attempt pass rate',
      'At least one repeat passes',
    ])

    const summary: EvalOverviewSummary = {
      runCount: 73,
      modelCount: 4,
      distinctCaseCount: 64,
      totalResultCount: 192,
      partialRepeatRunCount: 0,
      ungradedResultCount: 0,
      errorResultCount: 12,
      storedCostRunCount: 73,
      computedCostRunCount: 0,
      storedDurationRunCount: 73,
      computedDurationRunCount: 0,
      meanPassPowK: 0.312,
      meanPassAt1: 0.487,
      meanPassAtK: 0.625,
      medianRunCost: 4.4109,
      costCurrency: 'USD',
      medianRunDuration: 92_000_000_000n,
    }
    expect(
      buildEvalOverviewSummaryRows(summary, { kind: 'single', currency: 'USD' })
    ).toEqual([
      {
        key: 'passPowK',
        label: 'Average Pass^k',
        value: '31.2%',
        helpText: EVAL_OVERVIEW_METRIC_HELP.passPowK,
      },
      {
        key: 'passAt1',
        label: 'Average Pass@1',
        value: '48.7%',
        helpText: EVAL_OVERVIEW_METRIC_HELP.passAt1,
      },
      { key: 'medianCost', label: 'Median run cost', value: '$4.41' },
      { key: 'runs', label: 'Runs · 64 cases', value: '73' },
    ])

    // Sub-dollar median run costs retain 4 decimal places.
    const smallCostRows = buildEvalOverviewSummaryRows(
      { ...summary, medianRunCost: 0.0583 },
      { kind: 'single', currency: 'USD' }
    )
    expect(smallCostRows.find(r => r.key === 'medianCost')?.value).toBe(
      '$0.0583'
    )

    const durationOnly = buildEvalOverviewSummaryRows(
      {
        ...summary,
        runCount: 2,
        modelCount: 0,
        distinctCaseCount: 5,
        totalResultCount: 5,
        meanPassPowK: null,
        meanPassAt1: null,
        medianRunCost: null,
        costCurrency: null,
        medianRunDuration: 45_000_000_000n,
      },
      { kind: 'none' }
    )
    expect(durationOnly).toEqual([
      { key: 'medianDuration', label: 'Median run time', value: '45.00 s' },
      { key: 'runs', label: 'Runs · 5 cases', value: '2' },
    ])

    // Single-repeat runs (k = 1) render a static Pass rate (%) Y label and deduplicated Average pass rate summary row.
    const singleRepeatRuns = [
      makeRun({
        id: 'single-1',
        repeatCount: 1,
        minRepeats: 1,
        maxRepeats: 1,
        repeatScope: 'uniform',
      }),
    ]
    expect(hasOverviewRepeats(singleRepeatRuns)).toBe(false)
    expect(
      hasOverviewRepeats([
        ...singleRepeatRuns,
        makeRun({ id: 'repeat-2', maxRepeats: 3, repeatCount: 3 }),
      ])
    ).toBe(true)

    const k1Scatter = buildParetoScatterData({
      runs: singleRepeatRuns,
      yMetric: 'passPowK',
      xMetric: 'cost',
    })
    expect(k1Scatter.hasRepeats).toBe(false)
    expect(k1Scatter.yAxisLabel).toBe('Pass rate (%)')

    expect(
      buildEvalOverviewSummaryRows(
        summary,
        { kind: 'single', currency: 'USD' },
        false
      )
    ).toEqual([
      { key: 'passRate', label: 'Average pass rate', value: '48.7%' },
      { key: 'medianCost', label: 'Median run cost', value: '$4.41' },
      { key: 'runs', label: 'Runs', value: '73' },
      { key: 'cases', label: 'Test cases', value: '64' },
    ])
  })

  it('summarizes filtered overview runs with SQL-aligned pass rates, zero costs, and duration medians', () => {
    const zeroCost = makeRun({
      id: 'filtered-1',
      model: 'gpt-5',
      passAt1: 0.75,
      passPowK: 0.5,
      passAtK: 1,
      cost: 0,
      costCurrency: 'USD',
      duration: 10_000_000_000n,
      caseCount: 12,
      resultCount: 36,
    })
    const paidRun = makeRun({
      id: 'filtered-2',
      model: 'claude-sonnet',
      passAt1: 0.5,
      passPowK: 0.25,
      passAtK: 0.75,
      cost: 0.5,
      costCurrency: 'USD',
      duration: 21_000_000_000n,
      caseCount: 10,
      resultCount: 30,
    })

    const summary = summarizeFilteredOverviewRuns([zeroCost, paidRun])
    expect(summary.runCount).toBe(2)
    expect(summary.modelCount).toBe(2)
    expect(summary.distinctCaseCount).toBe(12)
    expect(summary.totalResultCount).toBe(66)
    expect(summary.meanPassAt1).toBeCloseTo(0.625)
    expect(summary.meanPassPowK).toBeCloseTo(0.375)
    expect(summary.meanPassAtK).toBeCloseTo(0.875)
    expect(summary.medianRunCost).toBeCloseTo(0.25)
    expect(summary.costCurrency).toBe('USD')
    expect(summary.medianRunDuration).toBe(15_500_000_000n)

    const mixedCurrency = summarizeFilteredOverviewRuns([
      zeroCost,
      { ...paidRun, costCurrency: 'EUR' },
    ])
    expect(mixedCurrency.medianRunCost).toBeNull()
    expect(mixedCurrency.costCurrency).toBeNull()
  })

  it('builds sorted model-family legend rows, conditional Reasoning and Prompt slices, filters runs cleanly, and formats compact footer', () => {
    const runs = [
      makeRun({
        id: 'r-claude-low',
        name: 'claude low',
        model: 'claude-sonnet-4-6',
        reasoningEffort: 'low',
        promptVariant: 'concise',
        passPowK: 0.7,
        passAt1: 0.85,
        cost: 0.2,
      }),
      makeRun({
        id: 'r-claude-high',
        name: 'claude high',
        model: 'claude-opus-4-6',
        reasoningEffort: 'high',
        promptVariant: 'detailed',
        passPowK: 0.9,
        passAt1: 0.94,
        cost: 0.9,
      }),
      makeRun({
        id: 'r-gpt-high',
        name: 'gpt high',
        model: 'openai/gpt-5',
        reasoningEffort: 'high',
        promptVariant: 'detailed',
        passPowK: 0.978,
        passAt1: 0.985,
        cost: 0.6,
      }),
      makeRun({
        id: 'r-untyped',
        name: 'custom-untyped',
        model: null,
        reasoningEffort: null,
        promptVariant: null,
        passPowK: 0.4,
        passAt1: 0.5,
        cost: 0.1,
      }),
    ]

    const model = buildOverviewLegendModel({
      runs,
      yMetric: 'passPowK',
      theme: 'madoromi-aki-yoru',
    })
    expect(model.families).toEqual([
      {
        key: 'family:claude',
        label: 'Claude',
        color: defaultEvalRunColor(
          'r-claude-low',
          'madoromi-aki-yoru',
          'claude-sonnet-4-6'
        ),
        runCount: 2,
        totalRunCount: 2,
        disabled: false,
        bestScore: 0.9,
        bestScoreText: '90.0%',
      },
      {
        key: 'family:gpt',
        label: 'GPT',
        color: defaultEvalRunColor(
          'r-gpt-high',
          'madoromi-aki-yoru',
          'openai/gpt-5'
        ),
        runCount: 1,
        totalRunCount: 1,
        disabled: false,
        bestScore: 0.978,
        bestScoreText: '97.8%',
      },
      {
        key: 'family:__other__',
        label: UNKNOWN_MODEL_FAMILY_LABEL,
        color: evalFamilyColor(UNKNOWN_MODEL_FAMILY_LABEL, 'madoromi-aki-yoru'),
        runCount: 1,
        totalRunCount: 1,
        disabled: false,
        bestScore: 0.4,
        bestScoreText: '40.0%',
      },
    ])

    // Active sliceFilter keeps all families in alphabetical order, updates active runCount/bestScore, and disables 0-match families.
    const lowSliceModel = buildOverviewLegendModel({
      runs,
      yMetric: 'passPowK',
      sliceFilter: {
        reasoningLevels: new Set(['low']),
      },
      theme: 'madoromi-aki-yoru',
    })
    expect(lowSliceModel.families).toEqual([
      {
        key: 'family:claude',
        label: 'Claude',
        color: defaultEvalRunColor(
          'r-claude-low',
          'madoromi-aki-yoru',
          'claude-sonnet-4-6'
        ),
        runCount: 1,
        totalRunCount: 2,
        disabled: false,
        bestScore: 0.7,
        bestScoreText: '70.0%',
      },
      {
        key: 'family:gpt',
        label: 'GPT',
        color: defaultEvalRunColor(
          'r-gpt-high',
          'madoromi-aki-yoru',
          'openai/gpt-5'
        ),
        runCount: 0,
        totalRunCount: 1,
        disabled: true,
        bestScore: 0.978,
        bestScoreText: '97.8%',
      },
      {
        key: 'family:__other__',
        label: UNKNOWN_MODEL_FAMILY_LABEL,
        color: evalFamilyColor(UNKNOWN_MODEL_FAMILY_LABEL, 'madoromi-aki-yoru'),
        runCount: 0,
        totalRunCount: 1,
        disabled: true,
        bestScore: 0.4,
        bestScoreText: '40.0%',
      },
    ])
    expect(model.reasoningLevels).toEqual(['low', 'high'])
    expect(model.reasoningCounts).toEqual(
      new Map([
        ['low', 1],
        ['high', 2],
      ])
    )
    expect(model.promptLevels).toEqual(['concise', 'detailed'])
    expect(model.promptCounts).toEqual(
      new Map([
        ['concise', 1],
        ['detailed', 2],
      ])
    )

    // Family override updates buildOverviewLegendModel colours live and Reset restores automatic colour.
    const originalClaudeColor = evalFamilyColor('Claude', 'madoromi-aki-yoru')
    try {
      graphColorOverrides.set(
        EVAL_FAMILY_COLOR_SCOPE,
        evalFamilyColorIdentity('Claude'),
        '#4b7535'
      )
      const overriddenModel = buildOverviewLegendModel({
        runs,
        yMetric: 'passPowK',
        theme: 'madoromi-aki-yoru',
      })
      expect(
        overriddenModel.families.find(f => f.label === 'Claude')?.color
      ).toBe('#4b7535')
    } finally {
      graphColorOverrides.set(
        EVAL_FAMILY_COLOR_SCOPE,
        evalFamilyColorIdentity('Claude'),
        null
      )
    }
    expect(
      buildOverviewLegendModel({
        runs,
        yMetric: 'passPowK',
        theme: 'madoromi-aki-yoru',
      }).families.find(f => f.label === 'Claude')?.color
    ).toBe(originalClaudeColor)

    const runSyncedModel = buildOverviewLegendModel({
      runs,
      yMetric: 'passPowK',
      runColors: new Map([[runs[0]!.id, '#123456']]),
      theme: 'madoromi-aki-yoru',
    })
    expect(
      runSyncedModel.families.find(
        f => f.key === evalFamilyColorIdentity('Claude')
      )?.color
    ).toBe('#123456')

    // Single or absent Reasoning / Prompt levels stay hidden.
    const noSlices = buildOverviewLegendModel({
      runs: [
        makeRun({
          id: 'only-one',
          reasoningEffort: 'medium',
          promptVariant: 'v1',
        }),
        makeRun({
          id: 'same-one',
          reasoningEffort: 'medium',
          promptVariant: 'v1',
        }),
      ],
      yMetric: 'passPowK',
    })
    expect(noSlices.reasoningLevels).toEqual([])
    expect(noSlices.reasoningCounts).toEqual(new Map([['medium', 2]]))
    expect(noSlices.promptLevels).toEqual([])
    expect(noSlices.promptCounts).toEqual(new Map([['v1', 2]]))

    // Reads reasoning_effort from nested metadata/config attributes (including Harbor agents[0]/agent paths) as fallback.
    expect(
      extractEvalRunReasoningEffort({
        reasoningEffort: null,
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'model_generate_config',
              value: {
                kind: 'map',
                value: [
                  {
                    key: 'reasoning_effort',
                    value: { kind: 'string', value: 'xhigh' },
                  },
                ],
              },
            },
          ],
        },
      })
    ).toBe('xhigh')
    expect(
      extractEvalRunReasoningEffort({
        reasoningEffort: null,
        config: {
          kind: 'map',
          value: [
            {
              key: 'agents',
              value: {
                kind: 'array',
                value: [
                  {
                    kind: 'map',
                    value: [
                      {
                        key: 'kwargs',
                        value: {
                          kind: 'map',
                          value: [
                            {
                              key: 'reasoning_effort',
                              value: { kind: 'string', value: 'medium' },
                            },
                          ],
                        },
                      },
                    ],
                  },
                ],
              },
            },
          ],
        },
      })
    ).toBe('medium')
    expect(
      extractEvalRunReasoningEffort({
        reasoningEffort: null,
        config: {
          kind: 'map',
          value: [
            {
              key: 'agent',
              value: {
                kind: 'map',
                value: [
                  {
                    key: 'kwargs',
                    value: {
                      kind: 'map',
                      value: [
                        {
                          key: 'reasoning_effort',
                          value: { kind: 'string', value: 'low' },
                        },
                      ],
                    },
                  },
                ],
              },
            },
          ],
        },
      })
    ).toBe('low')
    const harborScatter = buildParetoScatterData({
      runs: [
        makeRun({
          id: 'r-harbor-med',
          cost: 0.4,
          reasoningEffort: 'medium',
        }),
      ],
      yMetric: 'passPowK',
      xMetric: 'cost',
    })
    expect(harborScatter.points[0]?.reasoningEffort).toBe('medium')

    // Family toggle + Reasoning / Prompt filtering updates visible scatter points and recomputes Pareto frontier live.
    const highOnly = filterOverviewRunsByLegend(runs, {
      hiddenFamilies: new Set(['family:gpt']),
      reasoningLevels: new Set(['high']),
      promptVariants: new Set(),
    })
    expect(highOnly.map(r => r.id)).toEqual(['r-claude-high'])
    const filteredScatter = buildParetoScatterData({
      runs: highOnly,
      yMetric: 'passPowK',
      xMetric: 'cost',
      theme: 'madoromi-aki-yoru',
    })
    expect(filteredScatter.frontier.map(p => p.runID)).toEqual([
      'r-claude-high',
    ])

    expect(formatOverviewLegendFooter(10, 10, 51)).toBe('10 runs · 51 cases')
    expect(formatOverviewLegendFooter(4, 10, 51)).toBe('4 / 10 runs · 51 cases')
    expect(formatOverviewLegendFooter(1, 1, 1)).toBe('1 run · 1 case')
  })

  it('formats compact Reasoning and Prompt slice summaries truthfully', () => {
    const levels = ['low', 'medium', 'high', 'xhigh']
    const counts = new Map([
      ['low', 2],
      ['medium', 4],
      ['high', 3],
      ['xhigh', 1],
    ])
    expect(formatOverviewSliceValueSummary(levels, new Set())).toBe('All')
    expect(formatOverviewSliceValueSummary([], new Set(['high']))).toBe('All')
    expect(formatOverviewSliceValueSummary(levels, new Set(['high']))).toBe(
      'high'
    )
    expect(
      formatOverviewSliceValueSummary(levels, new Set(['high', 'low']))
    ).toBe('low, high')
    expect(
      formatOverviewSliceValueSummary(
        levels,
        new Set(['high', 'low', 'medium'])
      )
    ).toBe('low, medium +1')
    expect(
      formatOverviewSliceValueSummary(levels, new Set(levels), {
        totalRunCount: 10,
        levelCounts: counts,
      })
    ).toBe('All')
    expect(
      formatOverviewSliceValueSummary(levels, new Set(levels), {
        totalRunCount: 12,
        levelCounts: counts,
      })
    ).toBe('low, medium +2')
  })
})
