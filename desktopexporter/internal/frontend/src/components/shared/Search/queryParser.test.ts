import { describe, it, expect } from 'vitest'
import { parseQuery, parseSearchRequest, validateQuery } from './queryParser'
import { OPERATORS, type FieldDefinition, type QueryNode } from '@/search/model'
import {
  formatAttributeFieldReference,
  parseAttributeFieldReference,
} from './attribute-field-reference'

const fields: FieldDefinition[] = [
  {
    name: 'http.method',
    type: 'string',
    owner: 'span',
    path: ['attributes', 'http.method'],
    operators: [OPERATORS.EQUALS, OPERATORS.NOT_EQUALS, OPERATORS.CONTAINS],
  },
  {
    name: 'service.name',
    type: 'string',
    owner: 'resource',
    path: ['attributes', 'service.name'],
    operators: [OPERATORS.EQUALS, OPERATORS.NOT_EQUALS, OPERATORS.CONTAINS],
  },
]

const contractFields: FieldDefinition[] = [
  ...fields,
  {
    name: 'statusCode',
    type: 'string',
    owner: 'span',
    path: ['statusCode'],
    description: 'span status code',
    operators: [
      OPERATORS.EQUALS,
      OPERATORS.NOT_EQUALS,
      OPERATORS.IN,
      OPERATORS.NOT_IN,
    ],
  },
  {
    name: 'body',
    type: 'string',
    owner: 'log',
    path: ['body'],
    description: 'log body',
    operators: [
      OPERATORS.EQUALS,
      OPERATORS.NOT_EQUALS,
      OPERATORS.CONTAINS,
      OPERATORS.NOT_CONTAINS,
      OPERATORS.REGEX,
    ],
  },
]

const integerListFields: FieldDefinition[] = [
  {
    name: 'severityNumber',
    type: 'int64',
    owner: 'log',
    path: ['severityNumber'],
    description: 'log severity number',
    operators: [
      OPERATORS.EQUALS,
      OPERATORS.NOT_EQUALS,
      OPERATORS.GREATER_THAN,
      OPERATORS.IN,
      OPERATORS.NOT_IN,
    ],
  },
]

const durationFields: FieldDefinition[] = [
  {
    name: 'duration',
    type: 'int64',
    owner: 'span',
    path: ['duration'],
    description: 'span duration',
    operators: [
      OPERATORS.EQUALS,
      OPERATORS.NOT_EQUALS,
      OPERATORS.GREATER_THAN,
      OPERATORS.GREATER_THAN_OR_EQUAL,
      OPERATORS.LESS_THAN,
      OPERATORS.LESS_THAN_OR_EQUAL,
      OPERATORS.IN,
      OPERATORS.NOT_IN,
    ],
  },
]

const durationAttributeFields: FieldDefinition[] = [
  {
    name: 'duration',
    type: 'string',
    owner: 'span',
    path: ['attributes', 'duration'],
    operators: [OPERATORS.EQUALS, OPERATORS.IN, OPERATORS.NOT_IN],
  },
]

const timestampListFields: FieldDefinition[] = [
  {
    name: 'timestamp',
    type: 'int64',
    owner: 'log',
    path: ['timestamp'],
    description: 'log timestamp',
    operators: [
      OPERATORS.EQUALS,
      OPERATORS.NOT_EQUALS,
      OPERATORS.GREATER_THAN,
      OPERATORS.IN,
      OPERATORS.NOT_IN,
    ],
  },
]

const numericEnumListFields: FieldDefinition[] = [
  {
    name: 'kindCode',
    type: 'int64',
    owner: 'span',
    path: ['kindCode'],
    description: 'received span kind number',
    operators: [OPERATORS.IN, OPERATORS.NOT_IN],
  },
  {
    name: 'statusCodeValue',
    type: 'int64',
    owner: 'span',
    path: ['statusCodeValue'],
    description: 'received span status code number',
    operators: [OPERATORS.IN, OPERATORS.NOT_IN],
  },
]

const collidingIntegerFields: FieldDefinition[] = [
  ...integerListFields,
  {
    name: 'severityNumber',
    type: 'int64',
    owner: 'log',
    path: ['attributes', 'severityNumber'],
    operators: [OPERATORS.EQUALS, OPERATORS.IN, OPERATORS.NOT_IN],
  },
]

const mixedKindFields: FieldDefinition[] = [
  {
    name: 'same.key',
    type: 'int64',
    owner: 'span',
    path: ['attributes', 'same.key'],
    operators: [OPERATORS.EQUALS, OPERATORS.GREATER_THAN],
  },
  {
    name: 'same.key',
    type: 'string',
    owner: 'span',
    path: ['attributes', 'same.key'],
    operators: [OPERATORS.EQUALS, OPERATORS.CONTAINS],
  },
  {
    name: 'same.key',
    type: 'int64',
    owner: 'resource',
    path: ['attributes', 'same.key'],
    operators: [OPERATORS.EQUALS],
  },
]

function expectCondition(
  node: QueryNode | null | undefined
): Extract<QueryNode, { type: 'condition' }> {
  if (!node || node.type !== 'condition') {
    throw new Error('Expected a condition query')
  }
  return node
}

function expectGroup(
  node: QueryNode | null | undefined
): Extract<QueryNode, { type: 'group' }> {
  if (!node || node.type !== 'group') {
    throw new Error('Expected a group query')
  }
  return node
}

function expectText(
  node: QueryNode | null | undefined
): Extract<QueryNode, { type: 'text' }> {
  if (!node || node.type !== 'text') throw new Error('Expected a text query')
  return node
}

function valueOf(input: string): string {
  return expectCondition(parseQuery(input, fields)).query.value
}

const caseDistinctAttributeFields: FieldDefinition[] = [
  {
    name: 'env',
    type: 'string',
    owner: 'resource',
    path: ['attributes', 'env'],
    operators: [OPERATORS.EQUALS, OPERATORS.CONTAINS],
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
    operators: [OPERATORS.EQUALS],
  },
]

