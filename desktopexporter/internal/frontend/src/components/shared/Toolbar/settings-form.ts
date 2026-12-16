import type {
  SavedSettings,
  SettingField,
  SettingsSnapshot,
  SettingsValues,
} from '@/types/api-types'
import { validateGoRe2Pattern } from './re2-pattern'

export type StorageUnit = 'MB' | 'GB' | 'TB'

export type ParsedStorageSize = {
  value: string
  unit: StorageUnit
}

export const STORAGE_UNITS: readonly StorageUnit[] = ['MB', 'GB', 'TB']

export function isStorageUnit(value: string): value is StorageUnit {
  return value === 'MB' || value === 'GB' || value === 'TB'
}

export type SettingsDraft = {
  host: string
  httpPort: string
  grpcPort: string
  browserPort: string
  openBrowser: boolean
  dbMaxSize: string
  dbMaxSizeUnit: StorageUnit
  dbMaxMemory: string
  dbMaxMemoryUnit: StorageUnit
  selfTelemetryEnabled: boolean
  selfTelemetryEndpoint: string
  blockedKeyPatterns: string
  blockedValues: string
}

export type SettingValidationErrors = Partial<Record<SettingField, string>>

export const SETTING_FIELDS: readonly SettingField[] = [
  'host',
  'browserPort',
  'httpPort',
  'grpcPort',
  'openBrowser',
  'dbMaxSize',
  'dbMaxMemory',
  'selfTelemetryEndpoint',
  'blockedKeyPatterns',
  'blockedValues',
]

export const SETTING_LABELS: Record<SettingField, string> = {
  host: 'Host',
  httpPort: 'OTLP HTTP port',
  grpcPort: 'OTLP gRPC port',
  browserPort: 'Browser UI port',
  openBrowser: 'Open browser on startup',
  dbMaxSize: 'Storage limit',
  dbMaxMemory: 'Memory limit',
  selfTelemetryEndpoint: 'Collector endpoint',
  blockedKeyPatterns: 'Blocked key patterns',
  blockedValues: 'Blocked value patterns',
}

export const SETTING_HELP: Record<
  Exclude<SettingField, 'openBrowser'>,
  string
> = {
  host: 'Bind address for the web UI and OTLP receivers.',
  browserPort: 'Serves the web UI and viewer API.',
  httpPort: 'Receives OTLP telemetry over HTTP.',
  grpcPort: 'Receives OTLP telemetry over gRPC.',
  dbMaxSize: 'Prunes oldest telemetry on disk above this size (0 = unlimited).',
  dbMaxMemory:
    'Caps memory used for queries and ingestion, minimum 128MB. Defaults to 25% of host RAM (1GB to 8GB).',
  selfTelemetryEndpoint:
    'Exports viewer traces and metrics (e.g. localhost:4327).',
  blockedKeyPatterns:
    'Masks the entire value of matching attribute or map keys (one Go regex per line, added to built-in rules).',
  blockedValues:
    'Masks matching substrings inside strings, log bodies, and status messages (one Go regex per line).',
}

export function formatSettingValue(
  field: SettingField,
  values: SettingsValues
): string {
  if (field === 'openBrowser') return values.openBrowser ? 'On' : 'Off'
  if (field === 'selfTelemetryEndpoint') {
    return values.selfTelemetryEndpoint || 'Off'
  }
  if (field === 'blockedKeyPatterns' || field === 'blockedValues') {
    const count = values[field].length
    if (count === 0) return 'None'
    return count === 1 ? '1 pattern' : `${count} patterns`
  }
  return String(values[field])
}

export function runningValueBadge(
  field: SettingField,
  snapshot: SettingsSnapshot
): string {
  if (snapshot.sources[field] === 'flag') {
    return `currently: ${formatSettingValue(field, snapshot.effective)} (flag)`
  }
  if (snapshot.restartRequiredFields.includes(field)) {
    return `currently: ${formatSettingValue(field, snapshot.effective)}`
  }
  return ''
}

const ONE_MB = 1n << 20n
const MAX_INT64 = (1n << 63n) - 1n
const MAX_MB = MAX_INT64 / ONE_MB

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

export function parseDBMaxSize(raw: string): ParsedStorageSize {
  const trimmed = raw.trim()
  const match = /^(\d+)\s*(B|KB|MB|GB|TB)?$/i.exec(trimmed)
  if (!match) return { value: '2', unit: 'GB' }

  const amount = BigInt(match[1]!)
  const rawUnit = (match[2] ?? 'B').toUpperCase()
  if (amount === 0n) {
    return {
      value: '0',
      unit: isStorageUnit(rawUnit) ? rawUnit : 'GB',
    }
  }
  if (isStorageUnit(rawUnit)) {
    return { value: amount.toString(), unit: rawUnit }
  }
  const bytes = amount * sizeMultiplier(rawUnit)
  const mb = (bytes + ONE_MB - 1n) / ONE_MB
  const clamped = mb > MAX_MB ? MAX_MB : mb
  return { value: clamped.toString(), unit: 'MB' }
}

