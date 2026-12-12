// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createRawSnippet } from 'svelte'
import { screen, waitFor } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SignalListDrawer from './SignalListDrawer.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

type DrawerItem = { id: string; name: string }

const DRAWER_OPEN_KEY = 'signal-drawer:open'

const items: DrawerItem[] = [
  { id: 'trace-1', name: 'GET /checkout' },
  { id: 'trace-2', name: 'POST /orders' },
]

const itemSnippet = createRawSnippet<[DrawerItem, boolean]>(
  (item, selected) => ({
    render: () => `<p>${item().name}${selected() ? ' (selected)' : ''}</p>`,
  })
)

const keyboardItemSnippet = createRawSnippet<[DrawerItem, boolean]>(
  (item, selected) => ({
    render: () =>
      `<button type="button">${item().name}${selected() ? ' (selected)' : ''}</button>`,
  })
)

const pageContent = createRawSnippet(() => ({
  render: () => '<p>page body</p>',
}))

const focusablePageContent = createRawSnippet(() => ({
  render: () => '<button type="button">Page action</button>',
}))

const footer = createRawSnippet(() => ({
  render: () => '<p>2 traces</p>',
}))

const drawerSearch = createRawSnippet(() => ({
  render: () => '<p>search box</p>',
}))

const drawerChromeToolbar = createRawSnippet(() => ({
  render: () => '<p>sort control</p>',
}))

// Instantiation expression pins the drawer's generic to DrawerItem; passing
// the bare component would collapse T to unknown and reject our snippet.
const TypedDrawer = SignalListDrawer<DrawerItem>

function drawerProps(props: Record<string, unknown> = {}) {
  return {
    items,
    selectedID: null,
    drawerID: 'traces-drawer',
    label: 'Traces',
    itemSnippet,
    children: pageContent,
    ...props,
  }
}

function renderDrawer(props: Record<string, unknown> = {}) {
  return renderWithContexts(TypedDrawer, drawerProps(props))
}

function mountedRows() {
  return Array.from(
    document.querySelectorAll<HTMLElement>('.signal-drawer__item')
  ).map(wrapper => ({
    key: wrapper.dataset.drawerItemKey,
    control: wrapper.querySelector<HTMLButtonElement>('button')!,
  }))
}

describe('SignalListDrawer', () => {
  it('renders the page content beside the drawer', () => {
    setTestUrl('/traces')
    renderDrawer()
    expect(screen.getByText('page body')).toBeInTheDocument()
  })

  it('renders a row per item using the caller-provided snippet', () => {
    setTestUrl('/traces')
    renderDrawer()
    expect(screen.getByText('GET /checkout')).toBeInTheDocument()
    expect(screen.getByText('POST /orders')).toBeInTheDocument()
  })

  it('tells the item snippet which row is selected', () => {
    setTestUrl('/traces/trace-2')
    renderDrawer({ selectedID: 'trace-2' })
    expect(screen.getByText('POST /orders (selected)')).toBeInTheDocument()
    expect(screen.getByText('GET /checkout')).toBeInTheDocument()
  })

  it('renders the footer snippet', () => {
    setTestUrl('/traces')
    renderDrawer({ footer })
    expect(screen.getByText('2 traces')).toBeInTheDocument()
  })

  it('renders the search and chrome toolbar snippets', () => {
    setTestUrl('/traces')
    renderDrawer({ drawerSearch, drawerChromeToolbar })
    expect(screen.getByText('search box')).toBeInTheDocument()
    expect(screen.getByText('sort control')).toBeInTheDocument()
  })
})

