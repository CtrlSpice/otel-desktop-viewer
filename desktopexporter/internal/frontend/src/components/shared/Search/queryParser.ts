import {
  OPERATORS,
  usesFieldToken,
  type FieldDefinition,
  type Operator,
  type ParsedSearchRequest,
  type QueryNode,
  type SearchSignal,
} from '@/search/model'
import { parser } from './codemirror/query.parser'
import type { SyntaxNode } from '@lezer/common'
import { fieldResolutionIsAmbiguous, resolveField } from './field-resolution'
import { normalizeDuration, normalizeDurationList } from './duration-query'
import { unquoteQueryString as unquote } from './query-literals'

let nextQueryID = 0
function generateID(): string {
  return `query-${++nextQueryID}`
}

// Walk the same Lezer syntax tree used by CodeMirror.
export interface ValidationError {
  from: number
  to: number
  message: string
}

// Shared by parsing and validation so submitted and inline errors agree.
function unexpectedTokenMessage(value: string): string {
  if (!value.trim()) return 'Incomplete expression'
  return (
    `Unexpected "${value}". Values containing spaces must be quoted, ` +
    `for example: service.name = "Red Bull Racing"`
  )
}

function syntaxErrorMessage(
  input: string,
  error: { from: number; to: number }
): string {
  const token =
    input.slice(error.from, error.to) ||
    input.slice(error.from).trimStart().match(/^\S+/)?.[0] ||
    ''
  return unexpectedTokenMessage(token)
}

function findOperator(symbol: string): Operator | undefined {
  for (const op of Object.values(OPERATORS)) {
    if (op.symbol === symbol) return op
  }
  return undefined
}

const KEYWORD_SYMBOLS = new Map<string, string>([
  ['Contains', 'CONTAINS'],
  ['Regexp', 'REGEXP'],
  ['In', 'IN'],
  ['NotContains', 'NOT CONTAINS'],
  ['NotIn', 'NOT IN'],
  ['NotRegexp', 'NOT REGEXP'],
  ['Is', 'IS'],
  ['IsNot', 'IS NOT'],
])

// Derived null and regexp operators inherit permission from their base operator.
const COMPAT_ALIASES = new Map<string, string>([
  ['IS NULL', '='],
  ['IS NOT NULL', '!='],
  ['NOT REGEXP', 'REGEXP'],
])

/** Map derived compatibility aliases to the base operator listed on fields. */
export function baseOperatorSymbol(symbol: string): string {
  return COMPAT_ALIASES.get(symbol) ?? symbol
}

const SIGNED_INTEGER_FIELDS = new Set([
  'severitynumber',
  'droppedattributescount',
  'flags',
  'droppedeventscount',
  'droppedlinkscount',
  'event.droppedattributescount',
  'link.flags',
  'link.droppedattributescount',
  'resource.droppedattributescount',
  'scope.droppedattributescount',
  'kindcode',
  'statuscodevalue',
])

const TIMESTAMP_FIELDS = new Set([
  'timestamp',
  'observedtimestamp',
  'starttime',
  'endtime',
  'event.timestamp',
])

const INT64_MIN = -(1n << 63n)
const INT64_MAX = (1n << 63n) - 1n
const UINT64_MAX = (1n << 64n) - 1n

function parseExactInteger(value: string): bigint | null {
  const match =
    /^([+-]?)(?:(\d+)(?:\.(\d*))?|\.(\d+))(?:[eE]([+-]?\d+))?$/.exec(value)
  if (!match || value.length > 256) return null

  const sign = match[1] === '-' ? -1n : 1n
  const whole = match[2] ?? ''
  const fraction = match[3] ?? match[4] ?? ''
  const digits = (whole + fraction).replace(/^0+/, '')
  if (!digits) return 0n

  const scale = BigInt(match[5] ?? '0') - BigInt(fraction.length)
  let integerText: string
  if (scale >= 0n) {
    if (BigInt(digits.length) + scale > 20n) return null
    integerText = digits + '0'.repeat(Number(scale))
  } else {
    const shift = -scale
    const trailingZeros = digits.length - digits.replace(/0+$/, '').length
    if (shift > BigInt(trailingZeros)) return null
    integerText = digits.slice(0, digits.length - Number(shift))
  }

  return sign * BigInt(integerText || '0')
}

function isExactInt64(value: string): boolean {
  const integer = parseExactInteger(value)
  if (integer === null) return false
  return integer >= INT64_MIN && integer <= INT64_MAX
}

function isExactUint64(value: string): boolean {
  const integer = parseExactInteger(value)
  if (integer === null) return false
  return integer >= 0n && integer <= UINT64_MAX
}

function isDurationField(field: FieldDefinition): boolean {
  const lower = field.name.toLowerCase()
  return lower === 'duration' || lower.endsWith('.duration')
}

