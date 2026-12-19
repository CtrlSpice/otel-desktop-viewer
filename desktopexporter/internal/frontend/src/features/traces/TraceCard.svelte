<script lang="ts">
  import type { TraceSummary } from '@/types/api-types'
  import { formatDurationParts, traceSummaryDurationNs } from '@/utils/time'
  import SignalDate from '@/components/shared/Cards/SignalDate.svelte'
  import SignalCard from '@/components/shared/Cards/SignalCard.svelte'
  import SignalBadges from '@/components/shared/Cards/SignalBadges.svelte'
  import ServiceDot from '@/components/shared/Visuals/ServiceDot.svelte'

  type Props = {
    trace: TraceSummary
    selected?: boolean
    onclick?: (id: string) => void
    href?: string
    matchingSpanCount?: number
  }

  let {
    trace,
    selected = false,
    onclick,
    href,
    matchingSpanCount,
  }: Props = $props()

  // Not "yet": a promoted-orphan or salvaged-cycle trace has no null-parent
  // span and is not waiting for one.
  let titleLabel = $derived(trace.rootSpan?.name ?? 'No root span')
  const breakdownParts = $derived(
    (trace.serviceBreakdown ?? []).filter(part => part.count > 0)
  )
  const primaryService = $derived(
    trace.rootSpan?.serviceName?.trim() ||
      breakdownParts.find(part => !part.other)?.label.trim() ||
      breakdownParts[0]?.label.trim() ||
      null
  )
  const orderedServices = $derived(
    breakdownParts.length > 0
      ? [...breakdownParts].sort(
          (a, b) =>
            Number(b.label.trim() === primaryService) -
            Number(a.label.trim() === primaryService)
        )
      : primaryService
        ? [
            {
              key: `service:${primaryService}`,
              label: primaryService,
              count: trace.spanCount,
            },
          ]
        : []
  )
  const extraServiceCount = $derived(Math.max(0, orderedServices.length - 1))
  const serviceTitle = $derived(
    orderedServices.length > 1
      ? orderedServices
          .map(
            part =>
              `${part.label}: ${part.count.toLocaleString()} ${part.count === 1 ? 'span' : 'spans'}`
          )
          .join(' · ')
      : (primaryService ?? undefined)
  )

  let durationParts = $derived.by(() => {
    const ns = traceSummaryDurationNs(trace)
    return ns !== undefined ? formatDurationParts(ns) : null
  })
</script>

{#snippet serviceSummary()}
  {#if primaryService}
    <div class="trace-card__service" title={serviceTitle}>
      <ServiceDot service={primaryService} />
      <span class="min-w-0 truncate text-subtle">{primaryService}</span>
      {#if extraServiceCount > 0}
        <span class="shrink-0 text-subtle tabular-nums">
          +{extraServiceCount}
        </span>
      {/if}
    </div>
  {/if}
{/snippet}

{#snippet matchingSummary()}
  <span class="text-subtle">
    [{matchingSpanCount?.toLocaleString()} matching {matchingSpanCount === 1
      ? 'span'
      : 'spans'}]
  </span>
{/snippet}

{#snippet durationSummary()}
  {#if durationParts}
    <span class="flex shrink-0 items-center gap-1">
      <span>Duration:</span>
      <span class="text-base-content">{durationParts.value}</span>
      <span class="text-base-content">{durationParts.unit}</span>
    </span>
  {/if}
{/snippet}

<SignalCard
  id={trace.traceId}
  {selected}
  title={titleLabel}
  subtitle={primaryService ?? undefined}
  subtitleContent={primaryService ? serviceSummary : undefined}
  titleContent={!trace.hasRootSpan ? missingRootTitle : undefined}
  meta={matchingSpanCount !== undefined ? matchingSummary : undefined}
  dateEnd={durationParts ? durationSummary : undefined}
  {onclick}
  {href}
>
  {#snippet badge()}
    <SignalBadges
      signal="trace"
      spanCount={trace.spanCount}
      errorCount={trace.errorCount}
    />
  {/snippet}
  {#snippet date()}
    <SignalDate label="Start" timestamp={trace.startTime} />
  {/snippet}
</SignalCard>

{#snippet missingRootTitle()}
  <span class="inline-flex items-center gap-2 text-sm font-normal text-subtle">
    [<span class="size-2 shrink-0 rounded-full bg-info" aria-hidden="true"
    ></span>
    <span>No root span</span>]
  </span>
{/snippet}

<style lang="postcss">
  @reference "../../app.css";

  .trace-card__service {
    @apply flex min-w-0 items-center text-sm;
    min-height: var(--signal-card-row-h);
    gap: var(--header-gap);
  }
</style>
