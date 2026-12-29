<script module lang="ts">
  export type ChartAxisOption<V extends string = string> = {
    readonly id: V
    readonly label: string
    readonly disabled?: boolean
    readonly hint?: string
    readonly helpText?: string
  }

  export type ChartAxisSecondaryGroup<S extends string = string> = {
    readonly label: string
    readonly value: S
    readonly options: readonly ChartAxisOption<S>[]
    readonly onChange: (next: S) => void
  }

  export function estimateChartAxisControlWidth(
    label: string,
    interactive: boolean
  ): number {
    const trimmed = label.trim()
    return Math.ceil(trimmed.length * 6.8 + (interactive ? 36 : 0))
  }

  export function measureAxisControlWidth(
    node: HTMLElement,
    report: (width: number) => void
  ) {
    let frame: number | undefined
    let previous = 0
    let disposed = false

    function measure() {
      frame = undefined
      if (disposed) return
      const width = Math.ceil(node.getBoundingClientRect().width)
      if (width > 0 && width !== previous) {
        previous = width
        report(width)
      }
    }

    function schedule() {
      if (!disposed && frame === undefined)
        frame = requestAnimationFrame(measure)
    }

    const resize = new ResizeObserver(schedule)
    resize.observe(node)
    document.fonts?.addEventListener('loadingdone', schedule)
    void document.fonts?.ready.then(schedule)
    schedule()

    return {
      destroy() {
        disposed = true
        if (frame !== undefined) cancelAnimationFrame(frame)
        resize.disconnect()
        document.fonts?.removeEventListener('loadingdone', schedule)
      },
    }
  }
</script>

<script
  lang="ts"
  generics="V extends string = string, S extends string = string"
>
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ArrowDown01Icon } from '@hugeicons/core-free-icons'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import FilterPopover from '@/components/shared/Toolbar/FilterPopover.svelte'
  import type { PopoverAnchor } from '@/components/shared/utils/anchor-popover'

  type Props<V extends string = string, S extends string = string> = {
    label: string
    value?: V
    options?: readonly ChartAxisOption<V>[]
    onChange?: (next: V) => void
    secondaryGroup?: ChartAxisSecondaryGroup<S>
    anchor?: PopoverAnchor
    menuMinWidth?: string
    bare?: boolean
    class?: string
  }

  let {
    label,
    value,
    options = [],
    onChange,
    secondaryGroup,
    anchor = 'inward',
    menuMinWidth = '10rem',
    bare = false,
    class: className = '',
  }: Props<V, S> = $props()

  let hasPrimaryChoices = $derived(options.length > 1 && onChange !== undefined)
  let hasSecondaryChoices = $derived(
    secondaryGroup !== undefined && secondaryGroup.options.length > 0
  )
  let isInteractive = $derived(hasPrimaryChoices || hasSecondaryChoices)
</script>

{#if !isInteractive}
  <span class={['chart-axis-control__static', className]}>
    {label}
  </span>
{:else}
  <FilterPopover
    {label}
    {anchor}
    showHeader={false}
    focusSelected={true}
    triggerClass={`chart-axis-control__trigger${bare ? ' chart-axis-control__trigger--bare' : ''} ${className}`.trim()}
    popoverClass="chart-axis-control__menu"
  >
    {#snippet indicator(open)}
      <HugeiconsIcon
        icon={ArrowDown01Icon}
        size={13}
        strokeWidth={1.75}
        class="popover-indicator shrink-0 {open
          ? 'popover-indicator--open'
          : ''}"
        aria-hidden="true"
      />
    {/snippet}

    {#snippet children(close)}
      {#snippet optionItem(
        option: ChartAxisOption,
        selected: boolean,
        onSelect: () => void
      )}
        <FilterOption
          {selected}
          disabled={option.disabled}
          description={option.helpText}
          onclick={() => {
            onSelect()
            close()
          }}
        >
          <span class="chart-axis-control__option-stack">
            <span class="chart-axis-control__option-main">
              <span>{option.label}</span>
            </span>
            {#if option.hint}
              <span class="chart-axis-control__hint">{option.hint}</span>
            {/if}
          </span>
        </FilterOption>
      {/snippet}

      <div class="chart-axis-control__popover" style:min-width={menuMinWidth}>
        {#if hasPrimaryChoices && onChange}
          <div class="filter-options chart-axis-control__options">
            {#each options as option (option.id)}
              {@render optionItem(option, value === option.id, () =>
                onChange(option.id)
              )}
            {/each}
          </div>
        {/if}

        {#if secondaryGroup && secondaryGroup.options.length > 0}
          {#if hasPrimaryChoices}
            <div class="separator my-1" role="separator"></div>
          {/if}
          <div class="chart-axis-control__group-label">
            {secondaryGroup.label}
          </div>
          <div
            class="filter-options chart-axis-control__options"
            role="group"
            aria-label={secondaryGroup.label}
          >
            {#each secondaryGroup.options as secOption (secOption.id)}
              {@render optionItem(
                secOption,
                secondaryGroup.value === secOption.id,
                () => secondaryGroup.onChange(secOption.id)
              )}
            {/each}
          </div>
        {/if}
      </div>
    {/snippet}
  </FilterPopover>
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  .chart-axis-control__static {
    @apply inline-flex items-center px-0 font-normal whitespace-nowrap select-none;
    height: 1.5rem;
    font-size: 0.75rem;
    line-height: 1rem;
    color: var(--color-subtle);
  }

  :global(.chart-axis-control__trigger) {
    @apply inline-flex cursor-pointer items-center gap-1 rounded-full border-0 font-normal whitespace-nowrap transition-colors;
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

  :global(.chart-axis-control__trigger--bare) {
    background-color: transparent;
  }

  :global(.chart-axis-control__trigger:hover) {
    background-color: var(--color-highlight-low);
    color: var(--color-base-content);
  }

  :global(.chart-axis-control__trigger[aria-expanded='true']) {
    background-color: var(--color-highlight-med);
    color: var(--color-base-content);
  }

  :global(.anchor-popover.chart-axis-control__menu) {
    width: max-content;
    min-width: 11.5rem;
    max-width: min(17rem, calc(100vw - 1.5rem));
    padding: 0.375rem;
  }

  :global(.chart-axis-control__menu .filter-option) {
    padding: 0.375rem 0.625rem;
    gap: 0.75rem;
    align-items: center;
  }

  .chart-axis-control__popover {
    @apply grid min-w-0;
    gap: 0.125rem;
  }

  .chart-axis-control__options {
    @apply min-w-0;
    gap: 0.125rem;
  }

  .chart-axis-control__group-label {
    @apply px-2.5 pt-0.5 pb-0.5 text-xs font-normal select-none;
    line-height: 1rem;
    color: var(--color-subtle);
  }

  .chart-axis-control__option-stack {
    @apply flex min-w-0 flex-col items-start gap-0.5;
  }

  .chart-axis-control__option-main {
    @apply inline-flex items-center leading-snug;
  }

  .chart-axis-control__hint {
    @apply text-xs leading-tight;
    color: var(--color-subtle);
  }
</style>
