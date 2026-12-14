// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import { tick } from 'svelte'
import PrimaryNavigation, { isNavItemActive } from './PrimaryNavigation.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

const mockFeatures = vi.hoisted(() => {
  let current = false
  const subscribers = new Set<(value: boolean) => void>()
  return {
    evalsEnabled: {
      subscribe(run: (value: boolean) => void) {
        run(current)
        subscribers.add(run)
        return () => {
          subscribers.delete(run)
        }
      },
    },
    setEvalsEnabled(value: boolean) {
      current = value
      for (const run of subscribers) run(current)
    },
  }
})

vi.mock('@/state/features', () => ({
  evalsEnabled: mockFeatures.evalsEnabled,
}))

function renderTabs() {
  return renderWithContexts(PrimaryNavigation, {})
}

describe('isNavItemActive', () => {
  it('treats home as active only on the root path', () => {
    expect(isNavItemActive('home', '/')).toBe(true)
    expect(isNavItemActive('home', '/traces')).toBe(false)
  })

  it('treats a signal as active on its list path', () => {
    expect(isNavItemActive('traces', '/traces')).toBe(true)
    expect(isNavItemActive('metrics', '/metrics')).toBe(true)
    expect(isNavItemActive('logs', '/logs')).toBe(true)
  })

  it('treats a signal as active on a nested item path', () => {
    expect(isNavItemActive('traces', '/traces/abc')).toBe(true)
    expect(isNavItemActive('metrics', '/metrics/some.metric')).toBe(true)
    expect(isNavItemActive('logs', '/logs/log-1')).toBe(true)
  })

  it('does not match a path that merely starts with the signal name', () => {
    expect(isNavItemActive('traces', '/tracesfoo')).toBe(false)
    expect(isNavItemActive('metrics', '/metricsfoo')).toBe(false)
    expect(isNavItemActive('logs', '/logsfoo')).toBe(false)
  })

  it('does not match a different signal', () => {
    expect(isNavItemActive('traces', '/metrics')).toBe(false)
    expect(isNavItemActive('logs', '/traces/abc')).toBe(false)
  })

  it('is never active for an unknown nav id', () => {
    for (const id of ['nope', 'toString', 'constructor']) {
      for (const path of ['/', '/traces', '/metrics/abc', '/anything']) {
        expect(isNavItemActive(id, path)).toBe(false)
      }
    }
  })
})

