<script module lang="ts">
  import {
    formatRelativeTime,
    formatTimestampParts,
    type Timezone,
  } from '@/utils/time'

  export function displaySessionName(filename: string): string {
    return filename.replace(/\.duckdb$/i, '')
  }

  export function formatBytes(bytes: number): string {
    if (!Number.isFinite(bytes) || bytes <= 0) return '0 B'
    const units = ['B', 'KB', 'MB', 'GB', 'TB']
    let value = bytes
    let index = 0
    while (value >= 1000 && index < units.length - 1) {
      value /= 1000
      index++
    }
    let rounded =
      index === 0 || value >= 10
        ? Math.round(value)
        : Math.round(value * 10) / 10
    if (rounded >= 1000 && index < units.length - 1) {
      rounded /= 1000
      index++
    }
    const formatted =
      index === 0 || rounded >= 10
        ? String(Math.round(rounded))
        : rounded.toFixed(1)
    return `${formatted} ${units[index]}`
  }

  export function formatSessionModified(
    raw: string,
    nowNs: bigint,
    timezone: Timezone = 'local'
  ): { relative: string; title: string } | null {
    const trimmed = raw.trim()
    if (!trimmed) return null
    const ms = Date.parse(trimmed)
    if (!Number.isFinite(ms)) return null
    const modifiedNs = BigInt(ms) * 1_000_000n
    const parts = formatTimestampParts(modifiedNs, timezone)
    return {
      relative: formatRelativeTime(modifiedNs, nowNs),
      title: `${parts.value} ${parts.unit}`,
    }
  }
</script>

<script lang="ts">
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Add01Icon } from '@hugeicons/core-free-icons'
  import FieldErrorMessage from '@/components/shared/Detail/FieldErrorMessage.svelte'
  import FilterOption from './FilterOption.svelte'
  import { getTimeContext } from '@/contexts/time-context.svelte'
  import { wallClock } from '@/state/wall-clock.svelte'
  import type { DatabaseList } from '@/types/api-types'

  function readTimeContext() {
    try {
      return getTimeContext()
    } catch {
      return null
    }
  }

  const timeContext = readTimeContext()
  const sessionTimezone = $derived<Timezone>(timeContext?.tz ?? 'local')

  let {
    sessions,
    busy = false,
    errorMessage = '',
    resetKey = 0,
    onSelect,
    onCreate,
    onClearError,
  }: {
    sessions: DatabaseList
    busy?: boolean
    errorMessage?: string
    resetKey?: number
    onSelect: (name: string) => Promise<void>
    onCreate: (name: string) => Promise<void>
    onClearError?: () => void
  } = $props()

  const baseID = $props.id()
  const savedHeadingID = `${baseID}-saved-heading`
  const newHeadingID = `${baseID}-new-heading`
  const newInputID = `${baseID}-new`
  const errorID = `${baseID}-err`

  let newName = $state('')
  const trimmedNewName = $derived(newName.trim())

  $effect(() => {
    void resetKey
    newName = ''
  })

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    if (busy || !trimmedNewName) return
    await onCreate(trimmedNewName)
  }
</script>

