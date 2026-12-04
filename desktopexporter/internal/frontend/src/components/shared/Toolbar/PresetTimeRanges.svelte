<script lang="ts">
  import { tick } from 'svelte'
  import { HugeiconsIcon, type IconSvgElement } from '@hugeicons/svelte'
  import { Clock01Icon, Database01Icon } from '@hugeicons/core-free-icons'
  import {
    getTimeContext,
    TIME_RANGE_PRESETS,
    type PresetAnchor,
  } from '@/contexts/time-context.svelte'

  const ANCHOR_OPTIONS = [
    { id: 'now', label: 'Relative to now', icon: Clock01Icon },
    { id: 'latest', label: 'Relative to latest data', icon: Database01Icon },
  ] as const satisfies readonly {
    id: PresetAnchor
    label: string
    icon: IconSvgElement
  }[]

  const ctx = getTimeContext()
  let anchorGroup = $state<HTMLDivElement | null>(null)
  const selectedIndex = $derived(
    TIME_RANGE_PRESETS.findIndex(preset =>
      preset.durationMs === undefined
        ? ctx.selection.type === 'all'
        : ctx.selection.type === 'preset' &&
          ctx.selection.durationMs === preset.durationMs
    )
  )

  function applyPreset(preset: (typeof TIME_RANGE_PRESETS)[number]) {
    ctx.setSelection(
      preset.durationMs === undefined
        ? { type: 'all' }
        : { type: 'preset', durationMs: preset.durationMs }
    )
  }

  async function handleAnchorKeydown(event: KeyboardEvent) {
    const currentIndex = ANCHOR_OPTIONS.findIndex(
      option => option.id === ctx.presetAnchor
    )
    let nextIndex = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (currentIndex + 1) % ANCHOR_OPTIONS.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex =
        (currentIndex - 1 + ANCHOR_OPTIONS.length) % ANCHOR_OPTIONS.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = ANCHOR_OPTIONS.length - 1
    } else {
      return
    }
    event.preventDefault()
    const nextOption = ANCHOR_OPTIONS[nextIndex]
    if (!nextOption) return
    ctx.setPresetAnchor(nextOption.id)
    await tick()
    const buttons =
      anchorGroup?.querySelectorAll<HTMLButtonElement>('[role="radio"]')
    buttons?.[nextIndex]?.focus()
  }
</script>

<div class="presets-header-row">
  <div
    class="preset-time-ranges header-tabs min-w-0 flex-1"
    style:--header-tab-count={TIME_RANGE_PRESETS.length}
    style:--header-control-padding="0.25rem"
    role="toolbar"
    aria-label="Time range presets"
  >
    {#each TIME_RANGE_PRESETS as preset, index (preset.label)}
      <button
        type="button"
        class="btn btn-xs header-tab min-w-0 w-full tabular-nums"
        aria-pressed={selectedIndex === index}
        aria-label={preset.label === 'All'
          ? 'All time'
          : `Last ${preset.label}`}
        onclick={() => applyPreset(preset)}
      >
        {preset.shortLabel}
      </button>
    {/each}
  </div>

  <span class="h-5 w-px shrink-0 presets-header-row__divider" aria-hidden="true"
  ></span>

  <div
    bind:this={anchorGroup}
    class="inline-flex shrink-0 items-center gap-0.5"
    role="radiogroup"
    aria-label="Preset reference point"
    tabindex="-1"
    onkeydown={event => void handleAnchorKeydown(event)}
  >
    {#each ANCHOR_OPTIONS as option (option.id)}
      {@const checked = ctx.presetAnchor === option.id}
      <button
        type="button"
        role="radio"
        class="item-state header-icon-button inward-tooltip"
        aria-label={option.label}
        data-tip={option.label}
        aria-checked={checked}
        tabindex={checked ? 0 : -1}
        onclick={() => ctx.setPresetAnchor(option.id)}
      >
        <HugeiconsIcon
          icon={option.icon}
          size={17}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      </button>
    {/each}
  </div>
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .presets-header-row {
    @apply flex min-w-0 items-center gap-2;
    padding-right: 1px;
  }

  .presets-header-row__divider {
    background: var(--color-border);
  }

  .header-icon-button[aria-checked='true'] {
    color: var(--color-primary);
  }

  /* Overflow-safe tooltip inside .anchor-popover (which clips overflow: hidden in app.css). */
  .inward-tooltip {
    position: relative;
  }

  .inward-tooltip[data-tip]::before {
    content: attr(data-tip) / '';
    position: absolute;
    top: calc(100% + 0.375rem);
    right: 0;
    left: auto;
    z-index: 60;
    white-space: nowrap;
    pointer-events: none;
    opacity: 0;
    padding: 0.25rem 0.5rem;
    border-radius: var(--radius-field);
    background: var(--color-base-100);
    border: 1px solid var(--color-border);
    color: var(--color-base-content);
    box-shadow: var(--popover-shadow);
    font-size: var(--text-base);
    line-height: var(--text-base--line-height);
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
    transition-delay: 0s;
  }

  .inward-tooltip[data-tip]:where(:hover, :focus-visible)::before {
    opacity: 1;
    transition-delay: var(--tooltip-show-delay);
  }
</style>
