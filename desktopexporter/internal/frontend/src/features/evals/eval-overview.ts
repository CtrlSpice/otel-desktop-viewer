import { scaleLinear, scaleSymlog } from 'd3-scale'
import type { AttributeValue } from '@/types/api-types'
import type {
  EvalOverviewCase,
  EvalOverviewSummary,
  EvalRunSummary,
} from '@/types/eval-types'
import {
  EVAL_METRIC_HELP,
  evalRunDisplayNames,
  evalRunModelQualifier,
  formatEvalCompactDuration,
  formatEvalCompactTokens,
  formatEvalCost,
  formatEvalPercent,
  type EvalCurrencyMode,
  type EvalMetricKey,
  type EvalSemanticDot,
  type EvalSortDirection,
} from './eval-format'
import {
  defaultEvalRunColor,
  evalFamilyColor,
  evalFamilyColorIdentity,
  resolveEvalModelFamily,
} from './eval-compare'

export type EvalOverviewYMetric = EvalMetricKey
export type EvalOverviewXMetric = 'cost' | 'tokens' | 'duration'

export type EvalHardestCaseFilter = 'all' | 'lowPass' | 'hasErrors'
export type EvalHardestCaseSortField =
  'caseName' | 'passPowK' | 'passAt1' | 'meanCost' | 'meanDuration'

export type EvalHardestCaseSort = {
  readonly field: EvalHardestCaseSortField
  readonly direction: EvalSortDirection
}

export type EvalOverviewMetricOption = {
  readonly id: EvalOverviewYMetric
  readonly label: string
  readonly axisLabel: string
  readonly hint: string
  readonly helpText: string
}

export const EVAL_OVERVIEW_METRIC_HELP = EVAL_METRIC_HELP

export const EVAL_OVERVIEW_Y_OPTIONS: readonly EvalOverviewMetricOption[] = [
  {
    id: 'passPowK',
    label: 'Pass^k',
    axisLabel: 'Pass^k (%)',
    hint: 'All repeats pass',
    helpText: EVAL_OVERVIEW_METRIC_HELP.passPowK,
  },
  {
    id: 'passAt1',
    label: 'Pass@1',
    axisLabel: 'Pass@1 (%)',
    hint: 'Single-attempt pass rate',
    helpText: EVAL_OVERVIEW_METRIC_HELP.passAt1,
  },
  {
    id: 'passAtK',
    label: 'Pass@k',
    axisLabel: 'Pass@k (%)',
    hint: 'At least one repeat passes',
    helpText: EVAL_OVERVIEW_METRIC_HELP.passAtK,
  },
]

export type EvalOverviewDatasetScope = {
  readonly activeDatasets: readonly string[]
  readonly availableSwitchDatasets: readonly string[]
  readonly title: string
}

export function resolveOverviewDatasetScope(
  runs: readonly EvalRunSummary[],
  selectedDatasets: readonly string[],
  overrideDataset: string | null
): EvalOverviewDatasetScope {
  const seen = new Set<string>()
  const distinctDatasets: string[] = []
  for (const run of runs) {
    const trimmed = run.dataset.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    distinctDatasets.push(trimmed)
  }

  if (selectedDatasets.length > 0) {
    const cleanSelected: string[] = []
    for (const item of selectedDatasets) {
      const trimmed = item.trim()
      if (trimmed && !cleanSelected.includes(trimmed)) {
        cleanSelected.push(trimmed)
      }
    }
    return {
      activeDatasets: cleanSelected,
      availableSwitchDatasets: [],
      title:
        cleanSelected.length === 1
          ? cleanSelected[0]!
          : cleanSelected.join(', '),
    }
  }

  if (distinctDatasets.length === 0) {
    return {
      activeDatasets: [],
      availableSwitchDatasets: [],
      title: 'Evals',
    }
  }

  if (distinctDatasets.length === 1) {
    return {
      activeDatasets: [distinctDatasets[0]!],
      availableSwitchDatasets: [],
      title: distinctDatasets[0]!,
    }
  }

  const chosen =
    overrideDataset && distinctDatasets.includes(overrideDataset)
      ? overrideDataset
      : distinctDatasets[0]!

  return {
    activeDatasets: [chosen],
    availableSwitchDatasets: distinctDatasets,
    title: chosen,
  }
}

export function resolveOverviewCurrencyMode(
  runs: readonly EvalRunSummary[],
  summaryCostCurrency?: string | null
): EvalCurrencyMode {
  const seen = new Set<string>()
  for (const run of runs) {
    if (run.cost === null || !Number.isFinite(run.cost)) continue
    const trimmed = run.costCurrency?.trim()
    if (trimmed) seen.add(trimmed)
  }
  if (seen.size === 0 && summaryCostCurrency) {
    const trimmed = summaryCostCurrency.trim()
    if (trimmed) seen.add(trimmed)
  }
  if (seen.size === 0) return { kind: 'none' }
  if (seen.size === 1) {
    const [currency] = seen
    return { kind: 'single', currency: currency! }
  }
  return { kind: 'mixed' }
}

export function formatOverviewCostAxisLabel(mode: EvalCurrencyMode): string {
  if (mode.kind === 'single') return `Cost (${mode.currency})`
  return 'Cost'
}

export type DurationAxisUnit = {
  readonly suffix: 'ms' | 's' | 'm' | 'h'
  readonly divisorNs: number
  readonly axisLabel: string
}

export function resolveDurationAxisUnit(
  durationsNs: readonly bigint[]
): DurationAxisUnit {
  let maxAbs = 0n
  for (const value of durationsNs) {
    const abs = value < 0n ? -value : value
    if (abs > maxAbs) maxAbs = abs
  }
  if (maxAbs >= 3_600_000_000_000n) {
    return {
      suffix: 'h',
      divisorNs: 3_600_000_000_000,
      axisLabel: 'Duration (h)',
    }
  }
  if (maxAbs >= 60_000_000_000n) {
    return { suffix: 'm', divisorNs: 60_000_000_000, axisLabel: 'Duration (m)' }
  }
  if (maxAbs >= 1_000_000_000n) {
    return { suffix: 's', divisorNs: 1_000_000_000, axisLabel: 'Duration (s)' }
  }
  return { suffix: 'ms', divisorNs: 1_000_000, axisLabel: 'Duration (ms)' }
}

export function formatOverviewAxisTick(
  value: number,
  xMetric: EvalOverviewXMetric,
  currencyMode: EvalCurrencyMode,
  durationUnit: DurationAxisUnit
): string {
  if (!Number.isFinite(value)) return ''
  if (xMetric === 'tokens') {
    return formatEvalCompactTokens(value)
  }
  if (xMetric === 'duration') {
    if (value === 0) return `0${durationUnit.suffix}`
    const abs = Math.abs(value)
    if (abs < 0.1) {
      return `${Number(value.toPrecision(2))}${durationUnit.suffix}`
    }
    const rounded = abs >= 10 ? value.toFixed(0) : value.toFixed(1)
    return `${rounded}${durationUnit.suffix}`
  }
  const abs = Math.abs(value)
  if (
    currencyMode.kind === 'single' &&
    currencyMode.currency.toUpperCase() === 'USD'
  ) {
    if (value === 0) return '$0'
    if (abs >= 10 || Math.abs(abs - Math.round(abs)) < 1e-6) {
      return `$${value.toFixed(0)}`
    }
    if (abs < 0.01) return `$${value.toFixed(3)}`
    if (Math.abs(abs * 100 - Math.round(abs * 100)) < 1e-6 || abs >= 0.1) {
      return `$${value.toFixed(2)}`
    }
    return `$${value.toFixed(3)}`
  }
  if (value === 0) return '0'
  if (abs >= 10 || Math.abs(abs - Math.round(abs)) < 1e-6) {
    return value.toFixed(0)
  }
  return abs < 0.01 ? value.toFixed(3) : value.toFixed(2)
}

export function runYMetricValue(
  run: EvalRunSummary,
  metric: EvalOverviewYMetric
): number | null {
  let raw: number | null | undefined
  if (metric === 'passPowK') {
    raw = run.passPowK !== undefined ? run.passPowK : run.passRate
  } else if (metric === 'passAt1') {
    raw = run.passAt1 !== undefined ? run.passAt1 : run.passRate
  } else {
    raw = run.passAtK !== undefined ? run.passAtK : run.passRate
  }
  if (raw === null || raw === undefined || !Number.isFinite(raw)) return null
  return raw
}

