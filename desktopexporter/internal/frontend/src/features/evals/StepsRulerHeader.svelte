<script lang="ts">
  import type { StepsRulerAxis } from './eval-steps'

  type Props = {
    axis: StepsRulerAxis
    direction?: 'asc' | 'desc'
    onclick: () => void
  }

  let { axis, direction, onclick }: Props = $props()
</script>

<button type="button" class="steps-ruler-header" aria-label="Steps" {onclick}>
  <span class="steps-ruler-header__track" aria-hidden="true">
    {#each axis.ticks as tick, idx (tick.value)}
      <span
        class="steps-ruler-header__tick"
        class:steps-ruler-header__tick--start={idx === 0}
        class:steps-ruler-header__tick--end={idx === axis.ticks.length - 1}
        style:left={`${tick.offsetPercent}%`}
      >
        <span class="steps-ruler-header__label">{tick.label}</span>
      </span>
    {/each}
  </span>
  {#if direction}
    <span class="steps-ruler-header__sort" aria-hidden="true">
      {direction === 'asc' ? '↑' : '↓'}
    </span>
  {/if}
</button>

<style lang="postcss">
  @reference "../../app.css";

  .steps-ruler-header {
    @apply relative block w-full min-w-0 cursor-pointer rounded-sm border-0 bg-transparent p-0 font-normal focus-visible:outline-2 focus-visible:outline-primary;
    --steps-count-gutter: 2.375rem;
    height: var(--table-header-h, 2.5rem);
    min-height: var(--signal-card-row-h);
  }

  .steps-ruler-header__track {
    position: absolute;
    top: 0;
    bottom: 0;
    left: 0;
    right: var(--steps-count-gutter);
    min-width: 0;
  }

  .steps-ruler-header__tick {
    @apply absolute bottom-0 h-full;
  }

  .steps-ruler-header__tick::after {
    content: '';
    position: absolute;
    bottom: 0;
    left: 0;
    width: 1px;
    height: 4px;
    background: var(--color-muted);
    opacity: 0.35;
    pointer-events: none;
  }

  .steps-ruler-header__tick--end::after {
    transform: translateX(-100%);
  }

  .steps-ruler-header__label {
    @apply absolute text-xs font-normal tracking-normal whitespace-nowrap tabular-nums;
    top: 50%;
    left: 0;
    transform: translate(-50%, -50%);
    color: var(--table-heading-color);
    text-align: center;
  }

  .steps-ruler-header__tick--start .steps-ruler-header__label {
    left: 0;
    transform: translateY(-50%);
    text-align: left;
  }

  .steps-ruler-header__sort {
    @apply pointer-events-none absolute right-0 top-1/2 -translate-y-1/2 text-sm font-normal;
    color: var(--color-subtle);
  }
</style>
