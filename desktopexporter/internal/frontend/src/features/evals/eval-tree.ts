import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import type { TreeConnectorMeta } from '@/components/shared/Tree/TreeGutter.svelte'
import type { TableColumnOption } from '@/components/shared/Tables/TableColumnsPicker.svelte'
import { tableValuePreview } from '@/components/shared/Tables/table-value-preview'
import {
  atomicTraceRef,
  buildPhaseErrorTicks,
  collectVisibleEvalStepNodes,
  formatEvalTurnRowLabel,
  isEvalStepFailed,
  resolveEvalStepTree,
  resolveTurnRowInputPreview,
  summarizeEvalTurnMetrics,
  type EvalTraceRef,
  type StepsAggregateSegment,
  type VisibleEvalStepNode,
} from './eval-steps'
import {
  costColumnHeaderLabel,
  EVAL_METRIC_HELP,
  formatEvalCompactDuration,
  formatEvalCost,
  formatEvalScore,
  formatEvalTokens,
  resolveRunCurrencyMode,
  type EvalCurrencyMode,
  type EvalSemanticDot,
  type EvalSortDirection,
} from './eval-format'
import {
  extractCaseStoredFacets,
  extractUniformRunFacets,
  groupSelectedStoredFacets,
  matchesLocalAnnotationFilter,
  matchesStoredFacetSelection,
} from './eval-annotations'

export type EvalGraderCell = {
  readonly dot: EvalSemanticDot
  readonly valueText: string
  readonly qualifier: string
  readonly sortRank: number | null
  readonly sortScore: number | null
}

export type EvalTextCell = {
  readonly text: string
  readonly hasError: boolean
  readonly subtle: boolean
}

export type EvalTreeColumnKind =
  | 'metadata'
  | 'grader'
  | 'passPowK'
  | 'steps'
  | 'duration'
  | 'tools'
  | 'tokens'
  | 'cost'

export type EvalTreeColumnDef = {
  readonly id: string
  readonly kind: EvalTreeColumnKind
  readonly key: string
  readonly label: string
  readonly pickerLabel: string
  readonly group: 'graders' | 'run fields' | 'test case metadata'
  readonly helpText?: string
  readonly numeric: boolean
  readonly minWidth: number
  readonly defaultWidth: number
  readonly count: number
}

export type EvalTreeRowKind = 'case' | 'repeat' | 'step'

export type EvalStepsBar = {
  readonly stepCount: number
  readonly totalSteps?: number
  readonly maxSteps: number
  readonly rulerMax?: number
  readonly segments?: readonly StepsAggregateSegment[]
  readonly steps: readonly EvalStep[]
  readonly turnCount?: number
  readonly turnMask?: string
  readonly caseID: string
  readonly resultID: string | null
  readonly hasError?: boolean
}

export type EvalTreeRow = {
  readonly id: string
  readonly kind: EvalTreeRowKind
  readonly caseID: string
  readonly resultID: string | null
  readonly stepID: string | null
  readonly stepKind: string | null
  readonly tooltip: string | null
  readonly qualifierTone: 'default' | 'error'
  readonly depth: number
  readonly label: string
  readonly qualifier: string
  readonly inputPreview?: string | null
  readonly dot: EvalSemanticDot
  readonly customDotColor?: string
  readonly localTags?: readonly string[]
  readonly hasError: boolean
  readonly toggleKey: string | null
  readonly subtreeCollapsed: boolean
  readonly tree: TreeConnectorMeta
  readonly graderCells: Readonly<Record<string, EvalGraderCell>>
  readonly passPowKCell: EvalGraderCell
  readonly metaCells: Readonly<Record<string, EvalTextCell>>
  readonly stepsCell: EvalTextCell
  readonly stepsBar: EvalStepsBar | null
  readonly traceRef: EvalTraceRef | null
  readonly durationCell: EvalTextCell
  readonly toolsCell: EvalTextCell
  readonly tokensCell: EvalTextCell
  readonly costCell: EvalTextCell
}

export type EvalTreeSort = {
  readonly key: string
  readonly direction: EvalSortDirection
}

export type EvalFooterTotals = {
  readonly caseCount: number
  readonly graderCells: Readonly<Record<string, EvalGraderCell>>
  readonly durationText: string
  readonly toolsCell: EvalTextCell
  readonly tokensText: string
  readonly costText: string
}

export const EMPTY_TEXT_CELL: EvalTextCell = {
  text: '',
  hasError: false,
  subtle: false,
}

export const EMPTY_GRADER_CELL: EvalGraderCell = {
  dot: 'none',
  valueText: '',
  qualifier: '',
  sortRank: null,
  sortScore: null,
}

export const EVAL_TABLE_COLUMNS_STORAGE_KEY = 'eval-table-columns:v2'
export const EVAL_PRIMARY_GRADER_OVERRIDE_TOKEN = 'grader:primary'

export type EvalTableColumnOverrides = {
  readonly disabled: readonly string[]
  readonly enabled: readonly string[]
}

export function evalColumnOverrideToken(
  col: { readonly kind: string; readonly id: string; readonly key: string },
  primaryGraderName: string | null
): string {
  if (
    col.kind === 'grader' &&
    primaryGraderName !== null &&
    col.key === primaryGraderName
  ) {
    return EVAL_PRIMARY_GRADER_OVERRIDE_TOKEN
  }
  return col.id
}

function isStoredColumnMap(
  value: unknown
): value is { disabled?: unknown; enabled?: unknown } {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isStringToken(value: unknown): value is string {
  return typeof value === 'string'
}

export function parseStoredEvalTableColumns(
  raw: string | null
): EvalTableColumnOverrides {
  if (!raw) return { disabled: [], enabled: [] }
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!isStoredColumnMap(parsed)) return { disabled: [], enabled: [] }
    return {
      disabled: Array.isArray(parsed.disabled)
        ? parsed.disabled.filter(isStringToken)
        : [],
      enabled: Array.isArray(parsed.enabled)
        ? parsed.enabled.filter(isStringToken)
        : [],
    }
  } catch {
    return { disabled: [], enabled: [] }
  }
}

export function readStoredEvalTableColumns(): EvalTableColumnOverrides {
  if (typeof localStorage === 'undefined') {
    return { disabled: [], enabled: [] }
  }
  try {
    return parseStoredEvalTableColumns(
      localStorage.getItem(EVAL_TABLE_COLUMNS_STORAGE_KEY)
    )
  } catch {
    return { disabled: [], enabled: [] }
  }
}

export function writeStoredEvalTableColumns(
  overrides: EvalTableColumnOverrides
): void {
  if (typeof localStorage === 'undefined') return
  try {
    localStorage.setItem(
      EVAL_TABLE_COLUMNS_STORAGE_KEY,
      JSON.stringify({
        disabled: overrides.disabled,
        enabled: overrides.enabled,
      })
    )
  } catch {
    // A full or blocked store costs persistence, not table interaction.
  }
}

export function hasEvalRunRepeats(
  run: Pick<EvalRunDetail, 'repeatCount' | 'cases'>
): boolean {
  return (
    (run.repeatCount ?? 0) > 1 || run.cases.some(tc => tc.results.length > 1)
  )
}

