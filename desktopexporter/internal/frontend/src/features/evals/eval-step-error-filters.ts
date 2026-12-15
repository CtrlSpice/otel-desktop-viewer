import type { SyntaxNode } from '@lezer/common'
import {
  usesFieldToken,
  type FieldDefinition,
  type QueryNode,
} from '@/search/model'
import type {
  EvalErrorPatternFacet,
  EvalResult,
  EvalStep,
  EvalStepErrorMatch,
  EvalToolErrorFacet,
} from '@/types/eval-types'
import { parser } from '@/components/shared/Search/codemirror/query.parser'
import { parseSearchRequest } from '@/components/shared/Search/queryParser'
import { quoteQueryString } from '@/components/shared/Search/query-literals'
import {
  isEvalStepFailed,
  type BuildPhaseCapsulesOptions,
  type EvalFocusedStep,
} from './eval-steps'

export type EvalStepErrorSelection = {
  readonly selectedToolKeys: ReadonlySet<string>
  readonly selectedPatternKeys: ReadonlySet<string>
}

export type EvalSingleRunFocusTargetInput = {
  readonly runID: string
  readonly visibleCases: readonly { readonly id: string }[]
  readonly selection: EvalStepErrorSelection
  readonly matches: readonly EvalStepErrorMatch[]
  readonly nonce: number
  readonly preferredCaseID?: string | null
  readonly preferredResultID?: string | null
}

export type EvalCompareFocusTargetInput = {
  readonly compareKey: string
  readonly baseRunID: string | null
  readonly runIDsInOrder: readonly string[]
  readonly regressedRunIDs: ReadonlySet<string>
  readonly failingRunIDs: ReadonlySet<string>
  readonly selection: EvalStepErrorSelection
  readonly matches: readonly EvalStepErrorMatch[]
  readonly nonce: number
  readonly preferredRunID?: string | null
}

export type EvalDrawerFilterKind =
  'tool' | 'toolKind' | 'toolGroup' | 'errorPattern' | 'hasError'

export type EvalDrawerParsedFacet =
  | {
      readonly kind: 'tool' | 'toolKind' | 'errorPattern' | 'hasError'
      readonly values: readonly string[]
    }
  | {
      readonly kind: 'toolGroup'
      readonly values: readonly string[]
      readonly kindValues: readonly string[]
    }

export type EvalDrawerTerm = {
  readonly text: string
  readonly node: QueryNode | null
  readonly facet: EvalDrawerParsedFacet | null
}

export type EvalDrawerFacetState = {
  readonly values: readonly string[]
  readonly custom: boolean
}

export type EvalDrawerStepFilterState = {
  readonly terms: readonly EvalDrawerTerm[]
  readonly suffix: string
  readonly predicateText: string
  readonly editable: boolean
  readonly tool: EvalDrawerFacetState
  readonly toolKind: EvalDrawerFacetState
  readonly errorPattern: EvalDrawerFacetState
  readonly hasError: boolean
}

export type EvalDrawerStepFilterUpdate = {
  readonly toolNames: readonly string[]
  readonly toolKinds?: readonly string[]
  readonly errorPatterns: readonly string[]
}

export const EMPTY_STEP_ERROR_SELECTION: EvalStepErrorSelection = {
  selectedToolKeys: new Set<string>(),
  selectedPatternKeys: new Set<string>(),
}

export function normalizeEvalStepToolKind(
  kind: string | null | undefined
): string {
  const normalized = kind?.trim().toLowerCase() ?? ''
  return normalized || 'unknown'
}

export function normalizeEvalStepToolName(
  name: string | null | undefined,
  kind: string | null | undefined
): string {
  const trimmed = name?.trim() ?? ''
  if (trimmed) return trimmed
  const normalizedKind = kind?.trim().toLowerCase() ?? ''
  return normalizedKind || 'step'
}

export function evalStepToolKey(
  kind: string | null | undefined,
  name: string | null | undefined
): string {
  return `${normalizeEvalStepToolKind(kind)}\0${normalizeEvalStepToolName(name, kind)}`
}

export function hasActiveStepErrorFilter(
  selection: EvalStepErrorSelection
): boolean {
  return (
    selection.selectedToolKeys.size > 0 ||
    selection.selectedPatternKeys.size > 0
  )
}

