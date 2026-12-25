// @vitest-environment jsdom
import { describe, expect, it, vi, beforeEach, afterEach } from 'vitest'
import { screen, fireEvent } from '@testing-library/svelte'
import { tick } from 'svelte'
import TimeRangeFilterBody from './TimeRangeFilterBody.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

function renderComponent() {
  setTestUrl('/traces')
  return renderWithContexts(TimeRangeFilterBody)
}

async function openTimezoneOptions() {
  const heading = screen.getByText('Timezone:').closest('summary')
  if (!heading) throw new Error('Timezone heading not found')
  const details = heading.closest('details')
  if (!details) throw new Error('Timezone details not found')
  details.open = true
  await fireEvent(details, new Event('toggle'))
  await tick()
}

async function openTimezoneFilter() {
  screen.getByRole('searchbox', { name: 'Filter timezones' })
}

describe('TimeRangeFilterBody', () => {
  beforeEach(() => {
    // Pin a non-UTC zone: on a UTC machine (like CI) the "local" timezone
    // option renders the same "Coordinated Universal Time" label as the UTC
    // option, making the UTC button query ambiguous.
    vi.stubEnv('TZ', 'America/New_York')
  })

  afterEach(() => {
    vi.unstubAllEnvs()
    vi.useRealTimers()
  })

  it('keeps the custom range visible without a section heading or collapse control', () => {
    renderComponent()
    expect(screen.queryByText('Custom Range')).not.toBeInTheDocument()
    const start = screen.getByLabelText('Start')
    expect(start).toBeVisible()
    expect(start.closest('details')).toBeNull()
    expect(screen.getByLabelText('End')).toBeVisible()
    expect(screen.getByRole('button', { name: 'Apply range' })).toBeVisible()
    expect(screen.getByText('Timezone:')).toBeInTheDocument()
    expect(screen.queryByText('Recent')).not.toBeInTheDocument()
  })

  it('switches the timezone from local to UTC', async () => {
    renderComponent()
    await openTimezoneOptions()
    // Exact name: on a UTC machine the local option's accessible name also
    // starts with "Coordinated Universal Time" (plus its "(Local)" marker).
    fireEvent.click(
      screen.getByRole('button', { name: 'Coordinated Universal Time UTC' })
    )
    await tick()
    expect(localStorage.getItem('time-tz')).toBe('UTC')
    expect(
      screen
        .getByText('Timezone:')
        .closest('summary')
        ?.querySelector('.timezone-summary')
    ).toHaveTextContent('Coordinated Universal Time')
  })

  it('orders the timezone header as label, current timezone, and globe', () => {
    renderComponent()
    const heading = screen.getByText('Timezone:').closest('summary')!
    const [label, timezone, globe] = heading.children
    expect(globe).toHaveClass('timezone-icon')
    expect(label).toHaveTextContent('Timezone:')
    expect(timezone).toHaveClass('timezone-summary')
    expect(timezone.textContent).not.toBe('')
  })

  it('places Timezone before Apply', () => {
    renderComponent()
    const timezone = screen.getByText('Timezone:').closest('details')!
    const apply = screen.getByRole('button', { name: 'Apply range' })
    expect(
      timezone.compareDocumentPosition(apply) & Node.DOCUMENT_POSITION_FOLLOWING
    ).toBeTruthy()
  })

  it('marks the machine timezone option as local', async () => {
    renderComponent()
    await openTimezoneOptions()
    expect(
      screen.getByRole('button', { name: /\(Local\)/ })
    ).toBeInTheDocument()
  })

  it('sorts local and UTC with the other timezone choices', async () => {
    renderComponent()
    await openTimezoneOptions()
    const list = screen.getByLabelText('Timezone options')
    const labels = [...list.querySelectorAll('.tz-name')].map(
      element => element.textContent!
    )
    expect(labels).toEqual([...labels].sort((a, b) => a.localeCompare(b)))
    expect(
      labels.findIndex(label => label.includes('(Local)'))
    ).toBeGreaterThan(0)
    expect(labels.indexOf('Coordinated Universal Time')).toBeGreaterThan(0)
    expect(list.querySelector('[role="separator"]')).toBeNull()
  })

  it('filters local and UTC by keyword, zone name, and long name', async () => {
    localStorage.setItem('time-tz', 'UTC')
    renderComponent()
    await openTimezoneOptions()
    await openTimezoneFilter()
    const filter = screen.getByRole('searchbox', { name: 'Filter timezones' })
    const list = screen.getByLabelText('Timezone options')

    await fireEvent.input(filter, { target: { value: 'local' } })
    expect(list.querySelectorAll('button')).toHaveLength(1)
    await fireEvent.click(screen.getByRole('button', { name: /\(Local\)/ }))
    expect(localStorage.getItem('time-tz')).toBe('local')

    await fireEvent.input(filter, { target: { value: 'new york' } })
    expect(
      screen.getByRole('button', { name: /\(Local\)/ })
    ).toBeInTheDocument()

    await fireEvent.input(filter, { target: { value: 'EST' } })
    expect(
      screen.getByRole('button', { name: /\(Local\)/ })
    ).toBeInTheDocument()

    await fireEvent.input(filter, { target: { value: 'UTC' } })
    expect(
      screen.getByRole('button', { name: 'Coordinated Universal Time UTC' })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /\(Local\)/ })
    ).not.toBeInTheDocument()

    await fireEvent.input(filter, {
      target: { value: 'coordinated universal' },
    })
    expect(list.querySelectorAll('button')).toHaveLength(1)
    await fireEvent.click(
      screen.getByRole('button', { name: 'Coordinated Universal Time UTC' })
    )
    expect(localStorage.getItem('time-tz')).toBe('UTC')

    await fireEvent.input(filter, { target: { value: 'undefined' } })
    expect(list.querySelectorAll('button')).toHaveLength(0)
    expect(screen.getByText('No matching timezones')).toBeInTheDocument()

    await fireEvent.input(filter, { target: { value: 'no-such-timezone' } })
    expect(list.querySelectorAll('button')).toHaveLength(0)
    expect(screen.getByText('No matching timezones')).toBeInTheDocument()
  })

  it('selects and persists a named IANA timezone from the list', async () => {
    renderComponent()
    await openTimezoneOptions()
    const option = screen.getByRole('button', {
      name: /^America\/Los_Angeles/,
    })
    fireEvent.click(option)
    await tick()
    expect(localStorage.getItem('time-tz')).toBe('America/Los_Angeles')
    expect(option).toHaveAttribute('aria-pressed', 'true')
    expect(
      screen
        .getByText('Timezone:')
        .closest('summary')
        ?.querySelector('.timezone-summary')
    ).toHaveTextContent('America/Los_Angeles')
  })

  it('does not repeat the machine zone among the named choices', async () => {
    renderComponent()
    await openTimezoneOptions()
    expect(
      screen.queryByRole('button', { name: /^America\/New_York/ })
    ).not.toBeInTheDocument()
  })

  it('skips formatting the full timezone option list while closed', async () => {
    const spy = vi.spyOn(Intl, 'DateTimeFormat')
    try {
      renderComponent()
      const closedLosAngelesCalls = spy.mock.calls.filter(
        call =>
          call[1]?.timeZone === 'America/Los_Angeles' &&
          call[1]?.timeZoneName === 'long'
      ).length
      expect(closedLosAngelesCalls).toBe(0)

      await openTimezoneOptions()
      const openLosAngelesCalls = spy.mock.calls.filter(
        call =>
          call[1]?.timeZone === 'America/Los_Angeles' &&
          call[1]?.timeZoneName === 'long'
      ).length
      const openNameCalls = spy.mock.calls.filter(
        call => call[1]?.timeZoneName === 'long'
      ).length
      expect(openLosAngelesCalls).toBeGreaterThanOrEqual(1)
      expect(openNameCalls).toBeGreaterThan(100)
    } finally {
      spy.mockRestore()
    }
  })

  it('keeps the timezone choices in one scrollable list', async () => {
    renderComponent()
    await openTimezoneOptions()
    const list = screen.getByLabelText('Timezone options')
    expect(list).toHaveClass('timezone-list')
    expect(list.querySelectorAll('button').length).toBeGreaterThan(100)
    expect(
      screen.queryByRole('button', { name: 'Use named timezone' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('combobox', { name: 'Named timezone' })
    ).not.toBeInTheDocument()
  })

  it('filters named timezones by city and historical abbreviation', async () => {
    renderComponent()
    await openTimezoneOptions()
    await openTimezoneFilter()
    const filter = screen.getByRole('searchbox', { name: 'Filter timezones' })

    await fireEvent.input(filter, { target: { value: 'los angeles' } })
    expect(
      screen.getByRole('button', { name: /^America\/Los_Angeles/ })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /^America\/Chicago/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /\(Local\)/ })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Coordinated Universal Time UTC' })
    ).not.toBeInTheDocument()

    await fireEvent.input(filter, { target: { value: 'PWT' } })
    expect(
      screen.getByRole('button', { name: /^America\/Los_Angeles/ })
    ).toBeInTheDocument()

    await fireEvent.input(filter, { target: { value: 'PST' } })
    expect(
      screen.getByRole('button', { name: /^America\/Los_Angeles/ })
    ).toBeInTheDocument()
  })

  it('returns every matching zone for an ambiguous abbreviation', async () => {
    renderComponent()
    await openTimezoneOptions()
    await openTimezoneFilter()

    await fireEvent.input(
      screen.getByRole('searchbox', { name: 'Filter timezones' }),
      { target: { value: 'CST' } }
    )
    expect(
      screen.getByRole('button', { name: /^America\/Chicago/ })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: /^Asia\/Shanghai/ })
    ).toBeInTheDocument()
  })

  it('shows abbreviations for the selected historical range', async () => {
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: Date.parse('2020-01-14T12:00:00.000Z'),
        end: Date.parse('2020-01-15T12:00:00.000Z'),
      })
    )
    renderComponent()
    await openTimezoneOptions()
    await openTimezoneFilter()

    expect(
      screen.getByRole('button', { name: 'America/Los_Angeles PST' })
    ).toBeInTheDocument()
    await fireEvent.input(
      screen.getByRole('searchbox', { name: 'Filter timezones' }),
      { target: { value: 'pacific standard time' } }
    )
    expect(
      screen.getByRole('button', { name: 'America/Los_Angeles PST' })
    ).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: /\(Local\)/ })
    ).not.toBeInTheDocument()
  })

  it('scrolls the selected timezone into view when opened', async () => {
    const original = Object.getOwnPropertyDescriptor(
      HTMLElement.prototype,
      'scrollIntoView'
    )
    const scrollIntoView = vi.fn()
    Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', {
      configurable: true,
      value: scrollIntoView,
    })

    try {
      localStorage.setItem('time-tz', 'America/Los_Angeles')
      renderComponent()
      await openTimezoneOptions()
      await vi.waitFor(() => expect(scrollIntoView).toHaveBeenCalledOnce())
      expect(scrollIntoView.mock.contexts[0]).toHaveAccessibleName(
        /^America\/Los_Angeles/
      )
    } finally {
      if (original) {
        Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', original)
      } else {
        Reflect.deleteProperty(HTMLElement.prototype, 'scrollIntoView')
      }
    }
  })

  it('applies a custom range through the embedded form', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-15T12:00:00.000Z'))
    localStorage.setItem('time-tz', 'UTC')
    renderComponent()

    await fireEvent.input(screen.getByLabelText('Start'), {
      target: { value: '2026-01-15' },
    })
    await fireEvent.input(screen.getByLabelText('Start time'), {
      target: { value: '10:00:00.123' },
    })
    await fireEvent.click(screen.getByRole('button', { name: 'Apply range' }))

    const saved = JSON.parse(localStorage.getItem('time-selection')!)
    expect(saved).toEqual({
      type: 'custom',
      start: new Date('2026-01-15T10:00:00.123Z').getTime(),
      end: new Date('2026-01-15T12:00:00.000Z').getTime(),
    })
    expect(window.location.search).toContain(`start=${saved.start}`)
    expect(window.location.search).toContain(`end=${saved.end}`)
  })

  it('preserves only dirty fields when selecting a named timezone', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-16T00:30:00.000Z'))
    localStorage.setItem('time-tz', 'UTC')
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: new Date('2026-01-15T20:00:00.000Z').getTime(),
        end: new Date('2026-01-16T00:00:00.456Z').getTime(),
      })
    )
    renderComponent()

    await fireEvent.input(screen.getByLabelText('Start time'), {
      target: { value: '15:00:00.123' },
    })
    await openTimezoneOptions()
    await fireEvent.click(
      screen.getByRole('button', { name: /^America\/Los_Angeles/ })
    )

    expect(screen.getByLabelText('Start')).toHaveValue('2026-01-15')
    expect(screen.getByLabelText('Start time')).toHaveValue('15:00:00.123')
    expect(screen.getByLabelText('End')).toHaveValue('2026-01-15')
    expect(screen.getByLabelText('End time')).toHaveValue('16:00:00.456')

    await fireEvent.click(screen.getByRole('button', { name: 'Apply range' }))

    expect(JSON.parse(localStorage.getItem('time-selection')!)).toEqual({
      type: 'custom',
      start: new Date('2026-01-15T23:00:00.123Z').getTime(),
      end: new Date('2026-01-16T00:00:00.456Z').getTime(),
    })
  })

  it('moves a dirty right-now end to the selected timezone date', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-16T00:30:00.000Z'))
    localStorage.setItem('time-tz', 'UTC')
    localStorage.setItem(
      'time-selection',
      JSON.stringify({
        type: 'custom',
        start: new Date('2026-01-15T20:00:00.000Z').getTime(),
        end: new Date('2026-01-16T00:00:00.456Z').getTime(),
      })
    )
    renderComponent()

    await fireEvent.input(screen.getByLabelText('Start time'), {
      target: { value: '15:00:00.123' },
    })
    await fireEvent.input(screen.getByLabelText('End time'), {
      target: { value: '' },
    })
    await openTimezoneOptions()
    await fireEvent.click(
      screen.getByRole('button', { name: /^America\/Los_Angeles/ })
    )

    expect(screen.getByLabelText('Start')).toHaveValue('2026-01-15')
    expect(screen.getByLabelText('Start time')).toHaveValue('15:00:00.123')
    expect(screen.getByLabelText('End')).toHaveValue('2026-01-15')
    expect(screen.getByLabelText('End time')).toHaveValue('')

    await fireEvent.click(screen.getByRole('button', { name: 'Apply range' }))
    expect(JSON.parse(localStorage.getItem('time-selection')!)).toEqual({
      type: 'custom',
      start: new Date('2026-01-15T23:00:00.123Z').getTime(),
      end: new Date('2026-01-16T00:30:00.000Z').getTime(),
    })
  })

  it('closes the active calendar when timezone options open and vice versa', async () => {
    renderComponent()
    const startCalBtn = screen.getByRole('button', {
      name: 'Choose start date',
    })
    expect(startCalBtn).toHaveAttribute('aria-expanded', 'true')

    await openTimezoneOptions()
    expect(startCalBtn).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.getByRole('searchbox', { name: 'Filter timezones' })
    ).toBeVisible()

    await fireEvent.click(startCalBtn)
    await tick()
    expect(startCalBtn).toHaveAttribute('aria-expanded', 'true')
    expect(
      screen.getByText('Timezone:').closest('details')
    ).not.toHaveAttribute('open')
  })

  it('clears search on first Escape and returns focus to summary on second Escape', async () => {
    renderComponent()
    const heading = screen.getByText('Timezone:').closest('summary')!
    expect(heading).not.toHaveClass('range-editor-row')

    await openTimezoneOptions()
    const filter = screen.getByRole('searchbox', { name: 'Filter timezones' })
    filter.focus()
    await fireEvent.input(filter, { target: { value: 'utc' } })

    await fireEvent.keyDown(filter, { key: 'Escape' })
    await tick()
    expect(filter).toHaveValue('')
    expect(heading.closest('details')).toHaveAttribute('open')

    await fireEvent.keyDown(filter, { key: 'Escape' })
    await tick()
    expect(heading.closest('details')).not.toHaveAttribute('open')
    expect(heading).toHaveFocus()
  })
})
