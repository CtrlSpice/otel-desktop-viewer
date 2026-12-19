import type { DetailFieldTarget } from '@/components/shared/Detail/reveal-detail-field'
import type { LogColumn, LogTableRow } from '@/types/api-types'
import type { FieldDefinition } from '@/search/model'

export type LogSortColumn =
  'timestamp' | 'severity' | 'service' | 'body' | 'name'
export type LogSortDirection = 'asc' | 'desc'
export const LOG_SEVERITY_MIN_WIDTH = 160
export const TRACE_CONTEXT_COLUMN_ID = 'traceContext'

const TRACE_ID_COLUMN: LogColumn = {
  source: 'log',
  kind: 'field',
  key: 'traceId',
}
const SPAN_ID_COLUMN: LogColumn = {
  source: 'log',
  kind: 'field',
  key: 'spanId',
}
const LEGACY_TRACE_KEYS = new Set(['traceId', 'spanId'])

export type LogColumnOption = {
  id: string
  key: string
  source: string
  min: number
  target: DetailFieldTarget
  sort?: LogSortColumn
  projection?: LogColumn
  projections?: readonly LogColumn[]
}

const TRACE_CONTEXT_COLUMN: LogColumnOption = {
  id: TRACE_CONTEXT_COLUMN_ID,
  key: 'Trace context',
  source: 'Log',
  min: 320,
  target: { source: 'log', key: 'traceId', kind: 'field' },
  projections: [TRACE_ID_COLUMN, SPAN_ID_COLUMN],
}

export const LOG_COLUMNS: LogColumnOption[] = [
  {
    id: 'severity',
    sort: 'severity',
    key: 'severity',
    source: 'Log',
    min: LOG_SEVERITY_MIN_WIDTH,
    target: { source: 'log', key: 'severityNumber', kind: 'field' },
  },
  {
    id: 'timestamp',
    sort: 'timestamp',
    key: 'timestamp',
    source: 'Log',
    min: 240,
    target: { source: 'log', key: 'timestamp', kind: 'field' },
  },
  {
    id: 'service',
    sort: 'service',
    key: 'service.name',
    source: 'Resource',
    min: 160,
    target: { source: 'resource', key: 'service.name', kind: 'attribute' },
  },
  {
    id: 'name',
    sort: 'name',
    key: 'eventName',
    source: 'Log',
    min: 160,
    target: { source: 'log', key: 'eventName', kind: 'field' },
  },
  TRACE_CONTEXT_COLUMN,
  {
    id: 'body',
    sort: 'body',
    key: 'body',
    source: 'Log',
    min: 240,
    target: { source: 'log', key: 'body', kind: 'field' },
  },
]

export const LOG_COLUMN_SOURCES = ['log', 'resource', 'scope'] as const
const FIELD_KEYS: Record<LogColumn['source'], readonly string[]> = {
  log: [
    'timeUnixNano',
    'observedTimeUnixNano',
    'severityText',
    'severityNumber',
    'eventName',
    'body',
    'flags',
    'droppedAttributesCount',
  ],
  resource: ['schemaUrl', 'droppedAttributesCount'],
  scope: ['name', 'version', 'schemaUrl', 'droppedAttributesCount'],
}

export function logColumnID(column: LogColumn): string {
  return JSON.stringify([column.kind, column.source, column.key])
}

function optionFor(column: LogColumn): LogColumnOption {
  const existing = LOG_COLUMNS.find(
    option =>
      option.target.source === column.source &&
      option.target.kind === column.kind &&
      option.target.key === column.key
  )
  if (existing) return existing
  return {
    id: logColumnID(column),
    key: column.key,
    source: column.source[0].toUpperCase() + column.source.slice(1),
    min:
      column.key === 'timeUnixNano' || column.key === 'observedTimeUnixNano'
        ? 240
        : 160,
    target: column,
    projection: column,
  }
}

type SavedColumn = [LogColumn['kind'], LogColumn['source'], string]

function isSavedColumn(value: unknown): value is SavedColumn {
  if (!Array.isArray(value) || value.length !== 3) return false
  const [kind, source, key]: unknown[] = value
  return (
    (kind === 'field' || kind === 'attribute') &&
    (source === 'log' || source === 'resource' || source === 'scope') &&
    typeof key === 'string'
  )
}

