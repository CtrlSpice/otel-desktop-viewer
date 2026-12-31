// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { CompletionContext } from '@codemirror/autocomplete'
import { createFieldValueSource } from './field-value-completions'
import { createFieldValueCache } from './field-value-cache'
import { ReadMap } from '@/services/reads/map.svelte'
import { getFieldsBySignal } from '@/constants/fields'
import { queryLanguage } from './query-language'
import { createPathFieldReference } from '../attribute-field-reference'

const NAMES = [
  'api-gateway',
  'Authorise payment',
  'checkout/pay',
  'db select "users"',
  'and',
]

describe('selected and bare attribute values', () => {
  it('requests only the selected owner/path after the operator', async () => {
    const field = createPathFieldReference(
      'span',
      ['attributes', 'http.route'],
      'string',
      'traces'
    )!
    const values = vi.fn(async () => ['/checkout'])
    const columns = vi.fn(async () => [])
    const source = createFieldValueSource(
      createFieldValueCache(columns, 'traces', new ReadMap()),
      () => [field],
      values,
      'traces'
    )
    for (const doc of ['checkout', 'span.attributes["http.route"]::VARCHAR']) {
      const state = EditorState.create({ doc, extensions: [queryLanguage] })
      expect(
        await source(new CompletionContext(state, doc.length, false))
      ).toBeNull()
    }
    expect(values).not.toHaveBeenCalled()
    const doc = 'span.attributes["http.route"]::VARCHAR = "che'
    const state = EditorState.create({ doc, extensions: [queryLanguage] })
    const result = await source(new CompletionContext(state, doc.length, false))
    expect(values).toHaveBeenCalledWith(
      field,
      'che',
      expect.any(CompletionContext)
    )
    expect(columns).not.toHaveBeenCalled()
    expect(result?.options.map(value => value.label)).toEqual(['/checkout'])
    expect(result?.filter).toBe(false)
    expect(result?.validFor).toBeUndefined()
  })

  it('resolves concrete owners when querying a bare attribute name', async () => {
    const resourceService = createPathFieldReference(
      'resource',
      ['attributes', 'service.name'],
      'string',
      'traces'
    )!
    const values = vi.fn(async () => ['checkout', 'checkout', 'api-gateway'])
    const source = createFieldValueSource(
      createFieldValueCache(async () => [], 'traces', new ReadMap()),
      () => [resourceService],
      values,
      'traces'
    )
    const doc = 'service.name = '
    const state = EditorState.create({ doc, extensions: [queryLanguage] })
    const result = await source(new CompletionContext(state, doc.length, false))
    expect(values).toHaveBeenCalledWith(
      resourceService,
      '',
      expect.any(CompletionContext)
    )
    expect(result?.options.map(option => option.label)).toEqual([
      'checkout',
      'api-gateway',
    ])
  })
})

type Signal = Parameters<typeof getFieldsBySignal>[0]

function makeSource(
  signal: Signal = 'traces',
  fetch: (
    signal: string,
    field: string,
    term: string,
    limit: number
  ) => Promise<string[]> = async () => NAMES
) {
  return {
    source: createFieldValueSource(
      createFieldValueCache(fetch, signal, new ReadMap()),
      () => getFieldsBySignal(signal),
      undefined,
      signal
    ),
    fetch,
  }
}

async function run(
  doc: string,
  signal: Signal = 'traces',
  fetch?: () => Promise<string[]>
) {
  const { source } = makeSource(signal, fetch)
  const state = EditorState.create({ doc, extensions: [queryLanguage] })
  return source(new CompletionContext(state, doc.length, false))
}

