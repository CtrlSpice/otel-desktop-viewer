import { describe, expect, it } from 'vitest'
import {
  buildOverviewBubbleContext,
  buildOverviewRangeContext,
  msToRfc3339Utc,
  nsToRfc3339Utc,
  pluralize,
  summarizeOverviewRange,
  type HomeBubbleDatum,
} from './overview-bubble-selection'

function homeDatum(
  id: string,
  bucketStartNs: string,
  serviceName: string,
  serviceNamespace = '',
  errorCount = 0
): HomeBubbleDatum {
  return {
    kind: 'home',
    id,
    groupKey: serviceNamespace
      ? `${serviceName}::${serviceNamespace}`
      : serviceName,
    groupLabel: serviceName,
    timeMs: Number(BigInt(bucketStartNs) / 1_000_000n),
    count: 10,
    errorCount,
    color: '#ff0000',
    bucket: {
      bucketStart: bucketStartNs,
      serviceIdentity: serviceNamespace
        ? `${serviceName}::${serviceNamespace}`
        : serviceName,
      serviceName,
      serviceNamespace,
      totalCount: 10,
      traceCount: 4,
      metricDatapointCount: 3,
      logCount: 3,
      errorSpanCount: errorCount,
      errorLogCount: 0,
      errorCount,
    },
  }
}

describe('overview-bubble-selection', () => {
  it('formats nanosecond and millisecond timestamps consistently as RFC3339 UTC', () => {
    expect(nsToRfc3339Utc(1_700_000_000_000_000_000n)).toBe(
      '2023-11-14T22:13:20Z'
    )
    expect(msToRfc3339Utc(1_700_000_000_000)).toBe('2023-11-14T22:13:20Z')
    expect(nsToRfc3339Utc(1_700_000_000_250_000_000n)).toBe(
      '2023-11-14T22:13:20.25Z'
    )
  })

  it('pluralizes labels consistently', () => {
    expect(pluralize(1, 'trace')).toBe('trace')
    expect(pluralize(2, 'trace')).toBe('traces')
  })

  it('matches buckets overlapping a brushed window instead of only bucketStart', () => {
    const startNs = 1_700_000_000_000_000_000n
    const widthNs = 60_000_000_000n // 60s
    const items = [
      homeDatum('b1', startNs.toString(), 'api', 'prod', 2),
      homeDatum('b2', (startNs + 120_000_000_000n).toString(), 'db', 'prod', 0),
    ]
    const summary = summarizeOverviewRange(
      items,
      new Set(),
      1_700_000_010_000, // 10s into b1 (after bucketStart)
      1_700_000_050_000,
      widthNs.toString()
    )
    expect(summary.bucketCount).toBe(1)
    expect(summary.services[0]?.serviceName).toBe('api')
    expect(summary.services[0]?.serviceNamespace).toBe('prod')
    expect(summary.errorSpanCount).toBe(2)

    const ctx = buildOverviewRangeContext({
      blockId: 'ov-1',
      headerTitle: 'Telemetry overview',
      signal: 'home',
      hiddenGroupKeys: new Set(),
      rangeSummary: summary,
      timezone: 'UTC',
    })
    expect(ctx.text).toContain('startTime: 2023-11-14T22:13:30Z')
    expect(ctx.text).toContain('endTime: 2023-11-14T22:14:10Z')
    expect(ctx.text).toContain('serviceName: api')
    expect(ctx.text).toContain('serviceNamespace: prod')
  })

  it('omits empty serviceName from single-bucket context payloads', () => {
    const datum = homeDatum('b-empty', '1700000000000000000', '')
    const ctx = buildOverviewBubbleContext({
      blockId: 'ov-2',
      signal: 'home',
      datum,
      bucketWidthNs: '60000000000',
      timezone: 'UTC',
    })
    expect(ctx.text).not.toContain('serviceName:')
    expect(ctx.text).toContain('startTime: 2023-11-14T22:13:20Z')
    expect(ctx.text).toContain('endTime: 2023-11-14T22:14:20Z')
  })

  it('handles sub-millisecond bucket widths and symmetric half-open range ends', () => {
    const startNs = 1_700_000_000_000_000_000n
    const items = [
      homeDatum('b1', startNs.toString(), 'api', 'prod', 0),
      homeDatum('b2', (startNs + 60_000_000_000n).toString(), 'db', 'prod', 0),
    ]
    const halfOpen = summarizeOverviewRange(
      items,
      new Set(),
      1_700_000_000_000,
      1_700_000_060_000,
      '60000000000'
    )
    expect(halfOpen.bucketCount).toBe(1)
    expect(halfOpen.services[0]?.serviceName).toBe('api')

    const subMs = summarizeOverviewRange(
      [items[0]!],
      new Set(),
      1_700_000_000_000,
      1_700_000_000_000,
      '500000'
    )
    expect(subMs.bucketCount).toBe(1)
  })
})