function isFiniteFloatLiteral(value: string): boolean {
  if (
    !value ||
    value.length > 256 ||
    !/^([+-]?)(?:(\d+)(?:\.(\d*))?|\.(\d+))(?:[eE]([+-]?\d+))?$/.test(value)
  ) {
    return false
  }
  return Number.isFinite(Number(value))
}

function normalizeBooleanLiteral(value: string): 'true' | 'false' | null {
  const lower = value.toLowerCase()
  if (lower === 'true' || lower === 'false') return lower
  return null
}

interface WalkContext {
  input: string
  availableFields: FieldDefinition[]
  signal?: SearchSignal
  // parse mode throws on the first problem; validate mode collects them all
  errors: ValidationError[] | null
}

function validationError(
  from: number,
  to: number,
  length: number,
  message: string
): ValidationError {
  const clampedFrom = Math.max(0, Math.min(from, length))
  const clampedTo = Math.max(clampedFrom, Math.min(to, length))
  return { from: clampedFrom, to: clampedTo, message }
}

function fail(ctx: WalkContext, from: number, to: number, message: string) {
  if (ctx.errors) {
    ctx.errors.push(validationError(from, to, ctx.input.length, message))
    return
  }
  throw new Error(message)
}

function text(ctx: WalkContext, node: SyntaxNode): string {
  return ctx.input.slice(node.from, node.to)
}

function namedChildren(node: SyntaxNode): SyntaxNode[] {
  const out: SyntaxNode[] = []
  for (let c = node.firstChild; c; c = c.nextSibling) out.push(c)
  return out
}

const LEADING_WHERE_PATTERN = /^(\s*)(where)(?=\s)/i

const MSG_USE_NOT_EQUALS = 'Use != for inequality'
const MSG_USE_CONTAINS_OR_REGEXP =
  'Use CONTAINS for substrings or REGEXP for patterns'
const MSG_USE_IS_NULL =
  'Use IS NOT NULL or IS NULL to check whether a field is present'
const MSG_USE_QUOTED_STRING =
  'Use a quoted string "..." directly instead of search("...")'
const MSG_OMIT_LEADING_WHERE = 'Omit leading WHERE in search queries'
const MSG_NEGATE_WITH_OPERATORS =
  'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL'

const ACTIVE_COMPARISON_OPERATOR_NODES = new Set([
  'Operator',
  'KeywordOperator',
  'RemovedOperator',
  'Between',
])

type LegacyCallKind = 'search' | 'exists'

type RemovedDiagnostic = {
  from: number
  to: number
  message: string
  kind: 'inequality' | 'syntax'
}

function unwrapGroups(node: SyntaxNode | null): SyntaxNode | null {
  let cur = node
  while (cur?.name === 'Group') cur = cur.firstChild
  return cur
}

function hasSyntaxError(node: SyntaxNode): boolean {
  if (node.type.isError) return true
  for (let child = node.firstChild; child; child = child.nextSibling) {
    if (hasSyntaxError(child)) return true
  }
  return false
}

function findComparisonOperator(comparison: SyntaxNode): SyntaxNode | null {
  for (let child = comparison.firstChild; child; child = child.nextSibling) {
    if (
      ACTIVE_COMPARISON_OPERATOR_NODES.has(child.name) ||
      child.name === 'RemovedKeywordOperator'
    ) {
      return child
    }
  }
  return null
}

function isActiveComparisonOperator(op: SyntaxNode): boolean {
  if (!ACTIVE_COMPARISON_OPERATOR_NODES.has(op.name)) return false
  // Error-recovered keyword operators (e.g. "file does not exists") only signal
  // structured syntax when the field name itself parsed cleanly.
  if (op.name === 'KeywordOperator' && hasSyntaxError(op)) {
    const comparison = op.parent
    const field =
      comparison?.name === 'Comparison'
        ? comparison.getChild('FieldName')
        : null
    if (!field || hasSyntaxError(field)) return false
  }
  return true
}

function isCleanRemovedKeywordComparison(
  input: string,
  comparison: SyntaxNode,
  op: SyntaxNode
): boolean {
  const field = comparison.getChild('FieldName')
  if (
    !field ||
    field.from !== comparison.from ||
    field.to === field.from ||
    hasSyntaxError(field) ||
    hasSyntaxError(op) ||
    input.slice(field.to, op.from).trim() !== ''
  ) {
    return false
  }
  return true
}

function isStructuredComparison(
  input: string,
  comparison: SyntaxNode
): boolean {
  const op = findComparisonOperator(comparison)
  if (!op) return false
  if (ACTIVE_COMPARISON_OPERATOR_NODES.has(op.name)) {
    return isActiveComparisonOperator(op)
  }
  return isCleanRemovedKeywordComparison(input, comparison, op)
}

