// @vitest-environment jsdom
import { describe, expect, it, afterEach, vi } from 'vitest'
import { screen, fireEvent } from '@testing-library/svelte'
import PresetTimeRanges from './PresetTimeRanges.svelte'
import { renderWithContexts, setTestUrl } from '@/test/render-helpers'

const PRESET_LABELS = [
  'All',
  '5 min',
  '15 min',
  '30 min',
  '1 hr',
  '6 hr',
  '24 hr',
  '7 days',
]

function renderComponent() {
  setTestUrl('/traces')
  return renderWithContexts(PresetTimeRanges)
}

function getPresetButton(label: string) {
  return screen.getByRole('button', {
    name: label === 'All' ? 'All time' : `Last ${label}`,
  })
}

describe('PresetTimeRanges', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('renders every preset button', () => {
    renderComponent()
    for (const label of PRESET_LABELS) {
      expect(getPresetButton(label)).toBeInTheDocument()
    }
  })

  it('selects the 1 hr preset by default', () => {
    renderComponent()
    expect(getPresetButton('1 hr')).toHaveAttribute('aria-pressed', 'true')
    expect(getPresetButton('1 hr')).toHaveClass('header-tab')
    for (const label of PRESET_LABELS) {
      if (label === '1 hr') continue
      expect(getPresetButton(label)).toHaveAttribute('aria-pressed', 'false')
      expect(getPresetButton(label)).toHaveClass('header-tab')
    }
  })

  it('renders and toggles the preset anchor radiogroup', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-15T12:00:00.000Z'))
    const { getByRole } = renderComponent()
    const nowRadio = getByRole('radio', { name: 'Relative to now' })
    const latestRadio = getByRole('radio', { name: 'Relative to latest data' })

    expect(nowRadio).toHaveAttribute('aria-checked', 'true')
    expect(nowRadio).toHaveAttribute('tabindex', '0')
    expect(latestRadio).toHaveAttribute('aria-checked', 'false')
    expect(latestRadio).toHaveAttribute('tabindex', '-1')

    await fireEvent.click(latestRadio)
    expect(nowRadio).toHaveAttribute('aria-checked', 'false')
    expect(nowRadio).toHaveAttribute('tabindex', '-1')
    expect(latestRadio).toHaveAttribute('aria-checked', 'true')
    expect(latestRadio).toHaveAttribute('tabindex', '0')
    expect(localStorage.getItem('time-preset-anchor')).toBe('latest')
  })

  it('supports arrow, Home, and End keyboard navigation in the preset anchor radiogroup', async () => {
    const { getByRole } = renderComponent()
    const group = getByRole('radiogroup', { name: 'Preset reference point' })
    const nowRadio = getByRole('radio', { name: 'Relative to now' })
    const latestRadio = getByRole('radio', { name: 'Relative to latest data' })

    nowRadio.focus()
    await fireEvent.keyDown(group, { key: 'ArrowRight' })
    expect(latestRadio).toHaveAttribute('aria-checked', 'true')
    expect(latestRadio).toHaveFocus()

    await fireEvent.keyDown(group, { key: 'ArrowLeft' })
    expect(nowRadio).toHaveAttribute('aria-checked', 'true')
    expect(nowRadio).toHaveFocus()

    await fireEvent.keyDown(group, { key: 'End' })
    expect(latestRadio).toHaveAttribute('aria-checked', 'true')
    expect(latestRadio).toHaveFocus()

    await fireEvent.keyDown(group, { key: 'Home' })
    expect(nowRadio).toHaveAttribute('aria-checked', 'true')
    expect(nowRadio).toHaveFocus()
  })

  it('applies a duration preset and updates the time context', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-15T12:00:00.000Z'))
    renderComponent()

    await fireEvent.click(getPresetButton('5 min'))

    const saved = JSON.parse(localStorage.getItem('time-selection')!)
    expect(saved).toEqual({
      type: 'preset',
      durationMs: 300_000,
    })
    expect(window.location.search).toContain(`start=${Date.now() - 300_000}`)
    expect(window.location.search).toContain(`end=${Date.now()}`)
    expect(getPresetButton('5 min')).toHaveAttribute('aria-pressed', 'true')
    expect(getPresetButton('All')).toHaveAttribute('aria-pressed', 'false')
  })

  it('applies All as an explicit unbounded selection', async () => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-01-15T12:00:00.000Z'))
    renderComponent()

    await fireEvent.click(getPresetButton('All'))

    const saved = JSON.parse(localStorage.getItem('time-selection')!)
    expect(saved).toEqual({ type: 'all' })
    expect(window.location.search).toBe('?time=all')
    expect(localStorage.getItem('datetime-filter-recent')).toBeNull()
  })
})
