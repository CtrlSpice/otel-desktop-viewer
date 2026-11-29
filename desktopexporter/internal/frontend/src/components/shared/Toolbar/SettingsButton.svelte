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

  let snapshot = $state<SettingsSnapshot | null>(null)
  let sessions = $state<DatabaseList | null>(null)
  let saving = $state(false)
  let restarting = $state(false)
  let sessionsBusy = $state(false)
  let errorMessage = $state('')
  let statusMessage = $state('')
  let sessionsError = $state('')
  let dialogElement = $state<HTMLDialogElement | null>(null)

  let loadController: AbortController | null = null
  let saveController: AbortController | null = null
  let sessionsListController: AbortController | null = null
  let sessionsActionController: AbortController | null = null
  let destroyed = false

  async function refreshSettings(surfaceErrors: boolean) {
    if (destroyed || saving || restarting) return
    loadController?.abort()
    const controller = new AbortController()
    loadController = controller
    try {
      const next = await telemetryAPI.getSettings(controller.signal)
      if (!destroyed && !controller.signal.aborted && !saving && !restarting) {
        snapshot = next
        errorMessage = ''
        if (!next.restartRequired && statusMessage) {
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

  async function refreshSessions(surfaceErrors: boolean) {
    if (destroyed || sessionsBusy || restarting) return
    sessionsListController?.abort()
    const controller = new AbortController()
    sessionsListController = controller
    try {
      const next = await telemetryAPI.listDatabases(controller.signal)
      if (
        !destroyed &&
        !controller.signal.aborted &&
        !sessionsBusy &&
        !restarting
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
    const unsubscribeMenu = desktop?.onMenuAction?.(action => {
      if (action === 'open-settings') void openDialog()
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
    saving = false
    restarting = false
    sessionsBusy = false
  }

  onDestroy(() => {
    destroyed = true
    abortAll()
  })

  async function openDialog() {
    if (restarting) return
    errorMessage = ''
    statusMessage = ''
    sessionsError = ''
    if (!dialogElement?.open) {
      dialogElement?.showModal()
      await tick()
      dialogElement?.focus()
    } else {
      dialogElement.focus()
    }
    void refreshSettings(snapshot !== null)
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
    action: (signal: AbortSignal) => Promise<DatabaseList>
  ) {
    if (sessionsBusy || saving || restarting) return
    sessionsListController?.abort()
    sessionsListController = null
    sessionsActionController?.abort()
    const controller = new AbortController()
    sessionsActionController = controller
    sessionsBusy = true
    sessionsError = ''
    try {
      const next = await action(controller.signal)
      if (destroyed || controller.signal.aborted) return
      afterSessionSwitch(next)
    } catch (err) {
      if (destroyed || controller.signal.aborted || isAbortError(err)) return
      sessionsError = err instanceof Error ? err.message : String(err)
    } finally {
      if (!destroyed && sessionsActionController === controller) {
        sessionsActionController = null
        sessionsBusy = false
      }
    }
  }

  async function handleSelectSession(name: string) {
    if (sessionsBusy || saving || restarting) return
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
    if (saving || sessionsBusy || restarting) return
    loadController?.abort()
    loadController = null
    saveController?.abort()
    const controller = new AbortController()
    saveController = controller
    saving = true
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
        saving = false
      }
    }
  }

  async function handleRestart() {
    if (!desktop || restarting || saving || sessionsBusy) return
    abortReads()
    restarting = true
    errorMessage = ''
    statusMessage = ''
    try {
      await desktop.restartServer()
      if (destroyed) return
      restarting = false
      await Promise.all([
        refreshSettings(true),
        refreshSessions(Boolean(sessions?.managed)),
      ])
      if (!destroyed && !errorMessage) {
        statusMessage = 'Viewer restarted.'
      }
    } catch (err) {
      if (destroyed) return
      errorMessage = err instanceof Error ? err.message : String(err)
    } finally {
      if (!destroyed) {
        restarting = false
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
  onClose={handleClose}
/>
