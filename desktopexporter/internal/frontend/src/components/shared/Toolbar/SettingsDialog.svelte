<script lang="ts">
  import { untrack } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import {
    FlowerIcon,
    Leaf02Icon,
    Rocket01Icon,
    RubberDuckIcon,
    SnowflakeIcon,
    Sun03Icon,
    ViewOffSlashIcon,
  } from '@hugeicons/core-free-icons'
  import { QuestionMarkIcon } from '@/icons'
  import Checkbox from '../Checkbox.svelte'
  import FieldErrorMessage from '../Detail/FieldErrorMessage.svelte'
  import PaneHeader, {
    paneTabID,
    type PaneTab,
  } from '../Layout/PaneHeader.svelte'
  import SettingsAppearanceSection from './SettingsAppearanceSection.svelte'
  import SettingsSessionsSection from './SettingsSessionsSection.svelte'
  import { themeSignal } from '@/state/theme.svelte'
  import { getTheme, type Season } from '@/themes'
  import type {
    DatabaseList,
    SavedSettings,
    SettingField,
    SettingsSnapshot,
  } from '@/types/api-types'
  import {
    buildSavedRedactionPayload,
    buildSavedStartupPayload,
    draftFromSnapshot,
    draftFromValues,
    hasNonDefaultRedactionValues,
    hasNonDefaultStartupValues,
    isDraftDirty,
    isRedactionDraftDirty,
    isStartupDraftDirty,
    isStorageUnit,
    runningValueBadge,
    SETTING_HELP,
    SETTING_LABELS,
    STORAGE_UNITS,
    type StorageUnit,
    validateRedactionDraft,
    validateStartupDraft,
    type SettingsDraft,
  } from './settings-form'

  type SettingsTab = 'databases' | 'redaction' | 'startup' | 'appearance'

  const SEASON_ICONS: Record<Season, typeof FlowerIcon> = {
    haru: FlowerIcon,
    natsu: Sun03Icon,
    aki: Leaf02Icon,
    fuyu: SnowflakeIcon,
  }

  function defaultTab(managed: boolean): SettingsTab {
    if (managed) return 'databases'
    return 'startup'
  }

  let {
    element = $bindable<HTMLDialogElement | null>(null),
    snapshot,
    sessions = null,
    hideOpenBrowser = false,
    saving = false,
    restarting = false,
    sessionsBusy = false,
    errorMessage = '',
    statusMessage = '',
    sessionsError = '',
    onSave,
    onRestart,
    onSelectSession,
    onCreateSession,
    onClearSessionsError,
    onClearStatus,
    onClose,
  }: {
    element?: HTMLDialogElement | null
    snapshot: SettingsSnapshot | null
    sessions?: DatabaseList | null
    hideOpenBrowser?: boolean
    saving?: boolean
    restarting?: boolean
    sessionsBusy?: boolean
    errorMessage?: string
    statusMessage?: string
    sessionsError?: string
    onSave: (saved: SavedSettings) => Promise<void>
    onRestart?: () => Promise<void>
    onSelectSession?: (name: string) => Promise<void>
    onCreateSession?: (name: string) => Promise<void>
    onClearSessionsError?: () => void
    onClearStatus?: () => void
    onClose?: () => void
  } = $props()

  const baseID = $props.id()
  const panelID = `${baseID}-panel`
  const formID = `${baseID}-startup-form`

  let activeTab = $state<SettingsTab>('startup')
  let tabChosen = $state(false)
  let sessionResetKey = $state(0)
  let openHelp = $state<Exclude<SettingField, 'openBrowser'> | null>(null)
  let endpointTouched = $state(false)
  let lastSavedTab = $state<'redaction' | 'startup' | null>(null)
  let escapedHelp = false
  let hydratedSnapshot: SettingsSnapshot | null = null

  let draft = $state<SettingsDraft>({
    host: 'localhost',
    httpPort: '4318',
    grpcPort: '4317',
    browserPort: '8000',
    openBrowser: true,
    dbMaxSize: '2',
    dbMaxSizeUnit: 'GB',
    dbMaxMemory: '2',
    dbMaxMemoryUnit: 'GB',
    selfTelemetryEnabled: false,
    selfTelemetryEndpoint: '',
    blockedKeyPatterns: '',
    blockedValues: '',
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
        endpointTouched = false
      }
    })
  })

  const theme = $derived(getTheme(themeSignal.value || undefined))
  const showingDatabases = $derived(
    Boolean(sessions?.managed) && activeTab === 'databases'
  )
  const showingRedaction = $derived(activeTab === 'redaction')
  const showingStartup = $derived(
    activeTab === 'startup' || (!sessions?.managed && activeTab === 'databases')
  )
  const showingFormTab = $derived(showingStartup || showingRedaction)
  const showingFormFooter = $derived(showingFormTab && Boolean(snapshot))
  const showingAppearance = $derived(activeTab === 'appearance')

  const errors = $derived(
    showingRedaction
      ? validateRedactionDraft(draft)
      : validateStartupDraft(draft)
  )
  const hasErrors = $derived(Object.keys(errors).length > 0)
  const anyDirty = $derived(snapshot ? isDraftDirty(draft, snapshot) : false)
  const dirty = $derived(
    snapshot
      ? showingRedaction
        ? isRedactionDraftDirty(draft, snapshot)
        : isStartupDraftDirty(draft, snapshot)
      : false
  )
  const busy = $derived(saving || sessionsBusy || restarting)
  const canReset = $derived(
    snapshot
      ? showingRedaction
        ? hasNonDefaultRedactionValues(draft, snapshot.defaults)
        : hasNonDefaultStartupValues(draft, snapshot.defaults, {
            ignoreOpenBrowser: hideOpenBrowser,
          })
      : false
  )
  const redactionNeedsRestart = $derived(
    Boolean(
      snapshot?.restartRequiredFields.some(
        field => field === 'blockedKeyPatterns' || field === 'blockedValues'
      )
    )
  )
  const tabNeedsRestart = $derived(
    showingRedaction
      ? redactionNeedsRestart
      : Boolean(snapshot?.restartRequired)
  )
  const showRestartNow = $derived(
    Boolean(onRestart) && (restarting || (tabNeedsRestart && !dirty))
  )
  const activeStatusMessage = $derived.by(() => {
    if (showingRedaction) {
      if (
        lastSavedTab === 'startup' &&
        statusMessage === 'Saved · restart to apply'
      ) {
        return ''
      }
      if (
        !redactionNeedsRestart &&
        statusMessage === 'Saved · restart to apply'
      ) {
        return 'Settings saved.'
      }
      return statusMessage
    }
    if (
      showingStartup &&
      lastSavedTab === 'redaction' &&
      statusMessage === 'Settings saved.'
    ) {
      return ''
    }
    return statusMessage
  })
  const footerNote = $derived(
    restarting
      ? ''
      : activeStatusMessage ||
          (tabNeedsRestart && !dirty ? 'Restart to apply' : '')
  )

  $effect(() => {
    const nextDefault = defaultTab(Boolean(sessions?.managed))
    untrack(() => {
      if (!element?.open && !tabChosen && !anyDirty) {
        activeTab = nextDefault
      }
    })
  })

  $effect(() => {
    const dialog = element
    if (!dialog) return

    let pointerDownOutside = false
    let pointerDownInsideHelp = false
    let pointerPressed = false

    const isOutsideDialog = (event: MouseEvent) => {
      const rect = dialog.getBoundingClientRect()
      return !(
        rect.top <= event.clientY &&
        event.clientY <= rect.top + rect.height &&
        rect.left <= event.clientX &&
        event.clientX <= rect.left + rect.width
      )
    }

    const isInsideOpenHelp = (target: EventTarget | null) => {
      if (!openHelp || !(target instanceof Node)) return false
      const row = dialog.querySelector(`[data-help-row="${openHelp}"]`)
      const note = document.getElementById(noteID(openHelp))
      return Boolean(row?.contains(target) || note?.contains(target))
    }

    const handleClose = () => {
      const current = snapshot
      if (current) {
        draft = draftFromSnapshot(current)
        hydratedSnapshot = current
      }
      openHelp = null
      escapedHelp = false
      endpointTouched = false
      lastSavedTab = null
      pointerPressed = false
      pointerDownInsideHelp = false
      sessionResetKey += 1
      tabChosen = false
      activeTab = defaultTab(Boolean(sessions?.managed))
      onClose?.()
    }

    const handlePointerDown = (event: MouseEvent) => {
      pointerPressed = true
      pointerDownInsideHelp = isInsideOpenHelp(event.target)
      pointerDownOutside =
        !supportsClosedBy && event.target === dialog && isOutsideDialog(event)
    }

    const handlePointerUp = () => {
      if (!pointerPressed) return
      queueMicrotask(() => {
        if (!pointerPressed) return
        pointerPressed = false
        if (
          openHelp &&
          !pointerDownInsideHelp &&
          !isInsideOpenHelp(document.activeElement)
        ) {
          openHelp = null
        }
        pointerDownInsideHelp = false
      })
    }

    const handleFocusIn = (event: FocusEvent) => {
      if (pointerPressed) return
      if (openHelp && !isInsideOpenHelp(event.target)) {
        openHelp = null
      }
    }

    const handleClick = (event: MouseEvent) => {
      pointerPressed = false
      const startedInsideHelp = pointerDownInsideHelp
      pointerDownInsideHelp = false
      if (openHelp && !startedInsideHelp && !isInsideOpenHelp(event.target)) {
        openHelp = null
      }
      if (!supportsClosedBy) {
        const shouldClose =
          pointerDownOutside &&
          event.target === dialog &&
          isOutsideDialog(event)
        pointerDownOutside = false
        if (shouldClose && !busy) dialog.close()
      }
    }

    dialog.addEventListener('close', handleClose)
    dialog.addEventListener('pointerdown', handlePointerDown)
    window.addEventListener('pointerup', handlePointerUp)
    window.addEventListener('pointercancel', handlePointerUp)
    dialog.addEventListener('focusin', handleFocusIn)
    dialog.addEventListener('click', handleClick)

    return () => {
      dialog.removeEventListener('close', handleClose)
      dialog.removeEventListener('pointerdown', handlePointerDown)
      window.removeEventListener('pointerup', handlePointerUp)
      window.removeEventListener('pointercancel', handlePointerUp)
      dialog.removeEventListener('focusin', handleFocusIn)
      dialog.removeEventListener('click', handleClick)
    }
  })

  function selectTab(id: string) {
    if (
      (id === 'databases' ||
        id === 'redaction' ||
        id === 'appearance' ||
        id === 'startup') &&
      id !== activeTab
    ) {
      tabChosen = true
      activeTab = id
      openHelp = null
      onClearSessionsError?.()
    }
  }

  function fieldID(field: SettingField): string {
    return `${baseID}-${field}`
  }

  function errorID(field: SettingField): string {
    return `${baseID}-${field}-err`
  }

  function noteID(field: Exclude<SettingField, 'openBrowser'>): string {
    return `${baseID}-${field}-note`
  }

  function runningID(field: SettingField): string {
    return `${baseID}-${field}-running`
  }

  function visibleError(field: SettingField): string | undefined {
    if (
      field === 'selfTelemetryEndpoint' &&
      draft.selfTelemetryEndpoint.trim() === '' &&
      !endpointTouched
    ) {
      return undefined
    }
    return errors[field]
  }

  function describedBy(
    field: Exclude<SettingField, 'openBrowser'>,
    hasRunning: boolean
  ): string {
    const ids: string[] = []
    if (visibleError(field)) ids.push(errorID(field))
    if (hasRunning) ids.push(runningID(field))
    ids.push(noteID(field))
    return ids.join(' ')
  }

  function toggleHelp(field: Exclude<SettingField, 'openBrowser'>) {
    openHelp = openHelp === field ? null : field
  }

  function handleDialogKeydown(event: KeyboardEvent) {
    if (event.key !== 'Escape') return
    if (busy) {
      event.preventDefault()
      event.stopPropagation()
      return
    }
    if (openHelp !== null) {
      event.preventDefault()
      event.stopPropagation()
      openHelp = null
      escapedHelp = true
      queueMicrotask(() => {
        escapedHelp = false
      })
    }
  }

  function handleDialogCancel(event: Event) {
    if (busy || escapedHelp || openHelp !== null) {
      event.preventDefault()
      openHelp = null
      escapedHelp = false
    }
  }

  function editDraft(mutate: () => void) {
    mutate()
    lastSavedTab = null
    if (statusMessage) onClearStatus?.()
  }

  function resetToDefaults() {
    if (!snapshot || busy) return
    lastSavedTab = null
    if (showingRedaction) {
      draft.blockedKeyPatterns = snapshot.defaults.blockedKeyPatterns.join('\n')
      draft.blockedValues = snapshot.defaults.blockedValues.join('\n')
      openHelp = null
      if (statusMessage) onClearStatus?.()
      return
    }
    const nextDraft = draftFromValues(snapshot.defaults)
    nextDraft.blockedKeyPatterns = draft.blockedKeyPatterns
    nextDraft.blockedValues = draft.blockedValues
    if (hideOpenBrowser) {
      nextDraft.openBrowser =
        snapshot.saved.openBrowser ?? snapshot.defaults.openBrowser
    }
    draft = nextDraft
    openHelp = null
    endpointTouched = false
    if (statusMessage) onClearStatus?.()
  }

  async function submitDraft() {
    if (!snapshot || busy || hasErrors || !dirty) return
    const previous = snapshot
    const savingRedaction = showingRedaction
    const payload = savingRedaction
      ? buildSavedRedactionPayload(draft, snapshot.defaults, snapshot.saved)
      : buildSavedStartupPayload(draft, snapshot.defaults, snapshot.saved)
    lastSavedTab = savingRedaction ? 'redaction' : 'startup'
    await onSave(payload)
    if (snapshot && snapshot !== previous) {
      const refreshed = draftFromSnapshot(snapshot)
      if (savingRedaction) {
        draft.blockedKeyPatterns = refreshed.blockedKeyPatterns
        draft.blockedValues = refreshed.blockedValues
      } else {
        draft = {
          ...refreshed,
          blockedKeyPatterns: draft.blockedKeyPatterns,
          blockedValues: draft.blockedValues,
        }
        endpointTouched = false
      }
      hydratedSnapshot = snapshot
    }
  }

  async function handleSubmit(event: SubmitEvent) {
    event.preventDefault()
    if (draft.selfTelemetryEnabled) endpointTouched = true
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

{#snippet appearanceTabIcon()}
  {#key theme.season}
    <HugeiconsIcon
      icon={SEASON_ICONS[theme.season]}
      size={16}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  {/key}
{/snippet}

{#snippet redactionTabIcon()}
  <HugeiconsIcon
    icon={ViewOffSlashIcon}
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

{#snippet helpButton(
  field: Exclude<SettingField, 'openBrowser'>,
  label: string
)}
  {@const isOpen = openHelp === field}
  <button
    type="button"
    class="settings-help btn btn-link btn-sm btn-circle no-underline"
    aria-label={`About ${label}`}
    aria-expanded={isOpen}
    aria-controls={noteID(field)}
    onclick={() => toggleHelp(field)}
  >
    <QuestionMarkIcon class="h-[17px] w-[17px] shrink-0" aria-hidden="true" />
  </button>
{/snippet}

{#snippet disclosureNote(
  field: Exclude<SettingField, 'openBrowser'>,
  helpLine: string
)}
  {@const isOpen = openHelp === field}
  <div id={noteID(field)} class="settings-note" hidden={!isOpen}>
    <p class="settings-hint text-base-content">{helpLine}</p>
  </div>
{/snippet}

{#snippet textFieldRow(
  field: Exclude<
    SettingField,
    | 'openBrowser'
    | 'dbMaxSize'
    | 'dbMaxMemory'
    | 'blockedKeyPatterns'
    | 'blockedValues'
  >,
  value: string,
  onInput: (next: string) => void,
  numeric = false,
  tabular = numeric
)}
  {#if snapshot}
    {@const fieldError = visibleError(field)}
    {@const runningLine = runningValueBadge(field, snapshot)}
    {@const helpLine = SETTING_HELP[field]}
    <div class="settings-row" data-help-row={field}>
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      <div class="input-surface settings-field__input settings-row__control">
        <input
          id={fieldID(field)}
          type="text"
          inputmode={numeric ? 'numeric' : undefined}
          aria-label={SETTING_LABELS[field]}
          class="input-surface__input min-w-0 w-full"
          class:input-error={Boolean(fieldError)}
          class:tabular-nums={tabular}
          {value}
          aria-invalid={fieldError ? 'true' : undefined}
          aria-describedby={describedBy(field, Boolean(runningLine))}
          oninput={event => {
            const next = event.currentTarget.value
            if (field === 'selfTelemetryEndpoint' && next.trim() !== '') {
              endpointTouched = true
            }
            editDraft(() => onInput(next))
          }}
          onblur={() => {
            if (field === 'selfTelemetryEndpoint') endpointTouched = true
          }}
        />
      </div>
      {@render helpButton(field, SETTING_LABELS[field])}
    </div>
    {@render disclosureNote(field, helpLine)}
    {#if fieldError}
      <div class="settings-error">
        <FieldErrorMessage id={errorID(field)} message={fieldError} />
      </div>
    {/if}
  {/if}
{/snippet}

{#snippet sizeUnitFieldRow(
  field: 'dbMaxSize' | 'dbMaxMemory',
  value: string,
  unit: StorageUnit,
  onValueInput: (next: string) => void,
  onUnitChange: (next: StorageUnit) => void
)}
  {#if snapshot}
    {@const fieldError = errors[field]}
    {@const runningLine = runningValueBadge(field, snapshot)}
    <div class="settings-row" data-help-row={field}>
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      <div
        class="input-surface settings-field__input settings-field__input--trailing settings-row__control"
      >
        <input
          id={fieldID(field)}
          type="text"
          inputmode="numeric"
          aria-label={SETTING_LABELS[field]}
          class="input-surface__input min-w-0 w-full tabular-nums"
          class:input-error={Boolean(fieldError)}
          {value}
          aria-invalid={fieldError ? 'true' : undefined}
          aria-describedby={describedBy(field, Boolean(runningLine))}
          oninput={event => {
            const next = event.currentTarget.value
            editDraft(() => onValueInput(next))
          }}
        />
        <span class="relative inline-flex flex-none items-center">
          <select
            class="select page-size-select settings-unit"
            aria-label={`${SETTING_LABELS[field]} unit`}
            value={unit}
            onchange={event => {
              const next = event.currentTarget.value
              if (isStorageUnit(next)) {
                editDraft(() => onUnitChange(next))
              }
            }}
          >
            {#each STORAGE_UNITS as unitOption (unitOption)}
              <option value={unitOption}>{unitOption}</option>
            {/each}
          </select>
          <svg
            class="popover-indicator size-3 settings-unit__caret"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.5"
            aria-hidden="true"
          >
            <path d="m6 9 6 6 6-6" />
          </svg>
        </span>
      </div>
      {@render helpButton(field, SETTING_LABELS[field])}
    </div>
    {@render disclosureNote(field, SETTING_HELP[field])}
    {#if fieldError}
      <div class="settings-error">
        <FieldErrorMessage id={errorID(field)} message={fieldError} />
      </div>
    {/if}
  {/if}
{/snippet}

{#snippet patternFieldRow(
  field: 'blockedKeyPatterns' | 'blockedValues',
  value: string,
  placeholder: string,
  onInput: (next: string) => void
)}
  {#if snapshot}
    {@const fieldError = visibleError(field)}
    {@const runningLine = runningValueBadge(field, snapshot)}
    {@const helpLine = SETTING_HELP[field]}
    <div class="settings-pattern-row" data-help-row={field}>
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      <div
        class="input-surface settings-textarea-surface settings-pattern-row__control"
      >
        <textarea
          id={fieldID(field)}
          rows="3"
          spellcheck="false"
          {placeholder}
          aria-label={SETTING_LABELS[field]}
          class="input-surface__input settings-textarea min-w-0 w-full font-mono text-xs leading-relaxed"
          class:input-error={Boolean(fieldError)}
          {value}
          aria-invalid={fieldError ? 'true' : undefined}
          aria-describedby={describedBy(field, Boolean(runningLine))}
          oninput={event => {
            const next = event.currentTarget.value
            editDraft(() => onInput(next))
          }}></textarea>
      </div>
      {@render helpButton(field, SETTING_LABELS[field])}
    </div>
    {@render disclosureNote(field, helpLine)}
    {#if fieldError}
      <div class="settings-error">
        <FieldErrorMessage id={errorID(field)} message={fieldError} />
      </div>
    {/if}
  {/if}
{/snippet}

<dialog
  bind:this={element}
  class="settings-dialog popover-surface"
  aria-label="Settings"
  closedby={busy ? 'none' : 'any'}
  tabindex="-1"
  onkeydown={handleDialogKeydown}
  oncancel={handleDialogCancel}
>
  {#snippet headerTabs()}
    {@const tabs: PaneTab[] = [
      ...(sessions?.managed
        ? [{ id: 'databases', label: 'Databases', icon: databasesTabIcon }]
        : []),
      { id: 'redaction', label: 'Redaction', icon: redactionTabIcon },
      { id: 'startup', label: 'Startup', icon: startupTabIcon },
      { id: 'appearance', label: 'Appearance', icon: appearanceTabIcon },
    ]}
    <PaneHeader
      mode="title-tabs"
      title="Settings"
      {tabs}
      activeID={showingStartup ? 'startup' : activeTab}
      onSelect={selectTab}
      tabPanelID={panelID}
      ariaLabel="Settings sections"
      rounded={false}
    />
  {/snippet}
  {@render headerTabs()}

  <div
    id={panelID}
    role="tabpanel"
    aria-labelledby={paneTabID(panelID, showingStartup ? 'startup' : activeTab)}
    class="settings-dialog__body"
    class:settings-dialog__body--no-footer={!showingFormFooter}
  >
    {#if showingDatabases && sessions?.managed && onSelectSession && onCreateSession}
      <SettingsSessionsSection
        {sessions}
        {busy}
        errorMessage={sessionsError}
        resetKey={sessionResetKey}
        onSelect={onSelectSession}
        onCreate={onCreateSession}
        onClearError={onClearSessionsError}
      />
    {:else if showingAppearance}
      <SettingsAppearanceSection />
    {:else if showingFormTab && !snapshot}
      {#if errorMessage}
        <div class="settings-error">
          <FieldErrorMessage message={errorMessage} />
        </div>
      {:else}
        <p class="text-sm text-subtle" role="status">Loading settings…</p>
      {/if}
    {:else if showingRedaction && snapshot}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={busy}>
          <legend class="sr-only">Redaction</legend>
          <div class="settings-group">
            {@render patternFieldRow(
              'blockedKeyPatterns',
              draft.blockedKeyPatterns,
              'One regex per line, e.g. (?i)^customer_id$',
              next => {
                draft.blockedKeyPatterns = next
              }
            )}
            {@render patternFieldRow(
              'blockedValues',
              draft.blockedValues,
              'One regex per line, e.g. acme_live_[A-Za-z0-9]+',
              next => {
                draft.blockedValues = next
              }
            )}
          </div>
        </fieldset>
      </form>
    {:else if showingStartup && snapshot}
      {@const openBrowserRunning = runningValueBadge('openBrowser', snapshot)}
      {@const telemetryRunning = runningValueBadge(
        'selfTelemetryEndpoint',
        snapshot
      )}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => void handleSubmit(event)}
      >
        <fieldset class="settings-section" disabled={busy}>
          <legend class="sr-only">Startup</legend>
          <div class="settings-group">
            {@render textFieldRow(
              'host',
              draft.host,
              next => {
                draft.host = next
              },
              false
            )}
            {@render textFieldRow(
              'browserPort',
              draft.browserPort,
              next => {
                draft.browserPort = next
              },
              true
            )}
            {@render textFieldRow(
              'httpPort',
              draft.httpPort,
              next => {
                draft.httpPort = next
              },
              true
            )}
            {@render textFieldRow(
              'grpcPort',
              draft.grpcPort,
              next => {
                draft.grpcPort = next
              },
              true
            )}
            {@render sizeUnitFieldRow(
              'dbMaxSize',
              draft.dbMaxSize,
              draft.dbMaxSizeUnit,
              next => {
                draft.dbMaxSize = next
              },
              next => {
                draft.dbMaxSizeUnit = next
              }
            )}
            {@render sizeUnitFieldRow(
              'dbMaxMemory',
              draft.dbMaxMemory,
              draft.dbMaxMemoryUnit,
              next => {
                draft.dbMaxMemory = next
              },
              next => {
                draft.dbMaxMemoryUnit = next
              }
            )}
          </div>

          <div class="settings-group settings-group--compact">
            {#if !hideOpenBrowser}
              <div class="settings-row settings-row--check">
                <label
                  class="settings-input-label"
                  for={fieldID('openBrowser')}
                >
                  {SETTING_LABELS.openBrowser}
                </label>
                {#if openBrowserRunning}
                  <span
                    id={runningID('openBrowser')}
                    class="settings-running-value"
                  >
                    {openBrowserRunning}
                  </span>
                {/if}
                <span class="settings-row__control settings-row__check">
                  <Checkbox
                    id={fieldID('openBrowser')}
                    label={SETTING_LABELS.openBrowser}
                    checked={draft.openBrowser}
                    disabled={busy}
                    describedBy={openBrowserRunning
                      ? runningID('openBrowser')
                      : undefined}
                    onchange={checked => {
                      editDraft(() => {
                        draft.openBrowser = checked
                      })
                    }}
                  />
                </span>
              </div>
            {/if}

            <div class="settings-row settings-row--check">
              <label
                class="settings-input-label"
                for={`${baseID}-selfTelemetryEnabled`}
              >
                Viewer telemetry
              </label>
              {#if !draft.selfTelemetryEnabled && telemetryRunning}
                <span
                  id={runningID('selfTelemetryEndpoint')}
                  class="settings-running-value"
                >
                  {telemetryRunning}
                </span>
              {/if}
              <span class="settings-row__control settings-row__check">
                <Checkbox
                  id={`${baseID}-selfTelemetryEnabled`}
                  label="Viewer telemetry"
                  checked={draft.selfTelemetryEnabled}
                  disabled={busy}
                  describedBy={!draft.selfTelemetryEnabled && telemetryRunning
                    ? runningID('selfTelemetryEndpoint')
                    : undefined}
                  onchange={checked => {
                    editDraft(() => {
                      draft.selfTelemetryEnabled = checked
                    })
                    endpointTouched = false
                    if (openHelp === 'selfTelemetryEndpoint') {
                      openHelp = null
                    }
                  }}
                />
              </span>
            </div>

            {#if draft.selfTelemetryEnabled}
              {@render textFieldRow(
                'selfTelemetryEndpoint',
                draft.selfTelemetryEndpoint,
                next => {
                  draft.selfTelemetryEndpoint = next
                },
                false
              )}
            {/if}
          </div>
        </fieldset>
      </form>
    {/if}
  </div>

  {#if showingFormFooter && errorMessage}
    <div class="settings-dialog__status">
      <div class="settings-error settings-error--status">
        <FieldErrorMessage message={errorMessage} />
      </div>
    </div>
  {/if}

  {#if showingFormFooter}
    <footer class="settings-dialog__footer">
      {#if footerNote}
        <p class="settings-footer-note text-xs text-subtle" role="status">
          {footerNote}
        </p>
      {/if}
      <div class="filter-actions settings-dialog__actions ml-auto">
        <button
          type="button"
          class="btn btn-sm btn-ghost text-subtle"
          title={showingRedaction
            ? 'Reset redaction patterns to defaults'
            : 'Reset startup settings to defaults'}
          disabled={!canReset || busy}
          onclick={resetToDefaults}
        >
          Reset
        </button>
        {#if showRestartNow}
          <button
            type="button"
            class="btn btn-sm btn-ghost text-primary"
            disabled={busy}
            onclick={() => void onRestart?.()}
          >
            {restarting ? 'Restarting…' : 'Restart now'}
          </button>
        {:else}
          <button
            type="submit"
            form={formID}
            class="btn btn-sm btn-ghost text-primary"
            disabled={!snapshot || busy || hasErrors || !dirty}
          >
            {saving ? 'Applying…' : 'Apply'}
          </button>
        {/if}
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
    width: min(41rem, calc(100vw - 2rem));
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
    background-color: rgb(0 0 0 / 40%);
  }

  .settings-dialog__body {
    @apply flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-4 py-3;
    overscroll-behavior: contain;
  }

  .settings-dialog__body--no-footer {
    padding-bottom: 1rem;
  }

  .settings-dialog__status {
    @apply shrink-0 px-4 pt-2.5 pb-1 text-sm;
  }

  .settings-form {
    @apply flex flex-col gap-4;
  }

  .settings-section {
    @apply m-0 flex flex-col gap-4 border-0 p-0;
  }

  .settings-group {
    @apply flex min-w-0 flex-col gap-3;
  }

  .settings-group--compact {
    @apply gap-2;
  }

  .settings-row {
    @apply grid min-w-0 items-center;
    grid-template-columns: auto minmax(0, 1fr) calc(100% - 12.5rem - 0.75rem);
  }

  .settings-row--check {
    min-height: 2.125rem;
  }

  .settings-input-label {
    @apply cursor-pointer text-sm font-normal whitespace-nowrap text-subtle;
    grid-column: 1;
    grid-row: 1;
    padding-left: 13px;
    padding-right: 2px;
  }

  .settings-section:disabled .settings-input-label {
    cursor: default;
  }

  .settings-running-value {
    @apply min-w-0 text-xs leading-tight tabular-nums text-primary;
    grid-column: 1 / 3;
    grid-row: 2;
    padding-left: 13px;
    padding-right: 0.75rem;
    overflow-wrap: anywhere;
  }

  .settings-row__control {
    grid-column: 3;
    grid-row: 1;
  }

  .settings-row:has(.settings-running-value) .settings-row__control {
    grid-row: 1 / 3;
    align-self: center;
  }

  .settings-pattern-row {
    @apply grid min-w-0 items-center;
    grid-template-columns: auto minmax(0, 1fr);
    row-gap: 0.375rem;
  }

  .settings-pattern-row .settings-running-value {
    grid-column: 1 / -1;
    grid-row: 2;
    padding-right: 13px;
  }

  .settings-pattern-row__control {
    grid-column: 1 / -1;
    grid-row: 2;
  }

  .settings-pattern-row:has(.settings-running-value)
    .settings-pattern-row__control {
    grid-row: 3;
  }

  .settings-textarea-surface {
    @apply flex w-full;
    border-radius: 0.75rem;
    padding: 0.5rem 0.75rem;
  }

  .settings-textarea {
    height: auto;
    min-height: 4rem;
    max-height: 10rem;
    resize: vertical;
  }

  @media (hover: hover) {
    .settings-pattern-row:hover .settings-help {
      opacity: 1;
    }
  }

  .settings-field__input {
    @apply flex w-full items-center;
    height: calc(var(--control-target-size) + 2px);
    padding-left: 0.75rem;
    padding-right: 0.75rem;
  }

  .settings-field__input--trailing {
    padding-right: 2px;
    gap: 2px;
  }

  .settings-row__check {
    display: flex;
    justify-self: end;
    align-items: center;
    padding-right: 13px;
  }

  .settings-help {
    grid-column: 2;
    grid-row: 1;
    justify-self: start;
    margin: -6px 0 -6px -4px;
    flex: none;
    opacity: 0;
    color: var(--color-muted);
    background: transparent;
    border: 0;
    box-shadow: none;
    text-decoration: none;
    transition: none;
  }

  @media (hover: hover) {
    .settings-row:hover .settings-help {
      opacity: 1;
    }
  }

  @media (hover: none) {
    .settings-help {
      opacity: 1;
    }
  }

  .settings-help:focus-visible,
  .settings-help[aria-expanded='true'] {
    opacity: 1;
  }

  .settings-help:hover,
  .settings-help:focus-visible {
    background: transparent;
    border: 0;
    text-decoration: none;
  }

  .settings-help:hover,
  .settings-help[aria-expanded='true'] {
    color: var(--color-base-content);
  }

  .settings-note,
  .settings-error {
    @apply flex flex-col gap-1 rounded-xl;
    padding: 0.5rem 13px;
    margin-top: -0.25rem;
  }

  .settings-note {
    background-color: var(--color-highlight-low);
  }

  .settings-note[hidden] {
    display: none;
  }

  .settings-error {
    background-color: color-mix(in oklab, var(--color-error) 12%, transparent);
  }

  .settings-error--status {
    margin-top: 0;
  }

  .settings-error :global(.field-error-message) {
    @apply text-xs leading-relaxed;
  }

  .settings-hint {
    @apply text-xs leading-relaxed;
  }

  .settings-unit {
    appearance: none;
    background-image: none;
    border-radius: 9999px;
    padding-left: 0.625rem;
    padding-right: 1.625rem;
    color: var(--color-base-content);
  }

  .settings-unit__caret {
    position: absolute;
    right: 0.625rem;
    pointer-events: none;
  }

  @container (width < 26rem) {
    .settings-row:not(.settings-row--check) {
      grid-template-columns: auto minmax(0, 1fr);
      row-gap: 0.25rem;
    }

    .settings-row:not(.settings-row--check) .settings-running-value {
      grid-column: 1 / -1;
      grid-row: 2;
      padding-right: 13px;
    }

    .settings-row:not(.settings-row--check) .settings-row__control {
      grid-column: 1 / -1;
      grid-row: 2;
    }

    .settings-row:not(.settings-row--check):has(.settings-running-value)
      .settings-row__control {
      grid-column: 1 / -1;
      grid-row: 3;
    }

    .settings-row--check {
      grid-template-columns: auto minmax(0, 1fr) auto;
    }

    .settings-row--check .settings-row__control {
      grid-column: 3;
      grid-row: 1;
    }

    .settings-row--check:has(.settings-running-value) .settings-row__control {
      grid-column: 3;
      grid-row: 1 / 3;
      align-self: center;
    }
  }

  .settings-dialog__footer {
    @apply flex shrink-0 flex-wrap items-center justify-end gap-2 px-4 pt-1 pb-3;
  }

  .settings-footer-note {
    padding-left: 13px;
    margin-right: auto;
  }

  .settings-dialog__actions {
    @apply -mr-3 pt-0;
  }

  .settings-dialog__footer :global(.btn) {
    transition: none;
  }

  .settings-dialog__footer :global(.btn:disabled) {
    @apply bg-transparent text-muted;
  }
</style>
