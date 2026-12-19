import type {
  DatabaseList,
  MetricsOverview,
  MetricsOverviewBucket,
  SavedSettings,
  SettingField,
  SettingSource,
  SettingsSnapshot,
  SettingsSources,
  SettingsValues,
  Stats,
} from '@/types/api-types'
import type { JsonStats } from '@/types/wire-types'
import type { QueryNode } from '@/search/model'
import {
  callAppAPI,
  callRPC,
  convertQueryTreeForBackend,
  named,
  type MetricsOverviewWireOptions,
} from './telemetry-request'
import { traceAPI } from './signals/trace-service'
import { logAPI } from './signals/log-service'
import { metricAPI } from './signals/metric-service'
import { evalAPI } from './signals/eval-service'
import { discoveryAPI } from './discovery/discovery-service'
import { attributeSearchAPI } from './discovery/attribute-search-service'
export { JsonRpcError } from './service-error'
export {
  RequestAbortedError,
  isAbortError,
  convertQueryTreeForBackend,
  type SearchSort,
  type QueryTimeBound,
} from './telemetry-request'

// oxlint-disable-next-line anti-slop/no-unknown-parameters -- Validates the raw wire value before bigint conversion.
function bigintFromWire(value: unknown): bigint {
  // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Rejects non-string wire values before bigint conversion so rounded JSON numbers cannot be accepted as exact integers.
  if (typeof value !== 'string') {
    // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Reports the rejected wire value's runtime type in the boundary validation error.
    const received = value === null ? 'null' : typeof value
    throw new Error(
      `Invalid bigint wire value: expected string, got ${received}`
    )
  }
  return BigInt(value)
}

// oxlint-disable-next-line anti-slop/no-unknown-parameters -- Accepts null; otherwise delegates to the validating wire decoder.
function nullableBigintFromWire(value: unknown): bigint | null {
  return value === null ? null : bigintFromWire(value)
}

function statsFromJSON(json: JsonStats): Stats {
  const stats: Stats = {
    storage: json.storage,
    traces: {
      ...json.traces,
      lastReceived: nullableBigintFromWire(json.traces.lastReceived),
    },
    logs: {
      ...json.logs,
      lastReceived: nullableBigintFromWire(json.logs.lastReceived),
    },
    metrics: {
      ...json.metrics,
      lastReceived: nullableBigintFromWire(json.metrics.lastReceived),
    },
    rejections: (json.rejections ?? []).map(r => ({
      ...r,
      samples: r.samples ?? [],
      firstSeen: nullableBigintFromWire(r.firstSeen),
      lastSeen: nullableBigintFromWire(r.lastSeen),
    })),
  }
  if (json.evals) {
    stats.evals = {
      ...json.evals,
      lastReceived: nullableBigintFromWire(json.evals.lastReceived),
    }
  }
  return stats
}

const SETTING_FIELDS: SettingField[] = [
  'host',
  'httpPort',
  'grpcPort',
  'browserPort',
  'openBrowser',
  'dbMaxSize',
  'dbMaxMemory',
  'selfTelemetryEndpoint',
  'blockedKeyPatterns',
  'blockedValues',
]

export type MetricsOverviewOptions = {
  startTime?: string | null
  endTime?: string | null
  targetBuckets?: number
  query?: QueryNode | null
}

const DECIMAL_NS_PATTERN = /^[0-9]+$/

function isPlainObject(
  value:
    | DatabaseList
    | DatabaseList['databases'][number]
    | MetricsOverview
    | MetricsOverviewBucket
    | SettingsSnapshot
    | SettingsValues
    | SavedSettings
    | SettingsSources
): boolean {
  return Object.prototype.toString.call(value) === '[object Object]'
}

function isDecimalNs(value: string): boolean {
  return isStringValue(value) && DECIMAL_NS_PATTERN.test(value)
}

function isNullableDecimalNs(value: string | null): boolean {
  return value === null || isDecimalNs(value)
}

function isNonNegativeInteger(value: number): boolean {
  return Number.isInteger(value) && value >= 0
}

