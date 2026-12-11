import { scaleLinear } from 'd3-scale'
import { area, line } from 'd3-shape'
import type { EvalStep } from '@/types/eval-types'
import {
  formatEvalCompactTokens,
  formatEvalCost,
  type EvalCurrencyMode,
} from '../eval-format'
import { isEvalStepFailed, stepDisplayName } from '../eval-steps'

export const STEP_CHART_DOMAIN_PAD = 0.5

/** Compute the full continuous X domain covering steps 1..maxStepCount with half-step margins. */
export function computeStepChartFullDomain(
  maxStepCount: number
): [number, number] {
  const safeMax = Math.max(1, Math.trunc(maxStepCount))
  return [STEP_CHART_DOMAIN_PAD, safeMax + STEP_CHART_DOMAIN_PAD]
}

/** Compute an upper Y bound with slight headroom above peak values so error dots are never clipped. */
export function computeStepChartYDomainMax(
  maxDataValue: number,
  metric: EvalStepChartMetric
): number {
  if (!Number.isFinite(maxDataValue) || maxDataValue <= 0) {
    return metric === 'cost' ? 0.01 : 10
  }
  const paddedMax = maxDataValue * 1.06
  const scale = scaleLinear().domain([0, paddedMax]).nice(3)
  const upper = Number(scale.domain()[1])
  return Number.isFinite(upper) && upper > 0 ? upper : paddedMax
}

/** Generate non-overlapping integer step ticks strictly inside the visible X domain. */
export function computeNumericStepTicks(
  domainMin: number,
  domainMax: number,
  maxStepCount: number,
  plotInnerWidth: number
): number[] {
  const safeMax = Math.max(0, Math.trunc(maxStepCount))
  if (safeMax <= 0) return []
  const lo = Math.min(domainMin, domainMax)
  const hi = Math.max(domainMin, domainMax)
  const startStep = Math.max(1, Math.ceil(lo - 0.001))
  const endStep = Math.min(safeMax, Math.floor(hi + 0.001))
  if (startStep > endStep) {
    const mid = Math.max(1, Math.min(safeMax, Math.round((lo + hi) / 2)))
    return [mid]
  }
  const visibleCount = endStep - startStep + 1
  const maxLabels = Math.max(2, Math.floor(Math.max(80, plotInnerWidth) / 38))
  if (visibleCount <= maxLabels) {
    const ticks: number[] = []
    for (let s = startStep; s <= endStep; s++) {
      ticks.push(s)
    }
    return ticks
  }
  const stride = Math.max(
    1,
    Math.ceil((visibleCount - 1) / Math.max(1, maxLabels - 1))
  )
  const ticks: number[] = []
  for (let s = startStep; s <= endStep; s += stride) {
    ticks.push(s)
  }
  const last = ticks[ticks.length - 1]
  if (last !== undefined && last < endStep) {
    if (endStep - last >= stride * 0.6) {
      ticks.push(endStep)
    } else {
      ticks[ticks.length - 1] = endStep
    }
  }
  const span = hi - lo
  const width = Math.max(80, plotInnerWidth)
  while (ticks.length > 1 && span > 0) {
    const tail = ticks[ticks.length - 1]
    const px = ((tail - lo) / span) * width
    const halfWidth = Math.max(6, String(tail).length * 3.5)
    if (px + halfWidth <= width + 4) break
    ticks.pop()
  }
  return ticks
}

export function formatStepChartYAxisOptionLabel(
  metric: EvalStepChartMetric,
  currencyMode: {
    readonly kind: 'none' | 'single' | 'mixed'
    readonly currency?: string
  }
): string {
  if (metric === 'tokens') return 'Tokens'
  if (currencyMode.kind === 'single' && currencyMode.currency?.trim()) {
    return `Cost (${currencyMode.currency.trim()})`
  }
  return 'Cost'
}

export function formatStepChartYAxisControlLabel(
  model: EvalStepChartModel
): string {
  return formatStepChartYAxisOptionLabel(model.metric, model.currencyMode)
}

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
  readonly yAxisLabel: string
  readonly currencyMode: EvalCurrencyMode
  readonly slots: readonly EvalStepChartSlot[]
  readonly slotByKey: ReadonlyMap<string, EvalStepChartSlot>
}

export type EvalStepLinePoint = {
  readonly stepOrder: number
  readonly stepIndex: number
  readonly value: number
  readonly bar: EvalStepChartBar
}

export type EvalStepLineSeries = {
  readonly groupKey: string
  readonly groupIndex: number
  readonly runID: string
  readonly color: string
  readonly seriesLabel: string
  readonly points: readonly EvalStepLinePoint[]
}

