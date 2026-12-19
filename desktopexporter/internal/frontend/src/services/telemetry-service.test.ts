import { afterEach, describe, expect, it, vi } from 'vitest'
import {
  telemetryAPI,
  isAbortError,
  RequestAbortedError,
} from './telemetry-service'
import { SPAN_FIELDS } from '@/constants/fields'
import { OPERATORS, type FieldDefinition, type QueryNode } from '@/search/model'
import { parseDuration } from '@/utils/time'
import { parseQuery } from '@/components/shared/Search/queryParser'
import {
  stubRpcResponse,
  stubRpcResult,
} from '@/test/fixtures/telemetry-service-fixtures'
import { arrowResponse } from '@/test/fixtures/arrow-fixtures'
import {
  evalAttributeDefinitionsTable,
  evalCaseDetailTable,
  evalRunSummariesTable,
  evalRunViewTable,
  evalStepDetailTable,
  evalStepErrorFacetsTable,
} from '@/test/fixtures/eval-arrow-fixtures'

function captureRequest() {
  const fetchMock = vi
    .fn()
    .mockImplementation(async (_url, init: RequestInit) => {
      const request = JSON.parse(String(init.body)) as { id: number }
      return {
        ok: true,
        json: async () => ({ jsonrpc: '2.0', id: request.id, result: [] }),
      }
    })
  vi.stubGlobal('fetch', fetchMock)
  return () => {
    const [url, init] = fetchMock.mock.calls[0]
    const body = JSON.parse(init.body)
    // The parameter contract is shared; Arrow addresses the method in the URL.
    return url.startsWith('/api/data/')
      ? { method: url.slice('/api/data/'.length), params: body }
      : body
  }
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function stubJsonResponse(payload: unknown, status = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn(async () => ({
      ok: status >= 200 && status < 300,
      status,
      json: async () => payload,
      text: async () =>
        typeof payload === 'string' ? payload : JSON.stringify(payload),
    }))
  )
}

describe('file-import endpoint discovery', () => {
  it('reads the configured OTLP port through /api/import-config', async () => {
    stubJsonResponse({ otlpHttpPort: 54318, otlpGrpcPort: 54317 })
    expect(await telemetryAPI.getImportConfig()).toEqual({
      otlpHttpPort: 54318,
      otlpGrpcPort: 54317,
    })
    expect(fetch).toHaveBeenCalledWith(
      '/api/import-config',
      expect.objectContaining({ method: 'GET' })
    )
  })

  it.each([
    null,
    {},
    { otlpHttpPort: 0 },
    { otlpHttpPort: '4318' },
    { otlpHttpPort: 65536 },
  ])('rejects unusable endpoint config %j', async config => {
    stubJsonResponse(config)
    await expect(telemetryAPI.getImportConfig()).rejects.toThrow(
      'invalid OTLP HTTP port'
    )
  })

  it.each([0, '4317', 65536, null])(
    'rejects invalid gRPC port %j',
    async otlpGrpcPort => {
      stubJsonResponse({ otlpHttpPort: 4318, otlpGrpcPort })
      await expect(telemetryAPI.getImportConfig()).rejects.toThrow(
        'invalid OTLP gRPC port'
      )
    }
  )

  it('surfaces plain-text HTTP errors from /api/* routes', async () => {
    stubJsonResponse('OTLP HTTP import is not configured\n', 503)
    await expect(telemetryAPI.getImportConfig()).rejects.toThrow(
      'OTLP HTTP import is not configured'
    )
  })
})

describe('JSON-RPC response identity', () => {
  it('accepts a successful response with the numeric request ID', async () => {
    stubRpcResult('cleared')

    await expect(telemetryAPI.clearTraces()).resolves.toBe('cleared')
  })

  it('preserves an RPC error with the numeric request ID', async () => {
    stubRpcResponse({
      jsonrpc: '2.0',
      error: { code: -32009, message: 'Invalid request' },
    })

    await expect(telemetryAPI.clearTraces()).rejects.toMatchObject({
      name: 'JsonRpcError',
      code: -32009,
      message: 'Invalid request',
    })
  })

  it.each([
    ['missing', undefined],
    ['wrong', '1.0'],
    ['null', null],
  ])('rejects a %s JSON-RPC version', async (_case, jsonrpc) => {
    stubRpcResponse({ jsonrpc, result: 'cleared' })

    await expect(telemetryAPI.clearTraces()).rejects.toThrow(
      `Invalid JSON-RPC version: ${String(jsonrpc)}`
    )
  })

  it.each([
    ['missing', undefined],
    ['wrong numeric', -1],
    ['null', null],
    ['matching digits as a string', '0'],
  ])('rejects a %s response ID', async (_case, id) => {
    vi.spyOn(Math, 'random').mockReturnValue(0)
    stubRpcResponse({ jsonrpc: '2.0', id, result: 'cleared' })

    await expect(telemetryAPI.clearTraces()).rejects.toThrow(
      'JSON-RPC response ID does not match request ID'
    )
  })

  it('rejects an invalid ID before handling an RPC error', async () => {
    stubRpcResponse({
      jsonrpc: '2.0',
      id: null,
      error: { code: -32009, message: 'Invalid request' },
    })

    await expect(telemetryAPI.clearTraces()).rejects.toMatchObject({
      name: 'Error',
      message: 'JSON-RPC response ID does not match request ID',
    })
  })
})

