import type { Completion, CompletionContext } from '@codemirror/autocomplete'
import { syntaxTree } from '@codemirror/language'
import type { SyntaxNode } from '@lezer/common'
import {
  usesFieldToken,
  type FieldDefinition,
  type SearchSignal,
  type ValuePath,
} from '@/search/model'
import {
  FieldName as FieldTerm,
  KeywordOperator,
  Operator as OperatorTerm,
} from './query.parser.terms'
import { resolveField } from '../field-resolution'
import { unquoteQueryString } from '../query-literals'

export type ComparisonValueContext = {
  field: FieldDefinition
  explicitType: boolean
  /** Concrete attribute targets accepting this operator when the field is owner-less. */
  attributeTargets: FieldDefinition[]
  from: number
  typed: string
  openQuote: '"' | "'" | null
  autoClosed: boolean
}

export function findAncestor(
  node: SyntaxNode,
  name: string
): SyntaxNode | null {
  for (let cur: SyntaxNode | null = node; cur; cur = cur.parent) {
    if (cur.name === name) return cur
  }
  return null
}

function samePath(left: ValuePath, right: ValuePath): boolean {
  if (left.length !== right.length) return false
  for (let i = 0; i < left.length; i++) {
    if (left[i] !== right[i]) return false
  }
  return true
}

function fieldAcceptsOperator(
  field: FieldDefinition,
  normalizedOp: string
): boolean {
  return field.operators.some(
    operator => operator.symbol.toUpperCase() === normalizedOp
  )
}

/**
 * Scan string literals with backslash and SQL doubled-quote escapes.
 * Returns the index of the unclosed opening quote, or `-1` if balanced.
 */
function openQuoteStart(text: string): number {
  let quote: '"' | "'" | null = null
  let start = -1
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (quote !== null) {
      if (ch === '\\') {
        i++
      } else if (ch === quote) {
        if (text[i + 1] === quote) i++
        else {
          quote = null
          start = -1
        }
      }
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      start = i
    }
  }
  return start
}

/** Whether text ends inside an unterminated quoted string. */
export function isInOpenString(text: string): boolean {
  return openQuoteStart(text) >= 0
}

function hasUnescapedQuote(typed: string, quote: '"' | "'"): boolean {
  for (let i = 0; i < typed.length; i++) {
    const ch = typed[i]
    if (ch === '\\') {
      i++
      continue
    }
    if (ch === quote) {
      if (typed[i + 1] === quote) {
        i++
        continue
      }
      return true
    }
  }
  return false
}

type ArrayRegionScan = {
  closed: boolean
  lastDelimiterIndex: number
}

function scanArrayRegion(region: string): ArrayRegionScan {
  let quote: '"' | "'" | null = null
  let lastDelimiterIndex = -1
  for (let i = 0; i < region.length; i++) {
    const ch = region[i]
    if (quote !== null) {
      if (ch === '\\') {
        i++
      } else if (ch === quote) {
        if (region[i + 1] === quote) i++
        else quote = null
      }
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
    } else if (ch === ')') {
      return { closed: true, lastDelimiterIndex }
    } else if (ch === '(' || ch === ',') {
      lastDelimiterIndex = i
    }
  }
  return { closed: false, lastDelimiterIndex }
}

