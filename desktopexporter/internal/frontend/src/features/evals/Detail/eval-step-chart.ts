import type { EvalStep } from '@/types/eval-types'
import { formatEvalCost, type EvalCurrencyMode } from '../eval-format'
import { isEvalStepFailed, stepDisplayName } from '../eval-steps'

export const MAX_SINGLE_STEP_BAR_WIDTH_PX = 9.5
export const MIN_SINGLE_STEP_BAR_WIDTH_PX = 5.5
export const MAX_COMPARE_DUO_BAR_WIDTH_PX = 8.5
export const MIN_COMPARE_DUO_STEP_BAR_WIDTH_PX = 5
export const MAX_COMPARE_MULTI_BAR_WIDTH_PX = 7
export const MIN_COMPARE_MULTI_STEP_BAR_WIDTH_PX = 4
export const COMPARE_BAR_GAP_PX = 1

export type EvalStepChartMetric = 'tokens' | 'cost'

export const EVAL_STEP_CHART_METRICS: readonly EvalStepChartMetric[] = [
  'tokens',
  'cost',
]

export const EVAL_STEP_CHART_METRIC_LABELS: Record<
  EvalStepChartMetric,
  string
> = {
  tokens: 'Tokens',
  cost: 'Cost',
}

export type EvalStepChartAvailability = {
  readonly hasTokens: boolean
  readonly hasCost: boolean
  readonly hasFailedSteps: boolean
  readonly availableMetrics: readonly EvalStepChartMetric[]
  readonly hasAnyData: boolean
}

export type EvalStepChartGroupInput = {
  readonly runID: string
  readonly caseID: string
  readonly resultID?: string | null
  readonly groupKey: string
  readonly name: string
  readonly modelLabel?: string | null
  readonly isBase: boolean
  readonly color: string
  readonly currency?: string | null
  readonly errorCount?: number
  readonly stepCount?: number
  readonly steps: readonly EvalStep[]
}

export type EvalStepChartBar = {
  readonly groupKey: string
  readonly groupIndex: number
  readonly runID: string
  readonly caseID: string
  readonly resultID: string | null
  readonly seriesLabel: string
  readonly rawName: string
  readonly modelLabel: string | null
  readonly isBase: boolean
  readonly groupColor: string
  readonly stepID: string
  readonly stepIndex: number
  readonly stepOrder: number
  readonly stepName: string
  readonly kind: string
  readonly hasError: boolean
  readonly value: number | null
  readonly inputTokens: number | null
  readonly outputTokens: number | null
  readonly totalTokens: number | null
  readonly rawInputTokens: bigint | null
  readonly rawOutputTokens: bigint | null
  readonly rawTotalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly formattedValue: string
  readonly formattedInputTokens: string
  readonly formattedOutputTokens: string
  readonly formattedTotalTokens: string
  readonly formattedCost: string
}

export type EvalStepChartSlot = {
  readonly key: string
  readonly stepIndex: number
  readonly stepOrder: number
  readonly maxValue: number
  readonly bars: readonly EvalStepChartBar[]
}

export type EvalStepChartModel = {
  readonly metric: EvalStepChartMetric
  readonly hasTokens: boolean
  readonly hasCost: boolean
  readonly showMetricToggle: boolean
  readonly hasFailedSteps: boolean
  readonly hasPositiveMetric: boolean
  readonly hasChartContent: boolean
  readonly maxStepCount: number
  readonly xTickKeys: readonly string[]
  readonly yAxisLabel: string
  readonly currencyMode: EvalCurrencyMode
  readonly slots: readonly EvalStepChartSlot[]
  readonly slotByKey: ReadonlyMap<string, EvalStepChartSlot>
}

export type StepSlotClusterLayout = {
  readonly clusterX: number
  readonly clusterWidth: number
  readonly barWidth: number
  readonly gap: number
}

export type StepSlotBarGeometry = {
  readonly x: number
  readonly width: number
}

export type StepSlotPlacedBar = {
  readonly bar: EvalStepChartBar
  readonly x: number
  readonly width: number
}

export type StepSlotVisibleBarsGeometry = {
  readonly cluster: StepSlotClusterLayout
  readonly bars: readonly StepSlotPlacedBar[]
}

