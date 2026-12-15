import {
  Bool,
  Decimal,
  Field,
  Float64,
  Int64,
  List,
  RecordBatch,
  Schema,
  Struct,
  Table,
  Uint32,
  Uint64,
  Utf8,
  makeData,
  tableToIPC,
  vectorFromArray,
  type Data,
} from 'apache-arrow'
import { ArrowFrame, decodeArrow } from '@/services/arrow/arrow-data'
import type { AttributeFixture } from './telemetry-fixture-types'
import { variantColumn, variantField } from './variant-fixtures'

type ArrowColumnEntry = {
  readonly field: Field
  readonly data: Data
}

function fieldList(
  name: string,
  child: Data,
  nullable = false
): ArrowColumnEntry {
  const itemField = new Field('item', child.type, false)
  const type = new List(itemField)
  return {
    field: new Field(name, type, nullable),
    data: makeData({
      type,
      length: 1,
      child,
      valueOffsets: Int32Array.from([0, child.length]),
    }),
  }
}

function emptyStructList(name: string, fields: Field[]): ArrowColumnEntry {
  const structType = new Struct(fields)
  const emptyStruct = makeData({
    type: structType,
    length: 0,
    children: fields.map(f =>
      f.metadata.get('ARROW:extension:name') === 'arrow.parquet.variant'
        ? variantColumn([])
        : vectorFromArray([], f.type).data[0]!
    ),
  })
  return fieldList(name, emptyStruct)
}

function buildVariantFieldAndData(
  name: string,
  values: (AttributeFixture | null)[]
): ArrowColumnEntry {
  return {
    field: variantField(name, true),
    data: variantColumn(values),
  }
}

function singleRowStruct(
  name: string,
  columns: ArrowColumnEntry[]
): ArrowColumnEntry {
  const structType = new Struct(columns.map(c => c.field))
  return {
    field: new Field(name, structType, false),
    data: makeData({
      type: structType,
      length: 1,
      children: columns.map(c => c.data),
    }),
  }
}

function structListFromColumns(
  name: string,
  length: number,
  columns: ArrowColumnEntry[]
): ArrowColumnEntry {
  if (length === 0) {
    return emptyStructList(
      name,
      columns.map(c => c.field)
    )
  }
  const structType = new Struct(columns.map(c => c.field))
  const structData = makeData({
    type: structType,
    length,
    children: columns.map(c => c.data),
  })
  return fieldList(name, structData)
}

function col<T extends Data['type']>(
  name: string,
  values: readonly (unknown | null)[],
  type: T,
  nullable = true
): ArrowColumnEntry {
  return {
    field: new Field(name, type, nullable),
    data: vectorFromArray(values, type).data[0]!,
  }
}

function hugeintCol(
  name: string,
  values: readonly (bigint | null)[]
): ArrowColumnEntry {
  const type = new Decimal(0, 38, 128)
  const buf = new Uint32Array(values.length * 4)
  const nullBitmap = new Uint8Array(Math.ceil(values.length / 8))
  let nullCount = 0
  values.forEach((v, i) => {
    if (v === null) {
      nullCount++
      return
    }
    nullBitmap[i >> 3] |= 1 << (i % 8)
    let bits = BigInt.asUintN(128, v)
    for (let word = 0; word < 4; word++) {
      buf[i * 4 + word] = Number(bits & 0xffffffffn)
      bits >>= 32n
    }
  })
  return {
    field: new Field(name, type, true),
    data: makeData({
      type,
      data: buf,
      length: values.length,
      nullCount,
      nullBitmap,
    }),
  }
}

function stringList(name: string, items: readonly string[]): ArrowColumnEntry {
  return fieldList(name, vectorFromArray(items, new Utf8()).data[0]!)
}

function stringLists(
  name: string,
  rows: readonly (readonly string[])[]
): ArrowColumnEntry {
  const itemField = new Field('item', new Utf8(), false)
  const type = new List(itemField)
  const flat: string[] = []
  const offsets = new Int32Array(rows.length + 1)
  for (let i = 0; i < rows.length; i++) {
    offsets[i] = flat.length
    for (const value of rows[i]!) flat.push(value)
  }
  offsets[rows.length] = flat.length
  const child = vectorFromArray(flat, new Utf8()).data[0]!
  return {
    field: new Field(name, type, false),
    data: makeData({
      type,
      length: rows.length,
      child,
      valueOffsets: offsets,
    }),
  }
}

function tagFacetLists(
  name: string,
  rows: readonly (readonly { readonly tag: string; readonly count: number }[])[]
): ArrowColumnEntry {
  const fields = [
    new Field('tag', new Utf8(), false),
    new Field('count', new Int64(), false),
  ]
  const structType = new Struct(fields)
  const listType = new List(new Field('item', structType, false))
  const flatTags: string[] = []
  const flatCounts: bigint[] = []
  const offsets = new Int32Array(rows.length + 1)
  for (let i = 0; i < rows.length; i++) {
    offsets[i] = flatTags.length
    for (const item of rows[i]!) {
      flatTags.push(item.tag)
      flatCounts.push(BigInt(item.count))
    }
  }
  offsets[rows.length] = flatTags.length
  const child = makeData({
    type: structType,
    length: flatTags.length,
    children: [
      vectorFromArray(flatTags, new Utf8()).data[0]!,
      vectorFromArray(flatCounts, new Int64()).data[0]!,
    ],
  })
  return {
    field: new Field(name, listType, false),
    data: makeData({
      type: listType,
      length: rows.length,
      child,
      valueOffsets: offsets,
    }),
  }
}

function storedFacetLists(
  name: string,
  rows: readonly (readonly {
    readonly key: string
    readonly value: string
    readonly count: number
  }[])[]
): ArrowColumnEntry {
  const fields = [
    new Field('key', new Utf8(), false),
    new Field('value', new Utf8(), false),
    new Field('count', new Int64(), false),
  ]
  const structType = new Struct(fields)
  const listType = new List(new Field('item', structType, false))
  const flatKeys: string[] = []
  const flatValues: string[] = []
  const flatCounts: bigint[] = []
  const offsets = new Int32Array(rows.length + 1)
  for (let i = 0; i < rows.length; i++) {
    offsets[i] = flatKeys.length
    for (const item of rows[i]!) {
      flatKeys.push(item.key)
      flatValues.push(item.value)
      flatCounts.push(BigInt(item.count))
    }
  }
  offsets[rows.length] = flatKeys.length
  const child = makeData({
    type: structType,
    length: flatKeys.length,
    children: [
      vectorFromArray(flatKeys, new Utf8()).data[0]!,
      vectorFromArray(flatValues, new Utf8()).data[0]!,
      vectorFromArray(flatCounts, new Int64()).data[0]!,
    ],
  })
  return {
    field: new Field(name, listType, false),
    data: makeData({
      type: listType,
      length: rows.length,
      child,
      valueOffsets: offsets,
    }),
  }
}

type StepHierarchySeed = {
  readonly id: string
  readonly resultID: string
  readonly parentStepID?: string | null
  readonly depth?: number | null
  readonly childCount?: number | null
}

function computeSeedStepHierarchy(
  steps: readonly StepHierarchySeed[]
): { readonly depth: number; readonly childCount: number }[] {
  const byResult = new Map<string, Map<string, StepHierarchySeed>>()
  const childCounts = new Map<string, Map<string, number>>()

  for (const step of steps) {
    let resultMap = byResult.get(step.resultID)
    if (!resultMap) {
      resultMap = new Map()
      byResult.set(step.resultID, resultMap)
    }
    if (!resultMap.has(step.id)) resultMap.set(step.id, step)
  }

  for (const step of steps) {
    const parentID = step.parentStepID?.trim() || null
    if (!parentID || parentID === step.id) continue
    const resultMap = byResult.get(step.resultID)
    if (!resultMap?.has(parentID)) continue
    let counts = childCounts.get(step.resultID)
    if (!counts) {
      counts = new Map()
      childCounts.set(step.resultID, counts)
    }
    counts.set(parentID, (counts.get(parentID) ?? 0) + 1)
  }

  return steps.map(step => {
    const resultMap = byResult.get(step.resultID)
    let depth = 0
    let currentParent = step.parentStepID?.trim() || null
    const visited = new Set<string>([step.id])
    while (currentParent && !visited.has(currentParent)) {
      const parent = resultMap?.get(currentParent)
      if (!parent) break
      visited.add(currentParent)
      depth++
      currentParent = parent.parentStepID?.trim() || null
    }
    const counts = childCounts.get(step.resultID)
    return {
      depth: step.depth ?? depth,
      childCount: step.childCount ?? counts?.get(step.id) ?? 0,
    }
  })
}

