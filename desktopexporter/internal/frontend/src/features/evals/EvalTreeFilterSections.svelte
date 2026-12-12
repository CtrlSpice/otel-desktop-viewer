<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Tag01Icon } from '@hugeicons/core-free-icons'
  import FieldGroup from '@/components/shared/Detail/FieldGroup.svelte'
  import FilterOption from '@/components/shared/Toolbar/FilterOption.svelte'
  import ListFilter from '@/components/shared/Search/ListFilter.svelte'
  import type { EvalStoredFacet, EvalTagFacet } from '@/types/eval-types'
  import {
    decodeStoredFacetKey,
    encodeStoredFacetKey,
    type EvalLocalAnnotationFacets,
  } from './eval-annotations'

  let {
    localFacets,
    storedFacets,
    selectedLocalTags,
    filterHasNote,
    filterUntagged,
    selectedStoredFacets,
    resetNonce = 0,
    onToggleLocalTag,
    onToggleHasNote,
    onToggleUntagged,
    onToggleStoredFacet,
  }: {
    localFacets: EvalLocalAnnotationFacets
    storedFacets: readonly EvalStoredFacet[]
    selectedLocalTags: ReadonlySet<string>
    filterHasNote: boolean
    filterUntagged: boolean
    selectedStoredFacets: ReadonlySet<string>
    resetNonce?: number
    onToggleLocalTag: (tag: string) => void
    onToggleHasNote: () => void
    onToggleUntagged: () => void
    onToggleStoredFacet: (encodedKey: string) => void
  } = $props()

  let localTagSearch = $state('')
  let metadataSearch = $state('')

  $effect(() => {
    void resetNonce
    localTagSearch = ''
    metadataSearch = ''
  })

  const showLocalSection = $derived(
    localFacets.hasAnyAnnotations ||
      selectedLocalTags.size > 0 ||
      filterHasNote ||
      filterUntagged
  )

  const localTagItems = $derived.by((): readonly EvalTagFacet[] => {
    const byTag = new Map<string, EvalTagFacet>()
    for (const facet of localFacets.tags) {
      byTag.set(facet.tag, facet)
    }
    for (const selected of selectedLocalTags) {
      if (!byTag.has(selected)) {
        byTag.set(selected, { tag: selected, count: 0 })
      }
    }
    return [...byTag.values()]
  })

  const showHasNoteOption = $derived(
    localFacets.hasNoteCount > 0 || filterHasNote
  )
  const showUntaggedOption = $derived(
    localFacets.untaggedCount > 0 || filterUntagged
  )

  const totalLocalOptionCount = $derived(
    localTagItems.length +
      (showHasNoteOption ? 1 : 0) +
      (showUntaggedOption ? 1 : 0)
  )

  const localTagQuery = $derived(localTagSearch.trim().toLowerCase())

  const visibleLocalTags = $derived.by((): readonly EvalTagFacet[] => {
    if (!localTagQuery) return localTagItems
    const out: EvalTagFacet[] = []
    for (const item of localTagItems) {
      if (item.tag.toLowerCase().includes(localTagQuery)) {
        out.push(item)
      }
    }
    return out
  })

  const visibleHasNoteOption = $derived(
    showHasNoteOption && (!localTagQuery || 'has note'.includes(localTagQuery))
  )

  const visibleUntaggedOption = $derived(
    showUntaggedOption && (!localTagQuery || 'untagged'.includes(localTagQuery))
  )

  const metadataItems = $derived.by((): readonly EvalStoredFacet[] => {
    const byEncoded = new Map<string, EvalStoredFacet>()
    for (const facet of storedFacets) {
      byEncoded.set(encodeStoredFacetKey(facet.key, facet.value), facet)
    }
    for (const encoded of selectedStoredFacets) {
      if (byEncoded.has(encoded)) continue
      const parsed = decodeStoredFacetKey(encoded)
      if (!parsed) continue
      byEncoded.set(encoded, { key: parsed.key, value: parsed.value, count: 0 })
    }
    return [...byEncoded.values()]
  })

  const showMetadataSection = $derived(
    metadataItems.length > 0 || selectedStoredFacets.size > 0
  )

  const metadataQuery = $derived(metadataSearch.trim().toLowerCase())

  const visibleMetadataItems = $derived.by((): readonly EvalStoredFacet[] => {
    if (!metadataQuery) return metadataItems
    const out: EvalStoredFacet[] = []
    for (const item of metadataItems) {
      const label = `${item.key}: ${item.value}`.toLowerCase()
      if (label.includes(metadataQuery)) {
        out.push(item)
      }
    }
    return out
  })
</script>

