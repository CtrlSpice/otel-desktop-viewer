import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import { formatDuration } from '@/utils/time'
import {
  formatEvalCost,
  formatEvalScore,
  type EvalSemanticDot,
} from '../eval-format'
import { foldRetryLoops, type EvalRetryLoop } from '../eval-steps'
import {
  caseDisplayName,
  caseOutcomeDot,
  computeCaseGraderCell,
  computeResultGraderCell,
  evalCaseRowID,
  evalRepeatLoopPrefix,
  evalRepeatRowID,
  evalSingleLoopPrefix,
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
      readonly kind: 'loop'
      readonly run: EvalRunDetail
      readonly evalCase: EvalCase
      readonly caseIndex: number
      readonly result: EvalResult
      readonly loop: EvalRetryLoop
    }
  | {
      readonly kind: 'step'
      readonly run: EvalRunDetail
      readonly evalCase: EvalCase
      readonly caseIndex: number
      readonly result: EvalResult
      readonly step: EvalStep
    }

export type EvalDetailHeader = {
  readonly title: string
  readonly subtitle: string
  readonly qualifier: string
  readonly dot: EvalSemanticDot
  readonly badgeText: string
}

export type EvalTraceRef = {
  readonly traceID: string
  readonly spanID: string | null
}

export type EvalDetailGraderRow = {
  readonly id: string
  readonly name: string
  readonly dot: EvalSemanticDot
  readonly scoreText: string
  readonly verdictText: string
  readonly explanation: string | null
  readonly traceRef?: EvalTraceRef | null
}

export type EvalMetadataField = {
  readonly id: string
  readonly key: string
  readonly qualifier?: string
  readonly type?: string
  readonly value: string
  readonly traceID?: string
  readonly spanID?: string | null
}