function legacyCallKind(
  input: string,
  node: SyntaxNode
): LegacyCallKind | null {
  if (node.name !== 'LegacyCall') return null
  const callee = node.firstChild
  if (
    !callee ||
    callee.name !== 'Word' ||
    callee.from !== node.from ||
    callee.to === callee.from
  ) {
    return null
  }
  if (!input.slice(callee.to, node.to).trimStart().startsWith('(')) {
    return null
  }
  const lower = input.slice(callee.from, callee.to).toLowerCase()
  if (lower === 'search' || lower === 'exists') return lower
  return null
}

function groupHasStructuredContent(input: string, group: SyntaxNode): boolean {
  const inner = unwrapGroups(group)
  if (!inner) return false
  if (inner.name === 'GlobalText') {
    return inner.getChild('QuotedString') !== null && !hasSyntaxError(group)
  }
  return expressionHasStructuredContent(input, inner)
}

function expressionHasStructuredContent(
  input: string,
  node: SyntaxNode
): boolean {
  switch (node.name) {
    case 'Group':
      return groupHasStructuredContent(input, node)
    case 'GlobalText':
      return node.getChild('QuotedString') !== null && !hasSyntaxError(node)
    case 'AndExpression':
    case 'OrExpression': {
      if (hasRealLogicalKeyword(node)) return true
      for (let child = node.firstChild; child; child = child.nextSibling) {
        if (expressionHasStructuredContent(input, child)) return true
      }
      return false
    }
    case 'Comparison': {
      if (isStructuredComparison(input, node)) return true
      const field = node.getChild('FieldName')
      return field !== null && field.getChild('AttributeReference') !== null
    }
    case 'LegacyCall':
      return legacyCallKind(input, node) !== null
    case 'RemovedPrefixNot':
      return prefixNotDiagnosticMessage(input, node) !== null
    default: {
      for (let child = node.firstChild; child; child = child.nextSibling) {
        if (
          child.name === 'AttributeReference' ||
          child.name === 'RemovedOperator' ||
          isActiveComparisonOperator(child) ||
          expressionHasStructuredContent(input, child)
        ) {
          return true
        }
      }
      return false
    }
  }
}

function prefixNotDiagnosticMessage(
  input: string,
  node: SyntaxNode
): string | null {
  if (node.name !== 'RemovedPrefixNot') return null
  const notNode = node.getChild('Not')
  if (
    !notNode ||
    notNode.from !== node.from ||
    notNode.to === notNode.from ||
    hasSyntaxError(notNode)
  ) {
    return null
  }
  const target = notNode.nextSibling
  if (!target || input.slice(notNode.to, target.from).trim() !== '') {
    return null
  }
  if (target.name === 'GlobalText') {
    return target.getChild('QuotedString') ? MSG_NEGATE_WITH_OPERATORS : null
  }
  if (target.name === 'Group') {
    return input[target.from] === '(' &&
      groupHasStructuredContent(input, target)
      ? MSG_NEGATE_WITH_OPERATORS
      : null
  }
  if (target.name === 'LegacyCall') {
    const kind = legacyCallKind(input, target)
    if (kind === 'exists') return MSG_USE_IS_NULL
    if (kind === 'search') return MSG_NEGATE_WITH_OPERATORS
    return null
  }
  if (target.name === 'Comparison') {
    return isStructuredComparison(input, target)
      ? MSG_NEGATE_WITH_OPERATORS
      : null
  }
  return null
}

function hasRealLogicalKeyword(node: SyntaxNode): boolean {
  const kw = node.getChild(node.name === 'AndExpression' ? 'And' : 'Or')
  return kw !== null && kw.to > kw.from && !hasSyntaxError(kw)
}

function isLeadingWhereUsedAsField(
  tree: ReturnType<typeof parser.parse>,
  input: string,
  whereFrom: number,
  whereTo: number
): boolean {
  let comparison: SyntaxNode | null = null
  for (
    let cur: SyntaxNode | null = tree.resolveInner(whereFrom, 1);
    cur;
    cur = cur.parent
  ) {
    if (cur.name === 'Comparison') {
      comparison = cur
      break
    }
  }
  if (!comparison) return false
  const field = comparison.getChild('FieldName')
  if (!field || field.from !== whereFrom || hasSyntaxError(field)) {
    return false
  }
  const firstChild = field.firstChild
  const isBareWhere = field.to === whereTo
  const isWhereAttribute =
    firstChild?.name === 'AttributeReference' &&
    firstChild.firstChild?.name === 'Word' &&
    firstChild.firstChild.from === whereFrom &&
    firstChild.firstChild.to === whereTo
  if (!isBareWhere && !isWhereAttribute) return false
  const op = findComparisonOperator(comparison)
  return (
    op !== null &&
    !hasSyntaxError(op) &&
    input.slice(field.to, op.from).trim() === '' &&
    (op.name !== 'RemovedKeywordOperator' ||
      isCleanRemovedKeywordComparison(input, comparison, op))
  )
}

