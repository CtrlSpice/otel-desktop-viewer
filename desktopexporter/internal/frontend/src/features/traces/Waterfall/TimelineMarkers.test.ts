// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import TimelineMarkers from './TimelineMarkers.svelte'
import { renderWithContexts } from '@/test/render-helpers'
import type { TimelineMarker } from './timeline-markers'

function mixedMarker(): TimelineMarker {
  return {
    id: 'event:span-1:0|log:log-1',
    position: { placement: 'inside', pixel: 50, percent: 50 },
    members: [
      {
        kind: 'event',
        id: 'event:span-1:0',
        timestamp: 50n,
        eventIndex: 0,
        event: {
          name: 'exception',
          timestamp: 50n,
          attributes: [],
          droppedAttributesCount: 0,
        },
      },
      {
        kind: 'log',
        id: 'log:log-1',
        timestamp: 51n,
        log: {
          logRef: 'log-1',
          spanId: 'span-1',
          timestamp: 51n,
          severityText: 'ERROR',
          severityNumber: 17,
          serviceName: 'checkout',
          eventName: 'payment.failed',
          bodyPreview: 'failed',
        },
      },
    ],
  }
}

describe('TimelineMarkers', () => {
  it('keeps the received signal type separate from tool provenance', async () => {
    const marker = mixedMarker()
    marker.members = [
      {
        kind: 'event',
        id: 'event:span-1:0',
        timestamp: 55n,
        eventIndex: 0,
        event: {
          name: 'tool.execution',
          timestamp: 55n,
          droppedAttributesCount: 0,
          attributes: [
            {
              key: 'opencode.event.timestamp.source',
              value: { kind: 'string', value: 'tool.time.completed' },
            },
          ],
        },
      },
    ]
    const onSelectRecord = vi.fn()
    renderWithContexts(TimelineMarkers, {
      markers: [marker],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord,
    })
    const trigger = screen.getByRole('button', {
      name: 'Select 1 event',
    })
    await fireEvent.mouseEnter(trigger)
    expect(screen.getByRole('dialog', { name: 'Span activity' })).toBeVisible()
    const row = screen.getByRole('button', { name: /Span event/ })
    expect(row.querySelector('.activity-popover__icon svg')).not.toBeNull()
    expect(row.querySelector('.activity-popover__title')).toHaveTextContent(
      'tool.execution'
    )
    expect(row.querySelector('.activity-popover__offset')).toHaveTextContent(
      '+15 ns'
    )
    expect(row.querySelector('.activity-popover__meta')).toHaveTextContent(
      /Span event\s*·\s*OpenCode/
    )
    expect(screen.getByText('Span event')).toBeVisible()
    expect(screen.getByText('OpenCode')).toBeVisible()
    expect(screen.queryByText('Tool event')).toBeNull()
    await fireEvent.click(trigger)
    expect(onSelectRecord).toHaveBeenCalledWith(marker.members[0])
  })

  it.each(['event', 'log', 'mixed'] as const)(
    'previews %s clusters on hover and focus, and pins them on click',
    async kind => {
      const marker = mixedMarker()
      if (kind !== 'mixed') {
        const record = marker.members.find(member => member.kind === kind)!
        marker.members = [record, { ...record, id: `${record.id}-second` }]
      }
      const onSelectRecord = vi.fn()
      renderWithContexts(TimelineMarkers, {
        markers: [marker],
        spanColor: '#abc',
        spanStartTime: 40n,
        onSelectRecord,
      })
      const trigger = screen.getByRole('button', { name: /^Open/ })
      await fireEvent.mouseEnter(trigger)
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
      expect(onSelectRecord).not.toHaveBeenCalled()
      const popover = screen.getByRole('dialog', { name: 'Span activity' })
      await fireEvent.mouseLeave(trigger)
      await fireEvent.mouseEnter(popover)
      await new Promise(resolve => setTimeout(resolve, 100))
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
      await fireEvent.mouseLeave(popover)
      await waitFor(() =>
        expect(trigger).toHaveAttribute('aria-expanded', 'false')
      )

      trigger.focus()
      await waitFor(() =>
        expect(trigger).toHaveAttribute('aria-expanded', 'true')
      )
      await fireEvent.click(trigger)
      trigger.blur()
      await new Promise(resolve => setTimeout(resolve, 100))
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
      await fireEvent.click(trigger)
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
      expect(onSelectRecord).not.toHaveBeenCalled()
    }
  )

  it('marks grouped records with a small plus while retaining counts in the accessible label', () => {
    renderWithContexts(TimelineMarkers, {
      markers: [mixedMarker()],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord: vi.fn(),
    })
    const button = screen.getByRole('button', {
      name: 'Open 1 event and 1 log',
    })
    expect(button).toHaveClass('timeline-marker')
    const icon = button.querySelector('svg')
    expect(icon).toHaveAttribute('width', '0.875rem')
    expect(icon?.firstElementChild).toHaveAttribute('stroke-width', '1.5')
    const plus = button.querySelector('.timeline-marker__plus')
    expect(plus).toHaveAttribute('width', '8')
    expect(plus).toHaveAttribute('aria-hidden', 'true')
    expect(button.textContent?.trim()).toBe('')
  })

  it('opens an ordered interactive activity list and selects its records', async () => {
    const onSelectRecord = vi.fn()
    renderWithContexts(TimelineMarkers, {
      markers: [mixedMarker()],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord,
    })
    const button = screen.getByRole('button', {
      name: 'Open 1 event and 1 log',
    })
    await fireEvent.click(button)
    const rows = screen.getAllByRole('button', { name: /Span event|Log/ })
    expect(rows[0]!.querySelector('.activity-popover__icon svg')).not.toBeNull()
    expect(
      rows[0]!.querySelector('.activity-popover__title')
    ).toHaveTextContent('exception')
    expect(
      rows[0]!.querySelector('.activity-popover__offset')
    ).toHaveTextContent('+10 ns')
    expect(rows[0]!.querySelector('.activity-popover__meta')).toHaveTextContent(
      /Span event\s*·\s*exception/
    )
    expect(rows[1]!.querySelector('.activity-popover__icon svg')).not.toBeNull()
    expect(
      rows[1]!.querySelector('.activity-popover__title')
    ).toHaveTextContent('payment.failed')
    expect(
      rows[1]!.querySelector('.activity-popover__offset')
    ).toHaveTextContent('+11 ns')
    expect(rows[1]!.querySelector('.activity-popover__meta')).toHaveTextContent(
      /Log\s*·\s*ERROR \(17\)/
    )
    expect(
      screen.getByText('exception', { selector: '.activity-popover__title' })
    ).toHaveAttribute('title', 'exception')
    expect(
      screen.getByText('Span event').closest('.activity-popover__meta')
    ).not.toBeNull()
    expect(
      rows[0]!.querySelector('.activity-popover__meta .bg-error')
    ).toHaveAttribute('aria-hidden', 'true')
    expect(rows[0]!.querySelector('.text-error')).toBeNull()
    expect(
      screen.getByText('Log').closest('.activity-popover__meta')
    ).not.toBeNull()
    expect(rows.every(row => !row.querySelector('.badge'))).toBe(true)

    await fireEvent.click(rows[1]!)
    expect(onSelectRecord).toHaveBeenCalledWith(mixedMarker().members[1])
  })

  it('uses the received body preview when the log has no event name', async () => {
    const marker = mixedMarker()
    const logRecord = marker.members[1]!
    if (logRecord.kind !== 'log') throw new Error('expected log fixture')
    logRecord.log.eventName = ''
    marker.id = logRecord.id
    marker.members = [logRecord]
    renderWithContexts(TimelineMarkers, {
      markers: [marker],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord: vi.fn(),
    })

    await fireEvent.focus(screen.getByRole('button', { name: 'Select 1 log' }))
    expect(
      screen
        .getByRole('button', { name: 'Select 1 log' })
        .querySelector('.timeline-marker__plus')
    ).toBeNull()
    const row = screen.getByRole('button', { name: /Log/ })
    expect(row.querySelector('.activity-popover__title')).toHaveTextContent(
      'failed'
    )
    expect(row.querySelector('.activity-popover__offset')).toHaveTextContent(
      '+11 ns'
    )
    expect(row.querySelector('.activity-popover__meta')).toHaveTextContent(
      /Log\s*·\s*ERROR \(17\)/
    )
    expect(row).not.toHaveTextContent('checkout')
    expect(row).not.toHaveTextContent('log-1')
  })

  it('previews a singleton on focus and selects it from either control', async () => {
    const marker = mixedMarker()
    marker.id = marker.members[0]!.id
    marker.members = [marker.members[0]!]
    const onSelectRecord = vi.fn()
    renderWithContexts(TimelineMarkers, {
      markers: [marker],
      spanColor: '#abc',
      spanStartTime: 1_000_000_050n,
      onSelectRecord,
    })

    const trigger = screen.getByRole('button', { name: 'Select 1 event' })
    await fireEvent.focus(trigger)
    const row = screen.getByRole('button', { name: /Span event/ })
    expect(row).toHaveTextContent(/exception\s+-1\.000 s\s+Span event/)
    await fireEvent.click(row)
    expect(onSelectRecord).toHaveBeenLastCalledWith(marker.members[0])

    await fireEvent.click(trigger)
    expect(onSelectRecord).toHaveBeenCalledTimes(2)
  })

  it('keeps one popover open and restores focus after Escape', async () => {
    const first = mixedMarker()
    const second = mixedMarker()
    second.id = `${second.id}-second`
    second.position = { placement: 'inside', pixel: 70, percent: 70 }
    renderWithContexts(TimelineMarkers, {
      markers: [first, second],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord: vi.fn(),
    })

    const [firstTrigger, secondTrigger] = screen.getAllByRole('button', {
      name: 'Open 1 event and 1 log',
    })
    await fireEvent.click(firstTrigger!)
    expect(firstTrigger).toHaveAttribute('aria-expanded', 'true')

    await fireEvent.click(secondTrigger!)
    expect(firstTrigger).toHaveAttribute('aria-expanded', 'false')
    expect(secondTrigger).toHaveAttribute('aria-expanded', 'true')

    await fireEvent.keyDown(document, { key: 'Escape' })
    expect(secondTrigger).toHaveAttribute('aria-expanded', 'false')
    expect(secondTrigger).toHaveFocus()
  })

  it('closes a singleton after focus leaves its trigger and row', async () => {
    const marker = mixedMarker()
    marker.id = marker.members[0]!.id
    marker.members = [marker.members[0]!]
    renderWithContexts(TimelineMarkers, {
      markers: [marker],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord: vi.fn(),
    })
    const outside = document.createElement('button')
    document.body.append(outside)
    const trigger = screen.getByRole('button', { name: 'Select 1 event' })

    trigger.focus()
    const row = screen.getByRole('button', { name: /Span event/ })
    row.focus()
    await new Promise(resolve => setTimeout(resolve))
    expect(trigger).toHaveAttribute('aria-expanded', 'true')

    outside.focus()
    await waitFor(() =>
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
    )
    outside.remove()
  })

  it('keeps a singleton preview open while pointer hover still owns it', async () => {
    const marker = mixedMarker()
    marker.id = marker.members[0]!.id
    marker.members = [marker.members[0]!]
    renderWithContexts(TimelineMarkers, {
      markers: [marker],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord: vi.fn(),
    })
    const outside = document.createElement('button')
    document.body.append(outside)
    const trigger = screen.getByRole('button', { name: 'Select 1 event' })
    trigger.focus()
    const row = screen.getByRole('button', { name: /Span event/ })
    row.focus()
    const popover = document.querySelector('.activity-popover')!
    await fireEvent.mouseEnter(popover)

    outside.focus()
    await new Promise(resolve => setTimeout(resolve))
    expect(trigger).toHaveAttribute('aria-expanded', 'true')

    await fireEvent.mouseLeave(popover)
    await waitFor(() =>
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
    )
    outside.remove()
  })

  it.each(['trigger', 'row'] as const)(
    'keeps a singleton preview open when the %s retains focus after pointer leave',
    async focusOwner => {
      const marker = mixedMarker()
      marker.id = marker.members[0]!.id
      marker.members = [marker.members[0]!]
      renderWithContexts(TimelineMarkers, {
        markers: [marker],
        spanColor: '#abc',
        spanStartTime: 40n,
        onSelectRecord: vi.fn(),
      })
      const trigger = screen.getByRole('button', { name: 'Select 1 event' })
      trigger.focus()
      const row = screen.getByRole('button', { name: /Span event/ })
      const focusedElement = focusOwner === 'trigger' ? trigger : row
      const pointerTarget =
        focusOwner === 'trigger'
          ? trigger
          : document.querySelector('.activity-popover')!
      focusedElement.focus()

      await fireEvent.mouseEnter(pointerTarget)
      await fireEvent.mouseLeave(pointerTarget)
      await new Promise(resolve => setTimeout(resolve, 100))

      expect(focusedElement).toHaveFocus()
      expect(trigger).toHaveAttribute('aria-expanded', 'true')
    }
  )

  it('restores marker focus after keyboard row selection', async () => {
    const onSelectRecord = vi.fn()
    renderWithContexts(TimelineMarkers, {
      markers: [mixedMarker()],
      spanColor: '#abc',
      spanStartTime: 40n,
      onSelectRecord,
    })
    const trigger = screen.getByRole('button', {
      name: 'Open 1 event and 1 log',
    })
    await fireEvent.click(trigger)
    const row = screen.getAllByRole('button', { name: /Span event|Log/ })[0]!
    row.focus()

    await userEvent.keyboard('{Enter}')

    expect(onSelectRecord).toHaveBeenCalledWith(mixedMarker().members[0])
    expect(trigger).toHaveFocus()
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })

  it.each([
    'Escape',
    'keyboard row selection',
    'pointer row selection',
  ] as const)(
    'does not reopen a singleton during %s focus restoration',
    async closeAction => {
      const marker = mixedMarker()
      marker.id = marker.members[0]!.id
      marker.members = [marker.members[0]!]
      const onSelectRecord = vi.fn()
      renderWithContexts(TimelineMarkers, {
        markers: [marker],
        spanColor: '#abc',
        spanStartTime: 40n,
        onSelectRecord,
      })
      const outside = document.createElement('button')
      document.body.append(outside)
      const trigger = screen.getByRole('button', { name: 'Select 1 event' })
      trigger.focus()
      const row = screen.getByRole('button', { name: /Span event/ })
      row.focus()
      const popover = document.querySelector<HTMLElement>('.activity-popover')!
      const nativeHidePopover = popover.hidePopover.bind(popover)
      let hideInProgress = false
      const showPopover = vi
        .spyOn(popover, 'showPopover')
        .mockImplementation(() => {
          expect(hideInProgress).toBe(false)
          HTMLElement.prototype.showPopover.call(popover)
        })
      vi.spyOn(popover, 'hidePopover').mockImplementation(() => {
        hideInProgress = true
        nativeHidePopover()
        trigger.focus()
        hideInProgress = false
      })

      if (closeAction === 'Escape') {
        await fireEvent.keyDown(document, { key: 'Escape' })
      } else {
        if (closeAction === 'pointer row selection')
          await fireEvent.click(row, { detail: 1 })
        else await userEvent.keyboard('{Enter}')
        expect(onSelectRecord).toHaveBeenCalledWith(marker.members[0])
      }

      expect(trigger).toHaveFocus()
      expect(trigger).toHaveAttribute('aria-expanded', 'false')
      expect(showPopover).not.toHaveBeenCalled()

      outside.focus()
      trigger.focus()
      expect(showPopover).toHaveBeenCalledOnce()
      await waitFor(() =>
        expect(trigger).toHaveAttribute('aria-expanded', 'true')
      )
      outside.remove()
    }
  )
})
