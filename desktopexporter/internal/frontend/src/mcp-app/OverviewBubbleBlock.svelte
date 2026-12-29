<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BarChartHorizontalIcon,
    BubbleChatAddIcon,
    BubbleChatDoneIcon,
    Cancel01Icon,
    ChartHistogramIcon,
    ChartLineData02Icon,
  } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import PaneHeader from '@/components/shared/Layout/PaneHeader.svelte'
  import OverviewBubbleChart, {
    type OverviewLegendGroup,
  } from '@/components/shared/Charts/OverviewBubbleChart.svelte'
  import { nsStringToMs } from '@/components/shared/Charts/overview-bubble-layout'
  import { getTimeContextOptional } from '@/contexts/time-context.svelte'
  import { LogIcon } from '@/icons'
  import { serviceColorIdentity } from '@/utils/colours/service-color-identity'
  import { traceServiceColor } from '@/utils/colours/trace-service-color'
  import { themeSignal } from '@/state/theme.svelte'
  import { formatDateTimeMs, formatDuration } from '@/utils/time'
  import {
    bucketTimeWindow,
    buildOverviewBubbleContext,
    buildOverviewRangeContext,
    formatWindowLabel,
    LOG_SEVERITY_CATEGORIES,
    pluralize,
    summarizeOverviewRange,
    type HomeBubbleDatum,
    type LogsBubbleDatum,
    type MetricsBubbleDatum,
    type SignalBubbleDatum,
    type TraceBubbleDatum,
  } from './overview-bubble-selection'
  import type { OverviewBubbleBlockData } from './types'

  type OverviewSelection =
    | { kind: 'bubble'; id: string }
    | { kind: 'range'; startMs: number; endMs: number }

  type Props = {
    blockId: string
    data: OverviewBubbleBlockData
    stackTitle?: string
    canAttachContext: boolean
    attachedKeys: ReadonlySet<string>
    onToggleAttachContext: (key: string, label: string, text: string) => void
  }

  let {
    blockId,
    data,
    stackTitle,
    canAttachContext,
    attachedKeys,
    onToggleAttachContext,
  }: Props = $props()

  const timeContext = getTimeContextOptional()
  const activeTimezone = $derived(timeContext?.tz ?? 'UTC')

  let hiddenGroupKeys = $state<ReadonlySet<string>>(new Set())
  let hoveredGroupKey = $state<string | null>(null)
  let selection = $state.raw<OverviewSelection | null>(null)

  $effect(() => {
    void data
    hiddenGroupKeys = new Set()
    hoveredGroupKey = null
    selection = null
  })

  function handleBubbleClick(datum: SignalBubbleDatum) {
    if (selection?.kind === 'bubble' && selection.id === datum.id) {
      selection = null
      return
    }
    selection = { kind: 'bubble', id: datum.id }
  }

  function handleZoomRange(rangeStartMs: number, rangeEndMs: number) {
    const minMs = Math.min(rangeStartMs, rangeEndMs)
    const maxMs = Math.max(rangeStartMs, rangeEndMs)
    if (!Number.isFinite(minMs) || !Number.isFinite(maxMs) || maxMs <= minMs) {
      return
    }
    selection = { kind: 'range', startMs: minMs, endMs: maxMs }
  }

  function nsStringToFloatMs(value: string): number {
    return Number(BigInt(value)) / 1_000_000
  }

  function formatDurationTickMs(ms: number): string {
    if (!Number.isFinite(ms) || ms <= 0) return '0 ms'
    if (ms >= 60_000) return `${Number((ms / 60_000).toFixed(1))} m`
    if (ms >= 1_000) return `${Number((ms / 1_000).toFixed(2))} s`
    if (ms >= 1) return `${Number(ms.toFixed(1))} ms`
    const us = ms * 1_000
    if (us >= 1) return `${Number(us.toFixed(1))} μs`
    return `${Math.round(ms * 1_000_000)} ns`
  }

  function defaultSignalTitle(
    signal: OverviewBubbleBlockData['signal']
  ): string {
    switch (signal) {
      case 'home':
        return 'Telemetry overview'
      case 'traces':
        return 'Traces overview'
      case 'logs':
        return 'Logs overview'
      case 'metrics':
        return 'Metrics overview'
    }
  }

  const headerTitle = $derived(stackTitle || defaultSignalTitle(data.signal))

  const overviewItems = $derived.by((): SignalBubbleDatum[] => {
    if (data.signal === 'home') {
      const items: HomeBubbleDatum[] = []
      for (const bucket of data.overview.buckets) {
        if (bucket.totalCount <= 0) continue
        items.push({
          kind: 'home',
          id: `${bucket.serviceIdentity}:${bucket.bucketStart}`,
          groupKey: bucket.serviceIdentity,
          groupLabel: bucket.serviceName || 'Unnamed service',
          timeMs: nsStringToMs(bucket.bucketStart),
          count: bucket.totalCount,
          errorCount: bucket.errorCount,
          color: traceServiceColor(bucket.serviceName, themeSignal.value),
          bucket,
        })
      }
      return items
    }

    if (data.signal === 'traces') {
      const items: TraceBubbleDatum[] = []
      for (const bucket of data.overview.buckets) {
        if (bucket.traceCount <= 0 || bucket.medianDurationNs === null) continue
        items.push({
          kind: 'traces',
          id: `${bucket.serviceIdentity}:${bucket.bucketStart}`,
          groupKey: bucket.serviceIdentity,
          groupLabel: bucket.serviceName || 'Unnamed service',
          timeMs: nsStringToMs(bucket.bucketStart),
          count: bucket.traceCount,
          errorCount: bucket.errorCount,
          yValue: nsStringToFloatMs(bucket.medianDurationNs),
          color: traceServiceColor(bucket.serviceName, themeSignal.value),
          bucket,
        })
      }
      return items
    }

    if (data.signal === 'logs') {
      const items: LogsBubbleDatum[] = []
      for (const bucket of data.overview.buckets) {
        if (bucket.logCount <= 0) continue
        items.push({
          kind: 'logs',
          id: `${bucket.serviceIdentity}:${bucket.severityCategory}:${bucket.bucketStart}`,
          groupKey: bucket.serviceIdentity,
          groupLabel: bucket.serviceName || 'Unnamed service',
          timeMs: nsStringToMs(bucket.bucketStart),
          count: bucket.logCount,
          errorCount: bucket.errorCount,
          color: traceServiceColor(bucket.serviceName, themeSignal.value),
          yCategory: bucket.severityCategory,
          bucket,
        })
      }
      return items
    }

    const namesWithMultipleNamespaces = new Set<string>()
    const seenNamespaceByName = new Map<string, string>()
    for (const bucket of data.overview.buckets) {
      const name = bucket.serviceName || 'Unnamed service'
      const prev = seenNamespaceByName.get(name)
      if (prev === undefined) {
        seenNamespaceByName.set(name, bucket.serviceNamespace)
      } else if (prev !== bucket.serviceNamespace) {
        namesWithMultipleNamespaces.add(name)
      }
    }
    const items: MetricsBubbleDatum[] = []
    for (const bucket of data.overview.buckets) {
      if (bucket.datapointCount <= 0) continue
      const baseName = bucket.serviceName || 'Unnamed service'
      const label =
        bucket.serviceNamespace && namesWithMultipleNamespaces.has(baseName)
          ? `${baseName} (${bucket.serviceNamespace})`
          : baseName
      items.push({
        kind: 'metrics',
        id: `${bucket.serviceIdentity}:${bucket.bucketStart}`,
        groupKey: bucket.serviceIdentity,
        groupLabel: label,
        timeMs: nsStringToMs(bucket.bucketStart),
        count: bucket.datapointCount,
        errorCount: 0,
        color: traceServiceColor(
          namesWithMultipleNamespaces.has(baseName)
            ? bucket.serviceIdentity
            : bucket.serviceName,
          themeSignal.value
        ),
        bucket,
      })
    }
    return items
  })

  const legendGroups = $derived.by((): OverviewLegendGroup[] => {
    const grouped = new Map<string, OverviewLegendGroup>()
    for (const item of overviewItems) {
      const existing = grouped.get(item.groupKey)
      if (existing) {
        existing.count += item.count
      } else {
        grouped.set(item.groupKey, {
          key: item.groupKey,
          label: item.groupLabel,
          color: item.color,
          count: item.count,
          colorIdentity:
            item.kind === 'logs'
              ? serviceColorIdentity(item.bucket.serviceName)
              : undefined,
        })
      }
    }
    return [...grouped.values()].sort(
      (a, b) => b.count - a.count || a.label.localeCompare(b.label)
    )
  })

  const startMs = $derived(
    data.overview.startTime ? nsStringToMs(data.overview.startTime) : null
  )
  const endMs = $derived(
    data.overview.endTime ? nsStringToMs(data.overview.endTime) : null
  )
  const yMinMs = $derived(
    data.signal === 'traces' &&
      data.overview.yMinNs !== null &&
      data.overview.yMinNs !== undefined
      ? nsStringToFloatMs(data.overview.yMinNs)
      : 0
  )
  const yMaxMs = $derived(
    data.signal === 'traces' &&
      data.overview.yMaxNs !== null &&
      data.overview.yMaxNs !== undefined
      ? nsStringToFloatMs(data.overview.yMaxNs)
      : 1
  )

  const chartMode = $derived(
    data.signal === 'traces'
      ? 'continuous'
      : data.signal === 'logs'
        ? 'categorical'
        : 'beeswarm'
  )

  const chartHeight = $derived(
    data.signal === 'logs' ? 210 : data.signal === 'traces' ? 180 : undefined
  )

  const chartAriaLabel = $derived(
    data.signal === 'home'
      ? 'Home telemetry overview'
      : data.signal === 'traces'
        ? 'Traces duration overview'
        : data.signal === 'logs'
          ? 'Logs severity overview'
          : 'Metrics activity over time'
  )

  const chartEmptyMessage = $derived(
    data.signal === 'home'
      ? 'No telemetry in this time range.'
      : data.signal === 'traces'
        ? 'No traces in this time range.'
        : data.signal === 'logs'
          ? 'No logs in this time range.'
          : 'No metrics in this time range.'
  )

  const contextKey = $derived(
    `overview:${blockId}:${data.signal}:${data.serviceName ?? ''}:${data.overview.startTime ?? ''}:${data.overview.endTime ?? ''}`
  )
  const isAttached = $derived(attachedKeys.has(contextKey))

  function hasNamespaceSuffix(datum: SignalBubbleDatum): boolean {
    const ns = datum.bucket.serviceNamespace
    return Boolean(ns && datum.groupLabel.endsWith(` (${ns})`))
  }

  function formatBubbleLabel(datum: SignalBubbleDatum): string {
    const formatted = formatDateTimeMs(datum.timeMs, activeTimezone)
    if (datum.kind === 'traces') {
      const bucket = datum.bucket
      const parts = [
        bucket.serviceName || 'Unnamed service',
        `at ${formatted.dateTime} ${formatted.timezone}`,
        `${bucket.traceCount.toLocaleString()} ${bucket.traceCount === 1 ? 'trace' : 'traces'}`,
      ]
      if (bucket.errorCount > 0) {
        parts.push(
          `${bucket.errorCount.toLocaleString()} ${bucket.errorCount === 1 ? 'error trace' : 'error traces'}`
        )
      }
      if (bucket.medianDurationNs !== null) {
        parts.push(`median ${formatDuration(BigInt(bucket.medianDurationNs))}`)
      }
      if (bucket.maxDurationNs !== null) {
        parts.push(`max ${formatDuration(BigInt(bucket.maxDurationNs))}`)
      }
      return parts.join(', ')
    }
    if (datum.kind === 'logs') {
      const bucket = datum.bucket
      const service = bucket.serviceNamespace
        ? `${bucket.serviceName || 'Unnamed service'} (${bucket.serviceNamespace})`
        : bucket.serviceName || 'Unnamed service'
      const errText =
        bucket.errorCount > 0
          ? `, ${bucket.errorCount.toLocaleString()} ${bucket.errorCount === 1 ? 'error' : 'errors'}`
          : ''
      return `${service}, ${bucket.severityCategory} at ${formatted.dateTime} ${formatted.timezone}: ${bucket.logCount.toLocaleString()} ${bucket.logCount === 1 ? 'log' : 'logs'}${errText}`
    }
    if (datum.kind === 'metrics') {
      const bucket = datum.bucket
      const service =
        bucket.serviceNamespace && !hasNamespaceSuffix(datum)
          ? `${datum.groupLabel} · ${bucket.serviceNamespace}`
          : datum.groupLabel
      const metricWord = bucket.metricCount === 1 ? 'metric' : 'metrics'
      const pointWord = bucket.datapointCount === 1 ? 'datapoint' : 'datapoints'
      return `${service} at ${formatted.dateTime} ${formatted.timezone}: ${bucket.metricCount.toLocaleString()} ${metricWord}, ${bucket.datapointCount.toLocaleString()} ${pointWord}`
    }
    const errText =
      datum.errorCount > 0
        ? `, ${datum.errorCount.toLocaleString()} errors`
        : ''
    return `${datum.groupLabel} at ${formatted.dateTime} ${formatted.timezone}: ${datum.count.toLocaleString()}${errText}`
  }

  function handleToggleAttach() {
    const label = data.serviceName
      ? `${headerTitle} (${data.serviceName})`
      : headerTitle
    const lines = [
      `${headerTitle} (${data.signal})`,
      `Buckets: ${data.bucketCount}`,
    ]
    if (data.serviceName) {
      lines.push(`Service: ${data.serviceName}`)
    }
    if (startMs !== null && endMs !== null) {
      const startText = formatDateTimeMs(startMs, activeTimezone)
      const endText = formatDateTimeMs(endMs, activeTimezone)
      lines.push(
        `Window: ${startText.dateTime} ${startText.timezone} to ${endText.dateTime} ${endText.timezone}`
      )
    }
    for (const group of legendGroups) {
      lines.push(`${group.label}: ${group.count.toLocaleString()}`)
    }
    onToggleAttachContext(contextKey, label, lines.join('\n'))
  }

  const selectedBubbleDatum = $derived.by((): SignalBubbleDatum | null => {
    const current = selection
    if (current?.kind !== 'bubble') return null
    const match = overviewItems.find(item => item.id === current.id) ?? null
    if (!match || hiddenGroupKeys.has(match.groupKey)) return null
    return match
  })

  const rangeSummary = $derived.by(() => {
    if (selection?.kind !== 'range') return null
    return summarizeOverviewRange(
      overviewItems,
      hiddenGroupKeys,
      selection.startMs,
      selection.endMs,
      data.overview.bucketWidthNs
    )
  })

  const selectedContextItem = $derived.by(() => {
    if (!selection) return null
    if (selection.kind === 'bubble') {
      if (!selectedBubbleDatum) return null
      return buildOverviewBubbleContext({
        blockId,
        signal: data.signal,
        datum: selectedBubbleDatum,
        bucketWidthNs: data.overview.bucketWidthNs,
        timezone: activeTimezone,
      })
    }
    if (!rangeSummary) return null
    return buildOverviewRangeContext({
      blockId,
      headerTitle,
      signal: data.signal,
      scopedServiceName: data.serviceName || undefined,
      hiddenGroupKeys,
      rangeSummary,
      timezone: activeTimezone,
    })
  })

  const isSelectionAttached = $derived(
    selectedContextItem !== null && attachedKeys.has(selectedContextItem.key)
  )

  function handleToggleAttachSelection() {
    if (!selectedContextItem) return
    onToggleAttachContext(
      selectedContextItem.key,
      selectedContextItem.label,
      selectedContextItem.text
    )
  }
