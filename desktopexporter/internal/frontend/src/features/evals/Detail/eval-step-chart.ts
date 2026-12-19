import { scaleLinear } from 'd3-scale'
import type { EvalStep } from '@/types/eval-types'
import { formatDuration } from '@/utils/time'
import {
  formatEvalCompactTokens,
  formatEvalCost,
  type EvalCurrencyMode,
} from '../eval-format'
import { isEvalStepFailed, stepDisplayName } from '../eval-steps'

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
  readonly trialLabel?: string | null
  readonly modelLabel?: string | null
  readonly runModel?: string | null
  readonly model?: string | null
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
  readonly trialLabel: string | null
  readonly seriesLabel: string
  readonly rawName: string
  readonly modelLabel: string | null
  readonly model: string | null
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
  readonly duration: bigint | null
  readonly formattedValue: string
  readonly formattedInputTokens: string
  readonly formattedOutputTokens: string
  readonly formattedTotalTokens: string
  readonly formattedCost: string
  readonly formattedDuration: string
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

export type EvalStepScatterPoint = {
  readonly id: string
  readonly bar: EvalStepChartBar
  readonly stepOrder: number
  readonly stepIndex: number
  readonly x: number
  readonly y: number
  readonly hasError: boolean
  readonly color: string
}

export type EvalStepScatterPositionedPoint = EvalStepScatterPoint & {
  readonly pxOffsetX: number
}

export type EvalStepScatterYAxis = {
  readonly yDomain: readonly [number, number]
  readonly yTicks: readonly number[]
}

type StepTokenTotals = {
  readonly total: number | null
  readonly input: number | null
  readonly output: number | null
  readonly effectiveTotalBigInt: bigint | null
}

export type EvalStepCellHoverItem = {
  readonly key: string
  readonly label: string
  readonly color?: string
  readonly isDot?: boolean
  readonly isError?: boolean
  readonly valueText: string
}

export type EvalStepCellHoverDetails = {
  readonly header: string
  readonly items: readonly EvalStepCellHoverItem[]
}

export type EvalStepScatterHoverRow = {
  readonly key: string
  readonly label: string
  readonly model?: string | null
  readonly color: string
  readonly valueText: string
  readonly isError: boolean
  readonly isSubtle: boolean
}

export type EvalStepScatterHoverDetails = {
  readonly header: string
  readonly rows: readonly EvalStepScatterHoverRow[]
  readonly singleItems: readonly EvalStepCellHoverItem[] | null
}

export function formatCompareStepTokensSummary(bar: EvalStepChartBar): string {
  if (!bar.formattedTotalTokens) return ''
  if (bar.formattedInputTokens || bar.formattedOutputTokens) {
    return `${bar.formattedTotalTokens} (${bar.formattedInputTokens || '0'} in / ${bar.formattedOutputTokens || '0'} out)`
  }
  return bar.formattedTotalTokens
}

export function buildStepCellHoverDetails(
  bar: EvalStepChartBar,
  model: EvalStepChartModel,
  isMultiGroup: boolean,
  isCrossRun: boolean
): EvalStepCellHoverDetails {
  const header = `Step ${bar.stepOrder} · ${bar.stepName}`
  const items: EvalStepCellHoverItem[] = []

  if (isMultiGroup) {
    if (isCrossRun) {
      items.push({
        key: 'run',
        label: 'run',
        color: bar.groupColor,
        isDot: true,
        valueText: bar.seriesLabel,
      })
    } else {
      items.push({
        key: 'attempt',
        label: 'attempt',
        valueText: bar.trialLabel ?? bar.seriesLabel,
      })
    }
  }

  const pushTokens = () => {
    const tokensText = formatCompareStepTokensSummary(bar)
    if (!tokensText) return
    items.push({
      key: 'tokens',
      label: 'tokens',
      valueText: tokensText,
    })
  }

  const pushCost = () => {
    if (!bar.formattedCost) return
    items.push({
      key: 'cost',
      label: 'cost',
      valueText: bar.formattedCost,
    })
  }

  if (model.metric === 'cost') {
    pushCost()
    pushTokens()
  } else {
    pushTokens()
    pushCost()
  }

  if (bar.formattedDuration) {
    items.push({
      key: 'duration',
      label: 'duration',
      valueText: bar.formattedDuration,
    })
  }

  if (bar.hasError) {
    items.push({
      key: 'status',
      label: 'status',
      color: 'var(--color-error)',
      isDot: true,
      isError: true,
      valueText: 'failed',
    })
  }

  if (items.length === 0) {
    items.push({
      key: 'type',
      label: 'type',
      valueText: bar.kind || 'step',
    })
  }

  return { header, items }
}

