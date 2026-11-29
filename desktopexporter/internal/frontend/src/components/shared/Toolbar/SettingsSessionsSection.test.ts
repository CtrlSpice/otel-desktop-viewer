// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SettingsSessionsSection, {
  displaySessionName,
  formatBytes,
} from './SettingsSessionsSection.svelte'
import type { DatabaseList } from '@/types/api-types'

const sessionsFixture: DatabaseList = {
  managed: true,
  active: 'current.duckdb',
  databases: [
    {
      name: 'current.duckdb',
      sizeBytes: 12000,
      modifiedAt: '2026-11-26T18:00:00Z',
      active: true,
    },
    {
      name: 'checkout.duckdb',
      sizeBytes: 24500,
      modifiedAt: '2026-11-26T17:00:00Z',
      active: false,
    },
  ],
}

describe('SettingsSessionsSection', () => {
  it('formats filenames and byte sizes cleanly', () => {
    expect(displaySessionName('current.duckdb')).toBe('current')
    expect(displaySessionName('CUSTOM.DUCKDB')).toBe('CUSTOM')
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(999)).toBe('999 B')
    expect(formatBytes(1000)).toBe('1.0 KB')
    expect(formatBytes(12000)).toBe('12 KB')
    expect(formatBytes(999999)).toBe('1.0 MB')
  })

  it('lists saved sessions with active selection and creates a new database inline', async () => {
    const user = userEvent.setup()
    const onSelect = vi.fn().mockResolvedValue(undefined)
    const onCreate = vi.fn().mockResolvedValue(undefined)

    render(SettingsSessionsSection, {
      sessions: sessionsFixture,
      onSelect,
      onCreate,
    })

    const activeRow = screen.getByRole('button', { name: /current/ })
    expect(activeRow).toHaveAttribute('aria-pressed', 'true')
    expect(activeRow).toHaveTextContent('12 KB')

    await user.click(screen.getByRole('button', { name: /checkout/ }))
    expect(onSelect).toHaveBeenCalledWith('checkout.duckdb')

    await user.click(screen.getByRole('button', { name: 'New database' }))
    const input = screen.getByRole('textbox', { name: 'New database name' })
    expect(input).toHaveFocus()
    expect(
      screen.getByRole('button', { name: 'Create database' })
    ).toBeDisabled()

    await user.type(input, '  after-dinner  ')
    const createButton = screen.getByRole('button', { name: 'Create database' })
    expect(createButton).toBeEnabled()
    await user.click(createButton)
    expect(onCreate).toHaveBeenCalledWith('after-dinner')
  })

  it('cancels inline database creation on Escape or Cancel', async () => {
    const user = userEvent.setup()
    const onCreate = vi.fn().mockResolvedValue(undefined)
    const onClearError = vi.fn()

    render(SettingsSessionsSection, {
      sessions: sessionsFixture,
      onSelect: vi.fn().mockResolvedValue(undefined),
      onCreate,
      onClearError,
    })

    await user.click(screen.getByRole('button', { name: 'New database' }))
    const input = screen.getByRole('textbox', { name: 'New database name' })
    await user.type(input, 'scratch{Escape}')

    expect(
      screen.queryByRole('textbox', { name: 'New database name' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'New database' })).toHaveFocus()

    await user.click(screen.getByRole('button', { name: 'New database' }))
    await user.type(
      screen.getByRole('textbox', { name: 'New database name' }),
      'x'
    )
    screen.getByRole('button', { name: 'Create database' }).focus()
    await user.keyboard('{Escape}')
    expect(
      screen.queryByRole('textbox', { name: 'New database name' })
    ).not.toBeInTheDocument()

    await user.click(screen.getByRole('button', { name: 'New database' }))
    await user.click(
      screen.getByRole('button', { name: 'Cancel new database' })
    )
    expect(
      screen.queryByRole('textbox', { name: 'New database name' })
    ).not.toBeInTheDocument()
    expect(onCreate).not.toHaveBeenCalled()
    expect(onClearError).toHaveBeenCalled()
  })

  it('shows empty state when there are no saved databases', () => {
    render(SettingsSessionsSection, {
      sessions: { managed: true, active: '', databases: [] },
      onSelect: vi.fn().mockResolvedValue(undefined),
      onCreate: vi.fn().mockResolvedValue(undefined),
    })

    expect(screen.getByText('No saved databases yet.')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'New database' })
    ).toBeInTheDocument()
  })

  it('disables actions while busy and renders session errors', () => {
    render(SettingsSessionsSection, {
      sessions: sessionsFixture,
      busy: true,
      errorMessage: 'already exists',
      onSelect: vi.fn().mockResolvedValue(undefined),
      onCreate: vi.fn().mockResolvedValue(undefined),
    })

    expect(screen.getByRole('alert')).toHaveTextContent('already exists')
    expect(screen.getByRole('button', { name: 'New database' })).toBeDisabled()
    expect(screen.getByRole('button', { name: /checkout/ })).toBeDisabled()
  })
})
