import type { EvalRunDetail, EvalRunSummary } from '@/types/eval-types'

export type EvalSemanticDot = 'pass' | 'warn' | 'fail' | 'none'

export type EvalRunSortColumn = 'started' | 'dataset' | 'duration' | 'passRate'
export type EvalSortDirection = 'asc' | 'desc'

export function defaultEvalRunSortDirection(
  column: EvalRunSortColumn
): EvalSortDirection {
  return column === 'dataset' ? 'asc' : 'desc'
}

export function compareNullableNumbers(
  left: number | null,
  right: number | null,
  mult: number
): number {
  const l = left !== null && Number.isFinite(left) ? left : null
  const r = right !== null && Number.isFinite(right) ? right : null
  if (l === null && r === null) return 0
  if (l === null) return 1
  if (r === null) return -1
  if (l === r) return 0
  return (l < r ? -1 : 1) * mult
}

export function compareNullableBigInts(
  left: bigint | null,
  right: bigint | null,
  mult: number
): number {
  if (left === null && right === null) return 0
  if (left === null) return 1
  if (right === null) return -1
  if (left === right) return 0
  return (left < right ? -1 : 1) * mult
}

export type EvalCurrencyMode =
  | { readonly kind: 'single'; readonly currency: string }
  | { readonly kind: 'none' }
  | { readonly kind: 'mixed' }

export function formatEvalScore(score: number): string {
  return Number.isFinite(score) ? score.toFixed(2) : ''
}

export function evalCardDot(run: EvalRunSummary): EvalSemanticDot {
  if (
    run.hasError ||
    run.failedCount > 0 ||
    (run.hasPassRule && run.caseCount > 0 && run.passedCount < run.caseCount) ||
    (run.hasPassRule && run.caseCount === 0 && run.passedCount === 0)
  ) {
    return 'fail'
  }
  if (
    run.hasPassRule &&
    ((run.caseCount > 0 && run.passedCount === run.caseCount) ||
      (run.caseCount === 0 && run.passedCount > 0))
  ) {
    return 'pass'
  }
  return 'none'
}

export function evalCardBadgeIsError(run: EvalRunSummary): boolean {
  return (
    (run.hasPassRule &&
      run.passedCount === 0 &&
      (run.failedCount > 0 || run.hasError || run.caseCount > 0)) ||
    (!run.hasPassRule && run.caseCount === 0 && run.hasError)
  )
}

export function evalCardBadgeTitle(run: EvalRunSummary): string | undefined {
  const repeatText =
    run.repeatScope === 'partial'
      ? 'partial repeats'
      : run.repeatCount !== null && run.repeatCount > 1
        ? `${run.repeatCount} repeats`
        : ''
  if (!repeatText) return undefined
  if (run.hasPassRule && run.caseCount > 0) {
    return `${run.passedCount}/${run.caseCount} passed · ${repeatText}`
  }
  if (run.caseCount > 0) {
    const noun = run.caseCount === 1 ? 'case' : 'cases'
    return `${run.caseCount} ${noun} · ${repeatText}`
  }
  return repeatText
}

export function evalCardBadgeText(run: EvalRunSummary): string {
  if (
    run.hasPassRule &&
    run.caseCount === 0 &&
    run.primaryMetric?.meanScore !== null &&
    run.primaryMetric?.meanScore !== undefined &&
    Number.isFinite(run.primaryMetric.meanScore)
  ) {
    const verdict = run.passedCount > 0 ? 'Pass' : 'Fail'
    return `[${formatEvalScore(run.primaryMetric.meanScore)} (${verdict})]`
  }

  if (run.hasPassRule) {
    if (run.caseCount > 0) {
      const pct = Math.round((run.passedCount / run.caseCount) * 100)
      return `[${pct}% · ${run.passedCount}/${run.caseCount}]`
    }
    return `[${run.passedCount > 0 ? 'Pass' : 'Fail'}]`
  }

  const noun = run.caseCount === 1 ? 'case' : 'cases'
  if (
    run.primaryMetric !== null &&
    run.primaryMetric.meanScore !== null &&
    Number.isFinite(run.primaryMetric.meanScore)
  ) {
    const score = formatEvalScore(run.primaryMetric.meanScore)
    if (run.caseCount > 0) {
      return `[${score} ${run.primaryMetric.name} | ${run.caseCount} ${noun}]`
    }
    return `[${score} ${run.primaryMetric.name}]`
  }

  return `[${run.caseCount} ${noun}]`
}