export function filterStepErrorMatches(
  matches: readonly EvalStepErrorMatch[],
  selection: EvalStepErrorSelection
): readonly EvalStepErrorMatch[] {
  if (!hasActiveStepErrorFilter(selection)) return matches
  const out: EvalStepErrorMatch[] = []
  for (const match of matches) {
    if (
      selection.selectedToolKeys.size > 0 &&
      !selection.selectedToolKeys.has(
        evalStepToolKey(match.stepKind, match.stepName)
      )
    ) {
      continue
    }
    if (
      selection.selectedPatternKeys.size > 0 &&
      !selection.selectedPatternKeys.has(match.patternKey)
    ) {
      continue
    }
    out.push(match)
  }
  return out
}

export function collectMatchingSingleRunCaseIDs(
  matches: readonly EvalStepErrorMatch[],
  selection: EvalStepErrorSelection,
  runID?: string | null
): ReadonlySet<string> | null {
  if (!hasActiveStepErrorFilter(selection)) return null
  const out = new Set<string>()
  for (const match of filterStepErrorMatches(matches, selection)) {
    if (runID && match.runID !== runID) continue
    out.add(match.caseID)
  }
  return out
}

export function collectMatchingCompareKeys(
  matches: readonly EvalStepErrorMatch[],
  selection: EvalStepErrorSelection
): ReadonlySet<string> | null {
  if (!hasActiveStepErrorFilter(selection)) return null
  const out = new Set<string>()
  for (const match of filterStepErrorMatches(matches, selection)) {
    out.add(match.compareKey || match.caseID)
  }
  return out
}

export function doesStepMatchErrorFilter(
  step: EvalStep,
  selection: EvalStepErrorSelection
): boolean {
  if (!hasActiveStepErrorFilter(selection)) return true
  if (!isEvalStepFailed(step)) return false
  if (selection.selectedToolKeys.size > 0) {
    if (
      !selection.selectedToolKeys.has(evalStepToolKey(step.kind, step.name))
    ) {
      return false
    }
  }
  if (selection.selectedPatternKeys.size > 0) {
    const patternKey = step.errorPatternKey?.trim() ?? ''
    if (!patternKey || !selection.selectedPatternKeys.has(patternKey)) {
      return false
    }
  }
  return true
}

export type EvalStepErrorScope = {
  readonly runID?: string
  readonly caseID?: string
  readonly compareKey?: string
  readonly resultID?: string | null
}

export type EvalUnhydratedStepErrorInfo = {
  readonly errorOrders: readonly number[]
  readonly matchedErrorOrders: ReadonlySet<number> | null
}

function matchesFacetScope(
  match: EvalStepErrorMatch,
  scope?: EvalStepErrorScope
): boolean {
  if (!scope) return true
  if (scope.runID && match.runID !== scope.runID) return false
  if (scope.resultID && match.resultID !== scope.resultID) return false
  if (scope.caseID || scope.compareKey) {
    const matchCompareKey = match.compareKey || match.caseID
    const matchesCase = Boolean(scope.caseID && match.caseID === scope.caseID)
    const matchesCompare = Boolean(
      scope.compareKey && matchCompareKey === scope.compareKey
    )
    if (!matchesCase && !matchesCompare) return false
  }
  return true
}

export function collectUnhydratedStepErrorInfo(
  matches: readonly EvalStepErrorMatch[],
  selection: EvalStepErrorSelection,
  scope?: EvalStepErrorScope
): EvalUnhydratedStepErrorInfo {
  const stepErrorActive = hasActiveStepErrorFilter(selection)
  const errorOrderSet = new Set<number>()
  const matchedOrderSet = stepErrorActive ? new Set<number>() : null
  for (const match of matches) {
    if (!matchesFacetScope(match, scope)) continue
    if (Number.isFinite(match.firstStepOrder) && match.firstStepOrder >= 0) {
      const order = Math.trunc(match.firstStepOrder)
      errorOrderSet.add(order)
      if (matchedOrderSet) {
        const matchesTool =
          selection.selectedToolKeys.size === 0 ||
          selection.selectedToolKeys.has(
            evalStepToolKey(match.stepKind, match.stepName)
          )
        const matchesPattern =
          selection.selectedPatternKeys.size === 0 ||
          selection.selectedPatternKeys.has(match.patternKey)
        if (matchesTool && matchesPattern) {
          matchedOrderSet.add(order)
        }
      }
    }
  }
  return {
    errorOrders: [...errorOrderSet].sort((left, right) => left - right),
    matchedErrorOrders: matchedOrderSet,
  }
}

