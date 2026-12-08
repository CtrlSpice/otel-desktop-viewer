import { describe, expect, it } from 'vitest'
import type { EvalStep } from '@/types/eval-types'
import {
  buildEvalStepChartModel,
  buildStepChartTicks,
  detectStepChartAvailability,
  formatStepAxisTokens,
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
  it('omits null tool steps with zero fabricated buckets and detects exact stored step metrics', () => {
    const toolOnly = [
      makeStep({ id: 't1', ordinal: 0, kind: 'tool', name: 'bash_command' }),
      makeStep({ id: 't2', ordinal: 1, kind: 'tool', name: 'read_file' }),
    ]
    expect(detectStepChartAvailability([makeGroup(toolOnly)])).toEqual({
      hasTotal: false,
      hasInput: false,
      hasOutput: false,
      hasCost: false,
      availableMetrics: [],
      hasAnyData: false,
    })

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
      makeStep({
        id: 'm2',
        ordinal: 2,
        kind: 'model',
        name: 'gpt-5',
        inputTokens: 2_000n,
        outputTokens: 500n,
        totalTokens: 2_500n,
      }),
    ]

    const totalModel = buildEvalStepChartModel([makeGroup(mixedSteps)], 'total')
    expect(totalModel.mode).toBe('area')
    expect(totalModel.metric).toBe('total')
    expect(totalModel.hasAnyData).toBe(true)
    expect(totalModel.availableMetrics).toEqual(['total', 'input', 'output'])
    expect(totalModel.xDomain).toEqual([1, 3])
    expect(totalModel.areaData.map(pt => pt.stepOrder)).toEqual([1, 3])
    expect(totalModel.areaData.map(pt => pt.value)).toEqual([1200, 2500])

    const inputModel = buildEvalStepChartModel([makeGroup(mixedSteps)], 'input')
    expect(inputModel.metric).toBe('input')
    expect(inputModel.areaData.map(pt => pt.value)).toEqual([1000, 2000])

    const outputModel = buildEvalStepChartModel(
      [makeGroup(mixedSteps)],
      'output'
    )
    expect(outputModel.metric).toBe('output')
    expect(outputModel.areaData.map(pt => pt.value)).toEqual([200, 500])
  })

  it('defaults to the first stored metric when totalTokens is absent and exposes Cost only when stored', () => {
    const splitOnlySteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        inputTokens: 1_000n,
        outputTokens: 200n,
        totalTokens: null,
      }),
    ]
    const fallbackModel = buildEvalStepChartModel(
      [makeGroup(splitOnlySteps)],
      'total'
    )
    expect(fallbackModel.availableMetrics).toEqual(['input', 'output'])
    expect(fallbackModel.metric).toBe('input')
    expect(fallbackModel.areaData[0]!.value).toBe(1000)
    expect(fallbackModel.areaData[0]!.rawTotalTokens).toBeNull()

    const singleMetricSteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        totalTokens: 900n,
      }),
    ]
    const singleMetricModel = buildEvalStepChartModel(
      [makeGroup(singleMetricSteps)],
      'total'
    )
    expect(singleMetricModel.availableMetrics).toEqual(['total'])
    expect(singleMetricModel.metric).toBe('total')
    expect(singleMetricModel.areaData[0]!.value).toBe(900)

    const withCostSteps = [
      makeStep({
        id: 'm1',
        ordinal: 0,
        totalTokens: 900n,
        cost: 0.02,
        costCurrency: 'USD',
      }),
    ]
    const costModel = buildEvalStepChartModel(
      [makeGroup(withCostSteps)],
      'cost'
    )
    expect(costModel.availableMetrics).toEqual(['total', 'cost'])
    expect(costModel.metric).toBe('cost')
    expect(costModel.yAxisLabel).toBe('USD')
    expect(costModel.areaData[0]!.formattedCost).toBe('$0.02')
  })

  it('builds multi-line Compare series per selected metric preserving run colours and step positions', () => {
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
        makeStep({ id: 'b2', ordinal: 1, kind: 'tool' }),
        makeStep({
          id: 'b3',
          ordinal: 2,
          kind: 'model',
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
          totalTokens: 3_100n,
          inputTokens: 2_600n,
          outputTokens: 500n,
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

    const totalCompare = buildEvalStepChartModel(
      [baseGroup, targetGroup],
      'total'
    )
    expect(totalCompare.mode).toBe('multi-line')
    expect(totalCompare.availableMetrics).toEqual(['total', 'input', 'output'])
    expect(totalCompare.xDomain).toEqual([1, 3])
    expect(
      totalCompare.series[0]!.points.map(p => [p.stepOrder, p.value])
    ).toEqual([
      [1, 4000],
      [3, 5200],
    ])
    expect(
      totalCompare.series[1]!.points.map(p => [p.stepOrder, p.value])
    ).toEqual([
      [1, 3100],
      [2, 3900],
    ])

    const outputCompare = buildEvalStepChartModel(
      [baseGroup, targetGroup],
      'output'
    )
    expect(outputCompare.metric).toBe('output')
    expect(
      outputCompare.series[0]!.points.map(p => [p.stepOrder, p.value])
    ).toEqual([
      [1, 500],
      [3, 800],
    ])
    expect(
      outputCompare.series[1]!.points.map(p => [p.stepOrder, p.value])
    ).toEqual([
      [1, 500],
      [2, 700],
    ])

    expect(buildStepChartTicks(1)).toEqual([1])
    expect(buildStepChartTicks(3)).toEqual([1, 2, 3])
    expect(formatStepAxisTokens(0)).toBe('0')
    expect(formatStepAxisTokens(20_000)).toBe('20k')
    expect(formatStepAxisTokens(60_000)).toBe('60k')
    expect(formatStepAxisTokens(2_500)).toBe('2.5k')
    expect(formatStepAxisTokens(1_000_000)).toBe('1M')
    expect(formatStepAxisTokens(1_500_000)).toBe('1.5M')
  })
})
