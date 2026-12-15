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
  EvalDatasetCaseOutcome,
  EvalDatasetCaseOutcomes,
  EvalDatasetOverview,
  EvalErrorPatternFacet,
  EvalGrade,
  EvalMetricSource,
  EvalOverviewCase,
  EvalOverviewSummary,
  EvalPrimaryMetric,
  EvalRepeatScope,
  EvalResult,
  EvalRunDetail,
  EvalRunSummary,
  EvalStep,
  EvalStepDetail,
  EvalStepErrorFacets,
  EvalStepErrorMatch,
  EvalStoredFacet,
  EvalTagFacet,
  EvalToolErrorFacet,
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

const VALID_METRIC_SOURCES = new Map<string, EvalMetricSource>([
  ['stored', 'stored'],
  ['computed', 'computed'],
  ['none', 'none'],
])

const VALID_REPEAT_SCOPES = new Map<string, EvalRepeatScope>([
  ['summary', 'summary'],
  ['single', 'single'],
  ['uniform', 'uniform'],
  ['partial', 'partial'],
  ['none', 'none'],
])

function readMetricSource(cell: ArrowCell): EvalMetricSource {
  const value = nullableText(cell)
  return (value ? VALID_METRIC_SOURCES.get(value) : undefined) ?? 'none'
}

function readRepeatScope(cell: ArrowCell): EvalRepeatScope {
  const value = nullableText(cell)
  return (value ? VALID_REPEAT_SCOPES.get(value) : undefined) ?? 'none'
}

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

function readTagFacets(cell: ArrowCell): EvalTagFacet[] {
  if (cell.isNull) return []
  const frame = listFrame(cell)
  if (!frame) return []
  return rowViews(frame, (itemFrame, row) => ({
    tag: text(itemFrame.cell('tag', row)),
    count: number(itemFrame.cell('count', row)),
  }))
}

