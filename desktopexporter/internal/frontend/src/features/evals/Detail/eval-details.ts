import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import {
  formatEvalCost,
  formatEvalScore,
  type EvalSemanticDot,
} from '../eval-format'
import {
  atomicTraceRef,
  type EvalTraceRecord,
  type EvalTraceRef,
} from '../eval-steps'
import {
  caseDisplayName,
  caseOutcomeDot,
  computeCaseGraderCell,
  computeResultGraderCell,
  evalCaseRowID,
  evalRepeatRowID,
  evalStepRowID,
  graderHasPassRule,
  isFiniteEvalNumber,
  resultOutcomeDot,
} from '../eval-tree'

export type EvalDetailSelection =
  | {
      readonly kind: 'case'
      readonly run: EvalRunDetail
      readonly evalCase: EvalCase
      readonly caseIndex: number
    }
  | {
      readonly kind: 'repeat'
      readonly run: EvalRunDetail
      readonly evalCase: EvalCase
      readonly caseIndex: number
      readonly result: EvalResult
      readonly repeatIndex: number
    }
  | {
      readonly kind: 'step'
      readonly run: EvalRunDetail
      readonly evalCase: EvalCase
      readonly caseIndex: number
      readonly result: EvalResult
      readonly repeatIndex?: number
      readonly step: EvalStep
      readonly stepIndex?: number
    }

export type EvalDetailHeader = {
  readonly title: string
  readonly subtitle: string
  readonly qualifier: string
  readonly dot: EvalSemanticDot
  readonly badgeText: string
}

export type { EvalTraceRecord, EvalTraceRef }
export { atomicTraceRef }

export type EvalDetailGraderRow = {
  readonly id: string
  readonly name: string
  readonly dot: EvalSemanticDot
  readonly scoreText: string
  readonly verdictText: string
  readonly explanation: string | null
  readonly traceRef?: EvalTraceRef | null
}

export type EvalStoredMetadataAttribute = {
  readonly id: string
  readonly key: string
  readonly value: AttributeValue
  readonly qualifier?: string
  readonly origin?: string
}

export type EvalCompareMetadataInputRun = {
  readonly runID: string
  readonly label: string
  readonly isBase: boolean
  readonly evalCase: EvalCase | null
}

export type EvalCompareMetadataRow = {
  readonly id: string
  readonly runID: string
  readonly label: string
  readonly isBase: boolean
  readonly qualifier?: string
  readonly value: AttributeValue
}

export type EvalCompareMetadataGroup = {
  readonly id: string
  readonly key: string
  readonly origin?: string
  readonly sharedValue: AttributeValue | null
  readonly rows: readonly EvalCompareMetadataRow[]
}

export function resolveEvalSelectionTraceRef(
  selection: EvalDetailSelection
): EvalTraceRef | null {
  if (selection.kind === 'step') {
    return (
      atomicTraceRef(selection.step) ??
      atomicTraceRef(selection.result) ??
      atomicTraceRef(selection.run)
    )
  }
  if (selection.kind === 'repeat') {
    return atomicTraceRef(selection.result) ?? atomicTraceRef(selection.run)
  }
  if (selection.evalCase.results.length === 1) {
    return (
      atomicTraceRef(selection.evalCase.results[0]) ??
      atomicTraceRef(selection.run)
    )
  }
  return selection.evalCase.results.some(res => atomicTraceRef(res) !== null)
    ? null
    : atomicTraceRef(selection.run)
}

export function isPresentAttributeValue(
  value: AttributeValue | null | undefined
): value is AttributeValue {
  return value !== null && value !== undefined && value.kind !== 'empty'
}

export function resolveEvalSelection(
  run: EvalRunDetail | null,
  selectedRowID: string | null
): EvalDetailSelection | null {
  if (run === null || selectedRowID === null || selectedRowID === '') {
    return null
  }
  for (let caseIndex = 0; caseIndex < run.cases.length; caseIndex++) {
    const evalCase = run.cases[caseIndex]
    const caseKey = evalCaseRowID(evalCase.id)
    if (selectedRowID === caseKey) {
      return { kind: 'case', run, evalCase, caseIndex }
    }
    if (!selectedRowID.startsWith(`${caseKey}:`)) continue

    if (evalCase.results.length === 1) {
      const result = evalCase.results[0]
      for (let stepIndex = 0; stepIndex < result.steps.length; stepIndex++) {
        const step = result.steps[stepIndex]!
        if (selectedRowID === evalStepRowID(caseKey, step.id)) {
          return {
            kind: 'step',
            run,
            evalCase,
            caseIndex,
            result,
            repeatIndex: result.repeatIndex ?? 0,
            step,
            stepIndex,
          }
        }
      }
    }

    for (
      let repeatIndex = 0;
      repeatIndex < evalCase.results.length;
      repeatIndex++
    ) {
      const result = evalCase.results[repeatIndex]
      const repKey: string = evalRepeatRowID(evalCase.id, result.id)
      if (selectedRowID === repKey) {
        return {
          kind: 'repeat',
          run,
          evalCase,
          caseIndex,
          result,
          repeatIndex: result.repeatIndex ?? repeatIndex,
        }
      }
      if (!selectedRowID.startsWith(`${repKey}:`)) continue
      for (let stepIndex = 0; stepIndex < result.steps.length; stepIndex++) {
        const step = result.steps[stepIndex]!
        if (selectedRowID === evalStepRowID(repKey, step.id)) {
          return {
            kind: 'step',
            run,
            evalCase,
            caseIndex,
            result,
            repeatIndex: result.repeatIndex ?? repeatIndex,
            step,
            stepIndex,
          }
        }
      }
    }
  }
  return null
}

