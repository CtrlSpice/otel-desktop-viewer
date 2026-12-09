import {
  getOperatorsForFieldType,
  type FieldDefinition,
  type FieldType,
  type ValueOwner,
} from '@/search/model'
import type { AttributeValue } from '@/types/api-types'
import type {
  EvalCase,
  EvalCaseDetail,
  EvalCaseRunInfo,
  EvalGrade,
  EvalPrimaryMetric,
  EvalResult,
  EvalRunDetail,
  EvalRunSummary,
  EvalStep,
  EvalStepDetail,
} from '@/types/eval-types'
import { ArrowCell, ArrowFrame } from './arrow-data'
import {
  boolean,
  listValues,
  nullableInteger,
  nullableText,
  number,
  text,
} from './arrow-record'
import { attributeValue, rowViews } from './arrow-values'
import { cachedView } from './lazy-view'

type EvalDynamicOwner = Extract<
  ValueOwner,
  'experiment' | 'case' | 'result' | 'grade' | 'step'
>

const VALID_EVAL_OWNERS = new Map<string, EvalDynamicOwner>([
  ['experiment', 'experiment'],
  ['case', 'case'],
  ['result', 'result'],
  ['grade', 'grade'],
  ['step', 'step'],
])

const FIELD_TYPES_BY_KIND = new Map<string, FieldType>([
  ['string', 'string'],
  ['int64', 'int64'],
  ['double', 'float64'],
  ['bool', 'boolean'],
  ['bytes', 'bytes'],
  ['empty', 'empty'],
  ['array', 'array'],
  ['map', 'map'],
])

function nullableNumber(cell: ArrowCell): number | null {
  if (cell.isNull) return null
  const value = cell.number()
  return Number.isFinite(value) ? value : null
}

function nullableBool(cell: ArrowCell): boolean | null {
  return cell.isNull ? null : cell.boolean()
}

function optionalVariant(cell: ArrowCell): AttributeValue | null {
  if (cell.isNull) return null
  const decoded = attributeValue(cell)
  return decoded.kind === 'empty' ? null : decoded
}

function textList(cell: ArrowCell): string[] {
  if (cell.isNull) return []
  return listValues(cell, text)
}

function listFrame(cell: ArrowCell): ArrowFrame | null {
  if (cell.isNull) return null
  return new ArrowFrame(cell.list())
}

function pathSegments(cell: ArrowCell): (string | number)[] {
  return listValues(cell, part => {
    const fields = part.struct()
    const key = fields.cell('key', 0)
    return key.isNull ? fields.cell('index', 0).number() : key.text()
  })
}

function appendToMapList<V>(map: Map<string, V[]>, key: string, item: V): void {
  const existing = map.get(key)
  if (existing) {
    existing.push(item)
  } else {
    map.set(key, [item])
  }
}

function readPrimaryMetric(
  frame: ArrowFrame,
  row: number
): EvalPrimaryMetric | null {
  const name = nullableText(frame.cell('primaryMetricName', row))
  if (name === null) return null
  return {
    name,
    meanScore: nullableNumber(frame.cell('primaryMetricMean', row)),
  }
}

function readGrade(
  frame: ArrowFrame,
  row: number,
  includeFull: boolean
): EvalGrade {
  return cachedView({
    get id() {
      return text(frame.cell('id', row))
    },
    get sourceGradeID() {
      return nullableText(frame.cell('sourceGradeID', row))
    },
    get name() {
      return text(frame.cell('name', row))
    },
    get rawName() {
      return nullableText(frame.cell('rawName', row))
    },
    get grader() {
      return nullableText(frame.cell('grader', row))
    },
    get passed() {
      return nullableBool(frame.cell('passed', row))
    },
    get score() {
      return nullableNumber(frame.cell('score', row))
    },
    get explanation() {
      return includeFull ? nullableText(frame.cell('explanation', row)) : null
    },
    get traceID() {
      return includeFull ? nullableText(frame.cell('traceID', row)) : null
    },
    get spanID() {
      return includeFull ? nullableText(frame.cell('spanID', row)) : null
    },
    get observedTimestamp() {
      return includeFull
        ? nullableInteger(frame.cell('observedTimestamp', row))
        : null
    },
    get extras() {
      return includeFull ? optionalVariant(frame.cell('extras', row)) : null
    },
  })
}