function readStoredFacets(cell: ArrowCell): EvalStoredFacet[] {
  if (cell.isNull) return []
  const frame = listFrame(cell)
  if (!frame) return []
  return rowViews(frame, (itemFrame, row) => ({
    key: text(itemFrame.cell('key', row)),
    value: text(itemFrame.cell('value', row)),
    count: number(itemFrame.cell('count', row)),
  }))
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
    get traceId() {
      return includeFull ? nullableText(frame.cell('traceId', row)) : null
    },
    get spanId() {
      return includeFull ? nullableText(frame.cell('spanId', row)) : null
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
    get turnStepID() {
      return frame.has('turnStepID')
        ? nullableText(frame.cell('turnStepID', row))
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
    get errorPatternKey() {
      return frame.has('errorPatternKey')
        ? nullableText(frame.cell('errorPatternKey', row))
        : null
    },
    get inputPreview() {
      return frame.has('inputPreview')
        ? nullableText(frame.cell('inputPreview', row))
        : null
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
    get traceId() {
      return hasTimestamps ? nullableText(frame.cell('traceId', row)) : null
    },
    get spanId() {
      return hasTimestamps ? nullableText(frame.cell('spanId', row)) : null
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
    get traceId() {
      return nullableText(frame.cell('traceId', row))
    },
    get spanId() {
      return nullableText(frame.cell('spanId', row))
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
    get turnCount() {
      return frame.has('turnCount')
        ? (nullableNumber(frame.cell('turnCount', row)) ?? 0)
        : undefined
    },
    get turnMask() {
      return frame.has('turnMask')
        ? (nullableText(frame.cell('turnMask', row)) ?? '')
        : undefined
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
    get reasoningEffort() {
      return frame.has('reasoningEffort')
        ? nullableText(frame.cell('reasoningEffort', row))
        : null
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
    get storedDuration() {
      return frame.has('storedDuration')
        ? nullableInteger(frame.cell('storedDuration', row))
        : undefined
    },
    get computedDuration() {
      return frame.has('computedDuration')
        ? nullableInteger(frame.cell('computedDuration', row))
        : undefined
    },
    get durationSource() {
      return frame.has('durationSource')
        ? readMetricSource(frame.cell('durationSource', row))
        : undefined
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
    get storedCost() {
      return frame.has('storedCost')
        ? nullableNumber(frame.cell('storedCost', row))
        : undefined
    },
    get computedCost() {
      return frame.has('computedCost')
        ? nullableNumber(frame.cell('computedCost', row))
        : undefined
    },
    get costSource() {
      return frame.has('costSource')
        ? readMetricSource(frame.cell('costSource', row))
        : undefined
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
    get minRepeats() {
      return frame.has('minRepeats')
        ? nullableNumber(frame.cell('minRepeats', row))
        : undefined
    },
    get maxRepeats() {
      return frame.has('maxRepeats')
        ? nullableNumber(frame.cell('maxRepeats', row))
        : undefined
    },
    get repeatScope() {
      return frame.has('repeatScope')
        ? readRepeatScope(frame.cell('repeatScope', row))
        : undefined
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
    get gradedCaseCount() {
      return frame.has('gradedCaseCount')
        ? number(frame.cell('gradedCaseCount', row))
        : undefined
    },
    get ungradedCaseCount() {
      return frame.has('ungradedCaseCount')
        ? number(frame.cell('ungradedCaseCount', row))
        : undefined
    },
    get unrunCaseCount() {
      return frame.has('unrunCaseCount')
        ? number(frame.cell('unrunCaseCount', row))
        : undefined
    },
    get gradedResultCount() {
      return frame.has('gradedResultCount')
        ? number(frame.cell('gradedResultCount', row))
        : undefined
    },
    get ungradedResultCount() {
      return frame.has('ungradedResultCount')
        ? number(frame.cell('ungradedResultCount', row))
        : undefined
    },
    get errorResultCount() {
      return frame.has('errorResultCount')
        ? number(frame.cell('errorResultCount', row))
        : undefined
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
    get passAt1() {
      return frame.has('passAt1')
        ? nullableNumber(frame.cell('passAt1', row))
        : undefined
    },
    get passPowK() {
      return frame.has('passPowK')
        ? nullableNumber(frame.cell('passPowK', row))
        : undefined
    },
    get passAtK() {
      return frame.has('passAtK')
        ? nullableNumber(frame.cell('passAtK', row))
        : undefined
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
    get localTags() {
      return frame.has('localTags')
        ? textList(frame.cell('localTags', row))
        : []
    },
    get localNote() {
      return frame.has('localNote')
        ? nullableText(frame.cell('localNote', row))
        : null
    },
    get taggedCaseCount() {
      return frame.has('taggedCaseCount')
        ? number(frame.cell('taggedCaseCount', row))
        : 0
    },
    get availableLocalTags() {
      return frame.has('availableLocalTags')
        ? readTagFacets(frame.cell('availableLocalTags', row))
        : []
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
          compareKey: cFrame.has('compareKey')
            ? text(cFrame.cell('compareKey', row))
            : undefined,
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
          localTags: cFrame.has('localTags')
            ? textList(cFrame.cell('localTags', row))
            : [],
          localNote: cFrame.has('localNote')
            ? nullableText(cFrame.cell('localNote', row))
            : null,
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
    reasoningEffort: summary.reasoningEffort,
    observedTimestamp: summary.observedTimestamp,
    startTime: summary.startTime,
    endTime: summary.endTime,
    duration: summary.duration,
    storedDuration: summary.storedDuration,
    computedDuration: summary.computedDuration,
    durationSource: summary.durationSource,
    inputTokens: summary.inputTokens,
    outputTokens: summary.outputTokens,
    totalTokens: summary.totalTokens,
    cost: summary.cost,
    storedCost: summary.storedCost,
    computedCost: summary.computedCost,
    costSource: summary.costSource,
    costCurrency: summary.costCurrency,
    summaryGrades: summary.summaryGrades,
    caseCount: summary.caseCount,
    resultCount: summary.resultCount,
    repeatCount: summary.repeatCount,
    minRepeats: summary.minRepeats,
    maxRepeats: summary.maxRepeats,
    repeatScope: summary.repeatScope,
    passedCount: summary.passedCount,
    failedCount: summary.failedCount,
    errorCount: summary.errorCount,
    gradedCaseCount: summary.gradedCaseCount,
    ungradedCaseCount: summary.ungradedCaseCount,
    unrunCaseCount: summary.unrunCaseCount,
    gradedResultCount: summary.gradedResultCount,
    ungradedResultCount: summary.ungradedResultCount,
    errorResultCount: summary.errorResultCount,
    hasPassRule: summary.hasPassRule,
    hasError: summary.hasError,
    passRate: summary.passRate,
    passAt1: summary.passAt1,
    passPowK: summary.passPowK,
    passAtK: summary.passAtK,
    toolCallCount: summary.toolCallCount,
    hasToolError: summary.hasToolError,
    primaryMetric: summary.primaryMetric,
    localTags: summary.localTags,
    localNote: summary.localNote,
    taggedCaseCount: summary.taggedCaseCount,
    availableLocalTags: summary.availableLocalTags,
    traceId: nullableText(runFrame.cell('traceId', 0)),
    spanId: nullableText(runFrame.cell('spanId', 0)),
    config: null,
    metadata: null,
    graders: textList(frame.cell('graders', 0)),
    comparableRunIDs: textList(frame.cell('comparableRunIDs', 0)),
    storedFacets: frame.has('storedFacets')
      ? readStoredFacets(frame.cell('storedFacets', 0))
      : [],
    localTagFacets: frame.has('localTagFacets')
      ? readTagFacets(frame.cell('localTagFacets', 0))
      : [],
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
  const compareKey = caseFrame.has('compareKey')
    ? text(caseFrame.cell('compareKey', 0))
    : undefined
  const ordinal = nullableNumber(caseFrame.cell('ordinal', 0))
  const name = nullableText(caseFrame.cell('name', 0))
  const input = optionalVariant(caseFrame.cell('input', 0))
  const target = optionalVariant(caseFrame.cell('target', 0))
  const metadata = optionalVariant(caseFrame.cell('metadata', 0))
  const localTags = caseFrame.has('localTags')
    ? textList(caseFrame.cell('localTags', 0))
    : []
  const localNote = caseFrame.has('localNote')
    ? nullableText(caseFrame.cell('localNote', 0))
    : null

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
        traceId: nullableText(rFrame.cell('traceId', row)),
        spanId: nullableText(rFrame.cell('spanId', row)),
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
      compareKey,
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
      localTags,
      localNote,
      results: runResults,
    })
  }

  return {
    caseID,
    sourceCaseID,
    compareKey,
    ordinal,
    name,
    input,
    target,
    metadata,
    localTags,
    localNote,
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

function readOverviewSummary(sFrame: ArrowFrame): EvalOverviewSummary {
  return cachedView({
    get runCount() {
      return number(sFrame.cell('runCount', 0))
    },
    get modelCount() {
      return number(sFrame.cell('modelCount', 0))
    },
    get distinctCaseCount() {
      return number(sFrame.cell('distinctCaseCount', 0))
    },
    get totalResultCount() {
      return number(sFrame.cell('totalResultCount', 0))
    },
    get partialRepeatRunCount() {
      return number(sFrame.cell('partialRepeatRunCount', 0))
    },
    get ungradedResultCount() {
      return number(sFrame.cell('ungradedResultCount', 0))
    },
    get errorResultCount() {
      return number(sFrame.cell('errorResultCount', 0))
    },
    get storedCostRunCount() {
      return number(sFrame.cell('storedCostRunCount', 0))
    },
    get computedCostRunCount() {
      return number(sFrame.cell('computedCostRunCount', 0))
    },
    get storedDurationRunCount() {
      return number(sFrame.cell('storedDurationRunCount', 0))
    },
    get computedDurationRunCount() {
      return number(sFrame.cell('computedDurationRunCount', 0))
    },
    get meanPassAt1() {
      return nullableNumber(sFrame.cell('meanPassAt1', 0))
    },
    get meanPassPowK() {
      return nullableNumber(sFrame.cell('meanPassPowK', 0))
    },
    get meanPassAtK() {
      return nullableNumber(sFrame.cell('meanPassAtK', 0))
    },
    get medianRunCost() {
      return nullableNumber(sFrame.cell('medianRunCost', 0))
    },
    get costCurrency() {
      return nullableText(sFrame.cell('costCurrency', 0))
    },
    get medianRunDuration() {
      return nullableInteger(sFrame.cell('medianRunDuration', 0))
    },
  })
}

function readOverviewCase(cFrame: ArrowFrame, row: number): EvalOverviewCase {
  return cachedView({
    get canonicalCaseKey() {
      return text(cFrame.cell('canonicalCaseKey', row))
    },
    get sourceCaseID() {
      return nullableText(cFrame.cell('sourceCaseID', row))
    },
    get caseName() {
      return nullableText(cFrame.cell('caseName', row))
    },
    get minOrdinal() {
      return nullableNumber(cFrame.cell('minOrdinal', row))
    },
    get runCount() {
      return number(cFrame.cell('runCount', row))
    },
    get evaluatedRunCount() {
      return number(cFrame.cell('evaluatedRunCount', row))
    },
    get passedAllRuns() {
      return number(cFrame.cell('passedAllRuns', row))
    },
    get passedAnyRuns() {
      return number(cFrame.cell('passedAnyRuns', row))
    },
    get failedAllRuns() {
      return number(cFrame.cell('failedAllRuns', row))
    },
    get errorRuns() {
      return number(cFrame.cell('errorRuns', row))
    },
    get totalTrials() {
      return number(cFrame.cell('totalTrials', row))
    },
    get passedTrials() {
      return number(cFrame.cell('passedTrials', row))
    },
    get failedTrials() {
      return number(cFrame.cell('failedTrials', row))
    },
    get errorTrials() {
      return number(cFrame.cell('errorTrials', row))
    },
    get ungradedTrials() {
      return number(cFrame.cell('ungradedTrials', row))
    },
    get passAt1() {
      return nullableNumber(cFrame.cell('passAt1', row))
    },
    get passPowK() {
      return nullableNumber(cFrame.cell('passPowK', row))
    },
    get passAtK() {
      return nullableNumber(cFrame.cell('passAtK', row))
    },
    get meanScore() {
      return nullableNumber(cFrame.cell('meanScore', row))
    },
    get meanCost() {
      return nullableNumber(cFrame.cell('meanCost', row))
    },
    get costCurrency() {
      return nullableText(cFrame.cell('costCurrency', row))
    },
    get meanDuration() {
      return nullableInteger(cFrame.cell('meanDuration', row))
    },
    get meanToolCalls() {
      return nullableNumber(cFrame.cell('meanToolCalls', row))
    },
  })
}

export function evalDatasetOverview(frame: ArrowFrame): EvalDatasetOverview {
  if (frame.length === 0) {
    throw new Error(
      'The viewer returned an empty evaluation dataset overview payload'
    )
  }
  const summaryFrame = frame.cell('summary', 0).struct()
  const casesFrame = listFrame(frame.cell('cases', 0))
  return {
    summary: readOverviewSummary(summaryFrame),
    cases: casesFrame ? rowViews(casesFrame, readOverviewCase) : [],
  }
}

function readCaseOutcome(
  oFrame: ArrowFrame,
  row: number
): EvalDatasetCaseOutcome {
  return cachedView({
    get runID() {
      return text(oFrame.cell('runID', row))
    },
    get runName() {
      return text(oFrame.cell('runName', row))
    },
    get model() {
      return nullableText(oFrame.cell('model', row))
    },
    get agent() {
      return nullableText(oFrame.cell('agent', row))
    },
    get promptVariant() {
      return nullableText(oFrame.cell('promptVariant', row))
    },
    get caseID() {
      return text(oFrame.cell('caseID', row))
    },
    get trialCount() {
      return number(oFrame.cell('trialCount', row))
    },
    get passedTrials() {
      return number(oFrame.cell('passedTrials', row))
    },
    get failedTrials() {
      return number(oFrame.cell('failedTrials', row))
    },
    get errorTrials() {
      return number(oFrame.cell('errorTrials', row))
    },
    get ungradedTrials() {
      return number(oFrame.cell('ungradedTrials', row))
    },
    get passedAll() {
      return boolean(oFrame.cell('passedAll', row))
    },
    get passedAny() {
      return boolean(oFrame.cell('passedAny', row))
    },
    get meanScore() {
      return nullableNumber(oFrame.cell('meanScore', row))
    },
    get cost() {
      return nullableNumber(oFrame.cell('cost', row))
    },
    get costCurrency() {
      return nullableText(oFrame.cell('costCurrency', row))
    },
    get duration() {
      return nullableInteger(oFrame.cell('duration', row))
    },
    get toolCallCount() {
      return number(oFrame.cell('toolCallCount', row))
    },
    get firstErrorMessage() {
      return nullableText(oFrame.cell('firstErrorMessage', row))
    },
  })
}

export function evalDatasetCaseOutcomes(
  frame: ArrowFrame
): EvalDatasetCaseOutcomes {
  if (frame.length === 0) {
    throw new Error(
      'The viewer returned an empty evaluation case outcomes payload'
    )
  }
  const outcomesFrame = listFrame(frame.cell('outcomes', 0))
  return {
    canonicalCaseKey: text(frame.cell('canonicalCaseKey', 0)),
    sourceCaseID: nullableText(frame.cell('sourceCaseID', 0)),
    caseName: nullableText(frame.cell('caseName', 0)),
    inputPreview: nullableText(frame.cell('inputPreview', 0)),
    metadata: optionalVariant(frame.cell('metadata', 0)),
    outcomes: outcomesFrame ? rowViews(outcomesFrame, readCaseOutcome) : [],
  }
}

function readToolErrorFacet(
  tFrame: ArrowFrame,
  row: number
): EvalToolErrorFacet {
  return cachedView({
    get kind() {
      return text(tFrame.cell('kind', row))
    },
    get name() {
      return text(tFrame.cell('name', row))
    },
    get rawName() {
      return nullableText(tFrame.cell('rawName', row))
    },
    get stepCount() {
      return number(tFrame.cell('stepCount', row))
    },
    get resultCount() {
      return number(tFrame.cell('resultCount', row))
    },
    get caseCount() {
      return number(tFrame.cell('caseCount', row))
    },
    get runCount() {
      return number(tFrame.cell('runCount', row))
    },
    get tracedStepCount() {
      return number(tFrame.cell('tracedStepCount', row))
    },
    get sampleTraceId() {
      return nullableText(tFrame.cell('sampleTraceId', row))
    },
    get sampleSpanId() {
      return nullableText(tFrame.cell('sampleSpanId', row))
    },
  })
}

function readErrorPatternFacet(
  pFrame: ArrowFrame,
  row: number
): EvalErrorPatternFacet {
  return cachedView({
    get patternKey() {
      return text(pFrame.cell('patternKey', row))
    },
    get displayPattern() {
      return text(pFrame.cell('displayPattern', row))
    },
    get normalizedPattern() {
      return text(pFrame.cell('normalizedPattern', row))
    },
    get sampleMessage() {
      return nullableText(pFrame.cell('sampleMessage', row))
    },
    get stepCount() {
      return number(pFrame.cell('stepCount', row))
    },
    get resultCount() {
      return number(pFrame.cell('resultCount', row))
    },
    get caseCount() {
      return number(pFrame.cell('caseCount', row))
    },
    get runCount() {
      return number(pFrame.cell('runCount', row))
    },
    get tracedStepCount() {
      return number(pFrame.cell('tracedStepCount', row))
    },
    get sampleTraceId() {
      return nullableText(pFrame.cell('sampleTraceId', row))
    },
    get sampleSpanId() {
      return nullableText(pFrame.cell('sampleSpanId', row))
    },
  })
}

function readStepErrorMatch(
  mFrame: ArrowFrame,
  row: number
): EvalStepErrorMatch {
  return cachedView({
    get runID() {
      return text(mFrame.cell('runID', row))
    },
    get caseID() {
      return text(mFrame.cell('caseID', row))
    },
    get compareKey() {
      return text(mFrame.cell('compareKey', row))
    },
    get resultID() {
      return text(mFrame.cell('resultID', row))
    },
    get stepKind() {
      return text(mFrame.cell('stepKind', row))
    },
    get stepName() {
      return text(mFrame.cell('stepName', row))
    },
    get patternKey() {
      return text(mFrame.cell('patternKey', row))
    },
    get hitCount() {
      return number(mFrame.cell('hitCount', row))
    },
    get firstStepID() {
      return text(mFrame.cell('firstStepID', row))
    },
    get firstStepOrder() {
      return number(mFrame.cell('firstStepOrder', row))
    },
    get firstTraceId() {
      return nullableText(mFrame.cell('firstTraceId', row))
    },
    get firstSpanId() {
      return nullableText(mFrame.cell('firstSpanId', row))
    },
  })
}

export function evalStepErrorFacets(frame: ArrowFrame): EvalStepErrorFacets {
  if (frame.length === 0) {
    throw new Error(
      'The viewer returned an empty evaluation step error facets payload'
    )
  }
  const toolsFrame = listFrame(frame.cell('toolFacets', 0))
  const patternsFrame = listFrame(frame.cell('errorPatterns', 0))
  const matchesFrame = listFrame(frame.cell('matches', 0))
  return {
    totalFailingSteps: number(frame.cell('totalFailingSteps', 0)),
    totalAffectedCases: number(frame.cell('totalAffectedCases', 0)),
    toolFacets: toolsFrame ? rowViews(toolsFrame, readToolErrorFacet) : [],
    errorPatterns: patternsFrame
      ? rowViews(patternsFrame, readErrorPatternFacet)
      : [],
    matches: matchesFrame ? rowViews(matchesFrame, readStepErrorMatch) : [],
  }
}