export function formatDBMaxSize(value: string, unit: StorageUnit): string {
  const trimmed = value.trim()
  if (!trimmed) return ''
  if (!/^\d+$/.test(trimmed)) return trimmed
  const amount = BigInt(trimmed)
  if (amount === 0n) return '0'
  return `${amount.toString()}${unit}`
}

function normalizedDefaultDBMaxSize(raw: string): string {
  const parsed = parseDBMaxSize(raw)
  return formatDBMaxSize(parsed.value, parsed.unit)
}

function effectiveEndpoint(draft: SettingsDraft): string {
  return draft.selfTelemetryEnabled ? draft.selfTelemetryEndpoint.trim() : ''
}

export const MAX_CUSTOM_PATTERNS = 64
export const MAX_CUSTOM_PATTERN_LENGTH = 256

export function parsePatternLines(raw: string): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim()
    if (!trimmed || seen.has(trimmed)) continue
    seen.add(trimmed)
    out.push(trimmed)
  }
  return out
}

function equalStringSlices(
  left: readonly string[],
  right: readonly string[]
): boolean {
  if (left.length !== right.length) return false
  for (let i = 0; i < left.length; i++) {
    if (left[i] !== right[i]) return false
  }
  return true
}

export function draftFromValues(values: SettingsValues): SettingsDraft {
  const parsedSize = parseDBMaxSize(values.dbMaxSize)
  const parsedMemory = parseDBMaxSize(values.dbMaxMemory)
  return {
    host: values.host,
    httpPort: String(values.httpPort),
    grpcPort: String(values.grpcPort),
    browserPort: String(values.browserPort),
    openBrowser: values.openBrowser,
    dbMaxSize: parsedSize.value,
    dbMaxSizeUnit: parsedSize.unit,
    dbMaxMemory: parsedMemory.value,
    dbMaxMemoryUnit: parsedMemory.unit,
    selfTelemetryEnabled: values.selfTelemetryEndpoint.trim() !== '',
    selfTelemetryEndpoint: values.selfTelemetryEndpoint,
    blockedKeyPatterns: values.blockedKeyPatterns.join('\n'),
    blockedValues: values.blockedValues.join('\n'),
  }
}

export function draftFromSnapshot(snapshot: SettingsSnapshot): SettingsDraft {
  const saved = snapshot.saved
  const defaults = snapshot.defaults
  const rawSize = saved.dbMaxSize ?? defaults.dbMaxSize
  const parsedSize = parseDBMaxSize(rawSize)
  const rawMemory = saved.dbMaxMemory ?? defaults.dbMaxMemory
  const parsedMemory = parseDBMaxSize(rawMemory)
  const endpoint = saved.selfTelemetryEndpoint ?? defaults.selfTelemetryEndpoint
  const keyPatterns = saved.blockedKeyPatterns ?? defaults.blockedKeyPatterns
  const valuePatterns = saved.blockedValues ?? defaults.blockedValues
  return {
    host: saved.host ?? defaults.host,
    httpPort: String(saved.httpPort ?? defaults.httpPort),
    grpcPort: String(saved.grpcPort ?? defaults.grpcPort),
    browserPort: String(saved.browserPort ?? defaults.browserPort),
    openBrowser: saved.openBrowser ?? defaults.openBrowser,
    dbMaxSize: parsedSize.value,
    dbMaxSizeUnit: parsedSize.unit,
    dbMaxMemory: parsedMemory.value,
    dbMaxMemoryUnit: parsedMemory.unit,
    selfTelemetryEnabled: endpoint.trim() !== '',
    selfTelemetryEndpoint: endpoint,
    blockedKeyPatterns: keyPatterns.join('\n'),
    blockedValues: valuePatterns.join('\n'),
  }
}

export const STARTUP_FIELDS: readonly SettingField[] = [
  'host',
  'browserPort',
  'httpPort',
  'grpcPort',
  'openBrowser',
  'dbMaxSize',
  'dbMaxMemory',
  'selfTelemetryEndpoint',
]

export const REDACTION_FIELDS: readonly SettingField[] = [
  'blockedKeyPatterns',
  'blockedValues',
]

const PORT_FIELDS = ['browserPort', 'httpPort', 'grpcPort'] as const

function savedPortValue(
  field: 'browserPort' | 'httpPort' | 'grpcPort',
  snapshot: SettingsSnapshot
): number {
  return snapshot.saved[field] ?? snapshot.defaults[field]
}

export function validateSingleSettingField(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): string | undefined {
  switch (field) {
    case 'host':
      return validateHost(draft.host)
    case 'browserPort':
    case 'httpPort':
    case 'grpcPort': {
      const parsed = parsePort(draft[field])
      if (parsed === null) {
        return 'Port must be a whole number from 1 to 65535.'
      }
      for (const other of PORT_FIELDS) {
        if (other === field) continue
        if (savedPortValue(other, snapshot) === parsed) {
          return `Already used by ${SETTING_LABELS[other]}.`
        }
      }
      return undefined
    }
    case 'openBrowser':
      return undefined
    case 'dbMaxSize':
      return validateDBMaxSize(draft.dbMaxSize, draft.dbMaxSizeUnit)
    case 'dbMaxMemory':
      return validateDBMaxMemory(draft.dbMaxMemory, draft.dbMaxMemoryUnit)
    case 'selfTelemetryEndpoint':
      return draft.selfTelemetryEnabled
        ? validateEndpoint(draft.selfTelemetryEndpoint)
        : undefined
    case 'blockedKeyPatterns':
      return validatePatternLines(draft.blockedKeyPatterns)
    case 'blockedValues':
      return validatePatternLines(draft.blockedValues)
  }
}

