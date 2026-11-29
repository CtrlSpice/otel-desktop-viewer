import type {
  SavedSettings,
  SettingField,
  SettingsSnapshot,
  SettingsValues,
} from '@/types/api-types'

export type SettingsDraft = {
  host: string
  httpPort: string
  grpcPort: string
  browserPort: string
  openBrowser: boolean
  dbMaxSize: string
  selfTelemetryEndpoint: string
}

export type SettingValidationErrors = Partial<Record<SettingField, string>>

export const SETTING_FIELDS: readonly SettingField[] = [
  'host',
  'browserPort',
  'httpPort',
  'grpcPort',
  'openBrowser',
  'dbMaxSize',
  'selfTelemetryEndpoint',
]

export const SETTING_LABELS: Record<SettingField, string> = {
  host: 'Host',
  httpPort: 'OTLP HTTP port',
  grpcPort: 'OTLP gRPC port',
  browserPort: 'Browser UI port',
  openBrowser: 'Open browser on startup',
  dbMaxSize: 'Max capture size',
  selfTelemetryEndpoint: 'Self-telemetry',
}

export function draftFromValues(values: SettingsValues): SettingsDraft {
  return {
    host: values.host,
    httpPort: String(values.httpPort),
    grpcPort: String(values.grpcPort),
    browserPort: String(values.browserPort),
    openBrowser: values.openBrowser,
    dbMaxSize: values.dbMaxSize,
    selfTelemetryEndpoint: values.selfTelemetryEndpoint,
  }
}

export function draftFromSnapshot(snapshot: SettingsSnapshot): SettingsDraft {
  const saved = snapshot.saved
  const defaults = snapshot.defaults
  return {
    host: saved.host ?? defaults.host,
    httpPort: String(saved.httpPort ?? defaults.httpPort),
    grpcPort: String(saved.grpcPort ?? defaults.grpcPort),
    browserPort: String(saved.browserPort ?? defaults.browserPort),
    openBrowser: saved.openBrowser ?? defaults.openBrowser,
    dbMaxSize: saved.dbMaxSize ?? defaults.dbMaxSize,
    selfTelemetryEndpoint:
      saved.selfTelemetryEndpoint ?? defaults.selfTelemetryEndpoint,
  }
}

export function isDraftDirty(
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  const baseline = draftFromSnapshot(snapshot)
  return (
    draft.host.trim() !== baseline.host.trim() ||
    draft.httpPort.trim() !== baseline.httpPort.trim() ||
    draft.grpcPort.trim() !== baseline.grpcPort.trim() ||
    draft.browserPort.trim() !== baseline.browserPort.trim() ||
    draft.openBrowser !== baseline.openBrowser ||
    draft.dbMaxSize.trim() !== baseline.dbMaxSize.trim() ||
    draft.selfTelemetryEndpoint.trim() !== baseline.selfTelemetryEndpoint.trim()
  )
}

