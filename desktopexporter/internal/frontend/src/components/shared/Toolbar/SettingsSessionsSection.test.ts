// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import SettingsSessionsSection, {
  displaySessionName,
  formatBytes,
  formatSessionModified,
} from './SettingsSessionsSection.svelte'
import {
  formatTimestampParts,
  normalizeTimezone,
  type Timezone,
} from '@/utils/time'
import { renderWithContexts } from '@/test/render-helpers'
import type { DatabaseList } from '@/types/api-types'

afterEach(() => {
  vi.useRealTimers()
})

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
  it('formats filenames, byte sizes, and relative modified timestamps cleanly', () => {
    expect(displaySessionName('current.duckdb')).toBe('current')
    expect(displaySessionName('CUSTOM.DUCKDB')).toBe('CUSTOM')
    expect(formatBytes(0)).toBe('0 B')
    expect(formatBytes(999)).toBe('999 B')
    expect(formatBytes(1000)).toBe('1.0 KB')
    expect(formatBytes(12000)).toBe('12 KB')
    expect(formatBytes(999999)).toBe('1.0 MB')

    const nowNs = BigInt(Date.parse('2026-11-26T20:00:00Z')) * 1_000_000n
    const modified = formatSessionModified('2026-11-26T18:00:00Z', nowNs, 'UTC')
    const parts = formatTimestampParts(
      BigInt(Date.parse('2026-11-26T18:00:00Z')) * 1_000_000n,
      'UTC'
    )
    expect(modified).toEqual({
      relative: '2 hours ago',
      title: `${parts.value} ${parts.unit}`,
    })
    expect(formatSessionModified('', nowNs, 'UTC')).toBeNull()
    expect(formatSessionModified('not-a-date', nowNs, 'UTC')).toBeNull()
  })

  it('lists saved sessions with active selection and creates a new database directly', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-26T20:00:00Z'))
    const user = userEvent.setup({
      advanceTimers: vi.advanceTimersByTime.bind(vi),
    })
    const onSelect = vi.fn().mockResolvedValue(undefined)
    const onCreate = vi.fn().mockResolvedValue(undefined)

    renderWithContexts(SettingsSessionsSection, {
      sessions: sessionsFixture,
      onSelect,
      onCreate,
    })

    const activeRow = screen.getByRole('button', { name: /current/ })
    expect(activeRow).toHaveAttribute('aria-pressed', 'true')
    expect(activeRow).toHaveTextContent('2 hours ago · 12 KB')
    expect(screen.getByText('2 hours ago')).toHaveAttribute(
      'title',
      expect.stringMatching(/2026-11-26/)
    )

    const secondRow = screen.getByRole('button', { name: /checkout/ })
    expect(secondRow).toHaveTextContent('3 hours ago · 25 KB')

    await user.click(secondRow)
    expect(onSelect).toHaveBeenCalledWith('checkout.duckdb')

    const input = screen.getByRole('textbox', { name: 'New database name' })
    expect(input).not.toHaveAttribute('placeholder')
    const createButton = screen.getByRole('button', { name: 'Create' })
    expect(createButton).toBeDisabled()

    await user.type(input, '  after-dinner  ')
    expect(createButton).toBeEnabled()
    await user.click(createButton)
    expect(onCreate).toHaveBeenCalledWith('after-dinner')
  })

  it('submits new database on Enter and clears errors on input', async () => {
    const user = userEvent.setup()
    const onCreate = vi.fn().mockResolvedValue(undefined)
    const onClearError = vi.fn()

    render(SettingsSessionsSection, {
      sessions: sessionsFixture,
      errorMessage: 'already exists',
      onSelect: vi.fn().mockResolvedValue(undefined),
      onCreate,
      onClearError,
    })

    const input = screen.getByRole('textbox', { name: 'New database name' })
    expect(input).toHaveAttribute('aria-invalid', 'true')
    await user.type(input, 'scratch{Enter}')
    expect(onClearError).toHaveBeenCalled()
    expect(onCreate).toHaveBeenCalledWith('scratch')
  })

  it('shows empty state when there are no saved databases', () => {
    render(SettingsSessionsSection, {
      sessions: { managed: true, active: '', databases: [] },
      onSelect: vi.fn().mockResolvedValue(undefined),
      onCreate: vi.fn().mockResolvedValue(undefined),
    })

    expect(screen.getByText('No saved databases yet.')).toBeInTheDocument()
    expect(
      screen.getByRole('textbox', { name: 'New database name' })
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
    expect(screen.getByRole('button', { name: 'Create' })).toBeDisabled()
    expect(screen.getByRole('button', { name: /checkout/ })).toBeDisabled()
  })

  it('updates modified timestamp tooltip reactively when timezone changes', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-11-26T20:00:00Z'))
    let setTz: ((tz: Timezone) => void) | undefined
    const tokyo = normalizeTimezone('Asia/Tokyo')!

    renderWithContexts(
      SettingsSessionsSection,
      {
        sessions: sessionsFixture,
        onSelect: vi.fn().mockResolvedValue(undefined),
        onCreate: vi.fn().mockResolvedValue(undefined),
      },
      {
        onTimeContext: ctx => {
          setTz = ctx.setTz
        },
      }
    )

    setTz?.('UTC')
    await vi.advanceTimersByTimeAsync(0)
    const utcParts = formatTimestampParts(
      BigInt(Date.parse('2026-11-26T18:00:00Z')) * 1_000_000n,
      'UTC'
    )
    expect(screen.getByText('2 hours ago')).toHaveAttribute(
      'title',
      `${utcParts.value} ${utcParts.unit}`
    )

    setTz?.(tokyo)
    await vi.advanceTimersByTimeAsync(0)
    const tokyoParts = formatTimestampParts(
      BigInt(Date.parse('2026-11-26T18:00:00Z')) * 1_000_000n,
      tokyo
    )
    expect(screen.getByText('2 hours ago')).toHaveAttribute(
      'title',
      `${tokyoParts.value} ${tokyoParts.unit}`
    )
  })
})
