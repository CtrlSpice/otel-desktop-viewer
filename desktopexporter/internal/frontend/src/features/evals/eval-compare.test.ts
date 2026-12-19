import { describe, expect, it } from 'vitest'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'
import { EMPTY_GRADER_CELL, evalTreeRowDotColor } from './eval-tree'
import { getSeriesPalette } from '@/themes'
import { GRAPH_COLORS } from '@/themes/graph-inks'
import { AUTOMATIC_COLOR_SLOTS } from '@/themes/service-ink-slots'
import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
import {
  EVAL_FALLBACK_RUN_COLOR_SCOPE,
  assignEvalRunColors,
  buildEvalCompareColumnCatalog,
  buildEvalCompareTreeRows,
  buildEvalComparison,
  compareCaseKey,
  compareCaseOutcomeCategory,
  compareCaseRowID,
  compareCaseStatus,
  compareChildGraderTone,
  compareRepeatRowID,
  compareRunRowID,
  compareStepRowID,
  computeCompareCaseGraderCell,
  computeCompareFooterTotals,
  countCompareOutcomes,
  defaultCompareSort,
  defaultEvalRunColor,
  evalCanonicalFamilySlot,
  evalComparisonDownloadFilename,
  evalFamilyColor,
  evalFamilyColorIdentity,
  evalRunColorIdentity,
  filterEvalCompareRows,
  formatCostDelta,
  formatCountDelta,
  formatDurationDelta,
  formatScoreDelta,
  formatTokenDelta,
  nonErrorRunPalette,
  parseCompareRowID,
  resolveCompareSelection,
  resolveCompareTargetRunID,
  resolveEvalColorTarget,
  resolveUniqueEvalRunFallbackNames,
  resolveEvalModelFamily,
  scopeEvalCompareModel,
  serializeEvalComparisonJSON,
  sortCompareCaseSiblingRuns,
  sortCompareRows,
  sortEvalCompareTreeCases,
  swapCompareBase,
  uncheckCompareRun,
} from './eval-compare'
import { encodeStoredFacetKey } from './eval-annotations'

function makeGrade(overrides: Partial<EvalGrade> = {}): EvalGrade {
  return {
    id: 'g-1',
    sourceGradeID: null,
    name: 'reward',
    rawName: 'reward',
    grader: 'verifier',
    passed: true,
    score: 1,
    explanation: 'Matched expected root cause.',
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
    kind: 'tool',
    name: 'lookup_order',
    status: 'ok',
    errorMessage: null,
    hasError: false,
    input: null,
    output: null,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 180_000_000n,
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
    caseID: 'case-refund',
    sourceResultID: null,
    repeatIndex: null,
    ordinal: 0,
    status: 'passed',
    errorMessage: null,
    hasError: false,
    output: { kind: 'string', value: 'Refund denied under Section 4.2.' },
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: null,
    endTime: null,
    duration: 1_120_000_000n,
    inputTokens: 900n,
    outputTokens: 500n,
    totalTokens: 1_400n,
    cost: 0.0042,
    costCurrency: 'USD',
    traceId: '231d601694b04e819a2f44b1c08a0943',
    spanId: null,
    extras: null,
    toolCallCount: 2,
    hasToolError: false,
    grades: [makeGrade()],
    steps: [makeStep()],
    ...overrides,
  }
}

function makeCase(overrides: Partial<EvalCase> = {}): EvalCase {
  return {
    id: 'case-refund',
    sourceCaseID: 'refund-042',
    ordinal: 0,
    name: 'Refund eligibility',
    input: { kind: 'string', value: 'Can I still return these headphones?' },
    target: { kind: 'string', value: 'Deny refund under Section 4.2.' },
    metadata: null,
    hasError: false,
    toolCallCount: 2,
    hasToolError: false,
    results: [makeResult()],
    ...overrides,
  }
}

function makeRun(overrides: Partial<EvalRunDetail> = {}): EvalRunDetail {
  return {
    id: 'run-base',
    dataset: 'support-policy',
    name: 'gpt-5 + policy-v1',
    source: 'harbor',
    sourceEvalID: null,
    model: 'gpt-5',
    agent: null,
    promptVariant: 'policy-v1',
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: 1_700_000_000_000_000_000n,
    endTime: null,
    duration: 1_120_000_000n,
    inputTokens: 900n,
    outputTokens: 500n,
    totalTokens: 1_400n,
    cost: 0.0042,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: 2,
    resultCount: 2,
    repeatCount: null,
    passedCount: 2,
    failedCount: 0,
    hasPassRule: true,
    hasError: false,
    toolCallCount: 3,
    hasToolError: false,
    primaryMetric: { name: 'reward', meanScore: 1 },
    traceId: null,
    spanId: null,
    config: null,
    metadata: null,
    graders: ['reward', 'policy_citation'],
    comparableRunIDs: ['run-target'],
    cases: [
      makeCase({
        id: 'case-refund',
        ordinal: 0,
        name: 'Refund eligibility',
        results: [
          makeResult({
            grades: [
              makeGrade({ name: 'reward', score: 1, passed: true }),
              makeGrade({
                id: 'g-2',
                name: 'policy_citation',
                score: 1,
                passed: true,
              }),
            ],
          }),
        ],
      }),
      makeCase({
        id: 'case-ship',
        sourceCaseID: 'ship-010',
        ordinal: 1,
        name: 'Shipping delay',
        results: [
          makeResult({
            id: 'r-2',
            caseID: 'case-ship',
            duration: 900_000_000n,
            totalTokens: 1_000n,
            cost: 0.002,
            toolCallCount: 1,
            grades: [
              makeGrade({ name: 'reward', score: 1, passed: true }),
              makeGrade({
                id: 'g-4',
                name: 'policy_citation',
                score: 1,
                passed: true,
              }),
            ],
          }),
        ],
      }),
    ],
    ...overrides,
  }
}

