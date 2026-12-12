import { describe, expect, it } from 'vitest'
import type { SpanNode } from '@/types/api-types'
import {
  buildChildrenBySpanID,
  buildStructuralMaps,
  computeSearchCollapsedParents,
  isErrorSpan,
  spanSubtree,
} from './waterfall-tree'

function spanNode(
  id: string,
  parentID: string | null,
  depth: number,
  statusCodeValue = 1
): SpanNode {
  return {
    depth,
    matched: true,
    spanData: {
      spanID: id,
      flags: 0,
      parentSpanID: parentID,
      traceID: 'trace-1',
      name: id,
      kindCode: 1,
      startTime: 0n,
      endTime: 1n,
      statusCode: 'display label',
      statusCodeValue,
      events: [],
      links: [],
      attributes: [],
      resource: { attributes: [], droppedAttributesCount: 0 },
      scope: {
        name: '',
        version: '',
        attributes: [],
        droppedAttributesCount: 0,
      },
      traceState: '',
      kind: '',
      droppedAttributesCount: 0,
      droppedEventsCount: 0,
      droppedLinksCount: 0,
      statusMessage: '',
    },
  }
}

describe('isErrorSpan', () => {
  it('uses the received status code rather than the display label', () => {
    expect(isErrorSpan(spanNode('x', null, 0, 2).spanData)).toBe(true)
    expect(isErrorSpan(spanNode('x', null, 0, 1).spanData)).toBe(false)
  })

  it('treats exception events as errors', () => {
    const node = spanNode('x', null, 0)
    node.spanData.events = [
      {
        name: 'exception',
        timestamp: 0n,
        attributes: [],
        droppedAttributesCount: 0,
      },
    ]
    expect(isErrorSpan(node.spanData)).toBe(true)
  })
})

describe('computeSearchCollapsedParents with parent cycles', () => {
  // A salvaged trace can make two spans each other's child in
  // childrenBySpanID. The relevance walk must terminate rather than
  // overflow the stack -- parentSpanID is reported data, not verified
  // structure.
  it('survives a two-span cycle while search is active', () => {
    const spans = [
      spanNode('root', null, 0),
      spanNode('old-biff', 'young-biff', 0),
      spanNode('young-biff', 'old-biff', 1),
    ]
    const children = buildChildrenBySpanID(spans)
    // Only the root matches; both cycle members are irrelevant, have kids
    // (each other), and must be collapsed rather than looped over.
    const collapsed = computeSearchCollapsedParents(
      spans,
      new Set(['root']),
      new Set(),
      children
    )
    expect(collapsed).toEqual(new Set(['old-biff', 'young-biff']))
  })

  it('still finds a relevant descendant hiding below a cycle member', () => {
    const spans = [
      spanNode('loop-a', 'loop-b', 0),
      spanNode('loop-b', 'loop-a', 1),
      spanNode('treasure', 'loop-b', 2),
    ]
    const children = buildChildrenBySpanID(spans)
    // loop-a matches and treasure (its transitive descendant through the
    // cycle) is relevant, so loop-a must NOT be collapsed: the walk has to
    // reach through the cycle exactly once, not refuse to enter it.
    const collapsed = computeSearchCollapsedParents(
      spans,
      new Set(['loop-a']),
      new Set(),
      children
    )
    expect(collapsed.has('loop-a')).toBe(false)
  })
})

describe('computeSearchCollapsedParents on deep acyclic traces', () => {
  it('handles 6,000 nested spans without overflowing the call stack', () => {
    const depthCount = 6_000
    const spans: SpanNode[] = Array.from({ length: depthCount }, (_, index) =>
      spanNode(`span-${index}`, index === 0 ? null : `span-${index - 1}`, index)
    )
    const children = buildChildrenBySpanID(spans)

    const collapsedNoDescendant = computeSearchCollapsedParents(
      spans,
      new Set(['span-0']),
      new Set(),
      children
    )
    expect(collapsedNoDescendant.has('span-0')).toBe(true)
    expect(collapsedNoDescendant.size).toBe(depthCount - 1)

    const collapsedDeepMatch = computeSearchCollapsedParents(
      spans,
      new Set(['span-0', `span-${depthCount - 1}`]),
      new Set(),
      children
    )
    expect(collapsedDeepMatch.has('span-0')).toBe(false)
    expect(collapsedDeepMatch.has(`span-${depthCount - 2}`)).toBe(true)
  })
})

