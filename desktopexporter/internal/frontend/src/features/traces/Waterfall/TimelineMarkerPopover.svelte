<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    BarChartHorizontalIcon,
    CircleIcon,
    PlusSignIcon,
  } from '@hugeicons/core-free-icons'
  import { LogIcon } from '@/icons'
  import {
    createPopoverID,
    setupAnchorPopover,
  } from '@/components/shared/utils/anchor-popover'
  import { severityColor, severityLabel } from '@/features/logs/log-severity'
  import { formatSignedDuration } from '@/utils/time'
  import {
    toolEventProvenance,
    toolEventError,
    toolEventName,
  } from '@/utils/tool-event'
  import {
    MARKER_GLYPH_REM,
    MARKER_HIT_AREA_REM,
    markerColor,
    markerLabel,
    type TimelineMarker,
    type TimelineRecord,
  } from './timeline-markers'

  type Props = {
    marker: TimelineMarker
    spanColor: string
    spanStartTime: bigint
    onSelectRecord: (record: TimelineRecord) => void
  }

  let { marker, spanColor, spanStartTime, onSelectRecord }: Props = $props()
  const popoverID = createPopoverID('activity-popover')
  let trigger = $state<HTMLButtonElement | null>(null)
  let popover = $state<HTMLDivElement | null>(null)
  let open = $state(false)
  let pinned = $state(false)
  let pointerInside = $state(false)
  let restoringTriggerFocus = false
  let closeTimer: ReturnType<typeof setTimeout> | null = null

  let singleton = $derived(marker.members.length === 1)
  let placement = $derived(marker.position.placement)
  let markerLeft = $derived(
    marker.position.placement === 'inside'
      ? `${marker.position.percent}%`
      : undefined
  )

  function offsetLabel(record: TimelineRecord): string {
    return formatSignedDuration(record.timestamp - spanStartTime)
  }

  function recordName(record: TimelineRecord): string {
    return record.kind === 'event'
      ? toolEventName(record.event)
      : record.log.eventName || record.log.bodyPreview
  }

  function recordHeading(record: TimelineRecord): string {
    const name = recordName(record)
    if (name) return name
    if (record.kind === 'log') {
      return `${severityLabel(record.log.severityText, record.log.severityNumber)} (${record.log.severityNumber})`
    }
    return record.event.name
  }

  function buttonTitle(): string {
    const placement = marker.position.placement
    const suffix =
      placement === 'before'
        ? ' before timeline'
        : placement === 'after'
          ? ' after timeline'
          : placement === 'outside'
            ? ' outside timeline'
            : ''
    return `${markerLabel(marker)}${suffix}`
  }

  function showPreview() {
    if (restoringTriggerFocus || !popover?.showPopover) return
    cancelClose()
    closeOtherActivityPopovers()
    popover.showPopover()
  }

  function closePopover(restoreFocus = false) {
    restoringTriggerFocus = true
    try {
      popover?.hidePopover()
      if (restoreFocus) trigger?.focus()
    } finally {
      restoringTriggerFocus = false
    }
  }

  function closeOtherActivityPopovers() {
    for (const candidate of document.querySelectorAll<HTMLElement>(
      '.activity-popover'
    )) {
      if (candidate !== popover) candidate.hidePopover()
    }
  }

  function scheduleClose() {
    if (pinned) return
    cancelClose()
    closeTimer = setTimeout(() => {
      closeTimer = null
      hidePreviewIfUnowned()
    }, 80)
  }

  function cancelClose() {
    if (closeTimer !== null) clearTimeout(closeTimer)
    closeTimer = null
  }

  function handlePointerEnter() {
    pointerInside = true
    showPreview()
  }

  function handlePointerLeave() {
    pointerInside = false
    scheduleClose()
  }

  function previewHasOwner(): boolean {
    const focused = document.activeElement
    return (
      pointerInside ||
      (focused instanceof Node &&
        (trigger?.contains(focused) === true ||
          popover?.contains(focused) === true))
    )
  }

  function hidePreviewIfUnowned() {
    if (pinned || previewHasOwner()) return
    closePopover()
  }

  function handleFocusOut() {
    if (pinned) return
    setTimeout(hidePreviewIfUnowned)
  }

  function select(record: TimelineRecord, event?: MouseEvent) {
    const restoreFocus =
      event?.detail === 0 &&
      document.activeElement instanceof Node &&
      popover?.contains(document.activeElement)
    closePopover(restoreFocus === true)
    onSelectRecord(record)
  }

  function activateMarker(event: MouseEvent) {
    event.stopPropagation()
    if (singleton) {
      const record = marker.members[0]
      if (record) select(record)
      return
    }
    if (pinned) {
      closePopover(true)
    } else {
      pinned = true
      cancelClose()
      closeOtherActivityPopovers()
      popover?.showPopover()
    }
  }

  $effect(() => {
    const popoverElement = popover
    const triggerElement = trigger
    if (!popoverElement || !triggerElement) return
    return setupAnchorPopover({
      popover: popoverElement,
      trigger: triggerElement,
      anchor: 'below-end',
      onOpenChange: nextOpen => {
        open = nextOpen
        if (!nextOpen) pinned = false
      },
    })
  })

  $effect(() => () => cancelClose())

  $effect(() => {
    if (!open) return
    const handleEscape = (event: KeyboardEvent) => {
      if (event.key !== 'Escape') return
      event.preventDefault()
      closePopover(true)
    }
    document.addEventListener('keydown', handleEscape)
    return () => document.removeEventListener('keydown', handleEscape)
  })
