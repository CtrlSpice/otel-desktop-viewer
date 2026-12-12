import type { FieldDefinition, QueryNode } from '@/search/model'
import type {
  EvalAnnotationScope,
  EvalCaseDetail,
  EvalDatasetCaseOutcomes,
  EvalDatasetCaseOutcomesOptions,
  EvalDatasetOverview,
  EvalDatasetOverviewOptions,
  EvalListRunsOptions,
  EvalNoteMutationParams,
  EvalNoteMutationResult,
  EvalRunDetail,
  EvalRunSummary,
  EvalStepDetail,
  EvalStepErrorFacets,
  EvalStepErrorFacetsOptions,
  EvalTagListResult,
  EvalTagMutationParams,
  EvalTagMutationResult,
  EvalTagSummary,
} from '@/types/eval-types'
import type { JsonQueryNode } from '@/types/wire-types'
import { isReply } from '@/services/files/json-file'
import {
  evalAttributeDefinitions,
  evalCaseDetail,
  evalDatasetCaseOutcomes,
  evalDatasetOverview,
  evalRunSummaries,
  evalRunView,
  evalStepDetail,
  evalStepErrorFacets,
} from '../arrow/arrow-evals'
import {
  callArrow,
  callRPC,
  convertQueryTreeForBackend,
  named,
  serializeNanoseconds,
} from '../telemetry-request'

function normalizeTextList(
  values?: readonly string[]
): readonly string[] | undefined {
  if (!values) return undefined
  const out: string[] = []
  for (const value of values) {
    const trimmed = value.trim()
    if (trimmed) out.push(trimmed)
  }
  return out.length > 0 ? out : undefined
}

function buildSearchQuery(
  options: EvalListRunsOptions
): JsonQueryNode | undefined {
  if (options.query) {
    return convertQueryTreeForBackend(options.query)
  }
  const text = options.search?.trim()
  if (text) {
    return {
      id: 'eval-search',
      type: 'text',
      query: {
        fieldOperator: 'CONTAINS',
        value: text,
      },
    }
  }
  return undefined
}

function isAnnotationScope(value: unknown): value is EvalAnnotationScope {
  return value === 'experiment' || value === 'case'
}

function isWireString(value: unknown): value is string {
  return typeof value === 'string'
}

function isWireFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function isTagMutationResult(result: unknown): result is EvalTagMutationResult {
  return (
    isReply(result) &&
    'scopeKind' in result &&
    isAnnotationScope(result.scopeKind) &&
    'evaluation' in result &&
    isWireString(result.evaluation) &&
    'scopeKey' in result &&
    isWireString(result.scopeKey) &&
    'tags' in result &&
    Array.isArray(result.tags) &&
    result.tags.every(isWireString) &&
    'updatedAt' in result &&
    isWireFiniteNumber(result.updatedAt)
  )
}

function isNoteMutationResult(
  result: unknown
): result is EvalNoteMutationResult {
  return (
    isReply(result) &&
    'scopeKind' in result &&
    isAnnotationScope(result.scopeKind) &&
    'evaluation' in result &&
    isWireString(result.evaluation) &&
    'scopeKey' in result &&
    isWireString(result.scopeKey) &&
    'note' in result &&
    isWireString(result.note) &&
    'updatedAt' in result &&
    isWireFiniteNumber(result.updatedAt)
  )
}

function isTagSummary(entry: unknown): entry is EvalTagSummary {
  return (
    isReply(entry) &&
    'tag' in entry &&
    isWireString(entry.tag) &&
    'scopeKind' in entry &&
    isAnnotationScope(entry.scopeKind) &&
    'count' in entry &&
    isWireFiniteNumber(entry.count) &&
    'lastUsedAt' in entry &&
    isWireFiniteNumber(entry.lastUsedAt)
  )
}

function isTagListResult(result: unknown): result is EvalTagListResult {
  return (
    isReply(result) &&
    'tags' in result &&
    Array.isArray(result.tags) &&
    result.tags.every(isTagSummary)
  )
}