export function isSettingFieldDirty(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  const baseline = draftFromSnapshot(snapshot)
  const hasRawError =
    validateSingleSettingField(field, draft, snapshot) !== undefined
  switch (field) {
    case 'host':
    case 'httpPort':
    case 'grpcPort':
    case 'browserPort':
      return draft[field].trim() !== baseline[field].trim() || hasRawError
    case 'openBrowser':
      return draft.openBrowser !== baseline.openBrowser
    case 'dbMaxSize':
      return (
        formatDBMaxSize(draft.dbMaxSize, draft.dbMaxSizeUnit) !==
          formatDBMaxSize(baseline.dbMaxSize, baseline.dbMaxSizeUnit) ||
        hasRawError
      )
    case 'dbMaxMemory':
      return (
        formatDBMaxSize(draft.dbMaxMemory, draft.dbMaxMemoryUnit) !==
          formatDBMaxSize(baseline.dbMaxMemory, baseline.dbMaxMemoryUnit) ||
        hasRawError
      )
    case 'selfTelemetryEndpoint':
      if (draft.selfTelemetryEnabled) {
        return (
          !baseline.selfTelemetryEnabled ||
          draft.selfTelemetryEndpoint.trim() !==
            baseline.selfTelemetryEndpoint.trim() ||
          hasRawError
        )
      }
      return baseline.selfTelemetryEnabled
    case 'blockedKeyPatterns':
    case 'blockedValues':
      return (
        !equalStringSlices(
          parsePatternLines(draft[field]),
          parsePatternLines(baseline[field])
        ) || hasRawError
      )
  }
}

export function revertSettingFieldDraft(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): SettingsDraft {
  const baseline = draftFromSnapshot(snapshot)
  switch (field) {
    case 'host':
      return { ...draft, host: baseline.host }
    case 'httpPort':
      return { ...draft, httpPort: baseline.httpPort }
    case 'grpcPort':
      return { ...draft, grpcPort: baseline.grpcPort }
    case 'browserPort':
      return { ...draft, browserPort: baseline.browserPort }
    case 'openBrowser':
      return { ...draft, openBrowser: baseline.openBrowser }
    case 'dbMaxSize':
      return {
        ...draft,
        dbMaxSize: baseline.dbMaxSize,
        dbMaxSizeUnit: baseline.dbMaxSizeUnit,
      }
    case 'dbMaxMemory':
      return {
        ...draft,
        dbMaxMemory: baseline.dbMaxMemory,
        dbMaxMemoryUnit: baseline.dbMaxMemoryUnit,
      }
    case 'selfTelemetryEndpoint':
      if (!baseline.selfTelemetryEnabled) {
        return {
          ...draft,
          selfTelemetryEnabled: false,
          selfTelemetryEndpoint: '',
        }
      }
      return {
        ...draft,
        selfTelemetryEnabled: true,
        selfTelemetryEndpoint: baseline.selfTelemetryEndpoint,
      }
    case 'blockedKeyPatterns':
      return { ...draft, blockedKeyPatterns: baseline.blockedKeyPatterns }
    case 'blockedValues':
      return { ...draft, blockedValues: baseline.blockedValues }
  }
}

export function isStartupDraftDirty(
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  for (const field of STARTUP_FIELDS) {
    if (isSettingFieldDirty(field, draft, snapshot)) return true
  }
  return false
}

export function isRedactionDraftDirty(
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  for (const field of REDACTION_FIELDS) {
    if (isSettingFieldDirty(field, draft, snapshot)) return true
  }
  return false
}

export function isDraftDirty(
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  return (
    isStartupDraftDirty(draft, snapshot) ||
    isRedactionDraftDirty(draft, snapshot)
  )
}

export function hasNonDefaultSavedStartup(
  snapshot: SettingsSnapshot,
  options?: { ignoreOpenBrowser?: boolean }
): boolean {
  return hasNonDefaultStartupValues(
    draftFromSnapshot(snapshot),
    snapshot.defaults,
    options
  )
}

export function hasNonDefaultSavedRedaction(
  snapshot: SettingsSnapshot
): boolean {
  return hasNonDefaultRedactionValues(
    draftFromSnapshot(snapshot),
    snapshot.defaults
  )
}

export function hasNonDefaultStartupValues(
  draft: SettingsDraft,
  defaults: SettingsValues,
  options?: { ignoreOpenBrowser?: boolean }
): boolean {
  const openBrowserChanged = options?.ignoreOpenBrowser
    ? false
    : draft.openBrowser !== defaults.openBrowser
  return (
    draft.host.trim() !== defaults.host ||
    draft.httpPort.trim() !== String(defaults.httpPort) ||
    draft.grpcPort.trim() !== String(defaults.grpcPort) ||
    draft.browserPort.trim() !== String(defaults.browserPort) ||
    openBrowserChanged ||
    formatDBMaxSize(draft.dbMaxSize, draft.dbMaxSizeUnit) !==
      normalizedDefaultDBMaxSize(defaults.dbMaxSize) ||
    formatDBMaxSize(draft.dbMaxMemory, draft.dbMaxMemoryUnit) !==
      normalizedDefaultDBMaxSize(defaults.dbMaxMemory) ||
    effectiveEndpoint(draft) !== defaults.selfTelemetryEndpoint.trim()
  )
}