function runSubmetaLine(
  run: Pick<
    EvalRunSummary,
    'name' | 'dataset' | 'model' | 'agent' | 'promptVariant'
  >
): string {
  const parts: string[] = []
  const dataset = run.dataset.trim()
  if (dataset) parts.push(dataset)
  const model = run.model?.trim() ?? ''
  if (model && model !== run.name.trim()) parts.push(model)
  const agentOrVariant = run.agent?.trim() || run.promptVariant?.trim() || ''
  if (agentOrVariant) parts.push(agentOrVariant)
  return parts.join(' · ')
}

export function evalCardDatasetLine(run: EvalRunSummary): string {
  return runSubmetaLine(run)
}

export function evalRunDisplayName(run: Pick<EvalRunSummary, 'name'>): string {
  return run.name
}

type DisambiguatableRun = Pick<EvalRunSummary, 'id' | 'name'> &
  Partial<Pick<EvalRunSummary, 'model' | 'agent' | 'promptVariant'>>

function uniqueSuffixesByID(ids: readonly string[]): Map<string, string> {
  const out = new Map<string, string>()
  let prefixLen = 6
  const maxLen = ids.reduce((m, id) => Math.max(m, id.length), 0)
  while (prefixLen < maxLen) {
    const slices = ids.map(id => (id.length <= 8 ? id : id.slice(0, prefixLen)))
    if (new Set(slices).size === ids.length) {
      for (let i = 0; i < ids.length; i++) {
        out.set(ids[i]!, slices[i]!)
      }
      return out
    }
    prefixLen += 2
  }
  for (const id of ids) {
    out.set(id, id)
  }
  return out
}

function formatQualifiedRunName(
  name: string,
  qualifiers: readonly string[]
): string {
  return qualifiers.length > 0 ? `${name} (${qualifiers.join(' · ')})` : name
}

function refineCollisionSubgroups(
  subgroups: readonly (readonly DisambiguatableRun[])[],
  qualifiers: Map<string, string[]>,
  pick: (run: DisambiguatableRun) => string
): DisambiguatableRun[][] {
  for (const subgroup of subgroups) {
    if (subgroup.length <= 1) continue
    const picked = subgroup.map(pick)
    if (new Set(picked).size <= 1) continue
    for (let i = 0; i < subgroup.length; i++) {
      const value = picked[i]!
      if (value) qualifiers.get(subgroup[i]!.id)!.push(value)
    }
  }
  const byLabel = new Map<string, DisambiguatableRun[]>()
  for (const subgroup of subgroups) {
    for (const run of subgroup) {
      const label = formatQualifiedRunName(run.name, qualifiers.get(run.id)!)
      const bucket = byLabel.get(label)
      if (bucket) bucket.push(run)
      else byLabel.set(label, [run])
    }
  }
  return [...byLabel.values()].filter(bucket => bucket.length > 1)
}

export function evalRunDisplayNames(
  runs: readonly DisambiguatableRun[]
): Map<string, string> {
  const out = new Map<string, string>()
  const groups = new Map<string, DisambiguatableRun[]>()
  for (const run of runs) {
    const key = `${run.name.trim()}\0${(run.model ?? '').trim()}`
    const existing = groups.get(key)
    if (existing) existing.push(run)
    else groups.set(key, [run])
  }

  for (const group of groups.values()) {
    if (group.length === 1) {
      const only = group[0]!
      out.set(only.id, only.name)
      continue
    }

    const qualifiers = new Map<string, string[]>(group.map(run => [run.id, []]))
    let colliding = refineCollisionSubgroups(
      [group],
      qualifiers,
      r => r.promptVariant?.trim() ?? ''
    )
    if (colliding.length > 0) {
      colliding = refineCollisionSubgroups(
        colliding,
        qualifiers,
        r => r.agent?.trim() ?? ''
      )
    }
    for (const sub of colliding) {
      const idSuffixes = uniqueSuffixesByID(sub.map(r => r.id))
      for (const run of sub) {
        qualifiers.get(run.id)!.push(idSuffixes.get(run.id) ?? run.id)
      }
    }
    for (const run of group) {
      out.set(run.id, formatQualifiedRunName(run.name, qualifiers.get(run.id)!))
    }
  }
  return out
}