function joinScoreAndVerdict(valueText: string, qualifier: string): string {
  if (valueText && qualifier) return `${valueText} ${qualifier}`
  return valueText || qualifier
}

function resultStatusPassFallback(result: EvalResult): boolean | null {
  const status = result.status?.trim().toLowerCase() ?? ''
  if (status === 'pass' || status === 'passed') return true
  if (status === 'fail' || status === 'failed') return false
  return null
}

export function buildEvalDetailHeader(
  selection: EvalDetailSelection
): EvalDetailHeader {
  if (selection.kind === 'step') {
    const rawName = selection.step.name?.trim() ?? ''
    const rawKind = selection.step.kind?.trim() ?? ''
    return {
      title: rawName || rawKind || 'step',
      subtitle: rawName && rawKind ? rawKind : '',
      qualifier: '',
      dot: selection.step.hasError ? 'fail' : 'none',
      badgeText: '',
    }
  }

  const { run, evalCase, caseIndex } = selection
  const title = caseDisplayName(evalCase, caseIndex)
  const primaryGrader = run.graders[0] ?? null
  const primaryHasPassRule =
    primaryGrader !== null && graderHasPassRule(run.cases, primaryGrader, true)

  if (selection.kind === 'repeat') {
    const { result, repeatIndex } = selection
    const dot = resultOutcomeDot(result, primaryGrader, primaryHasPassRule)
    const badgeText =
      primaryGrader !== null
        ? (() => {
            const cell = computeResultGraderCell(
              result,
              primaryGrader,
              true,
              primaryHasPassRule
            )
            return joinScoreAndVerdict(cell.valueText, cell.qualifier)
          })()
        : result.hasError
          ? 'Fail'
          : ''
    return {
      title,
      subtitle: '',
      qualifier: `#${repeatIndex + 1}`,
      dot,
      badgeText,
    }
  }

  const dot = caseOutcomeDot(evalCase, primaryGrader, primaryHasPassRule)
  const badgeText =
    primaryGrader !== null
      ? (() => {
          const cell = computeCaseGraderCell(
            evalCase,
            primaryGrader,
            true,
            primaryHasPassRule
          )
          return joinScoreAndVerdict(cell.valueText, cell.qualifier)
        })()
      : evalCase.hasError
        ? 'Fail'
        : ''
  return {
    title,
    subtitle: '',
    qualifier: evalCase.results.length > 1 ? `×${evalCase.results.length}` : '',
    dot,
    badgeText,
  }
}

function singleResultGraderRow(
  run: EvalRunDetail,
  result: EvalResult,
  graderName: string,
  isPrimary: boolean
): EvalDetailGraderRow | null {
  const grade: EvalGrade | undefined = result.grades.find(
    g => g.name === graderName
  )
  const fallbackPass =
    isPrimary && grade === undefined ? resultStatusPassFallback(result) : null
  if (
    grade === undefined &&
    fallbackPass === null &&
    !(isPrimary && result.hasError)
  ) {
    return null
  }

  const hasPassRule = graderHasPassRule(run.cases, graderName, isPrimary)
  const score = isFiniteEvalNumber(grade?.score) ? grade.score : null
  const scoreText = score !== null ? formatEvalScore(score) : ''
  const passed = grade?.passed ?? fallbackPass
  const explanation = grade?.explanation?.trim() || null
  const traceRef = atomicTraceRef(grade)
  const id = grade?.id ?? `${result.id}:${graderName}`

  if (passed === true && !result.hasError) {
    return {
      id,
      name: graderName,
      dot: 'pass',
      scoreText,
      verdictText: scoreText ? '(Pass)' : 'Pass',
      explanation,
      traceRef,
    }
  }

  if (
    passed === false ||
    (passed === true && result.hasError) ||
    (isPrimary && result.hasError && (hasPassRule || score === null))
  ) {
    return {
      id,
      name: graderName,
      dot: 'fail',
      scoreText,
      verdictText: scoreText ? '(Fail)' : 'Fail',
      explanation,
      traceRef,
    }
  }

  if (score !== null) {
    return {
      id,
      name: graderName,
      dot: hasPassRule ? 'warn' : 'none',
      scoreText,
      verdictText: '',
      explanation,
      traceRef,
    }
  }

  if (explanation) {
    return {
      id,
      name: graderName,
      dot: hasPassRule ? 'warn' : 'none',
      scoreText: '',
      verdictText: '',
      explanation,
      traceRef,
    }
  }

  return null
}

function collectOrderedGraderNames(
  runGraders: readonly string[],
  result: EvalResult
): string[] {
  const names: string[] = []
  const seen = new Set<string>()
  for (const name of runGraders) {
    if (!seen.has(name)) {
      seen.add(name)
      names.push(name)
    }
  }
  for (const grade of result.grades) {
    if (!seen.has(grade.name)) {
      seen.add(grade.name)
      names.push(grade.name)
    }
  }
  return names
}