export function hasNonDefaultRedactionValues(
  draft: SettingsDraft,
  defaults: SettingsValues
): boolean {
  return (
    !equalStringSlices(
      parsePatternLines(draft.blockedKeyPatterns),
      defaults.blockedKeyPatterns
    ) ||
    !equalStringSlices(
      parsePatternLines(draft.blockedValues),
      defaults.blockedValues
    )
  )
}

export function hasNonDefaultValues(
  draft: SettingsDraft,
  defaults: SettingsValues,
  options?: { ignoreOpenBrowser?: boolean }
): boolean {
  return (
    hasNonDefaultStartupValues(draft, defaults, options) ||
    hasNonDefaultRedactionValues(draft, defaults)
  )
}

function hasWhitespaceOrControl(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code <= 0x20 || code === 0x7f) return true
  }
  return /\s/.test(value)
}

function validateHost(raw: string): string | undefined {
  const host = raw.trim()
  if (!host) return 'Host cannot be empty.'
  if (hasWhitespaceOrControl(host)) {
    return 'Host cannot contain spaces or control characters.'
  }
  if (/[?%/@#[\]\\<>"`{}|^]/.test(host)) {
    return 'Use a plain hostname or IP address without brackets, slashes, or ports.'
  }
  if (host.includes(':')) {
    try {
      const parsed = new URL(`http://[${host}]`)
      if (parsed.port === '') return undefined
    } catch {
      return 'Enter a valid IPv6 address or remove the port suffix.'
    }
    return 'Enter a valid IPv6 address without a port suffix.'
  }
  return undefined
}

function parsePort(raw: string): number | null {
  const trimmed = raw.trim()
  if (!/^\d+$/.test(trimmed)) return null
  const value = Number(trimmed)
  if (!Number.isInteger(value) || value < 1 || value > 65535) return null
  return value
}

function validateEndpoint(raw: string): string | undefined {
  const trimmed = raw.trim()
  if (!trimmed) {
    return 'Enter a host:port (like localhost:4327) or http(s) URL.'
  }
  if (hasWhitespaceOrControl(trimmed)) {
    return 'Endpoint cannot contain spaces or control characters.'
  }
  if (trimmed.includes('#') || trimmed.includes('%')) {
    return 'Endpoint cannot include fragments or percent-encoding.'
  }
  if (trimmed.includes('\\')) {
    return 'Enter a host:port (like localhost:4327) or http(s) URL.'
  }
  if (trimmed.includes('://')) {
    let parsed: URL
    try {
      parsed = new URL(trimmed)
    } catch {
      return 'Enter a host:port (like localhost:4327) or http(s) URL.'
    }
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return 'Endpoint URL scheme must be http or https.'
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
      afterScheme.includes('?')
    ) {
      return 'Endpoint cannot include credentials, query parameters, or fragments.'
    }
    if (
      (rawPath !== '' && rawPath !== '/') ||
      (parsed.pathname !== '' && parsed.pathname !== '/')
    ) {
      return 'Endpoint URL cannot include a path.'
    }
    if (authority.endsWith(':')) {
      return 'Endpoint port must be between 1 and 65535.'
    }
    const hostname =
      parsed.hostname.startsWith('[') && parsed.hostname.endsWith(']')
        ? parsed.hostname.slice(1, -1)
        : parsed.hostname
    if (!hostname || validateHost(hostname)) {
      return 'Endpoint URL must include a valid host.'
    }
    if (parsed.port !== '' && parsePort(parsed.port) === null) {
      return 'Endpoint port must be between 1 and 65535.'
    }
    return undefined
  }

  let hostPart = ''
  let portPart = ''
  if (trimmed.startsWith('[')) {
    const closing = trimmed.indexOf(']')
    if (closing <= 1 || trimmed[closing + 1] !== ':') {
      return 'Enter a host:port (like localhost:4327) or http(s) URL.'
    }
    hostPart = trimmed.slice(1, closing)
    portPart = trimmed.slice(closing + 2)
    if (!hostPart.includes(':')) {
      return 'Enter a valid host:port with a port between 1 and 65535.'
    }
  } else {
    const colon = trimmed.indexOf(':')
    if (colon <= 0 || trimmed.indexOf(':', colon + 1) !== -1) {
      return 'Enter a host:port (like localhost:4327) or http(s) URL.'
    }
    hostPart = trimmed.slice(0, colon)
    portPart = trimmed.slice(colon + 1)
  }
  if (validateHost(hostPart) || parsePort(portPart) === null) {
    return 'Enter a valid host:port with a port between 1 and 65535.'
  }
  try {
    new URL(`http://${trimmed}`)
  } catch {
    return 'Enter a valid host:port with a port between 1 and 65535.'
  }
  return undefined
}

