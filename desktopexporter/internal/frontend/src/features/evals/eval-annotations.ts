import type { AttributeValue } from '@/types/api-types'
import type {
  EvalAnnotationScope,
  EvalCase,
  EvalCaseDetail,
  EvalRunDetail,
  EvalRunSummary,
  EvalStoredFacet,
  EvalTagFacet,
  EvalTagSummary,
} from '@/types/eval-types'
import { JsonRpcError } from '@/services/service-error'

export const MAX_EVAL_TAG_RUNES = 48
export const MAX_EVAL_NOTE_RUNES = 2000

const STORED_FACET_KEYS: readonly string[] = [
  'category',
  'difficulty',
  'domain',
  'tags',
]

export type EvalStoredFacetPair = {
  readonly key: string
  readonly value: string
}

export type EvalAnnotationDraftTarget = {
  readonly scopeKind: EvalAnnotationScope
  readonly evaluation: string
  readonly scopeKey: string
}

export type EvalAnnotationOverlayEntry = {
  readonly tags?: readonly string[]
  readonly note?: string | null
}

export type EvalAnnotationOverlayMap = ReadonlyMap<
  string,
  EvalAnnotationOverlayEntry
>

export type EvalLocalAnnotationFacets = {
  readonly hasAnyAnnotations: boolean
  readonly tags: readonly EvalTagFacet[]
  readonly hasNoteCount: number
  readonly untaggedCount: number
}

export type EvalLocalAnnotationFilterState = {
  readonly tags: readonly string[]
  readonly hasNote: boolean
  readonly untagged: boolean
}

export type EvalAnnotationFilterItem = {
  readonly localTags?: readonly string[]
  readonly localNote?: string | null
}

export type EvalTagSuggestion = {
  readonly tag: string
  readonly count: number
}

export type EvalAnnotationTargetStatus = {
  readonly tags: readonly string[]
  readonly note: string | null
  readonly tagPending: boolean
  readonly notePending: boolean
  readonly tagError: string | null
  readonly noteError: string | null
  readonly noteSaved: boolean
}

export type EvalAnnotationHandlers = {
  readonly getState?: (
    target: EvalAnnotationDraftTarget,
    fallbackTags?: readonly string[],
    fallbackNote?: string | null
  ) => EvalAnnotationTargetStatus
  readonly suggestions?: readonly EvalTagSuggestion[]
  readonly onAddTag?: (
    target: EvalAnnotationDraftTarget,
    tag: string
  ) => void | Promise<boolean>
  readonly onRemoveTag?: (
    target: EvalAnnotationDraftTarget,
    tag: string
  ) => void | Promise<boolean>
  readonly onSaveNote?: (
    target: EvalAnnotationDraftTarget,
    note: string
  ) => void | Promise<boolean>
  readonly onClearErrors?: (target: EvalAnnotationDraftTarget) => void
}

export type EvalCompareFacetEntry = {
  readonly evalCase: EvalCase
}

export type EvalCompareFacetRow = {
  readonly entriesByRunID: ReadonlyMap<string, EvalCompareFacetEntry>
}

export function evalAnnotationTargetKey(
  scopeKind: EvalAnnotationScope,
  evaluation: string,
  scopeKey: string
): string {
  return `${scopeKind}\0${evaluation.trim()}\0${scopeKey.trim()}`
}

export function resolveAnnotationEvaluation(
  evaluation: string | null | undefined
): string {
  return (evaluation ?? '').trim()
}

export function resolveCaseAnnotationTarget(
  evaluation: string | null | undefined,
  tc: Pick<EvalCase, 'id' | 'sourceCaseID' | 'compareKey'>
): EvalAnnotationDraftTarget {
  return {
    scopeKind: 'case',
    evaluation: resolveAnnotationEvaluation(evaluation),
    scopeKey: tc.compareKey?.trim() || tc.sourceCaseID?.trim() || tc.id,
  }
}