describe('attribute key identity', () => {
  it.each([
    ['env', 'string'],
    ['Env', 'boolean'],
    ['ENV', 'int64'],
  ] as const)('resolves %s with exact received casing', (name, type) => {
    const condition = expectCondition(
      parseQuery(`${name} = value`, caseDistinctAttributeFields)
    )

    expect(condition.query.field).toMatchObject({
      name,
      type,
      owner: '',
      path: ['attributes', name],
    })
  })

  it('does not depend on case-variant discovery order', () => {
    const reversed = [...caseDistinctAttributeFields].reverse()

    for (const availableFields of [caseDistinctAttributeFields, reversed]) {
      const condition = expectCondition(
        parseQuery('Env = true', availableFields)
      )
      expect(condition.query.field).toMatchObject({
        name: 'Env',
        type: 'boolean',
        owner: '',
      })
    }
  })

  it('rejects a casing that has no exact attribute key', () => {
    expect(() =>
      parseQuery('eNv = value', caseDistinctAttributeFields)
    ).toThrow(/Unknown field: eNv/)
  })

  it('preserves exact casing for dotted attribute keys', () => {
    const condition = expectCondition(
      parseQuery('service.Env = prod', [
        {
          name: 'service.Env',
          type: 'string',
          owner: 'resource',
          path: ['attributes', 'service.Env'],
          operators: [OPERATORS.EQUALS],
        },
        {
          name: 'service.env',
          type: 'string',
          owner: 'resource',
          path: ['attributes', 'service.env'],
          operators: [OPERATORS.EQUALS],
        },
      ])
    )

    expect(condition.query.field).toMatchObject({ name: 'service.Env' })
  })

  it('keeps built-in fields case-insensitive and ahead of collisions', () => {
    const native: FieldDefinition = {
      name: 'name',
      type: 'string',
      owner: 'span',
      path: ['name'],
      description: 'span name',
      operators: [OPERATORS.EQUALS],
    }
    const collidingAttribute: FieldDefinition = {
      name: 'Name',
      type: 'boolean',
      owner: 'span',
      path: ['attributes', 'Name'],
      operators: [OPERATORS.EQUALS],
    }

    for (const availableFields of [
      [native, collidingAttribute],
      [collidingAttribute, native],
    ]) {
      expect(
        expectCondition(parseQuery('NAME = checkout', availableFields)).query
          .field
      ).toBe(native)
    }
  })
})

describe('explicit attribute identity', () => {
  it.each([
    ['span.attributes["same.key"]::BIGINT = 42', 'int64', 'span'],
    ['span.attributes["same.key"]::VARCHAR = "42"', 'string', 'span'],
    ['resource.attributes["same.key"]::BIGINT = 42', 'int64', 'resource'],
  ] as const)('preserves the selected tuple in %s', (input, type, scope) => {
    const condition = expectCondition(
      parseQuery(input, mixedKindFields, 'traces')
    )
    expect(condition.query.field).toMatchObject({
      name: 'same.key',
      type,
      owner: scope,
      path: ['attributes', 'same.key'],
    })
  })

  it('does not depend on discovery availability, order, or duplicates', () => {
    const input = 'span.attributes["same.key"]::VARCHAR = "42"'
    const expected = expectCondition(parseQuery(input, [], 'traces')).query
      .field
    for (const available of [
      mixedKindFields,
      [...mixedKindFields].reverse(),
      [...mixedKindFields, mixedKindFields[1]],
    ]) {
      expect(
        expectCondition(parseQuery(input, available, 'traces')).query.field
      ).toEqual(expected)
    }
  })

  it('rejects a scope that the active signal cannot own', () => {
    expect(() =>
      parseQuery('log.attributes["same.key"]::VARCHAR = "42"', [], 'traces')
    ).toThrow(/Unknown field/)
  })

  it.each(['log.attributes["x"]::VARCHAR', 'span.attributes["x"]::DECIMAL'])(
    'does not reinterpret invalid explicit syntax as the bare key %s',
    reference => {
      const collidingAttribute: FieldDefinition = {
        name: reference,
        type: 'string',
        owner: 'span',
        path: ['attributes', reference],
        operators: [OPERATORS.EQUALS],
      }
      expect(() =>
        parseQuery(`${reference} = "value"`, [collidingAttribute], 'traces')
      ).toThrow(/Unknown field/)
      expect(() => parseQuery(reference, [], 'traces')).toThrow(
        /Incomplete expression/
      )
      expect(validateQuery(reference, [], 'traces')).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ message: 'Incomplete expression' }),
        ])
      )
    }
  )

  it('deduplicates identical tuples before checking bare-name ambiguity', () => {
    const duplicate = [mixedKindFields[0], mixedKindFields[0]]
    expect(
      expectCondition(parseQuery('same.key = 42', duplicate, 'traces')).query
        .field
    ).toMatchObject({ type: 'int64', owner: '' })
  })

  it('requires explicit text for a bare name with multiple tuples', () => {
    expect(() =>
      parseQuery('same.key = 42', mixedKindFields, 'traces')
    ).toThrow(
      'Ambiguous field: same.key. Choose a suggestion to select its scope and type.'
    )
  })

  it.each([
    'quote"key',
    'back\\slash',
    'comma,key',
    'dot.key',
    'colon:key',
    'open(key',
    'close)key',
    'space key',
    'control\u0001key',
    '雪',
  ])('round-trips the exact quoted key %j', key => {
    const field = parseAttributeFieldReference(
      `span.attributes[${JSON.stringify(key)}]::VARCHAR`,
      'traces'
    )
    if (!field) throw new Error('Expected an attribute field')
    const text = `${formatAttributeFieldReference(field)} = "value"`
    expect(
      expectCondition(parseQuery(text, [], 'traces')).query.field
    ).toMatchObject({ name: key, type: 'string', owner: 'span' })
  })

  it.each([
    ['VARCHAR', 'string'],
    ['BIGINT', 'int64'],
    ['double', 'float64'],
    ['BOOLEAN', 'boolean'],
    ['BLOB', 'bytes'],
    ['empty', 'empty'],
    ['array', 'array'],
    ['map', 'map'],
  ] as const)('maps stored kind %s to frontend type %s', (kind, type) => {
    expect(
      parseAttributeFieldReference(`span.attributes["key"]::${kind}`, 'traces')
    ).toMatchObject({ type })
  })
})

describe('queryParser value normalization', () => {
  // Spacing around the operator is syntax and carries no meaning, so every
  // arrangement has to reach the backend as the same value. These are the
  // forms people actually type.
  it.each([
    'http.method = "GET"',
    'http.method ="GET"',
    'http.method= GET',
    'http.method=GET',
    'http.method = GET',
    "http.method = 'GET'",
    'http.method = GET ',
  ])('%s yields GET', input => {
    expect(valueOf(input)).toBe('GET')
  })

  // The grammar supports single and double quotes, not backticks.
  it('backticks are rejected, not treated as quotes', () => {
    expect(() => parseQuery('http.method = `GET`', fields)).toThrow()
  })

  // Quoting is how a user says "the whitespace is part of the value", so it
  // must survive byte-exact. The search fast path hashes this string and
  // compares the result against what ingest stored, so trimming here would
  // silently match nothing.
  it.each([
    ['http.method = "GET "', 'GET '],
    ['http.method = " GET"', ' GET'],
    ['http.method =  "  GET  "  ', '  GET  '],
    ['http.method = "GE T"', 'GE T'],
  ])('%s preserves quoted whitespace', (input, expected) => {
    expect(valueOf(input)).toBe(expected)
  })
})

describe('unquoted multi-word values', () => {
  it('rejects rather than silently truncating', () => {
    expect(() => parseQuery('service.name = Red Bull Racing', fields)).toThrow(
      /Unexpected "Bull"/
    )
  })

  it('suggests quoting, since that is always the fix', () => {
    expect(() => parseQuery('service.name = Red Bull Racing', fields)).toThrow(
      /must be quoted/
    )
  })

  it('accepts the same value when quoted', () => {
    expect(valueOf('service.name = "Red Bull Racing"')).toBe('Red Bull Racing')
  })

  it('is reported identically by the validator and the parser', () => {
    const input = 'service.name = Red Bull Racing'
    const errors = validateQuery(input, fields)
    expect(errors.length).toBeGreaterThan(0)
    expect(errors.some(e => /Unexpected "Bull"/.test(e.message))).toBe(true)

    let thrown = ''
    try {
      parseQuery(input, fields)
    } catch (e) {
      thrown = e instanceof Error ? e.message : String(e)
    }
    expect(thrown).toBe(
      errors.find(e => /Unexpected "Bull"/.test(e.message))!.message
    )
  })
})