function readStep(
  frame: ArrowFrame,
  row: number,
  detailLevel: 'view' | 'case' | 'full'
): EvalStep {
  const hasTimestamps = detailLevel === 'case' || detailLevel === 'full'
  const hasPayloads = detailLevel === 'full'
  return cachedView({
    get id() {
      return text(frame.cell('id', row))
    },
    get sourceStepID() {
      return hasTimestamps
        ? nullableText(frame.cell('sourceStepID', row))
        : null
    },
    get ordinal() {
      return nullableNumber(frame.cell('ordinal', row))
    },
    get parentStepID() {
      return frame.has('parentStepID')
        ? nullableText(frame.cell('parentStepID', row))
        : null
    },
    get depth() {
      return frame.has('depth')
        ? (nullableNumber(frame.cell('depth', row)) ?? 0)
        : 0
    },
    get childCount() {
      return frame.has('childCount')
        ? (nullableNumber(frame.cell('childCount', row)) ?? 0)
        : 0
    },
    get kind() {
      return nullableText(frame.cell('kind', row))
    },
    get name() {
      return nullableText(frame.cell('name', row))
    },
    get status() {
      return nullableText(frame.cell('status', row))
    },
    get errorMessage() {
      return hasTimestamps
        ? nullableText(frame.cell('errorMessage', row))
        : null
    },
    get hasError() {
      return boolean(frame.cell('hasError', row))
    },
    get input() {
      return hasPayloads ? optionalVariant(frame.cell('input', row)) : null
    },
    get output() {
      return hasPayloads ? optionalVariant(frame.cell('output', row)) : null
    },
    get observedTimestamp() {
      return hasTimestamps
        ? nullableInteger(frame.cell('observedTimestamp', row))
        : null
    },
    get startTime() {
      return hasTimestamps
        ? nullableInteger(frame.cell('startTime', row))
        : null
    },
    get endTime() {
      return hasTimestamps ? nullableInteger(frame.cell('endTime', row)) : null
    },
    get duration() {
      return nullableInteger(frame.cell('duration', row))
    },
    get inputTokens() {
      return hasTimestamps
        ? nullableInteger(frame.cell('inputTokens', row))
        : null
    },
    get outputTokens() {
      return hasTimestamps
        ? nullableInteger(frame.cell('outputTokens', row))
        : null
    },
    get cacheTokens() {
      return hasTimestamps
        ? nullableInteger(frame.cell('cacheTokens', row))
        : null
    },
    get reasoningTokens() {
      return hasTimestamps
        ? nullableInteger(frame.cell('reasoningTokens', row))
        : null
    },
    get totalTokens() {
      return nullableInteger(frame.cell('totalTokens', row))
    },
    get cost() {
      return nullableNumber(frame.cell('cost', row))
    },
    get costCurrency() {
      return nullableText(frame.cell('costCurrency', row))
    },
    get traceID() {
      return hasTimestamps ? nullableText(frame.cell('traceID', row)) : null
    },
    get spanID() {
      return hasTimestamps ? nullableText(frame.cell('spanID', row)) : null
    },
    get extras() {
      return hasPayloads ? optionalVariant(frame.cell('extras', row)) : null
    },
    get payloadsLoaded() {
      return hasPayloads
    },
  })
}

