<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { BarChartHorizontalIcon } from '@hugeicons/core-free-icons'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { createRead } from '@/services/reads'
  import {
    isPlainLeftClick,
    itemHref,
    navigateToItem,
    SPAN_PARAM,
  } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import type { SpanTiming, TraceSummary } from '@/types/api-types'
  import { floatingTooltip } from './floating-tooltip'

  type Props = {
    traceID: string
    spanID?: string | null
    variant: 'icon' | 'named'
  }

  type StepTraceCheckResult = {
    readonly spanTiming: SpanTiming | null
    readonly traceSummary: TraceSummary | null
    readonly traceMissing: boolean
    readonly spanMissing: boolean
  }

  type StepTraceChecked = StepTraceCheckResult & {
    readonly key: string
  }

  let { traceID, spanID = null, variant }: Props = $props()

  const normalizedTraceID = $derived(traceID.trim())
  const normalizedSpanID = $derived(spanID?.trim() || null)
  const refKey = $derived(`${normalizedTraceID}\0${normalizedSpanID ?? ''}`)
  let checked = $state<StepTraceChecked | null>(null)
  const reference = createRead<StepTraceCheckResult>()
  const currentCheck = $derived(
    !reference.pending && checked?.key === refKey ? checked : null
  )
  const patch = $derived(
    normalizedSpanID ? { [SPAN_PARAM]: normalizedSpanID } : undefined
  )
  const traceOnlyHref = $derived(
    normalizedTraceID ? itemHref('traces', normalizedTraceID) : undefined
  )
  const spanOrTraceHref = $derived(
    normalizedTraceID ? itemHref('traces', normalizedTraceID, patch) : undefined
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
        : normalizedSpanID
          ? 'Open span'
          : 'Open trace')
  )
  const linkAriaLabel = $derived(
    normalizedSpanID
      ? `Open span ${normalizedSpanID} in trace ${normalizedTraceID}`
      : `Open trace ${normalizedTraceID}`
  )
  const linkTooltip = $derived(
    normalizedSpanID
      ? currentCheck?.spanTiming
        ? `Open span · ${resolvedName}`
        : 'Open span in trace'
      : currentCheck?.traceSummary
        ? `Open trace · ${resolvedName}`
        : 'Open trace'
  )

  $effect(() => {
    const id = normalizedTraceID
    const linkedSpanID = normalizedSpanID
    const key = refKey
    checked = null
    if (!id) {
      reference.cancel()
      return
    }
    void reference.load(
      async signal => {
        if (linkedSpanID) {
          const spans = await telemetryAPI.getSpanTimings(
            [{ traceID: id, spanID: linkedSpanID }],
            signal
          )
          signal.throwIfAborted()
          const matched =
            spans.find(s => s.traceID === id && s.spanID === linkedSpanID) ??
            spans[0] ??
            null
          if (matched) {
            return {
              spanTiming: matched,
              traceSummary: null,
              traceMissing: false,
              spanMissing: false,
            }
          }
          const traceSummary = await telemetryAPI.getTraceSummary(id, signal)
          signal.throwIfAborted()
          return {
            spanTiming: null,
            traceSummary,
            traceMissing: traceSummary === null,
            spanMissing: traceSummary !== null,
          }
        }
        const traceSummary = await telemetryAPI.getTraceSummary(id, signal)
        signal.throwIfAborted()
        return {
          spanTiming: null,
          traceSummary,
          traceMissing: traceSummary === null,
          spanMissing: false,
        }
      },
      result => {
        checked = { key, ...result }
      }
    )
    return () => reference.cancel()
  })

  function open(event: MouseEvent, selectSpan = Boolean(normalizedSpanID)) {
    if (!normalizedTraceID || !isPlainLeftClick(event)) return
    event.preventDefault()
    event.stopPropagation()
    detailPanel.reveal()
    navigateToItem(
      'traces',
      normalizedTraceID,
      'push',
      selectSpan ? patch : undefined
    )
  }
</script>

{#if currentCheck?.traceMissing && normalizedTraceID}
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
{:else if currentCheck?.spanMissing && normalizedTraceID}
  {#if variant === 'icon'}
    <a
      class="step-trace-link step-trace-link--icon"
      href={traceOnlyHref}
      aria-label={`Open trace ${normalizedTraceID} (span unavailable)`}
      use:floatingTooltip={`Open trace · ${resolvedTraceName} (span unavailable)`}
      onclick={event => open(event, false)}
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
    <span class="inline-flex max-w-full min-w-0 items-center gap-1.5 text-xs">
      <a
        class="step-trace-link step-trace-link--named"
        href={traceOnlyHref}
        aria-label={`Open trace ${normalizedTraceID}`}
        use:floatingTooltip={`Open trace · ${resolvedTraceName}`}
        onclick={event => open(event, false)}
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
{:else if normalizedTraceID}
  {#if variant === 'icon'}
    <a
      class="step-trace-link step-trace-link--icon"
      href={spanOrTraceHref}
      aria-label={linkAriaLabel}
      use:floatingTooltip={linkTooltip}
      onclick={event => open(event, Boolean(normalizedSpanID))}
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
      onclick={event => open(event, Boolean(normalizedSpanID))}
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
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .step-trace-link {
    text-decoration: none;
  }

  .step-trace-link--icon {
    @apply inline-flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-md;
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