export function computeCasePassPowKCell(
  tc: EvalCase,
  primaryGraderName: string | null
): EvalGraderCell {
  if (tc.results.length === 0) return EMPTY_GRADER_CELL
  let passedTrials = 0
  let failedTrials = 0
  let errorTrials = 0

  for (const result of tc.results) {
    const statusLower = (result.status ?? '').trim().toLowerCase()
    const resultError =
      result.hasError ||
      Boolean(result.errorMessage?.trim()) ||
      statusLower === 'error' ||
      statusLower === 'errored' ||
      statusLower === 'crashed' ||
      statusLower === 'timeout'

    if (resultError) {
      errorTrials++
      continue
    }

    const matchedGrade = primaryGraderName
      ? findGradeByName(result.grades, primaryGraderName)
      : result.grades[0]

    if (matchedGrade?.passed === true) {
      passedTrials++
    } else if (matchedGrade?.passed === false) {
      failedTrials++
    } else if (statusLower === 'pass' || statusLower === 'passed') {
      passedTrials++
    } else if (statusLower === 'fail' || statusLower === 'failed') {
      failedTrials++
    }
  }

  if (passedTrials + failedTrials + errorTrials === 0) {
    return EMPTY_GRADER_CELL
  }

  const passedAll =
    !tc.hasError && passedTrials === tc.results.length && errorTrials === 0
  return {
    dot: passedAll ? 'none' : 'fail',
    valueText: passedAll ? '100%' : '0%',
    qualifier: '',
    sortRank: passedAll ? 1 : 0,
    sortScore: passedAll ? 1 : 0,
  }
}

export function isFiniteEvalNumber(
  value: number | null | undefined
): value is number {
  return value !== null && value !== undefined && Number.isFinite(value)
}

export function decodeEvalKeySegment(segment: string): string | null {
  try {
    return decodeURIComponent(segment)
  } catch {
    return null
  }
}

export function evalCaseRowID(caseID: string): string {
  return `case:${encodeURIComponent(caseID)}`
}

export function evalRepeatRowID(caseID: string, resultID: string): string {
  return `${evalCaseRowID(caseID)}:rep:${encodeURIComponent(resultID)}`
}

export function evalStepRowID(parentKey: string, stepID: string): string {
  return `${parentKey}:step:${encodeURIComponent(stepID)}`
}

export function parseEvalCaseIDFromRowID(rowID: string | null): string | null {
  if (!rowID || !rowID.startsWith('case:')) return null
  const firstPart = rowID.slice(5).split(':')[0]
  return firstPart !== undefined ? decodeEvalKeySegment(firstPart) : null
}

export function parseEvalToggleKey(key: string): {
  readonly kind: 'case' | 'repeat' | 'step'
  readonly caseID: string
  readonly resultID?: string
  readonly stepID?: string
} | null {
  if (!key.startsWith('case:')) return null
  const parts = key.split(':')
  const caseID = parts[1] !== undefined ? decodeEvalKeySegment(parts[1]) : null
  if (caseID === null) return null
  if (parts.length === 2) {
    return { kind: 'case', caseID }
  }
  if (parts.length === 4 && parts[2] === 'rep') {
    const resultID =
      parts[3] !== undefined ? decodeEvalKeySegment(parts[3]) : null
    return resultID !== null ? { kind: 'repeat', caseID, resultID } : null
  }
  if (parts.length === 4 && parts[2] === 'step') {
    const stepID =
      parts[3] !== undefined ? decodeEvalKeySegment(parts[3]) : null
    return stepID !== null ? { kind: 'step', caseID, stepID } : null
  }
  if (parts.length === 6 && parts[2] === 'rep' && parts[4] === 'step') {
    const resultID =
      parts[3] !== undefined ? decodeEvalKeySegment(parts[3]) : null
    const stepID =
      parts[5] !== undefined ? decodeEvalKeySegment(parts[5]) : null
    return resultID !== null && stepID !== null
      ? { kind: 'step', caseID, resultID, stepID }
      : null
  }
  return null
}

export const MAX_EXPAND_ALL_STEPS = 500

export function resultStepCount(
  res: Pick<EvalResult, 'steps' | 'stepCount'>
): number {
  return res.steps.length > 0 ? res.steps.length : (res.stepCount ?? 0)
}

export function resultTurnCount(
  res: Pick<EvalResult, 'steps' | 'stepCount' | 'turnCount'>
): number {
  if (res.steps.length > 0) {
    return resolveEvalStepTree(res.steps).length
  }
  if (res.turnCount !== undefined) {
    return Math.max(0, res.turnCount)
  }
  return res.stepCount ?? 0
}

export function caseTopLevelStepCount(tc: EvalCase): number {
  let total = 0
  for (const res of tc.results) {
    total += resultTurnCount(res)
  }
  return total
}

export function resultHasStepError(
  res: Pick<EvalResult, 'hasToolError' | 'hasError' | 'turnMask' | 'steps'>
): boolean {
  return Boolean(
    res.hasToolError ||
    res.hasError ||
    res.turnMask?.includes('E') ||
    res.steps.some(isEvalStepFailed)
  )
}

export function buildTrialStepSegments(
  results: readonly EvalResult[],
  runColor: string
): StepsAggregateSegment[] {
  const segments: StepsAggregateSegment[] = []
  for (let rIdx = 0; rIdx < results.length; rIdx++) {
    const res = results[rIdx]!
    const trialSteps = resultTurnCount(res)
    if (trialSteps <= 0) continue
    const ordinal = (res.repeatIndex ?? rIdx) + 1
    const hasError = resultHasStepError(res)
    segments.push({
      id: res.id,
      stepCount: trialSteps,
      color: runColor,
      hasError,
      errorTicks: buildPhaseErrorTicks({
        turnCount: trialSteps,
        turnMask: res.turnMask,
        stepCount: res.stepCount,
        steps: res.steps,
        hasErrorFallback: hasError,
        resultID: res.id,
      }),
      tooltip: `Trial ${ordinal} · ${trialSteps} ${trialSteps === 1 ? 'step' : 'steps'}${hasError ? ' (error)' : ''}`,
    })
  }
  return segments
}

export function countCasesSteps(cases: readonly EvalCase[]): number {
  let total = 0
  for (const tc of cases) {
    for (const res of tc.results) {
      total += res.stepCount ?? res.steps.length
    }
  }
  return total
}

export function caseDisplayName(tc: EvalCase, index: number): string {
  const named = tc.name?.trim()
  if (named) return named
  const sourceID = tc.sourceCaseID?.trim()
  if (sourceID) return sourceID
  if (tc.input !== null) {
    const preview = tableValuePreview(tc.input).trim()
    if (preview) {
      return preview.length > 64 ? `${preview.slice(0, 63)}…` : preview
    }
  }
  const inputPreview = tc.inputPreview?.trim()
  if (inputPreview) {
    return inputPreview.length > 64
      ? `${inputPreview.slice(0, 63)}…`
      : inputPreview
  }
  const ord = tc.ordinal ?? index
  return `Test case ${ord + 1}`
}

function findGradeByName(
  grades: readonly EvalGrade[],
  graderName: string
): EvalGrade | undefined {
  return grades.find(g => g.name === graderName)
}

export function resultStatusPassFallback(result: EvalResult): boolean | null {
  const st = result.status?.trim().toLowerCase() ?? ''
  if (st === 'pass' || st === 'passed') return true
  if (st === 'fail' || st === 'failed') return false
  return null
}

