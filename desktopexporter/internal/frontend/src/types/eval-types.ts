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
  readonly traceId: string | null
  readonly spanId: string | null
  readonly observedTimestamp: bigint | null
  readonly extras: AttributeValue | null
}

export type EvalStep = {
  readonly id: string
  readonly sourceStepID: string | null
  readonly ordinal: number | null
  readonly parentStepID?: string | null
  readonly turnStepID?: string | null
  readonly depth?: number
  readonly childCount?: number
  readonly kind: string | null
  readonly name: string | null
  readonly status: string | null
  readonly errorMessage: string | null
  readonly hasError: boolean
  readonly errorPatternKey?: string | null
  readonly inputPreview?: string | null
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
  readonly traceId: string | null
  readonly spanId: string | null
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
  readonly traceId: string | null
  readonly spanId: string | null
  readonly extras: AttributeValue | null
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly turnCount?: number
  readonly turnMask?: string
  readonly stepCount?: number
  readonly grades: readonly EvalGrade[]
  readonly steps: readonly EvalStep[]
}

export type EvalCase = {
  readonly id: string
  readonly sourceCaseID: string | null
  readonly compareKey?: string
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
  readonly localTags?: readonly string[]
  readonly localNote?: string | null
  readonly results: readonly EvalResult[]
}

export type EvalMetricSource = 'stored' | 'computed' | 'none'

export type EvalRepeatScope =
  'summary' | 'single' | 'uniform' | 'partial' | 'none'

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
  readonly reasoningEffort?: string | null
  readonly observedTimestamp: bigint
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly storedDuration?: bigint | null
  readonly computedDuration?: bigint | null
  readonly durationSource?: EvalMetricSource
  readonly inputTokens: bigint | null
  readonly outputTokens: bigint | null
  readonly totalTokens: bigint | null
  readonly cost: number | null
  readonly storedCost?: number | null
  readonly computedCost?: number | null
  readonly costSource?: EvalMetricSource
  readonly costCurrency: string | null
  readonly summaryGrades: readonly EvalGrade[]
  readonly caseCount: number
  readonly resultCount: number
  readonly repeatCount: number | null
  readonly minRepeats?: number | null
  readonly maxRepeats?: number | null
  readonly repeatScope?: EvalRepeatScope
  readonly passedCount: number
  readonly failedCount: number
  readonly errorCount?: number
  readonly gradedCaseCount?: number
  readonly ungradedCaseCount?: number
  readonly unrunCaseCount?: number
  readonly gradedResultCount?: number
  readonly ungradedResultCount?: number
  readonly errorResultCount?: number
  readonly hasPassRule: boolean
  readonly hasError: boolean
  readonly passRate?: number | null
  readonly passAt1?: number | null
  readonly passPowK?: number | null
  readonly passAtK?: number | null
  readonly toolCallCount: number
  readonly hasToolError: boolean
  readonly primaryMetric: EvalPrimaryMetric | null
  readonly localTags?: readonly string[]
  readonly localNote?: string | null
  readonly taggedCaseCount?: number
  readonly availableLocalTags?: readonly EvalTagFacet[]
}

export type EvalOverviewSummary = {
  readonly runCount: number
  readonly modelCount: number
  readonly distinctCaseCount: number
  readonly totalResultCount: number
  readonly partialRepeatRunCount: number
  readonly ungradedResultCount: number
  readonly errorResultCount: number
  readonly storedCostRunCount: number
  readonly computedCostRunCount: number
  readonly storedDurationRunCount: number
  readonly computedDurationRunCount: number
  readonly meanPassAt1: number | null
  readonly meanPassPowK: number | null
  readonly meanPassAtK: number | null
  readonly medianRunCost: number | null
  readonly costCurrency: string | null
  readonly medianRunDuration: bigint | null
}

export type EvalOverviewCase = {
  readonly canonicalCaseKey: string
  readonly sourceCaseID: string | null
  readonly caseName: string | null
  readonly minOrdinal: number | null
  readonly runCount: number
  readonly evaluatedRunCount: number
  readonly passedAllRuns: number
  readonly passedAnyRuns: number
  readonly failedAllRuns: number
  readonly errorRuns: number
  readonly totalTrials: number
  readonly passedTrials: number
  readonly failedTrials: number
  readonly errorTrials: number
  readonly ungradedTrials: number
  readonly passAt1: number | null
  readonly passPowK: number | null
  readonly passAtK: number | null
  readonly meanScore: number | null
  readonly meanCost: number | null
  readonly costCurrency: string | null
  readonly meanDuration: bigint | null
  readonly meanToolCalls: number | null
}

export type EvalDatasetOverview = {
  readonly summary: EvalOverviewSummary
  readonly cases: readonly EvalOverviewCase[]
}

export type EvalDatasetCaseOutcome = {
  readonly runID: string
  readonly runName: string
  readonly model: string | null
  readonly agent: string | null
  readonly promptVariant: string | null
  readonly caseID: string
  readonly trialCount: number
  readonly passedTrials: number
  readonly failedTrials: number
  readonly errorTrials: number
  readonly ungradedTrials: number
  readonly passedAll: boolean
  readonly passedAny: boolean
  readonly meanScore: number | null
  readonly cost: number | null
  readonly costCurrency: string | null
  readonly duration: bigint | null
  readonly toolCallCount: number
  readonly firstErrorMessage: string | null
}

