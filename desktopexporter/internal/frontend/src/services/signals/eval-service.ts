import type { FieldDefinition, QueryNode } from '@/search/model'
import type {
  EvalCaseDetail,
  EvalDatasetCaseOutcomes,
  EvalDatasetCaseOutcomesOptions,
  EvalDatasetOverview,
  EvalDatasetOverviewOptions,
  EvalListRunsOptions,
  EvalRunDetail,
  EvalRunSummary,
  EvalStepDetail,
  EvalStepErrorFacets,
  EvalStepErrorFacetsOptions,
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

  deleteEvalRun: async (
    runID: string,
    signal?: AbortSignal
  ): Promise<boolean> => {
    const result = await callRPC<{ deleted: boolean }>(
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
