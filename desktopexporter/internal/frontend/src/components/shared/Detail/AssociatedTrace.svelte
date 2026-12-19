<script lang="ts">
  import type { SpanTiming, TraceSummary } from '@/types/api-types'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { BarChartHorizontalIcon } from '@hugeicons/core-free-icons'
  import DetailBubble from '@/components/shared/Detail/DetailBubble.svelte'
  import Identifier from '@/components/shared/Identifier.svelte'
  import LoadingStatus from '@/components/shared/LoadingStatus.svelte'
  import SignalBadges from '@/components/shared/Cards/SignalBadges.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import ServiceDot from '@/components/shared/Visuals/ServiceDot.svelte'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { createRead } from '@/services/reads'
  import {
    isPlainLeftClick,
    itemHref,
    navigateToItem,
    SPAN_PARAM,
  } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'
  import { formatDurationParts, traceSummaryDurationNs } from '@/utils/time'

  let {
    traceId: requestedTraceId,
    spanId: requestedSpanId,
  }: { traceId: string; spanId: string | null } = $props()
  let displayed = $state<{ traceId: string; spanId: string | null }>()
  const traceId = $derived(displayed?.traceId ?? requestedTraceId)
  const spanId = $derived(displayed ? displayed.spanId : requestedSpanId)
  let trace = $state<TraceSummary | null>(null)
  let span = $state<SpanTiming | null>(null)
  const reference = createRead<{
    span: SpanTiming | null
    trace: TraceSummary | null
    spanMissing: boolean
    traceMissing: boolean
  }>()
  const loading = $derived(reference.pending)
  const error = $derived(reference.error ?? '')
  let retry = $state(0)
  let spanMissing = $state(false)
  let traceMissing = $state(false)
  let patch = $derived(spanId ? { [SPAN_PARAM]: spanId } : undefined)
  const activeSpanId = $derived(spanId ?? span?.spanId ?? null)
  const start = $derived(span?.startTime ?? trace?.startTime)
  const spanTitle = $derived(span ? span.name.trim() || 'Unnamed span' : '')
  const traceTitle = $derived(
    trace?.hasRootSpan && trace.rootSpan?.name ? trace.rootSpan.name : ''
  )
  const serviceName = $derived(
    span ? span.serviceName : trace?.rootSpan?.serviceName
  )
  const duration = $derived(
    span
      ? span.endTime >= span.startTime
        ? span.endTime - span.startTime
        : undefined
      : trace
        ? traceSummaryDurationNs(trace)
        : undefined
  )
  const durationParts = $derived(
    duration === undefined ? null : formatDurationParts(duration)
  )
  const linkSelectsSpan = $derived(
    Boolean(span ? activeSpanId : !trace && spanId)
  )
  const linkHref = $derived(
    itemHref('traces', traceId, linkSelectsSpan ? patch : undefined)
  )
  const linkLabel = $derived(
    linkSelectsSpan && activeSpanId
      ? `Open span ${activeSpanId} in trace ${traceId}`
      : `Open trace ${traceId}`
  )

  $effect(() => {
    void retry
    const id = requestedTraceId
    const linkedSpanId = requestedSpanId
    void reference.load(
      async signal => {
        let nextSpan: SpanTiming | null = null
        let nextTrace: TraceSummary | null = null
        let nextSpanMissing = false
        let nextTraceMissing = false
        if (linkedSpanId) {
          try {
            const spans = await telemetryAPI.getSpanTimings(
              [{ traceId: id, spanId: linkedSpanId }],
              signal
            )
            signal.throwIfAborted()
            nextSpan = spans[0] ?? null
            nextSpanMissing = !nextSpan
          } catch {
            throw new Error('Unable to load the associated span.')
          }
        }
        if (!nextSpan) {
          const result = await telemetryAPI
            .getTraceSummary(id, signal)
            .catch(() => {
              throw new Error('Unable to load the associated trace.')
            })
          nextTrace = result
          nextTraceMissing = result === null
        }
        return {
          span: nextSpan,
          trace: nextTrace,
          spanMissing: nextSpanMissing,
          traceMissing: nextTraceMissing,
        }
      },
      result => {
        span = result.span
        trace = result.trace
        spanMissing = result.spanMissing
        traceMissing = result.traceMissing
        displayed = { traceId: id, spanId: linkedSpanId }
      }
    )
    return () => reference.cancel()
  })

  function openTrace(event: MouseEvent, selectSpan = Boolean(spanId)) {
    if (!isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem('traces', traceId, 'push', selectSpan ? patch : undefined)
  }
</script>

{#snippet traceIcon(muted = false)}
  <span
    class="signal-row__gutter"
    class:signal-row__gutter--muted={muted}
    aria-hidden="true"
  >
    <HugeiconsIcon icon={BarChartHorizontalIcon} size={16} strokeWidth={1.5} />
  </span>
{/snippet}

{#snippet startDate()}
  {#if start !== undefined}
    <SignalDate label="Start" timestamp={start} />
  {/if}
{/snippet}

{#snippet durationAndKind(kind: 'span' | 'trace')}
  <span class="trace-context__subrow-right">
    {#if durationParts}
      <span class="trace-context__duration">
        <span class="text-subtle">Duration:</span>{' '}
        <span class="text-base-content">{durationParts.value}</span>{' '}
        <span class="text-base-content">{durationParts.unit}</span>
      </span>
      <span class="text-subtle" aria-hidden="true">·</span>
    {/if}
    <span class="shrink-0 text-secondary">{kind}</span>
  </span>
{/snippet}

{#snippet idPair(
  label: string,
  field: 'traceId' | 'spanId',
  value: string,
  tone: 'base' | 'subtle' | 'muted' = 'base',
  suffix?: string
)}
  <span class="trace-context__id-pair" class:text-muted={tone === 'muted'}>
    <span class={tone === 'base' ? 'text-subtle' : 'text-muted'}>
      {label}
    </span>{' '}
    <span
      class="min-w-0 rounded {tone === 'base'
        ? 'trace-context__id-value'
        : tone === 'subtle'
          ? 'trace-context__id-value--subtle'
          : 'trace-context__id-value--muted'}"
      data-field={field}
      data-field-kind="field"
    >
      <Identifier {value} />
    </span>
    {#if suffix}{' '}<span>{suffix}</span>{/if}
  </span>
{/snippet}

<section
  class="trace-context text-sm"
  aria-label="Trace context"
  aria-busy={loading}
>
  <DetailBubble
    label="Trace context"
    initialOpen={true}
    trailing={start !== undefined ? startDate : undefined}
  >
    {#if loading || error}
      <div class="trace-context__status">
        {#if loading}
          <LoadingStatus
            pending={loading}
            label="Loading trace context…"
            requestKey={`${requestedTraceId}:${requestedSpanId ?? ''}:${retry}`}
          />
        {/if}
        {#if error}
          <div class="flex items-center gap-2 text-sm text-error" role="alert">
            <span>{error}</span>
            <button
              type="button"
              class="btn btn-ghost btn-xs font-normal"
              onclick={() => retry++}
            >
              Retry
            </button>
          </div>
        {/if}
      </div>
    {/if}

    {#if !span && !trace && traceMissing}
      <div class="signal-row signal-row--correlated signal-row--unavailable">
        <div class="signal-row__identity">
          {@render traceIcon(true)}
          <div class="signal-row__header">
            <span class="signal-row__title-cluster">
              <span class="signal-row__title signal-row__title--muted">
                Trace unavailable
              </span>
            </span>
            <span class="signal-row__badge">
              <span
                class="badge-count trace-context__badge-inline trace-context__badge--muted"
              >
                <span
                  class="size-2 shrink-0 rounded-full bg-muted"
                  aria-hidden="true"
                ></span>
                <span>[unavailable]</span>
              </span>
            </span>
          </div>
        </div>
        <div class="signal-row__body">
          <div class="signal-row__id-line">
            {@render idPair('Trace:', 'traceId', traceId, 'subtle')}
            {#if spanId}
              <span class="text-muted" aria-hidden="true">·</span>
              {@render idPair('Span:', 'spanId', spanId, 'subtle')}
            {/if}
          </div>
        </div>
      </div>
    {:else}
      <a
        class="signal-row signal-row--correlated signal-row--link item-state"
        href={linkHref}
        aria-label={linkLabel}
        onclick={event => openTrace(event, linkSelectsSpan)}
      >
        {#if span}
          <div class="signal-row__identity">
            {@render traceIcon()}
            <div class="signal-row__header">
              <span class="signal-row__title-cluster" title={spanTitle}>
                <span class="signal-row__title">{spanTitle}</span>
              </span>
              {#if span.statusCodeValue === 2}
                <span class="signal-row__badge">
                  <span class="badge-count trace-context__badge-inline">
                    <span
                      class="size-2 shrink-0 rounded-full bg-error"
                      aria-hidden="true"
                    ></span>
                    <span>[error]</span>
                  </span>
                </span>
              {/if}
            </div>
            {#if serviceName?.trim()}
              <span class="signal-row__gutter" aria-hidden="true">
                <ServiceDot service={serviceName} />
              </span>
            {/if}
            <div class="signal-row__subrow">
              <span
                class="truncate text-subtle"
                title={serviceName || undefined}
              >
                {serviceName ?? ''}
              </span>
              {@render durationAndKind('span')}
            </div>
          </div>
          <div class="signal-row__body">
            <div class="signal-row__id-line">
              {@render idPair('Trace:', 'traceId', traceId)}
              {#if activeSpanId}
                <span class="text-subtle" aria-hidden="true">·</span>
                {@render idPair('Span:', 'spanId', activeSpanId)}
              {/if}
            </div>
          </div>
        {:else if trace}
          <div class="signal-row__identity">
            {@render traceIcon()}
            <div class="signal-row__header">
              <span
                class="signal-row__title-cluster"
                title={traceTitle || 'No root span'}
              >
                {#if traceTitle}
                  <span class="signal-row__title">{traceTitle}</span>
                {:else}
                  <span
                    class="inline-flex items-center gap-2 text-sm font-normal text-subtle"
                  >
                    [<span
                      class="size-2 shrink-0 rounded-full bg-info"
                      aria-hidden="true"
                    ></span>
                    <span>No root span</span>]
                  </span>
                {/if}
              </span>
              <span class="signal-row__badge">
                <SignalBadges
                  signal="trace"
                  spanCount={trace.spanCount}
                  errorCount={trace.errorCount}
                />
              </span>
            </div>
            {#if serviceName?.trim()}
              <span class="signal-row__gutter" aria-hidden="true">
                <ServiceDot service={serviceName} />
              </span>
            {/if}
            <div class="signal-row__subrow">
              <span
                class="truncate text-subtle"
                title={serviceName || undefined}
              >
                {serviceName ?? ''}
              </span>
              {@render durationAndKind('trace')}
            </div>
          </div>
          <div class="signal-row__body">
            <div class="signal-row__id-line">
              {@render idPair('Trace:', 'traceId', traceId)}
              {#if spanId && spanMissing}
                <span class="text-subtle" aria-hidden="true">·</span>
                {@render idPair(
                  'Span:',
                  'spanId',
                  spanId,
                  'muted',
                  '[unavailable]'
                )}
              {/if}
            </div>
          </div>
        {:else}
          {@render traceIcon()}
          <div class="signal-row__body">
            <div class="signal-row__id-line">
              {@render idPair('Trace:', 'traceId', traceId)}
              {#if spanId}
                <span class="text-subtle" aria-hidden="true">·</span>
                {@render idPair('Span:', 'spanId', spanId)}
              {/if}
            </div>
          </div>
        {/if}
      </a>
    {/if}
  </DetailBubble>
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .trace-context :global(.detail-bubble__heading) {
    position: static;
    z-index: auto;
  }

  .trace-context :global(.detail-bubble__content) {
    @apply pb-0;
  }

  .trace-context :global([data-field].detail-property--revealed) {
    background-color: var(--color-highlight-low);
  }

  .trace-context__status {
    @apply flex flex-col gap-1;
    padding-inline: var(--pane-inline-inset);
  }

  .trace-context__status:not(:empty) {
    padding-top: 0.5rem;
  }

  .signal-row {
    --item-idle-bg: transparent;
    @apply flex w-full flex-col gap-0 rounded-xl text-left text-sm;
    padding-block: 0.625rem;
    padding-inline: var(--pane-inline-inset);
    color: inherit;
    text-decoration: none;
  }

  .signal-row--correlated {
    display: grid;
    grid-template-columns: 1rem minmax(0, 1fr);
    column-gap: var(--header-gap);
    row-gap: 0;
    align-items: center;
  }

  .signal-row--correlated > .signal-row__identity,
  .signal-row--correlated > .signal-row__body {
    display: contents;
  }

  .signal-row--correlated > .signal-row__identity > :global(*),
  .signal-row--correlated > .signal-row__body > :global(*) {
    grid-column: 2;
  }

  .signal-row__gutter {
    grid-column: 1;
    display: flex;
    align-items: center;
    justify-content: center;
    align-self: start;
    width: 1rem;
    height: var(--signal-card-row-h);
    color: var(--color-subtle);
  }

  .signal-row--correlated > .signal-row__identity > .signal-row__gutter {
    grid-column: 1;
  }

  .signal-row__gutter--muted {
    color: var(--color-muted);
  }

  .signal-row--link {
    cursor: pointer;
  }

  .signal-row--unavailable {
    cursor: default;
    user-select: text;
  }

  .signal-row__identity {
    @apply min-w-0;
  }

  .signal-row__header {
    @apply flex h-[var(--signal-card-row-h)] min-w-0 items-center;
    gap: var(--header-gap);
  }

  .signal-row__title-cluster {
    @apply flex min-w-0 flex-1 items-center;
    gap: var(--header-gap);
  }

  .signal-row__title {
    @apply min-w-0 truncate text-card-title font-normal text-base-content;
    flex: 0 1 auto;
  }

  .signal-row__title--muted {
    color: var(--color-subtle);
  }

  .signal-row__badge {
    @apply flex max-w-full shrink-0 items-center justify-end;
    gap: var(--header-gap);
  }

  .trace-context__badge-inline {
    @apply inline-flex items-center gap-2;
  }

  .trace-context__badge--muted {
    color: var(--color-muted);
  }

  .signal-row__subrow {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
    min-width: 0;
    min-height: var(--signal-card-row-h);
    gap: var(--header-gap);
    font-size: 0.875rem;
  }

  .trace-context__subrow-right {
    @apply inline-flex shrink-0 items-center tabular-nums;
    gap: 0.375rem;
  }

  .trace-context__duration {
    @apply inline-flex items-center whitespace-nowrap;
    gap: 0.25rem;
  }

  .signal-row__body {
    @apply flex min-w-0 flex-col;
  }

  .signal-row__id-line {
    @apply flex min-h-[var(--signal-card-row-h)] min-w-0 flex-wrap items-center font-sans text-sm;
    gap: 0 0.3125rem;
    color: var(--color-subtle);
  }

  .trace-context__id-pair {
    @apply inline-flex items-center whitespace-nowrap;
    gap: 0.25rem;
  }

  .trace-context__id-value :global(.identifier) {
    color: var(--color-base-content);
    font-variant-numeric: tabular-nums;
  }

  .trace-context__id-value--subtle :global(.identifier) {
    color: var(--color-subtle);
    font-variant-numeric: tabular-nums;
  }

  .trace-context__id-value--muted :global(.identifier) {
    color: var(--color-muted);
    font-variant-numeric: tabular-nums;
  }
</style>
