<script lang="ts">
  import type { BubbleBreakdownPart } from './BubbleBreakdown.svelte'
  import { setupAnchorPopover } from '../utils/anchor-popover'

  let {
    part,
    unit,
  }: {
    part: BubbleBreakdownPart
    unit: string
  } = $props()
  const OPEN_DELAY_MS = 150
  const tooltipID = $props.id()
  let trigger = $state<HTMLSpanElement>()
  let tooltip = $state<HTMLDivElement>()
  let open = $state(false)
  let openTimer: ReturnType<typeof setTimeout> | undefined
  let closeTimer: ReturnType<typeof setTimeout> | undefined
  let stopScrollDismiss: (() => void) | undefined

  function detachScrollDismiss() {
    stopScrollDismiss?.()
    stopScrollDismiss = undefined
  }

  function attachScrollDismiss() {
    if (stopScrollDismiss) return
    const handleScroll = (event: Event) => {
      if (event.target instanceof Node && tooltip?.contains(event.target)) {
        return
      }
      clearTimeout(openTimer)
      openTimer = undefined
      if (open) {
        tooltip?.hidePopover()
      }
      detachScrollDismiss()
    }
    window.addEventListener('scroll', handleScroll, true)
    stopScrollDismiss = () =>
      window.removeEventListener('scroll', handleScroll, true)
  }

  function show() {
    clearTimeout(closeTimer)
    if (open) return
    clearTimeout(openTimer)
    attachScrollDismiss()
    openTimer = setTimeout(() => {
      openTimer = undefined
      if (!open) tooltip?.showPopover()
    }, OPEN_DELAY_MS)
  }

  function keepOpen() {
    clearTimeout(closeTimer)
    if (!open) tooltip?.showPopover()
  }

  function scheduleClose() {
    clearTimeout(openTimer)
    openTimer = undefined
    if (!open) detachScrollDismiss()
    clearTimeout(closeTimer)
    closeTimer = setTimeout(() => {
      if (
        trigger?.matches(':hover') ||
        tooltip?.matches(':hover, :focus-within')
      )
        return
      tooltip?.hidePopover()
    }, 80)
  }

  $effect(() => {
    if (!trigger || !tooltip) return
    return setupAnchorPopover({
      trigger,
      popover: tooltip,
      anchor: 'below-end',
      onOpenChange: value => {
        open = value
        if (!value && openTimer === undefined) {
          detachScrollDismiss()
        }
      },
    })
  })
  $effect(() => () => {
    clearTimeout(openTimer)
    clearTimeout(closeTimer)
    detachScrollDismiss()
  })
</script>

<span
  bind:this={trigger}
  class="breakdown-segment"
  style:flex={part.count}
  style:--part-color={part.color}
  role="img"
  aria-label={`${part.label}: ${part.count.toLocaleString()} ${unit}${part.count === 1 ? '' : 's'}`}
  aria-describedby={open ? tooltipID : undefined}
  onpointerenter={show}
  onpointerleave={scheduleClose}
>
  <span class="breakdown-segment__fill" aria-hidden="true"></span>
</span>
<div
  bind:this={tooltip}
  id={tooltipID}
  popover="auto"
  role="tooltip"
  class="anchor-popover anchor-popover--anchored breakdown-tooltip"
  onpointerenter={keepOpen}
  onpointerleave={scheduleClose}
  onfocusout={scheduleClose}
>
  <span class="flex min-w-0 items-center gap-2">
    <span
      class="size-2 shrink-0 rounded-full"
      style:background-color={part.color}
      aria-hidden="true"
    ></span>
    <span class="breakdown-tooltip__label">{part.label}</span>
    <span class="shrink-0 text-subtle tabular-nums">
      [{part.count.toLocaleString()}]
    </span>
  </span>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .breakdown-tooltip {
    @apply overflow-y-auto px-3 py-2 font-normal;
    max-width: calc(100vw - 1rem);
    pointer-events: auto;
    overscroll-behavior: contain;
  }
  .breakdown-tooltip__label {
    min-width: 0;
    overflow-wrap: anywhere;
  }
</style>
