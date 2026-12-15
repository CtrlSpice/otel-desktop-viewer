<script lang="ts">
  import type { StepsAggregateSegment } from './eval-steps'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'

  type Props = {
    segments: readonly StepsAggregateSegment[]
    barRatio: number
    groupLabel?: string
    onSelectSegment?: (segmentID: string) => void
  }

  let {
    segments,
    barRatio,
    groupLabel = 'Step totals breakdown',
    onSelectSegment,
  }: Props = $props()

  let trackEl = $state<HTMLDivElement | null>(null)
  let focusedIdx = $state(0)

  function handleSegmentKeydown(event: KeyboardEvent, currentIdx: number) {
    if (!['ArrowLeft', 'ArrowRight', 'Home', 'End'].includes(event.key)) {
      return
    }
    const total = segments.length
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
    focusedIdx = nextIdx
    trackEl
      ?.querySelectorAll<HTMLButtonElement>('button.eval-steps-bar__seg')
      [nextIdx]?.focus()
  }
</script>

{#if segments.length > 0}
  <div class="eval-steps-bar-box" style:--bar-ratio={barRatio}>
    <div
      bind:this={trackEl}
      class="eval-steps-bar"
      role="group"
      aria-label={groupLabel}
    >
      {#each segments as seg, idx (seg.id)}
        <button
          type="button"
          class="eval-steps-bar__seg"
          class:eval-steps-bar__seg--error={seg.hasError}
          data-steps-segment-id={seg.id}
          style:flex={`${Math.max(1, seg.stepCount)} 1 4px`}
          style:--seg-color={seg.color}
          tabindex={idx === Math.min(focusedIdx, segments.length - 1) ? 0 : -1}
          aria-label={seg.tooltip}
          use:floatingTooltip={seg.tooltip}
          onfocus={() => {
            focusedIdx = idx
          }}
          onkeydown={event => handleSegmentKeydown(event, idx)}
          onclick={event => {
            event.stopPropagation()
            focusedIdx = idx
            onSelectSegment?.(seg.id)
          }}
        ></button>
      {/each}
    </div>
  </div>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .eval-steps-bar {
    display: flex;
    align-items: center;
    gap: 2px;
    width: 100%;
    min-width: max-content;
    height: 16px;
  }

  .eval-steps-bar__seg {
    position: relative;
    display: block;
    height: 8px;
    min-width: 4px;
    padding: 0;
    border: 0;
    border-radius: 9999px;
    background-color: var(--seg-color, var(--color-primary));
    cursor: pointer;
  }

  .eval-steps-bar__seg::before {
    content: '';
    position: absolute;
    inset-block: -7px;
    inset-inline: -1px;
  }

  .eval-steps-bar__seg:focus {
    outline: none;
  }

  .eval-steps-bar__seg:focus-visible {
    outline: 1.5px solid var(--color-base-content);
    outline-offset: 1px;
  }

  @media (hover: hover) {
    .eval-steps-bar__seg:hover {
      filter: brightness(1.18);
    }
  }
</style>