export function formatRunRepeatBadge(run: EvalRunSummary): string {
  const minR = run.minRepeats ?? run.repeatCount
  const maxR = run.maxRepeats ?? run.repeatCount
  if (run.repeatScope === 'partial') {
    if (minR !== null && maxR !== null && minR !== maxR) {
      return `k=${minR}..${maxR} partial`
    }
    if (maxR !== null && maxR > 1) {
      return `k=${maxR} partial`
    }
    return 'partial'
  }
  if (run.repeatScope === 'summary') {
    return 'summary'
  }
  if (maxR !== null && maxR >= 1) {
    return `k=${maxR}`
  }
  return ''
}

export type ParetoPoint = {
  readonly runID: string
  readonly run: EvalRunSummary
  readonly label: string
  readonly modelLabel: string | null
  readonly color: string
  readonly x: number
  readonly y: number
  readonly yRatio: number
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly totalTokens: bigint | null
  readonly duration: bigint | null
  readonly passPowK: number | null
  readonly passAt1: number | null
  readonly passAtK: number | null
  readonly repeatBadge: string
  readonly reasoningEffort: string | null
  readonly isFrontier: boolean
}

export type ParetoScatterModel = {
  readonly points: readonly ParetoPoint[]
  readonly frontier: readonly ParetoPoint[]
  readonly frontierLine: readonly ParetoPoint[]
  readonly omittedCount: number
  readonly ungradedCount: number
  readonly missingXCount: number
  readonly mixedCurrencyCount: number
  readonly durationUnit: DurationAxisUnit
  readonly currencyMode: EvalCurrencyMode
  readonly yAxisLabel: string
  readonly xAxisLabel: string
  readonly hasMixedCurrencies: boolean
  readonly hasRepeats: boolean
}

type ParetoCandidate = Omit<ParetoPoint, 'isFrontier'>

export type ParetoFrontierResult<T> = {
  readonly frontier: T[]
  readonly line: T[]
}

/** Computes Pareto-optimal non-dominated runs maximizing `y` and minimizing `x`. */
export function computeParetoFrontier<
  T extends { readonly x: number; readonly y: number },
>(candidates: readonly T[]): ParetoFrontierResult<T> {
  if (candidates.length === 0) return { frontier: [], line: [] }
  const sorted = [...candidates].sort((a, b) => {
    if (a.x !== b.x) return a.x - b.x
    return b.y - a.y
  })

  const frontier: T[] = []
  const line: T[] = []
  let bestY = -Infinity
  let prevX = -Infinity

  for (const point of sorted) {
    if (point.y > bestY) {
      frontier.push(point)
      line.push(point)
      bestY = point.y
      prevX = point.x
      continue
    }
    if (point.y === bestY && point.x === prevX) {
      frontier.push(point)
    }
  }

  return { frontier, line }
}

export function buildParetoScatterData(options: {
  readonly runs: readonly EvalRunSummary[]
  readonly yMetric: EvalOverviewYMetric
  readonly xMetric: EvalOverviewXMetric
  readonly colorMap?: ReadonlyMap<string, string>
  readonly theme?: string
  readonly summaryCostCurrency?: string | null
}): ParetoScatterModel {
  const { runs, yMetric, xMetric, colorMap, theme = '' } = options
  const currencyMode = resolveOverviewCurrencyMode(
    runs,
    options.summaryCostCurrency
  )
  const hasMixedCurrencies = currencyMode.kind === 'mixed'

  const durations: bigint[] = []
  for (const run of runs) {
    if (run.duration !== null) durations.push(run.duration)
  }
  const durationUnit = resolveDurationAxisUnit(durations)
  const displayNames = evalRunDisplayNames(runs)

  const candidates: ParetoCandidate[] = []
  let ungradedCount = 0
  let missingXCount = 0
  let mixedCurrencyCount = 0

  for (const run of runs) {
    const yRatio = runYMetricValue(run, yMetric)
    if (!run.hasPassRule || yRatio === null) {
      ungradedCount++
      continue
    }

    let xValue: number | null = null
    if (xMetric === 'cost') {
      if (hasMixedCurrencies) {
        mixedCurrencyCount++
        continue
      }
      if (run.cost !== null && Number.isFinite(run.cost) && run.cost >= 0) {
        xValue = run.cost
      } else {
        missingXCount++
        continue
      }
    } else if (xMetric === 'tokens') {
      if (run.totalTokens !== null && run.totalTokens >= 0n) {
        const numericTokens = Number(run.totalTokens)
        if (Number.isFinite(numericTokens)) {
          xValue = numericTokens
        } else {
          missingXCount++
          continue
        }
      } else {
        missingXCount++
        continue
      }
    } else {
      if (run.duration !== null && run.duration >= 0n) {
        xValue = Number(run.duration) / durationUnit.divisorNs
      } else {
        missingXCount++
        continue
      }
    }

    const label = displayNames.get(run.id) ?? run.name
    candidates.push({
      runID: run.id,
      run,
      label,
      modelLabel: evalRunModelQualifier(run),
      color:
        colorMap?.get(run.id) ?? defaultEvalRunColor(run.id, theme, run.model),
      x: xValue,
      y: yRatio * 100,
      yRatio,
      cost: run.cost,
      costCurrency: run.costCurrency,
      totalTokens: run.totalTokens,
      duration: run.duration,
      passPowK: runYMetricValue(run, 'passPowK'),
      passAt1: runYMetricValue(run, 'passAt1'),
      passAtK: runYMetricValue(run, 'passAtK'),
      repeatBadge: formatRunRepeatBadge(run),
      reasoningEffort: extractEvalRunReasoningEffort(run),
    })
  }

  const { frontier, line } = computeParetoFrontier(candidates)
  const frontierSet = new Set(frontier)
  const points: ParetoPoint[] = []
  for (const item of candidates) {
    points.push({
      ...item,
      isFrontier: frontierSet.has(item),
    })
  }

  const frontierPoints: ParetoPoint[] = []
  for (const item of points) {
    if (item.isFrontier) frontierPoints.push(item)
  }
  frontierPoints.sort((a, b) => a.x - b.x || b.y - a.y)

  const frontierLinePoints: ParetoPoint[] = []
  const lineRunIDs = new Set<string>()
  for (const item of line) {
    lineRunIDs.add(item.runID)
  }
  for (const item of frontierPoints) {
    if (lineRunIDs.has(item.runID)) {
      frontierLinePoints.push(item)
    }
  }

  const hasRepeats = hasOverviewRepeats(runs)
  let yAxisLabel = hasRepeats ? 'Pass^k (%)' : 'Pass rate (%)'
  if (hasRepeats) {
    for (const opt of EVAL_OVERVIEW_Y_OPTIONS) {
      if (opt.id === yMetric) {
        yAxisLabel = opt.axisLabel
        break
      }
    }
  }

  const xAxisLabel =
    xMetric === 'cost'
      ? formatOverviewCostAxisLabel(currencyMode)
      : xMetric === 'tokens'
        ? 'Tokens'
        : durationUnit.axisLabel

  return {
    points,
    frontier: frontierPoints,
    frontierLine: frontierLinePoints,
    omittedCount: ungradedCount + missingXCount + mixedCurrencyCount,
    ungradedCount,
    missingXCount,
    mixedCurrencyCount,
    durationUnit,
    currencyMode,
    yAxisLabel,
    xAxisLabel,
    hasMixedCurrencies,
    hasRepeats,
  }
}

export type ParetoLabelPlacement = {
  readonly runID: string
  readonly label: string
  readonly x: number
  readonly y: number
  readonly textAnchor: 'start' | 'end' | 'middle'
}

type PixelBox = {
  readonly left: number
  readonly right: number
  readonly top: number
  readonly bottom: number
}

const MAX_PARETO_LABELS = 8

