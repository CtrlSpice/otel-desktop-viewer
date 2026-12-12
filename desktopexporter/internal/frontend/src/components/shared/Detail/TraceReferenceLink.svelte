<script lang="ts">
  import Identifier from '@/components/shared/Identifier.svelte'
  import UnavailableTelemetryReference from '@/components/shared/Detail/UnavailableTelemetryReference.svelte'
  import { telemetryAPI } from '@/services/telemetry-service'
  import { createRead } from '@/services/reads'
  import {
    isPlainLeftClick,
    itemHref,
    navigateToItem,
    SPAN_PARAM,
  } from '@/route'
  import { detailPanel } from '@/state/detail-panel.svelte'

  let { traceId, spanId = null }: { traceId: string; spanId?: string | null } =
    $props()

  const normalizedTraceId = $derived(traceId.trim())
  const normalizedSpanId = $derived(spanId?.trim() || null)
  const refKey = $derived(`${normalizedTraceId}\0${normalizedSpanId ?? ''}`)
  let checked = $state<{
    key: string
    traceMissing: boolean
    spanMissing: boolean
  } | null>(null)
  const reference = createRead<{
    traceMissing: boolean
    spanMissing: boolean
  }>()
  const currentCheck = $derived(
    !reference.pending && checked?.key === refKey ? checked : null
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

  $effect(() => {
    const id = normalizedTraceId
    const linkedSpanId = normalizedSpanId
    const key = refKey
    checked = null
    if (!id) {
      reference.cancel()
      return
    }
    void reference.load(
      async signal => {
        if (linkedSpanId) {
          const spans = await telemetryAPI.getSpanTimings(
            [{ traceId: id, spanId: linkedSpanId }],
            signal
          )
          signal.throwIfAborted()
          if (spans.length > 0) {
            return { traceMissing: false, spanMissing: false }
          }
          const traceSummary = await telemetryAPI.getTraceSummary(id, signal)
          signal.throwIfAborted()
          return {
            traceMissing: traceSummary === null,
            spanMissing: traceSummary !== null,
          }
        }
        const traceSummary = await telemetryAPI.getTraceSummary(id, signal)
        signal.throwIfAborted()
        return {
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

  function open(event: MouseEvent, selectSpan = Boolean(normalizedSpanId)) {
    if (!normalizedTraceId || !isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem(
      'traces',
      normalizedTraceId,
      'push',
      selectSpan ? patch : undefined
    )
  }
</script>

{#if currentCheck?.traceMissing && normalizedTraceId}
  <UnavailableTelemetryReference
    traceId={normalizedTraceId}
    spanId={normalizedSpanId}
  />
{:else if currentCheck?.spanMissing && normalizedTraceId}
  <UnavailableTelemetryReference
    traceId={normalizedTraceId}
    spanId={normalizedSpanId}
    traceHref={traceOnlyHref}
    onopen={event => open(event, false)}
  />
{:else if normalizedTraceId}
  <a
    class="eval-trace-link inline-flex min-w-0 max-w-full flex-wrap items-center gap-2 hover:underline focus-visible:underline"
    href={spanOrTraceHref}
    aria-label={normalizedSpanId
      ? `Open span ${normalizedSpanId} in trace ${normalizedTraceId}`
      : `Open trace ${normalizedTraceId}`}
    onclick={event => open(event, Boolean(normalizedSpanId))}
  >
    <Identifier value={normalizedTraceId} />
    {#if normalizedSpanId}
      <Identifier value={normalizedSpanId} />
    {/if}
  </a>
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  .eval-trace-link {
    @apply cursor-pointer;
    color: var(--color-primary);
  }

  .eval-trace-link:hover {
    opacity: 0.85;
  }
</style>