</script>

<button
  bind:this={trigger}
  type="button"
  class="timeline-marker"
  class:timeline-marker--outside={placement !== 'inside'}
  style:left={markerLeft}
  style:--marker-color={markerColor(marker, spanColor)}
  style:--marker-glyph="{MARKER_GLYPH_REM}rem"
  style:--marker-hit-area="{MARKER_HIT_AREA_REM}rem"
  aria-controls={popoverID}
  aria-expanded={open}
  aria-haspopup="dialog"
  aria-label={buttonTitle()}
  title={buttonTitle()}
  onmouseenter={handlePointerEnter}
  onmouseleave={handlePointerLeave}
  onfocus={showPreview}
  onfocusout={handleFocusOut}
  onclick={activateMarker}
>
  <HugeiconsIcon
    icon={CircleIcon}
    size={`${MARKER_GLYPH_REM}rem`}
    strokeWidth={1.5}
    class="timeline-marker__circle"
    aria-hidden="true"
  />
  {#if marker.members.length > 1}
    <HugeiconsIcon
      icon={PlusSignIcon}
      size={8}
      strokeWidth={2}
      class="timeline-marker__plus"
      aria-hidden="true"
    />
  {/if}
</button>

<div
  bind:this={popover}
  id={popoverID}
  popover="auto"
  class="anchor-popover anchor-popover--anchored activity-popover"
  role="dialog"
  tabindex="-1"
  aria-label="Span activity"
  onmouseenter={handlePointerEnter}
  onmouseleave={handlePointerLeave}
  onfocusout={handleFocusOut}
>
  <div class="activity-popover__list" role="list">
    {#each marker.members as record (record.id)}
      {@const name = recordName(record)}
      {@const heading = recordHeading(record)}
      <div role="listitem">
        <button
          type="button"
          class="activity-popover__row item-state item-state--menu"
          onclick={event => {
            event.stopPropagation()
            select(record, event)
          }}
        >
          <span class="activity-popover__heading">
            <span class="activity-popover__icon" aria-hidden="true">
              {#if record.kind === 'log'}
                <LogIcon width={14} height={14} aria-hidden="true" />
              {:else}
                <HugeiconsIcon
                  icon={BarChartHorizontalIcon}
                  size={14}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              {/if}
            </span>
            <span class="activity-popover__title" title={heading}>
              {heading}
            </span>
            <span class="activity-popover__offset">{offsetLabel(record)}</span>
          </span>
          <span class="activity-popover__meta">
            {#if record.kind === 'event'}
              {@const provenance = toolEventProvenance(record.event)}
              <span>Span event</span>
              {#if name === 'exception'}
                <span aria-hidden="true">·</span>
                <span
                  class="size-2 shrink-0 rounded-full bg-error"
                  aria-hidden="true"
                ></span>
                <span>exception</span>
              {:else}
                {#if name !== record.event.name}
                  <span aria-hidden="true">·</span>
                  <span class="min-w-0 truncate">{record.event.name}</span>
                {/if}
                {#if provenance}
                  <span aria-hidden="true">·</span>
                  <span
                    class="shrink-0 text-secondary"
                    title={provenance.description}
                  >
                    {provenance.source}
                  </span>
                {/if}
                {#if toolEventError(record.event)}
                  <span aria-hidden="true">·</span>
                  <span class="shrink-0">Tool error</span>
                {/if}
              {/if}
            {:else}
              <span>Log</span>
              <span aria-hidden="true">·</span>
              <span
                class="size-2 shrink-0 rounded-full"
                style:background-color={severityColor(
                  record.log.severityNumber
                )}
                aria-hidden="true"
              ></span>
              <span class="min-w-0 truncate">
                {severityLabel(
                  record.log.severityText,
                  record.log.severityNumber
                )}
                ({record.log.severityNumber})
              </span>
            {/if}
          </span>
        </button>
      </div>
    {/each}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .timeline-marker {
    @apply pointer-events-auto absolute top-1/2 z-20 flex -translate-x-1/2 -translate-y-1/2 cursor-pointer items-center justify-center border-0 bg-transparent p-0;
    width: var(--marker-hit-area);
    height: var(--marker-hit-area);
    color: var(--marker-color);
  }

  .timeline-marker--outside {
    left: calc(100% + var(--duration-gutter) + var(--outside-record-slot) / 2);
  }

  .timeline-marker :global(.timeline-marker__circle) {
    width: var(--marker-glyph);
    height: var(--marker-glyph);
    fill: var(--marker-color);
    color: var(--timeline-marker-cutout, var(--color-base-200));
  }

  .timeline-marker :global(.timeline-marker__plus) {
    @apply pointer-events-none absolute;
    color: var(--timeline-marker-cutout, var(--color-base-200));
  }

  .activity-popover {
    @apply pointer-events-auto w-auto min-w-64 max-w-[min(22.5rem,calc(100vw-1rem))] overflow-y-auto p-1;
    max-height: min(18rem, calc(100vh - 1rem));
  }

  .activity-popover__list {
    @apply flex flex-col;
  }

  .activity-popover__row {
    @apply flex w-full min-w-0 cursor-pointer flex-col gap-0.5 px-3 py-2 text-left text-sm font-normal;
    border-radius: 0.5rem;
  }

  .activity-popover__heading {
    @apply flex w-full min-w-0 items-center gap-2;
  }

  .activity-popover__icon {
    @apply inline-flex shrink-0 items-center justify-center;
    width: 0.875rem;
    height: 0.875rem;
    color: var(--color-subtle);
  }

  .activity-popover__title {
    @apply flex-1 min-w-0 truncate text-base-content;
  }

  .activity-popover__offset {
    @apply shrink-0 whitespace-nowrap pl-2 text-right font-sans tabular-nums;
    color: var(--color-subtle);
  }

  .activity-popover__meta {
    @apply flex w-full min-w-0 items-center overflow-hidden whitespace-nowrap text-ellipsis tabular-nums;
    gap: 0.375rem;
    padding-left: 1.375rem;
    color: var(--color-subtle);
  }
</style>
