<script lang="ts">
  import { onDestroy, tick, untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    ChartHistogramIcon,
    TemperatureIcon,
  } from '@hugeicons/core-free-icons'
  import PaneHeader, {
    paneTabID,
  } from '@/components/shared/Layout/PaneHeader.svelte'
  import ErrorNotice from '@/components/shared/ErrorNotice.svelte'
  import SignalBadges from '@/components/shared/Cards/SignalBadges.svelte'
  import MetricChartView from '@/features/metrics/Charts/MetricChartView.svelte'
  import ChartStatOverlaysToggle from '@/features/metrics/Charts/ChartStatOverlaysToggle.svelte'
  import { aggregationViewTabs } from '@/features/metrics/Charts/aggregation-view-tabs'
  import type { AggregationView } from '@/features/metrics/Charts/aggregation'
  import {
    setChartSelectionAttachContext,
    type ChartSelectionAttachPayload,
    type DockedChartSelection,
  } from '@/features/metrics/Charts/chart-selection-attach-context'
  import { histogramViewTabs } from '@/features/metrics/Histograms/histogram-view-tabs'
  import { createMetricViewContext } from '@/features/metrics/metric-view-context.svelte'
  import type {
    AggregateBucket,
    MetricViewData,
    ScalarAggregate,
  } from '@/types/api-types'
  import {
    decodeMetricAggregateBase64,
    decodeMetricViewBase64,
  } from './decode-arrow'
  import McpMetricDetail from './McpMetricDetail.svelte'
  import { createHeightTransitionController } from './tab-height-transition'
  import type { MetricChartBlockData, MetricChartOverlay } from './types'

  type Props = {
    data: MetricChartBlockData
    overlay?: MetricChartOverlay
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onFetchArrowFrame?: (handleId: string) => Promise<string>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    data,
    overlay,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onFetchArrowFrame,
    onToggleAttachContext,
  }: Props = $props()

  const chartPanelID = $props.id()

  let metric = $state<MetricViewData | null>(null)
  let aggregate = $state<AggregateBucket[] | null>(null)
  let aggregateSummary = $state<AggregateBucket | null>(null)
  let scalarAggregate = $state<ScalarAggregate | null>(null)
  let dockedSelection = $state<DockedChartSelection | null>(null)
  let decodeError = $state('')
  let loadingFrames = $state(false)

  const visibleKeys = $derived(
    metric ? metric.timeseries.map(series => series.seriesRef) : undefined
  )

  const metricCtx = createMetricViewContext(
    () => metric ?? undefined,
    () => aggregate,
    () => aggregateSummary,
    () => scalarAggregate,
    () => undefined,
    () => undefined,
    () => null,
    () => metric ?? undefined,
    () => undefined,
    () => visibleKeys,
    { syncUrl: false }
  )

  let chartAggregationTabs = $derived(
    aggregationViewTabs(metricCtx.availableAggregationViews)
  )
  let lastValuesView = $state<AggregationView>('raw')
  let valuesMetricRef: string | undefined
  let surfaceEl = $state<HTMLDivElement | null>(null)
  const heightTransition = createHeightTransitionController()
  let transitionEpoch = 0

  $effect(() => {
    const metricRef = metricCtx.metric?.metricRef
    if (metricRef !== valuesMetricRef) {
      valuesMetricRef = metricRef
      lastValuesView = 'raw'
      transitionEpoch += 1
      heightTransition.reset()
    }
    if (metricCtx.aggregationView !== 'rate') {
      lastValuesView = metricCtx.aggregationView
    }
  })

  function animateSurfaceOnTabSwitch() {
    const myEpoch = ++transitionEpoch
    const prevHeight = surfaceEl
      ? Math.round(surfaceEl.getBoundingClientRect().height)
      : 0
    void tick().then(() => {
      if (myEpoch !== transitionEpoch) return
      heightTransition.animateNow(surfaceEl, prevHeight)
    })
  }

  onDestroy(() => {
    transitionEpoch += 1
    heightTransition.reset()
  })

  let showChartAggregationTabs = $derived(
    (metric?.metricType === 'Sum' || metric?.metricType === 'Gauge') &&
      chartAggregationTabs.length > 1
  )
  let showChartHistogramTabs = $derived(
    metric?.metricType === 'Histogram' ||
      metric?.metricType === 'ExponentialHistogram'
  )
  let showChartOverlayControls = $derived(
    metricCtx.showChartStatOverlaysToggleVisible
  )
  let showChartTitleTabs = $derived(
    showChartAggregationTabs || showChartHistogramTabs
  )
  let activeChartTabID = $derived(
    showChartAggregationTabs
      ? metricCtx.aggregationView === 'rate'
        ? 'rate'
        : 'values'
      : metricCtx.activeHistogramTab
  )
  let chartTabPanelAttrs = $derived.by(() =>
    showChartTitleTabs
      ? {
          id: chartPanelID,
          role: 'tabpanel' as const,
          'aria-labelledby': paneTabID(chartPanelID, activeChartTabID),
          tabindex: 0,
        }
      : { id: chartPanelID }
  )

  function selectionToAttachPayload(
    selection: DockedChartSelection
  ): ChartSelectionAttachPayload {
    const hasColumns = selection.rowColumns.some(column => column.length > 0)
    return {
      timestamp: selection.timestamp,
      metaRows: selection.metaRows,
      rows: hasColumns
        ? selection.rowColumns.flatMap((column, columnIndex) => {
            const prefix = selection.columnLabels[columnIndex]
            return column.map(row => ({
              label: prefix ? `${prefix} · ${row.label}` : row.label,
              glyph: row.glyph,
              valueText: row.valueText,
            }))
          })
        : selection.rows.map(row => ({
            label: row.label,
            glyph: row.glyph,
            valueText: row.valueText,
          })),
      aggregateRows: selection.aggregateRows.map(row => ({
        label: row.label,
        valueText: row.valueText,
      })),
    }
  }

  function buildAttachItem(payload: ChartSelectionAttachPayload) {
    const metricName = metric?.name ?? data.name
    const metricType = metric?.metricType ?? data.metricType
    const unit = metric?.unit ?? data.unit
    const key = `metric:${data.metricRef}:${activeChartTabID}:${payload.timestamp}`
    const label = `${metricName} (${payload.timestamp})`
    const lines = [
      `Metric: ${metricName}`,
      unit ? `Type: ${metricType} (${unit})` : `Type: ${metricType}`,
    ]
    if (data.serviceName) {
      lines.push(`Service: ${data.serviceName}`)
    }
    lines.push(`View: ${activeChartTabID}`)
    if (payload.timestamp) {
      lines.push(`Timestamp: ${payload.timestamp}`)
    }
    if (payload.metaRows) {
      for (const row of payload.metaRows) {
        lines.push(`${row.label}: ${row.valueText}`)
      }
    }
    for (const row of payload.rows) {
      const rowLabel = row.glyph ? `${row.glyph} ${row.label}` : row.label
      lines.push(`${rowLabel}: ${row.valueText}`)
    }
    for (const row of payload.aggregateRows) {
      lines.push(`${row.label}: ${row.valueText}`)
    }
    return { key, label, text: lines.join('\n') }
  }

  const dockedAttachItem = $derived(
    dockedSelection
      ? buildAttachItem(selectionToAttachPayload(dockedSelection))
      : null
  )

  setChartSelectionAttachContext({
    get enabled() {
      return canAttachContext
    },
    docked: true,
    isAttached(payload) {
      return attachedKeys.has(buildAttachItem(payload).key)
    },
    onToggleAttach(payload) {
      const item = buildAttachItem(payload)
      onToggleAttachContext(item.key, item.label, item.text)
    },
    onSelectionChange(next) {
      dockedSelection = next
    },
  })

  async function resolveFrame(
    inlineFrame: string | undefined,
    handleId: string | undefined,
    encoding: MetricChartBlockData['encoding']
  ): Promise<string> {
    if (inlineFrame) return inlineFrame
    if (encoding === 'arrow-handle' && handleId && onFetchArrowFrame) {
      return onFetchArrowFrame(handleId)
    }
    return ''
  }

  function applyOverlayView(viewMode: MetricChartOverlay['view']) {
    if (viewMode === 'rate') {
      if (metricCtx.availableAggregationViews.includes('rate')) {
        metricCtx.setAggregationView('rate')
      }
    } else if (viewMode === 'values') {
      if (!metricCtx.isHistogramKind) {
        const fallback =
          metricCtx.availableAggregationViews.find(view => view !== 'rate') ??
          'raw'
        metricCtx.setAggregationView(fallback)
      }
    } else if (viewMode === 'heatmap') {
      if (metricCtx.isHistogramKind) {
        metricCtx.setActiveHistogramTab('heatmap')
      }
    } else if (viewMode === 'histogram') {
      if (metricCtx.isHistogramKind) {
        metricCtx.setActiveHistogramTab('histogram')
      }
    }
  }

  $effect(() => {
    const current = data
    const viewMode = overlay?.view
    decodeError = ''

    let cancelled = false

    async function load() {
      loadingFrames = true
      try {
        const metricBase64 = await resolveFrame(
          current.metricFrame,
          current.metricHandleId,
          current.encoding
        )
        if (cancelled) return
        if (!metricBase64) {
          metric = null
          aggregate = null
          aggregateSummary = null
          scalarAggregate = null
          decodeError = 'Metric Arrow frame is unavailable.'
          return
        }
        const decodedMetric = decodeMetricViewBase64(metricBase64)

        const [aggBase64, summaryBase64] = await Promise.all([
          resolveFrame(
            current.aggregateFrame,
            current.aggregateHandleId,
            current.encoding
          ),
          resolveFrame(
            current.aggregateSummaryFrame,
            current.aggregateSummaryHandleId,
            current.encoding
          ),
        ])
        if (cancelled) return

        const decodedAgg = aggBase64
          ? decodeMetricAggregateBase64(aggBase64)
          : null
        const decodedSummary = summaryBase64
          ? decodeMetricAggregateBase64(summaryBase64)
          : null

        aggregate = decodedAgg?.aggregate ?? null
        scalarAggregate = decodedAgg?.scalarAggregate ?? null
        aggregateSummary = decodedSummary?.aggregate?.[0] ?? null
        metric = decodedMetric

        untrack(() => {
          dockedSelection = null
          metricCtx.seedForMetric(decodedMetric)
          if (
            decodedMetric.metricType === 'Gauge' ||
            decodedMetric.metricType === 'Sum'
          ) {
            metricCtx.setShowSelectionStatOverlays(false)
          }
          applyOverlayView(viewMode)
        })
      } catch (err) {
        if (!cancelled) {
          metric = null
          aggregate = null
          aggregateSummary = null
          scalarAggregate = null
          decodeError = err instanceof Error ? err.message : String(err)
        }
      } finally {
        if (!cancelled) loadingFrames = false
      }
    }

    void load()
    return () => {
      cancelled = true
    }
  })