export function resolveExperimentAnnotationTarget(
  runID: string
): EvalAnnotationDraftTarget {
  return {
    scopeKind: 'experiment',
    evaluation: '',
    scopeKey: runID.trim(),
  }
}

export function hasControlCharacters(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || (code >= 0x7f && code <= 0x9f)) {
      return true
    }
  }
  return false
}

export function runeCount(value: string): number {
  return Array.from(value).length
}

export function normalizeEvalTagDraft(
  raw: string
):
  | { readonly ok: true; readonly tag: string }
  | { readonly ok: false; readonly message: string } {
  if (hasControlCharacters(raw)) {
    return {
      ok: false,
      message: 'Tags cannot contain control characters.',
    }
  }
  const parts = raw.trim().split(/\s+/)
  const collapsed = parts.length === 1 && parts[0] === '' ? '' : parts.join(' ')
  const normalized = collapsed.toLowerCase()
  const count = runeCount(normalized)
  if (count === 0) {
    return {
      ok: false,
      message: 'Enter a tag.',
    }
  }
  if (count > MAX_EVAL_TAG_RUNES) {
    return {
      ok: false,
      message: `Tags must be ${MAX_EVAL_TAG_RUNES} characters or fewer.`,
    }
  }
  return { ok: true, tag: normalized }
}

export function normalizeEvalNoteDraft(
  raw: string
):
  | { readonly ok: true; readonly note: string }
  | { readonly ok: false; readonly message: string } {
  const trimmed = raw.trim()
  if (runeCount(trimmed) > MAX_EVAL_NOTE_RUNES) {
    return {
      ok: false,
      message: `Notes must be ${MAX_EVAL_NOTE_RUNES} characters or fewer.`,
    }
  }
  return { ok: true, note: trimmed }
}

export function formatEvalAnnotationError(error: Error | string): string {
  if (error instanceof JsonRpcError) {
    switch (error.code) {
      case -32020:
        return 'This target cannot be annotated.'
      case -32021:
        return `Enter a valid tag up to ${MAX_EVAL_TAG_RUNES} characters.`
      case -32022:
        return `Notes must be ${MAX_EVAL_NOTE_RUNES} characters or fewer.`
      case -32023:
        return 'Evaluation run or case was not found.'
      default:
        return error.message || 'Unable to save annotation.'
    }
  }
  if (error instanceof Error) {
    return error.message || 'Unable to save annotation.'
  }
  return error || 'Unable to save annotation.'
}

export function applyAnnotationOverlayToRunDetail(
  run: EvalRunDetail,
  overlays: EvalAnnotationOverlayMap
): EvalRunDetail {
  if (overlays.size === 0) return run

  const expKey = evalAnnotationTargetKey('experiment', '', run.id)
  const expOverlay = overlays.get(expKey)
  const evaluation = resolveAnnotationEvaluation(run.dataset)

  let casesChanged = false
  const nextCases: EvalCase[] = []
  let taggedCaseCount = 0

  for (const tc of run.cases) {
    const scopeKey = tc.compareKey?.trim() || tc.sourceCaseID?.trim() || tc.id
    const caseKey = evalAnnotationTargetKey('case', evaluation, scopeKey)
    const caseOverlay = overlays.get(caseKey)

    const nextTags = caseOverlay?.tags ?? tc.localTags ?? []
    const nextNote =
      caseOverlay && caseOverlay.note !== undefined
        ? caseOverlay.note
        : (tc.localNote ?? null)

    if (nextTags.length > 0 || (nextNote !== null && nextNote.trim() !== '')) {
      taggedCaseCount++
    }

    if (caseOverlay) {
      casesChanged = true
      nextCases.push({
        ...tc,
        localTags: nextTags,
        localNote: nextNote,
      })
    } else {
      nextCases.push(tc)
    }
  }

  if (!expOverlay && !casesChanged) return run

  return {
    ...run,
    localTags: expOverlay?.tags ?? run.localTags ?? [],
    localNote:
      expOverlay && expOverlay.note !== undefined
        ? expOverlay.note
        : (run.localNote ?? null),
    taggedCaseCount: casesChanged
      ? taggedCaseCount
      : (run.taggedCaseCount ?? 0),
    cases: casesChanged ? nextCases : run.cases,
  }
}

