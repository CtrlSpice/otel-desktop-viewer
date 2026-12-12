// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { createRawSnippet } from 'svelte'
import { screen, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import { tick } from 'svelte'
import type { TimeContext } from '@/contexts/time-context.svelte'
import WorkspaceToolbar from './WorkspaceToolbar.svelte'
import { renderWithContexts } from '@/test/render-helpers'

const search = createRawSnippet(() => ({
  render: () => '<input type="search" aria-label="Search fixture" />',
}))

describe('WorkspaceToolbar', () => {
  it('keeps search visible with standalone refresh and time controls', () => {
    renderWithContexts(WorkspaceToolbar, { search })
    const bar = screen.getByRole('search', { name: 'Workspace search' })
    const refresh = screen.getByRole('button', { name: 'Refresh' })
    const field = screen.getByRole('searchbox', { name: 'Search fixture' })
    const time = screen.getByRole('button', { name: /^Change time range/ })

    const toolbar = screen.getByRole('toolbar', { name: 'Workspace controls' })
    expect(toolbar).toContainElement(refresh)
    expect(toolbar).toContainElement(time)
    expect(bar).not.toContainElement(refresh)
    expect(bar).toContainElement(field)
    expect(bar).not.toContainElement(time)
    expect(
      screen.queryByRole('combobox', { name: 'Result limit' })
    ).not.toBeInTheDocument()
    expect(time).toHaveAccessibleName('Change time range, Last 1 hr')
    expect(refresh).toHaveClass('text-base-content')
    expect(time).toHaveClass('text-base-content')
    expect(within(bar).queryAllByRole('button')).toHaveLength(0)
    expect(
      screen.queryByRole('button', { name: /Expand search|Collapse search/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /^Season:/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /theme active$/ })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Settings' })).toBeInTheDocument()
    expect(field).toBeVisible()
  })

  it('calls the supplied refresh handler', async () => {
    const onRefresh = vi.fn()
    renderWithContexts(WorkspaceToolbar, { search, onRefresh })
    await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(onRefresh).toHaveBeenCalledTimes(1)
  })

  it('preserves the refresh status and its accessible name', () => {
    const { container } = renderWithContexts(WorkspaceToolbar, {
      search,
      refreshPulse: true,
      refreshAsideTip: 'New traces',
    })
    expect(
      screen.getByRole('button', { name: 'Refresh: New traces' })
    ).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('New traces')
    expect(container.querySelector('.indicator-item')).toBeInTheDocument()
  })

  it('shows a bottom indicator while Live is enabled', async () => {
    const { container } = renderWithContexts(WorkspaceToolbar, {
      search,
      onRefresh: () => {},
    })
    const live = screen.getByRole('button', { name: 'Live' })
    expect(live).toHaveAttribute('aria-pressed', 'false')
    expect(container.querySelector('.indicator-item')).toBeNull()

    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'true')
    expect(container.querySelector('.indicator-item')).toBeInTheDocument()

    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'false')
    expect(container.querySelector('.indicator-item')).toBeNull()
  })

  it('pauses Live on custom or latest windows and snaps back to now when Live resumes', async () => {
    let timeContext: TimeContext | undefined
    renderWithContexts(
      WorkspaceToolbar,
      { search, onRefresh: () => {} },
      {
        onTimeContext: context => {
          timeContext = context
        },
      }
    )
    if (!timeContext) throw new Error('Expected TimeContext')

    const live = screen.getByRole('button', { name: 'Live' })
    timeContext.setSelection({ type: 'preset', durationMs: 300_000 })
    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'true')

    // Entering a custom range (e.g. chart zoom or custom apply) pauses Live.
    timeContext.setSelection({ type: 'custom', start: 1_000, end: 2_000 })
    await tick()
    expect(live).toHaveAttribute('aria-pressed', 'false')

    // Resuming Live from a custom range snaps back to the last preset window.
    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'true')
    expect(timeContext.selection).toEqual({
      type: 'preset',
      durationMs: 300_000,
    })
    expect(timeContext.presetAnchor).toBe('now')

    // Switching to Relative to latest data pauses Live.
    timeContext.setPresetAnchor('latest')
    await tick()
    expect(live).toHaveAttribute('aria-pressed', 'false')

    // Resuming Live from Relative to latest data snaps anchor back to now.
    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'true')
    expect(timeContext.presetAnchor).toBe('now')
    expect(timeContext.selection).toEqual({
      type: 'preset',
      durationMs: 300_000,
    })
  })

  it('keeps DateTimeFilter mounted in the DOM when hideTimeFilter hides it', () => {
    renderWithContexts(WorkspaceToolbar, { search, hideTimeFilter: true })
    expect(
      screen.queryByRole('button', { name: /^Change time range/ })
    ).toBeNull()
    const button = document.querySelector(
      'button[aria-label^="Change time range"]'
    )
    expect(button).not.toBeNull()
    expect(button?.closest('[style*="display: none"]')).not.toBeNull()
    expect(button).not.toBeVisible()
  })

  it('keeps Live active across empty stats polls before historical data arrives', async () => {
    let timeContext: TimeContext | undefined
    renderWithContexts(
      WorkspaceToolbar,
      { search, onRefresh: () => {} },
      {
        onTimeContext: context => {
          timeContext = context
        },
      }
    )
    if (!timeContext) throw new Error('Expected TimeContext')

    const live = screen.getByRole('button', { name: 'Live' })
    await userEvent.click(live)
    expect(live).toHaveAttribute('aria-pressed', 'true')

    timeContext.setLatestDataNs(null)
    await tick()

    const historicalNs = BigInt(Date.now() - 6 * 86_400_000) * 1_000_000n
    timeContext.setLatestDataNs(historicalNs)
    await tick()

    expect(timeContext.presetAnchor).toBe('now')
    expect(live).toHaveAttribute('aria-pressed', 'true')
  })
})
