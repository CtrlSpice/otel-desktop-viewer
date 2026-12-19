<script lang="ts">
  import type { Snippet } from 'svelte'
  import DetailStack from '@/components/shared/Detail/DetailStack.svelte'

  let {
    sections = [],
    importContent,
  }: {
    sections?: { id: string; content: Snippet }[]
    importContent?: Snippet
  } = $props()
</script>

<div class="home-sidebar">
  <div class="home-sidebar__stack">
    <DetailStack
      label="Home sections"
      storageKey="home-services"
      defaultWeights={{
        Services: 0.85,
        'Ingestion issues': 0.15,
      }}
      {sections}
    />
  </div>
  {#if importContent}
    <div class="home-sidebar__import">
      {@render importContent()}
    </div>
  {/if}
</div>

<style lang="postcss">
  @reference '../../app.css';
  .home-sidebar {
    @apply flex h-full min-h-0 min-w-0 flex-col gap-3 pb-3;
    padding-inline-start: var(--layout-gap);
  }
  .home-sidebar__stack {
    @apply flex min-h-0 flex-1 flex-col;
  }
  .home-sidebar__import {
    @apply flex min-h-20 shrink-0;
  }
</style>