function searchRequestNode(tree: ReturnType<typeof parser.parse>): SyntaxNode {
  return tree.topNode.getChild('SearchRequest') ?? tree.topNode
}

function findPredicateNode(request: SyntaxNode): SyntaxNode | null {
  return (
    namedChildren(request).find(child => child.name !== 'LimitClause') ?? null
  )
}

// Operators make a query structured. Parentheses alone remain searchable text.
type AnalyzedInput = {
  tree: ReturnType<typeof parser.parse>
  request: SyntaxNode
  limitClauses: SyntaxNode[]
  limitClause: SyntaxNode | null
  predicateEnd: number
  predicateText: string
  structured: boolean
  firstError: { from: number; to: number } | null
  removedDiagnostics: RemovedDiagnostic[]
  leadingWhere: { from: number; to: number } | null
}

function analyzeTree(
  tree: ReturnType<typeof parser.parse>,
  input: string,
  leadingWhere: { from: number; to: number } | null = null
): AnalyzedInput {
  const request = searchRequestNode(tree)
  const predicateNode = findPredicateNode(request)
  const predicateIsGlobalText =
    unwrapGroups(predicateNode)?.name === 'GlobalText'

  const limitClauses: SyntaxNode[] = []
  let limitStart = Number.POSITIVE_INFINITY
  let structured = false
  let firstError: { from: number; to: number } | null = null
  const removedDiagnostics: RemovedDiagnostic[] = []

  tree.iterate({
    enter(n) {
      if (n.name === 'LimitClause') {
        const keyword = n.node.getChild('Limit')
        if (!keyword || keyword.to === keyword.from) return
        const value = n.node.getChild('LimitValue')
        const predicateStructured =
          structured || (predicateIsGlobalText && firstError === null)
        // "rate limit reached" is ordinary text. A numeric limit, a standalone
        // LIMIT clause or a clause after a structured predicate is a modifier.
        if (
          !predicateStructured &&
          keyword.from > 0 &&
          value &&
          !/^[+-]?\d/.test(input.slice(value.from, value.to))
        ) {
          return
        }
        limitClauses.push(n.node)
        if (limitClauses.length === 1) {
          limitStart = n.from
        }
        return false
      }

      if (n.from >= limitStart) return

      if (n.type.isError && !firstError) {
        firstError = { from: n.from, to: n.to }
      }

      if (n.name === 'RemovedOperator') {
        structured = true
        removedDiagnostics.push({
          from: n.from,
          to: n.to,
          message: MSG_USE_NOT_EQUALS,
          kind: 'inequality',
        })
        return
      }

      if (
        isActiveComparisonOperator(n.node) ||
        n.name === 'AttributeReference'
      ) {
        structured = true
        return
      }

      if (n.name === 'AndExpression' || n.name === 'OrExpression') {
        if (hasRealLogicalKeyword(n.node)) {
          structured = true
        }
        return
      }

      if (n.name === 'Comparison') {
        const op = findComparisonOperator(n.node)
        if (!op) return
        if (ACTIVE_COMPARISON_OPERATOR_NODES.has(op.name)) {
          if (isActiveComparisonOperator(op)) {
            structured = true
          }
          return
        }
        if (isCleanRemovedKeywordComparison(input, n.node, op)) {
          structured = true
          if (n.node.parent?.name !== 'RemovedPrefixNot') {
            removedDiagnostics.push({
              from: op.from,
              to: op.to,
              message: MSG_USE_CONTAINS_OR_REGEXP,
              kind: 'syntax',
            })
          }
        }
        return
      }

      if (n.name === 'RemovedPrefixNot') {
        const message = prefixNotDiagnosticMessage(input, n.node)
        if (message) {
          structured = true
          removedDiagnostics.push({
            from: n.from,
            to: n.to,
            message,
            kind: 'syntax',
          })
        }
        return
      }

      if (n.name === 'LegacyCall') {
        if (n.node.parent?.name === 'RemovedPrefixNot') return
        const kind = legacyCallKind(input, n.node)
        if (kind) {
          structured = true
          removedDiagnostics.push({
            from: n.from,
            to: n.to,
            message:
              kind === 'search' ? MSG_USE_QUOTED_STRING : MSG_USE_IS_NULL,
            kind: 'syntax',
          })
        }
      }
    },
  })

  if (!structured && predicateIsGlobalText && firstError === null) {
    structured = true
  }

  const limitClause = limitClauses[0] ?? null
  const predicateEnd = limitClause?.from ?? input.length
  const predicateText = input.slice(0, predicateEnd).trim()

  return {
    tree,
    request,
    limitClauses,
    limitClause,
    predicateEnd,
    predicateText,
    structured,
    firstError,
    removedDiagnostics,
    leadingWhere,
  }
}

