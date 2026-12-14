import { describe, expect, it } from 'vitest'
import { getOperatorsForFieldType, type FieldDefinition } from '@/search/model'
import type { EvalStep, EvalStepErrorMatch } from '@/types/eval-types'
import {
  EMPTY_STEP_ERROR_SELECTION,
  collectMatchedStepIDs,
  collectMatchingCompareKeys,
  collectMatchingSingleRunCaseIDs,
  collectUnhydratedStepErrorInfo,
  evalStepToolKey,
  formatErrorPatternFacetTitle,
  formatToolErrorFacetTitle,
  readEvalDrawerStepErrorFilters,
  resolveCompareFilterFocus,
  resolveSingleRunFilterFocus,
  setEvalDrawerStepErrorFilter,
} from './eval-step-error-filters'

function testStep(overrides: Partial<EvalStep> = {}): EvalStep {
  return {
    id: 'step-1',
    sourceStepID: null,
    ordinal: 0,
    parentStepID: null,
    depth: 0,
    childCount: 0,
    kind: 'tool',
    name: 'grafana_query_prometheus',
    status: 'error',
    errorMessage: 'timeout after 5000ms',
    hasError: true,
    errorPatternKey: 'pat-timeout',
    input: null,
    output: null,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: null,
    inputTokens: null,
    outputTokens: null,
    cacheTokens: null,
    reasoningTokens: null,
    totalTokens: null,
    cost: null,
    costCurrency: null,
    traceId: null,
    spanId: null,
    extras: null,
    payloadsLoaded: false,
    ...overrides,
  }
}

function testMatch(
  overrides: Partial<EvalStepErrorMatch> = {}
): EvalStepErrorMatch {
  return {
    runID: 'run-1',
    caseID: 'case-1',
    compareKey: 'case-1',
    resultID: 'res-1',
    stepKind: 'tool',
    stepName: 'grafana_query_prometheus',
    patternKey: 'pat-timeout',
    hitCount: 1,
    firstStepID: 'step-2',
    firstStepOrder: 2,
    firstTraceId: 'trace-1',
    firstSpanId: 'span-1',
    ...overrides,
  }
}

const EVAL_SEARCH_FIELDS: FieldDefinition[] = [
  {
    owner: 'experiment',
    path: ['dataset'],
    name: 'dataset',
    type: 'string',
    operators: getOperatorsForFieldType('string'),
  },
  {
    owner: 'step',
    path: ['kind'],
    name: 'step.kind',
    type: 'string',
    operators: getOperatorsForFieldType('string'),
  },
  {
    owner: 'step',
    path: ['name'],
    name: 'step.name',
    type: 'string',
    operators: getOperatorsForFieldType('string'),
  },
  {
    owner: 'step',
    path: ['hasError'],
    name: 'step.hasError',
    type: 'boolean',
    operators: getOperatorsForFieldType('boolean'),
    enumValues: ['true', 'false'],
  },
  {
    owner: 'step',
    path: ['errorPattern'],
    name: 'step.errorPattern',
    type: 'string',
    operators: getOperatorsForFieldType('string'),
  },
]

