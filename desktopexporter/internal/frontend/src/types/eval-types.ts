import type { AttributeValue } from './api-types'
import type { QueryNode } from '@/search/model'

export type EvalPrimaryMetric = {
  readonly name: string
  readonly meanScore: number | null
}

export type EvalGrade = {
  readonly id: string
  readonly sourceGradeID: string | null
  readonly name: string
  readonly rawName: string | null
  readonly grader: string | null
  readonly passed: boolean | null
  readonly score: number | null
  readonly explanation: string | null
  readonly traceID: string | null
  readonly spanID: string | null
  readonly observedTimestamp: bigint | null
  readonly extras: AttributeValue | null
}

export type EvalStep = {
  readonly id: string
  readonly sourceStepID: string | null
  readonly ordinal: number | null
  readonly parentStepID?: string | null
  readonly depth?: number
  readonly childCount?: number
  readonly kind: string | null
  readonly name: string | null
  readonly status: string | null
  readonly errorMessage: string | null
  readonly hasError: boolean
  readonly input: AttributeValue | null
  readonly output: AttributeValue | null
  readonly observedTimestamp: bigint | null
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly cacheTokens?: bigint | null
  readonly reasoningTokens?: bigint | null
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly traceID: string | null
  readonly spanID: string | null
  readonly extras: AttributeValue | null
  readonly payloadsLoaded?: boolean
}

export type EvalResult = {
  readonly id: string
  readonly caseID: string
  readonly sourceResultID: string | null
  readonly repeatIndex: number | null
  readonly ordinal: number | null
  readonly status: string | null
  readonly errorMessage: string | null
  readonly hasError: boolean
  readonly output: AttributeValue | null
  readonly observedTimestamp: bigint | null
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly cacheTokens?: bigint | null
  readonly reasoningTokens?: bigint | null
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly traceID: string | null
  readonly spanID: string | null
  readonly extras: AttributeValue | null
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly stepCount?: number
  readonly grades: readonly EvalGrade[]
  readonly steps: readonly EvalStep[]
}

export type EvalCase = {
  readonly id: string
  readonly sourceCaseID: string | null
  readonly ordinal: number | null
  readonly name: string | null
  readonly matched?: boolean
  readonly hasInput?: boolean
  readonly inputPreview?: string | null
  readonly input: AttributeValue | null
  readonly target: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly hasError: boolean
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly results: readonly EvalResult[]
}

export type EvalRunSummary = {
  readonly id: string
  readonly dataset: string
  readonly name: string
  readonly source: string
  readonly sourceEvalID: string | null
  readonly sourcePath?: string | null
  readonly model: string | null
  readonly agent: string | null
  readonly promptVariant: string | null
  readonly observedTimestamp: bigint
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly summaryGrades: readonly EvalGrade[]
  readonly caseCount: number
  readonly resultCount: number
  readonly repeatCount: number | null
  readonly passedCount: number
  readonly failedCount: number
  readonly errorCount?: number
  readonly hasPassRule: boolean
  readonly hasError: boolean
  readonly passRate?: number | null
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly primaryMetric: EvalPrimaryMetric | null
}

export type EvalRunDetail = EvalRunSummary & {
  readonly traceID: string | null
  readonly spanID: string | null
  readonly config: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly graders: readonly string[]
  readonly comparableRunIDs: readonly string[]
  readonly cases: readonly EvalCase[]
}

export type EvalCaseRunInfo = {
  readonly runID: string
  readonly dataset: string
  readonly name: string
  readonly source: string
  readonly sourceEvalID: string | null
  readonly sourcePath: string | null
  readonly model: string | null
  readonly agent: string | null
  readonly promptVariant: string | null
  readonly observedTimestamp: bigint
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly costCurrency: string | null
  readonly traceID: string | null
  readonly spanID: string | null
  readonly config: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly caseFound: boolean
  readonly caseID?: string | null
  readonly caseOrdinal: number | null
  readonly caseName: string | null
  readonly hasError: boolean
  readonly toolCallCount: number
  readonly hasToolError: boolean
}

export type EvalCaseDetail = {
  readonly caseID: string
  readonly sourceCaseID: string | null
  readonly ordinal: number | null
  readonly name: string | null
  readonly input: AttributeValue | null
  readonly target: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly runs: readonly EvalCaseRunInfo[]
  readonly casesByRunID: ReadonlyMap<string, EvalCase>
}

export type EvalStepDetail = {
  readonly runID: string
  readonly caseID: string
  readonly resultID: string
  readonly step: EvalStep
}

export type EvalRunSort = {
  readonly field: string
  readonly direction: 'asc' | 'desc'
}

export type EvalListRunsOptions = {
  readonly datasets?: readonly string[]
  readonly search?: string
  readonly query?: QueryNode
  readonly limit?: number
  readonly sort?: EvalRunSort
  readonly startTime?: bigint | null
  readonly endTime?: bigint | null
}
