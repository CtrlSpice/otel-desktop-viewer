<script module lang="ts">
  export type OverviewCompareBaseOption = {
    readonly id: string
    readonly label: string
    readonly color: string
    readonly model?: string | null
  }
</script>

<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowDown01Icon } from '@hugeicons/core-free-icons'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import EvalFamilyIcon from './EvalFamilyIcon.svelte'
  import {
    createPopoverID,
    setupAnchorPopover,
  } from '@/components/shared/utils/anchor-popover'

  type Props = {
    baseRunID: string
    options: readonly OverviewCompareBaseOption[]
    bare?: boolean
    onSelectBase: (runID: string) => void
  }

  let { baseRunID, options, bare = false, onSelectBase }: Props = $props()

  const popoverID = createPopoverID('eval-overview-base')
  let trigger = $state<HTMLButtonElement>()
  let popover = $state<HTMLDivElement>()
  let open = $state(false)

  let currentBase = $derived(
    options.find(option => option.id === baseRunID) ?? options[0] ?? null
  )

  $effect(() => {
    if (!trigger || !popover) return
    return setupAnchorPopover({
      trigger,
      popover,
      anchor: 'inward',
      onOpenChange: value => {
        open = value
        if (value) {
          popover
            ?.querySelector<HTMLButtonElement>(
              '[aria-pressed="true"], [aria-checked="true"]'
            )
            ?.focus({ preventScroll: true })
        }
      },
    })
  })

  function close() {
    popover?.hidePopover()
    trigger?.focus({ preventScroll: true })
  }
</script>

{#if currentBase && options.length >= 2}
  <button
    bind:this={trigger}
    type="button"
    class="eval-overview-base-picker__trigger"
    class:eval-overview-base-picker__trigger--bare={bare}
    aria-label={`Base ${currentBase.label}`}
    aria-expanded={open}
    aria-controls={popoverID}
    popovertarget={popoverID}
  >
    <span class="shrink-0 text-subtle">Base</span>
    <EvalFamilyIcon
      model={currentBase.model}
      color={currentBase.color}
      fallbackDot
      size={13}
    />
    <span class="eval-overview-base-picker__name">{currentBase.label}</span>
    <HugeiconsIcon
      icon={ArrowDown01Icon}
      size={13}
      strokeWidth={1.75}
      class="popover-indicator shrink-0 {open ? 'popover-indicator--open' : ''}"
      aria-hidden="true"
    />
  </button>

  <div
    bind:this={popover}
    id={popoverID}
    popover="auto"
    role="group"
    aria-label="Base run options"
    class="anchor-popover anchor-popover--anchored filter-popover eval-overview-base-picker__popover"
  >
    <div class="eval-overview-base-picker__menu">
      <div class="filter-options eval-overview-base-picker__options">
        {#each options as option (option.id)}
          <FilterOption
            label={option.label}
            selected={option.id === baseRunID}
            onclick={() => {
              onSelectBase(option.id)
              close()
            }}
          >
            <EvalFamilyIcon
              model={option.model}
              color={option.color}
              fallbackDot
              size={13}
            />
            <span class="min-w-0 flex-1 truncate">{option.label}</span>
          </FilterOption>
        {/each}
      </div>
    </div>
  </div>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .eval-overview-base-picker__trigger {
    @apply inline-flex min-w-0 cursor-pointer items-center gap-1 rounded-full border-0 font-normal whitespace-nowrap transition-colors;
    max-width: min(16rem, 42cqi, 100%);
    height: 1.5rem;
    min-height: 1.5rem;
    padding-inline: 0.5rem;
    font-size: 0.75rem;
    line-height: 1rem;
    color: var(--color-base-content);
    background-color: color-mix(
      in srgb,
      var(--color-highlight-low) 65%,
      transparent
    );
  }

  .eval-overview-base-picker__trigger--bare {
    background-color: transparent;
  }

  @media (hover: hover) {
    .eval-overview-base-picker__trigger:hover {
      background-color: var(--color-highlight-low);
      color: var(--color-base-content);
    }
  }

  .eval-overview-base-picker__trigger[aria-expanded='true'],
  .eval-overview-base-picker__trigger:focus-visible {
    background-color: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  .eval-overview-base-picker__name {
    @apply min-w-0 truncate;
  }

  :global(.anchor-popover.eval-overview-base-picker__popover) {
    padding: 0.375rem;
    width: max-content;
    min-width: 12rem;
    max-width: min(19rem, calc(100vw - 1.5rem));
    max-height: min(85vh, calc(100vh - 2rem));
  }

  :global(.eval-overview-base-picker__popover .filter-option) {
    padding: 0.375rem 0.625rem;
    gap: 0.75rem;
    align-items: center;
  }

  .eval-overview-base-picker__menu {
    @apply grid min-w-0;
    gap: 0.125rem;
  }

  .eval-overview-base-picker__options {
    @apply min-w-0;
    gap: 0.125rem;
  }
</style>