/** Picks collision-free direct SVG coordinates for Pareto frontier run labels. */
export function computeParetoLabelLayout(options: {
  readonly points: readonly {
    readonly runID: string
    readonly label: string
    readonly isFrontier: boolean
    readonly xPx: number
    readonly yPx: number
  }[]
  readonly width: number
  readonly height: number
}): ParetoLabelPlacement[] {
  const { points, width, height } = options
  if (width <= 0 || height <= 0 || points.length === 0) return []

  const candidates: (typeof points)[number][] = []
  for (const pt of points) {
    if (pt.isFrontier) candidates.push(pt)
  }
  if (candidates.length === 0) return []

  const selectedFrontier =
    candidates.length <= MAX_PARETO_LABELS
      ? candidates
      : selectSpreadFrontierSubset(candidates, MAX_PARETO_LABELS)

  const placedBoxes: PixelBox[] = []
  const placements: ParetoLabelPlacement[] = []

  const offsets: readonly {
    readonly dx: number
    readonly dy: number
    readonly anchor: 'start' | 'end' | 'middle'
  }[] = [
    { dx: 8, dy: -8, anchor: 'start' },
    { dx: 8, dy: 15, anchor: 'start' },
    { dx: -8, dy: -8, anchor: 'end' },
    { dx: -8, dy: 15, anchor: 'end' },
    { dx: 0, dy: -11, anchor: 'middle' },
    { dx: 0, dy: 18, anchor: 'middle' },
  ]

  for (const pt of selectedFrontier) {
    const estWidth = Math.max(36, pt.label.length * 6.4 + 8)
    const estHeight = 14
    let bestPlacement: ParetoLabelPlacement | null = null
    let bestBox: PixelBox | null = null
    let bestScore = Infinity

    for (const offset of offsets) {
      const x = pt.xPx + offset.dx
      const y = pt.yPx + offset.dy
      let left = x
      if (offset.anchor === 'end') left = x - estWidth
      else if (offset.anchor === 'middle') left = x - estWidth / 2
      const box: PixelBox = {
        left,
        right: left + estWidth,
        top: y - estHeight,
        bottom: y + 2,
      }

      let penalty = 0
      if (box.left < 2) penalty += (2 - box.left) * 10
      if (box.right > width - 2) penalty += (box.right - (width - 2)) * 10
      if (box.top < 2) penalty += (2 - box.top) * 10
      if (box.bottom > height - 2) penalty += (box.bottom - (height - 2)) * 10

      for (const existing of placedBoxes) {
        if (boxesOverlap(box, existing)) {
          penalty += 1000
        }
      }

      for (const dot of points) {
        if (dot.runID === pt.runID) continue
        if (
          dot.xPx >= box.left - 6 &&
          dot.xPx <= box.right + 6 &&
          dot.yPx >= box.top - 6 &&
          dot.yPx <= box.bottom + 6
        ) {
          penalty += 150
        }
      }

      if (penalty < bestScore) {
        bestScore = penalty
        bestBox = box
        bestPlacement = {
          runID: pt.runID,
          label: pt.label,
          x,
          y,
          textAnchor: offset.anchor,
        }
      }
    }

    if (bestPlacement && bestBox && bestScore < 900) {
      placedBoxes.push(bestBox)
      placements.push(bestPlacement)
    }
  }

  return placements
}

function selectSpreadFrontierSubset<T extends { readonly xPx: number }>(
  items: readonly T[],
  limit: number
): T[] {
  const sorted = [...items].sort((a, b) => a.xPx - b.xPx)
  const picked: T[] = [sorted[0]!]
  const lastIdx = sorted.length - 1
  const step = lastIdx / (limit - 1)
  for (let i = 1; i < limit - 1; i++) {
    const idx = Math.round(i * step)
    const item = sorted[idx]
    if (item && !picked.includes(item)) picked.push(item)
  }
  const last = sorted[lastIdx]
  if (last && !picked.includes(last)) picked.push(last)
  return picked
}

function boxesOverlap(a: PixelBox, b: PixelBox): boolean {
  return !(
    a.right < b.left - 4 ||
    a.left > b.right + 4 ||
    a.bottom < b.top - 2 ||
    a.top > b.bottom + 2
  )
}

export type CompareLaunchValidation =
  | {
      readonly ok: true
      readonly baseRunID: string
      readonly targetRunIDs: readonly string[]
    }
  | {
      readonly ok: false
      readonly message: string
    }

export function validateCompareLaunchFromOverview(
  stagedRunIDs: readonly string[],
  runs: readonly EvalRunSummary[]
): CompareLaunchValidation {
  const byID = new Map<string, EvalRunSummary>()
  for (const run of runs) {
    byID.set(run.id, run)
  }

  const resolved: EvalRunSummary[] = []
  const seen = new Set<string>()
  for (const id of stagedRunIDs) {
    if (seen.has(id)) continue
    const found = byID.get(id)
    if (!found) continue
    seen.add(id)
    resolved.push(found)
  }

  if (resolved.length < 2) {
    return {
      ok: false,
      message: 'Select at least 2 visible runs in the scatter plot to compare.',
    }
  }

  const firstDataset = resolved[0]!.dataset.trim()
  for (const run of resolved) {
    if (run.dataset.trim() !== firstDataset) {
      return {
        ok: false,
        message: 'Only runs from the same dataset can be compared together.',
      }
    }
  }

  return {
    ok: true,
    baseRunID: resolved[0]!.id,
    targetRunIDs: resolved.slice(1).map(r => r.id),
  }
}

export function filterHardestCases(
  cases: readonly EvalOverviewCase[],
  filter: EvalHardestCaseFilter
): EvalOverviewCase[] {
  if (filter === 'all') return [...cases]
  const out: EvalOverviewCase[] = []
  for (const item of cases) {
    if (filter === 'lowPass') {
      const rate = item.passPowK !== null ? item.passPowK : item.passAt1
      if (rate !== null && rate < 0.25) out.push(item)
      continue
    }
    if (item.errorRuns > 0 || item.errorTrials > 0) {
      out.push(item)
    }
  }
  return out
}

export function sortHardestCases(
  cases: readonly EvalOverviewCase[],
  sort: EvalHardestCaseSort
): EvalOverviewCase[] {
  const mult = sort.direction === 'asc' ? 1 : -1
  return [...cases].sort((left, right) => {
    let cmp = 0
    if (sort.field === 'caseName') {
      cmp =
        overviewCaseDisplayTitle(left).localeCompare(
          overviewCaseDisplayTitle(right)
        ) * mult
    } else if (sort.field === 'passPowK') {
      cmp = compareNullableNumbers(left.passPowK, right.passPowK, mult)
    } else if (sort.field === 'passAt1') {
      cmp = compareNullableNumbers(left.passAt1, right.passAt1, mult)
    } else if (sort.field === 'meanCost') {
      cmp = compareNullableNumbers(left.meanCost, right.meanCost, mult)
    } else {
      cmp = compareNullableBigInts(left.meanDuration, right.meanDuration, mult)
    }
    if (cmp !== 0) return cmp
    const powTie = compareNullableNumbers(left.passPowK, right.passPowK, 1)
    if (powTie !== 0) return powTie
    const at1Tie = compareNullableNumbers(left.passAt1, right.passAt1, 1)
    if (at1Tie !== 0) return at1Tie
    if (left.errorRuns !== right.errorRuns) {
      return right.errorRuns - left.errorRuns
    }
    const ordTie = compareNullableNumbers(left.minOrdinal, right.minOrdinal, 1)
    if (ordTie !== 0) return ordTie
    return left.canonicalCaseKey.localeCompare(right.canonicalCaseKey)
  })
}

function compareNullableNumbers(
  a: number | null,
  b: number | null,
  mult: number
): number {
  const aValid = a !== null && Number.isFinite(a)
  const bValid = b !== null && Number.isFinite(b)
  if (!aValid && !bValid) return 0
  if (!aValid) return 1
  if (!bValid) return -1
  if (a === b) return 0
  return a < b ? -1 * mult : 1 * mult
}

function compareNullableBigInts(
  a: bigint | null,
  b: bigint | null,
  mult: number
): number {
  if (a === null && b === null) return 0
  if (a === null) return 1
  if (b === null) return -1
  if (a === b) return 0
  return a < b ? -1 * mult : 1 * mult
}

export function overviewCaseDot(item: EvalOverviewCase): EvalSemanticDot {
  if (item.errorRuns > 0) return 'fail'
  if (item.passPowK !== null) {
    if (item.passPowK >= 1) return 'pass'
    if (item.passPowK < 0.25) return 'fail'
    return 'warn'
  }
  if (item.passAt1 !== null) {
    if (item.passAt1 >= 1) return 'pass'
    if (item.passAt1 < 0.25) return 'fail'
    return 'warn'
  }
  return 'none'
}

