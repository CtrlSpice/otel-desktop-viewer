import type { HomeOverviewBucket } from '@/services/discovery/discovery-types'
import type {
  LogSeverityCategory,
  LogsOverviewBucket,
  MetricsOverviewBucket,
  TracesOverviewBucket,
} from '@/types/api-types'
import {
  nsStringToMs,
  type OverviewBubbleDatum,
} from '@/components/shared/Charts/overview-bubble-layout'
import type { Timezone } from '@/utils/time'
import {
  formatDateTimeMs,
  formatDateTimeRangeLabel,
  formatDuration,
} from '@/utils/time'
import type { OverviewBubbleBlockData } from './types'

export const LOG_SEVERITY_CATEGORIES: readonly LogSeverityCategory[] = [
  'FATAL',
  'ERROR',
  'WARN',
  'INFO',
  'DEBUG',
  'TRACE',
]

export type HomeBubbleDatum = OverviewBubbleDatum & {
  kind: 'home'
  bucket: HomeOverviewBucket
}

export type TraceBubbleDatum = OverviewBubbleDatum & {
  kind: 'traces'
  bucket: TracesOverviewBucket
}

export type LogsBubbleDatum = OverviewBubbleDatum & {
  kind: 'logs'
  bucket: LogsOverviewBucket
}

export type MetricsBubbleDatum = OverviewBubbleDatum & {
  kind: 'metrics'
  bucket: MetricsOverviewBucket
}

export type SignalBubbleDatum =
  HomeBubbleDatum | TraceBubbleDatum | LogsBubbleDatum | MetricsBubbleDatum

export type BrushedServiceSummary = {
  key: string
  serviceName: string
  serviceNamespace: string
  label: string
  color: string
  count: number
  errorCount: number
}

export type OverviewRangeSummary = {
  startMs: number
  endMs: number
  bucketCount: number
  services: BrushedServiceSummary[]
  severities: LogSeverityCategory[]
  traceCount: number
  metricDatapointCount: number
  logCount: number
  errorSpanCount: number
  errorLogCount: number
  errorCount: number
  totalCount: number
}

export type OverviewContextItem = {
  key: string
  label: string
  text: string
}

export function pluralize(
  count: number,
  singular: string,
  plural = `${singular}s`
): string {
  return count === 1 ? singular : plural
}

export function nsToRfc3339Utc(ns: bigint): string {
  const remMs = ns % 1_000_000n
  const epochMs = Number(remMs < 0n ? ns / 1_000_000n - 1n : ns / 1_000_000n)
  const subSecNs = ((ns % 1_000_000_000n) + 1_000_000_000n) % 1_000_000_000n
  const isoBase = new Date(epochMs).toISOString()
  if (subSecNs === 0n) {
    return isoBase.replace(/\.\d{3}Z$/, 'Z')
  }
  const frac = subSecNs.toString().padStart(9, '0').replace(/0+$/, '')
  return isoBase.replace(/\.\d{3}Z$/, `.${frac}Z`)
}

export function msToRfc3339Utc(ms: number): string {
  return nsToRfc3339Utc(BigInt(Math.trunc(ms)) * 1_000_000n)
}

export function bucketTimeWindow(
  bucketStart: string,
  bucketWidthNs: string | null | undefined
) {
  const startNs = BigInt(bucketStart)
  const widthNs = bucketWidthNs ? BigInt(bucketWidthNs) : 0n
  const endNs = widthNs > 0n ? startNs + widthNs : startNs
  const startMs = nsStringToMs(bucketStart)
  const endMs = widthNs > 0n ? nsStringToMs(endNs.toString()) : startMs
  return { startNs, endNs, startMs, endMs, hasWidth: widthNs > 0n }
}

export function formatWindowLabel(
  winStartMs: number,
  winEndMs: number,
  timezone: Timezone
): string {
  if (winEndMs > winStartMs) {
    return formatDateTimeRangeLabel(winStartMs, winEndMs, timezone, {
      includeTimezone: true,
    })
  }
  const formatted = formatDateTimeMs(winStartMs, timezone)
  return `${formatted.dateTime} ${formatted.timezone}`
}

