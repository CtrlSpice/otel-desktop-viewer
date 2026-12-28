// @vitest-environment jsdom
import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import UnspecifiedTemporalityCallout from './UnspecifiedTemporalityCallout.svelte'

describe('UnspecifiedTemporalityCallout', () => {
  it('renders an alert without ASCII art or bold text for code 0', () => {
    render(UnspecifiedTemporalityCallout, {
      props: { temporalityCode: 0 },
    })

    const alert = screen.getByRole('alert')
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)
    expect(alert).toHaveTextContent(
      'Cannot chart metric with aggregationTemporality 0 (Unspecified)'
    )
    expect(alert).toHaveTextContent(
      'OpenTelemetry forbids AGGREGATION_TEMPORALITY_UNSPECIFIED because datapoints cannot be interpreted as delta intervals or cumulative totals.'
    )

    const link = screen.getByRole('link', {
      name: 'OpenTelemetry metrics specification',
    })
    expect(link).toHaveAttribute(
      'href',
      expect.stringContaining('opentelemetry-proto')
    )
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer noopener')
  })

  it('identifies an unknown positive code without duplicating the code or showing code-0 copy', () => {
    render(UnspecifiedTemporalityCallout, {
      props: { temporalityCode: 99 },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent(
      'Cannot chart metric with aggregationTemporality 99 (Unknown)'
    )
    expect(alert).not.toHaveTextContent('99 (Unknown (99))')
    expect(alert).toHaveTextContent(
      'Charting requires 1 (Delta) or 2 (Cumulative) aggregation temporality.'
    )
    expect(alert).not.toHaveTextContent('AGGREGATION_TEMPORALITY_UNSPECIFIED')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('identifies an unknown negative code without code-0 copy', () => {
    render(UnspecifiedTemporalityCallout, {
      props: { temporalityCode: -1 },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent(
      'Cannot chart metric with aggregationTemporality -1 (Unknown)'
    )
    expect(alert).not.toHaveTextContent('AGGREGATION_TEMPORALITY_UNSPECIFIED')
    expect(alert).not.toHaveTextContent('forbids')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('reports missing aggregationTemporality without unknown or code-0 copy', () => {
    render(UnspecifiedTemporalityCallout, {
      props: { temporalityCode: null },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent(
      'Cannot chart metric with missing aggregationTemporality'
    )
    expect(alert).not.toHaveTextContent('(Unknown)')
    expect(alert).not.toHaveTextContent('AGGREGATION_TEMPORALITY_UNSPECIFIED')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(alert).toHaveTextContent(
      'Charting requires 1 (Delta) or 2 (Cumulative) aggregation temporality.'
    )
  })
})