export function applyAnnotationOverlayToRunSummaries(
  runs: readonly EvalRunSummary[],
  hydratedRunsByID: ReadonlyMap<string, EvalRunDetail>,
  overlays: EvalAnnotationOverlayMap
): readonly EvalRunSummary[] {
  if (overlays.size === 0 && hydratedRunsByID.size === 0) return runs

  const nextRuns: EvalRunSummary[] = []
  let changed = false

  for (const run of runs) {
    const expKey = evalAnnotationTargetKey('experiment', '', run.id)
    const expOverlay = overlays.get(expKey)
    const hydrated = hydratedRunsByID.get(run.id)

    let nextTaggedCount = run.taggedCaseCount ?? 0
    if (hydrated && overlays.size > 0) {
      const overlaid = applyAnnotationOverlayToRunDetail(hydrated, overlays)
      if (overlaid.taggedCaseCount !== undefined) {
        nextTaggedCount = overlaid.taggedCaseCount
      }
    }

    if (expOverlay || nextTaggedCount !== (run.taggedCaseCount ?? 0)) {
      changed = true
      nextRuns.push({
        ...run,
        localTags: expOverlay?.tags ?? run.localTags ?? [],
        localNote:
          expOverlay && expOverlay.note !== undefined
            ? expOverlay.note
            : (run.localNote ?? null),
        taggedCaseCount: nextTaggedCount,
      })
    } else {
      nextRuns.push(run)
    }
  }

  return changed ? nextRuns : runs
}

export function applyAnnotationOverlayToCaseDetail(
  detail: EvalCaseDetail,
  evaluation: string,
  overlays: EvalAnnotationOverlayMap
): EvalCaseDetail {
  if (overlays.size === 0) return detail
  const scopeKey =
    detail.compareKey?.trim() || detail.sourceCaseID?.trim() || detail.caseID
  const key = evalAnnotationTargetKey('case', evaluation, scopeKey)
  const overlay = overlays.get(key)
  if (!overlay) return detail

  const nextTags = overlay.tags ?? detail.localTags ?? []
  const nextNote =
    overlay.note !== undefined ? overlay.note : (detail.localNote ?? null)

  const nextCasesByRunID = new Map<string, EvalCase>()
  for (const [runID, tc] of detail.casesByRunID.entries()) {
    nextCasesByRunID.set(runID, {
      ...tc,
      localTags: nextTags,
      localNote: nextNote,
    })
  }

  return {
    ...detail,
    localTags: nextTags,
    localNote: nextNote,
    casesByRunID: nextCasesByRunID,
  }
}

export function hasNonEmptyLocalNote(note: string | null | undefined): boolean {
  return (note ?? '').trim().length > 0
}

export function runSummaryHasLocalAnnotations(
  run: Pick<EvalRunSummary, 'localTags' | 'localNote' | 'taggedCaseCount'>
): boolean {
  return (
    (run.localTags?.length ?? 0) > 0 ||
    hasNonEmptyLocalNote(run.localNote) ||
    (run.taggedCaseCount ?? 0) > 0
  )
}

