// @vitest-environment jsdom
import { afterEach, expect, it } from 'vitest'
import {
  TRACE_CONTEXT_COLUMN_ID,
  loadLogColumns,
  logColumnOptions,
  logColumnRequests,
  logTraceContext,
} from './log-table'
import type { LogTableRow } from '@/types/api-types'

afterEach(() => localStorage.clear())

function makeRow(
  columnValues: LogTableRow['columnValues'] = undefined
): LogTableRow {
  return {
    logRef: 'log-1',
    timestamp: 1_700_000_000_000_000_000n,
    severityText: 'INFO',
    severityNumber: 9,
    serviceName: 'api',
    bodyPreview: 'hello',
    columnValues,
  }
}

it('salvages valid saved columns without changing literal attribute keys or order', () => {
  const literal = JSON.stringify(['attribute', 'resource', ' name.[] '])
  const empty = JSON.stringify(['attribute', 'log', ''])
  localStorage.setItem(
    'logs-table-columns',
    JSON.stringify([
      42,
      null,
      'severity',
      literal,
      empty,
      literal,
      JSON.stringify(['field', 'log', 'not-a-field']),
      JSON.stringify(['attribute', 'other', 'key']),
      JSON.stringify(['attribute', 'log', 42]),
      JSON.stringify(['attribute', 'log', 'key', 'extra']),
    ])
  )
  const columns = loadLogColumns()
  expect(columns).toEqual(['severity', literal, empty])
  expect(logColumnRequests(columns)).toEqual([
    { kind: 'attribute', source: 'resource', key: ' name.[] ' },
    { kind: 'attribute', source: 'log', key: '' },
  ])
})

it('migrates legacy traceId and spanId column keys into one Trace context column without duplicate requests', () => {
  const legacyTrace = JSON.stringify(['field', 'log', 'traceId'])
  const legacySpan = JSON.stringify(['field', 'log', 'spanId'])
  localStorage.setItem(
    'logs-table-columns',
    JSON.stringify(['severity', legacySpan, legacyTrace, 'body'])
  )
  const columns = loadLogColumns()
  expect(columns).toEqual(['severity', TRACE_CONTEXT_COLUMN_ID, 'body'])
  expect(logColumnRequests(columns)).toEqual([
    { source: 'log', kind: 'field', key: 'traceId' },
    { source: 'log', kind: 'field', key: 'spanId' },
  ])
  expect(logColumnRequests([legacyTrace, legacySpan])).toEqual([
    { source: 'log', kind: 'field', key: 'traceId' },
    { source: 'log', kind: 'field', key: 'spanId' },
  ])
  const options = logColumnOptions([], [legacyTrace, legacySpan])
  expect(
    options.filter(option => option.id === TRACE_CONTEXT_COLUMN_ID)
  ).toHaveLength(1)
  expect(
    options.filter(
      option => option.id === legacyTrace || option.id === legacySpan
    )
  ).toHaveLength(0)
})

it('classifies paired traceId and spanId values across linked, trace-only, span-only, empty, and missing states', () => {
  const traceField = (present: boolean, preview = '') => ({
    source: 'log' as const,
    kind: 'field' as const,
    key: 'traceId',
    present,
    valueType: 'bytes' as const,
    preview,
  })
  const spanField = (present: boolean, preview = '') => ({
    source: 'log' as const,
    kind: 'field' as const,
    key: 'spanId',
    present,
    valueType: 'bytes' as const,
    preview,
  })
  expect(logTraceContext(makeRow())).toEqual({ status: 'missing' })
  expect(logTraceContext(makeRow([traceField(true, 'trace-1')]))).toEqual({
    status: 'missing',
  })
  expect(
    logTraceContext(makeRow([traceField(false), spanField(false)]))
  ).toEqual({ status: 'empty' })
  expect(
    logTraceContext(
      makeRow([traceField(true, 'trace-1'), spanField(true, 'span-1')])
    )
  ).toEqual({
    status: 'linked',
    traceId: 'trace-1',
    spanId: 'span-1',
    text: 'trace-1 / span-1',
  })
  expect(
    logTraceContext(makeRow([traceField(true, 'trace-1'), spanField(false)]))
  ).toEqual({
    status: 'linked',
    traceId: 'trace-1',
    spanId: null,
    text: 'trace-1',
  })
  expect(
    logTraceContext(makeRow([traceField(false), spanField(true, 'span-1')]))
  ).toEqual({
    status: 'span-only',
    spanId: 'span-1',
    text: 'span-1',
  })
})
