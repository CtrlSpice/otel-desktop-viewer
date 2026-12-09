import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import type { TreeConnectorMeta } from '@/components/shared/Tree/TreeGutter.svelte'
import type { TableColumnOption } from '@/components/shared/Tables/TableColumnsPicker.svelte'
import { tableValuePreview } from '@/components/shared/Tables/table-value-preview'
import { getSeriesPalette, getTheme } from '@/themes'
import { GRAPH_SWATCHES } from '@/themes/graph-inks'
import { AUTOMATIC_COLOR_SLOTS } from '@/themes/service-ink-slots'
import { colorIdentityHash } from '@/utils/colours/color-slots'
import { formatDuration } from '@/utils/time'
import {
  costColumnHeaderLabel,
  evalRunDisplayName,
  evalRunDisplayNames,
  evalRunModelQualifier,
  formatEvalCompactDuration,
  formatEvalCost,
  formatEvalScore,
  formatEvalTokens,
  type EvalCurrencyMode,
  type EvalSemanticDot,
  type EvalSortDirection,
} from './eval-format'
import {
  foldRetryLoops,
  formatLoopRowCost,
  formatLoopRowDuration,
  formatLoopRowTokens,
  formatStepRangeCell,
  isEvalStepFailed,
  type EvalRetryLoop,
} from './eval-steps'
import {
  EMPTY_TEXT_CELL,
  buildTreeConnectorMeta,
  caseDisplayName,
  caseOutcomeDot,
  computeCaseGraderCell,
  computeEvalRunFooterTotals,
  decodeEvalKeySegment,
  extractCaseMetadataMap,
  graderHasPassRule,
  isFiniteEvalNumber,
  resultStepCount,
  sumCaseCost,
  sumCaseDuration,
  sumCaseTokens,
  type EvalGraderCell,
  type EvalTextCell,
  type EvalTreeColumnDef,
} from './eval-tree'
import {
  atomicTraceRef,
  formatJsonObject,
  formatSingleCost,
  formatTokenBreakdown,
  isPresentAttributeValue,
  serializeCaseJSON,
  serializeNullableString,
  serializeOptionalAttribute,
  sumBigIntField,
  sumCaseCostWithCurrency,
  type EvalDetailSelection,
} from './Detail/eval-details'

export const EVAL_COLOR_SCOPE = 'evals'

const MIN_CONTRAST_RATIO = 2.95
const MIN_HUE_SEPARATION = 55

const NON_ERROR_RUN_PALETTE_DARK = [
  '#68a5d5',
  '#bcd943',
  '#edb667',
  '#7bc6c4',
  '#caace5',
] as const

const NON_ERROR_RUN_PALETTE_LIGHT = [
  '#1e5d88',
  '#4b7535',
  '#9e6500',
  '#0e6d75',
  '#694d80',
] as const

export function nonErrorRunPalette(theme: string): readonly string[] {
  return getTheme(theme).scheme === 'light'
    ? NON_ERROR_RUN_PALETTE_LIGHT
    : NON_ERROR_RUN_PALETTE_DARK
}

function isErrorAdjacentHue(hex: string): boolean {
  const hue = hexHue(hex)
  return hue !== null && (hue >= 315 || hue <= 22)
}

function hexRgb(hex: string): [number, number, number] | null {
  if (!hex.startsWith('#') || hex.length !== 7) return null
  const r = Number.parseInt(hex.slice(1, 3), 16)
  const g = Number.parseInt(hex.slice(3, 5), 16)
  const b = Number.parseInt(hex.slice(5, 7), 16)
  if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) return null
  return [r, g, b]
}

