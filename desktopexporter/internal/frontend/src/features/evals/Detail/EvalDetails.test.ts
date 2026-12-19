// @vitest-environment jsdom
import { tick } from 'svelte'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import { foldedRanges } from '@codemirror/language'
import EvalDetails from './EvalDetails.svelte'
import EvalStepsBubble, {
  type EvalStepsBubbleGroup,
} from './EvalStepsBubble.svelte'
import { jsonEditorView } from '@/test/json-editor-helpers'
import StepsBarcode from '../StepsBarcode.svelte'
import StepTraceLink from '../StepTraceLink.svelte'
import { evalRunDisplayName, evalRunModelQualifier } from '../eval-format'
import { isEvalStepFailed, toolStepPreviewDescription } from '../eval-steps'
import { clearEvalTelemetryCache } from '../eval-telemetry-links'
import {
  areAttributeValuesEqual,
  atomicTraceRef,
  buildEvalDetailGraders,
  buildEvalStoredMetadataAttributes,
  resolveEvalSelection,
  resolveEvalSelectionTraceRef,
  serializeEvalSelectionJSON,
} from './eval-details'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'
import type { LogSummary, SpanTiming, TraceSummary } from '@/types/api-types'
import type {
  EvalRunDetail,
  EvalStep,
  EvalStepDetail,
} from '@/types/eval-types'

const {
  copyText,
  getTraceSummary,
  getSpanTimings,
  getTraceLogSummaries,
  getSpanLogs,
} = vi.hoisted(() => ({
  copyText: vi.fn(),
  getTraceSummary: vi.fn(),
  getSpanTimings: vi.fn(),
  getTraceLogSummaries: vi.fn(),
  getSpanLogs: vi.fn(),
}))

vi.mock('@/utils/clipboard', () => ({
  copyText,
}))

vi.mock('@/services/telemetry-service', async importOriginal => {
  const actual =
    await importOriginal<typeof import('@/services/telemetry-service')>()
  return {
    ...actual,
    telemetryAPI: {
      ...actual.telemetryAPI,
      getTraceSummary,
      getSpanTimings,
      getTraceLogSummaries,
      getSpanLogs,
    },
  }
})

const defaultTraceSummary: TraceSummary = {
  traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  hasRootSpan: true,
  rootSpan: { name: 'POST /checkout', serviceName: 'checkout-api' },
  startTime: 1_700_000_000_000_000_000n,
  durationNs: 250_000_000n,
  spanCount: 4,
  errorCount: 0,
}

const defaultSpanTiming: SpanTiming = {
  traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
  spanId: '1111111111111111',
  name: 'tool.kubectl_logs',
  serviceName: 'checkout-api',
  startTime: 1_700_000_000_000_000_000n,
  endTime: 1_700_000_000_120_000_000n,
  statusCodeValue: 1,
}

function makeDetailRun(): EvalRunDetail {
  return {
    id: 'run-1',
    dataset: 'orca-bench-rca',
    name: 'gpt-5 + desktop-viewer',
    source: 'harbor',
    sourceEvalID: 'hb-1',
    model: 'gpt-5',
    agent: 'codex-cli',
    promptVariant: null,
    observedTimestamp: 1_700_000_200_000_000_000n,
    startTime: 1_700_000_100_000_000_000n,
    endTime: 1_700_000_298_000_000_000n,
    duration: 198_000_000_000n,
    inputTokens: 80_000n,
    outputTokens: 27_900n,
    totalTokens: 107_900n,
    cost: 0.58,
    costCurrency: 'USD',
    summaryGrades: [],
    caseCount: 2,
    resultCount: 2,
    repeatCount: null,
    passedCount: 1,
    failedCount: 0,
    hasPassRule: true,
    hasError: false,
    toolCallCount: 3,
    hasToolError: true,
    primaryMetric: { name: 'reward', meanScore: 0.75 },
    traceId: null,
    spanId: null,
    config: null,
    metadata: null,
    graders: ['reward', 'evidence'],
    comparableRunIDs: [],
    cases: [
      {
        id: 'case-1',
        sourceCaseID: 'checkout-500',
        ordinal: 0,
        name: 'checkout-500-spike',
        input: { kind: 'string', value: 'Investigate checkout 500s' },
        target: {
          kind: 'string',
          value: 'checkout-api connection pool exhaustion',
        },
        metadata: null,
        hasError: false,
        toolCallCount: 2,
        hasToolError: false,
        results: [
          {
            id: 'res-1',
            caseID: 'case-1',
            sourceResultID: null,
            repeatIndex: null,
            ordinal: 0,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: {
              kind: 'string',
              value: '{"cause":"pool_exhaustion","service":"checkout-api"}',
            },
            observedTimestamp: 1_700_000_110_000_000_000n,
            startTime: null,
            endTime: null,
            duration: 48_000_000_000n,
            inputTokens: 16_000n,
            outputTokens: 5_400n,
            totalTokens: 21_400n,
            cost: 0.12,
            costCurrency: 'USD',
            traceId: null,
            spanId: null,
            extras: null,
            toolCallCount: 2,
            hasToolError: false,
            grades: [
              {
                id: 'g-1',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: true,
                score: 1,
                explanation: 'Correctly diagnosed connection pool exhaustion.',
                traceId: null,
                spanId: null,
                observedTimestamp: null,
                extras: null,
              },
              {
                id: 'g-2',
                sourceGradeID: null,
                name: 'evidence',
                rawName: null,
                grader: null,
                passed: null,
                score: 0.5,
                explanation: 'Cited partial trace spans.',
                traceId: null,
                spanId: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [
              {
                id: 'st-model',
                sourceStepID: null,
                ordinal: 0,
                kind: 'model',
                name: 'gpt-5',
                status: 'ok',
                errorMessage: null,
                hasError: false,
                input: { kind: 'string', value: 'Inspect checkout traces' },
                output: { kind: 'string', value: 'Calling search_traces' },
                observedTimestamp: null,
                startTime: null,
                endTime: null,
                duration: 14_000_000_000n,
                inputTokens: 5_000n,
                outputTokens: 1_800n,
                totalTokens: 6_800n,
                cost: 0.04,
                costCurrency: 'USD',
                traceId: null,
                spanId: null,
                extras: null,
              },
              {
                id: 'st-tool',
                sourceStepID: null,
                ordinal: 1,
                kind: 'tool',
                name: 'kubectl_logs',
                status: 'error',
                errorMessage: 'pod log stream timed out',
                hasError: true,
                input: {
                  kind: 'map',
                  value: [
                    {
                      key: 'pod',
                      value: { kind: 'string', value: 'checkout-7d9b' },
                    },
                  ],
                },
                output: { kind: 'string', value: 'exit code 1' },
                observedTimestamp: null,
                startTime: null,
                endTime: null,
                duration: 3_000_000_000n,
                inputTokens: null,
                outputTokens: null,
                totalTokens: null,
                cost: null,
                costCurrency: null,
                traceId: null,
                spanId: null,
                extras: null,
              },
            ],
          },
        ],
      },
      {
        id: 'case-2',
        sourceCaseID: 'dns-timeout',
        ordinal: 1,
        name: 'coredns-upstream-drop',
        input: { kind: 'string', value: 'Investigate CoreDNS' },
        target: null,
        metadata: null,
        hasError: false,
        toolCallCount: 1,
        hasToolError: false,
        results: [
          {
            id: 'res-2',
            caseID: 'case-2',
            sourceResultID: null,
            repeatIndex: null,
            ordinal: 0,
            status: 'completed',
            errorMessage: null,
            hasError: false,
            output: { kind: 'string', value: 'Upstream DNS packet loss' },
            observedTimestamp: null,
            startTime: null,
            endTime: null,
            duration: 10_000_000_000n,
            inputTokens: 4_000n,
            outputTokens: 1_000n,
            totalTokens: 5_000n,
            cost: 0.03,
            costCurrency: 'USD',
            traceId: null,
            spanId: null,
            extras: null,
            toolCallCount: 1,
            hasToolError: false,
            grades: [
              {
                id: 'g-3',
                sourceGradeID: null,
                name: 'reward',
                rawName: null,
                grader: null,
                passed: null,
                score: 0.5,
                explanation: null,
                traceId: null,
                spanId: null,
                observedTimestamp: null,
                extras: null,
              },
            ],
            steps: [],
          },
        ],
      },
    ],
  }
}

beforeEach(() => {
  clearEvalTelemetryCache()
  copyText.mockReset()
  copyText.mockResolvedValue(undefined)
  getTraceSummary.mockReset().mockResolvedValue(defaultTraceSummary)
  getSpanTimings.mockReset().mockResolvedValue([defaultSpanTiming])
  getTraceLogSummaries.mockReset().mockResolvedValue([])
  getSpanLogs.mockReset().mockResolvedValue([])
})

describe('eval-details pure helpers', () => {
  it('resolves case, repeat, and step selections and marks warning dot when passed is null on a pass/fail grader', () => {
    const run = makeDetailRun()

    const case2Sel = resolveEvalSelection(run, 'case:case-2')
    expect(case2Sel?.kind).toBe('case')
    if (case2Sel?.kind !== 'case') throw new Error('expected case selection')
    const graders = buildEvalDetailGraders(case2Sel)
    expect(graders).toHaveLength(1)
    expect(graders[0]).toMatchObject({
      name: 'reward',
      dot: 'warn',
      scoreText: '0.50',
      verdictText: '',
    })

    const stepSel = resolveEvalSelection(run, 'case:case-1:step:st-model')
    expect(stepSel?.kind).toBe('step')
    if (!stepSel) throw new Error('expected step selection')
    // Stored metadata/extras only: returns [] when case.metadata and step.extras are null.
    expect(buildEvalStoredMetadataAttributes(stepSel)).toEqual([])

    const case1Sel = resolveEvalSelection(run, 'case:case-1')
    expect(case1Sel?.kind).toBe('case')
    if (!case1Sel) throw new Error('expected case selection')
    expect(buildEvalStoredMetadataAttributes(case1Sel)).toEqual([])

    const withMetaRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...run.cases[0]!,
          metadata: {
            kind: 'map',
            value: [
              {
                key: 'service',
                value: { kind: 'string', value: 'checkout-api' },
              },
              { key: 'region', value: { kind: 'string', value: 'west' } },
              { key: 'ignored_empty', value: { kind: 'empty', value: null } },
            ],
          },
          results: [
            {
              ...run.cases[0]!.results[0]!,
              extras: {
                kind: 'map',
                value: [
                  { key: 'region', value: { kind: 'string', value: 'east' } },
                  {
                    key: 'sandbox',
                    value: { kind: 'string', value: 'harbor-k8s' },
                  },
                ],
              },
              steps: run.cases[0]!.results[0]!.steps.map((st, idx) =>
                idx === 0
                  ? {
                      ...st,
                      extras: {
                        kind: 'map',
                        value: [
                          {
                            key: 'region',
                            value: { kind: 'string', value: 'step-zone' },
                          },
                          {
                            key: 'provider',
                            value: { kind: 'string', value: 'openai' },
                          },
                        ],
                      },
                    }
                  : st
              ),
            },
          ],
        },
        run.cases[1]!,
      ],
    }

    const metaCaseSel = resolveEvalSelection(withMetaRun, 'case:case-1')!
    expect(buildEvalStoredMetadataAttributes(metaCaseSel)).toEqual([
      {
        id: 'case:meta:0:service',
        key: 'service',
        value: { kind: 'string', value: 'checkout-api' },
      },
      {
        id: 'case:meta:1:region',
        key: 'region',
        value: { kind: 'string', value: 'west' },
      },
      {
        id: 'result:res-1:extras:0:region',
        key: 'region',
        value: { kind: 'string', value: 'east' },
        origin: 'extras',
      },
      {
        id: 'result:res-1:extras:1:sandbox',
        key: 'sandbox',
        value: { kind: 'string', value: 'harbor-k8s' },
        origin: undefined,
      },
    ])

    const metaStepSel = resolveEvalSelection(
      withMetaRun,
      'case:case-1:step:st-model'
    )!
    expect(buildEvalStoredMetadataAttributes(metaStepSel)).toEqual([
      {
        id: 'case:meta:0:service',
        key: 'service',
        value: { kind: 'string', value: 'checkout-api' },
      },
      {
        id: 'case:meta:1:region',
        key: 'region',
        value: { kind: 'string', value: 'west' },
      },
      {
        id: 'step:extras:0:region',
        key: 'region',
        value: { kind: 'string', value: 'step-zone' },
        origin: 'step',
      },
      {
        id: 'step:extras:1:provider',
        key: 'provider',
        value: { kind: 'string', value: 'openai' },
        origin: undefined,
      },
    ])

    expect(
      areAttributeValuesEqual(
        { kind: 'int64', value: 42n },
        { kind: 'int64', value: 42n }
      )
    ).toBe(true)
    expect(
      areAttributeValuesEqual(
        { kind: 'double', value: 1.5 },
        { kind: 'int64', value: 1n }
      )
    ).toBe(false)
  })

  it('collapses identical multi-repeat extras, keeps differing repeat qualifiers, and skips (Fail) on score-only errored cases', () => {
    const base = makeDetailRun()
    const harborRun: EvalRunDetail = {
      ...base,
      name: '2026-05-05__04-10-26',
      model: 'anthropic-claude-4.6-sonnet',
      hasPassRule: false,
      graders: ['rca_accuracy'],
      primaryMetric: { name: 'rca_accuracy', meanScore: 1 },
      cases: [
        {
          ...base.cases[0],
          metadata: { kind: 'string', value: 'case-primitive-meta' },
          hasError: true,
          results: [
            {
              ...base.cases[0].results[0],
              id: 'rep-1',
              repeatIndex: 0,
              status: 'error',
              errorMessage: 'AgentTimeoutError',
              hasError: true,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'cluster',
                    value: { kind: 'string', value: 'prod-1' },
                  },
                  {
                    key: 'worker',
                    value: { kind: 'string', value: 'node-a' },
                  },
                ],
              },
              grades: [
                {
                  ...base.cases[0].results[0].grades[0],
                  name: 'rca_accuracy',
                  score: 1,
                  passed: null,
                  explanation: 'Identified root cause prior to timeout.',
                },
              ],
            },
            {
              ...base.cases[0].results[0],
              id: 'rep-2',
              repeatIndex: 1,
              status: 'completed',
              errorMessage: null,
              hasError: false,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'cluster',
                    value: { kind: 'string', value: 'prod-1' },
                  },
                  {
                    key: 'worker',
                    value: { kind: 'string', value: 'node-b' },
                  },
                ],
              },
            },
          ],
        },
      ],
    }

    const sel = resolveEvalSelection(harborRun, 'case:case-1')
    expect(sel?.kind).toBe('case')
    if (sel?.kind !== 'case') throw new Error('expected case selection')

    // Multi-trial case selection omits result.extras and concatenated explanations while retaining case.metadata.
    expect(buildEvalStoredMetadataAttributes(sel)).toEqual([
      {
        id: 'case:metadata',
        key: 'metadata',
        value: { kind: 'string', value: 'case-primitive-meta' },
      },
    ])

    const graders = buildEvalDetailGraders(sel)
    expect(graders).toHaveLength(1)
    expect(graders[0]).toMatchObject({
      name: 'rca_accuracy',
      dot: 'none',
      scoreText: '1.00',
      verdictText: '',
      explanation: null,
    })

    // Trial selection retains case.metadata alongside that trial's result.extras.
    const repSel = resolveEvalSelection(harborRun, 'case:case-1:rep:rep-1')
    expect(repSel?.kind).toBe('repeat')
    if (repSel?.kind !== 'repeat') throw new Error('expected repeat selection')
    expect(buildEvalStoredMetadataAttributes(repSel)).toEqual([
      {
        id: 'case:metadata',
        key: 'metadata',
        value: { kind: 'string', value: 'case-primitive-meta' },
      },
      {
        id: 'repeat:rep-1:extras:0:cluster',
        key: 'cluster',
        value: { kind: 'string', value: 'prod-1' },
        origin: undefined,
      },
      {
        id: 'repeat:rep-1:extras:1:worker',
        key: 'worker',
        value: { kind: 'string', value: 'node-a' },
        origin: undefined,
      },
    ])
  })

  it('extracts atomic (traceId, spanId) pairs without orphan spans or cross-owner mixing across case, repeat, loop, and step selections', () => {
    expect(atomicTraceRef(null)).toBeNull()
    expect(atomicTraceRef({ traceId: null, spanId: 'orphan-span' })).toBeNull()
    expect(atomicTraceRef({ traceId: '   ', spanId: 'orphan-span' })).toBeNull()
    expect(
      atomicTraceRef({ traceId: 'trace-a', spanId: '  span-a  ' })
    ).toEqual({
      traceId: 'trace-a',
      spanId: 'span-a',
    })

    const base = makeDetailRun()
    const traceRun: EvalRunDetail = {
      ...base,
      traceId: 'run-trace',
      spanId: 'run-span',
      cases: [
        {
          ...base.cases[0]!,
          results: [
            {
              ...base.cases[0]!.results[0]!,
              traceId: 'res-trace',
              spanId: null,
              steps: [
                {
                  ...base.cases[0]!.results[0]!.steps[0]!,
                  id: 'step-orphan-span',
                  traceId: null,
                  spanId: 'orphan-step-span',
                },
                {
                  ...base.cases[0]!.results[0]!.steps[1]!,
                  id: 'step-own-pair',
                  traceId: 'step-trace',
                  spanId: 'step-span',
                },
              ],
            },
          ],
        },
        {
          ...base.cases[1]!,
          results: [
            {
              ...base.cases[1]!.results[0]!,
              id: 'rep-1',
              repeatIndex: 0,
              traceId: 'rep-1-trace',
              spanId: 'rep-1-span',
            },
            {
              ...base.cases[1]!.results[0]!,
              id: 'rep-2',
              repeatIndex: 1,
              traceId: null,
              spanId: null,
            },
          ],
        },
      ],
    }

    // Step with orphan spanId falls back atomically to result (res-trace, null), never mixing res-trace with orphan-step-span.
    const orphanStepSel = resolveEvalSelection(
      traceRun,
      'case:case-1:step:step-orphan-span'
    )!
    expect(resolveEvalSelectionTraceRef(orphanStepSel)).toEqual({
      traceId: 'res-trace',
      spanId: null,
    })

    // Step with its own traceId pairs with its own spanId.
    const ownStepSel = resolveEvalSelection(
      traceRun,
      'case:case-1:step:step-own-pair'
    )!
    expect(resolveEvalSelectionTraceRef(ownStepSel)).toEqual({
      traceId: 'step-trace',
      spanId: 'step-span',
    })

    // Multi-repeat case with result trace omits misleading top-level trace; multi-repeat without result trace uses run pair.
    const multiRepeatWithResultTrace = resolveEvalSelection(
      traceRun,
      'case:case-2'
    )!
    expect(resolveEvalSelectionTraceRef(multiRepeatWithResultTrace)).toBeNull()

    const multiRepeatWithoutResultTrace: EvalRunDetail = {
      ...traceRun,
      cases: [
        traceRun.cases[0]!,
        {
          ...traceRun.cases[1]!,
          results: traceRun.cases[1]!.results.map(r => ({
            ...r,
            traceId: null,
            spanId: 'orphan-res-span',
          })),
        },
      ],
    }
    expect(
      resolveEvalSelectionTraceRef(
        resolveEvalSelection(multiRepeatWithoutResultTrace, 'case:case-2')!
      )
    ).toEqual({ traceId: 'run-trace', spanId: 'run-span' })
  })
})

function buildSingleRunStepsGroups(
  run: EvalRunDetail,
  color = '#68a5d5',
  repeatResultID?: string | null
): EvalStepsBubbleGroup[] {
  const tc = run.cases[0]!
  const hasRepeats = tc.results.length > 1
  const out: EvalStepsBubbleGroup[] = []
  for (let idx = 0; idx < tc.results.length; idx++) {
    const res = tc.results[idx]!
    if (repeatResultID && res.id !== repeatResultID) continue
    if (res.steps.length === 0) continue
    let errCount = 0
    for (const st of res.steps) {
      if (isEvalStepFailed(st)) errCount++
    }
    out.push({
      runID: run.id,
      caseID: tc.id,
      resultID: res.id,
      groupKey: `${run.id}:${tc.id}:${res.id}`,
      name: evalRunDisplayName(run),
      trialLabel: hasRepeats ? `#${(res.repeatIndex ?? idx) + 1}` : null,
      modelLabel: evalRunModelQualifier(run),
      runModel: run.model,
      isBase: false,
      color,
      allowColorPick: false,
      currency: res.costCurrency ?? run.costCurrency,
      stepCount: res.steps.length,
      errorCount: errCount,
      steps: res.steps,
    })
  }
  return out
}

