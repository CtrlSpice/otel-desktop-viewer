<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    Cancel01Icon,
    Globe02Icon,
    Rocket01Icon,
    RubberDuckIcon,
  } from '@hugeicons/core-free-icons'
  import Checkbox from '../Checkbox.svelte'
  import FieldErrorMessage from '../Detail/FieldErrorMessage.svelte'
  import IconButton from '../IconButton.svelte'
  import PaneHeader, {
    paneTabID,
    type PaneTab,
  } from '../Layout/PaneHeader.svelte'
  import SettingsSessionsSection from './SettingsSessionsSection.svelte'
  import type {
    DatabaseList,
    SavedSettings,
    SettingField,
    SettingsSnapshot,
  } from '@/types/api-types'
  import {
    buildSavedPayload,
    differsFromRunning,
    draftFromSnapshot,
    draftFromValues,
    formatRunningValue,
    hasNonDefaultValues,
    isDraftDirty,
    SETTING_LABELS,
    SOURCE_LABELS,
    validateSettingsDraft,
    type SettingsDraft,
  } from './settings-form'

  type SettingsTab = 'storage' | 'network' | 'startup'

  let {
    element = $bindable<HTMLDialogElement | null>(null),
    snapshot,
    sessions = null,
    loading = false,
    saving = false,
    sessionsBusy = false,
    errorMessage = '',
    statusMessage = '',
    sessionsError = '',
    onSave,
    onSelectSession,
    onCreateSession,
    onClose,
  }: {
    element?: HTMLDialogElement | null
    snapshot: SettingsSnapshot | null
    sessions?: DatabaseList | null
    loading?: boolean
    saving?: boolean
    sessionsBusy?: boolean
    errorMessage?: string
    statusMessage?: string
    sessionsError?: string
    onSave: (saved: SavedSettings) => Promise<void>
    onSelectSession?: (name: string) => Promise<void>
    onCreateSession?: (name: string) => Promise<void>
    onClose?: () => void
  } = $props()

  const baseID = $props.id()
  const panelID = `${baseID}-panel`
  const formID = `${baseID}-form`

  let activeTab = $state<SettingsTab>('network')
  let tabChosen = $state(false)

  let draft = $state<SettingsDraft>({
    host: 'localhost',
    httpPort: '4318',
    grpcPort: '4317',
    browserPort: '8000',
    openBrowser: true,
    dbMaxSize: '2GB',
    selfTelemetryEndpoint: '',
  })

  const supportsClosedBy =
    typeof HTMLDialogElement !== 'undefined' &&
    'closedBy' in HTMLDialogElement.prototype

  $effect(() => {
    const current = snapshot
    if (!current) return
    untrack(() => {
      draft = draftFromSnapshot(current)
    })
  })

  $effect(() => {
    if (sessions?.managed && !tabChosen) {
      activeTab = 'storage'
    }
  })

  $effect(() => {
    const dialog = element
    if (!dialog) return

    const handleClose = () => {
      const current = snapshot
      if (current) draft = draftFromSnapshot(current)
      tabChosen = false
      activeTab = sessions?.managed ? 'storage' : 'network'
      onClose?.()
    }

    const handleClickOutside = (event: MouseEvent) => {
      if (supportsClosedBy || event.target !== dialog) return
      const rect = dialog.getBoundingClientRect()
      const inside =
        rect.top <= event.clientY &&
        event.clientY <= rect.top + rect.height &&
        rect.left <= event.clientX &&
        event.clientX <= rect.left + rect.width
      if (!inside) dialog.close()
    }

    dialog.addEventListener('close', handleClose)
    if (!supportsClosedBy) {
      dialog.addEventListener('click', handleClickOutside)
    }

    return () => {
      dialog.removeEventListener('close', handleClose)
      if (!supportsClosedBy) {
        dialog.removeEventListener('click', handleClickOutside)
      }
    }
  })

  const errors = $derived(validateSettingsDraft(draft))
  const hasErrors = $derived(Object.keys(errors).length > 0)
  const dirty = $derived(snapshot ? isDraftDirty(draft, snapshot) : false)
  const canReset = $derived(
    snapshot ? hasNonDefaultValues(draft, snapshot.defaults) : false
  )

  const restartLabels = $derived(
    (snapshot?.restartRequiredFields ?? [])
      .map(field => SETTING_LABELS[field])
      .join(', ')
  )

  function selectTab(id: string) {
    if (id === 'storage' || id === 'network' || id === 'startup') {
      tabChosen = true
      activeTab = id
    }
  }

  function fieldID(field: SettingField): string {
    return `${baseID}-${field}`
  }

  function descriptionID(field: SettingField): string {
    return `${baseID}-${field}-desc`
  }

  function errorID(field: SettingField): string {
    return `${baseID}-${field}-err`
  }

  function describedBy(field: SettingField): string | undefined {
    const ids: string[] = []
    if (snapshot && differsFromRunning(field, draft, snapshot)) {
      ids.push(descriptionID(field))
    }
    if (errors[field]) {
      ids.push(errorID(field))
    }
    return ids.length > 0 ? ids.join(' ') : undefined
  }

  function resetToDefaults() {
    if (!snapshot || saving) return
    draft = draftFromValues(snapshot.defaults)
  }

  async function submitDraft() {
    if (!snapshot || saving || loading || hasErrors || !dirty) return
    const payload = buildSavedPayload(draft, snapshot.defaults)
    await onSave(payload)
  }

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    await submitDraft()
  }