const MIN_DB_MAX_MEMORY_BYTES = 128n * ONE_MB

type StorageSizeValidation =
  { ok: true; bytes: bigint } | { ok: false; error: string }

function validateStorageSize(
  raw: string,
  unit: StorageUnit,
  hint: string
): StorageSizeValidation {
  const size = raw.trim()
  if (!size) {
    return {
      ok: false,
      error: `Enter a whole number (like 2), ${hint}.`,
    }
  }
  if (!/^\d+$/.test(size)) {
    return { ok: false, error: `Use a whole number, ${hint}.` }
  }
  const bytes = BigInt(size) * sizeMultiplier(unit)
  if (bytes > MAX_INT64) {
    return {
      ok: false,
      error: 'Size exceeds maximum supported 64-bit byte limit.',
    }
  }
  return { ok: true, bytes }
}

function validateDBMaxSize(raw: string, unit: StorageUnit): string | undefined {
  const result = validateStorageSize(raw, unit, 'or 0 for no limit')
  return result.ok ? undefined : result.error
}

function validateDBMaxMemory(
  raw: string,
  unit: StorageUnit
): string | undefined {
  const result = validateStorageSize(raw, unit, 'minimum 128MB')
  if (!result.ok) return result.error
  if (result.bytes < MIN_DB_MAX_MEMORY_BYTES) {
    return 'Minimum memory limit is 128MB.'
  }
  return undefined
}

const utf8Encoder = new TextEncoder()

function hasControlChar(value: string): boolean {
  for (let i = 0; i < value.length; i++) {
    const code = value.charCodeAt(i)
    if (code < 0x20 || code === 0x7f) return true
  }
  return false
}

function validateSinglePattern(
  expr: string,
  lineNumber: number
): string | undefined {
  if (hasControlChar(expr)) {
    return `Line ${lineNumber}: cannot contain control characters.`
  }
  if (utf8Encoder.encode(expr).length > MAX_CUSTOM_PATTERN_LENGTH) {
    return `Line ${lineNumber}: pattern exceeds ${MAX_CUSTOM_PATTERN_LENGTH} characters.`
  }
  const result = validateGoRe2Pattern(expr)
  if (result.ok) return undefined

  switch (result.kind) {
    case 'lookaround':
      return `Line ${lineNumber}: Go regular expressions do not support lookarounds.`
    case 'empty-match':
      return `Line ${lineNumber}: pattern matches empty text (like .*) and would mask every value.`
    case 'escape':
      if (result.escapeChar) {
        return `Line ${lineNumber}: invalid escape \\${result.escapeChar} (double backslashes as \\\\ for literal paths).`
      }
      return `Line ${lineNumber}: invalid regular expression (double backslashes as \\\\ for literal paths).`
    case 'syntax':
      if (expr.includes('\\')) {
        return `Line ${lineNumber}: invalid regular expression (double backslashes as \\\\ for literal paths).`
      }
      return `Line ${lineNumber}: invalid regular expression.`
  }
}

function validatePatternLines(raw: string): string | undefined {
  const lines = raw.split(/\r?\n/)
  let nonEmptyCount = 0
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i] ?? ''
    if (hasControlChar(line)) {
      return `Line ${i + 1}: cannot contain control characters.`
    }
    const trimmed = line.trim()
    if (!trimmed) continue
    nonEmptyCount += 1
    if (nonEmptyCount > MAX_CUSTOM_PATTERNS) {
      return `Use at most ${MAX_CUSTOM_PATTERNS} patterns.`
    }
    const err = validateSinglePattern(trimmed, i + 1)
    if (err) return err
  }
  return undefined
}

export function validateStartupDraft(
  draft: SettingsDraft
): SettingValidationErrors {
  const errors: SettingValidationErrors = {}

  const hostError = validateHost(draft.host)
  if (hostError) errors.host = hostError

  const portFields = [
    ['browserPort', draft.browserPort],
    ['httpPort', draft.httpPort],
    ['grpcPort', draft.grpcPort],
  ] as const

  const seenPorts = new Map<number, 'browserPort' | 'httpPort' | 'grpcPort'>()
  for (const [field, raw] of portFields) {
    const parsed = parsePort(raw)
    if (parsed === null) {
      errors[field] = 'Port must be a whole number from 1 to 65535.'
      continue
    }
    const existing = seenPorts.get(parsed)
    if (existing) {
      errors[field] = `Already used by ${SETTING_LABELS[existing]}.`
    } else {
      seenPorts.set(parsed, field)
    }
  }

  const sizeError = validateDBMaxSize(draft.dbMaxSize, draft.dbMaxSizeUnit)
  if (sizeError) errors.dbMaxSize = sizeError

  const memoryError = validateDBMaxMemory(
    draft.dbMaxMemory,
    draft.dbMaxMemoryUnit
  )
  if (memoryError) errors.dbMaxMemory = memoryError

  if (draft.selfTelemetryEnabled) {
    const endpointError = validateEndpoint(draft.selfTelemetryEndpoint)
    if (endpointError) errors.selfTelemetryEndpoint = endpointError
  }

  return errors
}