/** Build tooltip details for every attempt present at the hovered step column. */
export function buildStepScatterHoverDetails(
  slot: EvalStepChartSlot,
  model: EvalStepChartModel,
  isMultiGroup: boolean,
  isCrossRun: boolean
): EvalStepScatterHoverDetails | null {
  if (slot.bars.length === 0) return null
  if (!isMultiGroup && slot.bars.length === 1) {
    const single = buildStepCellHoverDetails(slot.bars[0]!, model, false, false)
    return {
      header: single.header,
      rows: [],
      singleItems: single.items,
    }
  }

  const rows: EvalStepScatterHoverRow[] = []
  for (const bar of slot.bars) {
    const metricText =
      model.metric === 'cost'
        ? bar.formattedCost || bar.formattedTotalTokens
        : bar.formattedTotalTokens || bar.formattedCost
    const valueText = bar.hasError
      ? metricText
        ? `${metricText} · error`
        : 'error'
      : metricText || bar.stepName || bar.kind || 'step'

    rows.push({
      key: `${bar.groupKey}:${bar.stepID}`,
      label: isCrossRun ? bar.seriesLabel : (bar.trialLabel ?? bar.seriesLabel),
      model: bar.model,
      color: bar.hasError ? 'var(--color-error)' : bar.groupColor,
      valueText,
      isError: bar.hasError,
      isSubtle: !bar.hasError && !metricText,
    })
  }

  return {
    header: `Step ${slot.stepOrder}`,
    rows,
    singleItems: null,
  }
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
  const trial = group.trialLabel?.trim()
  const baseName =
    trial && !group.name.includes(trial) ? `${group.name} ${trial}` : group.name
  return group.isBase ? `${baseName} · base` : baseName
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

function formatCompactCostAmount(value: number): string {
  if (!Number.isFinite(value) || value === 0) return '0'
  const abs = Math.abs(value)
  const raw = abs >= 1 ? value.toFixed(2) : value.toFixed(6)
  return raw.replace(/\.?0+$/, '')
}

/** Format compact Y-axis ticks for the steps scatter plot (tokens or currency). */
export function formatStepScatterYAxisTick(
  value: number,
  model: Pick<EvalStepChartModel, 'metric' | 'currencyMode'>
): string {
  if (!Number.isFinite(value)) return ''
  if (model.metric === 'tokens') {
    return formatEvalCompactTokens(value)
  }
  const amount = formatCompactCostAmount(value)
  if (
    model.currencyMode.kind === 'single' &&
    model.currencyMode.currency.toUpperCase() === 'USD'
  ) {
    return `$${amount}`
  }
  return amount
}

/** Compute Y domain (~8% headroom) and up to 3 positive tick marks for the steps scatter plot. */
export function computeStepScatterYAxis(
  model: EvalStepChartModel
): EvalStepScatterYAxis {
  if (!model.hasPositiveMetric) {
    return { yDomain: [0, 1], yTicks: [] }
  }
  let maxPositive = 0
  for (const slot of model.slots) {
    if (slot.maxValue > maxPositive) {
      maxPositive = slot.maxValue
    }
  }
  if (!Number.isFinite(maxPositive) || maxPositive <= 0) {
    return { yDomain: [0, 1], yTicks: [] }
  }

  const paddedMax = maxPositive * 1.08
  const niced = scaleLinear().domain([0, paddedMax]).nice(3)
  const rawMax = Number(niced.domain()[1])
  let domainMax =
    Number.isFinite(rawMax) && rawMax > maxPositive ? rawMax : paddedMax
  if (model.metric === 'tokens' && domainMax < 2) {
    domainMax = Math.max(2, Math.ceil(paddedMax))
  }

  let candidateTicks = scaleLinear().domain([0, domainMax]).ticks(3)
  if (model.metric === 'tokens') {
    const integerTicks: number[] = []
    for (const tick of candidateTicks) {
      if (Number.isInteger(tick) && tick >= 0 && tick <= domainMax + 1e-9) {
        integerTicks.push(tick)
      }
    }
    candidateTicks = integerTicks
  } else {
    const finiteTicks: number[] = []
    for (const tick of candidateTicks) {
      if (Number.isFinite(tick) && tick >= 0 && tick <= domainMax + 1e-9) {
        finiteTicks.push(tick)
      }
    }
    candidateTicks = finiteTicks
  }

  if (candidateTicks.length > 4) {
    candidateTicks = scaleLinear().domain([0, domainMax]).ticks(2)
  }

  const seenLabels = new Set<string>()
  const yTicks: number[] = []
  for (const tick of candidateTicks) {
    const label = formatStepScatterYAxisTick(tick, model)
    if (!label || seenLabels.has(label)) continue
    seenLabels.add(label)
    yTicks.push(tick)
  }

  return {
    yDomain: [0, domainMax],
    yTicks,
  }
}

/** Collect scatter points: only positive-metric steps or failed steps (at y = value > 0 ? value : 0). */
export function buildStepScatterPoints(
  model: EvalStepChartModel
): EvalStepScatterPoint[] {
  const points: EvalStepScatterPoint[] = []
  for (const slot of model.slots) {
    for (const bar of slot.bars) {
      const hasPositiveValue = bar.value !== null && bar.value > 0
      if (!hasPositiveValue && !bar.hasError) continue
      const y = hasPositiveValue && bar.value !== null ? bar.value : 0
      points.push({
        id: `${bar.groupKey}:${bar.stepID}`,
        bar,
        stepOrder: bar.stepOrder,
        stepIndex: bar.stepIndex,
        x: bar.stepOrder,
        y,
        hasError: bar.hasError,
        color: bar.hasError ? 'var(--color-error)' : bar.groupColor,
      })
    }
  }
  return points
}

type PendingClusterMember = {
  readonly origIndex: number
  readonly pxY: number
  readonly groupIndex: number
}

/** Displace dots colliding within < 2px vertically at the same stepOrder symmetrically in X pixels. */
export function positionStepScatterPoints(
  points: readonly EvalStepScatterPoint[],
  yScale: (value: number) => number,
  stepWidthPx: number
): EvalStepScatterPositionedPoint[] {
  if (points.length === 0) return []
  const offsets: number[] = points.map(() => 0)
  const byStep = new Map<number, PendingClusterMember[]>()

  for (let i = 0; i < points.length; i++) {
    const pt = points[i]!
    const pxY = Number(yScale(pt.y))
    if (!Number.isFinite(pxY)) continue
    let bucket = byStep.get(pt.stepOrder)
    if (!bucket) {
      bucket = []
      byStep.set(pt.stepOrder, bucket)
    }
    bucket.push({
      origIndex: i,
      pxY,
      groupIndex: pt.bar.groupIndex,
    })
  }

  const maxHalfSpan = Math.min(
    5,
    Math.max(2.5, Number.isFinite(stepWidthPx) ? stepWidthPx * 0.38 : 5)
  )

  for (const bucket of byStep.values()) {
    if (bucket.length < 2) continue
    const sorted = [...bucket].sort(
      (a, b) => a.pxY - b.pxY || a.groupIndex - b.groupIndex
    )
    let cluster: PendingClusterMember[] = [sorted[0]!]

    const flushCluster = (items: readonly PendingClusterMember[]) => {
      if (items.length < 2) return
      const ordered = [...items].sort((a, b) => a.origIndex - b.origIndex)
      const stepPx =
        ordered.length === 2
          ? Math.min(4, maxHalfSpan * 2)
          : Math.min(2.5, (maxHalfSpan * 2) / (ordered.length - 1))
      const center = (ordered.length - 1) / 2
      for (let i = 0; i < ordered.length; i++) {
        offsets[ordered[i]!.origIndex] = (i - center) * stepPx
      }
    }

    for (let i = 1; i < sorted.length; i++) {
      const candidate = sorted[i]!
      const prev = cluster[cluster.length - 1]!
      if (Math.abs(candidate.pxY - prev.pxY) < 2) {
        cluster.push(candidate)
      } else {
        flushCluster(cluster)
        cluster = [candidate]
      }
    }
    flushCluster(cluster)
  }

  return points.map((pt, index) => ({
    ...pt,
    pxOffsetX: offsets[index] ?? 0,
  }))
}

/** Pick the group to focus when clicking or activating a step column by step order. */
export function resolvePreferredGroupKeyForStep(
  groups: readonly EvalStepChartGroupInput[],
  slot: EvalStepChartSlot | undefined,
  activeGroupKey: string | null
): string | null {
  if (slot && slot.bars.length > 0) {
    if (activeGroupKey) {
      const activeMatch = slot.bars.find(bar => bar.groupKey === activeGroupKey)
      if (activeMatch) return activeMatch.groupKey
    }
    const failedMatch = slot.bars.find(bar => bar.hasError)
    if (failedMatch) return failedMatch.groupKey
    return slot.bars[0]!.groupKey
  }
  return activeGroupKey ?? groups[0]?.groupKey ?? null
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
      const formattedDuration =
        step.duration !== null && step.duration !== undefined
          ? formatDuration(step.duration)
          : ''

      const formattedValue =
        effectiveMetric === 'cost' ? formattedCost : formattedTotalTokens

      bars.push({
        groupKey: group.groupKey,
        groupIndex: gIdx,
        runID: group.runID,
        caseID: group.caseID,
        resultID: group.resultID ?? null,
        trialLabel: group.trialLabel?.trim() || null,
        seriesLabel: formatSeriesLabel(group),
        rawName: group.name,
        modelLabel: group.modelLabel?.trim() || null,
        model:
          group.model?.trim() ||
          group.runModel?.trim() ||
          group.modelLabel?.trim() ||
          null,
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
        duration: step.duration ?? null,
        formattedValue,
        formattedInputTokens,
        formattedOutputTokens,
        formattedTotalTokens,
        formattedCost,
        formattedDuration,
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
    hasChartContent: maxStepCount > 0,
    maxStepCount,
    yAxisLabel,
    currencyMode,
    slots,
    slotByKey,
  }
}
