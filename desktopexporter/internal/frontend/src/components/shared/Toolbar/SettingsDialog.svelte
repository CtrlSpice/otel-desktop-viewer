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
    draftFromSnapshot,
    draftFromValues,
    hasNonDefaultValues,
    isDraftDirty,
    overrideNote,
    SETTING_LABELS,
    validateSettingsDraft,
    type SettingsDraft,
  } from './settings-form'

  type SettingsTab = 'captures' | 'network' | 'viewer'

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
      activeTab = 'captures'
    } else if (!sessions?.managed && activeTab === 'captures') {
      activeTab = 'network'
    }
  })

  $effect(() => {
    const dialog = element
    if (!dialog) return

    const handleClose = () => {
      const current = snapshot
      if (current) draft = draftFromSnapshot(current)
      tabChosen = false
      activeTab = sessions?.managed ? 'captures' : 'network'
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
  const showConfigFooter = $derived(
    Boolean(snapshot) && (activeTab !== 'captures' || dirty)
  )

  const restartLabels = $derived(
    (snapshot?.restartRequiredFields ?? [])
      .map(field => SETTING_LABELS[field])
      .join(', ')
  )

  function selectTab(id: string) {
    if (id === 'captures' || id === 'network' || id === 'viewer') {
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

  function describedBy(
    field: SettingField,
    hasNote = false
  ): string | undefined {
    const ids: string[] = []
    if (hasNote || (snapshot && overrideNote(field, draft, snapshot))) {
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

{#snippet capturesTabIcon()}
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

{#snippet viewerTabIcon()}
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
    {@const fieldError = errors[field]}
    {@const override = overrideNote(field, draft, snapshot)}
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
          aria-describedby={describedBy(field, Boolean(note))}
          oninput={event => onInput(event.currentTarget.value)}
        />
      </div>
      {#if note || override}
        <div
          id={descriptionID(field)}
          class="settings-field__notes text-subtle"
        >
          {#if note}<p class="settings-field__note">{note}</p>{/if}
          {#if override}<p class="settings-field__note tabular-nums">
              {override}
            </p>{/if}
        </div>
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
      ...(sessions?.managed
        ? [{ id: 'captures', label: 'Captures', icon: capturesTabIcon }]
        : []),
      { id: 'network', label: 'Network', icon: networkTabIcon },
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
    {#if (!snapshot || activeTab === 'captures') && sessions?.managed && onSelectSession && onCreateSession}
      <SettingsSessionsSection
        {sessions}
        busy={sessionsBusy}
        errorMessage={sessionsError}
        onSelect={onSelectSession}
        onCreate={onCreateSession}
      />
    {:else if snapshot && activeTab !== 'captures'}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={saving}>
          {#if activeTab === 'network'}
            <legend class="sr-only">Network</legend>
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
          {:else if activeTab === 'viewer'}
            {@const openBrowserOverride = overrideNote(
              'openBrowser',
              draft,
              snapshot
            )}
            <legend class="sr-only">Viewer</legend>
            {@render fieldRow(
              'dbMaxSize',
              draft.dbMaxSize,
              next => {
                draft.dbMaxSize = next
              },
              false,
              '2GB',
              'Oldest data is pruned past this size. Use values like 512MB or 2GB, or 0 for no limit.'
            )}
            {@render fieldRow(
              'selfTelemetryEndpoint',
              draft.selfTelemetryEndpoint,
              next => {
                draft.selfTelemetryEndpoint = next
              },
              false,
              'Off',
              'Optional OTLP gRPC address for viewer telemetry, such as localhost:4327.'
            )}
            <div class="settings-field">
              <label
                class="settings-checkbox-row"
                class:cursor-pointer={!saving}
              >
                <Checkbox
                  label={SETTING_LABELS.openBrowser}
                  checked={draft.openBrowser}
                  disabled={saving}
                  onchange={checked => {
                    draft.openBrowser = checked
                  }}
                />
                <span>{SETTING_LABELS.openBrowser}</span>
              </label>
              {#if openBrowserOverride}
                <p
                  class="settings-field__notes settings-field__note text-subtle tabular-nums"
                >
                  {openBrowserOverride}
                </p>
              {/if}
            </div>
          {/if}
        </fieldset>
      </form>
    {:else if loading && !sessions?.managed}
      <p class="text-subtle">Loading settings…</p>
    {/if}
  </div>

  {#if errorMessage || snapshot?.restartRequired || statusMessage || showConfigFooter}
    <div class="settings-dialog__status">
      {#if errorMessage}
        <FieldErrorMessage message={errorMessage} />
      {:else if snapshot?.restartRequired}
        <p class="text-subtle" role="status">
          Restart the viewer to apply saved changes ({restartLabels}).
        </p>
      {:else if statusMessage}
        <p class="text-subtle" role="status">{statusMessage}</p>
      {:else if showConfigFooter}
        <p class="text-subtle">
          Saved settings take effect the next time you start the viewer.
        </p>
      {/if}
    </div>
  {/if}

  <footer class="settings-dialog__footer">
    {#if showConfigFooter && snapshot}
      <button
        type="button"
        class="btn btn-sm btn-ghost -ml-3 rounded-full font-normal text-subtle"
        disabled={!canReset || saving}
        onclick={resetToDefaults}
      >
        Reset all defaults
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
    min-height: 16rem;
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

  .settings-field {
    @apply flex min-w-0 flex-col gap-1;
  }

  .settings-input-row {
    @apply grid grid-cols-[max-content_minmax(0,1fr)] items-center gap-x-2 pr-3;
  }

  .settings-input-label {
    @apply cursor-pointer pl-3 text-sm font-normal whitespace-nowrap;
    min-width: 10rem;
    color: var(--color-subtle);
  }

  .settings-field__notes {
    @apply flex flex-col gap-0.5 pl-3 text-sm;
  }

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
      grid-template-columns: minmax(0, 1fr);
    }

    .settings-input-label {
      min-width: 0;
    }

    .settings-input-row :global(.input-surface__input) {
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
