import type {
  TraceData,
  TraceWaterfallData,
  TraceColumn,
  TraceColumnPreview,
  SpanData,
  TraceSummary,
  SpanTiming,
} from '@/types/api-types'
import type { JsonDeleteResult } from '@/types/wire-types'
import type { FieldDefinition, QueryNode } from '@/search/model'
import { attributeDefinitions } from '../arrow/arrow-search'
import { rowViews } from '../arrow/arrow-values'
import {
  traceData,
  traceWaterfallData,
  traceColumnPreviews,
} from '../arrow/arrow-traces'
import { traceSummary } from '../arrow/arrow-summaries'
import {
  serializeNanoseconds,
  named,
  callRPC,
  callArrow,
  convertQueryTreeForBackend,
  RequestAbortedError,
  type SearchSort,
  type QueryTimeBound,
} from '../telemetry-request'

export const traceAPI = {
  getTraceAttributeDefinitions: async (
    signal?: AbortSignal
  ): Promise<FieldDefinition[]> => {
    return attributeDefinitions(
      await callArrow('getTraceAttributeDefinitions', named({}), signal)
    )
  },

  searchTraceSummaries: async (
    startTime: QueryTimeBound,
    endTime: QueryTimeBound,
    queryTree?: QueryNode,
    limit?: number,
    sort?: SearchSort,
    signal?: AbortSignal
  ): Promise<TraceSummary[]> => {
    const startTimeNs = serializeNanoseconds(startTime)
    const endTimeNs = serializeNanoseconds(endTime)

    const rawData = await callArrow(
      'searchTraceSummaries',
      named({
        startTime: startTimeNs,
        endTime: endTimeNs,
        query: queryTree && convertQueryTreeForBackend(queryTree),
        limit,
        sort,
      }),
      signal
    )
    return rowViews(rawData, traceSummary)
  },

  /** Fetch only timing fields for exact span references, in bounded batches. */
  getSpanTimings: async (
    references: readonly Pick<SpanTiming, 'traceId' | 'spanId'>[],
    signal?: AbortSignal
  ): Promise<SpanTiming[]> => {
    const unique = new Map<string, { traceId: string; spanId: string }>()
    for (const reference of references) {
      if (
        !/^[a-f0-9]{32}$/i.test(reference.traceId) ||
        !/^[a-f0-9]{16}$/i.test(reference.spanId)
      ) {
        throw new Error(
          'Span timing references require a 32-hex trace ID and a 16-hex span ID.'
        )
      }
      const traceId = reference.traceId.toLowerCase()
      const spanId = reference.spanId.toLowerCase()
      unique.set(`${traceId}/${spanId}`, { traceId, spanId })
    }
    const pairs = [...unique.values()]
    const timings: SpanTiming[] = []
    for (let offset = 0; offset < pairs.length; offset += 64) {
      const batch = pairs.slice(offset, offset + 64)
      // Only validated hex identifiers enter SQL; project exact timestamps as
      // strings so JSON number parsing cannot lose nanoseconds.
      const values = batch
        .map(({ traceId, spanId }) => {
          const uuid = `${traceId.slice(0, 8)}-${traceId.slice(8, 12)}-${traceId.slice(12, 16)}-${traceId.slice(16, 20)}-${traceId.slice(20)}`
          return `('${uuid}'::uuid, '0x${spanId}'::ubigint)`
        })
        .join(', ')
      const result = await callRPC<{
        rows: [string, string, string, string | null, string, string, number][]
        truncated: boolean
      }>(
        'query',
        named({
          sql: `with requested(trace_id, span_id) as (values ${values})
select trace_id_wire(s.trace_id), span_id_wire(s.span_id), s.name,
s.service_name, s.start_time::varchar, s.end_time::varchar, s.status_code
from spans s join requested r on s.trace_id = r.trace_id and s.span_id = r.span_id
limit ${batch.length}`,
          limit: batch.length,
        }),
        signal
      )
      if (result.truncated)
        throw new Error('Span timing lookup returned more rows than requested.')
      timings.push(
        ...result.rows.map(
          ([
            traceId,
            spanId,
            name,
            serviceName,
            startTime,
            endTime,
            statusCodeValue,
          ]) => ({
            traceId,
            spanId,
            name,
            serviceName: serviceName ?? '',
            startTime: BigInt(startTime),
            endTime: BigInt(endTime),
            statusCodeValue,
          })
        )
      )
    }
    return timings
  },

  /** Resolve trace-only references to a bounded span selection; retain exact selections. */
  getReferencedTraceViews: async (
    references: readonly { traceId: string; spanId?: string }[],
    signal?: AbortSignal,
    onTrace?: (
      result:
        | { status: 'ready'; trace: TraceData }
        | { status: 'failed'; traceId: string }
    ) => void
  ): Promise<{ traces: TraceData[]; unavailableTraceIds: string[] }> => {
    const groups = new Map<string, Set<string> | null>()
    for (const reference of references) {
      if (
        !/^[a-f0-9]{32}$/i.test(reference.traceId) ||
        (reference.spanId !== undefined &&
          !/^[a-f0-9]{16}$/i.test(reference.spanId))
      ) {
        throw new Error(
          'Trace references require a 32-hex trace ID and a 16-hex span ID.'
        )
      }
      const traceId = reference.traceId.toLowerCase()
      if (reference.spanId === undefined) groups.set(traceId, null)
      else if (groups.get(traceId) !== null) {
        const ids = groups.get(traceId) ?? new Set<string>()
        ids.add(reference.spanId.toLowerCase())
        groups.set(traceId, ids)
      }
    }
    const traces: TraceData[] = []
    const unavailableTraceIds: string[] = []
    const entries = [...groups]
    // Never split a trace's selection: that would lose ancestry across batches.
    if (signal?.aborted) throw new RequestAbortedError()
    const results = await Promise.allSettled(
      entries.map(([traceId, selection]) => {
        const load = async () => {
          let ids = selection
          if (ids === null) {
            const uuid = `${traceId.slice(0, 8)}-${traceId.slice(8, 12)}-${traceId.slice(12, 16)}-${traceId.slice(16, 20)}-${traceId.slice(20)}`
            const selection = await callRPC<{
              rows: [string][]
              truncated: boolean
            }>(
              'query',
              named({
                sql: `select span_id_wire(span_id) from spans where trace_id = '${uuid}'::uuid order by start_time, span_id limit 257`,
                limit: 257,
              }),
              signal
            )
            if (selection.truncated || selection.rows.length > 256)
              throw new Error(
                'Referenced trace exceeds the 256-span view limit.'
              )
            if (!selection.rows.length)
              return { traceId, spans: [], unplacedSpanCount: 0 }
            ids = new Set(selection.rows.map(([id]) => id))
          }
          if (ids.size > 256)
            throw new Error('Referenced trace exceeds the 256-span view limit.')
          const raw = await callArrow(
            'getTraceView',
            named({ traceId, spanIds: [...ids] }),
            signal
          )
          return traceData(raw)
        }
        return load().then(
          trace => {
            if (!signal?.aborted) onTrace?.({ status: 'ready', trace })
            return trace
          },
          error => {
            if (!signal?.aborted) onTrace?.({ status: 'failed', traceId })
            throw error
          }
        )
      })
    )
    if (signal?.aborted) throw new RequestAbortedError()
    results.forEach((result, index) => {
      if (result.status === 'fulfilled') traces.push(result.value)
      else unavailableTraceIds.push(entries[index]![0])
    })
    return { traces, unavailableTraceIds }
  },

  /** Look up the associated trace without the Logs time/query filters or a waterfall fetch. */
  getTraceSummary: async (
    traceId: string,
    signal?: AbortSignal
  ): Promise<TraceSummary | null> => {
    const result = await callArrow(
      'searchTraceSummaries',
      named({
        startTime: null,
        endTime: null,
        limit: 1,
        query: {
          id: 'associated-trace',
          type: 'condition',
          query: {
            field: { owner: 'span', path: ['traceId'], type: 'string' },
            fieldOperator: '=',
            value: traceId,
          },
        },
      }),
      signal
    )
    return result.length ? traceSummary(result, 0) : null
  },

  getTraceView: async (
    traceId: string,
    queryTree?: QueryNode,
    signal?: AbortSignal,
    columns?: readonly TraceColumn[]
  ): Promise<TraceWaterfallData> => {
    const rawData = await callArrow(
      'getTraceView',
      named({
        traceId,
        query: queryTree && convertQueryTreeForBackend(queryTree),
        columns,
      }),
      signal
    )
    return traceWaterfallData(rawData)
  },

  getSpan: async (
    traceId: string,
    spanId: string,
    signal?: AbortSignal
  ): Promise<SpanData | null> => {
    const frame = await callArrow('getSpan', named({ traceId, spanId }), signal)
    return frame.length ? (traceData(frame).spans[0]?.spanData ?? null) : null
  },

  getTraceColumnPreviews: async (
    traceId: string,
    columns: readonly TraceColumn[],
    signal?: AbortSignal
  ): Promise<TraceColumnPreview[]> => {
    return traceColumnPreviews(
      await callArrow(
        'getTraceColumnPreviews',
        named({ traceId, columns }),
        signal
      )
    )
  },

  clearTraces: () => callRPC<string>('clearTraces', undefined),
  deleteTraces: (traceIds: string[]) =>
    callRPC<JsonDeleteResult>('deleteSpansByTraceID', traceIds),
}
