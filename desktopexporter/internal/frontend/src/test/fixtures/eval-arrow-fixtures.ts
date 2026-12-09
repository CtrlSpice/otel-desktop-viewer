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
  observedTimestamp: bigint
  startTime?: bigint | null
  endTime?: bigint | null
  duration?: bigint | null
  inputTokens?: bigint | null
  outputTokens?: bigint | null
  totalTokens?: bigint | null
  totalCost?: number | null
  costCurrency?: string | null
  caseCount: number
  resultCount: number
  repeatCount?: number | null
  passedCount: number
  failedCount: number
  errorCount?: number
  hasPassRule: boolean
  hasError: boolean
  passRate?: number | null
  primaryMetricName?: string | null
  primaryMetricMean?: number | null
  toolCallCount: number
  hasToolError: boolean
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
    new Field('traceID', new Utf8(), true),
    new Field('spanID', new Utf8(), true),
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
  run: EvalSummarySeed & { traceID?: string | null; spanID?: string | null }
  comparableRunIDs: readonly string[]
  graders: readonly string[]
  cases: readonly {
    id: string
    sourceCaseID?: string | null
    ordinal?: number | null
    name?: string | null
    matched?: boolean | null
    hasInput?: boolean
    inputPreview?: string | null
    metadata?: AttributeFixture | null
    hasError: boolean
    toolCallCount: number
    hasToolError: boolean
  }[]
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
    traceID?: string | null
    spanID?: string | null
    stepCount?: number
    toolCallCount: number
    hasToolError: boolean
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
    col('traceID', [seed.run.traceID ?? null], new Utf8()),
    col('spanID', [seed.run.spanID ?? null], new Utf8()),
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
      'traceID',
      seed.results.map(r => r.traceID ?? null),
      new Utf8()
    ),
    col(
      'spanID',
      seed.results.map(r => r.spanID ?? null),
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
    ordinal?: number | null
    name?: string | null
    input?: AttributeFixture | null
    target?: AttributeFixture | null
    metadata?: AttributeFixture | null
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
    traceID?: string | null
    spanID?: string | null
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
    traceID?: string | null
    spanID?: string | null
    output?: AttributeFixture | null
    extras?: AttributeFixture | null
    toolCallCount: number
    hasToolError: boolean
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
    traceID?: string | null
    spanID?: string | null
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
    traceID?: string | null
    spanID?: string | null
    toolCallCount: number
  }[]
}): Table {
  const caseCol = singleRowStruct('case', [
    col('id', [seed.case.id], new Utf8(), false),
    col('sourceCaseID', [seed.case.sourceCaseID ?? null], new Utf8()),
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
      'traceID',
      seed.runs.map(r => r.traceID ?? null),
      new Utf8()
    ),
    col(
      'spanID',
      seed.runs.map(r => r.spanID ?? null),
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
      'traceID',
      seed.results.map(r => r.traceID ?? null),
      new Utf8()
    ),
    col(
      'spanID',
      seed.results.map(r => r.spanID ?? null),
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
      'traceID',
      seed.grades.map(g => g.traceID ?? null),
      new Utf8()
    ),
    col(
      'spanID',
      seed.grades.map(g => g.spanID ?? null),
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
      'traceID',
      seed.steps.map(s => s.traceID ?? null),
      new Utf8()
    ),
    col(
      'spanID',
      seed.steps.map(s => s.spanID ?? null),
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
  traceID?: string | null
  spanID?: string | null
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
    col('traceID', [seed.traceID ?? null], new Utf8()),
    col('spanID', [seed.spanID ?? null], new Utf8()),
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
