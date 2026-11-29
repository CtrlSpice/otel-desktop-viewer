<script lang="ts">
  import { onDestroy, onMount, tick } from 'svelte'
  import { HugeiconsIcon } from '@hugeicons/svelte'
  import { Settings01Icon } from '@hugeicons/core-free-icons'
  import IconButton from '../IconButton.svelte'
  import SettingsDialog from './SettingsDialog.svelte'
  import { getDataChanges } from '@/contexts/data-changes.svelte'
  import { buildSearch, navigate, readRoute, sessionSwitchHref } from '@/route'
  import { isAbortError, telemetryAPI } from '@/services/telemetry-service'
  import type {
    DatabaseList,
    SavedSettings,
    SettingsSnapshot,
  } from '@/types/api-types'

  const changes = getDataChanges()

  let snapshot = $state<SettingsSnapshot | null>(null)
  let sessions = $state<DatabaseList | null>(null)
  let loading = $state(false)
  let saving = $state(false)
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

  const available = $derived(snapshot !== null || Boolean(sessions?.managed))

  function isDatabaseList(next: DatabaseList): boolean {
    return (
      Boolean(next) &&
      (next.managed === true || next.managed === false) &&
      Array.isArray(next.databases)
    )
  }

  async function refreshSettings(surfaceErrors: boolean) {
    loadController?.abort()
    const controller = new AbortController()
    loadController = controller
    loading = true
    try {
      const next = await telemetryAPI.getSettings(controller.signal)
      if (!destroyed && !controller.signal.aborted) {
        snapshot = next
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
        loading = false
      }
    }
  }

  async function refreshSessions(surfaceErrors: boolean) {
    sessionsListController?.abort()
    const controller = new AbortController()
    sessionsListController = controller
    try {
      const next = await telemetryAPI.listDatabases(controller.signal)
      if (!destroyed && !controller.signal.aborted && isDatabaseList(next)) {
        sessions = next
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
    void refreshSettings(false)
    void refreshSessions(false)
  })

  onDestroy(() => {
    destroyed = true
    loadController?.abort()
    saveController?.abort()
    sessionsListController?.abort()
    sessionsActionController?.abort()
  })

  async function openDialog() {
    errorMessage = ''
    statusMessage = ''
    sessionsError = ''
    if (!dialogElement?.open) {
      dialogElement?.showModal()
      await tick()
      dialogElement?.focus()
    }
    void refreshSettings(snapshot !== null || !sessions?.managed)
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

  async function handleSelectSession(name: string) {
    if (sessionsBusy || name === sessions?.active) {
      dialogElement?.close()
      return
    }
    sessionsActionController?.abort()
    const controller = new AbortController()
    sessionsActionController = controller
    sessionsBusy = true
    sessionsError = ''
    try {
      const next = await telemetryAPI.openDatabase(name, controller.signal)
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

  async function handleCreateSession(name: string) {
    const trimmed = name.trim()
    if (sessionsBusy || !trimmed) return
    sessionsActionController?.abort()
    const controller = new AbortController()
    sessionsActionController = controller
    sessionsBusy = true
    sessionsError = ''
    try {
      const next = await telemetryAPI.newDatabase(trimmed, controller.signal)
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

  async function handleSave(saved: SavedSettings) {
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
        ? 'Settings saved. Restart the viewer to apply changes.'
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

  function handleClose() {
    errorMessage = ''
    statusMessage = ''
    sessionsError = ''
  }

  const buttonLabel = $derived(
    snapshot?.restartRequired ? 'Settings (restart required)' : 'Settings'
  )
</script>

{#if available}
  <div class="settings-trigger">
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
      <span class="settings-trigger__badge" aria-hidden="true"></span>
    {/if}
  </div>

  <SettingsDialog
    bind:element={dialogElement}
    {snapshot}
    {sessions}
    {loading}
    {saving}
    {sessionsBusy}
    {errorMessage}
    {statusMessage}
    {sessionsError}
    onSave={handleSave}
    onSelectSession={handleSelectSession}
    onCreateSession={handleCreateSession}
    onClose={handleClose}
  />
{/if}

<style lang="postcss">
  @reference "../../../app.css";

  .settings-trigger {
    @apply relative inline-flex shrink-0 items-center;
  }

  .settings-trigger__badge {
    @apply pointer-events-none absolute top-1.5 right-1.5 size-2 rounded-full;
    background-color: var(--color-primary);
  }
</style>
