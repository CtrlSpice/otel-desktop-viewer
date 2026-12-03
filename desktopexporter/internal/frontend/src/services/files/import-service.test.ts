import { afterEach, describe, expect, it, vi } from 'vitest'
import { createFileImporter, importOTLPFile } from './import-service'
import { telemetryAPI } from '../telemetry-service'
import { OTLP_REQUEST_BYTES } from './otlp-file'

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

function receiver(
  reply: (
    url: RequestInfo | URL,
    init?: RequestInit
  ) => Promise<Response> = async () => new Response('{}')
) {
  vi.spyOn(telemetryAPI, 'getImportConfig').mockResolvedValue({
    otlpHttpPort: 54318,
  })
  const send = vi.fn(reply)
  vi.stubGlobal('fetch', send)
  return send
}

describe('OTLP file sender', () => {
  it('handles non-OTLP eval files according to the build mode', async () => {
    const send = receiver(
      async () =>
        new Response(
          JSON.stringify({
            format: 'promptfoo_json',
            experiments: 1,
            writtenRecords: 1,
            writtenResults: 0,
            skippedUnchanged: 0,
            rejectedResults: 0,
          })
        )
    )
    const failure = vi.fn()
    const evalsDone = vi.fn()
    const importer = createFileImporter(
      'http://viewer.example/',
      failure,
      evalsDone
    )
    await importer.enqueue([
      new File(
        ['{"evalId":"run","config":{},"results":{"version":3,"results":[]}}'],
        'eval.json'
      ),
    ])
    expect(telemetryAPI.getImportConfig).not.toHaveBeenCalled()
    if (!__EVALS_BUILT__) {
      expect(importer.enqueueFolders).toBeUndefined()
      expect(send).not.toHaveBeenCalled()
      expect(evalsDone).not.toHaveBeenCalled()
      expect(failure).toHaveBeenCalledWith(
        expect.objectContaining({ fileName: 'eval.json' })
      )
    } else {
      expect(send).toHaveBeenCalledOnce()
      expect(String(send.mock.calls[0]?.[0])).toBe(
        'http://viewer.example/api/evals/import?name=eval.json'
      )
      expect(failure).not.toHaveBeenCalled()
      expect(evalsDone).toHaveBeenCalledOnce()
    }
  })

  it.runIf(__EVALS_BUILT__)(
    'routes binary .eval, .parquet, JSON arrays, and Harbor folders to /api/evals/import',
    async () => {
      const send = receiver(
        async () =>
          new Response(
            JSON.stringify({
              format: 'inspect_archive',
              experiments: 1,
              writtenRecords: 1,
              writtenResults: 2,
              skippedUnchanged: 0,
              rejectedResults: 0,
            })
          )
      )
      const failure = vi.fn()
      const evalsDone = vi.fn()
      const importer = createFileImporter(
        'http://localhost:8000',
        failure,
        evalsDone
      )

      await importer.enqueue([
        new File([new Uint8Array([0x50, 0x4b, 0x03, 0x04])], 'run.eval'),
        new File([new Uint8Array([0x50, 0x41, 0x52, 0x31])], 'rows.parquet'),
        new File(['[{"input":"2+2","output":"4","score":1}]'], 'tabular.json'),
      ])
      await importer.enqueueFolders?.([
        {
          name: 'harbor-job',
          files: [
            {
              relativePath: 'harbor-job/trial-1/result.json',
              file: new File(['{"task_name":"fix-bug"}'], 'result.json'),
            },
          ],
        },
      ])

      expect(telemetryAPI.getImportConfig).not.toHaveBeenCalled()
      expect(failure).not.toHaveBeenCalled()
      expect(evalsDone).toHaveBeenCalledTimes(4)
      expect(send.mock.calls.map(call => String(call[0]))).toEqual([
        'http://localhost:8000/api/evals/import?name=run.eval',
        'http://localhost:8000/api/evals/import?name=rows.parquet',
        'http://localhost:8000/api/evals/import?name=tabular.json',
        'http://localhost:8000/api/evals/import',
      ])
    }
  )

  it.runIf(__EVALS_BUILT__)(
    'rejects scalar or non-eval JSON arrays and malformed /api/evals/import responses',
    async () => {
      const send = receiver(async () => new Response('{}'))
      const failure = vi.fn()
      const evalsDone = vi.fn()
      const importer = createFileImporter(
        'http://localhost:8000',
        failure,
        evalsDone
      )

      await importer.enqueue([
        new File(['[1, 2, 3]'], 'numbers.json'),
        new File(['[{"id": 1, "username": "alice"}]'], 'users.json'),
        new File(['{"input":"2+2","output":"4"}'], 'valid-eval.json'),
      ])

      expect(send).toHaveBeenCalledOnce()
      expect(String(send.mock.calls[0]?.[0])).toBe(
        'http://localhost:8000/api/evals/import?name=valid-eval.json'
      )
      expect(evalsDone).not.toHaveBeenCalled()
      expect(failure).toHaveBeenCalledTimes(3)
      expect(failure.mock.calls[0]?.[0]).toEqual(
        expect.objectContaining({
          fileName: 'numbers.json',
          reason: 'OTLP input must contain JSON objects.',
        })
      )
      expect(failure.mock.calls[1]?.[0]).toEqual(
        expect.objectContaining({
          fileName: 'users.json',
          reason: 'OTLP input must contain JSON objects.',
        })
      )
      expect(failure.mock.calls[2]?.[0]).toEqual(
        expect.objectContaining({
          fileName: 'valid-eval.json',
          reason: 'Invalid Evals import response',
        })
      )
    }
  )

  it.runIf(__EVALS_BUILT__)(
    'surfaces partial row rejection issues returned from /api/evals/import',
    async () => {
      receiver(
        async () =>
          new Response(
            JSON.stringify({
              format: 'generic_jsonl',
              experiments: 1,
              writtenRecords: 1,
              writtenResults: 2,
              skippedUnchanged: 0,
              rejectedResults: 1,
              issues: ['Rejected 1 evaluation result rows'],
            })
          )
      )
      const failure = vi.fn()
      const importer = createFileImporter('http://localhost:8000', failure)
      await importer.enqueue([
        new File(['{"input":"q","output":"a"}\n'], 'stream.jsonl'),
      ])
      expect(failure).toHaveBeenCalledWith(
        expect.objectContaining({
          fileName: 'stream.jsonl',
          reason: 'Rejected 1 evaluation result rows',
        })
      )
    }
  )
  it('uses the configured port, viewer hostname and standard signal paths with unchanged values', async () => {
    const send = receiver()
    const file = new File(
      [
        '{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"doubleValue":-0}}]}]}],"resourceSpans":[{}],"resourceMetrics":[{}]}',
      ],
      'mixed.json'
    )
    expect(
      await importOTLPFile(
        file,
        'http://example.test:8000/logs?ignored=yes#x',
        new AbortController().signal
      )
    ).toEqual([])
    expect(send).toHaveBeenCalledTimes(3)
    expect(send.mock.calls.map(call => String(call[0]))).toEqual([
      'http://example.test:54318/v1/traces',
      'http://example.test:54318/v1/logs',
      'http://example.test:54318/v1/metrics',
    ])
    const init = send.mock.calls[1][1] as RequestInit
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(await (init.body as Blob).text()).toContain('"doubleValue":-0')
  })

  it('does not send earlier wrappers when the end of the file is malformed', async () => {
    const send = receiver()
    const file = new File(
      ['{"resourceLogs":[{}]}\n{"resourceSpans":'],
      'broken.jsonl'
    )
    await expect(
      importOTLPFile(
        file,
        'http://localhost:8000',
        new AbortController().signal
      )
    ).rejects.toThrow()
    expect(send).not.toHaveBeenCalled()
  })

  it('reports profiles as coming soon and unknown wrappers as invalid without sending either', async () => {
    const send = receiver()
    const file = new File(
      ['{"resourceProfiles":[{}],"garbage":[{}]}'],
      'other.json'
    )
    const issues = await importOTLPFile(
      file,
      'http://localhost:8000',
      new AbortController().signal
    )
    expect(issues).toEqual([
      expect.stringContaining('Profiles support coming soon'),
      expect.stringContaining('Invalid OTLP wrapper: garbage'),
    ])
    expect(send).not.toHaveBeenCalled()
    expect(telemetryAPI.getImportConfig).not.toHaveBeenCalled()
  })

  it('reports receiver rejection and partial success while continuing with other signals', async () => {
    const send = receiver()
    send.mockResolvedValueOnce(
      new Response('{"message":"Invalid trace ID"}', { status: 400 })
    )
    send.mockResolvedValueOnce(
      new Response(
        '{"partialSuccess":{"rejectedLogRecords":"1","errorMessage":"log rejected"}}'
      )
    )
    const issues = await importOTLPFile(
      new File(
        ['{"resourceSpans":[{}],"resourceLogs":[{}],"resourceMetrics":[{}]}'],
        'mixed.json'
      ),
      'http://localhost:8000',
      new AbortController().signal
    )
    expect(issues).toEqual(['traces: Invalid trace ID', 'logs: log rejected'])
    expect(send).toHaveBeenCalledTimes(3)
  })

  it.each([
    { status: 400, message: '' },
    { status: 500, message: '' },
    { status: 400, message: ' \t\n ' },
    { status: 500, message: ' \t\n ' },
  ])(
    'reports HTTP $status when its JSON error message is blank',
    async ({ status, message }) => {
      receiver(
        async () => new Response(JSON.stringify({ message }), { status })
      )
      const issues = await importOTLPFile(
        new File(['{"resourceSpans":[{}]}'], 'trace.json'),
        'http://localhost:8000',
        new AbortController().signal
      )
      expect(issues).toEqual([`traces: HTTP ${status}`])
    }
  )

  it('reports a blank-message HTTP failure through the file queue and continues to the next file', async () => {
    const send = receiver()
    send.mockResolvedValueOnce(
      new Response('{"code":13,"message":""}', { status: 500 })
    )
    const report = vi.fn()
    const importer = createFileImporter('http://localhost:8000', report)
    await importer.enqueue([
      new File(['{"resourceSpans":[{}]}'], 'failed.json'),
      new File(['{"resourceLogs":[{}]}'], 'next.json'),
    ])
    expect(send).toHaveBeenCalledTimes(2)
    expect(report).toHaveBeenCalledOnce()
    expect(report).toHaveBeenCalledWith(
      expect.objectContaining({
        fileName: 'failed.json',
        reason: 'traces: HTTP 500',
      })
    )
  })

  it('cancels an active multi-file import without blocking later imports', async () => {
    const send = receiver()
    let abortCount = 0
    send.mockImplementationOnce(
      async (_input, init) =>
        await new Promise((_resolve, reject) => {
          init?.signal?.addEventListener('abort', () => {
            abortCount += 1
            reject(new DOMException('Aborted', 'AbortError'))
          })
        })
    )
    const report = vi.fn()
    const importer = createFileImporter('http://localhost:8000', report)
    const firstBatch = importer.enqueue([
      new File(['{"resourceSpans":[{}]}'], 'first.json'),
      new File(['{"resourceSpans":[{}]}'], 'second.json'),
    ])
    await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1))
    importer.cancel()
    await firstBatch

    expect(abortCount).toBe(1)
    expect(send).toHaveBeenCalledTimes(1)
    expect(report).not.toHaveBeenCalled()

    await importer.enqueue([new File(['{"resourceSpans":[{}]}'], 'next.json')])
    expect(send).toHaveBeenCalledTimes(2)
  })

  it.each([
    'null',
    '42',
    '{"partialSuccess":42}',
    '{"partialSuccess":{"rejectedSpans":-1}}',
    '{"partialSuccess":{"rejectedSpans":9007199254740992}}',
    '{"partialSuccess":{"rejectedSpans":1.5}}',
    '{"partialSuccess":{"rejectedSpans":"1e3"}}',
    '{"partialSuccess":{"errorMessage":42}}',
  ])('reports malformed receiver responses: %s', async body => {
    receiver(async () => new Response(body))
    const issues = await importOTLPFile(
      new File(['{"resourceSpans":[{}]}'], 'trace.json'),
      'http://localhost:8000',
      new AbortController().signal
    )
    expect(issues[0]).toContain('Invalid OTLP')
  })

  it.each([
    [
      '{"partialSuccess":{"rejectedSpans":"9007199254740993"}}',
      ['traces: The receiver rejected 9007199254740993 records.'],
    ],
    ['{"partialSuccess":{"rejectedSpans":0,"rejectedLogRecords":-1}}', []],
    [
      '{"partialSuccess":{"rejectedSpans":null,"rejectedLogRecords":"2","rejectedDataPoints":false}}',
      ['traces: The receiver rejected 2 records.'],
    ],
    [
      '{"partialSuccess":{"rejectedSpans":"0002","errorMessage":""}}',
      ['traces: The receiver rejected 2 records.'],
    ],
  ])(
    'preserves exact rejected counts and nullish field precedence: %s',
    async (body, expected) => {
      receiver(async () => new Response(body))
      expect(
        await importOTLPFile(
          new File(['{"resourceSpans":[{}]}'], 'trace.json'),
          'http://localhost:8000',
          new AbortController().signal
        )
      ).toEqual(expected)
    }
  )

  it('sends large files in capped batches with only one request in flight', async () => {
    let release!: () => void
    const held = new Promise<Response>(resolve => {
      release = () => resolve(new Response('{}'))
    })
    const send = receiver()
    send.mockReturnValueOnce(held)
    const resource = `{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"${'x'.repeat(11 * 1024 * 1024)}"}}]}]}`
    const file = new File(
      [`{"resourceLogs":[${resource},${resource}]}`],
      'large.json'
    )
    const importing = importOTLPFile(
      file,
      'http://localhost:8000',
      new AbortController().signal
    )
    try {
      await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1))
      await new Promise(resolve => setTimeout(resolve, 0))
      expect(send).toHaveBeenCalledTimes(1)
    } finally {
      release()
    }
    expect(await importing).toEqual([])
    expect(send).toHaveBeenCalledTimes(2)
    for (const call of send.mock.calls) {
      const init = call[1] as RequestInit
      expect((init.body as Blob).size).toBeLessThanOrEqual(OTLP_REQUEST_BYTES)
    }
  }, 20000)

  it('serializes separate selections and continues after a broken file', async () => {
    let release!: () => void
    const held = new Promise<Response>(resolve => {
      release = () => resolve(new Response('{}'))
    })
    const send = receiver()
    send.mockReturnValueOnce(held)
    const report = vi.fn()
    const importer = createFileImporter('http://localhost:8000', report)
    const first = importer.enqueue([
      new File(['{"resourceSpans":[{}]}'], 'first.json'),
    ])
    const next = importer.enqueue([
      new File(['{'], 'broken.json'),
      new File(['{"resourceLogs":[{}]}'], 'last.json'),
    ])
    try {
      await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(1))
      expect(report).not.toHaveBeenCalled()
    } finally {
      release()
    }
    await Promise.all([first, next])
    expect(send).toHaveBeenCalledTimes(2)
    expect(report).toHaveBeenCalledOnce()
    expect(report.mock.calls[0][0].fileName).toBe('broken.json')
  })

  it('cancels an active send and skips queued files without reporting cancellation as a defect', async () => {
    const send = receiver()
    send.mockImplementation(
      (_url, init) =>
        new Promise((_resolve, reject) => {
          ;(init as RequestInit).signal?.addEventListener('abort', () =>
            reject(new DOMException('Aborted', 'AbortError'))
          )
        })
    )
    const report = vi.fn()
    const importer = createFileImporter('http://localhost:8000', report)
    const pending = importer.enqueue([
      new File(['{"resourceSpans":[{}]}'], 'first.json'),
      new File(['{"resourceLogs":[{}]}'], 'last.json'),
    ])
    await vi.waitFor(() => expect(send).toHaveBeenCalledOnce())
    importer.cancel()
    await pending
    expect(send).toHaveBeenCalledOnce()
    expect(report).not.toHaveBeenCalled()
  })
})
