import { describe, expect, it } from 'vitest'
import type { AttributeValue } from '@/types/api-types'
import {
  MAX_DIFF_TOKENS,
  MIN_DIFF_OVERLAP_RATIO,
  diffOutputText,
  diffOutputValues,
  findMatchingBaseOutput,
  normalizeOutputValue,
  tokenizeOutputText,
} from './eval-diff'

describe('eval-diff', () => {
  it('tokenizes text while preserving exact whitespace, newlines, punctuation, and Unicode words', () => {
    const sample = 'Hello, café 東京!\r\n  next_step\t42.'
    const tokens = tokenizeOutputText(sample)
    expect(tokens).toEqual([
      'Hello',
      ',',
      ' ',
      'café',
      ' ',
      '東京',
      '!',
      '\r\n',
      '  ',
      'next_step',
      '\t',
      '42',
      '.',
    ])
    expect(tokens?.join('')).toBe(sample)
  })

  it('returns identical with overlapRatio 1 for equal plain and structured values', () => {
    const plain = diffOutputText('Check pool metrics', 'Check pool metrics')
    expect(plain.kind).toBe('identical')
    expect(plain.overlapRatio).toBe(1)
    expect(plain.segments).toEqual([
      { kind: 'equal', text: 'Check pool metrics' },
    ])

    const empty = diffOutputText('', '')
    expect(empty).toEqual({ kind: 'identical', segments: [], overlapRatio: 1 })
  })

  it('computes word-level inline diffs for overlapping prose while preserving exact whitespace and newlines', () => {
    const base = 'Step 1: Check database logs.\nStep 2: Restart checkout-api.'
    const target = 'Step 1: Check metrics and logs.\nStep 2: Scale checkout-db.'
    const res = diffOutputText(base, target)
    expect(res.kind).toBe('diff')
    expect(res.overlapRatio).toBeGreaterThanOrEqual(MIN_DIFF_OVERLAP_RATIO)

    const reconstructedBase = res.segments
      .filter(s => s.kind !== 'added')
      .map(s => s.text)
      .join('')
    const reconstructedTarget = res.segments
      .filter(s => s.kind !== 'removed')
      .map(s => s.text)
      .join('')
    expect(reconstructedBase).toBe(base)
    expect(reconstructedTarget).toBe(target)

    expect(res.segments).toContainEqual({ kind: 'removed', text: 'database' })
    expect(res.segments).toContainEqual({
      kind: 'added',
      text: 'metrics and',
    })
    expect(res.segments).toContainEqual({ kind: 'removed', text: 'Restart' })
    expect(res.segments).toContainEqual({ kind: 'added', text: 'Scale' })
    expect(res.segments).toContainEqual({ kind: 'removed', text: 'api' })
    expect(res.segments).toContainEqual({ kind: 'added', text: 'db' })
  })

  it('coalesces adjacent changed words separated only by horizontal space', () => {
    const base = 'Check the foo bar service'
    const target = 'Check the baz qux service'
    const res = diffOutputText(base, target)
    expect(res.kind).toBe('diff')
    expect(res.segments).toEqual([
      { kind: 'equal', text: 'Check the ' },
      { kind: 'removed', text: 'foo bar' },
      { kind: 'added', text: 'baz qux' },
      { kind: 'equal', text: ' service' },
    ])
  })

  it('enforces the 0.25 overlap threshold and rejects unrelated prose even with shared punctuation', () => {
    const unrelatedA =
      'Python uses indentation for block structure, making scripts readable.'
    const unrelatedB =
      'HTTP/2 multiplexes binary frames over one TCP connection, reducing latency.'
    const low = diffOutputText(unrelatedA, unrelatedB)
    expect(low.kind).toBe('low-overlap')
    expect(low.overlapRatio).toBeLessThan(MIN_DIFF_OVERLAP_RATIO)
    expect(low.segments).toEqual([])

    // Short sentences sharing only punctuation must NOT pass the 0.25 word overlap gate.
    const shortA = 'Pass.'
    const shortB = 'Fail.'
    const shortLow = diffOutputText(shortA, shortB)
    expect(shortLow.kind).toBe('low-overlap')
    expect(shortLow.overlapRatio).toBe(0)

    // Exact 0.25 boundary (1 of 4 words shared) qualifies as diff.
    const atThreshold = diffOutputText('alpha beta gamma delta', 'alpha x y z')
    expect(atThreshold.kind).toBe('diff')
    expect(atThreshold.overlapRatio).toBe(0.25)

    // Below 0.25 boundary (1 of 5 words shared = 0.20) is low-overlap.
    const belowThreshold = diffOutputText(
      'alpha beta gamma delta epsilon',
      'alpha x y z w'
    )
    expect(belowThreshold.kind).toBe('low-overlap')
    expect(belowThreshold.overlapRatio).toBe(0.2)
  })

  it('normalizes structured AttributeValues and parseable JSON strings with recursive key sorting', () => {
    const mapBase: AttributeValue = {
      kind: 'map',
      value: [
        { key: 'z', value: { kind: 'int64', value: 1n } },
        {
          key: 'a',
          value: {
            kind: 'array',
            value: [
              {
                kind: 'map',
                value: [
                  { key: 'd', value: { kind: 'bool', value: true } },
                  { key: 'c', value: { kind: 'string', value: 'ok' } },
                ],
              },
            ],
          },
        },
      ],
    }
    const jsonStringEquivalent: AttributeValue = {
      kind: 'string',
      value: '{"a":[{"c":"ok","d":true}],"z":1}',
    }

    const identical = diffOutputValues(mapBase, jsonStringEquivalent)
    expect(identical.kind).toBe('identical')
    expect(identical.isStructured).toBe(true)

    const jsonEdited: AttributeValue = {
      kind: 'string',
      value: '{"a":[{"c":"fail","d":true}],"z":1}',
    }
    const diff = diffOutputValues(mapBase, jsonEdited)
    expect(diff.kind).toBe('diff')
    expect(diff.isStructured).toBe(true)
    expect(diff.segments.filter(s => s.kind === 'removed')).toEqual([
      { kind: 'removed', text: 'ok' },
    ])
    expect(diff.segments.filter(s => s.kind === 'added')).toEqual([
      { kind: 'added', text: 'fail' },
    ])

    // Unparseable bracketed prose remains plain text.
    const prose = normalizeOutputValue({
      kind: 'string',
      value: '[Note] pool exhausted',
    })
    expect(prose).toEqual({
      text: '[Note] pool exhausted',
      isStructured: false,
      exceedsFormatBudget: false,
    })
  })

  it('returns too-large when non-identical outputs exceed MAX_DIFF_TOKENS and identical when equal', () => {
    const words = Array.from(
      { length: MAX_DIFF_TOKENS + 50 },
      (_, i) => `w${i}`
    )
    const hugeBase = words.join(' ')
    const hugeSame = words.join(' ')
    const hugeEdited = [...words.slice(0, -1), 'changed'].join(' ')

    expect(diffOutputText(hugeBase, hugeSame).kind).toBe('identical')

    const tooLarge = diffOutputText(hugeBase, hugeEdited)
    expect(tooLarge.kind).toBe('too-large')
    expect(tooLarge.segments).toEqual([])
    expect(tooLarge.overlapRatio).toBe(0)
  })

  it('pairs multi-trial outputs by qualifier and supports single-output fallback', () => {
    const singleBase = [
      {
        id: 'b-single',
        qualifier: null,
        value: { kind: 'string' as const, value: 'base' },
      },
    ]
    const trialBase = [
      {
        id: 'b-1',
        qualifier: '#1',
        value: { kind: 'string' as const, value: 'base 1' },
      },
      {
        id: 'b-3',
        qualifier: '#3',
        value: { kind: 'string' as const, value: 'base 3' },
      },
    ]

    expect(
      findMatchingBaseOutput(trialBase, {
        id: 't-3',
        qualifier: '#3',
        value: { kind: 'string', value: 'target 3' },
      })?.id
    ).toBe('b-3')

    // Missing #2 in multi-trial base does not falsely fall back to #1.
    expect(
      findMatchingBaseOutput(trialBase, {
        id: 't-2',
        qualifier: '#2',
        value: { kind: 'string', value: 'target 2' },
      })
    ).toBeNull()

    // Single-output base acts as fallback for multi-trial candidate outputs.
    expect(
      findMatchingBaseOutput(singleBase, {
        id: 't-2',
        qualifier: '#2',
        value: { kind: 'string', value: 'target 2' },
      })?.id
    ).toBe('b-single')

    // Single-output candidate matches single or first base trial.
    expect(
      findMatchingBaseOutput(trialBase, {
        id: 't-single',
        qualifier: null,
        value: { kind: 'string', value: 'target' },
      })?.id
    ).toBe('b-1')
  })
})