export type EvalDatasetCaseOutcomes = {
  readonly canonicalCaseKey: string
  readonly sourceCaseID: string | null
  readonly caseName: string | null
  readonly inputPreview: string | null
  readonly metadata: AttributeValue | null
  readonly outcomes: readonly EvalDatasetCaseOutcome[]
}

export type EvalRunDetail = EvalRunSummary & {
  readonly traceId: string | null
  readonly spanId: string | null
  readonly config: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly graders: readonly string[]
  readonly comparableRunIDs: readonly string[]
  readonly cases: readonly EvalCase[]
  readonly storedFacets?: readonly EvalStoredFacet[]
  readonly localTagFacets?: readonly EvalTagFacet[]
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
  readonly reasoningEffort?: string | null
  readonly observedTimestamp: bigint
  readonly startTime: bigint | null
  readonly endTime: bigint | null
  readonly duration: bigint | null
  readonly costCurrency: string | null
  readonly traceId: string | null
  readonly spanId: string | null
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
  readonly compareKey?: string
  readonly ordinal: number | null
  readonly name: string | null
  readonly input: AttributeValue | null
  readonly target: AttributeValue | null
  readonly metadata: AttributeValue | null
  readonly localTags?: readonly string[]
  readonly localNote?: string | null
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

export type EvalDatasetOverviewOptions = {
  readonly datasets?: readonly string[]
  readonly search?: string
  readonly query?: QueryNode
  readonly startTime?: bigint | null
  readonly endTime?: bigint | null
  readonly minRuns?: number
  readonly caseLimit?: number
  readonly caseSort?: EvalRunSort
}

export type EvalDatasetCaseOutcomesOptions = {
  readonly datasets?: readonly string[]
  readonly search?: string
  readonly query?: QueryNode
  readonly startTime?: bigint | null
  readonly endTime?: bigint | null
  readonly canonicalCaseKey: string
  readonly limit?: number
}

export type EvalToolErrorFacet = {
  readonly kind: string
  readonly name: string
  readonly rawName: string | null
  readonly stepCount: number
  readonly resultCount: number
  readonly caseCount: number
  readonly runCount: number
  readonly tracedStepCount: number
  readonly sampleTraceId: string | null
  readonly sampleSpanId: string | null
}

export type EvalErrorPatternFacet = {
  readonly patternKey: string
  readonly displayPattern: string
  readonly normalizedPattern: string
  readonly sampleMessage: string | null
  readonly stepCount: number
  readonly resultCount: number
  readonly caseCount: number
  readonly runCount: number
  readonly tracedStepCount: number
  readonly sampleTraceId: string | null
  readonly sampleSpanId: string | null
}

export type EvalStepErrorMatch = {
  readonly runID: string
  readonly caseID: string
  readonly compareKey: string
  readonly resultID: string
  readonly stepKind: string
  readonly stepName: string
  readonly patternKey: string
  readonly hitCount: number
  readonly firstStepID: string
  readonly firstStepOrder: number
  readonly firstTraceId: string | null
  readonly firstSpanId: string | null
}

export type EvalStepErrorFacets = {
  readonly totalFailingSteps: number
  readonly totalAffectedCases: number
  readonly toolFacets: readonly EvalToolErrorFacet[]
  readonly errorPatterns: readonly EvalErrorPatternFacet[]
  readonly matches: readonly EvalStepErrorMatch[]
}

export type EvalStepErrorFacetsOptions = {
  readonly runIDs?: readonly string[]
  readonly datasets?: readonly string[]
  readonly search?: string
  readonly query?: QueryNode
  readonly startTime?: bigint | null
  readonly endTime?: bigint | null
  readonly limit?: number
}

export type EvalAnnotationScope = 'experiment' | 'case'

export type EvalTagFacet = {
  readonly tag: string
  readonly count: number
}

export type EvalStoredFacet = {
  readonly key: string
  readonly value: string
  readonly count: number
}

export type EvalAnnotationTarget = {
  readonly scopeKind: EvalAnnotationScope
  readonly evaluation: string
  readonly scopeKey: string
}

export type EvalTagMutationParams = EvalAnnotationTarget & {
  readonly tag: string
}

export type EvalNoteMutationParams = EvalAnnotationTarget & {
  readonly note: string
}

export type EvalTagMutationResult = EvalAnnotationTarget & {
  readonly tag?: string
  readonly tags: readonly string[]
  readonly updatedAt: number
}

export type EvalNoteMutationResult = EvalAnnotationTarget & {
  readonly note: string
  readonly updatedAt: number
}

export type EvalTagSummary = {
  readonly tag: string
  readonly scopeKind: EvalAnnotationScope
  readonly count: number
  readonly lastUsedAt: number
}

export type EvalTagListResult = {
  readonly tags: readonly EvalTagSummary[]
}