export function collectMatchedStepIDs(
  steps: readonly EvalStep[],
  selection: EvalStepErrorSelection,
  matches: readonly EvalStepErrorMatch[] = [],
  scope?: EvalStepErrorScope
): ReadonlySet<string> | null {
  if (!hasActiveStepErrorFilter(selection)) return null
  const activeMatches = filterStepErrorMatches(matches, selection)
  const filteredMatches = scope
    ? activeMatches.filter(match => matchesFacetScope(match, scope))
    : activeMatches
  const matchFirstStepIDs = new Set<string>()
  for (const match of filteredMatches) {
    if (match.firstStepID) matchFirstStepIDs.add(match.firstStepID)
  }

  const out = new Set<string>()
  for (const step of steps) {
    if (!isEvalStepFailed(step)) continue
    if (selection.selectedToolKeys.size > 0) {
      if (
        !selection.selectedToolKeys.has(evalStepToolKey(step.kind, step.name))
      ) {
        continue
      }
    }
    if (selection.selectedPatternKeys.size > 0) {
      const patternKey = step.errorPatternKey?.trim() ?? ''
      if (patternKey) {
        if (!selection.selectedPatternKeys.has(patternKey)) continue
      } else if (!matchFirstStepIDs.has(step.id)) {
        continue
      }
    }
    out.add(step.id)
  }

  // Fallback for lightweight run views when errorPatternKey is omitted
  for (const id of matchFirstStepIDs) {
    if (steps.some(step => step.id === id)) out.add(id)
  }
  return out
}

export function buildResultErrorTickOptions(
  res: Pick<EvalResult, 'steps' | 'turnMask' | 'stepCount' | 'turnCount'>,
  turnCount: number,
  hasErrorFallback: boolean,
  selection: EvalStepErrorSelection,
  matches: readonly EvalStepErrorMatch[] = [],
  scope?: EvalStepErrorScope
): BuildPhaseCapsulesOptions {
  if (res.steps.length > 0) {
    const matchedStepIDs = hasActiveStepErrorFilter(selection)
      ? collectMatchedStepIDs(res.steps, selection, matches, scope)
      : null
    return {
      turnCount,
      turnMask: res.turnMask,
      stepCount: res.stepCount,
      steps: res.steps,
      matchedStepIDs,
      hasErrorFallback,
    }
  }
  const unhydrated = collectUnhydratedStepErrorInfo(matches, selection, scope)
  return {
    turnCount,
    turnMask: res.turnMask,
    stepCount: res.stepCount,
    steps: [],
    unhydratedErrorOrders: unhydrated.errorOrders,
    matchedErrorOrders: unhydrated.matchedErrorOrders,
    hasErrorFallback,
  }
}

function compareMatchOrder(
  left: EvalStepErrorMatch,
  right: EvalStepErrorMatch
): number {
  if (left.firstStepOrder !== right.firstStepOrder) {
    return left.firstStepOrder - right.firstStepOrder
  }
  if (left.firstStepID !== right.firstStepID) {
    return left.firstStepID < right.firstStepID ? -1 : 1
  }
  if (left.resultID !== right.resultID) {
    return left.resultID < right.resultID ? -1 : 1
  }
  return 0
}

export function earliestStepErrorMatch(
  matches: readonly EvalStepErrorMatch[]
): EvalStepErrorMatch | null {
  let best: EvalStepErrorMatch | null = null
  for (const match of matches) {
    if (!best || compareMatchOrder(match, best) < 0) {
      best = match
    }
  }
  return best
}