/** Locate the active comparison value or array item slot at the cursor. */
export function findComparisonValueContext(
  context: CompletionContext,
  fields: FieldDefinition[],
  signal?: SearchSignal
): ComparisonValueContext | null {
  const tree = syntaxTree(context.state)
  const node = tree.resolveInner(context.pos, -1)
  let comparison = findAncestor(node, 'Comparison')
  if (!comparison) {
    // Error recovery exits Comparison after the first space inside an unclosed
    // quoted string; re-anchor at the opening quote when one is still open.
    const quoteStart = openQuoteStart(context.state.sliceDoc(0, context.pos))
    if (quoteStart >= 0) {
      comparison = findAncestor(tree.resolveInner(quoteStart, -1), 'Comparison')
    }
  }
  if (!comparison) return null

  const fieldNode = comparison.getChild(FieldTerm)
  if (!fieldNode) return null
  const fieldText = context.state.sliceDoc(fieldNode.from, fieldNode.to)
  const resolved = resolveField(fieldText, fields, signal)
  if (!resolved) return null

  const op =
    comparison.getChild(OperatorTerm) ?? comparison.getChild(KeywordOperator)
  if (!op || context.pos <= op.to) return null

  const opText = context.state
    .sliceDoc(op.from, op.to)
    .trim()
    .replace(/\s+/g, ' ')
    .toUpperCase()
  if (opText === 'IS NULL' || opText === 'IS NOT NULL') return null

  const normalizedOp =
    opText === '<>' ? '!=' : opText === 'NOT REGEXP' ? 'REGEXP' : opText
  const explicitType = /::\s*[A-Za-z0-9]+\s*$/.test(fieldText)
  const attributeTargets: FieldDefinition[] = []

  if (usesFieldToken(resolved)) {
    if (resolved.owner !== '') {
      if (!fieldAcceptsOperator(resolved, normalizedOp)) return null
      attributeTargets.push(resolved)
    } else {
      for (const candidate of fields) {
        if (
          !usesFieldToken(candidate) ||
          candidate.owner === '' ||
          !samePath(candidate.path, resolved.path)
        ) {
          continue
        }
        if (explicitType && candidate.type !== resolved.type) continue
        if (fieldAcceptsOperator(candidate, normalizedOp)) {
          attributeTargets.push(candidate)
        }
      }
      if (attributeTargets.length === 0) return null
    }
  } else if (!fieldAcceptsOperator(resolved, normalizedOp)) {
    return null
  }

  const isArrayOp = normalizedOp === 'IN' || normalizedOp === 'NOT IN'
  const afterOp = context.state.sliceDoc(op.to, context.pos)
  const lead = afterOp.match(/^\s*/)?.[0].length ?? 0
  const valueFrom = op.to + lead
  const region = context.state.sliceDoc(valueFrom, context.pos)

  let itemFrom = valueFrom
  if (isArrayOp) {
    if (!region.startsWith('(')) return null
    const scan = scanArrayRegion(region)
    if (scan.closed) return null
    const afterSep = region.slice(scan.lastDelimiterIndex + 1)
    itemFrom =
      valueFrom +
      scan.lastDelimiterIndex +
      1 +
      (afterSep.match(/^\s*/)?.[0].length ?? 0)
  }

  const raw = context.state.sliceDoc(itemFrom, context.pos)
  const openQuote: '"' | "'" | null = raw.startsWith('"')
    ? '"'
    : raw.startsWith("'")
      ? "'"
      : null
  const from = openQuote !== null ? itemFrom + 1 : itemFrom
  const rawTyped = openQuote !== null ? raw.slice(1) : raw

  if (openQuote !== null) {
    if (hasUnescapedQuote(rawTyped, openQuote)) return null
  } else {
    if (/["'\s]/.test(rawTyped)) return null
  }

  const typed =
    openQuote !== null
      ? unquoteQueryString(`${openQuote}${rawTyped}${openQuote}`)
      : rawTyped

  const autoClosed =
    openQuote !== null &&
    context.state.sliceDoc(context.pos, context.pos + 1) === openQuote

  return {
    field: resolved,
    explicitType,
    attributeTargets,
    from,
    typed,
    openQuote,
    autoClosed,
  }
}

export function filterAndRankValues(
  values: readonly string[],
  typed: string
): string[] {
  if (typed === '') return [...values]
  const needle = typed.toLowerCase()
  const startsWith: string[] = []
  const contains: string[] = []
  for (const value of values) {
    const lowered = value.toLowerCase()
    if (lowered.startsWith(needle)) {
      startsWith.push(value)
    } else if (lowered.includes(needle)) {
      contains.push(value)
    }
  }
  return [...startsWith, ...contains]
}

export function valueNeedsQuotes(value: string): boolean {
  if (value.length === 0) return true
  if (
    /^(?:and|or|not|in|is|null|like|contains|regexp|between|where|limit)$/i.test(
      value
    )
  ) {
    return true
  }
  return /[^A-Za-z0-9_.-]/.test(value)
}

const CONTROL_ESCAPES = new Map([
  ['\n', '\\n'],
  ['\r', '\\r'],
  ['\t', '\\t'],
  ['\b', '\\b'],
  ['\f', '\\f'],
])

function escapeQuotedValue(value: string, quote: '"' | "'"): string {
  let out = ''
  for (let i = 0; i < value.length; i++) {
    const ch = value[i]
    if (ch === '\\' || ch === quote) {
      out += `\\${ch}`
    } else {
      const mapped = CONTROL_ESCAPES.get(ch)
      if (mapped !== undefined) {
        out += mapped
      } else {
        const code = ch.charCodeAt(0)
        if (code < 0x20 || code === 0x2028 || code === 0x2029) {
          out += `\\u${code.toString(16).padStart(4, '0')}`
        } else {
          out += ch
        }
      }
    }
  }
  return out
}

export function formatCompletionValue(
  value: string,
  openQuote: '"' | "'" | null,
  autoClosed: boolean
): Completion['apply'] {
  if (openQuote !== null) {
    const escaped = escapeQuotedValue(value, openQuote)
    if (autoClosed) {
      const insert = escaped + openQuote
      return (view, _completion, applyFrom, applyTo) => {
        const nextQuote =
          view.state.sliceDoc(applyTo, applyTo + 1) === openQuote
        const replaceTo = nextQuote ? applyTo + 1 : applyTo
        view.dispatch({
          changes: { from: applyFrom, to: replaceTo, insert },
          selection: { anchor: applyFrom + insert.length },
        })
      }
    }
    return escaped + openQuote
  }
  if (valueNeedsQuotes(value)) {
    return `"${escapeQuotedValue(value, '"')}"`
  }
  return value
}

export function dedupeValues(values: readonly string[]): string[] {
  const seen = new Set<string>()
  const unique: string[] = []
  for (const value of values) {
    if (seen.has(value)) continue
    seen.add(value)
    unique.push(value)
  }
  return unique
}
