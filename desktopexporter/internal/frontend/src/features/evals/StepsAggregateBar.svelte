<script lang="ts">
  import SpanBar from '@/components/shared/Visuals/SpanBar.svelte'
  import type { StepsAggregateSegment } from './eval-steps'
  import { floatingTooltip } from './floating-tooltip'
  import './eval-steps.css'

  type Props = {
    segments: readonly StepsAggregateSegment[]
    barRatio: number
    contiguous?: boolean
    groupLabel?: string
    onSelectSegment?: (segmentID: string) => void
  }

  let {
    segments,
    barRatio,
    contiguous = false,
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
      class:eval-steps-bar--contiguous={contiguous}
      role="group"
      aria-label={groupLabel}
    >
      {#each segments as seg, idx (seg.id)}
        {@const breakLeft =
          contiguous &&
          idx > 0 &&
          (seg.hasError || Boolean(segments[idx - 1]?.hasError))}
        {@const roundLeft =
          !contiguous ||
          idx === 0 ||
          seg.hasError ||
          Boolean(segments[idx - 1]?.hasError)}
        {@const roundRight =
          !contiguous ||
          idx === segments.length - 1 ||
          seg.hasError ||
          Boolean(segments[idx + 1]?.hasError)}
        <button
          type="button"
          class="eval-steps-bar__seg"
          class:eval-steps-bar__seg--error={seg.hasError}
          class:eval-steps-bar__seg--break-left={breakLeft}
          class:eval-steps-bar__seg--round-left={roundLeft}
          class:eval-steps-bar__seg--round-right={roundRight}
          data-steps-segment-id={seg.id}
          style:flex={`${Math.max(1, seg.stepCount)} 1 ${seg.hasError ? 8 : 4}px`}
          style:--bar-color={seg.color}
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
        >
          <SpanBar offsetPercent={0} widthPercent={100} />
        </button>
      {/each}
    </div>
  </div>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .eval-steps-bar {
    --waterfall-bar-height: 0.5rem;
    display: flex;
    align-items: center;
    gap: 2px;
    width: 100%;
    min-width: max-content;
    height: var(--table-row-h, 2.25rem);
  }

  .eval-steps-bar--contiguous {
    gap: 0;
  }

  .eval-steps-bar__seg {
    position: relative;
    display: block;
    height: var(--waterfall-bar-height, 0.5rem);
    min-width: 4px;
    padding: 0;
    border: 0;
    border-radius: 9999px;
    background: transparent;
    cursor: pointer;
  }

  .eval-steps-bar__seg--error {
    min-width: 8px;
  }

  .eval-steps-bar--contiguous .eval-steps-bar__seg,
  .eval-steps-bar--contiguous .eval-steps-bar__seg :global(.span-bar) {
    border-radius: 0;
  }

  .eval-steps-bar--contiguous .eval-steps-bar__seg--break-left {
    margin-left: 2px;
  }

  .eval-steps-bar--contiguous .eval-steps-bar__seg--round-left,
  .eval-steps-bar--contiguous
    .eval-steps-bar__seg--round-left
    :global(.span-bar) {
    border-top-left-radius: 9999px;
    border-bottom-left-radius: 9999px;
  }

  .eval-steps-bar--contiguous .eval-steps-bar__seg--round-right,
  .eval-steps-bar--contiguous
    .eval-steps-bar__seg--round-right
    :global(.span-bar) {
    border-top-right-radius: 9999px;
    border-bottom-right-radius: 9999px;
  }

  .eval-steps-bar__seg::before {
    content: '';
    position: absolute;
    inset-block: -6px;
    inset-inline: -1px;
  }

  .eval-steps-bar__seg:focus {
    outline: none;
  }

  .eval-steps-bar__seg:focus-visible {
    z-index: 2;
    outline: 2px solid var(--color-primary);
    outline-offset: 1px;
  }

  @media (hover: hover) {
    .eval-steps-bar__seg:hover :global(.span-bar) {
      filter: brightness(1.18);
    }
  }
</style>