export function overviewCaseDisplayTitle(item: {
  readonly caseName: string | null
  readonly sourceCaseID: string | null
  readonly canonicalCaseKey: string
}): string {
  return (
    item.caseName?.trim() || item.sourceCaseID?.trim() || item.canonicalCaseKey
  )
}

export function formatOverviewPercent(ratio: number | null): string {
  return formatEvalPercent(ratio)
}

export function formatOverviewCost(
  cost: number | null,
  currency: string | null,
  mode: EvalCurrencyMode
): string {
  return formatEvalCost(cost, currency, mode)
}

export function formatOverviewDuration(ns: bigint | null): string {
  if (ns === null) return ''
  return formatEvalCompactDuration(ns)
}

/** Returns true when any run records multiple repeat trials (`k > 1`). */
export function hasOverviewRepeats(runs: readonly EvalRunSummary[]): boolean {
  return runs.some(run => (run.maxRepeats ?? run.repeatCount ?? 0) > 1)
}

export type EvalOverviewSummaryRow = {
  readonly key: string
  readonly label: string
  readonly value: string
  readonly helpText?: string
}

export function formatOverviewSummaryCost(
  cost: number | null,
  rowCurrency: string | null,
  currencyMode: EvalCurrencyMode
): string {
  if (cost === null || !Number.isFinite(cost)) return ''
  if (Math.abs(cost) < 1) {
    return formatOverviewCost(cost, rowCurrency, currencyMode)
  }
  const rounded = cost.toFixed(2)
  if (currencyMode.kind === 'single') {
    return currencyMode.currency.toUpperCase() === 'USD'
      ? `$${rounded}`
      : rounded
  }
  if (currencyMode.kind === 'mixed') {
    const curr = rowCurrency?.trim()
    return curr ? `${rounded} ${curr}` : rounded
  }
  return rounded
}

/** Computes overview summary totals directly from client-filtered run summaries. */
export function summarizeFilteredOverviewRuns(
  runs: readonly EvalRunSummary[]
): EvalOverviewSummary {
  let runCount = 0
  const models = new Set<string>()
  let distinctCaseCount = 0
  let totalResultCount = 0
  let partialRepeatRunCount = 0
  let ungradedResultCount = 0
  let errorResultCount = 0
  let storedCostRunCount = 0
  let computedCostRunCount = 0
  let storedDurationRunCount = 0
  let computedDurationRunCount = 0
  let passAt1Sum = 0
  let passAt1Count = 0
  let passPowKSum = 0
  let passPowKCount = 0
  let passAtKSum = 0
  let passAtKCount = 0
  const costs: number[] = []
  const costCurrencies = new Set<string>()
  const durations: bigint[] = []

  for (const run of runs) {
    runCount += 1
    const trimmedModel = run.model?.trim()
    if (trimmedModel) models.add(trimmedModel)
    if (run.caseCount > distinctCaseCount) distinctCaseCount = run.caseCount
    totalResultCount += run.resultCount
    if (run.repeatScope === 'partial') partialRepeatRunCount += 1
    ungradedResultCount += run.ungradedResultCount ?? 0
    errorResultCount += run.errorResultCount ?? 0
    if (run.costSource === 'stored') storedCostRunCount += 1
    else if (run.costSource === 'computed') computedCostRunCount += 1
    if (run.durationSource === 'stored') storedDurationRunCount += 1
    else if (run.durationSource === 'computed') computedDurationRunCount += 1

    if (run.hasPassRule) {
      const passAt1 = runYMetricValue(run, 'passAt1')
      if (passAt1 !== null) {
        passAt1Sum += passAt1
        passAt1Count += 1
      }
      const passPowK = runYMetricValue(run, 'passPowK')
      if (passPowK !== null) {
        passPowKSum += passPowK
        passPowKCount += 1
      }
      const passAtK = runYMetricValue(run, 'passAtK')
      if (passAtK !== null) {
        passAtKSum += passAtK
        passAtKCount += 1
      }
    }

    if (run.cost !== null && Number.isFinite(run.cost)) {
      costs.push(run.cost)
      const trimmedCurrency = run.costCurrency?.trim()
      if (trimmedCurrency) costCurrencies.add(trimmedCurrency)
    }
    if (run.duration !== null) {
      durations.push(run.duration)
    }
  }

  let medianRunCost: number | null = null
  let costCurrency: string | null = null
  if (costs.length > 0 && costCurrencies.size <= 1) {
    costs.sort((a, b) => a - b)
    const mid = Math.floor(costs.length / 2)
    medianRunCost =
      costs.length % 2 === 1 ? costs[mid]! : (costs[mid - 1]! + costs[mid]!) / 2
    if (costCurrencies.size === 1) {
      const [onlyCurrency] = costCurrencies
      costCurrency = onlyCurrency ?? null
    }
  }

  let medianRunDuration: bigint | null = null
  if (durations.length > 0) {
    durations.sort((a, b) => (a < b ? -1 : a > b ? 1 : 0))
    const mid = Math.floor(durations.length / 2)
    if (durations.length % 2 === 1) {
      medianRunDuration = durations[mid]!
    } else {
      const sum = durations[mid - 1]! + durations[mid]!
      medianRunDuration =
        sum % 2n === 0n ? sum / 2n : (sum + (sum >= 0n ? 1n : -1n)) / 2n
    }
  }

  return {
    runCount,
    modelCount: models.size,
    distinctCaseCount,
    totalResultCount,
    partialRepeatRunCount,
    ungradedResultCount,
    errorResultCount,
    storedCostRunCount,
    computedCostRunCount,
    storedDurationRunCount,
    computedDurationRunCount,
    meanPassAt1: passAt1Count > 0 ? passAt1Sum / passAt1Count : null,
    meanPassPowK: passPowKCount > 0 ? passPowKSum / passPowKCount : null,
    meanPassAtK: passAtKCount > 0 ? passAtKSum / passAtKCount : null,
    medianRunCost,
    costCurrency,
    medianRunDuration,
  }
}

/** Formats compact hero-first summary stat tiles strictly from stored overview totals. */
export function buildEvalOverviewSummaryRows(
  summary: EvalOverviewSummary,
  currencyMode: EvalCurrencyMode,
  hasRepeats = true
): readonly EvalOverviewSummaryRow[] {
  const rows: EvalOverviewSummaryRow[] = []

  const pushCostOrDuration = () => {
    if (
      summary.medianRunCost !== null &&
      Number.isFinite(summary.medianRunCost)
    ) {
      const costText = formatOverviewSummaryCost(
        summary.medianRunCost,
        summary.costCurrency,
        currencyMode
      )
      if (costText) {
        rows.push({
          key: 'medianCost',
          label: 'Median run cost',
          value: costText,
        })
        return
      }
    }
    if (summary.medianRunDuration !== null) {
      const durationText = formatOverviewDuration(summary.medianRunDuration)
      if (durationText) {
        rows.push({
          key: 'medianDuration',
          label: 'Median run time',
          value: durationText,
        })
      }
    }
  }

  if (hasRepeats) {
    if (
      summary.meanPassPowK !== null &&
      Number.isFinite(summary.meanPassPowK)
    ) {
      rows.push({
        key: 'passPowK',
        label: 'Average Pass^k',
        value: formatOverviewPercent(summary.meanPassPowK),
        helpText: EVAL_OVERVIEW_METRIC_HELP.passPowK,
      })
    }
    if (summary.meanPassAt1 !== null && Number.isFinite(summary.meanPassAt1)) {
      rows.push({
        key: 'passAt1',
        label: 'Average Pass@1',
        value: formatOverviewPercent(summary.meanPassAt1),
        helpText: EVAL_OVERVIEW_METRIC_HELP.passAt1,
      })
    }
    pushCostOrDuration()
    rows.push({
      key: 'runs',
      label:
        summary.distinctCaseCount > 0
          ? `Runs · ${summary.distinctCaseCount.toLocaleString('en-US')} cases`
          : 'Runs',
      value: summary.runCount.toLocaleString('en-US'),
    })
    return rows
  }

  const passRate =
    summary.meanPassAt1 !== null && Number.isFinite(summary.meanPassAt1)
      ? summary.meanPassAt1
      : summary.meanPassPowK !== null && Number.isFinite(summary.meanPassPowK)
        ? summary.meanPassPowK
        : null
  if (passRate !== null) {
    rows.push({
      key: 'passRate',
      label: 'Average pass rate',
      value: formatOverviewPercent(passRate),
    })
  }
  pushCostOrDuration()
  rows.push({
    key: 'runs',
    label: 'Runs',
    value: summary.runCount.toLocaleString('en-US'),
  })
  rows.push({
    key: 'cases',
    label: 'Test cases',
    value: summary.distinctCaseCount.toLocaleString('en-US'),
  })
  return rows
}

