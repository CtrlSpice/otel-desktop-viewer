<script module lang="ts">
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
</script>

<script lang="ts">
  import FieldErrorMessage from '@/components/shared/Detail/FieldErrorMessage.svelte'
  import FilterOption from './FilterOption.svelte'
  import type { DatabaseList } from '@/types/api-types'

  let {
    sessions,
    busy = false,
    errorMessage = '',
    onSelect,
    onCreate,
  }: {
    sessions: DatabaseList
    busy?: boolean
    errorMessage?: string
    onSelect: (name: string) => Promise<void>
    onCreate: (name: string) => Promise<void>
  } = $props()

  const baseID = $props.id()
  const headingID = `${baseID}-heading`
  const newInputID = `${baseID}-new`

  let newName = $state('')
  let activeName = $derived(sessions.active)

  $effect(() => {
    if (activeName) {
      newName = ''
    }
  })

  async function submitNewSession() {
    const trimmed = newName.trim()
    if (busy || !trimmed) return
    await onCreate(trimmed)
  }

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    await submitNewSession()
  }
</script>

<section class="settings-sessions" aria-labelledby={headingID}>
  <h3 id={headingID} class="settings-sessions__heading">Capture files</h3>
  <p class="settings-sessions__description">
    Your active capture saves to disk automatically. Switch files or start a
    fresh one.
  </p>

  <ul
    class="filter-options settings-sessions__list"
    aria-label="Saved captures"
  >
    {#each sessions.databases as entry (entry.name)}
      <li>
        <FilterOption
          selected={entry.active}
          disabled={busy}
          onclick={() => void onSelect(entry.name)}
        >
          <span class="min-w-0 flex-1 truncate">
            {displaySessionName(entry.name)}
          </span>
          <span class="shrink-0 font-sans text-sm text-subtle tabular-nums">
            {formatBytes(entry.sizeBytes)}
          </span>
        </FilterOption>
      </li>
    {/each}
  </ul>

  <form class="settings-sessions__form input-surface" onsubmit={handleSubmit}>
    <label for={newInputID} class="settings-sessions__label">
      New capture:
    </label>
    <input
      id={newInputID}
      type="text"
      class="input-surface__input min-w-0 w-full"
      aria-label="New capture name"
      placeholder="name"
      bind:value={newName}
      disabled={busy}
    />
    <button
      type="submit"
      class="btn btn-xs btn-ghost rounded-full px-3 font-normal text-primary"
      aria-label="Start capture"
      disabled={busy || !newName.trim()}
    >
      Start
    </button>
  </form>

  {#if errorMessage}
    <FieldErrorMessage message={errorMessage} />
  {/if}
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-sessions {
    @apply flex min-w-0 flex-col gap-2;
  }

  .settings-sessions__heading {
    @apply font-normal text-base-content;
  }

  .settings-sessions__description {
    @apply text-sm text-subtle;
  }

  .settings-sessions__list {
    max-height: 14rem;
  }

  .settings-sessions__form {
    @apply grid grid-cols-[max-content_minmax(0,1fr)_auto] items-center gap-x-2 pr-1;
  }

  .settings-sessions__label {
    @apply cursor-pointer pl-3 text-sm font-normal whitespace-nowrap;
    color: var(--color-subtle);
  }

  .settings-sessions__form :global(.btn:disabled) {
    @apply bg-transparent text-muted;
  }
</style>