function analyzeInput(input: string): AnalyzedInput {
  const tree = parser.parse(input)
  const analyzed = analyzeTree(tree, input)

  const whereMatch = LEADING_WHERE_PATTERN.exec(
    input.slice(0, analyzed.predicateEnd)
  )
  if (whereMatch) {
    const whereFrom = whereMatch[1].length
    const whereTo = whereFrom + whereMatch[2].length
    if (!isLeadingWhereUsedAsField(tree, input, whereFrom, whereTo)) {
      const withoutWhere =
        input.slice(0, whereFrom) +
        ' '.repeat(whereTo - whereFrom) +
        input.slice(whereTo)
      const rest = analyzeTree(parser.parse(withoutWhere), withoutWhere, {
        from: whereFrom,
        to: whereTo,
      })
      if (rest.predicateText && rest.structured) {
        return rest
      }
    }
  }

  return analyzed
}

function firstErrorFrom(
  tree: ReturnType<typeof parser.parse>,
  from: number
): { from: number; to: number } | null {
  let first: { from: number; to: number } | null = null
  tree.iterate({
    enter(node) {
      if (node.from < from) return
      if (node.type.isError && !first) {
        first = { from: node.from, to: node.to }
      }
    },
  })
  return first
}

function walkLimit(ctx: WalkContext, clause: SyntaxNode): number | null {
  const keyword = clause.getChild('Limit')
  const value = clause.getChild('LimitValue')
  if (!keyword || !value || !/^(?:LIMIT|limit)$/.test(text(ctx, keyword))) {
    fail(
      ctx,
      clause.from,
      Math.max(clause.to, clause.from + 1),
      'Result limits use the form LIMIT 100'
    )
    return null
  }

  const raw = text(ctx, value)
  if (!/^\d+$/.test(raw)) {
    fail(ctx, value.from, value.to, 'LIMIT must be a positive whole number')
    return null
  }

  const limit = Number(raw)
  if (!Number.isSafeInteger(limit) || limit < 1) {
    fail(ctx, value.from, value.to, 'LIMIT must be a positive whole number')
    return null
  }
  return limit
}

function walkExpression(ctx: WalkContext, node: SyntaxNode): QueryNode | null {
  switch (node.name) {
    case 'GlobalText': {
      const value = node.getChild('QuotedString')
      if (!value) {
        fail(ctx, node.from, node.to, 'Incomplete expression')
        return null
      }
      return createGlobalTextSearch(unquote(text(ctx, value)))
    }
    case 'LegacyCall': {
      if (legacyCallKind(ctx.input, node) !== null) return null
      fail(
        ctx,
        node.from,
        node.to,
        `Unexpected "${text(ctx, node)}" — conditions take the form field operator value`
      )
      return null
    }
    case 'RemovedPrefixNot': {
      if (prefixNotDiagnosticMessage(ctx.input, node) !== null) return null
      if (!hasSyntaxError(node)) {
        fail(
          ctx,
          node.from,
          node.to,
          `Unexpected "${text(ctx, node)}" — conditions take the form field operator value`
        )
      }
      return null
    }
    case 'AndExpression':
    case 'OrExpression': {
      const operator = node.name === 'AndExpression' ? 'AND' : 'OR'
      const parts = namedChildren(node).filter(
        c => c.name !== 'And' && c.name !== 'Or'
      )
      const children: QueryNode[] = []
      for (const part of parts) {
        const child = walkExpression(ctx, part)
        if (child) children.push(child)
      }
      if (children.length < 2) return children[0] ?? null
      return {
        id: generateID(),
        type: 'group',
        group: { operator, children },
      }
    }
    case 'Group': {
      const inner = node.firstChild
      return inner ? walkExpression(ctx, inner) : null
    }
    case 'Comparison':
      return walkComparison(ctx, node)
    case 'FreeText':
      // A bare word inside a structured query is missing an operator.
      fail(
        ctx,
        node.from,
        node.to,
        `Unexpected "${text(ctx, node)}" — conditions take the form field operator value`
      )
      return null
    default:
      return null
  }
}