function computeSingleResultGraderCell(
  result: EvalResult,
  graderName: string,
  hasPassRuleForGrader: boolean,
  includeDot: boolean
): EvalGraderCell {
  const grade = findGradeByName(result.grades, graderName)
  if (grade === undefined) return EMPTY_GRADER_CELL

  const score = isFiniteEvalNumber(grade.score) ? grade.score : null
  const valueText = score !== null ? formatEvalScore(score) : ''
  const passed = grade.passed

  if (passed === true && !result.hasError) {
    return {
      dot: includeDot ? 'pass' : 'none',
      valueText,
      qualifier: valueText ? '(Pass)' : 'Pass',
      sortRank: 2,
      sortScore: score ?? 1,
    }
  }
  if (passed === false || (passed === true && result.hasError)) {
    return {
      dot: includeDot ? 'fail' : 'none',
      valueText,
      qualifier: valueText ? '(Fail)' : 'Fail',
      sortRank: 0,
      sortScore: score ?? 0,
    }
  }
  if (score !== null) {
    return {
      dot: includeDot && hasPassRuleForGrader ? 'warn' : 'none',
      valueText,
      qualifier: '',
      sortRank: 1,
      sortScore: score,
    }
  }
  return EMPTY_GRADER_CELL
}

export function computeResultGraderCell(
  result: EvalResult,
  graderName: string,
  _isPrimary = false,
  hasPassRuleForGrader = false
): EvalGraderCell {
  return computeSingleResultGraderCell(
    result,
    graderName,
    hasPassRuleForGrader,
    false
  )
}

export function computeResultGraderCellWithDot(
  result: EvalResult,
  graderName: string,
  _isPrimary = false,
  hasPassRuleForGrader = false
): EvalGraderCell {
  return computeSingleResultGraderCell(
    result,
    graderName,
    hasPassRuleForGrader,
    true
  )
}

export function graderHasPassRule(
  cases: readonly EvalCase[],
  graderName: string,
  _isPrimary = false
): boolean {
  for (const tc of cases) {
    for (const res of tc.results) {
      const grade = findGradeByName(res.grades, graderName)
      if (grade?.passed !== null && grade?.passed !== undefined) return true
    }
  }
  return false
}

export function computeCaseGraderCell(
  tc: EvalCase,
  graderName: string,
  _isPrimary = false,
  hasPassRuleForGrader = false
): EvalGraderCell {
  if (tc.results.length === 0) return EMPTY_GRADER_CELL

  if (tc.results.length === 1) {
    return computeSingleResultGraderCell(
      tc.results[0],
      graderName,
      hasPassRuleForGrader,
      true
    )
  }

  let scoreSum = 0
  let scoreCount = 0
  let passCount = 0
  let failCount = 0
  let anyPassRule = false

  for (const res of tc.results) {
    const grade = findGradeByName(res.grades, graderName)
    if (isFiniteEvalNumber(grade?.score)) {
      scoreSum += grade.score
      scoreCount++
    }
    const passed = grade?.passed ?? null
    if (passed !== null) {
      anyPassRule = true
      if (passed && !res.hasError) passCount++
      else failCount++
    } else if (hasPassRuleForGrader && res.hasError) {
      failCount++
    }
  }

  const meanScore = scoreCount > 0 ? scoreSum / scoreCount : null
  const valueText = meanScore !== null ? formatEvalScore(meanScore) : ''
  const total = tc.results.length

  if (anyPassRule) {
    const qualifier = valueText
      ? `(${passCount}/${total} pass)`
      : `${passCount}/${total} pass`
    const dot: EvalSemanticDot =
      passCount === total && !tc.hasError
        ? 'pass'
        : passCount === 0 && failCount > 0
          ? 'fail'
          : 'warn'
    const sortRank = dot === 'fail' ? 0 : dot === 'warn' ? 1 : 2
    return {
      dot,
      valueText,
      qualifier,
      sortRank,
      sortScore: meanScore ?? passCount / total,
    }
  }

  if (meanScore !== null) {
    return {
      dot: hasPassRuleForGrader ? 'warn' : 'none',
      valueText,
      qualifier: '',
      sortRank: 1,
      sortScore: meanScore,
    }
  }

  return EMPTY_GRADER_CELL
}

export function caseOutcomeDot(
  tc: EvalCase,
  primaryGraderName: string | null,
  primaryHasPassRule = false
): EvalSemanticDot {
  if (tc.hasError || tc.results.some(res => res.hasError)) return 'fail'
  if (primaryGraderName !== null) {
    const primaryCell = computeCaseGraderCell(
      tc,
      primaryGraderName,
      true,
      primaryHasPassRule
    )
    if (primaryCell.dot !== 'none') return primaryCell.dot
  }
  if (tc.results.length === 0) return 'none'
  let passCount = 0
  let failCount = 0
  let anyRule = false
  for (const res of tc.results) {
    const fallback = resultStatusPassFallback(res)
    if (fallback !== null) {
      anyRule = true
      if (fallback && !res.hasError) passCount++
      else failCount++
    }
  }
  if (!anyRule) return 'none'
  if (passCount === tc.results.length) return 'pass'
  if (passCount === 0 && failCount > 0) return 'fail'
  return 'warn'
}

export function isFailedTestCase(
  tc: EvalCase,
  primaryGraderName: string | null,
  primaryHasPassRule = false
): boolean {
  return caseOutcomeDot(tc, primaryGraderName, primaryHasPassRule) === 'fail'
}

export type EvalRunFilterCriteria = {
  readonly failedOnly: boolean
  readonly primaryGrader: string | null
  readonly primaryHasPassRule: boolean
  readonly localTags: readonly string[]
  readonly hasNote: boolean
  readonly untagged: boolean
  readonly selectedStoredFacets: ReadonlySet<string>
  readonly stepErrorCaseIDs: ReadonlySet<string> | null
}

export function filterEvalRunCases(
  run: EvalRunDetail,
  cases: readonly EvalCase[],
  criteria: EvalRunFilterCriteria
): EvalCase[] {
  const groupedStored = groupSelectedStoredFacets(criteria.selectedStoredFacets)
  const uniformRunFacets =
    groupedStored.size > 0 ? extractUniformRunFacets(run) : []

  const out: EvalCase[] = []
  for (const tc of cases) {
    if (
      criteria.failedOnly &&
      !isFailedTestCase(tc, criteria.primaryGrader, criteria.primaryHasPassRule)
    ) {
      continue
    }
    if (
      !matchesLocalAnnotationFilter(tc, {
        tags: criteria.localTags,
        hasNote: criteria.hasNote,
        untagged: criteria.untagged,
      })
    ) {
      continue
    }
    if (groupedStored.size > 0) {
      const pairs = extractCaseStoredFacets(
        tc.metadata,
        run.metadata,
        uniformRunFacets
      )
      if (!matchesStoredFacetSelection(pairs, groupedStored)) continue
    }
    if (
      criteria.stepErrorCaseIDs !== null &&
      !criteria.stepErrorCaseIDs.has(tc.id)
    ) {
      continue
    }
    out.push(tc)
  }
  return out
}

export function dotToTreeColor(
  dot: EvalSemanticDot,
  fallbackColor: string = 'var(--color-muted)'
): string {
  if (dot === 'fail') return 'var(--color-error)'
  if (dot === 'pass') return 'var(--eval-pass-color)'
  if (dot === 'warn') return 'var(--color-warning)'
  return fallbackColor
}

export function evalTreeRowDotColor(
  row: {
    readonly dot: EvalSemanticDot
    readonly customDotColor?: string
    readonly hasError?: boolean
  },
  runColor?: string
): string {
  if (row.customDotColor) return row.customDotColor
  if (row.dot === 'fail' || row.hasError) return 'var(--color-error)'
  if (row.dot === 'pass') return 'var(--eval-pass-color)'
  if (row.dot === 'warn') return 'var(--color-warning)'
  return runColor ?? dotToTreeColor(row.dot)
}