export function ipcFrame(table: Table): ArrowFrame {
  const ipc = new Uint8Array(tableToIPC(table, 'stream'))
  return decodeArrow(ipc, BigInt(table.numRows))
}

export function evalAttributeDefinitionsTable(): Table {
  const pathPartType = new Struct([
    new Field('key', new Utf8(), true),
    new Field('index', new Uint64(), true),
  ])
  const pathListType = new List(new Field('item', pathPartType, false))
  return new Table({
    name: vectorFromArray(['service', 'timeout_ms'], new Utf8()),
    attributeScope: vectorFromArray(['case', 'step'], new Utf8()),
    owner: vectorFromArray(['case', 'step'], new Utf8()),
    path: vectorFromArray(
      [
        [
          { key: 'metadata', index: null },
          { key: 'service', index: null },
        ],
        [
          { key: 'extras', index: null },
          { key: 'retries', index: null },
          { key: null, index: 0n },
        ],
      ],
      pathListType
    ),
    type: vectorFromArray(['string', 'int64'], new Utf8()),
  })
}

export type EvalSummarySeed = {
  id: string
  evaluation: string
  name: string
  source: string
  sourceEvalID?: string | null
  sourcePath?: string | null
  model?: string | null
  agent?: string | null
  promptVariant?: string | null
  reasoningEffort?: string | null
  observedTimestamp: bigint
  startTime?: bigint | null
  endTime?: bigint | null
  duration?: bigint | null
  storedDuration?: bigint | null
  computedDuration?: bigint | null
  durationSource?: 'stored' | 'computed' | 'none'
  inputTokens?: bigint | null
  outputTokens?: bigint | null
  totalTokens?: bigint | null
  totalCost?: number | null
  storedCost?: number | null
  computedCost?: number | null
  costSource?: 'stored' | 'computed' | 'none'
  costCurrency?: string | null
  caseCount: number
  resultCount: number
  repeatCount?: number | null
  minRepeats?: number | null
  maxRepeats?: number | null
  repeatScope?: 'summary' | 'single' | 'uniform' | 'partial' | 'none'
  passedCount: number
  failedCount: number
  errorCount?: number
  gradedCaseCount?: number
  ungradedCaseCount?: number
  unrunCaseCount?: number
  gradedResultCount?: number
  ungradedResultCount?: number
  errorResultCount?: number
  hasPassRule: boolean
  hasError: boolean
  passRate?: number | null
  passAt1?: number | null
  passPowK?: number | null
  passAtK?: number | null
  primaryMetricName?: string | null
  primaryMetricMean?: number | null
  toolCallCount: number
  hasToolError: boolean
  localTags?: readonly string[]
  localNote?: string | null
  taggedCaseCount?: number
  availableLocalTags?: readonly {
    readonly tag: string
    readonly count: number
  }[]
  summaryGrades?: {
    id: string
    name: string
    passed: boolean | null
    score: number | null
    explanation?: string | null
    extras?: AttributeFixture | null
  }[]
}

function buildSummaryGradeList(
  rows: readonly EvalSummarySeed[]
): ArrowColumnEntry {
  const flat = rows.flatMap(r => r.summaryGrades ?? [])
  const itemFields = [
    new Field('id', new Utf8(), false),
    new Field('sourceGradeID', new Utf8(), true),
    new Field('name', new Utf8(), false),
    new Field('rawName', new Utf8(), true),
    new Field('grader', new Utf8(), true),
    new Field('passed', new Bool(), true),
    new Field('score', new Float64(), true),
    new Field('explanation', new Utf8(), true),
    new Field('traceId', new Utf8(), true),
    new Field('spanId', new Utf8(), true),
    new Field('observedTimestamp', new Uint64(), true),
    variantField('extras', true),
  ]
  const structType = new Struct(itemFields)
  const flatData =
    flat.length === 0
      ? makeData({
          type: structType,
          length: 0,
          children: itemFields.map(f =>
            f.metadata.get('ARROW:extension:name') === 'arrow.parquet.variant'
              ? variantColumn([])
              : vectorFromArray([], f.type).data[0]!
          ),
        })
      : makeData({
          type: structType,
          length: flat.length,
          children: [
            vectorFromArray(
              flat.map(g => g.id),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(() => null),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(g => g.name),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(g => g.name),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(() => null),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(g => g.passed),
              new Bool()
            ).data[0]!,
            vectorFromArray(
              flat.map(g => g.score),
              new Float64()
            ).data[0]!,
            vectorFromArray(
              flat.map(g => g.explanation ?? null),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(() => null),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(() => null),
              new Utf8()
            ).data[0]!,
            vectorFromArray(
              flat.map(() => null),
              new Uint64()
            ).data[0]!,
            variantColumn(flat.map(g => g.extras ?? null)),
          ],
        })

  const offsets = [0]
  let total = 0
  for (const r of rows) {
    total += r.summaryGrades?.length ?? 0
    offsets.push(total)
  }
  const type = new List(new Field('item', structType, false))
  return {
    field: new Field('summaryGrades', type, false),
    data: makeData({
      type,
      length: rows.length,
      child: flatData,
      valueOffsets: Int32Array.from(offsets),
    }),
  }
}

