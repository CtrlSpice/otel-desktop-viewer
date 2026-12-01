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
    if ('host' in parsed && isStringValue(parsed.host)) {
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
    if ('dbMaxSize' in parsed && isStringValue(parsed.dbMaxSize)) {
      result.dbMaxSize = parsed.dbMaxSize
    }
    if (
      'selfTelemetryEndpoint' in parsed &&
      isStringValue(parsed.selfTelemetryEndpoint)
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

export function parseStartupPortsPayload(
  value: StartupPortsInput | null | undefined
): StartupPorts {
  if (!value || Array.isArray(value)) {
    throw new Error('Startup port settings must be an object.')
  }
  const ports: StartupPorts = {
    browserPort: Number(value.browserPort),
    httpPort: Number(value.httpPort),
    grpcPort: Number(value.grpcPort),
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
      parsed.pathname === '/recovery.html'
    )
  } catch {
    return false
  }
}
