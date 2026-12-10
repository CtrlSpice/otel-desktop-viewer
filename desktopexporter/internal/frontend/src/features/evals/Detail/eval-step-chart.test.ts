import { describe, expect, it } from 'vitest'
import type { EvalStep } from '@/types/eval-types'
import {
  COMPARE_BAR_GAP_PX,
  MAX_COMPARE_DUO_BAR_WIDTH_PX,
  MAX_COMPARE_MULTI_BAR_WIDTH_PX,
  MAX_SINGLE_STEP_BAR_WIDTH_PX,
  buildEvalStepChartModel,
  buildStepBandTicks,
  buildStepHoverTooltipSummary,
  computeStepSlotClusterLayout,
  computeStepSlotVisibleBarsGeometry,
  detectStepChartAvailability,
  formatStepAxisTokens,
  resolveGroupBarAtPointer,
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
  it('detects tokens/cost availability, omits chart on passing unmetered runs, and keeps toggle hidden without cost', () => {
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

    const tokensModel = buildEvalStepChartModel(
      [makeGroup(mixedSteps)],
      'tokens'
    )
    expect(tokensModel.metric).toBe('tokens')
    expect(tokensModel.hasTokens).toBe(true)
    expect(tokensModel.hasCost).toBe(false)
    expect(tokensModel.showMetricToggle).toBe(false)
    expect(tokensModel.hasChartContent).toBe(true)
    expect(tokensModel.maxStepCount).toBe(3)
    expect(tokensModel.xTickKeys).toEqual(['1', '2', '3'])
    expect(tokensModel.slots.map(slot => slot.bars[0]!.value)).toEqual([
      1200,
      null,
      2500,
    ])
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
    const fallbackModel = buildEvalStepChartModel(
      [makeGroup(splitOnlySteps)],
      'cost'
    )
    expect(fallbackModel.metric).toBe('tokens')
    expect(fallbackModel.showMetricToggle).toBe(false)
    expect(fallbackModel.slots[0]!.bars[0]!.value).toBe(1200)
    expect(fallbackModel.slots[0]!.bars[0]!.formattedTotalTokens).toBe('1,200')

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

  it('builds simultaneous grouped Compare bars with run colours, input/output/total tooltips, and pointer hit resolution', () => {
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

    const compareModel = buildEvalStepChartModel(
      [baseGroup, targetGroup],
      'tokens'
    )
    expect(compareModel.maxStepCount).toBe(3)
    expect(compareModel.showMetricToggle).toBe(false)
    expect(compareModel.slots).toHaveLength(3)
    expect(compareModel.slots[0]!.bars.map(b => [b.runID, b.value])).toEqual([
      ['run-base', 4000],
      ['run-target', 3100],
    ])
    expect(compareModel.slots[1]!.bars.map(b => [b.runID, b.value])).toEqual([
      ['run-base', null],
      ['run-target', 3900],
    ])
    expect(compareModel.slots[2]!.bars.map(b => [b.runID, b.value])).toEqual([
      ['run-base', 5200],
    ])
    expect(compareModel.slots[2]!.bars[0]!.groupColor).toBe('#68a5d5')
    expect(compareModel.slots[2]!.bars[0]!.hasError).toBe(true)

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
          valueText: '3,100 (2,600 in / 500 out)',
        },
      ],
    })

    expect(
      buildStepHoverTooltipSummary(compareModel, compareModel.slots[2]!, true)
    ).toEqual({
      header: 'Step 3 · gpt-5',
      items: [
        {
          key: 'case-1:run-base',
          label: 'sonnet · base',
          color: '#68a5d5',
          valueText: '5,200 (4,400 in / 800 out) · failed',
        },
      ],
    })

    // Single-run wide sparse band caps bar width to 9.5px and centers cleanly.
    const wideSingle = computeStepSlotClusterLayout(100, 120, 1, 1)
    expect(wideSingle.barWidth).toBe(MAX_SINGLE_STEP_BAR_WIDTH_PX)
    expect(wideSingle.clusterX).toBe(
      100 + (120 - MAX_SINGLE_STEP_BAR_WIDTH_PX) / 2
    )

    // 2-run Compare caps bar width at 11px with tight 1.5px internal cluster gap.
    const slot0Geom = computeStepSlotVisibleBarsGeometry(
      compareModel.slots[0]!,
      100,
      120,
      2
    )
    expect(slot0Geom.bars).toHaveLength(2)
    const [leftGeom, rightGeom] = slot0Geom.bars
    expect(leftGeom!.width).toBe(MAX_COMPARE_DUO_BAR_WIDTH_PX)
    expect(rightGeom!.width).toBe(MAX_COMPARE_DUO_BAR_WIDTH_PX)
    expect(rightGeom!.x - (leftGeom!.x + leftGeom!.width)).toBeCloseTo(
      COMPARE_BAR_GAP_PX,
      5
    )

    const leftHit = resolveGroupBarAtPointer(
      compareModel.slots[0]!,
      leftGeom!.x + leftGeom!.width / 2,
      100,
      120,
      2
    )
    const rightHit = resolveGroupBarAtPointer(
      compareModel.slots[0]!,
      rightGeom!.x + rightGeom!.width / 2,
      100,
      120,
      2
    )
    expect(leftHit?.runID).toBe('run-base')
    expect(rightHit?.runID).toBe('run-target')

    // Solo active bar at step 3 keeps fixed left lane (groupIndex = 0) inside the 2-run cluster.
    const slot2Geom = computeStepSlotVisibleBarsGeometry(
      compareModel.slots[2]!,
      100,
      120,
      2
    )
    expect(slot2Geom.bars).toHaveLength(1)
    expect(slot2Geom.bars[0]!.width).toBe(MAX_COMPARE_DUO_BAR_WIDTH_PX)
    expect(slot2Geom.bars[0]!.x).toBe(slot2Geom.cluster.clusterX)
    const slot1Geom = computeStepSlotVisibleBarsGeometry(
      compareModel.slots[1]!,
      100,
      120,
      2
    )
    expect(slot1Geom.bars).toHaveLength(1)
    expect(slot1Geom.bars[0]!.x).toBe(
      slot1Geom.cluster.clusterX +
        MAX_COMPARE_DUO_BAR_WIDTH_PX +
        COMPARE_BAR_GAP_PX
    )
    const soloStepHit = resolveGroupBarAtPointer(
      compareModel.slots[2]!,
      slot2Geom.cluster.clusterX + MAX_COMPARE_DUO_BAR_WIDTH_PX / 2,
      100,
      120,
      2
    )
    expect(soloStepHit?.runID).toBe('run-base')

    // 3-run Compare keeps cohesive proportional bar widths and fixed left-to-right lanes on uneven slots.
    const triGroup = makeGroup(
      [
        makeStep({
          id: 'c1',
          ordinal: 0,
          totalTokens: 2_800n,
          inputTokens: 2_200n,
          outputTokens: 600n,
        }),
      ],
      {
        runID: 'run-third',
        groupKey: 'case-1:run-third',
        name: 'opus',
        isBase: false,
        color: '#edb667',
      }
    )
    const triModel = buildEvalStepChartModel(
      [baseGroup, targetGroup, triGroup],
      'tokens'
    )
    const triSlot0Wide = computeStepSlotVisibleBarsGeometry(
      triModel.slots[0]!,
      100,
      120,
      3
    )
    expect(triSlot0Wide.bars).toHaveLength(3)
    expect(triSlot0Wide.bars.map(b => b.width)).toEqual([
      MAX_COMPARE_MULTI_BAR_WIDTH_PX,
      MAX_COMPARE_MULTI_BAR_WIDTH_PX,
      MAX_COMPARE_MULTI_BAR_WIDTH_PX,
    ])
    const triSlot0 = computeStepSlotVisibleBarsGeometry(
      triModel.slots[0]!,
      100,
      20.48,
      3
    )
    expect(triSlot0.bars).toHaveLength(3)
    const expectedTriBar = (20.48 - 2 * COMPARE_BAR_GAP_PX) / 3
    expect(triSlot0.bars[0]!.width).toBeCloseTo(expectedTriBar, 5)
    expect(triSlot0.cluster.clusterWidth).toBeCloseTo(20.48, 5)
    const triSlot2 = computeStepSlotVisibleBarsGeometry(
      triModel.slots[2]!,
      100,
      20.48,
      3
    )
    expect(triSlot2.bars).toHaveLength(1)
    expect(triSlot2.bars[0]!.width).toBeCloseTo(expectedTriBar, 5)
    expect(triSlot2.bars[0]!.x).toBeCloseTo(100, 5)
    // With bandPadding=0.36, bandwidth = 0.64 * stepPitch -> inter-group gap is 36% of stepPitch (11.52px vs 1px intra-group seam).
    const triStepPitch = 20.48 / 0.64
    expect(triStepPitch - triSlot0.cluster.clusterWidth).toBeCloseTo(11.52, 5)

    expect(buildStepBandTicks(1)).toEqual(['1'])
    expect(buildStepBandTicks(3)).toEqual(['1', '2', '3'])
    expect(buildStepBandTicks(14)).toEqual(['1', '4', '7', '10', '14'])
    expect(formatStepAxisTokens(0)).toBe('0')
    expect(formatStepAxisTokens(450)).toBe('450')
    expect(formatStepAxisTokens(2_500)).toBe('2.5k')
    expect(formatStepAxisTokens(20_000)).toBe('20k')
    expect(formatStepAxisTokens(1_000_000)).toBe('1M')
    expect(formatStepAxisTokens(1_500_000)).toBe('1.5M')
  })
})
