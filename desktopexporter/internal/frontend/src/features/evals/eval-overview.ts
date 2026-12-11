import type { EvalOverviewCase, EvalRunSummary } from '@/types/eval-types'
import {
  evalRunDisplayNames,
  evalRunModelQualifier,
  formatEvalCompactDuration,
  formatEvalCost,
  type EvalCurrencyMode,
  type EvalSemanticDot,
  type EvalSortDirection,
} from './eval-format'
import { defaultEvalRunColor } from './eval-compare'

export type EvalOverviewYMetric = 'passPowK' | 'passAt1' | 'passAtK'
export type EvalOverviewXMetric = 'cost' | 'duration'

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
  readonly helpText: string
}

export const EVAL_OVERVIEW_METRIC_HELP: Readonly<
  Record<EvalOverviewYMetric, string>
> = {
  passPowK: 'Tasks that passed every repeat (all k tries in a row).',
  passAt1: 'Average share of individual tries that passed.',
  passAtK: 'Tasks that passed at least one repeat (best of k tries).',
}

export const EVAL_OVERVIEW_Y_OPTIONS: readonly EvalOverviewMetricOption[] = [
  {
    id: 'passPowK',
    label: 'Pass^k',
    axisLabel: 'Pass^k (%)',
    helpText: EVAL_OVERVIEW_METRIC_HELP.passPowK,
  },
  {
    id: 'passAt1',
    label: 'Pass@1',
    axisLabel: 'Pass@1 (%)',
    helpText: EVAL_OVERVIEW_METRIC_HELP.passAt1,
  },
  {
    id: 'passAtK',
    label: 'Pass@k',
    axisLabel: 'Pass@k (%)',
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
  if (xMetric === 'duration') {
    const rounded =
      Math.abs(value) >= 10 || value === 0 ? value.toFixed(0) : value.toFixed(1)
    return `${rounded}${durationUnit.suffix}`
  }
  if (
    currencyMode.kind === 'single' &&
    currencyMode.currency.toUpperCase() === 'USD'
  ) {
    if (value === 0) return '$0'
    if (Math.abs(value) < 0.1) return `$${value.toFixed(3)}`
    if (Math.abs(value) < 10) return `$${value.toFixed(2)}`
    return `$${value.toFixed(0)}`
  }
  if (value === 0) return '0'
  return Math.abs(value) < 0.1 ? value.toFixed(3) : value.toFixed(2)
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
  readonly duration: bigint | null
  readonly passPowK: number | null
  readonly passAt1: number | null
  readonly passAtK: number | null
  readonly repeatBadge: string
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
      color: colorMap?.get(run.id) ?? defaultEvalRunColor(run.id, theme),
      x: xValue,
      y: yRatio * 100,
      yRatio,
      cost: run.cost,
      costCurrency: run.costCurrency,
      duration: run.duration,
      passPowK: runYMetricValue(run, 'passPowK'),
      passAt1: runYMetricValue(run, 'passAt1'),
      passAtK: runYMetricValue(run, 'passAtK'),
      repeatBadge: formatRunRepeatBadge(run),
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

  let yAxisLabel = 'Pass^k (%)'
  for (const opt of EVAL_OVERVIEW_Y_OPTIONS) {
    if (opt.id === yMetric) {
      yAxisLabel = opt.axisLabel
      break
    }
  }

  const xAxisLabel =
    xMetric === 'cost'
      ? formatOverviewCostAxisLabel(currencyMode)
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
  if (ratio === null || !Number.isFinite(ratio)) return ''
  return `${(ratio * 100).toFixed(1)}%`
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