export type EvalOutcomeVerdict = {
  readonly dot: EvalSemanticDot
  readonly text: string
}

export function formatOutcomeVerdict(outcome: {
  readonly trialCount: number
  readonly passedTrials: number
  readonly errorTrials: number
  readonly ungradedTrials: number
  readonly passedAll: boolean
  readonly passedAny: boolean
}): EvalOutcomeVerdict {
  if (outcome.errorTrials > 0) {
    return {
      dot: 'fail',
      text: `${outcome.errorTrials}/${outcome.trialCount} err`,
    }
  }
  if (outcome.trialCount > 0 && outcome.ungradedTrials === outcome.trialCount) {
    return {
      dot: 'none',
      text: `${outcome.trialCount} ungraded`,
    }
  }
  if (outcome.passedAll) {
    return {
      dot: 'pass',
      text: `${outcome.passedTrials}/${outcome.trialCount} pass`,
    }
  }
  if (outcome.passedAny) {
    return {
      dot: 'warn',
      text: `${outcome.passedTrials}/${outcome.trialCount} pass`,
    }
  }
  return {
    dot: 'fail',
    text: `${outcome.passedTrials}/${outcome.trialCount} pass`,
  }
}

export type EvalOverviewXScaleMode = 'linear' | 'log'

const PARETO_LOG_SPREAD_THRESHOLD = 5
/** Maximum compared runs, matching MAX_VISIBLE_TIMESERIES. */
export const MAX_COMPARE_RUNS = 22

export function computePositiveMedian(
  values: readonly number[]
): number | null {
  const positives: number[] = []
  for (const value of values) {
    if (Number.isFinite(value) && value > 0) {
      positives.push(value)
    }
  }
  if (positives.length === 0) return null
  positives.sort((a, b) => a - b)
  const mid = Math.floor(positives.length / 2)
  if (positives.length % 2 === 1) return positives[mid]
  return (positives[mid - 1] + positives[mid]) / 2
}

export function defaultParetoXMetric(
  runs: readonly EvalRunSummary[]
): EvalOverviewXMetric {
  let hasTokens = false
  for (const run of runs) {
    if (run.cost !== null && Number.isFinite(run.cost) && run.cost >= 0) {
      return 'cost'
    }
    if (run.totalTokens !== null && run.totalTokens >= 0n) {
      hasTokens = true
    }
  }
  return hasTokens ? 'tokens' : 'duration'
}

export function defaultParetoXScaleMode(
  xValues: readonly number[]
): EvalOverviewXScaleMode {
  let maxX = 0
  for (const value of xValues) {
    if (Number.isFinite(value) && value > maxX) {
      maxX = value
    }
  }
  const medianPos = computePositiveMedian(xValues)
  if (medianPos === null || medianPos <= 0 || maxX <= 0) return 'linear'
  return maxX / medianPos >= PARETO_LOG_SPREAD_THRESHOLD ? 'log' : 'linear'
}

function snapNiceStep(value: number): number {
  if (!Number.isFinite(value) || value <= 0) return 1
  const exp = Math.floor(Math.log10(value))
  const pow10 = 10 ** exp
  const frac = value / pow10
  if (frac <= 1.5) return 1 * pow10
  if (frac <= 3.5) return 2 * pow10
  if (frac <= 7.5) return 5 * pow10
  return 10 * pow10
}

export function resolveSymlogConstant(
  xValues: readonly number[],
  xMetric: EvalOverviewXMetric,
  durationUnit: DurationAxisUnit
): number {
  const anchor =
    xMetric === 'cost'
      ? 0.05
      : xMetric === 'tokens'
        ? 1_000
        : 1_000_000_000 / durationUnit.divisorNs
  let minPos: number | null = null
  for (const value of xValues) {
    if (!Number.isFinite(value) || value <= 0) continue
    if (minPos === null || value < minPos) minPos = value
  }
  const medianPos = computePositiveMedian(xValues)
  if (minPos === null || medianPos === null) return anchor
  const raw = Math.max(minPos / 4, medianPos / 8)
  return Math.max(1e-6, snapNiceStep(raw))
}

/** Trims dead empty horizontal space from zero when plotted runs sit well above zero. */
export function computeParetoXDomain(
  xValues: readonly number[],
  scaleMode: EvalOverviewXScaleMode
): [number, number] {
  let minX = Number.POSITIVE_INFINITY
  let maxX = Number.NEGATIVE_INFINITY
  for (const raw of xValues) {
    if (!Number.isFinite(raw) || raw < 0) continue
    if (raw < minX) minX = raw
    if (raw > maxX) maxX = raw
  }
  if (!Number.isFinite(maxX) || maxX <= 0) {
    return [0, 1]
  }

  if (scaleMode === 'log') {
    return minX > 0 ? [minX * 0.8, maxX * 1.15] : [0, maxX * 1.15]
  }

  const shouldTrimZero = minX > 0 && minX > maxX * 0.1
  if (!shouldTrimZero) {
    return [0, maxX * 1.08]
  }

  const span = maxX - minX
  const pad = span === 0 ? minX * 0.1 : span * 0.1
  const rawMin = Math.max(0, minX - pad)
  const rawMax = maxX + pad
  const [niceMin, niceMax] = scaleLinear()
    .domain([rawMin, rawMax])
    .nice(4)
    .domain()
  const domainMin = Math.max(
    0,
    Number.isFinite(Number(niceMin)) ? Number(niceMin) : rawMin
  )
  const domainMax =
    Number.isFinite(Number(niceMax)) && Number(niceMax) > domainMin
      ? Number(niceMax)
      : rawMax
  return [Math.min(domainMin, minX), Math.max(domainMax, maxX)]
}

function selectReadableParetoXTicks(
  candidates: readonly number[],
  scale: (value: number) => number,
  xMetric: EvalOverviewXMetric,
  currencyMode: EvalCurrencyMode,
  durationUnit: DurationAxisUnit,
  width: number
): number[] {
  const out: number[] = []
  let lastPx = Number.NEGATIVE_INFINITY
  let prevLabelLen = 0
  for (const tick of candidates) {
    const px = scale(tick)
    if (!Number.isFinite(px)) continue
    const label = formatOverviewAxisTick(
      tick,
      xMetric,
      currencyMode,
      durationUnit
    )
    const halfWidth = Math.max(12, label.length * 3.5)
    // Keep rightmost tick clear of the inline X-axis control anchored 8px right of the X spine.
    if (out.length > 0 && px + halfWidth > width + 4) continue
    if (out.length === 0) {
      out.push(tick)
      lastPx = px
      prevLabelLen = label.length
      continue
    }
    const minGapPx = Math.max(44, Math.max(prevLabelLen, label.length) * 6 + 14)
    if (px - lastPx >= minGapPx) {
      out.push(tick)
      lastPx = px
      prevLabelLen = label.length
    }
  }
  return out
}

export function computeParetoLinearTicks(
  domain: readonly [number, number],
  xMetric: EvalOverviewXMetric,
  currencyMode: EvalCurrencyMode,
  durationUnit: DurationAxisUnit,
  plotWidthPx = 640
): number[] {
  const [lo, hi] = domain
  if (!Number.isFinite(lo) || !Number.isFinite(hi) || hi <= lo) {
    return [0]
  }
  const width = Math.max(120, plotWidthPx)
  const scale = scaleLinear().domain([lo, hi]).range([0, width])
  const raw = scaleLinear()
    .domain([lo, hi])
    .ticks(5)
    .filter(tick => tick >= lo - 1e-9 && tick <= hi + 1e-9)
  const selected = selectReadableParetoXTicks(
    raw,
    scale,
    xMetric,
    currencyMode,
    durationUnit,
    width
  )
  return selected.length > 0 ? selected : [raw[0] ?? lo]
}

