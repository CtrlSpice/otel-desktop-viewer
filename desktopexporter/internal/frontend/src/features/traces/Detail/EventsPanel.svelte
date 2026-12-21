<script lang="ts">
  import { tick, type Snippet } from 'svelte'
  import type { EventData } from '@/types/api-types'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { BarChartHorizontalIcon } from '@hugeicons/core-free-icons'
  import SpanField from '@/components/shared/Detail/DetailProperty.svelte'
  import DetailPropertyAttachScope from '@/components/shared/Detail/DetailPropertyAttachScope.svelte'
  import type { DetailPropertyAttachContext } from '@/components/shared/Detail/detail-property-attach-context'
  import AttributeRows from '@/components/shared/Detail/AttributeRows.svelte'
  import DisclosureSignalCard from '@/components/shared/Cards/DisclosureSignalCard.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import { formatSignedDuration, formatTimestamp } from '@/utils/time'
  import {
    toolEventProvenance,
    toolEventError,
    toolEventName,
  } from '@/utils/tool-event'
  import { getTimeContext } from '@/contexts/time-context.svelte'

  type Props = {
    events: EventData[]
    spanStartTime: bigint
    spanKey?: string
    selectedEventIndex?: number | null
    attachContextForEvent?: (
      event: EventData,
      index: number
    ) => DetailPropertyAttachContext
    eventAction?: Snippet<[event: EventData, index: number]>
  }

  let {
    events,
    spanStartTime,
    spanKey,
    selectedEventIndex = null,
    attachContextForEvent,
    eventAction,
  }: Props = $props()

  let timeContext = getTimeContext()

  $effect(() => {
    const index = selectedEventIndex
    if (index === null) return
    void tick().then(() => {
      document
        .getElementById(`span-event-${index}`)
        ?.scrollIntoView?.({ block: 'start' })
    })
  })
</script>

{#each events as event, index (index)}
  {@const name = toolEventName(event)}
  {@const provenance = toolEventProvenance(event)}
  {@const exception = event.name === 'exception'}
  {@const message = event.attributes.find(
    attribute => attribute.key === 'exception.message'
  )?.value}
  {@const messageText =
    message?.kind === 'string' && message.value ? message.value : undefined}
  {@const secondaryLabel =
    messageText ?? (name !== event.name ? event.name : undefined)}
  {@const hasToolError = toolEventError(event)}
  {@const hasSubrow = Boolean(secondaryLabel || provenance || hasToolError)}
  <section
    id={`span-event-${index}`}
    class="w-full"
    aria-label="Event {event.name}"
  >
    {#snippet eventFieldsTable()}
      <table class="detail-fields w-full" aria-label="Event {event.name}">
        <tbody>
          <SpanField
            fieldName="timeUnixNano"
            fieldValue={event.timestamp.toString()}
            timestampLabel={formatTimestamp(
              event.timestamp,
              timeContext.tz,
              'milliseconds'
            )}
            fieldType="fixed64"
          />
          {#if name !== event.name}
            <SpanField
              fieldName="name"
              fieldType="string"
              fieldValue={event.name}
            />
          {/if}
          <AttributeRows
            attributes={event.attributes}
            owner={`event ${index + 1}`}
            source="event"
          />
          {#if event.droppedAttributesCount > 0}
            <SpanField
              fieldName="droppedAttributesCount"
              fieldValue={event.droppedAttributesCount.toString()}
              fieldType="uint32"
            />
          {/if}
        </tbody>
      </table>
    {/snippet}
    {#snippet cardTrailingAction()}
      {@render eventAction?.(event, index)}
    {/snippet}
    <DisclosureSignalCard
      identity={JSON.stringify([
        spanKey,
        spanStartTime.toString(),
        index,
        event.name,
        event.timestamp.toString(),
      ])}
      title={name}
      trailingAction={eventAction ? cardTrailingAction : undefined}
      showChevron
      reveal={selectedEventIndex === index}
    >
      {#snippet leadingIcon()}
        <HugeiconsIcon
          icon={BarChartHorizontalIcon}
          size={16}
          strokeWidth={1.5}
          aria-hidden="true"
        />
        <span class="sr-only">Span event</span>
      {/snippet}
      {#snippet badge()}
        {#if exception}
          <span class="badge-count inline-flex items-center gap-2">
            <span
              class="size-2 shrink-0 rounded-full bg-error"
              aria-hidden="true"
            ></span>
            <span>[error]</span>
          </span>
        {/if}
      {/snippet}
      {#snippet subtitleContent()}
        {#if hasSubrow}
          <div class="event-card__subrow">
            {#if secondaryLabel}
              <span class="min-w-0 truncate text-subtle" title={secondaryLabel}>
                {secondaryLabel}
              </span>
            {/if}
            {#if hasToolError}
              <span class="shrink-0 text-subtle">
                {secondaryLabel ? '· ' : ''}Tool error
              </span>
            {/if}
            {#if provenance}
              <span
                class="ml-auto shrink-0 text-secondary"
                title={provenance.description}
              >
                {provenance.source}
              </span>
            {/if}
          </div>
        {/if}
      {/snippet}
      {#snippet date()}<SignalDate
          label="Recorded"
          timestamp={event.timestamp}
        />{/snippet}
      {#snippet dateEnd()}
        <span class="shrink-0 whitespace-nowrap text-subtle tabular-nums">
          {formatSignedDuration(event.timestamp - spanStartTime)}
        </span>
      {/snippet}
      {#if attachContextForEvent}
        <DetailPropertyAttachScope
          context={attachContextForEvent(event, index)}
        >
          {@render eventFieldsTable()}
        </DetailPropertyAttachScope>
      {:else}
        {@render eventFieldsTable()}
      {/if}
    </DisclosureSignalCard>
  </section>
{/each}

<style lang="postcss">
  @reference "../../../app.css";

  .event-card__subrow {
    @apply flex min-w-0 items-center text-sm;
    min-height: var(--signal-card-row-h);
    gap: var(--header-gap);
  }
</style>
