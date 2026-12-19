import type { AttributeValue } from '@/types/api-types'

export const MAX_REFERENCED_TRACE_CANDIDATES = 10
const MAX_CONTAINER_CHILDREN = 64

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

function pushContainerChildren(
  stack: AttributeValue[],
  node: Extract<AttributeValue, { kind: 'array' | 'map' }>
): void {
  if (node.kind === 'array') {
    if (node.childAt && node.childCount !== undefined) {
      // Walk lazy Arrow children beyond previewChildren's 3-item cap without materialising the whole vector.
      const limit = Math.min(node.childCount, MAX_CONTAINER_CHILDREN)
      for (let i = limit - 1; i >= 0; i--) {
        stack.push(node.childAt(i))
      }
      return
    }
    const children = node.previewChildren ?? node.value
    for (let i = children.length - 1; i >= 0; i--) {
      const child = children[i]
      if (child) stack.push(child)
    }
    return
  }

  if (node.childAt && node.childCount !== undefined) {
    const limit = Math.min(node.childCount, MAX_CONTAINER_CHILDREN)
    for (let i = limit - 1; i >= 0; i--) {
      stack.push(node.childAt(i).value)
    }
    return
  }
  const entries = node.previewChildren ?? node.value
  for (let i = entries.length - 1; i >= 0; i--) {
    const entry = entries[i]
    if (entry) stack.push(entry.value)
  }
}

/**
 * Returns unique lowercase 32-hex candidate trace IDs in first-seen order,
 * excluding all-zero IDs and the owning traceId.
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
  const stack: AttributeValue[] = [value]

  while (stack.length > 0 && found.length < maxCandidates) {
    const node = stack.pop()!
    if (node.kind === 'string') {
      collectFromString(node.value, excluded, seen, found, maxCandidates)
    } else if (node.kind === 'array' || node.kind === 'map') {
      pushContainerChildren(stack, node)
    }
  }
  return found
}
