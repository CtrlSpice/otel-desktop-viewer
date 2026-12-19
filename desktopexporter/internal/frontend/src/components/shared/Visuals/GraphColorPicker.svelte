<script lang="ts">
  import type { Snippet } from 'svelte'
  import 'vanilla-colorful/hex-color-picker.js'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { RefreshIcon } from '@hugeicons/core-free-icons'
  import { graphColorOverrides } from '@/state/graph-color-overrides.svelte'
  import { graphInkFamily } from '@/utils/colours/graph-ink-family'
  import FilterPopover from '../Toolbar/FilterPopover.svelte'
  import type { PopoverAnchor } from '../utils/anchor-popover'

  let {
    scope,
    identity,
    label,
    color,
    compact = false,
    anchor = 'below-end',
    tooltipPosition = 'left',
    glyph,
  }: {
    scope: string
    identity: string
    label: string
    color: string
    compact?: boolean
    anchor?: PopoverAnchor
    tooltipPosition?: 'left' | 'right' | 'top' | 'bottom'
    glyph?: Snippet<[string]>
  } = $props()

  const override = $derived(graphColorOverrides.get(scope, identity))
  const selected = $derived(override?.color ?? color)
  const family = $derived(graphInkFamily(selected, override?.id))
  let hex = $state('')
  let input = $state<HTMLInputElement>()
  $effect(() => {
    hex = selected
  })

  function choose(value: string) {
    graphColorOverrides.set(scope, identity, value)
  }
</script>

<FilterPopover
  {label}
  {anchor}
  compact
  role="dialog"
  showHeader={false}
  popoverClass="graph-colour-popover"
  triggerClass={`series-colour-edit header-icon-button tooltip tooltip-${tooltipPosition} ${compact ? 'series-colour-edit--compact' : ''}`}
  onOpenChange={open => {
    if (open) {
      hex = selected
      input?.focus({ preventScroll: true })
    }
  }}
>
  {#snippet icon()}
    {#if glyph}
      {@render glyph(selected)}
    {:else}
      <span
        class="size-2 shrink-0 rounded-full"
        style:background-color={selected}
        aria-hidden="true"
      ></span>
    {/if}
  {/snippet}
  {#snippet children()}
    <div class="graph-colour-picker">
      <hex-color-picker
        color={selected}
        oncolor-changed={(event: CustomEvent<{ value: string }>) =>
          choose(event.detail.value)}
      ></hex-color-picker>
      <div class="flex items-center gap-2">
        <label
          class="flex min-w-0 flex-1 items-center gap-2 text-sm text-subtle"
        >
          Hex
          <input
            bind:this={input}
            class="input input-sm h-8 min-h-0 min-w-0 w-full rounded-full px-3.5 py-0 font-sans text-sm text-base-content"
            aria-label="Colour value"
            type="text"
            spellcheck={false}
            maxlength={7}
            pattern="#[0-9a-fA-F]{6}"
            bind:value={hex}
            oninput={event => {
              const value = event.currentTarget.value
              if (/^#[0-9a-fA-F]{6}$/.test(value)) choose(value)
            }}
            onblur={() => {
              hex = selected
            }}
          />
        </label>
        <button
          type="button"
          class="header-icon-button tooltip tooltip-left"
          aria-label={`Reset ${label.toLowerCase()} to automatic`}
          data-tip="Reset to automatic colour"
          disabled={!override}
          onclick={() => {
            graphColorOverrides.set(scope, identity, null)
            input?.focus({ preventScroll: true })
          }}
        >
          <HugeiconsIcon
            icon={RefreshIcon}
            size={16}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </button>
      </div>
      <div
        class="graph-colour-picker__swatches"
        role="group"
        aria-label={`${family.ink.name} ink shades`}
      >
        {#each family.ink.swatches as swatch (swatch.id)}
          <button
            type="button"
            class="header-icon-button tooltip tooltip-top"
            aria-label={`${family.ink.name} shade ${swatch.shade}`}
            data-tip={`${family.ink.name} · ${swatch.shade}`}
            aria-pressed={selected.toLowerCase() === swatch.color}
            onclick={() => choose(swatch.id)}
          >
            <span
              class="size-2 shrink-0 rounded-full"
              style:background-color={swatch.color}
              aria-hidden="true"
            ></span>
          </button>
        {/each}
      </div>
    </div>
  {/snippet}
</FilterPopover>

<style lang="postcss">
  @reference '../../../app.css';
  :global(.anchor-popover.graph-colour-popover) {
    min-width: 0;
    width: max-content;
  }
  .graph-colour-picker {
    @apply flex flex-col gap-4 py-2;
    width: min(16rem, calc(100vw - 3rem));
  }
  .graph-colour-picker__swatches {
    @apply flex justify-between;
  }
  hex-color-picker {
    width: 100%;
    height: 11rem;
    gap: 1rem;
  }
  hex-color-picker::part(saturation) {
    border-bottom: 0;
    border-radius: var(--radius-lg);
  }
  hex-color-picker::part(hue) {
    flex: 0 0 0.75rem;
    border-radius: calc(infinity * 1px);
  }
  hex-color-picker::part(saturation-pointer),
  hex-color-picker::part(hue-pointer) {
    width: 16px;
    height: 16px;
  }
  :global(.series-colour-edit--compact) {
    width: 24px;
    height: 24px;
  }
</style>
