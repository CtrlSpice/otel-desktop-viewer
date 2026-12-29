// @vitest-environment jsdom
import { tick } from 'svelte'
import { beforeEach, describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/svelte'
import { setTestUrl } from '@/test/render-helpers'
import MetricChartView from './MetricChartView.svelte'
import MetricChartHarness from '@/test/harnesses/MetricChartHarness.svelte'
import type { MetricViewContext } from '@/features/metrics/metric-view-context.svelte'
import type { MetricViewData } from '@/types/api-types'

function makeMetric(overrides: Partial<MetricViewData> = {}): MetricViewData {
  const resource = { attributes: [], droppedAttributesCount: 0 }
  return {
    metricRef: 'metric-1',
    name: 'http.server.request.duration',
    description: '',
    metadata: [],
    unit: 'ms',
    metricType: 'Histogram',
    aggregationTemporality: 'Cumulative',
    aggregationTemporalityCode: 2,
    isMonotonic: null,
    resource,
    resourceDroppedAttributesCount: 0,
    resourceSchemaUrl: '',
    scope: { ...resource, name: 'test-scope', version: '1.0.0' },
    scopeName: 'test-scope',
    scopeVersion: '1.0.0',
    scopeSchemaUrl: '',
    scopeDroppedAttributesCount: 0,
    lastSeenNs: 1n,
    datapointCount: 1,
    boundsMismatch: null,
    window: {
      requested: { startNs: null, endNs: null },
      effective: { startNs: 1n, endNs: 2n },
    },
    timeseries: [
      {
        seriesRef: 'series-1',
        attributes: [],
        attributesComplete: true,
        labelPreviews: [],
        resource,
        datapoints: [],
        stats: null,
        views: null,
        rateStats: null,
        sparkline: null,
        datapointCount: 1,
        lastSeenNs: 1n,
      },
    ],
    ...overrides,
  }
}

describe('MetricChartView error notices', () => {
  beforeEach(() => {
    localStorage.clear()
    setTestUrl('/metrics/metric-1')
  })

  it('renders an alert without ASCII art or bold text for temporality code 0', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          aggregationTemporality: 'Unspecified',
          aggregationTemporalityCode: 0,
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)
    expect(alert).toHaveTextContent(
      'Cannot chart aggregationTemporality 0 (Unspecified)'
    )
    expect(alert).toHaveTextContent(
      'Datapoints require 1 (Delta) or 2 (Cumulative) temporality.'
    )

    const link = screen.getByRole('link', {
      name: 'OpenTelemetry specification',
    })
    expect(link).toHaveAttribute(
      'href',
      expect.stringContaining('opentelemetry-proto')
    )
    expect(link).toHaveAttribute('target', '_blank')
    expect(link).toHaveAttribute('rel', 'noreferrer noopener')
  })

  it('identifies an unknown positive temporality code without duplicating the code or showing code-0 copy', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          aggregationTemporality: 'Unknown',
          aggregationTemporalityCode: 99,
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent(
      'Cannot chart aggregationTemporality 99 (Unknown)'
    )
    expect(alert).not.toHaveTextContent('99 (Unknown (99))')
    expect(alert).toHaveTextContent(
      'Datapoints require 1 (Delta) or 2 (Cumulative) temporality.'
    )
    expect(alert).not.toHaveTextContent('Unspecified')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('identifies an unknown negative temporality code without code-0 copy', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          aggregationTemporality: 'Unknown',
          aggregationTemporalityCode: -1,
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent(
      'Cannot chart aggregationTemporality -1 (Unknown)'
    )
    expect(alert).not.toHaveTextContent('Unspecified')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
  })

  it('reports missing aggregationTemporality without unknown or code-0 copy', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          aggregationTemporality: null,
          aggregationTemporalityCode: null,
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent(
      'Cannot chart missing aggregationTemporality'
    )
    expect(alert).not.toHaveTextContent('(Unknown)')
    expect(alert).not.toHaveTextContent('Unspecified')
    expect(screen.queryByRole('link')).not.toBeInTheDocument()
    expect(alert).toHaveTextContent(
      'Datapoints require 1 (Delta) or 2 (Cumulative) temporality.'
    )
  })

  it('renders boundsMismatch without em dashes on the heatmap tab', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          boundsMismatch: { seriesBuckets: 2, aggregateBuckets: 3 },
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent('Histogram bounds disagree')
    expect(alert).toHaveTextContent(
      'Buckets in this window use incompatible boundaries.'
    )
    expect(alert.textContent).not.toContain('—')
    expect(alert.querySelectorAll('pre')).toHaveLength(0)
    expect(alert.querySelectorAll('[role="img"]')).toHaveLength(0)
    expect(alert.querySelectorAll('strong')).toHaveLength(0)
  })

  it('renders boundsMismatch without em dashes on the histogram tab', async () => {
    let metricContext: MetricViewContext | undefined
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          boundsMismatch: { seriesBuckets: 2, aggregateBuckets: 3 },
        }),
        oncontext: ctx => {
          metricContext = ctx
        },
      },
    })

    metricContext?.setActiveHistogramTab('histogram')
    await tick()

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent('Histogram bounds disagree')
    expect(alert).toHaveTextContent(
      'Buckets in this window use incompatible boundaries.'
    )
    expect(alert.textContent).not.toContain('—')
  })

  it('renders top-level aggregateError and aggregateSummaryError as alerts', async () => {
    let metricContext: MetricViewContext | undefined
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        componentProps: {
          aggregateError: 'Could not load heatmap aggregate.',
          aggregateSummaryError: 'Could not load histogram summary.',
        },
        metric: makeMetric(),
        oncontext: ctx => {
          metricContext = ctx
        },
      },
    })

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not load heatmap aggregate.'
    )

    metricContext?.setActiveHistogramTab('histogram')
    await tick()

    expect(screen.getByRole('alert')).toHaveTextContent(
      'Could not load histogram summary.'
    )
  })

  it('renders ErrorNotice for Sum metrics with unspecified temporality', () => {
    render(MetricChartHarness, {
      props: {
        component: MetricChartView,
        metric: makeMetric({
          metricType: 'Sum',
          aggregationTemporality: 'Unspecified',
          aggregationTemporalityCode: 0,
        }),
      },
    })

    const alert = screen.getByRole('alert')
    expect(alert).toHaveClass(
      'error-notice',
      'error-notice--error',
      'error-notice--panel'
    )
    expect(alert).not.toHaveClass('error-notice--centered')
    expect(alert).toHaveTextContent(
      'Cannot chart aggregationTemporality 0 (Unspecified)'
    )
  })
})