function readResult(
  frame: ArrowFrame,
  row: number,
  grades: readonly EvalGrade[],
  steps: readonly EvalStep[],
  includePayloads: boolean,
  stepCount?: number
): EvalResult {
  return cachedView({
    get id() {
      return text(frame.cell('id', row))
    },
    get caseID() {
      return text(frame.cell('caseID', row))
    },
    get sourceResultID() {
      return nullableText(frame.cell('sourceResultID', row))
    },
    get repeatIndex() {
      return nullableNumber(frame.cell('repeatIndex', row))
    },
    get ordinal() {
      return nullableNumber(frame.cell('ordinal', row))
    },
    get status() {
      return nullableText(frame.cell('status', row))
    },
    get errorMessage() {
      return nullableText(frame.cell('errorMessage', row))
    },
    get hasError() {
      return boolean(frame.cell('hasError', row))
    },
    get output() {
      return includePayloads ? optionalVariant(frame.cell('output', row)) : null
    },
    get observedTimestamp() {
      return nullableInteger(frame.cell('observedTimestamp', row))
    },
    get startTime() {
      return nullableInteger(frame.cell('startTime', row))
    },
    get endTime() {
      return nullableInteger(frame.cell('endTime', row))
    },
    get duration() {
      return nullableInteger(frame.cell('duration', row))
    },
    get inputTokens() {
      return nullableInteger(frame.cell('inputTokens', row))
    },
    get outputTokens() {
      return nullableInteger(frame.cell('outputTokens', row))
    },
    get cacheTokens() {
      return nullableInteger(frame.cell('cacheTokens', row))
    },
    get reasoningTokens() {
      return nullableInteger(frame.cell('reasoningTokens', row))
    },
    get totalTokens() {
      return nullableInteger(frame.cell('totalTokens', row))
    },
    get cost() {
      return nullableNumber(frame.cell('cost', row))
    },
    get costCurrency() {
      return nullableText(frame.cell('costCurrency', row))
    },
    get traceID() {
      return nullableText(frame.cell('traceID', row))
    },
    get spanID() {
      return nullableText(frame.cell('spanID', row))
    },
    get extras() {
      return includePayloads ? optionalVariant(frame.cell('extras', row)) : null
    },
    get toolCallCount() {
      return number(frame.cell('toolCallCount', row))
    },
    get hasToolError() {
      return boolean(frame.cell('hasToolError', row))
    },
    stepCount: stepCount ?? steps.length,
    grades,
    steps,
  })
}

export async function evalAttributeDefinitions(
  frame: ArrowFrame
): Promise<FieldDefinition[]> {
  const fields: FieldDefinition[] = []
  for (let row = 0; row < frame.length; row++) {
    if (row > 0 && row % 256 === 0) {
      await (globalThis.scheduler?.yield?.() ??
        new Promise<void>(resolve => setTimeout(resolve, 0)))
    }
    const owner = VALID_EVAL_OWNERS.get(text(frame.cell('owner', row)))
    const fieldType = FIELD_TYPES_BY_KIND.get(text(frame.cell('type', row)))
    if (!owner || !fieldType) continue
    const segments = pathSegments(frame.cell('path', row))
    const displayPath = segments.length > 1 ? segments.slice(1) : segments
    const name =
      displayPath.length === 1
        ? String(displayPath[0])
        : displayPath.length > 1
          ? JSON.stringify(displayPath)
          : text(frame.cell('name', row))
    fields.push({
      name,
      owner,
      path: segments,
      type: fieldType,
      operators: getOperatorsForFieldType(fieldType),
    })
  }
  return fields
}