export function summarizeOverviewRange(
  items: readonly SignalBubbleDatum[],
  hiddenGroupKeys: ReadonlySet<string>,
  startMs: number,
  endMs: number,
  bucketWidthNs: string | null | undefined
): OverviewRangeSummary {
  const matched: SignalBubbleDatum[] = []
  for (const item of items) {
    if (hiddenGroupKeys.has(item.groupKey)) continue
    const win = bucketTimeWindow(item.bucket.bucketStart, bucketWidthNs)
    const overlaps =
      win.endMs > win.startMs
        ? startMs < endMs
          ? win.endMs > startMs && win.startMs < endMs
          : win.endMs >= startMs && win.startMs <= endMs
        : win.startMs >= startMs && win.startMs <= endMs
    if (overlaps) matched.push(item)
  }

  const serviceMap = new Map<string, BrushedServiceSummary>()
  const severitySet = new Set<LogSeverityCategory>()
  let traceCount = 0
  let metricDatapointCount = 0
  let logCount = 0
  let errorSpanCount = 0
  let errorLogCount = 0
  let errorCount = 0
  let totalCount = 0

  for (const item of matched) {
    totalCount += item.count
    errorCount += item.errorCount
    const existing = serviceMap.get(item.groupKey)
    if (existing) {
      existing.count += item.count
      existing.errorCount += item.errorCount
    } else {
      serviceMap.set(item.groupKey, {
        key: item.groupKey,
        serviceName: item.bucket.serviceName,
        serviceNamespace: item.bucket.serviceNamespace,
        label: item.groupLabel,
        color: item.color,
        count: item.count,
        errorCount: item.errorCount,
      })
    }
    if (item.kind === 'home') {
      traceCount += item.bucket.traceCount
      metricDatapointCount += item.bucket.metricDatapointCount
      logCount += item.bucket.logCount
      errorSpanCount += item.bucket.errorSpanCount
      errorLogCount += item.bucket.errorLogCount
    } else if (item.kind === 'traces') {
      traceCount += item.bucket.traceCount
    } else if (item.kind === 'logs') {
      logCount += item.bucket.logCount
      severitySet.add(item.bucket.severityCategory)
    } else {
      metricDatapointCount += item.bucket.datapointCount
    }
  }

  const services = [...serviceMap.values()].sort(
    (a, b) => b.count - a.count || a.label.localeCompare(b.label)
  )
  const severities: LogSeverityCategory[] = []
  for (const category of LOG_SEVERITY_CATEGORIES) {
    if (severitySet.has(category)) severities.push(category)
  }

  return {
    startMs,
    endMs,
    bucketCount: matched.length,
    services,
    severities,
    traceCount,
    metricDatapointCount,
    logCount,
    errorSpanCount,
    errorLogCount,
    errorCount,
    totalCount,
  }
}

export function buildOverviewBubbleContext(params: {
  blockId: string
  signal: OverviewBubbleBlockData['signal']
  datum: SignalBubbleDatum
  bucketWidthNs: string | null | undefined
  timezone: Timezone
}): OverviewContextItem {
  const { blockId, signal, datum, bucketWidthNs, timezone } = params
  const bucket = datum.bucket
  const serviceDisplay = bucket.serviceName || 'Unnamed service'
  const win = bucketTimeWindow(bucket.bucketStart, bucketWidthNs)
  const startRfc = nsToRfc3339Utc(win.startNs)
  const endRfc = nsToRfc3339Utc(win.endNs)
  const windowDisplay = formatWindowLabel(win.startMs, win.endMs, timezone)
  const labelSuffix =
    datum.kind === 'logs'
      ? `${signal} · ${datum.bucket.severityCategory}`
      : signal
  const label = `${serviceDisplay} (${labelSuffix})`
  const lines = [
    `Overview bucket: ${serviceDisplay} (${signal})`,
    `signal: ${signal}`,
  ]
  if (bucket.serviceName) {
    lines.push(`serviceName: ${bucket.serviceName}`)
  }
  if (bucket.serviceNamespace) {
    lines.push(`serviceNamespace: ${bucket.serviceNamespace}`)
  }
  if (datum.kind === 'logs') {
    lines.push(`severityCategory: ${datum.bucket.severityCategory}`)
  }
  lines.push(
    `startTime: ${startRfc}`,
    `endTime: ${endRfc}`,
    `Window: ${windowDisplay}`
  )
  if (datum.kind === 'home') {
    lines.push(
      `Traces: ${datum.bucket.traceCount.toLocaleString()}`,
      `Metric datapoints: ${datum.bucket.metricDatapointCount.toLocaleString()}`,
      `Logs: ${datum.bucket.logCount.toLocaleString()}`
    )
    if (datum.bucket.errorSpanCount > 0) {
      lines.push(`Error spans: ${datum.bucket.errorSpanCount.toLocaleString()}`)
    }
    if (datum.bucket.errorLogCount > 0) {
      lines.push(`Error logs: ${datum.bucket.errorLogCount.toLocaleString()}`)
    }
  } else if (datum.kind === 'traces') {
    lines.push(`Traces: ${datum.bucket.traceCount.toLocaleString()}`)
    if (datum.bucket.errorCount > 0) {
      lines.push(`Error traces: ${datum.bucket.errorCount.toLocaleString()}`)
    }
    if (datum.bucket.medianDurationNs !== null) {
      lines.push(
        `Median duration: ${formatDuration(BigInt(datum.bucket.medianDurationNs))}`
      )
    }
    if (datum.bucket.maxDurationNs !== null) {
      lines.push(
        `Max duration: ${formatDuration(BigInt(datum.bucket.maxDurationNs))}`
      )
    }
  } else if (datum.kind === 'logs') {
    lines.push(`Logs: ${datum.bucket.logCount.toLocaleString()}`)
    if (datum.bucket.errorCount > 0) {
      lines.push(`Errors: ${datum.bucket.errorCount.toLocaleString()}`)
    }
  } else {
    lines.push(
      `Metrics: ${datum.bucket.metricCount.toLocaleString()}`,
      `Datapoints: ${datum.bucket.datapointCount.toLocaleString()}`
    )
  }
  return {
    key: `overview-bucket:${blockId}:${signal}:${datum.id}`,
    label,
    text: lines.join('\n'),
  }
}