describe('span name value completions', () => {
  it('offers deduplicated values without detail description spam', async () => {
    const r = await run('name = ', 'traces', async () => [
      'api-gateway',
      'api-gateway',
      'checkout/pay',
    ])
    expect(r).not.toBeNull()
    expect(r!.options.map(o => o.label)).toEqual([
      'api-gateway',
      'checkout/pay',
    ])
    expect(r!.options.every(o => o.detail === undefined)).toBe(true)
    expect(r!.from).toBe('name = '.length)
  })

  it('inserts safe values bare and quotes spaces, punctuation, and keywords', async () => {
    const r = await run('name = ')
    expect(r).not.toBeNull()
    const byLabel = new Map(
      r!.options.map(option => [option.label, option.apply])
    )
    expect(byLabel.get('api-gateway')).toBe('api-gateway')
    expect(byLabel.get('Authorise payment')).toBe('"Authorise payment"')
    expect(byLabel.get('checkout/pay')).toBe('"checkout/pay"')
    expect(byLabel.get('db select "users"')).toBe('"db select \\"users\\""')
    expect(byLabel.get('and')).toBe('"and"')
  })

  it('anchors after an opening quote and closes manually opened quotes', async () => {
    const r = await run('name = "che')
    expect(r).not.toBeNull()
    expect(r!.from).toBe('name = "'.length)
    expect(
      r!.options.find(option => option.label === 'checkout/pay')?.apply
    ).toBe('checkout/pay"')
  })

  it('consumes an auto-closed quote and places the cursor after it', async () => {
    const doc = 'name = "che"'
    const { source } = makeSource()
    const view = new EditorView({ doc, extensions: [queryLanguage] })
    try {
      const cursor = 'name = "che'.length
      const result = await source(
        new CompletionContext(view.state, cursor, false)
      )
      expect(result).not.toBeNull()
      const option = result!.options.find(o => o.label === 'checkout/pay')
      expect(option).toBeDefined()
      expect(typeof option?.apply).toBe('function')
      if (typeof option?.apply !== 'function') {
        throw new Error('Expected callback apply for auto-closed quote')
      }
      option.apply(view, option, result!.from, cursor)
      expect(view.state.doc.toString()).toBe('name = "checkout/pay"')
      expect(view.state.selection.main.head).toBe(
        'name = "checkout/pay"'.length
      )
    } finally {
      view.destroy()
    }
  })

  it('keeps a single-quote opening and escapes accordingly', async () => {
    const r = await run("name = 'db")
    expect(r).not.toBeNull()
    const db = r!.options.find(o => o.label === 'db select "users"')
    expect(db?.apply).toBe('db select "users"\'')
  })

  it('stays out of non-discoverable fields, free text, and finished values', async () => {
    expect(await run('kind = ')).toBeNull()
    expect(await run('statusMessage = ')).toBeNull()
    expect(await run('che')).toBeNull()
    expect(await run('name = "a" ')).toBeNull()
    expect(await run('name = foo ')).toBeNull()
    expect(await run('name IS NULL ')).toBeNull()
    expect(await run('name IS NOT NULL ')).toBeNull()
  })

  it('serves any discoverable field, per signal, and inserts safe metric units bare', async () => {
    const fetch = vi.fn(async () => ['ms', 's'])
    const { source } = makeSource('metrics', fetch)
    const state = EditorState.create({
      doc: 'unit = ',
      extensions: [queryLanguage],
    })
    const r = await source(new CompletionContext(state, 7, false))
    expect(r).not.toBeNull()
    expect(r!.options.map(option => option.apply)).toEqual(['ms', 's'])
    expect(fetch).toHaveBeenCalledWith(
      'metrics',
      'unit',
      '',
      500,
      expect.any(AbortSignal)
    )
  })

  it('preserves case-insensitive built-in field lookup', async () => {
    const fetch = vi.fn(async () => NAMES)
    const { source } = makeSource('traces', fetch)
    const state = EditorState.create({
      doc: 'NAME = ',
      extensions: [queryLanguage],
    })
    await source(new CompletionContext(state, state.doc.length, false))
    expect(fetch).toHaveBeenCalledWith(
      'traces',
      'name',
      '',
      500,
      expect.any(AbortSignal)
    )
  })

  it('fetches each field once per session, shared across triggers', async () => {
    const fetch = vi.fn(async () => NAMES)
    const { source } = makeSource('traces', fetch)
    for (const doc of ['name = ', 'name = c', 'name = ch']) {
      const state = EditorState.create({ doc, extensions: [queryLanguage] })
      await source(new CompletionContext(state, doc.length, false))
    }
    expect(fetch).toHaveBeenCalledTimes(1)
  })

  it('returns nothing when the fetch fails', async () => {
    expect(
      await run('name = ', 'traces', async () => {
        throw new Error('store down')
      })
    ).toBeNull()
  })

  it('returns observed values for NOT REGEXP', async () => {
    const r = await run('name NOT REGEXP ', 'traces', async () => [
      '^checkout/',
      'api-gateway',
    ])
    expect(r).not.toBeNull()
    expect(r!.options.map(option => option.label)).toEqual([
      '^checkout/',
      'api-gateway',
    ])
  })

  it('escapes newlines, carriage returns, and control characters for single-line safety', async () => {
    const r = await run('name = ', 'traces', async () => [
      'line1\nline2',
      'win\r\nend',
      'tab\there\u0000\u2028',
    ])
    expect(r).not.toBeNull()
    expect(r!.options.map(option => option.apply)).toEqual([
      '"line1\\nline2"',
      '"win\\r\\nend"',
      '"tab\\there\\u0000\\u2028"',
    ])
  })

  it('keeps cached values past the display cap reachable when typing', async () => {
    const many = Array.from({ length: 80 }, (_, index) =>
      index === 74 ? 'target-75' : `value-${index + 1}`
    )
    const fetch = vi.fn(async () => many)
    const { source } = makeSource('traces', fetch)
    const initial = await source(
      new CompletionContext(
        EditorState.create({ doc: 'name = ', extensions: [queryLanguage] }),
        'name = '.length,
        false
      )
    )
    expect(initial?.options).toHaveLength(64)
    expect(initial?.filter).toBe(false)
    expect(initial?.validFor).toBeUndefined()

    const doc = 'name = target-75'
    const filtered = await source(
      new CompletionContext(
        EditorState.create({ doc, extensions: [queryLanguage] }),
        doc.length,
        false
      )
    )
    expect(filtered?.options.map(option => option.label)).toEqual(['target-75'])
    expect(filtered?.filter).toBe(false)
    expect(filtered?.validFor).toBeUndefined()
    expect(fetch).toHaveBeenCalledTimes(1)
  })
})

