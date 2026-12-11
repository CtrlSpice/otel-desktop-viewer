// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { createRawSnippet } from 'svelte'
import { screen, within } from '@testing-library/svelte'
import WorkspaceShell from './WorkspaceShell.svelte'
import { renderWithContexts } from '@/test/render-helpers'

const mainSnippet = createRawSnippet(() => ({
  render: () => '<div>Main content</div>',
}))

const itemSnippet = createRawSnippet(() => ({
  render: () => '<div>Drawer item</div>',
}))

const navLeadingAfterSnippet = createRawSnippet(() => ({
  render: () =>
    '<button type="button" aria-pressed="true">Overview toggle</button>',
}))

const overviewSnippet = createRawSnippet(() => ({
  render: () => '<section aria-label="Shared overview">Pareto band</section>',
}))

describe('WorkspaceShell overview and nav slots', () => {
  it('places navigationLeadingAfter after the sidebar toggle before primary tabs and renders overview full width below header', () => {
    const { container } = renderWithContexts(WorkspaceShell, {
      items: [{ id: 'row-1' }],
      selectedID: 'row-1',
      drawerID: 'test-drawer',
      drawerLabel: 'Evals',
      itemSnippet,
      main: mainSnippet,
      navigationLeadingAfter: navLeadingAfterSnippet,
      overview: overviewSnippet,
    })

    const topHeader = screen.getByRole('banner', {
      name: 'Workspace navigation and search',
    })
    const leadingGroup = topHeader.querySelector('.workspace-toolbar__leading')
    const primaryNav = within(topHeader).getByRole('navigation', {
      name: 'Primary',
    })
    const navButton = within(topHeader).getByRole('button', {
      name: 'Overview toggle',
    })
    expect(leadingGroup).not.toBeNull()
    expect(leadingGroup).toContainElement(navButton)
    expect(
      navButton.compareDocumentPosition(primaryNav) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)

    const overviewContainer = container.querySelector(
      '.workspace-shell__overview'
    )
    const drawerShell = container.querySelector('.signal-drawer')
    const drawerSide = container.querySelector('.drawer-side')
    const regionContainer = container.querySelector('.page-layout__region')
    expect(overviewContainer).not.toBeNull()
    expect(drawerShell).not.toBeNull()
    expect(drawerSide).not.toBeNull()
    expect(regionContainer).not.toBeNull()
    expect(drawerSide).not.toContainElement(overviewContainer as HTMLElement)
    expect(regionContainer).not.toContainElement(
      overviewContainer as HTMLElement
    )
    expect(
      overviewContainer!.compareDocumentPosition(drawerShell!) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)
    expect(
      overviewContainer!.compareDocumentPosition(drawerSide!) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)
    expect(
      overviewContainer!.compareDocumentPosition(regionContainer!) &
        Node.DOCUMENT_POSITION_FOLLOWING
    ).not.toBe(0)
    expect(
      within(overviewContainer as HTMLElement).getByRole('region', {
        name: 'Shared overview',
      })
    ).toBeVisible()
  })
})