export function collectLocalAnnotationFacets(
  items: readonly EvalAnnotationFilterItem[]
): EvalLocalAnnotationFacets {
  const tagCounts = new Map<string, number>()
  let hasNoteCount = 0
  let untaggedCount = 0

  for (const item of items) {
    const tags = item.localTags ?? []
    if (tags.length === 0) {
      untaggedCount++
    } else {
      const seenInItem = new Set<string>()
      for (const rawTag of tags) {
        const tag = rawTag.trim()
        if (!tag || seenInItem.has(tag)) continue
        seenInItem.add(tag)
        tagCounts.set(tag, (tagCounts.get(tag) ?? 0) + 1)
      }
    }
    if (hasNonEmptyLocalNote(item.localNote)) {
      hasNoteCount++
    }
  }

  const tags: EvalTagFacet[] = []
  for (const [tag, count] of tagCounts.entries()) {
    tags.push({ tag, count })
  }
  tags.sort((a, b) => {
    if (a.count !== b.count) return b.count - a.count
    return a.tag.localeCompare(b.tag)
  })

  return {
    hasAnyAnnotations: tags.length > 0 || hasNoteCount > 0,
    tags,
    hasNoteCount,
    untaggedCount,
  }
}

export function hasActiveLocalAnnotationFilter(
  filter: EvalLocalAnnotationFilterState
): boolean {
  return filter.tags.length > 0 || filter.hasNote || filter.untagged
}

export function matchesLocalAnnotationFilter(
  item: EvalAnnotationFilterItem,
  filter: EvalLocalAnnotationFilterState
): boolean {
  if (!hasActiveLocalAnnotationFilter(filter)) return true

  const tags = item.localTags ?? []
  if (filter.untagged && tags.length === 0) return true
  if (filter.hasNote && hasNonEmptyLocalNote(item.localNote)) return true
  for (const selectedTag of filter.tags) {
    if (tags.includes(selectedTag)) return true
  }
  return false
}

export function encodeStoredFacetKey(key: string, value: string): string {
  return `${key}\0${value}`
}

export function decodeStoredFacetKey(
  encoded: string
): EvalStoredFacetPair | null {
  const sep = encoded.indexOf('\0')
  if (sep <= 0) return null
  const key = encoded.slice(0, sep)
  const value = encoded.slice(sep + 1)
  if (!value) return null
  return { key, value }
}

function findMapField(
  obj: AttributeValue | null | undefined,
  key: string
): AttributeValue | null {
  if (!obj || obj.kind !== 'map') return null
  for (const entry of obj.value) {
    if (entry.key === key) return entry.value
  }
  return null
}

function variantScalarText(val: AttributeValue | null): string | null {
  if (!val) return null
  switch (val.kind) {
    case 'empty':
    case 'array':
    case 'map':
      return null
    case 'string':
    case 'bytes': {
      const trimmed = val.value.trim()
      return trimmed || null
    }
    case 'bool':
      return val.value ? 'true' : 'false'
    case 'int64':
      return val.value.toString()
    case 'double':
      return Number.isFinite(val.value) ? String(val.value) : null
  }
}

function collectFirstScalar(
  candidates: readonly (AttributeValue | null)[]
): string | null {
  for (const candidate of candidates) {
    const text = variantScalarText(candidate)
    if (text !== null) return text
  }
  return null
}

function collectTagValues(val: AttributeValue | null, into: Set<string>): void {
  if (!val) return
  if (val.kind === 'array') {
    const children =
      val.value.length > 0 ? val.value : (val.previewChildren ?? [])
    for (const child of children) {
      const text = variantScalarText(child)
      if (text !== null) into.add(text)
    }
    return
  }
  const scalar = variantScalarText(val)
  if (scalar !== null) into.add(scalar)
}

