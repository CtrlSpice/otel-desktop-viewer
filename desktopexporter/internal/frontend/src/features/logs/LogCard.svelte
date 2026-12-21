<script lang="ts">
  import type { Snippet } from 'svelte'
  import type { LogSummary } from '@/types/api-types'
  import SignalCard from '@/components/shared/Cards/SignalCard.svelte'
  import SignalBadges from '@/components/shared/Cards/SignalBadges.svelte'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import ServiceDot from '@/components/shared/Visuals/ServiceDot.svelte'

  type Props = {
    log: LogSummary
    selected?: boolean
    leadingIcon?: Snippet
    trailingAction?: Snippet
    offset?: string
    onclick?: (id: string) => void
    href?: string
    activity?: {
      name: string
      source?: string
      description?: string
      toolError?: boolean
    }
  }

  let {
    log,
    selected = false,
    leadingIcon,
    trailingAction,
    offset,
    onclick,
    href,
    activity,
  }: Props = $props()

  let serviceTitle = $derived(log.serviceName?.trim() || '(unknown service)')
  let bodyPreview = $derived((log.bodyPreview ?? '').trim())
  let eventName = $derived((log.eventName ?? '').trim())
  let displayTitle = $derived(
    activity?.name?.trim() || bodyPreview || eventName || serviceTitle
  )
  let showEventName = $derived(
    Boolean(!activity?.source && eventName && eventName !== displayTitle)
  )
</script>

{#snippet serviceDot()}
  <ServiceDot service={log.serviceName ?? ''} />
{/snippet}

{#snippet offsetEnd()}
  <span class="shrink-0 whitespace-nowrap text-subtle tabular-nums">
    {offset}
  </span>
{/snippet}

<SignalCard
  id={log.logRef}
  {selected}
  title={displayTitle}
  {leadingIcon}
  {trailingAction}
  subtitleIcon={leadingIcon ? serviceDot : undefined}
  dateEnd={offset ? offsetEnd : undefined}
  {onclick}
  {href}
>
  {#snippet subtitleContent()}
    <div class="log-card__service">
      {#if !leadingIcon}
        <ServiceDot service={log.serviceName ?? ''} />
      {/if}
      <span class="min-w-0 truncate text-subtle" title={serviceTitle}>
        {serviceTitle}
      </span>
      {#if activity?.toolError}
        <span class="shrink-0 text-subtle">· Tool error</span>
      {/if}
      {#if activity?.source}
        <span
          class="ml-auto shrink-0 text-secondary"
          title={activity.description}
        >
          {activity.source}
        </span>
      {:else if showEventName}
        <span
          class="ml-auto max-w-[60%] shrink-0 truncate text-secondary"
          title={eventName}
        >
          {eventName}
        </span>
      {/if}
    </div>
  {/snippet}
  {#snippet date()}<SignalDate
      label="Recorded"
      timestamp={log.timestamp}
    />{/snippet}
  {#snippet badge()}
    <SignalBadges
      signal="log"
      severityNumber={log.severityNumber}
      severityText={log.severityText}
    />
  {/snippet}
</SignalCard>

<style lang="postcss">
  @reference "../../app.css";

  .log-card__service {
    @apply flex min-w-0 items-center text-sm;
    min-height: var(--signal-card-row-h);
    gap: var(--header-gap);
  }
</style>
