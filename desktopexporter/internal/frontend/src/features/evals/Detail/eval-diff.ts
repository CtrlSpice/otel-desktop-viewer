import type { AttributeValue } from '@/types/api-types'
import type { EvalCompareOutputItem } from '../eval-compare'

export const MAX_DIFF_TOKENS = 1500
export const MIN_DIFF_OVERLAP_RATIO = 0.25

const MAX_FORMATTED_JSON_CHARS = 1_048_576
const MAX_JSON_DEPTH = 64

export type DiffSegmentKind = 'equal' | 'removed' | 'added'

export type DiffSegment = {
  readonly kind: DiffSegmentKind
  readonly text: string
}

export type OutputDiffKind = 'identical' | 'diff' | 'low-overlap' | 'too-large'

export type OutputDiffResult = {
  readonly kind: OutputDiffKind
  readonly segments: readonly DiffSegment[]
  readonly overlapRatio: number
}

export type NormalizedOutput = {
  readonly text: string
  readonly isStructured: boolean
  readonly exceedsFormatBudget: boolean
}

type JsonPrimitive = null | boolean | number | string
type JsonNode =
  JsonPrimitive | readonly JsonNode[] | { readonly [key: string]: JsonNode }

function isJsonPrimitive(value: unknown): value is JsonPrimitive {
  return (
    value === null ||
    typeof value === 'boolean' ||
    typeof value === 'number' ||
    typeof value === 'string'
  )
}

function isJsonArray(value: unknown): value is readonly JsonNode[] {
  return Array.isArray(value) && value.every(isJsonNode)
}

function isJsonRecord(
  value: unknown
): value is { readonly [key: string]: JsonNode } {
  if (typeof value !== 'object' || value === null || Array.isArray(value)) {
    return false
  }
  for (const entry of Object.values(value)) {
    if (!isJsonNode(entry)) return false
  }
  return true
}

function isJsonNode(value: unknown): value is JsonNode {
  return isJsonPrimitive(value) || isJsonArray(value) || isJsonRecord(value)
}

function isJsonString(node: JsonNode): node is string {
  return typeof node === 'string'
}

function isJsonBoolean(node: JsonNode): node is boolean {
  return typeof node === 'boolean'
}

function isJsonNumber(node: JsonNode): node is number {
  return typeof node === 'number'
}

function isJsonArrayNode(node: JsonNode): node is readonly JsonNode[] {
  return Array.isArray(node)
}

function compareKeys(left: string, right: string): number {
  return left < right ? -1 : left > right ? 1 : 0
}

function parseJsonContainer(raw: string): JsonNode | null {
  const trimmed = raw.trim()
  if (
    trimmed.length > MAX_FORMATTED_JSON_CHARS ||
    (!trimmed.startsWith('{') && !trimmed.startsWith('['))
  ) {
    return null
  }
  try {
    const parsed: unknown = JSON.parse(trimmed)
    return isJsonNode(parsed) && !isJsonPrimitive(parsed) ? parsed : null
  } catch {
    return null
  }
}

function formatNumberLiteral(number: number): string {
  if (!Number.isFinite(number)) return JSON.stringify(String(number))
  return Object.is(number, -0) ? '-0' : String(number)
}

const FORMAT_LIMIT = Symbol('format-limit')

function formatJsonNodePretty(node: JsonNode): string | null {
  const parts: string[] = []
  let chars = 0
  const push = (chunk: string) => {
    chars += chunk.length
    if (chars > MAX_FORMATTED_JSON_CHARS) throw FORMAT_LIMIT
    parts.push(chunk)
  }

  function visit(current: JsonNode, depth: number): void {
    if (depth > MAX_JSON_DEPTH) throw FORMAT_LIMIT
    if (current === null) {
      push('null')
      return
    }
    if (isJsonBoolean(current)) {
      push(current ? 'true' : 'false')
      return
    }
    if (isJsonNumber(current)) {
      push(formatNumberLiteral(current))
      return
    }
    if (isJsonString(current)) {
      push(JSON.stringify(current))
      return
    }
    if (isJsonArrayNode(current)) {
      if (current.length === 0) {
        push('[]')
        return
      }
      push('[\n')
      for (let i = 0; i < current.length; i++) {
        push('  '.repeat(depth + 1))
        visit(current[i]!, depth + 1)
        push(i < current.length - 1 ? ',\n' : '\n')
      }
      push('  '.repeat(depth))
      push(']')
      return
    }
    const keys = Object.keys(current).sort(compareKeys)
    if (keys.length === 0) {
      push('{}')
      return
    }
    push('{\n')
    for (let i = 0; i < keys.length; i++) {
      const key = keys[i]!
      push('  '.repeat(depth + 1))
      push(JSON.stringify(key))
      push(': ')
      visit(current[key]!, depth + 1)
      push(i < keys.length - 1 ? ',\n' : '\n')
    }
    push('  '.repeat(depth))
    push('}')
  }

  try {
    visit(node, 0)
    return parts.join('')
  } catch (error) {
    if (error === FORMAT_LIMIT) return null
    throw error
  }
}

