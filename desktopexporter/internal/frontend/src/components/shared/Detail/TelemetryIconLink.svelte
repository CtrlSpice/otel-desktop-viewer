<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { BarChartHorizontalIcon } from '@hugeicons/core-free-icons'
  import { LogIcon } from '@/icons'
  import { createRead } from '@/services/reads'
  import {
    isPlainLeftClick,
    itemHref,
    navigate,
    navigateToItem,
    SPAN_PARAM,
  } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import {
    correlatedLogsHref,
    resolveTelemetryInfo,
    telemetryCacheKey,
    type TelemetryCheckResult,
  } from './telemetry-links'
  import { floatingTooltip } from '@/components/shared/utils/floating-tooltip'

  type Props = {
    traceId: string
    spanId?: string | null
    variant: 'icon' | 'named'
    showLogs?: boolean
    resolvedInfo?: TelemetryCheckResult | null
  }

  type TelemetryChecked = TelemetryCheckResult & {
    readonly key: string
  }

  let {
    traceId,
    spanId = null,
    variant,
    showLogs = true,
    resolvedInfo,
  }: Props = $props()

  const normalizedTraceId = $derived(traceId.trim())
  const normalizedSpanId = $derived(spanId?.trim() || null)
  const refKey = $derived(
    telemetryCacheKey(normalizedTraceId, normalizedSpanId)
  )
  let checked = $state<TelemetryChecked | null>(null)
  const reference = createRead<TelemetryCheckResult>()
  const currentCheck = $derived(
    resolvedInfo ??
      (!reference.pending && checked?.key === refKey ? checked : null)
  )
  const patch = $derived(
    normalizedSpanId ? { [SPAN_PARAM]: normalizedSpanId } : undefined
  )
  const traceOnlyHref = $derived(
    normalizedTraceId ? itemHref('traces', normalizedTraceId) : undefined
  )
  const spanOrTraceHref = $derived(
    normalizedTraceId ? itemHref('traces', normalizedTraceId, patch) : undefined
  )

  const resolvedSpanName = $derived(
    currentCheck?.spanTiming
      ? currentCheck.spanTiming.name.trim() || 'Unnamed span'
      : null
  )
  const resolvedTraceName = $derived(
    currentCheck?.traceSummary
      ? (currentCheck.traceSummary.hasRootSpan &&
          currentCheck.traceSummary.rootSpan?.name?.trim()) ||
          'Open trace'
      : 'Open trace'
  )
  const resolvedName = $derived(
    resolvedSpanName ??
      (currentCheck?.traceSummary
        ? resolvedTraceName
        : normalizedSpanId
          ? 'Open span'
          : 'Open trace')
  )
  const baseAriaLabel = $derived(
    normalizedSpanId
      ? `Open span ${normalizedSpanId} in trace ${normalizedTraceId}`
      : `Open trace ${normalizedTraceId}`
  )
  const linkAriaLabel = $derived(
    variant === 'named' && !baseAriaLabel.includes(resolvedName)
      ? `${resolvedName}: ${baseAriaLabel}`
      : baseAriaLabel
  )
  const traceOnlyAriaLabel = $derived(`Open trace ${normalizedTraceId}`)
  const spanMissingNamedAriaLabel = $derived(
    traceOnlyAriaLabel.includes(resolvedTraceName)
      ? traceOnlyAriaLabel
      : `${resolvedTraceName}: ${traceOnlyAriaLabel}`
  )
  const linkTooltip = $derived(
    normalizedSpanId
      ? currentCheck?.spanTiming
        ? `Open span · ${resolvedName}`
        : 'Open span in trace'
      : currentCheck?.traceSummary
        ? `Open trace · ${resolvedName}`
        : 'Open trace'
  )

  const hasCorrelatedLogs = $derived(
    showLogs &&
      Boolean(normalizedTraceId) &&
      currentCheck !== null &&
      currentCheck.logCount > 0
  )
  const logsHref = $derived(
    hasCorrelatedLogs && currentCheck
      ? correlatedLogsHref(
          normalizedTraceId,
          normalizedSpanId,
          currentCheck.firstLogRef
        )
      : undefined
  )
  const logsAriaLabel = $derived.by(() => {
    const count = currentCheck?.logCount ?? 0
    const scope = normalizedSpanId ? 'span' : 'trace'
    const noun = count === 1 ? 'log' : 'logs'
    return `Open ${count} ${scope} ${noun} for trace ${normalizedTraceId}`
  })
  const logsTooltip = $derived.by(() => {
    const count = currentCheck?.logCount ?? 0
    const scope = normalizedSpanId ? 'span' : 'trace'
    const noun = count === 1 ? 'log' : 'logs'
    return `Open ${count} ${scope} ${noun}`
  })
  const logIconSize = $derived(variant === 'icon' ? 14 : 13)

  $effect(() => {
    const preResolved = resolvedInfo
    const id = normalizedTraceId
    const linkedSpanId = normalizedSpanId
    const key = refKey
    const includeLogs = showLogs
    checked = null
    if (preResolved) {
      reference.cancel()
      return
    }
    if (!id) {
      reference.cancel()
      return
    }
    void reference.load(
      signal => resolveTelemetryInfo(id, linkedSpanId, signal, includeLogs),
      result => {
        checked = { key, ...result }
      }
    )
    return () => reference.cancel()
  })

  function openTrace(
    event: MouseEvent,
    selectSpan = Boolean(normalizedSpanId)
  ) {
    if (!normalizedTraceId || !isPlainLeftClick(event)) return
    event.preventDefault()
    event.stopPropagation()
    detailPanel.reveal()
    navigateToItem(
      'traces',
      normalizedTraceId,
      'push',
      selectSpan ? patch : undefined
    )
  }

  function openLogs(event: MouseEvent) {
    if (!logsHref || !isPlainLeftClick(event)) return
    event.preventDefault()
    event.stopPropagation()
    detailPanel.reveal()
    navigate(logsHref, 'push')
  }
