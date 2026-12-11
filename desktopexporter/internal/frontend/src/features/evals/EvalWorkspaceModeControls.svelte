<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { ChartScatterIcon, GitCompareIcon } from '@hugeicons/core-free-icons'

  type Props = {
    mode: 'single' | 'overview' | 'compare'
    stagedCount?: number
    overviewDisabled?: boolean
    compareDisabled?: boolean
    onToggleOverview: () => void
    onToggleCompare: () => void
  }

  let {
    mode,
    stagedCount = 0,
    overviewDisabled = false,
    compareDisabled = false,
    onToggleOverview,
    onToggleCompare,
  }: Props = $props()

  let compareLabel = $derived(
    mode === 'overview' && stagedCount >= 2
      ? `Compare [${stagedCount}]`
      : 'Compare'
  )
</script>

<div
  class="header-choice-controls eval-mode-controls"
  role="group"
  aria-label="Eval view mode"
>
  <button
    type="button"
    class="btn btn-xs chart-header-control eval-mode-toggle"
    aria-pressed={mode === 'overview'}
    disabled={overviewDisabled}
    onclick={onToggleOverview}
  >
    <HugeiconsIcon
      icon={ChartScatterIcon}
      size={15}
      strokeWidth={1.5}
      aria-hidden="true"
    />
    <span>Overview</span>
  </button>
  <button
    type="button"
    class="btn btn-xs chart-header-control eval-mode-toggle"
    aria-pressed={mode === 'compare'}
    disabled={compareDisabled}
    onclick={onToggleCompare}
  >
    <HugeiconsIcon
      icon={GitCompareIcon}
      size={15}
      strokeWidth={1.5}
      aria-hidden="true"
    />
    <span>{compareLabel}</span>
  </button>
</div>

<style lang="postcss">
  @reference "../../app.css";

  .eval-mode-toggle {
    @apply inline-flex items-center gap-1.5 whitespace-nowrap;
  }

  .eval-mode-toggle[aria-pressed='true'] {
    background: var(--item-selected-bg);
    color: var(--color-base-content);
  }

  .eval-mode-toggle[aria-pressed='true'] :global(svg) {
    color: var(--color-primary);
  }
</style>
