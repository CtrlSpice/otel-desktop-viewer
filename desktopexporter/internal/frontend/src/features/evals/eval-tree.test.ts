import { describe, expect, it, vi } from 'vitest'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalRunSummary,
  EvalStep,
} from '@/types/eval-types'
import { telemetryAPI } from '@/services/telemetry-service'
import { arrowResponse } from '@/test/fixtures/arrow-fixtures'
import {
  evalRunSummariesTable,
  evalRunViewTable,
  type EvalSummarySeed,
} from '@/test/fixtures/eval-arrow-fixtures'
import {
  compareEvalRuns,
  costColumnHeaderLabel,
  evalCardBadgeIsError,
  evalCardBadgeText,
  evalCardBadgeTitle,
  evalCardDatasetLine,
  evalCardDot,
  evalHeaderSubmeta,
  evalRunDisplayName,
  evalRunDisplayNames,
  evalRunModelQualifier,
  formatCompareRunTitle,
  formatEvalCompactDuration,
  formatEvalCost,
  formatEvalTokens,
  resolveRunCurrencyMode,
} from './eval-format'
import {
  buildBarcodeSlots,
  buildCombinedErrorTicks,
  buildPhaseCapsules,
  buildPhaseErrorTicks,
  findFirstFailedResultAndTurn,
  resolvePrimaryFailedChildStepID,
  computeStepsRulerAxis,
  findClosestVisibleStepID,
  formatAttributeValueBodyPreview,
  formatEvalTurnRowLabel,
  formatStepRangeCell,
  resolveAncestorTurnIDs,
  resolveEvalStepTree,
  resolveToolStepInputPreview,
  resolveTurnGroupForStep,
  resolveTurnRowInputPreview,
  stepIconLabel,
  summarizeEvalTurnMetrics,
  toolStepPreviewDescription,
} from './eval-steps'
import {
  EMPTY_GRADER_CELL,
  MAX_EXPAND_ALL_STEPS,
  buildEvalColumnCatalog,
  defaultEvalTreeSortDirection,
  sortEvalCaseResults,
  buildEvalTreeRows,
  buildRowColumnSpans,
  buildTreeConnectorMeta,
  caseOutcomeDot,
  columnOptionsForPicker,
  computeCaseGraderCell,
  computeCasePassPowKCell,
  computeEvalRunFooterTotals,
  computeResultGraderCell,
  computeTreeAriaPositions,
  countCasesSteps,
  defaultEvalTreeSort,
  evalColumnOverrideToken,
  evalTreeRowDotColor,
  expandableTreeKeys,
  filterEvalRunCases,
  graderHasPassRule,
  hasEvalRunRepeats,
  isFailedTestCase,
  parseEvalToggleKey,
  parseStoredEvalTableColumns,
  readStoredEvalTableColumns,
  resultOutcomeDot,
  resultTurnCount,
  resolveTreeRowKeyAction,
  sortEvalCases,
  writeStoredEvalTableColumns,
} from './eval-tree'
import {
  collectLocalAnnotationFacets,
  collectRunStoredFacets,
  encodeStoredFacetKey,
  normalizeEvalNoteDraft,
  normalizeEvalTagDraft,
} from './eval-annotations'
import {
  collectEvalRunSummaryFacets,
  filterEvalRunSummaries,
  mergeSelectedRunFacetCounts,
} from './eval-run-filters'
import { resolveEvalSelection } from './Detail/eval-details'

function makeGrade(overrides: Partial<EvalGrade> = {}): EvalGrade {
  return {
    id: 'g-1',
    sourceGradeID: null,
    name: 'reward',
    rawName: 'reward',
    grader: 'verifier',
    passed: true,
    score: 1,
    explanation: null,
    traceId: null,
    spanId: null,
    observedTimestamp: null,
    extras: null,
    ...overrides,
  }
}

function makeStep(overrides: Partial<EvalStep> = {}): EvalStep {
  return {
    id: 's-1',
    sourceStepID: null,
    ordinal: 0,
    kind: 'model',
    name: 'gpt-5',
    status: 'ok',
    errorMessage: null,
    hasError: false,
    input: null,
    output: null,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: null,
    inputTokens: null,
    outputTokens: null,
    totalTokens: null,
    cost: null,
    costCurrency: null,
    traceId: null,
    spanId: null,
    extras: null,
    ...overrides,
  }
}

function makeResult(overrides: Partial<EvalResult> = {}): EvalResult {
  return {
    id: 'r-1',
    caseID: 'c-1',
    sourceResultID: null,
    repeatIndex: 0,
    ordinal: 0,
    status: 'passed',
    errorMessage: null,
    hasError: false,
    output: null,
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: null,
    endTime: null,
    duration: 48_000_000_000n,
    inputTokens: 15_000n,
    outputTokens: 6_400n,
    totalTokens: 21_400n,
    cost: 0.12,
    costCurrency: 'USD',
    traceId: null,
    spanId: null,
    extras: null,
    toolCallCount: 0,
    hasToolError: false,
    grades: [makeGrade()],
    steps: [],
    ...overrides,
  }
}

function makeCase(overrides: Partial<EvalCase> = {}): EvalCase {
  return {
    id: 'c-1',
    sourceCaseID: 'checkout-500',
    ordinal: 0,
    name: 'checkout-500-spike',
    input: { kind: 'string', value: 'Investigate 500s' },
    target: null,
    metadata: {
      kind: 'map',
      value: [
        { key: 'service', value: { kind: 'string', value: 'checkout-api' } },
        { key: 'severity', value: { kind: 'string', value: 'sev-1' } },
      ],
    },
    hasError: false,
    toolCallCount: 0,
    hasToolError: false,
    results: [makeResult()],
    ...overrides,
  }
}

function makeSummary(overrides: Partial<EvalRunSummary> = {}): EvalRunSummary {
  return {
    id: 'run-1',
    dataset: 'orca-bench-rca',
    name: 'gpt-5 + desktop-viewer',
    source: 'harbor',
    sourceEvalID: 'hb-1',
    model: 'gpt-5',
    agent: 'codex-cli',
    promptVariant: null,
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: 1_700_000_000_000_000_000n,
    endTime: 1_700_000_198_000_000_000n,
    duration: 198_000_000_000n,
    inputTokens: 80_000n,
    outputTokens: 27_900n,
    totalTokens: 107_900n,
    cost: 0.58,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: 5,
    resultCount: 5,
    repeatCount: null,
    passedCount: 4,
    failedCount: 1,
    hasPassRule: true,
    hasError: false,
    toolCallCount: 45,
    hasToolError: true,
    primaryMetric: { name: 'reward', meanScore: 0.71 },
    ...overrides,
  }
}

describe('eval-format pure presentation helpers', () => {
  it('computes Run card dots and badges across pass, mixed, crashed, repeated, and unscored runs', () => {
    const allPass = makeSummary({
      caseCount: 20,
      passedCount: 20,
      failedCount: 0,
      hasPassRule: true,
    })
    expect(evalCardDot(allPass)).toBe('pass')
    expect(evalCardBadgeIsError(allPass)).toBe(false)
    expect(evalCardBadgeText(allPass)).toBe('[100% · 20/20]')
    expect(evalCardBadgeTitle(allPass)).toBeUndefined()

    const mixedRepeats = makeSummary({
      caseCount: 5,
      passedCount: 2,
      failedCount: 1,
      repeatCount: 3,
      hasPassRule: true,
    })
    expect(evalCardDot(mixedRepeats)).toBe('fail')
    expect(evalCardBadgeIsError(mixedRepeats)).toBe(false)
    expect(evalCardBadgeText(mixedRepeats)).toBe('[40% · 2/5]')
    expect(evalCardBadgeTitle(mixedRepeats)).toBe('2/5 passed · 3 repeats')

    const zeroPass = makeSummary({
      caseCount: 5,
      passedCount: 0,
      failedCount: 5,
      hasPassRule: true,
    })
    expect(evalCardDot(zeroPass)).toBe('fail')
    expect(evalCardBadgeIsError(zeroPass)).toBe(true)
    expect(evalCardBadgeText(zeroPass)).toBe('[0% · 0/5]')

    const emptyFail = makeSummary({
      caseCount: 0,
      passedCount: 0,
      failedCount: 0,
      hasPassRule: true,
      hasError: true,
      primaryMetric: null,
    })
    expect(evalCardBadgeIsError(emptyFail)).toBe(true)
    expect(evalCardBadgeText(emptyFail)).toBe('[Fail]')

    const crashedUnscored = makeSummary({
      caseCount: 5,
      passedCount: 0,
      failedCount: 5,
      hasPassRule: false,
      hasError: true,
      primaryMetric: null,
    })
    expect(evalCardDot(crashedUnscored)).toBe('fail')
    expect(evalCardBadgeIsError(crashedUnscored)).toBe(false)
    expect(evalCardBadgeText(crashedUnscored)).toBe('[5 cases]')

    const summaryOnlyCrash = makeSummary({
      caseCount: 0,
      passedCount: 0,
      failedCount: 0,
      hasPassRule: false,
      hasError: true,
      primaryMetric: null,
    })
    expect(evalCardBadgeIsError(summaryOnlyCrash)).toBe(true)

    const numericLeaderboard = makeSummary({
      caseCount: 50,
      passedCount: 0,
      failedCount: 0,
      hasPassRule: false,
      hasError: false,
      primaryMetric: { name: 'acc', meanScore: 0.74 },
    })
    expect(evalCardDot(numericLeaderboard)).toBe('none')
    expect(evalCardBadgeIsError(numericLeaderboard)).toBe(false)
    expect(evalCardBadgeText(numericLeaderboard)).toBe('[0.74 acc | 50 cases]')

    const plannedRepeated = makeSummary({
      caseCount: 5,
      passedCount: 0,
      failedCount: 0,
      repeatCount: 3,
      hasPassRule: false,
      hasError: false,
      primaryMetric: null,
    })
    expect(evalCardDot(plannedRepeated)).toBe('none')
    expect(evalCardBadgeIsError(plannedRepeated)).toBe(false)
    expect(evalCardBadgeText(plannedRepeated)).toBe('[5 cases]')
    expect(evalCardBadgeTitle(plannedRepeated)).toBe('5 cases · 3 repeats')
  })

  it('formats Dataset lines, header submeta, tokens, and currencies without inventing fields', () => {
    expect(
      evalCardDatasetLine(
        makeSummary({
          dataset: 'checkout-triage',
          model: null,
          agent: null,
          promptVariant: 'v2-prompt',
        })
      )
    ).toBe('checkout-triage · v2-prompt')
    expect(
      evalCardDatasetLine(
        makeSummary({
          dataset: 'checkout-triage',
          model: 'gpt-5',
          agent: null,
          promptVariant: 'v2-prompt',
        })
      )
    ).toBe('checkout-triage · gpt-5 · v2-prompt')
    expect(
      evalCardDatasetLine(
        makeSummary({
          name: 'gpt-5',
          dataset: 'cybench',
          model: 'gpt-5',
          agent: null,
          promptVariant: null,
        })
      )
    ).toBe('cybench')
    expect(
      evalCardDatasetLine(
        makeSummary({
          name: '  gpt-5  ',
          dataset: 'orca-bench-rca',
          model: 'gpt-5',
          agent: 'codex-cli',
        })
      )
    ).toBe('orca-bench-rca · codex-cli')
    expect(
      evalHeaderSubmeta(
        makeSummary({
          dataset: 'orca-bench-rca',
          model: 'gpt-5',
          agent: null,
          promptVariant: null,
        })
      )
    ).toBe('orca-bench-rca · gpt-5')
    expect(
      evalHeaderSubmeta(
        makeSummary({
          dataset: 'tasks',
          model: 'gpt-5.4-nano',
          agent: 'o11y-bench',
          repeatCount: 3,
        })
      )
    ).toBe('tasks · gpt-5.4-nano · o11y-bench · 3 repeats')
    expect(
      evalHeaderSubmeta(
        makeSummary({
          dataset: 'tasks',
          model: 'gpt-5.4-nano',
          agent: 'o11y-bench',
          repeatScope: 'partial',
        })
      )
    ).toBe('tasks · gpt-5.4-nano · o11y-bench · partial repeats')
    expect(
      evalCardDatasetLine(
        makeSummary({
          dataset: 'tasks',
          model: 'gpt-5.4-nano',
          agent: 'o11y-bench',
          repeatCount: 3,
        })
      )
    ).toBe('tasks · gpt-5.4-nano · o11y-bench')

    expect(formatEvalTokens(null)).toBe('')
    expect(formatEvalTokens(420n)).toBe('420')
    expect(formatEvalTokens(21_400n)).toBe('21.4k')
    expect(formatEvalTokens(1_500_000n)).toBe('1.50M')

    expect(costColumnHeaderLabel({ kind: 'single', currency: 'USD' })).toBe(
      'Cost · USD'
    )
    expect(costColumnHeaderLabel({ kind: 'mixed' })).toBe('Cost')
    expect(
      formatEvalCost(0.12, 'USD', { kind: 'single', currency: 'USD' })
    ).toBe('$0.1200')
    expect(
      formatEvalCost(0.0081, 'USD', { kind: 'single', currency: 'USD' })
    ).toBe('$0.0081')
    expect(formatEvalCost(0, 'USD', { kind: 'single', currency: 'USD' })).toBe(
      '$0.0000'
    )
    expect(
      formatEvalCost(0.12, 'EUR', { kind: 'single', currency: 'EUR' })
    ).toBe('0.1200')
    expect(formatEvalCost(0.12, 'EUR', { kind: 'mixed' })).toBe('0.1200 EUR')
    expect(formatEvalCost(0.12, null, { kind: 'none' })).toBe('0.1200')
  })

  it('sorts Runs by started, dataset, duration, and pass rate with missing values last', () => {
    const older = makeSummary({
      id: 'a',
      dataset: 'zeta',
      startTime: 100n,
      duration: 50n,
      passedCount: 1,
      caseCount: 5,
    })
    const newer = makeSummary({
      id: 'b',
      dataset: 'alpha',
      startTime: 200n,
      duration: 10n,
      passedCount: 4,
      caseCount: 5,
    })
    const noDur = makeSummary({
      id: 'c',
      dataset: 'beta',
      startTime: 300n,
      duration: null,
      hasPassRule: false,
      primaryMetric: null,
    })

    const byStartedDesc = [older, newer, noDur].sort((l, r) =>
      compareEvalRuns(l, r, 'started', 'desc')
    )
    expect(byStartedDesc.map(r => r.id)).toEqual(['c', 'b', 'a'])

    const byDurationAsc = [noDur, older, newer].sort((l, r) =>
      compareEvalRuns(l, r, 'duration', 'asc')
    )
    expect(byDurationAsc.map(r => r.id)).toEqual(['b', 'a', 'c'])

    const byPassRateDesc = [noDur, older, newer].sort((l, r) =>
      compareEvalRuns(l, r, 'passRate', 'desc')
    )
    expect(byPassRateDesc.map(r => r.id)).toEqual(['b', 'a', 'c'])
  })

  it('keeps stored run names verbatim and formats model qualifiers without timestamp swapping', () => {
    const harborSonnet = makeSummary({
      id: 'run-sonnet',
      dataset: 'orca-bench/orca-bench',
      name: '2026-05-05__04-10-26',
      model: 'anthropic-claude-4.6-sonnet',
      agent: 'terminus-2',
    })
    const harborIso = makeSummary({
      id: 'run-iso',
      dataset: 'orca-bench/orca-bench',
      name: '2026-05-06T01:02:03.456Z',
      model: 'anthropic-claude-4.6-sonnet',
      agent: 'terminus-2',
    })
    const harborSpaceNoModel = makeSummary({
      id: 'run-nomodel',
      name: '2026-05-07 08:09:10',
      model: '   ',
    })
    const humanNamed = makeSummary({
      id: 'run-custom',
      dataset: 'orca-bench/orca-bench',
      name: 'sonnet baseline',
      model: 'anthropic-claude-4.6-sonnet',
      agent: 'terminus-2',
    })
    const nameMatchesModel = makeSummary({
      id: 'run-same',
      dataset: 'orca-bench/orca-bench',
      name: '  gpt-5  ',
      model: 'gpt-5',
      agent: null,
    })

    expect(evalRunDisplayName(harborSonnet)).toBe('2026-05-05__04-10-26')
    expect(evalRunDisplayName(harborIso)).toBe('2026-05-06T01:02:03.456Z')
    expect(evalRunDisplayName(harborSpaceNoModel)).toBe('2026-05-07 08:09:10')
    expect(evalRunDisplayName(humanNamed)).toBe('sonnet baseline')

    expect(evalCardDatasetLine(harborSonnet)).toBe(
      'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
    )
    expect(evalHeaderSubmeta(harborSonnet)).toBe(
      'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
    )
    expect(evalHeaderSubmeta(humanNamed)).toBe(
      'orca-bench/orca-bench · anthropic-claude-4.6-sonnet · terminus-2'
    )

    expect(evalRunModelQualifier(harborSonnet)).toBe(
      'anthropic-claude-4.6-sonnet'
    )
    expect(evalRunModelQualifier(harborSpaceNoModel)).toBeNull()
    expect(evalRunModelQualifier(nameMatchesModel)).toBeNull()
    expect(
      evalRunModelQualifier({ name: '2026-12-09__glm-5', model: 'glm-5' })
    ).toBeNull()
    expect(
      evalRunModelQualifier({
        name: '2026-12-09__sonnet-4.6',
        model: 'anthropic-claude-4.6-sonnet',
      })
    ).toBeNull()
    expect(
      evalRunModelQualifier({
        name: '2026-12-09__opus-4.7',
        model: 'anthropic-claude-opus-4.7',
      })
    ).toBeNull()
    expect(
      evalRunModelQualifier({
        name: '2026-12-09__claude',
        model: 'claude',
      })
    ).toBeNull()
    expect(
      evalRunModelQualifier({
        name: 'baseline-run',
        model: 'gpt-5',
      })
    ).toBe('gpt-5')
    expect(
      evalRunModelQualifier({
        name: 'baseline-run',
        model: 'claude',
      })
    ).toBe('claude')
    expect(
      formatCompareRunTitle(
        '2026-05-05__04-10-26',
        'anthropic-claude-4.6-sonnet',
        true
      )
    ).toBe('2026-05-05__04-10-26 · anthropic-claude-4.6-sonnet · base')
    expect(formatCompareRunTitle('gpt-5', null, false)).toBe('gpt-5')

    const verbatim = evalRunDisplayNames([harborSonnet, harborIso, humanNamed])
    expect(verbatim.get('run-sonnet')).toBe('2026-05-05__04-10-26')
    expect(verbatim.get('run-iso')).toBe('2026-05-06T01:02:03.456Z')
    expect(verbatim.get('run-custom')).toBe('sonnet baseline')
  })
})