describe('EvalDetails component', () => {
  it('renders empty state when nothing is selected', () => {
    const view = renderWithContexts(EvalDetails, {
      selection: null,
      loading: false,
    })
    expect(
      screen.getByText('Select a test case or step to view details')
    ).toBeVisible()
    view.unmount()
  })

  it('renders Test case graders, output, target, and input inside Result DetailBubble and renders stored metadata inline', async () => {
    const emptyMetaRun = makeDetailRun()
    const emptySelection = resolveEvalSelection(emptyMetaRun, 'case:case-1')
    const view = renderWithContexts(EvalDetails, {
      selection: emptySelection,
      loading: false,
    })

    const detailRegion = screen.getByRole('region', {
      name: 'Evaluation details',
    })
    expect(detailRegion).toHaveClass('detail-stack')
    const bubbleEl = detailRegion.querySelector('.detail-bubble')
    expect(bubbleEl).not.toBeNull()
    expect(screen.queryAllByRole('tab')).toHaveLength(0)

    const resultSummary = bubbleEl!.querySelector('summary')!
    expect(resultSummary).toHaveTextContent('Result')
    const resultBody = bubbleEl!.querySelector<HTMLElement>(
      '.detail-bubble__content'
    )!
    expect(resultBody).toBeVisible()

    expect(screen.queryByText('Input', { selector: 'summary span' })).toBeNull()
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()

    expect(screen.getByText('0.50')).toBeVisible()
    expect(document.body.textContent).not.toContain('Partial')

    // Empty Metadata is omitted completely when metadata and extras are null.
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()

    // Input precedes output and target vertically inside Test case fields.
    const caseFields = screen.getByRole('table', { name: 'Test case fields' })
    const outputGroup = within(caseFields).getByRole('group', {
      name: 'output',
    })
    const targetGroup = within(caseFields).getByRole('group', {
      name: 'target',
    })
    const inputGroup = within(caseFields).getByRole('group', { name: 'input' })
    expect(outputGroup).toBeVisible()
    expect(targetGroup).toBeVisible()
    expect(inputGroup).toBeVisible()
    expect(
      Boolean(
        inputGroup.compareDocumentPosition(outputGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      Boolean(
        outputGroup.compareDocumentPosition(targetGroup) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    expect(
      within(inputGroup).getByText('Investigate checkout 500s')
    ).toBeVisible()
    expect(
      within(inputGroup).getByRole('button', { name: 'Copy input' })
    ).toBeVisible()
    expect(
      screen.getByText('checkout-api connection pool exhaustion')
    ).toBeVisible()

    // Re-render with stored case.metadata + result.extras attributes.
    const populatedRun: EvalRunDetail = {
      ...emptyMetaRun,
      cases: [
        {
          ...emptyMetaRun.cases[0]!,
          metadata: {
            kind: 'map',
            value: [
              {
                key: 'service',
                value: { kind: 'string', value: 'checkout-svc' },
              },
              {
                key: 'region',
                value: { kind: 'string', value: 'ca-central-1' },
              },
            ],
          },
          results: [
            {
              ...emptyMetaRun.cases[0]!.results[0]!,
              extras: {
                kind: 'map',
                value: [
                  {
                    key: 'sandbox',
                    value: { kind: 'string', value: 'harbor-k8s' },
                  },
                ],
              },
            },
          ],
        },
        emptyMetaRun.cases[1]!,
      ],
    }
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(populatedRun, 'case:case-1'),
        loading: false,
      },
    })

    // Zero tabs: stored metadata renders inline inside Result with origin labels.
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(
      screen.queryByText('Metadata', { selector: 'summary span' })
    ).toBeNull()
    const metadataTable = within(resultBody).getByRole('table', {
      name: 'Test case metadata',
    })
    expect(within(metadataTable).getByText('checkout-svc')).toBeVisible()
    expect(within(metadataTable).getByText('ca-central-1')).toBeVisible()
    expect(within(metadataTable).getByText('harbor-k8s')).toBeVisible()
    expect(
      within(metadataTable).getByRole('button', {
        name: 'Copy service (metadata)',
      })
    ).toBeVisible()
    expect(
      within(metadataTable).getByRole('button', {
        name: 'Copy sandbox (extras)',
      })
    ).toBeVisible()
    expect(
      within(metadataTable).queryByText('21,400 (16,000 in / 5,400 out)')
    ).toBeNull()
    expect(within(metadataTable).queryByText('$0.1200')).toBeNull()
    expect(within(metadataTable).queryByText('checkout-500')).toBeNull()
    expect(within(metadataTable).queryByText('orca-bench-rca')).toBeNull()
    expect(within(metadataTable).queryByText('gpt-5')).toBeNull()
    expect(within(metadataTable).queryByText('codex-cli')).toBeNull()

    // Section order inside Result: Graders -> Input -> Output -> Target -> Test case metadata -> Local annotations.
    const annotationsTable = within(resultBody).getByRole('table', {
      name: 'Local annotations',
    })
    expect(
      Boolean(
        metadataTable.compareDocumentPosition(annotationsTable) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
    const resultTextOrder = resultBody.textContent ?? ''
    expect(
      resultTextOrder.indexOf('reward') >= 0 ||
        resultTextOrder.indexOf('Graders') >= 0
    ).toBe(true)
    expect(
      resultTextOrder.indexOf('Correctly diagnosed connection pool exhaustion.')
    ).toBeLessThan(resultTextOrder.indexOf('Investigate checkout 500s'))
    expect(resultTextOrder.indexOf('Investigate checkout 500s')).toBeLessThan(
      resultTextOrder.indexOf('pool_exhaustion')
    )
    expect(resultTextOrder.indexOf('pool_exhaustion')).toBeLessThan(
      resultTextOrder.indexOf('checkout-api connection pool exhaustion')
    )
    expect(
      resultTextOrder.indexOf('checkout-api connection pool exhaustion')
    ).toBeLessThan(resultTextOrder.indexOf('checkout-svc'))

    view.unmount()
  })

  it('renders Step DetailBubble with error_message first and binds Copy/Download to displayed record during refresh', async () => {
    const run = makeDetailRun()
    const stepSel = resolveEvalSelection(run, 'case:case-1:step:st-tool')!
    const view = renderWithContexts(EvalDetails, {
      selection: stepSel,
      loading: false,
    })

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    const bubbleHeading = document.querySelector<HTMLElement>(
      '.detail-bubble__heading'
    )!
    expect(bubbleHeading).toHaveTextContent('Step 2')
    expect(document.querySelector('.active-step-banner')).toBeNull()
    expect(document.querySelector('.eval-step-chart')).toBeNull()
    expect(screen.queryByRole('group', { name: 'step navigation' })).toBeNull()

    const stepFields = screen.getByRole('table', {
      name: 'Selected step fields',
    })
    const stepRow = within(stepFields).getByRole('group', { name: 'tool' })
    expect(stepRow).toHaveTextContent('kubectl_logs')
    expect(stepFields).toHaveTextContent('pod log stream timed out')
    expect(stepFields).toHaveTextContent('exit code 1')
    expect(stepFields).toHaveTextContent('checkout-7d9b')

    // Natural chronological order: step -> error_message -> input -> output.
    const stepFieldsText = stepFields.textContent ?? ''
    expect(stepFieldsText.indexOf('kubectl_logs')).toBeLessThan(
      stepFieldsText.indexOf('pod log stream timed out')
    )
    expect(stepFieldsText.indexOf('pod log stream timed out')).toBeLessThan(
      stepFieldsText.indexOf('checkout-7d9b')
    )
    expect(stepFieldsText.indexOf('checkout-7d9b')).toBeLessThan(
      stepFieldsText.indexOf('exit code 1')
    )

    // Simulate an in-flight refresh where selection becomes null while loading=true:
    // the displayed Step record stays intact and Copy/Download bind to it.
    await view.rerender({
      component: EvalDetails,
      componentProps: { selection: null, loading: true },
    })
    expect(within(stepFields).getByText('kubectl_logs')).toBeVisible()

    const headerActions = screen.getByRole('group', {
      name: 'Evaluation detail actions',
    })
    const copyBtn = within(headerActions).getByRole('button', {
      name: 'Copy step',
    })
    await fireEvent.click(copyBtn)
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(serializeEvalSelectionJSON(stepSel))
    })

    const originalCreateObjectURL = URL.createObjectURL
    const originalRevokeObjectURL = URL.revokeObjectURL
    const createObjectURL = vi.fn(() => 'blob:eval-case')
    const revokeObjectURL = vi.fn()
    Object.defineProperty(URL, 'createObjectURL', {
      value: createObjectURL,
      configurable: true,
    })
    Object.defineProperty(URL, 'revokeObjectURL', {
      value: revokeObjectURL,
      configurable: true,
    })
    const clickSpy = vi
      .spyOn(HTMLAnchorElement.prototype, 'click')
      .mockImplementation(() => {})

    try {
      const downloadBtn = screen.getByRole('button', {
        name: 'Download step',
      })
      await fireEvent.click(downloadBtn)
      await waitFor(() => {
        expect(createObjectURL).toHaveBeenCalledTimes(1)
        expect(clickSpy).toHaveBeenCalledTimes(1)
      })
    } finally {
      clickSpy.mockRestore()
      Object.defineProperty(URL, 'createObjectURL', {
        value: originalCreateObjectURL,
        configurable: true,
      })
      Object.defineProperty(URL, 'revokeObjectURL', {
        value: originalRevokeObjectURL,
        configurable: true,
      })
    }

    view.unmount()
  })

  it('omits multi-repeat error_message/output on Test case selection and renders Trial metrics before inherited context on Trial selection', async () => {
    const baseRun = makeDetailRun()
    const multiRepeatRun: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseRun.cases[0],
          hasError: true,
          results: [
            {
              ...baseRun.cases[0].results[0],
              id: 'rep-a',
              repeatIndex: 0,
              hasError: true,
              errorMessage: 'sandbox timed out on attempt 1',
              traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            },
            {
              ...baseRun.cases[0].results[0],
              id: 'rep-b',
              repeatIndex: 1,
              hasError: false,
              errorMessage: null,
              traceId: null,
            },
          ],
        },
      ],
    }

    const sel = resolveEvalSelection(multiRepeatRun, 'case:case-1')
    const view = renderWithContexts(EvalDetails, {
      selection: sel,
      loading: false,
    })

    // Multi-repeat case selection omits per-trial errors/outputs while Trial 1 surfaces them along with Trial metrics before inherited context.
    expect(document.querySelector('.eval-details__error-section')).toBeNull()
    expect(screen.queryByText('sandbox timed out on attempt 1')).toBeNull()
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()

    const rep1Sel = resolveEvalSelection(
      multiRepeatRun,
      'case:case-1:rep:rep-a'
    )
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: rep1Sel,
        loading: false,
      },
    })
    expect(screen.getByText('sandbox timed out on attempt 1')).toBeVisible()
    const repFields = screen.getByRole('table', { name: 'Test case fields' })
    const orderedFields = [
      ...repFields.querySelectorAll<HTMLElement>('tr[data-field]'),
    ].map(tr => tr.getAttribute('data-field'))
    expect(orderedFields).toEqual([
      'error_message',
      'output',
      'duration',
      'tokens',
      'cost',
      'input',
      'target',
    ])

    view.unmount()
  })

  it('renders nested step selection in DetailBubble with qualifiers without Steps tabs or charts', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseRes = baseCase.results[0]!
    const nestedRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              steps: [
                { ...baseRes.steps[0]!, depth: 0, childCount: 1 },
                {
                  ...baseRes.steps[1]!,
                  parentStepID: baseRes.steps[0]!.id,
                  depth: 1,
                  childCount: 2,
                },
                {
                  ...baseRes.steps[0]!,
                  id: 'm-2',
                  ordinal: 2,
                  parentStepID: baseRes.steps[1]!.id,
                  depth: 2,
                  childCount: 0,
                  kind: 'model',
                  name: 'gpt-5',
                },
                {
                  ...baseRes.steps[1]!,
                  id: 't-2',
                  ordinal: 3,
                  parentStepID: baseRes.steps[1]!.id,
                  depth: 2,
                  childCount: 0,
                  kind: 'tool',
                  name: 'kubectl_logs',
                  hasError: true,
                  errorMessage: 'pod log stream timed out',
                },
                {
                  ...baseRes.steps[1]!,
                  id: 't-3',
                  ordinal: 4,
                  parentStepID: null,
                  depth: 0,
                  childCount: 0,
                  kind: 'tool',
                  name: 'kubectl_logs',
                  hasError: true,
                  errorMessage: 'second timeout',
                },
              ],
            },
          ],
        },
      ],
    }

    const nestedStepSel = resolveEvalSelection(
      nestedRun,
      'case:case-1:step:t-2'
    )!
    expect(nestedStepSel.kind).toBe('step')

    const view = renderWithContexts(EvalDetails, {
      selection: nestedStepSel,
      showRunQualifier: true,
      regionLabel: 'Evaluation comparison details',
      loading: false,
    })

    expect(
      screen.getByRole('region', { name: 'Evaluation comparison details' })
    ).toBeVisible()
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(screen.queryByText('Tokens per step')).toBeNull()
    expect(screen.queryByText('Cost per step')).toBeNull()
    expect(document.querySelector('.eval-steps-bubble__pager')).toBeNull()
    const summary = document.querySelector<HTMLElement>(
      '.detail-bubble__heading'
    )!
    expect(summary).toHaveTextContent('Step 4 (gpt-5 + desktop-viewer)')

    const stepFields = screen.getByRole('table', {
      name: 'Selected step fields',
    })
    const stepGroup = within(stepFields).getByRole('group', { name: 'tool' })
    expect(stepGroup).toHaveTextContent('kubectl_logs')
    expect(stepFields).toHaveTextContent('pod log stream timed out')

    // Rerendering to another step switches cleanly without Case Result on screen.
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(nestedRun, 'case:case-1:step:t-3')!,
        loading: false,
      },
    })
    expect(stepFields).toHaveTextContent('second timeout')
    expect(screen.queryByRole('region', { name: 'Graders' })).toBeNull()

    view.unmount()
  })

  it('renders Madoromi Step scatter plot with conditional Tokens | Cost toggle and red failed cells in EvalStepsBubble', async () => {
    const widthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(360)
    const heightSpy = vi
      .spyOn(HTMLElement.prototype, 'clientHeight', 'get')
      .mockReturnValue(176)

    try {
      const baseRun = makeDetailRun()
      const baseCase = baseRun.cases[0]!
      const baseRes = baseCase.results[0]!

      const noCostRun: EvalRunDetail = {
        ...baseRun,
        cost: null,
        costCurrency: null,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseRes,
                cost: null,
                costCurrency: null,
                steps: baseRes.steps.map(st => ({
                  ...st,
                  cost: null,
                  costCurrency: null,
                })),
              },
            ],
          },
        ],
      }
      const noCostView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(noCostRun),
      })
      const bubble =
        noCostView.container.querySelector<HTMLElement>('.eval-steps-body')!
      expect(bubble).toBeVisible()
      expect(
        within(bubble).queryByRole('group', { name: 'Step chart metric' })
      ).toBeNull()
      expect(
        within(bubble).queryByRole('button', { name: /Tokens/ })
      ).toBeNull()
      expect(within(bubble).getByText('Tokens')).toBeVisible()
      expect(within(bubble).queryByText('Input')).toBeNull()
      expect(within(bubble).queryByText('Output')).toBeNull()
      expect(bubble.querySelectorAll('.eval-step-line')).toHaveLength(0)
      expect(bubble.querySelectorAll('path.heatmap-contour')).toHaveLength(0)
      expect(bubble.querySelector('.eval-step-chart__y-gutter')).toBeNull()

      const modelDot = bubble.querySelector(
        '[data-step-bar="run-1:st-model"]'
      ) as SVGCircleElement
      expect(modelDot).not.toBeNull()
      expect(modelDot.tagName.toLowerCase()).toBe('circle')
      expect(modelDot).toHaveClass('eval-step-scatter-dot')
      expect(modelDot.getAttribute('data-step-bar-error')).toBeNull()

      const activeGuide = bubble.querySelector('[data-active-step-guide="2"]')
      expect(activeGuide).not.toBeNull()

      const toolDot = bubble.querySelector(
        '[data-step-bar="run-1:st-tool"]'
      ) as SVGCircleElement
      expect(toolDot).not.toBeNull()
      expect(toolDot.tagName.toLowerCase()).toBe('circle')
      expect(toolDot).toHaveClass('eval-step-scatter-dot--error')
      expect(toolDot.getAttribute('data-step-bar-error')).toBe('true')
      expect(toolDot.getAttribute('fill')).toBe('var(--color-error)')
      expect(toolDot.getAttribute('data-selected')).toBe('true')
      noCostView.unmount()

      const totalOnlyRun: EvalRunDetail = {
        ...noCostRun,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseRes,
                cost: null,
                costCurrency: null,
                steps: baseRes.steps.map(st => ({
                  ...st,
                  inputTokens: null,
                  outputTokens: null,
                  cost: null,
                  costCurrency: null,
                })),
              },
            ],
          },
        ],
      }
      const totalOnlyView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(totalOnlyRun),
      })
      const totalOnlySection =
        totalOnlyView.container.querySelector<HTMLElement>('.eval-steps-body')!
      expect(
        within(totalOnlySection).queryByRole('group', {
          name: 'Step chart metric',
        })
      ).toBeNull()
      expect(
        within(totalOnlySection).queryByRole('button', { name: /Tokens/ })
      ).toBeNull()
      const solidOnlyDot = totalOnlySection.querySelector(
        '[data-step-bar="run-1:st-model"]'
      ) as SVGCircleElement
      expect(solidOnlyDot).not.toBeNull()
      expect(solidOnlyDot.tagName.toLowerCase()).toBe('circle')
      expect(solidOnlyDot).toHaveClass('eval-step-scatter-dot')
      totalOnlyView.unmount()

      const withCostView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(baseRun),
      })
      const withCostBubble =
        withCostView.container.querySelector<HTMLElement>('.eval-steps-body')!
      const metricTrigger = within(withCostBubble).getByRole('button', {
        name: 'Tokens filter',
      })
      expect(metricTrigger).toHaveTextContent('Tokens')

      const tokensSurface = screen.getByRole('application', {
        name: 'Step tokens scatter chart',
      })
      await fireEvent.focus(tokensSurface)
      await fireEvent.keyDown(tokensSurface, { key: 'Home' })
      expect(
        tokensSurface.querySelector('.chart-keyboard-readout')?.textContent
      ).toContain('6,800 tokens')

      await fireEvent.click(metricTrigger)
      const costOption = within(withCostBubble).getByRole('button', {
        name: 'Cost (USD)',
      })
      await fireEvent.click(costOption)
      expect(
        within(withCostBubble).getByRole('button', {
          name: 'Cost (USD) filter',
        })
      ).toHaveTextContent('Cost (USD)')

      expect(
        within(withCostBubble).queryByRole('group', { name: 'step navigation' })
      ).toBeNull()
      const stepGroup = within(withCostBubble).getByRole('group', {
        name: 'step',
      })
      expect(stepGroup).toHaveTextContent('2 / 2')

      const plotHost = withCostBubble.querySelector(
        '.eval-step-chart__plot-host'
      ) as HTMLElement
      expect(plotHost).not.toBeNull()
      await fireEvent.click(plotHost, { clientX: 124, clientY: 24 })

      await waitFor(() => {
        expect(stepGroup).toHaveTextContent('1 / 2')
        const stepFields = within(withCostBubble).getByRole('table', {
          name: 'Selected step fields',
        })
        expect(stepFields).toHaveTextContent('Calling search_traces')
        expect(stepFields).toHaveTextContent('6,800 (5,000 in / 1,800 out)')
        expect(stepFields).toHaveTextContent('$0.0400')
        expect(
          within(stepFields).queryByRole('group', { name: 'input_tokens' })
        ).toBeNull()
      })

      const keyboardSurface = screen.getByRole('application', {
        name: 'Step cost scatter chart',
      })
      await fireEvent.focus(keyboardSurface)
      expect(
        keyboardSurface.querySelector('.chart-keyboard-readout')?.textContent
      ).toContain('Step 1 of 2 · gpt-5')
      await fireEvent.keyDown(keyboardSurface, { key: 'ArrowRight' })
      expect(
        keyboardSurface.querySelector('.chart-keyboard-readout')?.textContent
      ).toContain('Step 2 of 2 · kubectl_logs')
      await fireEvent.keyDown(keyboardSurface, { key: 'Enter' })
      await waitFor(() => {
        expect(stepGroup).toHaveTextContent('2 / 2')
      })

      withCostView.unmount()

      const noMetricsRun: EvalRunDetail = {
        ...noCostRun,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseRes,
                steps: [
                  {
                    ...baseRes.steps[1]!,
                    id: 'only-tool',
                    hasError: false,
                    errorMessage: null,
                    status: 'ok',
                  },
                ],
              },
            ],
          },
        ],
      }
      const noMetricsView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(noMetricsRun),
      })
      const noMetricsChart = document.querySelector('.eval-step-chart')!
      expect(noMetricsChart).not.toBeNull()
      expect(
        noMetricsChart.querySelector('.eval-step-chart__y-control')
      ).toBeNull()
      expect(
        noMetricsChart.querySelectorAll('circle[data-step-scatter-dot]')
      ).toHaveLength(0)
      expect(
        noMetricsChart.querySelector('[data-active-step-guide="1"]')
      ).not.toBeNull()
      expect(
        screen.queryByRole('group', { name: 'step navigation' })
      ).toBeNull()
      expect(screen.getByRole('group', { name: 'step' })).toHaveTextContent(
        '1 / 1'
      )
      expect(
        screen.getByRole('table', { name: 'Selected step fields' })
      ).toHaveTextContent('exit code 1')
      noMetricsView.unmount()
    } finally {
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('hydrates step payloads lazily in EvalDetails and preserves unique EvalStepsBubble chart surface IDs', async () => {
    const baseRun = makeDetailRun()
    const baseCase = baseRun.cases[0]!
    const baseRes = baseCase.results[0]!
    const unhydratedStepRun: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              steps: [
                {
                  ...baseRes.steps[0]!,
                  id: 'st-lazy-1',
                  ordinal: 0,
                  input: null,
                  output: null,
                  payloadsLoaded: false,
                },
              ],
            },
          ],
        },
      ],
    }

    const onRequestStepDetail = vi.fn()
    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(
        unhydratedStepRun,
        'case:case-1:step:st-lazy-1'
      ),
      hydratedStepPayloads: new Map(),
      onRequestStepDetail,
      loading: false,
    })

    await waitFor(() => {
      expect(onRequestStepDetail).toHaveBeenCalledTimes(1)
      expect(onRequestStepDetail).toHaveBeenCalledWith('run-1', 'st-lazy-1')
    })
    expect(screen.getByText('Loading step details…')).toBeVisible()
    view.unmount()

    const twoPointRun: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              steps: [
                baseRes.steps[0]!,
                {
                  ...baseRes.steps[0]!,
                  id: 'st-model-2',
                  ordinal: 1,
                  totalTokens: 9_000n,
                  inputTokens: 7_000n,
                  outputTokens: 2_000n,
                  cost: 0.04,
                },
              ],
            },
          ],
        },
      ],
    }

    // Two EvalStepsBubble instances produce distinct ChartKeyboardSurface IDs.
    const groupOne = [
      {
        runID: 'run-1',
        caseID: 'case-1',
        resultID: 'res-1',
        groupKey: 'run-1:res-1',
        name: 'gpt-5',
        modelLabel: 'gpt-5',
        isBase: false,
        color: '#68a5d5',
        allowColorPick: false,
        currency: 'USD',
        stepCount: 2,
        errorCount: 0,
        steps: twoPointRun.cases[0]!.results[0]!.steps,
      },
    ]
    const dual = renderWithContexts(EvalStepsBubble, {
      groups: groupOne,
    })
    const secondSurface = renderWithContexts(EvalStepsBubble, {
      groups: groupOne,
    })
    const surfaces = screen.getAllByRole('application', {
      name: 'Step tokens scatter chart',
    })
    expect(surfaces).toHaveLength(2)
    expect(surfaces[0]!.id).not.toBe(surfaces[1]!.id)
    dual.unmount()
    secondSurface.unmount()

    // Late hydration selects default failed step, invokes onRequestStepDetail lazily, and displays hydrated payload fields.
    const onRequestBubbleStepDetail = vi.fn()
    const hydratedMap = new Map()
    const emptyStepsBubble = renderWithContexts(EvalStepsBubble, {
      groups: [
        {
          runID: 'run-1',
          caseID: 'case-1',
          resultID: 'res-1',
          groupKey: 'run-1:res-1',
          name: 'gpt-5',
          modelLabel: 'gpt-5',
          isBase: false,
          color: '#68a5d5',
          allowColorPick: false,
          stepCount: 1,
          errorCount: 1,
          steps: [],
        },
      ],
      resetKey: 'case-1',
      hydratedStepPayloads: hydratedMap,
      onRequestStepDetail: onRequestBubbleStepDetail,
    })
    expect(screen.queryByText('search_logs')).toBeNull()
    expect(onRequestBubbleStepDetail).not.toHaveBeenCalled()

    const lightFailedStep = {
      ...baseRes.steps[1]!,
      id: 'hydrated-err',
      name: 'search_logs',
      hasError: true,
      errorMessage: 'boom',
      input: null,
      output: null,
      payloadsLoaded: false,
    }
    await emptyStepsBubble.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups: [
          {
            runID: 'run-1',
            caseID: 'case-1',
            resultID: 'res-1',
            groupKey: 'run-1:res-1',
            name: 'gpt-5',
            modelLabel: 'gpt-5',
            isBase: false,
            color: '#68a5d5',
            allowColorPick: false,
            stepCount: 1,
            errorCount: 1,
            steps: [lightFailedStep],
          },
        ],
        resetKey: 'case-1',
        hydratedStepPayloads: hydratedMap,
        onRequestStepDetail: onRequestBubbleStepDetail,
      },
    })
    await waitFor(() => {
      expect(onRequestBubbleStepDetail).toHaveBeenCalledTimes(1)
      expect(onRequestBubbleStepDetail).toHaveBeenCalledWith(
        'run-1',
        'hydrated-err'
      )
    })
    expect(screen.getByText('search_logs')).toBeVisible()
    expect(screen.queryByRole('group', { name: 'step navigation' })).toBeNull()
    expect(screen.getByRole('group', { name: 'step' })).toHaveTextContent(
      '1 / 1'
    )
    expect(
      screen.getByRole('table', { name: 'Selected step fields' })
    ).toHaveTextContent('boom')

    await emptyStepsBubble.rerender({
      component: EvalStepsBubble,
      componentProps: {
        groups: [
          {
            runID: 'run-1',
            caseID: 'case-1',
            resultID: 'res-1',
            groupKey: 'run-1:res-1',
            name: 'gpt-5',
            modelLabel: 'gpt-5',
            isBase: false,
            color: '#68a5d5',
            allowColorPick: false,
            stepCount: 1,
            errorCount: 1,
            steps: [lightFailedStep],
          },
        ],
        resetKey: 'case-1',
        hydratedStepPayloads: new Map([
          [
            'run-1:hydrated-err',
            {
              runID: 'run-1',
              caseID: 'case-1',
              resultID: 'res-1',
              step: {
                ...lightFailedStep,
                input: { kind: 'string', value: 'hydrated query' },
                output: { kind: 'string', value: 'hydrated failure trace' },
                payloadsLoaded: true,
              },
            },
          ],
        ]),
        onRequestStepDetail: onRequestBubbleStepDetail,
      },
    })
    expect(screen.getByText('hydrated query')).toBeVisible()
    expect(screen.getByText('hydrated failure trace')).toBeVisible()
    emptyStepsBubble.unmount()

    // StepsBarcode implements roving tabindex, Arrow navigation, and aria-pressed on right variant.
    const onSelectSlot = vi.fn()
    const barcodeView = renderWithContexts(StepsBarcode, {
      variant: 'right',
      stepCount: 3,
      maxSteps: 3,
      steps: [
        { ...baseRes.steps[0]!, id: 's-1', name: 's1' },
        { ...baseRes.steps[0]!, id: 's-2', name: 's2' },
        { ...baseRes.steps[0]!, id: 's-3', name: 's3' },
      ],
      runColor: '#68a5d5',
      selectedIndex: 1,
      groupLabel: 'Steps for case-1',
      onSelectSlot,
    })
    const barcodeGroup = screen.getByRole('group', { name: 'Steps for case-1' })
    const pills = within(barcodeGroup).getAllByRole('button')
    expect(pills).toHaveLength(3)
    expect(pills[0]).toHaveAttribute('tabindex', '-1')
    expect(pills[1]).toHaveAttribute('tabindex', '0')
    expect(pills[1]).toHaveAttribute('aria-pressed', 'true')
    expect(pills[2]).toHaveAttribute('tabindex', '-1')
    pills[1]!.focus()
    await fireEvent.keyDown(pills[1]!, { key: 'ArrowRight' })
    expect(pills[2]).toHaveFocus()
    await fireEvent.keyDown(pills[2]!, { key: 'Home' })
    expect(pills[0]).toHaveFocus()
    barcodeView.unmount()
  })

  it('auto-opens Steps bubble after mounting on a 0-step case and surfaces retained refresh errors with Retry', async () => {
    const run = makeDetailRun()
    const zeroCase = {
      ...run.cases[0]!,
      id: 'c-zero',
      name: 'zero-step-case',
      results: [
        {
          ...run.cases[0]!.results[0]!,
          id: 'res-zero',
          stepCount: 0,
          steps: [],
        },
      ],
    }
    const populatedCase = run.cases[0]!
    const onRetry = vi.fn()

    const detailsView = renderWithContexts(EvalDetails, {
      selection: {
        kind: 'case',
        run: { ...run, cases: [zeroCase, populatedCase] },
        evalCase: zeroCase,
        caseIndex: 0,
      },
      onRetry,
    })

    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(
      document.querySelector<HTMLElement>('.detail-bubble__heading')
    ).toHaveTextContent('Result')

    await detailsView.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          kind: 'case',
          run: { ...run, cases: [zeroCase, populatedCase] },
          evalCase: populatedCase,
          caseIndex: 1,
        },
        error: 'Could not refresh test case details.',
        onRetry,
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert.textContent).toContain('Could not refresh test case details.')
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledOnce()

    // Single-result repeat omits redundant · Trial 1 meta; multi-repeat repeat renders subtle · Trial 1 qualifier without ×N or score summary.
    await detailsView.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          kind: 'repeat',
          run: { ...run, cases: [zeroCase, populatedCase] },
          evalCase: populatedCase,
          caseIndex: 1,
          result: populatedCase.results[0]!,
          repeatIndex: 0,
        },
      },
    })
    expect(screen.queryByRole('button', { name: /Back to/ })).toBeNull()
    expect(document.querySelector('.eval-details__meta')).toBeNull()

    const multiRepeatCase = {
      ...populatedCase,
      results: [
        { ...populatedCase.results[0]!, repeatIndex: 0 },
        { ...populatedCase.results[0]!, id: 'res-2', repeatIndex: 1 },
      ],
    }
    await detailsView.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          kind: 'repeat',
          run: { ...run, cases: [zeroCase, multiRepeatCase] },
          evalCase: multiRepeatCase,
          caseIndex: 1,
          result: multiRepeatCase.results[0]!,
          repeatIndex: 0,
        },
        showRunQualifier: true,
      },
    })
    expect(screen.getByTitle('Trial 1')).toHaveTextContent('Trial 1')
    const qualifierEl = screen.getByTitle('(gpt-5 + desktop-viewer)')
    expect(qualifierEl).toHaveClass('eval-details__qualifier')
    expect(qualifierEl).toHaveTextContent('(gpt-5 + desktop-viewer)')
    detailsView.unmount()
  })

  it('omits Trace context, renders quiet inline grader trace and correlated log icons, and ignores orphan grade spanId', async () => {
    const baseRun = makeDetailRun()
    const baseCase = baseRun.cases[0]!
    const baseRes = baseCase.results[0]!
    const correlatedLog: LogSummary = {
      logRef: 'log-1',
      timestamp: 1_700_000_000_050_000_000n,
      severityText: 'ERROR',
      severityNumber: 17,
      bodyPreview: 'connection pool exhausted',
      serviceName: 'checkout-api',
      eventName: '',
    }
    getSpanLogs.mockImplementation(async (traceId: string, spanId: string) =>
      traceId === 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb' &&
      spanId === '2222222222222222'
        ? [correlatedLog]
        : []
    )
    getSpanTimings.mockImplementation(
      async (refs: Array<{ traceId: string; spanId: string }>) =>
        refs.map(ref => ({
          ...defaultSpanTiming,
          traceId: ref.traceId,
          spanId: ref.spanId,
          name: 'grade.reward',
        }))
    )

    const correlatedRun: EvalRunDetail = {
      ...baseRun,
      traceId: 'dddddddddddddddddddddddddddddddd',
      spanId: 'eeeeeeeeeeeeeeee',
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
              spanId: '1111111111111111',
              grades: [
                {
                  ...baseRes.grades[0]!,
                  traceId: 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
                  spanId: '2222222222222222',
                },
                {
                  ...baseRes.grades[1]!,
                  traceId: null,
                  spanId: 'orphan-grade-span',
                },
              ],
            },
          ],
        },
        {
          ...baseRun.cases[1]!,
          results: [
            {
              ...baseRun.cases[1]!.results[0]!,
              traceId: null,
              spanId: 'orphan-res-span',
            },
          ],
        },
      ],
    }

    const caseSel = resolveEvalSelection(correlatedRun, 'case:case-1')!
    const view = renderWithContexts(EvalDetails, {
      selection: caseSel,
      loading: false,
    })

    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(
      document.querySelector<HTMLElement>('.detail-bubble__heading')
    ).toHaveTextContent('Result')

    const graderTraceLink = await screen.findByRole('link', {
      name: 'Open span 2222222222222222 in trace bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
    })
    expect(graderTraceLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--icon'
    )
    expect(graderTraceLink).toHaveAttribute(
      'href',
      '/traces/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb?span=2222222222222222'
    )
    expect(graderTraceLink.closest('.eval-grader-row__name')).not.toBeNull()
    expect(graderTraceLink.textContent?.trim()).toBe('')

    const graderLogsLink = await screen.findByRole('link', {
      name: 'Open 1 span log for trace bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',
    })
    expect(graderLogsLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--icon'
    )
    const graderLogsUrl = new URL(
      graderLogsLink.getAttribute('href')!,
      'http://localhost'
    )
    expect(graderLogsUrl.pathname).toBe('/logs/log-1')
    expect(graderLogsUrl.searchParams.get('q')).toBe(
      'traceId = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" AND spanId = "2222222222222222"'
    )
    expect(screen.queryByTitle('orphan-grade-span')).toBeNull()

    // Switching to case-2 with no trace links leaves Trace context absent and clears grader links.
    const fallbackSel = resolveEvalSelection(correlatedRun, 'case:case-2')!
    await view.rerender({
      component: EvalDetails,
      componentProps: { selection: fallbackSel, loading: false },
    })
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    expect(screen.queryByTitle('orphan-res-span')).toBeNull()

    view.unmount()
  })

  it('deduplicates StepTraceLink telemetry lookups in cache and omits correlated log icon when no logs exist', async () => {
    setTestUrl('/evals')
    const traceA = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    const spanA = '1111111111111111'
    getSpanTimings.mockResolvedValue([
      {
        ...defaultSpanTiming,
        traceId: traceA,
        spanId: spanA,
        name: 'tool.lookup',
      },
    ])
    getSpanLogs.mockResolvedValue([
      {
        logRef: 'log-cache-1',
        timestamp: 1_700_000_000_050_000_000n,
        severityText: 'INFO',
        severityNumber: 9,
        bodyPreview: 'lookup ok',
        serviceName: 'checkout-api',
        eventName: '',
      },
    ])

    const view = renderWithContexts(StepTraceLink, {
      traceId: traceA,
      spanId: spanA,
      variant: 'icon',
    })
    await screen.findByRole('link', {
      name: `Open span ${spanA} in trace ${traceA}`,
    })
    await screen.findByRole('link', {
      name: `Open 1 span log for trace ${traceA}`,
    })
    expect(getSpanTimings).toHaveBeenCalledTimes(1)
    expect(getSpanLogs).toHaveBeenCalledTimes(1)

    // Rendering the same trace/span pair again reuses the cached resolution.
    view.unmount()
    const cachedView = renderWithContexts(StepTraceLink, {
      traceId: traceA,
      spanId: spanA,
      variant: 'icon',
    })
    await screen.findByRole('link', {
      name: `Open 1 span log for trace ${traceA}`,
    })
    expect(getSpanTimings).toHaveBeenCalledTimes(1)
    expect(getSpanLogs).toHaveBeenCalledTimes(1)
    cachedView.unmount()

    // Trace-only ref queries getTraceLogSummaries and omits log icon when empty.
    const traceOnly = 'ffffffffffffffffffffffffffffffff'
    getTraceSummary.mockResolvedValue({
      ...defaultTraceSummary,
      traceId: traceOnly,
    })
    getTraceLogSummaries.mockResolvedValue([])
    const noLogsView = renderWithContexts(StepTraceLink, {
      traceId: traceOnly,
      spanId: null,
      variant: 'icon',
    })
    await screen.findByRole('link', {
      name: `Open trace ${traceOnly}`,
    })
    expect(getTraceLogSummaries).toHaveBeenCalledTimes(1)
    expect(
      screen.queryByRole('link', { name: /^Open \d+ (span|trace) logs?/ })
    ).toBeNull()
    noLogsView.unmount()
  })

  it('resolves StepTraceLink span and trace names across icon and named variants without raw hex in visible text', async () => {
    setTestUrl('/evals')
    const traceA = 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa'
    const spanA = '1111111111111111'
    const traceB = 'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb'
    const spanB = '2222222222222222'

    getSpanTimings.mockResolvedValue([
      {
        ...defaultSpanTiming,
        traceId: traceB,
        spanId: spanB,
        name: 'stripe/create-charge',
      },
    ])
    getTraceSummary.mockResolvedValue({
      ...defaultTraceSummary,
      traceId: traceB,
      rootSpan: { name: 'POST /api/v2/orders', serviceName: 'api' },
    })

    const view = renderWithContexts(StepTraceLink, {
      traceId: traceB,
      spanId: spanB,
      variant: 'named',
    })

    await waitFor(() => {
      const link = screen.getByRole('link', {
        name: `stripe/create-charge: Open span ${spanB} in trace ${traceB}`,
      })
      expect(link).toHaveClass('step-trace-link', 'step-trace-link--named')
      expect(link).toHaveAttribute('href', `/traces/${traceB}?span=${spanB}`)
      expect(link).toHaveTextContent('stripe/create-charge')
      expect(link.textContent).not.toContain(traceB.slice(0, 8))
      expect(link.textContent).not.toContain(spanB.slice(0, 8))
    })

    // Trace-only reference resolves root span name.
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: traceB,
        spanId: null,
        variant: 'named',
      },
    })
    await waitFor(() => {
      const link = screen.getByRole('link', {
        name: `POST /api/v2/orders: Open trace ${traceB}`,
      })
      expect(link).toHaveAttribute('href', `/traces/${traceB}`)
      expect(link).toHaveTextContent('POST /api/v2/orders')
    })

    // Stored trace with missing span downgrades cleanly to trace link + (span unavailable).
    getSpanTimings.mockResolvedValue([])
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: traceB,
        spanId: '3333333333333333',
        variant: 'named',
      },
    })
    await waitFor(() => {
      expect(screen.getByText('(span unavailable)')).toBeVisible()
    })
    const recoveredTraceLink = screen.getByRole('link', {
      name: `POST /api/v2/orders: Open trace ${traceB}`,
    })
    expect(recoveredTraceLink).toHaveAttribute('href', `/traces/${traceB}`)
    expect(recoveredTraceLink).toHaveTextContent('POST /api/v2/orders')

    // Missing trace renders Trace unavailable with zero links, and resetting on swap prevents stale unavailable state.
    getTraceSummary.mockResolvedValue(null)
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: traceA,
        spanId: spanA,
        variant: 'named',
      },
    })
    await waitFor(() => {
      expect(screen.getByText('Trace unavailable')).toBeVisible()
    })
    expect(screen.queryAllByRole('link')).toHaveLength(0)

    clearEvalTelemetryCache()
    let resolveSwap!: (rows: SpanTiming[]) => void
    getSpanTimings.mockImplementation(
      () =>
        new Promise<SpanTiming[]>(resolve => {
          resolveSwap = resolve
        })
    )
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: traceB,
        spanId: spanB,
        variant: 'icon',
      },
    })
    expect(screen.queryByRole('img', { name: 'Trace unavailable' })).toBeNull()
    resolveSwap([
      {
        ...defaultSpanTiming,
        traceId: traceB,
        spanId: spanB,
        name: 'stripe/create-charge',
      },
    ])
    await waitFor(() => {
      const iconLink = screen.getByRole('link', {
        name: `Open span ${spanB} in trace ${traceB}`,
      })
      expect(iconLink).toHaveClass('step-trace-link', 'step-trace-link--icon')
      expect(iconLink).toHaveAttribute(
        'href',
        `/traces/${traceB}?span=${spanB}`
      )
      expect(iconLink.textContent?.trim()).toBe('')
    })

    // Icon span-missing and trace-missing states plus transient error fallback.
    getSpanTimings.mockResolvedValue([])
    getTraceSummary.mockResolvedValue({
      ...defaultTraceSummary,
      traceId: traceB,
      rootSpan: { name: 'POST /api/v2/orders', serviceName: 'api' },
    })
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: traceB,
        spanId: '4444444444444444',
        variant: 'icon',
      },
    })
    await waitFor(() => {
      expect(
        screen.getByRole('link', {
          name: `Open trace ${traceB} (span unavailable)`,
        })
      ).toHaveAttribute('href', `/traces/${traceB}`)
    })

    getTraceSummary.mockRejectedValueOnce(new Error('offline'))
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: 'dddddddddddddddddddddddddddddddd',
        spanId: '5555555555555555',
        variant: 'named',
      },
    })
    await waitFor(() => {
      expect(
        screen.getByRole('link', {
          name: 'Open span 5555555555555555 in trace dddddddddddddddddddddddddddddddd',
        })
      ).toHaveTextContent('Open span')
    })
    expect(screen.queryByText('Trace unavailable')).toBeNull()

    getTraceSummary.mockResolvedValueOnce(null)
    await view.rerender({
      component: StepTraceLink,
      componentProps: {
        traceId: 'eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee',
        spanId: null,
        variant: 'icon',
      },
    })
    await waitFor(() => {
      expect(
        screen.getByRole('img', { name: 'Trace unavailable' })
      ).toBeVisible()
    })
    expect(screen.queryAllByRole('link')).toHaveLength(0)

    view.unmount()
  })

  it('resolves step trace links in Steps fields without Trace context while omitting empty Metadata', async () => {
    const baseRun = makeDetailRun()
    const baseCase = baseRun.cases[0]!
    const baseRes = baseCase.results[0]!
    const sharedStepTrace = 'cccccccccccccccccccccccccccccccc'
    const runFallbackTrace = 'dddddddddddddddddddddddddddddddd'
    const runWithStepTrace: EvalRunDetail = {
      ...baseRun,
      traceId: runFallbackTrace,
      spanId: 'eeeeeeeeeeeeeeee',
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              traceId: null,
              spanId: null,
              steps: [
                {
                  ...baseRes.steps[0]!,
                  id: 'ls-m1',
                  ordinal: 0,
                  kind: 'model',
                  name: 'gpt-5',
                  traceId: sharedStepTrace,
                  spanId: 'span-ls-m1',
                },
              ],
            },
          ],
        },
      ],
    }

    const stepSel = resolveEvalSelection(
      runWithStepTrace,
      'case:case-1:step:ls-m1'
    )!
    expect(stepSel.kind).toBe('step')

    const headerTrace = resolveEvalSelectionTraceRef(stepSel)
    expect(headerTrace).toEqual({
      traceId: sharedStepTrace,
      spanId: 'span-ls-m1',
    })
    expect(buildEvalStoredMetadataAttributes(stepSel)).toEqual([])

    getTraceSummary.mockResolvedValue({
      ...defaultTraceSummary,
      traceId: runFallbackTrace,
    })
    const view = renderWithContexts(EvalDetails, {
      selection: stepSel,
      loading: false,
    })
    expect(screen.queryAllByRole('tab')).toHaveLength(0)
    expect(screen.queryByRole('region', { name: 'Trace context' })).toBeNull()
    const stepFieldsTable = screen.getByRole('table', {
      name: 'Selected step fields',
    })
    const stepRowGroup = within(stepFieldsTable).getByRole('group', {
      name: 'model',
    })
    const stepTraceLink = await within(stepRowGroup).findByRole('link', {
      name: new RegExp(`Open span span-ls-m1 in trace ${sharedStepTrace}$`),
    })
    expect(stepTraceLink).toHaveAttribute(
      'href',
      `/traces/${sharedStepTrace}?span=span-ls-m1`
    )
    expect(stepTraceLink).toHaveClass(
      'step-trace-link',
      'step-trace-link--named'
    )
    await waitFor(() => {
      expect(stepTraceLink).toHaveTextContent('tool.kubectl_logs')
      expect(stepTraceLink).toHaveAccessibleName(
        `tool.kubectl_logs: Open span span-ls-m1 in trace ${sharedStepTrace}`
      )
    })
    expect(stepTraceLink.textContent).not.toContain(sharedStepTrace.slice(0, 8))
    expect(
      within(stepFieldsTable).queryByRole('group', { name: 'trace_id' })
    ).toBeNull()
    expect(
      screen.queryByRole('table', { name: 'Test case metadata' })
    ).toBeNull()
    view.unmount()
  })

  it('uses contained Steps scroll with chart and fields together, zero inner DetailNav footer, scroll reset, and zero Show more buttons', async () => {
    const scrollHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'scrollHeight', 'get')
      .mockReturnValue(240)

    let view: ReturnType<typeof renderWithContexts> | undefined
    try {
      const base = makeDetailRun()
      const baseCase = base.cases[0]!
      const multiStepRun: EvalRunDetail = {
        ...base,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseCase.results[0]!,
                output: { kind: 'string', value: 'plain output' },
                steps: [
                  {
                    ...baseCase.results[0]!.steps[0]!,
                    id: 'st-long-1',
                    ordinal: 0,
                    name: 'short_step',
                    hasError: true,
                    errorMessage: 'line 1\nline 2\nline 3\nline 4\nline 5',
                    cacheTokens: 120n,
                    reasoningTokens: 45n,
                    input: {
                      kind: 'map',
                      value: [
                        {
                          key: 'cmd',
                          value: { kind: 'string', value: 'kubectl get pods' },
                        },
                      ],
                    },
                    output: {
                      kind: 'map',
                      value: [
                        {
                          key: 'stdout',
                          value: { kind: 'string', value: 'pod-a Running' },
                        },
                      ],
                    },
                    payloadsLoaded: true,
                  },
                  {
                    ...baseCase.results[0]!.steps[0]!,
                    id: 'st-long-2',
                    ordinal: 1,
                    name: 'very_long_tool_step_name',
                    hasError: false,
                    errorMessage: null,
                    input: {
                      kind: 'string',
                      value:
                        'plain long input line 1\nline 2\nline 3\nline 4\nline 5',
                    },
                    output: {
                      kind: 'map',
                      value: [
                        {
                          key: 'stdout',
                          value: { kind: 'string', value: 'log line 2' },
                        },
                      ],
                    },
                    payloadsLoaded: true,
                  },
                ],
              },
            ],
          },
        ],
      }

      view = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(
          multiStepRun,
          'case:case-1:step:st-long-1'
        ),
        loading: false,
      })

      const disclosure = document.querySelector(
        '.detail-bubble__disclosure'
      ) as HTMLElement
      expect(disclosure).not.toBeNull()
      expect(document.querySelector('.eval-step-chart')).toBeNull()

      const stepFields = screen.getByRole('table', {
        name: 'Selected step fields',
      })
      expect(disclosure).toContainElement(stepFields)
      expect(stepFields).toHaveTextContent(
        '6,800 (5,000 in / 1,800 out / 120 cached / 45 reasoning)'
      )
      expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Show less' })).toBeNull()
      expect(document.querySelector('.detail-pair__value--clamped')).toBeNull()

      // Switching steps resets DetailBubble disclosure scrollTop cleanly and keeps zero Show more buttons.
      disclosure.scrollTop = 180
      await view.rerender({
        component: EvalDetails,
        componentProps: {
          selection: resolveEvalSelection(
            multiStepRun,
            'case:case-1:step:st-long-2'
          ),
          loading: false,
        },
      })
      await waitFor(() => {
        expect(stepFields).toHaveTextContent('very_long_tool_step_name')
        expect(disclosure.scrollTop).toBe(0)
      })
      expect(screen.queryByRole('button', { name: 'Show more' })).toBeNull()
      expect(screen.queryByRole('button', { name: 'Show less' })).toBeNull()
    } finally {
      view?.unmount()
      scrollHeightSpy.mockRestore()
    }
  })

  it('preserves step bar SVG and rect DOM nodes when selecting steps or hydrating step payloads', async () => {
    const widthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(360)
    const heightSpy = vi
      .spyOn(HTMLElement.prototype, 'clientHeight', 'get')
      .mockReturnValue(176)

    const onRequestStepDetail = vi.fn()
    let view: ReturnType<typeof renderWithContexts> | undefined
    try {
      const baseRun = makeDetailRun()
      const baseCase = baseRun.cases[0]!
      const multiStepRun: EvalRunDetail = {
        ...baseRun,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseCase.results[0]!,
                steps: [
                  {
                    ...baseCase.results[0]!.steps[0]!,
                    id: 'st-keep-1',
                    ordinal: 0,
                    name: 'step_one',
                    inputTokens: 100n,
                    outputTokens: 50n,
                    input: null,
                    output: null,
                  },
                  {
                    ...baseCase.results[0]!.steps[0]!,
                    id: 'st-keep-2',
                    ordinal: 1,
                    name: 'step_two',
                    inputTokens: 200n,
                    outputTokens: 80n,
                    input: null,
                    output: null,
                  },
                ],
              },
            ],
          },
        ],
      }

      const hydratedPayloads = new Map()
      const groups = buildSingleRunStepsGroups(multiStepRun)
      view = renderWithContexts(EvalStepsBubble, {
        groups,
        hydratedStepPayloads: hydratedPayloads,
        onRequestStepDetail,
      })

      const stepsSection =
        view.container.querySelector<HTMLElement>('.eval-steps-body')!
      const svgBefore = stepsSection.querySelector('svg')!
      const cellBefore = stepsSection.querySelector(
        '[data-step-bar="run-1:st-keep-1"]'
      )!

      expect(svgBefore).not.toBeNull()
      expect(cellBefore).not.toBeNull()
      expect(cellBefore).toHaveAttribute('data-selected', 'true')

      const keyboardSurface = within(stepsSection).getByRole('application', {
        name: 'Step tokens scatter chart',
      })
      await fireEvent.focus(keyboardSurface)
      await fireEvent.keyDown(keyboardSurface, { key: 'ArrowRight' })
      await fireEvent.keyDown(keyboardSurface, { key: 'Enter' })
      await waitFor(() => {
        expect(
          within(stepsSection).getByRole('group', { name: 'step' })
        ).toHaveTextContent('2 / 2')
      })

      expect(stepsSection.querySelector('svg')).toBe(svgBefore)
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:st-keep-1"]')
      ).toBe(cellBefore)
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:st-keep-2"]')
      ).toHaveAttribute('data-selected', 'true')

      const nextHydrated = new Map([
        [
          'run-1:st-keep-2',
          {
            runID: 'run-1',
            caseID: 'case-1',
            resultID: 'res-1',
            step: {
              ...multiStepRun.cases[0]!.results[0]!.steps[1]!,
              payloadsLoaded: true,
              input: {
                kind: 'string' as const,
                value: 'hydrated step 2 input',
              },
              output: {
                kind: 'string' as const,
                value: 'hydrated step 2 output',
              },
            },
          },
        ],
      ])
      await view.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups,
          hydratedStepPayloads: nextHydrated,
          onRequestStepDetail,
        },
      })

      await waitFor(() => {
        expect(
          within(stepsSection).getByText('hydrated step 2 output')
        ).toBeVisible()
      })
      expect(stepsSection.querySelector('svg')).toBe(svgBefore)
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:st-keep-1"]')
      ).toBe(cellBefore)
    } finally {
      view?.unmount()
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('scopes ErrorNavigationBadge, dims non-matching failed steps to 0.45, preserves errorPatternKey on hydration, and loads only focusedStep', async () => {
    const widthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(360)
    const heightSpy = vi
      .spyOn(HTMLElement.prototype, 'clientHeight', 'get')
      .mockReturnValue(176)

    const onRequestStepDetail = vi.fn()
    let view: ReturnType<typeof renderWithContexts> | undefined
    try {
      const baseRun = makeDetailRun()
      const baseCase = baseRun.cases[0]!
      const templateStep = baseCase.results[0]!.steps[0]!
      const steps = [
        {
          ...templateStep,
          id: 'st-other-fail',
          ordinal: 0,
          kind: 'tool',
          name: 'loki_query',
          hasError: true,
          errorMessage: 'rate limit 429',
          errorPatternKey: 'pat-429',
          inputTokens: 100n,
          outputTokens: 50n,
          input: null,
          output: null,
          extras: null,
          payloadsLoaded: false,
        },
        {
          ...templateStep,
          id: 'st-match-1',
          ordinal: 1,
          kind: 'tool',
          name: 'grafana_query_prometheus',
          hasError: true,
          errorMessage: 'timeout after 5000ms',
          errorPatternKey: 'pat-timeout',
          inputTokens: 200n,
          outputTokens: 80n,
          input: null,
          output: null,
          extras: null,
          payloadsLoaded: false,
        },
        {
          ...templateStep,
          id: 'st-match-2',
          ordinal: 2,
          kind: 'tool',
          name: 'grafana_query_prometheus',
          hasError: true,
          errorMessage: 'timeout after 8000ms',
          errorPatternKey: 'pat-timeout',
          inputTokens: 150n,
          outputTokens: 70n,
          input: null,
          output: null,
          extras: null,
          payloadsLoaded: false,
        },
      ]
      const filteredRun: EvalRunDetail = {
        ...baseRun,
        cases: [
          {
            ...baseCase,
            results: [
              {
                ...baseCase.results[0]!,
                steps,
              },
            ],
          },
        ],
      }

      const hydratedPayloads = new Map([
        [
          'run-1:st-match-1',
          {
            runID: 'run-1',
            caseID: 'case-1',
            resultID: 'res-1',
            step: {
              ...steps[1]!,
              // Simulate getEvalStep response omitting errorPatternKey
              errorPatternKey: null,
              payloadsLoaded: true,
              input: { kind: 'string' as const, value: 'promql query' },
              output: { kind: 'string' as const, value: 'timeout error' },
            },
          },
        ],
      ])

      const matchedStepIDs = new Set(['st-match-1', 'st-match-2'])
      view = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(
          filteredRun,
          'case:case-1:step:st-match-1'
        ),
        hydratedStepPayloads: new Map(),
        onRequestStepDetail,
      })

      await waitFor(() => {
        expect(onRequestStepDetail).toHaveBeenCalledTimes(1)
        expect(onRequestStepDetail).toHaveBeenCalledWith('run-1', 'st-match-1')
      })

      await view.rerender({
        component: EvalDetails,
        componentProps: {
          selection: resolveEvalSelection(
            filteredRun,
            'case:case-1:step:st-match-1'
          ),
          hydratedStepPayloads: hydratedPayloads,
          onRequestStepDetail,
        },
      })

      await waitFor(() => {
        expect(screen.getByText('grafana_query_prometheus')).toBeVisible()
        expect(screen.getByText('promql query')).toBeVisible()
        expect(screen.getByText('timeout error')).toBeVisible()
      })
      expect(onRequestStepDetail).toHaveBeenCalledTimes(1)
      expect(
        buildEvalStoredMetadataAttributes({
          kind: 'step',
          run: filteredRun,
          evalCase: filteredRun.cases[0]!,
          caseIndex: 0,
          result: filteredRun.cases[0]!.results[0]!,
          step: hydratedPayloads.get('run-1:st-match-1')!.step,
        })
      ).toEqual([])

      // Standalone EvalStepsBubble keeps ErrorNavigationBadge and chart dimming on st-other-fail.
      const bubbleView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(filteredRun),
        matchedStepIDs,
        hydratedStepPayloads: hydratedPayloads,
        focusedStep: {
          nonce: 1,
          runID: 'run-1',
          caseID: 'case-1',
          resultID: 'res-1',
          stepID: 'st-match-1',
        },
      })
      const errBadge = within(bubbleView.container).getByRole('group', {
        name: 'Error navigation',
      })
      expect(errBadge).toHaveTextContent('[1/2 err]')
      const nextErrBtn = within(errBadge).getByRole('button', {
        name: 'Next error',
      })
      await fireEvent.click(nextErrBtn)
      await waitFor(() => {
        expect(errBadge).toHaveTextContent('[2/2 err]')
        expect(
          within(bubbleView.container).getByRole('group', { name: 'step' })
        ).toHaveTextContent('3 / 3')
      })

      const mutedDot = bubbleView.container.querySelector(
        '[data-step-bar="run-1:st-other-fail"]'
      )
      const activeErrDot = bubbleView.container.querySelector(
        '[data-step-bar="run-1:st-match-1"]'
      )
      expect(mutedDot).toHaveClass('eval-step-scatter-dot--muted')
      expect(mutedDot).toHaveAttribute('data-step-bar-muted', 'true')
      expect(activeErrDot).not.toHaveClass('eval-step-scatter-dot--muted')
      expect(activeErrDot).not.toHaveAttribute('data-step-bar-muted')
      bubbleView.unmount()

      // StepsBarcode dims non-matching failed slots as well
      const barcodeView = renderWithContexts(StepsBarcode, {
        variant: 'right',
        stepCount: 3,
        maxSteps: 3,
        steps,
        matchedStepIDs,
        runColor: '#68a5d5',
      })
      const pills = barcodeView.container.querySelectorAll('button.seg-pill')
      expect(pills[0]).toHaveClass('seg-pill--err-muted')
      expect(pills[1]).toHaveClass('seg-pill--err')
      expect(pills[1]).not.toHaveClass('seg-pill--err-muted')
      barcodeView.unmount()
    } finally {
      view?.unmount()
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('plots all multi-repeat single-run Steps with distinct palette series, right-aligned legend, collapsed shared fields, and unboxed hover rows while scoping selected repeats to runColor', async () => {
    const widthSpy = vi
      .spyOn(HTMLElement.prototype, 'clientWidth', 'get')
      .mockReturnValue(360)
    const heightSpy = vi
      .spyOn(HTMLElement.prototype, 'clientHeight', 'get')
      .mockReturnValue(168)
    const offsetWidthSpy = vi
      .spyOn(HTMLElement.prototype, 'offsetWidth', 'get')
      .mockReturnValue(360)
    const offsetHeightSpy = vi
      .spyOn(HTMLElement.prototype, 'offsetHeight', 'get')
      .mockReturnValue(168)

    try {
      const baseRun = makeDetailRun()
      const baseCase = baseRun.cases[0]!
      const baseStep = baseCase.results[0]!.steps[0]!
      const repeatRun: EvalRunDetail = {
        ...baseRun,
        cases: [
          {
            ...baseCase,
            hasError: true,
            results: [
              {
                ...baseCase.results[0]!,
                id: 'rep-1',
                repeatIndex: 0,
                hasError: true,
                status: 'failed',
                grades: [
                  {
                    ...baseCase.results[0]!.grades[0]!,
                    id: 'rep-1-g',
                    passed: false,
                    score: 0,
                  },
                ],
                steps: [
                  {
                    ...baseStep,
                    id: 'r1-s1',
                    ordinal: 0,
                    name: 'alpha_tool',
                    hasError: true,
                    errorMessage: 'alpha timeout',
                    duration: 2_000_000_000n,
                    input: { kind: 'string', value: 'shared step prompt' },
                    output: { kind: 'string', value: 'alpha failed output' },
                    extras: null,
                    totalTokens: 3_000n,
                    inputTokens: 2_000n,
                    outputTokens: 1_000n,
                  },
                  {
                    ...baseStep,
                    id: 'r1-s2',
                    ordinal: 1,
                    name: 'alpha_finish',
                    hasError: false,
                    errorMessage: null,
                    duration: 1_000_000_000n,
                    input: { kind: 'string', value: 'finish prompt' },
                    output: { kind: 'string', value: 'alpha done' },
                    extras: null,
                    totalTokens: 1_200n,
                    inputTokens: 800n,
                    outputTokens: 400n,
                  },
                ],
              },
              {
                ...baseCase.results[0]!,
                id: 'rep-2',
                repeatIndex: 1,
                hasError: false,
                status: 'passed',
                grades: [
                  {
                    ...baseCase.results[0]!.grades[0]!,
                    id: 'rep-2-g',
                    passed: true,
                    score: 1,
                  },
                ],
                steps: [
                  {
                    ...baseStep,
                    id: 'r2-s1',
                    ordinal: 0,
                    name: 'beta_tool',
                    hasError: false,
                    errorMessage: null,
                    duration: 2_000_000_000n,
                    input: { kind: 'string', value: 'shared step prompt' },
                    output: { kind: 'string', value: 'beta ok output' },
                    extras: null,
                    totalTokens: 1_800n,
                    inputTokens: 1_200n,
                    outputTokens: 600n,
                  },
                  {
                    ...baseStep,
                    id: 'r2-s2',
                    ordinal: 1,
                    name: 'beta_finish',
                    hasError: false,
                    errorMessage: null,
                    duration: 1_000_000_000n,
                    input: { kind: 'string', value: 'finish prompt' },
                    output: { kind: 'string', value: 'beta done' },
                    extras: null,
                    totalTokens: 900n,
                    inputTokens: 600n,
                    outputTokens: 300n,
                  },
                ],
              },
            ],
          },
        ],
      }

      const repeatView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(repeatRun, '#68a5d5'),
      })
      const stepsSection =
        repeatView.container.querySelector<HTMLElement>('.eval-steps-body')!

      expect(
        within(stepsSection).queryByRole('radiogroup', { name: 'Attempt' })
      ).toBeNull()
      expect(stepsSection.querySelector('.eval-step-chart__legend')).toBeNull()
      expect(
        stepsSection.querySelector('.eval-step-chart__y-gutter')
      ).toBeNull()

      expect(
        stepsSection.querySelector('[data-step-bar="run-1:r1-s1"]')
      ).toHaveClass('eval-step-scatter-dot--error')
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:r2-s1"]')
      ).toHaveClass('eval-step-scatter-dot')

      expect(stepsSection.querySelector('.compare-step-tinted-card')).toBeNull()

      const stepCard = within(stepsSection).getByRole('group', { name: 'step' })
      expect(stepCard).not.toHaveClass('item-state')
      expect(stepCard.querySelector('.eval-step-metric-table')).toBeNull()
      const stepRows = [
        ...stepCard.querySelectorAll<HTMLElement>('.eval-single-metric-row'),
      ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
      expect(stepRows).toEqual([
        '#1 alpha_tool · model',
        '#2 beta_tool · model',
      ])

      // Shared input and duration collapse cleanly to single DetailProperty rows.
      const sharedInput = within(stepsSection).getByRole('group', {
        name: 'input',
      })
      expect(sharedInput.querySelectorAll('.eval-trial-row')).toHaveLength(0)
      expect(within(sharedInput).getByText('shared step prompt')).toBeVisible()

      const sharedDuration = within(stepsSection).getByRole('group', {
        name: 'duration',
      })
      expect(sharedDuration.querySelectorAll('.eval-trial-row')).toHaveLength(0)
      expect(within(sharedDuration).getByText('2.000 s')).toBeVisible()

      // Differing output renders unboxed hover-only rows with per-row Copy controls.
      const diffOutput = within(stepsSection).getByRole('group', {
        name: 'output',
      })
      expect(diffOutput).not.toHaveClass('item-state')
      const outputRows = diffOutput.querySelectorAll<HTMLElement>(
        '.eval-trial-row.item-state'
      )
      expect(outputRows).toHaveLength(2)
      expect(
        within(outputRows[0]!).getByRole('button', { name: 'Copy #1 output' })
      ).toHaveClass('value-copy--contextual')
      expect(
        within(outputRows[1]!).getByRole('button', { name: 'Copy #2 output' })
      ).toHaveClass('value-copy--contextual')

      // Selecting repeat #2 directly scopes Steps to that single attempt cleanly without #1 dots or trial rows.
      await repeatView.rerender({
        component: EvalStepsBubble,
        componentProps: {
          groups: buildSingleRunStepsGroups(repeatRun, '#68a5d5', 'rep-2'),
          focusedStep: {
            runID: 'run-1',
            caseID: 'case-1',
            resultID: 'rep-2',
            stepID: 'r2-s1',
            nonce: 1,
          },
        },
      })
      expect(
        stepsSection.querySelector('.eval-step-chart__y-gutter')
      ).toBeNull()
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:r2-s1"]')
      ).toHaveClass('eval-step-scatter-dot')
      expect(
        stepsSection.querySelector('[data-step-bar="run-1:r1-s1"]')
      ).toBeNull()
      const singleStepCard = within(stepsSection).getByRole('group', {
        name: 'step',
      })
      expect(singleStepCard.querySelectorAll('.eval-trial-row')).toHaveLength(0)
      expect(within(singleStepCard).getByText('beta_tool')).toBeVisible()

      repeatView.unmount()

      // Long 50-step trajectory plots 49 positive-token scatter dots (omitting unmetered step 2), integer X ticks, and never blocks vertical scroll.
      const manySteps = Array.from({ length: 50 }, (_, idx) => ({
        ...baseStep,
        id: `long-${idx + 1}`,
        ordinal: idx,
        name: `step_${idx + 1}`,
        totalTokens: idx === 1 ? null : 1_000n + BigInt(idx * 100),
        inputTokens: idx === 1 ? null : 700n + BigInt(idx * 50),
        outputTokens: idx === 1 ? null : 300n + BigInt(idx * 50),
        cost: null,
        costCurrency: null,
        hasError: false,
        errorMessage: null,
      }))
      const longRun: EvalRunDetail = {
        ...baseRun,
        cases: [
          {
            ...baseCase,
            hasError: false,
            results: [
              {
                ...baseCase.results[0]!,
                hasError: false,
                errorMessage: null,
                status: 'passed',
                steps: manySteps,
              },
            ],
          },
        ],
      }
      const longView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(longRun),
      })
      const longStepsSection =
        longView.container.querySelector<HTMLElement>('.eval-steps-body')!
      expect(
        longStepsSection.querySelector('.heatmap-scroll--active')
      ).toBeNull()
      expect(
        longStepsSection.querySelectorAll('circle.eval-step-scatter-dot')
      ).toHaveLength(49)
      expect(
        longStepsSection.querySelector('[data-step-bar="run-1:long-2"]')
      ).toBeNull()

      const longXTicks = [
        ...longStepsSection.querySelectorAll('.lc-axis-tick-label'),
      ].map(el => el.textContent?.trim())
      expect(longXTicks).toContain('1')
      expect(longXTicks).toContain('50')

      const plotEl = longStepsSection.querySelector(
        '.eval-step-chart__plot-host'
      )!
      const verticalWheel = new WheelEvent('wheel', {
        deltaY: 120,
        deltaX: 0,
        bubbles: true,
        cancelable: true,
      })
      plotEl.dispatchEvent(verticalWheel)
      expect(verticalWheel.defaultPrevented).toBe(false)
      longView.unmount()

      // Hovering a step on the scatter plot shows .chart-hover-card with <dl class="eval-step-hover-list">, and leaving hides it.
      const twoStepWithEmptyRun: EvalRunDetail = {
        ...baseRun,
        cases: [
          {
            ...baseCase,
            hasError: false,
            results: [
              {
                ...baseCase.results[0]!,
                hasError: false,
                errorMessage: null,
                steps: [
                  {
                    ...baseStep,
                    id: 'populated-1',
                    ordinal: 0,
                    totalTokens: 5_000n,
                    inputTokens: 4_000n,
                    outputTokens: 1_000n,
                    hasError: false,
                  },
                  {
                    ...baseStep,
                    id: 'empty-2',
                    ordinal: 1,
                    kind: 'tool',
                    name: 'noop_tool',
                    totalTokens: null,
                    inputTokens: null,
                    outputTokens: null,
                    cost: null,
                    hasError: false,
                    errorMessage: null,
                  },
                ],
              },
            ],
          },
        ],
      }
      const tooltipView = renderWithContexts(EvalStepsBubble, {
        groups: buildSingleRunStepsGroups(twoStepWithEmptyRun),
      })
      const hoverHost = document.querySelector<HTMLElement>(
        '.eval-step-chart .eval-step-chart__plot-host'
      )!
      expect(hoverHost).not.toBeNull()
      await fireEvent.pointerEnter(hoverHost, {
        clientX: 124,
        clientY: 24,
      })
      await waitFor(() => {
        const hoverCard = document.querySelector('.chart-hover-card')
        expect(hoverCard).not.toBeNull()
        expect(
          hoverCard?.querySelector('dl.eval-step-hover-list')
        ).not.toBeNull()
        expect(hoverCard).toHaveTextContent('Step 1 · gpt-5')
        expect(hoverCard).toHaveTextContent('5,000 (4,000 in / 1,000 out)')
      })
      await fireEvent.pointerLeave(hoverHost)
      await waitFor(() => {
        expect(document.querySelector('.chart-hover-card')).toBeNull()
      })
      tooltipView.unmount()
    } finally {
      widthSpy.mockRestore()
      heightSpy.mockRestore()
      offsetWidthSpy.mockRestore()
      offsetHeightSpy.mockRestore()
    }
  })

  it('supports keyboard tagging, noteDraftDirty protection across SSE updates, canonical export exclusion, and experiment-scope run summaries', async () => {
    const run = makeDetailRun()
    const annotatedRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...run.cases[0]!,
          localTags: ['flaky'],
          localNote: 'Initial server note',
        },
        run.cases[1]!,
      ],
    }
    let currentTags = ['flaky']
    let currentNote: string | null = 'Initial server note'
    let tagErr: string | null = null
    let noteErr: string | null = null

    const onAddTag = vi.fn(async (_target, tag: string) => {
      currentTags = [...currentTags, tag]
      return true
    })
    const onRemoveTag = vi.fn(async (_target, tag: string) => {
      currentTags = currentTags.filter(t => t !== tag)
      return true
    })
    const onSaveNote = vi.fn(async (_target, note: string) => {
      currentNote = note || null
      return true
    })
    const onClearErrors = vi.fn(() => {
      tagErr = null
      noteErr = null
    })

    const selection = resolveEvalSelection(annotatedRun, 'case:case-1')!
    const annotations = {
      getState: () => ({
        tags: currentTags,
        note: currentNote,
        tagPending: false,
        notePending: false,
        tagError: tagErr,
        noteError: noteErr,
      }),
      suggestions: [
        { tag: 'bad grader', count: 5 },
        { tag: 'follow up', count: 3 },
      ],
      onAddTag,
      onRemoveTag,
      onSaveNote,
      onClearErrors,
    }

    const view = renderWithContexts(EvalDetails, {
      selection,
      run: annotatedRun,
      loading: false,
      annotations,
    })

    const annotationsTable = screen.getByRole('table', {
      name: 'Local annotations',
    })
    expect(within(annotationsTable).getByText('flaky')).toBeVisible()
    for (const card of annotationsTable.querySelectorAll(
      '.detail-property__card'
    )) {
      expect(card).not.toHaveClass('item-state')
    }
    const noteInput = within(annotationsTable).getByRole('textbox', {
      name: 'Local triage note',
    }) as HTMLTextAreaElement
    expect(noteInput.value).toBe('Initial server note')
    expect(noteInput).toHaveAttribute('placeholder', 'Add a note...')

    // Canonical Copy payload excludes mutable local tags and notes.
    expect(serializeEvalSelectionJSON(selection)).not.toContain('flaky')
    expect(serializeEvalSelectionJSON(selection)).not.toContain(
      'Initial server note'
    )

    // Keyboard tagging: open composer, add tag with Enter, pick suggestion, remove with Backspace, close with Escape.
    await fireEvent.click(
      within(annotationsTable).getByRole('button', { name: 'add tag' })
    )
    const tagInput = within(annotationsTable).getByRole('textbox', {
      name: 'Add local tag',
    }) as HTMLInputElement
    await fireEvent.input(tagInput, { target: { value: ' Retry  Spike ' } })
    await fireEvent.keyDown(tagInput, { key: 'Enter' })
    expect(onAddTag).toHaveBeenCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      'retry spike'
    )

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection,
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })

    await fireEvent.keyDown(tagInput, { key: 'ArrowDown' })
    await fireEvent.keyDown(tagInput, { key: 'Enter' })
    expect(onAddTag).toHaveBeenLastCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      'bad grader'
    )

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection,
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })

    // Empty input + Backspace removes last tag.
    expect(tagInput.value).toBe('')
    await fireEvent.keyDown(tagInput, { key: 'Backspace' })
    expect(onRemoveTag).toHaveBeenCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      'bad grader'
    )

    await fireEvent.keyDown(tagInput, { key: 'Escape' })
    expect(
      within(annotationsTable).queryByRole('textbox', { name: 'Add local tag' })
    ).toBeNull()

    // Clean note renders zero Discard/Apply buttons, and stray whitespace normalizes on blur without saving.
    expect(
      within(annotationsTable).queryByRole('button', {
        name: 'Discard note changes',
      })
    ).toBeNull()
    expect(
      within(annotationsTable).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()

    await fireEvent.focus(noteInput)
    await fireEvent.input(noteInput, {
      target: { value: '  Initial server note  ' },
    })
    expect(
      within(annotationsTable).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()
    await fireEvent.blur(noteInput)
    expect(noteInput.value).toBe('Initial server note')
    expect(onSaveNote).not.toHaveBeenCalled()

    // noteDraftDirty preserves in-progress note typing when SSE/rerender pushes new server props.
    await fireEvent.input(noteInput, {
      target: { value: 'Drafting investigation note...' },
    })
    expect(
      within(annotationsTable).getByRole('button', {
        name: 'Discard note changes',
      })
    ).toBeEnabled()
    expect(
      within(annotationsTable).getByRole('button', { name: 'Apply note' })
    ).toBeEnabled()

    currentNote = 'Server background update'
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          ...selection,
          evalCase: {
            ...selection.evalCase,
            localNote: 'Server background update',
          },
        },
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })
    expect(noteInput.value).toBe('Drafting investigation note...')

    // Enter commits note and hides Discard/Apply once saved props arrive.
    await fireEvent.keyDown(noteInput, { key: 'Enter' })
    expect(onSaveNote).toHaveBeenCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      'Drafting investigation note...'
    )
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection,
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })
    expect(
      within(annotationsTable).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()
    expect(within(annotationsTable).queryByText('saved')).toBeNull()

    // Editing back to baseline hides Discard/Apply immediately without clicking.
    await fireEvent.input(noteInput, { target: { value: 'Temporary edit' } })
    expect(
      within(annotationsTable).getByRole('button', { name: 'Apply note' })
    ).toBeEnabled()
    await fireEvent.input(noteInput, {
      target: { value: 'Drafting investigation note...' },
    })
    expect(
      within(annotationsTable).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()

    // Shift+Enter does not commit, multiline Ctrl+Enter saves, and IME composing Enter is ignored.
    await fireEvent.keyDown(noteInput, { key: 'Enter', isComposing: true })
    expect(onSaveNote).toHaveBeenCalledTimes(1)
    await fireEvent.keyDown(noteInput, { key: 'Enter', shiftKey: true })
    expect(onSaveNote).toHaveBeenCalledTimes(1)
    await fireEvent.input(noteInput, {
      target: { value: 'Line one\nLine two' },
    })
    expect(annotationsTable.querySelector('.eval-note-row')).toHaveClass(
      'eval-note-row--multiline'
    )
    await fireEvent.keyDown(noteInput, { key: 'Enter', ctrlKey: true })
    expect(onSaveNote).toHaveBeenLastCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      'Line one\nLine two'
    )
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection,
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })

    // Over-limit client error keeps Discard enabled, disables Apply, and Discard reverts to baseline.
    await fireEvent.input(noteInput, { target: { value: 'x'.repeat(2005) } })
    expect(within(annotationsTable).getByRole('alert')).toHaveTextContent(
      'Notes must be 2000 characters or fewer.'
    )
    expect(
      within(annotationsTable).getByRole('button', {
        name: 'Discard note changes',
      })
    ).toBeEnabled()
    expect(
      within(annotationsTable).getByRole('button', { name: 'Apply note' })
    ).toBeDisabled()
    await fireEvent.click(
      within(annotationsTable).getByRole('button', {
        name: 'Discard note changes',
      })
    )
    expect(noteInput.value).toBe('Line one\nLine two')
    expect(
      within(annotationsTable).queryByRole('button', { name: 'Apply note' })
    ).toBeNull()

    // Clearing note to whitespace is dirty, does NOT auto-save on blur, and commits via Apply or Enter.
    await fireEvent.input(noteInput, { target: { value: '   ' } })
    expect(
      within(annotationsTable).getByRole('button', { name: 'Apply note' })
    ).toBeEnabled()
    await fireEvent.blur(noteInput)
    expect(onSaveNote).toHaveBeenCalledTimes(2)
    await fireEvent.click(
      within(annotationsTable).getByRole('button', { name: 'Apply note' })
    )
    expect(onSaveNote).toHaveBeenLastCalledWith(
      {
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      },
      ''
    )

    // FieldErrorMessage surfaces server validation error.
    noteErr = 'Notes must be 2000 characters or fewer.'
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection,
        run: annotatedRun,
        loading: false,
        annotations: { ...annotations },
      },
    })
    expect(within(annotationsTable).getByRole('alert')).toHaveTextContent(
      'Notes must be 2000 characters or fewer.'
    )

    // Summary-only run (selection === null, run !== null) binds experiment scope.
    const expOnlyRun: EvalRunDetail = {
      ...annotatedRun,
      id: 'run-summary-only',
      name: 'summary-only',
      cases: [],
      localTags: ['baseline'],
      localNote: 'Run summary note',
    }
    const expAddTag = vi.fn(async () => true)
    onClearErrors.mockClear()
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: null,
        run: expOnlyRun,
        loading: false,
        annotations: {
          getState: () => ({
            tags: ['baseline'],
            note: 'Run summary note',
            tagPending: false,
            notePending: false,
            tagError: null,
            noteError: null,
          }),
          onAddTag: expAddTag,
          onClearErrors,
        },
      },
    })
    await waitFor(() =>
      expect(onClearErrors).toHaveBeenCalledWith({
        scopeKind: 'case',
        evaluation: 'orca-bench-rca',
        scopeKey: 'checkout-500',
      })
    )
    await fireEvent.click(screen.getByRole('button', { name: 'add tag' }))
    const expTagInput = screen.getByRole('textbox', { name: 'Add local tag' })
    await fireEvent.input(expTagInput, { target: { value: 'candidate' } })
    await fireEvent.keyDown(expTagInput, { key: 'Enter' })
    expect(expAddTag).toHaveBeenCalledWith(
      { scopeKind: 'experiment', evaluation: '', scopeKey: 'run-summary-only' },
      'candidate'
    )

    view.unmount()
  })

  it('renders case output, target, and input markdown without Show more clamping while keeping valid JSON foldable', async () => {
    const baseRun = makeDetailRun()
    const mdOutput = [
      '# Root Cause',
      '',
      'Observed `503` spikes in `checkout-api`:',
      '',
      '- **Max pool**: 32 connections',
      '- **Mitigation**: increase idle timeout',
    ].join('\n')
    const mdTarget = '**Expected**: pool exhaustion mitigation'
    const nestedJsonInput = '{"request":{"filters":{"service":"checkout"}}}'

    const runWithFormattedCase: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseRun.cases[0]!,
          input: { kind: 'string', value: nestedJsonInput },
          target: { kind: 'string', value: mdTarget },
          results: [
            {
              ...baseRun.cases[0]!.results[0]!,
              output: { kind: 'string', value: mdOutput },
            },
          ],
        },
      ],
    }

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(runWithFormattedCase, 'case:case-1'),
      loading: false,
    })

    const caseFields = screen.getByRole('table', { name: 'Test case fields' })
    const outputGroup = within(caseFields).getByRole('group', {
      name: 'output',
    })
    const targetGroup = within(caseFields).getByRole('group', {
      name: 'target',
    })
    const inputGroup = within(caseFields).getByRole('group', {
      name: 'input',
    })

    expect(
      outputGroup.querySelector('.markdown-text [role="heading"]')
    ).toHaveTextContent('Root Cause')
    expect(
      outputGroup.querySelector('.detail-pair__value--clamped-block')
    ).toBeNull()
    expect(outputGroup.querySelector('.detail-pair__value--clamped')).toBeNull()
    expect(
      within(outputGroup).queryByRole('button', { name: 'Show more' })
    ).toBeNull()
    expect(outputGroup).toHaveTextContent('Max pool')
    expect(outputGroup).toHaveTextContent('32 connections')

    expect(
      targetGroup.querySelector('.markdown-text strong')
    ).toHaveTextContent('Expected')

    // Valid nested JSON in input keeps JsonEditor and Collapse/Expand controls intact.
    expect(inputGroup.querySelector('.markdown-text')).toBeNull()
    const inputEditor = jsonEditorView(inputGroup)
    expect(foldedRanges(inputEditor.state).size).toBe(1)
    await fireEvent.click(
      within(inputGroup).getByRole('button', {
        name: 'Expand all input JSON',
      })
    )
    expect(foldedRanges(inputEditor.state).size).toBe(0)

    view.unmount()
  })

  it('formats tool step outputs as monospace preformatted blocks and model step outputs as Markdown while preserving JSON folding', async () => {
    const cliTable = [
      'POD              READY   STATUS    RESTARTS',
      'checkout-7d9b    1/1     Running   0',
      'checkout-8a1c    0/1     OOMKill   4',
    ].join('\n')
    const modelProse = [
      '## Next Investigation Step',
      '',
      'Found OOMKill on `checkout-8a1c`:',
      '',
      '- Check memory limits',
    ].join('\n')
    const nestedToolJson =
      '{"pods":[{"name":"checkout-8a1c","status":{"oom":true}}]}'

    const baseRun = makeDetailRun()
    const runWithFormattedSteps: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseRun.cases[0]!,
          results: [
            {
              ...baseRun.cases[0]!.results[0]!,
              steps: [
                {
                  ...baseRun.cases[0]!.results[0]!.steps[0]!,
                  id: 'st-model-md',
                  ordinal: 0,
                  kind: 'model',
                  name: 'gpt-5',
                  output: { kind: 'string', value: modelProse },
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'reasoning_content',
                        value: {
                          kind: 'string',
                          value: 'Inspect pod status before scaling.',
                        },
                      },
                    ],
                  },
                },
                {
                  ...baseRun.cases[0]!.results[0]!.steps[1]!,
                  id: 'st-tool-pre',
                  ordinal: 1,
                  kind: 'tool',
                  name: 'kubectl_get_pods',
                  output: { kind: 'string', value: cliTable },
                },
                {
                  ...baseRun.cases[0]!.results[0]!.steps[1]!,
                  id: 'st-tool-json',
                  ordinal: 2,
                  kind: 'tool',
                  name: 'kubectl_json',
                  output: { kind: 'string', value: nestedToolJson },
                },
              ],
            },
          ],
        },
      ],
    }

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(
        runWithFormattedSteps,
        'case:case-1:step:st-model-md'
      ),
      loading: false,
    })

    const heading = document.querySelector<HTMLElement>(
      '.detail-bubble__heading'
    )!
    expect(heading).toHaveTextContent('Step 1')
    const stepFields = screen.getByRole('table', {
      name: 'Selected step fields',
    })
    const stepGroup = within(stepFields).getByRole('group', { name: 'model' })
    expect(stepGroup).toHaveTextContent('gpt-5')

    const modelOutGroup = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(modelOutGroup.querySelector('.markdown-text')).not.toBeNull()
    expect(
      modelOutGroup.querySelector('.markdown-text [role="heading"]')
    ).toHaveTextContent('Next Investigation Step')
    expect(
      within(stepFields).getByRole('group', { name: 'reasoning_content' })
        .textContent
    ).toContain('Inspect pod status before scaling.')

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(
          runWithFormattedSteps,
          'case:case-1:step:st-tool-pre'
        ),
        loading: false,
      },
    })
    expect(heading).toHaveTextContent('Step 2')
    const toolOutGroup = within(stepFields).getByRole('group', {
      name: 'output',
    })
    const preBlock = toolOutGroup.querySelector('pre.attribute-value__pre')
    expect(preBlock).not.toBeNull()
    expect(preBlock?.querySelector('code')?.textContent).toBe(cliTable)
    expect(toolOutGroup.querySelector('.markdown-text')).toBeNull()

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(
          runWithFormattedSteps,
          'case:case-1:step:st-tool-json'
        ),
        loading: false,
      },
    })
    expect(heading).toHaveTextContent('Step 3')
    const jsonToolGroup = within(stepFields).getByRole('group', {
      name: 'output',
    })
    expect(jsonToolGroup.querySelector('pre.attribute-value__pre')).toBeNull()
    expect(foldedRanges(jsonEditorView(jsonToolGroup).state).size).toBe(1)

    view.unmount()
  })

  it('renders Single-Run k > 1 differing step metrics cleanly inside EvalStepsBubble with dynamic cached and reasoning values', async () => {
    const baseRun = makeDetailRun()
    const baseCase = baseRun.cases[0]!
    const baseStep = baseCase.results[0]!.steps[0]!
    const multiMetricRun: EvalRunDetail = {
      ...baseRun,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseCase.results[0]!,
              id: 'rep-1',
              repeatIndex: 0,
              hasError: true,
              steps: [
                {
                  ...baseStep,
                  id: 'r1-s1',
                  ordinal: 0,
                  duration: 1_200_000_000n,
                  inputTokens: 400n,
                  outputTokens: 100n,
                  cacheTokens: 0n,
                  reasoningTokens: 0n,
                  totalTokens: 500n,
                  cost: 0.012,
                  hasError: true,
                  errorMessage: 'retry',
                },
              ],
            },
            {
              ...baseCase.results[0]!,
              id: 'rep-2',
              repeatIndex: 1,
              hasError: false,
              steps: [
                {
                  ...baseStep,
                  id: 'r2-s1',
                  ordinal: 0,
                  duration: 2_500_000_000n,
                  inputTokens: 900n,
                  outputTokens: 300n,
                  cacheTokens: 150n,
                  reasoningTokens: 80n,
                  totalTokens: 1_200n,
                  cost: 0.031,
                  hasError: false,
                  errorMessage: null,
                },
              ],
            },
          ],
        },
      ],
    }

    const view = renderWithContexts(EvalStepsBubble, {
      groups: buildSingleRunStepsGroups(multiMetricRun),
    })
    const stepsSection =
      view.container.querySelector<HTMLElement>('.eval-steps-body')!

    const tokensGroup = within(stepsSection).getByRole('group', {
      name: 'tokens',
    })
    expect(tokensGroup).not.toHaveClass('item-state')
    expect(tokensGroup.querySelector('table')).toBeNull()
    const tokenRows = [
      ...tokensGroup.querySelectorAll<HTMLElement>('.eval-single-metric-row'),
    ].map(row => row.textContent?.replace(/\s+/g, ' ').trim())
    expect(tokenRows).toEqual([
      '#1 500 (400 in / 100 out)',
      '#2 1,200 (900 in / 300 out / 150 cached / 80 reasoning)',
    ])

    const durationGroup = within(stepsSection).getByRole('group', {
      name: 'duration',
    })
    expect(durationGroup).not.toHaveClass('item-state')
    expect(durationGroup.querySelector('table')).toBeNull()
    expect(within(durationGroup).getByText('1.200 s')).toBeVisible()
    expect(within(durationGroup).getByText('2.500 s')).toBeVisible()

    const costGroup = within(stepsSection).getByRole('group', { name: 'cost' })
    expect(costGroup).not.toHaveClass('item-state')
    expect(costGroup.querySelector('table')).toBeNull()
    expect(within(costGroup).getByText('$0.0120')).toBeVisible()
    expect(within(costGroup).getByText('$0.0310')).toBeVisible()

    view.unmount()
  })

  it('hides redundant type labels on top-level fields, test case metadata, and step extras', async () => {
    const base = makeDetailRun()
    const runWithStep = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          metadata: {
            kind: 'map' as const,
            value: [
              { key: 'env', value: { kind: 'string' as const, value: 'prod' } },
            ],
          },
          results: [
            {
              ...base.cases[0]!.results[0]!,
              errorMessage: 'case boom',
              hasError: true,
              steps: [
                {
                  ...base.cases[0]!.results[0]!.steps[0]!,
                  kind: null,
                  errorMessage: 'step boom',
                  hasError: true,
                  extras: {
                    kind: 'string' as const,
                    value: 'step-extra-val',
                  },
                },
              ],
            },
          ],
        },
      ],
    }

    const view = renderWithContexts(EvalDetails, {
      selection: {
        kind: 'case',
        run: runWithStep,
        evalCase: runWithStep.cases[0]!,
        caseIndex: 0,
      },
    })

    const fieldsTable = screen.getByRole('table', { name: 'Test case fields' })
    for (const key of ['error_message', 'input', 'output', 'target']) {
      const row = fieldsTable.querySelector(`tr[data-field="${key}"]`)
      expect(row).not.toBeNull()
      expect(row?.querySelector('.detail-property__type')).toBeNull()
    }

    const metaTable = screen.getByRole('table', { name: 'Test case metadata' })
    const metaEnvRow = metaTable.querySelector('tr[data-field="env"]')
    expect(metaEnvRow).not.toBeNull()
    expect(metaEnvRow?.querySelector('.detail-property__type')).toBeNull()

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          kind: 'step',
          run: runWithStep,
          evalCase: runWithStep.cases[0]!,
          caseIndex: 0,
          result: runWithStep.cases[0]!.results[0]!,
          repeatIndex: 0,
          step: runWithStep.cases[0]!.results[0]!.steps[0]!,
          stepIndex: 0,
        },
      },
    })
    const stepFields = await screen.findByRole('table', {
      name: 'Selected step fields',
    })
    expect(
      within(stepFields).getByRole('group', { name: 'step' })
    ).toBeVisible()
    for (const key of ['error_message', 'input', 'output']) {
      const row = stepFields.querySelector(`tr[data-field="${key}"]`)
      expect(row).not.toBeNull()
      expect(row?.querySelector('.detail-property__type')).toBeNull()
    }
    const extrasRow = stepFields.querySelector('tr[data-field="extras"]')
    expect(extrasRow).not.toBeNull()
    expect(extrasRow?.querySelector('.detail-property__type')).toBeNull()

    view.unmount()
  })

  it('drops status and error dots in EvalDetails while tinting failing badges, failing grader scores, and error_message text in error colour', async () => {
    const base = makeDetailRun()
    const failingRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          hasError: false,
          results: [
            {
              ...base.cases[0]!.results[0]!,
              id: 'res-fail',
              hasError: false,
              errorMessage: null,
              grades: [
                {
                  ...base.cases[0]!.results[0]!.grades[0]!,
                  id: 'g-fail',
                  name: 'reward',
                  passed: false,
                  score: 0,
                },
                {
                  ...base.cases[0]!.results[0]!.grades[1]!,
                  id: 'g-pass',
                  name: 'evidence',
                  passed: true,
                  score: 1,
                },
              ],
              steps: [
                {
                  ...base.cases[0]!.results[0]!.steps[0]!,
                  id: 'st-fail',
                  ordinal: 0,
                  hasError: true,
                  errorMessage: 'single-run step boom',
                },
              ],
            },
          ],
        },
      ],
    }

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(failingRun, 'case:case-1'),
    })

    // Case selection omits header repeat/score clutter (.eval-details__meta) and colours grader scores by semantic outcome.
    expect(document.querySelector('.eval-details__meta')).toBeNull()
    expect(document.querySelector('.eval-details__subtitle')).toBeNull()

    // Graders section: zero .eval-dot; failing score uses --fail and passing uses --pass without text-subtle dimming.
    const gradersSection = screen.getByRole('region', { name: 'Graders' })
    expect(gradersSection.querySelectorAll('.eval-dot')).toHaveLength(0)
    const graderScores = [
      ...gradersSection.querySelectorAll<HTMLElement>(
        '.eval-grader-row__score'
      ),
    ]
    expect(graderScores).toHaveLength(2)
    expect(graderScores[0]).toHaveClass('eval-grader-row__score--fail')
    expect(graderScores[0]!.querySelector('.text-subtle')).toBeNull()
    expect(graderScores[1]).toHaveClass('eval-grader-row__score--pass')
    expect(graderScores[1]!.querySelector('.text-subtle')).toBeNull()
    expect(graderScores[1]).toHaveTextContent('1.00 (Pass)')

    // Single-run k=1 step error_message: no .detail-property__error-dot and value uses --color-error.
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(failingRun, 'case:case-1:step:st-fail'),
      },
    })
    const stepFields = await screen.findByRole('table', {
      name: 'Selected step fields',
    })
    const stepErrRow = stepFields.querySelector<HTMLElement>(
      'tr[data-field="error_message"]'
    )!
    expect(stepErrRow.querySelector('.detail-property__error-dot')).toBeNull()
    expect(
      stepErrRow.style.getPropertyValue('--detail-property-value-color')
    ).toBe('var(--color-error)')

    view.unmount()

    // Case error_message: no .detail-property__error-dot and value uses --color-error.
    const erroredCaseRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          hasError: true,
          results: [
            {
              ...base.cases[0]!.results[0]!,
              id: 'res-err',
              hasError: true,
              errorMessage: 'case failed loudly',
            },
          ],
        },
      ],
    }
    const erroredView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(erroredCaseRun, 'case:case-1'),
    })
    const fieldsTable = screen.getByRole('table', { name: 'Test case fields' })
    const errRow = fieldsTable.querySelector<HTMLElement>(
      'tr[data-field="error_message"]'
    )!
    expect(errRow.querySelector('.detail-property__error-dot')).toBeNull()
    expect(errRow.style.getPropertyValue('--detail-property-value-color')).toBe(
      'var(--color-error)'
    )
    erroredView.unmount()

    // Single-run k>1 step error_message keeps attempt gutter .eval-dot, drops .eval-trial-error-dot, and renders text-error.
    const multiRepeatRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          hasError: true,
          results: [
            {
              ...base.cases[0]!.results[0]!,
              id: 'rep-1',
              repeatIndex: 0,
              steps: [
                {
                  ...base.cases[0]!.results[0]!.steps[0]!,
                  id: 'rep-1-s0',
                  ordinal: 0,
                  hasError: true,
                  errorMessage: 'repeat #1 step failed',
                },
              ],
            },
            {
              ...base.cases[0]!.results[0]!,
              id: 'rep-2',
              repeatIndex: 1,
              steps: [
                {
                  ...base.cases[0]!.results[0]!.steps[0]!,
                  id: 'rep-2-s0',
                  ordinal: 0,
                  hasError: false,
                  errorMessage: null,
                },
              ],
            },
          ],
        },
      ],
    }

    const repeatView = renderWithContexts(EvalStepsBubble, {
      groups: buildSingleRunStepsGroups(multiRepeatRun),
    })
    const repeatStepFields = await screen.findByRole('table', {
      name: 'Selected step fields',
    })
    const repeatErrGroup = within(repeatStepFields).getByRole('group', {
      name: 'error_message',
    })
    expect(repeatErrGroup.querySelector('.eval-trial-error-dot')).toBeNull()
    expect(
      repeatErrGroup.querySelector('.eval-trial-row__gutter .eval-dot')
    ).not.toBeNull()
    const repeatErrMsg =
      repeatErrGroup.querySelector<HTMLElement>('.text-error')
    expect(repeatErrMsg).not.toBeNull()
    expect(repeatErrMsg).toHaveTextContent('repeat #1 step failed')
    repeatView.unmount()

    // Multi-repeat mixed case (k=3, 1/3 pass -> warn) omits ×3 / score from PaneHeader and applies --warn on reward score.
    const partialRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          hasError: false,
          results: [0, 1, 2].map(repeatIndex => ({
            ...base.cases[0]!.results[0]!,
            id: `partial-r-${repeatIndex}`,
            repeatIndex,
            ordinal: repeatIndex,
            status: repeatIndex === 0 ? 'passed' : 'failed',
            hasError: false,
            errorMessage: null,
            grades: [
              {
                ...base.cases[0]!.results[0]!.grades[0]!,
                id: `partial-g-${repeatIndex}`,
                name: 'reward',
                passed: repeatIndex === 0,
                score: repeatIndex === 0 ? 1 : 0,
              },
            ],
          })),
        },
      ],
    }
    const partialView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(partialRun, 'case:case-1'),
    })
    expect(document.querySelector('.eval-details__meta')).toBeNull()
    expect(screen.queryByText(/×3/)).toBeNull()
    const partialReward = screen
      .getByRole('region', { name: 'Graders' })
      .querySelector<HTMLElement>('.eval-grader-row__score')!
    expect(partialReward).toHaveClass('eval-grader-row__score--warn')
    expect(partialReward).toHaveTextContent('0.33 (1/3 pass)')
    partialView.unmount()
  })

  it('folds shared leading prompt boilerplate on Result input while copying the complete fullInput verbatim', async () => {
    const sharedPreamble =
      '<instructions>\nYou are an oncall site reliability engineer investigating production regressions.\nCheck service metrics, traces, and logs carefully before proposing a root cause.\n</instructions>\n\n'
    const fullCase1Input = `${sharedPreamble}Investigate elevated 502 responses on checkout-api after deploy v42.`
    const fullCase2Input = `${sharedPreamble}Investigate Redis connection pool timeouts in billing-worker.`

    const base = makeDetailRun()
    const runWithSharedPrompt: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...base.cases[0]!,
          id: 'case-1',
          input: { kind: 'string', value: fullCase1Input },
        },
        {
          ...base.cases[0]!,
          id: 'case-2',
          name: 'billing-worker-timeouts',
          input: { kind: 'string', value: fullCase2Input },
          inputPreview: fullCase2Input.slice(0, 260),
        },
      ],
    }

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(runWithSharedPrompt, 'case:case-1'),
      loading: false,
    })
    const inputGroup = screen.getByRole('group', { name: 'input' })
    const toggle = within(inputGroup).getByRole('button', {
      name: 'Shared prompt context',
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(
      within(inputGroup).getByText(
        'Investigate elevated 502 responses on checkout-api after deploy v42.'
      )
    ).toBeVisible()
    expect(
      within(inputGroup).queryByText(
        /You are an oncall site reliability engineer/
      )
    ).toBeNull()

    await fireEvent.click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(inputGroup).getByText(
        /You are an oncall site reliability engineer/
      )
    ).toBeVisible()

    // Copy button on input always copies the complete unsplit fullCase1Input string.
    await fireEvent.click(
      within(inputGroup).getByRole('button', { name: 'Copy input' })
    )
    expect(copyText).toHaveBeenCalledWith(fullCase1Input)

    view.unmount()
  })

  it('renders peer Step and Tool calls DetailBubbles with DisclosureSignalCard for multi-tool turns, clean Tool call table for single-tool turns, and toolSteps JSON export', async () => {
    const base = makeDetailRun()
    const baseCase = base.cases[0]!
    const baseRes = baseCase.results[0]!
    const baseModel = baseRes.steps[0]!
    const baseTool = baseRes.steps[1]!

    // Multi-tool turn: 3 parallel calls (#1 ok revealed, #2 ok collapsed with query preview, #3 failed revealed).
    const multiToolRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              turnCount: 2,
              turnMask: 'Ea',
              steps: [
                {
                  ...baseModel,
                  id: 'm-turn-1',
                  ordinal: 0,
                  input: null,
                  output: null,
                  payloadsLoaded: false,
                  extras: {
                    kind: 'map',
                    value: [
                      {
                        key: 'reasoning_content',
                        value: {
                          kind: 'string',
                          value: 'Need traces, metrics, and pod logs',
                        },
                      },
                    ],
                  },
                },
                {
                  ...baseTool,
                  id: 't-turn-1c',
                  ordinal: 3,
                  turnStepID: 'm-turn-1',
                  parentStepID: 'm-turn-1',
                  name: 'kubectl_logs',
                  status: 'error',
                  errorMessage: 'pod log stream timed out',
                  hasError: true,
                  input: null,
                  output: null,
                  payloadsLoaded: false,
                  traceId: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
                  spanId: 'bbbbbbbbbbbbbbbb',
                  extras: {
                    kind: 'map',
                    value: [
                      { key: 'exit_code', value: { kind: 'int64', value: 1n } },
                    ],
                  },
                },
                {
                  ...baseTool,
                  id: 't-turn-1a',
                  ordinal: 1,
                  turnStepID: 'm-turn-1',
                  parentStepID: 'm-turn-1',
                  name: 'bash',
                  status: 'ok',
                  errorMessage: null,
                  hasError: false,
                  input: {
                    kind: 'map',
                    value: [
                      {
                        key: 'command',
                        value: {
                          kind: 'string',
                          value: 'kubectl get pods -n prod\n| head -n 5',
                        },
                      },
                    ],
                  },
                  output: { kind: 'string', value: 'checkout-7d9b Running' },
                  payloadsLoaded: true,
                  duration: 250_000_000n,
                  traceId: null,
                  spanId: null,
                  extras: null,
                },
                {
                  ...baseTool,
                  id: 't-turn-1b',
                  ordinal: 2,
                  turnStepID: 'm-turn-1',
                  parentStepID: 'm-turn-1',
                  name: 'search_traces',
                  status: 'ok',
                  errorMessage: null,
                  hasError: false,
                  input: {
                    kind: 'map',
                    value: [
                      {
                        key: 'query',
                        value: {
                          kind: 'string',
                          value: 'service:checkout-api status:error',
                        },
                      },
                    ],
                  },
                  output: { kind: 'string', value: 'span_id=abc123' },
                  payloadsLoaded: true,
                  duration: 180_000_000n,
                  traceId: null,
                  spanId: null,
                  extras: null,
                },
                {
                  ...baseModel,
                  id: 'm-turn-2',
                  ordinal: 4,
                  turnStepID: null,
                  input: { kind: 'string', value: 'Final prompt' },
                  output: { kind: 'string', value: 'All checks done.' },
                  payloadsLoaded: true,
                },
              ],
            },
          ],
        },
      ],
    }

    expect(
      toolStepPreviewDescription(multiToolRun.cases[0]!.results[0]!.steps[2]!)
    ).toBe('{command: "kubectl get pods -n prod | head -n 5"}')
    expect(
      toolStepPreviewDescription(multiToolRun.cases[0]!.results[0]!.steps[3]!)
    ).toBe('{query: "service:checkout-api status:error"}')
    expect(
      toolStepPreviewDescription({
        ...baseTool,
        input: {
          kind: 'map',
          value: [
            { key: 'path', value: { kind: 'string', value: 'src/app.ts' } },
          ],
        },
      })
    ).toBe('{path: "src/app.ts"}')
    expect(
      toolStepPreviewDescription({
        ...baseTool,
        input: { kind: 'string', value: 'kubectl logs checkout-7d9b' },
      })
    ).toBe('kubectl logs checkout-7d9b')

    // Selecting either root or an attached tool step resolves the full unified turn.
    const toolTriggeredSel = resolveEvalSelection(
      multiToolRun,
      'case:case-1:step:t-turn-1c'
    )!
    const onRequestStepDetail = vi.fn()
    const hydratedStepPayloads = new Map<string, EvalStepDetail>()

    const view = renderWithContexts(EvalDetails, {
      selection: toolTriggeredSel,
      hydratedStepPayloads,
      onRequestStepDetail,
      loading: false,
    })

    // Only unhydrated steps (m-turn-1 and t-turn-1c) trigger hydration; t-turn-1a/1b already loaded.
    expect(onRequestStepDetail).toHaveBeenCalledTimes(2)
    expect(onRequestStepDetail).toHaveBeenCalledWith('run-1', 'm-turn-1')
    expect(onRequestStepDetail).toHaveBeenCalledWith('run-1', 't-turn-1c')

    const nextPayloads = new Map<string, EvalStepDetail>([
      [
        'run-1:m-turn-1',
        {
          runID: 'run-1',
          caseID: 'case-1',
          resultID: 'res-1',
          step: {
            ...multiToolRun.cases[0]!.results[0]!.steps[0]!,
            input: { kind: 'string', value: 'Inspect checkout traces' },
            output: { kind: 'string', value: 'Running trace and log checks' },
            payloadsLoaded: true,
          },
        },
      ],
      [
        'run-1:t-turn-1c',
        {
          runID: 'run-1',
          caseID: 'case-1',
          resultID: 'res-1',
          step: {
            ...multiToolRun.cases[0]!.results[0]!.steps[1]!,
            input: {
              kind: 'map',
              value: [
                {
                  key: 'command',
                  value: {
                    kind: 'string',
                    value: 'kubectl logs checkout-7d9b',
                  },
                },
              ],
            },
            output: { kind: 'string', value: 'stream EOF\nretrying...' },
            payloadsLoaded: true,
          },
        },
      ],
    ])
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: toolTriggeredSel,
        hydratedStepPayloads: nextPayloads,
        onRequestStepDetail,
        loading: false,
      },
    })

    const region = screen.getByRole('region', { name: 'Evaluation details' })
    const stepSectionEl = region.querySelector<HTMLElement>(
      '[data-detail-section="detail"]'
    )!
    const toolsSectionEl = region.querySelector<HTMLElement>(
      '[data-detail-section="tools"]'
    )!
    expect(stepSectionEl).not.toBeNull()
    expect(toolsSectionEl).not.toBeNull()
    // Zero nested DetailBubbles inside main Step section.
    expect(
      stepSectionEl.querySelectorAll('.detail-bubble__heading')
    ).toHaveLength(1)
    expect(
      stepSectionEl.querySelector('.detail-bubble__heading')
    ).toHaveTextContent('Step 1')
    expect(
      within(stepSectionEl).getByText('Running trace and log checks')
    ).toBeVisible()
    expect(within(stepSectionEl).getByText('reasoning_content')).toBeVisible()
    expect(stepSectionEl.querySelector('[data-turn-tool-step]')).toBeNull()
    expect(within(region).queryByText('parent_turn')).toBeNull()

    // Bottom peer DetailBubble: "Tool calls [3]" with DisclosureSignalCards.
    const toolsHeading = toolsSectionEl.querySelector<HTMLElement>(
      '.detail-bubble__heading'
    )!
    expect(toolsHeading).toHaveTextContent('Tool calls')
    expect(toolsHeading).toHaveTextContent('[3]')

    const toolSections = [
      ...toolsSectionEl.querySelectorAll<HTMLElement>('[data-turn-tool-step]'),
    ]
    expect(toolSections).toHaveLength(3)

    // #1 ok: revealed by default, with tool icon to the left of the name and plain #1 suffix.
    expect(toolSections[0]).toHaveAttribute('data-turn-tool-step', 't-turn-1a')
    expect(toolSections[0]).toHaveTextContent('bash')
    expect(toolSections[0]).toHaveTextContent('#1')
    expect(toolSections[0]!.textContent).not.toContain('· #1')
    expect(
      toolSections[0]!.querySelector('[aria-label="tool step"] + .truncate')
    ).toHaveTextContent('bash')
    expect(
      within(toolSections[0]!).getByRole('button', { name: /bash/ })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(toolSections[0]!).getByText('checkout-7d9b Running')
    ).toBeVisible()

    // #2 ok: collapsed by default with compact ValueSyntax lead preview, and clicking opens it.
    expect(toolSections[1]).toHaveAttribute('data-turn-tool-step', 't-turn-1b')
    const card2Toggle = within(toolSections[1]!).getByRole('button', {
      name: /search_traces/,
    })
    expect(card2Toggle).toHaveAttribute('aria-expanded', 'false')
    expect(toolSections[1]).toHaveTextContent(
      '{query: "service:checkout-api status:error"}'
    )
    expect(
      toolSections[1]!.querySelector('.signal-row__description--single-line')
    ).not.toBeNull()
    expect(
      toolSections[1]!.querySelector(
        '.signal-row__description--single-line .detail-code--key'
      )
    ).toHaveTextContent('query')
    expect(
      toolSections[1]!.querySelector('.signal-row__description .identifier')
    ).toBeNull()
    await fireEvent.click(card2Toggle)
    expect(card2Toggle).toHaveAttribute('aria-expanded', 'true')
    expect(within(toolSections[1]!).getByText('span_id=abc123')).toBeVisible()

    // #3 failed: revealed by default with red tool icon + name, "#3", "(error)" (no extra dot), and trace link inside table.
    expect(toolSections[2]).toHaveAttribute('data-turn-tool-step', 't-turn-1c')
    expect(toolSections[2]).toHaveTextContent('kubectl_logs')
    expect(toolSections[2]).toHaveTextContent('#3')
    expect(toolSections[2]).toHaveTextContent('(error)')
    expect(toolSections[2]!.textContent).not.toContain('· #3')
    expect(toolSections[2]!.textContent).not.toContain('· Tool error')
    expect(toolSections[2]!.querySelector('.bg-error')).toBeNull()
    expect(
      toolSections[2]!.querySelector(
        '[aria-label="tool step, failed"] + .truncate.text-error'
      )
    ).toHaveTextContent('kubectl_logs')
    expect(
      within(toolSections[2]!).getByRole('button', { name: /kubectl_logs/ })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      within(toolSections[2]!).getByText('pod log stream timed out')
    ).toBeVisible()
    expect(within(toolSections[2]!).getByText('exit_code')).toBeVisible()
    expect(
      within(toolSections[2]!).getByRole('link', {
        name: /Open span bbbbbbbbbbbbbbbb in trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/,
      })
    ).toHaveAttribute(
      'href',
      '/traces/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa?span=bbbbbbbbbbbbbbbb'
    )

    // Copy JSON exports root step + hydrated toolSteps together.
    copyText.mockClear()
    const copyBtn = within(
      screen.getByRole('group', { name: 'Evaluation detail actions' })
    ).getByRole('button', { name: 'Copy step' })
    await fireEvent.click(copyBtn)
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledTimes(1)
    })
    const copiedObj = JSON.parse(copyText.mock.calls[0]![0] as string)
    expect(copiedObj.step.id).toBe('m-turn-1')
    expect(copiedObj.step.output).toBe('Running trace and log checks')
    expect(copiedObj.toolSteps.map((s: { id: string }) => s.id)).toEqual([
      't-turn-1a',
      't-turn-1b',
      't-turn-1c',
    ])
    expect(copiedObj.toolSteps[2].output).toBe('stream EOF\nretrying...')

    // Single tool call renders peer "Tool call" DetailBubble without [count] or DisclosureSignalCard wrapper.
    const singleToolRun: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              turnCount: 1,
              turnMask: 'E',
              steps: [
                {
                  ...baseModel,
                  id: 'm-single',
                  ordinal: 0,
                  output: { kind: 'string', value: '   \n  ' },
                },
                {
                  ...baseTool,
                  id: 't-single',
                  ordinal: 1,
                  turnStepID: 'm-single',
                  parentStepID: 'm-single',
                  name: 'kubectl_logs',
                  traceId: 'cccccccccccccccccccccccccccccccc',
                  spanId: 'dddddddddddddddd',
                },
              ],
            },
          ],
        },
      ],
    }
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(
          singleToolRun,
          'case:case-1:step:m-single'
        )!,
        loading: false,
      },
    })

    const singleStepSection = region.querySelector<HTMLElement>(
      '[data-detail-section="detail"]'
    )!
    expect(
      singleStepSection.querySelector('tr[data-field="output"]')
    ).toBeNull()

    const singleToolsSection = region.querySelector<HTMLElement>(
      '[data-detail-section="tools"]'
    )!
    const singleToolsHeading = singleToolsSection.querySelector<HTMLElement>(
      '.detail-bubble__heading'
    )!
    expect(singleToolsHeading).toHaveTextContent('Tool call')
    expect(singleToolsSection.querySelector('.badge-count')).toBeNull()
    expect(singleToolsSection.textContent).not.toContain('#1')
    expect(singleToolsSection.querySelector('.signal-card')).toBeNull()
    expect(
      within(singleToolsSection).getByRole('link', {
        name: /Open span dddddddddddddddd in trace cccccccccccccccccccccccccccccccc/,
      })
    ).toHaveAttribute(
      'href',
      '/traces/cccccccccccccccccccccccccccccccc?span=dddddddddddddddd'
    )
    expect(
      within(singleToolsSection).getByRole('table', {
        name: 'kubectl_logs tool step fields',
      })
    ).toHaveTextContent('pod log stream timed out')

    // Turn without attached tools renders no Tool call section and omits toolSteps from JSON export.
    const soloTurnSel = resolveEvalSelection(
      multiToolRun,
      'case:case-1:step:m-turn-2'
    )!
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: soloTurnSel,
        loading: false,
      },
    })
    expect(region.querySelector('[data-detail-section="tools"]')).toBeNull()
    expect(
      JSON.parse(serializeEvalSelectionJSON(soloTurnSel))
    ).not.toHaveProperty('toolSteps')

    // Multi-repeat step heading formats cleanly as "Step N (Trial M)" or "Step N (Trial M, Run)".
    const repeatTurnRun: EvalRunDetail = {
      ...multiToolRun,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              id: 'res-a',
              repeatIndex: 0,
              steps: [
                {
                  ...baseModel,
                  id: 'm-r1',
                  ordinal: 0,
                  output: { kind: 'string', value: 'Checking repeat' },
                  payloadsLoaded: true,
                },
              ],
            },
            {
              ...baseRes,
              id: 'res-b',
              repeatIndex: 1,
              steps: [],
            },
          ],
        },
      ],
    }
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(
          repeatTurnRun,
          'case:case-1:rep:res-a:step:m-r1'
        )!,
        showRunQualifier: true,
        loading: false,
      },
    })
    expect(region.querySelector('.detail-bubble__heading')).toHaveTextContent(
      'Step 1 (Trial 1, gpt-5 + desktop-viewer)'
    )

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(
          repeatTurnRun,
          'case:case-1:rep:res-a:step:m-r1'
        )!,
        showRunQualifier: false,
        loading: false,
      },
    })
    expect(region.querySelector('.detail-bubble__heading')).toHaveTextContent(
      'Step 1 (Trial 1)'
    )
    expect(
      region.querySelector('.detail-bubble__heading')?.textContent
    ).not.toContain('·')

    view.unmount()
  })

  it('renders Phase capsules for left StepsBarcode with proportional widths, error dimming, and keyboard navigation', async () => {
    const onSelectSlot = vi.fn()
    const view = renderWithContexts(StepsBarcode, {
      variant: 'left',
      turnCount: 7,
      turnMask: 'tttEtta',
      stepCount: 12,
      maxSteps: 7,
      steps: [],
      matchedUnhydratedErrorOrders: new Set<number>(),
      runColor: '#68a5d5',
      groupLabel: 'Turns for sample',
      onSelectSlot,
    })

    const track = screen.getByRole('group', { name: 'Turns for sample' })
    const buttons = [
      ...track.querySelectorAll<HTMLButtonElement>('button.phase-capsule'),
    ]
    expect(buttons).toHaveLength(3)
    expect(buttons[0]).toHaveClass('phase-capsule--tool')
    expect(buttons[0]!.style.flex).toContain('3 1 0%')
    expect(buttons[0]).toHaveAttribute('aria-label', 'Turns 1 to 3 · 3 turns')

    expect(buttons[1]).toHaveClass(
      'phase-capsule--error',
      'seg-pill--err',
      'seg-pill--err-muted'
    )
    expect(buttons[1]!.style.flex).toContain('1 1 0%')
    expect(buttons[1]).toHaveAttribute('aria-label', 'Turn 4 · Failed turn')

    expect(buttons[2]).toHaveClass('phase-capsule--tool')
    expect(buttons[2]!.style.flex).toContain('3 1 0%')
    expect(buttons[2]).toHaveAttribute('aria-label', 'Turns 5 to 7 · 3 turns')

    buttons[0]!.focus()
    expect(buttons[0]).toHaveAttribute('tabindex', '0')
    await fireEvent.keyDown(buttons[0]!, { key: 'ArrowRight' })
    expect(document.activeElement).toBe(buttons[1])
    await fireEvent.keyDown(buttons[1]!, { key: 'End' })
    expect(document.activeElement).toBe(buttons[2])
    await fireEvent.keyDown(buttons[2]!, { key: 'Home' })
    expect(document.activeElement).toBe(buttons[0])

    await fireEvent.click(buttons[1]!)
    expect(onSelectSlot).toHaveBeenCalledWith(
      expect.objectContaining({
        kind: 'error',
        startIndex: 3,
        endIndex: 4,
        errorIndices: [3],
      })
    )

    view.unmount()

    // Coalesced mixed error capsule keeps run-colour backdrop via phase-capsule--mixed-error and overlays scoped errorTicks.
    const mixedView = renderWithContexts(StepsBarcode, {
      variant: 'left',
      turnCount: 10,
      turnMask: 'tEtEtEtEtE',
      stepCount: 10,
      maxSteps: 10,
      steps: [],
      unhydratedErrorOrders: [1, 3, 5, 7, 9],
      matchedUnhydratedErrorOrders: new Set([3]),
      runColor: '#68a5d5',
      groupLabel: 'Turns for mixed capsules',
    })
    const mixedTrack = screen.getByRole('group', {
      name: 'Turns for mixed capsules',
    })
    const mixedCapsules = [
      ...mixedTrack.querySelectorAll<HTMLButtonElement>('button.phase-capsule'),
    ]
    const mixedButtons = mixedCapsules.filter(btn =>
      btn.classList.contains('phase-capsule--mixed-error')
    )
    expect(mixedButtons.length).toBeGreaterThan(0)
    for (const btn of mixedButtons) {
      expect(btn).toHaveClass('seg-pill--err')
      const ticks = btn.querySelectorAll('.eval-steps-bar__tick')
      expect(ticks.length).toBeGreaterThan(0)
    }
    expect(
      mixedTrack.querySelectorAll('.eval-steps-bar__tick--dimmed').length
    ).toBeGreaterThan(0)
    mixedView.unmount()
  })

  it('renders CompareDetailRunPicker in Result with only solo run options and emits onSelectCompareRun without toggling disclosure', async () => {
    const run = makeDetailRun()
    const caseSel = resolveEvalSelection(run, 'case:case-1')!
    const onSelectCompareRun = vi.fn()
    const compareRuns = [
      { id: run.id, label: 'gpt-5', color: '#68a5d5', isBase: true },
      { id: 'run-2', label: 'claude-sonnet', color: '#caace5', isBase: false },
    ]

    const view = renderWithContexts(EvalDetails, {
      selection: caseSel,
      loading: false,
      showRunQualifier: true,
      compareRuns,
      onSelectCompareRun,
    })

    const trigger = screen.getByRole('button', {
      name: 'Selected model gpt-5',
    })
    expect(trigger).toBeVisible()
    expect(trigger).toBeEnabled()
    expect(trigger.closest('summary')).toBeNull()
    expect(
      view.container.querySelector('.detail-bubble__title-action')
    ).toContainElement(trigger)
    expect(
      view.container.querySelector('summary.detail-bubble__heading')
    ).toHaveAttribute('aria-disabled', 'true')
    await fireEvent.click(trigger)
    const menu = screen.getByRole('group', { name: 'Model detail options' })
    expect(
      within(menu).queryByRole('button', { name: 'Compare runs' })
    ).toBeNull()
    expect(
      within(menu).getByRole('button', { name: 'gpt-5 · base' })
    ).toHaveAttribute('aria-pressed', 'true')
    await fireEvent.click(
      within(menu).getByRole('button', { name: 'claude-sonnet' })
    )
    expect(onSelectCompareRun).toHaveBeenCalledWith('run-2')
    view.unmount()
  })

  it('preserves rawStep inputPreview on hydration and chooses ValueSyntax vs plain text on Tool calls cards', () => {
    const base = makeDetailRun()
    const baseCase = base.cases[0]!
    const baseRes = baseCase.results[0]!
    const modelStep: EvalStep = {
      ...baseRes.steps[0]!,
      id: 'm-hy',
      ordinal: 0,
      output: { kind: 'string', value: 'Checking tools' },
      payloadsLoaded: true,
    }
    const structuredTool: EvalStep = {
      ...baseRes.steps[1]!,
      id: 't-hy-struct',
      turnStepID: 'm-hy',
      ordinal: 1,
      name: 'bash',
      hasError: false,
      errorMessage: null,
      inputPreview: '{command: "otel-desktop-viewer stats"}',
      input: null,
      output: null,
      payloadsLoaded: false,
    }
    const plainTool: EvalStep = {
      ...baseRes.steps[1]!,
      id: 't-hy-plain',
      turnStepID: 'm-hy',
      ordinal: 2,
      name: 'shell',
      hasError: false,
      errorMessage: null,
      input: { kind: 'string', value: 'grep error app.log' },
      output: null,
      payloadsLoaded: true,
    }
    const runWithMixedPreviews: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              turnCount: 1,
              turnMask: 'm',
              steps: [modelStep, structuredTool, plainTool],
            },
          ],
        },
      ],
    }

    const hydrated = new Map<string, EvalStepDetail>([
      [
        `${base.id}:t-hy-struct`,
        {
          runID: base.id,
          caseID: baseCase.id,
          resultID: baseRes.id,
          step: {
            ...structuredTool,
            inputPreview: undefined,
            input: null,
            output: { kind: 'string', value: 'ok' },
            payloadsLoaded: true,
          },
        },
      ],
    ])

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(
        runWithMixedPreviews,
        'case:case-1:step:m-hy'
      )!,
      hydratedStepPayloads: hydrated,
      loading: false,
    })

    const toolsSection = screen
      .getByRole('region', { name: 'Evaluation details' })
      .querySelector<HTMLElement>('[data-detail-section="tools"]')!
    const cards = [
      ...toolsSection.querySelectorAll<HTMLElement>('[data-turn-tool-step]'),
    ]
    expect(cards).toHaveLength(2)
    expect(
      cards[0]!.querySelector('.value-syntax .detail-code--key')
    ).toHaveTextContent('command')
    expect(cards[0]).toHaveTextContent('{command: "otel-desktop-viewer stats"}')
    expect(cards[1]!.querySelector('.value-syntax')).toBeNull()
    expect(cards[1]).toHaveTextContent('grep error app.log')

    view.unmount()
  })

  it('re-requests step detail after LRU eviction from hydratedStepPayloads without spamming in-flight or failed requests', async () => {
    const base = makeDetailRun()
    const baseCase = base.cases[0]!
    const baseRes = baseCase.results[0]!
    const unhydratedStep: EvalStep = {
      ...baseRes.steps[0]!,
      id: 'm-evict',
      ordinal: 0,
      input: null,
      output: null,
      extras: null,
      payloadsLoaded: false,
    }
    const otherStep: EvalStep = {
      ...baseRes.steps[1]!,
      id: 'm-other',
      ordinal: 1,
      input: null,
      output: { kind: 'string', value: 'other loaded' },
      extras: null,
      payloadsLoaded: true,
    }
    const runWithEvictableStep: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              turnCount: 2,
              turnMask: 'aa',
              steps: [unhydratedStep, otherStep],
            },
          ],
        },
      ],
    }

    const stepSel = resolveEvalSelection(
      runWithEvictableStep,
      'case:case-1:step:m-evict'
    )!
    const otherSel = resolveEvalSelection(
      runWithEvictableStep,
      'case:case-1:step:m-other'
    )!
    const onRequestStepDetail = vi.fn()
    const view = renderWithContexts(EvalDetails, {
      selection: stepSel,
      hydratedStepPayloads: new Map(),
      onRequestStepDetail,
      loading: false,
    })

    // Initial visit triggers one request. Rerendering while still in-flight or failed does not loop.
    expect(onRequestStepDetail).toHaveBeenCalledTimes(1)
    expect(onRequestStepDetail).toHaveBeenCalledWith(base.id, 'm-evict')
    expect(screen.getByText('Loading step details…')).toBeVisible()

    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: stepSel,
        hydratedStepPayloads: new Map(),
        onRequestStepDetail,
        loading: false,
      },
    })
    expect(onRequestStepDetail).toHaveBeenCalledTimes(1)

    // Hydrating populates the payload and records the key as seen.
    const populated = new Map<string, EvalStepDetail>([
      [
        `${encodeURIComponent(base.id)}:m-evict`,
        {
          runID: base.id,
          caseID: baseCase.id,
          resultID: baseRes.id,
          step: {
            ...unhydratedStep,
            output: { kind: 'string', value: 'Hydrated after fetch' },
            payloadsLoaded: true,
          },
        },
      ],
    ])
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: stepSel,
        hydratedStepPayloads: populated,
        onRequestStepDetail,
        loading: false,
      },
    })
    expect(screen.getByText('Hydrated after fetch')).toBeVisible()
    expect(screen.queryByText('Loading step details…')).toBeNull()

    // Navigate away and simulate LRU eviction by passing an empty hydratedStepPayloads map.
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: otherSel,
        hydratedStepPayloads: populated,
        onRequestStepDetail,
        loading: false,
      },
    })
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: otherSel,
        hydratedStepPayloads: new Map(),
        onRequestStepDetail,
        loading: false,
      },
    })

    // Revisiting m-evict with the same rawStep reference must re-request instead of wedging.
    onRequestStepDetail.mockClear()
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: stepSel,
        hydratedStepPayloads: new Map(),
        onRequestStepDetail,
        loading: false,
      },
    })
    expect(onRequestStepDetail).toHaveBeenCalledTimes(1)
    expect(onRequestStepDetail).toHaveBeenCalledWith(base.id, 'm-evict')

    view.unmount()
  })

  it('expands collapsed Tool calls bubble and DisclosureSignalCard on focusFailedStepRequest, centres scroll, and does not fight later user collapses', async () => {
    const base = makeDetailRun()
    const baseCase = base.cases[0]!
    const baseRes = baseCase.results[0]!
    const modelStep: EvalStep = {
      ...baseRes.steps[0]!,
      id: 'm-focus',
      ordinal: 0,
      kind: 'model',
      name: 'gpt-5',
      hasError: false,
      errorMessage: null,
    }
    const okToolStep: EvalStep = {
      ...baseRes.steps[0]!,
      id: 't-ok',
      ordinal: 1,
      kind: 'tool',
      name: 'read_file',
      turnStepID: 'm-focus',
      hasError: false,
      errorMessage: null,
    }
    const failToolStep: EvalStep = {
      ...baseRes.steps[0]!,
      id: 't-fail',
      ordinal: 2,
      kind: 'tool',
      name: 'run_cmd',
      turnStepID: 'm-focus',
      hasError: true,
      errorMessage: 'command failed',
    }
    const run: EvalRunDetail = {
      ...base,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              steps: [modelStep, okToolStep, failToolStep],
            },
          ],
        },
      ],
    }
    const stepSel = resolveEvalSelection(run, 'case:case-1:step:m-focus')!
    const scrollSpy = vi.fn()
    const origScrollIntoView = HTMLElement.prototype.scrollIntoView
    HTMLElement.prototype.scrollIntoView = scrollSpy

    try {
      const onConsumeFocusFailedStep = vi.fn()
      const view = renderWithContexts(EvalDetails, {
        selection: stepSel,
        loading: false,
        focusFailedStepRequest: null,
        onConsumeFocusFailedStep,
      })

      const failSection = view.container.querySelector<HTMLElement>(
        '[data-turn-tool-step="t-fail"]'
      )!
      expect(failSection).not.toBeNull()
      const cardBtn = failSection.querySelector<HTMLButtonElement>(
        'button[aria-expanded]'
      )!
      // Collapse the failed tool card and the Tool calls DetailBubble as a user would.
      if (cardBtn.getAttribute('aria-expanded') === 'true') {
        await fireEvent.click(cardBtn)
      }
      expect(cardBtn).toHaveAttribute('aria-expanded', 'false')
      const toolsDetails = failSection.closest<HTMLDetailsElement>(
        'details.detail-bubble__disclosure'
      )!
      const toolsSummary = toolsDetails.querySelector<HTMLElement>(
        ':scope > summary.detail-bubble__heading'
      )!
      if (toolsDetails.open) {
        toolsDetails.open = false
        await fireEvent(toolsDetails, new Event('toggle'))
      }
      expect(toolsDetails.open).toBe(false)

      // Deliver a new focusFailedStepRequest -> opens both, consumes nonce, and centres scroll after toggle settles.
      await view.rerender({
        component: EvalDetails,
        componentProps: {
          selection: stepSel,
          loading: false,
          focusFailedStepRequest: {
            runID: run.id,
            caseID: baseCase.id,
            resultID: baseRes.id,
            stepID: 't-fail',
            nonce: 1,
          },
          onConsumeFocusFailedStep,
        },
      })
      await tick()
      expect(toolsDetails.open).toBe(true)
      expect(cardBtn).toHaveAttribute('aria-expanded', 'true')
      expect(onConsumeFocusFailedStep).toHaveBeenCalledWith(1)
      await waitFor(() => {
        expect(scrollSpy).toHaveBeenCalledWith({
          block: 'center',
          inline: 'nearest',
        })
      })

      // User collapses the tool card afterwards -> must stay collapsed (no fighting).
      scrollSpy.mockClear()
      await fireEvent.click(cardBtn)
      await tick()
      expect(cardBtn).toHaveAttribute('aria-expanded', 'false')
      expect(toolsSummary).toBeVisible()
      expect(scrollSpy).not.toHaveBeenCalled()

      view.unmount()
    } finally {
      HTMLElement.prototype.scrollIntoView = origScrollIntoView
    }
  })
})

