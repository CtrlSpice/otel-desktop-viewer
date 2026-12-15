// @vitest-environment jsdom
import { tick } from 'svelte'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/svelte'
import EvalRunTree from './EvalRunTree.svelte'
import { evalRepeatRowID, evalStepRowID } from './eval-tree'
import { resetEvalCollapseStoreForTests } from './eval-collapse-store'
import { clearEvalTelemetryCache } from './eval-telemetry-links'
import { renderWithContexts } from '@/test/render-helpers'
import type {
  EvalCase,
  EvalGrade,
  EvalResult,
  EvalRunDetail,
  EvalStep,
} from '@/types/eval-types'

function makeStep(overrides: Partial<EvalStep> & { id: string }): EvalStep {
  return {
    sourceStepID: null,
    ordinal: 0,
    kind: 'model',
    name: 'gpt-5',
    status: 'ok',
    parentStepID: null,
    turnStepID: null,
    depth: 0,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 100_000_000n,
    inputTokens: null,
    outputTokens: null,
    totalTokens: null,
    cost: null,
    costCurrency: null,
    input: null,
    output: null,
    inputPreview: null,
    hasError: false,
    errorMessage: null,
    errorPatternKey: null,
    traceId: null,
    spanId: null,
    extras: null,
    ...overrides,
  }
}

function makeResult(
  overrides: Partial<EvalResult> & { id: string }
): EvalResult {
  return {
    caseID: 'c-1',
    sourceResultID: null,
    ordinal: 0,
    repeatIndex: 0,
    status: 'passed',
    output: null,
    hasError: false,
    errorMessage: null,
    observedTimestamp: null,
    startTime: null,
    endTime: null,
    duration: 500_000_000n,
    inputTokens: null,
    outputTokens: null,
    totalTokens: 100n,
    cost: 0.01,
    costCurrency: 'USD',
    stepCount: overrides.steps?.length ?? 0,
    turnCount: overrides.steps?.length ?? 0,
    turnMask: '',
    toolCallCount: 0,
    hasToolError: false,
    traceId: null,
    spanId: null,
    steps: [],
    grades: [],
    extras: null,
    ...overrides,
  }
}

function makeGrade(overrides: Partial<EvalGrade> & { id: string }): EvalGrade {
  return {
    sourceGradeID: null,
    name: 'reward',
    rawName: 'reward',
    grader: 'verifier',
    score: 1,
    passed: true,
    explanation: null,
    traceId: null,
    spanId: null,
    observedTimestamp: null,
    extras: null,
    ...overrides,
  }
}

function makeCase(overrides: Partial<EvalCase> & { id: string }): EvalCase {
  return {
    id: overrides.id,
    sourceCaseID: overrides.sourceCaseID ?? overrides.id,
    ordinal: overrides.ordinal ?? 0,
    name: overrides.name ?? overrides.id,
    input: overrides.input ?? null,
    target: overrides.target ?? null,
    hasError: overrides.hasError ?? false,
    toolCallCount: overrides.toolCallCount ?? 0,
    hasToolError: overrides.hasToolError ?? false,
    results: overrides.results ?? [],
    metadata: overrides.metadata ?? null,
    localTags: overrides.localTags ?? [],
    localNote: overrides.localNote ?? null,
  }
}

function makeRun(cases: EvalCase[]): EvalRunDetail {
  return {
    id: 'run-solo',
    dataset: 'bench',
    name: 'solo-run',
    source: 'harbor',
    sourceEvalID: null,
    model: 'gpt-5',
    agent: 'codex',
    promptVariant: null,
    observedTimestamp: 1_700_000_000_000_000_000n,
    startTime: 1_700_000_000_000_000_000n,
    endTime: 1_700_000_010_000_000_000n,
    duration: 10_000_000_000n,
    inputTokens: 1_000n,
    outputTokens: 500n,
    totalTokens: 1_500n,
    cost: 0.05,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: cases.length,
    resultCount: cases.reduce((acc, c) => acc + c.results.length, 0),
    repeatCount: Math.max(1, ...cases.map(c => c.results.length)),
    passedCount: 0,
    failedCount: cases.length,
    hasPassRule: true,
    hasError: true,
    toolCallCount: 1,
    hasToolError: true,
    primaryMetric: { name: 'reward', meanScore: 0 },
    traceId: null,
    spanId: null,
    config: null,
    graders: ['reward'],
    comparableRunIDs: [],
    cases,
    metadata: null,
    localTags: [],
    localNote: null,
  }
}