export const evalAPI = {
  getEvalAttributeDefinitions: async (
    signal?: AbortSignal
  ): Promise<FieldDefinition[]> =>
    evalAttributeDefinitions(
      await callArrow('getEvalAttributeDefinitions', named({}), signal)
    ),

  listEvalRuns: async (
    options: EvalListRunsOptions = {},
    signal?: AbortSignal
  ): Promise<EvalRunSummary[]> => {
    const startTime =
      options.startTime !== undefined
        ? serializeNanoseconds(options.startTime)
        : null
    const endTime =
      options.endTime !== undefined
        ? serializeNanoseconds(options.endTime)
        : null
    const frame = await callArrow(
      'searchEvalRunSummaries',
      named({
        startTime,
        endTime,
        query: buildSearchQuery(options),
        datasets: normalizeTextList(options.datasets),
        limit: options.limit,
        sort: options.sort,
      }),
      signal
    )
    return evalRunSummaries(frame)
  },

  getEvalRun: async (
    runID: string,
    signal?: AbortSignal,
    query?: QueryNode
  ): Promise<EvalRunDetail> =>
    evalRunView(
      await callArrow(
        'getEvalRunView',
        named({
          runID,
          query: query ? convertQueryTreeForBackend(query) : undefined,
        }),
        signal
      )
    ),

  getEvalCase: async (
    runIDs: readonly string[],
    caseID: string,
    signal?: AbortSignal
  ): Promise<EvalCaseDetail> =>
    evalCaseDetail(
      await callArrow('getEvalCase', named({ runIDs, caseID }), signal)
    ),

  getEvalStep: async (
    runID: string | undefined,
    stepID: string,
    signal?: AbortSignal
  ): Promise<EvalStepDetail> =>
    evalStepDetail(
      await callArrow('getEvalStep', named({ stepID, runID }), signal)
    ),

  getEvalDatasetOverview: async (
    options: EvalDatasetOverviewOptions = {},
    signal?: AbortSignal
  ): Promise<EvalDatasetOverview> => {
    const startTime =
      options.startTime !== undefined
        ? serializeNanoseconds(options.startTime)
        : null
    const endTime =
      options.endTime !== undefined
        ? serializeNanoseconds(options.endTime)
        : null
    const frame = await callArrow(
      'getEvalDatasetOverview',
      named({
        startTime,
        endTime,
        query: buildSearchQuery(options),
        datasets: normalizeTextList(options.datasets),
        minRuns: options.minRuns,
        caseLimit: options.caseLimit,
        caseSort: options.caseSort,
      }),
      signal
    )
    return evalDatasetOverview(frame)
  },

  getEvalDatasetCaseOutcomes: async (
    options: EvalDatasetCaseOutcomesOptions,
    signal?: AbortSignal
  ): Promise<EvalDatasetCaseOutcomes> => {
    const startTime =
      options.startTime !== undefined
        ? serializeNanoseconds(options.startTime)
        : null
    const endTime =
      options.endTime !== undefined
        ? serializeNanoseconds(options.endTime)
        : null
    const frame = await callArrow(
      'getEvalDatasetCaseOutcomes',
      named({
        startTime,
        endTime,
        query: buildSearchQuery(options),
        datasets: normalizeTextList(options.datasets),
        canonicalCaseKey: options.canonicalCaseKey,
        limit: options.limit,
      }),
      signal
    )
    return evalDatasetCaseOutcomes(frame)
  },

  getEvalStepErrorFacets: async (
    options: EvalStepErrorFacetsOptions = {},
    signal?: AbortSignal
  ): Promise<EvalStepErrorFacets> => {
    const startTime =
      options.startTime !== undefined
        ? serializeNanoseconds(options.startTime)
        : null
    const endTime =
      options.endTime !== undefined
        ? serializeNanoseconds(options.endTime)
        : null
    const frame = await callArrow(
      'getEvalStepErrorFacets',
      named({
        runIDs: normalizeTextList(options.runIDs),
        datasets: normalizeTextList(options.datasets),
        startTime,
        endTime,
        query: buildSearchQuery(options),
        limit: options.limit,
      }),
      signal
    )
    return evalStepErrorFacets(frame)
  },

  addEvalTag: async (
    params: EvalTagMutationParams,
    signal?: AbortSignal
  ): Promise<EvalTagMutationResult> => {
    const result = await callRPC<unknown>(
      'addEvalTag',
      named({
        scopeKind: params.scopeKind,
        evaluation: params.evaluation,
        scopeKey: params.scopeKey,
        tag: params.tag,
      }),
      signal
    )
    if (!isTagMutationResult(result)) {
      throw new Error(
        'The viewer returned an invalid evaluation tag add payload'
      )
    }
    return result
  },

  removeEvalTag: async (
    params: EvalTagMutationParams,
    signal?: AbortSignal
  ): Promise<EvalTagMutationResult> => {
    const result = await callRPC<unknown>(
      'removeEvalTag',
      named({
        scopeKind: params.scopeKind,
        evaluation: params.evaluation,
        scopeKey: params.scopeKey,
        tag: params.tag,
      }),
      signal
    )
    if (!isTagMutationResult(result)) {
      throw new Error(
        'The viewer returned an invalid evaluation tag remove payload'
      )
    }
    return result
  },

  setEvalNote: async (
    params: EvalNoteMutationParams,
    signal?: AbortSignal
  ): Promise<EvalNoteMutationResult> => {
    const result = await callRPC<unknown>(
      'setEvalNote',
      named({
        scopeKind: params.scopeKind,
        evaluation: params.evaluation,
        scopeKey: params.scopeKey,
        note: params.note,
      }),
      signal
    )
    if (!isNoteMutationResult(result)) {
      throw new Error(
        'The viewer returned an invalid evaluation note mutation payload'
      )
    }
    return result
  },

  listEvalTags: async (
    evaluation?: string,
    signal?: AbortSignal
  ): Promise<EvalTagListResult> => {
    const result = await callRPC<unknown>(
      'listEvalTags',
      named({ evaluation }),
      signal
    )
    if (!isTagListResult(result)) {
      throw new Error(
        'The viewer returned an invalid evaluation tag list payload'
      )
    }
    return result
  },

  deleteEvalRun: async (
    runID: string,
    signal?: AbortSignal
  ): Promise<boolean> => {
    const result = await callRPC<unknown>(
      'deleteEvalRun',
      named({ runID }),
      signal
    )
    if (
      !isReply(result) ||
      !('deleted' in result) ||
      (result.deleted !== true && result.deleted !== false)
    ) {
      throw new Error(
        'The viewer returned an invalid evaluation delete payload'
      )
    }
    return result.deleted
  },

  clearEvals: (signal?: AbortSignal): Promise<string> =>
    callRPC<string>('clearEvals', undefined, signal),
}