export function validateRedactionDraft(
  draft: SettingsDraft
): SettingValidationErrors {
  const errors: SettingValidationErrors = {}

  const keyPatternsError = validatePatternLines(draft.blockedKeyPatterns)
  if (keyPatternsError) errors.blockedKeyPatterns = keyPatternsError

  const valuePatternsError = validatePatternLines(draft.blockedValues)
  if (valuePatternsError) errors.blockedValues = valuePatternsError

  return errors
}

export function validateSettingsDraft(
  draft: SettingsDraft
): SettingValidationErrors {
  return {
    ...validateStartupDraft(draft),
    ...validateRedactionDraft(draft),
  }
}

function applyStorageSettingToPayload(
  value: string,
  unit: StorageUnit,
  defaultRaw: string,
  savedRaw: string | null | undefined
): string | undefined {
  const formatted = formatDBMaxSize(value, unit)
  if (savedRaw !== undefined && savedRaw !== null) {
    const parsedSaved = parseDBMaxSize(savedRaw)
    if (formatted === formatDBMaxSize(parsedSaved.value, parsedSaved.unit)) {
      return savedRaw !== defaultRaw ? savedRaw : undefined
    }
    return formatted !== normalizedDefaultDBMaxSize(defaultRaw)
      ? formatted
      : undefined
  }
  return formatted !== normalizedDefaultDBMaxSize(defaultRaw)
    ? formatted
    : undefined
}

function applyStartupDraftToPayload(
  payload: SavedSettings,
  draft: SettingsDraft,
  defaults: SettingsValues,
  saved?: SavedSettings
): void {
  const host = draft.host.trim()
  if (host !== defaults.host) payload.host = host

  const httpPort = parsePort(draft.httpPort)
  if (httpPort !== null && httpPort !== defaults.httpPort) {
    payload.httpPort = httpPort
  }

  const grpcPort = parsePort(draft.grpcPort)
  if (grpcPort !== null && grpcPort !== defaults.grpcPort) {
    payload.grpcPort = grpcPort
  }

  const browserPort = parsePort(draft.browserPort)
  if (browserPort !== null && browserPort !== defaults.browserPort) {
    payload.browserPort = browserPort
  }

  if (draft.openBrowser !== defaults.openBrowser) {
    payload.openBrowser = draft.openBrowser
  }

  const nextSize = applyStorageSettingToPayload(
    draft.dbMaxSize,
    draft.dbMaxSizeUnit,
    defaults.dbMaxSize,
    saved?.dbMaxSize
  )
  if (nextSize !== undefined) payload.dbMaxSize = nextSize

  const nextMemory = applyStorageSettingToPayload(
    draft.dbMaxMemory,
    draft.dbMaxMemoryUnit,
    defaults.dbMaxMemory,
    saved?.dbMaxMemory
  )
  if (nextMemory !== undefined) payload.dbMaxMemory = nextMemory

  const endpoint = effectiveEndpoint(draft)
  if (endpoint !== defaults.selfTelemetryEndpoint.trim()) {
    payload.selfTelemetryEndpoint = endpoint
  }
}

function applyRedactionDraftToPayload(
  payload: SavedSettings,
  draft: SettingsDraft,
  defaults: SettingsValues
): void {
  const keyPatterns = parsePatternLines(draft.blockedKeyPatterns)
  if (!equalStringSlices(keyPatterns, defaults.blockedKeyPatterns)) {
    payload.blockedKeyPatterns = keyPatterns
  }

  const valuePatterns = parsePatternLines(draft.blockedValues)
  if (!equalStringSlices(valuePatterns, defaults.blockedValues)) {
    payload.blockedValues = valuePatterns
  }
}

export function buildSavedStartupPayload(
  draft: SettingsDraft,
  defaults: SettingsValues,
  saved?: SavedSettings
): SavedSettings {
  const payload: SavedSettings = {}
  applyStartupDraftToPayload(payload, draft, defaults, saved)
  if (saved?.blockedKeyPatterns && saved.blockedKeyPatterns.length > 0) {
    payload.blockedKeyPatterns = [...saved.blockedKeyPatterns]
  }
  if (saved?.blockedValues && saved.blockedValues.length > 0) {
    payload.blockedValues = [...saved.blockedValues]
  }
  return payload
}

export function buildSavedRedactionPayload(
  draft: SettingsDraft,
  defaults: SettingsValues,
  saved?: SavedSettings
): SavedSettings {
  const payload: SavedSettings = {}
  if (saved?.host !== undefined && saved.host !== null) {
    payload.host = saved.host
  }
  if (saved?.httpPort !== undefined && saved.httpPort !== null) {
    payload.httpPort = saved.httpPort
  }
  if (saved?.grpcPort !== undefined && saved.grpcPort !== null) {
    payload.grpcPort = saved.grpcPort
  }
  if (saved?.browserPort !== undefined && saved.browserPort !== null) {
    payload.browserPort = saved.browserPort
  }
  if (saved?.openBrowser !== undefined && saved.openBrowser !== null) {
    payload.openBrowser = saved.openBrowser
  }
  if (saved?.dbMaxSize !== undefined && saved.dbMaxSize !== null) {
    payload.dbMaxSize = saved.dbMaxSize
  }
  if (saved?.dbMaxMemory !== undefined && saved.dbMaxMemory !== null) {
    payload.dbMaxMemory = saved.dbMaxMemory
  }
  if (
    saved?.selfTelemetryEndpoint !== undefined &&
    saved.selfTelemetryEndpoint !== null
  ) {
    payload.selfTelemetryEndpoint = saved.selfTelemetryEndpoint
  }
  applyRedactionDraftToPayload(payload, draft, defaults)
  return payload
}

