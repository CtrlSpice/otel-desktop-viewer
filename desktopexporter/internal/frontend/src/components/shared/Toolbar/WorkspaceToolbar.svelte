<script lang="ts">
  import type { Snippet } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { LiveStreaming02Icon, RefreshIcon } from '@hugeicons/core-free-icons'
  import PrimaryNavigation from './PrimaryNavigation.svelte'
  import DateTimeFilter from './DateTimeFilter.svelte'
  import SearchBar from '../Search/SearchBar.svelte'
  import PaneHeader from '../Layout/PaneHeader.svelte'
  import SettingsButton from './SettingsButton.svelte'
  import IconButton from '../IconButton.svelte'
  import { getNavigationCounts } from '@/contexts/navigation-counts.svelte'
  import { getDataChanges } from '@/contexts/data-changes.svelte'
  import { getTimeContextOptional } from '@/contexts/time-context.svelte'

  const totals = getNavigationCounts()
  const changes = getDataChanges()
  const time = getTimeContextOptional()

  $effect(() => {
    if (
      changes?.live &&
      time &&
      (time.selection.type === 'custom' ||
        time.selection.type === 'recent' ||
        time.presetAnchor === 'latest')
    ) {
      changes.setLive(false)
    }
  })

  let {
    search,
    controls,
    navigationLeading,
    navigationTrailing,
    onRefresh,
    refreshPulse = false,
    refreshAsideTip = '',
    hideTimeFilter = false,
  }: {
    search?: Snippet
    controls?: Snippet
    navigationLeading?: Snippet
    navigationTrailing?: Snippet
    onRefresh?: () => void
    refreshPulse?: boolean
    refreshAsideTip?: string
    hideTimeFilter?: boolean
  } = $props()

  const refreshLabel = $derived(
    refreshPulse && refreshAsideTip ? `Refresh: ${refreshAsideTip}` : 'Refresh'
  )
</script>

<header
  class="workspace-toolbar-header relative z-30 shrink-0 bg-base-100 text-sm"
  aria-label="Workspace navigation and search"
>
  <PaneHeader mode="toolbar" rounded={false} ariaLabel="Workspace controls">
    {#snippet right()}
      <div class="workspace-toolbar">
        <div class="workspace-toolbar__identity">
          <div class="workspace-toolbar__leading">
            {@render navigationLeading?.()}
          </div>
          <div class="workspace-toolbar__navigation">
            <PrimaryNavigation counts={totals?.counts} />
          </div>
        </div>
        <div
          class="workspace-toolbar__data-controls"
          role="group"
          aria-label="Data controls"
        >
          {#if controls}{@render controls()}{/if}
          <div style:display={controls || hideTimeFilter ? 'none' : 'contents'}>
            <DateTimeFilter />
          </div>
          {#if changes && onRefresh}
            <div class="indicator indicator--circle shrink-0">
              <IconButton
                label="Live"
                class="shrink-0"
                aria-pressed={changes.live}
                tooltip={changes.live
                  ? changes.connected
                    ? 'Pause Live updates'
                    : 'Live · reconnecting'
                  : 'Start Live updates'}
                onclick={() => {
                  if (!changes.live) {
                    const snapped = time?.snapToLiveWindow() ?? false
                    changes.setLive(true, { refresh: !snapped })
                    if (snapped) void totals?.refresh()
                  } else {
                    changes.setLive(false)
                  }
                }}
              >
                <HugeiconsIcon
                  icon={LiveStreaming02Icon}
                  size={17}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              </IconButton>
              {#if changes.live}
                <span
                  class="indicator-item indicator-bottom status pointer-events-none"
                  class:status-primary={changes.connected}
                  aria-hidden="true"
                ></span>
              {/if}
            </div>
          {/if}
          {#if onRefresh || search}
            <div class="indicator indicator--circle shrink-0">
              <IconButton
                label={refreshLabel}
                disabled={!onRefresh}
                onclick={onRefresh}
              >
                <HugeiconsIcon
                  icon={RefreshIcon}
                  size={17}
                  strokeWidth={1.5}
                  aria-hidden="true"
                />
              </IconButton>
              {#if refreshPulse}
                <span
                  class="indicator-item indicator-bottom status status-primary pointer-events-none"
                  aria-hidden="true"
                ></span>
                <span class="sr-only" role="status">
                  {refreshAsideTip || 'New data'}
                </span>
              {/if}
            </div>
          {/if}
          <div class="workspace-toolbar__search">
            <SearchBar {search} />
          </div>
        </div>
        <div class="workspace-toolbar__actions">
          <SettingsButton />
          {@render navigationTrailing?.()}
        </div>
      </div>
    {/snippet}
  </PaneHeader>
</header>

<style lang="postcss">
  @reference "../../../app.css";

  .workspace-toolbar-header > :global(.pane-header) {
    --pane-header-bg: var(--color-base-100);
  }

  .workspace-toolbar {
    @apply grid w-full min-w-0 items-center;
    grid-template-columns: minmax(0, 1fr) max-content max-content;
    column-gap: var(--layout-gap);
    row-gap: var(--header-gap);
  }

  .workspace-toolbar__data-controls {
    @apply flex min-w-0 items-center;
    gap: var(--header-gap);
  }

  .workspace-toolbar__identity {
    @apply flex min-w-0 items-center gap-2;
  }

  .workspace-toolbar__leading,
  .workspace-toolbar__actions {
    @apply flex items-center;
  }

  .workspace-toolbar__leading {
    @apply shrink-0 gap-1;
  }

  .workspace-toolbar__leading:empty {
    display: none;
  }

  .workspace-toolbar__actions {
    @apply flex-wrap justify-end gap-2;
  }

  .workspace-toolbar__navigation {
    @apply flex min-w-0 justify-start;
  }

  .workspace-toolbar__search {
    @apply flex min-w-0;
    width: clamp(16rem, 24vw, 28rem);
  }

  @media (max-width: 79.999rem) {
    .workspace-toolbar {
      grid-template-columns: minmax(0, 1fr) max-content;
    }
    .workspace-toolbar__identity {
      grid-column: 1 / -1;
    }
    .workspace-toolbar__search {
      flex: 1;
      width: 0;
    }
  }

  @media (max-width: 47.999rem) {
    .workspace-toolbar {
      grid-template-columns: minmax(0, 1fr);
    }
    .workspace-toolbar__data-controls {
      flex-wrap: wrap;
    }
    .workspace-toolbar__search {
      flex-basis: 100%;
    }
    .workspace-toolbar__actions {
      grid-column: 1 / -1;
    }
  }
</style>