describe('SignalListDrawer empty and loading states', () => {
  it('shows an empty state naming the signal when there are no items', () => {
    setTestUrl('/traces')
    renderDrawer({ items: [] })
    expect(screen.getByRole('status')).toHaveTextContent('No traces found')
  })

  it('suggests widening the time range in the empty state', () => {
    setTestUrl('/traces')
    renderDrawer({ items: [] })
    expect(screen.getByRole('status')).toHaveTextContent(
      'Try widening the time range or clearing the search.'
    )
  })

  it('withholds the empty state while the first fetch is loading', () => {
    setTestUrl('/traces')
    renderDrawer({ items: [], loading: true })
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })

  it('removes the viewport tab stop when an empty list receives items', async () => {
    setTestUrl('/traces')
    const view = renderDrawer({ items: [] })
    expect(
      screen.queryByRole('region', { name: 'Traces list' })
    ).not.toBeInTheDocument()

    await view.rerender({
      component: TypedDrawer,
      componentProps: drawerProps(),
    })

    const viewport = await screen.findByRole('region', { name: 'Traces list' })
    await waitFor(() => expect(viewport).toHaveAttribute('tabindex', '-1'))
  })

  it('keeps the search and time controls reachable when there are no results', () => {
    setTestUrl('/traces')
    renderDrawer({ items: [], drawerSearch })
    expect(screen.getByText('search box')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).toBeInTheDocument()
  })
})