</script>

{#snippet metricChartHeaderBadge()}
  {#if metric}
    <SignalBadges
      signal="metric"
      metricType={metricCtx.metricType}
      aggregationTemporality={metricCtx.temporality}
      isMonotonic={metricCtx.metricType === 'Sum'
        ? (metric.isMonotonic ?? null)
        : null}
    />
  {/if}
{/snippet}

{#snippet overlayControl()}
  <ChartStatOverlaysToggle ctx={metricCtx} />
{/snippet}

{#snippet heatmapIcon()}
  <HugeiconsIcon
    icon={TemperatureIcon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet histogramIcon()}
  <HugeiconsIcon
    icon={ChartHistogramIcon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

<div class="mcp-metric-block">
  {#if loadingFrames}
    <p class="mcp-metric-block__state">Loading metric chart…</p>
  {:else if decodeError}
    <ErrorNotice surface="bare" message={decodeError} />
  {:else if metric}
    {@const histogramChartTabs = histogramViewTabs().map(tab => ({
      ...tab,
      icon: tab.id === 'heatmap' ? heatmapIcon : histogramIcon,
    }))}

    <div class="mcp-metric-block__surface" bind:this={surfaceEl}>
      {#if showChartTitleTabs}
        <PaneHeader
          bare
          mode="title-tabs"
          title={stackTitle || metric.name}
          subtitleService={data.serviceName || undefined}
          tabs={showChartAggregationTabs
            ? chartAggregationTabs
            : histogramChartTabs}
          activeID={activeChartTabID}
          onSelect={id => {
            animateSurfaceOnTabSwitch()
            if (showChartAggregationTabs) {
              metricCtx.setAggregationView(
                id === 'rate' ? 'rate' : lastValuesView
              )
            } else if (
              id === 'heatmap' ||
              id === 'histogram' ||
              id === 'quantiles'
            ) {
              metricCtx.setActiveHistogramTab(id)
            }
          }}
          ariaLabel="Metric chart"
          tabPanelID={chartPanelID}
        >
          {#snippet badge()}{@render metricChartHeaderBadge()}{/snippet}
          {#snippet tabsLeading()}
            {#if showChartOverlayControls}{@render overlayControl()}{/if}
          {/snippet}
        </PaneHeader>
      {:else}
        <PaneHeader
          bare
          mode="title"
          title={stackTitle || metric.name}
          subtitleService={data.serviceName || undefined}
          ariaLabel="Metric chart"
        >
          {#snippet badge()}{@render metricChartHeaderBadge()}{/snippet}
          {#snippet metaRight()}
            {#if showChartOverlayControls}{@render overlayControl()}{/if}
          {/snippet}
        </PaneHeader>
      {/if}

      <div
        {...chartTabPanelAttrs}
        class="mcp-metric-block__chart"
        class:mcp-metric-block__chart--histogram={metricCtx.isHistogramKind}
      >
        <MetricChartView
          bare
          aggregateMetric={metric}
          aggregateSummaryMetric={metric}
          alwaysEmphasizeQuantiles
        />
      </div>
    </div>
    {#if dockedSelection}
      <McpMetricDetail
        selection={dockedSelection}
        isHistogram={metricCtx.isHistogramKind}
        activeView={activeChartTabID}
        {canAttachContext}
        isAttached={dockedAttachItem
          ? attachedKeys.has(dockedAttachItem.key)
          : false}
        onToggleAttach={() => {
          if (dockedAttachItem) {
            onToggleAttachContext(
              dockedAttachItem.key,
              dockedAttachItem.label,
              dockedAttachItem.text
            )
          }
        }}
        onClose={() => {
          dockedSelection?.onClear?.()
          metricCtx.clearChartSelection()
          dockedSelection = null
        }}
      />
    {/if}
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-metric-block {
    @apply flex flex-col gap-2 overflow-hidden bg-transparent;
    container-type: inline-size;
  }

  @container (max-width: 560px) {
    .mcp-metric-block :global(.pane-header) {
      flex-wrap: wrap;
      row-gap: 0.375rem;
      height: auto;
      padding-block: 0.375rem;
    }

    .mcp-metric-block :global(.pane-header__top) {
      flex: 1 1 100%;
      min-width: 0;
    }

    .mcp-metric-block :global(.pane-header__tab-group),
    .mcp-metric-block :global(.pane-header__meta-row) {
      margin-left: auto;
    }
  }

  .mcp-metric-block__surface {
    @apply flex min-w-0 flex-col gap-2;
  }

  .mcp-metric-block__chart {
    @apply flex min-h-0 min-w-0 shrink-0 flex-col overflow-hidden;
    height: 300px;
    min-height: 300px;
  }

  .mcp-metric-block__chart--histogram {
    height: 400px;
    min-height: 400px;
  }

  .mcp-metric-block__state {
    @apply px-4 py-6 text-sm text-subtle;
  }
</style>