describe('plain text is still a global search', () => {
  // Free text has no operator, so it must not be dragged into the structured
  // path by the stricter parse -- multi-word global search is the common case.
  it('multi-word text becomes a global contains', () => {
    const tree = expectText(parseQuery('Red Bull Racing', fields))
    expect(tree.query.value).toBe('Red Bull Racing')
  })

  it('structured queries with logical operators still parse whole', () => {
    const tree = expectGroup(
      parseQuery(
        'http.method = GET AND service.name = "Red Bull Racing"',
        fields
      )
    )
    expect(tree.type).toBe('group')
  })
})

describe('LIMIT modifier syntax', () => {
  it('keeps a structured predicate and limit as separate request fields', () => {
    const request = parseSearchRequest('http.method = GET LIMIT 25', fields)

    expect(request?.predicate?.type).toBe('condition')
    expect(request?.limit).toBe(25)
  })

  it('keeps multi-word free text intact before the modifier', () => {
    const request = parseSearchRequest('rate limit reached LIMIT 50', fields)
    const predicate = expectText(request?.predicate)
    expect(predicate.query.value).toBe('rate limit reached')
    expect(request?.limit).toBe(50)
  })

  it('accepts a limit without a predicate', () => {
    expect(parseSearchRequest('LIMIT 10', fields)).toEqual({
      predicate: null,
      limit: 10,
    })
  })

  it('accepts the lowercase keyword', () => {
    expect(parseSearchRequest('checkout limit 7', fields)?.limit).toBe(7)
  })

  it('does not split a pipe inside an unquoted value', () => {
    const request = parseSearchRequest('http.method = GET|POST LIMIT 5', fields)
    const predicate = expectCondition(request?.predicate)

    expect(predicate.query.value).toBe('GET|POST')
    expect(request?.limit).toBe(5)
  })

  it.each([
    ['http.method = GET LIMIT', /form LIMIT 100/],
    ['http.method = GET LIM 10', /Unexpected/],
    ['http.method = GET LIMIT 0', /positive whole number/],
    ['http.method = GET LIMIT -1', /positive whole number/],
    ['http.method = GET LIMIT 1.5', /positive whole number/],
    ['http.method = GET LIMIT 9007199254740992', /positive whole number/],
  ])('rejects invalid modifier %s', (input, message) => {
    expect(() => parseSearchRequest(input, fields)).toThrow(message)
    expect(
      validateQuery(input, fields).some(e => message.test(e.message))
    ).toBe(true)
  })

  it('rejects repeated modifiers', () => {
    const input = 'http.method = GET LIMIT 10 LIMIT 5'
    expect(() => parseSearchRequest(input, fields)).toThrow(/Only one LIMIT/)
    expect(validateQuery(input, fields)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({
          message: 'Only one LIMIT modifier is allowed',
        }),
      ])
    )
  })

  it('does not silently drop a limit for predicate-only callers', () => {
    expect(() => parseQuery('http.method = GET LIMIT 10', fields)).toThrow(
      /not available/
    )
  })
})

describe('unified grammar contract', () => {
  it('preserves exact native integer list spellings and rejects fractions', () => {
    const query = expectCondition(
      parseQuery(
        'severityNumber IN (42, "42.0", 4.2e1, "9007199254740993")',
        integerListFields
      )
    )
    expect(JSON.parse(query.query.value)).toEqual([
      '42',
      '42.0',
      '4.2e1',
      '9007199254740993',
    ])
    expect(() =>
      parseQuery('severityNumber IN ("42.5")', integerListFields)
    ).toThrow(/exact signed 64-bit integer/)
  })

  it('accepts long exponent spellings by value without expanding them', () => {
    const query = expectCondition(
      parseQuery(
        'severityNumber IN (42e000000, 0e999999999999999999999)',
        integerListFields
      )
    )
    expect(JSON.parse(query.query.value)).toEqual([
      '42e000000',
      '0e999999999999999999999',
    ])
    expect(() =>
      parseQuery('severityNumber IN (1e999999)', integerListFields)
    ).toThrow(/exact signed 64-bit integer/)
  })

  it('accepts exact unsigned timestamp lists through uint64 max', () => {
    const query = expectCondition(
      parseQuery(
        'timestamp IN (9223372036854775808, 18446744073709551615)',
        timestampListFields
      )
    )
    expect(JSON.parse(query.query.value)).toEqual([
      '9223372036854775808',
      '18446744073709551615',
    ])
    for (const invalid of ['-1', '18446744073709551616', '1.5']) {
      expect(() =>
        parseQuery(`timestamp IN (${invalid})`, timestampListFields)
      ).toThrow(/exact unsigned 64-bit integer/)
    }
  })

  it.each(['kindCode', 'statusCodeValue'])(
    'requires exact signed integer lists for %s',
    field => {
      expect(() =>
        parseQuery(`${field} IN (2.5)`, numericEnumListFields)
      ).toThrow(/exact signed 64-bit integer/)
    }
  )

  it('uses static provenance rather than a colliding attribute name', () => {
    expect(() =>
      parseQuery('severityNumber IN (42.5)', collidingIntegerFields)
    ).toThrow(/exact signed 64-bit integer/)

    const query = expectCondition(
      parseQuery('severityNumber IN (42.5)', collidingIntegerFields.slice(1))
    )
    expect(query.query.field).toMatchObject({
      owner: '',
      path: ['attributes', 'severityNumber'],
    })
  })

  it('AND binds tighter than OR', () => {
    const group = expectGroup(
      parseQuery('body = a OR body = b AND body = c', contractFields)
    )
    expect(group.group.operator).toBe('OR')
    const [left, right] = group.group.children
    expectCondition(left)
    expect(expectGroup(right).group.operator).toBe('AND')
  })

  it('a bare NULL is the null check, carried as an explicit operator', () => {
    const q = expectCondition(parseQuery('body IS NULL', contractFields))
    expect(q.query.operator.symbol).toBe('IS NULL')
    const q2 = expectCondition(parseQuery('body IS NOT NULL', contractFields))
    expect(q2.query.operator.symbol).toBe('IS NOT NULL')
  })

  it('a quoted "NULL" is the literal string, not the null check', () => {
    const q = expectCondition(parseQuery('body = "NULL"', contractFields))
    expect(q.query.operator.symbol).toBe('=')
    expect(q.query.value).toBe('NULL')
  })

  it('array values travel as JSON, so quoted commas survive', () => {
    const q = expectCondition(
      parseQuery('statusCode IN ("a,b", "c")', contractFields)
    )
    expect(JSON.parse(q.query.value)).toEqual(['a,b', 'c'])
  })

  it('uses explicit regex operators', () => {
    const q = expectCondition(parseQuery('body REGEXP foo.*', contractFields))
    expect(q.query.operator.symbol).toBe('REGEXP')
    const q2 = expectCondition(
      parseQuery('body NOT REGEXP foo.*', contractFields)
    )
    expect(q2.query.operator.symbol).toBe('NOT REGEXP')
  })

  it('keyword operators are case-insensitive in lowercase form', () => {
    const q = expectCondition(parseQuery('body contains foo', contractFields))
    expect(q.query.operator.symbol).toBe('CONTAINS')
    const q2 = expectCondition(
      parseQuery('statusCode not in (a, b)', contractFields)
    )
    expect(q2.query.operator.symbol).toBe('NOT IN')
  })

  it('a NOT typo is an error, never a silent free-text search', () => {
    expect(() => parseQuery('body NOT 5', contractFields)).toThrow()
    expect(validateQuery('body NOT 5', contractFields).length).toBeGreaterThan(
      0
    )
  })

  it('URLs work as unquoted values, up to an equals sign', () => {
    // '=' separates no-space comparisons, so URLs with query parameters need quotes.
    const q = expectCondition(
      parseQuery('body = http://example.com/x', contractFields)
    )
    expect(q.query.value).toBe('http://example.com/x')
    const q2 = expectCondition(
      parseQuery('body = "http://example.com/x?y=1"', contractFields)
    )
    expect(q2.query.value).toBe('http://example.com/x?y=1')
  })

  it('plain words are still a global text search', () => {
    const q = expectText(parseQuery('checkout latency', contractFields))
    expect(q.query.value).toBe('checkout latency')
  })
})