function formatAttributePretty(value: AttributeValue): string | null {
  const parts: string[] = []
  let chars = 0
  const push = (chunk: string) => {
    chars += chunk.length
    if (chars > MAX_FORMATTED_JSON_CHARS) throw FORMAT_LIMIT
    parts.push(chunk)
  }

  function visit(current: AttributeValue, depth: number): void {
    if (depth > MAX_JSON_DEPTH) throw FORMAT_LIMIT
    switch (current.kind) {
      case 'empty':
        push('null')
        return
      case 'bool':
        push(current.value ? 'true' : 'false')
        return
      case 'int64':
        push(current.value.toString())
        return
      case 'double':
        push(formatNumberLiteral(current.value))
        return
      case 'string':
      case 'bytes':
        push(JSON.stringify(current.value))
        return
      case 'array': {
        const items = current.value
        if (items.length === 0) {
          push('[]')
          return
        }
        push('[\n')
        for (let i = 0; i < items.length; i++) {
          push('  '.repeat(depth + 1))
          visit(items[i]!, depth + 1)
          push(i < items.length - 1 ? ',\n' : '\n')
        }
        push('  '.repeat(depth))
        push(']')
        return
      }
      case 'map': {
        if (current.value.length === 0) {
          push('{}')
          return
        }
        const sortedEntries = [...current.value].sort((a, b) =>
          compareKeys(a.key, b.key)
        )
        push('{\n')
        for (let i = 0; i < sortedEntries.length; i++) {
          const entry = sortedEntries[i]!
          push('  '.repeat(depth + 1))
          push(JSON.stringify(entry.key))
          push(': ')
          visit(entry.value, depth + 1)
          push(i < sortedEntries.length - 1 ? ',\n' : '\n')
        }
        push('  '.repeat(depth))
        push('}')
        return
      }
    }
  }

  try {
    visit(value, 0)
    return parts.join('')
  } catch (error) {
    if (error === FORMAT_LIMIT) return null
    throw error
  }
}

export function normalizeOutputValue(value: AttributeValue): NormalizedOutput {
  switch (value.kind) {
    case 'empty':
      return { text: '', isStructured: false, exceedsFormatBudget: false }
    case 'bool':
      return {
        text: value.value ? 'true' : 'false',
        isStructured: false,
        exceedsFormatBudget: false,
      }
    case 'int64':
      return {
        text: value.value.toString(),
        isStructured: false,
        exceedsFormatBudget: false,
      }
    case 'double':
      return {
        text: Number.isFinite(value.value)
          ? Object.is(value.value, -0)
            ? '-0'
            : String(value.value)
          : String(value.value),
        isStructured: false,
        exceedsFormatBudget: false,
      }
    case 'bytes':
      return {
        text: value.value,
        isStructured: false,
        exceedsFormatBudget: false,
      }
    case 'string': {
      const parsed = parseJsonContainer(value.value)
      if (!parsed) {
        return {
          text: value.value,
          isStructured: false,
          exceedsFormatBudget: false,
        }
      }
      const pretty = formatJsonNodePretty(parsed)
      if (pretty === null) {
        return {
          text: value.value,
          isStructured: true,
          exceedsFormatBudget: true,
        }
      }
      return { text: pretty, isStructured: true, exceedsFormatBudget: false }
    }
    case 'array':
    case 'map': {
      const pretty = formatAttributePretty(value)
      if (pretty === null) {
        return { text: '', isStructured: true, exceedsFormatBudget: true }
      }
      return { text: pretty, isStructured: true, exceedsFormatBudget: false }
    }
  }
}

const TOKEN_PATTERN = /[\p{L}\p{N}_]+|\r\n|[^\S\r\n]+|[\s\S]/gu
const WORD_TOKEN_PATTERN = /[\p{L}\p{N}]/u
const WHITESPACE_ONLY_PATTERN = /^\s+$/u
const NEWLINE_PATTERN = /[\r\n]/

/**
 * Tokenize text on whitespace + word/punctuation boundaries while preserving
 * exact whitespace and newlines. Returns `null` when exceeding `maxTokens`.
 */
export function tokenizeOutputText(
  text: string,
  maxTokens: number = MAX_DIFF_TOKENS
): string[] | null {
  if (text.length === 0) return []
  const tokens: string[] = []
  TOKEN_PATTERN.lastIndex = 0
  let match = TOKEN_PATTERN.exec(text)
  while (match !== null) {
    tokens.push(match[0])
    if (tokens.length > maxTokens) return null
    match = TOKEN_PATTERN.exec(text)
  }
  return tokens
}