type StepTokenTotals = {
  readonly total: number | null
  readonly input: number | null
  readonly output: number | null
  readonly effectiveTotalBigInt: bigint | null
}

export type EvalStepHoverTooltipItem = {
  readonly key: string
  readonly label: string
  readonly color?: string
  readonly valueText: string
}

export type EvalStepHoverTooltipSummary = {
  readonly header: string
  readonly items: readonly EvalStepHoverTooltipItem[]
}

export function formatCompareStepTokensSummary(bar: EvalStepChartBar): string {
  if (!bar.formattedTotalTokens) return ''
  if (bar.formattedInputTokens || bar.formattedOutputTokens) {
    return `${bar.formattedTotalTokens} (${bar.formattedInputTokens || '0'} in / ${bar.formattedOutputTokens || '0'} out)`
  }
  return bar.formattedTotalTokens
}

export function buildStepHoverTooltipSummary(
  model: EvalStepChartModel,
  slot: EvalStepChartSlot,
  compareMode: boolean
): EvalStepHoverTooltipSummary | null {
  if (slot.bars.length === 0) return null
  if (!compareMode) {
    const bar = slot.bars[0]!
    const header = `Step ${bar.stepOrder} · ${bar.stepName}`
    const items: EvalStepHoverTooltipItem[] = []
    if (model.metric === 'cost') {
      if (bar.formattedCost) {
        items.push({
          key: 'cost',
          label: 'cost',
          valueText: bar.formattedCost,
        })
      } else if (bar.hasError) {
        items.push({
          key: 'status',
          label: 'status',
          color: 'var(--color-error)',
          valueText: 'failed',
        })
      }
    } else {
      if (bar.formattedInputTokens) {
        items.push({
          key: 'input',
          label: 'input',
          valueText: bar.formattedInputTokens,
        })
      }
      if (bar.formattedOutputTokens) {
        items.push({
          key: 'output',
          label: 'output',
          valueText: bar.formattedOutputTokens,
        })
      }
      if (bar.formattedTotalTokens) {
        items.push({
          key: 'total',
          label: 'total',
          valueText: bar.formattedTotalTokens,
        })
      } else if (bar.hasError) {
        items.push({
          key: 'status',
          label: 'status',
          color: 'var(--color-error)',
          valueText: 'failed',
        })
      }
    }
    if (items.length === 0) return null
    return { header, items }
  }

  let commonName: string | null = null
  let namesSame = true
  const items: EvalStepHoverTooltipItem[] = []
  for (const bar of slot.bars) {
    if (commonName === null) commonName = bar.stepName
    else if (commonName !== bar.stepName) namesSame = false
    const rawVal =
      model.metric === 'cost'
        ? bar.formattedCost
        : formatCompareStepTokensSummary(bar)
    const valText = rawVal
      ? bar.hasError
        ? `${rawVal} · failed`
        : rawVal
      : bar.hasError
        ? 'failed'
        : ''
    if (!valText) continue
    items.push({
      key: bar.groupKey,
      label: bar.seriesLabel,
      color: bar.groupColor,
      valueText: valText,
    })
  }
  if (items.length === 0) return null
  const header =
    namesSame && commonName
      ? `Step ${slot.stepOrder} · ${commonName}`
      : `Step ${slot.stepOrder}`
  return { header, items }
}

function hasStepCost(step: EvalStep): step is EvalStep & { cost: number } {
  return (
    step.cost !== null && step.cost !== undefined && Number.isFinite(step.cost)
  )
}

function hasStepBigInt(value: bigint | null | undefined): value is bigint {
  return value !== null && value !== undefined
}

function stepTokenTotals(step: EvalStep): StepTokenTotals {
  const input = hasStepBigInt(step.inputTokens)
    ? Number(step.inputTokens)
    : null
  const output = hasStepBigInt(step.outputTokens)
    ? Number(step.outputTokens)
    : null
  const rawTotal = hasStepBigInt(step.totalTokens)
    ? Number(step.totalTokens)
    : null
  if (rawTotal !== null) {
    return {
      total: rawTotal,
      input,
      output,
      effectiveTotalBigInt: step.totalTokens,
    }
  }
  if (input !== null || output !== null) {
    const combined = (step.inputTokens ?? 0n) + (step.outputTokens ?? 0n)
    return {
      total: Number(combined),
      input,
      output,
      effectiveTotalBigInt: combined,
    }
  }
  return { total: null, input: null, output: null, effectiveTotalBigInt: null }
}

