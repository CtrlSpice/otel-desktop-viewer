import { describe, expect, it } from 'vitest'
import { EditorState } from '@codemirror/state'
import { CompletionContext } from '@codemirror/autocomplete'
import { createQueryCompletionSource } from './completions'
import { queryLanguage } from './query-language'
import { findComparisonValueContext } from './value-context'
import { getFieldsBySignal } from '@/constants/fields'
import { OPERATORS, type FieldDefinition } from '@/search/model'
import { createPathFieldReference } from '../attribute-field-reference'

const traceFields = getFieldsBySignal('traces')
const logFields = getFieldsBySignal('logs')
const metricFields = getFieldsBySignal('metrics')

function completeWith(
  fields: FieldDefinition[],
  doc: string,
  pos = doc.length,
  explicit = false,
  signal?: 'traces' | 'logs' | 'metrics'
) {
  const state = EditorState.create({ doc, extensions: [queryLanguage] })
  return createQueryCompletionSource(
    () => fields,
    signal
  )(new CompletionContext(state, pos, explicit))
}

function complete(doc: string, pos = doc.length, explicit = false) {
  return completeWith(traceFields, doc, pos, explicit, 'traces')
}

function labels(doc: string, pos?: number, explicit = false): string[] | null {
  const result = complete(doc, pos, explicit)
  return result ? result.options.map(option => option.label) : null
}

const caseDistinctFields: FieldDefinition[] = [
  {
    name: 'env',
    type: 'string',
    owner: 'resource',
    path: ['attributes', 'env'],
    operators: [OPERATORS.CONTAINS],
  },
  {
    name: 'Env',
    type: 'boolean',
    owner: 'span',
    path: ['attributes', 'Env'],
    operators: [OPERATORS.EQUALS],
  },
  {
    name: 'ENV',
    type: 'int64',
    owner: 'event',
    path: ['attributes', 'ENV'],
    operators: [OPERATORS.GREATER_THAN],
  },
]

describe('case-distinct attribute completions', () => {
  it('displays and inserts every exact received key', () => {
    const result = completeWith(caseDistinctFields, 'en')
    expect(result?.options.map(option => [option.label, option.apply])).toEqual(
      [
        ['ENV', 'event.attributes["ENV"]::BIGINT '],
        ['Env', 'span.attributes["Env"]::BOOLEAN '],
        ['env', 'resource.attributes["env"]::VARCHAR '],
      ]
    )
  })

  it('keeps native fields before colliding attributes on equal length', () => {
    const native: FieldDefinition = {
      name: 'name',
      type: 'string',
      owner: 'span',
      path: ['name'],
      description: 'span name',
      operators: [OPERATORS.EQUALS],
    }
    const attribute: FieldDefinition = {
      name: 'Name',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'Name'],
      operators: [OPERATORS.EQUALS],
    }
    const result = completeWith([attribute, native], 'na')
    expect(result?.options.map(option => option.label)).toEqual([
      'name',
      'Name',
    ])
    expect(result?.options[1].apply).toBe('span.attributes["Name"]::VARCHAR ')
  })
})

describe('attribute identity completions', () => {
  const variants: FieldDefinition[] = [
    {
      name: 'attempts',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'attempts'],
      operators: [OPERATORS.EQUALS, OPERATORS.CONTAINS],
    },
    {
      name: 'attempts',
      type: 'int64',
      owner: 'span',
      path: ['attributes', 'attempts'],
      operators: [OPERATORS.EQUALS, OPERATORS.GREATER_THAN],
    },
    {
      name: 'attempts',
      type: 'int64',
      owner: 'resource',
      path: ['attributes', 'attempts'],
      operators: [OPERATORS.EQUALS],
    },
  ]

  it('deduplicates and sorts tuples by owner, exact key, and stored kind', () => {
    const result = completeWith(
      [variants[0], variants[2], variants[1], variants[1]],
      'att',
      3,
      false,
      'traces'
    )
    expect(result?.options.map(option => option.apply)).toEqual([
      'resource.attributes["attempts"]::BIGINT ',
      'span.attributes["attempts"]::BIGINT ',
      'span.attributes["attempts"]::VARCHAR ',
    ])
  })

  it('re-selects all variants for a selected attribute token without trailing space', () => {
    const doc = 'span.attributes["attempts"]::BIGINT'
    const state = EditorState.create({
      doc,
      selection: { anchor: 0, head: doc.length },
      extensions: [queryLanguage],
    })
    const result = createQueryCompletionSource(
      () => variants,
      'traces'
    )(new CompletionContext(state, doc.length, true))
    expect(result?.options.map(option => option.apply)).toEqual([
      'resource.attributes["attempts"]::BIGINT',
      'span.attributes["attempts"]::BIGINT',
      'span.attributes["attempts"]::VARCHAR',
    ])
  })
})

