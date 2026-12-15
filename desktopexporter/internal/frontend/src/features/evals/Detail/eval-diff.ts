import type { AttributeValue } from '@/types/api-types'
import type { EvalCompareOutputItem } from '../eval-compare'
import type {
  EvalCompareMetadataGroup,
  EvalCompareMetadataRow,
} from './eval-details'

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

export function parseAttemptOrdinal(
  qualifier: string | null | undefined
): number | null {
  if (!qualifier) return null
  const match = /^(?:trial\s+|#)(\d+)$/i.exec(qualifier.trim())
  if (!match) return null
  const num = Number.parseInt(match[1]!, 10)
  return Number.isSafeInteger(num) && num > 0 ? num : null
}

export type EvalCompareOutputPairRow = {
  readonly id: string
  readonly attemptLabel: string | null
  readonly baseItem: EvalCompareOutputItem | null
  readonly targetItem: EvalCompareOutputItem | null
}

export type EvalCompareOutputPairing = {
  readonly hasAttempts: boolean
  readonly rows: readonly EvalCompareOutputPairRow[]
}

/**
 * Pair Base and Target outputs by repeat qualifier (`Trial 1`, `Trial 2`, ...) or
 * fallback ordinal while preserving unmatched attempts in attempt order.
 */
export function pairCompareOutputs(
  baseOutputs: readonly EvalCompareOutputItem[],
  targetOutputs: readonly EvalCompareOutputItem[]
): EvalCompareOutputPairing {
  if (baseOutputs.length === 0 && targetOutputs.length === 0) {
    return { hasAttempts: false, rows: [] }
  }

  const hasAttempts =
    baseOutputs.length > 1 ||
    targetOutputs.length > 1 ||
    baseOutputs.some(item => item.qualifier !== null) ||
    targetOutputs.some(item => item.qualifier !== null)

  if (!hasAttempts) {
    const baseItem = baseOutputs[0] ?? null
    const targetItem = targetOutputs[0] ?? null
    return {
      hasAttempts: false,
      rows: [
        {
          id: `single:${baseItem?.id ?? ''}:${targetItem?.id ?? ''}`,
          attemptLabel: null,
          baseItem,
          targetItem,
        },
      ],
    }
  }

  type OutputBucket = {
    readonly attemptLabel: string
    readonly ordinal: number | null
    readonly order: number
    baseItem: EvalCompareOutputItem | null
    targetItem: EvalCompareOutputItem | null
  }

  const slots: OutputBucket[] = []
  let seq = 0

  const resolveSlotInfo = (
    item: EvalCompareOutputItem,
    fallbackIndex: number
  ) => {
    const label = item.qualifier ?? `Trial ${fallbackIndex + 1}`
    return {
      label,
      ordinal: parseAttemptOrdinal(label),
    }
  }

  for (let i = 0; i < baseOutputs.length; i++) {
    const item = baseOutputs[i]!
    const { label, ordinal } = resolveSlotInfo(item, i)
    slots.push({
      attemptLabel: label,
      ordinal,
      order: seq++,
      baseItem: item,
      targetItem: null,
    })
  }

  for (let j = 0; j < targetOutputs.length; j++) {
    const item = targetOutputs[j]!
    const { label, ordinal } = resolveSlotInfo(item, j)
    const match = slots.find(
      slot =>
        slot.targetItem === null &&
        (slot.attemptLabel === label ||
          (ordinal !== null && slot.ordinal === ordinal))
    )
    if (match) {
      match.targetItem = item
    } else {
      slots.push({
        attemptLabel: label,
        ordinal,
        order: seq++,
        baseItem: null,
        targetItem: item,
      })
    }
  }

  slots.sort((a, b) => {
    if (a.ordinal !== null && b.ordinal !== null && a.ordinal !== b.ordinal) {
      return a.ordinal - b.ordinal
    }
    return a.order - b.order
  })

  return {
    hasAttempts: true,
    rows: slots.map((slot, idx) => ({
      id: `attempt:${idx}:${slot.attemptLabel}:${slot.baseItem?.id ?? ''}:${slot.targetItem?.id ?? ''}`,
      attemptLabel: slot.attemptLabel,
      baseItem: slot.baseItem,
      targetItem: slot.targetItem,
    })),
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

export type DiffMode = 'read' | 'unified' | 'split'

export const DEFAULT_DIFF_CONTEXT_LINES = 3
export const MIN_COLLAPSED_CONTEXT_LINES = 3
export const MAX_LINE_DIFF_LINES = 400
export const MAX_LINE_DIFF_CELLS = 120_000

export type DiffLine = {
  readonly kind: DiffSegmentKind
  readonly text: string
  readonly baseLineNumber: number | null
  readonly targetLineNumber: number | null
  readonly segments: readonly DiffSegment[]
}

export type DiffHunkItem =
  | {
      readonly kind: 'line'
      readonly id: string
      readonly line: DiffLine
    }
  | {
      readonly kind: 'collapsed'
      readonly id: string
      readonly hiddenLines: readonly DiffLine[]
    }

export type SplitDiffRow =
  | {
      readonly kind: 'pair'
      readonly id: string
      readonly left: DiffLine | null
      readonly right: DiffLine | null
    }
  | {
      readonly kind: 'collapsed'
      readonly id: string
      readonly hiddenLines: readonly DiffLine[]
    }

export type LineDiffResult = {
  readonly kind: OutputDiffKind
  readonly overlapRatio: number
  readonly items: readonly DiffHunkItem[]
  readonly splitRows: readonly SplitDiffRow[]
  readonly baseLineCount: number
  readonly targetLineCount: number
  readonly addedCount: number
  readonly removedCount: number
}

export type StructuredLineDiffResult = LineDiffResult & {
  readonly isStructured: boolean
}

function normalizeLineEndings(text: string): string {
  return text.replaceAll('\r\n', '\n').replaceAll('\r', '\n')
}

function splitDiffLines(normalizedText: string): string[] {
  if (normalizedText.length === 0) return []
  return normalizedText.split('\n')
}

type LineOp = {
  readonly kind: DiffSegmentKind
  readonly text: string
  readonly baseLineNumber: number | null
  readonly targetLineNumber: number | null
}

function computeLineOps(
  baseLines: readonly string[],
  targetLines: readonly string[]
): LineOp[] | null {
  const n = baseLines.length
  const m = targetLines.length
  let prefix = 0
  while (
    prefix < n &&
    prefix < m &&
    baseLines[prefix] === targetLines[prefix]
  ) {
    prefix++
  }

  let suffix = 0
  while (
    suffix < n - prefix &&
    suffix < m - prefix &&
    baseLines[n - 1 - suffix] === targetLines[m - 1 - suffix]
  ) {
    suffix++
  }

  const la = n - prefix - suffix
  const lb = m - prefix - suffix
  if (la * lb > MAX_LINE_DIFF_CELLS) {
    return null
  }

  const ops: LineOp[] = []
  for (let k = 0; k < prefix; k++) {
    ops.push({
      kind: 'equal',
      text: baseLines[k]!,
      baseLineNumber: k + 1,
      targetLineNumber: k + 1,
    })
  }

  if (la === 0) {
    for (let j = prefix; j < m - suffix; j++) {
      ops.push({
        kind: 'added',
        text: targetLines[j]!,
        baseLineNumber: null,
        targetLineNumber: j + 1,
      })
    }
  } else if (lb === 0) {
    for (let i = prefix; i < n - suffix; i++) {
      ops.push({
        kind: 'removed',
        text: baseLines[i]!,
        baseLineNumber: i + 1,
        targetLineNumber: null,
      })
    }
  } else {
    const cols = lb + 1
    const dp = new Uint32Array((la + 1) * cols)
    for (let i = la - 1; i >= 0; i--) {
      const aLine = baseLines[prefix + i]!
      const row = i * cols
      const nextRow = (i + 1) * cols
      for (let j = lb - 1; j >= 0; j--) {
        if (aLine === targetLines[prefix + j]) {
          dp[row + j] = dp[nextRow + j + 1]! + 1
        } else {
          const down = dp[nextRow + j]!
          const right = dp[row + j + 1]!
          dp[row + j] = down >= right ? down : right
        }
      }
    }

    const removedBuf: LineOp[] = []
    const addedBuf: LineOp[] = []
    const flushEdits = () => {
      for (const r of removedBuf) ops.push(r)
      for (const a of addedBuf) ops.push(a)
      removedBuf.length = 0
      addedBuf.length = 0
    }

    let i = 0
    let j = 0
    while (i < la && j < lb) {
      const aLine = baseLines[prefix + i]!
      const bLine = targetLines[prefix + j]!
      if (aLine === bLine) {
        flushEdits()
        ops.push({
          kind: 'equal',
          text: aLine,
          baseLineNumber: prefix + i + 1,
          targetLineNumber: prefix + j + 1,
        })
        i++
        j++
      } else if (dp[(i + 1) * cols + j]! >= dp[i * cols + j + 1]!) {
        removedBuf.push({
          kind: 'removed',
          text: aLine,
          baseLineNumber: prefix + i + 1,
          targetLineNumber: null,
        })
        i++
      } else {
        addedBuf.push({
          kind: 'added',
          text: bLine,
          baseLineNumber: null,
          targetLineNumber: prefix + j + 1,
        })
        j++
      }
    }
    while (i < la) {
      removedBuf.push({
        kind: 'removed',
        text: baseLines[prefix + i]!,
        baseLineNumber: prefix + i + 1,
        targetLineNumber: null,
      })
      i++
    }
    while (j < lb) {
      addedBuf.push({
        kind: 'added',
        text: targetLines[prefix + j]!,
        baseLineNumber: null,
        targetLineNumber: prefix + j + 1,
      })
      j++
    }
    flushEdits()
  }

  for (let k = 0; k < suffix; k++) {
    const baseIdx = n - suffix + k
    const targetIdx = m - suffix + k
    ops.push({
      kind: 'equal',
      text: baseLines[baseIdx]!,
      baseLineNumber: baseIdx + 1,
      targetLineNumber: targetIdx + 1,
    })
  }

  return ops
}

function attachIntralineSegments(ops: readonly LineOp[]): DiffLine[] {
  const lines: DiffLine[] = ops.map(op => ({
    kind: op.kind,
    text: op.text,
    baseLineNumber: op.baseLineNumber,
    targetLineNumber: op.targetLineNumber,
    segments: [],
  }))

  let i = 0
  while (i < lines.length) {
    if (lines[i]!.kind === 'equal') {
      i++
      continue
    }
    const remStart = i
    while (i < lines.length && lines[i]!.kind === 'removed') i++
    const addStart = i
    while (i < lines.length && lines[i]!.kind === 'added') i++
    const remCount = addStart - remStart
    const addCount = i - addStart
    if (remCount > 0 && remCount === addCount) {
      for (let offset = 0; offset < remCount; offset++) {
        const remLine = lines[remStart + offset]!
        const addLine = lines[addStart + offset]!
        const wordDiff = diffOutputText(remLine.text, addLine.text)
        if (wordDiff.kind !== 'diff') continue
        const remSegs: DiffSegment[] = []
        const addSegs: DiffSegment[] = []
        for (const seg of wordDiff.segments) {
          if (seg.kind !== 'added') remSegs.push(seg)
          if (seg.kind !== 'removed') addSegs.push(seg)
        }
        lines[remStart + offset] = { ...remLine, segments: remSegs }
        lines[addStart + offset] = { ...addLine, segments: addSegs }
      }
    }
  }

  return lines
}

function computeLineDiffOverlapRatio(
  baseText: string,
  targetText: string,
  baseLines: readonly string[],
  targetLines: readonly string[],
  ops: readonly LineOp[]
): number {
  let substantiveBase = 0
  for (const line of baseLines) {
    if (line.trim().length > 0) substantiveBase++
  }
  let substantiveTarget = 0
  for (const line of targetLines) {
    if (line.trim().length > 0) substantiveTarget++
  }
  let substantiveEqual = 0
  let totalEqual = 0
  for (const op of ops) {
    if (op.kind !== 'equal') continue
    totalEqual++
    if (op.text.trim().length > 0) substantiveEqual++
  }
  const maxSubstantive = Math.max(substantiveBase, substantiveTarget)
  const lineRatio =
    maxSubstantive > 0
      ? substantiveEqual / maxSubstantive
      : Math.max(baseLines.length, targetLines.length) > 0
        ? totalEqual / Math.max(baseLines.length, targetLines.length)
        : 1

  const tokenDiff = diffOutputText(baseText, targetText)
  if (tokenDiff.kind === 'identical') return 1
  if (tokenDiff.kind === 'too-large') return lineRatio
  return Math.max(lineRatio, tokenDiff.overlapRatio)
}

function buildHunkItems(
  lines: readonly DiffLine[],
  contextLines: number
): DiffHunkItem[] {
  const items: DiffHunkItem[] = []
  let lineSeq = 0
  let collapseSeq = 0

  const pushVisibleLines = (slice: readonly DiffLine[]) => {
    for (const line of slice) {
      items.push({ kind: 'line', id: `l-${lineSeq++}`, line })
    }
  }

  let idx = 0
  while (idx < lines.length) {
    if (lines[idx]!.kind !== 'equal') {
      items.push({ kind: 'line', id: `l-${lineSeq++}`, line: lines[idx]! })
      idx++
      continue
    }

    const start = idx
    while (idx < lines.length && lines[idx]!.kind === 'equal') idx++
    const span = lines.slice(start, idx)
    const atStart = start === 0
    const atEnd = idx === lines.length

    if (atStart && atEnd) {
      pushVisibleLines(span)
      continue
    }

    if (atStart) {
      const hiddenCount = span.length - contextLines
      if (hiddenCount >= MIN_COLLAPSED_CONTEXT_LINES) {
        items.push({
          kind: 'collapsed',
          id: `c-${collapseSeq++}`,
          hiddenLines: span.slice(0, hiddenCount),
        })
        pushVisibleLines(span.slice(hiddenCount))
      } else {
        pushVisibleLines(span)
      }
      continue
    }

    if (atEnd) {
      const hiddenCount = span.length - contextLines
      if (hiddenCount >= MIN_COLLAPSED_CONTEXT_LINES) {
        pushVisibleLines(span.slice(0, contextLines))
        items.push({
          kind: 'collapsed',
          id: `c-${collapseSeq++}`,
          hiddenLines: span.slice(contextLines),
        })
      } else {
        pushVisibleLines(span)
      }
      continue
    }

    const visibleContext = contextLines * 2
    const hiddenCount = span.length - visibleContext
    if (hiddenCount >= MIN_COLLAPSED_CONTEXT_LINES) {
      pushVisibleLines(span.slice(0, contextLines))
      items.push({
        kind: 'collapsed',
        id: `c-${collapseSeq++}`,
        hiddenLines: span.slice(contextLines, span.length - contextLines),
      })
      pushVisibleLines(span.slice(span.length - contextLines))
    } else {
      pushVisibleLines(span)
    }
  }

  return items
}

function buildSplitRows(items: readonly DiffHunkItem[]): SplitDiffRow[] {
  const rows: SplitDiffRow[] = []
  let rowSeq = 0
  let idx = 0

  while (idx < items.length) {
    const item = items[idx]!
    if (item.kind === 'collapsed') {
      rows.push({
        kind: 'collapsed',
        id: item.id,
        hiddenLines: item.hiddenLines,
      })
      idx++
      continue
    }

    if (item.line.kind === 'equal') {
      rows.push({
        kind: 'pair',
        id: `s-${rowSeq++}`,
        left: item.line,
        right: item.line,
      })
      idx++
      continue
    }

    const removed: DiffLine[] = []
    const added: DiffLine[] = []
    while (idx < items.length) {
      const next = items[idx]!
      if (next.kind !== 'line' || next.line.kind !== 'removed') break
      removed.push(next.line)
      idx++
    }
    while (idx < items.length) {
      const next = items[idx]!
      if (next.kind !== 'line' || next.line.kind !== 'added') break
      added.push(next.line)
      idx++
    }

    const pairCount = Math.max(removed.length, added.length)
    for (let k = 0; k < pairCount; k++) {
      rows.push({
        kind: 'pair',
        id: `s-${rowSeq++}`,
        left: removed[k] ?? null,
        right: added[k] ?? null,
      })
    }
  }

  return rows
}

/**
 * Build a line-oriented diff with context collapsing, optional intra-line
 * emphasis, and aligned split rows between normalized base and target text.
 */
export function buildLineDiff(
  baseText: string,
  targetText: string,
  contextLines: number = DEFAULT_DIFF_CONTEXT_LINES
): LineDiffResult {
  const normBase = normalizeLineEndings(baseText)
  const normTarget = normalizeLineEndings(targetText)
  const baseLines = splitDiffLines(normBase)
  const targetLines = splitDiffLines(normTarget)

  if (normBase === normTarget) {
    return {
      kind: 'identical',
      overlapRatio: 1,
      items: [],
      splitRows: [],
      baseLineCount: baseLines.length,
      targetLineCount: targetLines.length,
      addedCount: 0,
      removedCount: 0,
    }
  }

  if (
    baseLines.length > MAX_LINE_DIFF_LINES ||
    targetLines.length > MAX_LINE_DIFF_LINES ||
    (baseLines.length <= 1 &&
      targetLines.length <= 1 &&
      (tokenizeOutputText(normBase, MAX_DIFF_TOKENS) === null ||
        tokenizeOutputText(normTarget, MAX_DIFF_TOKENS) === null))
  ) {
    return {
      kind: 'too-large',
      overlapRatio: 0,
      items: [],
      splitRows: [],
      baseLineCount: baseLines.length,
      targetLineCount: targetLines.length,
      addedCount: 0,
      removedCount: 0,
    }
  }

  const ops = computeLineOps(baseLines, targetLines)
  if (ops === null) {
    return {
      kind: 'too-large',
      overlapRatio: 0,
      items: [],
      splitRows: [],
      baseLineCount: baseLines.length,
      targetLineCount: targetLines.length,
      addedCount: 0,
      removedCount: 0,
    }
  }

  const overlapRatio = computeLineDiffOverlapRatio(
    normBase,
    normTarget,
    baseLines,
    targetLines,
    ops
  )
  const lowOverlap = overlapRatio < MIN_DIFF_OVERLAP_RATIO
  const diffLines = lowOverlap
    ? ops.map(op => ({
        kind: op.kind,
        text: op.text,
        baseLineNumber: op.baseLineNumber,
        targetLineNumber: op.targetLineNumber,
        segments: [],
      }))
    : attachIntralineSegments(ops)

  let addedCount = 0
  let removedCount = 0
  for (const line of diffLines) {
    if (line.kind === 'added') addedCount++
    else if (line.kind === 'removed') removedCount++
  }

  const items = buildHunkItems(diffLines, Math.max(0, contextLines))
  const splitRows = buildSplitRows(items)

  return {
    kind: lowOverlap ? 'low-overlap' : 'diff',
    overlapRatio,
    items,
    splitRows,
    baseLineCount: baseLines.length,
    targetLineCount: targetLines.length,
    addedCount,
    removedCount,
  }
}

/** Normalize two AttributeValues (sorting JSON keys) and build their line diff. */
export function buildValueLineDiff(
  baseValue: AttributeValue,
  targetValue: AttributeValue,
  contextLines: number = DEFAULT_DIFF_CONTEXT_LINES
): StructuredLineDiffResult {
  const normBase = normalizeOutputValue(baseValue)
  const normTarget = normalizeOutputValue(targetValue)
  if (normBase.exceedsFormatBudget || normTarget.exceedsFormatBudget) {
    return {
      kind: 'too-large',
      overlapRatio: 0,
      items: [],
      splitRows: [],
      baseLineCount: 0,
      targetLineCount: 0,
      addedCount: 0,
      removedCount: 0,
      isStructured: normTarget.isStructured,
    }
  }
  const result = buildLineDiff(normBase.text, normTarget.text, contextLines)
  return {
    ...result,
    isStructured: normBase.isStructured && normTarget.isStructured,
  }
}

/** Pick default diff mode: Unified for reasonable diffs, Read otherwise. */
export function defaultDiffModeFor(
  diff: Pick<LineDiffResult, 'kind'>
): DiffMode {
  return diff.kind === 'diff' ? 'unified' : 'read'
}

export type EvalCompareMetadataPairEntry =
  | {
      readonly kind: 'pair'
      readonly id: string
      readonly qualifier: string | null
      readonly baseRow: EvalCompareMetadataRow
      readonly targetRow: EvalCompareMetadataRow
      readonly diff: StructuredLineDiffResult
    }
  | {
      readonly kind: 'single'
      readonly id: string
      readonly row: EvalCompareMetadataRow
    }

export type EvalCompareMetadataPairing = {
  readonly canDiff: boolean
  readonly hasDiffs: boolean
  readonly hasQualifiers: boolean
  readonly hasStructured: boolean
  readonly entries: readonly EvalCompareMetadataPairEntry[]
}

/** Pairs Base and Target rows in a differing metadata or extras group for diffing. */
export function pairCompareMetadataRows(
  group: EvalCompareMetadataGroup
): EvalCompareMetadataPairing {
  let hasQualifiers = false
  let hasStructured = false
  const baseRows: EvalCompareMetadataRow[] = []
  const targetRows: EvalCompareMetadataRow[] = []
  const distinctTargetRuns = new Set<string>()

  for (const row of group.rows) {
    if (row.qualifier !== undefined) hasQualifiers = true
    if (
      row.value.kind === 'map' ||
      row.value.kind === 'array' ||
      normalizeOutputValue(row.value).isStructured
    ) {
      hasStructured = true
    }
    if (row.isBase) {
      baseRows.push(row)
    } else {
      targetRows.push(row)
      distinctTargetRuns.add(row.runID)
    }
  }

  if (
    distinctTargetRuns.size > 1 ||
    baseRows.length === 0 ||
    targetRows.length === 0
  ) {
    const entries: EvalCompareMetadataPairEntry[] = []
    for (const row of group.rows) {
      entries.push({ kind: 'single', id: row.id, row })
    }
    return {
      canDiff: false,
      hasDiffs: false,
      hasQualifiers,
      hasStructured,
      entries,
    }
  }

  const entries: EvalCompareMetadataPairEntry[] = []
  let hasDiffs = false
  const pushPair = (
    baseRow: EvalCompareMetadataRow,
    targetRow: EvalCompareMetadataRow,
    qualifier: string | null,
    idx: number
  ) => {
    const diff = buildValueLineDiff(baseRow.value, targetRow.value)
    if (diff.kind !== 'identical') hasDiffs = true
    entries.push({
      kind: 'pair',
      id: `${group.id}:pair:${idx}:${qualifier ?? 'single'}`,
      qualifier,
      baseRow,
      targetRow,
      diff,
    })
  }

  const singleUnqualifiedBase =
    baseRows.length === 1 &&
    baseRows[0]!.qualifier === undefined &&
    targetRows.some(r => r.qualifier !== undefined)
  const singleUnqualifiedTarget =
    targetRows.length === 1 &&
    targetRows[0]!.qualifier === undefined &&
    baseRows.some(r => r.qualifier !== undefined)

  if (singleUnqualifiedBase) {
    const baseRow = baseRows[0]!
    for (let idx = 0; idx < targetRows.length; idx++) {
      const targetRow = targetRows[idx]!
      pushPair(baseRow, targetRow, targetRow.qualifier ?? null, idx)
    }
  } else if (singleUnqualifiedTarget) {
    const targetRow = targetRows[0]!
    for (let idx = 0; idx < baseRows.length; idx++) {
      const baseRow = baseRows[idx]!
      pushPair(baseRow, targetRow, baseRow.qualifier ?? null, idx)
    }
  } else if (
    baseRows.length === 1 &&
    targetRows.length === 1 &&
    baseRows[0]!.qualifier === undefined &&
    targetRows[0]!.qualifier === undefined
  ) {
    pushPair(baseRows[0]!, targetRows[0]!, null, 0)
  } else {
    const matchedTargetIndices = new Set<number>()
    let pairSeq = 0
    for (const baseRow of baseRows) {
      let targetIdx = -1
      if (baseRow.qualifier !== undefined) {
        targetIdx = targetRows.findIndex(
          (candidate, idx) =>
            !matchedTargetIndices.has(idx) &&
            candidate.qualifier === baseRow.qualifier
        )
      }
      if (targetIdx !== -1) {
        matchedTargetIndices.add(targetIdx)
        pushPair(
          baseRow,
          targetRows[targetIdx]!,
          baseRow.qualifier ?? null,
          pairSeq++
        )
      } else {
        entries.push({ kind: 'single', id: baseRow.id, row: baseRow })
      }
    }
    for (let idx = 0; idx < targetRows.length; idx++) {
      if (matchedTargetIndices.has(idx)) continue
      const targetRow = targetRows[idx]!
      entries.push({ kind: 'single', id: targetRow.id, row: targetRow })
    }
    if (hasQualifiers) {
      const decorated = entries.map((entry, order) => ({
        entry,
        order,
        ordinal: parseAttemptOrdinal(
          entry.kind === 'pair' ? entry.qualifier : entry.row.qualifier
        ),
      }))
      decorated.sort((a, b) => {
        if (
          a.ordinal !== null &&
          b.ordinal !== null &&
          a.ordinal !== b.ordinal
        ) {
          return a.ordinal - b.ordinal
        }
        return a.order - b.order
      })
      entries.splice(0, entries.length, ...decorated.map(item => item.entry))
    }
  }

  return {
    canDiff: true,
    hasDiffs,
    hasQualifiers,
    hasStructured,
    entries,
  }
}

export type EvalCompareStepItemCandidate = {
  readonly id: string
  readonly runID: string
  readonly isBase: boolean
  readonly trialLabel: string | null
  readonly value: AttributeValue
}

export type EvalCompareStepPairRow<T extends EvalCompareStepItemCandidate> =
  | {
      readonly kind: 'pair'
      readonly id: string
      readonly attemptLabel: string | null
      readonly baseItem: T
      readonly targetItem: T
      readonly diff: StructuredLineDiffResult
    }
  | {
      readonly kind: 'single'
      readonly id: string
      readonly side: 'base' | 'target'
      readonly attemptLabel: string | null
      readonly item: T
    }

export type EvalCompareStepPairing<T extends EvalCompareStepItemCandidate> = {
  readonly hasAttempts: boolean
  readonly hasBothSides: boolean
  readonly canDiff: boolean
  readonly hasDiffs: boolean
  readonly entries: readonly EvalCompareStepPairRow<T>[]
}

type StepAttemptInfo = {
  readonly label: string | null
  readonly ordinal: number | null
}

function resolveStepAttemptInfo(
  item: EvalCompareStepItemCandidate,
  fallbackIndex: number,
  hasAttempts: boolean
): StepAttemptInfo {
  const raw = item.trialLabel?.trim() || null
  if (raw) {
    return { label: raw, ordinal: parseAttemptOrdinal(raw) }
  }
  if (!hasAttempts) {
    return { label: null, ordinal: null }
  }
  return { label: `Trial ${fallbackIndex + 1}`, ordinal: fallbackIndex + 1 }
}

/**
 * Pair Base and Target step field values (`error_message`, `input`, `output`, `extras`)
 * by repeat trial label (`Trial 1`, `Trial 2`, ...) while preserving unmatched attempts.
 */
export function pairCompareStepItems<T extends EvalCompareStepItemCandidate>(
  items: readonly T[],
  fieldKey: string
): EvalCompareStepPairing<T> {
  const baseItems: T[] = []
  const targetItems: T[] = []
  const distinctTargetRuns = new Set<string>()
  let hasQualifiers = false

  for (const item of items) {
    if (item.trialLabel?.trim()) hasQualifiers = true
    if (item.isBase) {
      baseItems.push(item)
    } else {
      targetItems.push(item)
      distinctTargetRuns.add(item.runID)
    }
  }

  const hasAttempts =
    hasQualifiers || baseItems.length > 1 || targetItems.length > 1
  const hasBothSides = baseItems.length > 0 && targetItems.length > 0

  const sortEntries = (
    list: EvalCompareStepPairRow<T>[]
  ): EvalCompareStepPairRow<T>[] => {
    if (!hasAttempts) return list
    const decorated = list.map((entry, order) => ({
      entry,
      order,
      ordinal: parseAttemptOrdinal(entry.attemptLabel),
    }))
    decorated.sort((a, b) => {
      if (a.ordinal !== null && b.ordinal !== null && a.ordinal !== b.ordinal) {
        return a.ordinal - b.ordinal
      }
      return a.order - b.order
    })
    return decorated.map(d => d.entry)
  }

  if (distinctTargetRuns.size > 1 || !hasBothSides) {
    let baseSeq = 0
    let targetSeq = 0
    const singles: EvalCompareStepPairRow<T>[] = []
    for (const item of items) {
      const seqIdx = item.isBase ? baseSeq++ : targetSeq++
      const { label } = resolveStepAttemptInfo(item, seqIdx, hasAttempts)
      singles.push({
        kind: 'single',
        id: item.id,
        side: item.isBase ? 'base' : 'target',
        attemptLabel: label,
        item,
      })
    }
    return {
      hasAttempts,
      hasBothSides,
      canDiff: false,
      hasDiffs: false,
      entries: sortEntries(singles),
    }
  }

  const entries: EvalCompareStepPairRow<T>[] = []
  let hasDiffs = false
  let pairSeq = 0
  const pushPair = (
    baseItem: T,
    targetItem: T,
    attemptLabel: string | null
  ) => {
    const diff = buildValueLineDiff(baseItem.value, targetItem.value)
    if (diff.kind !== 'identical') hasDiffs = true
    entries.push({
      kind: 'pair',
      id: `${fieldKey}:pair:${pairSeq++}:${attemptLabel ?? 'single'}:${baseItem.id}:${targetItem.id}`,
      attemptLabel,
      baseItem,
      targetItem,
      diff,
    })
  }

  const singleUnqualifiedBase =
    baseItems.length === 1 &&
    !baseItems[0]!.trialLabel?.trim() &&
    targetItems.some(t => Boolean(t.trialLabel?.trim()))
  const singleUnqualifiedTarget =
    targetItems.length === 1 &&
    !targetItems[0]!.trialLabel?.trim() &&
    baseItems.some(b => Boolean(b.trialLabel?.trim()))

  if (singleUnqualifiedBase) {
    const baseItem = baseItems[0]!
    for (let idx = 0; idx < targetItems.length; idx++) {
      const targetItem = targetItems[idx]!
      const { label } = resolveStepAttemptInfo(targetItem, idx, hasAttempts)
      pushPair(baseItem, targetItem, label)
    }
  } else if (singleUnqualifiedTarget) {
    const targetItem = targetItems[0]!
    for (let idx = 0; idx < baseItems.length; idx++) {
      const baseItem = baseItems[idx]!
      const { label } = resolveStepAttemptInfo(baseItem, idx, hasAttempts)
      pushPair(baseItem, targetItem, label)
    }
  } else if (
    !hasAttempts &&
    baseItems.length === 1 &&
    targetItems.length === 1
  ) {
    pushPair(baseItems[0]!, targetItems[0]!, null)
  } else {
    const matchedTargetIndices = new Set<number>()
    for (let bIdx = 0; bIdx < baseItems.length; bIdx++) {
      const baseItem = baseItems[bIdx]!
      const bInfo = resolveStepAttemptInfo(baseItem, bIdx, hasAttempts)
      const targetIdx = targetItems.findIndex((candidate, tIdx) => {
        if (matchedTargetIndices.has(tIdx)) return false
        const tInfo = resolveStepAttemptInfo(candidate, tIdx, hasAttempts)
        return (
          tInfo.label === bInfo.label ||
          (bInfo.ordinal !== null && tInfo.ordinal === bInfo.ordinal)
        )
      })
      if (targetIdx !== -1) {
        matchedTargetIndices.add(targetIdx)
        pushPair(baseItem, targetItems[targetIdx]!, bInfo.label)
      } else {
        entries.push({
          kind: 'single',
          id: baseItem.id,
          side: 'base',
          attemptLabel: bInfo.label,
          item: baseItem,
        })
      }
    }
    for (let tIdx = 0; tIdx < targetItems.length; tIdx++) {
      if (matchedTargetIndices.has(tIdx)) continue
      const targetItem = targetItems[tIdx]!
      const { label } = resolveStepAttemptInfo(targetItem, tIdx, hasAttempts)
      entries.push({
        kind: 'single',
        id: targetItem.id,
        side: 'target',
        attemptLabel: label,
        item: targetItem,
      })
    }
  }

  return {
    hasAttempts,
    hasBothSides: true,
    canDiff: true,
    hasDiffs,
    entries: sortEntries(entries),
  }
}