export function buildEvalDetailGraders(
  selection: Extract<EvalDetailSelection, { kind: 'case' | 'repeat' }>
): EvalDetailGraderRow[] {
  const { run, evalCase } = selection
  const primaryGrader = run.graders[0] ?? null

  if (selection.kind === 'repeat' || evalCase.results.length === 1) {
    const result =
      selection.kind === 'repeat' ? selection.result : evalCase.results[0]
    if (!result) return []
    const names = collectOrderedGraderNames(run.graders, result)
    const rows: EvalDetailGraderRow[] = []
    for (const name of names) {
      const row = singleResultGraderRow(
        run,
        result,
        name,
        name === primaryGrader
      )
      if (row) rows.push(row)
    }
    return rows
  }

  if (evalCase.results.length === 0) return []

  const rows: EvalDetailGraderRow[] = []
  for (const name of run.graders) {
    const isPrimary = name === primaryGrader
    const hasRule = graderHasPassRule(run.cases, name, isPrimary)
    const cell = computeCaseGraderCell(evalCase, name, isPrimary, hasRule)
    if (!cell.valueText && !cell.qualifier) continue
    const repeatReasons: string[] = []
    for (let idx = 0; idx < evalCase.results.length; idx++) {
      const res = evalCase.results[idx]
      const reason = res.grades.find(g => g.name === name)?.explanation?.trim()
      if (reason)
        repeatReasons.push(`#${(res.repeatIndex ?? idx) + 1}: ${reason}`)
    }
    rows.push({
      id: `${evalCase.id}:${name}`,
      name,
      dot: cell.dot,
      scoreText: cell.valueText,
      verdictText: cell.qualifier,
      explanation: repeatReasons.length > 0 ? repeatReasons.join('\n') : null,
    })
  }
  return rows
}

export type TokenBreakdownParts = {
  readonly primaryText: string
  readonly detailText: string | null
}

export function splitTokenBreakdown(
  totalTokens: bigint | null,
  inputTokens: bigint | null,
  outputTokens: bigint | null,
  cacheTokens: bigint | null = null,
  reasoningTokens: bigint | null = null
): TokenBreakdownParts | null {
  const effectiveTotal =
    totalTokens ??
    (inputTokens !== null || outputTokens !== null
      ? (inputTokens ?? 0n) + (outputTokens ?? 0n)
      : null)
  const hasCached = cacheTokens !== null && cacheTokens > 0n
  const hasReasoning = reasoningTokens !== null && reasoningTokens > 0n
  if (effectiveTotal === null && !hasCached && !hasReasoning) return null

  const parts: string[] = []
  if (inputTokens !== null) parts.push(`${inputTokens.toLocaleString()} in`)
  if (outputTokens !== null) parts.push(`${outputTokens.toLocaleString()} out`)
  if (hasCached) parts.push(`${cacheTokens.toLocaleString()} cached`)
  if (hasReasoning) parts.push(`${reasoningTokens.toLocaleString()} reasoning`)

  if (effectiveTotal === null) {
    return { primaryText: parts.join(' / '), detailText: null }
  }
  const totalLabel = effectiveTotal.toLocaleString()
  if (parts.length === 0) {
    return { primaryText: totalLabel, detailText: null }
  }
  return { primaryText: totalLabel, detailText: `(${parts.join(' / ')})` }
}

export function formatTokenBreakdown(
  totalTokens: bigint | null,
  inputTokens: bigint | null,
  outputTokens: bigint | null,
  cacheTokens: bigint | null = null,
  reasoningTokens: bigint | null = null
): string | null {
  const parts = splitTokenBreakdown(
    totalTokens,
    inputTokens,
    outputTokens,
    cacheTokens,
    reasoningTokens
  )
  if (!parts) return null
  return parts.detailText
    ? `${parts.primaryText} ${parts.detailText}`
    : parts.primaryText
}

export function formatSingleCost(
  cost: number | null,
  currency: string | null
): string | null {
  if (!isFiniteEvalNumber(cost)) return null
  const trimmedCurrency = currency?.trim() || null
  if (!trimmedCurrency) {
    return formatEvalCost(cost, null, { kind: 'none' })
  }
  if (trimmedCurrency.toUpperCase() === 'USD') {
    return formatEvalCost(cost, trimmedCurrency, {
      kind: 'single',
      currency: trimmedCurrency,
    })
  }
  return formatEvalCost(cost, trimmedCurrency, { kind: 'mixed' })
}

export function sumBigIntField(
  results: readonly EvalResult[],
  pick: (result: EvalResult) => bigint | null
): bigint | null {
  let sum = 0n
  let any = false
  for (const result of results) {
    const val = pick(result)
    if (val !== null) {
      sum += val
      any = true
    }
  }
  return any ? sum : null
}

type EvalCostSummary = {
  readonly cost: number | null
  readonly currency: string | null
}

export function sumCaseCostWithCurrency(
  results: readonly EvalResult[]
): EvalCostSummary {
  let sum = 0
  let any = false
  const currencies = new Set<string>()
  for (const result of results) {
    if (isFiniteEvalNumber(result.cost)) {
      sum += result.cost
      any = true
    }
    const curr = result.costCurrency?.trim()
    if (curr) currencies.add(curr)
  }
  if (!any || currencies.size > 1 || !Number.isFinite(sum)) {
    return { cost: null, currency: null }
  }
  const [singleCurrency] = currencies
  return { cost: sum, currency: singleCurrency ?? null }
}

