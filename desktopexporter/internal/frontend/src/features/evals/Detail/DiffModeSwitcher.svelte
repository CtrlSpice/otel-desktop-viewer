<script lang="ts">
  import { tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    FileDiffIcon,
    FileTextIcon,
    LayoutTwoColumnIcon,
  } from '@hugeicons/core-free-icons'
  import type { DiffMode } from './eval-diff'

  type Props = {
    mode: DiffMode
    label?: string
    onchange: (mode: DiffMode) => void
  }

  const OPTIONS: readonly {
    readonly id: DiffMode
    readonly label: string
    readonly tooltip: string
    readonly icon: typeof FileTextIcon
  }[] = [
    {
      id: 'read',
      label: 'Read',
      tooltip: 'Read',
      icon: FileTextIcon,
    },
    {
      id: 'unified',
      label: 'Unified diff',
      tooltip: 'Unified diff',
      icon: FileDiffIcon,
    },
    {
      id: 'split',
      label: 'Split diff',
      tooltip: 'Split diff',
      icon: LayoutTwoColumnIcon,
    },
  ]

  let { mode, label = 'Diff view mode', onchange }: Props = $props()
  let groupEl = $state<HTMLDivElement | null>(null)

  async function handleKeydown(event: KeyboardEvent) {
    const idx = OPTIONS.findIndex(opt => opt.id === mode)
    const currentIndex = idx === -1 ? 0 : idx
    let nextIndex = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (currentIndex + 1) % OPTIONS.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex = (currentIndex - 1 + OPTIONS.length) % OPTIONS.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = OPTIONS.length - 1
    } else {
      return
    }
    event.preventDefault()
    const next = OPTIONS[nextIndex]
    if (!next) return
    onchange(next.id)
    await tick()
    const radios =
      groupEl?.querySelectorAll<HTMLButtonElement>('[role="radio"]')
    radios?.[nextIndex]?.focus()
  }
</script>

<div
  bind:this={groupEl}
  class="diff-mode-switcher"
  role="radiogroup"
  aria-label={label}
  tabindex="-1"
  onkeydown={event => void handleKeydown(event)}
>
  {#each OPTIONS as opt (opt.id)}
    {@const checked = mode === opt.id}
    <button
      type="button"
      role="radio"
      class="diff-mode-switcher__option tooltip tooltip-bottom"
      aria-label={opt.label}
      aria-checked={checked}
      tabindex={checked ? 0 : -1}
      data-tip={opt.tooltip}
      onclick={() => onchange(opt.id)}
    >
      <span class="flex shrink-0">
        <HugeiconsIcon
          icon={opt.icon}
          size={15}
          strokeWidth={1.5}
          aria-hidden="true"
        />
      </span>
    </button>
  {/each}
</div>

<style lang="postcss">
  @reference "../../../app.css";

  .diff-mode-switcher {
    @apply inline-grid shrink-0 grid-cols-3 items-center;
    gap: var(--control-icon-gap);
  }

  .diff-mode-switcher__option {
    @apply inline-flex cursor-pointer items-center justify-center rounded-full border-0 bg-transparent p-0 transition-colors;
    width: var(--control-target-size);
    min-width: var(--control-target-size);
    height: var(--control-target-size);
    min-height: var(--control-target-size);
    color: var(--color-base-content);
    box-shadow: none;
  }

  .diff-mode-switcher__option[aria-checked='true'] {
    background: var(--item-selected-bg);
    color: var(--color-primary);
  }

  @media (hover: hover) {
    .diff-mode-switcher__option:hover:not([aria-checked='true']) {
      background-color: var(--item-hover-bg);
    }
  }
</style>