describe('prefix filtering and ranking', () => {
  const serviceName = createPathFieldReference(
    'resource',
    ['attributes', 'service.name'],
    'string',
    'traces'
  )!
  const serviceVersion = createPathFieldReference(
    'resource',
    ['attributes', 'service.version'],
    'string',
    'traces'
  )!
  const httpRoute = createPathFieldReference(
    'span',
    ['attributes', 'http.route'],
    'string',
    'traces'
  )!
  const httpMethod = createPathFieldReference(
    'span',
    ['attributes', 'http.request.method'],
    'string',
    'traces'
  )!
  const nestedField = createPathFieldReference(
    'log',
    ['attributes', 'nested', 0, '0', ''],
    'int64',
    'logs'
  )!
  const bodySeverity = createPathFieldReference(
    'log',
    ['body', 0, 'severity'],
    'string',
    'logs'
  )!
  const paymentTimeout = createPathFieldReference(
    'span',
    ['attributes', 'payment.timeout_ms'],
    'int64',
    'traces'
  )!
  const richTraceFields = [
    ...traceFields,
    serviceName,
    serviceVersion,
    httpRoute,
    httpMethod,
    paymentTimeout,
  ]

  it('ranks exact matches first, flat before nested, and shorter names first', () => {
    const nestedName = createPathFieldReference(
      'span',
      ['attributes', 'service', 'name'],
      'string',
      'traces'
    )!
    const serviceList = completeWith(
      [...richTraceFields, nestedName],
      'service',
      7,
      false,
      'traces'
    )
    expect(serviceList?.options.map(option => option.label)).toEqual([
      'service.name',
      'serviceIdentity',
      'service.version',
      '["service","name"]',
    ])

    const httpList = completeWith(richTraceFields, 'http', 4, false, 'traces')
    expect(httpList?.options.map(option => option.label)).toEqual([
      'http.route',
      'http.request.method',
    ])

    const exact = completeWith(richTraceFields, 'name', 4, false, 'traces')
    expect(exact?.options[0].label).toBe('name')
  })

  it('keeps completing dotted prefixes', () => {
    expect(
      completeWith(richTraceFields, 'http.r', 6, false, 'traces')?.options.map(
        option => option.label
      )
    ).toEqual(['http.route', 'http.request.method'])
    expect(
      completeWith(
        richTraceFields,
        'service.n',
        9,
        false,
        'traces'
      )?.options.map(option => option.label)
    ).toEqual(['service.name'])
    const resultStatus: FieldDefinition = {
      name: 'result.score',
      type: 'float64',
      owner: 'result',
      path: ['result.score'],
      operators: [OPERATORS.EQUALS],
    }
    expect(
      completeWith([resultStatus], 'result.s')?.options.map(
        option => option.label
      )
    ).toEqual(['result.score'])
  })

  it('matches nested fields by their first display segment and rejects mid-word matches', () => {
    const logWithNested = [...logFields, nestedField, bodySeverity]
    expect(
      completeWith(logWithNested, 'nested', 6, false, 'logs')?.options.map(
        option => option.label
      )
    ).toEqual(['["nested",0,"0",""]'])
    expect(
      completeWith(logWithNested, 'body', 4, false, 'logs')?.options.map(
        option => option.label
      )
    ).toEqual(['body', '["body",0,"severity"]'])

    expect(
      completeWith(logWithNested, 'sev', 3, false, 'logs')?.options.map(
        option => option.label
      )
    ).toEqual(['severityText', 'severityNumber'])
    expect(completeWith(richTraceFields, 'timeout')).toBeNull()
    expect(completeWith(richTraceFields, 'notafield')).toBeNull()
  })

  it('puts native fields before flat and nested attributes on explicit Ctrl+Space', () => {
    const result = completeWith(
      [nestedField, serviceName, ...logFields],
      '',
      0,
      true,
      'logs'
    )
    const optionLabels = result?.options.map(option => option.label) ?? []
    expect(optionLabels.indexOf('body')).toBeGreaterThanOrEqual(0)
    expect(optionLabels.indexOf('service.name')).toBeGreaterThan(
      optionLabels.indexOf('timestamp')
    )
    expect(optionLabels.indexOf('["nested",0,"0",""]')).toBeGreaterThan(
      optionLabels.indexOf('service.name')
    )
  })

  it('puts primary native fields before secondary native fields and attributes on Ctrl+Space', () => {
    const result = completeWith(
      [serviceName, ...traceFields],
      '',
      0,
      true,
      'traces'
    )
    const optionLabels = result?.options.map(option => option.label) ?? []
    const lastPrimaryIndex = Math.max(
      optionLabels.indexOf('kind'),
      optionLabels.indexOf('name'),
      optionLabels.indexOf('duration'),
      optionLabels.indexOf('statusCode')
    )
    const firstSecondaryIndex = Math.min(
      optionLabels.indexOf('droppedAttributesCount'),
      optionLabels.indexOf('event.name'),
      optionLabels.indexOf('serviceIdentity')
    )
    expect(lastPrimaryIndex).toBeGreaterThanOrEqual(0)
    expect(firstSecondaryIndex).toBeGreaterThan(lastPrimaryIndex)
    expect(optionLabels.indexOf('service.name')).toBeGreaterThan(
      firstSecondaryIndex
    )
  })

  it('formats native field metadata without redundant prose, info, or section headers', () => {
    const result = completeWith(
      [
        ...traceFields,
        {
          name: 'result.score',
          type: 'float64',
          owner: 'result',
          path: ['result.score'],
          description: 'ignored',
          operators: [OPERATORS.EQUALS],
        },
      ],
      '',
      0,
      true,
      'traces'
    )
    const nameOpt = result?.options.find(option => option.label === 'name')
    const durationOpt = result?.options.find(
      option => option.label === 'duration'
    )
    const scopeOpt = result?.options.find(
      option => option.label === 'scope.name'
    )
    const scoreOpt = result?.options.find(
      option => option.label === 'result.score'
    )
    expect(nameOpt?.detail).toBe('Span · String')
    expect(durationOpt?.detail).toBe('Span · Integer')
    expect(scopeOpt?.detail).toBe('Scope · String')
    expect(scoreOpt?.detail).toBe('Result · Float')
    expect(result?.options.every(option => option.info === undefined)).toBe(
      true
    )
    expect(result?.options.every(option => option.section === undefined)).toBe(
      true
    )
  })
})

