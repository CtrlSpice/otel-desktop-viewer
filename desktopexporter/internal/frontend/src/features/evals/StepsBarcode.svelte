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
    onSelectSlot?: (slot: EvalBarcodeSlot) => void
  }

  let {
    variant,
    stepCount,
    maxSteps,
    steps,
    runColor,
    selectedIndex = null,
    onSelectSlot,
  }: Props = $props()

  let barcode = $derived(
    buildBarcodeSlots(stepCount, maxSteps, steps, variant, selectedIndex)
  )
</script>

{#if barcode.slots.length > 0}
  <div
    class="seg-track"
    class:seg-track--left={variant === 'left'}
    class:seg-track--right={variant === 'right'}
    style:--run-color={runColor}
  >
    {#if variant === 'left'}
      {#each barcode.slots as slot (slot.slotIndex)}
        <button
          type="button"
          class="seg-pill seg-pill--left seg-pill--clickable"
          class:seg-pill--err={slot.hasError}
          aria-label={slot.tooltip}
          use:floatingTooltip={slot.tooltip}
          onclick={event => {
            event.stopPropagation()
            onSelectSlot?.(slot)
          }}
        ></button>
      {/each}
    {:else}
      <div class="seg-span--right" style:--seg-cols={barcode.gridCols}>
        {#each barcode.slots as slot (slot.slotIndex)}
          <button
            type="button"
            class="seg-pill seg-pill--right"
            class:seg-pill--err={slot.hasError}
            class:seg-pill--clickable={Boolean(onSelectSlot)}
            class:seg-pill--selected={slot.selected}
            aria-label={slot.tooltip}
            use:floatingTooltip={slot.tooltip}
            onclick={event => {
              event.stopPropagation()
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
    width: 120px;
    flex: 0 0 120px;
    margin-left: auto;
    height: 10px;
    padding: 1px 2px;
    gap: 1.5px;
    overflow: hidden;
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
    display: block;
    border: 0;
    padding: 0;
    background: color-mix(
      in oklab,
      var(--run-color, var(--color-primary)) 82%,
      var(--color-base-200)
    );
  }

  .seg-pill--left {
    width: 5px;
    flex: 0 0 5px;
    height: 8px;
    border-radius: 2px;
  }

  .seg-pill--right {
    width: 100%;
    height: 9px;
    border-radius: 2px;
  }

  .seg-pill--err {
    background: var(--color-error);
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