export function evalRunSummary(frame: ArrowFrame, row: number): EvalRunSummary {
  return cachedView({
    get id() {
      return text(frame.cell('id', row))
    },
    get dataset() {
      return text(frame.cell('evaluation', row))
    },
    get name() {
      return text(frame.cell('name', row))
    },
    get source() {
      return text(frame.cell('source', row))
    },
    get sourceEvalID() {
      return nullableText(frame.cell('sourceEvalID', row))
    },
    get sourcePath() {
      return nullableText(frame.cell('sourcePath', row))
    },
    get model() {
      return nullableText(frame.cell('model', row))
    },
    get agent() {
      return nullableText(frame.cell('agent', row))
    },
    get promptVariant() {
      return nullableText(frame.cell('promptVariant', row))
    },
    get observedTimestamp() {
      return frame.cell('observedTimestamp', row).integer()
    },
    get startTime() {
      return nullableInteger(frame.cell('startTime', row))
    },
    get endTime() {
      return nullableInteger(frame.cell('endTime', row))
    },
    get duration() {
      return nullableInteger(frame.cell('duration', row))
    },
    get inputTokens() {
      return nullableInteger(frame.cell('inputTokens', row))
    },
    get outputTokens() {
      return nullableInteger(frame.cell('outputTokens', row))
    },
    get totalTokens() {
      return nullableInteger(frame.cell('totalTokens', row))
    },
    get cost() {
      return nullableNumber(frame.cell('totalCost', row))
    },
    get costCurrency() {
      return nullableText(frame.cell('costCurrency', row))
    },
    get summaryGrades() {
      const grades = listFrame(frame.cell('summaryGrades', row))
      return grades
        ? rowViews(grades, (gFrame, idx) => readGrade(gFrame, idx, true))
        : []
    },
    get caseCount() {
      return number(frame.cell('caseCount', row))
    },
    get resultCount() {
      return number(frame.cell('resultCount', row))
    },
    get repeatCount() {
      return nullableNumber(frame.cell('repeatCount', row))
    },
    get passedCount() {
      return number(frame.cell('passedCount', row))
    },
    get failedCount() {
      return number(frame.cell('failedCount', row))
    },
    get errorCount() {
      return number(frame.cell('errorCount', row))
    },
    get hasPassRule() {
      return boolean(frame.cell('hasPassRule', row))
    },
    get hasError() {
      return boolean(frame.cell('hasError', row))
    },
    get passRate() {
      return nullableNumber(frame.cell('passRate', row))
    },
    get toolCallCount() {
      return number(frame.cell('toolCallCount', row))
    },
    get hasToolError() {
      return boolean(frame.cell('hasToolError', row))
    },
    get primaryMetric() {
      return readPrimaryMetric(frame, row)
    },
  })
}

export function evalRunSummaries(frame: ArrowFrame): EvalRunSummary[] {
  return rowViews(frame, evalRunSummary)
}

