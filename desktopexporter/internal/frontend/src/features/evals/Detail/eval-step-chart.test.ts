import { describe, expect, it } from 'vitest'
import { scaleLinear } from 'd3-scale'
import type { EvalStep } from '@/types/eval-types'
import {
  buildEvalStepChartModel,
  buildStepCellHoverDetails,
  buildStepScatterHoverDetails,
  buildStepScatterPoints,
  computeNumericStepTicks,
  computeStepScatterYAxis,
  detectStepChartAvailability,
  formatStepAxisTokens,
  formatStepChartYAxisControlLabel,
  formatStepChartYAxisOptionLabel,
  formatStepScatterYAxisTick,
  positionStepScatterPoints,
  resolvePreferredGroupKeyForStep,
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
    traceId: null,
    spanId: null,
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
  it('omits non-errored 0-token tool steps while plotting positive-metric and failed steps', () => {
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

    const toolOnlyGroups = [makeGroup(toolOnly)]
    const toolOnlyModel = buildEvalStepChartModel(toolOnlyGroups, 'tokens')
    expect(toolOnlyModel.hasPositiveMetric).toBe(false)
    expect(toolOnlyModel.hasChartContent).toBe(true)
    expect(computeStepScatterYAxis(toolOnlyModel)).toEqual({
      yDomain: [0, 1],
      yTicks: [],
    })
    expect(buildStepScatterPoints(toolOnlyModel)).toEqual([])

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
        id: 't2',
        ordinal: 2,
        kind: 'tool',
        name: 'query_logs',
        hasError: true,
        errorMessage: 'timeout',
      }),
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
    expect(tokensModel.hasPositiveMetric).toBe(true)
    expect(tokensModel.hasChartContent).toBe(true)
    expect(tokensModel.maxStepCount).toBe(4)

    const points = buildStepScatterPoints(tokensModel)
    expect(
      points.map(pt => ({
        stepID: pt.bar.stepID,
        x: pt.x,
        y: pt.y,
        hasError: pt.hasError,
        color: pt.color,
      }))
    ).toEqual([
      { stepID: 'm1', x: 1, y: 1200, hasError: false, color: '#68a5d5' },
      {
        stepID: 't2',
        x: 3,
        y: 0,
        hasError: true,
        color: 'var(--color-error)',
      },
      { stepID: 'm2', x: 4, y: 2500, hasError: false, color: '#68a5d5' },
    ])

    const yAxis = computeStepScatterYAxis(tokensModel)
    expect(yAxis.yDomain[0]).toBe(0)
    expect(yAxis.yDomain[1]).toBeGreaterThanOrEqual(2500 * 1.08)
    expect(yAxis.yTicks.length).toBeGreaterThanOrEqual(2)
    expect(yAxis.yTicks.length).toBeLessThanOrEqual(4)
    expect(yAxis.yTicks[0]).toBe(0)

    expect(
      buildStepCellHoverDetails(
        tokensModel.slotByKey.get('1')!.bars[0]!,
        tokensModel,
        false,
        false
      )
    ).toEqual({
      header: 'Step 1 · gpt-5',
      items: [
        {
          key: 'tokens',
          label: 'tokens',
          valueText: '1,200 (1,000 in / 200 out)',
        },
        { key: 'duration', label: 'duration', valueText: '1.000 s' },
      ],
    })
  })

  it('computes clean cost scatter Y domains, headroom, and compact tick labels', () => {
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

    const withCostSteps = [
      makeStep({
        id: 'c1',
        ordinal: 0,
        inputTokens: 100n,
        outputTokens: 50n,
        totalTokens: 150n,
        cost: 0.0002,
        costCurrency: 'USD',
      }),
      makeStep({
        id: 'c2',
        ordinal: 1,
        inputTokens: 500n,
        outputTokens: 200n,
        totalTokens: 700n,
        cost: 0.0045,
        costCurrency: 'USD',
      }),
      makeStep({
        id: 'c3',
        ordinal: 2,
        inputTokens: 1_200n,
        outputTokens: 800n,
        totalTokens: 2_000n,
        cost: 0.015,
        costCurrency: 'USD',
      }),
    ]
    const costGroups = [makeGroup(withCostSteps)]
    const costModel = buildEvalStepChartModel(costGroups, 'cost')
    expect(costModel.showMetricToggle).toBe(true)
    expect(costModel.metric).toBe('cost')
    expect(costModel.hasCost).toBe(true)
    expect(costModel.yAxisLabel).toBe('USD')
    expect(costModel.slots[0]!.bars[0]!.formattedCost).toBe('$0.0002')

    const costAxis = computeStepScatterYAxis(costModel)
    expect(costAxis.yDomain[0]).toBe(0)
    expect(costAxis.yDomain[1]).toBeGreaterThanOrEqual(0.015 * 1.08)
    expect(costAxis.yTicks.length).toBeGreaterThanOrEqual(2)
    expect(costAxis.yTicks.length).toBeLessThanOrEqual(4)
    expect(
      costAxis.yTicks.map(tick => formatStepScatterYAxisTick(tick, costModel))
    ).toContain('$0')

    expect(
      buildStepScatterHoverDetails(
        costModel.slotByKey.get('3')!,
        costModel,
        false,
        false
      )
    ).toEqual({
      header: 'Step 3 · gpt-5',
      rows: [],
      singleItems: [
        { key: 'cost', label: 'cost', valueText: '$0.0150' },
        {
          key: 'tokens',
          label: 'tokens',
          valueText: '2,000 (1,200 in / 800 out)',
        },
        { key: 'duration', label: 'duration', valueText: '1.000 s' },
      ],
    })
  })

  it('displaces colliding repeat dots horizontally within a step column and builds multi-attempt step tooltips', () => {
    const identicalPromptTokens = [
      makeGroup(
        [
          makeStep({
            id: 'a1-s1',
            ordinal: 0,
            kind: 'model',
            totalTokens: 5_000n,
            inputTokens: 4_500n,
            outputTokens: 500n,
          }),
          makeStep({
            id: 'a1-s2',
            ordinal: 1,
            kind: 'tool',
            name: 'read_file',
            hasError: true,
            errorMessage: 'missing file',
          }),
        ],
        {
          runID: 'run-base',
          groupKey: 'case-1:run-base:1',
          trialLabel: '#1',
          name: 'qwen',
          isBase: true,
          color: '#68a5d5',
        }
      ),
      makeGroup(
        [
          makeStep({
            id: 'a2-s1',
            ordinal: 0,
            kind: 'model',
            totalTokens: 5_010n,
            inputTokens: 4_505n,
            outputTokens: 505n,
          }),
          makeStep({
            id: 'a2-s2',
            ordinal: 1,
            kind: 'tool',
            name: 'bash',
          }),
        ],
        {
          runID: 'run-base',
          groupKey: 'case-1:run-base:2',
          trialLabel: '#2',
          name: 'qwen',
          isBase: true,
          color: '#68a5d5',
        }
      ),
      makeGroup(
        [
          makeStep({
            id: 'a3-s1',
            ordinal: 0,
            kind: 'model',
            totalTokens: 5_005n,
            inputTokens: 4_500n,
            outputTokens: 505n,
          }),
        ],
        {
          runID: 'run-base',
          groupKey: 'case-1:run-base:3',
          trialLabel: '#3',
          name: 'qwen',
          isBase: true,
          color: '#68a5d5',
        }
      ),
      makeGroup(
        [
          makeStep({
            id: 't1-s1',
            ordinal: 0,
            kind: 'model',
            totalTokens: 1_100n,
            inputTokens: 900n,
            outputTokens: 200n,
          }),
          makeStep({
            id: 't1-s2',
            ordinal: 1,
            kind: 'model',
            totalTokens: 3_900n,
            inputTokens: 3_200n,
            outputTokens: 700n,
          }),
        ],
        {
          runID: 'run-target',
          groupKey: 'case-1:run-target:1',
          trialLabel: '#1',
          name: 'haiku',
          isBase: false,
          color: '#caace5',
        }
      ),
    ]

    const model = buildEvalStepChartModel(identicalPromptTokens, 'tokens')
    const basePoints = buildStepScatterPoints(model)
    const yAxis = computeStepScatterYAxis(model)
    const yScale = scaleLinear().domain(yAxis.yDomain).range([76, 5])
    const positioned = positionStepScatterPoints(
      basePoints,
      value => yScale(value),
      40
    )

    // The 3 identical ~5,000-token Step 1 points collide within < 2px vertically -> spread [-2.5, 0, +2.5] in attempt order, while distant 1,100-token dot stays at 0.
    const step1Offsets = positioned
      .filter(pt => pt.stepOrder === 1)
      .map(pt => ({ id: pt.bar.stepID, pxOffsetX: pt.pxOffsetX }))
    expect(step1Offsets).toEqual([
      { id: 'a1-s1', pxOffsetX: -2.5 },
      { id: 'a2-s1', pxOffsetX: 0 },
      { id: 'a3-s1', pxOffsetX: 2.5 },
      { id: 't1-s1', pxOffsetX: 0 },
    ])

    // Step 2 includes failed tool a1-s2 (at y=0) + positive model step t1-s2, omitting passing 0-token bash a2-s2.
    expect(
      positioned
        .filter(pt => pt.stepOrder === 2)
        .map(pt => ({ id: pt.bar.stepID, y: pt.y, color: pt.color }))
    ).toEqual([
      { id: 'a1-s2', y: 0, color: 'var(--color-error)' },
      { id: 't1-s2', y: 3900, color: '#caace5' },
    ])

    expect(
      buildStepScatterHoverDetails(model.slotByKey.get('2')!, model, true, true)
    ).toEqual({
      header: 'Step 2',
      singleItems: null,
      rows: [
        {
          key: 'case-1:run-base:1:a1-s2',
          label: 'qwen #1 · base',
          color: 'var(--color-error)',
          model: null,
          valueText: 'error',
          isError: true,
          isSubtle: false,
        },
        {
          key: 'case-1:run-base:2:a2-s2',
          label: 'qwen #2 · base',
          color: '#68a5d5',
          model: null,
          valueText: 'bash',
          isError: false,
          isSubtle: true,
        },
        {
          key: 'case-1:run-target:1:t1-s2',
          label: 'haiku #1',
          color: '#caace5',
          model: null,
          valueText: '3,900',
          isError: false,
          isSubtle: false,
        },
      ],
    })

    expect(
      resolvePreferredGroupKeyForStep(
        identicalPromptTokens,
        model.slotByKey.get('2'),
        'case-1:run-base:2'
      )
    ).toBe('case-1:run-base:2')
    expect(
      resolvePreferredGroupKeyForStep(
        identicalPromptTokens,
        model.slotByKey.get('2'),
        'case-1:run-base:3'
      )
    ).toBe('case-1:run-base:1')

    expect(formatStepAxisTokens(0)).toBe('0')
    expect(formatStepAxisTokens(450)).toBe('450')
    expect(formatStepAxisTokens(2_500)).toBe('2.5k')
    expect(formatStepAxisTokens(20_000)).toBe('20k')
    expect(formatStepAxisTokens(1_000_000)).toBe('1M')
    expect(formatStepAxisTokens(1_500_000)).toBe('1.5M')
  })

  it('computes integer X ticks and axis control labels cleanly', () => {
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

  it('propagates runModel into chart bars and hover rows when modelLabel is null', () => {
    const model = buildEvalStepChartModel(
      [
        {
          ...makeGroup([makeStep({ id: 's1', ordinal: 0, totalTokens: 30n })]),
          runID: 'run-a',
          groupKey: 'run-a:case-1',
          name: 'Alpha',
          modelLabel: null,
          runModel: 'anthropic/claude-sonnet-4',
          isBase: true,
        },
        {
          ...makeGroup([makeStep({ id: 's2', ordinal: 0, totalTokens: 30n })]),
          runID: 'run-b',
          groupKey: 'run-b:case-1',
          name: 'Beta',
          modelLabel: null,
          runModel: 'openai/gpt-5',
          isBase: false,
        },
      ],
      'tokens'
    )
    const slot = model.slotByKey.get('1')!
    expect(slot.bars.map(bar => bar.model)).toEqual([
      'anthropic/claude-sonnet-4',
      'openai/gpt-5',
    ])
    const hover = buildStepScatterHoverDetails(slot, model, true, true)
    expect(hover?.rows.map(row => row.model)).toEqual([
      'anthropic/claude-sonnet-4',
      'openai/gpt-5',
    ])
  })
})
