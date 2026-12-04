<script lang="ts">
  import { tick, untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Globe02Icon } from '@hugeicons/core-free-icons'
  import FilterInput from '@/components/shared/Search/FilterInput.svelte'
  import {
    getTimeContext,
    selectionToQueryRangeMs,
  } from '@/contexts/time-context.svelte'
  import {
    formatTimezoneLabel,
    getLocalTimezoneName,
    getSupportedTimezones,
    resolveTimezoneName,
  } from '@/utils/time'
  import CustomTimeRange from './CustomTimeRange.svelte'
  import FilterOption from './FilterOption.svelte'

  const ctx = getTimeContext()

  function normalizeTimezoneSearch(value: string): string {
    return value
      .toLocaleLowerCase()
      .replace(/[_/+-]/g, ' ')
      .replace(/\s+/g, ' ')
      .trim()
  }

  const localTimezone = resolveTimezoneName('local')
  const timezoneChoices = [
    {
      name: 'local' as const,
      zone: localTimezone,
      label: `${getLocalTimezoneName()} (Local)`,
    },
    { name: 'UTC' as const, zone: 'UTC', label: 'Coordinated Universal Time' },
    ...getSupportedTimezones()
      .filter(timezone => timezone !== localTimezone)
      .map(name => ({ name, zone: name, label: name })),
  ].sort((a, b) => a.label.localeCompare(b.label))
  let openCalendar = $state<'start' | 'end' | null>('start')
  let timezoneOpen = $state(false)
  let timezoneSearch = $state('')
  let timezoneSummaryEl = $state<HTMLElement>()
  let timezoneFilterInput = $state<HTMLInputElement>()
  let timezoneList: HTMLDivElement | undefined = $state()
  let timezoneReferenceDate = $state(new Date())
  let historicalAbbreviationSearch = $state(new Map<string, string>())
  let historicalAbbreviationLoad: Promise<void> | undefined
  let timezoneOptions = $derived(
    timezoneChoices.map(timezone => {
      const shortLabel = formatTimezoneLabel(
        timezone.name,
        timezoneReferenceDate
      )
      const longLabel = new Intl.DateTimeFormat('en', {
        timeZone: timezone.zone,
        timeZoneName: 'long',
      })
        .formatToParts(timezoneReferenceDate)
        .find(part => part.type === 'timeZoneName')?.value
      return {
        ...timezone,
        shortLabel,
        searchText: normalizeTimezoneSearch(
          [
            timezone.name,
            timezone.zone,
            timezone.label,
            shortLabel,
            longLabel,
            historicalAbbreviationSearch.get(timezone.zone),
          ].join(' ')
        ),
      }
    })
  )
  let filteredTimezones = $derived(
    timezoneOptions.filter(timezone =>
      timezone.searchText.includes(normalizeTimezoneSearch(timezoneSearch))
    )
  )
  let selectedTimezoneLabel = $derived(
    timezoneOptions.find(timezone => timezone.name === ctx.tz)?.label ?? ctx.tz
  )

  function loadHistoricalAbbreviations(): Promise<void> {
    historicalAbbreviationLoad ??= import('moment-timezone').then(
      ({ default: moment }) => {
        historicalAbbreviationSearch = new Map(
          timezoneChoices.map(({ zone }) => [
            zone,
            [...new Set(moment.tz.zone(zone)?.abbrs ?? [])].join(' '),
          ])
        )
      }
    )
    return historicalAbbreviationLoad
  }

  $effect(() => {
    if (openCalendar !== null) {
      timezoneOpen = false
    }
  })

  $effect(() => {
    if (!timezoneOpen) return
    void loadHistoricalAbbreviations()
    timezoneSearch = ''
    const now = Date.now()
    const { endTime } = untrack(() =>
      selectionToQueryRangeMs(ctx.selection, now, {
        presetAnchor: ctx.presetAnchor,
        latestDataMs: ctx.latestDataMs,
      })
    )
    timezoneReferenceDate = new Date(endTime ?? now)
    tick().then(() => {
      timezoneFilterInput?.focus({ preventScroll: true })
      timezoneList
        ?.querySelector<HTMLElement>('[aria-pressed="true"]')
        ?.scrollIntoView?.({ block: 'center', inline: 'nearest' })
    })
  })