describe('native duration operands', () => {
  it.each([
    ['duration = 1.5h', '5400000000000'],
    ['DURATION = 1s', '1000000000'],
    ['duration >= "0.5ns"', '1'],
    ['duration < 0.499999999999999999ns', '0'],
    ['duration != 9007199254740993ns', '9007199254740993'],
  ])('serializes %s as exact nanoseconds', (input, expected) => {
    expect(expectCondition(parseQuery(input, durationFields)).query.value).toBe(
      expected
    )
  })

  it.each(['IN', 'NOT IN'])('%s preserves list order on the wire', operator => {
    const query = expectCondition(
      parseQuery(
        `duration ${operator} (1s, "0.5ns", 9007199254740993ns, 0s)`,
        durationFields
      )
    )

    expect(query.query.value).toBe('["1000000000","1","9007199254740993","0"]')
  })

  it('normalizes parseSearchRequest before producing its final wire value', () => {
    const request = parseSearchRequest(
      'duration IN (2m, 500ms) LIMIT 5',
      durationFields
    )

    expect(expectCondition(request?.predicate).query.value).toBe(
      '["120000000000","500000000"]'
    )
    expect(request?.limit).toBe(5)
  })

  it.each([
    ['duration = -1ms', /Invalid duration:/],
    ['duration = (1s)', /Lists require IN or NOT IN/],
    ['duration = 9223372036854775808ns', /Invalid duration:/],
    [
      'duration IN (1s, 9223372036854775808ns)',
      /Invalid duration at list element 2/,
    ],
    ['duration IN (1s, bad)', /Invalid duration at list element 2/],
  ])('rejects invalid or overflowing input in %s', (input, message) => {
    expect(() => parseQuery(input, durationFields)).toThrow(message)
    expect(validateQuery(input, durationFields)).toEqual([
      expect.objectContaining({ message: expect.stringMatching(message) }),
    ])
  })

  it('points validation at the invalid list element', () => {
    const input = 'duration IN (1s, bad, 2s)'
    expect(validateQuery(input, durationFields)).toEqual([
      {
        from: input.indexOf('bad'),
        to: input.indexOf('bad') + 3,
        message: 'Invalid duration at list element 2',
      },
    ])
  })

  it.each([
    ['duration IN (1s', /Incomplete expression/],
    ['duration IN ()', /nonempty list/],
    ['duration IN (NULL)', /NULL is not allowed/],
    ['duration IN ((1s), 2s)', /nested/],
  ])(
    'rejects malformed list syntax at the parser boundary: %s',
    (input, message) => {
      expect(() => parseQuery(input, durationFields)).toThrow(message)
      expect(validateQuery(input, durationFields).length).toBeGreaterThan(0)
    }
  )

  it.each([
    ['duration IS NULL', 'IS NULL'],
    ['duration IS NOT NULL', 'IS NOT NULL'],
  ])('keeps the operand-free null check %s', (input, operator) => {
    const query = expectCondition(parseQuery(input, durationFields))
    expect(query.query.operator.symbol).toBe(operator)
    expect(query.query.value).toBe('')
  })

  it('leaves an attribute named duration as text', () => {
    const scalar = expectCondition(
      parseQuery('duration = "not a duration"', durationAttributeFields)
    )
    const list = expectCondition(
      parseQuery('duration IN (1s, "not a duration")', durationAttributeFields)
    )

    expect(scalar.query.value).toBe('not a duration')
    expect(list.query.value).toBe('["1s","not a duration"]')
  })

  it('leaves an explicitly selected duration attribute as text', () => {
    const query = expectCondition(
      parseQuery(
        'span.attributes["duration"]::VARCHAR = "not a duration"',
        durationFields,
        'traces'
      )
    )

    expect(query.query.field).toMatchObject({
      name: 'duration',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'duration'],
    })
    expect(query.query.value).toBe('not a duration')
  })
})

describe('native integer scalar operands', () => {
  it.each([
    ['severityNumber = -9223372036854775808', '-9223372036854775808'],
    ['severityNumber = 9223372036854775807', '9223372036854775807'],
    ['severityNumber = 9007199254740993', '9007199254740993'],
    ['severityNumber = +8', '8'],
    ['severityNumber = 8.0', '8'],
    ['severityNumber = 8e0', '8'],
  ])('serializes %s as canonical decimal text', (input, expected) => {
    expect(
      expectCondition(parseSearchRequest(input, integerListFields)?.predicate)
        .query.value
    ).toBe(expected)
    expect(validateQuery(input, integerListFields)).toEqual([])
  })

  it.each([
    'severityNumber = 8.5',
    'severityNumber = 9223372036854775808',
    'severityNumber = -9223372036854775809',
  ])('rejects an inexact or overflowing signed scalar: %s', input => {
    const value = input.slice(input.indexOf('=') + 2)
    expect(() => parseQuery(input, integerListFields)).toThrow(
      /exact signed 64-bit integer/
    )
    expect(validateQuery(input, integerListFields)).toEqual([
      {
        from: input.indexOf(value),
        to: input.length,
        message: `Integer value '${value}' must be an exact signed 64-bit integer`,
      },
    ])
  })

  it.each([
    ['timestamp = 0', '0'],
    ['timestamp = 9007199254740993', '9007199254740993'],
    ['timestamp = 18446744073709551615', '18446744073709551615'],
    ['timestamp = 8.0', '8'],
  ])('serializes %s as an exact unsigned scalar', (input, expected) => {
    expect(
      expectCondition(parseSearchRequest(input, timestampListFields)?.predicate)
        .query.value
    ).toBe(expected)
    expect(validateQuery(input, timestampListFields)).toEqual([])
  })

  it.each([
    'timestamp = -1',
    'timestamp = 8.5',
    'timestamp = 18446744073709551616',
  ])('rejects an invalid unsigned scalar: %s', input => {
    expect(() => parseQuery(input, timestampListFields)).toThrow(
      /exact unsigned 64-bit integer/
    )
    expect(validateQuery(input, timestampListFields)).toEqual([
      expect.objectContaining({
        from: input.indexOf('=') + 2,
        to: input.length,
        message: expect.stringMatching(/exact unsigned 64-bit integer/),
      }),
    ])
  })

  it('keeps lists, null checks, and same-named attributes on their existing paths', () => {
    const list = expectCondition(
      parseQuery('severityNumber NOT IN (8.0, 8e0)', integerListFields)
    )
    expect(list.query.value).toBe('["8.0","8e0"]')

    const nullCheck = expectCondition(
      parseQuery('severityNumber IS NULL', integerListFields)
    )
    expect(nullCheck.query.operator.symbol).toBe('IS NULL')
    expect(nullCheck.query.value).toBe('')

    const attribute = expectCondition(
      parseQuery('severityNumber = 8.5', collidingIntegerFields.slice(1))
    )
    expect(attribute.query.field.path).toEqual(['attributes', 'severityNumber'])
    expect(attribute.query.value).toBe('8.5')
  })
})

