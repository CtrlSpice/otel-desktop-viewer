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
  import type { Exemplar } from '@/types/api-types'

  let { exemplar }: { exemplar: Exemplar } = $props()
  const refKey = $derived(`${exemplar.traceId ?? ''}\0${exemplar.spanId ?? ''}`)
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
    exemplar.spanId ? { [SPAN_PARAM]: exemplar.spanId } : undefined
  )
  const traceOnlyHref = $derived(
    exemplar.traceId ? itemHref('traces', exemplar.traceId) : undefined
  )
  const href = $derived(
    exemplar.traceId ? itemHref('traces', exemplar.traceId, patch) : undefined
  )

  $effect(() => {
    const { traceId, spanId } = exemplar
    const key = refKey
    checked = null
    if (!traceId) {
      reference.cancel()
      return
    }
    void reference.load(
      async signal => {
        if (spanId) {
          const spans = await telemetryAPI.getSpanTimings(
            [{ traceId, spanId }],
            signal
          )
          signal.throwIfAborted()
          if (spans.length > 0) {
            return { traceMissing: false, spanMissing: false }
          }
          const traceSummary = await telemetryAPI.getTraceSummary(
            traceId,
            signal
          )
          signal.throwIfAborted()
          return {
            traceMissing: traceSummary === null,
            spanMissing: traceSummary !== null,
          }
        }
        const traceSummary = await telemetryAPI.getTraceSummary(traceId, signal)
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

  function open(event: MouseEvent, selectSpan = Boolean(exemplar.spanId)) {
    if (!exemplar.traceId || !isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem(
      'traces',
      exemplar.traceId,
      'push',
      selectSpan ? patch : undefined
    )
  }
</script>

{#if currentCheck?.traceMissing && exemplar.traceId}
  <UnavailableTelemetryReference
    traceId={exemplar.traceId}
    spanId={exemplar.spanId}
  />
{:else if currentCheck?.spanMissing && exemplar.traceId}
  <UnavailableTelemetryReference
    traceId={exemplar.traceId}
    spanId={exemplar.spanId}
    traceHref={traceOnlyHref}
    onopen={event => open(event, false)}
  />
{:else}
  {#if exemplar.traceId}
    <a
      class="link font-sans text-sm text-base-content"
      {href}
      onclick={event => open(event, Boolean(exemplar.spanId))}
    >
      trace: <Identifier value={exemplar.traceId} />
    </a>
  {/if}
  {#if exemplar.spanId && exemplar.traceId}
    <a
      class="link font-sans text-sm text-base-content"
      {href}
      onclick={event => open(event, Boolean(exemplar.spanId))}
    >
      span: <Identifier value={exemplar.spanId} />
    </a>
  {:else if exemplar.spanId}
    <span class="font-sans text-sm text-base-content">
      span: <Identifier value={exemplar.spanId} />
    </span>
  {/if}
{/if}