export function resolveSingleRunFilterFocus(
  input: EvalSingleRunFocusTargetInput
): EvalFocusedStep | null {
  if (!hasActiveStepErrorFilter(input.selection)) return null
  const filtered = filterStepErrorMatches(input.matches, input.selection)
  const byCase = new Map<string, EvalStepErrorMatch[]>()
  for (const match of filtered) {
    if (match.runID !== input.runID) continue
    let list = byCase.get(match.caseID)
    if (!list) {
      list = []
      byCase.set(match.caseID, list)
    }
    list.push(match)
  }

  let targetCaseID: string | null = null
  if (
    input.preferredCaseID &&
    input.visibleCases.some(tc => tc.id === input.preferredCaseID) &&
    byCase.has(input.preferredCaseID)
  ) {
    targetCaseID = input.preferredCaseID
  } else {
    for (const tc of input.visibleCases) {
      if (byCase.has(tc.id)) {
        targetCaseID = tc.id
        break
      }
    }
  }

  if (!targetCaseID) return null
  const candidates = byCase.get(targetCaseID) ?? []
  const sameResult = input.preferredResultID
    ? candidates.filter(m => m.resultID === input.preferredResultID)
    : []
  const best = earliestStepErrorMatch(
    sameResult.length > 0 ? sameResult : candidates
  )
  if (!best) return null

  return {
    nonce: input.nonce,
    runID: best.runID,
    caseID: best.caseID,
    resultID: best.resultID,
    stepID: best.firstStepID,
  }
}

function compareMatchPriorityTier(
  match: EvalStepErrorMatch,
  input: EvalCompareFocusTargetInput
): number {
  if (input.preferredRunID && match.runID === input.preferredRunID) return 0
  const isTarget = !input.baseRunID || match.runID !== input.baseRunID
  if (isTarget && input.regressedRunIDs.has(match.runID)) return 1
  if (isTarget && input.failingRunIDs.has(match.runID)) return 2
  return 3
}

export function resolveCompareFilterFocus(
  input: EvalCompareFocusTargetInput
): EvalFocusedStep | null {
  if (!hasActiveStepErrorFilter(input.selection)) return null
  const filtered = filterStepErrorMatches(input.matches, input.selection)
  const runOrder = new Map<string, number>()
  input.runIDsInOrder.forEach((runID, index) => {
    runOrder.set(runID, index)
  })

  let best: EvalStepErrorMatch | null = null
  let bestTier = 99
  let bestOrder = Number.MAX_SAFE_INTEGER

  for (const match of filtered) {
    if ((match.compareKey || match.caseID) !== input.compareKey) continue
    const tier = compareMatchPriorityTier(match, input)
    const order = runOrder.get(match.runID) ?? Number.MAX_SAFE_INTEGER
    if (!best) {
      best = match
      bestTier = tier
      bestOrder = order
      continue
    }
    if (tier !== bestTier) {
      if (tier < bestTier) {
        best = match
        bestTier = tier
        bestOrder = order
      }
      continue
    }
    if (tier === 3) {
      // Fall back strictly by display run order first, then earliest step
      if (
        order < bestOrder ||
        (order === bestOrder && compareMatchOrder(match, best) < 0)
      ) {
        best = match
        bestTier = tier
        bestOrder = order
      }
      continue
    }
    const orderCmp = compareMatchOrder(match, best)
    if (orderCmp < 0 || (orderCmp === 0 && order < bestOrder)) {
      best = match
      bestTier = tier
      bestOrder = order
    }
  }

  if (!best) return null
  return {
    nonce: input.nonce,
    runID: best.runID,
    caseID: best.caseID,
    compareCaseID: input.compareKey,
    resultID: best.resultID,
    stepID: best.firstStepID,
  }
}

function formatBreakdownCounts(
  stepCount: number,
  resultCount: number,
  caseCount: number
): string {
  const hits = `${stepCount} ${stepCount === 1 ? 'hit' : 'hits'}`
  const trials = `${resultCount} ${resultCount === 1 ? 'trial' : 'trials'}`
  const cases = `${caseCount} ${caseCount === 1 ? 'case' : 'cases'}`
  return `${hits} across ${trials} in ${cases}`
}

export function formatToolErrorFacetTitle(facet: EvalToolErrorFacet): string {
  const label =
    facet.rawName === null ? `${facet.name} (step kind)` : facet.name
  return `${label} · ${formatBreakdownCounts(
    facet.stepCount,
    facet.resultCount,
    facet.caseCount
  )}`
}

export function formatErrorPatternFacetTitle(
  facet: EvalErrorPatternFacet
): string {
  const counts = formatBreakdownCounts(
    facet.stepCount,
    facet.resultCount,
    facet.caseCount
  )
  const label = facet.normalizedPattern || facet.displayPattern
  const sample = facet.sampleMessage?.trim()
  if (sample && sample !== label) {
    return `${label} · Sample: ${sample} · ${counts}`
  }
  return `${label} · ${counts}`
}