describe('request cancellation', () => {
  it('reads ordered IDs and sends exact inclusive timestamp bounds', async () => {
    stubRpcResult(['b', 'a'])
    expect(
      await telemetryAPI.getMetricSeriesOrder(
        'metric',
        9007199254740993n,
        18446744073709551615n,
        ['a', 'b'],
        '',
        'desc'
      )
    ).toEqual(['b', 'a'])
    expect(fetch).toHaveBeenCalledWith(
      '/api/data/getMetricSeriesOrder',
      expect.objectContaining({
        body: JSON.stringify({
          metricRef: 'metric',
          startTime: '9007199254740993',
          endTime: '18446744073709551615',
          seriesRefs: ['a', 'b'],
          key: '',
          direction: 'desc',
        }),
      })
    )
  })

  it('cancels a database sort request', async () => {
    const fetch = vi
      .fn()
      .mockRejectedValue(new DOMException('aborted', 'AbortError'))
    vi.stubGlobal('fetch', fetch)
    const controller = new AbortController()
    await expect(
      telemetryAPI.getMetricSeriesOrder(
        'metric',
        null,
        null,
        ['series'],
        'key',
        'asc',
        controller.signal
      )
    ).rejects.toBeInstanceOf(RequestAbortedError)
    expect(fetch).toHaveBeenCalledWith(
      '/api/data/getMetricSeriesOrder',
      expect.objectContaining({ signal: controller.signal })
    )
  })
  it.each([
    [
      'getMetric',
      (signal: AbortSignal) => telemetryAPI.getMetric('metric', signal),
    ],
    [
      'getMetricSeries',
      (signal: AbortSignal) =>
        telemetryAPI.getMetricSeries(
          'metric',
          'series',
          null,
          null,
          false,
          signal
        ),
    ],
    [
      'getMetricView',
      (signal: AbortSignal) =>
        telemetryAPI.getMetricView(
          'metric',
          null,
          null,
          0,
          undefined,
          undefined,
          0,
          0,
          0,
          undefined,
          undefined,
          [],
          0,
          signal
        ),
    ],
    [
      'getMetricAggregateView',
      (signal: AbortSignal) =>
        telemetryAPI.getMetricAggregateView(
          'metric',
          null,
          null,
          1,
          [],
          [],
          0,
          0,
          undefined,
          undefined,
          undefined,
          signal
        ),
    ],
    [
      'getEvalAttributeDefinitions',
      (signal: AbortSignal) => telemetryAPI.getEvalAttributeDefinitions(signal),
    ],
    [
      'searchEvalRunSummaries',
      (signal: AbortSignal) => telemetryAPI.listEvalRuns({}, signal),
    ],
    [
      'getEvalRunView',
      (signal: AbortSignal) => telemetryAPI.getEvalRun('run-1', signal),
    ],
    [
      'getEvalCase',
      (signal: AbortSignal) =>
        telemetryAPI.getEvalCase(['run-1', 'run-2'], 'case-1', signal),
    ],
    [
      'getEvalStep',
      (signal: AbortSignal) =>
        telemetryAPI.getEvalStep('run-1', 'step-1', signal),
    ],
    [
      'getEvalDatasetOverview',
      (signal: AbortSignal) => telemetryAPI.getEvalDatasetOverview({}, signal),
    ],
    [
      'getEvalDatasetCaseOutcomes',
      (signal: AbortSignal) =>
        telemetryAPI.getEvalDatasetCaseOutcomes(
          { canonicalCaseKey: 'case-1' },
          signal
        ),
    ],
    [
      'getEvalStepErrorFacets',
      (signal: AbortSignal) =>
        telemetryAPI.getEvalStepErrorFacets({ runIDs: ['run-1'] }, signal),
    ],
  ] as const)('forwards cancellation through %s', async (method, invoke) => {
    const fetch = vi
      .fn()
      .mockRejectedValue(new DOMException('aborted', 'AbortError'))
    vi.stubGlobal('fetch', fetch)
    const controller = new AbortController()
    await expect(invoke(controller.signal)).rejects.toBeInstanceOf(
      RequestAbortedError
    )
    expect(fetch).toHaveBeenCalledWith(
      `/api/data/${method}`,
      expect.objectContaining({ signal: controller.signal })
    )
  })

  it('cancels an outstanding freshness statistics request through the transport', async () => {
    const fetch = vi.fn(
      (_url: string, options: RequestInit) =>
        new Promise<Response>((_resolve, reject) => {
          options.signal?.addEventListener('abort', () =>
            reject(new DOMException('aborted', 'AbortError'))
          )
        })
    )
    vi.stubGlobal('fetch', fetch)
    const controller = new AbortController()
    const pending = telemetryAPI.getStats(controller.signal)
    expect(fetch).toHaveBeenCalledWith(
      '/rpc',
      expect.objectContaining({ signal: controller.signal })
    )
    controller.abort()
    await expect(pending).rejects.toBeInstanceOf(RequestAbortedError)
  })

  it.each([
    [
      'GET /api/databases',
      '/api/databases',
      'GET',
      (signal: AbortSignal) => telemetryAPI.listDatabases(signal),
    ],
    [
      'PUT /api/databases/active',
      '/api/databases/active',
      'PUT',
      (signal: AbortSignal) => telemetryAPI.openDatabase('a.duckdb', signal),
    ],
    [
      'POST /api/databases',
      '/api/databases',
      'POST',
      (signal: AbortSignal) => telemetryAPI.newDatabase('fresh', signal),
    ],
    [
      'GET /api/settings',
      '/api/settings',
      'GET',
      (signal: AbortSignal) => telemetryAPI.getSettings(signal),
    ],
    [
      'PUT /api/settings',
      '/api/settings',
      'PUT',
      (signal: AbortSignal) =>
        telemetryAPI.updateSettings({ browserPort: 8080 }, signal),
    ],
  ] as const)(
    'forwards cancellation through %s',
    async (_label, url, method, invoke) => {
      const fetch = vi
        .fn()
        .mockRejectedValue(new DOMException('aborted', 'AbortError'))
      vi.stubGlobal('fetch', fetch)
      const controller = new AbortController()
      await expect(invoke(controller.signal)).rejects.toBeInstanceOf(
        RequestAbortedError
      )
      expect(fetch).toHaveBeenCalledWith(
        url,
        expect.objectContaining({ method, signal: controller.signal })
      )
    }
  )

  it('recognizes only service and platform abort errors', () => {
    expect(isAbortError(new RequestAbortedError())).toBe(true)
    expect(isAbortError(new DOMException('aborted', 'AbortError'))).toBe(true)
    expect(isAbortError(new DOMException('failed', 'NetworkError'))).toBe(false)
    expect(isAbortError(new Error('aborted'))).toBe(false)
  })

  it('keeps non-abort platform failures usable after classification', () => {
    const failure = new DOMException('connection lost', 'NetworkError')

    if (isAbortError(failure)) throw new Error('expected a non-abort failure')

    expect(failure.message).toBe('connection lost')
  })

  it('normalizes a platform abort without losing the request signal', async () => {
    const fetchMock = vi
      .fn()
      .mockRejectedValue(new DOMException('aborted', 'AbortError'))
    vi.stubGlobal('fetch', fetchMock)
    const controller = new AbortController()

    await expect(
      telemetryAPI.getTraceView('trace-1', undefined, controller.signal)
    ).rejects.toBeInstanceOf(RequestAbortedError)
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/data/getTraceView',
      expect.objectContaining({ signal: controller.signal })
    )
  })
})