describe('eval-tree unified outline tree calculations', () => {
  const passCase = makeCase({
    id: 'c-pass',
    ordinal: 0,
    name: 'checkout-500-spike',
    toolCallCount: 2,
    hasToolError: false,
    results: [
      makeResult({
        id: 'r-pass',
        caseID: 'c-pass',
        toolCallCount: 2,
        grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
        steps: [
          makeStep({
            id: 's-1',
            ordinal: 0,
            kind: 'model',
            name: 'gpt-5',
            duration: 14_000_000_000n,
            totalTokens: 6_800n,
            cost: 0.04,
            costCurrency: 'USD',
          }),
          makeStep({
            id: 's-2',
            ordinal: 1,
            kind: 'tool',
            name: 'search_traces',
            duration: null,
            hasError: false,
          }),
          makeStep({
            id: 's-3',
            ordinal: 2,
            kind: 'tool',
            name: 'get_span_logs',
            duration: null,
            hasError: true,
          }),
          makeStep({
            id: 's-4',
            ordinal: 3,
            kind: 'observation',
            name: 'env_feedback',
            duration: null,
          }),
        ],
      }),
    ],
  })

  const fractionalCase = makeCase({
    id: 'c-frac',
    ordinal: 1,
    name: 'rubric-half-credit',
    results: [
      makeResult({
        id: 'r-frac',
        caseID: 'c-frac',
        status: 'completed',
        grades: [makeGrade({ name: 'reward', score: 0.5, passed: null })],
      }),
    ],
  })

  const repeatedCase = makeCase({
    id: 'c-rep',
    ordinal: 2,
    name: 'payment-retry-storm',
    toolCallCount: 1,
    results: [
      makeResult({
        id: 'r-rep-1',
        caseID: 'c-rep',
        repeatIndex: 0,
        toolCallCount: 1,
        grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
        steps: [
          makeStep({
            id: 's-rep-tool',
            ordinal: 0,
            kind: 'tool',
            name: 'retry_probe',
          }),
        ],
      }),
      makeResult({
        id: 'r-rep-2',
        caseID: 'c-rep',
        repeatIndex: 1,
        status: 'completed',
        grades: [makeGrade({ name: 'reward', score: 0.5, passed: null })],
      }),
      makeResult({
        id: 'r-rep-3',
        caseID: 'c-rep',
        repeatIndex: 2,
        grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
      }),
    ],
  })

  const failCase = makeCase({
    id: 'c-fail',
    ordinal: 3,
    name: 'coredns-upstream-drop',
    hasError: true,
    toolCallCount: 1,
    hasToolError: true,
    results: [
      makeResult({
        id: 'r-fail',
        caseID: 'c-fail',
        status: 'error',
        hasError: true,
        toolCallCount: 1,
        hasToolError: true,
        grades: [makeGrade({ name: 'reward', score: 0, passed: false })],
      }),
    ],
  })

  const unscoredCase = makeCase({
    id: 'c-unrun',
    ordinal: 4,
    name: 'planned-unrun',
    results: [],
  })

  const runDetail: EvalRunDetail = {
    ...makeSummary({
      caseCount: 5,
      passedCount: 1,
      failedCount: 1,
      toolCallCount: 4,
      hasToolError: true,
    }),
    traceId: null,
    spanId: null,
    config: null,
    metadata: null,
    graders: ['reward'],
    comparableRunIDs: [],
    cases: [passCase, fractionalCase, repeatedCase, failCase, unscoredCase],
  }

  it('formats grader cells cleanly without Partial and keeps repeat child rows dotless', () => {
    const passCell = computeCaseGraderCell(passCase, 'reward', true)
    expect(passCell.dot).toBe('pass')
    expect(`${passCell.valueText} ${passCell.qualifier}`).toBe('1.00 (Pass)')

    const failCell = computeCaseGraderCell(failCase, 'reward', true)
    expect(failCell.dot).toBe('fail')
    expect(`${failCell.valueText} ${failCell.qualifier}`).toBe('0.00 (Fail)')

    const fracCell = computeCaseGraderCell(fractionalCase, 'reward', true)
    expect(fracCell.dot).toBe('none')
    expect(fracCell.valueText).toBe('0.50')
    expect(fracCell.qualifier).toBe('')
    expect(JSON.stringify(fracCell)).not.toContain('Partial')

    const repOuter = computeCaseGraderCell(repeatedCase, 'reward', true)
    expect(repOuter.dot).toBe('warn')
    expect(repOuter.valueText).toBe('0.83')
    expect(repOuter.qualifier).toBe('(2/3 pass)')

    const passOnlyRepeatCase = makeCase({
      id: 'c-rep-pass-only',
      results: [
        makeResult({
          id: 'r-po-1',
          grades: [makeGrade({ name: 'reward', passed: true, score: null })],
        }),
        makeResult({
          id: 'r-po-2',
          grades: [makeGrade({ name: 'reward', passed: false, score: null })],
        }),
      ],
    })
    const passOnlyRepeatCell = computeCaseGraderCell(
      passOnlyRepeatCase,
      'reward',
      true
    )
    expect(passOnlyRepeatCell.valueText).toBe('')
    expect(passOnlyRepeatCell.qualifier).toBe('1/2 pass')

    const repChild1 = computeResultGraderCell(
      repeatedCase.results[0],
      'reward',
      true
    )
    expect(repChild1.dot).toBe('none')
    expect(`${repChild1.valueText} ${repChild1.qualifier}`).toBe('1.00 (Pass)')

    const repChild2 = computeResultGraderCell(
      repeatedCase.results[1],
      'reward',
      true
    )
    expect(repChild2.dot).toBe('none')
    expect(repChild2.valueText).toBe('0.50')
    expect(repChild2.qualifier).toBe('')
  })

  it('orders Test cases by primary grader ascending (Fail -> fractional/mixed -> Pass -> unscored last)', () => {
    const sorted = sortEvalCases(
      runDetail.cases,
      defaultEvalTreeSort(runDetail),
      'reward'
    )
    expect(sorted.map(c => c.id)).toEqual([
      'c-fail',
      'c-frac',
      'c-rep',
      'c-pass',
      'c-unrun',
    ])
    expect(
      sorted.filter(c => isFailedTestCase(c, 'reward')).map(c => c.id)
    ).toEqual(['c-fail'])
  })

  it('flattens steps and repeats with exact TreeConnector flags and 1 tool call per tool step', () => {
    const rows = buildEvalTreeRows(
      runDetail,
      [passCase, repeatedCase],
      new Set()
    )
    const byId = new Map(rows.map(r => [r.id, r]))

    // Single-result case expands its 4 chronological steps at depth 1.
    const passRow = byId.get('case:c-pass')!
    expect(passRow.depth).toBe(0)
    expect(passRow.dot).toBe('pass')
    expect(evalTreeRowDotColor(passRow, '#68a5d5')).toBe(
      'var(--eval-pass-color)'
    )
    expect(passRow.tree.childrenCount).toBe(4)
    expect(passRow.toolsCell).toEqual({
      text: '2',
      hasError: false,
      subtle: false,
    })

    const modelStep = byId.get('case:c-pass:step:s-1')!
    expect(modelStep.depth).toBe(1)
    expect(modelStep.label).toBe('gpt-5')
    expect(modelStep.qualifier).toBe('')
    expect(modelStep.stepKind).toBe('model')
    expect(modelStep.stepsCell.text).toBe('')
    expect(modelStep.stepsBar).toBeNull()
    expect(modelStep.toolsCell.text).toBe('')
    expect(modelStep.dot).toBe('none')
    expect(evalTreeRowDotColor(modelStep)).toBe('var(--color-muted)')
    expect(evalTreeRowDotColor(modelStep, '#68a5d5')).toBe('#68a5d5')
    expect(modelStep.hasError).toBe(false)
    expect(modelStep.tree.childrenCount).toBe(0)
    expect(modelStep.tree.isLastChild).toBe(false)

    const okToolStep = byId.get('case:c-pass:step:s-2')!
    expect(okToolStep.toolsCell).toEqual({
      text: '1',
      hasError: false,
      subtle: true,
    })
    expect(okToolStep.qualifier).toBe('')
    expect(okToolStep.dot).toBe('none')
    expect(evalTreeRowDotColor(okToolStep)).toBe('var(--color-muted)')

    const errToolStep = byId.get('case:c-pass:step:s-3')!
    expect(errToolStep.toolsCell).toEqual({
      text: '1',
      hasError: true,
      subtle: true,
    })
    expect(errToolStep.dot).toBe('fail')
    expect(evalTreeRowDotColor(errToolStep, '#68a5d5')).toBe(
      'var(--color-error)'
    )
    expect(errToolStep.hasError).toBe(true)

    const obsStep = byId.get('case:c-pass:step:s-4')!
    expect(obsStep.toolsCell.text).toBe('')
    expect(obsStep.durationCell.text).toBe('')
    expect(obsStep.tree.isLastChild).toBe(true)

    // Repeated case expands Trial 1, Trial 2, Trial 3 at depth 1 and Trial 1's tool step at depth 2.
    const repCaseRow = byId.get('case:c-rep')!
    expect(repCaseRow.qualifier).toBe('')
    expect(repCaseRow.tree.childrenCount).toBe(3)

    const rep1Row = byId.get('case:c-rep:rep:r-rep-1')!
    expect(rep1Row.depth).toBe(1)
    expect(rep1Row.label).toBe('Trial 1')
    expect(rep1Row.dot).toBe('pass')
    expect(evalTreeRowDotColor(rep1Row)).toBe('var(--eval-pass-color)')
    expect(evalTreeRowDotColor(rep1Row, '#68a5d5')).toBe(
      'var(--eval-pass-color)'
    )
    expect(rep1Row.tree.childrenCount).toBe(1)

    const rep2Row = byId.get('case:c-rep:rep:r-rep-2')!
    expect(rep2Row.label).toBe('Trial 2')
    expect(rep2Row.dot).toBe('warn')
    expect(evalTreeRowDotColor(rep2Row)).toBe('var(--color-warning)')
    expect(evalTreeRowDotColor(rep2Row, '#68a5d5')).toBe('var(--color-warning)')

    const nestedStep = byId.get('case:c-rep:rep:r-rep-1:step:s-rep-tool')!
    expect(nestedStep.depth).toBe(2)
    expect(nestedStep.toolsCell.text).toBe('1')
    expect(nestedStep.tree.isLastChild).toBe(true)
    expect(nestedStep.tree.ancestorHasNextSibling).toEqual([true, false])

    expect(expandableTreeKeys(runDetail)).toEqual([
      'case:c-pass',
      'case:c-rep',
      'case:c-rep:rep:r-rep-1',
    ])
  })

  it('builds column catalog in locked order and computes footer totals', () => {
    const mode = resolveRunCurrencyMode(runDetail)
    const catalog = buildEvalColumnCatalog(runDetail, mode)
    expect(catalog.map(c => c.id)).toEqual([
      'steps',
      'grader:reward',
      'passPowK',
      'duration',
      'tools',
      'tokens',
      'cost',
      'meta:service',
      'meta:severity',
    ])
    expect(catalog.find(c => c.id === 'passPowK')).toMatchObject({
      kind: 'passPowK',
      label: 'Pass^k',
      group: 'graders',
      numeric: true,
      minWidth: 96,
      defaultWidth: 108,
    })
    expect(catalog.find(c => c.id === 'steps')).toMatchObject({
      numeric: true,
      minWidth: 220,
      defaultWidth: 260,
    })

    // k=1 runs without repeats omit Pass^k cleanly from the catalog.
    const k1Run: EvalRunDetail = {
      ...runDetail,
      repeatCount: 1,
      cases: runDetail.cases.filter(tc => tc.results.length <= 1),
    }
    expect(hasEvalRunRepeats(k1Run)).toBe(false)
    expect(buildEvalColumnCatalog(k1Run, mode).map(c => c.id)).not.toContain(
      'passPowK'
    )

    // Expanded step rows keep atomic step traceRef only, never inheriting run/result traceIds.
    const tracedRun: EvalRunDetail = {
      ...runDetail,
      traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      spanId: '1111111111111111',
      cases: [
        makeCase({
          id: 'c-step-trace',
          results: [
            makeResult({
              id: 'r-step-trace',
              traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
              spanId: '2222222222222222',
              steps: [
                makeStep({
                  id: 's-linked',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'query_logs',
                  traceId: 'cccccccccccccccccccccccccccccccc',
                  spanId: '3333333333333333',
                }),
                makeStep({
                  id: 's-unlinked',
                  ordinal: 1,
                  kind: 'model',
                  name: 'reason',
                  traceId: null,
                  spanId: 'orphan-span',
                }),
              ],
            }),
          ],
        }),
      ],
    }
    const tracedRows = buildEvalTreeRows(tracedRun, tracedRun.cases, new Set())
    expect(
      tracedRows.find(r => r.id === 'case:c-step-trace')?.traceRef
    ).toEqual({
      traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
      spanId: '2222222222222222',
    })
    expect(
      tracedRows.find(r => r.id === 'case:c-step-trace:step:s-linked')?.traceRef
    ).toEqual({
      traceId: 'cccccccccccccccccccccccccccccccc',
      spanId: '3333333333333333',
    })
    expect(
      tracedRows.find(r => r.id === 'case:c-step-trace:step:s-unlinked')
        ?.traceRef
    ).toBeNull()

    const pickerOpts = columnOptionsForPicker(catalog)
    expect([...new Set(pickerOpts.map(o => o.group))]).toEqual([
      'graders',
      'run fields',
      'test case metadata',
    ])

    const totals = computeEvalRunFooterTotals(runDetail, mode)
    expect(totals.caseCount).toBe(5)
    expect(totals.graderCells['grader:reward'].qualifier).toBe('(1/5 pass)')
    expect(totals.toolsCell).toEqual({
      text: '4',
      hasError: true,
      subtle: false,
    })
    expect(totals.costText).toBe('$0.7200')

    // Stored repeatIndex drives #N repeat labels even when sparse.
    const sparseRepCase = makeCase({
      id: 'c-sparse',
      results: [
        makeResult({ id: 'r-s1', repeatIndex: 1 }),
        makeResult({ id: 'r-s2', repeatIndex: 3 }),
      ],
    })
    const sparseRows = buildEvalTreeRows(
      { ...runDetail, cases: [sparseRepCase] },
      [sparseRepCase],
      new Set()
    )
    expect(
      sparseRows.filter(r => r.kind === 'repeat').map(r => r.label)
    ).toEqual(['Trial 2', 'Trial 4'])

    // Summary-only Pass/Fail drops parentheses when score is null.
    const summaryOnlyFail = computeEvalRunFooterTotals(
      {
        ...runDetail,
        cases: [],
        summaryGrades: [
          makeGrade({ name: 'reward', score: null, passed: false }),
        ],
      },
      mode
    )
    expect(summaryOnlyFail.graderCells['grader:reward'].valueText).toBe('')
    expect(summaryOnlyFail.graderCells['grader:reward'].qualifier).toBe('Fail')
  })

  it('scopes pass-rule checks per grader and avoids (Fail) or [0/N pass] on score-only graders even when trials error', () => {
    const cleanCase = makeCase({
      id: 'c-orca-ok',
      ordinal: 0,
      hasError: false,
      results: [
        makeResult({
          id: 'r-orca-ok',
          caseID: 'c-orca-ok',
          status: 'ok',
          hasError: false,
          grades: [
            makeGrade({
              id: 'g-o-1',
              name: 'rca_accuracy',
              score: 1,
              passed: null,
            }),
            makeGrade({
              id: 'g-o-2',
              name: 'reward',
              score: 1,
              passed: true,
            }),
          ],
        }),
      ],
    })
    const timedOutScoredCase = makeCase({
      id: 'c-orca-timeout',
      ordinal: 1,
      hasError: true,
      results: [
        makeResult({
          id: 'r-orca-timeout',
          caseID: 'c-orca-timeout',
          status: 'error',
          errorMessage: 'AgentTimeoutError',
          hasError: true,
          grades: [
            makeGrade({
              id: 'g-o-3',
              name: 'rca_accuracy',
              score: 1,
              passed: null,
            }),
            makeGrade({
              id: 'g-o-4',
              name: 'reward',
              score: 0,
              passed: false,
            }),
          ],
        }),
      ],
    })

    const orcaCases = [cleanCase, timedOutScoredCase]
    expect(graderHasPassRule(orcaCases, 'rca_accuracy', true)).toBe(false)
    expect(graderHasPassRule(orcaCases, 'reward', false)).toBe(true)

    const scoreOnlyCell = computeCaseGraderCell(
      timedOutScoredCase,
      'rca_accuracy',
      true,
      false
    )
    expect(scoreOnlyCell.dot).toBe('none')
    expect(scoreOnlyCell.valueText).toBe('1.00')
    expect(scoreOnlyCell.qualifier).toBe('')

    const resultCell = computeResultGraderCell(
      timedOutScoredCase.results[0],
      'rca_accuracy',
      true,
      false
    )
    expect(resultCell.valueText).toBe('1.00')
    expect(resultCell.qualifier).toBe('')

    // Case-level error still triggers failure navigation even when primary grader is score-only.
    expect(isFailedTestCase(timedOutScoredCase, 'rca_accuracy')).toBe(true)

    const orcaRun: EvalRunDetail = {
      ...runDetail,
      caseCount: 2,
      passedCount: 1,
      failedCount: 1,
      hasPassRule: true,
      graders: ['rca_accuracy', 'reward'],
      primaryMetric: { name: 'rca_accuracy', meanScore: 1 },
      cases: orcaCases,
    }
    const totals = computeEvalRunFooterTotals(orcaRun, {
      kind: 'single',
      currency: 'USD',
    })
    expect(totals.graderCells['grader:rca_accuracy']).toMatchObject({
      dot: 'none',
      valueText: '1.00',
      qualifier: '',
    })
    expect(totals.graderCells['grader:reward']).toMatchObject({
      dot: 'warn',
      valueText: '0.50',
      qualifier: '(1/2 pass)',
    })
  })

  it('renders DuckDB CTE step hierarchy across arbitrary depths, supports branch collapse/expand, and builds proportional Steps barcodes', () => {
    const hierarchicalSteps: EvalStep[] = [
      makeStep({
        id: 'm-root',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 2,
        kind: 'model',
        name: 'glm-5',
        duration: 1_000_000_000n,
        totalTokens: 500n,
      }),
      makeStep({
        id: 't-child-1',
        ordinal: 1,
        parentStepID: 'm-root',
        depth: 1,
        childCount: 1,
        kind: 'tool',
        name: 'bash_command',
        duration: 400_000_000n,
      }),
      makeStep({
        id: 'o-grandchild',
        ordinal: 2,
        parentStepID: 't-child-1',
        depth: 2,
        childCount: 0,
        kind: 'observation',
        name: null,
        hasError: true,
        errorMessage: 'permission denied',
        duration: 50_000_000n,
      }),
      makeStep({
        id: 't-child-2',
        ordinal: 3,
        parentStepID: 'm-root',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'read_file',
        duration: 100_000_000n,
      }),
      makeStep({
        id: 'm-leaf',
        ordinal: 4,
        parentStepID: null,
        depth: 0,
        childCount: 0,
        kind: 'model',
        name: 'glm-5',
        duration: 300_000_000n,
      }),
    ]

    const cteCase = makeCase({
      id: 'c-cte',
      name: 'cte-case',
      toolCallCount: 2,
      hasToolError: true,
      results: [
        makeResult({
          id: 'r-cte',
          caseID: 'c-cte',
          toolCallCount: 2,
          hasToolError: true,
          steps: hierarchicalSteps,
        }),
      ],
    })
    const cteRun: EvalRunDetail = {
      ...runDetail,
      cases: [cteCase, repeatedCase],
    }

    // By default, branch steps start expanded and retain exact depths and direct child counts.
    const expandedRows = buildEvalTreeRows(
      cteRun,
      [cteCase, repeatedCase],
      new Set()
    )
    const expandedByID = new Map(expandedRows.map(r => [r.id, r]))

    const rootModelRow = expandedByID.get('case:c-cte:step:m-root')!
    expect(rootModelRow.depth).toBe(1)
    expect(rootModelRow.label).toBe('glm-5')
    expect(rootModelRow.qualifier).toBe('')
    expect(rootModelRow.stepKind).toBe('model')
    expect(rootModelRow.toggleKey).toBe('case:c-cte:step:m-root')
    expect(rootModelRow.subtreeCollapsed).toBe(false)
    expect(rootModelRow.tree.childrenCount).toBe(2)
    expect(rootModelRow.tree.isLastChild).toBe(false)
    expect(rootModelRow.stepsCell.text).toBe('')
    expect(rootModelRow.stepsBar).toBeNull()

    const childTool1 = expandedByID.get('case:c-cte:step:t-child-1')!
    expect(childTool1.depth).toBe(2)
    expect(childTool1.toggleKey).toBe('case:c-cte:step:t-child-1')
    expect(childTool1.tree.childrenCount).toBe(1)
    expect(childTool1.tree.isLastChild).toBe(false)
    expect(childTool1.tree.ancestorHasNextSibling).toEqual([true, true])

    const grandchildObs = expandedByID.get('case:c-cte:step:o-grandchild')!
    expect(grandchildObs.depth).toBe(3)
    expect(grandchildObs.label).toBe('observation')
    expect(grandchildObs.toggleKey).toBeNull()
    expect(grandchildObs.tree.childrenCount).toBe(0)
    expect(grandchildObs.hasError).toBe(true)
    expect(evalTreeRowDotColor(grandchildObs)).toBe('var(--color-error)')
    expect(grandchildObs.tree.isLastChild).toBe(true)
    expect(grandchildObs.tree.ancestorHasNextSibling).toEqual([
      true,
      true,
      false,
    ])

    const childTool2 = expandedByID.get('case:c-cte:step:t-child-2')!
    expect(childTool2.depth).toBe(2)
    expect(childTool2.toggleKey).toBeNull()
    expect(childTool2.tree.childrenCount).toBe(0)
    expect(childTool2.tree.isLastChild).toBe(true)

    const rootLeaf = expandedByID.get('case:c-cte:step:m-leaf')!
    expect(rootLeaf.depth).toBe(1)
    expect(rootLeaf.toggleKey).toBeNull()
    expect(rootLeaf.tree.isLastChild).toBe(true)

    // Collapsing a branch step hides all descendants cleanly while keeping siblings visible.
    const collapsedBranchRows = buildEvalTreeRows(
      cteRun,
      [cteCase],
      new Set(['case:c-cte:step:m-root'])
    )
    expect(
      collapsedBranchRows
        .filter(r => r.kind === 'step')
        .map(r => ({
          id: r.stepID,
          collapsed: r.subtreeCollapsed,
          count: r.tree.childrenCount,
        }))
    ).toEqual([
      { id: 'm-root', collapsed: true, count: 2 },
      { id: 'm-leaf', collapsed: false, count: 0 },
    ])

    // Parent fallback walks parentStepID to the closest visible ancestor step.
    const visibleIDs = new Set(['m-root', 'm-leaf'])
    expect(
      findClosestVisibleStepID(hierarchicalSteps, 'o-grandchild', id =>
        visibleIDs.has(id)
      )
    ).toBe('m-root')

    // Missing depth/childCount falls back cleanly from parentStepID.
    const legacyParentOnly: EvalStep[] = [
      makeStep({ id: 'p-1', kind: 'model', name: 'gpt-5' }),
      makeStep({
        id: 'c-1',
        parentStepID: 'p-1',
        kind: 'tool',
        name: 'grep',
      }),
    ]
    expect(
      resolveEvalStepTree(legacyParentOnly).map(n => ({
        id: n.step.id,
        depth: n.depth,
        childCount: n.childCount,
      }))
    ).toEqual([
      { id: 'p-1', depth: 0, childCount: 1 },
      { id: 'c-1', depth: 1, childCount: 0 },
    ])

    // Repeat case Depth 0 builds multi-trial aggregate segments against shared rulerMax.
    const multiRepeatCase = makeCase({
      id: 'c-mr',
      results: [
        makeResult({ id: 'mr-1', repeatIndex: 0, stepCount: 61, steps: [] }),
        makeResult({
          id: 'mr-2',
          repeatIndex: 1,
          stepCount: 190,
          hasError: true,
          steps: [],
        }),
      ],
    })
    const mrRows = buildEvalTreeRows(
      { ...runDetail, cases: [multiRepeatCase] },
      [multiRepeatCase],
      new Set(),
      undefined,
      '#68a5d5'
    )
    expect(mrRows[0]?.stepsCell.text).toBe('')
    expect(mrRows[0]?.stepsBar).toMatchObject({
      stepCount: 251,
      totalSteps: 251,
      maxSteps: 251,
      rulerMax: 251,
      hasError: true,
    })
    expect(mrRows[0]?.stepsBar?.segments).toEqual([
      {
        id: 'mr-2',
        stepCount: 190,
        color: '#68a5d5',
        hasError: true,
        errorTicks: [
          {
            offsetPercent: (189 / 190) * 100,
            widthPercent: (1 / 190) * 100,
            dimmed: false,
            turnIndex: 189,
            resultID: 'mr-2',
          },
        ],
        tooltip: 'Trial 2 · 190 steps (error)',
      },
      {
        id: 'mr-1',
        stepCount: 61,
        color: '#68a5d5',
        hasError: false,
        errorTicks: [],
        tooltip: 'Trial 1 · 61 steps',
      },
    ])
    expect(mrRows[1]?.stepsBar?.stepCount).toBe(190)
    expect(mrRows[1]?.stepsBar?.maxSteps).toBe(251)
    expect(mrRows[1]?.stepsBar?.rulerMax).toBe(251)
    expect(mrRows[2]?.stepsBar?.stepCount).toBe(61)
    expect(mrRows[2]?.stepsBar?.maxSteps).toBe(251)
    expect(mrRows[2]?.stepsBar?.rulerMax).toBe(251)

    expect(formatStepRangeCell([61, 190])).toBe('61 - 190')
    expect(formatStepRangeCell([45, 45])).toBe('45')
    expect(formatStepRangeCell([0, 0])).toBe('')

    const leftBarcode = buildBarcodeSlots(
      hierarchicalSteps.length,
      14,
      hierarchicalSteps,
      'left'
    )
    expect(leftBarcode.gridCols).toBe(14)
    expect(leftBarcode.slots).toHaveLength(hierarchicalSteps.length)
    expect(leftBarcode.slots.map(s => s.kind)).toEqual([
      'model',
      'tool',
      'tool',
      'tool',
      'model',
    ])
    const unknownStep = makeStep({ id: 'u-1', kind: 'custom', name: 'audit' })
    expect(buildBarcodeSlots(1, 5, [unknownStep], 'left').slots[0]?.kind).toBe(
      'unknown'
    )
    expect(leftBarcode.slots.some(s => s.hasError)).toBe(true)
    const denseLeftBarcode = buildBarcodeSlots(20, 40, [], 'left')
    expect(denseLeftBarcode.gridCols).toBe(17)
    expect(denseLeftBarcode.slots).toHaveLength(9)
    const wideLeftBarcode = buildBarcodeSlots(20, 40, [], 'left', null, null, {
      maxVisualSlots: 36,
    })
    expect(wideLeftBarcode.gridCols).toBe(36)
    expect(wideLeftBarcode.slots).toHaveLength(18)

    // Unhydrated collapsed rows surface error bins from stepErrorFacets orders and dim non-matching errors, or fall back to the end slot when only result error is known.
    const unhydratedBarcode = buildBarcodeSlots(5, 5, [], 'left', null, null, {
      unhydratedErrorOrders: [1, 3],
      matchedErrorOrders: new Set([3]),
    })
    expect(unhydratedBarcode.slots.map(s => s.hasError)).toEqual([
      false,
      true,
      false,
      true,
      false,
    ])
    expect(unhydratedBarcode.slots.map(s => s.dimError)).toEqual([
      false,
      true,
      false,
      false,
      false,
    ])
    const fallbackBarcode = buildBarcodeSlots(4, 4, [], 'left', null, null, {
      hasErrorFallback: true,
    })
    expect(fallbackBarcode.slots.map(s => s.hasError)).toEqual([
      false,
      false,
      false,
      true,
    ])

    const rightBarcode = buildBarcodeSlots(
      hierarchicalSteps.length,
      5,
      hierarchicalSteps,
      'right',
      2
    )
    expect(rightBarcode.slots).toHaveLength(5)
    expect(rightBarcode.slots[2]?.selected).toBe(true)
  })
})