function isStringArray(value: unknown): value is string[] {
  return (
    Array.isArray(value) &&
    value.every((item): item is string => typeof item === 'string')
  )
}

function isDrawerScalarField(
  node: QueryNode,
  kind: 'tool' | 'toolKind' | 'errorPattern' | 'hasError'
): boolean {
  if (node.type !== 'condition') return false
  const field = node.query.field
  if (usesFieldToken(field)) return false
  if (kind === 'tool') {
    return field.name === 'step.name' && field.type === 'string'
  }
  if (kind === 'toolKind') {
    return field.name === 'step.kind' && field.type === 'string'
  }
  if (kind === 'errorPattern') {
    return field.name === 'step.errorPattern' && field.type === 'string'
  }
  return field.name === 'step.hasError' && field.type === 'boolean'
}

function mentionsDrawerField(
  node: QueryNode | null,
  kind: 'tool' | 'toolKind' | 'errorPattern'
): boolean {
  if (!node) return false
  if (node.type === 'group') {
    return node.group.children.some(child => mentionsDrawerField(child, kind))
  }
  return isDrawerScalarField(node, kind)
}

function parseFacetFromNode(
  node: QueryNode | null
): EvalDrawerParsedFacet | null {
  if (!node || node.type === 'text') return null
  if (node.type === 'condition') {
    if (isDrawerScalarField(node, 'tool')) {
      if (node.query.operator.symbol === '=') {
        return { kind: 'tool', values: [node.query.value] }
      }
      if (node.query.operator.symbol === 'IN') {
        const parsed: unknown = JSON.parse(node.query.value)
        if (isStringArray(parsed)) return { kind: 'tool', values: parsed }
      }
    }
    if (isDrawerScalarField(node, 'toolKind')) {
      if (node.query.operator.symbol === '=') {
        return { kind: 'toolKind', values: [node.query.value] }
      }
      if (node.query.operator.symbol === 'IN') {
        const parsed: unknown = JSON.parse(node.query.value)
        if (isStringArray(parsed)) return { kind: 'toolKind', values: parsed }
      }
    }
    if (isDrawerScalarField(node, 'errorPattern')) {
      if (node.query.operator.symbol === '=') {
        return { kind: 'errorPattern', values: [node.query.value] }
      }
      if (node.query.operator.symbol === 'IN') {
        const parsed: unknown = JSON.parse(node.query.value)
        if (isStringArray(parsed)) {
          return { kind: 'errorPattern', values: parsed }
        }
      }
    }
    if (
      isDrawerScalarField(node, 'hasError') &&
      node.query.operator.symbol === '=' &&
      node.query.value === 'true'
    ) {
      return { kind: 'hasError', values: ['true'] }
    }
    return null
  }
  if (node.group.operator === 'OR') {
    const children: EvalDrawerParsedFacet[] = []
    for (const childNode of node.group.children) {
      const parsedChild = parseFacetFromNode(childNode)
      if (!parsedChild) return null
      children.push(parsedChild)
    }
    const first = children[0]
    if (!first) return null
    if (
      (first.kind === 'errorPattern' || first.kind === 'hasError') &&
      children.every(child => child.kind === first.kind)
    ) {
      return {
        kind: first.kind,
        values: [...new Set(children.flatMap(child => child.values))],
      }
    }
    const toolKinds = new Set<EvalDrawerFilterKind>([
      'tool',
      'toolKind',
      'toolGroup',
    ])
    if (children.every(child => toolKinds.has(child.kind))) {
      const names = new Set<string>()
      const kinds = new Set<string>()
      for (const child of children) {
        if (child.kind === 'tool') {
          for (const value of child.values) names.add(value)
        } else if (child.kind === 'toolKind') {
          for (const value of child.values) kinds.add(value)
        } else if (child.kind === 'toolGroup') {
          for (const value of child.values) names.add(value)
          for (const value of child.kindValues) kinds.add(value)
        }
      }
      if (names.size > 0 && kinds.size > 0) {
        return {
          kind: 'toolGroup',
          values: [...names],
          kindValues: [...kinds],
        }
      }
      if (names.size > 0) {
        return { kind: 'tool', values: [...names] }
      }
      if (kinds.size > 0) {
        return { kind: 'toolKind', values: [...kinds] }
      }
    }
  }
  return null
}

