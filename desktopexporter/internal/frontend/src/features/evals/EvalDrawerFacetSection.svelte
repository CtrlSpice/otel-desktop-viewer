<script lang="ts">
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import type { EvalRunFacetCount } from './eval-run-filters'

  let {
    label,
    optionPrefix = label,
    searchLabel,
    searchPlaceholder,
    emptyText,
    options,
    selected,
    resetNonce = 0,
    onToggle,
  }: {
    label: string
    optionPrefix?: string
    searchLabel: string
    searchPlaceholder: string
    emptyText: string
    options: readonly EvalRunFacetCount[]
    selected: ReadonlySet<string>
    resetNonce?: number
    onToggle: (value: string) => void
  } = $props()

  let search = $state('')

  $effect(() => {
    void resetNonce
    search = ''
  })

  const visibleOptions = $derived.by((): readonly EvalRunFacetCount[] => {
    const query = search.trim().toLowerCase()
    if (!query) return options
    return options.filter(opt => opt.value.toLowerCase().includes(query))
  })
</script>

{#snippet optionGroup(
  items: readonly EvalRunFacetCount[],
  showEmptyHint: boolean
)}
  <div class="filter-options" role="group" aria-label={`${label} options`}>
    {#each items as opt (opt.value)}
      <FilterOption
        label={`${optionPrefix} ${opt.value} [${opt.count}]`}
        selected={selected.has(opt.value)}
        onclick={() => onToggle(opt.value)}
      >
        <span class="min-w-0 truncate" title={opt.value}>{opt.value}</span>
        <span class="shrink-0 tabular-nums text-subtle">[{opt.count}]</span>
      </FilterOption>
    {:else}
      {#if showEmptyHint}
        <p class="filter-hint">{emptyText}</p>
      {/if}
    {/each}
  </div>
{/snippet}

{#if options.length > 6}
  <ListFilter
    label={searchLabel}
    placeholder={searchPlaceholder}
    bind:value={search}
  >
    {#snippet children(filterToggle, filterField)}
      <FieldGroup {label} bare>
        {#snippet headerAction()}
          <span class="min-w-0 flex-1">{label}</span>
          {@render filterToggle()}
        {/snippet}
        {@render filterField()}
        {@render optionGroup(visibleOptions, true)}
      </FieldGroup>
    {/snippet}
  </ListFilter>
{:else}
  <FieldGroup {label} bare>
    {@render optionGroup(options, false)}
  </FieldGroup>
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }
</style>
