<script lang="ts">
  import type { EvalStep } from '@/types/eval-types'
  import {
    buildBarcodeSlots,
    buildPhaseCapsules,
    resolveClickedErrorTickIndex,
    type EvalBarcodeSlot,
    type EvalPhaseCapsule,
    type StepsErrorTick,
  } from './eval-steps'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'

  type Props = {
    variant: 'left' | 'right'
    stepCount: number
    maxSteps: number
    steps: readonly EvalStep[]
    runColor: string
    turnCount?: number
    turnMask?: string
    selectedIndex?: number | null
    matchedStepIDs?: ReadonlySet<string> | null
    unhydratedErrorOrders?: readonly number[]
    matchedUnhydratedErrorOrders?: ReadonlySet<number> | null
    hasErrorFallback?: boolean
    groupLabel?: string
    onSelectSlot?: (
      slot: EvalBarcodeSlot | EvalPhaseCapsule,
      errorTick?: StepsErrorTick
    ) => void
  }

  let {
    variant,
    stepCount,
    maxSteps,
    steps,
    runColor,
    turnCount,
    turnMask,
    selectedIndex = null,
    matchedStepIDs = null,
    unhydratedErrorOrders = [],
    matchedUnhydratedErrorOrders = null,
    hasErrorFallback = false,
    groupLabel = 'Step timeline',
    onSelectSlot,
  }: Props = $props()

  let trackEl = $state<HTMLDivElement | null>(null)
  let focusedSlotIndex = $state<number>(0)

  let phaseCapsules = $derived(
    variant === 'left'
      ? buildPhaseCapsules({
          turnCount,
          turnMask,
          stepCount,
          steps,
          selectedIndex,
          matchedStepIDs,
          unhydratedErrorOrders,
          matchedErrorOrders: matchedUnhydratedErrorOrders,
          hasErrorFallback,
        })
      : []
  )

  let rightBarcode = $derived(
    variant === 'right'
      ? buildBarcodeSlots(
          stepCount,
          maxSteps,
          steps,
          'right',
          selectedIndex,
          matchedStepIDs,
          {
            unhydratedErrorOrders,
            matchedErrorOrders: matchedUnhydratedErrorOrders,
            hasErrorFallback,
          }
        )
      : { gridCols: 40, slots: [] }
  )

  let activeItems = $derived(
    variant === 'left' ? phaseCapsules : rightBarcode.slots
  )

  let activeTabSlotIndex = $derived.by(() => {
    if (activeItems.length === 0) return 0
    const selectedIdx = activeItems.findIndex(item => item.selected)
    if (selectedIdx >= 0) return selectedIdx
    if (focusedSlotIndex >= 0 && focusedSlotIndex < activeItems.length) {
      return focusedSlotIndex
    }
    return 0
  })

  function handleSlotKeydown(event: KeyboardEvent, currentIdx: number) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
      return
    }
    const total = activeItems.length
    if (total === 0) return
    event.preventDefault()
    event.stopPropagation()
    const nextIdx =
      event.key === 'Home'
        ? 0
        : event.key === 'End'
          ? total - 1
          : event.key === 'ArrowLeft'
            ? Math.max(0, currentIdx - 1)
            : Math.min(total - 1, currentIdx + 1)
    focusedSlotIndex = nextIdx
    trackEl
      ?.querySelectorAll<HTMLButtonElement>('button.seg-pill')
      [nextIdx]?.focus()
  }
</script>