function buildToolFacetStates(
  terms: readonly EvalDrawerTerm[],
  editable: boolean
) {
  const toolMatches: EvalDrawerTerm[] = []
  const kindMatches: EvalDrawerTerm[] = []
  const groupMatches: Extract<EvalDrawerParsedFacet, { kind: 'toolGroup' }>[] =
    []
  let hasCustomTool = false
  let hasCustomKind = false

  for (const term of terms) {
    if (term.facet?.kind === 'tool') {
      toolMatches.push(term)
    } else if (term.facet?.kind === 'toolKind') {
      kindMatches.push(term)
    } else if (term.facet?.kind === 'toolGroup') {
      groupMatches.push(term.facet)
    } else if (!term.facet) {
      if (mentionsDrawerField(term.node, 'tool')) hasCustomTool = true
      if (mentionsDrawerField(term.node, 'toolKind')) hasCustomKind = true
    }
  }

  const hasToolAndKindAndSplit =
    (toolMatches.length > 0 && kindMatches.length > 0) ||
    groupMatches.length > 1 ||
    (groupMatches.length > 0 &&
      (toolMatches.length > 0 || kindMatches.length > 0))

  const toolCustom =
    !editable ||
    hasCustomTool ||
    toolMatches.length > 1 ||
    hasToolAndKindAndSplit
  const kindCustom =
    !editable ||
    hasCustomKind ||
    kindMatches.length > 1 ||
    hasToolAndKindAndSplit

  const toolValues = toolCustom
    ? []
    : groupMatches.length === 1
      ? groupMatches[0]!.values
      : (toolMatches[0]?.facet?.values ?? [])
  const kindValues = kindCustom
    ? []
    : groupMatches.length === 1
      ? groupMatches[0]!.kindValues
      : (kindMatches[0]?.facet?.values ?? [])

  return {
    tool: { values: toolValues, custom: toolCustom },
    toolKind: { values: kindValues, custom: kindCustom },
  }
}

function buildErrorPatternFacetState(
  terms: readonly EvalDrawerTerm[],
  editable: boolean
): EvalDrawerFacetState {
  const matches: EvalDrawerTerm[] = []
  let hasCustomTerm = false
  for (const term of terms) {
    if (term.facet?.kind === 'errorPattern') {
      matches.push(term)
    } else if (!term.facet && mentionsDrawerField(term.node, 'errorPattern')) {
      hasCustomTerm = true
    }
  }
  const custom = !editable || matches.length > 1 || hasCustomTerm
  return {
    values: custom ? [] : (matches[0]?.facet?.values ?? []),
    custom,
  }
}

/** Read top-level AND clauses for left drawer tool and error-pattern filters. */
export function readEvalDrawerStepErrorFilters(
  text: string,
  fields: FieldDefinition[]
): EvalDrawerStepFilterState {
  const terms: EvalDrawerTerm[] = []
  let suffix = ''
  let predicateText = text.trim()
  let editable = true

  try {
    if (!text.trim()) {
      return {
        terms,
        suffix,
        predicateText,
        editable,
        tool: { values: [], custom: false },
        toolKind: { values: [], custom: false },
        errorPattern: { values: [], custom: false },
        hasError: false,
      }
    }
    const parsed = parseSearchRequest(text, fields)
    if (parsed?.predicate?.type === 'text') editable = false
    const tree = parser.parse(text)
    tree.iterate({
      enter: node => {
        if (node.type.isError) editable = false
      },
    })
    const request = tree.topNode.getChild('SearchRequest')
    const limit = request?.getChild('LimitClause')
    if (limit) {
      suffix = text.slice(limit.from).trim()
      predicateText = text.slice(0, limit.from).trim()
    }

    const walk = (syntax: SyntaxNode) => {
      const raw = text.slice(syntax.from, syntax.to)
      const node = parseSearchRequest(raw, fields)?.predicate ?? null
      const recognized = parseFacetFromNode(node)
      if (recognized) {
        terms.push({ text: raw, node, facet: recognized })
        return
      }
      if (syntax.name === 'Group' && syntax.firstChild) {
        walk(syntax.firstChild)
        return
      }
      if (syntax.name === 'AndExpression') {
        for (let child = syntax.firstChild; child; child = child.nextSibling) {
          if (child.name !== 'And') walk(child)
        }
      } else {
        terms.push({ text: raw, node, facet: null })
      }
    }

    let predicate = request?.firstChild
    if (predicate?.name === 'Where') predicate = predicate.nextSibling
    if (predicate) {
      predicateText = text.slice(predicate.from, limit?.from).trim()
    }
    if (predicate && predicate.name !== 'LimitClause' && editable) {
      walk(predicate)
    }
  } catch {
    editable = false
  }

  const { tool, toolKind } = buildToolFacetStates(terms, editable)

  return {
    terms,
    suffix,
    predicateText,
    editable,
    tool,
    toolKind,
    errorPattern: buildErrorPatternFacetState(terms, editable),
    hasError: terms.some(term => term.facet?.kind === 'hasError'),
  }
}