export const MODEL_WRAPPER_TOKENS = new Set([
  'anthropic',
  'claude',
  'openai',
  'google',
  'meta',
  'mistral',
  'mistralai',
  'alibaba',
  'zhipu',
])

export function tokenizeModelIdentifier(value: string): string[] {
  return value
    .toLowerCase()
    .split(/[^a-z0-9]+/)
    .filter(Boolean)
}

export function evalRunModelQualifier(
  run: Pick<EvalRunSummary, 'name' | 'model'>
): string | null {
  const model = run.model?.trim() ?? ''
  if (!model) return null
  const nameLower = run.name.trim().toLowerCase()
  const modelLower = model.toLowerCase()
  if (nameLower === modelLower || nameLower.includes(modelLower)) return null

  const nameTokens = new Set(tokenizeModelIdentifier(nameLower))
  const modelTokens = tokenizeModelIdentifier(modelLower)
  const nonWrapperTokens = modelTokens.filter(
    token => !MODEL_WRAPPER_TOKENS.has(token)
  )
  const coreTokens =
    nonWrapperTokens.length > 0 ? nonWrapperTokens : modelTokens
  if (
    coreTokens.length > 0 &&
    coreTokens.every(token => nameTokens.has(token))
  ) {
    return null
  }
  return model
}

export function formatCompareRunTitle(
  name: string,
  modelLabel: string | null,
  isBase: boolean,
  prefix: string | null = null
): string {
  const parts: string[] = []
  if (prefix) parts.push(prefix)
  parts.push(name)
  if (modelLabel) parts.push(modelLabel)
  if (isBase) parts.push('base')
  return parts.join(' · ')
}

export function evalHeaderSubmeta(run: EvalRunSummary): string {
  const base = runSubmetaLine(run)
  const repeatText =
    run.repeatScope === 'partial'
      ? 'partial repeats'
      : run.repeatCount !== null && run.repeatCount > 1
        ? `${run.repeatCount} repeats`
        : ''
  if (base && repeatText) return `${base} · ${repeatText}`
  return base || repeatText
}

function runEffectiveTime(run: EvalRunSummary): bigint {
  return run.startTime ?? run.observedTimestamp
}

function runPassRatio(run: EvalRunSummary): number | null {
  if (run.hasPassRule) {
    if (run.caseCount > 0) return run.passedCount / run.caseCount
    return run.passedCount > 0 ? 1 : 0
  }
  if (
    run.primaryMetric?.meanScore !== null &&
    run.primaryMetric?.meanScore !== undefined &&
    Number.isFinite(run.primaryMetric.meanScore)
  ) {
    return run.primaryMetric.meanScore
  }
  return null
}

function compareBigInt(left: bigint, right: bigint): number {
  return left < right ? -1 : left > right ? 1 : 0
}

export function compareEvalRuns(
  left: EvalRunSummary,
  right: EvalRunSummary,
  column: EvalRunSortColumn,
  direction: EvalSortDirection
): number {
  const mult = direction === 'desc' ? -1 : 1

  if (column === 'duration') {
    if (left.duration === null && right.duration === null) {
      return (
        compareBigInt(runEffectiveTime(right), runEffectiveTime(left)) ||
        left.id.localeCompare(right.id)
      )
    }
    if (left.duration === null) return 1
    if (right.duration === null) return -1
    const cmp = compareBigInt(left.duration, right.duration) * mult
    return (
      cmp ||
      compareBigInt(runEffectiveTime(right), runEffectiveTime(left)) ||
      left.id.localeCompare(right.id)
    )
  }

  if (column === 'passRate') {
    const leftRatio = runPassRatio(left)
    const rightRatio = runPassRatio(right)
    if (leftRatio === null && rightRatio === null) {
      return (
        compareBigInt(runEffectiveTime(right), runEffectiveTime(left)) ||
        left.id.localeCompare(right.id)
      )
    }
    if (leftRatio === null) return 1
    if (rightRatio === null) return -1
    const cmp = (leftRatio - rightRatio) * mult
    return (
      cmp ||
      compareBigInt(runEffectiveTime(right), runEffectiveTime(left)) ||
      left.id.localeCompare(right.id)
    )
  }

  if (column === 'dataset') {
    const cmp =
      left.dataset.localeCompare(right.dataset, undefined, { numeric: true }) *
      mult
    return (
      cmp ||
      compareBigInt(runEffectiveTime(right), runEffectiveTime(left)) ||
      left.id.localeCompare(right.id)
    )
  }

  const cmp =
    compareBigInt(runEffectiveTime(left), runEffectiveTime(right)) * mult
  return (
    cmp ||
    compareBigInt(left.observedTimestamp, right.observedTimestamp) * mult ||
    left.id.localeCompare(right.id)
  )
}

