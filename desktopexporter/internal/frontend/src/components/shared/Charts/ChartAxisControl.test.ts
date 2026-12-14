// @vitest-environment jsdom
import { describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, within } from '@testing-library/svelte'
import ChartAxisControl from './ChartAxisControl.svelte'
import { renderWithContexts } from '@/test/render-helpers'

describe('ChartAxisControl', () => {
  it('renders plain subtle text without button chrome or chevron in static mode', () => {
    const { container } = renderWithContexts(ChartAxisControl, {
      label: 'Step',
    })

    const labelEl = screen.getByText('Step')
    expect(labelEl).toBeVisible()
    expect(labelEl).toHaveClass('chart-axis-control__static')
    expect(screen.queryByRole('button')).toBeNull()
    expect(container.querySelector('svg')).toBeNull()

    const singleOptionView = renderWithContexts(ChartAxisControl, {
      label: 'Tokens',
      value: 'tokens',
      options: [{ id: 'tokens', label: 'Tokens' }],
      onChange: vi.fn(),
    })
    expect(within(singleOptionView.container).queryByRole('button')).toBeNull()
    expect(within(singleOptionView.container).getByText('Tokens')).toHaveClass(
      'chart-axis-control__static'
    )
    singleOptionView.unmount()
  })

  it('renders an interactive pill trigger with chevron and selects primary and secondary options', async () => {
    const onMetricChange = vi.fn()
    const onScaleChange = vi.fn()

    renderWithContexts(ChartAxisControl, {
      label: 'Cost (USD) · log',
      value: 'cost',
      options: [
        { id: 'cost', label: 'Cost' },
        { id: 'duration', label: 'Duration' },
      ],
      secondaryGroup: {
        label: 'Scale',
        value: 'log',
        options: [
          { id: 'log', label: 'Log' },
          { id: 'linear', label: 'Linear' },
        ],
        onChange: onScaleChange,
      },
      onChange: onMetricChange,
    })

    const trigger = screen.getByRole('button', {
      name: 'Cost (USD) · log filter',
    })
    expect(trigger).toHaveClass('chart-axis-control__trigger')
    expect(trigger.querySelector('svg.popover-indicator')).not.toBeNull()

    await fireEvent.click(trigger)
    const popover = screen.getByRole('group', {
      name: 'Cost (USD) · log options',
    })
    expect(within(popover).getByRole('separator')).toBeInTheDocument()
    const scaleGroup = within(popover).getByRole('group', { name: 'Scale' })
    expect(
      within(scaleGroup).getByRole('button', { name: 'Log' })
    ).toHaveAttribute('aria-pressed', 'true')
    expect(
      within(scaleGroup).getByRole('button', { name: 'Linear' })
    ).toHaveAttribute('aria-pressed', 'false')

    await fireEvent.click(
      within(scaleGroup).getByRole('button', { name: 'Linear' })
    )
    expect(onScaleChange).toHaveBeenCalledWith('linear')

    await fireEvent.click(trigger)
    await fireEvent.click(
      within(popover).getByRole('button', { name: 'Duration' })
    )
    expect(onMetricChange).toHaveBeenCalledWith('duration')
  })

  it('renders accessible descriptions and second-line hints in a compact menu without nested buttons or help icons', async () => {
    renderWithContexts(ChartAxisControl, {
      label: 'Pass^k (%)',
      value: 'passPowK',
      options: [
        {
          id: 'passPowK',
          label: 'Pass^k',
          hint: 'All repeats pass',
          helpText: 'All repeats in the run passed.',
        },
        {
          id: 'passAt1',
          label: 'Pass@1',
          hint: 'Single-trial pass rate',
          helpText: 'Mean repeat pass rate.',
        },
      ],
      onChange: vi.fn(),
    })

    await fireEvent.click(
      screen.getByRole('button', { name: 'Pass^k (%) filter' })
    )
    const menu = screen.getByRole('group', { name: 'Pass^k (%) options' })
    expect(menu).toHaveClass('chart-axis-control__menu')
    const passPowKOption = within(menu).getByRole('button', {
      name: /Pass\^k/,
    })
    const passAt1Option = within(menu).getByRole('button', {
      name: /Pass@1/,
    })

    expect(passPowKOption).toHaveAccessibleDescription(
      'All repeats in the run passed.'
    )
    expect(passAt1Option).toHaveAccessibleDescription('Mean repeat pass rate.')
    expect(within(passPowKOption).getByText('All repeats pass')).toHaveClass(
      'chart-axis-control__hint'
    )
    expect(
      within(passAt1Option).getByText('Single-trial pass rate')
    ).toHaveClass('chart-axis-control__hint')
    expect(menu.querySelector('.chart-axis-control__help-icon')).toBeNull()
    expect(menu.querySelectorAll('svg')).toHaveLength(2)
    expect(within(menu).queryByRole('button', { name: /Explain / })).toBeNull()
    expect(passPowKOption.querySelector('button')).toBeNull()
  })
})