function formatScalarFilterClause(
  fieldName: 'step.name' | 'step.kind' | 'step.errorPattern',
  values: readonly string[]
): string {
  if (values.length === 1) {
    return `${fieldName} = ${quoteQueryString(values[0]!)}`
  }
  const quoted = values.map(quoteQueryString)
  return `${fieldName} IN (${quoted.join(', ')})`
}

function isPreservedCustomFacetTerm(
  term: EvalDrawerTerm,
  state: EvalDrawerStepFilterState
): boolean {
  if (!term.facet) return true
  if (term.facet.kind === 'tool') return state.tool.custom
  if (term.facet.kind === 'toolKind') return state.toolKind.custom
  if (term.facet.kind === 'toolGroup') {
    return state.tool.custom || state.toolKind.custom
  }
  if (term.facet.kind === 'errorPattern') return state.errorPattern.custom
  return false
}

export function setEvalDrawerStepErrorFilter(
  text: string,
  fields: FieldDefinition[],
  update: EvalDrawerStepFilterUpdate
): string | null {
  const toolKinds = update.toolKinds ?? []
  const state = readEvalDrawerStepErrorFilters(text, fields)
  if (!state.editable) return null
  if (state.tool.custom && update.toolNames.length > 0) return null
  if (state.toolKind.custom && toolKinds.length > 0) return null
  if (state.errorPattern.custom && update.errorPatterns.length > 0) return null

  const hasManagedTerm = state.terms.some(term => term.facet !== null)
  const preservedTerms = state.terms.filter(term =>
    isPreservedCustomFacetTerm(term, state)
  )
  const kept = hasManagedTerm
    ? preservedTerms.map(term => `(${term.text})`)
    : state.predicateText
      ? [`(${state.predicateText})`]
      : []

  const hasPreservedCustomFacet = preservedTerms.some(
    term => term.facet !== null
  )
  const hasToolOrPattern =
    update.toolNames.length > 0 ||
    toolKinds.length > 0 ||
    update.errorPatterns.length > 0 ||
    (state.hasError && hasPreservedCustomFacet)
  if (hasToolOrPattern) {
    kept.push('step.hasError = true')
  }
  if (!state.tool.custom && !state.toolKind.custom) {
    if (update.toolNames.length > 0 && toolKinds.length > 0) {
      kept.push(
        `(${formatScalarFilterClause('step.name', update.toolNames)} OR ${formatScalarFilterClause('step.kind', toolKinds)})`
      )
    } else if (update.toolNames.length > 0) {
      kept.push(formatScalarFilterClause('step.name', update.toolNames))
    } else if (toolKinds.length > 0) {
      kept.push(formatScalarFilterClause('step.kind', toolKinds))
    }
  } else if (!state.tool.custom && update.toolNames.length > 0) {
    kept.push(formatScalarFilterClause('step.name', update.toolNames))
  } else if (!state.toolKind.custom && toolKinds.length > 0) {
    kept.push(formatScalarFilterClause('step.kind', toolKinds))
  }
  if (!state.errorPattern.custom && update.errorPatterns.length > 0) {
    kept.push(
      formatScalarFilterClause('step.errorPattern', update.errorPatterns)
    )
  }

  const next = [kept.join(' AND '), state.suffix].filter(Boolean).join(' ')
  try {
    parseSearchRequest(next, fields)
  } catch {
    return null
  }
  return next
}