describe('eval-service runtime wire validation', () => {
  it('validates and decodes listEvalRuns, getEvalRun, and deleteEvalRun payloads', async () => {
    const runSeed: EvalSummarySeed = {
      id: '11111111-2222-3333-4444-555566667777',
      evaluation: 'orca-bench-rca',
      name: 'gpt-5',
      source: 'harbor',
      sourceEvalID: 'hb-1',
      model: 'gpt-5',
      agent: 'codex-cli',
      promptVariant: null,
      observedTimestamp: 1_700_000_000_000_000_000n,
      startTime: 1_700_000_000_000_000_000n,
      endTime: null,
      duration: 48_000_000_000n,
      inputTokens: 1_000n,
      outputTokens: 500n,
      totalTokens: 1_500n,
      totalCost: 0.12,
      costCurrency: 'USD',
      summaryGrades: [],
      caseCount: 1,
      resultCount: 1,
      repeatCount: null,
      passedCount: 1,
      failedCount: 0,
      hasPassRule: true,
      hasError: false,
      toolCallCount: 1,
      hasToolError: false,
      primaryMetricName: 'reward',
      primaryMetricMean: 1,
    }

    const fetchSpy = vi
      .spyOn(globalThis, 'fetch')
      .mockResolvedValueOnce(arrowResponse(evalRunSummariesTable([runSeed])))
      .mockResolvedValueOnce(
        arrowResponse(
          evalRunViewTable({
            run: runSeed,
            comparableRunIDs: ['22222222-3333-4444-5555-666677778888'],
            graders: ['reward'],
            cases: [
              {
                id: 'c-1',
                sourceCaseID: 'task-1',
                ordinal: 0,
                name: 'Task 1',
                metadata: {
                  kind: 'map',
                  value: [
                    {
                      key: 'order_id',
                      value: { kind: 'int64', value: '9007199254740993' },
                    },
                  ],
                },
                hasError: false,
                toolCallCount: 1,
                hasToolError: false,
              },
            ],
            results: [],
            grades: [],
            steps: [],
          })
        )
      )
      .mockImplementationOnce(async (_url, init) => {
        const request = JSON.parse(String(init?.body)) as { id: number }
        return new Response(
          JSON.stringify({
            jsonrpc: '2.0',
            id: request.id,
            result: { deleted: true },
          }),
          { status: 200 }
        )
      })

    try {
      const list = await telemetryAPI.listEvalRuns({
        datasets: ['orca-bench-rca'],
      })
      expect(list).toHaveLength(1)
      expect(list[0].observedTimestamp).toBe(1_700_000_000_000_000_000n)
      expect(list[0].duration).toBe(48_000_000_000n)

      const detail = await telemetryAPI.getEvalRun(runSeed.id)
      expect(detail.comparableRunIDs).toEqual([
        '22222222-3333-4444-5555-666677778888',
      ])
      expect(detail.cases[0].metadata?.kind).toBe('map')
      expect(detail.cases[0].metadata?.value).toEqual([
        expect.objectContaining({
          key: 'order_id',
          value: expect.objectContaining({
            kind: 'int64',
            value: 9007199254740993n,
          }),
        }),
      ])

      const deleted = await telemetryAPI.deleteEvalRun(runSeed.id)
      expect(deleted).toBe(true)
    } finally {
      fetchSpy.mockRestore()
    }
  })
})

