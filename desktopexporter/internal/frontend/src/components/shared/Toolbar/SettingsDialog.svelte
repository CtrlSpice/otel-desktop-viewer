<script lang="ts">
  import { tick, untrack } from 'svelte'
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
  import InlineFieldActions from '../InlineFieldActions.svelte'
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
    areSettingsSnapshotsEqual,
    buildResetRedactionPayload,
    buildResetStartupPayload,
    buildSavedSingleFieldPayload,
    draftFromSnapshot,
    hasNonDefaultSavedRedaction,
    hasNonDefaultSavedStartup,
    isDraftDirty,
    isSettingFieldDirty,
    isStorageUnit,
    mergeDraftWithSnapshot,
    REDACTION_FIELDS,
    revertSettingFieldDraft,
    runningValueBadge,
    SETTING_HELP,
    SETTING_LABELS,
    STARTUP_FIELDS,
    STORAGE_UNITS,
    type StorageUnit,
    type SettingsDraft,
    validateSingleSettingField,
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
    onClearError,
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
    onClearError?: () => void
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
  let escapedField = false
  let inFlightLocalSave = false
  let hydratedSnapshot: SettingsSnapshot | null = null

  type ControlKey = SettingField | 'selfTelemetryEnabled'
  const fieldControls: Partial<Record<ControlKey, HTMLElement>> = {}

  function registerControl(node: HTMLElement, key: ControlKey) {
    const target = node.matches('input, textarea, select')
      ? node
      : (node.querySelector<HTMLElement>('input, textarea, select') ?? node)
    fieldControls[key] = target
    return {
      destroy() {
        if (fieldControls[key] === target) {
          delete fieldControls[key]
        }
      },
    }
  }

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
    const current = snapshot ? $state.snapshot(snapshot) : null
    if (!current || inFlightLocalSave) return
    untrack(() => {
      if (hydratedSnapshot === null) {
        draft = draftFromSnapshot(current)
        hydratedSnapshot = current
        endpointTouched = false
        return
      }
      if (!areSettingsSnapshotsEqual(current, hydratedSnapshot)) {
        const telemetryWasDirty = isSettingFieldDirty(
          'selfTelemetryEndpoint',
          draft,
          hydratedSnapshot
        )
        draft = mergeDraftWithSnapshot(draft, current, hydratedSnapshot)
        hydratedSnapshot = current
        if (!telemetryWasDirty) {
          endpointTouched = false
        }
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
  const showingAppearance = $derived(activeTab === 'appearance')

  const anyDirty = $derived(snapshot ? isDraftDirty(draft, snapshot) : false)
  const busy = $derived(saving || sessionsBusy || restarting)
  const canReset = $derived(
    snapshot
      ? showingRedaction
        ? hasNonDefaultSavedRedaction(snapshot)
        : hasNonDefaultSavedStartup(snapshot, {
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
    Boolean(onRestart) && (restarting || tabNeedsRestart)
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
      : activeStatusMessage || (tabNeedsRestart ? 'Restart to apply' : '')
  )
  const hasVisibleFooter = $derived(
    showingFormTab &&
      Boolean(snapshot) &&
      (canReset || showRestartNow || Boolean(footerNote))
  )
  const hasVisibleStatus = $derived(
    showingFormTab && Boolean(snapshot) && Boolean(errorMessage)
  )
  const hasBottomChrome = $derived(hasVisibleFooter || hasVisibleStatus)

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
      const current = snapshot ? $state.snapshot(snapshot) : null
      if (current) {
        draft = draftFromSnapshot(current)
        hydratedSnapshot = current
      }
      openHelp = null
      escapedHelp = false
      escapedField = false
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
      if (snapshot && errorMessage) onClearError?.()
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

  function fieldRawError(field: SettingField): string | undefined {
    return snapshot
      ? validateSingleSettingField(field, draft, snapshot)
      : undefined
  }

  function fieldDirty(field: SettingField): boolean {
    return snapshot ? isSettingFieldDirty(field, draft, snapshot) : false
  }

  function visibleError(field: SettingField): string | undefined {
    if (
      field === 'selfTelemetryEndpoint' &&
      draft.selfTelemetryEndpoint.trim() === '' &&
      !endpointTouched
    ) {
      return undefined
    }
    return fieldRawError(field)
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

  async function focusFieldControl(field: SettingField) {
    await tick()
    if (field === 'selfTelemetryEndpoint' && !draft.selfTelemetryEnabled) {
      fieldControls.selfTelemetryEnabled?.focus({ preventScroll: true })
      return
    }
    fieldControls[field]?.focus({ preventScroll: true })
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
    if (busy || escapedHelp || escapedField || openHelp !== null) {
      event.preventDefault()
      openHelp = null
      escapedHelp = false
      escapedField = false
    }
  }

  function editDraft(mutate: () => void) {
    mutate()
    lastSavedTab = null
    if (statusMessage) onClearStatus?.()
    if (snapshot && errorMessage) onClearError?.()
  }

  async function discardField(field: SettingField, restoreFocus = true) {
    if (!snapshot || busy) return
    const fromTelemetryCheckbox =
      field === 'selfTelemetryEndpoint' && !draft.selfTelemetryEnabled
    draft = revertSettingFieldDraft(field, draft, snapshot)
    if (field === 'selfTelemetryEndpoint') {
      endpointTouched = false
      if (!draft.selfTelemetryEnabled && openHelp === 'selfTelemetryEndpoint') {
        openHelp = null
      }
    }
    lastSavedTab = null
    if (statusMessage) onClearStatus?.()
    if (errorMessage) onClearError?.()
    if (restoreFocus) {
      if (fromTelemetryCheckbox) {
        await tick()
        fieldControls.selfTelemetryEnabled?.focus({ preventScroll: true })
      } else {
        await focusFieldControl(field)
      }
    }
  }

  async function applyField(field: SettingField) {
    if (!snapshot || busy) return
    if (field === 'selfTelemetryEndpoint' && draft.selfTelemetryEnabled) {
      endpointTouched = true
    }
    if (fieldRawError(field) || !fieldDirty(field)) return

    const previous = $state.snapshot(snapshot)
    const rowKey: ControlKey =
      field === 'selfTelemetryEndpoint' && !draft.selfTelemetryEnabled
        ? 'selfTelemetryEnabled'
        : field
    const rowEl = element?.querySelector(`[data-field-row="${rowKey}"]`) ?? null
    const hadFocusInRow = Boolean(
      rowEl &&
      document.activeElement instanceof Node &&
      rowEl.contains(document.activeElement)
    )

    const payload = buildSavedSingleFieldPayload(field, draft, previous)
    const savingRedaction =
      field === 'blockedKeyPatterns' || field === 'blockedValues'
    lastSavedTab = savingRedaction ? 'redaction' : 'startup'
    inFlightLocalSave = true
    try {
      await onSave(payload)
      const latest = snapshot ? $state.snapshot(snapshot) : null
      if (latest && !areSettingsSnapshotsEqual(latest, previous)) {
        draft = mergeDraftWithSnapshot(
          draft,
          latest,
          previous,
          new Set([field])
        )
        hydratedSnapshot = latest
        if (field === 'selfTelemetryEndpoint') {
          endpointTouched = false
        }
      }
    } finally {
      inFlightLocalSave = false
    }

    if (
      hadFocusInRow &&
      (!rowEl ||
        !(document.activeElement instanceof Node) ||
        !rowEl.contains(document.activeElement)) &&
      (document.activeElement === document.body ||
        document.activeElement === null ||
        document.activeElement === element)
    ) {
      await focusFieldControl(field)
    }
  }

  async function resetToDefaults() {
    if (!snapshot || busy || !canReset) return
    const previous = $state.snapshot(snapshot)
    const savingRedaction = showingRedaction
    const payload = savingRedaction
      ? buildResetRedactionPayload(previous)
      : buildResetStartupPayload(previous, {
          ignoreOpenBrowser: hideOpenBrowser,
        })
    const resetFields = savingRedaction ? REDACTION_FIELDS : STARTUP_FIELDS
    lastSavedTab = savingRedaction ? 'redaction' : 'startup'
    openHelp = null
    inFlightLocalSave = true
    try {
      await onSave(payload)
      const latest = snapshot ? $state.snapshot(snapshot) : null
      if (latest && !areSettingsSnapshotsEqual(latest, previous)) {
        draft = mergeDraftWithSnapshot(
          draft,
          latest,
          previous,
          new Set(resetFields)
        )
        hydratedSnapshot = latest
        if (!savingRedaction) {
          endpointTouched = false
        }
      }
    } finally {
      inFlightLocalSave = false
    }
  }

  function handleFieldEscape(field: SettingField, event: KeyboardEvent) {
    if (event.isComposing || event.key !== 'Escape') return
    if (!fieldDirty(field) || openHelp !== null) return
    event.preventDefault()
    event.stopPropagation()
    escapedField = true
    queueMicrotask(() => {
      escapedField = false
    })
    void discardField(field, true)
  }

  function handleCheckboxKeydown(field: SettingField, event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'Enter' && fieldDirty(field)) {
      event.preventDefault()
      void applyField(field)
      return
    }
    handleFieldEscape(field, event)
  }

  function handleSingleLineKeydown(field: SettingField, event: KeyboardEvent) {
    if (event.isComposing) return
    if (event.key === 'Escape') {
      handleFieldEscape(field, event)
      return
    }
    if (event.key !== 'Enter') return
    event.preventDefault()
    if (field === 'selfTelemetryEndpoint' && draft.selfTelemetryEnabled) {
      endpointTouched = true
    }
    void applyField(field)
  }

  function handleTextareaKeydown(
    field: 'blockedKeyPatterns' | 'blockedValues',
    event: KeyboardEvent
  ) {
    if (event.isComposing) return
    if (event.key === 'Escape') {
      handleFieldEscape(field, event)
      return
    }
    if (event.key === 'Enter' && (event.metaKey || event.ctrlKey)) {
      event.preventDefault()
      void applyField(field)
    }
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
  tooltipPlacement: 'top' | 'bottom' = 'bottom',
  tabular = numeric
)}
  {#if snapshot}
    {@const fieldError = visibleError(field)}
    {@const rawError = fieldRawError(field)}
    {@const dirty = fieldDirty(field)}
    {@const runningLine = runningValueBadge(field, snapshot)}
    {@const helpLine = SETTING_HELP[field]}
    <div class="settings-row" data-help-row={field} data-field-row={field}>
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      <div class="settings-row__control">
        <div class="input-surface settings-field__input">
          <input
            use:registerControl={field}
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
            onkeydown={event => handleSingleLineKeydown(field, event)}
            onblur={() => {
              if (field === 'selfTelemetryEndpoint') endpointTouched = true
              if (snapshot && !fieldDirty(field) && !fieldRawError(field)) {
                const baseline = draftFromSnapshot(snapshot)
                if (value !== baseline[field]) {
                  onInput(baseline[field])
                }
              }
            }}
          />
        </div>
        {#if dirty}
          <InlineFieldActions
            fieldLabel={SETTING_LABELS[field]}
            disabled={busy}
            applyDisabled={Boolean(rawError)}
            {tooltipPlacement}
            onDiscard={() => void discardField(field, true)}
            onApply={() => void applyField(field)}
            onEscape={event => handleFieldEscape(field, event)}
          />
        {/if}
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
  onUnitChange: (next: StorageUnit) => void,
  tooltipPlacement: 'top' | 'bottom' = 'bottom'
)}
  {#if snapshot}
    {@const fieldError = fieldRawError(field)}
    {@const dirty = fieldDirty(field)}
    {@const runningLine = runningValueBadge(field, snapshot)}
    <div class="settings-row" data-help-row={field} data-field-row={field}>
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      <div class="settings-row__control">
        <div
          class="input-surface settings-field__input settings-field__input--trailing"
        >
          <input
            use:registerControl={field}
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
            onkeydown={event => handleSingleLineKeydown(field, event)}
            onblur={() => {
              if (snapshot && !fieldDirty(field) && !fieldRawError(field)) {
                const baseline = draftFromSnapshot(snapshot)
                const baseVal =
                  field === 'dbMaxSize'
                    ? baseline.dbMaxSize
                    : baseline.dbMaxMemory
                const baseUnit =
                  field === 'dbMaxSize'
                    ? baseline.dbMaxSizeUnit
                    : baseline.dbMaxMemoryUnit
                if (unit === baseUnit && value !== baseVal) {
                  onValueInput(baseVal)
                } else if (value !== value.trim()) {
                  onValueInput(value.trim())
                }
              }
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
              onkeydown={event => handleSingleLineKeydown(field, event)}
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
        {#if dirty}
          <InlineFieldActions
            fieldLabel={SETTING_LABELS[field]}
            disabled={busy}
            applyDisabled={Boolean(fieldError)}
            {tooltipPlacement}
            onDiscard={() => void discardField(field, true)}
            onApply={() => void applyField(field)}
            onEscape={event => handleFieldEscape(field, event)}
          />
        {/if}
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
  onInput: (next: string) => void,
  tooltipPlacement: 'top' | 'bottom' = 'bottom'
)}
  {#if snapshot}
    {@const fieldError = visibleError(field)}
    {@const dirty = fieldDirty(field)}
    {@const runningLine = runningValueBadge(field, snapshot)}
    {@const helpLine = SETTING_HELP[field]}
    <div
      class="settings-pattern-row"
      data-help-row={field}
      data-field-row={field}
    >
      <label class="settings-input-label" for={fieldID(field)}>
        {SETTING_LABELS[field]}
      </label>
      {#if runningLine}
        <span id={runningID(field)} class="settings-running-value">
          {runningLine}
        </span>
      {/if}
      {#if dirty}
        <div class="settings-pattern-row__actions">
          <InlineFieldActions
            fieldLabel={SETTING_LABELS[field]}
            disabled={busy}
            applyDisabled={Boolean(fieldError)}
            {tooltipPlacement}
            onDiscard={() => void discardField(field, true)}
            onApply={() => void applyField(field)}
            onEscape={event => handleFieldEscape(field, event)}
          />
        </div>
      {/if}
      <div
        class="input-surface settings-textarea-surface settings-pattern-row__control"
      >
        <textarea
          use:registerControl={field}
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
          }}
          onkeydown={event => handleTextareaKeydown(field, event)}
          onblur={() => {
            if (snapshot && !fieldDirty(field) && !fieldRawError(field)) {
              const baseline = draftFromSnapshot(snapshot)
              if (value !== baseline[field]) {
                onInput(baseline[field])
              }
            }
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
    class:settings-dialog__body--no-footer={!hasBottomChrome}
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
        onsubmit={event => event.preventDefault()}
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
              },
              'bottom'
            )}
            {@render patternFieldRow(
              'blockedValues',
              draft.blockedValues,
              'One regex per line, e.g. acme_live_[A-Za-z0-9]+',
              next => {
                draft.blockedValues = next
              },
              'top'
            )}
          </div>
        </fieldset>
      </form>
    {:else if showingStartup && snapshot}
      {@const openBrowserRunning = runningValueBadge('openBrowser', snapshot)}
      {@const openBrowserDirty = fieldDirty('openBrowser')}
      {@const telemetryRunning = runningValueBadge(
        'selfTelemetryEndpoint',
        snapshot
      )}
      {@const telemetryCheckboxDirty =
        !draft.selfTelemetryEnabled && fieldDirty('selfTelemetryEndpoint')}
      <form
        id={formID}
        class="settings-form"
        onsubmit={event => event.preventDefault()}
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
              false,
              'bottom'
            )}
            {@render textFieldRow(
              'browserPort',
              draft.browserPort,
              next => {
                draft.browserPort = next
              },
              true,
              'bottom'
            )}
            {@render textFieldRow(
              'httpPort',
              draft.httpPort,
              next => {
                draft.httpPort = next
              },
              true,
              'bottom'
            )}
            {@render textFieldRow(
              'grpcPort',
              draft.grpcPort,
              next => {
                draft.grpcPort = next
              },
              true,
              'bottom'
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
              },
              'bottom'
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
              },
              'bottom'
            )}
          </div>

          <div class="settings-group settings-group--compact">
            {#if !hideOpenBrowser}
              <div
                class="settings-row settings-row--check"
                data-field-row="openBrowser"
              >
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
                <span
                  class="settings-row__control settings-row__check"
                  class:settings-row__check--dirty={openBrowserDirty}
                  use:registerControl={'openBrowser'}
                >
                  <Checkbox
                    id={fieldID('openBrowser')}
                    label={SETTING_LABELS.openBrowser}
                    checked={draft.openBrowser}
                    disabled={busy}
                    describedBy={openBrowserRunning
                      ? runningID('openBrowser')
                      : undefined}
                    onkeydown={event =>
                      handleCheckboxKeydown('openBrowser', event)}
                    onchange={checked => {
                      editDraft(() => {
                        draft.openBrowser = checked
                      })
                    }}
                  />
                  {#if openBrowserDirty}
                    <InlineFieldActions
                      fieldLabel={SETTING_LABELS.openBrowser}
                      disabled={busy}
                      applyDisabled={false}
                      tooltipPlacement="top"
                      onDiscard={() => void discardField('openBrowser', true)}
                      onApply={() => void applyField('openBrowser')}
                      onEscape={event =>
                        handleFieldEscape('openBrowser', event)}
                    />
                  {/if}
                </span>
              </div>
            {/if}

            <div
              class="settings-row settings-row--check"
              data-field-row="selfTelemetryEnabled"
            >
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
              <span
                class="settings-row__control settings-row__check"
                class:settings-row__check--dirty={telemetryCheckboxDirty}
                use:registerControl={'selfTelemetryEnabled'}
              >
                <Checkbox
                  id={`${baseID}-selfTelemetryEnabled`}
                  label="Viewer telemetry"
                  checked={draft.selfTelemetryEnabled}
                  disabled={busy}
                  describedBy={!draft.selfTelemetryEnabled && telemetryRunning
                    ? runningID('selfTelemetryEndpoint')
                    : undefined}
                  onkeydown={event =>
                    handleCheckboxKeydown('selfTelemetryEndpoint', event)}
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
                {#if telemetryCheckboxDirty}
                  <InlineFieldActions
                    fieldLabel="Viewer telemetry"
                    discardLabel="Discard Viewer telemetry changes"
                    applyLabel="Apply Viewer telemetry"
                    disabled={busy}
                    applyDisabled={false}
                    tooltipPlacement="top"
                    onDiscard={() =>
                      void discardField('selfTelemetryEndpoint', true)}
                    onApply={() => void applyField('selfTelemetryEndpoint')}
                    onEscape={event =>
                      handleFieldEscape('selfTelemetryEndpoint', event)}
                  />
                {/if}
              </span>
            </div>

            {#if draft.selfTelemetryEnabled}
              {@render textFieldRow(
                'selfTelemetryEndpoint',
                draft.selfTelemetryEndpoint,
                next => {
                  draft.selfTelemetryEndpoint = next
                },
                false,
                'top'
              )}
            {/if}
          </div>
        </fieldset>
      </form>
    {/if}
  </div>

  {#if hasVisibleStatus}
    <div
      class="settings-dialog__status"
      class:settings-dialog__status--no-footer={!hasVisibleFooter}
    >
      <div class="settings-error settings-error--status">
        <FieldErrorMessage message={errorMessage} />
      </div>
    </div>
  {/if}

  {#if hasVisibleFooter}
    <footer class="settings-dialog__footer">
      {#if footerNote}
        <p class="settings-footer-note text-xs text-subtle" role="status">
          {footerNote}
        </p>
      {/if}
      {#if canReset || showRestartNow}
        <div class="filter-actions settings-dialog__actions ml-auto">
          {#if canReset}
            <button
              type="button"
              class="btn btn-sm btn-ghost text-subtle"
              title={showingRedaction
                ? 'Reset redaction patterns to defaults'
                : 'Reset startup settings to defaults'}
              disabled={busy}
              onclick={() => void resetToDefaults()}
            >
              Reset
            </button>
          {/if}
          {#if showRestartNow}
            <button
              type="button"
              class="btn btn-sm btn-ghost text-primary"
              disabled={busy}
              onclick={() => void onRestart?.()}
            >
              {restarting ? 'Restarting…' : 'Restart now'}
            </button>
          {/if}
        </div>
      {/if}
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

  .settings-dialog__status--no-footer {
    padding-bottom: 1rem;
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
    display: flex;
    align-items: center;
    gap: 0.375rem;
    min-width: 0;
  }

  .settings-row:has(.settings-running-value) .settings-row__control {
    grid-row: 1 / 3;
    align-self: center;
  }

  .settings-pattern-row {
    @apply grid min-w-0 items-center;
    grid-template-columns: auto minmax(0, 1fr) auto;
    grid-template-rows: minmax(2.125rem, auto);
    row-gap: 0.375rem;
  }

  .settings-pattern-row__actions {
    grid-column: 3;
    grid-row: 1;
    justify-self: end;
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
    @apply flex flex-1 min-w-0 w-full items-center;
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

  .settings-row__check--dirty {
    padding-right: 0;
    gap: 0.75rem;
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

    .settings-row--check .settings-input-label {
      white-space: normal;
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