describe('EvalDetails referenced_traces row', () => {
  const REF_A = '11111111111111111111111111111111'
  const REF_B = '22222222222222222222222222222222'
  const OWN_ID = '33333333333333333333333333333333'

  function makeSummary(traceId: string, name: string): TraceSummary {
    return {
      ...defaultTraceSummary,
      traceId,
      rootSpan: { name, serviceName: 'checkout-api' },
    }
  }

  function makeLog(logRef: string): LogSummary {
    return {
      logRef,
      timestamp: 1_700_000_000_000_000_000n,
      severityText: 'ERROR',
      severityNumber: 17,
      serviceName: 'checkout-api',
      bodyPreview: 'payment failed',
    }
  }

  it('renders referenced_traces directly below output across case, repeat, step, and tool outputs with correlated log icons', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseResult = baseCase.results[0]!
    const modelStep: EvalStep = {
      ...baseResult.steps[0]!,
      traceId: OWN_ID,
      output: {
        kind: 'string',
        value: `self ${OWN_ID.toUpperCase()} cited ${REF_A}`,
      },
    }
    const toolStep: EvalStep = {
      ...baseResult.steps[1]!,
      traceId: OWN_ID,
      output: {
        kind: 'string',
        value: `tool saw ${OWN_ID} and ${REF_B}`,
      },
    }
    const modifiedRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseResult,
              traceId: OWN_ID,
              output: {
                kind: 'string',
                value: `own=${OWN_ID.toUpperCase()} ref=${REF_A}`,
              },
              steps: [modelStep, toolStep],
            },
          ],
        },
      ],
    }

    getTraceSummary.mockImplementation(async (id: string) => {
      if (id === REF_A) return makeSummary(REF_A, 'POST /orders')
      if (id === REF_B) return makeSummary(REF_B, 'GET /inventory')
      return null
    })
    getTraceLogSummaries.mockImplementation(async (id: string) => {
      if (id === REF_A) return [makeLog('log-a')]
      return []
    })

    // Single-result case output
    const caseView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(modifiedRun, 'case:case-1'),
      loading: false,
    })
    await waitFor(() => {
      expect(screen.getByText('referenced_traces')).toBeVisible()
      expect(screen.getByRole('link', { name: /POST \/orders/ })).toBeVisible()
    })
    const outputLabel = screen.getByText('output')
    const refLabel = screen.getByText('referenced_traces')
    expect(outputLabel.closest('tr')?.nextElementSibling).toBe(
      refLabel.closest('tr')
    )
    expect(
      screen.getByRole('link', {
        name: `Open 1 trace log for trace ${REF_A}`,
      })
    ).toBeVisible()
    expect(getTraceSummary).not.toHaveBeenCalledWith(OWN_ID, expect.anything())
    caseView.unmount()

    // Repeat selection output
    getTraceSummary.mockClear()
    const repeatRun: EvalRunDetail = {
      ...modifiedRun,
      cases: [
        {
          ...modifiedRun.cases[0]!,
          results: [
            { ...modifiedRun.cases[0]!.results[0]!, repeatIndex: 0 },
            {
              ...modifiedRun.cases[0]!.results[0]!,
              id: 'res-2',
              repeatIndex: 1,
            },
          ],
        },
      ],
    }
    const repeatView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(repeatRun, 'case:case-1:rep:res-1'),
      loading: false,
    })
    await waitFor(() => {
      expect(screen.getByText('referenced_traces')).toBeVisible()
      expect(screen.getByRole('link', { name: /POST \/orders/ })).toBeVisible()
    })
    repeatView.unmount()

    // Step and paired tool call outputs
    const modelSelection = resolveEvalSelection(
      modifiedRun,
      'case:case-1:step:st-model'
    )
    if (modelSelection?.kind !== 'step') {
      throw new Error('expected step selection')
    }
    const stepView = renderWithContexts(EvalDetails, {
      selection: { ...modelSelection, turnSteps: [toolStep] },
      loading: false,
    })
    await waitFor(() => {
      expect(screen.getByRole('link', { name: /POST \/orders/ })).toBeVisible()
      expect(
        screen.getByRole('link', { name: /GET \/inventory/ })
      ).toBeVisible()
    })
    const refRows = screen.getAllByText('referenced_traces')
    expect(refRows).toHaveLength(2)
    for (const refLabel of refRows) {
      const refRow = refLabel.closest('tr')
      const prevRow = refRow?.previousElementSibling
      expect(prevRow?.textContent).toContain('output')
      expect(refRow?.textContent).not.toContain(OWN_ID)
    }
    stepView.unmount()
  })

  it('defers referenced trace lookups inside collapsed multi-tool DisclosureSignalCards until expanded', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseResult = baseCase.results[0]!
    const modelStep: EvalStep = {
      ...baseResult.steps[0]!,
      traceId: OWN_ID,
      output: { kind: 'string', value: 'calling tools' },
    }
    const openTool: EvalStep = {
      ...baseResult.steps[1]!,
      id: 'tool-open',
      name: 'read_open',
      status: 'ok',
      errorMessage: null,
      hasError: false,
      traceId: OWN_ID,
      output: { kind: 'string', value: `saw ${REF_A}` },
    }
    const collapsedTool: EvalStep = {
      ...baseResult.steps[1]!,
      id: 'tool-collapsed',
      name: 'read_collapsed',
      status: 'ok',
      errorMessage: null,
      hasError: false,
      traceId: OWN_ID,
      output: { kind: 'string', value: `saw ${REF_B}` },
    }
    const multiToolRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseResult,
              steps: [modelStep, openTool, collapsedTool],
            },
          ],
        },
      ],
    }

    getTraceSummary.mockImplementation(async (id: string) => {
      if (id === REF_A) return makeSummary(REF_A, 'POST /orders')
      if (id === REF_B) return makeSummary(REF_B, 'GET /inventory')
      return null
    })

    const modelSelection = resolveEvalSelection(
      multiToolRun,
      'case:case-1:step:st-model'
    )
    if (modelSelection?.kind !== 'step') {
      throw new Error('expected step selection')
    }

    const view = renderWithContexts(EvalDetails, {
      selection: { ...modelSelection, turnSteps: [openTool, collapsedTool] },
      loading: false,
    })

    await waitFor(() => {
      expect(screen.getByRole('link', { name: /POST \/orders/ })).toBeVisible()
    })
    expect(getTraceSummary).toHaveBeenCalledWith(REF_A, expect.anything())
    expect(getTraceSummary).not.toHaveBeenCalledWith(REF_B, expect.anything())

    const collapsedSection = screen.getByRole('region', {
      name: /read_collapsed #2/,
    })
    await fireEvent.click(
      within(collapsedSection).getByRole('button', { name: /read_collapsed/ })
    )

    await waitFor(() => {
      expect(
        screen.getByRole('link', { name: /GET \/inventory/ })
      ).toBeVisible()
    })
    expect(getTraceSummary).toHaveBeenCalledWith(REF_B, expect.anything())
    view.unmount()
  })

  it('hides missing and rejected lookups with no unavailable placeholder while keeping valid siblings', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseResult = baseCase.results[0]!
    const missingRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseResult,
              output: {
                kind: 'string',
                value: `missing=${REF_A} err=${REF_B}`,
              },
            },
          ],
        },
      ],
    }

    let rejectCount = 0
    getTraceSummary.mockImplementation(async (id: string) => {
      if (id === REF_B) {
        rejectCount += 1
        throw new Error('rpc failed')
      }
      return null
    })

    const hiddenView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(missingRun, 'case:case-1'),
      loading: false,
    })
    await waitFor(() => {
      expect(getTraceSummary).toHaveBeenCalledWith(REF_A, expect.anything())
      expect(getTraceSummary).toHaveBeenCalledWith(REF_B, expect.anything())
      expect(rejectCount).toBe(1)
    })
    await Promise.resolve()
    await tick()
    expect(screen.queryByText('referenced_traces')).toBeNull()
    expect(screen.queryByText(/Trace unavailable/i)).toBeNull()
    hiddenView.unmount()

    clearEvalTelemetryCache()
    getTraceSummary.mockReset().mockImplementation(async (id: string) => {
      if (id === REF_A) return makeSummary(REF_A, 'POST /orders')
      throw new Error('rpc failed')
    })

    const partialView = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(missingRun, 'case:case-1'),
      loading: false,
    })
    await waitFor(() => {
      expect(screen.getByText('referenced_traces')).toBeVisible()
      expect(screen.getByRole('link', { name: /POST \/orders/ })).toBeVisible()
    })
    expect(screen.queryByText(/Trace unavailable/i)).toBeNull()
    partialView.unmount()
  })

  it('discards stale lookups when switching selections before an earlier lookup resolves', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseResult = baseCase.results[0]!
    const runWithTwoCases: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseResult,
              output: { kind: 'string', value: `caseA=${REF_A}` },
            },
          ],
        },
        {
          ...run.cases[1]!,
          results: [
            {
              ...run.cases[1]!.results[0]!,
              output: { kind: 'string', value: 'no traces here' },
            },
          ],
        },
      ],
    }

    let resolveStale!: (value: TraceSummary | null) => void
    const deferred = new Promise<TraceSummary | null>(resolve => {
      resolveStale = resolve
    })
    getTraceSummary.mockImplementation(async (id: string) => {
      if (id === REF_A) return deferred
      return null
    })

    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(runWithTwoCases, 'case:case-1'),
      loading: false,
    })
    await waitFor(() => {
      expect(getTraceSummary).toHaveBeenCalledWith(REF_A, expect.anything())
    })

    await view.rerender({
      componentProps: {
        selection: resolveEvalSelection(runWithTwoCases, 'case:case-2'),
        loading: false,
      },
    })
    resolveStale(makeSummary(REF_A, 'STALE /trace'))
    await tick()
    await waitFor(() => {
      expect(screen.queryByText('referenced_traces')).toBeNull()
      expect(screen.queryByRole('link', { name: /STALE \/trace/ })).toBeNull()
    })
    view.unmount()
  })

  it('renders a decorative beaker icon in the empty Details header without changing its accessible name', () => {
    const view = renderWithContexts(EvalDetails, {
      selection: null,
      loading: false,
    })
    const region = screen.getByRole('region', { name: 'Evaluation details' })
    const icon = region.querySelector('svg[aria-hidden="true"]')
    expect(icon).not.toBeNull()
    expect(region).toHaveTextContent('Details')
    view.unmount()
  })
})