type DiffOp = {
  readonly kind: DiffSegmentKind
  readonly token: string
}

function computeTokenOps(
  baseTokens: readonly string[],
  targetTokens: readonly string[]
): DiffOp[] {
  const n = baseTokens.length
  const m = targetTokens.length
  let prefix = 0
  while (
    prefix < n &&
    prefix < m &&
    baseTokens[prefix] === targetTokens[prefix]
  ) {
    prefix++
  }

  let suffix = 0
  while (
    suffix < n - prefix &&
    suffix < m - prefix &&
    baseTokens[n - 1 - suffix] === targetTokens[m - 1 - suffix]
  ) {
    suffix++
  }

  const ops: DiffOp[] = []
  for (let k = 0; k < prefix; k++) {
    ops.push({ kind: 'equal', token: baseTokens[k]! })
  }

  const la = n - prefix - suffix
  const lb = m - prefix - suffix

  if (la === 0) {
    for (let j = prefix; j < m - suffix; j++) {
      ops.push({ kind: 'added', token: targetTokens[j]! })
    }
  } else if (lb === 0) {
    for (let i = prefix; i < n - suffix; i++) {
      ops.push({ kind: 'removed', token: baseTokens[i]! })
    }
  } else {
    const cols = lb + 1
    const dp = new Uint16Array((la + 1) * cols)
    for (let i = la - 1; i >= 0; i--) {
      const aTok = baseTokens[prefix + i]!
      const row = i * cols
      const nextRow = (i + 1) * cols
      for (let j = lb - 1; j >= 0; j--) {
        if (aTok === targetTokens[prefix + j]) {
          dp[row + j] = dp[nextRow + j + 1]! + 1
        } else {
          const down = dp[nextRow + j]!
          const right = dp[row + j + 1]!
          dp[row + j] = down >= right ? down : right
        }
      }
    }

    let i = 0
    let j = 0
    while (i < la && j < lb) {
      const aTok = baseTokens[prefix + i]!
      const bTok = targetTokens[prefix + j]!
      if (aTok === bTok) {
        const curScore = dp[i * cols + j]!
        if (
          WHITESPACE_ONLY_PATTERN.test(aTok) &&
          dp[(i + 1) * cols + j]! === curScore
        ) {
          ops.push({ kind: 'removed', token: aTok })
          i++
        } else if (
          WHITESPACE_ONLY_PATTERN.test(bTok) &&
          dp[i * cols + j + 1]! === curScore
        ) {
          ops.push({ kind: 'added', token: bTok })
          j++
        } else {
          ops.push({ kind: 'equal', token: aTok })
          i++
          j++
        }
      } else if (dp[(i + 1) * cols + j]! >= dp[i * cols + j + 1]!) {
        ops.push({ kind: 'removed', token: aTok })
        i++
      } else {
        ops.push({ kind: 'added', token: bTok })
        j++
      }
    }
    while (i < la) {
      ops.push({ kind: 'removed', token: baseTokens[prefix + i]! })
      i++
    }
    while (j < lb) {
      ops.push({ kind: 'added', token: targetTokens[prefix + j]! })
      j++
    }
  }

  for (let k = n - suffix; k < n; k++) {
    ops.push({ kind: 'equal', token: baseTokens[k]! })
  }

  return ops
}

function computeOverlapRatio(
  baseTokens: readonly string[],
  targetTokens: readonly string[],
  ops: readonly DiffOp[]
): number {
  let baseWords = 0
  let baseNonWs = 0
  for (const token of baseTokens) {
    if (!WHITESPACE_ONLY_PATTERN.test(token)) {
      baseNonWs++
      if (WORD_TOKEN_PATTERN.test(token)) baseWords++
    }
  }

  let targetWords = 0
  let targetNonWs = 0
  for (const token of targetTokens) {
    if (!WHITESPACE_ONLY_PATTERN.test(token)) {
      targetNonWs++
      if (WORD_TOKEN_PATTERN.test(token)) targetWords++
    }
  }

  let equalWords = 0
  let equalNonWs = 0
  for (const op of ops) {
    if (op.kind !== 'equal') continue
    if (!WHITESPACE_ONLY_PATTERN.test(op.token)) {
      equalNonWs++
      if (WORD_TOKEN_PATTERN.test(op.token)) equalWords++
    }
  }

  const maxWords = Math.max(baseWords, targetWords)
  if (maxWords > 0) {
    return equalWords / maxWords
  }
  const maxNonWs = Math.max(baseNonWs, targetNonWs)
  if (maxNonWs > 0) {
    return equalNonWs / maxNonWs
  }
  return 0
}

