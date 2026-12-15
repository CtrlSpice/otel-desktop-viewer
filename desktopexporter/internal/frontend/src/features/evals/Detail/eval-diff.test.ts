import { describe, expect, it } from 'vitest'
import type { AttributeValue } from '@/types/api-types'
import {
  DEFAULT_DIFF_CONTEXT_LINES,
  MAX_DIFF_TOKENS,
  MAX_LINE_DIFF_LINES,
  MIN_COLLAPSED_CONTEXT_LINES,
  MIN_DIFF_OVERLAP_RATIO,
  buildLineDiff,
  buildValueLineDiff,
  defaultDiffModeFor,
  diffOutputText,
  diffOutputValues,
  findMatchingBaseOutput,
  normalizeOutputValue,
  pairCompareMetadataRows,
  pairCompareOutputs,
  pairCompareStepItems,
  parseAttemptOrdinal,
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

  it('builds line-diff hunks with collapsed long context blocks, intra-line highlights, and aligned split rows', () => {
    expect(buildLineDiff('alpha\r\nbeta', 'alpha\nbeta')).toMatchObject({
      kind: 'identical',
      overlapRatio: 1,
      addedCount: 0,
      removedCount: 0,
    })

    const numbered = Array.from({ length: 16 }, (_, idx) => `line ${idx + 1}`)
    const edited = [...numbered]
    edited[7] = 'line 8 updated'
    edited.splice(11, 0, 'inserted line 12')

    const res = buildLineDiff(numbered.join('\n'), edited.join('\n'))
    expect(res.kind).toBe('diff')
    expect(defaultDiffModeFor(res)).toBe('unified')
    expect(res.removedCount).toBe(1)
    expect(res.addedCount).toBe(2)

    expect(res.items[0]).toMatchObject({ kind: 'collapsed' })
    if (res.items[0]?.kind === 'collapsed') {
      expect(res.items[0].hiddenLines.length).toBeGreaterThanOrEqual(
        MIN_COLLAPSED_CONTEXT_LINES
      )
      expect(res.items[0].hiddenLines[0]?.text).toBe('line 1')
    }

    const removedItem = res.items.find(
      item => item.kind === 'line' && item.line.kind === 'removed'
    )
    const addedUpdated = res.items.find(
      item =>
        item.kind === 'line' &&
        item.line.kind === 'added' &&
        item.line.text === 'line 8 updated'
    )
    expect(
      removedItem?.kind === 'line' ? removedItem.line.baseLineNumber : null
    ).toBe(8)
    expect(
      addedUpdated?.kind === 'line' ? addedUpdated.line.targetLineNumber : null
    ).toBe(8)
    expect(
      addedUpdated?.kind === 'line' ? addedUpdated.line.segments : []
    ).toContainEqual({ kind: 'added', text: ' updated' })

    // Split rows keep collapsed blocks full-width and pair edits with null placeholders when unmatched.
    expect(res.splitRows[0]).toMatchObject({ kind: 'collapsed' })
    const insertedSplitRow = res.splitRows.find(
      row => row.kind === 'pair' && row.right?.text === 'inserted line 12'
    )
    expect(insertedSplitRow).toMatchObject({
      kind: 'pair',
      left: null,
    })

    // Small <3 line gaps stay inline rather than collapsing behind a button.
    const smallGapBase = ['a', 'b', 'c', 'd', 'e', 'f', 'g'].join('\n')
    const smallGapTarget = ['a-edit', 'b', 'c', 'd', 'e', 'f', 'g-edit'].join(
      '\n'
    )
    const smallGap = buildLineDiff(
      smallGapBase,
      smallGapTarget,
      DEFAULT_DIFF_CONTEXT_LINES
    )
    expect(smallGap.items.some(item => item.kind === 'collapsed')).toBe(false)
  })

  it('handles low-overlap line diffs, key-sorted JSON line diffs, and line-budget cutoffs', () => {
    const low = buildLineDiff(
      'First document discusses memory profiling.\nSecond sentence describes heap snapshots.',
      'Completely distinct report on DNS latency.\nAnother sentence covering upstream retries.'
    )
    expect(low.kind).toBe('low-overlap')
    expect(defaultDiffModeFor(low)).toBe('read')
    expect(low.removedCount).toBe(2)
    expect(low.addedCount).toBe(2)
    expect(
      low.items.every(
        item => item.kind !== 'line' || item.line.segments.length === 0
      )
    ).toBe(true)

    const jsonDiff = buildValueLineDiff(
      { kind: 'string', value: '{"z":1,"status":500}' },
      { kind: 'string', value: '{"status":503,"z":1}' }
    )
    expect(jsonDiff.kind).toBe('diff')
    expect(jsonDiff.isStructured).toBe(true)
    expect(jsonDiff.removedCount).toBe(1)
    expect(jsonDiff.addedCount).toBe(1)

    const tooManyLinesBase = Array.from(
      { length: MAX_LINE_DIFF_LINES + 5 },
      (_, idx) => `row-${idx}`
    ).join('\n')
    const tooManyLinesTarget = Array.from(
      { length: MAX_LINE_DIFF_LINES + 5 },
      (_, idx) => (idx === 0 ? 'row-0-changed' : `row-${idx}`)
    ).join('\n')
    const tooLarge = buildLineDiff(tooManyLinesBase, tooManyLinesTarget)
    expect(tooLarge.kind).toBe('too-large')
    expect(defaultDiffModeFor(tooLarge)).toBe('read')
  })

  it('pairs repeat outputs and metadata rows row-by-row in attempt order while keeping single attempts clean', () => {
    const single = pairCompareOutputs(
      [
        {
          id: 'b-1',
          qualifier: null,
          value: { kind: 'string', value: 'base' },
        },
      ],
      [
        {
          id: 't-1',
          qualifier: null,
          value: { kind: 'string', value: 'target' },
        },
      ]
    )
    expect(single.hasAttempts).toBe(false)
    expect(single.rows).toHaveLength(1)
    expect(single.rows[0]?.attemptLabel).toBeNull()
    expect(single.rows[0]?.baseItem?.id).toBe('b-1')
    expect(single.rows[0]?.targetItem?.id).toBe('t-1')

    const sparse = pairCompareOutputs(
      [
        {
          id: 'b-1',
          qualifier: '#1',
          value: { kind: 'string', value: 'base 1' },
        },
        {
          id: 'b-3',
          qualifier: '#3',
          value: { kind: 'string', value: 'base 3' },
        },
      ],
      [
        {
          id: 't-1',
          qualifier: '#1',
          value: { kind: 'string', value: 'target 1' },
        },
        {
          id: 't-2',
          qualifier: '#2',
          value: { kind: 'string', value: 'target 2' },
        },
        {
          id: 't-3',
          qualifier: '#3',
          value: { kind: 'string', value: 'target 3' },
        },
      ]
    )
    expect(sparse.hasAttempts).toBe(true)
    expect(
      sparse.rows.map(row => [
        row.attemptLabel,
        row.baseItem?.id ?? null,
        row.targetItem?.id ?? null,
      ])
    ).toEqual([
      ['#1', 'b-1', 't-1'],
      ['#2', null, 't-2'],
      ['#3', 'b-3', 't-3'],
    ])

    expect(parseAttemptOrdinal('Trial 1')).toBe(1)
    expect(parseAttemptOrdinal('trial 12')).toBe(12)
    expect(parseAttemptOrdinal('#2')).toBe(2)
    expect(parseAttemptOrdinal('Trial 0')).toBeNull()

    const singleBaseMultiTarget = pairCompareOutputs(
      [
        {
          id: 'b-single',
          qualifier: null,
          value: { kind: 'string', value: 'base' },
        },
      ],
      [
        {
          id: 't-1',
          qualifier: 'Trial 1',
          value: { kind: 'string', value: 'target 1' },
        },
        {
          id: 't-2',
          qualifier: 'Trial 2',
          value: { kind: 'string', value: 'target 2' },
        },
      ]
    )
    expect(singleBaseMultiTarget.hasAttempts).toBe(true)
    expect(
      singleBaseMultiTarget.rows.map(row => [
        row.attemptLabel,
        row.baseItem?.id ?? null,
        row.targetItem?.id ?? null,
      ])
    ).toEqual([
      ['Trial 1', 'b-single', 't-1'],
      ['Trial 2', null, 't-2'],
    ])

    const metaPairing = pairCompareMetadataRows({
      id: 'extras:agent_execution',
      key: 'agent_execution',
      sharedValue: null,
      rows: [
        {
          id: 'b-r1',
          runID: 'run-base',
          label: 'gpt-5',
          isBase: true,
          qualifier: '#1',
          value: { kind: 'string', value: 'w1' },
        },
        {
          id: 'b-r3',
          runID: 'run-base',
          label: 'gpt-5',
          isBase: true,
          qualifier: '#3',
          value: { kind: 'string', value: 'w3' },
        },
        {
          id: 't-r1',
          runID: 'run-target',
          label: 'claude-sonnet',
          isBase: false,
          qualifier: '#1',
          value: { kind: 'string', value: 'c1' },
        },
        {
          id: 't-r2',
          runID: 'run-target',
          label: 'claude-sonnet',
          isBase: false,
          qualifier: '#2',
          value: { kind: 'string', value: 'c2' },
        },
        {
          id: 't-r3',
          runID: 'run-target',
          label: 'claude-sonnet',
          isBase: false,
          qualifier: '#3',
          value: { kind: 'string', value: 'c3' },
        },
      ],
    })
    expect(
      metaPairing.entries.map(entry =>
        entry.kind === 'pair'
          ? [entry.qualifier, entry.baseRow.id, entry.targetRow.id]
          : [entry.row.qualifier ?? null, null, entry.row.id]
      )
    ).toEqual([
      ['#1', 'b-r1', 't-r1'],
      ['#2', null, 't-r2'],
      ['#3', 'b-r3', 't-r3'],
    ])
  })

  it('pairs Compare step items by repeat attempt and reports diffable status cleanly', () => {
    const paired = pairCompareStepItems(
      [
        {
          id: 'b1',
          runID: 'run-base',
          isBase: true,
          trialLabel: '#1',
          value: { kind: 'string', value: 'step out 1' },
        },
        {
          id: 'b3',
          runID: 'run-base',
          isBase: true,
          trialLabel: '#3',
          value: { kind: 'string', value: 'step out 3' },
        },
        {
          id: 't1',
          runID: 'run-target',
          isBase: false,
          trialLabel: '#1',
          value: { kind: 'string', value: 'step out 1 target' },
        },
        {
          id: 't2',
          runID: 'run-target',
          isBase: false,
          trialLabel: '#2',
          value: { kind: 'string', value: 'step out 2 target' },
        },
        {
          id: 't3',
          runID: 'run-target',
          isBase: false,
          trialLabel: '#3',
          value: { kind: 'string', value: 'step out 3' },
        },
      ],
      'output'
    )

    expect(paired.hasAttempts).toBe(true)
    expect(paired.hasBothSides).toBe(true)
    expect(paired.canDiff).toBe(true)
    expect(paired.hasDiffs).toBe(true)
    expect(
      paired.entries.map(entry =>
        entry.kind === 'pair'
          ? [
              entry.attemptLabel,
              entry.baseItem.id,
              entry.targetItem.id,
              entry.diff.kind,
            ]
          : [entry.attemptLabel, entry.side, entry.item.id]
      )
    ).toEqual([
      ['#1', 'b1', 't1', 'diff'],
      ['#2', 'target', 't2'],
      ['#3', 'b3', 't3', 'identical'],
    ])

    const single = pairCompareStepItems(
      [
        {
          id: 'b-only',
          runID: 'run-base',
          isBase: true,
          trialLabel: null,
          value: { kind: 'string', value: 'same' },
        },
        {
          id: 't-only',
          runID: 'run-target',
          isBase: false,
          trialLabel: null,
          value: { kind: 'string', value: 'same' },
        },
      ],
      'input'
    )
    expect(single.hasAttempts).toBe(false)
    expect(single.canDiff).toBe(true)
    expect(single.hasDiffs).toBe(false)
    expect(single.entries).toHaveLength(1)
    expect(single.entries[0]?.attemptLabel).toBeNull()
  })
})