export function resultOutcomeDot(
  result: EvalResult,
  primaryGraderName: string | null,
  primaryHasPassRule: boolean
): EvalSemanticDot {
  if (result.hasError) return 'fail'
  if (primaryGraderName !== null) {
    const grade = findGradeByName(result.grades, primaryGraderName)
    if (grade?.passed === true) return 'pass'
    if (grade?.passed === false) return 'fail'
    if (
      primaryHasPassRule &&
      grade?.score !== null &&
      grade?.score !== undefined
    ) {
      return 'warn'
    }
  }
  const fallback = resultStatusPassFallback(result)
  if (fallback === true) return 'pass'
  if (fallback === false) return 'fail'
  return 'none'
}

export function extractCaseMetadataMap(
  metadata: AttributeValue | null
): Map<string, AttributeValue> {
  const out = new Map<string, AttributeValue>()
  if (metadata === null || metadata.kind !== 'map') return out
  for (const entry of metadata.value) {
    if (entry.key.trim()) out.set(entry.key, entry.value)
  }
  return out
}

export function collectMetadataKeys(
  cases: readonly EvalCase[]
): { readonly key: string; readonly count: number }[] {
  const counts = new Map<string, number>()
  for (const tc of cases) {
    const entries = extractCaseMetadataMap(tc.metadata)
    for (const key of entries.keys()) {
      counts.set(key, (counts.get(key) ?? 0) + 1)
    }
  }
  return [...counts.entries()]
    .sort((a, b) => a[0].localeCompare(b[0], undefined, { numeric: true }))
    .map(([key, count]) => ({ key, count }))
}

export function sumCaseDuration(tc: EvalCase): bigint | null {
  let sum = 0n
  let any = false
  for (const r of tc.results) {
    if (r.duration !== null) {
      sum += r.duration
      any = true
    }
  }
  return any ? sum : null
}

export function sumCaseTokens(tc: EvalCase): bigint | null {
  let sum = 0n
  let any = false
  for (const r of tc.results) {
    if (r.totalTokens !== null) {
      sum += r.totalTokens
      any = true
    }
  }
  return any ? sum : null
}

export function sumCaseCost(tc: EvalCase) {
  let sum = 0
  let any = false
  const currencies = new Set<string>()
  for (const r of tc.results) {
    if (isFiniteEvalNumber(r.cost)) {
      sum += r.cost
      any = true
    }
    const c = r.costCurrency?.trim()
    if (c) currencies.add(c)
  }
  if (!any || currencies.size > 1 || !Number.isFinite(sum)) {
    return { cost: null, currency: null }
  }
  const [single] = currencies
  return { cost: sum, currency: single ?? null }
}

export function buildEvalColumnCatalog(
  run: EvalRunDetail,
  currencyMode: EvalCurrencyMode = resolveRunCurrencyMode(run)
): EvalTreeColumnDef[] {
  const metaDefs: EvalTreeColumnDef[] = collectMetadataKeys(run.cases).map(
    ({ key, count }) => ({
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
    })
  )

  const graderDefs: EvalTreeColumnDef[] = run.graders.map(name => {
    let count = 0
    for (const tc of run.cases) {
      const cell = computeCaseGraderCell(tc, name, name === run.graders[0])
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
      minWidth: 120,
      defaultWidth: 128,
      count,
    }
  })

  const hasRepeats = hasEvalRunRepeats(run)
  const primaryGrader = run.graders[0] ?? null
  let passPowKCount = 0
  if (hasRepeats) {
    for (const tc of run.cases) {
      const cell = computeCasePassPowKCell(tc, primaryGrader)
      if (cell.valueText || cell.qualifier) passPowKCount++
    }
  }

  const passPowKDef: EvalTreeColumnDef | null = hasRepeats
    ? {
        id: 'passPowK',
        kind: 'passPowK',
        key: 'passPowK',
        label: 'Pass^k',
        pickerLabel: 'Pass^k',
        group: 'graders',
        helpText: EVAL_METRIC_HELP.passPowK,
        numeric: true,
        minWidth: 96,
        defaultWidth: 108,
        count: passPowKCount,
      }
    : null

  let stepsCount = 0
  let durationCount = 0
  let toolsCount = 0
  let tokensCount = 0
  let costCount = 0
  for (const tc of run.cases) {
    if (tc.results.some(res => resultTurnCount(res) > 0)) stepsCount++
    if (sumCaseDuration(tc) !== null) durationCount++
    if (tc.toolCallCount > 0 || tc.hasToolError) toolsCount++
    if (sumCaseTokens(tc) !== null) tokensCount++
    if (sumCaseCost(tc).cost !== null) costCount++
  }

  const stepsDef: EvalTreeColumnDef = {
    id: 'steps',
    kind: 'steps',
    key: 'steps',
    label: 'Steps',
    pickerLabel: 'Steps',
    group: 'run fields',
    numeric: true,
    minWidth: 220,
    defaultWidth: 260,
    count: stepsCount,
  }

  const otherRunFieldDefs: EvalTreeColumnDef[] = [
    {
      id: 'duration',
      kind: 'duration',
      key: 'duration',
      label: 'Duration',
      pickerLabel: 'Duration',
      group: 'run fields',
      numeric: true,
      minWidth: 88,
      defaultWidth: 96,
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
      minWidth: 84,
      defaultWidth: 92,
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
      minWidth: 74,
      defaultWidth: 82,
      count: tokensCount,
    },
    {
      id: 'cost',
      kind: 'cost',
      key: 'cost',
      label: costColumnHeaderLabel(currencyMode),
      pickerLabel: 'Cost',
      group: 'run fields',
      numeric: true,
      minWidth: 94,
      defaultWidth: 102,
      count: costCount,
    },
  ]

  return [
    stepsDef,
    ...graderDefs,
    ...(passPowKDef ? [passPowKDef] : []),
    ...otherRunFieldDefs,
    ...metaDefs,
  ]
}