function canonicalizeHunks(segments: readonly DiffSegment[]): DiffSegment[] {
  const out: DiffSegment[] = []
  let removedParts: string[] = []
  let addedParts: string[] = []

  const flushEdits = () => {
    if (removedParts.length > 0) {
      const text = removedParts.join('')
      if (out.length > 0 && out[out.length - 1]!.kind === 'removed') {
        const prev = out.pop()!
        out.push({ kind: 'removed', text: prev.text + text })
      } else {
        out.push({ kind: 'removed', text })
      }
      removedParts = []
    }
    if (addedParts.length > 0) {
      const text = addedParts.join('')
      if (out.length > 0 && out[out.length - 1]!.kind === 'added') {
        const prev = out.pop()!
        out.push({ kind: 'added', text: prev.text + text })
      } else {
        out.push({ kind: 'added', text })
      }
      addedParts = []
    }
  }

  for (const seg of segments) {
    if (seg.text.length === 0) continue
    if (seg.kind === 'equal') {
      flushEdits()
      if (out.length > 0 && out[out.length - 1]!.kind === 'equal') {
        const prev = out.pop()!
        out.push({ kind: 'equal', text: prev.text + seg.text })
      } else {
        out.push(seg)
      }
    } else if (seg.kind === 'removed') {
      removedParts.push(seg.text)
    } else {
      addedParts.push(seg.text)
    }
  }
  flushEdits()
  return out
}

function buildDiffSegments(ops: readonly DiffOp[]): DiffSegment[] {
  const raw: DiffSegment[] = []
  for (const op of ops) {
    raw.push({ kind: op.kind, text: op.token })
  }
  const merged = canonicalizeHunks(raw)
  const coalesced: DiffSegment[] = []
  for (let i = 0; i < merged.length; i++) {
    const seg = merged[i]!
    const prev = i > 0 ? merged[i - 1] : undefined
    const next = i + 1 < merged.length ? merged[i + 1] : undefined
    if (
      seg.kind === 'equal' &&
      prev !== undefined &&
      prev.kind !== 'equal' &&
      next !== undefined &&
      next.kind !== 'equal' &&
      WHITESPACE_ONLY_PATTERN.test(seg.text) &&
      !NEWLINE_PATTERN.test(seg.text)
    ) {
      coalesced.push({ kind: 'removed', text: seg.text })
      coalesced.push({ kind: 'added', text: seg.text })
    } else {
      coalesced.push(seg)
    }
  }
  return canonicalizeHunks(coalesced)
}

export function diffOutputText(
  baseText: string,
  targetText: string
): OutputDiffResult {
  if (baseText === targetText) {
    return {
      kind: 'identical',
      segments: baseText.length > 0 ? [{ kind: 'equal', text: baseText }] : [],
      overlapRatio: 1,
    }
  }

  const baseTokens = tokenizeOutputText(baseText, MAX_DIFF_TOKENS)
  const targetTokens = tokenizeOutputText(targetText, MAX_DIFF_TOKENS)
  if (baseTokens === null || targetTokens === null) {
    return {
      kind: 'too-large',
      segments: [],
      overlapRatio: 0,
    }
  }

  const ops = computeTokenOps(baseTokens, targetTokens)
  const overlapRatio = computeOverlapRatio(baseTokens, targetTokens, ops)
  if (overlapRatio < MIN_DIFF_OVERLAP_RATIO) {
    return {
      kind: 'low-overlap',
      segments: [],
      overlapRatio,
    }
  }

  return {
    kind: 'diff',
    segments: buildDiffSegments(ops),
    overlapRatio,
  }
}

export type StructuredOutputDiffResult = OutputDiffResult & {
  readonly isStructured: boolean
}

export function diffOutputValues(
  baseValue: AttributeValue,
  targetValue: AttributeValue
): StructuredOutputDiffResult {
  const normBase = normalizeOutputValue(baseValue)
  const normTarget = normalizeOutputValue(targetValue)
  if (normBase.exceedsFormatBudget || normTarget.exceedsFormatBudget) {
    return {
      kind: 'too-large',
      segments: [],
      overlapRatio: 0,
      isStructured: normTarget.isStructured,
    }
  }
  const result = diffOutputText(normBase.text, normTarget.text)
  return {
    ...result,
    isStructured: normBase.isStructured && normTarget.isStructured,
  }
}

export function findMatchingBaseOutput(
  baseOutputs: readonly EvalCompareOutputItem[],
  targetItem: EvalCompareOutputItem
): EvalCompareOutputItem | null {
  if (baseOutputs.length === 0) return null
  if (targetItem.qualifier !== null) {
    const exact = baseOutputs.find(
      baseItem => baseItem.qualifier === targetItem.qualifier
    )
    if (exact) return exact
    if (baseOutputs.length === 1 && baseOutputs[0]!.qualifier === null) {
      return baseOutputs[0]!
    }
    return null
  }
  const single = baseOutputs.find(baseItem => baseItem.qualifier === null)
  return single ?? baseOutputs[0] ?? null
}