</script>

{#snippet detailBubbleIcon()}
  {#if data.signal === 'traces'}
    <HugeiconsIcon
      icon={BarChartHorizontalIcon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {:else if data.signal === 'logs'}
    <LogIcon class="size-4 shrink-0 text-subtle" aria-hidden="true" />
  {:else if data.signal === 'metrics'}
    <HugeiconsIcon
      icon={ChartHistogramIcon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {:else}
    <HugeiconsIcon
      icon={ChartLineData02Icon}
      size={16}
      class="shrink-0 text-subtle"
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {/if}
{/snippet}

<div class="mcp-overview-block">
  <PaneHeader
    bare
    mode="title"
    title={headerTitle}
    subtitleService={data.serviceName || undefined}
    ariaLabel={headerTitle}
  >
    {#snippet metaRight()}
      {#if canAttachContext}
        <div
          class="header-icon-controls"
          role="group"
          aria-label="Overview actions"
        >
          <button
            type="button"
            class="header-icon-button mcp-attach-btn tooltip tooltip-left"
            class:mcp-attach-btn--active={isAttached}
            aria-pressed={isAttached}
            aria-label={isAttached
              ? 'Remove overview from chat'
              : 'Add overview to chat'}
            data-tip={isAttached ? 'Remove from chat' : 'Add to chat'}
            onclick={handleToggleAttach}
          >
            <HugeiconsIcon
              icon={BubbleChatAddIcon}
              altIcon={BubbleChatDoneIcon}
              showAlt={isAttached}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </button>
        </div>
      {/if}
    {/snippet}
  </PaneHeader>

  <OverviewBubbleChart
    bare
    items={overviewItems}
    mode={chartMode}
    categories={data.signal === 'logs' ? LOG_SEVERITY_CATEGORIES : undefined}
    height={chartHeight}
    {legendGroups}
    {startMs}
    {endMs}
    yMin={data.signal === 'traces' ? yMinMs : undefined}
    yMax={data.signal === 'traces' ? yMaxMs : undefined}
    formatYTick={data.signal === 'traces' ? formatDurationTickMs : undefined}
    ariaLabel={chartAriaLabel}
    emptyMessage={chartEmptyMessage}
    bubbleLabel={formatBubbleLabel}
    onBubbleClick={handleBubbleClick}
    onZoomRange={handleZoomRange}
    bind:hiddenGroupKeys
    bind:hoveredGroupKey
  >
    {#snippet tooltip(datum)}
      {@const formatted = formatDateTimeMs(datum.timeMs, activeTimezone)}
      {@const bucket = datum.bucket}
      <div class="mcp-overview-tooltip__header">
        <span
          class="mcp-overview-tooltip__dot"
          style:background-color={datum.color}
          aria-hidden="true"
        ></span>
        <span class="min-w-0 truncate">
          {datum.kind === 'metrics'
            ? datum.groupLabel
            : bucket.serviceName ||
              'Unnamed service'}{#if bucket.serviceNamespace && !hasNamespaceSuffix(datum)}<span
              class="text-subtle"
            >
              · {bucket.serviceNamespace}
            </span>{/if}
        </span>
      </div>
      {#if datum.kind === 'home'}
        <div class="text-xs text-subtle tabular-nums">
          {formatted.dateTime}
          {formatted.timezone}
        </div>
        <div class="text-xs text-base-content tabular-nums">
          {datum.bucket.traceCount.toLocaleString()}
          {datum.bucket.traceCount === 1 ? 'trace' : 'traces'} · {datum.bucket.metricDatapointCount.toLocaleString()}
          {datum.bucket.metricDatapointCount === 1 ? 'metric pt' : 'metric pts'} ·
          {datum.bucket.logCount.toLocaleString()}
          {datum.bucket.logCount === 1 ? 'log' : 'logs'}
        </div>
        {#if datum.bucket.errorSpanCount > 0 || datum.bucket.errorLogCount > 0}
          <div class="text-xs text-error tabular-nums">
            {#if datum.bucket.errorSpanCount > 0}{datum.bucket.errorSpanCount.toLocaleString()}
              {datum.bucket.errorSpanCount === 1
                ? 'error span'
                : 'error spans'}{/if}{#if datum.bucket.errorSpanCount > 0 && datum.bucket.errorLogCount > 0}{' · '}{/if}{#if datum.bucket.errorLogCount > 0}{datum.bucket.errorLogCount.toLocaleString()}
              {datum.bucket.errorLogCount === 1
                ? 'error log'
                : 'error logs'}{/if}
          </div>
        {/if}
      {:else if datum.kind === 'traces'}
        <div class="text-xs text-subtle tabular-nums">
          {formatted.dateTime}
          {formatted.timezone}
        </div>
        <div class="text-xs text-base-content tabular-nums">
          {datum.bucket.traceCount.toLocaleString()}
          {datum.bucket.traceCount === 1
            ? 'trace'
            : 'traces'}{#if datum.bucket.errorCount > 0}<span
              class="text-error"
            >
              {' '}· {datum.bucket.errorCount.toLocaleString()}
              {datum.bucket.errorCount === 1 ? 'error trace' : 'error traces'}
            </span>{/if}
        </div>
        {#if datum.bucket.medianDurationNs !== null || datum.bucket.maxDurationNs !== null}
          <div class="text-xs text-subtle tabular-nums">
            {#if datum.bucket.medianDurationNs !== null}median {formatDuration(
                BigInt(datum.bucket.medianDurationNs)
              )}{/if}{#if datum.bucket.medianDurationNs !== null && datum.bucket.maxDurationNs !== null}{' · '}{/if}{#if datum.bucket.maxDurationNs !== null}max
              {formatDuration(BigInt(datum.bucket.maxDurationNs))}{/if}
          </div>
        {/if}
      {:else if datum.kind === 'logs'}
        <div class="text-xs text-subtle tabular-nums">
          {datum.bucket.severityCategory} · {formatted.dateTime}
          {formatted.timezone}
        </div>
        <div class="text-xs text-base-content tabular-nums">
          {datum.bucket.logCount.toLocaleString()}
          {datum.bucket.logCount === 1 ? 'log' : 'logs'}
        </div>
        {#if datum.bucket.errorCount > 0}
          <div class="text-xs text-error tabular-nums">
            {datum.bucket.errorCount.toLocaleString()}
            {datum.bucket.errorCount === 1 ? 'error' : 'errors'}
          </div>
        {/if}
      {:else}
        <div class="text-xs text-subtle tabular-nums">
          {formatted.dateTime}
          {formatted.timezone}
        </div>
        <div class="text-xs text-base-content tabular-nums">
          {datum.bucket.metricCount.toLocaleString()}
          {datum.bucket.metricCount === 1 ? 'metric' : 'metrics'} · {datum.bucket.datapointCount.toLocaleString()}
          {datum.bucket.datapointCount === 1 ? 'datapoint' : 'datapoints'}
        </div>
      {/if}
    {/snippet}
  </OverviewBubbleChart>

  {#if selection && selectedContextItem}
    <section
      class="mcp-overview-detail"
      aria-label={selection.kind === 'bubble'
        ? 'Selected bucket details'
        : 'Selected time window details'}
    >
      <DetailBubble
        bare
        label={selection.kind === 'bubble' ? 'Bucket' : 'Time window'}
        icon={detailBubbleIcon}
      >
        {#snippet labelSuffix()}
          <span class="text-subtle"> · {data.signal}</span>
        {/snippet}
        {#snippet action()}
          <div
            class="header-icon-controls"
            role="group"
            aria-label="Selection actions"
          >
            {#if canAttachContext}
              <button
                type="button"
                class="header-icon-button mcp-attach-btn tooltip tooltip-left"
                class:mcp-attach-btn--active={isSelectionAttached}
                aria-pressed={isSelectionAttached}
                aria-label={isSelectionAttached
                  ? 'Remove selection from chat'
                  : 'Add selection to chat'}
                data-tip={isSelectionAttached
                  ? 'Remove from chat'
                  : 'Add to chat'}
                onclick={handleToggleAttachSelection}
              >
                <HugeiconsIcon
                  icon={BubbleChatAddIcon}
                  altIcon={BubbleChatDoneIcon}
                  showAlt={isSelectionAttached}
                  size={16}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              </button>
            {/if}
            <button
              type="button"
              class="header-icon-button tooltip tooltip-left"
              aria-label="Close selection details"
              data-tip="Close selection details"
              onclick={() => (selection = null)}
            >
              <HugeiconsIcon
                icon={Cancel01Icon}
                size={16}
                strokeWidth={1.5}
                aria-hidden="true"
              />
            </button>
          </div>
        {/snippet}

        <div class="mcp-overview-detail__body">
          {#if selection.kind === 'bubble' && selectedBubbleDatum}
            {@const datum = selectedBubbleDatum}
            {@const bucket = datum.bucket}
            {@const win = bucketTimeWindow(
              bucket.bucketStart,
              data.overview.bucketWidthNs
            )}
            <div class="mcp-overview-detail__header">
              <div class="mcp-overview-detail__identity">
                <span
                  class="mcp-overview-tooltip__dot"
                  style:background-color={datum.color}
                  aria-hidden="true"
                ></span>
                <span class="text-card-title font-normal text-base-content">
                  {bucket.serviceName || 'Unnamed service'}
                </span>
                {#if bucket.serviceNamespace}
                  <span class="text-sm text-subtle">
                    · {bucket.serviceNamespace}
                  </span>
                {/if}
                {#if datum.kind === 'logs'}
                  <span class="badge-count text-subtle">
                    [{datum.bucket.severityCategory}]
                  </span>
                {/if}
              </div>
              <span class="text-xs text-subtle tabular-nums">
                {formatWindowLabel(win.startMs, win.endMs, activeTimezone)}
              </span>
            </div>

            <div class="mcp-overview-detail__counts">
              {#if datum.kind === 'home'}
                <span>
                  <span class="text-base-content">
                    {datum.bucket.traceCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.traceCount, 'trace')}
                  </span>
                </span>
                <span>
                  <span class="text-base-content">
                    {datum.bucket.metricDatapointCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(
                      datum.bucket.metricDatapointCount,
                      'metric pt'
                    )}
                  </span>
                </span>
                <span>
                  <span class="text-base-content">
                    {datum.bucket.logCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.logCount, 'log')}
                  </span>
                </span>
                {#if datum.bucket.errorSpanCount > 0}
                  <span class="text-error">
                    {datum.bucket.errorSpanCount.toLocaleString()}
                    {pluralize(datum.bucket.errorSpanCount, 'error span')}
                  </span>
                {/if}
                {#if datum.bucket.errorLogCount > 0}
                  <span class="text-error">
                    {datum.bucket.errorLogCount.toLocaleString()}
                    {pluralize(datum.bucket.errorLogCount, 'error log')}
                  </span>
                {/if}
              {:else if datum.kind === 'traces'}
                <span>
                  <span class="text-base-content">
                    {datum.bucket.traceCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.traceCount, 'trace')}
                  </span>
                </span>
                {#if datum.bucket.errorCount > 0}
                  <span class="text-error">
                    {datum.bucket.errorCount.toLocaleString()}
                    {pluralize(datum.bucket.errorCount, 'error trace')}
                  </span>
                {/if}
                {#if datum.bucket.medianDurationNs !== null}
                  <span>
                    <span class="text-subtle">median </span>
                    <span class="text-base-content">
                      {formatDuration(BigInt(datum.bucket.medianDurationNs))}
                    </span>
                  </span>
                {/if}
                {#if datum.bucket.maxDurationNs !== null}
                  <span>
                    <span class="text-subtle">max </span>
                    <span class="text-base-content">
                      {formatDuration(BigInt(datum.bucket.maxDurationNs))}
                    </span>
                  </span>
                {/if}
              {:else if datum.kind === 'logs'}
                <span>
                  <span class="text-base-content">
                    {datum.bucket.logCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.logCount, 'log')}
                  </span>
                </span>
                {#if datum.bucket.errorCount > 0}
                  <span class="text-error">
                    {datum.bucket.errorCount.toLocaleString()}
                    {pluralize(datum.bucket.errorCount, 'error')}
                  </span>
                {/if}
              {:else}
                <span>
                  <span class="text-base-content">
                    {datum.bucket.metricCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.metricCount, 'metric')}
                  </span>
                </span>
                <span>
                  <span class="text-base-content">
                    {datum.bucket.datapointCount.toLocaleString()}
                  </span>
                  <span class="text-subtle">
                    {' '}{pluralize(datum.bucket.datapointCount, 'datapoint')}
                  </span>
                </span>
              {/if}
            </div>
          {:else if rangeSummary}
            <div class="mcp-overview-detail__header">
              <span class="text-sm text-base-content tabular-nums">
                {formatWindowLabel(
                  rangeSummary.startMs,
                  rangeSummary.endMs,
                  activeTimezone
                )}
              </span>
              <span class="badge-count text-subtle tabular-nums">
                [{rangeSummary.bucketCount}
                {pluralize(rangeSummary.bucketCount, 'bucket')}]
              </span>
            </div>

            {#if data.signal === 'logs' && rangeSummary.severities.length > 0}
              <div class="mcp-overview-detail__severities">
                <span class="text-xs text-subtle">Severities</span>
                {#each rangeSummary.severities as severity (severity)}
                  <span class="badge-count text-xs text-base-content">
                    [{severity}]
                  </span>
                {/each}
              </div>
            {/if}

            {#if rangeSummary.services.length > 0}
              <div
                class="mcp-overview-detail__services"
                role="list"
                aria-label="Matched services"
              >
                {#each rangeSummary.services as svc (svc.key)}
                  <span class="mcp-overview-detail__service" role="listitem">
                    <span
                      class="mcp-overview-tooltip__dot"
                      style:background-color={svc.color}
                      aria-hidden="true"
                    ></span>
                    <span class="text-base-content">{svc.label}</span>
                    <span class="badge-count text-subtle tabular-nums">
                      [{svc.count.toLocaleString()}]
                    </span>
                    {#if svc.errorCount > 0}
                      <span class="text-xs text-error tabular-nums">
                        {svc.errorCount.toLocaleString()}
                        {svc.errorCount === 1 ? 'error' : 'errors'}
                      </span>
                    {/if}
                  </span>
                {/each}
              </div>
            {:else}
              <p class="m-0 text-xs text-subtle">
                No visible buckets fall inside this time window.
              </p>
            {/if}
          {/if}
        </div>
      </DetailBubble>
    </section>
  {/if}
</div>

<style lang="postcss">
  @reference "../app.css";

  .mcp-overview-block {
    @apply flex flex-col gap-2 bg-transparent;
  }

  .mcp-overview-tooltip__header {
    @apply flex items-center gap-1.5;
    margin-bottom: 0.2rem;
  }

  .mcp-overview-tooltip__dot {
    @apply size-2 shrink-0 rounded-full;
  }

  .mcp-attach-btn--active {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }

  .mcp-overview-detail {
    @apply mt-1 flex flex-col gap-2;
  }

  .mcp-overview-detail :global(.detail-bubble__disclosure) {
    overflow: visible;
  }

  .mcp-overview-detail__body {
    @apply flex flex-col gap-1.5 py-2.5 text-sm font-normal;
    padding-inline: var(--pane-inline-inset);
  }

  .mcp-overview-detail__header {
    @apply flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-1;
  }

  .mcp-overview-detail__identity {
    @apply flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5;
  }

  .mcp-overview-detail__counts {
    @apply flex flex-wrap items-baseline gap-x-4 gap-y-1 text-sm tabular-nums;
  }

  .mcp-overview-detail__severities {
    @apply flex flex-wrap items-center gap-x-2 gap-y-1;
  }

  .mcp-overview-detail__services {
    @apply flex flex-wrap items-center gap-x-3 gap-y-1.5 text-sm;
  }

  .mcp-overview-detail__service {
    @apply inline-flex min-w-0 items-center gap-1.5 rounded-full bg-transparent px-0 py-0.5 text-xs;
  }
</style>