export function areAttributeValuesEqual(
  left: AttributeValue,
  right: AttributeValue
): boolean {
  return (
    left.kind === right.kind &&
    serializeAttributeValueToPlainJSON(left) ===
      serializeAttributeValueToPlainJSON(right)
  )
}

function unpackAttributeEntries(
  attr: AttributeValue | null | undefined,
  fallbackKey: string
): { readonly key: string; readonly value: AttributeValue }[] {
  if (!isPresentAttributeValue(attr)) return []
  if (attr.kind === 'map') {
    const out: { readonly key: string; readonly value: AttributeValue }[] = []
    for (const entry of attr.value) {
      if (isPresentAttributeValue(entry.value)) {
        out.push({ key: entry.key, value: entry.value })
      }
    }
    return out
  }
  return [{ key: fallbackKey, value: attr }]
}

export function buildEvalStoredMetadataAttributes(
  selection: EvalDetailSelection
): EvalStoredMetadataAttribute[] {
  const out: EvalStoredMetadataAttribute[] = []
  const caseKeys = new Set<string>()
  const caseMeta = selection.evalCase.metadata

  if (isPresentAttributeValue(caseMeta)) {
    if (caseMeta.kind === 'map') {
      for (let idx = 0; idx < caseMeta.value.length; idx++) {
        const entry = caseMeta.value[idx]!
        if (!isPresentAttributeValue(entry.value)) continue
        caseKeys.add(entry.key)
        out.push({
          id: `case:meta:${idx}:${entry.key}`,
          key: entry.key,
          value: entry.value,
        })
      }
    } else {
      caseKeys.add('metadata')
      out.push({
        id: 'case:metadata',
        key: 'metadata',
        value: caseMeta,
      })
    }
  }

  if (selection.kind === 'step') {
    const stepEntries = unpackAttributeEntries(selection.step.extras, 'extras')
    for (let idx = 0; idx < stepEntries.length; idx++) {
      const item = stepEntries[idx]!
      out.push({
        id: `step:extras:${idx}:${item.key}`,
        key: item.key,
        value: item.value,
        origin: caseKeys.has(item.key) ? 'step' : undefined,
      })
    }
    return out
  }

  if (selection.kind === 'repeat') {
    const repeatEntries = unpackAttributeEntries(
      selection.result.extras,
      'extras'
    )
    for (let idx = 0; idx < repeatEntries.length; idx++) {
      const item = repeatEntries[idx]!
      out.push({
        id: `repeat:${selection.result.id}:extras:${idx}:${item.key}`,
        key: item.key,
        value: item.value,
        origin: caseKeys.has(item.key) ? 'extras' : undefined,
      })
    }
    return out
  }

  const results = selection.evalCase.results
  if (results.length === 1) {
    const only = results[0]!
    const singleEntries = unpackAttributeEntries(only.extras, 'extras')
    for (let idx = 0; idx < singleEntries.length; idx++) {
      const item = singleEntries[idx]!
      out.push({
        id: `result:${only.id}:extras:${idx}:${item.key}`,
        key: item.key,
        value: item.value,
        origin: caseKeys.has(item.key) ? 'extras' : undefined,
      })
    }
    return out
  }

  if (results.length > 1) {
    const keyOrder: string[] = []
    const byKey = new Map<
      string,
      {
        readonly repeatIdx: number
        readonly resultID: string
        readonly qualifier: string
        readonly value: AttributeValue
        readonly occIdx: number
      }[]
    >()
    for (let rIdx = 0; rIdx < results.length; rIdx++) {
      const res = results[rIdx]!
      const repQualifier = `#${(res.repeatIndex ?? rIdx) + 1}`
      const entries = unpackAttributeEntries(res.extras, 'extras')
      for (let eIdx = 0; eIdx < entries.length; eIdx++) {
        const item = entries[eIdx]!
        let bucket = byKey.get(item.key)
        if (!bucket) {
          bucket = []
          byKey.set(item.key, bucket)
          keyOrder.push(item.key)
        }
        bucket.push({
          repeatIdx: rIdx,
          resultID: res.id,
          qualifier: repQualifier,
          value: item.value,
          occIdx: eIdx,
        })
      }
    }
    for (const key of keyOrder) {
      const occs = byKey.get(key)!
      const origin = caseKeys.has(key) ? 'extras' : undefined
      const uniqueRepeats = new Set<number>()
      for (const occ of occs) uniqueRepeats.add(occ.repeatIdx)
      const firstVal = occs[0]!.value
      const allIdentical =
        occs.length === results.length &&
        uniqueRepeats.size === results.length &&
        occs.every(o => areAttributeValuesEqual(firstVal, o.value))
      if (allIdentical) {
        out.push({
          id: `case:extras:${key}`,
          key,
          value: firstVal,
          origin,
        })
      } else {
        for (const occ of occs) {
          out.push({
            id: `repeat:${occ.resultID}:extras:${occ.occIdx}:${key}`,
            key,
            qualifier: occ.qualifier,
            value: occ.value,
            origin,
          })
        }
      }
    }
  }

  return out
}