describe('request parameters', () => {
  const named = [
    [
      'searchAttributeMatches',
      () => telemetryAPI.searchAttributeMatches('http'),
      { term: 'http' },
    ],
    [
      'searchTraceSummaries',
      () => telemetryAPI.searchTraceSummaries(2n, 5n),
      { startTime: '2', endTime: '5' },
    ],
    [
      'searchLogSummaries',
      () => telemetryAPI.searchLogSummaries(2n, 5n),
      { startTime: '2', endTime: '5' },
    ],
    [
      'searchMetricSummaries',
      () => telemetryAPI.searchMetricSummaries(2n, 5n),
      { startTime: '2', endTime: '5' },
    ],
    [
      'getTraceLogSummaries',
      () => telemetryAPI.getTraceLogSummaries('abc'),
      { traceId: 'abc' },
    ],
    [
      'deleteMetric',
      () => telemetryAPI.deleteMetric('s1'),
      { metricRef: 's1' },
    ],
    [
      'getEvalAttributeDefinitions',
      () => telemetryAPI.getEvalAttributeDefinitions(),
      {},
    ],
    [
      'searchEvalRunSummaries',
      () => telemetryAPI.listEvalRuns(),
      { startTime: null, endTime: null },
    ],
    [
      'searchEvalRunSummaries',
      () =>
        telemetryAPI.listEvalRuns({
          datasets: ['orca-bench-rca'],
          search: 'sonnet',
          limit: 10,
          sort: { field: 'started', direction: 'desc' },
        }),
      {
        startTime: null,
        endTime: null,
        query: {
          id: 'eval-search',
          type: 'text',
          query: { fieldOperator: 'CONTAINS', value: 'sonnet' },
        },
        datasets: ['orca-bench-rca'],
        limit: 10,
        sort: { field: 'started', direction: 'desc' },
      },
    ],
    [
      'getEvalRunView',
      () => telemetryAPI.getEvalRun('run-1'),
      { runID: 'run-1' },
    ],
    [
      'getEvalRunView',
      () =>
        telemetryAPI.getEvalRun('run-1', undefined, {
          id: 'q1',
          type: 'text',
          query: { operator: OPERATORS.CONTAINS, value: 'timeout' },
        }),
      {
        runID: 'run-1',
        query: {
          id: 'q1',
          type: 'text',
          query: { fieldOperator: 'CONTAINS', value: 'timeout' },
        },
      },
    ],
    [
      'getEvalCase',
      () => telemetryAPI.getEvalCase(['run-1', 'run-2'], 'case-1'),
      { runIDs: ['run-1', 'run-2'], caseID: 'case-1' },
    ],
    [
      'getEvalStep',
      () => telemetryAPI.getEvalStep('run-1', 'step-1'),
      { stepID: 'step-1', runID: 'run-1' },
    ],
    [
      'getEvalStep',
      () => telemetryAPI.getEvalStep(undefined, 'step-1'),
      { stepID: 'step-1' },
    ],
    [
      'getEvalDatasetOverview',
      () =>
        telemetryAPI.getEvalDatasetOverview({
          datasets: ['orca-bench-rca'],
          search: 'sonnet',
          minRuns: 2,
          caseLimit: 50,
          caseSort: { field: 'passPowK', direction: 'asc' },
        }),
      {
        startTime: null,
        endTime: null,
        query: {
          id: 'eval-search',
          type: 'text',
          query: { fieldOperator: 'CONTAINS', value: 'sonnet' },
        },
        datasets: ['orca-bench-rca'],
        minRuns: 2,
        caseLimit: 50,
        caseSort: { field: 'passPowK', direction: 'asc' },
      },
    ],
    [
      'getEvalDatasetCaseOutcomes',
      () =>
        telemetryAPI.getEvalDatasetCaseOutcomes({
          datasets: ['orca-bench-rca'],
          canonicalCaseKey: 'case-1',
          limit: 20,
        }),
      {
        startTime: null,
        endTime: null,
        datasets: ['orca-bench-rca'],
        canonicalCaseKey: 'case-1',
        limit: 20,
      },
    ],
    [
      'getEvalStepErrorFacets',
      () =>
        telemetryAPI.getEvalStepErrorFacets({
          runIDs: ['run-1'],
          datasets: ['orca-bench-rca'],
          limit: 15,
        }),
      {
        runIDs: ['run-1'],
        datasets: ['orca-bench-rca'],
        startTime: null,
        endTime: null,
        limit: 15,
      },
    ],
    [
      'addEvalTag',
      () =>
        telemetryAPI.addEvalTag({
          scopeKind: 'case',
          evaluation: 'orca-bench',
          scopeKey: 'case-1',
          tag: 'flaky',
        }),
      {
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'case-1',
        tag: 'flaky',
      },
    ],
    [
      'removeEvalTag',
      () =>
        telemetryAPI.removeEvalTag({
          scopeKind: 'experiment',
          evaluation: '',
          scopeKey: 'run-1',
          tag: 'baseline',
        }),
      {
        scopeKind: 'experiment',
        evaluation: '',
        scopeKey: 'run-1',
        tag: 'baseline',
      },
    ],
    [
      'setEvalNote',
      () =>
        telemetryAPI.setEvalNote({
          scopeKind: 'case',
          evaluation: 'orca-bench',
          scopeKey: 'case-1',
          note: 'Check tool retry timing',
        }),
      {
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'case-1',
        note: 'Check tool retry timing',
      },
    ],
    [
      'listEvalTags',
      () => telemetryAPI.listEvalTags('orca-bench'),
      { evaluation: 'orca-bench' },
    ],
    ['listEvalTags', () => telemetryAPI.listEvalTags(), {}],
    [
      'deleteEvalRun',
      () => telemetryAPI.deleteEvalRun('run-1'),
      { runID: 'run-1' },
    ],
  ] as const

  it.each(named)(
    '%s sends exactly its named parameters',
    async (method, invoke, expected) => {
      const sent = captureRequest()
      await invoke().catch(() => {})
      const request = sent()
      expect(request.method).toBe(method)
      expect(Array.isArray(request.params)).toBe(false)
      expect(request.params).toEqual(expected)
    }
  )

  it('getTraceView sends its traceId by name', async () => {
    const sent = captureRequest()
    await telemetryAPI.getTraceView('abc123').catch(() => {})
    expect(sent().params).toEqual({ traceId: 'abc123' })
  })

  it('omits query entirely when no query tree is supplied', async () => {
    const sent = captureRequest()
    await telemetryAPI.searchTraceSummaries(2n, 5n).catch(() => {})
    expect('query' in sent().params).toBe(false)
  })

  it('includes query when a query tree is supplied', async () => {
    const tree = {
      id: 'q1',
      type: 'text',
      query: {
        operator: OPERATORS.CONTAINS,
        value: 'checkout',
      },
    } satisfies QueryNode

    const sent = captureRequest()
    await telemetryAPI.searchTraceSummaries(2n, 5n, tree).catch(() => {})
    const params = sent().params
    expect(Object.keys(params).sort()).toEqual([
      'endTime',
      'query',
      'startTime',
    ])
    expect(params.query).toMatchObject({ id: 'q1', type: 'text' })
  })

  it('serializes an exact duration boundary query', async () => {
    const duration = parseDuration('9007199254740993ns')
    if (duration === null) throw new Error('Expected valid duration')
    const field = SPAN_FIELDS.find(field => field.name === 'duration')
    if (!field) throw new Error('Expected duration field')
    const tree = {
      id: 'duration-boundary',
      type: 'condition',
      query: {
        field,
        operator: OPERATORS.EQUALS,
        value: duration.toString(),
      },
    } satisfies QueryNode

    const sent = captureRequest()
    await telemetryAPI.searchTraceSummaries(2n, 5n, tree).catch(() => {})
    expect(sent().params.query).toEqual({
      id: 'duration-boundary',
      type: 'condition',
      query: {
        field: { owner: 'span', path: ['duration'], type: 'int64' },
        fieldOperator: '=',
        value: '9007199254740993',
      },
    })
  })

  it.each(['env', 'Env', 'ENV'])(
    'serializes the exact parsed attribute key %s',
    async name => {
      const fields: FieldDefinition[] = ['env', 'Env', 'ENV'].map(
        (fieldName, index) => ({
          name: fieldName,
          type: index === 0 ? 'string' : index === 1 ? 'boolean' : 'int64',
          path: ['attributes', fieldName],
          owner: index === 0 ? 'resource' : index === 1 ? 'span' : 'event',
          operators: [OPERATORS.EQUALS],
        })
      )
      const tree = parseQuery(`${name} = value`, fields)
      if (!tree) throw new Error('Expected an attribute query')
      const sent = captureRequest()

      await telemetryAPI.searchTraceSummaries(2n, 5n, tree).catch(() => {})

      expect(sent().params.query.query.field.path).toEqual(['attributes', name])
    }
  )

  it.each([
    ['log.attributes["same.key"]::BIGINT = 42', 'int64', '42'],
    ['log.attributes["same.key"]::VARCHAR = "42"', 'string', '42'],
  ])(
    'serializes the explicit stored kind from %s',
    async (text, type, value) => {
      const tree = parseQuery(text, [], 'logs')
      if (!tree) throw new Error('Expected an explicit attribute query')
      const sent = captureRequest()

      await telemetryAPI.searchLogSummaries(2n, 5n, tree).catch(() => {})

      expect(sent().params.query.query).toMatchObject({
        field: {
          type,
          owner: 'log',
          path: ['attributes', 'same.key'],
        },
        fieldOperator: '=',
        value,
      })
    }
  )

  it('includes a trace result limit without requiring a query tree', async () => {
    const sent = captureRequest()
    await telemetryAPI
      .searchTraceSummaries(2n, 5n, undefined, 250)
      .catch(() => {})
    expect(sent().params).toEqual({
      startTime: '2',
      endTime: '5',
      limit: 250,
    })
  })

  it.each([
    [
      'logs',
      () => telemetryAPI.searchLogSummaries(2n, 5n, undefined, 250),
      'searchLogSummaries',
    ],
    [
      'metrics',
      () => telemetryAPI.searchMetricSummaries(2n, 5n, undefined, 250),
      'searchMetricSummaries',
    ],
  ])(
    'includes a %s result limit without requiring a query tree',
    async (_signal, invoke, method) => {
      const sent = captureRequest()
      await invoke().catch(() => {})
      expect(sent()).toMatchObject({
        method,
        params: {
          startTime: '2',
          endTime: '5',
          limit: 250,
        },
      })
      expect('query' in sent().params).toBe(false)
    }
  )

  it.each([
    [
      'traces',
      () =>
        telemetryAPI.searchTraceSummaries(2n, 5n, undefined, 25, {
          field: 'duration',
          direction: 'desc',
        }),
      'searchTraceSummaries',
      'duration',
    ],
    [
      'logs',
      () =>
        telemetryAPI.searchLogSummaries(2n, 5n, undefined, 25, {
          field: 'severity',
          direction: 'asc',
        }),
      'searchLogSummaries',
      'severity',
    ],
    [
      'metrics',
      () =>
        telemetryAPI.searchMetricSummaries(2n, 5n, undefined, 25, {
          field: 'dataPointCount',
          direction: 'desc',
        }),
      'searchMetricSummaries',
      'dataPointCount',
    ],
  ])(
    'includes the selected %s sort with a result limit',
    async (_signal, invoke, method, field) => {
      const sent = captureRequest()
      await invoke().catch(() => {})
      expect(sent()).toMatchObject({
        method,
        params: {
          limit: 25,
          sort: { field, direction: field === 'severity' ? 'asc' : 'desc' },
        },
      })
    }
  )

  // These methods accept the ID list as positional params.
  it.each([
    [
      'deleteSpansByTraceID',
      () => telemetryAPI.deleteTraces(['a', 'b']),
      ['a', 'b'],
    ],
    [
      'deleteLogsByRefs',
      () => telemetryAPI.deleteLogsByRefs('log-1'),
      ['log-1'],
    ],
    [
      'deleteLogsByRefs',
      () => telemetryAPI.deleteLogsByRefs('log-1', 'log-2'),
      ['log-1', 'log-2'],
    ],
  ])(
    '%s stays positional, because its params are the ids',
    async (method, invoke, expected) => {
      const sent = captureRequest()
      await invoke().catch(() => {})
      const request = sent()
      expect(request.method).toBe(method)
      expect(request.params).toEqual(expected)
    }
  )

  it.each([
    [
      'getTraceAttributeDefinitions',
      () => telemetryAPI.getTraceAttributeDefinitions(),
    ],
    [
      'getLogAttributeDefinitions',
      () => telemetryAPI.getLogAttributeDefinitions(),
    ],
    [
      'getMetricAttributeDefinitions',
      () => telemetryAPI.getMetricAttributeDefinitions(),
    ],
    ['clearTraces', () => telemetryAPI.clearTraces()],
    ['clearLogs', () => telemetryAPI.clearLogs()],
    ['clearMetrics', () => telemetryAPI.clearMetrics()],
  ])('%s sends no arguments', async (method, invoke) => {
    const sent = captureRequest()
    await invoke().catch(() => {})
    const request = sent()
    expect(request.method).toBe(method)
    if (method.endsWith('AttributeDefinitions'))
      expect(request.params).toEqual({})
    else expect('params' in request).toBe(false)
  })

  it('sends managed database operations to /api/databases routes', async () => {
    const calls: Array<{ url: string; init: RequestInit }> = []
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit = {}) => {
        calls.push({ url, init })
        return {
          ok: true,
          status: 200,
          json: async () => ({ managed: true, active: 'a', databases: [] }),
        }
      })
    )

    await telemetryAPI.listDatabases()
    await telemetryAPI.openDatabase('incident.duckdb')
    await telemetryAPI.newDatabase('after-dinner')

    expect(calls[0]).toMatchObject({
      url: '/api/databases',
      init: { method: 'GET' },
    })
    expect(calls[1]).toMatchObject({
      url: '/api/databases/active',
      init: {
        method: 'PUT',
        body: JSON.stringify({ name: 'incident.duckdb' }),
      },
    })
    expect(calls[2]).toMatchObject({
      url: '/api/databases',
      init: {
        method: 'POST',
        body: JSON.stringify({ name: 'after-dinner' }),
      },
    })

    vi.stubGlobal(
      'fetch',
      vi.fn(async () => ({
        ok: true,
        status: 200,
        json: async () => ({ managed: 'yes', active: 42, databases: null }),
      }))
    )
    await expect(telemetryAPI.listDatabases()).rejects.toThrow(
      'The viewer returned an invalid databases payload'
    )
  })

  it.each([
    [
      'searchTraceSummaries',
      () => telemetryAPI.searchTraceSummaries(null, null),
    ],
    ['searchLogSummaries', () => telemetryAPI.searchLogSummaries(null, null)],
    [
      'searchMetricSummaries',
      () => telemetryAPI.searchMetricSummaries(null, null),
    ],
    ['getMetricView', () => telemetryAPI.getMetricView('metric-1', null, null)],
    [
      'getMetricAggregateView',
      () =>
        telemetryAPI.getMetricAggregateView(
          'metric-1',
          null,
          null,
          10,
          null,
          [],
          0
        ),
    ],
  ])('%s serializes unbounded bounds as null', async (method, invoke) => {
    const sent = captureRequest()
    await invoke().catch(() => {})
    expect(sent()).toMatchObject({
      method,
      params: { startTime: null, endTime: null },
    })
  })

  it.each([
    ['searchTraceSummaries', () => telemetryAPI.searchTraceSummaries(null, 5n)],
    ['searchLogSummaries', () => telemetryAPI.searchLogSummaries(null, 5n)],
    [
      'searchMetricSummaries',
      () => telemetryAPI.searchMetricSummaries(null, 5n),
    ],
    ['getMetricView', () => telemetryAPI.getMetricView('metric-1', null, 5n)],
    [
      'getMetricAggregateView',
      () =>
        telemetryAPI.getMetricAggregateView(
          'metric-1',
          null,
          5n,
          10,
          null,
          [],
          0
        ),
    ],
  ])(
    '%s preserves an independently unbounded start',
    async (method, invoke) => {
      const sent = captureRequest()
      await invoke().catch(() => {})
      expect(sent()).toMatchObject({
        method,
        params: { startTime: null, endTime: '5' },
      })
    }
  )

  it.each([
    ['searchTraceSummaries', () => telemetryAPI.searchTraceSummaries(2n, null)],
    ['searchLogSummaries', () => telemetryAPI.searchLogSummaries(2n, null)],
    [
      'searchMetricSummaries',
      () => telemetryAPI.searchMetricSummaries(2n, null),
    ],
    ['getMetricView', () => telemetryAPI.getMetricView('metric-1', 2n, null)],
    [
      'getMetricAggregateView',
      () =>
        telemetryAPI.getMetricAggregateView(
          'metric-1',
          2n,
          null,
          10,
          null,
          [],
          0
        ),
    ],
  ])('%s preserves an independently unbounded end', async (method, invoke) => {
    const sent = captureRequest()
    await invoke().catch(() => {})
    expect(sent()).toMatchObject({
      method,
      params: { startTime: '2', endTime: null },
    })
  })

  it('getMetricView sends the final named parameter contract exactly', async () => {
    const sent = captureRequest()
    await telemetryAPI
      .getMetricView(
        'metric-1',
        2n,
        5n,
        10,
        ['series-1'],
        [0.5],
        7,
        8,
        9,
        ['selected-1'],
        'America/New_York',
        ['datapoints-1'],
        3
      )
      .catch(() => {})
    expect(sent().params).toEqual({
      metricRef: 'metric-1',
      startTime: '2',
      endTime: '5',
      targetBuckets: 10,
      seriesRefs: ['series-1'],
      quantiles: [0.5],
      tzOffsetNs: 7,
      viewBuckets: 8,
      sparklineBuckets: 9,
      selectedSeriesRefs: ['selected-1'],
      tzName: 'America/New_York',
      datapointSeriesRefs: ['datapoints-1'],
      datapointSeriesLimit: 3,
    })
  })

  it('getMetric sends only the Metric reference', async () => {
    const sent = captureRequest()
    await telemetryAPI.getMetric('metric-1').catch(() => {})
    expect(sent()).toMatchObject({
      method: 'getMetric',
      params: { metricRef: 'metric-1' },
    })
  })

  it('getMetricSeries sends references and nullable unsigned nanosecond bounds', async () => {
    const sent = captureRequest()
    await telemetryAPI
      .getMetricSeries('metric-1', 'series-1', null, 18446744073709551615n)
      .catch(() => {})
    expect(sent()).toMatchObject({
      method: 'getMetricSeries',
      params: {
        metricRef: 'metric-1',
        seriesRef: 'series-1',
        startTime: null,
        endTime: '18446744073709551615',
      },
    })
  })

  it('preserves omitted, empty, and null series selections', async () => {
    const omitted = captureRequest()
    await telemetryAPI.getMetricView('metric-1', 2n, 5n).catch(() => {})
    expect('seriesRefs' in omitted().params).toBe(false)

    const empty = captureRequest()
    await telemetryAPI
      .getMetricView('metric-1', 2n, 5n, undefined, [])
      .catch(() => {})
    expect(empty().params.seriesRefs).toEqual([])

    const unfiltered = captureRequest()
    await telemetryAPI
      .getMetricAggregateView('metric-1', 2n, 5n, 10, null, [], 0)
      .catch(() => {})
    expect(unfiltered().params.seriesRefs).toBeNull()
  })

  it('getMetricAggregateView sends the final named parameter contract exactly', async () => {
    const sent = captureRequest()
    await telemetryAPI
      .getMetricAggregateView(
        'metric-1',
        2n,
        5n,
        10,
        ['series-1'],
        [0.95],
        7,
        8,
        ['selected-1'],
        'UTC'
      )
      .catch(() => {})
    expect(sent().params).toEqual({
      metricRef: 'metric-1',
      startTime: '2',
      endTime: '5',
      targetBuckets: 10,
      seriesRefs: ['series-1'],
      quantiles: [0.95],
      tzOffsetNs: 7,
      viewBuckets: 8,
      selectedSeriesRefs: ['selected-1'],
      tzName: 'UTC',
    })
  })

  it('serializes exact bigint bounds without converting them through number', async () => {
    const sent = captureRequest()
    await telemetryAPI
      .searchTraceSummaries(18_446_744_073_709_551_615n, 0n)
      .catch(() => {})

    expect(sent().params).toEqual({
      startTime: '18446744073709551615',
      endTime: '0',
    })
  })

  it('reads and updates /api/settings payloads and surfaces server errors', async () => {
    const snapshot = {
      effective: {
        host: 'localhost',
        httpPort: 4318,
        grpcPort: 4317,
        browserPort: 8000,
        openBrowser: true,
        dbMaxSize: '2GB',
        dbMaxMemory: '2GB',
        selfTelemetryEndpoint: '',
        blockedKeyPatterns: [],
        blockedValues: [],
      },
      saved: { browserPort: 8080 },
      defaults: {
        host: 'localhost',
        httpPort: 4318,
        grpcPort: 4317,
        browserPort: 8000,
        openBrowser: true,
        dbMaxSize: '2GB',
        dbMaxMemory: '2GB',
        selfTelemetryEndpoint: '',
        blockedKeyPatterns: [],
        blockedValues: [],
      },
      sources: {
        host: 'default',
        httpPort: 'default',
        grpcPort: 'default',
        browserPort: 'default',
        openBrowser: 'default',
        dbMaxSize: 'default',
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: 'default',
        blockedValues: 'default',
      },
      restartRequired: true,
      restartRequiredFields: ['browserPort'],
    }
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify(snapshot), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(snapshot), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )
      .mockResolvedValueOnce(
        new Response('invalid settings: ports must be distinct', {
          status: 400,
        })
      )
    vi.stubGlobal('fetch', fetchMock)

    const loaded = await telemetryAPI.getSettings()
    expect(loaded).toEqual(snapshot)
    expect(fetchMock).toHaveBeenNthCalledWith(
      1,
      '/api/settings',
      expect.objectContaining({ method: 'GET' })
    )

    const updated = await telemetryAPI.updateSettings({ browserPort: 8080 })
    expect(updated).toEqual(snapshot)
    expect(fetchMock).toHaveBeenNthCalledWith(
      2,
      '/api/settings',
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({ browserPort: 8080 }),
        headers: { 'Content-Type': 'application/json' },
      })
    )

    await expect(
      telemetryAPI.updateSettings({ httpPort: 4317 })
    ).rejects.toThrow('invalid settings: ports must be distinct')
  })

  it('rejects malformed /api/settings payloads at the boundary', async () => {
    const malformedSaved = {
      effective: {
        host: 'localhost',
        httpPort: 4318,
        grpcPort: 4317,
        browserPort: 8000,
        openBrowser: true,
        dbMaxSize: '2GB',
        dbMaxMemory: '2GB',
        selfTelemetryEndpoint: '',
        blockedKeyPatterns: [],
        blockedValues: [],
      },
      saved: { browserPort: '8080' },
      defaults: {
        host: 'localhost',
        httpPort: 4318,
        grpcPort: 4317,
        browserPort: 8000,
        openBrowser: true,
        dbMaxSize: '2GB',
        dbMaxMemory: '2GB',
        selfTelemetryEndpoint: '',
        blockedKeyPatterns: [],
        blockedValues: [],
      },
      sources: {
        host: 'default',
        httpPort: 'default',
        grpcPort: 'default',
        browserPort: 'default',
        openBrowser: 'default',
        dbMaxSize: 'default',
        dbMaxMemory: 'default',
        selfTelemetryEndpoint: 'default',
        blockedKeyPatterns: 'default',
        blockedValues: 'default',
      },
      restartRequired: false,
      restartRequiredFields: [],
    }
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        new Response(JSON.stringify({ resourceSpans: [] }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )
      .mockResolvedValueOnce(
        new Response(JSON.stringify(malformedSaved), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        })
      )
    vi.stubGlobal('fetch', fetchMock)

    await expect(telemetryAPI.getSettings()).rejects.toThrow(
      'The viewer returned an invalid settings payload'
    )
    await expect(
      telemetryAPI.updateSettings({ browserPort: 8080 })
    ).rejects.toThrow('The viewer returned an invalid settings payload')
  })
})