describe('IN array values', () => {
  const UNITS = ['ms', 's', 'By']

  async function units(doc: string, pos = doc.length) {
    const source = createFieldValueSource(
      createFieldValueCache(async () => UNITS, 'metrics', new ReadMap()),
      () => getFieldsBySignal('metrics'),
      undefined,
      'metrics'
    )
    const state = EditorState.create({ doc, extensions: [queryLanguage] })
    return source(new CompletionContext(state, pos, false))
  }

  it('stays silent on IN before ( and offers values immediately after (', async () => {
    expect(await units('unit IN ')).toBeNull()
    const r = await units('unit IN (')
    expect(r).not.toBeNull()
    expect(r!.from).toBe('unit IN ('.length)
    expect(r!.options.map(o => o.label)).toEqual(UNITS)
  })

  it('anchors at the item being typed, not the bracket', async () => {
    const r = await units('unit IN ("ms", s')
    expect(r).not.toBeNull()
    expect(r!.from).toBe('unit IN ("ms", '.length)
  })

  it('anchors after an opening quote on a later item', async () => {
    const r = await units('unit IN ("ms", "B')
    expect(r).not.toBeNull()
    expect(r!.from).toBe('unit IN ("ms", "'.length)
    expect(r!.options[0].apply).toBe('ms"')
  })

  it('declines once an item or array is closed', async () => {
    expect(await units('unit IN ("ms"')).toBeNull()
    expect(await units('unit IN ("ms") ')).toBeNull()
  })

  it('filters IN array items with quoted parens and commas when exceeding the display cap', async () => {
    const manyUnits = [
      ...Array.from({ length: 70 }, (_, index) => `unit-${index}`),
      'ms',
      'a, b',
      'a)b',
      'target-item',
    ]
    const source = createFieldValueSource(
      createFieldValueCache(async () => manyUnits, 'metrics', new ReadMap()),
      () => getFieldsBySignal('metrics'),
      undefined,
      'metrics'
    )

    const parenDoc = 'unit IN ("a)b", target'
    const parenResult = await source(
      new CompletionContext(
        EditorState.create({ doc: parenDoc, extensions: [queryLanguage] }),
        parenDoc.length,
        false
      )
    )
    expect(parenResult?.from).toBe('unit IN ("a)b", '.length)
    expect(parenResult?.options.map(option => option.label)).toEqual([
      'target-item',
    ])

    const commaDoc = 'unit IN ("a, b'
    const commaResult = await source(
      new CompletionContext(
        EditorState.create({ doc: commaDoc, extensions: [queryLanguage] }),
        commaDoc.length,
        false
      )
    )
    expect(commaResult?.from).toBe('unit IN ("'.length)
    expect(commaResult?.options.map(option => option.label)).toEqual(['a, b'])
  })
})