function collectRunExtrasRows(
  run: EvalCompareMetadataInputRun,
  results: readonly EvalResult[]
): {
  readonly key: string
  readonly id: string
  readonly qualifier?: string
  readonly value: AttributeValue
}[] {
  if (results.length === 0) return []
  if (results.length === 1) {
    const only = results[0]!
    const entries = unpackAttributeEntries(only.extras, 'extras')
    const out: {
      readonly key: string
      readonly id: string
      readonly qualifier?: string
      readonly value: AttributeValue
    }[] = []
    for (let idx = 0; idx < entries.length; idx++) {
      const item = entries[idx]!
      out.push({
        key: item.key,
        id: `${run.runID}:${only.id}:${idx}:${item.key}`,
        value: item.value,
      })
    }
    return out
  }

  const keyOrder: string[] = []
  const byKey = new Map<
    string,
    {
      readonly repeatIdx: number
      readonly resultID: string
      readonly qualifier: string
      readonly value: AttributeValue
      readonly occIdx: number
    }[]
  >()
  for (let rIdx = 0; rIdx < results.length; rIdx++) {
    const res = results[rIdx]!
    const repQualifier = `#${(res.repeatIndex ?? rIdx) + 1}`
    const entries = unpackAttributeEntries(res.extras, 'extras')
    for (let eIdx = 0; eIdx < entries.length; eIdx++) {
      const item = entries[eIdx]!
      let bucket = byKey.get(item.key)
      if (!bucket) {
        bucket = []
        byKey.set(item.key, bucket)
        keyOrder.push(item.key)
      }
      bucket.push({
        repeatIdx: rIdx,
        resultID: res.id,
        qualifier: repQualifier,
        value: item.value,
        occIdx: eIdx,
      })
    }
  }

  const out: {
    readonly key: string
    readonly id: string
    readonly qualifier?: string
    readonly value: AttributeValue
  }[] = []
  for (const key of keyOrder) {
    const occs = byKey.get(key)!
    const uniqueRepeats = new Set<number>()
    for (const occ of occs) uniqueRepeats.add(occ.repeatIdx)
    const firstVal = occs[0]!.value
    const allIdentical =
      occs.length === results.length &&
      uniqueRepeats.size === results.length &&
      occs.every(o => areAttributeValuesEqual(firstVal, o.value))
    if (allIdentical) {
      out.push({
        key,
        id: `${run.runID}:extras:${key}`,
        value: firstVal,
      })
    } else {
      for (const occ of occs) {
        out.push({
          key,
          id: `${run.runID}:${occ.resultID}:${occ.occIdx}:${key}`,
          qualifier: occ.qualifier,
          value: occ.value,
        })
      }
    }
  }
  return out
}

export function buildEvalCompareStoredMetadata(
  runs: readonly EvalCompareMetadataInputRun[]
): EvalCompareMetadataGroup[] {
  let presentRunCount = 0
  const caseMetaKeys = new Set<string>()
  const groupOrder: string[] = []
  const groupsByID = new Map<
    string,
    {
      readonly id: string
      readonly key: string
      readonly origin?: string
      readonly rows: EvalCompareMetadataRow[]
    }
  >()

  const pushToGroup = (
    groupID: string,
    key: string,
    origin: string | undefined,
    row: EvalCompareMetadataRow
  ) => {
    let bucket = groupsByID.get(groupID)
    if (!bucket) {
      bucket = { id: groupID, key, origin, rows: [] }
      groupsByID.set(groupID, bucket)
      groupOrder.push(groupID)
    }
    bucket.rows.push(row)
  }

  for (const run of runs) {
    if (!run.evalCase) continue
    presentRunCount++
    const metaEntries = unpackAttributeEntries(
      run.evalCase.metadata,
      'metadata'
    )
    for (let idx = 0; idx < metaEntries.length; idx++) {
      const item = metaEntries[idx]!
      caseMetaKeys.add(item.key)
      pushToGroup(`meta:${item.key}`, item.key, undefined, {
        id: `${run.runID}:meta:${idx}:${item.key}`,
        runID: run.runID,
        label: run.label,
        isBase: run.isBase,
        value: item.value,
      })
    }
  }

  for (const run of runs) {
    if (!run.evalCase) continue
    const extrasRows = collectRunExtrasRows(run, run.evalCase.results)
    for (const item of extrasRows) {
      const origin = caseMetaKeys.has(item.key) ? 'extras' : undefined
      pushToGroup(`extras:${item.key}`, item.key, origin, {
        id: item.id,
        runID: run.runID,
        label: run.label,
        isBase: run.isBase,
        qualifier: item.qualifier,
        value: item.value,
      })
    }
  }

  const out: EvalCompareMetadataGroup[] = []
  for (const groupID of groupOrder) {
    const bucket = groupsByID.get(groupID)!
    let sharedValue: AttributeValue | null = null
    if (
      presentRunCount > 0 &&
      bucket.rows.length === presentRunCount &&
      bucket.rows.every(r => r.qualifier === undefined)
    ) {
      const firstVal = bucket.rows[0]!.value
      const distinctRuns = new Set<string>()
      let allMatch = true
      for (const row of bucket.rows) {
        distinctRuns.add(row.runID)
        if (!areAttributeValuesEqual(firstVal, row.value)) {
          allMatch = false
          break
        }
      }
      if (allMatch && distinctRuns.size === presentRunCount) {
        sharedValue = firstVal
      }
    }
    out.push({
      id: bucket.id,
      key: bucket.key,
      origin: bucket.origin,
      sharedValue,
      rows: bucket.rows,
    })
  }
  return out
}