describe('silent non-field positions and no SQL keywords', () => {
  it('returns null for SQL keyword and operator positions', () => {
    expect(complete('name ')).toBeNull()
    expect(complete('name C')).toBeNull()
    expect(complete('duration >')).toBeNull()
    expect(complete('duration BETWEEN 1s ')).toBeNull()
    expect(complete('kind = Server ')).toBeNull()
    expect(complete('name = "checkout" ')).toBeNull()
    expect(complete('service.name = "checkout" foo')).toBeNull()
  })

  it('stays silent when empty or after separators unless explicit', () => {
    expect(complete('')).toBeNull()
    expect(complete('kind = Server AND ')).toBeNull()
    expect(complete('kind = Server AND (')).toBeNull()
    expect(complete('notafield ')).toBeNull()
    expect(complete('x = "name ')).toBeNull()
    expect(complete('x = "a\\" name ')).toBeNull()

    expect(labels('', 0, true)).toContain('name')
    expect(labels('kind = Server AND ', undefined, true)).toContain('kind')
    expect(labels('kind = Server AND (', undefined, true)).toContain('kind')
  })

  it('offers fields while typing after AND, OR, quoted terms, and open groups, not WHERE', () => {
    expect(complete('WHERE na')).toBeNull()
    expect(labels('dur')).toContain('duration')
    expect(labels('name = x AND sta')).toContain('statusCode')
    expect(labels('name = x and sta')).toContain('statusCode')
    expect(labels('"checkout" AND sta')).toContain('statusCode')
    expect(labels('(ki')).toContain('kind')
  })

  it('replaces the full field token mid-name without doubling spaces', () => {
    const result = complete('name = x', 2)
    expect(result?.from).toBe(0)
    expect(result?.to).toBe(4)
    const nameOption = result?.options.find(option => option.label === 'name')
    expect(nameOption?.apply).toBe('name')
  })

  it('replaces a field name before BETWEEN without appending a double space', () => {
    const result = complete('duration BETWEEN 1 AND 2', 3)
    expect(result?.from).toBe(0)
    expect(result?.to).toBe(8)
    const durationOption = result?.options.find(
      option => option.label === 'duration'
    )
    expect(durationOption?.apply).toBe('duration')
  })

  it('inserts a trailing space when accepting a brand new field', () => {
    const result = complete('nam')
    const nameOption = result?.options.find(option => option.label === 'name')
    expect(nameOption?.apply).toBe('name ')
  })
})

