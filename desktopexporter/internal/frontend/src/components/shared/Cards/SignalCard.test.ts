// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { createRawSnippet } from 'svelte'
import { fireEvent, render, screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SignalCard from './SignalCard.svelte'

const leadContent = createRawSnippet(() => ({
  render: () => '<p data-testid="lead-content">custom lead</p>',
}))

describe('SignalCard', () => {
  it('renders the idLine footer text', () => {
    render(SignalCard, {
      props: { id: 'row-1', title: 'Row title', idLine: 'row-1-id-line' },
    })
    expect(screen.getByText('row-1-id-line')).toBeInTheDocument()
  })

  it('renders the lead snippet when no description is provided', () => {
    render(SignalCard, {
      props: { id: 'row-1', title: 'Row title', lead: leadContent },
    })
    expect(screen.getByTestId('lead-content')).toHaveTextContent('custom lead')
  })

  it('prefers the description over the lead snippet when both are given', () => {
    render(SignalCard, {
      props: {
        id: 'row-1',
        title: 'Row title',
        description: 'the description',
        lead: leadContent,
      },
    })
    expect(screen.getByText('the description')).toBeInTheDocument()
    expect(screen.queryByTestId('lead-content')).not.toBeInTheDocument()
  })

  it('renders timestamp and duration without labels in the plain time layout', () => {
    render(SignalCard, {
      props: {
        id: 'row-1',
        title: 'Row title',
        timeLayout: 'plain',
        timestamp: '12:00:00',
        duration: '5 ms',
      },
    })
    expect(screen.getByText('12:00:00')).toBeInTheDocument()
    expect(screen.getByText('5 ms')).toBeInTheDocument()
    expect(screen.queryByText('Start:')).not.toBeInTheDocument()
    expect(screen.queryByText('Duration:')).not.toBeInTheDocument()
  })

  it('reflects the selected prop via aria-pressed', () => {
    render(SignalCard, {
      props: { id: 'row-1', title: 'Row title', selected: true },
    })
    expect(screen.getByRole('button')).toHaveAttribute('aria-pressed', 'true')
  })

  it('calls onclick with the id when clicked', async () => {
    const onclick = vi.fn()
    render(SignalCard, {
      props: { id: 'row-99', title: 'Row title', onclick },
    })
    await userEvent.click(screen.getByRole('button'))
    expect(onclick).toHaveBeenCalledWith('row-99')
  })

  it('calls onModifiedClick for modifier-clicks while leaving plain onclick single-arg', async () => {
    const onclick = vi.fn()
    const onModifiedClick = vi.fn()
    render(SignalCard, {
      props: { id: 'row-99', title: 'Row title', onclick, onModifiedClick },
    })
    await fireEvent.click(screen.getByRole('button'), { metaKey: true })
    expect(onModifiedClick).toHaveBeenCalledTimes(1)
    expect(onModifiedClick.mock.calls[0]?.[0]).toBe('row-99')
    expect(onclick).not.toHaveBeenCalled()
  })

  it('keeps list cards out of the leading-icon grid when no leadingIcon is given', () => {
    render(SignalCard, {
      props: { id: 'row-1', title: 'List card', subtitle: 'orders-api' },
    })
    const button = screen.getByRole('button')
    expect(button).not.toHaveClass('signal-row--leading-icon')
    expect(button.querySelectorAll('.signal-row__gutter')).toHaveLength(0)
  })

  it('renders leadingIcon and subtitleIcon in the shared gutter column', () => {
    const icon = createRawSnippet(() => ({
      render: () => '<svg data-testid="signal-icon"></svg>',
    }))
    const dot = createRawSnippet(() => ({
      render: () => '<span data-testid="service-dot"></span>',
    }))
    render(SignalCard, {
      props: {
        id: 'row-2',
        title: 'Correlated card',
        subtitle: 'orders-api',
        leadingIcon: icon,
        subtitleIcon: dot,
      },
    })
    const button = screen.getByRole('button')
    expect(button).toHaveClass('signal-row--leading-icon')
    const gutters = button.querySelectorAll('.signal-row__gutter')
    expect(gutters).toHaveLength(2)
    expect(gutters[0]).toContainElement(screen.getByTestId('signal-icon'))
    expect(gutters[1]).toContainElement(screen.getByTestId('service-dot'))
  })
})