describe('buildStructuralMaps', () => {
  it('matches parentSpanID maps on a healthy tree', () => {
    const spans = [
      spanNode('root', null, 0),
      spanNode('child', 'root', 1),
      spanNode('grandchild', 'child', 2),
      spanNode('child2', 'root', 1),
    ]
    const { parentBySpanID, childrenBySpanID } = buildStructuralMaps(spans)
    expect(parentBySpanID.get('root')).toBeNull()
    expect(parentBySpanID.get('child')).toBe('root')
    expect(parentBySpanID.get('grandchild')).toBe('child')
    expect(parentBySpanID.get('child2')).toBe('root')
    expect(childrenBySpanID.get('root')).toEqual(['child', 'child2'])
  })

  it('treats a promoted orphan at depth 0 as a root, not a child of a ghost', () => {
    const spans = [
      spanNode('root', null, 0),
      spanNode('orphan', 'not-in-response', 0),
      spanNode('orphan-kid', 'orphan', 1),
    ]
    const { parentBySpanID, childrenBySpanID } = buildStructuralMaps(spans)
    expect(parentBySpanID.get('orphan')).toBeNull()
    expect(parentBySpanID.get('orphan-kid')).toBe('orphan')
    expect(childrenBySpanID.has('not-in-response')).toBe(false)
  })

  it('a salvaged cycle entry is a root and never its own descendant', () => {
    // parentSpanID says old-biff and young-biff are each other's parent.
    // The rendered tree says old-biff is the entry at depth 0. Structure wins:
    // collapse-all must leave old-biff visible, and young-biff must have no
    // collapsible children at all.
    const spans = [
      spanNode('old-biff', 'young-biff', 0),
      spanNode('young-biff', 'old-biff', 1),
    ]
    const { parentBySpanID, childrenBySpanID } = buildStructuralMaps(spans)
    expect(parentBySpanID.get('old-biff')).toBeNull()
    expect(parentBySpanID.get('young-biff')).toBe('old-biff')
    expect(childrenBySpanID.get('old-biff')).toEqual(['young-biff'])
    expect(childrenBySpanID.has('young-biff')).toBe(false)
  })

  it('a second tree after a deep one does not inherit stale stack entries', () => {
    const spans = [
      spanNode('root-a', null, 0),
      spanNode('deep', 'root-a', 3),
      spanNode('root-b', null, 0),
      spanNode('b-kid', 'root-b', 1),
    ]
    const { parentBySpanID } = buildStructuralMaps(spans)
    expect(parentBySpanID.get('root-b')).toBeNull()
    expect(parentBySpanID.get('b-kid')).toBe('root-b')
  })
})

describe('spanSubtree', () => {
  it('returns null for level-0 spans including promoted orphans and cycle entries', () => {
    const spans = [
      spanNode('root', null, 0),
      spanNode('child', 'root', 1),
      spanNode('orphan', 'missing', 0),
      spanNode('orphan-kid', 'orphan', 1),
      spanNode('cycle-entry', 'cycle-child', 0),
      spanNode('cycle-child', 'cycle-entry', 1),
    ]
    expect(spanSubtree(spans, 'root')).toBeNull()
    expect(spanSubtree(spans, 'orphan')).toBeNull()
    expect(spanSubtree(spans, 'cycle-entry')).toBeNull()
    expect(spanSubtree(spans, 'missing')).toBeNull()
  })

  it('isolates a nested subtree, collects ordered ancestors, and rebases depths', () => {
    const spans = [
      spanNode('root', null, 0),
      spanNode('branch', 'root', 1),
      spanNode('leaf', 'branch', 2),
      spanNode('sibling', 'root', 1),
    ]
    const subtree = spanSubtree(spans, 'branch')
    expect(subtree).not.toBeNull()
    expect(subtree?.root.spanData.spanID).toBe('branch')
    expect(subtree?.ancestors.map(node => node.spanData.spanID)).toEqual([
      'root',
    ])
    expect(
      subtree?.spans.map(node => ({
        id: node.spanData.spanID,
        depth: node.depth,
      }))
    ).toEqual([
      { id: 'branch', depth: 0 },
      { id: 'leaf', depth: 1 },
    ])
  })
})