export function hasNonDefaultValues(
  draft: SettingsDraft,
  defaults: SettingsValues
): boolean {
  return (
    draft.host.trim() !== defaults.host ||
    draft.httpPort.trim() !== String(defaults.httpPort) ||
    draft.grpcPort.trim() !== String(defaults.grpcPort) ||
    draft.browserPort.trim() !== String(defaults.browserPort) ||
    draft.openBrowser !== defaults.openBrowser ||
    draft.dbMaxSize.trim() !== defaults.dbMaxSize ||
    draft.selfTelemetryEndpoint.trim() !== defaults.selfTelemetryEndpoint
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
  if (/[?%/@#[\]\\]/.test(host)) {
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
  if (!trimmed) return undefined
  if (hasWhitespaceOrControl(trimmed)) {
    return 'Endpoint cannot contain spaces or control characters.'
  }
  if (trimmed.includes('://')) {
    let parsed: URL
    try {
      parsed = new URL(trimmed)
    } catch {
      return 'Enter a valid http(s) URL or host:port endpoint.'
    }
    if (parsed.protocol !== 'http:' && parsed.protocol !== 'https:') {
      return 'Endpoint URL scheme must be http or https.'
    }
    if (parsed.username || parsed.password || parsed.search || parsed.hash) {
      return 'Endpoint cannot include credentials, query parameters, or fragments.'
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
      return 'Enter a valid http(s) URL or host:port endpoint.'
    }
    hostPart = trimmed.slice(1, closing)
    portPart = trimmed.slice(closing + 2)
  } else {
    const colon = trimmed.indexOf(':')
    if (colon <= 0 || trimmed.indexOf(':', colon + 1) !== -1) {
      return 'Enter a valid http(s) URL or host:port endpoint.'
    }
    hostPart = trimmed.slice(0, colon)
    portPart = trimmed.slice(colon + 1)
  }
  if (validateHost(hostPart) || parsePort(portPart) === null) {
    return 'Enter a valid host:port with a port between 1 and 65535.'
  }
  return undefined
}

export function validateSettingsDraft(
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

  const parsedPorts: {
    field: 'browserPort' | 'httpPort' | 'grpcPort'
    port: number
  }[] = []
  for (const [field, raw] of portFields) {
    const parsed = parsePort(raw)
    if (parsed === null) {
      errors[field] = 'Port must be a whole number from 1 to 65535.'
    } else {
      parsedPorts.push({ field, port: parsed })
    }
  }

  for (let i = 0; i < parsedPorts.length; i++) {
    for (let j = i + 1; j < parsedPorts.length; j++) {
      if (parsedPorts[i]!.port === parsedPorts[j]!.port) {
        errors[parsedPorts[i]!.field] =
          'Viewer, OTLP HTTP, and OTLP gRPC ports must be distinct.'
        errors[parsedPorts[j]!.field] =
          'Viewer, OTLP HTTP, and OTLP gRPC ports must be distinct.'
      }
    }
  }

  const size = draft.dbMaxSize.trim()
  if (!size) {
    errors.dbMaxSize = 'Enter a size like 512MB, 2GB, or 0 to disable pruning.'
  } else if (!/^\d+\s*(?:B|KB|MB|GB|TB)?$/i.test(size)) {
    errors.dbMaxSize = 'Use a whole size with B, KB, MB, GB, or TB, or 0.'
  }

  const endpointError = validateEndpoint(draft.selfTelemetryEndpoint)
  if (endpointError) errors.selfTelemetryEndpoint = endpointError

  return errors
}

export function buildSavedPayload(
  draft: SettingsDraft,
  defaults: SettingsValues
): SavedSettings {
  const payload: SavedSettings = {}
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

  const dbMaxSize = draft.dbMaxSize.trim()
  if (dbMaxSize !== defaults.dbMaxSize) {
    payload.dbMaxSize = dbMaxSize
  }

  const endpoint = draft.selfTelemetryEndpoint.trim()
  if (endpoint !== defaults.selfTelemetryEndpoint) {
    payload.selfTelemetryEndpoint = endpoint
  }

  return payload
}

export function formatRunningValue(
  field: SettingField,
  values: SettingsValues
): string {
  if (field === 'openBrowser') return values.openBrowser ? 'On' : 'Off'
  if (field === 'selfTelemetryEndpoint') {
    return values.selfTelemetryEndpoint || 'Off'
  }
  return String(values[field])
}

export function differsFromRunning(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): boolean {
  const running = snapshot.effective
  switch (field) {
    case 'host':
      return draft.host.trim() !== running.host
    case 'httpPort':
      return draft.httpPort.trim() !== String(running.httpPort)
    case 'grpcPort':
      return draft.grpcPort.trim() !== String(running.grpcPort)
    case 'browserPort':
      return draft.browserPort.trim() !== String(running.browserPort)
    case 'openBrowser':
      return draft.openBrowser !== running.openBrowser
    case 'dbMaxSize':
      return draft.dbMaxSize.trim() !== running.dbMaxSize
    case 'selfTelemetryEndpoint':
      return (
        draft.selfTelemetryEndpoint.trim() !== running.selfTelemetryEndpoint
      )
  }
}

export function overrideNote(
  field: SettingField,
  draft: SettingsDraft,
  snapshot: SettingsSnapshot
): string {
  const running = formatRunningValue(field, snapshot.effective)
  const differs = differsFromRunning(field, draft, snapshot)
  if (snapshot.sources[field] === 'flag') {
    return differs
      ? `Currently ${running} from a CLI flag. Saving updates the default when no flag is passed.`
      : `Set to ${running} by a CLI flag for this run. Saving updates the default when no flag is passed.`
  }
  if (differs) {
    return `Currently running: ${running}.`
  }
  return ''
}
