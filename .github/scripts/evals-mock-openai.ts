import {
  createServer,
  type IncomingMessage,
  type ServerResponse,
} from 'node:http'

const MAX_REQUEST_BODY_BYTES = 10 * 1024 * 1024
const DEFAULT_HOST = '127.0.0.1'
const DEFAULT_PORT = 18080

class PayloadTooLargeError extends Error {
  constructor() {
    super('Request body exceeds 10 MiB')
    this.name = 'PayloadTooLargeError'
  }
}

interface MockReplyPayload {
  readonly status?: string
  readonly id?: string
  readonly object?: string
  readonly created?: number
  readonly created_at?: number
  readonly model?: string
  readonly data?: readonly {
    readonly id: string
    readonly object: string
    readonly created: number
    readonly owned_by: string
  }[]
  readonly choices?: readonly {
    readonly index: number
    readonly message: { readonly role: string; readonly content: string }
    readonly finish_reason: string
  }[]
  readonly output?: readonly {
    readonly id: string
    readonly type: string
    readonly status: string
    readonly role: string
    readonly content: readonly {
      readonly type: string
      readonly text: string
      readonly annotations: readonly never[]
    }[]
  }[]
  readonly usage?: {
    readonly prompt_tokens?: number
    readonly completion_tokens?: number
    readonly input_tokens?: number
    readonly output_tokens?: number
    readonly total_tokens: number
  }
  readonly error?: { readonly message: string }
}

interface ParsedCompletionRequest {
  readonly model?: string
  readonly stream?: boolean
}

interface ServerListenOptions {
  readonly host: string
  readonly port: number
}

function isPlainObject(value: unknown): value is object {
  return value !== null && typeof value === 'object' && !Array.isArray(value)
}

function isOptionalString(value: unknown): value is string | undefined {
  return value === undefined || typeof value === 'string'
}

function isOptionalBoolean(value: unknown): value is boolean | undefined {
  return value === undefined || typeof value === 'boolean'
}

function isParsedCompletionRequest(
  value: unknown
): value is ParsedCompletionRequest {
  if (!isPlainObject(value)) return false
  const modelOk = !('model' in value) || isOptionalString(value.model)
  const streamOk = !('stream' in value) || isOptionalBoolean(value.stream)
  return modelOk && streamOk
}

function parseListenOptions(argv: readonly string[]): ServerListenOptions {
  let host = DEFAULT_HOST
  let port = DEFAULT_PORT

  for (let idx = 0; idx < argv.length; idx++) {
    const arg = argv[idx]
    if (arg === '--host' && idx + 1 < argv.length) {
      const candidate = (argv[idx + 1] ?? '').trim()
      if (candidate !== '') {
        host = candidate
      }
      idx++
      continue
    }
    if (arg === '--port' && idx + 1 < argv.length) {
      const parsed = Number.parseInt(argv[idx + 1] ?? '', 10)
      if (Number.isInteger(parsed) && parsed > 0 && parsed <= 65535) {
        port = parsed
      }
      idx++
    }
  }
  return { host, port }
}

function readRequestBody(req: IncomingMessage): Promise<string> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = []
    let totalBytes = 0
    let failed = false

    req.on('data', (chunk: Buffer) => {
      if (failed) return
      totalBytes += chunk.length
      if (totalBytes > MAX_REQUEST_BODY_BYTES) {
        failed = true
        chunks.length = 0
        req.resume()
        reject(new PayloadTooLargeError())
        return
      }
      chunks.push(chunk)
    })
    req.on('end', () => {
      if (failed) return
      resolve(Buffer.concat(chunks).toString('utf8'))
    })
    req.on('error', err => {
      if (failed) return
      failed = true
      chunks.length = 0
      reject(err)
    })
  })
}

interface MockReplyHeaders {
  readonly 'Content-Type': string
  readonly 'Content-Length': number
  readonly Connection?: string
}

function sendJSON(
  res: ServerResponse,
  status: number,
  payload: MockReplyPayload,
  closeConnection = false
): void {
  const body = JSON.stringify(payload)
  const headers: MockReplyHeaders = closeConnection
    ? {
        'Content-Type': 'application/json',
        'Content-Length': Buffer.byteLength(body),
        Connection: 'close',
      }
    : {
        'Content-Type': 'application/json',
        'Content-Length': Buffer.byteLength(body),
      }
  res.writeHead(status, { ...headers })
  res.end(body)
}