// Exact keyword specialization prevents prefixes such as "orders" splitting.
describe('keyword-prefixed words', () => {
  it.each([
    ['body = orders', 'orders'],
    ['body = android', 'android'],
    ['body = information', 'information'],
    ['body = nothing', 'nothing'],
    ['body = ANDES', 'ANDES'],
  ])('%s keeps the value intact', (input, want) => {
    const q = expectCondition(parseQuery(input, contractFields))
    expect(q.query.value).toBe(want)
  })

  it('free text starting with a keyword prefix stays free text', () => {
    const q = expectText(parseQuery('orderly android', contractFields))
    expect(q.query.value).toBe('orderly android')
  })

  it('mixed precedence with keyword-prefixed values', () => {
    const group = expectGroup(
      parseQuery(
        'body = Server OR body = Client AND body contains orders',
        contractFields
      )
    )
    expect(group.group.operator).toBe('OR')
    expect(expectGroup(group.group.children[1]).group.operator).toBe('AND')
  })
})

describe('review findings', () => {
  it('parenthetical free text is a global search, not an error', () => {
    // The grammar eagerly parses a leading "(" as a Group; counting Groups
    // as structure turned every parenthetical remark into a parse error.
    for (const input of [
      '(error)',
      '(retrying) connection failed',
      '(500) internal error',
    ]) {
      const q = expectText(parseQuery(input, contractFields))
      expect(q.query.value).toBe(input)
      expect(validateQuery(input, contractFields)).toEqual([])
    }
  })

  it('grouped conditions are still structured', () => {
    expectGroup(parseQuery('(body = a OR body = b)', contractFields))
  })

  it('a lone operator is still an error, not free text', () => {
    expect(() => parseQuery('= 5', contractFields)).toThrow()
    expect(validateQuery('= 5', contractFields).length).toBeGreaterThan(0)
  })

  it('nested arrays are rejected, not silently stringified', () => {
    expect(() => parseQuery('statusCode IN ((a),b)', contractFields)).toThrow(
      /nested/i
    )
    expect(
      validateQuery('statusCode IN ((a),b)', contractFields).length
    ).toBeGreaterThan(0)
  })

  it.each(['IN', 'NOT IN'])('%s requires a nonempty list', operator => {
    for (const value of ['one', '"one"', '()']) {
      const input = `statusCode ${operator} ${value}`
      expect(() => parseQuery(input, contractFields)).toThrow(/require.*list/i)
      expect(validateQuery(input, contractFields).length).toBeGreaterThan(0)
    }
  })

  it('a bare word inside a structured query gets an operator hint, not a quoting hint', () => {
    expect(() => parseQuery('body = 1 AND foo', contractFields)).toThrow(
      /field operator value/
    )
  })

  it('clamps trailing missing-operand diagnostic spans to input bounds', () => {
    for (const input of ['name=', 'name= ', 'name = 1 LIMIT ']) {
      const errors = validateQuery(input, fields)
      expect(errors.length).toBeGreaterThan(0)
      for (const error of errors) {
        expect(error.from).toBeGreaterThanOrEqual(0)
        expect(error.to).toBeGreaterThanOrEqual(error.from)
        expect(error.to).toBeLessThanOrEqual(input.length)
      }
    }
  })
})

describe('built-in boolean, int64, float64, and dotted duration validation', () => {
  const typedBuiltinFields: FieldDefinition[] = [
    {
      name: 'grade.passed',
      type: 'boolean',
      owner: 'grade',
      path: ['passed'],
      operators: [
        OPERATORS.EQUALS,
        OPERATORS.NOT_EQUALS,
        OPERATORS.IN,
        OPERATORS.NOT_IN,
      ],
    },
    {
      name: 'step.ordinal',
      type: 'int64',
      owner: 'step',
      path: ['ordinal'],
      operators: [
        OPERATORS.EQUALS,
        OPERATORS.NOT_EQUALS,
        OPERATORS.GREATER_THAN,
        OPERATORS.LESS_THAN,
        OPERATORS.IN,
        OPERATORS.NOT_IN,
      ],
    },
    {
      name: 'grade.score',
      type: 'float64',
      owner: 'grade',
      path: ['score'],
      operators: [
        OPERATORS.EQUALS,
        OPERATORS.NOT_EQUALS,
        OPERATORS.GREATER_THAN,
        OPERATORS.LESS_THAN,
        OPERATORS.IN,
        OPERATORS.NOT_IN,
      ],
    },
    {
      name: 'duration',
      type: 'int64',
      owner: 'experiment',
      path: ['duration'],
      operators: [
        OPERATORS.EQUALS,
        OPERATORS.GREATER_THAN,
        OPERATORS.IN,
        OPERATORS.NOT_IN,
      ],
    },
    {
      name: 'result.duration',
      type: 'int64',
      owner: 'result',
      path: ['duration'],
      operators: [OPERATORS.EQUALS, OPERATORS.GREATER_THAN],
    },
  ]

  it('normalizes valid built-in boolean scalars and lists and rejects invalid literals', () => {
    expect(
      expectCondition(parseQuery('grade.passed = TRUE', typedBuiltinFields))
        .query.value
    ).toBe('true')
    expect(
      expectCondition(parseQuery('grade.passed != False', typedBuiltinFields))
        .query.value
    ).toBe('false')
    expect(
      expectCondition(
        parseQuery('grade.passed IN (TRUE, False)', typedBuiltinFields)
      ).query.value
    ).toBe('["true","false"]')
    expect(
      expectCondition(parseQuery('grade.passed IS NULL', typedBuiltinFields))
        .query.operator.symbol
    ).toBe('IS NULL')

    for (const invalid of [
      'grade.passed = maybe',
      'grade.passed != "yes"',
      'grade.passed IN (true, maybe)',
    ]) {
      expect(() => parseQuery(invalid, typedBuiltinFields)).toThrow(
        /true or false/
      )
      expect(validateQuery(invalid, typedBuiltinFields)).toEqual([
        expect.objectContaining({
          message: expect.stringMatching(/true or false/),
        }),
      ])
    }
  })

  it('validates built-in int64 and float64 fields while preserving duration parsing', () => {
    expect(
      expectCondition(parseQuery('step.ordinal = 42', typedBuiltinFields)).query
        .value
    ).toBe('42')
    expect(
      expectCondition(parseQuery('grade.score = 0.875', typedBuiltinFields))
        .query.value
    ).toBe('0.875')
    expect(
      expectCondition(
        parseQuery('grade.score IN (-0.5, 1e-2)', typedBuiltinFields)
      ).query.value
    ).toBe('["-0.5","1e-2"]')
    expect(
      expectCondition(parseQuery('duration > "30s"', typedBuiltinFields)).query
        .value
    ).toBe('30000000000')
    expect(
      expectCondition(parseQuery('duration > 1000', typedBuiltinFields)).query
        .value
    ).toBe('1000')
    expect(
      expectCondition(parseQuery('result.duration > "30s"', typedBuiltinFields))
        .query.value
    ).toBe('30000000000')

    for (const badInt of ['step.ordinal = abc', 'step.ordinal IN (1, abc)']) {
      expect(() => parseQuery(badInt, typedBuiltinFields)).toThrow(
        /exact signed 64-bit integer/
      )
      expect(validateQuery(badInt, typedBuiltinFields)).toEqual([
        expect.objectContaining({
          message: expect.stringMatching(/exact signed 64-bit integer/),
        }),
      ])
    }

    for (const badFloat of [
      'grade.score = nope',
      'grade.score = NaN',
      'grade.score = Infinity',
      'grade.score = 1e309',
      'grade.score IN (0.5, nope)',
    ]) {
      expect(() => parseQuery(badFloat, typedBuiltinFields)).toThrow(
        /finite number/
      )
      expect(validateQuery(badFloat, typedBuiltinFields)).toEqual([
        expect.objectContaining({
          message: expect.stringMatching(/finite number/),
        }),
      ])
    }
  })
})

