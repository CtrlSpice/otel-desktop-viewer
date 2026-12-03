<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Clock01Icon, Database01Icon } from '@hugeicons/core-free-icons'
  import {
    getTimeContext,
    TIME_RANGE_PRESETS,
  } from '@/contexts/time-context.svelte'

  const ctx = getTimeContext()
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
    class="inline-flex shrink-0 items-center gap-0.5"
    role="radiogroup"
    aria-label="Preset reference point"
  >
    <button
      type="button"
      role="radio"
      class="item-state header-icon-button inward-tooltip"
      aria-label="Relative to now"
      data-tip="Relative to now"
      aria-checked={ctx.presetAnchor === 'now'}
      onclick={() => ctx.setPresetAnchor('now')}
    >
      <HugeiconsIcon
        icon={Clock01Icon}
        size={17}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    </button>
    <button
      type="button"
      role="radio"
      class="item-state header-icon-button inward-tooltip"
      aria-label="Relative to latest data"
      data-tip="Relative to latest data"
      aria-checked={ctx.presetAnchor === 'latest'}
      onclick={() => ctx.setPresetAnchor('latest')}
    >
      <HugeiconsIcon
        icon={Database01Icon}
        size={17}
        strokeWidth={1.5}
        aria-hidden="true"
      />
    </button>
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
    content: attr(data-tip);
    position: absolute;
    top: calc(100% + 0.375rem);
    right: 0;
    left: auto;
    z-index: 60;
    white-space: nowrap;
    pointer-events: none;
    opacity: 0;
    padding: 0.25rem 0.5rem;
    border-radius: 0.375rem;
    background: var(--color-base-100);
    border: 1px solid var(--color-border);
    color: var(--color-base-content);
    box-shadow: var(--popover-shadow);
    font-size: var(--text-base);
    line-height: 1.4;
    transition: opacity var(--motion-feedback-duration)
      var(--motion-settle-easing);
  }

  .inward-tooltip[data-tip]:hover::before,
  .inward-tooltip[data-tip]:focus-visible::before {
    opacity: 1;
  }
</style>