function walkComparison(ctx: WalkContext, node: SyntaxNode): QueryNode | null {
  const fieldNode = node.getChild('FieldName')
  const opNode = findComparisonOperator(node)
  if (fieldNode && opNode?.name === 'Between') {
    const bounds = namedChildren(node).filter(child =>
      ['Word', 'QuotedString', 'Null', 'Array'].includes(child.name)
    )
    if (bounds.length !== 2) {
      fail(ctx, node.from, node.to, 'BETWEEN requires lower AND upper bounds')
      return null
    }
    const kinds = bounds.map(bound => inferValueKind(ctx, bound))
    const kind = kinds.includes('double') ? 'double' : kinds[0]
    const lower = walkComparisonValue(
      ctx,
      fieldNode,
      node,
      bounds[0],
      '>=',
      kind
    )
    const upper = walkComparisonValue(
      ctx,
      fieldNode,
      node,
      bounds[1],
      '<=',
      kind
    )
    if (!lower || !upper) return null
    return {
      id: generateID(),
      type: 'group',
      group: { operator: 'AND', children: [lower, upper] },
    }
  }
  if (
    opNode &&
    (opNode.name === 'RemovedOperator' ||
      opNode.name === 'RemovedKeywordOperator')
  ) {
    return null
  }
  const valueNode =
    node.getChild('QuotedString') ??
    node.getChild('Array') ??
    node.getChild('Word') ??
    node.getChild('Null')

  if (!fieldNode || !opNode) {
    fail(ctx, node.from, node.to, 'Incomplete expression')
    return null
  }
  return walkComparisonValue(ctx, fieldNode, opNode, valueNode)
}