export function evalRunSummariesTable(rows: readonly EvalSummarySeed[]): Table {
  const columns = [
    col(
      'id',
      rows.map(r => r.id),
      new Utf8(),
      false
    ),
    col(
      'evaluation',
      rows.map(r => r.evaluation),
      new Utf8(),
      false
    ),
    col(
      'name',
      rows.map(r => r.name),
      new Utf8(),
      false
    ),
    col(
      'source',
      rows.map(r => r.source),
      new Utf8(),
      false
    ),
    col(
      'sourceEvalID',
      rows.map(r => r.sourceEvalID ?? null),
      new Utf8()
    ),
    col(
      'sourcePath',
      rows.map(r => r.sourcePath ?? null),
      new Utf8()
    ),
    col(
      'model',
      rows.map(r => r.model ?? null),
      new Utf8()
    ),
    col(
      'agent',
      rows.map(r => r.agent ?? null),
      new Utf8()
    ),
    col(
      'promptVariant',
      rows.map(r => r.promptVariant ?? null),
      new Utf8()
    ),
    col(
      'reasoningEffort',
      rows.map(r => r.reasoningEffort ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      rows.map(r => r.observedTimestamp),
      new Uint64(),
      false
    ),
    col(
      'startTime',
      rows.map(r => r.startTime ?? null),
      new Uint64()
    ),
    col(
      'endTime',
      rows.map(r => r.endTime ?? null),
      new Uint64()
    ),
    hugeintCol(
      'duration',
      rows.map(r => r.duration ?? null)
    ),
    hugeintCol(
      'storedDuration',
      rows.map(r =>
        r.storedDuration !== undefined ? r.storedDuration : (r.duration ?? null)
      )
    ),
    hugeintCol(
      'computedDuration',
      rows.map(r => r.computedDuration ?? null)
    ),
    col(
      'durationSource',
      rows.map(
        r =>
          r.durationSource ??
          (r.storedDuration != null || r.duration != null
            ? 'stored'
            : r.computedDuration != null
              ? 'computed'
              : 'none')
      ),
      new Utf8(),
      false
    ),
    hugeintCol(
      'inputTokens',
      rows.map(r => r.inputTokens ?? null)
    ),
    hugeintCol(
      'outputTokens',
      rows.map(r => r.outputTokens ?? null)
    ),
    hugeintCol(
      'totalTokens',
      rows.map(r => r.totalTokens ?? null)
    ),
    col(
      'totalCost',
      rows.map(r => r.totalCost ?? null),
      new Float64()
    ),
    col(
      'storedCost',
      rows.map(r =>
        r.storedCost !== undefined ? r.storedCost : (r.totalCost ?? null)
      ),
      new Float64()
    ),
    col(
      'computedCost',
      rows.map(r => r.computedCost ?? null),
      new Float64()
    ),
    col(
      'costSource',
      rows.map(
        r =>
          r.costSource ??
          (r.storedCost != null || r.totalCost != null
            ? 'stored'
            : r.computedCost != null
              ? 'computed'
              : 'none')
      ),
      new Utf8(),
      false
    ),
    col(
      'costCurrency',
      rows.map(r => r.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'caseCount',
      rows.map(r => BigInt(r.caseCount)),
      new Int64(),
      false
    ),
    col(
      'resultCount',
      rows.map(r => BigInt(r.resultCount)),
      new Int64(),
      false
    ),
    col(
      'repeatCount',
      rows.map(r =>
        r.repeatCount !== undefined && r.repeatCount !== null
          ? BigInt(r.repeatCount)
          : null
      ),
      new Int64()
    ),
    col(
      'minRepeats',
      rows.map(r => {
        const value =
          r.minRepeats !== undefined
            ? r.minRepeats
            : (r.repeatCount ??
              (r.caseCount > 0 && r.resultCount > 0 ? 1 : null))
        return value !== null ? BigInt(value) : null
      }),
      new Int64()
    ),
    col(
      'maxRepeats',
      rows.map(r => {
        const value =
          r.maxRepeats !== undefined
            ? r.maxRepeats
            : (r.repeatCount ??
              (r.caseCount > 0 && r.resultCount > 0 ? 1 : null))
        return value !== null ? BigInt(value) : null
      }),
      new Int64()
    ),
    col(
      'repeatScope',
      rows.map(
        r =>
          r.repeatScope ??
          (r.caseCount === 0 && r.hasPassRule
            ? 'summary'
            : r.caseCount === 0 || r.resultCount === 0
              ? 'none'
              : (r.repeatCount ?? 1) > 1
                ? 'uniform'
                : 'single')
      ),
      new Utf8(),
      false
    ),
    col(
      'passedCount',
      rows.map(r => BigInt(r.passedCount)),
      new Int64(),
      false
    ),
    col(
      'failedCount',
      rows.map(r => BigInt(r.failedCount)),
      new Int64(),
      false
    ),
    col(
      'errorCount',
      rows.map(r => BigInt(r.errorCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'gradedCaseCount',
      rows.map(r => BigInt(r.gradedCaseCount ?? r.passedCount + r.failedCount)),
      new Int64(),
      false
    ),
    col(
      'ungradedCaseCount',
      rows.map(r =>
        BigInt(
          r.ungradedCaseCount ??
            Math.max(0, r.caseCount - (r.passedCount + r.failedCount))
        )
      ),
      new Int64(),
      false
    ),
    col(
      'unrunCaseCount',
      rows.map(r => BigInt(r.unrunCaseCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'gradedResultCount',
      rows.map(r => BigInt(r.gradedResultCount ?? r.resultCount)),
      new Int64(),
      false
    ),
    col(
      'ungradedResultCount',
      rows.map(r => BigInt(r.ungradedResultCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'errorResultCount',
      rows.map(r => BigInt(r.errorResultCount ?? r.errorCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'hasPassRule',
      rows.map(r => r.hasPassRule),
      new Bool(),
      false
    ),
    col(
      'hasError',
      rows.map(r => r.hasError),
      new Bool(),
      false
    ),
    col(
      'passRate',
      rows.map(r => r.passRate ?? null),
      new Float64()
    ),
    col(
      'passAt1',
      rows.map(r =>
        r.passAt1 !== undefined ? r.passAt1 : (r.passRate ?? null)
      ),
      new Float64()
    ),
    col(
      'passPowK',
      rows.map(r =>
        r.passPowK !== undefined ? r.passPowK : (r.passRate ?? null)
      ),
      new Float64()
    ),
    col(
      'passAtK',
      rows.map(r =>
        r.passAtK !== undefined ? r.passAtK : (r.passRate ?? null)
      ),
      new Float64()
    ),
    col(
      'primaryMetricName',
      rows.map(r => r.primaryMetricName ?? null),
      new Utf8()
    ),
    col(
      'primaryMetricMean',
      rows.map(r => r.primaryMetricMean ?? null),
      new Float64()
    ),
    col(
      'toolCallCount',
      rows.map(r => BigInt(r.toolCallCount)),
      new Int64(),
      false
    ),
    col(
      'hasToolError',
      rows.map(r => r.hasToolError),
      new Bool(),
      false
    ),
    stringLists(
      'localTags',
      rows.map(r => r.localTags ?? [])
    ),
    col(
      'localNote',
      rows.map(r => r.localNote ?? null),
      new Utf8()
    ),
    col(
      'taggedCaseCount',
      rows.map(r => BigInt(r.taggedCaseCount ?? 0)),
      new Int64(),
      false
    ),
    tagFacetLists(
      'availableLocalTags',
      rows.map(r => r.availableLocalTags ?? [])
    ),
    buildSummaryGradeList(rows),
  ]
  const schema = new Schema(columns.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: rows.length,
    children: columns.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}

export function evalRunViewTable(seed: {
  run: EvalSummarySeed & { traceId?: string | null; spanId?: string | null }
  comparableRunIDs: readonly string[]
  graders: readonly string[]
  cases: readonly {
    id: string
    sourceCaseID?: string | null
    compareKey?: string
    ordinal?: number | null
    name?: string | null
    matched?: boolean | null
    hasInput?: boolean
    inputPreview?: string | null
    metadata?: AttributeFixture | null
    hasError: boolean
    toolCallCount: number
    hasToolError: boolean
    localTags?: readonly string[]
    localNote?: string | null
  }[]
  storedFacets?: readonly {
    readonly key: string
    readonly value: string
    readonly count: number
  }[]
  localTagFacets?: readonly { readonly tag: string; readonly count: number }[]
  results: readonly {
    id: string
    caseID: string
    sourceResultID?: string | null
    repeatIndex?: number | null
    ordinal?: number | null
    status?: string | null
    hasError: boolean
    errorMessage?: string | null
    observedTimestamp?: bigint | null
    startTime?: bigint | null
    endTime?: bigint | null
    duration?: bigint | null
    inputTokens?: bigint | null
    outputTokens?: bigint | null
    cacheTokens?: bigint | null
    reasoningTokens?: bigint | null
    totalTokens?: bigint | null
    cost?: number | null
    costCurrency?: string | null
    traceId?: string | null
    spanId?: string | null
    stepCount?: number
    toolCallCount: number
    hasToolError: boolean
    turnCount?: number
    turnMask?: string
  }[]
  grades: readonly {
    id: string
    resultID: string
    caseID: string
    sourceGradeID?: string | null
    name: string
    rawName?: string | null
    grader?: string | null
    score: number | null
    passed: boolean | null
  }[]
  steps: readonly {
    id: string
    resultID: string
    caseID: string
    ordinal?: number | null
    parentStepID?: string | null
    turnStepID?: string | null
    depth?: number | null
    childCount?: number | null
    kind?: string | null
    name?: string | null
    status?: string | null
    hasError: boolean
    duration?: bigint | null
    totalTokens?: bigint | null
    cost?: number | null
    costCurrency?: string | null
    toolCallCount: number
  }[]
}): Table {
  const summaryTable = evalRunSummariesTable([seed.run])
  const runBatch = summaryTable.batches[0]!
  const summaryColumns = summaryTable.schema.fields.map((field, index) => ({
    field,
    data: runBatch.data.children[index]!,
  }))
  const runStruct = singleRowStruct('run', [
    ...summaryColumns,
    col('traceId', [seed.run.traceId ?? null], new Utf8()),
    col('spanId', [seed.run.spanId ?? null], new Utf8()),
  ])

  const casesCol = structListFromColumns('cases', seed.cases.length, [
    col(
      'id',
      seed.cases.map(c => c.id),
      new Utf8(),
      false
    ),
    col(
      'sourceCaseID',
      seed.cases.map(c => c.sourceCaseID ?? null),
      new Utf8()
    ),
    col(
      'compareKey',
      seed.cases.map(c => c.compareKey ?? c.sourceCaseID?.trim() ?? c.id),
      new Utf8(),
      false
    ),
    col(
      'ordinal',
      seed.cases.map(c =>
        c.ordinal !== undefined && c.ordinal !== null ? BigInt(c.ordinal) : null
      ),
      new Uint64()
    ),
    col(
      'name',
      seed.cases.map(c => c.name ?? null),
      new Utf8()
    ),
    col(
      'hasInput',
      seed.cases.map(c => c.hasInput ?? false),
      new Bool(),
      false
    ),
    col(
      'inputPreview',
      seed.cases.map(c => c.inputPreview ?? null),
      new Utf8()
    ),
    buildVariantFieldAndData(
      'metadata',
      seed.cases.map(c => c.metadata ?? null)
    ),
    col(
      'hasError',
      seed.cases.map(c => c.hasError),
      new Bool(),
      false
    ),
    col(
      'toolCallCount',
      seed.cases.map(c => BigInt(c.toolCallCount)),
      new Int64(),
      false
    ),
    col(
      'hasToolError',
      seed.cases.map(c => c.hasToolError),
      new Bool(),
      false
    ),
    stringLists(
      'localTags',
      seed.cases.map(c => c.localTags ?? [])
    ),
    col(
      'localNote',
      seed.cases.map(c => c.localNote ?? null),
      new Utf8()
    ),
    ...(seed.cases.some(c => c.matched !== undefined)
      ? [
          col(
            'matched',
            seed.cases.map(c => (c.matched === undefined ? true : c.matched)),
            new Bool(),
            true
          ),
        ]
      : []),
  ])

  const resultsCol = structListFromColumns('results', seed.results.length, [
    col(
      'id',
      seed.results.map(r => r.id),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.results.map(r => r.caseID),
      new Utf8(),
      false
    ),
    col(
      'sourceResultID',
      seed.results.map(r => r.sourceResultID ?? null),
      new Utf8()
    ),
    col(
      'repeatIndex',
      seed.results.map(r =>
        r.repeatIndex !== undefined && r.repeatIndex !== null
          ? BigInt(r.repeatIndex)
          : null
      ),
      new Uint64()
    ),
    col(
      'ordinal',
      seed.results.map(r =>
        r.ordinal !== undefined && r.ordinal !== null ? BigInt(r.ordinal) : null
      ),
      new Uint64()
    ),
    col(
      'status',
      seed.results.map(r => r.status ?? null),
      new Utf8()
    ),
    col(
      'hasError',
      seed.results.map(r => r.hasError),
      new Bool(),
      false
    ),
    col(
      'errorMessage',
      seed.results.map(r => r.errorMessage ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      seed.results.map(r => r.observedTimestamp ?? null),
      new Uint64()
    ),
    col(
      'startTime',
      seed.results.map(r => r.startTime ?? null),
      new Uint64()
    ),
    col(
      'endTime',
      seed.results.map(r => r.endTime ?? null),
      new Uint64()
    ),
    col(
      'duration',
      seed.results.map(r => r.duration ?? null),
      new Uint64()
    ),
    col(
      'inputTokens',
      seed.results.map(r => r.inputTokens ?? null),
      new Uint64()
    ),
    col(
      'outputTokens',
      seed.results.map(r => r.outputTokens ?? null),
      new Uint64()
    ),
    col(
      'cacheTokens',
      seed.results.map(r => r.cacheTokens ?? null),
      new Uint64()
    ),
    col(
      'reasoningTokens',
      seed.results.map(r => r.reasoningTokens ?? null),
      new Uint64()
    ),
    col(
      'totalTokens',
      seed.results.map(r => r.totalTokens ?? null),
      new Uint64()
    ),
    col(
      'cost',
      seed.results.map(r => r.cost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      seed.results.map(r => r.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'traceId',
      seed.results.map(r => r.traceId ?? null),
      new Utf8()
    ),
    col(
      'spanId',
      seed.results.map(r => r.spanId ?? null),
      new Utf8()
    ),
    col(
      'stepCount',
      seed.results.map(r =>
        BigInt(
          r.stepCount ??
            seed.steps.filter(step => step.resultID === r.id).length
        )
      ),
      new Int64(),
      false
    ),
    col(
      'toolCallCount',
      seed.results.map(r => BigInt(r.toolCallCount)),
      new Int64(),
      false
    ),
    col(
      'hasToolError',
      seed.results.map(r => r.hasToolError),
      new Bool(),
      false
    ),
    col(
      'turnCount',
      seed.results.map(r =>
        BigInt(
          r.turnCount ??
            seed.steps.filter(
              step => step.resultID === r.id && !step.turnStepID
            ).length
        )
      ),
      new Int64(),
      false
    ),
    col(
      'turnMask',
      seed.results.map(r => r.turnMask ?? ''),
      new Utf8(),
      false
    ),
  ])

  const gradesCol = structListFromColumns('grades', seed.grades.length, [
    col(
      'id',
      seed.grades.map(g => g.id),
      new Utf8(),
      false
    ),
    col(
      'resultID',
      seed.grades.map(g => g.resultID),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.grades.map(g => g.caseID),
      new Utf8(),
      false
    ),
    col(
      'sourceGradeID',
      seed.grades.map(g => g.sourceGradeID ?? null),
      new Utf8()
    ),
    col(
      'name',
      seed.grades.map(g => g.name),
      new Utf8(),
      false
    ),
    col(
      'rawName',
      seed.grades.map(g => g.rawName ?? null),
      new Utf8()
    ),
    col(
      'grader',
      seed.grades.map(g => g.grader ?? null),
      new Utf8()
    ),
    col(
      'score',
      seed.grades.map(g => g.score),
      new Float64()
    ),
    col(
      'passed',
      seed.grades.map(g => g.passed),
      new Bool()
    ),
  ])

  const viewHierarchy = computeSeedStepHierarchy(seed.steps)
  const stepsCol = structListFromColumns('steps', seed.steps.length, [
    col(
      'id',
      seed.steps.map(s => s.id),
      new Utf8(),
      false
    ),
    col(
      'resultID',
      seed.steps.map(s => s.resultID),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.steps.map(s => s.caseID),
      new Utf8(),
      false
    ),
    col(
      'ordinal',
      seed.steps.map(s =>
        s.ordinal !== undefined && s.ordinal !== null ? BigInt(s.ordinal) : null
      ),
      new Uint64()
    ),
    col(
      'parentStepID',
      seed.steps.map(s => s.parentStepID ?? null),
      new Utf8()
    ),
    col(
      'turnStepID',
      seed.steps.map(s => s.turnStepID ?? null),
      new Utf8()
    ),
    col(
      'depth',
      viewHierarchy.map(h => h.depth),
      new Uint32(),
      false
    ),
    col(
      'childCount',
      viewHierarchy.map(h => BigInt(h.childCount)),
      new Int64(),
      false
    ),
    col(
      'kind',
      seed.steps.map(s => s.kind ?? null),
      new Utf8()
    ),
    col(
      'name',
      seed.steps.map(s => s.name ?? null),
      new Utf8()
    ),
    col(
      'status',
      seed.steps.map(s => s.status ?? null),
      new Utf8()
    ),
    col(
      'hasError',
      seed.steps.map(s => s.hasError),
      new Bool(),
      false
    ),
    col(
      'duration',
      seed.steps.map(s => s.duration ?? null),
      new Uint64()
    ),
    col(
      'totalTokens',
      seed.steps.map(s => s.totalTokens ?? null),
      new Uint64()
    ),
    col(
      'cost',
      seed.steps.map(s => s.cost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      seed.steps.map(s => s.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'toolCallCount',
      seed.steps.map(s => BigInt(s.toolCallCount)),
      new Int64(),
      false
    ),
  ])

  const topCols = [
    runStruct,
    stringList('comparableRunIDs', seed.comparableRunIDs),
    stringList('graders', seed.graders),
    storedFacetLists('storedFacets', [seed.storedFacets ?? []]),
    tagFacetLists('localTagFacets', [seed.localTagFacets ?? []]),
    casesCol,
    resultsCol,
    gradesCol,
    stepsCol,
  ]
  const schema = new Schema(topCols.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: topCols.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}

export function evalCaseDetailTable(seed: {
  case: {
    id: string
    sourceCaseID?: string | null
    compareKey?: string
    ordinal?: number | null
    name?: string | null
    input?: AttributeFixture | null
    target?: AttributeFixture | null
    metadata?: AttributeFixture | null
    localTags?: readonly string[]
    localNote?: string | null
  }
  runs: readonly {
    runID: string
    evaluation: string
    name: string
    source: string
    sourceEvalID?: string | null
    sourcePath?: string | null
    model?: string | null
    agent?: string | null
    promptVariant?: string | null
    observedTimestamp: bigint
    startTime?: bigint | null
    endTime?: bigint | null
    duration?: bigint | null
    costCurrency?: string | null
    traceId?: string | null
    spanId?: string | null
    config?: AttributeFixture | null
    metadata?: AttributeFixture | null
    caseFound: boolean
    caseID?: string | null
    caseOrdinal?: number | null
    caseName?: string | null
    hasError: boolean
    toolCallCount: number
    hasToolError: boolean
  }[]
  results: readonly {
    runID: string
    id: string
    caseID: string
    sourceResultID?: string | null
    repeatIndex?: number | null
    ordinal?: number | null
    status?: string | null
    hasError: boolean
    errorMessage?: string | null
    observedTimestamp?: bigint | null
    startTime?: bigint | null
    endTime?: bigint | null
    duration?: bigint | null
    inputTokens?: bigint | null
    outputTokens?: bigint | null
    cacheTokens?: bigint | null
    reasoningTokens?: bigint | null
    totalTokens?: bigint | null
    cost?: number | null
    costCurrency?: string | null
    traceId?: string | null
    spanId?: string | null
    output?: AttributeFixture | null
    extras?: AttributeFixture | null
    toolCallCount: number
    hasToolError: boolean
    turnCount?: number
    turnMask?: string
  }[]
  grades: readonly {
    runID: string
    id: string
    resultID: string
    caseID: string
    sourceGradeID?: string | null
    name: string
    rawName?: string | null
    grader?: string | null
    passed: boolean | null
    score: number | null
    explanation?: string | null
    traceId?: string | null
    spanId?: string | null
    observedTimestamp?: bigint | null
    extras?: AttributeFixture | null
  }[]
  steps: readonly {
    runID: string
    id: string
    resultID: string
    caseID: string
    sourceStepID?: string | null
    ordinal?: number | null
    parentStepID?: string | null
    turnStepID?: string | null
    depth?: number | null
    childCount?: number | null
    kind?: string | null
    name?: string | null
    status?: string | null
    errorMessage?: string | null
    hasError: boolean
    errorPatternKey?: string | null
    inputPreview?: string | null
    observedTimestamp?: bigint | null
    startTime?: bigint | null
    endTime?: bigint | null
    duration?: bigint | null
    inputTokens?: bigint | null
    outputTokens?: bigint | null
    cacheTokens?: bigint | null
    reasoningTokens?: bigint | null
    totalTokens?: bigint | null
    cost?: number | null
    costCurrency?: string | null
    traceId?: string | null
    spanId?: string | null
    toolCallCount: number
  }[]
}): Table {
  const caseCol = singleRowStruct('case', [
    col('id', [seed.case.id], new Utf8(), false),
    col('sourceCaseID', [seed.case.sourceCaseID ?? null], new Utf8()),
    col(
      'compareKey',
      [seed.case.compareKey ?? seed.case.sourceCaseID?.trim() ?? seed.case.id],
      new Utf8(),
      false
    ),
    col(
      'ordinal',
      [
        seed.case.ordinal !== undefined && seed.case.ordinal !== null
          ? BigInt(seed.case.ordinal)
          : null,
      ],
      new Uint64()
    ),
    col('name', [seed.case.name ?? null], new Utf8()),
    buildVariantFieldAndData('input', [seed.case.input ?? null]),
    buildVariantFieldAndData('target', [seed.case.target ?? null]),
    buildVariantFieldAndData('metadata', [seed.case.metadata ?? null]),
    stringList('localTags', seed.case.localTags ?? []),
    col('localNote', [seed.case.localNote ?? null], new Utf8()),
  ])

  const runsCol = structListFromColumns('runs', seed.runs.length, [
    col(
      'runID',
      seed.runs.map(r => r.runID),
      new Utf8(),
      false
    ),
    col(
      'evaluation',
      seed.runs.map(r => r.evaluation),
      new Utf8(),
      false
    ),
    col(
      'name',
      seed.runs.map(r => r.name),
      new Utf8(),
      false
    ),
    col(
      'source',
      seed.runs.map(r => r.source),
      new Utf8(),
      false
    ),
    col(
      'sourceEvalID',
      seed.runs.map(r => r.sourceEvalID ?? null),
      new Utf8()
    ),
    col(
      'sourcePath',
      seed.runs.map(r => r.sourcePath ?? null),
      new Utf8()
    ),
    col(
      'model',
      seed.runs.map(r => r.model ?? null),
      new Utf8()
    ),
    col(
      'agent',
      seed.runs.map(r => r.agent ?? null),
      new Utf8()
    ),
    col(
      'promptVariant',
      seed.runs.map(r => r.promptVariant ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      seed.runs.map(r => r.observedTimestamp),
      new Uint64(),
      false
    ),
    col(
      'startTime',
      seed.runs.map(r => r.startTime ?? null),
      new Uint64()
    ),
    col(
      'endTime',
      seed.runs.map(r => r.endTime ?? null),
      new Uint64()
    ),
    col(
      'duration',
      seed.runs.map(r => r.duration ?? null),
      new Uint64()
    ),
    col(
      'costCurrency',
      seed.runs.map(r => r.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'traceId',
      seed.runs.map(r => r.traceId ?? null),
      new Utf8()
    ),
    col(
      'spanId',
      seed.runs.map(r => r.spanId ?? null),
      new Utf8()
    ),
    buildVariantFieldAndData(
      'config',
      seed.runs.map(r => r.config ?? null)
    ),
    buildVariantFieldAndData(
      'metadata',
      seed.runs.map(r => r.metadata ?? null)
    ),
    col(
      'caseFound',
      seed.runs.map(r => r.caseFound),
      new Bool(),
      false
    ),
    col(
      'caseID',
      seed.runs.map(r => r.caseID ?? null),
      new Utf8()
    ),
    col(
      'caseOrdinal',
      seed.runs.map(r =>
        r.caseOrdinal !== undefined && r.caseOrdinal !== null
          ? BigInt(r.caseOrdinal)
          : null
      ),
      new Uint64()
    ),
    col(
      'caseName',
      seed.runs.map(r => r.caseName ?? null),
      new Utf8()
    ),
    col(
      'hasError',
      seed.runs.map(r => r.hasError),
      new Bool(),
      false
    ),
    col(
      'toolCallCount',
      seed.runs.map(r => BigInt(r.toolCallCount)),
      new Int64(),
      false
    ),
    col(
      'hasToolError',
      seed.runs.map(r => r.hasToolError),
      new Bool(),
      false
    ),
  ])

  const resultsCol = structListFromColumns('results', seed.results.length, [
    col(
      'runID',
      seed.results.map(r => r.runID),
      new Utf8(),
      false
    ),
    col(
      'id',
      seed.results.map(r => r.id),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.results.map(r => r.caseID),
      new Utf8(),
      false
    ),
    col(
      'sourceResultID',
      seed.results.map(r => r.sourceResultID ?? null),
      new Utf8()
    ),
    col(
      'repeatIndex',
      seed.results.map(r =>
        r.repeatIndex !== undefined && r.repeatIndex !== null
          ? BigInt(r.repeatIndex)
          : null
      ),
      new Uint64()
    ),
    col(
      'ordinal',
      seed.results.map(r =>
        r.ordinal !== undefined && r.ordinal !== null ? BigInt(r.ordinal) : null
      ),
      new Uint64()
    ),
    col(
      'status',
      seed.results.map(r => r.status ?? null),
      new Utf8()
    ),
    col(
      'hasError',
      seed.results.map(r => r.hasError),
      new Bool(),
      false
    ),
    col(
      'errorMessage',
      seed.results.map(r => r.errorMessage ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      seed.results.map(r => r.observedTimestamp ?? null),
      new Uint64()
    ),
    col(
      'startTime',
      seed.results.map(r => r.startTime ?? null),
      new Uint64()
    ),
    col(
      'endTime',
      seed.results.map(r => r.endTime ?? null),
      new Uint64()
    ),
    col(
      'duration',
      seed.results.map(r => r.duration ?? null),
      new Uint64()
    ),
    col(
      'inputTokens',
      seed.results.map(r => r.inputTokens ?? null),
      new Uint64()
    ),
    col(
      'outputTokens',
      seed.results.map(r => r.outputTokens ?? null),
      new Uint64()
    ),
    col(
      'cacheTokens',
      seed.results.map(r => r.cacheTokens ?? null),
      new Uint64()
    ),
    col(
      'reasoningTokens',
      seed.results.map(r => r.reasoningTokens ?? null),
      new Uint64()
    ),
    col(
      'totalTokens',
      seed.results.map(r => r.totalTokens ?? null),
      new Uint64()
    ),
    col(
      'cost',
      seed.results.map(r => r.cost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      seed.results.map(r => r.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'traceId',
      seed.results.map(r => r.traceId ?? null),
      new Utf8()
    ),
    col(
      'spanId',
      seed.results.map(r => r.spanId ?? null),
      new Utf8()
    ),
    buildVariantFieldAndData(
      'output',
      seed.results.map(r => r.output ?? null)
    ),
    buildVariantFieldAndData(
      'extras',
      seed.results.map(r => r.extras ?? null)
    ),
    col(
      'toolCallCount',
      seed.results.map(r => BigInt(r.toolCallCount)),
      new Int64(),
      false
    ),
    col(
      'hasToolError',
      seed.results.map(r => r.hasToolError),
      new Bool(),
      false
    ),
    col(
      'turnCount',
      seed.results.map(r =>
        BigInt(
          r.turnCount ??
            seed.steps.filter(
              step => step.resultID === r.id && !step.turnStepID
            ).length
        )
      ),
      new Int64(),
      false
    ),
    col(
      'turnMask',
      seed.results.map(r => r.turnMask ?? ''),
      new Utf8(),
      false
    ),
  ])

  const gradesCol = structListFromColumns('grades', seed.grades.length, [
    col(
      'runID',
      seed.grades.map(g => g.runID),
      new Utf8(),
      false
    ),
    col(
      'id',
      seed.grades.map(g => g.id),
      new Utf8(),
      false
    ),
    col(
      'resultID',
      seed.grades.map(g => g.resultID),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.grades.map(g => g.caseID),
      new Utf8(),
      false
    ),
    col(
      'sourceGradeID',
      seed.grades.map(g => g.sourceGradeID ?? null),
      new Utf8()
    ),
    col(
      'name',
      seed.grades.map(g => g.name),
      new Utf8(),
      false
    ),
    col(
      'rawName',
      seed.grades.map(g => g.rawName ?? null),
      new Utf8()
    ),
    col(
      'grader',
      seed.grades.map(g => g.grader ?? null),
      new Utf8()
    ),
    col(
      'passed',
      seed.grades.map(g => g.passed),
      new Bool()
    ),
    col(
      'score',
      seed.grades.map(g => g.score),
      new Float64()
    ),
    col(
      'explanation',
      seed.grades.map(g => g.explanation ?? null),
      new Utf8()
    ),
    col(
      'traceId',
      seed.grades.map(g => g.traceId ?? null),
      new Utf8()
    ),
    col(
      'spanId',
      seed.grades.map(g => g.spanId ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      seed.grades.map(g => g.observedTimestamp ?? null),
      new Uint64()
    ),
    buildVariantFieldAndData(
      'extras',
      seed.grades.map(g => g.extras ?? null)
    ),
  ])

  const caseHierarchy = computeSeedStepHierarchy(seed.steps)
  const stepsCol = structListFromColumns('steps', seed.steps.length, [
    col(
      'runID',
      seed.steps.map(s => s.runID),
      new Utf8(),
      false
    ),
    col(
      'id',
      seed.steps.map(s => s.id),
      new Utf8(),
      false
    ),
    col(
      'resultID',
      seed.steps.map(s => s.resultID),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      seed.steps.map(s => s.caseID),
      new Utf8(),
      false
    ),
    col(
      'sourceStepID',
      seed.steps.map(s => s.sourceStepID ?? null),
      new Utf8()
    ),
    col(
      'ordinal',
      seed.steps.map(s =>
        s.ordinal !== undefined && s.ordinal !== null ? BigInt(s.ordinal) : null
      ),
      new Uint64()
    ),
    col(
      'parentStepID',
      seed.steps.map(s => s.parentStepID ?? null),
      new Utf8()
    ),
    col(
      'turnStepID',
      seed.steps.map(s => s.turnStepID ?? null),
      new Utf8()
    ),
    col(
      'depth',
      caseHierarchy.map(h => h.depth),
      new Uint32(),
      false
    ),
    col(
      'childCount',
      caseHierarchy.map(h => BigInt(h.childCount)),
      new Int64(),
      false
    ),
    col(
      'kind',
      seed.steps.map(s => s.kind ?? null),
      new Utf8()
    ),
    col(
      'name',
      seed.steps.map(s => s.name ?? null),
      new Utf8()
    ),
    col(
      'status',
      seed.steps.map(s => s.status ?? null),
      new Utf8()
    ),
    col(
      'errorMessage',
      seed.steps.map(s => s.errorMessage ?? null),
      new Utf8()
    ),
    col(
      'hasError',
      seed.steps.map(s => s.hasError),
      new Bool(),
      false
    ),
    col(
      'errorPatternKey',
      seed.steps.map(s => s.errorPatternKey ?? null),
      new Utf8()
    ),
    col(
      'inputPreview',
      seed.steps.map(s => s.inputPreview ?? null),
      new Utf8()
    ),
    col(
      'observedTimestamp',
      seed.steps.map(s => s.observedTimestamp ?? null),
      new Uint64()
    ),
    col(
      'startTime',
      seed.steps.map(s => s.startTime ?? null),
      new Uint64()
    ),
    col(
      'endTime',
      seed.steps.map(s => s.endTime ?? null),
      new Uint64()
    ),
    col(
      'duration',
      seed.steps.map(s => s.duration ?? null),
      new Uint64()
    ),
    col(
      'inputTokens',
      seed.steps.map(s => s.inputTokens ?? null),
      new Uint64()
    ),
    col(
      'outputTokens',
      seed.steps.map(s => s.outputTokens ?? null),
      new Uint64()
    ),
    col(
      'cacheTokens',
      seed.steps.map(s => s.cacheTokens ?? null),
      new Uint64()
    ),
    col(
      'reasoningTokens',
      seed.steps.map(s => s.reasoningTokens ?? null),
      new Uint64()
    ),
    col(
      'totalTokens',
      seed.steps.map(s => s.totalTokens ?? null),
      new Uint64()
    ),
    col(
      'cost',
      seed.steps.map(s => s.cost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      seed.steps.map(s => s.costCurrency ?? null),
      new Utf8()
    ),
    col(
      'traceId',
      seed.steps.map(s => s.traceId ?? null),
      new Utf8()
    ),
    col(
      'spanId',
      seed.steps.map(s => s.spanId ?? null),
      new Utf8()
    ),
    col(
      'toolCallCount',
      seed.steps.map(s => BigInt(s.toolCallCount)),
      new Int64(),
      false
    ),
  ])

  const topCols = [caseCol, runsCol, resultsCol, gradesCol, stepsCol]
  const schema = new Schema(topCols.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: topCols.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}

export function evalStepDetailTable(seed: {
  id: string
  runID: string
  caseID: string
  resultID: string
  sourceStepID?: string | null
  ordinal?: number | null
  parentStepID?: string | null
  turnStepID?: string | null
  depth?: number | null
  childCount?: number | null
  kind?: string | null
  name?: string | null
  status?: string | null
  errorMessage?: string | null
  hasError: boolean
  observedTimestamp?: bigint | null
  startTime?: bigint | null
  endTime?: bigint | null
  duration?: bigint | null
  inputTokens?: bigint | null
  outputTokens?: bigint | null
  cacheTokens?: bigint | null
  reasoningTokens?: bigint | null
  totalTokens?: bigint | null
  cost?: number | null
  costCurrency?: string | null
  traceId?: string | null
  spanId?: string | null
  input?: AttributeFixture | null
  output?: AttributeFixture | null
  extras?: AttributeFixture | null
}): Table {
  const cols = [
    col('id', [seed.id], new Utf8(), false),
    col('runID', [seed.runID], new Utf8(), false),
    col('caseID', [seed.caseID], new Utf8(), false),
    col('resultID', [seed.resultID], new Utf8(), false),
    col('sourceStepID', [seed.sourceStepID ?? null], new Utf8()),
    col(
      'ordinal',
      [
        seed.ordinal !== undefined && seed.ordinal !== null
          ? BigInt(seed.ordinal)
          : null,
      ],
      new Uint64()
    ),
    col('parentStepID', [seed.parentStepID ?? null], new Utf8()),
    col('turnStepID', [seed.turnStepID ?? null], new Utf8()),
    col('depth', [seed.depth ?? 0], new Uint32(), false),
    col('childCount', [BigInt(seed.childCount ?? 0)], new Int64(), false),
    col('kind', [seed.kind ?? null], new Utf8()),
    col('name', [seed.name ?? null], new Utf8()),
    col('status', [seed.status ?? null], new Utf8()),
    col('errorMessage', [seed.errorMessage ?? null], new Utf8()),
    col('hasError', [seed.hasError], new Bool(), false),
    col('observedTimestamp', [seed.observedTimestamp ?? null], new Uint64()),
    col('startTime', [seed.startTime ?? null], new Uint64()),
    col('endTime', [seed.endTime ?? null], new Uint64()),
    col('duration', [seed.duration ?? null], new Uint64()),
    col('inputTokens', [seed.inputTokens ?? null], new Uint64()),
    col('outputTokens', [seed.outputTokens ?? null], new Uint64()),
    col('cacheTokens', [seed.cacheTokens ?? null], new Uint64()),
    col('reasoningTokens', [seed.reasoningTokens ?? null], new Uint64()),
    col('totalTokens', [seed.totalTokens ?? null], new Uint64()),
    col('cost', [seed.cost ?? null], new Float64()),
    col('costCurrency', [seed.costCurrency ?? null], new Utf8()),
    col('traceId', [seed.traceId ?? null], new Utf8()),
    col('spanId', [seed.spanId ?? null], new Utf8()),
    buildVariantFieldAndData('input', [seed.input ?? null]),
    buildVariantFieldAndData('output', [seed.output ?? null]),
    buildVariantFieldAndData('extras', [seed.extras ?? null]),
  ]
  const schema = new Schema(cols.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: cols.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}

export type EvalOverviewSummarySeed = {
  runCount: number
  modelCount?: number
  distinctCaseCount?: number
  totalResultCount?: number
  partialRepeatRunCount?: number
  ungradedResultCount?: number
  errorResultCount?: number
  storedCostRunCount?: number
  computedCostRunCount?: number
  storedDurationRunCount?: number
  computedDurationRunCount?: number
  meanPassAt1?: number | null
  meanPassPowK?: number | null
  meanPassAtK?: number | null
  medianRunCost?: number | null
  costCurrency?: string | null
  medianRunDuration?: bigint | null
}

export type EvalOverviewCaseSeed = {
  canonicalCaseKey: string
  sourceCaseID?: string | null
  caseName?: string | null
  minOrdinal?: number | null
  runCount: number
  evaluatedRunCount?: number
  passedAllRuns?: number
  passedAnyRuns?: number
  failedAllRuns?: number
  errorRuns?: number
  totalTrials?: number
  passedTrials?: number
  failedTrials?: number
  errorTrials?: number
  ungradedTrials?: number
  passAt1?: number | null
  passPowK?: number | null
  passAtK?: number | null
  meanScore?: number | null
  meanCost?: number | null
  costCurrency?: string | null
  meanDuration?: bigint | null
  meanToolCalls?: number | null
}

export type EvalDatasetOverviewSeed = {
  summary: EvalOverviewSummarySeed
  cases: readonly EvalOverviewCaseSeed[]
}

export function evalDatasetOverviewTable(seed: EvalDatasetOverviewSeed): Table {
  const s = seed.summary
  const summaryCol = singleRowStruct('summary', [
    col('runCount', [BigInt(s.runCount)], new Int64(), false),
    col('modelCount', [BigInt(s.modelCount ?? 0)], new Int64(), false),
    col(
      'distinctCaseCount',
      [BigInt(s.distinctCaseCount ?? seed.cases.length)],
      new Int64(),
      false
    ),
    col(
      'totalResultCount',
      [BigInt(s.totalResultCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'partialRepeatRunCount',
      [BigInt(s.partialRepeatRunCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'ungradedResultCount',
      [BigInt(s.ungradedResultCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'errorResultCount',
      [BigInt(s.errorResultCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'storedCostRunCount',
      [BigInt(s.storedCostRunCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'computedCostRunCount',
      [BigInt(s.computedCostRunCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'storedDurationRunCount',
      [BigInt(s.storedDurationRunCount ?? 0)],
      new Int64(),
      false
    ),
    col(
      'computedDurationRunCount',
      [BigInt(s.computedDurationRunCount ?? 0)],
      new Int64(),
      false
    ),
    col('meanPassAt1', [s.meanPassAt1 ?? null], new Float64()),
    col('meanPassPowK', [s.meanPassPowK ?? null], new Float64()),
    col('meanPassAtK', [s.meanPassAtK ?? null], new Float64()),
    col('medianRunCost', [s.medianRunCost ?? null], new Float64()),
    col('costCurrency', [s.costCurrency ?? null], new Utf8()),
    hugeintCol('medianRunDuration', [s.medianRunDuration ?? null]),
  ])

  const cases = seed.cases
  const casesCol = structListFromColumns('cases', cases.length, [
    col(
      'canonicalCaseKey',
      cases.map(c => c.canonicalCaseKey),
      new Utf8(),
      false
    ),
    col(
      'sourceCaseID',
      cases.map(c => c.sourceCaseID ?? null),
      new Utf8()
    ),
    col(
      'caseName',
      cases.map(c => c.caseName ?? null),
      new Utf8()
    ),
    col(
      'minOrdinal',
      cases.map(c =>
        c.minOrdinal !== undefined && c.minOrdinal !== null
          ? BigInt(c.minOrdinal)
          : null
      ),
      new Int64()
    ),
    col(
      'runCount',
      cases.map(c => BigInt(c.runCount)),
      new Int64(),
      false
    ),
    col(
      'evaluatedRunCount',
      cases.map(c => BigInt(c.evaluatedRunCount ?? c.runCount)),
      new Int64(),
      false
    ),
    col(
      'passedAllRuns',
      cases.map(c => BigInt(c.passedAllRuns ?? 0)),
      new Int64(),
      false
    ),
    col(
      'passedAnyRuns',
      cases.map(c => BigInt(c.passedAnyRuns ?? 0)),
      new Int64(),
      false
    ),
    col(
      'failedAllRuns',
      cases.map(c => BigInt(c.failedAllRuns ?? 0)),
      new Int64(),
      false
    ),
    col(
      'errorRuns',
      cases.map(c => BigInt(c.errorRuns ?? 0)),
      new Int64(),
      false
    ),
    col(
      'totalTrials',
      cases.map(c => BigInt(c.totalTrials ?? c.runCount)),
      new Int64(),
      false
    ),
    col(
      'passedTrials',
      cases.map(c => BigInt(c.passedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'failedTrials',
      cases.map(c => BigInt(c.failedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'errorTrials',
      cases.map(c => BigInt(c.errorTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'ungradedTrials',
      cases.map(c => BigInt(c.ungradedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'passAt1',
      cases.map(c => c.passAt1 ?? null),
      new Float64()
    ),
    col(
      'passPowK',
      cases.map(c => c.passPowK ?? null),
      new Float64()
    ),
    col(
      'passAtK',
      cases.map(c => c.passAtK ?? null),
      new Float64()
    ),
    col(
      'meanScore',
      cases.map(c => c.meanScore ?? null),
      new Float64()
    ),
    col(
      'meanCost',
      cases.map(c => c.meanCost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      cases.map(c => c.costCurrency ?? null),
      new Utf8()
    ),
    hugeintCol(
      'meanDuration',
      cases.map(c => c.meanDuration ?? null)
    ),
    col(
      'meanToolCalls',
      cases.map(c => c.meanToolCalls ?? null),
      new Float64()
    ),
  ])

  const schema = new Schema([summaryCol.field, casesCol.field])
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: [summaryCol.data, casesCol.data],
  })
  return new Table(new RecordBatch(schema, batchData))
}

export type EvalDatasetCaseOutcomeSeed = {
  runID: string
  runName: string
  model?: string | null
  agent?: string | null
  promptVariant?: string | null
  caseID: string
  trialCount: number
  passedTrials?: number
  failedTrials?: number
  errorTrials?: number
  ungradedTrials?: number
  passedAll?: boolean
  passedAny?: boolean
  meanScore?: number | null
  cost?: number | null
  costCurrency?: string | null
  duration?: bigint | null
  toolCallCount?: number
  firstErrorMessage?: string | null
}

export type EvalDatasetCaseOutcomesSeed = {
  canonicalCaseKey: string
  sourceCaseID?: string | null
  caseName?: string | null
  inputPreview?: string | null
  metadata?: AttributeFixture | null
  outcomes: readonly EvalDatasetCaseOutcomeSeed[]
}

export function evalDatasetCaseOutcomesTable(
  seed: EvalDatasetCaseOutcomesSeed
): Table {
  const outcomes = seed.outcomes
  const outcomesCol = structListFromColumns('outcomes', outcomes.length, [
    col(
      'runID',
      outcomes.map(o => o.runID),
      new Utf8(),
      false
    ),
    col(
      'runName',
      outcomes.map(o => o.runName),
      new Utf8(),
      false
    ),
    col(
      'model',
      outcomes.map(o => o.model ?? null),
      new Utf8()
    ),
    col(
      'agent',
      outcomes.map(o => o.agent ?? null),
      new Utf8()
    ),
    col(
      'promptVariant',
      outcomes.map(o => o.promptVariant ?? null),
      new Utf8()
    ),
    col(
      'caseID',
      outcomes.map(o => o.caseID),
      new Utf8(),
      false
    ),
    col(
      'trialCount',
      outcomes.map(o => BigInt(o.trialCount)),
      new Int64(),
      false
    ),
    col(
      'passedTrials',
      outcomes.map(o => BigInt(o.passedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'failedTrials',
      outcomes.map(o => BigInt(o.failedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'errorTrials',
      outcomes.map(o => BigInt(o.errorTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'ungradedTrials',
      outcomes.map(o => BigInt(o.ungradedTrials ?? 0)),
      new Int64(),
      false
    ),
    col(
      'passedAll',
      outcomes.map(o => o.passedAll ?? false),
      new Bool(),
      false
    ),
    col(
      'passedAny',
      outcomes.map(o => o.passedAny ?? false),
      new Bool(),
      false
    ),
    col(
      'meanScore',
      outcomes.map(o => o.meanScore ?? null),
      new Float64()
    ),
    col(
      'cost',
      outcomes.map(o => o.cost ?? null),
      new Float64()
    ),
    col(
      'costCurrency',
      outcomes.map(o => o.costCurrency ?? null),
      new Utf8()
    ),
    hugeintCol(
      'duration',
      outcomes.map(o => o.duration ?? null)
    ),
    col(
      'toolCallCount',
      outcomes.map(o => BigInt(o.toolCallCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'firstErrorMessage',
      outcomes.map(o => o.firstErrorMessage ?? null),
      new Utf8()
    ),
  ])

  const cols = [
    col('canonicalCaseKey', [seed.canonicalCaseKey], new Utf8(), false),
    col('sourceCaseID', [seed.sourceCaseID ?? null], new Utf8()),
    col('caseName', [seed.caseName ?? null], new Utf8()),
    col('inputPreview', [seed.inputPreview ?? null], new Utf8()),
    buildVariantFieldAndData('metadata', [seed.metadata ?? null]),
    outcomesCol,
  ]
  const schema = new Schema(cols.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: cols.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}

export type EvalToolErrorFacetSeed = {
  readonly kind: string
  readonly name: string
  readonly rawName?: string | null
  readonly stepCount?: number
  readonly resultCount?: number
  readonly caseCount?: number
  readonly runCount?: number
  readonly tracedStepCount?: number
  readonly sampleTraceId?: string | null
  readonly sampleSpanId?: string | null
}

export type EvalErrorPatternFacetSeed = {
  readonly patternKey: string
  readonly displayPattern: string
  readonly normalizedPattern?: string
  readonly sampleMessage?: string | null
  readonly stepCount?: number
  readonly resultCount?: number
  readonly caseCount?: number
  readonly runCount?: number
  readonly tracedStepCount?: number
  readonly sampleTraceId?: string | null
  readonly sampleSpanId?: string | null
}

export type EvalStepErrorMatchSeed = {
  readonly runID: string
  readonly caseID: string
  readonly compareKey?: string
  readonly resultID: string
  readonly stepKind: string
  readonly stepName: string
  readonly patternKey: string
  readonly hitCount?: number
  readonly firstStepID: string
  readonly firstStepOrder?: number
  readonly firstTraceId?: string | null
  readonly firstSpanId?: string | null
}

export type EvalStepErrorFacetsSeed = {
  readonly totalFailingSteps?: number
  readonly totalAffectedCases?: number
  readonly toolFacets?: readonly EvalToolErrorFacetSeed[]
  readonly errorPatterns?: readonly EvalErrorPatternFacetSeed[]
  readonly matches?: readonly EvalStepErrorMatchSeed[]
}

export function evalStepErrorFacetsTable(
  seed: EvalStepErrorFacetsSeed = {}
): Table {
  const toolFacets = seed.toolFacets ?? []
  const errorPatterns = seed.errorPatterns ?? []
  const matches = seed.matches ?? []
  const defaultFailingSteps = matches.reduce(
    (sum, m) => sum + (m.hitCount ?? 1),
    0
  )
  const defaultAffectedCases = new Set(
    matches.map(m => m.compareKey ?? m.caseID)
  ).size

  const toolsCol = structListFromColumns('toolFacets', toolFacets.length, [
    col(
      'kind',
      toolFacets.map(f => f.kind),
      new Utf8(),
      false
    ),
    col(
      'name',
      toolFacets.map(f => f.name),
      new Utf8(),
      false
    ),
    col(
      'rawName',
      toolFacets.map(f => (f.rawName === undefined ? f.name : f.rawName)),
      new Utf8()
    ),
    col(
      'stepCount',
      toolFacets.map(f => BigInt(f.stepCount ?? 1)),
      new Int64(),
      false
    ),
    col(
      'resultCount',
      toolFacets.map(f => BigInt(f.resultCount ?? 1)),
      new Int64(),
      false
    ),
    col(
      'caseCount',
      toolFacets.map(f => BigInt(f.caseCount ?? 1)),
      new Int64(),
      false
    ),
    col(
      'runCount',
      toolFacets.map(f => BigInt(f.runCount ?? 1)),
      new Int64(),
      false
    ),
    col(
      'tracedStepCount',
      toolFacets.map(f => BigInt(f.tracedStepCount ?? 0)),
      new Int64(),
      false
    ),
    col(
      'sampleTraceId',
      toolFacets.map(f => f.sampleTraceId ?? null),
      new Utf8()
    ),
    col(
      'sampleSpanId',
      toolFacets.map(f => f.sampleSpanId ?? null),
      new Utf8()
    ),
  ])

  const patternsCol = structListFromColumns(
    'errorPatterns',
    errorPatterns.length,
    [
      col(
        'patternKey',
        errorPatterns.map(p => p.patternKey),
        new Utf8(),
        false
      ),
      col(
        'displayPattern',
        errorPatterns.map(p => p.displayPattern),
        new Utf8(),
        false
      ),
      col(
        'normalizedPattern',
        errorPatterns.map(p => p.normalizedPattern ?? p.displayPattern),
        new Utf8(),
        false
      ),
      col(
        'sampleMessage',
        errorPatterns.map(p => p.sampleMessage ?? null),
        new Utf8()
      ),
      col(
        'stepCount',
        errorPatterns.map(p => BigInt(p.stepCount ?? 1)),
        new Int64(),
        false
      ),
      col(
        'resultCount',
        errorPatterns.map(p => BigInt(p.resultCount ?? 1)),
        new Int64(),
        false
      ),
      col(
        'caseCount',
        errorPatterns.map(p => BigInt(p.caseCount ?? 1)),
        new Int64(),
        false
      ),
      col(
        'runCount',
        errorPatterns.map(p => BigInt(p.runCount ?? 1)),
        new Int64(),
        false
      ),
      col(
        'tracedStepCount',
        errorPatterns.map(p => BigInt(p.tracedStepCount ?? 0)),
        new Int64(),
        false
      ),
      col(
        'sampleTraceId',
        errorPatterns.map(p => p.sampleTraceId ?? null),
        new Utf8()
      ),
      col(
        'sampleSpanId',
        errorPatterns.map(p => p.sampleSpanId ?? null),
        new Utf8()
      ),
    ]
  )

  const matchesCol = structListFromColumns('matches', matches.length, [
    col(
      'runID',
      matches.map(m => m.runID),
      new Utf8(),
      false
    ),
    col(
      'caseID',
      matches.map(m => m.caseID),
      new Utf8(),
      false
    ),
    col(
      'compareKey',
      matches.map(m => m.compareKey ?? m.caseID),
      new Utf8(),
      false
    ),
    col(
      'resultID',
      matches.map(m => m.resultID),
      new Utf8(),
      false
    ),
    col(
      'stepKind',
      matches.map(m => m.stepKind),
      new Utf8(),
      false
    ),
    col(
      'stepName',
      matches.map(m => m.stepName),
      new Utf8(),
      false
    ),
    col(
      'patternKey',
      matches.map(m => m.patternKey),
      new Utf8(),
      false
    ),
    col(
      'hitCount',
      matches.map(m => BigInt(m.hitCount ?? 1)),
      new Int64(),
      false
    ),
    col(
      'firstStepID',
      matches.map(m => m.firstStepID),
      new Utf8(),
      false
    ),
    col(
      'firstStepOrder',
      matches.map(m => BigInt(m.firstStepOrder ?? 1)),
      new Int64(),
      false
    ),
    col(
      'firstTraceId',
      matches.map(m => m.firstTraceId ?? null),
      new Utf8()
    ),
    col(
      'firstSpanId',
      matches.map(m => m.firstSpanId ?? null),
      new Utf8()
    ),
  ])

  const cols = [
    col(
      'totalFailingSteps',
      [BigInt(seed.totalFailingSteps ?? defaultFailingSteps)],
      new Int64(),
      false
    ),
    col(
      'totalAffectedCases',
      [BigInt(seed.totalAffectedCases ?? defaultAffectedCases)],
      new Int64(),
      false
    ),
    toolsCol,
    patternsCol,
    matchesCol,
  ]
  const schema = new Schema(cols.map(c => c.field))
  const batchData = makeData({
    type: new Struct(schema.fields),
    length: 1,
    children: cols.map(c => c.data),
  })
  return new Table(new RecordBatch(schema, batchData))
}