function copySavedSettings(
  saved: SavedSettings,
  defaults: SettingsValues
): SavedSettings {
  const payload: SavedSettings = {}
  if (saved.host !== undefined && saved.host !== null) payload.host = saved.host
  if (saved.httpPort !== undefined && saved.httpPort !== null) {
    payload.httpPort = saved.httpPort
  }
  if (saved.grpcPort !== undefined && saved.grpcPort !== null) {
    payload.grpcPort = saved.grpcPort
  }
  if (saved.browserPort !== undefined && saved.browserPort !== null) {
    payload.browserPort = saved.browserPort
  }
  if (saved.openBrowser !== undefined && saved.openBrowser !== null) {
    payload.openBrowser = saved.openBrowser
  }
  if (saved.dbMaxSize !== undefined && saved.dbMaxSize !== null) {
    payload.dbMaxSize = saved.dbMaxSize
  }
  if (saved.dbMaxMemory !== undefined && saved.dbMaxMemory !== null) {
    payload.dbMaxMemory = saved.dbMaxMemory
  }
  if (
    saved.selfTelemetryEndpoint !== undefined &&
    saved.selfTelemetryEndpoint !== null
  ) {
    payload.selfTelemetryEndpoint = saved.selfTelemetryEndpoint
  }
  if (
    saved.blockedKeyPatterns !== undefined &&
    saved.blockedKeyPatterns !== null &&
    !equalStringSlices(saved.blockedKeyPatterns, defaults.blockedKeyPatterns)
  ) {
    payload.blockedKeyPatterns = [...saved.blockedKeyPatterns]
  }
  if (
    saved.blockedValues !== undefined &&
    saved.blockedValues !== null &&
    !equalStringSlices(saved.blockedValues, defaults.blockedValues)
  ) {
    payload.blockedValues = [...saved.blockedValues]
  }
  return payload
}

export function buildSavedSingleFieldPayload(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): SavedSettings {
  const payload = copySavedSettings(snapshot.saved, snapshot.defaults)
  const defaults = snapshot.defaults
  switch (field) {
    case 'host': {
      const host = draft.host.trim()
      if (host !== defaults.host) payload.host = host
      else delete payload.host
      break
    }
    case 'httpPort':
    case 'grpcPort':
    case 'browserPort': {
      const port = parsePort(draft[field])
      if (port !== null && port !== defaults[field]) payload[field] = port
      else delete payload[field]
      break
    }
    case 'openBrowser': {
      if (draft.openBrowser !== defaults.openBrowser) {
        payload.openBrowser = draft.openBrowser
      } else {
        delete payload.openBrowser
      }
      break
    }
    case 'dbMaxSize': {
      const nextSize = applyStorageSettingToPayload(
        draft.dbMaxSize,
        draft.dbMaxSizeUnit,
        defaults.dbMaxSize,
        snapshot.saved.dbMaxSize
      )
      if (nextSize !== undefined) payload.dbMaxSize = nextSize
      else delete payload.dbMaxSize
      break
    }
    case 'dbMaxMemory': {
      const nextMemory = applyStorageSettingToPayload(
        draft.dbMaxMemory,
        draft.dbMaxMemoryUnit,
        defaults.dbMaxMemory,
        snapshot.saved.dbMaxMemory
      )
      if (nextMemory !== undefined) payload.dbMaxMemory = nextMemory
      else delete payload.dbMaxMemory
      break
    }
    case 'selfTelemetryEndpoint': {
      const endpoint = effectiveEndpoint(draft)
      if (endpoint !== defaults.selfTelemetryEndpoint.trim()) {
        payload.selfTelemetryEndpoint = endpoint
      } else {
        delete payload.selfTelemetryEndpoint
      }
      break
    }
    case 'blockedKeyPatterns': {
      const patterns = parsePatternLines(draft.blockedKeyPatterns)
      if (!equalStringSlices(patterns, defaults.blockedKeyPatterns)) {
        payload.blockedKeyPatterns = patterns
      } else {
        delete payload.blockedKeyPatterns
      }
      break
    }
    case 'blockedValues': {
      const patterns = parsePatternLines(draft.blockedValues)
      if (!equalStringSlices(patterns, defaults.blockedValues)) {
        payload.blockedValues = patterns
      } else {
        delete payload.blockedValues
      }
      break
    }
  }
  return payload
}

export function buildResetStartupPayload(
  snapshot: SettingsSnapshot,
  options?: { ignoreOpenBrowser?: boolean }
): SavedSettings {
  const defaultDraft = draftFromValues(snapshot.defaults)
  if (options?.ignoreOpenBrowser) {
    defaultDraft.openBrowser =
      snapshot.saved.openBrowser ?? snapshot.defaults.openBrowser
  }
  return buildSavedStartupPayload(
    defaultDraft,
    snapshot.defaults,
    snapshot.saved
  )
}