export function extractCaseStoredFacets(
  caseMeta: AttributeValue | null,
  runMeta: AttributeValue | null = null,
  runUniformFacets: readonly EvalStoredFacetPair[] = []
): readonly EvalStoredFacetPair[] {
  const cObj = caseMeta && caseMeta.kind === 'map' ? caseMeta : null
  const tCandidate = findMapField(cObj, 'task_metadata')
  const tObj = tCandidate && tCandidate.kind === 'map' ? tCandidate : null
  const eObj = runMeta && runMeta.kind === 'map' ? runMeta : null

  const out: EvalStoredFacetPair[] = []
  const presentKeys = new Set<string>()

  const category = collectFirstScalar([
    findMapField(cObj, 'category'),
    findMapField(cObj, 'orca_category'),
    findMapField(tObj, 'category'),
    findMapField(tObj, 'orca_category'),
    findMapField(eObj, 'category'),
    findMapField(eObj, 'orca_category'),
  ])
  if (category !== null) {
    out.push({ key: 'category', value: category })
    presentKeys.add('category')
  }

  const difficulty = collectFirstScalar([
    findMapField(cObj, 'difficulty'),
    findMapField(tObj, 'difficulty'),
    findMapField(eObj, 'difficulty'),
  ])
  if (difficulty !== null) {
    out.push({ key: 'difficulty', value: difficulty })
    presentKeys.add('difficulty')
  }

  const domain = collectFirstScalar([
    findMapField(cObj, 'domain'),
    findMapField(tObj, 'domain'),
    findMapField(eObj, 'domain'),
  ])
  if (domain !== null) {
    out.push({ key: 'domain', value: domain })
    presentKeys.add('domain')
  }

  const tagValues = new Set<string>()
  collectTagValues(findMapField(cObj, 'tags'), tagValues)
  collectTagValues(findMapField(tObj, 'tags'), tagValues)
  collectTagValues(findMapField(eObj, 'tags'), tagValues)
  for (const tagValue of tagValues) {
    out.push({ key: 'tags', value: tagValue })
  }

  const seenEncoded = new Set<string>()
  for (const pair of out) {
    seenEncoded.add(encodeStoredFacetKey(pair.key, pair.value))
  }

  for (const uniform of runUniformFacets) {
    if (uniform.key !== 'tags' && presentKeys.has(uniform.key)) continue
    const encoded = encodeStoredFacetKey(uniform.key, uniform.value)
    if (seenEncoded.has(encoded)) continue
    seenEncoded.add(encoded)
    out.push(uniform)
  }

  return out
}

export function extractUniformRunFacets(
  run: Pick<EvalRunDetail, 'cases' | 'storedFacets'>
): readonly EvalStoredFacetPair[] {
  const facets = run.storedFacets ?? []
  if (facets.length === 0 || run.cases.length === 0) return []
  const uniform: EvalStoredFacetPair[] = []
  for (const facet of facets) {
    if (facet.count === run.cases.length && facet.value.trim()) {
      uniform.push({ key: facet.key, value: facet.value })
    }
  }
  return uniform
}

export function collectRunStoredFacets(
  run: Pick<EvalRunDetail, 'cases' | 'metadata' | 'storedFacets'>
): readonly EvalStoredFacet[] {
  const counts = new Map<string, EvalStoredFacet>()
  const uniform = extractUniformRunFacets(run)

  for (const tc of run.cases) {
    const pairs = extractCaseStoredFacets(tc.metadata, run.metadata, uniform)
    const seen = new Set<string>()
    for (const pair of pairs) {
      const encoded = encodeStoredFacetKey(pair.key, pair.value)
      if (seen.has(encoded)) continue
      seen.add(encoded)
      const existing = counts.get(encoded)
      counts.set(encoded, {
        key: pair.key,
        value: pair.value,
        count: (existing?.count ?? 0) + 1,
      })
    }
  }

  for (const facet of run.storedFacets ?? []) {
    const encoded = encodeStoredFacetKey(facet.key, facet.value)
    if (!counts.has(encoded) && facet.count > 0) {
      counts.set(encoded, facet)
    }
  }

  return sortStoredFacets([...counts.values()])
}