export function computeParetoLogTicks(
  maxX: number,
  domainMax: number,
  symlogConstant: number,
  xMetric: EvalOverviewXMetric,
  currencyMode: EvalCurrencyMode,
  durationUnit: DurationAxisUnit,
  plotWidthPx = 640,
  domainMin = 0
): number[] {
  if (
    !Number.isFinite(maxX) ||
    !Number.isFinite(domainMax) ||
    maxX <= 0 ||
    domainMax <= 0
  ) {
    return [0]
  }
  const lo = Math.max(0, Number.isFinite(domainMin) ? domainMin : 0)
  const constant = Math.max(1e-6, symlogConstant)
  const limit = Math.min(maxX, domainMax) * 1.000001
  const lowerBound = lo > 0 ? lo * 0.999999 : 0

  const primary: number[] = []
  for (let exp = 0; exp < 12; exp += 1) {
    const tick = Number((constant * 10 ** exp).toPrecision(6))
    if (tick > limit) break
    if (tick > 0 && tick >= lowerBound) primary.push(tick)
  }

  let candidates: number[]
  if (lo <= 0 && primary.length >= 3) {
    candidates = [0, ...primary]
  } else {
    const dense = new Set<number>(lo <= 0 ? [0, ...primary] : primary)
    const minExp = Math.floor(
      Math.log10(Math.max(constant * 0.5, lo || constant))
    )
    const maxExp = Math.ceil(Math.log10(Math.min(maxX, domainMax)))
    for (let exp = minExp; exp <= maxExp; exp += 1) {
      const base = 10 ** exp
      for (const mult of [1, 2, 5]) {
        const tick = Number((mult * base).toPrecision(6))
        const minAccept = lo > 0 ? lowerBound : constant * 0.5
        if (tick >= minAccept && tick <= limit) {
          dense.add(tick)
        }
      }
    }
    if (lo > 0 && dense.size < 2) {
      for (let exp = minExp; exp <= maxExp; exp += 1) {
        const base = 10 ** exp
        for (const mult of [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8]) {
          const tick = Number((mult * base).toPrecision(6))
          if (tick >= lowerBound && tick <= limit) {
            dense.add(tick)
          }
        }
      }
    }
    candidates = [...dense].sort((a, b) => a - b)
  }

  const width = Math.max(120, plotWidthPx)
  const scale = scaleSymlog()
    .domain([lo, domainMax])
    .range([0, width])
    .constant(constant)

  return selectReadableParetoXTicks(
    candidates,
    scale,
    xMetric,
    currencyMode,
    durationUnit,
    width
  )
}

export type ParetoNearestPointCandidate = {
  readonly runID: string
  readonly pxX: number
  readonly pxY: number
  readonly y: number
  readonly isFrontier: boolean
  readonly isCompared: boolean
}

export type ResolveNearestParetoPointOptions = {
  readonly pointerX: number
  readonly pointerY: number
  readonly radiusPx: number
  readonly candidates: readonly ParetoNearestPointCandidate[]
  readonly preferredRunID?: string | null
}

const NEAREST_POINT_TIE_EPSILON_PX = 0.5

/** Resolves the nearest plotted Pareto dot within snap radius using deterministic tie-breaking. */
export function resolveNearestParetoPointID(
  options: ResolveNearestParetoPointOptions
): string | null {
  const {
    pointerX,
    pointerY,
    radiusPx,
    candidates,
    preferredRunID = null,
  } = options
  if (!Number.isFinite(pointerX) || !Number.isFinite(pointerY)) return null

  let best: ParetoNearestPointCandidate | null = null
  let bestDistance = radiusPx

  for (const candidate of candidates) {
    if (!Number.isFinite(candidate.pxX) || !Number.isFinite(candidate.pxY)) {
      continue
    }
    const distance = Math.hypot(
      candidate.pxX - pointerX,
      candidate.pxY - pointerY
    )
    if (distance > radiusPx) continue
    if (!best) {
      best = candidate
      bestDistance = distance
      continue
    }
    if (distance < bestDistance - NEAREST_POINT_TIE_EPSILON_PX) {
      best = candidate
      bestDistance = distance
      continue
    }
    if (distance <= bestDistance + NEAREST_POINT_TIE_EPSILON_PX) {
      const candidatePreferred =
        preferredRunID !== null && candidate.runID === preferredRunID
      const bestPreferred =
        preferredRunID !== null && best.runID === preferredRunID
      if (candidatePreferred !== bestPreferred) {
        if (candidatePreferred) {
          best = candidate
          bestDistance = distance
        }
        continue
      }
      if (candidate.isCompared !== best.isCompared) {
        if (candidate.isCompared) {
          best = candidate
          bestDistance = distance
        }
        continue
      }
      if (candidate.isFrontier !== best.isFrontier) {
        if (candidate.isFrontier) {
          best = candidate
          bestDistance = distance
        }
        continue
      }
      if (candidate.y > best.y) {
        best = candidate
        bestDistance = distance
      }
    }
  }

  return best?.runID ?? null
}

export type BrushedCompareSelectionParams = {
  readonly brushedRunIDs: readonly string[]
  readonly runs: readonly EvalRunSummary[]
  readonly compareMode: boolean
  readonly baseRunID: string | null
  readonly targetRunIDs: readonly string[]
  readonly comparableRunIDs: readonly string[]
  readonly enforceComparableList: boolean
  readonly activeRunID: string | null
  readonly additive?: boolean
  readonly yMetric?: EvalOverviewYMetric
}

export type BrushedCompareSelectionResult =
  | { readonly kind: 'none' }
  | { readonly kind: 'select-single'; readonly runID: string }
  | {
      readonly kind: 'launch'
      readonly baseRunID: string
      readonly targetRunIDs: readonly string[]
    }
  | {
      readonly kind: 'add-targets'
      readonly addedRunIDs: readonly string[]
    }

function normalizeDatasetKey(dataset: string | null | undefined): string {
  return (dataset ?? '').trim()
}

function pickDeterministicCompareBase(
  compatible: readonly EvalRunSummary[],
  preferredID: string | null,
  yMetric: EvalOverviewYMetric
): EvalRunSummary {
  if (preferredID !== null) {
    const preferred = compatible.find(run => run.id === preferredID)
    if (preferred) return preferred
  }
  let chosen = compatible[0]!
  let bestScore = chosen.hasPassRule ? runYMetricValue(chosen, yMetric) : null
  for (let idx = 1; idx < compatible.length; idx += 1) {
    const candidate = compatible[idx]!
    const candidateScore = candidate.hasPassRule
      ? runYMetricValue(candidate, yMetric)
      : null
    if (
      candidateScore !== null &&
      (bestScore === null || candidateScore > bestScore)
    ) {
      chosen = candidate
      bestScore = candidateScore
    }
  }
  return chosen
}

