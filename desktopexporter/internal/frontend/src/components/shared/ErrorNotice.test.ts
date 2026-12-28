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
  it('renders an inline alert without bold text, ASCII art, or DaisyUI alert chrome', () => {
    render(ErrorNotice, {
      props: { message: 'Could not load records.' },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--inline',
      'text-sm',
      'flex-wrap'
    )
    expect(
      [...alert.classList].some(
        name => name === 'alert' || name.startsWith('alert-')
      )
    ).toBe(false)
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)
    expect(alert).toHaveTextContent('Could not load records.')
  })

  it('keeps message and retry button as direct siblings in inline mode without detail', async () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        message: 'Could not load overview.',
        onRetry,
      },
    })

    const alert = screen.getByRole('alert')
    const messageEl = screen.getByText('Could not load overview.')
    expect(messageEl.parentElement).toBe(alert)

    const retry = within(messageEl.parentElement!).getByRole('button', {
      name: 'Retry',
    })
    expect(retry).toHaveAttribute('type', 'button')
    await fireEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('supports custom retryLabel and retryAriaLabel', async () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        message: 'Sort failed.',
        onRetry,
        retryLabel: 'Retry sort',
        retryAriaLabel: 'Retry sorting timeseries',
      },
    })

    const retry = screen.getByRole('button', {
      name: 'Retry sorting timeseries',
    })
    expect(retry).toHaveTextContent('Retry sort')
    await fireEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('wraps message and detail inside error-notice__body in inline mode', () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        message: 'Request failed.',
        detail: 'Check the local collector connection.',
        onRetry,
      },
    })

    const alert = screen.getByRole('alert')
    const messageEl = screen.getByText('Request failed.')
    const detailEl = screen.getByText('Check the local collector connection.')
    expect(messageEl.parentElement).toBe(detailEl.parentElement)
    expect(messageEl.parentElement).toHaveClass('error-notice__body')
    expect(messageEl.parentElement?.parentElement).toBe(alert)
    expect(
      within(alert).getByRole('button', { name: 'Retry' }).parentElement
    ).toBe(alert)
  })

  it('renders centered layout with detail and retry action without bold or ASCII art', async () => {
    const onRetry = vi.fn()
    render(ErrorNotice, {
      props: {
        layout: 'centered',
        message: 'Unable to chart histogram.',
        detail: 'Bucket boundaries do not match.',
        onRetry,
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass('error-notice', 'error-notice--centered')
    expect(
      [...alert.classList].some(
        name => name === 'alert' || name.startsWith('alert-')
      )
    ).toBe(false)
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)

    const content = alert.querySelector('.error-notice__content')
    expect(content).not.toBeNull()
    expect(screen.getByText('Unable to chart histogram.').tagName).toBe('P')
    expect(screen.getByText('Bucket boundaries do not match.').tagName).toBe(
      'P'
    )

    const retry = within(alert).getByRole('button', { name: 'Retry' })
    expect(retry.parentElement).toBe(content)
    await fireEvent.click(retry)
    expect(onRetry).toHaveBeenCalledTimes(1)
  })

  it('renders children, detailContent, and action snippets in both layouts', () => {
    const inlineView = render(ErrorNotice, {
      props: {
        children: textSnippet('<span>Custom message</span>'),
        detailContent: textSnippet('<span>Custom detail</span>'),
        action: textSnippet('<a href="#issues">View issue</a>'),
        onRetry: vi.fn(),
      },
    })

    const inlineAlert = screen.getByRole('alert')
    expect(inlineAlert).toHaveTextContent('Custom message')
    expect(inlineAlert).toHaveTextContent('Custom detail')
    expect(
      within(inlineAlert).getByRole('link', { name: 'View issue' })
    ).toHaveAttribute('href', '#issues')
    expect(within(inlineAlert).queryByRole('button')).not.toBeInTheDocument()
    inlineView.unmount()

    render(ErrorNotice, {
      props: {
        layout: 'centered',
        size: 'xs',
        children: textSnippet('<span>Centered snippet</span>'),
        detailContent: textSnippet('<span>Centered detail</span>'),
        action: textSnippet('<a href="https://example.com">Read docs</a>'),
      },
    })

    const centeredAlert = screen.getByRole('alert')
    expect(centeredAlert).toHaveTextContent('Centered snippet')
    expect(centeredAlert).toHaveTextContent('Centered detail')
    expect(screen.getByText('Centered snippet').closest('p')).toHaveClass(
      'text-xs'
    )
    expect(
      within(centeredAlert).getByRole('link', { name: 'Read docs' })
    ).toHaveAttribute('href', 'https://example.com')
  })

  it('applies size, truncate, and custom class props', () => {
    render(ErrorNotice, {
      props: {
        message: 'Very long error text',
        size: 'xs',
        truncate: true,
        class: 'px-4 py-2 justify-between',
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'text-xs',
      'flex-nowrap',
      'px-4',
      'py-2',
      'justify-between'
    )
    const messageEl = screen.getByText('Very long error text')
    expect(messageEl).toHaveClass('truncate')
    expect(messageEl).not.toHaveClass('break-words')
  })
})
