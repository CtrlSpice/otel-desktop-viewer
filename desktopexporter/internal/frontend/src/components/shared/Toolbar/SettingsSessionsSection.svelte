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
  import { tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Add01Icon,
    Cancel01Icon,
    Tick02Icon,
  } from '@hugeicons/core-free-icons'
  import FieldErrorMessage from '@/components/shared/Detail/FieldErrorMessage.svelte'
  import FilterOption from './FilterOption.svelte'
  import type { DatabaseList } from '@/types/api-types'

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
  const headingID = `${baseID}-heading`
  const newInputID = `${baseID}-new`
  const errorID = `${baseID}-err`

  let creating = $state(false)
  let newName = $state('')
  let inputElement = $state<HTMLInputElement | null>(null)
  let triggerElement = $state<HTMLButtonElement | null>(null)

  const trimmedNewName = $derived(newName.trim())

  $effect(() => {
    void resetKey
    creating = false
    newName = ''
  })

  async function startCreating() {
    if (busy) return
    onClearError?.()
    creating = true
    await tick()
    inputElement?.focus()
  }

  async function cancelCreating() {
    if (busy) return
    creating = false
    newName = ''
    onClearError?.()
    await tick()
    triggerElement?.focus()
  }

  function handleKeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    event.preventDefault()
    event.stopPropagation()
    void cancelCreating()
  }

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    if (busy || !trimmedNewName) return
    await onCreate(trimmedNewName)
  }
</script>

<section class="settings-sessions" aria-labelledby={headingID}>
  <div class="settings-sessions__group">
    <h3 id={headingID} class="settings-sessions__heading">Saved databases</h3>

    {#if sessions.databases.length > 0}
      <ul
        class="filter-options settings-sessions__list"
        aria-label="Saved databases"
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
    {:else}
      <p class="text-sm text-subtle">No saved databases yet.</p>
    {/if}

    {#if creating}
      <form class="settings-sessions__create" onsubmit={handleSubmit}>
        <div class="settings-sessions__input input-surface">
          <input
            bind:this={inputElement}
            id={newInputID}
            type="text"
            class="input-surface__input min-w-0 flex-1"
            aria-label="New database name"
            placeholder="Database name"
            bind:value={newName}
            disabled={busy}
            aria-invalid={errorMessage ? 'true' : undefined}
            aria-describedby={errorMessage ? errorID : undefined}
            onkeydown={handleKeydown}
            oninput={() => {
              if (errorMessage) onClearError?.()
            }}
          />
          <div class="settings-sessions__inline-actions">
            <button
              type="submit"
              class="settings-sessions__inline-btn settings-sessions__inline-btn--confirm"
              aria-label="Create database"
              title="Create database"
              disabled={busy || !trimmedNewName}
              onkeydown={handleKeydown}
            >
              <HugeiconsIcon
                icon={Tick02Icon}
                size={16}
                strokeWidth={1.75}
                aria-hidden="true"
              />
            </button>
            <button
              type="button"
              class="settings-sessions__inline-btn"
              aria-label="Cancel new database"
              title="Cancel"
              disabled={busy}
              onkeydown={handleKeydown}
              onclick={() => void cancelCreating()}
            >
              <HugeiconsIcon
                icon={Cancel01Icon}
                size={16}
                strokeWidth={1.5}
                aria-hidden="true"
              />
            </button>
          </div>
        </div>
      </form>
    {:else}
      <button
        bind:this={triggerElement}
        type="button"
        class="filter-option item-state settings-sessions__add"
        disabled={busy}
        onclick={() => void startCreating()}
      >
        <HugeiconsIcon
          icon={Add01Icon}
          size={16}
          strokeWidth={1.5}
          class="shrink-0 text-subtle"
          aria-hidden="true"
        />
        <span>New database</span>
      </button>
    {/if}
  </div>

  {#if errorMessage}
    <FieldErrorMessage
      id={creating ? errorID : undefined}
      message={errorMessage}
    />
  {/if}
</section>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-sessions {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-sessions__group {
    @apply flex min-w-0 flex-col gap-2;
  }

  .settings-sessions__heading {
    @apply font-normal text-base-content;
  }

  .settings-sessions__list {
    max-height: 14rem;
  }

  .settings-sessions__add {
    @apply text-subtle;
  }

  .settings-sessions__add:hover:not(:disabled) {
    @apply text-base-content;
  }

  .settings-sessions__create {
    @apply flex min-w-0 items-center;
  }

  .settings-sessions__input {
    @apply flex min-w-0 w-full items-center gap-1 pr-1.5 pl-3;
  }

  .settings-sessions__inline-actions {
    @apply flex shrink-0 items-center gap-0.5;
  }

  .settings-sessions__inline-btn {
    @apply inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full border-0 bg-transparent text-subtle transition-colors;
  }

  .settings-sessions__inline-btn:hover:not(:disabled) {
    background-color: var(--item-hover-bg);
    color: var(--color-base-content);
  }

  .settings-sessions__inline-btn--confirm:not(:disabled) {
    color: var(--color-primary);
  }

  .settings-sessions__inline-btn--confirm:hover:not(:disabled) {
    background-color: color-mix(in srgb, var(--color-primary) 12%, transparent);
    color: var(--color-primary);
  }

  .settings-sessions__inline-btn:disabled {
    @apply cursor-default text-muted;
  }

  .settings-sessions__inline-btn:focus-visible {
    outline: var(--focus-ring-width) solid var(--focus-ring-color);
    outline-offset: var(--focus-ring-offset);
  }
</style>
