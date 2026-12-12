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

  let { traceID, spanID = null }: { traceID: string; spanID?: string | null } =
    $props()

  const normalizedTraceID = $derived(traceID.trim())
  const normalizedSpanID = $derived(spanID?.trim() || null)
  const refKey = $derived(`${normalizedTraceID}\0${normalizedSpanID ?? ''}`)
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
    normalizedSpanID ? { [SPAN_PARAM]: normalizedSpanID } : undefined
  )
  const traceOnlyHref = $derived(
    normalizedTraceID ? itemHref('traces', normalizedTraceID) : undefined
  )
  const spanOrTraceHref = $derived(
    normalizedTraceID ? itemHref('traces', normalizedTraceID, patch) : undefined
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

  function open(event: MouseEvent, selectSpan = Boolean(normalizedSpanID)) {
    if (!normalizedTraceID || !isPlainLeftClick(event)) return
    event.preventDefault()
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
  <UnavailableTelemetryReference
    traceID={normalizedTraceID}
    spanID={normalizedSpanID}
  />
{:else if currentCheck?.spanMissing && normalizedTraceID}
  <UnavailableTelemetryReference
    traceID={normalizedTraceID}
    spanID={normalizedSpanID}
    traceHref={traceOnlyHref}
    onopen={event => open(event, false)}
  />
{:else if normalizedTraceID}
  <a
    class="eval-trace-link inline-flex min-w-0 max-w-full flex-wrap items-center gap-2 hover:underline focus-visible:underline"
    href={spanOrTraceHref}
    aria-label={normalizedSpanID
      ? `Open span ${normalizedSpanID} in trace ${normalizedTraceID}`
      : `Open trace ${normalizedTraceID}`}
    onclick={event => open(event, Boolean(normalizedSpanID))}
  >
    <Identifier value={normalizedTraceID} />
    {#if normalizedSpanID}
      <Identifier value={normalizedSpanID} />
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