</script>

{#snippet closeControl()}
  <IconButton
    label="Close settings"
    tooltip="Close settings"
    onclick={() => element?.close()}
  >
    <HugeiconsIcon
      icon={Cancel01Icon}
      size={16}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </IconButton>
{/snippet}

{#snippet storageTabIcon()}
  <HugeiconsIcon
    icon={RubberDuckIcon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet networkTabIcon()}
  <HugeiconsIcon
    icon={Globe02Icon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet startupTabIcon()}
  <HugeiconsIcon
    icon={Rocket01Icon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet fieldRow(
  field: Exclude<SettingField, 'openBrowser'>,
  value: string,
  onInput: (next: string) => void,
  numeric = false,
  placeholder = '',
  note = ''
)}
  {#if snapshot}
    {@const source = snapshot.sources[field]}
    {@const fieldError = errors[field]}
    {@const runningDiff = differsFromRunning(field, draft, snapshot)}
    <div class="settings-field">
      <div class="settings-input-row input-surface">
        <label class="settings-input-label" for={fieldID(field)}>
          {SETTING_LABELS[field]}:
        </label>
        <input
          id={fieldID(field)}
          type="text"
          inputmode={numeric ? 'numeric' : undefined}
          aria-label={SETTING_LABELS[field]}
          {placeholder}
          class="input-surface__input min-w-0 w-full"
          class:input-error={Boolean(fieldError)}
          class:tabular-nums={numeric}
          {value}
          aria-invalid={fieldError ? 'true' : undefined}
          aria-describedby={describedBy(field)}
          oninput={event => onInput(event.currentTarget.value)}
        />
        {#if source !== 'default'}
          <span class="metadata-origin shrink-0">{SOURCE_LABELS[source]}</span>
        {/if}
      </div>
      {#if runningDiff || note}
        <p id={descriptionID(field)} class="settings-field__note text-subtle">
          {#if note}<span>{note}</span>{/if}
          {#if note && runningDiff}<span> · </span>{/if}
          {#if runningDiff}
            <span class="tabular-nums">
              Running: {formatRunningValue(field, snapshot.effective)}
            </span>
          {/if}
        </p>
      {/if}
      {#if fieldError}
        <div class="settings-field__error">
          <FieldErrorMessage id={errorID(field)} message={fieldError} />
        </div>
      {/if}
    </div>
  {/if}
{/snippet}

<dialog
  bind:this={element}
  class="settings-dialog popover-surface"
  aria-label="Settings"
  closedby="any"
  tabindex="-1"
>
  {#if snapshot}
    {@const tabs: PaneTab[] = [
      { id: 'storage', label: 'Storage', icon: storageTabIcon },
      { id: 'network', label: 'Network', icon: networkTabIcon },
      { id: 'startup', label: 'Startup', icon: startupTabIcon },
    ]}
    <PaneHeader
      mode="title-tabs"
      title="Settings"
      {tabs}
      activeID={activeTab}
      onSelect={selectTab}
      tabPanelID={panelID}
      ariaLabel="Settings sections"
      rounded={false}
      right={closeControl}
    />
  {:else}
    <PaneHeader
      mode="title"
      title="Settings"
      rounded={false}
      right={closeControl}
    />
  {/if}

  <div
    id={panelID}
    role={snapshot ? 'tabpanel' : undefined}
    aria-labelledby={snapshot ? paneTabID(panelID, activeTab) : undefined}
    class="settings-dialog__body"
  >
    {#if (!snapshot || activeTab === 'storage') && sessions?.managed && onSelectSession && onCreateSession}
      <SettingsSessionsSection
        {sessions}
        busy={sessionsBusy}
        errorMessage={sessionsError}
        onSelect={onSelectSession}
        onCreate={onCreateSession}
      />
    {/if}

    {#if snapshot && activeTab === 'storage' && sessions?.managed}
      <hr class="separator" />
    {/if}

    {#if snapshot}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={saving}>
          {#if activeTab === 'storage'}
            <legend>Storage limits</legend>
            {@render fieldRow(
              'dbMaxSize',
              draft.dbMaxSize,
              next => {
                draft.dbMaxSize = next
              },
              false,
              '2GB',
              'Use sizes like 512MB or 2GB, or 0 to disable pruning.'
            )}
          {:else if activeTab === 'network'}
            <legend>Viewer and OTLP listeners</legend>
            {@render fieldRow(
              'host',
              draft.host,
              next => {
                draft.host = next
              },
              false,
              'localhost'
            )}
            {@render fieldRow(
              'browserPort',
              draft.browserPort,
              next => {
                draft.browserPort = next
              },
              true,
              '8000'
            )}
            {@render fieldRow(
              'httpPort',
              draft.httpPort,
              next => {
                draft.httpPort = next
              },
              true,
              '4318'
            )}
            {@render fieldRow(
              'grpcPort',
              draft.grpcPort,
              next => {
                draft.grpcPort = next
              },
              true,
              '4317'
            )}
          {:else if activeTab === 'startup'}
            <legend>Startup behaviour</legend>
            <label class="settings-checkbox-row" class:cursor-pointer={!saving}>
              <Checkbox
                label={SETTING_LABELS.openBrowser}
                checked={draft.openBrowser}
                disabled={saving}
                onchange={checked => {
                  draft.openBrowser = checked
                }}
              />
              <span>{SETTING_LABELS.openBrowser}</span>
              {#if snapshot.sources.openBrowser !== 'default'}
                <span class="metadata-origin">
                  {SOURCE_LABELS[snapshot.sources.openBrowser]}
                </span>
              {/if}
              {#if differsFromRunning('openBrowser', draft, snapshot)}
                <span class="text-subtle tabular-nums">
                  · Running: {formatRunningValue(
                    'openBrowser',
                    snapshot.effective
                  )}
                </span>
              {/if}
            </label>

            {@render fieldRow(
              'selfTelemetryEndpoint',
              draft.selfTelemetryEndpoint,
              next => {
                draft.selfTelemetryEndpoint = next
              },
              false,
              'http://localhost:4327',
              'OTLP gRPC endpoint for viewer traces and metrics. Leave blank to keep off.'
            )}
          {/if}
        </fieldset>
      </form>
    {:else if loading && !sessions?.managed}
      <p class="text-subtle">Loading settings…</p>
    {/if}
  </div>

  {#if errorMessage || snapshot?.restartRequired || statusMessage}
    <div class="settings-dialog__status">
      {#if errorMessage}
        <FieldErrorMessage message={errorMessage} />
      {:else if snapshot?.restartRequired}
        <p class="text-subtle" role="status">
          Restart the viewer to apply saved changes ({restartLabels}).
        </p>
      {:else if statusMessage}
        <p class="text-subtle" role="status">{statusMessage}</p>
      {/if}
    </div>
  {/if}

  <footer class="settings-dialog__footer">
    {#if snapshot}
      <button
        type="button"
        class="btn btn-sm btn-ghost -ml-3 rounded-full font-normal text-subtle"
        disabled={!canReset || saving}
        onclick={resetToDefaults}
      >
        Reset to defaults
      </button>
      <div class="filter-actions settings-dialog__actions">
        <button
          type="button"
          class="btn btn-sm btn-ghost"
          disabled={saving}
          onclick={() => element?.close()}
        >
          Cancel
        </button>
        <button
          type="button"
          class="btn btn-sm btn-ghost text-primary"
          disabled={!snapshot || loading || saving || hasErrors || !dirty}
          onclick={() => void submitDraft()}
        >
          {saving ? 'Saving…' : 'Save'}
        </button>
      </div>
    {:else}
      <div class="filter-actions settings-dialog__actions ml-auto">
        <button
          type="button"
          class="btn btn-sm btn-ghost"
          onclick={() => element?.close()}
        >
          Close
        </button>
      </div>
    {/if}
  </footer>
</dialog>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-dialog {
    position: fixed;
    inset: 0;
    margin: auto;
    padding: 0;
    width: min(38rem, calc(100vw - 2rem));
    max-width: calc(100vw - 2rem);
    height: fit-content;
    max-height: min(44rem, calc(100dvh - 2rem));
    overscroll-behavior: contain;
    container-type: inline-size;
    --pane-header-bg: var(--color-base-200);
    --header-padding-inline: 1rem;
  }

  .settings-dialog[open] {
    @apply flex flex-col;
  }

  .settings-dialog::backdrop {
    background-color: rgb(0 0 0 / 20%);
  }

  .settings-dialog__body {
    @apply flex min-h-0 flex-1 flex-col gap-3 overflow-y-auto px-4 py-3;
    overscroll-behavior: contain;
  }

  .settings-dialog__status {
    @apply shrink-0 px-4 pt-0 pb-1 text-sm;
  }

  .settings-form {
    @apply flex flex-col gap-3;
  }

  .settings-section {
    @apply m-0 flex flex-col gap-3 border-0 p-0;
  }

  legend {
    @apply pb-1 text-left font-normal text-subtle;
  }

  .settings-field {
    @apply flex min-w-0 flex-col gap-1;
  }

  .settings-input-row {
    @apply grid grid-cols-[max-content_minmax(0,1fr)_auto] items-center gap-x-2 pr-3;
  }

  .settings-input-label {
    @apply cursor-pointer pl-3 text-sm font-normal whitespace-nowrap;
    color: var(--color-subtle);
  }

  .settings-field__note,
  .settings-field__error {
    @apply pl-3;
  }

  .settings-field__note {
    overflow-wrap: anywhere;
  }

  .settings-checkbox-row {
    @apply flex min-h-8 flex-wrap items-center gap-2 px-3;
  }

  @container (width < 24rem) {
    .settings-input-row {
      grid-template-columns: minmax(0, 1fr) auto;
    }

    .settings-input-label {
      grid-area: 1 / 1;
    }

    .settings-input-row :global(.metadata-origin) {
      grid-area: 1 / 2;
    }

    .settings-input-row :global(.input-surface__input) {
      grid-column: 1 / -1;
      grid-row: 2;
      padding-inline: 0.75rem;
    }
  }

  .settings-dialog__footer {
    @apply flex shrink-0 flex-wrap items-center justify-between gap-2 px-4 py-3;
  }

  .settings-dialog__actions {
    @apply -mr-3 pt-0;
  }

  .settings-dialog__footer :global(.btn:disabled) {
    @apply bg-transparent text-muted;
  }
</style>