function serializeAttributeValueToPlainJSON(value: AttributeValue): string {
  switch (value.kind) {
    case 'empty':
      return 'null'
    case 'string':
    case 'bytes':
      return JSON.stringify(value.value)
    case 'bool':
      return value.value ? 'true' : 'false'
    case 'int64':
      return JSON.stringify(value.value.toString())
    case 'double':
      return Number.isFinite(value.value)
        ? Object.is(value.value, -0)
          ? '-0'
          : String(value.value)
        : JSON.stringify(String(value.value))
    case 'array':
      return `[${value.value.map(serializeAttributeValueToPlainJSON).join(',')}]`
    case 'map':
      return `{${value.value
        .map(
          entry =>
            `${JSON.stringify(entry.key)}:${serializeAttributeValueToPlainJSON(entry.value)}`
        )
        .join(',')}}`
  }
}

export function formatJsonObject(entries: readonly [string, string][]): string {
  return `{${entries.map(([k, v]) => `${JSON.stringify(k)}:${v}`).join(',')}}`
}

export function serializeNullableString(val: string | null): string {
  return val === null ? 'null' : JSON.stringify(val)
}

export function serializeNullableBigInt(val: bigint | null): string {
  return val === null ? 'null' : JSON.stringify(val.toString())
}

export function serializeNullableNumber(val: number | null): string {
  return val === null || !Number.isFinite(val) ? 'null' : String(val)
}

export function serializeNullableBool(val: boolean | null): string {
  return val === null ? 'null' : val ? 'true' : 'false'
}

export function serializeOptionalAttribute(val: AttributeValue | null): string {
  return val === null ? 'null' : serializeAttributeValueToPlainJSON(val)
}

export function serializeGradeJSON(grade: EvalGrade): string {
  return formatJsonObject([
    ['id', JSON.stringify(grade.id)],
    ['name', JSON.stringify(grade.name)],
    ['passed', serializeNullableBool(grade.passed)],
    ['score', serializeNullableNumber(grade.score)],
    ['explanation', serializeNullableString(grade.explanation)],
  ])
}

export function serializeStepJSON(step: EvalStep): string {
  return formatJsonObject([
    ['id', JSON.stringify(step.id)],
    ['ordinal', serializeNullableNumber(step.ordinal)],
    ['kind', serializeNullableString(step.kind)],
    ['name', serializeNullableString(step.name)],
    ['status', serializeNullableString(step.status)],
    ['errorMessage', serializeNullableString(step.errorMessage)],
    ['input', serializeOptionalAttribute(step.input)],
    ['output', serializeOptionalAttribute(step.output)],
    ['duration', serializeNullableBigInt(step.duration)],
    ['inputTokens', serializeNullableBigInt(step.inputTokens)],
    ['outputTokens', serializeNullableBigInt(step.outputTokens)],
    ['totalTokens', serializeNullableBigInt(step.totalTokens)],
    ['cost', serializeNullableNumber(step.cost)],
    ['costCurrency', serializeNullableString(step.costCurrency)],
    ['extras', serializeOptionalAttribute(step.extras)],
  ])
}

export function serializeResultJSON(result: EvalResult): string {
  return formatJsonObject([
    ['id', JSON.stringify(result.id)],
    ['caseID', JSON.stringify(result.caseID)],
    ['repeatIndex', serializeNullableNumber(result.repeatIndex)],
    ['status', serializeNullableString(result.status)],
    ['errorMessage', serializeNullableString(result.errorMessage)],
    ['output', serializeOptionalAttribute(result.output)],
    ['duration', serializeNullableBigInt(result.duration)],
    ['inputTokens', serializeNullableBigInt(result.inputTokens)],
    ['outputTokens', serializeNullableBigInt(result.outputTokens)],
    ['totalTokens', serializeNullableBigInt(result.totalTokens)],
    ['cost', serializeNullableNumber(result.cost)],
    ['costCurrency', serializeNullableString(result.costCurrency)],
    ['toolCallCount', serializeNullableNumber(result.toolCallCount)],
    ['grades', `[${result.grades.map(serializeGradeJSON).join(',')}]`],
    ['steps', `[${result.steps.map(serializeStepJSON).join(',')}]`],
  ])
}

export function serializeCaseJSON(evalCase: EvalCase): string {
  return formatJsonObject([
    ['id', JSON.stringify(evalCase.id)],
    ['sourceCaseID', serializeNullableString(evalCase.sourceCaseID)],
    ['ordinal', serializeNullableNumber(evalCase.ordinal)],
    ['name', serializeNullableString(evalCase.name)],
    ['input', serializeOptionalAttribute(evalCase.input)],
    ['target', serializeOptionalAttribute(evalCase.target)],
    ['metadata', serializeOptionalAttribute(evalCase.metadata)],
    ['toolCallCount', String(evalCase.toolCallCount)],
    ['results', `[${evalCase.results.map(serializeResultJSON).join(',')}]`],
  ])
}