function relativeLuminance(hex: string): number {
  const rgb = hexRgb(hex)
  if (!rgb) return 0
  const [r, g, b] = rgb.map(channel => {
    const v = channel / 255
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4
  })
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

function contrastRatio(hexA: string, hexB: string): number {
  const lA = relativeLuminance(hexA)
  const lB = relativeLuminance(hexB)
  return (Math.max(lA, lB) + 0.05) / (Math.min(lA, lB) + 0.05)
}

function hexHue(hex: string): number | null {
  const rgb = hexRgb(hex)
  if (!rgb) return null
  const r = rgb[0] / 255
  const g = rgb[1] / 255
  const b = rgb[2] / 255
  const max = Math.max(r, g, b)
  const min = Math.min(r, g, b)
  const delta = max - min
  if (delta === 0) return null
  const raw =
    max === r
      ? ((g - b) / delta) % 6
      : max === g
        ? (b - r) / delta + 2
        : (r - g) / delta + 4
  return (raw * 60 + 360) % 360
}

function hueDistance(a: number, b: number): number {
  const diff = Math.abs(a - b) % 360
  return diff > 180 ? 360 - diff : diff
}

function contrastingEvalSlots(
  theme: string = '',
  seedHues: readonly number[] = [],
  seedInks: ReadonlySet<string> = new Set()
): string[] {
  const palette = getSeriesPalette(theme)
  const canvas = getTheme(theme).colors.canvas
  const preferred = nonErrorRunPalette(theme)
  const chosen: string[] = []
  const usedHex = new Set<string>()
  const usedSlots = new Set<number>()
  const usedInks = new Set(seedInks)
  const usedHues = [...seedHues]

  for (const color of preferred) {
    const key = color.toLowerCase()
    if (usedHex.has(key)) continue
    usedHex.add(key)
    const hue = hexHue(color)
    if (hue !== null) usedHues.push(hue)
    chosen.push(color)
  }

  for (const slot of AUTOMATIC_COLOR_SLOTS) {
    if (usedSlots.has(slot)) continue
    const color = palette[slot]
    const ink = GRAPH_SWATCHES[slot]?.ink
    if (!color || !ink) continue
    if (usedHex.has(color.toLowerCase())) continue
    if (isErrorAdjacentHue(color)) continue
    if (usedInks.has(ink)) continue
    if (contrastRatio(color, canvas) < MIN_CONTRAST_RATIO) continue
    const hue = hexHue(color)
    if (
      hue !== null &&
      usedHues.some(prev => hueDistance(prev, hue) < MIN_HUE_SEPARATION)
    ) {
      continue
    }
    usedSlots.add(slot)
    usedHex.add(color.toLowerCase())
    usedInks.add(ink)
    if (hue !== null) usedHues.push(hue)
    chosen.push(color)
  }

  for (const slot of AUTOMATIC_COLOR_SLOTS) {
    if (usedSlots.has(slot)) continue
    const color = palette[slot]
    const ink = GRAPH_SWATCHES[slot]?.ink
    if (!color || (ink && usedInks.has(ink))) continue
    if (usedHex.has(color.toLowerCase())) continue
    if (isErrorAdjacentHue(color)) continue
    if (contrastRatio(color, canvas) < MIN_CONTRAST_RATIO) continue
    usedSlots.add(slot)
    usedHex.add(color.toLowerCase())
    if (ink) usedInks.add(ink)
    chosen.push(color)
  }

  for (const slot of AUTOMATIC_COLOR_SLOTS) {
    if (usedSlots.has(slot)) continue
    const color = palette[slot]
    if (!color || usedHex.has(color.toLowerCase())) continue
    if (isErrorAdjacentHue(color)) continue
    usedSlots.add(slot)
    usedHex.add(color.toLowerCase())
    chosen.push(color)
  }

  return chosen
}

export function defaultEvalRunColor(runID: string, theme: string = ''): string {
  const pool = nonErrorRunPalette(theme)
  return pool[colorIdentityHash(runID) % pool.length]!
}

export function assignEvalRunColors(
  runIDs: readonly string[],
  theme: string = '',
  overrides?: ReadonlyMap<string, string>
): Map<string, string> {
  const colors = new Map<string, string>()
  const palette = getSeriesPalette(theme)
  const seedHues: number[] = []
  const seedInks = new Set<string>()
  const usedHex = new Set<string>()
  const colorToInk = new Map<string, string>()
  for (let i = 0; i < palette.length; i++) {
    const color = palette[i]
    const ink = GRAPH_SWATCHES[i]?.ink
    if (color && ink) colorToInk.set(color.toLowerCase(), ink)
  }

  if (overrides) {
    for (const runID of runIDs) {
      const custom = overrides.get(runID)
      if (!custom || colors.has(runID)) continue
      colors.set(runID, custom)
      usedHex.add(custom.toLowerCase())
      const h = hexHue(custom)
      if (h !== null) seedHues.push(h)
      const ink = colorToInk.get(custom.toLowerCase())
      if (ink) seedInks.add(ink)
    }
  }

  const orderedPool = contrastingEvalSlots(theme, seedHues, seedInks).filter(
    color => !usedHex.has(color.toLowerCase())
  )
  let nextIdx = 0
  for (const runID of runIDs) {
    if (colors.has(runID)) continue
    const color =
      orderedPool[nextIdx] ??
      nonErrorRunPalette(theme)[nextIdx % nonErrorRunPalette(theme).length] ??
      defaultEvalRunColor(runID, theme)
    colors.set(runID, color)
    nextIdx++
  }
  return colors
}

export type EvalDeltaTone = 'pos' | 'neg' | 'flat'

export type EvalDeltaBadge = {
  readonly text: string
  readonly tone: EvalDeltaTone
}

export type EvalCompareStepItem = {
  readonly id: string
  readonly resultID: string
  readonly step: EvalStep
  readonly name: string
  readonly kind: string
  readonly durationText: string
  readonly hasError: boolean
  readonly errorMessage: string | null
  readonly repeatLabel: string | null
}

export type EvalCompareOutputItem = {
  readonly id: string
  readonly qualifier: string | null
  readonly value: AttributeValue
}

export type EvalCompareTraceRef = {
  readonly resultID: string
  readonly qualifier: string | null
  readonly traceID: string
  readonly spanID: string | null
}

export type EvalCompareCaseEntry = {
  readonly runID: string
  readonly evalCase: EvalCase
  readonly outcome: EvalSemanticDot
  readonly primaryCell: EvalGraderCell
  readonly primaryDelta: EvalDeltaBadge | null
  readonly graderCells: Map<string, EvalGraderCell>
  readonly graderExplanations: Map<string, string | null>
  readonly graderDeltas: Map<string, EvalDeltaBadge | null>
  readonly errorMessages: readonly string[]
  readonly outputs: readonly EvalCompareOutputItem[]
  readonly stepCount: number
  readonly steps: readonly EvalCompareStepItem[]
  readonly stepErrorCount: number
  readonly duration: bigint | null
  readonly durationText: string
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly totalTokens: bigint | null
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly totalTokensText: string | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly costText: string | null
  readonly traceRefs: readonly EvalCompareTraceRef[]
  readonly traceID: string | null
  readonly spanID: string | null
}

export type EvalCompareRow = {
  readonly caseID: string
  readonly compareKey: string
  readonly name: string
  readonly sourceCaseID: string | null
  readonly ordinal: number
  readonly input: AttributeValue | null
  readonly target: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly entriesByRunID: Map<string, EvalCompareCaseEntry>
  readonly hasRegression: boolean
  readonly regressedRunIDs: readonly string[]
}

export type EvalCompareRunTotals = {
  readonly runID: string
  readonly primaryCell: EvalGraderCell
  readonly primaryDelta: EvalDeltaBadge | null
  readonly durationText: string
  readonly toolsCell: EvalTextCell
  readonly tokensText: string
  readonly costText: string
}

export type EvalCompareModel = {
  readonly baseRun: EvalRunDetail
  readonly targetRuns: readonly EvalRunDetail[]
  readonly runs: readonly EvalRunDetail[]
  readonly graders: readonly string[]
  readonly primaryGraderName: string | null
  readonly currencyMode: EvalCurrencyMode
  readonly passRuleByRunID: ReadonlyMap<string, ReadonlyMap<string, boolean>>
  readonly rows: readonly EvalCompareRow[]
  readonly regressedCaseIDs: readonly string[]
  readonly totalsByRunID: Map<string, EvalCompareRunTotals>
  readonly totalCases: number
}

export type EvalCompareSort = {
  readonly key: string
  readonly direction: EvalSortDirection
}

export type EvalCompareCaseStatus = 'regressed' | 'improved' | 'unchanged'

export type EvalCompareCaseGraderCell = EvalGraderCell & {
  readonly status: EvalCompareCaseStatus
  readonly deltaValue: number | null
}

export type EvalCompareTreeRowKind = 'case' | 'run' | 'loop' | 'step'

export type EvalCompareStepsBar = {
  readonly stepCount: number
  readonly maxSteps: number
  readonly steps: readonly EvalStep[]
  readonly caseID: string
  readonly evalCaseID: string
  readonly resultID: string | null
  readonly runID: string
}

export type EvalCompareOutcomeCategory =
  'regressed' | 'improved' | 'all_failed' | 'all_passed'

export type EvalCompareOutcomeCounts = {
  readonly regressed: number
  readonly improved: number
  readonly all_failed: number
  readonly all_passed: number
}

export type EvalCompareTreeRow = {
  readonly id: string
  readonly kind: EvalCompareTreeRowKind
  readonly caseID: string
  readonly runID: string | null
  readonly resultID: string | null
  readonly stepID: string | null
  readonly loop: EvalRetryLoop | null
  readonly tooltip: string | null
  readonly qualifier: string
  readonly qualifierTone: 'default' | 'error'
  readonly depth: number
  readonly label: string
  readonly modelLabel: string | null
  readonly isBase: boolean
  readonly stepKind: string
  readonly dot: EvalSemanticDot
  readonly customDotColor?: string
  readonly hasError: boolean
  readonly toggleKey: string | null
  readonly subtreeCollapsed: boolean
  readonly tree: TreeConnectorMeta
  readonly graderCells: ReadonlyMap<string, EvalGraderCell>
  readonly metaCells: ReadonlyMap<string, EvalTextCell>
  readonly stepsCell: EvalTextCell
  readonly stepsBar: EvalCompareStepsBar | null
  readonly durationCell: EvalTextCell
  readonly toolsCell: EvalTextCell
  readonly tokensCell: EvalTextCell
  readonly costCell: EvalTextCell
}

export type EvalCompareFooterTotals = {
  readonly caseCount: number
  readonly graderCells: ReadonlyMap<string, EvalGraderCell>
  readonly durationText: string
  readonly toolsText: string
  readonly tokensText: string
  readonly costText: string
}

export type EvalCompareSelectionResolution =
  | { readonly kind: 'compare'; readonly row: EvalCompareRow }
  | { readonly kind: 'detail'; readonly selection: EvalDetailSelection }

const EMPTY_COMPARE_GRADER_CELL: EvalCompareCaseGraderCell = {
  dot: 'none',
  valueText: '',
  qualifier: '',
  sortRank: null,
  sortScore: null,
  status: 'unchanged',
  deltaValue: null,
}

export function formatScoreDelta(
  baseScore: number | null,
  targetScore: number | null
): EvalDeltaBadge | null {
  if (
    baseScore === null ||
    targetScore === null ||
    !Number.isFinite(baseScore) ||
    !Number.isFinite(targetScore)
  ) {
    return null
  }
  const diff = targetScore - baseScore
  if (Math.abs(diff) < 0.005) {
    return { text: '0.00', tone: 'flat' }
  }
  if (diff > 0) {
    return { text: `+${formatEvalScore(diff)}`, tone: 'pos' }
  }
  return { text: `-${formatEvalScore(Math.abs(diff))}`, tone: 'neg' }
}

export function formatDurationDelta(
  baseNs: bigint | null,
  targetNs: bigint | null
): EvalDeltaBadge | null {
  if (baseNs === null || targetNs === null) return null
  const diff = targetNs - baseNs
  if (diff === 0n) return { text: '0 ms', tone: 'flat' }
  const absText = formatEvalCompactDuration(diff < 0n ? -diff : diff)
  return diff > 0n
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function formatCountDelta(
  baseCount: number | null,
  targetCount: number | null
): EvalDeltaBadge | null {
  if (
    baseCount === null ||
    targetCount === null ||
    !Number.isFinite(baseCount) ||
    !Number.isFinite(targetCount)
  ) {
    return null
  }
  const diff = targetCount - baseCount
  if (diff === 0) return { text: '0', tone: 'flat' }
  return diff > 0
    ? { text: `+${diff}`, tone: 'neg' }
    : { text: `-${Math.abs(diff)}`, tone: 'pos' }
}

export function formatTokenDelta(
  baseTokens: bigint | null,
  targetTokens: bigint | null
): EvalDeltaBadge | null {
  if (baseTokens === null || targetTokens === null) return null
  const diff = targetTokens - baseTokens
  if (diff === 0n) return { text: '0', tone: 'flat' }
  const absText = formatEvalTokens(diff < 0n ? -diff : diff)
  return diff > 0n
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function formatCostDelta(
  baseCost: number | null,
  baseCurrency: string | null,
  targetCost: number | null,
  targetCurrency: string | null,
  currencyMode: EvalCurrencyMode
): EvalDeltaBadge | null {
  if (
    baseCost === null ||
    targetCost === null ||
    !Number.isFinite(baseCost) ||
    !Number.isFinite(targetCost)
  ) {
    return null
  }
  const bCurr = baseCurrency?.trim().toUpperCase() || null
  const tCurr = targetCurrency?.trim().toUpperCase() || null
  if (bCurr && tCurr && bCurr !== tCurr) return null

  const diff = targetCost - baseCost
  const effectiveCurrency = targetCurrency ?? baseCurrency
  if (Math.abs(diff) < 1e-9) {
    return {
      text: formatEvalCost(0, effectiveCurrency, currencyMode),
      tone: 'flat',
    }
  }
  const absText = formatEvalCost(
    Math.abs(diff),
    effectiveCurrency,
    currencyMode
  )
  return diff > 0
    ? { text: `+${absText}`, tone: 'neg' }
    : { text: `-${absText}`, tone: 'pos' }
}

export function resolveCompareCurrencyMode(
  runs: readonly EvalRunDetail[]
): EvalCurrencyMode {
  const seen = new Set<string>()
  const add = (raw: string | null) => {
    const trimmed = raw?.trim()
    if (trimmed) seen.add(trimmed)
  }
  for (const run of runs) {
    add(run.costCurrency)
    for (const tc of run.cases) {
      for (const res of tc.results) {
        add(res.costCurrency)
        for (const st of res.steps) {
          add(st.costCurrency)
        }
      }
    }
  }
  if (seen.size === 0) return { kind: 'none' }
  if (seen.size === 1) {
    const [currency] = seen
    return { kind: 'single', currency }
  }
  return { kind: 'mixed' }
}

function collectOrderedGraders(runs: readonly EvalRunDetail[]): string[] {
  const ordered: string[] = []
  const seen = new Set<string>()
  const add = (name: string) => {
    if (!seen.has(name)) {
      seen.add(name)
      ordered.push(name)
    }
  }
  for (const run of runs) {
    for (const name of run.graders) add(name)
    for (const tc of run.cases) {
      for (const res of tc.results) {
        for (const grade of res.grades) add(grade.name)
      }
    }
  }
  return ordered
}

function extractGraderExplanation(
  tc: EvalCase,
  graderName: string
): string | null {
  if (tc.results.length === 0) return null
  if (tc.results.length === 1) {
    return (
      tc.results[0].grades
        .find(g => g.name === graderName)
        ?.explanation?.trim() || null
    )
  }
  const lines: string[] = []
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    const text = res.grades
      .find(g => g.name === graderName)
      ?.explanation?.trim()
    if (text) lines.push(`#${(res.repeatIndex ?? idx) + 1}: ${text}`)
  }
  return lines.length > 0 ? lines.join('\n') : null
}

function collectCaseOutputs(tc: EvalCase): EvalCompareOutputItem[] {
  if (tc.results.length === 1) {
    const only = tc.results[0]
    return isPresentAttributeValue(only.output)
      ? [{ id: only.id, qualifier: null, value: only.output }]
      : []
  }
  const out: EvalCompareOutputItem[] = []
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    if (isPresentAttributeValue(res.output)) {
      out.push({
        id: res.id,
        qualifier: `#${(res.repeatIndex ?? idx) + 1}`,
        value: res.output,
      })
    }
  }
  return out
}

function collectCaseErrors(tc: EvalCase): string[] {
  const out: string[] = []
  const single = tc.results.length === 1
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]
    const msg = res.errorMessage?.trim()
    if (msg) {
      out.push(single ? msg : `#${(res.repeatIndex ?? idx) + 1}: ${msg}`)
    }
  }
  return out
}

function collectCaseSteps(tc: EvalCase) {
  const steps: EvalCompareStepItem[] = []
  let errorCount = 0
  const hasRepeats = tc.results.length > 1
  for (let rIdx = 0; rIdx < tc.results.length; rIdx++) {
    const res = tc.results[rIdx]
    const repeatLabel = hasRepeats ? `#${(res.repeatIndex ?? rIdx) + 1}` : null
    for (const st of res.steps) {
      const rawKind = st.kind?.trim() ?? ''
      const rawName = st.name?.trim() ?? ''
      const name = rawName || rawKind || 'step'
      const kind = rawName && rawKind ? rawKind : ''
      const errorMessage = st.errorMessage?.trim() || null
      if (st.hasError) errorCount++
      steps.push({
        id: `${res.id}:${st.id}`,
        resultID: res.id,
        step: st,
        name,
        kind,
        durationText: st.duration !== null ? formatDuration(st.duration) : '',
        hasError: st.hasError,
        errorMessage,
        repeatLabel,
      })
    }
  }
  return { steps, errorCount }
}