<section class="settings-sessions" aria-labelledby={savedHeadingID}>
  <div class="settings-sessions__group">
    <h3 id={savedHeadingID} class="settings-sessions__heading">
      Saved databases
    </h3>

    {#if sessions.databases.length > 0}
      <ul
        class="filter-options settings-sessions__list"
        aria-label="Saved databases"
      >
        {#each sessions.databases as entry (entry.name)}
          {@const modified = formatSessionModified(
            entry.modifiedAt,
            wallClock.now,
            sessionTimezone
          )}
          <li>
            <FilterOption
              class="settings-sessions__option"
              selected={entry.active}
              disabled={busy}
              onclick={() => void onSelect(entry.name)}
            >
              <span class="min-w-0 flex-1 truncate">
                {displaySessionName(entry.name)}
              </span>
              <span
                class="shrink-0 whitespace-nowrap font-sans text-sm tabular-nums"
                class:text-base-content={entry.active}
                class:text-subtle={!entry.active}
              >
                {#if modified}
                  <span title={modified.title}>{modified.relative}</span>
                  <span aria-hidden="true"> · </span>
                {/if}
                <span>{formatBytes(entry.sizeBytes)}</span>
              </span>
            </FilterOption>
          </li>
        {/each}
      </ul>
    {:else}
      <p class="settings-sessions__empty text-sm text-subtle">
        No saved databases yet.
      </p>
    {/if}
  </div>

  <div
    class="settings-sessions__group"
    role="group"
    aria-labelledby={newHeadingID}
  >
    <h3 id={newHeadingID} class="settings-sessions__heading">New database</h3>

    <form class="settings-sessions__create" onsubmit={handleSubmit}>
      <div class="settings-sessions__row">
        <div class="input-surface settings-sessions__input">
          <label
            for={newInputID}
            class="cursor-pointer select-none whitespace-nowrap text-sm font-normal text-subtle"
          >
            Name:
          </label>
          <input
            id={newInputID}
            type="text"
            class="input-surface__input min-w-0 w-full"
            aria-label="New database name"
            bind:value={newName}
            disabled={busy}
            aria-invalid={errorMessage ? 'true' : undefined}
            aria-describedby={errorMessage ? errorID : undefined}
            oninput={() => {
              if (errorMessage) onClearError?.()
            }}
          />
        </div>
        <span class="filter-actions p-0 settings-sessions__create-actions">
          <button
            type="submit"
            class="btn btn-sm border-0 shadow-none rounded-full gap-1.5 px-3.5 settings-sessions__create-btn"
            disabled={busy || !trimmedNewName}
          >
            <HugeiconsIcon
              icon={Add01Icon}
              size={16}
              strokeWidth={1.5}
              aria-hidden="true"
            />
            <span>Create</span>
          </button>
        </span>
      </div>
      {#if errorMessage}
        <div class="settings-sessions__error">
          <FieldErrorMessage id={errorID} message={errorMessage} />
        </div>
      {/if}
    </form>
  </div>
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-sessions {
    @apply flex min-w-0 flex-col gap-4;
  }

  .settings-sessions__group {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-sessions__heading {
    @apply text-sm font-normal text-base-content;
    padding-left: 13px;
  }

  .settings-sessions__empty {
    padding-inline: 13px;
  }

  .settings-sessions__list {
    max-height: 14rem;
  }

  .settings-sessions__list :global(.settings-sessions__option) {
    padding-inline: 13px;
  }

  .settings-sessions__create {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-sessions__row {
    @apply flex min-w-0 items-center;
    gap: 0.5rem;
  }

  .settings-sessions__input {
    @apply flex min-w-0 flex-1 items-center gap-2;
    height: calc(var(--control-target-size) + 2px);
    padding-inline: 0.75rem;
  }

  .settings-sessions__create-actions {
    @apply shrink-0;
    padding: 0;
  }

  .settings-sessions__create-actions :global(.settings-sessions__create-btn) {
    height: calc(var(--control-target-size) + 2px);
    min-height: calc(var(--control-target-size) + 2px);
    background-color: var(--color-highlight-low);
    color: var(--color-primary);
    --btn-noise: none;
  }

  @media (hover: hover) {
    .settings-sessions__create-actions
      :global(.settings-sessions__create-btn:hover:not(:disabled)) {
      background-color: var(--color-highlight-med);
    }
  }

  .settings-sessions__create-actions
    :global(.settings-sessions__create-btn:disabled) {
    background-color: var(--color-highlight-low);
    color: var(--color-muted);
    opacity: 1;
  }

  .settings-sessions__error {
    @apply flex flex-col gap-1 rounded-xl;
    padding: 0.5rem 13px;
    margin-top: -0.25rem;
    background-color: color-mix(in oklab, var(--color-error) 12%, transparent);
  }

  .settings-sessions__error :global(.field-error-message) {
    @apply text-xs leading-relaxed;
  }
</style>