export function serializeEvalSelectionJSON(
  selection: EvalDetailSelection
): string {
  const raw = (() => {
    switch (selection.kind) {
      case 'case':
        return formatJsonObject([
          ['runID', JSON.stringify(selection.run.id)],
          ['evaluation', JSON.stringify(selection.run.dataset)],
          ['model', serializeNullableString(selection.run.model)],
          ['agent', serializeNullableString(selection.run.agent)],
          ['case', serializeCaseJSON(selection.evalCase)],
        ])
      case 'repeat':
        return formatJsonObject([
          ['runID', JSON.stringify(selection.run.id)],
          ['evaluation', JSON.stringify(selection.run.dataset)],
          ['model', serializeNullableString(selection.run.model)],
          ['agent', serializeNullableString(selection.run.agent)],
          ['caseID', JSON.stringify(selection.evalCase.id)],
          [
            'sourceCaseID',
            serializeNullableString(selection.evalCase.sourceCaseID),
          ],
          ['caseName', serializeNullableString(selection.evalCase.name)],
          ['input', serializeOptionalAttribute(selection.evalCase.input)],
          ['target', serializeOptionalAttribute(selection.evalCase.target)],
          ['result', serializeResultJSON(selection.result)],
        ])
      case 'step':
        return formatJsonObject([
          ['runID', JSON.stringify(selection.run.id)],
          ['caseID', JSON.stringify(selection.evalCase.id)],
          ['resultID', JSON.stringify(selection.result.id)],
          ['step', serializeStepJSON(selection.step)],
        ])
    }
  })()
  // Pretty-print using JSON.parse -> JSON.stringify on the already-safe JSON string.
  return JSON.stringify(JSON.parse(raw), null, 2)
}

export function evalSelectionDownloadFilename(
  selection: EvalDetailSelection
): string {
  switch (selection.kind) {
    case 'case':
      return `eval-case-${selection.evalCase.id}.json`
    case 'repeat':
      return `eval-result-${selection.result.id}.json`
    case 'step':
      return `eval-step-${selection.step.id}.json`
  }
}

const REPEAT_SHADE_STEPS: readonly {
  readonly weight: number
  readonly target: 'base-100' | 'base-content'
}[] = [
  { weight: 100, target: 'base-100' },
  { weight: 74, target: 'base-100' },
  { weight: 78, target: 'base-content' },
  { weight: 56, target: 'base-100' },
  { weight: 62, target: 'base-content' },
]

/**
 * Derive distinct lightness and tint steps from a single run's colour for repeat
 * trials so multi-trial cases stay visually tied to one run.
 */
export function deriveRepeatTrialColor(
  runColor: string,
  repeatOrder: number
): string {
  const index = Math.max(0, Math.trunc(repeatOrder))
  if (index === 0) return runColor
  if (index < REPEAT_SHADE_STEPS.length) {
    const step = REPEAT_SHADE_STEPS[index]!
    return `color-mix(in oklch, ${runColor} ${step.weight}%, var(--color-${step.target}))`
  }
  const tier = Math.floor((index - REPEAT_SHADE_STEPS.length) / 2)
  const weight = Math.max(38, 48 - tier * 8)
  const target = index % 2 === 1 ? 'base-100' : 'base-content'
  return `color-mix(in oklch, ${runColor} ${weight}%, var(--color-${target}))`
}

export type SplitSharedPromptPrefixResult = {
  readonly prefix: string
  readonly body: string
}

const MIN_SHARED_PROMPT_PREFIX_NORM_CHARS = 80
const PREVIEW_TRUNCATION_MIN_NORM_CHARS = 250
const MAX_CLOSING_CONTEXT_TAG_OFFSET = 1500
const SHARED_CONTEXT_CLOSE_RE =
  /<\/(?:context|system|instructions|prompt|preamble|background|rubric)>\s*(?:\r?\n\r?\n)/i

type NormalizedOffsetMap = {
  readonly normalized: string
  readonly endOffsets: readonly number[]
}

function buildNormalizedOffsetMap(text: string): NormalizedOffsetMap {
  let normalized = ''
  const endOffsets: number[] = []
  let i = 0
  while (i < text.length && /\s/.test(text[i]!)) {
    i++
  }
  while (i < text.length) {
    const ch = text[i]!
    if (/\s/.test(ch)) {
      let end = i + 1
      while (end < text.length && /\s/.test(text[end]!)) {
        end++
      }
      normalized += ' '
      endOffsets.push(end)
      i = end
    } else {
      normalized += ch
      endOffsets.push(i + 1)
      i++
    }
  }
  return { normalized, endOffsets }
}

function normalizedCommonPrefixLen(a: string, b: string): number {
  const limit = Math.min(a.length, b.length)
  let i = 0
  while (i < limit && a.charCodeAt(i) === b.charCodeAt(i)) {
    i++
  }
  return i
}

function finalizePromptPrefixSplit(
  fullInput: string,
  splitStart: number,
  bodyStart: number
): SplitSharedPromptPrefixResult | null {
  const prefix = fullInput.slice(0, splitStart).trimEnd()
  const body = fullInput.slice(bodyStart).replace(/^(?:\r?\n)+/, '')
  if (!prefix || !body.trim()) return null
  if (
    buildNormalizedOffsetMap(prefix).normalized.length <
    MIN_SHARED_PROMPT_PREFIX_NORM_CHARS
  ) {
    return null
  }
  return { prefix, body }
}