export type EvalStepHighlightDot = {
  readonly key: string
  readonly slotKey: string
  readonly bar: EvalStepChartBar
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

export const formatStepAxisTokens = formatEvalCompactTokens

/** Collect measured positive points per group in step order without inserting fake zero drops. */
export function buildEvalStepLineSeries(
  model: EvalStepChartModel,
  groups: readonly EvalStepChartGroupInput[]
): EvalStepLineSeries[] {
  const buckets = new Map<string, EvalStepLinePoint[]>()
  for (const group of groups) {
    buckets.set(group.groupKey, [])
  }

  for (const slot of model.slots) {
    for (const bar of slot.bars) {
      if (bar.value === null || bar.value <= 0) continue
      const target = buckets.get(bar.groupKey)
      if (!target) continue
      target.push({
        stepOrder: slot.stepOrder,
        stepIndex: slot.stepIndex,
        value: bar.value,
        bar,
      })
    }
  }

  const result: EvalStepLineSeries[] = []
  for (let i = 0; i < groups.length; i++) {
    const group = groups[i]!
    result.push({
      groupKey: group.groupKey,
      groupIndex: i,
      runID: group.runID,
      color: group.color,
      seriesLabel: formatSeriesLabel(group),
      points: buckets.get(group.groupKey) ?? [],
    })
  }
  return result
}

function projectSeriesCoordinates(
  points: readonly EvalStepLinePoint[],
  xScale: (x: number) => number | undefined,
  yScale: (y: number) => number | undefined
): Array<[number, number]> {
  const coords: Array<[number, number]> = []
  for (const point of points) {
    const px = xScale(point.stepOrder)
    const py = yScale(point.value)
    if (
      px !== undefined &&
      py !== undefined &&
      Number.isFinite(px) &&
      Number.isFinite(py)
    ) {
      coords.push([px, py])
    }
  }
  return coords
}

/** Build a continuous SVG polyline path connecting measured positive step points. */
export function buildEvalStepLinePathData(
  points: readonly EvalStepLinePoint[],
  xScale: (x: number) => number | undefined,
  yScale: (y: number) => number | undefined
): string | null {
  if (points.length < 2) return null
  const coords = projectSeriesCoordinates(points, xScale, yScale)
  if (coords.length < 2) return null
  const generator = line<[number, number]>()
    .x(d => d[0])
    .y(d => d[1])
  return generator(coords) ?? null
}

/** Build a subtle area fill path under a single continuous trajectory. */
export function buildEvalStepAreaPathData(
  points: readonly EvalStepLinePoint[],
  xScale: (x: number) => number | undefined,
  yScale: (y: number) => number | undefined,
  baselineY: number
): string | null {
  if (points.length < 2 || !Number.isFinite(baselineY)) return null
  const coords = projectSeriesCoordinates(points, xScale, yScale)
  if (coords.length < 2) return null
  const generator = area<[number, number]>()
    .x(d => d[0])
    .y0(baselineY)
    .y1(d => d[1])
  return generator(coords) ?? null
}

/** Resolve Y pixel coordinate for an error dot at its metric value or above the baseline. */
export function resolveErrorDotY(
  bar: EvalStepChartBar,
  yScale: (y: number) => number | undefined,
  baselineY: number
): number | null {
  const safeBase = Number.isFinite(baselineY) ? baselineY : null
  if (bar.value !== null && bar.value > 0) {
    const scaled = yScale(bar.value)
    if (scaled !== undefined && Number.isFinite(scaled)) {
      return scaled
    }
  }
  return safeBase !== null ? Math.max(4, safeBase - 4) : null
}

/** Select the closest plotted group in a step slot by Y distance to pointerPlotY. */
export function resolveClosestGroupBarAtY(
  slot: EvalStepChartSlot,
  pointerPlotY: number,
  yScale: (y: number) => number | undefined,
  baselineY: number,
  preferredGroupKey: string | null = null
): EvalStepChartBar | null {
  if (slot.bars.length === 0) return null
  if (slot.bars.length === 1) return slot.bars[0]!
  let bestBar: EvalStepChartBar | null = null
  let bestDist = Infinity
  let bestHasVisual = false
  const epsilon = 0.001

  for (const bar of slot.bars) {
    const hasPositive = bar.value !== null && bar.value > 0
    const hasVisual = hasPositive || bar.hasError
    let barY = baselineY
    if (hasPositive && bar.value !== null) {
      const scaled = yScale(bar.value)
      if (scaled !== undefined && Number.isFinite(scaled)) {
        barY = scaled
      }
    } else if (bar.hasError) {
      barY = Math.max(4, baselineY - 4)
    }
    const dist = Math.abs(pointerPlotY - barY)
    if (bestBar === null) {
      bestBar = bar
      bestDist = dist
      bestHasVisual = hasVisual
      continue
    }
    if (hasVisual && !bestHasVisual) {
      bestBar = bar
      bestDist = dist
      bestHasVisual = true
      continue
    }
    if (hasVisual === bestHasVisual) {
      if (
        dist + epsilon < bestDist ||
        (Math.abs(dist - bestDist) <= epsilon &&
          preferredGroupKey !== null &&
          bar.groupKey === preferredGroupKey)
      ) {
        bestBar = bar
        bestDist = dist
      }
    }
  }
  return bestBar
}

/** Collect unique positive non-error highlight dots for active, hovered, and keyboard slots. */
export function collectVisibleStepHighlightDots(
  slots: readonly (EvalStepChartSlot | null)[],
  soloGroupKeys: ReadonlySet<string>
): EvalStepHighlightDot[] {
  const dots: EvalStepHighlightDot[] = []
  const seen = new Set<string>()
  for (const slot of slots) {
    if (!slot) continue
    for (const bar of slot.bars) {
      if (bar.hasError) continue
      if (bar.value === null || bar.value <= 0) continue
      if (soloGroupKeys.has(bar.groupKey)) continue
      const key = `${bar.groupKey}:${bar.stepID}`
      if (seen.has(key)) continue
      seen.add(key)
      dots.push({ key, slotKey: slot.key, bar })
    }
  }
  return dots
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
    yAxisLabel,
    currencyMode,
    slots,
    slotByKey,
  }
}
