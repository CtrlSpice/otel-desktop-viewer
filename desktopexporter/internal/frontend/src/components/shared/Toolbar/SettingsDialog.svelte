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
    flagOverrideHint,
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
    onClearStatus,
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
    onClearStatus?: () => void
    onClose?: () => void
  } = $props()

  const baseID = $props.id()
  const panelID = `${baseID}-panel`
  const telemetryDescID = `${baseID}-telemetry-desc`

  let activeTab = $state<SettingsTab>('viewer')
  let tabChosen = $state(false)
  let sessionResetKey = $state(0)
  let hydratedSnapshot: SettingsSnapshot | null = null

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
      const userEdited =
        hydratedSnapshot !== null && isDraftDirty(draft, hydratedSnapshot)
      if (!userEdited) {
        draft = draftFromSnapshot(current)
        hydratedSnapshot = current
      }
    })
  })

  const errors = $derived(validateSettingsDraft(draft))
  const hasErrors = $derived(Object.keys(errors).length > 0)
  const dirty = $derived(snapshot ? isDraftDirty(draft, snapshot) : false)
  const busy = $derived(saving || sessionsBusy)
  const canReset = $derived(
    snapshot ? hasNonDefaultValues(draft, snapshot.defaults) : false
  )
  const databasesHasErrors = $derived(Boolean(errors.dbMaxSize))
  const viewerHasErrors = $derived(
    Boolean(
      errors.host ||
      errors.browserPort ||
      errors.httpPort ||
      errors.grpcPort ||
      errors.selfTelemetryEndpoint
    )
  )
  const otherTabErrorMessage = $derived(
    activeTab === 'databases' && viewerHasErrors
      ? 'Fix invalid fields on the Viewer tab before applying.'
      : activeTab === 'viewer' && databasesHasErrors
        ? 'Fix invalid fields on the Databases tab before applying.'
        : ''
  )

  $effect(() => {
    const managed = Boolean(sessions?.managed)
    untrack(() => {
      if (!tabChosen && !dirty) {
        activeTab = managed ? 'databases' : 'viewer'
      }
    })
  })

  $effect(() => {
    const dialog = element
    if (!dialog) return

    let pointerDownOutside = false

    const isOutsideDialog = (event: MouseEvent) => {
      const rect = dialog.getBoundingClientRect()
      return !(
        rect.top <= event.clientY &&
        event.clientY <= rect.top + rect.height &&
        rect.left <= event.clientX &&
        event.clientX <= rect.left + rect.width
      )
    }

    const handleClose = () => {
      const current = snapshot
      if (current) {
        draft = draftFromSnapshot(current)
        hydratedSnapshot = current
      }
      sessionResetKey += 1
      tabChosen = false
      activeTab = sessions?.managed ? 'databases' : 'viewer'
      onClose?.()
    }

    const handlePointerDown = (event: MouseEvent) => {
      pointerDownOutside =
        !supportsClosedBy && event.target === dialog && isOutsideDialog(event)
    }

    const handleClickOutside = (event: MouseEvent) => {
      const shouldClose =
        !supportsClosedBy &&
        pointerDownOutside &&
        event.target === dialog &&
        isOutsideDialog(event)
      pointerDownOutside = false
      if (shouldClose) dialog.close()
    }

    dialog.addEventListener('close', handleClose)
    if (!supportsClosedBy) {
      dialog.addEventListener('pointerdown', handlePointerDown)
      dialog.addEventListener('click', handleClickOutside)
    }

    return () => {
      dialog.removeEventListener('close', handleClose)
      if (!supportsClosedBy) {
        dialog.removeEventListener('pointerdown', handlePointerDown)
        dialog.removeEventListener('click', handleClickOutside)
      }
    }
  })

  function selectTab(id: string) {
    if ((id === 'databases' || id === 'viewer') && id !== activeTab) {
      tabChosen = true
      activeTab = id
      onClearSessionsError?.()
    }
  }

  function fieldID(field: SettingField): string {
    return `${baseID}-${field}`
  }

  function errorID(field: SettingField): string {
    return `${baseID}-${field}-err`
  }

  function hintID(field: SettingField): string {
    return `${baseID}-${field}-hint`
  }

  function overrideID(field: SettingField): string {
    return `${baseID}-${field}-override`
  }

  function describedBy(
    field: SettingField,
    hasOverride: boolean,
    hasHint: boolean,
    extraID = ''
  ): string | undefined {
    const ids: string[] = []
    if (errors[field]) ids.push(errorID(field))
    if (hasOverride) ids.push(overrideID(field))
    if (hasHint) ids.push(hintID(field))
    if (extraID) ids.push(extraID)
    return ids.length > 0 ? ids.join(' ') : undefined
  }

  function editDraft(mutate: () => void) {
    mutate()
    if (statusMessage) onClearStatus?.()
  }

  function resetToDefaults() {
    if (!snapshot || busy || loading) return
    draft = draftFromValues(snapshot.defaults)
    if (statusMessage) onClearStatus?.()
  }

  async function submitDraft() {
    if (!snapshot || busy || loading || hasErrors || !dirty) return
    const previous = snapshot
    await onSave(buildSavedPayload(draft, snapshot.defaults))
    if (snapshot && snapshot !== previous) {
      draft = draftFromSnapshot(snapshot)
      hydratedSnapshot = snapshot
    }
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
  tabular = numeric,
  hint = '',
  extraDescribedBy = ''
)}
  {#if snapshot}
    {@const fieldError = errors[field]}
    {@const overrideHint = flagOverrideHint(field, snapshot)}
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
          aria-describedby={describedBy(
            field,
            Boolean(overrideHint),
            Boolean(hint),
            extraDescribedBy
          )}
          oninput={event => {
            const next = event.currentTarget.value
            editDraft(() => onInput(next))
          }}
        />
      </div>
      {#if fieldError || overrideHint || hint}
        <div class="settings-field__meta">
          {#if fieldError}
            <FieldErrorMessage id={errorID(field)} message={fieldError} />
          {/if}
          {#if overrideHint}
            <p id={overrideID(field)} class="settings-hint">{overrideHint}</p>
          {/if}
          {#if hint}
            <p id={hintID(field)} class="settings-hint">{hint}</p>
          {/if}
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
        {busy}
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
          {busy}
          errorMessage={sessionsError}
          resetKey={sessionResetKey}
          onSelect={onSelectSession}
          onCreate={onCreateSession}
          onClearError={onClearSessionsError}
        />
      {/if}
      <form class="settings-form" onsubmit={event => void handleSubmit(event)}>
        <fieldset class="settings-section" disabled={busy}>
          <legend class="sr-only">Databases</legend>
          <div class="settings-group">
            <h3 class="settings-group__heading">Storage</h3>
            {@render fieldRow(
              'dbMaxSize',
              draft.dbMaxSize,
              next => {
                draft.dbMaxSize = next
              },
              false,
              '2GB',
              true,
              'Prunes oldest data above this limit on restart (e.g. 512MB, 2GB, or 0 for no limit).'
            )}
          </div>
        </fieldset>
      </form>
    {:else if snapshot && activeTab === 'viewer'}
      {@const openBrowserOverride = flagOverrideHint('openBrowser', snapshot)}
      <form class="settings-form" onsubmit={event => void handleSubmit(event)}>
        <fieldset class="settings-section" disabled={busy}>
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
            <div class="settings-checkbox-group">
              <label class="settings-checkbox-row" class:cursor-pointer={!busy}>
                <span>{SETTING_LABELS.openBrowser}</span>
                <Checkbox
                  label={SETTING_LABELS.openBrowser}
                  checked={draft.openBrowser}
                  disabled={busy}
                  describedBy={openBrowserOverride
                    ? overrideID('openBrowser')
                    : undefined}
                  onchange={checked => {
                    editDraft(() => {
                      draft.openBrowser = checked
                    })
                  }}
                />
              </label>
              {#if openBrowserOverride}
                <p id={overrideID('openBrowser')} class="settings-hint">
                  {openBrowserOverride}
                </p>
              {/if}
            </div>
          </div>

          <div class="settings-group">
            <div class="settings-group__header">
              <h3 class="settings-group__heading">Viewer telemetry</h3>
              <p id={telemetryDescID} class="settings-hint">
                Export the viewer's own traces and metrics to another OTLP/gRPC
                collector.
              </p>
            </div>
            {@render fieldRow(
              'selfTelemetryEndpoint',
              draft.selfTelemetryEndpoint,
              next => {
                draft.selfTelemetryEndpoint = next
              },
              false,
              'Off (e.g. localhost:4327)',
              false,
              '',
              telemetryDescID
            )}
          </div>
        </fieldset>
      </form>
    {/if}
  </div>

  {#if errorMessage || otherTabErrorMessage || statusMessage || snapshot?.restartRequired}
    <div class="settings-dialog__status">
      {#if errorMessage}
        <FieldErrorMessage message={errorMessage} />
      {:else if otherTabErrorMessage}
        <FieldErrorMessage message={otherTabErrorMessage} />
      {:else if statusMessage}
        <p class="text-subtle" role="status">{statusMessage}</p>
      {:else if snapshot?.restartRequired}
        <p class="text-subtle" role="status">
          Restart the viewer to apply saved changes.
        </p>
      {/if}
    </div>
  {/if}

  {#if snapshot}
    <footer class="settings-dialog__footer">
      <div class="filter-actions settings-dialog__actions ml-auto">
        <button
          type="button"
          class="btn btn-sm btn-ghost text-subtle"
          title="Reset all settings to defaults"
          disabled={!canReset || busy || loading}
          onclick={resetToDefaults}
        >
          Reset
        </button>
        <button
          type="button"
          class="btn btn-sm btn-ghost text-primary"
          disabled={!snapshot || loading || busy || hasErrors || !dirty}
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

  .settings-dialog:focus {
    outline: none;
  }

  .settings-dialog[open] {
    @apply flex flex-col;
  }

  .settings-dialog::backdrop {
    background-color: rgb(0 0 0 / 20%);
  }

  .settings-dialog__body {
    @apply flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-4 py-3;
    overscroll-behavior: contain;
  }

  @media (min-height: 32rem) {
    .settings-dialog__body {
      min-height: 17rem;
    }
  }

  .settings-dialog__status {
    @apply shrink-0 px-4 pt-2.5 pb-1 text-sm;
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

  .settings-group__header {
    @apply flex flex-col gap-1;
  }

  .settings-group__heading {
    @apply text-sm font-normal text-base-content;
  }

  .settings-hint {
    @apply text-xs leading-relaxed text-subtle;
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

  .settings-field__meta {
    grid-column: 2;
    @apply flex flex-col gap-1;
  }

  .settings-checkbox-group {
    @apply flex flex-col gap-1;
  }

  .settings-checkbox-row {
    @apply flex min-h-8 items-center justify-between gap-4;
  }

  @container (width < 26rem) {
    .settings-field {
      grid-template-columns: minmax(0, 1fr);
    }

    .settings-field__meta {
      grid-column: 1;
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
