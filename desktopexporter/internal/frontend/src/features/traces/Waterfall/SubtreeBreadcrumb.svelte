<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ChevronLeftIcon, ChevronRightIcon } from '@hugeicons/core-free-icons'
  import {
    createPopoverID,
    setupAnchorPopover,
  } from '@/components/shared/utils/anchor-popover'
  import type { WaterfallSpanNode as SpanNode } from '@/types/api-types'

  let {
    ancestors,
    onSelect,
  }: {
    ancestors: SpanNode[]
    onSelect: (spanID: string | null) => void
  } = $props()

  const popoverID = createPopoverID('subtree-ancestors')
  let triggerEl = $state<HTMLButtonElement | null>(null)
  let popoverEl = $state<HTMLDivElement | null>(null)
  let open = $state(false)

  let first = $derived(ancestors[0] ?? null)
  let collapsed = $derived(ancestors.length >= 4)
  let hidden = $derived(collapsed ? ancestors.slice(1, -1) : [])
  let trailing = $derived(collapsed ? ancestors.slice(-1) : ancestors.slice(1))
  let hiddenTitle = $derived(hidden.map(node => node.spanData.name).join(' › '))

  $effect(() => {
    const trigger = triggerEl
    const popover = popoverEl
    if (!trigger || !popover) return
    return setupAnchorPopover({
      trigger,
      popover,
      anchor: 'inward',
      onOpenChange: next => {
        open = next
        if (next) {
          popover
            .querySelector<HTMLButtonElement>('button')
            ?.focus({ preventScroll: true })
        }
      },
    })
  })

  function ancestorTitle(node: SpanNode): string {
    return node.depth === 0
      ? `${node.spanData.name} (return to full trace)`
      : node.spanData.name
  }

  function selectAncestor(node: SpanNode) {
    popoverEl?.hidePopover()
    onSelect(node.depth === 0 ? null : node.spanData.spanID)
  }
</script>

{#snippet caret()}
  <span class="subtree-breadcrumb__caret" aria-hidden="true">
    <HugeiconsIcon
      icon={ChevronRightIcon}
      size={14}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </span>
{/snippet}

<nav class="subtree-breadcrumb" aria-label="Focused span ancestry">
  {#if !first}
    <button
      type="button"
      class="subtree-breadcrumb__link"
      title="Return to full trace"
      onclick={() => onSelect(null)}
    >
      <HugeiconsIcon
        icon={ChevronLeftIcon}
        size={14}
        strokeWidth={1.5}
        class="shrink-0"
        aria-hidden="true"
      />
      <span class="truncate">Full trace</span>
    </button>
  {:else if ancestors.length === 1}
    <button
      type="button"
      class="subtree-breadcrumb__link"
      title={ancestorTitle(first)}
      onclick={() => selectAncestor(first)}
    >
      <HugeiconsIcon
        icon={ChevronLeftIcon}
        size={14}
        strokeWidth={1.5}
        class="shrink-0"
        aria-hidden="true"
      />
      <span class="truncate">{first.spanData.name}</span>
    </button>
  {:else}
    <button
      type="button"
      class="subtree-breadcrumb__link"
      title={ancestorTitle(first)}
      onclick={() => selectAncestor(first)}
    >
      <span class="truncate">{first.spanData.name}</span>
    </button>
    {#if hidden.length > 0}
      {@render caret()}
      <button
        bind:this={triggerEl}
        type="button"
        class="subtree-breadcrumb__ellipsis"
        popovertarget={popoverID}
        aria-expanded={open}
        aria-label={hidden.length === 1
          ? 'Show 1 hidden ancestor'
          : `Show ${hidden.length} hidden ancestors`}
        title={hiddenTitle}
      >
        …
      </button>
      <div
        bind:this={popoverEl}
        id={popoverID}
        popover="auto"
        class="anchor-popover anchor-popover--anchored subtree-breadcrumb__popover"
        role="group"
        aria-label="Hidden ancestors"
      >
        {#each hidden as node (node.spanData.spanID)}
          <button
            type="button"
            class="item-state item-state--menu subtree-breadcrumb__menu-item"
            title={node.spanData.name}
            onclick={() => selectAncestor(node)}
          >
            {node.spanData.name}
          </button>
        {/each}
      </div>
    {/if}
    {#each trailing as node (node.spanData.spanID)}
      {@render caret()}
      <button
        type="button"
        class="subtree-breadcrumb__link"
        title={ancestorTitle(node)}
        onclick={() => selectAncestor(node)}
      >
        <span class="truncate">{node.spanData.name}</span>
      </button>
    {/each}
  {/if}
</nav>

<style lang="postcss">
  @reference "../../../app.css";

  .subtree-breadcrumb {
    @apply flex min-w-0 w-full items-center gap-0.5 overflow-hidden text-sm font-normal leading-normal;
  }

  .subtree-breadcrumb__link,
  .subtree-breadcrumb__ellipsis {
    @apply inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent px-1 py-0 text-left text-sm font-normal leading-normal transition-colors;
    border-radius: var(--radius-field);
    color: var(--color-subtle);
  }

  .subtree-breadcrumb__link {
    @apply min-w-0 max-w-64;
  }

  .subtree-breadcrumb__ellipsis {
    @apply shrink-0 px-1.5;
  }

  .subtree-breadcrumb__link:hover,
  .subtree-breadcrumb__link:focus-visible,
  .subtree-breadcrumb__ellipsis:hover,
  .subtree-breadcrumb__ellipsis:focus-visible,
  .subtree-breadcrumb__ellipsis[aria-expanded='true'] {
    color: var(--color-base-content);
    background-color: var(--item-hover-bg);
  }

  .subtree-breadcrumb__caret {
    @apply inline-flex shrink-0 items-center;
    color: var(--color-subtle);
  }

  .subtree-breadcrumb__popover {
    @apply gap-1 p-2;
    width: 16rem;
    max-width: calc(100vw - 1.5rem);
    max-height: min(85vh, calc(100vh - 2rem));
    overflow-y: auto;
  }

  .subtree-breadcrumb__menu-item {
    @apply block w-full cursor-pointer truncate px-3 py-2 text-left font-sans text-sm font-normal text-base-content;
  }
</style>