export function resolveBrushedCompareSelection(
  params: BrushedCompareSelectionParams
): BrushedCompareSelectionResult {
  const additive = params.additive ?? false
  const yMetric = params.yMetric ?? 'passPowK'
  const byID = new Map<string, EvalRunSummary>()
  for (const run of params.runs) {
    byID.set(run.id, run)
  }

  const brushed: string[] = []
  const seen = new Set<string>()
  for (const id of params.brushedRunIDs) {
    if (!byID.has(id) || seen.has(id)) continue
    seen.add(id)
    brushed.push(id)
  }
  if (brushed.length === 0) return { kind: 'none' }

  if (!additive) {
    if (brushed.length === 1) {
      return { kind: 'select-single', runID: brushed[0]! }
    }
    const anchorRun = byID.get(brushed[0]!)
    if (!anchorRun) return { kind: 'none' }
    const anchorDataset = normalizeDatasetKey(anchorRun.dataset)
    const compatible: EvalRunSummary[] = []
    for (const id of brushed) {
      const run = byID.get(id)
      if (!run) continue
      if (normalizeDatasetKey(run.dataset) !== anchorDataset) continue
      compatible.push(run)
    }
    if (compatible.length < 2) return { kind: 'none' }

    const currentAnchorID = params.compareMode
      ? (params.baseRunID ?? params.activeRunID)
      : (params.activeRunID ?? params.baseRunID)
    const chosenBase = pickDeterministicCompareBase(
      compatible,
      currentAnchorID,
      yMetric
    )
    const targetRunIDs: string[] = []
    for (const run of compatible) {
      if (run.id === chosenBase.id) continue
      targetRunIDs.push(run.id)
      if (targetRunIDs.length >= MAX_COMPARE_RUNS - 1) break
    }
    if (targetRunIDs.length === 0) return { kind: 'none' }
    return {
      kind: 'launch',
      baseRunID: chosenBase.id,
      targetRunIDs,
    }
  }

  if (params.compareMode && params.baseRunID) {
    const existingTargets = new Set(params.targetRunIDs)
    const remainingCapacity = Math.max(
      0,
      MAX_COMPARE_RUNS - 1 - params.targetRunIDs.length
    )
    if (remainingCapacity === 0) return { kind: 'none' }

    const baseRun = byID.get(params.baseRunID)
    const comparableSet = new Set(params.comparableRunIDs)
    const baseDataset = baseRun ? normalizeDatasetKey(baseRun.dataset) : null
    const addedRunIDs: string[] = []

    for (const id of brushed) {
      if (addedRunIDs.length >= remainingCapacity) break
      if (id === params.baseRunID || existingTargets.has(id)) continue
      const candidate = byID.get(id)
      if (!candidate) continue
      if (params.enforceComparableList) {
        if (!comparableSet.has(id)) continue
      } else if (
        baseDataset !== null &&
        normalizeDatasetKey(candidate.dataset) !== baseDataset
      ) {
        continue
      }
      addedRunIDs.push(id)
    }
    return addedRunIDs.length > 0
      ? { kind: 'add-targets', addedRunIDs }
      : { kind: 'none' }
  }

  const firstBrushed = byID.get(brushed[0]!)
  if (!firstBrushed) return { kind: 'none' }
  const firstDataset = normalizeDatasetKey(firstBrushed.dataset)
  const activeRun =
    params.activeRunID !== null ? byID.get(params.activeRunID) : undefined
  const includeActive =
    activeRun !== undefined &&
    normalizeDatasetKey(activeRun.dataset) === firstDataset

  const candidates: string[] = includeActive ? [activeRun.id] : []
  for (const id of brushed) {
    if (!candidates.includes(id)) candidates.push(id)
  }

  const anchorRun = byID.get(candidates[0]!)
  if (!anchorRun) return { kind: 'none' }
  const anchorDataset = normalizeDatasetKey(anchorRun.dataset)

  const filtered: string[] = []
  for (const id of candidates) {
    if (filtered.length >= MAX_COMPARE_RUNS) break
    const run = byID.get(id)
    if (!run) continue
    if (normalizeDatasetKey(run.dataset) !== anchorDataset) continue
    filtered.push(id)
  }
  if (filtered.length < 2) return { kind: 'none' }

  return {
    kind: 'launch',
    baseRunID: filtered[0]!,
    targetRunIDs: filtered.slice(1),
  }
}

export const UNKNOWN_MODEL_FAMILY_LABEL = 'Other'

export type EvalOverviewFamilyLegendRow = {
  readonly key: string
  readonly label: string
  readonly color: string
  readonly runCount: number
  readonly totalRunCount: number
  readonly disabled: boolean
  readonly bestScore: number | null
  readonly bestScoreText: string
}

export type EvalOverviewSliceFilter = {
  readonly reasoningLevels?: ReadonlySet<string>
  readonly promptVariants?: ReadonlySet<string>
}

export type EvalOverviewLegendModel = {
  readonly families: readonly EvalOverviewFamilyLegendRow[]
  readonly reasoningLevels: readonly string[]
  readonly reasoningCounts: ReadonlyMap<string, number>
  readonly promptLevels: readonly string[]
  readonly promptCounts: ReadonlyMap<string, number>
}

export type EvalOverviewLegendFilterState = {
  readonly hiddenFamilies: ReadonlySet<string>
  readonly reasoningLevels: ReadonlySet<string>
  readonly promptVariants: ReadonlySet<string>
}

export type EvalOverviewRunSliceFields = Pick<
  EvalRunSummary,
  'model' | 'promptVariant' | 'reasoningEffort'
> & {
  readonly metadata?: AttributeValue | null
  readonly config?: AttributeValue | null
}

const REASONING_EFFORT_ORDER = new Map<string, number>([
  ['none', 0],
  ['minimal', 1],
  ['low', 2],
  ['medium', 3],
  ['med', 3],
  ['high', 4],
  ['xhigh', 5],
  ['max', 6],
])

function readAttributeScalarText(
  value: AttributeValue | undefined
): string | null {
  if (!value) return null
  switch (value.kind) {
    case 'string':
    case 'bytes': {
      const trimmed = value.value.trim()
      return trimmed.length > 0 ? trimmed : null
    }
    case 'int64':
      return value.value.toString()
    case 'double':
      return Number.isFinite(value.value) ? String(value.value) : null
    case 'bool':
      return value.value ? 'true' : 'false'
    default:
      return null
  }
}

function isArrayIndexSegment(segment: string | number): segment is number {
  return typeof segment === 'number'
}

function readAttributePathText(
  root: AttributeValue | null | undefined,
  path: readonly (string | number)[]
): string | null {
  let current: AttributeValue | undefined = root ?? undefined
  for (const segment of path) {
    if (isArrayIndexSegment(segment)) {
      if (!current || current.kind !== 'array') return null
      current = current.value[segment] ?? current.childAt?.(segment)
      continue
    }
    if (!current || current.kind !== 'map') return null
    const matched =
      current.value.find(entry => entry.key === segment) ??
      current.previewChildren?.find(entry => entry.key === segment)
    if (!matched) return null
    current = matched.value
  }
  return readAttributeScalarText(current)
}

/** Extracts stored reasoning_effort from summary fields or config/metadata maps. */
export function extractEvalRunReasoningEffort(
  run: Pick<EvalRunSummary, 'reasoningEffort'> & {
    readonly metadata?: AttributeValue | null
    readonly config?: AttributeValue | null
  }
): string | null {
  const direct = run.reasoningEffort?.trim()
  if (direct) return direct
  const paths: readonly {
    readonly source: AttributeValue | null | undefined
    readonly path: readonly (string | number)[]
  }[] = [
    { source: run.metadata, path: ['reasoning_effort'] },
    {
      source: run.metadata,
      path: ['model_generate_config', 'reasoning_effort'],
    },
    { source: run.metadata, path: ['metadata', 'reasoning_effort'] },
    { source: run.config, path: ['model_generate_config', 'reasoning_effort'] },
    { source: run.config, path: ['reasoning_effort'] },
    { source: run.config, path: ['config', 'reasoning_effort'] },
    {
      source: run.config,
      path: ['agents', 0, 'kwargs', 'reasoning_effort'],
    },
    { source: run.config, path: ['agents', 0, 'reasoning_effort'] },
    { source: run.config, path: ['agent', 'kwargs', 'reasoning_effort'] },
    { source: run.config, path: ['agent', 'reasoning_effort'] },
  ]
  for (const candidate of paths) {
    const text = readAttributePathText(candidate.source, candidate.path)
    if (text) return text
  }
  return null
}

export type EvalOverviewRunFamily = {
  readonly key: string
  readonly label: string
}

/** Resolves a stable family key and label for a run in the overview legend. */
export function resolveOverviewRunFamily(
  run: Pick<EvalRunSummary, 'model'>
): EvalOverviewRunFamily {
  const family = resolveEvalModelFamily(run.model)
  if (!family) {
    return {
      key: 'family:__other__',
      label: UNKNOWN_MODEL_FAMILY_LABEL,
    }
  }
  return {
    key: evalFamilyColorIdentity(family),
    label: family,
  }
}

export function compareReasoningLevels(left: string, right: string): number {
  const leftOrder = REASONING_EFFORT_ORDER.get(left.toLowerCase())
  const rightOrder = REASONING_EFFORT_ORDER.get(right.toLowerCase())
  if (leftOrder !== undefined && rightOrder !== undefined) {
    return leftOrder - rightOrder
  }
  if (leftOrder !== undefined) return -1
  if (rightOrder !== undefined) return 1
  return left.localeCompare(right, undefined, {
    numeric: true,
    sensitivity: 'base',
  })
}

