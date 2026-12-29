<script lang="ts">
  /*
   * MetricChartView is the "main" pane on the metrics page. It owns
   * the chart surface (combined histogram/quantile views, time-series chart, or an
   * unspecified-temporality callout). Histogram view tabs live in the
   * metrics page PaneHeader, same as Gauge/Sum aggregation tabs.
   *
   * It does NOT own selection, filters, fetches, or the bucket-series
   * lifecycle: those live in MetricViewContext. The chart view is a
   * pure renderer of the context's derivations and a thin invoker of
   * its methods (setActiveHistogramTab, onHeatmapSelect). The same
   * context is read by MetricDetailView for the Fields/Series
   * pane, so both panes stay in lockstep without prop chains.
   */
  import {
    getMetricViewContext,
    type BucketSeriesError,
  } from '@/features/metrics/metric-view-context.svelte'
  import MetricTimeSeriesChart from '@/features/metrics/Charts/MetricTimeSeriesChart.svelte'
  import HistogramChart from '@/features/metrics/Histograms/HistogramChart.svelte'
  import HistogramHeatmap from '@/features/metrics/Histograms/HistogramHeatmap.svelte'
  import HistogramCountLegend from '@/features/metrics/Histograms/HistogramCountLegend.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import {
    DEFAULT_METRIC_CHART_HEIGHT,
    MIN_METRIC_CHART_HEIGHT,
    chartPadding,
  } from '@/features/metrics/Charts/MetricChartPlot.svelte'
  import MetricChartEmpty from '@/features/metrics/Charts/MetricChartEmpty.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import type { MetricViewData } from '@/types/api-types'

  let {
    aggregateLoading = false,
    aggregateSummaryLoading = false,
    aggregateError = '',
    aggregateSummaryError = '',
    aggregateMetric,
    aggregateSummaryMetric,
    requestKey,
    alwaysEmphasizeQuantiles = false,
    bare = false,
  }: {
    aggregateLoading?: boolean
    aggregateSummaryLoading?: boolean
    aggregateError?: string
    aggregateSummaryError?: string
    aggregateMetric?: MetricViewData
    aggregateSummaryMetric?: MetricViewData
    requestKey?: number
    alwaysEmphasizeQuantiles?: boolean
    bare?: boolean
  } = $props()

  const SPEC_URL =
    'https://github.com/open-telemetry/opentelemetry-proto/blob/main/opentelemetry/proto/metrics/v1/metrics.proto#L286'

  const ctx = getMetricViewContext()
  const chartUnsafeTemporality = $derived(
    ctx.isHistogramKind
      ? ctx.isUnsafeTemporality
      : ctx.chartMetric?.metricType === 'Sum' &&
          ctx.chartMetric.aggregationTemporalityCode !== 1 &&
          ctx.chartMetric.aggregationTemporalityCode !== 2
  )
  const unsafeTemporalityCode = $derived(
    ctx.isHistogramKind
      ? ctx.temporalityCode
      : (ctx.chartMetric?.aggregationTemporalityCode ?? null)
  )
  const pending = $derived(
    ctx.isHistogramKind && ctx.activeHistogramTab === 'histogram'
      ? aggregateSummaryLoading
      : aggregateLoading
  )
  const error = $derived(
    ctx.isHistogramKind && ctx.activeHistogramTab === 'histogram'
      ? aggregateSummaryError
      : aggregateError
  )

  /** Plot area inside the chart pane (flex slot below tabs / subtitle). */
  let plotHostHeight = $state(0)

  let plotHeight = $derived(
    plotHostHeight > 0
      ? Math.max(MIN_METRIC_CHART_HEIGHT, Math.floor(plotHostHeight))
      : DEFAULT_METRIC_CHART_HEIGHT
  )

  function histogramEmptyMessage(hasIntervals: boolean) {
    if (ctx.visibleSeries.size === 0)
      return 'Nothing to see here — select a timeseries below'
    const hasReadings = ctx.metric?.timeseries.some(
      series =>
        ctx.visibleSeries.has(series.seriesRef) && series.datapointCount > 0
    )
    if (ctx.temporalityCode === 2 && hasReadings) {
      return hasIntervals
        ? 'No interval observations in this range. Cumulative charts show changes between readings; recorded totals are available in Details.'
        : 'Not enough cumulative readings to calculate interval activity. Recorded totals are available in Details.'
    }
    return hasIntervals
      ? 'No observations in this range'
      : 'No bucket data in range'
  }
</script>

