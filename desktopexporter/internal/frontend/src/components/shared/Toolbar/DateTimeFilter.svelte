<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Time02Icon } from '@hugeicons/core-free-icons'
  import {
    getTimeContext,
    TIME_RANGE_PRESETS,
  } from '@/contexts/time-context.svelte'
  import { formatDateTimeRangeLabel } from '@/utils/time'
  import { wallClock } from '@/state/wall-clock.svelte'
  import {
    createPopoverID,
    setupAnchorPopover,
    type PopoverAnchor,
  } from '@/components/shared/utils/anchor-popover'
  import PresetTimeRanges from './PresetTimeRanges.svelte'
  import TimeRangeFilterBody from './TimeRangeFilterBody.svelte'
  import IconButton from '../IconButton.svelte'

  const ctx = getTimeContext()

  let popoverEl = $state<HTMLDivElement | null>(null)
  let triggerEl = $state<HTMLButtonElement | null>(null)
  let popoverOpen = $state(false)

  const popoverID = createPopoverID('datetime-popover')

  let previousSelection = $state(ctx.selection)

  $effect(() => {
    const currentSelection = ctx.selection
    if (currentSelection !== previousSelection) {
      popoverEl?.hidePopover()
    }
    previousSelection = currentSelection
  })

  $effect(() => {
    const popover = popoverEl
    const trigger = triggerEl
    if (!popover || !trigger) return
    return setupAnchorPopover({
      popover,
      trigger,
      anchor: popoverAnchor,
      onOpenChange: open => {
        popoverOpen = open
      },
    })
  })

  const rangeLabel = $derived.by(() => {
    const selection = ctx.selection
    if (selection.type === 'all') return 'All time'
    if (selection.type === 'preset') {
      if (ctx.presetAnchor === 'latest' && ctx.latestDataMs !== null) {
        return formatDateTimeRangeLabel(
          ctx.latestDataMs - selection.durationMs,
          ctx.latestDataMs,
          ctx.tz,
          {
            style: 'compact',
            now: Number(wallClock.now / 1_000_000n),
          }
        )
      }
      const preset = TIME_RANGE_PRESETS.find(
        preset => preset.durationMs === selection.durationMs
      )!
      return `Last ${preset.label}`
    }
    return formatDateTimeRangeLabel(selection.start, selection.end, ctx.tz, {
      style: 'compact',
      now: Number(wallClock.now / 1_000_000n),
    })
  })
  const exactRangeLabel = $derived.by(() => {
    const selection = ctx.selection
    if (selection.type === 'all') return rangeLabel
    if (selection.type === 'preset') {
      if (ctx.presetAnchor === 'latest' && ctx.latestDataMs !== null) {
        return formatDateTimeRangeLabel(
          ctx.latestDataMs - selection.durationMs,
          ctx.latestDataMs,
          ctx.tz,
          { includeTimezone: true }
        )
      }
      return rangeLabel
    }
    return formatDateTimeRangeLabel(selection.start, selection.end, ctx.tz, {
      includeTimezone: true,
    })
  })
  const ariaLabel = $derived(`Change time range, ${exactRangeLabel}`)

  let {
    class: className = '',
    popoverAnchor = 'below-end',
  }: {
    class?: string
    /** below-end = below trigger, right-aligned (open drawer); outward = right of trigger (collapsed rail). */
    popoverAnchor?: PopoverAnchor
  } = $props()

  const triggerClass = $derived(
    [className, ctx.selection.type !== 'all' ? 'text-primary' : '']
      .filter(Boolean)
      .join(' ')
  )
</script>

<div class="datetime-filter">
  <span
    class="datetime-range-readout tabular-nums"
    aria-hidden="true"
    onclick={() => triggerEl?.click()}
  >
    {rangeLabel}
  </span>
  <IconButton
    bind:element={triggerEl}
    class={triggerClass}
    popovertarget={popoverID}
    aria-expanded={popoverOpen}
    label={ariaLabel}
    tooltip={popoverOpen ? '' : `Change time range, ${rangeLabel}`}
  >
    <HugeiconsIcon
      icon={Time02Icon}
      size={17}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </IconButton>
</div>

<div
  bind:this={popoverEl}
  popover="auto"
  id={popoverID}
  class="anchor-popover anchor-popover--anchored anchor-popover--form datetime-popover gap-2"
>
  <div class="min-w-0 shrink-0">
    <PresetTimeRanges />
  </div>
  <div class="anchor-popover__body">
    <TimeRangeFilterBody />
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .datetime-filter {
    @apply inline-flex min-w-0 items-center gap-2;
  }

  .datetime-range-readout {
    @apply min-w-0 cursor-pointer truncate select-none text-sm text-subtle;
  }

  .datetime-range-readout:hover {
    color: var(--color-base-content);
  }

  .datetime-filter :global(.header-icon-button.text-primary) {
    color: var(--color-primary);
  }

  .datetime-popover {
    width: 32rem;
    font-family: var(--font-sans);
    container-type: inline-size;
  }
</style>