function formatNullableBigInt(value: bigint | null | undefined): string {
  return hasStepBigInt(value) ? value.toLocaleString() : ''
}

function resolveGroupsCurrencyMode(
  groups: readonly EvalStepChartGroupInput[]
): EvalCurrencyMode {
  const seen = new Set<string>()
  for (const group of groups) {
    const groupCurr = group.currency?.trim()
    for (const step of group.steps) {
      if (!hasStepCost(step)) continue
      const stepCurr = step.costCurrency?.trim() || groupCurr
      if (stepCurr) seen.add(stepCurr)
    }
  }
  if (seen.size === 0) return { kind: 'none' }
  if (seen.size === 1) {
    const [currency] = seen
    return { kind: 'single', currency }
  }
  return { kind: 'mixed' }
}

function formatSeriesLabel(group: EvalStepChartGroupInput): string {
  return group.isBase ? `${group.name} · base` : group.name
}

export function detectStepChartAvailability(
  groups: readonly EvalStepChartGroupInput[]
): EvalStepChartAvailability {
  let hasTokens = false
  let hasCost = false
  let hasFailedSteps = false
  let hasPositiveTokens = false
  let hasPositiveCost = false

  for (const group of groups) {
    if ((group.errorCount ?? 0) > 0) {
      hasFailedSteps = true
    }
    for (const step of group.steps) {
      if (isEvalStepFailed(step)) hasFailedSteps = true
      const tokens = stepTokenTotals(step)
      if (tokens.total !== null) {
        hasTokens = true
        if (tokens.total > 0) hasPositiveTokens = true
      }
      if (hasStepCost(step)) {
        hasCost = true
        if (step.cost > 0) hasPositiveCost = true
      }
    }
  }

  const availableMetrics: EvalStepChartMetric[] = []
  if (hasTokens) availableMetrics.push('tokens')
  if (hasCost) availableMetrics.push('cost')

  return {
    hasTokens,
    hasCost,
    hasFailedSteps,
    availableMetrics,
    hasAnyData: hasPositiveTokens || hasPositiveCost,
  }
}

export function buildStepBandTicks(maxStepCount: number): string[] {
  if (maxStepCount <= 0) return []
  if (maxStepCount === 1) return ['1']
  if (maxStepCount <= 5) {
    const small: string[] = []
    for (let step = 1; step <= maxStepCount; step++) {
      small.push(String(step))
    }
    return small
  }
  const ticks: number[] = []
  for (let step = 1; step <= maxStepCount; step += 3) {
    if (step === maxStepCount || maxStepCount - step >= 2) {
      ticks.push(step)
    }
  }
  if (ticks[ticks.length - 1] !== maxStepCount) {
    ticks.push(maxStepCount)
  }
  return ticks.map(String)
}

function formatCompactScaled(scaled: number, maxDecimals: number): string {
  const factor = 10 ** maxDecimals
  const rounded = Math.round(scaled * factor) / factor
  return Number.isInteger(rounded) ? rounded.toFixed(0) : String(rounded)
}

export function formatStepAxisTokens(value: number): string {
  if (!Number.isFinite(value)) return ''
  if (value === 0) return '0'
  const abs = Math.abs(value)
  if (abs < 1_000) {
    return String(Math.round(value))
  }
  if (abs < 1_000_000) {
    return `${formatCompactScaled(value / 1_000, 1)}k`
  }
  return `${formatCompactScaled(value / 1_000_000, 2)}M`
}

type StepBarDimensions = {
  readonly barWidth: number
  readonly gap: number
}