describe('evals Arrow IPC and JSON-RPC endpoints', () => {
  it('routes read methods through /api/data/{method} and decodes Arrow IPC frames', async () => {
    const summaryTable = evalRunSummariesTable([
      {
        id: '11111111-1111-1111-1111-111111111111',
        evaluation: 'orca-bench-rca',
        name: 'sonnet',
        source: 'harbor',
        observedTimestamp: 1_700_000_000n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 1,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        toolCallCount: 1,
        hasToolError: false,
      },
    ])
    const viewTable = evalRunViewTable({
      run: {
        id: '11111111-1111-1111-1111-111111111111',
        evaluation: 'orca-bench-rca',
        name: 'sonnet',
        source: 'harbor',
        observedTimestamp: 1_700_000_000n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 1,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        toolCallCount: 1,
        hasToolError: false,
      },
      comparableRunIDs: [],
      graders: ['reward'],
      cases: [
        {
          id: 'c1',
          name: 'case-1',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: 'r1',
          caseID: 'c1',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: 'g1',
          resultID: 'r1',
          caseID: 'c1',
          name: 'reward',
          score: 1,
          passed: true,
        },
      ],
      steps: [
        {
          id: 's1',
          resultID: 'r1',
          caseID: 'c1',
          ordinal: 0,
          kind: 'tool',
          name: 'search_traces',
          hasError: false,
          toolCallCount: 1,
        },
      ],
    })
    const caseTable = evalCaseDetailTable({
      case: {
        id: 'c1',
        name: 'case-1',
        input: { kind: 'string', value: 'investigate 500s' },
        target: { kind: 'string', value: 'db pool' },
      },
      runs: [
        {
          runID: '11111111-1111-1111-1111-111111111111',
          evaluation: 'orca-bench-rca',
          name: 'sonnet',
          source: 'harbor',
          observedTimestamp: 1_700_000_000n,
          caseFound: true,
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          runID: '11111111-1111-1111-1111-111111111111',
          id: 'r1',
          caseID: 'c1',
          hasError: false,
          output: { kind: 'string', value: 'db pool' },
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [
        {
          runID: '11111111-1111-1111-1111-111111111111',
          id: 'g1',
          resultID: 'r1',
          caseID: 'c1',
          name: 'reward',
          passed: true,
          score: 1,
          explanation: 'exact match',
        },
      ],
      steps: [],
    })
    const stepTable = evalStepDetailTable({
      id: 's1',
      runID: '11111111-1111-1111-1111-111111111111',
      caseID: 'c1',
      resultID: 'r1',
      kind: 'tool',
      name: 'search_traces',
      hasError: false,
      input: { kind: 'string', value: 'service=checkout' },
      output: { kind: 'string', value: '2 spans' },
    })
    const defsTable = evalAttributeDefinitionsTable()

    const fetchMock = vi.fn(async (url: string) => {
      switch (url) {
        case '/api/data/getEvalAttributeDefinitions':
          return arrowResponse(defsTable)
        case '/api/data/searchEvalRunSummaries':
          return arrowResponse(summaryTable)
        case '/api/data/getEvalRunView':
          return arrowResponse(viewTable)
        case '/api/data/getEvalCase':
          return arrowResponse(caseTable)
        case '/api/data/getEvalStep':
          return arrowResponse(stepTable)
        default:
          throw new Error(`Unexpected URL ${url}`)
      }
    })
    vi.stubGlobal('fetch', fetchMock)

    const defs = await telemetryAPI.getEvalAttributeDefinitions()
    expect(defs).toHaveLength(2)

    const runs = await telemetryAPI.listEvalRuns()
    expect(runs).toHaveLength(1)
    expect(runs[0]!.dataset).toBe('orca-bench-rca')

    const runView = await telemetryAPI.getEvalRun(
      '11111111-1111-1111-1111-111111111111'
    )
    expect(runView.cases[0]!.results[0]!.steps[0]!.name).toBe('search_traces')

    const caseDetail = await telemetryAPI.getEvalCase(
      ['11111111-1111-1111-1111-111111111111'],
      'c1'
    )
    expect(
      caseDetail.casesByRunID.get('11111111-1111-1111-1111-111111111111')!
        .results[0]!.grades[0]!.explanation
    ).toBe('exact match')

    const stepDetail = await telemetryAPI.getEvalStep(
      '11111111-1111-1111-1111-111111111111',
      's1'
    )
    expect(stepDetail.step.input).toEqual({
      kind: 'string',
      value: 'service=checkout',
    })

    const facetsTable = evalStepErrorFacetsTable({
      toolFacets: [
        {
          kind: 'tool',
          name: 'search_traces',
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
        },
      ],
      errorPatterns: [
        {
          patternKey: 'timeout after <n>ms',
          displayPattern: 'timeout after <n>ms',
          sampleMessage: 'timeout after 200ms',
        },
      ],
      matches: [
        {
          runID: '11111111-1111-1111-1111-111111111111',
          caseID: 'c1',
          resultID: 'r1',
          stepKind: 'tool',
          stepName: 'search_traces',
          patternKey: 'timeout after <n>ms',
          firstStepID: 's1',
          firstStepOrder: 1,
        },
      ],
    })
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string) => {
        if (url === '/api/data/getEvalStepErrorFacets') {
          return arrowResponse(facetsTable)
        }
        throw new Error(`Unexpected URL ${url}`)
      })
    )
    const facets = await telemetryAPI.getEvalStepErrorFacets({
      runIDs: ['11111111-1111-1111-1111-111111111111'],
    })
    expect(facets.toolFacets[0]?.name).toBe('search_traces')
    expect(facets.errorPatterns[0]?.patternKey).toBe('timeout after <n>ms')
    expect(facets.matches[0]?.firstStepID).toBe('s1')

    for (const [url] of fetchMock.mock.calls) {
      expect(url).toMatch(/^\/api\/data\//)
    }
  })

  it('routes deleteEvalRun and clearEvals through /rpc and rejects invalid delete replies', async () => {
    stubRpcResult({ deleted: true })
    expect(await telemetryAPI.deleteEvalRun('run-1')).toBe(true)

    stubRpcResult('Evals cleared successfully')
    expect(await telemetryAPI.clearEvals()).toBe('Evals cleared successfully')

    stubRpcResult({ wrong: true })
    await expect(telemetryAPI.deleteEvalRun('run-1')).rejects.toThrow(
      'The viewer returned an invalid evaluation delete payload'
    )
  })

  it('routes eval annotation RPCs through /rpc and rejects invalid payloads', async () => {
    stubRpcResult({
      scopeKind: 'case',
      evaluation: 'orca-bench',
      scopeKey: 'case-1',
      tag: 'flaky',
      tags: ['flaky'],
      updatedAt: 1700000000,
    })
    await expect(
      telemetryAPI.addEvalTag({
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'case-1',
        tag: 'flaky',
      })
    ).resolves.toMatchObject({ tags: ['flaky'] })

    stubRpcResult({
      scopeKind: 'case',
      evaluation: 'orca-bench',
      scopeKey: 'case-1',
      tags: [],
      updatedAt: 1700000001,
    })
    await expect(
      telemetryAPI.removeEvalTag({
        scopeKind: 'case',
        evaluation: 'orca-bench',
        scopeKey: 'case-1',
        tag: 'flaky',
      })
    ).resolves.toMatchObject({ tags: [] })

    stubRpcResult({
      scopeKind: 'experiment',
      evaluation: '',
      scopeKey: 'run-1',
      note: 'Triage note',
      updatedAt: 1700000002,
    })
    await expect(
      telemetryAPI.setEvalNote({
        scopeKind: 'experiment',
        evaluation: '',
        scopeKey: 'run-1',
        note: 'Triage note',
      })
    ).resolves.toMatchObject({ note: 'Triage note' })

    stubRpcResult({
      tags: [
        {
          tag: 'flaky',
          scopeKind: 'case',
          count: 3,
          lastUsedAt: 1700000003,
        },
      ],
    })
    await expect(telemetryAPI.listEvalTags('orca-bench')).resolves.toEqual({
      tags: [
        {
          tag: 'flaky',
          scopeKind: 'case',
          count: 3,
          lastUsedAt: 1700000003,
        },
      ],
    })

    stubRpcResult({ tags: 'invalid' })
    await expect(telemetryAPI.listEvalTags()).rejects.toThrow(
      'The viewer returned an invalid evaluation tag list payload'
    )
  })

  it('decodes optional evals summary counts from getStats and omits evals when absent', async () => {
    const baseWireStats = {
      storage: { sizeBytes: 1024, maxSizeBytes: 2_000_000_000 },
      traces: {
        traceCount: 4,
        spanCount: 12,
        serviceCount: 2,
        errorCount: 1,
        lastReceived: '1700000000000000000',
      },
      logs: {
        logCount: 9,
        errorCount: 0,
        lastReceived: null,
      },
      metrics: {
        metricCount: 3,
        dataPointCount: 18,
        lastReceived: '1700000000000000000',
      },
      rejections: [],
    }

    stubRpcResult({
      ...baseWireStats,
      evals: {
        runCount: 7,
        caseCount: 42,
        resultCount: 84,
        errorCount: 3,
        lastReceived: '1700000500000000000',
      },
    })
    const withEvals = await telemetryAPI.getStats()
    expect(withEvals.evals).toEqual({
      runCount: 7,
      caseCount: 42,
      resultCount: 84,
      errorCount: 3,
      lastReceived: 1_700_000_500_000_000_000n,
    })

    stubRpcResult(baseWireStats)
    const withoutEvals = await telemetryAPI.getStats()
    expect(withoutEvals.evals).toBeUndefined()
  })

  it('calls getLogsOverview with named options and rejects invalid decimal nanosecond payloads', async () => {
    const valid = {
      startTime: '1700000000000000000',
      endTime: '1700000060000000000',
      bucketWidthNs: '1000000000',
      buckets: [
        {
          bucketStart: '1700000000000000000',
          serviceIdentity: 'a'.repeat(64),
          serviceName: 'api',
          serviceNamespace: 'prod',
          severityCategory: 'ERROR',
          logCount: 4,
          errorCount: 4,
        },
      ],
    }
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ jsonrpc: '2.0', id: 1, result: valid }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      })
    )
    vi.stubGlobal('fetch', fetchMock)
    const originalRandom = Math.random
    Math.random = () => 0.000001
    try {
      const result = await telemetryAPI.getLogsOverview({
        startTime: '1700000000000000000',
        endTime: null,
        targetBuckets: 48,
        query: {
          id: 'q1',
          type: 'text',
          query: {
            operator: { label: 'contains', symbol: 'CONTAINS' },
            value: 'boom',
          },
        },
      })
      expect(result).toEqual(valid)
      const body = JSON.parse(String(fetchMock.mock.calls[0]?.[1]?.body))
      expect(body.method).toBe('getLogsOverview')
      expect(body.params).toEqual({
        options: {
          startTime: '1700000000000000000',
          endTime: null,
          targetBuckets: 48,
          query: {
            id: 'q1',
            type: 'text',
            query: { fieldOperator: 'CONTAINS', value: 'boom' },
          },
        },
      })
    } finally {
      Math.random = originalRandom
    }

    const invalidPayloads = [
      { ...valid, startTime: 1700000000000000000 },
      { ...valid, startTime: '-1' },
      { ...valid, endTime: '1.5' },
      { ...valid, bucketWidthNs: '1e9' },
      { ...valid, buckets: 'nope' },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0], bucketStart: '' }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0], bucketStart: '123abc' }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0], severityCategory: 'OTHER' }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0], logCount: -1 }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0], errorCount: 1.2 }],
      },
    ]
    for (const payload of invalidPayloads) {
      stubRpcResult(payload)
      await expect(telemetryAPI.getLogsOverview()).rejects.toThrow(
        'The viewer returned an invalid logs overview payload'
      )
    }
  })
})

