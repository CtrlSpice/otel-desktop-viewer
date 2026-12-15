// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import { tick } from 'svelte'
import ErrorNavigationBadge from './ErrorNavigationBadge.svelte'

describe('ErrorNavigationBadge position', () => {
  it('groups the position and err label while retaining the live announcement', () => {
    const { container } = render(ErrorNavigationBadge, {
      count: 2,
      index: 1,
      previous: false,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
    })
    const position = screen.getByText('[1/2 err]')
    expect(position).toHaveClass('error-nav__position')
    expect(position).toHaveAttribute('aria-live', 'polite')
    expect(container.querySelector('.error-nav__dot')).toHaveAttribute(
      'aria-hidden',
      'true'
    )
  })

  it('shows the total without a position when no error is selected', () => {
    render(ErrorNavigationBadge, {
      count: 2,
      previous: false,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
    })
    expect(screen.getByText('[2 err]')).toBeInTheDocument()
  })

  it('supports dotless custom-unit stepping with an accessible position label', () => {
    const { container } = render(ErrorNavigationBadge, {
      count: 3,
      index: 2,
      previous: true,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
      positionAriaLabel: 'Trial 2 of 3',
    })
    expect(container.querySelector('.error-nav__dot')).toBeNull()
    const position = screen.getByLabelText('Trial 2 of 3')
    expect(position).toHaveTextContent('[2/3 trials]')
    expect(screen.getByRole('button', { name: 'Previous trial' })).toBeEnabled()
    expect(screen.getByRole('button', { name: 'Next trial' })).toBeEnabled()
  })

  it('moves focus to the opposite enabled button when stepping onto the first or last item', async () => {
    const view = render(ErrorNavigationBadge, {
      count: 3,
      index: 2,
      previous: true,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })

    const prevButton = screen.getByRole('button', { name: 'Previous trial' })
    const nextButton = screen.getByRole('button', { name: 'Next trial' })

    prevButton.focus()
    expect(document.activeElement).toBe(prevButton)

    await view.rerender({
      count: 3,
      index: 1,
      previous: false,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    await tick()
    expect(prevButton).toBeDisabled()
    expect(document.activeElement).toBe(nextButton)

    await view.rerender({
      count: 3,
      index: 2,
      previous: true,
      next: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    nextButton.focus()
    expect(document.activeElement).toBe(nextButton)

    await view.rerender({
      count: 3,
      index: 3,
      previous: true,
      next: false,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    await tick()
    expect(nextButton).toBeDisabled()
    expect(document.activeElement).toBe(prevButton)

    // When busy ends and the previously focused button is now disabled, move focus to the opposite button.
    await view.rerender({
      count: 3,
      index: 2,
      previous: true,
      next: true,
      busy: false,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    prevButton.focus()
    await view.rerender({
      count: 3,
      index: 2,
      previous: true,
      next: true,
      busy: true,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    await view.rerender({
      count: 3,
      index: 1,
      previous: false,
      next: true,
      busy: false,
      onPrevious: vi.fn(),
      onNext: vi.fn(),
      unit: 'trials',
      noun: 'trial',
      showDot: false,
    })
    await tick()
    expect(document.activeElement).toBe(nextButton)

    view.unmount()
  })
})