function inferValueKind(
  ctx: WalkContext,
  valueNode: SyntaxNode | null
): string {
  const firstListValue =
    valueNode?.name === 'Array' ? valueNode.firstChild : valueNode
  const inferredText = firstListValue ? text(ctx, firstListValue) : ''
  return firstListValue?.name === 'QuotedString'
    ? 'string'
    : /^(true|false)$/i.test(inferredText)
      ? 'bool'
      : /^[+-]?\d+$/.test(inferredText)
        ? 'int64'
        : /^[+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?$/i.test(inferredText)
          ? 'double'
          : 'string'
}

function walkComparisonValue(
  ctx: WalkContext,
  fieldNode: SyntaxNode,
  opNode: SyntaxNode,
  valueNode: SyntaxNode | null,
  operatorSymbol?: string,
  inferredKind = inferValueKind(ctx, valueNode)
): QueryNode | null {
  const fieldName = text(ctx, fieldNode)
  const field = resolveField(
    fieldName,
    ctx.availableFields,
    ctx.signal,
    inferredKind
  )
  if (!field) {
    fail(
      ctx,
      fieldNode.from,
      fieldNode.to,
      fieldResolutionIsAmbiguous(fieldName, ctx.availableFields)
        ? `Ambiguous field: ${fieldName}. Choose a suggestion to select its scope and type.`
        : `Unknown field: ${fieldName}`
    )
  }

  let symbol: string
  if (operatorSymbol) symbol = operatorSymbol
  else if (opNode.name === 'Operator') {
    symbol = text(ctx, opNode)
  } else {
    const kw = opNode.firstChild
    symbol = kw ? (KEYWORD_SYMBOLS.get(kw.name) ?? '') : ''
  }

  if (!valueNode) {
    fail(ctx, opNode.from, opNode.to, 'Expected value')
    return null
  }

  let value = ''
  let listItems: string[] | null = null
  let listItemNodes: SyntaxNode[] = []
  if (valueNode.name === 'Null') {
    if (symbol === 'IS') symbol = 'IS NULL'
    else if (symbol === 'IS NOT') symbol = 'IS NOT NULL'
    else {
      fail(
        ctx,
        valueNode.from,
        valueNode.to,
        `Operator '${symbol}' cannot be used with NULL`
      )
      return null
    }
    value = ''
  } else if (symbol === 'IS' || symbol === 'IS NOT') {
    fail(ctx, valueNode.from, valueNode.to, 'IS and IS NOT require NULL')
    return null
  } else if (valueNode.name === 'QuotedString') {
    value = unquote(text(ctx, valueNode))
  } else if (valueNode.name === 'Array') {
    const items: string[] = []
    for (const item of namedChildren(valueNode)) {
      if (item.name === 'Null') {
        fail(ctx, item.from, item.to, 'NULL is not allowed inside an array')
        return null
      }
      if (item.name === 'Array') {
        // The wire format accepts only flat lists.
        fail(ctx, item.from, item.to, 'Arrays cannot be nested')
        return null
      }
      items.push(
        item.name === 'QuotedString'
          ? unquote(text(ctx, item))
          : text(ctx, item)
      )
      listItemNodes.push(item)
    }
    if ((symbol === 'IN' || symbol === 'NOT IN') && items.length === 0) {
      fail(
        ctx,
        valueNode.from,
        valueNode.to,
        'IN and NOT IN require a nonempty list'
      )
      return null
    }
    listItems = items
  } else {
    value = text(ctx, valueNode)
  }

  if ((symbol === 'IN' || symbol === 'NOT IN') && valueNode.name !== 'Array') {
    fail(ctx, valueNode.from, valueNode.to, 'IN and NOT IN require a list')
    return null
  }
  if (listItems && symbol !== 'IN' && symbol !== 'NOT IN') {
    fail(ctx, valueNode.from, valueNode.to, 'Lists require IN or NOT IN')
    return null
  }

  const operator = findOperator(symbol)
  if (!operator) {
    fail(ctx, opNode.from, opNode.to, `Unknown operator: ${text(ctx, opNode)}`)
    return null
  }

  if (field) {
    const required = baseOperatorSymbol(symbol)
    const operatorIsValid = field.operators.some(op => op.symbol === required)
    if (!operatorIsValid) {
      fail(
        ctx,
        opNode.from,
        opNode.to,
        `Operator '${symbol}' is not valid for field '${field.name}'`
      )
    }

    if (
      !usesFieldToken(field) &&
      operatorIsValid &&
      valueNode.name !== 'Null'
    ) {
      const lowerName = field.name.toLowerCase()
      const timestamp = TIMESTAMP_FIELDS.has(lowerName)
      if (isDurationField(field)) {
        if (symbol === 'IN' || symbol === 'NOT IN') {
          if (!listItems) return null
          const result = normalizeDurationList(listItems)
          if (!result.ok) {
            const errorNode =
              result.index === undefined
                ? valueNode
                : (listItemNodes[result.index] ?? valueNode)
            fail(ctx, errorNode.from, errorNode.to, result.error)
            return null
          }
          listItems = result.value
        } else {
          if (listItems) {
            fail(
              ctx,
              valueNode.from,
              valueNode.to,
              `Invalid duration: "${text(ctx, valueNode)}". Try "1s", "500ms", "2m", etc.`
            )
            return null
          }
          const result = normalizeDuration(value)
          if (!result.ok) {
            fail(ctx, valueNode.from, valueNode.to, result.error)
            return null
          }
          value = result.value
        }
      } else if (
        timestamp ||
        field.type === 'int64' ||
        SIGNED_INTEGER_FIELDS.has(lowerName)
      ) {
        if (
          (symbol === 'IN' || symbol === 'NOT IN') &&
          valueNode.name === 'Array'
        ) {
          const invalid = listItems?.find(item =>
            timestamp ? !isExactUint64(item) : !isExactInt64(item)
          )
          if (invalid !== undefined) {
            fail(
              ctx,
              valueNode.from,
              valueNode.to,
              `Integer list value '${invalid}' must be an exact ${timestamp ? 'unsigned' : 'signed'} 64-bit integer`
            )
          }
        } else if (!listItems) {
          const integer = parseExactInteger(value)
          if (
            integer === null ||
            (timestamp
              ? integer < 0n || integer > UINT64_MAX
              : integer < INT64_MIN || integer > INT64_MAX)
          ) {
            fail(
              ctx,
              valueNode.from,
              valueNode.to,
              `Integer value '${value}' must be an exact ${timestamp ? 'unsigned' : 'signed'} 64-bit integer`
            )
            return null
          }
          value = integer.toString()
        }
      } else if (field.type === 'float64') {
        if (listItems) {
          for (const [index, item] of listItems.entries()) {
            if (!isFiniteFloatLiteral(item)) {
              const errorNode = listItemNodes[index] ?? valueNode
              fail(
                ctx,
                errorNode.from,
                errorNode.to,
                `Float list value '${item}' must be a finite number`
              )
              return null
            }
          }
        } else if (!isFiniteFloatLiteral(value)) {
          fail(
            ctx,
            valueNode.from,
            valueNode.to,
            `Float value '${value}' must be a finite number`
          )
          return null
        }
      } else if (field.type === 'boolean') {
        if (listItems) {
          const normalizedList: string[] = []
          for (const [index, item] of listItems.entries()) {
            const normalized = normalizeBooleanLiteral(item)
            if (!normalized) {
              const errorNode = listItemNodes[index] ?? valueNode
              fail(
                ctx,
                errorNode.from,
                errorNode.to,
                `Boolean list value '${item}' must be true or false`
              )
              return null
            }
            normalizedList.push(normalized)
          }
          listItems = normalizedList
        } else {
          const normalized = normalizeBooleanLiteral(value)
          if (!normalized) {
            fail(
              ctx,
              valueNode.from,
              valueNode.to,
              `Boolean value '${value}' must be true or false`
            )
            return null
          }
          value = normalized
        }
      }
    }
  }

  if (!field) return null

  if (listItems) {
    // JSON preserves commas inside quoted list values.
    value = JSON.stringify(listItems)
  }

  return {
    id: generateID(),
    type: 'condition',
    query: { field, operator, value },
  }
}

function createGlobalTextSearch(input: string): QueryNode {
  return {
    id: generateID(),
    type: 'text',
    query: {
      operator: OPERATORS.CONTAINS,
      value: input,
    },
  }
}

// Parse the complete search language. Result controls are siblings of the
// predicate rather than fake boolean nodes, so adding sorting or pagination
// later does not change what QueryNode means.
export function parseSearchRequest(
  input: string,
  availableFields: FieldDefinition[],
  signal?: SearchSignal
): ParsedSearchRequest | null {
  if (!input.trim()) return null

  const {
    tree,
    request,
    limitClauses,
    limitClause,
    predicateText,
    structured,
    firstError,
    removedDiagnostics,
    leadingWhere,
  } = analyzeInput(input)
  if (leadingWhere) {
    throw new Error(MSG_OMIT_LEADING_WHERE)
  }
  if (limitClauses.length > 1) {
    throw new Error('Only one LIMIT modifier is allowed')
  }

  const ctx: WalkContext = { input, availableFields, signal, errors: null }
  let predicate: QueryNode | null = null

  if (predicateText) {
    if (!structured) {
      predicate = createGlobalTextSearch(predicateText)
    } else {
      const removedInequality = removedDiagnostics.find(
        d => d.kind === 'inequality'
      )
      if (removedInequality) {
        throw new Error(removedInequality.message)
      }
      if (firstError) {
        throw new Error(syntaxErrorMessage(input, firstError))
      }
      if (removedDiagnostics.length > 0) {
        throw new Error(removedDiagnostics[0].message)
      }
      const predicateNode = findPredicateNode(request)
      predicate = predicateNode ? walkExpression(ctx, predicateNode) : null
    }
  }

  let limit: number | null = null
  if (limitClause) {
    limit = walkLimit(ctx, limitClause)
    const trailingError = firstErrorFrom(tree, limitClause.to)
    if (trailingError) {
      throw new Error('LIMIT must be the final search modifier')
    }
  }

  return { predicate, limit }
}

// The predicate-only API rejects result modifiers rather than dropping them.
export function parseQuery(
  input: string,
  availableFields: FieldDefinition[],
  signal?: SearchSignal
): QueryNode | null {
  const request = parseSearchRequest(input, availableFields, signal)
  if (request?.limit !== null && request?.limit !== undefined) {
    throw new Error('LIMIT is not available for this search yet')
  }
  return request?.predicate ?? null
}

// Lightweight validator: same tree, same walk, but collects every problem
// with its position instead of throwing on the first.
export function validateQuery(
  input: string,
  availableFields: FieldDefinition[],
  signal?: SearchSignal
): ValidationError[] {
  if (!input.trim()) return []

  const {
    tree,
    request,
    limitClauses,
    limitClause,
    predicateText,
    structured,
    firstError,
    removedDiagnostics,
    leadingWhere,
  } = analyzeInput(input)

  if (!structured && !limitClause) return []

  const errors: ValidationError[] = []
  if (leadingWhere) {
    errors.push(
      validationError(
        leadingWhere.from,
        leadingWhere.to,
        input.length,
        MSG_OMIT_LEADING_WHERE
      )
    )
  }
  const hasInequalityAtFirstError =
    firstError !== null &&
    removedDiagnostics.some(
      d =>
        d.kind === 'inequality' &&
        firstError.from <= d.from &&
        d.to <= firstError.to
    )
  if (structured && firstError && !hasInequalityAtFirstError) {
    errors.push(
      validationError(
        firstError.from,
        Math.max(firstError.to, firstError.from + 1),
        input.length,
        syntaxErrorMessage(input, firstError)
      )
    )
  }
  if (structured) {
    for (const diagnostic of removedDiagnostics) {
      errors.push(
        validationError(
          diagnostic.from,
          diagnostic.to,
          input.length,
          diagnostic.message
        )
      )
    }
  }

  const ctx: WalkContext = { input, availableFields, signal, errors }
  if (structured && predicateText) {
    const predicateNode = findPredicateNode(request)
    if (predicateNode) walkExpression(ctx, predicateNode)
  }

  if (limitClauses.length > 1) {
    const repeated = limitClauses[1]
    errors.push({
      from: repeated.from,
      to: repeated.to,
      message: 'Only one LIMIT modifier is allowed',
    })
  }
  if (limitClause) {
    walkLimit(ctx, limitClause)
    const trailingError = firstErrorFrom(tree, limitClause.to)
    if (trailingError) {
      errors.push(
        validationError(
          trailingError.from,
          Math.max(trailingError.to, trailingError.from + 1),
          input.length,
          'LIMIT must be the final search modifier'
        )
      )
    }
  }
  return errors
}