describe('telemetryAPI.getTracesOverview', () => {
  it('sends converted query options and returns validated buckets', async () => {
    const response = {
      startTime: '1700000000000000000',
      endTime: '1700000060000000000',
      bucketWidthNs: '1000000000',
      yMinNs: '0',
      yMaxNs: '30000000',
      buckets: [
        {
          bucketStart: '1700000000000000000',
          serviceIdentity: 'svc-api',
          serviceName: 'api',
          serviceNamespace: 'prod',
          traceCount: 2,
          errorCount: 1,
          medianDurationNs: '20000000',
          maxDurationNs: '30000000',
        },
      ],
    }
    const fetchMock = vi.fn().mockImplementation(async (_url, init) => {
      const request = JSON.parse(String(init.body)) as { id: number }
      return {
        ok: true,
        json: async () => ({
          jsonrpc: '2.0',
          id: request.id,
          result: response,
        }),
      }
    })
    vi.stubGlobal('fetch', fetchMock)

    const query = parseQuery('statusCode = "Error"', SPAN_FIELDS)
    const result = await telemetryAPI.getTracesOverview({
      startTime: '1700000000000000000',
      endTime: '1700000060000000000',
      targetBuckets: 48,
      query,
    })

    expect(result).toEqual(response)
    const sent = JSON.parse(String(fetchMock.mock.calls[0]![1].body))
    expect(sent.method).toBe('getTracesOverview')
    expect(sent.params.options.targetBuckets).toBe(48)
    expect(sent.params.options.query.type).toBe('condition')
  })

  it('rejects malformed traces overview payloads', async () => {
    stubRpcResult({
      startTime: null,
      endTime: null,
      bucketWidthNs: null,
      yMinNs: null,
      yMaxNs: null,
      buckets: [{ bucketStart: 123 }],
    })
    await expect(telemetryAPI.getTracesOverview()).rejects.toThrow(
      'invalid traces overview payload'
    )
  })

  it('validates decimal nanosecond strings and bucket fields in getMetricsOverview', async () => {
    const valid = {
      startTime: '1700000000000000000',
      endTime: '1700000005000000000',
      bucketWidthNs: '1000000000',
      buckets: [
        {
          bucketStart: '1700000000000000000',
          serviceIdentity: 'svc-1',
          serviceName: 'api',
          serviceNamespace: 'prod',
          metricCount: 2,
          datapointCount: 7,
        },
      ],
    }
    stubRpcResult(valid)
    await expect(
      telemetryAPI.getMetricsOverview({
        startTime: '1700000000000000000',
        endTime: '1700000005000000000',
        targetBuckets: 48,
        query: {
          id: 'q1',
          type: 'text',
          query: { operator: OPERATORS.CONTAINS, value: 'http' },
        },
      })
    ).resolves.toEqual(valid)

    const [, init] = vi.mocked(fetch).mock.calls[0]!
    expect(JSON.parse(String(init?.body))).toMatchObject({
      method: 'getMetricsOverview',
      params: {
        options: {
          startTime: '1700000000000000000',
          endTime: '1700000005000000000',
          targetBuckets: 48,
          query: {
            id: 'q1',
            type: 'text',
            query: { fieldOperator: 'CONTAINS', value: 'http' },
          },
        },
      },
    })

    for (const invalid of [
      { ...valid, startTime: '1700000000000000000.5' },
      { ...valid, endTime: '-1' },
      { ...valid, bucketWidthNs: '1e9' },
      { ...valid, startTime: '' },
      { ...valid, startTime: 1700000000000000000 },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0]!, bucketStart: '1700.0' }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0]!, bucketStart: null }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0]!, metricCount: -1 }],
      },
      {
        ...valid,
        buckets: [{ ...valid.buckets[0]!, datapointCount: 1.5 }],
      },
      { ...valid, buckets: 'not-an-array' },
      null,
    ]) {
      stubRpcResult(invalid)
      await expect(telemetryAPI.getMetricsOverview()).rejects.toThrow(
        'The viewer returned an invalid metrics overview payload'
      )
    }
  })
})