function collectCaseTraceRefs(
  results: readonly EvalResult[]
): EvalCompareTraceRef[] {
  const out: EvalCompareTraceRef[] = []
  const hasRepeats = results.length > 1
  for (let idx = 0; idx < results.length; idx++) {
    const res = results[idx]!
    const ref = atomicTraceRef(res)
    if (!ref) continue
    out.push({
      resultID: res.id,
      qualifier: hasRepeats ? `#${(res.repeatIndex ?? idx) + 1}` : null,
      traceID: ref.traceID,
      spanID: ref.spanID,
    })
  }
  return out
}

export function compareCaseRowID(caseID: string): string {
  return `case:${encodeURIComponent(caseID)}`
}

export function compareRunRowID(caseID: string, runID: string): string {
  return `run:${encodeURIComponent(caseID)}:${encodeURIComponent(runID)}`
}

export function compareLoopPrefix(
  caseID: string,
  runID: string,
  resultID: string
): string {
  return `${compareRunRowID(caseID, runID)}:res:${encodeURIComponent(resultID)}:loop`
}

export function compareStepRowID(
  caseID: string,
  runID: string,
  resultID: string,
  stepID: string
): string {
  return `${compareRunRowID(caseID, runID)}:res:${encodeURIComponent(resultID)}:step:${encodeURIComponent(stepID)}`
}

function numericCellScore(cell: EvalGraderCell): number | null {
  if (cell.valueText !== '' && isFiniteEvalNumber(cell.sortScore)) {
    return cell.sortScore
  }
  if (cell.dot === 'pass') return 1
  if (cell.dot === 'fail') return 0
  return null
}

function isEntryRegressed(
  baseEntry: EvalCompareCaseEntry,
  targetEntry: EvalCompareCaseEntry
): boolean {
  if (baseEntry.outcome === 'pass' && targetEntry.outcome !== 'pass') {
    return true
  }
  if (baseEntry.outcome !== 'fail' && targetEntry.outcome === 'fail') {
    return true
  }
  const baseScore = numericCellScore(baseEntry.primaryCell)
  const targetScore = numericCellScore(targetEntry.primaryCell)
  if (
    baseScore !== null &&
    targetScore !== null &&
    targetScore < baseScore - 1e-9
  ) {
    return true
  }
  return false
}

function isGraderCellRegressed(
  baseCell: EvalGraderCell,
  candCell: EvalGraderCell,
  baseEntry: EvalCompareCaseEntry,
  candEntry: EvalCompareCaseEntry,
  isPrimary: boolean
): boolean {
  if (isPrimary && isEntryRegressed(baseEntry, candEntry)) return true
  if (baseCell.dot === 'pass' && candCell.dot !== 'pass') {
    return true
  }
  if (baseCell.dot !== 'fail' && candCell.dot === 'fail') {
    return true
  }
  const bScore = numericCellScore(baseCell)
  const cScore = numericCellScore(candCell)
  return bScore !== null && cScore !== null && cScore < bScore - 0.005
}

