<script lang="ts">
  import type { Snippet } from 'svelte'

  type Props = {
    open?: boolean
    ariaLabel?: string
    class?: string
    summary?: Snippet
    children?: Snippet
  }

  let {
    open = true,
    ariaLabel = 'Overview',
    class: className,
    summary,
    children,
  }: Props = $props()
</script>

{#if open}
  <section class={['overview-section', className]} aria-label={ariaLabel}>
    {#if summary}
      <div class="overview-section__grid">
        <div class="overview-section__summary">
          {@render summary()}
        </div>
        <div class="overview-section__chart">
          {@render children?.()}
        </div>
      </div>
    {:else}
      {@render children?.()}
    {/if}
  </section>
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  .overview-section {
    @apply shrink-0 rounded-none border-0 bg-base-100;
    padding-inline: var(--layout-gap);
    padding-top: 0.125rem;
    padding-bottom: 0.5rem;
    animation: overview-unfold 160ms var(--panel-motion-easing);
  }

  @keyframes overview-unfold {
    from {
      opacity: 0;
      transform: translateY(-4px);
    }
    to {
      opacity: 1;
      transform: translateY(0);
    }
  }

  :global(.page-layout--routing) .overview-section {
    animation: none;
  }

  @media (prefers-reduced-motion: reduce) {
    .overview-section {
      animation: none;
    }
  }

  .overview-section__grid {
    @apply flex items-stretch gap-5;
  }

  .overview-section__summary {
    @apply flex w-64 shrink-0 flex-col justify-center;
  }

  .overview-section__chart {
    @apply min-w-0 flex-1;
  }

  @media (max-width: 40rem) {
    .overview-section__grid {
      @apply flex-col gap-3;
    }

    .overview-section__summary {
      @apply w-full;
    }
  }
</style>