function stepBarDimensions(
  bandwidth: number,
  groupCount: number
): StepBarDimensions {
  if (groupCount <= 1) {
    const usable = bandwidth * 0.62
    return {
      barWidth: Math.min(
        MAX_SINGLE_STEP_BAR_WIDTH_PX,
        Math.max(MIN_SINGLE_STEP_BAR_WIDTH_PX, usable)
      ),
      gap: 0,
    }
  }
  const gap = COMPARE_BAR_GAP_PX
  if (groupCount === 2) {
    const clusterBudget = bandwidth * 0.88
    const perGroup = (clusterBudget - gap) / 2
    return {
      barWidth: Math.min(
        MAX_COMPARE_DUO_BAR_WIDTH_PX,
        Math.max(MIN_COMPARE_DUO_STEP_BAR_WIDTH_PX, perGroup)
      ),
      gap,
    }
  }
  const perGroup = (bandwidth - gap * (groupCount - 1)) / groupCount
  return {
    barWidth: Math.min(
      MAX_COMPARE_MULTI_BAR_WIDTH_PX,
      Math.max(MIN_COMPARE_MULTI_STEP_BAR_WIDTH_PX, perGroup)
    ),
    gap,
  }
}

export function slotVisibleBars(
  slot: EvalStepChartSlot
): readonly EvalStepChartBar[] {
  return slot.bars
    .filter(bar => (bar.value !== null && bar.value > 0) || bar.hasError)
    .sort((a, b) => a.groupIndex - b.groupIndex)
}

export function computeStepSlotClusterLayout(
  bandX: number,
  bandwidth: number,
  groupCount: number,
  visibleCount: number = groupCount
): StepSlotClusterLayout {
  const { barWidth, gap } = stepBarDimensions(bandwidth, groupCount)
  const count = Math.max(1, visibleCount)
  const clusterWidth =
    visibleCount <= 0 ? barWidth : count * barWidth + (count - 1) * gap
  return {
    clusterX: bandX + (bandwidth - clusterWidth) / 2,
    clusterWidth,
    barWidth,
    gap,
  }
}

export function computeStepSlotVisibleBarsGeometry(
  slot: EvalStepChartSlot,
  bandX: number,
  bandwidth: number,
  groupCount: number
): StepSlotVisibleBarsGeometry {
  const visible = slotVisibleBars(slot)
  if (groupCount <= 1) {
    const cluster = computeStepSlotClusterLayout(bandX, bandwidth, 1, 1)
    const bars = visible.map(bar => ({
      bar,
      x: cluster.clusterX,
      width: cluster.barWidth,
    }))
    return { cluster, bars }
  }
  const cluster = computeStepSlotClusterLayout(
    bandX,
    bandwidth,
    groupCount,
    groupCount
  )
  const bars = visible.map(bar => {
    const geom = computeStepSlotBarGeometry(
      bandX,
      bandwidth,
      bar.groupIndex,
      groupCount
    )
    return {
      bar,
      x: geom.x,
      width: geom.width,
    }
  })
  return { cluster, bars }
}

export function computeStepSlotBarGeometry(
  bandX: number,
  bandwidth: number,
  groupIndex: number,
  groupCount: number
): StepSlotBarGeometry {
  const layout = computeStepSlotClusterLayout(
    bandX,
    bandwidth,
    groupCount,
    groupCount
  )
  return {
    x: layout.clusterX + groupIndex * (layout.barWidth + layout.gap),
    width: layout.barWidth,
  }
}

export function resolveGroupBarAtPointer(
  slot: EvalStepChartSlot,
  plotX: number,
  bandX: number,
  bandwidth: number,
  groupCount: number
): EvalStepChartBar | null {
  const visible = computeStepSlotVisibleBarsGeometry(
    slot,
    bandX,
    bandwidth,
    groupCount
  ).bars
  if (visible.length === 0) return null
  if (visible.length === 1 || groupCount <= 1) return visible[0]!.bar
  let bestBar = visible[0]!.bar
  let bestDist = Infinity
  for (const placed of visible) {
    const center = placed.x + placed.width / 2
    const dist = Math.abs(plotX - center)
    if (dist < bestDist) {
      bestDist = dist
      bestBar = placed.bar
    }
  }
  return bestBar
}

