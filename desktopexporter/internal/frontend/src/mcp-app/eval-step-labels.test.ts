import { describe, expect, it } from 'vitest'
import type { EvalStepChartBar } from '@/features/evals/Detail/eval-step-chart'
import { buildConciseRunLabels, conciseStepToken } from './eval-step-labels'

function makeBar(overrides: Partial<EvalStepChartBar> = {}): EvalStepChartBar {
  return {
    groupKey: 'r1:res1',
    groupIndex: 0,
    runID: 'r1',
    caseID: 'c1',
    resultID: 'res1',
    trialLabel: 'R1',
    seriesLabel: 'noskill',
    rawName: 'v4-mcp-noskill-claude-haiku-5-5-high-12t-k3',
    modelLabel: 'claude-haiku-5-5',
    model: 'opencode-go/claude-haiku-5-5',
    isBase: true,
    groupColor: '#3b82f6',
    stepID: 's1',
    stepIndex: 0,
    stepOrder: 1,
    stepName: 'opencode-go/claude-haiku-5-5',
    kind: 'model',
    hasError: false,
    value: 1000,
    inputTokens: 800,
    outputTokens: 200,
    totalTokens: 1000,
    rawInputTokens: 800n,
    rawOutputTokens: 200n,
    rawTotalTokens: 1000n,
    cost: 0.001,
    costCurrency: 'USD',
    duration: 1_000_000_000n,
    formattedValue: '1,000',
    formattedInputTokens: '800',
    formattedOutputTokens: '200',
    formattedTotalTokens: '1,000',
    formattedCost: '$0.001',
    formattedDuration: '1s',
    ...overrides,
  }
}

describe('eval-step-labels', () => {
  it('trims shared delimiter-bounded prefix and suffix on long unique run names', () => {
    const labels = buildConciseRunLabels([
      { id: '1', name: 'v4-mcp-noskill-claude-haiku-5-5-high-12t-k3' },
      { id: '2', name: 'v4-mcp-skill-claude-haiku-5-5-high-12t-k3' },
    ])
    expect(labels.get('1')).toBe('noskill')
    expect(labels.get('2')).toBe('skill')
  })

  it('preserves identical long run names instead of over-stripping', () => {
    const sameName = 'v4-mcp-noskill-claude-haiku-5-5-high-12t-k3'
    const labels = buildConciseRunLabels([
      { id: '1', name: sameName },
      { id: '2', name: sameName },
    ])
    expect(labels.get('1')).toBe(sameName)
    expect(labels.get('2')).toBe(sameName)
  })

  it('preserves names when trimming would unbalance parentheses', () => {
    const a = 'suite-run-(alpha-very-long-shared-suffix-v1)'
    const b = 'suite-run-(beta-very-long-shared-suffix-v1)'
    const labels = buildConciseRunLabels([
      { id: '1', name: a },
      { id: '2', name: b },
    ])
    expect(labels.get('1')).toBe(a)
    expect(labels.get('2')).toBe(b)
  })

  it('suppresses redundant model step names while keeping tool step names', () => {
    expect(conciseStepToken(makeBar())).toBeNull()
    expect(
      conciseStepToken(
        makeBar({
          kind: 'tool',
          stepName: 'search_docs',
        })
      )
    ).toBe('search_docs')
  })
})