{#if activeItems.length > 0}
  <div
    bind:this={trackEl}
    class="seg-track"
    class:seg-track--left={variant === 'left'}
    class:seg-track--right={variant === 'right'}
    role="group"
    aria-label={groupLabel}
    style:--run-color={runColor}
  >
    {#if variant === 'left'}
      {#each phaseCapsules as capsule, idx (capsule.slotIndex)}
        {@const isMixedError =
          capsule.kind === 'error' &&
          Boolean(capsule.errorTicks && capsule.errorTicks.length > 0)}
        <button
          type="button"
          class="seg-pill seg-pill--left seg-pill--clickable phase-capsule"
          class:phase-capsule--tool={capsule.kind === 'tool'}
          class:phase-capsule--error={capsule.kind === 'error'}
          class:phase-capsule--mixed-error={isMixedError}
          class:seg-pill--err={capsule.hasError}
          class:seg-pill--err-muted={Boolean(capsule.dimError)}
          class:seg-pill--selected={capsule.selected}
          style:flex={`${Math.max(1, capsule.turnCount)} 1 0%`}
          tabindex={idx === activeTabSlotIndex ? 0 : -1}
          aria-label={capsule.tooltip}
          use:floatingTooltip={capsule.tooltip}
          onfocus={() => {
            focusedSlotIndex = idx
          }}
          onkeydown={event => handleSlotKeydown(event, idx)}
          onclick={event => {
            event.stopPropagation()
            focusedSlotIndex = idx
            const tickIdx = resolveClickedErrorTickIndex(
              event,
              event.currentTarget
            )
            const clickedTick =
              Number.isInteger(tickIdx) && capsule.errorTicks
                ? capsule.errorTicks[tickIdx]
                : undefined
            if (clickedTick) onSelectSlot?.(capsule, clickedTick)
            else onSelectSlot?.(capsule)
          }}
        >
          {#if isMixedError}
            <span class="eval-steps-bar__ticks" aria-hidden="true">
              {#each capsule.errorTicks! as tick, tickIdx}
                <span
                  class="eval-steps-bar__tick"
                  class:eval-steps-bar__tick--dimmed={Boolean(tick.dimmed)}
                  data-error-tick-index={tickIdx}
                  style:--tick-left={`${tick.offsetPercent}%`}
                  style:--tick-width={`${tick.widthPercent}%`}
                ></span>
              {/each}
            </span>
          {/if}
        </button>
      {/each}
    {:else}
      <div class="seg-span--right" style:--seg-cols={rightBarcode.gridCols}>
        {#each rightBarcode.slots as slot, idx (slot.slotIndex)}
          <button
            type="button"
            class="seg-pill seg-pill--right"
            class:seg-pill--err={slot.hasError}
            class:seg-pill--err-muted={Boolean(slot.dimError)}
            class:seg-pill--clickable={Boolean(onSelectSlot)}
            class:seg-pill--selected={slot.selected}
            tabindex={idx === activeTabSlotIndex ? 0 : -1}
            aria-label={slot.tooltip}
            aria-pressed={onSelectSlot ? slot.selected : undefined}
            use:floatingTooltip={slot.tooltip}
            onfocus={() => {
              focusedSlotIndex = idx
            }}
            onkeydown={event => handleSlotKeydown(event, idx)}
            onclick={event => {
              event.stopPropagation()
              focusedSlotIndex = idx
              onSelectSlot?.(slot)
            }}
          ></button>
        {/each}
      </div>
    {/if}
  </div>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .seg-track {
    width: 100%;
    border-radius: 9999px;
    background: var(--color-base-200);
    display: flex;
    align-items: center;
  }

  .seg-track--left {
    position: relative;
    width: 100%;
    max-width: none;
    min-width: 0;
    margin-left: 0;
    height: 8px;
    padding: 0;
    border-radius: 9999px;
    background: transparent;
    display: flex;
    align-items: center;
    gap: 0;
    overflow: visible;
  }

  .seg-track--right {
    height: 11px;
    padding: 1px 2px;
    margin-top: 0.125rem;
    overflow: visible;
  }

  .seg-span--right {
    width: 100%;
    height: 9px;
    display: grid;
    grid-template-columns: repeat(var(--seg-cols, 60), minmax(0, 1fr));
    gap: 1.5px;
    align-items: center;
  }

  .seg-pill {
    position: relative;
    display: block;
    border: 0;
    padding: 0;
    background-color: var(--run-color, var(--color-primary));
  }

  .seg-pill--clickable::before {
    content: '';
    position: absolute;
    inset-block: -6px;
    inset-inline: 0;
  }

  .seg-pill--left {
    height: 8px;
  }

  .phase-capsule {
    position: relative;
    z-index: 1;
    box-sizing: border-box;
    min-width: 1px;
    height: 8px;
    border-radius: 0;
  }

  .seg-track--left .phase-capsule:first-child {
    border-top-left-radius: 9999px;
    border-bottom-left-radius: 9999px;
  }

  .seg-track--left .phase-capsule:last-child {
    border-top-right-radius: 9999px;
    border-bottom-right-radius: 9999px;
  }

  .phase-capsule::before {
    inset-block: -6px;
    inset-inline: -2px;
  }

  .phase-capsule--tool {
    background-color: var(--run-color, var(--color-primary));
  }

  .phase-capsule--error {
    z-index: 2;
    min-width: var(--eval-error-tick-min-w, 3px);
    background-color: var(--color-error);
  }

  .seg-track--left .phase-capsule:focus-visible {
    outline-offset: 1px;
  }

  .seg-pill--right {
    width: 100%;
    height: 9px;
    border-radius: 2px;
  }

  .seg-pill--err {
    background-color: var(--color-error);
  }

  .seg-pill--err-muted {
    opacity: 0.45;
  }

  .phase-capsule.phase-capsule--mixed-error {
    background-color: var(--run-color, var(--color-primary));
    opacity: 1;
  }

  .seg-pill:focus {
    outline: none;
  }

  .seg-pill:focus-visible {
    z-index: 3;
    outline: 2px solid var(--color-primary);
    outline-offset: 1px;
  }

  .seg-pill--clickable {
    cursor: pointer;
  }

  .seg-pill--clickable:hover {
    filter: brightness(1.18);
  }

  .seg-pill--selected {
    box-shadow:
      0 0 0 1.5px var(--color-base-100),
      0 0 0 2.75px var(--color-base-content);
    border-radius: 2.5px;
    position: relative;
    z-index: 3;
  }

  .seg-track--left .phase-capsule.seg-pill--selected {
    border-radius: 0;
  }

  .seg-track--left .phase-capsule.seg-pill--selected:first-child {
    border-top-left-radius: 9999px;
    border-bottom-left-radius: 9999px;
  }

  .seg-track--left .phase-capsule.seg-pill--selected:last-child {
    border-top-right-radius: 9999px;
    border-bottom-right-radius: 9999px;
  }
</style>