describe('EvalRunTree polish and error tick jumps', () => {
  beforeEach(() => {
    resetEvalCollapseStoreForTests()
    clearEvalTelemetryCache()
  })

  it('colours only failed leaf step dots red, centres and focuses jumped rows, and jumps from hydrated and unhydrated error ticks', async () => {
    const parentTurn = makeStep({
      id: 'st-parent',
      ordinal: 0,
      kind: 'model',
      name: 'subagent',
      hasError: true,
      errorMessage: 'subagent failed',
    })
    const cleanLeaf = makeStep({
      id: 'st-clean',
      ordinal: 1,
      parentStepID: 'st-parent',
      kind: 'model',
      name: 'gpt-5',
    })
    const failLeaf = makeStep({
      id: 'st-fail',
      ordinal: 2,
      parentStepID: 'st-parent',
      kind: 'model',
      name: 'gpt-5',
    })
    const failTool = makeStep({
      id: 'st-fail-tool',
      ordinal: 3,
      turnStepID: 'st-fail',
      kind: 'tool',
      name: 'bash',
      hasError: true,
      errorMessage: 'exit 2',
    })

    const run = makeRun([
      makeCase({
        id: 'c-hyd',
        name: 'hydrated-multi-trial',
        hasError: true,
        results: [
          makeResult({
            id: 'r-1',
            ordinal: 0,
            repeatIndex: 0,
            stepCount: 1,
            turnCount: 1,
            turnMask: 't',
            steps: [makeStep({ id: 'r1-s0', ordinal: 0 })],
            grades: [makeGrade({ id: 'g-1', score: 1, passed: true })],
          }),
          makeResult({
            id: 'r-2',
            ordinal: 1,
            repeatIndex: 1,
            status: 'failed',
            hasError: true,
            stepCount: 4,
            turnCount: 3,
            turnMask: 'EtE',
            steps: [parentTurn, cleanLeaf, failLeaf, failTool],
            grades: [makeGrade({ id: 'g-2', score: 0, passed: false })],
          }),
        ],
      }),
      makeCase({
        id: 'c-unhyd',
        name: 'unhydrated-multi-trial',
        hasError: true,
        results: [
          makeResult({
            id: 'ru-1',
            ordinal: 0,
            repeatIndex: 0,
            stepCount: 1,
            turnCount: 1,
            turnMask: 't',
            steps: [],
            grades: [makeGrade({ id: 'gu-1', score: 1, passed: true })],
          }),
          makeResult({
            id: 'ru-2',
            ordinal: 1,
            repeatIndex: 1,
            status: 'failed',
            hasError: true,
            stepCount: 2,
            turnCount: 2,
            turnMask: 'tE',
            steps: [],
            grades: [makeGrade({ id: 'gu-2', score: 0, passed: false })],
          }),
        ],
      }),
    ])

    const onFocusFailedStep = vi.fn()
    const onRequestCaseSteps = vi.fn()
    const scrollSpy = vi.fn()
    const origScrollIntoView = HTMLElement.prototype.scrollIntoView
    HTMLElement.prototype.scrollIntoView = scrollSpy

    try {
      const view = renderWithContexts(EvalRunTree, {
        run,
        runColor: '#68a5d5',
        onFocusFailedStep,
        onRequestCaseSteps,
      })

      const grid = screen.getByRole('treegrid', { name: 'solo-run test cases' })
      // Never render nested <button> inside error tick overlays.
      expect(
        grid.querySelectorAll('.eval-steps-bar__ticks button')
      ).toHaveLength(0)

      // Click second error tick (turnIndex 2 -> st-fail) on hydrated multi-trial case bar.
      const hydCaseRow = grid.querySelector<HTMLElement>(
        'tr[data-eval-row-id="case:c-hyd"]'
      )!
      const hydTicks = hydCaseRow.querySelectorAll<HTMLElement>(
        '.eval-steps-bar__tick[data-error-tick-index]'
      )
      expect(hydTicks.length).toBeGreaterThanOrEqual(2)
      await fireEvent.click(hydTicks[1]!)
      await tick()

      const failStepRowID = evalStepRowID(
        evalRepeatRowID('c-hyd', 'r-2'),
        'st-fail'
      )
      const failStepRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-row-id="${failStepRowID}"]`
      )!
      expect(failStepRow).not.toBeNull()
      expect(failStepRow).toHaveAttribute('aria-selected', 'true')
      expect(document.activeElement).toBe(failStepRow)
      expect(scrollSpy).toHaveBeenCalledWith({
        block: 'center',
        inline: 'nearest',
      })
      expect(onFocusFailedStep).toHaveBeenCalledWith({
        runID: 'run-solo',
        caseID: 'c-hyd',
        resultID: 'r-2',
        stepID: 'st-fail-tool',
      })

      // Parent hub and clean leaf keep run colour; failed leaf turns var(--color-error).
      const parentStepRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-row-id="${evalStepRowID(evalRepeatRowID('c-hyd', 'r-2'), 'st-parent')}"]`
      )!
      const cleanStepRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-row-id="${evalStepRowID(evalRepeatRowID('c-hyd', 'r-2'), 'st-clean')}"]`
      )!
      expect(
        hydCaseRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('#68a5d5')
      expect(
        parentStepRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('#68a5d5')
      expect(
        cleanStepRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('#68a5d5')
      expect(
        failStepRow.querySelector('.gutter')?.getAttribute('style')
      ).toContain('var(--color-error)')

      // Clicking an unhydrated error tick on c-unhyd requests hydration and completes jump once steps arrive.
      onFocusFailedStep.mockClear()
      onRequestCaseSteps.mockClear()
      const unhydCaseRow = grid.querySelector<HTMLElement>(
        'tr[data-eval-row-id="case:c-unhyd"]'
      )!
      const unhydTick = unhydCaseRow.querySelector<HTMLElement>(
        '.eval-steps-bar__tick[data-error-tick-index]'
      )!
      await fireEvent.click(unhydTick)
      expect(onRequestCaseSteps).toHaveBeenCalledWith('run-solo', 'c-unhyd')

      const hydratedRun: EvalRunDetail = {
        ...run,
        cases: run.cases.map(c =>
          c.id === 'c-unhyd'
            ? {
                ...c,
                results: c.results.map(r =>
                  r.id === 'ru-2'
                    ? {
                        ...r,
                        steps: [
                          makeStep({
                            id: 'ru2-t0',
                            ordinal: 0,
                          }),
                          makeStep({
                            id: 'ru2-t1',
                            ordinal: 1,
                          }),
                          makeStep({
                            id: 'ru2-t1-tool',
                            ordinal: 2,
                            turnStepID: 'ru2-t1',
                            kind: 'tool',
                            name: 'curl',
                            hasError: true,
                            errorMessage: 'timeout',
                          }),
                        ],
                      }
                    : r
                ),
              }
            : c
        ),
      }
      await view.rerender({
        component: EvalRunTree,
        componentProps: {
          run: hydratedRun,
          runColor: '#68a5d5',
          onFocusFailedStep,
          onRequestCaseSteps,
        },
      })
      await tick()

      const unhydFailRow = grid.querySelector<HTMLElement>(
        `tr[data-eval-row-id="${evalStepRowID(evalRepeatRowID('c-unhyd', 'ru-2'), 'ru2-t1')}"]`
      )!
      expect(unhydFailRow).not.toBeNull()
      expect(unhydFailRow).toHaveAttribute('aria-selected', 'true')
      expect(onFocusFailedStep).toHaveBeenCalledWith({
        runID: 'run-solo',
        caseID: 'c-unhyd',
        resultID: 'ru-2',
        stepID: 'ru2-t1-tool',
      })

      view.unmount()
    } finally {
      HTMLElement.prototype.scrollIntoView = origScrollIntoView
    }
  })
})