export function buildResetRedactionPayload(
  snapshot: SettingsSnapshot
): SavedSettings {
  const defaultDraft = draftFromValues(snapshot.defaults)
  return buildSavedRedactionPayload(
    defaultDraft,
    snapshot.defaults,
    snapshot.saved
  )
}

function equalValues(left: SettingsValues, right: SettingsValues): boolean {
  return (
    left.host === right.host &&
    left.httpPort === right.httpPort &&
    left.grpcPort === right.grpcPort &&
    left.browserPort === right.browserPort &&
    left.openBrowser === right.openBrowser &&
    left.dbMaxSize === right.dbMaxSize &&
    left.dbMaxMemory === right.dbMaxMemory &&
    left.selfTelemetryEndpoint === right.selfTelemetryEndpoint &&
    equalStringSlices(left.blockedKeyPatterns, right.blockedKeyPatterns) &&
    equalStringSlices(left.blockedValues, right.blockedValues)
  )
}

function equalSaved(left: SavedSettings, right: SavedSettings): boolean {
  if (
    (left.host ?? null) !== (right.host ?? null) ||
    (left.httpPort ?? null) !== (right.httpPort ?? null) ||
    (left.grpcPort ?? null) !== (right.grpcPort ?? null) ||
    (left.browserPort ?? null) !== (right.browserPort ?? null) ||
    (left.openBrowser ?? null) !== (right.openBrowser ?? null) ||
    (left.dbMaxSize ?? null) !== (right.dbMaxSize ?? null) ||
    (left.dbMaxMemory ?? null) !== (right.dbMaxMemory ?? null) ||
    (left.selfTelemetryEndpoint ?? null) !==
      (right.selfTelemetryEndpoint ?? null)
  ) {
    return false
  }
  const leftKeys = left.blockedKeyPatterns ?? null
  const rightKeys = right.blockedKeyPatterns ?? null
  if ((leftKeys === null) !== (rightKeys === null)) return false
  if (leftKeys && rightKeys && !equalStringSlices(leftKeys, rightKeys)) {
    return false
  }
  const leftVals = left.blockedValues ?? null
  const rightVals = right.blockedValues ?? null
  if ((leftVals === null) !== (rightVals === null)) return false
  if (leftVals && rightVals && !equalStringSlices(leftVals, rightVals)) {
    return false
  }
  return true
}

export function areSettingsSnapshotsEqual(
  left: SettingsSnapshot,
  right: SettingsSnapshot
): boolean {
  if (left.restartRequired !== right.restartRequired) return false
  if (
    !equalStringSlices(left.restartRequiredFields, right.restartRequiredFields)
  ) {
    return false
  }
  for (const field of SETTING_FIELDS) {
    if (left.sources[field] !== right.sources[field]) return false
  }
  return (
    equalValues(left.effective, right.effective) &&
    equalSaved(left.saved, right.saved) &&
    equalValues(left.defaults, right.defaults)
  )
}

export function mergeDraftWithSnapshot(
  draft: SettingsDraft,
  nextSnapshot: SettingsSnapshot,
  prevSnapshot: SettingsSnapshot | null,
  overrideFields?: ReadonlySet<SettingField>
): SettingsDraft {
  const refreshed = draftFromSnapshot(nextSnapshot)
  if (!prevSnapshot) return refreshed
  const next: SettingsDraft = { ...draft }
  for (const field of SETTING_FIELDS) {
    const shouldSync =
      overrideFields?.has(field) ||
      !isSettingFieldDirty(field, draft, prevSnapshot)
    if (!shouldSync) continue
    switch (field) {
      case 'host':
        next.host = refreshed.host
        break
      case 'httpPort':
        next.httpPort = refreshed.httpPort
        break
      case 'grpcPort':
        next.grpcPort = refreshed.grpcPort
        break
      case 'browserPort':
        next.browserPort = refreshed.browserPort
        break
      case 'openBrowser':
        next.openBrowser = refreshed.openBrowser
        break
      case 'dbMaxSize':
        next.dbMaxSize = refreshed.dbMaxSize
        next.dbMaxSizeUnit = refreshed.dbMaxSizeUnit
        break
      case 'dbMaxMemory':
        next.dbMaxMemory = refreshed.dbMaxMemory
        next.dbMaxMemoryUnit = refreshed.dbMaxMemoryUnit
        break
      case 'selfTelemetryEndpoint':
        next.selfTelemetryEnabled = refreshed.selfTelemetryEnabled
        next.selfTelemetryEndpoint = refreshed.selfTelemetryEndpoint
        break
      case 'blockedKeyPatterns':
        next.blockedKeyPatterns = refreshed.blockedKeyPatterns
        break
      case 'blockedValues':
        next.blockedValues = refreshed.blockedValues
        break
    }
  }
  return next
}

export function buildSavedPayload(
  draft: SettingsDraft,
  defaults: SettingsValues,
  saved?: SavedSettings
): SavedSettings {
  const payload: SavedSettings = {}
  applyStartupDraftToPayload(payload, draft, defaults, saved)
  applyRedactionDraftToPayload(payload, draft, defaults)
  return payload
}