function chooseCompletionText(rawBody: string): string {
  const lower = rawBody.toLowerCase()
  if (lower.includes('task_complete') || lower.includes('terminus')) {
    return JSON.stringify({
      analysis: 'Workspace verified against local task instructions.',
      plan: 'Mark trial complete.',
      commands: [],
      task_complete: true,
    })
  }
  return 'ANSWER: A\n42'
}

function parseCompletionRequest(rawBody: string): ParsedCompletionRequest {
  try {
    const parsed: unknown = JSON.parse(rawBody)
    if (isParsedCompletionRequest(parsed)) {
      return parsed
    }
  } catch {
    /* Fall back to default request options on malformed JSON bodies. */
  }
  return {}
}

async function handleRequest(
  req: IncomingMessage,
  res: ServerResponse
): Promise<void> {
  const url = req.url ?? '/'
  if (req.method === 'GET' && url === '/healthz') {
    sendJSON(res, 200, { status: 'ok' })
    return
  }

  if (req.method === 'GET' && url.startsWith('/v1/models')) {
    sendJSON(res, 200, {
      object: 'list',
      data: [
        {
          id: 'gpt-4o-mini',
          object: 'model',
          created: 1746000000,
          owned_by: 'mock',
        },
        {
          id: 'mock-model',
          object: 'model',
          created: 1746000000,
          owned_by: 'mock',
        },
      ],
    })
    return
  }

  if (req.method === 'POST' && url.startsWith('/v1/chat/completions')) {
    const rawBody = await readRequestBody(req)
    const parsedReq = parseCompletionRequest(rawBody)
    const model =
      parsedReq.model && parsedReq.model.trim() !== ''
        ? parsedReq.model
        : 'gpt-4o-mini'
    const content = chooseCompletionText(rawBody)

    if (parsedReq.stream === true) {
      res.writeHead(200, {
        'Content-Type': 'text/event-stream',
        'Cache-Control': 'no-cache',
        Connection: 'keep-alive',
      })
      const chunk = {
        id: 'chatcmpl-mock-1',
        object: 'chat.completion.chunk',
        created: 1746000000,
        model,
        choices: [
          {
            index: 0,
            delta: { role: 'assistant', content },
            finish_reason: 'stop',
          },
        ],
        usage: { prompt_tokens: 18, completion_tokens: 6, total_tokens: 24 },
      }
      res.write(`data: ${JSON.stringify(chunk)}\n\n`)
      res.write('data: [DONE]\n\n')
      res.end()
      return
    }

    sendJSON(res, 200, {
      id: 'chatcmpl-mock-1',
      object: 'chat.completion',
      created: 1746000000,
      model,
      choices: [
        {
          index: 0,
          message: { role: 'assistant', content },
          finish_reason: 'stop',
        },
      ],
      usage: {
        prompt_tokens: 18,
        completion_tokens: 6,
        total_tokens: 24,
      },
    })
    return
  }

  if (req.method === 'POST' && url.startsWith('/v1/responses')) {
    const rawBody = await readRequestBody(req)
    const parsedReq = parseCompletionRequest(rawBody)
    const model =
      parsedReq.model && parsedReq.model.trim() !== ''
        ? parsedReq.model
        : 'gpt-4o-mini'
    const text = chooseCompletionText(rawBody)
    sendJSON(res, 200, {
      id: 'resp-mock-1',
      object: 'response',
      created_at: 1746000000,
      status: 'completed',
      model,
      output: [
        {
          id: 'msg-mock-1',
          type: 'message',
          status: 'completed',
          role: 'assistant',
          content: [{ type: 'output_text', text, annotations: [] }],
        },
      ],
      usage: {
        input_tokens: 18,
        output_tokens: 6,
        total_tokens: 24,
      },
    })
    return
  }

  sendJSON(res, 404, { error: { message: 'Route not found in mock server' } })
}

const options = parseListenOptions(process.argv.slice(2))

const server = createServer((req, res) => {
  void handleRequest(req, res).catch((cause: unknown) => {
    if (!res.headersSent) {
      if (cause instanceof PayloadTooLargeError) {
        sendJSON(res, 413, { error: { message: cause.message } }, true)
        return
      }
      sendJSON(
        res,
        500,
        { error: { message: 'Internal mock server error' } },
        true
      )
      return
    }
    res.destroy()
  })
})

server.listen(options.port, options.host, () => {
  process.stdout.write(
    `Mock OpenAI server listening on ${options.host}:${options.port}\n`
  )
})
