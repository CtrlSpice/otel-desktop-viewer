export type ViewerReadyInfo = {
  url: string
  origin: string
  otlpHttpPort?: number
  otlpGrpcPort?: number
  openBrowser?: boolean
}

type RawReadyLogPayload = {
  msg?: unknown
  url?: unknown
  otlp_http_port?: unknown
  otlp_grpc_port?: unknown
  open_browser?: unknown
}

function isBoolean(value: unknown): value is boolean {
  return typeof value === 'boolean'
}

function isNonEmptyString(value: unknown): value is string {
  return typeof value === 'string' && value.trim() !== ''
}

function isFinitePort(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isInteger(value) &&
    value >= 1 &&
    value <= 65535
  )
}

function isRawReadyLogPayload(value: unknown): value is RawReadyLogPayload {
  return (
    typeof value === 'object' &&
    value !== null &&
    !Array.isArray(value) &&
    'url' in value
  )
}

function extractReadyFields(
  fields: RawReadyLogPayload
): ViewerReadyInfo | null {
  if (!isNonEmptyString(fields.url)) {
    return null
  }

  let parsed: URL
  try {
    parsed = new URL(fields.url)
  } catch {
    return null
  }
  if (parsed.protocol !== 'http:') {
    return null
  }
  if (
    parsed.username !== '' ||
    parsed.password !== '' ||
    parsed.pathname !== '/' ||
    parsed.search !== '' ||
    parsed.hash !== ''
  ) {
    return null
  }

  const info: ViewerReadyInfo = {
    url: parsed.origin,
    origin: parsed.origin,
  }
  if (isFinitePort(fields.otlp_http_port)) {
    info.otlpHttpPort = fields.otlp_http_port
  }
  if (isFinitePort(fields.otlp_grpc_port)) {
    info.otlpGrpcPort = fields.otlp_grpc_port
  }
  if (isBoolean(fields.open_browser)) {
    info.openBrowser = fields.open_browser
  }
  return info
}

/**
 * Parses a collector stderr log line for the structured `"Viewer ready"` signal
 * emitted by `DuckDBExtension.Ready()`, supporting both Zap console (tab-delimited
 * with trailing JSON fields) and pure JSON log encodings.
 */
export function parseViewerReadyLine(line: string): ViewerReadyInfo | null {
  const trimmed = line.trim()
  if (!trimmed.includes('Viewer ready')) {
    return null
  }

  if (trimmed.startsWith('{')) {
    try {
      const parsed: unknown = JSON.parse(trimmed)
      if (!isRawReadyLogPayload(parsed) || parsed.msg !== 'Viewer ready') {
        return null
      }
      return extractReadyFields(parsed)
    } catch {
      return null
    }
  }

  const columns = trimmed.split('\t')
  const messageIndex = columns.findIndex(col => col.trim() === 'Viewer ready')
  if (messageIndex === -1) {
    return null
  }

  const jsonColumn = columns[messageIndex + 1]?.trim()
  if (!jsonColumn || !jsonColumn.startsWith('{')) {
    return null
  }

  try {
    const parsed: unknown = JSON.parse(jsonColumn)
    if (!isRawReadyLogPayload(parsed)) {
      return null
    }
    return extractReadyFields(parsed)
  } catch {
    return null
  }
}

/**
 * Extracts a conflicting TCP port number when a receiver or HTTP server fails
 * to bind on macOS, Linux, or Windows.
 */
export function parsePortInUseLine(line: string): number | null {
  if (
    !/address already in use/i.test(line) &&
    !/Only one usage of each socket address/i.test(line) &&
    !/forbidden by its access permissions/i.test(line)
  ) {
    return null
  }

  const match = line.match(
    /listen tcp\d*\s+(?:\[[^\]]+\]|[^\s:]+):(\d+):\s*bind:/i
  )
  if (!match || !match[1]) {
    return null
  }
  const port = Number(match[1])
  return isFinitePort(port) ? port : null
}