export function buildEvalStepChartModel(
  groups: readonly EvalStepChartGroupInput[],
  requestedMetric: EvalStepChartMetric
): EvalStepChartModel {
  const availability = detectStepChartAvailability(groups)
  const effectiveMetric: EvalStepChartMetric =
    requestedMetric === 'cost' && availability.hasCost
      ? 'cost'
      : availability.hasTokens
        ? 'tokens'
        : availability.hasCost
          ? 'cost'
          : 'tokens'

  const showMetricToggle = availability.hasTokens && availability.hasCost

  let maxStepCount = 0
  for (const group of groups) {
    if (group.steps.length > maxStepCount) {
      maxStepCount = group.steps.length
    }
  }

  const currencyMode = resolveGroupsCurrencyMode(groups)
  const slots: EvalStepChartSlot[] = []
  const slotByKey = new Map<string, EvalStepChartSlot>()
  let hasPositiveMetric = false

  for (let idx = 0; idx < maxStepCount; idx++) {
    const stepOrder = idx + 1
    const key = String(stepOrder)
    const bars: EvalStepChartBar[] = []
    let maxValue = 0

    for (let gIdx = 0; gIdx < groups.length; gIdx++) {
      const group = groups[gIdx]!
      const step = group.steps[idx]
      if (!step) continue

      const hasError = isEvalStepFailed(step)
      const tokens = stepTokenTotals(step)
      const stepCost = hasStepCost(step) ? step.cost : null
      const stepCurr =
        step.costCurrency?.trim() || group.currency?.trim() || null
      const value = effectiveMetric === 'cost' ? stepCost : tokens.total
      if (value !== null && value > 0) {
        hasPositiveMetric = true
        if (value > maxValue) maxValue = value
      }

      const formattedInputTokens = formatNullableBigInt(step.inputTokens)
      const formattedOutputTokens = formatNullableBigInt(step.outputTokens)
      const formattedTotalTokens = formatNullableBigInt(
        tokens.effectiveTotalBigInt
      )
      const formattedCost =
        stepCost !== null
          ? formatEvalCost(stepCost, stepCurr, currencyMode)
          : ''

      const formattedValue =
        effectiveMetric === 'cost' ? formattedCost : formattedTotalTokens

      bars.push({
        groupKey: group.groupKey,
        groupIndex: gIdx,
        runID: group.runID,
        caseID: group.caseID,
        resultID: group.resultID ?? null,
        seriesLabel: formatSeriesLabel(group),
        rawName: group.name,
        modelLabel: group.modelLabel?.trim() || null,
        isBase: group.isBase,
        groupColor: group.color,
        stepID: step.id,
        stepIndex: idx,
        stepOrder,
        stepName: stepDisplayName(step),
        kind: step.kind?.trim() ?? '',
        hasError,
        value,
        inputTokens: tokens.input,
        outputTokens: tokens.output,
        totalTokens: tokens.total,
        rawInputTokens: step.inputTokens ?? null,
        rawOutputTokens: step.outputTokens ?? null,
        rawTotalTokens: tokens.effectiveTotalBigInt,
        cost: stepCost,
        costCurrency: stepCurr,
        formattedValue,
        formattedInputTokens,
        formattedOutputTokens,
        formattedTotalTokens,
        formattedCost,
      })
    }

    const slot: EvalStepChartSlot = {
      key,
      stepIndex: idx,
      stepOrder,
      maxValue,
      bars,
    }
    slots.push(slot)
    slotByKey.set(key, slot)
  }

  const yAxisLabel =
    effectiveMetric === 'cost'
      ? currencyMode.kind === 'single'
        ? currencyMode.currency
        : 'cost'
      : 'tokens'

  return {
    metric: effectiveMetric,
    hasTokens: availability.hasTokens,
    hasCost: availability.hasCost,
    showMetricToggle,
    hasFailedSteps: availability.hasFailedSteps,
    hasPositiveMetric,
    hasChartContent:
      maxStepCount > 0 &&
      (availability.hasAnyData || availability.hasFailedSteps),
    maxStepCount,
    xTickKeys: buildStepBandTicks(maxStepCount),
    yAxisLabel,
    currencyMode,
    slots,
    slotByKey,
  }
}