export function evalRunView(frame: ArrowFrame): EvalRunDetail {
  if (frame.length === 0) {
    throw new Error('The viewer returned an empty evaluation run view')
  }
  const runFrame = frame.cell('run', 0).struct()
  const summary = evalRunSummary(runFrame, 0)

  const gradesByResult = new Map<string, EvalGrade[]>()
  const gradesFrame = listFrame(frame.cell('grades', 0))
  if (gradesFrame) {
    for (let row = 0; row < gradesFrame.length; row++) {
      const resultID = text(gradesFrame.cell('resultID', row))
      appendToMapList(
        gradesByResult,
        resultID,
        readGrade(gradesFrame, row, false)
      )
    }
  }

  const stepsByResult = new Map<string, EvalStep[]>()
  const stepsFrame = listFrame(frame.cell('steps', 0))
  if (stepsFrame) {
    for (let row = 0; row < stepsFrame.length; row++) {
      const resultID = text(stepsFrame.cell('resultID', row))
      appendToMapList(
        stepsByResult,
        resultID,
        readStep(stepsFrame, row, 'view')
      )
    }
  }

  const resultsByCase = new Map<string, EvalResult[]>()
  const resultsFrame = listFrame(frame.cell('results', 0))
  if (resultsFrame) {
    for (let row = 0; row < resultsFrame.length; row++) {
      const resultID = text(resultsFrame.cell('id', row))
      const caseID = text(resultsFrame.cell('caseID', row))
      appendToMapList(
        resultsByCase,
        caseID,
        readResult(
          resultsFrame,
          row,
          gradesByResult.get(resultID) ?? [],
          stepsByResult.get(resultID) ?? [],
          false,
          number(resultsFrame.cell('stepCount', row))
        )
      )
    }
  }

  const casesFrame = listFrame(frame.cell('cases', 0))
  const cases: EvalCase[] = casesFrame
    ? rowViews(casesFrame, (cFrame, row) => {
        const caseID = text(cFrame.cell('id', row))
        return {
          id: caseID,
          sourceCaseID: nullableText(cFrame.cell('sourceCaseID', row)),
          ordinal: nullableNumber(cFrame.cell('ordinal', row)),
          name: nullableText(cFrame.cell('name', row)),
          hasInput: boolean(cFrame.cell('hasInput', row)),
          inputPreview: nullableText(cFrame.cell('inputPreview', row)),
          matched: cFrame.has('matched')
            ? (() => {
                const cell = cFrame.cell('matched', row)
                return cell.isNull ? true : cell.boolean()
              })()
            : true,
          input: null,
          target: null,
          metadata: optionalVariant(cFrame.cell('metadata', row)),
          hasError: boolean(cFrame.cell('hasError', row)),
          toolCallCount: number(cFrame.cell('toolCallCount', row)),
          hasToolError: boolean(cFrame.cell('hasToolError', row)),
          results: resultsByCase.get(caseID) ?? [],
        }
      })
    : []

  return {
    id: summary.id,
    dataset: summary.dataset,
    name: summary.name,
    source: summary.source,
    sourceEvalID: summary.sourceEvalID,
    sourcePath: summary.sourcePath,
    model: summary.model,
    agent: summary.agent,
    promptVariant: summary.promptVariant,
    observedTimestamp: summary.observedTimestamp,
    startTime: summary.startTime,
    endTime: summary.endTime,
    duration: summary.duration,
    inputTokens: summary.inputTokens,
    outputTokens: summary.outputTokens,
    totalTokens: summary.totalTokens,
    cost: summary.cost,
    costCurrency: summary.costCurrency,
    summaryGrades: summary.summaryGrades,
    caseCount: summary.caseCount,
    resultCount: summary.resultCount,
    repeatCount: summary.repeatCount,
    passedCount: summary.passedCount,
    failedCount: summary.failedCount,
    errorCount: summary.errorCount,
    hasPassRule: summary.hasPassRule,
    hasError: summary.hasError,
    passRate: summary.passRate,
    toolCallCount: summary.toolCallCount,
    hasToolError: summary.hasToolError,
    primaryMetric: summary.primaryMetric,
    traceID: nullableText(runFrame.cell('traceID', 0)),
    spanID: nullableText(runFrame.cell('spanID', 0)),
    config: null,
    metadata: null,
    graders: textList(frame.cell('graders', 0)),
    comparableRunIDs: textList(frame.cell('comparableRunIDs', 0)),
    cases,
  }
}