function isMetricsOverviewBucket(entry: MetricsOverviewBucket): boolean {
  return (
    isPlainObject(entry) &&
    isDecimalNs(entry.bucketStart) &&
    isStringValue(entry.serviceIdentity) &&
    isStringValue(entry.serviceName) &&
    isStringValue(entry.serviceNamespace) &&
    isNonNegativeInteger(entry.metricCount) &&
    isNonNegativeInteger(entry.datapointCount)
  )
}

function validateMetricsOverview(raw: MetricsOverview): MetricsOverview {
  if (
    !isPlainObject(raw) ||
    !isNullableDecimalNs(raw.startTime) ||
    !isNullableDecimalNs(raw.endTime) ||
    !isNullableDecimalNs(raw.bucketWidthNs) ||
    !Array.isArray(raw.buckets) ||
    !raw.buckets.every(isMetricsOverviewBucket)
  ) {
    throw new Error('The viewer returned an invalid metrics overview payload')
  }
  return {
    startTime: raw.startTime,
    endTime: raw.endTime,
    bucketWidthNs: raw.bucketWidthNs,
    buckets: raw.buckets,
  }
}

function isStringValue(value: string): boolean {
  // oxlint-disable-next-line anti-slop/no-runtime-typeof -- Validates string wire fields at the /api/settings HTTP boundary.
  return typeof value === 'string'
}

function isBooleanValue(value: boolean): boolean {
  return value === true || value === false
}

function isPortValue(value: number): boolean {
  return Number.isInteger(value) && value >= 1 && value <= 65535
}

function isSettingSource(value: SettingSource): boolean {
  return value === 'default' || value === 'file' || value === 'flag'
}

function isStringArray(value: string[]): boolean {
  return Array.isArray(value) && value.every(isStringValue)
}

function isOptionalStringArray(value: string[] | null | undefined): boolean {
  return value === undefined || value === null || isStringArray(value)
}

function isSettingsValues(values: SettingsValues): boolean {
  return (
    isPlainObject(values) &&
    isStringValue(values.host) &&
    isPortValue(values.httpPort) &&
    isPortValue(values.grpcPort) &&
    isPortValue(values.browserPort) &&
    isBooleanValue(values.openBrowser) &&
    isStringValue(values.dbMaxSize) &&
    isStringValue(values.dbMaxMemory) &&
    isStringValue(values.selfTelemetryEndpoint) &&
    isStringArray(values.blockedKeyPatterns) &&
    isStringArray(values.blockedValues)
  )
}

function isOptionalString(value: string | null | undefined): boolean {
  return value === undefined || value === null || isStringValue(value)
}

function isOptionalPort(value: number | null | undefined): boolean {
  return value === undefined || value === null || isPortValue(value)
}

function isOptionalBoolean(value: boolean | null | undefined): boolean {
  return value === undefined || value === null || isBooleanValue(value)
}

function isSavedSettings(saved: SavedSettings): boolean {
  return (
    isPlainObject(saved) &&
    isOptionalString(saved.host) &&
    isOptionalPort(saved.httpPort) &&
    isOptionalPort(saved.grpcPort) &&
    isOptionalPort(saved.browserPort) &&
    isOptionalBoolean(saved.openBrowser) &&
    isOptionalString(saved.dbMaxSize) &&
    isOptionalString(saved.dbMaxMemory) &&
    isOptionalString(saved.selfTelemetryEndpoint) &&
    isOptionalStringArray(saved.blockedKeyPatterns) &&
    isOptionalStringArray(saved.blockedValues)
  )
}

function validateSettingsSnapshot(
  snapshot: SettingsSnapshot
): SettingsSnapshot {
  if (
    !isPlainObject(snapshot) ||
    !isSettingsValues(snapshot.effective) ||
    !isSettingsValues(snapshot.defaults) ||
    !isSavedSettings(snapshot.saved) ||
    !isPlainObject(snapshot.sources) ||
    !isBooleanValue(snapshot.restartRequired) ||
    !Array.isArray(snapshot.restartRequiredFields)
  ) {
    throw new Error('The viewer returned an invalid settings payload')
  }
  for (const field of SETTING_FIELDS) {
    if (!isSettingSource(snapshot.sources[field])) {
      throw new Error('The viewer returned an invalid settings payload')
    }
  }
  for (const field of snapshot.restartRequiredFields) {
    if (!SETTING_FIELDS.includes(field)) {
      throw new Error('The viewer returned an invalid settings payload')
    }
  }
  return snapshot
}

