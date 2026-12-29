// @vitest-environment jsdom
import { createRawSnippet } from 'svelte'
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, within } from '@testing-library/svelte'
import ErrorNotice from './ErrorNotice.svelte'

function textSnippet(html: string) {
  return createRawSnippet(() => ({
    render: () => html,
  }))
}

describe('ErrorNotice', () => {
  it('renders a unified panel error card by default without alert chrome, ASCII art, or bold text', () => {
    render(ErrorNotice, {
      props: { message: 'Could not load records.' },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(
      [...alert.classList].some(
        name => name === 'alert' || name.startsWith('alert-')
      )
    ).toBe(false)
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)

    expect(alert.querySelector(':scope > .error-notice__dot')).toBeNull()
    expect(alert.firstElementChild).toHaveClass('error-notice__header')

    const title = screen.getByText('Could not load records.')
    expect(title.tagName).toBe('P')
    expect(title).toHaveClass('error-notice__title', 'break-words')

    const badge = alert.querySelector('.error-notice__badge')
    expect(badge).toHaveClass(
      'badge-count',
      'inline-flex',
      'shrink-0',
      'items-center',
      'gap-2',
      'error-notice__badge'
    )
    expect(badge).toHaveAttribute('aria-hidden', 'true')
    const dot = badge?.firstElementChild
    expect(dot).toHaveClass(
      'size-2',
      'shrink-0',
      'rounded-full',
      'error-notice__dot',
      'error-notice__dot--error'
    )
    expect(dot).toHaveAttribute('aria-hidden', 'true')
    expect(dot?.nextElementSibling?.tagName).toBe('SPAN')
    expect(dot?.nextElementSibling).toHaveTextContent('[error]')
    expect(badge).toHaveTextContent('[error]')
  })

  it('supports warning tone, inset surface, and status role', () => {
    render(ErrorNotice, {
      props: {
        message: 'Partial preview (first 2 MiB)',
        tone: 'warning',
        surface: 'inset',
        role: 'status',
      },
    })

    const notice = screen.getByRole('status')
    expect(notice).toHaveClass(
      'error-notice',
      'error-notice--warning',
      'error-notice--inset'
    )

    expect(notice.querySelector(':scope > .error-notice__dot')).toBeNull()
    expect(notice.firstElementChild).toHaveClass('error-notice__header')

    const badge = notice.querySelector('.error-notice__badge')
    expect(badge).toHaveClass(
      'badge-count',
      'inline-flex',
      'shrink-0',
      'items-center',
      'gap-2',
      'error-notice__badge'
    )
    expect(badge).toHaveAttribute('aria-hidden', 'true')
    const dot = badge?.firstElementChild
    expect(dot).toHaveClass(
      'size-2',
      'shrink-0',
      'rounded-full',
      'error-notice__dot',
      'error-notice__dot--warning'
    )
    expect(dot).not.toHaveClass('error-notice__dot--error')
    expect(dot).toHaveAttribute('aria-hidden', 'true')
    expect(dot?.nextElementSibling?.tagName).toBe('SPAN')
    expect(dot?.nextElementSibling).toHaveTextContent('[warning]')
    expect(badge).toHaveTextContent('[warning]')
  })

  it('renders single-line onRetry inside trailing alongside the badge when no detail is present', async () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        message: 'Could not load overview.',
        onRetry,
        retryLabel: 'Retry sort',
        retryAriaLabel: 'Retry sorting timeseries',
      },
    })

    const alert = screen.getByRole('alert')
    const trailing = alert.querySelector('.error-notice__trailing')
    expect(trailing).not.toBeNull()

    const retry = within(trailing as HTMLElement).getByRole('button', {
      name: 'Retry sorting timeseries',
    })
    expect(retry).toHaveAttribute('type', 'button')
    expect(retry).toHaveTextContent('Retry sort')
    expect(retry).toHaveClass('error-notice__retry', 'font-normal')
    expect(retry).not.toHaveClass('error-notice__retry--block')
    const badge = trailing?.querySelector('.error-notice__badge')
    expect(badge).toHaveTextContent('[error]')
    expect(retry.nextElementSibling).toBe(badge)
    expect(alert.querySelector('.error-notice__actions')).toBeNull()

    await fireEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('renders detail in error-notice__detail and places retry in error-notice__actions below detail', async () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        message: 'Request failed.',
        detail: 'Check the local collector connection.',
        onRetry,
      },
    })

    const alert = screen.getByRole('alert')
    const detail = screen.getByText('Check the local collector connection.')
    expect(detail.tagName).toBe('P')
    expect(detail).toHaveClass('error-notice__detail')

    const trailing = alert.querySelector('.error-notice__trailing')
    expect(within(trailing as HTMLElement).queryByRole('button')).toBeNull()
    expect(trailing?.querySelector('.error-notice__badge')).toHaveTextContent(
      '[error]'
    )

    const actions = alert.querySelector('.error-notice__actions')
    expect(actions).not.toBeNull()
    expect(
      [...alert.children].map(child => child.className.split(' ')[0])
    ).toEqual([
      'error-notice__header',
      'error-notice__detail',
      'error-notice__actions',
    ])
    const retry = within(actions as HTMLElement).getByRole('button', {
      name: 'Retry',
    })
    expect(retry).toHaveClass(
      'error-notice__retry',
      'error-notice__retry--block'
    )

    await fireEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('renders children, detailContent, and action snippets with action taking precedence over onRetry', () => {
    const singleLine = render(ErrorNotice, {
      props: {
        children: textSnippet('<span>Inline custom</span>'),
        action: textSnippet('<a href="#help">Learn more</a>'),
        onRetry: vi.fn(),
      },
    })

    const singleAlert = screen.getByRole('alert')
    expect(singleAlert).toHaveTextContent('Inline custom')
    const singleTrailing = singleAlert.querySelector('.error-notice__trailing')
    const singleLink = within(singleTrailing as HTMLElement).getByRole('link', {
      name: 'Learn more',
    })
    expect(singleLink).toHaveAttribute('href', '#help')
    expect(singleLink.nextElementSibling).toBe(
      singleTrailing?.querySelector('.error-notice__badge')
    )
    expect(within(singleAlert).queryByRole('button')).not.toBeInTheDocument()
    singleLine.unmount()

    render(ErrorNotice, {
      props: {
        children: textSnippet('<span>Custom message</span>'),
        detailContent: textSnippet('<span>Custom detail</span>'),
        action: textSnippet('<a href="#issues">View issue</a>'),
        onRetry: vi.fn(),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent('Custom message')
    expect(alert.querySelector('.error-notice__detail')).toHaveTextContent(
      'Custom detail'
    )
    const actions = alert.querySelector('.error-notice__actions')
    expect(
      within(actions as HTMLElement).getByRole('link', { name: 'View issue' })
    ).toHaveAttribute('href', '#issues')
    expect(within(alert).queryByRole('button')).not.toBeInTheDocument()
  })

  it('applies truncate and custom class props', () => {
    render(ErrorNotice, {
      props: {
        message: 'Very long error text',
        truncate: true,
        class: 'mt-2 custom-notice',
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass('mt-2', 'custom-notice')

    const header = alert.querySelector('.error-notice__header')
    expect(header).toHaveClass('error-notice__header--truncate')

    const title = screen.getByText('Very long error text')
    expect(title).toHaveClass('truncate')
    expect(title).not.toHaveClass('break-words')
  })
})