export function evalCaseDetail(frame: ArrowFrame): EvalCaseDetail {
  if (frame.length === 0) {
    throw new Error('The viewer returned an empty evaluation case payload')
  }
  const caseFrame = frame.cell('case', 0).struct()
  const caseID = text(caseFrame.cell('id', 0))
  const sourceCaseID = nullableText(caseFrame.cell('sourceCaseID', 0))
  const ordinal = nullableNumber(caseFrame.cell('ordinal', 0))
  const name = nullableText(caseFrame.cell('name', 0))
  const input = optionalVariant(caseFrame.cell('input', 0))
  const target = optionalVariant(caseFrame.cell('target', 0))
  const metadata = optionalVariant(caseFrame.cell('metadata', 0))

  const runsFrame = listFrame(frame.cell('runs', 0))
  const runs: EvalCaseRunInfo[] = runsFrame
    ? rowViews(runsFrame, (rFrame, row) => ({
        runID: text(rFrame.cell('runID', row)),
        dataset: text(rFrame.cell('evaluation', row)),
        name: text(rFrame.cell('name', row)),
        source: text(rFrame.cell('source', row)),
        sourceEvalID: nullableText(rFrame.cell('sourceEvalID', row)),
        sourcePath: nullableText(rFrame.cell('sourcePath', row)),
        model: nullableText(rFrame.cell('model', row)),
        agent: nullableText(rFrame.cell('agent', row)),
        promptVariant: nullableText(rFrame.cell('promptVariant', row)),
        observedTimestamp: rFrame.cell('observedTimestamp', row).integer(),
        startTime: nullableInteger(rFrame.cell('startTime', row)),
        endTime: nullableInteger(rFrame.cell('endTime', row)),
        duration: nullableInteger(rFrame.cell('duration', row)),
        costCurrency: nullableText(rFrame.cell('costCurrency', row)),
        traceID: nullableText(rFrame.cell('traceID', row)),
        spanID: nullableText(rFrame.cell('spanID', row)),
        config: optionalVariant(rFrame.cell('config', row)),
        metadata: optionalVariant(rFrame.cell('metadata', row)),
        caseFound: boolean(rFrame.cell('caseFound', row)),
        caseID: rFrame.has('caseID')
          ? nullableText(rFrame.cell('caseID', row))
          : null,
        caseOrdinal: nullableNumber(rFrame.cell('caseOrdinal', row)),
        caseName: nullableText(rFrame.cell('caseName', row)),
        hasError: boolean(rFrame.cell('hasError', row)),
        toolCallCount: number(rFrame.cell('toolCallCount', row)),
        hasToolError: boolean(rFrame.cell('hasToolError', row)),
      }))
    : []

  const gradesByRunResult = new Map<string, EvalGrade[]>()
  const gradesFrame = listFrame(frame.cell('grades', 0))
  if (gradesFrame) {
    for (let row = 0; row < gradesFrame.length; row++) {
      const runID = text(gradesFrame.cell('runID', row))
      const resultID = text(gradesFrame.cell('resultID', row))
      appendToMapList(
        gradesByRunResult,
        `${runID}\0${resultID}`,
        readGrade(gradesFrame, row, true)
      )
    }
  }

  const stepsByRunResult = new Map<string, EvalStep[]>()
  const stepsFrame = listFrame(frame.cell('steps', 0))
  if (stepsFrame) {
    for (let row = 0; row < stepsFrame.length; row++) {
      const runID = text(stepsFrame.cell('runID', row))
      const resultID = text(stepsFrame.cell('resultID', row))
      appendToMapList(
        stepsByRunResult,
        `${runID}\0${resultID}`,
        readStep(stepsFrame, row, 'case')
      )
    }
  }

  const resultsByRun = new Map<string, EvalResult[]>()
  const resultsFrame = listFrame(frame.cell('results', 0))
  if (resultsFrame) {
    for (let row = 0; row < resultsFrame.length; row++) {
      const runID = text(resultsFrame.cell('runID', row))
      const resultID = text(resultsFrame.cell('id', row))
      const key = `${runID}\0${resultID}`
      appendToMapList(
        resultsByRun,
        runID,
        readResult(
          resultsFrame,
          row,
          gradesByRunResult.get(key) ?? [],
          stepsByRunResult.get(key) ?? [],
          true
        )
      )
    }
  }

  const casesByRunID = new Map<string, EvalCase>()
  for (const runInfo of runs) {
    if (!runInfo.caseFound) continue
    const runResults = resultsByRun.get(runInfo.runID) ?? []
    casesByRunID.set(runInfo.runID, {
      id: runInfo.caseID ?? runResults[0]?.caseID ?? caseID,
      sourceCaseID,
      ordinal: runInfo.caseOrdinal ?? ordinal,
      name: runInfo.caseName ?? name,
      hasInput: input !== null,
      inputPreview: null,
      input,
      target,
      metadata,
      hasError: runInfo.hasError,
      toolCallCount: runInfo.toolCallCount,
      hasToolError: runInfo.hasToolError,
      results: runResults,
    })
  }

  return {
    caseID,
    sourceCaseID,
    ordinal,
    name,
    input,
    target,
    metadata,
    runs,
    casesByRunID,
  }
}

export function evalStepDetail(frame: ArrowFrame): EvalStepDetail {
  if (frame.length === 0) {
    throw new Error('The viewer returned an empty evaluation step payload')
  }
  return {
    runID: text(frame.cell('runID', 0)),
    caseID: text(frame.cell('caseID', 0)),
    resultID: text(frame.cell('resultID', 0)),
    step: readStep(frame, 0, 'full'),
  }
}