{#if showLocalSection}
  <span class="separator" aria-hidden="true"></span>
  {#if totalLocalOptionCount > 6}
    <ListFilter
      label="Find local tags"
      placeholder="Find tags…"
      bind:value={localTagSearch}
    >
      {#snippet children(filterToggle, filterField)}
        <FieldGroup label="Local tags" bare>
          {#snippet headerAction()}
            <span class="min-w-0 flex-1">Local tags</span>
            {@render filterToggle()}
          {/snippet}
          {@render filterField()}
          <div
            class="filter-options"
            role="group"
            aria-label="Local tags options"
          >
            {#each visibleLocalTags as facet (facet.tag)}
              <FilterOption
                label={`Local tag ${facet.tag} [${facet.count}]`}
                selected={selectedLocalTags.has(facet.tag)}
                onclick={() => onToggleLocalTag(facet.tag)}
              >
                <HugeiconsIcon
                  icon={Tag01Icon}
                  size={14}
                  strokeWidth={1.6}
                  class="shrink-0 text-subtle"
                  aria-hidden="true"
                />
                <span class="min-w-0 truncate">{facet.tag}</span>
                <span class="shrink-0 tabular-nums text-subtle">
                  [{facet.count}]
                </span>
              </FilterOption>
            {/each}
            {#if visibleHasNoteOption}
              <FilterOption
                label={`Has note [${localFacets.hasNoteCount}]`}
                selected={filterHasNote}
                onclick={onToggleHasNote}
              >
                <span class="min-w-0 truncate text-subtle">has note</span>
                <span class="shrink-0 tabular-nums text-subtle">
                  [{localFacets.hasNoteCount}]
                </span>
              </FilterOption>
            {/if}
            {#if visibleUntaggedOption}
              <FilterOption
                label={`Untagged [${localFacets.untaggedCount}]`}
                selected={filterUntagged}
                onclick={onToggleUntagged}
              >
                <span class="min-w-0 truncate text-subtle">untagged</span>
                <span class="shrink-0 tabular-nums text-subtle">
                  [{localFacets.untaggedCount}]
                </span>
              </FilterOption>
            {/if}
            {#if visibleLocalTags.length === 0 && !visibleHasNoteOption && !visibleUntaggedOption}
              <p class="filter-hint">No matching local tags.</p>
            {/if}
          </div>
        </FieldGroup>
      {/snippet}
    </ListFilter>
  {:else}
    <FieldGroup label="Local tags" bare>
      <div class="filter-options" role="group" aria-label="Local tags options">
        {#each localTagItems as facet (facet.tag)}
          <FilterOption
            label={`Local tag ${facet.tag} [${facet.count}]`}
            selected={selectedLocalTags.has(facet.tag)}
            onclick={() => onToggleLocalTag(facet.tag)}
          >
            <HugeiconsIcon
              icon={Tag01Icon}
              size={14}
              strokeWidth={1.6}
              class="shrink-0 text-subtle"
              aria-hidden="true"
            />
            <span class="min-w-0 truncate">{facet.tag}</span>
            <span class="shrink-0 tabular-nums text-subtle">
              [{facet.count}]
            </span>
          </FilterOption>
        {/each}
        {#if showHasNoteOption}
          <FilterOption
            label={`Has note [${localFacets.hasNoteCount}]`}
            selected={filterHasNote}
            onclick={onToggleHasNote}
          >
            <span class="min-w-0 truncate text-subtle">has note</span>
            <span class="shrink-0 tabular-nums text-subtle">
              [{localFacets.hasNoteCount}]
            </span>
          </FilterOption>
        {/if}
        {#if showUntaggedOption}
          <FilterOption
            label={`Untagged [${localFacets.untaggedCount}]`}
            selected={filterUntagged}
            onclick={onToggleUntagged}
          >
            <span class="min-w-0 truncate text-subtle">untagged</span>
            <span class="shrink-0 tabular-nums text-subtle">
              [{localFacets.untaggedCount}]
            </span>
          </FilterOption>
        {/if}
      </div>
    </FieldGroup>
  {/if}
{/if}

{#if showMetadataSection}
  <span class="separator" aria-hidden="true"></span>
  {#if metadataItems.length > 6}
    <ListFilter
      label="Find metadata"
      placeholder="Find metadata…"
      bind:value={metadataSearch}
    >
      {#snippet children(filterToggle, filterField)}
        <FieldGroup label="Metadata" bare>
          {#snippet headerAction()}
            <span class="min-w-0 flex-1">Metadata</span>
            {@render filterToggle()}
          {/snippet}
          {@render filterField()}
          <div
            class="filter-options"
            role="group"
            aria-label="Metadata options"
          >
            {#each visibleMetadataItems as facet (`${facet.key}\0${facet.value}`)}
              {@const encodedKey = encodeStoredFacetKey(facet.key, facet.value)}
              <FilterOption
                label={`${facet.key}: ${facet.value} [${facet.count}]`}
                selected={selectedStoredFacets.has(encodedKey)}
                onclick={() => onToggleStoredFacet(encodedKey)}
              >
                <span class="min-w-0 truncate">
                  <span class="text-subtle">{facet.key}:</span>
                  {facet.value}
                </span>
                <span class="shrink-0 tabular-nums text-subtle">
                  [{facet.count}]
                </span>
              </FilterOption>
            {:else}
              <p class="filter-hint">No matching metadata.</p>
            {/each}
          </div>
        </FieldGroup>
      {/snippet}
    </ListFilter>
  {:else}
    <FieldGroup label="Metadata" bare>
      <div class="filter-options" role="group" aria-label="Metadata options">
        {#each metadataItems as facet (`${facet.key}\0${facet.value}`)}
          {@const encodedKey = encodeStoredFacetKey(facet.key, facet.value)}
          <FilterOption
            label={`${facet.key}: ${facet.value} [${facet.count}]`}
            selected={selectedStoredFacets.has(encodedKey)}
            onclick={() => onToggleStoredFacet(encodedKey)}
          >
            <span class="min-w-0 truncate">
              <span class="text-subtle">{facet.key}:</span>
              {facet.value}
            </span>
            <span class="shrink-0 tabular-nums text-subtle">
              [{facet.count}]
            </span>
          </FilterOption>
        {/each}
      </div>
    </FieldGroup>
  {/if}
{/if}

<style lang="postcss">
  @reference "../../app.css";

  .filter-hint {
    @apply my-2 px-2 text-sm;
    color: var(--color-subtle);
  }
</style>
