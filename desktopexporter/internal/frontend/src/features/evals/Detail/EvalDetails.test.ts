// @vitest-environment jsdom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor, within } from '@testing-library/svelte'
import EvalDetails from './EvalDetails.svelte'
import EvalStepsBubble from './EvalStepsBubble.svelte'
import EvalStepMetricsBubble from './EvalStepMetricsBubble.svelte'
import StepsBarcode from '../StepsBarcode.svelte'
import {
  buildEvalDetailGraders,
  buildEvalDetailMetadata,
  resolveEvalSelection,
  serializeEvalSelectionJSON,
} from './eval-details'
import { renderWithContexts } from '@/test/render-helpers'
import type { EvalRunDetail } from '@/types/eval-types'

const { copyText } = vi.hoisted(() => ({
  copyText: vi.fn(),
}))

vi.mock('@/utils/clipboard', () => ({
  copyText,
}))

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
    traceID: null,
    spanID: null,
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
            traceID: null,
            spanID: null,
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
                traceID: null,
                spanID: null,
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
                traceID: null,
                spanID: null,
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
                traceID: null,
                spanID: null,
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
                traceID: null,
                spanID: null,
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
            traceID: null,
            spanID: null,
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
                traceID: null,
                spanID: null,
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
  copyText.mockReset()
  copyText.mockResolvedValue(undefined)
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
    expect(buildEvalDetailMetadata(stepSel)).toEqual([
      { id: 'duration', key: 'duration', value: '14.000 s' },
      {
        id: 'total_tokens',
        key: 'total_tokens',
        value: '6,800 (5,000 in / 1,800 out)',
      },
      { id: 'cost', key: 'cost', value: '$0.04' },
    ])

    const case1Sel = resolveEvalSelection(run, 'case:case-1')
    expect(case1Sel?.kind).toBe('case')
    if (!case1Sel) throw new Error('expected case selection')
    const caseMeta = buildEvalDetailMetadata(case1Sel)
    expect(caseMeta.find(f => f.key === 'Tool calls')).toEqual({
      id: 'Tool calls',
      key: 'Tool calls',
      value: '2',
    })
    expect(caseMeta.find(f => f.key === 'tool_calls')).toBeUndefined()
    expect(caseMeta.find(f => f.key === 'run_name')).toBeUndefined()
  })

  it('does not duplicate run_name in Metadata for timestamp job names and skips (Fail) on score-only errored cases', () => {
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
          hasError: true,
          results: [
            {
              ...base.cases[0].results[0],
              status: 'error',
              errorMessage: 'AgentTimeoutError',
              hasError: true,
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
          ],
        },
      ],
    }

    const sel = resolveEvalSelection(harborRun, 'case:case-1')
    expect(sel?.kind).toBe('case')
    if (sel?.kind !== 'case') throw new Error('expected case selection')

    const meta = buildEvalDetailMetadata(sel)
    expect(meta.find(f => f.key === 'run_name')).toBeUndefined()
    expect(meta.find(f => f.key === 'model')).toEqual({
      id: 'model',
      key: 'model',
      type: 'string',
      value: 'anthropic-claude-4.6-sonnet',
    })

    const graders = buildEvalDetailGraders(sel)
    expect(graders).toHaveLength(1)
    expect(graders[0]).toMatchObject({
      name: 'rca_accuracy',
      dot: 'none',
      scoreText: '1.00',
      verdictText: '',
    })
  })
})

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

  it('renders Test case graders, output, target, collapsed Input, and Metadata in order', async () => {
    const run = makeDetailRun()
    const selection = resolveEvalSelection(run, 'case:case-1')
    const view = renderWithContexts(EvalDetails, { selection, loading: false })

    expect(screen.getByText('checkout-500-spike')).toBeVisible()
    expect(
      screen.getByText('Correctly diagnosed connection pool exhaustion.')
    ).toBeVisible()
    expect(screen.getByText('0.50')).toBeVisible()
    expect(document.body.textContent).not.toContain('Partial')

    // Output and target are rendered vertically via DetailProperty.
    expect(screen.getByRole('group', { name: 'output' })).toBeVisible()
    expect(screen.getByRole('group', { name: 'target' })).toBeVisible()
    expect(
      screen.getByText('checkout-api connection pool exhaustion')
    ).toBeVisible()

    // Input DetailBubble starts collapsed, expands on click, and renders no redundant inner input row.
    const inputSummary = screen
      .getByText('Input', { selector: 'summary span' })
      .closest('summary')!
    const inputDetails = inputSummary.closest('details')!
    expect(inputDetails.open).toBe(false)
    await fireEvent.click(inputSummary)
    await waitFor(() => {
      expect(inputDetails.open).toBe(true)
      expect(screen.getByText('Investigate checkout 500s')).toBeVisible()
    })
    expect(within(inputDetails).queryByRole('table')).not.toBeInTheDocument()

    // Metadata shows real present fields.
    const metadataTable = screen.getByRole('table', {
      name: 'Test case metadata',
    })
    expect(
      within(metadataTable).getByText('21,400 (16,000 in / 5,400 out)')
    ).toBeVisible()
    expect(within(metadataTable).getByText('$0.12')).toBeVisible()
    expect(within(metadataTable).getByText('checkout-500')).toBeVisible()
    expect(within(metadataTable).getByText('orca-bench-rca')).toBeVisible()
    expect(within(metadataTable).getByText('gpt-5')).toBeVisible()
    expect(within(metadataTable).getByText('codex-cli')).toBeVisible()

    // Section order: Graders -> Output/Target -> Input -> Metadata.
    const textOrder = document.body.textContent ?? ''
    expect(
      textOrder.indexOf('Graders') >= 0 || textOrder.indexOf('reward') >= 0
    ).toBe(true)
    expect(
      textOrder.indexOf('Correctly diagnosed connection pool exhaustion.')
    ).toBeLessThan(textOrder.indexOf('target'))
    expect(textOrder.indexOf('target')).toBeLessThan(textOrder.indexOf('Input'))
    expect(textOrder.indexOf('Input')).toBeLessThan(
      textOrder.indexOf('Metadata')
    )

    view.unmount()
  })

  it('renders Step error_message first, then output, input, metadata, and binds Copy/Download to displayed record during refresh', async () => {
    const run = makeDetailRun()
    const stepSel = resolveEvalSelection(run, 'case:case-1:step:st-tool')!
    const view = renderWithContexts(EvalDetails, {
      selection: stepSel,
      loading: false,
    })

    expect(screen.getByText('kubectl_logs')).toBeVisible()
    expect(screen.getByText('(tool)')).toBeVisible()
    expect(screen.getByText('pod log stream timed out')).toBeVisible()
    expect(screen.getByText('exit code 1')).toBeVisible()

    const textOrder = document.body.textContent ?? ''
    expect(textOrder.indexOf('pod log stream timed out')).toBeLessThan(
      textOrder.indexOf('exit code 1')
    )
    expect(textOrder.indexOf('exit code 1')).toBeLessThan(
      textOrder.indexOf('checkout-7d9b')
    )
    expect(textOrder.indexOf('checkout-7d9b')).toBeLessThan(
      textOrder.indexOf('Metadata')
    )

    // Simulate an in-flight refresh where selection becomes null while loading=true:
    // the displayed record stays intact and Copy/Download bind to it.
    await view.rerender({
      component: EvalDetails,
      componentProps: { selection: null, loading: true },
    })
    expect(screen.getByText('kubectl_logs')).toBeVisible()

    const copyBtn = screen.getByRole('button', { name: 'Copy step' })
    await fireEvent.click(copyBtn)
    await waitFor(() => {
      expect(copyText).toHaveBeenCalledWith(serializeEvalSelectionJSON(stepSel))
    })

    const originalCreateObjectURL = URL.createObjectURL
    const originalRevokeObjectURL = URL.revokeObjectURL
    const createObjectURL = vi.fn(() => 'blob:eval-step')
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
      const downloadBtn = screen.getByRole('button', { name: 'Download step' })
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

  it('renders error_message as plain DetailProperty on multi-repeat cases and shows stored trace_id', () => {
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
              traceID: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
            },
            {
              ...baseRun.cases[0].results[0],
              id: 'rep-b',
              repeatIndex: 1,
              hasError: false,
              errorMessage: null,
              traceID: null,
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

    expect(document.querySelector('.eval-details__error-section')).toBeNull()
    expect(screen.getByText('sandbox timed out on attempt 1')).toBeVisible()
    expect(
      screen.getByRole('link', {
        name: 'Open trace aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa',
      })
    ).toHaveAttribute('href', '/traces/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa')

    view.unmount()
  })

  it('renders Steps DetailBubble with Failed/All toggle, 60-slot barcode, and loop selection details', async () => {
    const run = makeDetailRun()
    const baseCase = run.cases[0]!
    const baseRes = baseCase.results[0]!
    const loopRun: EvalRunDetail = {
      ...run,
      cases: [
        {
          ...baseCase,
          results: [
            {
              ...baseRes,
              steps: [
                ...baseRes.steps,
                {
                  ...baseRes.steps[0]!,
                  id: 'm-2',
                  ordinal: 2,
                  kind: 'model',
                  name: 'gpt-5',
                },
                {
                  ...baseRes.steps[1]!,
                  id: 't-2',
                  ordinal: 3,
                  kind: 'tool',
                  name: 'kubectl_logs',
                  hasError: true,
                  errorMessage: 'pod log stream timed out',
                },
                {
                  ...baseRes.steps[0]!,
                  id: 'm-3',
                  ordinal: 4,
                  kind: 'model',
                  name: 'gpt-5',
                },
                {
                  ...baseRes.steps[1]!,
                  id: 't-3',
                  ordinal: 5,
                  kind: 'tool',
                  name: 'kubectl_logs',
                  hasError: true,
                  errorMessage: 'pod log stream timed out',
                },
              ],
            },
          ],
        },
      ],
    }

    const caseSel = resolveEvalSelection(loopRun, 'case:case-1')
    const view = renderWithContexts(EvalDetails, {
      selection: caseSel,
      loading: false,
    })

    const stepsBubble = screen
      .getByText('Steps')
      .closest('.detail-bubble') as HTMLElement
    expect(
      within(stepsBubble).getByRole('button', { name: 'Failed [3]' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(within(stepsBubble).getAllByText('kubectl_logs')).toHaveLength(3)

    const loopSel = resolveEvalSelection(
      loopRun,
      'case:case-1:res:res-1:loop:st-model'
    )
    expect(loopSel?.kind).toBe('loop')
    if (!loopSel || loopSel.kind !== 'loop')
      throw new Error('expected loop selection')
    expect(
      buildEvalDetailMetadata(loopSel).find(f => f.key === 'Tool calls')?.value
    ).toBe('3')

    await view.rerender({
      component: EvalDetails,
      componentProps: { selection: loopSel, loading: false },
    })
    expect(screen.getByText('(retry loop · 3 failed)')).toBeVisible()
    expect(
      screen.getByRole('table', { name: 'Retry loop metadata' })
    ).toBeVisible()

    view.unmount()
  })

  it('renders single-metric Tokens per step Area chart with Total | Input | Output switch, omits Cost when null, and jumps to clicked steps', async () => {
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

      // 1) Cost-null run (ORCA-Bench shape): shows Total | Input | Output switch, omits Cost and single-run legend.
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
      const noCostView = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(noCostRun, 'case:case-1'),
        loading: false,
      })
      const bubble = screen
        .getByText('Tokens per step')
        .closest('.detail-bubble') as HTMLElement
      expect(bubble).toBeVisible()
      const noCostToggle = within(bubble).getByRole('group', {
        name: 'Step chart metric',
      })
      expect(
        within(noCostToggle).getByRole('button', { name: 'Total' })
      ).toHaveAttribute('aria-pressed', 'true')
      expect(
        within(noCostToggle).getByRole('button', { name: 'Input' })
      ).toHaveAttribute('aria-pressed', 'false')
      expect(
        within(noCostToggle).getByRole('button', { name: 'Output' })
      ).toHaveAttribute('aria-pressed', 'false')
      expect(
        within(noCostToggle).queryByRole('button', { name: 'Cost' })
      ).toBeNull()
      // Duplicate Input tokens / Output tokens legend is removed in single-run mode.
      expect(within(bubble).queryByText('Input tokens')).toBeNull()
      expect(within(bubble).queryByText('Output tokens')).toBeNull()
      // Single-point series renders one visible point dot without a blank plot.
      expect(
        bubble.querySelectorAll('circle.eval-step-chart__single-point')
      ).toHaveLength(1)

      await fireEvent.click(
        within(noCostToggle).getByRole('button', { name: 'Output' })
      )
      expect(
        within(noCostToggle).getByRole('button', { name: 'Output' })
      ).toHaveAttribute('aria-pressed', 'true')
      noCostView.unmount()

      // 1b) Single-metric-only run (only totalTokens stored): omits segmented switch completely.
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
      const totalOnlyView = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(totalOnlyRun, 'case:case-1'),
        loading: false,
      })
      expect(
        screen.queryByRole('group', { name: 'Step chart metric' })
      ).toBeNull()
      totalOnlyView.unmount()

      // 2) Run with stored cost: renders Total | Input | Output | Cost toggle, switches chart title, and clicking plot jumps to Steps.
      const withCostView = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(baseRun, 'case:case-1'),
        loading: false,
      })
      const metricToggle = screen.getByRole('group', {
        name: 'Step chart metric',
      })
      expect(
        within(metricToggle).getByRole('button', { name: 'Total' })
      ).toHaveAttribute('aria-pressed', 'true')

      await fireEvent.click(
        within(metricToggle).getByRole('button', { name: 'Cost' })
      )
      expect(screen.getByText('Cost per step')).toBeVisible()

      const costBubble = screen
        .getByText('Cost per step')
        .closest<HTMLElement>('.detail-bubble')!
      expect(
        costBubble.querySelectorAll('circle.eval-step-chart__single-point')
      ).toHaveLength(1)

      const plotRoot = costBubble.querySelector('.lc-root-container')!
      expect(plotRoot).not.toBeNull()
      // st-model is step 1 of 2 (xDomain [1, 2] -> xScale(1) = 0 -> clientX ~ padding.left = 36).
      await fireEvent.click(plotRoot, { clientX: 40, clientY: 26 })

      const stepsBubble = screen
        .getByText('Steps')
        .closest<HTMLElement>('.detail-bubble')!
      await waitFor(() => {
        expect(
          within(stepsBubble).getByRole('button', { name: 'All' })
        ).toHaveAttribute('aria-pressed', 'true')
        const selectedRow = stepsBubble.querySelector(
          '[data-step-row-key="run-1:res-1:0"]'
        )
        expect(selectedRow).toHaveClass('step-row--selected')
        expect(
          costBubble.querySelector('circle[data-step-point="run-1:st-model"]')
        ).not.toBeNull()
      })

      // Focusing keyboard surface shows step readout and Enter jumps cleanly
      const keyboardSurface = screen.getByRole('application', {
        name: 'Cost per step chart',
      })
      await fireEvent.focus(keyboardSurface)
      expect(
        keyboardSurface.querySelector('.chart-keyboard-readout')?.textContent
      ).toContain('Step 1 · gpt-5')
      await fireEvent.keyDown(keyboardSurface, { key: 'Enter' })

      withCostView.unmount()

      // 3) Case whose steps have no stored tokens or cost: omits chart bubble entirely.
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
                  },
                ],
              },
            ],
          },
        ],
      }
      const noMetricsView = renderWithContexts(EvalDetails, {
        selection: resolveEvalSelection(noMetricsRun, 'case:case-1'),
        loading: false,
      })
      expect(screen.queryByText('Tokens per step')).toBeNull()
      expect(screen.queryByText('Cost per step')).toBeNull()
      noMetricsView.unmount()
    } finally {
      widthSpy.mockRestore()
      heightSpy.mockRestore()
    }
  })

  it('consumes stepJumpRequest once without replaying across remounts, handles late hydration in EvalStepsBubble, and preserves unique chart surface IDs', async () => {
    const baseRun = makeDetailRun()
    const baseCase = baseRun.cases[0]!
    const baseRes = baseCase.results[0]!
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

    const onConsumeStepJump = vi.fn()
    const jumpReq = {
      nonce: 42,
      runID: 'run-1',
      caseID: 'case-1',
      resultID: 'res-1',
      startIndex: 0,
      endIndex: 1,
    }
    const view = renderWithContexts(EvalDetails, {
      selection: resolveEvalSelection(twoPointRun, 'case:case-1'),
      loading: false,
      stepJumpRequest: jumpReq,
      onConsumeStepJump,
    })

    await waitFor(() => {
      expect(onConsumeStepJump).toHaveBeenCalledWith(42)
    })

    // Multi-point series omits single-point circles prior to selection/hover.
    const chartBubble = screen
      .getByText('Tokens per step')
      .closest<HTMLElement>('.detail-bubble')!
    expect(
      chartBubble.querySelectorAll('circle.eval-step-chart__single-point')
    ).toHaveLength(0)

    // Switch back after clearing stepJumpRequest (mismatched case jump must not fire on wrong case).
    onConsumeStepJump.mockClear()
    await view.rerender({
      component: EvalDetails,
      componentProps: {
        selection: resolveEvalSelection(twoPointRun, 'case:case-1'),
        loading: false,
        stepJumpRequest: {
          nonce: 99,
          runID: 'run-1',
          caseID: 'other-case',
          resultID: 'res-other',
          startIndex: 0,
          endIndex: 1,
        },
        onConsumeStepJump,
      },
    })
    expect(onConsumeStepJump).not.toHaveBeenCalled()
    view.unmount()

    // Two EvalStepMetricsBubble instances produce distinct ChartKeyboardSurface IDs.
    const groupOne = [
      {
        runID: 'run-1',
        caseID: 'case-1',
        resultID: 'res-1',
        groupKey: 'run-1:res-1',
        name: 'gpt-5',
        isBase: false,
        color: '#68a5d5',
        currency: 'USD',
        steps: twoPointRun.cases[0]!.results[0]!.steps,
      },
    ]
    const dual = renderWithContexts(EvalStepMetricsBubble, {
      groups: groupOne,
    })
    const secondSurface = renderWithContexts(EvalStepMetricsBubble, {
      groups: groupOne,
    })
    const surfaces = screen.getAllByRole('application', {
      name: 'Tokens per step chart',
    })
    expect(surfaces).toHaveLength(2)
    expect(surfaces[0]!.id).not.toBe(surfaces[1]!.id)
    dual.unmount()
    secondSurface.unmount()

    // Late hydration expands default EvalStepsBubble group and renders ARIA semantics on failed/selected steps.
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
    })
    expect(screen.queryByText('search_logs')).toBeNull()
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
            steps: [
              {
                ...baseRes.steps[1]!,
                id: 'hydrated-err',
                name: 'search_logs',
                hasError: true,
                errorMessage: 'boom',
              },
            ],
          },
        ],
        resetKey: 'case-1',
      },
    })
    const stepButton = screen
      .getByText('search_logs')
      .closest('button') as HTMLButtonElement
    expect(stepButton).toBeVisible()
    expect(stepButton).toHaveAttribute('aria-pressed', 'false')
    expect(
      within(stepButton).getByRole('img', { name: 'Step error' })
    ).toBeVisible()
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

    const initialToggle = screen.getByRole('button', { name: 'Steps' })
    expect(initialToggle).toHaveAttribute('aria-disabled', 'true')
    expect(initialToggle.closest('details')).toBeNull()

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

    const reopenedDetailsEl = screen
      .getByText('Steps')
      .closest('details') as HTMLDetailsElement
    expect(reopenedDetailsEl.open).toBe(true)

    const alert = screen.getByRole('alert')
    expect(alert.textContent).toContain('Could not refresh test case details.')
    await fireEvent.click(within(alert).getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledOnce()

    // Back button renders ONLY for step/loop drill-down and invokes onBackToCase, and subtitle/qualifier truncate cleanly.
    expect(screen.queryByRole('button', { name: 'Back to case' })).toBeNull()
    const onBackToCase = vi.fn()
    await detailsView.rerender({
      component: EvalDetails,
      componentProps: {
        selection: {
          kind: 'step',
          run: { ...run, cases: [zeroCase, populatedCase] },
          evalCase: populatedCase,
          caseIndex: 1,
          result: populatedCase.results[0]!,
          step: populatedCase.results[0]!.steps[0]!,
        },
        backLabel: 'Back to comparison',
        onBackToCase,
      },
    })
    const subtitleEl = screen.getByTitle('model')
    expect(subtitleEl).toHaveClass('eval-details__subtitle')
    const backBtn = screen.getByRole('button', { name: 'Back to comparison' })
    expect(backBtn).toBeVisible()
    await fireEvent.click(backBtn)
    expect(onBackToCase).toHaveBeenCalledOnce()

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
        backLabel: 'Back to comparison',
        onBackToCase,
      },
    })
    expect(
      screen.queryByRole('button', { name: 'Back to comparison' })
    ).toBeNull()
    const qualifierEl = screen.getByTitle('#1')
    expect(qualifierEl).toHaveClass('eval-details__qualifier')
    detailsView.unmount()
  })
})