describe('streamlined one-form-per-concept grammar', () => {
  it('rejects <> with a targeted inequality diagnostic while keeping !=', () => {
    const valid = expectCondition(
      parseQuery('statusCode != Error', contractFields)
    )
    expect(valid.query.operator.symbol).toBe('!=')

    for (const input of [
      'statusCode <> Error',
      'statusCode<>Error',
      'body = a<>b',
      '<>',
    ]) {
      expect(() => parseQuery(input, contractFields)).toThrow(
        'Use != for inequality'
      )
      const errors = validateQuery(input, contractFields)
      expect(errors).toEqual([
        {
          from: input.indexOf('<>'),
          to: input.indexOf('<>') + 2,
          message: 'Use != for inequality',
        },
      ])
    }

    // <> inside a quoted value remains ordinary literal text.
    expect(
      expectCondition(parseQuery('body = "a<>b"', contractFields)).query.value
    ).toBe('a<>b')
    expect(validateQuery('body = "a<>b"', contractFields)).toEqual([])
    expect(expectText(parseQuery('"a<>b"', contractFields)).query.value).toBe(
      'a<>b'
    )
    expect(validateQuery('"a<>b"', contractFields)).toEqual([])
  })

  it('keeps IS NULL / IS NOT NULL and rejects prefix EXISTS calls with a unified diagnostic', () => {
    const expectedMessage =
      'Use IS NOT NULL or IS NULL to check whether a field is present'

    for (const input of [
      'EXISTS(statusCode)',
      'EXISTS(user.id)',
      'exists(body)',
      'NOT EXISTS(statusCode)',
      'NOT EXISTS(user.id)',
      'not exists(body)',
      'EXISTS(resource.attributes["env"]::VARCHAR)',
      'EXISTS("body")',
      'EXISTS(body) AND statusCode = Error',
      'statusCode = Error AND EXISTS(user.id)',
    ]) {
      expect(() => parseQuery(input, contractFields, 'traces')).toThrow(
        expectedMessage
      )
      expect(validateQuery(input, contractFields, 'traces')).toEqual(
        expect.arrayContaining([
          expect.objectContaining({
            message: expectedMessage,
          }),
        ])
      )
    }

    // Non-keyword function-shaped snippets and plain English stay free text.
    for (const input of [
      'connect(127.0.0.1)',
      'not found',
      'not ready yet',
      'file exists',
      'record exists',
      'not file exists',
      'file exists now',
      'file already exists',
      'file does not exists',
      'file exists(x)',
      'file exists (x)',
      'not file exists (x)',
      'a b exists(x)',
      'exists',
    ]) {
      expect(expectText(parseQuery(input, contractFields)).query.value).toBe(
        input
      )
      expect(validateQuery(input, contractFields)).toEqual([])
    }

    expect(
      expectCondition(parseQuery('body = exists', contractFields)).query.value
    ).toBe('exists')
  })

  it('rejects LIKE and NOT LIKE with a targeted diagnostic while keeping plain English free text', () => {
    const expectedMessage = 'Use CONTAINS for substrings or REGEXP for patterns'

    for (const [input, token] of [
      ["body LIKE 'GET %'", 'LIKE'],
      ['body like "GET %"', 'like'],
      ["body NOT LIKE 'GET %'", 'NOT LIKE'],
      ['body not like "GET %"', 'not like'],
      ['span.attributes["k"] LIKE "%x%"', 'LIKE'],
      ["statusCode = Error AND body LIKE 'x'", 'LIKE'],
    ] as const) {
      expect(() => parseQuery(input, contractFields, 'traces')).toThrow(
        expectedMessage
      )
      const errors = validateQuery(input, contractFields, 'traces')
      expect(errors).toEqual([
        {
          from: input.indexOf(token),
          to: input.indexOf(token) + token.length,
          message: expectedMessage,
        },
      ])
    }

    expect(() => parseQuery("a = 1 AND body LIKE 'x'", contractFields)).toThrow(
      expectedMessage
    )
    expect(validateQuery("a = 1 AND body LIKE 'x'", contractFields)).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ message: expectedMessage }),
      ])
    )

    // The word "like" remains usable as a literal value or plain English free text.
    expect(
      expectCondition(parseQuery('body = like', contractFields)).query.value
    ).toBe('like')
    for (const input of [
      'like',
      'error looks like timeout',
      'this does not like spaces',
    ]) {
      expect(expectText(parseQuery(input, contractFields)).query.value).toBe(
        input
      )
      expect(validateQuery(input, contractFields)).toEqual([])
    }
  })

  it('rejects unary prefix NOT before structured groups, quoted text, and search calls while keeping plain English free text', () => {
    const expectedMessage =
      'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL'

    for (const input of [
      'NOT "healthcheck"',
      'not "healthcheck"',
      'NOT ("healthcheck")',
      'NOT (("healthcheck"))',
      'NOT (statusCode = Error)',
      'NOT (body = a OR body = b)',
      'NOT ("a" OR "b")',
      'NOT search("timeout")',
      "not search('x')",
      'NOT statusCode = Error',
      'statusCode = Error AND NOT "healthcheck"',
      'statusCode = Error AND NOT (body = a)',
      'service.name = api AND NOT (statusCode = Error)',
      'NOT (span.attributes["k"] = "v")',
    ]) {
      expect(() => parseQuery(input, contractFields, 'traces')).toThrow(
        expectedMessage
      )
      const errors = validateQuery(input, contractFields, 'traces')
      expect(errors).toEqual([
        expect.objectContaining({ message: expectedMessage }),
      ])
    }

    for (const input of [
      'NOT (span.attributes["k"])',
      'NOT (search("timeout"))',
      'NOT (EXISTS(user.id))',
      'NOT (body LIKE "x")',
      'NOT (body <> Error)',
      'NOT (NOT "healthcheck")',
    ]) {
      expect(() => parseQuery(input, contractFields, 'traces')).toThrow()
      expect(validateQuery(input, contractFields, 'traces')).toEqual(
        expect.arrayContaining([
          expect.objectContaining({ message: expectedMessage }),
        ])
      )
    }

    // Unstructured NOT (...) inside a structured query still reports an error.
    expect(() =>
      parseQuery('service.name = api AND NOT (yet)', contractFields)
    ).toThrow(/conditions take the form field operator value/)
    expect(
      validateQuery('service.name = api AND NOT (yet)', contractFields)
    ).toEqual([
      expect.objectContaining({
        message: expect.stringMatching(
          /conditions take the form field operator value/
        ),
      }),
    ])

    for (const input of [
      'not found',
      'not ready yet',
      'not',
      'not (yet)',
      'not (found)',
      'not (404) error',
      'not (yet) ready',
      'not ((yet))',
      'not (404 error)',
      'not (connect(127.0.0.1))',
      'not ("foo" "bar")',
      'not ()',
    ]) {
      expect(expectText(parseQuery(input, contractFields)).query.value).toBe(
        input
      )
      expect(validateQuery(input, contractFields)).toEqual([])
    }

    const withLimit = parseSearchRequest('not (yet) LIMIT 10', contractFields)
    expect(expectText(withLimit?.predicate).query.value).toBe('not (yet)')
    expect(withLimit?.limit).toBe(10)
    expect(validateQuery('not (yet) LIMIT 10', contractFields)).toEqual([])
  })

  it('analyzes deeply nested prefix NOT groups in linear time', () => {
    const depth = 500
    const deepFreeText = `${'NOT ('.repeat(depth)}yet${')'.repeat(depth)}`
    const deepStructured = `${'NOT ('.repeat(depth)}"a"${')'.repeat(depth)}`
    const expectedMessage =
      'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL'

    const freeTextStart = performance.now()
    expect(
      expectText(parseQuery(deepFreeText, contractFields)).query.value
    ).toBe(deepFreeText)
    expect(validateQuery(deepFreeText, contractFields)).toEqual([])
    expect(performance.now() - freeTextStart).toBeLessThan(50)

    const structuredStart = performance.now()
    expect(() => parseQuery(deepStructured, contractFields)).toThrow(
      expectedMessage
    )
    const errors = validateQuery(deepStructured, contractFields)
    expect(errors.length).toBe(depth)
    expect(errors[0]).toEqual({
      from: 0,
      to: deepStructured.length,
      message: expectedMessage,
    })
    expect(performance.now() - structuredStart).toBeLessThan(50)
  })

  it('allows unstructured free text starting with where and rejects leading WHERE on structured queries', () => {
    for (const input of [
      'where did connection fail',
      'where',
      'where (error) happened',
      'where "timeout" occurred',
      'WHERE NOT (yet)',
      'where not (found)',
      'where not ready',
      'where not found',
      'where file exists',
      'where NOT (yet) limit reached',
    ]) {
      expect(expectText(parseQuery(input, contractFields)).query.value).toBe(
        input
      )
      expect(validateQuery(input, contractFields)).toEqual([])
    }

    const withLimit = parseSearchRequest(
      'where did connection fail LIMIT 10',
      contractFields
    )
    expect(expectText(withLimit?.predicate).query.value).toBe(
      'where did connection fail'
    )
    expect(withLimit?.limit).toBe(10)
    expect(
      validateQuery('where did connection fail LIMIT 10', contractFields)
    ).toEqual([])

    const notWithLimit = parseSearchRequest(
      'where NOT (yet) LIMIT 10',
      contractFields
    )
    expect(expectText(notWithLimit?.predicate).query.value).toBe(
      'where NOT (yet)'
    )
    expect(notWithLimit?.limit).toBe(10)
    expect(validateQuery('where NOT (yet) LIMIT 10', contractFields)).toEqual(
      []
    )

    const whereField: FieldDefinition = {
      name: 'where',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'where'],
      operators: [
        OPERATORS.EQUALS,
        OPERATORS.NOT_EQUALS,
        OPERATORS.CONTAINS,
        OPERATORS.NOT_CONTAINS,
      ],
    }
    const whereAttrField: FieldDefinition = {
      name: 'where ["k"]',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'where ["k"]'],
      operators: [OPERATORS.EQUALS],
    }
    const whereRegionField: FieldDefinition = {
      name: 'where ["region"]',
      type: 'string',
      owner: 'span',
      path: ['attributes', 'where ["region"]'],
      operators: [OPERATORS.EQUALS],
    }
    expect(
      expectCondition(parseQuery('where = prod', [whereField])).query.value
    ).toBe('prod')
    expect(
      expectCondition(parseQuery('where = "us-east"', [whereField])).query.value
    ).toBe('us-east')
    expect(
      expectCondition(parseQuery('where != "us-east"', [whereField])).query
    ).toMatchObject({
      operator: { symbol: '!=' },
      value: 'us-east',
    })
    expect(
      expectCondition(parseQuery('where CONTAINS "east"', [whereField])).query
    ).toMatchObject({
      operator: { symbol: 'CONTAINS' },
      value: 'east',
    })
    const whereNotContains = expectCondition(
      parseQuery('where NOT CONTAINS "east"', [whereField])
    )
    expect(whereNotContains.query.operator.symbol).toBe('NOT CONTAINS')
    expect(whereNotContains.query.value).toBe('east')
    expect(validateQuery('where NOT CONTAINS "east"', [whereField])).toEqual([])
    expect(
      expectCondition(parseQuery('where IS NOT NULL', [whereField])).query
        .operator.symbol
    ).toBe('IS NOT NULL')
    expect(validateQuery('where IS NOT NULL', [whereField])).toEqual([])
    expect(
      expectText(parseQuery('where EXISTS', [whereField])).query.value
    ).toBe('where EXISTS')
    expect(validateQuery('where EXISTS', [whereField])).toEqual([])
    expect(() => parseQuery('where LIKE "x"', [whereField])).toThrow(
      'Use CONTAINS for substrings or REGEXP for patterns'
    )
    expect(validateQuery('where LIKE "x"', [whereField])).toEqual([
      {
        from: 6,
        to: 10,
        message: 'Use CONTAINS for substrings or REGEXP for patterns',
      },
    ])
    expect(
      expectCondition(parseQuery('where ["k"] = prod', [whereAttrField])).query
        .value
    ).toBe('prod')
    expect(validateQuery('where ["k"] = prod', [whereAttrField])).toEqual([])
    expect(
      expectCondition(
        parseQuery('where ["region"] = "us-east"', [whereRegionField])
      ).query.value
    ).toBe('us-east')
    expect(
      validateQuery('where ["region"] = "us-east"', [whereRegionField])
    ).toEqual([])
    expect(() => parseQuery('where ["k"] = prod', contractFields)).toThrow(
      'Unknown field: where ["k"]'
    )
    expect(() => parseQuery('where ["region"]', [whereRegionField])).toThrow(
      /Incomplete expression/
    )
    expect(
      expectCondition(parseQuery('body = where', contractFields)).query.value
    ).toBe('where')

    for (const input of [
      'WHERE statusCode = Error',
      'where body contains "disk" and statusCode = Error',
      'WHERE "checkout"',
      'WHERE "healthcheck"',
      'WHERE "checkout" AND statusCode = Error',
      'WHERE (body = a OR body = b)',
      '  WHERE statusCode = Error',
    ]) {
      expect(() => parseSearchRequest(input, contractFields)).toThrow(
        'Omit leading WHERE in search queries'
      )
      const trimmedOffset = input.length - input.trimStart().length
      expect(validateQuery(input, contractFields)).toEqual([
        {
          from: trimmedOffset,
          to: trimmedOffset + 5,
          message: 'Omit leading WHERE in search queries',
        },
      ])
    }

    expect(() =>
      parseSearchRequest('WHERE body NOT 5', contractFields)
    ).toThrow('Omit leading WHERE in search queries')
    expect(validateQuery('WHERE body NOT 5', contractFields)).toEqual([
      {
        from: 0,
        to: 5,
        message: 'Omit leading WHERE in search queries',
      },
      expect.objectContaining({
        message: expect.stringMatching(/Unexpected "5"/),
      }),
    ])

    for (const input of [
      'WHERE AND statusCode = Error',
      'WHERE OR statusCode = Error',
    ]) {
      expect(() => parseSearchRequest(input, contractFields)).toThrow(
        'Omit leading WHERE in search queries'
      )
      expect(validateQuery(input, contractFields)).toEqual(
        expect.arrayContaining([
          {
            from: 0,
            to: 5,
            message: 'Omit leading WHERE in search queries',
          },
        ])
      )
    }

    for (const [input, secondMessage] of [
      [
        'WHERE EXISTS(body)',
        'Use IS NOT NULL or IS NULL to check whether a field is present',
      ],
      [
        'WHERE EXISTS(user.id)',
        'Use IS NOT NULL or IS NULL to check whether a field is present',
      ],
      [
        'WHERE NOT EXISTS(body)',
        'Use IS NOT NULL or IS NULL to check whether a field is present',
      ],
      [
        'WHERE NOT EXISTS(user.id)',
        'Use IS NOT NULL or IS NULL to check whether a field is present',
      ],
      [
        'WHERE EXISTS(body) AND statusCode = Error',
        'Use IS NOT NULL or IS NULL to check whether a field is present',
      ],
      [
        'WHERE NOT body LIKE "x"',
        'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL',
      ],
      [
        'WHERE NOT (statusCode = Error)',
        'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL',
      ],
      [
        'WHERE NOT statusCode = Error',
        'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL',
      ],
      [
        'WHERE NOT "healthcheck"',
        'Negate conditions with !=, NOT CONTAINS, NOT REGEXP, NOT IN, or IS NULL',
      ],
    ] as const) {
      expect(() => parseSearchRequest(input, contractFields)).toThrow(
        'Omit leading WHERE in search queries'
      )
      expect(validateQuery(input, contractFields)).toEqual([
        {
          from: 0,
          to: 5,
          message: 'Omit leading WHERE in search queries',
        },
        expect.objectContaining({
          message: secondMessage,
        }),
      ])
    }

    expect(() =>
      parseSearchRequest('WHERE statusCode = Error LIMIT 5', contractFields)
    ).toThrow('Omit leading WHERE in search queries')
  })

  it('rejects search("...") and supports direct quoted strings standalone and inside AND/OR/groups', () => {
    const expectedMessage =
      'Use a quoted string "..." directly instead of search("...")'

    for (const input of [
      'search("checkout")',
      "search('checkout')",
      'SEARCH("checkout")',
      'search("checkout") AND statusCode = Error',
    ]) {
      expect(() => parseQuery(input, contractFields)).toThrow(expectedMessage)
      expect(validateQuery(input, contractFields)).toEqual([
        expect.objectContaining({
          from: 0,
          message: expectedMessage,
        }),
      ])
    }

    expect(() =>
      parseQuery('a = 1 AND search("timeout")', contractFields)
    ).toThrow(expectedMessage)
    expect(
      validateQuery('a = 1 AND search("timeout")', contractFields)
    ).toEqual(
      expect.arrayContaining([
        expect.objectContaining({ message: expectedMessage }),
      ])
    )

    expect(
      expectText(parseQuery('"checkout service"', contractFields)).query.value
    ).toBe('checkout service')
    expect(
      expectText(parseQuery("'disk full'", contractFields)).query.value
    ).toBe('disk full')
    expect(
      expectText(parseQuery('("checkout service")', contractFields)).query.value
    ).toBe('checkout service')
    expect(validateQuery('"checkout service"', contractFields)).toEqual([])

    const withLimit = parseSearchRequest('"checkout" limit 50', contractFields)
    expect(expectText(withLimit?.predicate).query.value).toBe('checkout')
    expect(withLimit?.limit).toBe(50)
    expect(validateQuery('"checkout" limit 50', contractFields)).toEqual([])

    const combined = expectGroup(
      parseQuery('"checkout" and statusCode = Error', contractFields)
    )
    expect(combined.group.operator).toBe('AND')
    expect(expectText(combined.group.children[0]).query.value).toBe('checkout')
    expect(expectCondition(combined.group.children[1]).query.value).toBe(
      'Error'
    )
    expect(
      validateQuery('"checkout" and statusCode = Error', contractFields)
    ).toEqual([])

    const grouped = expectGroup(
      parseQuery(
        '("timeout" or "deadline") and duration > 100ms',
        durationFields
      )
    )
    expect(grouped.group.operator).toBe('AND')
    const orGroup = expectGroup(grouped.group.children[0])
    expect(orGroup.group.operator).toBe('OR')
    expect(expectText(orGroup.group.children[0]).query.value).toBe('timeout')
    expect(expectText(orGroup.group.children[1]).query.value).toBe('deadline')
    expect(expectCondition(grouped.group.children[1]).query.value).toBe(
      '100000000'
    )

    // Unstructured snippets containing quotes or mid-phrase calls remain plain free-text search.
    for (const input of [
      'error: "timeout"',
      '"foo" "bar"',
      'search failed',
      'log search(timeout)',
      'log search("timeout")',
    ]) {
      expect(expectText(parseQuery(input, contractFields)).query.value).toBe(
        input
      )
      expect(validateQuery(input, contractFields)).toEqual([])
    }
  })
})
