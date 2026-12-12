// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/svelte'
import { getStaticFieldsForSearch } from '@/constants/fields'
import { renderWithContexts } from '@/test/render-helpers'
import TelemetryListFilters from './TelemetryListFilters.svelte'

const traceFields = getStaticFieldsForSearch('traces')

describe('TelemetryListFilters', () => {
  it('applies Clear immediately while preserving custom query clauses and LIMIT', async () => {
    const setQuery = vi.fn()
    const query =
      "duration > 100ms AND resource.attributes['service.name']::VARCHAR IN ('api') LIMIT 25"
    renderWithContexts(TelemetryListFilters, {
      signal: 'traces',
      query,
      appliedQuery: query,
      fields: traceFields,
      services: ['api', 'worker'],
      editor: {
        submit: vi.fn(),
        clear: vi.fn(),
        setQuery,
      },
    })

    const trigger = screen.getByRole('button', { name: 'Filters [1]' })
    await fireEvent.click(trigger)
    const popover = screen.getByRole('group', { name: 'Filters options' })
    const clearBtn = within(popover).getByRole('button', {
      name: 'Clear filters',
    })
    expect(clearBtn).toBeEnabled()

    await fireEvent.click(clearBtn)

    expect(setQuery).toHaveBeenCalledTimes(1)
    expect(setQuery).toHaveBeenCalledWith('(duration > 100ms) LIMIT 25')
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })

  it('resets unapplied draft selections on Clear without redundant setQuery when nothing was applied', async () => {
    const setQuery = vi.fn()
    const query = 'duration > 100ms LIMIT 25'
    renderWithContexts(TelemetryListFilters, {
      signal: 'traces',
      query,
      appliedQuery: query,
      fields: traceFields,
      services: ['api', 'worker'],
      editor: {
        submit: vi.fn(),
        clear: vi.fn(),
        setQuery,
      },
    })

    const trigger = screen.getByRole('button', { name: 'Filters' })
    await fireEvent.click(trigger)
    const popover = screen.getByRole('group', { name: 'Filters options' })
    const clearBtn = within(popover).getByRole('button', {
      name: 'Clear filters',
    })
    expect(clearBtn).toBeDisabled()

    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Service api' })
    )
    expect(clearBtn).toBeEnabled()

    await fireEvent.click(clearBtn)
    expect(setQuery).not.toHaveBeenCalled()
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })
})