describe('eval-compare pure comparison helpers', () => {
  it('assigns distinct automatic palette colours per run and honours independent per-run overrides', () => {
    const ids = [
      '11111111-1111-1111-1111-111111111111',
      '22222222-2222-2222-2222-222222222222',
      '33333333-3333-3333-3333-333333333333',
      '44444444-4444-4444-4444-444444444444',
      '55555555-5555-5555-5555-555555555555',
      '66666666-6666-6666-6666-666666666666',
    ]

    const darkAssigned = assignEvalRunColors(ids, 'madoromi-aki-yoru')
    const lightAssigned = assignEvalRunColors(ids, 'madoromi-aki-hiru')
    const allowedColors = new Set(
      nonErrorRunPalette('madoromi-aki-yoru').map(hex => hex.toLowerCase())
    )

    for (const assigned of [darkAssigned, lightAssigned]) {
      expect(assigned.size).toBe(ids.length)
      expect(new Set(assigned.values()).size).toBe(ids.length)
      for (const hex of assigned.values()) {
        expect(allowedColors.has(hex.toLowerCase())).toBe(true)
      }
    }

    // Overriding one run ID applies only to that run and keeps every run distinct.
    try {
      graphColorOverrides.set(EVAL_FALLBACK_RUN_COLOR_SCOPE, ids[1]!, '#e13870')
      const withOverride = assignEvalRunColors(ids, 'madoromi-aki-yoru')
      expect(withOverride.get(ids[1]!)).toBe('#e13870')
      expect(defaultEvalRunColor(ids[1]!, 'madoromi-aki-yoru')).toBe('#e13870')
      expect(withOverride.get(ids[0]!)).toBe(darkAssigned.get(ids[0]!))
      expect(new Set(withOverride.values()).size).toBe(ids.length)
    } finally {
      graphColorOverrides.set(EVAL_FALLBACK_RUN_COLOR_SCOPE, ids[1]!, null)
    }
  })

  it('formats score, duration, tool count, token, and cost deltas cleanly', () => {
    expect(formatScoreDelta(1, 0.25)).toEqual({ text: '-0.75', tone: 'neg' })
    expect(formatScoreDelta(0.5, 1)).toEqual({ text: '+0.50', tone: 'pos' })
    expect(formatScoreDelta(1, 1)).toEqual({ text: '0.00', tone: 'flat' })
    expect(formatScoreDelta(null, 1)).toBeNull()

    expect(formatDurationDelta(1_120_000_000n, 1_840_000_000n)).toEqual({
      text: '+720.0 ms',
      tone: 'neg',
    })
    expect(formatDurationDelta(1_120_000_000n, 940_000_000n)).toEqual({
      text: '-180.0 ms',
      tone: 'pos',
    })

    expect(formatCountDelta(2, 4)).toEqual({ text: '+2', tone: 'neg' })
    expect(formatCountDelta(2, 2)).toEqual({ text: '0', tone: 'flat' })

    expect(formatTokenDelta(1_400n, 2_100n)).toEqual({
      text: '+700',
      tone: 'neg',
    })
    expect(formatTokenDelta(1_400n, 1_300n)).toEqual({
      text: '-100',
      tone: 'pos',
    })

    expect(
      formatCostDelta(0.0042, 'USD', 0.0089, 'USD', {
        kind: 'single',
        currency: 'USD',
      })
    ).toEqual({
      text: '+$0.0047',
      tone: 'neg',
    })
    expect(
      formatCostDelta(0.0042, 'USD', 0.0031, 'USD', {
        kind: 'single',
        currency: 'USD',
      })
    ).toEqual({
      text: '-$0.0011',
      tone: 'pos',
    })
  })

  it('aligns Test cases by case_id, detects regressions, sorts regressed first, and serializes lossless JSON', () => {
    const baseRun = makeRun()
    const targetRun = makeRun({
      id: 'run-target',
      name: 'claude-4.5 + policy-v1',
      model: 'claude-4.5',
      duration: 2_640_000_000n,
      totalTokens: 3_100n,
      cost: 0.0109,
      passedCount: 1,
      failedCount: 1,
      primaryMetric: { name: 'reward', meanScore: 0.63 },
      cases: [
        makeCase({
          id: 'case-refund',
          ordinal: 0,
          name: 'Refund eligibility',
          toolCallCount: 4,
          results: [
            makeResult({
              id: 'r-t-1',
              errorMessage: 'Agent exceeded max_turns limit',
              duration: 1_840_000_000n,
              totalTokens: 2_100n,
              cost: 0.0089,
              traceId: '8f4a19b2e0714c339b85021a7d1e4012',
              toolCallCount: 4,
              grades: [
                makeGrade({
                  id: 'g-t-1',
                  name: 'reward',
                  score: 0.25,
                  passed: false,
                  explanation: 'Issued partial credit without escalation.',
                }),
                makeGrade({
                  id: 'g-t-2',
                  name: 'policy_citation',
                  score: 1,
                  passed: true,
                  explanation: 'Cited Section 4.2 accurately.',
                }),
              ],
              steps: [
                makeStep({
                  id: 'st-err',
                  kind: 'tool',
                  name: 'lookup_order',
                  hasError: true,
                  errorMessage: '504 Gateway Timeout',
                  duration: 820_000_000n,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'case-ship',
          sourceCaseID: 'ship-010',
          ordinal: 1,
          name: 'Shipping delay',
          results: [
            makeResult({
              id: 'r-t-2',
              caseID: 'case-ship',
              duration: 800_000_000n,
              totalTokens: 1_000n,
              cost: 0.002,
              toolCallCount: 1,
              grades: [
                makeGrade({ name: 'reward', score: 1, passed: true }),
                makeGrade({
                  id: 'g-t-4',
                  name: 'policy_citation',
                  score: 1,
                  passed: true,
                }),
              ],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [targetRun])
    expect(model.totalCases).toBe(2)
    expect(model.regressedCaseIDs).toEqual(['case-refund'])
    expect(model.graders).toEqual(['reward', 'policy_citation'])

    const refundRow = model.rows.find(r => r.caseID === 'case-refund')!
    expect(refundRow.hasRegression).toBe(true)
    const targetEntry = refundRow.entriesByRunID.get('run-target')!
    expect(targetEntry.primaryDelta).toEqual({ text: '-0.75', tone: 'neg' })
    expect(targetEntry.stepErrorCount).toBe(1)
    expect(targetEntry.errorMessages).toEqual([
      'Agent exceeded max_turns limit',
    ])
    expect(targetEntry.traceId).toBe('8f4a19b2e0714c339b85021a7d1e4012')

    const sorted = sortCompareRows(model.rows, baseRun.id, defaultCompareSort())
    expect(sorted.map(r => r.caseID)).toEqual(['case-refund', 'case-ship'])

    const targetTotals = model.totalsByRunID.get('run-target')!
    expect(targetTotals.primaryCell.qualifier).toBe('(1/2 pass)')
    expect(targetTotals.primaryDelta).toEqual({ text: '-0.38', tone: 'neg' })

    const serialized = serializeEvalComparisonJSON(model, refundRow)
    const parsed = JSON.parse(serialized)
    expect(parsed.caseID).toBe('case-refund')
    expect(parsed.runs).toHaveLength(2)
    expect(parsed.runs[1].primaryDelta).toBe('-0.75')
    expect(evalComparisonDownloadFilename(refundRow)).toBe(
      'eval-compare-case-refund.json'
    )
  })

  it('computes 6-column comparison cells, real column counts, visible totals, and Depth 1/2 EvalDetails selection without experiment trace fallback', () => {
    const baseRun = makeRun({
      traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      cases: [
        makeCase({
          id: 'c-1',
          sourceCaseID: 'case-1',
          ordinal: 0,
          name: 'case-1',
          metadata: {
            kind: 'map',
            value: [
              { key: 'service', value: { kind: 'string', value: 'cart' } },
            ],
          },
          results: [
            makeResult({
              id: 'r-b-1',
              caseID: 'c-1',
              traceId: null,
              duration: 1_000_000_000n,
              totalTokens: 1_000n,
              cost: 0.02,
              toolCallCount: 2,
              grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
              steps: [
                makeStep({
                  id: 's-b-1',
                  kind: 'tool',
                  name: 'lookup_order',
                  duration: 200_000_000n,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-2',
          sourceCaseID: 'case-2',
          ordinal: 1,
          name: 'case-2',
          metadata: null,
          results: [
            makeResult({
              id: 'r-b-2',
              caseID: 'c-2',
              traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
              duration: 2_000_000_000n,
              totalTokens: 2_000n,
              cost: 0.04,
              toolCallCount: 1,
              grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
              steps: [],
            }),
          ],
        }),
      ],
      graders: ['reward'],
    })

    const targetRun = makeRun({
      id: 'run-target',
      name: 'claude-sonnet',
      cases: [
        makeCase({
          id: 'c-1',
          sourceCaseID: 'case-1',
          ordinal: 0,
          name: 'case-1',
          results: [
            makeResult({
              id: 'r-t-1',
              caseID: 'c-1',
              traceId: null,
              duration: 1_500_000_000n,
              totalTokens: 1_500n,
              cost: 0.03,
              toolCallCount: 3,
              grades: [makeGrade({ name: 'reward', score: 0, passed: false })],
              steps: [
                makeStep({
                  id: 's-t-1',
                  kind: 'tool',
                  name: 'lookup_order',
                  hasError: true,
                  errorMessage: 'timeout',
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-2',
          sourceCaseID: 'case-2',
          ordinal: 1,
          name: 'case-2',
          results: [
            makeResult({
              id: 'r-t-2',
              caseID: 'c-2',
              traceId: null,
              duration: 2_000_000_000n,
              totalTokens: 2_000n,
              cost: 0.04,
              toolCallCount: 1,
              grades: [makeGrade({ name: 'reward', score: 1, passed: true })],
              steps: [],
            }),
          ],
        }),
      ],
      graders: ['reward'],
    })

    const model = buildEvalComparison(baseRun, [targetRun])

    // Result-level traceId stays null instead of silently inheriting baseRun.traceId.
    expect(model.rows[0].entriesByRunID.get('run-base')?.traceId).toBeNull()
    expect(model.rows[1].entriesByRunID.get('run-base')?.traceId).toBe(
      'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
    )

    // Catalog puts Steps first, graders and cross-run Pass^k/Pass@1 next, then other run fields and metadata.
    const catalog = buildEvalCompareColumnCatalog(model)
    expect(catalog.map(c => c.id)).toEqual([
      'steps',
      'grader:reward',
      'passPowK',
      'passAt1',
      'duration',
      'tools',
      'tokens',
      'cost',
      'meta:service',
    ])
    expect(catalog.find(c => c.id === 'steps')).toMatchObject({
      numeric: true,
      minWidth: 220,
      defaultWidth: 260,
    })
    expect(catalog.find(c => c.id === 'duration')).toMatchObject({
      numeric: true,
      minWidth: 88,
      defaultWidth: 96,
    })
    expect(catalog.find(c => c.id === 'tokens')).toMatchObject({
      numeric: true,
      minWidth: 74,
      defaultWidth: 84,
    })
    expect(catalog.find(c => c.id === 'cost')).toMatchObject({
      numeric: true,
      minWidth: 94,
      defaultWidth: 104,
    })
    expect(catalog.find(c => c.id === 'meta:service')?.count).toBe(1)

    // Depth 0 cells for 2 runs.
    const c1Cell = computeCompareCaseGraderCell(model.rows[0], 'reward', model)
    expect(c1Cell.valueText).toBe('-1.00')
    expect(c1Cell.qualifier).toBe('(Regressed)')
    const c2Cell = computeCompareCaseGraderCell(model.rows[1], 'reward', model)
    expect(c2Cell.valueText).toBe('0.00')
    expect(c2Cell.qualifier).toBe('(Both pass)')

    // Visible totals use [basePass to candPass pass] with ASCII to.
    const visibleTotals = computeCompareFooterTotals(model, [model.rows[0]])
    expect(visibleTotals.caseCount).toBe(1)
    expect(visibleTotals.graderCells.get('grader:reward')?.qualifier).toBe(
      '[1 to 0 pass]'
    )
    expect(visibleTotals.costText).toBe('+$0.0100')

    // Depth 1 and Depth 2 rows resolve to EvalDetails selections and expose strictly step-owned traceRefs.
    const linkedTargetRun: EvalRunDetail = {
      ...targetRun,
      traceId: 'dddddddddddddddddddddddddddddddd',
      spanId: '4444444444444444',
      cases: [
        {
          ...targetRun.cases[0]!,
          results: [
            {
              ...targetRun.cases[0]!.results[0]!,
              traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
              spanId: '5555555555555555',
              steps: [
                targetRun.cases[0]!.results[0]!.steps[0]!,
                makeStep({
                  id: 's-t-linked',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'read_trace',
                  traceId: 'ffffffffffffffffffffffffffffffff',
                  spanId: '6666666666666666',
                }),
              ],
            },
          ],
        },
        targetRun.cases[1]!,
      ],
    }
    const linkedModel = buildEvalComparison(baseRun, [linkedTargetRun])
    const treeRows = buildEvalCompareTreeRows(
      linkedModel,
      linkedModel.rows,
      new Set(),
      new Set(['run:c-1:run-target']),
      new Map()
    )
    expect(treeRows.find(r => r.id === 'case:c-1')?.traceRef).toBeNull()
    expect(treeRows.find(r => r.id === 'run:c-1:run-target')?.traceRef).toEqual(
      {
        traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
        spanId: '5555555555555555',
      }
    )
    expect(
      treeRows.find(r => r.id === 'run:c-1:run-target:res:r-t-1:step:s-t-1')
        ?.traceRef
    ).toBeNull()
    expect(
      treeRows.find(
        r => r.id === 'run:c-1:run-target:res:r-t-1:step:s-t-linked'
      )?.traceRef
    ).toEqual({
      traceId: 'ffffffffffffffffffffffffffffffff',
      spanId: '6666666666666666',
    })

    const depth1Sel = resolveCompareSelection(model, 'run:c-1:run-target')
    expect(depth1Sel?.kind).toBe('detail')
    if (depth1Sel?.kind === 'detail') {
      expect(depth1Sel.selection.kind).toBe('case')
      expect(depth1Sel.selection.run.id).toBe('run-target')
    }

    const depth2Sel = resolveCompareSelection(
      model,
      'run:c-1:run-target:res:r-t-1:step:s-t-1'
    )
    expect(depth2Sel?.kind).toBe('detail')
    if (depth2Sel?.kind === 'detail') {
      expect(depth2Sel.selection.kind).toBe('step')
      if (depth2Sel.selection.kind === 'step') {
        expect(depth2Sel.selection.step.id).toBe('s-t-1')
      }
    }
  })

  it('aligns cases across runs by sourceCaseID when UUIDs differ, resolves Depth 1/2 to target UUIDs, and omits [0 to 0 pass] on score-only graders', () => {
    const stepBase = makeStep({ id: 'step-sonnet-1', name: 'bash_exec' })
    const stepCand = makeStep({ id: 'step-ds-1', name: 'bash_exec' })

    const baseRun = makeRun({
      id: 'run-sonnet',
      name: '2026-05-05__04-10-26',
      model: 'anthropic-claude-4.6-sonnet',
      graders: ['rca_accuracy', 'reward'],
      primaryMetric: { name: 'rca_accuracy', meanScore: 0.5 },
      cases: [
        makeCase({
          id: 'case-sonnet-uuid-1',
          sourceCaseID: 'orca-bench/003c01ccc301d321',
          ordinal: 0,
          name: '003c01ccc301d321',
          results: [
            makeResult({
              id: 'res-sonnet-1',
              caseID: 'case-sonnet-uuid-1',
              status: 'completed',
              grades: [
                makeGrade({
                  id: 'g-s-rca-1',
                  name: 'rca_accuracy',
                  score: 1,
                  passed: null,
                }),
                makeGrade({
                  id: 'g-s-rew-1',
                  name: 'reward',
                  score: 1,
                  passed: true,
                }),
              ],
              steps: [stepBase],
            }),
          ],
        }),
        makeCase({
          id: 'case-sonnet-uuid-2',
          sourceCaseID: 'orca-bench/004d02ddd402e432',
          ordinal: 1,
          name: '004d02ddd402e432',
          hasError: true,
          results: [
            makeResult({
              id: 'res-sonnet-2',
              caseID: 'case-sonnet-uuid-2',
              status: 'error',
              hasError: true,
              grades: [
                makeGrade({
                  id: 'g-s-rca-2',
                  name: 'rca_accuracy',
                  score: 0,
                  passed: null,
                }),
                makeGrade({
                  id: 'g-s-rew-2',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
              steps: [],
            }),
          ],
        }),
      ],
    })

    const candRun = makeRun({
      id: 'run-deepseek',
      name: '2026-05-06__01-02-03',
      model: 'deepseek-v4-pro',
      graders: ['rca_accuracy', 'reward'],
      primaryMetric: { name: 'rca_accuracy', meanScore: 0 },
      cases: [
        makeCase({
          id: 'case-ds-uuid-1',
          sourceCaseID: 'orca-bench/003c01ccc301d321',
          ordinal: 0,
          name: '003c01ccc301d321',
          results: [
            makeResult({
              id: 'res-ds-1',
              caseID: 'case-ds-uuid-1',
              status: 'completed',
              grades: [
                makeGrade({
                  id: 'g-d-rca-1',
                  name: 'rca_accuracy',
                  score: 0,
                  passed: null,
                }),
                makeGrade({
                  id: 'g-d-rew-1',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
              steps: [stepCand],
            }),
          ],
        }),
        makeCase({
          id: 'case-ds-uuid-2',
          sourceCaseID: 'orca-bench/004d02ddd402e432',
          ordinal: 1,
          name: '004d02ddd402e432',
          hasError: true,
          results: [
            makeResult({
              id: 'res-ds-2',
              caseID: 'case-ds-uuid-2',
              status: 'error',
              hasError: true,
              grades: [
                makeGrade({
                  id: 'g-d-rca-2',
                  name: 'rca_accuracy',
                  score: 0,
                  passed: null,
                }),
                makeGrade({
                  id: 'g-d-rew-2',
                  name: 'reward',
                  score: 0,
                  passed: false,
                }),
              ],
              steps: [],
            }),
          ],
        }),
      ],
    })

    expect(compareCaseKey(baseRun.cases[0])).toBe('orca-bench/003c01ccc301d321')
    const model = buildEvalComparison(baseRun, [candRun])
    expect(model.totalCases).toBe(2)
    expect(model.rows[0].compareKey).toBe('orca-bench/003c01ccc301d321')
    expect(model.rows[0].entriesByRunID.get('run-deepseek')?.evalCase.id).toBe(
      'case-ds-uuid-1'
    )

    // Identical score-only 0.00 cells on both-errored case remain dotless '(Same)'.
    const sameRcaCell = computeCompareCaseGraderCell(
      model.rows[1],
      'rca_accuracy',
      model
    )
    expect(sameRcaCell).toMatchObject({
      dot: 'none',
      valueText: '0.00',
      qualifier: '(Same)',
    })

    // Footer keeps rca_accuracy clean without [0 to 0 pass] while keeping reward's pass count.
    const totals = computeCompareFooterTotals(model, model.rows)
    expect(totals.graderCells.get('grader:rca_accuracy')).toMatchObject({
      valueText: '-0.50',
      qualifier: '',
    })
    expect(totals.graderCells.get('grader:reward')).toMatchObject({
      valueText: '-0.50',
      qualifier: '[1 to 0 pass]',
    })

    // Depth-1 rows keep stored run names verbatim and populate modelLabel when distinct.
    const treeRows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set(['run:case-sonnet-uuid-1:run-deepseek']),
      new Map()
    )
    const sonnetRow = treeRows.find(
      r => r.id === 'run:case-sonnet-uuid-1:run-sonnet'
    )
    expect(sonnetRow?.label).toBe('2026-05-05__04-10-26')
    expect(sonnetRow?.modelLabel).toBe('anthropic-claude-4.6-sonnet')
    expect(sonnetRow?.isBase).toBe(true)

    const deepseekRow = treeRows.find(
      r => r.id === 'run:case-sonnet-uuid-1:run-deepseek'
    )
    expect(deepseekRow?.label).toBe('2026-05-06__01-02-03')
    expect(deepseekRow?.modelLabel).toBe('deepseek-v4-pro')
    expect(deepseekRow?.isBase).toBe(false)

    const sameNameBase: EvalRunDetail = {
      ...baseRun,
      name: '  anthropic-claude-4.6-sonnet  ',
    }
    const sameModelRows = buildEvalCompareTreeRows(
      buildEvalComparison(sameNameBase, [candRun]),
      model.rows,
      new Set(),
      new Set(),
      new Map()
    )
    expect(
      sameModelRows.find(r => r.id === 'run:case-sonnet-uuid-1:run-sonnet')
        ?.modelLabel
    ).toBeNull()

    const encodedNameBase: EvalRunDetail = {
      ...baseRun,
      name: '2026-12-09__sonnet-4.6',
      model: 'anthropic-claude-4.6-sonnet',
    }
    const encodedModelRows = buildEvalCompareTreeRows(
      buildEvalComparison(encodedNameBase, [candRun]),
      model.rows,
      new Set(),
      new Set(),
      new Map()
    )
    expect(
      encodedModelRows.find(r => r.id === 'run:case-sonnet-uuid-1:run-sonnet')
        ?.modelLabel
    ).toBeNull()

    const depth1Sel = resolveCompareSelection(
      model,
      'run:case-sonnet-uuid-1:run-deepseek'
    )
    expect(depth1Sel?.kind).toBe('detail')
    if (depth1Sel?.kind === 'detail' && depth1Sel.selection.kind === 'case') {
      expect(depth1Sel.selection.run.id).toBe('run-deepseek')
      expect(depth1Sel.selection.evalCase.id).toBe('case-ds-uuid-1')
    }

    const depth2Sel = resolveCompareSelection(
      model,
      'run:case-sonnet-uuid-1:run-deepseek:res:res-ds-1:step:step-ds-1'
    )
    expect(depth2Sel?.kind).toBe('detail')
    if (depth2Sel?.kind === 'detail' && depth2Sel.selection.kind === 'step') {
      expect(depth2Sel.selection.run.id).toBe('run-deepseek')
      expect(depth2Sel.selection.evalCase.id).toBe('case-ds-uuid-1')
      expect(depth2Sel.selection.step.id).toBe('step-ds-1')
    }
  })

  it('uses uniform [P/N pass] cells, non-overlapping Outcome counts, Steps/Tool ranges, and nested step hierarchy for 3+ runs', () => {
    const nestedSteps: EvalStep[] = [
      makeStep({
        id: 'lm-1',
        ordinal: 0,
        parentStepID: null,
        depth: 0,
        childCount: 2,
        kind: 'model',
        name: 'gpt-5',
        duration: 200_000_000n,
      }),
      makeStep({
        id: 'lt-1',
        ordinal: 1,
        parentStepID: 'lm-1',
        depth: 1,
        childCount: 1,
        kind: 'tool',
        name: 'bash_command',
        hasError: true,
        errorMessage: 'command failed',
        duration: 300_000_000n,
      }),
      makeStep({
        id: 'lo-1',
        ordinal: 2,
        parentStepID: 'lt-1',
        depth: 2,
        childCount: 0,
        kind: 'observation',
        name: null,
      }),
      makeStep({
        id: 'lt-2',
        ordinal: 3,
        parentStepID: 'lm-1',
        depth: 1,
        childCount: 0,
        kind: 'tool',
        name: 'read_file',
      }),
    ]

    const makeCaseRow = (
      id: string,
      passed: boolean,
      toolCount: number,
      stepCount: number,
      steps: EvalStep[] = []
    ) =>
      makeCase({
        id,
        sourceCaseID: id,
        name: id,
        toolCallCount: toolCount,
        hasToolError: !passed,
        results: [
          makeResult({
            id: `r-${id}`,
            caseID: id,
            toolCallCount: toolCount,
            hasToolError: !passed,
            stepCount,
            steps,
            grades: [
              makeGrade({
                name: 'reward',
                score: passed ? 1 : 0,
                passed,
              }),
            ],
          }),
        ],
      })

    const r1 = makeRun({
      id: 'run-1',
      name: 'base',
      graders: ['reward'],
      cases: [
        makeCaseRow('c-regressed', true, 45, 61),
        makeCaseRow('c-improved', false, 50, 70),
        makeCaseRow('c-all-fail', false, 80, 120),
        makeCaseRow('c-all-pass', true, 30, 50),
      ],
    })
    const r2 = makeRun({
      id: 'run-2',
      name: 't1',
      graders: ['reward'],
      cases: [
        makeCaseRow('c-regressed', false, 116, 190, nestedSteps),
        makeCaseRow('c-improved', true, 60, 80),
        makeCaseRow('c-all-fail', false, 90, 130),
        makeCaseRow('c-all-pass', true, 35, 55),
      ],
    })
    const r3 = makeRun({
      id: 'run-3',
      name: 't2',
      graders: ['reward'],
      cases: [
        makeCaseRow('c-regressed', true, 70, 95),
        makeCaseRow('c-improved', false, 55, 75),
        makeCaseRow('c-all-fail', false, 100, 140),
        makeCaseRow('c-all-pass', true, 40, 60),
      ],
    })

    const model = buildEvalComparison(r1, [r2, r3])
    const rowsByID = new Map(model.rows.map(r => [r.caseID, r]))

    expect(
      computeCompareCaseGraderCell(rowsByID.get('c-all-pass')!, 'reward', model)
    ).toMatchObject({ valueText: '3/3 pass', qualifier: '', dot: 'none' })
    expect(
      computeCompareCaseGraderCell(rowsByID.get('c-all-fail')!, 'reward', model)
    ).toMatchObject({ valueText: '0/3 pass', qualifier: '', dot: 'fail' })
    expect(
      computeCompareCaseGraderCell(
        rowsByID.get('c-regressed')!,
        'reward',
        model
      )
    ).toMatchObject({ valueText: '2/3 pass', qualifier: '', dot: 'fail' })
    expect(
      computeCompareCaseGraderCell(rowsByID.get('c-improved')!, 'reward', model)
    ).toMatchObject({ valueText: '1/3 pass', qualifier: '', dot: 'fail' })

    expect(
      compareCaseOutcomeCategory(rowsByID.get('c-regressed')!, model)
    ).toBe('regressed')
    expect(compareCaseOutcomeCategory(rowsByID.get('c-improved')!, model)).toBe(
      'improved'
    )
    expect(compareCaseOutcomeCategory(rowsByID.get('c-all-fail')!, model)).toBe(
      'all_failed'
    )
    expect(compareCaseOutcomeCategory(rowsByID.get('c-all-pass')!, model)).toBe(
      'all_passed'
    )
    expect(countCompareOutcomes(model)).toEqual({
      regressed: 1,
      improved: 1,
      all_failed: 1,
      all_passed: 1,
    })

    const expandedStepRows = buildEvalCompareTreeRows(
      model,
      [
        rowsByID.get('c-regressed')!,
        rowsByID.get('c-improved')!,
        rowsByID.get('c-all-pass')!,
      ],
      new Set(),
      new Set(['run:c-regressed:run-2']),
      new Map([['run-2', '#bcd943']])
    )
    const caseRow = expandedStepRows[0]!
    expect(caseRow.dot).toBe('fail')
    expect(caseRow.customDotColor).toBe('var(--color-error)')
    const improvedParentRow = expandedStepRows.find(
      r => r.id === 'case:c-improved'
    )!
    expect(improvedParentRow.dot).toBe('fail')
    expect(improvedParentRow.customDotColor).toBe('var(--color-error)')
    const allPassParentRow = expandedStepRows.find(
      r => r.id === 'case:c-all-pass'
    )!
    expect(allPassParentRow.dot).toBe('pass')
    expect(allPassParentRow.customDotColor).toBe('var(--eval-pass-color)')
    expect(caseRow.stepsCell.text).toBe('')
    expect(caseRow.stepsBar).toMatchObject({
      stepCount: 160,
      totalSteps: 160,
      maxSteps: 225,
      rulerMax: 225,
      hasError: true,
    })
    expect(
      caseRow.stepsBar?.segments?.map(s => [s.id, s.stepCount, s.hasError])
    ).toEqual([
      ['run-1', 61, false],
      ['run-2', 4, true],
      ['run-3', 95, false],
    ])
    expect(caseRow.toolsCell).toEqual({
      text: '231',
      hasError: true,
      subtle: false,
    })
    expect(allPassParentRow.stepsCell.text).toBe('')
    expect(allPassParentRow.stepsBar).toMatchObject({
      stepCount: 165,
      totalSteps: 165,
      maxSteps: 225,
      rulerMax: 225,
      hasError: false,
    })
    expect(allPassParentRow.toolsCell).toEqual({
      text: '105',
      hasError: false,
      subtle: false,
    })

    const unhydratedRangeRow = buildEvalCompareTreeRows(
      model,
      [rowsByID.get('c-all-fail')!],
      new Set(),
      new Set(),
      new Map()
    )[0]!
    expect(unhydratedRangeRow.stepsBar).toMatchObject({
      stepCount: 390,
      totalSteps: 390,
      maxSteps: 390,
      rulerMax: 390,
    })

    const run2Child = expandedStepRows.find(
      r => r.id === 'run:c-regressed:run-2'
    )!
    expect(run2Child.stepsBar?.stepCount).toBe(4)
    expect(run2Child.stepsBar?.maxSteps).toBe(225)
    expect(run2Child.stepsBar?.rulerMax).toBe(225)
    expect(run2Child.dot).toBe('fail')
    expect(run2Child.customDotColor).toBe('#bcd943')
    expect(run2Child.hasError).toBe(true)
    expect(evalTreeRowDotColor(run2Child)).toBe('#bcd943')

    const rootStep = expandedStepRows.find(
      r => r.kind === 'step' && r.stepID === 'lm-1'
    )!
    expect(rootStep.label).toBe('gpt-5')
    expect(rootStep.qualifier).toBe('')
    expect(rootStep.stepKind).toBe('model')
    expect(rootStep.depth).toBe(2)
    expect(rootStep.toggleKey).toBe(rootStep.id)
    expect(rootStep.tree.childrenCount).toBe(2)
    expect(rootStep.customDotColor).toBe('#bcd943')
    expect(rootStep.stepsCell.text).toBe('')
    expect(rootStep.stepsBar).toBeNull()

    const failedChild = expandedStepRows.find(
      r => r.kind === 'step' && r.stepID === 'lt-1'
    )!
    expect(failedChild.depth).toBe(3)
    expect(failedChild.toggleKey).toBe(failedChild.id)
    expect(failedChild.tree.childrenCount).toBe(1)
    expect(failedChild.customDotColor).toBe('var(--color-error)')

    const grandchild = expandedStepRows.find(
      r => r.kind === 'step' && r.stepID === 'lo-1'
    )!
    expect(grandchild.depth).toBe(4)
    expect(grandchild.label).toBe('observation')
    expect(grandchild.toggleKey).toBeNull()

    const grandchildSel = resolveCompareSelection(model, grandchild.id)
    expect(grandchildSel?.kind).toBe('detail')
    if (grandchildSel?.kind === 'detail') {
      expect(grandchildSel.selection.kind).toBe('step')
      if (grandchildSel.selection.kind === 'step') {
        expect(grandchildSel.selection.step.id).toBe('lo-1')
      }
    }

    const collapsedBranchRows = buildEvalCompareTreeRows(
      model,
      [rowsByID.get('c-regressed')!],
      new Set(),
      new Set(['run:c-regressed:run-2']),
      new Map(),
      '',
      new Set([rootStep.id])
    )
    expect(
      collapsedBranchRows
        .filter(r => r.kind === 'step')
        .map(r => ({ id: r.stepID, collapsed: r.subtreeCollapsed }))
    ).toEqual([{ id: 'lm-1', collapsed: true }])
  })

  it('classifies pass -> none transitions as regressed, keeps mixed-currency cost sorts incomparable, and supports colon IDs', () => {
    const baseRun = makeRun({
      id: 'run:base:1',
      name: 'dup-run',
      cases: [
        makeCase({
          id: 'suite:case:1',
          sourceCaseID: 'suite:case:1',
          name: 'pass-to-none',
          results: [
            makeResult({
              id: 'res:base:1',
              caseID: 'suite:case:1',
              cost: 0.1,
              costCurrency: 'USD',
              steps: [
                makeStep({
                  id: 'step:b:1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'gpt-5',
                }),
              ],
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'suite:case:2',
          sourceCaseID: 'suite:case:2',
          name: 'all-pass-2',
          results: [
            makeResult({
              id: 'res:base:2',
              caseID: 'suite:case:2',
              cost: 0.2,
              costCurrency: 'USD',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
      ],
    })
    const candRun = makeRun({
      id: 'run:cand:2',
      name: 'dup-run',
      cases: [
        makeCase({
          id: 'suite:case:1',
          sourceCaseID: 'suite:case:1',
          name: 'pass-to-none',
          results: [
            makeResult({
              id: 'res:cand:1',
              caseID: 'suite:case:1',
              cost: 5,
              costCurrency: 'EUR',
              grades: [makeGrade({ name: 'reward', passed: null, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'suite:case:2',
          sourceCaseID: 'suite:case:2',
          name: 'all-pass-2',
          results: [
            makeResult({
              id: 'res:cand:2',
              caseID: 'suite:case:2',
              cost: 1,
              costCurrency: 'EUR',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [candRun])
    const passToNoneRow = model.rows.find(r => r.caseID === 'suite:case:1')!
    expect(passToNoneRow).toBeDefined()
    expect(compareCaseOutcomeCategory(passToNoneRow, model)).toBe('regressed')

    // Cost diff sort treats mixed currencies (USD vs EUR) as incomparable and never orders +4.9 above +0.8 in either direction.
    const sortedMixedDesc = sortEvalCompareTreeCases(
      [model.rows[1]!, model.rows[0]!],
      { key: 'cost', direction: 'desc' },
      model
    )
    const sortedMixedAsc = sortEvalCompareTreeCases(
      [model.rows[0]!, model.rows[1]!],
      { key: 'cost', direction: 'asc' },
      model
    )
    expect(sortedMixedDesc.map(r => r.caseID)).toEqual([
      'suite:case:2',
      'suite:case:1',
    ])
    expect(sortedMixedAsc.map(r => r.caseID)).toEqual([
      'suite:case:1',
      'suite:case:2',
    ])

    // Colon IDs in Depth-1/Depth-2 rows resolve without truncation and duplicate run names get disambiguated.
    const rows = buildEvalCompareTreeRows(
      model,
      [passToNoneRow],
      new Set(),
      new Set(['run:suite%3Acase%3A1:run%3Abase%3A1']),
      new Map()
    )
    const runRows = rows.filter(r => r.kind === 'run')
    expect(new Set(runRows.map(r => r.label)).size).toBe(2)

    const stepRow = rows.find(r => r.kind === 'step')!
    expect(stepRow).toBeDefined()
    const resolvedStep = resolveCompareSelection(model, stepRow.id)
    expect(resolvedStep?.kind).toBe('detail')
    if (
      resolvedStep?.kind === 'detail' &&
      resolvedStep.selection.kind === 'step'
    ) {
      expect(resolvedStep.selection.run.id).toBe('run:base:1')
      expect(resolvedStep.selection.step.id).toBe('step:b:1')
    }
  })

  it('keeps multi-run comparison status unchanged when baseRun omits the case or grade', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'base',
      graders: ['reward', 'safety'],
      cases: [
        makeCase({
          id: 'c-ungraded',
          sourceCaseID: 'c-ungraded',
          name: 'c-ungraded',
          results: [
            makeResult({
              id: 'r-base-u',
              caseID: 'c-ungraded',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
      ],
    })
    const candA = makeRun({
      id: 'run-cand-a',
      name: 'cand-a',
      graders: ['reward', 'safety'],
      cases: [
        makeCase({
          id: 'c-missing',
          sourceCaseID: 'c-missing',
          name: 'c-missing',
          results: [
            makeResult({
              id: 'r-a-m',
              caseID: 'c-missing',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-ungraded',
          sourceCaseID: 'c-ungraded',
          name: 'c-ungraded',
          results: [
            makeResult({
              id: 'r-a-u',
              caseID: 'c-ungraded',
              grades: [
                makeGrade({ name: 'reward', passed: true, score: 1 }),
                makeGrade({ name: 'safety', passed: true, score: 1 }),
              ],
            }),
          ],
        }),
      ],
    })
    const candB = makeRun({
      id: 'run-cand-b',
      name: 'cand-b',
      graders: ['reward', 'safety'],
      cases: [
        makeCase({
          id: 'c-missing',
          sourceCaseID: 'c-missing',
          name: 'c-missing',
          results: [
            makeResult({
              id: 'r-b-m',
              caseID: 'c-missing',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-ungraded',
          sourceCaseID: 'c-ungraded',
          name: 'c-ungraded',
          results: [
            makeResult({
              id: 'r-b-u',
              caseID: 'c-ungraded',
              grades: [
                makeGrade({ name: 'reward', passed: true, score: 1 }),
                makeGrade({ name: 'safety', passed: false, score: 0 }),
              ],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [candA, candB])
    const missingRow = model.rows.find(r => r.caseID === 'c-missing')!
    expect(missingRow).toBeDefined()
    expect(
      computeCompareCaseGraderCell(missingRow, 'reward', model)
    ).toMatchObject({
      valueText: '1/2 pass',
      status: 'unchanged',
      deltaValue: null,
      dot: 'fail',
    })
    expect(compareCaseStatus(missingRow, model)).toBe('unchanged')

    const ungradedRow = model.rows.find(r => r.caseID === 'c-ungraded')!
    expect(
      computeCompareCaseGraderCell(ungradedRow, 'safety', model)
    ).toMatchObject({
      valueText: '1/2 pass',
      status: 'unchanged',
      deltaValue: null,
      dot: 'fail',
    })
  })

  it('uses none dot when zero runs fail, aggregates worst/best deltas across all 3+ candidates, and sorts 3+ run metrics across all present runs', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-worst',
          sourceCaseID: 'c-worst',
          name: 'c-worst',
          toolCallCount: 1,
          results: [
            makeResult({
              id: 'rb-w',
              caseID: 'c-worst',
              duration: 100_000_000n,
              totalTokens: 500n,
              cost: 0.01,
              toolCallCount: 1,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-best',
          sourceCaseID: 'c-best',
          name: 'c-best',
          toolCallCount: 2,
          results: [
            makeResult({
              id: 'rb-b',
              caseID: 'c-best',
              duration: 200_000_000n,
              totalTokens: 1_000n,
              cost: 0.02,
              toolCallCount: 2,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-mixed-pass',
          sourceCaseID: 'c-mixed-pass',
          name: 'c-mixed-pass',
          toolCallCount: 9,
          results: [
            makeResult({
              id: 'rb-m',
              caseID: 'c-mixed-pass',
              duration: 500_000_000n,
              totalTokens: 5_000n,
              cost: 0.1,
              toolCallCount: 9,
              grades: [makeGrade({ name: 'reward', passed: null, score: 0.5 })],
            }),
          ],
        }),
      ],
    })
    const cand1 = makeRun({
      id: 'run-c1',
      name: 'c1',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-worst',
          sourceCaseID: 'c-worst',
          name: 'c-worst',
          toolCallCount: 12,
          results: [
            makeResult({
              id: 'rc1-w',
              caseID: 'c-worst',
              duration: 900_000_000n,
              totalTokens: 3_000n,
              cost: 0.25,
              toolCallCount: 12,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-best',
          sourceCaseID: 'c-best',
          name: 'c-best',
          toolCallCount: 3,
          results: [
            makeResult({
              id: 'rc1-b',
              caseID: 'c-best',
              duration: 300_000_000n,
              totalTokens: 1_200n,
              cost: 0.03,
              toolCallCount: 3,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-mixed-pass',
          sourceCaseID: 'c-mixed-pass',
          name: 'c-mixed-pass',
          toolCallCount: 5,
          results: [
            makeResult({
              id: 'rc1-m',
              caseID: 'c-mixed-pass',
              duration: 400_000_000n,
              totalTokens: 4_000n,
              cost: 0.05,
              toolCallCount: 5,
              grades: [makeGrade({ name: 'reward', passed: null, score: 0.5 })],
            }),
          ],
        }),
      ],
    })
    // Notice cand2 omits c-worst/c-mixed-pass cleanly, and scores 0.50 on c-best!
    const cand2 = makeRun({
      id: 'run-c2',
      name: 'c2',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-best',
          sourceCaseID: 'c-best',
          name: 'c-best',
          toolCallCount: 4,
          results: [
            makeResult({
              id: 'rc2-b',
              caseID: 'c-best',
              duration: 250_000_000n,
              totalTokens: 1_100n,
              cost: 0.025,
              toolCallCount: 4,
              grades: [makeGrade({ name: 'reward', passed: true, score: 0.5 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-mixed-pass',
          sourceCaseID: 'c-mixed-pass',
          name: 'c-mixed-pass',
          toolCallCount: 8,
          results: [
            makeResult({
              id: 'rc2-m',
              caseID: 'c-mixed-pass',
              duration: 600_000_000n,
              totalTokens: 4_500n,
              cost: 0.08,
              toolCallCount: 8,
              grades: [makeGrade({ name: 'reward', passed: true, score: 0.5 })],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(base, [cand1, cand2])
    const rowsByID = new Map(model.rows.map(r => [r.caseID, r]))

    // Worst regression across cand1/cand2 is -1 (even though cand2 omitted c-worst!).
    expect(
      computeCompareCaseGraderCell(rowsByID.get('c-worst')!, 'reward', model)
    ).toMatchObject({ status: 'regressed', deltaValue: -1, dot: 'fail' })

    // Best improvement across cand1/cand2 is +1 (even though cand2 scored +0.5!).
    expect(
      computeCompareCaseGraderCell(rowsByID.get('c-best')!, 'reward', model)
    ).toMatchObject({ status: 'improved', deltaValue: 1 })

    // Mixed pass-rule and score-only runs with full numeric scores render a range rather than conflicting 1/3 pass denominator.
    expect(
      computeCompareCaseGraderCell(
        rowsByID.get('c-mixed-pass')!,
        'reward',
        model
      )
    ).toMatchObject({ valueText: '0.50 to 0.50', dot: 'none', sortRank: 1 })

    // Partial pass-rule subset (4 pass-rule runs + 1 fractional score-only run) aligns reward with Pass^k without printing 4/5 pass.
    const partialBase = makeRun({
      id: 'run-pb',
      name: 'qwen-frac',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-partial',
          sourceCaseID: 'c-partial',
          name: 'c-partial',
          results: [
            makeResult({
              id: 'r-pb',
              caseID: 'c-partial',
              grades: [
                makeGrade({ name: 'reward', passed: null, score: 0.81 }),
              ],
            }),
          ],
        }),
      ],
    })
    const partialPassRuns = ['c1', 'c2', 'c3', 'c4'].map((suffix, idx) =>
      makeRun({
        id: `run-p-${suffix}`,
        name: `model-${idx}`,
        graders: ['reward'],
        cases: [
          makeCase({
            id: `c-partial-${suffix}`,
            sourceCaseID: 'c-partial',
            name: 'c-partial',
            results: [
              makeResult({
                id: `r-p-${suffix}`,
                caseID: `c-partial-${suffix}`,
                grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              }),
            ],
          }),
        ],
      })
    )
    const partialModel = buildEvalComparison(partialBase, partialPassRuns)
    const partialRow = partialModel.rows.find(r => r.caseID === 'c-partial')!
    expect(
      computeCompareCaseGraderCell(partialRow, 'reward', partialModel)
    ).toMatchObject({
      valueText: '0.81 to 1.00',
      dot: 'none',
    })

    // Non-numeric partial pass-rule runs use evaluated pass count as denominator (e.g. 3/4 pass, never 3/5 pass).
    const nonNumericBase = makeRun({
      id: 'run-nn-b',
      name: 'no-score-or-pass',
      graders: ['judge'],
      cases: [
        makeCase({
          id: 'c-nn',
          sourceCaseID: 'c-nn',
          name: 'c-nn',
          results: [
            makeResult({
              id: 'r-nn-b',
              caseID: 'c-nn',
              grades: [
                makeGrade({
                  name: 'judge',
                  rawName: 'judge',
                  passed: null,
                  score: null,
                  explanation: 'ungraded',
                }),
              ],
            }),
          ],
        }),
      ],
    })
    const nonNumericTargets = [true, true, true, false].map((passed, idx) =>
      makeRun({
        id: `run-nn-${idx}`,
        name: `judge-${idx}`,
        graders: ['judge'],
        cases: [
          makeCase({
            id: `c-nn-${idx}`,
            sourceCaseID: 'c-nn',
            name: 'c-nn',
            results: [
              makeResult({
                id: `r-nn-${idx}`,
                caseID: `c-nn-${idx}`,
                grades: [
                  makeGrade({
                    name: 'judge',
                    rawName: 'judge',
                    passed,
                    score: null,
                  }),
                ],
              }),
            ],
          }),
        ],
      })
    )
    const nonNumericModel = buildEvalComparison(
      nonNumericBase,
      nonNumericTargets
    )
    expect(
      computeCompareCaseGraderCell(
        nonNumericModel.rows[0]!,
        'judge',
        nonNumericModel
      )
    ).toMatchObject({
      valueText: '3/4 pass',
      dot: 'fail',
    })

    // 3+ run column catalog uses tight total widths without multi-run range bloat.
    const multiCatalog = buildEvalCompareColumnCatalog(model)
    expect(multiCatalog.find(c => c.id === 'duration')).toMatchObject({
      minWidth: 88,
      defaultWidth: 96,
    })
    expect(multiCatalog.find(c => c.id === 'tokens')).toMatchObject({
      minWidth: 74,
      defaultWidth: 84,
    })
    expect(multiCatalog.find(c => c.id === 'cost')).toMatchObject({
      minWidth: 94,
      defaultWidth: 104,
    })

    // 3+ run duration/tools/tokens/cost sort by summed totals across ALL present runs.
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'duration', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-mixed-pass', 'c-worst', 'c-best'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'tools', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-mixed-pass', 'c-worst', 'c-best'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'cost', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-worst', 'c-mixed-pass', 'c-best'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'tokens', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-mixed-pass', 'c-worst', 'c-best'])
  })

  it('pairs result (traceId, spanId) atomically without orphan or cross-result mixing and folds healthy streaks without child dots', () => {
    const healthyTurn = (idx: number): EvalStep[] => [
      makeStep({
        id: `hs-m-${idx}`,
        ordinal: idx * 2,
        kind: 'model',
        name: 'gpt-5',
        duration: 300_000_000_000n,
      }),
      makeStep({
        id: `hs-t-${idx}`,
        ordinal: idx * 2 + 1,
        kind: 'tool',
        name: 'read_logs',
        hasError: false,
        duration: 93_000_000_000n,
      }),
    ]

    const baseRun = makeRun({
      id: 'run-base',
      name: 'sonnet',
      cases: [
        makeCase({
          id: 'case-atomic',
          sourceCaseID: 'atomic-1',
          results: [
            makeResult({
              id: 'res-orphan',
              caseID: 'case-atomic',
              traceId: null,
              spanId: 'orphan-span-from-r0',
              steps: [],
            }),
            makeResult({
              id: 'res-first-valid',
              caseID: 'case-atomic',
              traceId: '11111111111111111111111111111111',
              spanId: null,
              steps: [],
            }),
            makeResult({
              id: 'res-second-valid',
              caseID: 'case-atomic',
              traceId: '22222222222222222222222222222222',
              spanId: 'span-from-r2',
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'case-orphan-only',
          sourceCaseID: 'orphan-only',
          results: [
            makeResult({
              id: 'res-orphan-only',
              caseID: 'case-orphan-only',
              traceId: null,
              spanId: 'orphan-only-span',
              duration: 786_000_000_000n,
              steps: [...healthyTurn(0), ...healthyTurn(1)],
            }),
          ],
        }),
      ],
    })
    const targetRun = makeRun({
      id: 'run-target',
      name: 'gpt-5',
      cases: [
        makeCase({
          id: 'case-atomic',
          sourceCaseID: 'atomic-1',
          results: [
            makeResult({
              id: 'res-t-1',
              caseID: 'case-atomic',
              traceId: '33333333333333333333333333333333',
              spanId: 'span-from-target',
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'case-orphan-only',
          sourceCaseID: 'orphan-only',
          results: [
            makeResult({
              id: 'res-t-2',
              caseID: 'case-orphan-only',
              traceId: null,
              spanId: null,
              steps: [makeStep({ id: 't-step', hasError: true })],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [targetRun])
    const atomicBase = model.rows[0]!.entriesByRunID.get('run-base')!
    // Never grabs orphan span from res 0 or span from res 2 when res 1 owns the first valid traceId.
    expect(atomicBase.traceId).toBe('11111111111111111111111111111111')
    expect(atomicBase.spanId).toBeNull()
    expect(atomicBase.traceRefs).toEqual([
      {
        resultID: 'res-first-valid',
        qualifier: 'Trial 2',
        traceId: '11111111111111111111111111111111',
        spanId: null,
      },
      {
        resultID: 'res-second-valid',
        qualifier: 'Trial 3',
        traceId: '22222222222222222222222222222222',
        spanId: 'span-from-r2',
      },
    ])

    const atomicTarget = model.rows[0]!.entriesByRunID.get('run-target')!
    expect(atomicTarget.traceId).toBe('33333333333333333333333333333333')
    expect(atomicTarget.spanId).toBe('span-from-target')

    const orphanBase = model.rows[1]!.entriesByRunID.get('run-base')!
    expect(orphanBase.traceId).toBeNull()
    expect(orphanBase.spanId).toBeNull()
    expect(orphanBase.durationText).toBe('13.1 minutes')

    const treeRows = buildEvalCompareTreeRows(
      model,
      [model.rows[1]!],
      new Set(),
      new Set([
        'run:case-orphan-only:run-base',
        'run:case-orphan-only:run-target',
      ]),
      new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ])
    )
    const baseRunRow = treeRows.find(
      r => r.id === 'run:case-orphan-only:run-base'
    )!
    expect(baseRunRow.dot).toBe('none')
    expect(baseRunRow.customDotColor).toBe('#68a5d5')
    expect(baseRunRow.durationCell.text).toBe('13.1 m')

    const healthyStepRow = treeRows.find(
      r => r.kind === 'step' && r.stepID === 'hs-t-0'
    )!
    expect(healthyStepRow.dot).toBe('none')
    expect(healthyStepRow.customDotColor).toBe('#68a5d5')
    expect(healthyStepRow.hasError).toBe(false)

    const failedStepRow = treeRows.find(
      r => r.kind === 'step' && r.stepID === 't-step'
    )!
    expect(failedStepRow.dot).toBe('fail')
    expect(failedStepRow.customDotColor).toBe('var(--color-error)')
    expect(failedStepRow.hasError).toBe(true)
  })

  it('preserves run identity colours on failed or errored Compare run-row dots while surfacing failure flags for score columns', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'base',
      graders: ['score_only'],
      cases: [
        makeCase({
          id: 'case-pass-recovered-step',
          sourceCaseID: 'case-pass-recovered-step',
          ordinal: 0,
          hasError: false,
          results: [
            makeResult({
              id: 'r-b-pass',
              caseID: 'case-pass-recovered-step',
              hasError: false,
              status: 'passed',
              grades: [
                makeGrade({ name: 'score_only', score: 0, passed: null }),
              ],
              steps: [
                makeStep({
                  id: 's-b-err',
                  hasError: true,
                  errorMessage: 'recovered',
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'case-errored-scored',
          sourceCaseID: 'case-errored-scored',
          ordinal: 1,
          hasError: false,
          results: [
            makeResult({
              id: 'r-b-err',
              caseID: 'case-errored-scored',
              hasError: false,
              status: 'passed',
              grades: [
                makeGrade({ name: 'score_only', score: 1, passed: null }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'case-mixed-repeat-err',
          sourceCaseID: 'case-mixed-repeat-err',
          ordinal: 2,
          hasError: true,
          results: [
            makeResult({
              id: 'r-b-rep-1',
              caseID: 'case-mixed-repeat-err',
              repeatIndex: 0,
              hasError: false,
              status: 'passed',
              grades: [
                makeGrade({ name: 'score_only', score: 1, passed: true }),
              ],
            }),
            makeResult({
              id: 'r-b-rep-2',
              caseID: 'case-mixed-repeat-err',
              repeatIndex: 1,
              hasError: true,
              status: 'error',
              grades: [
                makeGrade({ name: 'score_only', score: 0, passed: null }),
              ],
            }),
          ],
        }),
      ],
    })

    const targetRun = makeRun({
      id: 'run-target',
      name: 'target',
      graders: ['score_only'],
      cases: [
        makeCase({
          id: 'case-pass-recovered-step',
          sourceCaseID: 'case-pass-recovered-step',
          ordinal: 0,
          hasError: false,
          results: [
            makeResult({
              id: 'r-t-fail-status',
              caseID: 'case-pass-recovered-step',
              hasError: false,
              status: 'failed',
              grades: [],
            }),
          ],
        }),
        makeCase({
          id: 'case-errored-scored',
          sourceCaseID: 'case-errored-scored',
          ordinal: 1,
          hasError: true,
          results: [
            makeResult({
              id: 'r-t-err',
              caseID: 'case-errored-scored',
              hasError: true,
              status: 'error',
              grades: [
                makeGrade({ name: 'score_only', score: 0.75, passed: null }),
              ],
              steps: [
                makeStep({ id: 's-t-ok', ordinal: 0, hasError: false }),
                makeStep({
                  id: 's-t-err',
                  ordinal: 1,
                  hasError: true,
                  errorMessage: 'boom',
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'case-mixed-repeat-err',
          sourceCaseID: 'case-mixed-repeat-err',
          ordinal: 2,
          hasError: false,
          results: [
            makeResult({
              id: 'r-t-rep-1',
              caseID: 'case-mixed-repeat-err',
              repeatIndex: 0,
              hasError: false,
              status: 'passed',
              grades: [
                makeGrade({ name: 'score_only', score: 1, passed: true }),
              ],
            }),
            makeResult({
              id: 'r-t-rep-2',
              caseID: 'case-mixed-repeat-err',
              repeatIndex: 1,
              hasError: false,
              status: 'failed',
              grades: [
                makeGrade({ name: 'score_only', score: 0, passed: false }),
              ],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [targetRun])
    const treeRows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set(['run:case-errored-scored:run-target']),
      new Map([
        ['run-base', '#68a5d5'],
        ['run-target', '#caace5'],
      ])
    )
    const byID = new Map(treeRows.map(r => [r.id, r]))

    // Healthy case with recovered step error stays in run colour.
    const baseHealthy = byID.get('run:case-pass-recovered-step:run-base')!
    expect(baseHealthy.dot).toBe('none')
    expect(baseHealthy.customDotColor).toBe('#68a5d5')
    expect(baseHealthy.hasError).toBe(false)
    expect(evalTreeRowDotColor(baseHealthy)).toBe('#68a5d5')

    // Status-failed case without primary grade cell keeps identifying run colour while marking dot/hasError.
    const targetOutcomeFailed = byID.get(
      'run:case-pass-recovered-step:run-target'
    )!
    expect(targetOutcomeFailed.dot).toBe('fail')
    expect(targetOutcomeFailed.customDotColor).toBe('#caace5')
    expect(targetOutcomeFailed.hasError).toBe(true)
    expect(evalTreeRowDotColor(targetOutcomeFailed)).toBe('#caace5')

    // Errored case with score-only primary grader (0.75) keeps identifying run colour on run and healthy child step.
    const targetErrored = byID.get('run:case-errored-scored:run-target')!
    expect(targetErrored.dot).toBe('fail')
    expect(targetErrored.customDotColor).toBe('#caace5')
    expect(targetErrored.hasError).toBe(true)
    expect(evalTreeRowDotColor(targetErrored)).toBe('#caace5')

    const healthyStepUnderErroredRun = byID.get(
      'run:case-errored-scored:run-target:res:r-t-err:step:s-t-ok'
    )!
    expect(healthyStepUnderErroredRun.dot).toBe('none')
    expect(healthyStepUnderErroredRun.customDotColor).toBe('#caace5')
    expect(evalTreeRowDotColor(healthyStepUnderErroredRun)).toBe('#caace5')

    const erroredStepUnderErroredRun = byID.get(
      'run:case-errored-scored:run-target:res:r-t-err:step:s-t-err'
    )!
    expect(erroredStepUnderErroredRun.dot).toBe('fail')
    expect(erroredStepUnderErroredRun.customDotColor).toBe('var(--color-error)')

    // Mixed repeat where one repeat errored keeps identifying run colour while marking hasError.
    const baseMixedError = byID.get('run:case-mixed-repeat-err:run-base')!
    expect(baseMixedError.dot).toBe('fail')
    expect(baseMixedError.customDotColor).toBe('#68a5d5')
    expect(baseMixedError.hasError).toBe(true)

    // Mixed repeat with 1/2 pass and no error stays in run colour.
    const targetMixedNoError = byID.get('run:case-mixed-repeat-err:run-target')!
    expect(targetMixedNoError.dot).toBe('none')
    expect(targetMixedNoError.customDotColor).toBe('#caace5')
    expect(targetMixedNoError.hasError).toBe(false)

    // Score-only 0.75 on errored target never invents (Fail) while missing grade on target stays empty.
    expect(targetErrored.graderCells.get('grader:score_only')).toMatchObject({
      valueText: '0.75',
      qualifier: '',
    })
    expect(targetOutcomeFailed.graderCells.get('grader:score_only')).toEqual(
      EMPTY_GRADER_CELL
    )

    // Status regression without a target grade still marks the case regressed in model & Depth-0 dot.
    const statusRegressedRow = model.rows.find(
      r => r.caseID === 'case-pass-recovered-step'
    )!
    expect(statusRegressedRow.hasRegression).toBe(true)
    expect(compareCaseStatus(statusRegressedRow, model)).toBe('regressed')
    const statusRegressedCaseRow = byID.get('case:case-pass-recovered-step')!
    expect(statusRegressedCaseRow.dot).toBe('fail')
  })

  it('never synthesizes (Fail) or [0/N pass] on errored score-only Compare runs across 2 or 3 runs', () => {
    const makeScoreOnlyRun = (
      id: string,
      name: string,
      score: number,
      hasError: boolean
    ) =>
      makeRun({
        id,
        name,
        hasPassRule: false,
        hasError,
        graders: ['rca_accuracy'],
        cases: [
          makeCase({
            id: 'c-1',
            sourceCaseID: 'c-1',
            hasError,
            results: [
              makeResult({
                id: `r-${id}`,
                caseID: 'c-1',
                status: hasError ? 'error' : 'completed',
                hasError,
                grades: [
                  makeGrade({
                    name: 'rca_accuracy',
                    score,
                    passed: null,
                  }),
                ],
              }),
            ],
          }),
        ],
      })

    const r1 = makeScoreOnlyRun('r1', 'base', 0.8, false)
    const r2 = makeScoreOnlyRun('r2', 'cand-a', 0.25, true)
    const r3 = makeScoreOnlyRun('r3', 'cand-b', 0.5, true)

    const twoRunModel = buildEvalComparison(r1, [r2])
    const twoRunRows = buildEvalCompareTreeRows(
      twoRunModel,
      twoRunModel.rows,
      new Set(),
      new Set(),
      new Map()
    )
    const r2Row = twoRunRows.find(r => r.id === 'run:c-1:r2')!
    expect(r2Row.dot).toBe('fail')
    expect(r2Row.graderCells.get('grader:rca_accuracy')).toMatchObject({
      valueText: '0.25',
      qualifier: '',
    })
    const twoTotals = computeCompareFooterTotals(twoRunModel, twoRunModel.rows)
    expect(twoTotals.graderCells.get('grader:rca_accuracy')).toMatchObject({
      valueText: '-0.55',
      qualifier: '',
    })

    const threeRunModel = buildEvalComparison(r1, [r2, r3])
    const threeCell = computeCompareCaseGraderCell(
      threeRunModel.rows[0]!,
      'rca_accuracy',
      threeRunModel
    )
    expect(threeCell).toMatchObject({
      dot: 'fail',
      valueText: '0.25 to 0.80',
      qualifier: '',
    })
  })

  it('propagates Compare currencyMode into buildCaseEntry costText even when one run omits case currency', () => {
    const usdBase = makeRun({
      id: 'run-usd',
      name: 'base',
      costCurrency: 'USD',
      cases: [
        makeCase({
          id: 'c-cost',
          sourceCaseID: 'c-cost',
          results: [
            makeResult({
              id: 'r-usd',
              caseID: 'c-cost',
              cost: 0.0085,
              costCurrency: 'USD',
            }),
          ],
        }),
      ],
    })
    const missingCurrencyTarget = makeRun({
      id: 'run-no-curr',
      name: 'cand',
      costCurrency: null,
      cases: [
        makeCase({
          id: 'c-cost',
          sourceCaseID: 'c-cost',
          results: [
            makeResult({
              id: 'r-no-curr',
              caseID: 'c-cost',
              cost: 0.0042,
              costCurrency: null,
            }),
          ],
        }),
      ],
    })
    const compare = buildEvalComparison(usdBase, [missingCurrencyTarget])
    expect(compare.currencyMode).toEqual({ kind: 'single', currency: 'USD' })
    expect(compare.rows[0]!.entriesByRunID.get('run-no-curr')?.costText).toBe(
      '$0.0042'
    )
  })

  it('sets row.input and row.target only when every present run agrees, preserving drifted values in run entries', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'base',
      cases: [
        makeCase({
          id: 'c-shared',
          sourceCaseID: 'c-shared',
          input: { kind: 'string', value: 'same prompt' },
          target: { kind: 'string', value: 'same answer' },
        }),
        makeCase({
          id: 'c-drifted',
          sourceCaseID: 'c-drifted',
          input: { kind: 'string', value: 'prompt v1' },
          target: { kind: 'string', value: 'answer v1' },
        }),
        makeCase({
          id: 'c-partial',
          sourceCaseID: 'c-partial',
          input: { kind: 'string', value: 'only on base' },
          target: null,
        }),
      ],
    })
    const candRun = makeRun({
      id: 'run-cand',
      name: 'cand',
      cases: [
        makeCase({
          id: 'c-shared',
          sourceCaseID: 'c-shared',
          input: { kind: 'string', value: 'same prompt' },
          target: { kind: 'string', value: 'same answer' },
        }),
        makeCase({
          id: 'c-drifted',
          sourceCaseID: 'c-drifted',
          input: { kind: 'string', value: 'prompt v2' },
          target: { kind: 'string', value: 'answer v2' },
        }),
        makeCase({
          id: 'c-partial',
          sourceCaseID: 'c-partial',
          input: null,
          target: { kind: 'string', value: 'only on cand' },
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [candRun])
    const shared = model.rows.find(r => r.compareKey === 'c-shared')!
    const drifted = model.rows.find(r => r.compareKey === 'c-drifted')!
    const partial = model.rows.find(r => r.compareKey === 'c-partial')!

    expect(shared.input).toEqual({ kind: 'string', value: 'same prompt' })
    expect(shared.target).toEqual({ kind: 'string', value: 'same answer' })
    expect(drifted.input).toBeNull()
    expect(drifted.target).toBeNull()
    expect(partial.input).toBeNull()
    expect(partial.target).toBeNull()

    expect(drifted.entriesByRunID.get('run-base')?.evalCase.input).toEqual({
      kind: 'string',
      value: 'prompt v1',
    })
    expect(drifted.entriesByRunID.get('run-cand')?.evalCase.target).toEqual({
      kind: 'string',
      value: 'answer v2',
    })
  })

  it('computes cross-run Pass^k and Pass@1 on Compare rows, sorts nulls last, and computes footer means', () => {
    const run1 = makeRun({
      id: 'r1',
      name: 'run-1',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-1',
          sourceCaseID: 'case-1',
          ordinal: 0,
          results: [
            makeResult({
              id: 'r1-c1-1',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'r1-c1-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-2',
          sourceCaseID: 'case-2',
          ordinal: 1,
          results: [
            makeResult({
              id: 'r1-c2-1',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'r1-c2-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-3',
          sourceCaseID: 'case-3',
          ordinal: 2,
          results: [
            makeResult({
              id: 'r1-c3-1',
              status: 'completed',
              grades: [makeGrade({ name: 'reward', passed: null, score: 0.5 })],
            }),
          ],
        }),
      ],
    })
    const run2 = makeRun({
      id: 'r2',
      name: 'run-2',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-1-b',
          sourceCaseID: 'case-1',
          ordinal: 0,
          results: [
            makeResult({
              id: 'r2-c1-1',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'r2-c1-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-2-b',
          sourceCaseID: 'case-2',
          ordinal: 1,
          results: [
            makeResult({
              id: 'r2-c2-1',
              hasError: true,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'r2-c2-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-3-b',
          sourceCaseID: 'case-3',
          ordinal: 2,
          results: [
            makeResult({
              id: 'r2-c3-1',
              status: 'completed',
              grades: [makeGrade({ name: 'reward', passed: null, score: 0.9 })],
            }),
          ],
        }),
      ],
    })
    const run3 = makeRun({
      id: 'r3',
      name: 'run-3',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-1-c',
          sourceCaseID: 'case-1',
          ordinal: 0,
          results: [
            makeResult({
              id: 'r3-c1-1',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
            makeResult({
              id: 'r3-c1-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-2-c',
          sourceCaseID: 'case-2',
          ordinal: 1,
          results: [
            makeResult({
              id: 'r3-c2-1',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'r3-c2-2',
              repeatIndex: 1,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-3-c',
          sourceCaseID: 'case-3',
          ordinal: 2,
          results: [
            makeResult({
              id: 'r3-c3-1',
              status: 'completed',
              grades: [makeGrade({ name: 'reward', passed: null, score: 0.7 })],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(run1, [run2, run3])
    const row1 = model.rows.find(r => r.compareKey === 'case-1')!
    const row2 = model.rows.find(r => r.compareKey === 'case-2')!
    const row3 = model.rows.find(r => r.compareKey === 'case-3')!

    expect(row1.evaluatedRuns).toBe(3)
    expect(row1.passedAllRuns).toBe(1)
    expect(row1.passPowK).toBeCloseTo(1 / 3)
    expect(row1.passAt1).toBeCloseTo(0.5)

    // Errored trial keeps run-2 out of passedAllRuns and reduces trial pass share.
    expect(row2.evaluatedRuns).toBe(3)
    expect(row2.passedAllRuns).toBe(2)
    expect(row2.passPowK).toBeCloseTo(2 / 3)
    expect(row2.passAt1).toBeCloseTo(5 / 6)

    // Score-only case without pass/fail rule stays null.
    expect(row3.evaluatedRuns).toBe(0)
    expect(row3.passPowK).toBeNull()
    expect(row3.passAt1).toBeNull()

    const ascPowK = sortEvalCompareTreeCases(
      model.rows,
      { key: 'passPowK', direction: 'asc' },
      model
    )
    expect(ascPowK.map(r => r.compareKey)).toEqual([
      'case-1',
      'case-2',
      'case-3',
    ])

    const descAt1 = sortEvalCompareTreeCases(
      model.rows,
      { key: 'passAt1', direction: 'desc' },
      model
    )
    expect(descAt1.map(r => r.compareKey)).toEqual([
      'case-2',
      'case-1',
      'case-3',
    ])

    const treeRows = buildEvalCompareTreeRows(
      model,
      ascPowK,
      new Set(['case:c-1', 'case:c-2', 'case:c-3']),
      new Set(),
      new Map()
    )
    expect(treeRows[0]!.passPowKCell.valueText).toBe('33.3%')
    expect(treeRows[0]!.passPowKCell.qualifier).toBe('(1/3)')
    expect(treeRows[0]!.passPowKCell.dot).toBe('none')
    expect(treeRows[0]!.passAt1Cell.valueText).toBe('50.0%')
    expect(treeRows[0]!.passAt1Cell.dot).toBe('none')
    expect(treeRows[2]!.passPowKCell).toEqual(EMPTY_GRADER_CELL)
    expect(treeRows[2]!.passAt1Cell).toEqual(EMPTY_GRADER_CELL)

    // 0.0% all-fail Pass^k and Pass@1 mark dot='fail' cleanly while grader-only failures with healthy steps keep stepsCell.hasError=false.
    const allFailBase = makeRun({
      id: 'run-af-1',
      name: 'af-1',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-af',
          results: [
            makeResult({
              id: 'r-af-1',
              hasError: false,
              hasToolError: false,
              steps: [makeStep({ id: 's-af-1', hasError: false })],
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
      ],
    })
    const allFailTarget = makeRun({
      id: 'run-af-2',
      name: 'af-2',
      graders: ['reward'],
      cases: [
        makeCase({
          id: 'c-af',
          results: [
            makeResult({
              id: 'r-af-2',
              hasError: false,
              hasToolError: false,
              steps: [makeStep({ id: 's-af-2', hasError: false })],
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
          ],
        }),
      ],
    })
    const afModel = buildEvalComparison(allFailBase, [allFailTarget])
    const [afCaseRow] = buildEvalCompareTreeRows(
      afModel,
      afModel.rows,
      new Set(),
      new Set(),
      new Map()
    )
    expect(afCaseRow!.passPowKCell.dot).toBe('fail')
    expect(afCaseRow!.passPowKCell.valueText).toBe('0.0%')
    expect(afCaseRow!.passPowKCell.qualifier).toBe('(0/2)')
    expect(afCaseRow!.passAt1Cell.dot).toBe('fail')
    expect(afCaseRow!.passAt1Cell.valueText).toBe('0.0%')
    expect(afCaseRow!.stepsCell.hasError).toBe(false)

    const totals = computeCompareFooterTotals(model, model.rows)
    expect(totals.passPowKText).toBe('50.0%')
    expect(totals.passAt1Text).toBe('66.7%')
  })

  it('swaps compare base purely and promotes next checked target when unchecking base', () => {
    // Swapping moves the next base out of targets and puts prior base into that target slot.
    expect(swapCompareBase('run-a', ['run-b', 'run-c'], 'run-c')).toEqual({
      baseRunID: 'run-c',
      targetRunIDs: ['run-b', 'run-a'],
    })

    // No-op when nextBaseRunID is already base or not in targets.
    expect(swapCompareBase('run-a', ['run-b', 'run-c'], 'run-a')).toEqual({
      baseRunID: 'run-a',
      targetRunIDs: ['run-b', 'run-c'],
    })
    expect(swapCompareBase('run-a', ['run-b', 'run-c'], 'run-z')).toEqual({
      baseRunID: 'run-a',
      targetRunIDs: ['run-b', 'run-c'],
    })

    // Unchecking a target removes only that target.
    expect(uncheckCompareRun('run-a', ['run-b', 'run-c'], 'run-b')).toEqual({
      baseRunID: 'run-a',
      targetRunIDs: ['run-c'],
    })

    // Unchecking the active base promotes targetRunIDs[0] cleanly.
    expect(uncheckCompareRun('run-a', ['run-b', 'run-c'], 'run-a')).toEqual({
      baseRunID: 'run-b',
      targetRunIDs: ['run-c'],
    })

    // Sole checked base cannot be unchecked.
    expect(uncheckCompareRun('run-a', [], 'run-a')).toEqual({
      baseRunID: 'run-a',
      targetRunIDs: [],
    })
  })

  it('preserves compareKey/local annotations in compare rows, filters by metadata across active runs, and excludes annotations from JSON export', () => {
    const baseRun = makeRun({
      id: 'run-base',
      cases: [
        makeCase({
          id: 'base-uuid-1',
          sourceCaseID: null,
          compareKey: 'canonical-1',
          name: 'Case One',
          localTags: ['flaky'],
          localNote: 'Shared triage note',
          metadata: {
            kind: 'map',
            value: [
              { key: 'difficulty', value: { kind: 'string', value: 'hard' } },
            ],
          },
          results: [
            makeResult({
              id: 'rb1',
              caseID: 'base-uuid-1',
              grades: [
                makeGrade({
                  id: 'gb1',
                  name: 'reward',
                  passed: true,
                  score: 1,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'base-uuid-2',
          sourceCaseID: 'case-2',
          compareKey: 'case-2',
          name: 'Case Two',
          localTags: [],
          localNote: null,
          results: [
            makeResult({
              id: 'rb2',
              caseID: 'base-uuid-2',
              grades: [
                makeGrade({
                  id: 'gb2',
                  name: 'reward',
                  passed: true,
                  score: 1,
                }),
              ],
            }),
          ],
        }),
      ],
    })
    const targetRun = makeRun({
      id: 'run-cand',
      cases: [
        makeCase({
          id: 'cand-uuid-1',
          sourceCaseID: null,
          compareKey: 'canonical-1',
          name: 'Case One',
          localTags: ['flaky'],
          localNote: 'Shared triage note',
          metadata: {
            kind: 'map',
            value: [
              { key: 'category', value: { kind: 'string', value: 'locks' } },
            ],
          },
          results: [
            makeResult({
              id: 'rc1',
              caseID: 'cand-uuid-1',
              grades: [
                makeGrade({
                  id: 'gc1',
                  name: 'reward',
                  passed: false,
                  score: 0,
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'cand-uuid-2',
          sourceCaseID: 'case-2',
          compareKey: 'case-2',
          name: 'Case Two',
          localTags: [],
          localNote: null,
          results: [
            makeResult({
              id: 'rc2',
              caseID: 'cand-uuid-2',
              grades: [
                makeGrade({
                  id: 'gc2',
                  name: 'reward',
                  passed: true,
                  score: 1,
                }),
              ],
            }),
          ],
        }),
      ],
    })

    expect(compareCaseKey(baseRun.cases[0]!)).toBe('canonical-1')
    const model = buildEvalComparison(baseRun, [targetRun])
    expect(model.rows[0]?.compareKey).toBe('canonical-1')
    expect(model.rows[0]?.localTags).toEqual(['flaky'])
    expect(model.rows[0]?.localNote).toBe('Shared triage note')

    // Base carries difficulty:hard, candidate carries category:locks -> AND across both runs' entries matches row 1.
    const filtered = filterEvalCompareRows(model, {
      outcomes: new Set(['regressed']),
      localTags: ['flaky'],
      hasNote: false,
      untagged: false,
      selectedStoredFacets: new Set([
        encodeStoredFacetKey('difficulty', 'hard'),
        encodeStoredFacetKey('category', 'locks'),
      ]),
      stepErrorCompareKeys: null,
    })
    expect(filtered.map(r => r.compareKey)).toEqual(['canonical-1'])

    const treeRows = buildEvalCompareTreeRows(
      model,
      filtered,
      new Set(['case:base-uuid-1']),
      new Set(),
      new Map()
    )
    expect(treeRows[0]?.localTags).toEqual(['flaky'])

    const exported = serializeEvalComparisonJSON(model, model.rows[0]!)
    expect(exported).not.toContain('"localTags"')
    expect(exported).not.toContain('"localNote"')
    expect(exported).not.toContain('Shared triage note')
  })

  it('resolves one active target run from tree selection and scopes Compare Detail to Base plus that target', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'gpt-5',
      cases: [
        makeCase({
          id: 'case-1',
          sourceCaseID: 'shared-1',
          results: [
            makeResult({
              id: 'res-base',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
      ],
    })
    const passingTarget = makeRun({
      id: 'run-pass',
      name: 'o3-mini',
      cases: [
        makeCase({
          id: 'case-1-p',
          sourceCaseID: 'shared-1',
          results: [
            makeResult({
              id: 'res-pass',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
      ],
    })
    const regressedTarget = makeRun({
      id: 'run-fail',
      name: 'claude-sonnet',
      cases: [
        makeCase({
          id: 'case-1-f',
          sourceCaseID: 'shared-1',
          results: [
            makeResult({
              id: 'res-fail',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [makeStep({ id: 'st-fail-1', name: 'check_db' })],
            }),
          ],
        }),
      ],
    })

    const fullModel = buildEvalComparison(baseRun, [
      passingTarget,
      regressedTarget,
    ])
    expect(fullModel.runs).toHaveLength(3)

    // Case row or Base row selects first regressed non-base run (run-fail).
    expect(resolveCompareTargetRunID(fullModel, 'case:case-1')).toBe('run-fail')
    expect(resolveCompareTargetRunID(fullModel, 'run:case-1:run-base')).toBe(
      'run-fail'
    )

    // Explicit non-base run row or child step row picks that run even when non-regressed.
    expect(resolveCompareTargetRunID(fullModel, 'run:case-1:run-pass')).toBe(
      'run-pass'
    )
    expect(
      resolveCompareTargetRunID(
        fullModel,
        'run:case-1:run-pass:res:res-pass:step:s-1'
      )
    ).toBe('run-pass')

    // Scoping reduces a 3-run compare model cleanly to Base + chosen target run.
    const scopedPass = scopeEvalCompareModel(fullModel, 'run-pass')!
    expect(scopedPass.runs.map(r => r.id)).toEqual(['run-base', 'run-pass'])
    const scopedFail = scopeEvalCompareModel(fullModel, 'run-fail')!
    expect(scopedFail.runs.map(r => r.id)).toEqual(['run-base', 'run-fail'])
  })

  it('allocates collision-free bright family colours with missing-model fallback and overrides', () => {
    const allowedColors = new Set(GRAPH_COLORS.map(c => c.toLowerCase()))

    for (const theme of ['madoromi-aki-yoru', 'madoromi-aki-hiru'] as const) {
      const expectedPalette = AUTOMATIC_COLOR_SLOTS.map(
        slot => getSeriesPalette(theme)[slot]!
      )
      const actualPalette = nonErrorRunPalette(theme)
      expect(actualPalette).toEqual(expectedPalette)
      expect(actualPalette.length).toBe(AUTOMATIC_COLOR_SLOTS.length)
      for (const hex of actualPalette) {
        expect(allowedColors.has(hex.toLowerCase())).toBe(true)
      }
    }

    // Known model families share collision-free evalFamilyColor slots (so DeepSeek and MiniMax never collide).
    const familyColors = [
      'Claude',
      'GPT',
      'Gemini',
      'DeepSeek',
      'Qwen',
      'MiniMax',
      'GLM',
      'Other',
    ].map(family => evalFamilyColor(family, 'madoromi-aki-yoru'))
    expect(new Set(familyColors).size).toBe(8)

    expect(resolveEvalModelFamily('anthropic/claude-opus-4-6')).toBe('Claude')
    expect(resolveEvalModelFamily('sonnet')).toBe('Claude')
    expect(resolveEvalModelFamily('openai/gpt-5.4-mini')).toBe('GPT')
    expect(resolveEvalModelFamily('google/gemini-2.5-pro')).toBe('Gemini')
    expect(resolveEvalModelFamily('google/gemma-3-27b-it')).toBe('Gemma')
    expect(resolveEvalModelFamily('deepseek/deepseek-r1')).toBe('DeepSeek')
    expect(resolveEvalModelFamily('qwen/qwen3-coder')).toBe('Qwen')
    expect(resolveEvalModelFamily('minimax/minimax-m2.5')).toBe('MiniMax')
    expect(resolveEvalModelFamily('zhipu/glm-4.7')).toBe('GLM')
    expect(resolveEvalModelFamily('meta-llama/llama-4-maverick')).toBe('Llama')
    expect(resolveEvalModelFamily('mistralai/devstral-2')).toBe('Mistral')
    expect(resolveEvalModelFamily('moonshot/kimi-k2')).toBe('Kimi')
    expect(resolveEvalModelFamily('xai/grok-4')).toBe('Grok')
    expect(resolveEvalModelFamily('openai/o3-mini')).toBe('o3')
    expect(resolveEvalModelFamily('openrouter/acme/solar-v2-instruct')).toBe(
      'acme/solar'
    )
    expect(resolveEvalModelFamily('vertex_ai/claude-3-5-haiku@latest')).toBe(
      'Claude'
    )
    expect(resolveEvalModelFamily('solar-v2-instruct')).toBe('solar')
    expect(resolveEvalModelFamily('model-5')).not.toBe(
      resolveEvalModelFamily('model-23')
    )
    expect(resolveEvalModelFamily('')).toBeNull()
    expect(resolveEvalModelFamily(null)).toBeNull()
    expect(resolveEvalModelFamily(undefined)).toBeNull()

    expect(evalFamilyColorIdentity('Claude')).toBe('family:claude')
    expect(evalRunColorIdentity('r1', 'anthropic/claude-sonnet-4')).toBe(
      'family:claude'
    )
    expect(evalRunColorIdentity('r2', null)).toBe('r2')

    expect(
      resolveEvalColorTarget({
        runID: 'run-claude-1',
        model: 'claude-sonnet-4-6',
        fallbackIdentityName: 'Claude Sonnet',
        displayName: 'Claude Sonnet',
      })
    ).toEqual({
      scope: EVAL_FALLBACK_RUN_COLOR_SCOPE,
      identity: 'run-claude-1',
      label: 'Colour for Claude Sonnet',
    })
    expect(
      resolveEvalColorTarget({
        runID: 'run-missing-a',
        model: null,
        fallbackIdentityName: 'Custom A',
        displayName: 'Custom A',
      })
    ).toEqual({
      scope: EVAL_FALLBACK_RUN_COLOR_SCOPE,
      identity: 'run-missing-a',
      label: 'Colour for Custom A',
    })
    expect(
      resolveEvalColorTarget({
        runID: 'run-missing-b',
        model: '',
        fallbackIdentityName: null,
        displayName: 'duplicate-run',
      })
    ).toEqual({
      scope: EVAL_FALLBACK_RUN_COLOR_SCOPE,
      identity: 'run-missing-b',
      label: 'Colour for duplicate-run',
    })

    const runs = [
      'run-claude-1',
      'run-claude-2',
      'run-gpt-1',
      'run-gemini-1',
      'run-missing-a',
      'run-missing-b',
    ]
    const models = new Map<string, string | null>([
      ['run-claude-1', 'claude-sonnet-4-6'],
      ['run-claude-2', 'haiku'],
      ['run-gpt-1', 'gpt-5'],
      ['run-gemini-1', 'gemini-2.5-pro'],
      ['run-missing-a', null],
      ['run-missing-b', ''],
    ])
    const names = new Map<string, string | null>([
      ['run-claude-1', 'Claude Sonnet'],
      ['run-claude-2', 'Claude Haiku'],
      ['run-gpt-1', 'GPT 5'],
      ['run-gemini-1', 'Gemini 2.5 Pro'],
      ['run-missing-a', 'Custom A'],
      ['run-missing-b', 'Custom B'],
    ])
    expect(
      resolveUniqueEvalRunFallbackNames(
        ['a', 'b', 'c', 'd'],
        new Map([
          ['a', 'Unique Name'],
          ['b', 'dup'],
          ['c', 'dup'],
          ['d', '   '],
        ])
      )
    ).toEqual(
      new Map([
        ['a', 'Unique Name'],
        ['b', null],
        ['c', null],
        ['d', null],
      ])
    )
    const colors = assignEvalRunColors(runs, 'madoromi-aki-yoru', models, names)
    expect(new Set(colors.values()).size).toBe(runs.length)
    expect(colors.get('run-claude-1')).not.toBe(colors.get('run-claude-2'))
    expect(colors.get('run-claude-1')).not.toBe(colors.get('run-gpt-1'))
    expect(colors.get('run-gpt-1')).not.toBe(colors.get('run-gemini-1'))
    expect(colors.get('run-missing-a')).not.toBe(colors.get('run-missing-b'))
    expect(
      defaultEvalRunColor('run-claude-1', 'madoromi-aki-yoru', 'opus')
    ).toBe(colors.get('run-claude-1'))
    for (const hex of colors.values()) {
      expect(allowedColors.has(hex.toLowerCase())).toBe(true)
    }

    // Two-pass assignment gives the first run of each canonical family its canonical swatch
    // and every subsequent run (even in the same family) a distinct unused swatch.
    const sameFamily = assignEvalRunColors(
      ['run-gem-1', 'run-gem-2'],
      'madoromi-aki-yoru',
      new Map([
        ['run-gem-1', 'google/gemini-2.5-pro'],
        ['run-gem-2', 'google/gemini-2.5-flash'],
      ]),
      new Map([
        ['run-gem-1', 'Gemini Neon'],
        ['run-gem-2', 'Gemini Hydrogen'],
      ])
    )
    const geminiFamilyHex = evalFamilyColor('Gemini', 'madoromi-aki-yoru')
    expect(sameFamily.get('run-gem-1')).toBe(geminiFamilyHex)
    expect(sameFamily.get('run-gem-2')).not.toBe(geminiFamilyHex)

    const duplicateNamesSameFamily = assignEvalRunColors(
      ['run-gem-a', 'run-gem-b'],
      'madoromi-aki-yoru',
      new Map([
        ['run-gem-a', 'gemini-2.5-pro'],
        ['run-gem-b', 'gemini-2.5-pro'],
      ]),
      new Map([
        ['run-gem-a', 'duplicate-run'],
        ['run-gem-b', 'duplicate-run'],
      ])
    )
    expect(duplicateNamesSameFamily.get('run-gem-a')).toBe(geminiFamilyHex)
    expect(duplicateNamesSameFamily.get('run-gem-b')).not.toBe(geminiFamilyHex)

    // Runs without a recorded model get distinct automatic palette colours.
    const missingModelRuns = assignEvalRunColors(
      ['run-nomodel-1', 'run-nomodel-2', 'run-nomodel-3', 'run-nomodel-4'],
      'madoromi-aki-yoru',
      new Map([
        ['run-nomodel-1', null],
        ['run-nomodel-2', ''],
        ['run-nomodel-3', null],
        ['run-nomodel-4', '   '],
      ]),
      new Map([
        ['run-nomodel-1', 'Custom Neon'],
        ['run-nomodel-2', 'Custom Hydrogen'],
        ['run-nomodel-3', 'duplicate-run'],
        ['run-nomodel-4', 'duplicate-run'],
      ])
    )
    expect(new Set(missingModelRuns.values()).size).toBe(4)

    // Per-run overrides apply only to that run ID without affecting sibling runs of the same family.
    try {
      graphColorOverrides.set(
        EVAL_FALLBACK_RUN_COLOR_SCOPE,
        'run-claude-1',
        '#38acc2'
      )
      const withRunOverride = assignEvalRunColors(
        runs,
        'madoromi-aki-yoru',
        models,
        names
      )
      expect(withRunOverride.get('run-claude-1')).toBe('#38acc2')
      expect(withRunOverride.get('run-claude-2')).toBe(
        colors.get('run-claude-2')
      )
      expect(
        defaultEvalRunColor('run-claude-1', 'madoromi-aki-yoru', 'opus')
      ).toBe('#38acc2')
      expect(withRunOverride.get('run-gpt-1')).toBe(colors.get('run-gpt-1'))
      expect(withRunOverride.get('run-missing-a')).toBe(
        colors.get('run-missing-a')
      )

      graphColorOverrides.set(
        EVAL_FALLBACK_RUN_COLOR_SCOPE,
        'run-missing-a',
        '#4b7535'
      )
      const withMissingOverride = assignEvalRunColors(
        runs,
        'madoromi-aki-yoru',
        models,
        names
      )
      expect(withMissingOverride.get('run-missing-a')).toBe('#4b7535')
      expect(withMissingOverride.get('run-missing-b')).toBe(
        colors.get('run-missing-b')
      )
    } finally {
      graphColorOverrides.set(
        EVAL_FALLBACK_RUN_COLOR_SCOPE,
        'run-claude-1',
        null
      )
      graphColorOverrides.set(
        EVAL_FALLBACK_RUN_COLOR_SCOPE,
        'run-missing-a',
        null
      )
    }
    expect(
      defaultEvalRunColor('run-claude-1', 'madoromi-aki-yoru', 'opus')
    ).toBe(colors.get('run-claude-1'))
  })

  it('assigns canonical OKLab swatches to the first run of each family and distinct unused swatches to duplicate and unknown runs', () => {
    const canonicalFamilies = [
      'Claude',
      'Qwen',
      'GPT',
      'Gemini',
      'DeepSeek',
      'Llama',
      'Mistral',
      'Gemma',
      'Codex',
      'MiniMax',
      'Kimi',
      'GLM',
      'Nova',
      'Command',
      'Phi',
      'o3',
      'o4',
      'o1',
    ]
    const canonicalSlots = new Set<number>()
    for (const family of canonicalFamilies) {
      const slot = evalCanonicalFamilySlot(family)
      expect(slot).not.toBeNull()
      expect(AUTOMATIC_COLOR_SLOTS).toContain(slot!)
      expect(canonicalSlots.has(slot!)).toBe(false)
      canonicalSlots.add(slot!)
    }

    const theme = 'madoromi-aki-yoru'
    const palette = getSeriesPalette(theme)
    const canonicalHexes = new Set(
      [...canonicalSlots].map(slot => palette[slot]!.toLowerCase())
    )
    expect(
      canonicalHexes.has(evalFamilyColor('Grok', theme).toLowerCase())
    ).toBe(false)
    expect(
      canonicalHexes.has(evalFamilyColor('acme/solar', theme).toLowerCase())
    ).toBe(false)

    // Even when Qwen duplicates precede Claude, Qwen 1 and Claude 1 keep their canonical swatches
    // and Qwen 2+ get distinct unused swatches.
    const mixedIDs = ['qwen-1', 'qwen-2', 'qwen-3', 'claude-1', 'unknown-1']
    const mixedModels = new Map<string, string | null>([
      ['qwen-1', 'qwen/qwen3-4b'],
      ['qwen-2', 'qwen/qwen3-8b'],
      ['qwen-3', 'qwen/qwen3-14b'],
      ['claude-1', 'claude-sonnet-4-6'],
      ['unknown-1', null],
    ])
    const assigned = assignEvalRunColors(mixedIDs, theme, mixedModels)
    expect(new Set(assigned.values()).size).toBe(mixedIDs.length)
    expect(assigned.get('qwen-1')).toBe(
      palette[evalCanonicalFamilySlot('Qwen')!]!
    )
    expect(assigned.get('claude-1')).toBe(
      palette[evalCanonicalFamilySlot('Claude')!]!
    )
    expect(assigned.get('qwen-2')).not.toBe(assigned.get('qwen-1'))
    expect(assigned.get('qwen-3')).not.toBe(assigned.get('claude-1'))
  })

  it('groups k>1 Compare runs into case -> run -> repeat -> step while preserving k=1 case -> run -> step', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'base-run',
      costCurrency: 'USD',
      cases: [
        makeCase({
          id: 'c-k3',
          sourceCaseID: 'case-k3',
          name: 'multi-attempt-case',
          results: [
            makeResult({
              id: 'b-r1',
              caseID: 'c-k3',
              repeatIndex: 0,
              duration: 1_000_000_000n,
              totalTokens: 100n,
              cost: 0.01,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 'b-r1-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'gpt-5',
                }),
              ],
            }),
            makeResult({
              id: 'b-r2',
              caseID: 'c-k3',
              repeatIndex: 1,
              duration: 2_000_000_000n,
              totalTokens: 200n,
              cost: 0.02,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 'b-r2-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'gpt-5',
                }),
                makeStep({
                  id: 'b-r2-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'grep_code',
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-k1',
          sourceCaseID: 'case-k1',
          name: 'single-attempt-case',
          results: [
            makeResult({
              id: 'b-k1',
              caseID: 'c-k1',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 'b-k1-s1',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'read_file',
                }),
              ],
            }),
          ],
        }),
      ],
    })
    const targetRun = makeRun({
      id: 'run-target',
      name: 'target-run',
      costCurrency: 'USD',
      cases: [
        makeCase({
          id: 'c-k3-t',
          sourceCaseID: 'case-k3',
          name: 'multi-attempt-case',
          results: [
            makeResult({
              id: 't-r1',
              caseID: 'c-k3-t',
              repeatIndex: 0,
              duration: 1_500_000_000n,
              totalTokens: 150n,
              cost: 0.015,
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 't-r1-s1',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'run_sql',
                }),
              ],
            }),
            makeResult({
              id: 't-r2',
              caseID: 'c-k3-t',
              repeatIndex: 1,
              hasError: true,
              duration: 3_000_000_000n,
              totalTokens: 320n,
              cost: 0.03,
              traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
              spanId: '5555555555555555',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
              steps: [
                makeStep({
                  id: 't-r2-s1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'sonnet',
                }),
                makeStep({
                  id: 't-r2-s2',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'bash_exec',
                  hasError: true,
                  errorMessage: 'exit code 1',
                }),
                makeStep({
                  id: 't-r2-s3',
                  ordinal: 2,
                  kind: 'observation',
                  name: 'stderr',
                }),
              ],
            }),
          ],
        }),
        makeCase({
          id: 'c-k1-t',
          sourceCaseID: 'case-k1',
          name: 'single-attempt-case',
          results: [
            makeResult({
              id: 't-k1',
              caseID: 'c-k1-t',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
              steps: [
                makeStep({
                  id: 't-k1-s1',
                  ordinal: 0,
                  kind: 'tool',
                  name: 'list_files',
                }),
              ],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(baseRun, [targetRun])
    const runKey = compareRunRowID('c-k3', 'run-target')
    const rep2Key = compareRepeatRowID('c-k3', 'run-target', 't-r2')
    const k1RunKey = compareRunRowID('c-k1', 'run-target')

    const caseSel = resolveCompareSelection(model, compareCaseRowID('c-k3'))
    expect(caseSel?.kind).toBe('compare')
    expect(caseSel && 'repeatOrdinal' in caseSel).toBe(false)

    expect(parseCompareRowID(rep2Key)).toEqual({
      kind: 'repeat',
      caseID: 'c-k3',
      runID: 'run-target',
      resultID: 't-r2',
    })
    expect(resolveCompareTargetRunID(model, rep2Key)).toBe('run-target')
    const repSel = resolveCompareSelection(model, rep2Key)
    expect(repSel?.kind).toBe('detail')
    expect(repSel && 'repeatOrdinal' in repSel).toBe(false)
    if (repSel?.kind === 'detail') {
      expect(repSel.selection.kind).toBe('repeat')
      if (repSel.selection.kind === 'repeat') {
        expect(repSel.selection.run.id).toBe('run-target')
        expect(repSel.selection.result.id).toBe('t-r2')
        expect(repSel.selection.repeatIndex).toBe(1)
      }
    }

    const orphanModel = { ...model, rows: [] }
    const fallbackRepSel = resolveCompareSelection(
      orphanModel,
      compareRepeatRowID('c-k3', 'run-base', 'b-r2')
    )
    expect(fallbackRepSel?.kind).toBe('detail')
    if (fallbackRepSel?.kind === 'detail') {
      expect(fallbackRepSel.selection.kind).toBe('repeat')
      if (fallbackRepSel.selection.kind === 'repeat') {
        expect(fallbackRepSel.selection.result.id).toBe('b-r2')
        expect(fallbackRepSel.selection.repeatIndex).toBe(1)
      }
    }

    // Expanding target run opens #1 and #2 (collapsed by default) without rendering steps directly under run.
    const runExpandedOnly = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set([runKey, k1RunKey]),
      new Map([['run-target', '#caace5']])
    )
    const targetRunRow = runExpandedOnly.find(r => r.id === runKey)!
    expect(targetRunRow.tree.childrenCount).toBe(2)
    expect(targetRunRow.stepsCell.text).toBe('')
    expect(targetRunRow.stepsBar).toMatchObject({
      stepCount: 4,
      totalSteps: 4,
      maxSteps: 7,
      rulerMax: 7,
      hasError: true,
      segments: [
        {
          id: 't-r1',
          stepCount: 1,
          color: '#caace5',
          hasError: false,
          tooltip: 'Trial 1 · 1 step',
        },
        {
          id: 't-r2',
          stepCount: 3,
          color: '#caace5',
          hasError: true,
          errorTicks: [
            {
              offsetPercent: (1 / 3) * 100,
              widthPercent: (1 / 3) * 100,
              dimmed: false,
            },
          ],
          tooltip: 'Trial 2 · 3 steps (error)',
        },
      ],
    })

    const rep1Row = runExpandedOnly.find(
      r => r.id === compareRepeatRowID('c-k3', 'run-target', 't-r1')
    )!
    const rep2Row = runExpandedOnly.find(r => r.id === rep2Key)!
    expect(rep1Row).toMatchObject({
      kind: 'repeat',
      depth: 2,
      label: 'Trial 1',
      dot: 'pass',
      subtreeCollapsed: true,
    })
    expect(rep1Row.stepsBar).toMatchObject({
      stepCount: 1,
      maxSteps: 7,
      rulerMax: 7,
    })
    expect(rep1Row.graderCells.get('grader:reward')).toMatchObject({
      valueText: '1.00',
      qualifier: '(Pass)',
    })
    expect(rep2Row).toMatchObject({
      kind: 'repeat',
      depth: 2,
      label: 'Trial 2',
      dot: 'fail',
      hasError: true,
      subtreeCollapsed: true,
    })
    expect(rep2Row.stepsBar).toMatchObject({
      stepCount: 3,
      maxSteps: 7,
      rulerMax: 7,
    })
    expect(rep2Row.traceRef).toEqual({
      traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
      spanId: '5555555555555555',
    })
    expect(rep2Row.graderCells.get('grader:reward')).toMatchObject({
      valueText: '0.00',
      qualifier: '(Fail)',
    })
    expect(
      runExpandedOnly.filter(r => r.kind === 'step' && r.caseID === 'c-k3')
    ).toHaveLength(0)

    // Expanding k=1 run still places steps directly at depth 2.
    const k1StepRow = runExpandedOnly.find(
      r =>
        r.kind === 'step' &&
        r.caseID === 'c-k1' &&
        r.id === compareStepRowID('c-k1', 'run-target', 't-k1', 't-k1-s1')
    )!
    expect(k1StepRow.depth).toBe(2)

    // Expanding repeat #2 emits steps at depth 3 cleanly without #2 qualifier repetition.
    const repExpandedRows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set([runKey, rep2Key]),
      new Map([['run-target', '#caace5']])
    )
    const nestedSteps = repExpandedRows.filter(
      r => r.kind === 'step' && r.caseID === 'c-k3'
    )
    expect(nestedSteps.map(s => [s.depth, s.label, s.qualifier])).toEqual([
      [3, 'sonnet', ''],
      [3, 'bash_exec', ''],
      [3, 'stderr', ''],
    ])
  })

  it('assigns green improved, red fail/regressed, and neutral default graderTones across case, run, and repeat rows', () => {
    const baseRun = makeRun({
      id: 'run-base',
      name: 'base-sonnet',
      cases: [
        makeCase({
          id: 'c-imp',
          sourceCaseID: 'c-imp',
          name: 'improved-case',
          results: [
            makeResult({
              id: 'b-r1',
              repeatIndex: 0,
              status: 'failed',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
            makeResult({
              id: 'b-r2',
              repeatIndex: 1,
              status: 'passed',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 'b-r3',
              repeatIndex: 2,
              status: 'passed',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 'c-same',
          sourceCaseID: 'c-same',
          name: 'same-case',
          results: [
            makeResult({
              id: 'b-s',
              grades: [
                makeGrade({ name: 'reward', passed: true, score: 1 }),
                makeGrade({
                  id: 'g-s',
                  name: 'faithfulness',
                  passed: null,
                  score: 0.7,
                }),
              ],
            }),
          ],
        }),
      ],
      graders: ['reward', 'faithfulness'],
    })

    const targetRun = makeRun({
      id: 'run-target',
      name: 'cand-gpt',
      cases: [
        makeCase({
          id: 't-imp',
          sourceCaseID: 'c-imp',
          name: 'improved-case',
          results: [
            makeResult({
              id: 't-r1',
              repeatIndex: 0,
              status: 'passed',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
            makeResult({
              id: 't-r2',
              repeatIndex: 1,
              status: 'failed',
              grades: [makeGrade({ name: 'reward', passed: false, score: 0 })],
            }),
            makeResult({
              id: 't-r3',
              repeatIndex: 2,
              status: 'passed',
              grades: [makeGrade({ name: 'reward', passed: true, score: 1 })],
            }),
          ],
        }),
        makeCase({
          id: 't-same',
          sourceCaseID: 'c-same',
          name: 'same-case',
          results: [
            makeResult({
              id: 't-s',
              grades: [
                makeGrade({ name: 'reward', passed: true, score: 1 }),
                makeGrade({
                  id: 'g-ts',
                  name: 'faithfulness',
                  passed: null,
                  score: 0.4,
                }),
              ],
            }),
          ],
        }),
      ],
      graders: ['reward', 'faithfulness'],
    })

    expect(
      compareChildGraderTone(
        {
          dot: 'fail',
          valueText: '0.00',
          qualifier: '(Fail)',
          sortRank: 0,
          sortScore: 0,
        },
        {
          dot: 'pass',
          valueText: '1.00',
          qualifier: '(Pass)',
          sortRank: 2,
          sortScore: 1,
        },
        { isBase: false, isPrimary: true }
      )
    ).toBe('improved')
    expect(
      compareChildGraderTone(
        {
          dot: 'none',
          valueText: '0.70',
          qualifier: '',
          sortRank: 1,
          sortScore: 0.7,
        },
        {
          dot: 'none',
          valueText: '0.40',
          qualifier: '',
          sortRank: 1,
          sortScore: 0.4,
        },
        { isBase: false, isPrimary: false }
      )
    ).toBe('fail')
    expect(
      compareChildGraderTone(
        {
          dot: 'pass',
          valueText: '1.00',
          qualifier: '(Pass)',
          sortRank: 2,
          sortScore: 1,
        },
        {
          dot: 'pass',
          valueText: '1.00',
          qualifier: '(Pass)',
          sortRank: 2,
          sortScore: 1,
        },
        { isBase: false, isPrimary: true }
      )
    ).toBe('default')

    const model = buildEvalComparison(baseRun, [targetRun])
    const rows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set([
        compareRunRowID('c-imp', 'run-base'),
        compareRunRowID('c-imp', 'run-target'),
      ]),
      new Map()
    )

    const impCase = rows.find(r => r.id === 'case:c-imp')!
    expect(impCase.graderTones?.get('grader:reward')).toBe('default')
    const sameCase = rows.find(r => r.id === 'case:c-same')!
    expect(sameCase.graderTones?.get('grader:reward')).toBe('default')
    expect(sameCase.graderTones?.get('grader:faithfulness')).toBe('fail')

    const sameBaseRun = rows.find(
      r => r.id === compareRunRowID('c-same', 'run-base')
    )!
    const sameTargetRun = rows.find(
      r => r.id === compareRunRowID('c-same', 'run-target')
    )!
    expect(sameBaseRun.graderTones?.get('grader:faithfulness')).toBe('default')
    expect(sameTargetRun.graderTones?.get('grader:faithfulness')).toBe('fail')

    // Per-repeat tones compare each attempt against Base's matching repeat ordinal (#1 improved, #2 regressed, #3 neutral).
    const baseRep1 = rows.find(
      r => r.id === compareRepeatRowID('c-imp', 'run-base', 'b-r1')
    )!
    const targetRep1 = rows.find(
      r => r.id === compareRepeatRowID('c-imp', 'run-target', 't-r1')
    )!
    const targetRep2 = rows.find(
      r => r.id === compareRepeatRowID('c-imp', 'run-target', 't-r2')
    )!
    const targetRep3 = rows.find(
      r => r.id === compareRepeatRowID('c-imp', 'run-target', 't-r3')
    )!
    expect(baseRep1.graderTones?.get('grader:reward')).toBe('fail')
    expect(targetRep1.graderTones?.get('grader:reward')).toBe('improved')
    expect(targetRep2.graderTones?.get('grader:reward')).toBe('fail')
    expect(targetRep3.graderTones?.get('grader:reward')).toBe('default')

    // Unhydrated k=1 Compare rows propagate res.hasToolError || res.hasError onto stepsBar.hasError.
    const errBase = makeRun({
      id: 'run-b-err',
      name: 'base',
      cases: [
        makeCase({
          id: 'c-err',
          sourceCaseID: 'c-err',
          results: [
            makeResult({
              id: 'r-err',
              stepCount: 4,
              steps: [],
              hasError: false,
              hasToolError: true,
            }),
          ],
        }),
      ],
    })
    const okCand = makeRun({
      id: 'run-c-ok',
      name: 'cand',
      cases: [
        makeCase({
          id: 'c-err-2',
          sourceCaseID: 'c-err',
          results: [
            makeResult({
              id: 'r-ok',
              stepCount: 3,
              steps: [],
              hasError: false,
              hasToolError: false,
            }),
          ],
        }),
      ],
    })
    const errCmpModel = buildEvalComparison(errBase, [okCand])
    const errCmpRows = buildEvalCompareTreeRows(
      errCmpModel,
      errCmpModel.rows,
      new Set(),
      new Set(),
      new Map()
    )
    expect(
      errCmpRows.find(r => r.id === compareRunRowID('c-err', 'run-b-err'))
        ?.stepsBar?.hasError
    ).toBe(true)
    expect(
      errCmpRows.find(r => r.id === compareRunRowID('c-err', 'run-c-ok'))
        ?.stepsBar?.hasError
    ).toBe(false)
  })

  it('sorts compare rows by total displayed top-level steps across runs', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      cases: [
        makeCase({
          id: 'b-high-single',
          sourceCaseID: 'case-high-single',
          name: 'High single',
          results: [
            makeResult({
              id: 'rb-hs',
              turnCount: 6,
              stepCount: 6,
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'b-higher-sum',
          sourceCaseID: 'case-higher-sum',
          name: 'Higher sum',
          results: [
            makeResult({
              id: 'rb-sum',
              turnCount: 4,
              stepCount: 4,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const cand = makeRun({
      id: 'run-cand',
      name: 'cand',
      cases: [
        makeCase({
          id: 'c-high-single',
          sourceCaseID: 'case-high-single',
          name: 'High single',
          results: [
            makeResult({
              id: 'rc-hs',
              turnCount: 1,
              stepCount: 1,
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'c-higher-sum',
          sourceCaseID: 'case-higher-sum',
          name: 'Higher sum',
          results: [
            makeResult({
              id: 'rc-sum',
              turnCount: 4,
              stepCount: 4,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const model = buildEvalComparison(base, [cand])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'steps', direction: 'asc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['b-high-single', 'b-higher-sum'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'steps', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['b-higher-sum', 'b-high-single'])
  })

  it('displays and sorts Test case row totals for Duration, Tool calls, Tokens, and Cost across 2 runs and mixed currency cases', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      costCurrency: 'USD',
      cases: [
        makeCase({
          id: 'c-alpha',
          sourceCaseID: 'alpha',
          name: 'alpha',
          ordinal: 0,
          toolCallCount: 2,
          results: [
            makeResult({
              id: 'r-a-b',
              duration: 800_000_000n,
              toolCallCount: 2,
              totalTokens: 900n,
              cost: 0.015,
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'c-beta',
          sourceCaseID: 'beta',
          name: 'beta',
          ordinal: 1,
          toolCallCount: 0,
          hasToolError: true,
          results: [
            makeResult({
              id: 'r-b-b',
              duration: 1_500_000_000n,
              toolCallCount: 0,
              hasToolError: true,
              totalTokens: 2_500n,
              cost: 0.04,
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'c-gamma',
          sourceCaseID: 'gamma',
          name: 'gamma',
          ordinal: 2,
          toolCallCount: 0,
          results: [
            makeResult({
              id: 'r-g-b',
              duration: null,
              toolCallCount: 0,
              hasToolError: false,
              totalTokens: null,
              cost: null,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const cand = makeRun({
      id: 'run-cand',
      name: 'cand',
      costCurrency: 'USD',
      cases: [
        makeCase({
          id: 'c-alpha-t',
          sourceCaseID: 'alpha',
          name: 'alpha',
          toolCallCount: 5,
          results: [
            makeResult({
              id: 'r-a-t',
              duration: 1_200_000_000n,
              toolCallCount: 5,
              totalTokens: 1_100n,
              cost: 0.025,
              steps: [],
            }),
          ],
        }),
        makeCase({
          id: 'c-beta-t',
          sourceCaseID: 'beta',
          name: 'beta',
          toolCallCount: 0,
          results: [
            makeResult({
              id: 'r-b-t',
              duration: 300_000_000n,
              toolCallCount: 0,
              totalTokens: 400n,
              cost: 0.005,
              steps: [],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(base, [cand])
    const rows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set(),
      new Map()
    )
    const alphaRow = rows.find(r => r.id === 'case:c-alpha')!
    const betaRow = rows.find(r => r.id === 'case:c-beta')!
    const gammaRow = rows.find(r => r.id === 'case:c-gamma')!

    expect(alphaRow.durationCell).toEqual({
      text: '2.00 s',
      hasError: false,
      subtle: false,
    })
    expect(alphaRow.toolsCell).toEqual({
      text: '7',
      hasError: false,
      subtle: false,
    })
    expect(alphaRow.tokensCell).toEqual({
      text: '2.0k',
      hasError: false,
      subtle: false,
    })
    expect(alphaRow.costCell).toEqual({
      text: '$0.0400',
      hasError: false,
      subtle: false,
    })

    expect(betaRow.durationCell).toEqual({
      text: '1.80 s',
      hasError: false,
      subtle: false,
    })
    expect(betaRow.toolsCell).toEqual({
      text: '0',
      hasError: true,
      subtle: false,
    })
    expect(betaRow.tokensCell).toEqual({
      text: '2.9k',
      hasError: false,
      subtle: false,
    })
    expect(betaRow.costCell).toEqual({
      text: '$0.0450',
      hasError: false,
      subtle: false,
    })

    expect(gammaRow.durationCell).toEqual({
      text: '',
      hasError: false,
      subtle: false,
    })
    expect(gammaRow.toolsCell).toEqual({
      text: '',
      hasError: false,
      subtle: false,
    })
    expect(gammaRow.tokensCell).toEqual({
      text: '',
      hasError: false,
      subtle: false,
    })
    expect(gammaRow.costCell).toEqual({
      text: '',
      hasError: false,
      subtle: false,
    })

    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'duration', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-alpha', 'c-beta', 'c-gamma'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'tools', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-alpha', 'c-beta', 'c-gamma'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'tokens', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-beta', 'c-alpha', 'c-gamma'])
    expect(
      sortEvalCompareTreeCases(
        model.rows,
        { key: 'cost', direction: 'desc' },
        model
      ).map(r => r.caseID)
    ).toEqual(['c-beta', 'c-alpha', 'c-gamma'])

    const eurCand: EvalRunDetail = {
      ...cand,
      id: 'run-eur',
      costCurrency: 'EUR',
      cases: cand.cases.map(c => ({
        ...c,
        results: c.results.map(r => ({ ...r, costCurrency: 'EUR' })),
      })),
    }
    const mixedModel = buildEvalComparison(base, [eurCand])
    const mixedRows = buildEvalCompareTreeRows(
      mixedModel,
      mixedModel.rows,
      new Set(),
      new Set(),
      new Map()
    )
    expect(mixedRows.find(r => r.id === 'case:c-alpha')?.costCell).toEqual({
      text: '',
      hasError: false,
      subtle: false,
    })
  })

  it('preserves run colours on Compare caseStepSegments and combines multi-trial errorTicks cleanly', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      cases: [
        makeCase({
          id: 'c-1',
          sourceCaseID: 'case-ticks',
          results: [
            makeResult({
              id: 'b-r1',
              repeatIndex: 0,
              turnCount: 2,
              stepCount: 2,
              turnMask: 'tt',
              hasError: false,
              hasToolError: false,
              steps: [],
            }),
            makeResult({
              id: 'b-r2',
              repeatIndex: 1,
              turnCount: 6,
              stepCount: 6,
              turnMask: 'tEtEta',
              hasError: false,
              hasToolError: false,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const cand = makeRun({
      id: 'run-cand',
      name: 'cand',
      cases: [
        makeCase({
          id: 'c-2',
          sourceCaseID: 'case-ticks',
          results: [
            makeResult({
              id: 'c-r1',
              turnCount: 4,
              stepCount: 4,
              turnMask: 'ttta',
              hasError: false,
              hasToolError: false,
              steps: [],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(base, [cand])
    const baseEntry = model.rows[0]!.entriesByRunID.get('run-base')!
    expect(baseEntry.stepCount).toBe(8)

    const rows = buildEvalCompareTreeRows(
      model,
      model.rows,
      new Set(),
      new Set(),
      new Map([
        ['run-base', '#68a5d5'],
        ['run-cand', '#caace5'],
      ])
    )
    const caseRow = rows.find(r => r.id === 'case:c-1')!
    expect(caseRow.stepsBar?.hasError).toBe(true)
    expect(caseRow.stepsBar?.segments).toEqual([
      {
        id: 'run-base',
        stepCount: 8,
        color: '#68a5d5',
        hasError: true,
        errorTicks: [
          {
            offsetPercent: (3 / 8) * 100,
            widthPercent: (1 / 8) * 100,
            dimmed: false,
            turnIndex: 1,
            resultID: 'b-r2',
          },
          {
            offsetPercent: (5 / 8) * 100,
            widthPercent: (1 / 8) * 100,
            dimmed: false,
            turnIndex: 3,
            resultID: 'b-r2',
          },
        ],
        tooltip: 'base · 8 steps (error)',
      },
      {
        id: 'run-cand',
        stepCount: 4,
        color: '#caace5',
        hasError: false,
        errorTicks: [],
        tooltip: 'cand · 4 steps',
      },
    ])
  })

  it('resolveCompareTargetRunID falls back to the first present target run when targetRuns[0] lacks the case', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      cases: [
        makeCase({
          id: 'b-shared',
          sourceCaseID: 'shared',
          results: [makeResult({ id: 'r-b-shared' })],
        }),
      ],
    })
    const t1 = makeRun({
      id: 'run-t1',
      name: 't1',
      cases: [
        makeCase({
          id: 't1-shared',
          sourceCaseID: 'shared',
          results: [makeResult({ id: 'r-t1-shared' })],
        }),
      ],
    })
    const t2 = makeRun({
      id: 'run-t2',
      name: 't2',
      cases: [
        makeCase({
          id: 't2-shared',
          sourceCaseID: 'shared',
          results: [makeResult({ id: 'r-t2-shared' })],
        }),
        makeCase({
          id: 't2-only',
          sourceCaseID: 't2-only-src',
          results: [makeResult({ id: 'r-t2-only' })],
        }),
      ],
    })

    const model = buildEvalComparison(base, [t1, t2])
    expect(resolveCompareTargetRunID(model, 'case:t2-only')).toBe('run-t2')
    expect(resolveCompareTargetRunID(model, 'case:b-shared')).toBe('run-t1')
  })

  it('pins base run first and sorts sibling target runs and trials by the active column', () => {
    const base = makeRun({
      id: 'run-base',
      name: 'base',
      cases: [
        makeCase({
          id: 'c-base',
          sourceCaseID: 'shared-sort',
          results: [
            makeResult({
              id: 'b-r1',
              repeatIndex: 0,
              duration: 5_000_000_000n,
              cost: 0.1,
              costCurrency: 'USD',
              totalTokens: 100n,
              toolCallCount: 1,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const targetSlow = makeRun({
      id: 'run-z',
      name: 'z-run',
      cases: [
        makeCase({
          id: 'c-z',
          sourceCaseID: 'shared-sort',
          results: [
            makeResult({
              id: 'z-r1',
              repeatIndex: 0,
              duration: 10_000_000_000n,
              cost: 0.2,
              costCurrency: 'USD',
              totalTokens: 300n,
              toolCallCount: 2,
              steps: [],
            }),
            makeResult({
              id: 'z-r2',
              repeatIndex: 1,
              duration: 40_000_000_000n,
              cost: 0.5,
              costCurrency: 'USD',
              totalTokens: 800n,
              toolCallCount: 4,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const targetMissing = makeRun({
      id: 'run-a',
      name: 'a-run',
      cases: [
        makeCase({
          id: 'c-a',
          sourceCaseID: 'shared-sort',
          results: [
            makeResult({
              id: 'a-r1',
              repeatIndex: 0,
              duration: null,
              cost: null,
              costCurrency: 'USD',
              totalTokens: null,
              toolCallCount: 0,
              steps: [],
            }),
          ],
        }),
      ],
    })
    const targetFast = makeRun({
      id: 'run-m',
      name: 'm-run',
      cases: [
        makeCase({
          id: 'c-m',
          sourceCaseID: 'shared-sort',
          results: [
            makeResult({
              id: 'm-r1',
              repeatIndex: 0,
              duration: 15_000_000_000n,
              cost: 0.15,
              costCurrency: 'USD',
              totalTokens: 200n,
              toolCallCount: 1,
              steps: [],
            }),
          ],
        }),
      ],
    })

    const model = buildEvalComparison(base, [
      targetFast,
      targetMissing,
      targetSlow,
    ])
    const row = model.rows[0]!
    const displayNames = new Map([
      ['run-base', 'base'],
      ['run-z', 'z-run'],
      ['run-a', 'a-run'],
      ['run-m', 'm-run'],
    ])
    const present = model.runs

    // Duration desc pins base first, orders slow before fast, nulls last.
    expect(
      sortCompareCaseSiblingRuns(
        present,
        row,
        { key: 'duration', direction: 'desc' },
        model,
        displayNames
      ).map(r => r.id)
    ).toEqual(['run-base', 'run-z', 'run-m', 'run-a'])

    // Name asc pins base first, orders targets alphabetically.
    expect(
      sortCompareCaseSiblingRuns(
        present,
        row,
        { key: 'name', direction: 'asc' },
        model,
        displayNames
      ).map(r => r.id)
    ).toEqual(['run-base', 'run-a', 'run-m', 'run-z'])

    // Expanded Compare run sorts sibling trials by duration desc while preserving Trial N labels.
    const rows = buildEvalCompareTreeRows(
      model,
      [row],
      new Set(),
      new Set([`run:${row.caseID}:run-z`]),
      new Map(),
      '',
      new Set(),
      { key: 'duration', direction: 'desc' }
    )
    const trialLabels = rows
      .filter(r => r.kind === 'repeat' && r.runID === 'run-z')
      .map(r => r.label)
    expect(trialLabels).toEqual(['Trial 2', 'Trial 1'])
  })
})