describe('PrimaryNavigation', () => {
  it('keeps known totals on inactive tabs and distinguishes zero from unavailable', async () => {
    setTestUrl('/')
    renderWithContexts(PrimaryNavigation, {
      counts: { home: 9, traces: 62, logs: 0 },
    })
    const logs = screen.getByRole('link', { name: /^Logs(?: \[|$)/ })
    expect(logs).toHaveAccessibleName('Logs [0]')
    expect(logs).toHaveAccessibleDescription('Stored logs: [0]')
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).toHaveAccessibleDescription('Stored traces: [62]')
    expect(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    ).not.toHaveAttribute('aria-describedby')
    await userEvent.click(logs)
    expect(
      screen.getByRole('link', { name: /^Home(?: \[|$)/ })
    ).toHaveAccessibleDescription('Stored services: [9]')
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).toHaveAccessibleDescription('Stored traces: [62]')
  })
  it('renders a labelled tab for each signal', () => {
    setTestUrl('/traces')
    renderTabs()
    for (const label of ['Home', 'Traces', 'Metrics', 'Logs']) {
      expect(screen.getByRole('link', { name: label })).toBeInTheDocument()
      expect(screen.getByText(label)).toBeVisible()
    }
  })

  it('marks the tab matching the current URL as the current page', () => {
    setTestUrl('/metrics')
    renderTabs()
    expect(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    ).toHaveAttribute('aria-current', 'page')
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).not.toHaveAttribute('aria-current')
    expect(
      screen.getByRole('link', { name: /^Logs(?: \[|$)/ })
    ).not.toHaveAttribute('aria-current')
  })

  it('marks a signal tab as current while an item of that signal is open', () => {
    setTestUrl('/logs/log-42')
    renderTabs()
    expect(
      screen.getByRole('link', { name: /^Logs(?: \[|$)/ })
    ).toHaveAttribute('aria-current', 'page')
  })

  it('applies primary colour only to the current tab icon', async () => {
    setTestUrl('/metrics')
    renderTabs()
    const metrics = screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    const logs = screen.getByRole('link', { name: /^Logs(?: \[|$)/ })

    expect(metrics.querySelector('svg')).toHaveClass('text-primary')
    expect(logs.querySelector('svg')).not.toHaveClass('text-primary')
    expect(metrics).not.toHaveClass('text-primary')
    expect(screen.getByText('Metrics')).not.toHaveClass('text-primary')

    await userEvent.click(logs)

    expect(logs.querySelector('svg')).toHaveClass('text-primary')
    expect(metrics.querySelector('svg')).not.toHaveClass('text-primary')
    expect(logs).not.toHaveClass('text-primary')
    expect(screen.getByText('Logs')).not.toHaveClass('text-primary')
  })

  it('marks Home as current on the root path', () => {
    setTestUrl('/')
    renderTabs()
    expect(
      screen.getByRole('link', { name: /^Home(?: \[|$)/ })
    ).toHaveAttribute('aria-current', 'page')
    for (const label of ['Traces', 'Metrics', 'Logs']) {
      expect(screen.getByRole('link', { name: label })).not.toHaveAttribute(
        'aria-current'
      )
    }
  })

  it('navigates to the signal list when its tab is clicked', async () => {
    setTestUrl('/traces')
    renderTabs()
    await userEvent.click(screen.getByRole('link', { name: /^Logs(?: \[|$)/ }))
    expect(window.location.pathname).toBe('/logs')
  })

  it('navigates Home through the primary tab strip', async () => {
    setTestUrl('/traces/abc?span=selected')
    renderTabs()
    const home = screen.getByRole('link', { name: /^Home(?: \[|$)/ })
    expect(home).toHaveAttribute('href', '/')
    expect(
      screen.getByRole('navigation', { name: 'Primary' })
    ).toContainElement(home)
    await userEvent.click(home)
    expect(window.location.pathname).toBe('/')
    expect(window.location.search).toBe('')
    expect(home).toHaveAttribute('aria-current', 'page')
  })

  it('moves the current-page marker to the tab that was clicked', async () => {
    setTestUrl('/traces')
    renderTabs()
    await userEvent.click(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    )
    expect(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    ).toHaveAttribute('aria-current', 'page')
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).not.toHaveAttribute('aria-current')
  })

  it('leaves the trace item path for the trace list when Traces is clicked', async () => {
    setTestUrl('/traces/abc')
    renderTabs()
    await userEvent.click(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    )
    expect(window.location.pathname).toBe('/traces')
  })

  it('preserves the active time window in each real href', () => {
    setTestUrl('/traces?start=10&end=20&span=old')
    renderTabs()
    expect(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    ).toHaveAttribute('href', '/metrics?start=10&end=20')
  })

  it('leaves modified clicks to native anchor handling', () => {
    setTestUrl('/traces')
    renderTabs()
    const link = screen.getByRole('link', { name: /^Logs(?: \[|$)/ })
    const event = new MouseEvent('click', {
      bubbles: true,
      cancelable: true,
      ctrlKey: true,
    })
    let preventedByComponent = false
    link.addEventListener(
      'click',
      clickEvent => {
        preventedByComponent = clickEvent.defaultPrevented
        clickEvent.preventDefault()
      },
      { once: true }
    )

    link.dispatchEvent(event)
    expect(preventedByComponent).toBe(false)
    expect(window.location.pathname).toBe('/traces')
  })

  it('omits count badges and aria-describedby when a count is null', () => {
    setTestUrl('/')
    renderWithContexts(PrimaryNavigation, {
      counts: {
        home: null,
        traces: 2,
      },
    })
    const home = screen.getByRole('link', { name: 'Home' })
    expect(home).toHaveAccessibleName('Home')
    expect(home).not.toHaveAttribute('aria-describedby')
    expect(home.textContent).not.toContain('null')
    expect(screen.getByRole('link', { name: 'Traces [2]' })).toBeInTheDocument()
  })

  it('provides icon-only collapse hooks and bottom tooltips matching Header tabs', () => {
    setTestUrl('/traces')
    renderWithContexts(PrimaryNavigation, {
      counts: { traces: 4 },
    })
    const nav = screen.getByRole('navigation', { name: 'Primary' })
    expect(nav).not.toHaveClass('tabs-border')

    const traces = screen.getByRole('link', { name: 'Traces [4]' })
    expect(traces).toHaveClass('tooltip', 'tooltip-bottom')
    expect(traces).toHaveAttribute('data-tip', 'Traces [4]')
    expect(
      traces.querySelector('.primary-navigation__label')
    ).toHaveTextContent('Traces')
    expect(
      traces.querySelector('.primary-navigation__count')
    ).toHaveTextContent('[4]')
  })

  it('keeps jsdom 0-width host expanded, renders Evals count without experimental badge, and preserves active tab in compact mode', async () => {
    setTestUrl('/evals')
    mockFeatures.setEvalsEnabled(true)

    let availableWidth = 0
    const resizeHandlers: Array<() => void> = []
    class MockResizeObserver implements ResizeObserver {
      constructor(cb: ResizeObserverCallback) {
        resizeHandlers.push(() => {
          cb([], this)
        })
      }
      observe(_target: Element, _options?: ResizeObserverOptions) {}
      disconnect() {}
      unobserve(_target: Element) {}
    }
    vi.stubGlobal('ResizeObserver', MockResizeObserver)

    function triggerResize() {
      for (const fire of resizeHandlers) fire()
    }

    try {
      const view = renderWithContexts(PrimaryNavigation, {
        counts: { home: 1, traces: 2 },
      })
      const nav = screen.getByRole('navigation', { name: 'Primary' })
      const host = nav.parentElement!
      Object.defineProperty(host, 'clientWidth', {
        configurable: true,
        get: () => availableWidth,
      })

      // In jsdom (clientWidth === 0), stays unmeasured and expanded by default.
      expect(nav).not.toHaveAttribute('data-measured')
      expect(nav).not.toHaveClass('primary-navigation--compact')

      if (__EVALS_BUILT__) {
        const evalsLink = screen.getByRole('link', { name: 'Evals' })
        expect(nav).not.toHaveTextContent('[experimental]')
        expect(evalsLink).toHaveAttribute('aria-current', 'page')
        const placeholderCount = evalsLink.querySelector(
          '.primary-navigation__count'
        )
        expect(placeholderCount).not.toBeNull()
        expect(placeholderCount).toHaveClass('invisible')
        await view.rerender({
          componentProps: { counts: { home: 1, traces: 2, evals: 7 } },
        })
        const populatedLink = screen.getByRole('link', { name: 'Evals [7]' })
        expect(
          populatedLink.querySelector('.primary-navigation__count')
        ).toHaveTextContent('Stored evals: [7]')
      }

      const fullWidth = 740
      const compactWidth = 420
      Object.defineProperty(nav, 'scrollWidth', {
        configurable: true,
        get: () => {
          if (nav.dataset.measuring === 'full') return fullWidth
          if (nav.dataset.measuring === 'compact') return compactWidth
          return nav.classList.contains('primary-navigation--all-icons')
            ? 210
            : nav.classList.contains('primary-navigation--compact')
              ? compactWidth
              : fullWidth
        },
      })

      // Narrow host -> collapses inactive tabs while keeping active tab in full.
      availableWidth = 680
      triggerResize()
      await tick()
      expect(nav).toHaveAttribute('data-measured', 'true')
      expect(nav).toHaveClass('primary-navigation--compact')
      expect(nav).not.toHaveClass('primary-navigation--all-icons')

      // Within 6px hysteresis band (743 < 740 + 6) -> stays compact without flickering.
      availableWidth = 743
      triggerResize()
      await tick()
      expect(nav).toHaveClass('primary-navigation--compact')

      // Past hysteresis band (747 >= 740 + 6) -> expands back smoothly.
      availableWidth = 747
      triggerResize()
      await tick()
      expect(nav).not.toHaveClass('primary-navigation--compact')
      expect(nav).not.toHaveClass('primary-navigation--all-icons')

      // Dropping just below needed + 1 -> collapses inactive tabs again cleanly.
      availableWidth = 740
      triggerResize()
      await tick()
      expect(nav).toHaveClass('primary-navigation--compact')
      expect(nav).not.toHaveClass('primary-navigation--all-icons')

      // Ultra-narrow host (< compactWidth + 1) -> engages all-icons fallback.
      availableWidth = 380
      triggerResize()
      await tick()
      expect(nav).toHaveClass('primary-navigation--compact')
      expect(nav).toHaveClass('primary-navigation--all-icons')

      view.unmount()
    } finally {
      vi.unstubAllGlobals()
      mockFeatures.setEvalsEnabled(false)
      vi.restoreAllMocks()
    }
  })
})