function snapBackToParagraphBreak(
  fullInput: string,
  matchedEndOffset: number
): SplitSharedPromptPrefixResult | null {
  const window = fullInput.slice(0, matchedEndOffset)
  const lfIdx = window.lastIndexOf('\n\n')
  const crlfIdx = window.lastIndexOf('\r\n\r\n')
  if (crlfIdx >= lfIdx && crlfIdx !== -1) {
    return finalizePromptPrefixSplit(fullInput, crlfIdx, crlfIdx + 4)
  }
  if (lfIdx !== -1) {
    return finalizePromptPrefixSplit(fullInput, lfIdx, lfIdx + 2)
  }
  return null
}

function findClosingTagPrefixSplit(
  fullInput: string
): SplitSharedPromptPrefixResult | null {
  const head = fullInput.slice(0, MAX_CLOSING_CONTEXT_TAG_OFFSET)
  const openMatch = /^\s*<([a-zA-Z][\w:-]*)(?:\s[^>]*)?>/.exec(head)
  if (openMatch) {
    const closeToken = `</${openMatch[1]}>`
    const closeIdx = head.indexOf(closeToken, openMatch[0].length)
    if (closeIdx !== -1) {
      const afterClose = closeIdx + closeToken.length
      const sepMatch = /^\s*(?:\r?\n\r?\n)/.exec(head.slice(afterClose))
      if (sepMatch) {
        return finalizePromptPrefixSplit(
          fullInput,
          afterClose,
          afterClose + sepMatch[0].length
        )
      }
    }
  }
  const tagMatch = SHARED_CONTEXT_CLOSE_RE.exec(head)
  if (tagMatch) {
    const closeTagEnd = tagMatch.index + tagMatch[0].indexOf('>') + 1
    const splitEnd = tagMatch.index + tagMatch[0].length
    return finalizePromptPrefixSplit(fullInput, closeTagEnd, splitEnd)
  }
  return null
}

type StrippedPreview = {
  readonly text: string
  readonly truncated: boolean
}

function stripTrailingPreviewEllipsis(raw: string): StrippedPreview {
  const trimmed = raw.trimEnd()
  if (trimmed.endsWith('…')) {
    return { text: trimmed.slice(0, -1).trimEnd(), truncated: true }
  }
  if (trimmed.endsWith('...')) {
    return { text: trimmed.slice(0, -3).trimEnd(), truncated: true }
  }
  return { text: trimmed, truncated: trimmed.length >= 260 }
}

export type PromptPrefixContext = {
  readonly fullInputs: readonly string[]
  readonly previews: readonly string[]
}

/**
 * Splits a shared prompt context header out of a test-case input when at least
 * two sibling cases share a leading normalized prefix of >= 80 characters and
 * a non-empty case body remains after splitting.
 */
export function splitSharedCasePromptPrefix(
  fullInput: string,
  context: PromptPrefixContext
): SplitSharedPromptPrefixResult | null {
  if (!fullInput || !fullInput.trim()) return null
  const fullMap = buildNormalizedOffsetMap(fullInput)
  if (fullMap.normalized.length < MIN_SHARED_PROMPT_PREFIX_NORM_CHARS) {
    return null
  }

  if (context.fullInputs.length >= 2) {
    const matches: { readonly raw: string; readonly commonLen: number }[] = []
    for (const candidate of context.fullInputs) {
      const candNorm = buildNormalizedOffsetMap(candidate).normalized
      const commonLen = normalizedCommonPrefixLen(fullMap.normalized, candNorm)
      if (commonLen >= MIN_SHARED_PROMPT_PREFIX_NORM_CHARS) {
        matches.push({ raw: candidate, commonLen })
      }
    }
    if (matches.length >= 2) {
      const siblingMatches = matches.filter(item => item.raw !== fullInput)
      if (siblingMatches.length === 0) return null
      const minCommonLen = Math.min(...siblingMatches.map(m => m.commonLen))
      const matchedEnd = fullMap.endOffsets[minCommonLen - 1] ?? 0
      return snapBackToParagraphBreak(fullInput, matchedEnd)
    }
  }

  if (context.previews.length >= 2) {
    const matchingPreviews: {
      readonly commonLen: number
      readonly truncated: boolean
    }[] = []
    for (const preview of context.previews) {
      const { text, truncated } = stripTrailingPreviewEllipsis(preview)
      const prevNorm = buildNormalizedOffsetMap(text).normalized
      const commonLen = normalizedCommonPrefixLen(fullMap.normalized, prevNorm)
      if (commonLen >= MIN_SHARED_PROMPT_PREFIX_NORM_CHARS) {
        matchingPreviews.push({ commonLen, truncated })
      }
    }
    if (matchingPreviews.length >= 2) {
      const matchedNormLen = Math.min(
        ...matchingPreviews.map(item => item.commonLen)
      )
      const matchedEnd = fullMap.endOffsets[matchedNormLen - 1] ?? 0
      const hitTruncation =
        matchedNormLen >= PREVIEW_TRUNCATION_MIN_NORM_CHARS ||
        matchingPreviews.some(item => item.truncated)
      if (hitTruncation) {
        const tagSplit = findClosingTagPrefixSplit(fullInput)
        if (tagSplit) return tagSplit
      }
      return snapBackToParagraphBreak(fullInput, matchedEnd)
    }
  }

  return null
}
