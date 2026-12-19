import type { AttributeValue } from '@/types/api-types'

export const MAX_REFERENCED_TRACE_CANDIDATES = 10

const ZERO_TRACE_ID = '00000000000000000000000000000000'
const TRACE_ID_PATTERN = /(?<![0-9a-fA-F])[0-9a-fA-F]{32}(?![0-9a-fA-F])/g

function normalizeTraceId(traceId: string | null | undefined): string | null {
  const trimmed = traceId?.trim().toLowerCase()
  return trimmed ? trimmed : null
}

function collectFromString(
  text: string,
  excluded: string | null,
  seen: Set<string>,
  found: string[],
  maxCandidates: number
): void {
  TRACE_ID_PATTERN.lastIndex = 0
  let match = TRACE_ID_PATTERN.exec(text)
  while (match !== null && found.length < maxCandidates) {
    const id = match[0].toLowerCase()
    if (id !== ZERO_TRACE_ID && id !== excluded && !seen.has(id)) {
      seen.add(id)
      found.push(id)
    }
    match = TRACE_ID_PATTERN.exec(text)
  }
}

function walkAttributeValue(
  node: AttributeValue,
  excluded: string | null,
  seen: Set<string>,
  found: string[],
  maxCandidates: number
): void {
  if (found.length >= maxCandidates) return
  switch (node.kind) {
    case 'string':
      collectFromString(node.value, excluded, seen, found, maxCandidates)
      return
    case 'array': {
      // Walk previewChildren when present so lazy Arrow nodes do not materialize all children.
      const items = node.previewChildren ?? node.value
      for (const item of items) {
        if (found.length >= maxCandidates) return
        walkAttributeValue(item, excluded, seen, found, maxCandidates)
      }
      return
    }
    case 'map': {
      // Skip map keys and walk previewChildren when present.
      const entries = node.previewChildren ?? node.value
      for (const entry of entries) {
        if (found.length >= maxCandidates) return
        walkAttributeValue(entry.value, excluded, seen, found, maxCandidates)
      }
      return
    }
    case 'bytes':
    case 'int64':
    case 'double':
    case 'bool':
    case 'empty':
      return
  }
}

/**
 * Walks an output AttributeValue and returns unique lowercase 32-hex candidate
 * trace IDs in first-seen order, excluding all-zero IDs and the owning traceId.
 */
export function extractReferencedTraceIds(
  value: AttributeValue | null | undefined,
  excludeTraceId?: string | null,
  maxCandidates: number = MAX_REFERENCED_TRACE_CANDIDATES
): readonly string[] {
  if (!value || maxCandidates <= 0) return []
  const excluded = normalizeTraceId(excludeTraceId)
  const seen = new Set<string>()
  const found: string[] = []
  walkAttributeValue(value, excluded, seen, found, maxCandidates)
  return found
}
