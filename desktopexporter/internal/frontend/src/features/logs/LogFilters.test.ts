// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/svelte'
import { getStaticFieldsForSearch } from '@/constants/fields'
import { renderWithContexts } from '@/test/render-helpers'
import LogFilters from './LogFilters.svelte'

const logFields = getStaticFieldsForSearch('logs')

describe('LogFilters', () => {
  it('applies Clear immediately while preserving custom query clauses and LIMIT', async () => {
    const setQuery = vi.fn()
    const query =
      "body CONTAINS \"timeout\" AND resource.attributes['service.name']::VARCHAR IN ('api') LIMIT 10"
    renderWithContexts(LogFilters, {
      query,
      appliedQuery: query,
      fields: logFields,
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
    expect(setQuery).toHaveBeenCalledWith('(body CONTAINS "timeout") LIMIT 10')
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
  })

  it('keeps Clear disabled on invalid uneditable queries and resets draft-only toggles without calling setQuery', async () => {
    const setQuery = vi.fn()
    const valid = renderWithContexts(LogFilters, {
      query: 'body CONTAINS "ok"',
      appliedQuery: 'body CONTAINS "ok"',
      fields: logFields,
      services: ['api'],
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
      within(popover).getByRole('button', { name: 'Severity Error' })
    )
    expect(clearBtn).toBeEnabled()
    await fireEvent.click(clearBtn)
    expect(setQuery).not.toHaveBeenCalled()
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    valid.unmount()

    renderWithContexts(LogFilters, {
      query: 'severityNumber =',
      appliedQuery: 'severityNumber =',
      fields: logFields,
      services: ['api'],
      editor: {
        submit: vi.fn(),
        clear: vi.fn(),
        setQuery,
      },
    })
    await fireEvent.click(screen.getByRole('button', { name: 'Filters' }))
    expect(screen.getByRole('button', { name: 'Clear filters' })).toBeDisabled()
  })
})