describe('eval-step-error-filters', () => {
  it('normalizes tool keys consistently with backend fallbacks', () => {
    expect(evalStepToolKey(' TOOL ', ' search_traces ')).toBe(
      'tool\0search_traces'
    )
    expect(evalStepToolKey('model', null)).toBe('model\0model')
    expect(evalStepToolKey(null, null)).toBe('unknown\0step')
  })

  it('composes tool OR within axis and AND across tool and pattern axes', () => {
    const matches: EvalStepErrorMatch[] = [
      testMatch({
        caseID: 'case-1',
        compareKey: 'key-1',
        stepName: 'grafana_query_prometheus',
        patternKey: 'pat-timeout',
      }),
      testMatch({
        caseID: 'case-2',
        compareKey: 'key-2',
        stepName: 'loki_query',
        patternKey: 'pat-429',
      }),
      testMatch({
        caseID: 'case-3',
        compareKey: 'key-3',
        stepName: 'grafana_query_prometheus',
        patternKey: 'pat-429',
      }),
    ]

    expect(
      collectMatchingSingleRunCaseIDs(matches, EMPTY_STEP_ERROR_SELECTION)
    ).toBeNull()

    const toolsOr = {
      selectedToolKeys: new Set([
        evalStepToolKey('tool', 'grafana_query_prometheus'),
        evalStepToolKey('tool', 'loki_query'),
      ]),
      selectedPatternKeys: new Set<string>(),
    }
    expect(collectMatchingSingleRunCaseIDs(matches, toolsOr, 'run-1')).toEqual(
      new Set(['case-1', 'case-2', 'case-3'])
    )

    const toolsAndPattern = {
      selectedToolKeys: new Set([
        evalStepToolKey('tool', 'grafana_query_prometheus'),
      ]),
      selectedPatternKeys: new Set(['pat-timeout']),
    }
    expect(
      collectMatchingSingleRunCaseIDs(matches, toolsAndPattern, 'run-1')
    ).toEqual(new Set(['case-1']))
    expect(collectMatchingCompareKeys(matches, toolsAndPattern)).toEqual(
      new Set(['key-1'])
    )
  })

  it('collects matched step IDs across hydrated steps and lightweight matches', () => {
    const steps: EvalStep[] = [
      testStep({
        id: 's1',
        name: 'grafana_query_prometheus',
        errorPatternKey: 'pat-timeout',
      }),
      testStep({
        id: 's2',
        name: 'loki_query',
        errorPatternKey: 'pat-timeout',
      }),
      testStep({
        id: 's3',
        name: 'grafana_query_prometheus',
        errorPatternKey: 'pat-429',
      }),
    ]

    const selection = {
      selectedToolKeys: new Set([
        evalStepToolKey('tool', 'grafana_query_prometheus'),
      ]),
      selectedPatternKeys: new Set(['pat-timeout']),
    }
    expect(collectMatchedStepIDs(steps, selection)).toEqual(new Set(['s1']))
    expect(collectMatchedStepIDs(steps, EMPTY_STEP_ERROR_SELECTION)).toBeNull()

    const noMatchSelection = {
      selectedToolKeys: new Set([evalStepToolKey('tool', 'missing_tool')]),
      selectedPatternKeys: new Set<string>(),
    }
    expect(collectMatchedStepIDs(steps, noMatchSelection)).toEqual(new Set())
  })

  it('scopes fallback per-trial step IDs (1, 2, 3) to matching run, case/compareKey, and result without leaking across cases', () => {
    const selection = {
      selectedToolKeys: new Set([
        evalStepToolKey('tool', 'grafana_query_prometheus'),
      ]),
      selectedPatternKeys: new Set(['pat-timeout']),
    }
    const matches: EvalStepErrorMatch[] = [
      testMatch({
        runID: 'run-target',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-a1',
        firstStepID: '2',
      }),
    ]
    const caseASteps = [
      testStep({ id: '1', hasError: false, errorPatternKey: null }),
      testStep({ id: '2', errorPatternKey: null }),
      testStep({ id: '3', hasError: false, errorPatternKey: null }),
    ]
    const caseBSteps = [
      testStep({ id: '1', hasError: false, errorPatternKey: null }),
      testStep({ id: '2', hasError: false, errorPatternKey: null }),
      testStep({ id: '3', hasError: false, errorPatternKey: null }),
    ]

    // Case A matches step "2" (both single-run caseID scope and compareKey scope).
    expect(
      collectMatchedStepIDs(caseASteps, selection, matches, {
        runID: 'run-target',
        caseID: 'case-a',
        resultID: 'res-a1',
      })
    ).toEqual(new Set(['2']))
    expect(
      collectMatchedStepIDs(caseASteps, selection, matches, {
        runID: 'run-target',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-a1',
      })
    ).toEqual(new Set(['2']))

    // Case B, other repeats of Case A, and other runs share numeric step ID "2" yet never highlight.
    expect(
      collectMatchedStepIDs(caseBSteps, selection, matches, {
        runID: 'run-target',
        caseID: 'case-b',
        compareKey: 'cmp-b',
        resultID: 'res-b1',
      })
    ).toEqual(new Set())
    expect(
      collectMatchedStepIDs(caseASteps, selection, matches, {
        runID: 'run-target',
        caseID: 'case-a',
        resultID: 'res-a2',
      })
    ).toEqual(new Set())
    expect(
      collectMatchedStepIDs(caseASteps, selection, matches, {
        runID: 'run-base',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-base-a1',
      })
    ).toEqual(new Set())
  })

  it('resolves earliest single-run repeat and step focus cleanly', () => {
    const matches: EvalStepErrorMatch[] = [
      testMatch({
        caseID: 'c2',
        resultID: 'res-b',
        firstStepID: 'step-9',
        firstStepOrder: 9,
      }),
      testMatch({
        caseID: 'c2',
        resultID: 'res-a',
        firstStepID: 'step-3',
        firstStepOrder: 3,
      }),
      testMatch({
        caseID: 'c1',
        resultID: 'res-1',
        firstStepID: 'step-5',
        firstStepOrder: 5,
      }),
    ]

    const focus = resolveSingleRunFilterFocus({
      runID: 'run-1',
      visibleCases: [{ id: 'c2' }, { id: 'c1' }],
      selection: {
        selectedToolKeys: new Set([
          evalStepToolKey('tool', 'grafana_query_prometheus'),
        ]),
        selectedPatternKeys: new Set<string>(),
      },
      matches,
      nonce: 7,
    })

    expect(focus).toEqual({
      nonce: 7,
      runID: 'run-1',
      caseID: 'c2',
      resultID: 'res-a',
      stepID: 'step-3',
    })
  })

  it('prioritizes regressed and failing target runs for compare focus resolution', () => {
    const matches: EvalStepErrorMatch[] = [
      testMatch({
        runID: 'base',
        caseID: 'base-case',
        compareKey: 'shared-1',
        resultID: 'r-base',
        firstStepID: 's-base',
        firstStepOrder: 1,
      }),
      testMatch({
        runID: 'target-pass',
        caseID: 'tp-case',
        compareKey: 'shared-1',
        resultID: 'r-tp',
        firstStepID: 's-tp',
        firstStepOrder: 1,
      }),
      testMatch({
        runID: 'target-regressed',
        caseID: 'tr-case',
        compareKey: 'shared-1',
        resultID: 'r-tr',
        firstStepID: 's-tr',
        firstStepOrder: 4,
      }),
    ]

    const focus = resolveCompareFilterFocus({
      compareKey: 'shared-1',
      baseRunID: 'base',
      runIDsInOrder: ['base', 'target-pass', 'target-regressed'],
      regressedRunIDs: new Set(['target-regressed']),
      failingRunIDs: new Set(['target-regressed']),
      selection: {
        selectedToolKeys: new Set([
          evalStepToolKey('tool', 'grafana_query_prometheus'),
        ]),
        selectedPatternKeys: new Set<string>(),
      },
      matches,
      nonce: 12,
    })

    expect(focus).toEqual({
      nonce: 12,
      runID: 'target-regressed',
      caseID: 'tr-case',
      compareCaseID: 'shared-1',
      resultID: 'r-tr',
      stepID: 's-tr',
    })
  })

  it('formats option titles without em dashes or semicolons', () => {
    const toolTitle = formatToolErrorFacetTitle({
      kind: 'tool',
      name: 'grafana_query_prometheus',
      rawName: 'grafana_query_prometheus',
      stepCount: 4,
      resultCount: 2,
      caseCount: 1,
      runCount: 1,
      tracedStepCount: 1,
      sampleTraceId: 't1',
      sampleSpanId: 's1',
    })
    expect(toolTitle).toBe(
      'grafana_query_prometheus · 4 hits across 2 trials in 1 case'
    )
    expect(toolTitle).not.toMatch(/[—;]/)

    const namelessTitle = formatToolErrorFacetTitle({
      kind: 'model',
      name: 'model',
      rawName: null,
      stepCount: 2,
      resultCount: 1,
      caseCount: 1,
      runCount: 1,
      tracedStepCount: 0,
      sampleTraceId: null,
      sampleSpanId: null,
    })
    expect(namelessTitle).toBe(
      'model (step kind) · 2 hits across 1 trial in 1 case'
    )

    const canonical = `${'p'.repeat(87)} extra-context-after-87`
    const patternTitle = formatErrorPatternFacetTitle({
      patternKey: 'pat-1',
      displayPattern: `${'p'.repeat(87)}…`,
      normalizedPattern: canonical,
      sampleMessage: `${'p'.repeat(87)} extra-context-after-87 raw-ms`,
      stepCount: 1,
      resultCount: 1,
      caseCount: 1,
      runCount: 1,
      tracedStepCount: 0,
      sampleTraceId: null,
      sampleSpanId: null,
    })
    expect(patternTitle).toBe(
      `${canonical} · Sample: ${'p'.repeat(87)} extra-context-after-87 raw-ms · 1 hit across 1 trial in 1 case`
    )
    expect(patternTitle).not.toMatch(/[—;]/)
  })

  it('reads and updates scalar drawer step-error clauses without losing other filters', () => {
    const initial = `dataset = 'orca-bench-rca' LIMIT 50`
    const updated = setEvalDrawerStepErrorFilter(initial, EVAL_SEARCH_FIELDS, {
      toolNames: ['grafana_query_prometheus', 'loki_query'],
      errorPatterns: ['timeout after <dur>'],
    })
    expect(updated).toBe(
      "(dataset = 'orca-bench-rca') AND step.hasError = true AND step.name IN ('grafana_query_prometheus', 'loki_query') AND step.errorPattern = 'timeout after <dur>' LIMIT 50"
    )

    const parsed = readEvalDrawerStepErrorFilters(updated!, EVAL_SEARCH_FIELDS)
    expect(parsed.editable).toBe(true)
    expect(parsed.tool).toEqual({
      values: ['grafana_query_prometheus', 'loki_query'],
      custom: false,
    })
    expect(parsed.toolKind).toEqual({
      values: [],
      custom: false,
    })
    expect(parsed.errorPattern).toEqual({
      values: ['timeout after <dur>'],
      custom: false,
    })
    expect(parsed.hasError).toBe(true)

    const cleared = setEvalDrawerStepErrorFilter(updated!, EVAL_SEARCH_FIELDS, {
      toolNames: [],
      errorPatterns: [],
    })
    expect(cleared).toBe("(dataset = 'orca-bench-rca') LIMIT 50")

    const freeText = readEvalDrawerStepErrorFilters(
      'checkout',
      EVAL_SEARCH_FIELDS
    )
    expect(freeText.editable).toBe(false)
    expect(
      setEvalDrawerStepErrorFilter('checkout', EVAL_SEARCH_FIELDS, {
        toolNames: ['loki_query'],
        errorPatterns: [],
      })
    ).toBeNull()
  })

  it('roundtrips nameless step.kind and mixed step.name OR step.kind drawer filters while marking AND custom', () => {
    const kindOnly = setEvalDrawerStepErrorFilter('', EVAL_SEARCH_FIELDS, {
      toolNames: [],
      toolKinds: ['model'],
      errorPatterns: [],
    })
    expect(kindOnly).toBe("step.hasError = true AND step.kind = 'model'")
    const parsedKind = readEvalDrawerStepErrorFilters(
      kindOnly!,
      EVAL_SEARCH_FIELDS
    )
    expect(parsedKind.tool).toEqual({ values: [], custom: false })
    expect(parsedKind.toolKind).toEqual({ values: ['model'], custom: false })

    const mixed = setEvalDrawerStepErrorFilter(kindOnly!, EVAL_SEARCH_FIELDS, {
      toolNames: ['grafana_query_prometheus'],
      toolKinds: ['model', 'observation'],
      errorPatterns: ['timeout after <dur>'],
    })
    expect(mixed).toBe(
      "step.hasError = true AND (step.name = 'grafana_query_prometheus' OR step.kind IN ('model', 'observation')) AND step.errorPattern = 'timeout after <dur>'"
    )
    const parsedMixed = readEvalDrawerStepErrorFilters(
      mixed!,
      EVAL_SEARCH_FIELDS
    )
    expect(parsedMixed.tool).toEqual({
      values: ['grafana_query_prometheus'],
      custom: false,
    })
    expect(parsedMixed.toolKind).toEqual({
      values: ['model', 'observation'],
      custom: false,
    })
    expect(parsedMixed.errorPattern).toEqual({
      values: ['timeout after <dur>'],
      custom: false,
    })

    const customAnd = "step.name = 'tool_a' AND step.kind = 'model'"
    const parsedCustomAnd = readEvalDrawerStepErrorFilters(
      customAnd,
      EVAL_SEARCH_FIELDS
    )
    expect(parsedCustomAnd.tool).toEqual({ values: [], custom: true })
    expect(parsedCustomAnd.toolKind).toEqual({ values: [], custom: true })
    expect(
      setEvalDrawerStepErrorFilter(customAnd, EVAL_SEARCH_FIELDS, {
        toolNames: [],
        toolKinds: [],
        errorPatterns: ['rate limit'],
      })
    ).toBe(
      "(step.name = 'tool_a') AND (step.kind = 'model') AND step.hasError = true AND step.errorPattern = 'rate limit'"
    )
  })

  it('collects scoped unhydrated error ordinals and active filter matches per row', () => {
    const matches: EvalStepErrorMatch[] = [
      testMatch({
        runID: 'run-1',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-1',
        stepKind: 'tool',
        stepName: 'bash',
        patternKey: 'pat-exit',
        firstStepOrder: 3,
      }),
      testMatch({
        runID: 'run-1',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-1',
        stepKind: 'model',
        stepName: 'model',
        patternKey: 'pat-rate',
        firstStepOrder: 1,
      }),
      testMatch({
        runID: 'run-2',
        caseID: 'case-a-r2',
        compareKey: 'cmp-a',
        resultID: 'res-2',
        stepKind: 'tool',
        stepName: 'bash',
        patternKey: 'pat-exit',
        firstStepOrder: 0,
      }),
    ]

    const unscopedFilter = collectUnhydratedStepErrorInfo(
      matches,
      EMPTY_STEP_ERROR_SELECTION,
      {
        runID: 'run-1',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-1',
      }
    )
    expect(unscopedFilter.errorOrders).toEqual([1, 3])
    expect(unscopedFilter.matchedErrorOrders).toBeNull()

    const activeFilter = collectUnhydratedStepErrorInfo(
      matches,
      {
        selectedToolKeys: new Set([evalStepToolKey('tool', 'bash')]),
        selectedPatternKeys: new Set(),
      },
      {
        runID: 'run-1',
        caseID: 'case-a',
        compareKey: 'cmp-a',
        resultID: 'res-1',
      }
    )
    expect(activeFilter.errorOrders).toEqual([1, 3])
    expect(activeFilter.matchedErrorOrders).toEqual(new Set([3]))
  })
})
