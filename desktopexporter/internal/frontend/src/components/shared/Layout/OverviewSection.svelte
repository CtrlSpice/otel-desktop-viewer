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
    padding-top: var(--layout-gap);
    padding-bottom: 0;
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

  @media (prefers-reduced-motion: reduce) {
    .overview-section {
      animation: none;
    }
  }

  .overview-section__grid {
    @apply flex w-full min-w-0 flex-col gap-1.5;
  }

  .overview-section__summary {
    @apply w-full min-w-0;
  }

  .overview-section__chart {
    @apply w-full min-w-0;
  }
</style>
