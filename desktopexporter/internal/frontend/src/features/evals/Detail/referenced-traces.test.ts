import { describe, expect, it } from 'vitest'
import type { AttributeValue } from '@/types/api-types'
import {
  MAX_REFERENCED_TRACE_CANDIDATES,
  extractReferencedTraceIds,
} from './referenced-traces'

const ID_1 = '11111111111111111111111111111111'
const ID_2 = '22222222222222222222222222222222'
const ID_3 = 'abcdef0123456789abcdef0123456789'
const ZERO = '00000000000000000000000000000000'

describe('extractReferencedTraceIds', () => {
  it('returns empty array for null, undefined, and non-string primitives', () => {
    expect(extractReferencedTraceIds(null)).toEqual([])
    expect(extractReferencedTraceIds(undefined)).toEqual([])
    expect(extractReferencedTraceIds({ kind: 'empty', value: null })).toEqual(
      []
    )
    expect(extractReferencedTraceIds({ kind: 'bool', value: true })).toEqual([])
    expect(extractReferencedTraceIds({ kind: 'int64', value: 42n })).toEqual([])
    expect(extractReferencedTraceIds({ kind: 'double', value: 3.14 })).toEqual(
      []
    )
  })

  it('extracts unique lowercase IDs in first-seen order from plain strings', () => {
    const value: AttributeValue = {
      kind: 'string',
      value: `See trace ${ID_2}, then ${ID_1.toUpperCase()} and again ${ID_2.toUpperCase()} or "${ID_3}"`,
    }
    expect(extractReferencedTraceIds(value)).toEqual([ID_2, ID_1, ID_3])
  })

  it('walks nested arrays and maps while skipping bytes and map keys', () => {
    const keyId = '33333333333333333333333333333333'
    const bytesId = '44444444444444444444444444444444'
    const value: AttributeValue = {
      kind: 'map',
      value: [
        { key: keyId, value: { kind: 'string', value: `first ${ID_1}` } },
        { key: 'payload', value: { kind: 'bytes', value: bytesId } },
        {
          key: 'nested',
          value: {
            kind: 'array',
            value: [
              { kind: 'string', value: 'no id here' },
              {
                kind: 'map',
                value: [
                  {
                    key: 'trace',
                    value: { kind: 'string', value: `/traces/${ID_2}?span=1` },
                  },
                ],
              },
            ],
          },
        },
      ],
    }
    expect(extractReferencedTraceIds(value)).toEqual([ID_1, ID_2])
  })

  it('uses previewChildren on lazy array and map nodes without reading value', () => {
    const lazyArray: AttributeValue = {
      kind: 'array',
      previewChildren: [{ kind: 'string', value: ID_1 }],
      get value(): AttributeValue[] {
        throw new Error('must not materialise lazy array value')
      },
    }
    const lazyMap: AttributeValue = {
      kind: 'map',
      previewChildren: [
        { key: ID_3, value: { kind: 'string', value: ID_2 } },
        { key: 'items', value: lazyArray },
      ],
      get value(): { key: string; value: AttributeValue }[] {
        throw new Error('must not materialise lazy map value')
      },
    }
    expect(extractReferencedTraceIds(lazyMap)).toEqual([ID_2, ID_1])
  })

  it('walks lazy childAt entries beyond the 3-item previewChildren cap without reading value', () => {
    const id4 = '44444444444444444444444444444444'
    const id5 = '55555555555555555555555555555555'
    const arrayChildren: AttributeValue[] = [
      { kind: 'string', value: 'skip-0' },
      { kind: 'string', value: 'skip-1' },
      { kind: 'string', value: 'skip-2' },
      { kind: 'string', value: id4 },
      { kind: 'string', value: id5 },
    ]
    const lazyArray: AttributeValue = {
      kind: 'array',
      childCount: arrayChildren.length,
      previewChildren: arrayChildren.slice(0, 3),
      childAt: index => arrayChildren[index]!,
      get value(): AttributeValue[] {
        throw new Error('must not materialise lazy array value')
      },
    }
    const mapEntries: { key: string; value: AttributeValue }[] = [
      { key: 'a', value: { kind: 'string', value: 'none' } },
      { key: 'b', value: { kind: 'string', value: 'none' } },
      { key: 'c', value: { kind: 'string', value: 'none' } },
      { key: 'd', value: { kind: 'string', value: ID_1 } },
      { key: 'e', value: lazyArray },
    ]
    const lazyMap: AttributeValue = {
      kind: 'map',
      childCount: mapEntries.length,
      previewChildren: mapEntries.slice(0, 3),
      childAt: index => mapEntries[index]!,
      get value(): { key: string; value: AttributeValue }[] {
        throw new Error('must not materialise lazy map value')
      },
    }
    expect(extractReferencedTraceIds(lazyMap)).toEqual([ID_1, id4, id5])
  })

  it('handles deeply nested containers without overflowing the call stack', () => {
    let current: AttributeValue = { kind: 'string', value: ID_3 }
    for (let i = 0; i < 5000; i++) {
      current = { kind: 'array', value: [current] }
    }
    expect(extractReferencedTraceIds(current)).toEqual([ID_3])
  })

  it('rejects all-zero IDs and excludes the structured traceId case-insensitively', () => {
    const value: AttributeValue = {
      kind: 'string',
      value: `zero=${ZERO} self=${ID_1.toUpperCase()} other=${ID_2}`,
    }
    expect(extractReferencedTraceIds(value, `  ${ID_1}  `)).toEqual([ID_2])
  })

  it('enforces hex boundaries against 31-char, 33-char, UUID, and SHA-256 strings', () => {
    const len31 = 'a'.repeat(31)
    const len33 = 'b'.repeat(33)
    const uuid = '550e8400-e29b-41d4-a716-446655440000'
    const sha256 = 'c'.repeat(64)
    const value: AttributeValue = {
      kind: 'string',
      value: `31:${len31} 33:${len33} uuid:${uuid} sha:${sha256} ok:(${ID_3})`,
    }
    expect(extractReferencedTraceIds(value)).toEqual([ID_3])
  })

  it('caps extracted candidates at 10 unique valid IDs without counting ignored IDs', () => {
    const validIds = Array.from({ length: 14 }, (_, idx) =>
      (idx + 1).toString(16).padStart(32, 'a')
    )
    const value: AttributeValue = {
      kind: 'string',
      value: [ZERO, validIds[0]!.toUpperCase(), ...validIds, validIds[1]!].join(
        ' '
      ),
    }
    expect(MAX_REFERENCED_TRACE_CANDIDATES).toBe(10)
    expect(extractReferencedTraceIds(value, validIds[0])).toEqual(
      validIds.slice(1, 11)
    )
  })
})
