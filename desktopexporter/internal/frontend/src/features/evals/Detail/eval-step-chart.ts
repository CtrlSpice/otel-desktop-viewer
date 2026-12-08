import { scaleLinear } from 'd3-scale'
import type { EvalStep } from '@/types/eval-types'
import { formatEvalCost, type EvalCurrencyMode } from '../eval-format'
import { isEvalStepFailed, stepDisplayName } from '../eval-steps'

export type EvalStepChartMetric = 'total' | 'input' | 'output' | 'cost'

export const EVAL_STEP_CHART_METRICS: readonly EvalStepChartMetric[] = [
  'total',
  'input',
  'output',
  'cost',
]

export const EVAL_STEP_CHART_METRIC_LABELS: Record<
  EvalStepChartMetric,
  string
> = {
  total: 'Total',
  input: 'Input',
  output: 'Output',
  cost: 'Cost',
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
  readonly currency: string | null
  readonly steps: readonly EvalStep[]
}

export type EvalStepChartAvailability = {
  readonly hasTotal: boolean
  readonly hasInput: boolean
  readonly hasOutput: boolean
  readonly hasCost: boolean
  readonly availableMetrics: readonly EvalStepChartMetric[]
  readonly hasAnyData: boolean
}

export type EvalStepChartPoint = {
  readonly groupKey: string
  readonly runID: string
  readonly caseID: string
  readonly resultID: string | null
  readonly seriesLabel: string
  readonly color: string
  readonly stepID: string
  readonly stepIndex: number
  readonly stepOrder: number
  readonly stepName: string
  readonly kind: string
  readonly hasError: boolean
  readonly value: number
  readonly rawTotalTokens: bigint | null
  readonly rawInputTokens: bigint | null
  readonly rawOutputTokens: bigint | null
  readonly rawCacheTokens: bigint | null
  readonly rawReasoningTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly formattedValue: string
  readonly formattedTotalTokens: string
  readonly formattedInputTokens: string
  readonly formattedOutputTokens: string
  readonly formattedCacheTokens: string
  readonly formattedReasoningTokens: string
  readonly formattedCost: string
}

export type EvalStepChartSeries = {
  readonly groupKey: string
  readonly runID: string
  readonly caseID: string
  readonly resultID: string | null
  readonly label: string
  readonly rawName: string
  readonly modelLabel: string | null
  readonly isBase: boolean
  readonly color: string
  readonly currency: string | null
  readonly endValueText: string
  readonly points: readonly EvalStepChartPoint[]
}

export type EvalStepChartModel = {
  readonly mode: 'area' | 'multi-line'
  readonly metric: EvalStepChartMetric
  readonly availability: EvalStepChartAvailability
  readonly availableMetrics: readonly EvalStepChartMetric[]
  readonly hasAnyData: boolean
  readonly maxStepCount: number
  readonly xDomain: readonly [number, number]
  readonly yAxisLabel: string
  readonly currencyMode: EvalCurrencyMode
  readonly series: readonly EvalStepChartSeries[]
  readonly areaData: readonly EvalStepChartPoint[]
}

function hasStepCost(step: EvalStep): step is EvalStep & { cost: number } {
  return (
    step.cost !== null && step.cost !== undefined && Number.isFinite(step.cost)
  )
}

function hasStepBigInt(value: bigint | null | undefined): value is bigint {
  return value !== null && value !== undefined
}

function metricStepValue(
  step: EvalStep,
  metric: EvalStepChartMetric
): number | null {
  switch (metric) {
    case 'total':
      return hasStepBigInt(step.totalTokens) ? Number(step.totalTokens) : null
    case 'input':
      return hasStepBigInt(step.inputTokens) ? Number(step.inputTokens) : null
    case 'output':
      return hasStepBigInt(step.outputTokens) ? Number(step.outputTokens) : null
    case 'cost':
      return hasStepCost(step) ? step.cost : null
  }
}