export function atomicTraceRef(
  record:
    | {
        readonly traceID: string | null
        readonly spanID?: string | null
      }
    | null
    | undefined
): EvalTraceRef | null {
  const traceID = record?.traceID?.trim()
  if (!traceID) return null
  return {
    traceID,
    spanID: record?.spanID?.trim() || null,
  }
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
  if (selection.kind === 'loop') {
    const steps = selection.loop.steps
    if (steps.length > 0) {
      const firstTraceID = steps[0]!.step.traceID?.trim() || ''
      if (
        firstTraceID &&
        steps.every(
          entry => (entry.step.traceID?.trim() || '') === firstTraceID
        )
      ) {
        if (steps.length === 1) {
          return atomicTraceRef(steps[0]!.step)
        }
        return { traceID: firstTraceID, spanID: null }
      }
    }
    return atomicTraceRef(selection.result) ?? atomicTraceRef(selection.run)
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
      const loopPrefix = evalSingleLoopPrefix(evalCase.id, result.id)
      if (selectedRowID.startsWith(`${loopPrefix}:`)) {
        const folded = foldRetryLoops(result.steps, loopPrefix)
        const matched = folded.find(
          item => item.kind === 'loop' && item.loop.key === selectedRowID
        )
        if (matched && matched.kind === 'loop') {
          return {
            kind: 'loop',
            run,
            evalCase,
            caseIndex,
            result,
            loop: matched.loop,
          }
        }
      }
      for (const step of result.steps) {
        if (selectedRowID === evalStepRowID(caseKey, step.id)) {
          return { kind: 'step', run, evalCase, caseIndex, result, step }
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
      const repLoopPrefix = evalRepeatLoopPrefix(evalCase.id, result.id)
      if (selectedRowID.startsWith(`${repLoopPrefix}:`)) {
        const folded = foldRetryLoops(result.steps, repLoopPrefix)
        const matched = folded.find(
          item => item.kind === 'loop' && item.loop.key === selectedRowID
        )
        if (matched && matched.kind === 'loop') {
          return {
            kind: 'loop',
            run,
            evalCase,
            caseIndex,
            result,
            loop: matched.loop,
          }
        }
      }
      for (const step of result.steps) {
        if (selectedRowID === evalStepRowID(repKey, step.id)) {
          return { kind: 'step', run, evalCase, caseIndex, result, step }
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
  if (selection.kind === 'loop') {
    if (selection.loop.errCount === 0) {
      return {
        title: selection.loop.toolName,
        subtitle: '',
        qualifier: `${selection.loop.turnCount} turns · Steps ${selection.loop.startIndex + 1} to ${selection.loop.endIndex + 1}`,
        dot: 'none',
        badgeText: '',
      }
    }
    return {
      title: selection.loop.toolName,
      subtitle: `retry loop · ${selection.loop.errCount} failed`,
      qualifier: '',
      dot: 'fail',
      badgeText: `Steps ${selection.loop.startIndex + 1} - ${selection.loop.endIndex + 1}`,
    }
  }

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

export function formatTokenBreakdown(
  totalTokens: bigint | null,
  inputTokens: bigint | null,
  outputTokens: bigint | null
): string | null {
  const effectiveTotal =
    totalTokens ??
    (inputTokens !== null || outputTokens !== null
      ? (inputTokens ?? 0n) + (outputTokens ?? 0n)
      : null)
  if (effectiveTotal === null) return null

  const totalLabel = effectiveTotal.toLocaleString()
  if (inputTokens === null && outputTokens === null) {
    return totalLabel
  }
  const parts: string[] = []
  if (inputTokens !== null) parts.push(`${inputTokens.toLocaleString()} in`)
  if (outputTokens !== null) parts.push(`${outputTokens.toLocaleString()} out`)
  return `${totalLabel} (${parts.join(' / ')})`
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

export function buildEvalDetailMetadata(
  selection: EvalDetailSelection
): EvalMetadataField[] {
  const fields: EvalMetadataField[] = []

  if (selection.kind === 'loop') {
    const { loop, result, run } = selection
    if (loop.durationNs !== null) {
      fields.push({
        id: 'duration',
        key: 'duration',
        value: formatDuration(loop.durationNs),
      })
    }
    if (loop.toolCallCount > 0) {
      fields.push({
        id: 'Tool calls',
        key: 'Tool calls',
        value: String(loop.toolCallCount),
      })
    }
    const tokens = formatTokenBreakdown(loop.totalTokens, null, null)
    if (tokens) {
      fields.push({ id: 'total_tokens', key: 'total_tokens', value: tokens })
    }
    const cost = formatSingleCost(
      loop.cost,
      loop.costCurrency ?? result.costCurrency ?? run.costCurrency
    )
    if (cost) {
      fields.push({ id: 'cost', key: 'cost', value: cost })
    }
    const traceRef = resolveEvalSelectionTraceRef(selection)
    if (traceRef) {
      fields.push({
        id: 'trace_id',
        key: 'trace_id',
        value: traceRef.traceID,
        traceID: traceRef.traceID,
        spanID: traceRef.spanID,
      })
    }
    return fields
  }

  if (selection.kind === 'step') {
    const { step } = selection
    if (step.duration !== null) {
      fields.push({
        id: 'duration',
        key: 'duration',
        value: formatDuration(step.duration),
      })
    }
    const tokens = formatTokenBreakdown(
      step.totalTokens,
      step.inputTokens,
      step.outputTokens
    )
    if (tokens) {
      fields.push({ id: 'total_tokens', key: 'total_tokens', value: tokens })
    }
    const cost = formatSingleCost(
      step.cost,
      step.costCurrency ?? selection.run.costCurrency
    )
    if (cost) {
      fields.push({ id: 'cost', key: 'cost', value: cost })
    }
    const traceRef =
      atomicTraceRef(step) ??
      atomicTraceRef(selection.result) ??
      atomicTraceRef(selection.run)
    if (traceRef) {
      fields.push({
        id: 'trace_id',
        key: 'trace_id',
        value: traceRef.traceID,
        traceID: traceRef.traceID,
        spanID: traceRef.spanID,
      })
    }
    return fields
  }

  const { run, evalCase } = selection
  const singleResult =
    selection.kind === 'repeat'
      ? selection.result
      : evalCase.results.length === 1
        ? evalCase.results[0]
        : null

  const duration = singleResult
    ? singleResult.duration
    : sumBigIntField(evalCase.results, r => r.duration)
  if (duration !== null) {
    fields.push({
      id: 'duration',
      key: 'duration',
      value: formatDuration(duration),
    })
  }

  const toolCalls = singleResult
    ? singleResult.toolCallCount
    : evalCase.toolCallCount
  const hasToolError = singleResult
    ? singleResult.hasToolError
    : evalCase.hasToolError
  if (toolCalls > 0 || hasToolError) {
    fields.push({
      id: 'Tool calls',
      key: 'Tool calls',
      value: String(toolCalls),
    })
  }

  const totalTokens = singleResult
    ? singleResult.totalTokens
    : sumBigIntField(evalCase.results, r => r.totalTokens)
  const inputTokens = singleResult
    ? singleResult.inputTokens
    : sumBigIntField(evalCase.results, r => r.inputTokens)
  const outputTokens = singleResult
    ? singleResult.outputTokens
    : sumBigIntField(evalCase.results, r => r.outputTokens)
  const tokens = formatTokenBreakdown(totalTokens, inputTokens, outputTokens)
  if (tokens) {
    fields.push({ id: 'total_tokens', key: 'total_tokens', value: tokens })
  }

  const costData = singleResult
    ? {
        cost: singleResult.cost,
        currency: singleResult.costCurrency ?? run.costCurrency,
      }
    : (() => {
        const summed = sumCaseCostWithCurrency(evalCase.results)
        return {
          cost: summed.cost,
          currency: summed.currency ?? run.costCurrency,
        }
      })()
  const cost = formatSingleCost(costData.cost, costData.currency)
  if (cost) {
    fields.push({ id: 'cost', key: 'cost', value: cost })
  }

  if (singleResult) {
    const traceRef = atomicTraceRef(singleResult) ?? atomicTraceRef(run)
    if (traceRef) {
      fields.push({
        id: 'trace_id',
        key: 'trace_id',
        value: traceRef.traceID,
        traceID: traceRef.traceID,
        spanID: traceRef.spanID,
      })
    }
  } else {
    let anyResultTrace = false
    for (let idx = 0; idx < evalCase.results.length; idx++) {
      const res = evalCase.results[idx]
      const resultTraceRef = atomicTraceRef(res)
      if (resultTraceRef) {
        anyResultTrace = true
        fields.push({
          id: `trace_id:${res.id}`,
          key: 'trace_id',
          qualifier: `#${(res.repeatIndex ?? idx) + 1}`,
          value: resultTraceRef.traceID,
          traceID: resultTraceRef.traceID,
          spanID: resultTraceRef.spanID,
        })
      }
    }
    if (!anyResultTrace) {
      const runTraceRef = atomicTraceRef(run)
      if (runTraceRef) {
        fields.push({
          id: 'trace_id',
          key: 'trace_id',
          value: runTraceRef.traceID,
          traceID: runTraceRef.traceID,
          spanID: runTraceRef.spanID,
        })
      }
    }
  }

  if (evalCase.sourceCaseID?.trim()) {
    fields.push({
      id: 'source_case_id',
      key: 'source_case_id',
      type: 'string',
      value: evalCase.sourceCaseID.trim(),
    })
  }
  if (run.dataset.trim()) {
    fields.push({
      id: 'evaluation',
      key: 'evaluation',
      type: 'string',
      value: run.dataset.trim(),
    })
  }
  if (run.model?.trim()) {
    fields.push({
      id: 'model',
      key: 'model',
      type: 'string',
      value: run.model.trim(),
    })
  }
  if (run.agent?.trim()) {
    fields.push({
      id: 'agent',
      key: 'agent',
      type: 'string',
      value: run.agent.trim(),
    })
  }
  return fields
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
      case 'loop':
        return formatJsonObject([
          ['runID', JSON.stringify(selection.run.id)],
          ['caseID', JSON.stringify(selection.evalCase.id)],
          ['resultID', JSON.stringify(selection.result.id)],
          ['toolName', JSON.stringify(selection.loop.toolName)],
          ['failedCount', String(selection.loop.errCount)],
          [
            'steps',
            `[${selection.loop.steps.map(item => serializeStepJSON(item.step)).join(',')}]`,
          ],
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
    case 'loop':
      return `eval-loop-${selection.evalCase.id}-${selection.loop.startIndex + 1}.json`
    case 'step':
      return `eval-step-${selection.step.id}.json`
  }
}