{#snippet unspecifiedTemporalityNotice()}
  <ErrorNotice surface={bare ? 'bare' : 'panel'}>
    Cannot chart aggregationTemporality <span class="whitespace-nowrap">
      0 (Unspecified)
    </span>
    {#snippet detailContent()}
      Datapoints require <span class="whitespace-nowrap">1 (Delta)</span> or
      <span class="whitespace-nowrap">2 (Cumulative)</span> temporality.
    {/snippet}
    {#snippet action()}
      <a href={SPEC_URL} target="_blank" rel="noreferrer noopener">
        OpenTelemetry specification
      </a>
    {/snippet}
  </ErrorNotice>
{/snippet}

{#snippet bucketSeriesErrorMessage(err: BucketSeriesError)}
  {#if err.kind === 'unspecified'}
    {@render unspecifiedTemporalityNotice()}
  {:else if err.kind === 'boundsMismatch'}
    <ErrorNotice
      surface={bare ? 'bare' : 'panel'}
      message="Histogram bounds disagree"
      detail="Buckets in this window use incompatible boundaries."
    />
  {:else}
    <ErrorNotice surface={bare ? 'bare' : 'panel'} message={err.message} />
  {/if}
{/snippet}

{#snippet histogramChartSlot()}
  {@const activeBucketError =
    ctx.activeHistogramTab === 'heatmap'
      ? ctx.bucketSeriesError
      : ctx.activeHistogramTab === 'histogram'
        ? ctx.histogramChartError
        : null}
  {#if activeBucketError}
    <div class="metric-chart-view__notice-slot">
      {@render bucketSeriesErrorMessage(activeBucketError)}
    </div>
  {:else}
    <div class="metric-chart-view metric-chart-view--fill">
      <HistogramCountLegend />
      <div
        class="metric-chart-view__plot-host"
        bind:clientHeight={plotHostHeight}
      >
        {#if ctx.activeHistogramTab === 'heatmap'}
          {#if (pending || error) && !ctx.heatmapBucketSeries?.length}
            <div class="metric-chart-view__placeholder"></div>
          {:else if ctx.heatmapBucketSeries === null}
            <div class="metric-chart-view__placeholder">No histogram data</div>
          {:else if ctx.heatmapBucketSeries.length === 0 || ctx.heatmapBucketSeries.every(point => point.totals.count === 0)}
            <MetricChartEmpty
              height={plotHeight}
              message={histogramEmptyMessage(
                ctx.heatmapBucketSeries.length > 0
              )}
            />
          {:else}
            <HistogramHeatmap
              points={ctx.heatmapBucketSeries}
              height={plotHeight}
              unit={(aggregateMetric ?? ctx.metric)!.unit}
              timeRange={ctx.chartDataTimeRange ?? null}
              plotPaddingBottom={chartPadding.bottom}
              onSelect={ctx.onHeatmapSelect}
              onClearSelection={ctx.clearChartSelection}
              selectedTimestamp={ctx.heatmapColumnStartNs}
              {alwaysEmphasizeQuantiles}
              {bare}
            />
          {/if}
        {:else if ctx.activeHistogramTab === 'histogram'}
          {#if (pending || error) && !ctx.histogramChartDatapoint}
            <div class="metric-chart-view__placeholder"></div>
          {:else if !ctx.histogramChartDatapoint || ctx.histogramChartDatapoint.count === 0}
            <MetricChartEmpty
              height={plotHeight}
              message={histogramEmptyMessage(
                Boolean(ctx.histogramChartDatapoint)
              )}
            />
          {:else}
            <HistogramChart
              datapoint={ctx.histogramChartDatapoint}
              unit={(aggregateSummaryMetric ?? ctx.metric)!.unit}
              height={plotHeight}
              onClearSelection={ctx.clearChartSelection}
              {alwaysEmphasizeQuantiles}
              {bare}
            />
          {/if}
        {/if}
      </div>
    </div>
  {/if}
{/snippet}

{#snippet timeSeriesChartSlot()}
  <div class="metric-chart-view metric-chart-view--fill">
    <div
      class="metric-chart-view__plot-host"
      bind:clientHeight={plotHostHeight}
    >
      <!-- transformedGaugeSumChartTimeseries is the post-view, already
           visibility-filtered set: the context applies the current
           AggregationView (Raw / Sum / Avg / Rate) and bucketing, then drops
           the timeseries the user has unchecked in the legend. The
           chart trusts this array and renders every entry; the parent
           also resolves the empty-state copy here, since only the
           parent can distinguish "no series at all" from "all
           unchecked" (the chart only sees the post-filter slice). -->
      <MetricTimeSeriesChart
        timeseries={ctx.transformedGaugeSumChartTimeseries}
        highlightedTimestamp={ctx.highlightedTimestamp}
        highlightedPointID={ctx.selectedDatapointID}
        selectedSeriesKey={ctx.selectedSeriesKey}
        previewSeriesKey={ctx.previewSeriesKey}
        unit={ctx.chartMetric!.unit}
        height={plotHeight}
        colorByKey={ctx.timeseriesColorByKey}
        aggregationView={ctx.aggregationView}
        showStatOverlays={ctx.showSelectionStatOverlays}
        timeRange={ctx.chartDataTimeRange ?? null}
        onChartPointClick={ctx.onChartPointClick}
        onRateChartPointClick={ctx.onRateChartPointClick}
        onClearSelection={ctx.clearChartSelection}
        seriesStats={ctx.chartSeriesStatsByKey}
        {bare}
        emptyMessage={ctx.gaugeSumSeriesKeys.length === 0
          ? 'No datapoints to chart'
          : ctx.visibleSeries.size === 0
            ? 'Nothing to see here — select a timeseries below'
            : 'No datapoints in selected timeseries'}
      />
    </div>
  </div>
{/snippet}

{#key ctx.isHistogramKind ? ctx.activeHistogramTab : 'scalar'}
  <LoadingStatus
    {pending}
    {requestKey}
    label="Loading chart aggregate…"
    class="block p-3 text-subtle"
  />
{/key}
{#if error}<ErrorNotice
    surface={bare ? 'bare' : 'panel'}
    message={error}
    class="mt-[var(--layout-gap)] shrink-0"
  />{/if}
{#if !ctx.metric}
  <div class="metric-chart-view metric-chart-view--empty">
    <p class="text-base-content/40 text-sm">Select a metric to view details</p>
  </div>
{:else if chartUnsafeTemporality}
  <!-- ErrorNotice replaces the chart surface while any sibling detail view renders independently. -->
  <div class="metric-chart-view__notice-slot">
    {#if unsafeTemporalityCode === 0}
      {@render unspecifiedTemporalityNotice()}
    {:else if unsafeTemporalityCode === null}
      <ErrorNotice
        surface={bare ? 'bare' : 'panel'}
        message="Cannot chart missing aggregationTemporality"
      >
        {#snippet detailContent()}
          Datapoints require <span class="whitespace-nowrap">1 (Delta)</span> or
          <span class="whitespace-nowrap">2 (Cumulative)</span> temporality.
        {/snippet}
      </ErrorNotice>
    {:else}
      <ErrorNotice surface={bare ? 'bare' : 'panel'}>
        Cannot chart aggregationTemporality <span class="whitespace-nowrap">
          {unsafeTemporalityCode} (Unknown)
        </span>
        {#snippet detailContent()}
          Datapoints require <span class="whitespace-nowrap">1 (Delta)</span> or
          <span class="whitespace-nowrap">2 (Cumulative)</span> temporality.
        {/snippet}
      </ErrorNotice>
    {/if}
  </div>
{:else if ctx.isHistogramKind}
  {@render histogramChartSlot()}
{:else if ctx.metricType === 'Gauge' || ctx.metricType === 'Sum'}
  {@render timeSeriesChartSlot()}
{:else}
  <div class="metric-chart-view metric-chart-view--fill">
    <div
      class="metric-chart-view__plot-host"
      bind:clientHeight={plotHostHeight}
    >
      <div class="metric-chart-view__placeholder">
        No chart available for this metric type
      </div>
    </div>
  </div>
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  /* Outer chart container. shrink-0 in the parent flex column so the
     chart keeps its requested height; the detail pane below claims
     the remaining vertical space. */
  .metric-chart-view {
    @apply shrink-0 p-2;
  }

  /* Histogram + time-series chart panes flex-grow into the chart pane
     so the SVG plot can be measured against the full available height.
     min-h-0 + overflow-hidden contains layerchart's measured size --
     without it a horizontal scrollbar at the bottom would push the
     wrapper taller than the pane and the measurement loop would
     escape the panel. */
  .metric-chart-view--fill {
    @apply flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden;
  }

  .metric-chart-view--empty {
    @apply flex h-full items-center justify-center;
  }

  .metric-chart-view__notice-slot {
    @apply mt-[var(--layout-gap)] flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto;
  }

  .metric-chart-view__plot-host {
    @apply flex min-h-0 min-w-0 flex-1 flex-col;
  }

  .metric-chart-view__placeholder {
    @apply flex min-h-0 flex-1 items-center justify-center text-base-content/40 text-sm;
  }
</style>
