import { scaleLinear } from 'd3-scale'
import { describe, expect, it } from 'vitest'
import type { EvalStep } from '@/types/eval-types'
import {
  buildEvalStepAreaPathData,
  buildEvalStepChartModel,
  buildEvalStepLinePathData,
  buildEvalStepLineSeries,
  buildStepHoverTooltipSummary,
  collectVisibleStepHighlightDots,
  computeNumericStepTicks,
  computeStepChartFullDomain,
  computeStepChartYDomainMax,
  detectStepChartAvailability,
  formatStepAxisTokens,
  formatStepChartYAxisControlLabel,
  formatStepChartYAxisOptionLabel,
  resolveClosestGroupBarAtY,
  resolveErrorDotY,
  type EvalStepChartGroupInput,
} from './eval-step-chart'

function makeStep(overrides: Partial<EvalStep> & { id: string }): EvalStep {
  return {
    sourceStepID: null,
    ordinal: 0,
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
    duration: 1_000_000_000n,
    inputTokens: null,
    outputTokens: null,
    cacheTokens: null,
    reasoningTokens: null,
    totalTokens: null,
    cost: null,
    costCurrency: null,
    traceID: null,
    spanID: null,
    extras: null,
    ...overrides,
  }
}

function makeGroup(
  steps: readonly EvalStep[],
  overrides: Partial<EvalStepChartGroupInput> = {}
): EvalStepChartGroupInput {
  return {
    runID: 'run-a',
    caseID: 'case-1',
    resultID: 'res-1',
    groupKey: 'run-a:res-1',
    name: 'gpt-5-run',
    isBase: true,
    color: '#68a5d5',
    currency: null,
    steps,
    ...overrides,
  }
}

