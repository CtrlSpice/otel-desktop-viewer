// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { createRawSnippet } from 'svelte'
import { screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import type { ComponentProps } from 'svelte'
import LogCard from './LogCard.svelte'
import type { LogSummary } from '@/types/api-types'
import { formatRelativeTime, formatTimestampParts } from '@/utils/time'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

function makeLog(overrides: Partial<LogSummary> = {}): LogSummary {
  return {
    logRef: 'log-1',
    timestamp: 1_700_000_000_123_456_789n,
    severityText: 'ERROR',
    severityNumber: 17,
    serviceName: 'checkout-service',
    bodyPreview: 'Failed to charge card',
    ...overrides,
  }
}

function renderCard(props: ComponentProps<typeof LogCard>) {
  setTestUrl('/logs')
  return renderWithContexts(LogCard, props)
}

describe('LogCard', () => {
  it('renders the body preview on row 1 and the service name on row 2', () => {
    const { container } = renderCard({
      log: makeLog({
        serviceName: 'checkout-service',
        bodyPreview: 'Failed to charge card',
        eventName: 'http.server.request',
      }),
    })
    expect(container.querySelector('.signal-row__title')).toHaveTextContent(
      'Failed to charge card'
    )
    expect(container.querySelector('.log-card__service')).toHaveTextContent(
      'checkout-service'
    )
    expect(container.querySelector('.log-card__service')).toHaveTextContent(
      'http.server.request'
    )
    expect(screen.getByRole('button')).not.toHaveClass(
      'signal-row--leading-icon'
    )
  })

  it('falls back to a placeholder service name when the service name is blank', () => {
    renderCard({ log: makeLog({ serviceName: '   ' }) })
    expect(screen.getByText('(unknown service)')).toBeInTheDocument()
  })

  it('falls back to the service name as row 1 title when body and event name are blank', () => {
    const { container } = renderCard({
      log: makeLog({
        serviceName: 'checkout-service',
        bodyPreview: '',
        eventName: '',
      }),
    })
    expect(container.querySelector('.signal-row__title')).toHaveTextContent(
      'checkout-service'
    )
  })

  it('renders the severity text and number beside its status dot', () => {
    renderCard({ log: makeLog({ severityText: 'ERROR', severityNumber: 17 }) })
    expect(screen.getByText('ERROR (17)')).toBeInTheDocument()
    expect(screen.queryByText('Log', { exact: true })).toBeNull()
  })

  it('places leadingIcon and ServiceDot in the shared gutter for correlated logs', () => {
    const icon = createRawSnippet(() => ({
      render: () => '<svg data-testid="log-gutter-icon"></svg>',
    }))
    const { container } = renderCard({
      log: makeLog(),
      leadingIcon: icon,
    })
    const card = screen.getByRole('button')
    expect(card).toHaveClass('signal-row--leading-icon')
    const gutters = card.querySelectorAll('.signal-row__gutter')
    expect(gutters).toHaveLength(2)
    expect(gutters[0]).toContainElement(screen.getByTestId('log-gutter-icon'))
    expect(gutters[1]!.querySelector('.rounded-full')).not.toBeNull()
    expect(container.querySelector('.signal-row__badge')).toHaveTextContent(
      'ERROR (17)'
    )
    expect(container.querySelector('.signal-row__title')).toHaveTextContent(
      'Failed to charge card'
    )
    expect(container.querySelector('.signal-row__title svg')).toBeNull()
  })

  it('falls back to the severity band label when severity text is empty', () => {
    renderCard({ log: makeLog({ severityText: '', severityNumber: 5 }) })
    expect(screen.getByText('DEBUG (5)')).toBeInTheDocument()
  })

  it('places relative recorded time on row 3 with the exact timestamp on hover', () => {
    const log = makeLog()
    renderCard({ log })
    const timestampParts = formatTimestampParts(
      log.timestamp,
      'local',
      'nanoseconds'
    )
    const relative = formatRelativeTime(
      log.timestamp,
      BigInt(Date.now()) * 1_000_000n
    )
    expect(screen.getByText(relative)).toBeInTheDocument()
    const date = document.querySelector('.signal-date')
    expect(date).toHaveTextContent(`Recorded: ${relative}`)
    expect(date).toHaveAttribute(
      'title',
      `Recorded: ${timestampParts.value} ${timestampParts.unit}`
    )
    expect(date).not.toHaveTextContent(timestampParts.unit)
    expect(timestampParts.value).toContain('.123456789')
    expect(
      document.querySelector('.signal-row__body')?.lastElementChild
    ).toContainElement(date as HTMLElement)
  })

  it('shows an associated offset right-aligned via dateEnd', () => {
    const log = makeLog()
    renderCard({ log, offset: '+500.000 ms' })
    const offset = screen.getByText('+500.000 ms', { exact: true })
    expect(offset).toHaveClass('text-subtle', 'tabular-nums')
    expect(offset.closest('.signal-row__date-end')).not.toBeNull()
    expect(offset.closest('.signal-date')).toBeNull()
    expect(screen.getByRole('button')).toContainElement(offset)
  })

  it('reflects the selected prop via aria-pressed', () => {
    renderCard({ log: makeLog(), selected: true })
    expect(screen.getByRole('button')).toHaveAttribute('aria-pressed', 'true')
  })

  it('is not pressed by default', () => {
    renderCard({ log: makeLog() })
    expect(screen.getByRole('button')).toHaveAttribute('aria-pressed', 'false')
  })

  it('calls onclick with the log id when clicked', async () => {
    const onclick = vi.fn()
    renderCard({ log: makeLog({ logRef: 'log-42' }), onclick })
    await userEvent.click(screen.getByRole('button'))
    expect(onclick).toHaveBeenCalledWith('log-42')
  })
})