function isDatabaseEntry(entry: DatabaseList['databases'][number]): boolean {
  return (
    isPlainObject(entry) &&
    isStringValue(entry.name) &&
    Number.isFinite(entry.sizeBytes) &&
    entry.sizeBytes >= 0 &&
    isStringValue(entry.modifiedAt) &&
    isBooleanValue(entry.active)
  )
}

function validateDatabaseList(list: DatabaseList): DatabaseList {
  if (
    !isPlainObject(list) ||
    !isBooleanValue(list.managed) ||
    !isStringValue(list.active) ||
    !Array.isArray(list.databases) ||
    !list.databases.every(isDatabaseEntry)
  ) {
    throw new Error('The viewer returned an invalid databases payload')
  }
  return list
}

export let telemetryAPI = {
  ...traceAPI,
  ...logAPI,
  ...metricAPI,
  ...evalAPI,
  ...discoveryAPI,
  ...attributeSearchAPI,
  // Managed database sessions
  listDatabases: async (signal?: AbortSignal): Promise<DatabaseList> =>
    validateDatabaseList(
      await callAppAPI<DatabaseList>('/api/databases', { signal })
    ),

  openDatabase: async (
    name: string,
    signal?: AbortSignal
  ): Promise<DatabaseList> =>
    validateDatabaseList(
      await callAppAPI<DatabaseList>('/api/databases/active', {
        method: 'PUT',
        body: JSON.stringify({ name }),
        signal,
      })
    ),

  newDatabase: async (
    name: string,
    signal?: AbortSignal
  ): Promise<DatabaseList> =>
    validateDatabaseList(
      await callAppAPI<DatabaseList>('/api/databases', {
        method: 'POST',
        body: JSON.stringify({ name }),
        signal,
      })
    ),

  // Startup settings
  getSettings: async (signal?: AbortSignal): Promise<SettingsSnapshot> =>
    validateSettingsSnapshot(
      await callAppAPI<SettingsSnapshot>('/api/settings', { signal })
    ),

  updateSettings: async (
    saved: SavedSettings,
    signal?: AbortSignal
  ): Promise<SettingsSnapshot> =>
    validateSettingsSnapshot(
      await callAppAPI<SettingsSnapshot>('/api/settings', {
        method: 'PUT',
        body: JSON.stringify(saved),
        signal,
      })
    ),

  // App config and stats methods
  getImportConfig: async (
    signal?: AbortSignal
  ): Promise<{ otlpHttpPort: number; otlpGrpcPort?: number }> => {
    const config = await callAppAPI<{
      otlpHttpPort: number
      otlpGrpcPort?: number
    }>('/api/import-config', { signal })
    if (
      !Number.isInteger(config?.otlpHttpPort) ||
      config.otlpHttpPort < 1 ||
      config.otlpHttpPort > 65535
    ) {
      throw new Error('The viewer returned an invalid OTLP HTTP port')
    }
    if (
      config.otlpGrpcPort !== undefined &&
      (!Number.isInteger(config.otlpGrpcPort) ||
        config.otlpGrpcPort < 1 ||
        config.otlpGrpcPort > 65535)
    ) {
      throw new Error('The viewer returned an invalid OTLP gRPC port')
    }
    return config
  },

  getStats: async (signal?: AbortSignal): Promise<Stats> => {
    const rawData = await callRPC<JsonStats>('getStats', undefined, signal)
    return statsFromJSON(rawData)
  },

  getMetricsOverview: async (
    options: MetricsOverviewOptions = {},
    signal?: AbortSignal
  ): Promise<MetricsOverview> => {
    const { query, ...plainOptions } = options
    const wireOptions: MetricsOverviewWireOptions =
      query !== undefined
        ? {
            ...plainOptions,
            query: query ? convertQueryTreeForBackend(query) : null,
          }
        : plainOptions
    const raw = await callRPC<MetricsOverview>(
      'getMetricsOverview',
      named({ options: wireOptions }),
      signal
    )
    return validateMetricsOverview(raw)
  },
}