export function formatEvalCompactDuration(nanoseconds: bigint): string {
  const sign = nanoseconds < 0n ? '-' : ''
  const abs = nanoseconds < 0n ? -nanoseconds : nanoseconds
  if (abs >= 3_600_000_000_000n) {
    return `${sign}${(Number(abs) / 3_600_000_000_000).toFixed(1)} h`
  }
  if (abs >= 60_000_000_000n) {
    return `${sign}${(Number(abs) / 60_000_000_000).toFixed(1)} m`
  }
  if (abs >= 1_000_000_000n) {
    return `${sign}${(Number(abs) / 1_000_000_000).toFixed(2)} s`
  }
  if (abs >= 1_000_000n) {
    return `${sign}${(Number(abs) / 1_000_000).toFixed(1)} ms`
  }
  if (abs >= 1_000n) {
    return `${sign}${(Number(abs) / 1_000).toFixed(1)} μs`
  }
  return `${sign}${abs.toString()} ns`
}

function formatCompactScaled(scaled: number, maxDecimals: number): string {
  const factor = 10 ** maxDecimals
  const rounded = Math.round(scaled * factor) / factor
  return Number.isInteger(rounded) ? rounded.toFixed(0) : String(rounded)
}

export function formatEvalCompactTokens(value: number): string {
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

export function formatEvalTokens(tokens: bigint | null): string {
  if (tokens === null) return ''
  if (tokens < 1_000n) return tokens.toString()
  if (tokens < 1_000_000n) {
    return `${(Number(tokens) / 1_000).toFixed(1)}k`
  }
  return `${(Number(tokens) / 1_000_000).toFixed(2)}M`
}

export function resolveRunCurrencyMode(run: EvalRunDetail): EvalCurrencyMode {
  const seen = new Set<string>()
  const add = (raw: string | null) => {
    const trimmed = raw?.trim()
    if (trimmed) seen.add(trimmed)
  }
  add(run.costCurrency)
  for (const tc of run.cases) {
    for (const res of tc.results) {
      add(res.costCurrency)
      for (const st of res.steps) {
        add(st.costCurrency)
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

export function costColumnHeaderLabel(mode: EvalCurrencyMode): string {
  return mode.kind === 'single' ? `Cost · ${mode.currency}` : 'Cost'
}

function formatCostAmount(amount: number): string {
  return Number.isFinite(amount) ? amount.toFixed(4) : ''
}

export function formatEvalCost(
  cost: number | null,
  rowCurrency: string | null,
  mode: EvalCurrencyMode
): string {
  if (cost === null || !Number.isFinite(cost)) return ''
  const num = formatCostAmount(cost)
  if (!num) return ''
  if (mode.kind === 'single') {
    return mode.currency.toUpperCase() === 'USD' ? `$${num}` : num
  }
  if (mode.kind === 'mixed') {
    const curr = rowCurrency?.trim()
    return curr ? `${num} ${curr}` : num
  }
  return num
}

export type EvalMetricKey = 'passPowK' | 'passAt1' | 'passAtK'

export const EVAL_METRIC_HELP: Readonly<Record<EvalMetricKey, string>> = {
  passPowK: 'Tasks that passed every repeat (all k tries in a row).',
  passAt1: 'Average share of individual tries that passed.',
  passAtK: 'Tasks that passed at least one repeat (best of k tries).',
}

export function formatEvalPercent(ratio: number | null): string {
  if (ratio === null || !Number.isFinite(ratio)) return ''
  return `${(ratio * 100).toFixed(1)}%`
}