</script>

{#if normalizedTraceId}
  <span class="step-telemetry-links">
    {#if currentCheck?.traceMissing}
      {#if variant === 'icon'}
        <span
          class="step-trace-link step-trace-link--icon step-trace-link--unavailable"
          role="img"
          aria-label="Trace unavailable"
          use:floatingTooltip={'Trace unavailable'}
        >
          <HugeiconsIcon
            icon={BarChartHorizontalIcon}
            size={14}
            strokeWidth={1.5}
            aria-hidden="true"
          />
          <span class="sr-only">(unavailable)</span>
        </span>
      {:else}
        <span
          class="step-trace-link step-trace-link--named step-trace-link--unavailable"
          use:floatingTooltip={'Trace unavailable'}
        >
          <HugeiconsIcon
            icon={BarChartHorizontalIcon}
            size={13}
            strokeWidth={1.5}
            class="shrink-0"
            aria-hidden="true"
          />
          <span>Trace unavailable</span>
          <span class="sr-only">(unavailable)</span>
        </span>
      {/if}
    {:else if currentCheck?.spanMissing}
      {#if variant === 'icon'}
        <a
          class="step-trace-link step-trace-link--icon"
          href={traceOnlyHref}
          aria-label={`Open trace ${normalizedTraceId} (span unavailable)`}
          use:floatingTooltip={`Open trace · ${resolvedTraceName} (span unavailable)`}
          onclick={event => openTrace(event, false)}
        >
          <HugeiconsIcon
            icon={BarChartHorizontalIcon}
            size={14}
            strokeWidth={1.5}
            aria-hidden="true"
          />
          <span class="sr-only">(unavailable)</span>
        </a>
      {:else}
        <span
          class="inline-flex max-w-full min-w-0 items-center gap-1.5 text-xs"
        >
          <a
            class="step-trace-link step-trace-link--named"
            href={traceOnlyHref}
            aria-label={spanMissingNamedAriaLabel}
            use:floatingTooltip={`Open trace · ${resolvedTraceName}`}
            onclick={event => openTrace(event, false)}
          >
            <HugeiconsIcon
              icon={BarChartHorizontalIcon}
              size={13}
              strokeWidth={1.5}
              class="shrink-0"
              aria-hidden="true"
            />
            <span class="min-w-0 truncate">{resolvedTraceName}</span>
          </a>
          <span class="shrink-0 text-muted">(span unavailable)</span>
        </span>
      {/if}
    {:else if variant === 'icon'}
      <a
        class="step-trace-link step-trace-link--icon"
        href={spanOrTraceHref}
        aria-label={linkAriaLabel}
        use:floatingTooltip={linkTooltip}
        onclick={event => openTrace(event, Boolean(normalizedSpanId))}
      >
        <HugeiconsIcon
          icon={BarChartHorizontalIcon}
          size={14}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      </a>
    {:else}
      <a
        class="step-trace-link step-trace-link--named"
        href={spanOrTraceHref}
        aria-label={linkAriaLabel}
        use:floatingTooltip={linkTooltip}
        onclick={event => openTrace(event, Boolean(normalizedSpanId))}
      >
        <HugeiconsIcon
          icon={BarChartHorizontalIcon}
          size={13}
          strokeWidth={1.5}
          class="shrink-0"
          aria-hidden="true"
        />
        <span class="min-w-0 truncate">{resolvedName}</span>
      </a>
    {/if}

    {#if hasCorrelatedLogs && logsHref}
      <a
        class="step-trace-link step-trace-link--icon"
        href={logsHref}
        aria-label={logsAriaLabel}
        use:floatingTooltip={logsTooltip}
        onclick={openLogs}
      >
        <LogIcon
          width={logIconSize}
          height={logIconSize}
          class="shrink-0"
          aria-hidden="true"
        />
      </a>
    {/if}
  </span>
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  .step-telemetry-links {
    @apply inline-flex max-w-full min-w-0 shrink-0 items-center gap-0.5;
  }

  .step-trace-link {
    text-decoration: none;
  }

  .step-trace-link--icon {
    @apply inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-full;
    color: var(--color-subtle);
  }

  .step-trace-link--icon:hover,
  .step-trace-link--icon:focus-visible {
    background-color: var(--item-hover-bg);
    color: var(--color-primary);
  }

  .step-trace-link--icon.step-trace-link--unavailable {
    @apply pointer-events-auto cursor-default opacity-50;
    color: var(--color-muted);
  }

  .step-trace-link--icon.step-trace-link--unavailable:hover {
    background-color: transparent;
    color: var(--color-muted);
  }

  .step-trace-link--named {
    @apply inline-flex max-w-[16rem] min-w-0 cursor-pointer items-center gap-1.5 text-xs whitespace-nowrap;
    color: var(--color-primary);
  }

  .step-trace-link--named:hover,
  .step-trace-link--named:focus-visible {
    text-decoration: underline;
  }

  .step-trace-link--named.step-trace-link--unavailable {
    @apply cursor-default no-underline;
    color: var(--color-muted);
  }
</style>
