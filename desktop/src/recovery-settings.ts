import { validateGoRe2Pattern } from './re2-pattern.ts'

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
  dbMaxMemory?: string
  selfTelemetryEndpoint?: string
  blockedKeyPatterns?: string[]
  blockedValues?: string[]
}

export const DEFAULT_STARTUP_PORTS: Readonly<StartupPorts> = {
  browserPort: 8000,
  httpPort: 4318,
  grpcPort: 4317,
}

const PORT_MIN = 1
const PORT_MAX = 65535
const MAX_INT64 = (1n << 63n) - 1n
const MIN_DB_MAX_MEMORY_BYTES = 128n << 20n
const DB_MAX_SIZE_RE = /^(\d+)\s*(B|KB|MB|GB|TB)?$/i
const INVALID_HOST_CHARS_RE = /[?%/@#[\]\\<>"`{}|^]/

function hasWhitespaceOrControl(value: string): boolean {
  for (const ch of value) {
    const code = ch.charCodeAt(0)
    if (code <= 0x1f || (code >= 0x7f && code <= 0x9f)) {
      return true
    }
  }
  return /\s/.test(value)
}

function sizeMultiplier(unit: string): bigint {
  switch (unit) {
    case 'KB':
      return 1n << 10n
    case 'MB':
      return 1n << 20n
    case 'GB':
      return 1n << 30n
    case 'TB':
      return 1n << 40n
    default:
      return 1n
  }
}

function parsePortString(raw: string): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) {
    return null
  }
  const value = Number(trimmed)
  if (!Number.isInteger(value) || value < PORT_MIN || value > PORT_MAX) {
    return null
  }
  return value
}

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
  const host = value.trim()
  if (
    !host ||
    hasWhitespaceOrControl(host) ||
    INVALID_HOST_CHARS_RE.test(host)
  ) {
    return false
  }
  if (host.includes(':')) {
    try {
      const parsed = new URL(`http://[${host}]`)
      return parsed.port === ''
    } catch {
      return false
    }
  }
  return true
}

function parseSavedByteSize(value: string): bigint | null {
  const trimmed = value.trim()
  const match = DB_MAX_SIZE_RE.exec(trimmed)
  if (!match || !match[1]) {
    return null
  }
  const amount = BigInt(match[1])
  const unit = (match[2] ?? 'B').toUpperCase()
  const bytes = amount * sizeMultiplier(unit)
  return bytes <= MAX_INT64 ? bytes : null
}

function isValidSavedDbMaxSize(value: unknown): value is string {
  return isStringValue(value) && parseSavedByteSize(value) !== null
}

function isValidSavedDbMaxMemory(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const bytes = parseSavedByteSize(value)
  return bytes !== null && bytes >= MIN_DB_MAX_MEMORY_BYTES
}

function isValidSavedSelfTelemetryEndpoint(value: unknown): value is string {
  if (!isStringValue(value)) {
    return false
  }
  const trimmed = value.trim()
  if (trimmed === '') {
    return true
  }
  if (
    hasWhitespaceOrControl(trimmed) ||
    trimmed.includes('#') ||
    trimmed.includes('%') ||
    trimmed.includes('\\')
  ) {
    return false
  }
  if (trimmed.includes('://')) {
    let parsed: URL
    try {
      parsed = new URL(trimmed)
    } catch {
      return false
    }
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return false
    }
    const afterScheme = trimmed.slice(trimmed.indexOf('://') + 3)
    const authority = afterScheme.split(/[/?#]/, 1)[0] ?? ''
    const rawPath = afterScheme.slice(authority.length)
    if (
      authority.includes('@') ||
      parsed.username ||
      parsed.password ||
      parsed.search ||
      parsed.hash ||
      afterScheme.includes('?') ||
      (rawPath !== '' && rawPath !== '/') ||
      (parsed.pathname !== '' && parsed.pathname !== '/') ||
      authority.endsWith(':')
    ) {
      return false
    }
    const hostname =
      parsed.hostname.startsWith('[') && parsed.hostname.endsWith(']')
        ? parsed.hostname.slice(1, -1)
        : parsed.hostname
    if (!hostname || !isValidSavedHost(hostname)) {
      return false
    }
    if (parsed.port !== '' && parsePortString(parsed.port) === null) {
      return false
    }
    return true
  }

  let hostPart = ''
  let portPart = ''
  if (trimmed.startsWith('[')) {
    const closing = trimmed.indexOf(']')
    if (closing <= 1 || trimmed[closing + 1] !== ':') {
      return false
    }
    hostPart = trimmed.slice(1, closing)
    portPart = trimmed.slice(closing + 2)
    if (!hostPart.includes(':')) {
      return false
    }
  } else {
    const colon = trimmed.indexOf(':')
    if (colon <= 0 || trimmed.indexOf(':', colon + 1) !== -1) {
      return false
    }
    hostPart = trimmed.slice(0, colon)
    portPart = trimmed.slice(colon + 1)
  }
  if (!isValidSavedHost(hostPart) || parsePortString(portPart) === null) {
    return false
  }
  try {
    new URL(`http://${trimmed}`)
    return true
  } catch {
    return false
  }
}

const MAX_SAVED_PATTERNS = 64
const MAX_SAVED_PATTERN_LENGTH = 256
const utf8PatternEncoder = new TextEncoder()

function hasControlCharacter(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f) {
      return true
    }
  }
  return false
}