export function buildOverviewRangeContext(params: {
  blockId: string
  headerTitle: string
  signal: OverviewBubbleBlockData['signal']
  scopedServiceName?: string
  hiddenGroupKeys: ReadonlySet<string>
  rangeSummary: OverviewRangeSummary
  timezone: Timezone
}): OverviewContextItem {
  const {
    blockId,
    headerTitle,
    signal,
    scopedServiceName,
    hiddenGroupKeys,
    rangeSummary,
    timezone,
  } = params
  const startRfc = msToRfc3339Utc(rangeSummary.startMs)
  const endRfc = msToRfc3339Utc(rangeSummary.endMs)
  const windowDisplay = formatWindowLabel(
    rangeSummary.startMs,
    rangeSummary.endMs,
    timezone
  )
  const serviceNames: string[] = []
  const serviceNamespaces: string[] = []
  for (const svc of rangeSummary.services) {
    if (svc.serviceName && !serviceNames.includes(svc.serviceName)) {
      serviceNames.push(svc.serviceName)
    }
    if (
      svc.serviceNamespace &&
      !serviceNamespaces.includes(svc.serviceNamespace)
    ) {
      serviceNamespaces.push(svc.serviceNamespace)
    }
  }
  if (serviceNames.length === 0 && scopedServiceName) {
    serviceNames.push(scopedServiceName)
  }
  const hiddenSig = [...hiddenGroupKeys].sort().join(',')
  const lines = [
    `Overview window: ${headerTitle}`,
    `signal: ${signal}`,
    `startTime: ${startRfc}`,
    `endTime: ${endRfc}`,
    `Window: ${windowDisplay}`,
  ]
  if (serviceNames.length > 0) {
    lines.push(`serviceName: ${serviceNames.join(', ')}`)
  }
  if (serviceNamespaces.length > 0) {
    lines.push(`serviceNamespace: ${serviceNamespaces.join(', ')}`)
  }
  if (signal === 'logs' && rangeSummary.severities.length > 0) {
    lines.push(`severityCategory: ${rangeSummary.severities.join(', ')}`)
  }
  lines.push(`Buckets: ${rangeSummary.bucketCount}`)
  if (signal === 'home') {
    lines.push(
      `Traces: ${rangeSummary.traceCount.toLocaleString()}`,
      `Metric datapoints: ${rangeSummary.metricDatapointCount.toLocaleString()}`,
      `Logs: ${rangeSummary.logCount.toLocaleString()}`
    )
    if (rangeSummary.errorSpanCount > 0) {
      lines.push(`Error spans: ${rangeSummary.errorSpanCount.toLocaleString()}`)
    }
    if (rangeSummary.errorLogCount > 0) {
      lines.push(`Error logs: ${rangeSummary.errorLogCount.toLocaleString()}`)
    }
  } else if (signal === 'traces') {
    lines.push(`Traces: ${rangeSummary.traceCount.toLocaleString()}`)
    if (rangeSummary.errorCount > 0) {
      lines.push(`Error traces: ${rangeSummary.errorCount.toLocaleString()}`)
    }
  } else if (signal === 'logs') {
    lines.push(`Logs: ${rangeSummary.logCount.toLocaleString()}`)
    if (rangeSummary.errorCount > 0) {
      lines.push(`Errors: ${rangeSummary.errorCount.toLocaleString()}`)
    }
  } else {
    lines.push(
      `Datapoints: ${rangeSummary.metricDatapointCount.toLocaleString()}`
    )
  }
  for (const svc of rangeSummary.services) {
    const errSuffix =
      svc.errorCount > 0
        ? ` (${svc.errorCount.toLocaleString()} ${pluralize(svc.errorCount, 'error')})`
        : ''
    lines.push(`${svc.label}: ${svc.count.toLocaleString()}${errSuffix}`)
  }
  return {
    key: `overview-range:${blockId}:${signal}:${rangeSummary.startMs}:${rangeSummary.endMs}:${hiddenSig}`,
    label: `${headerTitle} (${windowDisplay})`,
    text: lines.join('\n'),
  }
}