function columnFromID(id: string): LogColumnOption | null {
  const fixed = LOG_COLUMNS.find(column => column.id === id)
  if (fixed) return fixed
  try {
    const parts: unknown = JSON.parse(id)
    if (!isSavedColumn(parts)) return null
    const [kind, source, key] = parts
    // Map legacy standalone traceId/spanId selections to the paired column.
    if (kind === 'field' && source === 'log' && LEGACY_TRACE_KEYS.has(key))
      return TRACE_CONTEXT_COLUMN
    if (kind === 'field' && !FIELD_KEYS[source].includes(key)) return null
    return optionFor({ kind, source, key })
  } catch {
    return null
  }
}

export function logColumnOptions(
  fields: FieldDefinition[],
  selected: string[]
): LogColumnOption[] {
  const options = new Map(LOG_COLUMNS.map(column => [column.id, column]))
  const add = (column: LogColumnOption) => options.set(column.id, column)
  for (const source of LOG_COLUMN_SOURCES) {
    for (const key of FIELD_KEYS[source])
      add(optionFor({ source, kind: 'field', key }))
  }
  for (const field of fields) {
    if (
      field.path.length !== 2 ||
      field.path[0] !== 'attributes' ||
      (field.owner !== 'log' &&
        field.owner !== 'resource' &&
        field.owner !== 'scope')
    )
      continue
    add(
      optionFor({
        source: field.owner,
        kind: 'attribute',
        key: field.name,
      })
    )
  }
  for (const id of selected) {
    const column = columnFromID(id)
    if (column) add(column)
  }
  // Keep Body on the trailing pinned edge as more columns are selected.
  return [...options.values()]
    .filter(column => column.id !== 'body')
    .concat(LOG_COLUMNS.filter(column => column.id === 'body'))
}

export function logColumnLabel(column: LogColumnOption): string {
  return `${column.source}${column.projection ? ` ${column.target.kind}` : ''}: ${column.key || '(empty key)'}`
}

export function logColumnRequests(selected: string[]): LogColumn[] {
  const seen = new Set<string>()
  const requests: LogColumn[] = []
  for (const id of selected) {
    const column = columnFromID(id)
    const columns =
      column?.projections ?? (column?.projection ? [column.projection] : [])
    for (const item of columns) {
      const key = logColumnID(item)
      if (seen.has(key)) continue
      seen.add(key)
      requests.push(item)
    }
  }
  return requests
}

export type LogTraceContextCell =
  | { status: 'missing' }
  | { status: 'empty' }
  | { status: 'linked'; traceId: string; spanId: string | null; text: string }
  | { status: 'span-only'; spanId: string; text: string }

export function logTraceContext(log: LogTableRow): LogTraceContextCell {
  const traceValue = log.columnValues?.find(
    value =>
      value.source === 'log' &&
      value.kind === 'field' &&
      value.key === 'traceId'
  )
  const spanValue = log.columnValues?.find(
    value =>
      value.source === 'log' && value.kind === 'field' && value.key === 'spanId'
  )
  if (!traceValue || !spanValue) return { status: 'missing' }
  const traceId = traceValue.present ? traceValue.preview.trim() : ''
  const spanId = spanValue.present ? spanValue.preview.trim() : ''
  if (traceId) {
    return {
      status: 'linked',
      traceId,
      spanId: spanId || null,
      text: spanId ? `${traceId} / ${spanId}` : traceId,
    }
  }
  if (spanId) {
    return { status: 'span-only', spanId, text: spanId }
  }
  return { status: 'empty' }
}

export function logColumnCell(log: LogTableRow, column: LogColumnOption) {
  const result = log.columnValues?.find(
    value =>
      value.source === column.target.source &&
      value.kind === column.target.kind &&
      value.key === column.key
  )
  if (!result) return null
  return {
    text: result.present ? result.preview : '—',
    numeric:
      result.present &&
      (result.valueType === 'int64' || result.valueType === 'double'),
    present: result.present,
    string: result.present && result.valueType === 'string',
  }
}

export function loadLogColumns(): string[] {
  try {
    const stored: unknown = JSON.parse(
      localStorage.getItem('logs-table-columns') ?? 'null'
    )
    if (Array.isArray(stored)) {
      const selected = [
        ...new Set(
          stored
            .filter((id): id is string => typeof id === 'string')
            .flatMap(id => {
              const column = columnFromID(id)
              return column ? [column.id] : []
            })
        ),
      ]
      if (selected.length) return selected
    }
  } catch {
    /* Defaults remain usable when storage is unavailable. */
  }
  return LOG_COLUMNS.flatMap(column =>
    column.id === 'name' || column.id === TRACE_CONTEXT_COLUMN_ID
      ? []
      : [column.id]
  )
}
