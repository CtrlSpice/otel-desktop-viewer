export type StartupPorts = {
  browserPort: number
  httpPort: number
  grpcPort: number
}

export type StartupPortsInput = {
  browserPort?: number
  httpPort?: number
  grpcPort?: number
}

export type RecoveryState = {
  error: string
  ports: StartupPorts
  hasCliPortFlags: boolean
}

export type RecoverySenderOptions = {
  hasWindow: boolean
  sameWebContents: boolean
  sameMainFrame: boolean
  frameUrl: string
}

type SavedSettingsFile = {
  host?: string
  browserPort?: number
  httpPort?: number
  grpcPort?: number
  openBrowser?: boolean
  dbMaxSize?: string
  selfTelemetryEndpoint?: string
}

export const DEFAULT_STARTUP_PORTS: Readonly<StartupPorts> = {
  browserPort: 8000,
  httpPort: 4318,
  grpcPort: 4317,
}

const PORT_MIN = 1
const PORT_MAX = 65535
const DB_MAX_SIZE_RE = /^(?:0|\d+(?:\.\d+)?\s*(?:[kmgtpe]i?b?|b))$/i
const VALID_HOSTNAME_RE = /^[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?$/i

function isPlainObject(value: unknown): value is object {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isStringValue(value: unknown): value is string {
  return typeof value === 'string'
}

function isBooleanValue(value: unknown): value is boolean {
  return typeof value === 'boolean'
}

function isValidPort(value: unknown): value is number {
  return (
    typeof value === 'number' &&
    Number.isInteger(value) &&
    value >= PORT_MIN &&
    value <= PORT_MAX
  )
}

function isValidSavedHost(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const trimmed = value.trim()
  if (!trimmed || trimmed !== value || /\s/.test(trimmed)) {
    return false
  }
  if (trimmed.includes('://') || trimmed.includes('/')) {
    return false
  }
  if (trimmed.includes(':')) {
    try {
      const parsed = new URL(`http://[${trimmed}]`)
      return parsed.hostname === `[${trimmed.toLowerCase()}]`
    } catch {
      return false
    }
  }
  return VALID_HOSTNAME_RE.test(trimmed)
}

function isValidSavedDbMaxSize(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const trimmed = value.trim()
  return trimmed !== '' && DB_MAX_SIZE_RE.test(trimmed)
}

function isValidSavedSelfTelemetryEndpoint(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const trimmed = value.trim()
  if (trimmed === '') {
    return true
  }
  if (trimmed.includes('://')) {
    try {
      const parsed = new URL(trimmed)
      return (
        (parsed.protocol === 'http:' || parsed.protocol === 'https:') &&
        parsed.hostname !== ''
      )
    } catch {
      return false
    }
  }
  try {
    const parsed = new URL(`http://${trimmed}`)
    return parsed.hostname !== '' && parsed.port !== ''
  } catch {
    return false
  }
}

function parseSavedSettingsFile(rawJson: string | null): SavedSettingsFile {
  if (!rawJson) {
    return {}
  }
  try {
    const parsed: unknown = JSON.parse(rawJson)
    if (!isPlainObject(parsed)) {
      return {}
    }
    const result: SavedSettingsFile = {}
    if ('host' in parsed && isValidSavedHost(parsed.host)) {
      result.host = parsed.host
    }
    if ('browserPort' in parsed && isValidPort(parsed.browserPort)) {
      result.browserPort = parsed.browserPort
    }
    if ('httpPort' in parsed && isValidPort(parsed.httpPort)) {
      result.httpPort = parsed.httpPort
    }
    if ('grpcPort' in parsed && isValidPort(parsed.grpcPort)) {
      result.grpcPort = parsed.grpcPort
    }
    if ('openBrowser' in parsed && isBooleanValue(parsed.openBrowser)) {
      result.openBrowser = parsed.openBrowser
    }
    if ('dbMaxSize' in parsed && isValidSavedDbMaxSize(parsed.dbMaxSize)) {
      result.dbMaxSize = parsed.dbMaxSize
    }
    if (
      'selfTelemetryEndpoint' in parsed &&
      isValidSavedSelfTelemetryEndpoint(parsed.selfTelemetryEndpoint)
    ) {
      result.selfTelemetryEndpoint = parsed.selfTelemetryEndpoint
    }
    return result
  } catch {
    return {}
  }
}

export function parseSavedStartupPorts(rawJson: string | null): StartupPorts {
  const saved = parseSavedSettingsFile(rawJson)
  return {
    browserPort: saved.browserPort ?? DEFAULT_STARTUP_PORTS.browserPort,
    httpPort: saved.httpPort ?? DEFAULT_STARTUP_PORTS.httpPort,
    grpcPort: saved.grpcPort ?? DEFAULT_STARTUP_PORTS.grpcPort,
  }
}

export function validateStartupPorts(ports: StartupPorts): string | null {
  if (!isValidPort(ports.browserPort)) {
    return 'Browser UI port must be a whole number between 1 and 65535.'
  }
  if (!isValidPort(ports.httpPort)) {
    return 'OTLP HTTP port must be a whole number between 1 and 65535.'
  }
  if (!isValidPort(ports.grpcPort)) {
    return 'OTLP gRPC port must be a whole number between 1 and 65535.'
  }
  if (
    ports.browserPort === ports.httpPort ||
    ports.browserPort === ports.grpcPort ||
    ports.httpPort === ports.grpcPort
  ) {
    return 'Browser UI, OTLP HTTP, and OTLP gRPC ports must all be different.'
  }
  return null
}

function isStrictPortNumber(value: number | undefined): value is number {
  return (
    value !== undefined &&
    Number.isInteger(value) &&
    value >= PORT_MIN &&
    value <= PORT_MAX
  )
}

export function parseStartupPortsPayload(
  value: StartupPortsInput | null | undefined
): StartupPorts {
  if (
    !value ||
    Array.isArray(value) ||
    Object.getPrototypeOf(value) !== Object.prototype
  ) {
    throw new Error('Startup port settings must be an object.')
  }
  if (!isStrictPortNumber(value.browserPort)) {
    throw new Error(
      'Browser UI port must be a whole number between 1 and 65535.'
    )
  }
  if (!isStrictPortNumber(value.httpPort)) {
    throw new Error(
      'OTLP HTTP port must be a whole number between 1 and 65535.'
    )
  }
  if (!isStrictPortNumber(value.grpcPort)) {
    throw new Error(
      'OTLP gRPC port must be a whole number between 1 and 65535.'
    )
  }
  const ports: StartupPorts = {
    browserPort: value.browserPort,
    httpPort: value.httpPort,
    grpcPort: value.grpcPort,
  }
  const validationError = validateStartupPorts(ports)
  if (validationError) {
    throw new Error(validationError)
  }
  return ports
}

export function mergeStartupPortsIntoSettingsJson(
  rawJson: string | null,
  ports: StartupPorts
): string {
  const validationError = validateStartupPorts(ports)
  if (validationError) {
    throw new Error(validationError)
  }
  const merged: SavedSettingsFile = {
    ...parseSavedSettingsFile(rawJson),
    browserPort: ports.browserPort,
    httpPort: ports.httpPort,
    grpcPort: ports.grpcPort,
  }
  return `${JSON.stringify(merged, null, 2)}\n`
}

export function hasPortCliFlag(args: ReadonlyArray<string>): boolean {
  for (const arg of args) {
    if (
      arg === '--browser-port' ||
      arg.startsWith('--browser-port=') ||
      arg === '--http' ||
      arg.startsWith('--http=') ||
      arg === '--grpc' ||
      arg.startsWith('--grpc=')
    ) {
      return true
    }
  }
  return false
}

export function isAuthorizedRecoverySender(
  options: RecoverySenderOptions
): boolean {
  if (
    !options.hasWindow ||
    !options.sameWebContents ||
    !options.sameMainFrame
  ) {
    return false
  }
  try {
    const parsed = new URL(options.frameUrl)
    return (
      parsed.protocol === 'otel-recovery:' &&
      parsed.hostname === 'app' &&
      parsed.port === '' &&
      parsed.username === '' &&
      parsed.password === '' &&
      parsed.pathname === '/recovery.html'
    )
  } catch {
    return false
  }
}