function formatNullableBigInt(value: bigint | null | undefined): string {
  return hasStepBigInt(value) ? value.toLocaleString() : ''
}

function formatPointMetricValue(
  metric: EvalStepChartMetric,
  formattedTotalTokens: string,
  formattedInputTokens: string,
  formattedOutputTokens: string,
  formattedCost: string
): string {
  switch (metric) {
    case 'total':
      return formattedTotalTokens
    case 'input':
      return formattedInputTokens
    case 'output':
      return formattedOutputTokens
    case 'cost':
      return formattedCost
  }
}

export function detectStepChartAvailability(
  groups: readonly EvalStepChartGroupInput[]
): EvalStepChartAvailability {
  let hasTotal = false
  let hasInput = false
  let hasOutput = false
  let hasCost = false

  for (const group of groups) {
    for (const step of group.steps) {
      if (!hasTotal && hasStepBigInt(step.totalTokens)) hasTotal = true
      if (!hasInput && hasStepBigInt(step.inputTokens)) hasInput = true
      if (!hasOutput && hasStepBigInt(step.outputTokens)) hasOutput = true
      if (!hasCost && hasStepCost(step)) hasCost = true
      if (hasTotal && hasInput && hasOutput && hasCost) break
    }
    if (hasTotal && hasInput && hasOutput && hasCost) break
  }

  const availableMetrics: EvalStepChartMetric[] = []
  if (hasTotal) availableMetrics.push('total')
  if (hasInput) availableMetrics.push('input')
  if (hasOutput) availableMetrics.push('output')
  if (hasCost) availableMetrics.push('cost')

  return {
    hasTotal,
    hasInput,
    hasOutput,
    hasCost,
    availableMetrics,
    hasAnyData: availableMetrics.length > 0,
  }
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

export function buildStepChartTicks(maxStepCount: number): number[] {
  if (maxStepCount <= 1) return [1]
  const raw = scaleLinear()
    .domain([1, maxStepCount])
    .ticks(Math.min(maxStepCount, 5))
  const out: number[] = []
  const seen = new Set<number>()
  for (const value of raw) {
    if (
      Number.isInteger(value) &&
      value >= 1 &&
      value <= maxStepCount &&
      !seen.has(value)
    ) {
      seen.add(value)
      out.push(value)
    }
  }
  if (out.length === 0) {
    return [1, maxStepCount]
  }
  return out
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

export function buildEvalStepChartModel(
  groups: readonly EvalStepChartGroupInput[],
  requestedMetric: EvalStepChartMetric
): EvalStepChartModel {
  const availability = detectStepChartAvailability(groups)
  const effectiveMetric: EvalStepChartMetric =
    availability.availableMetrics.includes(requestedMetric)
      ? requestedMetric
      : (availability.availableMetrics[0] ?? 'total')

  const currencyMode = resolveGroupsCurrencyMode(groups)
  const mode: 'area' | 'multi-line' =
    groups.length === 1 ? 'area' : 'multi-line'

  let maxStepCount = 1
  for (const group of groups) {
    if (group.steps.length > maxStepCount) {
      maxStepCount = group.steps.length
    }
  }

  const builtSeries: EvalStepChartSeries[] = []
  let maxOrderObserved = 1

  for (const group of groups) {
    const label = formatSeriesLabel(group)
    const points: EvalStepChartPoint[] = []

    for (let idx = 0; idx < group.steps.length; idx++) {
      const step = group.steps[idx]!
      const value = metricStepValue(step, effectiveMetric)
      if (value === null) continue

      const stepOrder = idx + 1
      if (stepOrder > maxOrderObserved) maxOrderObserved = stepOrder

      const stepCost = hasStepCost(step) ? step.cost : null
      const stepCurr = step.costCurrency?.trim() || group.currency

      const formattedTotalTokens = formatNullableBigInt(step.totalTokens)
      const formattedInputTokens = formatNullableBigInt(step.inputTokens)
      const formattedOutputTokens = formatNullableBigInt(step.outputTokens)
      const formattedCacheTokens = formatNullableBigInt(step.cacheTokens)
      const formattedReasoningTokens = formatNullableBigInt(
        step.reasoningTokens
      )
      const formattedCost =
        stepCost !== null
          ? formatEvalCost(stepCost, stepCurr, currencyMode)
          : ''
      const formattedValue = formatPointMetricValue(
        effectiveMetric,
        formattedTotalTokens,
        formattedInputTokens,
        formattedOutputTokens,
        formattedCost
      )

      points.push({
        groupKey: group.groupKey,
        runID: group.runID,
        caseID: group.caseID,
        resultID: group.resultID ?? null,
        seriesLabel: label,
        color: group.color,
        stepID: step.id,
        stepIndex: idx,
        stepOrder,
        stepName: stepDisplayName(step),
        kind: step.kind?.trim() ?? '',
        hasError: isEvalStepFailed(step),
        value,
        rawTotalTokens: step.totalTokens ?? null,
        rawInputTokens: step.inputTokens ?? null,
        rawOutputTokens: step.outputTokens ?? null,
        rawCacheTokens: step.cacheTokens ?? null,
        rawReasoningTokens: step.reasoningTokens ?? null,
        cost: stepCost,
        costCurrency: stepCurr,
        formattedValue,
        formattedTotalTokens,
        formattedInputTokens,
        formattedOutputTokens,
        formattedCacheTokens,
        formattedReasoningTokens,
        formattedCost,
      })
    }

    const lastPoint = points[points.length - 1]
    const endValueText = lastPoint
      ? effectiveMetric === 'cost'
        ? lastPoint.formattedCost
        : formatStepAxisTokens(lastPoint.value)
      : ''

    builtSeries.push({
      groupKey: group.groupKey,
      runID: group.runID,
      caseID: group.caseID,
      resultID: group.resultID ?? null,
      label,
      rawName: group.name,
      modelLabel: group.modelLabel?.trim() || null,
      isBase: group.isBase,
      color: group.color,
      currency: group.currency,
      endValueText,
      points,
    })
  }

  const effectiveMaxStep = Math.max(maxStepCount, maxOrderObserved)
  const xDomain: readonly [number, number] =
    effectiveMaxStep <= 1 ? [0.5, 1.5] : [1, effectiveMaxStep]

  const yAxisLabel =
    effectiveMetric === 'cost'
      ? currencyMode.kind === 'single'
        ? currencyMode.currency
        : 'cost'
      : 'tokens'

  return {
    mode,
    metric: effectiveMetric,
    availability,
    availableMetrics: availability.availableMetrics,
    hasAnyData: availability.hasAnyData,
    maxStepCount: effectiveMaxStep,
    xDomain,
    yAxisLabel,
    currencyMode,
    series: builtSeries,
    areaData: builtSeries[0]?.points ?? [],
  }
}

export type EvalStepPointHit = {
  readonly point: EvalStepChartPoint
  readonly distance: number
}

export function nearestStepChartPointAtPointer(
  seriesList: readonly EvalStepChartSeries[],
  pointerX: number,
  pointerY: number,
  xScale: (x: number) => number,
  yScale: (y: number) => number,
  preferredGroupKey?: string
): EvalStepPointHit | null {
  let best: EvalStepPointHit | null = null
  for (const series of seriesList) {
    if (preferredGroupKey && series.groupKey !== preferredGroupKey) continue
    for (const point of series.points) {
      const dist = Math.hypot(
        xScale(point.stepOrder) - pointerX,
        yScale(point.value) - pointerY
      )
      if (!Number.isFinite(dist)) continue
      if (best === null || dist < best.distance) {
        best = { point, distance: dist }
      }
    }
  }
  if (best === null && preferredGroupKey) {
    return nearestStepChartPointAtPointer(
      seriesList,
      pointerX,
      pointerY,
      xScale,
      yScale
    )
  }
  return best
}