export function collectCompareStoredFacets(
  rows: readonly EvalCompareFacetRow[],
  runs: readonly EvalRunDetail[]
): readonly EvalStoredFacet[] {
  const runMetaByID = new Map<string, AttributeValue | null>()
  const uniformByRunID = new Map<string, readonly EvalStoredFacetPair[]>()
  for (const run of runs) {
    runMetaByID.set(run.id, run.metadata)
    uniformByRunID.set(run.id, extractUniformRunFacets(run))
  }

  const counts = new Map<string, EvalStoredFacet>()
  for (const row of rows) {
    const rowFacets = new Set<string>()
    for (const [runID, entry] of row.entriesByRunID.entries()) {
      const pairs = extractCaseStoredFacets(
        entry.evalCase.metadata,
        runMetaByID.get(runID) ?? null,
        uniformByRunID.get(runID) ?? []
      )
      for (const pair of pairs) {
        const encoded = encodeStoredFacetKey(pair.key, pair.value)
        if (rowFacets.has(encoded)) continue
        rowFacets.add(encoded)
        const existing = counts.get(encoded)
        counts.set(encoded, {
          key: pair.key,
          value: pair.value,
          count: (existing?.count ?? 0) + 1,
        })
      }
    }
  }

  return sortStoredFacets([...counts.values()])
}

function sortStoredFacets(
  facets: EvalStoredFacet[]
): readonly EvalStoredFacet[] {
  return facets.sort((a, b) => {
    const aIdx = STORED_FACET_KEYS.indexOf(a.key)
    const bIdx = STORED_FACET_KEYS.indexOf(b.key)
    if (aIdx !== bIdx) {
      if (aIdx === -1) return 1
      if (bIdx === -1) return -1
      return aIdx - bIdx
    }
    if (a.count !== b.count) return b.count - a.count
    return a.value.localeCompare(b.value, undefined, { numeric: true })
  })
}

export function groupSelectedStoredFacets(
  selectedEncoded: ReadonlySet<string>
): ReadonlyMap<string, ReadonlySet<string>> {
  const byKey = new Map<string, Set<string>>()
  for (const encoded of selectedEncoded) {
    const parsed = decodeStoredFacetKey(encoded)
    if (!parsed) continue
    let values = byKey.get(parsed.key)
    if (!values) {
      values = new Set<string>()
      byKey.set(parsed.key, values)
    }
    values.add(parsed.value)
  }
  return byKey
}

export function matchesStoredFacetSelection(
  casePairs: readonly EvalStoredFacetPair[],
  selectedByKey: ReadonlyMap<string, ReadonlySet<string>>
): boolean {
  if (selectedByKey.size === 0) return true
  for (const [key, allowedValues] of selectedByKey.entries()) {
    let matchedKey = false
    for (const pair of casePairs) {
      if (pair.key === key && allowedValues.has(pair.value)) {
        matchedKey = true
        break
      }
    }
    if (!matchedKey) return false
  }
  return true
}

export function buildTagSuggestions(
  runTags: readonly EvalTagFacet[],
  globalTags: readonly EvalTagSummary[],
  existingTags: readonly string[],
  draft: string
): readonly EvalTagSuggestion[] {
  const existing = new Set<string>(existingTags)
  const merged = new Map<string, number>()

  for (const facet of runTags) {
    const tag = facet.tag.trim()
    if (!tag || existing.has(tag)) continue
    merged.set(tag, Math.max(merged.get(tag) ?? 0, facet.count))
  }
  for (const summary of globalTags) {
    const tag = summary.tag.trim()
    if (!tag || existing.has(tag)) continue
    merged.set(tag, Math.max(merged.get(tag) ?? 0, summary.count))
  }

  const query = draft.trim().toLowerCase()
  const suggestions: EvalTagSuggestion[] = []
  for (const [tag, count] of merged.entries()) {
    if (query && !tag.includes(query)) continue
    suggestions.push({ tag, count })
  }

  suggestions.sort((a, b) => {
    if (query) {
      const aStarts = a.tag.startsWith(query) ? 0 : 1
      const bStarts = b.tag.startsWith(query) ? 0 : 1
      if (aStarts !== bStarts) return aStarts - bStarts
    }
    if (a.count !== b.count) return b.count - a.count
    return a.tag.localeCompare(b.tag)
  })

  return suggestions.slice(0, 6)
}