describe('enum value completions', () => {
  it('offers live enum options for trace, log, and metric enum fields', () => {
    expect(labels('statusCode = ')).toEqual(['Unset', 'Ok', 'Error'])
    expect(labels('kind = ')).toEqual([
      'Unspecified',
      'Internal',
      'Server',
      'Client',
      'Producer',
      'Consumer',
    ])
    expect(
      completeWith(
        logFields,
        'severityText = ',
        15,
        false,
        'logs'
      )?.options.map(option => option.label)
    ).toEqual(['TRACE', 'DEBUG', 'INFO', 'WARN', 'ERROR', 'FATAL'])
    expect(
      completeWith(metricFields, 'type = ', 7, false, 'metrics')?.options.map(
        option => option.label
      )
    ).toEqual(['Gauge', 'Sum', 'Histogram', 'ExponentialHistogram', 'Empty'])
  })

  it('ranks startsWith enum matches before substring matches', () => {
    expect(labels('kind = er')).toEqual([
      'Internal',
      'Server',
      'Producer',
      'Consumer',
    ])
    expect(labels('statusCode = o')).toEqual(['Ok', 'Error'])
  })

  it('completes enum values with spaces inside an unclosed quoted string', () => {
    const customFields: FieldDefinition[] = [
      {
        name: 'status',
        type: 'string',
        owner: 'result',
        path: ['status'],
        operators: [OPERATORS.EQUALS],
        enumValues: ['Not Started', 'In Progress', 'Done'],
      },
    ]
    const result = completeWith(customFields, 'status = "In P')
    expect(result?.from).toBe('status = "'.length)
    expect(result?.options.map(option => option.label)).toEqual(['In Progress'])
  })

  it('handles IN arrays and quotes cleanly', () => {
    expect(complete('statusCode IN ')).toBeNull()
    const opened = complete('statusCode IN (')
    expect(opened?.from).toBe('statusCode IN ('.length)
    expect(opened?.options.map(option => option.label)).toEqual([
      'Unset',
      'Ok',
      'Error',
    ])

    const quoted = complete('statusCode IN ("O')
    expect(quoted?.from).toBe('statusCode IN ("'.length)
    expect(quoted?.options.find(option => option.label === 'Ok')?.apply).toBe(
      'Ok"'
    )

    expect(complete('statusCode IN ("Ok"')).toBeNull()
    expect(
      complete('statusCode IN ("Ok", E')?.options.map(option => option.label)
    ).toEqual(['Error', 'Unset'])
  })

  it('scans IN arrays with quoted parens and commas accurately', () => {
    const afterQuotedParen = complete('statusCode IN ("a)b", ')
    expect(afterQuotedParen?.from).toBe('statusCode IN ("a)b", '.length)
    expect(afterQuotedParen?.options.map(option => option.label)).toEqual([
      'Unset',
      'Ok',
      'Error',
    ])

    const commaDoc = 'statusCode IN ("a, b'
    const commaState = EditorState.create({
      doc: commaDoc,
      extensions: [queryLanguage],
    })
    const commaCtx = findComparisonValueContext(
      new CompletionContext(commaState, commaDoc.length, false),
      traceFields,
      'traces'
    )
    expect(commaCtx).not.toBeNull()
    expect(commaCtx?.from).toBe('statusCode IN ("'.length)
    expect(commaCtx?.typed).toBe('a, b')
    expect(commaCtx?.openQuote).toBe('"')
  })

  it('omits detail and info on enum options', () => {
    const result = complete('statusCode = ')
    expect(result?.options.every(option => option.detail === undefined)).toBe(
      true
    )
    expect(result?.options.every(option => option.info === undefined)).toBe(
      true
    )
  })
})

describe('id shapes', () => {
  it('builds unfiltered field = hex conditions for 16-char and 32-char hex', () => {
    expect(
      complete('69b92b2b89e59215')?.options.map(option => option.label)
    ).toEqual(['spanId = 69b92b2b89e59215', 'link.spanId = 69b92b2b89e59215'])
    expect(
      complete('474ba3f3d156b778e927b2811aede70a')?.options.map(
        option => option.label
      )
    ).toEqual([
      'traceId = 474ba3f3d156b778e927b2811aede70a',
      'link.traceId = 474ba3f3d156b778e927b2811aede70a',
    ])
  })

  it('stays quiet for hex inside an open string', () => {
    expect(complete('traceId = "474ba3f3d156b778e927b2811aede70a')).toBeNull()
    expect(complete('msg = "69b92b2b89e59215')).toBeNull()
  })
})