function runMatchesOverviewSlice(
  run: EvalOverviewRunSliceFields,
  sliceFilter: EvalOverviewSliceFilter | undefined
): boolean {
  if (!sliceFilter) return true
  const reasoningLevels = sliceFilter.reasoningLevels
  if (reasoningLevels && reasoningLevels.size > 0) {
    const effort = extractEvalRunReasoningEffort(run)
    if (!effort || !reasoningLevels.has(effort)) return false
  }
  const promptVariants = sliceFilter.promptVariants
  if (promptVariants && promptVariants.size > 0) {
    const prompt = run.promptVariant?.trim() || null
    if (!prompt || !promptVariants.has(prompt)) return false
  }
  return true
}

/** Builds clickable model-family rows and conditional slice levels for the overview legend. */
export function buildOverviewLegendModel(options: {
  readonly runs: readonly (EvalRunSummary & {
    readonly metadata?: AttributeValue | null
    readonly config?: AttributeValue | null
  })[]
  readonly yMetric: EvalOverviewYMetric
  readonly sliceFilter?: EvalOverviewSliceFilter
  readonly theme?: string
}): EvalOverviewLegendModel {
  const { runs, yMetric, sliceFilter, theme = '' } = options
  const sliceActive = Boolean(
    (sliceFilter?.reasoningLevels?.size ?? 0) > 0 ||
    (sliceFilter?.promptVariants?.size ?? 0) > 0
  )
  const familyBuckets = new Map<
    string,
    {
      readonly key: string
      readonly label: string
      totalRunCount: number
      matchingRunCount: number
      overallBestScore: number | null
      matchingBestScore: number | null
    }
  >()
  const reasoningCounts = new Map<string, number>()
  const promptCounts = new Map<string, number>()

  for (const run of runs) {
    const { key, label } = resolveOverviewRunFamily(run)
    let bucket = familyBuckets.get(key)
    if (!bucket) {
      bucket = {
        key,
        label,
        totalRunCount: 0,
        matchingRunCount: 0,
        overallBestScore: null,
        matchingBestScore: null,
      }
      familyBuckets.set(key, bucket)
    }
    bucket.totalRunCount += 1

    const score = run.hasPassRule ? runYMetricValue(run, yMetric) : null
    if (
      score !== null &&
      (bucket.overallBestScore === null || score > bucket.overallBestScore)
    ) {
      bucket.overallBestScore = score
    }

    if (runMatchesOverviewSlice(run, sliceFilter)) {
      bucket.matchingRunCount += 1
      if (
        score !== null &&
        (bucket.matchingBestScore === null || score > bucket.matchingBestScore)
      ) {
        bucket.matchingBestScore = score
      }
    }

    const effort = extractEvalRunReasoningEffort(run)
    if (effort) {
      reasoningCounts.set(effort, (reasoningCounts.get(effort) ?? 0) + 1)
    }

    const prompt = run.promptVariant?.trim()
    if (prompt) {
      promptCounts.set(prompt, (promptCounts.get(prompt) ?? 0) + 1)
    }
  }

  const families: EvalOverviewFamilyLegendRow[] = []
  for (const bucket of familyBuckets.values()) {
    const color = evalFamilyColor(bucket.label, theme)
    const runCount = sliceActive
      ? bucket.matchingRunCount
      : bucket.totalRunCount
    const disabled = sliceActive && bucket.matchingRunCount === 0
    const bestScore = disabled
      ? bucket.overallBestScore
      : sliceActive
        ? bucket.matchingBestScore
        : bucket.overallBestScore
    families.push({
      key: bucket.key,
      label: bucket.label,
      color,
      runCount,
      totalRunCount: bucket.totalRunCount,
      disabled,
      bestScore,
      bestScoreText: bestScore !== null ? formatOverviewPercent(bestScore) : '',
    })
  }

  families.sort((left, right) =>
    left.label.localeCompare(right.label, undefined, {
      numeric: true,
      sensitivity: 'base',
    })
  )

  const reasoningLevels =
    reasoningCounts.size > 1
      ? [...reasoningCounts.keys()].sort(compareReasoningLevels)
      : []
  const promptLevels =
    promptCounts.size > 1
      ? [...promptCounts.keys()].sort((a, b) =>
          a.localeCompare(b, undefined, { numeric: true, sensitivity: 'base' })
        )
      : []

  return {
    families,
    reasoningLevels,
    reasoningCounts,
    promptLevels,
    promptCounts,
  }
}

/** Filters overview runs by toggled model families and active Reasoning or Prompt slices. */
export function filterOverviewRunsByLegend<
  T extends EvalOverviewRunSliceFields,
>(runs: readonly T[], filter: EvalOverviewLegendFilterState): T[] {
  const { hiddenFamilies, reasoningLevels, promptVariants } = filter
  if (
    hiddenFamilies.size === 0 &&
    reasoningLevels.size === 0 &&
    promptVariants.size === 0
  ) {
    return [...runs]
  }
  return runs.filter(run => {
    if (hiddenFamilies.size > 0) {
      const { key } = resolveOverviewRunFamily(run)
      if (hiddenFamilies.has(key)) return false
    }
    if (reasoningLevels.size > 0) {
      const effort = extractEvalRunReasoningEffort(run)
      if (!effort || !reasoningLevels.has(effort)) return false
    }
    if (promptVariants.size > 0) {
      const prompt = run.promptVariant?.trim() || null
      if (!prompt || !promptVariants.has(prompt)) return false
    }
    return true
  })
}

/**
 * Updates hidden legend families using Grafana-style click-to-isolate semantics.
 * Plain clicks isolate the clicked family (or show all if it is already the sole visible family).
 * Additive clicks (Cmd/Ctrl) toggle the clicked family while resetting to show all rather than hiding every family.
 * Unknown keys are ignored.
 */
export function resolveLegendFamilyClick(
  familyKeys: readonly string[],
  hiddenFamilies: ReadonlySet<string>,
  clickedKey: string,
  options?: { readonly additive?: boolean }
): Set<string> {
  if (!familyKeys.includes(clickedKey)) return new Set(hiddenFamilies)
  if (familyKeys.length <= 1) return new Set()

  const additive = options?.additive ?? false
  if (additive) {
    const next = new Set(hiddenFamilies)
    if (next.has(clickedKey)) {
      next.delete(clickedKey)
      return next
    }
    next.add(clickedKey)
    if (familyKeys.every(key => next.has(key))) {
      return new Set()
    }
    return next
  }

  const visibleKeys = familyKeys.filter(key => !hiddenFamilies.has(key))
  if (visibleKeys.length === 1 && visibleKeys[0] === clickedKey) {
    return new Set()
  }
  return new Set(familyKeys.filter(key => key !== clickedKey))
}

/** Summarizes selected slice levels (Reasoning or Prompt) for compact dropdown triggers. */
export function formatOverviewSliceValueSummary(
  availableLevels: readonly string[],
  selectedLevels: ReadonlySet<string>,
  options?: {
    readonly totalRunCount?: number
    readonly levelCounts?: ReadonlyMap<string, number>
  }
): string {
  const ordered = availableLevels.filter(level => selectedLevels.has(level))
  const [first, second] = ordered
  if (first === undefined) return 'All'
  const totalRunCount = options?.totalRunCount
  const levelCounts = options?.levelCounts
  if (
    ordered.length === availableLevels.length &&
    totalRunCount !== undefined &&
    levelCounts !== undefined
  ) {
    const covered = availableLevels.reduce(
      (sum, level) => sum + (levelCounts.get(level) ?? 0),
      0
    )
    if (covered === totalRunCount) return 'All'
  }
  if (second === undefined) return first
  if (ordered.length === 2) return `${first}, ${second}`
  return `${first}, ${second} +${ordered.length - 2}`
}

/** Formats the compact run and case count line at the bottom of the legend. */
export function formatOverviewLegendFooter(
  visibleRunCount: number,
  totalRunCount: number,
  caseCount: number | null | undefined
): string {
  const isFiltered = visibleRunCount !== totalRunCount
  const runsText = isFiltered
    ? `${visibleRunCount.toLocaleString('en-US')} / ${totalRunCount.toLocaleString('en-US')} runs`
    : `${totalRunCount.toLocaleString('en-US')} ${totalRunCount === 1 ? 'run' : 'runs'}`
  if (caseCount !== null && caseCount !== undefined && caseCount > 0) {
    const casesText = `${caseCount.toLocaleString('en-US')} ${caseCount === 1 ? 'case' : 'cases'}`
    return `${runsText} · ${casesText}`
  }
  return runsText
}