describe('SignalListDrawer navigation', () => {
  it('marks the destination for the signal in the URL as current', () => {
    setTestUrl('/metrics')
    renderDrawer({ label: 'Metrics' })
    expect(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    ).toHaveAttribute('aria-current', 'page')
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).not.toHaveAttribute('aria-current')
  })

  it('marks no signal destination current when the URL matches no signal', () => {
    setTestUrl('/')
    renderDrawer()
    for (const name of ['Traces', 'Metrics', 'Logs']) {
      expect(screen.getByRole('link', { name })).not.toHaveAttribute(
        'aria-current'
      )
    }
  })

  it('navigates to another signal when its tab is clicked', async () => {
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByRole('link', { name: /^Logs(?: \[|$)/ }))
    expect(window.location.pathname).toBe('/logs')
  })

  it('navigates home when the home button is clicked', async () => {
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByRole('link', { name: /^Home(?: \[|$)/ }))
    expect(window.location.pathname).toBe('/')
  })

  it('uses real hrefs that preserve the active time window', () => {
    setTestUrl('/traces?start=10&end=20&span=old')
    renderDrawer()
    expect(
      screen.getByRole('link', { name: /^Logs(?: \[|$)/ })
    ).toHaveAttribute('href', '/logs?start=10&end=20')
    expect(
      screen.getByRole('link', { name: /^Home(?: \[|$)/ })
    ).toHaveAttribute('href', '/')
  })

  it('does not intercept modified signal or Home clicks', () => {
    setTestUrl('/traces')
    renderDrawer()
    for (const name of ['Logs', 'Home']) {
      const link = screen.getByRole('link', { name })
      const event = new MouseEvent('click', {
        bubbles: true,
        cancelable: true,
        metaKey: true,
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
    }
    expect(window.location.pathname).toBe('/traces')
  })
})

describe('SignalListDrawer list keyboard navigation', () => {
  it('labels the viewport without making it a second list tab stop', async () => {
    setTestUrl('/traces')
    renderDrawer({ itemSnippet: keyboardItemSnippet })
    const viewport = screen.getByRole('region', { name: 'Traces list' })

    await waitFor(() => expect(viewport).toHaveAttribute('tabindex', '-1'))
  })

  it('keeps one row in the tab order and moves focus with list keys', async () => {
    setTestUrl('/traces')
    renderDrawer({ itemSnippet: keyboardItemSnippet })
    const user = userEvent.setup()
    const first = screen.getByRole('button', { name: 'GET /checkout' })
    const second = screen.getByRole('button', { name: 'POST /orders' })

    await waitFor(() => expect(first).toHaveAttribute('tabindex', '0'))
    expect(second).toHaveAttribute('tabindex', '-1')
    first.focus()
    await user.keyboard('{ArrowDown}')
    await waitFor(() => expect(second).toHaveFocus())
    expect(first).toHaveAttribute('tabindex', '-1')
    expect(second).toHaveAttribute('tabindex', '0')

    await user.keyboard('{Home}')
    await waitFor(() => expect(first).toHaveFocus())
  })

  it('preserves a mounted roving item through a long-list reorder', async () => {
    const longItems = Array.from({ length: 40 }, (_, index) => ({
      id: `item-${index}`,
      name: `Item ${index}`,
    }))
    setTestUrl('/traces')
    const view = renderDrawer({
      items: longItems,
      itemSnippet: keyboardItemSnippet,
    })
    const stable = await screen.findByRole('button', { name: 'Item 5' })
    stable.focus()
    await waitFor(() => expect(stable).toHaveAttribute('tabindex', '0'))

    const reordered = [
      ...longItems.slice(0, 4),
      longItems[5],
      longItems[4],
      ...longItems.slice(6),
    ]
    await view.rerender({
      component: TypedDrawer,
      componentProps: drawerProps({
        items: reordered,
        itemSnippet: keyboardItemSnippet,
      }),
    })

    const stableAfter = await screen.findByRole('button', { name: 'Item 5' })
    await waitFor(() => expect(stableAfter).toHaveAttribute('tabindex', '0'))
    expect(stableAfter).toHaveFocus()
  })

  it('chooses one mounted fallback after long-list reorder and replacement without stealing external focus', async () => {
    const longItems = Array.from({ length: 40 }, (_, index) => ({
      id: `item-${index}`,
      name: `Item ${index}`,
    }))
    setTestUrl('/traces')
    const view = renderDrawer({
      items: longItems,
      itemSnippet: keyboardItemSnippet,
    })
    const oldRoving = await screen.findByRole('button', { name: 'Item 5' })
    oldRoving.focus()
    await waitFor(() => expect(oldRoving).toHaveAttribute('tabindex', '0'))
    const external = screen.getByRole('link', { name: /^Home(?: \[|$)/ })
    external.focus()

    const reordered = [
      ...longItems.filter(item => item.id !== 'item-5'),
      longItems[5],
    ]
    await view.rerender({
      component: TypedDrawer,
      componentProps: drawerProps({
        items: reordered,
        itemSnippet: keyboardItemSnippet,
      }),
    })

    await waitFor(() => {
      const rows = mountedRows()
      expect(rows.length).toBeLessThan(longItems.length)
      const tabbable = rows.filter(row => row.control.tabIndex === 0)
      expect(tabbable).toHaveLength(1)
      expect(tabbable[0].key).not.toBe('item-5')
    })
    expect(external).toHaveFocus()

    const replacement = Array.from({ length: 40 }, (_, index) => ({
      id: `replacement-${index}`,
      name: `Replacement ${index}`,
    }))
    await view.rerender({
      component: TypedDrawer,
      componentProps: drawerProps({
        items: replacement,
        itemSnippet: keyboardItemSnippet,
      }),
    })

    await waitFor(() => {
      const tabbable = mountedRows().filter(row => row.control.tabIndex === 0)
      expect(tabbable).toHaveLength(1)
      expect(tabbable[0].key).toMatch(/^replacement-/)
    })
    expect(external).toHaveFocus()
  })

  it('scrolls the list back to top when sortKey changes without snapping back to the selected row', async () => {
    const scrollToSpy = vi
      .spyOn(Element.prototype, 'scrollTo')
      .mockImplementation(function (
        this: Element,
        optionsOrX?: ScrollToOptions | number,
        y?: number
      ) {
        if (typeof optionsOrX === 'number') {
          this.scrollTop = y ?? 0
        } else if (optionsOrX?.top !== undefined) {
          this.scrollTop = optionsOrX.top
        }
      })

    try {
      const longItems = Array.from({ length: 50 }, (_, index) => ({
        id: `item-${index}`,
        name: `Item ${index}`,
      }))
      setTestUrl('/traces/item-25')
      const view = renderDrawer({
        items: longItems,
        selectedID: 'item-25',
        sortKey: 'startTime:desc',
        itemSnippet: keyboardItemSnippet,
      })

      const viewport = await screen.findByRole('region', {
        name: 'Traces list',
      })
      viewport.scrollTop = 2400
      viewport.dispatchEvent(new Event('scroll'))
      await new Promise(resolve => requestAnimationFrame(resolve))
      scrollToSpy.mockClear()

      const reversed = [...longItems].reverse()
      await view.rerender({
        component: TypedDrawer,
        componentProps: drawerProps({
          items: reversed,
          selectedID: 'item-25',
          sortKey: 'rootSpanName:asc',
          itemSnippet: keyboardItemSnippet,
        }),
      })

      await waitFor(() => expect(viewport.scrollTop).toBe(0))
      expect(scrollToSpy).toHaveBeenCalledWith({
        top: 0,
        behavior: 'instant',
      })
      expect(
        await screen.findByRole('button', { name: 'Item 49' })
      ).toBeInTheDocument()
    } finally {
      scrollToSpy.mockRestore()
    }
  })
})

describe('SignalListDrawer refresh control', () => {
  it('omits the refresh button when no refresh handler is given', () => {
    setTestUrl('/traces')
    renderDrawer()
    expect(
      screen.queryByRole('button', { name: 'Refresh' })
    ).not.toBeInTheDocument()
  })

  it('calls the refresh handler when the refresh button is clicked', async () => {
    setTestUrl('/traces')
    const onRefresh = vi.fn()
    renderDrawer({ onRefresh })
    await userEvent.click(screen.getByRole('button', { name: 'Refresh' }))
    expect(onRefresh).toHaveBeenCalledTimes(1)
  })

  it('announces pending data on the refresh button when new data arrives', () => {
    setTestUrl('/traces')
    renderDrawer({
      onRefresh: vi.fn(),
      refreshPulse: true,
      refreshAsideTip: '3 new traces',
    })
    expect(
      screen.getByRole('button', { name: 'Refresh: 3 new traces' })
    ).toBeInTheDocument()
    expect(screen.getByText('3 new traces')).toBeInTheDocument()
  })
})

describe('SignalListDrawer collapse behaviour', () => {
  it('keeps the same search input and controls outside the drawer when collapsed', async () => {
    setTestUrl('/traces')
    const search = createRawSnippet(() => ({
      render: () => '<input aria-label="Search traces" type="search" />',
    }))
    renderDrawer({
      drawerSearch: search,
      drawerChromeToolbar,
      onRefresh: vi.fn(),
    })
    const input = screen.getByRole('searchbox', { name: 'Search traces' })
    await userEvent.type(input, 'service.name = checkout')
    await userEvent.click(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    )
    expect(screen.getByRole('searchbox', { name: 'Search traces' })).toBe(input)
    expect(input).toHaveValue('service.name = checkout')
    expect(input.closest('.drawer-side')).toBeNull()
    expect(screen.getByText('sort control')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Refresh' })).toBeVisible()
  })

  it('opens by default when no preference is stored', () => {
    setTestUrl('/traces')
    renderDrawer()
    expect(
      screen.getByRole('link', { name: /^Traces(?: \[|$)/ })
    ).toBeInTheDocument()
    expect(screen.queryByLabelText('Open sidebar')).not.toBeInTheDocument()
  })

  it('collapses the list while keeping navigation above it', async () => {
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByLabelText('Collapse sidebar'))
    expect(screen.getByLabelText('Open sidebar')).toBeInTheDocument()
    expect(
      screen
        .getByRole('navigation', { name: 'Primary' })
        .closest('.drawer-side')
    ).toBeNull()
  })

  it('keeps focus on the corresponding toggle as the drawer changes state', async () => {
    setTestUrl('/traces')
    renderDrawer()
    const collapse = screen.getByRole('button', { name: 'Collapse sidebar' })
    collapse.focus()
    await userEvent.click(collapse)
    await waitFor(() =>
      expect(screen.getByRole('button', { name: 'Open sidebar' })).toHaveFocus()
    )

    await userEvent.keyboard('{Enter}')
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Collapse sidebar' })
      ).toHaveFocus()
    )
  })

  it('keeps the list and footer mounted but inert when collapsed', async () => {
    setTestUrl('/traces')
    renderDrawer({ footer })
    await userEvent.click(screen.getByLabelText('Collapse sidebar'))
    expect(
      screen.getByText('GET /checkout').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', true)
    expect(
      screen.getByText('2 traces').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', true)
  })

  it('keeps the page content visible when collapsed', async () => {
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByLabelText('Collapse sidebar'))
    expect(screen.getByText('page body')).toBeInTheDocument()
  })

  it('remembers the collapsed preference', async () => {
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByLabelText('Collapse sidebar'))
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
  })

  it('starts collapsed when the stored preference says so', () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    setTestUrl('/traces')
    renderDrawer()
    expect(screen.getByLabelText('Open sidebar')).toBeInTheDocument()
    expect(
      screen.getByText('GET /checkout').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', true)
  })

  it('expands again from the workspace toolbar', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(screen.getByLabelText('Open sidebar'))
    expect(screen.getByText('GET /checkout')).toBeInTheDocument()
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
  })

  it('still offers signal navigation with the drawer collapsed', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    setTestUrl('/traces')
    renderDrawer()
    await userEvent.click(
      screen.getByRole('link', { name: /^Metrics(?: \[|$)/ })
    )
    expect(window.location.pathname).toBe('/metrics')
  })
})

describe('SignalListDrawer empty-drawer pages', () => {
  it('puts the drawer toggle before primary navigation in the tab order', async () => {
    setTestUrl('/')
    renderDrawer({
      emptyDrawer: true,
      items: [],
      children: focusablePageContent,
    })
    const user = userEvent.setup()

    await user.tab()
    expect(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    ).toHaveFocus()
    await user.tab()
    expect(screen.getByRole('link', { name: /^Home(?: \[|$)/ })).toHaveFocus()
  })

  it('keeps the empty drawer open when the stored preference says open', () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    setTestUrl('/')
    renderDrawer({ emptyDrawer: true, items: [] })
    expect(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      screen.getByRole('separator', { name: 'Resize the list' })
    ).toBeInTheDocument()
    expect(screen.getByRole('navigation', { name: 'Primary' })).toBeVisible()
    expect(screen.getByText('page body')).toBeInTheDocument()
  })

  it('can collapse and reopen the empty drawer', async () => {
    setTestUrl('/')
    renderDrawer({ emptyDrawer: true, items: [] })
    await userEvent.click(screen.getByLabelText('Collapse sidebar'))
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
    await userEvent.click(screen.getByLabelText('Open sidebar'))
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
  })

  it('shows neither the list nor the empty state', () => {
    setTestUrl('/')
    renderDrawer({ emptyDrawer: true })
    expect(screen.queryByText('GET /checkout')).not.toBeInTheDocument()
    expect(screen.queryByRole('status')).not.toBeInTheDocument()
  })
})

describe('SignalListDrawer drag to collapse and reopen', () => {
  // The width store is a module singleton, so each case pins its own
  // starting width instead of assuming a fresh module.
  const WIDTH_KEY = 'signal-drawer-width'

  function handle(open: boolean) {
    return screen.getByRole('separator', {
      name: open ? 'Resize the list' : 'Open the list',
    })
  }

  function drag(el: Element, fromX: number, toX: number, release = true) {
    const opts = {
      bubbles: true,
      pointerId: 1,
      pointerType: 'mouse',
      clientY: 100,
      button: 0,
      buttons: 1,
    }
    el.dispatchEvent(
      new PointerEvent('pointerdown', { ...opts, clientX: fromX })
    )
    window.dispatchEvent(
      new PointerEvent('pointermove', { ...opts, clientX: toX })
    )
    if (release) {
      window.dispatchEvent(
        new PointerEvent('pointerup', { ...opts, clientX: toX, buttons: 0 })
      )
    }
  }

  it('collapses when the drag overshoots the floor, keeping the remembered width', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    localStorage.setItem(WIDTH_KEY, '30')
    const { drawerWidth } = await import('@/state/drawer-width.svelte')
    drawerWidth.preview(30)
    renderDrawer()
    // jsdom has no root font size, so the component falls back to 16px/rem.
    vi.spyOn(
      handle(true).parentElement!,
      'getBoundingClientRect'
    ).mockReturnValue(new DOMRect(0, 0, 30 * 16, 600))
    // From 30rem, the floor is 22 and the close threshold 18: 15rem of
    // travel (240px) is decisively past it.
    drag(handle(true), 500, 500 - 15 * 16)
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
    // The floor the drag passed through was not committed.
    expect(localStorage.getItem(WIDTH_KEY)).toBe('30')
    expect(drawerWidth.rem).toBe(30)
    // The handle survives the collapse, relabeled for its new job.
    expect(
      await screen.findByRole('separator', { name: 'Open the list' })
    ).toBeInTheDocument()
  })

  it('reverses the collapse when the drag pulls back before release', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    localStorage.setItem(WIDTH_KEY, '30')
    const { drawerWidth } = await import('@/state/drawer-width.svelte')
    drawerWidth.preview(30)
    renderDrawer()
    const el = handle(true)
    vi.spyOn(el.parentElement!, 'getBoundingClientRect').mockReturnValue(
      new DOMRect(0, 0, 30 * 16, 600)
    )
    const opts = {
      bubbles: true,
      pointerId: 1,
      pointerType: 'mouse',
      clientY: 100,
      button: 0,
      buttons: 1,
    }
    el.dispatchEvent(new PointerEvent('pointerdown', { ...opts, clientX: 500 }))
    // Past the close threshold, then back out to 26rem.
    window.dispatchEvent(
      new PointerEvent('pointermove', { ...opts, clientX: 500 - 15 * 16 })
    )
    window.dispatchEvent(
      new PointerEvent('pointermove', { ...opts, clientX: 500 - 4 * 16 })
    )
    window.dispatchEvent(
      new PointerEvent('pointerup', {
        ...opts,
        clientX: 500 - 4 * 16,
        buttons: 0,
      })
    )
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
    // An ordinary resize: the pulled-back width is committed.
    expect(localStorage.getItem(WIDTH_KEY)).toBe('26')
  })

  it('reopens at the remembered width from a short outward tug on the rail', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    localStorage.setItem(WIDTH_KEY, '30')
    const { drawerWidth } = await import('@/state/drawer-width.svelte')
    drawerWidth.preview(30)
    renderDrawer()
    // 2rem outward crosses the reopen threshold but never clears the
    // floor: that means "open it", not "open it at the floor".
    drag(handle(false), 60, 60 + 2 * 16)
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
    expect(localStorage.getItem(WIDTH_KEY)).toBe('30')
    expect(drawerWidth.rem).toBe(30)
    expect(
      await screen.findByRole('separator', { name: 'Resize the list' })
    ).toBeInTheDocument()
  })

  it('claims the Home key so resetting cannot also scroll the page', async () => {
    // Every state-mutating branch must preventDefault, or the browser
    // stacks its native handling (Home: scroll to top) on the reset.
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    const { drawerWidth } = await import('@/state/drawer-width.svelte')
    drawerWidth.preview(30)
    renderDrawer()
    const el = handle(true)
    const ev = new KeyboardEvent('keydown', {
      key: 'Home',
      bubbles: true,
      cancelable: true,
    })
    el.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(true)
    expect(drawerWidth.rem).toBe(28)
  })

  it('closes on ArrowLeft at the floor and reopens on ArrowRight', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    const { drawerWidth, MIN_DRAWER_WIDTH_REM } =
      await import('@/state/drawer-width.svelte')
    drawerWidth.preview(MIN_DRAWER_WIDTH_REM)
    renderDrawer()
    const user = userEvent.setup()
    handle(true).focus()
    await user.keyboard('{ArrowLeft}')
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
    handle(false).focus()
    await user.keyboard('{ArrowRight}')
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
  })
})

