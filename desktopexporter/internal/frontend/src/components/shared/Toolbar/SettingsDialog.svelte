<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { RubberDuckIcon, Telescope01Icon } from '@hugeicons/core-free-icons'
  import Checkbox from '../Checkbox.svelte'
  import FieldErrorMessage from '../Detail/FieldErrorMessage.svelte'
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
    draftFromSnapshot,
    draftFromValues,
    hasNonDefaultValues,
    isDraftDirty,
    SETTING_LABELS,
    validateSettingsDraft,
    type SettingsDraft,
  } from './settings-form'

  type SettingsTab = 'databases' | 'viewer'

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
    onClearSessionsError,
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
    onClearSessionsError?: () => void
    onClose?: () => void
  } = $props()

  const baseID = $props.id()
  const panelID = `${baseID}-panel`
  const formID = `${baseID}-form`

  let activeTab = $state<SettingsTab>('viewer')
  let tabChosen = $state(false)
  let sessionResetKey = $state(0)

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
      activeTab = 'databases'
    } else if (!sessions?.managed && !tabChosen) {
      activeTab = 'viewer'
    }
  })

  $effect(() => {
    const dialog = element
    if (!dialog) return

    const handleClose = () => {
      const current = snapshot
      if (current) draft = draftFromSnapshot(current)
      sessionResetKey += 1
      tabChosen = false
      activeTab = sessions?.managed ? 'databases' : 'viewer'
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

  function selectTab(id: string) {
    if (id === 'databases' || id === 'viewer') {
      tabChosen = true
      activeTab = id
    }
  }

  function fieldID(field: SettingField): string {
    return `${baseID}-${field}`
  }

  function errorID(field: SettingField): string {
    return `${baseID}-${field}-err`
  }

  function describedBy(field: SettingField): string | undefined {
    return errors[field] ? errorID(field) : undefined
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

{#snippet databasesTabIcon()}
  <HugeiconsIcon
    icon={RubberDuckIcon}
    size={16}
    strokeWidth={1.5}
    aria-hidden="true"
  />
{/snippet}

{#snippet viewerTabIcon()}
  <HugeiconsIcon
    icon={Telescope01Icon}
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
  tabular = numeric
)}
  {#if snapshot}
    {@const fieldError = errors[field]}
    <div class="settings-field">
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      <div class="input-surface settings-field__input">
        <input
          id={fieldID(field)}
          type="text"
          inputmode={numeric ? 'numeric' : undefined}
          aria-label={SETTING_LABELS[field]}
          {placeholder}
          class="input-surface__input min-w-0 w-full"
          class:input-error={Boolean(fieldError)}
          class:tabular-nums={tabular}
          {value}
          aria-invalid={fieldError ? 'true' : undefined}
          aria-describedby={describedBy(field)}
          oninput={event => onInput(event.currentTarget.value)}
        />
      </div>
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
      { id: 'databases', label: 'Databases', icon: databasesTabIcon },
      { id: 'viewer', label: 'Viewer', icon: viewerTabIcon },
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
    />
  {:else}
    <PaneHeader mode="title" title="Settings" rounded={false} />
  {/if}

  <div
    id={panelID}
    role={snapshot ? 'tabpanel' : undefined}
    aria-labelledby={snapshot ? paneTabID(panelID, activeTab) : undefined}
    class="settings-dialog__body"
  >
    {#if !snapshot && sessions?.managed && onSelectSession && onCreateSession}
      <SettingsSessionsSection
        {sessions}
        busy={sessionsBusy}
        errorMessage={sessionsError}
        resetKey={sessionResetKey}
        onSelect={onSelectSession}
        onCreate={onCreateSession}
        onClearError={onClearSessionsError}
      />
    {:else if snapshot && activeTab === 'databases'}
      {#if sessions?.managed && onSelectSession && onCreateSession}
        <SettingsSessionsSection
          {sessions}
          busy={sessionsBusy}
          errorMessage={sessionsError}
          resetKey={sessionResetKey}
          onSelect={onSelectSession}
          onCreate={onCreateSession}
          onClearError={onClearSessionsError}
        />
      {/if}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={saving}>
          <legend class="sr-only">Databases</legend>
          {@render fieldRow(
            'dbMaxSize',
            draft.dbMaxSize,
            next => {
              draft.dbMaxSize = next
            },
            false,
            '2GB',
            true
          )}
        </fieldset>
      </form>
    {:else if snapshot && activeTab === 'viewer'}
      {@const endpointError = errors.selfTelemetryEndpoint}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={saving}>
          <legend class="sr-only">Viewer</legend>
          <div class="settings-group">
            <h3 class="settings-group__heading">Network</h3>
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
          </div>

          <div class="settings-group settings-group--tight">
            <label
              class="settings-group__heading cursor-pointer"
              for={fieldID('selfTelemetryEndpoint')}
            >
              {SETTING_LABELS.selfTelemetryEndpoint}
            </label>
            <div class="input-surface settings-field__input w-full">
              <input
                id={fieldID('selfTelemetryEndpoint')}
                type="text"
                aria-label={SETTING_LABELS.selfTelemetryEndpoint}
                placeholder="Off (e.g. localhost:4327)"
                class="input-surface__input min-w-0 w-full"
                class:input-error={Boolean(endpointError)}
                value={draft.selfTelemetryEndpoint}
                aria-invalid={endpointError ? 'true' : undefined}
                aria-describedby={describedBy('selfTelemetryEndpoint')}
                oninput={event => {
                  draft.selfTelemetryEndpoint = event.currentTarget.value
                }}
              />
            </div>
            {#if endpointError}
              <FieldErrorMessage
                id={errorID('selfTelemetryEndpoint')}
                message={endpointError}
              />
            {/if}
          </div>

          <label class="settings-checkbox-row" class:cursor-pointer={!saving}>
            <span>{SETTING_LABELS.openBrowser}</span>
            <Checkbox
              label={SETTING_LABELS.openBrowser}
              checked={draft.openBrowser}
              disabled={saving}
              onchange={checked => {
                draft.openBrowser = checked
              }}
            />
          </label>
        </fieldset>
      </form>
    {:else if loading && !sessions?.managed}
      <p class="text-subtle">Loading settings…</p>
    {/if}
  </div>

  {#if errorMessage || statusMessage}
    <div class="settings-dialog__status">
      {#if errorMessage}
        <FieldErrorMessage message={errorMessage} />
      {:else if statusMessage}
        <p class="text-subtle" role="status">{statusMessage}</p>
      {/if}
    </div>
  {/if}

  {#if snapshot}
    <footer class="settings-dialog__footer">
      <div class="filter-actions settings-dialog__actions ml-auto">
        <button
          type="button"
          class="btn btn-sm btn-ghost text-subtle"
          disabled={!canReset || saving}
          onclick={resetToDefaults}
        >
          Reset
        </button>
        <button
          type="button"
          class="btn btn-sm btn-ghost text-primary"
          disabled={!snapshot || loading || saving || hasErrors || !dirty}
          onclick={() => void submitDraft()}
        >
          {saving ? 'Applying…' : 'Apply'}
        </button>
      </div>
    </footer>
  {/if}
</dialog>

<style lang="postcss">
  @reference "../../../app.css";

  .settings-dialog {
    position: fixed;
    inset: 0;
    margin: auto;
    padding: 0;
    width: min(34rem, calc(100vw - 2rem));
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
    @apply flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-4 py-3;
    min-height: 17rem;
    overscroll-behavior: contain;
  }

  .settings-dialog__status {
    @apply shrink-0 px-4 pt-0 pb-2 text-sm;
  }

  .settings-form {
    @apply flex flex-col gap-5;
  }

  .settings-section {
    @apply m-0 flex flex-col gap-5 border-0 p-0;
  }

  .settings-group {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-group--tight {
    @apply gap-2;
  }

  .settings-group__heading {
    @apply text-sm font-normal text-base-content;
  }

  .settings-field {
    @apply grid min-w-0 items-center;
    grid-template-columns: 9.5rem minmax(0, 1fr);
    column-gap: 0.75rem;
    row-gap: 0.25rem;
  }

  .settings-input-label {
    @apply cursor-pointer text-sm font-normal whitespace-nowrap text-base-content;
  }

  .settings-field__input {
    @apply flex w-full items-center px-3;
  }

  .settings-field__error {
    grid-column: 1 / -1;
  }

  .settings-checkbox-row {
    @apply flex min-h-8 items-center justify-between gap-4;
  }

  @container (width < 26rem) {
    .settings-field {
      grid-template-columns: minmax(0, 1fr);
    }
  }

  .settings-dialog__footer {
    @apply flex shrink-0 flex-wrap items-center justify-end gap-2 px-4 py-3;
  }

  .settings-dialog__actions {
    @apply -mr-3 pt-0;
  }

  .settings-dialog__footer :global(.btn:disabled) {
    @apply bg-transparent text-muted;
  }
</style>