export function columnOptionsForPicker(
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

export function defaultEvalTreeSort(run: EvalRunDetail): EvalTreeSort {
  const primary = run.graders[0]
  if (primary) {
    return { key: `grader:${primary}`, direction: 'asc' }
  }
  return { key: 'name', direction: 'asc' }
}

/** Natural first-click sort direction: numeric magnitude columns open largest-first. */
export function defaultEvalTreeSortDirection(key: string): EvalSortDirection {
  if (
    key === 'steps' ||
    key === 'duration' ||
    key === 'tools' ||
    key === 'tokens' ||
    key === 'cost'
  ) {
    return 'desc'
  }
  return 'asc'
}

export type IndexedEvalResult = {
  readonly result: EvalResult
  readonly originalIndex: number
}

function compareNumberNullable(
  left: number | null,
  right: number | null,
  mult: number
): number {
  if (left === null && right === null) return 0
  if (left === null) return 1
  if (right === null) return -1
  if (left === right) return 0
  return (left < right ? -1 : 1) * mult
}

/**
 * Sorts sibling trial results by the active column while preserving each
 * result's originalIndex so `Trial N` labels stay stable.
 */
export function sortEvalCaseResults(
  results: readonly EvalResult[],
  sort: EvalTreeSort,
  primaryGraderName: string | null,
  passRuleByGrader: ReadonlyMap<string, boolean>,
  currencyMode: EvalCurrencyMode
): IndexedEvalResult[] {
  const indexed: IndexedEvalResult[] = results.map((result, originalIndex) => ({
    result,
    originalIndex,
  }))
  if (
    indexed.length <= 1 ||
    sort.key === 'name' ||
    sort.key === 'passPowK' ||
    sort.key === 'passAt1' ||
    sort.key.startsWith('meta:')
  ) {
    return indexed
  }

  const mult = sort.direction === 'desc' ? -1 : 1
  indexed.sort((left, right) => {
    const lr = left.result
    const rr = right.result

    if (sort.key.startsWith('grader:')) {
      const graderName = sort.key.slice(7)
      const isPrimary = graderName === primaryGraderName
      const hasPassRule = passRuleByGrader.get(graderName) ?? false
      const lc = computeResultGraderCell(lr, graderName, isPrimary, hasPassRule)
      const rc = computeResultGraderCell(rr, graderName, isPrimary, hasPassRule)
      if (lc.sortRank === null && rc.sortRank === null) {
        return left.originalIndex - right.originalIndex
      }
      if (lc.sortRank === null) return 1
      if (rc.sortRank === null) return -1
      const rankDiff = (lc.sortRank - rc.sortRank) * mult
      if (rankDiff !== 0) return rankDiff
      const scoreDiff = ((lc.sortScore ?? 0) - (rc.sortScore ?? 0)) * mult
      if (scoreDiff !== 0) return scoreDiff
      return left.originalIndex - right.originalIndex
    }

    if (sort.key === 'steps') {
      const lSteps = resultTurnCount(lr)
      const rSteps = resultTurnCount(rr)
      const cmp = compareNumberNullable(
        lSteps > 0 ? lSteps : null,
        rSteps > 0 ? rSteps : null,
        mult
      )
      return cmp || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'duration') {
      const cmp = compareBigIntNullable(lr.duration, rr.duration, mult)
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'tools') {
      const cmp = compareNumberNullable(
        lr.toolCallCount > 0 || lr.hasToolError ? lr.toolCallCount : null,
        rr.toolCallCount > 0 || rr.hasToolError ? rr.toolCallCount : null,
        mult
      )
      return cmp || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'tokens') {
      const cmp = compareBigIntNullable(lr.totalTokens, rr.totalTokens, mult)
      return (cmp ?? 0) || left.originalIndex - right.originalIndex
    }

    if (sort.key === 'cost') {
      const comparable = currencyMode.kind !== 'mixed'
      const cmp = compareNumberNullable(
        comparable && isFiniteEvalNumber(lr.cost) ? lr.cost : null,
        comparable && isFiniteEvalNumber(rr.cost) ? rr.cost : null,
        mult
      )
      return cmp || left.originalIndex - right.originalIndex
    }

    return left.originalIndex - right.originalIndex
  })
  return indexed
}

function caseOrdinalTieBreak(
  left: EvalCase,
  leftIdx: number,
  right: EvalCase,
  rightIdx: number
): number {
  const lo = left.ordinal ?? leftIdx
  const ro = right.ordinal ?? rightIdx
  if (lo !== ro) return lo - ro
  return left.id.localeCompare(right.id)
}

function compareBigIntNullable(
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

function caseSortStepCount(tc: EvalCase): number | null {
  const total = caseTopLevelStepCount(tc)
  return total > 0 ? total : null
}

export function sortEvalCases(
  cases: readonly EvalCase[],
  sort: EvalTreeSort,
  primaryGraderName: string | null
): EvalCase[] {
  const mult = sort.direction === 'desc' ? -1 : 1
  const graderPassRule = sort.key.startsWith('grader:')
    ? graderHasPassRule(
        cases,
        sort.key.slice(7),
        sort.key.slice(7) === primaryGraderName
      )
    : false
  const indexed = cases.map((tc, idx) => ({ tc, idx }))

  indexed.sort((a, b) => {
    const left = a.tc
    const right = b.tc

    if (sort.key === 'name') {
      const ln = caseDisplayName(left, a.idx)
      const rn = caseDisplayName(right, b.idx)
      const cmp = ln.localeCompare(rn, undefined, { numeric: true }) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key.startsWith('meta:')) {
      const metaKey = sort.key.slice(5)
      const lv = extractCaseMetadataMap(left.metadata).get(metaKey)
      const rv = extractCaseMetadataMap(right.metadata).get(metaKey)
      if (lv === undefined && rv === undefined) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (lv === undefined) return 1
      if (rv === undefined) return -1
      const cmp =
        tableValuePreview(lv).localeCompare(tableValuePreview(rv), undefined, {
          numeric: true,
        }) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key.startsWith('grader:')) {
      const graderName = sort.key.slice(7)
      const isPrimary = graderName === primaryGraderName
      const lc = computeCaseGraderCell(
        left,
        graderName,
        isPrimary,
        graderPassRule
      )
      const rc = computeCaseGraderCell(
        right,
        graderName,
        isPrimary,
        graderPassRule
      )
      if (lc.sortRank === null && rc.sortRank === null) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (lc.sortRank === null) return 1
      if (rc.sortRank === null) return -1
      const rankDiff = (lc.sortRank - rc.sortRank) * mult
      if (rankDiff !== 0) return rankDiff
      const ls = lc.sortScore ?? 0
      const rs = rc.sortScore ?? 0
      const scoreDiff = (ls - rs) * mult
      if (scoreDiff !== 0) return scoreDiff
      return caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'passPowK') {
      const lc = computeCasePassPowKCell(left, primaryGraderName)
      const rc = computeCasePassPowKCell(right, primaryGraderName)
      if (lc.sortScore === null && rc.sortScore === null) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (lc.sortScore === null) return 1
      if (rc.sortScore === null) return -1
      const cmp = (lc.sortScore - rc.sortScore) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'steps') {
      const ls = caseSortStepCount(left)
      const rs = caseSortStepCount(right)
      if (ls === null && rs === null) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (ls === null) return 1
      if (rs === null) return -1
      const cmp = (ls - rs) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'duration') {
      const cmp = compareBigIntNullable(
        sumCaseDuration(left),
        sumCaseDuration(right),
        mult
      )
      return (cmp ?? 0) || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'tokens') {
      const cmp = compareBigIntNullable(
        sumCaseTokens(left),
        sumCaseTokens(right),
        mult
      )
      return (cmp ?? 0) || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'tools') {
      const lt =
        left.toolCallCount > 0 || left.hasToolError ? left.toolCallCount : null
      const rt =
        right.toolCallCount > 0 || right.hasToolError
          ? right.toolCallCount
          : null
      if (lt === null && rt === null) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (lt === null) return 1
      if (rt === null) return -1
      const cmp = (lt - rt) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    if (sort.key === 'cost') {
      const lc = sumCaseCost(left).cost
      const rc = sumCaseCost(right).cost
      if (lc === null && rc === null) {
        return caseOrdinalTieBreak(left, a.idx, right, b.idx)
      }
      if (lc === null) return 1
      if (rc === null) return -1
      const cmp = (lc - rc) * mult
      return cmp || caseOrdinalTieBreak(left, a.idx, right, b.idx)
    }

    return caseOrdinalTieBreak(left, a.idx, right, b.idx)
  })

  return indexed.map(item => item.tc)
}

function buildStepDraftRow(
  node: VisibleEvalStepNode,
  parentKey: string,
  caseID: string,
  resultID: string,
  baseDepth: number,
  fallbackCostCurrency: string | null,
  currencyMode: EvalCurrencyMode
): DraftTreeRow {
  const {
    step,
    turnSteps,
    depth: stepDepth,
    childCount,
    subtreeCollapsed,
  } = node
  const rowID = evalStepRowID(parentKey, step.id)
  const rowLabel = formatEvalTurnRowLabel(step, turnSteps)
  const metrics = summarizeEvalTurnMetrics(step, turnSteps)
  const failed = metrics.hasError

  return {
    id: rowID,
    kind: 'step',
    caseID,
    resultID,
    stepID: step.id,
    stepKind: rowLabel.iconKind,
    tooltip: null,
    qualifierTone: 'default',
    depth: baseDepth + stepDepth,
    label: rowLabel.label,
    qualifier: rowLabel.qualifier,
    inputPreview: resolveTurnRowInputPreview(step, turnSteps),
    dot: failed ? 'fail' : 'none',
    customDotColor: undefined,
    hasError: failed,
    toggleKey: childCount > 0 ? rowID : null,
    subtreeCollapsed,
    directChildCount: childCount,
    graderCells: {},
    passPowKCell: EMPTY_GRADER_CELL,
    metaCells: {},
    stepsCell: EMPTY_TEXT_CELL,
    stepsBar: null,
    traceRef: metrics.traceRef,
    durationCell: {
      text:
        metrics.duration !== null
          ? formatEvalCompactDuration(metrics.duration)
          : '',
      hasError: false,
      subtle: true,
    },
    toolsCell:
      metrics.toolCallCount > 0 || metrics.hasToolError
        ? {
            text: String(metrics.toolCallCount),
            hasError: metrics.hasToolError,
            subtle: true,
          }
        : EMPTY_TEXT_CELL,
    tokensCell: {
      text: formatEvalTokens(metrics.totalTokens),
      hasError: false,
      subtle: true,
    },
    costCell: {
      text: formatEvalCost(
        metrics.cost,
        metrics.costCurrency ?? fallbackCostCurrency,
        currencyMode
      ),
      hasError: false,
      subtle: true,
    },
  }
}

function pushStepDraftRows(
  drafts: DraftTreeRow[],
  steps: readonly EvalStep[],
  parentKey: string,
  caseID: string,
  resultID: string,
  baseDepth: number,
  collapsedKeys: ReadonlySet<string>,
  fallbackCostCurrency: string | null,
  currencyMode: EvalCurrencyMode
) {
  const visible = collectVisibleEvalStepNodes(steps, step =>
    collapsedKeys.has(evalStepRowID(parentKey, step.id))
  )
  for (const node of visible) {
    drafts.push(
      buildStepDraftRow(
        node,
        parentKey,
        caseID,
        resultID,
        baseDepth,
        fallbackCostCurrency,
        currencyMode
      )
    )
  }
}

type DraftTreeRow = Omit<EvalTreeRow, 'tree'> & {
  readonly directChildCount: number
}

export function isLastSiblingAt(
  rows: readonly { readonly depth: number }[],
  index: number
): boolean {
  const depth = rows[index].depth
  for (let j = index + 1; j < rows.length; j++) {
    if (rows[j].depth < depth) return true
    if (rows[j].depth === depth) return false
  }
  return true
}

export function ancestorContinuationAt(
  rows: readonly { readonly depth: number }[],
  index: number
): boolean[] {
  const depth = rows[index].depth
  const flags: boolean[] = []
  for (let d = 0; d < depth; d++) {
    let hasMoreAtNextLevel = false
    for (let j = index + 1; j < rows.length; j++) {
      if (rows[j].depth <= d) break
      if (rows[j].depth === d + 1) {
        hasMoreAtNextLevel = true
        break
      }
    }
    flags.push(hasMoreAtNextLevel)
  }
  return flags
}

export type TreeRowAriaMeta = {
  readonly level: number
  readonly posInSet: number
  readonly setSize: number
}

/**
 * Computes WAI-ARIA treegrid level, posinset, and setsize for a pre-order list
 * of visible rows at 0-based depths.
 */
export function computeTreeAriaPositions(
  rows: readonly { readonly depth: number }[]
): TreeRowAriaMeta[] {
  const result = Array.from<TreeRowAriaMeta>({ length: rows.length })
  const groupsByDepth: number[][] = []

  function flushFromDepth(minDepth: number) {
    for (let d = groupsByDepth.length - 1; d >= minDepth; d--) {
      const group = groupsByDepth[d]
      const setSize = group.length
      for (let pos = 0; pos < setSize; pos++) {
        const rowIndex = group[pos]!
        result[rowIndex] = {
          level: d + 1,
          posInSet: pos + 1,
          setSize,
        }
      }
    }
    groupsByDepth.length = minDepth
  }

  for (let i = 0; i < rows.length; i++) {
    const depth = rows[i]!.depth
    flushFromDepth(depth + 1)
    if (!groupsByDepth[depth]) {
      groupsByDepth[depth] = []
    }
    groupsByDepth[depth]!.push(i)
  }
  flushFromDepth(0)
  return result
}

export type TreeRowKeyTarget<
  Row extends {
    readonly id: string
    readonly depth: number
    readonly toggleKey: string | null
    readonly subtreeCollapsed: boolean
  },
> =
  | { readonly action: 'toggle' }
  | { readonly action: 'move'; readonly target: Row }

/**
 * Resolves consistent treegrid keyboard navigation across ArrowUp/Down/Home/End
 * and hierarchical ArrowLeft/ArrowRight keys.
 */
export function resolveTreeRowKeyAction<
  Row extends {
    readonly id: string
    readonly depth: number
    readonly toggleKey: string | null
    readonly subtreeCollapsed: boolean
  },
>(rows: readonly Row[], row: Row, key: string): TreeRowKeyTarget<Row> | null {
  const idx = rows.indexOf(row)
  if (idx === -1) return null

  if (key === 'ArrowDown' || key === 'ArrowUp') {
    const nextIdx = Math.max(
      0,
      Math.min(rows.length - 1, idx + (key === 'ArrowDown' ? 1 : -1))
    )
    const target = rows[nextIdx]
    return target && target.id !== row.id ? { action: 'move', target } : null
  }
  if (key === 'Home' || key === 'End') {
    const target = rows[key === 'Home' ? 0 : rows.length - 1]
    return target && target.id !== row.id ? { action: 'move', target } : null
  }
  if (key === 'ArrowRight') {
    if (row.toggleKey && row.subtreeCollapsed) {
      return { action: 'toggle' }
    }
    if (row.toggleKey && !row.subtreeCollapsed) {
      const next = rows[idx + 1]
      if (next && next.depth > row.depth) {
        return { action: 'move', target: next }
      }
    }
    return null
  }
  if (key === 'ArrowLeft') {
    if (row.toggleKey && !row.subtreeCollapsed) {
      return { action: 'toggle' }
    }
    if (row.depth > 0) {
      for (let i = idx - 1; i >= 0; i--) {
        if (rows[i]!.depth < row.depth) {
          return { action: 'move', target: rows[i]! }
        }
      }
    }
  }
  return null
}

export function buildTreeConnectorMeta(
  rows: readonly { readonly depth: number; readonly directChildCount: number }[]
): TreeConnectorMeta[] {
  const result = Array.from<TreeConnectorMeta>({ length: rows.length })
  const hasNextAtDepth: boolean[] = []

  for (let i = rows.length - 1; i >= 0; i--) {
    const row = rows[i]!
    const d = row.depth
    const isLastChild = d === 0 ? false : !hasNextAtDepth[d]
    const ancestorHasNextSibling: boolean[] = []
    for (let anc = 0; anc < d; anc++) {
      ancestorHasNextSibling.push(Boolean(hasNextAtDepth[anc + 1]))
    }
    result[i] = {
      childrenCount: row.directChildCount,
      isLastChild,
      ancestorHasNextSibling,
    }
    hasNextAtDepth[d] = true
    if (hasNextAtDepth.length > d + 1) {
      hasNextAtDepth.length = d + 1
    }
  }

  return result
}

export function buildEvalTreeRows(
  run: EvalRunDetail,
  sortedCases: readonly EvalCase[],
  collapsedKeys: ReadonlySet<string>,
  currencyMode: EvalCurrencyMode = resolveRunCurrencyMode(run),
  runColor: string = 'var(--color-primary)',
  sort: EvalTreeSort = defaultEvalTreeSort(run)
): EvalTreeRow[] {
  const hasRunRepeats = hasEvalRunRepeats(run)
  const primaryGrader = run.graders[0] ?? null
  const passRuleByGrader = new Map<string, boolean>(
    run.graders.map(name => [
      name,
      graderHasPassRule(run.cases, name, name === primaryGrader),
    ])
  )
  const primaryHasPassRule =
    primaryGrader !== null && (passRuleByGrader.get(primaryGrader) ?? false)

  let maxTopLevelSteps = 0
  for (const tc of sortedCases) {
    const count = caseTopLevelStepCount(tc)
    if (count > maxTopLevelSteps) maxTopLevelSteps = count
  }
  const rulerMax = maxTopLevelSteps

  const drafts: DraftTreeRow[] = []

  for (let cIdx = 0; cIdx < sortedCases.length; cIdx++) {
    const tc = sortedCases[cIdx]
    const caseKey = evalCaseRowID(tc.id)
    const hasRepeats = tc.results.length > 1
    const singleResult =
      !hasRepeats && tc.results.length === 1 ? tc.results[0] : null
    const singleSteps = singleResult ? singleResult.steps : []
    const singleStepCount = singleResult ? resultTurnCount(singleResult) : 0
    const directChildCount = hasRepeats ? tc.results.length : singleStepCount
    const isCollapsed = directChildCount > 0 && collapsedKeys.has(caseKey)

    const graderCells: Record<string, EvalGraderCell> = {}
    for (const graderName of run.graders) {
      graderCells[`grader:${graderName}`] = computeCaseGraderCell(
        tc,
        graderName,
        graderName === primaryGrader,
        passRuleByGrader.get(graderName) ?? false
      )
    }

    const metaCells: Record<string, EvalTextCell> = {}
    const metaMap = extractCaseMetadataMap(tc.metadata)
    for (const [key, val] of metaMap.entries()) {
      metaCells[`meta:${key}`] = {
        text: tableValuePreview(val),
        hasError: false,
        subtle: true,
      }
    }

    const caseDur = sumCaseDuration(tc)
    const caseTokens = sumCaseTokens(tc)
    const caseCost = sumCaseCost(tc)
    const dot = caseOutcomeDot(tc, primaryGrader, primaryHasPassRule)
    const caseStepCounts = hasRepeats ? tc.results.map(resultTurnCount) : []
    let totalCaseSteps = 0
    for (const sc of caseStepCounts) totalCaseSteps += sc
    const caseHasStepError =
      tc.hasError || tc.hasToolError || tc.results.some(resultHasStepError)
    const repeatSegments =
      hasRepeats && totalCaseSteps > 0
        ? buildTrialStepSegments(tc.results, runColor)
        : []

    drafts.push({
      id: caseKey,
      kind: 'case',
      caseID: tc.id,
      resultID: singleResult ? singleResult.id : null,
      stepID: null,
      stepKind: null,
      tooltip: null,
      qualifierTone: 'default',
      depth: 0,
      label: caseDisplayName(tc, cIdx),
      qualifier: '',
      inputPreview: null,
      dot,
      customDotColor: undefined,
      localTags: tc.localTags ?? [],
      hasError: dot === 'fail' || tc.hasError,
      toggleKey: directChildCount > 0 ? caseKey : null,
      subtreeCollapsed: isCollapsed,
      directChildCount,
      graderCells,
      passPowKCell: hasRunRepeats
        ? computeCasePassPowKCell(tc, primaryGrader)
        : EMPTY_GRADER_CELL,
      metaCells,
      stepsCell: EMPTY_TEXT_CELL,
      stepsBar: hasRepeats
        ? totalCaseSteps > 0 && repeatSegments.length > 0
          ? {
              stepCount: totalCaseSteps,
              totalSteps: totalCaseSteps,
              maxSteps: rulerMax,
              rulerMax,
              segments: repeatSegments,
              steps: [],
              caseID: tc.id,
              resultID: null,
              hasError: caseHasStepError,
            }
          : null
        : singleResult && singleStepCount > 0
          ? {
              stepCount: singleStepCount,
              totalSteps: singleStepCount,
              maxSteps: rulerMax,
              rulerMax,
              steps: singleSteps,
              turnCount: singleStepCount,
              turnMask: singleResult.turnMask,
              caseID: tc.id,
              resultID: singleResult.id,
              hasError: singleResult.hasToolError || singleResult.hasError,
            }
          : null,
      traceRef: singleResult ? atomicTraceRef(singleResult) : null,
      durationCell: {
        text: caseDur !== null ? formatEvalCompactDuration(caseDur) : '',
        hasError: false,
        subtle: false,
      },
      toolsCell:
        tc.toolCallCount > 0 || tc.hasToolError
          ? {
              text: String(tc.toolCallCount),
              hasError: tc.hasToolError,
              subtle: false,
            }
          : EMPTY_TEXT_CELL,
      tokensCell: {
        text: formatEvalTokens(caseTokens),
        hasError: false,
        subtle: false,
      },
      costCell: {
        text: formatEvalCost(caseCost.cost, caseCost.currency, currencyMode),
        hasError: false,
        subtle: false,
      },
    })

    if (directChildCount === 0 || isCollapsed) continue

    if (hasRepeats) {
      const sortedResults = sortEvalCaseResults(
        tc.results,
        sort,
        primaryGrader,
        passRuleByGrader,
        currencyMode
      )
      for (const { result: res, originalIndex: rIdx } of sortedResults) {
        const repKey = evalRepeatRowID(tc.id, res.id)
        const stepCount = resultTurnCount(res)
        const repCollapsed = stepCount > 0 && collapsedKeys.has(repKey)

        const repGraders: Record<string, EvalGraderCell> = {}
        for (const graderName of run.graders) {
          repGraders[`grader:${graderName}`] = computeResultGraderCell(
            res,
            graderName,
            graderName === primaryGrader,
            passRuleByGrader.get(graderName) ?? false
          )
        }

        const repDot = resultOutcomeDot(res, primaryGrader, primaryHasPassRule)
        drafts.push({
          id: repKey,
          kind: 'repeat',
          caseID: tc.id,
          resultID: res.id,
          stepID: null,
          stepKind: null,
          tooltip: null,
          qualifierTone: 'default',
          depth: 1,
          label: `Trial ${(res.repeatIndex ?? rIdx) + 1}`,
          qualifier: '',
          inputPreview: null,
          dot: repDot,
          customDotColor: undefined,
          hasError: repDot === 'fail' || res.hasError,
          toggleKey: stepCount > 0 ? repKey : null,
          subtreeCollapsed: repCollapsed,
          directChildCount: stepCount,
          graderCells: repGraders,
          passPowKCell: EMPTY_GRADER_CELL,
          metaCells: {},
          stepsCell: EMPTY_TEXT_CELL,
          stepsBar:
            stepCount > 0
              ? {
                  stepCount,
                  totalSteps: stepCount,
                  maxSteps: rulerMax,
                  rulerMax,
                  steps: res.steps,
                  turnCount: stepCount,
                  turnMask: res.turnMask,
                  caseID: tc.id,
                  resultID: res.id,
                  hasError: res.hasToolError || res.hasError,
                }
              : null,
          traceRef: atomicTraceRef(res),
          durationCell: {
            text:
              res.duration !== null
                ? formatEvalCompactDuration(res.duration)
                : '',
            hasError: false,
            subtle: true,
          },
          toolsCell:
            res.toolCallCount > 0 || res.hasToolError
              ? {
                  text: String(res.toolCallCount),
                  hasError: res.hasToolError,
                  subtle: true,
                }
              : EMPTY_TEXT_CELL,
          tokensCell: {
            text: formatEvalTokens(res.totalTokens),
            hasError: false,
            subtle: true,
          },
          costCell: {
            text: formatEvalCost(res.cost, res.costCurrency, currencyMode),
            hasError: false,
            subtle: true,
          },
        })

        if (res.steps.length > 0 && !repCollapsed) {
          pushStepDraftRows(
            drafts,
            res.steps,
            repKey,
            tc.id,
            res.id,
            2,
            collapsedKeys,
            res.costCurrency ?? run.costCurrency,
            currencyMode
          )
        }
      }
    } else if (singleResult) {
      pushStepDraftRows(
        drafts,
        singleSteps,
        caseKey,
        tc.id,
        singleResult.id,
        1,
        collapsedKeys,
        singleResult.costCurrency ?? run.costCurrency,
        currencyMode
      )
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

export function expandableTreeKeys(run: EvalRunDetail): string[] {
  const keys: string[] = []
  for (const tc of run.cases) {
    const caseKey = evalCaseRowID(tc.id)
    if (tc.results.length > 1) {
      keys.push(caseKey)
      for (const res of tc.results) {
        if (resultTurnCount(res) > 0) {
          keys.push(evalRepeatRowID(tc.id, res.id))
        }
      }
    } else if (tc.results.length === 1 && resultTurnCount(tc.results[0]) > 0) {
      keys.push(caseKey)
    }
  }
  return keys
}

export function computeEvalRunFooterTotals(
  run: EvalRunDetail,
  currencyMode: EvalCurrencyMode = resolveRunCurrencyMode(run)
): EvalFooterTotals {
  const primaryGrader = run.graders[0] ?? null
  const graderCells: Record<string, EvalGraderCell> = {}
  const totalCases = run.cases.length

  for (const graderName of run.graders) {
    const colID = `grader:${graderName}`
    if (totalCases === 0) {
      const sg = run.summaryGrades.find(g => g.name === graderName)
      if (!sg) {
        graderCells[colID] = EMPTY_GRADER_CELL
        continue
      }
      const val = isFiniteEvalNumber(sg.score) ? formatEvalScore(sg.score) : ''
      const dot: EvalSemanticDot =
        sg.passed === true ? 'pass' : sg.passed === false ? 'fail' : 'none'
      const qual =
        sg.passed === true
          ? val
            ? '(Pass)'
            : 'Pass'
          : sg.passed === false
            ? val
              ? '(Fail)'
              : 'Fail'
            : ''
      graderCells[colID] = {
        dot,
        valueText: val,
        qualifier: qual,
        sortRank: null,
        sortScore: sg.score,
      }
      continue
    }

    let scoreSum = 0
    let scoreCount = 0
    let passCases = 0
    let failCases = 0
    let anyPassRule = false

    const hasRule = graderHasPassRule(
      run.cases,
      graderName,
      graderName === primaryGrader
    )
    for (const tc of run.cases) {
      const cell = computeCaseGraderCell(
        tc,
        graderName,
        graderName === primaryGrader,
        hasRule
      )
      if (cell.sortScore !== null && cell.valueText !== '') {
        scoreSum += cell.sortScore
        scoreCount++
      }
      if (hasRule && cell.dot !== 'none') {
        anyPassRule = true
        if (cell.dot === 'pass') passCases++
        else if (cell.dot === 'fail') failCases++
      }
    }

    const mean = scoreCount > 0 ? formatEvalScore(scoreSum / scoreCount) : ''
    if (anyPassRule) {
      const dot: EvalSemanticDot =
        passCases === totalCases && !run.hasError
          ? 'pass'
          : passCases === 0 && failCases > 0
            ? 'fail'
            : 'warn'
      graderCells[colID] = {
        dot,
        valueText: mean,
        qualifier: mean
          ? `(${passCases}/${totalCases} pass)`
          : `${passCases}/${totalCases} pass`,
        sortRank: null,
        sortScore: scoreCount > 0 ? scoreSum / scoreCount : null,
      }
    } else if (mean) {
      graderCells[colID] = {
        dot: 'none',
        valueText: mean,
        qualifier: '',
        sortRank: null,
        sortScore: scoreSum / scoreCount,
      }
    } else {
      graderCells[colID] = EMPTY_GRADER_CELL
    }
  }

  if (totalCases === 0) {
    return {
      caseCount: 0,
      graderCells,
      durationText:
        run.duration !== null ? formatEvalCompactDuration(run.duration) : '',
      toolsCell:
        run.toolCallCount > 0 || run.hasToolError
          ? {
              text: String(run.toolCallCount),
              hasError: run.hasToolError,
              subtle: false,
            }
          : EMPTY_TEXT_CELL,
      tokensText: formatEvalTokens(run.totalTokens),
      costText: formatEvalCost(run.cost, run.costCurrency, currencyMode),
    }
  }

  let durSum = 0n
  let anyDur = false
  let tokSum = 0n
  let anyTok = false
  let toolSum = 0
  let anyToolErr = false
  let costSum = 0
  let anyCost = false
  const costCurrencies = new Set<string>()

  for (const tc of run.cases) {
    const d = sumCaseDuration(tc)
    if (d !== null) {
      durSum += d
      anyDur = true
    }
    const t = sumCaseTokens(tc)
    if (t !== null) {
      tokSum += t
      anyTok = true
    }
    toolSum += tc.toolCallCount
    if (tc.hasToolError) anyToolErr = true
    const c = sumCaseCost(tc)
    if (c.cost !== null) {
      costSum += c.cost
      anyCost = true
      if (c.currency) costCurrencies.add(c.currency)
    } else {
      for (const res of tc.results) {
        const rc = res.costCurrency?.trim()
        if (rc) costCurrencies.add(rc)
      }
    }
  }

  const fallbackCurrency =
    currencyMode.kind === 'single' ? currencyMode.currency : run.costCurrency

  return {
    caseCount: totalCases,
    graderCells,
    durationText: anyDur ? formatEvalCompactDuration(durSum) : '',
    toolsCell:
      toolSum > 0 || anyToolErr
        ? {
            text: String(toolSum),
            hasError: anyToolErr,
            subtle: false,
          }
        : EMPTY_TEXT_CELL,
    tokensText: anyTok ? formatEvalTokens(tokSum) : '',
    costText:
      anyCost &&
      Number.isFinite(costSum) &&
      currencyMode.kind !== 'mixed' &&
      costCurrencies.size <= 1
        ? formatEvalCost(
            costSum,
            costCurrencies.size === 1
              ? [...costCurrencies][0]
              : fallbackCurrency,
            currencyMode
          )
        : '',
  }
}

export type SpannedColumn<T> = {
  readonly col: T
  readonly colspan: number
}

/** Merge consecutive empty columns right after the Steps preview cell into one spanned cell. */
export function buildRowColumnSpans<T>(
  visibleColumns: readonly T[],
  canSpanSteps: boolean,
  isStepsColumn: (col: T) => boolean,
  isEmptyColumn: (col: T) => boolean
): SpannedColumn<T>[] {
  const out: SpannedColumn<T>[] = []
  for (let i = 0; i < visibleColumns.length;) {
    const col = visibleColumns[i]!
    if (canSpanSteps && isStepsColumn(col)) {
      let colspan = 1
      while (
        i + colspan < visibleColumns.length &&
        isEmptyColumn(visibleColumns[i + colspan]!)
      ) {
        colspan++
      }
      out.push({ col, colspan })
      i += colspan
      continue
    }
    out.push({ col, colspan: 1 })
    i += 1
  }
  return out
}
