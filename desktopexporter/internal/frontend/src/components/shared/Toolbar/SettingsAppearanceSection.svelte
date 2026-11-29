<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    ComputerIcon,
    FlowerIcon,
    Leaf02Icon,
    Moon02Icon,
    SnowflakeIcon,
    Sun03Icon,
  } from '@hugeicons/core-free-icons'
  import FilterOption from './FilterOption.svelte'
  import {
    setThemeMode,
    setThemeSeason,
    themeModeSignal,
    themeSeasonSignal,
  } from '@/state/theme.svelte'
  import { SEASONS, type Season, type ThemeMode } from '@/themes'

  const baseID = $props.id()
  const modeLabelID = `${baseID}-mode-label`
  const seasonHeadingID = `${baseID}-season-heading`

  const SEASON_ICONS: Record<Season, typeof FlowerIcon> = {
    haru: FlowerIcon,
    natsu: Sun03Icon,
    aki: Leaf02Icon,
    fuyu: SnowflakeIcon,
  }

  const MODES: ReadonlyArray<{
    id: ThemeMode
    label: string
    icon: typeof ComputerIcon
  }> = [
    { id: 'system', label: 'System', icon: ComputerIcon },
    { id: 'light', label: 'Day', icon: Sun03Icon },
    { id: 'dark', label: 'Night', icon: Moon02Icon },
  ]

  let modeGroup = $state<HTMLDivElement | null>(null)

  const mode = $derived(themeModeSignal.value)
  const season = $derived(themeSeasonSignal.value)

  function handleModeKeydown(event: KeyboardEvent) {
    const currentIndex = MODES.findIndex(item => item.id === mode)
    let nextIndex = -1
    if (event.key === 'ArrowRight' || event.key === 'ArrowDown') {
      nextIndex = (currentIndex + 1) % MODES.length
    } else if (event.key === 'ArrowLeft' || event.key === 'ArrowUp') {
      nextIndex = (currentIndex - 1 + MODES.length) % MODES.length
    } else if (event.key === 'Home') {
      nextIndex = 0
    } else if (event.key === 'End') {
      nextIndex = MODES.length - 1
    } else {
      return
    }
    event.preventDefault()
    const nextMode = MODES[nextIndex]
    if (!nextMode) return
    setThemeMode(nextMode.id)
    const buttons =
      modeGroup?.querySelectorAll<HTMLButtonElement>('[role="radio"]')
    buttons?.[nextIndex]?.focus()
  }
</script>

<section class="settings-appearance" aria-label="Appearance">
  <div class="settings-appearance__mode">
    <span id={modeLabelID} class="settings-appearance__mode-label">Mode</span>
    <div
      bind:this={modeGroup}
      role="radiogroup"
      aria-labelledby={modeLabelID}
      tabindex="-1"
      class="header-tabs settings-appearance__mode-tabs"
      style:--header-tab-count={MODES.length}
      onkeydown={handleModeKeydown}
    >
      {#each MODES as option (option.id)}
        {@const checked = mode === option.id}
        <button
          type="button"
          role="radio"
          class="btn btn-xs header-tab settings-appearance__mode-tab"
          aria-checked={checked}
          tabindex={checked ? 0 : -1}
          onclick={() => setThemeMode(option.id)}
        >
          <span class="header-tab__icon shrink-0">
            <HugeiconsIcon
              icon={option.icon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
          </span>
          <span>{option.label}</span>
        </button>
      {/each}
    </div>
  </div>

  <div class="settings-appearance__group">
    <h3 id={seasonHeadingID} class="settings-appearance__heading">Season</h3>
    <ul class="filter-options" aria-label="Season">
      {#each SEASONS as item (item.id)}
        <li>
          <FilterOption
            class="settings-appearance__option"
            selected={season === item.id}
            onclick={() => setThemeSeason(item.id)}
          >
            <HugeiconsIcon
              icon={SEASON_ICONS[item.id]}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
            <span>{item.name}</span>
          </FilterOption>
        </li>
      {/each}
    </ul>
  </div>
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-appearance {
    @apply flex min-w-0 flex-col gap-4;
  }

  .settings-appearance__mode {
    @apply flex min-w-0 items-center justify-between gap-3;
    min-height: 2.125rem;
  }

  .settings-appearance__mode-label {
    @apply text-sm font-normal whitespace-nowrap text-subtle;
    padding-left: 13px;
  }

  .settings-appearance__mode-tabs {
    min-width: 0;
  }

  .settings-appearance__group {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-appearance__heading {
    @apply text-sm font-normal text-base-content;
    padding-left: 13px;
  }

  .settings-appearance :global(.settings-appearance__option) {
    padding-inline: 13px;
  }

  @container (width < 26rem) {
    .settings-appearance__mode {
      @apply flex-col items-stretch gap-2;
    }

    .settings-appearance__mode-tabs {
      width: 100%;
    }
  }
</style>