describe('eval-tree safety, disambiguation, and colon-encoded keys', () => {
  it('resolves colon-bearing case, repeat, and nested step IDs without splitting collisions', () => {
    const nestedColonSteps: EvalStep[] = [
      makeStep({
        id: 'm:1',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 1,
        kind: 'model',
        name: 'gpt-5',
      }),
      makeStep({
        id: 't:1',
        ordinal: 1,
        parentStepID: 'm:1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'bash:exec',
        hasError: true,
        errorMessage: 'boom',
      }),
    ]
    const colonCase = makeCase({
      id: 'suite:case:1',
      name: 'suite:case:1',
      results: [
        makeResult({
          id: 'res:a:1',
          caseID: 'suite:case:1',
          repeatIndex: 0,
          steps: nestedColonSteps,
          grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
        }),
        makeResult({
          id: 'res:b:2',
          caseID: 'suite:case:1',
          repeatIndex: 1,
          steps: [
            makeStep({
              id: 'step:x:y',
              ordinal: 0,
              kind: 'tool',
              name: 'read_logs',
            }),
          ],
          grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
        }),
      ],
    })
    const run: EvalRunDetail = {
      id: 'org:run:1',
      dataset: 'orca',
      name: 'gpt-5',
      source: 'harbor',
      sourceEvalID: null,
      model: 'gpt-5',
      agent: null,
      promptVariant: null,
      observedTimestamp: 1_700_000_000_000_000_000n,
      startTime: null,
      endTime: null,
      duration: null,
      inputTokens: null,
      outputTokens: null,
      totalTokens: null,
      cost: null,
      costCurrency: null,
      summaryGrades: [],
      caseCount: 1,
      resultCount: 2,
      repeatCount: 2,
      passedCount: 1,
      failedCount: 1,
      hasPassRule: true,
      hasError: false,
      toolCallCount: 3,
      hasToolError: true,
      primaryMetric: { name: 'reward', meanScore: 0.5 },
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [colonCase],
    }

    const rows = buildEvalTreeRows(run, [colonCase], new Set())
    const parentStepRow = rows.find(
      r => r.kind === 'step' && r.stepID === 'm:1'
    )!
    const childStepRow = rows.find(
      r => r.kind === 'step' && r.stepID === 't:1'
    )!
    const stepRow = rows.find(
      r => r.kind === 'step' && r.label === 'read_logs'
    )!
    expect(parentStepRow).toBeDefined()
    expect(parentStepRow.toggleKey).toBe(parentStepRow.id)
    expect(childStepRow.depth).toBe(3)
    expect(stepRow).toBeDefined()

    expect(parseEvalToggleKey(parentStepRow.id)).toEqual({
      kind: 'step',
      caseID: 'suite:case:1',
      resultID: 'res:a:1',
      stepID: 'm:1',
    })

    const selChild = resolveEvalSelection(run, childStepRow.id)
    expect(selChild?.kind).toBe('step')
    if (selChild?.kind === 'step') {
      expect(selChild.step.id).toBe('t:1')
      expect(selChild.result.id).toBe('res:a:1')
      expect(selChild.evalCase.id).toBe('suite:case:1')
    }

    const selStep = resolveEvalSelection(run, stepRow.id)
    expect(selStep?.kind).toBe('step')
    if (selStep?.kind === 'step') {
      expect(selStep.step.id).toBe('step:x:y')
      expect(selStep.result.id).toBe('res:b:2')
    }
  })

  it('guards NaN/Infinity in grader cells, cost totals, primaryHasPassRule failures, connectors, and duplicate run names', () => {
    const scoredZeroCase = makeCase({
      id: 'c-zero',
      hasError: false,
      results: [
        makeResult({
          id: 'r-zero',
          caseID: 'c-zero',
          hasError: false,
          cost: Number.NaN,
          grades: [
            makeGrade({
              name: 'accuracy',
              passed: null,
              score: Number.POSITIVE_INFINITY,
            }),
          ],
        }),
      ],
    })
    const erroredScoredCase = makeCase({
      id: 'c-err',
      hasError: true,
      results: [
        makeResult({
          id: 'r-err',
          caseID: 'c-err',
          hasError: true,
          cost: 0.25,
          grades: [makeGrade({ name: 'accuracy', passed: null, score: 0.5 })],
        }),
      ],
    })

    // With primaryHasPassRule=false, unscored/0-score healthy cases are NOT treated as failed unless hasError=true.
    expect(isFailedTestCase(scoredZeroCase, 'accuracy', false)).toBe(false)
    expect(isFailedTestCase(erroredScoredCase, 'accuracy', false)).toBe(true)

    const cell = computeCaseGraderCell(scoredZeroCase, 'accuracy', false)
    expect(cell.valueText).toBe('')
    expect(cell.sortScore).toBeNull()

    const totals = computeEvalRunFooterTotals(
      {
        id: 'r-nan',
        dataset: 'orca',
        name: 'r-nan',
        source: 'harbor',
        sourceEvalID: null,
        model: null,
        agent: null,
        promptVariant: null,
        observedTimestamp: 0n,
        startTime: null,
        endTime: null,
        duration: null,
        inputTokens: null,
        outputTokens: null,
        totalTokens: null,
        cost: Number.NaN,
        costCurrency: 'USD',
        summaryGrades: [],
        caseCount: 2,
        resultCount: 2,
        repeatCount: null,
        passedCount: 0,
        failedCount: 0,
        hasPassRule: false,
        hasError: true,
        toolCallCount: 0,
        hasToolError: false,
        primaryMetric: null,
        traceId: null,
        spanId: null,
        config: null,
        metadata: null,
        graders: ['accuracy'],
        comparableRunIDs: [],
        cases: [scoredZeroCase, erroredScoredCase],
      },
      { kind: 'single', currency: 'USD' }
    )
    expect(totals.costText).toBe('$0.2500')
    expect(totals.graderCells['grader:accuracy']?.valueText).toBe('0.50')

    // Duplicate (name, model) disambiguation preserves unique names while distinguishing collisions cleanly.
    const dupA: EvalRunSummary = {
      id: 'id-1111aaaa',
      dataset: 'orca',
      name: 'eval-run',
      source: 'harbor',
      sourceEvalID: null,
      model: 'gpt-5',
      agent: 'codex',
      promptVariant: 'v1',
      observedTimestamp: 0n,
      startTime: null,
      endTime: null,
      duration: null,
      inputTokens: null,
      outputTokens: null,
      totalTokens: null,
      cost: null,
      costCurrency: null,
      summaryGrades: [],
      caseCount: 1,
      resultCount: 1,
      repeatCount: null,
      passedCount: 1,
      failedCount: 0,
      hasPassRule: true,
      hasError: false,
      toolCallCount: 0,
      hasToolError: false,
      primaryMetric: null,
    }
    const dupB: EvalRunSummary = {
      ...dupA,
      id: 'id-2222bbbb',
      promptVariant: 'v2',
    }
    const dupC: EvalRunSummary = { ...dupA, id: 'id-3333cccc' }
    const disambiguated = evalRunDisplayNames([dupA, dupB, dupC])
    expect(new Set(disambiguated.values()).size).toBe(3)
    expect(disambiguated.get(dupB.id)).toBe('eval-run (v2)')
    expect(disambiguated.get(dupA.id)).not.toContain('codex')

    // Iterative (name, model) disambiguation refines colliding subgroups only as needed.
    const iterA: EvalRunSummary = {
      ...dupA,
      id: 'iter-1',
      promptVariant: 'concise',
      agent: 'codex',
    }
    const iterB: EvalRunSummary = {
      ...dupA,
      id: 'iter-2',
      promptVariant: 'concise',
      agent: 'claude',
    }
    const iterC: EvalRunSummary = {
      ...dupA,
      id: 'iter-3',
      promptVariant: 'detailed',
      agent: 'codex',
    }
    const iterativeNames = evalRunDisplayNames([iterA, iterB, iterC])
    expect(iterativeNames.get(iterC.id)).toBe('eval-run (detailed)')
    expect(iterativeNames.get(iterA.id)).toBe('eval-run (concise · codex)')
    expect(iterativeNames.get(iterB.id)).toBe('eval-run (concise · claude)')

    // resolveTreeRowKeyAction handles ArrowDown/ArrowUp/Home/End/ArrowLeft/ArrowRight uniformly.
    const keyRows = [
      { id: 'case-1', depth: 0, toggleKey: 'case-1', subtreeCollapsed: false },
      { id: 'step-1', depth: 1, toggleKey: null, subtreeCollapsed: false },
      { id: 'case-2', depth: 0, toggleKey: 'case-2', subtreeCollapsed: true },
    ]
    expect(resolveTreeRowKeyAction(keyRows, keyRows[0]!, 'ArrowDown')).toEqual({
      action: 'move',
      target: keyRows[1],
    })
    expect(resolveTreeRowKeyAction(keyRows, keyRows[1]!, 'ArrowUp')).toEqual({
      action: 'move',
      target: keyRows[0],
    })
    expect(resolveTreeRowKeyAction(keyRows, keyRows[0]!, 'End')).toEqual({
      action: 'move',
      target: keyRows[2],
    })
    expect(resolveTreeRowKeyAction(keyRows, keyRows[2]!, 'Home')).toEqual({
      action: 'move',
      target: keyRows[0],
    })
    expect(resolveTreeRowKeyAction(keyRows, keyRows[0]!, 'ArrowRight')).toEqual(
      { action: 'move', target: keyRows[1] }
    )
    expect(resolveTreeRowKeyAction(keyRows, keyRows[1]!, 'ArrowLeft')).toEqual({
      action: 'move',
      target: keyRows[0],
    })
    expect(resolveTreeRowKeyAction(keyRows, keyRows[2]!, 'ArrowRight')).toEqual(
      { action: 'toggle' }
    )

    // O(N) buildTreeConnectorMeta sets childrenCount and ancestor continuations cleanly.
    const connectors = buildTreeConnectorMeta([
      { depth: 0, directChildCount: 2 },
      { depth: 1, directChildCount: 1 },
      { depth: 2, directChildCount: 0 },
      { depth: 1, directChildCount: 0 },
      { depth: 0, directChildCount: 0 },
    ])
    expect(connectors[0]?.childrenCount).toBe(2)
    expect(connectors[1]?.ancestorHasNextSibling).toEqual([true])
    expect(connectors[1]?.isLastChild).toBe(false)
    expect(connectors[2]?.ancestorHasNextSibling).toEqual([true, false])
    expect(connectors[2]?.isLastChild).toBe(true)
    expect(connectors[3]?.isLastChild).toBe(true)
    expect(connectors[4]?.isLastChild).toBe(false)

    // computeTreeAriaPositions computes 1-based aria-level, aria-posinset, and aria-setsize per sibling group.
    const aria = computeTreeAriaPositions([
      { depth: 0 },
      { depth: 1 },
      { depth: 2 },
      { depth: 2 },
      { depth: 1 },
      { depth: 0 },
    ])
    expect(aria).toEqual([
      { level: 1, posInSet: 1, setSize: 2 },
      { level: 2, posInSet: 1, setSize: 2 },
      { level: 3, posInSet: 1, setSize: 2 },
      { level: 3, posInSet: 2, setSize: 2 },
      { level: 2, posInSet: 2, setSize: 2 },
      { level: 1, posInSet: 2, setSize: 2 },
    ])
  })

  it('formats compact table durations, step icon labels, and clean step rows without qualifiers', () => {
    expect(formatEvalCompactDuration(0n)).toBe('0 ns')
    expect(formatEvalCompactDuration(500n)).toBe('500 ns')
    expect(formatEvalCompactDuration(1_500n)).toBe('1.5 μs')
    expect(formatEvalCompactDuration(500_000_000n)).toBe('500.0 ms')
    expect(formatEvalCompactDuration(14_000_000_000n)).toBe('14.00 s')
    expect(formatEvalCompactDuration(786_000_000_000n)).toBe('13.1 m')
    expect(formatEvalCompactDuration(5_400_000_000_000n)).toBe('1.5 h')

    expect(stepIconLabel('model', false)).toBe('model step')
    expect(stepIconLabel('tool', true)).toBe('tool step, failed')
    expect(stepIconLabel('observation', false)).toBe('observation step')
    expect(stepIconLabel(null, false)).toBe('step')
    expect(stepIconLabel(null, true)).toBe('step, failed')

    const stepTree: EvalStep[] = [
      makeStep({
        id: 'hm-0',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 1,
        kind: 'model',
        name: 'gpt-5',
        duration: 600_000_000_000n,
      }),
      makeStep({
        id: 'ht-0',
        ordinal: 1,
        parentStepID: 'hm-0',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'search_traces',
        hasError: false,
        duration: 186_000_000_000n,
      }),
      makeStep({
        id: 'hm-err',
        ordinal: 2,
        parentStepID: null,
        depth: 0,
        childCount: 0,
        kind: 'model',
        name: 'gpt-5',
        hasError: true,
        errorMessage: 'rate limit',
      }),
    ]

    const nestedCase = makeCase({
      id: 'c-nested',
      name: 'nested-case',
      toolCallCount: 1,
      hasError: true,
      results: [
        makeResult({
          id: 'r-nested',
          caseID: 'c-nested',
          duration: 786_000_000_000n,
          toolCallCount: 1,
          hasError: true,
          steps: stepTree,
        }),
      ],
    })

    const nestedRun: EvalRunDetail = {
      ...makeSummary({
        id: 'run-nested',
        caseCount: 1,
        passedCount: 1,
        failedCount: 0,
        duration: 786_000_000_000n,
        toolCallCount: 1,
        hasToolError: false,
      }),
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [nestedCase],
    }
    const rows = buildEvalTreeRows(nestedRun, [nestedCase], new Set())
    const caseRow = rows.find(r => r.kind === 'case')!
    expect(caseRow.durationCell.text).toBe('13.1 m')

    const healthyChildStep = rows.find(
      r => r.kind === 'step' && r.stepID === 'ht-0'
    )!
    expect(healthyChildStep.depth).toBe(2)
    expect(healthyChildStep.label).toBe('search_traces')
    expect(healthyChildStep.qualifier).toBe('')
    expect(healthyChildStep.dot).toBe('none')
    expect(evalTreeRowDotColor(healthyChildStep)).toBe('var(--color-muted)')
    expect(healthyChildStep.hasError).toBe(false)

    const failedModelStep = rows.find(
      r => r.kind === 'step' && r.stepID === 'hm-err'
    )!
    expect(failedModelStep.dot).toBe('fail')
    expect(evalTreeRowDotColor(failedModelStep)).toBe('var(--color-error)')
    expect(failedModelStep.hasError).toBe(true)

    const totals = computeEvalRunFooterTotals(nestedRun)
    expect(totals.durationText).toBe('13.1 m')
  })

  it('never synthesizes (Pass), (Fail), or [k/n pass] in grader cells when grade.passed is null or missing', () => {
    const erroredScoredCase = makeCase({
      id: 'c-err-scored',
      hasError: true,
      results: [
        makeResult({
          id: 'r-err-scored',
          caseID: 'c-err-scored',
          status: 'error',
          hasError: true,
          grades: [
            makeGrade({
              name: 'accuracy',
              score: 0.25,
              passed: null,
            }),
          ],
        }),
      ],
    })
    const missingGradeFailedCase = makeCase({
      id: 'c-missing-failed',
      hasError: false,
      results: [
        makeResult({
          id: 'r-missing-failed',
          caseID: 'c-missing-failed',
          status: 'failed',
          hasError: false,
          grades: [],
        }),
      ],
    })
    const missingGradePassedCase = makeCase({
      id: 'c-missing-passed',
      hasError: false,
      results: [
        makeResult({
          id: 'r-missing-passed',
          caseID: 'c-missing-passed',
          status: 'passed',
          hasError: false,
          grades: [],
        }),
      ],
    })
    const repeatedErroredScoreOnly = makeCase({
      id: 'c-rep-score-only',
      hasError: true,
      results: [
        makeResult({
          id: 'r-rep-so-1',
          caseID: 'c-rep-score-only',
          repeatIndex: 0,
          status: 'error',
          hasError: true,
          grades: [makeGrade({ name: 'accuracy', score: 0.25, passed: null })],
        }),
        makeResult({
          id: 'r-rep-so-2',
          caseID: 'c-rep-score-only',
          repeatIndex: 1,
          status: 'completed',
          hasError: false,
          grades: [makeGrade({ name: 'accuracy', score: 0.75, passed: null })],
        }),
      ],
    })
    const repeatedUngradedError = makeCase({
      id: 'c-rep-ungraded-err',
      hasError: true,
      results: [
        makeResult({
          id: 'r-rep-ug-1',
          caseID: 'c-rep-ungraded-err',
          repeatIndex: 0,
          status: 'error',
          hasError: true,
          grades: [],
        }),
        makeResult({
          id: 'r-rep-ug-2',
          caseID: 'c-rep-ungraded-err',
          repeatIndex: 1,
          status: 'error',
          hasError: true,
          grades: [],
        }),
      ],
    })

    const cases = [
      erroredScoredCase,
      missingGradeFailedCase,
      missingGradePassedCase,
      repeatedErroredScoreOnly,
      repeatedUngradedError,
    ]
    expect(graderHasPassRule(cases, 'accuracy', true)).toBe(false)

    // Score-only grade with hasError=true never invents (Fail), even when hasPassRuleForGrader=true.
    expect(
      computeCaseGraderCell(erroredScoredCase, 'accuracy', true, true)
    ).toMatchObject({
      valueText: '0.25',
      qualifier: '',
    })
    expect(
      computeResultGraderCell(
        erroredScoredCase.results[0]!,
        'accuracy',
        true,
        true
      )
    ).toMatchObject({
      valueText: '0.25',
      qualifier: '',
    })
    expect(caseOutcomeDot(erroredScoredCase, 'accuracy', true)).toBe('fail')
    expect(isFailedTestCase(erroredScoredCase, 'accuracy', true)).toBe(true)

    // Absent grades return EMPTY_GRADER_CELL instead of synthesizing Pass/Fail from result.status.
    expect(
      computeCaseGraderCell(missingGradeFailedCase, 'accuracy', true, false)
    ).toEqual(EMPTY_GRADER_CELL)
    expect(
      computeResultGraderCell(
        missingGradeFailedCase.results[0]!,
        'accuracy',
        true,
        false
      )
    ).toEqual(EMPTY_GRADER_CELL)
    expect(
      computeCaseGraderCell(missingGradePassedCase, 'accuracy', true, false)
    ).toEqual(EMPTY_GRADER_CELL)
    expect(caseOutcomeDot(missingGradeFailedCase, 'accuracy', false)).toBe(
      'fail'
    )
    expect(
      resultOutcomeDot(missingGradeFailedCase.results[0]!, 'accuracy', false)
    ).toBe('fail')
    expect(caseOutcomeDot(missingGradePassedCase, 'accuracy', false)).toBe(
      'pass'
    )
    expect(
      resultOutcomeDot(missingGradePassedCase.results[0]!, 'accuracy', false)
    ).toBe('pass')

    // Multi-repeat errored score-only or ungraded cases never invent [0/N pass].
    expect(
      computeCaseGraderCell(repeatedErroredScoreOnly, 'accuracy', true, true)
    ).toMatchObject({
      valueText: '0.50',
      qualifier: '',
    })
    expect(caseOutcomeDot(repeatedErroredScoreOnly, 'accuracy', true)).toBe(
      'fail'
    )
    expect(
      computeCaseGraderCell(repeatedUngradedError, 'accuracy', true, true)
    ).toEqual(EMPTY_GRADER_CELL)
    expect(caseOutcomeDot(repeatedUngradedError, 'accuracy', true)).toBe('fail')

    const scoreOnlyRun: EvalRunDetail = {
      ...makeSummary({
        id: 'run-score-only',
        caseCount: cases.length,
        passedCount: 0,
        failedCount: 0,
        hasPassRule: false,
        hasError: true,
      }),
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['accuracy'],
      comparableRunIDs: [],
      cases,
    }
    const totals = computeEvalRunFooterTotals(scoreOnlyRun)
    expect(totals.graderCells['grader:accuracy']).toMatchObject({
      dot: 'none',
      valueText: '0.38',
      qualifier: '',
    })
  })

  it('normalizes annotation drafts, collects local/stored facets, and filters cases with OR-within-group and AND-across-group semantics', () => {
    expect(normalizeEvalTagDraft('  Flaky  Check  ')).toEqual({
      ok: true,
      tag: 'flaky check',
    })
    expect(normalizeEvalTagDraft('   ')).toEqual({
      ok: false,
      message: 'Enter a tag.',
    })
    expect(normalizeEvalTagDraft('bad\u0007tag')).toEqual({
      ok: false,
      message: 'Tags cannot contain control characters.',
    })
    expect(normalizeEvalTagDraft('a'.repeat(49))).toEqual({
      ok: false,
      message: 'Tags must be 48 characters or fewer.',
    })
    expect(normalizeEvalNoteDraft('  trimmed note  ')).toEqual({
      ok: true,
      note: 'trimmed note',
    })
    expect(normalizeEvalNoteDraft('x'.repeat(2001))).toEqual({
      ok: false,
      message: 'Notes must be 2000 characters or fewer.',
    })

    const unannotated = [makeCase({ id: 'c1' }), makeCase({ id: 'c2' })]
    expect(collectLocalAnnotationFacets(unannotated)).toEqual({
      hasAnyAnnotations: false,
      tags: [],
      hasNoteCount: 0,
      untaggedCount: 2,
    })

    const cases: EvalCase[] = [
      makeCase({
        id: 'c1',
        localTags: ['flaky', 'network'],
        localNote: 'Retried twice on DNS timeout',
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'difficulty',
              value: { kind: 'string', value: 'hard' },
            },
            {
              key: 'task_metadata',
              value: {
                kind: 'map',
                value: [
                  {
                    key: 'orca_category',
                    value: { kind: 'string', value: 'concurrency' },
                  },
                  {
                    key: 'tags',
                    value: {
                      kind: 'array',
                      value: [{ kind: 'string', value: 'multi-file' }],
                    },
                  },
                ],
              },
            },
          ],
        },
        results: [
          makeResult({
            id: 'r1',
            caseID: 'c1',
            grades: [
              makeGrade({ id: 'g1', name: 'reward', passed: false, score: 0 }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'c2',
        localTags: ['bad grader'],
        localNote: null,
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'difficulty',
              value: { kind: 'string', value: 'medium' },
            },
            {
              key: 'category',
              value: { kind: 'string', value: 'concurrency' },
            },
          ],
        },
        results: [
          makeResult({
            id: 'r2',
            caseID: 'c2',
            grades: [
              makeGrade({ id: 'g2', name: 'reward', passed: false, score: 0 }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'c3',
        localTags: [],
        localNote: 'Note without tags',
        metadata: {
          kind: 'map',
          value: [
            {
              key: 'difficulty',
              value: { kind: 'string', value: 'hard' },
            },
            {
              key: 'category',
              value: { kind: 'string', value: 'routing' },
            },
          ],
        },
        results: [
          makeResult({
            id: 'r3',
            caseID: 'c3',
            grades: [
              makeGrade({ id: 'g3', name: 'reward', passed: true, score: 1 }),
            ],
          }),
        ],
      }),
    ]

    const run: EvalRunDetail = {
      ...makeSummary({
        id: 'run-filter',
        caseCount: cases.length,
        passedCount: 1,
        failedCount: 2,
      }),
      traceId: null,
      spanId: null,
      config: null,
      metadata: {
        kind: 'map',
        value: [{ key: 'domain', value: { kind: 'string', value: 'sre' } }],
      },
      graders: ['reward'],
      comparableRunIDs: [],
      cases,
    }

    const localFacets = collectLocalAnnotationFacets(cases)
    expect(localFacets.hasAnyAnnotations).toBe(true)
    expect(localFacets.hasNoteCount).toBe(2)
    expect(localFacets.untaggedCount).toBe(1)
    expect(localFacets.tags[0]).toEqual({ tag: 'bad grader', count: 1 })

    const storedFacets = collectRunStoredFacets(run)
    expect(storedFacets).toEqual(
      expect.arrayContaining([
        { key: 'category', value: 'concurrency', count: 2 },
        { key: 'category', value: 'routing', count: 1 },
        { key: 'difficulty', value: 'hard', count: 2 },
        { key: 'difficulty', value: 'medium', count: 1 },
        { key: 'domain', value: 'sre', count: 3 },
        { key: 'tags', value: 'multi-file', count: 1 },
      ])
    )

    // Local tags group uses OR (flaky OR untagged -> c1, c3).
    const localOrMatched = filterEvalRunCases(run, cases, {
      failedOnly: false,
      primaryGrader: 'reward',
      primaryHasPassRule: true,
      localTags: ['flaky'],
      hasNote: false,
      untagged: true,
      selectedStoredFacets: new Set(),
      stepErrorCaseIDs: null,
    })
    expect(localOrMatched.map(c => c.id)).toEqual(['c1', 'c3'])

    // Stored metadata facets OR within key (hard OR medium) and AND across keys (AND concurrency).
    const metadataMatched = filterEvalRunCases(run, cases, {
      failedOnly: false,
      primaryGrader: 'reward',
      primaryHasPassRule: true,
      localTags: [],
      hasNote: false,
      untagged: false,
      selectedStoredFacets: new Set([
        encodeStoredFacetKey('difficulty', 'hard'),
        encodeStoredFacetKey('difficulty', 'medium'),
        encodeStoredFacetKey('category', 'concurrency'),
      ]),
      stepErrorCaseIDs: null,
    })
    expect(metadataMatched.map(c => c.id)).toEqual(['c1', 'c2'])

    // Cross-group AND: failedOnly AND hasNote AND difficulty:hard -> c1 only.
    const combinedMatched = filterEvalRunCases(run, cases, {
      failedOnly: true,
      primaryGrader: 'reward',
      primaryHasPassRule: true,
      localTags: [],
      hasNote: true,
      untagged: false,
      selectedStoredFacets: new Set([
        encodeStoredFacetKey('difficulty', 'hard'),
      ]),
      stepErrorCaseIDs: null,
    })
    expect(combinedMatched.map(c => c.id)).toEqual(['c1'])

    const treeRows = buildEvalTreeRows(run, cases, new Set())
    expect(treeRows[0]?.kind).toBe('case')
    expect(treeRows[0]?.localTags).toEqual(['flaky', 'network'])
  })

  it('counts steps across cases for Expand all guard and collects/filters run summary facets with OR-within and AND-across semantics', () => {
    expect(MAX_EXPAND_ALL_STEPS).toBe(500)
    expect(
      countCasesSteps([
        makeCase({
          id: 'c-unhydrated',
          results: [
            makeResult({ id: 'r1', stepCount: 300, steps: [] }),
            makeResult({ id: 'r2', stepCount: 201, steps: [] }),
          ],
        }),
        makeCase({
          id: 'c-hydrated',
          results: [
            makeResult({
              id: 'r3',
              steps: [makeStep({ id: 's1' }), makeStep({ id: 's2' })],
            }),
          ],
        }),
      ])
    ).toBe(503)

    const runA = makeSummary({
      id: 'r-a',
      dataset: 'orca',
      model: 'gpt-5',
      agent: 'codex-cli',
      source: 'harbor',
      reasoningEffort: 'high',
      promptVariant: 'concise',
      localTags: ['baseline', 'verified'],
      localNote: 'Primary run',
    })
    const runB = makeSummary({
      id: 'r-b',
      dataset: 'orca',
      model: 'claude-sonnet',
      agent: 'codex-cli',
      source: 'harbor',
      reasoningEffort: 'low',
      promptVariant: 'guided',
      localTags: ['flaky'],
      localNote: '   ',
    })
    const runC = makeSummary({
      id: 'r-c',
      dataset: 'cybench',
      model: 'claude-sonnet',
      agent: 'claude-code',
      source: 'parquet',
      reasoningEffort: 'high',
      promptVariant: 'guided',
      localTags: [],
      localNote: 'Missing tool spans',
    })
    const runD = makeSummary({
      id: 'r-d',
      dataset: 'cybench',
      model: ' ',
      agent: null,
      source: 'parquet',
      taggedCaseCount: 3,
    })

    const facets = collectEvalRunSummaryFacets([runA, runB, runC, runD])
    expect(facets.datasetCounts.get('orca')).toBe(2)
    expect(facets.datasetCounts.get('cybench')).toBe(2)
    expect(facets.models).toEqual([
      { value: 'claude-sonnet', count: 2 },
      { value: 'gpt-5', count: 1 },
    ])
    expect(facets.agents).toEqual([
      { value: 'codex-cli', count: 2 },
      { value: 'claude-code', count: 1 },
    ])
    expect(facets.sources).toEqual([
      { value: 'harbor', count: 2 },
      { value: 'parquet', count: 2 },
    ])
    expect(facets.reasoningEfforts).toEqual([
      { value: 'low', count: 1 },
      { value: 'high', count: 2 },
    ])
    expect(facets.promptVariants).toEqual([
      { value: 'guided', count: 2 },
      { value: 'concise', count: 1 },
    ])
    expect(facets.localTags.hasAnyAnnotations).toBe(true)
    expect(facets.localTags.hasNoteCount).toBe(2)
    expect(facets.localTags.tags).toEqual([
      { tag: 'baseline', count: 1 },
      { tag: 'flaky', count: 1 },
      { tag: 'verified', count: 1 },
    ])

    expect(
      mergeSelectedRunFacetCounts(facets.models, new Set(['missing-model']))
    ).toEqual([
      { value: 'claude-sonnet', count: 2 },
      { value: 'gpt-5', count: 1 },
      { value: 'missing-model', count: 0 },
    ])

    // OR within Model (gpt-5 OR claude-sonnet), AND with Agent (codex-cli) -> runA, runB
    expect(
      filterEvalRunSummaries([runA, runB, runC, runD], {
        models: new Set(['gpt-5', 'claude-sonnet']),
        agents: new Set(['codex-cli']),
        sources: new Set(),
        localTags: new Set(),
        hasNote: false,
      }).map(r => r.id)
    ).toEqual(['r-a', 'r-b'])

    // OR within Local tags (flaky OR hasNote) -> runA (has note), runB (flaky), runC (has note)
    expect(
      filterEvalRunSummaries([runA, runB, runC, runD], {
        models: new Set(),
        agents: new Set(),
        sources: new Set(),
        localTags: new Set(['flaky']),
        hasNote: true,
      }).map(r => r.id)
    ).toEqual(['r-a', 'r-b', 'r-c'])

    // AND across Source (parquet) and hasNote -> runC only
    expect(
      filterEvalRunSummaries([runA, runB, runC, runD], {
        models: new Set(),
        agents: new Set(),
        sources: new Set(['parquet']),
        localTags: new Set(),
        hasNote: true,
      }).map(r => r.id)
    ).toEqual(['r-c'])

    // AND across Reasoning (high) and Prompt (guided) -> runC only
    expect(
      filterEvalRunSummaries([runA, runB, runC, runD], {
        models: new Set(),
        agents: new Set(),
        sources: new Set(),
        reasoningLevels: new Set(['high']),
        promptVariants: new Set(['guided']),
        localTags: new Set(),
        hasNote: false,
      }).map(r => r.id)
    ).toEqual(['r-c'])
  })

  it('computes k>1 Pass^k case cells, sorts Pass^k with nulls last, and maps/parses eval-table-columns safely', () => {
    const allPassRepeat = makeCase({
      id: 'c-all-pass',
      results: [
        makeResult({
          id: 'ap-1',
          repeatIndex: 0,
          grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
        }),
        makeResult({
          id: 'ap-2',
          repeatIndex: 1,
          grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
        }),
      ],
    })
    const flakyRepeat = makeCase({
      id: 'c-flaky',
      results: [
        makeResult({
          id: 'fl-1',
          repeatIndex: 0,
          grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
        }),
        makeResult({
          id: 'fl-2',
          repeatIndex: 1,
          grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
        }),
      ],
    })
    const scoreOnlyRepeat = makeCase({
      id: 'c-ungraded',
      results: [
        makeResult({
          id: 'so-1',
          repeatIndex: 0,
          status: 'completed',
          grades: [makeGrade({ name: 'reward', passed: null, score: 0.7 })],
        }),
        makeResult({
          id: 'so-2',
          repeatIndex: 1,
          status: 'completed',
          grades: [makeGrade({ name: 'reward', passed: null, score: 0.8 })],
        }),
      ],
    })

    expect(computeCasePassPowKCell(allPassRepeat, 'reward')).toMatchObject({
      dot: 'none',
      valueText: '100%',
      sortScore: 1,
    })
    expect(computeCasePassPowKCell(flakyRepeat, 'reward')).toMatchObject({
      dot: 'fail',
      valueText: '0%',
      sortScore: 0,
    })
    expect(computeCasePassPowKCell(scoreOnlyRepeat, 'reward')).toEqual(
      EMPTY_GRADER_CELL
    )

    const repeatedRun: EvalRunDetail = {
      ...makeSummary({ repeatCount: 2 }),
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [allPassRepeat, scoreOnlyRepeat, flakyRepeat],
    }
    const builtRows = buildEvalTreeRows(
      repeatedRun,
      repeatedRun.cases,
      new Set()
    )
    expect(
      builtRows.find(r => r.id === 'case:c-all-pass')?.passPowKCell
    ).toMatchObject({
      valueText: '100%',
    })
    expect(
      builtRows.find(r => r.id === 'case:c-all-pass:rep:ap-1')?.passPowKCell
    ).toEqual(EMPTY_GRADER_CELL)

    expect(
      sortEvalCases(
        repeatedRun.cases,
        { key: 'passPowK', direction: 'asc' },
        'reward'
      ).map(c => c.id)
    ).toEqual(['c-flaky', 'c-all-pass', 'c-ungraded'])
    expect(
      sortEvalCases(
        repeatedRun.cases,
        { key: 'passPowK', direction: 'desc' },
        'reward'
      ).map(c => c.id)
    ).toEqual(['c-all-pass', 'c-flaky', 'c-ungraded'])

    expect(
      evalColumnOverrideToken(
        { kind: 'grader', id: 'grader:reward', key: 'reward' },
        'reward'
      )
    ).toBe('grader:primary')
    expect(
      evalColumnOverrideToken(
        { kind: 'grader', id: 'grader:accuracy', key: 'accuracy' },
        'reward'
      )
    ).toBe('grader:accuracy')
    expect(
      evalColumnOverrideToken(
        { kind: 'passPowK', id: 'passPowK', key: 'passPowK' },
        'reward'
      )
    ).toBe('passPowK')

    expect(parseStoredEvalTableColumns('not-json')).toEqual({
      disabled: [],
      enabled: [],
    })
    expect(parseStoredEvalTableColumns('[1, 2]')).toEqual({
      disabled: [],
      enabled: [],
    })
    expect(
      parseStoredEvalTableColumns(
        JSON.stringify({
          disabled: ['grader:primary', 42],
          enabled: ['duration', null],
        })
      )
    ).toEqual({
      disabled: ['grader:primary'],
      enabled: ['duration'],
    })

    if (typeof localStorage !== 'undefined') {
      localStorage.clear()
      writeStoredEvalTableColumns({
        disabled: ['grader:primary'],
        enabled: ['duration'],
      })
      expect(readStoredEvalTableColumns()).toEqual({
        disabled: ['grader:primary'],
        enabled: ['duration'],
      })
      localStorage.clear()
    }
  })

  it('groups turnStepID steps into unified turns, resolves subagent containment across attached tools, builds Phase capsules <= 6, and rolls up turn rows', () => {
    const turnStepsFixture: EvalStep[] = [
      makeStep({
        id: 'm-1',
        ordinal: 0,
        depth: 0,
        childCount: 2,
        kind: 'model',
        name: 'claude-sonnet',
        duration: 500_000_000n,
        totalTokens: 1200n,
        cost: 0.01,
        costCurrency: 'USD',
        traceId: '11111111111111111111111111111111',
        spanId: '1111111111111111',
      }),
      makeStep({
        id: 't-1b',
        ordinal: 2,
        turnStepID: 'm-1',
        parentStepID: 'm-1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'bash',
        duration: 250_000_000n,
      }),
      makeStep({
        id: 't-1a',
        ordinal: 1,
        turnStepID: 'm-1',
        parentStepID: 'm-1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'skill',
        duration: 150_000_000n,
      }),
      makeStep({
        id: 'm-2',
        ordinal: 3,
        depth: 0,
        childCount: 2,
        kind: 'model',
        name: 'claude-sonnet',
        duration: 400_000_000n,
        totalTokens: 800n,
        cost: 0.005,
        costCurrency: 'USD',
      }),
      makeStep({
        id: 't-2a',
        ordinal: 4,
        turnStepID: 'm-2',
        parentStepID: 'm-2',
        depth: 1,
        childCount: 1,
        kind: 'tool',
        name: 'task',
        hasError: true,
        errorMessage: 'invalid',
        duration: 100_000_000n,
      }),
      makeStep({
        id: 'm-sub',
        ordinal: 5,
        parentStepID: 't-2a',
        depth: 2,
        childCount: 1,
        kind: 'model',
        name: 'claude-haiku',
        duration: 200_000_000n,
      }),
      makeStep({
        id: 't-sub-1',
        ordinal: 6,
        turnStepID: 'm-sub',
        parentStepID: 'm-sub',
        depth: 3,
        childCount: 0,
        kind: 'tool',
        name: 'bash',
        duration: 50_000_000n,
      }),
      makeStep({
        id: 't-sub-2',
        ordinal: 7,
        turnStepID: 'm-sub',
        parentStepID: 'm-sub',
        depth: 3,
        childCount: 0,
        kind: 'tool',
        name: 'bash',
        duration: 50_000_000n,
      }),
      makeStep({
        id: 'm-final',
        ordinal: 8,
        depth: 0,
        childCount: 0,
        kind: 'model',
        name: 'claude-sonnet',
        duration: 300_000_000n,
      }),
      makeStep({
        id: 't-orphan',
        ordinal: 9,
        turnStepID: 'missing-turn-id',
        kind: 'tool',
        name: 'read_file',
        duration: 20_000_000n,
      }),
    ]

    const treeNodes = resolveEvalStepTree(turnStepsFixture)
    expect(
      treeNodes.map(n => ({
        id: n.step.id,
        attached: n.turnSteps.map(s => s.id),
        depth: n.depth,
        childCount: n.childCount,
      }))
    ).toEqual([
      { id: 'm-1', attached: ['t-1a', 't-1b'], depth: 0, childCount: 0 },
      { id: 'm-2', attached: ['t-2a'], depth: 0, childCount: 1 },
      {
        id: 'm-sub',
        attached: ['t-sub-1', 't-sub-2'],
        depth: 1,
        childCount: 0,
      },
      { id: 'm-final', attached: [], depth: 0, childCount: 0 },
      { id: 't-orphan', attached: [], depth: 0, childCount: 0 },
    ])

    expect(resolveTurnGroupForStep(turnStepsFixture, 't-1b')).toEqual({
      rootStep: turnStepsFixture[0],
      turnSteps: [turnStepsFixture[2], turnStepsFixture[1]],
    })
    expect(resolveAncestorTurnIDs(turnStepsFixture, 't-sub-2')).toEqual(['m-2'])
    expect(
      findClosestVisibleStepID(
        turnStepsFixture,
        't-sub-2',
        id => id === 'm-2' || id === 'm-1'
      )
    ).toBe('m-2')

    expect(
      formatEvalTurnRowLabel(treeNodes[0]!.step, treeNodes[0]!.turnSteps)
    ).toEqual({
      label: 'skill · bash',
      qualifier: '',
      iconKind: 'tool',
    })
    expect(
      formatEvalTurnRowLabel(treeNodes[2]!.step, treeNodes[2]!.turnSteps)
    ).toEqual({
      label: 'bash',
      qualifier: '[2]',
      iconKind: 'tool',
    })
    expect(
      formatEvalTurnRowLabel(treeNodes[1]!.step, [
        treeNodes[1]!.turnSteps[0]!,
        makeStep({ id: 't-extra-1', kind: 'tool', name: 'task' }),
        makeStep({ id: 't-extra-2', kind: 'tool', name: 'bash' }),
      ])
    ).toEqual({
      label: 'task [2] · bash',
      qualifier: '',
      iconKind: 'tool',
    })
    expect(formatEvalTurnRowLabel(treeNodes[3]!.step, [])).toEqual({
      label: 'claude-sonnet',
      qualifier: '',
      iconKind: 'model',
    })

    const turn1Metrics = summarizeEvalTurnMetrics(
      treeNodes[0]!.step,
      treeNodes[0]!.turnSteps
    )
    expect(turn1Metrics).toMatchObject({
      hasError: false,
      hasToolError: false,
      toolCallCount: 2,
      duration: 900_000_000n,
      totalTokens: 1200n,
      cost: 0.01,
      costCurrency: 'USD',
    })

    const unhydratedResult = makeResult({
      id: 'res-unhydrated',
      turnCount: 15,
      stepCount: 42,
      turnMask: 'tttttEtttttttta',
      steps: [],
    })
    expect(resultTurnCount(unhydratedResult)).toBe(15)

    const maskCapsules = buildPhaseCapsules({
      turnCount: unhydratedResult.turnCount,
      turnMask: unhydratedResult.turnMask,
      stepCount: unhydratedResult.stepCount,
    })
    expect(maskCapsules).toEqual([
      expect.objectContaining({
        slotIndex: 0,
        kind: 'tool',
        startIndex: 0,
        endIndex: 5,
        turnCount: 5,
        hasError: false,
        tooltip: 'Turns 1 to 5 · 5 turns',
      }),
      expect.objectContaining({
        slotIndex: 1,
        kind: 'error',
        startIndex: 5,
        endIndex: 6,
        turnCount: 1,
        errorIndices: [5],
        hasError: true,
        tooltip: 'Turn 6 · Failed turn',
      }),
      expect.objectContaining({
        slotIndex: 2,
        kind: 'tool',
        startIndex: 6,
        endIndex: 15,
        turnCount: 9,
        hasError: false,
        tooltip: 'Turns 7 to 15 · 9 turns',
      }),
    ])
    for (const c of maskCapsules) {
      expect(c.tooltip).not.toMatch(/[—–]/)
    }

    // Hydrated capsules with >6 stretches coalesce down cleanly to <= 6 and filter-dim mismatched errors.
    const denseHydratedCapsules = buildPhaseCapsules({
      steps: [
        makeStep({ id: 'h-1', kind: 'model' }),
        makeStep({
          id: 'h-1t',
          turnStepID: 'h-1',
          kind: 'tool',
          name: 'skill',
        }),
        makeStep({ id: 'h-2', kind: 'model' }),
        makeStep({
          id: 'h-2t',
          turnStepID: 'h-2',
          kind: 'tool',
          name: 'bash',
        }),
        makeStep({ id: 'h-3', kind: 'model' }), // 'a'
        makeStep({ id: 'h-4', kind: 'model' }),
        makeStep({
          id: 'h-4t',
          turnStepID: 'h-4',
          kind: 'tool',
          name: 'bash',
          hasError: true,
          errorMessage: 'invalid',
        }),
        makeStep({ id: 'h-5', kind: 'model' }),
        makeStep({
          id: 'h-5t',
          turnStepID: 'h-5',
          kind: 'tool',
          name: 'bash',
        }),
        makeStep({ id: 'h-6', kind: 'model' }), // 'a'
        makeStep({ id: 'h-7', kind: 'model' }),
        makeStep({
          id: 'h-7t',
          turnStepID: 'h-7',
          kind: 'tool',
          name: 'bash',
          hasError: true,
          errorMessage: 'timeout',
        }),
        makeStep({ id: 'h-8', kind: 'model' }),
        makeStep({
          id: 'h-8t',
          turnStepID: 'h-8',
          kind: 'tool',
          name: 'grep',
        }),
        makeStep({ id: 'h-9', kind: 'model' }), // final 'a'
      ],
      matchedStepIDs: new Set(['h-7t']),
    })
    expect(denseHydratedCapsules.length).toBeLessThanOrEqual(6)
    const errCapsules = denseHydratedCapsules.filter(c => c.kind === 'error')
    expect(errCapsules).toHaveLength(2)
    expect(errCapsules[0]?.dimError).toBe(true)
    expect(errCapsules[0]?.tooltip).toBe('Turn 4 · Failed bash (invalid)')
    expect(errCapsules[1]?.dimError).toBe(false)
    expect(errCapsules[1]?.tooltip).toBe('Turn 7 · Failed bash (timeout)')
    expect(denseHydratedCapsules.at(-1)?.kind).toBe('tool')
    expect(denseHydratedCapsules.at(-1)?.tooltip).toBe(
      'Turns 8 to 9 · 2 turns (1 grep)'
    )

    // Rolled-up single-run tree uses turn counts and emits 1 leaf row per model+tool turn.
    const turnCase = makeCase({
      id: 'c-turns',
      toolCallCount: 5,
      hasToolError: true,
      results: [
        makeResult({
          id: 'r-turns',
          caseID: 'c-turns',
          turnCount: 5,
          stepCount: turnStepsFixture.length,
          turnMask: 'ssmma',
          steps: turnStepsFixture,
        }),
      ],
    })
    const turnRunDetail: EvalRunDetail = {
      id: 'run-turns',
      dataset: 'orca-bench',
      name: 'claude-sonnet + harbor',
      source: 'harbor',
      sourceEvalID: null,
      model: 'claude-sonnet',
      agent: 'harbor',
      promptVariant: null,
      observedTimestamp: 1_700_000_000_000_000_000n,
      startTime: null,
      endTime: null,
      duration: null,
      inputTokens: null,
      outputTokens: null,
      totalTokens: null,
      cost: null,
      costCurrency: 'USD',
      summaryGrades: [],
      caseCount: 1,
      resultCount: 1,
      repeatCount: null,
      passedCount: 0,
      failedCount: 1,
      hasPassRule: true,
      hasError: true,
      toolCallCount: 5,
      hasToolError: true,
      primaryMetric: null,
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [turnCase],
    }
    const turnRows = buildEvalTreeRows(turnRunDetail, [turnCase], new Set())
    expect(turnRows[0]?.tree.childrenCount).toBe(5)
    expect(turnRows[0]?.stepsBar?.turnCount).toBe(5)
    const turnRow1 = turnRows.find(r => r.stepID === 'm-1')!
    expect(turnRow1.label).toBe('skill · bash')
    expect(turnRow1.stepKind).toBe('tool')
    expect(turnRow1.toggleKey).toBeNull()
    expect(turnRow1.tree.childrenCount).toBe(0)
    expect(turnRow1.toolsCell.text).toBe('2')
    expect(turnRow1.durationCell.text).toBe('900.0 ms')
    expect(turnRow1.tokensCell.text).toBe('1.2k')

    const turnRow2 = turnRows.find(r => r.stepID === 'm-2')!
    expect(turnRow2.label).toBe('task')
    expect(turnRow2.hasError).toBe(true)
    expect(turnRow2.tree.childrenCount).toBe(1)
    expect(turnRow2.toggleKey).not.toBeNull()

    const subTurnRow = turnRows.find(r => r.stepID === 'm-sub')!
    expect(subTurnRow.depth).toBe(2)
    expect(subTurnRow.label).toBe('bash')
    expect(subTurnRow.qualifier).toBe('[2]')
    expect(subTurnRow.tree.childrenCount).toBe(0)

    expect(computeStepsRulerAxis(0)).toEqual({
      layoutDurationNs: 0n,
      unit: '',
      intervalNs: 1n,
      ticks: [],
    })
    expect(computeStepsRulerAxis(1)).toEqual({
      layoutDurationNs: 1n,
      unit: '',
      intervalNs: 1n,
      ticks: [
        { value: 0, offsetPercent: 0, label: '0' },
        { value: 1, offsetPercent: 100, label: '1' },
      ],
    })
    expect(computeStepsRulerAxis(10, 2)).toEqual({
      layoutDurationNs: 10n,
      unit: '',
      intervalNs: 5n,
      ticks: [
        { value: 0, offsetPercent: 0, label: '0' },
        { value: 5, offsetPercent: 50, label: '5' },
        { value: 10, offsetPercent: 100, label: '10' },
      ],
    })
    expect(computeStepsRulerAxis(243, 2)).toEqual({
      layoutDurationNs: 243n,
      unit: '',
      intervalNs: 100n,
      ticks: [
        { value: 0, offsetPercent: 0, label: '0' },
        { value: 100, offsetPercent: 41.15, label: '100' },
        { value: 200, offsetPercent: 82.3, label: '200' },
      ],
    })
    expect(computeStepsRulerAxis(243, 4)).toEqual({
      layoutDurationNs: 243n,
      unit: '',
      intervalNs: 50n,
      ticks: [
        { value: 0, offsetPercent: 0, label: '0' },
        { value: 50, offsetPercent: 20.57, label: '50' },
        { value: 100, offsetPercent: 41.15, label: '100' },
        { value: 150, offsetPercent: 61.72, label: '150' },
        { value: 200, offsetPercent: 82.3, label: '200' },
      ],
    })
    expect(computeStepsRulerAxis(1000, 2)).toEqual({
      layoutDurationNs: 1000n,
      unit: '',
      intervalNs: 500n,
      ticks: [
        { value: 0, offsetPercent: 0, label: '0' },
        { value: 500, offsetPercent: 50, label: '500' },
        { value: 1000, offsetPercent: 100, label: '1,000' },
      ],
    })
  })

  it('sorts cases by total displayed case steps and applies hydrated trial error fallback', () => {
    const stepCases: EvalCase[] = [
      makeCase({
        id: 'c-single-high-max',
        name: 'Single 6',
        results: [
          makeResult({
            id: 'r-s6',
            caseID: 'c-single-high-max',
            turnCount: 6,
            stepCount: 6,
          }),
        ],
      }),
      makeCase({
        id: 'c-multi-higher-total',
        name: 'Multi 4+4',
        results: [
          makeResult({
            id: 'r-m1',
            caseID: 'c-multi-higher-total',
            repeatIndex: 0,
            turnCount: 4,
            stepCount: 4,
          }),
          makeResult({
            id: 'r-m2',
            caseID: 'c-multi-higher-total',
            repeatIndex: 1,
            turnCount: 4,
            stepCount: 4,
          }),
        ],
      }),
      makeCase({
        id: 'c-zero',
        name: 'Zero',
        results: [makeResult({ id: 'r-z', caseID: 'c-zero', stepCount: 0 })],
      }),
    ]

    expect(
      sortEvalCases(stepCases, { key: 'steps', direction: 'asc' }, null).map(
        c => c.id
      )
    ).toEqual(['c-single-high-max', 'c-multi-higher-total', 'c-zero'])
    expect(
      sortEvalCases(stepCases, { key: 'steps', direction: 'desc' }, null).map(
        c => c.id
      )
    ).toEqual(['c-multi-higher-total', 'c-single-high-max', 'c-zero'])

    const healthySteps = [
      makeStep({ id: 'st-1', kind: 'model', name: 'claude-sonnet' }),
      makeStep({
        id: 'st-1t',
        turnStepID: 'st-1',
        kind: 'tool',
        name: 'bash',
      }),
      makeStep({ id: 'st-2', kind: 'model', name: 'claude-sonnet' }),
    ]
    const hydratedTrialErrCapsules = buildPhaseCapsules({
      steps: healthySteps,
      hasErrorFallback: true,
    })
    expect(hydratedTrialErrCapsules).toEqual([
      expect.objectContaining({
        kind: 'tool',
        startIndex: 0,
        endIndex: 1,
        hasError: false,
      }),
      expect.objectContaining({
        kind: 'error',
        startIndex: 1,
        endIndex: 2,
        errorIndices: [1],
        hasError: true,
        dimError: false,
        tooltip: 'Turn 2 · Failed turn',
      }),
    ])

    const dimmedHydratedCapsules = buildPhaseCapsules({
      steps: healthySteps,
      hasErrorFallback: true,
      matchedStepIDs: new Set(['unrelated-step']),
    })
    expect(dimmedHydratedCapsules[1]).toMatchObject({
      kind: 'error',
      hasError: true,
      dimError: true,
    })
  })

  it('formats bounded tool input previews across body types and propagates them to unified turn rows', () => {
    expect(formatAttributeValueBodyPreview(null)).toBeNull()
    expect(
      formatAttributeValueBodyPreview({
        kind: 'string',
        value: `line1\n  ${'x'.repeat(305)}`,
      })
    ).toBe(`line1 ${'x'.repeat(293)}…`)

    const longKey = 'k'.repeat(40)
    const longNested = 'y'.repeat(240)
    expect(
      formatAttributeValueBodyPreview({
        kind: 'map',
        value: [
          { key: 'command', value: { kind: 'string', value: 'ls\n-la' } },
          { key: 'count', value: { kind: 'int64', value: 4n } },
          { key: longKey, value: { kind: 'string', value: longNested } },
          { key: 'extra', value: { kind: 'bool', value: true } },
        ],
      })
    ).toBe(
      `{command: "ls -la", count: 4, ${'k'.repeat(32)}…: "${'y'.repeat(200)}…", … (+1 fields)}`
    )

    expect(
      formatAttributeValueBodyPreview({
        kind: 'array',
        value: [
          {
            kind: 'map',
            value: [{ key: 'a', value: { kind: 'bool', value: true } }],
          },
          { kind: 'array', value: [{ kind: 'empty', value: null }] },
          { kind: 'bytes', value: 'YWJj' },
          { kind: 'double', value: -0 },
        ],
      })
    ).toBe(
      '[object (1 fields), array (1 items), bytes (base64): YWJj, … (+1 items)]'
    )

    const toolWithServerPreview = makeStep({
      id: 't-preview',
      kind: 'tool',
      name: 'bash',
      inputPreview: '{command: "otel-desktop-viewer stats"}',
      input: null,
    })
    expect(resolveToolStepInputPreview(toolWithServerPreview)).toBe(
      '{command: "otel-desktop-viewer stats"}'
    )
    expect(toolStepPreviewDescription(toolWithServerPreview)).toBe(
      '{command: "otel-desktop-viewer stats"}'
    )

    const toolWithErrorFallback = makeStep({
      id: 't-fallback',
      kind: 'tool',
      name: 'bash',
      inputPreview: 'empty',
      input: { kind: 'empty', value: null },
      errorMessage: 'exit status 2',
      hasError: true,
    })
    expect(resolveToolStepInputPreview(toolWithErrorFallback)).toBeUndefined()
    expect(toolStepPreviewDescription(toolWithErrorFallback)).toBe(
      'exit status 2'
    )

    const turnModel = makeStep({
      id: 'm-1',
      kind: 'model',
      name: 'gpt-5',
      input: { kind: 'string', value: 'full prompt should not show' },
    })
    const turnTool = makeStep({
      id: 't-1',
      turnStepID: 'm-1',
      parentStepID: 'm-1',
      kind: 'tool',
      name: 'bash',
      inputPreview: '{command: "pwd"}',
      input: null,
    })
    const soloModel = makeStep({
      id: 'm-2',
      kind: 'model',
      name: 'gpt-5',
      input: { kind: 'string', value: 'summarize findings' },
    })

    expect(resolveTurnRowInputPreview(turnModel, [turnTool])).toBe(
      '{command: "pwd"}'
    )
    expect(resolveTurnRowInputPreview(soloModel, [])).toBeNull()
    expect(resolveTurnRowInputPreview(toolWithServerPreview, [])).toBe(
      '{command: "otel-desktop-viewer stats"}'
    )

    const run: EvalRunDetail = {
      ...makeSummary({
        caseCount: 1,
        resultCount: 1,
        passedCount: 1,
        failedCount: 0,
      }),
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [
        makeCase({
          id: 'c-1',
          results: [
            makeResult({
              id: 'r-1',
              steps: [turnModel, turnTool, soloModel],
            }),
          ],
        }),
      ],
    }
    const rows = buildEvalTreeRows(run, run.cases, new Set())
    expect(rows[0]!.inputPreview).toBeNull()
    expect(rows[1]!.id).toBe('case:c-1:step:m-1')
    expect(rows[1]!.inputPreview).toBe('{command: "pwd"}')
    expect(rows[2]!.id).toBe('case:c-1:step:m-2')
    expect(rows[2]!.inputPreview).toBeNull()
  })

  it('merges consecutive empty columns after Steps only for preview rows', () => {
    const cols = ['steps', 'reward', 'passPowK', 'cost', 'duration']
    const nonEmpty = new Set(['steps', 'cost'])
    expect(
      buildRowColumnSpans(
        cols,
        true,
        c => c === 'steps',
        c => !nonEmpty.has(c)
      )
    ).toEqual([
      { col: 'steps', colspan: 3 },
      { col: 'cost', colspan: 1 },
      { col: 'duration', colspan: 1 },
    ])

    expect(
      buildRowColumnSpans(
        cols,
        true,
        c => c === 'steps',
        c => c !== 'steps'
      )
    ).toEqual([{ col: 'steps', colspan: 5 }])

    expect(
      buildRowColumnSpans(
        cols,
        false,
        c => c === 'steps',
        c => !nonEmpty.has(c)
      )
    ).toEqual(cols.map(col => ({ col, colspan: 1 })))
  })

  it('builds coalesced phase errorTicks, combined cross-trial ticks, and mixed coalesced capsule errorTicks', () => {
    expect(buildPhaseErrorTicks({ turnCount: 0, steps: [] })).toEqual([])
    expect(
      buildPhaseErrorTicks({ turnCount: 4, turnMask: 'ttta', steps: [] })
    ).toEqual([])

    // Consecutive errors with matching isMatchedError coalesce; differing match states stay separate.
    const matchedTicks = buildPhaseErrorTicks({
      turnCount: 6,
      turnMask: 'tEEEtE',
      unhydratedErrorOrders: [1, 2, 3, 5],
      matchedErrorOrders: new Set([1, 2]),
      steps: [],
    })
    expect(matchedTicks).toEqual([
      {
        offsetPercent: (1 / 6) * 100,
        widthPercent: (2 / 6) * 100,
        dimmed: false,
        turnIndex: 1,
      },
      {
        offsetPercent: (3 / 6) * 100,
        widthPercent: (1 / 6) * 100,
        dimmed: true,
        turnIndex: 3,
      },
      {
        offsetPercent: (5 / 6) * 100,
        widthPercent: (1 / 6) * 100,
        dimmed: true,
        turnIndex: 5,
      },
    ])

    // Combined ticks skip weight <= 0 and scale each part cleanly against the single denominator.
    const combined = buildCombinedErrorTicks([
      { weight: 0, options: { turnCount: 0, hasErrorFallback: true } },
      {
        weight: 2,
        resultID: 'res-a',
        options: { turnCount: 2, turnMask: 'tE', steps: [] },
      },
      {
        weight: 6,
        resultID: 'res-b',
        options: {
          turnCount: 6,
          turnMask: 'EEtttt',
          unhydratedErrorOrders: [0, 1],
          matchedErrorOrders: new Set([0]),
          steps: [],
        },
      },
    ])
    expect(combined).toEqual([
      {
        offsetPercent: (1 / 8) * 100,
        widthPercent: (1 / 8) * 100,
        dimmed: false,
        turnIndex: 1,
        resultID: 'res-a',
      },
      {
        offsetPercent: (2 / 8) * 100,
        widthPercent: (1 / 8) * 100,
        dimmed: false,
        turnIndex: 0,
        resultID: 'res-b',
      },
      {
        offsetPercent: (3 / 8) * 100,
        widthPercent: (1 / 8) * 100,
        dimmed: true,
        turnIndex: 1,
        resultID: 'res-b',
      },
    ])

    // Dense alternating error/clean turns (> MAX_PHASE_CAPSULES) emit relative errorTicks only on mixed coalesced capsules.
    const mixedCapsules = buildPhaseCapsules({
      turnCount: 10,
      turnMask: 'tEtEtEtEtE',
      unhydratedErrorOrders: [1, 3, 5, 7, 9],
      matchedErrorOrders: new Set([3]),
      steps: [],
    })
    expect(mixedCapsules.length).toBeLessThanOrEqual(6)
    const mixed = mixedCapsules.filter(
      c => c.errorTicks !== undefined && c.errorTicks.length > 0
    )
    expect(mixed.length).toBeGreaterThan(0)
    for (const capsule of mixed) {
      expect(capsule.kind).toBe('error')
      expect(capsule.errorIndices.length).toBeLessThan(capsule.turnCount)
      for (const tick of capsule.errorTicks!) {
        expect(tick.offsetPercent).toBeGreaterThanOrEqual(0)
        expect(tick.offsetPercent + tick.widthPercent).toBeLessThanOrEqual(
          100.0001
        )
      }
    }
    const pureErrorCapsules = mixedCapsules.filter(
      c => c.kind === 'error' && c.errorIndices.length === c.turnCount
    )
    for (const pure of pureErrorCapsules) {
      expect(pure.errorTicks).toBeUndefined()
    }
  })

  it('resolves primary failed child step IDs and first failed result/turn across hydrated and unhydrated trials', () => {
    const steps: EvalStep[] = [
      makeStep({ id: 'm-1', ordinal: 0, kind: 'model', name: 'gpt-5' }),
      makeStep({
        id: 'obs-err',
        ordinal: 1,
        kind: 'observation',
        name: 'obs',
        turnStepID: 'm-1',
        hasError: true,
      }),
      makeStep({
        id: 'tool-err',
        ordinal: 2,
        kind: 'tool',
        name: 'bash',
        turnStepID: 'm-1',
        hasError: true,
        errorMessage: 'exit 1',
      }),
      makeStep({
        id: 'm-2',
        ordinal: 3,
        kind: 'model',
        name: 'gpt-5',
        hasError: true,
      }),
    ]
    // Prefers failed tool child over failed non-tool child on the same turn.
    expect(resolvePrimaryFailedChildStepID(steps, 'm-1')).toBe('tool-err')
    // Returns null when the turn has no failed child steps.
    expect(resolvePrimaryFailedChildStepID(steps, 'm-2')).toBeNull()
    expect(resolvePrimaryFailedChildStepID(steps, 'missing')).toBeNull()

    // Hydrated results find first failing turn index.
    expect(
      findFirstFailedResultAndTurn([
        makeResult({
          id: 'res-ok',
          steps: [
            makeStep({ id: 'ok-1', ordinal: 0, kind: 'model', name: 'gpt-5' }),
          ],
        }),
        makeResult({
          id: 'res-fail',
          steps: [
            makeStep({ id: 'f-0', ordinal: 0, kind: 'model', name: 'gpt-5' }),
            ...steps,
          ],
        }),
      ])
    ).toEqual({ resultID: 'res-fail', turnIndex: 1 })

    // Unhydrated results inspect turnMask first, then fallback to hasError/hasToolError.
    expect(
      findFirstFailedResultAndTurn([
        makeResult({ id: 'u-1', turnMask: 'ttt', steps: [] }),
        makeResult({ id: 'u-2', turnMask: 'ttEt', steps: [] }),
      ])
    ).toEqual({ resultID: 'u-2', turnIndex: 2 })
    expect(
      findFirstFailedResultAndTurn([
        makeResult({ id: 'u-fb', hasToolError: true, steps: [] }),
      ])
    ).toEqual({ resultID: 'u-fb', turnIndex: 0 })
    expect(
      findFirstFailedResultAndTurn([
        makeResult({ id: 'u-none', turnMask: 'tt', steps: [] }),
      ])
    ).toBeNull()
  })

  it('resolves 2-node and 3-node turnStepID cycles plus tails without dropping steps', () => {
    const twoNodeCycle = [
      makeStep({
        id: 'tail-2',
        ordinal: 0,
        kind: 'tool',
        name: 'tail_tool',
        turnStepID: 'cyc2-b',
      }),
      makeStep({
        id: 'cyc2-a',
        ordinal: 1,
        kind: 'model',
        name: 'gpt-5',
        turnStepID: 'cyc2-b',
      }),
      makeStep({
        id: 'cyc2-b',
        ordinal: 2,
        kind: 'tool',
        name: 'bash',
        turnStepID: 'cyc2-a',
      }),
    ]
    const tree2 = resolveEvalStepTree(twoNodeCycle)
    expect(tree2).toHaveLength(1)
    expect(tree2[0]!.step.id).toBe('cyc2-a')
    expect(tree2[0]!.turnSteps.map(s => s.id)).toEqual(['tail-2', 'cyc2-b'])

    const threeNodeCycle = [
      makeStep({
        id: 'tail-3',
        ordinal: 0,
        kind: 'tool',
        name: 'tail_3',
        turnStepID: 'cyc3-b',
      }),
      makeStep({
        id: 'cyc3-a',
        ordinal: 1,
        kind: 'model',
        name: 'gpt-5',
        turnStepID: 'cyc3-b',
      }),
      makeStep({
        id: 'cyc3-b',
        ordinal: 2,
        kind: 'tool',
        name: 'read',
        turnStepID: 'cyc3-c',
      }),
      makeStep({
        id: 'cyc3-c',
        ordinal: 3,
        kind: 'observation',
        name: 'env',
        hasError: true,
        turnStepID: 'cyc3-a',
      }),
    ]
    const tree3 = resolveEvalStepTree(threeNodeCycle)
    expect(tree3).toHaveLength(1)
    expect(tree3[0]!.step.id).toBe('cyc3-a')
    expect(tree3[0]!.turnSteps.map(s => s.id)).toEqual([
      'tail-3',
      'cyc3-b',
      'cyc3-c',
    ])
  })
})

describe('sibling trial sorting', () => {
  it('defaults numeric magnitude columns to desc and others to asc', () => {
    expect(defaultEvalTreeSortDirection('steps')).toBe('desc')
    expect(defaultEvalTreeSortDirection('duration')).toBe('desc')
    expect(defaultEvalTreeSortDirection('tools')).toBe('desc')
    expect(defaultEvalTreeSortDirection('tokens')).toBe('desc')
    expect(defaultEvalTreeSortDirection('cost')).toBe('desc')
    expect(defaultEvalTreeSortDirection('name')).toBe('asc')
    expect(defaultEvalTreeSortDirection('grader:reward')).toBe('asc')
    expect(defaultEvalTreeSortDirection('meta:difficulty')).toBe('asc')
    expect(defaultEvalTreeSortDirection('passPowK')).toBe('asc')
    expect(defaultEvalTreeSortDirection('passAt1')).toBe('asc')
  })

  it('sorts sibling trials by active column with nulls last and preserves Trial N labels', () => {
    const r1 = makeResult({
      id: 't1',
      repeatIndex: 0,
      duration: 20_000_000_000n,
      totalTokens: 500n,
      cost: 0.2,
      costCurrency: 'USD',
      steps: [
        makeStep({ id: 's1', ordinal: 0, name: 'first' }),
        makeStep({ id: 's2', ordinal: 1, name: 'second' }),
      ],
    })
    const r2 = makeResult({
      id: 't2',
      repeatIndex: 1,
      duration: null,
      totalTokens: 1_200n,
      cost: null,
      costCurrency: 'USD',
      steps: [],
    })
    const r3 = makeResult({
      id: 't3',
      repeatIndex: 2,
      duration: 50_000_000_000n,
      totalTokens: 200n,
      cost: 0.05,
      costCurrency: 'USD',
      steps: [],
    })
    const multiCase = makeCase({ id: 'c-sort', results: [r1, r2, r3] })
    const run: EvalRunDetail = {
      ...makeSummary(),
      traceId: null,
      spanId: null,
      config: null,
      metadata: null,
      graders: ['reward'],
      comparableRunIDs: [],
      cases: [multiCase],
    }
    const rowsByDuration = buildEvalTreeRows(
      run,
      [multiCase],
      new Set(),
      { kind: 'single', currency: 'USD' },
      '#68a5d5',
      { key: 'duration', direction: 'desc' }
    )
    const trialRows = rowsByDuration.filter(row => row.kind === 'repeat')
    expect(trialRows.map(row => row.label)).toEqual([
      'Trial 3',
      'Trial 1',
      'Trial 2',
    ])
    // Steps under Trial 1 stay chronological even when sorting desc.
    const stepRows = rowsByDuration.filter(row => row.kind === 'step')
    expect(stepRows.map(row => row.label)).toEqual(['first', 'second'])

    // Name sort keeps trials in original order.
    const kept = sortEvalCaseResults(
      [r1, r2, r3],
      { key: 'name', direction: 'desc' },
      'reward',
      new Map(),
      { kind: 'single', currency: 'USD' }
    )
    expect(kept.map(item => item.result.id)).toEqual(['t1', 't2', 't3'])
  })
})