describe('eval-step-chart pure helpers', () => {
  it('detects tokens/cost availability, connects measured positive points without zero drops, and keeps failed zero-token runs visible', () => {
    const toolOnly = [
      makeStep({ id: 't1', ordinal: 0, kind: 'tool', name: 'bash_command' }),
      makeStep({ id: 't2', ordinal: 1, kind: 'tool', name: 'read_file' }),
    ]
    expect(detectStepChartAvailability([makeGroup(toolOnly)])).toEqual({
      hasTokens: false,
      hasCost: false,
      hasFailedSteps: false,
      availableMetrics: [],
      hasAnyData: false,
    })
    expect(
      buildEvalStepChartModel([makeGroup(toolOnly)], 'tokens').hasChartContent
    ).toBe(false)

    // Failing zero-token step still surfaces chart content so its baseline error dot renders.
    const failedZeroSteps = [
      makeStep({
        id: 't-fail',
        ordinal: 0,
        kind: 'tool',
        name: 'kubectl_logs',
        hasError: true,
        errorMessage: 'timeout',
      }),
    ]
    const failedZeroModel = buildEvalStepChartModel(
      [makeGroup(failedZeroSteps)],
      'tokens'
    )
    expect(failedZeroModel.hasFailedSteps).toBe(true)
    expect(failedZeroModel.hasChartContent).toBe(true)
    expect(failedZeroModel.showMetricToggle).toBe(false)
    expect(failedZeroModel.slots[0]!.bars[0]!.groupColor).toBe('#68a5d5')
    expect(failedZeroModel.slots[0]!.bars[0]!.hasError).toBe(true)

    const mixedSteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        kind: 'model',
        name: 'gpt-5',
        inputTokens: 1_000n,
        outputTokens: 200n,
        totalTokens: 1_200n,
      }),
      makeStep({ id: 't1', ordinal: 1, kind: 'tool', name: 'search_traces' }),
      makeStep({ id: 't2', ordinal: 2, kind: 'tool', name: 'query_logs' }),
      makeStep({
        id: 'm2',
        ordinal: 3,
        kind: 'model',
        name: 'gpt-5',
        inputTokens: 2_000n,
        outputTokens: 500n,
        totalTokens: 2_500n,
      }),
    ]

    const groups = [makeGroup(mixedSteps)]
    const tokensModel = buildEvalStepChartModel(groups, 'tokens')
    expect(tokensModel.metric).toBe('tokens')
    expect(tokensModel.hasTokens).toBe(true)
    expect(tokensModel.hasCost).toBe(false)
    expect(tokensModel.showMetricToggle).toBe(false)
    expect(tokensModel.hasChartContent).toBe(true)
    expect(tokensModel.maxStepCount).toBe(4)

    // Connects measured positive steps (1 and 4) directly without intermediate 0 drops.
    const series = buildEvalStepLineSeries(tokensModel, groups)
    expect(series).toHaveLength(1)
    expect(series[0]!.points.map(p => [p.stepOrder, p.value])).toEqual([
      [1, 1200],
      [4, 2500],
    ])

    const xScale = scaleLinear().domain([0.5, 4.5]).range([0, 320])
    const yScale = scaleLinear().domain([0, 3000]).range([100, 0])
    const linePath = buildEvalStepLinePathData(
      series[0]!.points,
      xScale,
      yScale
    )
    expect(linePath).not.toBeNull()
    const pathCommands = linePath!.match(/[ML][^ML]+/g)
    expect(pathCommands).toHaveLength(2)
    expect(linePath).toBe('M40,60L280,16.667')

    const areaPath = buildEvalStepAreaPathData(
      series[0]!.points,
      xScale,
      yScale,
      yScale(0)
    )
    expect(areaPath).toContain(`L${xScale(4)},${yScale(0)}`)

    // Empty tool step returns null hover tooltip summary while populated step returns details.
    expect(
      buildStepHoverTooltipSummary(tokensModel, tokensModel.slots[1]!, false)
    ).toBeNull()
    expect(
      buildStepHoverTooltipSummary(tokensModel, tokensModel.slots[0]!, false)
    ).toEqual({
      header: 'Step 1 · gpt-5',
      items: [
        { key: 'input', label: 'input', valueText: '1,000' },
        { key: 'output', label: 'output', valueText: '200' },
        { key: 'total', label: 'total', valueText: '1,200' },
      ],
    })
  })

  it('derives token totals from input+output and toggles Cost only when stored', () => {
    const splitOnlySteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        inputTokens: 1_000n,
        outputTokens: 200n,
        totalTokens: null,
      }),
    ]
    const fallbackGroup = makeGroup(splitOnlySteps)
    const fallbackModel = buildEvalStepChartModel([fallbackGroup], 'cost')
    expect(fallbackModel.metric).toBe('tokens')
    expect(fallbackModel.showMetricToggle).toBe(false)
    expect(fallbackModel.slots[0]!.bars[0]!.value).toBe(1200)
    expect(fallbackModel.slots[0]!.bars[0]!.formattedTotalTokens).toBe('1,200')
    expect(
      buildEvalStepLinePathData(
        buildEvalStepLineSeries(fallbackModel, [fallbackGroup])[0]!.points,
        scaleLinear().domain([0.5, 1.5]).range([0, 200]),
        scaleLinear().domain([0, 2000]).range([100, 0])
      )
    ).toBeNull()

    const withCostSteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        inputTokens: 700n,
        outputTokens: 200n,
        totalTokens: 900n,
        cost: 0.02,
        costCurrency: 'USD',
      }),
    ]
    const costModel = buildEvalStepChartModel(
      [makeGroup(withCostSteps)],
      'cost'
    )
    expect(costModel.showMetricToggle).toBe(true)
    expect(costModel.metric).toBe('cost')
    expect(costModel.hasCost).toBe(true)
    expect(costModel.yAxisLabel).toBe('USD')
    expect(costModel.slots[0]!.bars[0]!.formattedCost).toBe('$0.0200')
    expect(
      buildStepHoverTooltipSummary(costModel, costModel.slots[0]!, false)
    ).toEqual({
      header: 'Step 1 · gpt-5',
      items: [{ key: 'cost', label: 'cost', valueText: '$0.0200' }],
    })
  })

  it('builds multi-series Compare lines, error dot Y positions, and Y-proximity click selection', () => {
    const baseGroup = makeGroup(
      [
        makeStep({
          id: 'b1',
          ordinal: 0,
          kind: 'model',
          totalTokens: 4_000n,
          inputTokens: 3_500n,
          outputTokens: 500n,
        }),
        makeStep({
          id: 'b2',
          ordinal: 1,
          kind: 'tool',
          name: 'query_metrics',
          hasError: true,
          errorMessage: '502 bad gateway',
        }),
        makeStep({
          id: 'b3',
          ordinal: 2,
          kind: 'model',
          hasError: true,
          errorMessage: 'rate limited',
          totalTokens: 5_200n,
          inputTokens: 4_400n,
          outputTokens: 800n,
        }),
      ],
      {
        runID: 'run-base',
        groupKey: 'case-1:run-base',
        name: 'sonnet',
        isBase: true,
        color: '#68a5d5',
      }
    )
    const targetGroup = makeGroup(
      [
        makeStep({
          id: 't1',
          ordinal: 0,
          kind: 'model',
          totalTokens: 1_100n,
          inputTokens: 900n,
          outputTokens: 200n,
        }),
        makeStep({
          id: 't2',
          ordinal: 1,
          kind: 'model',
          totalTokens: 3_900n,
          inputTokens: 3_200n,
          outputTokens: 700n,
        }),
      ],
      {
        runID: 'run-target',
        groupKey: 'case-1:run-target',
        name: 'deepseek',
        isBase: false,
        color: '#bcd943',
      }
    )

    const compareModel = buildEvalStepChartModel(
      [baseGroup, targetGroup],
      'tokens'
    )
    expect(compareModel.maxStepCount).toBe(3)
    expect(compareModel.showMetricToggle).toBe(false)
    expect(compareModel.slots).toHaveLength(3)

    const series = buildEvalStepLineSeries(compareModel, [
      baseGroup,
      targetGroup,
    ])
    expect(series.map(s => s.groupKey)).toEqual([
      'case-1:run-base',
      'case-1:run-target',
    ])
    expect(series[0]!.points.map(p => [p.stepOrder, p.value])).toEqual([
      [1, 4000],
      [3, 5200],
    ])
    expect(series[1]!.points.map(p => [p.stepOrder, p.value])).toEqual([
      [1, 1100],
      [2, 3900],
    ])

    const yScale = scaleLinear().domain([0, 6000]).range([120, 0])
    const baselineY = yScale(0)
    // Zero-token failing tool step sits above baseline; positive failing model step sits on its value.
    expect(
      resolveErrorDotY(compareModel.slots[1]!.bars[0]!, yScale, baselineY)
    ).toBe(116)
    expect(
      resolveErrorDotY(compareModel.slots[2]!.bars[0]!, yScale, baselineY)
    ).toBe(yScale(5200))

    // Y-proximity click snaps to the closest line/error series in the step slot.
    const highClick = resolveClosestGroupBarAtY(
      compareModel.slots[0]!,
      yScale(4000) + 2,
      yScale,
      baselineY,
      'case-1:run-target'
    )
    expect(highClick?.runID).toBe('run-base')

    const lowClick = resolveClosestGroupBarAtY(
      compareModel.slots[0]!,
      yScale(1100) - 2,
      yScale,
      baselineY,
      'case-1:run-base'
    )
    expect(lowClick?.runID).toBe('run-target')

    // At step 2, clicking near the bottom selects zero-token failing tool step over missing/null,
    // and clicking near 3900 selects deepseek.
    const errClick = resolveClosestGroupBarAtY(
      compareModel.slots[1]!,
      115,
      yScale,
      baselineY,
      'case-1:run-target'
    )
    expect(errClick?.stepID).toBe('b2')

    // Highlight dots deduplicate shared slots and omit errors & solo series.
    const highlights = collectVisibleStepHighlightDots(
      [compareModel.slots[0]!, compareModel.slots[0]!, compareModel.slots[2]!],
      new Set()
    )
    expect(highlights.map(d => d.key)).toEqual([
      'case-1:run-base:b1',
      'case-1:run-target:t1',
    ])

    expect(
      buildStepHoverTooltipSummary(compareModel, compareModel.slots[0]!, true)
    ).toEqual({
      header: 'Step 1 · gpt-5',
      items: [
        {
          key: 'case-1:run-base',
          label: 'sonnet · base',
          color: '#68a5d5',
          valueText: '4,000 (3,500 in / 500 out)',
        },
        {
          key: 'case-1:run-target',
          label: 'deepseek',
          color: '#bcd943',
          valueText: '1,100 (900 in / 200 out)',
        },
      ],
    })

    expect(
      buildStepHoverTooltipSummary(compareModel, compareModel.slots[1]!, true)
    ).toEqual({
      header: 'Step 2',
      items: [
        {
          key: 'case-1:run-base',
          label: 'sonnet · base',
          color: '#68a5d5',
          valueText: 'failed',
        },
        {
          key: 'case-1:run-target',
          label: 'deepseek',
          color: '#bcd943',
          valueText: '3,900 (3,200 in / 700 out)',
        },
      ],
    })

    expect(formatStepAxisTokens(0)).toBe('0')
    expect(formatStepAxisTokens(450)).toBe('450')
    expect(formatStepAxisTokens(2_500)).toBe('2.5k')
    expect(formatStepAxisTokens(20_000)).toBe('20k')
    expect(formatStepAxisTokens(1_000_000)).toBe('1M')
    expect(formatStepAxisTokens(1_500_000)).toBe('1.5M')
  })

  it('shows full trajectory domain [0.5, maxStepCount + 0.5] by default, Y headroom, integer ticks, and axis labels', () => {
    expect(computeStepChartFullDomain(8)).toEqual([0.5, 8.5])
    expect(computeStepChartFullDomain(239)).toEqual([0.5, 239.5])

    expect(computeStepChartYDomainMax(0, 'tokens')).toBe(10)
    expect(computeStepChartYDomainMax(0, 'cost')).toBe(0.01)
    expect(computeStepChartYDomainMax(1000, 'tokens')).toBeGreaterThan(1000)

    expect(computeNumericStepTicks(0.5, 239.5, 239, 320)).toEqual([
      1, 35, 69, 103, 137, 171, 205,
    ])
    expect(computeNumericStepTicks(0.5, 10.5, 10, 320)).toEqual([
      1, 3, 5, 7, 10,
    ])
    expect(computeNumericStepTicks(0.5, 3.5, 3, 280)).toEqual([1, 2, 3])

    expect(
      formatStepChartYAxisOptionLabel('tokens', {
        kind: 'single',
        currency: 'USD',
      })
    ).toBe('Tokens')
    expect(
      formatStepChartYAxisOptionLabel('cost', {
        kind: 'single',
        currency: 'USD',
      })
    ).toBe('Cost (USD)')
    expect(formatStepChartYAxisOptionLabel('cost', { kind: 'mixed' })).toBe(
      'Cost'
    )

    const costModel = buildEvalStepChartModel(
      [
        makeGroup([
          makeStep({
            id: 'c1',
            ordinal: 0,
            totalTokens: 1_000n,
            cost: 0.02,
            costCurrency: 'USD',
          }),
        ]),
      ],
      'cost'
    )
    expect(formatStepChartYAxisControlLabel(costModel)).toBe('Cost (USD)')
  })
})
