<script lang="ts">
  import type { EvalStep } from '@/types/eval-types'
  import { buildBarcodeSlots, type EvalBarcodeSlot } from './eval-steps'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'

  type Props = {
    variant: 'left' | 'right'
    stepCount: number
    maxSteps: number
    steps: readonly EvalStep[]
    runColor: string
    selectedIndex?: number | null
    matchedStepIDs?: ReadonlySet<string> | null
    groupLabel?: string
    onSelectSlot?: (slot: EvalBarcodeSlot) => void
  }

  let {
    variant,
    stepCount,
    maxSteps,
    steps,
    runColor,
    selectedIndex = null,
    matchedStepIDs = null,
    groupLabel = 'Step timeline',
    onSelectSlot,
  }: Props = $props()

  let trackEl = $state<HTMLDivElement | null>(null)
  let focusedSlotIndex = $state<number>(0)

  let barcode = $derived(
    buildBarcodeSlots(
      stepCount,
      maxSteps,
      steps,
      variant,
      selectedIndex,
      matchedStepIDs
    )
  )

  let activeTabSlotIndex = $derived.by(() => {
    if (barcode.slots.length === 0) return 0
    const selectedIdx = barcode.slots.findIndex(slot => slot.selected)
    if (selectedIdx >= 0) return selectedIdx
    if (focusedSlotIndex >= 0 && focusedSlotIndex < barcode.slots.length) {
      return focusedSlotIndex
    }
    return 0
  })

  function handleSlotKeydown(event: KeyboardEvent, currentIdx: number) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
      return
    }
    const total = barcode.slots.length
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

{#if barcode.slots.length > 0}
  <div
    bind:this={trackEl}
    class="seg-track"
    class:seg-track--left={variant === 'left'}
    class:seg-track--right={variant === 'right'}
    role="group"
    aria-label={groupLabel}
    style:--run-color={runColor}
    style:--seg-cols={variant === 'left' ? barcode.gridCols : undefined}
  >
    {#if variant === 'left'}
      {#each barcode.slots as slot, idx (slot.slotIndex)}
        <button
          type="button"
          class="seg-pill seg-pill--left seg-pill--clickable"
          class:seg-pill--model={!slot.hasError && slot.kind === 'model'}
          class:seg-pill--tool={!slot.hasError && slot.kind === 'tool'}
          class:seg-pill--unknown={!slot.hasError && slot.kind === 'unknown'}
          class:seg-pill--err={slot.hasError}
          class:seg-pill--err-muted={Boolean(slot.dimError)}
          tabindex={idx === activeTabSlotIndex ? 0 : -1}
          aria-label={slot.tooltip}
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
    {:else}
      <div class="seg-span--right" style:--seg-cols={barcode.gridCols}>
        {#each barcode.slots as slot, idx (slot.slotIndex)}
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
    width: 100%;
    max-width: none;
    min-width: 0;
    margin-left: 0;
    height: 12px;
    padding: 0;
    border-radius: 0;
    background: transparent;
    display: grid;
    grid-template-columns: repeat(var(--seg-cols, 1), minmax(0, 1fr));
    gap: 1.5px;
    align-items: center;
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
    background: color-mix(
      in oklab,
      var(--run-color, var(--color-primary)) 82%,
      var(--color-base-200)
    );
  }

  .seg-pill--clickable::before {
    content: '';
    position: absolute;
    inset-block: -6px;
    inset-inline: 0;
  }

  .seg-pill--left {
    width: 100%;
    min-width: 0;
    height: 7px;
    border-radius: 2px;
  }

  .seg-pill--model {
    height: 10px;
    background: color-mix(
      in oklab,
      var(--run-color, var(--color-primary)) 88%,
      var(--color-base-200)
    );
  }

  .seg-pill--tool {
    height: 5px;
    background: color-mix(
      in oklab,
      var(--run-color, var(--color-primary)) 68%,
      var(--color-base-200)
    );
  }

  .seg-pill--unknown {
    height: 7px;
    background: color-mix(
      in oklab,
      var(--run-color, var(--color-primary)) 78%,
      var(--color-base-200)
    );
  }

  .seg-pill--right {
    width: 100%;
    height: 9px;
    border-radius: 2px;
  }

  .seg-pill--err {
    background: var(--color-error);
  }

  .seg-pill--left.seg-pill--err {
    height: 10px;
  }

  .seg-pill--err-muted {
    opacity: 0.45;
  }

  .seg-pill:focus {
    outline: none;
  }

  .seg-pill:focus-visible {
    outline: 1.5px solid var(--color-base-content);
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
    z-index: 2;
  }
</style>
