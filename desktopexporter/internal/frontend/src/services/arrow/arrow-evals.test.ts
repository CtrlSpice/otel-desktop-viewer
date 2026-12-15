import { describe, expect, it } from 'vitest'
import {
  evalAttributeDefinitions,
  evalCaseDetail,
  evalDatasetCaseOutcomes,
  evalDatasetOverview,
  evalRunSummaries,
  evalRunView,
  evalStepDetail,
  evalStepErrorFacets,
} from './arrow-evals'
import {
  evalAttributeDefinitionsTable,
  evalCaseDetailTable,
  evalDatasetCaseOutcomesTable,
  evalDatasetOverviewTable,
  evalRunSummariesTable,
  evalRunViewTable,
  evalStepDetailTable,
  evalStepErrorFacetsTable,
  ipcFrame,
} from '@/test/fixtures/eval-arrow-fixtures'

describe('arrow-evals decoders', () => {
  it('decodes experiment and child attribute definitions from Arrow IPC', async () => {
    const fields = await evalAttributeDefinitions(
      ipcFrame(evalAttributeDefinitionsTable())
    )
    expect(fields).toHaveLength(2)
    expect(fields[0]).toMatchObject({
      owner: 'case',
      name: 'service',
      type: 'string',
      path: ['metadata', 'service'],
    })
    expect(fields[1]).toMatchObject({
      owner: 'step',
      name: '["retries",0]',
      type: 'int64',
      path: ['extras', 'retries', 0],
    })
  })

  it('decodes run summaries with ubigint, Decimal128 hugeint, nullables, and Variant summary grades', () => {
    const table = evalRunSummariesTable([
      {
        id: '11111111-1111-1111-1111-111111111111',
        evaluation: 'orca-bench-rca',
        name: 'claude-sonnet-4-6',
        source: 'harbor',
        sourceEvalID: 'eval-src-1',
        sourcePath: '/runs/sonnet',
        model: 'claude-sonnet-4-6',
        agent: 'claude-code',
        promptVariant: 'v2',
        reasoningEffort: 'high',
        observedTimestamp: 18_446_744_073_709_551_615n,
        startTime: 1_700_000_100_000_000_000n,
        endTime: 1_700_000_300_000_000_000n,
        duration: 200_000_000_000n,
        inputTokens: 80_000n,
        outputTokens: 20_000n,
        totalTokens: 100_000n,
        totalCost: 0.42,
        costCurrency: 'USD',
        caseCount: 2,
        resultCount: 2,
        repeatCount: null,
        passedCount: 1,
        failedCount: 1,
        errorCount: 0,
        hasPassRule: true,
        hasError: false,
        passRate: 0.5,
        primaryMetricName: 'reward',
        primaryMetricMean: 0.75,
        toolCallCount: 5,
        hasToolError: false,
        summaryGrades: [
          {
            id: 'sg-1',
            name: 'reward',
            passed: true,
            score: 0.75,
            explanation: 'Overall mean',
            extras: {
              kind: 'map',
              value: [{ key: 'note', value: { kind: 'string', value: 'ok' } }],
            },
          },
        ],
      },
      {
        id: '22222222-2222-2222-2222-222222222222',
        evaluation: 'cybench',
        name: 'empty-run',
        source: 'parquet',
        observedTimestamp: 1_700_000_000_000_000_000n,
        caseCount: 0,
        resultCount: 0,
        passedCount: 0,
        failedCount: 0,
        hasPassRule: false,
        hasError: false,
        toolCallCount: 0,
        hasToolError: false,
      },
    ])

    const summaries = evalRunSummaries(ipcFrame(table))
    expect(summaries).toHaveLength(2)
    expect(summaries[0]).toMatchObject({
      id: '11111111-1111-1111-1111-111111111111',
      dataset: 'orca-bench-rca',
      name: 'claude-sonnet-4-6',
      source: 'harbor',
      sourceEvalID: 'eval-src-1',
      sourcePath: '/runs/sonnet',
      model: 'claude-sonnet-4-6',
      agent: 'claude-code',
      promptVariant: 'v2',
      reasoningEffort: 'high',
      observedTimestamp: 18_446_744_073_709_551_615n,
      duration: 200_000_000_000n,
      totalTokens: 100_000n,
      cost: 0.42,
      costCurrency: 'USD',
      caseCount: 2,
      resultCount: 2,
      passedCount: 1,
      failedCount: 1,
      errorCount: 0,
      hasPassRule: true,
      hasError: false,
      passRate: 0.5,
      toolCallCount: 5,
      hasToolError: false,
      primaryMetric: { name: 'reward', meanScore: 0.75 },
    })
    expect(summaries[0]!.summaryGrades[0]!.extras).toMatchObject({
      kind: 'map',
      value: [{ key: 'note', value: { kind: 'string', value: 'ok' } }],
    })
    expect(summaries[1]!.primaryMetric).toBeNull()
    expect(summaries[1]!.summaryGrades).toEqual([])
  })

  it('decodes lightweight run view and reconstructs case/result/grade/step tree', () => {
    const table = evalRunViewTable({
      run: {
        id: '11111111-1111-1111-1111-111111111111',
        evaluation: 'orca-bench-rca',
        name: 'run-one',
        source: 'harbor',
        observedTimestamp: 1_700_000_200_000_000_000n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 1,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        primaryMetricName: 'reward',
        primaryMetricMean: 1,
        toolCallCount: 1,
        hasToolError: false,
        traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      },
      comparableRunIDs: ['22222222-2222-2222-2222-222222222222'],
      graders: ['reward'],
      cases: [
        {
          id: 'case-1',
          sourceCaseID: null,
          ordinal: 0,
          name: null,
          hasInput: true,
          inputPreview: 'Investigate checkout failure',
          metadata: {
            kind: 'map',
            value: [
              {
                key: 'service',
                value: { kind: 'string', value: 'checkout-api' },
              },
            ],
          },
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: 'res-1',
          caseID: 'case-1',
          ordinal: 0,
          status: 'passed',
          hasError: false,
          duration: 500n,
          cacheTokens: 20n,
          reasoningTokens: 10n,
          totalTokens: 150n,
          cost: 0.05,
          costCurrency: 'USD',
          stepCount: 1,
          toolCallCount: 1,
          hasToolError: false,
          turnCount: 1,
          turnMask: 't',
        },
      ],
      grades: [
        {
          id: 'grade-1',
          resultID: 'res-1',
          caseID: 'case-1',
          name: 'reward',
          score: 1,
          passed: true,
        },
      ],
      steps: [
        {
          id: 'step-1',
          resultID: 'res-1',
          caseID: 'case-1',
          ordinal: 0,
          parentStepID: 'parent-0',
          turnStepID: 'turn-0',
          depth: 1,
          childCount: 2,
          kind: 'tool',
          name: 'search_traces',
          status: 'ok',
          hasError: false,
          duration: 120n,
          totalTokens: 40n,
          cost: 0.01,
          costCurrency: 'USD',
          toolCallCount: 1,
        },
      ],
    })

    const detail = evalRunView(ipcFrame(table))
    expect(detail.comparableRunIDs).toEqual([
      '22222222-2222-2222-2222-222222222222',
    ])
    expect(detail.graders).toEqual(['reward'])
    expect(detail.traceId).toBe('aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')
    expect(detail.cases).toHaveLength(1)
    expect(detail.cases[0]).toMatchObject({
      id: 'case-1',
      hasInput: true,
      inputPreview: 'Investigate checkout failure',
      input: null,
      target: null,
    })
    expect(detail.cases[0]!.metadata).toMatchObject({
      kind: 'map',
      value: [
        { key: 'service', value: { kind: 'string', value: 'checkout-api' } },
      ],
    })
    expect(detail.cases[0]!.results[0]).toMatchObject({
      id: 'res-1',
      cacheTokens: 20n,
      reasoningTokens: 10n,
      stepCount: 1,
      turnCount: 1,
      turnMask: 't',
      output: null,
    })
    expect(detail.cases[0]!.results[0]!.grades[0]).toMatchObject({
      id: 'grade-1',
      name: 'reward',
      score: 1,
      passed: true,
      explanation: null,
    })
    expect(detail.cases[0]!.results[0]!.steps[0]).toMatchObject({
      id: 'step-1',
      parentStepID: 'parent-0',
      turnStepID: 'turn-0',
      depth: 1,
      childCount: 2,
      name: 'search_traces',
      errorMessage: null,
      input: null,
      output: null,
    })
  })

  it('decodes full multi-run getEvalCase and single getEvalStep payloads', () => {
    const caseTable = evalCaseDetailTable({
      case: {
        id: 'case-1',
        sourceCaseID: 'checkout-500',
        ordinal: 0,
        name: 'checkout-500',
        input: { kind: 'string', value: 'Find the failing DB pool' },
        target: { kind: 'string', value: 'connection pool exhausted' },
        metadata: { kind: 'empty', value: null },
      },
      runs: [
        {
          runID: 'run-a',
          evaluation: 'orca-bench-rca',
          name: 'sonnet',
          source: 'harbor',
          observedTimestamp: 1_700_000_000n,
          traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
          caseFound: true,
          caseOrdinal: 0,
          caseName: 'checkout-500',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
        {
          runID: 'run-b',
          evaluation: 'orca-bench-rca',
          name: 'opus',
          source: 'harbor',
          observedTimestamp: 1_700_000_100n,
          caseFound: false,
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
      ],
      results: [
        {
          runID: 'run-a',
          id: 'res-a',
          caseID: 'case-1',
          hasError: false,
          output: { kind: 'string', value: 'pool_exhausted' },
          extras: {
            kind: 'map',
            value: [{ key: 'attempt', value: { kind: 'int64', value: '1' } }],
          },
          toolCallCount: 1,
          hasToolError: false,
          turnCount: 1,
          turnMask: 'E',
        },
      ],
      grades: [
        {
          runID: 'run-a',
          id: 'g-a',
          resultID: 'res-a',
          caseID: 'case-1',
          name: 'reward',
          passed: true,
          score: 1,
          explanation: 'Identified DB pool exhaustion.',
        },
      ],
      steps: [
        {
          runID: 'run-a',
          id: 'st-0',
          resultID: 'res-a',
          caseID: 'case-1',
          ordinal: 0,
          parentStepID: 'sub-0',
          turnStepID: null,
          kind: 'model',
          name: 'claude-sonnet',
          status: 'ok',
          hasError: false,
          toolCallCount: 1,
        },
        {
          runID: 'run-a',
          id: 'st-a',
          resultID: 'res-a',
          caseID: 'case-1',
          ordinal: 1,
          parentStepID: 'sub-0',
          turnStepID: 'st-0',
          kind: 'tool',
          name: 'query_logs',
          status: 'error',
          errorMessage: 'log query timed out',
          hasError: true,
          toolCallCount: 1,
        },
      ],
    })

    const decodedCase = evalCaseDetail(ipcFrame(caseTable))
    expect(decodedCase.caseID).toBe('case-1')
    expect(decodedCase.input).toEqual({
      kind: 'string',
      value: 'Find the failing DB pool',
    })
    expect(decodedCase.target).toEqual({
      kind: 'string',
      value: 'connection pool exhausted',
    })
    expect(decodedCase.metadata).toBeNull()
    expect(decodedCase.casesByRunID.has('run-a')).toBe(true)
    expect(decodedCase.casesByRunID.has('run-b')).toBe(false)
    const runACase = decodedCase.casesByRunID.get('run-a')!
    expect(runACase.results[0]!.output).toEqual({
      kind: 'string',
      value: 'pool_exhausted',
    })
    expect(runACase.results[0]!.grades[0]!.explanation).toBe(
      'Identified DB pool exhaustion.'
    )
    expect(runACase.results[0]).toMatchObject({
      turnCount: 1,
      turnMask: 'E',
    })
    expect(runACase.results[0]!.steps[0]).toMatchObject({
      id: 'st-0',
      parentStepID: 'sub-0',
      turnStepID: null,
      depth: 0,
      childCount: 0,
    })
    expect(runACase.results[0]!.steps[1]).toMatchObject({
      id: 'st-a',
      parentStepID: 'sub-0',
      turnStepID: 'st-0',
      depth: 0,
      childCount: 0,
      errorMessage: 'log query timed out',
    })

    const stepTable = evalStepDetailTable({
      id: 'st-a',
      runID: 'run-a',
      caseID: 'case-1',
      resultID: 'res-a',
      ordinal: 1,
      parentStepID: 'sub-0',
      turnStepID: 'st-0',
      depth: 1,
      childCount: 0,
      kind: 'tool',
      name: 'query_logs',
      status: 'error',
      errorMessage: 'log query timed out',
      hasError: true,
      cacheTokens: 30n,
      reasoningTokens: 15n,
      totalTokens: 90n,
      input: { kind: 'string', value: 'select * from logs' },
      output: { kind: 'string', value: 'timeout' },
      extras: {
        kind: 'map',
        value: [{ key: 'retry', value: { kind: 'bool', value: true } }],
      },
    })

    const decodedStep = evalStepDetail(ipcFrame(stepTable))
    expect(decodedStep.runID).toBe('run-a')
    expect(decodedStep.caseID).toBe('case-1')
    expect(decodedStep.resultID).toBe('res-a')
    expect(decodedStep.step).toMatchObject({
      id: 'st-a',
      parentStepID: 'sub-0',
      turnStepID: 'st-0',
      depth: 1,
      childCount: 0,
      errorMessage: 'log query timed out',
      cacheTokens: 30n,
      reasoningTokens: 15n,
      input: { kind: 'string', value: 'select * from logs' },
      output: { kind: 'string', value: 'timeout' },
    })
  })

  it('decodes case matched flags and normalizes non-finite float numbers to null', () => {
    const table = evalRunViewTable({
      run: {
        id: '11111111-1111-1111-1111-111111111111',
        evaluation: 'orca-bench-rca',
        name: 'run-nan',
        source: 'harbor',
        observedTimestamp: 1_700_000_200_000_000_000n,
        totalCost: Number.NaN,
        caseCount: 2,
        resultCount: 2,
        passedCount: 1,
        failedCount: 0,
        hasPassRule: true,
        hasError: false,
        primaryMetricName: 'reward',
        primaryMetricMean: Number.POSITIVE_INFINITY,
        toolCallCount: 0,
        hasToolError: false,
      },
      comparableRunIDs: [],
      graders: ['reward'],
      cases: [
        {
          id: 'case-matched',
          ordinal: 0,
          name: 'matched-case',
          matched: true,
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
        {
          id: 'case-unmatched',
          ordinal: 1,
          name: 'unmatched-case',
          matched: false,
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
      ],
      results: [
        {
          id: 'res-m',
          caseID: 'case-matched',
          cost: Number.POSITIVE_INFINITY,
          hasError: false,
          toolCallCount: 0,
          hasToolError: false,
        },
      ],
      grades: [
        {
          id: 'g-m',
          resultID: 'res-m',
          caseID: 'case-matched',
          name: 'reward',
          score: Number.NaN,
          passed: null,
        },
      ],
      steps: [
        {
          id: 'st-m',
          resultID: 'res-m',
          caseID: 'case-matched',
          ordinal: 0,
          hasError: false,
          toolCallCount: 0,
          cost: Number.NEGATIVE_INFINITY,
        },
      ],
    })

    const detail = evalRunView(ipcFrame(table))
    expect(detail.cost).toBeNull()
    expect(detail.primaryMetric?.meanScore).toBeNull()
    expect(detail.cases[0]?.matched).toBe(true)
    expect(detail.cases[1]?.matched).toBe(false)
    expect(detail.cases[0]?.results[0]?.cost).toBeNull()
    expect(detail.cases[0]?.results[0]?.grades[0]?.score).toBeNull()
    expect(detail.cases[0]?.results[0]?.steps[0]?.cost).toBeNull()
  })

  it('decodes repeat, pass@1/pass^k/pass@k, and metric provenance fields on EvalRunSummary', () => {
    const table = evalRunSummariesTable([
      {
        id: '33333333-3333-3333-3333-333333333333',
        evaluation: 'orca-bench-rca',
        name: 'partial-repeat-run',
        source: 'harbor',
        observedTimestamp: 1_700_000_500_000_000_000n,
        duration: 12_500_000_000n,
        storedDuration: null,
        computedDuration: 12_500_000_000n,
        durationSource: 'computed',
        totalCost: 0.75,
        storedCost: 0.75,
        computedCost: 0.71,
        costSource: 'stored',
        costCurrency: 'USD',
        caseCount: 10,
        resultCount: 24,
        repeatCount: null,
        minRepeats: 1,
        maxRepeats: 3,
        repeatScope: 'partial',
        passedCount: 6,
        failedCount: 3,
        errorCount: 1,
        gradedCaseCount: 9,
        ungradedCaseCount: 1,
        unrunCaseCount: 0,
        gradedResultCount: 22,
        ungradedResultCount: 2,
        errorResultCount: 1,
        hasPassRule: true,
        hasError: true,
        passRate: 0.6667,
        passAt1: 0.72,
        passPowK: 0.6667,
        passAtK: 0.8889,
        toolCallCount: 42,
        hasToolError: false,
      },
    ])

    const [summary] = evalRunSummaries(ipcFrame(table))
    expect(summary).toMatchObject({
      id: '33333333-3333-3333-3333-333333333333',
      storedDuration: null,
      computedDuration: 12_500_000_000n,
      durationSource: 'computed',
      storedCost: 0.75,
      computedCost: 0.71,
      costSource: 'stored',
      minRepeats: 1,
      maxRepeats: 3,
      repeatScope: 'partial',
      gradedCaseCount: 9,
      ungradedCaseCount: 1,
      unrunCaseCount: 0,
      gradedResultCount: 22,
      ungradedResultCount: 2,
      errorResultCount: 1,
      passAt1: 0.72,
      passPowK: 0.6667,
      passAtK: 0.8889,
    })
  })

  it('decodes evalDatasetOverview including empty cases lists and BigInt durations', () => {
    const table = evalDatasetOverviewTable({
      summary: {
        runCount: 4,
        modelCount: 3,
        distinctCaseCount: 2,
        totalResultCount: 16,
        partialRepeatRunCount: 1,
        ungradedResultCount: 2,
        errorResultCount: 1,
        storedCostRunCount: 3,
        computedCostRunCount: 1,
        storedDurationRunCount: 2,
        computedDurationRunCount: 2,
        meanPassAt1: 0.74,
        meanPassPowK: 0.62,
        meanPassAtK: 0.85,
        medianRunCost: 1.42,
        costCurrency: 'USD',
        medianRunDuration: 14_200_000_000n,
      },
      cases: [
        {
          canonicalCaseKey: 'checkout-timeout',
          sourceCaseID: 'checkout-timeout',
          caseName: 'Checkout timeout retry loop',
          minOrdinal: 0,
          runCount: 4,
          evaluatedRunCount: 4,
          passedAllRuns: 1,
          passedAnyRuns: 2,
          failedAllRuns: 2,
          errorRuns: 1,
          totalTrials: 12,
          passedTrials: 4,
          failedTrials: 6,
          errorTrials: 2,
          ungradedTrials: 0,
          passAt1: 0.3333,
          passPowK: 0.25,
          passAtK: 0.5,
          meanScore: 0.4,
          meanCost: 0.24,
          costCurrency: 'USD',
          meanDuration: 9_800_000_000n,
          meanToolCalls: 6.5,
        },
      ],
    })

    const overview = evalDatasetOverview(ipcFrame(table))
    expect(overview.summary).toMatchObject({
      runCount: 4,
      modelCount: 3,
      distinctCaseCount: 2,
      partialRepeatRunCount: 1,
      meanPassAt1: 0.74,
      meanPassPowK: 0.62,
      meanPassAtK: 0.85,
      medianRunCost: 1.42,
      costCurrency: 'USD',
      medianRunDuration: 14_200_000_000n,
    })
    expect(overview.cases).toHaveLength(1)
    expect(overview.cases[0]).toMatchObject({
      canonicalCaseKey: 'checkout-timeout',
      sourceCaseID: 'checkout-timeout',
      caseName: 'Checkout timeout retry loop',
      minOrdinal: 0,
      runCount: 4,
      errorRuns: 1,
      passAt1: 0.3333,
      passPowK: 0.25,
      passAtK: 0.5,
      meanCost: 0.24,
      meanDuration: 9_800_000_000n,
      meanToolCalls: 6.5,
    })

    const emptyOverview = evalDatasetOverview(
      ipcFrame(
        evalDatasetOverviewTable({
          summary: {
            runCount: 0,
          },
          cases: [],
        })
      )
    )
    expect(emptyOverview.summary.runCount).toBe(0)
    expect(emptyOverview.summary.medianRunDuration).toBeNull()
    expect(emptyOverview.cases).toEqual([])
  })

  it('decodes evalDatasetCaseOutcomes with Variant metadata and run outcomes', () => {
    const table = evalDatasetCaseOutcomesTable({
      canonicalCaseKey: 'checkout-timeout',
      sourceCaseID: 'checkout-timeout',
      caseName: 'Checkout timeout retry loop',
      inputPreview: 'Investigate gateway 504 spikes on /checkout',
      metadata: {
        kind: 'map',
        value: [{ key: 'tier', value: { kind: 'string', value: 'p0' } }],
      },
      outcomes: [
        {
          runID: 'run-1',
          runName: 'claude-sonnet-4-6',
          model: 'claude-sonnet-4-6',
          agent: 'claude-code',
          promptVariant: 'v2',
          caseID: 'case-run-1',
          trialCount: 3,
          passedTrials: 2,
          failedTrials: 1,
          errorTrials: 1,
          ungradedTrials: 0,
          passedAll: false,
          passedAny: true,
          meanScore: 0.67,
          cost: 0.18,
          costCurrency: 'USD',
          duration: 6_400_000_000n,
          toolCallCount: 4,
          firstErrorMessage: 'context deadline exceeded',
        },
      ],
    })

    const detail = evalDatasetCaseOutcomes(ipcFrame(table))
    expect(detail.canonicalCaseKey).toBe('checkout-timeout')
    expect(detail.sourceCaseID).toBe('checkout-timeout')
    expect(detail.caseName).toBe('Checkout timeout retry loop')
    expect(detail.inputPreview).toBe(
      'Investigate gateway 504 spikes on /checkout'
    )
    expect(detail.metadata).toMatchObject({
      kind: 'map',
      value: [{ key: 'tier', value: { kind: 'string', value: 'p0' } }],
    })
    expect(detail.outcomes).toHaveLength(1)
    expect(detail.outcomes[0]).toMatchObject({
      runID: 'run-1',
      runName: 'claude-sonnet-4-6',
      caseID: 'case-run-1',
      trialCount: 3,
      passedTrials: 2,
      failedTrials: 1,
      errorTrials: 1,
      passedAll: false,
      passedAny: true,
      cost: 0.18,
      duration: 6_400_000_000n,
      firstErrorMessage: 'context deadline exceeded',
    })
  })

  it('decodes evalStepErrorFacets and optional errorPatternKey on evalCaseDetail steps', () => {
    const facetsTable = evalStepErrorFacetsTable({
      totalFailingSteps: 3,
      totalAffectedCases: 2,
      toolFacets: [
        {
          kind: 'tool',
          name: 'grafana_query_prometheus',
          rawName: 'grafana_query_prometheus',
          stepCount: 2,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 1,
          sampleTraceId: 'trace-1',
          sampleSpanId: 'span-1',
        },
        {
          kind: 'model',
          name: 'model',
          rawName: null,
          stepCount: 1,
          resultCount: 1,
          caseCount: 1,
          runCount: 1,
          tracedStepCount: 0,
          sampleTraceId: null,
          sampleSpanId: null,
        },
      ],
      errorPatterns: [
        {
          patternKey: 'timeout after <n>ms',
          displayPattern: 'timeout after <n>…',
          normalizedPattern:
            'timeout after <n>ms with distinct canonical suffix beyond char 88',
          sampleMessage: 'timeout after 5000ms',
          stepCount: 3,
          resultCount: 2,
          caseCount: 2,
          runCount: 1,
          tracedStepCount: 1,
          sampleTraceId: 'trace-1',
          sampleSpanId: 'span-1',
        },
      ],
      matches: [
        {
          runID: 'run-1',
          caseID: 'case-1',
          compareKey: 'checkout-timeout',
          resultID: 'res-1',
          stepKind: 'tool',
          stepName: 'grafana_query_prometheus',
          patternKey: 'timeout after <n>ms',
          hitCount: 2,
          firstStepID: 'step-2',
          firstStepOrder: 2,
          firstTraceId: 'trace-1',
          firstSpanId: 'span-1',
        },
      ],
    })

    const facets = evalStepErrorFacets(ipcFrame(facetsTable))
    expect(facets.totalFailingSteps).toBe(3)
    expect(facets.totalAffectedCases).toBe(2)
    expect(facets.toolFacets[0]).toMatchObject({
      kind: 'tool',
      name: 'grafana_query_prometheus',
      rawName: 'grafana_query_prometheus',
      stepCount: 2,
      resultCount: 2,
      caseCount: 2,
      runCount: 1,
      tracedStepCount: 1,
      sampleTraceId: 'trace-1',
      sampleSpanId: 'span-1',
    })
    expect(facets.toolFacets[1]).toMatchObject({
      kind: 'model',
      name: 'model',
      rawName: null,
      stepCount: 1,
    })
    expect(facets.errorPatterns[0]).toMatchObject({
      patternKey: 'timeout after <n>ms',
      displayPattern: 'timeout after <n>…',
      normalizedPattern:
        'timeout after <n>ms with distinct canonical suffix beyond char 88',
      sampleMessage: 'timeout after 5000ms',
      caseCount: 2,
    })
    expect(facets.matches[0]).toMatchObject({
      runID: 'run-1',
      caseID: 'case-1',
      compareKey: 'checkout-timeout',
      resultID: 'res-1',
      stepKind: 'tool',
      stepName: 'grafana_query_prometheus',
      patternKey: 'timeout after <n>ms',
      hitCount: 2,
      firstStepID: 'step-2',
      firstStepOrder: 2,
      firstTraceId: 'trace-1',
      firstSpanId: 'span-1',
    })

    const emptyFacets = evalStepErrorFacets(
      ipcFrame(evalStepErrorFacetsTable())
    )
    expect(emptyFacets.totalFailingSteps).toBe(0)
    expect(emptyFacets.toolFacets).toEqual([])
    expect(emptyFacets.errorPatterns).toEqual([])
    expect(emptyFacets.matches).toEqual([])

    const caseDetail = evalCaseDetail(
      ipcFrame(
        evalCaseDetailTable({
          case: {
            id: 'case-1',
            sourceCaseID: 'case-1',
            name: 'case-1',
          },
          runs: [
            {
              runID: 'run-1',
              evaluation: 'eval-1',
              name: 'run-1',
              source: 'harbor',
              caseID: 'case-1',
              observedTimestamp: 1_000n,
              caseFound: true,
              hasError: true,
              toolCallCount: 1,
              hasToolError: true,
            },
          ],
          results: [
            {
              runID: 'run-1',
              id: 'res-1',
              caseID: 'case-1',
              hasError: true,
              toolCallCount: 1,
              hasToolError: true,
            },
          ],
          grades: [],
          steps: [
            {
              runID: 'run-1',
              id: 'step-1',
              resultID: 'res-1',
              caseID: 'case-1',
              ordinal: 1,
              kind: 'model',
              name: 'gpt-5',
              hasError: false,
              inputPreview: null,
              toolCallCount: 0,
            },
            {
              runID: 'run-1',
              id: 'step-2',
              resultID: 'res-1',
              caseID: 'case-1',
              ordinal: 2,
              kind: 'tool',
              name: 'grafana_query_prometheus',
              hasError: true,
              errorMessage: 'timeout after 5000ms',
              errorPatternKey: 'timeout after <n>ms',
              inputPreview: '{query: "rate(http_requests_total[5m])"}',
              toolCallCount: 1,
            },
          ],
        })
      )
    )
    expect(
      caseDetail.casesByRunID.get('run-1')!.results[0]!.steps[0]!.inputPreview
    ).toBeNull()
    expect(
      caseDetail.casesByRunID.get('run-1')!.results[0]!.steps[1]!
        .errorPatternKey
    ).toBe('timeout after <n>ms')
    expect(
      caseDetail.casesByRunID.get('run-1')!.results[0]!.steps[1]!.inputPreview
    ).toBe('{query: "rate(http_requests_total[5m])"}')
  })

  it('decodes local annotations, compareKey, and stored/local facets across summaries, run view, and case detail', () => {
    const summaryTable = evalRunSummariesTable([
      {
        id: 'run-ann-1',
        evaluation: 'orca-bench',
        name: 'baseline',
        source: 'harbor',
        observedTimestamp: 100n,
        caseCount: 2,
        resultCount: 2,
        passedCount: 1,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        toolCallCount: 3,
        hasToolError: false,
        localTags: ['smoke', 'candidate'],
        localNote: 'Baseline triage summary',
        taggedCaseCount: 2,
        availableLocalTags: [
          { tag: 'flaky', count: 2 },
          { tag: 'smoke', count: 1 },
        ],
      },
    ])
    const [decodedSummary] = evalRunSummaries(ipcFrame(summaryTable))
    expect(decodedSummary?.localTags).toEqual(['smoke', 'candidate'])
    expect(decodedSummary?.localNote).toBe('Baseline triage summary')
    expect(decodedSummary?.taggedCaseCount).toBe(2)
    expect(decodedSummary?.availableLocalTags).toEqual([
      { tag: 'flaky', count: 2 },
      { tag: 'smoke', count: 1 },
    ])

    const viewTable = evalRunViewTable({
      run: {
        id: 'run-ann-1',
        evaluation: 'orca-bench',
        name: 'baseline',
        source: 'harbor',
        observedTimestamp: 100n,
        caseCount: 1,
        resultCount: 1,
        passedCount: 0,
        failedCount: 1,
        hasPassRule: true,
        hasError: false,
        toolCallCount: 1,
        hasToolError: false,
        localTags: ['candidate'],
        localNote: 'Run note',
        taggedCaseCount: 1,
        availableLocalTags: [{ tag: 'flaky', count: 1 }],
      },
      comparableRunIDs: [],
      graders: ['reward'],
      storedFacets: [
        { key: 'difficulty', value: 'hard', count: 1 },
        { key: 'category', value: 'concurrency', count: 1 },
      ],
      localTagFacets: [{ tag: 'flaky', count: 1 }],
      cases: [
        {
          id: 'c-internal',
          sourceCaseID: 'case-alpha',
          compareKey: 'case-alpha',
          name: 'Case Alpha',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
          localTags: ['flaky', 'bad grader'],
          localNote: 'Timeout spikes under lock',
        },
      ],
      results: [
        {
          id: 'res-1',
          caseID: 'c-internal',
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      grades: [],
      steps: [],
    })
    const decodedView = evalRunView(ipcFrame(viewTable))
    expect(decodedView.localTags).toEqual(['candidate'])
    expect(decodedView.localNote).toBe('Run note')
    expect(decodedView.taggedCaseCount).toBe(1)
    expect(decodedView.availableLocalTags).toEqual([{ tag: 'flaky', count: 1 }])
    expect(decodedView.storedFacets).toEqual([
      { key: 'difficulty', value: 'hard', count: 1 },
      { key: 'category', value: 'concurrency', count: 1 },
    ])
    expect(decodedView.localTagFacets).toEqual([{ tag: 'flaky', count: 1 }])
    expect(decodedView.cases[0]?.compareKey).toBe('case-alpha')
    expect(decodedView.cases[0]?.localTags).toEqual(['flaky', 'bad grader'])
    expect(decodedView.cases[0]?.localNote).toBe('Timeout spikes under lock')

    const caseDetailTable = evalCaseDetailTable({
      case: {
        id: 'c-internal',
        sourceCaseID: 'case-alpha',
        compareKey: 'case-alpha',
        name: 'Case Alpha',
        localTags: ['flaky'],
        localNote: 'Verify retry backoff',
      },
      runs: [
        {
          runID: 'run-ann-1',
          evaluation: 'orca-bench',
          name: 'baseline',
          source: 'harbor',
          caseID: 'c-internal',
          observedTimestamp: 100n,
          caseFound: true,
          hasError: false,
          toolCallCount: 1,
          hasToolError: false,
        },
      ],
      results: [],
      grades: [],
      steps: [],
    })
    const decodedCase = evalCaseDetail(ipcFrame(caseDetailTable))
    expect(decodedCase.compareKey).toBe('case-alpha')
    expect(decodedCase.localTags).toEqual(['flaky'])
    expect(decodedCase.localNote).toBe('Verify retry backoff')
    expect(decodedCase.casesByRunID.get('run-ann-1')?.compareKey).toBe(
      'case-alpha'
    )
    expect(decodedCase.casesByRunID.get('run-ann-1')?.localTags).toEqual([
      'flaky',
    ])
    expect(decodedCase.casesByRunID.get('run-ann-1')?.localNote).toBe(
      'Verify retry backoff'
    )
  })
})