function buildCaseEntry(
  run: EvalRunDetail,
  tc: EvalCase,
  graders: readonly string[],
  primaryGraderName: string | null,
  primaryHasPassRule: boolean,
  passRuleByGrader: ReadonlyMap<string, boolean>,
  baseEntry: EvalCompareCaseEntry | null
): EvalCompareCaseEntry {
  const graderCells = new Map<string, EvalGraderCell>()
  const graderExplanations = new Map<string, string | null>()
  const graderDeltas = new Map<string, EvalDeltaBadge | null>()

  for (const graderName of graders) {
    const isPrimary = graderName === primaryGraderName
    const cell = computeCaseGraderCell(
      tc,
      graderName,
      isPrimary,
      passRuleByGrader.get(graderName) ?? false
    )
    graderCells.set(graderName, cell)
    graderExplanations.set(graderName, extractGraderExplanation(tc, graderName))

    if (baseEntry) {
      const baseCell = baseEntry.graderCells.get(graderName)
      const baseNum = baseCell ? numericCellScore(baseCell) : null
      const targetNum = numericCellScore(cell)
      graderDeltas.set(graderName, formatScoreDelta(baseNum, targetNum))
    } else {
      graderDeltas.set(graderName, null)
    }
  }

  const primaryCell =
    primaryGraderName !== null
      ? (graderCells.get(primaryGraderName) ?? {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      : {
          dot: 'none' as const,
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        }

  const primaryDelta = baseEntry
    ? formatScoreDelta(
        numericCellScore(baseEntry.primaryCell),
        numericCellScore(primaryCell)
      )
    : null

  const outcome = caseOutcomeDot(tc, primaryGraderName, primaryHasPassRule)
  const { steps, errorCount } = collectCaseSteps(tc)
  const stepCount = tc.results.reduce(
    (sum, res) => sum + resultStepCount(res),
    0
  )
  const duration = sumBigIntField(tc.results, r => r.duration)
  const totalTokens = sumBigIntField(tc.results, r => r.totalTokens)
  const inputTokens = sumBigIntField(tc.results, r => r.inputTokens)
  const outputTokens = sumBigIntField(tc.results, r => r.outputTokens)
  const costData = sumCaseCostWithCurrency(tc.results)
  const costCurrency = costData.currency ?? run.costCurrency
  const traceRefs = collectCaseTraceRefs(tc.results)
  const primaryTraceRef = traceRefs[0] ?? null

  return {
    runID: run.id,
    evalCase: tc,
    outcome,
    primaryCell,
    primaryDelta,
    graderCells,
    graderExplanations,
    graderDeltas,
    errorMessages: collectCaseErrors(tc),
    outputs: collectCaseOutputs(tc),
    stepCount,
    steps,
    stepErrorCount: errorCount,
    duration,
    durationText: duration !== null ? formatDuration(duration) : '',
    toolCallCount: tc.toolCallCount,
    hasToolError: tc.hasToolError,
    totalTokens,
    inputTokens,
    outputTokens,
    totalTokensText: formatTokenBreakdown(
      totalTokens,
      inputTokens,
      outputTokens
    ),
    cost: costData.cost,
    costCurrency,
    costText: formatSingleCost(costData.cost, costCurrency),
    traceRefs,
    traceID: primaryTraceRef?.traceID ?? null,
    spanID: primaryTraceRef?.spanID ?? null,
  }
}

export function compareCaseKey(
  tc: Pick<EvalCase, 'id' | 'sourceCaseID'>
): string {
  return tc.sourceCaseID?.trim() || tc.id
}

export function buildEvalComparison(
  baseRun: EvalRunDetail,
  targetRuns: readonly EvalRunDetail[]
): EvalCompareModel {
  const runs = [baseRun, ...targetRuns]
  const graders = collectOrderedGraders(runs)
  const primaryGraderName = graders[0] ?? null
  const currencyMode = resolveCompareCurrencyMode(runs)

  const passRuleMapByRun = new Map<string, Map<string, boolean>>()
  for (const run of runs) {
    const map = new Map<string, boolean>()
    for (const name of graders) {
      map.set(
        name,
        graderHasPassRule(run.cases, name, name === primaryGraderName)
      )
    }
    passRuleMapByRun.set(run.id, map)
  }

  const caseMapByRun = new Map<string, Map<string, EvalCase>>()
  for (const run of runs) {
    const map = new Map<string, EvalCase>()
    for (const tc of run.cases) {
      const key = compareCaseKey(tc)
      if (!map.has(key)) map.set(key, tc)
    }
    caseMapByRun.set(run.id, map)
  }

  const orderedCaseKeys: string[] = []
  const seenCaseKeys = new Set<string>()
  for (const run of runs) {
    for (const tc of run.cases) {
      const key = compareCaseKey(tc)
      if (!seenCaseKeys.has(key)) {
        seenCaseKeys.add(key)
        orderedCaseKeys.push(key)
      }
    }
  }

  const rows: EvalCompareRow[] = []
  const regressedCaseIDs: string[] = []

  for (let idx = 0; idx < orderedCaseKeys.length; idx++) {
    const compareKey = orderedCaseKeys[idx]
    let representative: EvalCase | null = null
    for (const run of runs) {
      const found = caseMapByRun.get(run.id)?.get(compareKey)
      if (found) {
        representative = found
        break
      }
    }
    if (!representative) continue

    const caseID = representative.id
    const entriesByRunID = new Map<string, EvalCompareCaseEntry>()
    const baseCase = caseMapByRun.get(baseRun.id)?.get(compareKey)
    let baseEntry: EvalCompareCaseEntry | null = null
    if (baseCase) {
      const baseRules = passRuleMapByRun.get(baseRun.id)!
      baseEntry = buildCaseEntry(
        baseRun,
        baseCase,
        graders,
        primaryGraderName,
        primaryGraderName !== null &&
          (baseRules.get(primaryGraderName) ?? false),
        baseRules,
        null
      )
      entriesByRunID.set(baseRun.id, baseEntry)
    }

    const regressedRunIDs: string[] = []
    for (const targetRun of targetRuns) {
      const targetCase = caseMapByRun.get(targetRun.id)?.get(compareKey)
      if (!targetCase) continue
      const targetRules = passRuleMapByRun.get(targetRun.id)!
      const entry = buildCaseEntry(
        targetRun,
        targetCase,
        graders,
        primaryGraderName,
        primaryGraderName !== null &&
          (targetRules.get(primaryGraderName) ?? false),
        targetRules,
        baseEntry
      )
      entriesByRunID.set(targetRun.id, entry)
      if (baseEntry && isEntryRegressed(baseEntry, entry)) {
        regressedRunIDs.push(targetRun.id)
      }
    }

    const hasRegression = regressedRunIDs.length > 0
    if (hasRegression) regressedCaseIDs.push(caseID)

    rows.push({
      caseID,
      compareKey,
      name: caseDisplayName(representative, idx),
      sourceCaseID: representative.sourceCaseID,
      ordinal: representative.ordinal ?? idx,
      input: isPresentAttributeValue(representative.input)
        ? representative.input
        : null,
      target: isPresentAttributeValue(representative.target)
        ? representative.target
        : null,
      metadata: isPresentAttributeValue(representative.metadata)
        ? representative.metadata
        : null,
      entriesByRunID,
      hasRegression,
      regressedRunIDs,
    })
  }

  const totalsByRunID = new Map<string, EvalCompareRunTotals>()
  const baseTotals = computeEvalRunFooterTotals(baseRun, currencyMode)
  const basePrimaryCell: EvalGraderCell =
    primaryGraderName !== null
      ? (baseTotals.graderCells[`grader:${primaryGraderName}`] ?? {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      : {
          dot: 'none',
          valueText: '',
          qualifier: '',
          sortRank: null,
          sortScore: null,
        }

  totalsByRunID.set(baseRun.id, {
    runID: baseRun.id,
    primaryCell: basePrimaryCell,
    primaryDelta: null,
    durationText: baseTotals.durationText,
    toolsCell: baseTotals.toolsCell,
    tokensText: baseTotals.tokensText,
    costText: baseTotals.costText,
  })

  for (const targetRun of targetRuns) {
    const tTotals = computeEvalRunFooterTotals(targetRun, currencyMode)
    const tPrimaryCell: EvalGraderCell =
      primaryGraderName !== null
        ? (tTotals.graderCells[`grader:${primaryGraderName}`] ?? {
            dot: 'none',
            valueText: '',
            qualifier: '',
            sortRank: null,
            sortScore: null,
          })
        : {
            dot: 'none',
            valueText: '',
            qualifier: '',
            sortRank: null,
            sortScore: null,
          }
    totalsByRunID.set(targetRun.id, {
      runID: targetRun.id,
      primaryCell: tPrimaryCell,
      primaryDelta: formatScoreDelta(
        basePrimaryCell.sortScore,
        tPrimaryCell.sortScore
      ),
      durationText: tTotals.durationText,
      toolsCell: tTotals.toolsCell,
      tokensText: tTotals.tokensText,
      costText: tTotals.costText,
    })
  }

  return {
    baseRun,
    targetRuns,
    runs,
    graders,
    primaryGraderName,
    currencyMode,
    passRuleByRunID: passRuleMapByRun,
    rows,
    regressedCaseIDs,
    totalsByRunID,
    totalCases: rows.length,
  }
}

export function defaultCompareSort(): EvalCompareSort {
  return { key: 'regression', direction: 'asc' }
}

export function defaultEvalCompareTreeSort(
  model: EvalCompareModel
): EvalCompareSort {
  if (model.primaryGraderName) {
    return { key: `grader:${model.primaryGraderName}`, direction: 'asc' }
  }
  return { key: 'name', direction: 'asc' }
}

function compareGraderCells(
  left: EvalGraderCell | undefined,
  right: EvalGraderCell | undefined,
  mult: number
): number {
  const ls = left?.sortScore ?? null
  const lr = left?.sortRank ?? null
  const rs = right?.sortScore ?? null
  const rr = right?.sortRank ?? null
  if (lr === null && rr === null) return 0
  if (lr === null) return 1
  if (rr === null) return -1
  if (lr !== rr) return (lr - rr) * mult
  if (ls !== null && rs !== null && ls !== rs) return (ls - rs) * mult
  return 0
}

export function sortCompareRows(
  rows: readonly EvalCompareRow[],
  baseRunID: string,
  sort: EvalCompareSort
): EvalCompareRow[] {
  const mult = sort.direction === 'desc' ? -1 : 1
  const out = [...rows]
  out.sort((left, right) => {
    if (sort.key === 'name') {
      const cmp =
        left.name.localeCompare(right.name, undefined, { numeric: true }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('run:')) {
      const runID = sort.key.slice(4)
      const le = left.entriesByRunID.get(runID)
      const re = right.entriesByRunID.get(runID)
      if (!le && !re) return left.ordinal - right.ordinal
      if (!le) return 1
      if (!re) return -1
      const cmp = compareGraderCells(le.primaryCell, re.primaryCell, mult)
      if (cmp !== 0) return cmp
      return left.ordinal - right.ordinal
    }

    if (left.hasRegression !== right.hasRegression) {
      return (left.hasRegression ? -1 : 1) * mult
    }
    const lb = left.entriesByRunID.get(baseRunID)
    const rb = right.entriesByRunID.get(baseRunID)
    const cmp = compareGraderCells(lb?.primaryCell, rb?.primaryCell, 1)
    if (cmp !== 0) return cmp
    return left.ordinal - right.ordinal
  })
  return out
}

function formatSignedScoreDelta(diff: number): string {
  if (!Number.isFinite(diff)) return ''
  if (Math.abs(diff) < 0.005) return '0.00'
  return diff > 0
    ? `+${formatEvalScore(diff)}`
    : `-${formatEvalScore(Math.abs(diff))}`
}

export function computeCompareCaseGraderCell(
  row: EvalCompareRow,
  graderName: string,
  model: EvalCompareModel
): EvalCompareCaseGraderCell {
  const isPrimary = graderName === model.primaryGraderName
  const present: {
    readonly run: EvalRunDetail
    readonly entry: EvalCompareCaseEntry
    readonly cell: EvalGraderCell
  }[] = []
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    const cell = entry.graderCells.get(graderName)
    if (!cell || (!cell.valueText && !cell.qualifier)) continue
    present.push({ run, entry, cell })
  }

  if (present.length === 0) return EMPTY_COMPARE_GRADER_CELL
  if (present.length === 1) {
    const only = present[0].cell
    if (!only.valueText && !only.qualifier) return EMPTY_COMPARE_GRADER_CELL
    return {
      ...only,
      status: 'unchanged',
      deltaValue: null,
    }
  }

  if (model.runs.length === 2 && present.length === 2) {
    const baseItem = present[0]
    const candItem = present[1]
    const bCell = baseItem.cell
    const cCell = candItem.cell
    if (
      !bCell.valueText &&
      !bCell.qualifier &&
      !cCell.valueText &&
      !cCell.qualifier
    ) {
      return EMPTY_COMPARE_GRADER_CELL
    }

    const hasNumeric =
      bCell.valueText !== '' &&
      cCell.valueText !== '' &&
      bCell.sortScore !== null &&
      cCell.sortScore !== null
    const bScore = numericCellScore(bCell)
    const cScore = numericCellScore(cCell)
    const diff = bScore !== null && cScore !== null ? cScore - bScore : null

    const regressed = isGraderCellRegressed(
      bCell,
      cCell,
      baseItem.entry,
      candItem.entry,
      isPrimary
    )
    const improved =
      !regressed &&
      ((diff !== null && diff > 0.005) ||
        (bCell.dot === 'fail' && cCell.dot !== 'fail') ||
        (bCell.dot === 'warn' && cCell.dot === 'pass'))

    if (regressed) {
      return {
        dot: 'fail',
        valueText:
          hasNumeric && diff !== null ? formatSignedScoreDelta(diff) : '',
        qualifier: '(Regressed)',
        sortRank: 0,
        sortScore: diff ?? -1,
        status: 'regressed',
        deltaValue: diff,
      }
    }
    if (improved) {
      return {
        dot: 'pass',
        valueText:
          hasNumeric && diff !== null ? formatSignedScoreDelta(diff) : '',
        qualifier: '(Improved)',
        sortRank: 1,
        sortScore: diff ?? 1,
        status: 'improved',
        deltaValue: diff,
      }
    }

    const sameVal = hasNumeric ? '0.00' : ''
    if (bCell.dot === 'pass' && cCell.dot === 'pass') {
      return {
        dot: 'pass',
        valueText: sameVal,
        qualifier: '(Both pass)',
        sortRank: 2,
        sortScore: 0,
        status: 'unchanged',
        deltaValue: 0,
      }
    }
    if (bCell.dot === 'fail' && cCell.dot === 'fail') {
      return {
        dot: 'fail',
        valueText: sameVal,
        qualifier: '(Both fail)',
        sortRank: 2,
        sortScore: 0,
        status: 'unchanged',
        deltaValue: 0,
      }
    }
    return {
      dot: bCell.dot === 'none' && cCell.dot === 'none' ? 'none' : 'warn',
      valueText: sameVal,
      qualifier: '(Same)',
      sortRank: 2,
      sortScore: 0,
      status: 'unchanged',
      deltaValue: 0,
    }
  }

  const numericScores: number[] = []
  let passCount = 0
  let failCount = 0
  let anyPassRule = false
  let hasAnyContent = false

  for (const item of present) {
    if (item.cell.valueText || item.cell.qualifier) hasAnyContent = true
    if (item.cell.valueText !== '' && isFiniteEvalNumber(item.cell.sortScore)) {
      numericScores.push(item.cell.sortScore)
    }
    if (item.cell.dot === 'pass') passCount++
    if (item.cell.dot === 'fail') failCount++
    if (
      item.cell.dot === 'pass' ||
      item.cell.dot === 'fail' ||
      item.cell.qualifier.includes('pass') ||
      item.cell.qualifier.includes('Pass') ||
      item.cell.qualifier.includes('Fail')
    ) {
      anyPassRule = true
    }
  }

  if (!hasAnyContent) return EMPTY_COMPARE_GRADER_CELL

  const count = present.length
  const allNumeric = numericScores.length === count
  const minS = numericScores.length > 0 ? Math.min(...numericScores) : null
  const maxS = numericScores.length > 0 ? Math.max(...numericScores) : null
  const scoresEqual =
    allNumeric && minS !== null && maxS !== null && maxS - minS < 0.005

  if (
    !anyPassRule &&
    scoresEqual &&
    maxS !== null &&
    passCount === 0 &&
    failCount === 0
  ) {
    return {
      dot: present.some(item => item.cell.dot === 'warn') ? 'warn' : 'none',
      valueText: formatEvalScore(maxS),
      qualifier: '(Same)',
      sortRank: 2,
      sortScore: 0,
      status: 'unchanged',
      deltaValue: 0,
    }
  }

  const baseItem =
    present.find(item => item.run.id === model.baseRun.id) ?? null
  const candidates = baseItem
    ? present.filter(item => item.run.id !== model.baseRun.id)
    : []
  const regressedAny =
    baseItem !== null &&
    candidates.some(item =>
      isGraderCellRegressed(
        baseItem.cell,
        item.cell,
        baseItem.entry,
        item.entry,
        isPrimary
      )
    )
  const improvedAny =
    baseItem !== null &&
    !regressedAny &&
    candidates.some(item => {
      const bScore = numericCellScore(baseItem.cell)
      const cScore = numericCellScore(item.cell)
      return (
        (bScore !== null && cScore !== null && cScore > bScore + 0.005) ||
        (baseItem.cell.dot === 'fail' && item.cell.dot !== 'fail') ||
        (baseItem.cell.dot === 'warn' && item.cell.dot === 'pass')
      )
    })
  const baseNum = baseItem ? numericCellScore(baseItem.cell) : null
  const candidateDeltas: number[] = []
  if (baseNum !== null) {
    for (const cand of candidates) {
      const cNum = numericCellScore(cand.cell)
      if (cNum !== null) {
        candidateDeltas.push(cNum - baseNum)
      }
    }
  }
  const delta =
    candidateDeltas.length === 0
      ? null
      : regressedAny
        ? Math.min(...candidateDeltas)
        : Math.max(...candidateDeltas)
  const status: EvalCompareCaseStatus = regressedAny
    ? 'regressed'
    : improvedAny
      ? 'improved'
      : 'unchanged'

  if (anyPassRule) {
    const dot: EvalSemanticDot =
      passCount === count && !regressedAny
        ? 'pass'
        : regressedAny || (passCount === 0 && failCount > 0)
          ? 'fail'
          : 'warn'
    const sortRank = regressedAny
      ? 0
      : passCount === count
        ? 2
        : passCount === 0 && failCount > 0
          ? 0
          : 1
    return {
      dot,
      valueText: `[${passCount}/${count} pass]`,
      qualifier: '',
      sortRank,
      sortScore:
        delta ?? (regressedAny ? -1 : improvedAny ? 1 : passCount / count),
      status,
      deltaValue: delta,
    }
  }

  return {
    dot: regressedAny ? 'fail' : improvedAny ? 'pass' : 'none',
    valueText:
      minS !== null && maxS !== null
        ? `${formatEvalScore(minS)} to ${formatEvalScore(maxS)}`
        : '',
    qualifier: '',
    sortRank: regressedAny ? 0 : 1,
    sortScore: delta ?? (regressedAny ? -1 : improvedAny ? 1 : 0),
    status,
    deltaValue: delta,
  }
}

export function compareCaseOutcomeCategory(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalCompareOutcomeCategory | null {
  const status = compareCaseStatus(row, model)
  if (status === 'regressed') return 'regressed'
  if (status === 'improved') return 'improved'

  const entries: EvalCompareCaseEntry[] = []
  for (const run of model.runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (entry) entries.push(entry)
  }
  if (entries.length < 2) return null

  let allPass = true
  let allFail = true
  for (const entry of entries) {
    const dot =
      model.primaryGraderName !== null ? entry.primaryCell.dot : entry.outcome
    if (dot !== 'pass') allPass = false
    if (dot !== 'fail') allFail = false
  }
  if (allPass) return 'all_passed'
  if (allFail) return 'all_failed'
  return null
}

export function countCompareOutcomes(
  model: EvalCompareModel,
  rows: readonly EvalCompareRow[] = model.rows
): EvalCompareOutcomeCounts {
  let regressed = 0
  let improved = 0
  let all_failed = 0
  let all_passed = 0
  for (const row of rows) {
    const category = compareCaseOutcomeCategory(row, model)
    if (category === 'regressed') regressed++
    else if (category === 'improved') improved++
    else if (category === 'all_failed') all_failed++
    else if (category === 'all_passed') all_passed++
  }
  return { regressed, improved, all_failed, all_passed }
}

export function compareCaseStatus(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalCompareCaseStatus {
  if (model.primaryGraderName !== null) {
    return computeCompareCaseGraderCell(row, model.primaryGraderName, model)
      .status
  }
  if (row.hasRegression) return 'regressed'
  const baseEntry = row.entriesByRunID.get(model.baseRun.id)
  if (!baseEntry) return 'unchanged'
  for (const targetRun of model.targetRuns) {
    const entry = row.entriesByRunID.get(targetRun.id)
    if (!entry) continue
    if (
      (baseEntry.outcome === 'fail' &&
        (entry.outcome === 'pass' || entry.outcome === 'warn')) ||
      ((baseEntry.outcome === 'warn' || baseEntry.outcome === 'none') &&
        entry.outcome === 'pass')
    ) {
      return 'improved'
    }
  }
  return 'unchanged'
}

function rowMetadataMap(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[]
): Map<string, AttributeValue> {
  const merged = new Map<string, AttributeValue>()
  for (const [k, v] of extractCaseMetadataMap(row.metadata)) {
    merged.set(k, v)
  }
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    for (const [k, v] of extractCaseMetadataMap(entry.evalCase.metadata)) {
      if (!merged.has(k)) merged.set(k, v)
    }
  }
  return merged
}

export function buildEvalCompareColumnCatalog(
  model: EvalCompareModel
): EvalTreeColumnDef[] {
  const metaCounts = new Map<string, number>()
  for (const row of model.rows) {
    const meta = rowMetadataMap(row, model.runs)
    for (const key of meta.keys()) {
      metaCounts.set(key, (metaCounts.get(key) ?? 0) + 1)
    }
  }

  const metaDefs: EvalTreeColumnDef[] = [...metaCounts.entries()]
    .sort((a, b) => a[0].localeCompare(b[0], undefined, { numeric: true }))
    .map(([key, count]) => ({
      id: `meta:${key}`,
      kind: 'metadata',
      key,
      label: key,
      pickerLabel: key,
      group: 'test case metadata',
      numeric: false,
      minWidth: 96,
      defaultWidth: 124,
      count,
    }))

  const graderDefs: EvalTreeColumnDef[] = model.graders.map(name => {
    let count = 0
    for (const row of model.rows) {
      const cell = computeCompareCaseGraderCell(row, name, model)
      if (cell.valueText || cell.qualifier) count++
    }
    return {
      id: `grader:${name}`,
      kind: 'grader',
      key: name,
      label: name,
      pickerLabel: name,
      group: 'graders',
      numeric: true,
      minWidth: 100,
      defaultWidth: 114,
      count,
    }
  })

  let stepsCount = 0
  let durationCount = 0
  let toolsCount = 0
  let tokensCount = 0
  let costCount = 0
  for (const row of model.rows) {
    let hasSteps = false
    let hasDur = false
    let hasTools = false
    let hasTokens = false
    let hasCost = false
    for (const run of model.runs) {
      const entry = row.entriesByRunID.get(run.id)
      if (!entry) continue
      if (entry.stepCount > 0) hasSteps = true
      if (entry.duration !== null) hasDur = true
      if (entry.toolCallCount > 0 || entry.hasToolError) hasTools = true
      if (entry.totalTokens !== null) hasTokens = true
      if (entry.cost !== null) hasCost = true
    }
    if (hasSteps) stepsCount++
    if (hasDur) durationCount++
    if (hasTools) toolsCount++
    if (hasTokens) tokensCount++
    if (hasCost) costCount++
  }

  const runFieldDefs: EvalTreeColumnDef[] = [
    {
      id: 'steps',
      kind: 'steps',
      key: 'steps',
      label: 'Steps',
      pickerLabel: 'Steps',
      group: 'run fields',
      numeric: true,
      minWidth: 128,
      defaultWidth: 132,
      count: stepsCount,
    },
    {
      id: 'duration',
      kind: 'duration',
      key: 'duration',
      label: 'Duration',
      pickerLabel: 'Duration',
      group: 'run fields',
      numeric: true,
      minWidth: 74,
      defaultWidth: 82,
      count: durationCount,
    },
    {
      id: 'tools',
      kind: 'tools',
      key: 'tools',
      label: 'Tool calls',
      pickerLabel: 'Tool calls',
      group: 'run fields',
      numeric: true,
      minWidth: 76,
      defaultWidth: 82,
      count: toolsCount,
    },
    {
      id: 'tokens',
      kind: 'tokens',
      key: 'tokens',
      label: 'Tokens',
      pickerLabel: 'Tokens',
      group: 'run fields',
      numeric: true,
      minWidth: 64,
      defaultWidth: 72,
      count: tokensCount,
    },
    {
      id: 'cost',
      kind: 'cost',
      key: 'cost',
      label: costColumnHeaderLabel(model.currencyMode),
      pickerLabel: 'Cost',
      group: 'run fields',
      numeric: true,
      minWidth: 72,
      defaultWidth: 80,
      count: costCount,
    },
  ]

  return [...metaDefs, ...graderDefs, ...runFieldDefs]
}

export function compareColumnOptionsForPicker(
  catalog: readonly EvalTreeColumnDef[]
): TableColumnOption[] {
  const orderedGroups: EvalTreeColumnDef['group'][] = [
    'graders',
    'run fields',
    'test case metadata',
  ]
  const options: TableColumnOption[] = []
  for (const group of orderedGroups) {
    for (const col of catalog) {
      if (col.group !== group) continue
      options.push({
        id: col.id,
        label: col.pickerLabel,
        accessibleLabel: `${col.group}: ${col.pickerLabel}`,
        group: col.group,
        count: col.count,
        countTitle: `${col.count} ${col.count === 1 ? 'test case' : 'test cases'}`,
      })
    }
  }
  return options
}

function compareMetricNullableNumber(
  left: number | null,
  right: number | null,
  mult: number
): number | null {
  const l = isFiniteEvalNumber(left) ? left : null
  const r = isFiniteEvalNumber(right) ? right : null
  if (l === null && r === null) return 0
  if (l === null) return 1
  if (r === null) return -1
  if (l === r) return 0
  return (l < r ? -1 : 1) * mult
}

function comparableEntryCostDiff(
  baseEntry: EvalCompareCaseEntry | undefined,
  targetEntry: EvalCompareCaseEntry | undefined,
  baseRunCurrency: string | null,
  targetRunCurrency: string | null,
  currencyMode: EvalCurrencyMode
): number | null {
  if (currencyMode.kind === 'mixed') return null
  if (!baseEntry || !targetEntry) return null
  if (
    !isFiniteEvalNumber(baseEntry.cost) ||
    !isFiniteEvalNumber(targetEntry.cost)
  ) {
    return null
  }
  const bCurr =
    (baseEntry.costCurrency ?? baseRunCurrency)?.trim().toUpperCase() || null
  const tCurr =
    (targetEntry.costCurrency ?? targetRunCurrency)?.trim().toUpperCase() ||
    null
  if (bCurr && tCurr && bCurr !== tCurr) return null
  const diff = targetEntry.cost - baseEntry.cost
  return Number.isFinite(diff) ? diff : null
}

function compareMetricNullableBigInt(
  left: bigint | null,
  right: bigint | null,
  mult: number
): number | null {
  if (left === null && right === null) return 0
  if (left === null) return 1
  if (right === null) return -1
  if (left === right) return 0
  return (left < right ? -1 : 1) * mult
}

function maxPresentBigInt(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[],
  pick: (entry: EvalCompareCaseEntry) => bigint | null
): bigint | null {
  let max: bigint | null = null
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    const value = pick(entry)
    if (value !== null && (max === null || value > max)) {
      max = value
    }
  }
  return max
}

function maxPresentToolCount(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[]
): number | null {
  let anyTools = false
  let max = 0
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry) continue
    if (entry.toolCallCount > 0 || entry.hasToolError) anyTools = true
    if (entry.toolCallCount > max) max = entry.toolCallCount
  }
  return anyTools ? max : null
}

function maxComparableCost(
  row: EvalCompareRow,
  runs: readonly EvalRunDetail[],
  currencyMode: EvalCurrencyMode
): number | null {
  if (currencyMode.kind === 'mixed') return null
  let expectedCurrency: string | null = null
  let max: number | null = null
  for (const run of runs) {
    const entry = row.entriesByRunID.get(run.id)
    if (!entry || !isFiniteEvalNumber(entry.cost)) continue
    const curr =
      (entry.costCurrency ?? run.costCurrency)?.trim().toUpperCase() || null
    if (curr) {
      if (expectedCurrency && expectedCurrency !== curr) return null
      expectedCurrency = curr
    }
    if (max === null || entry.cost > max) max = entry.cost
  }
  return max
}

export function sortEvalCompareTreeCases(
  rows: readonly EvalCompareRow[],
  sort: EvalCompareSort,
  model: EvalCompareModel
): EvalCompareRow[] {
  const mult = sort.direction === 'desc' ? -1 : 1
  const twoRuns = model.runs.length === 2
  const baseID = model.baseRun.id
  const lastID = model.runs[model.runs.length - 1]?.id ?? baseID
  const out = [...rows]

  out.sort((left, right) => {
    if (sort.key === 'name') {
      const cmp =
        left.name.localeCompare(right.name, undefined, { numeric: true }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('meta:')) {
      const mk = sort.key.slice(5)
      const lv = rowMetadataMap(left, model.runs).get(mk)
      const rv = rowMetadataMap(right, model.runs).get(mk)
      if (lv === undefined && rv === undefined)
        return left.ordinal - right.ordinal
      if (lv === undefined) return 1
      if (rv === undefined) return -1
      const cmp =
        tableValuePreview(lv).localeCompare(tableValuePreview(rv), undefined, {
          numeric: true,
        }) * mult
      return cmp || left.ordinal - right.ordinal
    }

    if (sort.key.startsWith('grader:')) {
      const gk = sort.key.slice(7)
      const lc = computeCompareCaseGraderCell(left, gk, model)
      const rc = computeCompareCaseGraderCell(right, gk, model)
      if (lc.sortRank === null && rc.sortRank === null) {
        return left.ordinal - right.ordinal
      }
      if (lc.sortRank === null) return 1
      if (rc.sortRank === null) return -1
      const rankDiff = (lc.sortRank - rc.sortRank) * mult
      if (rankDiff !== 0) return rankDiff
      const ld = lc.deltaValue ?? lc.sortScore ?? 0
      const rd = rc.deltaValue ?? rc.sortScore ?? 0
      if (lc.status === 'improved' && ld !== rd) {
        return (rd - ld) * mult
      }
      if (ld !== rd) {
        return (ld - rd) * mult
      }
      return left.ordinal - right.ordinal
    }

    if (sort.key === 'steps') {
      const rowMaxSteps = (r: EvalCompareRow): number | null => {
        let max = 0
        for (const run of model.runs) {
          const entry = r.entriesByRunID.get(run.id)
          if (entry && entry.stepCount > max) max = entry.stepCount
        }
        return max > 0 ? max : null
      }
      const cmp = compareMetricNullableNumber(
        rowMaxSteps(left),
        rowMaxSteps(right),
        mult
      )
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'duration') {
      const lMetric = twoRuns
        ? (() => {
            const lb = left.entriesByRunID.get(baseID)?.duration ?? null
            const lc = left.entriesByRunID.get(lastID)?.duration ?? null
            return lb !== null && lc !== null ? lc - lb : null
          })()
        : maxPresentBigInt(left, model.runs, e => e.duration)
      const rMetric = twoRuns
        ? (() => {
            const rb = right.entriesByRunID.get(baseID)?.duration ?? null
            const rc = right.entriesByRunID.get(lastID)?.duration ?? null
            return rb !== null && rc !== null ? rc - rb : null
          })()
        : maxPresentBigInt(right, model.runs, e => e.duration)
      const cmp = compareMetricNullableBigInt(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'tools') {
      const lMetric = twoRuns
        ? (() => {
            const lb = left.entriesByRunID.get(baseID)
            const lc = left.entriesByRunID.get(lastID)
            return lb && lc ? lc.toolCallCount - lb.toolCallCount : null
          })()
        : maxPresentToolCount(left, model.runs)
      const rMetric = twoRuns
        ? (() => {
            const rb = right.entriesByRunID.get(baseID)
            const rc = right.entriesByRunID.get(lastID)
            return rb && rc ? rc.toolCallCount - rb.toolCallCount : null
          })()
        : maxPresentToolCount(right, model.runs)
      const cmp = compareMetricNullableNumber(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'tokens') {
      const lMetric = twoRuns
        ? (() => {
            const lb = left.entriesByRunID.get(baseID)?.totalTokens ?? null
            const lc = left.entriesByRunID.get(lastID)?.totalTokens ?? null
            return lb !== null && lc !== null ? lc - lb : null
          })()
        : maxPresentBigInt(left, model.runs, e => e.totalTokens)
      const rMetric = twoRuns
        ? (() => {
            const rb = right.entriesByRunID.get(baseID)?.totalTokens ?? null
            const rc = right.entriesByRunID.get(lastID)?.totalTokens ?? null
            return rb !== null && rc !== null ? rc - rb : null
          })()
        : maxPresentBigInt(right, model.runs, e => e.totalTokens)
      const cmp = compareMetricNullableBigInt(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    if (sort.key === 'cost') {
      const baseCurrency = model.baseRun.costCurrency
      const lastCurrency =
        model.runs[model.runs.length - 1]?.costCurrency ?? null
      const lMetric = twoRuns
        ? comparableEntryCostDiff(
            left.entriesByRunID.get(baseID),
            left.entriesByRunID.get(lastID),
            baseCurrency,
            lastCurrency,
            model.currencyMode
          )
        : maxComparableCost(left, model.runs, model.currencyMode)
      const rMetric = twoRuns
        ? comparableEntryCostDiff(
            right.entriesByRunID.get(baseID),
            right.entriesByRunID.get(lastID),
            baseCurrency,
            lastCurrency,
            model.currencyMode
          )
        : maxComparableCost(right, model.runs, model.currencyMode)
      const cmp = compareMetricNullableNumber(lMetric, rMetric, mult)
      return (cmp ?? 0) || left.ordinal - right.ordinal
    }

    return left.ordinal - right.ordinal
  })

  return out
}

type DraftCompareTreeRow = Omit<EvalCompareTreeRow, 'tree'> & {
  readonly directChildCount: number
}

function caseTreeNodeDot(
  row: EvalCompareRow,
  model: EvalCompareModel
): EvalSemanticDot {
  if (model.primaryGraderName !== null) {
    return computeCompareCaseGraderCell(row, model.primaryGraderName, model).dot
  }
  if (row.hasRegression) return 'fail'
  const baseOutcome = row.entriesByRunID.get(model.baseRun.id)?.outcome
  if (baseOutcome && baseOutcome !== 'none') return baseOutcome
  return 'none'
}

const EMPTY_COMPARE_LOOP_SET: ReadonlySet<string> = new Set()

function buildCompareStepDraftRow(
  step: EvalStep,
  caseID: string,
  run: EvalRunDetail,
  resultID: string,
  repeatLabel: string | null,
  depth: number,
  currencyMode: EvalCurrencyMode
): DraftCompareTreeRow {
  const rawKind = step.kind?.trim() ?? ''
  const isTool = rawKind.toLowerCase() === 'tool'
  const rawName = step.name?.trim() ?? ''
  const name = rawName || rawKind || 'step'
  const kind = rawName && rawKind ? rawKind : ''
  const stepKindText =
    repeatLabel && kind ? `${repeatLabel} · ${kind}` : kind || repeatLabel || ''
  const stepCost = formatEvalCost(
    step.cost,
    step.costCurrency ?? run.costCurrency,
    currencyMode
  )
  const failed = isEvalStepFailed(step)
  return {
    id: compareStepRowID(caseID, run.id, resultID, step.id),
    kind: 'step',
    caseID,
    runID: run.id,
    resultID,
    stepID: step.id,
    loop: null,
    tooltip: null,
    qualifier: '',
    qualifierTone: 'default',
    depth,
    label: name,
    modelLabel: null,
    isBase: false,
    stepKind: stepKindText,
    dot: failed ? 'fail' : 'none',
    customDotColor: undefined,
    hasError: failed,
    toggleKey: null,
    subtreeCollapsed: false,
    directChildCount: 0,
    graderCells: new Map(),
    metaCells: new Map(),
    stepsCell: EMPTY_TEXT_CELL,
    stepsBar: null,
    durationCell: {
      text:
        step.duration !== null ? formatEvalCompactDuration(step.duration) : '',
      hasError: false,
      subtle: true,
    },
    toolsCell: isTool
      ? {
          text: '1',
          hasError: false,
          subtle: true,
        }
      : EMPTY_TEXT_CELL,
    tokensCell: {
      text: formatEvalTokens(step.totalTokens),
      hasError: false,
      subtle: true,
    },
    costCell: {
      text: stepCost,
      hasError: false,
      subtle: true,
    },
  }
}

export function buildEvalCompareTreeRows(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[],
  collapsedCaseKeys: ReadonlySet<string>,
  expandedStepRunKeys: ReadonlySet<string>,
  runColors: ReadonlyMap<string, string>,
  theme: string = '',
  expandedLoopKeys: ReadonlySet<string> = EMPTY_COMPARE_LOOP_SET
): EvalCompareTreeRow[] {
  const drafts: DraftCompareTreeRow[] = []
  const displayNames = evalRunDisplayNames(model.runs)
  const twoRuns = model.runs.length === 2
  const baseRun = model.runs[0]
  const candRun = twoRuns ? model.runs[1] : null

  for (const row of visibleCases) {
    const caseKey = compareCaseRowID(row.caseID)
    const presentRuns = model.runs.filter(run => row.entriesByRunID.has(run.id))
    const directChildCount = presentRuns.length
    const isCollapsed = directChildCount > 0 && collapsedCaseKeys.has(caseKey)

    const graderCells = new Map<string, EvalGraderCell>()
    for (const graderName of model.graders) {
      graderCells.set(
        `grader:${graderName}`,
        computeCompareCaseGraderCell(row, graderName, model)
      )
    }

    const metaCells = new Map<string, EvalTextCell>()
    for (const [key, val] of rowMetadataMap(row, model.runs).entries()) {
      metaCells.set(`meta:${key}`, {
        text: tableValuePreview(val),
        hasError: false,
        subtle: true,
      })
    }

    const baseEntry = baseRun ? row.entriesByRunID.get(baseRun.id) : undefined
    const candEntry = candRun ? row.entriesByRunID.get(candRun.id) : undefined
    const paired = twoRuns && baseEntry !== undefined && candEntry !== undefined

    const stepCounts = presentRuns.map(
      run => row.entriesByRunID.get(run.id)!.stepCount
    )
    const maxCaseSteps = Math.max(1, ...stepCounts)

    const durBadge = paired
      ? formatDurationDelta(baseEntry.duration, candEntry.duration)
      : null
    const toolsBadge =
      paired &&
      (baseEntry.toolCallCount > 0 ||
        baseEntry.hasToolError ||
        candEntry.toolCallCount > 0 ||
        candEntry.hasToolError)
        ? formatCountDelta(baseEntry.toolCallCount, candEntry.toolCallCount)
        : null
    const multiRunToolsText = !twoRuns
      ? (() => {
          const anyTools = presentRuns.some(run => {
            const entry = row.entriesByRunID.get(run.id)!
            return entry.toolCallCount > 0 || entry.hasToolError
          })
          if (!anyTools) return ''
          return formatStepRangeCell(
            presentRuns.map(
              run => row.entriesByRunID.get(run.id)!.toolCallCount
            )
          )
        })()
      : ''
    const tokensBadge = paired
      ? formatTokenDelta(baseEntry.totalTokens, candEntry.totalTokens)
      : null
    const costBadge = paired
      ? formatCostDelta(
          baseEntry.cost,
          baseEntry.costCurrency ?? baseRun.costCurrency,
          candEntry.cost,
          candEntry.costCurrency ?? candRun?.costCurrency ?? null,
          model.currencyMode
        )
      : null

    const caseDot = caseTreeNodeDot(row, model)
    drafts.push({
      id: caseKey,
      kind: 'case',
      caseID: row.caseID,
      runID: null,
      resultID: null,
      stepID: null,
      loop: null,
      tooltip: null,
      qualifier: '',
      qualifierTone: 'default',
      depth: 0,
      label: row.name,
      modelLabel: null,
      isBase: false,
      stepKind: '',
      dot: caseDot,
      customDotColor: undefined,
      hasError: caseDot === 'fail',
      toggleKey: directChildCount > 0 ? caseKey : null,
      subtreeCollapsed: isCollapsed,
      directChildCount,
      graderCells,
      metaCells,
      stepsCell: {
        text: formatStepRangeCell(stepCounts),
        hasError: false,
        subtle: true,
      },
      stepsBar: null,
      durationCell: durBadge
        ? { text: durBadge.text, hasError: false, subtle: false }
        : EMPTY_TEXT_CELL,
      toolsCell: toolsBadge
        ? { text: toolsBadge.text, hasError: false, subtle: false }
        : multiRunToolsText
          ? { text: multiRunToolsText, hasError: false, subtle: true }
          : EMPTY_TEXT_CELL,
      tokensCell: tokensBadge
        ? { text: tokensBadge.text, hasError: false, subtle: false }
        : EMPTY_TEXT_CELL,
      costCell: costBadge
        ? { text: costBadge.text, hasError: false, subtle: false }
        : EMPTY_TEXT_CELL,
    })

    if (directChildCount === 0 || isCollapsed) continue

    for (const run of presentRuns) {
      const entry = row.entriesByRunID.get(run.id)!
      const runKey = compareRunRowID(row.caseID, run.id)
      const steps = entry.steps
      const stepCount = entry.stepCount
      const stepsExpanded = stepCount > 0 && expandedStepRunKeys.has(runKey)
      const runColor =
        runColors.get(run.id) ?? defaultEvalRunColor(run.id, theme)

      const runGraders = new Map<string, EvalGraderCell>()
      for (const graderName of model.graders) {
        const cell = entry.graderCells.get(graderName)
        if (cell) runGraders.set(`grader:${graderName}`, cell)
      }

      const costText = formatEvalCost(
        entry.cost,
        entry.costCurrency ?? run.costCurrency,
        model.currencyMode
      )
      const singleResultID =
        entry.evalCase.results.length === 1
          ? entry.evalCase.results[0].id
          : null

      drafts.push({
        id: runKey,
        kind: 'run',
        caseID: row.caseID,
        runID: run.id,
        resultID: singleResultID,
        stepID: null,
        loop: null,
        tooltip: null,
        qualifier: '',
        qualifierTone: 'default',
        depth: 1,
        label: displayNames.get(run.id) ?? evalRunDisplayName(run),
        modelLabel: evalRunModelQualifier(run),
        isBase: run.id === model.baseRun.id,
        stepKind: '',
        dot: 'none',
        customDotColor: runColor,
        hasError: entry.outcome === 'fail' || entry.evalCase.hasError,
        toggleKey: stepCount > 0 ? runKey : null,
        subtreeCollapsed: stepCount > 0 && !stepsExpanded,
        directChildCount: stepCount,
        graderCells: runGraders,
        metaCells: new Map(),
        stepsCell: EMPTY_TEXT_CELL,
        stepsBar:
          stepCount > 0
            ? {
                stepCount,
                maxSteps: maxCaseSteps,
                steps: steps.map(stItem => stItem.step),
                caseID: row.caseID,
                evalCaseID: entry.evalCase.id,
                resultID: singleResultID,
                runID: run.id,
              }
            : null,
        durationCell: {
          text:
            entry.duration !== null
              ? formatEvalCompactDuration(entry.duration)
              : '',
          hasError: false,
          subtle: true,
        },
        toolsCell:
          entry.toolCallCount > 0 || entry.hasToolError
            ? {
                text: String(entry.toolCallCount),
                hasError: false,
                subtle: true,
              }
            : EMPTY_TEXT_CELL,
        tokensCell: {
          text: formatEvalTokens(entry.totalTokens),
          hasError: false,
          subtle: true,
        },
        costCell: {
          text: costText,
          hasError: false,
          subtle: true,
        },
      })

      if (steps.length > 0 && stepsExpanded) {
        const hasRepeats = entry.evalCase.results.length > 1
        for (let rIdx = 0; rIdx < entry.evalCase.results.length; rIdx++) {
          const res = entry.evalCase.results[rIdx]
          const repeatLabel = hasRepeats
            ? `#${(res.repeatIndex ?? rIdx) + 1}`
            : null
          const folded = foldRetryLoops(
            res.steps,
            compareLoopPrefix(row.caseID, run.id, res.id)
          )
          for (const item of folded) {
            if (item.kind === 'loop') {
              const loopExpanded = expandedLoopKeys.has(item.loop.key)
              const isRetryLoop = item.loop.errCount > 0
              drafts.push({
                id: item.loop.key,
                kind: 'loop',
                caseID: row.caseID,
                runID: run.id,
                resultID: res.id,
                stepID: null,
                loop: item.loop,
                tooltip: item.loop.tooltip,
                qualifier: isRetryLoop
                  ? `retry loop · ${item.loop.errCount} failed`
                  : `· ${item.loop.turnCount} turns`,
                qualifierTone: isRetryLoop ? 'error' : 'default',
                depth: 2,
                label: item.loop.toolName,
                modelLabel: null,
                isBase: false,
                stepKind: repeatLabel ?? '',
                dot: isRetryLoop ? 'fail' : 'none',
                customDotColor: undefined,
                hasError: isRetryLoop,
                toggleKey: item.loop.key,
                subtreeCollapsed: !loopExpanded,
                directChildCount: item.loop.steps.length,
                graderCells: new Map(),
                metaCells: new Map(),
                stepsCell: EMPTY_TEXT_CELL,
                stepsBar: null,
                durationCell: {
                  text: formatLoopRowDuration(item.loop),
                  hasError: false,
                  subtle: true,
                },
                toolsCell:
                  item.loop.toolCallCount > 0
                    ? {
                        text: String(item.loop.toolCallCount),
                        hasError: false,
                        subtle: true,
                      }
                    : EMPTY_TEXT_CELL,
                tokensCell: {
                  text: formatLoopRowTokens(item.loop),
                  hasError: false,
                  subtle: true,
                },
                costCell: {
                  text: formatLoopRowCost(
                    item.loop,
                    res.costCurrency ?? run.costCurrency,
                    model.currencyMode
                  ),
                  hasError: false,
                  subtle: true,
                },
              })
              if (loopExpanded) {
                for (const child of item.loop.steps) {
                  drafts.push(
                    buildCompareStepDraftRow(
                      child.step,
                      row.caseID,
                      run,
                      res.id,
                      repeatLabel,
                      3,
                      model.currencyMode
                    )
                  )
                }
              }
            } else {
              drafts.push(
                buildCompareStepDraftRow(
                  item.entry.step,
                  row.caseID,
                  run,
                  res.id,
                  repeatLabel,
                  2,
                  model.currencyMode
                )
              )
            }
          }
        }
      }
    }
  }

  const connectors = buildTreeConnectorMeta(drafts)
  return drafts.map((draft, idx) => {
    const { directChildCount: _directChildCount, ...rest } = draft
    return {
      ...rest,
      tree: connectors[idx]!,
    }
  })
}

export function expandableCompareLoopKeys(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): string[] {
  const keys: string[] = []
  for (const row of visibleCases) {
    for (const run of model.runs) {
      const entry = row.entriesByRunID.get(run.id)
      if (!entry) continue
      for (const res of entry.evalCase.results) {
        if (res.steps.length === 0) continue
        const folded = foldRetryLoops(
          res.steps,
          compareLoopPrefix(row.caseID, run.id, res.id)
        )
        for (const item of folded) {
          if (item.kind === 'loop') keys.push(item.loop.key)
        }
      }
    }
  }
  return keys
}

export function expandableCompareStepKeys(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): string[] {
  const keys: string[] = []
  for (const row of visibleCases) {
    for (const run of model.runs) {
      const entry = row.entriesByRunID.get(run.id)
      if (entry && entry.stepCount > 0) {
        keys.push(compareRunRowID(row.caseID, run.id))
      }
    }
  }
  return keys
}

export function expandableCompareCaseKeys(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): string[] {
  const keys: string[] = []
  for (const row of visibleCases) {
    if (model.runs.some(run => row.entriesByRunID.has(run.id))) {
      keys.push(compareCaseRowID(row.caseID))
    }
  }
  return keys
}

export function computeCompareFooterTotals(
  model: EvalCompareModel,
  visibleCases: readonly EvalCompareRow[]
): EvalCompareFooterTotals {
  const graderCells = new Map<string, EvalGraderCell>()
  if (visibleCases.length === 0) {
    return {
      caseCount: 0,
      graderCells,
      durationText: '',
      toolsText: '',
      tokensText: '',
      costText: '',
    }
  }

  if (model.runs.length !== 2) {
    for (const graderName of model.graders) {
      const means: number[] = []
      for (const run of model.runs) {
        let sum = 0
        let count = 0
        for (const row of visibleCases) {
          const cell = row.entriesByRunID
            .get(run.id)
            ?.graderCells.get(graderName)
          if (cell && cell.valueText !== '' && cell.sortScore !== null) {
            sum += cell.sortScore
            count++
          }
        }
        if (count > 0) means.push(sum / count)
      }
      if (means.length > 0) {
        const minM = Math.min(...means)
        const maxM = Math.max(...means)
        graderCells.set(`grader:${graderName}`, {
          dot: 'none',
          valueText: `${formatEvalScore(minM)} to ${formatEvalScore(maxM)}`,
          qualifier: '',
          sortRank: null,
          sortScore: null,
        })
      }
    }
    return {
      caseCount: visibleCases.length,
      graderCells,
      durationText: '',
      toolsText: '',
      tokensText: '',
      costText: '',
    }
  }

  const baseRun = model.runs[0]
  const candRun = model.runs[1]

  for (const graderName of model.graders) {
    let bSum = 0
    let bScoreCount = 0
    let bPass = 0
    let cSum = 0
    let cScoreCount = 0
    let cPass = 0
    const hasPassRule =
      (model.passRuleByRunID.get(baseRun.id)?.get(graderName) ?? false) ||
      (model.passRuleByRunID.get(candRun.id)?.get(graderName) ?? false)

    for (const row of visibleCases) {
      const bCell = row.entriesByRunID
        .get(baseRun.id)
        ?.graderCells.get(graderName)
      if (bCell) {
        if (bCell.valueText !== '' && bCell.sortScore !== null) {
          bSum += bCell.sortScore
          bScoreCount++
        }
        if (bCell.dot === 'pass') bPass++
      }
      const cCell = row.entriesByRunID
        .get(candRun.id)
        ?.graderCells.get(graderName)
      if (cCell) {
        if (cCell.valueText !== '' && cCell.sortScore !== null) {
          cSum += cCell.sortScore
          cScoreCount++
        }
        if (cCell.dot === 'pass') cPass++
      }
    }

    const diff =
      bScoreCount > 0 && cScoreCount > 0
        ? cSum / cScoreCount - bSum / bScoreCount
        : null

    if (diff === null && !hasPassRule) continue

    const dot: EvalSemanticDot =
      diff !== null
        ? diff > 0.005
          ? 'pass'
          : diff < -0.005
            ? 'fail'
            : cPass < bPass
              ? 'fail'
              : cPass > bPass
                ? 'pass'
                : hasPassRule &&
                    bPass === visibleCases.length &&
                    cPass === visibleCases.length
                  ? 'pass'
                  : hasPassRule && bPass === 0 && cPass === 0
                    ? 'fail'
                    : hasPassRule
                      ? 'warn'
                      : 'none'
        : cPass < bPass
          ? 'fail'
          : cPass > bPass
            ? 'pass'
            : 'warn'

    graderCells.set(`grader:${graderName}`, {
      dot,
      valueText: diff !== null ? formatSignedScoreDelta(diff) : '',
      qualifier: hasPassRule ? `[${bPass} to ${cPass} pass]` : '',
      sortRank: null,
      sortScore: diff,
    })
  }

  let durDiff = 0n
  let anyDur = false
  let toolDiff = 0
  let anyTools = false
  let tokDiff = 0n
  let anyTok = false
  let costDiff = 0
  let anyCost = false

  for (const row of visibleCases) {
    const b = row.entriesByRunID.get(baseRun.id)
    const c = row.entriesByRunID.get(candRun.id)
    if (!b || !c) continue
    if (b.duration !== null && c.duration !== null) {
      durDiff += c.duration - b.duration
      anyDur = true
    }
    if (
      b.toolCallCount > 0 ||
      b.hasToolError ||
      c.toolCallCount > 0 ||
      c.hasToolError
    ) {
      toolDiff += c.toolCallCount - b.toolCallCount
      anyTools = true
    }
    if (b.totalTokens !== null && c.totalTokens !== null) {
      tokDiff += c.totalTokens - b.totalTokens
      anyTok = true
    }
    if (
      isFiniteEvalNumber(b.cost) &&
      isFiniteEvalNumber(c.cost) &&
      model.currencyMode.kind !== 'mixed'
    ) {
      costDiff += c.cost - b.cost
      anyCost = true
    }
  }

  const singleCurrency =
    model.currencyMode.kind === 'single' ? model.currencyMode.currency : null

  return {
    caseCount: visibleCases.length,
    graderCells,
    durationText: anyDur ? (formatDurationDelta(0n, durDiff)?.text ?? '') : '',
    toolsText: anyTools ? (formatCountDelta(0, toolDiff)?.text ?? '') : '',
    tokensText: anyTok ? (formatTokenDelta(0n, tokDiff)?.text ?? '') : '',
    costText:
      anyCost && Number.isFinite(costDiff)
        ? (formatCostDelta(
            0,
            singleCurrency,
            costDiff,
            singleCurrency,
            model.currencyMode
          )?.text ?? '')
        : '',
  }
}

type ParsedCompareRowID =
  | { readonly kind: 'case'; readonly caseID: string }
  | { readonly kind: 'run'; readonly caseID: string; readonly runID: string }
  | {
      readonly kind: 'loop'
      readonly caseID: string
      readonly runID: string
      readonly resultID: string
      readonly stepID: string
    }
  | {
      readonly kind: 'step'
      readonly caseID: string
      readonly runID: string
      readonly resultID: string
      readonly stepID: string
    }

export function parseCompareRowID(
  rowID: string | null | undefined
): ParsedCompareRowID | null {
  if (!rowID) return null
  const parts = rowID.split(':')
  if (parts[0] === 'case' && parts.length === 2) {
    const caseID = decodeEvalKeySegment(parts[1]!)
    return caseID !== null ? { kind: 'case', caseID } : null
  }
  if (parts[0] !== 'run') return null
  if (parts.length === 3) {
    const caseID = decodeEvalKeySegment(parts[1]!)
    const runID = decodeEvalKeySegment(parts[2]!)
    return caseID !== null && runID !== null
      ? { kind: 'run', caseID, runID }
      : null
  }
  if (
    parts.length === 7 &&
    parts[3] === 'res' &&
    (parts[5] === 'loop' || parts[5] === 'step')
  ) {
    const caseID = decodeEvalKeySegment(parts[1]!)
    const runID = decodeEvalKeySegment(parts[2]!)
    const resultID = decodeEvalKeySegment(parts[4]!)
    const stepID = decodeEvalKeySegment(parts[6]!)
    if (
      caseID === null ||
      runID === null ||
      resultID === null ||
      stepID === null
    ) {
      return null
    }
    return {
      kind: parts[5] === 'loop' ? 'loop' : 'step',
      caseID,
      runID,
      resultID,
      stepID,
    }
  }
  return null
}

export function resolveCompareSelection(
  model: EvalCompareModel | null,
  selectedRowID: string | null
): EvalCompareSelectionResolution | null {
  if (!model || !selectedRowID) return null
  const parsed = parseCompareRowID(selectedRowID)
  if (!parsed) return null

  if (parsed.kind === 'case') {
    const row = model.rows.find(r => r.caseID === parsed.caseID)
    return row ? { kind: 'compare', row } : null
  }

  const run = model.runs.find(r => r.id === parsed.runID)
  if (!run) return null
  const row = model.rows.find(r => r.caseID === parsed.caseID)
  const caseIndex = run.cases.findIndex(c =>
    row
      ? compareCaseKey(c) === row.compareKey || c.id === parsed.caseID
      : c.id === parsed.caseID
  )
  if (caseIndex === -1) return null
  const evalCase = run.cases[caseIndex]

  if (parsed.kind === 'run') {
    return {
      kind: 'detail',
      selection: {
        kind: 'case',
        run,
        evalCase,
        caseIndex,
      },
    }
  }

  const result = evalCase.results.find(r => r.id === parsed.resultID)
  if (!result) return null

  if (parsed.kind === 'loop') {
    const folded = foldRetryLoops(
      result.steps,
      compareLoopPrefix(parsed.caseID, parsed.runID, parsed.resultID)
    )
    const matched = folded.find(
      item => item.kind === 'loop' && item.loop.key === selectedRowID
    )
    if (!matched || matched.kind !== 'loop') return null
    return {
      kind: 'detail',
      selection: {
        kind: 'loop',
        run,
        evalCase,
        caseIndex,
        result,
        loop: matched.loop,
      },
    }
  }

  const step = result.steps.find(s => s.id === parsed.stepID)
  if (!step) return null

  return {
    kind: 'detail',
    selection: {
      kind: 'step',
      run,
      evalCase,
      caseIndex,
      result,
      step,
    },
  }
}

export function caseIDFromCompareRowID(rowID: string | null): string | null {
  return parseCompareRowID(rowID)?.caseID ?? null
}

export function serializeEvalComparisonJSON(
  model: EvalCompareModel,
  row: EvalCompareRow
): string {
  const runsJSON = model.runs.map(run => {
    const entry = row.entriesByRunID.get(run.id)
    return formatJsonObject([
      ['runID', JSON.stringify(run.id)],
      ['name', JSON.stringify(run.name)],
      ['role', JSON.stringify(run.id === model.baseRun.id ? 'base' : 'target')],
      [
        'primaryDelta',
        serializeNullableString(entry?.primaryDelta?.text ?? null),
      ],
      ['case', entry ? serializeCaseJSON(entry.evalCase) : 'null'],
    ])
  })

  const raw = formatJsonObject([
    ['caseID', JSON.stringify(row.caseID)],
    ['sourceCaseID', serializeNullableString(row.sourceCaseID)],
    ['caseName', JSON.stringify(row.name)],
    ['baseRunID', JSON.stringify(model.baseRun.id)],
    ['input', serializeOptionalAttribute(row.input)],
    ['target', serializeOptionalAttribute(row.target)],
    ['runs', `[${runsJSON.join(',')}]`],
  ])
  return JSON.stringify(JSON.parse(raw), null, 2)
}

export function evalComparisonDownloadFilename(row: EvalCompareRow): string {
  return `eval-compare-${row.caseID}.json`
}

// Re-export helpers for direct unit testing or callers when inspecting tree metrics.
export { sumCaseCost, sumCaseDuration, sumCaseTokens }
