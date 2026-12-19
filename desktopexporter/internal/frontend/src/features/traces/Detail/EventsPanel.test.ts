// @vitest-environment jsdom
import { describe, expect, it, beforeEach, vi } from 'vitest'
import { screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import userEvent from '@testing-library/user-event'
import EventsPanel from './EventsPanel.svelte'
import type { EventData } from '@/types/api-types'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

function makeEvent(name: string, offsetNs: bigint): EventData {
  return {
    name,
    timestamp: 1_000n + offsetNs,
    attributes: [],
    droppedAttributesCount: 0,
  }
}

describe('EventsPanel selected event', () => {
  beforeEach(() => {
    setTestUrl('/traces/trace-1')
    Element.prototype.scrollIntoView = vi.fn()
  })

  it('starts collapsed and expands each event independently with click or keyboard', async () => {
    const { container } = renderWithContexts(EventsPanel, {
      events: [makeEvent('first', 0n), makeEvent('second', 100n)],
      spanStartTime: 1_000n,
    })
    expect(container.querySelectorAll('details, summary')).toHaveLength(0)
    const cards = screen.getAllByRole('button', { expanded: false })
    expect(cards).toHaveLength(2)
    expect(screen.queryByRole('table')).toBeNull()
    await userEvent.click(cards[0]!)
    expect(screen.getByRole('table', { name: 'Event first' })).toBeVisible()
    expect(cards[1]).toHaveAttribute('aria-expanded', 'false')
    cards[1]!.focus()
    await userEvent.keyboard('{Enter}')
    expect(screen.getByRole('table', { name: 'Event second' })).toBeVisible()
    expect(cards[0]).toHaveAttribute('aria-expanded', 'true')
    await userEvent.keyboard(' ')
    expect(cards[1]).toHaveAttribute('aria-expanded', 'false')
    expect(cards[0]!.querySelector('a, button')).toBeNull()
    expect(screen.getAllByText('Span event', { exact: true })).toHaveLength(2)
    expect(screen.queryByRole('link', { name: 'API deprecation' })).toBeNull()
  })

  it('reveals and scrolls to the selected event while other cards remain available', async () => {
    const { container } = renderWithContexts(EventsPanel, {
      events: [makeEvent('first', 0n), makeEvent('second', 100n)],
      spanStartTime: 1_000n,
      selectedEventIndex: 1,
    })
    await tick()
    expect(container.querySelectorAll('details, summary')).toHaveLength(0)
    expect(screen.queryByRole('table', { name: 'Event first' })).toBeNull()
    expect(screen.getByRole('table', { name: 'Event second' })).toBeVisible()
    expect(Element.prototype.scrollIntoView).toHaveBeenCalledWith({
      block: 'start',
    })
  })

  it('retains disclosure on refresh but starts closed on another span without remounting', async () => {
    const props = {
      events: [makeEvent('tool.output', 0n)],
      spanStartTime: 1_000n,
      spanKey: 'trace/first',
    }
    const { rerender } = renderWithContexts(EventsPanel, props)
    const card = screen.getByRole('button', { expanded: false })
    await userEvent.click(card)
    const table = screen.getByRole('table')
    await rerender({ componentProps: { ...props, events: [...props.events] } })
    expect(card).toHaveAttribute('aria-expanded', 'true')
    await rerender({ componentProps: { ...props, spanKey: 'trace/second' } })
    expect(card).toHaveAttribute('aria-expanded', 'false')
    expect(table.isConnected).toBe(true)
    expect(table).not.toBeVisible()
    await rerender({
      componentProps: {
        ...props,
        spanKey: 'trace/third',
        selectedEventIndex: 0,
      },
    })
    expect(card).toHaveAttribute('aria-expanded', 'true')
    expect(table).toBeVisible()
  })

  it('marks only exception events with an error badge dot beside the chevron and aligns metadata in row 2', () => {
    const { container } = renderWithContexts(EventsPanel, {
      events: [
        {
          ...makeEvent('exception', 0n),
          attributes: [
            {
              key: 'exception.message',
              value: {
                kind: 'string',
                value: 'payment declined: card expired',
              },
            },
          ],
        },
        makeEvent('checkpoint', 1n),
      ],
      spanStartTime: 1_000n,
    })
    const exceptionCard = screen
      .getByRole('region', { name: 'Event exception' })
      .querySelector('button')!
    expect(exceptionCard).toHaveClass('signal-row--leading-icon')
    expect(exceptionCard.querySelector('.signal-row__title')).toHaveTextContent(
      /^exception$/
    )
    expect(exceptionCard.querySelector('.signal-row__badge')).toHaveTextContent(
      '[error]'
    )
    expect(
      exceptionCard.querySelector('.signal-row__badge .bg-error')
    ).toHaveAttribute('aria-hidden', 'true')
    expect(
      exceptionCard.querySelector(
        '.signal-row__badge .disclosure-card__chevron'
      )
    ).not.toBeNull()
    expect(
      exceptionCard.querySelector('.event-card__subrow')
    ).toHaveTextContent('payment declined: card expired')
    expect(
      exceptionCard.querySelector('.signal-row__date-end')
    ).toHaveTextContent('+0 ns')
    expect(container.querySelectorAll('.bg-error')).toHaveLength(1)
    expect(container.querySelector('.text-error, .badge-error')).toBeNull()
    expect(screen.queryByRole('link', { name: 'API deprecation' })).toBeNull()
  })

  it('shows tool.execution and provenance on row 2 with leading icon and relative offset on row 3', () => {
    renderWithContexts(EventsPanel, {
      events: [
        {
          name: 'tool.execution',
          timestamp: 341_000_000n,
          droppedAttributesCount: 0,
          attributes: [
            {
              key: 'gen_ai.tool.name',
              value: { kind: 'string', value: 'read_order' },
            },
            {
              key: 'pi.event.timestamp.source',
              value: { kind: 'string', value: 'toolResult.timestamp' },
            },
          ],
        },
      ],
      spanStartTime: 1_000_000n,
    })
    const card = screen.getByRole('button')
    expect(card).toHaveClass('signal-row--leading-icon')
    expect(card.querySelector('.signal-row__gutter svg')).not.toBeNull()
    expect(card.querySelector('.signal-row__title')).toHaveTextContent(
      /^read_order$/
    )
    expect(card.querySelector('.event-card__subrow')).toHaveTextContent(
      /^tool\.execution\s*Pi$/
    )
    expect(card.querySelector('.signal-row__date-end')).toHaveTextContent(
      '+340.000 ms'
    )
    expect(card.querySelector('.signal-date')).toHaveTextContent(/^Recorded:/)
  })
})