function isValidSavedPattern(entry: unknown): entry is string {
  if (!isStringValue(entry) || hasControlCharacter(entry)) {
    return false
  }
  const trimmed = entry.trim()
  if (
    !trimmed ||
    utf8PatternEncoder.encode(trimmed).length > MAX_SAVED_PATTERN_LENGTH
  ) {
    return false
  }
  return validateGoRe2Pattern(trimmed).ok
}

function isUnknownArray(value: unknown): value is readonly unknown[] {
  return Array.isArray(value)
}

function deduplicateSavedPatterns(entries: readonly string[]): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const entry of entries) {
    const trimmed = entry.trim()
    if (!trimmed || seen.has(trimmed)) {
      continue
    }
    seen.add(trimmed)
    out.push(trimmed)
    if (out.length >= MAX_SAVED_PATTERNS) {
      break
    }
  }
  return out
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
      result.host = parsed.host.trim()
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
      result.dbMaxSize = parsed.dbMaxSize.trim()
    }
    if (
      'dbMaxMemory' in parsed &&
      isValidSavedDbMaxMemory(parsed.dbMaxMemory)
    ) {
      result.dbMaxMemory = parsed.dbMaxMemory.trim()
    }
    if (
      'selfTelemetryEndpoint' in parsed &&
      isValidSavedSelfTelemetryEndpoint(parsed.selfTelemetryEndpoint)
    ) {
      result.selfTelemetryEndpoint = parsed.selfTelemetryEndpoint.trim()
    }
    if (
      'blockedKeyPatterns' in parsed &&
      isUnknownArray(parsed.blockedKeyPatterns)
    ) {
      const keys = deduplicateSavedPatterns(
        parsed.blockedKeyPatterns.filter(isValidSavedPattern)
      )
      if (keys.length > 0) {
        result.blockedKeyPatterns = keys
      }
    }
    if ('blockedValues' in parsed && isUnknownArray(parsed.blockedValues)) {
      const values = deduplicateSavedPatterns(
        parsed.blockedValues.filter(isValidSavedPattern)
      )
      if (values.length > 0) {
        result.blockedValues = values
      }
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

/** File access callbacks and abort check used to update persisted startup ports. */
export type RecoverySettingsAccess = {
  read: () => Promise<Uint8Array>
  write: (bytes: Uint8Array) => Promise<void>
  isAborted?: () => boolean
}

/** Merge startup ports into existing settings JSON and write only if not aborted. */
export async function saveStartupPortsSnapshot(
  access: RecoverySettingsAccess,
  ports: StartupPorts
): Promise<boolean> {
  let existingBytes: Uint8Array | null
  try {
    existingBytes = await access.read()
  } catch (err) {
    if (err instanceof Error && 'code' in err && err.code === 'ENOENT') {
      existingBytes = null
    } else {
      throw err
    }
  }
  if (access.isAborted?.()) {
    return false
  }
  const existingText =
    existingBytes === null ? null : new TextDecoder().decode(existingBytes)
  const mergedJson = mergeStartupPortsIntoSettingsJson(existingText, ports)
  await access.write(utf8PatternEncoder.encode(mergedJson))
  return !access.isAborted?.()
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
