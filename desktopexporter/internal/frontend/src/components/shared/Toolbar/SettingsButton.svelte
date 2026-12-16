<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Settings01Icon } from '@hugeicons/core-free-icons'
  import IconButton from '../IconButton.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import { getDataChanges } from '@/contexts/data-changes.svelte'
  import { buildSearch, navigate, readRoute, sessionSwitchHref } from '@/route'
  import { getDesktopBridge } from '@/services/desktop-bridge'
  import { isAbortError, telemetryAPI } from '@/services/telemetry-service'
  import { restoreSavedTheme } from '@/state/theme.svelte'
  import type {
    DatabaseList,
    SavedSettings,
    SettingsSnapshot,
  } from '@/types/api-types'

  const changes = getDataChanges()
  const desktop = getDesktopBridge()

  type SettingsAction = 'idle' | 'saving' | 'restarting' | 'switching-session'

  let snapshot = $state.raw<SettingsSnapshot | null>(null)
  let sessions = $state<DatabaseList | null>(null)
  let action = $state<SettingsAction>('idle')
  let errorMessage = $state('')
  let statusMessage = $state('')
  let sessionsError = $state('')
  let dialogElement = $state<HTMLDialogElement | null>(null)

  const saving = $derived(action === 'saving')
  const restarting = $derived(action === 'restarting')
  const sessionsBusy = $derived(action === 'switching-session')

  let loadController: AbortController | null = null
  let saveController: AbortController | null = null
  let sessionsListController: AbortController | null = null
  let sessionsActionController: AbortController | null = null
  let destroyed = false

  function isSettingsRefreshBlocked(allowWhileRestarting: boolean): boolean {
    return (
      action === 'saving' || (!allowWhileRestarting && action === 'restarting')
    )
  }

  function isSessionsRefreshBlocked(allowWhileRestarting: boolean): boolean {
    return (
      action === 'switching-session' ||
      (!allowWhileRestarting && action === 'restarting')
    )
  }

  async function refreshSettings(
    surfaceErrors: boolean,
    allowWhileRestarting = false
  ) {
    if (destroyed || isSettingsRefreshBlocked(allowWhileRestarting)) {
      return
    }
    loadController?.abort()
    const controller = new AbortController()
    loadController = controller
    try {
      const next = await telemetryAPI.getSettings(controller.signal)
      if (
        !destroyed &&
        !controller.signal.aborted &&
        !isSettingsRefreshBlocked(allowWhileRestarting)
      ) {
        snapshot = next
        errorMessage = ''
        if (
          !next.restartRequired &&
          statusMessage &&
          statusMessage !== 'Viewer restarted.'
        ) {
          statusMessage = ''
        }
      }
    } catch (err) {
      if (destroyed || controller.signal.aborted || isAbortError(err)) return
      if (surfaceErrors) {
        errorMessage = err instanceof Error ? err.message : String(err)
      }
      // Initial probe stays quiet when the settings endpoint is unavailable.
    } finally {
      if (!destroyed && loadController === controller) {
        loadController = null
      }
    }
  }

  async function refreshSessions(
    surfaceErrors: boolean,
    allowWhileRestarting = false
  ) {
    if (destroyed || isSessionsRefreshBlocked(allowWhileRestarting)) {
      return
    }
    sessionsListController?.abort()
    const controller = new AbortController()
    sessionsListController = controller
    try {
      const next = await telemetryAPI.listDatabases(controller.signal)
      if (
        !destroyed &&
        !controller.signal.aborted &&
        !isSessionsRefreshBlocked(allowWhileRestarting)
      ) {
        sessions = next
        sessionsError = ''
      }
    } catch (err) {
      if (destroyed || controller.signal.aborted || isAbortError(err)) return
      if (surfaceErrors) {
        sessionsError = err instanceof Error ? err.message : String(err)
      }
    } finally {
      if (!destroyed && sessionsListController === controller) {
        sessionsListController = null
      }
    }
  }

  onMount(() => {
    restoreSavedTheme()
    void refreshSettings(false)
    void refreshSessions(false)
    const unsubscribeMenu = desktop?.onMenuAction(menuAction => {
      if (menuAction === 'open-settings') void openDialog()
    })
    return () => {
      unsubscribeMenu?.()
    }
  })

  let seenInitialConnect = false
  let prevConnected = false

  $effect(() => {
    const connected = Boolean(changes?.connected)
    if (!connected) {
      prevConnected = false
      return
    }
    if (!prevConnected) {
      prevConnected = true
      if (!seenInitialConnect) {
        seenInitialConnect = true
        return
      }
      void refreshSettings(false)
      void refreshSessions(false)
    }
  })

  function abortReads() {
    if (snapshot !== null) {
      loadController?.abort()
      loadController = null
    }
    if (sessions !== null) {
      sessionsListController?.abort()
      sessionsListController = null
    }
  }

  function abortAll() {
    loadController?.abort()
    loadController = null
    saveController?.abort()
    saveController = null
    sessionsListController?.abort()
    sessionsListController = null
    sessionsActionController?.abort()
    sessionsActionController = null
    action = 'idle'
  }

  onDestroy(() => {
    destroyed = true
    abortAll()
  })

  async function openDialog() {
    if (action !== 'idle') return
    if (dialogElement?.open) {
      dialogElement.focus()
      return
    }
    for (const openModal of document.querySelectorAll('dialog[open]')) {
      if (
        openModal instanceof HTMLDialogElement &&
        openModal !== dialogElement
      ) {
        openModal.close()
      }
    }
    errorMessage = ''
    statusMessage = ''
    sessionsError = ''
    dialogElement?.showModal()
    await tick()
    dialogElement?.focus()
    void refreshSettings(true)
    void refreshSessions(Boolean(sessions?.managed))
  }

  function afterSessionSwitch(next: DatabaseList) {
    sessions = next
    sessionsError = ''
    const currentRoute = readRoute()
    const currentHref =
      currentRoute.path + buildSearch(currentRoute.query) + window.location.hash
    const nextHref = sessionSwitchHref(currentRoute)
    if (nextHref !== currentHref) {
      navigate(nextHref, 'replace')
    }
    changes?.notifySessionChanged()
    dialogElement?.close()
  }

  async function runSessionAction(
    runRequest: (signal: AbortSignal) => Promise<DatabaseList>
  ) {
    if (action !== 'idle') return
    sessionsListController?.abort()
    sessionsListController = null
    sessionsActionController?.abort()
    const controller = new AbortController()
    sessionsActionController = controller
    action = 'switching-session'
    sessionsError = ''
    try {
      const next = await runRequest(controller.signal)
      if (destroyed || controller.signal.aborted) return
      afterSessionSwitch(next)
    } catch (err) {
      if (destroyed || controller.signal.aborted || isAbortError(err)) return
      sessionsError = err instanceof Error ? err.message : String(err)
    } finally {
      if (!destroyed && sessionsActionController === controller) {
        sessionsActionController = null
        action = 'idle'
      }
    }
  }

  async function handleSelectSession(name: string) {
    if (action !== 'idle') return
    if (name === sessions?.active) {
      dialogElement?.close()
      return
    }
    await runSessionAction(signal => telemetryAPI.openDatabase(name, signal))
  }

  async function handleCreateSession(name: string) {
    const trimmed = name.trim()
    if (!trimmed) return
    await runSessionAction(signal => telemetryAPI.newDatabase(trimmed, signal))
  }

  async function handleSave(saved: SavedSettings) {
    if (action !== 'idle') return
    loadController?.abort()
    loadController = null
    saveController?.abort()
    const controller = new AbortController()
    saveController = controller
    action = 'saving'
    errorMessage = ''
    statusMessage = ''
    try {
      const next = await telemetryAPI.updateSettings(saved, controller.signal)
      if (destroyed || controller.signal.aborted) return
      snapshot = next
      statusMessage = next.restartRequired
        ? 'Saved · restart to apply'
        : 'Settings saved.'
    } catch (err) {
      if (destroyed || controller.signal.aborted || isAbortError(err)) return
      errorMessage = err instanceof Error ? err.message : String(err)
    } finally {
      if (!destroyed && saveController === controller) {
        saveController = null
        action = 'idle'
      }
    }
  }

  async function handleRestart() {
    if (!desktop || action !== 'idle') return
    abortReads()
    action = 'restarting'
    errorMessage = ''
    statusMessage = ''
    try {
      await desktop.restartServer()
      if (destroyed) return
      await Promise.all([
        refreshSettings(true, true),
        refreshSessions(Boolean(sessions?.managed), true),
      ])
      if (!destroyed && !errorMessage) {
        statusMessage = 'Viewer restarted.'
        changes?.notifySessionChanged()
      }
    } catch (err) {
      if (destroyed) return
      errorMessage = err instanceof Error ? err.message : String(err)
    } finally {
      if (!destroyed) {
        action = 'idle'
      }
    }
  }

  function handleClose() {
    abortReads()
    errorMessage = ''
    statusMessage = ''
    sessionsError = ''
  }

  function clearSessionsError() {
    sessionsError = ''
  }

  function clearStatusMessage() {
    statusMessage = ''
  }

  function clearErrorMessage() {
    errorMessage = ''
  }

  const buttonLabel = $derived(
    snapshot?.restartRequired ? 'Settings (restart required)' : 'Settings'
  )
</script>

<div class="indicator indicator--circle shrink-0">
  <IconButton
    label={buttonLabel}
    tooltip={buttonLabel}
    onclick={() => void openDialog()}
  >
    <HugeiconsIcon
      icon={Settings01Icon}
      size={17}
      strokeWidth={1.5}
      aria-hidden="true"
    />
  </IconButton>
  {#if snapshot?.restartRequired}
    <span
      class="indicator-item indicator-bottom status status-primary pointer-events-none"
      aria-hidden="true"
    ></span>
  {/if}
</div>

<SettingsDialog
  bind:element={dialogElement}
  {snapshot}
  {sessions}
  hideOpenBrowser={desktop !== null}
  {saving}
  {restarting}
  {sessionsBusy}
  {errorMessage}
  {statusMessage}
  {sessionsError}
  onSave={handleSave}
  onRestart={desktop ? handleRestart : undefined}
  onSelectSession={handleSelectSession}
  onCreateSession={handleCreateSession}
  onClearSessionsError={clearSessionsError}
  onClearStatus={clearStatusMessage}
  onClearError={clearErrorMessage}
  onClose={handleClose}
/>
