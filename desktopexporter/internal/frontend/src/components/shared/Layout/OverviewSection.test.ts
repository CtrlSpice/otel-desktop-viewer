// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { createRawSnippet } from 'svelte'
import { screen } from '@testing-library/svelte'
import OverviewSection from './OverviewSection.svelte'
import { renderWithContexts } from '@/test/render-helpers'

function textSnippet(text: string) {
  return createRawSnippet(() => ({
    render: () => `<span>${text}</span>`,
  }))
}

describe('OverviewSection', () => {
  it('renders single-slot content when open and omits DOM when closed', () => {
    const closed = renderWithContexts(OverviewSection, {
      open: false,
      ariaLabel: 'Dataset overview',
      children: textSnippet('Scatter body'),
    })
    expect(
      screen.queryByRole('region', { name: 'Dataset overview' })
    ).toBeNull()
    closed.unmount()

    renderWithContexts(OverviewSection, {
      open: true,
      ariaLabel: 'Dataset overview',
      children: textSnippet('Scatter body'),
    })
    const region = screen.getByRole('region', { name: 'Dataset overview' })
    expect(region).toBeVisible()
    expect(region).toHaveTextContent('Scatter body')
    expect(region.querySelector('.overview-section__summary')).toBeNull()
  })

  it('renders optional summary strip stacked above full-width chart area without card borders', () => {
    renderWithContexts(OverviewSection, {
      open: true,
      ariaLabel: 'Dataset overview',
      summary: textSnippet('Runs 73'),
      children: textSnippet('Pareto plot'),
    })

    const region = screen.getByRole('region', { name: 'Dataset overview' })
    const grid = region.querySelector('.overview-section__grid')
    const summarySlot = region.querySelector('.overview-section__summary')
    const chartSlot = region.querySelector('.overview-section__chart')
    expect(grid).not.toBeNull()
    expect(summarySlot).not.toBeNull()
    expect(chartSlot).not.toBeNull()
    expect(summarySlot).toHaveTextContent('Runs 73')
    expect(chartSlot).toHaveTextContent('Pareto plot')
    expect(
      Boolean(
        summarySlot!.compareDocumentPosition(chartSlot!) &
        Node.DOCUMENT_POSITION_FOLLOWING
      )
    ).toBe(true)
  })
})