describe('SignalListDrawer narrow-viewport overlay', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  function mockNarrowViewportMedia(initialNarrow: boolean) {
    let matches = initialNarrow
    const listeners = new Set<(event: MediaQueryListEvent) => void>()

    vi.spyOn(window, 'matchMedia').mockImplementation((query: string) => {
      if (query === '(max-width: 767.98px)') {
        return {
          get matches() {
            return matches
          },
          media: query,
          onchange: null,
          addEventListener: (
            type: string,
            listener: EventListenerOrEventListenerObject
          ) => {
            if (type === 'change' && typeof listener === 'function') {
              listeners.add(listener as (event: MediaQueryListEvent) => void)
            }
          },
          removeEventListener: (
            type: string,
            listener: EventListenerOrEventListenerObject
          ) => {
            if (type === 'change' && typeof listener === 'function') {
              listeners.delete(listener as (event: MediaQueryListEvent) => void)
            }
          },
          addListener: () => {},
          removeListener: () => {},
          dispatchEvent: () => false,
        } satisfies MediaQueryList
      }
      return {
        matches: false,
        media: query,
        onchange: null,
        addEventListener: () => {},
        removeEventListener: () => {},
        addListener: () => {},
        removeListener: () => {},
        dispatchEvent: () => false,
      } satisfies MediaQueryList
    })

    return {
      setNarrow(next: boolean) {
        matches = next
        const event = {
          matches: next,
          media: '(max-width: 767.98px)',
        } as MediaQueryListEvent
        for (const listener of listeners) {
          listener(event)
        }
      },
      listenerCount: () => listeners.size,
    }
  }

  it('defaults to closed overlay below 768px even when desktop preference is open', () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    renderDrawer()

    const toggle = screen.getByRole('button', { name: 'Open sidebar' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(document.querySelector('.signal-drawer')).toHaveClass(
      'signal-drawer--overlay'
    )
    const contents = screen
      .getByText('GET /checkout')
      .closest('.signal-drawer__contents')
    expect(contents).toHaveProperty('inert', true)
    expect(contents).toHaveAttribute('aria-hidden', 'true')
    expect(
      screen.queryByRole('button', { name: 'Close list drawer' })
    ).not.toBeInTheDocument()
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('true')
  })

  it('opens as an overlay without mutating localStorage and closes on backdrop click', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    const { drawerWidth } = await import('@/state/drawer-width.svelte')
    drawerWidth.preview(28)
    mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    renderDrawer()

    await userEvent.click(screen.getByRole('button', { name: 'Open sidebar' }))

    const collapse = screen.getByRole('button', { name: 'Collapse sidebar' })
    expect(collapse).toHaveAttribute('aria-expanded', 'true')
    const panel = document.getElementById('traces-drawer-panel')!
    expect(panel).toHaveClass(
      'signal-drawer__panel--overlay-open',
      'border-r',
      'border-base-300'
    )
    expect(panel.style.width).toMatch(
      /^min\(28rem,\s*(?:360px,\s*85vw|85vw,\s*360px)\)$/
    )
    const contents = screen
      .getByText('GET /checkout')
      .closest('.signal-drawer__contents')
    expect(contents).toHaveProperty('inert', false)
    expect(contents).toHaveAttribute('aria-hidden', 'false')
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')

    const backdrop = screen.getByRole('button', { name: 'Close list drawer' })
    await userEvent.click(backdrop)

    expect(
      screen.getByRole('button', { name: 'Open sidebar' })
    ).toHaveAttribute('aria-expanded', 'false')
    expect(contents).toHaveProperty('inert', true)
    expect(
      screen.queryByRole('button', { name: 'Close list drawer' })
    ).not.toBeInTheDocument()
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
  })

  it('closes the overlay on Escape and returns focus to the toggle button', async () => {
    mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    renderDrawer({ itemSnippet: keyboardItemSnippet })
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: 'Open sidebar' }))
    const row = screen.getByRole('button', { name: 'GET /checkout' })
    row.focus()
    expect(row).toHaveFocus()

    await user.keyboard('{Escape}')

    const openButton = screen.getByRole('button', { name: 'Open sidebar' })
    expect(openButton).toHaveAttribute('aria-expanded', 'false')
    await waitFor(() => expect(openButton).toHaveFocus())
    expect(
      screen.getByText('GET /checkout').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', true)
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBeNull()
  })

  it('keeps the overlay open on Escape while a dialog is open', async () => {
    mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    renderDrawer({ itemSnippet: keyboardItemSnippet })
    const user = userEvent.setup()

    await user.click(screen.getByRole('button', { name: 'Open sidebar' }))
    const dialog = document.createElement('dialog')
    dialog.setAttribute('open', '')
    document.body.append(dialog)
    try {
      await user.keyboard('{Escape}')
      expect(
        screen.getByRole('button', { name: 'Collapse sidebar' })
      ).toHaveAttribute('aria-expanded', 'true')
    } finally {
      dialog.remove()
    }
  })

  it('closes the overlay when picking a list item', async () => {
    mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    const picked = vi.fn()
    const clickableItemSnippet = createRawSnippet<[DrawerItem, boolean]>(
      (item, selected) => ({
        render: () =>
          `<button type="button">${item().name}${selected() ? ' (selected)' : ''}</button>`,
        setup: el => {
          const handle = () => picked(item().id)
          el.addEventListener('click', handle)
          return () => el.removeEventListener('click', handle)
        },
      })
    )
    renderDrawer({ itemSnippet: clickableItemSnippet })

    await userEvent.click(screen.getByRole('button', { name: 'Open sidebar' }))
    await userEvent.click(screen.getByRole('button', { name: 'GET /checkout' }))

    expect(picked).toHaveBeenCalledWith('trace-1')
    expect(
      screen.getByRole('button', { name: 'Open sidebar' })
    ).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.getByText('GET /checkout').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', true)
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBeNull()
  })

  it('opens the narrow overlay when revealDrawer is true without mutating localStorage', () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'false')
    mockNarrowViewportMedia(true)
    setTestUrl('/#ingestion-issues')
    renderDrawer({ emptyDrawer: true, items: [], revealDrawer: true })

    expect(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      screen.getByRole('button', { name: 'Close list drawer' })
    ).toBeInTheDocument()
    expect(localStorage.getItem(DRAWER_OPEN_KEY)).toBe('false')
  })

  it('restores docked desktop state above 768px and cleans up listeners on unmount', async () => {
    localStorage.setItem(DRAWER_OPEN_KEY, 'true')
    const media = mockNarrowViewportMedia(true)
    setTestUrl('/traces')
    const view = renderDrawer()

    await userEvent.click(screen.getByRole('button', { name: 'Open sidebar' }))
    expect(
      screen.getByRole('button', { name: 'Close list drawer' })
    ).toBeInTheDocument()

    media.setNarrow(false)

    await waitFor(() => {
      expect(document.querySelector('.signal-drawer')).not.toHaveClass(
        'signal-drawer--overlay'
      )
    })
    expect(
      screen.queryByRole('button', { name: 'Close list drawer' })
    ).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Collapse sidebar' })
    ).toHaveAttribute('aria-expanded', 'true')
    expect(
      screen.getByText('GET /checkout').closest('.signal-drawer__contents')
    ).toHaveProperty('inert', false)

    media.setNarrow(true)
    await waitFor(() => {
      expect(document.querySelector('.signal-drawer')).toHaveClass(
        'signal-drawer--overlay'
      )
    })
    expect(
      screen.getByRole('button', { name: 'Open sidebar' })
    ).toHaveAttribute('aria-expanded', 'false')

    view.unmount()
    expect(media.listenerCount()).toBe(0)
  })
})