</script>

<!-- Shared body: always-visible custom range and timezone group. -->
<CustomTimeRange bind:openCalendar>
  {#snippet beforeApply()}
    <details
      class="timezone-group"
      open={timezoneOpen}
      ontoggle={event => {
        const nextOpen = event.currentTarget.open
        timezoneOpen = nextOpen
        if (nextOpen) {
          openCalendar = null
        }
      }}
    >
      <summary
        bind:this={timezoneSummaryEl}
        class="input-surface timezone-heading"
      >
        <span class="timezone-label">Timezone:</span>
        <span
          class="timezone-summary"
          title={selectedTimezoneLabel}
          aria-live="polite"
        >
          {selectedTimezoneLabel}
        </span>
        <span class="header-icon-button timezone-icon" aria-hidden="true">
          <HugeiconsIcon
            icon={Globe02Icon}
            size={17}
            strokeWidth={1.5}
            aria-hidden="true"
          />
        </span>
      </summary>
      {#if timezoneOpen}
        <div class="timezone-content">
          <FilterInput
            label="Filter timezones"
            placeholder="Filter timezones"
            bind:value={timezoneSearch}
            bind:input={timezoneFilterInput}
            onkeydown={event => {
              if (event.key === 'Enter') {
                event.preventDefault()
              } else if (event.key === 'Escape') {
                event.preventDefault()
                event.stopPropagation()
                if (timezoneSearch) {
                  timezoneSearch = ''
                } else {
                  timezoneOpen = false
                  timezoneSummaryEl?.focus({ preventScroll: true })
                }
              }
            }}
          />
          <div
            class="timezone-list"
            aria-label="Timezone options"
            bind:this={timezoneList}
          >
            {#each filteredTimezones as timezone (timezone.name)}
              <FilterOption
                class="tz-option"
                selected={ctx.tz === timezone.name}
                onclick={() => ctx.setTz(timezone.name)}
              >
                <span class="tz-name">{timezone.label}</span>
                <span class="tz-badge">{timezone.shortLabel}</span>
              </FilterOption>
            {/each}
            {#if filteredTimezones.length === 0}
              <p class="timezone-list__empty">No matching timezones</p>
            {/if}
          </div>
        </div>
      {/if}
    </details>
  {/snippet}
</CustomTimeRange>

<style lang="postcss">
  @reference "../../../app.css";

  .timezone-group {
    @apply min-w-0;
  }

  .timezone-heading {
    @apply m-0 grid cursor-pointer select-none list-none grid-cols-[max-content_minmax(0,1fr)_auto] items-center gap-x-2 p-0 text-sm font-normal;
  }

  .timezone-heading:focus-visible {
    border-radius: 9999px;
  }

  .timezone-heading::marker,
  .timezone-heading::-webkit-details-marker {
    display: none;
  }

  .timezone-label {
    @apply pl-3;
    color: var(--color-subtle);
  }

  .timezone-summary {
    @apply min-w-0 truncate text-left font-sans text-sm text-base-content;
  }

  .timezone-heading:hover .timezone-icon {
    background-color: var(--item-hover-bg);
  }

  .timezone-group[open] .timezone-icon {
    background-color: var(--item-selected-bg);
    color: var(--color-primary);
  }

  .timezone-content {
    @apply mt-2 flex flex-col gap-2;
  }

  .tz-name {
    @apply min-w-0 flex-1 truncate;
  }

  .tz-badge {
    @apply shrink-0 font-sans text-sm text-(--color-subtle) tabular-nums;
  }

  .timezone-list {
    @apply grid gap-0.5 overflow-y-auto;
    max-height: 13.5rem;
    scrollbar-width: thin;
  }

  .timezone-list__empty {
    @apply py-3 text-xs text-base-content/55;
  }
</style>