describe('operator gating', () => {
  async function metrics(doc: string) {
    const source = createFieldValueSource(
      createFieldValueCache(async () => ['ms', 's'], 'metrics', new ReadMap()),
      () => getFieldsBySignal('metrics'),
      undefined,
      'metrics'
    )
    const state = EditorState.create({ doc, extensions: [queryLanguage] })
    return source(new CompletionContext(state, doc.length, false))
  }

  it('declines an operator the field does not accept', async () => {
    expect(await metrics('unit > ')).toBeNull()
  })

  it('still completes scalar operators normally', async () => {
    const r = await metrics('unit = ')
    expect(r).not.toBeNull()
    expect(r!.options.map(o => o.label)).toEqual(['ms', 's'])
  })

  it('invalidates unquoted validFor on array commas and parens', async () => {
    const r = await metrics('unit IN (')
    expect(r?.validFor).toBeInstanceOf(RegExp)
    const validFor = r?.validFor
    if (!(validFor instanceof RegExp)) {
      throw new Error('Expected RegExp validFor')
    }
    expect(validFor.test('ms')).toBe(true)
    expect(validFor.test('ms,')).toBe(false)
    expect(validFor.test('ms)')).toBe(false)
  })
})

describe('quote edge cases and owner-less path filtering', () => {
  it('supports opposite quotes, escaped quotes, and unclosed multi-word quotes', async () => {
    const values = ["O'Brien", 'say "hi"', 'a "b" c', 'Authorise payment']
    const source = createFieldValueSource(
      createFieldValueCache(async () => values, 'traces', new ReadMap()),
      () => getFieldsBySignal('traces'),
      undefined,
      'traces'
    )

    for (const [doc, pos, expectedFrom] of [
      ['name = "O\'B"', 'name = "O\'B'.length, 'name = "'.length],
      ['name = \'say "h', 'name = \'say "h'.length, "name = '".length],
      ['name = "a\\"b', 'name = "a\\"b'.length, 'name = "'.length],
      ['name = "Authorise p', 'name = "Authorise p'.length, 'name = "'.length],
    ] as const) {
      const state = EditorState.create({ doc, extensions: [queryLanguage] })
      const r = await source(new CompletionContext(state, pos, false))
      expect(r).not.toBeNull()
      expect(r?.from).toBe(expectedFrom)
    }
  })

  it('matches exact path and respects explicit type cast on owner-less attributes', async () => {
    const attrField = createPathFieldReference(
      'resource',
      ['attributes', 'foo'],
      'string',
      'metrics'
    )!
    const metadataField = createPathFieldReference(
      'metadata',
      ['metadata', 'foo'],
      'string',
      'metrics'
    )!
    const values = vi.fn(async () => ['val-1'])
    const source = createFieldValueSource(
      createFieldValueCache(async () => [], 'metrics', new ReadMap()),
      () => [attrField, metadataField],
      values,
      'metrics'
    )

    const attrDoc = 'attributes["foo"] = '
    await source(
      new CompletionContext(
        EditorState.create({ doc: attrDoc, extensions: [queryLanguage] }),
        attrDoc.length,
        false
      )
    )
    expect(values).toHaveBeenCalledTimes(1)
    expect(values).toHaveBeenCalledWith(
      attrField,
      '',
      expect.any(CompletionContext)
    )

    values.mockClear()
    const typedDoc = 'attributes["foo"]::BIGINT = '
    const typedResult = await source(
      new CompletionContext(
        EditorState.create({ doc: typedDoc, extensions: [queryLanguage] }),
        typedDoc.length,
        false
      )
    )
    expect(typedResult).toBeNull()
    expect(values).not.toHaveBeenCalled()
  })

  it('unescapes backslash and SQL doubled quotes when filtering large cached lists', async () => {
    const many = [
      ...Array.from({ length: 70 }, (_, index) => `span-${index}`),
      'db select "users"',
      'a\\b',
      'line1\nline2',
    ]
    const source = createFieldValueSource(
      createFieldValueCache(async () => many, 'traces', new ReadMap()),
      () => getFieldsBySignal('traces'),
      undefined,
      'traces'
    )

    for (const [doc, expected] of [
      ['name = "db select \\"u', 'db select "users"'],
      ['name = "db select ""u', 'db select "users"'],
      ['name = "a\\\\b', 'a\\b'],
      ['name = "line1\\nl', 'line1\nline2'],
    ] as const) {
      const state = EditorState.create({ doc, extensions: [queryLanguage] })
      const r = await source(new CompletionContext(state, doc.length, false))
      expect(r?.options.map(o => o.label)).toContain(expected)
    }
  })

  it('preserves a trailing lone backslash inside an open quoted value for filtering and server matching', async () => {
    const many = [
      ...Array.from({ length: 70 }, (_, index) => `span-${index}`),
      'foo\\bar',
      'foo\\\\baz',
      'foobar',
    ]
    const cachedSource = createFieldValueSource(
      createFieldValueCache(async () => many, 'traces', new ReadMap()),
      () => getFieldsBySignal('traces'),
      undefined,
      'traces'
    )

    const loneBackslashDoc = 'name = "foo\\'
    const loneResult = await cachedSource(
      new CompletionContext(
        EditorState.create({
          doc: loneBackslashDoc,
          extensions: [queryLanguage],
        }),
        loneBackslashDoc.length,
        false
      )
    )
    expect(loneResult?.options.map(o => o.label)).toEqual([
      'foo\\bar',
      'foo\\\\baz',
    ])

    const tripleBackslashDoc = 'name = "foo\\\\\\'
    const tripleResult = await cachedSource(
      new CompletionContext(
        EditorState.create({
          doc: tripleBackslashDoc,
          extensions: [queryLanguage],
        }),
        tripleBackslashDoc.length,
        false
      )
    )
    expect(tripleResult?.options.map(o => o.label)).toEqual(['foo\\\\baz'])

    const attrField = createPathFieldReference(
      'span',
      ['attributes', 'file.path'],
      'string',
      'traces'
    )!
    const serverValues = vi.fn(async () => ['foo\\bar', 'foobar'])
    const attrSource = createFieldValueSource(
      createFieldValueCache(async () => [], 'traces', new ReadMap()),
      () => [attrField],
      serverValues,
      'traces'
    )
    const attrDoc = 'span.attributes["file.path"]::VARCHAR = "foo\\'
    const attrResult = await attrSource(
      new CompletionContext(
        EditorState.create({ doc: attrDoc, extensions: [queryLanguage] }),
        attrDoc.length,
        false
      )
    )
    expect(serverValues).toHaveBeenCalledWith(
      attrField,
      'foo\\',
      expect.any(CompletionContext)
    )
    expect(attrResult?.options.map(o => o.label)).toEqual(['foo\\bar'])
  })

  it('queries all compatible types for untyped owner-less attributes', async () => {
    const intField = createPathFieldReference(
      'resource',
      ['attributes', 'attempts'],
      'int64',
      'traces'
    )!
    const strField = createPathFieldReference(
      'span',
      ['attributes', 'attempts'],
      'string',
      'traces'
    )!
    const values = vi.fn(async (field: { type: string }) =>
      field.type === 'int64' ? ['3'] : ['retry']
    )
    const source = createFieldValueSource(
      createFieldValueCache(async () => [], 'traces', new ReadMap()),
      () => [intField, strField],
      values,
      'traces'
    )

    const eqDoc = 'attributes["attempts"] = '
    const eqRes = await source(
      new CompletionContext(
        EditorState.create({ doc: eqDoc, extensions: [queryLanguage] }),
        eqDoc.length,
        false
      )
    )
    expect(eqRes?.options.map(o => o.label)).toEqual(['3', 'retry'])

    values.mockClear()
    const gtDoc = 'attributes["attempts"] > '
    const gtRes = await source(
      new CompletionContext(
        EditorState.create({ doc: gtDoc, extensions: [queryLanguage] }),
        gtDoc.length,
        false
      )
    )
    expect(values).toHaveBeenCalledTimes(1)
    expect(values).toHaveBeenCalledWith(
      intField,
      '',
      expect.any(CompletionContext)
    )
    expect(gtRes?.options.map(o => o.label)).toEqual(['3'])
  })
})
