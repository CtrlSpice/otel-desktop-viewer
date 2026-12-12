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
  const refKey = $derived(`${exemplar.traceID ?? ''}\0${exemplar.spanID ?? ''}`)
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
    exemplar.spanID ? { [SPAN_PARAM]: exemplar.spanID } : undefined
  )
  const traceOnlyHref = $derived(
    exemplar.traceID ? itemHref('traces', exemplar.traceID) : undefined
  )
  const href = $derived(
    exemplar.traceID ? itemHref('traces', exemplar.traceID, patch) : undefined
  )

  $effect(() => {
    const { traceID, spanID } = exemplar
    const key = refKey
    checked = null
    if (!traceID) {
      reference.cancel()
      return
    }
    void reference.load(
      async signal => {
        if (spanID) {
          const spans = await telemetryAPI.getSpanTimings(
            [{ traceID, spanID }],
            signal
          )
          signal.throwIfAborted()
          if (spans.length > 0) {
            return { traceMissing: false, spanMissing: false }
          }
          const traceSummary = await telemetryAPI.getTraceSummary(
            traceID,
            signal
          )
          signal.throwIfAborted()
          return {
            traceMissing: traceSummary === null,
            spanMissing: traceSummary !== null,
          }
        }
        const traceSummary = await telemetryAPI.getTraceSummary(traceID, signal)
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

  function open(event: MouseEvent, selectSpan = Boolean(exemplar.spanID)) {
    if (!exemplar.traceID || !isPlainLeftClick(event)) return
    event.preventDefault()
    detailPanel.reveal()
    navigateToItem(
      'traces',
      exemplar.traceID,
      'push',
      selectSpan ? patch : undefined
    )
  }
</script>

{#if currentCheck?.traceMissing && exemplar.traceID}
  <UnavailableTelemetryReference
    traceID={exemplar.traceID}
    spanID={exemplar.spanID}
  />
{:else if currentCheck?.spanMissing && exemplar.traceID}
  <UnavailableTelemetryReference
    traceID={exemplar.traceID}
    spanID={exemplar.spanID}
    traceHref={traceOnlyHref}
    onopen={event => open(event, false)}
  />
{:else}
  {#if exemplar.traceID}
    <a
      class="link font-sans text-sm text-base-content"
      {href}
      onclick={event => open(event, Boolean(exemplar.spanID))}
    >
      trace: <Identifier value={exemplar.traceID} />
    </a>
  {/if}
  {#if exemplar.spanID && exemplar.traceID}
    <a
      class="link font-sans text-sm text-base-content"
      {href}
      onclick={event => open(event, Boolean(exemplar.spanID))}
    >
      span: <Identifier value={exemplar.spanID} />
    </a>
  {:else if exemplar.spanID}
    <span class="font-sans text-sm text-base-content">
      span: <Identifier value={exemplar.spanID} />
    </span>
  {/if}
{/if}
